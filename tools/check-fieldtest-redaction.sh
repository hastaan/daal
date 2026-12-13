#!/usr/bin/env bash
# The field-test redaction gate (specs/field-test-v1.md §13 L9, §3.5).
#
# A test phone's report leaves the phone: through Google's front to the
# report inbox, or as armored text through a messenger. Even in test mode
# it must never carry a relay or REALITY private key, a pbk/sid, a route
# user id or password, a standby key or code, a report key, the inbox's
# write key, the tester's slot or token, recovery words, a cloud or
# GitHub token, or the relay's address, port, cover names, CDN host or
# the Test relay's address. The only addresses allowed are the tester's
# own (owner decision 2026-12-13): the public IP the trace saw, the
# link's resolvers, and the DNS answers for the fixed public names.
#
# core/abi/fieldtest_redaction_test.go builds every kind of bundle a real
# engine in test mode makes, from a store holding all of the above, and
# checks them itself. This script runs it with DAAL_FT_REPORT_OUT set and
# greps what it wrote a second time with its own patterns, so a leak has
# to get past two independent checks.
#
# It FAILS, never passes, when it cannot do its job: a missing tool, a
# test that wrote nothing, or a grep that cannot find a pattern it must
# find (checked first, on a line made to match).
#
# Usage: tools/check-fieldtest-redaction.sh
# Exit: 0 clean, 1 something leaked or the test failed, 2 the gate could
# not run.

set -uo pipefail

cd "$(dirname "$0")/.." || exit 2
REPO="$(pwd)"
TEST='^TestFieldTestRedaction_RealBundlesCarryNoSecrets$'

say()  { echo "[check-fieldtest-redaction] $*"; }
cant() { say "CANNOT RUN: $*"; say "this is a failure, not a pass: nothing was checked"; exit 2; }

for tool in go grep sort mktemp; do
  command -v "$tool" >/dev/null 2>&1 || cant "'$tool' is not installed"
done

# Shapes that must not appear in any bundle (GNU grep -E). The armor is
# random base32 and is checked only against the planted values.
FORBIDDEN=(
  '[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}' # a UUID
  '[0-9a-fA-F]{32}'                                                          # a raw key, hash or fingerprint
  '[A-Za-z0-9+/_-]{40}'                                                      # a token or base64 key
  '[a-z0-9+]+://'                                                            # a link (vless://, https://, ...)
  'AGE-SECRET-KEY-|-----BEGIN'                                               # a private key
  'ghp_|gho_|ghs_|github_pat_|glpat-|AKIA'                                   # a GitHub/GitLab/AWS token
  '(key|token|secret|password|pass|pbk|sid|uuid)=[^ "<]'                     # a key=value secret
  'script\.google\.com|/macros/s/'                                           # the inbox
  'example\.(org|net|com)'                                                   # a test host name
)
# Address shapes: every match must be one of the allowed addresses.
IPV4='\b([0-9]{1,3}\.){3}[0-9]{1,3}\b'
IPV6='\b[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{1,4})*::([0-9a-fA-F]{1,4}(:[0-9a-fA-F]{1,4})*)?|\b([0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}\b'
HOST='\b([A-Za-z0-9-]{1,63}\.)+([A-Za-z]{2,24}|[Xx][Nn]--[A-Za-z0-9-]{1,59})\b'

# The grep must find each pattern on a line made to match it.
CANARY='5f1c0f3e-9a41-4f7b-8f55-0d5c3a1b2c9d 0123456789abcdef0123456789abcdef Lk7qWm2ZpR9xTb4NvC8yHd3JfG6sKa1EuYo5Xi0Pw-_ vless://x AGE-SECRET-KEY-1 ghp_x sid=ab12 script.google.com relay.example.org 203.0.113.9 2001:db8:77::7a'
for p in "${FORBIDDEN[@]}" "$IPV4" "$IPV6" "$HOST"; do
  printf '%s\n' "$CANARY" | grep -Eq -e "$p" || cant "grep does not match pattern '$p' on a line built to match it"
done

tmp="$(mktemp -d)" || cant "mktemp failed"
trap 'rm -rf "$tmp"' EXIT

say "building bundles from a real store in test mode (go test ./abi -run ${TEST})"
if ! (cd "$REPO/core" && DAAL_FT_REPORT_OUT="$tmp" go test ./abi -run "$TEST" -count=1); then
  say "FAIL: the field-test redaction test failed (see above)"
  exit 1
fi
for f in planted.txt allowed-addresses.txt armor.txt bundles.txt; do
  [[ -s "$tmp/$f" ]] || cant "the test passed but wrote no $f"
done
mapfile -t bundles < "$tmp/bundles.txt"
(( ${#bundles[@]} >= 6 )) || cant "the test wrote ${#bundles[@]} bundles, want at least 6 (every trigger, full and short)"

violations=0
leak() { say "FAIL: $*"; violations=1; }

for b in "${bundles[@]}"; do
  [[ -s "$b" ]] || cant "no bundle at $b"
  label="$(basename "$b")"
  if grep -Fiq -f "$tmp/planted.txt" "$b"; then
    leak "$label carries a value planted in the store:"
    grep -Fino -f "$tmp/planted.txt" "$b" | head -5
  fi
  # targets_list_sha256 is the v2 report's 64-hex digest of the public
  # target list (exempt from §3.5 rules 2 and 3 by the v2 schema).
  body="$(grep -v '"targets_list_sha256":' "$b")"
  for p in "${FORBIDDEN[@]}"; do
    if printf '%s\n' "$body" | grep -Eq -e "$p"; then
      leak "$label matches '$p':"
      printf '%s\n' "$body" | grep -Eno -e "$p" | head -5
    fi
  done
  for p in "$IPV4" "$IPV6" "$HOST"; do
    stray="$(printf '%s\n' "$body" | grep -Eo -e "$p" | sort -u | grep -vxF -f "$tmp/allowed-addresses.txt")"
    if [[ -n "$stray" ]]; then
      leak "$label carries an address that is not the tester's own:"
      printf '    %s\n' $stray | head -5
    fi
  done
done
if grep -Fiq -f "$tmp/planted.txt" "$tmp/armor.txt"; then
  leak "the armored text carries a value planted in the store"
fi
if grep -Eiq 'daal|DSBR|age-encryption' "$tmp/armor.txt"; then
  leak "the armored text names the app or the format"
fi

if [[ "$violations" -ne 0 ]]; then
  echo "ERROR: a field-test report carries text it must not." >&2
  exit 1
fi
say "OK (${#bundles[@]} bundles and their armor from a real store in test mode)"
