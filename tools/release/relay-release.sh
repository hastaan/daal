#!/usr/bin/env bash
set -euo pipefail

# Daal relay release: build, sign and stage the three programs a relay
# downloads at its first boot, and publish them on GitHub without ever
# replacing a file that is already published. One script for every tag
# from relay-v1.7.0 on; the tag is an argument. (relay-v1.5.1.sh and
# relay-v1.6.0.sh are kept as the record of those releases.)
#
#   relay-release.sh --tag relay-v1.7.0 [--sing-box-from FILE] [--restage]
#       build, sign, stage. Nothing leaves the machine.
#   relay-release.sh --tag relay-v1.7.0 --upload [--repo OWNER/NAME] [--tag-commit SHA]
#       publish what is staged (no rebuild), under TAG and TAG-mirror.
#   relay-release.sh --tag relay-v1.7.0 --check-published [--repo OWNER/NAME]
#       compare what is published with what is staged; upload nothing.
#
# Why --upload does not build again. The staged files are the ones the
# rig proved (docs/release-runbook.md). Uploading exactly those bytes,
# after checking them, is safer than building a second time and hoping
# the result is the same.
#
# The rules, and why: tools/release/README.md and the header of
# tools/release/publish.sh. The steps for the lead and the owner:
# docs/release-runbook.md.

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=tools/release/repo.sh
. "$ROOT/tools/release/repo.sh"
# shellcheck source=tools/release/publish.sh
. "$ROOT/tools/release/publish.sh"

ARTIFACTS_GO="$ROOT/publisher/deploy/cloudinit/artifacts.go"
VENDOR="$ROOT/tools/vendor"
GO_BIN="${GO_BIN:-go}"
SING_BOX_VERSION="1.13.12"
SING_BOX_TARBALL="sing-box-$SING_BOX_VERSION-linux-amd64.tar.gz"
SING_BOX_TARBALL_SHA256="1540533adb3df24f5ad5f14b5c7ca3dbc2401b10a1c1eb278fcadcada47ec6c4"
SING_BOX_URL="https://github.com/SagerNet/sing-box/releases/download/v$SING_BOX_VERSION/$SING_BOX_TARBALL"
SING_BOX_NAME="sing-box-$SING_BOX_VERSION-linux-amd64"
HEALTH_NAME="daal-relay-health-0.1.0-linux-amd64"
MGMT_NAME="daal-relay-mgmt-0.1.0-linux-amd64"
NAMES=("$SING_BOX_NAME" "$HEALTH_NAME" "$MGMT_NAME")
# The first tag this script builds. Older tags are published and pinned;
# they are never built again under their own name.
FIRST_TAG="relay-v1.7.0"

usage() {
  cat <<USAGE
Usage: $0 --tag relay-vX.Y.Z [--sing-box-from FILE] [--restage]
       $0 --tag relay-vX.Y.Z --upload [--repo OWNER/NAME] [--tag-commit SHA]
       $0 --tag relay-vX.Y.Z --check-published [--repo OWNER/NAME]

Without --upload or --check-published: builds daal-relay-health and
daal-relay-mgmt from this tree, takes sing-box from the checked tarball in
tools/vendor/ (or from --sing-box-from FILE, which must have the pinned
hash), signs all three and stages them. Nothing leaves the machine.
A folder that already holds a staged release is not built over unless
--restage is given: its files may be the ones that were proven.

--upload publishes the staged files under TAG and TAG-mirror. It needs a
staging run from a tree with no uncommitted change, signed with the key
whose public half is pinned in artifacts.go. A published file with other
bytes stops it before anything is uploaded; it never replaces a file.

--tag-commit SHA puts a NEW tag on SHA instead of the source commit (the
new repository, where the tag sits on a stub commit). The release notes
always name the source commit.

Settings:
  DAAL_RELEASE_KEY   the release private key (required to stage; never in this folder)
  DAAL_RELEASE_OUT   staging folder (default dist-release/TAG)
  DAAL_RELEASE_REPO  GitHub repository (default: tools/release/repo.sh)
USAGE
}

