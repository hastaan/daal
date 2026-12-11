#!/usr/bin/env bash
# Tests for the relay release tools (REL-CLOBBER, REL-NEXT, REPO-2), with
# a fake gh and a fake go first on PATH. Nothing here reaches the network
# or the real repository:
#
#   * relay-release.sh, repo.sh and publish.sh are copied into a scratch
#     folder with a small artifacts.go of their own and a throwaway
#     release key, and made a git repository there (a fixture; the
#     project's own repository is only read);
#   * "gh" is tools/release/test/fake-gh, which keeps a pretend GitHub in
#     a scratch folder; the test stops if any other gh would be used;
#   * "go" is tools/release/test/fake-go, so no program is compiled;
#   * pin-bump.py runs on scratch copies of the files it edits.
#
#   bash tools/release/test/run.sh        # prints one line per check, exits 1 on any failure
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TREE="$(cd "$HERE/../../.." && pwd)"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/daal-release-test.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export PYTHONDONTWRITEBYTECODE=1   # reading pin-bump.py must leave no __pycache__ in the tree
mkdir -p "$WORK/bin"
cp "$HERE/fake-gh" "$WORK/bin/gh"
chmod +x "$WORK/bin/gh"
export PATH="$WORK/bin:$PATH"
if [[ "$(command -v gh)" != "$WORK/bin/gh" ]]; then
  echo "FATAL: the fake gh is not first on PATH; stopping before any real gh can run" >&2
  exit 1
fi
export FAKE_GH_STATE="$WORK/github"
mkdir -p "$FAKE_GH_STATE"
export GO_BIN="$HERE/fake-go"
unset DAAL_RELEASE_REPO DAAL_RELEASE_KEY DAAL_RELEASE_OUT GH_TOKEN GITHUB_TOKEN

PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "FAIL $1"; [[ -z "${2:-}" ]] || sed 's/^/     /' "$2"; }
calls_since() { tail -n +"$(( $1 + 1 ))" "$FAKE_GH_STATE/calls.log" 2>/dev/null || true; }
ncalls() { if [[ -f "$FAKE_GH_STATE/calls.log" ]]; then wc -l < "$FAKE_GH_STATE/calls.log"; else echo 0; fi; }
sha() { sha256sum "$1" | awk '{print $1}'; }

# ---- a scratch release tree ------------------------------------------
umask 077
mkdir -p "$WORK/keys"
openssl genpkey -algorithm ed25519 -out "$WORK/keys/release.key" 2>/dev/null
openssl pkey -in "$WORK/keys/release.key" -pubout -out "$WORK/keys/release.pub" 2>/dev/null
openssl genpkey -algorithm ed25519 -out "$WORK/keys/other.key" 2>/dev/null
umask 022

R="$WORK/root"
mkdir -p "$R/tools/release" "$R/publisher/deploy/cloudinit" "$R/cmd/daal-relay-mgmt" "$R/cmd/daal-relay-health"
cp "$TREE/tools/release/relay-release.sh" "$TREE/tools/release/repo.sh" "$TREE/tools/release/publish.sh" "$R/tools/release/"
printf 'fake sing-box 1.13.12\n' > "$WORK/sing-box"
SB_SHA="$(sha "$WORK/sing-box")"
{
  echo 'package cloudinit'
  echo 'const ReleaseRepo = "test-owner/test-repo"'
  echo 'const SecondHost = ""'
  echo 'const PinnedRelayRelease = "relay-v1.6.0"'
  echo 'var V2Artifacts = ArtifactManifest{'
  echo '	Artefacts: []Artifact{'
  echo '		{'
  echo '			Name:      "sing-box-1.13.12-linux-amd64",'
  echo "			Sha256:    \"$SB_SHA\","
  echo '			SigHex:    "00",'
  echo '		},'
  echo '	},'
  echo '}'
  printf 'const DaalReleasePubKeyPEM = `%s`\n' "$(cat "$WORK/keys/release.pub")"
} > "$R/publisher/deploy/cloudinit/artifacts.go"
printf 'package main\n\nvar relayRelease = "tree"\n' > "$R/cmd/daal-relay-mgmt/main.go"
printf 'package main\n' > "$R/cmd/daal-relay-health/main.go"
printf 'dist-release/\n' > "$R/.gitignore"
git -C "$R" init -q
git -C "$R" add -A
git -C "$R" -c user.name=test -c user.email=test@example.invalid -c commit.gpgsign=false commit -q -m fixture
SRC="$(git -C "$R" rev-parse HEAD)"
REL="$R/tools/release/relay-release.sh"
STAGED="$WORK/staged"
TAG=relay-v1.7.0

stage() { # stage KEY LOG [args...]
  local key=$1 log=$2; shift 2
  # Go settings in the caller's shell that would change what is compiled;
  # the script must not pass them on (review R10).
  GOFLAGS=-overlay=/nonexistent/overlay.json GOWORK=/nonexistent/go.work GOTOOLCHAIN=go9.9.9 \
    DAAL_RELEASE_KEY="$key" DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag "$TAG" --sing-box-from "$WORK/sing-box" "$@" > "$log" 2>&1
}
upload() { # upload LOG [args...]
  local log=$1; shift
  DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag "$TAG" --upload "$@" > "$log" 2>&1
}

