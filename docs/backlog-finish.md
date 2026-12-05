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
(Fable drafts). 2E and 2F run no heavy job.

| Item | What | Lane | Status |
|---|---|---|---|
| C3 | One command that builds a correct APK: native libraries, gates, signature check | 2A | open |
| FP-2, APK-SIZE | Per-processor APKs in the release step (41 MB arm64 instead of 108 MB universal) | 2A | open |
| C1, MP-42 | APK ships an x86 slice that cannot run, and is large | 2A | open |
| ANDROID-BACKUP, ANDROID-backup | Android's own backup is not switched off for the app | 2A | open |
| PA-6 | The release must ship the rebuilt publisher helper (libdaal_deploy.so) | 2A | partly done |
| UX-15 | Remove "share text to Daal"; keep "open with" for Daal files (decision 3) | 2A (manifest), 2C (Settings) | open |
| APP-VER | Give the family build a version that can be told apart | 2A (final in 6D) | open |
| ANDROID-COMPILE | A compile-only mode of the APK script that agents can run | 2A | new in plan |
| WORDS-mismatch | The publisher's 'Your check words' are worked out a different way than the words the family's phone shows | 2B | open |
| SWEEP-checkwords | The check words come from 16-word test lists, so they cover 16 bits of the key | 2B | open |
| RS1 | preview_bundle uses placeholder word lists | 2B | open |
| UX-28 | Send sheet has no 'check these words' line; dead TitleBar file | 2B, 2C | open |
| UX-16 | Delete an opened file from staging once it is imported | 2C | open |
| UX-26 | A failed erase must say so | 2C | open |
| SD-3 | Ask for the first backup as soon as a relay is live | 2C | open |
| PB-21 | Remove or gate the plaintext .daalkey export | 2C | open |
| H1 | Trust words: never show placeholder words | 2C | open |
| UX-23 | Harness fixture shows 8 + 8 check words; a phone shows 4 + 4 | 2C | open |
| BD-VET-CSHARED, DEBT-vet-gofmt | Make `go vet -tags cshared ./abi` pass and put it in the gate | 2D | open |
| BD-GOFMT | Format nine Go files and add a gofmt check to the gate | 2D (own file in 1C) | open |
| BD-GOMOBILE, DEBT-gomobile, PH-24a | Repair or delete the gomobile facade (go build -tags gomobile fails) | 2D | open |
| MP-41 | Run the race detector somewhere, and deal with the sing-mux race | 2D | open |
| GATE-UNRUN | Tests that exist and no gate runs: two rig drivers and two Rust crates | 2D | open |
| GATE-SKIPS | Tests that skip quietly, and one test no gate can ever compile | 2D | partly done |
| GATE-SMALL | Small gate repairs: duplicate cargo run, hook-path warning, the synthetic onboarding check | 2D | open |
| GATE-SILENT | The hook drops a gate without a word if its file is missing or not executable; release-check runs nowhere | 2D | open |
| C2 | CI leftovers: no Android build job, no warning when hooks are off | 2D | partly done |
| C2-hooks | A fresh clone has every gate switched off and nothing says so | 2D | open |
| DIAG-1 | The redaction gate checks a sample from May, not what the app sends today | 2D | open |
| CI-FULL | Run the full and add-on rig worlds in CI every night | 2D | open |
| CI-PIN | CI uses floating versions of its build tools | 2D | open |
| CI-FALLBACK | The CI file names a local fallback that does not exist | 2D | open |
| APPVEYOR, M-APPVEYOR | The old desktop pipeline still publishes on any version tag, with a long-lived GitHub token | 2D | open |
| CHK-1 | Bring the phone checklist up to date before anyone runs it again | 2E | open |
| SD-2 | Release check: update over a phone that holds real state | 2E | partly done |
| PHONE-CHECKLIST | Extend the phone checklist to what was built after 2026-11-19 | 2E (final in 6D) | open |
| TW-4 | Phone checks from the truth wave that only a device can do | 2E | unclear |
| FIELD-PHONE | Phone checks the findings still wait on | 2E | unclear |
| RUNBOOK-1 | Rewrite runbook Parts 1-4 for the release line as it is now | 2E | open |
| KEY-3, SECRET-DOC | Take keystore passwords out of tracked documents | 2E | open |
| DOCS | Bring the ladder documents in line with what is built | 2E | open |
| DOC-STALE | Status lines in this area's documents that the code has overtaken | 2E | open |
| DOCS-TRUTH | Public documents say things that stopped being true | 2E | open |
| M-V160 | relay-v1.6.0 is already cut and pinned; the brief says it is not | 2E | open |
| I1 | Specs credit an iOS project that is not in the repository | 2E | open |
| RECIPE | The family relay recipe, written down in order (rent, standby, Cloudflare, both update routes ready, then people, then files) | 2E | new in plan |
| PORT-443 | A written study of a second TCP route on port 443 (or 80); built in wave 3 only if the study shows it is small (decision 33) | 2E (a written study, no code) | open |
| FP-1 | No plan for how the app itself reaches a person inside, or how they know it is real | 2F | open |
| FP-7 | One-page instructions in Persian for the recipient, and one for the publisher | 2F (final in 6D) | open |
| PILOT-1 | The pilot papers describe other pilots, and one measure has no code | 2F (final in 6D) | open |
| PILOT-2 | Consent text: the Persian is unreviewed, and there is none for the person inside | 2F (final in 6D) | open |
| TM-1 | Write the threat model; today it is a skeleton | 2F (final in 6D) | open |

