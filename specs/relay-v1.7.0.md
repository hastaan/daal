# Relay release relay-v1.7.0 (kept spec)

Status: design, wave 3 (2026-12-09). The design note that built it
(`build/finish/wave-3/design-3.md`) is a working file git does not keep.
This file is what stays true after the wave: the formats, the members,
the switches, the rule for old relays and old phones, and the rig result
behind the certificate shape (section 6.1). What was left out is in
`docs/backlog-finish.md` (section 14). Where the code and this file
disagree, fix one of them in the same change.

Nothing here changes the engine ABI (72), the management API route count
(11), the `/identity` shape version (1) or the signed endpoint's members.

## 1. The rule for old relays and old phones

1. A relay cannot be upgraded. Its three programs are hash-pinned in
   `publisher/deploy/cloudinit/artifacts.go` and its first-boot file is
   rendered once. A relay keeps the release it was built with until it is
   rebuilt.
2. New relay behaviour runs only on a relay built with the relay-v1.7.0
   programs. The publisher learns which release a relay runs from two
   places and never from a guess:
   - the relay's own `/identity` (`relay_release`, section 4);
   - the pinned artefact (`PinnedRelayRelease` in `artifacts.go`), which
     names the programs a relay built now gets.

   The record's `site_name` is not a release signal. The helper of this
   build draws a site name for every Hetzner relay
   (`publisher/deploy/cli/cli.go`, `runProvision`), whatever the pin. So
   until the pin moves to relay-v1.7.0, every Hetzner relay this build
   sets up has `site_name` in its record and runs the relay-v1.6.0
   programs. `site_name` only means the first-boot file wrote
   `/etc/daal/site-name` and a site-name certificate (section 3.2).
3. A relay that does not state `relay_release` runs relay-v1.6.0 or older.
   That is the whole meaning of the missing member.
4. No new member is added to the signed endpoint (`_endpoint`). Old phones
   decode it with unknown fields refused. Every change in this release uses
   members old phones already read.
5. relay-v1.7.0 adds no capability token to `GET /health`. The publisher
   reads the new behaviour from `/identity` members. Nothing the publisher
   sends depends on a 1.7.0 relay, so there is nothing to refuse.

## 2. The release

