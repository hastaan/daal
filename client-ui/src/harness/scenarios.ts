// scenarios.ts — typed catalog of every harness state.
//
// Each scenario is one fully-populated payload for a screen ×
// connection-state combination. The catalog is single-source-of-truth
// for:
//   - HarnessContract (consumes scenario data)
//   - DevPicker (renders the scenario list in dev)
//   - tools/screenshot-harness.mjs (iterates over the list)
//
// Adding a new scenario: append to SCENARIOS, and it picks up in all
// three consumers.

// `last` as the real engine sends it (Unix seconds of an hour) and the
// app shows it — not a hand-written string the engine never produces.
import { lastBucketText } from '../lib/measured';
import type { NetTestFake } from './netTestFake';
import type {
    ConnectionSummary,
    PointerRotationSummary,
    RouteDisplayRow,
    RouteHealthDisplayRow,
    SkippedFamilyRow,
    ThroughputSnapshot,
    WhyThisRouteSummary,
} from '../contract/D2Contract';

// ---- canned routes ----

const ROUTE_PARS_RESCUE_03: RouteDisplayRow = {
    routeId: 'pars-rescue-03',
    publisherId: 'pars-relays',
    publisherName: 'Pars Relays',
    routeNickname: 'Rescue 03',
    trustClass: 'trusted',
    family: 'websocket-tls',
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    healthPct: 96,
    sourceName: 'Pars Relays',
};

const ROUTE_PARS_RESCUE_01: RouteDisplayRow = {
    routeId: 'pars-rescue-01',
    publisherId: 'pars-relays',
    publisherName: 'Pars',
    routeNickname: 'Rescue 01',
    trustClass: 'trusted',
    family: 'hysteria2',
    familyMaturity: 'stable',
    inCooldown: true,
    budgetExhausted: true,
    healthPct: 64,
    sourceName: 'Pars Relays',
};

const ROUTE_FRIEND_MAY6: RouteDisplayRow = {
    routeId: 'friend-may-6',
    publisherId: 'friend',
    publisherName: 'Friend',
    routeNickname: 'May 6',
    trustClass: 'pinned',
    family: 'vless-reality',
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    healthPct: 28,
    // No sourceName → renders as "pinned manually".
};

const ROUTE_EMERGENCY_K3F: RouteDisplayRow = {
    routeId: 'emergency-k3f',
    publisherId: 'emergency',
    publisherName: 'Emergency',
    routeNickname: 'K3F',
    trustClass: 'unknown',
    family: 'naive',
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    healthPct: 50,
    sourceName: 'Emergency Bulletin',
};

// What a route ACTUALLY looks like on a fresh install after the Wave-1
// honesty pass: the engine has observed nothing, so every measured
// field is absent rather than zero. Keep this scenario — it is the one
// that catches a regression back to fabricated defaults.
const ROUTE_FRESH_UNMEASURED: RouteDisplayRow = {
    routeId: 'fresh-import-01',
    publisherId: 'pars-relays',
    publisherName: 'Pars Relays',
    routeNickname: 'Just imported',
    trustClass: 'pinned',
    family: 'vless-reality',
    familyMaturity: 'stable',
    // inCooldown / budgetExhausted / healthPct deliberately absent.
    proven: false,
    sourceName: 'Pars Relays',
};

// A family this build cannot dial. The chip must say so rather than
// showing the ⚡ "experimental" badge, which would invite the user to
// flip a gate that changes nothing.
const ROUTE_UNSUPPORTED_WG: RouteDisplayRow = {
    routeId: 'legacy-wg-01',
    publisherId: 'pars-relays',
    publisherName: 'Pars Relays',
    routeNickname: 'Old WG',
    trustClass: 'pinned',
    family: 'wireguard',
    familyMaturity: 'unsupported',
    proven: false,
};

// Four ways from one file, as an engine that MEASURES reports them on
// the network the phone is on now (`measured`, lib/measured.ts): one
// that works well here, one that works slowly, one that did not work
// here last time, one never tried here. The harness's own automatic
// connect reads these the way the engine reads its memory: the one
// that carried here goes first, alone.
const way = (
    n: number,
    nickname: string,
    family: string,
    measured: RouteDisplayRow['measured'],
): RouteDisplayRow => ({
    routeId: `tehran-way-${n}`,
    publisherId: 'pars-relays',
    publisherName: 'Pars Relays',
    routeNickname: nickname,
    trustClass: 'trusted',
    family,
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    measured,
    sourceName: 'Pars Relays',
});

const WAY_GOOD = way(1, 'Way 1', 'vless-reality', {
    grade: 'good', setupMs: 320, samples: 9, carried: 9, failed: 0, last: lastBucketText(1795082400),
});
const WAY_SLOW = way(2, 'Way 2', 'websocket-tls', {
    grade: 'slow', setupMs: 5200, samples: 4, carried: 3, failed: 1, last: lastBucketText(1795035600),
});
const WAY_FAILING = way(3, 'Way 3', 'hysteria2', {
    grade: 'failing', samples: 3, carried: 0, failed: 3, last: lastBucketText(1795078800),
});
const WAY_UNTRIED = way(4, 'Way 4', 'naive', {
    grade: 'unknown', samples: 0, carried: 0, failed: 0,
});
const MEASURED_ROUTES: RouteDisplayRow[] = [WAY_GOOD, WAY_SLOW, WAY_FAILING, WAY_UNTRIED];

// The same file on a network the phone has never been on: nothing is
// remembered, so automatic connect tries two at a time. The first two
// do not get through here (`healthPct` below 50 is the harness's "does
// not work here"); one of the second pair does.
const NEW_NETWORK_ROUTES: RouteDisplayRow[] = [
    { ...way(1, 'Way 1', 'hysteria2', { grade: 'unknown', samples: 0, carried: 0, failed: 0 }), healthPct: 10 },
    { ...way(2, 'Way 2', 'vless-reality', { grade: 'unknown', samples: 0, carried: 0, failed: 0 }), healthPct: 10 },
    way(3, 'Way 3', 'tuic', { grade: 'unknown', samples: 0, carried: 0, failed: 0 }),
    way(4, 'Way 4', 'websocket-tls', { grade: 'unknown', samples: 0, carried: 0, failed: 0 }),
];

// One file as a real relay makes it (the Files tab, lib/fileFacts.ts):
// the publisher's relay names its ways r1..r4, two of them are the same
// kind, and the engine has seen each one differently on this network —
// one carried fast, one carried slowly, one failed three times and is
// resting, one is an experimental kind never tried here.
const RELAY_REST_UNTIL = Date.now() + 38 * 60 * 1000;
/** The engine's hour bucket `h` hours back, as parseMeasured keeps it. */
const lastHour = (h: number) => {
    const unix = Math.floor(Date.now() / 3600_000) * 3600 - h * 3600;
    return { last: lastBucketText(unix), lastUnix: unix };
};
const relayWay = (n: number, family: string, over: Partial<RouteDisplayRow>): RouteDisplayRow => ({
    routeId: `test-r${n}`,
    publisherId: 'b7e1c2d4f9a03e55',
    publisherName: 'Test',
    routeNickname: `r${n}`,
    trustClass: 'trusted',
    family,
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    ...over,
});
const RELAY_R1 = relayWay(1, 'vless-reality', {
    healthPct: 94,
    proven: true,
    measured: { grade: 'good', setupMs: 380, samples: 7, carried: 7, failed: 0, ...lastHour(0) },
});
const RELAY_R2 = relayWay(2, 'vless-reality', {
    healthPct: 71,
    proven: true,
    measured: { grade: 'slow', setupMs: 2600, samples: 4, carried: 3, failed: 1, ...lastHour(2) },
});
const RELAY_R3 = relayWay(3, 'hysteria2', {
    healthPct: 22,
    inCooldown: true,
    cooldownUntilUnixMs: RELAY_REST_UNTIL,
    measured: { grade: 'failing', samples: 3, carried: 0, failed: 3, ...lastHour(1) },
});
const RELAY_R4 = relayWay(4, 'tuic', {
    familyMaturity: 'experimental',
    measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 },
});
// A second file, from a subscription, with names of its own.
const SUB_WAY = (n: number, nickname: string, family: string, over: Partial<RouteDisplayRow>): RouteDisplayRow => ({
    routeId: `pars-sub-${n}`,
    publisherId: 'pars-relays',
    publisherName: 'Pars Relays',
    routeNickname: nickname,
    trustClass: 'trusted',
    family,
    familyMaturity: 'stable',
    inCooldown: false,
    budgetExhausted: false,
    sourceName: 'Pars Relays',
    ...over,
});
const RELAY_FILE_ROUTES: RouteDisplayRow[] = [
    RELAY_R1,
    RELAY_R2,
    RELAY_R3,
    RELAY_R4,
    SUB_WAY(1, 'Rescue 03', 'websocket-tls', {
        healthPct: 88,
        proven: true,
        measured: { grade: 'ok', setupMs: 1150, samples: 2, carried: 2, failed: 0, ...lastHour(5) },
    }),
    SUB_WAY(2, 'shadowsocks', 'shadowsocks', {
        familyMaturity: 'experimental',
        measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 },
    }),
    SUB_WAY(3, 'Old WG', 'wireguard', { familyMaturity: 'unsupported' }),
];
// The same two files when the engine has no record for the network the
// phone is on now (the VPN service is not running): no `measured` block
// at all, so nothing is said about "here".
const RELAY_FILE_ROUTES_NO_NETWORK: RouteDisplayRow[] = RELAY_FILE_ROUTES.map(({ measured: _m, ...r }) => r);
// The relay file holding both backup update routes (round 3a), and what
// a check of them answers on a network where GitHub works, Google and
// the other mirrors answered with nothing new, and DNS did not answer.
const BACKUP_FILE_ROUTES: RouteDisplayRow[] = RELAY_FILE_ROUTES.map((r) =>
    r.publisherName === 'Test' ? { ...r, backupRoutes: ['gittag', 'dns'] } : r,
);
const BACKUP_CHECK_ANSWER = {
    outcome: 'unchanged',
    retry_after_s: 0,
    drill: {
        github: { result: 'verified' },
        google: { result: 'nothing_new' },
        goproxy: { result: 'skipped', reason: 'budget' },
        jsdelivr: { result: 'nothing_new' },
        dns: { result: 'failed' },
    },
};
const RELAY_AUTO_ON_R1 = {
    state: 'connected' as const,
    mode: true,
    trying: '',
    index: 0,
    total: 0,
    tried: [{ routeId: RELAY_R1.routeId, family: RELAY_R1.family, result: 'carried' as const, category: '', setupMs: 380 }],
    verdict: '',
    routeId: RELAY_R1.routeId,
};

// ---- scenario type ----

export type ScreenId =
    | 'connection'
    | 'network'
    | 'status'
    | 'settings'
    | 'publisher'
    | 'onboarding'
    | 'modal';

export interface Scenario {
    /** URL key — what shows up after ?harness=. */
    id: string;
    /** Short title displayed in DevPicker. */
    title: string;
    /** Top-level screen this scenario exercises. */
    screen: ScreenId;
    /** Optional grouping (e.g. "connected", "error", "empty"). */
    state?: string;
    /** Optional initial route the app should land on, e.g. '/routes'. */
    initialRoute?: string;

    connection: ConnectionSummary;
    why?: WhyThisRouteSummary;
    pointer?: PointerRotationSummary;
    routeHealth?: RouteHealthDisplayRow[];
    availableRoutes?: RouteDisplayRow[];
    throughput?: ThroughputSnapshot;
    rawDiagnosticsJson?: string;
    // v0.2.x — extras consumed by HarnessContract for the full
    // plumbing pass. All optional; defaults live in the contract.
    schedulerStatusJson?: string;
    statsRedactedJson?: string;
    bootstrapStatusJson?: string;
    wasmModules?: string[];
    wasmKillSwitchPubkey?: string;
    skippedFamilies?: SkippedFamilyRow[];
    /** The pretend Tauri shell (publisherFake.ts) and the taps that open
     *  the screen. Absent: the page behaves exactly as before. */
    fake?: FakeShell;
    /** Developer mode held on for this page (never stored). */
    dev?: boolean;
    /** What "Check the backup update routes" answers, as the engine's
     *  JSON (`outcome`, `retry_after_s`, `drill`). Absent: the check
     *  answers as an engine without it would. */
    backupCheck?: unknown;
    /** The erase is refused by the engine (UX-26). */
    panicWipeFails?: boolean;
    /** Taps on a plain scenario (no fake shell), after the screen that
     *  shell/harnessStart.ts opens has drawn (driver.ts runPlainDrive). */
    steps?: DriveStep[];
}

/** One tap or wait on the way to a screen (driver.ts names the
 *  targets: `btn:`, `key:`, `css:`, `text:`). */
export type DriveStep =
    | { click: string; nth?: number; optional?: boolean }
    | { type: string; text: string; nth?: number }
    | { waitFor: string; nth?: number }
    | { scroll: string; nth?: number }
    | { sleep: number }
    /** Stop the page's timers (after the target shows, or at once). */
    | { freeze: true | string }
    /** Stop only its long timers (3 s and up, or this many ms and up):
     *  a notice stays up after the next tap, a hand-off waits. */
    | { keep: true | number }
    /** Developer mode on or off for this page from here (driver.ts). */
    | { dev: boolean }
    /** Press and keep holding (a pointer down with no release) for `ms`:
     *  the erase button's five-second hold. */
    | { hold: string; ms: number };

/** What the fake shell holds, and how to reach the screen. */
export interface FakeShell {
    /** `two`: one working relay with three people (one removed), and
     *  one setup that never finished. `one`: only the working relay (the
     *  Publisher tab opens it directly). `none`: a first run. */
    relays: 'two' | 'one' | 'none';
    /** `missing` (CALM-TEXT, publisher-daily): two people and the file
     *  for everyone are not on the server (the renew banner shows). */
    health?: 'good' | 'way_failing' | 'unreachable' | 'missing';
    /** CERT-90D: the relay's own certificate (`soon`: 12 days left and
     *  it does not renew; `ended`: the date has passed; `renews`: 80
     *  days left and the relay renews it). Absent: the check did not see
     *  it (an older shell). */
    cert?: 'soon' | 'ended' | 'renews';
    /** M-NO-UPGRADE: the relay runs older relay software. */
    olderRelay?: boolean;
    /** NAME-HELLO: the relay was built with a site name, and the switch
     *  is `on` or `off`; `fails`: on, and changing it fails. */
    siteName?: 'on' | 'off' | 'fails';
    /** PB-1: Baba was restored from a backup and waits for an answer. */
    waiting?: boolean;
    /** PB-2: the relay lets in someone this phone has no row for. */
    relayOnly?: boolean;
    /** The recipient's own Daal address exists already. */
    identity?: 'none' | 'made';
    /** What importing pasted text or a finished QR scan answers
     *  (`partial`: imported, but one way in the file is not usable
     *  on this phone; `partial_newer`: that way needs a newer Daal). */
    importVerdict?: 'imported' | 'partial' | 'partial_newer' | 'trust' | 'trust_no_words' | 'refused' | 'changed';
    /** The engine did not start (`engine_status` says so): Home's first
     *  notice (MUST KEEP 16). */
    engineDown?: boolean;
    /** Pretend to be an Android phone (the share sheet exists, so My
     *  address offers "Send address" first). */
    android?: boolean;
    /** The file the system picker returns ("Choose a file"). */
    picked?: string;
    /** The file Android handed over ("Open with Daal"), taken once. */
    opened?: string;
    /** The relay's check words from the shell (`long`: seven letters
     *  each, the layout's worst case). */
    words?: 'normal' | 'long';
    /** The relay was set up before the words changed: its page shows
     *  "Your check words changed" once. */
    wordsChanged?: boolean;
    /** URL parameters other harness fakes read (`backup=stale`). */
    params?: Record<string, string>;
    /** The network test's pretend engine (harness/netTestFake.ts). */
    netTest?: NetTestFake;
    /** Which tab to open first. */
    open?: 'publisher' | 'network' | 'connection';
    steps?: DriveStep[];
}

// ---- shared fragments ----

const DEFAULT_THROUGHPUT: ThroughputSnapshot = {
    upBytesPerSec: 12 * 1024,
    downBytesPerSec: 318 * 1024,
    windowMs: 1000,
};

