// D-2.1 functional contract — TypeScript reference shape.
// This is the cross-platform shape that the UI binds to. The Tauri
// backend (`client-ui/src/backends/tauri.ts`) and the harness backend
// (`client-ui/src/backends/harness.ts`) MUST match these field names
// and types. The UI never reaches into raw engine JSON.

import type { SurveyReport } from '../lib/routeSurvey';
import type { DrillAnswer } from '../lib/backupCheck';

export type ConnState  = 'disconnected' | 'connecting' | 'connected' | 'error';
export type ConnMode   = 'lifeline' | 'lifeline-strict' | 'normal' | 'bulk';
export type TrustClass = 'trusted' | 'pinned' | 'lan' | 'unknown';
export type Severity   = 'ok' | 'warn' | 'bad';

/** routestore.Maturity, mirrored. `unsupported` is the honest state for
 *  a family this build knows by name and has verified it CANNOT dial —
 *  distinct from `experimental` (might work, unproven — note the 3A
 *  experimental filter is declared but never called in production, so
 *  the Settings toggle does not actually gate selection today) and from
 *  `unhandled`
 *  (a family value this build has never heard of). */
export type FamilyMaturity =
  | 'stable'
  | 'promotion-candidate'
  | 'experimental'
  | 'unsupported'
  | 'unhandled';

/* ── THE MEASURED/UNMEASURED RULE ─────────────────────────────────────
 * Fields describing something the engine OBSERVES are optional, and
 * `undefined` means "not measured yet" — never "measured zero".
 * Renderers must branch on presence, not on truthiness, wherever the
 * distinction is visible to the user. A non-optional number here is a
 * promise that some Go code wrote it; do not add one without a writer.
 * The reference render is components/connection/RouteHealthBars.tsx.
 * ─────────────────────────────────────────────────────────────────── */

/** What the engine has measured for ONE route on the network this
 *  device is on now (`measured` in the route listing). Engine memory
 *  plus its per-network record; the grade is the engine's own
 *  conclusion and is never recomputed here.
 *
 *    'unknown'  never tried on this network
 *    'good' / 'ok' / 'slow'   carried here, by how long it took
 *    'failing'  did not carry here the last times it was tried
 *
 *  The numbers are for the Details fold only. */
export type MeasuredGrade = 'unknown' | 'good' | 'ok' | 'slow' | 'failing';

export interface Measured {
  grade: MeasuredGrade;
  /** Smoothed time from start to the first proof, in ms. `undefined` =
   *  it never carried here, so there is no time. */
  setupMs?: number;
  samples: number;
  carried: number;
  failed: number;
  /** When it was last tried: the engine's coarse (one-hour) bucket,
   *  already made readable by lib/measured.ts — the engine sends Unix
   *  seconds, which become "2026-11-19 10h UTC". Details only. */
  last?: string;
  /** The same bucket as Unix seconds, when the engine sent a number:
   *  the pages say it as "21 minutes ago" from this. Absent when the
   *  engine sent none (or sent the bucket already written out). */
  lastUnix?: number;
  /** The latest check on this network failed (the engine's
   *  `last_failed`). The grade keeps its word through one failure, so a
   *  route that worked here and has just failed still reads good: such a
   *  route is not "works here" (REUSED-IP-ALIVE). Absent = false. */
  lastFailed?: boolean;
}

/** What the HOST last told the engine about the network the device is
 *  on (`network` in the diagnostics blob; on Android the VPN service's
 *  network callback, while it runs). Read by lib/networkFacts.ts.
 *
 *  `fromHost` false = nobody has told the engine which network this is:
 *  what it remembers "here" is then filed under no network in
 *  particular, and the pages make no claim about "here". */
export interface HostNetwork {
  fromHost: boolean;
  /** 'wifi' | 'cellular' | 'ethernet' | 'vpn' | 'other' | 'none'; ''
   *  when the host said nothing. */
  kind: string;
  /** 1 yes, 0 no, -1 not known. */
  validated: -1 | 0 | 1;
  metered: -1 | 0 | 1;
}

/** A backup update route a file holds (`backup_routes` in the route
 *  summary): 'gittag' (GitHub and the copies of the same release) or
 *  'dns'. Names only the kind, never a repository or zone. */
export type BackupRoute = 'gittag' | 'dns';

