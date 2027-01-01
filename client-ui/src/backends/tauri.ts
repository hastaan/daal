// TauriContract — the real backend. Every method invokes a Tauri
// #[tauri::command] in client-shell/tauri/src-tauri and parses the
// resulting JSON into the contract shapes.
//
// This is the ONLY file in client-ui/ that imports from
// @tauri-apps/api/core. Screens never call invoke() directly.

import {
    connStateWithCheck,
    parseConnectRefused,
    parseRouteCheck,
    parseRouteRunning,
} from '../lib/routeCheck';
import {
    diagNamesActiveRoute,
    idOnlyRoute,
    parseLastSwitch,
    parseSwitchBack,
    pickActiveRouteId,
} from '../lib/activeRoute';
import { errorText } from '../lib/errorText';
import { parseAuto, parseAutoNote, parseAutoResult, parseHolding, stateWithAuto } from '../lib/autoConnect';
import { parseAlwaysOn, parseBatteryExempt } from '../lib/alwaysOnNudge';
import { clearLocalTraces, forgetPublisher, forgetRoute } from '../lib/localTraces';
import { MissingRoutes } from '../lib/missingRoutes';
import { parseMeasured, rowForThisNetwork } from '../lib/measured';
import { parseSurvey } from '../lib/routeSurvey';
import { drillRequest, parseDrill, type DrillAnswer } from '../lib/backupCheck';
import { FIELD_TEST_OFF, parseFieldTestReport, parseFieldTestStatus } from '../lib/fieldTest';
import { gradesAreForThisNetwork, parseHostNetwork, webviewMayReportNetwork } from '../lib/networkFacts';
import { parseAutostart } from '../lib/autostart';
import { invoke } from '@tauri-apps/api/core';
import type {
    AddSubscriptionRequest,
    AutoConnectResult,
    AutostartStatus,
    BootstrapStatus,
    BurnpressureVerdict,
    ConnMode,
    ConnectionSummary,
    ConnState,
    BackupRoute,
    D2Contract,
    DiagnosticsBlob,
    FieldTestReport,
    FieldTestStatus,
    LifecycleToken,
    FamilyMaturity,
    PointerRotationSummary,
    PointerSource,
    PreviewedBundle,
    ProbeResult,
    PublisherTreeRow,
    RouteDisplayRow,
    RouteHealthDisplayRow,
    SchedulerStatus,
    Severity,
    SkippedFamilyRow,
    SkippedRouteEntry,
    StatsRedacted,
    StatusPagePayload,
    SubscriptionRow,
    ThroughputSnapshot,
    TrustClass,
    TrustDecision,
    UriDetectResult,
    UriImportResult,
    VersionInfo,
    WhyThisRouteSummary,
} from '../contract/D2Contract';
import { buildPublisherTree, deriveBurnpressureVerdict } from '../contract/derive_tree';
import { dataPlaneOf, parseProxyStatus, proxyHolding } from '../lib/proxyMode';

// Bridge to the legacy lib/bridge.ts file. The plan is to fold those
// invoke() wrappers into this backend file once the legacy code paths
// are all retired; until then this is the only legitimate consumer.
import {
    diagnostics as bridgeDiagnostics,
    vpnServiceStatus as bridgeVpnServiceStatus,
    proxyStatus as bridgeProxyStatus,
    isAndroid as bridgeIsAndroid,
    diagnosticsExplain,
    pointerRotationStatus,
    exportDiagnostics as bridgeExportDiag,
    connect as bridgeConnect,
    connectAuto as bridgeConnectAuto,
    disconnect as bridgeDisconnect,
    setMode as bridgeSetMode,
    parseExplanation,
    type Mode as BridgeMode,
    versionInfo as bridgeVersionInfo,
    heartbeatTick as bridgeHeartbeat,
    subscriptionList as bridgeSubList,
    subscriptionAdd as bridgeSubAdd,
    subscriptionRemove as bridgeSubRemove,
    routeDelete as bridgeRouteDelete,
    publisherDelete as bridgePublisherDelete,
    subscriptionRefresh as bridgeSubRefresh,
    previewBundle as bridgePreviewBundle,
    importSbp as bridgeImportSbp,
    importSbpBytes as bridgeImportSbpBytes,
    resolveTrustPrompt as bridgeResolveTrustPrompt,
} from '../lib/bridge';

// ---- internal shapes (engine JSON, snake_case)

// Mirrors core/abi.RouteSummaryDisplay. The three nullable fields are
// the engine's measured/unmeasured seam: `null` means the engine has
// observed nothing, and must never be coerced to false/0 on this side.
interface RawRouteSummary {
    route_id: string;
    publisher_id: string;
    relay_pack_id?: string;
    publisher_name: string;
    route_nickname: string;
    trust_class: string;
    family: string;
    family_maturity?: string;
    in_cooldown: boolean | null;
    cooldown_until_unix_ms?: number;
    budget_exhausted: boolean | null;
    health_pct: number | null;
    proven?: boolean;
    checked_when_used?: boolean;
    /** Dialled only when the person picks it (a pasted WireGuard conf). */
    manual_only?: boolean;
    /** Pasted on this phone (its group is titled by the app, not
     *  publisher_name, which stays "My Daal"). */
    pasted_by_you?: boolean;
    /** Quarantined: refused at connect until its file comes again. */
    needs_new_file?: boolean;
    /** route_nickname is the link's own #name. */
    name_from_link?: boolean;
    via_cdn?: boolean;
    /** The backup update routes the route's file holds ("gittag",
     *  "dns"); absent when none. */
    backup_routes?: unknown;
    // What the engine measured for this route on the CURRENT network:
    // {grade, setup_ms, samples, carried, failed, last}. Untyped on
    // purpose — lib/measured.ts parseMeasured is the one reading, and
    // an engine that predates measurement sends nothing.
    measured?: unknown;
}

