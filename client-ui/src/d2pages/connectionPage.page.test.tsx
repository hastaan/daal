// Home (ConnectionPage), the whole page mounted in the mini DOM against
// the harness backend (AC-26, TW-16f): the tap, an automatic pass and
// its Cancel, a verdict and Try again, the one-notice order (the
// store-reset notice above the Always-on nudge, F17-D), and "Try this
// way again" after a picked way failed (F9).
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr, type FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import type { AutoStatus, ConnectionSummary, RouteDisplayRow } from '../contract/D2Contract';
import type { Scenario } from '../harness/scenarios';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

let fake: unknown = null;
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));

// The page asks the bridge whether it runs on Android and opens the
// system's settings through it; nothing else of the bridge is reached
// with the harness backend.
let android = false;
let vpnOpens = true;
const opened: string[] = [];
const copied: string[] = [];
let copyFails = false;
vi.mock('../lib/clipboard', async (orig) => ({
    ...(await orig<typeof import('../lib/clipboard')>()),
    writeClipboardText: async (s: string) => {
        if (copyFails) throw new Error('refused');
        copied.push(s);
    },
}));
vi.mock('../lib/bridge', async (orig) => ({
    ...(await orig<typeof import('../lib/bridge')>()),
    isAndroid: () => android,
    openVpnSettings: async () => {
        opened.push('vpn');
        return vpnOpens;
    },
    openBatterySettings: async () => {
        opened.push('battery');
        return true;
    },
}));

const en = (await import('../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const legacyEn = (await import('../i18n/en.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...en };
const t = (k: string) => EN[k] ?? k;
const { default: ConnectionPage } = await import('./ConnectionPage');
const { HarnessContract } = await import('../backends/harness');
const { setPinnedRoute } = await import('../lib/autoConnect');
const { resetAlwaysOnNudgeMemoryForTest } = await import('../lib/alwaysOnNudge');
const { resetStoreNoticeMemoryForTest } = await import('../lib/storeNotice');

let rig: Rig;
const store = new Map<string, string>();
beforeAll(() => {
    rig = createRig();
    const ls = {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, String(v)),
        removeItem: (k: string) => void store.delete(k),
        clear: () => store.clear(),
    };
    for (const g of [globalThis, rig.win] as unknown as Record<string, unknown>[]) {
        g.localStorage = ls;
        g.sessionStorage = ls;
    }
});
beforeEach(() => {
    store.clear();
    setPinnedRoute(null);
    resetAlwaysOnNudgeMemoryForTest();
    resetStoreNoticeMemoryForTest();
    android = false;
    vpnOpens = true;
    opened.length = 0;
});
afterEach(async () => {
    await rig.unmountAll();
});

function route(id: string, over: Partial<RouteDisplayRow> = {}): RouteDisplayRow {
    return {
        routeId: id,
        publisherId: 'b7e1',
        publisherName: 'Test',
        routeNickname: id,
        trustClass: 'trusted',
        family: 'vless-reality',
        familyMaturity: 'stable',
        inCooldown: false,
        ...over,
    };
}

const IDLE: AutoStatus = { state: 'idle', mode: false, trying: '', index: 0, total: 0, tried: [], verdict: '', routeId: '' };
const ROUTES = [route('r1'), route('r2', { family: 'hysteria2' })];

const scenario = {
    id: 't',
    title: 't',
    screen: 'home',
    connection: { state: 'disconnected', mode: 'normal', auto: IDLE },
    availableRoutes: ROUTES,
} as unknown as Scenario;

type Fn = ReturnType<typeof vi.fn>;

/** A harness whose connect behaves like Android's (resolves at once; the
 *  engine's answer comes in the polled summary) and whose summary says
 *  what the test sets. */
function home(opts: { connect?: () => Promise<void> } = {}) {
    const h = new HarnessContract({ stepMs: 1, scenario });
    let summary: ConnectionSummary = { ...(scenario.connection as ConnectionSummary) };
    const c = h as unknown as Record<string, unknown>;
    c.connectAuto = vi.fn(async () => null);
    c.connect = vi.fn(opts.connect ?? (async () => {}));
    c.connectionSummary = async () => summary;
    c.routesStrict = async () => ROUTES;
    c.disconnect = vi.fn(async () => {
        summary = { ...summary, state: 'disconnected', auto: IDLE };
    });
    fake = h;
    return {
        calls: c as unknown as { connectAuto: Fn; connect: Fn; disconnect: Fn },
        set(over: Partial<ConnectionSummary>) {
            summary = { ...summary, ...over };
        },
    };
}

