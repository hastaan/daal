// CALM-TEXT, group "keep": the lines that must stay in view (the safety
// floor) are visible with nothing opened, and what moved into a fold sits
// in one closed «Details» per card or sheet.
//
// The mini DOM does not toggle a <details>; "opens" is checked as: the
// fold is a <details> with a <summary> labelled Details, closed by
// default, and the text is inside it (a real web view opens it).
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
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
const { FreshnessPanel } = await import('./FreshnessPanel');
const { useAction } = await import('./useAction');
const { AddonsSection } = await import('./addons/AddonsSection');
const { WizardAddonsProgress } = await import('./addons/WizardAddons');
const { default: CustodyGate, fetchCustodyStatus } = await import('./CustodyGate');
const en = (k: string) => translate('en', k);

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
const store = new Map<string, string>();
beforeEach(() => {
    store.clear();
    vi.stubGlobal('localStorage', {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: (k: string) => void store.delete(k),
    });
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
    vi.unstubAllGlobals();
});

const body = () => rig.win.document.body as unknown as FakeNode;
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const btn = (id: string) => byAttr(body(), 'data-button', id);

/** Text outside every <details>: what the person sees with nothing opened. */
function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}

/** The fold whose summary has this data-button: closed, labelled Details. */
function fold(id: string): FakeNode {
    const summary = btn(id);
    expect(summary, id).not.toBeNull();
    expect(summary!.nodeName).toBe('SUMMARY');
    expect(summary!.textContent).toBe(en('ui.details'));
    const details = summary!.parentNode!;
    expect(details.nodeName).toBe('DETAILS');
    expect(details.getAttribute('open')).toBeNull();
    return details;
}

function shell(over: Record<string, (args?: Record<string, unknown>) => Promise<unknown>> = {}) {
    answer.fn = (cmd, args) => {
        if (over[cmd]) return over[cmd](args);
        if (cmd === 'wizard_addons_list') return Promise.resolve([]);
        return new Promise(() => {});
    };
}

const STATUS = { endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 };
const EP = (id: number, kind: string, over: Record<string, unknown> = {}) => ({
    id,
    kind,
    public_url: `https://${kind}.example/f.json`,
    target: `${kind}/f.json`,
    has_credential: true,
    last_publish_at_unix: 0,
    last_publish_ok: false,
    last_publish_detail: '',
    last_published_url: '',
    ...over,
});

function Keep() {
    const action = useAction((e) => ({ message: String(e), detail: '' }));
    return <FreshnessPanel t={en} operatorId={1} action={action} />;
}