// Mirrors core/bootstrap.PointerRotationStatus, field for field. Every
// key here exists in the Go struct; nothing is invented.
interface RawPointerRotationStatus {
    have_persisted?: boolean;
    primary_valid_until?: string;
    fallback_valid_until?: string;
    primary_source?: string;
    fallback_source?: string;
    embedded_primary_until?: string;
    embedded_fallback_until?: string;
}

// ---- derivations

// Map core engine FSM `posture` (8 states, see core/pathmanager/posture.go)
// to the UI `ConnState`. The deprecated `state` field was removed from the
// ABI diagnostics blob per Phase-3-Soak locked decision #13
// (see core/abi/abi.go:ExportDiagnostics) — every consumer MUST read
// `posture`.
//
// Posture taxonomy:
//   NoRoute            — no candidate routes at all
//   BootstrapDiscovery — discovering routes via bootstrap rendezvous
//   ImportedActive     — an imported route is the active path
//   SharedActive       — a shared route is the active path
//   Recovery           — engine is recovering / retrying
//   Lifeline           — only the lifeline path is up (degraded but live)
//   OfflineSharing     — sharing locally, no tunnel
//   Experimental       — experimental-family path is active
function postureToConnState(p: string): ConnState {
    switch (p) {
        case 'ImportedActive':
        case 'SharedActive':
        case 'Lifeline':
        case 'Experimental':
            return 'connected';
        case 'Recovery':
            return 'connecting';
        case 'NoRoute':
        case 'BootstrapDiscovery':
        case 'OfflineSharing':
            return 'disconnected';
        default:
            return 'disconnected';
    }
}

function deriveSeverity(pct: number): Severity {
    if (pct >= 80) return 'ok';
    if (pct >= 50) return 'warn';
    return 'bad';
}

function deriveTrustClass(t: unknown): TrustClass {
    const s = String(t ?? '').toLowerCase();
    if (s === 'trusted' || s === 'pinned' || s === 'lan' || s === 'unknown') {
        return s as TrustClass;
    }
    return 'unknown';
}

function deriveNetworkLabel(networkIdHash?: string): string | undefined {
    if (!networkIdHash) return undefined;
    return 'Network';
}

// Engine sentinel (core/abi.ProbeUnimplemented): the probe ABI isn't wired
// yet. Map it to `unavailable` so the UI shows "unavailable" not fake success.
const PROBE_UNIMPLEMENTED = -1000;
function toProbeResult(raw: number): ProbeResult {
    if (raw === PROBE_UNIMPLEMENTED) {
        return { ok: false, raw, unavailable: true };
    }
    return { ok: raw >= 0, raw };
}

const MATURITIES: readonly FamilyMaturity[] = [
    'stable',
    'promotion-candidate',
    'experimental',
    'unsupported',
    'unhandled',
];

function deriveMaturity(m: unknown): FamilyMaturity | undefined {
    const s = String(m ?? '');
    return (MATURITIES as readonly string[]).includes(s)
        ? (s as FamilyMaturity)
        : undefined;
}

/** `here`: what the engine remembers is filed under the network the
 *  device is on NOW (TauriContract.knowsHere). When it is not, the row
 *  goes out without its `measured` block, and no page says anything
 *  about "here" for it. */
function rawToRow(r: RawRouteSummary, here: boolean): RouteDisplayRow {
    return rowForThisNetwork(rawToRowAll(r), here);
}

function rawToRowAll(r: RawRouteSummary): RouteDisplayRow {
    return {
        routeId: r.route_id,
        publisherId: r.publisher_id,
        ...(typeof r.relay_pack_id === 'string' && r.relay_pack_id ? { relayPackId: r.relay_pack_id } : {}),
        publisherName: r.publisher_name,
        routeNickname: r.route_nickname,
        trustClass: deriveTrustClass(r.trust_class),
        family: r.family,
        familyMaturity: deriveMaturity(r.family_maturity),
        // `?? undefined` and NOT `!!` — a null from the engine means
        // "never observed" and has to stay distinguishable from a
        // measured false all the way to the renderer.
        inCooldown: r.in_cooldown ?? undefined,
        cooldownUntilUnixMs: r.cooldown_until_unix_ms,
        budgetExhausted: r.budget_exhausted ?? undefined,
        healthPct: typeof r.health_pct === 'number' ? r.health_pct : undefined,
        measured: parseMeasured(r.measured),
        proven: !!r.proven,
        ...(r.checked_when_used === true ? { checkedWhenUsed: true } : {}),
        ...(typeof r.manual_only === 'boolean' ? { manualOnly: r.manual_only } : {}),
        ...(typeof r.pasted_by_you === 'boolean' ? { pastedByYou: r.pasted_by_you } : {}),
        ...(r.needs_new_file === true ? { needsNewFile: true } : {}),
        ...(typeof r.name_from_link === 'boolean' ? { nameFromLink: r.name_from_link } : {}),
        ...(r.via_cdn === true ? { viaCdn: true } : {}),
        ...backupRoutesField(r.backup_routes),
    };
}

/** `backup_routes`, kept to the two known kinds in the engine's order;
 *  nothing when the engine sent none. */