export interface RouteDisplayRow {
  /** Engine route_id (opaque). */
  routeId: string;
  /** Engine publisher_id (fingerprint hex) — the id delete/forget use. */
  publisherId: string;
  /** The relay pack (one relay's file) the route came in
   *  (`relay_pack_id`). One owner's two relays share publisherId but
   *  never a pack: the way list groups and names by this (F4). Absent
   *  for a route from no relay pack (a pasted link) or an older engine. */
  relayPackId?: string;
  /** Localizable: "Pars Relays". */
  publisherName: string;
  /** Localizable: "Rescue 03". */
  routeNickname: string;
  trustClass: TrustClass;
  /** Engine family token (e.g. "vless-reality"). */
  family: string;
  /** Taxonomy label from routestore.FamilyMaturity. */
  familyMaturity?: FamilyMaturity;
  /** MEASURED. `undefined` = the path manager has not attempted this
   *  route this session, so nothing is known either way. */
  inCooldown?: boolean;
  cooldownUntilUnixMs?: number;
  /** MEASURED. `undefined` = no budget accounting has run. */
  budgetExhausted?: boolean;
  /** MEASURED, 0..100. `undefined` = no outcome has ever been recorded
   *  for this route, so there is no score to show. Render "not measured
   *  yet"; do NOT substitute 0, which reads as a measured failure. */
  healthPct?: number;
  /** MEASURED on the current network. `undefined` = the engine sent no
   *  such block (an engine that predates measurement, or a grade this
   *  app does not know): the row then says nothing about it. */
  measured?: Measured;
  /** True once the route has recorded at least one success. */
  proven?: boolean;
  /** The engine cannot check this route beside a running connection
   *  (`checked_when_used`: tor, wireguard, …): it is checked only when it
   *  is used, so no score appears for it by itself. */
  checkedWhenUsed?: boolean;
  /** Dialled only when the person picks it (`manual_only`: a pasted
   *  WireGuard conf). Absent: an engine that predates it. */
  manualOnly?: boolean;
  /** Pasted on this phone (`pasted_by_you`): its group gets the app's
   *  own title, never publisherName ("My Daal"). */
  pastedByYou?: boolean;
  /** Quarantined (`needs_new_file`): the route may hold another relay's
   *  credentials and is refused at connect until its file is imported
   *  again. The engine sends it with nothing healthy (no proven, health
   *  or grade); the app shows "Ask for a new file.", never "works". */
  needsNewFile?: boolean;
  /** routeNickname is the link's own #name (`name_from_link`). */
  nameFromLink?: boolean;
  /** The route reaches its relay through Cloudflare (`via_cdn`: a
   *  cdn_fronted websocket-tls route). Named "WebSocket TLS · Cloudflare"
   *  wherever a route's name is shown (lib/familyName.ts kindLabel).
   *  Absent = straight at the relay. */
  viaCdn?: boolean;
  /** The backup update routes this route's file holds
   *  (`backup_routes`). Absent = none, or an engine that predates it. */
  backupRoutes?: BackupRoute[];
  /** Subscription display name that produced this route, when known.
   *  When absent the route was pinned manually via Add Route. */
  sourceName?: string;
}

/** The last route switch that did not take, as the Android VPN service
 *  reports it (`vpn_status.last_switch`). When the route asked for
 *  starts and carries nothing, the service reconnects the route that
 *  was working — and that reconnect erases the engine's own verdict
 *  about the route that failed. This note is the only copy left. */
export interface LastSwitch {
    /** The route that was asked for and did not come up. */
    routeId: string;
    /** The route still connected afterwards; `undefined` if none is. */
    keptRouteId?: string;
    outcome: 'refused' | 'failed';
    /** A closed engine code (refusal code or failure category), used
     *  only to choose between our own sentences. May be ''. */
    reason: string;
}

/** specs/desktop-proxy-mode-v1.md §4.4. */
export interface ProxyStatus {
  capable: boolean;
  /** `127.0.0.1:<port>`, or '' when proxy mode is off. */
  listen: string;
  /** set: points at Daal; held: set, kept with no route
   *  carrying until one does or the person disconnects; not_set: Daal could not set it (`code` says why); off: Daal
   *  has not touched it. */
  system: 'set' | 'not_set' | 'held' | 'off';
  backend: 'gnome' | 'windows' | 'none';
  code?: 'no_backend' | 'write_failed' | 'readback_mismatch';
}

