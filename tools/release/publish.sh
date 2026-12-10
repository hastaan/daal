#!/usr/bin/env bash
# Publishing relay release files on GitHub, without ever replacing a
# published file. Sourced by the relay release scripts; not run alone.
#
# The rule it enforces (REL-CLOBBER). A pin is (address, SHA-256,
# signature). Once a file is published under a tag, apps and CI pin its
# hash. New bytes under the same address would break every relay set up
# from those pins ("artifact verification failed" on a server somebody
# pays for), and a cache could still hand out the old bytes to a new pin.
# So:
#
#   * a release that does not exist yet is created, with its tag on the
#     commit given (gh release create --target);
#   * a release that is still a draft is refused: it is not public, and
#     gh release create leaves one when it is stopped half way;
#   * a release that exists must have its tag on the commit given, and is
#     compared file by file with what is
#     staged: a file with the same SHA-256 is left alone, a file that is
#     not there yet is added, and a file with DIFFERENT bytes stops
#     everything before anything is uploaded;
#   * gh's overwrite flag is never passed (tools/release/test checks
#     that no script in this folder contains it).
#
# Two steps, so that one bad file stops the upload of every tag:
#   publish_plan REPO TAG TARGET PLANFILE FILE...   compare, write the plan; 1 = refuse
#                                                   (TARGET "-": compare only)
#   publish_apply REPO TAG TARGET NOTES PLANFILE    do what the plan says
#
# Every gh call goes through "gh" on PATH, so the tests put a fake one
# first (tools/release/test/fake-gh).

# publish_sha256 FILE: the file's SHA-256, lowercase hex.
publish_sha256() {
  sha256sum "$1" | awk '{print $1}'
}

