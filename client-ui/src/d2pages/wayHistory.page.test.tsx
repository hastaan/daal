// A way's history on the Files tab after a connect carried (wave 11
// walk, RT-W10): "Use only this way" carried the WebSocket TLS way on
// its standby, and its row still read "Tries 0 of 1 worked" with no
// score, because on Android the call returns when the VPN service
// starts and the list was read then, before the engine's answer. The
// page now reads the list again when the poll sees a new way up
// (lib/carryReload.ts).
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, byAttr, type FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import type { AutoStatus, ConnectionSummary, RouteDisplayRow } from '../contract/D2Contract';
import type { Scenario } from '../harness/scenarios';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

let fake: unknown = null;
vi.mock('../contract/ContractProvider', () => ({ useContract: () => fake }));

const en = (await import('../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const legacyEn = (await import('../i18n/en.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...en };
const t = (k: string) => EN[k] ?? k;
const { default: NetworkPage } = await import('./NetworkPage');
const { HarnessContract } = await import('../backends/harness');
const { setPinnedRoute } = await import('../lib/autoConnect');

let rig: Rig;
beforeAll(() => {
    rig = createRig();
    const store = new Map<string, string>();
    const ls = {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, String(v)),
        removeItem: (k: string) => void store.delete(k),
        clear: () => store.clear(),
    };
    (globalThis as unknown as { localStorage: unknown }).localStorage = ls;
    (rig.win as unknown as { localStorage: unknown }).localStorage = ls;
});
afterEach(async () => {
    setPinnedRoute(null);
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
const DOWN = { state: 'disconnected', mode: 'normal', auto: IDLE } as unknown as ConnectionSummary;

/** A harness shaped like Android: connect returns at once, and the
 *  list and the summary say what the test sets. */
function androidLike(rows: RouteDisplayRow[]) {
    const scenario = { id: 't', title: 't', screen: 'network', connection: DOWN, availableRoutes: rows } as unknown as Scenario;
    const h = new HarnessContract({ stepMs: 1, scenario });
    const state = { rows, summary: DOWN, reads: 0 };
    const c = h as unknown as Record<string, unknown>;
    c.availableRoutes = async () => {
        state.reads++;
        return state.rows;
    };
    c.connect = vi.fn(async () => {});
    c.connectionSummary = async () => state.summary;
    fake = h;
    return state;
}

async function openFile(name: string): Promise<FakeNode> {
    const m = await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
    const row = all(m.container, (n) => n.getAttribute?.('data-button') === 'file-row').find((n) => (n.textContent ?? '').includes(name));
    await rig.click(row);
    return rig.win.document.body;
}

const wayOf = (body: FakeNode, id: string) => byAttr(body, 'data-way', id);
const meterOf = (way: FakeNode | null) =>
    way ? all(way, (n) => n.getAttribute?.('role') === 'img' && (n.getAttribute('aria-label') ?? '').startsWith(t('files.way.facts.score'))) : [];
const tries = (a: number, n: number) => t('files.way.facts.tries_value').replace('{a}', String(a)).replace('{n}', String(n));

async function nextPoll() {
    await new Promise((r) => setTimeout(r, 2100));
    await rig.settle();
}

describe("a way's history after it carried", () => {
    it('reads the try that carried, without leaving the sheet', async () => {
        const ws = { family: 'websocket-tls' };
        const e = androidLike([
            route('r1'),
            route('r2', { ...ws, measured: { grade: 'failing', samples: 0, carried: 0, failed: 1 } }),
        ]);
        const body = await openFile('Test');
        await rig.click(byAttr(wayOf(body, 'r2')!, 'data-button', 'way-row'));
        expect(wayOf(body, 'r2')?.textContent).toContain(tries(0, 1));
        expect(meterOf(wayOf(body, 'r2'))).toHaveLength(0);

        await rig.click(byAttr(body, 'data-button', 'way-use-only'));
        // The call returned (the VPN service started); the engine's
        // answer and its memory of the try come after.
        e.rows = [
            route('r1'),
            route('r2', { ...ws, healthPct: 100, measured: { grade: 'good', setupMs: 300, samples: 1, carried: 1, failed: 1 } }),
        ];
        e.summary = { ...DOWN, state: 'connected', activeRoute: e.rows[1], routeRunning: true, routeCheck: 'ok' } as ConnectionSummary;
        await nextPoll();
        await nextPoll();
        expect(wayOf(body, 'r2')?.textContent).toContain(tries(1, 2));
        expect(meterOf(wayOf(body, 'r2'))).toHaveLength(1);

        // Steady on the same way: the list is not read on every poll.
        const reads = e.reads;
        await nextPoll();
        expect(e.reads).toBe(reads);
    }, 15_000);

    it('a way never tried here has no Tries line and no score', async () => {
        androidLike([route('r1'), route('r2', { measured: { grade: 'unknown', samples: 0, carried: 0, failed: 0 } })]);
        const body = await openFile('Test');
        await rig.click(byAttr(wayOf(body, 'r2')!, 'data-button', 'way-row'));
        expect(wayOf(body, 'r2')?.textContent).not.toContain(t('files.way.facts.tries'));
        expect(meterOf(wayOf(body, 'r2'))).toHaveLength(0);
    });
});