export interface ConnectionSummary {
  state: ConnState;
  mode: ConnMode;
  /** Set when state transitions to 'connected'; UI renders "Connected · 02:14:38". */
  connectedSinceUnixMs?: number;
  activeRoute?: RouteDisplayRow;
  /** Pre-rendered "On Wi-Fi" / "On Cellular" / etc — derived from current_network_id. */
  networkLabel?: string;
  /** Which pointer set the status call names (read only: the pointer
   *  layer is retired), from bootstrap.PointerRotationStatus.primary_source. `undefined` when the
   *  engine did not answer — the status line must then claim nothing. */
  pointerSource?: PointerSource;
  /** Whole days from now until the active pointer set expires.
   *  `undefined` = the engine emitted no expiry. Never 0-as-unknown:
   *  0 legitimately means "expires today". */
  pointerValidDays?: number;
  /** Pre-rendered fallback used when individual fragments aren't enough. */
  netStatusLine?: string;
  /** Whether the engine binary behind this GUI links a data plane that can
   *  actually carry traffic. `'none'` means it cannot: the engine refuses
   *  engine_set_route and the UI must not offer Connect as if it would
   *  work. `undefined` = the engine said nothing (older build) — treat as
   *  unknown and claim nothing, the engine-side guard still holds. */
  dataPlane?: 'singbox' | 'none';
  /** Desktop proxy mode (the shell's `proxy_status`): the loopback
   *  address the engine listens on and whether Daal could point the
   *  computer's system proxy at it. `undefined` on Android and with an
   *  older shell. */
  proxy?: ProxyStatus;
  /** What the engine's connection check says about the active route
   *  (lib/routeCheck.ts). `state` already takes it into account — a
   *  route still being checked is 'connecting', never 'connected' —
   *  and this carries the detail the copy needs: 'verifying' reads
   *  "Checking the connection…", 'degraded' reads "Connected, but
   *  slow". 'failed' reads "Could not connect on this route. Try
   *  another one." when `state` is 'error' (the connect failed and the
   *  engine stopped) and "Connection lost. Trying again…" when `state`
   *  is 'connecting' (a connected route stopped carrying and the engine
   *  is re-checking it). `undefined` = no route, or the engine said
   *  nothing. */
  routeCheck?: 'verifying' | 'ok' | 'degraded' | 'failed';
  /** The failure-taxonomy category behind a 'failed' / 'degraded'
   *  `routeCheck` (`route_check_category`). A closed engine vocabulary:
   *  used to choose between our own sentences (lib/routeCheck.ts),
   *  never shown. */
  routeCheckCategory?: string;
  /** True exactly while the engine has an instance up for a route —
   *  connected, still being checked, or lost and being retried. What a
   *  tap should STOP. `undefined` = the engine did not say. */
  routeRunning?: boolean;
  /** Why the engine refused the last connect before trying anything
   *  (`connect_refused`): e.g. 'needs_new_file' for a route imported
   *  from a file made before files carried signed server addresses.
   *  `undefined` = it was not refused. On Android this is the ONLY way
   *  the reason reaches the page: the connect call resolves as soon as
   *  the VPN service is started. */
  connectRefused?: 'needs_new_file' | 'cooldown' | 'revoked' | 'expired' | 'other';
  /** The route the standing `connectRefused` is about
   *  (`connect_refused_route`). `undefined` = the engine did not say. */
  connectRefusedRoute?: string;
  /** The engine found its saved connections damaged at start and set
   *  them aside (`store_recovered`); stays true until a file is
   *  imported again. */
  storeRecovered?: boolean;
  /** Which reset that is (`store_recovered_id`, a short hash; the same
   *  across launches, new for a new reset). `undefined` = the engine did
   *  not name it. Read by lib/storeNotice.ts (PH-24a). */
  storeRecoveredId?: string;
  /** The last switch that did not take (Android's `vpn_status.last_switch`
   *  note, or the engine's own `switch_back`). */
  lastSwitch?: LastSwitch;
  /** What "Automatic" is doing (the `auto` block of the diagnostics
   *  blob, parsed by lib/autoConnect.ts). `undefined` = the engine sent
   *  no such block (an engine that predates automatic connect) — the
   *  page then claims nothing about it. */
  auto?: AutoStatus;
  /** What the host told the engine about this network. `undefined` =
   *  the engine sent no such block. */
  network?: HostNetwork;
  /** Android only: the VPN service's note that an automatic connect
   *  found nothing — a verdict code ('' when it had none). `undefined`
   *  = no such note. Read through lib/autoConnect.ts autoFailure. */
  autoFailedNote?: string;
  /** The engine ran out of ways while connected, and Daal keeps the
   *  traffic from going direct while it retries on a timer. Android: the
   *  VPN interface stays up with nothing behind it, every other app is
   *  cut off. Desktop: the system proxy stays on Daal, browsers are.
   *  Read through lib/autoConnect.ts isHolding. */
  holding?: boolean;
  /** Android 10 and later, while the VPN service runs: whether Daal is
   *  the phone's Always-on VPN (`vpn_status.always_on`). `undefined` =
   *  not told (desktop, older Android, the service down). Read by
   *  lib/alwaysOnNudge.ts (F17-D). */
  alwaysOn?: boolean;
  /** Android, while the VPN service runs: whether Daal is already left
   *  out of battery optimisation (`vpn_status.battery_exempt`).
   *  `undefined` = not told. Read by lib/alwaysOnNudge.ts. */
  batteryExempt?: boolean;
  /** `route_count` from the diagnostics blob: a HINT only (the engine
   *  reads it with the store error dropped, so 0 can mean "could not
   *  read"). Pages use a change in it as the cue to re-read the real
   *  list; "nothing imported" is never concluded from it. */
  routeCountHint?: number;
  /** The engine's check of the other routes (diagnostics `survey`,
   *  lib/routeSurvey.ts). `undefined` from an engine without one. */
  survey?: SurveyReport;
}