function backupRoutesField(v: unknown): { backupRoutes?: BackupRoute[] } {
    if (!Array.isArray(v)) return {};
    const list = (['gittag', 'dns'] as const).filter((b) => v.includes(b));
    return list.length > 0 ? { backupRoutes: list } : {};
}

// ---- raw command wrappers

/** The error of a set_auto_scope call says only that the engine library
 *  predates the call (daal-desktop-core field_probe_missing), or that
 *  the shell has no such command: the one failure that falls back to the
 *  unscoped automatic connect. */
export function autoScopeMissing(e: unknown): boolean {
    const text = typeof e === 'string' ? e : e instanceof Error ? e.message : String(e ?? '');
    return /engine_set_auto_scope: not in this engine library/.test(text) || /command set_auto_scope not found/i.test(text);
}

/** Disarm any scope a "Connect with this file" left armed. Best effort:
 *  an engine without the call has nothing armed. */
async function disarmAutoScope(): Promise<void> {
    try {
        await invoke<number>('set_auto_scope', { routeIds: [] });
    } catch {
        /* nothing armed, or nothing to arm with */
    }
}

// One read of `route_summary`. null = it could not be read (the route
// is not in the store, or the store did not answer); the caller cannot
// tell which, and TauriContract.rawRouteSummary below is what decides
// whether to ask again.
async function invokeRouteSummary(routeId: string): Promise<RawRouteSummary | null> {
    try {
        const body = await invoke<string>('route_summary', { routeId });
        if (!body) return null;
        return JSON.parse(body) as RawRouteSummary;
    } catch {
        return null;
    }
}

// Throws when the engine could not list the routes. The Connections
// page needs that difference: "the list could not be read" must never
// be drawn as "you have no connections".
async function rawAvailableRoutesStrict(): Promise<RawRouteSummary[]> {
    const body = await invoke<string>('available_routes');
    if (!body) return [];
    const parsed = JSON.parse(body) as { routes?: RawRouteSummary[] };
    return parsed.routes ?? [];
}

async function rawAvailableRoutes(): Promise<RawRouteSummary[]> {
    try {
        return await rawAvailableRoutesStrict();
    } catch {
        return [];
    }
}

// ---- pointer rotation ------------------------------------------------

function derivePointerSource(s: unknown): PointerSource | undefined {
    return s === 'embedded' || s === 'persisted' ? s : undefined;
}

// Whole days from now until an RFC3339 instant. Returns undefined for
// an absent or unparseable timestamp — the caller must then say
// nothing, because 0 legitimately means "expires today".
function daysUntil(rfc3339?: string): number | undefined {
    if (!rfc3339) return undefined;
    const t = Date.parse(rfc3339);
    if (Number.isNaN(t)) return undefined;
    return Math.floor((t - Date.now()) / 86_400_000);
}

function toPointerSummary(
    raw: RawPointerRotationStatus,
): PointerRotationSummary {
    return {
        havePersisted: raw.have_persisted === true,
        primarySource: derivePointerSource(raw.primary_source),
        fallbackSource: derivePointerSource(raw.fallback_source),
        primaryValidUntil: raw.primary_valid_until || undefined,
        fallbackValidUntil: raw.fallback_valid_until || undefined,
        validForDays: daysUntil(raw.primary_valid_until),
    };
}

async function rawThroughputSnapshot(): Promise<ThroughputSnapshot> {
    try {
        const body = await invoke<string>('throughput_snapshot');
        const j = JSON.parse(body) as {
            up_bps: number | null;
            down_bps: number | null;
            window_ms: number;
        };
        return {
            upBytesPerSec: j.up_bps ?? null,
            downBytesPerSec: j.down_bps ?? null,
            windowMs: j.window_ms,
        };
    } catch {
        // The call failed, so we know nothing about throughput. Zero is
        // a measurement; null is the truth.
        return { upBytesPerSec: null, downBytesPerSec: null, windowMs: 1000 };
    }
}

// ---- backend implementation

export class TauriContract implements D2Contract {
    // Routes whose summary could not be read, and when to ask again
    // (lib/missingRoutes.ts). Second phone pass: after the store was
    // reset the engine still named the route it had last been asked
    // for, and every 2 s poll of every page asked the store for its
    // summary — `sql: no rows in result set`, logged each time, for a
    // route that was never coming back.
    private missing = new MissingRoutes();

    // AC-37-launch: the route list, read once before the first summary
    // of this run; what it holds exists. It is NOT proof that a route it
    // leaves out is gone: Go AvailableRoutes skips revoked routes
    // (d2_summaries.go) while RouteSummary still returns them, so a
    // revoked active route would read as gone for the whole run. A route
    // the list leaves out is therefore asked once; only a summary with
    // no row, beside this list, says it is gone (and spares the second
    // list read that a failed summary otherwise costs).
    private launchList: Promise<string[] | undefined> | null = null;
    private launchChecked = false;

    /** The launch list for calls of the first poll, `undefined` after
     *  that or when it could not be read. */
    private async launchIds(): Promise<string[] | undefined> {
        if (this.launchChecked) return undefined;
        this.launchList ??= rawAvailableRoutesStrict().then(
            (rows) => rows.map((x) => x.route_id),
            () => undefined,
        );
        const ids = await this.launchList;
        this.launchChecked = true;
        if (ids !== undefined) this.missing.listed(ids);
        return ids;
    }

