// «Keep files working», wave 7 (L4): the Google channel's address never
// on screen (F5), «Google is the only update address.» only when it is
// (F6), and the send count in Persian digits (FA-DIGITS).
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

const answer: { fn: (cmd: string, args?: Record<string, unknown>) => Promise<unknown> } = {
    fn: () => new Promise(() => {}),
};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => answer.fn(cmd, args),
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const { translate } = await import('../lib/i18n');
const { FreshnessPanel, PublishReportRows, shownAddress, scrubAddresses } = await import('./FreshnessPanel');
const { useAction } = await import('./useAction');
const en = (k: string) => translate('en', k);
const fa = (k: string) => translate('fa', k);

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
    rig.win.document.documentElement.removeAttribute('dir');
});

const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);

const DEPLOYMENT = 'AKfycbx0deploymentId0Secret';
const KEY = 'k0secretkey';
const GOOGLE = `https://script.google.com/macros/s/${DEPLOYMENT}/exec?k=${KEY}`;
const STATUS = { endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 };
const GOOGLE_EP = {
    id: 9,
    kind: 'appsscript',
    public_url: GOOGLE,
    target: 'Google Apps Script',
    has_credential: true,
    last_publish_at_unix: 1_763_500_000,
    last_publish_ok: false,
    last_publish_detail: `POST ${GOOGLE} answered 500`,
    last_published_url: '',
};

function shell(over: Record<string, (args?: Record<string, unknown>) => Promise<unknown>> = {}) {
    answer.fn = (cmd, args) => {
        if (over[cmd]) return over[cmd](args);
        if (cmd === 'wizard_addons_list') return Promise.resolve([]);
        return new Promise(() => {});
    };
}

function Keep() {
    const action = useAction((e) => ({ message: String(e), detail: '' }));
    return <FreshnessPanel t={en} operatorId={1} action={action} />;
}

describe('Keep files working (wave 7)', () => {
    it('F5: the Google channel shows only its host; the deployment id and key are nowhere in the page', async () => {
        shell({
            wizard_freshness_status: () =>
                Promise.resolve({ ...STATUS, distinct_providers: 1, min_mirrors: 1, google_only: true, endpoints: [GOOGLE_EP] }),
        });
        await rig.mount(<Keep />);
        await rig.settle(6);
        const page = tid('keep-page')!;
        const text = page.textContent ?? '';
        expect(text).not.toContain(DEPLOYMENT);
        expect(text).not.toContain(KEY);
        expect(tid('keep-endpoint-address')?.textContent).toBe('script.google.com');
        // The refusal's own words are still in the fold, with the address cut.
        expect(text).toContain('answered 500');
    });

    it('F5: other addresses stay whole; a token in the query is cut to the host; developer mode shows all', () => {
        expect(shownAddress('r2', 'https://r2.example/f.json', false)).toBe('https://r2.example/f.json');
        expect(shownAddress('ghpages', 'https://o.github.io/r/f.json?token=abc', false)).toBe('o.github.io');
        expect(shownAddress('appsscript', GOOGLE, false)).toBe('script.google.com');
        expect(shownAddress('appsscript', 'not a url', false)).toBe('');
        expect(shownAddress('appsscript', GOOGLE, true)).toBe(GOOGLE);
        expect(scrubAddresses(`x ${GOOGLE} y`, [GOOGLE_EP], false)).toBe('x script.google.com y');
        expect(scrubAddresses(`x ${GOOGLE} y`, [GOOGLE_EP], true)).toBe(`x ${GOOGLE} y`);
    });

    it('F6: «Google is the only update address.» only while no GitHub or DNS note carries the update', async () => {
        const status = { ...STATUS, distinct_providers: 1, min_mirrors: 1, google_only: true, endpoints: [GOOGLE_EP] };
        shell({ wizard_freshness_status: () => Promise.resolve({ ...status, notes_ready: false }) });
        let m = await rig.mount(<Keep />);
        await rig.settle(6);
        expect(tid('fresh-google-only')?.textContent).toBe(en('pub.addons.google.only'));
        await m.unmount();

        shell({ wizard_freshness_status: () => Promise.resolve({ ...status, notes_ready: true }) });
        m = await rig.mount(<Keep />);
        await rig.settle(6);
        expect(tid('keep-page')).toBeTruthy();
        expect(tid('fresh-google-only')).toBeNull();
        await m.unmount();
    });

    it('FA-DIGITS: the send count is in Persian digits in Persian', async () => {
        rig.win.document.documentElement.setAttribute('dir', 'rtl');
        const ok = { endpoint_id: 1, kind: 'r2', url: 'https://x.example/d', ok: true, detail: '' };
        await rig.mount(
            <PublishReportRows
                t={fa}
                report={{
                    results: [ok, { ...ok, endpoint_id: 2 }],
                    succeeded: 2,
                    min_mirrors: 2,
                    sequence: 5,
                    not_after: '',
                    blocked_reason: '',
                    note_signed: false,
                    note_sign_code: '',
                    mirrors_skipped: '',
                } as never}
            />,
        );
        const text = body().textContent ?? '';
        expect(text).toContain('۲/۲');
        expect(text).not.toMatch(/[0-9]/);
    });
});