/** One route automatic connect tried, as the engine reports it. Ids and
 *  closed codes only. `family` and `category` are engine vocabulary:
 *  shown only inside a Details fold, for the person helping. */
export interface AutoTried {
  routeId: string;
  family: string;
  /** 'carried' | 'not_carrying' | 'start_failed' | 'refused' |
   *  'cancelled'; anything else an engine newer than this app sent is
   *  kept as the string it is and shown only under Details. */
  result: string;
  category: string;
  /** What ANOTHER route of the same pass adds to this one's own
   *  category (the engine's `tried[].refined`): 'udp_blocked_here',
   *  'relay_unreachable', 'name_blocked', 'address_blocked'. Absent when
   *  the engine said nothing. While connected this — not `verdict`,
   *  which is then 'moved_on' — is where "this network stops some ways"
   *  is said. */
  refined?: string;
  /** How long THIS attempt took to prove it carries, in ms. Absent
   *  when it did not, or the engine did not say. Details only. */
  setupMs?: number;
  /** The route this one was tried at the same time as ('' / absent =
   *  it was tried alone). Details only. */
  racedWith?: string;
  /** Why the engine put this route where it did in the order (the
   *  engine's `tried[].why`, core/abi/connect_auto.go AutoWhy*):
   *  'carried_here' (it carried on this network the last time it was
   *  tried here: those go first), 'ranked' (nothing remembered here:
   *  the ranking's order), 'mode_other', 'failed_here' (failed here
   *  recently: last), 'was_connected' (the connected route that
   *  stopped carrying, put back after nothing else did). Absent when
   *  the engine said nothing or the route was not a candidate. */
  why?: string;
}

/** The engine's own account of automatic connect, from memory.
 *
 *    state  'idle'       nothing asked
 *           'trying'     working through the candidates (`index` of
 *                        `total`, 1-based; 0 = not said)
 *           'connected'  one carried and is up (`routeId`)
 *           'failed'     none did; `verdict` says the most that the
 *                        observations prove
 *    mode   true from a running or successful automatic connect until
 *           an explicit disconnect or a connect by hand. While true the
 *           engine moves to the next candidate by itself when the
 *           running one stops carrying. */
export interface AutoStatus {
  state: 'idle' | 'trying' | 'connected' | 'failed';
  mode: boolean;
  /** Route being tried right now ('' when none). While two are tried
   *  at once this is the first of the pair. */
  trying: string;
  /** The routes being tried at this moment when there are TWO (the
   *  engine never tries more at once). Absent or empty = one or none. */
  racing?: string[];
  index: number;
  total: number;
  tried: AutoTried[];
  /** A closed code ('' = nothing to add). Turned into ONE sentence by
   *  lib/autoConnect.ts; an unknown code gets the generic sentence. */
  verdict: string;
  /** The route that is up ('' when none). */
  routeId: string;
  /** The engine is between routes because the connected one stopped
   *  carrying (a fall-over pass, or the walk for its new address): the
   *  page says "Reconnecting…", not "Connecting…". Absent = false. */
  reconnecting?: boolean;
}

/** What `connectAuto()` resolved with, when the host hands the engine's
 *  answer back (the desktop shell does; on Android the call resolves as
 *  soon as the VPN service is started and this is `null` — the answer
 *  then arrives through `ConnectionSummary.auto`). */
export interface AutoConnectResult {
  connected: boolean;
  routeId: string;
  family: string;
  tried: AutoTried[];
  verdict: string;
  candidates: number;
}

export interface SkippedRouteEntry {
  route: RouteDisplayRow;
  /** Localized reason (e.g. "rate-limited", "recent failure", "last-resort tier"). */
  reason: string;
  /** Engine reason token used for i18n key resolution. */
  reasonToken?: string;
}

export interface WhyThisRouteSummary {
  active: RouteDisplayRow;
  /** Localized reason text. */
  reasonText: string;
  /** Per-route rejections from the selector.
   *
   *  `null` means THE COMPARISON NEVER RAN — not "nothing was skipped".
   *  Today the engine's only selection caller (core/abi/refresh.go:231)
   *  passes `Decide` a one-element route slice containing the already-
   *  active route, so the selector has no alternatives to reject and
   *  `failures` comes back structurally empty for every device. An empty
   *  array here therefore used to render as a confident "the engine
   *  considered your other routes and skipped none of them", which is
   *  the opposite of the truth. Backends MUST send null until they can
   *  show the selector actually saw the full route set. */
  skipped: SkippedRouteEntry[] | null;
  /** Families the path manager is cooling right now. This IS real,
   *  measured data (pathmanager.SkippedFamilies via the diagnostics
   *  blob) and is unrelated to `skipped` above. */
  skippedFamilies?: SkippedFamilyRow[];
  decisionId: string;
}