async function mount(): Promise<FakeNode> {
    await rig.mount(<ConnectionPage t={t} onNavigate={() => {}} />);
    return rig.win.document.body;
}

/** Wait past the page's 2 s poll. */
async function nextPoll() {
    await new Promise((r) => setTimeout(r, 2100));
    await rig.settle();
}

const btn = (body: FakeNode, id: string) => byAttr(body, 'data-button', id);

describe('Home, mounted', () => {
    it('the tap starts an automatic connect', async () => {
        const e = home();
        const body = await mount();
        expect(body.textContent).toContain(t('conn.headline_disconnected'));
        await rig.click(btn(body, 'bird'));
        expect(e.calls.connectAuto).toHaveBeenCalledTimes(1);
        expect(e.calls.connect).not.toHaveBeenCalled();
    });

    it('"Trying way 1 of 2" with Cancel; Cancel stops it', async () => {
        const e = home();
        e.set({ state: 'connecting', auto: { ...IDLE, state: 'trying', mode: true, trying: 'r1', index: 1, total: 2 } });
        const body = await mount();
        expect(body.textContent).toContain('1 of 2');
        await rig.click(btn(body, 'cancel-connect'));
        expect(e.calls.disconnect).toHaveBeenCalled();
    });

    it('a pass that found nothing says why, and Try again connects again', async () => {
        const e = home();
        e.set({ state: 'disconnected', auto: { ...IDLE, state: 'failed', mode: true, verdict: 'all_failed', tried: [] } });
        const body = await mount();
        expect(byAttr(body, 'data-testid', 'home-headline')?.textContent).toBe(t('conn.headline_error'));
        expect(body.textContent).toContain(t('auto.verdict.all_failed.do'));
        await rig.click(btn(body, 'try-again'));
        expect(e.calls.connectAuto).toHaveBeenCalledTimes(1);
    });
});

// Field finding 2026-12-15: another app (Psiphon) as Android's
// Always-on VPN closed the permission screen unseen, and Home said only
// "Daal could not connect." The plugin's code now gets one line that
// says why, the way out beside it, the code under Details; no card
// pointing to other VPN apps, and an older engine failure is not shown
// as this tap's answer.
describe("Android's VPN permission step", () => {
    it('another VPN app set to always on: its line, VPN settings, Try again', async () => {
        android = true;
        const e = home();
        e.set({ state: 'disconnected', auto: { ...IDLE, state: 'failed', mode: true, verdict: 'all_failed', tried: [] } });
        e.calls.connectAuto.mockImplementation(async () => {
            throw 'daal-platform mobile plugin: consent_blocked_other_vpn';
        });
        const body = await mount();
        await rig.click(btn(body, 'bird'));
        const notice = byAttr(body, 'data-testid', 'vpn-consent');
        expect(notice?.textContent).toContain(t('vpn.consent.other_vpn'));
        expect(byAttr(body, 'data-testid', 'home-headline')?.textContent).toBe(t('conn.headline_error'));
        expect(body.textContent).not.toContain(t('auto.verdict.all_failed.do'));
        expect(body.textContent).not.toContain('consent_blocked_other_vpn');
        await rig.click(btn(body, 'vpn-settings'));
        expect(opened).toEqual(['vpn']);
        await rig.click(byAttr(notice!, 'data-button', 'notice-details'));
        expect(body.textContent).toContain('consent_blocked_other_vpn');
        // Try again asks again; the line goes meanwhile.
        e.calls.connectAuto.mockImplementation(async () => null);
        await rig.click(btn(body, 'try-again'));
        expect(e.calls.connectAuto).toHaveBeenCalledTimes(2);
        expect(byAttr(body, 'data-testid', 'vpn-consent')).toBeFalsy();
    });

    it('not allowed: its line, no settings button; a picked way gets no sheet of other ways', async () => {
        android = true;
        setPinnedRoute('r2');
        home({
            connect: async () => {
                throw 'daal-platform mobile plugin: consent_denied';
            },
        });
        const body = await mount();
        await rig.click(btn(body, 'bird'));
        expect(byAttr(body, 'data-testid', 'vpn-consent')?.textContent).toContain(t('vpn.consent.denied'));
        expect(btn(body, 'vpn-settings')).toBeFalsy();
        expect(btn(body, 'retry-way')).toBeFalsy();
    });
});

