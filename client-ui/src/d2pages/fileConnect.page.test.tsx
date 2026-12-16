// "Connect with this file" on the Files tab, the whole page against a
// fake engine (round 3a review):
//
//   * Android shape: the call resolves at once (the VPN service started)
//     and the engine's answer comes in the polled `auto` block. The sheet
//     says "Connecting…" with Cancel meanwhile, and a pass that found
//     nothing says why; it never ends in silence.
//   * the person's pin (a way chosen by hand) is let go only once the
//     file has connected: a failed or refused connect leaves it.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr, FakeEvent, type FakeNode } from '../test/miniDom';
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
const React = await import('react');
const { default: NetworkPage } = await import('./NetworkPage');
const { HarnessContract } = await import('../backends/harness');
const { getPinnedRoute, setPinnedRoute } = await import('../lib/autoConnect');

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
beforeEach(() => {
    setPinnedRoute(null);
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

const scenario = {
    id: 't',
    title: 't',
    screen: 'network',
    connection: { state: 'disconnected', mode: 'normal', auto: IDLE },
    availableRoutes: [route('r1'), route('r2', { family: 'hysteria2' }), route('o1', { publisherId: 'q', publisherName: 'Other' })],
} as unknown as Scenario;

/** A harness whose connect behaves like Android's, and whose summary
 *  says what the test sets. */
function androidLike(connect: () => Promise<null>) {
    const h = new HarnessContract({ stepMs: 1, scenario });
    let summary: ConnectionSummary = { ...(scenario.connection as ConnectionSummary) };
    const c = h as unknown as Record<string, unknown>;
    c.connectAutoWithin = vi.fn(connect);
    c.connectionSummary = async () => summary;
    c.disconnect = vi.fn(async () => {
        summary = { ...summary, auto: IDLE };
    });
    fake = h;
    return {
        h,
        set(auto: Partial<AutoStatus>) {
            summary = { ...summary, auto: { ...IDLE, ...auto } };
        },
        setSummary(over: Partial<ConnectionSummary>) {
            summary = { ...summary, ...over };
        },
    };
}

async function openFile(name: string): Promise<FakeNode> {
    const m = await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
    const row = all(m.container, (n) => n.getAttribute?.('data-button') === 'file-row').find((n) => (n.textContent ?? '').includes(name));
    await rig.click(row);
    return rig.win.document.body;
}

const button = (body: FakeNode) => byAttr(body, 'data-button', 'file-connect');

/** Wait past the page's 2 s poll. */
async function nextPoll() {
    await new Promise((r) => setTimeout(r, 2100));
    await rig.settle();
}

describe('Connect with this file, Android shape', () => {
    it('says Connecting with Cancel while the engine tries, then why nothing connected', async () => {
        const e = androidLike(async () => null);
        const body = await openFile('Test');
        e.set({ state: 'trying', mode: true, trying: 'r1', index: 1, total: 2 });
        await rig.click(button(body));
        expect((e.h as unknown as { connectAutoWithin: ReturnType<typeof vi.fn> }).connectAutoWithin).toHaveBeenCalledWith(['r1', 'r2']);
        // The call is over; the engine is not.
        expect(button(body)?.textContent).toBe(t('conn.cancel_action'));
        expect(body.textContent).toContain(t('conn.headline_connecting'));

        e.set({ state: 'failed', mode: true, verdict: 'all_failed' });
        await nextPoll();
        expect(body.textContent).toContain(t('auto.verdict.all_failed'));
        expect(button(body)?.textContent).toBe(t('network.connect_file'));
    }, 10_000);

    // ui-tests-C-UI-1: the sheet shows the file connect's end line; when
    // the engine then connects one of the file's ways (a pass that went on
    // past the page's wait), that line is no longer true and goes.
    it('the end line goes when one of the file\'s ways is then connected', async () => {
        const e = androidLike(async () => null);
        const body = await openFile('Test');
        e.set({ state: 'trying', mode: true, trying: 'r1', index: 1, total: 2 });
        await rig.click(button(body));
        e.set({ state: 'failed', mode: true, verdict: 'all_failed' });
        await nextPoll();
        expect(body.textContent).toContain(t('auto.verdict.all_failed'));

        e.setSummary({
            state: 'connected',
            activeRoute: route('r2', { family: 'hysteria2' }),
            auto: { ...IDLE, state: 'connected', mode: true, routeId: 'r2' },
        } as Partial<ConnectionSummary>);
        await nextPoll();
        expect(body.textContent).not.toContain(t('auto.verdict.all_failed'));
    }, 10_000);

    it('Cancel stops the connect, and says nothing more', async () => {
        const e = androidLike(async () => null);
        const body = await openFile('Test');
        e.set({ state: 'trying', mode: true, trying: 'r1', index: 1, total: 2 });
        await rig.click(button(body));
        await rig.click(button(body));
        expect((e.h as unknown as { disconnect: ReturnType<typeof vi.fn> }).disconnect).toHaveBeenCalled();
        expect(button(body)?.textContent).toBe(t('network.connect_file'));
        expect(body.textContent).not.toContain(t('auto.verdict.all_failed'));
    });
});

// Field finding 2026-12-15: another app (Psiphon) as Android's
// Always-on VPN closed the permission screen unseen; the sheet said only
// "Something went wrong.". The plugin now rejects with a code, and the
// sheet says why in one line, with Android's VPN settings beside it and
// the raw code under Details.
describe("Connect with this file, Android's VPN permission step", () => {
    it('another VPN app set to always on: its line and the VPN settings button', async () => {
        androidLike(async () => {
            throw 'daal-platform mobile plugin: consent_blocked_other_vpn';
        });
        const body = await openFile('Test');
        await rig.click(button(body));
        expect(body.textContent).toContain(t('vpn.consent.other_vpn'));
        expect(body.textContent).not.toContain(t('network.action_failed'));
        expect(byAttr(body, 'data-button', 'vpn-settings')?.textContent).toBe(t('vpn.consent.settings'));
        // The raw code only under Details.
        expect(body.textContent).not.toContain('consent_blocked_other_vpn');
        await rig.click(byAttr(body, 'data-button', 'notice-details'));
        expect(body.textContent).toContain('consent_blocked_other_vpn');
        expect(button(body)?.textContent).toBe(t('network.connect_file'));
    });

    it('not allowed: its line, no settings button', async () => {
        androidLike(async () => {
            throw 'daal-platform mobile plugin: consent_denied';
        });
        const body = await openFile('Test');
        await rig.click(button(body));
        expect(body.textContent).toContain(t('vpn.consent.denied'));
        expect(byAttr(body, 'data-button', 'vpn-settings')).toBeFalsy();
    });
});

describe("the person's pin", () => {
    it('stays when the file connect fails', async () => {
        setPinnedRoute('o1');
        androidLike(async () => {
            throw 'VPN permission refused';
        });
        const body = await openFile('Test');
        await rig.click(button(body));
        expect(getPinnedRoute()).toBe('o1');
        expect(body.textContent).toContain(t('network.action_failed'));
    });

    it('stays when the engine found nothing', async () => {
        setPinnedRoute('o1');
        const e = androidLike(async () => null);
        const body = await openFile('Test');
        e.set({ state: 'trying', mode: true, trying: 'r1', index: 1, total: 2 });
        await rig.click(button(body));
        e.set({ state: 'failed', mode: true, verdict: 'all_failed' });
        await nextPoll();
        expect(getPinnedRoute()).toBe('o1');
    }, 10_000);

    it('is let go once the file has connected', async () => {
        setPinnedRoute('o1');
        fake = new HarnessContract({ stepMs: 1, scenario });
        const body = await openFile('Test');
        await rig.click(button(body));
        await rig.settle(10);
        expect(getPinnedRoute()).toBeNull();
    });
});

describe('a pin on a way that now needs a new file', () => {
    const quarantined = {
        ...scenario,
        availableRoutes: [route('r1'), route('q1', { publisherId: 'q', publisherName: 'Other', needsNewFile: true })],
    } as unknown as Scenario;

    it('is let go when the page reads the list: Daal chooses again', async () => {
        setPinnedRoute('q1');
        fake = new HarnessContract({ stepMs: 1, scenario: quarantined });
        await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
        await rig.settle(6);
        expect(getPinnedRoute()).toBeNull();
    });

    it('a pin on a way that works stays', async () => {
        setPinnedRoute('r1');
        fake = new HarnessContract({ stepMs: 1, scenario: quarantined });
        await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
        await rig.settle(6);
        expect(getPinnedRoute()).toBe('r1');
    });
});

// Layout B (2026-12-16): on a computer a file's details open in place
// under its row, one at a time; a phone keeps its sheet.
describe('Files on a computer: details in place', () => {
    const win = () => rig.win as unknown as { innerWidth: number };
    afterEach(() => {
        win().innerWidth = 400;
    });
    const rows = (body: FakeNode) => all(body, (n) => n.getAttribute?.('data-button') === 'file-row');
    const rowOf = (body: FakeNode, name: string) => rows(body).find((n) => (n.textContent ?? '').includes(name))!;
    const dialogs = (body: FakeNode) => all(body, (n) => n.getAttribute?.('role') === 'dialog');
    const details = (body: FakeNode) => all(body, (n) => n.getAttribute?.('data-file-detail') !== null && n.getAttribute?.('data-file-detail') !== undefined);

    it('a click opens the file under its row (no sheet); another file closes it; a second click folds it', async () => {
        win().innerWidth = 1280;
        androidLike(async () => null);
        await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
        const body = rig.win.document.body;
        expect(rowOf(body, 'Test').getAttribute('aria-expanded')).toBe('false');
        await rig.click(rowOf(body, 'Test'));
        expect(dialogs(body)).toHaveLength(0);
        expect(details(body)).toHaveLength(1);
        expect(rowOf(body, 'Test').getAttribute('aria-expanded')).toBe('true');
        // Right under its row, in the same card.
        const row = rowOf(body, 'Test');
        const kids = row.parentNode!.childNodes as FakeNode[];
        const next = kids[kids.indexOf(row) + 1];
        expect(all(next, (n) => n.getAttribute?.('data-file-detail') !== null && n.getAttribute?.('data-file-detail') !== undefined)).toHaveLength(1);
        expect(byAttr(next, 'data-button', 'file-connect')).toBeTruthy();
        // Tied to its row for screen readers.
        const region = next.getAttribute('role') === 'region' ? next : null;
        expect(region).toBeTruthy();
        expect(row.getAttribute('aria-controls')).toBe(region!.getAttribute('id'));
        expect(region!.getAttribute('aria-labelledby')).toBe(row.getAttribute('id'));
        // One at a time.
        await rig.click(rowOf(body, 'Other'));
        expect(details(body)).toHaveLength(1);
        expect(rowOf(body, 'Test').getAttribute('aria-expanded')).toBe('false');
        expect(rowOf(body, 'Other').getAttribute('aria-expanded')).toBe('true');
        await rig.click(rowOf(body, 'Other'));
        expect(details(body)).toHaveLength(0);
    });

    it('Escape inside the details folds them, as it closed the sheet', async () => {
        win().innerWidth = 1280;
        androidLike(async () => null);
        await rig.mount(<NetworkPage t={t} onNavigate={() => {}} />);
        const body = rig.win.document.body;
        await rig.click(rowOf(body, 'Test'));
        expect(details(body)).toHaveLength(1);
        const inner = byAttr(details(body)[0], 'data-button', 'file-connect')!;
        await React.act(async () => {
            const e = new FakeEvent('keydown') as FakeEvent & { key: string };
            e.key = 'Escape';
            inner.dispatchEvent(e);
        });
        await rig.settle();
        expect(details(body)).toHaveLength(0);
        expect(rowOf(body, 'Test').getAttribute('aria-expanded')).toBe('false');
        expect(rowOf(body, 'Test').getAttribute('aria-controls')).toBeNull();
    });

    it('a phone still opens the sheet', async () => {
        androidLike(async () => null);
        const body = await openFile('Test');
        expect(dialogs(body).length).toBeGreaterThan(0);
        expect(details(body)).toHaveLength(0);
        expect(rowOf(body, 'Test').getAttribute('aria-expanded')).toBeNull();
    });
});
