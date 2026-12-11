# Daal: the current backlog (finish plan)

**Written 2026-12-04 against main at `4132e90`.** This is the one current
list. It replaces `docs/backlog-post-45.md`, which is now history up to
2026-11-20. Where this file and the tree disagree, the tree is right.

This file stands on its own: the owner's decisions, the queue, the risks
and the points not taken are all written out below. Two working files
hold more detail, but they are local to the laptop and **not in git**
(the `build/` folder is ignored), so a fresh clone or the clean snapshot
of queue step 19 does not have them:

- `build/ux/notes/finish-plan.md`: the full reasoning, each lane's paths
  and each wave's gate in detail.
- `build/finish/items.json`: the checked items with evidence for each
  (find an item by its `id`).

If that detail is wanted after the move, the plan should first be copied
to a tracked path (for example `docs/finish-plan.md`).

## The outcome

A short prep step (wave 0), six build waves and one closing repair round
take Daal from main at `4132e90` to a signed family build, fresh relays
from one new relay release (relay-v1.7.0), and a tree that is ready to
move to a new repository. Wave 1 closes the known gap first: a relay with
no update mirror writes a real update note, and a phone opens it.
Everything that touches real accounts, money, phones or public releases
stays with the owner and the lead, in the numbered queue below.

One limit to know from the start: in a total cut where GitHub and Google
are both gone, the only thing that still reaches a phone is a standby
address through DNS, and only if the relay was set up in the right order
(RECIPE, wave 2).

## Words used here

- **Pack**: the signed connection file a family member holds.
- **Update ladder**: the list of places a phone asks for a newer pack when
  its relay is blocked (GitHub tags, the Go proxy through Google, DNS).
  Each place is a **carrier**.
- **Note**: a small sealed message the publisher app writes to those
  places. **Filler** is random bytes written when there is nothing real
  to send.
- **Mirror**: an ordinary web address that serves the signed "this is the
  newest pack" document.
- **Standby address**: a second rented address a relay can switch to when
  its first one is blocked.
- **Rig**: the test lab under `test-rigs/worldbox` (a real relay, a lab
  phone and a fake censor on the laptop). A **world** is one test setup in
  it.
- **Engine ABI**: the numbered list of calls between the app and the Go
  engine (72 today; 73 after wave 4).
- **Lane**: one builder with a fixed list of paths it may edit. **Gate**:
  what must pass before the next wave starts.

## Waves at a glance

| Wave | Goal | Gate (short) |
|---|---|---|
| 0 Prep | Guard rails, one design note, the Persian word list, a current backlog | The heavy-job lock works; the rig runs at most two worlds at a time; the design note is approved; the keys are out of the tree |
| 1 | A real note for a relay with no mirror; no lookup that names the app | Ladder world green; a scheduler tick with no route makes no dial and no lookup; the wizard test returns a real document; the whole rig run once |
| 2 | A build that is safe to hand over | Same check words in Go and Rust; APK script dry checks pass; Android backup off; gates switched on |
| 3 | One relay release (relay-v1.7.0) | Prober world clean; both hello forms connect; quiet journal; release proven with a test key |
| 4 | Hold out through a blackout (ABI 73) | ABI 73 everywhere; the honest blackout sentence; the DNS-only world passes; re-sign and a 14-day read proven |
| 5 | The publisher cannot be stranded; the phone runs for weeks | Kill-and-retry leaves at most one server; the account check runs end to end; the eventfd leak fixed or filed again with a reason |
| 6 | Clean up, Persian, ready to move | Full rig; the plumbing and strings gates green; the Persian pass done |
| Closing | Fix what the last phone walk finds | The touched checklist rows pass again |

Wave 4 may not start until a phone has opened a real note (queue step 6).
Waves 2 and 3 run while that proof is pending. Each wave ends with a hard
stop; the lead starts the next one after the phone and account steps.

## How to read the item tables

- One row per item. Ids on one row are the same work under the names
  different checkers gave it. Titles come from `build/finish/items.json`;
  items the plan added have the plan's own description.
- An item that runs over more than one wave has its row in the wave that
  does the main work; the Lane column names the other waves.
- Status is from the item check (`open`, `partly done`, `unclear`), or
  `new in plan` for an item the plan added. It was not re-checked for
  this file, except where the box notes in `docs/backlog-post-45.md` say
  so.

## Wave 0. Prep (four small agents, no heavy job)

Lanes: 0A guard rails, 0B design note (Fable writes, the lead approves),
0C Persian word list (Fable), 0D backlog (this file). The design note
(`specs/update-ladder-v2.md`, one new section) settles the shape of a
notes-only document, FILE-LIFE, DOC-CAP, AHEAD-RULES, what a phone with a
wrong clock sees, the helper's new verb and flag names, and who
regenerates which test data. Those items have their rows in waves 1 and 4.

| Item | What | Lane | Status |
|---|---|---|---|
| HEAVY-LOCK | One lock (`tools/heavy.sh`) that every compile, test run and rig run goes through | 0A | new in plan |
| GATE-JOBS | Cap how many rig worlds run at once by memory, not by cores | 0A | open |
| WORDLIST-FA | The 2048-word Persian check-word list, as its own task | 0C | new in plan |
| DOC-1H | Bring the first half of the backlog document in line with the tree | 0D | done 2026-12-04 (awaits review) |
| BL-SYNC | Bring docs/backlog-post-45.md up to date with the tree | 0D | done 2026-12-04 (awaits review) |
| M-DOC-TAIL | The backlog document stops at 2026-11-20 | 0D | done 2026-12-04 (awaits review) |

## Wave 1. A real note, and no stray lookups

Lanes: 1A helper (Go), 1B wizard (Rust, owns the two hub files), 1C engine
(Go, owns the ABI, no change), 1D publisher screen (owns strings); then
1E rig and 1F wizard end-to-end test.

| Item | What | Lane | Status |
|---|---|---|---|
| LAD-1, NOTES-1, NOTE-1 | Sign a notes-only document for a relay with no update mirror | 0B, 1A, 1B, 1C | open |
| FILE-LIFE | A family file must not die 30 days after signing (180 days for a pack and its seed) | 0B, 1A, 1B, 1C (rig cases in 4F) | new in plan |
| DOC-CAP | The phone refuses a document that claims to live more than about 16 days | 0B, 1C | new in plan |
| W3-9 | Daal uploads the signed pack on one mirror kind only | 1A (notes half) | partly done |
| GOOGLE-ONLY | Allow packs whose only mirror is Google, now (decision 30) | 1A, 1B | open |
| SEC-SCAN | Full secret scan of the tree and history before it is published anywhere new | 1B (reshape a token-like test constant) | open |
| LAD-6, NOTE-2 | Publisher app says whether each switch carries a real note or only filler | 1B, 1D | open |
| FIRST-READ | The first note a phone reads always looks like an update | 1C | open |
| FINDINGS-RESIDUALS | Small residuals FINDINGS states and nothing tracks | 1C (part 1) | open |
| LAD-3 | Stop the phone from dialling the placeholder host bootstrap-primary.daal.example | 1C | open |
| LAD-3B | The scheduler asks for the placeholder host on every tick, on desktop in the clear | 1C, 1D | open |
| M-BOOT-DNS | The engine asks the network for 'bootstrap-primary.daal.example' while the app is open and not connected | 1C | open |
| W3-1-leak | The placeholder bootstrap layer still runs on every phone and asks the network for a name with 'daal' in it | 1C | open |
| W3-1 | Embedded bootstrap pointers still point at placeholder hosts | 1C (switch the layer off) | open |
| GOPROXY-DEFAULT | Turn the three direct Go-proxy readers off by default if reading through them lists note repositories in Google's public index | 1C (only if queue step 5 says so) | new in plan |
| TOUCH-1 | Close out touchups.md: add GitHub to the accounts line, check the rest on a phone | 1D | partly done |
| LAD-8, 2E, LADDER-2E | Worldbox fakes and scenarios for the update ladder (study lane 2E) | 1E | open |
| 2E-DNS | Rig resolver profiles for the DNS note (A-only, capped, rate-limited, no recursion abroad) | 1E | open |
| RIG-SCOPE | Rig: the two engine calls PR 23 added are exercised by no world | 1E | open |
| RIG-FULL | Run the whole rig (./daal e2e full) on the current tree and repair what is red | 1E | open |
| NOTES-WIZ-E2E | End-to-end test of the app's own note writer: a relay with no mirror must write a real note, and the reader must open it | 1F | open |

## Wave 2. A build that is safe to hand over

Lanes: 2A APK script and Android manifest, 2B check words (computation
only, starts first), 2C phone hygiene and all screens (owns strings and
hub files), 2D gates and build debt, 2E release papers, 2F pilot papers
(Fable drafts), and 2G kept old addresses (added during the wave). 2E and
2F run no heavy job.

Status on 2026-12-05, from the tree and the lane reports: "built" means
the code and its tests are in the tree and the lane saw them pass; it
does not mean seen on a phone, in a real Gradle build, or in the wave
gate. What the wave left is in "Left open after wave 2" below.

| Item | What | Lane | Status |
|---|---|---|---|
| C3 | One command that builds a correct APK: native libraries, gates, signature check | 2A | built 2026-12-05; first real Gradle build 2026-12-09 (`--compile-only`, arm64, throwaway key store): compiles, packages, passes its checks. The first release run with the device key is queue step 7 |
| FP-2, APK-SIZE | Per-processor APKs in the release step (41 MB arm64 instead of 108 MB universal) | 2A | built 2026-12-05; arm64 measured 2026-12-09 at 34,228,063 bytes; arm32 not built yet |
| C1, MP-42 | APK ships an x86 slice that cannot run, and is large | 2A | built 2026-12-05: no x86; the script checks each APK holds only its own ABI. Not run on a real build yet |
| ANDROID-BACKUP, ANDROID-backup | Android's own backup is not switched off for the app | 2A | built 2026-12-05: `allowBackup` false and backup rules that exclude everything (plugin manifest and `tools/patch-android-manifest.sh`); the script refuses an APK with backup on (self-test). Not yet confirmed on a phone (queue step 7). What a publisher database that Android restored from an older backup should do when its wrapped keys cannot be opened: row ANDROID-RESTORED-DB below |
| PA-6 | The release must ship the rebuilt publisher helper (libdaal_deploy.so) | 2A | built 2026-12-05: the script always rebuilds the helper, and `tools/check-deploy-so-manifest.sh` requires the `sign-freshness`, `tag_tried` and `keep-fip-id` verbs and flags. The staged helpers stay red until rebuilt (ANDROID-LIBS) |
| UX-15 | Remove "share text to Daal"; keep "open with" for Daal files (decision 3) | 2A (manifest), 2C (Settings) | built 2026-12-05: the share-text target is gone from the manifest patch; the Kotlin reader of shared text stays as dead code (filed below); not seen on a phone |
| APP-VER | Give the family build a version that can be told apart | 2A (final in 6D) | built 2026-12-05: 0.3.0 in `VERSION` and `tauri.conf.json`; Settings shows "Daal 0.3.0 (short commit id)" (`__APP_COMMIT__` in `client-ui/vite.config.ts`); not seen on a phone; final in 6D |
| ANDROID-COMPILE | A compile-only mode of the APK script that agents can run | 2A | built 2026-12-05; run green in the wave 2 verify step, 2026-12-09 |
| WORDS-mismatch | The publisher's 'Your check words' are worked out a different way than the words the family's phone shows | 2B | built 2026-12-05: one rule in Go and Rust (`specs/fingerprint-rendering-v1.md`), shared vectors, a 10000-key parity test; not seen on a phone |
| SWEEP-checkwords | The check words come from 16-word test lists, so they cover 16 bits of the key | 2B | built 2026-12-05 with 2048-word lists that are CANDIDATES (line 1 of `bundle/go/publisher/wordlists/STATUS`). The APK script refuses a family build until the owner approves them (queue step 6) |
| RS1 | preview_bundle uses placeholder word lists | 2B | built 2026-12-05: `preview_bundle` returns the real words |
| UX-28 | Send sheet has no 'check these words' line; dead TitleBar file | 2B, 2C | built 2026-12-05: the send sheet shows the four words; `TitleBar.tsx` deleted; not seen on a phone. Two leftovers no lane took: row UX-28-REST below |
| UX-16 | Delete an opened file from staging once it is imported | 2C | built 2026-12-05 (`release_opened_file` in src-tauri, compiled for Android 2026-12-09, see SRC-TAURI-ANDROID); not seen on a phone |
| UX-26 | A failed erase must say so | 2C | built 2026-12-05 (harness `settings-erase-failed`); not seen on a phone |
| SD-3 | Ask for the first backup as soon as a relay is live | 2C | built 2026-12-05 ("Not backed up" on the relay page and the setup-done screen); not seen on a phone |
| PB-21 | Remove or gate the plaintext .daalkey export | 2C | built 2026-12-05: developer tools only (decision 4); not seen on a phone |
| H1 | Trust words: never show placeholder words | 2C | built 2026-12-05: no words from the engine gives one red line and only "No"; not seen on a phone |
| UX-23 | Harness fixture shows 8 + 8 check words; a phone shows 4 + 4 | 2C | built 2026-12-05: the fake shell shows four and four real list words |
| VAULT-shell (screen) | Remove the recipient's PIN screen, which protected nothing (decision 22) | 2C | built 2026-12-05: `VaultUnlock.tsx` and the `vault.*` strings deleted in both languages (checklist C10 "No PIN screen"); not seen on a phone. The vault storage profile and the bridge types stay for 6A |
| BD-VET-CSHARED, DEBT-vet-gofmt | Make `go vet -tags cshared ./abi` pass and put it in the gate | 2D | done 2026-12-05: in the pre-push hook |
| BD-GOFMT | Format nine Go files and add a gofmt check to the gate | 2D (own file in 1C) | done 2026-12-05: the hook's gofmt step covers every Go file of ours |
| BD-GOMOBILE, DEBT-gomobile, PH-24a | Repair or delete the gomobile facade (go build -tags gomobile fails) | 2D | done 2026-12-05: the 26 tagged files deleted (decision 31) |
| MP-41 | Run the race detector somewhere, and deal with the sing-mux race | 2D | partly done 2026-12-05: `./daal race` and a nightly CI job; the test-fixture race in `core/refresh` fixed. A whole race run of core was not seen green, and the upstream sing-mux race is left out (`./daal race` runs default tags only, not `-tags singbox`): row RACE-SINGMUX below. **Partly done 2026-12-11 (wave 7 L5e)**: `./daal race` adds a `-tags singbox` pass over `core/engine`; the eight engine tests whose point is the multiplexed path skip under -race (`core/engine/singmux_race_test.go`, `DAAL_RACE_SINGMUX=1` runs them), the side-probe concurrency tests dial a plain outbound under -race. **Done 2026-12-11 (wave 7 L5e Heavy)**: the race is upstream, sing-mux v0.3.4 `h2mux_conn.go:39/45` (`httpConn.setup` writes `c.reader` while `Read` checks it unlocked); it fires in the three `TestProveSubject_*` mid-session tests whose relay answers, and only they skip now. `./daal race` ran green, both passes; an upstream report is still to file |
| GATE-UNRUN | Tests that exist and no gate runs: two rig drivers and two Rust crates | 2D | partly done 2026-12-05: the tests of `src-tauri` and of the platform plugin still run in no gate (`src-tauri` does not compile on this laptop) |
| GATE-SKIPS | Tests that skip quietly, and one test no gate can ever compile | 2D | done 2026-12-05 |
| GATE-SMALL | Small gate repairs: duplicate cargo run, hook-path warning, the synthetic onboarding check | 2D | done 2026-12-05 (`tools/check-onboarding-90s.mjs` deleted) |
| GATE-SILENT | The hook drops a gate without a word if its file is missing or not executable; release-check runs nowhere | 2D | done 2026-12-05: a missing gate fails; `./daal release-check` is in the hook |
| C2 | CI leftovers: no Android build job, no warning when hooks are off | 2D | partly done 2026-12-05: the hooks warning is built (C2-hooks); no CI job builds the APK: row C2-APK-JOB below |
| C2-hooks | A fresh clone has every gate switched off and nothing says so | 2D | done 2026-12-05: `./daal doctor` and `./daal test` warn when `core.hooksPath` is not `tools/hooks` |
| DIAG-1 | The redaction gate checks a sample from May, not what the app sends today | 2D | partly done 2026-12-05: the gate builds a real report from a store on every run and fails when its tool is missing. Whether second-level times belong in a report is open: row DIAG-1-TIMES below |
| CI-FULL | Run the full and add-on rig worlds in CI every night | 2D | drafted 2026-12-05; 2026-12-11 (wave 7 L0): the six `previous.*` worlds that failed in the nightly e2e-full (the release download has no `.sha256`/`.sig.hex`) fixed in `staged-pin.py --keep-key`. A green nightly run not yet seen |
| CI-PIN | CI uses floating versions of its build tools | 2D | done 2026-12-11 (wave 7 L0): every action pinned by commit hash (CI-PIN-HASH) |
| CI-FALLBACK | The CI file names a local fallback that does not exist | 2D | done 2026-12-05 |
| APPVEYOR, M-APPVEYOR | The old desktop pipeline still publishes on any version tag, with a long-lived GitHub token | 2D | done in the tree 2026-12-05 (`appveyor.yml` and its two tools deleted, the docs say so). Revoking the token is the owner's, queue step 3 |
| CHK-1 | Bring the phone checklist up to date before anyone runs it again | 2E | done 2026-12-05: `docs/phone-checklist.md`, "Release check" (runbook Part 5 moved there); running it is queue steps 7 and 17 |
| SD-2 | Release check: update over a phone that holds real state | 2E | written 2026-12-05 (runbook step 14, checklist rows R1 to R6); the check itself is queue step 7 |
| PHONE-CHECKLIST | Extend the phone checklist to what was built after 2026-11-19 | 2E (final in 6D) | wave 2 part done 2026-12-05 (release check sections C to G); final in 6D |
| TW-4 | Phone checks from the truth wave that only a device can do | 2E | list rewritten for today's screens 2026-12-05 (rows R12 to R22, R36 to R40, with a "seen" column); the pass is the owner's |
| FIELD-PHONE | Phone checks the findings still wait on | 2E | list written 2026-12-05 (checklist section F); the runs are the owner's |
| RUNBOOK-1 | Rewrite runbook Parts 1-4 for the release line as it is now | 2E | done 2026-12-05 (tag as a parameter; step 15 says what the app does after a killed setup) |
| KEY-3, SECRET-DOC | Take keystore passwords out of tracked documents | 2E | doc part done 2026-12-05 (runbook and frp-45 handover); the owner still changes the key store password, queue step 2 |
| DOCS | Bring the ladder documents in line with what is built | 2E | done 2026-12-05 except the comment in `core/refresh/ladder.go` (handed to the lead); W3-2 was already ticked |
| DOC-STALE | Status lines in this area's documents that the code has overtaken | 2E | done 2026-12-05 |
| DOCS-TRUTH | Public documents say things that stopped being true | 2E | done 2026-12-05; the `./daal` header already said ABI=72 |
| M-V160 | relay-v1.6.0 is already cut and pinned; the brief says it is not | 2E | done: the plan and this file name relay-v1.7.0 as the next release; the runbook too since 2026-12-05 |
| I1 | Specs credit an iOS project that is not in the repository | 2E | papers done 2026-12-05; the orphan Swift file deleted 2026-12-11 (wave 7 L0) (I1-SWIFT) |
| RECIPE | The family relay recipe, written down in order (rent, standby, Cloudflare, both update routes ready, then people, then files) | 2E | done 2026-12-05: `docs/family-relay-recipe.md` |
| PORT-443 | A written study of a second TCP route on port 443 (or 80); built in wave 3 only if the study shows it is small (decision 33) | 2E (a written study, no code) | study done 2026-12-05 (`docs/port-443-study.md`): not small (L), not for wave 3; an optional rig spike only |
| FP-1 | No plan for how the app itself reaches a person inside, or how they know it is real | 2F | draft 2026-12-05 (`docs/pilot/install-handover.md`); waits for the owner's read, queue step 8 |
| FP-7 | One-page instructions in Persian for the recipient, and one for the publisher | 2F (final in 6D) | draft 2026-12-05 (`docs/pilot/recipient-fa.md`, `recipient-en.md`, `publisher.md`); the publisher page is English only (row FP-7-FA below); waits for the owner's read, queue step 8 |
| PILOT-1 | The pilot papers describe other pilots, and one measure has no code | 2F (final in 6D) | draft 2026-12-05 (`docs/pilot/family-test-plan.md`); the older templates are marked as history; waits for the owner's read |
| PILOT-2 | Consent text: the Persian is unreviewed, and there is none for the person inside | 2F (final in 6D) | draft 2026-12-05 (`docs/pilot/consent-family-test.md`, Persian part for the person inside); waits for the owner's read, queue step 8 |
| TM-1 | Write the threat model; today it is a skeleton | 2F (final in 6D) | draft 2026-12-05 (`docs/threat-model/threat-model-v1.md`); waits for the owner's read, queue step 8 |
| UNDO-FAILED-SAFE (G-1) | An old address kept as `undo_failed` was shown "safe to give back" on a confirmation that could be for the pack from before the move, while every file still named that address | 2G (repair round) | fixed 2026-12-08, wave 2 repair round: `kept_is_safe` (`commands.rs`) never calls `undo_failed` safe on a confirmation; a later move turns it into `not_told`. Wizard tests; not seen on a phone |
| KEPT-UNNAMED-REFRESH (G-3) | "Confirmed out" counted any refresh address that took the upload, also one no handed-out file names | 2G (repair round) | fixed 2026-12-08, wave 2 repair round: `update_confirmed_out` and the move count a refresh address only when the files people hold name it (`files_mirrors` on the kept entry). Wizard tests; not seen on a phone |
| L1A-UNCONFIRMED, TAG-TRIED, REV2-7 (kept old addresses) | After an address move whose update is not confirmed out, the old address is kept, listed on the relay's card and given back only by the person | 2G | built 2026-12-05, repaired 2026-12-08 and 2026-12-09 (review findings G-1, G-3, G-5 to G-10, RR-1 to RR-3); design kept as `specs/address-moves-v1.md`; wizard, helper and screen tests and the full rig green in the wave gate; not seen on a phone or a real account. Open cut-off cases: rows KEPT-NO-CARRIER, KEPT-ONE-CARRIER, KEPT-PACK-NOT-UP, MOVE-KILLED |