describe('Keep files working', () => {
    it('nothing set up: the state line and the download address warning in view; the privacy lines in the one fold, last', async () => {
        shell({ wizard_freshness_status: () => Promise.resolve(STATUS) });
        await rig.mount(<Keep />);
        await rig.settle(6);
        const page = tid('keep-page')!;
        const shown = visible(page);
        expect(shown).toContain(en('pub.keep.summary.cannot'));
        expect(shown).toContain(en('pub.fresh.pack_url.title'));
        // Floor 7: a person's file must never go to the download address.
        expect(shown).toContain(en('pub.fresh.pack_url.body'));
        expect(shown).toContain(en('pub.keep.addresses.count').replace('{have}', '0').replace('{need}', '2'));
        // With too few addresses the count row says it: no "Everyone needs" row.
        expect(shown).not.toContain(en('pub.fresh.pack.not_healing'));
        const details = fold('keep-privacy-details');
        for (const k of ['pub.fresh.privacy.line', 'pub.fresh.privacy.body', 'pub.fresh.privacy.key_line']) {
            expect(details.textContent, k).toContain(en(k));
            expect(shown, k).not.toContain(en(k));
        }
        // One fold on the page, and it is the last thing on it.
        expect(all(page, (n) => n.nodeName === 'DETAILS')).toHaveLength(1);
        expect(page.childNodes[page.childNodes.length - 1]?.getAttribute?.('data-testid')).toBe('keep-privacy');
    });

    it('enough update addresses that people\'s files do not name: «Everyone needs a new file» in view (floor 4)', async () => {
        shell({
            wizard_freshness_status: () =>
                Promise.resolve({ ...STATUS, distinct_providers: 2, endpoints: [EP(1, 'r2'), EP(2, 'ghpages')] }),
        });
        await rig.mount(<Keep />);
        await rig.settle(6);
        const shown = visible(tid('keep-page')!);
        expect(shown).toContain(en('pub.fresh.pack.not_healing'));
        // The one step only the person can do, with ordinary addresses.
        expect(shown).toContain(en('pub.fresh.publish.body'));
    });

    it('after a send the step only the person can take stays in view under the result (floor 7, review PV-04)', async () => {
        const eps = [EP(1, 'r2'), EP(2, 'ghpages')];
        shell({
            wizard_freshness_status: () => Promise.resolve({ ...STATUS, distinct_providers: 2, endpoints: eps }),
            wizard_freshness_publish: () =>
                Promise.resolve({
                    results: eps.map((e) => ({ endpoint_id: e.id, kind: e.kind, url: e.public_url, ok: true, detail: '' })),
                    succeeded: 2,
                    min_mirrors: 2,
                    note_signed: true,
                    note_sign_code: '',
                    mirrors_skipped: '',
                    blocked_reason: '',
                }),
        });
        await rig.mount(<Keep />);
        await rig.settle(6);
        await rig.click(btn('keep-send'));
        await rig.settle(6);
        const shown = visible(tid('keep-page')!);
        expect(tid('keep-result')).toBeTruthy();
        expect(shown).toContain(en('pub.fresh.publish.body'));
        expect(tid('keep-send-step')?.textContent).toBe(en('pub.fresh.publish.body'));
    });

    it('only the GitHub note went out, no download address: the step is said once (lead ruling B)', async () => {
        const eps = [EP(1, 'r2'), EP(2, 'ghpages')];
        shell({
            wizard_freshness_status: () => Promise.resolve({ ...STATUS, distinct_providers: 2, endpoints: eps, mirrors_in_pack: ['https://m.example/p'] }),
            wizard_freshness_publish: () =>
                Promise.resolve({
                    results: [],
                    succeeded: 0,
                    min_mirrors: 2,
                    note_signed: true,
                    note_sign_code: '',
                    mirrors_skipped: 'no_pack_url',
                    blocked_reason: '',
                }),
        });
        await rig.mount(<Keep />);
        await rig.settle(6);
        // Before the send the row carries the download-address step.
        expect(tid('keep-send-step')?.textContent).toBe(en('pub.fresh.publish.body'));
        await rig.click(btn('keep-send'));
        await rig.settle(6);
        expect(tid('keep-result-state')?.textContent).toBe(en('pub.fresh.result.note_only'));
        expect(tid('keep-result-step')?.textContent).toBe(en('pub.fresh.blocked.no_pack_url'));
        expect(tid('keep-send-step')).toBeNull();
    });

    describe('what the send saw at the download address (packseen)', () => {
        const eps = [EP(1, 'r2'), EP(2, 'ghpages')];
        async function send(packSeen: string | undefined) {
            shell({
                wizard_freshness_status: () => Promise.resolve({ ...STATUS, distinct_providers: 2, endpoints: eps }),
                wizard_freshness_publish: () =>
                    Promise.resolve({
                        results: eps.map((e) => ({ endpoint_id: e.id, kind: e.kind, url: e.public_url, ok: true, detail: '' })),
                        succeeded: 2,
                        min_mirrors: 2,
                        note_signed: true,
                        note_sign_code: '',
                        mirrors_skipped: '',
                        blocked_reason: '',
                        ...(packSeen === undefined ? {} : { pack_seen: packSeen }),
                    }),
            });
            await rig.mount(<Keep />);
            await rig.settle(6);
            await rig.click(btn('keep-send'));
            await rig.settle(6);
        }

        it.each([
            ['yes', 'pub.fresh.pack_seen.yes'],
            ['not_found', 'pub.fresh.pack_seen.not_found'],
            ['different', 'pub.fresh.pack_seen.different'],
            // Over the phone's size cap, which may be the relay's own file
            // (review W-4): not "another file" (CT-R2).
            ['too_big', 'pub.fresh.pack_seen.unreachable'],
            ['redirect', 'pub.fresh.pack_seen.unreachable'],
            ['wrong_answer', 'pub.fresh.pack_seen.unreachable'],
            ['bad_address', 'pub.fresh.pack_seen.bad_address'],
            ['network', 'pub.fresh.pack_seen.network'],
            ['helper', 'pub.fresh.pack_seen.network'],
            // Not "update Daal" under a send that worked (CT-R6).
            ['helper_too_old', 'pub.fresh.pack_seen.network'],
        ])('%s: one line under the result', async (word, key) => {
            await send(word);
            const line = tid('keep-pack-seen')!;
            expect(line.textContent).toBe(en(key));
            expect(all(body(), (n) => n.getAttribute?.('data-testid') === 'keep-pack-seen')).toHaveLength(1);
            expect(en(key).split(/\s+/).length).toBeLessThanOrEqual(12);
            // Seen there: the step to put it there is done, not said again.
            if (word === 'yes') expect(tid('keep-send-step')).toBeNull();
            else expect(tid('keep-send-step')?.textContent).toBe(en('pub.fresh.publish.body'));
        });

        it.each([[undefined], [''], ['a_newer_word']])('%s: nothing about the download address', async (word) => {
            await send(word);
            expect(tid('keep-result')).toBeTruthy();
            expect(tid('keep-pack-seen')).toBeNull();
        });
    });

    it('a refused send: the pill in view, the company\'s own words only in the fold', async () => {
        shell({
            wizard_freshness_status: () =>
                Promise.resolve({
                    ...STATUS,
                    distinct_providers: 1,
                    endpoints: [EP(1, 'r2', { last_publish_at_unix: 1_763_500_000, last_publish_detail: 'SignatureDoesNotMatch' })],
                }),
        });
        await rig.mount(<Keep />);
        await rig.settle(6);
        const shown = visible(tid('keep-page')!);
        expect(shown).toContain(en('pub.fresh.state.refused'));
        expect(shown).not.toContain('SignatureDoesNotMatch');
        expect(fold('keep-privacy-details').textContent).toContain('SignatureDoesNotMatch');
    });

    it('could not load: one plain line and Try again; the raw text in the fold', async () => {
        shell({ wizard_freshness_status: () => Promise.reject('subprocess: weird failure 0x42') });
        await rig.mount(<Keep />);
        await rig.settle(6);
        const shown = visible(tid('keep-page')!);
        expect(shown).toContain(en('pub.keep.summary.unknown'));
        expect(tid('keep-load-failed')).toBeTruthy();
        expect(shown).toContain(en('pub.keep.retry'));
        expect(shown).not.toContain('0x42');
        expect(fold('keep-privacy-details').textContent).toContain('0x42');
    });

    it('the «Add» sheet says what the company can see, in view, where the choice is made (MUST KEEP 14)', async () => {
        shell({ wizard_freshness_status: () => Promise.resolve(STATUS) });
        await rig.mount(<Keep />);
        await rig.settle(6);
        await rig.click(btn('keep-add-address'));
        expect(tid('keep-add-cost')?.textContent).toBe(en('pub.fresh.add.body'));
        expect(visible(body())).toContain(en('pub.fresh.add.body'));
    });
});

