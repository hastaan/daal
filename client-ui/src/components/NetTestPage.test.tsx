// The network test page (components/NetTestPage.tsx), driven in the
// miniDom fake against a pretend engine: consent → start → running →
// result → send → delete, and the refusals.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { NetTestApi } from '../lib/netTestCommands';
import type { NetStatus, NetworkLabel } from '../lib/netTest';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));
const routes = [{ publisherId: 'pars-relays', publisherName: 'Pars Relays' }];
// One engine object for every render (as the provider gives). Test mode
// (specs/field-test-v1.md §10.2) is off unless a test sets `fieldTest`.
const contract: Record<string, unknown> = { availableRoutes: async () => routes };
vi.mock('../contract/ContractProvider', () => ({ useContract: () => contract }));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

const React = await import('react');
const { translate } = await import('../lib/i18n');
const { default: NetTestPage } = await import('./NetTestPage');
const t = (k: string) => translate('en', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);

const PLAN = { steps: 23, minutes: 4, consentVersion: 1, names: ['www.google.com', 'github.com'], publicResolver: '1.1.1.1' };

/** A pretend engine with a script: what start answers, how many polls
 *  a run takes, what the result is. */
function engine(
    opts: {
        refuse?: string;
        retry?: number;
        offered?: boolean;
        sealRefuse?: string;
        stuck?: boolean;
        /** What the engine's finished run says, and its raw report. */
        summary?: string[];
        reportJson?: string;
        /** The reason the engine gives for a run that was cancelled. */
        cancelReason?: string;
    } = {},
) {
    let s: NetStatus = { kind: 'idle', plan: PLAN, offered: opts.offered ?? true, publisherId: 'pars-relays' };
    const hold = { stuck: opts.stuck === true };
    const calls: string[] = [];
    const started: { label: NetworkLabel; consent: number }[] = [];
    const api: NetTestApi = {
        status: async () => {
            calls.push('status');
            if (s.kind === 'running') {
                // `stuck`: a run that stays running until cancelled, so a
                // slow machine cannot finish it before the test acts.
                if (hold.stuck) return s;
                const next = s.step + 10;
                const now = s;
                s =
                    next > s.of
                        ? {
                              kind: 'result',
                              complete: true,
                              abortReason: '',
                              summary: opts.summary ?? ['netTest.summary.relayConnects', 'netTest.summary.privacy'],
                              netKind: 'wifi',
                              offered: true,
                              publisherId: 'pars-relays',
                              plan: PLAN,
                              reportJson: opts.reportJson ?? '{\n  "schema_version": 2\n}',
                          }
                        : { kind: 'running', step: next, of: s.of };
                return now;
            }
            return s;
        },
        start: async (label, consent) => {
            calls.push('start');
            started.push({ label, consent });
            if (opts.refuse) return { started: false, refused: opts.refuse, retryAfterMin: opts.retry };
            s = { kind: 'running', step: 1, of: 23 };
            return { started: true };
        },
        cancel: async (reason = '') => {
            calls.push(`cancel:${reason}`);
            s = {
                kind: 'result',
                complete: false,
                abortReason: opts.cancelReason ?? (reason === 'backgrounded' ? 'backgrounded' : 'cancelled'),
                summary: ['netTest.summary.incomplete', 'netTest.summary.privacy'],
                netKind: 'wifi',
                offered: true,
                publisherId: 'pars-relays',
                plan: PLAN,
                reportJson: '{\n  "schema_version": 2\n}',
            };
            return true;
        },
        share: async (title) => {
            calls.push(`share:${title}`);
            return opts.sealRefuse ? { sealed: false, refused: opts.sealRefuse } : { sealed: true, fileName: 'net-ab12cd34.dat' };
        },
        discard: async () => {
            calls.push('discard');
            s = { kind: 'idle', plan: PLAN, offered: opts.offered ?? true, publisherId: 'pars-relays' };
            return 1;
        },
    };
    /** Let a `stuck` run go on to its end. */
    const release = () => {
        hold.stuck = false;
    };
    return { api, calls, started, release };
}

async function mount(api: NetTestApi, connState: 'connected' | 'disconnected' = 'disconnected') {
    const m = await rig.mount(
        <NetTestPage t={t} connState={connState} backLabel="Advanced" onBack={() => {}} api={api} pollMs={5} />,
    );
    await rig.settle(6);
    return m;
}

const view = (root: FakeNode) => byAttr(root, 'data-testid', 'nettest-page')?.getAttribute('data-view');