    private async rawRouteSummary(routeId: string): Promise<RawRouteSummary | null> {
        if (!this.missing.shouldAsk(routeId, Date.now())) return null;
        const atLaunch = await this.launchIds();
        const r = await invokeRouteSummary(routeId);
        if (r && r.route_id) {
            this.missing.found(routeId);
            return r;
        }
        // Could not be read. Is the route gone, or did the store not
        // answer? The list says: read once (the launch list, when this
        // is the first poll), and if it answers without this route there
        // is nothing left to ask for.
        let listed = atLaunch;
        if (listed === undefined) {
            try {
                listed = (await rawAvailableRoutesStrict()).map((x) => x.route_id);
            } catch {
                listed = undefined;
            }
        }
        this.missing.failed(routeId, Date.now(), listed);
        return r;
    }

    /** The route set may have changed (an import, a removal): whatever
     *  was concluded about missing routes is asked afresh. */
    private routesChanged(): void {
        this.missing.clear();
    }

    /** Is the engine's per-network memory about the network the device
     *  is on now? See lib/networkFacts.ts gradesAreForThisNetwork. An
     *  engine that cannot be asked: no. */
    private async knowsHere(d?: Awaited<ReturnType<typeof bridgeDiagnostics>>, vpnStatus?: unknown): Promise<boolean> {
        try {
            const blob = d ?? (await bridgeDiagnostics());
            const android = bridgeIsAndroid();
            const status = !android ? null : vpnStatus !== undefined ? vpnStatus : await bridgeVpnServiceStatus();
            return gradesAreForThisNetwork({ android, network: parseHostNetwork(blob.network), vpnStatus: status });
        } catch {
            return false;
        }
    }

    async connectionSummary(): Promise<ConnectionSummary> {
        const d = await bridgeDiagnostics();
        // Android only (null elsewhere). Never throws.
        const vpnStatus = await bridgeVpnServiceStatus();
        // Desktop only (undefined elsewhere). Never throws.
        const proxy = parseProxyStatus(await bridgeProxyStatus());
        const here = await this.knowsHere(d, vpnStatus);
        // The posture does not advance until the engine has PROVED the
        // route; `route_check` says what is happening meanwhile.
        const routeCheck = parseRouteCheck(d.route_check);
        // ...and `route_running` whether anything is running at all:
        // after a failed connect the posture is Recovery ('connecting')
        // with the engine stopped.
        const routeRunning = parseRouteRunning(d.route_running);
        // ...and `auto` what automatic connect is doing: while it works
        // through its candidates every in-between reading (the failed
        // one torn down, nothing active for a moment) is "connecting".
        const auto = parseAuto(d.auto);
        const state = stateWithAuto(
            connStateWithCheck(
                postureToConnState(d.posture ?? ''),
                routeCheck,
                routeRunning,
            ),
            auto,
        );
        const mode = ((d.mode as ConnMode) ?? 'normal');
        // The active route comes from the engine's MEMORY first
        // (`active_route` in the blob just read). Only an engine that
        // predates the field is asked through diagnostics_explain, which
        // reads — and writes — the route store: when the store stopped
        // answering on the first phone pass, that was the only source,
        // and a working tunnel was drawn as "No route selected".
        let explain: unknown = null;
        if (!diagNamesActiveRoute(d)) {
            try {
                explain = await diagnosticsExplain();
            } catch { /* the store-backed fallback failed; `d` still speaks */ }
        }
        let activeRoute: RouteDisplayRow | undefined;
        // While automatic connect is trying a route, THAT is the route
        // to name; once one is up, the one it reports. The engine's
        // `active_route` is the first answer for everything else.
        const activeId =
            (auto?.state === 'trying' && auto.trying) ||
            (auto?.state === 'connected' && auto.mode && auto.routeId) ||
            pickActiveRouteId(d, explain);
        if (activeId) {
            // The display details (names, trust) do live in the store.
            // When they cannot be read the id still stands: an id-only
            // row marks the connected row and keeps the Connection page
            // from contradicting itself.
            const r = await this.rawRouteSummary(activeId);
            activeRoute =
                r && r.route_id
                    ? rawToRow(r, here)
                    : idOnlyRoute(activeId, d.active_route_family);
        }

        // The engine emits neither `valid_for_days` nor `valid_days` —
        // reading them meant this was always undefined. Derive the day
        // count from the RFC3339 horizon the engine DOES emit, and
        // carry which pointer set is actually in play so the status
        // line stops asserting "using rotated pointers" unconditionally.
        let pointer: PointerRotationSummary | undefined;
        try {
            pointer = toPointerSummary(
                (await pointerRotationStatus()) as RawPointerRotationStatus,
            );
        } catch { /* engine not up yet; claim nothing */ }

        return {
            state,
            mode,
            connectedSinceUnixMs: undefined,
            activeRoute,
            networkLabel: deriveNetworkLabel(d.current_network_id),
            pointerSource: pointer?.primarySource,
            pointerValidDays: pointer?.validForDays,
            netStatusLine: undefined,
            routeCheck,
            // A closed engine vocabulary, used only to pick one of our
            // own sentences; '' (no failure) is "nothing to say".
            routeCheckCategory:
                typeof d.route_check_category === 'string' && d.route_check_category
                    ? d.route_check_category
                    : undefined,
            routeRunning,
            connectRefused: parseConnectRefused(d.connect_refused),
            connectRefusedRoute:
                typeof d.connect_refused_route === 'string' && d.connect_refused_route
                    ? d.connect_refused_route
                    : undefined,
            storeRecovered: d.store_recovered === true,
            ...(typeof d.store_recovered_id === 'string' && d.store_recovered_id
                ? { storeRecoveredId: d.store_recovered_id }
                : {}),
            auto,
            network: parseHostNetwork(d.network),
            routeCountHint: typeof d.route_count === 'number' ? d.route_count : undefined,
            survey: parseSurvey(d.survey) ?? undefined,
            // Android only (null elsewhere): the VPN service's note
            // about a switch that did not take. Never throws.
            // Where there is no service (desktop) — or it has no note —
            // the engine's own record of a switch that went back.
            lastSwitch: parseLastSwitch(vpnStatus) ?? parseSwitchBack(d.switch_back),
            autoFailedNote: parseAutoNote(vpnStatus),
            holding: parseHolding(vpnStatus) || proxyHolding(proxy, routeRunning, routeCheck),
            // F17-D: whether Daal is the phone's Always-on VPN (Android 10
            // and later, while the service runs); undefined elsewhere.
            alwaysOn: parseAlwaysOn(vpnStatus),
            batteryExempt: parseBatteryExempt(vpnStatus),
            // Only 'none' and 'singbox' are meaningful. Anything else —
            // including the absent field an older engine emits — stays
            // undefined so the UI claims nothing rather than accusing a
            // working engine of being a stub.
            //
            // On a desktop, a sing-box engine without proxy mode cannot
            // carry either (lib/proxyMode.ts dataPlaneOf).
            dataPlane: dataPlaneOf(d as unknown as Record<string, unknown>, bridgeIsAndroid()),
            ...(proxy ? { proxy } : {}),
        };
    }

