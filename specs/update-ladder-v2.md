# Update ladder v2: the secret, names and the wrapped code

Status: §2 and §3 built 2026-11-22 (wave 1, lanes 1A, 1B, 1E). §4 (notes,
their text forms and the carriers member) built 2026-11-22 (wave 2, lane
F); the writers and readers of each carrier build on it. The study behind
this is `docs/update-ladder-v2.md` §3 and §4.
§6 (design note of 2026-12-04) is the contract for the notes-only document, file life, document life and writing ahead. Built in wave 1 of the finish plan (2026-12-05): §6.1, §6.2, §6.3 and §6.7. Planned for wave 4: §6.4 (writing ahead) and §6.5 (wrong clocks). §6.11 records the lead's answers.
§7 (added 2026-12-05) describes the walk, the strikes and the person's drill as built.

## 1. One derivation

Every value below is HKDF-SHA256 (RFC 5869) with

- salt = the 14 ASCII bytes `daal/update-v2`,
- IKM and info as given, `‖` meaning concatenation with no separator
  unless one is written.

`bundle.UpdateHKDF` (Go) and `addon_standby::derive_update_secret` /
`wrap_key` (Rust) are the two implementations; the vectors in §5 are
computed independently in Python.

## 2. The update secret `u`

```
u = HKDF(ikm = update_root, info = relay_pack_id ‖ 0x0A ‖ audience)[0:32]
```

- **`update_root`**: 32 random bytes the publisher's app makes once
  (custody alias `update_root`). It never leaves the app: the helper
  binary and every file see only `u`.
- **`relay_pack_id`**: the id the relay had when its first secret was
  made. The app keeps it for the relay's life (relay update state,
  custody alias `update_people_<operator>`), so a rotation that renames
  the pack does not change the secret phones hold.
- **`audience`**: `everyone` (the Everyone file; assume the censor has
  it), `people` (every file made for a named person; the whole family
  shares it), `people/<g>` for generation g ≥ 2 (canonical decimal), or a
  recipient fingerprint (64 lowercase hex; allowed, not used yet).

**Removal.** When a person who held the current `people` generation is
no longer a person on the relay, the app moves the relay to the next
generation the next time a file is made or the code is asked for. Every
file made from then on carries the new `u`. A person who was removed
keeps only the old one, which wraps no code made after that.

### In the file

The archive member `update/secret.json` of the inner `.sbp`:

```json
{"v":1,"audience":"people","secret":"<standard base64 of 32 bytes>"}
```

- Exactly the members `v` (1), `audience` and `secret`; at most 1 KiB.
  Anything else is malformed, and a malformed member is **absent**: the
  file imports and its standby codes work in the plain form only.
- It sits beside `profiles/`, outside `manifest.json`, so it is not in
  the signed skeleton the freshness channel republishes. A person's file
  is a `.sbpx`, so the member is inside the age envelope. The Everyone
  file is a plain `.sbp` and may carry only the `everyone` audience (the
  helper refuses anything else).
- It is not signed. A planted secret only makes a real wrapped code fail
  to open; it cannot steer a phone (§3).
- Old builds skip unknown archive members (Go `ParseSBP`, Rust
  `bundle-rs`), so they import such a file as before
  (`bundle/go/importer/update_secret_test.go`, against the frozen rules
  of 079ef96).

### On the helper's command line

`users-pack-sbpx` and `users-pack-sbp` read `update_secret` (base64 of
`u`) and `update_audience` from the creds JSON they already read (`--creds-file`,
0600, deleted after the call). Never a flag. Stdout says only
`"update_secret": true|false`.

### On the device

`core/trust` SaveImport keeps the members beside each route's endpoint
commitment, at `update-secret:<route_id>` (`bundle.UpdateSecretStoreKey`),
in the encrypted secrets table, as a JSON array of members, newest first
(`bundle.MergeHeldUpdateSecrets`; a single member, as the first build
wrote it, is still read):

- a `people` secret (any generation) goes first; up to 4 distinct
  `people` secrets are kept, and the oldest is let go. The member is not
  signed, so an older copy of one's own file, or a planted member, must
  not cost the phone the secret that opens the next code;
- an `everyone` secret is written only where no `people` secret is held;
- a save without a secret (a refresh, an older file) keeps what is held;
- a route saved without a commitment holds none, and deleting a route
  deletes them (`routestore` perRouteSecretKeys).

## 3. The wrapped standby code

```
pad     = HKDF(ikm = u, info = "wrap" ‖ commit)[0:16]
wrapped = standby_key XOR pad
```

`commit` is the 32 raw bytes of the signed `_standby.commit`
(`specs/relaypack-v1.md`, "`_standby` key"), and `standby_key` is
`salt ‖ ipv4`. The wrapped code is shown exactly like the plain one: 26
Crockford base32 symbols in groups of 6-5-5-5-5.

- **Recipient.** `engine_standby_key` (no new export) tries the code as
  typed on each held sealed `_standby`, then unwrapped with each secret
  stored for that route. The signed commitment decides. An `everyone` secret,
  or none, means the plain form only. The key kept is always the plain
  key.
- **Publisher.** `wizard_addon_standby_key` returns `{key, form}` and a
  switch returns `{key, key_form}`, where the form is `wrapped` or
  `plain`; a wrapped answer also carries `plain_key`, which the code sheet
  offers behind one quiet action for a phone that cannot open the
  wrapped form (an older build, a file not imported yet). The code is
  wrapped only when the relay has no Everyone file (staged, or stamped in
  the database) and every current person's newest file carries the
  current generation. A person counts as holding it only once the helper
  reported `"update_secret": true` for their file (`record_holder`), so
  an older helper that ignores the secret records nobody. In every other
  case it is the plain key, with the earlier wording.
- **Why a leaked wrapped code reveals nothing.** Without `u` the pad is
  a PRF output under an unknown 256-bit key, so `wrapped` is a one-time
  pad of the key. The pad is used once: its input binds `commit`, and
  `commit` is a hash of the key. The commit itself hides the address
  behind 96 random salt bits.

## 4. Notes

Code: `bundle/go/bundle/update_note.go` (names, keys, pads, the micro
note and its text forms, the full note's framing),
`bundle/go/fullnote` (the full seal; its own package because it needs
`golang.org/x/crypto`, which modules that import only package `bundle`
do not carry), `bundle/go/bundle/update_carriers.go` (§4.5).

### 4.1 Names, keys and pads

```
info(p, c, e) = p ‖ 0x0A ‖ c ‖ 0x0A ‖ uint64be(e)

name(c, e) = base32lower(HKDF(ikm = u, info = info("name", c, e))[0:10])     16 characters
key(c, e)  = HKDF(ikm = u, info = info("key", c, e))[0:32]
pad(c, e)  = HKDF(ikm = u, info = info("pad", c, e) ‖ commit)[0:16]
```

- `c` is the carrier label, 1–16 of `[a-z0-9]` (so never 0x0A); `e` is
  always 8 bytes big-endian; `commit` is the 32 raw bytes of the signed
  `_standby.commit`. Every info string therefore parses one way.
- `base32lower` is RFC 4648 base32, alphabet `a–z 2–7`, no padding.
- The purposes `name`, `key`, `pad` and the wrap pad's `wrap` (§3, info
  `"wrap" ‖ commit`) begin with different bytes: no two derivations share
  an info string.

### 4.2 Carrier labels and epochs

| label | write | read by | epoch |
|---|---|---|---|
| `gittag` | a tag and a file in the publisher's GitHub repository | `github.com` (`tags.atom`), `raw.githubusercontent.com`, `proxy.golang.org` (direct and through the Google front), `goproxy.cn`, `goproxy.io`, jsDelivr | 7 days |
| `dns` | six A records in the publisher's zone | the phone's own resolver | 7 days |

A label names a WRITE: every reader of the git tag uses `gittag`
(`goproxy` is not a label). Epochs: `e = floor(unix_time / 604800)`; a
future write-once registry would use `floor(unix_time / 2419200)`. A
reader tries `e`, then `e − 1` (only `0` at epoch 0); a writer writes at
`e`.
From wave 4 a writer also writes at `e + 1`, and a git-tag reader may read a second tag: see §6.4.

### 4.3 The micro note

```
sealed = standby_key XOR pad(c, e)          16 bytes, no tag
```

- **Opening.** For each held secret (newest first) and each reader epoch:
  `candidate = sealed XOR pad(c, e)`; the candidate is used only when
  SHA-256(`daal/standby-v1` ‖ candidate) is the signed commit
  (`Standby.OpenMicroNote`, the discipline of `MatchStandbyCode`).
  Anything else is "nothing new".
- **Audience rule.** On `dns` only an audience that wraps (any but
  `everyone`) may write or read a micro note (`MicroNoteAllowed`): the
  national resolver logs the name, and the Everyone secret is assumed
  known. A writer refuses, a reader skips that secret.
- **Git tag form.** `v0.<seq>.0-<t>`, `<seq>` canonical decimal (the
  writer's counter), `<t>` the 16 bytes in 26 base32lower symbols, the
  last 3 bits zero (`GitNoteTag`, `ParseGitNoteTag`, strict). It is a
  valid Go module pre-release version, so the Go proxies list it.
- **DNS form.** Six questions, A only:

  ```
  q_i = name(dns, e)[0:12] ‖ decimal(i) ‖ "." ‖ zone          i = 0..5
  ```

  The 18-byte block `sealed ‖ r0 ‖ r1` (two random bytes) is cut into six
  3-byte pieces; answer `i` is `o_i . block[3i] . block[3i+1] .
  block[3i+2]`, with `o_i` drawn at random from the fixed list
  `23, 34, 35, 52, 54, 104, 151, 199` (ordinary public /8s). A reader
  refuses an answer that is not IPv4 or whose first octet is not in the
  list (that is how a sinkhole such as `10.10.34.36` is told apart) and
  ignores the two tail bytes. The zone is at most 80 characters, so a
  question stays under the 101-character cap seen in January 2026.

### 4.4 The full note

```
plaintext = uint32be(len(container)) ‖ container ‖ 0x00 …   to 4096, 16384 or 65536 bytes
sealed    = nonce(24) ‖ XChaCha20-Poly1305(key(c, e), nonce, plaintext, aad = "")
```

- The bucket is the smallest that holds `4 + len(container)`; the largest
  container is 65532 bytes. Opening checks the bucket, that the length
  fits it, and that the padding is all zero. Sealed sizes are 4136,
  16424 or 65576 bytes.
- The nonce is fresh random bytes for every seal.
- **Text form**: standard base64 with padding, canonical (no line
  breaks). A reader bounds its read at 87 436 characters
  (`MaxSealedFullNoteText`) plus whatever its carrier wraps around it, not
  at 64 KiB.
- The container is the `daal-refresh-v2` container of
  `specs/relaypack-v1.md`, with `slot` set to `name(c, e)`: a note copied
  to another name or carrier is refused. Its parts are verified exactly
  as a container from any mirror (signature chain, `sequence`, `not_after`,
  pack hash). The seal adds secrecy, never trust.

### 4.5 The carriers member

Where a phone reads its notes. The archive member `update/carriers.json`
of the inner `.sbp`, beside `update/secret.json`:

```json
{"v":1,"gittag":{"owner":"<o>","repo":"<r>"},"dns":{"zone":"<zone>"}}
```

- Every carrier is optional; `{"v":1}` names none. Exact member sets, no
  duplicate keys, at most 1 KiB, canonical order `v`, `gittag`, `dns` when
  written. Character rules (they go into URLs and DNS names as they are):
  owner 1–39 of `[A-Za-z0-9-]`, no leading, trailing or doubled hyphen;
  repo 1–100 of `[A-Za-z0-9._-]`, not starting with `.`, not ending in
  `.git`; zone a lowercase host name of two or more labels, each 1–63 of
  `[a-z0-9-]` without a leading or trailing hyphen, no trailing dot, a TLD
  of letters (or `xn--`), at most 80 characters.
- Malformed is **absent**, never a refusal. Old builds skip the member
  (`bundle/go/importer/update_carriers_test.go`, against the frozen rules
  of 079ef96).
- **Not signed.** A planted member can make the phone's next walk read
  from a repository or zone the planter controls (the planter learns that
  some phone asked, when, from where) or from nowhere (a denial for that
  carrier). It cannot give the phone an address or a document: a micro
  note must match the signed commitment and a full note is verified as any
  mirror's.
- **Helper.** `users-pack-sbpx` reads `update_carriers` (that JSON object)
  from the creds file; it needs a person's `update_secret` in the same
  creds, and is refused for the Everyone file (`users-pack-sbp`), which is
  public. Stdout says only `"update_carriers": true|false`.
  `users-pack-sbpx` without `--creds-file` refuses an input that already
  carries the member.
- **Device.** `core/trust` SaveImport keeps it at
  `update-carriers:<route_id>` (`bundle.UpdateCarriersStoreKey`), canonical,
  in the encrypted secrets table, beside the commitment. A valid member
  replaces what is held; a save without one (a refresh, an older file, a
  malformed member) keeps it; a route saved without a commitment holds
  none, and deleting a route deletes it (routestore `perRouteSecretKeys`).
- **Publisher app** (`client-shell/tauri/daal-wizard/src/addon_notes.rs`).
  A relay's switch («Updates through GitHub», kind `gittag`; «Updates
  through DNS», kind `dnsnote`; ledger V021) puts its carrier in the
  member once its first write went through (state `ready`). From then on
  every person's file carries it (`addon_standby::people_secret_for_file`
  → `update_carriers`); the Everyone file never does. GitHub: one public
  repository per relay under the account's login, named with 12 random
  letters and digits. DNS: the zone of the relay's way in through
  Cloudflare, else the Cloudflare account's zone.
