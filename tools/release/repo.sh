#!/usr/bin/env bash
# Prints the GitHub repository ("owner/name") that Daal's code and
# releases live in. Every release and landing script asks this one place,
# so moving the repository is one setting, not a search through scripts.
#
# The answer, in order:
#   1. DAAL_RELEASE_REPO, when it is set (for example during a move);
#   2. ReleaseRepo in publisher/deploy/cloudinit/artifacts.go, the
#      repository the relay download addresses are built from;
#   3. the repository named in the first relay download address there
#      (a tree from before ReleaseRepo existed).
# It stops with an error when none gives a well-formed name.
#
#   tools/release/repo.sh              # prints owner/name
#   . tools/release/repo.sh; daal_release_repo   # from another script

daal_release_repo() {
  local root artifacts repo=""
  root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
  artifacts="$root/publisher/deploy/cloudinit/artifacts.go"
  if [[ -n "${DAAL_RELEASE_REPO:-}" ]]; then
    repo="$DAAL_RELEASE_REPO"
  elif [[ -f "$artifacts" ]]; then
    repo="$(sed -n 's/^const ReleaseRepo *= *"\([^"]*\)".*/\1/p' "$artifacts" | head -n 1)"
    if [[ -z "$repo" ]]; then
      repo="$(grep -o 'https://github\.com/[^/"]*/[^/"]*/releases/download/' "$artifacts" | head -n 1 |
        sed 's#^https://github\.com/\([^/]*/[^/]*\)/releases/download/$#\1#')"
    fi
  fi
  if [[ ! "$repo" =~ ^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$ ]]; then
    echo "repo.sh: no usable repository name (got '${repo}'). Set DAAL_RELEASE_REPO=owner/name." >&2
    return 1
  fi
  printf '%s\n' "$repo"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  set -euo pipefail
  daal_release_repo
fi