# ---- repo.sh: one setting --------------------------------------------
if [[ "$(bash "$R/tools/release/repo.sh")" == "test-owner/test-repo" ]]; then ok "repo.sh reads ReleaseRepo from artifacts.go"; else bad "repo.sh reads ReleaseRepo from artifacts.go"; fi
if [[ "$(DAAL_RELEASE_REPO=new-owner/daal bash "$R/tools/release/repo.sh")" == "new-owner/daal" ]]; then ok "repo.sh: DAAL_RELEASE_REPO wins"; else bad "repo.sh: DAAL_RELEASE_REPO wins"; fi
if ! DAAL_RELEASE_REPO='a b/c' bash "$R/tools/release/repo.sh" > /dev/null 2>&1; then ok "repo.sh refuses a malformed name"; else bad "repo.sh refuses a malformed name"; fi
if [[ "$(bash "$TREE/tools/release/repo.sh")" =~ ^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$ ]]; then ok "repo.sh answers in the real tree"; else bad "repo.sh answers in the real tree"; fi

# ---- staging ---------------------------------------------------------
if ! DAAL_RELEASE_KEY="$WORK/keys/release.key" DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag relay-v1.6.0 > "$WORK/l" 2>&1 &&
   grep -q 'older than relay-v1.7.0' "$WORK/l"; then ok "an older tag is refused"; else bad "an older tag is refused" "$WORK/l"; fi
if ! bash "$REL" --tag v1.7 > "$WORK/l" 2>&1; then ok "a malformed tag is refused"; else bad "a malformed tag is refused" "$WORK/l"; fi

printf 'something else\n' > "$WORK/not-sing-box"
if ! DAAL_RELEASE_KEY="$WORK/keys/release.key" DAAL_RELEASE_OUT="$WORK/staged-x" bash "$REL" --tag "$TAG" --sing-box-from "$WORK/not-sing-box" > "$WORK/l" 2>&1 &&
   grep -q 'not the pinned bytes' "$WORK/l"; then ok "--sing-box-from refuses bytes that are not pinned"; else bad "--sing-box-from refuses bytes that are not pinned" "$WORK/l"; fi

if stage "$WORK/keys/release.key" "$WORK/l"; then ok "stage: clean tree, release key"; else bad "stage: clean tree, release key" "$WORK/l"; fi
if [[ "$(cat "$STAGED/SOURCE_COMMIT")" == "$SRC" ]]; then ok "stage records the source commit"; else bad "stage records the source commit"; fi
if grep -q -- "-X main.relayRelease=$TAG" "$STAGED/daal-relay-mgmt-0.1.0-linux-amd64" &&
   ! grep -q -- "-X" "$STAGED/daal-relay-health-0.1.0-linux-amd64"; then ok "management is built with the release tag, health without"; else bad "management is built with the release tag, health without"; fi
sigs_ok=1
for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
  openssl pkeyutl -verify -pubin -inkey "$WORK/keys/release.pub" -rawin -in "$STAGED/$n" -sigfile "$STAGED/$n.sig" > /dev/null 2>&1 || sigs_ok=0
  [[ "$(sha "$STAGED/$n")" == "$(cat "$STAGED/$n.sha256")" ]] || sigs_ok=0
done
if [[ "$sigs_ok" -eq 1 ]]; then ok "the three staged files verify and match their .sha256"; else bad "the three staged files verify and match their .sha256"; fi
if grep -q "source commit $SRC" "$STAGED/release-notes.md" && grep -q 'Signed with the pinned release key: yes' "$WORK/l"; then ok "notes name the source commit; the key is reported"; else bad "notes name the source commit; the key is reported" "$WORK/l"; fi
if grep -q 'upload these three files by hand' "$WORK/l" && grep -q "$SB_SHA" "$WORK/l"; then ok "stage prints the files for the second host with size and SHA-256"; else bad "stage prints the files for the second host" "$WORK/l"; fi
if grep -q 'goflags=unset gowork=off gotoolchain=local$' "$STAGED/daal-relay-mgmt-0.1.0-linux-amd64" &&
   grep -q 'goflags=unset gowork=off gotoolchain=local$' "$STAGED/daal-relay-health-0.1.0-linux-amd64" &&
   [[ "$(sed -n 2p "$STAGED/toolchain.txt")" == "GOFLAGS= GOWORK=off GOTOOLCHAIN=local" ]] &&
   grep -q 'with GOFLAGS= GOWORK=off GOTOOLCHAIN=local' "$STAGED/release-notes.md"; then ok "the build ignores GOFLAGS, GOWORK and GOTOOLCHAIN from the shell, and records its settings"; else bad "the build ignores the shell's Go settings" "$STAGED/toolchain.txt"; fi
if [[ "$(cat "$STAGED/TAG")" == "$TAG" ]]; then ok "stage records the tag in the folder"; else bad "stage records the tag in the folder"; fi
cp "$STAGED/SHA256SUMS" "$WORK/sums.before"
if ! stage "$WORK/keys/release.key" "$WORK/l" && grep -q 'already holds a staged release' "$WORK/l" &&
   [[ "$(cat "$STAGED/SOURCE_COMMIT")" == "$SRC" ]] && cmp -s "$STAGED/SHA256SUMS" "$WORK/sums.before"; then ok "stage refuses to build over a staged folder"; else bad "stage refuses to build over a staged folder" "$WORK/l"; fi
if stage "$WORK/keys/release.key" "$WORK/l" --restage && cmp -s "$STAGED/SHA256SUMS" "$WORK/sums.before"; then ok "--restage builds over it"; else bad "--restage builds over it" "$WORK/l"; fi
if ! FAKE_GO_ENV_FILE_GOFLAGS=-overlay=/x.json DAAL_RELEASE_KEY="$WORK/keys/release.key" DAAL_RELEASE_OUT="$WORK/staged-goenv" \
     bash "$REL" --tag "$TAG" --sing-box-from "$WORK/sing-box" > "$WORK/l" 2>&1 &&
   grep -q 'go env GOFLAGS is' "$WORK/l" && [[ ! -e "$WORK/staged-goenv/SOURCE_COMMIT" ]]; then ok "stage refuses a GOFLAGS set with go env -w"; else bad "stage refuses a GOFLAGS from go env -w" "$WORK/l"; fi