## Wave 3. One relay release (relay-v1.7.0)

Everything that changes the relay lands here, so the relay is released
once and early. A relay in the field cannot be upgraded; it must be
rebuilt. Lanes: 3A relay daemon, 3B pack, first boot and helper (owns the
pack format), 3C wizard and its screens (owns hub files and strings), 3D
release tools; then 3E rig.

| Item | What | Lane | Status |
|---|---|---|---|
| SITE-NAME, PROBER-S-1/H-2 | A per-relay site name for the pinned-certificate routes (certificate and SNI) | 3A, 3B, 3C | open |
| WS-FACE, PROBER-S-2 | Make the WebSocket port answer a stranger like a web server | 3A | open |
| CERT-90D | A relay's own certificate lasts 90 days and nothing renews it | 3A, 3C, 3E | open |
| TW-12 | Management token nonce set is lost on a daemon restart | 3A | open |
| ANYTLS-padding | Changing a relay's anytls padding shape is not wired into the TLS rotation | 3A | open |
| RELAY-LOGS | The relay must not keep family addresses in its journal | 3A, 3B, 3E | new in plan |
| NAME-HELLO | A signed switch in the pack for sending the site name in the hello | 3B, 3C | new in plan |
| TW-11b | A phone handed nothing keeps the old cover name after a disguise change then an address swap | 3B | open |
| DEC-HY2 | Hysteria 2 off by default in the Iran profile (decision 9) | 3B | open |
| TW-15ab, BOOT-1-RES | Hetzner SSH sessions do not check the host key | 3B | open |
| REL-MIRROR, ART-MIRROR, ARTEFACT-mirror | Relay artefacts have two download addresses, both on the same GitHub repository | 3B | open |
| REPO-2, REPO-MOVE, REPO-move | Make the repository address one setting, then re-pin to the new place | 3B (pin half), 3D (leftovers in 6D) | open |
| M-NO-UPGRADE | A relay in the field cannot be upgraded; every relay release means a fresh server | 3C, 3E | open |
| REL-CLOBBER | Release script must refuse to overwrite a tag that is already published | 3D | open |
| REL-NEXT | Cut the next relay release for whatever relay-side changes the build lands | 3D | open |
| REL-TAG, RELAY-tag-drift | The relay-v1.6.0 tag marks a commit that does not hold the released relay code | 3D | open |
| PUB-DL | Check what the public download page still hands out | 3D | unclear |
| PROBER-QUIC, PROBER-5 | Prober check: cover 443/udp, run once on the pinned release box, re-measure after the site-name change | 3E | open |
| RIG-REBOOT | Rig: reboot the relay box and restart the management daemon | 3E | open |
| RIG-L4 | Rig: the rebuild rung on the Hetzner fake (no Vultr needed) | 3E | open |
| MUX-CHECK | Measure Vision together with multiplexing on the REALITY route | 3E | open |
| TW-15c | No rig world has an attacker between publisher and relay | 3E | open |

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
| CLOCK-REASON | A typed reason and a sentence for a phone with a wrong date | 4C | new in plan |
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
| SW-3, MP-39 | Close the eventfd that every connect leaves open (FINDINGS SW-3, backlog MP-39) | 5C, 5E | open |
| AUTO-2, MP-38 | A silent address should cost one attempt budget (4 s), not two (FINDINGS AUTO-2, backlog MP-38) | 5C, 5E | open |
| AC-39 | A tor route ahead of a working one can hold a pass for minutes | 5C | open |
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
| B5 | Mark the rendezvous and MASQUE per-network hints as dead | 6A | open |
| B2-d | Old network snapshot is written only on a network change | 6A | open |
| ADDON-TIDY | Add-ons cleanup: old CDN commands, stale spec lines | 6A (code), 6D (papers) | open |
| W3-4 | Rotation rungs L1-L6 have buttons; only the three CDN rungs do not | 6A | partly done |
| RG-13 | Drop saveToDownloads from the MainActivity patch once no older build is installed | 6A | open |
| SUBKEY-1, SUBKEY-plaintext | Wrap the rotated sub-key under device custody | 6A (remove the unreachable command) | open |
| STARK-and-soon | A provider with an invented API is still selectable from the command line | 6A | open |
| VAULT-shell | The recipient's PIN lock is a shell: nothing can turn it on, and unlocking protects nothing | 6A (remove the screen) | open |
| GATE-STRINGS | Widen the hard-coded-strings gate to every screen | 6B | open |
| FA-EDIT | Persian editor pass over the strings added since 2026-11-22 | 6B | open |
| HARNESS-1 | Harness scenarios for publisher states nobody has looked at | 6B (scenarios only) | open |
| TW-16f | No test renders the Connection page; the rig lost its DNS-hijack check | 6B | partly done |
| AC-26 | Mount the remaining pages in tests (the connection page), and decide if the small fake DOM is enough | 6B | partly done |
| CM-6 | The MASQUE mode setting is stored and never read | 6B | partly done |
| SETTINGS-dead | Developer tools in Settings show switches that do nothing | 6B | open |
| OP-6 | The oldest web view the app must work on: ask which phones the family has, and lower the build target only if one needs it (decision 23) | 6B | open |
| AC-42 | Papers: the network-memory spec and the notification language (also MP-40) | 6C | partly done |
| PA-26 | Find out whether a normal path creates the activity twice in one process | 6C (only if queue step 7 reproduced it) | unclear |
| DOC-RIG | Bring FINDINGS.md, the rig README and gate comments up to date | 6D | open |
| DOC-1 | Write or retire the empty sections of the publisher guide | 6D | open |
| DOC-2 | Mark design brief v2 as superseded, and settle its unbuilt intake paths | 6D | open |
| TARGETS-V3 | Finish the signed target list of the network test (only if the canary came late) | 6D (only if the canary came late) | new in plan |

