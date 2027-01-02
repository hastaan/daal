# Field Test v1 — test mode, report bundles and the report inbox

## Status

Contract written 2026-12-13 (wave 13, Contract phase) from the report
audit of 2026-12-13 (design plus two adversarial reviews; every blocker and
major finding is answered here, see §0). **This file is the contract
between the build lanes (§13).** A lane that must deviate changes this
file in the same edit and says so in its result.

Owner decisions this contract implements (2026-12-13):

- Build recording AND automatic delivery in one wave.
- Test phones only. On a test phone the report may carry the tester's own
  network details: public IP, ASN/colo, SIM operator, DNS answers, exact
  timings.
- Delivery: an Apps Script "report inbox" (`Drop.gs`) on a NEW, SEPARATE
  Google account. Setup refuses an inbox whose deployment is any
  update-channel mirror.
- The network test probes a SEPARATE small test relay, never the relay the
  testers connect through daily.
- Hard limit, test mode included: no relay private keys, owner account
  tokens, custody secrets, recovery words, standby keys, drop write keys or
  drop tokens in any report. Relay addresses, ports and cover names appear
  only as a relay index, a route id (§3.4) or a pack ref. An owner decision
  may change that later; not now.
- The release report is designed later. Test mode must be easy to remove:
  a Go build tag (§9) AND a per-tester switch (§1).

Family phones are old Samsung A-series, Android 11–13, low RAM: every
bound below is sized for them.

## 0. Review findings and where they are answered

| finding (audit [5]/[6]) | answer |
|---|---|
| [5] blocker: switch in the shared signed pack reaches every holder | §1: per-tester member in the ENCRYPTED per-recipient half, plus a signed gate listing slot refs; field-test build required |
| [5] major: drop token public in family_specific_config | §1: tok and drop URL only in the encrypted member, read from secrets_kv; the signed gate carries hashes only |
| [5] major: nothing stops a field-test build becoming the release | §9: `nofieldtest` is the default tag; explicit opt-in; sentinel string; build-apk and release-check refuse |
| [5] major / [6] blocker: uploader ignores TunnelRequired; no driver while not connected | §5: engine-owned timer; exact dialer rule in terms of `RouteActive`, `TunnelRequired`, recovery window |
| [5] major: scanner-like C stage at the daily relay | §2: test relay must be separate (new refusal); C keeps today's limit unless separate; hello count recorded |
| [5] major / [6] major: relay address leak through autoObs/Observation; IP allowance too broad | §3: allowlisted structs only; Scrub on free text; named IP fields only; deny set of held addresses; viewer dot-free rule |
| [6] major: h2mini has no send-side flow control; G-2 unproven | §6: real send-side accounting AND parts under the initial window; G-2 is an owner/lead gate |
| [6] major: `_field_test` cannot reach the engine without an importer change | §1.3: `_field_test` added to `EngineFamilyConfigKeys` (hashes and public values only); importer compat tests in L1 |
| [5] minor: forged reports, shared quota | §1, §7: per-tester slots and tokens, per-slot quota, revocable one by one; reports labelled unauthenticated |
| [5] minor: separate Google account only "recommended" | §7.6: setup refuses an inbox equal to an update-channel deployment; sweep never on anonymous requests |
| [5] minor: `DAAL-R1` names the app | §8: neutral base32 armor, masked payload, no magic word |
| [5] minor: honest UI | §10: always-visible marker with end date; button says who can read it |
| [6] minor: rings in plaintext SQLite | §3.6: secrets_kv only, no migration |
| [6] minor: logTap is test-only; record() is not the only hook | §3.7, §13 L2: a production log sink; the no-candidate verdict path hooked explicitly |
| [6] minor: no control probe in automatic reports | §5.5: every upload attempt is a recorded control signal; stated as the ONLY control in automatic reports |
| [6] minor: viewer should mark passes after a network test | §3.3 `after_net_test` |
| [6] minor: "too old" claim wrong | §3.8: an old Publisher answers "not ours"; both APKs come from the same wave |
| [6] minor: wrong Kotlin paths, ABI ledger file | §13 L5 paths under `org/daal/desktop/vpn/`, `DaalCoreBridge.kt`; ledger in `specs/engine-abi-v1.md` (§11) |

### 0.1 Contract check (2026-12-13, same day)

An adversarial pass over this file against the reviews, the owner
decisions and the code changed these points (lanes: read them first):

- §5.2 recovery slot: only after the ENGINE's own walk that applied
  nothing, outside `Core.mu`, on a cancel-only context, ≤ 30 s; it never
  delays the re-check of a newly applied pack. Every uploader dialer
  re-checks its guard on every dial (as `routeDownDialer` does).
  Lifeline-strict: no automatic upload at all.
- §1.4 re-enabling a tester gives a NEW slot (a revoked slot stays
  revoked on the phone and at the inbox). Every re-sign of a relay with
  an active tester carries the gate (one place in the wizard). The Test
  relay and a relay with testers are mutually exclusive (wizard AND
  binder).
- §1.3 `slots` is always exactly 16 (real refs plus decoys), so one
  public skeleton alone does not say how many testers there are. (Repair
  1, SEC-1: the decoys are stable across re-signs, §1.3; random ones made
  anew on every signature gave the real refs away to anyone comparing
  two packs. Repair 2, RS-3: packs compared across a tester turnover
  still show the count, §1.3; accepted for the field test.)
- §3.5 builder recovery covers every string field (markers `=held`,
  `=withheld` are schema-valid), so one odd operator name cannot stop
  every report; Validate errors never quote the value.
- §3.6 per-ring byte caps; the pass record is handed off, never written
  on the connect path. §3.10 (new): isolation rules.
- §2.4: the "one result per network kind" change is withdrawn (it would
  have changed what the NetTestPage shows); per-step lines never reach
  `emitLog`/logcat.
- §11: `engine_fieldtest_report` never truncates; wizard commands carry
  the `wizard_` prefix and camelCase JS args; `process` dropped from
  `process_start` (the app is one process).
- §7.5 new `reports-pull --selftest` verb (the FT-G3 write/read check).
- Lane paths: L2 gains `core/refresh/relaypack_refresh.go`; L8 gains
  `TestRelaySheet.tsx`/`testRelay.test.tsx`; L9 gains the lab client,
  `tools/build-engine-ios.sh`, `tools/check-engine-so-manifest.sh`.

---

## 1. The per-tester switch

### 1.1 The rule

Test mode is ON on a phone exactly when ALL of these hold (evaluated by
the engine, §1.5):

1. The engine was built WITHOUT the `nofieldtest` tag (§9).
2. A held route R is in trust state `trusted` or `tofu`.
3. secrets_kv holds a valid **tester member** M for R
   (`fieldtest-member:<route id>`, §1.2).
4. R's row carries a valid signed **gate** G in its engine config
   (`_field_test`, §1.3).
5. M matches G: `M.report_to == G.report_to`,
   `FieldTestDropRef(M.drop) == G.drop_ref`,
   `FieldTestSlotRef(M.slot) ∈ G.slots`.
6. Dates (UTC calendar days): `today ≤ min(M.until, G.until)`;
   `G.until ≤ date(signed_at(R)) + 60 days` (signed_at is
   `RouteEndpointSignedAtKey`); `min(M.until, G.until) ≤ today + 60 days`
   (a phone whose clock was set back does not get a longer window).
7. The slot is not in the phone's local revoked list
   (`fieldtest-revoked`, §5.4).

If several routes qualify, the active member is the one with the latest
`min(M.until, G.until)`, ties broken by smallest route id. One member is
active at a time.

Nothing a tester can set on the phone turns it on. A family phone never
runs a field-test build (§9), never holds a member (§1.2: only a file made
for a person marked as tester carries one), and a planted member is inert
without a signed gate naming its slot ref.

### 1.2 The tester member (encrypted, per recipient)

Archive member `fieldtest/member.json` of the inner `.sbp`, beside
`update/secret.json` and `update/carriers.json`
(`bundle.FieldTestMemberPath`). It is written only into a PERSON's file
(`.sbpx`, sealed to that person), never into the Everyone file
(`users-pack-sbp` refuses it, exit 2) and never into `manifest.json`.

```json
{"v":1,"until":"2027-02-10","report_to":"daal1…","drop":"https://script.google.com/macros/s/<id>/exec","slot":"<11 b64url>","tok":"<22 b64url>"}
```

| member | rule |
|---|---|
| `v` | 1 |
| `until` | `YYYY-MM-DD`, at most 60 days after the day the file was made |
| `report_to` | a `daal1…` address in canonical (lowercase, bare) form (`fieldreport.DecodeAddress`): the publisher's FIELD-TEST report key (§2.3) |
| `drop` | exactly `https://script.google.com/macros/s/<id>/exec`, `<id>` = `[A-Za-z0-9_-]{20,120}`, no query, no fragment, no port, no userinfo (`bundle.FieldTestDropURLOK`) |
| `slot` | 11 base64url characters (8 random bytes, canonical encoding) (`bundle.FieldTestSlotOK`); never the reserved self-test slot `AAAAAAAAAAA` (`bundle.FieldTestReservedSlot`: a member naming it is malformed) |
| `tok` | `b64url_nopad(HMAC-SHA256(drop_key, "daal-drop-v1\n" + slot)[0:16])`, 22 characters (`bundle.FieldTestDropToken`) |

The member set is exact; the member is at most 2 KiB; a malformed member
is ABSENT, never a refusal (as `update_secret.go`). Every reader that does
not know it skips it, so old builds import the file unchanged.

It is NOT signed. What a planted member can do: nothing without a gate
(rule 5) — the slot ref must be in the publisher-signed list, and
report_to and the drop ref must equal the signed ones, so a planter can
neither redirect reports to their own key or inbox nor enable a phone
the publisher did not list.

**On the device.** The importer hands the canonicalised member to the
store on every route with a signed endpoint
(`importer.RouteInput.FieldTestMember`, like `UpdateCarriers`).
`core/trust` keeps it with `PutSecret(bundle.FieldTestMemberStoreKey(route
id))`. A valid member replaces what is held when the held one is absent,
fails §1.1 rule 5 against the gate on the row being saved
(`bundle.FieldTestGateFromEngineConfig(ri.EngineConfig)`), or has an
`until` ≤ the new one's (so re-importing an OLD tester file cannot swap a
current member for a revoked slot). nil (a refresh: `ApplyRefresh` passes
empty `fileMembers{}` even when the fetched archive carries a
`fieldtest/member.json`; an older file) leaves it. No commitment on the
route: the member is deleted with the endpoint secrets. L1 adds
`"fieldtest-member:"` to `routestore.PerRouteSecretKeys` (delete.go;
`TestPerRouteSecretKeys_CoverEveryWriter` finds the writer and fails
otherwise). It is NEVER copied to the route row, and no share, delegate
or export path copies any `fieldtest-*` key (today none copies
per-route secrets: `core/abi/share.go` sends rows and profiles only).

### 1.3 The signed gate `_field_test`

A member of each route's signed `family_specific_config`, written by
`bind-and-sign --field-test-gate-file <0600 json>` (§7.7):

```json
"_field_test": {"v":1,"until":"2027-02-10","report_to":"daal1…","drop_ref":"<32 hex>","slots":["<32 hex>", …]}
```

| member | rule |
|---|---|
| `until` | `YYYY-MM-DD`, ≤ the manifest's `created_at` date + 60 days (binder refuses beyond; engine rule 6) |
| `report_to` | `daal1…` address, the field-test report key |
| `drop_ref` | `hex(SHA-256("daal-fieldtest-drop\n" + drop_url))[0:32]` |
| `slots` | EXACTLY 16 distinct 32-hex entries, sorted: the `hex(SHA-256("daal-fieldtest-slot\n" + slot))[0:32]` of every active tester on the relay (1–16), the rest the relay's stable 32-hex decoys (Repair 1, SEC-1, below) made by the binder input's writer (the wizard) |

It holds no address, no key, no secret: a public report address and
hashes. So it may sit on the unencrypted route row: L1 adds
`FieldTestGateKey = "_field_test"` to `bundle.EngineFamilyConfigKeys`
and amends that list's comment. The importer copies it like `_report_to`.
The frozen old rules (`bundle/go/importer/internal/oldrules`) are NOT
changed; L1's compat test proves an old build imports a gated pack
unchanged and a new build exposes the gate.