- **What the app writes.** Only under the relay's current people audience
  (after a removal, the next generation): a removed person never reads a
  later note. Each write is one `note-gittag publish` / `note-dns publish`
  with every input on stdin. The full note carries the freshness document
  `publish-freshness` signed last (its pack inline when it fits under
  `MaxFullNoteContainer`), and only while it names the relay's current
  pack and has not expired; otherwise filler. The micro note (and the
  container's `standby_key`) reveals the most recent switch to a standby;
  otherwise filler. Writes run after every freshness publish, after a
  switch to the standby, and in the app-open pass for a switch whose last
  write is from an earlier epoch (or failed ten minutes or more ago). The
  app-open pass runs only on the publisher's phone, when the Publisher
  page opens with at least one relay, when the app comes back to the front
  on that page, and at most once every 10 minutes
  (`client-ui/src/publisher/addons/wizardAddons.ts` `notesTickOnce`,
  `client-ui/src/d2pages/PublisherPage.tsx`). A publisher who never opens
  the Publisher page writes no note. A failed
  write fails nothing else; the switch's row keeps `last_error`.
  §6.1 and §6.3 change which document the full note carries (its own, signed by `sign-freshness`, also for a relay with no mirror).

### 4.6 Always present

At the start of each epoch a writer puts filler at the next name: 16
random bytes for a micro note (`MicroFiller`, in the same text form), and
for a full note random bytes of the sealed size of the bucket the real
note will need (`FullFiller`). A reveal replaces filler with a note. An
observer who knows the name cannot tell "nothing yet" from "moved".

### 4.7 The git-tag write, as built

- The repository (public, under the publisher's note account; its name
  holds nothing of the relay) has two files only, at its root: `n` and
  `go.mod`.
- `n` holds `bundle.EncodeFullNoteText` of the sealed full note (or its
  filler); a trailing newline is allowed.
- `go.mod` begins `module github.com/<Owner>/<Repo>`, spelled exactly as
  in the carriers member (the Go proxies refuse anything else), and
  carries the same text as `// <chunk>` lines. The reading rule: take
  every line that starts with `//`, trim the text after `//`, keep those
  that are non-empty and only of the base64 alphabet, join them in file
  order, then `DecodeFullNoteText`. No other comment is a single
  base64-looking word.
- One lightweight tag per write: `bundle.GitNoteTag(seq, sealed)`, that is
  `v0.<seq>.0-<26 base32>`, on the commit that holds that write's `n`.
  `seq` grows with every write and is shared by the repository's
  audiences. The branch head holds only the latest write's `n`, so a
  reader reads by tag, never by branch. Note tags are the repository's
  only tags; a write deletes those beyond the newest 40 by seq (best
  effort), so the readers' 64 KiB indexes stay small (GitHub's
  `tags.atom` lists only the newest 10).
- The writer lists the tags with `per_page=100` page by page (GitHub
  pages the list); writer-only derivations use the HKDF purposes
  `gittag-writer-micro-filler`, `gittag-writer-full-filler` and
  `gittag-writer-nonce`.

## 5. Vectors

These use `update_root` = `00 01 … 1f`,
`relay_pack_id` = `rp-0123456789abcdef0123456789abcdef`, and the
`_standby` vector key (salt `00 01 … 0b`, `203.0.113.20`, plain
`000G40 R40M3 0E209 185WP 03H2G`, commit
`oLKATgHpOx6iddfCqnGCuDAi1XSE7ysXDZ1tUmE5HHY=`).

| | value |
|---|---|
| `u` people | `92b41abddf99cd530b5f2603f924f47059d1614d763b9aa012b71e39870ca072` |
| `u` everyone | `0021e1088f401278348c56d9c449d97557de9106dd9ad0d2b0986655abdf34e2` |
| `u` people/2 | `042011ad414559d3ba0b4d4c60725a0d261de2161222d8f800f64529f0ab9659` |
| wrap pad (people) | `6f018cd4e2ce853e3d2c23f9645338b6` |
| wrapped code (people) | `DW08XN Z6SE1 KJD95 57SAY MT9M8` |

Pinned in `bundle/go/bundle/standby_wrap_test.go`,
`core/abi/standby_wrap_test.go` and `daal-wizard` `addon_standby_tests.rs`.

### Notes (§4)

The same `u` (people) and `_standby` vector key, at
t = 2026-11-22T00:00:00Z (unix 1795305600, `e` = 2968; the 28-day epoch
is 742). Computed independently in Python (stdlib `hmac`/`hashlib`, own
info encoding and base32).

| | value |
|---|---|
| `name(gittag, 2968)` | `tvkj5326y3wnq2dr` |
| `key(gittag, 2968)` | `cbb7c0a356c427f587020ae06d2db1eb6b1674f3f682a5f1df58ce584359b9e1` |
| `pad(gittag, 2968)` | `c8e3e01ffff968c9b996464973ecc06b` |
| micro note (gittag) | `c8e2e21cfbfc6eceb19f4c42b8ecb17f` |
| tag, seq 7 | `v0.7.0-zdroehh37rxm5mm7jrblr3frp4` |
| `name(dns, 2968)` | `h5vbe4rwqtnl4xcu` |
| `pad(dns, 2968)` | `e79b33bc5e41c35d784dd9b650105aae` |
| micro note (dns) | `e79a31bf5a44c55a7044d3bd9b102bba` |
| DNS questions, zone `example.org` | `h5vbe4rwqtnl0.example.org` … `h5vbe4rwqtnl5.example.org` |
| DNS answers, tail `ee ff`, octet choices 0–5 | `23.231.154.49 34.191.90.68 35.197.90.112 52.68.211.189 54.155.16.43 104.186.238.255` |
| `name(gittag, 2968)`, everyone | `xay52jfi2iavjgwa` |

Full note: `key(gittag, 2968)` above, nonce `40 41 … 57`, container
`{"kind":"daal-refresh-v2","slot":"x"}` (padded to 4096). Sealed: 4136
bytes, SHA-256
`9f93800b695e3e89456d5bc4f3fad1ebc111a1f98b004c47ba40ef52e6fbcdee`, tag
`f5be064af25dbd117ba7ec1e49a364d1`. The Python side writes HChaCha20 out
by hand (checked against the known answer of draft-irtf-cfrg-xchacha-03
§2.2.1 and the AEAD tag of its §A.3.1) and uses the IETF
ChaCha20-Poly1305 of the `cryptography` package for the rest; Go uses
`golang.org/x/crypto/chacha20poly1305.NewX`.

Pinned in `bundle/go/bundle/update_note_test.go` and
`bundle/go/fullnote/fullnote_test.go`.

## 6. Notes-only documents, file life and writing ahead (wave 1 and wave 4 contract)

Status: design note of 2026-12-04, revised the same day after three
critics read it (trust, buildable, field). Nothing in this section is
built. Wave 1 lanes 1A (helper, Go), 1B (publisher app, Rust) and 1C
(engine, Go) build §6.1 to §6.3 and §6.6 to §6.8 at the same time. Wave
4 lanes 4A, 4B and 4C build §6.4 and §6.5. Every file and line named
here is as of commit 4132e90. Where this section and an older section
disagree, this section wins for those lanes. What the lead still has to
decide is in §6.10, together with the critics' points that were not
taken and why.

Words used in this section:

- **Pack**: the signed `.sbp` with no person's credentials in it. It is
  the file `current_bundle_sha256` names.
- **Mirror document**: the freshness document (kind `daal/freshness-v2`)
  that `publish-freshness` signs and uploads to ordinary mirrors.
- **Note document**: the freshness document a full note carries. New
  here: it is signed on its own, by the new verb `sign-freshness`.
- **Notes-only document**: a freshness document that names no address
  for the pack. The pack travels beside it in the same container.
- **Event**: one moment at which the app signs a freshness document for
  a relay. It happens when the relay's pack was signed again (a switch
  to the standby, a rotation, any change of what the relay says about
  itself), when a GitHub note switch has no usable note document (rule
  B4), or (wave 4) when the note document grew older than a day. Adding
  or removing a person is an event only when that changed what the relay
  says about itself (`heal_after_reply`, `relay_identity.rs:708`, called
  from `recipient_book.rs:248`, `:401`, `:502`). Most adds and removals
  do not, and they sign nothing.
- **Rebuild**: a new server for the relay (rotation rungs L4, L5, L6;
  `renew.rs:3-8`). The new server knows none of the people.
- **This week** is epoch `e` of §4.2. **Next week** is `e + 1`.
- **High-water mark**: the highest `sequence` a phone has accepted for a
  relay. The phone refuses anything lower.
- **Floor**: the rule for how few mirrors a signed set may name (§6.7).

The numbers, in one place:

| what | value | who holds to it |
|---|---|---|
| largest container in a full note | 65532 bytes | `bundle.MaxFullNoteContainer` (`update_note.go:110`), `addon_notes.rs:123` |
| largest pack beside a 2048-byte document | 47 010 bytes | helper `sign-freshness`, app `container()` |
| life of a note document | 360 hours (15 days) | helper default for `sign-freshness`; the app passes it |
| life of a mirror document | 72 hours | `freshness.DefaultTTL` (`document.go:56`), unchanged |
| longest life a phone accepts from a mirror or the Google channel | 96 hours (4 days) | phone; helper `publish-freshness` (§6.3) |
| longest life a phone accepts from a full note | 384 hours (16 days) | phone; helper `sign-freshness` (§6.3) |
| furthest a document's date may lie ahead of the phone's clock | 30 days | phone (§6.3) |
| life of a pack, its routes and its mirror set | 180 days | the helper's flag default and the app, at signing (§6.2) |
| note document signed again | when older than 24 hours (wave 4) | app |
| weeks a writer writes | `e`; from wave 4 `e + 1` and `e` | helper verbs, app (§6.4) |
| weeks a reader tries | `e`, then `e − 1` | unchanged |

### 6.1 The notes-only document (LAD-1, decision 26)

**Why.** A relay with no mirror signs no freshness document today, so
its full note is filler and no phone can get a new pack from a note. The
blocks are `freshness.rs:770-773` and `:793-796` (`no_pack_url`,
`too_few_providers`), `relay_identity.rs:878-880` (re-sign skips the
publish), and `addon_notes.rs:647-663` (no document, so no container).
The helper and the phone both demand an https address
(`document.go:258-263` and `:539-545`, `relaypack.go:359-366`). A
made-up address in a signed document would be dialled by some phone one
day. So the format changes instead.

**What a note cannot carry.** A pack in a note has no person's
credentials, and the phone keeps the ones it holds
(`core/trust/state.go:89-91`). So a note helps only when the credentials
a person holds still open the relay.

- It brings a phone back after a switch to the standby and after a move
  to a new address on the same server (rung L3). The server and its
  list of people stay as they were.
- It does not bring a phone back after a rebuild (rungs L4, L5, L6).
  The new server mints new credentials for every person (`renew.rs:3-8`,
  `mgmt/renew.go:15-26`, `cmd/daal-relay-mgmt/users.go:427`). The phone
  applies the new pack and then cannot sign in. The same holds for a
  rotation that makes new credentials (rung L1,
  `rotation/recommender.go:17-19`). After these, every person needs a
  new file, as the app already tells the publisher
  (`d2-extra.en.json:821`).
- The wave 1 rig world and the wave 1 end-to-end test use a switch to
  the standby or an L3 address move, never a rebuild. The plan's wave 3
  gate line about a rebuild is question 15 of §6.10.

**Shape.** The same kind, the same members, the same canonical JSON
(keys sorted), the same padding to a multiple of 2048 bytes. One member
differs:

```json
{"current_bundle_sha256":"<64 hex, SHA-256 of the pack>",
 "current_signed_url":"",
 "kind":"daal/freshness-v2",
 "last_modified":"2026-12-07T12:00:00Z",
 "mirrors":[],
 "not_after":"2026-12-22T12:00:00Z",
 "pad":"<zeros up to 2048 bytes in all>",
 "publisher_pub_hex":"<64 hex>",
 "relay_pack_id":"rp-…",
 "sequence":1796644800,
 "signature_hex":"<128 hex>",
 "supersedes":[]}
```

1. `current_signed_url` is present and is the empty string. Nothing
   replaces it: no new member, no new kind, no marker, no placeholder
   address. The member is never left out (`document.go:162` has no
   `omitempty`, so that a missing key cannot be a signal).
2. **How a reader tells it apart**: `current_signed_url` is empty, read
   after the signature has verified. A reader treats a missing member
   like an empty one. A value that is not empty must be an https URL with
   a host, as today.
3. `mirrors` is `[]` for a relay with no mirror. For a relay whose
   mirrors meet the floor it is the same set the mirror document carries.
4. Every other member means what it means today, and every other check
   stays: signature chain, `relay_pack_id` or `supersedes`, `sequence`,
   `not_after`.

**What the helper signs, and with which key.** The canonical bytes of
the padded document without `signature_hex`, exactly as for a mirror
document (`freshness.Sign`, `freshness.SignWithSubkey`). The key is the
publisher root key, or the relay's active sub-key with its certificate
in `subkey_cert`. The app picks the key the way `freshness::publish`
does today (`freshness.rs:818-831`). The pack is not signed again: it
carries its own signature. The container is not signed, and the seal of
a note is not a signature (§4.4).

**One counter for every document.** The app keeps one sequence per relay
(`freshness_last_sequence`, `freshness.rs:955-956`).

- One event takes one sequence: `S = max(last + 1, now)`, where `last`
  is the stored value.
- **The app records `S` at once, before the first helper call**
  (`record_freshness_sequence`). A sequence is spent the moment a call
  is started with it. A failed event wastes a number, which costs
  nothing. Today the number is recorded only after the upload call has
  answered (`freshness.rs:1064-1075`), and a hard failure returns before
  that (`:1003-1027`). So a signed document can exist at a sequence the
  app uses again for another pack, and phones refuse that second
  document as a rollback (`relaypack.go:458`). This happens when the
  counter runs ahead of the clock, which is the case the counter is for
  (`freshness.rs:943-956`).
- Every document signed in the event carries `S`, the same
  `last_modified`, the same `supersedes` and the same `mirrors`, and
  names the same pack. Both helper calls get the same `--now-unix`, the
  same `--sequence S` and the same `--min-sequence`: the value of `last`
  before the event.
- A relay that can upload to mirrors and has a GitHub note switch signs
  two documents per event: the note document (360 hours) and the mirror
  document (72 hours, with the address). When the upload cannot run (no
  pack address, or under the floor) the note document is signed alone.
  A relay with no GitHub note switch signs only the mirror document.