# ---- a folder staged for another tag (review R2) ----------------------
n0="$(ncalls)"
if ! DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag relay-v1.7.1 --upload > "$WORK/l" 2>&1 &&
   grep -q "was staged for $TAG, not relay-v1.7.1" "$WORK/l" && [[ "$(ncalls)" -eq "$n0" ]]; then ok "upload refuses a folder staged for another tag, before asking GitHub"; else bad "upload refuses a folder staged for another tag" "$WORK/l"; fi
if ! DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag relay-v1.7.1 --check-published > "$WORK/l" 2>&1 &&
   grep -q "was staged for $TAG, not relay-v1.7.1" "$WORK/l"; then ok "--check-published refuses a folder staged for another tag"; else bad "--check-published refuses another tag" "$WORK/l"; fi
cp -r "$STAGED" "$WORK/staged-retagged"
echo relay-v1.7.1 > "$WORK/staged-retagged/TAG"
if ! DAAL_RELEASE_OUT="$WORK/staged-retagged" bash "$REL" --tag relay-v1.7.1 --upload > "$WORK/l" 2>&1 &&
   grep -q 'does not state relay-v1.7.1' "$WORK/l" && [[ "$(ncalls)" -eq "$n0" ]]; then ok "upload refuses a management program that states another tag"; else bad "upload refuses a management program that states another tag" "$WORK/l"; fi
rm -rf "$WORK/staged-retagged"

# ---- upload: not published -------------------------------------------
n0="$(ncalls)"
if ! upload "$WORK/l" && grep -q 'is not in test-owner/test-repo' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)'; then ok "not published, source commit not on GitHub: refused, nothing created"; else bad "source commit not on GitHub" "$WORK/l"; fi

mkdir -p "$FAKE_GH_STATE/test-owner/test-repo/commits"
touch "$FAKE_GH_STATE/test-owner/test-repo/commits/$SRC"
n0="$(ncalls)"
if upload "$WORK/l"; then ok "not published: upload runs"; else bad "not published: upload runs" "$WORK/l"; fi
pub="$FAKE_GH_STATE/test-owner/test-repo"
if calls_since "$n0" | grep -q -- "release create $TAG .*--target $SRC" &&
   calls_since "$n0" | grep -q -- "release create $TAG-mirror .*--target $SRC" &&
   [[ "$(cat "$pub/tags/$TAG")" == "$SRC" && "$(cat "$pub/tags/$TAG-mirror")" == "$SRC" ]]; then ok "both releases created, tags on the source commit"; else bad "both releases created, tags on the source commit" "$WORK/l"; fi
same=1
for t in "$TAG" "$TAG-mirror"; do
  for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
    cmp -s "$pub/releases/$t/$n" "$STAGED/$n" && cmp -s "$pub/releases/$t/$n.sig" "$STAGED/$n.sig" || same=0
  done
done
if [[ "$same" -eq 1 ]]; then ok "six files under each tag, the staged bytes"; else bad "six files under each tag, the staged bytes"; fi
if grep -q "source commit $SRC" "$pub/releases/.notes-$TAG"; then ok "published notes name the source commit"; else bad "published notes name the source commit"; fi

# ---- upload: published with the same bytes ---------------------------
n0="$(ncalls)"
if upload "$WORK/l" && ! calls_since "$n0" | grep -q -E 'release (create|upload)' &&
   grep -q 'already published, same bytes' "$WORK/l"; then ok "published, same bytes: passes, nothing uploaded"; else bad "published, same bytes" "$WORK/l"; fi
if DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag "$TAG" --check-published > "$WORK/l" 2>&1; then ok "--check-published: same bytes pass"; else bad "--check-published: same bytes pass" "$WORK/l"; fi

# ---- upload: published with other bytes ------------------------------
cp "$pub/releases/$TAG-mirror/daal-relay-mgmt-0.1.0-linux-amd64" "$WORK/keep-mgmt"
printf 'other bytes\n' > "$pub/releases/$TAG-mirror/daal-relay-mgmt-0.1.0-linux-amd64"
rm "$pub/releases/$TAG/daal-relay-health-0.1.0-linux-amd64.sig"
n0="$(ncalls)"
if ! upload "$WORK/l" && grep -q 'REFUSED: daal-relay-mgmt-0.1.0-linux-amd64 is published with other bytes' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)'; then ok "published, other bytes: refused, nothing uploaded (not even the missing file on the other tag)"; else bad "published, other bytes" "$WORK/l"; fi
if ! DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag "$TAG" --check-published > "$WORK/l" 2>&1; then ok "--check-published: other bytes fail"; else bad "--check-published: other bytes fail" "$WORK/l"; fi

# ---- upload: a file missing from a published release -----------------
cp "$WORK/keep-mgmt" "$pub/releases/$TAG-mirror/daal-relay-mgmt-0.1.0-linux-amd64"
n0="$(ncalls)"
if upload "$WORK/l" &&
   [[ "$(calls_since "$n0" | grep -c -E 'release (create|upload)')" -eq 1 ]] &&
   calls_since "$n0" | grep -q -E "release upload $TAG --repo test-owner/test-repo [^ ]*/daal-relay-health-0.1.0-linux-amd64.sig$" &&
   cmp -s "$pub/releases/$TAG/daal-relay-health-0.1.0-linux-amd64.sig" "$STAGED/daal-relay-health-0.1.0-linux-amd64.sig"; then ok "a missing file is added alone, nothing replaced"; else bad "a missing file is added alone" "$WORK/l"; fi