## Wave 3. One relay release (relay-v1.7.0)

Everything that changes the relay lands here, so the relay is released
once and early. A relay in the field cannot be upgraded; it must be
rebuilt. Lanes: 3A relay daemon, 3B pack, first boot and helper (owns the
pack format), 3C wizard and its screens (owns hub files and strings), 3D
release tools; then 3E rig.

Status on 2026-12-09, from the tree, the lane reports and the rig runs
of the wave (`build/finish/wave-3/`, not in git). "Built" means the code
and its tests are in the tree and were seen to pass; it does not mean
seen on a phone, on a real account, or on a relay built from the real
relay-v1.7.0 (the pin stays at relay-v1.6.0 until queue step 11). Rig
worlds named here passed on 2026-12-09; most gate lines were also seen
red under a broken build. What the wave left is in "Left open after
wave 3" below.

**Released 2026-12-10 (queue step 11).** relay-v1.7.0 is signed with the
release key and uploaded to `hastaan/daal` (tags `relay-v1.7.0` and
`relay-v1.7.0-mirror` on the source commit `5a26991`) and to
`hastaan/assets` (the stopgap second host, tags on its README-only
commit), and `artifacts.go` pins it. Rows marked "released" are in the
programs a relay built now gets. Not yet seen on a rented relay
(runbook 6.8) or a phone.

| Item | What | Lane | Status |
|---|---|---|---|
| SITE-NAME, PROBER-S-1/H-2 | A per-relay site name for the pinned-certificate routes (certificate and SNI) | 3A, 3B, 3C | built 2026-12-09 for Hetzner relays (`sni.NewSiteName`, first-boot certificate with the site name only, record `site_name`, `specs/relay-v1.7.0.md` 3). Rig: `clean.prober` and `prober.pinned` (the cover name only on 443, no IP name); that line was not run against a broken build. Left: the name is one plain-text name per relay that follows its standby and moved addresses (SITE-NAME-WIRE); Vultr and Stark (SITE-NAME-OTHER-PROVIDERS); with the relay-v1.6.0 programs the cover comes back after a disguise change (TW-11b-OLD). **Released as relay-v1.7.0 on 2026-12-10.** |
| WS-FACE, PROBER-S-2 | Make the WebSocket port answer a stranger like a web server | 3A | partly done 2026-12-09: the WebSocket port offers ALPN `http/1.1` (rig `clean.prober`). The web face (a page and h2 in front) is not built: rows WS-FACE-FRONT and RELAY-FACES. The ALPN part is **released as relay-v1.7.0 on 2026-12-10.** |
| CERT-90D | A relay's own certificate lasts 90 days and nothing renews it | 3A, 3C, 3E | built 2026-12-09: a relay-v1.7.0 relay renews 30 days before the end on the same key (`cmd/daal-relay-mgmt/certrenew.go`, tests in `certrenew_test.go`; rig `renew`, red with the renewal ignored); the health card shows the date and a line within 30 days (`relayHealth.ts`). CERT-ANCHOR gave outcome A (rig `certanchor`, `specs/relay-v1.7.0.md` 6.1); the Android Cronet proof is checklist Wave 3 walk step 12. Left: relay-v1.6.0 relays still end at 90 days unless the disguise is changed; an address-only certificate is never renewed (CERT-90D-IPONLY). **Released as relay-v1.7.0 on 2026-12-10.** |
| TW-12 | Management token nonce set is lost on a daemon restart | 3A | built 2026-12-09: relay-v1.7.0 keeps the used nonces of every mutating verb in `/var/lib/daal/mgmt-nonces.json` (`nonces.go`). Rig `reboot`: a used token is refused after a restart (the pinned program, which keeps them in memory, was seen to take it). Old relays keep the old limit. **Released as relay-v1.7.0 on 2026-12-10.** |
| ANYTLS-padding | Changing a relay's anytls padding shape is not wired into the TLS rotation | 3A | built 2026-12-09: `/rotate-tls` draws the padding again and says `anytls_padding` (`rotate_padding_test.go`). relay-v1.7.0 only. **Released as relay-v1.7.0 on 2026-12-10.** |
| RELAY-LOGS | The relay must not keep family addresses in its journal | 3A, 3B, 3E | built 2026-12-09 for relays built from this tree: row RELAY-LOGS-FACTS (closed). Rig `journal`, `journal.pinned`, red with the first-boot level at info. Old relays: RELAY-LOGS-OLD. **Released as relay-v1.7.0 on 2026-12-10** (the daemon half; the journald caps ship with the first-boot file of this tree) |
| NAME-HELLO | A signed switch in the pack for sending the site name in the hello | 3B, 3C | built 2026-12-09: `--hello-name` on the four signing and minting verbs, migration V022 (`operators.hello_name`, default on), the "Site name" sheet. Old phones take both forms (`bundle/go/importer/compat_hello_test.go`). Rig `hello`, `hello.pinned` (both forms connect; red with the flag ignored). Not seen on a phone (checklist Wave 3 walk step 7). Limit: the switch does not stop naive sending the name (SITE-NAME-WIRE) |
| TW-11b | A phone handed nothing keeps the old cover name after a disguise change then an address swap | 3B | partly done 2026-12-09: on a site-name relay with the relay-v1.7.0 programs the certificate never names the cover, so naive's name does not move with it (rig `clean.rotation`, site-name branches). Not for relay-v1.6.0 relays or for site-name relays on the relay-v1.6.0 programs: row TW-11b-OLD. **Released as relay-v1.7.0 on 2026-12-10.** |
| DEC-HY2 | Hysteria 2 off by default in the Iran profile (decision 9) | 3B | built 2026-12-09: `iran-default.json` has hysteria2 `default_enabled: false`, three default ways, no 443/udp unless asked for; opt-in under "More ways to connect". Relays already serving it keep it. Vultr tests updated |
| TW-15ab, BOOT-1-RES | Hetzner SSH sessions do not check the host key | 3B | built 2026-12-09: a new host key per build in the first-boot file, checked with `ssh.FixedHostKey`; key login only, never the root password; nothing read off the box over SSH (the REALITY key and certificate pin come from the authenticated `/identity`). Proof: `publisher/deploy/e2e/fakeworld/attacker_test.go` (TW-15c), red with the host key check removed. Not seen on a real account (checklist Wave 3 walk step 3) |
| REL-MIRROR, ART-MIRROR, ARTEFACT-mirror | Relay artefacts have two download addresses, both on the same GitHub repository | 3B | partly done: since 2026-12-10 each artefact has three addresses, built by `mirrorsFor` from `ReleaseRepo`, the mirror tag and `SecondHost`: the `relay-v1.7.0` and `relay-v1.7.0-mirror` tags in `hastaan/daal`, then the `relay-v1.7.0` tag in `hastaan/assets`, the stopgap second host (`SecondHostIsGitHub`). All three are on GitHub and on one account, so a host off GitHub is still open: row SECOND-HOST-GITHUB |
| REPO-2, REPO-MOVE, REPO-move | Make the repository address one setting, then re-pin to the new place | 3B (pin half), 3D (leftovers in 6D) | partly done 2026-12-09: `ReleaseRepo` in `artifacts.go` is the one setting; `tools/release/repo.sh` and the landing page read it; `pin-bump.py --repo` moves it (tests in `tools/release/test/run.sh`). The re-pin is queue step 19. Leftovers: row REPO-REST |
| M-NO-UPGRADE | A relay in the field cannot be upgraded; every relay release means a fresh server | 3C, 3E | built 2026-12-09: the health Details say "This relay runs older relay software." once the pin is relay-v1.7.0 (from `/identity` `relay_release`); the runbook says what an old relay keeps. Rig `gate.moves`: phones follow a standby switch and an address move on the same server. Not seen on a phone (walk step 11, after queue step 11). The pin is relay-v1.7.0 since 2026-12-10, so the line is live in this tree |
| REL-CLOBBER | Release script must refuse to overwrite a tag that is already published | 3D | built 2026-12-09: `tools/release/relay-release.sh` refuses a published tag with other bytes, a tag on another commit and an older tag; no script names the overwrite flag. Tested with a fake `gh` (`bash tools/release/test/run.sh`). Used for the real upload of relay-v1.7.0 on 2026-12-10 |
| REL-NEXT | Cut the next relay release for whatever relay-side changes the build lands | 3D | **released as relay-v1.7.0 on 2026-12-10**: staged 2026-12-09 with a throwaway key (rig `release.next` green on the staged files, 223 checks), then signed with the release key, uploaded to `hastaan/daal` and `hastaan/assets` and pinned (queue step 11) |
| REL-TAG, RELAY-tag-drift | The relay-v1.6.0 tag marks a commit that does not hold the released relay code | 3D | done in the tree 2026-12-09: from relay-v1.7.0 the script puts the tag on the source commit and refuses one on another commit; `docs/release-runbook.md` Part 8 records that relay-v1.6.0 rebuilds byte for byte from `53daa98`. Editing the relay-v1.6.0 release notes is the owner's (Part 8 step 2). On 2026-12-10 the relay-v1.7.0 tags in `hastaan/daal` were put on the source commit `5a26991` |
| PUB-DL | Check what the public download page still hands out | 3D | tree half done 2026-12-09: the landing page offers only what `landing/src/published.json` lists (empty today), checked by `landing/check-downloads.mjs`; runbook Part 9. Not deployed. Looking at the live page and the release pages is the owner's, queue step 3 |
| PROBER-QUIC, PROBER-5 | Prober check: cover 443/udp, run once on the pinned release box, re-measure after the site-name change | 3E | done in the rig 2026-12-09: `clean.prober` (tree, with 443/udp) and `prober.pinned` (relay-v1.6.0 box; 443/udp silent). The two-ports line and the 443/udp line were not run against a broken build |
| RIG-REBOOT | Rig: reboot the relay box and restart the management daemon | 3E | done 2026-12-09: rig `reboot`, `reboot.pinned` (standby back, certificate the same, a used token refused on the tree program), red with no boot unit |
| RIG-L4 | Rig: the rebuild rung on the Hetzner fake (no Vultr needed) | 3E | not built in wave 3 (lane time). Still open |
| MUX-CHECK | Measure Vision together with multiplexing on the REALITY route | 3E | not built in wave 3 (lane time). Still open |
| TW-15c | No rig world has an attacker between publisher and relay | 3E | done 2026-12-09: `publisher/deploy/e2e/fakeworld/attacker_test.go` drives the real `provision` against an SSH listener with another host key and two forged health answers; red with the host key check or the fingerprint check removed |

## Wave 4. Hold out through a blackout

Starts only after a phone has opened a real note (queue step 6). Lanes:
4A helper, 4B wizard (hub files), 4C engine verdict and reader (ABI 72 to
73), 4D carriers network test, 4E screens (strings); then 4F rig (may run
as two builders one after the other).

| Item | What | Lane | Status |
|---|---|---|---|
| LAD-5, NOTE-5 | Keep the note alive: re-sign before the document expires, and run the note pass more than once per app run | 4A, 4B (first part in 1B) | open |
| NOTE-CLOSED | Notes go unreadable when the publisher does not open the app for two weeks | 4A, 4B | open |
| AHEAD-RULES | The three rules for writing next week's note early | 0B, 4A, 4C, 4F | new in plan |
| 3D, LADDER-3D | Seal the Google Apps Script container like every other note (study lane 3D) | 4A, 4B, 4C | open |
| NOTE-3 | Notes are rewritten only when the Publisher tab is opened, once per app run | 4B, 4E | open |
| PH-23 | When the engine cannot start, the app cannot say why | 4B, 4C (the one new call), 4E | open |
| CUT-VERDICT, AC-18, AUTO-1 | Tell a national cut apart from a dead relay (honest 'no way out right now') | 4C, 4F | open |
| WALK-MIRRORS | Failure walks still spend their time on GitHub Pages and IPFS mirrors | 4C | open |
| PR23-A, DRILL-1 | Check every relay of a file row, not only the first | 4C, 4E | open |
| PR23-B, DRILL-2 | Do not recompute backup_routes on every summary | 4C | open |
| CLOCK-REASON | A typed reason and a sentence for a phone with a wrong date | 4C | **Done 2026-12-11 (wave 7 L5e)**: `refresh.ErrFreshnessSubkeyWindow`, returned only for a document that passes every other check, and a clock suspect only on its not-yet-valid side (an old or replayed document, or a sub-key that ran out, answers as stale); a walk that met only a phone-clock refusal answers `freshness_clock`, the backup check `clock`, with one line asking to fix the date (fa draft, needs Fable review) |
| DNS-UDP | DNS questions leave through a plain UDP socket that is not tied to the network whose resolver was reported | 4C (only if queue step 6 shows a fault) | open |
| 2D, NT-CARRIERS, LADDER-2D | The 'carriers' run of the network test (study lane 2D, checks D1-D16) | 4D (checks D1 to D11, D15, D16) | open |
| CANARY, NT-CANARY | Set up the project canary and the probe DNS zone | 4D (drafts) | open |
| CARRIER-CONSENT | The consent sentence for the carriers run of the network test | 4E | new in plan |
| MP-21 | 'Slow here.' is said from old samples while this moment's check is fine | 4E | open |
| DNS-ONLY | A rig world for the last-hope path: only a domestic-style name server answers | 4F | new in plan |
| RIG-RESTART | Rig: a phone that is killed and started again with its state | 4F | open |
| RIG-REIMPORT | Rig: a phone that already holds the old file imports the genuine new one | 4F | partly done |
| RIG-NETCHANGE | Rig: the network changes while a route is connected | 4F (if time) | open |

## Wave 5. A publisher who cannot be stranded, a phone that runs for weeks

Lanes: 5A wizard (hub files, migration V023), 5B screens (strings), 5C
engine long-run; then 5D fake hosting and end-to-end tests, 5E rig.
KILL-RETRY runs first: if it is green, nothing more is built for it.
SW-3 and AUTO-2 are each fixed, or stopped after a stated effort and
filed again with what was learned.

| Item | What | Lane | Status |
|---|---|---|---|
| ACCT-1 | Account check must work with the account key and no relays | 5A, 5B | open |
| PA-2 | Recovery card names both the person's own server and a rented one | 5A, 5B | open |
| KEY-1 | Replace the hosting key of relays that already exist, from Accounts | 5A, 5B (publisher key) | open |
| KEY-2 | A new Cloudflare key on Accounts does not reach relays that already took a copy | 5A, 5B (publisher key) | open |
| M-TW2-RESIGN | Adding a person when the automatic re-sign fails makes no file and says so only by a 'Rebuild' state | 5A | open |
| PB-5 | Test the dry-run refusal path of restore | 5A | open |
| PERSON-COPY | Copy a person to a second relay, or explain the two-file routine | 5A, 5B | new in plan |
| PA-5 | Rendered test of the wizard's recovery, cancel and retry wiring | 5B | open |
| TW-15d | 'Relay keys changed' in plain words: the setup wizard is the last screen | 5B | partly done |
| W3-11 | Disable 'change address' on relays that cannot do it | 5B | open |
| FA-4 | Clear up English that the Persian pass found unclear | 5B | open |
| UX-18 | Rotate-address and rotate-way sheets: harness scenarios, Farsi look, one consequence line | 5B | open |
| FP-6 | Every file handed out points at one address at one hosting company | 5B (a second Hetzner location) | open |
| RECIPE-WARN | The app warns when a file is made while a notes switch is on but has never written | 5B | new in plan |
| SW-3, MP-39 | Close the eventfd that every connect leaves open (FINDINGS SW-3, backlog MP-39) | 5C, 5E | **Done 2026-12-11 (wave 7 L5e)**: third_party/sing-tun closes the gVisor fd endpoint's stop eventfds on close (DAAL-PATCH.md change 2); `core/engine/singtun_stopfd_test.go` counts descriptors over 20 cycles. Rig confirmed 2026-12-11 (Heavy): `./e2e.sh full --only auto-deep,clean.auto` reported SW-3 stale; entry removed from known-findings.json, FINDINGS row fixed |
| AUTO-2, MP-38 | A silent address should cost one attempt budget (4 s), not two (FINDINGS AUTO-2, backlog MP-38) | 5C, 5E | **Done 2026-12-11 (wave 7 L5e)**: with `StopAtUnreachedRelay` the reach check starts a short lead into the first attempt, with a whole attempt's SYN window, and settles its timeout as it ends (`core/engine/proof_singbox.go` earlyReachTiming; a late SYN is still a slow path); singbox test written. Rig confirmed 2026-12-11 (Heavy): the race check green (5405 ms) and AUTO-2 reported stale; entry removed from known-findings.json, FINDINGS row fixed |
| AC-39 | A tor route ahead of a working one can hold a pass for minutes | 5C | **Done 2026-12-11 (wave 7 L5e)**: the automatic connect puts a slow-start (tor) route last (`core/abi/connect_slow.go`) |
| MP-36 | Decide whether a press by the person is exempt from the 3-minute per-route gap | 5C | open |
| AC-20 | A captive portal that answers and breaks TLS rests every route for up to 30 minutes | 5C (if time) | open |
| KILL-RETRY | A test that kills a setup in the fake hosting company, retries, and counts servers | 5D first; fix in 5A if red | new in plan |
| PA-20 | Account check end to end for the other finding groups | 5D | open |
| W3-12 | Ephemeral-key sweep proves liveness by server name | 5D | open |
| RIG-TWO-RELAYS | Rig: a second relay in one world | 5E | open |

## Wave 6. Clean up, Persian, ready to move

Lanes: 6A dead surface (hub files), 6B screens and Persian (strings), 6C
Android small items, 6D move and papers. No stage 2. Then the lead builds
the family APK.

