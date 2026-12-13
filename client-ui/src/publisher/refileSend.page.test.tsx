// "New files for everyone": the list's "Send…" opens the page's own send
// sheet, and a row is ticked only after a way that worked (wave 11 E1;
// review finding ui-tests-E1-page-wiring-untested). The relay page
// mounted against the browser harness's fake shell (refile on), so the
// whole path runs: RefileSheet -> openSendFile -> SendSheet -> personWays
// -> useAction -> the tick.
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, byAttr, type FakeNode } from '../test/miniDom';
import { createRig, type Rig } from '../test/rig';
import en from '../i18n/d2/d2-extra.en.json';
import { makeHandler } from '../harness/publisherFake';
import type { FakeShell } from '../harness/scenarios';

const answer: { fn: (cmd: string, args?: Record<string, unknown>) => Promise<unknown> } = {
    fn: () => new Promise(() => {}),
};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => answer.fn(cmd, args),
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const EN = en as Record<string, string>;
const tEn = (k: string) => EN[k] ?? `MISSING:${k}`;
const noop = () => {};

const stored = new Map<string, string>();
let rig: Rig;
beforeAll(() => {
    rig = createRig();
    (globalThis as { localStorage?: unknown }).localStorage = {
        getItem: (k: string) => stored.get(k) ?? null,
        setItem: (k: string, v: string) => void stored.set(k, v),
        removeItem: (k: string) => void stored.delete(k),
    };
});
afterAll(() => {
    delete (globalThis as { localStorage?: unknown }).localStorage;
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
    stored.clear();
});

const calls: string[] = [];
function shell(over: Record<string, (a?: Record<string, unknown>) => unknown> = {}) {
    calls.length = 0;
    const handle = makeHandler({ relays: 'two', health: 'good', open: 'publisher', params: { refile: '1' } } as FakeShell);
    answer.fn = async (cmd, args) => {
        calls.push(cmd);
        const h = over[cmd];
        return h ? h(args) : handle(cmd, args ?? {});
    };
}

async function waitFor(what: string, ok: () => boolean) {
    for (let i = 0; i < 80; i++) {
        if (ok()) return;
        await rig.settle(1);
        await new Promise((r) => setTimeout(r, 25));
    }
    throw new Error(`waited for ${what}`);
}

const rows = (c: FakeNode) => all(c, (n) => n.getAttribute('data-refile-person') !== null);
const stateOf = (c: FakeNode, i: number) => rows(c)[i]?.getAttribute('data-refile-state');

async function openList() {
    const { default: Page } = await import('./PublisherRecipientsPage');
    const m = await rig.mount(<Page t={tEn} operatorId={1} onBack={noop} />);
    const c = m.container;
    await waitFor('the people menu', () => byAttr(c, 'data-button', 'people-more') !== null);
    await rig.click(byAttr(c, 'data-button', 'people-more'));
    await waitFor('the refile entry', () => byAttr(c, 'data-button', 'refile') !== null);
    await rig.click(byAttr(c, 'data-button', 'refile'));
    await waitFor('the question', () => byAttr(c, 'data-button', 'refile-go') !== null);
    await rig.click(byAttr(c, 'data-button', 'refile-go'));
    try {
        await waitFor('the list', () => byAttr(c, 'data-refile-stage', 'list') !== null && rows(c).length >= 2);
    } catch (e) {
        const st = all(c, (n) => n.getAttribute('data-refile-stage') !== null).map((n) => n.getAttribute('data-refile-stage'));
        throw new Error(`${String(e)} stage=${st} rows=${rows(c).length} calls=${calls.join(',')} text=${c.textContent?.slice(0, 600)}`);
    }
    return c;
}

async function send(c: FakeNode, row: number) {
    const buttons = all(c, (n) => n.getAttribute('data-button') === 'refile-send');
    await rig.click(buttons[row]);
    await waitFor('the send sheet', () => byAttr(c, 'data-button', 'share') !== null);
}

describe('refile list: Send… opens the send sheet and ticks only what worked (wave 11 E1)', () => {
    it('Share ticks the row; the sheet itself shares nothing', async () => {
        shell();
        const c = await openList();
        expect(stateOf(c, 0)).not.toBe('sent');
        await send(c, 0);
        expect(calls).not.toContain('share_invite_sbpx');
        await rig.click(byAttr(c, 'data-button', 'share'));
        await waitFor('the tick', () => stateOf(c, 0) === 'sent');
        expect(calls).toContain('share_invite_sbpx');
        expect(stateOf(c, 1)).not.toBe('sent');
    });

    it('closing the send sheet with no choice ticks nothing', async () => {
        shell();
        const c = await openList();
        await send(c, 1);
        await rig.back();
        await waitFor('the send sheet to close', () => byAttr(c, 'data-button', 'share') === null);
        await rig.settle(4);
        expect(stateOf(c, 1)).not.toBe('sent');
        expect(byAttr(c, 'data-refile-stage', 'list')).not.toBeNull();
    });

    it('a save that fails ticks nothing; Copy that works ticks', async () => {
        // The app's clipboard command (lib/clipboard.ts) says it wrote.
        shell({ save_sbpx_to_downloads: () => Promise.reject('disk full'), platform_clipboard_write: () => true });
        const c = await openList();
        await send(c, 1);
        await rig.click(byAttr(c, 'data-button', 'save'));
        await waitFor('the save to be tried', () => calls.includes('save_sbpx_to_downloads'));
        await rig.settle(6);
        expect(stateOf(c, 1)).not.toBe('sent');
        await send(c, 1);
        await rig.click(byAttr(c, 'data-button', 'copy'));
        await waitFor('the tick after Copy', () => stateOf(c, 1) === 'sent');
    });

    it('Show QR ticks once the code sheet is closed', async () => {
        shell();
        const c = await openList();
        await send(c, 1);
        await rig.click(byAttr(c, 'data-button', 'qr'));
        await waitFor('the code sheet', () => byAttr(c, 'data-button', 'qr-done') !== null);
        expect(stateOf(c, 1)).not.toBe('sent');
        await rig.click(byAttr(c, 'data-button', 'qr-done'));
        await waitFor('the tick after the code', () => stateOf(c, 1) === 'sent');
    });
});