TAG=""
MODE="stage"
SING_BOX_FROM=""
TAG_COMMIT=""
REPO_ARG=""
RESTAGE=0
while [[ $# -gt 0 ]]; do
  case "$1" in
    --tag) TAG="${2:-}"; shift 2 ;;
    --tag=*) TAG="${1#--tag=}"; shift ;;
    --upload) MODE="upload"; shift ;;
    --check-published) MODE="check"; shift ;;
    --sing-box-from) SING_BOX_FROM="${2:-}"; shift 2 ;;
    --tag-commit) TAG_COMMIT="${2:-}"; shift 2 ;;
    --repo) REPO_ARG="${2:-}"; shift 2 ;;
    --restage) RESTAGE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

die() { echo "relay-release: $*" >&2; exit 1; }

[[ "$TAG" =~ ^relay-v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { usage >&2; die "--tag must look like relay-v1.7.0 (got '$TAG')"; }
if [[ "$(printf '%s\n%s\n' "$FIRST_TAG" "$TAG" | sort -V | head -n 1)" != "$FIRST_TAG" ]]; then
  die "$TAG is older than $FIRST_TAG. Older releases are published and pinned; never build or upload them again."
fi
MIRROR_TAG="$TAG-mirror"
if [[ -n "$REPO_ARG" ]]; then
  REPO="$(DAAL_RELEASE_REPO="$REPO_ARG" daal_release_repo)"
else
  REPO="$(daal_release_repo)"
fi
OUT="${DAAL_RELEASE_OUT:-$ROOT/dist-release/$TAG}"
[[ -z "$TAG_COMMIT" || "$TAG_COMMIT" =~ ^[0-9a-f]{40}$ ]] || die "--tag-commit needs a full 40-character commit id"
[[ -z "$SING_BOX_FROM" || "$MODE" == "stage" ]] || die "--sing-box-from is for staging only"
[[ "$RESTAGE" -eq 0 || "$MODE" == "stage" ]] || die "--restage is for staging only"

need() {
  command -v "$1" >/dev/null 2>&1 || die "missing required command: $1"
}
need openssl
need sha256sum
need awk
need od
need tr
need git

# pinned_sha NAME: the SHA-256 that artifacts.go pins for NAME, or nothing.
pinned_sha() {
  awk -v n="\"$1\"" '
    index($0, "Name:") && index($0, n) { f = 1 }
    f && /Sha256:/ { s = $0; sub(/.*Sha256:[ \t]*"/, "", s); sub(/".*/, "", s); print s; exit }
  ' "$ARTIFACTS_GO"
}

# The public key every relay checks signatures with, as one base64 line.
pinned_pubkey_b64() {
  awk '/^const DaalReleasePubKeyPEM = `/ { f = 1; next } f && /END PUBLIC KEY/ { exit } f { printf "%s", $0 }' "$ARTIFACTS_GO"
}

# pubkey_b64 PUBLIC_PEM_FILE: the same form, from a PEM file.
pubkey_b64() {
  grep -v -- '-----' "$1" | tr -d '\n'
}

# verify_sig FILE PUBLIC_PEM_FILE
verify_sig() {
  openssl pkeyutl -verify -pubin -inkey "$2" -rawin -in "$1" -sigfile "$1.sig" >/dev/null 2>&1
}

write_pinned_pub() {
  local dst=$1
  {
    echo "-----BEGIN PUBLIC KEY-----"
    pinned_pubkey_b64
    echo
    echo "-----END PUBLIC KEY-----"
  } > "$dst"
}

# ---- stage -----------------------------------------------------------

# Artefact builds MUST be reproducible: the hash produced here is pinned
# in artifacts.go, embedded into libdaal_deploy.so, and checked by
# cloud-init on the box. -buildvcs=false is load-bearing (see the
# build_go comment in relay-v1.6.0.sh, from 2026-08-18): a VCS stamp
# makes the hash depend on git state, and a commit can never pin a
# binary that carries its own revision. -trimpath also keeps -ldflags
# (and so the release tag) out of the build information.
#
# The build also takes nothing from the caller's shell that could change
# what is compiled (2026-12-09, review R10): GOFLAGS is cleared (an
# -overlay there compiles other files than the commit's), GOWORK is off
# and GOTOOLCHAIN is local, so the notes can name the commit and the
# toolchain truthfully. go_clean runs go with those settings.
go_clean() {
  env -u GOFLAGS GOWORK=off GOTOOLCHAIN=local "$GO_BIN" "$@"
}

build_go() {
  local pkg=$1 dst=$2 ldflags=$3
  (
    cd "$ROOT/$pkg"
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go_clean build -trimpath -buildvcs=false -ldflags="$ldflags" -o "$OUT/$dst" .
  )
}

assert_no_vcs_stamp() {
  local file=$1
  if "$GO_BIN" version -m "$file" 2>/dev/null | grep -q 'vcs\.'; then
    "$GO_BIN" version -m "$file" | grep 'vcs\.' >&2
    die "$file carries a VCS stamp, so its hash depends on git state (-buildvcs=false is required)"
  fi
}

stage_sing_box() {
  local dst="$OUT/$SING_BOX_NAME" pinned got
  pinned="$(pinned_sha "$SING_BOX_NAME")"
  if [[ -n "$SING_BOX_FROM" ]]; then
    [[ -f "$SING_BOX_FROM" ]] || die "--sing-box-from: no such file: $SING_BOX_FROM"
    [[ -n "$pinned" ]] || die "--sing-box-from needs a pinned hash for $SING_BOX_NAME in artifacts.go, and there is none"
    cp "$SING_BOX_FROM" "$dst"
  else
    local tarball="$VENDOR/$SING_BOX_TARBALL"
    mkdir -p "$VENDOR"
    if [[ ! -f "$tarball" ]]; then
      need curl
      curl -fsSL "$SING_BOX_URL" -o "$tarball"
    fi
    got="$(publish_sha256 "$tarball")"
    [[ "$got" == "$SING_BOX_TARBALL_SHA256" ]] || die "sing-box tarball sha256 mismatch: got $got want $SING_BOX_TARBALL_SHA256"
    rm -rf "$OUT/work/sing-box"
    mkdir -p "$OUT/work/sing-box"
    tar -xzf "$tarball" -C "$OUT/work/sing-box"
    cp "$OUT/work/sing-box/sing-box-$SING_BOX_VERSION-linux-amd64/sing-box" "$dst"
    rm -rf "$OUT/work"
  fi
  chmod 0755 "$dst"
  got="$(publish_sha256 "$dst")"
  if [[ -n "$pinned" && "$got" != "$pinned" ]]; then
    die "sing-box is not the pinned bytes: got $got, artifacts.go pins $pinned"
  fi
  [[ -n "$pinned" ]] || echo "note: $SING_BOX_NAME is not pinned yet; only the tarball hash was checked" >&2
}

sign_artifact() {
  local file=$1
  openssl pkeyutl -sign -inkey "$KEY" -rawin -in "$file" -out "$file.sig"
  publish_sha256 "$file" > "$file.sha256"
  od -An -tx1 -v "$file.sig" | tr -d ' \n' > "$file.sig.hex"
  echo >> "$file.sig.hex"
}

emit_snippet() {
  # For reading only: pin-bump.py takes the hashes and signatures from
  # the .sha256 and .sig.hex files, not from this.
  local name
  {
    echo "// $TAG, staged $(date -u +%Y-%m-%d). Mirrors come from mirrorsFor(PinnedRelayRelease, ...)."
    for name in "${NAMES[@]}"; do
      echo "// $name"
      echo "//   Sha256: \"$(cat "$OUT/$name.sha256")\""
      echo "//   SigHex: \"$(cat "$OUT/$name.sig.hex")\""
      echo "//   https://github.com/$REPO/releases/download/$TAG/$name"
      echo "//   https://github.com/$REPO/releases/download/$MIRROR_TAG/$name"
    done
  } > "$OUT/artifacts.snippet.go"
}

write_notes() {
  local name size
  {
    echo "Daal relay programs, $TAG."
    echo
    echo "Built from source commit $SOURCE_COMMIT."
    echo "Toolchain: $(head -n 1 "$OUT/toolchain.txt"), with $(sed -n 2p "$OUT/toolchain.txt")."
    echo "Build: CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false."
    echo "daal-relay-mgmt has -ldflags \"-s -w -X main.relayRelease=$TAG\"; daal-relay-health has -ldflags \"-s -w\"."
    echo "sing-box is the upstream v$SING_BOX_VERSION linux-amd64 program, unchanged."
    echo
    echo "| file | bytes | SHA-256 |"
    echo "|---|---|---|"
    for name in "${NAMES[@]}"; do
      size="$(stat -c %s "$OUT/$name")"
      echo "| $name | $size | $(cat "$OUT/$name.sha256") |"
    done
    echo
    echo "Each file is signed with the Daal release key (Ed25519). The .sig file beside it is the signature."
  } > "$OUT/release-notes.md"
}

print_second_host() {
  local name pattern
  pattern="$(sed -n 's/^const SecondHost *= *"\([^"]*\)".*/\1/p' "$ARTIFACTS_GO" | head -n 1)"
  echo
  echo "For the second download host (not GitHub), upload these three files by hand:"
  for name in "${NAMES[@]}"; do
    printf '  %-40s %10s bytes  sha256 %s\n' "$name" "$(stat -c %s "$OUT/$name")" "$(cat "$OUT/$name.sha256")"
  done
  if [[ -n "$pattern" ]]; then
    echo "  to the addresses SecondHost names: $pattern ({tag} = $TAG)"
  else
    echo "  SecondHost in artifacts.go is empty. Put them under a folder named $TAG; then"
    echo "  python3 tools/release/pin-bump.py --second-host 'https://HOST/PATH/{tag}/{file}'"
  fi
}

stage() {
  KEY="${DAAL_RELEASE_KEY:-}"
  [[ -n "$KEY" ]] || die "set DAAL_RELEASE_KEY to the release private key (kept outside this folder)"
  [[ -f "$KEY" ]] || die "release key not found: $KEY"
  need tar
  need stat
  # The management program states its release in /identity (spec
  # relay-v1.7.0 section 4). -X on a variable that does not exist is
  # silently ignored by the linker, so check the source has it.
  grep -q '\brelayRelease\b' "$ROOT"/cmd/daal-relay-mgmt/*.go ||
    die "cmd/daal-relay-mgmt has no relayRelease variable, so the program could not say it is $TAG"

  # A folder with a staging in it may hold the files that were proven
  # (or uploaded), which the rig and the Go tests read. Building over
  # them silently would leave proof that no longer fits the files.
  if [[ -e "$OUT/SOURCE_COMMIT" && "$RESTAGE" -ne 1 ]]; then
    die "$OUT already holds a staged release ($(cat "$OUT/TAG" 2>/dev/null || echo "no tag recorded"), $(cat "$OUT/SOURCE_COMMIT")). Use another DAAL_RELEASE_OUT, or pass --restage to build over it and prove it again."
  fi
  # A GOFLAGS set with "go env -w" is not cleared by go_clean; refuse it.
  local goflags
  goflags="$(go_clean env GOFLAGS)"
  [[ -z "$goflags" ]] || die "go env GOFLAGS is '$goflags' (set with go env -w?). Clear it: the build must compile exactly the commit."

  SOURCE_COMMIT="$(git -C "$ROOT" rev-parse HEAD)"
  local dirty=""
  dirty="$(git -C "$ROOT" status --porcelain)"

  mkdir -p "$OUT"
  rm -f "$OUT"/*.sig "$OUT"/*.sig.hex "$OUT"/*.sha256 "$OUT"/artifacts.snippet.go \
    "$OUT"/SOURCE_COMMIT "$OUT"/TAG "$OUT"/release-notes.md "$OUT"/SHA256SUMS "$OUT"/toolchain.txt

  build_go "cmd/daal-relay-health" "$HEALTH_NAME" "-s -w"
  build_go "cmd/daal-relay-mgmt" "$MGMT_NAME" "-s -w -X main.relayRelease=$TAG"
  assert_no_vcs_stamp "$OUT/$HEALTH_NAME"
  assert_no_vcs_stamp "$OUT/$MGMT_NAME"
  grep -aq -- "$TAG" "$OUT/$MGMT_NAME" || die "the built daal-relay-mgmt does not contain $TAG; check main.relayRelease"
  stage_sing_box

  local pub name
  pub="$(mktemp)"
  openssl pkey -in "$KEY" -pubout -out "$pub" 2>/dev/null
  for name in "${NAMES[@]}"; do
    sign_artifact "$OUT/$name"
    verify_sig "$OUT/$name" "$pub" || die "the signature just made for $name does not verify"
  done
  local release_key="no (a test key: these files can be proven, never published)"
  [[ "$(pubkey_b64 "$pub")" == "$(pinned_pubkey_b64)" ]] && release_key="yes"
  rm -f "$pub"

  {
    go_clean version
    printf 'GOFLAGS=%s GOWORK=%s GOTOOLCHAIN=%s\n' \
      "$(go_clean env GOFLAGS)" "$(go_clean env GOWORK)" "$(go_clean env GOTOOLCHAIN)"
  } > "$OUT/toolchain.txt"
  # The folder says which tag it was staged for. --upload, --check-published
  # and pin-bump.py --tag refuse another tag (2026-12-09, review R2): the
  # management program states this tag, and a published tag is for good.
  echo "$TAG" > "$OUT/TAG"
  # "dirty" means the files were built from uncommitted changes, so no
  # commit can be named as their source; --upload refuses them.
  if [[ -n "$dirty" ]]; then
    echo "$SOURCE_COMMIT dirty" > "$OUT/SOURCE_COMMIT"
  else
    echo "$SOURCE_COMMIT" > "$OUT/SOURCE_COMMIT"
  fi
  (cd "$OUT" && sha256sum "${NAMES[@]}" > SHA256SUMS)
  emit_snippet
  write_notes
  [[ -z "$dirty" ]] || echo "NOT A RELEASE: built from a tree with uncommitted changes." >> "$OUT/release-notes.md"

  cat >&2 <<DONE

Staged $TAG under $OUT. Nothing was uploaded.
Source commit: $(cat "$OUT/SOURCE_COMMIT")
Toolchain:     $(head -n 1 "$OUT/toolchain.txt")
Signed with the pinned release key: $release_key
DONE
  print_second_host >&2
  cat >&2 <<NEXT

Next: docs/release-runbook.md, Part 1 (prove, then the pin bump with
tools/release/pin-bump.py --tag $TAG, then --upload).
NEXT
}

# ---- checks shared by --upload and --check-published -----------------

check_staged() {
  local name want got staged_tag
  [[ -f "$OUT/SOURCE_COMMIT" ]] || die "nothing staged under $OUT (run without --upload first)"
  staged_tag="$(cat "$OUT/TAG" 2>/dev/null || true)"
  [[ "$staged_tag" == "$TAG" ]] ||
    die "$OUT was staged for ${staged_tag:-no recorded tag}, not $TAG. A published tag is for good: stage $TAG into its own folder."
  grep -aFq -- "$TAG" "$OUT/$MGMT_NAME" 2>/dev/null ||
    die "the staged daal-relay-mgmt does not state $TAG. Stage $TAG again."
  for name in "${NAMES[@]}"; do
    [[ -f "$OUT/$name" && -f "$OUT/$name.sig" && -f "$OUT/$name.sha256" ]] || die "$OUT is missing $name, its .sig or its .sha256"
    want="$(cat "$OUT/$name.sha256")"
    got="$(publish_sha256 "$OUT/$name")"
    [[ "$got" == "$want" ]] || die "$name changed after it was staged (sha256 $got, staged $want)"
  done
}

upload_files() {
  local name
  for name in "${NAMES[@]}"; do
    printf '%s\n' "$OUT/$name" "$OUT/$name.sig"
  done
}

check_published() {
  check_staged
  local -a files
  mapfile -t files < <(upload_files)
  local plan bad=0 t
  plan="$(mktemp)"
  need gh
  for t in "$TAG" "$MIRROR_TAG"; do
    publish_plan "$REPO" "$t" "-" "$plan" "${files[@]}" || bad=1
    # Every staged file must be there with the same bytes.
    if grep -q -v -E '^(SAME|EXTRA)' "$plan" || ! grep -q '^SAME' "$plan"; then bad=1; fi
  done
  rm -f "$plan"
  if [[ "$bad" -eq 0 ]]; then
    echo "Every staged file is published under $TAG and $MIRROR_TAG in $REPO with the same bytes."
  else
    die "$REPO does not hold exactly the staged files under $TAG and $MIRROR_TAG (see above)"
  fi
}

upload() {
  check_staged
  need gh
  local source
  source="$(cat "$OUT/SOURCE_COMMIT")"
  [[ "$source" =~ ^[0-9a-f]{40}$ ]] ||
    die "the staged files were built from uncommitted changes ($source). Commit, stage again, prove, then upload."
  git -C "$ROOT" cat-file -e "$source^{commit}" 2>/dev/null || die "source commit $source is not in this clone"

  # Only the key every relay trusts may sign what is published.
  local pub name
  pub="$(mktemp)"
  write_pinned_pub "$pub"
  for name in "${NAMES[@]}"; do
    verify_sig "$OUT/$name" "$pub" ||
      die "$name is not signed by the release key pinned in artifacts.go (a test key?). Nothing was uploaded."
  done
  rm -f "$pub"

  # When the tree already pins this tag (the pin bump is applied), the
  # published bytes must be the pinned ones.
  if grep -q "^const PinnedRelayRelease = \"$TAG\"" "$ARTIFACTS_GO"; then
    for name in "${NAMES[@]}"; do
      [[ "$(pinned_sha "$name")" == "$(cat "$OUT/$name.sha256")" ]] ||
        die "artifacts.go pins another hash for $name than the staged one. Nothing was uploaded."
    done
  fi

  local target="${TAG_COMMIT:-$source}"
  local notes plan_main plan_mirror
  notes="$(mktemp)"
  cp "$OUT/release-notes.md" "$notes"
  if [[ "$target" != "$source" ]]; then
    printf '\nThis tag marks commit %s, which holds no relay source. The programs were built from source commit %s.\n' \
      "$target" "$source" >> "$notes"
  fi
  local -a files
  mapfile -t files < <(upload_files)
  plan_main="$(mktemp)"
  plan_mirror="$(mktemp)"
  echo "Comparing with what $REPO has published:"
  local ok=1
  publish_plan "$REPO" "$TAG" "$target" "$plan_main" "${files[@]}" || ok=0
  publish_plan "$REPO" "$MIRROR_TAG" "$target" "$plan_mirror" "${files[@]}" || ok=0
  if [[ "$ok" -ne 1 ]]; then
    rm -f "$notes" "$plan_main" "$plan_mirror"
    die "refused. Nothing was uploaded. A published file is never replaced: new bytes need a new tag."
  fi
  publish_apply "$REPO" "$TAG" "$target" "$notes" "$plan_main"
  publish_apply "$REPO" "$MIRROR_TAG" "$target" "$notes" "$plan_mirror"
  rm -f "$notes" "$plan_main" "$plan_mirror"

  echo "Reading back what is published:"
  check_published
  print_second_host
}

case "$MODE" in
  stage) stage ;;
  upload) upload ;;
  check) check_published ;;
esac
