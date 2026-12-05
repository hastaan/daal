// The update notes on the publisher's phone: the GitHub account (paste a
// key, Daal checks it and says plainly what is wrong), and the relay's
// two switches, «Updates through GitHub» and «Updates through DNS»
// (each needs its account; turning one on does the rest; people who had
// a file are told once that they need a new one; a write that failed is
// a calm line). Driven through the real command wrappers against a fake
// shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../../test/miniDom';
import type { FakeNode } from '../../test/miniDom';
import { createRig } from '../../test/rig';
import type { Rig } from '../../test/rig';
import type { AddonRow } from './addonTypes';
import type { AccountsState } from './accounts';
import srcEn from '../../../../client-shared/i18n/d2-extra.en.json';
import srcFa from '../../../../client-shared/i18n/d2-extra.fa.json';

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};
const calls: { cmd: string; args: Record<string, unknown> | undefined }[] = [];

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        calls.push({ cmd, args });
        const h = handlers[cmd];
        if (!h) throw `E_NOT_BUILT: ${cmd} is not mocked`;
        return h(args);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({
    listen: () => Promise.resolve(() => {}),
}));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
    const kept = new Map<string, string>();
    Object.defineProperty(globalThis, 'localStorage', {
        configurable: true,
        value: {
            getItem: (k: string) => kept.get(k) ?? null,
            setItem: (k: string, v: string) => void kept.set(k, String(v)),
            removeItem: (k: string) => void kept.delete(k),
        },
    });
});
let ledger: AddonRow[] = [];
beforeEach(() => {
    handlers = { wizard_addons_list: () => ledger };
    calls.length = 0;
    ledger = [];
});
afterEach(async () => {
    await rig.unmountAll();
});

const { translate } = await import('../../lib/i18n');
const { AddonsSection } = await import('./AddonsSection');
const { GithubSheet, githubTokenUrl } = await import('./AccountSheets');
const { default: AccountsPage } = await import('../AccountsPage');
const { addonNeed, runAddon, ADDON_ORDER, notesTickOnce, NOTES_TICK_EVERY_MS } = await import('./wizardAddons');
const { hasStandby } = await import('../refile/refile');
const en = (k: string) => translate('en', k);
const fa = (k: string) => translate('fa', k);
const EN = srcEn as Record<string, string>;
const FA = srcFa as Record<string, string>;
const tid = (root: FakeNode, id: string) => byAttr(root, 'data-testid', id);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const cmds = () => calls.map((c) => c.cmd);
const inputOf = (cmd: string) => (calls.find((c) => c.cmd === cmd)?.args as { input: Record<string, unknown> }).input;

const NO_G = { connected: false, scriptMade: false, signIn: false };
const NONE: AccountsState = { hetzner: true, hetznerAccount: true, cloudflare: { connected: false, zone: '' }, google: NO_G };
const BOTH: AccountsState = {
    ...NONE,
    cloudflare: { connected: true, zone: 'example.com' },
    github: { connected: true, login: 'notes-family' },
};
const GH = { connected: true, login: 'notes-family', token_kind: 'fine_grained', extra: [], expires_at: '' };

function row(kind: AddonRow['kind'], state: AddonRow['state'], detail: Record<string, unknown> = {}): AddonRow {
    return {
        id: kind === 'gittag' ? 21 : 22,
        operator_id: 1,
        kind,
        state,
        provider_ids: {},
        monthly_cost_cents: 0,
        cost_currency: '',
        has_secret: kind === 'gittag',
        detail,
        created_at_unix: 1,
        updated_at_unix: 1,
    };
}

const now = () => Math.floor(Date.now() / 1000);

