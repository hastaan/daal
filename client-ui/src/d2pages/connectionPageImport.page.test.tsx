// Home (ConnectionPage) mounted: a file imported from its add sheet
// after a failed connect turns "Try again" back on (seen on a phone,
// 2026-12-14: the helper sent a new file for revoked credentials, and
// the button stayed off while the old routes "rested"). The add sheet
// itself is a stub here: what is tested is the page's wiring — the
// import marks the failure on show, a connect clears the mark.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { byAttr, type FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import type { AutoStatus, ConnectionSummary, RouteDisplayRow } from '../contract/D2Contract';
import type { Scenario } from '../harness/scenarios';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

let fake: unknown = null;
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));
vi.mock('../lib/bridge', async (orig) => ({
    ...(await orig<typeof import('../lib/bridge')>()),
    isAndroid: () => false,
}));
// The add sheet: one button that reports a committed import.
vi.mock('../components/AddSheet', () => ({
    default: ({ onImported, onClose }: { onImported?: () => void; onClose: () => void }) => (
        <div>
            <button data-button="stub-imported" onClick={() => onImported?.()}>
                imported
            </button>
            <button data-button="stub-close" onClick={onClose}>
                close
            </button>
        </div>
    ),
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
});
afterEach(async () => {
    await rig.unmountAll();
});

const IDLE: AutoStatus = { state: 'idle', mode: false, trying: '', index: 0, total: 0, tried: [], verdict: '', routeId: '' };

function resting(id: string): RouteDisplayRow {
    return {
        routeId: id,
        publisherId: 'b7e1',
        publisherName: 'Test',
        routeNickname: id,
        trustClass: 'trusted',
        family: 'vless-reality',
        familyMaturity: 'stable',
        inCooldown: true,
        cooldownUntilUnixMs: Date.now() + 4 * 60_000,
    };
}
const ROUTES = [resting('r1'), resting('r2')];

// A pass that tried both ways; the engine rests them.
const FAILED: Partial<ConnectionSummary> = {
    state: 'disconnected',
    auto: {
        ...IDLE,
        state: 'failed',
        mode: true,
        verdict: 'all_failed',
        tried: [
            { routeId: 'r1', family: 'vless-reality', result: 'not_carrying', category: 'tcp_reset' },
            { routeId: 'r2', family: 'vless-reality', result: 'not_carrying', category: 'tcp_reset' },
        ],
    } as AutoStatus,
};
// The next pass, which tried nothing: every way rests.
const COOLING: Partial<ConnectionSummary> = {
    state: 'disconnected',
    auto: { ...IDLE, state: 'failed', mode: true, verdict: 'all_cooling_down', tried: [] },
};

const scenario = {
    id: 't',
    title: 't',
    screen: 'home',
    connection: { state: 'disconnected', mode: 'normal', auto: IDLE },
    availableRoutes: ROUTES,
} as unknown as Scenario;

type Fn = ReturnType<typeof vi.fn>;

function home() {
    const h = new HarnessContract({ stepMs: 1, scenario });
    let summary: ConnectionSummary = { ...(scenario.connection as ConnectionSummary), ...FAILED };
    const c = h as unknown as Record<string, unknown>;
    c.connectAuto = vi.fn(async () => null);
    c.connect = vi.fn(async () => {});
    c.connectionSummary = async () => summary;
    c.routesStrict = async () => ROUTES;
    c.disconnect = vi.fn(async () => {
        summary = { ...summary, state: 'disconnected', auto: IDLE };
    });
    fake = h;
    return {
        calls: c as unknown as { connectAuto: Fn },
        set(over: Partial<ConnectionSummary>) {
            summary = { ...summary, ...over };
        },
    };
}

const btn = (body: FakeNode, id: string) => byAttr(body, 'data-button', id);
const off = (n: FakeNode | null | undefined) => n?.getAttribute('disabled') != null;

/** The add sheet, from the page's More menu. */
async function openAdd(body: FakeNode) {
    await rig.click(btn(body, 'home-more'));
    await rig.click(btn(body, 'add-another'));
}

async function pastSafetyNet() {
    await new Promise((r) => setTimeout(r, 6300));
    await rig.settle();
}

describe('Home, a file imported after a failed connect', () => {
    it('Try again is off while every way rests, and back on once a file is imported', async () => {
        const e = home();
        await rig.mount(<ConnectionPage t={t} onNavigate={() => {}} />);
        const body = rig.win.document.body;
        expect(btn(body, 'try-again')).toBeTruthy();
        expect(off(btn(body, 'try-again'))).toBe(true);

        await openAdd(body);
        await rig.click(btn(body, 'stub-imported'));
        await rig.click(btn(body, 'stub-close'));
        expect(off(btn(body, 'try-again'))).toBe(false);
        await rig.click(btn(body, 'try-again'));
        expect(e.calls.connectAuto).toHaveBeenCalledTimes(1);
    });

    it('the mark ends with the next connect: the same rest answered again holds Try again off', async () => {
        const e = home();
        await rig.mount(<ConnectionPage t={t} onNavigate={() => {}} />);
        const body = rig.win.document.body;
        await openAdd(body);
        await rig.click(btn(body, 'stub-imported'));
        await rig.click(btn(body, 'stub-close'));
        // The engine answers the next pass "all resting", for the routes
        // as they now are.
        e.set(COOLING);
        await rig.click(btn(body, 'try-again'));
        expect(e.calls.connectAuto).toHaveBeenCalledTimes(1);
        // A failed pass leaves the summary "disconnected": the page's
        // own "connecting" comes down at its 6 s safety net.
        await pastSafetyNet();
        expect(btn(body, 'try-again')).toBeTruthy();
        expect(off(btn(body, 'try-again'))).toBe(true);
    }, 15_000);
});