# publish_tag_commit REPO TAG: prints the commit the tag points at, or
# nothing when the tag does not exist. Returns 1 when GitHub could not
# be asked (so "absent" is never guessed from a failed call).
publish_tag_commit() {
  local repo=$1 tag=$2 line sha type
  # matching-refs answers [] for a missing tag (not an error), so a
  # failure here is a real failure. It matches by prefix, hence the
  # exact select.
  line="$(gh api "repos/$repo/git/matching-refs/tags/$tag" \
    --jq ".[] | select(.ref == \"refs/tags/$tag\") | .object.sha + \" \" + .object.type")" || return 1
  [[ -z "$line" ]] && return 0
  sha=${line%% *}
  type=${line#* }
  if [[ "$type" == "tag" ]]; then
    # An annotated tag points at a tag object; follow it to the commit.
    sha="$(gh api "repos/$repo/git/tags/$sha" --jq '.object.sha')" || return 1
  fi
  printf '%s\n' "$sha"
}

publish_plan() {
  local repo=$1 tag=$2 target=$3 plan=$4
  shift 4
  local work err names f name dl got want tagged
  work="$(mktemp -d)"
  err="$work/err"
  names="$work/names"
  : > "$plan"

  # The first line says whether the release is a draft, the rest are
  # its file names. gh finds a draft by its tag too, and gh release
  # create leaves one behind when it is stopped between making the draft
  # and publishing it. A draft is not public and has no tag yet, so it
  # must never count as published (2026-12-09, review R1).
  if gh release view "$tag" --repo "$repo" --json assets,isDraft,tagName \
       --jq '(if .isDraft then "draft" else "public" end), .assets[].name' > "$work/view" 2> "$err"; then
    local state
    state="$(head -n 1 "$work/view")"
    tail -n +2 "$work/view" > "$names"
    if [[ "$state" == "draft" ]]; then
      echo "DRAFT" >> "$plan"
    elif [[ "$state" != "public" ]]; then
      echo "$tag: gh did not say whether the release is a draft. Nothing was uploaded." >&2
      rm -rf "$work"
      return 1
    elif [[ "$target" != "-" ]]; then
      # A published release has its tag. It must be on the commit this
      # run would put it on, as for a new release below.
      if ! tagged="$(publish_tag_commit "$repo" "$tag")"; then
        echo "$tag: could not ask $repo which commit the tag is on. Nothing was uploaded." >&2
        rm -rf "$work"
        return 1
      fi
      if [[ "$tagged" != "$target" ]]; then
        echo "DIFFERENT-TAG $tag on=${tagged:-none} want=$target" >> "$plan"
      fi
    fi
    for f in "$@"; do
      name="$(basename "$f")"
      want="$(publish_sha256 "$f")"
      if ! grep -Fxq -- "$name" "$names"; then
        echo "MISSING $f" >> "$plan"
        continue
      fi
      dl="$work/dl-$name"
      mkdir -p "$dl"
      if ! gh release download "$tag" --repo "$repo" --pattern "$name" --dir "$dl" > /dev/null 2>> "$err" ||
         [[ ! -f "$dl/$name" ]]; then
        echo "$tag: $name is published but could not be read back to compare it." >&2
        sed 's/^/  gh: /' "$err" >&2
        rm -rf "$work"
        return 1
      fi
      got="$(publish_sha256 "$dl/$name")"
      if [[ "$got" == "$want" ]]; then
        echo "SAME $f" >> "$plan"
      else
        echo "DIFFERENT $f published=$got staged=$want" >> "$plan"
      fi
      rm -rf "$dl"
    done
    # A published file that is not staged stays as it is; say so.
    while IFS= read -r name; do
      [[ -z "$name" ]] && continue
      local staged_it=0
      for f in "$@"; do [[ "$(basename "$f")" == "$name" ]] && staged_it=1; done
      [[ "$staged_it" -eq 0 ]] && echo "EXTRA $name" >> "$plan"
    done < "$names"
  elif grep -qi 'release not found' "$err" && [[ "$target" == "-" ]]; then
    # Only comparing (TARGET "-"): there is nothing to compare with.
    echo "ABSENT" >> "$plan"
  elif grep -qi 'release not found' "$err"; then
    # No release. The tag may still exist (made by hand, or by a
    # release that was deleted); then it must already be on TARGET.
    if ! tagged="$(publish_tag_commit "$repo" "$tag")"; then
      echo "$tag: could not ask $repo whether the tag exists. Nothing was uploaded." >&2
      rm -rf "$work"
      return 1
    fi
    if [[ -n "$tagged" && "$tagged" != "$target" ]]; then
      echo "DIFFERENT-TAG $tag on=$tagged want=$target" >> "$plan"
    else
      # gh can only put a new tag on a commit GitHub already has.
      if [[ -z "$tagged" ]] &&
         [[ "$(gh api "repos/$repo/commits/$target" --jq '.sha' 2> /dev/null)" != "$target" ]]; then
        echo "NO-COMMIT $target" >> "$plan"
      else
        echo "CREATE" >> "$plan"
        for f in "$@"; do echo "MISSING $f" >> "$plan"; done
      fi
    fi
  else
    echo "$tag: could not ask $repo about this release. Nothing was uploaded." >&2
    sed 's/^/  gh: /' "$err" >&2
    rm -rf "$work"
    return 1
  fi
  rm -rf "$work"

  # Say what the plan is, and refuse if any of it is wrong.
  local bad=0 kind rest
  while read -r kind rest; do
    case "$kind" in
      CREATE)        echo "  $repo $tag: new release, tag on $target" ;;
      ABSENT)        echo "  $repo $tag: not published"; bad=1 ;;
      SAME)          echo "  $repo $tag: $(basename "${rest%% *}") already published, same bytes" ;;
      MISSING)       echo "  $repo $tag: $(basename "${rest%% *}") to upload" ;;
      EXTRA)         echo "  $repo $tag: $rest is published but not staged (left as it is)" ;;
      DIFFERENT)     echo "  $repo $tag: REFUSED: $(basename "${rest%% *}") is published with other bytes (${rest#* })"; bad=1 ;;
      DIFFERENT-TAG) echo "  $repo $tag: REFUSED: the tag exists on another commit (${rest#* })"; bad=1 ;;
      DRAFT)         echo "  $repo $tag: REFUSED: the release is a draft, so nothing in it is public (an upload that was stopped?). Delete the draft on GitHub, then run this again."; bad=1 ;;
      NO-COMMIT)     echo "  $repo $tag: REFUSED: commit $rest is not in $repo. Push it first, or pass --tag-commit with a commit that is there."; bad=1 ;;
    esac
  done < "$plan"
  return "$bad"
}

