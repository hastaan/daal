# relay-v1.7.1: release notes (draft)

Draft written with the code (wave 7, lane L2). `tools/release/relay-release.sh`
writes the factual part (source commit, toolchain, sizes, hashes); this is
the "what changed" part to add under it when the release is staged. Spec:
`specs/relay-v1.7.1.md`.

## What changed

- **A bound address stays on the relay (F18).** A standby address, or the
  address a move put on the relay, could vanish from the relay when
  systemd-networkd restarted (for example after an Ubuntu update) and stay
  gone until a reboot. The management program now writes a networkd rule
  that keeps it (`KeepConfiguration=static`, no address in the file), puts
  a missing address back within 30 seconds, and says what it saw in
  `/identity` (`bound_addresses`, `networkd_started_unix`). Nothing new on
  `/health`. One catch: `--skip-unbind` is for a destroyed relay. Used on
  one that is still alive, the relay keeps answering on an address the
  provider may give to someone else, and now puts it back within 30
  seconds if anything removes it. The warning says so.
- **No wrong certificate for naive after a broken root
  (CERT-ROOT-FALLBACK).** If the kept root certificate is damaged, new
  files get no naive certificate instead of the renewed one, which the next
  renewal could not chain to.
- **Clock before the first certificate check (RELAY-TIME-SYNC).** The
  management service waits up to 90 seconds for an NTP-set clock, then
  starts anyway. sing-box does not wait. First-boot file only: relays
  built from now on.
- Comments only: single-use tokens are kept on disk; the service holds
  CAP_NET_ADMIN.

## What did not change

sing-box (same bytes and signature), the management API (11 routes,
`mgmt_api_version` 2), the `/identity` shape version (1), the signed
endpoint, the engine ABI.

## Relays already running

A relay cannot be upgraded. relay-v1.7.0 relays keep the old behaviour and
state no `bound_addresses`; rebuild a relay to get the fix. After the pin
bump the publisher shows them as older relay software.

## Before staging (release gate)

1. `test-rigs/networkd-keep-vm/run.sh` on the Ubuntu 24.04 cloud image:
   every line PASS (A1, B0-B2, C1-C3, D1, T0-T2, E2).
2. The worldbox CERT-ANCHOR world again (`certanchor`), since its renewals
   now follow the relay's rule.
3. Then `docs/release-runbook.md` Part 1 from step 3, with
   `tools/release/build-apk.sh` afterwards (Part 3): the `.so` must carry
   the new `daal-relay-mgmt` hash.