describe('More protection', () => {
    const row = (kind: string, state: string, detail: Record<string, unknown> = {}) => ({
        id: 20,
        operator_id: 1,
        kind,
        state,
        created_at_unix: 1,
        updated_at_unix: 1,
        detail,
    });
    const ALL = {
        hetzner: true,
        hetznerAccount: true,
        cloudflare: { connected: true, zone: 'example.com' },
        google: { connected: true, scriptMade: true, signIn: false },
        github: { connected: true, login: 'x' },
    } as never;

    it('a GitHub row with people behind: the count in view (floor 4); the file-for-everyone line in the fold', async () => {
        const now = Math.floor(Date.now() / 1000);
        shell({
            wizard_addons_list: () =>
                Promise.resolve([row('gittag', 'ready', { last_ok_at_unix: now - 60, last_try_at_unix: now - 60, last_error: '', carried_document: true, people_behind: 2 })]),
        });
        await rig.mount(<AddonsSection t={en} operatorId={1} accounts={ALL} everyoneFile />);
        await rig.settle(6);
        const shown = visible(tid('addons-relay')!);
        expect(shown).toContain(en('pub.addons.notes.behind').replace('{n}', '2'));
        expect(shown).not.toContain(en('pub.addons.notes.not_everyone'));
        expect(fold('addons-details').textContent).toContain(en('pub.addons.notes.not_everyone'));
    });

    it('the Standby address row, a step that did not finish: «may cost money» in view, with Try again (floor 2, 3)', async () => {
        shell({ wizard_addons_list: () => Promise.resolve([row('standby', 'building')]) });
        await rig.mount(<AddonsSection t={en} operatorId={1} accounts={ALL} />);
        await rig.settle(6);
        const r = tid('addon-standby-failed')!;
        expect(visible(r)).toContain(en('pub.addons.standby.unfinished.on'));
        expect(btn('addon-standby-retry')).toBeTruthy();
        await rig.unmountAll();
        shell({ wizard_addons_list: () => Promise.resolve([row('standby', 'removing')]) });
        await rig.mount(<AddonsSection t={en} operatorId={1} accounts={ALL} />);
        await rig.settle(6);
        expect(visible(tid('addon-standby-failed')!)).toContain(en('pub.addons.standby.unfinished.off'));
        // Another row keeps the general line.
        await rig.unmountAll();
        shell({ wizard_addons_list: () => Promise.resolve([row('cdn', 'building')]) });
        await rig.mount(<AddonsSection t={en} operatorId={1} accounts={ALL} />);
        await rig.settle(6);
        expect(visible(tid('addon-cdn-failed')!)).toContain(en('pub.addons.state.building'));
    });

    it('the standby code sheet: send it, and where they enter it, in view; the raw warnings in its one fold', async () => {
        shell({
            wizard_addons_list: () => Promise.resolve([row('standby', 'ready')]),
            wizard_addon_standby_promote: () =>
                Promise.resolve({
                    addon: row('standby', 'promoted'),
                    key: '000G40 R40M3',
                    refresh_note_published: false,
                    warnings: ['mirror r2 refused: 403'],
                }),
        });
        await rig.mount(<AddonsSection t={en} operatorId={1} accounts={ALL} />);
        await rig.settle(6);
        await rig.click(btn('standby-switch'));
        await rig.click(btn('confirm-yes'));
        await rig.settle(6);
        const sheet = tid('standby-code-sheet')!;
        const shown = visible(sheet);
        // The title is the step (CALM-TEXT 2): «Send this code to everyone».
        expect(rig.win.document.body.textContent).toContain(en('pub.addons.standby.key.title'));
        expect(shown).toContain(en('pub.addons.standby.key.where'));
        // Floor 3: people's apps were not told.
        expect(tid('standby-not-told')).toBeTruthy();
        expect(shown).not.toContain('403');
        expect(fold('standby-warnings-details').textContent).toContain('mirror r2 refused: 403');
    });
});