describe('Accounts → GitHub: paste a key, Daal checks it', () => {
    it('sits with Cloudflare and Google, three steps, the key page, one line of advice', async () => {
        handlers.wizard_list_operators = () => [{ id: 1, status: 'provisioned', has_cloud_token: true, nickname: 'Home' }];
        handlers.wizard_addon_cdn_account = () => ({ connected: false, zone: '' });
        handlers.wizard_google_account = () => ({ connected: false, script_made: false, url: '', sign_in: false });
        handlers.wizard_github_account = () => ({ connected: false, login: '', token_kind: '', extra: [], expires_at: '' });
        const m = await rig.mount(<AccountsPage t={en} onBack={() => {}} backLabel="Relays" />);
        const row = byAttr(m.container, 'data-account', 'github')!;
        expect(row.getAttribute('data-connected')).toBe('false');
        expect(tid(m.container, 'account-github-state')?.textContent).toBe(en('pub.accounts.github.line'));
        await rig.click(btn(m.container, 'account-github-connect'));
        const steps = tid(m.container, 'github-steps')!;
        expect(all(steps, (n) => n.nodeName === 'LI')).toHaveLength(3);
        expect(steps.textContent).toContain(en('pub.accounts.github.step.1'));
        expect(btn(m.container, 'github-token-page')).toBeTruthy();
        expect(githubTokenUrl()).toMatch(/^https:\/\/github\.com\/settings\/personal-access-tokens\/new\?/);
        expect(githubTokenUrl()).toContain('administration=write');
        expect(githubTokenUrl()).toContain('contents=write');
        expect(githubTokenUrl()).not.toMatch(/daal/i);
        // An account only for this, in one line.
        expect(EN['pub.accounts.github.step.1']).toMatch(/only for this/);
        expect(btn(m.container, 'github-connect')?.getAttribute('disabled')).not.toBeNull();
    });

    it('a working key is kept: «Connected as <name>», and the key leaves the page', async () => {
        handlers.wizard_github_connect = () => ({ verdict: 'ok', stored: true, login: 'notes-family', token_kind: 'fine_grained', expires_at: '2027-11-22T00:00:00Z' });
        let connected = '';
        const m = await rig.mount(<GithubSheet t={en} onClose={() => {}} onConnected={(l) => (connected = l)} />);
        await rig.type(btn(m.container, 'github-token'), 'github_pat_1');
        await rig.click(btn(m.container, 'github-connect'));
        expect(inputOf('wizard_github_connect')).toEqual({ token: 'github_pat_1' });
        expect(connected).toBe('notes-family');
        expect(tid(m.container, 'github-connected')?.textContent).toBe('✓ Connected as notes-family');
        expect(m.container.textContent).toContain(en('pub.accounts.github.kept'));
        // A key that stops working says when.
        expect(tid(m.container, 'github-expires')?.textContent).toContain('2027');
        expect(m.container.textContent).not.toContain('github_pat_1');
    });

    it('a key that cannot do the job is named in plain words and never kept', async () => {
        handlers.wizard_github_connect = () => ({ verdict: 'missing_permission', stored: false, missing: ['public_repo'] });
        let connected = false;
        const m = await rig.mount(<GithubSheet t={en} onClose={() => {}} onConnected={() => (connected = true)} />);
        await rig.type(btn(m.container, 'github-token'), 'ghp_short');
        await rig.click(btn(m.container, 'github-connect'));
        const v = tid(m.container, 'github-verdict')!;
        expect(v.getAttribute('data-verdict')).toBe('missing_permission');
        expect(v.textContent).toBe(
            en('pub.accounts.github.verdict.missing_permission').replace('{list}', en('pub.accounts.github.perm.public_repo')),
        );
        expect(connected).toBe(false);
        expect(tid(m.container, 'github-connected')).toBeNull();
        expect((btn(m.container, 'github-token') as unknown as { value: string }).value).toBe('');
        for (const verdict of ['invalid', 'rate_limited']) {
            handlers.wizard_github_connect = () => ({ verdict, stored: false });
            await rig.type(btn(m.container, 'github-token'), 'x');
            await rig.click(btn(m.container, 'github-connect'));
            expect(tid(m.container, 'github-verdict')?.textContent).toBe(en(`pub.accounts.github.verdict.${verdict}`));
        }
    });

    it('connected: Disconnect forgets the key and says the relays keep theirs', async () => {
        handlers.wizard_github_disconnect = () => null;
        let gone = false;
        const m = await rig.mount(
            <GithubSheet t={en} github={{ connected: true, login: 'notes-family' }} onClose={() => {}} onConnected={() => {}} onDisconnected={() => (gone = true)} />,
        );
        expect(tid(m.container, 'github-disconnect-line')?.textContent).toBe(en('pub.accounts.github.disconnect.line'));
        await rig.click(btn(m.container, 'github-disconnect'));
        expect(cmds()).toContain('wizard_github_disconnect');
        expect(gone).toBe(true);
    });

    it('connected: «Use a new key» takes a new key without disconnecting, from either caller', async () => {
        handlers.wizard_github_connect = () => ({ verdict: 'ok', stored: true, login: 'notes-family', token_kind: 'fine_grained' });
        // From a relay switch: no Disconnect, but a new key all the same.
        const m = await rig.mount(<GithubSheet t={en} github={{ connected: true, login: 'notes-family' }} onClose={() => {}} onConnected={() => {}} />);
        expect(btn(m.container, 'github-disconnect')).toBeNull();
        expect(btn(m.container, 'github-new-key')?.textContent).toBe(en('pub.accounts.github.new_key'));
        await rig.click(btn(m.container, 'github-new-key'));
        expect(btn(m.container, 'github-signup')).toBeNull();
        expect(btn(m.container, 'github-token-page')).toBeTruthy();
        await rig.type(btn(m.container, 'github-token'), 'github_pat_2');
        await rig.click(btn(m.container, 'github-connect'));
        expect(inputOf('wizard_github_connect')).toEqual({ token: 'github_pat_2' });
        expect(cmds()).not.toContain('wizard_github_disconnect');
        expect(tid(m.container, 'github-connected')).toBeTruthy();
    });
});