    async whyThisRoute(): Promise<WhyThisRouteSummary | null> {
        try {
            const exp = parseExplanation(await diagnosticsExplain());
            if (!exp) return null;
            const active = await this.rawRouteSummary(exp.pick.route_id);
            if (!active) return null;

            // Did the selector actually compare anything?
            //
            // core/abi/refresh.go's DiagnosticsExplain hands
            // selection.Decide a ONE-ELEMENT Routes slice holding the
            // already-active route. With nothing to reject,
            // `exp.failures` comes back empty on every device — and an
            // empty skipped[] rendered as "the engine weighed your
            // other routes and skipped none", which is a claim no code
            // ever evaluated. The shortlist is the honest witness: if
            // it is smaller than the route set the device actually
            // holds, the comparison did not happen and the answer is
            // null ("not evaluated"), not [] ("nothing was skipped").
            //
            // This test is self-clearing: once Decide is fed the full
            // route set (Wave 3, §5), the shortlist covers it and the
            // real list starts rendering with no change here.
            const here = await this.knowsHere();
            const known = await rawAvailableRoutes();
            const shortlisted = exp.shortlist?.length ?? 0;
            const comparisonRan = known.length > 1 && shortlisted >= known.length;

            let skipped: SkippedRouteEntry[] | null = null;
            if (comparisonRan) {
                skipped = [];
                for (const f of exp.failures ?? []) {
                    const r = await this.rawRouteSummary(f.route_id);
                    if (r) {
                        skipped.push({
                            route: rawToRow(r, here),
                            reason: f.classification,
                            reasonToken: f.tag ?? f.classification,
                        });
                    }
                }
            }

            // Family cooldowns, by contrast, ARE measured: the path
            // manager writes them and export_diagnostics carries them.
            // Surface them so the panel still has something true to say
            // while the per-route comparison is unevaluated.
            const skippedFamilies = await this.skippedFamilies();

            return {
                active: rawToRow(active, here),
                reasonText: exp.reason ?? '',
                skipped,
                skippedFamilies: skippedFamilies ?? undefined,
                decisionId: exp.decision_id,
            };
        } catch {
            return null;
        }
    }

    // The old body read three keys the engine has never emitted and
    // defaulted the most important one to success:
    //   rotatedSuccessfully: pr.ok ?? true
    // core/bootstrap/pointer_rotation.go's PointerRotationStatus has no
    // `ok` field, no `last_rotated_unix_ms` and no `valid_for_days`, so
    // every device rendered "Pointers rotated successfully. Valid for 0
    // more days." — a success claim manufactured entirely from missing
    // data. This version projects only keys the Go struct marshals.
    async pointerRotation(): Promise<PointerRotationSummary | null> {
        try {
            return toPointerSummary(
                (await pointerRotationStatus()) as RawPointerRotationStatus,
            );
        } catch {
            return null;
        }
    }

    async routeHealth(): Promise<RouteHealthDisplayRow[]> {
        const d = await bridgeDiagnostics();
        const here = await this.knowsHere(d);
        const out: RouteHealthDisplayRow[] = [];
        for (const r of d.route_health ?? []) {
            const summary = await this.rawRouteSummary(r.route_id);
            const label = summary
                ? `${summary.publisher_name} · ${summary.route_nickname}`
                : r.route_id;
            // Honest value only — never fabricate a number the engine
            // didn't produce. The old fallback of 0 leaked into
            // deriveSeverity() and painted a red "0%" bar on a route
            // nobody had ever tried. Absent stays absent; the renderer
            // shows "not measured yet" instead of a bar.
            const pct =
                typeof summary?.health_pct === 'number'
                    ? summary.health_pct
                    : undefined;
            out.push({
                routeId: r.route_id,
                label,
                pct,
                severity: pct === undefined ? undefined : deriveSeverity(pct),
                measured: here ? parseMeasured(summary?.measured) : undefined,
                proven: !!summary?.proven,
            });
        }
        return out;
    }

    async availableRoutes(): Promise<RouteDisplayRow[]> {
        const [raw, here] = await Promise.all([rawAvailableRoutes(), this.knowsHere()]);
        return raw.map((r) => rawToRow(r, here));
    }