# ---- a tag that already exists on another commit ---------------------
mkdir -p "$FAKE_GH_STATE/other-owner/daal/tags" "$FAKE_GH_STATE/other-owner/daal/commits"
echo 1111111111111111111111111111111111111111 > "$FAKE_GH_STATE/other-owner/daal/tags/$TAG"
touch "$FAKE_GH_STATE/other-owner/daal/commits/$SRC"
n0="$(ncalls)"
if ! upload "$WORK/l" --repo other-owner/daal && grep -q 'the tag exists on another commit' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)'; then ok "release absent, tag on another commit: refused"; else bad "tag on another commit" "$WORK/l"; fi

# ---- a draft left by a stopped upload (review R1) --------------------
D="$FAKE_GH_STATE/draft-owner/daal"
mkdir -p "$D/commits"
touch "$D/commits/$SRC"
for t in "$TAG" "$TAG-mirror"; do
  mkdir -p "$D/releases/$t"
  touch "$D/releases/$t/.draft"
  for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
    cp "$STAGED/$n" "$STAGED/$n.sig" "$D/releases/$t/"
  done
done
rm "$D/releases/$TAG/daal-relay-mgmt-0.1.0-linux-amd64.sig"
n0="$(ncalls)"
if ! upload "$WORK/l" --repo draft-owner/daal && grep -q 'REFUSED: the release is a draft' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)'; then ok "a draft release: upload refuses, adds nothing to it"; else bad "a draft release: upload refuses" "$WORK/l"; fi
cp "$STAGED/daal-relay-mgmt-0.1.0-linux-amd64.sig" "$D/releases/$TAG/"
if ! DAAL_RELEASE_OUT="$STAGED" bash "$REL" --tag "$TAG" --check-published --repo draft-owner/daal > "$WORK/l" 2>&1 &&
   grep -q 'REFUSED: the release is a draft' "$WORK/l" && ! grep -q 'Every staged file is published' "$WORK/l"; then ok "--check-published: a draft with every file is not published"; else bad "--check-published: a draft is not published" "$WORK/l"; fi

# ---- a published release whose tag is on another commit (review R1) --
M="$FAKE_GH_STATE/moved-owner/daal"
mkdir -p "$M/commits" "$M/tags"
touch "$M/commits/$SRC"
for t in "$TAG" "$TAG-mirror"; do
  echo 1111111111111111111111111111111111111111 > "$M/tags/$t"
  mkdir -p "$M/releases/$t"
  for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
    cp "$STAGED/$n" "$STAGED/$n.sig" "$M/releases/$t/"
  done
done
rm "$M/releases/$TAG-mirror/daal-relay-health-0.1.0-linux-amd64.sig"
n0="$(ncalls)"
if ! upload "$WORK/l" --repo moved-owner/daal && grep -q 'the tag exists on another commit' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)'; then ok "release published, tag on another commit: refused, nothing added"; else bad "published release, tag on another commit" "$WORK/l"; fi

# ---- the new repository: the tag on a stub commit --------------------
STUB=2222222222222222222222222222222222222222
mkdir -p "$FAKE_GH_STATE/new-owner/daal/commits"
touch "$FAKE_GH_STATE/new-owner/daal/commits/$STUB"
n0="$(ncalls)"
if upload "$WORK/l" --repo new-owner/daal --tag-commit "$STUB" &&
   [[ "$(cat "$FAKE_GH_STATE/new-owner/daal/tags/$TAG")" == "$STUB" ]] &&
   grep -q "source commit $SRC" "$FAKE_GH_STATE/new-owner/daal/releases/.notes-$TAG" &&
   grep -q "This tag marks commit $STUB, which holds no relay source" "$FAKE_GH_STATE/new-owner/daal/releases/.notes-$TAG"; then ok "new repository: tag on the stub commit, notes name the source"; else bad "new repository: tag on the stub commit" "$WORK/l"; fi
if ! upload "$WORK/l" --tag-commit abc > /dev/null 2>&1; then ok "--tag-commit needs a full commit id"; else bad "--tag-commit needs a full commit id"; fi

# ---- nothing from a dirty tree, nothing signed with another key ------
touch "$R/cmd/daal-relay-mgmt/untracked.go"
STAGED="$WORK/staged-dirty"
if stage "$WORK/keys/release.key" "$WORK/l" && grep -q ' dirty$' "$STAGED/SOURCE_COMMIT"; then ok "stage from a dirty tree is marked dirty"; else bad "stage from a dirty tree is marked dirty" "$WORK/l"; fi
n0="$(ncalls)"
if ! upload "$WORK/l" && grep -q 'uncommitted changes' "$WORK/l" && [[ "$(ncalls)" -eq "$n0" ]]; then ok "upload refuses files built from a dirty tree, before asking GitHub"; else bad "upload refuses a dirty build" "$WORK/l"; fi
rm "$R/cmd/daal-relay-mgmt/untracked.go"

STAGED="$WORK/staged-other-key"
if stage "$WORK/keys/other.key" "$WORK/l" && grep -q 'Signed with the pinned release key: no' "$WORK/l"; then ok "stage with a test key says so"; else bad "stage with a test key says so" "$WORK/l"; fi
n0="$(ncalls)"
if ! upload "$WORK/l" && grep -q 'not signed by the release key pinned' "$WORK/l" && [[ "$(ncalls)" -eq "$n0" ]]; then ok "upload refuses files not signed with the pinned key"; else bad "upload refuses a test key" "$WORK/l"; fi