The gate and `--report-to` are on DIFFERENT relays: the gate is on the
testers' DAILY relay, `_report_to` on the separate TEST relay (§2). The
binder refuses (exit 2) a gate whose `until` is past the 60-day bound,
whose `slots` is not exactly 16 distinct 32-hex entries (or lists the
reserved self-test slot's ref, L7), or whose
`report_to` does not decode — and refuses `--field-test-gate-file`
together with `--report-to` on one bind (one relay cannot be both).

What the public skeleton reveals: that the daily relay (which family
phones may also use) has field testers, and the field-test report
address. Not how many (16 entries always; Repair 1, SEC-1: the decoys
are the same on every signature — decoy i is
`hex(HMAC-SHA256(drop key, "daal-ft-decoy\n" + operator id + "\n" + i))[0:32]`,
the first 16 − n of them fill the gate — so an unchanged tester set
signs a byte-identical gate and two packs compared do not single out the
real refs; adding or removing a tester swaps one decoy). Repair 2, RS-3:
that hides the count from ONE pack, and from packs of an unchanged set,
but not across a turnover. A real ref never comes back (every re-enable
is a new slot, the window is 60 days), while a decoy that left when a
tester was added comes back when one is removed; so whoever keeps the
packs from before and after testers change can tell real refs from
decoys and count them. No address, key or token is shown either way.
Accepted for the field test (unlinking every signature with a per-gate
salt is the later fix: it changes `bundle.FieldTestSlotRef` on both
sides); a Publisher that wants nothing on the family's relay gives
testers their own daily relay.

### 1.4 Turning a tester on and off (Publisher)

- ON (person row switch, §10.3): the wizard makes the field-test report
  key if absent (§2.3), needs a connected inbox (§7), makes a random slot,
  sets `until = today + 60 days`, re-signs the person's relay with the
  gate (slots of every active tester on that relay; gate `until` = the
  latest member `until`), and marks the person as needing a new file. The
  next file made for the person carries the member.
- OFF: re-signs without the slot (the freshness channel brings the pack
  to every holder: rule 5 fails, test mode ends on the next evaluation)
  and sends the authenticated `revoke` op to the inbox (§7.3; best effort,
  a failure is shown and can be retried). One tester is revoked without
  touching the others. When the person's file on the Publisher still
  carries a slot of theirs that is not past its `until` (it was made
  while they were on), the person is marked as needing a new file: that
  file holds the member and a pack whose gate lists the slot, so
  importing it again keeps test mode on, or brings it back after the
  refresh, until the inbox's `revoked` reaches the phone (rule 7). A new
  file, made from the pack signed without the slot and with no member,
  ends test mode at its import (finding j, field-test walk 2026-12-13).
- Expiry: at `until` the phone turns test mode off by itself (rule 6).
  The Publisher shows the tester as ended.
- Turning a tester on AGAIN (after OFF or expiry) always makes a NEW
  slot, a new `until`, a re-sign and a new file. A slot is never reused:
  the phone keeps `fieldtest-revoked` and the inbox keeps `revoked`, so a
  revoked slot could never work again. (`unrevoke` exists only to undo a
  mistaken revoke of a slot that is still active.) The custody list
  `daal.fieldtest.testers` therefore holds one entry per slot; the
  viewer maps any of a person's slots, old or new, to their name.
- EVERY re-sign of a relay that has an active tester carries the gate,
  whatever caused it (hello name, mirrors, rotation, the tester switch):
  the wizard builds `BindAndSignArgs` in one place
  (`commands.rs`, beside `report_key::report_to_for_signing`), and L8
  adds `field_test_gate_path: Option<&Path>` there, filled by
  `fieldtest_testers::gate_for_signing(ctx, operator_id)` (a 0600 temp
  file, removed after the call). A re-sign that forgot it would turn
  every tester off silently.
- Separation (owner decision: the network test probes a separate
  relay). The wizard refuses `set_test_relay(on)` with
  `E_TEST_RELAY_HAS_TESTERS` on a relay with any active tester (no
  `confirm_in_use` override), and refuses the tester switch with
  `E_TESTER_ON_TEST_RELAY` on a relay that is the Test relay (the switch
  is not shown there). The binder refuses both flags on one bind
  (§1.3); the engine refuses such a Test relay in test mode (§2.2).

### 1.5 Evaluation and the OFF transition (engine)

The predicate is evaluated: at engine init; after every import, trust
prompt resolution and verified refresh apply; before every recording
flush; before every upload attempt; on every lifecycle event; and every 5
minutes by the uploader's timer (§5.1).

ON → OFF, in the same evaluation, in this order: stop the uploader (cancel
an attempt in flight), stop recording, then `DeleteSecret` every key with
prefix `fieldtest-` (rings, state, outbox), and the member when the reason
is not "route not trusted right now" (a pending trust prompt keeps the
member). `fieldtest-revoked` is kept. **A report already queued is never
uploaded after test mode ends.**

(Repair 1, EV-6: a store READ error during an evaluation is not a
verdict. The session stops keeping everything — nothing recorded or
uploaded meanwhile, nothing wiped, the member kept — and §1.1 is
evaluated again 2 minutes later. A member value that cannot be read is
such an error, not an absent member. Only a definite OFF wipes. EV-9: a
session that starts over kept state records `test_mode {"on": true,
"why": "resume"}`, not `"on"`.)

(Repair 2, RS-2/RR-1/RR-4: every read of the evaluation and of a
session's start tells "absent" (`sql.ErrNoRows`) from a read that
failed. A failed read of a route's signed-at date, of
`fieldtest-revoked`, of a ring or segment, of the segment list or of
`fieldtest-state` is the store error above — paused, nothing wiped,
nothing overwritten, evaluated again 2 minutes later — never "no date"
(a definite OFF), "nothing revoked" (a revoked slot ON), "nothing kept"
(a session that renumbers passes from 1 and deletes the segment it
could not read). Adding to the revoked list returns the read error
rather than writing a list that would un-revoke older slots.)

On a `nofieldtest` engine, init deletes every `fieldtest-ring:`,
`fieldtest-out:` and `fieldtest-state` key it finds (a tester who moves
to the release APK leaves no rings). Members stay (encrypted, never read).

---

## 2. Relationship to the existing network test

### 2.1 Two relays, two switches

| | the testers' DAILY relay | the separate TEST relay |
|---|---|---|
| signed switch | `_field_test` gate (§1.3) | `_report_to` (unchanged, specs/field-probe-v2.md) |
| per-person part | tester member in the person's file | none (any holder may run the test) |
| what it enables | recording, bundles, upload (§3–§5) | the network test's Stage C target and the sealed share file |
| report key | `daal.fieldtest.report.key` (one per publisher) | `daal.report.<id>.key` (per relay, unchanged) |

The network test keeps targeting the separate test relay (the held route
with a valid `_report_to`). Recording and upload follow the tester member
on the daily relay. A tester holds both files.

### 2.2 New refusal in test mode

While test mode is ON, `engine_field_probe_start` also refuses
`test_relay_shared` when the Test relay route (a) holds a tester member,
or (b) has the same `relay_pack_id` as any route holding a tester member,
or (c) carries a `_field_test` gate. This adds to today's address check;
it never relaxes it. As built (L3): "the Test relay route" is each of its
routes (main, alt, QUIC) and every held route of its pack; "holds a
member" is a stored `fieldtest-member:<id>` secret (any bytes) or
`fieldTestMemberRoutes()`; "carries a gate" is a `_field_test` member
present at all (a malformed one included); a store that cannot be read
refuses (fail closed).

### 2.3 Which key seals what

| object | sealed to | opened by |
|---|---|---|
| `daal-fieldtest-v1` bundle (upload, armored text) | `M.report_to` (= signed `G.report_to`), the publisher's field-test report key, custody alias `daal.fieldtest.report.key` (+ `.retired`) | wizard key loop (all report keys) |
| network test sealed share file (Send) | the Test relay's `_report_to` (unchanged) | same loop |
| network test result INSIDE a bundle | travels in the bundle, so the field-test key | same loop |

The field-test report key is an ordinary report key
(`daal-deploy report-keygen`, `envelope.NewReportKey`). It is in the
publisher backup as an optional alias.

### 2.4 Run allowance (rate limits)

Today: one run per network per 6 h, 3 per day (`ratelimit.go`).

In test mode the allowance is split into two histories, both encrypted
beside the result as today:

| history | key | normal | test mode |
|---|---|---|---|
| A/B (the run) | `fieldprobe/history` | 6 h / net, 3 / day | 20 min / net, 12 / day |
| C (relay-facing) | `fieldprobe/history_c` (new) | — (same as run) | 6 h / net, 3 / day; **relaxed to 20 min / net, 12 / day only when the Test relay passes §2.2 (separate)** |

In test mode both histories keep a run's time rounded up to 5 minutes
(normal: the hour), so a 20-minute gap is 20–25 minutes.

Because §2.2 refuses a non-separate Test relay in test mode, a test-mode
run that starts always has a separate C target; the C history still
exists so the rule holds if §2.2 is ever weakened. When the C allowance
says no, Stage C is skipped (`skipped` with variant `rate`) and the test
block says `stage_c: "skipped_rate"`. The C history is charged when the
first C packet goes out. The A/B history is charged as today.

Result storage is UNCHANGED (one kept result, as today): the page shows,
sends and deletes exactly one, and the bundle is queued at run end
anyway (§2.5).

In test mode `Env.Log` is a run-local function (L3) that: Scrubs the
line, appends it to the run's `test.log` (≤ 200 lines, §3.9), and passes
it to `fieldTestLogLine`, which appends it to `fieldtest-ring:log`
DIRECTLY — never through `engine.LogInfo`/`emitLog`, so a per-step line
never reaches logcat (the reason production sets `Env.Log` to nil). With
test mode off `Env.Log` stays nil. Every relay-facing connection the run
made is counted in the test block (`relay_hellos`).

### 2.5 Automatic queueing

When a run ends (complete or aborted, any steps run) in test mode, the
engine queues a `network_test` bundle (§4) carrying the v2 report with its
test block. No Send tap is needed; Send stays as the manual path.

---

## 3. The bundle `daal-fieldtest-v1`

### 3.1 Construction rule

The bundle is built ONLY from the structs in this section, field by field,
by `core/fieldtest` (L2). Nothing copies `autoObs`, `diagnostics.Observation`,
`AutoTried`, a route row, a profile or a host-facts struct wholesale.
Every free-text field (`msg`, log `m`, and the v2 report's `notes` inside
`probe`) is `engine.Scrub(x)`, then cut to its cap. The Go types live in `bundle/go/fieldtestreport` (L1), with JSON
tags exactly as below; `Parse` is strict (unknown members refused);
`Validate` (§3.5) runs on the phone before sealing AND on the Publisher
after opening.

Notation: `time` = RFC 3339 UTC with milliseconds, `2026-12-13T10:04:05.123Z`;
`ref8` = 8 lowercase hex; `bool?` = true/false/null; `[]≤N` = array of at
most N; `word` = closed vocabulary from the named Go enum, `[a-z0-9_:#.-]`
≤ 32 unless stated. String caps are in Unicode characters.

### 3.2 Top level (exact member set)

| member | type | rule |
|---|---|---|
| `kind` | string | `"daal-fieldtest-v1"` |
| `v` | int | 1 |
| `report_id` | string | 16 lowercase hex, random |
| `seq` | int | ≥ 1, per phone, since test mode last turned on |
| `trigger` | word | `pass_failed`, `reconnected`, `restart`, `network_test`, `daily`, `person` |
| `made_at` | time | |
| `short` | bool | true for the armored short bundle (§8) |
| `until` | string | `YYYY-MM-DD`, the active `min(M.until, G.until)` |
| `tester` | object | `{"slot_ref": ref8}`, first 8 hex of `FieldTestSlotRef(slot)` |
| `app` | object | §3.3 |
| `device` | object | §3.3 |
| `dropped` | object | `{"reports": int, "parts": int}` dropped from the outbox (§4.4) since the last delivered report |
| `cut` | object | §3.4 truncation record |
| `networks` | []≤200 Net | short: ≤ 5 |
| `passes` | []≤200 Pass | short: ≤ 3 |
| `ladder` | []≤200 Walk | short: 0 |
| `life` | []≤300 Life | short: ≤ 20 |
| `uploads` | []≤200 Upload | short: ≤ 5 |
| `netmem` | []≤100 NetMem | short: 0 |
| `diagnostics` | object or null | the `engine_export_diagnostics` JSON object (already redacted and gated by `check-diagnostics-redaction.sh`), ≤ 64 KiB; only full bundles with trigger `pass_failed`, `person`, `daily`; short: null |
| `probe` | object or null | the v2 report (`fieldreport.Report`, strict schema v2) including its optional `test` block (§3.9); trigger `network_test`, and `person`/`daily` when a result < 24 h old exists; short: the v2 report WITHOUT `probes` and WITHOUT `test` (summary, findings, failures only) |
| `log` | []≤2000 LogLine | short: 0 |

### 3.3 Sections

**app** `{"version": ≤24 [0-9A-Za-z.+-], "commit": ≤24 [0-9a-f]+(-dirty)?(-test)?(-ft)?, "engine": ≤64 printable (engine_version), "build": "fieldtest"}`

**device** `{"platform": android|linux|windows|macos|ios, "sdk": int (Android API level, 0 elsewhere), "release": ≤8 [0-9.], "maker": ≤24 label, "model": ≤40 label, "low_ram": bool?}` — from the last `process_start` event (§11.3).

**Net** (one snapshot per change of the host facts, and one per trace):
`{"at": time, "src": host|trace, "kind": wifi|cellular|ethernet|vpn|none|unknown, "validated": bool?, "metered": bool?, "net_ref": ref8 (first 8 hex of SHA-256 of the engine's hashed network id), "sim_mccmnc": "" or [0-9]{5,6}, "sim_operator": ≤32 label, "net_operator": ≤32 label, "roaming": bool?, "dns_servers": []≤4 IP, "private_dns": off|opportunistic|strict|unknown, "private_dns_name": "" or hostname ≤64, "ipv6": bool?, "captive": bool?, "public_ip": "" or IP, "colo": "" or [A-Z]{3,4}, "loc": "" or [A-Z]{2}, "other_vpn": bool (host rows only; absent when the phone did not say; added 2026-12-16)}`.
`public_ip`/`colo`/`loc` are set only on `src: trace` rows, from the
Cloudflare trace the network test's B7/B8 already fetch (§3.9).
A host row keeps the phone's facts (the `net` event, §11.3: operators,
roaming, DNS, private DNS, IPv6, captive) of the row before it while the
`net_ref` stays the same. On another network (or in a new session: a
hand-over, a resume, an engine start) it takes them from the newest kept
host row with that `net_ref`, else it has none (`private_dns` unknown, no
DNS servers) until the phone's next `net` event. Two exceptions, both
because Android tells the phone side and the engine side of one change
separately and either can come first: a `net` event that came after the
last host row and at most 5 s before the change is taken as the new
network's (its own row stays under the old `net_ref`); and a `net` event
that came before the engine named any network is filed under the
`net_ref` of the empty id, and the first host row takes its facts. A new
session starts with a host row for the network the engine already knows,
when it knows one.

**Pass** (one connect pass; recorded at pass END, including a pass with
no candidate — the `connect_auto.go` path that sets `a.tried = left`
without `record`):
`{"n": int (ring sequence), "start": time, "dur_ms": int, "origin": auto|fall|recheck|person|scope|standby|route, "verdict": word (connect verdict enum, connect_auto_verdict.go), "derived": word (OPTIONAL, see below), "candidates": int, "net_ref": ref8, "after_net_test": bool (a network test ended < 6 h before on this phone), "tries": []≤24 Try}`

(Repair 1, EV-2: `derived` is present only when `verdict` is
`looking_for_address` — the engine's walk for a new address began — and
is the verdict the pass itself came to, the one the walk gives back if
it finds nothing. Absent otherwise. The other optional members (since
2026-12-16, the VPN permission step) are `life[].elapsed_ms` and
`life[].other_vpn` on a `vpn` entry, and `networks[].other_vpn`. An older
phone's bundle still parses; the other way does not: a Publisher built
before 2026-12-16 refuses the whole bundle once it holds a `consent_*`
entry or one of these members, so the Publisher phone is updated with
the testers. EV-8: origin `route` is a connect to a route picked by hand,
`engine_set_route`, recorded as a pass of one try (`why: picked`), plus
a `switch_back` try when the engine went back to the route that was
carrying; its verdict is `connected`, `cancelled`, `refused` or the
try's result.)

**Try** (from `AutoTried` + `autoObs`, field by field):
`{"route": RouteRef, "pack_ref": ref8, "family": word, "relay": int (pass-stable relay index, §3.4), "variant": word ([a-z0-9:#-], cover names only as n:<i>), "why": word, "result": word, "category": word, "refined": word, "refused": word, "raced_with": RouteRef or "", "side_only": bool, "off_ms": int (start offset in pass), "took_ms": int, "setup_ms": int, "phase": reach|handshake|carry|"", "stop": timeout|reset|refused|closed|"", "progress": bool, "udp": bool, "tls": bool, "dial_ms": int, "connect_ms": int, "fast_reset": bool, "server_stop": bool, "no_egress": bool, "msg": ≤160 scrubbed}`.
`autoObs.host`, `.port`, `.name` are NEVER read by the builder except to
compute `relay` (§3.4).

(Repair 1, EV-2: the `was_connected` try of a fall-over pass — the route
that stopped carrying, which the pass itself never tried — takes
`phase`, `stop`, `progress`, `tls`, `dial_ms`, `connect_ms`,
`fast_reset`, `server_stop`, `no_egress` and `msg` from the liveness
check's failing observation of that route (kept in memory for 30 min by
a hook in `checkActiveRoute`), and its `relay` from that route's last
carrying try. EV-4: `off_ms` of a raced try counts from that probe's own
start, not from the end of the race.)