| Item | Value |
|---|---|
| Tag | `relay-v1.7.0`, mirror tag `relay-v1.7.0-mirror` |
| sing-box | `sing-box-1.13.12-linux-amd64`, the same bytes and the same signature as relay-v1.6.0 |
| Health program | `daal-relay-health-0.1.0-linux-amd64`, rebuilt from the tree |
| Management program | `daal-relay-mgmt-0.1.0-linux-amd64`, rebuilt from the tree with `-ldflags "-s -w -X main.relayRelease=relay-v1.7.0"` |
| Build flags | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 -trimpath -buildvcs=false` (unchanged) |
| Source | the commit the release script built from, written into the release notes; the tag is created on that commit |

The file names do not change. The tag in the address tells the releases
apart. A build that is not a release says `relay_release: "tree"`.

## 3. The relay record (`provider.OperatorRecord`)

One new member:

| Member | Type | Meaning |
|---|---|---|
| `site_name` | string, omitempty | The relay's own site name, chosen by the helper when it renders the first-boot file. Empty on relays built before this release and on providers that do not pass it. |

### 3.1 The site name

- Made by `publisher/deploy/sni.NewSiteName(rand io.Reader)` from
  `crypto/rand`. It is never derived from the publisher key, the address,
  the cover host or the relay's name. The cover pick is publicly
  computable from the publisher key; the site name must not be.
- Shape: lowercase LDH, one of
  `<w1><w2>.<tld>`, `<w1>-<w2>.<tld>`, `<sub>.<w1><w2>.<tld>`, from
  embedded word lists of at least 256 words each and a list of common
  generic top-level domains. At least 24 bits of choice. Total length at
  most 40. It never contains `daal` and is never a name from the cover pool.
- A drawn name is never the label of a well-known site
  (`publisher/deploy/sni/sitename_taken.txt`, a hand list; with or without
  the dash, under any top-level domain). Backlog SITE-NAME-TOPLIST.
- The names come from a closed grammar over word lists that ship in the
  helper, so anyone with the published files can match them; the 24 bits
  are uniqueness, not cover. Backlog SITE-NAME-GRAMMAR.
- A rebuild draws a new name. Nothing else changes it: there is no way to
  give a live relay a new name (backlog SITE-NAME-ROTATE).
- On the wire the name is unique to one relay, never changes while the
  relay lives, and is sent in plain text in the TLS hello (and in the
  QUIC Initial of hysteria2 and tuic). A censor that notices one relay
  can block its name with one SNI rule, which hurts no real site.
- Who sends it: naive always, whatever the hello switch says (its
  verification name is the first DNS name of the certificate, and the
  site-name certificate has no IP name; section 3.2). websocket-tls,
  hysteria2, anytls and tuic send it while the hello switch is on
  (section 5).
- The name follows the relay. A switch to the standby address changes
  only the address phones dial (`core/abi/connect_standby.go`,
  `patchServer`), and an address move keeps the certificate, so after
  either one phones send the same name to the new address. Turning the
  hello switch off stops it for the four pinned families only; for naive
  only a rebuild (a new name, so a new file for every person) stops it.
  Before this release naive sent no name on a relay that had not moved,
  and the cover host after a move. Backlog SITE-NAME-WIRE.

### 3.2 Where the site name is used

The first-boot file comes from the helper of the build that set the relay
up; the programs come from the pinned release. So a relay with a site
name can run either release's programs, and the two differ:

| Place | Site-name template, relay-v1.7.0 programs | Site-name template, relay-v1.6.0 programs | Older template or no `site_name` |
|---|---|---|---|
| `/etc/daal/site-name` | the name, one line, mode 0644 | the same (the 1.6.0 programs do not read it) | absent |
| First-boot certificate (`/etc/daal/tls-cert.pem`) | `CN=<site name>`, SAN `DNS:<site name>` only, no IP SAN, no cover host, 90 days, P-256 | the same | `CN=<cover>`, SAN `IP:<ipv4>[,IP:<ipv6>],DNS:<cover>`, 90 days |
| After "Change the disguise" (a cover move) | renewed, not re-issued: the names stay the site name's (section 6) | re-issued with the cover first: names `[<cover>, <site name>]` (`reissuedCertTemplate`) | re-issued with the cover first |
| ws-in `tls.server_name` | the site name | the cover host, mirrored from vless-in | the cover host, mirrored from vless-in |
| naive verification name | the site name (first DNS SAN, the address is in no IP SAN) | the site name; after a cover move the cover host, for files signed after it | the address while it is in the IP SAN, else the first DNS SAN |
| Pinned families' hello name | the site name when the hello switch is on, else the address | the same (rig world `hello.pinned`) | the address |
| vless-in (REALITY on 443) | the cover host | the cover host | the cover host |

On a site-name relay with the relay-v1.7.0 programs the cover host is seen
only on 443 through REALITY. With the relay-v1.6.0 programs that holds
only until the first "Change the disguise": from then on the certificate
on the neighbouring ports names the cover host too, and files signed
after it send the cover host for naive. It stays safe, only weaker, and
a rebuild from relay-v1.7.0 is the fix (backlog TW-11b-OLD). Until the
pin moves (queue step 11) every Hetzner relay this build sets up is in
the middle column.

## 4. `/identity` additions (shape version stays 1)

All members are additive. The publisher ignores unknown members, so an old
publisher reads a 1.7.0 relay and a new publisher reads an old relay.

| Member | Type | 1.7.0 value | Missing means |
|---|---|---|---|
| `relay_release` | string | `relay-v1.7.0` (or `tree`) | relay-v1.6.0 or older |
| `site_name` | string, omitempty | contents of `/etc/daal/site-name` | no site name |
| `tls_cert_not_after_unix` | int64, omitempty | NotAfter of the served data-plane certificate | not stated |
| `renews_cert` | bool, omitempty | `true`, stated only while a renewal can work: the served certificate names a host or the relay has an anchor, the kept root and anchor are readable and on the key, and the last check did not fail. Absent otherwise | the relay does not renew its certificate now (an older relay never does) |

The wizard does not re-sign when `tls_cert_not_after_unix` changes. The
key pin does not move on renewal.

## 5. The hello switch (pinned families)

The pinned families are websocket-tls, hysteria2, anytls and tuic. Their
signed endpoint already has `server_name`, and the publisher already sets
it. The switch is the value:

- on: `server_name` is the relay's site name;
- off: `server_name` is the relay's address (an IP literal; uTLS and Go
  send no SNI for it).

Old engines already merge `server_name` into the held outbound
(`MergeEndpoint`) and refuse an outbound that differs (`CheckOutbound`).
No engine change. The frozen old rules (`bundle/go/importer/internal/oldrules`,
commit 079ef96) accept both forms; `bundle/go/importer/compat_hello_test.go`
proves it.

- Default: on, for every relay whose record has `site_name`.
- Stored by the wizard per relay: `operators.hello_name` (migration V022),
  1 = on, 0 = off, default 1.
- Passed to the helper as `--hello-name <name>` on every verb that mints a
  client outbound or signs an endpoint. Absent or empty means the address.
- A change re-signs the relay's packs and republishes the update; phones
  take it with their next update.
- naive is not switched. Its name always follows `NaiveVerificationName`,
  which on a site-name relay is always the site name. naive is on by
  default, so turning the switch off does not take the site name off the
  wire.

What the switch cannot do. The site name is one name per relay and it
follows the relay to its standby address and to a moved address (section
3.1). Once a censor blocks the name, every route that sends it stays
blocked after the publisher switches to the standby or moves the address,
and a censor that watches for the name can find the new address without
probing. With the switch off only naive still sends it; with it on,
naive and the four pinned families do. The rig proves phones follow a
standby switch and an address move (world `gate.moves`); it does not
prove that a move escapes a filter on the name. The first Iran session (queue step 19) compares the
two hello forms on one route and again after an address move. Backlog
SITE-NAME-WIRE, SITE-NAME-ROTATE and NAIVE-NAME-SIBLING.

## 6. Certificate renewal

- Checked by the 1.7.0 management program at start and every 6 hours
  (plus up to 30 minutes of random delay).
- Renews when `NotAfter - now <= 30 days`.
- The certificate phones were handed is kept as the root in
  `/etc/daal/tls-root.pem` (copied from `/etc/daal/tls-cert.pem` before the
  first renewal overwrites it). `/users/provision`, `/rotate-credentials`
  and `/rotate-tls` hand out the root (or the anchor, section 6.1), never a
  renewed certificate.
- The renewed certificate keeps the key, the root's raw subject and the
  root's DNS and IP names, plus one more name when it would otherwise have
  the same subject, key and names as the root: `www.` and the first name's
  domain (the first name itself when it has two labels, without its first
  label when it has more), or the first name without its `www.`. So
  `brownmesa.studio` gives `www.brownmesa.studio`, and
  `api.brownmesa.studio` gives `www.brownmesa.studio` too. A
  path-building verifier (Go's) will not chain a certificate to another
  with the same subject, key and names. On a site-name relay the root
  names `[<site>]` and the served certificate after a renewal names
  `[<site>, <that extra name>]`; a site name `www.brownmesa.studio`
  gives `brownmesa.studio`. The root's extensions in the root's
  order, only the names rewritten. New random serial below 2^159 (20
  bytes, as openssl). NotBefore now minus one hour; exactly 90 days of
  life. Written by atomic rename. Then one sing-box reload. If the reload
  fails the old file goes back and sing-box is reloaded again.
- The reload closes every open connection, so everyone connected drops
  once and reconnects, about every 60 days at a random hour (review
  R3A-6: accepted; only the reload proves sing-box loaded the file and
  lets a failure put the old one back).
- A certificate that names no host (address only) is not renewed; the
  check logs why once. Only relays built with no cover host and no site
  name have one.
- A cover re-issue on a relay without a site name starts from the root and
  becomes the new root.
- Renewal and `/rotate-tls` hold the same lock.
- On a relay with `/etc/daal/site-name`, `/rotate-tls` that moves the cover
  host does not add the cover to the certificate. It renews it instead
  (the root's names, plus the one extra name above, new 90 days).
- If `/etc/daal/tls-anchor.pem` exists (the anchor shape, section 6.1), the
  renewed leaf is signed by the anchor's key, which is the same key, with
  the anchor as issuer.
- Test seam, absent on real relays: `/etc/daal/cert-renew-test.json`

  ```json
  {"validity_seconds": 120, "renew_before_seconds": 60, "check_every_seconds": 10}
  ```

  Bounds, in seconds, compared before any conversion: validity at least
  60 and at most 90 days, check at least 5 and at most validity,
  renew_before at least 0 and below validity. A file out of bounds is
  ignored and the real periods hold. When the file is in bounds, the
  first check renews once whatever time is left.

### 6.1 The anchor shape

The naive client (Cronet) trusts the certificate it was given when the
file was made. After renewal it finds that certificate again by subject
and key. Whether Cronet accepts it once it has expired decides the
first-boot shape. The rig probe CERT-ANCHOR (worldbox) settles it, and the
outcome is recorded here:

- Outcome A (accepted): one self-signed certificate, renewed in place.
- Outcome B (refused): first boot writes an anchor
  `/etc/daal/tls-anchor.pem` (CA:TRUE, same key, `CN=<site name>`,
  SAN `DNS:<site name>`, 3650 days) and a 90-day leaf signed by it. The
  relay hands out the anchor as `tls_cert_pem`; it serves the leaf.

Recorded outcome: Outcome A (rig, 2026-12-09: Cronet from the Go module
cache, linux/amd64, against sing-box 1.13.12's naive inbound). An expired
held root still verifies a renewed certificate that is in date; an exact
re-date (same subject, key and names) connects too. The anchor shape is not
built. The Android Cronet build was not run; a phone check is the proof
(`docs/phone-checklist.md`, Wave 3, walk step 12).

The probe (`test-rigs/worldbox/labclient/certanchor`, `wb-certanchor`,
rig world `certanchor`). The client is cronet-go's NaiveClient with the
options sing-box's naive outbound passes: the held certificate as its only
trusted root and the site name as the verification name. The first-boot
certificate is made by the template's openssl line. Renewals are made by
a copy of the rule of `certrenew.go` as it was when the probe ran, before
the renewal repair of 2026-12-09: Go's default extensions, a random
serial below 2^127, 90 days and one hour of life, and the extra name
`www.<first name>`. The repaired rule (section 6: the root's extensions
in order, a 20-byte serial, exactly 90 days, `www.` and the first name's
domain) was not run through the probe; review RR-R3. "Old renewal" in
the table means the rule before the repair. Each case runs in its own
process:

| Case | Phone holds | Relay serves | Result |
|---|---|---|---|
| 0 | first-boot certificate | the same | connects (control) |
| 1 | first-boot certificate, in date | old renewal (one more name) | connects |
| 1x | first-boot certificate, in date | exact re-date (same subject, key, names) | connects |
| 2 (the probe) | first-boot certificate, expired | old renewal, in date | **connects** |
| 2x | first-boot certificate, expired | exact re-date, in date | connects |
| 3 | an unrelated expired certificate (another key) | old renewal | refused, "cert authority invalid" (control) |
| 4 | expired certificate | the same expired certificate | refused, "cert date invalid" (control: naive does check the served dates, so CERT-90D was real) |
| 5 | 3650-day anchor, no SAN, CA | 90-day leaf under it | connects (outcome B's shape would also have worked) |
| 5x | the anchor | an expired leaf under it | refused, "cert date invalid" (control) |

So Cronet uses the held certificate as a trust anchor and does not check
the anchor's own dates, but it does check the served certificate's dates.
The extra name the renewal adds is not needed for Cronet (case 1x) and
did no harm in the probe; Go's verifier needs it
(`TestRenew_ACopyWithTheSameNamesWouldNotChain`).

## 7. Management nonces

Tokens of every mutating verb (all but users-list, whoami and identity)
are single use (`singleUseOp` in `cmd/daal-relay-mgmt/main.go`). The used
nonces of all of them are kept in `/var/lib/daal/mgmt-nonces.json`
(directory 0700, file 0600, root), so a captured token cannot be replayed
after a restart either:

```json
{"v": 1, "nonces": {"<nonce>": <ts_unix>, "...": 0}}
```

Loaded at start; entries older than 300 seconds are dropped; at most 4096
are kept, oldest first out. Written by atomic rename after each use. A
write failure is reported once on stderr without the nonce and the program
keeps serving.

## 8. `/rotate-tls` changes

The request and the reply members do not change. New values in `changed`:

| Value | When |
|---|---|
| `anytls_padding` | anytls-in exists and the call changed anything; the padding scheme was drawn again |
| `tls_cert_renewed` | a site-name relay renewed its certificate instead of re-issuing it under the cover host |

## 9. What the relay keeps in its logs

| Place | Setting |
|---|---|
| sing-box | `"log": {"level": "fatal", "timestamp": false}` in the first-boot config and in the management program's scaffold |
| Management and health HTTP servers | `ErrorLog` discards everything (TLS handshake errors carry the remote address) |
| journald | `/etc/systemd/journald.conf.d/50-daal.conf`: `Storage=volatile`, `RuntimeMaxUse=16M`, `MaxRetentionSec=2day`, `MaxFileSec=1day` (journald deletes whole files only), `ForwardToSyslog=no` |
| ufw | `ufw logging off` |
| rsyslog | disabled and stopped |
| After the 300-second provisioning window | `auth.log`, `syslog`, `kern.log`, `ufw.log`, `wtmp`, `btmp`, `lastlog` emptied; the journal rotated and vacuumed |

Still on the box: the publisher's address inside the first-boot file and
the provider's metadata (backlog RELAY-USERDATA-IP).

## 10. The provisioning SSH window

- The helper makes a new ed25519 host key per provision and puts it in the
  first-boot file (`ssh_keys`, `ssh_genkeytypes: []`). The observer checks
  it with `ssh.FixedHostKey`.
- The helper authenticates with the one-shot client key only. It never
  sends the root password, on any path.
- The helper reads nothing off the box over SSH. The relay record's
  `reality_public_key` and `tls_cert_sha256` come from the authenticated
  `/identity`. The wizard writes them into the record when they are empty.

## 11. Where the programs are downloaded from

In `artifacts.go`:

| Name | Meaning |
|---|---|
| `ReleaseRepo` | the one place the repository is named, today `hastaan/daal` |
| `SecondHost` | the third address, a URL pattern with `{tag}` and `{file}`, meant for a host that is not GitHub. Since 2026-12-10 it is, as a stopgap, the releases of a second GitHub repository, `hastaan/assets` (backlog SECOND-HOST-GITHUB). Empty, there are only the two GitHub addresses |
| `SecondHostIsGitHub` | true while `SecondHost` is that stopgap |
| `PinnedRelayRelease` | the release the pins are for, `relay-v1.7.0` since 2026-12-10 |

Each artefact's mirrors are, in order: the GitHub release tag, the GitHub
mirror tag, then `SecondHost` when it is set. Every mirror is https. The
box checks the hash and the Ed25519 signature, so a host is trusted for
availability only. `tools/release/pin-bump.py` sets these constants and
the pins, from the files `tools/release/relay-release.sh` stages.

## 12. Health report additions (`daal-deploy relay-health`)

```json
"cert":  {"not_after_unix": 1777777777, "renews": true, "source": "handshake"},
"relay": {"release": "relay-v1.7.0", "pinned": "relay-v1.7.0", "older": false}
```

- `cert.not_after_unix` is read from the leaf seen in the way handshakes,
  only from a leaf whose key matches the pin. It works for old relays.
  `cert` is absent when no pinned way answered.
- `cert.renews` is `/identity`'s `renews_cert`, false when not stated.
- `relay.release` is `/identity`'s `relay_release`, empty when not stated.
- `relay.older` is true when the stated release (empty counts as
  relay-v1.6.0) is earlier than `pinned`. `tree` and unknown strings give
  false. `relay` is absent when `/identity` could not be read.

## 13. Toolbox profile

`iran-default`: hysteria2 `default_enabled` is false. It is an opt-in way
("More ways to connect"). Relays already serving it keep serving it.

## 14. Not in this release

WS-FACE-FRONT (a web page on the WebSocket port), SITE-NAME-ROTATE (a new
site name on a live relay), NAIVE-NAME-SIBLING (the `_naive_name` sibling
key), SITE-NAME-OTHER-PROVIDERS (the site name at Vultr and Stark),
CERT-LONG-ANCHOR (a long-lived anchor although outcome A holds). Each is a
row in `docs/backlog-finish.md`, "Left open after wave 3", with the other
rows this release left: SITE-NAME-WIRE, TW-11b-OLD, RELAY-LOGS-OLD,
RELAY-USERDATA-IP, RELAY-FACES, CERT-90D-IPONLY and REPO-REST.