    async routeSummary(routeId: string): Promise<RouteDisplayRow | null> {
        const r = await this.rawRouteSummary(routeId);
        return r ? rawToRow(r, await this.knowsHere()) : null;
    }

    async throughputSnapshot(): Promise<ThroughputSnapshot> {
        return rawThroughputSnapshot();
    }

    async statusPagePayload(): Promise<StatusPagePayload> {
        const [connection, why, pointer, routeHealthRows] = await Promise.all([
            this.connectionSummary(),
            this.whyThisRoute(),
            this.pointerRotation(),
            this.routeHealth(),
        ]);
        const rawDiagnosticsJson = await bridgeExportDiag();
        return {
            connection,
            why,
            pointer,
            routeHealth: routeHealthRows,
            rawDiagnosticsJson,
        };
    }

    async connect(routeId: string): Promise<void> {
        return bridgeConnect(routeId);
    }

    // The main button and "Back to automatic": over every route. A file's
    // scope left armed by a "Connect with this file" that never reached
    // the engine (the VPN permission refused) is disarmed first, so this
    // connect is never silently limited to that file.
    async connectAuto(): Promise<AutoConnectResult | null> {
        await disarmAutoScope();
        return parseAutoResult(await bridgeConnectAuto());
    }

    // The scope is armed in the engine of this process; on Android the
    // VPN service's automatic connect (vpn_start with no route) takes it.
    // An engine without the call: the ordinary automatic connect, never
    // a connect by hand (that would pin one way). Any other failure to
    // arm is thrown (the page says the action failed): connecting
    // through every file's routes is not what the person asked for.
    async connectAutoWithin(routeIds: string[]): Promise<AutoConnectResult | null> {
        let armed = false;
        try {
            await invoke<number>('set_auto_scope', { routeIds });
            armed = true;
        } catch (e) {
            if (!autoScopeMissing(e)) throw e;
        }
        try {
            return parseAutoResult(await bridgeConnectAuto());
        } catch (e) {
            if (armed) await disarmAutoScope();
            throw e;
        }
    }

    async backupCheck(routeId: string): Promise<DrillAnswer> {
        try {
            return parseDrill(await invoke<string>('relaypack_refresh', { relayPackId: drillRequest(routeId) }));
        } catch {
            return { outcome: 'unavailable', retryAfterS: 0 };
        }
    }

    async routesStrict(): Promise<RouteDisplayRow[] | undefined> {
        try {
            const raw = await rawAvailableRoutesStrict();
            this.missing.listed(raw.map((r) => r.route_id));
            const here = await this.knowsHere();
            return raw.map((r) => rawToRow(r, here));
        } catch {
            return undefined;
        }
    }

    async disconnect(): Promise<void> {
        return bridgeDisconnect();
    }

    async setMode(mode: ConnMode): Promise<void> {
        return bridgeSetMode(mode as BridgeMode);
    }

    async panicWipe(): Promise<void> {
        this.routesChanged();
        // The webview's own records of what this phone held (publisher
        // fingerprints, the hand-picked route id) first: the engine's
        // wipe does not reach them, and they must be gone even if the
        // call below fails or the app is killed in the middle of it.
        clearLocalTraces();
        // F17: stop the VPN first. On Android that is the person's own
        // Disconnect, which clears the service's saved wish to stay on
        // and cancels its watchdog job; without it the job could
        // reconnect, or post its "Off" notification, after the wipe.
        // Best effort: a stop that fails must not keep the wipe from
        // running.
        try {
            await bridgeDisconnect();
        } catch { /* nothing was running, or the engine is gone already */ }
        await invoke<void>('panic_wipe');
        // Once more at the end: anything a page wrote while the wipe ran
        // (a poll, a timer) goes too. The page is then loaded afresh
        // (shell/afterErase.ts), which clears again and tells the shell
        // once the clear has had time to reach the disk.
        clearLocalTraces();
    }

    async exportDiagnostics(): Promise<string> {
        return bridgeExportDiag();
    }

    // Test mode (specs/field-test-v1.md §10, §11.4). Both commands run on
    // the shell's blocking pool. An engine without the export, one not
    // started yet, or any other failure is test mode off: nothing on the
    // screens changes and nothing about connecting does.
    async fieldTestStatus(): Promise<FieldTestStatus> {
        try {
            return parseFieldTestStatus(await invoke<string>('fieldtest_status'));
        } catch {
            return FIELD_TEST_OFF;
        }
    }

    async fieldTestReport(): Promise<FieldTestReport> {
        try {
            return parseFieldTestReport(await invoke<string>('fieldtest_report'));
        } catch {
            return { kind: 'refused', reason: 'error' };
        }
    }

    async diagnostics(): Promise<DiagnosticsBlob> {
        const d = await bridgeDiagnostics();
        return {
            version: d.version,
            mode: String(d.mode),
            posture: d.posture,
            state: d.state,
            why: d.why,
            routeCount: d.route_count,
            bucket: d.bucket,
            currentNetworkId: d.current_network_id,
            secretsUnlocked: d.secrets_unlocked,
            storageProfile: d.storage_profile,
            sessionAllowsBulkCapable: d.session_allows_bulk_capable,
            experimentalFamiliesEnabled:
                typeof d.experimental_families_enabled === 'boolean' ? d.experimental_families_enabled : undefined,
        };
    }

    async versionInfo(): Promise<VersionInfo> {
        const v = await bridgeVersionInfo();
        return { engineVersion: v.engine_version, guiVersion: v.gui_version };
    }

    async heartbeatTick(): Promise<boolean> {
        return bridgeHeartbeat();
    }