## Closing round

After the phone walk (queue step 18): one Opus fixer per fault group,
with paths set by the lead, one Fable agent for Persian, one Opus verify.
The lead rebuilds with the APK script and walks only the checklist rows
that were touched. Allow two rounds. A relay fault goes into
relay-v1.7.1 by the wave 3 release steps.

## Found while bringing the old backlog up to date (2026-12-04)

- The experimental-families toggle now works (CM-7 is done in the
  engine, `core/abi/connect_auto.go:1207`), but its help text still says
  "Route selection does not consult it yet"
  (`settings.advanced.experimental.help`, `client-ui/src/i18n/en.json:81`).
  The strings owner of the next wave that touches Settings should fix it;
  lane 6B at the latest.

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
| ANDROID-LIBS | The staged Android libraries are from 2026-11-23. The engines still make the pointer lookups, and `libdaal_deploy.so` has no `sign-freshness` verb, so an APK would write filler notes. `tools/check-android-so-manifest.sh` now refuses both (checks 2b and 2c; 2c also fails when the helper is missing beside an engine), and `tools/check-deploy-so-manifest.sh` checks the verb in every helper it finds. Both manifest checks and the pre-push hook are red until both are rebuilt with `tools/build-engine-android.sh` and `tools/build-deploy-android.sh`. `build-apk.sh` must always run both first (the build half of LOOKUP-2). | Lead before any APK; wave 2 lane 2A |
| SRC-TAURI-ANDROID | `client-shell/tauri/src-tauri/src/lib.rs` (two retired commands removed) has never been compiled. The lead's APK build is its first compile and the only Android compile check of wave 1 (plan rule 10). If it fails, that is the repair loop of rule 10. | Lead's APK build |
| QUEUE-6, LAD-2, NOTE-4 | No test replaces queue step 6: a real note from the dedicated GitHub account read on the Sony within the document's life ("Works" in the backup-routes check), and a DNS capture with no name holding "daal". Wave 4 may not start before it. Nothing of wave 1 was seen on a wire or a screen yet. | Queue step 6 |
| FA-WAVE1 | The owner has not read on a phone the new Persian of wave 1 (18 strings) or of the closing round: 58 strings (53 new, 5 changed), then `pub.keep.what` changed again by the screen repair. The Persian lane's word choices wait for that reading: «ثبت شد» for "the note was written", «دفعهٔ بعد که به یادداشت سر بزند» for "the next time their app looks", «کلید مدیریت», and GitHub's own labels in brackets (Private, Public, Archive, Unarchive) in two repository lines. `pub.fresh.result.note_not_written` is three sentences used as a row title; check how it wraps in Persian. `client-shared/i18n/fa.json` still has the meta key `$status` (DRAFT); removing it is the owner's call. | Queue step 6 or 17 (FA-3) |
| PUB2-OLD-RELAYS (L2) | Earlier pack ids are kept under `daal.pack_ids_before.<op>` only from this build on. The first signing with this build keeps the id on the row, so a first move supersedes it (test `supersedes_names_the_original_pack_from_the_first_move_on`). Lost for good are only ids an older build replaced by a re-sign without a rotation (a standby switch, the standby address or the Cloudflare way in turned on or off); phones holding those need a new file. Their button and the engine's walk now answer `freshness_unreachable` ("... or ask your sender for a new file"). No remedy in the app. | Accepted limit |
| LOOKUP-3 (L4) | `engine_bootstrap_install_seeds` is a no-op now (ABI 72), but the three fixture rows at trust "official" (the project root and two fixture publishers) stay on installs that ran an older build. Removing them needs a store change. | First wave that allows a store change |
| L5-SENTENCE | When a file's ladder ran and the place answered but had nothing for the person, the screen can only say "Couldn't reach the place where new addresses are posted". A truer sentence for "it answered, nothing for you", and the honest blackout sentence, are owed. Two more sentences are owed. (1) Under a route, the button now answers `tunnel_required` for a file with no mirror (engine E2) and the screen says "You're connected, so your file is checked by itself. Nothing to do." That is not so for such a file: the scheduled walk returns `no_endpoints` for it, so nothing checks it while a route is up. The true step is to disconnect and press again; `files.check.connected` already says checks run only while not connected. The per-pack result carries providers 0 for such a file, so the screen can tell. The screen asks for every pack (`NetworkPage.tsx`, about line 683) and `recoverSummary` puts `tunnel_required` above `unreachable`, so the same sentence also covers a second file whose mirrors were unreachable through the tunnel. (2) A ladder that ran and asked nobody (every class backing off after its strikes) still answers `no_endpoints`, "Your file has no way to get a new address". Also: a ladder walk that found only a micro note for a key the routes already keep answers `unreachable`, which is not quite true. | Wave 4 lane 4C (or the screen lane sooner, if the lead wants (1)) |
| REJECTED-SPLIT | Confirmed by the lead (2026-12-05). A ladder-only walk says `freshness_rejected` only for a bad signature or another publisher (`notGenuine` in `core/refresh/ladder.go`; `specs/engine-abi-v1.md` says the same). A genuine note for another pack, with too long a life, rolled back, expired, from the future or of an unknown version gives `unreachable`, because the rejected sentence ("wasn't signed by your sender") would be false for a genuine note. The mirror walk still maps every verification error to rejected; making the two walks agree, with a truer sentence, is wave 4. | Wave 4 lane 4C |
| SUBKEY-WINDOW-REJECTED | A freshness document signed with a sub-key whose certificate is outside its window on the phone's clock is wrapped as a bad signature (`core/refresh/relaypack.go`, walkFreshnessSubkeyCert "out of window"). The wizard signs notes with the active sub-key, so a phone with a wrong clock that reads a genuine note through the ladder hears `freshness_rejected` ("not signed by your sender"). Wanted: a distinct error for the window, kept out of `notGenuine`, so the answer is unreachable (or a clock sentence). Engine review E-R1. | Wave 4, with the clock work (spec 6.5) |
| E2-SECOND-PATH | The engine's second `tunnel_required` path (on_demand after `dialFor`, with `viaTunnel` or `ErrTunnelRequired`) runs only when a route comes up between the RouteActive check and `dialFor`. It has no direct test; the first path is tested in refresh and abi. | Engine, wave 4 lane 4C |
| RIG-WHILE-CONNECTED | No rig check asserts the new answer. `ladder-scope.while-connected.button_applies_nothing` (`test-rigs/worldbox/driver/ops_ladder.go`, about lines 673-681) passes for any outcome that is not "updated", and its comment and branch still explain the `unknown_pack` answer fixed in wave 1. Today's evidence is `outcome=tunnel_required`. Wanted: assert `b.outcome == "tunnel_required"` in the else branch and drop the unknown_pack branch. Optional: one press on a fresh phone before any note is written, expecting `unreachable` and the github class `nothing_new`. No world presses the button on a ladder that finds nothing, so that case is covered by Go tests only. | Rig owner; wave 3 or 4F |
| RIG-FULL-COUNT | `build/finish/items.json` item RIG-FULL still says 42 worlds; the full run has 44 (checked with `test-rigs/worldbox/e2e.sh --plan full`). | Lead |
| FAKEWORLD-L3 (L11, R-RIG-13) | fakeworld has no floating-address and no standby endpoints, so the wizard end-to-end test for a pack change uses rotation level L4 and tests only the sign, write and supersede join. An L3 (address move) and a standby version of that test need those endpoints. | Wave 3 |
| GOPROXY-DEFAULT (L12) | Not decided. Whether the three direct Go-proxy readers stay on by default depends on a measurement: does a first read through the Go proxy list a note repository in Google's public index. It needs a throwaway account from the owner (queue step 5). Until then the readers stay on, and fresh phones read through them in the rig. | Owed: queue step 5, then lane 1C's item |
| R-UI-12 (rest) | The "Keep files working" summary for a relay with no mirror and a real GitHub note is now right, but the screen decides it from the GitHub row itself. No member of `FreshnessStatus` says it, so the rule lives in the screen, not in the wizard. | Wave 4, publisher screen and wizard |
| R-UI-13 | The `people_behind` line says how many people need a new file but not who, and offers no action, so the only sure move left is new files for everyone, which stops every current file. Naming them needs a per-person flag from the wizard (mark them in the People list) and a new string with Persian. The existing sentence "People who already have a file need a new one" is not true under `people_behind`, so it was not reused. | Wave 4, publisher screen and wizard |
| R-UI-11 (remedies) | `pub.addons.gittag.filler.pack_expired` and `.signed_pack_changed` say what is wrong but not what to do. The remedy (signing the relay again, see PACK-MISSING-RESIGN) is built in wave 4. | Wave 4 lane 4B |
| SEAMS-F3 (precheck) | The mirror-set case is closed (`core/abi/stored_route_mirror_dates_test.go`). Open: no test runs `RouteConnectPrecheck` on the real fixture with an expired mirror set. The precheck reads no mirror set and no date, and the route `ExpiresAt` case in the real past is covered by `TestStoredRouteConnectsAfterItsDates`. The exact case needs the fixture re-minted with the real helper; the fixture's publisher key is not in the repository and must not be used. | Engine; wave 4 with the file-life rig cases (4F) |
| PUB-5 | The app-open pass retries a failed note signing 10 minutes after the last try for every `sign_code` except `pack_too_big` and `pack_missing`. So `helper_too_old`, which cannot succeed before the app is updated, and `pack_mismatch` are retried every 10 minutes for good. B4 says so; whether helper codes that cannot change should stop retrying is open. | Spec (§6.1 B4) and wizard, wave 4 |
| PUB-4 (second half) | `publish()` drops `notes_written`, so for a relay with no mirror a failed GitHub write still counts as published. The callers that gate on `prior_pack_had_refresh_addresses` are not affected, and the rotation path now warns when the note was signed but GitHub surely did not take it. | Wizard, next wave that touches publishing |
| PACK-MISSING-RESIGN | `pack_missing` has no one-tap repair. Wanted: a "sign this relay again" action (one wizard command) so a relay whose signed file is gone from the phone can sign again without an address move or an add-on change (`build/finish/wave-1b/shapes.md` section 4). Today the screen says a backup restore or an address move repairs it. | Wave 4, wizard and publisher screen |
| SUPERSEDES-16 | The earlier-pack list keeps 64 ids, but a document names at most 16 (`MAX_SUPERSEDES`). When a relay has more than 16, phones holding the oldest files refuse its notes and need a new file; the screen should say so (W1B-CUST-4). | Wave 4, wizard and publisher screen |
| L1A-UNCONFIRMED | Decided by the lead (2026-12-05): keep the old address. On `note_outcome` `unconfirmed` (GitHub's answer was lost: the words `network` or `github`) with no refresh address that took the document, an L3 must keep the move AND keep the old address answering, list it with the relay's left addresses (`unreleased_addresses`, the card's give-back action) and say when to give it back (once the GitHub row shows the note written). Not built yet: today the old address is still released, with the warning `note_write_unconfirmed`, so people on it are cut off until the next app-open pass writes the note. Build it together with TAG-TRIED and REV2-7, which make "unconfirmed" rare and exact. Check first that the give-back verb can drop an address the relay still answers on. | Wave 2 (a build safe to hand over), Go deploy lane and wizard |
| TAG-TRIED (R-ROT-3 step 3) | The wizard cannot tell, for the failure words `network` and `github`, whether the tag was written, so it counts them as may have gone out. Wanted: one boolean in the failure JSON of `note-gittag publish` (`publisher/deploy/freshness/backends/gittag/publish.go`, `publisher/deploy/cli/cli_note_gittag.go`), for example `"tag_tried": true`, set only once createTag was called; the wizard then reads it in `addon_notes.rs` `NoteFail::gittag_may_have_written`. No engine export changes. | Go deploy lane, then the wizard |
| REV2-7 | A `publish-freshness` helper that is killed or prints no readable result is an Err, and a mirror row `ok:false` after a transport error counts as not sent, so an L3 is undone although a mirror may have taken the document before the answer was lost (against L1 a). Wanted: the Go helper prints a per-mirror `sent` fact (set once the upload request was made); the wizard counts a lost answer with `sent` as may have left (`cli_bridge.rs` publish-freshness parsing, `commands.rs` `Shortfall::may_have_left`). | Go deploy lane, then the wizard |
| DOC-GO-COMMENT | `publisher/deploy/freshness/document.go:97`, the comment above `MaxSupersedes`, still sends a holder more than 16 ids behind to "the bootstrap-pointer layer", which wave 1 removed. Change the last sentence to "that recipient needs a new file; nothing else reaches it." No lane of the closing round owned `publisher/deploy`. | Go deploy lane, next touch |
| CORRUPT-PACK-LIST | Signing now fails closed when `daal.pack_ids_before.<op>` cannot be read or does not parse (W1B-CUST-2). A corrupt list then blocks every signing of that relay, an address move included, and there is no in-app repair. It needs a bug or custody damage to happen. | Wave 4 or 5, wizard |
| S-12-LEGACY | Note rows turned on before this build have no `before_fps` list, so their `people_before` count still drops only with "New files for everyone". | Wave 4, wizard |
| R-ROT-7D | `fold_upload` still drops a failed raise of the sequence counter to the helper's own sequence (`.ok()`). Only an older helper that derives its own sequence can be ahead, and the counter was recorded before the call. | Wizard, next touch |
| RUI2-2-RACE-TEST | The fix for W1B-RUI2-2 (1) is in (the people count is taken after the helper call, just before the save, in `write_gittag` and `write_dns`), but no test covers the race. | Wizard, next touch |
| REV2-3-FOLLOWUP | A rebuild rung that fails after the new server is built and before the publish (the re-sign fails, say) still returns an error with no history row. The record now names the new server, but the history and the signed pack do not. A "finish this rebuild" retry (sign and record only) would close it. | Wave 5, wizard |
| ROTATE-ERR-CODES | Done in the second closing round (2026-12-05): the screen maps `E_ADDRESS_MOVE_UNDONE` and `E_ROTATION_NOT_RECORDED` (`client-ui/src/publisher/failureText.ts`), an inner `E_CUSTODY_LOCKED` shows the unlock sentence again, and after a move that stands but was not recorded the sheets close their danger button. What the screen still cannot say is in the rows UNDO-LEAKED, NOT-RECORDED-FACTS and BLOCKED-REASON-WORD. | Done; rest in wave 2 |
| STANDBY-NOTE-OUTCOME | Done in the second closing round (2026-12-05): the standby code sheet reads `note_outcome` (`standbyNotTold` in `AddonsSection.tsx`) and says "not told" or "could not confirm" for a relay with no refresh address. The rest is the row STANDBY-SECOND-WRITE. | Done; rest in wave 2 |
| S-9-TLS | The disguise change: `relay_rotation.rs` still computes `files_can_learn` from the refresh addresses only, and `RotateTlsSummary` has no `note_outcome`. The screen overrides the headline from the GitHub row read before the change and says "once it is written". Wanted: `note_outcome` on `RotateTlsSummary`, as on `RotateExecuteOutput`, so the result can say written. | Wave 4, wizard and publisher screen |
| S-16 | (b) "Add two refresh addresses below, then rebuild the files" (`pub.fresh.pack.not_healing.body` and `.body_dated`) is a next step that does not work: adding an address signs nothing, and making a person's file signs again only when the relay's identity or the publisher name moved (`relay_identity.rs` heal_after_reply). Needs a wizard change (sign again when the address set first meets the floor, or on Save) before the sentence can stay. (a) "The files people are holding can repair themselves. They carry N refresh addresses" is said from `mirrors_in_pack`, the stamp of the last signing, also about files handed out before it. A true "files you made since {date}" needs one stored time from the wizard. | Wave 4, wizard and publisher screen |
| REV2-2-CONFIRM | The address-change confirm sheet still says people find the new address by themselves from `mirrors_in_pack > 0` alone. When a refresh address was removed since the last signing and fewer than two companies are left, the move signs a pack with none and sends nothing (REV2-1), so the sentence is false before the move. The result sheet is fixed. A true confirm sheet needs a wizard fact "the configured endpoints meet the floor" in `wizard_freshness_status`. | Wave 4, wizard and publisher screen |
| REV2-5-FOLLOWUP | A GitHub row with `carried_document` true and a non-empty `sign_code` (a move whose note could not be signed) shows only "Last updated ...". It names no problem and no next step. A line "the last note still names the file from before the move" plus the sign_code next step needs a new key. | Wave 4, publisher screen |
| L6-NO-EPOCH | The address-change sheet treats a GitHub row with no `epoch` (written by an older build) as "cannot tell" and shows the no-self-heal sentence until the next note write. The safe side; accepted. | Accepted limit |
| HARNESS-GAPS | No harness scenario for the Google-only relay, the disguise sheets (`body_note`, the Google variants) or the standby "not told" line; unit tests only. The rotation progress step names reach no screen (no listener in client-ui); if one is added it should read the result codes, not the step messages. | Wave 4, publisher screen |
| UNDO-LEAKED (1c) | When giving back the NEW address of an undone move fails, the error is wrapped as Pricing: the screen cannot name the second billing address, and an inner `E_CUSTODY_LOCKED` arrives as cause `error`, so the unlock sentence is lost. Wanted: the leaked floating-IP id as a third tail word of `E_ADDRESS_MOVE_UNDONE`, and the inner `E_` code taken before `unwind_failed_rotation` wraps the error. Until then every undone message ends with a line that says to look for a stray reserved address at the hosting company. Details in `build/finish/wave-1c/handoff.md` items 1 and 4 (ignored by git; copy the shape into the wave's brief). | Wave 2, wizard |
| UNDO-RESTORE-ERRORS (1c) | `unwind_failed_rotation` swallows a failed record restore and a failed `SignedState::restore`, then gives the new address back anyway. If the record cannot be put back, the app still names an address that is gone. Wanted: when the record cannot be put back, do not give the new address back; answer that the move stands. | Wave 2, wizard |
| NOT-RECORDED-FACTS (1c) | `E_ROTATION_NOT_RECORDED` does not say whether people were told, so the screen says "Daal cannot tell whether the people you share the relay with were told about it". Wanted: the rotation's `note_outcome` and whether enough refresh addresses took it, as two more tail words. Its Rust sentence "the relay's note or refresh addresses may already name the new address" is false for a relay with no refresh address whose note was not written (Details text only). | Wave 2, wizard and publisher screen |
| STANDBY-SECOND-WRITE (1c) | `addon_standby.rs` `promote()` reports the outcome of the FIRST GitHub write; the second write after the state is Promoted is thrown away. The code sheet therefore says "could not confirm" for `not_written`. Wanted: fold the second write into `note_outcome`, and carry `prior_pack_had_refresh_addresses` on `StandbyPromoteResult` so the sheet need not read `wizard_freshness_status` before the switch. | Wave 2, wizard and publisher screen |
| BLOCKED-REASON-WORD (1c) | When `freshness::publish` itself fails with a coded error on a relay with refresh addresses, the reason word is always `sign_failed` and the code rides only in the detail. An undone move then shows the generic failure sentence, and the warning of a completed move says "Daal tries again" also for a locked key store. Wanted: the code in lower case as the reason word (as `mirrors_short` already does). The over-budget detail text also still tells the person to check the new address, which no longer exists after the undo. | Wave 2, wizard |
| HELPER-IP-IN-UNDONE (1c) | An inner `E_HELPER_IP_STALE` or `E_HELPER_IP_MISSING` inside `E_ADDRESS_MOVE_UNDONE` gets a try-again line but does not open the helper-address repair card, because `runMgmt` reads only the outer code. | Wave 4, publisher screen |
| NOT-RECORDED-TITLE (1c) | After a move that stands but was not recorded, the address sheet hides its confirm text and closes its danger button, but its title still asks "Change the address of {relay}?". Seen by the lead in the harness. A title for that state is owed. | Wave 4, publisher screen |
| FA-DIGITS | Seen by the lead in the harness in Persian (2026-12-05): some counts on the publisher pages were drawn with Latin digits inside Persian sentences. `pub.keep.addresses.count` and `pub.danger.address.confirm.count` are fixed (they go through `num` in `client-ui/src/publisher/ui.tsx`). Other `String(n)` values inside translated sentences on the publisher pages were not searched for; every count should go through `num`. | Wave 6, Persian and publisher screen |
| FA-EMPTY-FILES | `client-shared/i18n/mobile.fa.json` has 100 of 104 values empty and `onboarding.fa.json` 119 of 119, so the app falls back to English there (`client-ui/src/lib/i18n.ts`). Find out which of these keys a screen still shows, write Persian for those and delete the rest. | Wave 6, Persian |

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
- [ ] **6. After waves 0 and 1.** Owner approves the Persian word list by sample. Lead installs the APK, lets the app write a real note on the notes account, sees "Works" in the backup-routes check on the spare phone within three days (LAD-2, NOTE-4), captures DNS (no question holds "daal"), tries the DNS reader beside a second VPN app (DNS-UDP). Unblocks wave 4.
- [ ] **7. After wave 2 (lead).** First real APK script run with the key from outside the tree; install over the Samsung's real state (SD-2); backup off; check words on two phones; swipe away and reopen (PA-26); open from Telegram and WhatsApp (UX-19); insets, colours, right-to-left (OP-2); hand-over on the stock spare with Play Protect; prove the CI drafts.
- [ ] **8. After wave 2 (owner).** Backup on the main phone, restore on the spare (BK-FIELD, RG-11, RG-14, FP-4). First read of the threat model, Persian page and consent text (TM-1, FP-7, PILOT-2).
- [ ] **9. After wave 2 (lead, then owner).** Rehearse the network test on both phones; open a sealed report; outside baseline; hello captures (NT-REHEARSE, DESYNC-PHONE, REALITY-HELLO, PROBER-H-1). Then one short observe-only reading from Iran on a throwaway relay, deleted afterwards (decision 7).
- [ ] **10. Before the wave 3 upload (owner).** New repository with one stub README commit; choose the second host that is not GitHub; give the lead both addresses.
- [ ] **11. After wave 3.** Lead signs with the real key from outside the tree; owner uploads relay-v1.7.0 to the old repository, the new one and the second host (REL-NEXT); lead pushes the pin commit and rebuilds. On the dedicated accounts, one throwaway relay and standby address for a day (about 3 euros plus server hours): setup, health, a connect on every route, both hello forms. Switch to the standby and see a real micro note through DNS and the tag, and the typed 26-character code; time the switch. **Block the first address for one phone and see it recover by itself.** Read one full note. Rebuild and see the phones follow. **Try the Cloudflare door on the real zone** (GATE-S1, GATE-S-1, GATE-C, GATES, LAD-4, LAD-7, W3-6, W3-10). A fault found here goes into relay-v1.7.1 during waves 4 to 6.
- [ ] **12. Before wave 4 (owner).** Canary and probe DNS zone, about 10 dollars a year, neutral names, own account, registrar privacy on (CANARY, NT-CANARY).
- [ ] **13. After wave 4 (owner and lead).** Google channel by hand with the sealed container (GATE-G); the prune past 40 tags and the weekly DNS turn (LAD-9); second carriers rehearsal with a DNS capture.
- [ ] **14. After wave 5 (owner).** On the real Hetzner account, small cost: renew everyone after a rebuild, release a reserved address, the section 17 and 18 checks (PB-28, S17-PHONE, S18-PHONE, S18-FIXES-PHONE); "replace the hosting key" with a second key.
- [ ] **15. After wave 6 (lead).** Secret scan over the whole history and the snapshot tree (SEC-SCAN); build the family APK with the script.
- [ ] **16. After wave 6 (owner).** New Hetzner key, best in a new project; rent the family relays from relay-v1.7.0, the second in another location; follow RECIPE in order; make the family's files; delete older relays and revoke the old key (FP-8, OLD-RELAY, FP-6); one standby switch and note read.
- [ ] **17. After step 16 (lead and owner).** The whole phone checklist on both phones in English and Persian (PHONE-1, MP-47, MP-17-ids, AC-22); the owner reads the Persian on a phone (FA-3); one from-zero publisher walk on the wiped spare; one carriers run; final read of the threat model, Persian page and consent text, with the list of what changed; nearest match to the family's phones (FP-3).
- [ ] **18. Closing round**, then walk the touched rows again.
- [ ] **19. Last (owner).** Move the code to the new repository as a clean snapshot; make the old one private once CI and both phones use the new pins; check the download page again (REPO-3, PUB-DL); remove old test account data; confirm the old Hetzner key is dead; first observe-only session inside Iran: compare the two hello forms on one route and collect the reports (FP-5, NT-IRAN, IRAN-CHECKS).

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