| Item | What | Lane | Status |
|---|---|---|---|
| W3-5 | Thirteen wizard wrappers have no caller | 6A | open |
| CM-3 | Three recipient-side methods have no screen | 6A | partly done |
| CM-4 | Plumbing gate: fail when an exported wrapper has no caller | 6A | open |
| CLEAN-1 | Small leftovers: old save path, untested dry-run refusal, unreachable label stubs, dev-only stubs | 6A | open |
| CLEAN-2 | Retire shell commands that no screen calls | 6A | open |
| CLEANUP-dead | Dead helpers and comments that now say the opposite of the code | 6A | open |
| T1 | Cell labels are an in-memory stub with no screen | 6A | open |
| B5 | Mark the rendezvous and MASQUE per-network hints as dead | 6A | **Done 2026-12-11 (wave 7 L5e)**: the four record/lookup hint funcs, the Snapshot fields and the two ABI hooks carry a DEAD HINT/HOOK (B5) comment |
| B2-d | Old network snapshot is written only on a network change | 6A | **Done 2026-12-11 (wave 7 L5e)**: `captureAndPersist` no longer writes RouteHealth; the field is documented as no longer written |
| ADDON-TIDY | Add-ons cleanup: old CDN commands, stale spec lines | 6A (code), 6D (papers) | open |
| W3-4 | Rotation rungs L1-L6 have buttons; only the three CDN rungs do not | 6A | partly done |
| RG-13 | Drop saveToDownloads from the MainActivity patch once no older build is installed | 6A | done 2026-12-11 (wave 7 L1): the patch no longer writes it (nor its keep rule), and `save_path_to_downloads` has no fallback to it; the plugin's DownloadsSaver is the only path |
| SUBKEY-1, SUBKEY-plaintext | Wrap the rotated sub-key under device custody | 6A (remove the unreachable command) | open |
| STARK-and-soon | A provider with an invented API is still selectable from the command line | 6A | open |
| VAULT-shell | The recipient's PIN lock is a shell: nothing can turn it on, and unlocking protects nothing | 6A (what remains: the vault storage profile in `core/abi/abi.go` and the bridge types) | screen removed 2026-12-05, wave 2 lane 2C (`VaultUnlock.tsx` and the `vault.*` strings deleted, checklist C10); not seen on a phone. The rest done 2026-12-11 (wave 7 L1, VAULT-shell-rest): the engine never reads a vault marker, `engine_unlock_secrets` always answers -2, diagnostics say `keystore`, `core/keyvault` is deleted, `unlockSecrets` and `UnlockResult` are gone from the contract, `specs/key-vault-v1.md` is marked retired |
| GATE-STRINGS | Widen the hard-coded-strings gate to every screen | 6B | done 2026-12-11 (wave 7 L0): `tools/check-hardcoded-strings.sh` scans every .ts/.tsx screen under `client-ui/src` (comments stripped, no ripgrep needed) |
| FA-EDIT | Persian editor pass over the strings added since 2026-11-22 | 6B | open |
| HARNESS-1 | Harness scenarios for publisher states nobody has looked at | 6B (scenarios only) | open |
| TW-16f | No test renders the Connection page; the rig lost its DNS-hijack check | 6B | partly done |
| AC-26 | Mount the remaining pages in tests (the connection page), and decide if the small fake DOM is enough | 6B | partly done |
| CM-6 | The MASQUE mode setting is stored and never read | 6B | partly done |
| SETTINGS-dead | Developer tools in Settings show switches that do nothing | 6B | open |
| OP-6 | The oldest web view the app must work on: ask which phones the family has, and lower the build target only if one needs it (decision 23) | 6B | open |
| AC-42 | Papers: the network-memory spec and the notification language (also MP-40) | 6C | partly done |
| PA-26 | Find out whether a normal path creates the activity twice in one process | 6C (only if queue step 7 reproduced it) | made harmless 2026-12-11 (wave 7 L1, with F17 plan A): the engine is loaded and started once per process (`BootCell`, `abi.InitOnce`), the protect callback no longer goes through `ndk_context`, and the app dirs are kept from the first activity. The `ndk-context` assertion inside tao's own `WryActivity.create` is upstream and not changed; whether it still fires needs a phone |
| DOC-RIG | Bring FINDINGS.md, the rig README and gate comments up to date | 6D | open |
| DOC-1 | Write or retire the empty sections of the publisher guide | 6D | open |
| DOC-2 | Mark design brief v2 as superseded, and settle its unbuilt intake paths | 6D | done 2026-12-11 (wave 7 L0): the brief is marked superseded, and its intake paths are sorted into built, not built and refused against the tree |
| TARGETS-V3 | Finish the signed target list of the network test (only if the canary came late) | 6D (only if the canary came late) | new in plan |

## Closing round

After the phone walk (queue step 18): one Opus fixer per fault group,
with paths set by the lead, one Fable agent for Persian, one Opus verify.
The lead rebuilds with the APK script and walks only the checklist rows
that were touched. Allow two rounds. A relay fault goes into
relay-v1.7.1 by the wave 3 release steps.

## Found while bringing the old backlog up to date (2026-12-04)

- ~~The experimental-families help text still says "Route selection does
  not consult it yet".~~ Fixed by 2026-12-05:
  `settings.advanced.experimental.help` (`client-ui/src/i18n/en.json:81`)
  now says what the switch does.

## Found by the wave 1 verify step (2026-12-05)

- The desktop Tauri shell (`client-shell/tauri/src-tauri`) cannot be
  compiled on this laptop: `cargo check` stops in the build scripts of
  glib-sys, gio-sys, gobject-sys, gdk-sys, cairo-sys-rs and pango-sys,
  because pkg-config finds no glib-2.0, gdk-3.0, atk or pango (the GTK
  development packages are not installed). So the wave 1 edit to
  `src-tauri/src/lib.rs` (two retired bootstrap commands removed) was
  never compiled. It is a pure removal and nothing else names the two
  functions. The owner decides whether to install the GTK development
  packages here or to run this check on another machine; wave 2 should
  compile the shell before it hands out a build.
- The staged Android engines under
  `client-shell/tauri/src-tauri/gen/android/app/src/main/jniLibs/` were
  built before wave 1 and still make the bootstrap pointer lookups.
  `tools/check-android-so-manifest.sh` now refuses them (check 2b). Rebuild
  them with `tools/build-engine-android.sh` before any phone build (wave 2,
  lane 2A). The same holds for the staged `libdaal_deploy.so`: see
  ANDROID-LIBS below.

## Left open after wave 1 (filed 2026-12-05, closing round)

What the closing round of wave 1 does not fix. Sources: the wave 1 gate
check, the repair reports, `build/finish/wave-1/handoff.md`, the lead's
brief for the round (decisions L1 to L14), and, from the end of the
round, `build/finish/wave-1b/handoff.md` and the not_taken lists and open
points of every lane of the round. Items the round fixed are not here.
`build/` is ignored by git, so this table is the only record that stays.