printf 'tampered\n' >> "$STAGED/daal-relay-health-0.1.0-linux-amd64"
if ! upload "$WORK/l" && grep -q 'changed after it was staged' "$WORK/l"; then ok "upload refuses a staged file changed afterwards"; else bad "upload refuses a changed staged file" "$WORK/l"; fi

printf 'package main\n' > "$R/cmd/daal-relay-mgmt/main.go"
if ! stage "$WORK/keys/release.key" "$WORK/l" && grep -q 'no relayRelease variable' "$WORK/l"; then ok "stage refuses a management program that cannot state its release"; else bad "stage refuses a management program without relayRelease" "$WORK/l"; fi
printf 'package main\n\nvar relayRelease = "tree"\n' > "$R/cmd/daal-relay-mgmt/main.go"

# ---- the record scripts of published releases (review R9) -----------
# relay-v1.5.1.sh and relay-v1.6.0.sh need the real sing-box tarball, so
# the guard they call (publish_record_upload in publish.sh) is tested
# here on its own.
RD="$WORK/record"
mkdir -p "$RD/files"
printf 'published health\n' > "$RD/files/daal-relay-health-0.1.0-linux-amd64"
openssl pkeyutl -sign -inkey "$WORK/keys/release.key" -rawin -in "$RD/files/daal-relay-health-0.1.0-linux-amd64" \
  -out "$RD/files/daal-relay-health-0.1.0-linux-amd64.sig"
record_artifacts() { # record_artifacts PINNED_TAG > file
  echo "const PinnedRelayRelease = \"$1\""
  echo '		{'
  echo '			Name:      "daal-relay-health-0.1.0-linux-amd64",'
  echo "			Sha256:    \"$(sha "$RD/files/daal-relay-health-0.1.0-linux-amd64")\","
  echo "			SigHex:    \"$(od -An -tx1 -v "$RD/files/daal-relay-health-0.1.0-linux-amd64.sig" | tr -d ' \n')\","
  echo '		},'
}
record_artifacts relay-v1.6.0 > "$RD/artifacts.go"
record_artifacts relay-v1.7.0 > "$RD/artifacts-later.go"
record() { # record LOG ARTIFACTS REPO
  ( . "$R/tools/release/publish.sh"
    publish_record_upload "$3" relay-v1.6.0 relay-v1.6.0-mirror "$2" "$SRC" \
      "$RD/files/daal-relay-health-0.1.0-linux-amd64" "$RD/files/daal-relay-health-0.1.0-linux-amd64.sig" ) > "$1" 2>&1
}
RR="$FAKE_GH_STATE/record-owner/daal"
mkdir -p "$RR/commits"
touch "$RR/commits/$SRC"
n0="$(ncalls)"
if ! record "$WORK/l" "$RD/artifacts.go" record-owner/daal && grep -q 'never made again' "$WORK/l" &&
   ! calls_since "$n0" | grep -q -E 'release (create|upload)' && [[ ! -e "$RR/releases/relay-v1.6.0" ]]; then ok "record script: a missing published release is never made again"; else bad "record script: a missing release is never made again" "$WORK/l"; fi
n0="$(ncalls)"
if ! record "$WORK/l" "$RD/artifacts-later.go" record-owner/daal && grep -q 'does not pin relay-v1.6.0' "$WORK/l" &&
   [[ "$(ncalls)" -eq "$n0" ]]; then ok "record script: refused when the tree pins a later tag"; else bad "record script: refused when the tree pins a later tag" "$WORK/l"; fi
cp "$RD/files/daal-relay-health-0.1.0-linux-amd64" "$RD/keep"
printf 'a later build\n' > "$RD/files/daal-relay-health-0.1.0-linux-amd64"
n0="$(ncalls)"
if ! record "$WORK/l" "$RD/artifacts.go" record-owner/daal && grep -q 'is not the pinned relay-v1.6.0 file' "$WORK/l" &&
   [[ "$(ncalls)" -eq "$n0" ]]; then ok "record script: other bytes than the pin are refused before asking GitHub"; else bad "record script: other bytes are refused" "$WORK/l"; fi
cp "$RD/keep" "$RD/files/daal-relay-health-0.1.0-linux-amd64"
mkdir -p "$RR/tags" "$RR/releases/relay-v1.6.0" "$RR/releases/relay-v1.6.0-mirror"
echo "$SRC" > "$RR/tags/relay-v1.6.0"
echo "$SRC" > "$RR/tags/relay-v1.6.0-mirror"
cp "$RD/files/daal-relay-health-0.1.0-linux-amd64" "$RD/files/daal-relay-health-0.1.0-linux-amd64.sig" "$RR/releases/relay-v1.6.0-mirror/"
cp "$RD/files/daal-relay-health-0.1.0-linux-amd64" "$RR/releases/relay-v1.6.0/"
n0="$(ncalls)"
if record "$WORK/l" "$RD/artifacts.go" record-owner/daal &&
   [[ "$(calls_since "$n0" | grep -c -E 'release (create|upload)')" -eq 1 ]] &&
   cmp -s "$RR/releases/relay-v1.6.0/daal-relay-health-0.1.0-linux-amd64.sig" "$RD/files/daal-relay-health-0.1.0-linux-amd64.sig"; then ok "record script: the pinned bytes may fill a missing file"; else bad "record script: the pinned bytes may fill a missing file" "$WORK/l"; fi

# ---- the overwrite flag ----------------------------------------------
if grep -q 'OVERWRITE-FLAG' "$FAKE_GH_STATE/calls.log"; then bad "gh was never given the overwrite flag" "$FAKE_GH_STATE/calls.log"; else ok "gh was never given the overwrite flag"; fi
if grep -rn -e '--clobber' "$TREE/tools/release" --exclude-dir=test > "$WORK/l"; then bad "no script in tools/release names the overwrite flag" "$WORK/l"; else ok "no script in tools/release names the overwrite flag"; fi