describe('the relay switches', () => {
    it('two more rows after the three: free, each naming the account it needs', async () => {
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={NONE} />);
        expect(tid(m.container, 'addon-gittag-cost')?.textContent).toBe('Free · needs GitHub');
        // No standby address yet: DNS, which carries only that, says so too.
        expect(tid(m.container, 'addon-dnsnote-cost')?.textContent).toBe(
            `${en('pub.addons.dnsnote.cost')} · needs Cloudflare · ${en('pub.addons.needs.standby')}`,
        );
        // DNS says what it carries, and for whom, in its one line.
        expect(tid(m.container, 'addon-dnsnote')?.textContent).toContain(en('pub.addons.dnsnote.line'));
        expect(EN['pub.addons.dnsnote.line']).toMatch(/only the standby address/);
        expect(EN['pub.addons.dnsnote.line']).toMatch(/one by one/);
        expect(ADDON_ORDER.slice(-2)).toEqual(['gittag', 'dnsnote']);
    });

    it('GitHub, not connected: the GitHub sheet; once connected the switch makes the repository', async () => {
        handlers.wizard_github_connect = () => ({ verdict: 'ok', stored: true, login: 'notes-family' });
        handlers.wizard_addon_gittag_on = () => row('gittag', 'ready', { last_ok_at_unix: now(), people_before: 0 });
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={NONE} />);
        await rig.click(btn(m.container, 'addon-gittag-toggle'));
        expect(tid(m.container, 'github-sheet')).toBeTruthy();
        expect(cmds()).not.toContain('wizard_addon_gittag_on');
        await rig.type(btn(m.container, 'github-token'), 'github_pat_2');
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now() })];
        await rig.click(btn(m.container, 'github-connect'));
        expect(tid(m.container, 'github-sheet')).toBeNull();
        expect(inputOf('wizard_addon_gittag_on')).toEqual({ operator_id: 1 });
        expect(tid(m.container, 'addon-gittag-status')?.textContent).toBe(en('pub.addons.state.on'));
        expect(tid(m.container, 'addon-gittag-note')?.getAttribute('data-note')).toBe('updated');
        // Nobody had a file: nothing to say about new files.
        expect(tid(m.container, 'addon-gittag-new-files')).toBeNull();
    });

    it('people who already had a file are told once, with «New files for everyone»', async () => {
        handlers.wizard_addon_dnsnote_on = () => row('dnsnote', 'ready', { last_ok_at_unix: now(), people_before: 2 });
        let opened = 0;
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} onNewFiles={() => opened++} />);
        ledger = [row('dnsnote', 'ready', { last_ok_at_unix: now(), people_before: 2 })];
        await rig.click(btn(m.container, 'addon-dnsnote-toggle'));
        expect(inputOf('wizard_addon_dnsnote_on')).toEqual({ operator_id: 1 });
        const n = tid(m.container, 'addon-dnsnote-new-files')!;
        expect(n.textContent).toContain(en('pub.addons.dnsnote.new_files'));
        await rig.click(btn(m.container, 'addon-dnsnote-new-files'));
        expect(opened).toBe(1);
        expect(btn(m.container, 'addon-dnsnote-new-files')?.textContent).toBe(en('pub.refile.menu'));
    });

    it('a page opened later still says people need new files (read from the row)', async () => {
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now(), people_before: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} onNewFiles={() => {}} />);
        expect(tid(m.container, 'addon-gittag-new-files')?.textContent).toContain(en('pub.addons.gittag.new_files'));
        // Once everyone has a new file the row says nothing more.
        await rig.unmountAll();
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now(), people_before: 0 })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} onNewFiles={() => {}} />);
        expect(tid(m2.container, 'addon-gittag-new-files')).toBeNull();
    });

    it('with a file for everyone: the notes do not reach it, and new files go person by person', async () => {
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now(), people_before: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} everyoneFile />);
        expect(tid(m.container, 'addon-gittag-not-everyone')?.textContent).toBe(en('pub.addons.notes.not_everyone'));
        expect(tid(m.container, 'addon-gittag-new-files')?.textContent).toContain(en('pub.addons.notes.new_files_each'));
        expect(btn(m.container, 'addon-gittag-new-files')).toBeNull();
    });

    it('DNS without a standby address says it needs one', async () => {
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-dnsnote-cost')?.textContent).toContain(en('pub.addons.needs.standby'));
        await rig.unmountAll();
        ledger = [row('standby', 'ready', {})];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-dnsnote-cost')?.textContent).not.toContain(en('pub.addons.needs.standby'));
    });

    it('a key GitHub refused is not «will try again»: it says so and offers a new key', async () => {
        // The word the wizard really keeps on the row (S-6), never a
        // wizard error code.
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now() - 86400, last_try_at_unix: now() - 60, last_error: 'missing_permission' })];
        handlers.wizard_github_account = () => GH;
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const note = tid(m.container, 'addon-gittag-note')!;
        expect(note.getAttribute('data-note')).toBe('act');
        expect(note.textContent).toContain(en('pub.addons.err.E_GITTAG_REFUSED'));
        await rig.click(btn(m.container, 'addon-gittag-fix-key'));
        expect(tid(m.container, 'github-sheet')).toBeTruthy();
        // The new-key mode: the key steps and field, not the account step.
        expect(btn(m.container, 'github-token')).toBeTruthy();
        expect(btn(m.container, 'github-signup')).toBeNull();
    });

    it('a switch GitHub refused for a permission names it and opens the sheet for a new key', async () => {
        handlers.wizard_addon_gittag_on = () => {
            throw 'E_GITTAG_REFUSED: missing_permission: Administration, Contents';
        };
        handlers.wizard_github_account = () => GH;
        handlers.wizard_list_operators = () => [];
        handlers.wizard_addon_cdn_account = () => ({ connected: true, zone: 'example.com' });
        handlers.wizard_google_account = () => ({ connected: false });
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        await rig.click(btn(m.container, 'addon-gittag-toggle'));
        const failed = tid(m.container, 'addon-gittag-failed')!;
        expect(failed.textContent).toContain(
            en('pub.accounts.github.verdict.missing_permission').replace('{list}', 'Administration, Contents'),
        );
        expect(tid(m.container, 'github-sheet')).toBeTruthy();
        expect(btn(m.container, 'github-signup')).toBeNull();
    });

    it('DNS, Cloudflare not connected: the Cloudflare sheet, then the DNS switch (not the Cloudflare way in)', async () => {
        handlers.wizard_addon_cdn_connect = () => ({ zones: ['example.com'], zone: 'example.com', verdict: 'ok', stored: true });
        handlers.wizard_addon_dnsnote_on = () => row('dnsnote', 'ready', { last_ok_at_unix: now() });
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={NONE} />);
        await rig.click(btn(m.container, 'addon-dnsnote-toggle'));
        expect(tid(m.container, 'cloudflare-sheet')).toBeTruthy();
        await rig.type(btn(m.container, 'cloudflare-token'), 'cf');
        await rig.click(btn(m.container, 'cloudflare-connect'));
        expect(cmds()).toContain('wizard_addon_dnsnote_on');
        expect(cmds()).not.toContain('wizard_addon_cdn_build');
    });

    it('a write that failed is a calm line; the switch stays on', async () => {
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now() - 86400, last_try_at_unix: now() - 60, last_error: 'network' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-status')?.textContent).toBe(en('pub.addons.state.on'));
        const note = tid(m.container, 'addon-gittag-note')!;
        expect(note.getAttribute('data-note')).toBe('retry');
        expect(note.textContent).toBe(en('pub.addons.gittag.retry'));
        expect(tid(m.container, 'addon-gittag-failed')).toBeNull();
        expect(btn(m.container, 'addon-gittag-toggle')?.getAttribute('aria-checked')).toBe('true');
    });

    it('the last write that went through is said in the reader\'s words', async () => {
        ledger = [row('dnsnote', 'ready', { last_ok_at_unix: now() - 2 * 3600, last_try_at_unix: now() - 2 * 3600, last_error: '' })];
        const m = await rig.mount(<AddonsSection t={fa} operatorId={1} accounts={BOTH} />);
        const note = tid(m.container, 'addon-dnsnote-note')!;
        expect(note.textContent).toContain('آخرین به‌روزرسانی');
        expect(note.textContent).not.toMatch(/[0-9]/);
    });

    it('turning GitHub off says the repository stays, and the shell is asked to remove it', async () => {
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now(), repo: 'k3j9q2mxw7aa' })];
        handlers.wizard_addon_remove = () => ({ addon_id: 21, removed: true, still_billing: [], by_hand: ['github_repository'], warnings: [] });
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        await rig.click(btn(m.container, 'addon-gittag-toggle'));
        expect(tid(m.container, 'confirm-body')?.textContent).toBe(en('pub.addons.gittag.off'));
        ledger = [];
        await rig.click(btn(m.container, 'confirm-yes'));
        expect(cmds()).toContain('wizard_addon_remove');
        expect(tid(m.container, 'addon-gittag-billing')?.textContent).toBe(
            en('pub.addons.gittag.repo_left').replace('{name}', 'k3j9q2mxw7aa'),
        );
        expect(tid(m.container, 'addon-gittag')?.getAttribute('data-state')).toBe('off');
    });

    it('a shell with the GitHub account gone opens the sheet again', async () => {
        handlers.wizard_addon_gittag_on = () => {
            throw 'E_GITHUB_NO_ACCOUNT: GitHub is not connected';
        };
        handlers.wizard_github_account = () => ({ connected: false });
        handlers.wizard_list_operators = () => [];
        handlers.wizard_addon_cdn_account = () => ({ connected: true, zone: 'example.com' });
        handlers.wizard_google_account = () => ({ connected: false });
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        await rig.click(btn(m.container, 'addon-gittag-toggle'));
        expect(tid(m.container, 'github-sheet')).toBeTruthy();
    });
});