describe('one notice at most', () => {
    it('the store-reset notice is said, and once read stays away for that reset', async () => {
        const e = home();
        e.set({ storeRecovered: true, storeRecoveredId: 'reset-1' });
        const body = await mount();
        expect(body.textContent).toContain(t('store.reset.title'));
        await rig.click(btn(body, 'store-reset-ok'));
        expect(body.textContent).not.toContain(t('store.reset.title'));
        await rig.unmountAll();
        // A later launch, the same reset still pending.
        resetStoreNoticeMemoryForTest();
        const again = await mount();
        expect(again.textContent).not.toContain(t('store.reset.title'));
    });

    it('the Always-on nudge: Android, connected, not Always-on; under the higher notice; asked once', async () => {
        android = true;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: false, storeRecovered: true, storeRecoveredId: 'reset-2' });
        const body = await mount();
        // The store-reset notice wins; the nudge waits.
        expect(body.textContent).toContain(t('store.reset.title'));
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        await rig.click(btn(body, 'store-reset-ok'));
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeTruthy();
        expect(body.textContent).toContain(t('home.always_on.line'));
        await rig.click(btn(body, 'always-on-turn-on'));
        expect(opened).toEqual(['vpn']);
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        // The battery step comes next, on its own line.
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeTruthy();
        await nextPoll();
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
    }, 10_000);

    it('"Turn on" that opened no settings screen keeps the nudge', async () => {
        android = true;
        vpnOpens = false;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: false });
        const body = await mount();
        await rig.click(btn(body, 'always-on-turn-on'));
        expect(opened).toEqual(['vpn']);
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeTruthy();
        expect(store.get('daal.d2.always_on_nudge.done')).toBeUndefined();
    });

    it('no nudge when Daal is the Always-on VPN, off Android, or not connected', async () => {
        const e = home();
        android = true;
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: true });
        let body = await mount();
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        // Always-on already: the battery line is still offered (the
        // watchdog restarts Daal where the system does not).
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeTruthy();
        await rig.unmountAll();
        e.set({ alwaysOn: undefined, state: 'disconnected' });
        body = await mount();
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        await rig.unmountAll();
        android = false;
        e.set({ state: 'connected', alwaysOn: false });
        body = await mount();
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeFalsy();
    });

    it('"Not now" ends the nudge; the battery line follows, opens its screen and is asked once', async () => {
        android = true;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: false });
        const body = await mount();
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeFalsy();
        await rig.click(btn(body, 'always-on-dismiss'));
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
        expect(store.get('daal.d2.always_on_nudge.done')).toBe('1');
        expect(opened).toEqual([]);
        expect(body.textContent).toContain(t('home.always_on.battery'));
        await rig.click(btn(body, 'battery-allow'));
        expect(opened).toEqual(['battery']);
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeFalsy();
        expect(store.get('daal.d2.battery_nudge.done')).toBe('1');
    });

    it('no battery line when Android says Daal is already left out of battery optimisation', async () => {
        android = true;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: true, batteryExempt: true });
        const body = await mount();
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeFalsy();
        expect(byAttr(body, 'data-testid', 'always-on-nudge')).toBeFalsy();
    });

    it('"Not now" on the battery line ends it for good', async () => {
        android = true;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], alwaysOn: true });
        const body = await mount();
        await rig.click(btn(body, 'battery-dismiss'));
        expect(byAttr(body, 'data-testid', 'battery-nudge')).toBeFalsy();
        expect(store.get('daal.d2.battery_nudge.done')).toBe('1');
        expect(opened).toEqual([]);
    });
});