- Order: `sign-freshness` first, then `publish-freshness`. The first is
  local and quick. The second waits on the network, and the app may be
  closed while it waits. Each call runs whatever the other one answered.
  The note is written when a usable note document exists, also when the
  upload failed: a blocked relay with a dead mirror token is the case
  the note is for. Rule B1 has the steps.
- One cost, accepted: when the note document exists at `S` and the
  upload failed, a phone that read the note holds the mark `S` and
  refuses the older mirror document as a rollback. It reports
  `freshness_rejected` for the mirror until an upload goes through. The
  same state exists today when one mirror of two took the upload.
- On the phone two documents with one sequence are fine when they name
  the same pack. Rule P6 below makes that exact.

**The largest pack a note may carry.** The container that goes into a
note is

```
{"kind":"daal-refresh-v2","slot":"<16>","freshness":"<b64 D>","pack":"<b64 P>","standby_key":"<26>"}
```

A pack of `P` bytes fits beside a document of `D` bytes when

```
120 + b64(D) + b64(P) ≤ 65532          b64(n) = 4 × ceil(n / 3)
```

120 is the JSON around the two parts, with a 16-character slot and a
26-symbol standby key. The key is always counted, so a later reveal can
never push a note over the limit.

| document `D` | largest pack `P` |
|---|---|
| 2048 bytes (no sub-key, few or no mirrors) | 47 010 bytes |
| 4096 bytes | 44 961 bytes |
| 6144 bytes | 42 915 bytes |

The phone's own limit for the pack part is 48 KiB (49 152 bytes,
`frontmirror.go:70-75`). It never binds: the 65532-byte container is
tighter. The "48 KiB" in `docs/update-ladder-v2.md` is that part limit,
not the real one. Test packs are 3.7 to 6.3 KB, about a seventh of the
room.

**Reason words.**

- Helper: `pack_too_big`. `sign-freshness` answers it, signs nothing and
  writes no file, when the document would be notes-only and the pack does
  not fit. The answer carries `pack_bytes` and `pack_max` (§6.6).
- App: the GitHub switch's row (`NotesDetail`, `addon_notes.rs:208-230`)
  gains three members.

  `filler_reason`: why the last full note was filler. It is set on
  `gittag` rows only. On a `dnsnote` row it is always empty, and the
  screen reads `revealed` there. It is one of:

  | `filler_reason` | meaning |
  |---|---|
  | `""` | the full note carries a document (`carried_document` is true) |
  | `no_signed_pack` | the relay has no signed pack yet |
  | `signed_pack_changed` | the pack file on disk is not the one that was signed, and the document names no address |
  | `pack_expired` | the signed pack is past its end date; no phone would accept it |
  | `pack_too_big` | the pack does not fit and the document names no address |
  | `sign_failed` | the last signing failed for another reason; `sign_code` keeps the helper's code |
  | `document_expired` | the note document is past `not_after` and was not signed again |
  | `no_document` | no note document has been signed for the current pack (none on disk, or it names another pack) |

  `sign_code`: the helper's `code` from the last `sign-freshness` call
  that failed (`pack_too_big`, `io`, …). A call that signs clears it.
  It is kept on the row because signing and writing happen at different
  times, and the app may have been closed in between.

  `people_behind`: how many people on the relay cannot open this note
  (rule B7). It is set on both kinds of row.

  Rule B3 says how `container()` picks the word.
- Phone: no new word in wave 1 (ABI unchanged). In a full note, a
  notes-only document that cannot be used gives the ladder word
  `nothing_new`. From the Google channel it is handled exactly like the
  empty container (`errChannelEmpty`): the walk goes on, and if nothing
  else answers the outcome is the existing `freshness_unreachable`
  (rule P3).

**What the phone does (lane 1C).**

- **P1.** `VerifyFreshnessDocument` (`relaypack.go:359-366`) accepts an
  empty `current_signed_url`. The https check stays for a value that is
  not empty. The order of checks does not change: signature first.