describe('a note switch says whether its last note was real or filler (LAD-6)', () => {
    const REASONS = ['no_signed_pack', 'signed_pack_changed', 'pack_expired', 'pack_too_big', 'sign_failed', 'document_expired', 'no_document'];
    const ok = () => ({ last_ok_at_unix: now() - 60, last_try_at_unix: now() - 60, last_error: '' });

    it('GitHub, a real note: says so, and nothing in amber', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, filler_reason: '', people_behind: 0 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const c = tid(m.container, 'addon-gittag-carries')!;
        expect(c.getAttribute('data-carries')).toBe('real');
        expect(c.textContent).toBe(en('pub.addons.gittag.real'));
        expect(tid(m.container, 'addon-gittag-behind')).toBeNull();
    });

    it('GitHub, a real note with people behind: how many need a new file (B7)', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, filler_reason: '', people_behind: 3 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-behind')?.textContent).toBe(en('pub.addons.notes.behind').replace('{n}', '3'));
        await rig.unmountAll();
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, filler_reason: '', people_behind: 1 })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-behind')?.textContent).toBe(en('pub.addons.notes.behind.one'));
    });

    it('GitHub, filler: one plain sentence for each of the seven reasons', async () => {
        for (const r of REASONS) {
            expect(EN[`pub.addons.gittag.filler.${r}`], r).toBeTruthy();
            ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: r, sign_code: r === 'sign_failed' ? 'io' : '', people_behind: 2 })];
            const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
            const c = tid(m.container, 'addon-gittag-carries')!;
            expect(c.getAttribute('data-carries'), r).toBe('filler');
            expect(c.getAttribute('data-reason'), r).toBe(r);
            expect(c.textContent, r).toContain(en(`pub.addons.gittag.filler.${r}`));
            // People behind is said only beside a real note.
            expect(tid(m.container, 'addon-gittag-behind'), r).toBeNull();
            // The helper's code shows only under sign_failed, as a code.
            expect(tid(m.container, 'addon-gittag-sign-code')?.textContent ?? null, r).toBe(r === 'sign_failed' ? 'io' : null);
            await rig.unmountAll();
        }
        // Seven different sentences: no two reasons read the same.
        expect(new Set(REASONS.map((r) => EN[`pub.addons.gittag.filler.${r}`])).size).toBe(REASONS.length);
    });

    it('GitHub, filler from an older build (no reason on the row): filler, no guess', async () => {
        ledger = [row('gittag', 'ready', { ...ok() })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const c = tid(m.container, 'addon-gittag-carries')!;
        expect(c.getAttribute('data-carries')).toBe('filler');
        expect(c.textContent).toBe(en('pub.addons.gittag.filler.unknown'));
        await rig.unmountAll();
        // A word this build does not know is not shown raw.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'some_new_word' })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-carries')?.textContent).toBe(en('pub.addons.gittag.filler.unknown'));
    });

    it('DNS: nothing to send until the switch to the standby; then it carries the standby address', async () => {
        ledger = [row('dnsnote', 'ready', { ...ok(), revealed: false, filler_reason: '', people_behind: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const c = tid(m.container, 'addon-dnsnote-carries')!;
        expect(c.getAttribute('data-carries')).toBe('filler');
        expect(c.textContent).toBe(en('pub.addons.dnsnote.nothing_yet'));
        expect(tid(m.container, 'addon-dnsnote-behind')).toBeNull();
        await rig.unmountAll();
        ledger = [row('dnsnote', 'ready', { ...ok(), revealed: true, filler_reason: '', people_behind: 2 })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-dnsnote-carries')?.getAttribute('data-carries')).toBe('real');
        expect(tid(m2.container, 'addon-dnsnote-carries')?.textContent).toContain(en('pub.addons.dnsnote.real'));
        expect(tid(m2.container, 'addon-dnsnote-behind')?.textContent).toBe(en('pub.addons.notes.behind').replace('{n}', '2'));
    });

    it('nothing is said before the first write went through', async () => {
        ledger = [row('gittag', 'ready', { last_ok_at_unix: 0, last_try_at_unix: now(), last_error: 'network' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-carries')).toBeNull();
    });

    it('GitHub, filler full note but the standby key went out in the tag: not «empty»', async () => {
        for (const r of ['pack_expired', 'sign_failed', 'no_document']) {
            ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, revealed: true, filler_reason: r, sign_code: r === 'sign_failed' ? 'io' : '', people_behind: 2 })];
            const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
            const c = tid(m.container, 'addon-gittag-carries')!;
            expect(c.getAttribute('data-carries'), r).toBe('key_only');
            // The cause stays on the row for whoever looks.
            expect(c.getAttribute('data-reason'), r).toBe(r);
            expect(c.textContent, r).toContain(en('pub.addons.gittag.key_only'));
            expect(c.textContent, r).not.toContain(en(`pub.addons.gittag.filler.${r}`));
            // The key is real for the people who can open it: B7 is said.
            expect(tid(m.container, 'addon-gittag-behind')?.textContent, r).toBe(en('pub.addons.notes.behind').replace('{n}', '2'));
            await rig.unmountAll();
        }
        expect(FA['pub.addons.gittag.key_only']).toBeTruthy();
    });

    it('GitHub, the bundled helper cannot sign: «update the app», not «Daal will try again» (B5)', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'sign_failed', sign_code: 'helper_too_old' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const c = tid(m.container, 'addon-gittag-carries')!;
        expect(c.getAttribute('data-carries')).toBe('filler');
        expect(c.getAttribute('data-reason')).toBe('sign_failed');
        expect(c.textContent).toContain(en('pub.addons.gittag.filler.unknown'));
        expect(c.textContent).not.toContain(en('pub.addons.gittag.filler.sign_failed'));
        expect(tid(m.container, 'addon-gittag-too-old')?.textContent).toBe(en('pub.addons.err.E_DEPLOY_TOO_OLD'));
        expect(tid(m.container, 'addon-gittag-sign-code')?.textContent).toBe('helper_too_old');
        await rig.unmountAll();
        // With the key out through the tag: the key line, and still the update line.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, revealed: true, filler_reason: 'sign_failed', sign_code: 'helper_too_old' })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-carries')?.getAttribute('data-carries')).toBe('key_only');
        expect(tid(m2.container, 'addon-gittag-too-old')?.textContent).toBe(en('pub.addons.err.E_DEPLOY_TOO_OLD'));
        await rig.unmountAll();
        // Any other code is the retry sentence, with no update line.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'sign_failed', sign_code: 'io' })];
        const m3 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m3.container, 'addon-gittag-carries')?.textContent).toContain(en('pub.addons.gittag.filler.sign_failed'));
        expect(tid(m3.container, 'addon-gittag-too-old')).toBeNull();
    });

    it('the code word sits on the reading side, beside its sentence', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'sign_failed', sign_code: 'io' })];
        const m = await rig.mount(<AddonsSection t={fa} operatorId={1} accounts={BOTH} />);
        const code = tid(m.container, 'addon-gittag-sign-code')!;
        expect(code.getAttribute('dir')).toBe('ltr');
        expect(code.style.justifySelf).toBe('start');
    });

    it('GitHub, a note too old for any phone to find is not called real', async () => {
        const old = now() - 15 * 24 * 3600;
        ledger = [row('gittag', 'ready', { last_ok_at_unix: old, last_try_at_unix: old, last_error: '', carried_document: true, filler_reason: '', people_behind: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-carries')).toBeNull();
        expect(tid(m.container, 'addon-gittag-behind')).toBeNull();
        // The age of the last write is still said.
        expect(tid(m.container, 'addon-gittag-note')?.getAttribute('data-note')).toBe('updated');
        await rig.unmountAll();
        const recent = now() - 13 * 24 * 3600;
        ledger = [row('gittag', 'ready', { last_ok_at_unix: recent, last_try_at_unix: recent, last_error: '', carried_document: true, filler_reason: '' })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-carries')?.getAttribute('data-carries')).toBe('real');
    });

    it('the count is in Persian digits for a Persian reader', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, people_behind: 3 })];
        const m = await rig.mount(<AddonsSection t={fa} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-behind')?.textContent).not.toMatch(/[0-9]/);
    });
});