describe('a way picked by hand that did not work (F9)', () => {
    it('the recovery sheet offers that way again, and it connects that way', async () => {
        setPinnedRoute('r2');
        const e = home({
            connect: async () => {
                throw new Error('did not connect');
            },
        });
        const body = await mount();
        await rig.click(btn(body, 'bird'));
        expect(e.calls.connect).toHaveBeenCalledWith('r2');
        const retry = btn(body, 'retry-way');
        expect(retry?.textContent).toContain(t('conn.recovery.retry_way'));
        await rig.click(retry);
        expect(e.calls.connect).toHaveBeenCalledTimes(2);
        expect(e.calls.connect.mock.calls[1]).toEqual(['r2']);
    });

    it('the sheet offers "Try this way again" only when a way is picked', async () => {
        const { default: RecoverySheet } = await import('../components/RecoverySheet');
        const noop = () => {};
        const props = { t, onClose: noop, onAuto: noop, onFiles: noop, onAdd: noop, onLifeline: noop, onExportDiag: noop };
        await rig.mount(<RecoverySheet {...props} />);
        expect(all(rig.win.document.body, (n) => n.getAttribute?.('data-button') === 'retry-way')).toHaveLength(0);
        await rig.unmountAll();
        let retried = 0;
        await rig.mount(<RecoverySheet {...props} onRetryWay={() => retried++} />);
        await rig.click(btn(rig.win.document.body, 'retry-way'));
        expect(retried).toBe(1);
    });
});

describe('desktop proxy mode', () => {
    const PROXY = { capable: true, listen: '127.0.0.1:23456', backend: 'none' as const };

    it('connected, and the system proxy could not be set: the notice with the address and Copy', async () => {
        copied.length = 0;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], proxy: { ...PROXY, system: 'not_set', code: 'no_backend' } });
        const body = await mount();
        const n = byAttr(body, 'data-testid', 'proxy-not-set');
        expect(n).toBeTruthy();
        expect(n?.textContent).toContain('Set the proxy by hand: 127.0.0.1:23456');
        await rig.click(btn(body, 'proxy-copy'));
        expect(copied).toEqual(['127.0.0.1:23456']);
        // The main line is unchanged.
        expect(byAttr(body, 'data-testid', 'home-headline')?.textContent).toBe(t('conn.headline_connected'));
    });

    it('a Copy the webview refuses says so', async () => {
        copied.length = 0;
        copyFails = true;
        try {
            const e = home();
            e.set({ state: 'connected', activeRoute: ROUTES[0], proxy: { ...PROXY, system: 'not_set', code: 'no_backend' } });
            const body = await mount();
            await rig.click(btn(body, 'proxy-copy'));
            await rig.settle();
            const toast = byAttr(body, 'data-toast', 'bad');
            expect(toast?.textContent).toContain(t('pub.links.copy_failed'));
            expect(copied).toEqual([]);
        } finally {
            copyFails = false;
        }
    });

    it('set: no notice; the address and the line are in Details', async () => {
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], proxy: { ...PROXY, backend: 'gnome', system: 'set' } } as Partial<ConnectionSummary>);
        const body = await mount();
        expect(byAttr(body, 'data-testid', 'proxy-not-set')).toBeFalsy();
        await rig.click(btn(body, 'home-details'));
        expect(byAttr(body, 'data-testid', 'proxy-address')?.textContent).toBe('127.0.0.1:23456');
        expect(byAttr(body, 'data-testid', 'proxy-details')?.textContent).toContain(t('conn.proxy.on'));
    });

    it('every way failed: browsers are blocked, with Try again and Disconnect', async () => {
        const e = home();
        e.set({ state: 'disconnected', holding: true, proxy: { ...PROXY, backend: 'gnome', system: 'held' } });
        const body = await mount();
        expect(body.textContent).toContain('Browsers have no internet until Daal reconnects or you stop.');
        expect(body.textContent).not.toContain(t('auto.holding.body'));
        expect(btn(body, 'try-now')).toBeTruthy();
        expect(btn(body, 'disconnect')).toBeTruthy();
    });

    it('not connected, or on Android: nothing about the proxy', async () => {
        const e = home();
        e.set({ state: 'disconnected', proxy: { ...PROXY, system: 'not_set', code: 'no_backend' } });
        let body = await mount();
        expect(byAttr(body, 'data-testid', 'proxy-not-set')).toBeFalsy();
        await rig.unmountAll();
        android = true;
        e.set({ state: 'connected', activeRoute: ROUTES[0] });
        body = await mount();
        expect(byAttr(body, 'data-testid', 'proxy-not-set')).toBeFalsy();
        expect(byAttr(body, 'data-testid', 'proxy-details')).toBeFalsy();
    });
});

