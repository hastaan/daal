# Daal — post-Phase-45 backlog

> **This file is history up to 2026-11-20.** The current list is
> [`docs/backlog-finish.md`](backlog-finish.md). Start there. Nothing
> after the redesign (the add-ons waves, relay-v1.6.0, the update ladder
> rounds, PR 23) is written here. On 2026-12-04 the boxes below that the
> tree shows are done were ticked, or re-worded where only part is done,
> each checked against main at `4132e90`. Sections that were not checked
> were left as they were.

**Last edited 2026-11-20 (`84ef0c5`); boxes brought up to date 2026-12-04
against `4132e90`.** The older note follows: *re-verified 2026-08-18
against `247f659`; every open item was checked by reading the cited file
at the cited line that day.* Line refs are from those dates; re-grep
before trusting them.

**How to use this file (history).** Do not pick work from here. The order
below was the order of 2026-08-18; the current order is the wave table in
`docs/backlog-finish.md`. The old rule was: pick from the top. Ordering is: (1) what the
NEXT wave consumes, (2) what the app currently tells the user that is not
true, (3) recovery-path correctness, (4) reachability, (5) release/CI,
(6) items honestly sized as waves of their own. Sizes are stake-money
estimates, not aspirations.

**Sizes:** `1h` `½d` `1d` `2-3d` `wave` (its own multi-day effort with a
design decision inside it). A size of `wave` on an item that reads like a
one-liner is the most important thing on that line.