describe('the plumbing', () => {
    it('each switch needs its account, and turns on with one call', async () => {
        expect(addonNeed('gittag', NONE)).toBe('github');
        expect(addonNeed('dnsnote', NONE)).toBe('cloudflare');
        expect(addonNeed('dnsnote', { ...NONE, cloudflare: { connected: true, zone: '' } })).toBe('cloudflare');
        expect(addonNeed('gittag', BOTH)).toBe('ready');
        expect(addonNeed('dnsnote', BOTH)).toBe('ready');
        handlers.wizard_addon_gittag_on = () => row('gittag', 'ready');
        handlers.wizard_addon_dnsnote_on = () => row('dnsnote', 'ready');
        await runAddon('gittag', 4, BOTH);
        await runAddon('dnsnote', 4, BOTH);
        expect(inputOf('wizard_addon_gittag_on')).toEqual({ operator_id: 4 });
        expect(inputOf('wizard_addon_dnsnote_on')).toEqual({ operator_id: 4 });
    });

    it('the app-open notes pass runs again on a later open once its floor has passed', () => {
        handlers.wizard_notes_tick = () => ({});
        const t0 = 5_000_000_000_000;
        const ticks = () => cmds().filter((c) => c === 'wizard_notes_tick').length;
        notesTickOnce(t0);
        notesTickOnce(t0 + 60_000);
        expect(ticks()).toBe(1);
        notesTickOnce(t0 + NOTES_TICK_EVERY_MS - 1);
        expect(ticks()).toBe(1);
        notesTickOnce(t0 + NOTES_TICK_EVERY_MS);
        expect(ticks()).toBe(2);
    });

    it('the app-open notes pass runs again after the wizard\'s own 10 minutes, not a day (S-13)', () => {
        expect(NOTES_TICK_EVERY_MS).toBeLessThanOrEqual(10 * 60 * 1000);
    });

    it('a pass that wrote a note makes the rows read again (S-13)', async () => {
        const { onNotesWritten } = await import('./wizardAddons');
        let heard = 0;
        const off = onNotesWritten(() => heard++);
        handlers.wizard_notes_tick = () => ({ written: 1, failed: 0 });
        notesTickOnce(9_000_000_000_000);
        await rig.settle();
        expect(heard).toBe(1);
        handlers.wizard_notes_tick = () => ({ written: 0, failed: 0 });
        notesTickOnce(9_000_000_000_000 + NOTES_TICK_EVERY_MS);
        await rig.settle();
        expect(heard).toBe(1);
        off();
        // And the section reads its rows again when it hears it.
        ledger = [row('gittag', 'ready', { last_ok_at_unix: now() - 60, last_try_at_unix: now() - 60, last_error: 'network' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const lists = () => cmds().filter((c) => c === 'wizard_addons_list').length;
        const before = lists();
        handlers.wizard_notes_tick = () => ({ written: 2, failed: 0 });
        notesTickOnce(9_000_000_000_000 + 3 * NOTES_TICK_EVERY_MS);
        await rig.settle();
        expect(lists()).toBeGreaterThan(before);
        await m.unmount();
    });


    it('a note switch that is on makes «New files for everyone» worth offering', () => {
        expect(hasStandby([row('gittag', 'ready')])).toBe(true);
        expect(hasStandby([row('dnsnote', 'building')])).toBe(false);
        expect(hasStandby([])).toBe(false);
    });

    it('the GitHub account is read with the others', async () => {
        handlers.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
        handlers.wizard_addon_cdn_account = () => ({ connected: false, zone: '' });
        handlers.wizard_google_account = () => ({ connected: false });
        handlers.wizard_github_account = () => ({ ...GH, extra: ['repo'], expires_at: '2027-01-01T00:00:00Z' });
        const { readAccounts } = await import('./accounts');
        const a = await readAccounts();
        expect(a.github).toEqual({ connected: true, login: 'notes-family', extra: ['repo'], expiresAt: '2027-01-01T00:00:00Z' });
        handlers.wizard_github_account = () => {
            throw 'unknown command';
        };
        expect((await readAccounts()).github?.connected).toBe(false);
    });

    it('the Persian names GitHub and DNS as they are, and says nothing narrated', () => {
        for (const k of Object.keys(EN).filter((k) => /^pub\.(accounts\.github|addons\.(gittag|dnsnote))\./.test(k))) {
            expect(FA[k], k).toBeTruthy();
            expect(FA[k], k).not.toMatch(/بزنید|[0-9]|[يك]/);
        }
        expect(FA['pub.addons.gittag.title']).toBe('به‌روزرسانی از راه GitHub');
        expect(FA['pub.accounts.github.key']).toBe('کلید دسترسی');
    });
});

describe('the row tells the truth after a failure, and names the step (S-6, S-7, S-11, S-18, S-22)', () => {
    const ok = () => ({ last_ok_at_unix: now() - 60, last_try_at_unix: now() - 60, last_error: '' });
    const failedNow = (word: string) => ({ last_ok_at_unix: now() - 86400, last_try_at_unix: now() - 60, last_error: word });

    it('the words the wizard keeps on the row are mapped; e_gittag_refused is not one of them', async () => {
        const cases: [string, AddonRow['kind'], string, boolean][] = [
            ['invalid_token', 'gittag', 'pub.addons.err.E_GITTAG_REFUSED', true],
            ['missing_permission', 'gittag', 'pub.addons.err.E_GITTAG_REFUSED', true],
            ['repo_unseen', 'gittag', 'pub.addons.err.E_GITTAG_REFUSED', true],
            ['other_account', 'gittag', 'pub.addons.err.E_GITTAG_REFUSED', true],
            ['repo_private', 'gittag', 'pub.addons.gittag.err.repo_private', false],
            ['repo_archived', 'gittag', 'pub.addons.gittag.err.repo_archived', false],
            ['repo_not_ours', 'gittag', 'pub.addons.gittag.err.repo_not_ours', false],
            ['e_github_no_account', 'gittag', 'pub.addons.err.E_GITHUB_NO_ACCOUNT', true],
            ['helper_too_old', 'gittag', 'pub.addons.err.E_DEPLOY_TOO_OLD', false],
            ['not_authorised', 'dnsnote', 'pub.addons.err.E_DNSNOTE_REFUSED', true],
            ['zone_not_found', 'dnsnote', 'pub.addons.err.E_DNSNOTE_REFUSED', true],
            ['name_taken', 'dnsnote', 'pub.addons.err.E_DNSNOTE_REFUSED', true],
            ['e_cdn_no_token', 'dnsnote', 'pub.addons.err.E_CDN_NO_TOKEN', true],
        ];
        for (const [word, kind, key, button] of cases) {
            ledger = [row(kind, 'ready', failedNow(word))];
            const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
            const note = tid(m.container, `addon-${kind}-note`)!;
            expect(note.getAttribute('data-note'), word).toBe('act');
            expect(note.textContent, word).toContain(en(key));
            expect(!!btn(m.container, `addon-${kind}-fix-key`), word).toBe(button);
            await rig.unmountAll();
        }
        // A passing word stays the calm retry line.
        for (const word of ['network', 'github', 'rate_limited', 'exit_7', 'everyone_refused']) {
            ledger = [row('gittag', 'ready', failedNow(word))];
            const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
            expect(tid(m.container, 'addon-gittag-note')?.getAttribute('data-note'), word).toBe('retry');
            await rig.unmountAll();
        }
    });

    it('a failed last write does not claim phones learn the latest file (S-7)', async () => {
        ledger = [row('gittag', 'ready', { ...failedNow('network'), carried_document: true, filler_reason: '', people_behind: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-note')?.getAttribute('data-note')).toBe('retry');
        expect(tid(m.container, 'addon-gittag-carries')).toBeNull();
        expect(m.container.textContent).not.toContain(en('pub.addons.gittag.real'));
    });

    it('a note whose last signing failed does not claim phones learn the latest file (REV2-5)', async () => {
        // An address move on a relay with no refresh address whose note
        // could not be signed: the write went through, with the old pack.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, filler_reason: '', sign_code: 'sign_failed', people_behind: 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-carries')).toBeNull();
        expect(m.container.textContent).not.toContain(en('pub.addons.gittag.real'));
    });

    it('pack_missing: a true sentence with the next step, never «Daal will try again» (L9, S-11)', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'sign_failed', sign_code: 'pack_missing' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        const c = tid(m.container, 'addon-gittag-carries')!;
        expect(c.textContent).not.toContain(en('pub.addons.gittag.filler.sign_failed'));
        expect(tid(m.container, 'addon-gittag-next')?.textContent).toBe(en('pub.addons.gittag.pack_missing'));
        expect(EN['pub.addons.gittag.pack_missing']).not.toMatch(/try again|by itself/i);
        await rig.unmountAll();
        // Also when an older document still names the pack (signed_pack_changed).
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'signed_pack_changed', sign_code: 'pack_missing' })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-next')?.textContent).toBe(en('pub.addons.gittag.pack_missing'));
    });

    it('pack_too_big names the download address; key_only shows the same steps (S-22)', async () => {
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'pack_too_big', sign_code: 'pack_too_big' })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-next')?.textContent).toBe(en('pub.addons.gittag.next.pack_too_big'));
        await rig.unmountAll();
        for (const [reason, code, key] of [
            ['pack_too_big', 'pack_too_big', 'pub.addons.gittag.next.pack_too_big'],
            ['sign_failed', 'pack_missing', 'pub.addons.gittag.pack_missing'],
        ]) {
            ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, revealed: true, filler_reason: reason, sign_code: code })];
            const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
            expect(tid(m2.container, 'addon-gittag-carries')?.getAttribute('data-carries'), code).toBe('key_only');
            expect(tid(m2.container, 'addon-gittag-next')?.textContent, code).toBe(en(key));
            await rig.unmountAll();
        }
        // Other reasons get no invented step.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: false, filler_reason: 'sign_failed', sign_code: 'io' })];
        const m3 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m3.container, 'addon-gittag-next')).toBeNull();
    });

    it('readability is the note week, for GitHub and DNS (S-18)', async () => {
        const week = Math.floor(now() / 604800);
        // Written 3 days ago but stamped two weeks back: no phone finds it.
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, epoch: week - 2 })];
        const m = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m.container, 'addon-gittag-carries')).toBeNull();
        await rig.unmountAll();
        ledger = [row('gittag', 'ready', { ...ok(), carried_document: true, epoch: week - 1 })];
        const m2 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m2.container, 'addon-gittag-carries')?.getAttribute('data-carries')).toBe('real');
        await rig.unmountAll();
        // DNS had no age test at all.
        const old = now() - 15 * 86400;
        ledger = [row('dnsnote', 'ready', { last_ok_at_unix: old, last_try_at_unix: old, last_error: '', revealed: true })];
        const m3 = await rig.mount(<AddonsSection t={en} operatorId={1} accounts={BOTH} />);
        expect(tid(m3.container, 'addon-dnsnote-carries')).toBeNull();
    });
});