// Layout B (2026-12-16): on a computer the page is one centred column;
// the ⋯ sits in the card's title row, or at the column's top end when
// there is no card; the time connected follows the line under the
// headline; the test-mode marker is the sidebar's, not the page's. A
// phone keeps its top line.
describe('Home on a computer (layout B)', () => {
    const win = () => rig.win as unknown as { innerWidth: number };
    afterEach(() => {
        win().innerWidth = 400;
    });
    const inside = (outer: FakeNode | null | undefined, inner: FakeNode | null | undefined) =>
        !!outer && !!inner && all(outer, (n) => n === inner).length === 1;

    it('connected: bird, headline, line with the time, then the card with the ⋯ in its title row', async () => {
        win().innerWidth = 1280;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], connectedSinceUnixMs: Date.now() - 3_723_000 });
        (fake as Record<string, unknown>).fieldTestStatus = async () => ({
            compiled: true,
            on: true,
            until: '2027-02-10',
            queued: 0,
            sent: 0,
            lastSent: '',
            lastTry: '',
        });
        const body = await mount();
        await rig.settle(2);
        const col = all(body, (n) => /\bd2-col\b/.test(n.getAttribute?.('class') ?? ''))[0];
        const panel = byAttr(body, 'data-testid', 'home-panel');
        expect(inside(col, btn(body, 'bird'))).toBe(true);
        expect(inside(col, panel)).toBe(true);
        expect(byAttr(panel!, 'data-card-head')).toBeTruthy();
        expect(inside(byAttr(panel!, 'data-card-head'), btn(body, 'home-more'))).toBe(true);
        expect(all(body, (n) => n.getAttribute?.('data-button') === 'home-more')).toHaveLength(1);
        expect(byAttr(body, 'data-testid', 'home-elapsed')?.textContent).toContain('01:02:0');
        expect(inside(byAttr(body, 'data-testid', 'home-line'), byAttr(body, 'data-testid', 'home-elapsed'))).toBe(true);
        // The marker lives in the sidebar on a computer.
        expect(byAttr(body, 'data-fieldtest-marker')).toBeNull();
        // The bird: a click does not focus it.
        const ev = { defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
        const props = Object.entries(btn(body, 'bird') as unknown as Record<string, unknown>).find(([k]) => k.startsWith('__reactProps'));
        (props?.[1] as { onMouseDown?: (e: typeof ev) => void } | undefined)?.onMouseDown?.(ev);
        expect(ev.defaultPrevented).toBe(true);
    });

    it('no ways at all: no card, and the ⋯ at the column\'s top end', async () => {
        win().innerWidth = 1280;
        home();
        (fake as Record<string, unknown>).routesStrict = async () => [];
        const body = await mount();
        await rig.settle(2);
        expect(byAttr(body, 'data-testid', 'home-panel')).toBeNull();
        const top = byAttr(body, 'data-home-more-top');
        expect(inside(top, btn(body, 'home-more'))).toBe(true);
        expect(top!.style.position).toBe('absolute');
    });

    it('the time is in the same run of text as the line, and the card head stays out of the scrolling part', async () => {
        win().innerWidth = 1280;
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], connectedSinceUnixMs: Date.now() - 3_723_000 });
        const body = await mount();
        await rig.settle(2);
        const line = byAttr(body, 'data-testid', 'home-line')!;
        const elapsed = byAttr(body, 'data-testid', 'home-elapsed')!;
        // One text span holds the line, the separator and the time: no
        // flex gap between them.
        const run = elapsed.parentNode as unknown as FakeNode;
        expect(run.parentNode).toBe(line);
        expect(run.textContent).toMatch(/ · 01:02:0\d$/);
        const panel = byAttr(body, 'data-testid', 'home-panel')!;
        const scroller = all(panel, (n) => /\bd2-scroll-fade\b/.test(n.getAttribute?.('class') ?? ''))[0];
        expect(scroller).toBeTruthy();
        expect(inside(scroller, byAttr(panel, 'data-card-head'))).toBe(false);
        expect(inside(scroller, byAttr(panel, 'data-testid', 'fact-way'))).toBe(true);
    });

    it('Persian: the time in Persian digits, after the Persian comma', async () => {
        win().innerWidth = 1280;
        store.set('daal.locale_pref', 'fa');
        const doc = rig.win.document.documentElement as unknown as { setAttribute: (k: string, v: string) => void };
        doc.setAttribute('lang', 'fa');
        doc.setAttribute('dir', 'rtl');
        try {
            const e = home();
            e.set({ state: 'connected', activeRoute: ROUTES[0], connectedSinceUnixMs: Date.now() - 3_723_000 });
            const body = await mount();
            await rig.settle(2);
            const elapsed = byAttr(body, 'data-testid', 'home-elapsed')!;
            expect(elapsed.textContent).toContain('۰۱:۰۲:۰');
            expect((elapsed.parentNode as unknown as FakeNode).textContent).toContain('، ۰۱:۰۲:۰');
        } finally {
            doc.setAttribute('lang', 'en');
            doc.setAttribute('dir', 'ltr');
        }
    });

    it('ways here, not connected: the ⋯ in the ways card\'s title row', async () => {
        win().innerWidth = 1280;
        home();
        const body = await mount();
        await rig.settle(2);
        const panel = byAttr(body, 'data-testid', 'home-panel')!;
        expect(panel.getAttribute('data-panel')).toBe('ways');
        expect(inside(byAttr(panel, 'data-card-head'), btn(body, 'home-more'))).toBe(true);
        expect(all(body, (n) => n.getAttribute?.('data-button') === 'home-more')).toHaveLength(1);
    });

    it('a pass that failed: the ⋯ in the tried card\'s title row', async () => {
        win().innerWidth = 1280;
        const e = home();
        e.set({
            state: 'disconnected',
            auto: {
                ...IDLE,
                state: 'failed',
                mode: true,
                verdict: 'all_failed',
                tried: [{ routeId: 'r2', family: 'hysteria2', result: 'not_carrying', category: 'udp_no_reply' }],
            } as AutoStatus,
        });
        const body = await mount();
        await rig.settle(2);
        const panel = byAttr(body, 'data-testid', 'home-panel')!;
        expect(panel.textContent).toContain(t('conn.panel.tried'));
        expect(inside(byAttr(panel, 'data-card-head'), btn(body, 'home-more'))).toBe(true);
        expect(all(body, (n) => n.getAttribute?.('data-button') === 'home-more')).toHaveLength(1);
    });

    it('no card: the ⋯ comes before the bird in the tab order', async () => {
        win().innerWidth = 1280;
        home();
        (fake as Record<string, unknown>).routesStrict = async () => [];
        const body = await mount();
        await rig.settle(2);
        const order = all(body, (n) => ['home-more', 'bird'].includes(n.getAttribute?.('data-button') ?? '')).map((n) =>
            n.getAttribute('data-button'),
        );
        expect(order).toEqual(['home-more', 'bird']);
    });

    it('a phone is as it was: the ⋯ on the top line, no column, no card, no time', async () => {
        const e = home();
        e.set({ state: 'connected', activeRoute: ROUTES[0], connectedSinceUnixMs: Date.now() - 3_723_000 });
        const body = await mount();
        await rig.settle(2);
        expect(all(body, (n) => /\bd2-col\b/.test(n.getAttribute?.('class') ?? ''))).toHaveLength(0);
        expect(byAttr(body, 'data-testid', 'home-panel')).toBeNull();
        expect(byAttr(body, 'data-card-head')).toBeNull();
        expect(byAttr(body, 'data-home-more-top')).toBeNull();
        expect(byAttr(body, 'data-testid', 'home-elapsed')).toBeNull();
        expect(btn(body, 'home-more')).toBeTruthy();
    });
});