**Walk** (one update-ladder or freshness walk; from a hook at
`RelayPackRefresher.recordLadder` and the walk's end):
`{"at": time, "trigger": scheduled|failure|person|recovery|standby, "pack_ref": ref8, "via_tunnel": bool, "elapsed_ms": int, "classes": {class: word} (≤12; class ∈ github|google|goproxy|jsdelivr|dns|r2|https|cdn|other), "google_conns": int, "applied": bool, "standby_accepted": int (count only, never a key)}`

**Life**: `{"at": time, "kind": word, …kind fields}`; kinds and fields are
exactly the event kinds of §11.3 (`process_start`, `vpn`, `watchdog`,
`power`; in a Life entry `process_start.exit` always has all three
members `{"reason","status","at"}`, with `status` 0 and `at` "" when the
platform gave none) plus engine-made kinds: `engine_init {}`, `engine_shutdown {}`,
`test_mode {"on": bool, "why": word}`, `recovery {"state": word, "outcome": word}`,
`bundle_refused {"path": ≤64 [a-z0-9_.\[\]]}` (or a marker, `=held`/`=withheld`, when the path itself has a refused shape — as built, L1), `outbox_dropped {"reports": int, "why": word}`.

**Upload**: §5.5.

**NetMem**: `{"net_ref": ref8, "route": RouteRef, "ok": int, "fails": int, "last_cat": word, "cooling": bool}` — counts from the network memory the store already keeps, no times.

**LogLine**: `{"t": time, "e": bool (error level), "m": ≤300}` — the line
as `engine.emitLog` already scrubbed it, passed through `Scrub` again.

As built (L2): the Android field-test engine build
(`tools/build-engine-android.sh`) stamps the repository `VERSION` and the
Settings commit id (`DAAL_BUILD_COMMIT`, e.g. `06e0620-ft`) into the
engine, so `app.version` and `app.commit` name the build Settings names
(`0.3.0`, `06e0620-ft`). A stamp is used only when it matches
`[0-9A-Za-z.+-]{1,24}` (version) or `[0-9a-f]{7,10}(-dirty)?(-test)?`
before its `-ft` (commit); otherwise, and in builds with no stamp, the
fallbacks apply: `app.version` is the numeric part of `engine_version`
(`0.9.0`) and `app.commit` is the first 7 hex of the Go build's
`vcs.revision` (`-dirty` when modified), `0` when the build carries none,
always with `-ft`. A route whose row has
no relay pack id keeps `pack_ref` `00000000`. A standby code the person
typed is recorded as a Walk with `trigger: standby`, `pack_ref` of the
empty id and its count; a standby the walk opened is counted in that
walk's `standby_accepted`. Pass `origin`: `person` (`engine_connect_auto`),
`fall` (fall-over), `scope`, `standby`, `recheck` (the pass restarted
after a recovery walk replaced the route), `auto` (any other pass the
engine started by itself).

### 3.4 Relay identity and truncation

- `RouteRef`: the store route id when it matches
  `^[A-Za-z0-9._:-]{1,32}$`, contains no run of 12 or more hex digits
  (≤ 32 keeps it clear of Validate's 40-character token rule) and has no
  secret or address shape (§3.5 rules 2, 3: a route id like
  `relay.example.com` is hashed, never withheld);
  otherwise `"h:"` + first 10 hex of `SHA-256("daal-ft-route\n" + id)`.
  (Store ids that embed a pack id would let the public skeleton name the
  relay.)
- `pack_ref`: first 8 hex of `SHA-256(relay_pack_id)`, as the v2
  report's `relay_ref`. The Publisher maps it to its relay names.
- `relay`: a phone-stable index: `fieldtest-state.relays` maps
  SHA-256(relay host) → 1, 2, …, first seen first, kept 14 days. The host
  itself is never stored in the map or the bundle.
- Truncation, when the plaintext JSON would exceed 2 MiB or the sealed
  file 256 KiB: cut, in order, until it fits: oldest log lines; passes
  beyond the newest 50; networks beyond 50; life beyond 100; `diagnostics`
  (null); `probe.test.log`; `probe.test.curve`. Each cut is counted in
  `cut`: `{"log": int, "passes": int, "networks": int, "life": int, "diagnostics": bool, "probe_log": bool, "curve": bool}`.
  Still too large after all cuts: the bundle is refused (life
  `bundle_refused`).

### 3.5 `Validate(deny []string)`

Refuses (error names the JSON path) when any of:

1. Schema: member sets, types, enums, caps, counts (§3.2–§3.4, §3.9).
2. **Secret shapes**, anywhere in any string (case-insensitive where it
   matters):
   - `AGE-SECRET-KEY-`; `-----BEGIN`;
   - URI schemes `vless://`, `vmess://`, `trojan://`, `ss://`, `ssr://`,
     `hysteria2://`, `hy2://`, `tuic://`, `wireguard://`, `wg://`,
     `anytls://`, `naive+`, `socks5://`, `socks://`, `daal://`, and any
     `//user:pass@` userinfo;
   - a run of 32 or more hex digits; a UUID (8-4-4-4-12 hex);
   - a run of 40 or more characters of `[A-Za-z0-9+/_-]` (keys, hcloud and
     Cloudflare tokens, base64 of 32 bytes);
   - `ghp_`, `gho_`, `ghs_`, `github_pat_`, `glpat-`, `AKIA`;
   - a standby code: 5 groups of 4–6 Crockford base32 characters joined by
     `-` or a space (`bundle/go/bundle/standby.go` text form 6-5-5-5-5);
   - recovery words: 12 or more consecutive tokens of `[a-z]{3,8}`
     separated by single spaces;
   - `key=`, `token=`, `secret=`, `password=`, `pass=`, `pbk=`, `sid=`,
     `uuid=` followed by a non-empty value.
3. **Addresses outside the named fields.** An IPv4 dotted quad, an IPv6
   literal (two or more `:`-separated hex groups with `::` or ≥ 3 colons),
   or a hostname (two or more dot-separated labels ending in a letter
   label) anywhere EXCEPT these paths:
   `networks[].dns_servers[]`, `networks[].public_ip`,
   `networks[].private_dns_name`, `probe.test.resolvers[]`,
   `probe.test.trace.ip`, `probe.test.probes[].answers[]`,
   `probe.test.probes[].resolver`. A hostname here is: at least two
   dot-separated labels of `[A-Za-z0-9-]{1,63}`, the last one
   `[A-Za-z]{2,24}` or an IDN label `xn--[A-Za-z0-9-]{1,59}` (Repair 1,
   SEC-2), bounded by characters outside `[A-Za-z0-9.-]` (so
   `daal-core-0.9.0+v3-share` and `2026-11-20.1` are not hostnames).
   Exempt from rules 2 and 3 (their shapes are fixed by the v2 schema):
   `probe.app.targets_list_sha256` (64 hex), `probe.app.build`,
   `probe.app.targets_list_version`, `probe.report_id`. `app.version` and
   `app.engine` are matched only against the IP rules. Rule 4 applies to
   every field without exception.
4. **Deny set.** Any `deny` entry of length ≥ 4 occurring
   (case-insensitive substring) in ANY string, named fields included. The
   engine builds `deny` from everything it can read about where held
   routes go: every endpoint commitment's host and IP, `host:port` pairs,
   every profile's server, `server_name`/SNI, transport host and `Host`
   header, every signed cover name, every CDN host, the Test relay
   address, the drop URL, its deployment id, the slot and the tok.
   (Repair 1, SEC-2: also the value of every credential-named member of
   a held profile, endpoint commitment or standby — `uuid`, `password`,
   `username`, `user`, `short_id(s)`, `public_key`, `private_key`,
   `pre_shared_key`, `psk`, `auth`, `auth_str`, `obfs_password`, `path`,
   `service_name`, `host`, `headers`, `token`, `secret`, `key`, `pbk`,
   `sid` — whatever its shape, when it is at least 6 characters long
   (shorter values would match closed words, and a withheld closed word
   refuses the bundle); a path also without its slashes.)
   Before Validate the builder replaces an exact deny match in a named IP
   field with `"=held"`.
   (Repair 2, RS-1: the deny set fails closed. When the engine cannot
   read it in full — the route list, or any profile, endpoint commitment
   or standby read failing other than "absent" — nothing is built: a
   report a pass or an event fired waits and is tried again 2 minutes
   later, `daily` at the next tick, `person` answers `error`, a network
   test's report is not made.)

Markers: `"=held"` and `"=withheld"` are valid values of EVERY string
field that is not a closed `word`/enum, a `time`, a `ref8` or a date
(rule 1 accepts them; rules 2–4 never match them).

Builder recovery (so one odd value can never stop every report): any
string value at any path that fails rule 2, 3 or 4 is replaced by
`"=withheld"` (a `log` line is dropped instead and counted in `cut.log`),
then Validate runs again; `diagnostics` failing is set to null
(`cut.diagnostics`). Only a rule-1 (schema/structure) failure refuses the
bundle (life `bundle_refused`). Labels (`maker`, `model`,
`sim_operator`, `net_operator`) are normalised at capture: every
character outside `[A-Za-z0-9 _+-]` becomes a space, runs collapse, then
the cap applies.

Validate's error names the JSON path and the rule number ONLY — never
the offending value or the deny entry (the deny set holds the slot, tok
and drop URL).

The Publisher's opener runs Validate with an empty deny set.

### 3.6 Durable rings (phone, secrets_kv only)

No new SQLite table, no migration. Every value is a JSON document stored
with `PutSecret` (age-encrypted at rest). Key names carry no time and no
address.

| key | holds | bound |
|---|---|---|
| `fieldtest-ring:pass:<n>` | Pass[] in segments of 8 (Repair 1, EV-3) | 200 passes / 512 KiB JSON in all |
| `fieldtest-ring:net` | Net[] | 200 / 128 KiB |
| `fieldtest-ring:life` | Life[] | 300 / 128 KiB |
| `fieldtest-ring:ladder` | Walk[] | 200 / 128 KiB |
| `fieldtest-ring:upload` | Upload[] | 200 / 128 KiB |
| `fieldtest-ring:log` | LogLine[] | 2,000 lines / 256 KiB |
| `fieldtest-state` | seq, trigger clocks, outbox index, relay map, counters, last sent | 16 KiB |
| `fieldtest-out:<rid>` | one queued sealed report (§4.4) | 256 KiB each |
| `fieldtest-revoked` | slot refs answered `revoked` | 16 |
| `fieldtest-member:<route id>` | the member (§1.2) | 2 KiB |

TTL 14 days: entries older than that are dropped at every flush and every
report build; a queued report older than 14 days is dropped and counted.

Times at rest: fine (millisecond) times inside these encrypted values are
a TEST-MODE-ONLY exception to the routestore hour-bucket rule
(`core/routestore/store.go`); key names and every ABI output stay
hour-bucketed.

Flush policy (writes cost CPU on low-end phones, so they are batched;
over a byte cap the oldest entries go first): the pass hook hands the
finished Pass to the recorder goroutine (non-blocking send on a buffered
channel of 32; full → dropped and counted) and the recorder writes the
pass ring at once; every ring that changed every 60 s; the log ring
every 5 minutes; everything at report build, at `engine_shutdown`, and
on the `process_start` and `vpn stop` events. In-memory buffers are
bounded by the same caps. No store write ever happens on the connect
path itself (§3.10).

**What survives an app kill:** every pass the recorder had written
(normally within milliseconds of its end); every queued report (written
before it counts as queued); rings as of the last 60 s flush (log: last
5 minutes). Lost: up to 60 s of network/life entries and 5 minutes of log
lines. A killed app sends nothing until it starts again (no Android job
uploads; §5.1).

### 3.7 The production log sink

`core/engine/log.go` gains a production sink (`SetLogSink(func(level
int, line string))`, an `atomic.Pointer`, distinct from the test-only
`logTap`), called with the already-scrubbed line. Only `core/fieldtest`
sets it, only while test mode is ON, and clears it at OFF. Under
`nofieldtest` nothing sets it. Kotlin logcat and Rust logs are NOT
collected.

One of those lines, `flows …` (`core/engine/flows.go`), says how much the
apps' connections had carried when traffic stopped: counts and size
buckets over all connections, never where one went. It is a log line so
that the bundle's format, and the Publisher that reads it, stay as they
are.

### 3.8 Sealing

Plaintext frame (new kind; the v2 report plaintext starts with `{`):

```
0x00 'D' 'F' 'T'  ‖  be32(L)  ‖  gzip(JSON) (L bytes)  ‖  0x00 padding
```

Padding to the next multiple of 4 KiB (full) or 1 KiB (short). Sealed
with `envelope.EncryptReport` (`DSBR 0x00 0x01` ‖ age, one X25519
recipient = `M.report_to`). Caps: JSON ≤ 2 MiB before gzip; gunzip on
open bounded at 2 MiB (bomb-safe); sealed file ≤ 256 KiB (the wizard's
`MAX_REPORT_BYTES`, unchanged). The opener checks the padding is all
zero and L fits.

An old Publisher (before this wave) answers `E_REPORT_NOT_OURS` for a
bundle (its strict v2 parse fails). Both APKs must come from the same
wave; `docs/phone-checklist.md` FT rows say so.

### 3.9 The network test's `test` block (v2 report, optional)

`fieldreport.Report` gains `Test *TestBlock json:"test,omitempty"`.
Strict `Parse` accepts `test` (and only it as a new member); a report
without it is byte-identical to today. The engine fills it only in test
mode.

```
test: {
  "v": 1,
  "started_at": time, "elapsed_ms": int,
  "stage_c": "ran" | "skipped_rate" | "skipped_no_relay",
  "relay_hellos": int,             // relay-facing connections made (C stage)
  "resolvers": []≤4 IP,             // link resolvers used
  "trace": {"ip": IP, "loc": "" | [A-Z]{2}, "colo": "" | [A-Z]{3,4}, "via": "B7"|"B8"} | null,
  "probes": []≤40 {                 // the report's probes, same order, the first 40
     "id": probe id, "variant": as the report's entry, "start_ms": int, "dur_ms": int,
     "rtt_ms": int, "first_event_ms": int, "rx_bytes": int,
     "http_status": int, "alpn": ""|"h2"|"http/1.1"|"h3",
     "end": ok|rst|fin|timeout|tls_alert|refused|local_error|cancelled|"",
     "dns_rcode": word, "answers": []≤8 (IP or hostname ≤ 64),   // raw answers for the FIXED public names only
     "resolver": IP:port or "",                                     // Stage A only
     "obs": null | {"phase", "stop", "progress", "dial_ms", "connect_ms", "fast_reset", "server_stop", "msg": ≤160 scrubbed}   // C2, C3, C7–C9 side probes
  },
  "curve": []≤64 {"t_ms": int, "bytes": int} | null,   // B6, reads up to 256 KiB in test mode, a sample every 250 ms
  "log": []≤200 ≤200 chars                              // the per-step lines production turns off
}
```

No relay address, port or cover name appears in `test`: C probes carry
`obs` and timings only, never `resolver` or `answers`. The DNS questions
are the fixed public names of the target list (`plan.go`), never relay
names. The trace IP is the tester's own public IP (owner decision).

L3 additions (2026-12-13, build): every object of the block has an exact
member set (all members always present; `answers` `[]` and `resolver`
`""` off Stage A; `obs` null except C2, C3, C7–C9); `variant` was added
to each probe entry so entries sharing an id (A1 asks two names) are
told apart; `loc`/`colo` may be `""` (the trace lacked them, as `Net`
allows); the markers `=held`/`=withheld` are valid in every free string
of the block; curve `t_ms` counts from the dial, `bytes` is raw bytes
received (TLS included), a sample per read at most every 250 ms plus a
last one. Details: specs/field-probe-v2.md "Test block".

### 3.10 Isolation: test mode never affects connecting

Binding on L2, L3 and L4 (the hooks sit in connect, refresh and
recovery paths):

- Every hook from `core/abi` (pass end, try record, facts change, ladder
  observer, recovery, standby count, log sink) returns at once: it
  copies the few fields it needs and does a non-blocking send to the
  recorder goroutine. No hook takes a store lock, does I/O, or waits on
  the uploader. A full channel drops the item and counts it.
- Every `core/fieldtest` goroutine and every hook body runs under
  `recover()`. A panic turns test mode off for the rest of the process
  (no wipe, nothing more recorded or uploaded) and is logged once as a
  closed word; it never reaches the connect path.
- The uploader never holds `Core.mu` across I/O; `Env.Route()` reads
  state under short locks only. A store error in test mode is ignored
  (counted), never returned to a caller outside `core/fieldtest`.
- `engine_fieldtest_event` parses, enqueues and returns; it never blocks
  on the store or the network (Kotlin calls it from callback threads).
- The ONLY deliberate effect on connecting is the recovery slot (§5.2),
  which keeps an already-dead route's instance down for at most 30 s
  more, only after a walk that found nothing.
- (Repair 1, EV-3.) Store writes are kept off the connect path's way:
  the pass ring is stored in segments of 8 passes
  (`fieldtest-ring:pass:<n>`, n = (pass n − 1) / 8), so a pass rewrites
  a few KiB, not the whole ring; `fieldtest-state` is written only when
  it changed; while the engine is busy (a pass or a liveness check in
  flight, the recovery window open, a recovery walk looking) the
  periodic flushes skip their tick and the report a pass or a route
  check fired waits (retried every 15 s, made anyway after 5 min). One
  exception: the recovery slot (§5.2) makes the waiting report at once,
  before it looks for a due part — the open window is what keeps the
  report waiting, and the slot is the one moment the outage's own
  report may leave while the route is failed-but-running.
- (Repair 1, EV-5.) A liveness check of the connected route cancels a
  tunnel upload in flight (without waiting), the tunnel dialer refuses
  while a check or a pass runs, and `Env.Route()` answers `check` while
  one runs, so a check never measures an upload's backlog.
- Tests (L2): a recorder that blocks forever does not delay a pass's
  verdict; a panicking hook leaves connect working and test mode off.

---

## 4. Triggers, caps, sizes, outbox

### 4.1 Triggers

| trigger | fires when | cap |
|---|---|---|
| `pass_failed` | an automatic connect pass ends with a failure verdict (`all_failed`, `network_down`, `udp_blocked_here`, `relay_unreachable`, `name_blocked`, `address_blocked`, `all_cooling_down`, and the no-candidate path). Never a pass of origin `route` (a route picked by hand, recorded with `candidates: 1`): one that does not carry fires nothing and starts no outage (Repair 2, RR-2) | 1 per 20 min; passes in between stay in the ring and go in the next report |
| `reconnected` | the first carried pass after ≥ 1 failed pass, or after ≥ 5 min wanting a connection without one; also (Repair 1, EV-1) a proof OUTSIDE a pass that finds a route carrying that was not — the liveness check after the route healed by itself, a route picked by hand. A VPN `start`/`established` while the engine already carries begins no outage | once per outage; queued FIRST in the outbox (§5.3) |
| `restart` | a `process_start` event whose exit reason is not `user_requested`, `user_stopped` or `package_updated`, or with `vpn_wanted && !vpn_running` | 1 per 30 min |
| `network_test` | every finished or aborted network test run (any step ran) | the run allowance (§2.4) |
| `daily` | 24 h since the last report of any trigger, and something was recorded since | 1 per 24 h |
| `person` | `engine_fieldtest_report("person")` (the button, §10.2) | 1 per 2 min (a second tap within 2 min re-copies the same armor) |

Global: at most 24 reports made per UTC day (`person` may add 6 more).
A trigger that is capped leaves its evidence in the rings.

### 4.2 What each trigger carries

Full bundle for every trigger. `person` ALSO builds a short bundle for the
armored text (§8). A bundle covers the rings since the previous DELIVERED
report plus a 1-hour overlap; when nothing was delivered for 14 days, the
whole ring.

### 4.3 Sizes and padding

| | full | short |
|---|---|---|
| plaintext JSON cap | 2 MiB | 64 KiB |
| padding (gzip frame) | 4 KiB | 1 KiB |
| sealed cap | 256 KiB | armor ≤ 4 chunks (§8) |
| typical | failed pass 8–30 KiB sealed | 2–6 KiB |

### 4.4 Outbox

Each queued report is one `fieldtest-out:<rid>` value:
`{"rid": 16 b64url, "trigger": word, "made": time, "n": parts, "acked": [part indexes], "sealed": base64}`;
`rid` is random, never the `report_id`. Parts are the sealed bytes split
into pieces of at most 32 KiB (`fieldtestreport.SplitParts`, ≤ 8 parts).

Bounds: 30 reports, 4 MiB, 14 days. Over a bound, the oldest report is
dropped first (never a `reconnected` report while another is
droppable), counted in `fieldtest-state.dropped` and reported in the next
bundle's `dropped`. The outbox is wiped at the OFF transition (§1.5).

---

## 5. The uploader

### 5.1 Driver

An engine-owned goroutine (`core/fieldtest.Uploader`, L4), started when
test mode turns ON and stopped at OFF or `engine_shutdown`. It is
independent of the scheduler pump (`DaalVpnService`'s 60 s tick runs only
while a route is up) and of Kotlin. It wakes:

- 30 s after a report is queued;
- 30 s after a connect pass ends (the pass-end hook kicks it);
- 30 s after host facts change to validated;
- on its backoff timer (§5.4);
- every 5 minutes (re-evaluates §1.5 and the `daily` trigger).

Every kick is honoured: the uploader wakes at the earliest pending kick
and again at the latest one, so a kick is never dropped for an earlier
one. A wake that meets a quiet rule of §5.2 that lasts a short while
(`pass`, `settle`, `net_test`, `check`, `recovery`) asks again 30 s
later while a part is due (nothing kicks when a liveness check or a
network test that queued nothing ends); each such retry in a row waits
twice as long (30 s, 1, 2, 4 min) and none is asked at 5 minutes or
more, so a quiet that lasts (a long pass in a blackout) costs four
extra wakes, then only the 5-minute tick. (Fixed 2026-12-18: the first
build kept only the earliest kick. Test mode's own kick 30 s after it
turned on swallowed the kicks of the pass that ended a moment later and
of the reports it queued; that one wake met the pass's `settle` and the
next came at the 5-minute tick, so every first upload was ~5 min late.)

It runs while the process lives (the VPN service keeps the process alive
while Daal holds the TUN, including failed-but-running). A killed app
sends nothing until its next start.

### 5.2 The dialer rule (exact)

At each wake, in this order:

1. **Quiet rules** (any true → no attempt, a `skipped` record at most once
   per 10 min): a connect pass is in flight (`c.auto` pass running); a
   pass ended < 30 s ago; the network test is running or ended < 30 s
   ago; a recovery walk is running; the host reported no network; the
   engine is shutting down.
2. **Lifeline-strict** ("nothing unless I ask"): no automatic attempt
   of any kind, tunnel or direct, and no recovery slot; `skipped` with
   `why: lifeline_strict`. The person's button (armor, §8) still works.
3. **Tunnel**: a route is active AND carrying (`refresh.RouteActive()`
   and the route check says carrying — the same signal that makes the
   status say connected), AND `refresh.CurrentGlobalDialer()` returns a
   dialer with no error (the in-process inlet is up). Path `tunnel`,
   connection budget 2 (fronted, then plain, both THROUGH the tunnel).
4. **Direct**: `!refresh.TunnelRequired()` (no route active AND no
   recovery window). Path `direct`: fronted then plain, budget 2.
5. **Otherwise** (a route is active but not carrying, the tunnel dialer
   is missing or refuses, the recovery window is open): no attempt;
   `skipped` with `why: tunnel_required`. Never a direct dial.

**Guarded dialers (re-checked on EVERY dial, not only at the decision;
the pattern of `refresh.routeDownDialer`).** Path `direct`: the dialer
refuses with `refresh.ErrTunnelRequired` once `refresh.TunnelRequired()`
reads true (a pass that starts mid-attempt raises the guard before its
first packet). Path `recovery`: refuses unless
`refresh.RecoveryWindowOpen() && !refresh.RouteActive()`. Path `tunnel`:
the global dialer, which already refuses when its inlet is gone. A
refused dial ends the attempt (`answer: tunnel_required`), never falls
through to another path.

**The recovery window slot.** The C0 recovery walk
(`relaypack_recover.go`) is the only thing allowed to leave the device
directly while a route is failed-but-running. ONE upload attempt
(`Uploader.RunOnce`, path `recovery`) runs in the walk's goroutine of
`autoRecoverBeginLocked`, after `runRecoverWalk` returns and BEFORE
`recoverFinishLocked` takes `Core.mu` (the window is still open; the
instance is still stopped), only when ALL hold:

- it is the ENGINE's own walk (never the person's button walk);
- the walk applied nothing (no result `Applied` or
  `StandbyKeyAccepted`): with a new pack the route must be re-checked at
  once, and the slot must not delay that;
- the ticket was not cancelled; test mode is ON; not lifeline-strict;
  the outbox holds a due part — after the report that waits for the
  engine to stop being busy (§3.10, the outage's `pass_failed`) is made,
  on the recorder goroutine, within the slot's 30 s; the §5.3 limits
  allow it;
- budget `2 − GoogleConns` ≥ 1, where `GoogleConns` is the walk's own
  count of connections to Google's front (mirrors and ladder), exposed
  by L2 as `RelayPackResult.GoogleConns int json:"-"` (not in any ABI
  JSON). Front first; plain only with budget 2.

Context: a child of a CANCEL-ONLY parent the ticket carries (L2 keeps it
beside the budgeted context in `recoverRegisterLocked`; the walk's own
budget may already be spent), so a disconnect, a route picked by hand, a
newer pass or Shutdown cancels the slot exactly as it cancels the walk;
own timeout 30 s. Then `recoverFinishLocked` runs as today. Net cost: an
already-dead route's instance stays down ≤ 30 s longer, at most as often
as the walk itself (≤ 4 an hour, ≤ 12 a day). The slot never opens a
window itself.

Never during a connect pass or a network test: a pass starting cancels
an attempt in flight (context), and `engine_field_probe_start` calls
`fieldTestQuiesce()` first.

As built (L2, `core/abi/fieldtest.go`): the quiet-rule `why` words are
`pass`, `settle` (a pass ended < 30 s ago), `net_test`, `recovery`,
`no_network`, `shutdown`; then `lifeline_strict`, `tunnel_required`.
"Carrying" is the route check in `ok` or `degraded` with its watch
running. The direct dialer ALSO refuses while a pass is in flight or
lifeline-strict is on (stricter than the rule above); the recovery
dialer also refuses while a pass is in flight. Lifeline-strict is read
from an atomic mirror of the mode, so no dialer ever waits for
`Core.mu`. Every wake re-evaluates §1.1 when the last evaluation is 5
minutes old (off the uploader's goroutine). A hook that panics turns
test mode off for the rest of the process (nothing wiped); connecting
is not affected.

### 5.3 One attempt

One attempt = one connection (plus at most one plain fallback, within
the budget) carrying at most 16 parts / 512 KiB, in this order: parts of
`reconnected` reports, then oldest report first, parts in index order.
Per POST timeout 30 s; whole attempt 90 s (a recovery slot: 30 s in
all). Limits: ≤ 6 attempts an hour, ≤ 48 a day (recovery slots
included), counted through `Queue.NoteAttempt` / `Queue.AttemptsSince`
so they survive a restart (L2 keeps them in `fieldtest-state`). The
backoff of §5.4 is in memory (a restart resets it; the persisted limits
still hold).

### 5.4 Answers and backoff

Per part (§7.2 answers):

| answer | action |
|---|---|
| `ok` | mark the part acked; a report with every part acked is deleted from the outbox and counts as delivered |
| `too_large`, `malformed` | drop that report (counted), continue |
| `quota`, `full` | stop the attempt; next attempt not before 60 min |
| `busy` | stop the attempt; the ordinary backoff below (Repair 1, T3: a Publisher op may hold the script lock for a while; an hour was too long) |
| `refused` | stop; not before 60 min; counted (a wrong token) |
| `revoked` | add the slot ref to `fieldtest-revoked`; test mode OFF now (§1.5) |
| anything else, a network error, an HTML page | stop; backoff |

Backoff after an attempt that delivered nothing: 1, 5, 15, 60 minutes,
then 60; ±20 % jitter; reset by any `ok`.

### 5.5 Every attempt is a control signal

Each attempt (and each `skipped` decision, rate-limited) is one Upload
record in `fieldtest-ring:upload`:

`{"at": time, "path": tunnel|direct|recovery|skipped, "why": word (skipped reason or ""), "net_kind": word, "validated": bool? (Android's flag at the attempt), "conns": int (0..2, as built), "front": Leg, "plain": Leg|null, "parts_sent": int, "parts_ok": int, "bytes": int, "answer": word, "total_ms": int}`

Leg: `{"dial": ok|timeout|refused|reset|dns|unreachable|local_blocked|other|"" ("" = no dial was made: a `skipped` record), "dial_ms": int, "tls": ok|alert|eof|reset|timeout|cert|alpn|"", "tls_ms": int, "http": int (status, 0 none), "redirect": ok|refused|none, "ms": int}`.

These records are the ONLY active control in automatic (non network
test) reports: a Google dial/TLS/HTTP result plus Android's validated
flag next to a failed pass is what tells "network down" from "relay
blocked". The analysis must exclude the upload's own traffic; the 30 s
settle and the never-during-a-pass rule keep it out of measured passes.

---

## 6. Transport: POST through the Google front

### 6.1 h2mini

`core/bootstrap/h2mini.go` gains requests with a body:

- HEADERS without `END_STREAM`, then DATA frames, `END_STREAM` on the
  last; each DATA frame ≤ min(16,384, peer `SETTINGS_MAX_FRAME_SIZE`).
- **Real send-side flow control**: track the connection send window
  (initially 65,535) and each stream's (peer
  `SETTINGS_INITIAL_WINDOW_SIZE`, default 65,535; a later SETTINGS change
  adjusts open streams per RFC 9113 §6.9.2). Before a DATA frame that
  does not fit, read frames — process SETTINGS (ack), WINDOW_UPDATE, PING
  (ack); GOAWAY or RST_STREAM for the stream end the request — until it
  fits or 10 s pass (error `flow_stalled`).
- A response that arrives before the body is fully sent (e.g. 413) stops
  the sending and is returned.
- Request headers for POST: `:method POST`, `:scheme https`,
  `:authority`, `:path`, `content-type: application/json`,
  `content-length`, plus the GET path's Chrome-like headers.
- Still no `net/http` in core (`core/opsec_test.go`).

**Decision on size:** BOTH flow control AND small bodies. A part is at
most 32 KiB of sealed bytes, so a POST body (base64 + JSON envelope) is
at most 48 KiB (`AppsScriptPostMaxBody`), under the 65,535-byte initial
window: the first part on a fresh connection never waits; later parts on
the same connection rely on the server's WINDOW_UPDATE through the
accounting above.

### 6.2 `PostAppsScript`

New file `core/bootstrap/front_post.go`, following `front.go`:

- `OpenAppsScriptPost(ctx, rawURL, dialer, timeout, fronted bool, opts) (*PostSession, PostTrace, error)`:
  one connection. Fronted: dial `www.google.com:443` (system DNS; the
  shipped front address only if the NAME did not resolve, or resolved
  only to addresses no public host can have), uTLS Chrome
  hello, SNI `www.google.com`, certificate verified for that name, ALPN
  must be h2. Plain: the same with SNI and certificate name
  `script.google.com`.
- `(*PostSession).Post(ctx, body) (answer []byte, PostTrace, error)`: POST
  `:authority script.google.com`, `:path /macros/s/<id>/exec`, the body
  (≤ 48 KiB). Apps Script answers 302: follow it EXACTLY once, only to
  an https URL on `script.googleusercontent.com` (no port, no userinfo),
  as a GET on the SAME connection. A second redirect or any other host
  ends the request (`redirect: refused`). The answer body is read to at
  most 4 KiB (`AppsScriptAnswerMax`; more is an error, never a
  truncation).
- `PostAppsScript(ctx, rawURL, body, dialer, timeout, budget, opts)`:
  fronted; on a NETWORK failure (dial, TLS, h2 framing, timeout) and
  budget ≥ 2, one plain attempt. An answer FROM Google (an HTTP status,
  a refused redirect) is not retried. At most 2 connections.
- The URL, slot, tok and body are never logged and never put in an
  error.

### 6.3 Gate G-2 (owner/lead, after build)

The POST path is built and tested against the rig's fake front only.
Before any field use: one GET and one POST through the REAL Google front
with Daal's own client, from outside Iran, on the Sony (the field-test
APK) against the owner's real inbox (phone-checklist FT-0). Until G-2
passes, the armored text and the file share are the only delivery the
owner may rely on.

---

## 7. The report inbox (`Drop.gs`) and the deploy-helper verbs

### 7.1 Deployment

`publisher/deploy/reportdrop/Drop.gs` and `appsscript.json`, embedded in
the deploy helper. Separate from the update-channel `Code.gs` (its
property store must not fill). The owner, once, from a desktop browser,
on the Google account made for Daal, as a project of its own (§7.6;
owner decision 2026-12-13: the existing non-personal Daal account, not
a new one; it may hold the update channel too, but never in the same
project or deployment): paste the script (key filled in by
`report-drop-script`), paste the manifest, run `setup` once in the
editor (it asks for authorization), Deploy as Web app (Execute as Me,
access Anyone), paste the `/exec` URL into the Publisher's Reports inbox.

`appsscript.json`: `"webapp": {"executeAs": "USER_DEPLOYING", "access": "ANYONE_ANONYMOUS"}`,
`"oauthScopes": ["https://www.googleapis.com/auth/drive", "https://www.googleapis.com/auth/script.scriptapp"]`.
No UrlFetchApp, no Gmail.

**Gate FT-G3 (owner, at paste):** FAILED 2026-12-13: `DriveApp.createFolder`
refuses to run under `drive.file` ("Specified permissions are not
sufficient ... auth/drive"). Owner decision the same day: the full Drive
scope, on the non-personal Daal account, for the field test. Later, the
cleaner fix: the Drive advanced service (Drive API), which accepts
`drive.file` for files the script made. Original gate: file creation works under
`drive.file` for files the script made. The connect step (§7.6) writes
and reads back a test part; failure is `E_INBOX_DRIVE`. A fallback to the
full Drive scope needs an owner decision.

`setup()`: creates a folder with a neutral random name (`d-<6 base32>`),
stores its id in Script Properties `folder`, installs one daily
time-driven trigger running `sweep_`. Idempotent. (L7: the trigger's
handler is the public `daily()`, which takes the script lock and runs
`sweep_`; a name ending in `_` is private in Apps Script and is not a
safe trigger handler. `daily` is not reachable from the web: only
`doGet`/`doPost` are.)

### 7.2 Phone upload (anonymous `doPost`)

Body (JSON): `{"v":1,"s":"<slot>","k":"<tok>","r":"<rid>","i":<1..8>,"n":<1..8>,"b":"<standard base64 of one part>"}`.
A parsed body with a member `op` is a Publisher op (§7.3); every other
body is an upload. Both are checked for size first (rule 1).

Checks, in this order, cheapest first — and NOTHING touches Drive before
the token check:

1. `e.postData.contents.length ≤ 48,000` else `too_large` (before parse);
2. parse; shape (`s` 11 b64url, `k` 22 b64url, `r` 16 b64url, `1 ≤ i ≤ n ≤ 8`, `b` ≤ 44,000 chars) else `malformed`;
3. `k` equals `token_(s)` (constant-time compare) else `refused`;
4. `s` not in Script Properties `revoked` else `revoked`;
5. `LockService.getScriptLock().tryLock(5000)` else `busy`;
6. quotas, per UTC day: per slot ≤ 160 parts and ≤ 6 MiB of `b`; all
   slots ≤ 2,000 parts and ≤ 64 MiB; stored files ≤ 20,000 (Script
   Properties counter `files`) else `quota` (per slot / day) or `full`;
7. `DriveApp.getFolderById(folder).createFile(name, b, "text/plain")`,
   name `<s>.<r>.<i>.<n>.<6 random base32>`; counters updated; lock
   released.

Answer: `{"ok":true}` or `{"ok":false,"error":"too_large|malformed|refused|revoked|busy|quota|full|drive"}`
(through the usual 302 to `script.googleusercontent.com`). A duplicate
part is stored again; the Publisher de-duplicates. (L7: `drive` = Drive
refused the write or the folder is missing, e.g. `setup` never ran; the
phone treats it as "anything else" in §5.4. The shape check is an exact
member set `v,s,k,r,i,n,b` with `v` = 1 and `b` standard base64.)

`doGet`: always the bland text `Nothing here.`

### 7.3 Publisher ops (authenticated `doPost`)

Body: `{"op":"ping|list|fetch|delete|revoke|unrevoke|sweep","t":<unix s>,"nonce":"<16 b64url>","a":"<args JSON text>","mac":"<64 hex>"}`,
`mac = HMAC-SHA256(drop_key, "daal-drop-v1-op\n" + op + "\n" + t + "\n" + nonce + "\n" + a)`.
Refused (`refused`) when the MAC is wrong, `|now − t| > 300 s`, or the
nonce was seen in the last 10 minutes (CacheService). (L7: the body is
the exact member set; the MAC and time are checked before the args are
parsed; then every op takes the script lock (`tryLock(10000)` else
`busy`) and the nonce is checked and stored under it, so one nonce is
honoured once. Repair 1, T3/T5: the lock is held for the nonce alone,
and taken again only for the `files` counter after a delete, the
revoked list and a sweep; the Drive work of `list`, `fetch` and
`delete` runs without it, so a phone's upload is not answered `busy`
behind a Publisher fetch. `list` sweeps only on a listing's first page
(`after` = ""), at most once an hour (Script Property `swept`), and
skips the sweep when the lock is busy. Any Drive or Properties failure
in an op or after an upload's token check is answered `drive`, never
Apps Script's HTML error page; an upload whose file was created
answers `ok` even when its counters could not be written (the sweep
recounts). Other answers: `fetch` of an id that is not a live file
of the script's folder → `not_found`; `list`/upload with no folder →
`drive`; `revoke` with 200 slots listed → `full`; bad args →
`malformed`.)

| op | args | answer |
|---|---|---|
| `ping` | `{}` | `{"ok":true,"p":"daal-drop-v1","m": hex HMAC(drop_key, "daal-drop-v1-pong\n" + nonce)}` |
| `list` | `{"after": cursor or "", "max": ≤200}` | `{"ok":true,"files":[{"id","name","size","t"}],"next": cursor or null}`; the first page runs `sweep_` first, at most hourly (Repair 1, T3) |
| `fetch` | `{"id"}` | `{"ok":true,"b":"…"}` (≤ 44,000 chars) |
| `delete` | `{"ids":[≤100]}` | trashes them; `{"ok":true,"n":k}` |
| `revoke` / `unrevoke` | `{"slot"}` | edits `revoked` (≤ 200 slots); `{"ok":true}` |
| `sweep` | `{}` | `{"ok":true,"n":k}` |

`sweep_` (time trigger, `list`, `sweep`): trashes files older than 30
days, drops day counters older than 2 days, recounts `files`. Never run
by an anonymous request.

### 7.4 Keys and custody (Publisher)

| alias | holds |
|---|---|
| `daal.fieldtest.drop.key` | the 32-byte drop write key (embedded in the pasted script, like `WRITE_KEY_B64`) |
| `daal.fieldtest.drop.url` | the inbox `/exec` URL (not a secret) |
| `daal.fieldtest.report.key` / `.retired` | the field-test report key (§2.3) |
| `daal.fieldtest.testers` | JSON `[{"op": int, "recipient": fp, "slot": s, "until": date, "on": bool, "off_pending": bool (optional, RR-3)}]` (slots are not secrets; tok is derived) |

All four are optional publisher-backup aliases (present → in the backup).
The drop key reaches `daal-deploy` only as a 0600 temp file
(`--drop-key-file`), never argv, a log line or a progress event.

As built (L8): `.retired` is the alias `daal.fieldtest.report.retired`
(five backup aliases in all: drop key, drop URL, report key, retired
report key, testers). The one `Ok` value that carries the drop key is
`wizard_report_inbox_script`'s script text: the script must hold the key,
as the update channel's `Code.gs` holds its write key; the page puts it
on the clipboard only.

### 7.5 Deploy-helper verbs (`daal-deploy`, L7)

| verb | in | out (stdout JSON) |
|---|---|---|
| `report-drop-keygen --out -` | — | `{"drop_key_hex": "<64 hex>"}` (L7: `--out <file>` writes it 0600, O_EXCL, and prints `{"key_path"}`) |
| `report-drop-script --drop-key-file F` | — | `{"script": "<Drop.gs with key>", "manifest": "<appsscript.json>"}` |
| `report-drop-slot --drop-key-file F [--slot S]` | — | `{"slot": S, "tok": T}` (new random slot when none given) |
| `report-drop-slot --drop-key-file F --url U --revoke S` / `--unrevoke S` | — | `{"ok": true}` or exit 1 `{"error": word}` |
| `reports-pull --url U --drop-key-file F --ping` | — | `{"ok": true}` when the pong MAC checks; exit 4 `{"error":"not_drop"}` for any other answer; exit 3 `{"error":"unreachable"}` on a network failure |
| `reports-pull --url U --drop-key-file F --out-dir D [--max 200] [--skip-ids-file S]` | — | lists, fetches every part into `D/<file id>.part` (0600), prints `{"parts":[{"id","slot","rid","i","n","size"}],"more": bool}` (Repair 1, T4: `S` is a JSON list of ≤ 20,000 file ids the Publisher already holds — neither fetched nor counted against `--max`; at most 20 list pages per call, then `more`. The wizard passes its waiting parts and pending acks, and remembers the `(slot, rid)` of every report it opened or gave up for 14 days, so a part sent again later is acked at once, never counted lost (T2). L7: `--max` is the total over all list pages, 1–2000; names that are not `<slot>.<rid>.<i>.<n>.<6>` and the reserved slot's parts are skipped and left for the sweep; a part deleted between list and fetch is skipped; a failure after at least one part prints the parts it has with `more: true` and exits 0; other failures exit 3 `unreachable` / 4 `not_drop` / 1 `{"error": word}`) |
| `reports-pull --url U --drop-key-file F --ack-ids-file I` | JSON list of file ids | `{"deleted": n}` (ids must be Drive-id shaped, else exit 2; failures as `--out-dir`) |
| `reports-pull --url U --drop-key-file F --selftest` | — | FT-G3: uploads one 64-byte random part as a phone would (anonymous body, the RESERVED slot `AAAAAAAAAAA` with its derived tok, `n = 1`), lists, fetches it, compares, deletes it; `{"ok": true}` or exit 5 `{"error": "drive"}` (exit 4 `not_drop`, exit 3 `unreachable` as `--ping`). The reserved slot is never put in a gate (the wizard refuses to make it). |
| `report-open --in F [--armored]` | the 64-hex key on stdin (as today) | v2 report JSON (unchanged) OR the bundle JSON (`"kind":"daal-fieldtest-v1"`); with `--armored`, F is text: chunks are dearmored (§8) first; several complete reports → the first, plus `"more"` count on stderr |

`publisher/deploy/reportdrop/client.go` is the one file of that package
allowlisted for `net/http` in `publisher/deploy/opsec_test.go`. The
Publisher talks to `script.google.com` directly (it is outside Iran) and
follows the one redirect. (L7: also allowlisted, as a test fake like
`e2e/fakeworld`: `publisher/deploy/reportdrop/reportdroptest`, a Go fake
of the inbox on loopback (§7.2–§7.3 rules, key read from the pasted
script); `TestReportDropFakeIsNotShipped` fails if any non-test file
imports it. An op answered `refused` (wrong key, clock off > 5 min) is
`not_drop` to every verb. `report-open --findings` on a bundle prints a
header line and the embedded network test's findings. `bind-and-sign`'s
summary gains `"field_test_gate": bool`; `users-pack-sbp`'s stdout
gains `"field_test": false`. The real `Drop.gs` is run under node with
service stand-ins by `reportdrop/drop_script_test.go`, skipped where
node is absent.)

Joining: the wizard groups parts by `(slot, rid)`; complete when every
`i` in `1..n` is present; joins in order; opens with the key loop; acks
(deletes) the parts only after a successful open. A report incomplete
for 7 days is acked and counted as lost.

### 7.6 Connecting the inbox (refusals)

`report_inbox::connect(ctx, url)` (wizard, L8; Tauri `wizard_report_inbox_connect`):

1. `normalize_base` + deployment id (`addon_google.rs` helpers).
2. **Refuse `E_INBOX_IS_UPDATE_CHANNEL`** when that deployment id equals:
   the Google account URL's (`ACCOUNT_URL_ALIAS`), any Google add-on row's
   `detail.deployment_id`, or any `appsscript` mirror URL in any relay's
   freshness mirror list.
3. `reports-pull --ping` must succeed, else `E_INBOX_NOT_DROP` (or
   `E_INBOX_UNREACHABLE` on a network failure).
4. `reports-pull --selftest` (§7.5: write, read back and delete one
   part under the reserved slot, FT-G3); else `E_INBOX_DRIVE`.

And the converse: `addon_google::account_attach`, and every
`addon_google` path that sets an `appsscript` mirror URL, refuses a URL
whose deployment id equals the connected inbox's (`E_GOOGLE_IS_INBOX`). The
screen says once: use the Google account made for Daal, never a personal
one (§10.3). The engine side never
checks this (it cannot see mirrors of other relays).

As built (L8): the update-channel ids also come from each Google add-on
row's `provider_ids["deployment_id"]`, every endpoint's public and last
published URL, and the removed refresh addresses. Other codes:
`E_INBOX_BAD_ADDRESS` (no deployment id in the pasted text),
`E_INBOX_FAILED` (any other helper failure, its word only),
`E_INBOX_NOT_CONNECTED`, `E_INBOX_NO_REPORT` (get/delete of an unknown
id), `E_INBOX_HAS_TESTERS` (disconnect refused while a test phone is on;
disconnect forgets the URL and keeps the drop key, so a reconnect needs
no new script), `E_TESTER_LIMIT` (16 slots), `E_TESTER_NO_PERSON`.
Fetching: parts that do not open with any key (not ours, not a report)
wait like incomplete ones and are dropped after the same 7 days; any
other open error stops the fetch with nothing acked.

### 7.7 Binder and pack writer

- `bind-and-sign --field-test-gate-file F` (0600 JSON
  `{"until","report_to","drop_ref","slots":[…]}`): validated per §1.3,
  written as `_field_test` into every route's `family_specific_config`.
  Absent flag: no gate (the next re-sign of a relay with no active tester
  drops it).
- `users-pack-sbpx` creds JSON gains `"field_test": {member}` (§1.2,
  `bundle.ParseFieldTestMemberJSON`, strict). Written by a NEW
  `relaypack.RewriteProfilesForRecipientWithFieldTest(sbp, params,
  secret *bundle.UpdateSecret, carriers *bundle.UpdateCarriers, member
  *bundle.FieldTestMember)` as `fieldtest/member.json`;
  `RewriteProfilesForRecipientWithMembers` keeps its signature and calls
  it with nil. Every rewrite path (all three wrappers, hence the Everyone
  file too) deletes `bundle.FieldTestMemberPath` from the INPUT first,
  so a member never rides from one file into another. Needs
  a person's audience update secret in the same creds (as carriers).
  `users-pack-sbp` (Everyone) refuses it. stdout says only
  `"field_test": true|false`. Never a flag, never printed.

---

## 8. Armored text

For messengers when the inbox is unreachable. Built from the SHORT
bundle (§3.2) sealed like any bundle (§3.8, 1 KiB padding).

Binary chunk:

```
rid (4 random bytes) ‖ (hdr (1 byte: high nibble = version 1, low nibble 0) ‖ i (1) ‖ n (1)) XOR SHA-256("daal-armor-v1-h" ‖ rid)[0:3] ‖ payload ‖ crc32c (4, Castagnoli, big-endian, over every preceding byte of the chunk as sent)
```

(L1, 2026-12-13: the 3 header bytes are masked too, so no character
position of a chunk is constant across runs; an unmasked header made
base32 character 7 of every chunk the same letter.)

- The payload stream is the sealed file WITHOUT its 6-byte `DSBR` magic,
  XOR-masked with the keystream `SHA-256("daal-armor-v1" ‖ rid ‖ be32(j))`,
  j = 0, 1, … (so neither the magic nor age's ASCII header shows as a
  constant pattern), then split into chunks of at most 2,176 payload
  bytes.
- Text: RFC 4648 base32, lowercase alphabet `a-z2-7`, no padding, in
  lines of 64 characters; a chunk is at most 3,500 characters plus line
  breaks (one Telegram message). Chunks are separated by one blank line.
  No prefix word, no app name.
- `n ≤ 4`. If the short bundle needs more, it is rebuilt with only the
  last pass; still more → `refused: too_large`.

Recognition (Publisher, `fieldtestreport.Dearmor`): split the pasted
text into paragraphs; in each, keep only `[a-z2-7]` (case-folded); a
paragraph is a chunk when it decodes, is ≥ 11 bytes, has a valid CRC
and (after unmasking the header) version nibble 1 and `1 ≤ i ≤ n ≤ 4`.
Also tried as a chunk (L1): every run of consecutive lines inside a
paragraph that hold only armor characters (a messenger's copy of several
messages puts a "Name, [date time]" line above each, with no blank line). Group by rid, order by i, require `1..n` all present
(any paste order, extra text ignored), unmask, prepend `DSBR 0x00 0x01`,
open as a sealed file.

---

## 9. Build flag

- Go build tag **`nofieldtest` is the DEFAULT for every shipped build**.
  Files: `core/fieldtest/*.go` and `core/abi/fieldtest.go` are
  `//go:build !nofieldtest`; `core/fieldtest/off.go` and
  `core/abi/fieldtest_off.go` are `//go:build nofieldtest` stubs with the
  same `abi` seams (status `{"compiled":false,"on":false}`, events
  ignored, `fieldTestOn()` false). Precisely: `core/abi/fieldtest_off.go`
  does NOT import `core/fieldtest`; `core/fieldtest/off.go` declares only
  `package fieldtest` and `const Compiled = false` (so `go vet -tags
  nofieldtest ./...` has a package to vet); every other file of
  `core/fieldtest`, L4's `upload.go` included, is `//go:build
  !nofieldtest`. Every `_test.go` that uses a symbol of the
  `!nofieldtest` files (`core/fieldtest/*_test.go`,
  `core/abi/fieldtest_test.go`, `core/abi/fieldtest_redaction_test.go`,
  any L3 test asserting the test block) carries `//go:build
  !nofieldtest` too, or vet fails. `core/abi/fieldtest_export.go` is plain
  `cshared`: the three exports exist in BOTH builds (append-only ABI;
  `check-engine-so-manifest.sh` demands every plain-cshared export).
- **Sentinel**: `core/fieldtest` defines
  `const Sentinel = "daal-fieldtest-compiled-v1"` and puts it in the
  status JSON (`"build"`), so the linker keeps it. The string exists in
  no other package and nowhere under `nofieldtest`.
- `tools/build-engine-android.sh`: `TAGS` gets `,nofieldtest` unless
  `DAAL_FIELD_TEST=1`. Likewise `./daal build` (`build/libdaalcore.so`),
  `tools/build-engine-ios.sh`, and the hand-build command that
  `tools/check-engine-so-manifest.sh` prints for `resources/` (and the
  same hint text in `src-tauri/src/lib.rs`, L5): `-tags
  cshared,nofieldtest`. `./daal test`'s engine
  (`build/test/libdaalcore.so`) is built WITHOUT `nofieldtest`, and so
  are the rig's lab client (`test-rigs/worldbox/labclient`, linked to
  `core/abi` directly) and every `go test` (the default build of the
  SOURCE has the field test; the default of every SHIPPED artefact does
  not).
- `tools/release/build-apk.sh` unsets inherited env (line ~129): it
  reads `DAAL_FIELD_TEST` BEFORE that and passes it explicitly to the
  engine step. No other variable turns it on.
- `tools/release/build-apk.sh`: with `DAAL_FIELD_TEST=1` it exports it to
  the engine build, sets `DAAL_BUILD_COMMIT=<commit>[-dirty][-test]-ft`
  (Settings shows e.g. `0.3.0 (676b630-ft)`), names the APK
  `daal-<ver>-<commit>-ft-<label>.apk`, and dies unless every
  `libdaalcore.so` in the APK contains the sentinel. WITHOUT it, it dies
  if any `libdaalcore.so` in the APK contains the sentinel.
- `./daal release-check`: fails when the sentinel is in
  `build/libdaalcore.so`, `client-shell/tauri/src-tauri/resources/libdaalcore.so`
  or any `gen/android/.../jniLibs/*/libdaalcore.so`, unless
  `DAAL_FIELD_TEST=1` (then it says so). `build/test/` is exempt.
  `EXPECTED_ABI` 72 → 75.
- CI (`.github/workflows/gate.yml`): `go vet ./...` and
  `go vet -tags nofieldtest ./...` in `core`; `go build -buildmode=c-shared
  -tags cshared,nofieldtest ./cmd/libdaalcore` and the same without
  `nofieldtest`; a check that the sentinel is absent from the first and
  present in the second.
- The Publisher side (`publisher/deploy/reportdrop`, the wizard inbox,
  the viewer) is in every build: it records nothing on any phone.
- Removal for the release: build without the opt-in (the default), stop
  marking testers. Deleting the code later = delete `core/fieldtest`, the
  `fieldtest*.go` files in `core/abi`, the hooks named in §13 L2.

---

## 10. Honest UI and every new string

### 10.1 Tester marker (L6)

While `fieldtest_status.on`: one Badge in the main screen's top line
(`ConnectionPage`) and in the Status page header (`StatusPage`
`PageHeader`): `ft.marker` "Test mode until {date}". Date in the
locale's short form (Persian digits in fa). Nothing else changes when
test mode is off: the DOM is identical to today.

### 10.2 "Copy a report" in test mode (L6)

Both buttons (`status.report`, `conn.recovery.report`) show `ft.report`
"Copy a report only the publisher can read" and call
`fieldtest_report` (trigger `person`): the armored text goes to the
clipboard (it begins with base32, never `{`). `refused` → today's
`status.report.failed` toast. Test mode off: unchanged (plaintext
diagnostics copy).

Status Details fold gains one line: `ft.queue` "{n} waiting, last sent
{time}" or `ft.queue.none` "{n} waiting, none sent yet". `last_sent` is
the start of the UTC hour the last report was delivered in (§11.1), so
{time} is that hour as a window in local time, "13 Dec 2026, 10:00–11:00",
never one clock time: a single time looked exact, did not move for later
sends in the same hour, and at a half-hour offset was up to 59 minutes
early.

NetTestPage, after a run in test mode: one line `ft.nettest.queued`
"Test mode also tries to send this to the publisher." Send stays.
(Repair 1, UI-8: the page cannot know the report was queued — the
outbox may be full, the session busy — so the line says what test mode
does, not what happened.)

Settings version line: `buildInfo.cleanCommit` accepts a trailing `-ft`.

### 10.3 Publisher (L8)

- Accounts page: a row "Reports inbox" (`pub.ft.inbox.title`) → the
  inbox screen.
- Inbox screen, not connected: `pub.ft.inbox.account_note`, button
  `pub.ft.inbox.copy_script`, field `pub.ft.inbox.url` (hint
  `pub.ft.inbox.paste_hint`), button `pub.ft.inbox.connect`; errors
  `pub.ft.inbox.err.update_channel`, `.not_drop`, `.unreachable`,
  `.drive`.
- Connected: `pub.ft.inbox.connected`, button `pub.ft.inbox.fetch`
  (`pub.ft.inbox.fetching`), result `pub.ft.inbox.got` / `pub.ft.inbox.none`;
  a list: one row per report: person name (slot → tester map; unknown
  slot → slot ref), trigger word, made time, badge
  `pub.ft.inbox.unverified` on every row; tap opens the viewer; Delete
  (existing string). Button `pub.ft.inbox.paste` opens a text field to
  paste armored chunks.
- Person row (PeopleSection), shown only when the inbox is connected: a
  switch `pub.ft.tester.toggle`; when on, the state line
  `pub.ft.tester.until`; the existing "needs a new file" badge after
  turning on. Without an inbox, or on the Test relay: nothing (no hint
  row). `TestRelaySheet` shows `pub.ft.err.has_testers` for
  `E_TEST_RELAY_HAS_TESTERS`.
- Viewer (full, `fieldTestView.ts`): header (tester, trigger, made,
  until, app, device, `pub.ft.inbox.unverified`), then sections: tries
  timeline (each pass: start, duration, verdict; each try: route ref /
  relay index / family / variant / result / phase / stop / timings,
  `after_net_test` marked), networks, app and phone (life), updates
  (ladder), network test (the v2 report with every field: target_role,
  finding variants, all signals, failures — the v2 viewer losses fixed —
  plus the test block), uploads, log. Copy as text and Save as JSON.
  **Dot-free rule kept**: every value with a `.` is shown only in the
  named fields of §3.5 rule 3, plus `app.version` and `app.engine`;
  elsewhere a dotted value is replaced by `=withheld`.
  Section titles: `pub.ft.view.tries`, `.networks`, `.life`, `.ladder`,
  `.nettest`, `.uploads`, `.log`; button `pub.ft.view.save_json`.

### 10.4 Strings (English; Persian)

Tester — `client-ui/src/i18n/en.json` / `fa.json` (L6):

| key | en | fa |
|---|---|---|
| `ft.marker` | Test mode until {date} | حالت تست تا {date} |
| `ft.report` | Copy a report only the publisher can read | کپی گزارشی که فقط ناشر می‌تواند بخواند |
| `ft.queue` | {n} waiting, last sent {time} | {n} گزارش در صف، آخرین ارسال: {time} |
| `ft.queue.none` | {n} waiting, none sent yet | {n} گزارش در صف، هنوز گزارشی فرستاده نشده |
| `ft.nettest.queued` | Test mode also tries to send this to the publisher. | در حالت تست، دال سعی می‌کند گزارش را برای ناشر هم بفرستد. |

Publisher — `client-shared/i18n/d2-extra.en.json` / `d2-extra.fa.json`,
synced to `client-ui/src/i18n/d2/` (L8):

| key | en | fa |
|---|---|---|
| `pub.ft.inbox.title` | Reports inbox | صندوق گزارش‌ها |
| `pub.ft.inbox.account_note` | Use the Google account made for Daal, not a personal one. | از حساب Google مخصوص دال استفاده کنید، نه حساب شخصی‌تان. |
| `pub.ft.inbox.copy_script` | Copy the script | کپی اسکریپت |
| `pub.ft.inbox.url` | Inbox address | آدرس صندوق |
| `pub.ft.inbox.paste_hint` | Paste the web app address | آدرس Web app را اینجا بچسبانید |
| `pub.ft.inbox.connect` | Connect | اتصال |
| `pub.ft.inbox.connected` | Inbox connected | صندوق وصل است |
| `pub.ft.inbox.fetch` | Get new reports | دریافت گزارش‌های تازه |
| `pub.ft.inbox.fetching` | Getting reports… | در حال دریافت گزارش‌ها… |
| `pub.ft.inbox.got` | {n} new reports | {n} گزارش تازه |
| `pub.ft.inbox.none` | No new reports. | گزارش تازه‌ای نیست. |
| `pub.ft.inbox.unverified` | Sender not verified | فرستنده تأیید نشده |
| `pub.ft.inbox.paste` | Paste a report | چسباندن گزارش |
| `pub.ft.inbox.err.update_channel` | This is the update channel's script. Add the inbox as a new project. | این اسکریپتِ به‌روزرسانی است. صندوق را در پروژه‌ای تازه بسازید. |
| `pub.ft.inbox.err.not_drop` | This address is not the inbox script. | این آدرسِ اسکریپت صندوق نیست. |
| `pub.ft.inbox.err.unreachable` | Could not reach the inbox. | به صندوق وصل نشد. |
| `pub.ft.inbox.err.drive` | The script could not save a file. | اسکریپت نتوانست فایلی ذخیره کند. |
| `pub.ft.err.has_testers` | This relay has test phones. Use another relay. | این رله گوشی تست دارد. رلهٔ دیگری انتخاب کنید. |
| `pub.ft.tester.toggle` | Test phone | گوشی تست |
| `pub.ft.tester.until` | Test until {date} | تست تا {date} |
| `pub.ft.view.tries` | Tries | تلاش‌های اتصال |
| `pub.ft.view.networks` | Networks | شبکه‌ها |
| `pub.ft.view.life` | App and phone | برنامه و گوشی |
| `pub.ft.view.ladder` | Updates | به‌روزرسانی‌ها |
| `pub.ft.view.nettest` | Network test | تست شبکه |
| `pub.ft.view.uploads` | Sending | ارسال گزارش‌ها |
| `pub.ft.view.log` | Log | لاگ |
| `pub.ft.view.save_json` | Save as JSON | ذخیره به‌صورت JSON |
| `pub.ft.view.copy_json` | Copy as JSON | کپی به‌صورت JSON |
| `pub.ft.inbox.copy_manifest` | Copy appsscript.json | کپی appsscript.json |
| `pub.ft.tester.ended` | Test ended {date} | تست در {date} تمام شد |
| `pub.ft.tester.off_unfinished` | Not fully off yet. | هنوز کامل خاموش نشده. |
| `pub.ft.tester.err.limit` | A relay can have at most 16 test phones. | هر رله حداکثر ۱۶ گوشی تست می‌تواند داشته باشد. |
| `pub.ft.tester.err.no_inbox` | Connect the reports inbox first. | اول صندوق گزارش‌ها را وصل کنید. |
| `pub.addons.err.E_GOOGLE_IS_INBOX` | This is the reports inbox's script, not the update channel's. | این اسکریپتِ صندوق گزارش‌هاست، نه به‌روزرسانی. |

Repair 1 (UI-2, UI-3, UI-6, UI-7, UI-9): the inbox setup copies the
script and `appsscript.json` (two buttons). The Test phone switch: OFF
whose revoke did not reach the inbox (`TesterSet.revoke_sent` false) or
whose new pack did not reach its refresh places
(`TesterSet.refresh_note_problem` ≠ "", the word of
`PackResigned.refresh_note_problem_code`; "" also when the relay has
nowhere to publish) shows `pub.ft.tester.off_unfinished` and Try again
(`set(…, false)` again), never plain off (Repair 2, RR-3: the wizard
keeps it with the tester list — `off_pending` on the person's entries,
set by an off that did not finish, cleared by one that did or by
turning them on — and `Tester.off_pending` rebuilds it after a reload
or a restart); a person whose last test
ended by its date shows `pub.ft.tester.ended`; a refusal of the switch
is its own line (`E_TESTER_LIMIT`, `E_INBOX_NOT_CONNECTED`, the inbox
words, else the shared failure text). "Save as JSON" is "Copy as JSON"
on Android (a blob download goes nowhere in its WebView). A v2 network
test report opened in the viewer keeps every closed field
(`net.*`, `app.*`, `run.*`, `country_hint`, `carrier_class`) under
Details; `probe.app.build` and `probe.app.targets_list_version` are
named (dot-free rule) fields.

L6 lists ALL of these (both tables) in `docs/fable-farsi-review.md`
under `## Field test` as drafts needing Fable review. Every key passes
`tools/check-screen-text.mjs` (≤ 14 visible words) without a budget
change.

---

## 11. ABI

### 11.1 New engine exports (`core/abi/fieldtest_export.go`, plain `cshared`, both builds)

| symbol | signature | in / out |
|---|---|---|
| `engine_fieldtest_status` | `(void *out, int out_len) -> int` | `{"compiled": bool, "on": bool, "until": "YYYY-MM-DD"\|"", "queued": int, "sent": int (delivered, last 14 days), "last_sent": hour bucket\|"", "last_try": "ok"\|"failed"\|"skipped"\|"", "build": Sentinel\|""}`; `nofieldtest`: `{"compiled":false,"on":false}`. -1: not initialised. |
| `engine_fieldtest_event` | `(const char *json) -> int` | one host event (§11.3), ≤ 4 KiB. 0 recorded; 1 ignored (off or not compiled); -1 malformed, unknown kind, or not initialised. |
| `engine_fieldtest_report` | `(const char *trigger, void *out, int out_len) -> int` | trigger must be `"person"`. `{"queued": bool, "armor": "<text>", "chunks": int}` or `{"refused": "off"\|"busy"\|"too_large"\|"error"}`. -1: not initialised or another trigger. |

Out buffers: `engine_fieldtest_report` has side effects (it queues a
bundle), so it never truncates and is never called twice to size the
buffer. Hosts pass `FIELDTEST_REPORT_OUT_MAX = 65536` bytes (armor is
≤ 4 × ~3,600 characters). When the body does not fit (`len ≥ out_len`)
or `out` is null, it returns -2 and writes nothing; the armor stays
cached, and a call within 2 minutes returns the SAME armor without
queuing again (§4.1 `person`). The other two use today's `copyOut`.
Tauri runs `fieldtest_report` on the blocking pool (building and sealing
takes up to ~1 s on an old phone), never on the UI thread.

`engine_export_diagnostics` widens (JSON-additive) with
`"field_test": {"compiled": bool, "on": bool, "until": "…", "queued": int}`.

`secretHandlingCalls` (`core/abi/export_errors.go`) gains
`engine_standby_key` (existing gap), `engine_fieldtest_event` and
`engine_fieldtest_report`.

Ledger (`specs/engine-abi-v1.md`, L2): release surface 72 → 75, source
75 → 78; `EXPECTED_ABI` in `./daal` → 75 (L9). `engine_version` is not
changed: hosts look the symbols up lazily (`Option`).

### 11.2 Go seams between lanes (fixed signatures)

`package abi` (L2 defines in `fieldtest.go` and `fieldtest_off.go`; L3
calls from `fieldprobe.go`):

```go
func fieldTestOn() bool
func fieldTestQuiesce()                                        // cancel an upload in flight; returns within 2 s
func fieldTestMemberRoutes() map[string]bool                   // route ids holding a member that passes §1.1 rules 3-5
func fieldTestNetTestDone(r *fieldreport.Report, netKind string) // queue the network_test bundle
func fieldTestLogLine(line string)                             // a Scrubbed per-step line into fieldtest-ring:log; never emitLog/logcat (§2.4)
```

`package bootstrap` (L4): `OpenAppsScriptPost`, `(*PostSession).Post`,
`(*PostSession).Close`, `PostAppsScript`, `PostTrace`,
`AppsScriptPostMaxBody = 48<<10`, `AppsScriptAnswerMax = 4<<10` (§6.2).
As built (L4): `PostAppsScript(...) (answer []byte, traces []PostTrace, err error)`
(one trace per connection made); `PostTrace{Fronted, Dial, DialMs, TLS,
TLSMs, HTTP, Redirect, Ms}` with the §5.5 Leg words (`TLS: alert` is
every TLS failure that is not eof/reset/timeout/cert/alpn); also
`PostNetworkFailure(err) bool` (the "network failure" of §6.2: a plain
attempt may follow), `AppsScriptExecURLOK(u) bool` (the exact
`/macros/s/<id>/exec` shape, no query), `ErrFlowStalled` (§6.1),
`ErrPostSessionBroken` (a session whose request failed takes no more).

`package fieldtest` (`core/fieldtest/upload.go`, L4; L2 implements the
interfaces and drives it):

```go
type DropTarget struct{ URL, Slot, Tok string }
type Part struct{ RID string; I, N int; Data []byte }
type Queue interface {
    Due(maxParts, maxBytes int) []Part
    Acked(rid string, i int)
    Drop(rid, why string)
    Revoked()
    NoteAttempt(at time.Time)                 // persisted (fieldtest-state)
    AttemptsSince(t time.Time) int            // for the 6/h, 48/day limits
}
type Route struct { Dialer bootstrap.Dialer; Path string; Conns int } // Path: tunnel|direct|recovery; Dialer is the GUARDED dialer of §5.2 (L2 builds it)
type Env interface {
    Route() (Route, string)               // "" or a skip reason (§5.2: lifeline_strict, tunnel_required, quiet words)
    Facts() (netKind string, validated *bool)
}
type Leg struct { … }    // §5.5
type Attempt struct { … } // §5.5, JSON tags as the Upload record
func NewUploader(env Env, q Queue, t DropTarget, rec func(Attempt)) *Uploader
func (u *Uploader) Start()
func (u *Uploader) Stop()
func (u *Uploader) Kick(after time.Duration)
func (u *Uploader) RunOnce(ctx context.Context, r Route) Attempt // the recovery-window slot
```

As built (L4), binding on L2:

- `type Leg = fieldtestreport.Leg` and `type Attempt = fieldtestreport.Upload`
  (aliases: a record is stored as it is). `Part.I` is 1-based (the body's
  `i`, `1..N`).
- The uploader sends parts in exactly `Due`'s order and cuts whatever
  `Due` returns to 16 parts / 512 KiB: the §5.3 order (`reconnected`
  first, then oldest, index order) is `Due`'s to give.
- `Env.Route()` is called on EVERY wake (kick, backoff timer, the 5-minute
  tick), before the backoff and limit checks, so L2 may re-evaluate §1.5
  there. A `skipped` record (Env's reason, or `limit`, or `no_route` for
  a Route without dialer/budget/path) is written at most once per 10
  min and only while something is due.
- Answer words besides §7.2's: `tunnel_required` (a guarded dial
  refused; that leg's `dial` is `local_blocked`; no backoff),
  `network`, `timeout`, `http` (a non-200 status, in the leg's `http`),
  `too_long` (answer > 4 KiB), `bad_answer` (not the inbox JSON),
  `redirect` (a refused or second redirect; Repair 1, T6), `drive` (the
  inbox's own word, recorded as itself; Repair 1, T6),
  `cancelled` (Stop, Quiesce or the caller's context; no backoff).
- `RunOnce` checks the backoff and the 6/h, 48/day limits itself, never
  waits for a running attempt, and returns an UNRECORDED `skipped`
  Attempt (`why`: stopped, budget, backoff, limit, busy, nothing_due,
  internal) when it made none; an attempt it made is recorded through
  `rec`. Its context is also cancelled by `Stop`.
- `revoked`: `Queue.Revoked()` runs on its own goroutine (so it may call
  `Stop`), and the uploader sends nothing more.
- Extra methods: `Quiesce()` (cancel the attempt in flight, wait ≤ 2 s;
  for `fieldTestQuiesce`), `OnPanic(func())` (called once if an uploader
  goroutine panics; the uploader is inert after it; L2 turns test mode
  off there, §3.10), `SetFrontOptions(bootstrap.FrontOptions)` (tests,
  rig). `rec` must return at once; a `Stop`/`Quiesce` from inside `rec`
  does not wait. `Stop` waits ≤ 3 s; `Start` after `Stop` does nothing
  (make a new Uploader per ON period).

`package bundle` (L1): `FieldTestMemberPath`, `FieldTestGateKey`,
`FieldTestMaxDays = 60`, `FieldTestMember`, `FieldTestGate`,
`ParseFieldTestMemberJSON`, `MarshalFieldTestMember`,
`ReadFieldTestMember`, `FieldTestMemberStoreKey`,
`FieldTestGateFromEngineConfig(engineConfigJSON string) (*FieldTestGate, error)`,
`MarshalFieldTestGate`, `FieldTestDropRef`, `FieldTestSlotRef`,
`FieldTestDropURLOK`, `FieldTestSlotOK`, `FieldTestDropToken`,
`(*FieldTestMember).Check(g *FieldTestGate, signedAt, now time.Time) (until time.Time, ok bool, why string)`
(`why` ∈ no_member, no_gate, report_to, drop_ref, slot, signed_at,
gate_too_long, too_far, expired; rule 7 is the engine's). Also (L1):
`FieldTestDropToken(dropKey []byte, slot string) string`,
`ParseFieldTestGateJSON` (the signed form: sorted slots),
`(*FieldTestMember).Matches(g) bool` (§1.1 rule 5 alone; core/trust uses
it), `(*FieldTestMember).Validate`, `(*FieldTestGate).Validate` (shape,
16 distinct; order is not required of a struct, `MarshalFieldTestGate`
sorts), `FieldTestReservedSlot`, `FieldTestGateSlots`, `FieldTestVersion`,
errors `ErrNoFieldTestMember`, `ErrFieldTestMemberMalformed`,
`ErrNoFieldTestGate`, `ErrFieldTestGateMalformed`.

`package fieldtestreport` (L1): `Kind`, `Bundle` and section types,
`(*Bundle).Validate(deny []string) error`, `Marshal`, `Parse`,
`Seal(b *Bundle, reportTo string, short bool) ([]byte, error)`,
`Open(sealed []byte, priv [32]byte) (v2 *fieldreport.Report, b *Bundle, err error)`,
`SplitParts`, `JoinParts`, `Armor(sealed []byte) (string, int, error)`,
`Dearmor(text string) ([][]byte, error)`, constants `MaxSealed`,
`MaxPlain`, `PartMax`, `ArmorChunkChars`, `MaxArmorChunks`; golden
vectors in `bundle/go/fieldtestreport/testdata/` (a full bundle, a short
bundle, its armor, the key) for L7 and L8 tests.
Also (L1): `(*Bundle).Marshal()` (a method); `(*Bundle).Sanitize(deny)
error` (the §3.5 builder recovery: `=held`, `=withheld`, log lines
dropped, diagnostics nulled; returns only a rule-1 error);
`SealFit(b, reportTo, short)` (Seal after the §3.4 cuts, counted in
`b.Cut`; `ErrTooLarge` when nothing more can be cut);
`*ValidateError{Path, Rule}` (wraps `ErrInvalid`); `ErrTooLarge`,
`ErrFrame`, `ErrNoArmor`, `ErrArmorIncomplete`; `JoinIndexed([]IndexedPart)`
(parts in any order, duplicates allowed); builder helpers `Time`,
`TimeFormat`, `NewReportID`, `PackRef`, `RouteRef`, `NormLabel`, `Cap`;
`MarkerHeld`, `MarkerWithheld`; `MaxPlainShort`, `MaxShortSealed`,
`ArmorPayloadMax`, `PadFull`, `PadShort`, the array caps. Life entries
are `Life{At, Kind, <one kind pointer>}` with custom JSON (flat on the
wire).

`package fieldreport` (L3): `TestBlock` and its types; `Report.Test`.

`package engine` (L2): `SetLogSink(f func(level int, line string)) (restore func())`.

`package refresh` (L2): `SetLadderObserver(f func(LadderEvent))`, called
from `recordLadder` (ladder.go) and the walk end (relaypack_refresh.go);
nil by default; the call is a non-blocking hand-off (§3.10).
`RelayPackResult.GoogleConns` (an `int` tagged `json:"-"`: the walk's connections to
Google's front, mirrors and ladder; never in an ABI JSON) for §5.2.

### 11.3 Host events (Kotlin → `DaalCoreBridge.fieldTestEvent(json): Int` → JNI → `engine_fieldtest_event`)

Kotlin asks `fieldtest_status` once per process start (and after
`ensureEngine`); when `compiled` is false it never sends. When `compiled`
it sends `process_start` always and the others only while `on` (cached,
asked again every 10 min while a field-test engine runs, and on VPN start). Every field is a closed word, a
bounded number, or a bounded label; unknown kinds or words → -1.

| kind | fields |
|---|---|
| `process_start` | (the app is ONE process: no `android:process` in the manifest, so there is no `process` field) `exit`: `{"reason": word, "status": int, "at": time}` from the newest record whose `processName` is the package name among `ActivityManager.getHistoricalProcessExitReasons(pkg, 0, 16)` (API ≥ 30; else, or when no record is the app's own, `{"reason":"unknown"}`; WebView's sandboxed renderer dies just after the app and is never taken: `vpn/LastExit.kt`); reason words: unknown, exit_self, signaled, low_memory, crash, crash_native, anr, init_failure, permission_change, excessive_resource, user_requested, user_stopped, dependency_died, other, freezer, package_state_change, package_updated; the free-text description is NOT sent; `vpn_wanted`: bool (StayOnStore); `vpn_running`: bool; `sdk`, `release`, `maker`, `model`, `low_ram` (§3.3); `resent`: bool, optional, never null (2026-12-15: the same process's event sent again when test mode comes on after it started; the engine takes `device` from it and nothing else: no Life entry, no `restart`) |
| `vpn` | `what`: start\|established\|stop\|revoke\|establish_failed (the service), consent_asked\|consent_blocked\|consent_denied\|start_failed (the plugin's VPN permission step, 2026-12-15: another app's Always-on VPN closes Android's permission screen unseen; `vpn/ConsentVerdict.kt` judges blocked vs denied; gen 0, origin user); `gen`: int; `origin`: user\|stay_on\|boot\|always_on\|watchdog\|reconnect\|other; `why`: word ≤ 32; `retry`: int; permission step only, optional and never null: `elapsed_ms`: int ≥ 0 (asking to answer), `other_vpn`: bool (another app's VPN up; never its name) |
| `watchdog` | `decision`: restart\|skip\|ok; `why`: word ≤ 32 |
| `power` | `power_save`, `idle`, `battery_exempt`: bool; `data_saver`: enabled\|whitelisted\|disabled; `always_on`, `lockdown`: bool? (VpnService, API ≥ 29); `charging`: bool?; `battery_pct`: int? |
| `net` | `type`: wifi\|cellular\|ethernet\|vpn\|none; `validated`, `metered`, `roaming`, `captive`, `ipv6`: bool?; `sim_mccmnc`; `sim_operator`, `net_operator` (≤ 32 labels; `TelephonyManager.getSimOperatorName`/`getNetworkOperatorName`, no new permission); `dns`: ≤ 4 IP literals (`LinkProperties.getDnsServers`); `private_dns`: off\|opportunistic\|strict; `private_dns_name`: hostname ≤ 64; `other_vpn`: bool, optional, never null (a VPN network that is not Daal's is up; never its name or address) |

Sent from: `DaalVpnService`/`StartSequence` (vpn), `StayOnJob` (watchdog),
`NetworkWatch` (net, on every capability/link change), the plugin's
process start (process_start, power). `FieldTestFacts.kt` builds the JSON.
Nothing new goes to logcat (closed words only, as today).

As built (L5): the event is ONE flat JSON object, `{"kind": <kind>,
…fields}`; nullable `bool?`/`int?` members are sent as `null` when
unknown, never left out (except `private_dns`/`private_dns_name` below
API 28, and `exit.status`/`exit.at` below API 30). The status is read
through a second JNI call, `DaalCoreBridge.fieldTestStatus(): String?`
(null = engine not up yet; `{"compiled":false,"on":false}` from a library
without the export). The `net` hook sits in `DaalVpnService`'s network
callback (the one that feeds `NetworkWatch`; `NetworkWatch` itself stays
pure JVM), settled 2 s, the same facts sent once (once = the engine
answered 0; an answer of 1 or -1 does not count); transports other than
wifi/cellular/ethernet are not reported. The facts are sent again, for
the network that callback last named while the service still watches
(cleared when it stops; else the default network when it is not a VPN,
else the best usable one, validated first: `NetResend.pick`), when test mode
comes on in a running process (seen at a status ask, including the
10-min one) and at every engine start (`process_start`, `ensureEngine`):
the engine's session may be new and hold none (`vpn/NetResend.kt`; the
engine drops a repeat). `process_start` is built once per process
and kept: each time test mode comes on after its first send was answered
(0, or 1 = ignored while off), it is sent again with `"resent": true`,
then a `power` record (`vpn/StartResend.kt`; field finding 2026-12-15:
a session that began mid-process had an empty device block). `power`
goes with `process_start` and with every `vpn` `start`, only while on. `vpn`
`origin`: a service retry → `reconnect`, the person → `user`, a restore
(boot/update receiver or watchdog job) → `stay_on`, a system start →
`always_on` when Daal is the Always-on VPN else `other`; a stop by the
person → `user`, revoke/destroy → `other`. `why` words: `action_start`,
`join_hold`, `restore`, `system_start`, `retry`, `network_back`,
`action_stop`, `on_revoke`, `on_destroy`, `tun`, `disallow_self`,
`establish_null`, `set_tun_fd`, `other`. Watchdog `why`: the act
(`nothing`, `start`, `notify`, `cancel`) or `start_refused_<outcome>`.
Events made while the engine is not up are held (≤ 16, ≤ 10 min) and
asked again at 2 s … 5 min, then dropped. The native side
(`daal_desktop_core::engine::fieldtest_event_check`) refuses any member
not listed above, any word outside its set, labels outside
`[A-Za-z0-9 _+-]`, and IPs with a zone before the engine sees them.

### 11.4 Tauri commands (L5 registers all in `src-tauri/src/lib.rs`)

Engine: `fieldtest_status() -> String`, `fieldtest_report() -> String`
(trigger `person`).

Wizard (L8 implements in `daal-wizard`; L5 writes the thin wrappers in
`src-tauri/src/lib.rs`, each an `async fn` running
`on_blocking_pool(...)` inside `cmdlog::result("<name>", ...)` like
`wizard_report_open`, and registers them in `generate_handler!`; L8's
`wizardCommands.ts` invokes them with EXACTLY these names and these
camelCase argument objects):

| Tauri command (JS args) | wizard function |
|---|---|
| `wizard_report_inbox_status` `{}` | `report_inbox::status(ctx) -> Result<InboxStatus>` |
| `wizard_report_inbox_script` `{}` | `report_inbox::script(ctx) -> Result<InboxScript>` (makes the drop key if absent) |
| `wizard_report_inbox_connect` `{ url }` | `report_inbox::connect(ctx, &str) -> Result<InboxStatus>` |
| `wizard_report_inbox_disconnect` `{}` | `report_inbox::disconnect(ctx) -> Result<()>` |
| `wizard_report_inbox_fetch` `{}` | `report_inbox::fetch(ctx) -> Result<FetchResult>` |
| `wizard_report_inbox_list` `{}` | `report_inbox::list(ctx) -> Result<Vec<InboxItem>>` |
| `wizard_report_inbox_get` `{ id }` | `report_inbox::get(ctx, &str) -> Result<String>` |
| `wizard_report_inbox_delete` `{ id }` | `report_inbox::delete(ctx, &str) -> Result<()>` |
| `wizard_report_open_text` `{ text }` | `report_key::open_report_text(ctx, &str) -> Result<String>` |
| `wizard_fieldtest_testers` `{}` | `fieldtest_testers::list(ctx) -> Result<Vec<Tester>>` |
| `wizard_fieldtest_tester_set` `{ operatorId, recipient, on }` | `fieldtest_testers::set(ctx, i64, &str, bool) -> Result<TesterSet>` |

All types `Serialize`; error codes as `coded(...)`. L8 lands these
signatures (returning an error) in its first chunk so L5 compiles. No
error text and no `Ok` value of these commands carries the drop key or a
tok (`cmdlog` logs only errors, scrubbed, but the rule is the
wizard's). `node tools/check-plumbing.mjs` must stay green: every new
`#[tauri::command]` registered and invoked from `client-ui`; the three
engine exports dlsym'd (as `Option`) in `daal-desktop-core/src/engine.rs`
(`engine_fieldtest_event` is reached by the JNI path in lib.rs, not by
`commands.rs`).

Decrypted reports are kept in the wizard state dir
(`<state>/fieldtest-reports/<report_id>.json`, 0600) until the owner
deletes them; `report_inbox::list` reads that folder plus a small index.

As built (L8): a report opened from pasted text is kept in the same
folder (`InboxItem.source` = `"paste"`), so it is in the list. The JS
type `RecipientSummary` gains `operator_id` (Rust `recipient_book`), so
the person row's switch knows its relay without a new prop from the
page. "Save as JSON" hands the JSON to the webview as a download (no
shell command exists for it in this table).

---

## 12. Spec reversals (test mode only)

`specs/field-probe-v1.md`, `specs/field-probe-v2.md` ("never opens a
socket to send the report") and the CC.6 privacy invariants
(`specs/engine-abi-v1.md`, `specs/desktop-architecture-v1.md`) each carry
a TEST-MODE-ONLY exception paragraph pointing here. Release builds
(`nofieldtest`, the default) keep every original sentence as written; a
reviewer must not "fix" the upload away in a field-test build, nor widen
it to a release build.

---

## 13. Lanes

Paths of different lanes do not overlap (this spec excepted). "Stub
first": a lane whose symbols another lane calls (§11.2, §11.4) lands
those exact signatures in its first chunk.

### L1 bundle-schema-seal-armor-member

Paths: `bundle/go/fieldtestreport/**` (new); `bundle/go/bundle/fieldtest.go`
(new), `bundle/go/bundle/fieldtest_test.go` (new),
`bundle/go/bundle/family_config.go`; `bundle/go/importer/importer.go`,
`bundle/go/importer/fieldtest_member_test.go` (new);
`core/trust/state.go`, `core/trust/fieldtest_member_test.go` (new);
`core/routestore/delete.go`; `specs/sealed-report-v1.md`,
`specs/relaypack-v1.md`.

Work: §1.2, §1.3 (types, parse, refs, token, Check), §3 (types, strict
Parse, Validate, truncation helpers), §3.8 seal/open, §4.4 parts, §8
armor; importer member plumbing; trust save/delete; route delete; spec
sections (sealed-report: the `0x00DFT` frame; relaypack: `_field_test`).

Tests (`tools/heavy.sh go test ./bundle/go/fieldtestreport/ ./bundle/go/bundle/ ./bundle/go/importer/`,
then `./core/trust/ ./core/routestore/`): seal/open round trip, gzip
bomb, oversize, padding not zero refused; every secret shape of §3.5
refused; IP/host outside named fields refused, inside allowed; deny-set
hit refused; armor split/join shuffled, a corrupted chunk ignored, a
missing chunk refused, the text has no constant prefix across two runs;
member strict set, Everyone-style absence, malformed = absent; gate
until > signed+60 d refused by Check; Check with slot not listed /
report_to differs / drop ref differs → not ok; a gate whose `slots` is
not exactly 16 refused; old rules import a gated pack unchanged; a
refreshed skeleton never sets a member EVEN when the fetched archive
carries `fieldtest/member.json`; an older-`until` member does not replace
a held valid one, a valid one replaces a held one that fails rule 5;
`PerRouteSecretKeys` covers `fieldtest-member:` (the coverage test stays
green) and route delete removes it; markers `=held`/`=withheld` pass
Validate; a Validate error text never contains the offending value or a
deny entry; golden vectors written.

### L2 engine-recorder-outbox-uploader

Paths: `core/fieldtest/**` except `upload.go` and `upload_test.go`;
`core/abi/fieldtest.go`, `core/abi/fieldtest_off.go`,
`core/abi/fieldtest_export.go`, `core/abi/fieldtest_test.go` (all new);
`core/abi/connect_race.go`, `core/abi/connect_auto.go`,
`core/abi/connect_auto_verdict.go`, `core/abi/relaypack_recover.go`,
`core/abi/standby.go`, `core/abi/abi.go`, `core/abi/export_errors.go`,
`core/abi/network_facts.go`; `core/refresh/ladder.go`,
`core/refresh/relaypack_refresh.go` (walk-end observer call and
`RelayPackResult.GoogleConns`, nothing else); `core/engine/log.go`;
`specs/engine-abi-v1.md` (ledger and a field-test section).

Work: §1.1/§1.5 predicate and OFF wipe; §3.6 rings and flush; §3.7 sink;
hooks (pass end incl. the no-candidate path, try records, network facts
changes, ladder observer, standby accepted count, recovery walks, the
recovery-window upload slot); §4 triggers/caps/builder/outbox (deny set
built from held routes); §5.1–§5.2 Env/Queue implementations and the
uploader's lifecycle; §11.1 exports and diagnostics block; §11.2 abi
seams; `nofieldtest` stubs including the leftover wipe; Sentinel.

Tests (`tools/heavy.sh go test ./core/fieldtest/`, then
`./core/abi/ -run 'FieldTest|Auto|Diagnostics|Standby|Recover'`, then
`go vet -tags nofieldtest ./core/...`): rings survive store close/reopen;
a second `all_cooling_down` pass does not erase the first; the
no-candidate pass is recorded; recorder is a no-op and rings are wiped
when the member, the gate, the slot ref or the date fails; a refreshed
pack without the slot turns it off; outbox wiped and nothing uploaded
after OFF; coalescing (20 min, reconnected once, restart 30 min, daily);
truncation order; uploader path selection: route active and inlet
cleared → no dial; recovery window → only the RunOnce slot with the
remaining budget, and none after a walk that applied a pack, none after
the person's button walk, a disconnect during the slot cancels it;
lifeline-strict → no attempt of any kind; a route that becomes active
mid-attempt makes the next direct dial refuse; no attempt during a pass
or a test or within 30 s after; the 6/h and 48/day limits survive a
restart; a recorder that blocks forever does not delay a pass verdict; a
panicking hook leaves connect working and test mode off; an operator
name with dots becomes a label without dots and a bundle is still made;
`go vet -tags nofieldtest` green; `diagnostics_redaction_test` stays
green with test mode off.

### L3 networktest-test-block

Paths: `core/fieldprobe/**`; `core/abi/fieldprobe.go`,
`core/abi/fieldprobe_test.go`; `bundle/go/fieldreport/**`;
`test-rigs/field-probe/sample-report-v2-test.json` (new);
`specs/field-probe-v2.md`.

Work: §3.9 TestBlock (types, strict parse, validation, the B6 curve, the
trace kept, raw answers, side-probe obs with scrubbed msg, per-probe
timings, `relay_hellos`, `stage_c`); §2.2 refusal; §2.4 two histories and
relaxed numbers only in test mode; result storage unchanged; `Env.Log`
in test mode per §2.4 (Scrub, `test.log`, `fieldTestLogLine`, never
`emitLog`); `fieldTestQuiesce()` before a run;
`fieldTestNetTestDone` at the end; the log line's classification agrees
with the reclassified result; field-probe-v2 spec section for the test
block, and its test-mode exception paragraph (already added) reworded
from "the run allowance and the result storage change" to "the run
allowance changes" (§2.4 here).

Tests (`tools/heavy.sh go test ./core/fieldprobe/ ./bundle/go/fieldreport/`,
then `./core/abi/ -run FieldProbe`): `TestPrivacy_ReportCarriesNoAddressNameOrID`
green with test mode off; the test block only with test mode and it
carries the trace IP and raw answers in the loopback world but no relay
address; strict parse refuses unknown members inside `test`; relaxed
allowance only with test mode; C skipped by the C history;
`test_relay_shared` for a Test relay holding a member or sharing its
pack; with test mode on, no per-step line reaches the engine log (a
`SetLogTapForTest` tap sees none); a report without `test` is
byte-identical to today's.

### L4 transport-google-post

Paths: `core/bootstrap/h2mini.go`, `core/bootstrap/front.go`,
`core/bootstrap/front_post.go` (new), `core/bootstrap/front_post_test.go`
(new), `core/bootstrap/h2mini_flow_test.go` (new);
`core/fieldtest/upload.go`, `core/fieldtest/upload_test.go`.

Work: §6.1 POST and flow control; §6.2 sessions, redirect, bounded
answer, plain fallback, ≤ 2 connections; §5.3–§5.5 the Uploader (attempt
shape, ordering, limits, answers, backoff, Attempt records) against the
§11.2 interfaces.

Tests (`tools/heavy.sh go test ./core/bootstrap/`, then
`./core/fieldtest/ -run Upload`): fake front (front_test.go pattern):
a POST lands and the 302 is followed once as GET on the same
connection; a second redirect and a foreign host refused; non-h2 refused;
a server with a 16 KiB initial window and late WINDOW_UPDATE gets the
whole body; a stalled window errors in 10 s; an early 413 stops the
send; answers > 4 KiB error; network failure → one plain attempt, an
HTTP answer → none; uploader: quota/full keep the report and wait 60
min; revoked calls `Queue.Revoked`; parts ordering with reconnected
first; 6/hour; `core/opsec_test.go` green.

### L5 android-rust-host-facts

Paths: `client-shell/tauri/plugins/daal-platform/android/src/main/java/org/daal/desktop/platform/FieldTestFacts.kt`
(new), `.../platform/DaalCoreBridge.kt`, `.../platform/DaalPlatformPlugin.kt`;
`.../vpn/DaalVpnService.kt`, `.../vpn/StartSequence.kt`,
`.../vpn/StayOnJob.kt`, `.../vpn/NetworkWatch.kt`;
`client-shell/tauri/daal-desktop-core/src/engine.rs`,
`client-shell/tauri/daal-desktop-core/src/commands.rs`;
`client-shell/tauri/src-tauri/src/lib.rs`.

Work: §11.3 events (Kotlin builds, JNI `fieldTestEvent` in lib.rs, the
status cache); `Option` symbol lookups for the three exports; commands
`fieldtest_status`, `fieldtest_report` (blocking pool, 64 KiB buffer,
§11.1); the `wizard_*` command wrappers of §11.4; the hand-build hint in
lib.rs gets `-tags cshared,nofieldtest` (§9).

Tests: Rust unit tests (event refused shape, closed kinds; commands with
a missing symbol answer a clear error); `daal-desktop-core`
`tests/command_logging.rs` (every new command goes through `cmdlog`);
`node tools/check-plumbing.mjs`; Android lib `cargo check` (the
NDK recipe in the wave brief); then alone: gradle `compileDebugKotlin`
for daal-platform with `--no-daemon` (one heavy job; stop nothing you
did not start).

### L6 tester-ui

Paths: `client-ui/src/d2pages/StatusPage.tsx`,
`client-ui/src/d2pages/ConnectionPage.tsx`,
`client-ui/src/components/NetTestPage.tsx`,
`client-ui/src/components/NetTestPage.test.tsx`,
`client-ui/src/lib/fieldTest.ts` (new), `client-ui/src/lib/fieldTest.test.ts` (new),
`client-ui/src/lib/buildInfo.ts`, `client-ui/src/lib/buildInfo.test.ts`,
`client-ui/src/contract/D2Contract.ts`, `client-ui/src/backends/tauri.ts`,
`client-ui/src/backends/harness.ts`, `client-ui/src/i18n/en.json`,
`client-ui/src/i18n/fa.json`, `docs/fable-farsi-review.md`,
`tools/screen-text-budget.json` (only if a check demands it; it should not).

Work: §10.1, §10.2, the strings of §10.4 table 1, the Fable list (both
tables).

Tests (`tools/heavy.sh` vitest for the touched files): test mode off
renders the same DOM as today; on: the marker with a localized date, the
button text, the clipboard gets the harness's fixed armor (no `{`, no
`daal`); the
queue line; NetTestPage line; `cleanCommit` accepts `-ft`;
`node tools/check-screen-text.mjs`, `tools/check-hardcoded-strings.sh`,
`node tools/check-plumbing.mjs`.

### L7 publisher-inbox-deploy-helper

Paths: `publisher/deploy/reportdrop/**` (new: `Drop.gs`,
`appsscript.json`, `embed.go`, `token.go`, `ops.go`, `client.go`,
`*_test.go`); `publisher/deploy/opsec_test.go`;
`publisher/deploy/relaypack/binder.go`,
`publisher/deploy/relaypack/binder_fieldtest_test.go` (new),
`publisher/deploy/relaypack/client_pack.go`;
`publisher/deploy/cli/cli.go`, `publisher/deploy/cli/cli_report.go`,
`publisher/deploy/cli/cli_reportdrop.go` (new),
`publisher/deploy/cli/cli_reportdrop_test.go` (new),
`publisher/deploy/cli/cli_users_pack.go`,
`publisher/deploy/cli/cli_users_pack_fieldtest.go` (new),
`publisher/deploy/cli/cli_users_pack_fieldtest_test.go` (new).

Work: §7.1–§7.3 Drop.gs exactly as specified; §7.5 verbs; §7.7 binder
gate flag and member writer; `report-open` for bundles and `--armored`.

Tests (`tools/heavy.sh go test ./publisher/deploy/reportdrop/ ./publisher/deploy/relaypack/ ./publisher/deploy/cli/`):
token derivation equals L1's and the script's (a Go port of `token_`
checked against vectors); op MAC and freshness; the script text has the
key filled and no placeholder left; binder refuses until > 60 d, a
`slots` list that is not exactly 16, bad report_to, and
`--field-test-gate-file` together with `--report-to`; the Everyone file
refuses the member; the member never appears without `--creds-file`; an
input archive that carries a member loses it through every rewrite
wrapper; `reports-pull --selftest` against a Go fake of the script (ok,
a Drive failure → exit 5) and `--ping` exit 3 on a network failure;
stdout never carries tok or the key; report-open opens the L1 golden
bundle and its armor; old v2 reports open unchanged;
`check-deploy-so-manifest.sh`.

### L8 wizard-inbox-viewer

Paths: `client-shell/tauri/daal-wizard/src/report_key.rs`,
`client-shell/tauri/daal-wizard/src/report_inbox.rs` (new),
`client-shell/tauri/daal-wizard/src/report_inbox_tests.rs` (new),
`client-shell/tauri/daal-wizard/src/fieldtest_testers.rs` (new),
`client-shell/tauri/daal-wizard/src/cli_bridge.rs`,
`client-shell/tauri/daal-wizard/src/commands.rs`,
`client-shell/tauri/daal-wizard/src/recipient_book.rs`,
`client-shell/tauri/daal-wizard/src/publisher_backup.rs`,
`client-shell/tauri/daal-wizard/src/addon_google.rs`,
`client-shell/tauri/daal-wizard/src/operator_db.rs` (only if marking a
person as needing a new file requires it),
`client-shell/tauri/daal-wizard/src/lib.rs`;
`client-ui/src/publisher/ReportViewer.tsx`,
`client-ui/src/publisher/reportView.ts`,
`client-ui/src/publisher/reportView.test.ts`,
`client-ui/src/publisher/fieldTestView.ts` (new),
`client-ui/src/publisher/fieldTestView.test.ts` (new),
`client-ui/src/publisher/ReportsInbox.tsx` (new),
`client-ui/src/publisher/reportsInbox.test.tsx` (new),
`client-ui/src/publisher/PeopleSection.tsx`,
`client-ui/src/publisher/PeopleSection.test.tsx`,
`client-ui/src/publisher/AccountsPage.tsx`,
`client-ui/src/publisher/TestRelaySheet.tsx`,
`client-ui/src/publisher/testRelay.test.tsx`,
`client-ui/src/publisher/wizardCommands.ts`;
`client-shared/i18n/d2-extra.en.json`, `client-shared/i18n/d2-extra.fa.json`,
`client-ui/src/i18n/d2/d2-extra.en.json`, `client-ui/src/i18n/d2/d2-extra.fa.json`.

Work: §7.4 custody; §7.5 joining/acking; §7.6 connect and both
refusals; §1.4 tester on/off (`gate_for_signing` into the ONE
`BindAndSignArgs` site so every re-sign carries the gate; 16-entry slot
list with the relay's stable decoys (§1.3); a new slot on every re-enable, never the
reserved one; creds member in recipient_book; revoke op;
`E_TEST_RELAY_HAS_TESTERS` / `E_TESTER_ON_TEST_RELAY`); report key loop includes the
field-test key; `open_report_text`; §10.3 screens and viewer; §11.4
functions (stubs first); the strings of §10.4 table 2.

Tests: wizard `cargo test` (through heavy.sh): ack only after a
successful open; parts joined in any order, an incomplete report kept,
lost after 7 days; every report key tried; inbox equal to an update
mirror refused, and the converse in addon_google; a not-drop ping
refused; the tester switch re-signs with the slot and marks the person;
an unrelated re-sign (e.g. the hello-name switch) of a relay with an
active tester still carries the gate; off re-signs without it and
revokes; on again makes a NEW slot; the Test relay switch refuses a
relay with testers (no override) and the tester switch refuses the Test
relay; backup carries the four aliases
only when present; vitest against the L1 golden vectors and the L3
sample (every section rendered; the dot-free rule; the unverified badge
on every row); Android lib `cargo check`; `check-screen-text.mjs`.

### L9 leak-gate-build-flag-rig-checklist

Paths: `core/abi/fieldtest_redaction_test.go` (new);
`tools/check-fieldtest-redaction.sh` (new); `tools/hooks/pre-push`;
`tools/build-engine-android.sh`; `tools/release/build-apk.sh`; `daal`;
`.github/workflows/gate.yml`; `docs/build-and-release.md`;
`test-rigs/worldbox/driver/fakegfe.go`,
`test-rigs/worldbox/driver/fakedrop.go` (new),
`test-rigs/worldbox/driver/ops_fieldtest.go` (new),
`test-rigs/worldbox/driver/ops.go`, `test-rigs/worldbox/scenarios/**`
(new field-test scenario files only), `test-rigs/worldbox/e2e.sh`;
`test-rigs/worldbox/labclient/main.go`,
`test-rigs/worldbox/labclient/fieldtest.go` (new: status, report,
event commands for the ops); `tools/build-engine-ios.sh`,
`tools/check-engine-so-manifest.sh` (hint text only);
`docs/phone-checklist.md`.

Work:
- Redaction gate: from a store with planted secrets — relay and REALITY
  private keys, pbk/sid, route UUIDs and passwords, a standby key and
  code, the report private key, the drop key, slot and tok, recovery
  words, Hetzner/Cloudflare/GitHub token shapes, AND the relay's IPs,
  ports, cover names, CDN host, the Test relay address — build a real
  test-mode bundle (after a failed pass, a ladder walk, a network test
  with its block, lifecycle events, an upload attempt), its short bundle
  and armor; assert none appear in the plaintext JSON, the armor or
  the diagnostics; the only IPs present are the planted tester public
  IP, the link resolvers and the DNS answers for the fixed public names,
  each in its named field of §3.5 rule 3. The script runs it in pre-push
  beside `check-diagnostics-redaction.sh`.
- §9 build flag, sentinel checks, release-check, `EXPECTED_ABI` 75, CI.
- Rig: `fakedrop.go` runs §7.2–§7.3 rules in Go with the key read from
  the pasted `Drop.gs` (as `fakegas_api.go` reads `Code.gs`), routed by
  `fakegfe.go`; ops `report-drop` (connected upload through the tunnel,
  Publisher pulls and opens) and `report-drop-blackout` (relay blocked by
  the censor: no route active → direct front upload; failed-but-running →
  only the recovery-window slot after a walk that found nothing;
  Publisher pulls and opens); a third op `report-drop-guard` asserting no
  direct dial to Google while a route is active and not carrying outside
  the window, and none at all in lifeline-strict.
- `docs/phone-checklist.md` new section `## Field test` with rows:
  FT-0 G-2 (real GET and POST through the Google front with Daal's
  client, outside Iran, Sony; owner/lead gate before field use); FT-1
  build stamps (`-ft` in Settings and the APK name; a release build
  refuses the sentinel); FT-2 test mode on with the tester file (marker
  and date on the Sony; the Samsung's release APK shows nothing);
  FT-3 connected upload through the tunnel, fetched and opened, person
  name shown; FT-4 blocked daily relay: pass_failed report delivered by
  direct front (app disconnected) and by the recovery slot
  (failed-but-running); FT-5 armored copy into a messenger, pasted on the
  Publisher, opened; FT-6 app killed → restart report with the exit
  reason; FT-7 mobile then Wi-Fi in one bundle; FT-8 NT-REHEARSE (R43
  again): the network test against the SEPARATE test relay, queued
  automatically, test block with `relay_hellos`, Send still opens; FT-9
  tester off → re-sign + revoke → marker gone, rings wiped; FT-10 expiry
  (`until` passed) → off; FT-11 inbox refuses an update-channel URL;
  FT-12 FT-G3 Drive scope at paste; FT-13 both APKs from this wave (an
  old Publisher says "not ours"); FT-14 test relays deleted after the
  walk.

Tests: `tools/heavy.sh go test ./core/abi/ -run FieldTestRedaction`;
`bash tools/check-fieldtest-redaction.sh`; build-apk.sh self-test cases
for both sentinel directions; `go test` in the worldbox driver for the
fake drop rules; `bash -n` on edited scripts. (`./daal test` and the e2e
run are the Integrate phase's.)

As built (L9): the rig's ops run in two worlds of `./e2e.sh full`,
`report-drop` (`--ops report-drop,report-drop-blackout clean
vless-reality`) and `report-drop-guard` (`--ops report-drop-guard clean
vless-reality`; split off 2026-12-18: in one world the three ops ran
into the world's 15-minute budget); the ops apply their censor rules
themselves, so no scenario file was added. The test phone does what
DaalVpnService does around every connect (`engine_set_tunnel_refresh`,
`labclient --tunnel-refresh`), and the lab internet's resolver answers
Google's names with the Google stand-in once it is up (`inet-names`),
so an upload through the tunnel reaches the inbox as it does from a
real relay. The lab client's host half is
`labclient/fieldtest.go` (`ft-status`, `ft-report`, `ft-event`, plus
`ft-mode`, the person's mode setting, for the lifeline-strict guard),
answered beside `auto` as Android's other threads are. The fake inbox's
rules are tested by `driver/fakedrop_test.go` on the product's own
`Drop.gs` and against the publisher's own `reportdrop` client. The
driver module needed `filippo.io/age` in its `go.mod`/`go.sum` once
`bundle-go/bundle` began importing `fieldreport` (L1): no code change.

### Order

L1 and L2 land their §11.2 stubs first; L3, L4, L7 build on them; L5 on
L2's exports and L8's stubs; L6 on L5's commands (harness fakes until
then); L9 last against everything. Integrate rebuilds
`resources/libdaalcore.so` and the Android engines (both builds) and runs
the whole gate.
