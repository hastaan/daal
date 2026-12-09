#!/usr/bin/env bash
# The redaction gate: the diagnostics report must never carry an address,
# a host name, a user id, a password, a key or the name of a network.
#
# The report is what a person inside Iran copies and pastes into a
# messenger when something does not work. Until 2026-12 this gate grepped
# a sample written by hand in May, which no engine change could ever make
# red. Now it builds the report the app really exports, from a real store
# that holds known secrets (core/abi/diagnostics_redaction_test.go), and
# greps that output here with its own patterns as well as the exact
# values the test planted.
#
# It FAILS, never passes, when it cannot do its job: a missing tool, a
# report that was not written, or a grep that cannot find a pattern it
# must find (checked first, on a line made to match).
#
# Usage:
#   tools/check-diagnostics-redaction.sh [extra-report.json ...]
#       build a fresh report and check it, then check any files given
#   DAAL_DIAG_SAMPLE_UPDATE=1 tools/check-diagnostics-redaction.sh
#       also copy the fresh report over the sample in
#       test-rigs/snapshots-d2/fixtures/ (a readable example of today's
#       report; it is checked on every run as well)
#
# Exit: 0 clean, 1 something leaked or the test failed, 2 the gate
# could not run.

set -uo pipefail

cd "$(dirname "$0")/.." || exit 2
REPO="$(pwd)"
SAMPLE="test-rigs/snapshots-d2/fixtures/diagnostics-export-sample.json"
TEST='^TestDiagnosticsReport_FromARealStoreCarriesNoSecrets$'

say()  { echo "[check-diagnostics-redaction] $*"; }
cant() { say "CANNOT RUN: $*"; say "this is a failure, not a pass: nothing was checked"; exit 2; }

for tool in go grep mktemp; do
  command -v "$tool" >/dev/null 2>&1 || cant "'$tool' is not installed"
done

# Patterns that must not appear in any report. GNU grep -E syntax.
FORBIDDEN=(
  '\b([0-9]{1,3}\.){3}[0-9]{1,3}\b'                                      # an IPv4 address
  '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}' # a UUID
  '[0-9a-fA-F]{32}'                                                      # a raw key or fingerprint
  '[a-z0-9]+://'                                                         # a link
  '(cloudfront|akamaihd)\.net'                                           # a CDN front
  'example\.(org|net|com)'                                               # a test host name
  # An IPv6 address, short form or all eight groups (not a clock time).
  # Keep in step with ipv6Shape in core/abi/diagnostics_redaction_test.go.
  '\b[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{1,4})*::([0-9a-fA-F]{1,4}(:[0-9a-fA-F]{1,4})*)?|\b([0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}\b'
)

# The grep must find each pattern on a line made to match it. A broken or
# missing grep would otherwise "find nothing" and print OK.
CANARY='203.0.113.9 5f1c0f3e-9a41-4f7b-8f55-0d5c3a1b2c9d 0123456789abcdef0123456789abcdef vless://x d1.cloudfront.net relay.example.org 2001:db8:77::7a'
for p in "${FORBIDDEN[@]}"; do
  printf '%s\n' "$CANARY" | grep -Eq -e "$p" || cant "grep does not match pattern '$p' on a line built to match it"
done

tmp="$(mktemp -d)" || cant "mktemp failed"
trap 'rm -rf "$tmp"' EXIT

say "building a report from a real store (go test ./abi -run ${TEST})"
if ! (cd "$REPO/core" && DAAL_DIAG_REPORT_OUT="$tmp" go test ./abi -run "$TEST" -count=1); then
  say "FAIL: the whole-report redaction test failed (see above)"
  exit 1
fi
[[ -s "$tmp/report.json" ]] || cant "the test passed but wrote no report to $tmp/report.json"
[[ -s "$tmp/planted.txt" ]] || cant "the test passed but wrote no list of planted values"

violations=0
check() {
  local file="$1" label="$2" p
  for p in "${FORBIDDEN[@]}"; do
    if grep -Eq -e "$p" "$file"; then
      say "FAIL: $label matches '$p':"
      grep -Eno -e "$p" "$file" | head -5
      violations=1
    fi
  done
  if grep -Fq -f "$tmp/planted.txt" "$file"; then
    say "FAIL: $label carries a value planted in the store:"
    grep -Fno -f "$tmp/planted.txt" "$file" | head -5
    violations=1
  fi
}

check "$tmp/report.json" "the fresh report"

if [[ "${DAAL_DIAG_SAMPLE_UPDATE:-0}" == "1" && "$violations" -eq 0 ]]; then
  cp "$tmp/report.json" "$SAMPLE" && say "sample updated: $SAMPLE"
fi
[[ -f "$SAMPLE" ]] && check "$SAMPLE" "$SAMPLE"
for extra in "$@"; do
  [[ -f "$extra" ]] || cant "no file at $extra"
  check "$extra" "$extra"
done

if [[ "$violations" -ne 0 ]]; then
  echo "ERROR: a diagnostics report carries text it must not." >&2
  exit 1
fi
say "OK (fresh report from a real store, $(wc -c < "$tmp/report.json") bytes)"