- **P2.** A notes-only document is *usable* when one of these holds:
  (a) it names the pack the phone already runs (`current_bundle_sha256`
  equals the record's); (b) the container it came in carries a pack whose
  SHA-256 equals `current_bundle_sha256` (`inlinePackFor`,
  `frontmirror.go:221-230`).
- **P3.** A notes-only document that is not usable is not a result. In a
  full note, `verifyFullNote` (`ladder.go:825-856`) returns nothing, and
  the class word is `nothing_new` unless another note gives more. From
  the Google channel, or from an ordinary mirror that serves such a
  document, the source counts as holding nothing: the walk returns
  `errChannelEmpty` for it (`frontmirror.go:155`) and goes on to the next
  source. It is not a verification error (`isVerificationError`,
  `relaypack_refresh.go:1271-1278`), so nothing says "rejected". If no
  other source gives a document, the walk ends as it does today for an
  empty channel: outcome `freshness_unreachable`, counted as a failure
  for the back-off (`relaypack_refresh.go:791-799`). Nothing is stored:
  the high-water mark does not move, the mirror set is not adopted, and
  nothing else in that container is used.
- **P4.** The phone never dials for a notes-only document. The only dial
  site is `relaypack_refresh.go:850-853`; `fetchBundle` must never be
  called with an empty address, whatever came before.
- **P5.** The check of P2 runs before `adoptDocument` and `saveRecord`
  (`relaypack_refresh.go:831-837`). Reason: those two raise the
  high-water mark. If the phone raised it and then had no pack, the same
  document would be refused as a rollback on the next read
  (`checkFreshnessSequence`, `relaypack.go:448-459`), and the note that
  does carry the pack would be refused with it.
- **P6 (needs the lead's yes, question 1 of §6.10).** The record gains
  one member, `high_water_bundle_sha256`: the pack hash named by the
  document that set the high-water mark.
  - It is written only in the same save that raises the high-water mark
    to a strictly higher sequence, from a document that passed every
    check. A document at an equal sequence never changes it.
  - When the record has it, a document at exactly the high-water
    sequence is accepted only if it names the installed pack (today's
    rule) or that recorded hash. Any other pack at that sequence is
    refused as a rollback.
  - Today a phone that has never applied a pack accepts any pack at the
    high-water sequence, because its installed hash is empty
    (`relaypack.go:455`). That pass now applies only to a record that
    has no recorded hash, which is a record written by an older build.
  - The recorded hash moves with the record when the record is re-keyed
    to a new pack id (the re-key after an apply,
    `relaypack_refresh.go:887`).
  - It reaches the check as a new member of `FreshnessVerifyOpts`, next
    to `CurrentBundleSHA256` (`relaypack.go:257-266`).

  This repairs a fault that exists today on a phone that has applied a
  pack at least once: a mirror document verifies, the mark is saved
  (`relaypack_refresh.go:831-837`), and the pack download then fails.
  Every later copy of that same document is refused, and so is the note
  that carries the pack. It also closes the pass above for a phone on
  its first read, so it makes the rollback check tighter, not looser.

An older build refuses a notes-only document as "required fields
missing" and so sees nothing new. Only the two test phones hold builds
today; both need the new build.

**What the app does (lane 1B).**

- **B1, the event.** `freshness::publish` is the one function that runs
  an event. Its public signature does not change. Two facts decide what
  it does. *Notes*: the relay has a GitHub note switch, which means a
  `gittag` row in state `Ready` or `Building` (`addons.rs:81-86`;
  `Building` is the row `gittag_on` is turning on, B4). *Upload*: the
  relay can upload to mirrors, which means
  its mirror kinds meet the floor (§6.7) and it has a pack address, or
  its only mirror kind is `appsscript`. The steps:
  1. `no_signed_pack` and `signed_pack_changed` stop everything, as
     today.
  2. With neither notes nor upload, it stops with `blocked_reason`
     `no_pack_url` or `too_few_providers`, exactly as today and in
     today's order (`freshness.rs:770-796`). Nothing is signed and no
     sequence is spent.
  3. It takes `S` and records it (see "One counter" above).
  4. With notes: it calls `sign-freshness` with `--ttl-hours 360`,
     `--pack-file`, and `--out-file <staging_dir>/freshness-note.<op>.json.new`.
     It passes `--current-signed-url` when the relay has a pack address,
     and the `--mirror` set when the mirror kinds meet the floor. On
     `"ok":true` it renames the new file over
     `freshness-note.<op>.json` and clears the row's `sign_code`. On a
     failure it stores the helper's `code` in the row's `sign_code` and
     leaves the older note document alone: if that one still names the
     current pack and has not expired, it is still true and is still
     carried.
  5. With upload: it calls `publish-freshness` as today, with the values
     of step 3. It passes no `--ttl-hours` (72 by default). A hard
     failure marks the mirror rows failed as today.
  6. It calls `addon_notes::write_relay` whenever step 4 or step 5 ran,
     whatever they answered. Today that call needs a signed mirror
     document (`freshness.rs:1085-1087`).
- **B2, the callers.** `resign_and_republish`
  (`relay_identity.rs:878-880`) and the rotation path
  (`commands.rs:4419-4435`) call publish when the pack names a mirror or
  the relay has a `Ready` `gittag` row. The message that people "will
  not learn about this rotation over the network" is shown only when the
  relay has neither. `prior_pack_had_refresh_addresses` keeps its
  meaning: the pack named a mirror.
- **B3, the container.** The note document is kept at
  `<staging_dir>/freshness-note.<op>.json`. `container()`
  (`addon_notes.rs:647-685`) reads that file, not `freshness.<op>.json`.
  It returns the container, or the `filler_reason`. It decides in this
  order, and the first line that holds wins:
  1. No signed pack is recorded: `no_signed_pack`.
  2. The signed pack is past its end date: `pack_expired`. The date is
     `bundle.expires_at` in the pack's `manifest.json`, read the way
     `signed_publisher_name` reads the name
     (`relay_identity.rs:725-738`). It is read from the file because
     packs signed by an older build end after 30 days, not 180.
  3. The note document names the current pack and has not expired (the
     two checks of today, `addon_notes.rs:652-663`): build the
     container. The pack goes in when the file on disk is the signed
     one and the whole container is at most 65532 bytes. Otherwise the
     pack is left out if the document's `current_signed_url` is not
     empty. If it is empty, the note is filler: `signed_pack_changed`
     when the file is not the signed one, `pack_too_big` when it does
     not fit. The silent drop at `addon_notes.rs:679-684` goes.
  4. The row's `sign_code` is `pack_too_big`: `pack_too_big`. Any other
     `sign_code`: `sign_failed`.
  5. A note document for the current pack is there but has expired:
     `document_expired`.
  6. Otherwise: `no_document`.

  The helper's `pack_inline` is for the log and the tests. The app does
  not store it; step 3 applies the same rule to the bytes it has.
- **B4, no usable note document.** `gittag_on` and `tick`
  (`addon_notes.rs:1016-1034`) run one event before they write a
  `gittag` row whose relay has no usable note document: none on disk,
  one that names another pack, or one that has expired. So the first
  note of a new switch is a real one, and a relay whose switch was on
  before this build gets a real note the next time the app opens.
  - In `tick`, a `Ready` `gittag` row also counts as due (`due`,
    `addon_notes.rs:1007-1013`) when its relay has no usable note
    document. `tick` makes that test on the files, the way `container()`
    does. It does not read it from the row, because a row written by an
    older build has no `filler_reason`.
  - A row whose `sign_code` is `pack_too_big` is not due for this
    reason: nothing changed since the last try. A row with any other
    `sign_code` is due again once `RETRY_AFTER_SECONDS`
    (`addon_notes.rs:117`) have passed since `last_try_at_unix`.
  - `write_relay` and `write_gittag` never start an event themselves.
    The event writes the notes at its end (B1 step 6), so `tick` does
    not write that relay's rows a second time.
  - `gittag_on` writes its own row after the event, as today. When the
    event cannot sign, the switch still turns on and its first note is
    filler with the reason.
  - Wave 4 changes one thing here: "has expired" becomes "is older than
    24 hours" (§6.3).
- **B5.** A helper that does not know `sign-freshness` gives
  `E_DEPLOY_TOO_OLD` (`cli_bridge::verb_unknown`), never a silent filler.
- **B6, the report.** `PublishReport` (`freshness.rs:708-731`) gains
  three members: `note_signed` (bool), `note_sign_code` (the helper's
  code, empty when signed or when no note was asked for) and
  `mirrors_skipped` (`no_pack_url`, `too_few_providers`, or empty when
  the upload ran).
  - When the upload ran: every member means what it means today. One
    addition: when `publish-freshness` stops with `pack_too_big` (a
    Google-only relay whose pack does not fit, §6.6), `blocked_reason`
    is `pack_too_big`.
  - When the upload could not run and the note document was signed:
    `blocked_reason` is empty, `min_mirrors` is 0, `succeeded` is 0,
    `sequence` is `S` and `not_after` is the note document's.
  - When the upload could not run and signing failed: `blocked_reason`
    is `pack_too_big` or `sign_failed` (two new values).
  - `blocked_reason` keeps `no_pack_url` or `too_few_providers` only
    when the relay has no GitHub note switch (step 2 of B1).
  - The callers' test does not change: "published" stays
    `blocked_reason` empty and `succeeded >= min_mirrors`
    (`relay_identity.rs:881-894`, `commands.rs:4611-4622`,
    `addon_standby.rs:1228`, `addon_google.rs:1148`).
  - The test at `commands.rs:7321-7340` keeps its three words for a
    relay with no note switch and gains the note-switch case.
- **B7, people who cannot read the note.** After a person is removed,
  the first note write moves the relay to the next generation
  (`load_update_state`, `addon_standby.rs:618-668`, reached from
  `addon_notes.rs:411-416`). Every person who stays but holds a file of
  an older generation can then open no later note, and their phone
  cannot tell: it says `nothing_new`. `people_behind` is the number of
  people on the relay for whom `holders.get(fp) != Some(gen)`, the same
  test `code_to_send` makes (`addon_standby.rs:822`). Lane 1B fills it
  on every write of either kind of row. Lane 1D shows it beside "real
  note": this many people need a new file before their phone can read
  it.

**Which side checks what.**

| check | helper (1A) | app (1B) | phone (1C) |
|---|---|---|---|
| address empty or https | `Build`, `VerifyDocument` | passes the address only when the relay has one | P1 |
| pack hash equals `current_bundle_sha256` | `sign-freshness --pack-file` (`pack_mismatch`) | `container()` (`addon_notes.rs:668-673`) | P2 (`inlinePackFor`) |
| pack fits the note | `sign-freshness` (`pack_too_big`) | `container()`, B3 step 3, 65532 | `parseRefreshContainer` limits, unchanged |
| pack has not run out | none (the pack is not parsed) | `container()`, B3 step 2 | import and apply, unchanged (§6.2) |
| sequence only grows | `--min-sequence` | one counter, recorded before the first call | high-water mark, and P6 |
| life of a document | `Build`: at most 384. `publish-freshness`: at most 96 | passes 360 for the note, nothing for mirrors | 96 from a mirror or Google, 384 from a note (§6.3) |
| signature, sub-key window, pack id | signs | none | unchanged, before everything else |

**Worked example.** A relay with no mirror and a GitHub note switch. The
pack is 5 000 bytes. On 2026-12-07 12:00:00 UTC (unix 1796644800,
`e` = 2970) the publisher moves the relay to a new address on the same
server (rung L3).

1. The app signs the pack again as `resign_and_republish` does today.
   It takes `S` = 1796644800, records it, then calls
   `sign-freshness --sequence 1796644800 --min-sequence <last>
   --supersedes <the old pack id> --now-unix 1796644800 --ttl-hours 360
   --pack-file <pack>` with no `--current-signed-url` and no `--mirror`.
   There is no upload call: the relay has no mirror.
2. The helper checks the pack hash, sees `120 + 2732 + 6668 = 9520 ≤
   65532`, signs, and answers `"notes_only":true,"pack_inline":true,
   "pack_max":47010,"not_after":"2026-12-22T12:00:00Z"`.
3. The app builds the container (document, pack, no standby key) and
   calls `note-gittag publish`. The helper sets the slot to
   `name(gittag, 2970)` (with the §5 secret that is `opgkzxkc3nb4tqx4`)
   and seals it. The container is 9 477 bytes, so the note uses the
   16 384-byte bucket.
4. A phone on 2026-12-11 (week 2971) reads the newest tag, tries 2971,
   then 2970, and the note opens. It verifies the document, finds the
   pack inside with the right hash, applies it, and dials nothing. It
   then reaches the new address with the credentials it already holds.
5. Had the pack been 50 000 bytes: `sign-freshness` answers
   `{"ok":false,"code":"pack_too_big","pack_bytes":50000,"pack_max":47010}`,
   the app writes filler, and the switch's row says `pack_too_big`.

### 6.2 Life of a file (FILE-LIFE, decision 27)

**Today.** One number, 30 days, sets three dates at signing
(`bind-and-sign --expiry-days`, `cli.go:2689`; the app passes 30 at
`commands.rs:2624`; the library default is `binder.go:32`):

| date | set at | checked at |
|---|---|---|
| the pack's `expires_at` | `binder.go:334`, `:469` | import and every applied refresh: `sbp.go:336` (`ErrExpiredBundle`, shown as `route_expired`, `importer/util.go:68-69`) |
| each route's `valid_until` | the same value, `candidate_render.go:130` | import: `sbp.go:450` (`ErrExpiredRoute`) |
| the mirror set's `not_after` (the update seed in the file) | the same value, `binder.go:438-445` | every read of the stored set: `relaypack.go:549`, called from `relaypack_refresh.go:552-569` |

A person's file is the signed pack with that person's credentials
written in (`cli_users_pack.go`, `recipient_book.rs:787-850`). It has no
date of its own. **Its life counts from the day the pack was signed, not
from the day the file was made.** A pack inside a note is checked like
any imported pack (`importer/refresh_apply.go:70-121` calls
`bundle.VerifyBundle`), so it is refused after the same date.

**New.** The number is 180.

- Lane 1B: `commands.rs:2624` passes `expiry_days: 180`.
- Lane 1A: the default of `--expiry-days` (`cli.go:2689`) and the usage
  text (`:2666`) become 180.
- `defaultExpiry` (`binder.go:32`) is not touched in wave 1. No wave 1
  lane owns that file, and the helper always passes the flag's value
  (`cli.go:2915`), so the library default is reached only with
  `--expiry-days 0`. Lane 3B, which owns `relaypack/`, moves it to 180
  in wave 3.
- All three dates move together. No new field, no new check.

**A stored route never dies by date alone.** Reading the code, this is
already so: the dates are checked when a file is imported and when a
refresh is applied, not when a stored route connects. The connect check
refuses a route in trust state `expired` (`route_check.go:273`), but no
code in `core/` or `bundle/go/` sets that state from a date (searched for
`StateExpired`, `TrustExpired` and the word itself). Lane 1C confirms
this in writing and pins it with tests: a file imported on day 0 still
connects on day 31, day 45 and day 181. If lane 1C finds a setter, it
must not fire on a date alone.

How those tests reach day 31: import and apply check a pack against the
real clock, not a test's fixed time (`bundle.VerifyBundle` is
`verifyBundleCore(b, nil, time.Now().UTC())`, `sbp.go:257-259`, called
from `importer.go:260`, `:354` and `refresh_apply.go:86`). So the test
imports a long-lived fixture, then sets the stored route's end date
(`ExpiresAt`, `core/trust/state.go:258`) and the stored mirror set's
dates into the past, and then runs the connect check. It cannot import
"on day 0" with a fixed time.

**Does the note pass sign the pack again with the document? No.** It is
cheap to run: one `bind-and-sign` with the relay's stored identity and no
network (`relay_identity.rs:354-398`, `Freshness::AllowCached`). It is
not cheap in effect. Signing again changes `created_at` and `expires_at`,
so the pack's bytes and its hash change every time. Every phone would
then see a new pack on every read, apply it, and tell the person "a
newer file came". So the 180 days alone carry FILE-LIFE in wave 1. A
re-sign once the pack is old is question 3 of §6.10.

**When the pack itself runs out.** Adding a person does not sign the
pack again, so on a quiet relay the pack reaches day 180. From that day
every phone refuses the pack inside a note, and every new file is
refused at import. The app must not call such a note real: `container()`
returns filler with `pack_expired` (B3 step 2). A warning before that
day is part of question 3.

**What stays as it is.**

- A person is removed on the relay. A file running out removes nobody,
  and a file that has not run out keeps nobody.
- Every signature check, the revocation check, the pinned-publisher
  check and the sub-key window check are unchanged.
- The three date checks above stay in the code. Only the number moved.
- The stored mirror set is still dropped after its `not_after`. From
  then on the phone has the notes (when the file names carriers) and
  whatever a later applied pack brings.
- One bound grows with the number, and it is a real cost. The mirror
  set inside a file is not covered by the pack's signature. Its
  `not_after` is the only limit on an older signed set being swapped
  in, and on how long a phone keeps asking a host the publisher gave up
  (`relaypack.go:469-483`). The phone asks the imported set together
  with newer sets until that date (`endpointsFor`,
  `relaypack_refresh.go:513-526`). With 180 days, a mirror address
  signed into a file is asked by phones for up to 180 days after that
  pack was signed, even after a newer document names other mirrors.
  Whoever takes over a released name learns which addresses ask, and
  can serve a captured document again for its life (96 hours at most,
  §6.3). So: a publisher keeps every mirror name (bucket, Pages
  repository, Google script) for 180 days after the last pack that
  named it, and never releases it to be registered by someone else.
  This goes into the publisher help text and the threat model (lane
  2F). Keeping the mirror set at 30 days is question 18 of §6.10.
- A sub-key certificate lasts 90 days by default
  (`bundle/go/cmd/daal-publish/main.go:179`). A pack or document signed
  with a sub-key is refused once that certificate ends, whatever
  `expires_at` says (`subkey_chain.go:90`). See question 4 of §6.10.

### 6.3 Life of a document (DOC-CAP, decision 28)

| number | reason | where it is enforced |
|---|---|---|
| 360 hours (15 days) in a note | Once the ahead note exists (§6.4), a note can be found by name for at least 14 days after its last write: through the end of week `e + 2`. 15 is that plus one day. | Helper: default `--ttl-hours` of `sign-freshness`. App: passes 360. |
| signed again when older than 24 hours (wave 4) | Each time the publisher opens the app, the document has close to 15 days left again, and a phone whose clock runs up to a week fast still accepts it. | App, in the note pass at app start. At most two new tags a day (this week's note and next week's); the 40-tag prune (§4.7) keeps the list short. |
| 72 hours on ordinary mirrors | Unchanged. A mirror is a public address. Anyone who captured a document can serve it again, and a phone that has seen nothing newer would take it as current. A short life bounds how long that can hold a phone back. | Signer: `freshness.DefaultTTL`, `document.go:56`. The phone holds to it through the next row. |
| 96 hours (4 days) is the most a phone accepts from a mirror or the Google channel | Without this the 72 hours are only the publisher's habit. The note document of the same event has the same sequence and pack and lives 360 hours, and everyone who holds a person's file can read it out of the public tag (a removed person too, for notes written before the removal). Whoever can answer for one mirror host could serve it there for 15 days, and a mirror answer that verifies ends the walk before the notes are read (`relaypack_refresh.go:737-749`). 96 is 72 plus one day, so the helper's number can move a little without a new phone build. | Phone: the life check below, with the limit of the source. Helper: `publish-freshness --ttl-hours` above 96 is refused. |
| 384 hours (16 days) is the most a phone accepts from a full note | A document signed with a far end date, by mistake or by a bug, could hold a phone back for years. One day above 360, for the same reason. This does not bound a document whose `last_modified` is itself in the future; the last row does. | Phone: the life check below. Helper: `Build` and `VerifyDocument`. |
| 30 days is the furthest a document's date may lie ahead of the phone's clock | Both dates of a document come from the publisher's clock. A publisher phone whose date is wrong by a year signs a document that lives a year and 15 days as other phones see it, and the life check passes it. 30 days lets a phone that is up to a month behind keep working. A phone further behind already fails most TLS checks and looks for notes under the wrong weeks. | Phone: the date check below (question 10 of §6.10). |

**The phone's checks (lane 1C).** Both are new, both run in
`VerifyFreshnessDocument` after the signature has verified and after the
sequence check, and before the `not_after` check
(`relaypack.go:400-410`):

```
not_after − last_modified ≤ limit of the source       else ErrFreshnessLifeTooLong
last_modified − now ≤ 30 days                         else ErrFreshnessFromFuture
```

- The limit of the source is 96 hours for a document read from an
  ordinary mirror or from the Google channel, and 384 hours for a
  document read from a full note. `verifyWalkDocument`
  (`relaypack_refresh.go:1040-1060`) takes the limit from its caller:
  `walkEndpoints` passes 96 hours (`:1022`), `verifyFullNote` passes 384
  (`ladder.go:844`). It reaches the check as a new member `MaxLife` of
  `FreshnessVerifyOpts`. A caller that leaves it zero gets 96 hours, so
  a forgotten caller is strict (`FetchAndVerifyFreshness`,
  `relaypack.go:274`, is one).
- In the life check both dates come from the same signed document, so
  the phone's clock plays no part and there is no tolerance.
- Both errors count as verification errors (`isVerificationError`), so
  a mirror walk reports the existing word `freshness_rejected` and then
  goes on to the ladder where the ladder is allowed. A full note with
  such a document is dropped like any note that does not verify.
- A document refused for its life is never a clock reason. A document
  refused for a date in the future is one, from wave 4 (§6.5, C3).
- The order matters for wave 4: a document "refused for its date only"
  (C1) is one that passed both of these and failed only `not_after`.

**The helper's check (lane 1A).** `freshness.Build` refuses a life above
384 hours, and `freshness.VerifyDocument` refuses a document whose two
dates are further apart. `sign-freshness --ttl-hours` above 384 and
`publish-freshness --ttl-hours` above 96 are refused before signing. The
helper never signs what a phone would refuse from the place it is sent
to.

**What does not change.** The 10-minute tolerance on `not_after`
(`relaypack.go:132-136`). The app's own rule that an expired note
document is not carried (`addon_notes.rs:658-663`): the note is then
filler, with `filler_reason` `document_expired`.

Until wave 4 the app signs again by itself in one case only: the note
document has expired and the publisher opens the app (B4). So a note
document lives 15 days from the last event, where a document lived 3
days before. A publisher who opens the app after that gets a new one.

### 6.4 Writing next week's note ahead (AHEAD-RULES, decision 29, wave 4)

Fixed now, built in wave 4 (4A helper, 4B app, 4C reader).

**The three rules.**

- **A1.** Every pass that writes this week's note also writes next
  week's, with the same content: the same document, pack and standby
  key, or filler where this week's is filler. This holds for every
  caller of `addon_notes::write_relay` (after a publish, after a switch
  to the standby, from the note pass) and for both carriers.
- **A2.** After a person is removed, both notes are written under the new
  generation only (§2). Nothing is ever written again under an older
  generation, for any week. This also cuts off every person who stays
  but still holds a file of an older generation: they read nothing
  written after the removal, and their phone cannot tell. It says
  `nothing_new`. The publisher must give each of them a new file.
  `people_behind` (B7 of §6.1) is how the app says so.
- **A3.** A phone that holds more than one verified full note applies the
  one whose document has the higher `sequence`. On a tie it takes the
  note under the phone's own week `e`.

**How this ties to the weeks (§4.2).** A reader still tries `e`, then
`e − 1` (`bundle.NoteReaderEpochs`, `update_note.go:160-167`). That does
not change. A note written in week `e` under `e` is found in weeks `e`
and `e + 1`. The ahead note, written in week `e` under `e + 1`, is found
in weeks `e + 1` and `e + 2`. So a publisher who last opened the app in
week `e` stays readable through the end of week `e + 2`: 14 to 21 days,
where today it is 7 to 14.

**The helper (4A).** Both note verbs gain `--ahead`: write under
`e + 1` in place of `e`, and nothing else differs (§6.6). The answer
carries the epoch written.

**The app (4B), in this order for each GitHub switch.**

1. `note-gittag publish --ahead`, with tag sequence `s`.
2. `note-gittag publish`, with tag sequence `s + 1`.

The ahead note goes first so that the newest tag is this week's note,
which is what a phone needs in the common case. If step 1 fails, step 2
still runs, and the row keeps `last_error` so the pass is tried again
(as today, after ten minutes or more). For the DNS switch the order does
not matter: `note-dns publish`, then `note-dns publish --ahead`.

An unchanged pass writes nothing: the helper answers
`already_published` or `epoch_written` for both (`publish.go:253-275`).
At the start of week `e + 1` the name for "this week" already holds last
week's ahead note, so only the new ahead note is written. The newest tag
is then an ahead note until the next event, and a phone reaches this
week's note through R1 below. With the daily re-sign of §6.3 the next
event comes the same day.

**After a removal (A2), per carrier.**

- DNS: the app already removes the records of older audiences after each
  write (`addon_notes.rs:860-881`), and that removal already covers
  `e + 1` (`PlanNoteDNSRemove`, `dns_note.go:376-388`). So an ahead note
  of the old generation is taken down by the first write after the
  removal. Nothing to add.
- GitHub: older tags stay in the repository. An ahead tag of the old
  generation holds only what was written before the removal, which the
  removed person could already read. Every later tag is sealed under the
  new generation.

**What changes for the reader (4C).**

- **R1, git tag carriers.** Today a reader takes the full note from the
  newest note tag only (`carrier_gittag.go:229` and `:289`,
  `carrier_goproxy.go` the same). New: when no held secret opens that
  note at the reader's weeks, the reader reads the full note of the
  second newest note tag once, and stops there. It never reads a third.
  This is what makes the ahead note readable in week `e + 2`, and what
  covers a pass that stopped between its two writes.
- **R2, every carrier.** `weighNotes` (`ladder.go:773-805`) returns the
  first full note that is new. New: among the full notes one read
  returned, it takes the one with the highest document `sequence` (A3).
  The drill already does this across carriers.
- Micro notes need no change. A reader already tries every tag, newest
  first, and the signed commitment decides (`carrier_gittag.go:136-146`).
- DNS needs no change. A reader asks one week per walk and already
  remembers when this week's name was absent (`ladder.go:729-758`).
- The high-water mark makes A3 safe across walks as well: once the
  higher sequence is applied, the lower one is refused.

**Worked example.** `e` = 2970 (Thursday 2026-12-03 to Wednesday
2026-12-09). The names under the §5 secret are `opgkzxkc3nb4tqx4`
(2970) and `52k7loroxnj6rscn` (2971).

1. Monday 2026-12-07: an event with sequence 100. The app writes the
   ahead note (week 2971, tag `v0.41.0-…`), then this week's note (week
   2970, tag `v0.42.0-…`).