**Reconciled 2026-08-18, after the fact.** This revision was first written
while three other owners were changing the same worktree (a capability sweep,
a telemetry audit and a platform/data-plane lane), and it carried a notice
saying to believe the tree over the file on B2, C3 and D1. **That notice is
now discharged**: a reconciliation pass re-read every item whose subject any
lane had touched, ran the full gate suite green, and folded the results back
in. B2 is `[~]` with the remaining work split into B2-a…d; D1's honesty half
is closed as `[x] D0`; C3 is unchanged and still open. The three companion
documents — `docs/capability-matrix.md` (reachability),
`docs/platform-reality.md` (per-OS truth) and `docs/telemetry-audit.md`
(measured vs invented) — were checked against this file and against the code,
and no longer contradict it. **Where any document disagrees with the tree,
the tree is right.**
Everything in §11 (this pass's own changes) is unaffected.

**2026-11-18 — the "truth wave".** The worldbox end-to-end rig
(`test-rigs/worldbox/`, `./daal e2e`) found 30-odd defects and observations
in seams no unit test crosses; this wave fixed most of them in the tree.
**§13 at the end of this file** lists what that closed here, and the items it
opened (TW-1…TW-14: one relay re-release, one Android library rebuild, the
wizard's signing order, and the phone checks nothing on a laptop can do).
The per-finding record is `test-rigs/worldbox/FINDINGS.md`; items above §13
that the wave touched carry a one-line *2026-11-18* note.

---

## 0. Landed — evidence kept, do not re-litigate

Compressed from the previous revision. Each of these was individually
re-verified today; the full narrative lives in the commits.

**Workstream E — sharing model & publisher** (all four closed)
- **E1** plain `.sbp` connects (`eb42f28` pipeline, `d06be4c` wizard, `d80c638`).
- **E2** publisher simplification: PINs *eliminated* not unified (Device
  Custody v1, `pin_lockout.rs` deleted), `helperIp.ts` auto-detects,
  roster de-duplicated into `RelayListPage.tsx` (`d80c638`).
- **E3** real app icon (`5a8b063`). **E4** delete routes/publishers +
  real teardown + provision rollback (`05d0e30`, `58f3fb8`).

**Workstream A — UI honesty** (A1-A5, A7 closed; A6 partial, see §4)
- **A1/A2** `proven` flag; the 30/90 fabrication is gone (`98edc81`).
- **A3** `ProbeUnimplemented` (-1000) → "unavailable", not fake success (`45b54b2`).
- **A4** real clipboard export + surfaced errors (`b4eb23f`).
- **A5** per-route connected state + one-tap Disconnect (`3fae4e5`);
  refs today are `NetworkPage.tsx:69 activeRouteId`, `:116 onDisconnect`,
  rendered `:249-250` and `:334`.
- **A7** zero `Coming soon` / `fountain` in `client-ui/src/publisher/*.tsx`.

**Closed this pass, as already-done:**
- **B3 — persist a real "last bootstrap refresh" timestamp. DONE, and it
  was done before this pass; only the comment lied.**
  `core/abi/scheduler.go` reads `scheduler:last-bootstrap-refresh` in
  `storeSource.LastBootstrapRefresh` and *writes* it in
  `refreshExecutor.RefreshBootstrap` (only on a successful
  `bootstrap.Provider.Refresh`). Both halves are on the production path —
  `ensureScheduler` constructs `storeSource` and `refreshExecutor` with
  the same `c.store`. The item existed because the read carried a comment
  reading "We do not yet persist a top-level last bootstrap refresh",
  written before the write half landed and never updated. Comment
  corrected this pass. **Cadence is exact, not approximate.**
- **C4 — tag bump. DONE.** `git describe --tags` = `v0.2.0-dev-13-g247f659`;
  `v0.2.0-dev` exists locally *and* on origin (`ed7d79b`). Branch
  `fix/android-dataplane-exclude-self` no longer exists locally or on
  origin — merged and deleted.
- **Phase-45 exit gate: drop `libsing_box.so`. DONE.** No `libsing_box.so`
  in the staged tree: `gen/android/app/src/main/jniLibs/*/` contains only
  `libdaalcore.so`, `libdaal_desktop_tauri_lib.so`, `libdaal_deploy.so`
  and (arm64 only) `libcronet.so`.
- **Trust/labels: `burnpressureVerdict` is no longer a deterministic
  stub.** `client-ui/src/backends/tauri.ts:803` derives it from
  `rawSkippedFamilies()` — real engine data — and returns
  `evaluated:false` when the engine did not answer, rather than a
  confident "no burn pressure" over an empty list. The `cellLabel*` half
  of that item is still open (§4). Old ref `:353` was stale; the contract
  lines are now `D2Contract.ts:456,459,460`.

**Fixed this pass (see §7 for what changed):**
- **Known-red `bundle/go TestSubkeySignedSampleArtefact` — GREEN, and
  now actually asserting.** It was already not red (a previous pass had
  softened it to a loud skip), but a skip is not a test: the fixture was
  going unverified. Fixed properly with a Go clock seam.
- **`AddSheet` showed the user a fingerprint phrase Daal invented.**
  Found this pass, fixed this pass. Details in §7.

---

## 1. What the SELECTION wave consumes — do these first

Selection reads signals. Wiring a selector onto absent signals produces
confident wrong answers, and the UI explains its reasoning, so a wrong
answer arrives with a rationale attached. These two are the gate.

> Full inventory, MEASURED-vs-INVENTED table, gap list and privacy
> reasoning: **`docs/telemetry-audit.md`** (compiled 2026-08-18). Read it
> before starting the selection wave. Headline: `selection.Decide` reads
> exactly three inputs, and **two of the three had no producer anywhere in
> the tree**. One of them now does.

- [~] **B2. No live `NetworkSignals` feed; `netmem` is never swept.**
  *(Half closed 2026-08-18 — see §11.)* **DONE:** the sweep is now a real
  scheduler action (`KindNetmemSweep`, 24 h, stamped in
  `secrets_kv["scheduler:last-netmem-sweep"]`, visible in
  `engine_scheduler_status`), so netmem's 30-day TTL is enforced instead of
  merely documented; and the **5 error-derived** signals now have a genuine
  producer — `abi.activeNetworkSignals` reads the newly-durable
  `routes.last_failure_category` through `selection.SignalsFromCategories`
  and feeds the one production `Decide` call, so the diagnostics explanation
  stops reporting an empty signal set on every device.
  **What is left is the part the original entry was right to call a `wave`,
  now split into the four things that actually block a selector:**
  - [~] **B2-a. The network ID is a constant, so "per-network" is
    per-device.** *Android half done (checked 2026-12-04): the VPN
    service has its own network callback
    (`plugins/daal-platform/android/.../vpn/NetworkWatch.kt`, tested in
    `NetworkWatchTest.kt`) and tells the engine when the network changes
    (`7b20c44`, §16 MP-26/MP-27). The web view now passes the network kind
    (`client-ui/src/App.tsx:153`). The desktop half is left out of the
    family test (desktop is not in scope; see `docs/backlog-finish.md`).
    The text below is the original entry.* `engine_network_changed`'s only production caller is
    `client-ui/src/App.tsx:147`, which fires
    `contract.networkChanged('unknown','','')` — the *same three arguments*
    — on both the browser `online` and `offline` events, and
    `grep -rn network_changed --include=*.kt` is **empty**, so Android, where
    Wi-Fi↔cell roaming is the entire point, never supplies an identity at
    all. `netmem.HashID` is correct and privacy-preserving and is being
    evaluated on constant input. Everything keyed on network is therefore
    keyed on nothing: netmem blobs, the `(family, network)` escalation ladder,
    the 3B/3C hints — and decisively `cdn_wide_failure`, specified as "2+
    candidates failed across **3+ networks**", which is unsatisfiable in
    principle until this lands. Needs an Android
    `ConnectivityManager.NetworkCallback` in the daal-platform plugin plus a
    desktop OS-info path; **the engine side is already built and correct**.
    Size: `1d`.
  - [ ] **B2-b. `RouteFamilyStats` has no writer, so the selector's largest
    scoring term is unreachable.** `rankCandidate` swings ±2000 on
    `LookupHint`, which reads `netmem.Snapshot.RouteFamilyStats`;
    `selection.Apply` is the only thing that writes that map and has **zero
    production callers**. This is the selector's own write-back loop, so it
    must land *inside* B1 rather than after it — otherwise `rankCandidate`
    reads as though it works while its dominant term is dead. Size: `½d`
    (within B1).
  - [ ] **B2-c. The 4 probe-derived signals have no prober.**
    `protocol_whitelist_mode`, `cdn_hostname_blocked`, `cdn_wide_failure`,
    `stateful_reassembly_present` are cross-candidate/cross-network
    aggregations; no single classified error implies any of them.
    `engine_probe_dns`/`engine_probe_tcp443` are the intended home and return
    the `ProbeUnimplemented` sentinel. **Do not synthesise these from a lesser
    fact.** `cdn_wide_failure` propagates a cooldown to every sibling carrying
    a `cdn:*` tag (`PropagateCooldown`), so one fabricated instance burns a
    user's whole relay set on one bad café AP. Either build the prober — and
    then decide the battery and traffic-fingerprint cost the original entry
    correctly flagged — or ship 5-of-9 and make the absence explicit in the
    explanation rather than indistinguishable from "probed and negative".
    Size: `wave`.
  - [x] **B2-d. netmem snapshots are written only on a network CHANGE.**
    *Done 2026-12-11, wave 7 L5e: the RouteHealth write is deleted (nothing read it; `routes.cooldown_until` holds the cooldown); the "only on a change" half stays as B2-a left it. The text below is the original entry.*
    `abi.captureAndPersist` runs from `NetworkChanged` and nowhere else —
    there is no periodic write and none on `Shutdown` — so the common path
    (app killed on the same network, which on Android is constant) loses
    everything since the last roam. Compounded by B2-a, which means the
    change almost never fires. Related and cheap: `snap.RouteHealth` is
    written by `captureAndPersist` and **never read back**; the restore its
    own comment references ("intentionally additive — see note below") does
    not exist and there is no note. With the durable `routes.cooldown_until`
    column added this pass it is now largely redundant, which argues for
    deleting the write rather than adding the read. Size: `½d`.
  *2026-11-18 (truth wave, CEN-1/CEN-2):* the engine now has one real
  producer of failure signals from the data plane — a connect is proved by a
  round trip, a failed proof is classified by phase and recorded
  (`RecordFailure` + cooldown), and a connected route is re-proved every
  ~3 min and on a network change (`abi.CheckActiveRoute`). It is per-route
  only; the network-wide categories still need a second observation
  (TW-5).
- [ ] **B1. The selection engine's only production caller is diagnostics.**
  `core/internal/selection/` is fully built and tested — `Decide`
  (pipeline.go:68), `PlanRace` (race.go:37), `Shortlist` (shortlist.go:28)
  — and the single production call site is
  `core/abi/refresh.go:253`, inside a diagnostics explanation. Wire it into
  connect / SetRoute. Size: `wave`. **Do not start this before B2**: a
  selector fed by B2's absent feed is worse than no selector.

- [ ] **B4. Nothing charges the byte counter, so the whole budget subsystem
  reads zero.** *(New, from the telemetry audit.)* `budget.Engine.Add` has
  exactly one caller in the tree — `proxy.Pipe` — and **`proxy.Pipe` has zero
  production callers** (`core/engine/inlet.go:49` mentions it only in a
  comment). The charging middleware the subsystem was designed around was
  never inserted into a data path. So `budgets[].consumed_bytes` is 0 and
  `exhausted` is false in every install and always will be;
  `pathmanager.Rank`'s `consumedFraction` term is inert; `StateBudgetExhausted`
  can never be entered; and the hourly `KindBudgetReset` action rolls over an
  empty counter every hour of every day. This is the same root cause as CM-1
  (§2) seen from the decision side rather than the display side — **fix them
  together**, because a byte count that reaches the UI but not the budget
  engine would leave `Rank` still deciding on zeros. Size: `1d` + hardware to
  assert on. **Selection wants this**: consumption is the only "am I about to
  burn this route" input the ranker has.
- [x] **B5. The 3B/3C per-network hints are inert in both directions.**
  *Done 2026-12-11, wave 7 L5e: marked dead. The two ABI hooks, the four netmem record/lookup funcs and the Snapshot fields say DEAD HINT/HOOK (B5) in their doc comments. The text below is the original entry.*
  *(New, from the telemetry audit.)* `abi.RecordRendezvousWinner` and
  `abi.RecordChosenMasqueSubmode` are documented as "the engine-side hook for
  the callback" and have **no Go caller and no ABI export** — they are not in
  any `*_export.go` or `*_gomobile.go`, so no host can reach them either.
  Their read counterparts `netmem.LookupWinningRendezvousChannel` /
  `LookupLastUsedMasqueSubmode` likewise have no caller, and the whole
  `core/transports/{masque,snowflake,…}` layer is off the production dial
  path. Four fully-tested per-network memory fields therefore describe a
  feature that cannot execute. Either wire the transports or mark the
  telemetry dead in the doc comments — as written it reads as working.
  Size: `½d` to mark, `wave` to wire.
- [ ] **B6. Family cooldowns and the escalation ladder are session-scoped.**
  *(New, from the telemetry audit.)* `pathmanager.Manager`'s `familyCooldown`,
  `familyEscalation` and the 3-failures-in-1h `failures` window live only in
  in-memory maps and reset on every process start — which on Android is
  constant. A family that is being systematically blocked restarts at ladder
  step 1 several times a day, so the V2.3 5min/15min/1h/4h/24h ladder never
  reaches its upper rungs in practice. The durable route-level columns added
  this pass do not cover this: the ladder is per `(family, network)`, not per
  route. Size: `½d` (persist beside the route history, keyed by the same
  hashed network — which needs B2-a to be worth anything).

---

## 2. Things the app currently tells the user that are not true

- [x] **H1. The trust word-grid falls back to placeholder words.**
  *Done (checked 2026-12-11, wave 7 L0): no engine words gives one red line and only "No" (backlog-finish row H1, 2026-12-05), and `preview_bundle` no longer has placeholder words to fall back to (RS1). The text below is the original entry.*
  `client-ui/src/lib/importVerdict.ts` `trustFromVerdict` fills
  `fingerprintEN/FA` from the engine verdict's `HexEN`/`HexFA`, and falls
  back to `base?.fingerprintEN` when the verdict carries none. `base` comes
  from `previewBundle` → desktop-core `preview_bundle`
  (`daal-desktop-core/src/commands.rs:59-60`), which renders with a **four-word
  placeholder list** (`["alpha","bravo","charlie","delta"]` /
  `["یک","دو","سه","چهار"]`). So a verdict with empty `HexEN` puts invented
  words into the grid the user reads aloud to the publisher — the one
  screen whose entire job is that the two sides see the same thing.
  The common path is safe (the engine does supply words, and
  `AddSheet.tsx:191` prefers them); this is the fallback.
  The right behaviour is to **fail closed** — refuse to render a grid
  without engine words — which needs a refusal state and copy in en+fa.
  Size: `½d`. **Related root cause:** RS1 below.
- [x] **RS1. `preview_bundle`'s recovery-phrase preview uses placeholder
  wordlists.** `daal-desktop-core/src/commands.rs:59-60`. The
  *Done (checked 2026-12-11, wave 7 L0): `preview_bundle` renders with the real 2048-word lists embedded in bundle-rs (`render_fingerprint_with_check_words`, `daal-desktop-core/src/commands.rs:71`), held to the Go lists by `bundle-rs/tests/check_words.rs` (shared vectors and pinned SHA-256). Since wave 7 `render_fingerprint` also refuses lists of any other length (FP-RENDER-ANYLEN). The text below is the original entry.*
  authoritative lists are `publisher.DefaultWordlists()` on the Go side and
  Rust has no binding to them. This is the source of H1, and it is why the
  preview panel could not show words at all (see §7). Fixing it properly
  means either an ABI export for the wordlists or embedding them in
  bundle-rs with a gate proving the two copies are byte-identical (the same
  discipline the i18n copies already get). Size: `1d`.
- [x] **W3-11. The L3 button is enabled on relays that cannot do L3.**
  Done 2026-12-11 (wave 7 L3): the health check reads `bind-address` from the relay and the button is off with "too old" when it is missing.
  `AddressSwap.tsx:141` — `const available = canReserve || currentFloatingIpId !== '';`
  — consults the provider's reservation capability and whether a floating IP
  is already attached, and **never** whether the relay's mgmt binary can bind
  an address, which since Wave 3c is the deciding fact. `rotation.ActionForProvider`
  (`publisher/deploy/rotation/action.go:153`, refusing with
  `AvailabilityUnsupported` at `:227` on `!caps.BindAddress`) computes exactly
  this, and is unreachable for the reason in W3-5: `Wizard.rotateRecommend`
  has no caller. The press is *safe* — `daal-deploy assign-fip` probes the box
  first and the sheet renders `pub.rotate.too_old` — but a rung that can only
  fail should be disabled with the reason showing. Size: `½d` (needs
  `rotateRecommend` reachable first, which is W3-5's smallest slice).
- [x] **T1. `cellLabelGet`/`cellLabelSet` are in-memory stubs AND unreachable.**
  `contract/D2Contract.ts:459-460`; implementations in
  `backends/tauri.ts:817,824` are a `Map` that dies with the process. The
  engine side exists (`core/trust/labels.go:33 LabelStore`,
  `:44 MemoryLabelStore`) and is not wired. No `.tsx` calls either method,
  so nothing is currently lying to a user — this is a stub waiting for a
  surface, not a false claim. Size: `1d` (store + ABI + wrappers + a
  surface). Low priority precisely because it is invisible.
- [ ] **CM-1. Nothing counts the bytes that cross the tunnel.**
  Found by the capability sweep (`docs/capability-matrix.md` §2); the *lie* is
  fixed, the *measurement* is not. `abi.ThroughputSnapshot` used to divide
  `throughputCounters.upBytes/downBytes` by the window, and **no code in the
  repository ever incremented either field** — so `ConnectionPage` printed
  `↑ 0 B/s ↓ 0 B/s` for the entire life of every connected session on every
  platform, and `StatusPage` drew a sparkline through it. That is now reported
  as `null` (unmeasured) end to end, gated on the new
  `engine.HasByteAccounting`. What remains is the real counter:
  `core/engine/platform_singbox.go:36-37` declares `bytesIn`/`bytesOut`
  `// reserved for the stats follow-up phase` and nothing writes them, so
  `singBox.Stats()` returns `(0,0,nil)` on a tunnel moving megabytes.
  *(Reconciliation update: `engine_stats_redacted` used to marshal that
  straight through as `bytes_in: 0` into the blob a user exports to a helper —
  where a zero reads as the finding "the tunnel carried nothing" rather than
  as a missing measurement. It now emits `null` behind the same
  `HasByteAccounting` gate, and `core/abi/byte_accounting_test.go` guards both
  surfaces. The **lie** is now fixed on both; the **counter** is still this
  item.)* Wiring it means reading sing-box's clash tracker from
  the platform interface on the tunnel's own goroutine.
  Size: `1d`, **and it cannot be closed from this machine** — the assertion is
  "the number on the phone moves while traffic flows".
  Flipping `HasByteAccounting` to `true` in the same change makes the UI start
  rendering numbers with no UI edits. **Selection wants this**: per-route
  observed throughput is the most direct "is this route actually working"
  signal there is, and it is absent.

---

## 3. Recovery-path correctness — the layer beneath freshness

These are what a censored device falls back to. All five re-verified true.

- [x] **W3-1. The bootstrap pointer hosts are placeholders, so the layer
  beneath freshness is inert in production.**
  *Done (checked 2026-12-11, wave 7 L0): the pointer layer is retired (wave 1: `core/bootstrap/bootstrap.go` `ErrPointerLayerRetired`; Refresh dials and looks up nothing). The text below is the original entry.*
  `core/abi/refresh_freshness.go`'s `recoverViaBootstrapPointers` is what
  runs when every freshness mirror in a pack is blocked. It walks the
  embedded pointer list, and that list ships pointing at
  `https://bootstrap-primary.daal.example/dir.sbp` and its fallback twin
  (`core/bootstrap/embedded/fixtures/pointers-{primary,fallback}.json`,
  embedded at `embedded.go:22`; both signed, both `valid_until`
  2027-05-07). Those are genfixtures placeholders, not hosts. Needs, per
  pointer: a project-controlled domain on infrastructure whose blocking is
  expensive for the censor, serving a directory `.sbp` signed by a Tier-1
  publisher, with the pointer set re-signed by the project root before
  `valid_until` lapses. **Do not substitute plausible-looking hostnames** —
  a placeholder fails visibly, a wrong hostname fails like censorship.
  Size: `wave` (it is an infrastructure + key-ceremony job, not a code job).
- [x] **W3-2. `FetchRaw` reads the response body unbounded.**
  *Done (checked 2026-12-04): `core/bootstrap/fetcher.go:125` now reads
  through `readBounded` (`:133`) with `MaxRawResponse = 33 << 20` (33 MiB,
  `:149`), which clears the 16 MiB bundle ceiling; landed in `63849dd`.
  The text below is the original entry.*
  `core/bootstrap/fetcher.go:120` is `io.ReadAll(tlsConn)` with a deadline
  as the only limit. Wave 3b widened exactly this path: it is now polled on
  a schedule against N publisher-supplied mirror URLs, over the plain
  network, from the user's real address. A hostile or seized mirror can
  stream until the timeout and OOM-kill the app on a phone — at the moment
  the recovery channel is being used. Left unfixed deliberately: the cap is
  a design decision. It must clear the V3 bundle ceiling (`core/wasm`:
  ≤4 MiB/module, ≤16 MiB/bundle) or large but legitimate packs start
  failing indistinguishably from blocking. Size: `½d` once the number is
  chosen; choosing it is the work.
- [ ] **W3-9. The self-healing loop still has a manual upload in the middle.**
  Daal signs and publishes the freshness *document* to the mirrors
  (`freshness::publish` → `PublishAll`), but it never uploads the re-signed
  `.sbp` to the download address that document points at. `pack_url` is a
  field the operator types
  (`daal-wizard/src/freshness.rs:414 set_pack_url`, stored at
  `operator_db.rs:884`, emitted as `current_signed_url` at
  `freshness.rs:730`). The recipient fetches `doc.CurrentSignedURL`
  (`core/refresh/relaypack_refresh.go:619`), so if the operator has not put
  the pack there, every device gets a 404 or a digest mismatch and stays on
  the burned relay. Copy names the step in both languages; the *capability*
  — publish the pack through the same mirror credentials that already work,
  and verify the digest at `pack_url` before reporting success — is not
  built. **This is the last courier step in the "no courier" path.**
  Size: `2-3d`. Highest-value item in this section: the backends already
  work (W3-7), this is reusing them for a second object.
  *2026-11-18 (truth wave, LC-2):* what the document points at is now
  usable — the file `bind-and-sign` writes (the signed, credential-less
  pack whose digest the app publishes) is MERGED into a polling phone's own
  credentials, so after L2 and L3 a phone recovers with no new file. Before
  this, hosting that file broke every polling recipient. The upload is still
  the operator's, so this item stands as written.
- [x] **W3-3. Recipients have no manual "check for a new pack now".**
  *Done (checked 2026-12-04): the engine exports `engine_relaypack_refresh`
  (`core/abi/relaypack_recover_export.go:42`), and the Network page has
  the button (`client-ui/src/d2pages/NetworkPage.tsx:19` imports
  `checkForNewAddress`, called at `:679`); landed in `c54e017` and
  `d99c89b`. The text below is the original entry.*
  `core/refresh.RelayPackRefresher.RefreshUser`
  (`core/refresh/relaypack_refresh.go:511`) exists, is tested, and has
  **zero production callers** — only `core/abi/freshness_rotation_wire_test.go`
  and `core/refresh/relaypack_refresh_test.go` reach it. There is no
  `engine_relaypack_refresh` export (compare `SubscriptionRefresh`,
  `core/abi/refresh.go:137`, same shape, wired end to end). So the only
  thing that ever drives a freshness poll is the 60 s scheduler tick, which
  runs while the app is open or the tunnel is up. Under blackout — tunnel
  down, user staring at a dead relay — the one action a user would reach for
  does not exist. Size: `1d` (ABI export + cshared/gomobile symbol + JNI +
  Tauri command + button + en/fa ×2 copies).
- [ ] **W3-8. The shared WS path is not per-recipient and no rotation exists.**
  `specs/per-recipient-credentials-v1.md` §2.1, re-read today: the shipped
  design is ONE shared `ws-in` inbound whose `transport.path` is minted from
  the first recipient and reused verbatim
  (`cmd/daal-relay-mgmt/singbox_users.go:33,59-68,363`). A single leaked
  pack therefore discloses the WS path *every* recipient on that relay uses;
  revoking a recipient does not rotate it; "rotating the shared path for
  everyone at once is the mitigation, and it is not implemented". The spec
  is explicit that this is a deliberate, real weakening. Interacts with
  W3-4: L2 is the rung that would move `ws_path`, and L2 has no button.
  Size: `2-3d`.

---

## 4. Reachability — code that is right and nothing calls it

- [~] **W3-5. Fourteen wizard wrappers exist and no component calls them.**
  *Part done (checked 2026-12-04): the smallest slice landed.
  `Wizard.rotateRecommend` is called by `publisher/RotationAdvice.tsx:136`.
  The other thirteen still appear only in `wizardCommands.ts`. Removing or
  wiring them is wave 6 (lane 6A) in `docs/backlog-finish.md`.*
  `Wizard.rotateHistory`, `rotateRevert`, `rotateRecommend`,
  `finalizePreProvision`, `getSbpPath`, `listCdnFronts`, `pricingLookup`,
  `provisionCdnFront`, `publisherKeyimport`, `storeCloudflareToken`,
  `subkeyActive`, `subkeyHistory`, `subkeyRotate`, `verifyCdnPosture` each
  appear **exactly once** in all of `client-ui/src` — in their own
  declaration in `wizardCommands.ts`.
  *Corrected this pass: the list was fifteen. `qrRender` came off it —
  Wave 4 wired it, `QrSendSheet.tsx:97` calls it.* The user-visible
  consequence is live: `pub.danger.address.field.reason` is labelled "Why
  (kept in this relay's history)", the reason really is persisted, and
  there is no screen that can read it back.
  This class is invisible to `tools/check-plumbing.mjs` by construction:
  the gate is satisfied by the `invoke()` wrapper existing, and never asks
  whether a component calls the wrapper.
  Size: `wave` for the whole list (each needs a surface and en+fa copy);
  `½d` for the smallest useful slice — make `rotateRecommend` reachable,
  which also unblocks W3-11.
  **Teaching check-plumbing the second hop is a separate `1d`**, and it
  cannot be a bare rule addition: switching it on today fails the build on
  all fourteen, so it needs a reasoned allowlist in the same style as the
  four entries the gate already carries.
- [~] **W3-4. Eight of the nine rotation rungs have no button.**
  *Mostly done (checked 2026-12-04): rungs L1 to L6 each have a caller in
  the UI (L3 in `AddressSwap.tsx`, L4/L5/L6 in `RelayRebuild.tsx`, L1/L2
  through the rotate-credentials and rotate-TLS buttons), and
  `tools/check-rotation-ladder.mjs` fails the build if one loses its
  caller (its `UNREACHABLE_RUNGS` list is empty). The three CDN rungs
  (L7 to L9) still have no screen; what to do with them is wave 6
  (lane 6A) in `docs/backlog-finish.md`.*
  `rotate_execute` (`daal-wizard/src/commands.rs:2424`) implements L1, L2,
  L4, L5, L6, L7_CDN_PATH, L8_CDN_HOSTNAME, L9_CDN_ORIGIN. The **only**
  `Wizard.rotateExecute` call site in the entire UI is
  `AddressSwap.tsx:157`, and it passes the literal `'L3'` at `:159`.
  (Step 7's `rotate_credentials` / `rotate_tls` are separate box endpoints
  and *are* wired.) Each missing rung needs its own confirm sheet,
  consequence copy in en+fa, and inputs for region / provider / profile.
  Size: `wave` — this is a design job, not plumbing.
- [x] **W3-12. A reused server keeps a name that no longer identifies it,
  and a guard silently stopped guarding.** Done 2026-12-11 (wave 7 L3):
  liveness by the record's server id first. Observed on live hardware.
  Hetzner server names are derived from (publisher pubkey, region)
  (`derivedServerName`, `providers/hetzner/provider.go:799`), and the
  wizard's "choose an existing server" path rebuilds in place, keeping the
  old name while issuing a fresh publisher key. Floating-IP ownership stays
  self-consistent (labels and `ownsFloatingIP` both derive from the current
  key), so nothing is mislabelled and no delete guard is weakened. The gap
  is NAME-based lookups. `resolveServerID` (`:639` — *the item previously
  called this `serverIDForRecord`; that function does not exist*) is safe
  only because it short-circuits on `rec.ServerID` at `:640` and never
  reaches the name lookup. But `sweepEphemeralKeys` (`:664`) uses
  `ServerByName(derived)` at `:676` as a **liveness proof** — "if a server
  still carries that name, that relay is alive and its provisioning key is
  not ours to remove" — and on a reused server that proof answers "not
  alive" for a relay that is very much alive.
  Consequence is low (deleting a one-shot provisioning key does not break a
  running box) but the next name-based lookup somebody adds inherits it.
  Size: `1d`, **not the one-liner it looks like.** Keying liveness off
  `ServerID` needs a `ServerByID` on the `hcloudClient` interface
  (`client.go:18`) plus `liveClient`, `dryRunClient` and every test fake —
  and it lands in the teardown path, where a wrong answer deletes a live
  server. The tempting cheap fix (preserve the key when liveness cannot be
  proved) is **wrong**: a preserved ephemeral key blocks the next provision,
  which is a failure mode this project already has.

- [x] **CM-3. Six recipient-side contract methods have no screen.**
  *Part done (checked 2026-12-04): `routeDelete` now has a caller
  (`client-ui/src/components/PasteList.tsx:305`). The other five
  (`revocationRefreshAll`, `setRendezvousPriority`, `redistributeRoute`,
  `cellLabelGet`, `cellLabelSet`) still have no `.tsx` caller. That is
  wave 6 (lane 6A) in `docs/backlog-finish.md`.*
  Same class as W3-5, one layer down and on the *recipient* side, so W3-5's
  wizard-only list does not cover them. Each is fully implemented in Go, Rust
  and TypeScript and called by nothing (`docs/capability-matrix.md` §1):
  `routeDelete` (you can delete a whole publisher from `NetworkPage` but not
  one of its routes — an asymmetry a user will hit), `revocationRefreshAll`,
  `setRendezvousPriority`, `redistributeRoute`, and `cellLabelGet`/`cellLabelSet`
  (already tracked as T1, and additionally a `Map` with no engine behind it).
  Size: `½d` each for `routeDelete` and `revocationRefreshAll` — both are one
  row action on a page that already hosts their siblings. `1d` for
  `setRendezvousPriority`, which needs an ordered-list control and a decision
  about what "order" means to a user. `wave` for `redistributeRoute`, which has
  no recipient-side sharing surface to attach to at all.
- [ ] **CM-4. `check-plumbing.mjs` cannot see the second hop, and now there is
  a measured count of what that hides.** The gate's four rules are satisfied by
  an `invoke()` wrapper existing anywhere in `client-ui/` —
  `wizardCommands.ts`, `tauri.ts` and `bridge.ts` all qualify — so a capability
  can be green while no component calls it. The sweep counted **20** such wrappers
  (14 `Wizard.*` = W3-5, 6 `D2Contract` methods = CM-3), verified mechanically:
  each of the 14 appears exactly once in all of `client-ui/src` — its own
  declaration — and each of the 6 has zero `.tsx` callers. A fifth rule
  ("every exported wrapper has a caller outside its own module and outside
  tests") is mechanical; switching it on today fails on all 20, so it lands
  with a reasoned allowlist in the same style as the four entries the gate
  already carries. Size: `1d`. Do it *after* the cheap slices of W3-5 and
  CM-3, so the allowlist starts short.

- [ ] **CM-5. `network_signals` is measured, emitted, and read by no UI.**
  Filed at reconciliation, after `docs/capability-matrix.md` §3 was
  corrected: it had claimed the set was visible on `StatusPage` → "why this
  route", and it is not. The Go side is real —
  `selection.SignalsFromCategories` → `abi.activeNetworkSignals` →
  `engine_diagnostics_explain` emits `"network_signals": [...]` — and then it
  stops. `WhyThisRouteSummary` (`client-ui/src/contract/D2Contract.ts`) has
  no signals field, so `backends/tauri.ts`'s `parseExplanation` drops the
  value; `abi.ExportDiagnostics` does not emit the key either, and
  `StatusPage` truncates the raw blob to 600 chars, so there is no fallback
  path. **This is the Wave-2 cover-SNI shape** — a value crosses three
  layers and a struct in the middle discards it — and it is the exact
  surface the selection wave will need, because a selector that explains
  itself must be able to show what drove the decision. Size: `½d` (add
  `signals?: string[]` to `WhyThisRouteSummary`, carry it through
  `parseExplanation`, render it in the "why this route" panel with en+fa
  labels for the 5 categories). Do it *with* the selection wave, not
  before — the labels should describe what the selector did with each
  signal, not just that it existed.

- [x] **CM-6. The MASQUE sub-mode override is stored and never read.**
  *Honest now (checked 2026-12-04): the control's help text says nothing
  reads it ("Daal cannot dial MASQUE at all", `settings.advanced.masque.help`
  in `client-ui/src/i18n/en.json:83`). The control itself is still there;
  removing it is wave 6 (lane 6B) in `docs/backlog-finish.md`.*
  `SettingsPage.tsx:564-572` → `set_masque_submode_override` →
  `abi.SetMasqueSubmodeOverride` (`core/abi/masque.go:42`) validates and
  persists into `secrets_kv`, and **`abi.MasqueSubmodeOverride()`
  (`masque.go:62`) has zero production callers.** The intended consumer is
  `masque.WithOverrideFn` (`core/transports/masque/masque.go:192`), whose
  own doc comment describes a closure nobody writes; `masque.NewHandler`
  (`:211`) has no production caller either. So a user who pins `h2` to get
  out from under a QUIC block sets a value that survives restarts and
  changes nothing. Size: `½d` for the wiring *if* a MASQUE handler is
  actually constructed on a live path — which it is not, so the honest size
  is "blocked on the MASQUE transport having a production caller at all".
  Until then the right change may be to disable the control and say why,
  which is `1h`. See `docs/capability-matrix.md` §4b.

- [x] **CM-7. The experimental-families toggle cannot change the family set.**
  *Done in the engine (checked 2026-12-04): automatic connect ranks through
  `pathmanager.RankWithExperimentalGate` with the toggle's value
  (`core/abi/connect_auto.go:1207`, landed in `ba20aa1`). One stale line
  is left: the toggle's help text still says "Route selection does not
  consult it yet" (`settings.advanced.experimental.help`,
  `client-ui/src/i18n/en.json:81`). That sentence is now wrong and belongs
  to the strings owner of the next wave that touches Settings. Fixed by 2026-12-05 (checked 2026-12-11): the help text now reads
  "Off: Daal does not choose experimental ways by itself."*
  `pathmanager.RankWithExperimentalGate` (`family_filter.go:80`) has no
  production caller — only tests. The tree already *knew*: both
  `core/abi/abi.go:96` and `core/routestore/family.go:117` say so in code
  comments. It reached the capability matrix as SHIPPED anyway, which is
  the reconciliation failure worth remembering here — the finding existed
  and was not carried across. Size: `½d` to route the ranking call through
  the gate, or `1h` to disable the toggle honestly. See
  `docs/capability-matrix.md` §4b.
  *2026-11-18:* confirmed by the rig on all three opt-in families
  (worldbox O-4), unchanged.

---

- [x] **W5-1. The box binds two listeners for families the relay does not serve.**
  *DONE in the tree 2026-11-18 (worldbox FAM-4), NOT yet on any relay: it needs
  the planned relay re-release (new `daal-relay-mgmt`) and a fresh provision (new
  cloud-init).* cloud-init now writes the relay's family set to
  `/etc/daal/families`; `daal-relay-mgmt` creates inbounds, rows and credentials
  for those families only; `vless-in`/`hy2-in` are baked only when their family
  is served; and both firewalls open exactly `relayports.FirewallPortsFor(set)`
  (443 included — it was unconditional). Contract:
  `specs/per-recipient-credentials-v1.md` §2.3. Rig: world `narrow-relay`, and
  `listener_on_box: false` in `mint/* not_served` on default relays (O-3). The
  original entry follows for the record.
  `cmd/daal-relay-mgmt/singbox_users.go:167,175` calls `appendSSUser` and
  `appendAnyTLSUser` unconditionally, so `ss-in` and `anytls-in` are created for
  every recipient even on a relay whose profile enables neither — and both are
  `default_enabled: false` in every shipped profile. Their firewall ports were made
  opt-in on 2026-08-18 (`relayports.ExtraFirewallPortsFor`), so the fleet-wide
  *reachable* exposure is gone; what remains is two local sockets and credentials
  for them sitting in the sing-box config of a relay that advertises no such route.
  `appendTUICUser` shows the right pattern — append only to an inbound cloud-init
  already wrote — which ss/anytls cannot copy as-is, because both are documented as
  never existing with an empty `users[]` (an inbound nobody can authenticate to is a
  listener that only serves probes). The fix is for the box to learn its own family
  set: an `/etc/daal` file written at first boot and read before appending. That
  changes what the box boots with, on a box with no SSH where rescue mode is the
  only way back, and it needs a fresh provision to test. Deliberate change, with
  Step 7's capability-probe discipline — not a drive-by.

## 5. L3 — measured, released, proven

- [ ] **W3-6. L3's code and pin have landed; it has never run end-to-end
  on real hardware.** *Re-scoped this pass — half of this item is done.*
  DONE: the guest-OS half shipped (`41ab5cc`), the artefact was rebuilt,
  re-signed and re-pinned (`3c32f79`, `0340fb8`), and
  `publisher/deploy/cloudinit/artifacts.go` now records
  `ADDRESS BINDING (Wave 3c). RESOLVED 2026-08-18`, with `v2.yaml.tmpl:148,207`
  carrying `AmbientCapabilities=CAP_NET_ADMIN`.
  STILL OPEN, and it is not code:
  (a) **there is no upgrade path** — `AmbientCapabilities` is written once,
  at first boot, so every relay in the field must be **provisioned fresh**
  from this tree before L3 can work at all; a relay handed only the new
  binary correctly reports `bind-address` unavailable and refuses cleanly;
  (b) `libdaal_deploy.so` must be rebuilt for the publisher half to reach it
  from the phone (see C3);
  (c) it has never been exercised against a live box.
  Size: `½d` of human release work, then one live run. **W3-10 gets its
  measurement for free from that run.**
  *2026-11-18 (truth wave):* (c) is now half answered — the rig drives the
  real `assign-fip` → `/bind-address` → re-mint → connect, and
  `floating-ip release`, against the pinned release artefacts on a lab box
  (world `release.lifecycle`, op `l3`; worldbox LC-O4), and found and fixed
  the naive half of it (LC-3; needs a fresh provision). Still never against
  a real provider or real hardware, and the rig's box holds `CAP_NET_ADMIN`
  by construction, so (a) is NOT exercised there.
- [ ] **W3-10. The L3 15-second budget was never measured, and the window
  it bounds grew in Wave 3c.** `L3_FAST_PATH_BUDGET`
  (`daal-wizard/src/commands.rs:2295`, asserted at `:5708`),
  `rotation.L3FastPathBudget` (`publisher/deploy/rotation/postconditions.go`,
  asserted at `postconditions_test.go`) and the soak rig's
  `v1-5-l3-fast-path` scenario (`specs/blackout-soak-rig-v1.md:392`) all
  pin 15 s, and all three assert it against an *injected* `Duration`.
  The subprocess it bounds used to be reserve → attach → readback → TCP
  probe. It is now capability probe (a full ephemeral-firewall window:
  provider read-modify-write of the rules, TLS handshake, `GET /health`,
  blocking removal in a defer) → reserve → attach → readback → **bind** (a
  second full window, plus its own capability re-check and a
  `POST /bind-address` that configures the address and writes its
  persistence) → reachability probe → re-sign. The number was not moved for
  it. A "fast path" that quietly becomes 30 s is an outage nobody was
  warned about. **Measure the real elapsed time on the first live L3**
  (W3-6's run gives it for free), then decide, once, whether the budget or
  the step count moves. The two firewall windows are the obvious saving:
  the capability probe cannot join the bind's window (it must refuse
  *before* anything is reserved), but the bind re-probes capabilities inside
  its own window with the answer already in hand. Size: `½d` after W3-6.
  **Wave 6 re-examined this and did not move it**, deliberately: collapsing
  the two rotation executors did not measure anything, and moving an
  unmeasured product promise in either direction is guessing. The exact
  measurement that would settle it is written down in
  `docs/decisions/0004-one-rotation-executor.md` ("The budget: verdict").
- [ ] **W3-7. R2 and GH Pages are implemented and have never touched a real
  endpoint.** `publisher/deploy/freshness/backends/r2` (AWS SigV4) and
  `.../ghpages` (contents API) are on the live publish path, and every
  upload assertion in the tree is an `httptest.NewServer`
  (`r2_test.go:70`, `ghpages_test.go:47,94`). There is a third backend,
  `.../ipfs`, in the same state. Partially retired: Hetzner floating-IP
  create/assign **was** exercised against the real API at `6a7903c` (it
  succeeded at the API layer — that run is what produced W3-6). Size: `½d`
  of credentialed manual runs; the code is not the work.

---

## 6. Release, CI and packaging

- [x] **C0. A stale `libdaal_deploy.so` now fails the build instead of
  silently provisioning from an old manifest.** Twin of C3 below: because
  `tauri android build` only *packages* whatever `.so` is already in the
  gitignored `gen/android/.../jniLibs/`, editing
  `publisher/deploy/cloudinit/artifacts.go` and rebuilding the APK
  shipped an app that provisioned relays from the **previous** artefact
  manifest, with no warning. That has already cost one full debugging
  cycle. New gate **`tools/check-deploy-so-manifest.sh`** (wired into
  `tools/hooks/pre-push:93`): the manifest is Go source compiled into the
  binary, so every `Sha256`/`SigHex` literal in `artifacts.go` must
  appear verbatim in the `.so`'s `.rodata` — which `-ldflags "-s -w"`
  does not strip, and which needs no execution, so it works on an
  Android arm64 binary from a Linux host. Skips cleanly when no `.so`
  has been built. Verified both directions in-tree: passes on all three
  ABIs; flipping one pin makes all three fail with exit 1. (Note this is
  gated by C2 — but only for the *CI* half: pre-push **is** installed on
  this checkout via `core.hooksPath=tools/hooks`, so the gate runs on
  every push from here. It does not run in CI, and it does not run on a
  clone that never set `core.hooksPath`.)

- [~] **C2. There is no CI for Android, and no CI runs the static gates.**
  *Main half done (checked 2026-12-04): `.github/workflows/gate.yml` runs
  the pre-push gate (`tools/hooks/pre-push`, line 97) on every push to
  main, every pull request and once a night, including the Android
  service's JVM unit tests (landed in `f3f892e`). Still open: no CI
  builds the Android app, and the hook is not installed by itself on a
  fresh clone. That is wave 2 (lane 2D, C2 and C2-hooks) in
  `docs/backlog-finish.md`. The text below is the original entry; its
  "no `.github/` directory" line is no longer true.*
  *Substantially re-scoped this pass — the previous framing was wrong in
  both directions.*
  - The repo has **no `.github/` directory at all.** CI is **AppVeyor**
    (`appveyor.yml`, 524 lines) and it builds desktop bundles only:
    Windows nsis/msi, macOS app/dmg, Linux. `test_script` runs `./daal test`
    on the macOS image and explicitly skips the others.
  - `grep -c 'tools/check' appveyor.yml` → **0**. None of
    `check-hardcoded-strings`, `check-diagnostics-redaction`,
    `check-tokens`, `check-phase`, `check-plumbing`, `check-qr-send` runs in
    CI. They run **only** from `tools/hooks/pre-push` (lines 93-107).
  - **Correction, made at reconciliation.** This item previously concluded
    "`.git/hooks/` contains no non-sample hook, so on this checkout that
    file is not installed — every gate this project relies on is currently
    opt-in and manual." **That is false, and it was reached by looking in
    the wrong directory.** `git config --get core.hooksPath` returns
    `tools/hooks`, which is *why* `.git/hooks/` holds nothing but samples:
    git is looking elsewhere. The pre-push gate **does** run on every push
    from this checkout. In a document whose stated contract is "the tree
    wins", a conclusion drawn from the wrong path is the same error class
    this wave exists to remove, so it is corrected here rather than
    quietly edited.
  - What survives, and it is still the highest-leverage item here: **the
    gates do not run in CI** (`grep -c 'tools/check' appveyor.yml` → 0), so
    they protect only developers who ran the one-line install. And
    `core.hooksPath` is **per-clone local config, not tracked state** — a
    fresh clone, a CI checkout, and a second machine all start with the
    gates off and nothing says so. The remaining local-side item is
    therefore much smaller than the one previously written: a bootstrap
    check (e.g. `./daal` refusing, or warning once, when
    `core.hooksPath != tools/hooks`), not "install the gates".
  - `patch-android-mainactivity.sh` **is** wired, contrary to the old item:
    `client-shell/tauri/package.json:12` `android:patch` runs it (plus
    manifest, icons, signing) and both `android:dev` and `android:build`
    depend on it.
  - `build-deploy-android.sh` is **not** wired into anything (that is C3).
  Size: `1d` — an AppVeyor job that runs the six gates, plus installing the
  pre-push hook. The Android *build* job is separate and larger.
- [x] **C3. `libdaal_deploy.so` is not built by any build script.**
  *Done (checked 2026-12-11, wave 7 L0): `tools/release/build-apk.sh` builds `libdaal_deploy.so` and runs `tools/check-deploy-so-manifest.sh` on every build (backlog-finish row C3; first real Gradle build 2026-12-09). The text below is the original entry.*
  `tools/build-deploy-android.sh` builds it for arm64-v8a, armeabi-v7a and
  x86_64 (`:60-62`) and nothing invokes it — not `android:patch`, not
  `android:build`, not AppVeyor. It has been produced ad-hoc on-device.
  **This is the coupling that makes W3-6 undeliverable**: the publisher's
  Tier-2 code reaches the phone only through this `.so`.
  Size: `1h` to add it to `android:patch`; the value is that W3-6 stops
  being blocked on somebody remembering.
- [x] **C1. APK size, and a fourth ABI that cannot work.**
  *Done (checked 2026-12-11, wave 7 L0): one APK per processor, no x86, and the script refuses an APK holding another ABI's libraries (backlog-finish row C1). The text below is the original entry.*
  Installed universal APK is ~92 MB (4 ABIs × libdaalcore 39 MB +
  libcronet 24 MB + libdaal_deploy 13 MB + tauri 12 MB). Two concrete
  findings from the staged tree today (`gen/` is gitignored build state,
  so treat these as "what the next APK would ship", not as committed truth):
  - `jniLibs/x86/` contains **only** `libdaal_desktop_tauri_lib.so` — no
    `libdaalcore.so`, no `libdaal_deploy.so`. Neither build script targets
    `x86` at all (both do arm64-v8a / armeabi-v7a / x86_64). So the
    universal APK carries an x86 slice that can install and cannot run.
    Dropping `x86` from the Tauri ABI list is free size and removes a
    crash-on-launch device class.
  - ~~`libcronet.so` is present **only** under `arm64-v8a`.~~ *2026-11-18
    (TW-3):* `build-engine-android.sh` now builds it for all three ABIs it
    builds an engine for, stripped (arm64 12.8 MB, was 24 MB unstripped;
    armeabi-v7a 8.3 MB; x86_64 13.4 MB), and the gate fails a set where
    some ABIs have it and others do not.
  Size: `½d` for the per-ABI split and the x86 drop.

---

## 7. Desktop data plane

> Platform truth for this whole section — per-platform evidence, build
> flags read off real artefacts, and honest sizing for D1/D2 — is in
> **`docs/platform-reality.md`** (OWNER PLATFORM lane, 2026-08-18).

- [x] **D0. The desktop could say "Connected" with traffic in the clear.**
  Not previously on this list, and it outranked everything that was.
  `engine.Stub.Start()` returns `nil` and publishes
  `Event{state:"Connected"}` without opening a socket
  (`core/engine/engine.go:48`); `SetRoute` then called `pm.Connected()`
  and advanced the posture to `ImportedActive`, which
  `client-ui/src/backends/tauri.ts:122` maps to `'connected'` and
  `ConnectionPage` renders as **"Connected · Routing"**, eagle live,
  throughput polling. Confirmed on the artefact the desktop actually
  dlopens: `go version -m .../src-tauri/resources/libdaalcore.so` →
  `-tags=cshared`, and `strings | grep -c sagernet/sing-box` → 0.
  **Fixed by refusing, not by flipping the driver (that is still D1):**
  `engine.HasRealDataPlane` twinned per build tag (+ twin tests in
  `driver_selection_{stub,singbox}_test.go`), `core/abi/dataplane.go`
  with `ErrNoDataPlane`, `SetRoute` failing closed *before* it touches
  any state (`TestSetRoute_FailsClosedWithoutDataPlane`), `data_plane`
  in the diagnostics blob so a GUI can warn before the user presses
  anything, and a ConnectionPage alert + Connect refusal in en/fa.

- [ ] **D1. The desktop has no real data plane.** `core/abi/abi.go`'s
  `Init` builds the `Core` with `driver: newEngineDriver()` (`:234`), and
  the desktop build carries no `singbox` tag, so it links `engine.NewStub()`.
  Everything above it — routes, trust, freshness, rotation, the whole
  publisher — works on desktop. Nothing tunnels.
  **Size: `wave`. Do not attempt this as a task.** The flip itself is a
  build tag; what makes it a wave is everything the tag exposes: a real
  in-process sing-box driver on three OSes, TUN acquisition per OS
  (Linux via `tun_helper::unix`, Windows blocked on D2, macOS unstarted),
  retiring `daal-desktop-core/src/singbox.rs` sidecar + the Clash REST
  path, and a per-OS `libcronet` for the naive tier (D3). It also has no
  hardware to prove it on beyond one Linux desktop. Sizing it as a wave is
  the finding; the previous entry read like a plumbing change.
- [ ] **D2. Windows TUN-fd handoff is a stub.**
  `daal-desktop-core/src/tun_helper.rs` — the `win` module's `ping` returns
  `"Windows TUN-helper IPC not implemented in 1.5B scaffold"`; needs the
  named-pipe `windows-sys` implementation. Size: `2-3d`. Blocks the Windows
  third of D1.
  **Under-scoped as written (2026-08-18).** Two things the entry hides:
  (a) the `win` module has *only* `ping` — no `open_fd` equivalent, so
  there is nothing for a caller to call even once the pipe works; and
  (b) **the server side does not exist at all** — `daal-win-service`,
  named in the module doc, appears exactly twice in the repo (that
  comment and an ASCII diagram in `specs/desktop-architecture-v1.md:18`).
  There is also no such thing as a TUN *file descriptor* on Windows:
  Wintun returns a `HANDLE` with a ring-buffer session API while
  `engine_set_tun_fd` takes a `c_int`, so the handoff is an **ABI
  decision**, not a port of the Linux transport. `2-3d` buys the pipe
  client; the privileged service, its installer/service registration and
  its code signing are the actual job.

- [ ] **D4. Nothing stages `daal-tun-helper` into `/usr/libexec/daal/`,
  and the failure is silent.** `client-shell/tauri/packaging/linux/deb/postinst`
  chowns/chmods `4755` on that path, guarded by `if [ -e "$HELPER" ]`, so
  on every build to date it exits 0 having done nothing.
  `tauri.conf.json` bundles only `resources/*`; `daal-tun-helper` is a
  workspace member no packaging step copies. Same shape as the
  `tools/patch-android-*` scripts before Wave 4: a documented step
  nothing enforces. Blocks the Linux third of D1 — and must NOT be fixed
  ahead of it, or the installer ships a setuid binary nothing uses.
  Size: `1d`.
- [ ] **D3. Naive/Cronet on desktop needs a per-OS
  `libcronet.{so,dylib,dll}` sidecar.** No desktop copy exists in the tree
  (the only `libcronet.so` outside Android build output is the relay's own,
  under `dist-release/`). Size: `2-3d`, mostly build plumbing. Part of D1.
  *2026-11-18 (truth wave, FAM-5):* the loader half is fixed — off Android
  the engine now lets cronet-go search beside its own binary, and on
  linux/amd64 the library is the one inside the `cronet-go/lib` Go module
  (that is how the rig runs naive). Packaging a per-OS sidecar is still
  this item.

- [ ] **D5. A desktop publisher living in the tray misses the notes
  pass.** Since desktop packaging M1 (`specs/desktop-packaging-v1.md`
  M1.7) Close hides the window and Daal can run for days with no page in
  front. The publisher notes pass
  (`client-ui/src/publisher/addons/wizardAddons.ts`) still runs only
  while the page is in front, so a tray-living desktop publisher gets it
  only when the window is opened. Known gap, no change in v1; the fix is
  a shell-side tick like the 60 s scheduler thread, if the owner wants it.

---

## 7b. iOS — the roadmap was carrying an assumption (new 2026-08-18)

Evidence in `docs/platform-reality.md` §2.

- [x] **I1. `client-ios/` does not exist in this repository.** `ls
  *Done (checked 2026-12-11, wave 7 L0): the specs no longer credit an iOS project (backlog-finish row I1, papers 2026-12-05); the orphan Swift file is deleted (I3). The text below is the original entry.*
  client-ios` fails. `specs/ios-build-v1.md:5` ("**Implementation:**
  `client-ios/`"), `specs/wireguard-subengine-v1.md:5,80`,
  `development-phases/18-phase-2e-ios.md` and
  `docs/handovers/frp-6-handover.md:90` — whose stated verification step
  is a `rg` over that directory — all describe a `DaalApp` SwiftUI target
  and a `DaalTunnel` `NEPacketTunnelProvider` extension that are not
  here. Either restore the Xcode project or amend the specs; today the
  roadmap credits iOS with an implementation it does not have.
  Size: `1d` to amend the docs; restoring the project is a wave.

- [ ] **I2. There is no iOS data plane, and the current build cannot
  grow one.** What CI produces (`appveyor.yml:400-470`) is an ordinary
  Tauri iOS app: `tauri ios init` scaffolding into gitignored
  `gen/apple`, a genuinely singbox-tagged `libdaalcore.dylib` from
  `tools/build-engine-ios.sh`, signing stripped by
  `tools/patch-ios-signing.sh`, `xcodebuild -exportArchive` *expected to
  fail*, and the `.app` hand-zipped into `Daal_<version>_unsigned.ipa`.
  No Network Extension target → no packet-tunnel fd → no traffic capture
  is even possible. iOS does at least fail honestly and always has:
  `singBox.Start` refuses with "TUN fd not set"
  (`core/engine/engine_singbox.go:109`). A tunnelling client needs an
  extension target **and** a paid Apple Developer account — the
  `packet-tunnel-provider` entitlement is not granted to free personal
  teams. Size: `wave`, with a procurement dependency.

- [x] **I3. One orphaned Swift file.**
  *Done 2026-12-11 (wave 7 L0, I1-SWIFT): the file is deleted, and the plugin README says there is no iOS half; git history keeps it. The text below is the original entry.*
  `client-shell/tauri/plugins/daal-platform/ios/PacketTunnelProvider.swift`
  — the plugin README labels it "preserved from client-ios; not yet
  wired", and no Xcode target references it. Wire it or delete it.
  Size: `1h` to delete, otherwise part of I2.

---

## 8. Rust shell / recipient plumbing

- [ ] **RS2. Pre-Tier-2 box packs ship an empty `reality_public_key`.**
  `daal-wizard/src/recipient_book.rs:153-156, 195, 435-438, 682-685` —
  the rewrite fails closed when the field is empty. Resolved for freshly
  provisioned boxes; what is open is **verifying the guard messaging says
  something an operator can act on**, since the only remedy is
  "provision a new relay". Size: `1h`.
- [ ] **RS3. iOS share of `.sbpx` is a placeholder.**
  `client-ui/src/publisher/wizardCommands.ts:542` ("iOS is a TODO");
  Android and desktop return a staged file path. Size: `1d`, and it is
  moot until there is an iOS build to run it in.

---

## 9. Partial / carried

- [x] **A6. Unify the two connect surfaces.**
  *Done (checked 2026-12-04): there is one connect model,
  `client-ui/src/lib/autoConnect.ts`, read by the Connection, Status and
  Network pages; the engine's `engine_connect_auto` does the work
  (`ba20aa1`). The text below is the original entry.* The active route now
  reflects across both — `NetworkPage.tsx:69` shares the same 2 s
  `connectionSummary` poll (`:96`), so the two surfaces no longer disagree
  about what is connected. The second half is open: two connect surfaces
  still exist and have not been collapsed to one model. Size: `2-3d`, and
  it is a design decision before it is code.

---

## 10. Phase-45 exit gate — needs hardware, not code

Both re-read today. The code is present and reads correctly; neither can be
closed from this machine, because closing them means watching a phone.

- [~] **P1. VPN consent dialog + foreground notification on first Connect.**
  *Partly seen on a phone (checked 2026-12-04): a connect through the VPN
  service was seen on the Samsung (§14, §15). The notification and the
  first-install consent dialog are not recorded anywhere in this file
  (§15 only lists "no reconnect in the notification" as a step to check,
  not as something seen). Both are walked in queue step 17 of
  `docs/backlog-finish.md`.*
  Implemented: `DaalPlatformPlugin.kt:48` `VpnService.prepare(activity)`,
  `:129` `startForegroundService`; `DaalVpnService.kt:412-419` creates the
  channel, `:400,405` `startForeground`. **On-device re-verify only.**
- [x] **P2. Clean disconnect tears down VPN network + notification.**
  *Done on a phone for the VPN network (checked 2026-12-04): §14,
  "Disconnect: one teardown, every return code 0", on the Samsung. That
  record says nothing about the notification going away; it is walked in
  queue step 17 of `docs/backlog-finish.md`.*
  Implemented: `DaalVpnService.kt:215-229` — `stopSchedulerPump`, then
  `setTunnelRefresh(false)` *before* `clearRoute`/`clearTunFd` (deliberate
  ordering, commented), then `stopForeground(STOP_FOREGROUND_REMOVE)`.
  **On-device re-verify only.**

*(The third housekeeping bullet — drop `libsing_box.so`, tag bump — is
closed; see §0.)*

---

## 11. What this pass changed in the code

All verified building and passing (`go build ./... && go vet ./... &&
go test ./...`, `-race` on the touched packages,
`check-diagnostics-redaction`, `check-phase`). **Nothing here was verified
against hardware.**

1. **`bundle/go/bundle/sbp.go` — added `VerifyBundleAt(b, now)`**, the Go
   twin of bundle-rs's `verify_bundle_at` (`bundle-rs/src/sbp.rs:135`).
   `verifyBundleCore` and `validateRoute` now take an explicit `now`;
   `VerifyBundle` and `VerifyBundleFor` pass `time.Now().UTC()`, so **no
   production path changed**. Three wall-clock reads became one injected
   parameter; nothing is skipped or widened.
2. **`bundle/go/bundle/sbp_subkey_e2e_test.go` — the time-bomb fixture is
   now pinned.** `TestSubkeySignedSampleArtefact` verified a fixture with a
   fixed 90-day window against the wall clock, so it went red on
   2026-08-01 on every machine, forever, un-fixable here because
   regenerating needs `samples/keys-A/publisher.priv` which is deliberately
   not in this repo. A previous pass softened it to a loud skip — which
   stopped the noise and also stopped the test. It now verifies at
   `subkeySamplePinnedNow` = the generator's own `pinnedNowUnix`
   (`cmd/bundle-subkey-sample/main.go:44`, 2026-05-03T00:00:00Z), plus two
   new guards so the seam cannot rot:
   `TestSubkeySignedSamplePinMatchesCert` reads the window out of the
   artefact and asserts the pin falls inside it (catches a regenerated
   sample), and `TestSubkeySignedSampleRejectedOutsideWindow` verifies the
   same artefact one second after its cert lapses and requires
   `ErrSubkeyCertOutOfWindow` (proves the seam did not disable the check).
   All three pass; `go build ./... && go test ./...` green for `bundle/go`.
3. **`client-ui/src/components/AddSheet.tsx` — stopped showing an invented
   fingerprint phrase.** *(New defect, found this pass.)* `:444` rendered
   `preview.fingerprintEN` in the pre-import preview panel. That value comes
   from `previewBundle` → `preview_bundle`, which renders with the
   four-word placeholder list. The panel was therefore teaching the user a
   publisher fingerprint phrase that Daal made up — and it is the phrase
   they are about to compare against the publisher's. It now renders
   `preview.fingerprintHex`, which is computed by
   `bundle_rs::publisher_fingerprint` over the real publisher key and is
   identical on both sides. No new user-visible strings, so no i18n change;
   `check-hardcoded-strings` and `check-plumbing` pass. The trust decision
   itself was already made on the engine's word grid and is untouched — the
   remaining fallback hazard is tracked as H1.
4. **`core/abi/scheduler.go` — corrected the comment that generated B3.**
   `LastBootstrapRefresh` carried "We do not yet persist a top-level last
   bootstrap refresh", written before `RefreshBootstrap`'s `PutSecret`
   landed. The comment now describes the actual round-trip and says why the
   write is success-gated.
5. **`core/routestore` — the connect outcome is now durable.** *(Telemetry
   lane; full reasoning in `docs/telemetry-audit.md`.)* The five route history
   columns (`last_success_bucket`, `last_failure_bucket`,
   `last_failure_category`, `consecutive_failures`, `cooldown_until`) have
   existed since the first schema and had **no writer** — `UpsertRoute`
   hard-codes them to NULL/0 and nothing ever updated them — while
   `abi.SetRoute` classified an outcome on every single attempt and dropped it
   at process exit. That is why `proven` was false and `health_pct` null on
   every route in every install. New `RecordSuccess` / `RecordFailure`, wired
   at the two points in `SetRoute` where the engine already knew the answer,
   with the durable cooldown read back from the FSM rather than re-derived so
   the column and the in-memory state cannot disagree. Privacy shape: hour
   buckets (never instants), closed-vocabulary category (never an error
   string, which carries hostnames and ports), one row per route overwritten
   in place (**no per-attempt log**), counter saturating at 99.
6. **`core/internal/selection` + `core/abi` — `NetworkSignals` has a producer
   for the first time.** `SignalForCategory` / `SignalsFromCategories` pin the
   diagnostics taxonomy against the frozen 9-value selector vocabulary and
   deliberately refuse to map the 4 probe-derived signals;
   `abi.activeNetworkSignals` derives the live set from routes whose durable
   failure sits in the current or previous hour bucket (a deliberately short
   window — a day-old `sni_rst` describes yesterday's café) and passes it to
   the one production `Decide` call. `network_signals` in the diagnostics
   export was `[]` on every device before this.
7. **`core/scheduler` + `core/abi` — `netmem.Sweep` is scheduled.** New
   `KindNetmemSweep` (24 h) with executor binding
   `refreshExecutor.SweepNetworkMemory`, stamped unconditionally so a failed
   sweep cannot turn into a per-tick re-decrypt of every stored blob. Specs
   updated (`scheduler-v1.md`, `network-memory-v1.md`). This is a privacy
   control before it is housekeeping: each blob is a hashed network the device
   has joined, and the *set* of them is a coarse travel record. The TTL was
   the bound on that record and nothing enforced it.
8. **`core/routestore` — two unbounded append-only tables are now bounded.**
   `refresh_audit` (one row per refresh attempt) and `diagnostics_explain`
   (one row per hour, written from a surface the Android UI polls at 2 Hz) had
   no cap, no prune, **and no production reader** — `refresh_audit` is never
   `SELECT`ed anywhere in the tree and `LatestDiagnosticsExplain` has zero
   callers. What accumulated was pure liability: an hour-resolution record of
   when this device was switched on and reaching the network, for the life of
   the install. Both are now bounded by `LocalHistoryWindow` = 72 h, enforced
   **on the write path** — a retention bound that depends on a tick pump is
   only as reliable as the pump, and this tree has just finished paying for a
   30-day TTL whose sweep had no caller.

### Reconciliation addendum — two more code fixes

Found while making the four documents agree, both the same class as
everything else in this wave (a number that is not measured, and a type that
promises it is):

9. **`core/abi/abi.go` `StatsRedacted` — the diagnostics blob still said
   `bytes_in: 0`.** The throughput fix (item 3 of the capability sweep,
   `docs/capability-matrix.md` §5) gated `ThroughputSnapshot` on
   `engine.HasByteAccounting` and stopped one function short.
   `engine_stats_redacted` reads the *same* `driver.Stats()` and marshalled it
   straight out, so the JSON a user exports and hands to a helper carried a
   flat zero. That is worse than the Connection page's readout, because a
   helper reads `0` as a conclusion. Now `null` behind the same gate.
   Reachability note: this one matters specifically **on Android**. On desktop
   `driver.Stats()` errors out (nothing is ever connected, by design, since
   D0), but Android's tunnel is genuinely up and its counters are the
   reserved-and-never-written `platformInterface.bytesIn/bytesOut`.
10. **`core/abi/byte_accounting_test.go` (new) and
    `client-ui/src/lib/bridge.ts`.** The throughput fix shipped with **no
    test** — in a wave whose thesis is that unwitnessed code rots, that is the
    same hole one layer up. The new test asserts both surfaces against
    `engine.HasByteAccounting` rather than a literal, so it follows the
    constant when CM-1 lands instead of going red; it was verified to fail on
    the pre-fix code. Separately, `bridge.throughputSnapshot()` still typed
    `up_bps: number` over a value Go now sends as `null`, and its doc still
    described counters that had been deleted. Both corrected. (That wrapper
    has no caller — `backends/tauri.ts` invokes the command directly — which
    is now stated in place; it is one of the CM-4 rows.) *2026-12-11
    (wave 7 L5r): the dead wrapper is deleted (BRIDGE-TP).*

---

## 12. Tally for this pass

*2026-12-04: this tally counts the 2026-08-18 pass only, and its "top of
the list" order below is history. The whole file, after the boxes were
brought up to date on 2026-12-04, counts 119 open top-level boxes, 3 open
nested boxes, 12 part-done top-level boxes plus 1 nested, and 194 done,
by the same `grep -c` lines below. Many open boxes in sections 13 to 24
were not re-checked and some are surely done; the current list is
`docs/backlog-finish.md`, not this count.*

Started: 29 open items.

- **Closed as already-done (evidence in tree, no work needed):** 3 —
  B3 (timestamp persisted; only the comment was stale), the `libsing_box.so`
  / tag-bump housekeeping bullet (and with it `[~] C4`), and half of the
  Trust/labels item (`burnpressureVerdict` is real).
- **Closed by fixing:** 1 — the known-red `TestSubkeySignedSampleArtefact`,
  which was already a skip rather than a red, and is now green *and*
  asserting, with two new guards.
- **Fixed outside the backlog:** 1 new defect found and fixed
  (`AddSheet` fabricated fingerprint phrase), plus one stale comment.
- **Re-scoped:** 7 — D1 (plumbing → `wave`), C2 (wrong in both directions:
  the Android patch script *is* wired, and there is no CI for gates at all),
  W3-6 (code and pin landed; what remains is fresh provisioning + a live
  run), W3-5 (fifteen unreachable wrappers → fourteen; `qrRender` is wired),
  W3-12 (function renamed, and the "one-liner" is a `1d` interface change in
  the teardown path), Trust/labels (halved), Phase-45 P1/P2 (code present;
  hardware re-verify only).
- **Deleted:** 2 struck-through entries that were already resolved — the
  freshness `next_due` escalation/jitter note and the "live subscription
  hosting stubbed to filesystem" note, both fully superseded by W3-7/W3-9
  and both training readers to skim.
- **Added:** 2 open items — H1 (trust word-grid falls back to placeholder
  words) and the x86 dead-ABI finding folded into C1.

**Then open: 27.** That number was written before the other three lanes
finished, and it is no longer the count — see the reconciled tally below.

### Reconciled count (2026-08-18, all four lanes landed)

Reproduce it, do not trust it:

```
grep -c '^- \[ \]'   docs/backlog-post-45.md   # 39  top-level open
grep -c '^  - \[ \]' docs/backlog-post-45.md   # 4   B2-a…d, nested under B2
grep -c '^- \[~\]'   docs/backlog-post-45.md   # 2   B2, A6 — part-closed
grep -c '^- \[x\]'   docs/backlog-post-45.md   # 2   D0, C0 — opened AND closed this wave
```

**39 open top-level items, plus 2 part-closed, plus B2's 4 sub-items.**
Started at 29. The rise is honest and is the product of the wave: the pass was
commissioned to find capabilities and numbers that were not what the tree
claimed, and it found more than it closed. Where the 27 became 39:

| Change | Δ | Items |
|---|---|---|
| Closed as already-done (evidence in tree) | −3 | B3, the `libsing_box.so`/tag-bump housekeeping bullet (taking `[~] C4` with it), half of Trust/labels |
| Closed by fixing | −1 | known-red `TestSubkeySignedSampleArtefact` |
| Deleted as superseded | −2 | freshness `next_due` escalation/jitter; "live subscription hosting stubbed to filesystem" |
| Added — backlog lane | +2 | H1, and the x86 dead-ABI finding folded into C1 |
| Added — capability sweep | +3 | CM-1, CM-3, CM-4 |
| Added — telemetry audit | +3 | B4, B5, B6 (B2's own remainder became B2-a…d, not new items) |
| Added — platform lane | +4 | D4, I1, I2, I3 |
| Added — repair pass (review findings verified against the tree) | +3 | CM-5 (`network_signals` reaches no UI), CM-6 (MASQUE override never read), CM-7 (experimental-families gate never called) |
| Opened **and closed** in-wave | ±0 | `[x] D0` (the desktop "Connected" lie), `[x] C0` (the stale-`.so` gate) |

**Re-scoped, not counted above (7):** D1 (plumbing → `wave`), C2 (wrong in
both directions: the Android patch script *is* wired, and there is no CI for
gates at all), W3-6 (code and pin landed; what remains is fresh provisioning
plus a live run), W3-5 (fifteen unreachable wrappers → fourteen; `qrRender` is
wired), W3-12 (function renamed, and the "one-liner" is a `1d` interface
change in the teardown path), Trust/labels (halved), P1/P2 (code present;
hardware re-verify only). D2 was re-scoped by the platform lane in place.

**Fixed outside the backlog (4):** `AddSheet`'s fabricated fingerprint phrase;
one stale comment in `core/abi/scheduler.go`; `StatsRedacted`'s `bytes_in: 0`
and `bridge.ts`'s non-nullable `up_bps` (§11 addendum).

**One item was drafted and deleted unwritten.** CM-2 — "the desktop offers
Connect as if it would work", `data_plane` emitted by Go and read by nothing
above it — was being typed when the platform lane landed it in this same
worktree. `ConnectionPage.tsx:183` reads `conn.dataPlane === 'none'` and
refuses the gesture with `conn.no_data_plane.*` in en+fa. It is `[x] D0`.
CM-4 supersedes the "teaching check-plumbing the second hop" note inside W3-5
and carries the measured count (**20** wrappers the gate cannot see).

**Top of the list, if you want the order defended:** B2 before B1, because
selection without signals is the failure this whole pass exists to prevent;
C2 next, because the gates do not run in CI and the defect found in §7 is
exactly the class a gate catches (note the *local* half of C2 was corrected
at repair — `core.hooksPath=tools/hooks` is set here, so the gates are not
"opt-in and manual" on this checkout); then W3-9, because the backends
already work and it closes the last courier step.

### Repair-pass addendum (2026-08-18)

An independent review of this wave was run against the tree and its findings
verified rather than accepted. Outcome: **13 of 16 confirmed, 1 corrected in
the reviewer's favour and against the wave's docs, 2 partly false.** What
changed as a result is listed in `docs/capability-matrix.md` §5 and
`docs/platform-reality.md` §4c; the backlog effects are the three CM items
above plus the C2 correction. Two reviewer findings did **not** survive
verification and are recorded so they are not re-filed:

- *"The trust prompt says six-word, the renderer emits four."* Half true.
  `trust.body` in the catalogue the app actually loads
  (`client-ui/src/i18n/{en,fa}.json`) already said **four**-word in both
  languages; only `onboarding.p4.body` was genuinely wrong on a shipped
  screen, and the stale "six" survived in `client-shared/i18n/{en,fa}.json`,
  which `lib/i18n.ts` does not import. Fixed in all copies anyway, so the
  two catalogues stop giving different answers.
- *"A developer who checks out this branch gets a startup panic from the
  stale `libdaalcore.so`."* The consequence is right and worse than the docs
  said (see below), but the premise is not: `libdaalcore.*` is **gitignored**
  (`.gitignore:81`, and `resources/README.md` explains the 2026-08-17
  untracking). A fresh clone has no artefact and `./daal build` is the
  documented first step. The hazard is a **stale local artefact**, which is
  precisely the case nothing could see — now gated by
  `tools/check-engine-so-manifest.sh`.

---

## 13. The truth wave (2026-11-18) — closed, and opened

Source of truth: `test-rigs/worldbox/FINDINGS.md` (ids below are its ids).
Gate at close: `bash tools/hooks/pre-push` green; `./daal e2e full` green
twice (5095 checks, 18 worlds; the only reds are the open findings CEN-4,
F-002 and — on the pinned box — LC-1). **Everything below is in the working
tree only: nothing has been released, re-minted, rebuilt for Android or
tried on a phone.** TW-1…TW-4 are what turns it into something a user has.

**Release-ready wave, closed 2026-11-19.** Ten review findings repaired
on top of the above (BOOT-1 and REV-1…REV-9 in FINDINGS; each is noted on
the item it belongs to below). **The ordered steps the owner performs —
release, pin-bump commit, native libraries + APK + signature, a fresh
relay, the phone checklist — are `docs/release-runbook.md`.**

**Pin moved 2026-11-19 — TW-1 is done.** GitHub releases `relay-v1.5.1`
and `relay-v1.5.1-mirror` are published, byte-identical to the candidate
the rig proved, and `publisher/deploy/cloudinit/artifacts.go` pins them
(both family constants `true`; `known-findings.json` holds CEN-4 only).
`./daal e2e full` on this tree: `PASS — 5388 checks`, 18 worlds, the
pinned worlds `release`, `release.lifecycle`, `release.all-families`
green. **Nothing has run on a phone or on a rented relay yet** (runbook
Part 2 onwards; TW-3, TW-4 below).

Gate at close, the tree as it stood BEFORE the pin moved:

- `bash tools/hooks/pre-push`: every step green except `daal e2e quick`,
  which fails on ONE check — world `release` (pinned box) `STOPPED at
  provision/verb.provision` — 1482 checks, 15 of 16 worlds green. That
  red is REL-1/BOOT-1: this tree cannot build a relay from the pinned
  release, and stays red until the pin-bump commit. Not excused, on
  purpose.
- `./daal e2e full` twice, identical: `RESULT: FAIL — 2 unexpected red
  check(s), 0 known finding(s) that did not reproduce, of 4386 checks` —
  the two are `release.lifecycle` and `release.all-families` stopping at
  the same check; the 16 tree worlds are green; KNOWN is CEN-4 ×14 only.
- **The same tree with the pin bump applied** (a scratch copy: the
  candidate re-staged today, `tools/release/pin-bump.py`, the golden
  re-pinned to `141280b3…`; nothing uploaded): `./daal e2e full` twice,
  `RESULT: PASS — 5388 checks; nothing unexpected (1 known finding(s)
  reproduced…)` — 18 worlds, `release.all-families` green on all seven
  families, `release.lifecycle` green through recipients / revoke / L1 /
  L3 / L2 / mgmtauth / freshness; KNOWN is CEN-4 only. `publisher/deploy`
  and `cmd/daal-relay-mgmt` unit tests green there too.
- Android: `build-engine-android.sh`, `build-deploy-android.sh`, both
  `.so` gates, `npm run android:build` with `keystore.properties`
  pointing at `release-keys/android-device-signing.jks` (2026-12-04: that path no longer exists; the key store is kept outside the project folder): exit 0, signer
  digest `6026ec39…` (the phone's). That APK was deleted again — it was
  built before the pin bump and must not be installed. Nothing was put on
  a device.

### Closed in the tree

- [x] **A route that carries nothing is no longer "Connected"** (CEN-1,
  CEN-2, CEN-3, CEN-5, CEN-6, O-2). Connected means one real round trip
  through the route; a failed connect is an error with words (en+fa), a
  slow one says slow, a lost one says it is retrying; failures are
  classified by where they happened; disconnect no longer hangs 5 s on a
  dead relay. Spec: `engine-abi-v1.md`, `failure-taxonomy-v1.md` rev 2.
- [x] **A pack's server addresses and keys are signed** (F-004, F-006,
  LC-4). Every RelayPack route carries a signed endpoint; an outbound that
  disagrees is refused at import and again at connect; a plain bundle
  cannot replace a committed route; an old public pack cannot roll a route
  back. Spec: `relaypack-v1.md`, `sbp-v1.md`. **Format change: every pack
  signed before this is refused** (nothing is fielded; all fixtures were
  migrated).
- [x] **The freshness channel heals instead of breaking** (LC-2, LC-3). The
  signed pack is merged into the phone's own credentials; L2 and L3 need no
  new file on a polling phone; naive survives an address move on relays
  provisioned from this tree.
- [x] **Routes the minter dropped are not routes** (F-003): not stored, not
  listed, not selectable; the import verdict names them.
- [x] **Families** — FAM-1 (names resolve on naive/tor), FAM-2 (the wizard
  has the opt-in switches — unlocked by TW-1, 2026-11-19), FAM-3 (`--families` refuses
  a typo and says what it drops), FAM-4 + **W5-1** (a relay binds and opens
  only what it serves), FAM-5 (Cronet loads off Android).
- [x] **Relay daemon** — LC-1 (mutating mgmt tokens are single-use), INT-2
  (naive ALPN race), INT-O1 (one in-process reload per verb, no restart).
  All three are in relay-v1.5.1 (TW-1, done 2026-11-19); INT-O1's
  `ExecReload` unit is cloud-init, so it needs a fresh provision.
- [x] **INT-1** — the Cronet use-after-free that killed the engine process:
  `cronet-go` bumped. Linux proven (0 deaths in 1040 sessions, was 3 in
  520); Android is TW-3.
- [x] **F-001** — the artefact verifier works across mounts and says why a
  mirror failed.

### Opened — do these, roughly in this order

- [x] **TW-1. Re-release `daal-relay-mgmt` and re-pin it** (F-002; release
  key). **Done 2026-11-19, relay-v1.5.1**: published as GitHub releases
  `relay-v1.5.1` and `relay-v1.5.1-mirror` (sing-box 1.13.12
  `989e8486…`, health `407581d6…`, mgmt `4f13e453…`), byte-identical to
  the proven candidate; pins moved, both constants `true`, the four
  known-findings entries deleted, F-002 / F-005 / REL-1 marked fixed in
  FINDINGS; `./daal e2e full` → `PASS — 5388 checks`, 18 worlds, the
  three pinned worlds green. **Not yet done:** any relay provisioned from
  it on a real provider, any phone (TW-3, TW-4, TW-16 b). The rest of
  this item is the plan as it was written. One release carries: shadowsocks/anytls/tuic on the box (F-002),
  the family set (FAM-4/W5-1), single-use tokens (LC-1), the naive ALPN key
  (INT-2), the single reload (INT-O1). In the SAME commit as the pin bump:
  set `PinnedMgmtServesOptInFamilies` (`publisher/deploy/cloudinit/
  artifacts.go`) and `RELEASED_RELAY_SERVES_EXTRA_FAMILIES`
  (`client-ui/src/publisher/extraFamilies.ts`) to `true` — a test fails on
  either half alone — and delete the `F-002`, `LC-1`, `INT-2` and `F-005` entries
  from `test-rigs/worldbox/known-findings.json` (the run fails with "did
  not reproduce" until they go). Acceptance: `./daal e2e full`, world
  `release.all-families` all green. Then every relay must be provisioned
  FRESH (cloud-init has no upgrade path). Size: `½d` of release work.
  **Prepared, not published (2026-11-18), and now MANDATORY before
  anything ships:** the release also carries token format v2 (TW-12), the
  certificate re-issue (TW-11) and `GET /identity`; with v2 this tree's
  publisher cannot authenticate to the pinned daemon at all (finding
  REL-1 — every pinned rig world stops at `mint` with an UNEXCUSED red
  check, so `./daal e2e` and the pre-push hook fail until the pin-bump
  commit; on purpose). The tag
  is **relay-v1.5.1** (new bytes never go under a pinned URL):
  `bash tools/release/relay-v1.5.1.sh` stages the candidate, and
  `tools/release/README.md` ("The pin bump") is the full list of what the
  one commit changes — the two constants, the known-findings entries
  **F-002, LC-1, INT-2, F-005**, every `relay-v1.5.0` path, the cloud-init
  golden — and the order (prove with the rig, upload, push);
  `tools/release/pin-bump.py` does the mechanical part. Proven on a
  scratch copy with the candidate as the pinned box: `release.all-families`
  all green, 7 families. Re-run the script if `cmd/daal-relay-mgmt`
  changes again before the release (the pins are a hash of it).
  **Since 2026-11-19 the release also carries `daal-relay-health`'s half of
  the authenticated bootstrap (TW-15 / BOOT-1): the staged
  `dist-release/relay-v1.5.1/` candidate predates it and must be re-staged
  (`bash tools/release/relay-v1.5.1.sh`) before the pin bump** — a relay
  built with the older health binary fails at provisioning, and until the
  bump every pinned rig world stops at `provision` rather than `mint`.
  **Re-staged 2026-11-19 after the last repair** (go1.26.8; health
  `407581d6…`, mgmt `4f13e453…`, sing-box `989e8486…`) and proven on a
  pin-bumped scratch copy: `./daal e2e full` ×2 `PASS — 5388 checks`.
  The release now also carries: tokens bound to the relay (TW-12), the
  query-string refusal (TW-12), and a re-issued certificate that names
  no address it did not already name (TW-11). **Do it by
  `docs/release-runbook.md` steps 1–10.**
- [x] **TW-15. The pin every relay reply is believed on is authenticated**
  (BOOT-1, high; found in review). The management-TLS fingerprint was
  learned from a plain-HTTP health reply, so a machine on the path at
  provisioning could have its own keys signed into a pack — then, through
  the automatic re-sign, at any later time. Closed in the tree: the health
  token (cloud-init user-data, provider HTTPS) is never sent; the URL
  carries a value derived from it and the fingerprint comes back with a
  MAC under it, checked inside the poller for all three providers; no
  fallback (spec `daal-relay-mgmt-v1.md` §2.1). And the wizard refuses,
  instead of re-signing, when a relay that was not rebuilt states a
  different REALITY key or TLS pin (`E_RELAY_KEYS_CHANGED`, en+fa).
  **Released with TW-1** (relay-v1.5.1, 2026-11-19). **Left:** (a) Hetzner still reads the record's
  REALITY key / TLS pin over SSH without checking the host key —
  outranked by `/identity` on a current relay, but give the box's SSH
  host key the same treatment or stop reading them; (b) the rebuild path
  sends Hetzner's root password down that same unchecked SSH session;
  (c) no rig world has an attacker between publisher and relay; (d) the
  refusal is shown in plain words on the recipients screen only — the
  Sign step, the disguise change and the address swap show the coded
  English line. Size: (a)+(b) `½d`, (c) `½d`.
  *Checked 2026-12-04: (d) is done for the disguise change and the
  address swap, which now go through the publisher page's `runMgmt`
  wrapper and its plain words (`PublisherRecipientsPage.tsx:507`,
  `failureText.ts:47`). The setup wizard's Sign step is left (TW-15d,
  wave 5). (a) and (b) are TW-15ab in wave 3 (remove the SSH read, pin
  the host key on rebuild).*
- [x] **TW-2. The app signs a relay before it has what a signed endpoint
  needs** (F-005, high). **Closed in the tree, both halves.** (1) The
  relay states its public identity over the management plane — a tenth,
  read-only route `GET /identity` (`cmd/daal-relay-mgmt/identity.go`,
  `specs/daal-relay-mgmt-v1.md` §4.9) — and the wizard asks before every
  signature on every provider (`daal-deploy relay-identity` →
  `bind-and-sign --relay-identity`; `relay_identity.rs`). The
  provider-specific SSH read is now a fallback. (2) The wizard stores
  what the pack commits to and signs again + republishes the refresh
  note when a later relay reply disagrees: the first recipient on a
  relay that serves shadowsocks, the in-place disguise change
  (`rotate_tls` used to leave both to the operator), a rebuild. The rig
  mints in the app's order (`mint verb.*before-first-recipient`,
  `resign.after-first-recipient`). **Released with TW-1** (2026-11-19):
  the released `daal-relay-mgmt` serves `/identity` since relay-v1.5.1;
  the fallback (keys from the record, or from the reply to adding the
  shared `r0`) is left for a relay too old to answer, and none is in
  service. **Still not done:** the desktop
  app was not run; `rotate_tls` cannot upload the newly signed file to
  the download address (Daal publishes the note, never the file) — the
  result panel tells the operator to; `recipient_provision` builds no
  file when a needed re-sign fails and says so only through the existing
  "Rebuild" state. *Review repair 2026-11-19 (REV-2):* one failed
  automatic re-sign used to latch — the reply was marked handled before
  the signature existed, so every later file was built from a pack known
  to be wrong, silently. It is marked handled only after
  `resign_and_republish` returns Ok; the next reply tries again
  (`a_failed_automatic_resign_is_tried_again_on_the_next_reply`,
  daal-wizard). Not seen in a window.
- [x] **TW-3. Rebuild Android `libcronet.so` for every shipped ABI, then
  the APK** (INT-1). *Done (checked 2026-12-04): APKs from this tree have
  been built, signed with the device key and run on both phones since
  2026-11-19 (§14 to §16, and the later rounds). The one leftover, the
  `x86` slice with no engine in it, is C1, which is wave 2 (lane 2A) in
  `docs/backlog-finish.md`. The text below is the original entry.* The `cronet-go` bump changed the library's C ABI; an
  old `.so` beside the new wrapper is undefined behaviour.
  *2026-11-18, the library half is done and the guards have run against
  NDK r27* (detail: `docs/platform-reality.md` §4a-2):
  - `tools/build-engine-android.sh` now makes the pair itself: for each of
    arm64-v8a / armeabi-v7a / x86_64 it relinks the `libcronet.a` of the
    `cronet-go/lib/android_*` module `core/go.mod` pins (about a second
    per ABI) whenever the staged library is missing or does not match,
    and fails if it cannot. **No Chromium toolchain**: the arm64 archive
    needs an lld ≥ LLVM 20 (NDK r27's is 18 — "relocation 315"), and the
    one inside the Rust toolchain is used. The stubs had to change too:
    the new archive carries the real pre-freeze trimmer, so the old strong
    stubs were duplicate symbols (they are weak now).
  - the library says in its own bytes which archive it was linked from;
    the stamp beside it adds the `.so`'s sha256; the engine binary says
    which cronet-go it was compiled against.
    `tools/check-android-so-manifest.sh` compares all three and is run by
    both `check-engine-so-manifest.sh` and `check-deploy-so-manifest.sh`
    (pre-push). The guard at the start of the wave accepted a May library
    with a version file copied beside it; that is a self-test case now.
  - everything Go-built is linked for 16 KB pages (it was 4 KB).
  - the APK builds from the whole tree (`build-engine-android.sh`,
    `build-deploy-android.sh`, then `npm run android:build`: universal
    APK and AAB, exit 0), with the Rust library linked for 16 KB pages
    too (`client-shell/tauri/src-tauri/.cargo/config.toml`; the gate now
    fails on a 4 KB copy of it). Without `keystore.properties` the APK is
    signed with the Android DEBUG key — it must not go onto the phone
    (wrong key ⇒ uninstall ⇒ the operator database is gone).
  **Still open:** (a) re-run `build-engine-android.sh` and
  `build-deploy-android.sh` before every `npm run android:build` — they
  compile the working tree, and the publisher library embeds the relay
  pins, so it must be rebuilt now that the TW-1 pin bump is done
  (2026-11-19); (b) sign with
  `release-keys/android-device-signing.jks` (2026-12-04: that path no longer exists; the key store is kept outside the project folder); (c) **nothing was loaded on
  a device** — that the relinked library `dlopen()`s and carries a naive
  session is TW-4 (c)/(d); (e) the `x86` slice with no engine in it is
  still staged and packaged (C1).
- [ ] **TW-4. Phone checks nothing here could do.** (a) Connect on a good
  route, a dead route (button returns an error within ~8 s, says "Could not
  connect on this route"), and a route that dies while connected
  ("Connection lost. Trying again…") — `engine_set_route` now blocks for
  the proof and the Kotlin/Rust callers were not run; (b) the proof against
  the DEFAULT public targets (the lab has no internet); (c) naive with
  Private DNS off, open a site by name; same on tor (FAM-1); (d) naive for
  a day after TW-3, then `adb logcat -b crash` (INT-1); (e) import a pack
  with a dropped route; (f) the wizard's "More ways to connect" section in
  a real window. Size: `½d` with a phone and a relay from TW-1.
  **The full list, with what "pass" looks like per line, is now
  `docs/release-runbook.md` Part 5 (P1–P19).** It adds what the
  release-ready wave needs seen: an old file's route refused in words,
  also while another route is connected (P3, P4); the dead route's reason
  surviving the service's teardown (P5); the cooldown sentence (P6);
  Cancel during the check with no freeze (P7); the first real
  provisioning through the authenticated bootstrap, token v2 and
  `/identity` (runbook steps 18–19); revoke (P14); the disguise change
  saying who needs a file, and naive after it (P15, P16).
- [ ] **TW-5. The second observation** (CEN-4, medium). One route cannot
  tell network-wide UDP loss from one dead address, or a name-keyed reset
  from an address-keyed one; the engine says the coarser true thing
  (`udp_no_reply`, `tls_sni_or_cert_block_suspected`). The prober of the
  selection wave supplies it (`abi.CheckActiveRoute`,
  `diagnostics.ClassifyObservation` are the plug points). Belongs with
  B1/B2. Acceptance: the `CEN-4` known-findings entry goes stale.
  *2026-11-19, half done (stays open):* the automatic connect supplies
  the second observation where another route to the same address gives
  one — dead address vs UDP stopped is decided (section 15, AC-43).
  Still open: a route connected by hand has one observation; all UDP
  dropped, a QUIC-only filter and a dead UDP port are all
  `udp_blocked_here` (AC-19); name- vs address-keyed reset needs two
  names on one address and port, which no pack has. The CEN-4 entry
  was narrowed, not removed (×15 in the full run).
- [x] **TW-6. The import screens show which routes were left out**
  (F-003 remainder). The file, paste and QR lanes render the verdict's
  `Unavailable` list on the screen that says "Imported."
  (`components/UnavailableRoutes.tsx`; the QR sheet now stays open when
  there is something to read). Every word is ours: the reason is one of
  four closed codes or the generic sentence, the family a known family
  name or "One way to connect" — `not_offered` is decided by an unsigned
  marker in the profile, so the file may pick the code and never the
  text. **Not verified:** on a phone (TW-4 e); nothing renders the page
  in a test, the component is rendered to markup. *2026-12-11 (wave 7 L5r):
  `components/ImportResult.test.tsx` mounts the live result with mixed
  left-out ways, person vs developer view; the dead
  `UnavailableRoutes.tsx` is gone (TW-6-TEST).*
- [x] **TW-7. A tap stops whatever is running** (CEN-5 remainder). On the
  Connection page and the Network page a route that is still being
  checked, or lost and being retried, now offers Cancel / Disconnect
  (`lib/routeCheck.ts` `tapAction`); and the engine ends a failed
  connect's error when the cooldown it started runs out
  (`route_check` → `""`, posture → `NoRoute`; `expireFailedConnect`). A
  failure with no cooldown stays until the person acts. For the two
  whose headline says to try again or wait for the server to be fixed
  (`path_too_slow`, `relay_no_egress`) the main button now connects the
  same route again instead of opening the recovery sheet, which has no
  retry in it (`tapAction`'s `category`; review finding, REV-6).
- [x] **The Network page says why, in words** (review findings, REV-4 and
  REV-5). A connect refused while ANOTHER route was connected showed
  nothing at all (the banner was conditional on nothing being active),
  and a failed connection check showed the shell's raw `engine call
  returned -1`. The tap now always gets a sentence of ours: the refusal's
  (`refusedToShow` — the tap wins over an older refusal still in the
  diagnostics) or, for a failed check, the Connection page's sentence by
  the same category rule (`connectFailedKey`; "Could not connect. Try
  again, or try another route." when nothing more is known) — en+fa,
  `lib/routeCheck.test.ts`. **Not verified:** in a window or on a phone
  (runbook P3, P4, P6).
- [x] **Old routes say why they will not connect.** A route imported
  before the signed-endpoint change is refused at connect; the reason is
  now in the diagnostics blob as a closed code (`connect_refused:
  "needs_new_file"`, also `cooldown`, `revoked`, `expired`, `other`) —
  on Android the returned error reaches nobody — and both pages say "This
  file was made by an older version of Daal. Ask the person who gave it
  to you for a new one." (en+fa).
- [x] **The reason survives the Android service's own teardown** (review
  finding, high; REV-1). The two items above were not true on a phone: the VPN
  service calls `engine_clear_route` right after a start that did not
  come up, and again from `onDestroy`, and that call reset `route_check`,
  `connect_refused` and the posture before the page's first poll — every
  failed or refused connect ended on "Press to connect." with no reason.
  `engine_clear_route` now erases only what it stops: with nothing
  running and no check in flight it leaves the last connect's verdict in
  place (`core/abi` `TestClearRoute_KeepsTheVerdictOfAConnectThatAlreadyFailed`,
  `…KeepsARefusalWhenNothingWasRunning`, `…StillClearsWhatItStops`;
  `specs/engine-abi-v1.md`). Not yet seen on a phone.
- [x] **`engine_set_route` is off the main thread** (review finding,
  high). The Android VPN service made every engine call from
  `onStartCommand` — the main thread — so the connection check froze the
  app for its whole length and raised an ANR on a dead route. All engine
  lifecycle calls now run on one control thread; a stop cancels a check
  in flight from a thread of its own and queues the teardown
  (`DaalVpnService.kt`, "THREADING"). The desktop `connect` command is
  async on the blocking pool. Spec: `android-client-v1.md` "Threading".
  **Compiled** (`npm run android:build`); **not run on a phone** — TW-4 a
  is still the acceptance, and now includes: tap Cancel during "Checking
  the connection…", and Disconnect during "Connection lost".
- [x] **TW-8. naive carries app UDP** (FAM-6; decided: do it). The minted
  naive outbound asks for `udp_over_tcp` v2; the released sing-box's naive
  inbound accepts it unconfigured (source read), the signed-endpoint check
  and the freshness merge keep it, `families/naive.json` is `udp: pass`
  and naive's UDP is asserted under every censor scenario. Needs a re-mint
  of existing packs. **Left:** a phone (datagrams over one TCP stream
  through Cronet — throughput, battery; fold into TW-4), and the rig no
  longer exercises the DNS hijack on any family (it ran on naive only;
  tor/http/ssh keep it, unit-tested).
- [ ] **TW-9. Plain (non-RelayPack) bundles still carry unsigned profiles**
  (F-004/F-006 residual). They can no longer replace a committed route, but
  routes under new ids are unauthenticated. Needs a signed per-route digest
  in the base manifest and its cross-language fixtures. Size: `2-3d`.
- [x] **TW-10. Slow is not silent** (CEN-O5). When every ordinary attempt
  times out on a path the engine saw moving (bytes back; a relay that
  took ≥ 1 s to answer a connection; a SYN answered that late) the proof
  makes one 20 s attempt (`slow_budget_ms`): the route connects as
  `path_too_slow`, or fails as `path_too_slow` with no cooldown, no
  failure row and no signal. A silent route still fails in 8 s. Rig:
  `deep-queue` (2.4 s per round trip; all seven families connect, slow,
  first try — connects of 7–15 s) and `WB_NO_QUIET=1 throttle-56k` (every
  first phone connects). **Still open:** a QUIC route whose handshake
  needs more than one attempt shows no progress and is `udp_no_reply`
  with a cooldown (not reached at 2.4 s; needs datagram counting, CM-1);
  a path fast enough for the proof and too slow for a page is still not
  seen. Also here: **a mid-session block is classified like a failed
  connect** — the liveness check asks once more on a fresh outbound
  instead of trusting a stream from a session opened minutes ago (was
  `unknown` on the families that hold one). *Review repair 2026-11-19
  (REV-8):* the bare TCP connect that settles "is the address alive" ran
  on EVERY timed-out attempt, so a failed route made one payload-less
  connect-and-close to the relay's port per recheck (every 30 s) — a
  pattern of its own on the wire. It now starts only when the timeout
  hides its phase (`timeoutPhaseIsUnknown`); a carry-phase timeout on a
  family that dials eagerly starts none
  (`TestProveSubject_CarryTimeoutMakesNoBareConnectToTheRelay`, measured
  at a counting hop in front of an in-process relay, not on a network).
- [x] **TW-11. The certificate follows the cover host** (LC-3 leftover;
  released with TW-1, relay-v1.5.1). `rotate-tls` re-issues the box certificate on the SAME key
  (no pin, no signed endpoint moves): new cover host first, old names
  kept, the addresses the certificate ALREADY named and no others, 90
  days (review repair 2026-11-19, REV-3: it used to add every address
  the box held, so anyone who could reach the old address read a later
  one — a floating IP bound after first boot — out of the certificate
  with no credentials;
  `TestRotateTLS_ReissuedCertificateDoesNotNameALaterBoundAddress` reads
  it the way a prober does). A file minted after an L2 presents
  the current cover host after a later L3; files from before both keep
  connecting. Rig: world `clean.rotation` now runs l2 THEN l3
  (`box.certificate_follows_cover_host`,
  `after-l2.new-file.presents_current_cover_host`,
  `no-new-file.after-l2.address-blocked.*`). **Left (TW-11b):** a phone
  handed nothing keeps presenting the OLD name after L2 → L3 (its name is
  derived from the certificate it holds). Moving it needs the name in the
  signed endpoint — `Endpoint.server_name` for naive, minter and merge
  following it, `/identity` stating the certificate's first name. A pack
  format change across `bundle`, `relaypack`, identity: `1-2d`. And a
  relay provisioned before the truth wave still has no stable name at
  all: rebuild it. Not verified on Android's Cronet (that it accepts the
  re-issued certificate under the old one as root; linux Cronet does).
- [x] **TW-12. The request is signed into the mgmt token** (LC-1
  residual; released with TW-1, relay-v1.5.1). Token format v2: the Ed25519 signature covers
  the relay the token is for (its mgmt TLS fingerprint — one publisher
  key can serve several relays, and a token minted for one was honoured
  by all of them until this line was added, 2026-11-19; REV-7,
  `TestTokenIsBoundToTheRelay`, `TestTokenAudienceIsTheServedCertificate`),
  op, method,
  path and SHA-256 of the body; v1 is refused by the daemon
  and cannot be minted by the publisher; one shared fixture pins both
  modules. The path is signed WITHOUT a query string, so a request that
  carries one — even a bare `?` — is refused with 400 before the token
  is looked at (review repair, REV-9: `?name=…` used to ride a token
  minted for the bare path; `TestQueryStringIsRefused`), and the three
  token field checks nothing held (`TestTokenFieldChecksHold`, each
  proven by mutation) now have a test. The in-memory nonce set stays as
  defence in depth. **Left:**
  after a daemon restart inside 300 s a captured token can repeat the
  IDENTICAL request once — harmless for every verb except
  `rotate-credentials` (re-mints the same recipient). Closing it means
  persisting the nonce set; recorded in spec §3, not done.
- [ ] **TW-13. Small, recorded, undecided.** ~~`rotate-tls` tells the
  operator every recipient needs a new file when only vless-reality (and
  now, with freshness, nobody who polls) does (LC-O1)~~ — fixed with
  TW-2: the verb, the wizard summary (`NeedsFile`) and the screen say
  who, if anyone, needs a new file; ~~`/whoami` has no
  caller that can authenticate (LC-O2)~~ — fixed: the op is mintable and
  `mgmt.Client.WhoAmI` exists; no CLI verb or wizard caller yet; the first freshness poll always
  downloads the pack (LC-O3 — harmless now); the Android protect callback
  is never called (O-1); shadowsocks/anytls ports reset opaque bytes in
  < 1 ms (CEN-O1 — **root-caused 2026-11-18**: sing's
  `CloseOnHandshakeFailure` sets linger 0; no sing-box 1.13.12 option
  changes it; needs an upstream `fallback` on the anytls inbound and a
  drain-instead-of-reset close — exact call sites in FINDINGS, the tell
  per family in `docs/transport-family-inventory.md`; file it upstream); naive ends a first request with `EOF` on a lossy path (CEN-O4,
  not root-caused); report the INT-2 race to sing-box upstream.
- [x] **TW-14. The connection proof's public targets, decided.** Six
  hosts, six operators, five rules (what the relay's network already
  carries; reachable from a rented server; TLS only and nothing after;
  neighbours are different companies; nobody's donated infrastructure —
  Wikipedia is out, GitHub is in), each rule a test; the argument for who
  learns what is in `engine-abi-v1.md` "The default targets". A relay
  that answers and reaches none is `relay_no_egress` — "Reached the
  server, but the server itself cannot reach the internet" — never a
  cooldown. **Not verified:** from a relay in every hosting region (the
  six answer TLS from one residential network); `relay_no_egress` on
  shadowsocks and naive (their dial does not include the relay's answer:
  `unknown`), and a relay that CLOSES instead of going silent (no route,
  no resolver) is still `unknown`. TW-4 b stands.
- [ ] **TW-16. Left open by the release-ready wave (2026-11-19).** None
  blocks the release; each is recorded where it belongs and gathered
  here so the next pass starts from one list.
  *Checked 2026-12-04: (a) is done, this build has run on both phones
  (§14 onward). (b) is done: the owner provisioned a Hetzner relay from
  `relay-v1.5.1` from the phone (§14). (c) (d), the plain-words part, is
  done on three screens of four: the publisher page's `runMgmt` wrapper
  turns `E_RELAY_KEYS_CHANGED` into plain words for the disguise change
  and the address swap (`PublisherRecipientsPage.tsx:507`,
  `failureText.ts:47`); the setup wizard is left (TW-15d, wave 5).
  (f) is half done: the Network page is now mounted in a test
  (`d2pages/fileConnect.page.test.tsx:95`); the Connection page still is
  not (TW-16f, wave 6). (h) is C1. The rest stands.*
  (a) Nothing of this wave has run on a device or in a desktop window:
  the Kotlin threading, the surviving reason, every new sentence
  (runbook Part 5). (b) `relay-v1.5.1` is uploaded (2026-11-19), but no
  relay on a real provider has downloaded it yet — the rig serves the
  same bytes from a lab mirror under the pinned addresses. (c) TW-15
  (a)–(d): Hetzner's unchecked SSH host key for the record fallback and
  the rebuild password; no rig world with an attacker between publisher
  and relay; `E_RELAY_KEYS_CHANGED` in plain words on one screen of
  four. (d) TW-12: the nonce set is in memory — one identical replay
  inside 300 s after a daemon restart. (e) TW-11b: a phone handed
  nothing presents the old cover name after L2 → L3. (f) The Network
  and Connection pages are tested through their pure helpers
  (`lib/routeCheck.ts`); no test renders either page. (g) No recipe is
  known that makes a correctly released relay mint a file with a
  left-out route, so TW-4 (e) / runbook P17 may only ever show the
  "older than this phone has" line — or a refusal. (h) The APK still
  packages an `x86` slice with no engine in it (C1; the gate warns).
  (i) ~~The pre-push hook and CI are red on this tree until the pin
  bump~~ — the pin moved 2026-11-19 (TW-1); the wave and the pin bump
  must still be pushed together.

## 14. First phone pass on relay-v1.5.1 (2026-11-19) — what a real relay showed

Samsung S25, APK from `edd3a5e`, one Hetzner relay provisioned from the
phone by the owner. What passed is in `docs/release-runbook.md` Part 5;
this section is what did not.

- [x] **PH-1. The cloud firewall lost a race with the new server.**
  Hetzner refused the attach 280 ms after create ("no public network
  interfaces found … private_net_only_server"); provisioning went on
  without it and the mgmt self-heal attached one later with the
  fleet-baseline ports, which would leave an opt-in family's port shut.
  Fixed: the attach is retried (8 × 3 s) where the family set is known
  (`ensureFirewallAfterCreate`; `TestProvision_FirewallAttachOutlastsTheNewServerRace`,
  `TestProvision_FirewallAttachGivesUpAndSaysSo`). Not yet seen passing
  on a real account.
- [x] **PH-2. The relay page is hard to read (owner, on the phone).** In
  the owner's words: not clean or minimal; not obvious what is for
  everyone and what is for one device; what "Refresh addresses" means;
  how "+ Add" (a recipient) differs from "+ Add address" (a refresh
  address); too much text. Fixed in the tree, not yet seen on a phone:
  the page is now People / One file for everyone / Keep it working /
  Danger zone / Details, one sentence each, explanations behind a tap,
  buttons that name their noun ("Add a person", "Add a refresh
  address"); the raw signed file and "Compare the list with the relay"
  live under Details. Pinned by `publisher/relayPage.test.tsx` (section
  order, one sentence per section, EN/FA key parity, static render in
  both languages). Layout was checked by static render only, never by
  eye; the Farsi was written by the wave and wants a native read.
- [x] **PH-3. Save gives no sign that it worked.** Saving the `.sbpx`
  did save, and said nothing; the owner tapped four times. Fixed in the
  tree, not yet seen on a phone: every publisher action goes through
  one controller (`publisher/useAction.tsx`) that locks while it runs
  and ends in a banner — what happened, or what did not and why in
  plain words, the raw error behind Details. Pinned by
  `publisher/useAction.test.tsx` ("a double tap fires the action once",
  "success ends with a visible result", "failure ends with what did not
  happen…") and `publisher/failureText.test.ts`. Swept: save / send /
  copy / make / replace / add / remove / rename / compare / recovery
  key / refresh-address actions.

### The fix wave (2026-11-19, branch `phone-pass-fixes`)

What the pass showed beyond PH-1..3: one tap on another route's Connect
while connected left the tunnel up and the app blind ("No route
selected", a red "unknown", "Loading…" for ever, nothing in logcat).
Every item is **fixed in the tree, not yet seen on a phone**; the cause
is read from the code and reproduced in the rig, not proven on the
device. (Numbered after the repair pass below, which was written
first.)

- [x] **PH-11. The TUN fd had two owners.** The host copy was closed
  while the old sing-box instance still held the same number, then
  closed again with the instance; whatever opened in between lost its
  file (rig finding SW-0). Now one owner per copy: the engine owns the
  host's copy (`AdoptTunFD` / `ReleaseTunFD`), each instance gets its
  own duplicate. Pinned by `TestTunSwitchDoesNotCloseAnUnrelatedFD`,
  `TestTunDisconnectClosesEachCopyOnce`,
  `TestOpenInterfaceClosesItsDuplicateOnFailure`,
  `TestSetTunFdOwnershipSemantics`, and in the rig by `*.fds_intact`
  on every switch and disconnect (red against the old two files). The
  rig proves the double close; it never made the route store the
  victim, so "the store died of it" is still an inference.
- [x] **PH-12. The route store failed under its own readers, and a
  damaged one would have crashed every launch.** One connection with a
  busy timeout instead of an unbounded pool
  (`TestConcurrentReadersAndOneWriterNeverError` — 4951 failed calls
  before — and `TestStoreUsesOneConnectionWithItsPragmas`); the
  diagnostics record is written only when it changes
  (`TestDiagnosticsExplain_WritesOnlyWhenTheRecordChanges`); a damaged
  file is set aside beside itself, never deleted, an empty store opens,
  and diagnostics say `store_recovered` so the app can tell the person
  to import again (`routestore/recover_test.go`,
  `TestInit_DamagedStoreIsSetAsideAndReported`,
  `TestInit_DamagedStoreIsReportedEvenWhenTheMarkerCannotBeWritten`,
  `TestInit_OrdinaryStoreErrorStillFails`; UI `lib/storeNotice.test.ts`).
  The shell no longer `expect`s on engine or operator-DB start and no
  call reaches an engine that did not start (`failed_init_leaves_a_usable_process`,
  `every_core_call_is_gated`); the page that says so is PH-10.
- [x] **PH-13. The pages learned the active route only through the
  store.** `ExportDiagnostics` now carries `active_route` /
  `active_route_family` from engine memory and the pages read that
  first; a route whose row cannot be read shows as "Current connection
  · name not available", never "No route selected" while connected.
  Pinned by `TestActiveRoute_ServedFromMemoryWhenTheStoreFails`,
  `TestActiveRoute_FollowsTheEngine`, `backends/tauri.test.ts`,
  `lib/activeRoute.test.ts`; in the rig by `*.active_route`.
- [x] **PH-14. Errors were masked in three layers and logged in none.**
  Every export wrapper notes its failure (`recent_errors` in
  diagnostics, scrubbed; `TestEveryExportWrapperReportsItsFailure`,
  `TestRecentErrors_RecordedLoggedAndScrubbed`,
  `TestRecentErrors_SetRouteKeepsOnlyCodes`); the shell attaches the
  engine's words to "engine call returned -1" and logs every failed
  command (`every_result_command_is_logged`,
  `addresses_never_reach_the_log`); the engine logs route up / switch /
  refused / down by id and code (`TestRouteLifecycleIsLogged`); the
  service logs each step of a start. The pages show their own sentence
  with Try again and the raw text under Details, and no "Loading…"
  after a failed read (`lib/errorText.test.ts`, `lib/networkRows.test.ts`
  "never says "Loading…" once the read has failed",
  `d2pages/PageNotices.test.tsx`).
- [x] **PH-15. A config-parse failure wrote the whole sing-box config,
  credentials included, to logcat.** Gone; the line is now the error's
  class, category and outbound type
  (`TestStartParseFailureDoesNotLogTheConfig`).
- [x] **PH-16. A refused switch disconnected the working route, and
  wiped the reason.** The service asks first (`engine_route_precheck`)
  and touches nothing when refused; a switch keeps the TUN it has; a
  switch that fails goes back to the last proven route. Pinned by
  `TestRouteConnectPrecheck`,
  `TestRefusedSwitch_LeavesTheRouteAloneAndADisconnectClearsTheReason`,
  `StartSequenceTest` (`refusedSwitchLeavesTheWorkingRouteUntouched`,
  `switchReusesTheTunAndNeverBuildsOne`,
  `switchToARouteThatCarriesNothingGoesBackToTheOldOne`), and in the
  rig by `check-rotate.refused.*`. `DaalVpnService` itself (threads,
  the real `establish()`) is tested by nothing but a compile. What is
  left of this is PH-8.
- [x] **PH-17. On Android a newer start waited behind a check in
  flight.** It now cancels it
  (`SwitchPolicyTest.newerStartCancelsACheckInFlightInsteadOfWaitingBehindIt`).
  Residual: a cancel landing between "marked checking" and the engine
  entering the check drops the connected route for a moment; the next
  start restores it
  (`theStartAfterACancelledSwitchRestoresTheLastWorkingRouteIfRefused`).
- [x] **PH-18. The Connections page could not cancel a check it
  started, and marked the tapped row connected before the engine said
  so.** A checking row has Cancel; the old row stays marked until the
  engine reports the new one; a refusal for the tapped row is said in
  words (`lib/networkRows.test.ts`; source pin in
  `lib/routeCheck.test.ts`). The limit of that Cancel is PH-7.
- [x] **PH-19. The rig never switched routes.** Ops `switch` (quick)
  and `switch-all` (full, all 42 ordered pairs of the 7 families) run
  the service's call order on a real TUN and assert tunnel, wire,
  store, active route and fd identity after every switch and
  disconnect (`driver/ops_switch_test.go`; `FINDINGS.md` SW-0, SW-1,
  SW-2).
- [x] **PH-20. A green "LIVE" above "not a live health check".** The
  recorded state reads "Set up" in gold; green "Live" is reserved for a
  check that just succeeded, and no such check exists yet
  (`publisher/relayStatus.test.ts` "a recorded state is never green and
  never says live").
- [x] **PH-21. A disguise change could say "Nobody needs a new file"
  when re-signing had failed.** It now says what happened and what to
  do (`publisher/rotateTlsVerdict.test.ts`). The "what to do" sentence
  is read from `relay_identity::heal_after_reply`, not exercised.
- [x] **PH-22. A person's file cannot be shown as a QR or copied as
  text.** `wizard_qr_render` and `wizard_copy_pasteable` take only
  `shared | raw`; both need a per-person file, plus the variant in
  `wizardCommands.ts`. *In the tree, not seen on a phone: both take
  `recipient:<id>` now, and the receiving side unseals a per-person QR
  code (PA-15 in section 17; the engine import step is PA-22).*
- [ ] **PH-23. When the engine cannot start, the shell cannot say
  why.** `engine_init` returns -1 and there is no Core to ask;
  `engine_status` reports the path only. Needs an init-error accessor
  in the ABI. Related: an invalid `secrets.key` still fails start (on
  purpose — it is not damage) and has no recovery path.
- [ ] **PH-24. Small leftovers of the wave.** The store-reset notice
  shows once per app run, so again on each launch until a file is
  imported; the two extra summary fields live in
  `ConnectionSummaryPlus` instead of the contract type; the wave's
  ten recipient strings are in the legacy `i18n/{en,fa}.json`, not
  `d2-extra`; retired `pub.*` keys are still in the catalogs; a TUN
  the system killed without telling the service would be reused
  *(PH-24d, PARTLY done 2026-12-11, wave 7 L1: the service stamps
  the TUN descriptor with fstat when it builds it and compares before
  reuse; a stale one is released and a fresh one built — `TunCheck`,
  JVM tests. This catches only a descriptor closed inside Daal's own
  process (an engine shutdown or panic wipe) whose number is then
  unused or names another kind of file. It does NOT catch the case
  this item names: every TUN descriptor is an open of /dev/tun, so
  the stamp is the same for all of them, and an interface the system
  tears down leaves Daal's descriptor open with the same stamp. Still
  open (PH-24d-sys): check the interface itself before reuse — its
  name via ioctl TUNGETIFF on the engine side, compared against the
  phone's VPN network — and confirm on a phone how a system kill
  looks)*;
  `src-tauri/src/lib.rs` command bodies are wrapped but not
  re-indented; `go build -tags gomobile ./abi` was already broken
  (`share_gomobile.go`) and still is. *2026-12-11 (wave 7 L5r): the notice is
  said once per reset across launches (`store_recovered_id`, a hash of
  random bytes kept in the marker, never its time; PH-24a), and the extra summary fields live on
  `ConnectionSummary` (PH-24b).*
- [x] Routes still read "not measured yet" — telemetry, a later stage.
  *(Section 16: routes are measured per network and graded, MP-23 /
  MP-28; shown only while the service runs, MP-16.)*

### Repair pass after the fix wave (2026-11-19, branch `phone-pass-fixes`)

Review of the fix wave found the items below. Closed ones name their
test; **none of this has been seen on a phone.**

- [x] **PH-4. A route switch on a kept TUN lost about half of all
  packets (rig finding SW-2).** sing-tun 0.8.9 never stopped the packet
  reader of a closed instance; the service's new "keep the TUN across a
  switch" order made that reader compete with the new instance. Fixed
  in the engine: `third_party/sing-tun` (0.8.9 + one line) through a
  `replace` in `core`, `cmd/daal-core`, `cmd/daal-soak-engine` and the
  rig's `labclient` (`third_party/DAAL-PATCH.md`). Pinned by
  `TestSingTunDetachReachesTheEndpoint` (`-tags singbox,with_gvisor`,
  run by `./daal test`) and by the rig's `keep.*.tunnel` /
  `*.session.old_tuns_released`, which are ordinary green checks now
  (SW-2 is gone from `known-findings.json`). Follow-up: drop the copy
  when a sing-tun release that sing-box 1.13.x accepts carries the fix
  (0.8.10–0.8.15 exist and were not evaluated). First thing to try on
  the next phone pass: after one switch, do pages load?
- [x] **PH-5. A switch that failed and was undone left the tapped row
  on "Checking the connection…" for 90 s, then silence.** The page now
  reads the VPN service's `vpn_status.last_switch` and says "That route
  could not be used. You are still connected through the other one."
  (`lib/networkRows.ts`, `backends/tauri.test.ts`); a wait that runs
  out says so too; the service forgets an older note when a new start
  begins (`StartSequenceTest`).
- [x] **PH-6. Tests nothing ran.** `./daal test` now runs the Android
  service's JVM tests (`tools/test-android-jvm.sh`, 31 tests, real
  JUnit, no Android SDK), `cargo test -p daal-desktop-core` against an
  engine built from the tree (a missing engine is a failure there, not
  a skip), and the sing-tun pin. The four source-pin tests in
  `client-ui/src/lib/connectThreading.test.ts` are re-pinned to
  `StartSequence.kt` / `SwitchPolicy.kt`.
- [ ] **PH-7. "Cancel" on a pending switch cannot give the old route
  back.** While route A is still carrying and B has just been tapped,
  B's button now reads "Disconnect" (it stops everything, and says so)
  instead of "Cancel". A real cancel — abandon B, stay on A — needs the
  service to treat a cancel during a switch as "go back to the last
  proven route" (a new plugin command; `StartSequence` already knows
  how to restore). Once the engine has stopped A to try B (SW-1) there
  is nothing to stay on, so this is tied to PH-8.
- [ ] **PH-8. A switch to a route that carries nothing drops the
  connection for the length of the check (rig finding SW-1, open).**
  The service goes back to A afterwards; closing the gap means the
  engine proving B beside A and swapping only then.
  *2026-11-19:* the engine itself now goes back to A and re-proves it
  (AC-34; SW-1 fixed on the rig). The gap for the length of B's check
  is still there; this item stays open for that.
- [ ] **PH-9. The Gradle task for the plugin's unit tests has never
  run.** `:tauri-plugin-daal-platform:testDebugUnitTest` configures and
  compiles offline but `junit:junit:4.13.2` is not in the Gradle cache
  of the build machine. `tools/test-android-jvm.sh` covers the same
  tests without Gradle; run the Gradle task once online so the IDE path
  works too. Also unverified: that the CI runner has `kotlinc` and a
  Gradle distribution for that script (with `CI` set a skip is a
  failure, by design).
- [x] **PH-10. When Daal could not start, the pages said nothing.**
  The Connection and Connections pages now say "Daal could not start on
  this device" with the reason under Details (`lib/engineStart.ts`,
  asked of `engine_status`), a tap on the main button no longer starts
  a connect that can only fail, and the Publisher tab no longer prints
  the framework's error as its sentence. The Daal mark is not drawn as
  disabled while the notice is up; it simply does nothing.

### Second phone pass, fixed build (2026-11-19, Samsung S25, relay "Test")

Seen on the phone, with logcat recording (tags `daalengine`,
`DaalVpnService`, `daal_desktop_core`):

- [x] The build started on a route store the old build had damaged:
  `init: the route store was damaged; set aside 1 file(s) and started
  empty`, the pages said "Your saved connections were reset", the
  publisher's relay record was untouched. Importing the file again
  cleared the notice. This confirms PH-11's cause (the double close hit
  the store) and PH-12's recovery.
- [x] Connect r1, then switch r1 → r2 → r3 → r4 while connected: each
  switch reuses the held TUN, is up in about 0.2 s, and the page shows
  the right route. Browser exit address on r4 (hysteria2) is the relay's.
- [x] Disconnect: one teardown, every return code 0.
- [x] The publisher relay page shows People / One file for everyone,
  status "Set up" in gold.

Opened by this pass:

- [x] **PH-25. "Press to connect" with no route chosen does not
  connect; it opens the Connections list.** A person with a valid file
  and no knowledge of routes is left looking at `vless-reality`,
  `websocket-tls`, `naive`, `hysteria2`. The main control must pick and
  try routes itself. This is the first item of the selection stage.
  *2026-11-19:* in the tree, not yet seen on a phone — section 15,
  AC-28, AC-36; rig `op:auto`. Stays to be confirmed by the phone list
  there.
- [x] **PH-26. A stale route id is asked for every two seconds.** After
  the store reset the shell kept calling `route_summary` for a route
  that no longer exists (`sql: no rows in result set`, logged each
  time). Harmless, noisy; stop asking once the route is gone.
  *2026-11-19:* in the tree, not yet seen on a phone (AC-37).
- [x] **PH-27. The add sheet speaks in protocol names and contradicts
  itself.** "Paste a .sbp/.sbpx blob, a subscription URL, or a vless://
  / vmess:// / trojan:// / wg:// link", and for a sealed file both
  "enter the PIN" and "It will open automatically" (no PIN was asked).
  The imported row is labelled "pasted" although it came from a file.
  *2026-11-19:* in the tree, not yet seen on a phone (AC-38). Rows
  imported before this build have no recorded origin and read "added
  on this phone".

## 15. Selection stage, first slice: the main button connects by itself (2026-11-19)

The wave that answers PH-25: one "connect" in the engine that picks,
tries, moves on, remembers and explains (`engine_connect_auto`, ABI 61),
the Android service and shell that call it, and a main screen whose tap
connects. A review of the wave found twenty-two things; the repair pass
closed twenty-one with tests and worded the last honestly.

How far it is checked: `./daal test` green (Go `core` with and without
the data plane, the rig driver, `daal-desktop-core`, 67 Android JVM
tests), `go vet` green in every module, vitest 36 files / 483 tests,
`./daal e2e full` PASS (6195 checks, 21 worlds, known: CEN-4 ×15,
AUTO-1 ×1) — run after the repair. "[x]" below means **in the tree,
not yet seen on a phone**. The rig's client is Go calling the engine
in the service's order on a real TUN; the Kotlin service, the Rust
plugin and the pages themselves are not in that loop (AC-26, AC-27).

Built by the wave (numbered after the repair items, which were written
first):

- [x] **AC-28. One call connects.** `engine_connect_auto` builds the
  list of every usable route across all imported files (not revoked,
  not expired, not needing a new file, not resting, experimental
  families only with the gate on), tries them one after another with
  the existing carrying check, and stays on the first that carries.
  The answer names the route, every route tried and why it was left,
  and one closed verdict. Pinned by
  `TestConnectAuto_MovesOnToTheFirstRouteThatCarries`,
  `TestConnectAuto_VerdictsEndToEnd`, `TestDeriveAuto_VerdictTable`,
  `TestVerdictWithoutCandidates_Table` (core/abi); rig `op:auto`
  `first.*`, `blocked.*` (FINDINGS AUTO-0).
- [x] **AC-29. It remembers what carried on this network.** The route
  that last carried here is tried first, then the ranking, routes that
  failed here recently last; kept inside the encrypted per-network
  record (hour buckets, no network named in clear), forgotten with the
  route and by the panic wipe.
  `TestConnectAuto_OrderIsMemoryThenRankingThenRecentFailures`,
  `TestAutoMemory_PersistsAndIsWiped`,
  `TestAutoMemory_NoWriteOnPolledPaths`,
  `netmem.TestRouteMemory_RecordOrderAndIsolation`; rig
  `blocked.again.remembered_route_first`,
  `memory.connect.remembered_route_ahead_of_the_ranking`.
- [x] **AC-30. A dead route costs seconds, not half a minute.** 4 s
  for an address that is silent, 8 s for a swallowed first flight
  (`ProofConfig.StopAtUnreachedRelay`).
  `TestConnectAuto_UsesTheShorterCheckBudget`,
  `engine.TestRunProof_StopAtUnreachedRelay`. Four dead routes still
  measure 29 s on the rig before the person is told anything final.
  *Corrected 2026-11-19 (section 16):* the rig's censor log shows a
  silent address costs TWO attempts, 8 s, not 4 s (FINDINGS AUTO-2,
  open as MP-38); checked two at a time, four dead routes take 21 s on
  a first press.
- [x] **AC-31. Cancel is prompt.** A disconnect, a route picked by
  hand or a newer press abandons the pass, also during a check in
  flight. `TestConnectAuto_ClearRouteCancelsDuringACheck`,
  `_ManualSetRouteTakesOver`, `_NewerPassAbandonsTheOlder`; Android
  `aStopCancelsAnAutoInFlightAndNothingIsUndoneByIt`; rig
  `all-blocked.cancel.*` (returns within 2 s).
- [x] **AC-32. While automatic, the engine moves on by itself when the
  route stops carrying**, inside the same TUN; the host replaces
  nothing. If nothing else carries, the old route is put back and
  re-checked. What starts the move is the engine's own clock only: a
  check every 180 s ±25 %, or at once on `engine_network_changed`;
  first failed check, a second 5 s later, then the move (AC-2). On
  Android `engine_network_changed` comes only from the page, so with
  the app in the background the move waits for the timer (AC-33 open).
  `TestAutoMode_FallsOverWhenTheRouteStopsCarrying`,
  `TestManualMode_DoesNotFallOver`,
  `TestAutoMode_NothingElseCarriesThenTheRouteComesBack`; rig
  `fall-over.moved.*` (liveness set to 3 s: proves that it moves, not
  how soon — FINDINGS AUTO-O1).
- [x] **AC-43. A verdict says only what two observations prove**
  (TW-5, first half). UDP silent while a TCP route to the same address
  answered → `udp_blocked_here`; every route to one address silent at
  connect → `relay_unreachable`; `name_blocked` / `address_blocked`
  only for two names on one address and port. The single-route
  categories are unchanged. `TestDeriveAuto_VerdictTable`; rig
  `memory.udp.verdict`, `all-blocked.connect.verdict`,
  `relay-ip-block` world.
- [x] **AC-34. A switch that fails goes back** (rig SW-1, PH-8). From
  a carrying A, `engine_set_route(B)` where B carries nothing returns
  the error and the engine reconnects and re-proves A; diagnostics
  `switch_back`. `TestSetRoute_FailedSwitchGoesBackToTheRouteThatWasCarrying`,
  `_FailedSwitchAndFailedWayBack`, `_FailedFirstConnectHasNoWayBack`;
  rig `check-rotate.unreachable.*.old_route_still_connected`,
  `switch_back_recorded`. The SW-1 entry is gone from
  `known-findings.json`. A is still down for the length of B's check.
- [x] **AC-35. The Android service starts "automatic" from a start
  with no route id** (one rule on every layer: absent or empty id; no
  flag), shows the route the engine actually runs, follows the
  engine's own moves without rebuilding anything, keeps a route that
  still carries when a pass gives up, and tears down after a pass the
  person asked for that found nothing. `StartSequenceTest` (`runAuto`
  cases, e.g. `autoWithAnEngineThatCannotBeAskedBuildsNoTun`,
  `autoThatGivesUpWhileARouteStillCarriesStaysOnIt`,
  `reconnectThatFindsNoRouteKeepsTheTun`), `SwitchPolicyTest`
  (`aRoutePickedByHandIsNeverFollowedAway`,
  `whileTheEngineIsStillTryingWhatIsShownStays`); Rust
  `connection_state_tests`, `engine_gate` against the tree's library;
  `connectThreading.test.ts` reads the service's locking. Only the
  pure decisions run on the JVM (AC-27).
- [x] **AC-36. The main button connects (PH-25).** Tap → automatic
  connect, or the saved choice if the person pinned one; no routes →
  "Add your file"; "Trying way 2 of 4…" with Cancel at every moment;
  one plain sentence and one action per verdict in English and Farsi,
  unknown code → the generic sentence; the list of ways only under
  "Choose one yourself (advanced)", with "Back to automatic".
  `lib/autoConnect.test.ts`, `lib/mainScreen.test.ts`,
  `components/connection/AutoUi.test.tsx`, `backends/tauri.test.ts`
  (follows the engine r1→r2 without ever showing "disconnected"),
  `lib/i18nAuto.test.ts` (mirror equals source, EN/FA parity).
- [x] **AC-37. A route that is gone is asked for once (PH-26).** A
  failed `route_summary` is followed by one list read; a route the
  list no longer holds is not asked again until an import or a
  removal. `lib/missingRoutes.test.ts`, three cases in
  `backends/tauri.test.ts` (one call where there were five).
- [x] **AC-38. The add sheet speaks plainly and says one thing about a
  sealed file (PH-27).** Protocol kinds only behind "What can I
  paste?"; a sealed file gets one line chosen by whether the phone's
  key is open; a row says where it came from (file, scan, paste) and
  "added on this phone" when that was not recorded.
  `components/PickedFileNote.test.tsx`, `lib/importOrigin.test.ts`.

Closed by the repair pass (each with a test that fails without it):

- [x] **AC-1. One failed automatic pass no longer rests every route.**
  A pass in which nothing at all answered (every failure silence:
  `tcp_connect_timeout`, `udp_no_reply`, `dns_timeout`,
  `network_offline`) lifts the cooldowns it set and writes nothing
  durable; candidates never feed the family's three-in-an-hour count
  (`pathmanager.FailedCandidate`, `abi.autoSettleLocked`).
  `TestConnectAuto_APassWhereNothingAnsweredCoolsNothingDown`,
  `_AnAnsweredFailureStillCoolsItsRouteDown`,
  `_RepeatedFailedPassesNeverStartTheFamilyLadder`; rig
  `all-blocked.again.every_candidate_tried_again`.
- [x] **AC-2. The engine does not bounce a tunnel that may still
  carry.** No fall-over for `path_too_slow`, `relay_no_egress`,
  `network_offline`; a second failed check in a row (5 s later) before
  the first fall-over; engine-started passes back off 5/10/20/40/60 min
  per outage (`route_check.go` startLivenessLocked, `autoFallBackoff`).
  `TestAutoMode_OneFailedCheckDoesNotMoveOn`,
  `_DoesNotMoveOffARouteThatMayStillCarry`, `_EnginePassesBackOff`.
- [x] **AC-3. Tunnelled refresh follows instances the engine starts
  itself** (`rearmTunnelRefresh`: fall-over, the same route put back,
  the way back from a failed switch).
  `TestTunnelRefresh_FollowsTheInstancesTheEngineStartsItself`.
- [x] **AC-4. After the engine's own switch-back the Android note keeps
  the reason** (`switch_back_*` through `connection_state_json` into
  `SwitchPolicy.EngineView`; no second `setRoute` for a route whose way
  back already failed). Rust `the_engines_switch_back_is_passed_through`;
  two cases each in `StartSequenceTest` and `SwitchPolicyTest`.
- [x] **AC-5. `engine_connect_auto` on a connected engine takes charge**
  (`auto.mode` true), so a service that reports "automatic" is telling
  the truth, and "Back to automatic" while connected is true at once.
  `TestConnectAuto_TakesChargeOfARoutePickedByHand`.
- [x] **AC-6. An unreadable route store is `store_unreadable`, not
  `no_routes`.** `TestConnectAuto_AnUnreadableStoreIsNotNoRoutes`.
- [x] **AC-7. An explicit connect during an engine fall-over inherits
  the route being moved away from** (put back if nothing carries).
  `TestConnectAuto_DuringAFallOverPassStillPutsTheRouteBack`.
- [x] **AC-8. `engine_shutdown` during a pass starts nothing more.**
  `TestShutdown_DuringAPassStartsNothingMore`.
- [x] **AC-9. `none_usable` has its own sentence and "Choose one
  yourself"**; a pinned tap after an automatic failure connects the pin.
- [x] **AC-10. "Try again" is never futile**: the sentence of the pass
  that tried stays, the wait is said, the button is off while every way
  is known to be resting; no sentence promises "in a moment".
- [x] **AC-11. A way picked on the Connections page is pinned only once
  it is connected**; a pinned way that failed says so and offers "Let
  Daal choose".
- [x] **AC-12. Panic wipe, publisher delete and route delete clear the
  webview's own records** (publisher fingerprints, the pinned route id).
- [x] **AC-13. `relay_unreachable` and the "some ways are blocked"
  lines say only what was seen** (EN + FA).
- [x] **AC-14. Android "holding" is shown as what it is**:
  `vpn_status.holding`, headline "Connection lost. Daal keeps trying.",
  the phone-has-no-internet line, main tap = Disconnect, "Try now".
- [x] **AC-15. The chooser says what is true now** and shows a choice
  for next time as a separate line; no route name or id on the main
  path in automatic mode.
- [x] **AC-16. The service's failure note no longer outlives the
  engine's verdict; "Try again" on Android does not flash the old
  failure back.**
- [x] **AC-17. The main screen's wiring is tested** where it can break
  (`lib/mainScreen.ts` + `mainScreen.test.ts`, driven by the harness
  contract): tap → connectAuto once and no navigation; empty list → add
  sheet; failed pass → verdict sentence + Try again; trying → Cancel
  disconnects.

Open:

- [ ] **AC-18. The engine still cannot tell "no working internet" from
  "the relay is dead"** (rig AUTO-1). *Half done in section 16 (MP-26,
  MP-3): when the HOST says there is no network at all (kind `none`,
  e.g. airplane mode) and nothing answered, the verdict is
  `network_down`. Still open for a network that is up and carries
  nothing (MP-18).* It has no observation outside its
  routes; a total blackout is `relay_unreachable`. The sentence now
  names both and asks the person to check other apps. A reachability
  probe is a design decision (what to probe, without becoming a
  fingerprint), not a fix.
- [ ] **AC-19. `udp_blocked_here` proves less than its name.** Worded
  honestly in the UI and documented in the engine and the spec; the
  code name is the contract's. Telling a network that drops UDP from a
  relay whose UDP service is down needs a second UDP observation (a
  second UDP route on another port or relay) — the open half of CEN-4.
- [ ] **AC-20. A network that ANSWERS and breaks everything (a captive
  portal intercepting TLS) still rests every route**, for up to 30 min:
  only silence is forgiven. Whether a pass can recognise a portal is
  open.
- [ ] **AC-21. A liveness failure of the connected route still counts
  toward its family's three-in-an-hour ladder** (once per outage), in
  automatic mode too. A route that flaps three times in an hour rests
  its family for 5 min and up. Left as the path manager designed it;
  revisit with field data.
- [ ] **AC-22. The Android service's retry while holding now runs a
  whole pass each time nothing answers** (nothing is resting): at most
  one pass per 5 min after the first few. Watch battery and radio
  wake-ups on a phone.
- [x] **AC-23. Desktop does not read `switch_back`** *(closed in
  section 16, MP-30: the page reads the engine's `switch_back` from the
  diagnostics where the service left no note; in the tree, not seen
  running)*: after a failed
  switch that went back, the Connections page shows the generic
  sentence (Android has the service's note). Small; needs the summary
  to carry the field.
- [x] **AC-24. The Connections page line "You chose one way yourself.
  Daal uses only that one." is shown from the saved choice** *(closed
  in section 16, MP-30: the line follows the engine; in the tree, not
  seen running)*, also
  while the engine is connected automatically on another way (the main
  screen's chooser was corrected; this line was not).
- [ ] **AC-25. A phone holding only experimental-family routes is told
  to choose by hand.** Whether automatic connect should use them when
  there is nothing else is a product decision.
- [x] **AC-26. No page is rendered in a test** *Done 2026-12-11 (wave 7 L5r):
  `d2pages/connectionPage.page.test.tsx` mounts the Connection page with
  the harness backend (tap, Cancel, Try again, the store-reset notice, the
  Always-on nudge).* *Part done (checked
  2026-12-04): a small test DOM now exists (`client-ui/src/test/rig`,
  `test/miniDom`) and the Network page, the file sheet, the wizard and
  the publisher page are mounted and driven in tests
  (`d2pages/fileConnect.page.test.tsx:95` mounts NetworkPage). The
  Connection page is still not mounted; that is wave 6 (lane 6B). The
  original entry follows.* (the repo has no DOM
  test environment): ConnectionPage and NetworkPage are drawn from
  tested decisions, and their JSX is not exercised.
- [x] **AC-27. Not compiled or run** *Closed by the phone pass below
  ("Seen on the phone (2026-11-19)": the APK builds, the service, the
  plugin and the shell command compile). The gomobile vet line is
  BD-GOMOBILE, wave 2 in `docs/backlog-finish.md`.*: the Android service
  (`DaalVpnService.kt`, `DaalPlatformPlugin.kt` — only the pure
  `SwitchPolicy.kt` / `StartSequence.kt` run on the JVM; the follow
  timer, the retry while holding, the notification text and the start
  with no intent have no test), `src-tauri/src/lib.rs` (the
  `connect_auto` command and its JNI twin) and the
  `tauri-plugin-daal-platform` crate (no GTK and no NDK on the build
  machine). The first real compile is the APK build. The gomobile
  binding does not vet (`abi/share_gomobile.go`, older than this wave).
- [x] **AC-33. Nothing on the phone tells the engine the network
  changed unless the page is open.** *(In the tree since section 16,
  MP-26 / MP-27: the service's own network callback calls
  `engine_network_facts`. NEVER RUN: the service was type-checked, not
  built into an APK — MP-17 is the check that this really closes it.)* `engine_network_changed` is called
  from the webview only, with the kind (wifi / mobile) as the whole
  identity; with the app in the background a dead route is noticed by
  the 3-minute timer. A `ConnectivityManager` callback in the service
  closes it, and gives the per-network memory a real key.
- [x] **AC-39. A tor route ahead of a working one can hold a pass for
  minutes** (90 s per attempt, not shortened). Not on the rig.
  *Done 2026-12-11, wave 7 L5e: the automatic connect tries a slow-start (tor) route last (`core/abi/connect_slow.go`, `TestSlowLast_TorGoesLast`). The text below is the original entry.*
- [x] **AC-40. The APK must carry a `libdaalcore.so` that exports
  `engine_connect_auto`** *Met in the phone pass below: the packaged
  engine exports `engine_connect_auto`.*; with an older one the main button builds a
  TUN, releases it and shows the generic sentence
  (`auto_unavailable`). See the three staleness layers.
- [ ] **AC-41. Farsi of every new sentence needs a native reader**
  (`auto.*`, `network.auto.*`, `network.pinned.*`, `add.*`), and the
  service's notification text is English only (older gap). *Section
  16: the notification now has Farsi string resources (MP-27), written
  without a native reader like the rest; the item stays open for the
  reading, and MP-22 adds this wave's strings to it.*
- [ ] **AC-42. Papers that still say otherwise**: the ABI count in
  `specs/frp-track-v1.md`, `development-phases/README.md`,
  `docs/build-and-release.md`, `CHANGELOG.md`;
  `specs/network-memory-v1.md` does not describe `route_memory`.

To check on the phone (build with the new `.so`, same signing key):

1. Fresh install or wiped store. Main screen says to add a file. Add
   the four-route file from the file tab: no protocol name on the way,
   the row says it came from a file.
2. Press the main button. Expect "Trying way 1 of 4…", then connected,
   no list shown, no route name on the main screen. Note the seconds.
3. Disconnect, press again: connected at once on the same way (memory).
4. Block nothing, leave it connected ten minutes with the screen off:
   still connected, same way, no reconnect in the notification.
5. Open "Choose one yourself (advanced)", pick another way, connect:
   "Only this one: …". Then "Back to automatic" while connected: stays
   connected, the line changes at once.
6. Connections page: tap a way while connected automatically — it
   switches without losing the tunnel and is pinned only once it
   carries.
7. Airplane mode on, press the main button: one plain sentence within
   about half a minute (expected today: the "server did not answer /
   check other apps" sentence, AC-18), Try again offered, nothing left
   running, no VPN key in the status bar. Airplane mode off, Try again:
   connects.
8. Connected automatically, switch wifi → mobile data with the app
   open: stays or comes back connected by itself; repeat with the app
   in the background and note how long it takes (AC-33).
9. Cancel while it says "Trying way…": back to the start within a
   couple of seconds, nothing running.

### Seen on the phone (2026-11-19, Samsung S25, relay "Test")

- [x] The APK builds from this tree (the Android service, the plugin and
  the shell command compile; AC-27's "not compiled" is closed, AC-40 is
  met: the packaged engine exports `engine_connect_auto`).
- [x] Main screen says "Automatic — Daal chooses the best way". One press
  with nothing chosen: `auto start candidates=4`, r1 tried and carrying
  in 0.3 s, "You're connected."; the browser's exit address is the
  relay's. Disconnect and a second press: the same, r1 first.
- [ ] Not seen on the phone, only on the rig: moving on past a blocked
  route, the failure sentences, the engine moving by itself, pin and
  back to automatic, cancel while trying. The home network blocks
  nothing; these need a network that does, or the checks in "To check
  on the phone" done by hand.
- [x] `route_summary` for a missing route was still asked once at launch
  (one log line, not a loop). *2026-12-11 (wave 7 L5r): the Tauri backend reads
  the route list before the first summary (AC-37-launch). Repair: the list leaves
  revoked routes out, so absence is not proof; a route it leaves out is still asked
  once (the one log line stays for a gone route), and the launch list then spares
  the second list read.*

## 16. Selection stage, second slice: measured routes and a race of two (2026-11-19)

The wave after section 15 (branch `measure-and-probe`): the engine
measures every route per network and grades it, an automatic pass
checks at most TWO routes beside each other in side instances
(`core/abi/connect_race.go`, `core/engine/side*.go`), moves away from a
route that is slow when a clearly faster one proves
(`core/abi/connect_speed.go`), and is told about the phone's network by
the Android service (`engine_network_facts`, `vpn/NetworkWatch.kt`).
The numbers and rules are in the comments at the top of those files.

Built by the wave (each "[x]" = in the tree, green in `./daal test`
and on the rig where a rig check is named, not seen on a phone):

- [x] **MP-23. Every route is measured per network and graded.** Per
  (network, route): smoothed `setup_ms` (start to first round trip),
  `samples`, `carried`, `failed`, `last` (the hour bucket) and a grade
  `unknown|good|ok|slow|failing` (`core/netmem/measure.go`: one sample
  up to 1.5 s is the good band, up to 4 s ok, above slow; the grade
  moves only on two consecutive samples in another band; `failing` is
  two failures in a row or failed and never carried; a route that
  carries leaves `failing` at once). Automatic passes, connects by hand
  and liveness changes feed the same memory; a polled read writes
  nothing; PanicWipe removes it. Exposed as `measured{}` on
  `engine_route_summary` and every `engine_available_routes` row, and
  `setup_ms` on every `tried[]` entry.
  `netmem.TestGrade_Thresholds`, `TestGrade_DoesNotFlipOnOneSample`,
  `TestMeasured_CountsSmoothingAndBuckets`,
  `abi.TestMeasure_AutoManualAndLivenessFeedTheSameMemory`,
  `TestMeasure_PerNetworkPersistedWipedAndNeverWrittenByAPoll`,
  `TestMeasure_OneBadConnectDoesNotFlipTheGrade`; rig
  `first.connect.measured`, `slow.by-hand.graded_slow_here`,
  `slow_is_not_failing`.
- [x] **MP-24. An automatic pass checks at most TWO routes beside each
  other.** The route remembered as carrying here (and not graded
  failing) is tried ALONE first; after that, pairs: never two to the
  same relay address and port number, a stream route with a datagram
  route and different ports preferred, the second started 150–450 ms
  after the first, the first to prove wins and is then started and
  proved again as the tunnel's route, the other is stopped
  (`result:"stopped"`, charged nothing). `tried[]` gains `raced_with`,
  the block gains `racing`. Limits: 2 in flight, 12 side probes per
  network per hour (in memory; lost on restart), no side probe of a
  route probed in the last 3 min or cooling down. Raced: vless-reality,
  websocket-tls, hysteria2 (and tuic, shadowsocks, anytls behind the
  experimental gate). Never raced, tried alone in order: naive, tor,
  wireguard / amneziawg, anything detoured.
  `TestRace_TheRememberedRouteIsTriedAloneFirst`,
  `TestRace_NeverMoreThanTwoInFlight`, `TestPickRacePartner_Table`,
  `TestRace_PairsDifferInKindAndPort`,
  `TestRace_TheSecondProbeStartsAfterARandomDelay`,
  `TestRace_LimitsFallBackToOneAtATime`,
  `TestRace_ClearRouteStopsBothProbes`,
  `TestRace_ManualSetRouteAndShutdownStopARace`; rig
  `race.connect.both_dropped_routes_checked_together`,
  `faster_than_one_after_another` (8.3 s against 16.3 s),
  `second_route_starts_after_a_delay`, and
  `at_most_two_routes_in_flight` on every press of every world,
  counted at the censor.
- [x] **MP-25. The side instance.** A second short-lived sing-box built
  from the route's own config with every inbound removed: no TUN fd,
  protected sockets through the registered callback, nothing shared
  with the instance that carries, closed on every path, cancelled and
  waited for by `engine_shutdown` (`core/engine/side.go`,
  `side_singbox.go`). It cannot be promoted to the tunnel, so the
  winner is proved a second time (about its setup time again).
  `engine.TestSideProbe_LeavesTheRunningRouteCarrying`,
  `_TwoRunConcurrentlyAndTheLoserLeavesNothing`,
  `_CancelStopsBothPromptly`, `_StopSideProbesWaitsForTeardown`,
  `_HoldsNoTunAndNoInlet`, `_RefusesWhatCannotRace`,
  `TestSideProbeable_Table`; rig
  `leak-stopped.race.a_side_instance_leaves_nothing`.
- [x] **MP-26. The host tells the engine about the network.** New
  export (ABI 62) `engine_network_facts(kind, id, validated, metered,
  out, out_len)`; the id is hashed before any storage or log and is the
  per-network memory key (the first named network of a kind adopts the
  old kind-only memory, once); a change kicks one liveness check at
  once; kind `none` gives `network_down` when nothing answered and
  stops the engine starting a pass by itself; metered stops
  engine-started side probes (a pass the person asked for may still
  race). After the first call the page's `engine_network_changed`
  answers `superseded` and changes nothing.
  `TestNetworkFacts_TheClearIDIsNeverStoredLoggedOrReturned`,
  `_AdoptsTheOldKindOnlyMemoryOnce`, `_SupersedesThePagesCall`,
  `_AChangeKicksTheLivenessCheckAtOnce`,
  `_NothingAnsweredAndTheHostSaysDownIsNetworkDown`,
  `_NoNetworkStartsNoFallOverPass`,
  `TestRace_OnAMeteredNetworkTheEngineStartsNoSideProbeByItself`; rig
  `networks.*` (`the_clear_id_is_in_no_file`,
  `another_id_is_another_network`, `networks.down.verdict`),
  `metered.slow.no_probe_on_a_metered_network`.
- [x] **MP-27. The Android service watches the network itself**
  (`vpn/NetworkWatch.kt`, pure; wired in `DaalVpnService.kt` through
  `registerDefaultNetworkCallback`, calls on their own thread). Id
  without the location permission: for wifi the IPv4 network, prefix
  and gateway (same router = same id on every reconnect; two routers on
  the same factory range share one id and one memory), for mobile data
  the SIM operator code; hashed before it crosses JNI. Identical facts
  are sent once, changes settle 0.75 s, a loss 2 s; a VPN network is
  never reported; a network that comes back while holding starts a
  search (at most every 30 s). New permission: `ACCESS_NETWORK_STATE`
  (normal level, no dialog). Notification text is now string resources
  with Farsi. `NetworkWatchTest` (29 tests) and
  `SwitchPolicyTest.aMoveForSpeedIsFollowedAndKnownAsOne` in
  `tools/test-android-jvm.sh` (97 tests); Rust
  `engine_gate` drives `report_network` against the real library. The
  service wiring itself has no test and has never run (MP-17).
- [x] **MP-28. The engine moves off a slow route in automatic mode.**
  After two consecutive slow liveness checks, if another usable route
  is graded better here (or untried and not failed), it is probed in a
  side instance and taken only if it proves, is not slow itself and its
  setup time is at most half the running route's last check time;
  verdict `moved_faster`. No move: nothing asked again for 15 min.
  After a move: no further speed move for 30 min. Never for a family
  that cannot be side-probed, never on a metered network, never in
  by-hand mode. `TestSpeed_MovesAfterTwoSlowChecksToAClearlyFasterRoute`,
  `_StaysWhenTheOtherIsNotClearlyFasterAndBacksOff`,
  `_StaysWhenTheCandidateIsSlowOrFails`, `_DoesNotProbeWhenItMustNot`;
  rig `speed.moved.engine_moved_for_speed`, `same_tun`,
  `speed.hold.stays_after_a_move_for_speed`.
- [x] **MP-29. The pages say the grade in plain words.** Rows: "Works
  well here", "Works here", "Slow here", "Did not work here last time",
  "Not tried here yet" in place of a percentage or "not measured yet";
  numbers only in a closed Details fold
  (`components/connection/MeasuredDetails.tsx`). Main screen: one line
  under "You're connected."; "Trying two ways at once…" while two are
  checked; `moved_faster` and the host's `network_down` have their
  sentences; `stopped` reads "not needed: another way answered first"
  in Details. `lib/measured.test.ts`,
  `components/connection/MeasuredUi.test.tsx`, `lib/autoConnect.test.ts`,
  `backends/tauri.test.ts`, `backends/harness.test.ts` (vitest 561).
- [x] **MP-30. AC-23 and AC-24 of section 15.** The Connections page's
  mode line follows the engine (`lib/networkRows.ts
  connectionsModeLine`), a saved choice not in force reads "from the
  next time you connect"; desktop reads the engine's `switch_back`
  (`lib/activeRoute.ts parseSwitchBack`). On Android the page no longer
  reports the network while the service does
  (`lib/networkFacts.ts webviewMayReportNetwork`).
- [x] **MP-31. The rig checks all of it at the censor.** `wb flows`
  (packet log on the censor's client side, `driver/flowtap.go`), phone
  `race` in op `auto`, a 22nd world `auto-deep` (phones slow, speed,
  metered, networks, leak-stopped, leak-cancel), a per-endpoint delay.
  `./daal e2e full`: PASS, 6530 checks, 22 worlds; known findings
  CEN-4, AUTO-1, AUTO-2, SW-3. Twelve one-line engine mutations each
  turned their check red (FINDINGS AUTO-3).

What follows is the REPAIR pass over that wave's review: fifteen
findings, each checked against the code; all fifteen were real.
Fourteen are closed with a test that fails without the fix; one (MP-8)
is closed by saying less in the UI, and what it would take to say more
is open as MP-16. "[x]" means **in the tree, not seen on a phone** —
nothing in this wave has been on one.

Closed by the repair pass:

- [x] **MP-1. The liveness loop of a lost route cancelled the pass the
  person asked for.** A pass that races beside a route that stopped
  carrying leaves that route's instance — and its liveness loop —
  running; the loop's next failed check started a fall-over pass of its
  own, which cancelled the one in flight ("cancelled" to the caller,
  the Android service then kept a route that was not carrying).
  `autoFallOver` and `autoSpeedMove` now start nothing while a pass is
  in flight (`auto.state == trying`).
  `TestRace_TheLivenessLoopOfTheLostRouteDoesNotCancelAPassInFlight`.
- [x] **MP-2. A move for speed whose hand-over failed could leave
  nothing connected**, and the route the person had been on cooling
  down. The way back is now the fall-over's: the old instance is
  started again with no pass/fail check in front of it
  (`resumeSlowRouteLocked`: state degraded, one liveness check asked
  for at once), nothing is charged to it, and only if its instance will
  not start is a pass run — with it as the route to put back.
  `TestSpeed_AFailedMoveGoesBackWithoutACheckAndChargesNothingToTheOldRoute`.
- [x] **MP-3. "Not validated" was taken for "no internet".**
  `network_down` is now given on the host's word only for kind `none`.
  A network Android has not validated is ordinary on a filtered network
  that carries everything else; on it a dead relay keeps the two-sided
  `relay_unreachable` sentence ("this network, or the server"). This
  narrows contract item 4 of the wave on purpose. The price: rig
  finding AUTO-1 is open again for a blackout with the link up
  (`known-findings.json`, FINDINGS AUTO-1 / AUTO-O5; rig steps
  `networks.down` = kind none, `networks.unvalidated`,
  `networks.dead-relay`). The UI sentence "This phone has no internet
  right now." therefore needs no condition of its own.
  `TestNetworkFacts_NothingAnsweredAndTheHostSaysDownIsNetworkDown`.
- [x] **MP-4. Nothing ordered the first network report before the
  connect.** The service now asks Android for the default network's
  description when it starts watching (`NetworkWatch.startDescribed`),
  sends it on the network thread and the connect waits for that call
  (at most `FIRST_FACTS_WAIT_MS`, 1 s). The decision is unit tested
  (`NetworkWatchTest`); the wiring in `DaalVpnService` is type-checked
  against android.jar and has never run (MP-17).
- [x] **MP-5. A VPN network named before it was described replaced the
  real one** (available → capabilities(vpn) → link): two seconds later
  the engine was told "kind other, no id". The announcement is undone
  when the capabilities say VPN, and that handle's link / lost are
  ignored. `aVpnNetworkNamedBeforeItIsDescribedDoesNotReplaceTheRealOne`.
- [x] **MP-6. Both of a pair proved, the winner's hand-over failed, and
  the other was never tried**; the failed pass then read "carried".
  The other is now tried next, through the tunnel, alone, measured
  once; a side-only "carried" is never the pass's verdict.
  `TestRace_BothProveAndTheHandOverFailsThenTheOtherIsTried`.
- [x] **MP-7. Read-modify-write races in the per-network store** now
  that the host's network thread switches networks beside a pass.
  `netmem.Store` holds a mutex across every read-change-write
  (`recordRoute`, `AdoptRouteMemory`, the hints, `ForgetRoute`,
  `Sweep`), the outgoing network's rewrite keeps the route memory in
  the same step (`PutKeepingRouteMemory`), the stub for a new network
  is `PutIfAbsent`, and `c.mode` is read under `Core.mu` there.
  `netmem/store_concurrent_test.go`; `go test -race ./abi/` is clean.
- [x] **MP-8. Every row said "Not tried here yet" before the person
  connected**, on a network Daal had used many times: the engine knows
  which network it is on only while the VPN service runs. The pages now
  say nothing about "here" unless the host has told the engine the
  network AND (on Android) the service is still watching it
  (`lib/networkFacts.ts gradesAreForThisNetwork`; the Tauri backend
  hands rows out without their `measured` block otherwise). See MP-16
  for what that costs.
- [x] **MP-9. "This phone has no internet right now." on an unvalidated
  network**: closed in the engine by MP-3.
- [x] **MP-10. "The first way did not work here" when it had.** A
  partner that fails beside the route that connects is not something
  the pass moved on from: `deriveAuto` no longer counts it (the first
  of a pair failing while its partner connects still is `moved_on`).
  `TestRace_AFailedPartnerOfTheRouteThatConnectedIsNotMovedOn`,
  `TestDeriveAuto_SideOnlyCarriedAndRacePartners`; the harness follows.
- [x] **MP-11. "Daal will switch if it finds a faster way" where it
  never would.** Promised only when the engine's check says slow NOW,
  automatic mode, more than one way, and the network is not metered;
  otherwise "Slow here." (new string `measure.connected.slow`, en/fa).
- [x] **MP-12. "Daal moved to a faster way." under "Connected, but
  slow."** The quality line wins while the check says slow.
- [x] **MP-13. Details showed `last` as a raw Unix number.** Shown as
  "2026-11-19 10h UTC"; the harness scenarios produce it the same way.
- [x] **MP-14. The harness called a stopped race partner "cancelled".**
  Now "stopped", as the engine does.
- [x] **MP-15. The Connections page's row line and mode line were held
  only by source pins.** Both are pure helpers now
  (`lib/networkRows.ts rowMetaText`, `modeLineTexts`) tested on their
  output; the pins that remain say only that the page calls them.

Open:

- [ ] **MP-16. No grade is shown before the person connects on
  Android, and none at all on desktop.** That is the honest state after
  MP-8, and it is the state — disconnected, choosing a way — in which
  the grades were meant to help. Closing it needs the HOST to report
  the network while the app is merely open: on Android a
  `NetworkCallback` owned by the plugin (or one reporter shared with
  the service) for as long as the activity is in front; on desktop a
  network observer in the shell (none exists; the page's
  `engine_network_changed` knows a kind and no identity). Until then
  rows show the grade only while the service runs.
- [ ] **MP-17. Nothing of this wave has run on a phone.** In
  particular: the service's network callback and the ids it produces
  (how stable across reconnects, MP-4's ordering, MP-5's event order on
  a real device with another VPN app installed), a race on a real
  network, a move for speed, and what a metered network reports.
- [ ] **MP-18. AUTO-1 is open again for a blackout with the link up**
  (MP-3). Closing it needs an observation that is not one of the
  routes — a probe, which the design has so far refused — or a host
  signal narrower than "not validated".
- [ ] **MP-19. A move for speed that fails replaces the tunnel's
  instance twice** (to the candidate, and back): every open connection
  is reset twice for nothing. Bounded by the 15-minute back-off after
  any speed probe. The only cure is promoting a side instance to the
  tunnel, which the embedded sing-box cannot do.
- [x] **MP-20. A network switch drops the two per-network hints**
  *Done 2026-12-11, wave 7 L5e: `netmem.PutKeepingRouteMemory` keeps both hints (and the side-probe hours) when the new snapshot has none. The text below is the original entry.*
  (`LastWinningRendezvousChannel`, `LastUsedMasqueSubmode`):
  `captureAndPersist` rewrites the outgoing record from scratch and
  keeps only the route memory. Older than this wave; seen while fixing
  MP-7 and left as it was.
- [x] **MP-21. The grade of a way graded "slow" from old samples has no
  expiry in the sentence**: "Slow here." is said while the check of
  this moment is fine (MP-11 took the promise out, not the phrase).
  *Done 2026-12-11 (wave 7 L5r): `lib/measured.ts` says it only when no check
  of this moment says the way is fine.*
- [ ] **MP-22. Farsi of `measure.*` and `auto.note.moved_faster`,
  `measure.connected.slow` needs a native reader** (as AC-41).
- [ ] **MP-32. The first report on a new network may be late.** The
  connect waits at most 1 s for the service's first facts (MP-4); if
  Android describes the network later, the pass starts under the
  previous network's memory. Unmeasured; a phone check.
- [ ] **MP-33. Network ids collide and are guessable.** Two wifi
  networks on the same factory range share one memory (wrong order at
  worst, never a wrong route); the stored hash of a low-entropy id (an
  operator code, a common LAN range) can be guessed by whoever holds
  the phone's store. PanicWipe removes it.
- [x] **MP-34. The hourly side-probe allowance is in memory only**: a
  *Done 2026-12-11, wave 7 L5e: the allowance is kept per network, by hour, in the netmem snapshot (`SideProbeHours`) and read back on the next start (`TestRace_SideProbeAllowanceSurvivesARestart`). The text below is the original entry.*
  restart of the engine gives a network twelve more.
- [ ] **MP-35. Not on the rig**: a stream + datagram pair (the test
  file's hysteria2 shares port number 443 with the first route, so the
  rig's pairs are two TCP routes), the hourly cap, the grade bands, a
  race winner that then fails through the TUN, a restart with state, a
  liveness kick on a network change while connected, anything in
  `NetworkWatch.kt` or the JNI path.
- [ ] **MP-36. The 3-minute per-route gap makes a second press soon
  after a failed one sequential again** (rig AUTO-O6: all routes
  blocked, press, cancel, press: 29 s). A press the person makes could
  be exempt; not decided.
- [ ] **MP-37. The censor-side "never more than two" has a blind
  second**: a dropped attempt ends at its last retransmission, so a
  third route started in the last second of a silent one would not be
  seen (FINDINGS AUTO-O3). Three started together are.
- [x] **MP-38. A silent address costs 8 s, not the 4 s AC-30 states**
  *Done 2026-12-11, wave 7 L5e: with `StopAtUnreachedRelay` the reach check starts a short lead (at most 1 s) into the first attempt, with a whole attempt's SYN window, and settles its timeout as it ends (`earlyReachTiming`, `TestProveInstance_SilentAddressCostsOneAttempt`, `TestProveInstance_StopAtUnreachedRelayKeepsALateSYN`, singbox): a silent address costs one attempt and the lead, and a SYN answered late is still a slow path (CEN-O5). Rig confirmed 2026-12-11 (Heavy): the race check green, AUTO-2 reported stale and removed from known-findings. The text below is the original entry.*
  (FINDINGS AUTO-2, in `known-findings.json`): the stop is looked at
  between attempts only (`core/engine/proof.go`). Racing halves the
  wait, from twice the stated base.
- [x] **MP-39. Every TUN-attached connect leaves one eventfd open**
  *Done 2026-12-11, wave 7 L5e: the vendored sing-tun closes the stop eventfds when its gVisor stack closes (DAAL-PATCH.md change 2, `core/engine/singtun_stopfd_test.go`). Rig confirmed 2026-12-11 (Heavy): `./e2e.sh full --only auto-deep` green, SW-3 reported stale and removed from known-findings. The text below is the original entry.*
  for the life of the process (FINDINGS SW-3, vendored sing-tun /
  gVisor `stopfd`; older than this wave, found by the leak check).
  Needs a second line in `third_party/DAAL-PATCH.md`.
- [ ] **MP-40. Papers**: `specs/network-memory-v1.md` describes
  neither `route_memory` nor the measurement fields nor the host id
  (adds to AC-42); the service notification follows the phone's
  language, not the app's.
- [x] **MP-41. `go test -race -tags singbox ./engine/` is not clean**:
  *Done 2026-12-11, wave 7 L5e Heavy: the race is upstream, sing-mux v0.3.4 `h2mux_conn.go` (`httpConn.Read` reads `c.reader` unlocked while the stream's RoundTrip goroutine writes it in `setup`); it needs a relay that answers, and fires in three tests (`TestProveSubject_MidSessionBlockIsClassifiedLikeAFailedConnect`, `_RelayThatReachesNothingIsRelayNoEgress`, `_CarryTimeoutMakesNoBareConnectToTheRelay`), about one run in two. Only those three skip under -race now; the other five multiplexed tests run. `./daal race` green, both passes. An upstream report is still to file. Earlier: `./daal race` adds a `-tags singbox` pass over `core/engine`; the eight tests whose point is the multiplexed path skip under -race (`DAAL_RACE_SINGMUX=1` runs them), and the side-probe concurrency tests dial a plain outbound under -race so they still run. The vet half was done earlier. Open until Heavy runs `DAAL_RACE_SINGMUX=1 go test -race -tags singbox ./engine/`, names the test that fires, and the skip is narrowed to it; not yet seen green. The text below is the original entry.*
  a data race inside upstream sing-mux in an older test; and
  `go vet -tags cshared ./abi/` fails on an older test file
  (`rendezvous_test.go`). Neither is in a gate.
- [ ] **MP-42. `jniLibs/x86` has a shell library and no engine**
  (`check-android-so-manifest` warns): an APK that ships that ABI
  cannot start there.

To check on the phone (APK built from this tree with the rebuilt
`libdaalcore.so` — 62 exports — and the same signing key; read
`adb logcat` / the in-app log for the lines named):

1. A network the phone has never used with Daal: press the main button.
   Expect "Trying two ways at once…" (or way 1 of N), connected, and in
   the log `network facts kind=wifi … network_changed=true` BEFORE
   `auto start`, then `auto race first= second=` and `auto race
   winner=`. Note the seconds.
2. Disconnect, press again on the same network: connected on the same
   way, one way tried alone (no `auto race` line).
3. While connected, open the Connections page: the connected way reads
   "Works well here" (or "Works here"), the others "Not tried here yet"
   or "Did not work here last time"; open Details and read the numbers.
   Disconnect: the grades go away (MP-16) — note whether that reads as
   broken. (Wave 9: on Android they now stay after a Disconnect while the
   phone is on the same network; see section 26, "Wave 9".)
4. Turn wifi off and on again, same router: the log's `network_id` is
   the same as before. Another wifi: another id, grades start empty.
5. Connected on wifi, app in the BACKGROUND, turn wifi off so the phone
   goes to mobile data: note how long until traffic flows again and
   whether the log shows `network facts kind=cellular` followed at once
   by a check (AC-33). It should not be the 3-minute timer.
6. Airplane mode on, press the main button: "This phone has no internet
   right now." within a few seconds, nothing left running, no VPN key.
   Airplane mode off without touching the app: it should start
   searching by itself ("network is back") and connect.
7. With another VPN app installed (not running), and once with it
   having been the active VPN just before: the log never shows
   `kind=vpn` or `kind=other` for our own tunnel (MP-5).
8. Leave it connected for an hour, screen off, on wifi, then on mobile
   data: count `auto speed probe` and `auto race` lines in the log —
   on a healthy way there should be none, on mobile data (metered) none
   at all; battery use over the hour.
9. If a slow way can be arranged (a throttled network): "Slow here.
   Daal will switch if it finds a faster way.", then after a move
   "Daal moved to a faster way."; no second move within half an hour.

### Seen on the phone (2026-11-19, Samsung S25, home Wi-Fi, this build)

Installed as an update over the section 15 build (`adb install -r`,
device key); the relay record and the saved routes survived.

- [x] **MP-43. The service tells the engine about the network (MP-17,
  MP-27).** First press: `network: watching (a default network exists;
  described at once=true)`, `network facts kind=wifi validated=1
  metered=0 network_changed=true`, `network memory adopted from the
  record that had no network of its own`, and the facts reached the
  engine before the pass began.
- [x] **MP-44. The remembered route is tried alone.** `auto start
  candidates=4`, `auto try route=r1 … index=1`, `result=carried
  setup_ms=420`; the second press `setup_ms=220`. No second route was
  opened. Disconnect stops the watch (`network: no longer watching`).
- [x] **MP-45. The grades are on the pages.** Main screen: "Works well
  here." under "You're connected."; Connections: r1 "Connected · chosen
  by Daal · Works well here", the others "Not tried here yet", the
  family chips "1 of 1 worked here".
- [x] **MP-46. A stray "not measured yet" under the mode chip.** It was
  the speed line of a build without byte counts
  (`network.unmeasured` in `ConnectionPage.tsx`), and read as a verdict
  on the route. The line is no longer drawn when there are no counts.
- [x] **MP-48. With the tunnel up the service heard nothing about the
  network.** First toggle Wi-Fi → mobile data → Wi-Fi with Daal
  connected: the tunnel survived, but not one `network:` line. Android
  had moved this app's default-network request onto the app's own VPN
  (`accepting network in place of [WIFI]` for the request, in
  `dumpsys connectivity`), although the package is excluded from it;
  events about a VPN are dropped by design, so nothing was left. Fix:
  `registerBestMatchingNetworkCallback` for internet + NOT_VPN
  (Android 12+; `registerNetworkCallback` with the same request
  before), and one log line per available / lost event. Second toggle:
  `network facts kind=cellular validated=1 metered=1` 0.8 s after the
  loss, `kind=wifi … metered=0` 0.8 s after Wi-Fi returned.
- [x] **MP-49. Back on Wi-Fi the engine left a route that was fine.**
  Same toggle: 8 s after `kind=wifi` the check of r1 failed, failed
  again, and a pass moved to r2 22 s after the change (`auto race
  first=r2 second=r4`, `winner=r2 setup_ms=210`, r4 `stopped`,
  `verdict=moved_on` — the first race of two seen on a phone, and it
  behaved). Cause: mobile data stays up in the background for ~30 s
  after Wi-Fi returns and a connection left on it neither works nor
  fails; the check ran on those. Fix: a change of network drops the
  running instance's connections first (`engine.NetworkResetter`,
  sing-box `Router().ResetNetwork()`, called from
  `engine_network_facts` / `engine_network_changed` before the check).
  `TestNetworkFacts_AChangeOfNetworkDropsTheOldConnectionsFirst`.
  Third toggle: `network changed: connections from the old network
  dropped` on both changes, no failed check, no move; the person's
  words: "was smooth".
- [ ] **MP-50. Before Android 12 the fallback listener takes the
  network that spoke last** when Wi-Fi and mobile data are both held
  up; never run on such a phone. And r1 keeps the two failures MP-49's
  bug recorded for it on this Wi-Fi until it carries here again.
- [ ] **MP-47. Not seen on the phone:** a race of two (needs a network
  where the remembered route is blocked or a network never used), a
  move for speed, a change Wi-Fi → mobile data (adb runs over the
  Wi-Fi; the person has to switch it by hand while Daal is connected
  and the log is read afterwards), `network_down`, a metered network.

## 17. Publisher alone, first slice: an interrupted setup, renewing everyone, health, a clean delete (2026-11-19)

The wave on branch `publisher-alone`, for a publisher who has only a
phone: a setup killed half way is journalled and can be finished on the
server that already exists or deleted with everything it made; one
press renews everyone after a rebuild; a health check says what can be
seen from here; a delete releases the addresses Daal reserved; one
person's file goes out as a QR code or as text. Five lanes (Go, shell,
UI, an integration lane with a fake hosting company, a repair pass over
twenty review findings), then this gate.

Built by the wave (each "[x]" = in the tree, not seen on a phone or a
real provider; green in `./daal test`, which since this wave also runs
`cargo test -p daal-wizard` with the end-to-end tests below):

- [x] **PA-8. A setup is journalled before and as it creates things.**
  `provision --journal <file>` (`publisher/deploy/provjournal/`) writes
  one line per step, mode 0600, under a lock: `begin` (after the one
  cloud read that picks the mode: create / adopt / reuse / refuse), then
  `intent` before every create and `created` after it (server id, name,
  management port, address, firewall, key), `rolled_back`, and `done`
  before stdout. No token and no secret goes into it. The shell keeps it
  in `<state_dir>/provision-journal` (`provision_journal.rs`), passes it
  on every provision and rebuild, deletes it only on success, and saves a
  `done` journal without starting the helper again. A locked journal is
  `E_SETUP_RUNNING`. Panic wipe removes it.
  `provjournal.TestJournal_LinesSeqModeAndRolledBack`,
  `TestJournal_ASecondWriterIsBusyUntilTheFirstCloses`;
  `provision_passes_a_journal_in_durable_storage_and_deletes_it_only_on_success`,
  `a_setup_that_finished_while_the_app_was_gone_is_saved_without_renting_again`,
  `a_locked_journal_means_a_setup_is_still_running`.
- [x] **PA-9. An interrupted setup is finished on the server that
  exists.** Hetzner adopts a server carrying the derived name and both
  Daal labels (re-imaged, no second server rented); a server it cannot
  adopt is refused with exit 4 and its id (`E_SERVER_EXISTS`); Vultr
  cannot finish (exit 3, `E_NOT_SUPPORTED`) and the card says a new
  server would be rented. `setup_recovery` reads the journal and the
  account and gives one state; the card (`SetupRecoveryCard.tsx`) shows
  exactly the buttons for it and "Finish here" passes the server id.
  e2e `d1_a_killed_setup_is_finished_on_the_server_that_already_exists`
  (the real helper killed with -9 during the health wait; one server
  ever created, one rebuild, no key left); `recovery_states_from_the_account`,
  `recovery_reads_the_journal_and_the_account`; UI "finish here builds
  ON the server that exists (no second server)".
- [x] **PA-10. An interrupted setup can be deleted with everything it
  made, and Cancel offers that.** "Delete this server" removes server,
  firewall, key and reserved address and keeps the relay ready to start
  again; Cancel with a token and anything rented deletes, never
  local-only; the person's own server is deleted only when they say
  "Delete my server". Every delete goes through one confirm that names
  what goes and whether anything still costs money.
  e2e `d1_a_killed_setup_is_deleted_with_everything_it_made`;
  `removing_only_the_server_keeps_the_relay_ready_to_start_again`,
  `the_persons_own_server_is_named_and_deleted_only_when_they_say_so`,
  `deleting_an_interrupted_setup_finds_the_server_in_the_journal`; UI
  "with a token and anything rented, cancel deletes; never local-only".
- [x] **PA-11. "Check my hosting account" from the relay list.** Shown
  whenever a cloud token is stored. Rows sharing one token are checked
  together (grouped by hash in memory; the token never leaves the
  shell). Findings in four groups; only Daal-created leftovers can be
  ticked. **The rule:** a thing is Daal's only if it carries Daal's own
  ownership labels (servers, firewalls, addresses) or Daal's derived
  name (keys); anything without them is never offered, and an unlabelled
  address is never offered even if it looks like one of ours. Nothing is
  deletable when the account could not be read in full.
  e2e `d1_the_account_check_finds_and_deletes_a_server_another_phone_stranded`;
  `the_account_check_groups_rows_by_token_and_never_shows_it`,
  `account_findings_and_what_may_be_deleted`, `cleanup_sends_only_what_was_ticked`;
  `TestAccountReclaimCLI_IncludeUnclaimedServersIsPassedAndCoded`; UI
  "never offers to delete in-use, unfinished or cannot-tell…", "an
  incomplete account offers nothing to delete and says why".
- [x] **PA-12. "Renew everyone's files" after a rebuild.** One press
  (`wizard_renew_everyone` → `users-renew`): one firewall window, one
  roster read, then each person who was not removed is ensured (kept if
  already on this box with a current file), re-created or re-keyed, and
  their file rewritten; removed people are revoked on the box, never
  re-created. Per-person result in plain words; a second press writes
  nothing; a file that failed to write is redone next time, alone. The
  rebuild now records the new box's fingerprint (it kept the old one
  before), which is what the "renewed on this box" marker compares to.
  e2e `d2_after_a_rebuild_one_press_renews_everyone_and_a_second_press_changes_nothing`;
  `mgmt.TestRenewUsers_EnsureReplaceRevokeSemantics`,
  `TestRenewUsers_SecondRunWritesNothingForEnsuredPeople`,
  `TestRenewUsers_RefusesARevokedPersonListedForAnythingElse`;
  `after_a_rebuild_renew_recreates_everyone_once_and_a_second_press_writes_nothing`,
  `a_file_that_could_not_be_written_is_redone_on_the_next_press_and_only_that_one`,
  `rotate_execute_l4_reprovisions_then_provisions_replacement` (extended);
  UI "the confirm names only people whose access was not removed…".
- [x] **PA-13. A health check the publisher can press.** `relay-health`:
  does the server exist and run at the hosting company (only with a
  token), does the management answer a signed call (the existing signed
  `/identity` and `/users/list`, in one firewall window; no new open
  port), and does each way in answer from here (a TLS handshake with the
  cover name, a pin check where the way has one, a TCP connect;
  datagram ways are "cannot be tested from here"). Runs on opening the
  Publisher page at most every ten minutes, one relay at a time; "Check
  now" forces it. Green only when it says working, is fresh, the box
  knows everyone and a way answers. The limit is said once: from outside
  the country nobody can see whether it is blocked inside.
  e2e `d3_health_says_working_stopped_and_management_silent_from_the_real_checks`;
  `mgmt.TestHealthWithFW_*` (four), `health.TestProbeWays_EachStateFromHere`,
  `TestRelayHealthCLI_*` (three); `health_verdicts`,
  `the_health_check_runs_at_most_every_ten_minutes_unless_asked`; UI
  "green only when the last check said working and is fresh", "lines
  are plain words, ways named by plain name, never the protocol token".
- [x] **PA-14. Deleting a relay releases every address Daal reserved
  for it.** `decommission --release-addresses` (Hetzner and Vultr):
  released / not Daal's (kept) / still attached elsewhere (kept, still
  bills) / release failed (exit 6). A failed release keeps the relay as
  "decommissioned" with the address named, says it still costs money,
  and offers Try again; never a command line (provider warnings only
  under Details). A server already gone counts as deleted. A relay
  being set up that is still running is never touched by that Try again.
  e2e `d4_deleting_a_relay_releases_its_address_and_a_failed_release_is_retried`;
  `hetzner.TestReleaseRelayAddresses_*` (three),
  `vultr.TestReleaseRelayAddresses_VultrReleasesMarkedKeepsTheRest`,
  `TestDecommissionReleaseAddresses_*` (three),
  `TestDecommission_AServerThatIsAlreadyGoneCountsAsDeleted`;
  `an_address_that_could_not_be_released_keeps_the_relay_for_a_retry`,
  `an_old_helper_that_kept_a_reserved_address_needs_a_retry_naming_it`;
  UI "Try again on a relay card never deletes a working relay…".
- [x] **PA-15. One person's file as a QR code or as text** (closes
  PH-22 in the tree). `recipient:<id>` is accepted by `qr_render` and
  `copy_pasteable`; a removed person gets nothing, a missing file is
  `E_FILE_MISSING`. Each person's row and each renewed row has "Show as
  QR code" and "Copy as text" ("Only <name>'s phone can open it"). On the
  receiving side the fountain decoder now hands a sealed file back as
  `sealed_b64` and the shell unseals it with that phone's identity
  before the usual import.
  `TestPersonFile_SurvivesQRAndTextRoundTripAndStillVerifies`,
  `abi.TestFountainFeedFrame_SealedFileComesBackSealed`; e2e
  `d5_one_persons_file_survives_copy_as_text_and_the_qr_code_and_still_verifies`;
  `a_persons_file_copied_as_text_opens_on_their_phone_and_still_verifies`,
  `a_persons_file_received_by_qr_opens_on_their_phone_and_still_verifies`,
  `a_tampered_persons_file_received_by_qr_is_still_refused`,
  `one_persons_file_is_handed_out_only_while_they_are_on_the_relay`; UI
  "the QR sheet streams the artifact it is given…".
- [x] **PA-16. An empty hosting account no longer breaks the server
  lists.** Go printed `null` for an empty list; both adapters now print
  `[]` and the shell reads `null` as empty (for an older helper). This
  blocked "use a server I already own" on a new account and the L4
  price check. `TestEmptyAccountListsAsAnEmptyArrayNotNull`,
  `vultr.TestListServersOnAnEmptyAccountIsAnEmptyArray`,
  `an_empty_account_listed_as_null_is_an_empty_list`.
- [x] **PA-17. A fake hosting company for the publisher end to end.**
  `publisher/deploy/e2e/fakeworld/`: the Hetzner API under a test CA
  behind a CONNECT proxy (the shipped `daal-deploy` reaches it only
  through `HTTPS_PROXY` + `SSL_CERT_FILE`; no test hook in the binary);
  every server becomes a box on its own 127.x address with the
  production health handler, a management service checking every call
  with the production `mgmt.VerifyToken`, and anytls / shadowsocks
  listeners. Any endpoint it does not model fails the test.
  `publisher_alone_e2e.rs` (7 tests) drives the app's real command
  functions through the production subprocess runner.

W3 items: none moves with this wave (the new wrappers all have
callers; W3-4, W3-5 and W3-12 are untouched).

Open:

- [x] **PA-1. An address left by an earlier try, on a relay that then
  finished.** "Delete this server" on an unfinished setup can fail to
  release an address; if the person then starts again and the relay
  finishes, the card still says the address costs money but offers no
  button (the only call that releases it is a delete of the whole
  relay). Needs a release-only action for one named, Daal-labelled,
  unattached address of a live relay (Go verb + shell command + the
  card's Try again).
  **Done in the tree (section 18), not seen on a phone or a real
  provider:** `daal-deploy release-address` (released / in_use /
  not_daal / still_attached / release_failed; nothing on the box is
  touched), `wizard_release_address` (refuses an address the relay does
  not list), and Try again on a live relay calls it once per address and
  never a delete. `TestReleaseOneAddress_EveryCode`,
  `TestReleaseOneAddress_VultrEveryCode`,
  `TestReleaseAddress_ExitCodesAndOneOutcome`,
  `a_left_address_on_a_live_relay_is_given_back_on_its_own`, e2e
  `pa1_an_address_left_by_an_earlier_try_is_given_back_and_the_relay_keeps_running`;
  UI "PA-1 rendered: … calls wizard_release_address for each listed
  address and never a delete". Needs the rebuilt helper (PA-6).
- [x] **PA-2. The person's own server and a rented one both live.** If
  a setup on "a server I already own" failed and a later rented setup
  was killed after asking for its server, the recovery card follows the
  rented server (account check) and does not name the person's own
  server, which Daal partly set up. It is never deleted without the
  person saying so, but it is not mentioned either. One card naming
  both is the fix.
- [x] **PA-3. Teardown by id does not double-check the derived name.**
  The shell now leaves the server id empty when the journal's last
  server create was never answered, so `decommission` looks the server
  up by name. A record or journal id that is stale for another reason
  (server removed in the hosting console, then a new one made outside
  the journal) still makes `decommission` delete only that id. Go side:
  when the given id is gone and a server with both ownership labels
  still carries the derived name, report it instead of
  `server_deleted:true`.
  **Done in the tree (section 18), not seen on a real provider:**
  Hetzner and Vultr re-check the derived name when the id is gone; a
  labelled server under another id is reported (`named_server`, exit 7)
  and nothing is deleted; the shell keeps the relay and its hosting key
  and the sheet points to "Check my hosting account", where the person
  picks it. `TestDecommission_IDGoneButALabelledServerKeepsTheName`,
  `TestDecommission_VultrIDGoneButALabelledInstanceRemains`,
  `TestDecommission_NamedServerRemainsExits7`,
  `another_server_with_the_relays_name_keeps_the_relay`,
  `decommission_exit_7_reports_the_named_server`, e2e
  `pa3_a_stale_server_id_is_caught_by_the_relays_name_and_deleted_once_picked`.
- [x] **PA-4. The QR sheet shows the raw error text outside Details.**
  Pre-existing; the sentence under it is now right for one person's
  file. Move the raw text under a Details disclosure.
  **Done in the tree (section 18):** `QrErrorBlock` shows the title and
  the plain sentence; the raw text is only inside Details. UI "PA-4
  rendered: a failing per-person QR".
- [x] **PA-5. Wizard wiring tests.** The recovery, cancel and retry
  decisions are now pure functions with tests (`performRecovery`,
  `afterRecovery`, `cancelDelete`, `existingAfterFailure`,
  `retryRelease`); the wizard's own state handling around them is still
  checked by source greps only. A rendered wizard test (mocked invoke)
  would close that.
- [ ] **PA-6. Old bundled helper and reserved addresses.** With a
  `libdaal_deploy.so` that predates `--release-addresses`, a delete now
  keeps the relay (and its token) and names the address as still
  billing, but Try again can never release it until the app's helper is
  updated. The release must ship the rebuilt helper.
- [x] **PA-7. Deleting an unfinished relay from the relay list, when it
  was being set up on the person's own server.** The list's delete
  sheet does not pass "delete my server", so the shell (correctly)
  leaves their server alone, but the report then reads "the server is
  gone". The sheet should ask the setup-recovery question first and
  offer "Delete my server" / "Keep my server" as the wizard's Cancel
  does.
  **Done in the tree (section 18), not seen on a phone:** the list's
  delete of a pre-provision relay asks setup recovery first and opens
  the wizard's keep/delete sheet; Keep never passes "delete my own
  server" and says the server was left as it is. UI "PA-7 rendered: …
  asks keep or delete", "Delete my server passes it, and only then", "a
  setup still running: the sheet deletes nothing"; `listDeleteFor`
  (pure).
- [x] **PA-18. (Answered on the phone 2026-11-19: no, it dies with the app; see section 18.) Does the setup helper survive Android killing the
  app?** Unknown. If it does, a resumed app finds the journal locked and
  says a setup is still running (`E_SETUP_RUNNING`) until it ends; if it
  does not, the journal is what the card reads. Only a phone answers it.
- [ ] **PA-19. Vultr has no end-to-end test.** `fakeworld` models
  Hetzner only; Vultr's journal, release, health state and reclaim rest
  on adapter tests with httptest fakes. Vultr's `ListServerTypes` `[]`
  fix has no test of its own.
- [ ] **PA-20. The account check end to end covers one finding.** Only
  "a server another phone stranded" runs through the real helper; the
  other groups (a second server for one relay, an unfinished setup,
  in-use, cannot tell) rest on mocked shell tests.
- [ ] **PA-21. What the fake cannot show.** Datagram ways and port-443
  families are not served by the test boxes, and the fake does not
  enforce firewall rules, so "the window opened and closed" is asserted
  by call order, not by a refused connection.
- [ ] **PA-22. The receiving phone's import of a per-person QR code.**
  The unsealing is tested; the last step, `cmd::import_sbp` with the
  engine library, is not run by any test (the tests verify with
  `bundle_rs` instead).
- [ ] **PA-23. The desktop shell was not built.** This host has no GTK
  development libraries; `src-tauri` was type-checked for Android only
  (`cargo check --target aarch64-linux-android --lib`), never linked or
  run. Publisher screens other than the wizard have no dev-harness
  mocks.
- [x] **PA-24. A defence-in-depth guard no test can see.** In
  *Done 2026-12-11 (wave 7 L0): a comment at the guard in `publisher/deploy/providers/hetzner/reclaim_server.go` says it is unreachable behind the audit verdict, why it stays, and not to read the missing test as coverage. The text below is the original entry.*
  `hetzner/reclaim_server.go`, "a record claims this server id" is
  already refused by the audit verdict, so removing the guard fails no
  test. Kept; noted so nobody reads its absence of a test as coverage.

- [x] **PA-25. Back closes the whole app instead of the open sheet.**
  Seen on the phone 2026-11-19: with the per-person QR sheet open, the
  system Back gesture finished the activity and the process exited. A
  sheet should take Back first. Check what Back does while connected.
  **Fixed in the tree (section 18, PB-18), NOT yet seen on the phone:**
  one back stack over the webview history; rendered test "the
  per-person QR sheet: Back closes it and the page behind stays
  (PA-25)". Back while connected is still to check on the phone.
- [~] **PA-26. A second activity in the same process aborts at start.**
  *(2026-12-11, wave 7 L1: what Daal itself did twice is now once per
  process — engine load and start (`BootCell`, `abi.InitOnce`), the
  protect callback without `ndk_context`. The assertion in tao's
  `WryActivity.create` is upstream; a phone must show whether it still
  fires.)*
  Seen once, right after `adb install -r` followed at once by
  `am start`: Android had already restarted the activity, the second
  create hit `ndk-context` (`assertion failed: previous.is_none()`) in
  `WryActivity.create` and the app aborted. The next start was clean.
  Not seen in normal use; find out whether any normal path creates the
  activity twice in one process (for instance while the tunnel service
  keeps the process alive).

Seen on the phone, 2026-11-19 (build of this tree, device key, installed
over the old one; the real relay "Test" on Hetzner):
- Migration V016 ran; the relay, its person and its files are intact.
- PA-13: the relay page ran the health check on opening. "Working, as
  far as this phone can tell": server exists and is on, the relay
  answers, three ways answer from here, the fast way "can't be tested
  from this phone", and the note that nobody outside can see blocking
  inside. Read-only on the account apart from the usual short firewall
  window.
- PA-11: the "Check my hosting account" button is on the relay list
  (not pressed).
- PA-15: "Show as QR code" and "Copy as text" are on the person's card;
  the QR sheet opened and played 204 frames for the one person's file.
  The receiving side (PA-22) needs a second phone.
- Connecting after the update worked ("Works well here").
- Not tried, because each needs a real server to be rented, rebuilt or
  deleted: killed setup (PA-8 to PA-10, PA-18), renew after a rebuild
  (PA-12), address release (PA-14).

To check on the phone, with a real account (each step bills a little;
the owner decides):

1. Build `libdaal_deploy.so` from this tree
   (`tools/build-deploy-android.sh`) and the APK with the device key.
   Without the new helper, renew, health and the account check say
   "update the app", journalling is silently off and a delete keeps
   the relay naming its address (PA-6).
2. Start a Hetzner setup, swipe the app away once the server shows in
   the hosting console. Reopen: the card names the server and says it
   costs money. "Finish here": no second server in the console. (Also
   answers PA-18: note whether the card first said a setup was still
   running.)
3. Again, and this time "Delete this server": server, firewall, key
   and address gone in the console; the relay is ready to start again.
4. Start a setup, turn on airplane mode mid-way, Cancel: the sheet
   names what will be deleted and says it cannot check the account;
   after the network returns, the account check finds nothing.
5. With a stored token, "Check my hosting account" on the relay list:
   it lists the live relay as in use and offers nothing of it; create
   an unlabelled address by hand in the console and confirm it is never
   offered.
6. Rebuild a relay with two people and one removed person: one press
   of "Renew everyone's files" gives two "done", the removed person is
   not back, a second press says already done; hand one file over by
   QR and one by "Copy as text" through a messenger, and both connect
   on the recipients' phones.
7. Open the Publisher page twice within a few minutes: one check. Power
   the server off in the console, "Check now": it says the server is
   stopped, in plain words.
8. On a relay whose address was changed once (so Daal reserved an
   address for it), delete it with "Delete the server too": the console
   shows no address left, and the screen says billing has stopped only
   then.
9. The same on Vultr (PA-19): a killed setup says it cannot be
   finished there and offers the delete.

## 18. Publisher alone, second slice: a backup that restores on another phone, and Back (2026-11-19)

The wave on branch `publisher-backup`, for a publisher whose one phone
was the only place their relays could be managed from: one backup file,
encrypted under twelve recovery words the app makes and the person
writes down, restores on another phone with the relays, the people and
their files usable there; the system Back closes the open sheet or goes
back one page instead of closing the app (PA-25); and PA-1, PA-3, PA-4
and PA-7 from section 17. Five lanes (Go, shell, UI, an integration lane
on the fake hosting company, a repair pass over sixteen review
findings), then this gate.

Built by the wave (each "[x]" = in the tree, not seen on a phone or a
real provider; green in `./daal test` and in `client-ui` vitest):

- [x] **PB-6. Twelve recovery words, made by the app.** 128 bits from
  the OS written as a 12-word BIP-39 mnemonic (the canonical English
  list, its SHA-256 pinned; the BIP-39 seed step is not used). Shown
  once; the person types back three of them, and a wrong one is named
  by its position, never by the word. "Check my words" and "Make new
  words" (with a confirm) are on the backup page. Typed words are
  normalised: Persian keyboard layout, Persian and Arabic digits,
  full-width letters, numbering, ZWNJ, mixed case, a unique prefix of
  four letters or more. The words live in React state only and are
  wiped in the shell after use. `the_word_list_is_the_canonical_bip39_english_list`,
  `bip39_vectors`, `typed_words_are_normalised`, `words_confirm_and_check`;
  UI "words once, a wrong word caught by position, the same words shown
  again, then saved".
- [x] **PB-7. The file: `.daalbackup` v1.** A 76-byte header (magic,
  version, KDF and AEAD ids, Argon2id 64 MiB / t=3 / p=1, salt, nonce,
  a check value, length), then AES-256-GCM with the header as AAD; key
  and check from HKDF over the Argon2id output. The check is what tells
  "wrong words" from "damaged file". The header names no relay, person,
  address, provider or time. Built and parsed in memory only
  (`Zeroizing`); the only file written is the ciphertext. Argon2 time on
  a phone is expected 1-3 s and NOT measured. `production_kdf_constants_are_pinned`,
  `inspect_reads_only_the_header`,
  `nothing_in_the_file_or_the_errors_reads_in_clear` (no relay name,
  address, provider, person, token, public key or pack in the file,
  the header, the error strings or any other file on disk).
- [x] **PB-8. What is in it, said on the screen.** Every table and
  every file-path column of the operator database is classified as
  included or excluded by a guard test, so a new table cannot be
  silently left out. The hosting key IS included; the page says that
  whoever has the file AND the words can run up the bill, delete the
  servers and make files the family's phones trust. The phone's own
  recipient identity is never carried. `every_table_and_path_column_is_classified`;
  UI "D1 the backup page".
- [x] **PB-9. The file leaves through the existing save and share
  paths.** Save to Downloads (staged copy deleted) or send to another
  app; a share counts as the last backup only after the person answers
  "Yes, I have it". The default name carries the date, hour and minute.
  `a_backup_handed_to_another_app_counts_only_once_it_arrived`,
  `default_name_and_sweep`; UI "a backup sent to another app is not the
  last backup until the person says it arrived", "a save that fails says
  so and changes nothing".
- [x] **PB-10. The backup says when it is out of date.** The last
  backup's date and a digest of what it held are kept; adding, removing
  or renewing a person, replacing the hosting key or making new words
  makes it out of date (a health check does not). The relay list shows
  the card; the people page shows it only after a change made it stale.
  `staleness_follows_people_files_and_keys_not_health`,
  `new_words_make_the_last_backup_out_of_date_until_a_new_one`; UI "D1
  the relay list card", "unconfirmed new words and confirmed new words
  are each said on the page and the card".
- [x] **PB-11. When a backup cannot be made, the page says why.** No
  relays, no words yet, a setup still running, a key that cannot be
  read (naming the relay), custody locked. `blocked_states_and_their_codes`.
- [x] **PB-12. Restore on an empty phone.** Pick the file, enter the
  words, see what it holds (relays, people, removed people), restore.
  Keys are re-wrapped under the new phone's custody (a raw blob from the
  old phone does not open on the new one), files are written 0600,
  paths are rewritten into the new phone's staging, the name counter
  comes along, and the new phone's own recipient identity is untouched.
  Every relay's helper address is empty afterwards and the app asks for
  it (`E_HELPER_IP_MISSING`). `round_trip_into_an_empty_phone_and_the_keys_still_sign`;
  e2e `bk_a_backup_restored_on_an_empty_phone_keeps_serving_the_family`
  (the real `daal-deploy` against the fake hosting company: health,
  add Kian, his file verifies against the old phone's public key, an L4
  rebuild and "renew everyone" with the removed person kept off); UI
  "an empty phone: choose, wrong words refused, right words, restore,
  the old-phone notice".
- [x] **PB-13. Each refusal is its own sentence and changes nothing.**
  Wrong words, words that are not valid, a damaged or truncated file, a
  file from a newer version, a file that is not a backup, a file that
  cannot be read, a database failure: the whole database and the
  phone's directory hash the same before and after. `every_refusal_is_distinct_and_changes_nothing`,
  `a_file_that_cannot_be_read_is_not_called_foreign_or_damaged`,
  `a_database_failure_at_the_commit_is_not_called_damaged`; UI "a file
  that is not a backup, a damaged one, a newer one: each its own
  sentence, back at choosing".
- [x] **PB-14. Restore over existing relays never merges and never
  overwrites unasked.** It refuses unless the phone is empty; the
  replace path names the relays that will be replaced (and those that
  keep running and billing but leave this phone) and sends a digest of
  what was shown, so a change made after the preview is refused.
  `restore_over_existing_data_needs_the_named_confirmation`; UI "over
  existing relays: the button names them and sends the digest".
- [x] **PB-15. Restore is atomic.** Everything is validated first (with
  a dry-run insert that is rolled back); one transaction is the commit
  point; the roll-forward is idempotent and is finished by the next
  `list_operators`, `custody_status`, `backup_status` or key read.
  `a_kill_before_the_commit_leaves_the_old_state`,
  `a_kill_after_the_commit_is_finished_by_the_next_call`,
  `a_key_read_while_a_restore_is_pending_finishes_it_or_refuses`; UI "an
  unfinished restore offers Try again, which finishes it".
- [x] **PB-16. After a restore: what the old phone can still do.** The
  notice says the old phone has the same keys; that a new hosting key
  made at the hosting company's website and entered here stops it
  reaching the account and the relays' management (which opens only
  through a firewall window the hosting key opens); and that it can
  still make files the family's phones trust, since key rotation does
  not exist yet, so the way out is a new relay and new files. A new
  hosting key is tried against the account first and is stored only if
  it opens the account that has the relays. `a_new_hosting_key_replaces_the_old_only_once_it_opens_the_right_account`,
  `a_relays_key_cannot_move_to_another_company_and_keep_a_truncated_record`;
  UI "after a restore the list shows the old-phone notice until it is
  dismissed".
- [x] **PB-17. People the restored list does not know.** The relay
  check counts relay users the list never had (people added on the old
  phone after the backup), names them under Details, and moves the name
  counter past them. `after_restoring_an_older_backup_people_added_later_are_seen_and_their_names_skipped`;
  UI "people the relay lets in that this phone does not know get their
  own line".
- [x] **PB-18. Back, one mechanism (PA-25).** `client-ui/src/lib/backStack.ts`
  keeps at most one history entry while anything is registered; sheets
  and dialogs (`BottomSheet`, `Modal` and the hand-made dialogs) sit
  above pages; Back closes the topmost, then goes back one page, and
  with nothing registered leaves the app as before. Back on a
  confirmation is cancel; a sheet that is working (delete, panic wipe,
  key rotation, making a backup) refuses Back and stays; the wizard
  steps back and never cancels, and refuses while it builds. Alt+Left
  and BrowserBack do the same on desktop. `backStack.test.ts` (11,
  including "only backStack.ts touches browser history or listens to
  popstate" and "every hand-made dialog answers Back"),
  `backRendered.test.tsx` (7, including "the per-person QR sheet: Back
  closes it and the page behind stays (PA-25)"); UI "Back steps inside
  the page: type-back to the words, the words ask before leaving",
  "Back after a restore from the first-run wizard goes to the relays,
  never to the empty wizard".

From section 17, closed in the tree by this wave (see the ticks there):
PA-1 (`release-address` verb, `wizard_release_address`, the card's Try
again), PA-3 (decommission exit 7 with `named_server`, nothing deleted),
PA-4 (raw QR error under Details), PA-7 (keep or delete my server from
the list), PA-25 (PB-18).

### Open

- [~] **PB-1 (medium). Restoring an older backup can bring a removed person back.** Done in code, not run on a phone (restore-gaps): restore marks every live person "unchecked" in its commit transaction (V018 `restore_unsettled`, per phone, never in a backup); the first relay read turns the ones the relay lacks into questions asked by name on the relay page ("still should have access" / "was removed", `wizard_restore_unsettled` / `wizard_restore_answer`); until answered, renew, repack and rotation skip or refuse them (`needs_answer`, `E_RESTORE_UNANSWERED`) and renew is never "all done"; an unreachable relay assumes nothing. End to end: `bk_after_a_restore_nobody_removed_since_the_backup_comes_back_and_a_newer_person_can_be_removed`. See section 20 (RG-1 to RG-6).
  - The restored list has a person who was removed on the old phone after the backup was made. "Renew everyone" then plans them as `--ensure` and creates them on the relay again with a fresh working file.
  - The notice now says that changes after the backup day are not in the backup, and that anyone removed since must be removed again. Nothing stops the renew, though.
  - Fix: on the first check after a restore, a person in the list whom the relay lacks is not re-created without the person confirming them by name.
- [~] **PB-2 (medium). People added after the backup cannot be removed from the new phone.** Done in code, not run on a phone: People lists them ("Someone added from your other phone…") with Remove access behind a sheet naming the relay user; `wizard_relay_only_users` / `wizard_relay_only_revoke` (the signed `users-revoke --name`; refuses any name in the list). Repair: the page takes the names from the health check's own users read (`RelayHealth.relay_only`, cached with the count), so opening the page no longer opens a second firewall window; `wizard_relay_only_users` is no longer a command (gate: `check-plumbing.mjs` found nothing calling it); `restore_settle::relay_only_users` stays for the Rust tests. See section 20.
  - The relay check now counts them (`people_unknown`), names them under Details, and moves the name counter past them. There is still no remove action.
  - Fix: the remove action needs a revoke by relay user name with no book row (the Go `users-revoke` takes a name; the shell has no path without a recipient row).
- [~] **PB-3 (low). Android may save a second backup in a minute under another name.** Done in code, not run on a phone: the plugin's `DownloadsSaver.save` reads the stored DISPLAY_NAME back and `save_path_to_downloads` reports it (falls back to `MainActivity.saveToDownloads` with the asked-for name if the class is missing). The MainActivity patch can drop `saveToDownloads` once no older build needs it. Repair: `save_sbpx_to_downloads` and `save_shared_sbp_to_downloads` now return the stored name too, and the "Saved to your Downloads folder as …" line names it (`storedFileName`). See section 20 (RG-9, RG-13).
  - `saveToDownloads` keeps the requested name, but MediaStore may store a de-duplicated one ("… (1)"). The default name now carries the hour and minute, so only two backups made in the same minute collide.
  - Fix: return the final display name from `MainActivity.saveToDownloads` and report that name. This needs the native patch.
- [ ] **PB-4 (low). On desktop, "Send to another app" only opens the folder.**
  - It opens `staging/backup-out/`, and that file is swept after a day. The backup is no longer counted until the person says it arrived, but the screen does not say where the file is on desktop.
- [x] **PB-5 (low). A dry-run refusal and a real failure are not both tested.**
  - The dry run in `parse_payload` maps constraint and type errors to DAMAGED and every other database error to `E_RESTORE_FAILED`, like the commit. Only the commit path has a test, through `RestoreFault::CommitError`.
- [ ] **PB-19. Signing-key rotation does not exist.** It is the only way
  to stop an old phone (or anyone with the file and the words) making
  files the family's phones trust. The notice says so and offers the
  only way out there is (a new relay, new files, delete the old one).
- [~] **PB-20. The words and restore screens can be captured.**
  Done in code, not run on a phone: `platform_secure_screen {on}` sets FLAG_SECURE through the daal-platform plugin while the words, type-back, check-words and restore words-entry screens are mounted (`useSecureScreen`, one app-wide count); cleared when the plugin loads and once at page start. Repair: the page sends one call at a time (the next only after the last answered; a refused "on" is sent again by the next screen), and the plugin decides and applies each change in one UI-thread task, so on/off cannot reach the window out of order. See section 20 (RG-8).
- [ ] **PB-21. The plaintext `.daalkey` export is still there,** beside
  a backup that now does the same job encrypted.
- [ ] **PB-22. Plaintext copies in freed memory.** `serde_json` keeps
  the base64 secrets in `String`s that are freed without being wiped
  (written in the module doc of `publisher_backup.rs`).
- [ ] **PB-23. The desktop shell was not built** (no GTK here, as
  PA-23): the new commands and `share_path` were checked for the Android
  target only, and the desktop branch of `share_path` is the old code
  moved, not compiled.
- [ ] **PB-24. The UI tests run on a small fake DOM**
  (`client-ui/src/test/miniDom.ts`, `rig.tsx`), not a browser; the
  rendered Back tests simulate WryActivity's history, they do not run
  it.
- Still cut: cloud sync of backups; one publisher on two phones at
  once.

W3 items: none moves with this wave.

- [x] **PB-25. A new relay starts with the hosting key already saved.**
  Asked for by the owner on 2026-11-19: the first screen of a new relay
  wanted the key pasted again although another relay holds it. Now, when
  a relay at the same company has a readable key, the screen says so
  (naming that relay) and Next works with the box left blank; a pasted
  key still wins. The key is copied inside custody under the new relay's
  own alias and never passes through the UI. In the tree, not yet seen
  on the phone. Tests: `a_new_relay_can_reuse_the_hosting_key_another_relay_saved`
  (commands.rs), "reusing a saved hosting key for a new relay"
  (backupWave.test.tsx).

- [x] **PB-26. The new-relay screen offered to wipe another relay's
  server.** *2026-12-13: superseded, labelled not hidden (server
  visibility, see the last section).* Fixed in the shell: a server another of the person's relays
  runs on (by id or address) is left out of the list. Test:
  `a_new_relay_is_never_offered_the_server_another_relay_runs_on`.
  Not yet seen on the phone. As found: Seen on the phone 2026-11-19: step 2 of a new relay lists
  "Your existing servers" and shows the live relay "Test"'s server with
  "Choosing an existing server wipes it and reinstalls it". A server
  that one of the person's relays already uses must be shown as
  "used by your relay Test" and not be selectable.
- [x] **PB-27. (Fixed: the step reads "Setting up the server you already have" whenever the setup runs on an existing server; test "the build step label".) "Finish setting up on this server" kept the wording of a
  first setup.** The progress list still says "Renting and hardening the
  server" and the log shows the old one-time key being refused for a
  while; nothing is rented. Say "Setting up the server again".
- [ ] **PB-28. Renew after a rebuild is still not seen on a real
  account** (PA-12): the app only offers a rebuild when the server is
  gone, and deleting it at the hosting company is the owner's step.

- [x] **PB-29. "Cancel & remove this relay" on a draft removed it but
  stayed in the wizard**, on a relay that no longer existed (seen on the
  phone 2026-11-19; the next press failed with "operator not found").
  A command that returns nothing arrives as null, which the wizard read
  as failure. Fixed there and in the manual "my address" repair, which
  had the same mistake. Not yet seen fixed on the phone.
- [x] **PB-30. (Wording fixed: when the setup made nothing and Daal could look, the question now says nothing was rented; test "forgetting an unfinished relay". *2026-12-04: no longer the system dialog; `window.confirm` is gone from the publisher and the app's own confirm sheet is used, `client-ui/src/publisher/ui.tsx:76`.*) The draft cancel still uses the old system dialog** and
  tells the person to delete a server "from your cloud provider's
  dashboard". With nothing rented it should just say nothing was rented.
- [ ] **PB-31. The dearer server size was preselected.** Step 2 showed
  CPX02 (best value, 7.49/mo) and CPX12 (14.36/mo) with CPX12 selected.
  The cheapest size that is enough should be the default. (An hour
  earlier the same account offered CX23 at 6.86: the list is live.)
  Not changed blind: nobody has yet run a relay on the 1 GB size, so
  try CPX02 on a real account first, then make the cheapest the default
  (the seed `cpx12` wins whenever it is on the list).

### Seen on the phone, 2026-11-19 (this tree, device key, real Hetzner account)

- **Back (PA-25, PB-18).** The first build of this wave closed a sheet on
  Back, but a second Back in a row left the app: Chromium skips a
  history entry a page adds without a touch. Back on Android now goes
  through a native callback that asks the page (`window.__daalBack`);
  no history entry is used there. Seen after the fix: QR sheet -> Back
  closes it -> Back goes to the relay list; "Add a person" sheet -> Back
  closes it. Tests: "Back answered natively (Android)"
  (backStack.test.ts), `BackAnswerTest` (JVM).
- **Migration V017** ran; relay, person and files intact. The backup
  card is on the relay list (backup itself not made yet: the recovery
  words are for the owner to see and write down, not for a test run).
- **PB-25** seen: the new-relay screen said "Daal will use the access
  key you already saved for "Test"" and Next worked with the box empty.
- **Killed setup (PA-8, PA-9, PA-18).** A second relay was started; once
  the server existed (167.233.235.190) the app was force-stopped.
  PA-18 answered: the setup helper died with the app (it was a child
  process and was gone after the stop). On reopening, the list said
  "Setup stopped before it finished. A server may be costing money -
  open it to see." The card named the server and the leftover one-time
  access key, said which costs money, and offered Finish / Delete.
  "Finish setting up on this server" ended with the relay live and the
  health check green about two minutes later. The account check then
  showed 4 things in use (two servers, two firewalls) and no leftovers:
  no second server was rented and the one-time key was gone.
- **Delete (PA-10, PA-14 without a reserved address).** "Remove" ->
  "Delete the server too" named the address on the button, reported
  cloud server, SSH key, firewall deleted and the relay removed, and the
  account check went back to 2 things in use.
- **Account check (PA-11)** seen three times with the right counts.
- Not seen: a reserved address being released (none was reserved), the
  Vultr path, restore on a second phone, receiving a per-person QR.

### To check on the phone

Never uninstall the app on the owner's phone to test a restore: an
uninstall deletes the operator database, which is the thing a backup
exists to protect, and an APK signed with the wrong key forces exactly
that uninstall (build with `release-keys/android-device-signing.jks` (2026-12-04: that path no longer exists; the key store is kept outside the project folder)).
Restore is tested on a SECOND phone, or on a test install that holds no
real relay. Steps marked (2) need that second phone or a wiped test
install; steps marked ($) touch a real account and bill a little; the
owner decides.

1. Build `libdaal_deploy.so` from this tree
   (`tools/build-deploy-android.sh`, `publisher/**` changed) and the APK
   with the device key. Without the new helper, Try again on a live
   relay's address and the named-server report say "update the app".
2. Back everywhere: on the per-person QR sheet (PA-25: the relay page
   stays), on every other sheet, on a delete confirmation (= cancel,
   nothing deleted), on a relay page (back to the list), on the words
   screen (asks before leaving), during a setup (stays, says wait), on
   a top-level tab (leaves the app as before). Also once while
   connected.
3. Make a backup, save to Downloads: the file is in Downloads, the list
   says when. Make one more in the same day: the screen names the newer
   file (PB-3). Send one to a messenger and dismiss the chooser: the
   list still says only this phone can manage the relays.
4. Time the "Making the backup" and restore steps (Argon2, expected
   1-3 s on a mid-range phone). Type the words back with Gboard in
   Persian layout: they are read as the English words.
5. Add a person: the list says the backup is out of date and offers a
   new one.
6. (2) On the second phone, freshly installed: pick the file from
   Downloads (and once from the messenger), wrong words, then the right
   words: the relays, the people and their files are there. Enter the
   helper address when asked; "Check now" says working.
7. (2) ($) On the second phone: add a person and hand over their file;
   it connects on their phone. Remove them; renew everyone's files after
   a rebuild.
8. (2) Feed the second phone a truncated copy, a file that is not a
   backup, and the same backup again over its now-restored relays: each
   says its own sentence; the last asks to replace and names the relays.
9. (2) ($) After the restore, make a new hosting key at the hosting
   company, delete the old one, enter the new one on the second phone:
   a mistyped key and a key from another account are refused with the
   old key kept; then on the FIRST phone the relay check can no longer
   reach the account or the management (whether that holds is exactly
   what PB-16 claims and nothing has shown yet).
10. ($) PA-1: on a relay that kept an address from an earlier try, Try
    again gives it back; the console shows it gone and the relay still
    running.
11. ($) PA-3: delete a relay's server in the hosting console and make a
    new one with the same name and labels by hand; delete the relay in
    Daal: it says another server carries the relay's name and deletes
    nothing until it is picked in "Check my hosting account".
12. PA-7: on an unfinished setup on the person's own server, delete from
    the relay list: it asks keep or delete; Keep leaves the server
    running.

## 19. An older phone (the spare phone, Android 12, three-button navigation), 2026-11-19

The owner's spare phone, empty, paired over Wi-Fi. First install of the
app on anything but the Samsung.

- [x] **OP-1. The engine never started.** "Daal could not start on this
  device": Android gave the app no HOME there, so the state directory
  fell through to /data/local/tmp/daal, which an app cannot write.
  The state directory is now $HOME/files/daal only when that is
  writable (unchanged for existing installs), otherwise the app's own
  files directory asked from Android; the temp directory is pointed at
  the app's cache directory when the default cannot be written. Seen
  fixed on the phone: the connection page shows "Add your file to get
  started". Tests: `writable_dir_tests` (the Android calls themselves
  can only be seen on a device).
- [x] **OP-2. The tab bar sat under Android's navigation buttons.** The
  page relied on CSS safe-area insets, which that web view reports as
  zero. The system bars and the keyboard are now taken off the web
  view's parent as padding on every device. Seen fixed on the Xperia.
  NOT yet seen on the Samsung (gesture navigation): check that the top
  and bottom spacing still look right and that the keyboard still
  leaves the focused field visible.
- [x] **OP-3. First-run screens were from an older design.** "You'll
  need a small VPS, an SSH key", "Read these four words to your contact"
  with no words, a "paste a source URL" box, and a trust question whose
  three buttons all did the same thing. Now: the first screen offers
  فارسی and English as its two buttons; then "Who are you?"; a person
  who wants to connect goes straight to the main screen (which asks for
  their file); a person who wants to help gets one page saying what it
  takes in plain words and lands on Publisher. Seen on the Xperia.
  Tests: `onboarding.test.tsx`.
- [ ] **OP-4. Wireless debugging on the Xperia switches itself off**
  after a while (Android does this when Wi-Fi drops). USB is plugged in
  but USB debugging is not authorised on it; the owner can allow it.
- [x] **OP-5. Cards, borders and tinted backgrounds were missing.** The
  Xperia's web view is version 103 (2022) and was never updated; in Iran
  many phones cannot update it. It drops `oklch()` and `color-mix()`,
  which the whole palette used. Every colour is now a plain sRGB value
  (tokens.css keeps the design value in a comment) and blends are
  computed by `design/mix.ts`. Seen fixed on the Xperia. Tests:
  `mix.test.ts`, including one that fails if a source file uses those
  functions again. Not yet compared on the Samsung: the colours are the
  same to the eye in the converted values, but look once.
- [ ] **OP-6. What is the oldest web view the app must work on?** 103
  works after OP-5. Android 10 and 11 phones that never updated may be
  on 74 to 90; nothing older than 103 has been tried.
- [x] **OP-7. "The engine died" in the rig, twice in a row: it had not.**
  2026-11-19 21:07 and 21:12, `./daal e2e quick`, world
  `tcp-reset-mid-handshake`, hysteria2 with a forged secret:
  `…engine.survived` red, "the process exited without a word on stderr".
  The rig's client gives up on a session it cannot carry by emitting an
  "error" event and leaving with status 1 at once. The driver learns of
  the refusal from the event and then asks whether the process died; on
  a busy machine the exit won that race and a correct refusal was
  reported as a crash. Fixed in the driver: the exit status is recorded
  (and printed in every crash signature), and status 1 after an "error"
  event is a refusal. A signal or the Go runtime's status 2 is still a
  death. Test: `TestAGivenUpSessionIsNotAnEngineDeath`. Twelve isolated
  runs of that world were clean before the fix, which is what pointed at
  load rather than at the engine.

## 20. After a restore: nobody comes back unasked (2026-11-19)

Branch `restore-gaps`. A backup is a snapshot: a person removed on the
old phone after it was made is still in the restored list, and a person
added after it is on the relay but not in the list. Before this, "Renew
everyone's files" quietly gave the first kind a fresh working file, and
nothing on the new phone could remove the second kind. Also here: the
words screens could be captured (PB-20), and a saved file could be
reported under a name Downloads did not use (PB-3).

Nothing in this section has been run on a phone.

### Built

- [x] **RG-1. A restore remembers that it has not been checked.** In the
  tree, not seen on a phone. The restore's own commit transaction marks
  every person not removed as "unchecked" (V018 `restore_unsettled`,
  per relay and per person). The table is per phone: never in a backup,
  never touched by the roll-forward, so an app kill after the commit
  keeps it. Tests: `a_kill_between_the_restore_commit_and_the_settling_keeps_the_marker`
  (killed before the commit: no marker; after: the marker, and renew
  still held).
- [x] **RG-2. The first relay read turns the gap into questions.** In
  the tree, not seen on a phone. People the relay knows are dropped from
  the marker; the rest become "ask". The health check settles from the
  users read it already makes, and counts them as `people_needing_answer`,
  not as "missing on the relay", so nothing invites a renew for them.
  Tests: `the_health_check_settles_who_the_relay_knows_and_does_not_count_the_question_as_missing`;
  UI "waiting people are a question, not "missing on the relay"" and
  "the shell already leaves the people it counts as waiting out of
  people_missing: never subtracted twice".
- [x] **RG-3. Nobody unanswered is created.** In the tree, not seen on a
  phone. Renew skips them as "needs your answer" (`needs_answer`,
  `restore_unanswered`), opens no firewall window when only they are
  left, and is never "all done" while anyone waits; repack and rotation
  refuse them (`E_RESTORE_UNANSWERED`). If anyone is still unchecked,
  renew reads the relay first and sends nothing when that read fails.
  Tests: `a_person_removed_after_the_backup_is_not_created_again_before_an_answer`,
  the rig-level `bk_after_a_restore_nobody_removed_since_the_backup_comes_back_and_a_newer_person_can_be_removed`
  (real daal-deploy, fake provider: relay users and management writes
  unchanged by the renew).
- [x] **RG-4. The person is asked by name, once.** In the tree, not seen
  on a phone. A card above People names each one: "Still should have
  access" (stored as keep; only then can renew create them, with a new
  file, and the card says their old file does not work yet) or "Was
  removed" (marked removed locally in the same transaction, the leftover
  file deleted, never created). The opposite answer later is refused
  (`E_RESTORE_ALREADY_ANSWERED`). After either answer the relay is
  checked again. Tests: `a_person_answered_as_removed_is_marked_removed_and_never_created`;
  UI "PB-1: the first check asks about Sara by name…" and "PB-1: "was
  removed" marks her removed and the relay is checked again".
- [x] **RG-5. An unreachable relay assumes nothing.** In the tree, not
  seen on a phone. Renew, repack, rotation and the relay-only removal
  all refuse; the markers stay unchecked; the card says the relay could
  not be checked and offers Check again. Tests:
  `an_unreachable_relay_after_a_restore_assumes_nothing`; UI "PB-1: a
  relay that cannot be asked…".
- [x] **RG-6. A person added after the restore is not a question.** In
  the tree, not seen on a phone. Test: `a_person_added_after_the_restore_is_not_a_question`.
- [x] **RG-7. People only the relay knows can be removed (PB-2).** In the
  tree, not seen on a phone. People lists each one as "Someone added
  from your other phone; this phone does not have their name", with the
  relay name under it and Remove access. The sheet names the relay user
  and says their file stops working and this cannot be undone from this
  phone; Back cancels it. `wizard_relay_only_revoke` goes through the
  existing signed `users-revoke --name` (no Go change) and refuses any
  name in this phone's list, removed ones included, and r0 or anything
  not `r<n>`. The names come from the health check's own users read
  (`RelayHealth.relay_only`, cached with the count), so opening the page
  reads the relay once. Tests: `a_relay_only_person_is_removed_by_name_and_a_listed_one_never`,
  `relay_names_are_read_strictly`, `relay_only_names_skip_the_book_and_the_everyone_file`,
  `after_restoring_an_older_backup_people_added_later_are_seen_and_their_names_skipped`,
  the `bk_after_a_restore…` rig test (only Kian leaves the relay; Bahar's
  and the removed Dara's names refused); UI "PB-2: …" (four mounted tests).
- [x] **RG-8. The words screens cannot be captured (PB-20).** In the
  tree, not seen on a phone. `platform_secure_screen {on}` sets or
  clears FLAG_SECURE through the daal-platform plugin (decision in
  `vpn/SecureScreen.kt`, applied on the UI thread in the same task; a
  no-op on desktop). `useSecureScreen` holds it while the words, the
  type-back, the check-words sheet and the restore words-entry are on
  screen; one app-wide count, one call at a time. Cleared when the
  plugin loads (an app kill) and once at page start (a reload). Tests:
  `SecureScreenTest` (JVM), UI "PB-20, the secure screen" (ten tests:
  mount/unmount, two holders, an error tearing the screen down, order of
  calls, a refused "on" sent again, the full backup and restore flows).
- [x] **RG-9. A saved file is named as Downloads stored it (PB-3).** In
  the tree, not seen on a phone. The generated MainActivity cannot carry
  it (gen/android is not tracked), so the plugin does the copy itself:
  `platform/DownloadsSaver.save` reads the stored DISPLAY_NAME back
  (`vpn/SavedName.kt`) and deletes the pending entry on failure. Backup,
  recovery key, `.sbpx` and shared `.sbp` all report that name; an older
  shell falls back to the asked name. Tests: `SavedNameTest` (JVM); UI
  "PB-3: a saved file is named as Downloads stored it…".
- [x] **RG-10. Gate.** `check-plumbing.mjs` was red on the finished
  tree: after the repair nothing in the UI called
  `wizard_relay_only_users`. The command is unregistered; the Rust
  function stays for the tests. `./daal test`, vitest, the JVM suite,
  `go vet` and every pre-push gate green; `./daal e2e full` green.

### Open

- [ ] **RG-11. Nothing above has run on a phone.** The new Kotlin
  (`DaalPlatformPlugin.secureScreen`, `DownloadsSaver`) is reached only
  on a device; `DownloadsSaver` is found over JNI from a worker thread,
  as the old MainActivity call is.
- [ ] **RG-12. The desktop shell is still not built here** (PB-23): the
  desktop no-op of `platform_secure_screen` and the plugin's model test
  have not been compiled. The Android target checks clean.
- [x] **RG-13. `tools/patch-android-mainactivity.sh` still writes
  `saveToDownloads`.** Only the fallback uses it; drop it once no older
  build is installed. *(2026-12-11, wave 7 L1: dropped from the patch,
  its keep rule and the Rust fallback.)*
- [ ] **RG-14. Right after a restore the relay address is empty**, so
  the first check fails with "address missing" until the address step
  is done. The card says the relay could not be checked; whether it
  leads the person to the address step plainly enough needs a look on
  the phone.
- [ ] **RG-15. `libdaal_deploy.so` was not rebuilt.** No file under
  `publisher/**` changed in this wave, so the phone's copy does not need
  it for this; the APK does need rebuilding (shell, plugin and UI).

### To check on the phones

The main phone holds the real relay; the spare one can be wiped.

1. On the main phone: add a test person "A", make a backup, then remove
   "A" and add "B". Move the backup to the spare phone (wiped) and
   restore it there with the words.
2. On the spare phone: set the relay address, open the relay page.
   Expect a question naming "A", no "Renew everyone's files" invitation
   for them, and under People "Someone added from your other phone…"
   for "B".
3. Press "Renew everyone's files" before answering: "A" is listed as
   needing your answer and gets no file; the result is not "all done".
4. Answer "Was removed" for "A": they show as removed, and a second
   renew does not create them. (Optionally repeat with "Still should
   have access" on another person: renew then makes a new file.)
5. Remove "B" from People: the sheet names the relay user; after
   confirming, "B" leaves the list and their file stops connecting.
6. On the backup words, the type-back and the restore words-entry
   screens: a screenshot is refused, a screen recording shows black,
   and the recent-apps thumbnail is blank. Elsewhere, screenshots work.
   Kill the app on the words screen and reopen: screenshots work.
7. Save two backups within the same minute: the second "Saved as …"
   line names the "(1)" file Downloads really holds.

## 21. Farsi that reads as Farsi (2026-11-19)

The owner read the app in Farsi on a phone: "Translation is not natural",
with «ضربه بزنید» as the example. The text was grammatical but read as
translated English, and it mixed words (نشانی/آدرس, تلفن/گوشی,
پاک کردن/حذف, three names for one mode).

- [x] **FA-1. A full pass over every Farsi string.** 1,852 strings read,
  900 rewritten from the meaning, against a written style guide (plain
  product Persian, short sentences, a fixed word list, calques to
  remove, placeholders and Latin tokens untouched). Short labels were
  done first so that longer texts quote buttons by their final names.
  The pass also restored sentences the Farsi had dropped (the
  wipe-everything warning had lost "this cannot be undone") and removed
  informal «تو» forms. Seen on the Xperia: connection, network and
  first-run screens. Checked by script: every placeholder and line break
  kept; none of the replaced words left.
- [x] **FA-2. Persian labels were letter-spaced**, which pulls a joined
  script apart («عیب‌یابی» read as separate letters). No tracking on any
  text when the page is right-to-left. Test in `mix.test.ts`. Not yet
  seen on a phone.
- [ ] **FA-3. The owner has not read the new text yet.** It is their
  language: anything they mark goes into the style guide, not only into
  the one string.
- [ ] **FA-4. (Done from this list: Provider is now Publisher in the two cooldown labels; the monthly cost reads "about 5 to 8 euros" in all three places, which is what the hosting company listed on 2026-11-19.) English that the pass found unclear or wrong** (the Farsi
  follows the intended meaning where it was clear): "Provider revoked" /
  "Provider key changed" should say Publisher; "Access key" is used for
  both the hosting key and a one-time SSH key; the monthly cost is given
  as 4 to 5, 5 and 5 to 7 euros in three places; "costs you nothing"
  on rebuild confirmations means nobody loses a file, not money;
  developer wording visible to people ("Harness preview", "Stats
  (redacted)", "rate-limited", "duress shield", "login keyring",
  "sockets"); sentences split around a number
  (`status_valid_pre`/`_post`) that Persian word order cannot follow.
- [x] **FA-5. (Done 2026-11-20: Vazirmatn 33.0.3, the variable build, 111 KB, SIL OFL, in client-ui/src/assets/fonts/vazirmatn/ with its licence; it leads every font stack and covers only Arabic-script characters.) No Persian font was shipped.** The page asks for Vazirmatn
  and falls back to whatever the phone has. It looked fine on the
  Xperia; an old phone with a poor system font would not.
- The style guide is `docs/style/farsi.md`: every change that writes
  Farsi follows it.
- [x] **FA-6. An app that STARTS in Farsi laid its rows out
  left-to-right** (Settings: text on the left, the switch on the wrong
  side), while switching the language live looked right. The provider
  that tells rows the direction began listening after the direction had
  already been set at start. It now reads the direction once when it
  starts listening. Seen broken on the Xperia; the fix is to be looked
  at there.

## 22. Before a person inside can be asked to try it (2026-11-19)

Stage 5 is a pilot with real people inside Iran. Everything so far was
run from one home network outside, on two phones, and on simulated
censored networks. These are the things between here and asking someone
inside to install the app. None is started unless marked.

- [ ] **FP-1. How the app itself reaches the person.** There is no plan
  written anywhere. The signed file reaches them by messenger, QR or
  text; the app must reach them too, where the store is unreliable and
  links are blocked. To decide with the owner: which file is handed over
  (see FP-2), by which ways (a messenger attachment, phone to phone by
  Bluetooth or Nearby Share, a memory card), and how the person can tell
  the file is the real one (a short fingerprint the publisher reads out,
  as the app already does for a publisher's key).
- [ ] **FP-2. The app file is 108 MB.** The build is one "universal"
  file carrying four processor types. An arm64-only build of the same
  tree is 41 MB (measured 2026-11-19, signed with the same key) and
  covers nearly every phone from the last eight years; a 32-bit ARM one
  covers the rest. To do: produce the per-processor files in the release
  step, name them so that the right one is obvious, and say in the
  hand-over instructions which to send. Within arm64 the engine library
  is 40 MB of the unpacked size: what in it can go (families that are
  frozen) is a second step.
- [ ] **FP-3. The phones the app has run on: two.** A Samsung S25 and a
  Sony Xperia with Android 12 and a web view from 2022. The second one
  found three faults that the first hid (section 19). Unknown: Android
  10 and 11, a web view older than 103, Xiaomi and Huawei battery
  managers killing the tunnel service, a phone with little free storage.
- [ ] **FP-4. Still unseen on any phone** (code and tests exist): a
  backup made and restored on a second phone, the question about people
  removed since the backup, removing a person the phone does not know,
  the screens that must not be captured, receiving one person's file by
  QR, a move to a faster route, the notice when the network is down.
  The first five need the owner's own hands for one step each (the
  recovery words are theirs to see).
- [ ] **FP-5. Nothing has been tried from inside Iran.** The simulated
  networks say what the engine does when a route is blocked in the ways
  we modelled. They cannot say which routes are blocked today, on which
  operator, at which hour. The first field session should only observe:
  one person, one relay, the diagnostics file sent back, nothing
  depending on it.
- [ ] **FP-6. One relay, one hosting company, one data centre.** Every
  file handed out so far points at one address. Vultr is written and has
  no end-to-end test (PA-19). A pilot should not start with a single
  address that one block can end.
- [ ] **FP-7. What the person inside is told.** There is no one-page
  instruction in Farsi for the recipient (install, add the file, press
  once, what the words on the screen mean, what to send back when it
  fails) and none for the publisher. The app's own text is now readable
  (section 21); the page that travels with the file does not exist.
- [ ] **FP-8. The hosting key that set up the test relay** was pasted
  during early tests and should be replaced at the hosting company
  before anything real depends on it (the owner's decision: at the very
  end).

## 23. A phone's state must never move without its data (2026-11-20)

- [x] **SD-1. The Samsung opened empty after an update, relay and file
  gone from view.** Earlier Android builds chose the state directory from
  $HOME, then the platform data directory, then $TMPDIR; on the Samsung
  the last one won, and Android points $TMPDIR at the app's CACHE
  directory. So the relay's signing key and the operator database lived
  in a directory Android may empty when storage runs low. The fix for
  phones with no usable $HOME (OP-1, 2026-11-19) chose the app's files
  directory, and the Samsung started with an empty one. Nothing was lost.
  Now, at start, if the chosen directory is not yet marked as this
  install's state home, the most recently used earlier directory that
  holds state (cache, $TMPDIR, $HOME/.local/share, $XDG_DATA_HOME) is
  renamed into place; a directory that stood there is renamed aside,
  never deleted; the chosen one is then marked. Seen on the Samsung:
  "state moved from …/cache/daal to …/files/daal", relay "Test" live,
  hosting key and relay key readable, the imported file back. The relay's
  own files looked missing ("their file is missing on this device"): the
  staging directory was still worked out from $TMPDIR, and the database
  stores absolute paths into it. On Android staging now lives inside the
  state directory, and at start stored paths that point at an old staging
  place are rewritten when the file exists under the new one. Only a
  directory with the operator database is ever adopted, so a cache that
  holds nothing but staged files never replaces real state. Tests:
  `adopt_tests` (daal-wizard), `moved_path_tests` (operator_db).
- [ ] **SD-2. An update must be tried on a phone that holds real state
  before it reaches anyone.** The release check list should include: the
  previous release installed with a relay and a file, then the new one
  over it, then the relay page opens live. The rig cannot see this.
- [ ] **SD-3. Nobody had a backup.** The owner's relay keys existed in
  one place, a cache directory. Prompt for the first backup as soon as a
  relay is live, not only on the relay list.


## 24. The redesign: what was built, and what is left (2026-11-20)

The UI wave rebuilt every screen to `build/ux/spec/spec.md` (audit:
`build/ux/spec/audit.md`) in seven lanes (primitives, recipient,
publisher, settings + status + shells, Android, integration, repair) on
branch `ux-refine`. Captures: `build/ux/after/` (134 harness scenarios ×
phone / phone-Farsi / desktop, montages in `build/ux/after/montage/`),
acceptance against spec F: `build/ux/after/acceptance.md`, one-page
before/after for the owner: `build/ux/after/SUMMARY.md`.

**Gate, 2026-11-20 (nothing committed yet).** `npm run typecheck` clean;
`npx vitest run` 56 files / 938 tests green; `tools/test-android-jvm.sh`
113 green; the pre-push static and node gates green
(check-hardcoded-strings, -diagnostics-redaction, -tokens, -phase,
-deploy-so-manifest, -engine-so-manifest, check-plumbing,
-family-maturity, -creds-mirror, -toolbox-profiles, -rotation-ladder,
-qr-send 45/45); `npm run build` green; `./daal test` "all suites
green". `./daal e2e` was not run (the push hook runs it). The Tauri crate
passes `cargo check --target aarch64-linux-android --lib`; its desktop
build cannot run on this laptop (no GTK/pango dev packages), so
`opened.rs` was compiled and its 5 tests run as a stubbed copy outside
the crate. The gate also moved `log` from the Android-only dependencies
of `src-tauri/Cargo.toml` to every platform: `build_wizard_ctx` calls
`log::warn!` on desktop since `3f1b72d`, which a desktop build would
have refused.

### Built: in the tree, not seen on a phone

Every item below passes its tests and was looked at in the browser
harness at 390 px (English and Farsi) and 1280 px. None has been on a
real phone yet; that is UX-19.

- [x] **UX-1. Primitives.** New `Icon` set (directional icons mirror in
  RTL), `Badge`, `OverflowMenu` (popover on desktop, sheet on phone),
  `MenuSheet`, `Disclosure`, `EmptyState`, `StateIcon`, `PageHeader`,
  `Toast` (one at a time), `ProgressRing`, `Avatar`; 44 px targets
  everywhere (Segmented, Toggle, Input, rows); no uppercase or
  letter-spacing; logical properties only; `lib/format.ts` for dates and
  "2 hours ago" in both languages; `lib/devMode.ts` (developer mode, seven
  taps on the version line). Test: `primitives.test.tsx`, `format.test`,
  `devMode.test`.
- [x] **UX-2. First run.** A language tap goes straight on; then two
  cards, "For me" / "For my family". Test: `onboarding.test`.
- [x] **UX-3. Home.** The bird, one headline, at most one line, at most
  one button, badges (Manual, Lifeline, Slow); every engine word (why this
  route, pointer rotation, health bars, throughput) is behind developer
  mode; failure is "Couldn't connect" + "Try again" + a Details fold;
  "No internet" has no fold; the desktop side panel only when connected
  or failed; notices are one row each. Way chooser and recovery are
  sheets. Test: `mainScreen.test` (every failure line ≤ 60 characters),
  `AutoUi.test`, `MeasuredUi.test`, `PageNotices.test`.
- [x] **UX-4. Adding a file.** One sheet, three rows (Choose a file,
  Paste text, Scan a code), no tabs, no Preview or Import button: a Daal
  file goes on by itself; a web address or proxy link waits for "Add".
  The trust question replaces the sheet: two answers, words in the UI
  language first, "Use this file only" under a fold. Results: File added
  (Connect / Not now), partial, refused (one Close), key changed. Test:
  `AddSheet.test` (22).
- [x] **UX-5. "Open with Daal" / "Share to Daal" (spec G.1).**
  `take_opened_file` and the `daal://opened-file` event (Rust
  `opened.rs`, Kotlin `OpenedFiles.kt` / `OpenedIntent.kt`); only
  `content://` from another app, never `file://` or Daal's own provider,
  4 MiB cap; shared text that holds a Daal file becomes that file, other
  text is emptied at once and refused by name. On launch the file opens
  on Home straight at the trust step; while Daal runs in Publisher or
  Settings a toast offers it; a second file waits for the first sheet.
  Test: `OpenedIntentTest` (JVM), `opened.rs` tests,
  `openedFile.test.tsx`, `settingsLane.test`.
- [x] **UX-6. "Send address" (spec G.2).** `share_text` opens the Android
  share sheet; on desktop it copies. My Daal address is made on open,
  grouped `daal1 xxxx …`, with Send (Android) and Copy. Test:
  `myAddress.test.tsx`.
- [x] **UX-7. Files tab** (was Network). One row per file: state icon,
  name, "Updated 3 minutes ago", "In use"; a sheet per file with Connect,
  Check for updates, Stop checking, Remove (with the true consequence:
  its ways go too). Per-route controls are developer mode. Test:
  `networkRows.test`.
- [x] **UX-8. Settings.** Six rows on a phone with no scroll: Status,
  Language, Theme, Help family connect, Advanced, Erase. Advanced holds
  connection mode, the address card and subscriptions; developer tools
  appear only in developer mode. Erase is a sheet with the typed word
  («پاک» in Farsi, "erase" also accepted) and a 5 s hold that fires once.
  Test: `settingsLane.test` (32).
- [x] **UX-9. Status** (was Diagnostics). At most four summary rows, one
  "Copy a report for my helper" button with a toast either way, a helper
  fold with names not ids; JSON and probes only in developer mode.
- [x] **UX-10. Shells.** Phone: Connection, Files, (Publisher), Settings.
  Desktop: a 220 px sidebar with three or four items, Ctrl/⌘+1..n, a quiet
  "Erase Daal…" row instead of the red Panic wipe button, a status strip
  with one badge, "Daal stopped working" only when it did. Tablet: rail.
- [x] **UX-11. Publisher list and relay page.** One relay opens directly;
  none shows an empty state ("About €5–8 a month", Start, Restore). The
  relay page is one health card (only failing checks, the hedge always
  shown), People as rows with a send icon and ⋯, Everyone as a row,
  Details and Danger zone folded. Sending is one sheet: Send with an app,
  Save, Show QR code, Copy as text. `window.confirm` is gone from the
  publisher. Test: `redesign.test.tsx`, `relayPage.test`,
  `backRendered.test`.
- [x] **UX-12. Wizard, backup, restore.** *2026-12-04: "Hetzner only (no
  Coming soon)" is out of date. Since `ec89f92` the wizard opens on a
  provider choice: Hetzner can be chosen, and Vultr, DigitalOcean, Linode
  and self-hosted are shown dimmed and cannot be chosen
  (`PublisherWizard.tsx`, `available: false`). Hetzner rents in one
  location only (`REGION_MAP`: `fsn1`).* Three steps; Hetzner only (no
  "Coming soon"); cost line first; the build log behind Details; the
  done screen waits for "Add the first person". Backup and restore keep
  every MUST KEEP line; restore dates are local dates. Test:
  `backupWave.test`, `backupFlows.test`, `restoreSettle.test`.
- [x] **UX-13. Farsi throughout.** Every new or changed string follows
  `docs/style/farsi.md`; Persian digits and dates in prose; mixed-direction
  lines isolated (the "No internet" line, server addresses); words in a
  grid so none is left alone on a line.
- [x] **UX-14. Harness.** Every old scenario opens its own screen again,
  29 new scenarios, `harness/scenarios.test.ts` checks every target id
  and key exists; `build/ux/capture-all.mjs` captures and logs visible
  text, buttons, scroll and console errors per shot.

### Open

- [ ] **UX-15. "Share to Daal" puts Daal in every text share sheet.**
  `tools/patch-android-manifest.sh` registers SEND text/plain and
  VIEW/SEND application/octet-stream. So the Daal name and icon show up
  whenever the person shares any text, and as an "Open with" choice for
  any untyped file. For someone whose phone may be looked at, that makes
  the app much easier to notice. It needs a product decision. Options:
  keep VIEW `.sbp`/`.sbpx` (pathPattern) and SEND octet-stream, and drop
  SEND text/plain or gate it behind an activity-alias that a Settings
  switch turns on; or accept it and say so on the Settings page.
- [ ] **UX-16. Opened files stay staged after use.** A `.sbp`/`.sbpx`
  handed to Daal (and the file decoded from shared text) stays in
  `<staging>/opened/` until the next launch or a panic wipe. Shared text
  that is not a Daal file is now emptied at once (`opened.rs`
  `finish_staged`), but the Daal files themselves are not removed after
  import. This needs a small command (`release_opened_file(path)`) that
  the page calls when the add sheet closes.
- [ ] **UX-17. "This phone" on a computer: the rest of the publisher
  strings.** The health hedge, "Working, as far as…", the access-key line
  and the restore link now say "this computer" on a computer
  (`useDeviceT`, `<key>_desktop`). About 40 other `pub.*` strings still
  say "this phone" (backup, restore, account check, people). Go through
  them with the same `_desktop` variants.
- [ ] **UX-18. The rotate-address and rotate-way sheets.** They have no
  harness scenario and were not looked at in Farsi at 390 px
  (`pub.danger.address.*`, `pub.danger.rebuild.*`); their confirm bodies
  (AddressSwap, RelayRebuild, rotate disguise) are not yet "one
  consequence line + Details" (audit H-30).
- [~] **UX-19. Nothing of this wave has been on a phone.** *Stale title
  (checked 2026-12-04): the redesign has run on both phones since
  2026-11-20 (see the commit notes of `f425507` and `50400f8` for the
  Samsung, `896f730` for the Sony, `9ea6ef5`).
  What is not recorded is the list below, above all Telegram and
  WhatsApp "Open with" and "Share"; that is queue step 7 in
  `docs/backlog-finish.md`. The original entry follows.* Build the APK
  (signed with `release-keys/android-device-signing.jks` (2026-12-04: that path no longer exists; the key store is kept outside the project folder)), install on the
  spare Sony first, then: Home in every state, add a file three ways,
  Telegram and WhatsApp "Open with" and "Share" (VIEW and SEND), a second
  file while Daal runs, reopening from recents (no double offer), "Send
  address" share sheet, the 5 s erase hold, the publisher send sheet, and
  the whole set in Farsi on the old phone.
- [ ] **UX-20. The desktop shell was not built.** This laptop has no
  GTK/pango dev packages, so `src-tauri` was only checked for Android.
  Build the desktop app once (Linux or Windows) before a release; check
  that a `.sbp` given on the command line opens on Home and that "Copy"
  of the address works through `wl-copy` / `xclip` / PowerShell.
- [ ] **UX-21. Desktop "Open with".** Desktop has no file association
  (`tauri.conf.json` `fileAssociations`) and no single-instance
  hand-over, so the event never fires there; only the first launch's
  command line is read.
- [ ] **UX-22. A publisher sharing a `daal1…` address to Daal** arrives
  as a refused `.txt`. It could open "Add a person" with the address
  filled in; the page has no command to read a staged text today.
- [ ] **UX-23. Harness fixture: 8 + 8 check words.** The real fingerprint
  has 4 English and 4 Persian words (spec 0.2). The fixture
  (`publisherFake.ts` `WORDS_EN`/`WORDS_FA`) still has 8 + 8, so the
  trust captures show two rows of chips where a phone shows one. Also:
  the trust prompt's thumbnail is drawn from the hex fingerprint in the
  harness; `pub-wizard-3-add-first` opens a relay titled "#1" (the fake
  has no relay after a build).
- [x] **UX-24. Farsi quotes of UI labels.** *Resolved (checked
  2026-12-04): the button now reads «لغو و حذف» (`pub.setup.cancel.delete`,
  `client-shared/i18n/d2-extra.fa.json:1085`), the same words the
  `pub.setup.cancel.body.*` strings quote.* The fa strings that quote a
  label (`«…»`) were checked against the current labels for Add my file,
  My Daal address, Files, People, Send with an app, Replace the file,
  Give a new file and Publish now. `pub.setup.cancel.body.*` quotes
  «لغو و حذف», while the button reads «لغو و حذف این رله»; decide whether
  to quote the full label.
- [ ] **UX-25. Desktop Farsi.** A `deskfa` capture pass exists
  (`node build/ux/capture-all.mjs --only deskfa …`) but only a few screens
  were captured. Run the whole set and look at the sidebar, the title bar
  and the publisher column in RTL.
- [ ] **UX-26. A failed erase says nothing.** If `panicWipe()` rejects,
  the sheet closes with no message (kept as before: a rejection usually
  means the engine is already gone). Principle A.8 asks for a line.
- [x] **UX-27. Light theme.** *Fixed in `ec89f92` (checked 2026-12-04):
  `client-ui/src/design/tokens.css:128` sets `--surface`, `--fg` and the
  rest under `:root[data-theme="light"]`, and a test holds them to
  `design/mix.ts`. The original entry follows.* `styles.tokens.css` overrides only the
  legacy colour names; `--surface`, `--fg` and the rest do not change in
  light mode, so "Light" is partly dark. Unchanged by this wave.
- [ ] **UX-28. Smaller leftovers.** The relay page has no "check these
  words" line in the send sheet (`pub.send.words`): no command returns the
  fingerprint words there. A partial import that leaves no usable way
  relies on the engine refusing it (`pack_has_no_credentials`).
  `shell/TitleBar.tsx` is dead code. With an unfinished second relay, S-1
  is 8 taps, not 7 (the list stays so "may cost money" is seen).

## 25. The real-relay walk on relay-v1.7.0 (2026-12-10)

Runbook 6.8 on a throwaway relay (RT-1.7.0, CPX02, Nuremberg) with a
standby address. The phones were the Samsung (operator) and the Sony
(recipient). New Test (a relay from before 1.7.0) was on the same phones.

**Fixed in PR #28.** Two relay files on one phone mixed the two relays.
Every pack numbers its routes r1..rN, and the phone stored them under the
bare id. The fix covers route ids per publisher, the one-time owner repair,
"Ask for a new file" for quarantined ways, the Replace step, and the
rotation signature check (which had never been checked before). The
known limits are in `core/trust/owner_repair.go`.

**Passed**
- Setup takes under 3 minutes, and the check words show.
- A connect on Reality, WebSocket TLS and Naive exits at the relay's address.
- Details: the certificate line is shown, and there is no "older relay
  software" line.
- Site name off and on.
- R24: the standby switch takes 30–95 s and gives a 26-character code.
- Step 15: DNS and GitHub show "On · Updated".
- R25 (after the fix): "Check for a new address" accepts the key for 3
  routes, and the phone connects with the file it had.
- R26: "Code accepted." The Sony already held the key, so a cold run on a
  phone without it is still owed.
- R30 (2026-12-11): the Cloudflare door on the real zone went "On" in
  about 5 minutes. After "Give a new file", the Sony's card has a fourth
  way, "WebSocket TLS · Cloudflare". "Connect only with this way" connects
  and exits at the relay's address. The phone's only HTTPS peer is a
  Cloudflare edge address (104.16.0.1), with no direct socket to the relay.
- Read one full note (2026-12-11), through the RT card's "Update test" on
  the Sony. The answer is "Your file is up to date.", with GitHub, Google
  and Other at "Works". "Works" means a note was opened and verified
  (`core/refresh/drill.go`). DNS says "Not tested here", and the screen
  does not say why. **Done 2026-12-11 (wave 7 L5r)** (WALK-DNS-why): the reason
  sits behind Details on the check's answer.
- Check the Sony picked up the site-name change: superseded. The Sony's
  RT file was made again (R30) after the site-name step.

**Still open from 6.8**
- Block the first address for one phone and see it recover by itself. The
  relay has no SSH, and a Hetzner firewall is per server (inbound rules
  match the source only), so it would block the standby too. This needs a
  block on the home router, or the phone on another network.
- Change the address on the same server and see the phones follow. Tried
  on 2026-12-11 with the owner's OK; it could not start (F18, F19) and
  nothing was rented. It needs relay-v1.7.1 and a fresh relay.
- Give the old address back once the card says it is safe (after the
  step above).
- A cold R26 (the code typed on a phone that does not hold the standby
  key). It can't be done on this relay: every file made now carries the
  standby, so it needs a file made before the standby is turned on.

**Findings (UI honesty and wording; none of them block)**
- F1. Relay health Details shows raw lines such as `limit:
  inside_country_unknown` and `udp_not_tested`.
  Done (wave 7 L3): no `limit:` lines; one raw line per address instead.
- F2. The new relay size defaults to CPX12 although CPX02 has the "Best
  value" badge.
  **Done 2026-12-11 (wave 7 L4)**: after the list loads, its cheapest
  (the one with the badge) is chosen unless the person picked a size or a
  resumed setup restored one that is still listed (`serverTypeChosen`;
  `wizardResume.test.tsx`).
- F3. The way list re-orders while it is open, so a tap lands on the wrong
  row. **Done 2026-12-11 (wave 7 L5r)**: the list keeps the order it opened with
  (`keepOrder` in `WayChooser.tsx`); new ways go at the end.
- F4. Way rows don't name their relay; two relays' ways look the same.
  **Done 2026-12-11 (wave 7 L5r)**: rows carry `relay_pack_id`; ways are grouped by pack and
  named by the relay's own name, "· 2" when two relays share one.
- F5. "Keep files working" shows the whole Google Apps Script URL, keys
  included.
  **Done 2026-12-11 (wave 7 L4)**: the endpoint row shows the host only for
  an Apps Script or key-carrying address, outside developer mode, and the
  last-publish detail lines are scrubbed the same way (`shownAddress`,
  `scrubAddresses`; `FreshnessPanel.test.tsx`).
- F6. It says "Google is the only update address." while GitHub and DNS
  are on.
  **Done 2026-12-11 (wave 7 L4)**: `FreshnessStatus.notes_ready` says a
  GitHub note carries the update; the line shows only when none does.
  `google_only` keeps its meaning for the recipients page and the floor.
  Review repair: only a GitHub note whose last write carried a document
  for the current pack counts (`addon_notes::note_carries_update`); a DNS
  note carries no document and a filler note none either.
- F7. A picked way applies only from the next connection.
- F8. After the switch, the standby toggle shows off while the row says
  "In use".
  Done (wave 7 L3): the switch shows on and cannot be turned off while in use.
- F9. The failed manual-way screen offers only "Automatic choice", with no
  retry of the chosen way. **Done 2026-12-11 (wave 7 L5r)**: the recovery sheet offers
  "Try this way again" when a way was picked.
- F10. The Publisher list says "Not checked" while each relay page says
  "Working".
  Done (wave 7 L3): the list shows the last result any screen had until its own check lands.
- F11. "Connect with this file" ignores a way pinned with "Use only this
  way". Check this again on the PR #28 build: the pin handling changed
  there.
- F12. The Server fold and the relay file time are not updated after the
  standby switch.
  Done (wave 7 L3): the page reads the relay and its files again after the switch.
- F13. "Hide behind Cloudflare" starts "Setting up…" at the first tap.
  There is no confirm step, although the row names a cost and the switch
  changes a real Cloudflare zone.
- F14. "Check for a new address" shows "Looking for a new address…" for
  about 12 s, then "No new address" for only 3.5 s (the toast default).
  That is easy to miss, and the walk writes nothing to the log. (First
  written as "says nothing"; that was wrong.) **Done 2026-12-11 (wave 7
  L5r)**: "No new address at {time}" stays 8 s, and each check writes
  one line, `relay address check: <outcome>` (`cmdlog::refresh_line`; not
  yet compiled, the Heavy step runs the desktop-core tests).
- F15. After the Cloudflare door goes "On", every person's row still says
  "Ready". Nothing tells the owner that files made before it lack the new
  way and that "Give a new file" is the only way to add it.
- F16. "Save to phone" gives back the stored file, byte for byte. Only
  "Give a new file" makes one with the new way, and that also stops the
  old file.
- F17 (resilience, the most important finding of the walk). When the Play
  Store updates Android System WebView, Android force-stops every app that
  uses it, Daal included. Exit-info on the Sony (Android 12, API 31),
  2026-12-11 01:02:28: reason=10, "stop com.google.android.webview due to
  installPackageLI". (The entry "stop org.daal.desktop due to
  installPackageLI" is from 2026-12-10 23:58, when the APK was installed,
  and is not this.) The tunnel goes down with the process, and nothing
  brings it back until the person opens the app: about six hours here. A
  harsher repro: connected, `am force-stop`, then at +5, +30 and +90 s no
  process and no VPN; the phone's traffic left from the home address. The VPN service runs in the app's main process, which
  also loads WebView (the plugin's `AndroidManifest.xml`). The service's
  system-start path (`DaalVpnService.onStartCommand`, the `else` branch)
  stops when the engine is not loaded, and the engine is loaded only by
  the activity. So even Android's "Always-on VPN" could not reconnect
  without the app's screen.

  Fix plan (read-only investigation, 2026-12-11; AOSP and repo evidence,
  not yet tried on a phone):
  - A (M), first. The service starts the engine itself through one
    once-per-process `ensureEngine` that `run()` (`src-tauri/src/lib.rs`)
    also uses. Without it, Always-on, a sticky restart and any receiver
    all end in "the engine cannot be asked". The same change closes two
    crash risks: a second Go `abi.Init` when the activity is recreated
    (it replaces the live Core under the tunnel), and `protect_trampoline`
    panicking via `ndk_context` after the activity's `onDestroy` (cache
    the JavaVM in `registerProtectCallback`). A system start skips the
    connect when `.use_vault` exists.
  - B (M). A saved "wanted connected" flag, cleared only by Stop,
    `onRevoke` and the person's Disconnect (not by `onDestroy`). A
    BOOT_COMPLETED / MY_PACKAGE_REPLACED receiver. A 15-minute watchdog
    job that restarts the tunnel or posts one "Daal is off" notification.
    This is the only app-side change that reaches the field case: on
    Android 12.0 the WebView kill is a dependent kill with no restart, but
    it leaves Daal's jobs in place.
  - D (S). Ask each family phone to turn on Always-on VPN. Offer "Block
    connections without VPN" as their own choice: it stops the leak during
    any gap, but cuts off domestic services while Daal is down.
  - C (L), deferred. Running the service in its own process avoids the
    WebView kill entirely, but moves the engine behind IPC, against the
    route store's single-process rule.
  - Nothing app-side survives a real force-stop (`am force-stop`,
    Settings > Force stop). To test B, reinstall the WebView APK
    (`pm install -r`), not `am force-stop`.

  *Done in code 2026-12-11 (wave 7 lane L1), not seen on a phone:*
  - A: `BootCell` in `daal-desktop-core/src/engine_boot.rs` loads and
    starts the engine once per process; `run()` and the new JNI
    `DaalCoreBridge.ensureEngine` share it, and every service start asks
    it first. Go `abi.InitOnce` keeps the running Core on a second
    `engine_init`. The JavaVM is cached for `protect_trampoline`. The
    vault profile is gone (owner), so there is no `.use_vault` case.
    `Engine::panic_wipe` marks the engine not ready, so a wiped engine
    is started again by the next `ensureEngine`.
  - B: `StayOn` (pure, JVM tables) decides; `StayOnStore` keeps the
    flag; `StayOnReceiver` (boot, update) and `StayOnJob` (15 min,
    persisted) restart via `ACTION_RESTORE` or post one "Off. Tap to
    connect." notification. An unattended first start keeps holding
    while searching can help and gives up on a give-up verdict; a
    reconnect during a session holds whatever the verdict, and a busy
    store (`store_unreadable`) is not a give-up verdict. When a tap
    could not connect (no VPN permission, or after a give-up) the
    notification says only "Off." and its tap opens Daal. A panic wipe
    forgets the flag, the job and the notification natively
    (`StayOnStore.forget`, plugin `stayOnForget`, called by the shell's
    `panic_wipe`; check-plumbing rule 6 checks plugin call names). The
    release script's `stay-on` manifest check covers the parts.
  - D, native half: `vpnStatus.always_on`, `openVpnSettings`,
    `openBatterySettings` (battery exemption, owner 2026-12-11). The
    screen half is lane L5's.
  - Left: compile on the Android target, and a phone (WebView
    reinstall on the Sony, Always-on, the battery dialog).

- F18 (resilience; relay, so relay-v1.7.1). A standby address stops
  answering on the box while Hetzner still has it attached. Seen
  2026-12-11 on both relays: RT-1.7.0 (made 2026-12-10; its standby
  91.98.99.138 worked that night for R24 to R26) and New Test (made
  2026-11-22; standby 49.12.115.59). On the standby, 443, 8444, 8445 and
  the management port all time out; on the main address all of them
  answer. Hetzner lists no server action since creation. Likely cause (not
  proven; the relay has no SSH): `daal-relay-mgmt` adds the standby with
  `ip addr add`, and systemd-networkd drops such "foreign" addresses
  whenever it restarts or reconfigures eth0, for example when an Ubuntu
  update restarts it. `cmd/daal-relay-mgmt/address.go` names this limit
  and says nothing on the box does that today; two boxes say otherwise.
  Nothing puts the address back before the next reboot, and nothing
  reports it. So a family whose main address is blocked fails over to a
  dead standby.

  Fix ideas: let networkd own the address with a drop-in that adds to
  netplan's generated unit (`/etc/systemd/network/10-netplan-eth0.network.d/`
  with an `[Address]` section). A `.network.d` drop-in extends the unit,
  unlike the `.network` file the code rejected because it would shadow it.
  Add a timer that re-applies the bound set and checks the address
  answers. To confirm first, on a fresh relay: which event drops it, and
  that the drop-in survives netplan regenerating its files.

  **Code done 2026-12-11 (wave 7 L2), for relay-v1.7.1**: a constant
  networkd drop-in `KeepConfiguration=static` (no `[Address]`: nothing to
  take out at unbind, no caller bytes in /etc), a 30 s keep loop in the
  service under addrMu (only adds records; not a timer, which could race
  unbind), and `bound_addresses` / `networkd_started_unix` on the signed
  `/identity` (never `/health`), mirrored in `mgmt.RelayIdentity`
  (`specs/relay-v1.7.1.md`). Severity is higher than written: after a
  standby promotion or an L3 move the dropped address is the one every
  phone dials. Left: the VM gate `test-rigs/networkd-keep-vm`, the
  release (tag, pin bump, APK), the publisher's health line (lane L3,
  with F19), and one throwaway Hetzner relay deleted straight after.

  **VM gate green 2026-12-11** (`test-rigs/networkd-keep-vm`, Ubuntu
  24.04 cloud image, systemd 255.4-1ubuntu8.18). The cause is proven: a
  networkd restart drops the foreign /32 (A1), and `unattended-upgrade`
  on the fresh image restarted networkd (E1). With relay-v1.7.1's binary
  the address survives a networkd restart, `networkctl reload` and
  `netplan apply` (B2) and the upgrade (E2); deleted by hand, the keep
  loop put it back in about 26 s with no address in its journal (C1-C3);
  `netplan generate` leaves the drop-in alone (D1); the time-sync wait is
  bounded to 90 s and not in boot (T0-T2). relay-v1.7.1 released and
  pinned 2026-12-12 (PR #33); the standby served after a switch on the
  walk (section 26).
- F19 (UI honesty). The publisher reaches a relay only at the record's
  current address (`rec.PublicIP`, `boxURL` in
  `publisher/deploy/mgmt/client.go`). After the R24 switch, that is the
  standby. With the standby dead (F18):
  - Relay health says "Not working", "Daal could not reach the relay"
    and "3 ways do not answer", although the relay serves on its main
    address.
  - A "Check your network address 92.34.5.244" card blames the owner's
    own address. That address is right: the firewall window was opened
    for it (`daal-eph-179979849-92.34.5.244-53287-…`, seen in Hetzner).
  - "Change the address" stops with E_HELPER_IP_STALE (the wrong code; its
    retry finds the same address) and "Daal could not reach the relay".
    Its safety check dials the dead standby, so it cannot start. Nothing
    was rented.

  Fix: try every address the record knows (main and standby) for
  management and health. Name the standby when it is the only one that is
  dead. Read a timeout as "can't reach", not E_HELPER_IP_STALE. Change the
  address through whichever address answers.
  Done 2026-12-11 (wave 7 L3), not yet seen on a phone: the helper tries
  the in-use address, then the others (standby, the server's own
  `server_ipv4`, the account's list) by a pinned handshake; a wrong
  certificate is refused, never given a token. Nothing answering is
  E_RELAY_UNREACHABLE, or E_HELPER_IP_STALE only when the data port answers
  and the management port does not. Health has one list per address and
  the card says "Address … does not answer." or "The standby address does
  not answer."; the standby is probed only on "Check now". Bind and unbind
  go through whichever address answers.
  Seen on the phone 2026-12-12 (section 26): health right; "Change the
  address" with the in-use address dead runs over its 15 s budget
  (F19-SWAP-OVER-BUDGET).
  Review repair (same day): "Check now" sends its own `probe_standby`
  flag (never derived from `force`, so the re-checks after a re-detected
  address, a key replace, a revoke or a rebuild leave the standby alone);
  the provider's address list is filtered against the standby; people
  calls (add, revoke, sign, renew) skip the standby by default and only
  bind, unbind, assign-fip, release and the standby flows may use it. A
  handshake that times out is tried again until the caller's own timeout
  (a firewall rule that applies late), and a live in-use address is never
  passed over for another one. A one-address record from before wave 7
  (a reserved address, no `server_ipv4`) asks the provider before the
  request. Another certificate on the address people dial is named on the
  card ("Another server answers on address …", not working).
- F20 (money). "Delete the server too" left the promoted standby address
  reserved and billing; the sheet said "Standby address: removed with the
  relay", called that address "Server", and showed the old keep sentence
  instead of the provider's error. Cause: the server delete did not wait
  for Hetzner's action, so the address delete ran once while still locked.
  Done 2026-12-11 (wave 7 L3), not yet seen on a phone: the delete waits
  (120 s), the address delete retries while locked (60 s) and gone counts
  as given back; the report carries the provider text; the standby line
  follows its own address (none for a promoted one); the sheet names the
  server by its own address and lists reserved addresses apart, with each
  provider error under Details. Device check left: delete a relay that
  switched to its standby and see nothing billing at Hetzner.
  Seen on the phone 2026-12-12 (section 26): nothing left at Hetzner.
  Review repair (same day): when another Daal server carries the relay's
  name (PA-3, nothing deleted) the standby's provisional "removed with the
  relay" line is dropped.

**Also found**
- AppVeyor fails on main as well as on PRs. It is not a required check,
  but it is red noise.
- The Persian strings added or cut down in PR #28 need Fable's re-read
  after Dec 15.

## 26. The real-relay walk on relay-v1.7.1 (2026-12-12)

Relay RT-1.7.1 (Hetzner fsn1, built from the app), relay-v1.7.1, APK
0.3.0-7a3d533 on both phones. Deleted from the app at the end; Hetzner
read empty afterwards (servers, floating and primary IPs, firewalls, SSH
keys, volumes, load balancers, networks, placement groups, certificates).

**Passed**
- Build about 4 min, cheapest size preselected (F2); four ways answer.
- F17 on the Sony: a WebView reinstall kills Daal and `StayOnJob` brings
  it back (origin RESTORE, up in about 1 s); an update over itself up in
  about 4 s; a reboot up about 27 s after boot; Disconnect removes the job
  and nothing comes back. F17-D: the Always-on notice and the battery line
  open the right screens and go away after.
- Standby on in about 2 min. Address change: new address rented in about
  6 s, sheet in under 30 s, all ports answer; "Old address … is the
  server's own." when the old one is the server's.
- Switch to standby in under 2 min; "People's apps were not told" (true:
  no update channel). F8 (toggle "In use", locked) and F12 (Server fold
  shows the address in use) pass.
- R35 AnyTLS only and Naive only connect; exit is the relay.
- F19, health with the in-use address unassigned at Hetzner: "Address …
  does not answer.", server and relay ticked, the server address listed
  as answering, no "Check your network address" card.
- F19, refusals before anything is rented: the address already in use
  ("The relay is already on this address"), and a kept address
  (E_ADDRESS_IS_KEPT).
- F20: the sheet lists every reserved address under "Also given back",
  none called Server, no "still costs money" line; server and both
  addresses gone at Hetzner within 10 s.
- Panic wipe while disconnected erases the data.

**Found** (new rows; P0 first)
- PANIC-WIPE-CRASH (P0, safety). Panic wipe while connected crashed the
  app and erased nothing (all files and ways still there). The service
  teardown calls `engine_clear_route` after `PanicWipe` has run
  `Shutdown()`; `mustCore()` panics (`core/abi/abi.go`), the process dies
  before or during `os.RemoveAll` (`core/abi/d2_summaries.go` PanicWipe).
  Fix ideas: exported teardown calls return an rc when there is no Core
  (or every export recovers); the platform stops the VPN and waits before
  the wipe; a wipe marker written first and finished on the next start, so
  a crash mid-wipe still ends wiped; a test that wipes while connected.
  Must be fixed before any family test.
  Done 2026-12-12 (wave 8 lane A), not yet seen on a phone: no engine
  export can stop the process any more (when the engine is not running a
  call returns rc -1; ClearRoute is a no-op with no Core), the shell
  closes its gate before the Go wipe, Android's vpnStop answers only after
  its teardown ran (or 4 s), and a `daal.wipe-pending` marker beside the
  state finishes a cut-off wipe at the next start. Phone row W7-1.
- F19-SWAP-OVER-BUDGET (resilience). With the in-use address dead,
  "Change the address" fails every time: "took 22s/23s, over the 15s
  budget", E_ADDRESS_MOVE_UNDONE. The undo is clean (the rented address was
  gone at Hetzner by t+40 s). With the in-use address back, the same tap
  succeeds. Cause: each management window tries the in-use address first
  and alone for up to 5 s (`locate`, `locateTimeout`,
  `publisher/deploy/mgmt/addresses.go`), and assign-fip opens at least two
  windows (capability probe, then bind), so about 10 s go to the dead
  address. The L3 rung fails exactly when it is needed. Fix ideas: keep
  the route found by the probe for the bind in the same run; skip the
  in-use-first try when the probe just saw it dead; a rig world with a
  dead in-use address.
  Done 2026-12-12 (wave 8 lane B), not yet seen on a phone: assign-fip
  runs probe, reserve, attach, bind, check and undo inside one firewall
  window with one locate (`mgmt.WithAddressFlow`), and address flows give
  the in-use address a 1.5 s head start plus one fresh 1.5 s try. Modelled
  8-12 s with the in-use address dead (was 28-34 s); the margin to 15 s is
  only 2-5 s, so the phone time decides. Phone row W7-2.
- WIPE-AFTER-CARD. After a good wipe the app shows the red "Daal did not
  start. Close Daal and open it again." card; clean only after a restart.
  Done 2026-12-12 (wave 8 lane A), not yet seen on a phone: after the wipe
  the shell reopens an empty operator database in place, resets custody
  and starts a fresh engine; the page is mounted anew (and the webview
  reloaded) and lands on Home. Phone rows W7-1 and W8-A3.
- COMPARE-ALWAYS-DIFFERS (F10). "Compare the list with the relay"
  compares relay user names (`recipient_list_remote`,
  `daal-wizard/src/recipient_book.rs`) with local addresses
  (`PublisherRecipientsPage.tsx` `onSync`), so it always says the lists
  differ, and shows that with a green check.
  Done 2026-12-12 (wave 8 lane C), not yet seen on a phone: the wizard
  compares relay user names on both sides (`RosterCompare`), `r0` (the
  file for everyone) is never a person, and a difference is an amber
  result that stays until closed. Phone row W7-3.
- COLD-CODE-WORDING (R26 cold). A file from before the standby cannot use
  a code (safe), but when other held files have standbys the answer is
  "The code does not match" instead of "Your file cannot use a code. Ask
  for a new file." (`core/abi/standby.go` acceptStandbyKey).
  Done 2026-12-12 (wave 8 lane A), not yet seen on a phone: a code that
  opens nothing while an older file without a standby is held now gets
  `no_match_or_no_standby`, one line naming both cases. Matching is
  unchanged (a code carries no mark of its file). Row W8-A4.
- REUSED-IP-ALIVE. Hetzner hands out old addresses again: this relay's
  standby was New Test's old standby, its new address RT-1.7.0's. The
  dead New Test file then shows "works here" on the Sony, because another
  relay answers there.
  Partly done 2026-12-12 (wave 8 lane A), not yet seen on a phone: the
  stale grade was the cause (the proof checks the pins, so another relay
  cannot pass it); "works here" now needs the latest check of a way on
  this network to have carried, else "Worked before" with no green. Left:
  REUSED-IP-ALIVE (rest) in the wave 8 subsection below. Row W8-A5.
- PERSON-READY-AFTER-CHANGE. After an address change the sheet says "1
  person needs a new file" but the person's row still says "Ready".
  Done 2026-12-12 (wave 8 lane C), not yet seen on a phone: each new
  person file gets a `<op>.<name>.sbpx.made.json` note (address, disguise,
  standby, whether it can follow); a row whose file names what the relay
  left and cannot follow shows "Needs a new file" and opens Give a new
  file. Files from older builds fall back to the L3 history. Row W8-C2.
- HELP-CHOOSE-BLIND. "Help me choose" says "Daal found no record of a
  failed connection." while health on the same page says the address does
  not answer.
  Done 2026-12-12 (wave 8 lane C), not yet seen on a phone: Help me choose
  reads the page's health check first (fresh, under 10 minutes, and about
  this record's address): dead in-use address gives "change the address",
  or "Switch to standby first." when the standby answers; failing ways
  give "change the disguise". Row W8-C3.
- BOUND-UNUSED-FIP. After the switch to standby, the earlier address
  stays attached ("bound", not checked) and billed; no card offers to give
  it back. (It was given back with the server.)
  Partly done 2026-12-12 (wave 8 lane C), not yet seen on a phone: a standby
  switch already lists the address it left as kept (A11); the give-back card
  was drawn only on the Relays list and now shows on the relay page too.
  Whether the walk's record wrote the kept entry at all is row W8-C4.
- Small: health took about 2.5 min to settle with a dead address; the red
  error under the address field stays after the field is cleared; "A new
  address costs money every month." also shows when an existing address
  ID is typed and on the failure sheet; "Write this address down." with
  two addresses listed.
  Done 2026-12-12, not yet seen on a phone: health (lane B) probes ports and
  ways at once and gives a dead address one more 5 s try, about 10-15 s a
  run; the address sheet (lane C) clears the field's red line on edit, shows
  the cost line only when Daal will rent, and says "Write these addresses
  down." for more than one. Rows W8-B2, W8-C5.
- Persian: «فقط همین راه» (`files.way.use_only`) and «اتصال فقط با این
  راه» (`files.way.use_only_now`) sit side by side on way rows; for Fable.
  Deferred: waits for Fable (back Dec 15); listed in
  `docs/fable-farsi-review.md`.

**Not run** (owner): a router block of the first address, Always-on on
and "Don't keep activities", R36 with Private DNS off, R37 voice call,
R16-R19 power off and on, P1 fresh-install consent, the Samsung on
mobile data. Not run: R33/R34 (Cronet after a disguise change).

### Wave 8 (2026-12-12)

Branch `wave8`: lanes A (wipe, code wording, works here), B (dead in-use
address timing) and C (relay page truth). In the tree; nothing below has
been seen on a phone. The Kotlin and src-tauri parts are proven only by
`cargo check` for aarch64-android and the JVM tests until the APK build.

**Decisions**
- Export guard: only "engine not running" (the errNotInitialized
  sentinel, or no Core) becomes rc -1; any other panic is raised again, so
  real bugs still show. `engine_version` and the one-line probes are exempt.
- The wipe order lives in `daal-desktop-core/src/wipe.rs` (testable without
  GTK); success means the state directory is gone, whatever the engine
  answered. The marker sits beside the state, holds fixed text and no
  secret; if a cut-off wipe cannot be finished at start, the operator
  database is not opened. `<state>.superseded-*` copies are wiped too.
- After a wipe Daal starts fresh in place (empty operator database, fresh
  custody, fresh engine) and lands on Home with no restart; language and
  theme are kept.
- COLD-CODE-WORDING: one line names both cases; matching is unchanged.
- REUSED-IP-ALIVE: a way that worked and whose latest check here failed
  reads "Worked before" (existing string); one sample still never moves the
  grade itself.
- F19: the 15 s budget is not raised. One firewall window for the whole
  assign-fip; address flows (assign, release, unassign, standby add/remove,
  undo) give the in-use address 1.5 s alone and one fresh 1.5 s try. People
  calls and health keep 5 s for that extra try (a false "does not answer"
  would show on the card).
- The standby add's "answers on the standby" check now names only the
  standby (it could fall back to another address through the provider).
- Compare: by relay user name, in Rust; a difference is a new amber "warn"
  result, not "fail".
- PERSON-READY-AFTER-CHANGE: a staging note beside each new `.sbpx`, no
  database migration; no note means no claim, except the L3-history
  fallback. A behind row opens Give a new file (re-key), not "make their
  file again".
- Help me choose: a fresh health check about this record wins over the
  recorded failures when it names a problem; with a dead in-use address and
  a standby that answers it says "Switch to standby first." with no rung
  (the brief named L3; owner to confirm).
- Address sheet: the cost line shows only when Daal will rent (field empty),
  so it shows again on a cleanly undone "Address not changed" sheet with an
  empty field, because the retry rents (owner to confirm this is what the
  walk meant).

**Left**
- APK build and phone re-walk: W7-1..W7-3 and the W8 rows in
  `docs/phone-checklist.md`. The F19 margin (about 2-5 s) is the first number
  to read.
- Persian drafts of this wave wait for Fable (`docs/fable-farsi-review.md`,
  "Wave 8").
- REUSED-IP-ALIVE (rest): a file not checked since its relay went away keeps
  its last word until something checks it. Option: a light, bounded
  background check of the files shown as "works here" when the network
  changes, proving through the outbound as now, only on unmetered networks.
  The identity side needs nothing: the proof checks the pins and relay keys
  are made per box.
- ADDRESS-FLOW-HEAD-START: 1.5 s (0.3 of the handshake timeout). On a lossy
  line one lost SYN can push a live in-use handshake past it, so the call
  goes over the server address more often. Allowed, pin still checked; a
  larger value (say 2.5 s) fits the budget. For the owner and Fable.
- PEOPLE-CALLS-DEAD-INUSE (resilience, small): with the in-use address dead,
  every people call (add, revoke, sign, renew, list, identity,
  rotate-credentials/tls, CDN door) still spends about 10 s on it
  (`publisher/deploy/mgmt/addresses.go` headStart/freshAttempt). Options: the
  address-flow timing, or remember which address answered last. Also: with no
  stored identity the wizard's L3 re-sign (`relay_identity.rs` ask_relay)
  opens one more window inside the 15 s budget, and a dead standby in the
  standby add's check fails only after the HTTP client's 30 s.
- HEALTH-SEQUENTIAL: the list page's automatic check and a "Check now"
  pressed during it still run one after the other
  (`client-ui/src/publisher/relayHealth.ts` checkSequentially), so the worst
  case is about 20-30 s of "Checking…".
- RIG-DEAD-INUSE (test): a worldbox world with the relay on a floating IP and
  the publisher's link dropping packets to it (a new driver hook; the censor
  sits only on the insider path today). Covered now by
  `publisher/deploy/mgmt/address_flow_test.go` at the real timeouts.
- PERSON-READY-AFTER-CHANGE follow-ups: the people-generation case is not
  checked per person (needs custody); the everyone-file row has no badge;
  the `.sbpx.made.json` note is not in publisher backups, so after a restore
  rows make no claim until the next new file; a failed repack leaves an old
  `.sbpx` showing Ready (older).
- BOUND-UNUSED-FIP: if the walk's Relays list showed no kept card either,
  the kept entry was never written; check that `standby promote` returned
  `prior_floating_ip_id` after an earlier address change. Health lists such
  an address as "bound" with no link to the kept list.
- Wipe, minor: an `ensure_engine` from another thread between the gate
  closing and Go's PanicWipe could re-init on the marked directory; the
  shell's next step removes it, so the end state is still wiped. The export
  guard covers panics on the export's own goroutine only. On desktop the OS
  keyring key outlives a wipe (blobs stay unopenable: the salt is new).
- `files.way.use_only` / `files.way.use_only_now` wording: for Fable.
- Shared `CARGO_TARGET_DIR` across worktrees can run a stale test binary
  built from another worktree; touch the crate's sources in the same
  `heavy.sh` call as `cargo test`.

### Wave 8 re-walk (2026-12-12, APK 0.3.0-df6cb7e, relay RT-W8)

Throwaway relay RT-W8 (relay-v1.7.1, fsn1) rented from the publisher
phone, Sony as the recipient. Relay deleted from the app afterwards
("Delete the server too"); Hetzner read back empty (servers, floating and
primary IPs, firewalls, SSH keys, volumes, load balancers, networks,
placement groups, certificates all 0).

**Passed**
- W7-1 (P0 PANIC-WIPE-CRASH): erase while connected wipes everything, no
  crash, lands on Home, no red card.
- W8-A2: erase while disconnected and with the VPN never started, both
  quick.
- W8-A3: a new file connects (0.2 s) in the same app session as the wipe.
- W8-A1: after a force-stop during the erase the next start was clean, but
  the kill landed after the wipe had finished both times; the marker path
  (finish a cut-off wipe at start) is proven only by the unit and e2e
  tests.
- W8-B1: Change the address with the in-use address alive, about 10 s from
  tap to "Address changed"; the new address answers 443/8444/8445.
- W7-2 (F19, the key number): in-use address unassigned at Hetzner, Change
  the address took about 11.5 s from tap to "Address changed" (budget 15 s,
  no over_budget). The new address answers on all three ports; the dead
  address was given back by itself; Hetzner afterwards held only the
  standby and the new address. One daal-eph window during the change.
- W8-B2: Check now with a dead in-use address settled in about 12 s:
  "Address … does not answer.", server and relay ticked, the three ways
  "no answer".
- W8-C2: after the change every person row showed amber "Needs a new file";
  tapping it opened Give a new file and the row turned Ready. After Switch
  to standby, rows added after the standby was on stayed Ready.
- W8-C3: all working: "The relay answers from this phone."; dead in-use
  address: "Address … does not answer. Switch to standby first."
- W8-C4: after Change the address then Switch to standby, the relay page
  and the Relays list both showed "Old address … still answers and costs
  money." with Give it back anyway.
- W8-B3 step 2 (give back): with the in-use address dead, Give it back
  anyway on the old address said "Given back." and the address was gone at
  Hetzner about 13 s after the tap. Standby add with the address alive
  worked when the relay was made.
- W8-C5: typing an ID hides the cost line. The delete sheet with a standby
  and a kept address lists both and says "Write these addresses down.";
  "Delete the server too" lists both as also given back.
- W8-A5: after the relay was deleted, Connect on the Sony tried all three
  ways and was cancelled; the file card says "Worked before" and no way row
  is green. (Note: the card already says "Worked before" right after a
  normal Disconnect with the relay alive; the signal bars stay green.)

**New finding: STANDBY-ID-AS-NEW (P2)**
Change the address, Details, Address ID = the relay's own standby id.
- The helper accepts it as the new address; bind-and-sign refuses ("the
  standby is the address recipients already dial"); the undo tries to give
  it back and the release guard refuses (E_ADDRESS_IN_USE). Hetzner is
  unchanged throughout, so nothing is lost.
- But the sheet says "Address not changed" with the red line "New address
  … still costs money. Remove it at your hosting company.", which tells the
  owner to delete their standby. The raw text also says "the record no
  longer names it", which is false.
- The relay page then shows "Unused address <standby> costs money. [Give
  it back]" (a `leaked_new` kept entry). Give it back is refused by the
  helper and the card turns to "… Kept. Your relay uses it."; the line went
  away after the page was reopened.
- Fix: refuse the standby id and the standby address up front in
  `rotate_execute`, as a field refusal like SAME_ADDRESS_REFUSAL; never
  write a kept entry for an id the release refused as the standby.
- Because the standby took this path, W8-C5 step 1 (a real kept ID: the
  red line clears when the field is cleared) is still not proven on a
  phone.

**Small notes**
- W8-C4: "Give each person a new file first." also shows when no file
  names the old address; it could be skipped then.
- After a change the Help card said "Daal found no record of a failed
  connection." (true, but not useful right after a move).
- Besides the one daal-eph window during a change, one or two short
  windows opened as the result showed (likely the page's health check);
  all were gone within about 3 s.

**Not run on this walk**
W7-3 (Compare), W8-A4 (cold code wording), the W8-B1 undo path, the W8-B3
standby switch with the in-use address dead (the switch was done with the
address alive), W8-C2 step 4 (a pack with refresh addresses).

**Owner decisions still open**: "Switch to standby first." with no rung
(seen on the phone now), and the cost line on a cleanly undone "Address
not changed" sheet.

### Wave 9 (2026-12-12)

Branch `wave9`: the fixes for the wave 8 re-walk. Gate on the tree:
daal-wizard 763 lib tests, `go test`/`vet`/`gofmt` clean in core and
publisher, client-ui build and 2132 vitest, check-screen-text,
check-hardcoded-strings, sync-i18n, `./daal test` green. The Kotlin
changes are first compiled by the APK build. Needs the engine .so and the
deploy helper .so rebuilt (no relay tag).

**Owner decisions (2026-12-12)**: "Switch to standby first." stays with no
rung, and the cost line stays on a cleanly undone "Address not changed"
sheet with an empty field ("it is ok").

**Done**
- STANDBY-ID-AS-NEW: Change the address refuses the relay's own standby
  (by id or address) before the hosting company is touched, with a new
  field refusal `E_ADDRESS_IS_STANDBY` ("That is this relay's standby
  address. Enter another."; the red line clears on edit). The deploy
  helper's assign-fip refuses the standby id too. The undo of a move whose
  new address is the relay's own (matched by floating-IP id) lists nothing
  and gives nothing back. The kept card hides entries that are the relay's
  current address or standby (by id; by address only when an id is
  missing), and the address count skips them. A refused give-back of any
  other address is still named as a leak (review A-IP-ONLY-MATCH: a match
  by address alone could hide a real leak).
- WORKED-BEFORE-AFTER-DISCONNECT: not a failed check (a check cut short by
  our own Disconnect records nothing; pinned by a new core test). After a
  Disconnect the page stopped trusting the grades because the VPN service
  was down. Now `vpn_status` carries `network_same` (the engine's last
  network equals the phone's current non-VPN network), and the grades stay
  while it holds. W8-A5 had passed for the same wrong reason; now a pass
  where nothing answered gives each route that carried here a "silent"
  mark (`silent_seq`): not a failure (no grade, count, streak, cooldown or
  connect order moves), but "Works here" is not said until it carries
  again. Signal bars turn grey beside any way state that is not green.
  On the Sony (d00e469) a deleted relay's card then said "Some failed
  here" above rows of "Worked before" and "Not tried here yet"; the card
  now says "Worked before" unless a way's grade here is failing.
- KEPT-CODE: the kept old-address card after a switch to a sealed standby
  says "Send the standby code to everyone first." (wait word `code`) when
  every live person's latest file reaches the in-use address, at least one
  only through the standby. Give it back stays behind the red "anyway"
  sheet; safe_to_release is unchanged.
- Help me choose right after a move: no change ("Daal found no record of a
  failed connection." is true; the post-move health check replaces it).
- Persian drafts for Fable: `pub.danger.address.field.fip_standby`,
  `pub.relays.kept.wait.code` (`docs/fable-farsi-review.md`, "Wave 9").

**Left**
- Phone rows W9-1..W9-4 in `docs/phone-checklist.md`, with the rows the
  re-walk did not run (W7-3, W8-A4, W8-B1 undo, W8-B3 switch with a dead
  in-use address, W8-C2 step 4, W8-C5 step 1 with a real kept id).
- A stale kept entry for the relay's own address is hidden, not deleted:
  it still counts in release_kept_address's still-billing list, and a
  rebuild's move_kept_to_left would turn it into a "left" address.
- A new address that has the standby's address under another id (the
  standby deleted in the console and its address handed out again) is
  named as a leak, which tells the owner to remove it. Fixing the record's
  standby id is its own item.
- The made note records what Daal made, not what the person installed:
  someone on an older file is told to use a code that matches nothing. The
  person rows' Ready makes the same assumption.
- The 'none' wait line never clears for any kept kind, even after everyone
  has a new file. Help me choose reads recorded failures not tied to this
  relay or to before/after a move.
- After a real network blip with an all-silent pass, ways that worked here
  read "Worked before" until one carries again (grade and order unchanged).
  Before the first connect in a process the 'proven' fallback still says
  "Worked before" (MP-16). The survey's silent results are not marked.
- `capsOf`/`linkOf` now exist in three Kotlin places; if they drift,
  `network_same` goes false (safe, the grades hide again).

### Wave 9 home session (2026-12-12, APK 0.3.0-3bc931e, relay RT-W9)

Throwaway relay RT-W9 (relay-v1.7.1, fsn1) rented from the publisher phone
with a standby address; Sony (Android 12) as the person's phone. The owner
allowed power off/on of RT-W9 through the Hetzner API for the outage rows.
Relay deleted from the app afterwards ("Delete the server too"); Hetzner
read back empty in every resource type.

**Passed**
- W9-1 (standby id refused as a new address, Hetzner untouched), W9-2 steps
  1-2 (grades kept after Disconnect), W7-3 (compare lists), the address
  change, W8-C2 steps 2-3, W8-C4 (kept card and give-back), W8-A4 (code
  errors), W8-C5 step 2 (delete sheet names both addresses), W7-1 again
  (erase while connected: clean first run, also after a force-stop).
- The standby code end to end: after the give-back of the moved-to address
  the Sony fell over to the standby by itself; a fresh connect uses it.
- R18, R33 (second try), R34, R36 (naive), R37 (Telegram voice and video).
- StayOn: a forced StayOnJob with no process starts the service and engine
  without the activity; Always-on starts Daal after a reboot (after the
  first unlock) and connects; the boot receiver does not start it twice.
- A power-cycled relay's standby answers 22 s after power-on (F18 not
  seen).

**Not run**: W9-2 step 3 and the mobile-data rows (the Sony has no SIM),
W9-4 step 2 (the relay had a file for everyone; checklist row reworded),
W8-C2 step 4 (would write to the owner's GitHub/Cloudflare), W8-C5 step 1
(no kept address left), the WebView-reinstall and router-block checks.

**Bugs, for wave 10** (most severe first)
- ACTIVITY-EXIT-KILLS-VPN / RECENTS-SWIPE-KILLS-VPN (critical): when the
  activity is destroyed (swiped away in Recents, or "Don't keep
  activities") the whole process exits cleanly (exit code 0) and the VPN
  goes down; Always-on does not bring it back. The exit is in the Tauri
  activity/runtime path after onDestroy, not in Daal's Kotlin. A family
  member who clears Recents loses the connection silently.
- RESTORE-BEFORE-NETWORK / RESTORE-NO-STANDBY: the StayOn restore pass
  starts before the engine has the network's facts, so the remembered
  `a:standby` is not tried first. It dials the given-back address, then the
  standby is refused as a side probe ("standby stop=hourly", 12 an hour per
  network, spent by the day's tests) -> all failed -> cool-down. Meanwhile
  the held TUN leaves the phone with no internet. A person's "Try again"
  during the cool-down tears down and turns stay-on off ("Try again in
  about 3 min."). The standby a person already proved here should not count
  against the side-probe allowance.
- BOOT-NOT-REMEMBERED-FIRST: the Always-on boot pass also tried the direct
  ways first and needed 41 s to reach the standby (a person's pass on the
  same network went to `a:standby` first, 190 ms).
- PINNED-WAY-NO-STANDBY: "Use only this way" dials only the file's own
  address and never the standby the code opened (the standby is a ladder
  variant only). Someone who pinned a way stays on a dead address.
- ONE-WAY-NO-END: that pinned attempt said "Connecting…" for 85 s+ with no
  failure line.
- DEAD-RELAY-3MIN (R19): a relay powered off under a connected phone is
  noticed only at the liveness check (3 min ± 25 %), though traffic fails
  at once. Failing traffic should trigger the check.
- FALLOVER-SAYS-CONNECTING (R19): the fall-over after a lost connection says
  "Connecting… Trying WebSocket TLS · 4 of 5", not "Reconnecting…".
- R16 slow and miscounted: a dead relay takes 92 s and 11 tries to end; the
  counter said "of 7". REALITY-45S-TIMEOUT: one Reality try to a dead
  address took 45 s.
- MGMT-LATE-AFTER-BOOT (R33): a disguise change 47 s after power-on fails
  with E_HELPER_IP_STALE, whose text blames this network's address; the
  management port was simply not up yet. Retry once after a short wait, and
  say "the relay is still starting" instead.
- STALE-PEOPLE-COUNT: the Change the address and rebuild sheets read the
  operator row's live count from before a person was added ("No people on
  this relay yet" with Sony1 listed). PublisherRecipientsPage should pass
  its own liveRecipientCount to AddressSwap and RelayRebuild.
- SEND-NEW-FILE-SKIPS-CHOICES: "Send the new file" and "Replace and send"
  open Android's share sheet at once; the row's send icon opens Daal's
  sheet (Share / QR / Copy / Save to phone). The family-safe choices are
  skipped on the most used path.

**Notes**
- EVERYONE-ROW-NO-MARK: after an address change the sheet says the file for
  everyone needs replacing, but its row shows no mark.
- KEPT-LINE-VS-READY: "Give each person a new file first." while every
  person row is Ready; the reason (the file for everyone, holders unknown)
  is not said.
- HOME-WORKED-BEFORE-GREEN: Home's way list shows a deleted relay's ways as
  "Worked before" with green score bars; two "WebSocket TLS" rows with no
  file name to tell them apart.
- After R16 the WS row stayed "Worked before" (grey) while it had failed too.
  A Reality way that failed once at a dead address stays red though it
  answers on the standby (the ladder does not retry it once another way
  carries).
- While a person's pass runs the TUN is held, so other apps have no
  internet for the whole pass (92 s in R16). The screen says so.
- Importing a new file for the same relay resets the way history
  (reason=another_server when the file names a different address) and the
  running session keeps showing "In use" until Disconnect.
- The first "Hold to erase" right after typing did nothing; the second
  worked.

### Wave 10 walk (2026-12-12/13, APK 0.3.0-afb4c3e, relay RT-W10)

Throwaway relay RT-W10 (relay-v1.7.1, fsn1, standby on) rented from the
publisher phone; the Sony as the person's phone, both on the wave 10 APK
(the publisher phone kept its data and accounts). The owner allowed power
off/on and address removal on RT-W10 through the Hetzner API. Relay deleted
from the app afterwards ("Delete the server too", standby given back);
Hetzner read back empty in every resource type.

**Passed**
- ACTIVITY-EXIT-KILLS-VPN (critical): swiping Daal away in Recents while
  connected keeps the process and the VPN; the StayOn soon check runs and
  finds it up. Reopening attaches the page to the running app (Connected,
  same way) and Disconnect from it works. (With no VPN Android itself
  kills the cached process: expected.)
- DEAD-RELAY-3MIN (R19): relay powered off under a connected phone; the
  stall check fired ~20 s after the first stalled flow (was 3 min).
  FALLOVER-SAYS-CONNECTING: the screen says "Reconnecting…".
  REALITY-45S: a Reality try to the dead address ends in 5 s.
- MGMT-LATE-AFTER-BOOT: Change the disguise 60 s after power-on worked
  first time, no stray firewall rule left.
- STALE-PEOPLE-COUNT: disguise and address sheets say "1 person" right
  after the person was added. EVERYONE-ROW-NO-MARK: the file-for-everyone
  row shows "Needs a new file" after an address change.
- SEND-NEW-FILE-SKIPS-CHOICES: "Send their file" and "Send the new file"
  open Daal's sheet (Share / QR / Copy / Save to phone).
- Kept line after a switch: "Old address … still answers and costs
  money." / "Replace the file for everyone first." / Give it back anyway.
  The give-back unassigned and deleted the address (Hetzner read back).
- The standby code on the Sony: "Code accepted."; the next pass reached
  r1 on the standby (310 ms). A person's Connect then tries the standby
  first and alone (280 ms).
- PINNED-WAY-NO-STANDBY / ONE-WAY-NO-END: "Use only this way" on a way
  that carried on the standby goes there at once (0.4 s); on a way that
  never did, 5 s on the dead address, then the standby (5.4 s in all).
- Home and file sheet: a way that is not green has grey bars.

**Not run**: the forced StayOnJob / boot pass with a remembered standby
(needs a wanted-but-down VPN: Always-on and a reboot, the owner's
toggles), "Don't keep activities", Material You palette relaunch (A1).

**Bugs and gaps, for wave 11** (most severe first)
- STANDBY-CODE-NO-KICK: entering the switch code during an outage starts
  nothing. The card says "Connecting…" and the engine waits out its 5-min
  fall-over back-off (code 00:06:59, pass 00:10:36). The code is the
  person's act and the fix for exactly this outage: it should start a
  pass at once, standby first.
- GIVEBACK-STALL-MISSED (D2): after the moved-to address was given back
  under a connected phone, stalls were not acted on; the loss was found
  by the 3-min timer (3m20s), while R19 got a stall check in 20 s. A
  survey and "auto best stay route=r1 … latest_ms=100" ran in between,
  which suggests a check passed and set the stall hold. The first 50 s of
  logs were lost to the 256 KB log buffer; repeat with a large buffer.
- STANDBY-AFTER-DIRECT: when every direct way shares the dead address,
  the pass still tries them all before the standby (10 s here).
- Way history after an import: the WebSocket row read "Tries 0 of 1"
  with no score bar on Home even after it carried on the standby.
- "File for everyone" wraps mid-word in the people list.
- Wave 10 leftovers still open: A1 (blank page after an undeclared
  relaunch while the VPN runs; patched wry), A2 (thread and fds per
  re-created activity), D1 (app DNS not seen by the stall tracker),
  RefileSheet per-row Send still opens the system share, the locate-time
  E_HELPER_IP_STALE text, the 'made' word reusing
  `pub.relays.kept.still_needed`.

### Wave 11 walk (2026-12-13, APK 0.3.0-08ea04c, relay RT-W11)

Both phones on the wave 11 APK; RT-W11 rented from the Samsung (standby
on), Sony as the person. RT-W11 was deleted from the app afterwards
("Delete the server too", standby given back); Hetzner read back empty in
every resource type.

**Passed**
- STANDBY-CODE-NO-KICK (W10-1): code entered during the outage →
  "standby key kick=pass" in 10 ms → first and only try `a:standby` →
  connected 0.5 s after the code (wave 10: 3.5 min).
- GIVEBACK-STALL-MISSED (W10-2): old address given back under a
  connected phone; "liveness check now reason=stalled fresh=true" 11 s
  after the first new page (18 s after the unassign; wave 10: 3m20s).
  The fall-over ends in 5 s per way; the sealed standby is not tried.
- The Files card says "Reconnecting…" during the outage (was
  "Connecting…").
- Way history: the way that carried on the standby shows green 100%,
  "In use now".
- "File for everyone" on one line, its badge below (1080-wide Samsung).
- Kept line after a switch with only the file for everyone outstanding:
  "Replace the file for everyone first."
- Recents swipe + reopen while connected, 11 times: same process, VPN up
  every time; thread count flat (83 → 86), so the per-re-create leak (A2)
  is gone.

**Not run**: refile per-row Send (no refile sheet in this flow), the
locate-phase "The disguise was not changed." (E2), create-before-destroy
on Android 11 (the Sony is 12), the wallpaper palette relaunch (a system
setting), the boot pass with a remembered standby (W10-3, owner's
Always-on).

**Bugs and gaps, for wave 12** (most severe first)
- REOPEN-BLANK: 2 of 11 reopens after a Recents swipe showed a blank
  white page. "activity re-created: plugins reloaded" had no "page
  attached"; the page build reattach_ui posts with run_on_main_thread ran
  only at the next activity's create ("page attached", then "window
  failed: a webview with label `main` already exists" in the same ms).
  That next page works. The posted build is not woken on the event loop
  about 1 time in 5. The VPN is never affected; the next swipe and reopen
  recovers. May predate wave 11 (wave 10's walk reopened once).
- Add a person with a mistyped address: "Something went wrong." with
  details "pricing: recipient address: daal address: invalid length".
  It should say the address is not right, in few words.
- Way rows after a dead pass: VLESS Reality reads "Not tried here yet"
  though it was tried (and failed) at the given-back address minutes
  before.
- The relay health card checked during an address change read "Partly
  working · VLESS Reality: no answer"; a re-check after it read
  "Working". A check mid-change should wait or say the change is running.
- The desktop src-tauri cargo test runs nowhere (no GTK/WebKitGTK dev
  packages on the build laptop; CI does not build the desktop shell).

### Wave 12 walk (2026-12-13, APK 0.3.0-4e69439, relay RT-W12)

Relay RT-W12 (Hetzner fsn1, built from the Samsung in about 4.5 min, no
standby). Deleted from the app at the end; Hetzner read empty afterwards
in all ten resource types.

**Passed**
- REOPEN-BLANK: checklist W11-1 PASS, 40 of 40 reopens with the VPN up,
  plus 3 while disconnected (tao patch D-T3).
- B1: a mistyped Daal address shows "This address is not right. Check it."
  under the field and Add stays off; the right address adds the person.
- B3, after the change: the health card read "Working · 12:15" right
  after "Change the address", not "Partly working". The change took about
  12 s, too quick to start a check during it by hand; the waiting case
  rests on the daal-wizard tests.
- Connect 0.2 s (Reality); a reconnect after the reopens 0.4 s (Naive).

**Not run**
- B2 ("Not tried here yet" after a failed try): no way failed on this
  network. "Change the address" adds a reserved address and keeps the
  first one attached, so the old file kept working. It rests on the
  connect_auto and fileFacts tests.
- W11-2 (Android 11 create before destroy): no Android 11 phone free.

**Noted, not a bug**
- After a Recents swipe while disconnected, Android starts a fresh Daal
  process within about 20 ms ("Scheduling restart of crashed service
  … SandboxedProcessService0", the WebView renderer's binding). It loads
  nothing of Daal's until the app is opened, so the cost is an idle
  process. If the report audit counts background wakeups, this is one.

### Server visibility (2026-12-13, branch `feat/server-visibility`)

Spec: `specs/server-visibility-v1.md`. Phone rows: `docs/phone-checklist.md`,
"Server visibility (SV)".

- [x] **PB-26, closed as "labelled, not hidden".** The new-relay list
  shows every server on the account with where it stands. A relay's
  server on this phone opens "Use <relay>'s server?" (Rebuild <relay>, or
  Start fresh where the shell allows it); a server made by Daal elsewhere
  or not made by Daal is taken only after a confirm that says it may be
  in use or is wiped. The shell refuses a relay's server at Build
  (`E_SERVER_IN_USE_HERE`) unless the build names that relay
  (`take_over_from`). Tests: `a_new_relay_sees_every_server_with_its_place`
  (daal-wizard), `wizardExisting.test.tsx`. Not yet seen on a phone
  (SV-11, SV-12, SV-14, SV-16).
- [ ] **RelayGonePanel for a provisioned relay whose server is `missing`.**
  Deleting a server from the Servers page that another device's relay
  uses leaves that relay "gone" on the other device; today its next
  health check only says "The server is gone." Give it the gone panel
  (what is left on the account, rebuild or remove) as for
  `rebuild_failed`. Size ½d. (Spec §13, last limit.)