const DEFAULT_ROUTE_HEALTH: RouteHealthDisplayRow[] = [
    { routeId: ROUTE_PARS_RESCUE_03.routeId, label: 'Pars Relays · Rescue 03', pct: 96, severity: 'ok' },
    { routeId: ROUTE_PARS_RESCUE_01.routeId, label: 'Pars · Rescue 01', pct: 64, severity: 'warn' },
    { routeId: ROUTE_FRIEND_MAY6.routeId,   label: 'Friend · May 6',  pct: 28, severity: 'bad' },
];

const DEFAULT_AVAILABLE_ROUTES: RouteDisplayRow[] = [
    ROUTE_PARS_RESCUE_03,
    ROUTE_PARS_RESCUE_01,
    ROUTE_FRIEND_MAY6,
    ROUTE_EMERGENCY_K3F,
];

// A device that has taken a rotated pointer set.
const POINTER_OK: PointerRotationSummary = {
    havePersisted: true,
    primarySource: 'persisted',
    fallbackSource: 'persisted',
    primaryValidUntil: new Date(Date.now() + 14 * 86400 * 1000).toISOString(),
    validForDays: 14,
};

// A device still on the pointers compiled into the binary, with no
// expiry reported. This is the common real-world case and it is the one
// that used to render as "Pointers rotated successfully."
const POINTER_EMBEDDED: PointerRotationSummary = {
    havePersisted: false,
    primarySource: 'embedded',
    fallbackSource: 'embedded',
};

const WHY_CONNECTED: WhyThisRouteSummary = {
    active: ROUTE_PARS_RESCUE_03,
    reasonText:
        "Lowest latency among trusted routes; matches the current network's history.",
    skipped: [
        { route: ROUTE_PARS_RESCUE_01, reason: 'rate-limited',       reasonToken: 'rate_limited' },
        { route: ROUTE_FRIEND_MAY6,    reason: 'recent failure',     reasonToken: 'recent_failure' },
        { route: ROUTE_EMERGENCY_K3F,  reason: 'last-resort tier',   reasonToken: 'last_resort_tier' },
    ],
    decisionId: 'harness-decision-001',
};

// What the panel shows today on a real device: the selector was handed
// a one-route slice, so there is no comparison to report. `null`, not
// `[]` — the difference is the whole point of this scenario.
// Home while connected, as a real engine answers today: the selector
// compared nothing (`skipped: null`), and the path manager is resting
// one kind of connection on this network (measured).
const whyLive = (active: RouteDisplayRow, decisionId: string): WhyThisRouteSummary => ({
    active,
    reasonText: `Tunnel up on ${active.routeId}.`,
    skipped: null,
    skippedFamilies: [
        { family: 'hysteria2', ladderStep: 2, untilUnixMs: Date.now() + 9 * 60 * 1000, reasonTag: 'udp_unavailable' },
    ],
    decisionId,
});

// The default file on Home, measured on this network: one way carried
// here quickly before, one did not, two were never tried.
const HOME_ROUTES: RouteDisplayRow[] = [
    { ...ROUTE_PARS_RESCUE_03, measured: { grade: 'good', setupMs: 610, samples: 6, carried: 6, failed: 0 } },
    { ...ROUTE_PARS_RESCUE_01, measured: { grade: 'failing', samples: 3, carried: 0, failed: 3 } },
    { ...ROUTE_FRIEND_MAY6, measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } },
    { ...ROUTE_EMERGENCY_K3F, measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } },
];

const WHY_NOT_EVALUATED: WhyThisRouteSummary = {
    active: ROUTE_FRESH_UNMEASURED,
    reasonText: 'Tunnel up on fresh-import-01.',
    skipped: null,
    skippedFamilies: [{ family: 'hysteria2', ladderStep: 2, reasonTag: 'udp_unavailable' }],
    decisionId: 'harness-decision-002',
};

const CONN_BASE: ConnectionSummary = {
    state: 'disconnected',
    mode: 'normal',
    // The host has told the engine which network this is (on a phone:
    // the VPN service's network callback) — what the rows say about
    // "here" is about this network.
    network: { fromHost: true, kind: 'wifi', validated: 1, metered: 0 },
    networkLabel: 'Wi-Fi',
    pointerValidDays: 14,
};

// ---- taps shared by the fake-shell scenarios (driver.ts) ----

/** From the relay list into the working relay's page. */
const OPEN_RELAY: DriveStep[] = [
    // The working relay's card opens on a tap; its title is the name.
    { click: 'text:Family relay' },
    { waitFor: 'css:[data-testid="health-panel"]' },
    { sleep: 300 },
];

/** Publisher: the relay page's ⋯, then one of its items. */
const relayMenu = (item: string): DriveStep[] => [{ click: 'btn:relay-more' }, { click: `btn:${item}` }];
/** Publisher: the relay page's Danger zone, then "Change address" and
 *  its confirm sheet (the sheet reads the GitHub row as it opens). */
const ADDRESS_SHEET: DriveStep[] = [
    ...OPEN_RELAY,
    { click: 'btn:danger-zone' },
    { scroll: 'btn:address-change' },
    { click: 'btn:address-change' },
    { waitFor: 'css:[data-testid="address-consequence"]' },
    { sleep: 400 },
];
/** The same, then the move itself, to its result sheet. */
const ADDRESS_DONE: DriveStep[] = [
    ...ADDRESS_SHEET,
    { click: 'btn:address-change-go' },
    { waitFor: 'css:[data-testid="address-outcome"]' },
    { sleep: 400 },
];
/** The same, then a move that fails: the explanation in the sheet. */
const ADDRESS_FAILED: DriveStep[] = [
    ...ADDRESS_SHEET,
    { click: 'btn:address-change-go' },
    { waitFor: 'css:[data-testid="address-error"]' },
    { scroll: 'css:[data-testid="address-error"]' },
    { sleep: 400 },
];
/** Publisher: More protection → «Switch to standby» on the Standby
 *  address row, confirm, to the code sheet. */
const STANDBY_SWITCH: DriveStep[] = [
    ...OPEN_RELAY,
    { scroll: 'btn:standby-switch' },
    { click: 'btn:standby-switch' },
    { click: 'btn:confirm-yes' },
    { waitFor: 'css:[data-testid="standby-code-sheet"]' },
    { sleep: 400 },
];
/** Publisher: ⋯ → Keep files working, then «Send» on «Send the update»
 *  (by its data-button: the label is the one word "Send"). */
const KEEP_PUBLISH: DriveStep[] = [
    ...OPEN_RELAY,
    { click: 'btn:relay-more' },
    { click: 'btn:keep' },
    { waitFor: 'btn:keep-send' },
    { scroll: 'btn:keep-send' },
    { click: 'btn:keep-send' },
    { sleep: 900 },
    { keep: true },
];
/** Publisher: the relay list's ⋯, then one of its items. */
// Accounts is a card on the publisher page; the other tools sit in its ⋯.
const relaysMenu = (item: string): DriveStep[] =>
    item === 'accounts' ? [{ click: 'btn:accounts' }] : [{ click: 'btn:more-tools' }, { click: `btn:${item}` }];
/** Publisher: the first person's send button, then a way out. */
const sendPerson = (item: string): DriveStep[] => [{ click: 'btn:person-send', nth: 0 }, { click: `btn:${item}` }];
/** Publisher: the everyone row's send button, then a way out. */
const sendEveryone = (item: string): DriveStep[] => [{ click: 'btn:everyone-send' }, { click: `btn:${item}` }];
/** Publisher with no relay: the empty state's "Start" opens the wizard. */
const START_WIZARD: DriveStep[] = [{ click: 'btn:new-relay' }];

/** Past "Where should your relay live?" (Hetzner is already chosen). */
const WIZARD_TO_KEY: DriveStep[] = [...START_WIZARD, { click: 'btn:wiz-next' }];

/** Hosting key pasted, then on to "name and size". */
const WIZARD_TO_2: DriveStep[] = [
    ...WIZARD_TO_KEY,
    { type: 'css:input', text: 'hcloud_Zx9VtQe1pL4mR7sK2wY8bN3cF6hJ0dA5' },
    { click: 'key:wiz.nav.next' },
];

/** Name and size chosen, on to «More protection (optional)». */
const WIZARD_TO_EXTRAS: DriveStep[] = [
    ...WIZARD_TO_2,
    { sleep: 600 },
    { click: 'key:common.continue' },
    { waitFor: 'key:wiz.step.extras.title' },
];

/** Name and size: the plan step, once the server list has answered
 *  (its rows, or its "could not read" line). */
const WIZARD_TO_PLAN: DriveStep[] = [
    ...WIZARD_TO_2,
    { waitFor: 'btn:existing-server || btn:existing-retry' },
    { sleep: 400 },
];

/** Publisher: Accounts → Servers, once the page has read the accounts. */
const OPEN_SERVERS: DriveStep[] = [
    { click: 'btn:accounts' },
    { click: 'btn:account-servers' },
    {
        waitFor:
            'css:[data-testid="server-place"] || css:[data-testid="servers-account-error"] || css:[data-testid="servers-failed"] || css:[data-testid="servers-no-key"] || css:[data-testid="servers-empty"]',
    },
    { sleep: 400 },
];

/** Servers: Delete on one server, to its confirm. */
const serverDelete = (id: string): DriveStep[] => [
    ...OPEN_SERVERS,
    { scroll: `css:[data-button="server-delete"][data-server="${id}"]` },
    { click: `css:[data-button="server-delete"][data-server="${id}"]` },
    { waitFor: 'css:[data-testid="confirm-body"]' },
    { sleep: 300 },
];

/** The same, confirmed, to the result line over the list. */
const serverDeleted = (id: string): DriveStep[] => [
    ...serverDelete(id),
    { click: 'btn:confirm-yes' },
    { waitFor: 'css:[data-testid="servers-result"]' },
    { sleep: 400 },
];

/** Wizard plan: a tap on one server under "Your existing servers". */
const wizardPick = (id: string, then: string): DriveStep[] => [
    ...WIZARD_TO_PLAN,
    { scroll: `css:[data-button="existing-server"][data-server="${id}"]` },
    { click: `css:[data-button="existing-server"][data-server="${id}"]` },
    { waitFor: then },
    { sleep: 300 },
];

/** The working relay's server on the account (serversFake). */
const HERE_SERVER = '51200001';
const ELSEWHERE_SERVER = '51244410';
const NOT_DAAL_SERVER = '51233320';

/** Something that reads as a pasted connection file (`UEsDB…`). */
const PASTED_FILE =
    'UEsDBBQAAAAIAA' + 'Kx3mQ9vT2bN8pLr4Wc7Zy1Hd6Fg0Js5Ae9Ui2Ok8Tn3Bv7Mq4Xw1Cs6Dp0Ga5Hf9Ej2Il8Ro'.repeat(9);

/** Home with no file: "Add my file" → "Paste text" → the text, which
 *  goes on by itself (detection settles in 400 ms). */
const PASTE: DriveStep[] = [
    { click: 'btn:add-my-file' },
    { click: 'btn:add-paste' },
    { type: 'css:textarea', text: PASTED_FILE },
    { sleep: 900 },
];

// ---- catalog ----