publish_apply() {
  local repo=$1 tag=$2 target=$3 notes=$4 plan=$5
  local kind rest create=0
  local -a missing=()
  while read -r kind rest; do
    case "$kind" in
      CREATE) create=1 ;;
      MISSING) missing+=("$rest") ;;
      DIFFERENT|DIFFERENT-TAG|NO-COMMIT|ABSENT|DRAFT)
        echo "publish_apply: the plan for $tag holds a refusal; nothing uploaded" >&2
        return 1 ;;
    esac
  done < "$plan"
  if [[ "$create" -eq 1 ]]; then
    gh release create "$tag" --repo "$repo" --title "$tag" --notes-file "$notes" --target "$target" "${missing[@]}"
  elif [[ "${#missing[@]}" -gt 0 ]]; then
    # Adds files the release does not have. Without the overwrite flag gh
    # refuses a name that is already there, so this can only add.
    gh release upload "$tag" --repo "$repo" "${missing[@]}"
  else
    echo "  $repo $tag: nothing to upload"
  fi
}

# publish_pinned_field ARTIFACTS_GO NAME FIELD: the value of FIELD
# (Sha256 or SigHex) in the first entry for NAME in artifacts.go.
publish_pinned_field() {
  awk -v n="\"$2\"" -v k="$3:" '
    index($0, "Name:") && index($0, n) { f = 1 }
    f && index($0, k) { s = $0; sub(/^[^"]*"/, "", s); sub(/".*/, "", s); print s; exit }
  ' "$1"
}

# publish_record_upload REPO TAG MIRROR_TAG ARTIFACTS_GO TARGET FILE...
#
# For the scripts that record releases already published and pinned
# (relay-v1.5.1.sh, relay-v1.6.0.sh). Run from a later tree they build
# other bytes, and a missing release would be made again under the old
# name with those bytes and the tag on today's commit: every relay pinned
# to the old tag would refuse the files. So they may only add a file that
# is missing from a release that is there, and only the pinned bytes
# (2026-12-09, review R9):
#   * artifacts.go must pin TAG, and every program file must have its
#     pinned SHA-256 and every .sig its pinned signature;
#   * a release that is not there is never made again.
publish_record_upload() {
  local repo=$1 tag=$2 mirror=$3 artifacts=$4 target=$5
  shift 5
  local f name base want got plan_main plan_mirror notes ok=1
  if ! grep -q "^const PinnedRelayRelease = \"$tag\"" "$artifacts"; then
    echo "Refused: $artifacts does not pin $tag, so these files cannot be checked against the published ones. Nothing was uploaded." >&2
    return 1
  fi
  for f in "$@"; do
    name="$(basename "$f")"
    if [[ "$name" == *.sig ]]; then
      base="${name%.sig}"
      want="$(publish_pinned_field "$artifacts" "$base" SigHex)"
      got="$(od -An -tx1 -v "$f" | tr -d ' \n')"
    else
      base="$name"
      want="$(publish_pinned_field "$artifacts" "$base" Sha256)"
      got="$(publish_sha256 "$f")"
    fi
    if [[ -z "$want" || "$got" != "$want" ]]; then
      echo "Refused: $name is not the pinned $tag file (a build from a later tree?). Nothing was uploaded." >&2
      return 1
    fi
  done
  plan_main="$(mktemp)"
  plan_mirror="$(mktemp)"
  publish_plan "$repo" "$tag" "$target" "$plan_main" "$@" || ok=0
  publish_plan "$repo" "$mirror" "$target" "$plan_mirror" "$@" || ok=0
  if grep -q '^CREATE' "$plan_main" "$plan_mirror"; then
    echo "Refused: $tag is published and pinned; a missing release is never made again from this script." >&2
    ok=0
  fi
  if [[ "$ok" -ne 1 ]]; then
    rm -f "$plan_main" "$plan_mirror"
    echo "Refused: nothing was uploaded. A published file is never replaced." >&2
    return 1
  fi
  notes="$(mktemp)"
  echo "Daal relay artifacts $tag" > "$notes"
  publish_apply "$repo" "$tag" "$target" "$notes" "$plan_main" &&
    publish_apply "$repo" "$mirror" "$target" "$notes" "$plan_mirror"
  ok=$?
  rm -f "$notes" "$plan_main" "$plan_mirror"
  return "$ok"
}