2. The publisher does not open the app again.
3. A phone on 2026-12-12 (week 2971) tries 2971, then 2970. The newest
   tag is the note for 2970 and opens. One read.
4. A phone on 2026-12-19 (week 2972) tries 2972, then 2971. The newest
   tag does not open. By R1 it reads the second newest tag, the ahead
   note for 2971, which opens. The document was signed 12 days ago and
   lives 15, so it verifies.
5. A phone on 2026-12-23 (still week 2972): the note opens, but the
   document ended on 2026-12-22. It is refused for its date only (§6.5).
6. Removal case: on Tuesday 2026-12-08 the publisher removes a person and
   switches to the standby (sequence 101). The app writes both notes
   under `people/2`. The removed person's secret opens tags 41 and 42
   (sequence 100, the old address) and nothing after. A phone with the
   new secret reads sequence 101. A person who was not removed but
   still holds the old file also opens only tags 41 and 42. Their phone
   reads `nothing_new` until it imports a new file, and the publisher's
   row shows `people_behind` above zero until then.

### 6.5 Phones with a wrong clock (CLOCK-REASON, wave 4)

A phone's clock chooses the note names it looks for (§4.2) and decides
whether a document has expired. Below, the publisher's clock is right,
its week is `e`, and the phone's week is `p`. A publisher with a wrong
clock looks to every phone like a phone with a wrong clock; see
question 16 of §6.10.