export const SCENARIOS: Scenario[] = [
    // --- Connection ---
    {
        // Automatic: the way that did not work here last time was tried
        // first this time too (its rest had ended) and did not get
        // through; the next one carried.
        id: 'connection-connected',
        title: 'Connection · connected',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            connectedSinceUnixMs: Date.now() - 8078 * 1000,
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: HOME_ROUTES[0],
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 2,
                total: 4,
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply', refined: 'udp_blocked_here' },
                    { routeId: ROUTE_PARS_RESCUE_03.routeId, family: ROUTE_PARS_RESCUE_03.family, result: 'carried', category: '', setupMs: 640 },
                ],
                verdict: 'moved_on',
                routeId: ROUTE_PARS_RESCUE_03.routeId,
            },
        },
        why: whyLive(HOME_ROUTES[0], 'harness-decision-010'),
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: HOME_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
    },
    {
        // The same, with the facts card's Details open: every way and
        // how it did here, the kind being rested, this pass's tries.
        id: 'connection-connected-details',
        title: 'Connection · connected, Details open',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: HOME_ROUTES[0],
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 2,
                total: 4,
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply', refined: 'udp_blocked_here' },
                    { routeId: ROUTE_PARS_RESCUE_03.routeId, family: ROUTE_PARS_RESCUE_03.family, result: 'carried', category: '', setupMs: 640 },
                ],
                verdict: 'moved_on',
                routeId: ROUTE_PARS_RESCUE_03.routeId,
            },
        },
        why: whyLive(HOME_ROUTES[0], 'harness-decision-012'),
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: HOME_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
        steps: [{ click: 'btn:home-details' }, { scroll: 'btn:home-details' }],
    },
    {
        // Ready: four ways, one of which carried on this network before.
        id: 'connection-disconnected',
        title: 'Connection · disconnected',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: HOME_ROUTES,
    },
    {
        id: 'connection-connecting',
        title: 'Connection · connecting',
        screen: 'connection',
        state: 'connecting',
        connection: { ...CONN_BASE, state: 'connecting' },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        id: 'connection-error',
        title: 'Connection · error',
        screen: 'connection',
        state: 'error',
        connection: { ...CONN_BASE, state: 'error' },
        pointer: POINTER_EMBEDDED,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        // Android keeps the VPN closed while it retries (MUST KEEP 18).
        id: 'connection-holding',
        title: 'Connection · holding: other apps have no internet',
        screen: 'connection',
        state: 'connecting',
        connection: { ...CONN_BASE, state: 'connecting', holding: true, routeRunning: false },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        // A desktop keeps the system proxy on Daal while it retries.
        id: 'connection-holding-desktop',
        title: 'Connection · holding on a computer: browsers have no internet',
        screen: 'connection',
        state: 'connecting',
        connection: {
            ...CONN_BASE,
            state: 'connecting',
            holding: true,
            routeRunning: false,
            proxy: { capable: true, listen: '127.0.0.1:23456', system: 'held', backend: 'gnome' },
        },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        // The saved files were reset (MUST KEEP 16, the store notice).
        id: 'home-notice-store',
        title: 'Connection · notice: saved files were reset',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected', storeRecovered: true } as ConnectionSummary,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        // The engine refused the last connect before trying anything.
        id: 'home-notice-refused',
        title: 'Connection · notice: this way failed a moment ago',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected', connectRefused: 'cooldown' },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        // A build with no data plane (MUST KEEP 16).
        id: 'home-notice-no-traffic',
        title: 'Connection · notice: this build cannot carry traffic',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected', dataPlane: 'none' },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        id: 'connection-needs-route',
        title: 'Connection · needs-route',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: [],
    },

    // Automatic connect, as the engine's `auto` block describes it
    // (lib/autoConnect.ts). Canned moments; pressing the main control in
    // any disconnected scenario runs the harness's own small version.
    {
        id: 'connection-auto-trying',
        title: 'Connection · automatic, trying way 2 of 4',
        screen: 'connection',
        state: 'connecting',
        connection: {
            ...CONN_BASE,
            state: 'connecting',
            routeRunning: true,
            routeCheck: 'verifying',
            activeRoute: ROUTE_FRIEND_MAY6,
            auto: {
                state: 'trying',
                mode: true,
                trying: ROUTE_FRIEND_MAY6.routeId,
                index: 2,
                total: 4,
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply' },
                ],
                verdict: '',
                routeId: '',
            },
        },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        id: 'connection-auto-moved',
        title: 'Connection · automatic, connected after moving on',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: ROUTE_PARS_RESCUE_03,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 2,
                total: 4,
                // The way that was up (Hysteria 2) stopped carrying; the
                // engine put it back last ('was_connected') and moved on.
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply', why: 'was_connected' },
                    { routeId: ROUTE_PARS_RESCUE_03.routeId, family: ROUTE_PARS_RESCUE_03.family, result: 'carried', category: '', setupMs: 720, why: 'ranked' },
                ],
                verdict: 'moved_on',
                routeId: ROUTE_PARS_RESCUE_03.routeId,
            },
        },
        why: whyLive(ROUTE_PARS_RESCUE_03, 'harness-decision-013'),
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
    },
    {
        id: 'connection-auto-failed',
        title: 'Connection · automatic, nothing worked',
        screen: 'connection',
        state: 'error',
        connection: {
            ...CONN_BASE,
            state: 'error',
            routeRunning: false,
            auto: {
                state: 'failed',
                mode: false,
                trying: '',
                index: 0,
                total: 3,
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_03.routeId, family: ROUTE_PARS_RESCUE_03.family, result: 'start_failed', category: 'tcp_connect_timeout', refined: 'relay_unreachable' },
                    { routeId: ROUTE_FRIEND_MAY6.routeId, family: ROUTE_FRIEND_MAY6.family, result: 'start_failed', category: 'tcp_connect_timeout', refined: 'relay_unreachable' },
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply' },
                ],
                verdict: 'relay_unreachable',
                routeId: '',
            },
        },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },

    // Measurement, trying two at once, moving for speed, and the phone
    // itself being offline (lib/measured.ts, lib/autoConnect.ts).
    {
        id: 'connection-auto-racing',
        title: 'Connection · automatic, trying two ways at once',
        screen: 'connection',
        state: 'connecting',
        connection: {
            ...CONN_BASE,
            state: 'connecting',
            routeRunning: true,
            routeCheck: 'verifying',
            activeRoute: NEW_NETWORK_ROUTES[2],
            auto: {
                state: 'trying',
                mode: true,
                trying: NEW_NETWORK_ROUTES[2].routeId,
                racing: [NEW_NETWORK_ROUTES[2].routeId, NEW_NETWORK_ROUTES[3].routeId],
                index: 3,
                total: 4,
                tried: [
                    { routeId: NEW_NETWORK_ROUTES[0].routeId, family: 'hysteria2', result: 'not_carrying', category: 'udp_no_reply', racedWith: NEW_NETWORK_ROUTES[1].routeId },
                    { routeId: NEW_NETWORK_ROUTES[1].routeId, family: 'vless-reality', result: 'start_failed', category: 'tcp_connect_timeout', racedWith: NEW_NETWORK_ROUTES[0].routeId },
                ],
                verdict: '',
                routeId: '',
            },
        },
        availableRoutes: NEW_NETWORK_ROUTES,
    },
    {
        // Press the main control: nothing is remembered on this
        // network, so the harness tries two at a time.
        id: 'connection-new-network',
        title: 'Connection · a network never seen before (press to connect)',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: NEW_NETWORK_ROUTES,
    },
    {
        // Press the main control: the way that worked here goes first,
        // alone, and carries.
        id: 'connection-measured',
        title: 'Connection · measured on this network (press to connect)',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: MEASURED_ROUTES,
    },
    {
        id: 'connection-connected-good',
        title: 'Connection · connected, works well here',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 1,
                total: 3,
                tried: [{ routeId: WAY_GOOD.routeId, family: WAY_GOOD.family, result: 'carried', category: '', setupMs: 310, why: 'carried_here' }],
                verdict: '',
                routeId: WAY_GOOD.routeId,
            },
        },
        why: whyLive(WAY_GOOD, 'harness-decision-011'),
        availableRoutes: MEASURED_ROUTES,
        throughput: { upBytesPerSec: 41 * 1024, downBytesPerSec: Math.round(2.4 * 1024 * 1024), windowMs: 1000 },
    },
    {
        id: 'connection-connected-slow',
        title: 'Connection · connected, slow here',
        screen: 'connection',
        state: 'connected',
        // On metered mobile data, with the file's connection details
        // running out in two days.
        connection: {
            ...CONN_BASE,
            network: { fromHost: true, kind: 'cellular', validated: 1, metered: 1 },
            networkLabel: 'Cellular',
            pointerValidDays: 2,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'degraded',
            routeCheckCategory: 'path_too_slow',
            activeRoute: WAY_SLOW,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 1,
                total: 3,
                tried: [{ routeId: WAY_SLOW.routeId, family: WAY_SLOW.family, result: 'carried', category: '', setupMs: 5400 }],
                verdict: '',
                routeId: WAY_SLOW.routeId,
            },
        },
        availableRoutes: MEASURED_ROUTES,
        throughput: { upBytesPerSec: 3 * 1024, downBytesPerSec: 46 * 1024, windowMs: 1000 },
    },
    {
        id: 'connection-moved-faster',
        title: 'Connection · automatic, moved to a faster way',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 0,
                total: 0,
                tried: [{ routeId: WAY_GOOD.routeId, family: WAY_GOOD.family, result: 'carried', category: '', setupMs: 330 }],
                verdict: 'moved_faster',
                routeId: WAY_GOOD.routeId,
            },
        },
        availableRoutes: MEASURED_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
    },
    {
        // The phone itself says it has no internet: nothing was tried.
        id: 'connection-network-down',
        title: 'Connection · this phone has no internet',
        screen: 'connection',
        state: 'error',
        connection: {
            ...CONN_BASE,
            state: 'error',
            routeRunning: false,
            auto: {
                state: 'failed',
                mode: false,
                trying: '',
                index: 0,
                total: 4,
                tried: [],
                verdict: 'network_down',
                routeId: '',
            },
        },
        availableRoutes: MEASURED_ROUTES,
    },

    // --- Routes ---
    {
        // Every grade on one page, and a way saved by hand earlier while
        // Daal is connected automatically on another.
        id: 'routes-measured',
        title: 'Routes · measured on this network',
        screen: 'network',
        initialRoute: '/routes',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 1,
                total: 3,
                tried: [{ routeId: WAY_GOOD.routeId, family: WAY_GOOD.family, result: 'carried', category: '', setupMs: 310 }],
                verdict: '',
                routeId: WAY_GOOD.routeId,
            },
        },
        availableRoutes: MEASURED_ROUTES,
        routeHealth: MEASURED_ROUTES.map((r) => ({
            routeId: r.routeId,
            label: `${r.publisherName} · ${r.routeNickname}`,
            measured: r.measured,
        })),
    },
    {
        id: 'routes-populated',
        title: 'Routes · populated',
        screen: 'network',
        initialRoute: '/routes',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        routeHealth: DEFAULT_ROUTE_HEALTH,
    },
    {
        id: 'routes-empty',
        title: 'Routes · empty',
        screen: 'network',
        initialRoute: '/routes',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: [],
    },
    {
        id: 'routes-with-cooldown',
        title: 'Routes · cooldown',
        screen: 'network',
        initialRoute: '/routes',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        availableRoutes: [ROUTE_PARS_RESCUE_03, ROUTE_PARS_RESCUE_01],
    },
    {
        // The fresh-install truth on an engine that sends no
        // measurement: nothing measured, nothing claimed. No row says
        // anything about how it does here, and the unsupported family
        // must read "unsupported", not "experimental".
        id: 'routes-unmeasured',
        title: 'Routes · nothing measured yet',
        screen: 'network',
        initialRoute: '/routes',
        state: 'unmeasured',
        connection: { ...CONN_BASE, state: 'disconnected', pointerValidDays: undefined },
        availableRoutes: [ROUTE_FRESH_UNMEASURED, ROUTE_UNSUPPORTED_WG],
        routeHealth: [
            { routeId: ROUTE_FRESH_UNMEASURED.routeId, label: 'Pars Relays · Just imported' },
            { routeId: ROUTE_UNSUPPORTED_WG.routeId, label: 'Pars · Old WG' },
        ],
        pointer: POINTER_EMBEDDED,
        why: WHY_NOT_EVALUATED,
    },

    // --- Files: one file as a real relay makes it (r1..r4) ---
    ...filesRelay({
        id: 'files-relay',
        title: 'Files · a relay file (r1..r4) and a subscription, connected',
    }, []),
    ...filesRelay({
        id: 'files-relay-sheet',
        title: 'Files · the relay file opened: kinds, state, setup time',
    }, [
        { click: 'text:Test' },
    ]),
    ...filesRelay({
        id: 'files-relay-way',
        title: 'Files · one way opened: what it is, what Daal saw here',
    }, [
        { click: 'text:Test' },
        { click: 'btn:way-row', nth: 0 },
    ]),
    ...filesRelay({
        id: 'files-relay-way-resting',
        title: 'Files · a way resting after failing here',
    }, [
        { click: 'text:Test' },
        { click: 'btn:way-row', nth: 2 },
    ]),
    ...filesRelay({
        id: 'files-relay-idle',
        title: 'Files · not connected, an experimental way opened',
    }, [
        { click: 'text:Test' },
        { click: 'btn:way-row', nth: 3 },
    ], { connection: { ...CONN_BASE, state: 'disconnected' } }),
    ...filesRelay({
        id: 'files-relay-sub',
        title: 'Files · the subscription file opened (named ways, unsupported kind)',
    }, [
        { click: 'text:Pars Relays' },
    ]),
    ...filesRelay({
        id: 'files-relay-dev',
        title: 'Files · the relay file opened, developer tools on',
    }, [
        { click: 'text:Test' },
    ], { dev: true }),
    ...filesRelay({
        id: 'files-relay-no-network',
        title: 'Files · no record for this network: nothing said about here',
    }, [], {
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: RELAY_FILE_ROUTES_NO_NETWORK,
    }),

    // --- Files: the backup update routes (round 3a) ---
    ...filesRelay({
        id: 'files-backup-line',
        title: 'Files · a file with backup update routes: the line, and the check in ⋯',
    }, [
        { click: 'text:Test' },
        { click: 'btn:file-more' },
    ], { connection: { ...CONN_BASE, state: 'disconnected' }, availableRoutes: BACKUP_FILE_ROUTES }),
    ...filesRelay({
        id: 'files-backup-check-running',
        title: 'Files · checking the backup update routes (up to two minutes)',
    }, [
        { click: 'text:Test' },
        { click: 'btn:file-more' },
        { click: 'btn:check-backup' },
        { waitFor: 'btn:backup-check-close' },
        { freeze: true },
    ], { connection: { ...CONN_BASE, state: 'disconnected' }, availableRoutes: BACKUP_FILE_ROUTES, backupCheck: BACKUP_CHECK_ANSWER }),
    ...filesRelay({
        id: 'files-backup-check-done',
        title: 'Files · the backup update routes checked: a line per route',
    }, [
        { click: 'text:Test' },
        { click: 'btn:file-more' },
        { click: 'btn:check-backup' },
        { sleep: 3500 },
    ], { connection: { ...CONN_BASE, state: 'disconnected' }, availableRoutes: BACKUP_FILE_ROUTES, backupCheck: BACKUP_CHECK_ANSWER }),
    ...filesRelay({
        id: 'files-backup-check-wait',
        title: 'Files · the backup update routes were checked a moment ago',
    }, [
        { click: 'text:Test' },
        { click: 'btn:file-more' },
        { click: 'btn:check-backup' },
        { sleep: 3500 },
    ], {
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: BACKUP_FILE_ROUTES,
        backupCheck: { outcome: 'rate_limited', retry_after_s: 420 },
    }),

    // --- Sources ---
    {
        id: 'sources-populated',
        title: 'Sources · populated',
        screen: 'network',
        initialRoute: '/sources',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        id: 'sources-empty',
        title: 'Sources · empty',
        screen: 'network',
        initialRoute: '/sources',
        connection: { ...CONN_BASE, state: 'disconnected' },
        availableRoutes: [],
    },

    // --- Status ---
    {
        id: 'status-healthy',
        title: 'Status · healthy',
        screen: 'status',
        initialRoute: '/status',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        why: WHY_CONNECTED,
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
    },
    {
        id: 'status-degraded',
        title: 'Status · degraded',
        screen: 'status',
        initialRoute: '/status',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_FRIEND_MAY6 },
        pointer: POINTER_EMBEDDED,
        routeHealth: [
            { routeId: ROUTE_FRIEND_MAY6.routeId, label: 'Friend · May 6', pct: 28, severity: 'bad' },
            { routeId: ROUTE_EMERGENCY_K3F.routeId, label: 'Emergency · K3F', pct: 50, severity: 'warn' },
        ],
    },
    {
        id: 'status-no-data',
        title: 'Status · no-data',
        screen: 'status',
        initialRoute: '/status',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },

    // --- Settings ---
    {
        id: 'settings-default',
        title: 'Settings · default',
        screen: 'settings',
        initialRoute: '/settings',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },

    // --- Publisher ---
    {
        // The Publisher tab is hidden; Settings holds the switch.
        id: 'publisher-off',
        title: 'Publisher · off (the switch in Settings)',
        screen: 'publisher',
        initialRoute: '/publisher',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },
    // On, with one finished relay: the tab opens that relay (C7.0).
    ...pub(
        {
            id: 'publisher-on',
            title: 'on, one relay (opens it directly)',
        }, { relays: 'one', steps: [{ waitFor: 'css:[data-testid="health-panel"]' }, { sleep: 300 }] }),

    // --- Onboarding (step-targeted scenarios resolve in routes/Onboarding) ---
    {
        id: 'onboarding-step-1',
        title: 'Onboarding · step 1',
        screen: 'onboarding',
        initialRoute: '/onboarding?step=1',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },
    {
        id: 'onboarding-step-5',
        title: 'Onboarding · step 5',
        screen: 'onboarding',
        initialRoute: '/onboarding?step=5',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },
    {
        id: 'onboarding-step-10',
        title: 'Onboarding · step 10',
        screen: 'onboarding',
        initialRoute: '/onboarding?step=10',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },

    // --- Status accordions (v0.2.x extras) ---
    {
        id: 'status-scheduler',
        title: 'Status · scheduler (developer tools)',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        steps: [{ click: 'btn:dev-scheduler' }, { scroll: 'btn:dev-scheduler' }],
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        schedulerStatusJson:
            '{"tick":4218,"queue":[{"id":"pars-rescue-03","delay_ms":120},{"id":"friend-may-6","delay_ms":820}],"in_flight":1,"last_pick":"pars-rescue-03"}',
    },
    {
        id: 'status-stats-redacted',
        title: 'Status · stats, redacted (developer tools)',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        steps: [{ click: 'btn:dev-stats' }, { scroll: 'btn:dev-stats' }],
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        statsRedactedJson:
            '{"sessions":4,"bytes_up_bucket":"k","bytes_down_bucket":"M","redacted":true}',
    },
    {
        id: 'status-bootstrap-empty',
        title: 'Status · bootstrap, empty (developer tools)',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        steps: [{ click: 'btn:dev-bootstrap' }, { scroll: 'btn:dev-bootstrap' }],
        connection: { ...CONN_BASE, state: 'disconnected' },
        bootstrapStatusJson: '{"seeds":0,"last_refresh":null}',
    },
    {
        id: 'status-bootstrap-seeded',
        title: 'Status · bootstrap, seeded (developer tools)',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        steps: [{ click: 'btn:dev-bootstrap' }, { scroll: 'btn:dev-bootstrap' }],
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        bootstrapStatusJson:
            '{"seeds":3,"last_refresh":"2026-05-22T11:48:02Z","ok":true}',
    },
    {
        id: 'status-network-test',
        title: 'Status · network test (developer tools)',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        steps: [{ click: 'btn:dev-network' }, { scroll: 'btn:dev-network' }],
        connection: { ...CONN_BASE, state: 'disconnected' },
    },

    // --- Settings (wasm / advanced) ---
    {
        id: 'settings-wasm-loaded',
        title: 'Settings · Advanced, developer tools with WASM loaded',
        screen: 'settings',
        initialRoute: '/settings',
        dev: true,
        steps: [{ scroll: 'btn:dev-off' }],
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        wasmModules: ['hello-https', 'censorship-canary'],
        wasmKillSwitchPubkey: 'a1b2c3d4e5f6'.repeat(4),
    },
    {
        id: 'settings-advanced',
        title: 'Settings · Advanced',
        screen: 'settings',
        initialRoute: '/settings',
        connection: { ...CONN_BASE, state: 'disconnected' },
    },
    {
        id: 'settings-advanced-dev',
        title: 'Settings · Advanced, developer tools on',
        screen: 'settings',
        initialRoute: '/settings',
        dev: true,
        connection: { ...CONN_BASE, state: 'disconnected' },
    },

    // --- Publisher wizard (Phase C) ---
    // The old seven-step wizard is three steps now (C7.8); these ids
    // open the nearest step.
    ...pub(
        {
            id: 'publisher-wizard-step-1',
            title: 'first run: no relay yet',
        }, { relays: 'none' }),
    ...pub(
        {
            id: 'publisher-wizard-step-4',
            title: 'wizard 2 (name and size)',
        }, { relays: 'none', steps: [...WIZARD_TO_2, { sleep: 600 }] }),
    ...pub(
        {
            id: 'publisher-wizard-step-7',
            title: 'wizard 3 done (check words, add the first person)',
        }, { relays: 'none', steps: [...WIZARD_TO_EXTRAS, { click: 'key:wiz.plan.next' }, { waitFor: 'key:wiz.build.done.eyebrow' }] }),

    // --- Recipient QR (Phase D) ---
    // Scanning is a step of "Add my file" now (C3.4).
    ...rcp(
        {
            id: 'recipient-qr-empty',
            title: 'QR · the scanner, from Home',
        }, 'connection', [{ click: 'btn:add-my-file' }, { click: 'btn:add-scan' }, { sleep: 600 }]),
    ...rcp(
        {
            id: 'recipient-qr-scanning',
            title: 'QR · part of the file read',
        }, 'connection', scanFeed(5, 'btn:add-my-file')),
    ...rcp(
        {
            id: 'recipient-qr-done',
            title: 'QR · done, new publisher',
        }, 'connection', scanFeed(14, 'btn:add-my-file'), { importVerdict: 'trust' }),

    // --- Modals & overlays ---
    ...rcp(
        {
            id: 'trust-prompt-new-publisher',
            title: 'Trust prompt · new publisher (a pasted file)',
        }, 'connection', PASTE, { importVerdict: 'trust' }),
    {
        id: 'panic-wipe-confirm',
        title: 'Panic-wipe · confirm',
        screen: 'modal',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
    },
    {
        // Lifeline on: its badge on Home opens the picker.
        id: 'mode-picker-open',
        title: 'Mode-picker · open (from the Lifeline badge)',
        screen: 'modal',
        connection: { ...CONN_BASE, state: 'connected', mode: 'lifeline', activeRoute: ROUTE_PARS_RESCUE_03 },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        steps: [{ click: 'btn:badge-lifeline' }],
    },

    // --- Home: sheets, menus and developer mode (plain + taps) ---
    {
        id: 'connection-more',
        title: 'Connection · the ⋯ menu',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
        },
        availableRoutes: MEASURED_ROUTES,
        steps: [{ click: 'btn:home-more' }],
    },
    {
        id: 'connection-chooser',
        title: 'Connection · choose the way myself',
        screen: 'connection',
        state: 'connected',
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
        },
        availableRoutes: MEASURED_ROUTES,
        steps: [{ click: 'btn:home-more' }, { click: 'btn:choose-way' }],
    },
    {
        id: 'connection-lifeline',
        title: 'Connection · ready, Lifeline on',
        screen: 'connection',
        state: 'disconnected',
        connection: { ...CONN_BASE, state: 'disconnected', mode: 'lifeline' },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
    },
    {
        id: 'connection-failed-details',
        title: 'Connection · nothing worked, Details open',
        screen: 'connection',
        state: 'error',
        connection: {
            ...CONN_BASE,
            state: 'error',
            routeRunning: false,
            auto: {
                state: 'failed',
                mode: false,
                trying: '',
                index: 0,
                total: 3,
                tried: [
                    { routeId: ROUTE_PARS_RESCUE_03.routeId, family: ROUTE_PARS_RESCUE_03.family, result: 'start_failed', category: 'tcp_connect_timeout', refined: 'relay_unreachable' },
                    { routeId: ROUTE_FRIEND_MAY6.routeId, family: ROUTE_FRIEND_MAY6.family, result: 'start_failed', category: 'tcp_connect_timeout', refined: 'relay_unreachable' },
                    { routeId: ROUTE_PARS_RESCUE_01.routeId, family: ROUTE_PARS_RESCUE_01.family, result: 'not_carrying', category: 'udp_no_reply' },
                ],
                verdict: 'relay_unreachable',
                routeId: '',
            },
        },
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        // On a computer the tries are in the side panel; no fold to open.
        steps: [{ click: 'btn:failure-details', optional: true }],
    },
    {
        id: 'connection-connected-dev',
        title: 'Connection · connected, developer tools on',
        screen: 'connection',
        state: 'connected',
        dev: true,
        connection: {
            ...CONN_BASE,
            state: 'connected',
            routeRunning: true,
            routeCheck: 'ok',
            activeRoute: WAY_GOOD,
            auto: {
                state: 'connected',
                mode: true,
                trying: '',
                index: 1,
                total: 3,
                tried: [{ routeId: WAY_GOOD.routeId, family: WAY_GOOD.family, result: 'carried', category: '', setupMs: 310 }],
                verdict: '',
                routeId: WAY_GOOD.routeId,
            },
        },
        why: WHY_CONNECTED,
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: MEASURED_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
        steps: [{ click: 'btn:helper-fold' }, { scroll: 'btn:helper-fold' }],
    },

    // --- Status: the summary, and how it is reached ---
    {
        id: 'status-from-home',
        title: 'Status · the summary, opened from Home\'s ⋯',
        screen: 'connection',
        state: 'connected',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        steps: [{ click: 'btn:home-more' }, { click: 'btn:status' }, { waitFor: 'btn:export' }],
    },
    {
        id: 'status-helper-open',
        title: 'Status · "Details" open',
        screen: 'status',
        initialRoute: '/status',
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        steps: [{ click: 'btn:helper-fold' }],
    },
    {
        id: 'status-dev',
        title: 'Status · developer tools on',
        screen: 'status',
        initialRoute: '/status',
        dev: true,
        connection: { ...CONN_BASE, state: 'connected', activeRoute: ROUTE_PARS_RESCUE_03 },
        pointer: POINTER_OK,
        routeHealth: DEFAULT_ROUTE_HEALTH,
        availableRoutes: DEFAULT_AVAILABLE_ROUTES,
        throughput: DEFAULT_THROUGHPUT,
        steps: [{ scroll: 'btn:dev-raw' }],
    },
    {
        id: 'settings-erase-from-row',
        title: 'Settings · the erase row opens the confirm',
        screen: 'settings',
        initialRoute: '/settings',
        connection: { ...CONN_BASE, state: 'disconnected' },
        steps: [{ click: 'btn:erase' }],
    },
    {
        // UX-26: the engine refused the erase. The sheet says so, stays
        // open, and offers "Retry".
        id: 'settings-erase-failed',
        title: 'Settings · the erase could not be confirmed',
        screen: 'settings',
        initialRoute: '/settings',
        connection: { ...CONN_BASE, state: 'disconnected' },
        panicWipeFails: true,
        steps: [
            { click: 'btn:erase' },
            { type: 'btn:erase-word', text: 'erase' },
            { hold: 'btn:erase-hold', ms: 5600 },
            { waitFor: 'css:[data-testid="erase-failed"]' },
        ],
    },

    // --- Publisher, on the fake shell (publisherFake.ts) ---
    ...pub(
        {
            id: 'pub-relay-list',
            title: 'Relay list',
        }, {}),
    ...pub(
        {
            id: 'pub-relay-list-backup-stale',
            title: 'Relay list · backup out of date',
        }, { params: { backup: 'stale' } }),
    ...pub(
        {
            id: 'pub-relay-list-restored',
            title: 'Relay list · just restored from a backup',
        }, { params: { backup: 'notice' } }),
    // Design-2G S1: old addresses an address move kept, on the card.
    // docs/harness-scenarios.md.
    // CALM-TEXT: the restore notice with its "Details" open.
    ...pub(
        {
            id: 'pub-relay-list-restored-details',
            title: 'Relay list · just restored, "Details" open',
        }, { params: { backup: 'notice' }, steps: [{ click: 'btn:restore-what' }] }),
    ...pub(
        {
            id: 'pub-relay-kept-wait',
            title: 'Relay list · a kept old address, not yet safe to give back, and a spare one',
        }, { params: { kept: 'wait' } }),
    ...pub(
        {
            id: 'pub-relay-kept-wait-confirm',
            title: 'Relay list · "Give it back anyway" asks first',
        }, {
            params: { kept: 'wait' },
            steps: [
                { waitFor: 'css:[data-testid="kept-addresses"]' },
                { click: 'btn:kept-give-back-anyway' },
                { waitFor: 'css:[data-testid="confirm-body"]' },
                { sleep: 300 },
            ],
        }),
    ...pub(
        {
            id: 'pub-relay-kept-safe',
            title: 'Relay list · a kept old address that is safe to give back, and a spare one',
        }, { params: { kept: 'safe' } }),
    // The pack check (packseen, lead ruling D): the old address waits for
    // the relay's new file at the download address.
    ...pub(
        {
            id: 'pub-relay-kept-pack',
            title: 'Relay list · a kept old address waiting for the file at the download address',
        }, { params: { kept: 'pack' } }),
    // KEPT-CODE (wave 9): the address a standby switch left, when every
    // person's file carries the standby: the line names the code.
    ...pub(
        {
            id: 'pub-relay-kept-code',
            title: 'Relay list · the address a standby switch left, waiting on the standby code',
        }, { params: { kept: 'code', standby: 'promoted' } }),
    // Wave 11 E3: the same switch with nobody on the list, the file for
    // everyone already made on the new address.
    ...pub(
        {
            id: 'pub-relay-kept-everyone-made',
            title: 'Relay list · the address a standby switch left, the file for everyone already on the new one',
        }, { params: { kept: 'everyone_made', standby: 'promoted' } }),
    ...pub(
        {
            id: 'pub-relay-list-empty',
            title: 'Relay list · none yet (first run)',
        }, { relays: 'none' }),
    ...pub(
        {
            id: 'pub-relays-more',
            title: 'Publisher page · the ⋯ menu',
        }, { steps: [{ click: 'btn:more-tools' }] }),
    ...pub(
        {
            id: 'pub-relay-remove',
            title: 'Relay page · Danger zone → remove this relay',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:relay-remove' }],
    }),
    ...pub(
        {
            id: 'pub-relay-remove-unfinished',
            title: 'Relay list · remove the unfinished setup',
        }, {
        steps: [{ click: 'btn:relay-row-more' }, { click: 'btn:remove' }],
    }),
    // --- Server visibility: the Servers page (serversFake, ?servers=) ---
    ...pub(
        {
            id: 'pub-servers',
            title: 'Servers · every server on the account, with prices',
        }, { steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-more-tools',
            title: 'Servers · opened from the relay list ⋯',
        }, { steps: [...relaysMenu('servers'), { sleep: 900 }] }),
    ...pub(
        {
            id: 'pub-servers-empty',
            title: 'Servers · none on the account',
        }, { params: { servers: 'empty' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-failed',
            title: 'Servers · the account could not be read',
        }, { params: { servers: 'failed' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-partial',
            title: 'Servers · some could not be read (no Delete, no total)',
        }, { params: { servers: 'partial' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-nokey',
            title: 'Servers · no hosting account connected',
        }, { params: { servers: 'nokey' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-too-old',
            title: 'Servers · an older helper (no prices, no Delete)',
        }, { params: { servers: 'too_old' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-two-currencies',
            title: 'Servers · Hetzner and Vultr, a total per currency',
        }, { params: { servers: 'usd' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-busy',
            title: 'Servers · a change is running (no Delete)',
        }, { params: { servers: 'busy' }, steps: OPEN_SERVERS }),
    ...pub(
        {
            id: 'pub-servers-open-relay',
            title: "Servers · a relay's server opens the relay",
        }, {
        steps: [
            ...OPEN_SERVERS,
            { click: `btn:servers-open-${HERE_SERVER}` },
            { waitFor: 'css:[data-testid="health-panel"]' },
            { sleep: 300 },
        ],
    }),
    ...pub(
        {
            id: 'pub-servers-delete-confirm-elsewhere',
            title: 'Servers · Delete a server made by Daal elsewhere: the confirm',
        }, { steps: serverDelete(ELSEWHERE_SERVER) }),
    ...pub(
        {
            id: 'pub-servers-delete-confirm-notdaal',
            title: 'Servers · Delete a server Daal did not make: the confirm',
        }, { steps: serverDelete(NOT_DAAL_SERVER) }),
    ...pub(
        {
            id: 'pub-servers-deleted',
            title: 'Servers · deleted, the list read again',
        }, { steps: serverDeleted(ELSEWHERE_SERVER) }),
    ...pub(
        {
            id: 'pub-servers-delete-claimed',
            title: 'Servers · not deleted: a relay on this phone uses it now',
        }, { params: { del: 'claimed' }, steps: serverDeleted(ELSEWHERE_SERVER) }),
    ...pub(
        {
            id: 'pub-servers-reminder',
            title: 'Publisher page · "2 servers not on this phone · €9.18/month"',
        }, { params: { reminder: 'show' }, steps: [{ waitFor: 'btn:servers-reminder' }, { sleep: 300 }] }),
    // --- Server visibility: the wizard's labelled list (?existing=) ---
    ...pub(
        {
            id: 'pub-wizard-existing',
            title: 'New relay · every server on the account, labelled',
        }, { steps: WIZARD_TO_PLAN }),
    ...pub(
        {
            id: 'pub-wizard-existing-failed',
            title: 'New relay · the server list could not be read',
        }, { params: { existing: 'failed' }, steps: WIZARD_TO_PLAN }),
    ...pub(
        {
            id: 'pub-wizard-pick-here',
            title: "New relay · a relay's server: Rebuild or Start fresh",
        }, { steps: wizardPick(HERE_SERVER, 'btn:pick-confirm') }),
    ...pub(
        {
            id: 'pub-wizard-pick-here-extras',
            title: 'New relay · Start fresh not offered (extra addresses)',
        }, { params: { fresh: 'extras' }, steps: wizardPick(HERE_SERVER, 'btn:pick-confirm') }),
    ...pub(
        {
            id: 'pub-wizard-pick-elsewhere',
            title: 'New relay · a server made by Daal elsewhere: the confirm',
        }, { steps: wizardPick(ELSEWHERE_SERVER, 'css:[data-testid="confirm-body"]') }),
    ...pub(
        {
            id: 'pub-wizard-pick-not-daal',
            title: 'New relay · a server Daal did not make: the confirm',
        }, { steps: wizardPick(NOT_DAAL_SERVER, 'css:[data-testid="confirm-body"]') }),
    ...pub(
        {
            id: 'pub-rebuild-same',
            title: 'New relay · Rebuild <relay> → the relay\'s "Same place" rebuild',
        }, {
        steps: [
            ...wizardPick(HERE_SERVER, 'btn:pick-confirm'),
            { click: 'btn:pick-rebuild' },
            { click: 'btn:pick-confirm' },
            { waitFor: 'btn:rebuild-go' },
            { sleep: 400 },
        ],
    }),
    ...pub(
        {
            id: 'pub-accounts',
            title: 'Accounts (Hetzner, Cloudflare, Google)',
        }, { steps: relaysMenu('accounts') }),
    ...pub(
        {
            id: 'pub-accounts-hetzner',
            title: 'Accounts · connect Hetzner',
        }, { steps: [...relaysMenu('accounts'), { click: 'btn:account-hetzner' }] }),
    ...pub(
        {
            id: 'pub-accounts-cloudflare',
            title: 'Accounts · connect Cloudflare',
        }, { steps: [...relaysMenu('accounts'), { click: 'btn:account-cloudflare-connect' }] }),
    ...pub(
        {
            id: 'pub-accounts-google',
            title: 'Accounts · connect Google',
        }, { steps: [...relaysMenu('accounts'), { click: 'btn:account-google-connect' }] }),
    ...pub(
        {
            id: 'pub-relay-protect',
            title: 'Relay page · More protection',
        }, {
        // Every row off: the section is a closed drawer; open it.
        steps: [...OPEN_RELAY, { scroll: 'btn:addons-drawer' }, { click: 'btn:addons-drawer' }, { sleep: 300 }],
    }),
    // The update notes: the GitHub account, and the two relay switches.
    ...pub(
        {
            id: 'pub-accounts-github',
            title: 'Accounts · connect GitHub',
        }, { steps: [...relaysMenu('accounts'), { click: 'btn:account-github-connect' }] }),
    ...pub(
        {
            id: 'pub-accounts-github-refused',
            title: 'Accounts · a GitHub key that cannot make a repository',
        }, {
        steps: [
            ...relaysMenu('accounts'),
            { click: 'btn:account-github-connect' },
            { type: 'css:input[data-button="github-token"]', text: 'github_pat_short_harness' },
            { click: 'btn:github-connect' },
            { waitFor: 'css:[data-testid="github-verdict"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-accounts-github-connected',
            title: 'Accounts · GitHub connected',
        }, {
        steps: [
            ...relaysMenu('accounts'),
            { click: 'btn:account-github-connect' },
            { type: 'css:input[data-button="github-token"]', text: 'github_pat_harness_ok' },
            { click: 'btn:github-connect' },
            { waitFor: 'css:[data-testid="github-connected"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-notes-on',
            title: 'Relay page · turning on Updates through GitHub (people need new files)',
        }, {
        params: { github: 'connected' },
        steps: [
            ...OPEN_RELAY,
            { scroll: 'btn:addons-drawer' },
            { click: 'btn:addons-drawer' },
            { scroll: 'key:pub.addons.gittag.title' },
            { click: 'css:[data-button="addon-gittag-toggle"]' },
            { waitFor: 'css:[data-testid="addon-gittag-new-files"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-notes-github-needed',
            title: 'Relay page · Updates through GitHub opens the GitHub sheet',
        }, {
        steps: [
            ...OPEN_RELAY,
            { scroll: 'btn:addons-drawer' },
            { click: 'btn:addons-drawer' },
            { scroll: 'key:pub.addons.gittag.title' },
            { click: 'css:[data-button="addon-gittag-toggle"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-notes-retry',
            title: 'Relay page · a note switch whose last write failed',
        }, { params: { notes: 'retry' }, steps: [...OPEN_RELAY, { scroll: 'key:pub.addons.gittag.retry' }] }),
    ...pub(
        {
            id: 'pub-relay-notes-filler',
            title: 'Relay page · the last GitHub note was filler, and why',
        }, { params: { notes: 'filler' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-carries"][data-reason="pack_too_big"]' }] }),
    ...pub(
        {
            id: 'pub-relay-notes-refused',
            title: 'Relay page · GitHub refused the key: say so, offer a new key',
        }, { params: { notes: 'refused' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-note"][data-note="act"]' }] }),

    // Wave 1 closing round (L6 to L9): a relay with no refresh address
    // whose GitHub note is real, each filler reason, people behind, the
    // address change in its three cases and its results, and the publish
    // that signs only the note. docs/harness-scenarios.md.
    ...pub(
        {
            id: 'pub-relay-notes-real',
            title: 'Relay page · no refresh address, a real GitHub note, nobody behind',
        }, { params: { notes: 'real', behind: '0', before: '0' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-carries"][data-carries="real"]' }] }),
    ...pub(
        {
            id: 'pub-relay-notes-behind-2',
            title: 'Relay page · a real GitHub note, 2 people behind',
        }, { params: { notes: 'real', behind: '2', before: '0' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-behind"]' }] }),
    ...pub(
        {
            id: 'pub-relay-notes-behind-1',
            title: 'Relay page · a real GitHub note, 1 person behind',
        }, { params: { notes: 'real', behind: '1', before: '0' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-behind"]' }] }),
    // CALM-TEXT 2, keep: the two counts may name the same people, so the
    // row says a ceiling, the same number the address sheet says.
    ...pub(
        {
            id: 'pub-relay-notes-behind-unsure',
            title: 'Relay page · a real GitHub note, 1 behind and 1 from before: up to 2 people',
        }, { params: { notes: 'real', behind: '1', before: '1' }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-behind"]' }] }),
    ...(['no_signed_pack', 'signed_pack_changed', 'pack_expired', 'pack_too_big', 'sign_failed', 'document_expired', 'no_document'] as const).flatMap((r) =>
        pub(
            {
                id: `pub-relay-notes-filler-${r.replace(/_/g, '-')}`,
                title: `Relay page · the last GitHub note was filler: ${r}`,
            },
            { params: { notes: 'filler', filler: r }, steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-carries"]' }] },
        ),
    ),
    ...pub(
        {
            id: 'pub-relay-notes-pack-missing',
            title: 'Relay page · the signed file is missing from this phone (pack_missing)',
        }, {
        params: { notes: 'filler', filler: 'sign_failed', sign: 'pack_missing' },
        steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-next"]' }],
    }),
    ...pub(
        {
            id: 'pub-relay-notes-helper-too-old',
            title: 'Relay page · the bundled helper cannot sign (helper_too_old)',
        }, {
        params: { notes: 'filler', filler: 'sign_failed', sign: 'helper_too_old' },
        steps: [...OPEN_RELAY, { scroll: 'css:[data-testid="addon-gittag-too-old"]' }],
    }),
    ...pub(
        {
            id: 'pub-address-note',
            title: 'Address change · confirm: no refresh address, the GitHub note covers some, 2 behind',
        }, { params: { notes: 'real', behind: '2', before: '1' }, steps: ADDRESS_SHEET }),
    ...pub(
        {
            id: 'pub-address-note-all',
            title: 'Address change · confirm: the GitHub note covers everyone added one by one',
        }, { params: { notes: 'real', behind: '0', before: '0' }, steps: ADDRESS_SHEET }),
    ...pub(
        {
            id: 'pub-address-self-heal',
            title: 'Address change · confirm: the files carry refresh addresses',
        }, { params: { mirrors: '2' }, steps: ADDRESS_SHEET }),
    ...pub(
        {
            id: 'pub-address-no-heal',
            title: 'Address change · confirm: nothing can tell people (first move)',
        }, { steps: ADDRESS_SHEET }),
    ...pub(
        {
            id: 'pub-address-done-note',
            title: 'Address change · result: the GitHub note now carries the new address, 1 behind',
        }, { params: { notes: 'real', behind: '1', before: '1', move: 'written' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-done-not-written',
            title: 'Address change · result: the note was not written (coded warning)',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'not_written' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-done-unconfirmed',
            title: 'Address change · result: the note write is not confirmed (coded warning)',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'unconfirmed' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-done-not-signed',
            title: 'Address change · result: the note could not be signed (sign_failed)',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'not_signed' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-done-mirrors-short',
            title: 'Address change · result: a refresh address fell short (coded warning)',
        }, { params: { mirrors: '2', packurl: '1', move: 'mirrors_short' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-done-raw',
            title: 'Address change · result: a warning with no code, shown raw',
        }, { params: { move: 'raw' }, steps: ADDRESS_DONE }),
    // Wave 1, second closing round (M1 to M3): a move that failed, and
    // the standby code sheet reading note_outcome.
    // docs/harness-scenarios.md.
    ...pub(
        {
            id: 'pub-address-undone-mirrors',
            title: 'Address change · failed and undone: a refresh address refused the update',
        }, { params: { mirrors: '2', packurl: '1', move: 'undone_mirrors' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-undone-locked',
            title: 'Address change · failed and undone: the key store was locked',
        }, { params: { move: 'undone_locked' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-undone-leaked',
            title: 'Address change · failed, and the new address could not be given back',
        }, { params: { move: 'undone_leaked' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-done-held',
            title: 'Address change · result: the old address was kept, the note is not confirmed',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'held' }, steps: ADDRESS_DONE }),
    ...pub(
        {
            id: 'pub-address-undone-leaked-id',
            title: 'Address change · failed and undone; the new address could not be given back (its id is named)',
        }, { params: { move: 'undone_leaked_id' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-not-recorded-told',
            title: 'Address change · failed but stands, not recorded; the update went out, the previous address is kept',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'not_recorded_told' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-not-recorded',
            title: 'Address change · failed but stands, not recorded; the previous address still billing',
        }, { params: { notes: 'real', behind: '0', before: '0', move: 'not_recorded' }, steps: ADDRESS_FAILED }),
    // CALM-TEXT (danger-address): states with long text and no picture.
    ...pub(
        {
            id: 'pub-address-later-move',
            title: 'Address change · confirm: the relay is already on a reserved address, nothing tells people',
        }, { params: { fip: 'fip-4471' }, steps: ADDRESS_SHEET }),
    // CALM-TEXT (danger-address, second pass): states the design changed
    // that had no picture.
    ...pub(
        {
            id: 'pub-address-note-later',
            title: 'Address change · confirm: a later move, the GitHub note covers some (the number of people)',
        }, { params: { notes: 'real', behind: '2', before: '1', fip: 'fip-4471' }, steps: ADDRESS_SHEET }),
    ...pub(
        {
            id: 'pub-address-undone-keys',
            title: 'Address change · failed and undone: the server shows a different key',
        }, { params: { move: 'undone_keys' }, steps: ADDRESS_FAILED }),
    // STANDBY-ID-AS-NEW (wave 9, lane A): the standby's id typed in
    // Details is refused before anything is touched; the red line is the
    // field's own and goes when the field is edited.
    ...pub(
        {
            id: 'pub-address-failed-standby-id',
            title: "Address change · the standby's id typed as the new address: refused, nothing changed",
        },
        {
            params: { move: 'standby_id', standby: 'ready' },
            steps: [
                ...ADDRESS_SHEET,
                { click: 'btn:address-details' },
                { type: 'css:input[data-button="address-fip"]', text: 'fip-5120' },
                { click: 'btn:address-change-go' },
                { waitFor: 'css:[data-testid="address-error"]' },
                { scroll: 'css:[data-testid="address-error"]' },
                { sleep: 400 },
            ],
        }),
    ...pub(
        {
            id: 'pub-address-failed-plain',
            title: 'Address change · failed with no code: the sheet says the address was not changed',
        }, { params: { move: 'failed_plain' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-address-unfinished',
            title: 'Address change · the move did not finish and could not be put back',
        }, { params: { move: 'unfinished' }, steps: ADDRESS_FAILED }),
    ...pub(
        {
            id: 'pub-relay-gone-failed',
            title: 'Relay page · this relay no longer exists, the account check could not reach the hosting company',
        }, {
        params: { gone: '1', audit: 'failed' },
        steps: [
            { click: 'text:Family relay' },
            { click: 'btn:gone-check' },
            { waitFor: 'css:[data-testid="gone-error"]' },
            { scroll: 'css:[data-testid="gone-error"]' },
            { sleep: 300 },
        ],
    }),
    ...pub(
        {
            id: 'pub-address-unavailable',
            title: 'Relay page · Danger zone: the address cannot be changed at this hosting company',
        }, {
        params: { reserve: '0' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { scroll: 'btn:address-change' }],
    }),
    ...pub(
        {
            id: 'pub-relay-gone',
            title: 'Relay page · this relay no longer exists, before the account check',
        }, {
        params: { gone: '1' },
        steps: [{ click: 'text:Family relay' }, { waitFor: 'css:[data-button="gone-check"]' }, { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-relay-gone-found',
            title: 'Relay page · this relay no longer exists, the account check found things',
        }, {
        params: { gone: '1', audit: 'found' },
        steps: [
            { click: 'text:Family relay' },
            { click: 'btn:gone-check' },
            { waitFor: 'css:[data-testid="gone-report"]' },
            { scroll: 'css:[data-testid="gone-report"]' },
            { sleep: 300 },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-gone-partial',
            title: 'Relay page · this relay no longer exists, the server list could not be read whole',
        }, {
        params: { gone: '1', audit: 'partial' },
        steps: [
            { click: 'text:Family relay' },
            { click: 'btn:gone-check' },
            { waitFor: 'css:[data-testid="gone-report"]' },
            { scroll: 'css:[data-testid="gone-report"]' },
            { sleep: 300 },
        ],
    }),
    // not_signed: apps were not told, said in view on the code sheet.
    ...(['not_written', 'unconfirmed', 'written', 'not_signed'] as const).flatMap((o) =>
        pub(
            {
                id: `pub-standby-switch-${o.replace(/_/g, '-')}`,
                title: `More protection · switch to the standby, no refresh address, GitHub note ${o}`,
            },
            { params: { notes: 'real', behind: '0', before: '0', standby: 'ready', switch: o }, steps: STANDBY_SWITCH },
        ),
    ),
    ...pub(
        {
            id: 'pub-keep-note-publish',
            title: 'Keep files working · no refresh address: publish writes the GitHub note (good)',
        }, { params: { notes: 'real', behind: '0', before: '0' }, steps: KEEP_PUBLISH }),
    ...pub(
        {
            id: 'pub-keep-note-publish-failed',
            title: 'Keep files working · no refresh address: the GitHub write did not go through',
        }, { params: { notes: 'real', behind: '0', before: '0', publish: 'fail' }, steps: KEEP_PUBLISH }),
    ...pub(
        {
            id: 'pub-keep-note-only-addresses',
            title: 'Keep files working · refresh addresses but no download address: only the note (red)',
        }, { params: { notes: 'real', mirrors: '2' }, steps: KEEP_PUBLISH }),
    // What a send saw at the download address (packseen, lead ruling D).
    ...pub(
        {
            id: 'pub-keep-pack-seen-yes',
            title: 'Keep files working · sent, and the relay\'s file is at the download address',
        }, { params: { mirrors: '2', packurl: '1', packseen: 'yes' }, steps: KEEP_PUBLISH }),
    ...pub(
        {
            id: 'pub-keep-pack-seen-not-found',
            title: 'Keep files working · sent, but the download address has no file yet',
        }, { params: { mirrors: '2', packurl: '1', packseen: 'not_found' }, steps: KEEP_PUBLISH }),
    ...pub(
        {
            id: 'pub-relay-healthy',
            title: 'Relay page · working',
        }, { steps: OPEN_RELAY }),
    ...pub(
        {
            id: 'pub-relay-people',
            title: 'Relay page · People',
        }, {
        steps: [...OPEN_RELAY, { scroll: 'key:pub.people.title' }],
    }),
    ...pub(
        {
            id: 'pub-relay-more',
            title: 'Relay page · the ⋯ menu',
        }, { steps: [...OPEN_RELAY, { click: 'btn:relay-more' }] }),
    // Wave 3, lane 3C.
    ...pub(
        {
            id: 'pub-relay-cert-soon',
            title: 'Relay page · the certificate ends in 12 days, with «Change the disguise» (files update themselves)',
        }, { cert: 'soon', params: { mirrors: '2' }, steps: OPEN_RELAY }),
    ...pub(
        {
            id: 'pub-relay-cert-soon-no-refresh',
            title: 'Relay page · the certificate ends in 12 days, files cannot update themselves: no button, Details names the disguise change',
        }, { cert: 'soon', steps: [...OPEN_RELAY, { click: 'btn:health-details' }, { sleep: 200 }] }),
    ...pub(
        {
            id: 'pub-relay-cert-ended',
            title: 'Relay page · the certificate has ended, Details open',
        }, { cert: 'ended', steps: [...OPEN_RELAY, { click: 'btn:health-details' }, { sleep: 200 }] }),
    ...pub(
        {
            id: 'pub-relay-cert-renews',
            title: 'Relay page · a relay that renews its certificate: nothing on the card, Details open',
        }, { cert: 'renews', steps: [...OPEN_RELAY, { click: 'btn:health-details' }, { sleep: 200 }] }),
    ...pub(
        {
            id: 'pub-relay-older',
            title: 'Relay page · older relay software, Details open',
        }, { olderRelay: true, cert: 'renews', steps: [...OPEN_RELAY, { click: 'btn:health-details' }, { sleep: 200 }] }),
    ...pub(
        {
            id: 'pub-relay-more-sitename',
            title: 'Relay page · the ⋯ menu of a relay with a site name',
        }, { siteName: 'on', steps: [...OPEN_RELAY, { click: 'btn:relay-more' }] }),
    ...pub(
        {
            id: 'pub-sitename-on',
            title: 'Relay page · ⋯ → Site name, on',
        }, { siteName: 'on', steps: [...OPEN_RELAY, ...relayMenu('site-name')] }),
    ...pub(
        {
            id: 'pub-sitename-off',
            title: 'Relay page · ⋯ → Site name, off',
        }, { siteName: 'off', steps: [...OPEN_RELAY, ...relayMenu('site-name')] }),
    ...pub(
        {
            id: 'pub-sitename-done',
            title: 'Relay page · ⋯ → Site name, just turned off',
        }, {
        siteName: 'on',
        steps: [...OPEN_RELAY, ...relayMenu('site-name'), { click: 'btn:site-name-off' }, { waitFor: 'css:[data-testid="site-name-done"]' }],
    }),
    ...pub(
        {
            id: 'pub-sitename-failed',
            title: 'Relay page · ⋯ → Site name, the change failed',
        }, {
        siteName: 'fails',
        steps: [...OPEN_RELAY, ...relayMenu('site-name'), { click: 'btn:site-name-off' }, { waitFor: 'css:[data-testid="site-name-failed"]' }],
    }),
    ...pub(
        {
            id: 'pub-relay-everyone',
            title: 'Relay page · ⋯ → file for everyone',
        }, {
        steps: [...OPEN_RELAY, ...relayMenu('everyone')],
    }),
    ...pub(
        {
            id: 'pub-relay-keep',
            title: 'Relay page · ⋯ → keep files working (advanced)',
        }, {
        steps: [...OPEN_RELAY, ...relayMenu('keep')],
    }),
    // CALM-TEXT, group keep: states that had long text and no picture.
    ...pub(
        {
            id: 'pub-keep-add',
            title: 'Keep files working · the «Add an update address» sheet',
        }, {
        steps: [...OPEN_RELAY, ...relayMenu('keep'), { click: 'btn:keep-add-address' }, { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-relay-protect-details',
            title: 'More protection · standby ready, a GitHub note on, the section Details open',
        }, {
        // The fold holds what the rows do not say: the file for everyone
        // gets no update (the fake relay has one).
        params: { standby: 'ready', notes: 'real', behind: '0', before: '0' },
        steps: [...OPEN_RELAY, { scroll: 'btn:addons-details' }, { click: 'btn:addons-details' }, { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-standby-code',
            title: 'More protection · «Show the code» on the Standby address row',
        }, {
        params: { standby: 'ready' },
        steps: [
            ...OPEN_RELAY,
            { scroll: 'btn:standby-show-key' },
            { click: 'btn:standby-show-key' },
            { waitFor: 'css:[data-testid="standby-code-sheet"]' },
            { sleep: 300 },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-details',
            title: 'Relay page · Details open',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:relay-details' }, { scroll: 'btn:relay-details' }],
    }),
    ...pub(
        {
            id: 'pub-relay-danger',
            title: 'Relay page · Danger zone open',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { scroll: 'btn:danger-zone' }],
    }),
    // CALM-TEXT (danger-rebuild): the sheets behind the Danger zone rows,
    // which had no scenario. The fake answers "Help me choose" and
    // "Change disguise" (publisherFake.ts, `advice`, `tls`).
    ...pub(
        {
            id: 'pub-danger-advice-unknown',
            title: 'Danger zone · "Help me choose": Daal cannot tell',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotation-advice' }, { waitFor: 'css:[data-testid="rotation-advice-card"]' }, { scroll: 'css:[data-testid="rotation-advice-card"]' }],
    }),
    ...pub(
        {
            id: 'pub-danger-advice-rebuild',
            title: 'Danger zone · "Help me choose": move datacentre (rebuilds the server)',
        }, {
        params: { advice: 'rebuild' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotation-advice' }, { waitFor: 'css:[data-testid="rotation-advice-card"]' }, { scroll: 'css:[data-testid="rotation-advice-card"]' }],
    }),
    ...pub(
        {
            id: 'pub-disguise-confirm',
            title: 'Change disguise · confirm',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-disguise-done',
            title: 'Change disguise · result: apps update, put the file at the download address',
        }, {
        params: { mirrors: '2', packurl: '1' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }, { click: 'btn:rotate-tls-go' }, { waitFor: 'css:[data-testid="rotate-tls-upload"]' }],
    }),
    ...pub(
        {
            id: 'pub-disguise-done-everyone',
            title: 'Change disguise · result: everyone needs a new file',
        }, {
        params: { tls: 'everyone' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }, { click: 'btn:rotate-tls-go' }, { waitFor: 'css:[data-testid="rotate-tls-verdict"]' }],
    }),
    // CALM-TEXT 2 (danger-rebuild): the long states the fake can show.
    ...pub(
        {
            id: 'pub-disguise-failed',
            title: 'Change disguise · a press that failed with no code',
        }, {
        params: { tls: 'fail' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }, { click: 'btn:rotate-tls-go' }, { waitFor: 'css:[data-testid="rotate-tls-failed"]' }],
    }),
    // Wave 11 E2: a press that never reached the relay says so.
    ...pub(
        {
            id: 'pub-disguise-unsent',
            title: 'Change disguise · a press that never reached the relay',
        }, {
        params: { tls: 'unsent' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }, { click: 'btn:rotate-tls-go' }, { waitFor: 'css:[data-testid="rotate-tls-unchanged"]' }],
    }),
    ...pub(
        {
            id: 'pub-disguise-confirm-note',
            title: 'Change disguise · confirm: the GitHub note covers some, the row gives a ceiling',
        }, {
        params: { notes: 'real', behind: '2', before: '1' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 400 }],
    }),
    ...pub(
        {
            id: 'pub-disguise-done-sign-failed',
            title: "Change disguise · result: the relay's file could not be made again",
        }, {
        params: { tls: 'sign_failed' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rotate-tls' }, { waitFor: 'btn:rotate-tls-go' }, { sleep: 300 }, { click: 'btn:rotate-tls-go' }, { waitFor: 'css:[data-testid="rotate-tls-verdict"]' }],
    }),
    ...pub(
        {
            id: 'pub-rebuild-failed',
            title: 'Change the ways · step 2, the press failed with a code (the longest state)',
        }, {
        params: { rebuild: 'unreachable' },
        steps: [
            ...OPEN_RELAY,
            { click: 'btn:danger-zone' },
            { click: 'btn:rebuild-profile' },
            { click: 'css:[data-option="iran-tcp443"]' },
            { click: 'btn:rebuild-next' },
            { type: 'css:[data-testid="rebuild-name"]', text: 'Family relay' },
            { click: 'btn:rebuild-go' },
            { waitFor: 'css:[data-testid="rebuild-failed"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-rebuild-ways',
            title: 'Change the ways · step 1, a narrower choice picked',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rebuild-profile' }, { click: 'css:[data-option="iran-tcp443"]' }, { sleep: 200 }],
    }),
    ...pub(
        {
            id: 'pub-rebuild-confirm',
            title: 'Change the ways · step 2, delete and rebuild',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:rebuild-profile' }, { click: 'css:[data-option="iran-tcp443"]' }, { click: 'btn:rebuild-next' }, { waitFor: 'css:[data-testid="rebuild-count"]' }],
    }),
    ...pub(
        {
            id: 'pub-rebuild-done',
            title: 'Change the ways · result: relay rebuilt',
        }, {
        steps: [
            ...OPEN_RELAY,
            { click: 'btn:danger-zone' },
            { click: 'btn:rebuild-profile' },
            { click: 'css:[data-option="iran-tcp443"]' },
            { click: 'btn:rebuild-next' },
            { type: 'css:[data-testid="rebuild-name"]', text: 'Family relay' },
            { click: 'btn:rebuild-go' },
            { waitFor: 'css:[data-testid="rebuild-done-line"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-way-failing',
            title: 'Relay page · one way not answering',
        }, {
        health: 'way_failing',
        steps: OPEN_RELAY,
    }),
    ...pub(
        {
            id: 'pub-relay-unreachable',
            title: 'Relay page · relay does not answer',
        }, {
        health: 'unreachable',
        steps: OPEN_RELAY,
    }),
    // CALM-TEXT, group publisher-daily: states that had long text and
    // no picture. `health: 'missing'` puts two people and the file for
    // everyone off the server; `?rekey=bad` makes "Give a new file" come
    // back half done (publisherFake.ts, wizard_rotate_credentials).
    ...pub(
        {
            id: 'pub-relay-people-missing',
            title: 'Relay page · two people and the file for everyone are not on the server',
        }, {
        health: 'missing',
        steps: [...OPEN_RELAY, { waitFor: 'css:[data-testid="renew-banner"]' }],
    }),
    ...pub(
        {
            id: 'pub-renew-ask',
            title: 'Relay page · "New files for everyone" after people went missing, the question',
        }, {
        health: 'missing',
        steps: [...OPEN_RELAY, { click: 'btn:renew-banner' }, { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-person-replace',
            title: 'Person · ⋯ → give a new file, the question',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:person-more', nth: 0 }, { click: 'btn:replace' }, { waitFor: 'btn:rotate-creds-confirm' }],
    }),
    ...pub(
        {
            id: 'pub-person-replaced',
            title: 'Person · give a new file, done',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:person-more', nth: 0 }, { click: 'btn:replace' }, { click: 'btn:rotate-creds-confirm' }, { waitFor: 'css:[data-testid="rotate-creds-done"]' }],
    }),
    ...pub(
        {
            id: 'pub-person-replaced-half',
            title: 'Person · give a new file: no file made, nothing confirmed, the relay\'s own words',
        }, {
        params: { rekey: 'bad' },
        steps: [...OPEN_RELAY, { click: 'btn:person-more', nth: 0 }, { click: 'btn:replace' }, { click: 'btn:rotate-creds-confirm' }, { waitFor: 'css:[data-testid="rotate-creds-done"]' }],
    }),
    ...pub(
        {
            id: 'pub-relay-remove-failed',
            title: 'Remove a relay · delete the server too, and the hosting company refused',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:relay-remove' }, { click: 'btn:destroy-server' }, { click: 'btn:destroy-confirm' }, { waitFor: 'btn:destroy-error-details' }],
    }),
    ...pub(
        {
            id: 'pub-relay-remove-done',
            title: 'Remove a relay · the server deleted, nothing left that costs money',
        }, {
        params: { destroy: 'done' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:relay-remove' }, { click: 'btn:destroy-server' }, { click: 'btn:destroy-confirm' }, { waitFor: 'btn:destroy-report-details' }],
    }),
    ...pub(
        {
            id: 'pub-relay-remove-kept',
            title: 'Remove a relay · the server deleted, an address still costs money, the relay stays in Daal',
        }, {
        params: { destroy: 'kept' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { click: 'btn:relay-remove' }, { click: 'btn:destroy-server' }, { click: 'btn:destroy-confirm' }, { waitFor: 'btn:destroy-report-details' }],
    }),
    ...pub(
        {
            id: 'pub-relay-waiting',
            title: 'Relay page · a person waits for an answer',
        }, {
        waiting: true,
        steps: OPEN_RELAY,
    }),
    ...pub(
        {
            id: 'pub-relay-relay-only',
            title: 'Relay page · someone only the relay knows',
        }, {
        relayOnly: true,
        steps: [...OPEN_RELAY, { scroll: 'key:pub.people.title' }],
    }),
    ...pub(
        {
            id: 'pub-person-more',
            title: 'Person · the ⋯ menu (new file, remove access)',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:person-more', nth: 0 }],
    }),
    ...pub(
        {
            id: 'pub-person-send',
            title: 'Person · the send sheet',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:person-send', nth: 0 }],
    }),
    // Wave 2, lane 2C (docs/harness-scenarios.md).
    ...pub(
        {
            // UX-28: the send sheet's check words, seven letters each in
            // both languages (the layout's worst case).
            id: 'pub-send-words-long',
            title: 'Person · the send sheet, seven-letter check words',
        }, {
        words: 'long',
        steps: [...OPEN_RELAY, { click: 'btn:person-send', nth: 0 }, { waitFor: 'css:[data-testid="send-words"]' }],
    }),
    ...pub(
        {
            // WORDS-mismatch: a relay set up before the words changed.
            id: 'pub-words-changed',
            title: 'Relay page · "Your check words changed", once',
        }, {
        wordsChanged: true,
        params: { backup: 'last' },
        steps: [...OPEN_RELAY, { waitFor: 'css:[data-testid="check-words-changed"]' }],
    }),
    ...pub(
        {
            // SD-3: a live relay that was never backed up.
            id: 'pub-relay-not-backed-up',
            title: 'Relay page · not backed up',
        }, {
        params: { backup: 'never' },
        steps: [...OPEN_RELAY, { waitFor: 'css:[data-testid="backup-card"]' }],
    }),
    ...pub(
        {
            // PB-21: no plain key file without developer tools.
            id: 'pub-danger-no-plain-key',
            title: 'Relay page · Danger zone, no plain key file',
        }, {
        params: { backup: 'last' },
        steps: [...OPEN_RELAY, { click: 'btn:danger-zone' }, { sleep: 300 }],
    }),
    ...pub(
        {
            // PB-21: developer tools on, the plain key file is there.
            id: 'pub-danger-plain-key-dev',
            title: 'Relay page · Danger zone, developer tools on',
        }, {
        params: { backup: 'last' },
        steps: [{ dev: true }, ...OPEN_RELAY, { click: 'btn:danger-zone' }, { scroll: 'btn:recovery-key' }],
    }),
    // "New files for everyone" (publisher/refile/): the question, then
    // the list after the files were made, the first one handed over.
    ...pub(
        {
            id: 'pub-refile-ask',
            title: 'People · "New files for everyone", the question',
        }, { params: { refile: '1' }, steps: [...OPEN_RELAY, { click: 'btn:people-more' }, { click: 'btn:refile' }, { waitFor: 'css:[data-refile-stage="ask"]' }] }),
    ...pub(
        {
            id: 'pub-refile-list',
            title: 'People · "New files for everyone", send one by one',
        }, { params: { refile: '1' }, steps: [...OPEN_RELAY, { click: 'btn:people-more' }, { click: 'btn:refile' }, { click: 'btn:refile-go' }, { waitFor: 'css:[data-refile-stage="list"]' }, { click: 'btn:refile-send', nth: 0 }, { click: 'btn:share' }, { waitFor: 'css:[data-testid="refile-tick"]' }] }),
    ...pub(
        {
            id: 'pub-person-sent',
            title: 'Person · after "Send with an app" (no toast)',
        }, {
        steps: [...OPEN_RELAY, { keep: true }, ...sendPerson('share'), { sleep: 400 }],
    }),
    ...pub(
        {
            id: 'pub-person-saved',
            title: 'Person · after "Save to phone"',
        }, {
        steps: [...OPEN_RELAY, { keep: true }, ...sendPerson('save'), { sleep: 400 }],
    }),
    ...pub(
        {
            id: 'pub-person-copied',
            title: 'Person · after "Copy as text"',
        }, {
        steps: [...OPEN_RELAY, { keep: true }, ...sendPerson('copy'), { sleep: 400 }],
    }),
    ...pub(
        {
            id: 'pub-person-add',
            title: 'Person · add a person',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:add-person' }],
    }),
    ...pub(
        {
            id: 'pub-person-add-filled',
            title: 'Person · add a person, name and pasted address',
        }, {
        steps: [
            ...OPEN_RELAY,
            { click: 'btn:add-person' },
            { type: 'css:input', text: 'Khaleh', nth: 0 },
            // Pasted from a chat, with its line breaks and spaces.
            { type: 'css:input, textarea', text: 'daal1 etlt 40k2 l6at ajh7 h2lv 4l46 hm90\naw47 etlt 40k2 l6at ajh7 h2lq 8rah 2x', nth: 1 },
        ],
    }),
    ...pub(
        {
            id: 'pub-person-links',
            title: 'Person · links for other apps (one link, the rest folded)',
        }, {
        steps: [
            ...OPEN_RELAY,
            { click: 'btn:person-more', nth: 0 },
            { click: 'btn:links' },
            { waitFor: 'css:[data-testid="share-links-sheet"]' },
            { sleep: 300 },
        ],
    }),
    ...pub(
        {
            id: 'pub-person-remove',
            title: 'Person · remove access, confirm',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:person-more', nth: 0 }, { click: 'btn:remove' }],
    }),
    ...pub(
        {
            id: 'pub-qr-person',
            title: 'QR · one person\'s file',
        }, {
        steps: [...OPEN_RELAY, ...sendPerson('qr'), { sleep: 800 }],
    }),
    ...pub(
        {
            id: 'pub-qr-everyone',
            title: 'QR · the file for everyone',
        }, {
        steps: [...OPEN_RELAY, ...sendEveryone('qr'), { sleep: 800 }],
    }),
    ...pub(
        {
            id: 'pub-everyone-send',
            title: 'Everyone file · the send sheet',
        }, {
        steps: [...OPEN_RELAY, { click: 'btn:everyone-send' }],
    }),
    ...pub(
        {
            id: 'pub-everyone-copied',
            title: 'Everyone file · after "Copy as text"',
        }, {
        steps: [...OPEN_RELAY, { keep: true }, ...sendEveryone('copy'), { sleep: 400 }],
    }),
    ...pub(
        {
            id: 'pub-backup-first',
            title: 'Backup · first time',
        }, {
        params: { backup: 'never' },
        steps: [{ click: 'btn:backup' }],
    }),
    // CALM-TEXT: the first-time backup page with its "Details" open.
    ...pub(
        {
            id: 'pub-backup-first-details',
            title: 'Backup · first time, "Details" open',
        }, {
        params: { backup: 'never' },
        steps: [{ click: 'btn:backup' }, { click: 'btn:backup-contents' }],
    }),
    ...pub(
        {
            id: 'pub-backup-words',
            title: 'Backup · the twelve words shown',
        }, {
        params: { backup: 'never' },
        steps: [{ click: 'btn:backup' }, { click: 'btn:create-words' }],
    }),
    ...pub(
        {
            id: 'pub-backup-confirm',
            title: 'Backup · check three of the words',
        }, {
        params: { backup: 'never' },
        steps: [{ click: 'btn:backup' }, { click: 'btn:create-words' }, { click: 'btn:wrote' }],
    }),
    ...pub(
        {
            id: 'pub-backup-stale',
            title: 'Backup · out of date',
        }, {
        params: { backup: 'stale' },
        steps: [{ click: 'btn:backup' }],
    }),
    ...pub(
        {
            id: 'pub-backup-saved',
            title: 'Backup · saved to Downloads',
        }, {
        params: { backup: 'last' },
        // A current backup has no badge: the list's ⋯ holds "Back up".
        steps: [...relaysMenu('backup'), { click: 'btn:save-downloads' }],
    }),
    ...pub(
        {
            id: 'pub-restore',
            title: 'Restore · choose the file',
        }, {
        steps: relaysMenu('restore-link'),
    }),
    ...pub(
        {
            id: 'pub-restore-fresh',
            title: 'Restore · from the first-run empty state',
        }, {
        relays: 'none',
        steps: [{ click: 'btn:restore-link' }],
    }),
    ...pub(
        {
            id: 'pub-restore-words',
            title: 'Restore · type the twelve words',
        }, {
        steps: [...relaysMenu('restore-link'), { click: 'btn:choose' }],
    }),
    ...pub(
        {
            id: 'pub-restore-preview',
            title: 'Restore · what the backup holds',
        }, {
        steps: [
            ...relaysMenu('restore-link'),
            { click: 'btn:choose' },
            { type: 'css:textarea', text: 'legal winner thank year wave sausage worth useful legal winner thank yellow' },
            { click: 'btn:open' },
        ],
    }),
    ...pub(
        {
            id: 'pub-wizard-1',
            title: 'Wizard · 1 where the relay lives (hosting companies)',
        }, { relays: 'none', steps: START_WIZARD }),
    ...pub(
        {
            id: 'pub-wizard-1-key',
            title: 'Wizard · 1 hosting account key',
        }, { relays: 'none', steps: WIZARD_TO_KEY }),
    ...pub(
        {
            id: 'pub-wizard-1-filled',
            title: 'Wizard · 1 key pasted',
        }, {
        relays: 'none',
        steps: [...WIZARD_TO_KEY, { type: 'css:input', text: 'hcloud_Zx9VtQe1pL4mR7sK2wY8bN3cF6hJ0dA5' }],
    }),
    ...pub(
        {
            id: 'pub-wizard-2',
            title: 'Wizard · 2 name and size',
        }, {
        relays: 'none',
        steps: [...WIZARD_TO_2, { sleep: 600 }],
    }),
    // CALM-TEXT: "More ways to connect" opened on name and size.
    ...pub(
        {
            id: 'pub-wizard-2-more',
            title: 'Wizard · 2 name and size, "More ways to connect" open',
        }, {
        relays: 'none',
        steps: [...WIZARD_TO_2, { sleep: 600 }, { click: 'css:[data-testid="more-ways"] button' }, { scroll: 'css:#more-ways-body' }],
    }),
    ...pub(
        {
            id: 'pub-wizard-extras',
            title: 'Wizard · 3 more protection (optional)',
        }, {
        relays: 'none',
        steps: WIZARD_TO_EXTRAS,
    }),
    ...pub(
        {
            id: 'pub-wizard-3-building',
            title: 'Wizard · 3 building',
        }, {
        relays: 'none',
        steps: [...WIZARD_TO_EXTRAS, { click: 'key:wiz.plan.next' }, { waitFor: 'key:wiz.build.hint' }, { sleep: 700 }, { freeze: true }],
    }),
    // CALM-TEXT 2 (publisher-setup): states that had no picture. The
    // wizard's own harness previews (`?build=`, `?recover=`) drive them.
    ...pub(
        {
            id: 'pub-wizard-3-not-answering',
            title: 'Wizard · 3 building, the relay does not answer this phone yet',
        }, {
        relays: 'none',
        params: { build: 'unreachable' },
        steps: [...WIZARD_TO_EXTRAS, { click: 'key:wiz.plan.next' }, { waitFor: 'css:[data-testid="build-not-answering"]' }, { freeze: true }],
    }),
    ...pub(
        {
            id: 'pub-setup-recover-unknown',
            title: 'Wizard · interrupted setup, Daal could not check the account',
        }, {
        relays: 'none',
        params: { recover: 'unknown' },
        steps: [...START_WIZARD, { waitFor: 'css:[data-testid="setup-recovery"][data-state="unknown"]' }],
    }),
    ...pub(
        {
            id: 'pub-setup-recover-confirm',
            title: 'Wizard · interrupted setup, a server runs: "Delete for good?" with the list',
        }, {
        relays: 'none',
        params: { recover: 'server_running' },
        steps: [
            ...START_WIZARD,
            { waitFor: 'css:[data-testid="setup-recovery"][data-state="server_running"]' },
            { click: 'css:[data-button="delete_server"]' },
            { waitFor: 'key:pub.setup.recover.confirm.final' },
        ],
    }),
    ...pub(
        {
            id: 'pub-wizard-3-done',
            title: 'Wizard · 3 relay ready',
        }, {
        relays: 'none',
        // The done screen waits for "Add the first person" (no hand-off).
        steps: [...WIZARD_TO_EXTRAS, { click: 'key:wiz.plan.next' }, { waitFor: 'key:wiz.build.done.eyebrow' }],
    }),
    ...pub(
        {
            // SD-3: the done screen's backup line, with the words.
            id: 'pub-wizard-3-done-backup',
            title: 'Wizard · 3 relay ready, "not in a backup yet"',
        }, {
        relays: 'none',
        steps: [
            ...WIZARD_TO_EXTRAS,
            { click: 'key:wiz.plan.next' },
            { waitFor: 'key:wiz.build.done.eyebrow' },
            { scroll: 'css:[data-testid="wizard-backup"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-wizard-3-add-first',
            title: 'Wizard · 3 done → "Add the first person"',
        }, {
        relays: 'none',
        steps: [
            ...WIZARD_TO_EXTRAS,
            { click: 'key:wiz.plan.next' },
            { waitFor: 'key:wiz.build.done.eyebrow' },
            { click: 'btn:add-first-person' },
            { sleep: 600 },
        ],
    }),

    // --- Recipient: import, scan, address (fake shell + taps) ---
    ...rcp(
        {
            id: 'rcp-add-sheet',
            title: 'Add a file · the sheet',
        }, 'connection', [{ click: 'btn:add-my-file' }]),
    ...rcp(
        {
            id: 'rcp-add-paste-tab',
            title: 'Add a file · "Paste text", nothing on the clipboard',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
    ]),
    ...rcp(
        {
            // The moment the text is recognised, before it goes on by
            // itself (the 400 ms settle is held).
            id: 'rcp-paste-ready',
            title: 'Add a file · text pasted, recognised',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
        { waitFor: 'css:textarea' },
        // Timers stop before the text lands, so the 400 ms settle that
        // would carry it on never fires.
        { freeze: true },
        { type: 'css:textarea', text: PASTED_FILE },
        { sleep: 300 },
    ]),
    ...rcp(
        {
            // Several items in one paste: the list, before "Add all".
            id: 'rcp-paste-multi',
            title: 'Add a file · a paste with several items',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
        { waitFor: 'css:textarea' },
        { freeze: true },
        {
            type: 'css:textarea',
            text:
                'Fresh servers, send to friends:\n' +
                'vless://00000000-0000-4000-8000-000000000001@a.example.org:443?security=reality&pbk=AAAA&sid=01#Server%201\n' +
                'trojan://pass@b.example.org:443?sni=b.example.org#Server%202\n' +
                'wg://key@c.example.org:51820#Server%203\n' +
                'tg://proxy?server=p.example.org&port=443&secret=ee00ff\n' +
                'https://sub.example.org/list',
        },
        { sleep: 300 },
    ]),
    ...rcp(
        {
            id: 'rcp-paste-unknown',
            title: 'Add a file · pasted text that is not a Daal file',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
        { type: 'css:textarea', text: 'Salam! See you on Friday.' },
        { sleep: 900 },
    ]),
    // CALM-TEXT (recipient-add): states that had long text and no picture.
    ...rcp(
        {
            id: 'rcp-paste-telegram',
            title: 'Add a file · a pasted Telegram proxy: the badge and "Open in Telegram"',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
        { type: 'css:textarea', text: 'tg://proxy?server=p.example.org&port=443&secret=ee000000000000000000000000000000' },
        { sleep: 900 },
    ]),
    ...rcp(
        {
            id: 'rcp-paste-link',
            title: 'Add a file · one pasted link, waiting for "Add"',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-paste' },
        { type: 'css:textarea', text: 'vless://00000000-0000-4000-8000-000000000001@a.example.org:443?security=reality&pbk=AAAA&sid=01#Server%201' },
        { sleep: 900 },
    ]),
    ...rcp(
        {
            id: 'rcp-add-code',
            title: 'Add a file · "I was sent a code"',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-code' },
        { waitFor: 'btn:standby-code-go' },
    ]),
    ...rcp(
        {
            id: 'rcp-add-code-unavailable',
            title: 'Add a file · a code Daal could not use',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-code' },
        { type: 'css:input[data-button="standby-code-input"]', text: 'ABCD EFGH JKLM NPQR STUV WXYZ 23' },
        { click: 'btn:standby-code-go' },
        { sleep: 600 },
    ]),
    ...rcp(
        {
            id: 'rcp-import-trust',
            title: 'Add a file · new publisher, check the words',
        }, 'connection', PASTE, { importVerdict: 'trust' }),
    ...rcp(
        {
            id: 'rcp-import-trust-more',
            title: 'Add a file · new publisher, "Other choices" open',
        }, 'connection', [...PASTE, { click: 'btn:trust-more' }], { importVerdict: 'trust' }),
    ...rcp(
        {
            id: 'rcp-import-refused',
            title: 'Add a file · refused',
        }, 'connection', PASTE, { importVerdict: 'refused' }),
    ...rcp(
        {
            // MUST KEEP 10: a publisher whose key changed blocks the import.
            id: 'rcp-import-key-changed',
            title: 'Add a file · the publisher\'s key changed',
        }, 'connection', PASTE, { importVerdict: 'changed' }),
    ...rcp(
        {
            // MUST KEEP 16: Daal did not start.
            id: 'home-notice-engine',
            title: 'Home · notice: Daal did not start',
        }, 'connection', [{ sleep: 400 }], { engineDown: true }),
    ...rcp(
        {
            id: 'rcp-import-done',
            title: 'Add a file · imported',
        }, 'connection', PASTE, { importVerdict: 'imported' }),
    ...rcp(
        {
            id: 'rcp-import-partial',
            title: 'Add a file · imported, one way not usable here',
        }, 'connection', PASTE, { importVerdict: 'partial' }),
    ...rcp(
        {
            id: 'rcp-import-newer-app',
            title: 'Add a file · imported, one way needs a newer Daal: Details open',
            // A person gets the fold only for a way they can get back.
        }, 'connection', [...PASTE, { click: 'btn:import-partial' }], { importVerdict: 'partial_newer' }),
    ...rcp(
        {
            id: 'rcp-import-partial-open',
            title: 'Add a file · imported, one way not usable here: Details open (developer tools on)',
            // The fold on "File added" is a developer's only (CALM-TEXT).
        }, 'connection', [{ dev: true }, ...PASTE, { click: 'btn:import-partial' }], { importVerdict: 'partial' }),
    ...rcp(
        {
            // "Choose a file": the picker returns a file, and the sheet
            // goes on by itself to the result.
            id: 'rcp-file-done',
            title: 'Add a file · a chosen file, imported',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-choose-file' },
        { sleep: 900 },
    ], { importVerdict: 'imported', picked: 'content://downloads/Maman.sbp' }),
    ...rcp(
        {
            id: 'rcp-file-trust',
            title: 'Add a file · a chosen file, new publisher',
        }, 'connection', [
        { click: 'btn:add-my-file' },
        { click: 'btn:add-choose-file' },
        { sleep: 900 },
    ], { importVerdict: 'trust', picked: 'content://downloads/Maman.sbp' }),
    ...rcp(
        {
            // Android "Open with Daal" from a messenger: Home opens the
            // check by itself.
            id: 'rcp-opened-file',
            title: 'Opened from a messenger · new publisher',
        }, 'connection', [{ waitFor: 'btn:trust-yes' }], {
        importVerdict: 'trust',
        opened: '/staging/opened/opened-7f3a.sbp',
    }),
    ...rcp(
        {
            // H1: the engine gave no check words. No question, only "No".
            id: 'rcp-trust-no-words',
            title: 'Opened from a messenger · no check words to show',
        }, 'connection', [{ waitFor: 'btn:trust-no' }], {
        importVerdict: 'trust_no_words',
        opened: '/staging/opened/opened-7f3a.sbp',
    }),
    ...rcp(
        {
            id: 'rcp-opened-file-known',
            title: 'Opened from a messenger · publisher already trusted',
        }, 'connection', [{ waitFor: 'btn:import-connect' }], {
        importVerdict: 'imported',
        opened: '/staging/opened/opened-7f3a.sbp',
    }),
    ...rcp(
        {
            id: 'rcp-opened-text',
            // Daal is no longer in the share menu for text (decision 3);
            // a text that comes anyway is refused like a paste.
            title: 'Opened text that is not a Daal file',
        }, 'connection', [{ sleep: 900 }], {
        opened: '/staging/opened/opened-7f3a.txt',
    }),
    ...rcp(
        {
            id: 'rcp-network-add',
            title: 'Files · add from the Files tab',
        }, 'network', [{ click: 'btn:add' }]),
    ...rcp(
        {
            id: 'rcp-files-more',
            title: 'Files · the ⋯ menu',
        }, 'network', [{ click: 'btn:files-more' }]),
    ...rcp(
        {
            id: 'rcp-file-sheet',
            title: 'Files · one file opened',
        }, 'network', [{ click: 'btn:file-row', nth: 0 }]),
    ...rcp(
        {
            id: 'rcp-file-sheet-more',
            title: 'Files · one file, its ⋯ menu',
        }, 'network', [{ click: 'btn:file-row', nth: 0 }, { click: 'btn:file-more' }]),
    ...rcp(
        {
            id: 'rcp-scan',
            title: 'Scan · camera',
        }, 'network', [{ click: 'btn:add' }, { click: 'btn:add-scan' }, { sleep: 600 }]),
    ...rcp(
        {
            id: 'rcp-scan-paste',
            title: 'Scan · paste frames tab (developer tools)',
        }, 'network', [
        { dev: true },
        { click: 'btn:add' },
        { click: 'btn:add-scan' },
        { click: 'key:scan.mode.paste' },
    ]),
    ...rcp(
        {
            id: 'rcp-scan-progress',
            title: 'Scan · part of the file read',
        }, 'network', scanFeed(5)),
    ...rcp(
        {
            id: 'rcp-scan-trust',
            title: 'Scan · done, new publisher',
        }, 'network', scanFeed(14), { importVerdict: 'trust' }),
    ...rcp(
        {
            id: 'rcp-scan-done',
            title: 'Scan · done, imported',
        }, 'network', scanFeed(14), { importVerdict: 'imported' }),
    ...rcp(
        {
            id: 'rcp-scan-partial',
            title: 'Scan · done, one way not usable here',
        }, 'network', scanFeed(14), { importVerdict: 'partial' }),
    ...rcp(
        {
            id: 'rcp-scan-refused',
            title: 'Scan · done, refused',
        }, 'network', scanFeed(14), { importVerdict: 'refused' }),
    ...rcp(
        {
            // The address is made when the sheet opens.
            id: 'rcp-address-before',
            title: 'My address · first open (made on open)',
        }, 'network', [{ click: 'btn:files-more' }, { click: 'btn:my-address' }, { sleep: 400 }]),
    ...rcp(
        {
            id: 'rcp-address-copied',
            title: 'My address · copied',
        }, 'network', [
        { click: 'btn:files-more' },
        { click: 'btn:my-address' },
        // The "Copied" toast hides itself after 3.5 s.
        { keep: 1000 },
        { click: 'btn:copy-address' },
    ], { identity: 'made' }),
    ...rcp(
        {
            id: 'rcp-address-after',
            title: 'My address · made',
        }, 'network', [{ click: 'btn:files-more' }, { click: 'btn:my-address' }, { sleep: 300 }], {
        identity: 'made',
    }),
    ...rcp(
        {
            // Android: the share sheet exists, "Send address" comes first.
            id: 'rcp-address-android',
            title: 'My address · on Android',
        }, 'network', [{ click: 'btn:files-more' }, { click: 'btn:my-address' }, { sleep: 300 }], {
        identity: 'made',
        android: true,
    }),
    ...rcp(
        {
            // Settings → Advanced with an address made: "Get a new
            // address" and its checkbox (MUST KEEP 15).
            id: 'settings-advanced-address',
            title: 'Settings · Advanced, this phone\'s address',
        }, 'connection', [
            { click: 'btn:tab-settings', optional: true },
            { click: 'btn:nav-settings', optional: true },
            { click: 'btn:advanced-row' },
            { sleep: 400 },
        ], { identity: 'made' }),
    ...rcp(
        {
            // No file yet: Home's link goes straight to the address.
            id: 'rcp-address-no-file',
            title: 'My address · from Home with no file',
        }, 'connection', [{ click: 'btn:no-file-address' }, { sleep: 400 }]),

    // --- Network test (Settings → Advanced → Network test, fake engine) ---
    ...nt(
        {
            id: 'settings-advanced-nettest',
            title: 'Advanced shows the row',
        }, { state: 'idle' }, [], { stop: 'advanced' }),
    ...nt(
        {
            id: 'nettest-consent',
            title: 'what is tested, before Start',
        }, { state: 'idle' }),
    ...nt(
        {
            id: 'nettest-consent-details',
            title: 'before Start, Details open: what the test touches',
        }, { state: 'idle' }, [
        { click: 'btn:nettest-consent-details' },
        { waitFor: 'css:[data-testid="nettest-consent-details"]' },
        { scroll: 'css:[data-testid="nettest-consent-details"]' },
    ]),
    ...nt(
        {
            id: 'nettest-consent-connected',
            title: 'Daal is connected: disconnect first',
        }, { state: 'idle' }, [{ scroll: 'css:[data-testid="nettest-connected"]' }], {
        connected: true,
    }),
    ...nt(
        {
            id: 'nettest-refused-rate',
            title: 'refused: run here recently',
        }, { state: 'idle', refuse: 'rate_limited' }, [
        { click: 'btn:nettest-start' },
        { waitFor: 'css:[data-testid="nettest-refused"]' },
        { scroll: 'css:[data-testid="nettest-refused"]' },
    ]),
    ...nt(
        {
            id: 'nettest-refused-shared',
            title: 'refused: test relay shares an address',
        }, { state: 'idle', refuse: 'test_relay_shared' }, [
        { click: 'btn:nettest-start' },
        { waitFor: 'css:[data-testid="nettest-refused"]' },
        { scroll: 'css:[data-testid="nettest-refused"]' },
    ]),
    ...nt(
        {
            id: 'nettest-refused-local-blocked',
            title: 'refused: the phone blocks connections without a VPN',
        }, { state: 'idle', refuse: 'local_blocked' }, [
        { click: 'btn:nettest-start' },
        { waitFor: 'css:[data-testid="nettest-refused"]' },
        { scroll: 'css:[data-testid="nettest-refused"]' },
    ]),
    ...nt(
        {
            id: 'nettest-running',
            title: 'running, step n of N',
        }, { state: 'idle' }, [
        { click: 'btn:nettest-start' },
        { sleep: 2600 },
        { freeze: 'css:[data-testid="nettest-running"]' },
    ]),
    ...nt(
        {
            id: 'nettest-result',
            title: 'result, Daal not connected',
        }, { state: 'done' }),
    ...nt(
        {
            id: 'nettest-result-connected',
            title: 'result, Daal connected again',
        }, { state: 'done' }, [], { connected: true }),
    ...nt(
        {
            id: 'nettest-aborted-vpn',
            title: 'stopped: another VPN came up',
        }, { state: 'aborted', abort: 'vpn_active' }),
    ...nt(
        {
            id: 'nettest-blackout',
            title: 'international internet cut',
        }, { state: 'blackout' }),
    ...nt(
        {
            id: 'nettest-run-again',
            title: 'stopped early: Run again shows the consent over the kept report',
        }, { state: 'aborted', abort: 'backgrounded' }, [
        { click: 'btn:nettest-again' },
        { waitFor: 'css:[data-testid="nettest-replaces"]' },
    ]),
    ...nt(
        {
            id: 'nettest-run-again-start',
            title: 'Run again: the lines right above Start',
        }, { state: 'aborted', abort: 'backgrounded' }, [
        { click: 'btn:nettest-again' },
        { waitFor: 'css:[data-testid="nettest-before"]' },
        { scroll: 'css:[data-testid="nettest-before"]' },
    ]),
    ...nt(
        {
            id: 'nettest-show-all',
            title: 'result: show everything',
        }, { state: 'done' }, [
        { click: 'btn:nettest-show-all' },
        { waitFor: 'css:[data-testid="nettest-report-json"]' },
        { scroll: 'css:[data-testid="nettest-report-json"]' },
    ], { connected: true }),
    ...nt(
        {
            id: 'nettest-consent-start',
            title: 'the lines right above Start',
        }, { state: 'idle' }, [{ scroll: 'css:[data-testid="nettest-before"]' }]),
    ...nt(
        {
            // The box "Turn off any VPN first." is drawn on every platform;
            // this is the same consent at computer size.
            id: 'nettest-consent-computer',
            title: 'before Start, on a computer: turn off any VPN',
        }, { state: 'idle' }, [{ scroll: 'css:[data-testid="nettest-before"]' }], { computer: true }),
    ...nt(
        {
            // Finished, but the engine skipped part of a stage for time: the
            // one state line under "The test finished"; the findings are not drawn.
            id: 'nettest-result-skipped',
            title: 'result: finished, some steps skipped',
        }, {
        state: 'done',
        summary: ['netTest.summary.relayCutAtStart', 'netTest.summary.quicClosed', 'netTest.summary.incomplete', 'netTest.summary.privacy'],
    }),
    ...nt(
        {
            // The phone itself blocked the test: the reason and the step
            // outside Daal, as the refusal says them.
            id: 'nettest-aborted-local-blocked',
            title: 'stopped: the phone blocks connections without a VPN',
        }, {
        state: 'aborted',
        abort: 'local_blocked',
        summary: ['netTest.summary.localBlocked', 'netTest.summary.privacy'],
    }),
    ...nt(
        {
            id: 'nettest-after-send',
            title: 'sent: delete it from this phone?',
        }, { state: 'done' }, [
        { click: 'btn:nettest-send' },
        { waitFor: 'css:[data-testid="nettest-ask-delete"]' },
        { scroll: 'css:[data-testid="nettest-ask-delete"]' },
    ], { connected: true }),
    ...nt(
        {
            id: 'nettest-deleted',
            title: 'report deleted',
        }, { state: 'done' }, [
        { click: 'btn:nettest-delete' },
        { waitFor: 'css:[data-testid="nettest-deleted"]' },
    ]),
    // Publisher: the test relay and the report opener.
    ...pub(
        {
            id: 'pub-relay-test-relay',
            title: 'Relay page · ⋯ → use as test relay',
        }, { netTest: { state: 'none' }, steps: [...OPEN_RELAY, ...relayMenu('test-relay'), { sleep: 300 }] }),
    ...pub(
        {
            id: 'pub-relay-test-relay-confirm',
            title: 'Relay page · people connect with it: asked a second time',
        }, {
        netTest: { state: 'none' },
        steps: [
            ...OPEN_RELAY,
            ...relayMenu('test-relay'),
            { click: 'btn:test-relay-on' },
            { waitFor: 'css:[data-testid="test-relay-confirm"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-test-relay-done',
            title: 'Relay page · test relay made on a relay in use',
        }, {
        netTest: { state: 'none' },
        steps: [
            ...OPEN_RELAY,
            ...relayMenu('test-relay'),
            { click: 'btn:test-relay-on' },
            { click: 'btn:test-relay-on-anyway' },
            { waitFor: 'css:[data-testid="test-relay-done"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-relay-test-relay-separate',
            title: 'Relay page · a separate relay nobody uses',
        }, {
        netTest: { state: 'none', relayPeople: 0, relayEveryone: false },
        steps: [...OPEN_RELAY, ...relayMenu('test-relay'), { sleep: 300 }],
    }),
    ...pub(
        {
            id: 'pub-relay-test-relay-separate-done',
            title: 'Relay page · test relay made on a separate relay',
        }, {
        netTest: { state: 'none', relayPeople: 0, relayEveryone: false },
        steps: [
            ...OPEN_RELAY,
            ...relayMenu('test-relay'),
            { click: 'btn:test-relay-on' },
            { waitFor: 'css:[data-testid="test-relay-done"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-report-open',
            title: 'Relay list · ⋯ → open a network test report',
        }, {
        netTest: { state: 'none', testRelayOn: true },
        picked: 'content://downloads/net-ab12cd34.dat',
        steps: [...relaysMenu('open-report'), { click: 'btn:report-pick' }, { waitFor: 'css:[data-testid="report-head"]' }],
    }),
    ...pub(
        {
            id: 'pub-report-open-stage-c',
            title: 'Report · the test relay stage',
        }, {
        netTest: { state: 'none', testRelayOn: true },
        picked: 'content://downloads/net-ab12cd34.dat',
        steps: [
            ...relaysMenu('open-report'),
            { click: 'btn:report-pick' },
            { waitFor: 'css:[data-testid="report-stage-C"]' },
            { scroll: 'css:[data-testid="report-stage-C"]' },
        ],
    }),
    ...pub(
        {
            id: 'pub-report-not-ours',
            title: 'Report · no key on this phone opens it',
        }, {
        netTest: { state: 'none', testRelayOn: true, reportOpen: 'not_ours' },
        picked: 'content://downloads/net-ab12cd34.dat',
        steps: [...relaysMenu('open-report'), { click: 'btn:report-pick' }, { waitFor: 'css:[data-testid="report-failure"]' }],
    }),
];

// ---- builders for the fake-shell scenarios ----

/** Settings → Advanced (→ Network test) on the fake engine
 *  (harness/netTestFake.ts), with the relay file held, so the test relay
 *  belongs to "Pars Relays". */
function nt(
    { id, title }: { id: string; title: string },
    netTest: NetTestFake,
    steps: DriveStep[] = [],
    over: { connected?: boolean; stop?: 'advanced'; computer?: boolean } = {},
): Scenario[] {
    const open: DriveStep[] = [
        { click: 'btn:tab-settings', optional: true },
        { click: 'btn:nav-settings', optional: true },
        { click: 'btn:advanced-row' },
        { waitFor: 'btn:nettest-row' },
    ];
    if (over.stop !== 'advanced') open.push({ click: 'btn:nettest-row' }, { sleep: 300 });
    else open.push({ scroll: 'btn:nettest-row' });
    return [
        {
            id,
            title: `Network test · ${title}`,
            screen: 'settings',
            state: 'fake-shell',
            connection: over.connected
                ? { ...CONN_BASE, state: 'connected', routeRunning: true, routeCheck: 'ok', activeRoute: RELAY_R1, auto: RELAY_AUTO_ON_R1 }
                : { ...CONN_BASE, state: 'disconnected' },
            availableRoutes: RELAY_FILE_ROUTES,
            fake: { relays: 'none', open: 'connection', android: !over.computer, netTest, steps: [...open, ...steps] },
        },
    ];
}
//
// Declared as functions (hoisted) so the catalog above can use them.
// Each `id:` sits on its own line so tools/screenshot-harness.mjs, which
// reads ids from this file's text, finds them too.

function pub({ id, title }: { id: string; title: string }, fake: Partial<FakeShell>): Scenario[] {
    return [
        {
            id,
            title: `Publisher · ${title}`,
            screen: 'publisher',
            state: 'fake-shell',
            connection: { ...CONN_BASE, state: 'disconnected' },
            fake: { relays: 'two', health: 'good', open: 'publisher', ...fake },
        },
    ];
}

/** The Files tab with the relay file (RELAY_FILE_ROUTES), connected
 *  automatically on r1 unless `over` says otherwise; `steps` open it. */
function filesRelay(
    { id, title }: { id: string; title: string },
    steps: DriveStep[],
    over: Partial<Scenario> = {},
): Scenario[] {
    return [
        {
            id,
            title,
            screen: 'network',
            initialRoute: '/routes',
            connection: {
                ...CONN_BASE,
                state: 'connected',
                routeRunning: true,
                routeCheck: 'ok',
                activeRoute: RELAY_R1,
                auto: RELAY_AUTO_ON_R1,
            },
            availableRoutes: RELAY_FILE_ROUTES,
            steps,
            ...over,
        },
    ];
}

function rcp(
    { id, title }: { id: string; title: string },
    open: 'connection' | 'network',
    steps: DriveStep[],
    extra: Partial<FakeShell> = {},
): Scenario[] {
    return [
        {
            id,
            title: `Recipient · ${title}`,
            screen: 'modal',
            state: 'fake-shell',
            connection: { ...CONN_BASE, state: 'disconnected' },
            availableRoutes: open === 'connection' ? [] : DEFAULT_AVAILABLE_ROUTES,
            fake: { relays: 'none', open, steps, ...extra },
        },
    ];
}

/** Open the scanner, feed `n` frames through the developer frame lane,
 *  then picture it as a recipient sees it: back on the camera with its
 *  ring, developer tools off. `from` opens the add sheet. */
function scanFeed(n: number, from = 'btn:add'): DriveStep[] {
    const lines: string[] = [];
    for (let i = 0; i < n; i++) {
        // 144 base64url characters: one 108-byte frame.
        lines.push(`AQ${String.fromCharCode(65 + i)}` + 'Lm4Rt8Vx2Bz6Nc0Qe3Gs7Jw1Hy5Ku9Pa'.repeat(4) + 'ABCDE');
    }
    return [
        { dev: true },
        { click: from },
        { click: 'btn:add-scan' },
        { click: 'key:scan.mode.paste' },
        { type: 'css:textarea', text: lines.join('\n') },
        { click: 'key:scan.paste.feed' },
        { sleep: 600 },
        // Still scanning: back to the camera lane (its tab is there while
        // developer tools are on). A finished scan has moved on already.
        { click: 'key:scan.mode.camera', optional: true },
        { dev: false },
        { sleep: 400 },
    ];
}

// ---- helpers ----

const DEFAULT_SCENARIO_ID = 'connection-connected';

/** Find the active scenario from the URL `?harness=` query param. */
export function scenarioFromUrl(): Scenario | null {
    try {
        const params = new URLSearchParams(window.location.search);
        const v = params.get('harness');
        if (!v) return null;
        return SCENARIOS.find((s) => s.id === v) ?? null;
    } catch {
        return null;
    }
}

/** True when the URL contains a valid `?harness=` query. */
export function isHarnessActive(): boolean {
    return scenarioFromUrl() !== null;
}

/** Active scenario; falls back to a default if a stale id is in the URL. */
export function activeScenario(): Scenario {
    return (
        scenarioFromUrl() ??
        SCENARIOS.find((s) => s.id === DEFAULT_SCENARIO_ID) ??
        SCENARIOS[0]
    );
}
