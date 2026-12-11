# Relay release relay-v1.7.1 (kept spec)

Status: built in wave 7 (2026-12-11), not yet released. The tag, the
staging, the pin bump and the APK rebuild are release steps
(`docs/release-runbook.md` Part 1 and Part 3), not part of this change.
Where the code and this file disagree, fix one of them in the same change.

Nothing here changes the engine ABI, the management API route count (11),
`mgmt_api_version` (2), the `/identity` shape version (1), any `/health`
token or the signed endpoint's members. The rule for old relays and old
phones is `specs/relay-v1.7.0.md` section 1, with relay-v1.7.1 in place of
relay-v1.7.0: a relay cannot be upgraded, and a relay-v1.7.0 relay gets
none of this until it is rebuilt.

## 1. Why (F18)

On 2026-12-11 the standby address of two relays stopped answering while
Hetzner still had it attached. The management program adds a bound
address with `ip addr add`, so to systemd-networkd it is a FOREIGN
address: netplan's unit for eth0 does not list it. When networkd starts or
reconfigures the link it drops foreign addresses, unless the unit says
`KeepConfiguration=`. The likely trigger is Ubuntu's own unattended
upgrade restarting networkd on the first morning (not proven: the relays
have no SSH and the journal is in memory). Nothing put the address back
before a reboot, and nothing reported it. After a standby promotion or an
L3 move, the address every phone dials is one of these.

## 2. The keep rule (networkd drop-in)

| Item | Value |
|---|---|
| File | `/etc/systemd/network/<unit>.network.d/60-daal-keep-bound.conf` |
| `<unit>` | the base name of `NETWORK_FILE=` in `/run/systemd/netif/links/<ifindex>` (networkd's own state); else `10-netplan-<iface>.network` when that exists in `/run/systemd/network`; else none ("absent: networkd does not manage <iface>") |
| Body | constant (`networkdKeepBody`): a comment and `[Network]` / `KeepConfiguration=static`. No address, so no caller byte reaches `/etc/systemd/network` and nothing has to be taken out at unbind |
| Modes | folder 0755, file 0644 (networkd reads as systemd-network); written by a temporary file and a rename; the same bytes are never written twice |
| Written | at `/bind-address` after the boot unit and before the record; by the keep loop on every look while records exist; by the boot unit (`-reapply-addresses`) |
| Removed | with the last record (`/unbind-address`, or a refused bind that undid the only record); every `*.network.d/60-daal-keep-bound.conf`, and its folder when empty |
| networkctl | never called. networkd reads the file at its next start or reload, which is the event that used to drop the address; the live link is not touched mid-swap |
| Failure | not fatal: a warning in the bind reply; the keep loop still covers |

A `NETWORK_FILE=` value that is empty, not a clean absolute path, outside
networkd's unit folders (`/run`, `/etc`, `/usr/lib`, `/lib`,
`/usr/local/lib` + `systemd/network`) or not a plain `*.network` name is
refused: nothing is written and the bind reply says so.

`KeepConfiguration=static` keeps foreign addresses and routes that never
expire when networkd starts or reconfigures the link. The DHCP primary is
dynamic and behaves as before. These semantics (systemd 255, Ubuntu 24.04)
are proven by `test-rigs/networkd-keep-vm` before the release, not from
memory.

## 3. The keep loop

`boundAddrKeepLoop` runs in the management service (serve mode only):
once at start, then every 30 s. Each look (`keepBoundOnce`):

1. holds `addrMu` for the whole look, the lock `/bind-address` and
   `/unbind-address` hold, so it cannot fall between unbind's live delete
   and its record removal;
2. does nothing on a box that cannot configure addresses
   (`probeAddressBinding` false);
3. re-applies the keep rule (section 2);
4. adds every RECORDED address missing from the interface, and checks by
   reading the interface back.

It only adds records. It never adopts an address, never removes one, and
never writes a record, so the record gate (T4) and the stale-record rule
(T5) of `address.go` hold. It is not a systemd timer because a second
process could add an address back between unbind's two halves, leaving it
configured with no record: unremovable through the API and held after the
provider took it back.

Its journal lines give a count, never an address: "put back N bound
address(es)", and once per change "N ... could not be put back".

## 4. `/identity` additions (shape version stays 1)