**The word.** `clock_mismatch`. It means: Daal found something the
publisher signed or sealed, it is right in every way but its date, as
this phone's clock sees it. It does not claim the phone is the one that
is wrong. A publisher who has been away for three weeks gives the same
result, so the sentence for the person must cover both ("check the date
on this phone; if it is right, the person who runs your relay has not
opened their app for a while"). The word arrives with ABI 73 (lane 4C).
Wave 1 builds none of this. The one date check wave 1 does build (§6.3,
30 days) says `freshness_rejected` until wave 4.

**When the phone says it (lane 4C).** None of these adds a network
request, and none of them accepts anything that is refused today.

Two limits hold for C1 and C2. Without them the word would be a false
alarm in the most common real state, a publisher who is simply away.

- **News only.** The word is set only when the phone found news it
  could not use. News means: the document names a pack other than the
  installed one, or the container holds a standby key that the signed
  commitment accepts and the routes do not keep. A document that names
  the installed pack and brings no new key means the phone has missed
  nothing. The result then stays what it is today.
- **Only when the walk ends empty.** The word is set only when the walk
  ends with nothing applied and no key accepted. A walk that ends with
  an update owes no sentence.

The three triggers:

- **C1, refused for its date only.** A document passed every check up to
  and including the signature, the pack id, the sequence, and the two
  new checks of §6.3, and failed only `not_after`. Today that is
  `freshness_rejected` on a mirror and a silent drop in a note
  (`ladder.go:844-846`).
- **C2, a note under a week the phone does not expect.** C2 looks only
  at the notes the reader would have used had they opened: the full note
  and the micro note of the newest tag, and of the second newest tag
  when R1 read it. It never tries older tags. A reader tries every
  listed tag for micro notes (`carrier_gittag.go:134-146`), and old tags
  rightly open under `p − 2` and `p − 3`, so without this limit a
  healthy phone with a correct clock could get the word. When no held
  secret opens those notes at `p` and `p − 1`, the reader tries them at
  `p + 1`, `p + 2`, `p + 3`, `p − 2` and `p − 3`. A full note that opens
  this way sets the word only when its document's signature verifies
  and it brings news. Its date is not judged here. A micro note sets
  the word only when the signed commitment accepts its key and the
  routes do not keep it. Nothing that opens this way is ever applied,
  and its key is never offered to the standby store.

  On the DNS carrier C2 never fires. A reader holds nothing for a week
  it did not ask (it asks one week per walk, `ladder.go:729-758`), and
  asking more weeks would add requests. A phone that can reach only DNS
  and whose week is outside `e − 1` to `e + 2` reads `nothing_new`.
- **C3, signed in the future.** A verified document whose
  `last_modified` is more than 24 hours after the phone's clock is still
  accepted as today, and the word is set beside the result. When it is
  more than 30 days after, the document is refused (§6.3) and the word
  is set. The two limits above do not apply to C3.

A document refused by the life rule (§6.3) is never `clock_mismatch`.

**What each phone sees.** "Now" is today's build; "wave 1" adds the
15-day note document; "wave 4" adds the ahead note, R1, signing again
each day, and the word. "News" is as defined above.

| phone | its week `p` | notes it looks for | does a document verify | result |
|---|---|---|---|---|
| 8 days behind | `e − 1` (`e − 2` on the first day of week `e`) | names for `p`, `p − 1`. The newest tags hold `e` and `e + 1`: neither opens. Older tags from last week still open as micro notes when they hold a revealed key. DNS: last week's records are still there (`dns_note.go:368`) and open. | A mirror document verifies: by the phone's clock it has not expired, and 8 days ahead is under the 30-day limit. A note document is never reached. | Now and wave 1: `nothing_new` from notes; mirrors work. Wave 4: when the newest note holds news, `clock_mismatch` by C2 (it opens at `p + 1` or `p + 2`). When it holds none, `nothing_new`, which is right. When a mirror answers, the update is applied and C3 sets the word beside it. |
| 8 days ahead | `e + 1` (`e + 2` on the last day of week `e`) | names for `p`, `p − 1`. `p = e + 1`: the newest tag (`e`) opens. `p = e + 2`: only the ahead note opens, through R1 (wave 4). | A note document verifies when it was signed less than 7 days ago. A 72-hour mirror document is always expired for this phone. | Now: `nothing_new` from notes, `freshness_rejected` from mirrors. Wave 1: the note is read when `p = e + 1` and the document is under 7 days old. Wave 4: the update is read from the note and applied, and no word is set. A note document older than 7 days that holds news gives `clock_mismatch` by C1. A mirror document on a scheduled poll, where the ladder does not run, gives `clock_mismatch` by C1 when it names another pack, and `freshness_rejected` as today when it does not. |
| 20 days ahead | `e + 3` (`e + 2` on the first day of week `e`) | names for `p`, `p − 1`. `p = e + 3`: no note opens. `p = e + 2`: the ahead note opens (wave 4). | Never: 20 days is more than the 15 a note document lives. | Now and wave 1: `nothing_new` or `freshness_rejected`. Wave 4, with news: `clock_mismatch`, by C1 when a note opens and by C2 (the newest note opens at `p − 3` or `p − 2`) when none does. With no news: `nothing_new`. |

More facts for the lanes that test this:

- Rig clock cases publish a changed pack or a new standby key first.
  With nothing new, the right answer for a wrong clock is `nothing_new`.
- The clock cases in the rig run on the git tag carrier. C2 never fires
  on DNS.
- With a sub-key, a certificate that began less than 8 days ago is "not
  yet valid" for a phone 8 days behind (`subkey_chain.go:90`). That
  reads as a signature failure, not as a clock reason. Rig cases for
  clocks use a root-signed relay.
- A pack is refused after its `expires_at` by the phone's clock. With 180
  days this matters to a phone 20 days ahead only when the pack is more
  than 160 days old.

### 6.6 The helper's verbs and flags

Names follow the verbs in `publisher/deploy/cli/cli.go:84-190`
(`publish-freshness`, `bind-and-sign`, `note-gittag`, `note-dns`).

**New verb, wave 1 (lane 1A): `sign-freshness`.** It signs one freshness
document and writes it to a file. It has no upload flags and opens no
connection.

```
daal-deploy sign-freshness
    --relay-pack-id ID              required
    --current-bundle-sha256 HEX     required
    --publisher-pub-hex HEX         required
    --root-priv-file F              the key: this,
    --subkey-priv-file F            or these two together
    --subkey-cert-file F
    --pack-file F                   required: the pack the document names
    --out-file F                    required: the signed document, exact bytes
    --sequence N                    required, above zero (no clock default)
    --min-sequence N                optional: refuse unless sequence is above it
    --supersedes ID                 optional, repeatable
    --mirror provider=https://url   optional, repeatable; none, or a set that meets the floor
    --current-signed-url URL        optional: absent means a notes-only document
    --ttl-hours H                   optional: default 360, from 1 to 384
    --now-unix T                    optional: the signing time; 0 or absent means the clock
```

- `--pack-file` is read to check two things: its SHA-256 equals
  `--current-bundle-sha256`, and it fits the note (§6.1). It is not
  parsed.
- With `--current-signed-url` and a pack that does not fit, the document
  is still signed and the answer says `"pack_inline":false`. Without the
  address, the answer is `pack_too_big` and nothing is signed.
- `--mirror` and `--current-signed-url` do not depend on each other. A
  document may name mirrors and no address (a relay whose mirrors meet
  the floor but that has no pack address).
- The app always passes `--min-sequence` (0 at the first event),
  `--ttl-hours 360` and `--now-unix`. It leaves out `--supersedes`,
  `--mirror` and `--current-signed-url` when it has nothing to put in
  them.
- Stdout is one JSON object on one line, ending in one line feed. The
  members come in exactly this order (shown on several lines here only
  to fit the page):
  (Corrected 2026-12-04, lane 1A: this said "written the way the note
  verbs write theirs (`cdnWriteJSON`)", but `cdnWriteJSON`
  (`cli_addon_cdn.go:124`) writes indented JSON over several lines. The
  verb writes one compact line with `json.Encoder`, HTML escaping off,
  as the pinned bytes below need.)

  ```
  {"ok":true,"verb":"sign-freshness","relay_pack_id":"..","sequence":N,
   "last_modified":"..","not_after":"..","notes_only":true|false,
   "pack_inline":true|false,"doc_bytes":2048,"pack_bytes":N,"pack_max":N,
   "signed_doc_path":".."}
  {"ok":false,"verb":"sign-freshness","code":"<code>"}
  {"ok":false,"verb":"sign-freshness","code":"pack_too_big","pack_bytes":N,"pack_max":N}
  {"ok":false,"verb":"sign-freshness","code":"seq_behind","min_sequence":N}
  ```

  `pack_max` is the largest pack that fits beside this document, by the
  formula of §6.1. The exact bytes of two answers are pinned in the
  shared vector (§6.8).

| `code` | exit | meaning |
|---|---|---|
| (ok) | 0 | signed and written |
| `io` | 1 | a file could not be read or written, or signing failed |
| `bad_input` | 2 | a missing or malformed flag, a life outside 1 to 384, a mirror set under the floor |
| `pack_too_big` | 3 | notes-only and the pack does not fit; carries `pack_bytes`, `pack_max` |
| `pack_mismatch` | 4 | the pack file is not the one `--current-bundle-sha256` names |
| `seq_behind` | 6 | `--sequence` is not above `--min-sequence`; carries `min_sequence` |

  No key, file content or path other than `signed_doc_path` is printed.
  The app reads `code`, not the exit status. Its bridge must read stdout
  on a non-zero exit too, the way the note verbs' runner does
  (`run_note`, `addon_notes.rs:282`). The generic runner hands back only
  stderr then (`cli_bridge.rs:2704-2709`).

**`publish-freshness`, wave 1 (lane 1A).** Three changes, nothing else:
the first three points below. The fourth is already there.

- `--ttl-hours` (it exists, `cli.go:2300`) is refused above 96, with
  exit status 2 like any bad flag. Its default stays 72. Everything this
  verb signs goes to a mirror or to the Google channel, and a phone
  takes at most 96 hours from those (§6.3).
- `--current-signed-url` may be left out in one case only: every upload
  target is the Google channel and `--appsscript-pack-file` is given.
  The container then carries the pack, and the document is notes-only.
  In every other case the flag is required, as today (`cli.go:2326-2331`),
  because an ordinary mirror serves a bare document and the phone would
  have no pack. If the pack does not fit the Google container
  (`appsscript/container.go:35-37`), the helper stops before any upload,
  exits with status 3 (the verb uses 0, 1 and 2 today) and prints the
  one stderr line
  `publish-freshness: pack_too_big pack_bytes=<n> pack_max=<m>`. Every
  stderr line of this verb begins with `publish-freshness: `
  (`cli.go:2335` onward), so the app looks for the word `pack_too_big`
  anywhere in stderr and reports `blocked_reason` `pack_too_big`.
- For a notes-only document the Google backend must not fall back to a
  container without the pack. Today it does so quietly (`Container`,
  `appsscript.go:398-404`; `ErrPackTooLarge`, `container.go:163-165`).
  The fallback stays for a document that names an address.
- `--now-unix` exists already (`cli.go:2294`), as it does on
  `bind-and-sign` (`cli.go:2688`).

**The note verbs, wave 4 (lane 4A).**

```
note-gittag publish --creds-file F|- [--ahead] [--now-unix T]
note-dns    publish --creds-file F|- [--ahead] [--now-unix T] [--dry-run]
note-dns    remove  --creds-file F|- [--now-unix T] [--dry-run]
```

- `--ahead`: write under `e + 1`. Stdout gains `"ahead":true`, and
  `epoch` is the week written. `note-dns publish --ahead` writes the six
  records for `e + 1` and sweeps nothing. `note-dns remove` already
  removes `e + 1`.
- `--now-unix T`: the test seam for time, in seconds; 0 or absent means
  the clock. `note-gittag` already takes `now` in its creds JSON
  (`cli_note_gittag.go:37`). When both are given and differ, the answer
  is `bad_input`.

**No base address flag for GitHub.** The GitHub verb keeps
`https://api.github.com` (`gittag.go:51`). Tests point it at a fake
without any flag:

- Go unit tests use the seam `newNoteGitTagClient`
  (`cli_note_gittag.go:87-92`) and `gittag.Config.BaseURL`
  (`gittag.go:61`).
- The end-to-end test world (`fakeworld`, lane 1F) answers for
  `api.github.com` the way it already answers for the hosting company and
  for Cloudflare: through its proxy and its test certificate authority
  (`HTTPS_PROXY`, `SSL_CERT_FILE`; `fakeworld.go:5-8`, `:67`, `:1202`).
  The GitHub client uses Go's default transport (`gittag.go:90-93`), which
  honours both.
- The rig (lane 1E) uses its lab hosts file and lab certificate authority
  (`test-rigs/worldbox/driver/publisher.go:132-138`).

A flag that moves the GitHub address would also move the token. The
production helper keeps no such switch. Question 2 of §6.10 names the
fallback.

**Wave 2 additions (lane 2G; the design is `specs/address-moves-v1.md` part B).**
Every new member is optional for a reader: an older helper leaves it out,
and the app then reads the safe side.

- `note-gittag publish`: every publish line carries `"tag_tried"`
  (true or false), on success too, except a `bad_input` failure; `check`
  never carries it. False means the tag request was never sent, so
  nothing was written. Absent (an older helper) on a `network` or
  `github` failure is read as "may have been written". After a tag
  request with no answer or a 5xx answer, the helper reads the tag back
  once; a tag that is there turns the line into a plain success
  (`"ok":true,"changed":true,"tag_tried":true`). The read-back does not
  run after a 4xx answer.
- `publish-freshness`: each row carries `"sent"` and `"answered"`, both
  always written. A failed row may hold the document only when it was
  sent and not answered. Absent members (an older helper) are read as
  "may hold". The r2, ghpages and appsscript backends mark their
  failures; the disabled ipfs backend reads `sent:true, answered:false`.
  Exit statuses are unchanged.
- `floating-ip release` refuses with exit 2, empty stdout and a first
  stderr line starting `E_ADDRESS_IN_USE:` when it is given another id
  together with the relay's current address, or the relay's standby by
  id or by address. The refusal comes before any provider or relay call,
  `--skip-unbind` does not lift it, and its text names no address.
- `standby add` and `standby remove` take `--keep-fip-id ID`,
  repeatable, once per old address the relay keeps on purpose. Such an
  address is never released or adopted as a stray standby. `standby
  promote` and `standby price` do not take the flag (exit 2, the same
  answer an older helper gives on add and remove).
- The in-code comments of `cli_note_gittag.go`, `cli.go`
  (`publishFreshnessResult`, `runReleaseFIP`) and `cli_addon_standby.go`
  say the same. tools/check-deploy-so-manifest.sh requires the strings
  `tag_tried` and `keep-fip-id` in every staged Android helper.

**Wave 2 finishing additions (PACK-FETCH, decisions D-P1 to D-P7 of
2026-12-09; the design is `build/finish/wave-2/pack-seen-design.md`).**

- New verb `pack-look --url U`. It fetches U once the way a phone does
  (`core/bootstrap/fetcher.go`, copied verbatim into
  `freshness/backends/packlook/phonefetch.go` and checked by a test that
  compares the two texts): HTTP/1.1 over TLS 1.2 or later, the phone's
  request bytes, no redirect followed, only 200 counts, a cap of 8 MiB
  (`maxFreshnessBundleBytes`), one 10 second deadline. One JSON line on
  stdout, exit 0: `{"ok":true,"sha256":HEX,"size":N}` or
  `{"ok":false,"reason":W}` with W one of `bad_address`, `not_found`
  (404, 410), `redirect` (300, 301, 302, 303, 307, 308), `wrong_answer`
  (another status, a 304 included, or an answer that is not HTTP), `too_big`, `network` (no connection, a TLS
  refusal, 408, 425, 429, 5xx, a cut or broken body, the deadline). A
  flag error exits 2. The line never repeats the address. The address
  rule (`https://`, a host of letters, digits, dots and dashes, an
  optional port 1 to 65535, printable ASCII only, no `#`, every `%`
  followed by two hex digits, not `localhost` and not a loopback,
  private, link-local, unspecified or 100.64.0.0/10 IP literal; the last
  is the shared address space of carrier NAT and Tailscale, whose hosts
  get public certificates, review RR2-3; one trailing dot is removed
  before these checks, no label is empty, and a name whose last label is
  all digits or starts with `0x` must be a plain dotted quad, because a
  resolver reads `127.1`, `2130706433` or `0x7f.0.0.1` as an IPv4
  address, review ADDR-NUMERIC-FORMS) is the table
  `packlook/testdata/addresses.json`, which the wizard's
  `pack_address_usable` reads too. The dialer also refuses such an IP
  after the name is resolved, and answers `network`: a host only this
  device's network reaches says nothing about what a phone gets. There
  an IPv4-mapped address (`::ffff:0:0/96`) or a NAT64 address
  (`64:ff9b::/96`) follows the rule of the IPv4 address inside it. It
  runs on any device; it needs no key.
- The wizard looks with `pack-look` after a send that uploads to R2 or
  Pages, and after a send whose GitHub note names the download address
  without the pack inside (lead answer Q2 of 2026-12-09): a phone reads
  that note and fetches the pack there.
- `publish-freshness`: an `appsscript` row carries `"pack_inside"` (true
  or false) when it took the document: whether the container it uploaded
  carried the pack. Absent (an older helper, or another kind) reads as
  "not known", and the app then never counts the Google channel as
  bringing the pack.
- tools/check-deploy-so-manifest.sh reads the verbs from `cli.go`, so a
  staged Android helper must be rebuilt to carry `pack-look`.

### 6.7 Google as the only mirror (GOOGLE-ONLY, decision 30)

The floor, the same on all three sides: a signed mirror set is valid
with two or more different providers, or with exactly one mirror whose
provider is `appsscript` (the Google channel). One ordinary mirror alone
is still refused everywhere.

| side | today | wave 1 |
|---|---|---|
| Helper | Already admits it: `MeetsMirrorFloor` (`mirrors.go:131-136`), `NewMirrorSet` (`:270`), the binder's `MeetsFloor`. | Lane 1A: no rule changes. Tests that pin both halves: `bind-and-sign --freshness-mirror appsscript=<url>` alone binds; one `r2` alone is refused. |
| App | `meets_mirror_floor` admits it (`freshness.rs:189-191`), but `mirror_args` returns nothing under two kinds (`freshness.rs:585-601`), so the pack is signed with no mirror, and `publish` stops at `no_pack_url` (`:770-773`). | Lane 1B: `mirror_args` uses `meets_mirror_floor`, so the pack names the Google mirror. For a relay whose only mirror kind is `appsscript`, `publish` no longer needs a pack address: it calls `publish-freshness` without `--current-signed-url` and with `--appsscript-pack-file` (the app passes it already, `freshness.rs:874-878`). |
| Phone | Already admits it: `ValidateMirrorSet` (`relaypack.go:576-618`), `MeetsMirrorFloor` (`frontmirror.go:137-142`). | Lane 1C: no rule changes. A test that a file whose set is one `appsscript` mirror imports and is walked. |

A Google-only relay with a GitHub note switch also signs a note
document, by B1. Both documents follow §6.1.

### 6.8 Test data, and the one shared vector

**Files that are regenerated (lane 1C).** The three documents
`core/abi/testdata/freshness-doc-current.json`, `-rotated.json` and
`-foreign.json` were minted with `--ttl-hours 87600`
(`mint-freshness-fixtures.sh:110`): signed 2025-08-17, ending 2035. The
life rule of §6.3 refuses them. Lane 1C changes the script to a life the
phone accepts from a mirror (72), runs it, and moves `fixtureNow`
(`freshness_rotation_wire_test.go:92`) inside the new window. The script
throws its key away, so both packs (`freshness-3mirrors.sbp`,
`freshness-3mirrors-rotated.sbp`) and the three values pasted into the
test are regenerated in the same run. Ordinary documents keep their
shape, so nothing else in those files changes. The packs keep
`--expiry-days 3650`: the engine checks a pack against the real clock
(`sbp.go:257-259`), so a fixture pack must outlive the tests.

The script compiles the real helper from the shared tree
(`mint-freshness-fixtures.sh:35`). That is one heavy job: run it alone.
Lane 1A is editing that same code in the same wave, so the build may
fail half way through an edit. Lane 1C therefore adds an override to
the script: when `DAAL_DEPLOY_BIN` is set, the script uses that binary
and builds nothing. If the helper in the tree does not compile, lane 1C
builds it from a clean copy of commit 4132e90 in a scratch folder
(`git archive`, which only reads git) and points the script at it. The
fixtures need nothing newer than that commit.

Tests that sign their own documents with a long life (in `core/refresh`
for 1C, in `publisher/deploy/freshness` for 1A) are shortened by the
lane that owns them.

**The shared vector.** One set of bytes that the Go helper produces and
the Go reader and the Rust app both consume, so the three sides cannot
drift. It lives in

```
publisher/deploy/freshness/testdata/notes-only-v1/
```

which lane 1A owns. Lane 1A makes it; nobody else writes there.

The vector is a real case: a relay with no mirror moves to a new address
on the same server (rung L3). The phone holds the pack from before the
move. The note carries the pack from after it.

| file | what it is | made how |
|---|---|---|
| `pack-prev.sbp` | the pack before the move: a real pack with no mirror, signed by the vector key | once, with `bind-and-sign --now-unix 1796558400 --expiry-days 3650`; committed as an input |
| `pack.sbp` | the pack after the move: the same operator record with only the address changed, the way `mint-freshness-fixtures.sh:89-101` changes it | once, with `bind-and-sign --now-unix 1796644800 --expiry-days 3650`; committed as an input |
| `recipient.sbp` | `pack-prev.sbp` with one made-up set of credentials written in, so a test can import it and hold routes | once, with `users-pack-sbp`, as `mint-freshness-fixtures.sh:86-87` does; committed as an input |
| `inputs.json` | every input below, the public key, both packs' ids and hashes; no private key | written by the 1A test |
| `sign-freshness.args.json` | the exact argument list that makes `document.json` | written by the 1A test |
| `sign-freshness.ok.json` | the exact stdout of that call | written by the 1A test |
| `sign-freshness.too-big.json` | the exact stdout for a pack that does not fit | written by the 1A test |
| `document.json` | the notes-only document for `pack.sbp`, 2048 bytes | `sign-freshness`, from the argument list |
| `container-app.json` | the container as the app builds it | see below |
| `container.json` | the container as the helper seals it | `gittag.SlotContainer` of `container-app.json` |
| `note.txt` | the sealed full note in its text form, what the file `n` holds | the git-tag writer's own seal |

Inputs:

- The publisher root key is the Ed25519 key whose seed is the 32 bytes
  `00 01 … 1f`. Tests build it in code. It is a published test value and
  signs nothing real.
- The two packs live 10 years because the engine checks a pack against
  the real clock (`sbp.go:257-259`; the existing fixtures do the same,
  `mint-freshness-fixtures.sh:76`). 180 days is the product number, not
  the vector's. `pack.sbp` is signed one day after `pack-prev.sbp`,
  because the importer refuses a pack that is older than what a route
  holds (`core/trust/state.go:82-85`). The two packs have different
  pack ids, as after any L3.
- The update secret is `u` (people) of §5. No standby key. No sub-key.
  No mirror. No address.
- `sign-freshness.args.json` is a JSON list of strings. It starts with
  the verb, follows the order of the listing in §6.6, and has `{KEY}`,
  `{PACK}` and `{OUT}` in place of the three paths:

  ```
  ["sign-freshness",
   "--relay-pack-id","<id of pack.sbp>",
   "--current-bundle-sha256","<SHA-256 of pack.sbp>",
   "--publisher-pub-hex","<the vector public key>",
   "--root-priv-file","{KEY}",
   "--pack-file","{PACK}",
   "--out-file","{OUT}",
   "--sequence","1796644800",
   "--min-sequence","0",
   "--supersedes","<id of pack-prev.sbp>",
   "--ttl-hours","360",
   "--now-unix","1796644800"]
  ```

  1796644800 is 2026-12-07T12:00:00Z, `e` = 2970. So `not_after` is
  `2026-12-22T12:00:00Z` and the slot is `name(gittag, 2970)` =
  `opgkzxkc3nb4tqx4`.
- `sign-freshness.ok.json` is the stdout of that call, with the value of
  `signed_doc_path` replaced by `{OUT}`.
- `sign-freshness.too-big.json` is the stdout of the same list with two
  changes: `{PACK}` is a file of 47 011 zero bytes, and
  `--current-bundle-sha256` is that file's SHA-256,
  `ea1bf9728412350a29e113f615697a2f5f0a647109cd23a3999398fcb896cac4`.
  The exit status is 3 and the bytes are exactly
  `{"ok":false,"verb":"sign-freshness","code":"pack_too_big","pack_bytes":47011,"pack_max":47010}`
  and one line feed. (The helper builds the padded document first, so
  that `pack_max` is exact, then checks the fit, then signs.)
- `container-app.json` is exactly, with no spaces and the members in
  alphabetical order (what `serde_json` writes for the app's map):
  `{"freshness":"<b64 of document.json>","kind":"daal-refresh-v2","pack":"<b64 of pack.sbp>","slot":"aaaaaaaaaaaaaaaa"}`.
  The slot is the app's placeholder (`addon_notes.rs:121`).
- `container.json` is the same parts in the helper's member order
  (`kind`, `slot`, `freshness`, `pack`) with the real slot.
- The seal is the writer's own, whose nonce comes from the container
  (`sealFull`, `gittag/notes.go:97-101`), so `note.txt` is the same on
  every run.

The test each lane adds:

- **1A (Go, `publisher/deploy/cli`), the producer.** A golden test that
  runs the real verb through the command-line entry point with exactly
  the arguments of `sign-freshness.args.json`, and compares
  `document.json`, both stdout files, `container.json` and `note.txt`
  byte for byte. With `DAAL_UPDATE_VECTORS=1` it writes them. It also
  checks: `VerifyDocument` accepts `document.json`; a pack of 47 010
  bytes fits beside a 2048-byte document and 47 011 gives `pack_too_big`;
  `sign-freshness` takes a life of 384 hours and refuses 385;
  `publish-freshness` takes 96 and refuses 97. One more test binds the
  largest real pack (every way a relay can serve, a standby, a Google
  mirror) and fails if it is over 44 961 bytes; its size goes in the
  lane report.
- **1C (Go, `core/refresh`), the reader.** It reads the directory by the
  path `../../publisher/deploy/freshness/testdata/notes-only-v1/`. Where
  a case needs a document the vector does not hold, the test signs it
  with the vector key.
  - (a) `document.json`, read as a note document, verifies at the
    signing time and 14 days later, and is refused 15 days and 11
    minutes later. Read as a mirror document it is refused for its life
    at any time.
  - (b) After importing `recipient.sbp` and giving the reader `u`
    (people) as its held secret, `note.txt` opens at a time in week 2970
    or 2971 and the container equals `container.json`. The pack inside
    is applied: the stored route has the new address, the record sits
    under the id of `pack.sbp` with the high-water mark 1796644800 and
    both hashes set to the hash of `pack.sbp`. The pack-download seam is
    called zero times.
  - (b2) FIRST-READ, built by lane 1C alone. A phone that imported
    `recipient.sbp` and has never applied a pack reads a document that
    names `pack-prev.sbp`, in a container that carries `pack-prev.sbp`.
    The result is "no change", not "a newer file came". Zero downloads.
  - (c) The container of (b) with `pack` taken out, and with `pack`
    replaced by other bytes: no result, the stored record is unchanged,
    zero downloads.
  - (d) P6, both directions. A mirror document at sequence `S` naming
    pack X verifies and the download fails; the same document is
    accepted again; a note at `S` with X inside is applied. A document
    at `S` naming another pack is refused, also on a phone that has
    never applied a pack.
  - (e) With the record's high-water mark above the vector's sequence,
    `note.txt` gives no result and the record is unchanged.
  - (f) With the mark equal to the vector's sequence and another
    installed hash, a second container at that sequence that names a
    different pack, with that pack inside, gives no result.
  - (g) The vector's container under a route pinned to another
    publisher gives no result. So does the vector's container on a
    phone whose pack id is neither the document's nor in its
    `supersedes`.
  - In (e) to (g) the pack-download seam is called zero times and
    nothing is stored.
  - (h) Life by source: a 384-hour document is accepted from a note and
    a 385-hour one refused; a 96-hour document is accepted from a
    mirror and a 97-hour one refused.
  - (i) Date: a document dated 30 days after the test's clock is
    accepted, one dated 31 days after is refused.
- **1B (Rust, `daal-wizard`), the app.** It reads the same directory by
  `../../../publisher/deploy/freshness/testdata/notes-only-v1/` from the
  crate root.
  - With `document.json` staged as the note document and `pack.sbp` as
    the signed pack, `container()` returns `container-app.json` byte
    for byte. If the member order differs, the app's order is fixed,
    not the vector.
  - For the vector inputs, the bridge builds exactly the argument list
    of `sign-freshness.args.json` (with its own three paths in place of
    the placeholders). This is the check that catches a flag name that
    differs between lanes 1A and 1B before stage 2.
  - Its answer type parses `sign-freshness.ok.json` and
    `sign-freshness.too-big.json`.
  - Its own tests with the recording helper cover B1 to B7 and every
    row of the `filler_reason` table. Two of them pin the counter: the
    first call succeeds, the second fails, the clock is held still, and
    the next event's sequence is `S + 1`; and the same when both calls
    fail.
- **1F (the app's end-to-end test).** A relay with no mirror, the real
  helper, the fake GitHub: the file `n` the fake received must open with
  the relay's update secret to a container whose document has an empty
  `current_signed_url` and whose pack has the hash the document names.
- **1E (rig).** The rig drives the helper and builds the container
  itself. Any member order is accepted (`SlotContainer` reads and writes
  it again); the slot may be any 16 characters. The world must change
  the relay's pack before it expects "applied": a switch to the standby
  or an L3 move, never a rebuild (§6.1). A note that names the pack the
  lab phone already holds must read as no change.

**The bytes, as made (added 2026-12-04, lane 1A).** SHA-256 of each
file in the directory. The three packs are inputs, made once by the 1A
test with `DAAL_MAKE_VECTOR_INPUTS=1` (each carries a TLS key made at
that moment, so they cannot be made again byte for byte); every other
file is made from them and compared byte for byte by
`TestNotesOnlyVector` (`publisher/deploy/cli/notes_only_vector_test.go`).
`note.txt` is made by `gittag.NoteFile`, which runs the writer's own
validation, slot and seal without a call to GitHub. `document.json` is
2048 bytes, `container.json` 9861 bytes (bucket 16 384), `pack.sbp`
5289 bytes.

| file | SHA-256 |
|---|---|
| `container-app.json` | `a62cd35024e304813528c75f8d5c5660a6e483b0f73813a0fa14e165442ce515` |
| `container.json` | `0715fb246030a5d4f4519dbf74ce1de07b7c0711f77574e5392c999f39c8df40` |
| `document.json` | `495d93ba8cf5bbeb93fa8813b33f11545cdc838efb804bae8704b513fbd2cce4` |
| `inputs.json` | `d781d2414336922b60bf419e3f1fb0a3745e5c5d078db7bd0e8f7c36e10bd79a` |
| `note.txt` | `2dbe229bf751aa2c9b6cabc389d4dad4575b035b41237abfd209add69ef084e0` |
| `pack-prev.sbp` | `71cc70db69a0f26ef1bcb6710bcd9034c79c4117bff53e91c0ec03a568acb78a` |
| `pack.sbp` | `1dcd47b70a83f3550bf868e795d4a4d5bb39fc6ffefcfa10dbeba7c979cc60e8` |
| `recipient.sbp` | `ae40632e7dcc1abfbf1c0ab0e0dfbdbbbb3637250a5eb4ad5e36109b6b671234` |
| `sign-freshness.args.json` | `e1879afe77c6a2e055bea3dc56a1468288bca7dfed58a1681f782f66b5a6d7f9` |
| `sign-freshness.ok.json` | `aad6b9abc655402cd3fe3edbe2ae4ee1e22df9404d15db5447f6fed99c30aae0` |
| `sign-freshness.too-big.json` | `70359f712a476d8386f1b08bc4769a39a6d9b16190993c383c2ec4847c15adef` |

The largest real pack the 1A test binds (all seven families with their
material, a standby, the Cloudflare way in, a Google mirror and a
revocation list) was 12 897 bytes on 2026-12-04 (it moves by a few
bytes from run to run, with the keys it makes), against the limit of
44 961 (`TestLargestRealPackFitsInANote`).

The readers' tests (1B, 1C) fail when the directory is missing. A lane
that works before lane 1A has landed sets
`DAAL_ALLOW_MISSING_SHARED_VECTOR=1` in its own runs, and the tests then
skip with a clear message. The verify step never sets it. So the one
test that guards three lanes against drift cannot pass by skipping.

2026-12-05, wave 1: the escape is gone. No test reads
`DAAL_ALLOW_MISSING_SHARED_VECTOR` any more: the Go reader
(core/refresh/notes_only_vector_test.go) fails with t.Fatalf and the Rust
reader (addon_notes_doc_tests.rs `vector()`) asserts the directory exists.
A missing vector directory is always a failure.

### 6.9 Who builds what

| lane | from this section |
|---|---|
| 1A helper | `sign-freshness` (§6.6); notes-only in `Build` and `VerifyDocument` (§6.1); the 384-hour rule, and 96 hours for `publish-freshness` (§6.3); `publish-freshness` without an address for the Google channel, its `pack_too_big` line, and no quiet fallback for a notes-only document (§6.6); the `--expiry-days` default of 180 (§6.2); floor tests (§6.7); the shared vector (§6.8); the matching lines in `specs/relaypack-v1.md`, which still says the address is required |
| 1B app | B1 to B7, with `filler_reason`, `sign_code`, `people_behind` and the three new report members (§6.1); the sequence recorded before the first call (§6.1); `expiry_days: 180` (§6.2); `--ttl-hours 360` for the note document (§6.3); `mirror_args` and the Google-only publish (§6.7); its vector tests (§6.8) |
| 1C engine | P1 to P5, and P6 after the lead's yes (§6.1); the stored-route answer and tests (§6.2); the life check by source and the 30-day date check (§6.3); the lone Google mirror test (§6.7); the regenerated files, the `DAAL_DEPLOY_BIN` override and its vector tests (§6.8). No ABI change |
| 1D screen | reads `carried_document`, `filler_reason` (one sentence for each of its eight values) and `people_behind` (§6.1); one sentence each for the two new `blocked_reason` values `pack_too_big` and `sign_failed` (B6) |
| 1E rig, 1F end-to-end | §6.6 (no base address flag), §6.8, and "what a note cannot carry" (§6.1) |
| 2F pilot papers | the rule that a publisher keeps every mirror name for 180 days (§6.2), in the threat model and the publisher help |
| 3B pack | `defaultExpiry` to 180 (§6.2) |
| 4A helper | `--ahead` and `--now-unix` on the note verbs (§6.4, §6.6) |
| 4B app | A1, A2 and the write order (§6.4); the note pass at app start; signing again after 24 hours as a full event (§6.1 B4, §6.3) |
| 4C engine | R1, R2 (§6.4); `clock_mismatch` with C1 to C3 and their two limits; the date check of §6.3 then says `clock_mismatch` (§6.5) |

### 6.10 Open questions for the lead

Questions 1 to 16 could not be settled from the code alone. Questions
17 to 23 come from the critics' review: each is a point where I changed
a critic's fix or did not take it, with the reason. Each has a
recommended answer.

1. **May the phone accept a second document at the high-water sequence
   when it names the pack that sequence was first seen with (P6)?**
   Today a failed pack download after the mark was saved locks out that
   document and every document with the same sequence, the note with the
   pack inside included. P6 accepts only a (sequence, pack) pair the
   phone has already verified once, and it closes a pass that is open
   today on a phone's first read. It touches the rollback check, so it
   needs a yes under the rule "do not weaken any check". *Recommended:
   yes, in lane 1C, with the wording of P6 and test (d). It makes the
   check tighter, not looser.* If no: keep one sequence per event
   anyway and accept that a phone in that state waits for the next
   event.
2. **A base address flag for the GitHub verb.** *Recommended: none
   (§6.6).* If lane 1F finds the test world cannot answer for
   `api.github.com`, the fallback is `note-gittag … --api-base URL` that
   accepts only a loopback host (`127.0.0.0/8`, `::1`, `localhost`), so
   it can never carry a token off the machine.
3. **Signing the pack again when it is old, and a warning before it
   runs out.** A file handed out on day 170 of a pack lives 10 days, and
   a relay left alone for 180 days ends with a pack that no note can
   deliver. Wave 1 makes the app honest about the end state
   (`pack_expired`, B3). *Recommended: in wave 4 (lane 4B), sign the
   pack again as a normal event when it is more than 30 days old, at two
   moments: before a file is made for a person, and in the note pass.
   That is at most one new pack a month.* Lane 4B first checks what a
   re-sign does to files already handed out; I did not trace that. The
   field critic also asked that the app return the days a pack has left
   when a file is made, so the screen can warn under 30 days. *Not taken
   for wave 1:* no pack signed by the new build can be under 30 days
   before wave 4 lands, and it would add a member to a hub-file command
   and a sentence to a screen for a case the re-sign removes. If the
   re-sign is not built in wave 4, the warning must be.
4. **Sub-keys and the 180 days.** A sub-key certificate lasts 90 days by
   default, and a pack signed with it dies with it. *Recommended: leave
   it. Family relays sign with the root key unless the publisher turned a
   sub-key on by hand. Note it in the publisher's help text later.*
5. **Where the shared vector lives.** *Recommended: the path in §6.8,
   inside lane 1A's own folder.* `specs/test-vectors/` is the usual home
   for bytes shared by Go and Rust, but no wave 1 lane owns it. The lead
   may move the directory there at the gate; the two reader tests then
   change one path each.
6. **Is writing ahead the best way to cover an absent publisher?** A
   smaller change gives the same reach: no ahead note, and the reader
   also tries `e − 2`. It needs no second write, no write order and no
   R1. It costs a third DNS walk before the oldest name is asked, and the
   DNS sweep must then keep `e − 2`. *Recommended: keep decision 29 as
   decided. Treat this as the fallback if R1 does not fit the walk's
   connection budget.*
7. **Does the second tag read (R1) fit the ladder's budget of 8
   connections?** The GitHub reader counts 2 today. *Recommended: lane 4C
   counts the second read as one more request on the same host and
   reports the number.*
8. **The gate sentence "a lab phone 8 days off gets the date sentence".**
   A phone 8 days ahead reads and applies the update in wave 4 (§6.5);
   nothing is wrong, so no sentence is owed. A phone with a wrong clock
   and a relay with no news also owes none. *Recommended: the rig first
   publishes a changed pack or a new standby key. It then checks
   `clock_mismatch` for 8 days behind and 20 days ahead, and for 8 days
   ahead only with a note document older than 7 days. For 8 days ahead
   with a fresh document it checks that the update is applied.*
9. **C2 (trying other weeks only to explain a failure).** It is local
   work on notes already read, and nothing it opens is used. Without it a
   phone 8 days behind on a relay with no mirror can only say
   `nothing_new`. *Recommended: yes, with the two limits of §6.5 and the
   scope "newest tag, and the second newest when R1 read it".*
10. **A document dated in the future (C3, and the 30-day check of
    §6.3).** The first draft accepted any such document. The trust
    critic showed the hole: the life check compares two dates that both
    come from the publisher's clock, so a publisher phone a year ahead
    signs a document that lives a year as others see it. *Recommended:
    accept up to 30 days ahead as today, and refuse beyond that, in lane
    1C.* A phone a few days behind still works through mirrors. A phone
    more than 30 days behind already fails most TLS checks. It is a new
    refusal on the phone, so it needs a yes.
11. **Daily uploads to mirrors.** By §6.1 the daily re-sign of wave 4 is
    a full event, so the mirror document is uploaded again each day the
    app is opened. *Recommended: yes.* It also ends today's state where
    a mirror document dies after 72 hours with nobody signing again.
12. **FIRST-READ.** The plan suggests seeding the phone's record with
    the hash of the imported file. A person's file is not the pack
    byte for byte (the credentials are written in), so its hash is never
    the one a document names. *Recommended: the second option only.
    Apply the pack, and report "no change" when what it brings equals
    what the phone holds (test (b2) of §6.8). Whatever lane 1C chooses,
    the record's `current_bundle_sha256` is still written only from the
    SHA-256 of pack bytes that passed `applyBundle`
    (`relaypack_refresh.go:885`). Nothing new feeds P2(a) or the
    equal-sequence rule: a value taken from the imported file, or from
    any member outside the signed manifest, could be chosen by whoever
    crafted the file.* I did not trace `applyBundle` far enough to say
    how "equals what the phone holds" is best computed.
13. **Old-generation tags after a removal.** They stay on GitHub and the
    removed person can still open them. They hold only what that person
    could read before the removal. *Recommended: accept; delete nothing.*
14. **Exact bytes of the vector.** I could not pin the hashes of
    `document.json` and `note.txt` here: that needs the helper built and
    run, a heavy job that wave 0 does not run. *Recommended: lane 1A
    adds the SHA-256 of each vector file to §6.8 when it lands.*
15. **Phones do not follow a rebuild through a note.** The credentials
    are new on the new server (§6.1, "What a note cannot carry"). The
    plan's wave 3 gate line "phones follow a rebuild through the ladder"
    and item M-NO-UPGRADE as written for lane 3E cannot pass as the code
    stands. *Recommended: change that gate line to "phones follow a
    switch to the standby and an address move on the same server", and
    keep the sentence the app shows after a rebuild today.* A later
    design could seal each person's new file under a per-person
    audience, which §2 already allows. That is not small, and it is not
    in this plan.
16. **The publisher's own clock.** A publisher phone 8 days ahead writes
    notes under `e + 1` and `e + 2` and signs documents dated in the
    future. Every phone with a correct clock then opens nothing at its
    own weeks and is told to check its own date. The 30-day check of
    question 10 bounds the worst case only. *Recommended for wave 4,
    lane 4A: `note-gittag publish` compares its clock with the `Date`
    header of the GitHub answer it already receives (no new request) and
    refuses with code `clock_skew` when they differ by more than 24
    hours. The app shows it in `last_error`.*
17. **The order of the two helper calls, and whether one waits for the
    other.** The three critics gave three answers. Trust: upload first,
    and sign no note document when the upload call signed nothing.
    Buildable: upload first, note document always. Field: note document
    first, and no upload when signing failed. *Taken: note document
    first, and each call runs whatever the other answered (§6.1).* The
    reasons: with the sequence recorded before the first call, the order
    no longer matters for safety; the local call cannot be cut short by
    a slow network or a closed app; and a blocked relay with a dead
    mirror token is the case the note exists for, so the note must not
    wait on the upload. I did not take "no upload when signing failed":
    a working mirror is still worth having. The cost is the one named in
    §6.1: a phone that read the note reports the stale mirror as
    `freshness_rejected` until an upload goes through.
18. **Should the mirror set inside a file live 180 days or stay at 30?**
    The trust critic named the cost of 180 (§6.2) and offered 30 for the
    mirror set alone. *Recommended: 180, with the publisher rule of
    §6.2.* The binder sets the three dates from one value
    (`binder.go:438-445`), no wave 1 lane owns that file, and at 30 days
    a file imported in week 5 would come with no mirror at all, which is
    the fault FILE-LIFE is there to end. Family relays have no ordinary
    mirror, so for them the cost is nil.
19. **A phone takes at most 96 hours from a mirror or the Google
    channel.** Decision 28 says "the phone refuses anything longer than
    16 days". Two critics showed that the 72 hours on mirrors were then
    only the publisher's habit. *Taken: the limit follows the source
    (§6.3).* It is stricter than the decision, so it needs a yes. If no:
    the row for 72 hours must say that the real bound against someone
    who holds a person's file is 15 days.
20. **Who starts the event when a switch has no usable note document.**
    The buildable critic asked that `write_gittag` run the signing first.
    *Taken in another form (B4): `tick` and `gittag_on` start a full
    event, and `write_gittag` never does.* The event itself calls the
    note write at its end, so a write that started an event would call
    itself. B4 also signs again when the note document has expired and
    the publisher opens the app. That is a small piece of wave 4's
    LAD-5, pulled forward because it is the same check. The lead may cut
    it back to "no document" only.
21. **A failed signing keeps the older note document.** The buildable
    critic asked that a failed signing remove
    `freshness-note.<op>.json`. *Not taken.* When the older document
    still names the current pack and has not expired, it is still true,
    and removing it would turn a real note into filler over a passing
    error. `sign_code` records the failure, and `container()` uses it
    only when no usable document is left (B3).
22. **The vector's second pack.** The buildable critic asked for the
    same operator record signed a day earlier, so that only the dates
    differ. *Changed: the second pack is an L3 address move, with
    `supersedes` (§6.8).* With only the dates changed, "applied" and
    FIRST-READ's "no change" could both be right answers for test (b),
    depending on how lane 1C compares. With a moved address there is one
    right answer, and the vector also pins `--supersedes` and the
    record's move to a new pack id.
23. **Work this revision adds outside the three wave 1 builders.** Lane
    1D: `people_behind`, eight `filler_reason` sentences and two
    `blocked_reason` sentences. Lane 2F: the mirror-name rule in the
    threat model. Lane 3B: `defaultExpiry`. The wave 3 gate line of
    question 15. *Recommended: the lead adds these to the plan when
    approving this note.*

### 6.11 The lead's answers (2026-12-04)

Every question of §6.10 is answered as recommended. In short:

| question | answer |
|---|---|
| 1 (P6) | Yes. Lane 1C builds P6 with test (d). It accepts only a (sequence, pack) pair the phone has already verified, and it closes the first-read pass, so no check is weakened. |
| 2 | No base address flag. The loopback-only `--api-base` is the fallback, and only if lane 1F shows the test world cannot answer for `api.github.com`. |
| 3 | Wave 4, lane 4B: sign the pack again when it is over 30 days old. Wave 1 builds `pack_expired` only. If 4B does not build the re-sign, it builds the "days left" warning. |
| 4 | Leave it. |
| 5 | The path of §6.8. |
| 6, 7 | Keep decision 29. Lane 4C reports the connection count. |
| 8, 9 | As recommended. |
| 10 | Yes: lane 1C refuses a document dated more than 30 days ahead. |
| 11 | Yes. |
| 12 | The second option only, as written. |
| 13 | Accept; delete nothing. |
| 14 | Lane 1A adds the hashes to §6.8. |
| 15 | The wave 3 gate line becomes "phones follow a switch to the standby and an address move on the same server". A rebuild still needs a new file for every person. Keeping people's credentials across a rebuild is a possible later item, not in this plan. |
| 16 | Wave 4, lane 4A. |
| 17 | Note document first; each call runs whatever the other answered. The cost named in §6.1 is accepted. |
| 18 | 180 days, with the publisher rule of §6.2. |
| 19 | Yes: 96 hours from a mirror or the Google channel, 384 from a full note. |
| 20 | Yes, including the expired case. |
| 21, 22 | Keep. |
| 23 | Added to the plan: lane 1D (`people_behind`, the `filler_reason` and `blocked_reason` sentences), lane 2F (mirror-name rule), lane 3B (`defaultExpiry`). |

One fact checked while answering: a verified document whose `mirrors` is
`[]` does not replace the phone's stored mirror set (`adoptDocument`,
`relaypack_refresh.go:1188`). Lane 1C keeps that and pins it with a test.

## 7. The walk, the strikes and the drill (as built, 2026-12-05)

This section describes the phone side as the code is on 2026-12-05
(`core/refresh/ladder.go`, `core/refresh/drill.go`,
`core/refresh/carrier*.go`). Where they differ, the code is right.

### 7.1 When the ladder runs

Only from the two walks nobody scheduled: the engine's failure walk
after a route dies, and the person's "Check for a new address". Never
from the scheduled poll, never through a tunnel. The ladder runs only
after the ordinary walk (the mirrors in random order, then the Apps
Script door through the Google front) found no verified document, and
only while no route is up: its dialer refuses every dial once one comes
up, and the ladder asks before each host and stops (with no strike) when
one is.

A pack whose routes hold no update secret or no carriers member (a file
made before a note switch was ready) gets no ladder walk at all.

### 7.2 Order and limits of one walk

Rung order 1 (git tag) → 2 (Google front doors) → 4 (other readers of
the same write) → 3 (DNS). Rung 0 is the engine's connect ladder, rung 5
the ordinary walk before it; rung 6 is not built.

Per walk, per pack: at most 8 TCP connections and 6 DNS questions (a
carrier whose declared cost does not fit what is left is skipped),
120 seconds, one carrier per class, one reader of rung 4 (chosen from
the update secret, a device salt and the UTC day), at most two
connections to Google's front counting the Apps Script door, a gap of 2
to 10 seconds between hosts. It stops at the first note that verifies as
newer. A micro-only carrier is not asked when every sealed route already
holds its key.

### 7.3 Strikes

A class that failed on the network twice (`ladderStrikes`) is skipped
there for 6 hours (`ladderStrikeHold`). An answer clears its strikes.
The record is per device, not per pack: a class blocked on a network is
blocked for every pack. The person's button asks a struck class anyway.

### 7.4 The drill ("Test the backup update routes")

A walk the person starts for one pack. It skips the ordinary mirrors and
runs only the ladder, with three differences: it asks every class it
may instead of stopping at the first note; it ignores the strike hold
(a failure still counts as a strike, an answer still clears one) and
asks a micro-only carrier even when every route holds the key; and it
runs at most once every 10 minutes per pack (`DrillFloor`). A note it
finds that verifies as newer is applied exactly as on any walk; when
several classes bring one, the highest sequence wins. It never runs while
a route is up.

Per class it returns one word (reached, verified, nothing_new, failed,
skipped) and, for skipped, a reason (not_in_file, no_resolver, budget,
route_up, not_held). The screen turns these into "Works", "Answered,
nothing new", "Did not answer" and "Not available here".

### 7.5 What is trusted, what is recorded

Nothing is trusted because of where it came from. A micro note is used
only if the route's signed sealed standby matches it, and then only
offered to the engine's standby-key store, which checks it against every
held route. A full note goes through the same checks as a mirror's
document (signature chain, pinned publisher, pack id, sequence high-water
mark, expiry).

Recorded: per class one coarse word, in the walk's result and as an
audit row `update_ladder` `<class>:<word>`. Never a host, a repository,
a zone, a note name or an address.

### 7.6 The Go proxies never forget a version

`proxy.golang.org`, `goproxy.cn` and `goproxy.io` keep every version of
a module they ever saw; the 40-tag prune of §4.7 removes tags from
GitHub, not from them. A reader takes at most 64 KiB of a version list
(`noteIndexMax`, `core/refresh/carrier_gittag.go`). A list past that is
read as "nothing new", with no strike (`carrier_goproxy.go`). So once a
relay's repository has more versions than fit in 64 KiB (roughly 1,900
tags of the form of §4.3, about 34 bytes a line), the Go-proxy readers of that
repository stop finding new notes for good, and only a new repository
brings them back. The GitHub reader and jsDelivr are not affected.