# ---- pin-bump.py on scratch copies ------------------------------------
P="$WORK/pin"
for rel in publisher/deploy/cloudinit/artifacts.go client-ui/src/publisher/extraFamilies.ts test-rigs/worldbox/known-findings.json \
           $(python3 -c "import importlib.util,sys; s=importlib.util.spec_from_file_location('pb', sys.argv[1]); m=importlib.util.module_from_spec(s); s.loader.exec_module(m); print(' '.join(sorted(set(m.TAGGED) | set(m.PREVIOUS))))" "$TREE/tools/release/pin-bump.py"); do
  mkdir -p "$P/$(dirname "$rel")"
  cp "$TREE/$rel" "$P/$rel"
done
# The copy pins the throwaway key, so the test can sign a "release". It
# also starts with no second host, whatever the tree pins today, so the
# cases below count their changed lines from one known start.
python3 - "$P/publisher/deploy/cloudinit/artifacts.go" "$WORK/keys/release.pub" <<'PY'
import re, sys
p, pub = sys.argv[1], open(sys.argv[2]).read().strip()
s = open(p).read()
s2, n = re.subn(r"const DaalReleasePubKeyPEM = `-----BEGIN PUBLIC KEY-----\n.*?\n-----END PUBLIC KEY-----`",
                lambda m: "const DaalReleasePubKeyPEM = `" + pub + "`", s, flags=re.S)
assert n == 1
s2, n = re.subn(r'^const SecondHost = "[^"]*"$', 'const SecondHost = ""', s2, flags=re.M)
assert n == 1
s2, n = re.subn(r'^const SecondHostIsGitHub = (true|false)$', 'const SecondHostIsGitHub = false', s2, flags=re.M)
assert n == 1
open(p, "w").write(s2)
PY
OLD_TAG="$(sed -n 's/^const PinnedRelayRelease = "\(.*\)"$/\1/p' "$P/publisher/deploy/cloudinit/artifacts.go")"
NEW_TAG=relay-v9.9.9
PS="$WORK/pin-staged"
mkdir -p "$PS"
for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
  printf 'staged %s\n' "$n" > "$PS/$n"
  openssl pkeyutl -sign -inkey "$WORK/keys/release.key" -rawin -in "$PS/$n" -out "$PS/$n.sig"
  sha "$PS/$n" > "$PS/$n.sha256"
  od -An -tx1 -v "$PS/$n.sig" | tr -d ' \n' > "$PS/$n.sig.hex"
done
echo "$NEW_TAG" > "$PS/TAG"
PB=(python3 "$TREE/tools/release/pin-bump.py" --root "$P")
A="$P/publisher/deploy/cloudinit/artifacts.go"
cp "$A" "$WORK/artifacts.before"

if ! "${PB[@]}" > "$WORK/l" 2>&1; then ok "pin-bump: no flag is a usage error"; else bad "pin-bump: no flag is a usage error" "$WORK/l"; fi
for badhost in 'http://dl.example.org/{tag}/{file}' 'https://github.com/x/y/{tag}/{file}' 'https://objects.githubusercontent.com/{tag}/{file}' \
               'https://dl.example.org/{file}' 'https://dl.example.org/{tag}' 'https://dl.example.org/{tag}/{file}?x=1' 'https://dl.example.org/{tag}/"{file}'; do
  if ! "${PB[@]}" --second-host "$badhost" > "$WORK/l" 2>&1 && cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses second host $badhost"; else bad "pin-bump refuses second host $badhost" "$WORK/l"; fi
done
if ! "${PB[@]}" --repo 'not a repo' > "$WORK/l" 2>&1 && cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses a malformed --repo"; else bad "pin-bump refuses a malformed --repo" "$WORK/l"; fi
if ! "${PB[@]}" --tag relay-v1.0.0 --staged "$PS" > "$WORK/l" 2>&1 && cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses an older tag"; else bad "pin-bump refuses an older tag" "$WORK/l"; fi

# The stopgap second host on GitHub (owner, 2026-12-10): only with
# --github-for-now, only another repository's release address, and both
# constants move together.
OWN_REPO="$(sed -n 's/^const ReleaseRepo = "\(.*\)"$/\1/p' "$A")"
if ! "${PB[@]}" --github-for-now > "$WORK/l" 2>&1 && cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses --github-for-now alone"; else bad "pin-bump refuses --github-for-now alone" "$WORK/l"; fi
for badhost in "https://github.com/$OWN_REPO/releases/download/{tag}/{file}" 'https://github.com/x/y/{tag}/{file}' \
               'https://github.com/x/y/releases/download/{tag}-mirror/{file}' 'https://objects.githubusercontent.com/x/y/releases/download/{tag}/{file}'; do
  if ! "${PB[@]}" --github-for-now --second-host "$badhost" > "$WORK/l" 2>&1 && cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump --github-for-now refuses $badhost"; else bad "pin-bump --github-for-now refuses $badhost" "$WORK/l"; fi
done
if "${PB[@]}" --github-for-now --second-host 'https://github.com/other/files/releases/download/{tag}/{file}' > "$WORK/l" 2>&1 &&
   grep -q '^const SecondHost = "https://github.com/other/files/releases/download/{tag}/{file}"$' "$A" &&
   grep -q '^const SecondHostIsGitHub = true$' "$A" && grep -q 'a stopgap' "$WORK/l" &&
   [[ "$(diff "$WORK/artifacts.before" "$A" | grep -c '^[<>]')" -eq 4 ]]; then ok "pin-bump --github-for-now sets SecondHost and SecondHostIsGitHub, nothing else"; else bad "pin-bump --github-for-now" "$WORK/l"; fi