| Id | What | Wave or lane |
|---|---|---|
| ANDROID-LIBS | The staged Android libraries are from 2026-11-23. The engines still make the pointer lookups, and `libdaal_deploy.so` has no `sign-freshness` verb, so an APK would write filler notes. `tools/check-android-so-manifest.sh` now refuses both (checks 2b and 2c; 2c also fails when the helper is missing beside an engine), and `tools/check-deploy-so-manifest.sh` checks the verb in every helper it finds. Both manifest checks and the pre-push hook are red until both are rebuilt with `tools/build-engine-android.sh` and `tools/build-deploy-android.sh`. `build-apk.sh` must always run both first (the build half of LOOKUP-2). | Wave 2: `tools/release/build-apk.sh` always rebuilds both before it builds (lane 2A), and the deploy manifest check now also asks for `tag_tried` and `keep-fip-id`. The staged libraries are still the old ones until the verify step's `--compile-only` (arm64) or the lead's release run rebuilds them; until then both manifest checks and the pre-push hook stay red |
| SRC-TAURI-ANDROID | `client-shell/tauri/src-tauri/src/lib.rs` (two retired commands removed) has never been compiled. The lead's APK build is its first compile and the only Android compile check of wave 1 (plan rule 10). If it fails, that is the repair loop of rule 10. | Wave 2 added three commands (`wizard_publisher_check_words`, `release_opened_file`, `wizard_release_kept_address`) and removed `unlock_secrets`; the repair round changed `lib.rs` and `opened.rs` again. Compiled for aarch64-linux-android on 2026-12-09 by the verify step's `build-apk.sh --compile-only` (two unused-import warnings in `lib.rs`, older than the wave). Not compiled for armv7 or for the desktop; its own tests still run in no gate (GATE-UNRUN). The lead's release run is the armv7 compile. |
| QUEUE-6, LAD-2, NOTE-4 | No test replaces queue step 6: a real note from the dedicated GitHub account read on the Sony within the document's life ("Works" in the backup-routes check), and a DNS capture with no name holding "daal". Wave 4 may not start before it. Nothing of wave 1 was seen on a wire or a screen yet. | Queue step 6 |
| FA-WAVE1 | The owner has not read on a phone the new Persian of wave 1 (18 strings) or of the closing round: 58 strings (53 new, 5 changed), then `pub.keep.what` changed again by the screen repair. The Persian lane's word choices wait for that reading: «ثبت شد» for "the note was written", «دفعهٔ بعد که به یادداشت سر بزند» for "the next time their app looks", «کلید مدیریت», and GitHub's own labels in brackets (Private, Public, Archive, Unarchive) in two repository lines. `pub.fresh.result.note_not_written` is three sentences used as a row title; check how it wraps in Persian. `client-shared/i18n/fa.json` still has the meta key `$status` (DRAFT); removing it is the owner's call. | Queue step 6 or 17 (FA-3) |
| PUB2-OLD-RELAYS (L2) | Earlier pack ids are kept under `daal.pack_ids_before.<op>` only from this build on. The first signing with this build keeps the id on the row, so a first move supersedes it (test `supersedes_names_the_original_pack_from_the_first_move_on`). Lost for good are only ids an older build replaced by a re-sign without a rotation (a standby switch, the standby address or the Cloudflare way in turned on or off); phones holding those need a new file. Their button and the engine's walk now answer `freshness_unreachable` ("... or ask your sender for a new file"). No remedy in the app. | Accepted limit |
| LOOKUP-3 (L4) | `engine_bootstrap_install_seeds` is a no-op now (ABI 72), but the three fixture rows at trust "official" (the project root and two fixture publishers) stay on installs that ran an older build. Removing them needs a store change. | First wave that allows a store change. **Done 2026-12-11 (wave 7 L5e)**: `trust.EnsureFixturePublishersDropped` deletes the three fixture rows once per process, before the owner repair |
| L5-SENTENCE | When a file's ladder ran and the place answered but had nothing for the person, the screen can only say "Couldn't reach the place where new addresses are posted". A truer sentence for "it answered, nothing for you", and the honest blackout sentence, are owed. Two more sentences are owed. (1) Under a route, the button now answers `tunnel_required` for a file with no mirror (engine E2) and the screen says "You're connected, so your file is checked by itself. Nothing to do." That is not so for such a file: the scheduled walk returns `no_endpoints` for it, so nothing checks it while a route is up. The true step is to disconnect and press again; `files.check.connected` already says checks run only while not connected. The per-pack result carries providers 0 for such a file, so the screen can tell. The screen asks for every pack (`NetworkPage.tsx`, about line 683) and `recoverSummary` puts `tunnel_required` above `unreachable`, so the same sentence also covers a second file whose mirrors were unreachable through the tunnel. (2) A ladder that ran and asked nobody (every class backing off after its strikes) still answers `no_endpoints`, "Your file has no way to get a new address". Also: a ladder walk that found only a micro note for a key the routes already keep answers `unreachable`, which is not quite true. | Wave 4 lane 4C (or the screen lane sooner, if the lead wants (1)) |
| REJECTED-SPLIT | Confirmed by the lead (2026-12-05). A ladder-only walk says `freshness_rejected` only for a bad signature or another publisher (`notGenuine` in `core/refresh/ladder.go`; `specs/engine-abi-v1.md` says the same). A genuine note for another pack, with too long a life, rolled back, expired, from the future or of an unknown version gives `unreachable`, because the rejected sentence ("wasn't signed by your sender") would be false for a genuine note. The mirror walk still maps every verification error to rejected; making the two walks agree, with a truer sentence, is wave 4. | Wave 4 lane 4C. **Done 2026-12-11 (wave 7 L5e)**: a walk answers `freshness_rejected` only for notGenuine; other verification failures are `unreachable`, a clock refusal `freshness_clock` |
| SUBKEY-WINDOW-REJECTED | A freshness document signed with a sub-key whose certificate is outside its window on the phone's clock is wrapped as a bad signature (`core/refresh/relaypack.go`, walkFreshnessSubkeyCert "out of window"). The wizard signs notes with the active sub-key, so a phone with a wrong clock that reads a genuine note through the ladder hears `freshness_rejected` ("not signed by your sender"). Wanted: a distinct error for the window, kept out of `notGenuine`, so the answer is unreachable (or a clock sentence). Engine review E-R1. | Wave 4, with the clock work (spec 6.5). **Done 2026-12-11 (wave 7 L5e)**: out-of-window sub-key certificate is `ErrFreshnessSubkeyWindow` (root signature checked first, then the document's), not a bad signature |
| E2-SECOND-PATH | The engine's second `tunnel_required` path (on_demand after `dialFor`, with `viaTunnel` or `ErrTunnelRequired`) runs only when a route comes up between the RouteActive check and `dialFor`. It has no direct test; the first path is tested in refresh and abi. | Engine, wave 4 lane 4C. **Done 2026-12-11 (wave 7 L5e)**: `core/refresh/tunnel_second_path_test.go` brings the route up between the check and the dial; fails with the second path removed |
| RIG-WHILE-CONNECTED | No rig check asserts the new answer. `ladder-scope.while-connected.button_applies_nothing` (`test-rigs/worldbox/driver/ops_ladder.go`, about lines 673-681) passes for any outcome that is not "updated", and its comment and branch still explain the `unknown_pack` answer fixed in wave 1. Today's evidence is `outcome=tunnel_required`. Wanted: assert `b.outcome == "tunnel_required"` in the else branch and drop the unknown_pack branch. Optional: one press on a fresh phone before any note is written, expecting `unreachable` and the github class `nothing_new`. No world presses the button on a ladder that finds nothing, so that case is covered by Go tests only. **Done 2026-12-09 (wave 3, lane 3E):** the else branch asserts `b.outcome == "tunnel_required"` with nothing applied, and the unknown_pack branch is gone (`ops_ladder.go`, about lines 670-680; world ladder green). Left: the optional press on a fresh phone. | Done; the fresh-phone press is open, rig owner (4F) |
| RIG-FULL-COUNT | `build/finish/items.json` item RIG-FULL still says 42 worlds; the full run has 44 (checked with `test-rigs/worldbox/e2e.sh --plan full`). | Lead |
| FAKEWORLD-L3 (L11, R-RIG-13) | fakeworld has no floating-address and no standby endpoints, so the wizard end-to-end test for a pack change uses rotation level L4 and tests only the sign, write and supersede join. An L3 (address move) and a standby version of that test need those endpoints. | Not built in wave 3. `assign-fip` proves the new address with a TCP connect to 443 (`l3AddressServes`), and a test process cannot listen below 1024 on this laptop (`net.ipv4.ip_unprivileged_port_start` is 1024). Two ways out: run the fakeworld boxes in a network namespace, or give the helper a probe-port setting (a product change, not the rig's). The worldbox rig covers the move and its failure path (ops `l3`, `l3-fail`). Still open, with row FAKEWORLD-L3 (more) |
| GOPROXY-DEFAULT (L12) | Not decided. Whether the three direct Go-proxy readers stay on by default depends on a measurement: does a first read through the Go proxy list a note repository in Google's public index. It needs a throwaway account from the owner (queue step 5). Until then the readers stay on, and fresh phones read through them in the rig. | Owed: queue step 5, then lane 1C's item |
| R-UI-12 (rest) | The "Keep files working" summary for a relay with no mirror and a real GitHub note is now right, but the screen decides it from the GitHub row itself. No member of `FreshnessStatus` says it, so the rule lives in the screen, not in the wizard. | Wave 4, publisher screen and wizard |
| R-UI-13 | The `people_behind` line says how many people need a new file but not who, and offers no action, so the only sure move left is new files for everyone, which stops every current file. Naming them needs a per-person flag from the wizard (mark them in the People list) and a new string with Persian. The existing sentence "People who already have a file need a new one" is not true under `people_behind`, so it was not reused. | Wave 4, publisher screen and wizard |
| R-UI-11 (remedies) | `pub.addons.gittag.filler.pack_expired` and `.signed_pack_changed` say what is wrong but not what to do. The remedy (signing the relay again, see PACK-MISSING-RESIGN) is built in wave 4. | Wave 4 lane 4B |
| SEAMS-F3 (precheck) | The mirror-set case is closed (`core/abi/stored_route_mirror_dates_test.go`). Open: no test runs `RouteConnectPrecheck` on the real fixture with an expired mirror set. The precheck reads no mirror set and no date, and the route `ExpiresAt` case in the real past is covered by `TestStoredRouteConnectsAfterItsDates`. The exact case needs the fixture re-minted with the real helper; the fixture's publisher key is not in the repository and must not be used. | Engine; wave 4 with the file-life rig cases (4F). **Done 2026-12-11 (wave 7 L5e)**: `TestStoredRoute_PrecheckWithAnExpiredMirrorSetOnTheRealFixture` moves the engine clock past the real fixture's mirror-set date (2035-08-15): set dropped, routes still pass the precheck. No re-mint needed |
| PUB-5 | The app-open pass retries a failed note signing 10 minutes after the last try for every `sign_code` except `pack_too_big` and `pack_missing`. So `helper_too_old`, which cannot succeed before the app is updated, and `pack_mismatch` are retried every 10 minutes for good. B4 says so; whether helper codes that cannot change should stop retrying is open. | Spec (§6.1 B4) and wizard, wave 4 |
| PUB-4 (second half) | `publish()` drops `notes_written`, so for a relay with no mirror a failed GitHub write still counts as published. The callers that gate on `prior_pack_had_refresh_addresses` are not affected, and the rotation path now warns when the note was signed but GitHub surely did not take it. | Wave 2 lane 2G built the publish report only (`note_outcome` on `PublishReport`, 2026-12-05); the rest is row PUB-4 (rest) under "Left open after wave 2" |
| PACK-MISSING-RESIGN | `pack_missing` has no one-tap repair. Wanted: a "sign this relay again" action (one wizard command) so a relay whose signed file is gone from the phone can sign again without an address move or an add-on change (`build/finish/wave-1b/shapes.md` section 4). Today the screen says a backup restore or an address move repairs it. | Wave 4, wizard and publisher screen |
| SUPERSEDES-16 | The earlier-pack list keeps 64 ids, but a document names at most 16 (`MAX_SUPERSEDES`). When a relay has more than 16, phones holding the oldest files refuse its notes and need a new file; the screen should say so (W1B-CUST-4). | Wave 4, wizard and publisher screen |
| L1A-UNCONFIRMED | Decided by the lead (2026-12-05): keep the old address. On `note_outcome` `unconfirmed` (GitHub's answer was lost: the words `network` or `github`) with no refresh address that took the document, an L3 must keep the move AND keep the old address answering, list it with the relay's left addresses (`unreleased_addresses`, the card's give-back action) and say when to give it back (once the GitHub row shows the note written). Built in wave 2 (the wide rule: also when the note was surely not written or not signed, or a refresh address may hold it); before wave 2 the old address was released. It was built with TAG-TRIED and REV2-7. The give-back uses `floating-ip release`, because `release-address` refuses an attached address. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper. Limits found by the wave 2 review (2026-12-08) and still open after its repair round: rows KEPT-ONE-CARRIER, KEPT-PACK-NOT-UP and MOVE-KILLED under "Left open after wave 2"; they are cut-off cases. UNDO-FAILED-SAFE and KEPT-UNNAMED-REFRESH were fixed in that round (wave 2 table). |
| TAG-TRIED (R-ROT-3 step 3) | The wizard cannot tell, for the failure words `network` and `github`, whether the tag was written, so it counts them as may have gone out. Wanted: one boolean in the failure JSON of `note-gittag publish` (`publisher/deploy/freshness/backends/gittag/publish.go`, `publisher/deploy/cli/cli_note_gittag.go`), for example `"tag_tried": true`, set only once createTag was called; the wizard then reads it in `addon_notes.rs` `NoteFail::gittag_may_have_written`. No engine export changes. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| REV2-7 | A `publish-freshness` helper that is killed or prints no readable result is an Err, and a mirror row `ok:false` after a transport error counts as not sent, so an L3 is undone although a mirror may have taken the document before the answer was lost (against L1 a). Wanted: the Go helper prints a per-mirror `sent` fact (set once the upload request was made); the wizard counts a lost answer with `sent` as may have left (`cli_bridge.rs` publish-freshness parsing, `commands.rs` `Shortfall::may_have_left`). | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| DOC-GO-COMMENT | `publisher/deploy/freshness/document.go:97`, the comment above `MaxSupersedes`, still sends a holder more than 16 ids behind to "the bootstrap-pointer layer", which wave 1 removed. Change the last sentence to "that recipient needs a new file; nothing else reaches it." No lane of the closing round owned `publisher/deploy`. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| CORRUPT-PACK-LIST | Signing now fails closed when `daal.pack_ids_before.<op>` cannot be read or does not parse (W1B-CUST-2). A corrupt list then blocks every signing of that relay, an address move included, and there is no in-app repair. It needs a bug or custody damage to happen. | Wave 4 or 5, wizard |
| S-12-LEGACY | Note rows turned on before this build have no `before_fps` list, so their `people_before` count still drops only with "New files for everyone". | Wave 4, wizard |
| R-ROT-7D | `fold_upload` still drops a failed raise of the sequence counter to the helper's own sequence (`.ok()`). Only an older helper that derives its own sequence can be ahead, and the counter was recorded before the call. | Wizard, next touch |
| RUI2-2-RACE-TEST | The fix for W1B-RUI2-2 (1) is in (the people count is taken after the helper call, just before the save, in `write_gittag` and `write_dns`), but no test covers the race. | Wizard, next touch |
| REV2-3-FOLLOWUP | A rebuild rung that fails after the new server is built and before the publish (the re-sign fails, say) still returns an error with no history row. The record now names the new server, but the history and the signed pack do not. A "finish this rebuild" retry (sign and record only) would close it. | Wave 5, wizard |
| ROTATE-ERR-CODES | Done in the second closing round (2026-12-05): the screen maps `E_ADDRESS_MOVE_UNDONE` and `E_ROTATION_NOT_RECORDED` (`client-ui/src/publisher/failureText.ts`), an inner `E_CUSTODY_LOCKED` shows the unlock sentence again, and after a move that stands but was not recorded the sheets close their danger button. What the screen still cannot say is in the rows UNDO-LEAKED, NOT-RECORDED-FACTS and BLOCKED-REASON-WORD. | Done; the rest was built in wave 2 lane 2G |
| STANDBY-NOTE-OUTCOME | Done in the second closing round (2026-12-05): the standby code sheet reads `note_outcome` (`standbyNotTold` in `AddonsSection.tsx`) and says "not told" or "could not confirm" for a relay with no refresh address. The rest is the row STANDBY-SECOND-WRITE. | Done; the rest was built in wave 2 lane 2G |
| S-9-TLS | The disguise change: `relay_rotation.rs` still computes `files_can_learn` from the refresh addresses only, and `RotateTlsSummary` has no `note_outcome`. The screen overrides the headline from the GitHub row read before the change and says "once it is written". Wanted: `note_outcome` on `RotateTlsSummary`, as on `RotateExecuteOutput`, so the result can say written. | Wave 4, wizard and publisher screen |
| S-16 | (b) "Add two refresh addresses below, then rebuild the files" (`pub.fresh.pack.not_healing.body` and `.body_dated`) is a next step that does not work: adding an address signs nothing, and making a person's file signs again only when the relay's identity or the publisher name moved (`relay_identity.rs` heal_after_reply). Needs a wizard change (sign again when the address set first meets the floor, or on Save) before the sentence can stay. (a) "The files people are holding can repair themselves. They carry N refresh addresses" is said from `mirrors_in_pack`, the stamp of the last signing, also about files handed out before it. A true "files you made since {date}" needs one stored time from the wizard. | Wave 4, wizard and publisher screen |
| REV2-2-CONFIRM | The address-change confirm sheet still says people find the new address by themselves from `mirrors_in_pack > 0` alone. When a refresh address was removed since the last signing and fewer than two companies are left, the move signs a pack with none and sends nothing (REV2-1), so the sentence is false before the move. The result sheet is fixed. A true confirm sheet needs a wizard fact "the configured endpoints meet the floor" in `wizard_freshness_status`. | Wave 4, wizard and publisher screen |
| REV2-5-FOLLOWUP | A GitHub row with `carried_document` true and a non-empty `sign_code` (a move whose note could not be signed) shows only "Last updated ...". It names no problem and no next step. A line "the last note still names the file from before the move" plus the sign_code next step needs a new key. | Wave 4, publisher screen |
| L6-NO-EPOCH | The address-change sheet treats a GitHub row with no `epoch` (written by an older build) as "cannot tell" and shows the no-self-heal sentence until the next note write. The safe side; accepted. | Accepted limit |
| HARNESS-GAPS | No harness scenario for the Google-only relay, the disguise sheets (`body_note`, the Google variants) or the standby "not told" line; unit tests only. The rotation progress step names reach no screen (no listener in client-ui); if one is added it should read the result codes, not the step messages. | Wave 4, publisher screen |
| UNDO-LEAKED (1c) | When giving back the NEW address of an undone move fails, the error is wrapped as Pricing: the screen cannot name the second billing address, and an inner `E_CUSTODY_LOCKED` arrives as cause `error`, so the unlock sentence is lost. Wanted: the leaked floating-IP id as a third tail word of `E_ADDRESS_MOVE_UNDONE`, and the inner `E_` code taken before `unwind_failed_rotation` wraps the error. Until then every undone message ends with a line that says to look for a stray reserved address at the hosting company. Details in `build/finish/wave-1c/handoff.md` items 1 and 4 (ignored by git; copy the shape into the wave's brief). | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| UNDO-RESTORE-ERRORS (1c) | `unwind_failed_rotation` swallows a failed record restore and a failed `SignedState::restore`, then gives the new address back anyway. If the record cannot be put back, the app still names an address that is gone. Wanted: when the record cannot be put back, do not give the new address back; answer that the move stands. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper. The old address such a move keeps (`undo_failed`) is never shown as safe to give back on a confirmation; it becomes `not_told` when a later move records its history row (review G-1, fixed 2026-12-08, row UNDO-FAILED-SAFE in the wave 2 table). |
| NOT-RECORDED-FACTS (1c) | `E_ROTATION_NOT_RECORDED` does not say whether people were told, so the screen says "Daal cannot tell whether the people you share the relay with were told about it". Wanted: the rotation's `note_outcome` and whether enough refresh addresses took it, as two more tail words. Its Rust sentence "the relay's note or refresh addresses may already name the new address" is false for a relay with no refresh address whose note was not written (Details text only). | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| STANDBY-SECOND-WRITE (1c) | `addon_standby.rs` `promote()` reports the outcome of the FIRST GitHub write; the second write after the state is Promoted is thrown away. The code sheet therefore says "could not confirm" for `not_written`. Wanted: fold the second write into `note_outcome`, and carry `prior_pack_had_refresh_addresses` on `StandbyPromoteResult` so the sheet need not read `wizard_freshness_status` before the switch. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| BLOCKED-REASON-WORD (1c) | When `freshness::publish` itself fails with a coded error on a relay with refresh addresses, the reason word is always `sign_failed` and the code rides only in the detail. An undone move then shows the generic failure sentence, and the warning of a completed move says "Daal tries again" also for a locked key store. Wanted: the code in lower case as the reason word (as `mirrors_short` already does). The over-budget detail text also still tells the person to check the new address, which no longer exists after the undo. | Built 2026-12-05, wave 2 lane 2G (`specs/address-moves-v1.md` part B); not seen on a phone or with a real helper |
| HELPER-IP-IN-UNDONE (1c) | An inner `E_HELPER_IP_STALE` or `E_HELPER_IP_MISSING` inside `E_ADDRESS_MOVE_UNDONE` gets a try-again line but does not open the helper-address repair card, because `runMgmt` reads only the outer code. | Wave 4, publisher screen |
| NOT-RECORDED-TITLE (1c) | After a move that stands but was not recorded, the address sheet hides its confirm text and closes its danger button, but its title still asks "Change the address of {relay}?". Seen by the lead in the harness. A title for that state is owed. | Wave 4, publisher screen |
| CALM-TEXT | The owner, 2026-12-05: "I see a lot of text. This is not our convention." The publisher sheets of wave 1 and its closing rounds carry paragraphs (the address-change confirm sheet shows six). Rule: `docs/style/screen-text.md`. Wanted: every publisher and recipient screen brought under the rule: one line per state, the next step as a button, the rest behind Details; English and Persian; seen in the harness in both languages before any phone. New text of wave 2 follows the rule from the start. | Done 2026-12-09 by the CALM-TEXT pass. What it left open: `docs/style/screen-text.md`, "Known debt" |
| FA-DIGITS | Seen by the lead in the harness in Persian (2026-12-05): some counts on the publisher pages were drawn with Latin digits inside Persian sentences. `pub.keep.addresses.count` and `pub.danger.address.confirm.count` are fixed (they go through `num` in `client-ui/src/publisher/ui.tsx`). Other `String(n)` values inside translated sentences on the publisher pages were not searched for; every count should go through `num`. | Wave 6, Persian and publisher screen |
| FA-EMPTY-FILES | `client-shared/i18n/mobile.fa.json` has 100 of 104 values empty and `onboarding.fa.json` 119 of 119, so the app falls back to English there (`client-ui/src/lib/i18n.ts`). Find out which of these keys a screen still shows, write Persian for those and delete the rest. | Wave 6, Persian |

## Left open after wave 2 (filed 2026-12-05, repair round 1; 2026-12-09, review rounds and gate)

What wave 2 did not build, from the lane reports, `build/finish/wave-2/handoff.md`
and lane 2G's design (now kept as `specs/address-moves-v1.md`). `build/`
is ignored by git, so this table is the only record that stays. Rows
are in order of harm.

The rows marked G-2, G-4 and G-6 were added on 2026-12-08 from the wave
2 review and checked against the code after its repair round. G-1 and
G-3 were fixed in that round (wave 2 table, rows UNDO-FAILED-SAFE and
KEPT-UNNAMED-REFRESH).

The rows from STANDBY-PLAIN-CAUTION on were added on 2026-12-09 from the
second review round and the wave gate.

| Id | What | Wave or lane |
|---|---|---|
| KEPT-NO-CARRIER | **A cut-off case.** A relay with no GitHub switch on and no refresh address still gives the old address back at the end of an address move (decision D5 of `specs/address-moves-v1.md`), so every file stops at once and nobody can be reached through the app. Keeping the old address until the person has sent new files would be kinder; it changes the confirm and result sentences. Owner decision. | Wave 4, wizard and publisher screen |
| KEPT-ONE-CARRIER (G-2), decided 2026-12-09 | Closed 2026-12-09. The update counts as confirmed out only when every carrier that is on is confirmed (`carriers_verdict`, `commands.rs`), in the move, the card and the give-back. Wizard tests green; not seen on a phone (`docs/phone-checklist.md`, lane 2G-app G1 and G18). | Closed |
| KEPT-PACK-NOT-UP (G-4) | Closed 2026-12-09 (carrier rule, then the pack check, Q2). An R2 or Pages pointer, and a GitHub note that only names the download address, counts only while the current signed pack is seen at the current, usable download address (helper verb `pack-look`). The cut-off is closed. Follow-ups: PACK-FETCH is closed; the upload half is W3-9-UPLOAD. | Closed |
| MOVE-KILLED (G-6) | **A cut-off case, now a small window.** The repair round (2026-12-08) lists the old address on the card before the record names the new one, and the new address of an undone move before its give-back (`commands.rs`, "LIST FIRST, REMOVE ON SUCCESS"). One window is left: an app killed after the helper attached the new address and before the wizard stored the record leaves the new address attached and billed, in no record and on no card, and the next open does not find it. Same family as REV2-3-FOLLOWUP and UNDO-UNFINISHED-REPAIR. | Wave 4 or 5, wizard |
| WORDS-APPROVE | The 2048-word check-word lists are candidates. The owner has not read `fa-2048.txt` or `en-2048.txt`; nobody wrote the approved line into `STATUS`. Notes to read first: `bundle/go/publisher/wordlists/tools/owner-reading-notes.md`. The APK script refuses a family build until then (decision 5). | Owner, queue step 6 |
| WORDS-EN-FORMS | Open questions in `bundle/go/publisher/wordlists/STATUS`: the English list has many plural, -ing and -ed forms (bottles, kittens), some words may be unfamiliar to a second-language reader, and no person has heard a pair of either list said aloud (all sound checks were machine readings judged by a language model). Owner decides before approving. **Done 2026-12-09: the owner approved both lists as they stand; the forms stay.** | Owner, queue step 6 |
| OLD-APKS | Old APKs lie in the project folder: `build/daal-latest.apk` and `client-shell/tauri/src-tauri/gen/android/app/build/outputs/apk/universal/release/app-universal-release.apk` (both 118 MB, 2026-12-05 07:24, before wave 2: Android backup on, an x86 slice, old check words) and `.../apk/arm64/release/app-arm64-release.apk` (2026-11-19). None may be handed out. Delete them before the first `build-apk.sh` release run, so the only APKs are in `dist-release/apk/`. | Lead, before queue step 7 |
| ANDROID-RESTORED-DB | Android backup is now off, but a phone that was backed up before this build may restore an old publisher database whose wrapped keys this phone cannot open. What the app should then say and do is not decided (item ANDROID-backup). | Wave 5 or 6, wizard and publisher screen |
| FAKEWORLD-L3 (more) | Besides the floating-address and standby endpoints of row FAKEWORLD-L3: a tag write whose answer is lost, the kept give-back with the real helper, and a second address move while an old address is kept. Not tested by anything yet: the real `SubprocessRunner` reading `E_ADDRESS_IN_USE` from a real helper; a whole move with the real helper; a relay rebooted while it keeps an old address; GitHub applying a tag write whose answer was lost. | Not built in wave 3, for the reason in row FAKEWORLD-L3 (the 443 probe; a network namespace or a probe-port setting in the helper). Still open |
| KEPT-AUTO-HINT | The card says when a kept address is safe to give back only while the Relays page is open. A notice on app open ("an old address can be given back now") was not built. No automatic release, ever. | Wave 4, publisher screen |
| KEPT-ID-CHECK | `floating-ip release` trusts the stored pair of id and address. Reading the address of the id from the hosting company before the relay is told to drop it would catch a wrong pair. Needs one adapter method. | Go deploy lane, next touch |
| KEPT-REVERT | After an address move whose old address was kept, "revert" is still refused, although the previous pack still works. Allowing it needs the give-back to refuse while the active pack names that address. | Wave 5, wizard |
| KEPT-L5 | A rebuild at another hosting company turns kept addresses into left addresses, but the stored hosting key is then the new company's, so "Try again" looks in the wrong account. The card should say to release them at the old company. | Wave 5, wizard and publisher screen |
| KEPT-MIRROR-CHAIN | "Safe to give back" asks for an update confirmed for the current pack. After two moves in a row an older kept address may be safe earlier. The rule errs on waiting. | Accepted limit |
| PUB-4 (rest) | `refresh_note_published` still means "signed" for a relay with no refresh address in the results of the disguise change, the Cloudflare add-on, the report key and the standby add. Only the publish report and the standby switch say what the GitHub write did. | Wave 4, with S-9-TLS |
| ROW-SIGN-CODE | The GitHub row keeps `sign_failed` for a publish that failed with a coded error (a locked key store); only the rotation's warning carries the code. The row has no sentence for it (see REV2-5-FOLLOWUP). | Wave 4, publisher screen |
| HELPER-KILLED-NOTE | A `note-gittag` helper killed by a signal still reads as "may have been written" with no way to know. A marker line before the tag request would make it exact. Rare. | Go deploy lane and wizard, wave 4 |
| UNDO-UNFINISHED-REPAIR | After a move that could neither finish nor be put back, the only way to finish is another address change. A "finish this move" action (sign and publish only) would be cleaner; same shape as REV2-3-FOLLOWUP and PACK-MISSING-RESIGN. | Wave 4 or 5, wizard |
| UX-28-REST | Two parts of item UX-28 no lane took (as the item check wrote them; not re-checked): a partial import with no usable way relies on the engine refusing it, and one flow takes 8 taps instead of 7 with an unfinished second relay. | Wave 5 or 6, screens |
| KEEP-NAME-HINT | The 180-day rule for refresh address names (`specs/update-ladder-v2.md` 6.2) is in the papers (`docs/pilot/publisher.md`, threat model 4.6) but not on screen. Lane 2F proposed `pub.fresh.remove.keep_name` for the "Remove this refresh address?" sheet; it was declined as two long sentences against `docs/style/screen-text.md`. A one-line version, or a line behind Details, is wanted. | Wave 4 or 6, strings owner |
| DIAG-1-TIMES | A diagnostics report carries times finer than the hour: `route_health[].cooldown_until` to the nanosecond, `recent_errors[].time` to the second, and pasted route ids carry the paste time to the second. A report pasted into a messenger could be lined up with a relay's or a network's logs. Suggested: round both to the minute; pin it in `core/abi/diagnostics_redaction_test.go`. Engine decision; no engine lane in wave 2. | Wave 4 lane 4C or the owner |
| RELAY-LOGS-FACTS | Lane 2F read the pinned sing-box (v1.13.12) source for RELAY-LOGS: at level info it logs "inbound connection from <source address>" (`common/listener/listener_tcp.go:108`) and "[<user>] inbound connection to <destination>" (`protocol/vless/inbound.go:181`; the same in naive and hysteria2). So a relay-v1.6.0 journal holds the phone's address, the person's number and each destination. Closed 2026-12-09 for relays built from this tree (wave 3, lanes 3A and 3B): the first-boot sing-box config logs at `fatal` with no timestamp (`relayconf.go`) and the 1.7.0 management program heals the level on every rewrite; journald is volatile (16 MB, two days, no syslog forward), rsyslog is stopped, ufw logging is off and the provisioning-time logs are cleared after the 300-second window (`v2.yaml.tmpl`). Proof: rig op `journal` (worlds journal and journal.pinned green, red with the first-boot level set to info). Relays already in the field keep logging until rebuilt (RELAY-LOGS-OLD). | Closed |
| C2-APK-JOB | No CI job builds the APK. | Wave 6 or after the move |
| CI-PIN-HASH | `.github/workflows/gate.yml` takes its actions by tag (`actions/checkout@v4`, ...), not by commit hash. | Wave 6 or after the move. **Done 2026-12-11 (wave 7 L0)**: every action in `gate.yml` is taken by commit hash with its tag in a comment; JUnit now comes from a cache keyed on its SHA-256 with a retrying fetch and a second mirror |
| GATE-UNRUN (rest) | The tests of `client-shell/tauri/src-tauri` and of the platform plugin run in no gate; `src-tauri` does not compile on this laptop (no GTK development packages). | Owner decides where; wave 6 |
| RACE-SINGMUX | `./daal race` runs the core tests with default tags only, so the upstream sing-mux race under `-tags singbox` is left out, not fixed. A whole race run of core has not been seen green since the fixture fix. | Wave 5 lane 5C. **Partly done 2026-12-11 (wave 7 L5e)**: see MP-41: `./daal race` now has the singbox engine pass; **Done 2026-12-11 (Heavy)**: the three tests that fire are named and only they skip; `./daal race` ran green, both passes |
| FP-7-FA | The publisher's one page (`docs/pilot/publisher.md`) is English only. | Wave 6 lane 6D, if the owner wants it |
| RECIPE-WORDS-CALL | `docs/family-relay-recipe.md` step 7 says to check the check words "by phone or in person", and so does the trust question on the recipient's screen (`trust.body` in `client-ui/src/i18n/en.json` and `fa.json`: "Check these words with them, by phone or in person."); the pilot papers say in the same encrypted chat or a voice call inside that messenger, never a plain phone call (decision 2). Open question 5 of the threat model. Make the recipe, the screen sentence and the pilot papers agree once the owner answers (the screen sentence needs the strings owner and Persian). | Owner, then papers |
| KOTLIN-EXTRA-TEXT | `OpenedFiles.kt` and `vpn/OpenedIntent.kt` in the platform plugin still read shared text. With the share-text target gone nothing sends it, so it is dead code. | Wave 6 lane 6A. **Done 2026-12-11 (wave 7 L1)**: EXTRA_TEXT is not read; `Opened.Text` is gone; a SEND with no file is not taken (JVM test) |
| FP-RENDER-ANYLEN | Go's `RenderFingerprint` still takes word lists of any length, because `bundle/go/bundle/sbp_test.go:128` passes 4-word lists. Every product caller passes the pinned 2048-word lists. To make it refuse other lengths, move that test to the real lists first (as package `bundle_test`). The Rust side has the same modulo: `render_words` in `client-shell/tauri/bundle-rs/src/fingerprint.rs` (`words[i % words.len()]`), reached through the public `render_fingerprint` (bundle-rs `lib.rs`). Short test lists are passed at `bundle/go/bundle/sbp_test.go:128`, `bundle/go/importer/importer_test.go:76` and bundle-rs `fingerprint.rs:134`. The fix refuses lists that are not 2048 words in both languages (finding W-8). | Engine, next touch. **Done 2026-12-11 (wave 7 L0)**: Go `RenderFingerprint` returns an error and Rust `render_fingerprint` returns None unless both lists hold 2048 words; no modulo left; tests moved to the real lists. The Rust tests wait on a cargo run |
| BUNDLE-RS-DEP | The wizard compiles `bundle-rs/src/checkwords.rs` through `#[path]`, because bundle-rs is only its dev-dependency. Optional: make it a normal dependency. Same code either way. | Wizard, next touch |
| I1-SWIFT | `client-shell/tauri/plugins/daal-platform/ios/PacketTunnelProvider.swift` is orphaned (no iOS app in the tree). | Wave 6 lane 6A. **Done 2026-12-11 (wave 7 L0)**: deleted; the plugin README and `docs/platform-reality.md` say so |
| DOC-CITES | Tracked files that cite working notes git ignores. Copied this round: the kept-address design and the wave 1 closing-round shapes into `specs/address-moves-v1.md`, the harness notes into `docs/harness-scenarios.md`; the checklist and the ladder spec point there. Still citing `build/`: code comments (`design-2G ...` and `build/finish/wave-1b/shapes.md` in the wizard and the publisher screens, `harness-how.md` in `client-ui/src/harness/scenarios.ts`). The pilot papers' citations (`docs/threat-model/threat-model-v1.md`, `docs/pilot/recipient-en.md`, `docs/pilot/family-test-plan.md`) were fixed in repair round 1 (2026-12-08). Also `client-shared/branding/README.md:72` still says AppVeyor runs `tools/gen-assets.sh` (the file is deleted). Details in `build/finish/wave-2/handoff.md`. | Lead, or each path's next lane. **Partly done 2026-12-11 (wave 7 L0)**: the branding README no longer cites AppVeyor, and the harness scenario comments cite `docs/harness-scenarios.md`. Left: about 45 other code comments that cite `build/finish/` notes (`git grep build/finish -- client-ui/src client-shell`) |
| PERSONAL-DATA (P-12) | Queue step 15's secret scan does not look for personal data. Removed from the papers on 2026-12-08: the test phone's home internet address, the wireless adb address, the exact models of both test phones, a personal mail address and home-folder paths (frp-45 handover, D-1 handover, platform-reality, phase 45 gap page, backlog-post-45, blackout-tier and adaptive-cover-names plans, the 2026-Q3 gate history). Still in the tree: the same mail address as the default author in `tools/deploy-landing.sh` lines 76 and 78 (handed to the lead). Before the move, also search the snapshot for addresses, phone models, mail addresses and `/home/` paths, not only for keys. | Lead, queue step 15 |
| APK-PATH-REMAP (A-04) | Fixed 2026-12-09, wave 2 repair round 2: `tools/release/build-apk.sh` builds the app library through a generated RUSTC_WRAPPER that adds `--remap-path-prefix` for the home folder, the cargo home and the project folder (the Tauri CLI replaces `CARGO_TARGET_*_RUSTFLAGS`, so that way does not work), and `check_apk` refuses any of the three libraries that holds one of those paths. Seen on the arm64 compile-only build of 2026-12-09 (0 such strings). Left: the arm32 app library has not been built with it yet (the check stops the build if it fails), and a plain `npx tauri android build` outside the script still ships the folder names; one comment line in `client-shell/tauri/src-tauri/.cargo/config.toml` should say so. | Lead, first release run (queue step 7); the comment with the next src-tauri touch |
| APK-SIZE (A-02) | Proven 2026-12-09 by `build-apk.sh --compile-only`: nothing under `assets/resources/`, and the arm64 APK is 34,228,063 bytes (it was 46,558,200). The papers said "about 40 MB"; `docs/phone-checklist.md` walk step 0 and lane 2A check 6 and `docs/pilot/install-handover.md` open question 1 say "about 34 MB" since 2026-12-09. The arm32 size is not measured. | Lead, the first arm32 build (queue step 7) |
| TEST-KEYSTORE (A-09) | `client-shell/tauri/src-tauri/gen/android/daal-phase45-test.jks` is still in the project folder. The APK script warns about it on every run and refuses any key store inside the project folder. Delete it. | Lead, before queue step 7 |
| FACADE-COMMENTS (R2D-9) | Three comments name gomobile facade files that were deleted (decision 31): `core/abi/delegate.go:5` (`delegate_gomobile.go`), `core/abi/wasm.go:5` (`wasm_gomobile.go`), `core/rendezvous/push.go:36` (`core/abi/push_token_gomobile.go`). Drop the names. | Engine, next touch. **Done 2026-12-11 (wave 7 L5e)**: the three comments now name the platform side of the ABI |
| REDACTION-REST (R2D-2) | The rest of R2D-2: the redaction gate builds a report from a store, but not from a store with a signed pack, and not a report taken after an automatic connect. Both shapes can carry fields today's sample does not. | Wave 4 lane 4C, with DIAG-1-TIMES |
| VITE-DIRTY (2C-R6 a) | The build id fallback in `client-ui/vite.config.ts` (`shortCommit`, used when `DAAL_BUILD_COMMIT` is not set) never adds `-dirty`, so a dev or desktop build from a changed tree shows a clean commit id in Settings. Wanted: append `-dirty` when `git status --porcelain` prints anything. Part (b), the APK script's dirty test, is lane 2A's. | Screens or lane 2A, next touch. **Done 2026-12-11 (wave 7 L0)** (part a): `shortCommit` appends `-dirty` when `git status --porcelain` prints anything |
| CALM-TEXT-RUN | The screen-text pass is prepared: brief, helper and workflow script under `build/finish/calm-text/` (git ignores it). It runs right after the wave 2 commit. | Done 2026-12-09: the pass ran in four runs (the first was cut by a network outage) |
| CALM-TEXT-PIN | `recipient.import.sbpx_pin_required` is gone from the string files (CALM-TEXT pass, 2026-12-09). Left: `unlockSecrets` is still declared in `client-shared/contract/d2-contract.ts:326`. | The contract line with 6A. **Done 2026-12-11 (wave 7 L1)**: `unlockSecrets` and `UnlockResult` removed from the contract |
| HARNESS-NARROW (2C-R5) | The check words sit two across on a narrow phone (`CheckWords.tsx`, tests in `wave2Screens.test.tsx`), but nobody looked at the send sheet and "Your check words changed" in the harness at 320 and 360 px wide, in both languages. | CALM-TEXT pass or queue step 7 |
| PICKED-LAUNCH-SWEEP | At launch `opened.rs` `install` clears only `staging/opened/`. A copy in `staging/picked/` or `staging/sbpx/` left by an app killed before the import finished stays on the phone until the next file is released. Wanted: clear all three at launch, with a test. | Wave 5 or 6, src-tauri. **Done 2026-12-11 (wave 7 L1)**: `install` clears every releasable staging dir (`clear_staged`); test `launch_clears_the_unsealed_and_picked_copies_too` (runs where src-tauri compiles) |
| G7-STDERR-TAIL | Review G-7, left open by the repair round: whether a `note-gittag` helper crashed is read from the stderr text the bridge keeps (`go_helper_crashed` in `freshness.rs`, the `stderr_tail` of `cli_bridge.rs`). Lines that parse as progress events are not kept. Make sure the panic line always reaches that text, with a test of a crash after the tag write. | Wizard, wave 4 |
| APPSSCRIPT-5XX | Open point of the Go helper's repair report (wave 2): the Apps Script (Google) channel does not try the plain route after a 5xx answer. Filed as reported; the papers lane did not find the place in the code. | Go deploy lane or engine, wave 4 |
| STANDBY-PLAIN-CAUTION (P-01, P-02) | **A safety sentence that is missing on screen.** A plain standby code is the standby address itself (it is shown after a removal without new files, or with a File for everyone). The sheet under it now says only "Send this code to everyone" and names no channel, while the sheet under a wrapped code says SMS is fine. Only `docs/pilot/publisher.md` step 2 tells the publisher to send a plain code in the encrypted chat only. Wanted, within `docs/style/screen-text.md`: one short caution, or a visibly different sheet, in English and Persian. Then `docs/pilot/publisher.md` step 2, threat model 4.5 and checklist 2F section 10 row 3 quote the new words. | Strings owner. The CALM-TEXT pass (2026-12-09) did not add the caution: the plain code's sheet shows only "Send this code to everyone" and "In Daal they choose “I was sent a code”."; the wrapped code's sheet adds "SMS or a call is fine." |
| PILOT-FA-WORDING (P-18, RP-9) | Applied 2026-12-09: the three Persian lines the Persian agent wrote (`docs/pilot/recipient-fa.md` lines 68 and 126, `docs/pilot/consent-family-test.md` line 70), copied as written. Three more sentences read as translation (the «دامنه» sentence, the «فایل‌ها» ← ⋯ sentence, «همان اسمِ بند قبل»); the owner's read decides. | Owner's read, queue step 8 |
| PILOT-CODE-PATH (RP-10) | The papers tell a person who got a standby code to choose "Add my file", then "I was sent a code". A person with a file has no "Add my file" button: on Home it is ⋯, "Add another file"; on Files it is +. Places: `docs/pilot/publisher.md:115`, `recipient-en.md:169`, `recipient-fa.md:126`, `docs/phone-checklist.md` 2F section 7 row 1. Look at the phone first, then write the path. | Pilot papers, at queue step 7 |
| PILOT-KEPT-NONE (RP-11), wider | `docs/pilot/publisher.md` step 5 says never to press "Give it back anyway". Narrowed by the pack check (2026-12-09): an R2, Pages or note-only relay leaves "Give it back anyway" once the file is put at the download address and the update is sent. Still open: where someone needs a new file the card reads "Give each person a new file first.", and an unusable download address (W-7) leaves only "Give it back anyway". The page must describe the file step, and for the rest: give the files, check that each person connects, then press it. | Pilot papers. **Done 2026-12-11 (wave 7 L0)**: step 5 lists each line and its step, and when to press "Give it back anyway" |
| RECIPE-REFILE (RP-12) | `docs/family-relay-recipe.md`, "If a step was done out of order": the paragraph about a removal does not name "Give the others new files" / "New files for everyone", does not say that a person's old file stops the moment the new one is made, and does not say to do it the same day. | Papers. **Done 2026-12-11 (wave 7 L0)** |
| SPEC-MOVES-STALE (RP-7) | Closed 2026-12-09. The carrier and pack-check rounds brought `specs/address-moves-v1.md` up to date; the last two lines (SPEC-LOCK-CLAIM: the lock paragraph and the line that a kept address cannot be made on purpose on a phone) were fixed with the relay-lock repair. | Closed |
| BUILD-DOC-STALE (RP-13) | `docs/build-and-release.md` was corrected on 2026-12-09: the hook runs `release-check` with `DAAL_GATE=1`, it then counts only `build/test/libdaalcore.so` and fails with no engine, a missing `nm` always fails, and outside a gate run every engine present is counted. Left: the caveat in `specs/engine-abi-v1.md` still says it is run by hand and only warns with no engine. `docs/release-runbook.md` step 12 does not say: new files that are not added make the tree dirty, a key store inside the project folder is refused, a second run while one builds is refused, Gradle's own APKs are deleted after the run, and the first run after 2026-12-09 rebuilds the Android Rust once. | Papers. **Done 2026-12-11 (wave 7 L0)**: the engine-abi caveat matches `release-check`; runbook step 12 lists what the script refuses |
| NOT-RECORDED-DETAILS (RR-6) | Closed 2026-12-09 (carrier rule). The Details sentence and both words follow the shared rule; the fifth word counts only addresses the files name. Wizard tests green. | Closed |
| RESTORE-WORDS-TEST (RR-7) | The test for "no 'Your check words changed' after a restore" calls `wordsKnown` itself and would pass with the fix removed; the test for a new relay is a pattern over the source. One path still shows the false notice: a restore finished later from another page after the app was closed in the unfinished state. Wanted: drive `RestorePage` in the test, and mark the relays where the restore notice is first shown. | Screens, wave 5 with the restore work |
| KEPT-STATE-LINE (RR-9) | The kept block shows one state line, taken from the first old address (`DestroyAddresses.tsx`), and only under that address. Since CALM-TEXT a safe address has no state line, so a safe first address hides the wait line of a later one: with two old addresses, the second can show "Give it back anyway" with no line that says why (for example "Give each person a new file first."). Buttons and sheets are right per address. Wanted: a wait line under each old address that is not safe, or the line from the first one that is not safe. | Publisher screen, wave 4 |
| KEPT-UNDO-STUCK | An address listed as `undo_failed` is never called safe until a later address move records its history row. It stays that way after a re-sign that is not a move, and after an app killed between the history row and the rewrite. The person can only use "Give it back anyway". This is the safe side. | Accepted limit; wizard, wave 4 if wanted |
| RELEASE-UNMOUNT-TEST (RR-8) | The releases added for 2C-R1 when a page or the add sheet goes away (queued opened files in `openedFile.ts`, the picked copy in `AddSheet.tsx`) have no test. | Screens, next touch |
| APK-ENV-LEAK (RR-4) | `build-apk.sh` clears `OUT_DIR MANIFEST APP_GRADLE FILE_PATHS` from the caller's shell, but the scripts it runs also read `APP_DIR`, `MAIN_ACTIVITY`, `DAAL_KEYSTORE`, `PROGUARD_KEEP`, `DAAL_NAIVE`, `CRONET_LIB_DIR`, `ANDROID_API_LEVEL` and `DAAL_ENGINE_RES_DIR`. `DAAL_NAIVE=0` left in a shell builds an engine without the naive route and the checks pass. Add them to the unset line. | Lane 2A, next touch. **Done 2026-12-11 (wave 7 L0)**: all twelve names are on the unset line, with a self-test for each |
| APK-CANDIDATE-CMP (RR-5) | `build-apk.sh` compares the Go word lists with the Rust copies only when STATUS says approved. For candidate lists, which is every build today, it compares only line 1 of the two STATUS files. Run the two `cmp` lines in both branches, with a self-test case. The unit tests do catch a difference. | Lane 2A, next touch. **Done 2026-12-11 (wave 7 L0)**: `check_list_copies` runs both `cmp` lines for candidate and approved lists, with self-tests |
| APK-SMALL (RR-6) | Small points in `build-apk.sh`: with no `flock` installed the lock step says another run is building; `git status --porcelain \| head -1` under pipefail can stop the script with no line when the output is very long; the header says the commit id ends only in `-dirty` (also `-test`); the untracked-files rule and the builder-path check on staged libraries have no self-test and no check outside an APK build. | Lane 2A, next touch. **Mostly done 2026-12-11 (wave 7 L0)**: no `flock` stops with its own sentence (self-tested), the porcelain read no longer pipes into `head`, the header names `-test`. Left: a self-test for the untracked-files rule and the builder-path check |
| GATE-JVM-77 (RR-7) | `tools/test-android-jvm.sh` exiting 77 (a tool is missing, nothing tested) fails only with CI or `DAAL_REQUIRE_ANDROID_JVM_TESTS=1`; under the hook's `DAAL_GATE=1` it is a warning, so the hook can be green with the Android service tests not run. Use `is_gate_run` there if kotlinc and JUnit are on the build machine. | Gates, next touch. **Done 2026-12-11 (wave 7 L1)**: the script exits 1 instead of 77 under CI or `DAAL_GATE=1` (same test as `is_gate_run`, kept inside the script) |
| SCAN-FAKE-KEY (RR-7) | `core/abi/diagnostics_redaction_test.go` plants a made-up 43-character base64 value (`redactB64Key`) that a secret scanner will read as a key. Put it on the scanner's allow list at queue step 15. | Lead, queue step 15 |
| WORDS-CHECK-SKIP | `TestWordlistChecksAreKeptBesideTheLists` runs the list checks with python3 and skips when python3 is missing, so on such a machine the sound checks do not run and nothing says so. `__pycache__/` is not in `.gitignore`; a run of the list tools without `-B` leaves an untracked folder under `bundle/go/publisher/wordlists/tools/`. The old copy of the tools under `build/finish/wordlist/` is still on disk. | Gates and lead, next touch. **Mostly done 2026-12-11 (wave 7 L0)**: a missing python3 fails the test under CI (`CI` set) and skips elsewhere; `__pycache__/` and `*.pyc` are ignored. Left: deleting the old copy under `build/finish/wordlist/` (ignored by git, outside the lane worktree) |
| ANDROID-DEV-NO-CHECKS | `npm run android:dev` and a hand `tauri android build` run none of the library checks and no path rewriting; only `tools/release/build-apk.sh`, its dry run and the pre-push hook do. Never hand out a file from those paths. | Lane 2A, wave 6. **Done 2026-12-11 (wave 7 L0)**: said in `docs/build-and-release.md` |
| NAIVE-PROBE-ADDR | The naive side-probe test, now part of every `./daal test`, makes Cronet call connect() on a UDP socket to a public Google DNS address over IPv6. No packet is sent, but it names an outside address in a test. | Engine, next touch. **Not done (wave 7 L5e)**: the test names only loopback; the UDP connect() to 2001:4860:4860::8888 is Chromium's own IPv6 reachability probe inside Cronet. Removing it needs a Cronet option or a network namespace |
| WORDS-SEEN-ONCE | "Your check words changed" is shown once per relay, from a list on the phone. If the owner strikes words before approving the lists, relays already marked on the two test phones show other words with no notice. Only the test phones are affected; no family build exists. | Owner, queue step 6: tell the lead when the lists change |

## Left open after the screen-text pass (filed 2026-12-09, closing round)

The lead ruled on the closing round's four departures: CT-R1 (a refused give-back says what the look found), CT-R2 (`too_big` reads "Phones cannot get the file") and CT-R3 (no send step once the file is seen) are accepted. CT-R4: after an address move that no retry can fix, "Change address" and its cost line are gone and the other button says Close (ADDR-UNDONE-BUTTON, done). CT-R6: an old helper under a send result reads "Daal could not check your download address." (done). The 'More ways to connect' titles are now the protocol names; the owner kept them (2026-12-09).

| Id | What | Wave or lane |
|---|---|---|
| CALM-FA-FABLE | Fable re-reads every Persian value written by an Opus stand-in in this pass: fa-repair-1.md (104), fa-repair-2.md (1), fa-repair-3.md sections 1-4 (17 + 6). Fable also re-reads the 110 changed keys whose Persian is longer than the English, listed in build/finish/calm-text/fa-longer-close.txt, plus «آزاد کردن» against «همین حالا آزاد شود» for the two give-back buttons. Written by a stand-in, and rule 9 says Persian is never longer than the English needs. Wave 3 adds `build/finish/wave-3/fa-opus-w3.md`: the 22 new keys (`wiz.more.hy2.*`, `pub.more.sitename`, `pub.sitename.*`, `pub.health.cert.*`, `pub.health.release.*`), and the new product word «نام سایت» for "Site name", which the owner or Fable confirms. Fable is back 2026-12-15. | Screens or the named lane, next touch |
| LOCKED-ONE-FORM (RR3-4) | One form of the locked line on both danger sheets. The address sheet (failureText innerCause) has 'Close Daal and open it again.'; the rebuild sheet has 'Daal is locked. Close it and open it again.'. Same state, two wordings on neighbouring sheets. | Screens or the named lane, next touch. **Done 2026-12-11 (wave 7 L0)**: both sheets read "Daal is locked. Close it and open it again." (`pub.rotate.next.e_custody_locked`, `pub.setup.recover.why.custody_locked`); Persian in `docs/fable-farsi-review.md` |
| KEPT-RELOAD-PACKS-SEEN (CT-R8) | The Relays page reads the kept list again when NotesTickReport.packs_seen > 0 after the app-open pass. Until then a card that turned safe keeps the 'pack' wait line and offers only 'Give it back anyway'. Logic change, in handoff.md. | Screens or the named lane, next touch |
| PACKSEEN-MOVE-WHY | prior_address_kept_why 'pack_not_seen' (the wizard sends it, commands.rs:6294) is read by no screen. The packseen handoff proposed the Details line 'The new file is not at your download address yet.'. The packseen screen handoff item 2. Not in ruling D's list. | Screens or the named lane, next touch |
| KEPT-RENDER-TEST (RR3-1) | A render test, plus a harness scenario, of a refused give-back with look=not_found and look=redirect beside the reloaded card (wait 'pack' or 'none'). CT-R1 is proven only at key level. | Screens or the named lane, next touch |
| MYADDRESS-LOCK-FIELD (CT-R9) | MyAddress shows the password field when create() fails with a lock the mount check missed. Today the line sends the person to the sheet they are on. Logic change, in handoff.md. | Screens or the named lane, next touch |
| RENEW-REPLACE | A renew that replaces (not --ensure) after an address move or a disguise change, as the button for floor 4 on both results. Both results still carry only the step line 'Give each person a new file.'. | Screens or the named lane, next touch |
| RESIGN-ACTION | A sign-again action, or Daal re-signing by itself, for signed_pack_changed, no_signed_pack and pack_expired on the Keep and GitHub rows. No live-relay control re-signs. The screen can only state the problem. | Screens or the named lane, next touch |
| PEOPLE-COUNT-ONE | One exact number of people who need a new file, from the wizard, for the GitHub and DNS rows and the address and disguise sheets. The screens fall back to 'Up to {n}' and can be too high. | Screens or the named lane, next touch |
| REBUILD-AUTO-RETRY | withHelperIp re-runs a whole rebuild or disguise change by itself on E_HELPER_IP_STALE or _MISSING. Both codes can be raised after the old server is deleted. Safety, not words. | Screens or the named lane, next touch |
| REBUILD-DELETED-CODE | One code for 'the old server is deleted' on every failure after run_reprovision, plus a re-read of the relay. Only then can the sheet say 'was deleted' instead of 'may be deleted'. | Screens or the named lane, next touch |
| KEEP-ROW-BUTTON | The GitHub row's 'Add a download address under “Keep files working”.' becomes a button that opens that page (OWN-10) It is the last prose step in the relay-notes problem states, which are the heaviest relay pages (en 63, fa 68). | Screens or the named lane, next touch |
| SHEET-FOOTER (OE2-18) | One footer order for every confirm and result sheet. Not taken. Needs a rule in pattern.md and edits in four groups' files. | Screens or the named lane, next touch |
| RCP-ADD-NEXT | 'File not added' Try again; a next step after 'Don't use this file'; 'Open Settings' for a blocked camera; an unlock field on the paste path; a result shape for 'Code accepted.'; one toast key per refresh answer. recipient-add handoff items 1-4, 6 and 8. | Screens or the named lane, next touch |
| PUB-SETUP-NEXT | A failed build cannot say whether a server is rented; the cancel sheet has no 'cannot be undone'; one button id for two states; no file button after a relay becomes the test relay; restore over relays not in the backup. publisher-setup handoff 1-6, 8 and 9. | Screens or the named lane, next touch |
| PUB-DAILY-NEXT | Person result with only Close when the file was not made; two buttons per row in the refile list; the remove sheet cannot tell whether a server was rented; a remove result that still costs money without retry; the report's stop reason. publisher-daily handoff 1-5. | Screens or the named lane, next touch |
| NETTEST-DESKTOP | The desktop shell reports another VPN, so the vpn_active refusal works there; 17 netTest.summary.* strings that no screen draws are cut. recipient-connect handoff 5 and 6. | Screens or the named lane, next touch |
| HARNESS-GAPS-2 | Scenarios for: key_only row, a failed 'Show the code', the failed standby key check, the own-server recovery card, a failed delete press, the locked account check, a blocked backup page, restore over relays not in the backup, renew result, refile offer and failed rows, unreleased addresses, links sheet states, the E_HELPER_IP_STALE disguise failure, the empty incomplete gone report, publisher-on (failed:1). New this round: pack_seen different, too_big, redirect, bad_address, network and helper_too_old; a give-back refused with look=network; the 'pack' card after it turns safe. Seen only in tables and unit tests, never as pictures. | Screens or the named lane, next touch |
| DEAD-KEYS-SWEEP | Unread keys with old words or em dashes (desktop banner_label/banner_source_*, addroute.fingerprint_*, skipped.*, subs.url_placeholder, home.mode_bulk_hint, skip_*_r, the onboarding catalogues, wiz.host.linode/own) L16 left them. | Screens or the named lane, next touch |
| DOCS-OUTSIDE-PAPERS | specs/address-moves-v1.md, specs/sbpx-import-v1.md and provider.go:840 ('See what is left on my account', now 'Check my account') quote gone words. Outside the papers agent's files. | Screens or the named lane, next touch. **Done 2026-12-11 (wave 7 L0)**: the two specs and the Vultr helper no longer quote gone words |
| CHECKLIST-1D-1.5 | phone-checklist lane 1D item 1.5 claims the real/empty line still shows after a failed write, but noteCarriesOf returns null when noteWriteFailed. The lane 2G intro also lacks the pack reason for a kept address. A check that does not match the code. | Screens or the named lane, next touch. **Done 2026-12-11 (wave 7 L0)**: 1.5 says nothing follows "Last update not sent"; the 2G intro names the pack wait |
| SIGNED-PACK-DESKTOP | pub.fresh.blocked.signed_pack_changed says 'on this phone'; it needs a _desktop twin if the desktop publisher shows the Keep panel. 2f4a550 said 'on this computer'. | Screens or the named lane, next touch |
| FA-DIGITS | backup.ts fills {n} without num() (a Latin '3' in Persian pub-backup-first-details), and StatusPill draws `${succeeded}/${results.length}` in Latin digits ('2/2' in fa pub-keep-pack-seen-*) Already filed. The second is seen for the first time in this round's scenarios. | Screens or the named lane, next touch |

## Left open after the carrier rule and the pack check (filed 2026-12-09)

From the gate checks of the carrier rule and of the pack check (helper verb `pack-look`), and from the two repairs of the relay lock that followed. `build/` is ignored by git, so this table is the record. Rows the gates closed are not repeated here. Rows that already stood in the wave 2 table (KEPT-ONE-CARRIER, KEPT-PACK-NOT-UP, PILOT-KEPT-NONE, SPEC-MOVES-STALE, NOT-RECORDED-DETAILS) were updated there. Open rows come first, in order of harm. The rows closed by the relay-lock round are at the end.

What a publisher will notice: on a relay with an R2 or Pages refresh address, or a GitHub note too big to carry the pack, every address move and standby switch keeps the old address. The card says "Put the relay's file at your download address, then send the update." Once the file is there and the update is sent, the card turns safe. A safe card turns back 72 hours after the last send. A change on a relay (a send, a move, adding or removing a person, a disguise change, removing the relay) now waits for a change already running there.

| Id | What | Wave or lane |
|---|---|---|
| DEPLOY-SO-PACK-LOOK | **Blocks any APK.** The staged `libdaal_deploy.so` on both ABIs has no `pack-look` verb and not the new address rule. A stale helper answers `helper_too_old` on every look, so no card turns safe on the file. Rebuild with `tools/build-deploy-android.sh` until `check-deploy-so-manifest` and the pre-push hook are green. | Lead, before any APK |
| SRC-TAURI-REAL-BUILD | **Blocks any APK.** `src-tauri` was only type-checked through a stand-in pkg-config (no GTK or WebKit dev packages on this host); nothing was linked. The commands of H-3 run on the blocking pool, and since the lock repairs `wizard_recipient_revoke` (second repair) and `wizard_relay_destroy` (third repair, RELAY-DESTROY-UNLOCKED) do too. The last two are code changes in `src-tauri/src/lib.rs` beyond comments; the lead should confirm they fit the "lock taken in a pool closure" exception. The type-check after the fourth repair returns rc 0 with the 5 old warnings. Names, inputs and outputs are unchanged (check-plumbing: 197 declared, 197 registered). A real desktop build must confirm it. **Reviewed 2026-12-11 (wave 7 L1, SRC-TAURI-POOL-REVIEW)**: both commands clone the `WizardCtx` and take the lock inside the wizard call, inside the `on_blocking_pool` closure; names, inputs and outputs unchanged. They fit the exception. The real build is still open. | Lead, on a host with GTK |
| RELAY-LOCK-REPAIR-2-REVIEW | Closed 2026-12-09. The review of the second lock repair ran, in its own copy with its own `CARGO_TARGET_DIR` (LOCK-REV3 and the live review LIVE-5). Its findings were fixed by a third repair (CDN-DOOR-UNLOCKED, RELAY-DESTROY-UNLOCKED, RENEW-REVOKE-GATE-TEST below). That repair was reviewed again (LOCK-REV5, LIVE6) and a fourth repair took the major (LOCK-REV5-1, SHARED-RECORD-STAGING below) and the small points. Wizard crate green after it: lib 697/697, key_opsec 4, paste_verification 17, publisher_alone_e2e 15 (a real run), schema_xref 2, no warnings; check-plumbing 197 declared, 197 registered. Left: the open rows after it (LOCK-DELETED-ROW-REST, CANCEL-CLEANUP-UNLOCKED, BACKUP-RESTORE-UNLOCKED, LOCK-HELPER-NO-LIMIT). | Closed |
| RELAY-DESTROY-UNLOCKED (LIVE-5) | Closed 2026-12-09. `relay_destroy_with` takes the relay's lock as its first statement, so a delete with the server and a "Remove from Daal only" both wait for a running change. `wizard_relay_destroy` now runs on the blocking pool, like `wizard_recipient_revoke`; its name, inputs and output are unchanged, and the Android app runs the same command list. A delete that waited hands the teardown the record the move made. Nothing on the delete path takes another relay's lock. Tests: `a_relay_delete_beside_a_move_waits_and_tears_down_what_the_move_made`, and "a relay deleted with its server" and "a relay forgotten on this phone" in `the_changes_to_a_relay_wait_for_each_other`; both fail with the hold removed. | Closed |
| CDN-DOOR-UNLOCKED (LOCK-REV3-1) | Closed 2026-12-09. `addon_cdn::posture` takes the relay's lock only around opening a door that waited for the first person. Under the lock it reads the row again and opens the door only if it still waits. `open_waiting_door` runs its test first, then reads the detail again and sets only `door_waits` and the three test fields; every caller holds the lock. Tests: `a_waiting_door_opened_beside_a_move_gets_the_new_address`, `a_fallback_switch_during_the_doors_first_test_is_kept` and `a_door_opened_while_the_check_waited_still_gets_its_test` (LIVE6-2), each shown to fail under mutation. | Closed |
| RENEW-REVOKE-GATE-TEST (LOCK-REV3-2) | Closed 2026-12-09. A gate test for "Renew everyone's files" beside the refile one: `a_removal_beside_a_renew_waits_and_stays_removed` (fails with the renew's hold removed). Moving the hold below the renew's people list read is caught only by `the_changes_to_a_relay_wait_for_each_other`, not by the gate test. | Closed |
| SHARED-RECORD-STAGING (LOCK-REV5-1) | Closed 2026-12-09. Every helper run that may run beside a locked change stages its file under a name of its own (`recipient_book::write_record_staging`, and the Cloudflare front and standby record files), removed when the run ends. Before, an unlocked check could write an old record over the file a locked signing had just staged, and the pack was signed with the old address. Tests: `an_unlocked_health_check_never_changes_the_record_a_held_signing_reads`, and `two_runs_on_one_relay_stage_two_files` in `addon_cdn` and `addon_standby`. The record files that keep a fixed name (the identity record, and the kept, unwind, rotate and release records) are written only under the lock. A run killed midway leaves its staged record behind, and such leftovers now pile up (STAGED-LEFTOVERS-PILE-UP); it holds no secret. LIVE6-1 (a delete test message) and LOCK-REV5-4 (the spec's unlocked list) done in the same round. | Closed |
| LOCK-DELETED-ROW-REST (LOCK-REV5-2) | A move that waited for a delete refuses a row the delete kept as decommissioned, before it rents anything (`a_move_on_a_deleted_relay_is_refused_before_it_costs_anything`). The standby add (rents a floating address) and adding a person (`recipient_provision`) do not check the status, so one queued behind a delete that kept the row could still run. The refusal is an English validation text, not a coded error (string files were out of scope). | Wizard, next touch |
| CANCEL-CLEANUP-UNLOCKED (LIVE6-5) | `wizard_cancel_and_cleanup` (forgetting a relay on this phone from the setup steps) stays on the main thread with no lock. Its callers are the setup steps and the custody screen, which shows only when custody needs moving, so no move can run there. Named in `specs/address-moves-v1.md`. Move it to the pool with a hold if a caller ever reaches it on a working relay. | Wizard, filed |
| BACKUP-RESTORE-UNLOCKED (LOCK-REV5-3) | Nit, not proven. `publisher_backup_restore` takes no relay lock. The reviewer asked for no change this round. | Wizard, filed |
| LOCK-HELPER-NO-LIMIT (LIVE-4) | Helper processes have no time limit on the Rust side. A helper that hangs while a change holds the relay's lock holds every other change on that relay with it. Since the third lock repair a relay delete waits behind it too (LIVE6-4, accepted). The fix is a time limit in `cli_bridge`; the reviewer asked for no change this round. | Wizard, next touch |
| PACK-ADDRESS-WORD (W-7, REV-3, Q5) | Stands, widened. A download address behind a redirect, a bad address, 100.64/10 and the odd numeric forms read as the `none` line ("Give each person a new file first."), yet fixing the address and sending works. The card names the costliest way out. Lead said later. | Wizard and screens, later |
| LOCK-WAIT-SILENT | A move or send started while the app-open pass runs an event for that relay waits for it (tens of seconds) with no progress event. The pass skips a held relay without saying so. Since the second lock repair a "Remove access" press during a move, a rebuild, a refile or a renew also waits until that change ends, which can be minutes. The person is removed afterwards, never lost. Since the third, a relay delete (either choice) waits the same way. The screen may look stuck. Safe side. | Screens, with a wait line |
| SCREEN-DOUBLE-SUBMIT | Now that these commands run on the pool, a remounted "Keep files working" panel or address-move sheet, or the disguise change and revert buttons, can start a second run. It waits for the first and is not dropped. Busy states should survive a remount. | Screens |
| KEPT-PEOPLE-OLD-ROW (RR-2a) | A GitHub switch row from before commit 676b630 holds `people_before` as a bare count with no list. A new file for each person does not lower it; only "New files for everyone" does. The card stays on "Give each person a new file first." The person did what the line asks and still needs "Give it back anyway". Nobody is cut off. | Wizard, wave 4 |
| KEPT-PEOPLE-BEHIND-LIVE (RR-2b) | The note check reads the stored `people_behind`. When the count could not be taken or saved, the older number stays, which may be 0. Take it live, and read "not known" as never confirmed. Falls back to the behaviour before the carrier rule; needs a failed row save. | Wizard, wave 4 |
| PACK-Q4-RESEND | Lead's Q4. The app-open pass may send the update again by itself before 72 hours run out, so a safe card does not fall back to "Send the update under “Keep files working” first." Today every safe card turns not safe 72 hours after the last send. | Wizard, filed |
| PACK-Q6-SETTLE | Lead's Q6. A settle time, and a look at each pointer's own document. | Wizard, filed |
| PACK-RESERVED-RANGES | 198.18.0.0/15, 240.0.0.0/4 and 64:ff9b:1::/48 are not refused as download addresses. 198.18/15 is the fake-IP range of Clash-style proxies, so refusing it could turn every look into `network`. Filed in the spec. | Lead's choice |
| KEPT-RESTORE-TIMES (R2R-6, Q7) | Filed only (lead's answer Q7). Bounded by the 72 hours and by the fresh look at the give-back. | Filed |
| W3-9-UPLOAD | The upload half of W3-9: Daal puts the signed file at the download address itself, then calls `packlook.Look`. Until then the publisher puts the file there by hand, and every move on an R2, Pages or note-only relay waits on that. | Carriers work, wave 4 |
| KEPT-RESULT-WORDS (K-9) | Changed. The screen work now maps `pack` (`pub.relays.kept.wait.pack`) and the `pack_seen` and `look=` words. The move result sheet still has no `pack_not_seen` detail: after a kept move it says "If the Relays page lists it, give it back there when it says you can." while the card names the file step. | Screens |
| NOTE-WHY-WORD | At a move whose note only names the download address, `prior_address_kept_why` stays `note_no_pack`; `pack_not_seen` would say more. The screen side of the same word is PACKSEEN-MOVE-WHY above. | Wizard, with the screen word |
| KEPT-WHY-WORDS | `client-ui/src/publisher/wizardCommands.ts` lists the `prior_address_kept_why` words without `note_no_pack`, `note_people_need_files` and `pack_not_seen`. No screen reads the field yet. | Comment only; client-ui |
| NOT-RECORDED-NOT-TOLD | The Details sentence "People's apps were not told." (and the screen line of the same words) shows when no address the files name took the update. An unnamed address that phones adopted from an earlier document may have taken it. Words only, on a kept path; found by reading, not run. | Wizard, words |
| KEPT-NOTE-OTHER-PACK-WAIT | A GitHub row written for another pack, with no error, in the current week, while a usable note document exists: the app-open pass does not write it until the next week, so the card says "People's apps may not have the new address yet." for up to a week. Words only; no test. | Wizard, wave 4 |
| HARNESS-NOT-RECORDED-MAYBE | After a move that stands but could not be saved in the history, the screen says "The update went out." only when the card's rule confirms; otherwise "The update may not have gone out." Check that a harness scenario shows the second line; add one if none does. | Screens, harness |
| REFILE-REMOVED-FILE | A removed person still gets a new file from a refile that read the people list before the removal. The relay has already dropped them, so the file does not let them in, and `recipient_delete` removes the file later. Not a cut-off and not a way in. | Accepted limit |
| KEPT-REMOVED-OLD-BUILD | A refresh address removed by a build before the carrier rule, or dropped from the column by a downgrade to the wave 2 build, is not counted as asked. A downgrade also drops `pack_seen`, `note_on` and `carried_pack_url`; all read as the safe side. | Accepted limit |
| WIZARD-FMT | The wizard crate is not rustfmt-clean (it was not at 2f4a550 either); the carrier, pack-check and lock rounds add more unformatted hunks. No gate checks it. | Lead's choice |
| RELAY-LOCK-FROM-THE-TOP (REV4-1) | Closed 2026-12-09. Every change that reads a relay's record and later writes it, signs, sends or builds a file from it now takes `crate::relay_lock::hold(ctx, operator_id)` as its first statement (21 new holds; the list is in `specs/address-moves-v1.md`). `addons::remove` reads the add-on row again under the lock, so a standby switched to while it waited is never given back. `recipient_revoke` takes it too (review LOCK-REV-C1), so a removal cannot be undone on the relay by a refile or renew in between. Tests: three gate tests beside a move (the record still names the move's address, and the person's file carries it), 27 changes in `the_changes_to_a_relay_wait_for_each_other`, each shown to fail under mutation. Wizard crate green (lib 688). Left: RELAY-LOCK-REPAIR-2-REVIEW, RELAY-DESTROY-UNLOCKED, LOCK-HELPER-NO-LIMIT. | Closed |
| ROTATE-TLS-COMMENT (REV4-2) | Closed 2026-12-09. The doc comment on `wizard_rotate_tls` in `src-tauri/src/lib.rs` now says the call signs again, sends the update and looks at the download address. The five H-3 comments say the command holds the relay's lock from its first read of the record. | Closed |
| SPEC-LOCK-CLAIM | Closed 2026-12-09. `specs/address-moves-v1.md` now names where each change takes the lock, what is not under it and why, and that each change takes one relay's lock at a time. The line that a kept address cannot be made on purpose on a phone now says how one is made. | Closed |
| PHONE-KEPT-WALK | Papers closed 2026-12-09. `docs/phone-checklist.md` follows the carrier rule and the pack check: walk steps 13 and 14, lane 2G-app (G1, G4, G5, G7, new G8 to G18), 2F section 10 step 5 and row R46. The sentence that a kept old address cannot be made on purpose is gone. Not walked on a phone. | Closed (papers); the walk is queue step 7 |
| STAGED-LEFTOVERS-PILE-UP (REV6-3) | Since SHARED-RECORD-STAGING, each helper run stages `<op>.record.<pid>-<n>.json` (and `<op>.cdn.front.*`, `<op>.cdn.operator.*`, `<op>.standby.record.*`) under a name of its own. A run killed midway leaves its file, and the next run no longer writes over it. Nothing sweeps them except the panic wipe. Each names the relay's public address, old ones too after a move. No secret. Fix: sweep these patterns for the relay at the end of `relay_destroy_with`, or sweep files older than an hour at launch, as `sweep_stale_token_files` does. | Wizard, next touch |
| STAGED-GUARD-DROP-UNTESTED (REV6-2) | No test pins `StagedRecord`'s Drop. With Drop emptied, every test still passes (review 2's mutation MF), because the callers also remove the file by hand on the normal path. The early `?` returns between staging and the helper (for example `rotate_recommend`'s error path) depend on Drop alone. Fix: one test that drops a `StagedRecord` (or makes `run_rotate_recommend` fail) and checks no `<id>.record.*` file is left. | Wizard, next touch |
| SHARE-LINKS-UNLOCKED (nit) | `share_links::recipient_share_links` (`wizard_recipient_share_links`, main thread) reads `public_ip` and `cover_sni` from the record without the relay lock and builds a person's links. It writes nothing. Plain links have no refresh path, so a move breaks them whenever they were made, and the lock would not help. Name it in the 'Not under the lock' list of specs/address-moves-v1.md with this reason. | Spec, next touch. **Done 2026-12-11 (wave 7 L0)** |

## Left open after wave 3 (filed 2026-12-09, repair round 1)

What wave 3 did not build, from the design note's backlog list
(`build/finish/wave-3/design-3.md` section 10), the lane reports, the
wave's hand-offs and the wave 3 review. `build/` and the rig's output
folder are ignored by git, so this table is the record. Rows are in order
of harm. `specs/relay-v1.7.0.md` and `docs/release-runbook.md` point
here.

| Id | What | Wave or lane |
|---|---|---|
| SITE-NAME-WIRE (review STR-1) | **The site name is a fixed, plain-text name per relay that follows it to its standby and to a moved address.** naive sends it in every hello whatever the hello switch says (its name is the certificate's first DNS name, and the site-name certificate has no IP name); websocket-tls, hysteria2, anytls and tuic send it while the switch is on; the QUIC Initial of hysteria2 and tuic shows it too. The standby switch changes only the address (`core/abi/connect_standby.go`, `patchServer`) and an address move keeps the certificate, so after either one phones send the same name to the new address. Once a censor puts the name of a noticed relay on an SNI list (cheap, and it hurts no real site), every route that sends it stays blocked after the move, and a censor watching for the name finds the new address without probing. Before wave 3 naive sent no name on a relay that had not moved and the cover host after a move (a name shared with a real site). The rig world `gate.moves` proves phones follow a move; it does not prove the move escapes a filter on the name. Decision 10's Iran comparison now includes "after an address move" (queue step 19). Ways out: SITE-NAME-ROTATE and NAIVE-NAME-SIBLING below. Optional, in the app: when the publisher moves the address or switches to the standby because of a block, offer to turn the hello switch off (it does not help naive). `specs/relay-v1.7.0.md` 3.1 and 5 | Owner decision after the first Iran reading; then wave 4 or later (relay, helper, wizard) |
| SITE-NAME-ROTATE | A new site name on a live relay: `new_site_name` in `/rotate-tls`, same key, the new name first. Today only a rebuild draws a new name, and a rebuild makes new credentials, so every person needs a new file. Not built: the hello switch and a rebuild were taken as enough for a burnt name; SITE-NAME-WIRE shows the switch does not cover naive. Needs a relay release | relay-v1.7.1 or later, with SITE-NAME-WIRE |
| NAIVE-NAME-SIBLING | A signed `_naive_name` sibling key, so naive's name can move without a new certificate (for example back to the address, or to a new site name). Not built: not needed while site-name relays never rename; SITE-NAME-WIRE makes it the only way to take the name off naive's hello without a rebuild. Old phones refuse unknown endpoint members, so it must be a sibling key, not a member | Wave 4 or later, pack format (3B's area), with SITE-NAME-ROTATE |
| SITE-NAME-GRAMMAR (review STR-5) | Every site name is `<w1><w2>.<tld>`, `<w1>-<w2>.<tld>` or `<sub>.<w1><w2>.<tld>`, from two word lists and 16 top-level domains that ship in the helper (`publisher/deploy/sni/sitename.go`). Anyone with the published files can build a matcher and sort the names websocket-tls, hysteria2, anytls and tuic send, without probing. The 24 bits make a name unique, not hidden. A later generator should draw from a wider, less regular source. The owner weighs this with SITE-NAME-WIRE when comparing the hello forms. `specs/relay-v1.7.0.md` 3.1 | Wave 4 or later, pack (3B's area) |
| SITE-NAME-TOPLIST (review STR-4, the rest) | A drawn name is refused when its label is a well-known site's, but the list is a hand list of 195 labels (`publisher/deploy/sni/sitename_taken.txt`). Embed a real top-sites list (for example the second-level labels of the Tranco top 100,000) in `publisher/deploy/sni/`. Not built: it needs a download this workflow forbids. `specs/relay-v1.7.0.md` 3.1 | Wave 4 or later, pack (3B's area) |
| TW-11b-OLD | TW-11b on relay-v1.6.0 relays and on site-name relays that run the relay-v1.6.0 programs (every Hetzner relay set up before the pin moved to relay-v1.7.0 on 2026-12-10, queue step 11). There "Change the disguise" re-issues the certificate with the cover first (`[cover, site]`, `reissuedCertTemplate`), ws-in keeps the cover as its TLS name, and files signed afterwards send the cover for naive. So the cover is no longer seen only on 443, and a phone handed nothing keeps the old cover name after a disguise change then an address swap. Safe, only weaker. They cannot be upgraded; a rebuild from relay-v1.7.0 fixes it (`specs/relay-v1.7.0.md` 3.2, `docs/release-runbook.md` Part 4) | Accepted until the family relays are rebuilt (queue step 16) |
| RELAY-LOGS-OLD | Relays built from relay-v1.6.0 or older keep writing each client's address, the person's number and each destination into the journal (row RELAY-LOGS-FACTS). It cannot change without a rebuild; the runbook says so | Accepted until the family relays are rebuilt (queue step 16) |
| RELAY-FACES (review STR-7) | Patterns a stranger can still see on every relay, relay-v1.7.0 included (rig runs `20261209-194512` and `20261209-191647-1728348`, prober `prober-stranger.json`; the rig output is not in git): (1) 8445 answers `GET /` with an empty 404 carrying exactly `Date`, `Content-Length: 0` and `Connection: close`; (2) hysteria2 over HTTP/3 answers with Go's "404 page not found", `text/plain`, with `X-Content-Type-Options: nosniff`; (3) naive (sing-box `protocol/naive/inbound.go`, about lines 152-167) answers 400 to anything that is not CONNECT and 407 to a padded CONNECT with wrong credentials; (4) the same self-signed certificate is served on fixed neighbouring ports: 8444 and 8445 in those runs, and 8447 (anytls, same certificate file) when anytls is on. The review named 8446; that port is shadowsocks, which has no TLS (`relayports.go`), so this row says 8447. A prober can tell a Daal relay by any of them. WS-FACE-FRONT is the plan for (1); the others have none yet | Wave 4 or later, relay; next relay release |
| WS-FACE-FRONT | A web page and h2 in front of the WebSocket port. Not built: a risk to the data path, the 844x ports matter little in Iran, and an imitation can itself be a tell. Wave 3 built only ALPN `http/1.1` (row WS-FACE) | Next relay release, with RELAY-FACES |
| STALE-SO-MARKER (review C4) | `tools/check-deploy-so-manifest.sh` checks the wave 2 markers (`tag_tried`, `keep-fip-id`) but none of wave 3 (for example `hello-name`). A `libdaal_deploy.so` built before wave 3 passes the check, and an APK built with it lacks every wave 3 helper change (site name, hello switch, three default ways, the pinned host key) with no word. Checklist Wave 3 walk step 0 says to rebuild both libraries **Done 2026-12-09 by the lead:** MARKERS now holds hello-name, E_HELLO_NAME_INVALID and site_name, also searched in publisher/deploy/provider; the stale armeabi-v7a library now fails the check. | Lead or the gates owner, before any APK |
| CERT-90D-IPONLY (lane 3A) | A certificate that names no host (address only) is never renewed; the relay-v1.7.0 program logs why once. Only relays built with no cover host and no site name have one. On such a relay naive stops when the certificate ends (90 days) unless the relay is rebuilt | Accepted limit; papers say so (`specs/relay-v1.7.0.md` 6) |
| SITE-NAME-OTHER-PROVIDERS | Vultr and Stark do not pass a site name, so their relays keep the cover-named certificate (with IP names) and the "Site name…" sheet never shows for them. Not owned in wave 3 | Wave 5 or after decision 8 changes (Vultr) |
| RELAY-USERDATA-IP | The publisher's address stays on the box: in the first-boot file and in the hosting company's metadata. Needs a design for a first-boot file that names no address | Later, needs a design |
| REPO-REST | Places that name the repository directly instead of reading `ReleaseRepo`. A search for the owner's account name on 2026-12-09 finds `CHANGELOG.md`, `client-shell/tauri/daal-desktop-core/tests/engine_load.rs`, `docs/release-snapshot-policy.md` and the history notes under `development-phases/`; `docs/release-runbook.md` Part 7 also names `docs/build-and-release.md` and the placeholder in `client-shell/tauri/Cargo.toml`. Runbook Part 7 still lists `appveyor.yml` and `tools/watch-appveyor.sh`, which wave 2 deleted (handed to the runbook's owner). Not owned in wave 3 | Wave 6 lane 6D, with the repository move. Runbook Part 7 list corrected 2026-12-11 (wave 7 L0) (no AppVeyor; adds the snapshot policy and history notes). The repository names themselves wait for the move |
| CERT-LONG-ANCHOR | CERT-ANCHOR gave outcome A (`specs/relay-v1.7.0.md` 6.1). The anchor shape might still be wanted for older Cronet builds. Not built: only if the field shows a difference | Only if the field shows a need |
| TOKEN-REPLAY-ALL | Closed 2026-12-09 (review R3A-7): the premise was wrong. Every mutating verb, not only the address verbs, is single use, already in relay-v1.6.0's source (`53daa98`) (`singleUseOp`, `cmd/daal-relay-mgmt/main.go`: all but users-list, whoami and identity), and relay-v1.7.0 keeps all their nonces across a restart (TW-12). Older programs keep them in memory, so after a restart the identical request (the body is signed) can be sent once more inside its window | Closed |

## Left open after wave 3 (filed 2026-12-09, gate check)

From the wave 3 gate check, after both repair rounds and the full verify.

| Id | What | Wave or lane |
|---|---|---|
| PINBUMP-PREVIOUS-README | Blocker before merge. tools/release/test/run.sh is red (5 of 70): pin-bump.py PREVIOUS needs each rig README previous-release line matched exactly once, but test-rigs/worldbox/README.md:1168-1169 both hold '--mgmt=previous:../../dist-release/relay-v1.6.0 ' and lines 1241-1242 wrap '(default `dist-release/relay-v1.6.0`)'. CI (gate.yml:120) and 'pin-bump.py --tag relay-v1.7.0' (runbook 6.3) stop on it. Fix: narrow the first pattern to the '--ops release,lifecycle' line, add one for the '--old-template' line, join or allow whitespace in the second; rerun run.sh **Done 2026-12-09 by the lead:** two exact patterns for the two README lines, the default on one line; run.sh 70 passed, 0 failed. | wave 3, lane 3D with 3E |
| WS-ALPN-CLIENT | The websocket-tls hello uses uTLS chrome but offers only http/1.1 in ALPN (sing-box ws transport), which Chrome never sends: a passive fingerprint on every relay (review STR-9). Neither CheckOutbound nor the frozen old rules look at tls.alpn (read, not run). Try minting alpn ['h2','http/1.1'] and prove it on the wire against relays with and without server ALPN | Wave 4 or later, pack |
| CERT-WWW-DROP | A renewed relay certificate carries one extra name (www.<domain>) because Go refuses a same-subject, same-key, same-names chain. linux Cronet accepted an exact re-date (spec 6.1 case 1x). Drop the extra name once checklist Wave 3 walk step 12 (Android Cronet) passes (reviews STR-2, STR-3) | After queue step 11, relay (next relay release) |
| RELAY-TIME-SYNC | daal-relay-mgmt.service is not ordered after time-sync.target, so the first renewal check at start can use an unset clock (review R3A-4, RR-1). Add After= and Wants=time-sync.target in v2.yaml.tmpl with a template assertion; it only waits for a real sync when systemd-time-wait-sync is enabled. Only relays built after the change take it | Wave 4 or later, pack. **Done 2026-12-11 (wave 7 L2)**: daal-relay-mgmt.service has `Wants=`/`After=` on systemd-time-wait-sync.service plus `After=time-sync.target` (the target itself is never pulled in, systemd.special(7)); After= alone did nothing, since the wait is disabled on Ubuntu (review repair). A drop-in bounds the wait to 90 s (upstream: infinity), so with no NTP mgmt starts 90 s late on the local clock; not enabled into boot, so sing-box never waits. `TestRenderV2_MgmtOrderedAfterTimeSync`; VM gate steps T0-T2 (Heavy). The V1 golden did not move (it pins template.yaml.tmpl). Fresh relays after the relay-v1.7.1 pin bump |
| RIG-JOURNAL-MAXFILESEC | The template writes MaxFileSec=1day, but test-rigs/worldbox/driver/ops_journal.go:127 does not require it, so a template that loses it passes the rig (reviews RR-2, RR-RIG4). Add it, judged on new boxes only; rerun journal and journal.pinned | Wave 4, rig. **Done 2026-12-11 (wave 7 L2)**: `journaldConfVerdict` requires MaxFileSec=1day on a new box and records it on an older one; unit test plus a check that the template writes every required line. Rerun 2026-12-11 (heavy): `--mgmt=tree --ops journal clean` (131 checks), the e2e `journal` line (79) and `journal.pinned` (77) all PASS, journald_volatile green |
| MGMT-NONCE-COMMENT | cmd/daal-relay-mgmt/main.go:808 still says single-use nonces are 'In memory only'; nonces.go persists them (reviews R3A-7, RR-3). Comment only; lands with the next relay-program change, since any edit there moves the relay-v1.7.0 bytes | Next relay release, relay. **Done 2026-12-11 (wave 7 L2)**: the comment says the set is kept on disk; the stale CAP_NET_ADMIN comments too. Rides relay-v1.7.1 |
| FAKEWORLD-RENEWS | fakeworld's 1.7.0 mode states renews_cert true for every box, though its data certificate names no host; a real relay-v1.7.0 leaves it out (reviews RR-6, RR-RIG5). Add a switch or state it only with a site name, plus a subtest where it is absent | Wave 4, rig. **Done 2026-12-11 (wave 7 L2)**: `box.identity()` states renews_cert only with a site name; `TestBoxIdentity_RenewsCertOnlyWithASiteName`. The release test now compares tags by number, so the relay-v1.7.1 bump does not break it |
| WIZARD-E2E-170 | The wizard end-to-end test (daal-wizard/tests/publisher_alone_e2e.rs) never runs against fakeworld's 1.7.0 mode (POST /relay-release?tag=relay-v1.7.0), so the record following a stated site_name and the health 'older' and 'renews' paths are untested end to end (review C6 part) | Wave 4, wizard |
| RIG-QUIC-HELLO | The rig records but does not judge the name hysteria2 and tuic send in the QUIC Initial; judging needs UDP payloads kept and Initial decryption (RFC 9001) in the flow tap (review STR-8 part) | Wave 4 or later, rig |
| CERTANCHOR-PROBE-RULE | The CERT-ANCHOR probe (labclient/certanchor/main.go:195, 279) builds renewals with the rule from before the repair (Go extension order, short serial, www.<first name>), not certrenew.go's current one; spec 6.1 says 'old renewal'. Build them with the product template and rerun world certanchor (review RR-RIG3) | Wave 4, rig. **Code done 2026-12-11 (wave 7 L2)**: renewals come from `labclient/certrule`, a copy of the relay's rule whose test fails when it drifts. Rerun 2026-12-11 (heavy): `go vet -tags singbox ./certanchor` clean, certrule test ok, `./run.sh --ops certanchor clean vless-reality` PASS (60 checks; 1x, 2x, 5 recorded as before) |
| CERT-ROOT-FALLBACK | readTLSCertPEM hands out the served (renewed) certificate when /etc/daal/tls-root.pem is empty or unreadable, so new phones could hold a certificate the next renewal cannot chain to; a broken root also stops every later renewal (now shown by renews_cert going absent). Older than this wave; found in review R3A-3 | Next relay release, relay. **Done 2026-12-11 (wave 7 L2)**: a root file that exists but is empty, unreadable, not a certificate or on another key gives no naive root (""), never the renewed certificate; an absent root still means not renewed. `TestReadTLSCertPEM_BrokenRootIsRefusedNotReplaced`. Rides relay-v1.7.1 |
| SITENAME-DONE-PRIOR | The Site name sheet says 'Changed. People get it with their next update.' whenever the note was published, even when the pack people hold named no refresh address or only the GitHub note reaches newer files (review W3-REP-APP-2). Use prior_pack_had_refresh_addresses and the page's noteCover, as rotateTlsVerdict does | Wave 4, app |
| HY2-COMMENT | client-ui/src/publisher/extraFamilies.ts:77 says Hysteria 2 is 'Off by default since relay-v1.7.0'; the default lives in the helper's iran-default profile (reviews R3B-5, W3-REP-APP-3). Comment only | Next touch, app. **Done 2026-12-11 (wave 7 L0)** |
| CERT-ENDED-WORDS | Closed 2026-12-09 in English (review W3-LAST-APP-2): pub.health.cert.fix_detail and new_file_detail now read 'Naive does not work after that.', true under 'ends within' and under 'has ended'. The Persian «بعد از آن … کار نمی‌کند» was already true on both and is unchanged | Done (English); Persian unchanged |
| FA-RLM-SITENAME | pub.sitename.detail Persian «فقط اگر WebSocket، Hysteria 2، AnyTLS یا TUIC کار نکرد، عوضش کنید.» is now the sheet's visible line; the Latin names with «،» run left to right and read reversed (review W3-REP-FA-1). Add U+200F after each «،» or reword; check on the Sony in walk step 13 | Wave 6 Persian, or Fable re-read |
| RUNBOOK-PART7-LIST | docs/release-runbook.md:630 lists appveyor.yml and tools/watch-appveyor.sh (deleted in wave 2) and omits docs/release-snapshot-policy.md (review RR-REL3). Part 1 step 7's pass list also omits previous.oldtemplate.lifecycle, .standby and .l2 (3E handoff) | Wave 4, release. **Done 2026-12-11 (wave 7 L0)**: Part 7 no longer lists the deleted AppVeyor files and names `docs/release-snapshot-policy.md`; step 7 already names the three `previous.oldtemplate.*` worlds |
| CHECKLIST-23-KEYS | Wave 3 has 23 new keys, not 22 (pub.sitename.changed): fix docs/phone-checklist.md:1259 and CALM-FA-FABLE, and add the repair-pass questions to CALM-FA-FABLE: «منقضی» against «اعتبار … تمام می‌شود», and keeping «در حال تغییر…» (review RR-P4) | Papers, next touch; Fable after 2026-12-15 |
| LABCLIENT-GOMOD | test-rigs/worldbox/labclient/go.mod marks sing-box, sing, quic-go, cronet-go and miekg/dns indirect, but the new certanchor and quicface packages import them directly. Every rig run with the default -mod=mod (including the pre-push './daal e2e quick') rewrites this tracked file. Commit the tidied go.mod with wave 3 **Done 2026-12-09 by the lead:** the tidied go.mod is in the wave 3 commit; it builds with -mod=readonly. | wave 3 commit, lead (rig lane) |
| RELEASE-TESTS-IN-HOOK | tools/release/test/run.sh and landing/check-downloads.test.mjs run only in CI (gate.yml), not in tools/hooks/pre-push or ./daal test, which is why the PINBUMP-PREVIOUS-README break was seen only by the verify step. Add both to pre-push or ./daal test | Wave 4, lead. **Done 2026-12-11 (wave 7 L0)**: both run in `tools/hooks/pre-push`; `tools/release/test/run.sh` also runs the `build-apk.sh --self-test`. The separate CI step is gone (the hook runs them) |
| PAPERS-CHECK | The checklist and spec consistency check (quotes tied to states, spec against code) lives only in scratch (w3-papers/check_papers.py). Move it under tools/ and into the gate so the Wave 3 checklist and spec stay true | Wave 4, papers |
| SECOND-HOST-GITHUB | The owner chose (2026-12-10) a second GitHub repository, `hastaan/assets`, as the second download host for now. `SecondHostIsGitHub` is true and `pin-bump.py --github-for-now` set it. It keeps a download address if `hastaan/daal` is deleted or renamed, but both repositories are on one account, so a closed account or GitHub blocked at the hosting company leaves no address. Choose a host that is not GitHub (and not this account), upload the three files of each pinned release there, and run `pin-bump.py --second-host` without the flag (runbook 6.6) | Owner, before the family relays (queue step 16) |
| PIN-KEEP-HISTORY | The next pin bump (after relay-v1.7.0) will rename history mentions of relay-v1.7.0 that are not in pin-bump.py's KEEP list: `test-rigs/worldbox/driver/run.go` (the spec reference, about line 399) and the 'from relay-v1.7.0 on' and 'judged on a relay-v1.7.0 or tree box' lines in `test-rigs/worldbox/README.md` (about 1177-1230; one wraps across lines). Reword them so KEEP can hold them, or read that part of the bump's diff by hand | Release, the next pin bump. **Done 2026-12-11 (wave 7 L2)**: the rig README says "the first wave 3 release" for its history lines; `driver/run.go`'s spec name is in pin-bump.py KEEP, and tools/release/test/run.sh checks it survives a bump |

## Owner and lead queue

Done so far:

- [x] PR 23 is merged; main is at `4132e90`.
- [x] Every plan decision (1 to 25 for the owner, 26 to 33 for the lead)
  accepted as recommended, 2026-12-04.
- [x] The keys folder moved out of the project folder, 2026-12-04.
- [x] The left-out list below accepted as it stands, 2026-12-04. It will
  be revisited later.

The queue, in order (ids in brackets are item or check names from the plan):

- [x] **1. Now (owner).** Answer all the decisions in one sitting. *Done 2026-12-04: all accepted as recommended.*
- [~] **2. Now (owner).** Move the keys folder out of the project folder (*done 2026-12-04*). Still to do or to confirm: two offline encrypted copies of the release key and the APK key store, with a note of where they are (KEY-2 release), and a new key store password kept out of the tree (KEY-3).
- [ ] **3. Now (owner).** List what the public page and release pages offer; remove any APK or old desktop installer; do not redeploy the landing page (PUB-DL). Revoke the AppVeyor token and switch it off (APPVEYOR). A live risk today.
- [ ] **4. Now (owner).** Create the dedicated accounts so they can age: notes, Cloudflare with its zone, Google, the new code repository, the canary; none personal (TEST-ACCOUNTS). Say which real-account steps were already done. Unblocks steps 6, 11, 13.
- [ ] **5. Now (lead).** On a throwaway account, measure whether a Go-proxy read lists the repository in Google's public index, and each reader's lag (WAVE0-OUT). Check relay-v1.6.0 is published and whether the test relay was built after 2026-11-21 (REL-160, OLD-RELAY). **Treat today's note repositories as burnt for family files.** Unblocks decision 12 and GOPROXY-DEFAULT.
- [~] **6. After waves 0 and 1.** *Lists approved by the owner 2026-12-09 (STATUS line 1 written by the lead on the owner's word in chat).* Owner reads `bundle/go/publisher/wordlists/tools/owner-reading-notes.md`, then `bundle/go/publisher/wordlists/fa-2048.txt` and `en-2048.txt` (by sample at least), rules on the English list's plural, -ing and -ed words (row WORDS-EN-FORMS), and, if content, writes the approved line (`approved YYYY-MM-DD en=<sha256> fa=<sha256>`) into line 1 of that folder's `STATUS` in their own commit, then copies `STATUS` into `client-shell/tauri/bundle-rs/wordlists/`. Until then the APK script refuses a family build (decision 5). Lead installs the APK, lets the app write a real note on the notes account, sees "Works" in the backup-routes check on the spare phone within three days (LAD-2, NOTE-4), captures DNS (no question holds "daal"), tries the DNS reader beside a second VPN app (DNS-UDP). Unblocks wave 4.
- [ ] **7. After wave 2 (lead).** First real APK script run with the key from outside the tree; install over the Samsung's real state (SD-2); backup off; check words on two phones; swipe away and reopen (PA-26); open from Telegram and WhatsApp (UX-19); insets, colours, right-to-left (OP-2); hand-over on the stock spare with Play Protect; prove the CI drafts.
- [ ] **8. After wave 2 (owner).** Backup on the main phone, restore on the spare (BK-FIELD, RG-11, RG-14, FP-4). First read of the threat model, Persian page and consent text (TM-1, FP-7, PILOT-2).
- [ ] **9. After wave 2 (lead, then owner).** Rehearse the network test on both phones; open a sealed report; outside baseline; hello captures (NT-REHEARSE, DESYNC-PHONE, REALITY-HELLO, PROBER-H-1). Then one short observe-only reading from Iran on a throwaway relay, deleted afterwards (decision 7).
- [ ] **10. Before the wave 3 upload (owner).** New repository with one stub README commit; choose the second host that is not GitHub; give the lead both addresses.
- [ ] **11. After wave 3.** Lead signs with the real key from outside the tree; owner uploads relay-v1.7.0 to the old repository, the new one and the second host (REL-NEXT); lead pushes the pin commit and rebuilds. On the dedicated accounts, one throwaway relay and standby address for a day (about 3 euros plus server hours): setup, health, a connect on every route, both hello forms. Switch to the standby and see a real micro note through DNS and the tag, and the typed 26-character code; time the switch. **Block the first address for one phone and see it recover by itself.** Read one full note. Change the address on the same server and see the phones follow (not a rebuild: a rebuild makes new credentials, so every person needs a new file; plan "Changes after wave 0"). Then give the old address back from the relay's card once it says it is safe. **Try the Cloudflare door on the real zone** (GATE-S1, GATE-S-1, GATE-C, GATES, LAD-4, LAD-7, W3-6, W3-10). A fault found here goes into relay-v1.7.1 during waves 4 to 6.
- [ ] **12. Before wave 4 (owner).** Canary and probe DNS zone, about 10 dollars a year, neutral names, own account, registrar privacy on (CANARY, NT-CANARY).
- [ ] **13. After wave 4 (owner and lead).** Google channel by hand with the sealed container (GATE-G); the prune past 40 tags and the weekly DNS turn (LAD-9); second carriers rehearsal with a DNS capture.
- [ ] **14. After wave 5 (owner).** On the real Hetzner account, small cost: renew everyone after a rebuild, release a reserved address, the section 17 and 18 checks (PB-28, S17-PHONE, S18-PHONE, S18-FIXES-PHONE); "replace the hosting key" with a second key.
- [ ] **15. After wave 6 (lead).** Secret scan over the whole history and the snapshot tree (SEC-SCAN); build the family APK with the script.
- [ ] **16. After wave 6 (owner).** New Hetzner key, best in a new project; rent the family relays from relay-v1.7.0, the second in another location; follow RECIPE in order; make the family's files; delete older relays and revoke the old key (FP-8, OLD-RELAY, FP-6); one standby switch and note read.
- [ ] **17. After step 16 (lead and owner).** The whole phone checklist on both phones in English and Persian (PHONE-1, MP-47, MP-17-ids, AC-22); the owner reads the Persian on a phone (FA-3); one from-zero publisher walk on the wiped spare; one carriers run; final read of the threat model, Persian page and consent text, with the list of what changed; nearest match to the family's phones (FP-3).
- [ ] **18. Closing round**, then walk the touched rows again.
- [ ] **19. Last (owner).** Move the code to the new repository as a clean snapshot; make the old one private once CI and both phones use the new pins; check the download page again (REPO-3, PUB-DL); remove old test account data; confirm the old Hetzner key is dead; first observe-only session inside Iran: compare the two hello forms on one route, then again after an address move, and collect the reports (FP-5, NT-IRAN, IRAN-CHECKS). naive sends the site name in both forms, so the comparison says nothing about naive (SITE-NAME-WIRE).

## Left out, and why

Accepted by the owner on 2026-12-04, to be revisited later.

| Left out | Ids | Why |
|---|---|---|
| AMP door, Docker tags, Iranian mirrors and their three network-test checks, npm, sealing ordinary mirrors | 3A-AMP, 3C, LADDER-3A, LADDER-3C, LADDER-R3, 2E-MIRROR, WAVE4, D12 to D14 | The study says to choose from Iran readings, which do not exist yet |
| DNS tunnel, low-TTL decoy, built-in Tor | DNS-TUNNEL, LADDER-dnstunnel, T3-DECOY, TOR-TRIAL, TOR-android | Research spikes that need a phone, a domain or field data; the hand-off to Orbot already exists |
| Messenger doors, a Psiphon station | RELAY-NEXT (build part), RELAY-doors, RIG-FAMILIES | No design anywhere, and one idea conflicts with a written safety rule |
| Building a second route on port 443 | PORT-443 beyond the study | Only if the wave 2 study shows it is small (decision 33) |
| Sharing the app offline | APK-SHARE | After the first Iran session (decision 19) |
| Dynamic cover names | COVER-PUB, COVER-RIG, RIG-COVER, COVER-GREY, RIG-TIMELINE | Wait for names measured in Iran |
| Vultr | PA-19, VULTR-off, VULTR-D | Only if decision 8 changes |
| Desktop and iOS | D1, D2, D4, I2, PA-23, DESK-1, UX-17, UX-20, UX-21, UX-25, PB-4, B2-a, MP-16, PLATFORM-stubs | The family test is Android only |
| Signing-key rotation | PB-19 | Very large; written into the threat model as a known limit |
| Signing plain bundles | TW-9, F-004-RES | Family files are packs, which are signed per route |
| Byte counting, slow-QUIC verdicts | B4+CM-1, TW-10, CEN-O5 | Useful, not needed to connect |
| The naive EOF on lossy links | CEN-O4, TW-13b | An open-ended hunt that may end upstream |
| A second observation outside the routes | CEN-4, AC-19, TW-5, TW-14 | Decision 18: extra traffic is something a censor can see; CEN-4 is a known limit |
| Blocked-relay detection for the publisher | BLOCK-SEEN | One sentence of design only; the publisher page gives a plain routine instead |
| Small engine items | B6, B2-c, MP-19, MP-20, MP-33, MP-34, MP-35, AC-21, AC-25, O-4, PH-8, PH-24b, PH-24c, CM-5, AC-37-launch, MP-32, MP-50 | Low value, or waiting for field data |
| More test rigs | PA-21, PA-22, RIG-PRIV, RIG-MISC, AC-27-svc, PB-24, C2-ANDROID | The compile check and the APK script cover the build locally; the rest guard nothing the family test meets |
| Other items | W3-7, W3-8, NT-LIST, HY2-sharelink, HETZNER-fw-heal, FP-2b, PB-31, PB-22, UX-22, PH-4f, PH-9, TW-13a, TW-13c, INT-2-UP, MIRROR-D, real hosts for W3-1, Google sign-in and gate G-1 | Each needs a paid trial, a design, network access or a public post, and none blocks the test |

## Decisions (all accepted as recommended, 2026-12-04)

Decisions 1 to 25 were the owner's; 26 to 33 were the lead's, in the
design note of wave 0. One line each: the topic, then the answer taken.

| # | Topic (item) | Answer taken |
|---|---|---|
| 1 | APK signing key (KEY-1 release) | Keep the present key, change its password, keep two offline copies outside the project folder. A new key would force an uninstall on the phone that holds real relay keys. |
| 2 | How the app reaches the person (FP-1) | The first install comes only as an attachment in an end-to-end encrypted chat from the owner's own known account; the build code goes in the same chat, never over a plain phone call. |
| 3 | Share menu (UX-15) | Remove "share text to Daal"; keep "open with" for Daal files. |
| 4 | Plain key export (PB-21) | Developer mode only; the custody screen points to the encrypted backup. |
| 5 | Check words (SWEEP-checkwords) | Ship real 2048-word lists; hold the family build until the Persian list is approved. |
| 6 | AppVeyor | Delete the pipeline and revoke its token. |
| 7 | An early reading from Iran | Yes: after queue step 9, one short observe-only network test and at most one connect, on a throwaway relay. |
| 8 | Second address (FP-6, DEC-VULTR) | A second Hetzner relay in another location plus a standby address; Vultr after the test. |
| 9 | Hysteria 2 in the Iran profile (DEC-HY2) | Off by default. |
| 10 | Site name in the hello (NAME-HELLO) | Send the per-relay name by default; compare both forms in the first Iran session. |
| 11 | What goes into relay-v1.7.0 (RELAY-NEXT) | Site name, web face, certificate renewal, quiet logs, small hardening; keep the rule against running Conduit on a Daal relay. |
| 12 | Go-proxy readers (GOPROXY-DEFAULT) | If queue step 5 shows the index lists note repositories: only the reader through the Google front stays on by default. |
| 13 | Accounts | Three separate accounts for notes, the code repository and the canary; none personal; created now. |
| 14 | Repository move (REPO-1) | A clean snapshot; the old repository is made private after the move. |
| 15 | Second host for relay files (REL-MIRROR) | Yes, one that is not GitHub. |
| 16 | Hetzner key | A new key before the family relays are rented. |
| 17 | Iranian mirrors (DEC-DOMESTIC) | Not built; the engine keeps refusing Iranian names. |
| 18 | Probes outside the app's own routes (CEN-4) | None; CEN-4 stays a known limit. |
| 19 | Sharing the app offline (APK-SHARE) | After the first Iran session. |
| 20 | Sign in with Google (DEC-OAUTH) | No for now. |
| 21 | WebTunnel wording (DEC-WEBTUNNEL) | Keep "fails in Iran". |
| 22 | The PIN lock (VAULT-shell) | Remove the screen; the consent text says the app has no lock of its own. |
| 23 | Oldest web view (OP-6) | Ask which phones the family has first; lower the build target only if one needs it. |
| 24 | Version (APP-VER) | 0.3.0, with the short commit id shown in Settings. |
| 25 | Bootstrap pointer layer (W3-1) | Retire it; wave 1 switches it off. |
| 26 | Notes-only document (LAD-1) | The document carries the pack inside and names no address; the phone never dials for it. |
| 27 | Life of a file (FILE-LIFE) | 180 days for a family pack and its seed; a stored route never dies by date alone; the note pass signs the pack again if that proves cheap. A person is removed on the relay, not by a file running out. |
| 28 | Life of a document (LAD-5, NOTE-5) | 15 days inside a note, signed again when older than a day; 72 hours on ordinary mirrors; the phone refuses anything longer than 16 days. |
| 29 | Publisher away for weeks (NOTE-CLOSED) | Write next week's note ahead by the three AHEAD-RULES and run the note pass at app start; no background job. |
| 30 | Google as the only mirror (GOOGLE-ONLY) | Allowed in packs now. |
| 31 | gomobile files (BD-GOMOBILE) | Delete the 26 tagged files. |
| 32 | SSH read at setup (TW-15ab) | Remove it and pin the host key for the rebuild path. |
| 33 | A second route on port 443 (PORT-443) | A written study in wave 2; built in wave 3 only if the study shows it is small. |

## What could go wrong

- Wave 1 changes one format in Go, Rust and the engine at once. If the
  lanes drift, expect a second repair round; the design note is the guard.
- The full rig has not been green since 2026-11-21; the first run may
  show old failures.
- The Android compile check may not run offline for agents. Then Kotlin
  and Android-only Rust first compile in the lead's APK build.
- Wave 3's Rust lane (the site name through eight wizard files and two
  screens) is the largest; if it overruns, split the screens off.
- Between the owner's upload of relay-v1.7.0 and the pin commit, CI is
  red. Keep that window short.
- The first real boot of relay-v1.7.0 may find a fault the rig cannot
  see; allow for one relay-v1.7.1.
- Five things cannot change without pain after family installs: the note
  format, the sealed Google container, the word lists, the per-relay site
  name and the APK key. All land by wave 4; if one slips, the family
  build waits.
- SW-3 and AUTO-2 may not be fixable in the time given. The gate allows
  filing them again; it does not allow hiding them.
- New accounts can be flagged or filtered; they are made at step 4 and
  used from step 6, so a problem shows early.
- If step 5 finds the Go index lists note repositories, today's test
  repositories are already public there. That cannot be undone.
- Wave 6 deletes code just before the family build. The full verify, the
  phone walk and the closing round are the guard.
- Whether signing a pack again in the note pass is cheap was not checked
  in code. If it is not, the 180-day life alone carries FILE-LIFE.
- Much of this is proven on fakes only; the phone and account steps in
  the queue are part of the plan, not extras.
- Only a phone inside Iran can say which carriers and which hello form
  work, so the plan ends with one observe-only session.

## Points the plan did not take

- Refusing to make a file while a notes switch is pending: a warning
  instead (RECIPE-WARN), so a publisher in a hurry can still hand out a
  file.
- Proving day 31 and day 45 in the rig: first in Go tests with a fixed
  time, and in the rig only if the lab-phone clock seam lands.
- The DNS-only world in the wave 1 gate: it is in wave 4, because it needs
  the name-server profiles wave 1 builds.
- Six separate workflows: one workflow definition with a hard stop after
  each wave.
- Limiting offline app sharing and keeping it in wave 6: moved to after
  the first Iran session (decision 19).