/** Which pointer set the status call names. The bootstrap pointer layer
 *  is retired (wave 1): the engine no longer fetches or installs through
 *  it, so this is a read-only fact for Status, not a way to get routes. */
export type PointerSource = 'embedded' | 'persisted';

/** Projection of bootstrap.PointerRotationStatus.
 *
 *  There is deliberately no `rotatedSuccessfully` and no
 *  `lastRotatedUnixMs`: the engine struct
 *  (core/bootstrap/pointer_rotation.go) has never emitted either, and
 *  the old defaults (`ok ?? true`, `?? 0`) turned two absent fields
 *  into a banner that always read "Pointers rotated successfully." on a
 *  device that had never rotated anything. Every field below maps 1:1
 *  onto a key the Go struct actually marshals. */
export interface PointerRotationSummary {
  /** True when a rotated pointer set exists in the secret store. */
  havePersisted: boolean;
  primarySource?: PointerSource;
  fallbackSource?: PointerSource;
  /** RFC3339 validity horizon of the pointer set that will be used. */
  primaryValidUntil?: string;
  fallbackValidUntil?: string;
  /** Derived from `primaryValidUntil`. `undefined` when there is no
   *  horizon to derive from; negative when already expired. */
  validForDays?: number;
}

export interface RouteHealthDisplayRow {
  routeId: string;
  /** "Pars · Rescue 03" — ready to render. */
  label: string;
  /** MEASURED, 0..100. `undefined` = never measured; render the
   *  "not measured yet" state instead of a bar. */
  pct?: number;
  /** Present only when `pct` is. */
  severity?: Severity;
  /** What the engine measured for this route on the current network. */
  measured?: Measured;
  /** True once the route has recorded a success. */
  proven?: boolean;
}

export interface ThroughputSnapshot {
  /**
   * Bytes per second, or `null` when NOBODY IS COUNTING.
   *
   * `null` is not `0`. `0` says the engine counted and no traffic moved;
   * `null` says this build has no byte accounting (engine.HasByteAccounting
   * — the desktop stub has no data plane at all, and the sing-box build's
   * platform counters are still unwritten). These were non-nullable
   * `number`s reading a Go counter that nothing incremented, so the
   * Connection page rendered "↑ 0 B/s ↓ 0 B/s" for the entire life of
   * every session on every platform. Renderers MUST branch on `null`.
   */
  upBytesPerSec: number | null;
  downBytesPerSec: number | null;
  windowMs: number;
}

/** Full Status-page payload. */
export interface StatusPagePayload {
  connection: ConnectionSummary;
  why: WhyThisRouteSummary | null;
  pointer: PointerRotationSummary | null;
  routeHealth: RouteHealthDisplayRow[];
  /** Raw engine diagnostics for the "Diagnostics" accordion. */
  rawDiagnosticsJson: string;
}

// ---- Subscription / bundle ingestion shapes ---------------------

export interface PreviewedBundle {
  fingerprintHex: string;
  fingerprintEN: string;
  fingerprintFA: string;
  fingerprintVisualDataUri: string;
  publisherName: string;
  bundleId: string;
  specVersion: number;
  routeCount: number;
}

export interface SubscriptionRow {
  subscriptionId: string;
  publisherId: string;
  displayName: string;
  profileTitle: string;
  lastRefreshBucket: string;
  lastRefreshOutcome: string;
  lastGoodRefreshBucket: string;
  /** Routes currently produced by this subscription. Optional —
   *  filled in by backends that can compute it cheaply. */
  routeCount?: number;
}

export interface AddSubscriptionRequest {
  publisherFingerprint: string;
  url: string;
  displayName: string;
}

// ---- Connections page tree (FRP-14 / D-2 redesign) ---------------

/** Trust badge + provenance kind for a publisher row. */
export type SourceKind = 'sbpx' | 'sbp' | 'subscription' | 'pasted' | 'mixed';

/** One transport-family chip inside a cell. Counts come from routes,
 *  health is averaged across that family's routes, cooled is the
 *  count of those routes currently on the family cooldown ladder. */