| Member | Type | Value | Missing means |
|---|---|---|---|
| `bound_addresses` | list, omitempty | one entry per record (below); left out when nothing is bound | nothing bound, or relay-v1.7.0 or older ("not stated") |
| `networkd_started_unix` | int64, omitempty | when systemd-networkd last started (`systemctl show ... --timestamp=unix`), stated only with `bound_addresses` | not stated |

Each entry of `bound_addresses`:

| Member | Meaning |
|---|---|
| `ip` | the recorded address |
| `on_interface` | on the interface now |
| `accepts_locally` | a 1 s TCP connect from the box to the address's management port completes: the kernel delivers to it. Not reachability from outside, which is the publisher's own probe |
| `lost_count`, `restored_count` | how often the keep loop found it gone, and put it back, since the service started |
| `last_lost_unix`, `last_restored_unix` | omitempty |
| `last_error` | omitempty: why the last put-back failed |
| `networkd_keep` | `loaded` (networkd lists the drop-in), `written` (on disk, read at networkd's next start or reload), or `absent: <why>` |

Here and never on `/health`: `/health` is the one route without a
signature, and this list can name a sealed standby. The publisher mirrors
the members in `mgmt.RelayIdentity` / `RelayIdentityBoundAddress`; the
fixture `publisher/deploy/mgmt/testdata/identity_relay_v1_7_1.json` is
checked by both modules. The list must never be copied into a pack, a log
or anything that leaves the device.

## 5. Other relay changes in this release

| Id | Change |
|---|---|
| CERT-ROOT-FALLBACK | When `/etc/daal/tls-root.pem` exists but is empty, unreadable, not a certificate, or on another key, `/users/provision`, `/rotate-credentials` and `/rotate-tls` hand out no naive root ("") instead of the served, renewed certificate, which the next renewal could not chain to. An absent root still means "not renewed yet" |
| MGMT-NONCE-COMMENT | Comments only: the single-use set is kept on disk (since relay-v1.7.0); the service holds CAP_NET_ADMIN |
| RELAY-TIME-SYNC | First-boot file: `daal-relay-mgmt.service` has `Wants=` and `After=` on `systemd-time-wait-sync.service` (disabled on Ubuntu, so `After=time-sync.target` alone ordered against a target nothing reached) and keeps `After=time-sync.target`, never pulling the target in (systemd.special(7)). A drop-in sets the wait's `TimeoutStartSec=90s` (upstream: infinity): if NTP never answers, mgmt starts 90 s late on the local clock, as on relay-v1.7.0. The wait is not enabled into `sysinit.target`, so boot and sing-box never wait. Fresh relays only. The VM gate checks the unit and drop-in on the real image (T0-T2), not the first-boot file itself |

## 6. Release coupling

- The binary pin and the APK's `libdaal_deploy.so` manifest move (pin
  bump, then `tools/release/build-apk.sh`); the first-boot file moves too
  (RELAY-TIME-SYNC). `CAP_NET_ADMIN` is already granted, so the keep loop
  needs no unit change.
- A relay-v1.7.0 relay states no `bound_addresses`; the publisher shows
  "not stated" and, after the pin bump, "older relay software".
- Draft release notes: `docs/release-notes/relay-v1.7.1.md`.

## 7. Risks kept

- If `KeepConfiguration=static` does not behave as described, the VM gate
  fails at B2; the fallback is an `[Address]` drop-in, whose unbind needs
  `networkctl reload` (it keeps the address in memory otherwise).
- `KeepConfiguration=static` also keeps foreign static routes on the link.
  Nothing on a relay adds one today.
- Until networkd next starts or reloads, the rule is not in force; a bare
  `networkctl reconfigure` still drops the address and the loop restores
  it within 30 s.
- The loop re-claims a recorded address every 30 s, not only at boot.
  `floating-ip release --skip-unbind` and `standby remove --skip-unbind`
  give an address back to the provider without telling the box. On a
  box that is in fact alive (after a promotion the publisher reaches
  management only at the floating address, so a live relay can look gone)
  the address stays on the interface, and if anything removes it the loop
  puts it back within 30 s, where relay-v1.7.0 waited for the next boot. Accepted: the escape hatch is for a destroyed server. Both
  `--skip-unbind` help texts and warnings say a live relay-v1.7.1 box
  takes the address back within 30 s and to destroy that server; the app
  never passes `--skip-unbind`.
