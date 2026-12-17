#!/usr/bin/env bash
# tools/deploy-landing.sh: build landing/ and push to the `gh-pages`
# branch so GitHub Pages can serve it from https://<owner>.github.io/<name>/.
# The repository comes from one setting (tools/release/repo.sh).
#
# Only the owner or the lead runs this (it publishes). Before it builds,
# it checks that the page offers only files that work and exist
# (landing/check-downloads.mjs, PUB-DL): every file listed in
# landing/src/published.json must be in that release on GitHub with the
# listed size. If GitHub cannot be asked, nothing is published.
#
# We use the gh-pages branch method rather than `/docs` on main because
# `docs/` already contains markdown documentation (handovers, threat
# model, ADRs) that we don't want to mix with the static landing site.
#
# The deploy goes through a worktree on /tmp so the working tree of
# main is never touched.
#
# Usage:
#   bash tools/deploy-landing.sh           # build + commit + push gh-pages
#   bash tools/deploy-landing.sh --dry-run # build only, don't push
#
# First-time setup on github.com:
#   Settings → Pages → Source: "Deploy from a branch"
#                     → Branch: gh-pages / (root) → Save
#
# After the first push the site goes live in about a minute.
#
# Run it through tools/heavy.sh (it runs npm install and the build).

set -euo pipefail

# The preview build (made-up files, landing/fixtures/) is never published.
if [ -n "${DAAL_LANDING_FIXTURE:-}" ]; then
  echo "FATAL: DAAL_LANDING_FIXTURE is set: that is the preview with made-up files. Unset it; the page is built from landing/src/published.json only." >&2
  exit 1
fi

DRY_RUN=0
if [ "${1:-}" = "--dry-run" ]; then
  DRY_RUN=1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LANDING="$ROOT/landing"
# shellcheck source=tools/release/repo.sh
. "$ROOT/tools/release/repo.sh"
REPO="$(daal_release_repo)"
SITE_URL="https://${REPO%%/*}.github.io/${REPO#*/}/"
export DAAL_RELEASE_REPO="$REPO"
WORKTREE="$(mktemp -d -t daal-ghpages-XXXX)"
trap 'echo "==> cleanup worktree $WORKTREE"; git -C "$ROOT" worktree remove --force "$WORKTREE" 2>/dev/null || rm -rf "$WORKTREE"' EXIT

if [ ! -d "$LANDING" ]; then
  echo "FATAL: $LANDING does not exist" >&2
  exit 1
fi

echo "==> check what the page offers (landing/check-downloads.mjs)"
TAG="$(node -e 'console.log(JSON.parse(require("fs").readFileSync(process.argv[1], "utf8")).tag)' "$LANDING/src/published.json")"
if [ -n "$TAG" ]; then
  PUBLISHED="$(mktemp)"
  if ! gh release view "$TAG" --repo "$REPO" --json tagName,isDraft,assets > "$PUBLISHED"; then
    echo "FATAL: could not read release $TAG of $REPO; the page would link to it. Nothing published." >&2
    exit 1
  fi
  node "$LANDING/check-downloads.mjs" --published "$PUBLISHED"
  rm -f "$PUBLISHED"
else
  node "$LANDING/check-downloads.mjs"
fi

echo "==> npm install (landing/)"
( cd "$LANDING" && npm install --no-audit --no-fund )

echo "==> npm run build (landing/)"
( cd "$LANDING" && npm run build )

if [ "$DRY_RUN" = 1 ]; then
  echo "==> dry-run; skipping git work"
  echo "Built dist/ at $LANDING/dist:"
  ls -la "$LANDING/dist"
  exit 0
fi

cd "$ROOT"

# Ensure the gh-pages branch exists. If absent, create an empty orphan
# branch — gh-pages should NEVER carry main's source tree.
if ! git rev-parse --verify gh-pages >/dev/null 2>&1; then
  if git ls-remote --exit-code --heads origin gh-pages >/dev/null 2>&1; then
    echo "==> fetching existing remote gh-pages"
    git fetch origin gh-pages:gh-pages
  else
    echo "==> creating new orphan gh-pages branch"
    # Stage a worktree, init the orphan, drop one placeholder commit
    # so git worktree add can attach to it on subsequent runs.
    git worktree add --detach "$WORKTREE" HEAD >/dev/null
    (
      cd "$WORKTREE"
      git checkout --orphan gh-pages
      git rm -rf --cached . >/dev/null 2>&1 || true
      find . -mindepth 1 -maxdepth 1 -not -name '.git' -exec rm -rf {} +
      echo "Daal landing page: $SITE_URL" > README.md
      touch .nojekyll
      git add README.md .nojekyll
      # The author is whoever runs this (git's own settings). No name or
      # mail address is written into this script.
      git commit -m "init gh-pages branch"
    )
    git worktree remove --force "$WORKTREE"
  fi
fi

echo "==> checking out gh-pages into temporary worktree"
git worktree add "$WORKTREE" gh-pages

echo "==> wiping previous site contents"
find "$WORKTREE" -mindepth 1 -maxdepth 1 -not -name '.git' -exec rm -rf {} +

echo "==> copying landing/dist/ → worktree"
cp -R "$LANDING/dist/." "$WORKTREE/"

# .nojekyll disables Jekyll processing on GitHub Pages. Without it,
# Jekyll would refuse to serve any file/folder beginning with an
# underscore. Vite's hashed asset names don't use underscores but this
# is still the safest default.
touch "$WORKTREE/.nojekyll"

# CNAME (optional). Uncomment if you wire a custom domain.
# echo "daal.example.org" > "$WORKTREE/CNAME"

cd "$WORKTREE"
git add -A
if git diff --cached --quiet; then
  echo "==> no changes to publish; gh-pages already up to date"
  exit 0
fi
git commit -m "publish landing page (${TAG:-no downloads})"

ORIGIN_URL="$(git -C "$ROOT" remote get-url origin 2>/dev/null || true)"
case "$ORIGIN_URL" in
  *"$REPO"|*"$REPO.git"|*"$REPO/") ;;
  *) echo "FATAL: origin is '$ORIGIN_URL' but the repository setting says $REPO. Not pushing." >&2; exit 1 ;;
esac

echo "==> pushing gh-pages → origin"
echo "    (this command requires push permission on $REPO; origin must be that repository)"
echo "    git push origin gh-pages"
echo ""
echo "If you'd rather review locally first, run the push by hand:"
echo "    cd $WORKTREE && git log -1 --stat"
echo "    git push origin gh-pages"
echo ""
read -r -p "Push now? [y/N] " ans
if [ "${ans:-N}" = "y" ] || [ "${ans:-N}" = "Y" ]; then
  git push origin gh-pages
  echo "==> pushed"
  echo ""
  echo "First-time GitHub Pages setup (only once per repo):"
  echo "  Settings → Pages → Source: 'Deploy from a branch'"
  echo "                  → Branch: gh-pages / (root) → Save"
  echo ""
  echo "Site URL: $SITE_URL"
else
  echo "==> not pushed; gh-pages branch updated locally"
fi