    async subscriptionList(): Promise<SubscriptionRow[]> {
        const rows = await bridgeSubList();
        return rows.map((r) => ({
            subscriptionId: r.subscription_id,
            publisherId: r.publisher_id,
            displayName: r.display_name,
            profileTitle: r.profile_title,
            lastRefreshBucket: r.last_refresh_bucket,
            lastRefreshOutcome: r.last_refresh_outcome,
            lastGoodRefreshBucket: r.last_good_refresh_bucket,
        }));
    }

    async subscriptionAdd(req: AddSubscriptionRequest): Promise<string> {
        this.routesChanged();
        return bridgeSubAdd({
            publisher_fingerprint: req.publisherFingerprint,
            url: req.url,
            display_name: req.displayName,
        });
    }

    async subscriptionRemove(subscriptionId: string): Promise<void> {
        this.routesChanged();
        return bridgeSubRemove(subscriptionId);
    }

    async routeDelete(routeId: string): Promise<void> {
        this.routesChanged();
        await bridgeRouteDelete(routeId);
        forgetRoute(routeId);
    }

    async publisherDelete(publisherId: string): Promise<number> {
        this.routesChanged();
        const n = await bridgePublisherDelete(publisherId);
        // The fingerprint written down at import says whose file this
        // phone held; it goes with the publisher. (A pin on one of its
        // routes is dropped by the page: effectivePin.)
        forgetPublisher(publisherId);
        return n;
    }

    async subscriptionRefresh(subscriptionId: string, timeoutMs: number): Promise<string> {
        this.routesChanged();
        return bridgeSubRefresh(subscriptionId, timeoutMs);
    }

    async previewBundle(path: string): Promise<PreviewedBundle> {
        const p = await bridgePreviewBundle(path);
        return {
            fingerprintHex: p.fingerprint_hex,
            fingerprintEN: p.fingerprint_en,
            fingerprintFA: p.fingerprint_fa,
            fingerprintVisualDataUri: p.fingerprint_visual_data_uri,
            publisherName: p.publisher_name,
            bundleId: p.bundle_id,
            specVersion: p.spec_version,
            routeCount: p.route_count,
        };
    }

    async importSbp(path: string): Promise<string> {
        this.routesChanged();
        return bridgeImportSbp(path);
    }

    // Step 11: pasted text. Same verification, same verdict JSON —
    // the only difference is how the bytes reached the phone.
    async importSbpBytes(text: string): Promise<string> {
        this.routesChanged();
        return bridgeImportSbpBytes(text);
    }

    async resolveTrustPrompt(fingerprintHex: string, decision: TrustDecision): Promise<string> {
        this.routesChanged();
        return bridgeResolveTrustPrompt(fingerprintHex, decision);
    }

    // ---- v0.2.x extras ----------------------------------------------

    async schedulerStatus(): Promise<SchedulerStatus> {
        try {
            const json = await invoke<string>('scheduler_status');
            return { json };
        } catch {
            return { json: '' };
        }
    }

    async statsRedacted(): Promise<StatsRedacted> {
        try {
            const json = await invoke<string>('stats_redacted');
            return { json };
        } catch {
            return { json: '' };
        }
    }

    async lifecycleEvent(token: LifecycleToken): Promise<void> {
        await invoke<void>('lifecycle_event', { token });
    }

    async setShellLocale(locale: string): Promise<void> {
        // Android has no tray and no shell prefs.
        if (bridgeIsAndroid()) return;
        await invoke<void>('set_shell_locale', { locale });
    }

    async autostartStatus(): Promise<AutostartStatus> {
        return parseAutostart(await invoke<unknown>('autostart_status'));
    }

    async autostartSet(on: boolean): Promise<AutostartStatus> {
        return parseAutostart(await invoke<unknown>('autostart_set', { on }));
    }

    async applyCooldown(
        routeId: string,
        durationMs: number,
        _reason: string,
    ): Promise<void> {
        await invoke<void>('apply_cooldown', {
            routeId,
            seconds: Math.max(1, Math.round(durationMs / 1000)),
        });
    }

    async setRouteBudget(routeId: string, budgetTag: string): Promise<string> {
        return invoke<string>('set_route_budget', { routeId, budgetTag });
    }

    async probeUdp(timeoutMs: number): Promise<ProbeResult> {
        return toProbeResult(await invoke<number>('probe_udp', { timeoutMs }));
    }
    async probeDns(timeoutMs: number): Promise<ProbeResult> {
        return toProbeResult(await invoke<number>('probe_dns', { timeoutMs }));
    }
    async probeTcp443(timeoutMs: number): Promise<ProbeResult> {
        return toProbeResult(await invoke<number>('probe_tcp443', { timeoutMs }));
    }

    // The webview's own, poor network fact (a browser online/offline
    // event). On Android the VPN service reports the real one while it
    // runs; this call then stays silent rather than overwrite it
    // (lib/networkFacts.ts). '' = nothing was sent.
    async networkChanged(kind: string, carrier: string, ssid: string): Promise<string> {
        const android = bridgeIsAndroid();
        const vpnStatus = android ? await bridgeVpnServiceStatus() : null;
        if (!webviewMayReportNetwork({ android, vpnStatus })) return '';
        return invoke<string>('network_changed', { kind, carrier, ssid });
    }

    async setAllowBulkCapable(allow: boolean): Promise<void> {
        await invoke<void>('set_allow_bulk_capable', { allow });
    }

    async bootstrapStatus(): Promise<BootstrapStatus> {
        try {
            const json = await invoke<string>('bootstrap_status');
            return { json };
        } catch {
            return { json: '' };
        }
    }