# Moving ReleaseRepo onto the repository the GitHub second host names
# needs --second-host in the same run (docs/release-runbook.md, Part 7
# step 2): alone it would leave one repository behind every address.
cp "$A" "$WORK/artifacts.gh"
if ! "${PB[@]}" --repo other/files > "$WORK/l" 2>&1 && grep -q 'give --second-host in the same run' "$WORK/l" &&
   cmp -s "$A" "$WORK/artifacts.gh"; then ok "pin-bump --repo refuses the second host's repository without --second-host, writes nothing"; else bad "pin-bump --repo onto the second host's repository" "$WORK/l"; fi
if "${PB[@]}" --repo other/files --github-for-now --second-host "https://github.com/$OWN_REPO/releases/download/{tag}/{file}" > "$WORK/l" 2>&1 &&
   grep -q '^const ReleaseRepo = "other/files"$' "$A" &&
   grep -qxF "const SecondHost = \"https://github.com/$OWN_REPO/releases/download/{tag}/{file}\"" "$A" &&
   grep -q '^const SecondHostIsGitHub = true$' "$A"; then ok "pin-bump --repo with --second-host moves both in one run"; else bad "pin-bump --repo with --second-host in one run" "$WORK/l"; fi
cp "$WORK/artifacts.gh" "$A"
if "${PB[@]}" --second-host 'https://dl.example.org/daal/{tag}/{file}' > "$WORK/l" 2>&1 &&
   grep -q '^const SecondHostIsGitHub = false$' "$A"; then ok "pin-bump: a host off GitHub sets SecondHostIsGitHub back to false"; else bad "pin-bump: SecondHostIsGitHub back to false" "$WORK/l"; fi
cp "$WORK/artifacts.before" "$A"

# A file signed with another key is refused, and nothing is written.
cp -r "$PS" "$WORK/pin-staged-other"
openssl pkeyutl -sign -inkey "$WORK/keys/other.key" -rawin -in "$PS/daal-relay-mgmt-0.1.0-linux-amd64" -out "$WORK/pin-staged-other/daal-relay-mgmt-0.1.0-linux-amd64.sig"
od -An -tx1 -v "$WORK/pin-staged-other/daal-relay-mgmt-0.1.0-linux-amd64.sig" | tr -d ' \n' > "$WORK/pin-staged-other/daal-relay-mgmt-0.1.0-linux-amd64.sig.hex"
if ! "${PB[@]}" --tag "$NEW_TAG" --staged "$WORK/pin-staged-other" > "$WORK/l" 2>&1 && grep -q 'not signed by the release key' "$WORK/l" &&
   cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses a file signed with another key, writes nothing"; else bad "pin-bump refuses another key" "$WORK/l"; fi

# A folder staged for another tag, or with no tag recorded (review R2).
cp -r "$PS" "$WORK/pin-staged-tag"
echo relay-v9.9.8 > "$WORK/pin-staged-tag/TAG"
if ! "${PB[@]}" --tag "$NEW_TAG" --staged "$WORK/pin-staged-tag" > "$WORK/l" 2>&1 && grep -q "was staged for relay-v9.9.8, not $NEW_TAG" "$WORK/l" &&
   cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses a folder staged for another tag, writes nothing"; else bad "pin-bump refuses another staged tag" "$WORK/l"; fi
rm "$WORK/pin-staged-tag/TAG"
if ! "${PB[@]}" --tag "$NEW_TAG" --staged "$WORK/pin-staged-tag" > "$WORK/l" 2>&1 && grep -q 'has no TAG file' "$WORK/l" &&
   cmp -s "$A" "$WORK/artifacts.before"; then ok "pin-bump refuses a folder with no tag recorded"; else bad "pin-bump refuses a folder with no tag recorded" "$WORK/l"; fi

if "${PB[@]}" --repo new-owner/daal --second-host 'https://dl.example.org/daal/{tag}/{file}' > "$WORK/l" 2>&1 &&
   grep -q '^const ReleaseRepo = "new-owner/daal"$' "$A" && grep -q '^const SecondHost = "https://dl.example.org/daal/{tag}/{file}"$' "$A" &&
   grep -q "^const PinnedRelayRelease = \"$OLD_TAG\"$" "$A" &&
   grep -q '^const SecondHostIsGitHub = false$' "$A" &&
   [[ "$(diff "$WORK/artifacts.before" "$A" | grep -c '^[<>]')" -eq 4 ]]; then ok "pin-bump --repo --second-host changes two constants and nothing else"; else bad "pin-bump --repo --second-host" "$WORK/l"; fi

if "${PB[@]}" --tag "$NEW_TAG" --staged "$PS" > "$WORK/l" 2>&1; then ok "pin-bump --tag runs"; else bad "pin-bump --tag runs" "$WORK/l"; fi
repinned=1
grep -q "^const PinnedRelayRelease = \"$NEW_TAG\"$" "$A" || repinned=0
for n in sing-box-1.13.12-linux-amd64 daal-relay-health-0.1.0-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64; do
  # every entry for this name carries the staged hash and signature
  want="$(cat "$PS/$n.sha256") $(cat "$PS/$n.sig.hex")"
  got="$(awk -v n="\"$n\"" 'index($0,"Name:") && index($0,n){f=1} f&&/Sha256:/{split($0,a,"\""); s=a[2]} f&&/SigHex:/{split($0,a,"\""); print s" "a[2]; f=0}' "$A" | sort -u)"
  [[ "$got" == "$want" ]] || repinned=0