export interface FamilyChip {
  family: string;            // engine family token, e.g. "vless-reality"
  /** Every route of this chip reaches its relay through Cloudflare
   *  (RouteDisplayRow.viaCdn): such routes get a chip of their own. */
  viaCdn?: boolean;
  count: number;
  /** MEASURED, averaged across the family's routes that have a score.
   *  `undefined` = no route in this family has ever been measured. */
  healthPct?: number;
  /** Of this family's routes: how many the engine has tried on the
   *  current network (`tried`) and how many of those carried
   *  (`worked`). `undefined` = no route of the family carries a
   *  `measured` block, so nothing is claimed. */
  here?: { worked: number; tried: number };
  proven: boolean;           // at least one route in the family has succeeded
  cooledCount: number;       // how many of `count` are currently cooled
  /** Full taxonomy label mirrored from routestore.FamilyMaturity. The
   *  chip used to carry only `experimental: boolean`, derived from a
   *  mirror that listed only the experimental families — so the five
   *  wrongly-Stable families (tuic, shadowsocks, tor-bridge, wireguard,
   *  amneziawg) got no badge at all and read as fully supported. */
  maturity: FamilyMaturity;
  lastErrorTag?: string;     // engine token for "why cooled" (when cooled>0)
}

/** A cell groups routes belonging to one publisher under a user-
 *  renamable label (FRP-11). When the engine hasn't supplied a real
 *  cell fingerprint the UI synthesises a single "default" cell so the
 *  tree shape stays uniform. */
export interface CellRow {
  cellIdFpHex: string;       // hex fingerprint; "default" when synthesised
  label: string;             // FRP-11 label; empty string means "no label"
  families: FamilyChip[];
  routes: RouteDisplayRow[];
}

/** One top-level row in the new Connections page. */
export interface PublisherTreeRow {
  /** The file's identity on this screen: publisher id and display name
   *  together. Two relays' files can carry the same name, and one
   *  publisher id (a subscription and pasted links both made on this
   *  device) can hold two files. */
  fileKey: string;
  publisherId: string;       // fingerprint hex
  displayName: string;
  trustLevel: string;        // 'trusted' | 'pinned' | 'unknown' | ...
  sourceKind: SourceKind;
  revoked: boolean;
  routeCount: number;
  cells: CellRow[];
  /** When this publisher's routes came (in part) from one or more
   *  subscriptions, this carries the most-recent refresh meta. */
  subscription?: {
    subscriptionId: string;
    profileTitle: string;
    lastRefreshBucket: string;
    lastRefreshOutcome: string;
  };
}

/** One family cooled-down on the active network. Mirrors
 *  pathmanager.SkippedFamily diagnostics. */
export interface SkippedFamilyRow {
  family: string;
  ladderStep: number;       // 1..5; see family.FamilyCooldownStep
  untilUnixMs?: number;
  reasonTag?: string;       // engine token, e.g. "udp_unavailable"
}

/** burnpressure.Verdict projection — drives the auto-promotion banner.
 *
 *  `evaluated: false` means the detector could not be run at all (the
 *  engine exposed no skipped-family snapshot), and every other field is
 *  meaningless. Callers must not render "no burn pressure" from an
 *  unevaluated verdict: the client-side re-derivation used to return
 *  `{promote:false, 0, 0}` unconditionally because its input
 *  (`skippedFamilies()`) invoked a Tauri command that does not exist. */
export interface BurnpressureVerdict {
  evaluated: boolean;
  promote: boolean;
  distinctFamilies: number;
  highestLadderStep: number;
}

/** Trust prompt decision values (locked at FRP-1.5A): 0 trust, 1 once,
 *  2 cancel. 3 answers a file refused because another card holds its
 *  relay (`pack_held_by_other_card`): the person confirmed putting it in
 *  that card's place (core/abi DecisionReplace); the engine removes the
 *  card only once the file is saved. */
export type TrustDecision = 0 | 1 | 2 | 3;

/** Diagnostics blob — a narrow projection over the raw engine JSON
 *  used by Status & Diagnostics panels. */
export interface DiagnosticsBlob {
  version: string;
  mode: string;
  posture: string;
  /** @deprecated Removed from ABI per Phase-3-Soak decision #13. Read `posture` instead. */
  state?: string;
  why?: string;
  routeCount: number;
  bucket: string;
  currentNetworkId?: string;
  secretsUnlocked?: boolean;
  storageProfile?: string;
  sessionAllowsBulkCapable?: boolean;
  /** The experimental-families gate as the engine holds it
   *  (`experimental_families_enabled`). Absent on an engine that does
   *  not say. */
  experimentalFamiliesEnabled?: boolean;
}

/** Engine + GUI version pair. Used by the boot probe. */
export interface VersionInfo {
  engineVersion: string;
  guiVersion: string;
}

/** Start at login (desktop packaging spec M1.4). `available` false on a
 *  platform with no such entry (Android, the browser harness): the
 *  Settings row is not shown. `blockedByOs`: the person or the OS turned
 *  the entry off (Task Manager, GNOME's Startup Applications); the
 *  switch reads off. */
export interface AutostartStatus {
  available: boolean;
  enabled: boolean;
  blockedByOs: boolean;
}

// ---- v0.2.x extras --------------------------------------------------

export type LifecycleToken =
  | 'will_sleep'
  | 'did_wake'
  | 'memory_pressure_warning';