describe('network test page', () => {
    it('consent says the internet company sees it; whose relay and what is tested are under Details; then a run ends in a result that can be sent and deleted', async () => {
        const e = engine({ stuck: true });
        const m = await mount(e.api);
        expect(view(m.container)).toBe('consent');
        const s = m.container.textContent;
        // Visible without opening anything: the internet company sees the
        // test, and turn off any VPN first. Who can open the report is said
        // on the result, beside Send.
        expect(s).toContain(t('netTest.consent.seen'));
        expect(s).toContain(t('netTest.consent.before'));
        // What it touches is behind Details, closed by default.
        expect(s).not.toContain('www.google.com');
        expect(byAttr(m.container, 'data-testid', 'nettest-consent-details')).toBeNull();
        await rig.click(btn(m.container, 'nettest-consent-details'));
        const d = byAttr(m.container, 'data-testid', 'nettest-consent-details')?.textContent ?? '';
        expect(d).toContain('Pars Relays');
        expect(d).toContain('www.google.com');
        expect(d).toContain('1.1.1.1');

        // Which internet: the person's choice goes to start, with the consent version shown.
        const select = btn(m.container, 'nettest-label')!;
        await React.act(async () => {
            select.value = 'mci';
            select.dispatchEvent(new (await import('../test/miniDom')).FakeEvent('change'));
        });
        await rig.click(btn(m.container, 'nettest-start'));
        expect(e.started).toEqual([{ label: 'mci', consent: 1 }]);
        expect(view(m.container)).toBe('running');
        expect(m.container.textContent).toMatch(/Step \d+ of 23/);

        // It polls to the end.
        e.release();
        for (let i = 0; i < 10 && view(m.container) === 'running'; i++) await rig.settle(4);
        expect(view(m.container)).toBe('result');
        // The findings are for the sender, in the report: not on this screen.
        expect(m.container.textContent).not.toContain(t('netTest.summary.relayConnects'));
        // Never an address or a name of a target on the result.
        expect(m.container.textContent).not.toContain('www.google.com');
        expect(m.container.textContent).toContain(t('netTest.send.whenConnected'));
        // Floor 6 beside Send, visible: who can open the report.
        expect(m.container.textContent).toContain(t('netTest.summary.privacy').replace('{name}', 'Pars Relays'));
        // Details: the report as the engine keeps it, folded.
        expect(byAttr(m.container, 'data-testid', 'nettest-report-json')).toBeNull();
        await rig.click(btn(m.container, 'nettest-show-all'));
        expect(byAttr(m.container, 'data-testid', 'nettest-report-json')?.textContent).toContain('"schema_version": 2');

        await rig.click(btn(m.container, 'nettest-send'));
        expect(e.calls).toContain(`share:${t('netTest.send.chooser')}`);
        expect(byAttr(m.container, 'data-testid', 'nettest-ask-delete')).toBeTruthy();
        // The report has left: the privacy line is not drawn while the
        // question shows.
        expect(byAttr(m.container, 'data-testid', 'nettest-privacy')).toBeNull();
        await rig.click(btn(m.container, 'nettest-delete-after'));
        expect(e.calls).toContain('discard');
        expect(byAttr(m.container, 'data-testid', 'nettest-deleted')).toBeTruthy();
        expect(view(m.container)).toBe('consent');
    });

    it('a refusal is one plain line, with the minutes filled in', async () => {
        const e = engine({ refuse: 'rate_limited', retry: 214 });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        const line = byAttr(m.container, 'data-testid', 'nettest-refused');
        expect(line?.textContent).toBe(t('netTest.refused.rate_limited').replace('{n}', '214'));
        expect(view(m.container)).toBe('consent');
    });

    it('an unknown refusal code is never shown as the code', async () => {
        const e = engine({ refuse: 'something_new' });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        const line = byAttr(m.container, 'data-testid', 'nettest-refused');
        expect(line?.textContent).toBe(t('netTest.refused.other'));
        expect(m.container.textContent).not.toContain('something_new');
    });

    it('while Daal is connected, Start waits and says to disconnect first', async () => {
        const e = engine();
        const m = await mount(e.api, 'connected');
        expect(byAttr(m.container, 'data-testid', 'nettest-connected')?.textContent).toBe(t('netTest.refused.connected'));
        expect(btn(m.container, 'nettest-start')?.getAttribute('disabled')).not.toBeNull();
    });

    it('Cancel stops the run and keeps a result that says so', async () => {
        const e = engine({ stuck: true });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        expect(view(m.container)).toBe('running');
        await rig.click(btn(m.container, 'nettest-cancel'));
        expect(e.calls).toContain('cancel:');
        expect(view(m.container)).toBe('result');
        expect(byAttr(m.container, 'data-testid', 'nettest-abort')?.textContent).toBe(t('netTest.aborted.cancelled'));
        // "Did not finish" is not said twice.
        expect(m.container.textContent).not.toContain(t('netTest.summary.incomplete'));
    });

    it('a seal refusal is one plain line and nothing is asked', async () => {
        const e = engine({ sealRefuse: 'no_result' });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        for (let i = 0; i < 10 && view(m.container) === 'running'; i++) await rig.settle(4);
        await rig.click(btn(m.container, 'nettest-send'));
        expect(byAttr(m.container, 'data-testid', 'nettest-send-problem')?.textContent).toBe(t('netTest.sealRefused.no_result'));
        expect(byAttr(m.container, 'data-testid', 'nettest-ask-delete')).toBeNull();
    });

    it('a run that stopped early offers Run again first; it shows the consent over the kept result', async () => {
        const e = engine({ stuck: true });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        await rig.click(btn(m.container, 'nettest-cancel'));
        expect(view(m.container)).toBe('result');
        const again = btn(m.container, 'nettest-again')!;
        expect(again.getAttribute('data-variant')).toBe('primary');
        expect(btn(m.container, 'nettest-send')?.getAttribute('data-variant')).toBe('secondary');

        await rig.click(again);
        expect(view(m.container)).toBe('consent');
        expect(byAttr(m.container, 'data-testid', 'nettest-replaces')?.textContent).toBe(t('netTest.again.replaces'));
        // Later goes back to the kept result, not away from the page.
        await rig.click(btn(m.container, 'nettest-later'));
        expect(view(m.container)).toBe('result');

        await rig.click(btn(m.container, 'nettest-again'));
        await rig.click(btn(m.container, 'nettest-start'));
        expect(e.started.length).toBe(2);
        expect(view(m.container)).toBe('running');
    });

    it('a finished run offers Run again after Send', async () => {
        const e = engine();
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        for (let i = 0; i < 10 && view(m.container) === 'running'; i++) await rig.settle(4);
        expect(btn(m.container, 'nettest-send')?.getAttribute('data-variant')).toBe('primary');
        expect(btn(m.container, 'nettest-again')?.getAttribute('data-variant')).toBe('secondary');
    });

    it('leaving the app while a test runs stops it', async () => {
        const e = engine({ stuck: true });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        expect(view(m.container)).toBe('running');
        const doc = rig.win.document as unknown as { visibilityState: string; dispatchEvent: (e: unknown) => void };
        const { FakeEvent } = await import('../test/miniDom');
        await React.act(async () => {
            doc.visibilityState = 'hidden';
            doc.dispatchEvent(new FakeEvent('visibilitychange'));
        });
        // The page reads the stopped run on its next poll (5 ms), which a
        // loaded runner can push past one settle (main push 48678093826).
        const abortLine = () => byAttr(m.container, 'data-testid', 'nettest-abort');
        for (let i = 0; i < 20 && !abortLine(); i++) await rig.settle(4);
        doc.visibilityState = 'visible';
        expect(e.calls).toContain('cancel:backgrounded');
        expect(byAttr(m.container, 'data-testid', 'nettest-abort')?.textContent).toBe(t('netTest.aborted.backgrounded'));
    });

    it('leaving the page while a test runs stops it', async () => {
        const e = engine({ stuck: true });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        expect(view(m.container)).toBe('running');
        await m.unmount();
        expect(e.calls.filter((c) => c.startsWith('cancel:'))).toEqual(['cancel:']);
    });

    it('leaving the page with no test running cancels nothing', async () => {
        const e = engine();
        const m = await mount(e.api);
        await m.unmount();
        expect(e.calls.some((c) => c.startsWith('cancel:'))).toBe(false);
    });

    it('with no test relay held, the page offers nothing to run', async () => {
        const e = engine({ offered: false });
        const m = await mount(e.api);
        expect(view(m.container)).toBe('unavailable');
        expect(btn(m.container, 'nettest-start')).toBeNull();
    });
    it('the VPN box is drawn on every platform, an Android phone too', async () => {
        for (const ua of [
            'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36',
            'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36',
        ]) {
            vi.stubGlobal('navigator', { userAgent: ua });
            try {
                const m = await mount(engine().api);
                expect(view(m.container)).toBe('consent');
                expect(byAttr(m.container, 'data-testid', 'nettest-before')?.textContent).toBe(t('netTest.consent.before'));
                expect(m.container.textContent).toContain(t('netTest.consent.seen'));
                await m.unmount();
            } finally {
                vi.unstubAllGlobals();
            }
        }
    });

    it('a finished run: of the engine lines only a state shows (steps skipped, blackout), never a finding', async () => {
        const e = engine({
            summary: [
                'netTest.summary.relayConnects',
                'netTest.summary.blackout',
                'netTest.summary.incomplete',
                'netTest.summary.privacy',
            ],
        });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        for (let i = 0; i < 10 && view(m.container) === 'running'; i++) await rig.settle(4);
        expect(view(m.container)).toBe('result');
        const s = m.container.textContent;
        expect(s).toContain(t('netTest.result.done'));
        expect(s).toContain(t('netTest.summary.incomplete'));
        expect(s).toContain(t('netTest.summary.blackout'));
        expect(s).not.toContain(t('netTest.summary.relayConnects'));
    });

    it('no Details fold when there is no raw report', async () => {
        const e = engine({ reportJson: '' });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        for (let i = 0; i < 10 && view(m.container) === 'running'; i++) await rig.settle(4);
        expect(view(m.container)).toBe('result');
        expect(btn(m.container, 'nettest-show-all')).toBeNull();
    });

    it('a run stopped for an unknown reason says it in the title only', async () => {
        const e = engine({ stuck: true, cancelReason: 'something_new' });
        const m = await mount(e.api);
        await rig.click(btn(m.container, 'nettest-start'));
        await rig.click(btn(m.container, 'nettest-cancel'));
        expect(view(m.container)).toBe('result');
        // An unknown reason maps to netTest.aborted.other, which is the title again.
        expect(m.container.textContent).toContain(t('netTest.result.stopped'));
        expect(byAttr(m.container, 'data-testid', 'nettest-abort')).toBeNull();
        expect(m.container.textContent).not.toContain('something_new');
    });
});