done
if [[ "$repinned" -eq 1 ]]; then ok "pin-bump --tag: every entry has the staged hash and signature, PinnedRelayRelease moved"; else bad "pin-bump --tag repins" "$WORK/l"; fi
left=0
for rel in $(python3 -c "import importlib.util,sys; s=importlib.util.spec_from_file_location('pb', sys.argv[1]); m=importlib.util.module_from_spec(s); s.loader.exec_module(m); print(' '.join(m.TAGGED))" "$TREE/tools/release/pin-bump.py"); do
  grep -q "$NEW_TAG" "$P/$rel" || left=1
done
history_kept=1
if grep -q "the pin bump to $OLD_TAG" "$TREE/publisher/deploy/cloudinit/template_test.go"; then
  grep -q "the pin bump to $OLD_TAG" "$P/publisher/deploy/cloudinit/template_test.go" || history_kept=0
fi
# PIN-KEEP-HISTORY: the rig driver's spec reference keeps its file name.
if grep -qF "(specs/$OLD_TAG.md 3.1)" "$TREE/test-rigs/worldbox/driver/run.go"; then
  grep -qF "(specs/$OLD_TAG.md 3.1)" "$P/test-rigs/worldbox/driver/run.go" || history_kept=0
fi
if [[ "$left" -eq 0 && "$history_kept" -eq 1 ]]; then ok "pin-bump --tag renames the tag in every TAGGED file and keeps the history line"; else bad "pin-bump renames TAGGED files"; fi
if ! "${PB[@]}" --tag "$NEW_TAG" --staged "$PS" > "$WORK/l" 2>&1; then ok "pin-bump refuses the tag already pinned"; else bad "pin-bump refuses the tag already pinned" "$WORK/l"; fi

# The release before the pinned one (RR-REL1): CI's PREVIOUS_RELEASE, the
# rig's previous.* default and the lines that name it get the OUTGOING
# tag, never the new one; a rename there would make the previous.* worlds
# quietly run the new release. A second bump shows they follow the tag
# that was pinned, not the one they named before.
prev_names() {  # $1 = the tag every previous-release place must name
  local t="$1" r=1
  grep -qxF "          PREVIOUS_RELEASE: $t" "$P/.github/workflows/gate.yml" || r=0
  grep -qF "/dist-release/$t}\"" "$P/test-rigs/worldbox/e2e.sh" || r=0
  grep -qF "dist-release/$t after the pin moved on" "$P/test-rigs/worldbox/run.sh" || r=0
  grep -qF -- "--mgmt=previous:../../dist-release/$t " "$P/test-rigs/worldbox/README.md" || r=0
  grep -qF "\`WB_PREVIOUS_DIR\` (default \`dist-release/$t\`)" "$P/test-rigs/worldbox/README.md" || r=0
  [[ "$r" -eq 1 ]]
}
if prev_names "$OLD_TAG" && grep -qF "gh release download $NEW_TAG " "$P/.github/workflows/gate.yml" &&
   ! grep -qF "PREVIOUS_RELEASE: $NEW_TAG" "$P/.github/workflows/gate.yml"; then
  ok "pin-bump --tag: the previous release stays the outgoing $OLD_TAG, the pinned download moves to $NEW_TAG"
else bad "pin-bump --tag: the previous release is the outgoing tag" "$WORK/l"; fi
NEXT_TAG=relay-v10.0.0
cp -r "$PS" "$WORK/pin-staged-next"
echo "$NEXT_TAG" > "$WORK/pin-staged-next/TAG"
if "${PB[@]}" --tag "$NEXT_TAG" --staged "$WORK/pin-staged-next" > "$WORK/l" 2>&1 && prev_names "$NEW_TAG" &&
   grep -q "^const PinnedRelayRelease = \"$NEXT_TAG\"$" "$A"; then
  ok "pin-bump --tag again: the previous release moves to the outgoing $NEW_TAG"
else bad "pin-bump --tag again: the previous release moves to the outgoing tag" "$WORK/l"; fi
# A place that no longer names the previous release stops the bump before anything is written.
cp "$A" "$WORK/artifacts.next"
sed -i 's/after the pin moved on/after the pin moved/' "$P/test-rigs/worldbox/run.sh"
cp -r "$WORK/pin-staged-next" "$WORK/pin-staged-last"
echo relay-v10.0.1 > "$WORK/pin-staged-last/TAG"
if ! "${PB[@]}" --tag relay-v10.0.1 --staged "$WORK/pin-staged-last" > "$WORK/l" 2>&1 && grep -q 'previous release is not named exactly once' "$WORK/l" &&
   cmp -s "$A" "$WORK/artifacts.next"; then ok "pin-bump refuses a tree whose previous-release line was reworded, writes nothing"
else bad "pin-bump refuses a reworded previous-release line" "$WORK/l"; fi

# build-apk.sh's own refusal tests: fixtures in a scratch folder, throwaway
# key stores, never a Gradle build (it sets DAAL_APK_STOP_BEFORE_BUILD).
# Nothing else ran them: the env names it clears, the word-list copies
# compared in both branches, the no-flock line and the F17 stay-on parts
# of the merged manifest are proven here.
if bash "$TREE/tools/release/build-apk.sh" --self-test > "$WORK/apk-self" 2>&1 &&
   grep -q '^self-test: [0-9]* ok, 0 wrong$' "$WORK/apk-self"; then
  ok "build-apk.sh --self-test: $(tail -1 "$WORK/apk-self")"
else bad "build-apk.sh --self-test" "$WORK/apk-self"; fi

echo
echo "$PASS passed, $FAIL failed"
[[ "$FAIL" -eq 0 ]]