export interface ProbeResult {
  ok: boolean;
  /** Engine return value (positive = latency ms, 0 = ok, negative = error code). */
  raw: number;
  /** True when the engine reported the probe isn't implemented yet
   *  (raw === -1000). The UI shows "unavailable" rather than a fake result. */
  unavailable?: boolean;
}

export interface SchedulerStatus {
  json: string;
}

export interface StatsRedacted {
  json: string;
}

export interface BootstrapStatus {
  json: string;
}

/** One recognised route URI found in pasted text.
 *  Mirrors core/share.ClipboardHit, which marshals with Go field names
 *  (no json tags): {"Scheme","URI","Preview"}. */
export interface UriDetectHit {
  scheme: string;
  uri: string;
  /** Userinfo-redacted preview — safe to display. */
  preview: string;
}

/** Result of engine_uri_detect.
 *
 *  The engine returns `{"hits":[…]}` (core/abi/share.go:307). This type
 *  used to declare `{kind, payload}`, which the engine has never
 *  emitted, so `kind` was always '' and the paste box silently never
 *  reported a detection — a contract mismatch that read as "nothing
 *  recognised" for every valid URI a user pasted. */
export interface UriDetectResult {
  hits: UriDetectHit[];
  raw: string;
}

export interface UriImportResult {
  fingerprintHex?: string;
  bundleId?: string;
  error?: string;
  raw: string;
}

export interface WasmModule {
  slug: string;
  sha256Prefix: string;
  loadedAt: string;
}

/** Test mode on a test phone (specs/field-test-v1.md §10, §11.1), as
 *  lib/fieldTest.ts reads `engine_fieldtest_status`. `on` is false on
 *  every phone the publisher did not mark, and in every build without the
 *  field test. */
export interface FieldTestStatus {
  /** The engine was built with the field test. False: test mode can
   *  never turn on in this process, so nobody needs to ask again. */
  compiled: boolean;
  on: boolean;
  /** The last day of test mode, "YYYY-MM-DD"; '' when off. */
  until: string;
  /** Reports waiting to be sent. */
  queued: number;
  /** Reports delivered in the last 14 days. */
  sent: number;
  /** The hour a report was last delivered (RFC 3339); '' for none yet. */
  lastSent: string;
  lastTry: '' | 'ok' | 'failed' | 'skipped';
}

/** "Copy a report only the publisher can read" (§10.2): the sealed
 *  report's armored text, or the engine's refusal. */
export type FieldTestReport =
  | { kind: 'armor'; armor: string; chunks: number; queued: boolean }
  | { kind: 'refused'; reason: string };

/** Adapter interface — every platform implements this. */
export interface D2Contract {
  // ---- read-only summaries
  connectionSummary(): Promise<ConnectionSummary>;
  whyThisRoute(): Promise<WhyThisRouteSummary | null>;
  pointerRotation(): Promise<PointerRotationSummary | null>;
  routeHealth(): Promise<RouteHealthDisplayRow[]>;
  availableRoutes(): Promise<RouteDisplayRow[]>;
  routeSummary(routeId: string): Promise<RouteDisplayRow | null>;
  throughputSnapshot(): Promise<ThroughputSnapshot>;
  statusPagePayload(): Promise<StatusPagePayload>;
  diagnostics(): Promise<DiagnosticsBlob>;
  schedulerStatus(): Promise<SchedulerStatus>;
  statsRedacted(): Promise<StatsRedacted>;

  // ---- engine/process
  versionInfo(): Promise<VersionInfo>;
  heartbeatTick(): Promise<boolean>;
  lifecycleEvent(token: LifecycleToken): Promise<void>;
  /** Desktop: the page's language, for the tray menu and the shell's
   *  own messages (D15). A no-op on Android and in the harness. */
  setShellLocale(locale: string): Promise<void>;
  autostartStatus(): Promise<AutostartStatus>;
  /** The Settings switch; resolves with the state after the change. */
  autostartSet(on: boolean): Promise<AutostartStatus>;