    async setAutoPromotion(enabled: boolean): Promise<void> {
        await invoke<void>('set_auto_promotion', { enabled });
    }
    async setExperimentalFamiliesEnabled(enabled: boolean): Promise<void> {
        await invoke<void>('set_experimental_families_enabled', { enabled });
    }

    async loadedWasmModules(): Promise<string[]> {
        try {
            const raw = await invoke<string>('loaded_wasm_modules');
            const parsed = JSON.parse(raw) as Array<{ slug?: string }>;
            return parsed.map((m) => m.slug ?? '').filter(Boolean);
        } catch {
            return [];
        }
    }
    async wasmKillSwitchPubkey(): Promise<string> {
        try { return await invoke<string>('wasm_kill_switch_pubkey'); }
        catch { return ''; }
    }

    // engine_uri_detect returns `{"hits":[{Scheme,URI,Preview}]}` —
    // core/abi/share.go:307 marshals a []share.ClipboardHit, and
    // ClipboardHit carries no json tags, so the keys are Go field names.
    // This used to be parsed as `{kind, payload}`, keys the engine has
    // never emitted, so `kind` was always '' and the paste box reported
    // "nothing recognised" for every valid URI a user pasted.
    async uriDetect(text: string): Promise<UriDetectResult> {
        const raw = await invoke<string>('uri_detect', { text });
        try {
            const parsed = JSON.parse(raw) as {
                hits?: Array<{ Scheme?: string; URI?: string; Preview?: string }>;
            };
            return {
                hits: (parsed.hits ?? []).map((h) => ({
                    scheme: h.Scheme ?? '',
                    uri: h.URI ?? '',
                    preview: h.Preview ?? '',
                })),
                raw,
            };
        } catch {
            return { hits: [], raw };
        }
    }
    async uriImport(rawUri: string): Promise<UriImportResult> {
        this.routesChanged();
        const raw = await invoke<string>('uri_import', { rawUri });
        try {
            const parsed = JSON.parse(raw) as {
                fingerprint_hex?: string;
                bundle_id?: string;
                error?: string;
            };
            return {
                fingerprintHex: parsed.fingerprint_hex,
                bundleId: parsed.bundle_id,
                error: parsed.error,
                raw,
            };
        } catch {
            return { raw };
        }
    }

    // ---- D-2 Connections page (M1: derive client-side) -------------
    //
    // Until the engine grows a dedicated `list_publishers` aggregator
    // (deferred to M5 alongside FRP-11 cell labels), the tree is built
    // from the same data the old Routes + Sources pages already
    // consume. No new engine commands; ABI stays frozen.

    async listPublishers(): Promise<PublisherTreeRow[]> {
        // The routes are the page: if they cannot be listed this
        // rejects, and the page says so. The subscription rows only
        // decorate them (a name, a last-refresh line), so a failure
        // there costs the decoration and not the routes — on the first
        // phone pass a failed subscription_list blanked the whole page
        // while every route was still usable.
        const [routes, subs, skipped] = await Promise.all([
            rawAvailableRoutesStrict().then(async (raw) => {
                // Also the page's refresh after an import that did not
                // go through this class (the QR lane): what is listed
                // exists.
                this.missing.listed(raw.map((r) => r.route_id));
                const here = await this.knowsHere();
                return raw.map((r) => rawToRow(r, here));
            }),
            this.subscriptionList().catch((e): SubscriptionRow[] => {
                console.warn('daal: subscription list unavailable:', errorText(e));
                return [];
            }),
            this.skippedFamilies(),
        ]);
        // Cells carry no label: the in-memory label stub had no screen
        // and no engine store behind it (T1).
        return buildPublisherTree(routes, subs, skipped, () => '');
    }

    // Real data, from the real producer.
    //
    // This used to invoke a `skipped_families` Tauri command that DOES
    // NOT EXIST (there is no such #[tauri::command] anywhere in
    // src-tauri), so every call threw and returned []. That silently
    // meant: no family ever showed a cooled badge, and the burn-pressure
    // detector below was fed an empty list forever.
    //
    // The path manager's snapshot has been in the diagnostics blob the
    // whole time — core/abi/abi.go:603 emits `skipped_families` from
    // `c.pm.SkippedFamilies()`. Read it there.
    //
    // Returns null (not []) when the blob carries no `skipped_families`
    // key at all, which is the difference between "the engine says no
    // family is cooled" and "the engine did not answer".
    async skippedFamilies(): Promise<SkippedFamilyRow[]> {
        return (await this.rawSkippedFamilies()) ?? [];
    }

    private async rawSkippedFamilies(): Promise<SkippedFamilyRow[] | null> {
        try {
            const d = await bridgeDiagnostics();
            if (!Array.isArray(d.skipped_families)) return null;
            return d.skipped_families.map((p) => ({
                family: p.family,
                // pathmanager.SkippedFamily omits ladder_step when 0.
                ladderStep: p.ladder_step ?? 0,
                // Go marshals time.Time as RFC3339, not epoch ms.
                untilUnixMs: p.until ? Date.parse(p.until) || undefined : undefined,
                reasonTag: p.reason,
            }));
        } catch {
            return null;
        }
    }

    // Feeds the detector null when the engine did not answer, so the
    // verdict comes back `evaluated:false` rather than a confident
    // "no burn pressure" derived from an empty list nobody produced.
    async burnpressureVerdict(): Promise<BurnpressureVerdict> {
        return deriveBurnpressureVerdict(await this.rawSkippedFamilies());
    }
}