describe('network test page in test mode (specs/field-test-v1.md §10.2)', () => {
    const RESULT: NetStatus = {
        kind: 'result',
        complete: true,
        abortReason: '',
        summary: ['netTest.summary.privacy'],
        netKind: 'wifi',
        offered: true,
        publisherId: 'pars-relays',
        plan: PLAN,
        reportJson: '{\n  "schema_version": 2\n}',
    };
    const resultApi = (s: NetStatus = RESULT): NetTestApi => ({
        status: async () => s,
        start: async () => ({ started: false, refused: 'busy' }),
        cancel: async () => true,
        share: async () => ({ sealed: true, fileName: 'net-ab12cd34.dat' }),
        discard: async () => 1,
    });
    afterEach(() => {
        delete contract.fieldTestStatus;
    });

    it('off: no line, and the result is what it was', async () => {
        const m = await mount(resultApi());
        expect(view(m.container)).toBe('result');
        expect(byAttr(m.container, 'data-testid', 'nettest-ft-queued')).toBeNull();
        expect(m.container.textContent).not.toContain(t('ft.nettest.queued'));
    });

    it('on: one line "Also queued for the publisher"; Send stays', async () => {
        contract.fieldTestStatus = async () => ({ compiled: true, on: true, until: '2027-02-10', queued: 1, sent: 0, lastSent: '', lastTry: '' });
        const m = await mount(resultApi());
        expect(view(m.container)).toBe('result');
        expect(byAttr(m.container, 'data-testid', 'nettest-ft-queued')?.textContent).toBe(t('ft.nettest.queued'));
        expect(btn(m.container, 'nettest-send')).toBeTruthy();
    });

    it('on, but a result with no report (no step ran): no line', async () => {
        contract.fieldTestStatus = async () => ({ compiled: true, on: true, until: '2027-02-10', queued: 0, sent: 0, lastSent: '', lastTry: '' });
        const m = await mount(resultApi({ ...RESULT, reportJson: '' }));
        expect(view(m.container)).toBe('result');
        expect(byAttr(m.container, 'data-testid', 'nettest-ft-queued')).toBeNull();
    });

    it('a status call that fails is test mode off', async () => {
        contract.fieldTestStatus = async () => Promise.reject(new Error('no engine'));
        const m = await mount(resultApi());
        expect(byAttr(m.container, 'data-testid', 'nettest-ft-queued')).toBeNull();
    });
});
