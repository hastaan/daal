#!/usr/bin/env bash
# CI: forbid user-visible hard-coded English strings in UI source.
# Called by `./daal release-check` and the lint workflow.
#
# Strategy: scan every .ts/.tsx file under client-ui/src, *outside* the
# i18n catalogs and dev/test fixtures, with comments blanked out. Any
# line that holds a double-quoted English string of >= 12 letters is
# flagged.
#
# False positives are silenced by:
#   - Skipping i18n catalogs (the source-of-truth)
#   - Skipping comments (line comments and /* */ blocks, JSX ones too)
#   - Skipping test files and the dev-only harness
#   - An explicit allow-list (`tools/i18n-allowlist.txt`): a hit that
#     contains one of its lines as a substring is skipped

set -euo pipefail

cd "$(dirname "$0")/.."

ALLOWLIST="tools/i18n-allowlist.txt"

# Hard precondition. The scan below ends in `|| true` (a no-match from
# grep is exit 1 and must not abort the loop), which would also swallow
# exit 127 for a missing tool, making "no hits" and "no scanner"
# indistinguishable; `set -euo pipefail` does not catch it inside a
# process substitution. So the tools are checked first. The scan is
# plain awk and grep (no ripgrep), so it runs the same on every machine.
for tool in awk grep find; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "[check-hardcoded-strings] FAIL: $tool is not available" >&2
        exit 2
    fi
done

# Every screen (GATE-STRINGS, wave 7). It used to scan a hand-kept list of
# D-2 surfaces; a screen nobody added to the list was never checked. Now
# all of client-ui/src, except what never reaches a person:
#   - client-ui/src/harness: the dev-only scenario catalog and fakes
#     (isHarnessActive; screenshots and the DevPicker);
#   - client-ui/src/test and every *.test.ts / *.test.tsx;
#   - client-ui/src/i18n (the catalogs are the source of truth) and
#     client-ui/src/assets (fonts and their licence texts).
SCAN_ROOT="client-ui/src"
EXCLUDE_DIRS=(
    "client-ui/src/harness"
    "client-ui/src/test"
    "client-ui/src/i18n"
    "client-ui/src/assets"
)
for p in "$SCAN_ROOT" "${EXCLUDE_DIRS[@]}"; do
    # A missing path is a hard failure, not a skip: a rename must not
    # shrink (or, for an exclusion, silently widen) this gate.
    if [ ! -e "$p" ]; then
        echo "[check-hardcoded-strings] FAIL: path does not exist: $p" >&2
        echo "  Update SCAN_ROOT / EXCLUDE_DIRS in $0 to match the current tree." >&2
        exit 2
    fi
done
# Pattern: a string literal of >= 12 ASCII letters (with spaces),
# wrapped in double quotes. The search is conservative but catches the
# common offenders ("Connect to Daal", "Add a route", etc.).
PATTERN='"[A-Z][A-Za-z][A-Za-z ]{10,}"'

# The allow-list: one substring per line; blank lines and '#' lines are
# not patterns (a blank pattern would match every line). A hit is
# skipped when it contains any of them.
ALLOW_PATTERNS="$(grep -vE '^[[:space:]]*(#|$)' "$ALLOWLIST" || true)"

# strip_comments <file>: prints path:line:code for every line, with
# /* ... */ blocks (JSX {/* ... */} included, across lines) blanked out
# and a line whose first characters are // dropped. A comment renders
# nothing to anybody; quoting a button's words in one is fine. A "/*"
# inside a string literal makes the rest of that string look like a
# comment: that can only hide a hit, never invent one.
strip_comments() {
    awk -v f="$1" '
        {
            line = $0; out = ""
            while (length(line) > 0) {
                if (inblk) {
                    i = index(line, "*/")
                    if (i == 0) { line = "" } else { line = substr(line, i + 2); inblk = 0 }
                } else {
                    i = index(line, "/*")
                    if (i == 0) { out = out line; line = "" } else { out = out substr(line, 1, i - 1); line = substr(line, i + 2); inblk = 1 }
                }
            }
            if (out ~ /^[[:space:]]*\/\//) out = ""
            print f ":" FNR ":" out
        }' "$1"
}

found=0
find_args=()
for d in "${EXCLUDE_DIRS[@]}"; do find_args+=(-path "$d" -prune -o); done
while IFS= read -r line; do
    if [ -n "$ALLOW_PATTERNS" ] && printf '%s\n' "$line" | grep -qF -- "$ALLOW_PATTERNS"; then
        continue
    fi
    echo "$line"
    found=1
done < <(
    find "$SCAN_ROOT" "${find_args[@]}" -type f \( -name '*.ts' -o -name '*.tsx' \) \
        ! -name '*.test.ts' ! -name '*.test.tsx' -print | LC_ALL=C sort |
    while IFS= read -r f; do strip_comments "$f"; done |
    grep -E -- "^[^:]+:[0-9]+:.*$PATTERN" || true
)

if [ "$found" -ne 0 ]; then
    echo
    echo "ERROR: hard-coded user-visible strings found above." >&2
    echo "Move them to client-shared/i18n/{en,fa}.json (or platform mirror)." >&2
    echo "If a hit is a false positive, add it to $ALLOWLIST." >&2
    exit 1
fi

echo "[check-hardcoded-strings] OK — no screen in client-ui/src has a hard-coded user-visible string."