  // ---- connection actions
  connect(routeId: string): Promise<void>;
  /** "Connect" with no route named: the engine picks among every usable
   *  route, tries them in order and keeps the first that carries
   *  traffic. Resolves with the engine's answer where the host returns
   *  it, `null` where it does not (see AutoConnectResult). `disconnect`
   *  cancels it at any moment. */
  connectAuto(): Promise<AutoConnectResult | null>;
  /** "Connect with this file": the same automatic connect, choosing
   *  only among these routes (one file's), and leaving no manual pin
   *  (engine_set_auto_scope, then connectAuto). An engine without the
   *  scope connects automatically over every route instead. */
  connectAutoWithin(routeIds: string[]): Promise<AutoConnectResult | null>;
  /** "Check the backup update routes" for the file `routeId` belongs to
   *  (lib/backupCheck.ts). Blocks up to about two and a half minutes.
   *  Never throws: a failed call or an older engine is 'unavailable'. */
  backupCheck(routeId: string): Promise<DrillAnswer>;
  /** The routes this device holds, read strictly: `undefined` when
   *  the list could not be read — which is NOT an empty list. "Add
   *  your file" is offered only on a list that was read and is empty. */
  routesStrict(): Promise<RouteDisplayRow[] | undefined>;
  disconnect(): Promise<void>;
  setMode(mode: ConnMode): Promise<void>;
  panicWipe(): Promise<void>;
  exportDiagnostics(): Promise<string>;
  /** Test mode (specs/field-test-v1.md §10). Optional: a host without it
   *  is a phone with test mode off. Never throws: off on any failure. */
  fieldTestStatus?(): Promise<FieldTestStatus>;
  /** Build, seal and queue a report (trigger `person`) and answer its
   *  armored text. Only while `fieldTestStatus().on`. */
  fieldTestReport?(): Promise<FieldTestReport>;
  applyCooldown(routeId: string, durationMs: number, reason: string): Promise<void>;
  setRouteBudget(routeId: string, budgetTag: string): Promise<string>;

  // ---- network probes
  probeUdp(timeoutMs: number): Promise<ProbeResult>;
  probeDns(timeoutMs: number): Promise<ProbeResult>;
  probeTcp443(timeoutMs: number): Promise<ProbeResult>;
  networkChanged(kind: string, carrier: string, ssid: string): Promise<string>;

  // ---- secrets / posture
  setAllowBulkCapable(allow: boolean): Promise<void>;

  // ---- bootstrap (read only)
  // The pointer layer is retired: there is no install-seeds or refresh
  // call any more (the engine's install-seeds export answers 0 and is
  // not wired to any button). Do not add a button for it again; new
  // addresses reach people through the update ladder (notes, mirrors).
  bootstrapStatus(): Promise<BootstrapStatus>;

  // ---- advanced toggles
  // (rendezvous order, push opt-in and the MASQUE sub-mode are
  // engine/soak-rig verbs with no screen: CM-3, CM-6.)
  setAutoPromotion(enabled: boolean): Promise<void>;
  /** The experimental-families gate: automatic connect leaves
   *  experimental-family routes out while it is off (core/abi
   *  connect_auto.go, refusal 'experimental_off'). Persisted by the
   *  engine; read back through diagnostics().experimentalFamiliesEnabled. */
  setExperimentalFamiliesEnabled(enabled: boolean): Promise<void>;

  // ---- wasm intro
  loadedWasmModules(): Promise<string[]>;
  wasmKillSwitchPubkey(): Promise<string>;

  // ---- subscriptions / sources
  subscriptionList(): Promise<SubscriptionRow[]>;
  subscriptionAdd(req: AddSubscriptionRequest): Promise<string>;
  subscriptionRemove(subscriptionId: string): Promise<void>;
  /** Hard-delete one imported route from the device store. */
  routeDelete(routeId: string): Promise<void>;
  /** Hard-delete a publisher and all its routes; resolves to the count removed. */
  publisherDelete(publisherId: string): Promise<number>;
  subscriptionRefresh(subscriptionId: string, timeoutMs: number): Promise<string>;

  // ---- Connections page tree (D-2 redesign, FRP-14 follow-up)
  /** Publisher-rooted tree the new Network page renders. M1 implementations
   *  derive this client-side from availableRoutes + subscriptionList; later
   *  milestones may back it with a dedicated engine aggregator. */
  listPublishers(): Promise<PublisherTreeRow[]>;
  /** Families currently on the cooldown ladder for the active network.
   *  M1 may return an empty list when the engine doesn't expose it yet. */
  skippedFamilies(): Promise<SkippedFamilyRow[]>;
  /** Auto-promotion verdict from burnpressure. M1 returns a deterministic
   *  no-promote stub when the engine ABI isn't wired yet. */
  burnpressureVerdict(): Promise<BurnpressureVerdict>;

  // ---- bundle / publisher trust flow
  previewBundle(path: string): Promise<PreviewedBundle>;
  importSbp(path: string): Promise<string>;
  /** Wave 4 Step 11 — the offline path that survives a channel which
   *  bans executables: the bundle arrives as base64 in a chat message.
   *  `text` is the raw paste, wrapping and quotes and all; the engine
   *  side normalises it and then runs the SAME verification importSbp
   *  runs on a file, returning the same verdict JSON. A sealed .sbpx
   *  still requires this device's recipient identity. */
  importSbpBytes(text: string): Promise<string>;
  resolveTrustPrompt(fingerprintHex: string, decision: TrustDecision): Promise<string>;
  uriDetect(text: string): Promise<UriDetectResult>;
  uriImport(rawUri: string): Promise<UriImportResult>;
}