describe('the wizard\'s finishing card', () => {
    it('a failed extra: one line and Try again; its raw text in the card\'s one fold', async () => {
        await rig.mount(
            <WizardAddonsProgress
                t={en}
                progress={{ cdn: { k: 'failed', error: 'E_CDN_PROVISION: origin_certificate: 500' } } as never}
                onRetry={() => {}}
            />,
        );
        const card = tid('wizard-addons-progress')!;
        expect(visible(card)).toContain(en('pub.addons.err.E_CDN_PROVISION'));
        expect(visible(card)).not.toContain('origin_certificate');
        expect(all(card, (n) => n.nodeName === 'DETAILS')).toHaveLength(1);
        expect(fold('wizard-addons-details').textContent).toContain('origin_certificate: 500');
    });
});

describe('the key gate', () => {
    const LEGACY = {
        level: 'os_keystore',
        unlocked: true,
        ok: true,
        error: '',
        legacy_pending: true,
        legacy_aliases: ['daal.op.7.priv'],
        passphrase_set: false,
    };
    const OPS = [{ id: 7, nickname: 'Bahar', public_ip: '203.0.113.7', public_ipv6: '', server_id: '9' }];

    it('old PIN: the line in view, the key names in the one fold', async () => {
        shell({ publisher_custody_status: () => Promise.resolve(LEGACY) });
        // The gate caches the probe for the process: probe this shell.
        await fetchCustodyStatus(true);
        await rig.mount(
            <CustodyGate t={en} operators={OPS as never}>
                <div />
            </CustodyGate>,
        );
        await rig.settle(6);
        const shown = visible(body());
        expect(shown).toContain(en('pub.custody.migrate.body'));
        expect(shown).not.toContain('daal.op.7.priv');
        expect(fold('custody-details').textContent).toContain('daal.op.7.priv');
    });

    it('«Remove from Daal»: the confirm says it is for ever and that the server still costs money (floor 2, 7)', async () => {
        shell({ publisher_custody_status: () => Promise.resolve(LEGACY) });
        // The gate caches the probe for the process: probe this shell.
        await fetchCustodyStatus(true);
        await rig.mount(
            <CustodyGate t={en} operators={OPS as never}>
                <div />
            </CustodyGate>,
        );
        await rig.settle(6);
        const stuck = all(body(), (n) => n.nodeName === 'BUTTON' && n.textContent === en('pub.custody.migrate.stuck.toggle'))[0];
        await rig.click(stuck);
        expect(visible(body())).toContain(en('pub.custody.migrate.stuck.body'));
        const remove = all(body(), (n) => n.nodeName === 'BUTTON' && n.textContent === en('pub.custody.migrate.stuck.remove').replace('{name}', 'Bahar'))[0];
        await rig.click(remove);
        const confirm = tid('confirm-body')!.textContent ?? '';
        expect(confirm).toContain(en('pub.custody.migrate.stuck.confirm'));
        expect(confirm).toContain('203.0.113.7');
        expect(confirm).toContain('still costs money');
    });

    it('a check that itself failed: one plain line, the raw text under Details (CALM-TEXT 2)', async () => {
        shell({ publisher_custody_status: () => Promise.reject('E_IPC: channel closed: os error 32') });
        await fetchCustodyStatus(true).catch(() => {});
        await rig.mount(
            <CustodyGate t={en} operators={OPS as never}>
                <div />
            </CustodyGate>,
        );
        await rig.settle(6);
        const shown = visible(body());
        expect(tid('custody-probe-failed')).toBeTruthy();
        expect(shown).toContain(en('pub.addons.err.other'));
        expect(shown).not.toContain('os error 32');
        expect(fold('custody-details').textContent).toContain('os error 32');
    });

    it('choose a password: what forgetting it costs, in view (floor 2)', async () => {
        shell({
            publisher_custody_status: () =>
                Promise.resolve({ ...LEGACY, level: 'session_passphrase', unlocked: false, ok: false, error: 'E_CUSTODY_LOCKED: x', legacy_pending: false, legacy_aliases: [] }),
        });
        // The gate caches the probe for the process: probe this shell.
        await fetchCustodyStatus(true);
        await rig.mount(
            <CustodyGate t={en} operators={OPS as never}>
                <div />
            </CustodyGate>,
        );
        await rig.settle(6);
        expect(visible(body())).toContain(en('pub.custody.unlock.create.body'));
    });
});
