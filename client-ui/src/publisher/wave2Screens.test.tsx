// Wave 2, lane 2C: the screens a build safe to hand over needs.
//   - one layout for check words, seven letters in both languages (CheckWords)
//   - the send sheet's check-words line (UX-28)
//   - the relay page: "Not backed up" for a live relay (SD-3), the
//     words shown again once with "Your check words changed"
//     (WORDS-mismatch), the plain key file only with developer tools (PB-21)
//   - the key-store card: Restart and Retry, no dead-end backup button (2C-R2)
//   - the setup-done screen: the words from one place, a backup line (SD-3)
// The relay page is mounted against a mocked shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import en from '../i18n/d2/d2-extra.en.json';
import legacyEn from '../i18n/en.json';
import wizardSource from './PublisherWizard.tsx?raw';
import trustSource from '../components/TrustPrompt.tsx?raw';

const answer: { fn: (cmd: string, args?: Record<string, unknown>) => Promise<unknown> } = {
    fn: () => new Promise(() => {}),
};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => answer.fn(cmd, args),
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const EN = { ...(legacyEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? `MISSING:${k}`;
const noop = () => {};

const React = await import('react');
const { default: CheckWords, checkWordsComplete, wordColumns } = await import('../components/CheckWords');
const { SendSheet } = await import('./ui');
const { harnessBackupApi } = await import('./backupHarness');
const { setDeveloperMode } = await import('../lib/devMode');
const { checkWordsSeen, markCheckWordsSeen } = await import('../lib/checkWordsSeen');

const LONG_EN = 'wingtip workout wrapper yawning';
const LONG_FA = 'هنرستان هواپیما هواشناس یوزپلنگ';
const WORDS = { hex: 'ab'.repeat(32), en_words: 'flow mighty thrifty picnic', fa_words: 'جهش سفید ملات عطر' };

const store = new Map<string, string>();
let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
beforeEach(() => {
    store.clear();
    vi.stubGlobal('localStorage', {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: (k: string) => void store.delete(k),
    });
    setDeveloperMode(false);
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
    setDeveloperMode(false);
    vi.unstubAllGlobals();
});

const OP = {
    id: 7,
    status: 'provisioned',
    provider: 'hetzner',
    region: 'fsn1',
    server_type: 'cx22',
    publisher_pub_hex: '07'.repeat(32),
    created_at_unix: 1,
    nickname: 'Bahar',
    public_ip: '203.0.113.7',
    public_ipv6: '',
    server_id: '9',
    helper_ip: '198.51.100.2',
    last_provisioned_at_unix: 1,
    decommissioned_at_unix: 0,
    has_signed_sbp: true,
    signed_sbp_at_unix: 1,
    live_recipient_count: 2,
    total_recipient_count: 2,
    floating_ip_id: '',
    can_reserve_address: true,
    toolbox_profile: 'default',
    served_families: [],
    people_needing_renewal: 0,
};

function shell(over: Record<string, () => Promise<unknown>> = {}) {
    answer.fn = (cmd) => {
        if (over[cmd]) return over[cmd]();
        switch (cmd) {
            case 'wizard_list_operators':
                return Promise.resolve([OP]);
            case 'wizard_freshness_status':
                return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
            case 'wizard_addons_list':
                return Promise.resolve([]);
            case 'wizard_publisher_check_words':
                return Promise.resolve(WORDS);
            default:
                return new Promise(() => {});
        }
    };
}

const words = (root: FakeNode, lang: 'en' | 'fa') => {
    const set = byAttr(root, 'data-word-set', lang);
    return set ? all(set, (n) => n.nodeType === 1 && n.getAttribute('data-check-word') !== null).map((n) => n.textContent) : [];
};

describe('check words, one layout (CheckWords)', () => {
    it('both sets of four, the page language first, each in its own direction', async () => {
        const m = await rig.mount(<CheckWords en={LONG_EN} fa={LONG_FA} locale="fa" labelEn="en" labelFa="fa" />);
        expect(words(m.container, 'en')).toEqual(LONG_EN.split(' '));
        expect(words(m.container, 'fa')).toEqual(LONG_FA.split(' '));
        const fa = byAttr(m.container, 'data-word-set', 'fa')!;
        const enSet = byAttr(m.container, 'data-word-set', 'en')!;
        expect(fa.getAttribute('dir')).toBe('rtl');
        expect(enSet.getAttribute('dir')).toBe('ltr');
        const text = m.container.textContent ?? '';
        expect(text.indexOf('هنرستان')).toBeLessThan(text.indexOf('wingtip'));
        await m.unmount();
        const e = await rig.mount(<CheckWords en={LONG_EN} fa={LONG_FA} locale="en" labelEn="en" labelFa="fa" />);
        const t2 = e.container.textContent ?? '';
        expect(t2.indexOf('wingtip')).toBeLessThan(t2.indexOf('هنرستان'));
    });

    it('seven letters fit whole: a cell is never narrower than its word, never cut, never ellipsed', async () => {
        for (const w of [...LONG_EN.split(' '), ...LONG_FA.split(' ')]) expect([...w].length).toBe(7);
        const m = await rig.mount(<CheckWords en={LONG_EN} fa={LONG_FA} locale="en" labelEn="en" labelFa="fa" size="compact" />);
        for (const lang of ['en', 'fa'] as const) {
            const set = byAttr(m.container, 'data-word-set', lang)!;
            const css = (n: FakeNode) => JSON.stringify(n.style);
            expect(css(set)).toContain('minmax(max-content, 1fr)');
            const cells = all(set, (n) => n.nodeType === 1 && n.getAttribute('data-check-word') !== null);
            expect(cells).toHaveLength(4);
            for (const cell of cells) {
                expect(cell.style.whiteSpace ?? (cell.style as Record<string, string>)['white-space']).toBe('nowrap');
                expect(css(cell)).not.toMatch(/overflow|ellipsis/i);
            }
        }
        // Even rows: 4 across, 2 on a phone at either size (2C-R5).
        expect(wordColumns('large', true)).toBe(2);
        expect(wordColumns('large', false)).toBe(4);
        expect(wordColumns('compact', true)).toBe(2);
        expect(wordColumns('compact', false)).toBe(4);
    });

    it('a set is whole only with four words in each language', () => {
        expect(checkWordsComplete('flow mighty thrifty picnic', 'جهش سفید ملات عطر')).toBe(true);
        expect(checkWordsComplete('flow-mighty-thrifty-picnic', 'جهش-سفید-ملات-عطر')).toBe(true);
        expect(checkWordsComplete('flow mighty thrifty', 'جهش سفید ملات عطر')).toBe(false);
        expect(checkWordsComplete('', '')).toBe(false);
        expect(checkWordsComplete('a b c d e f g h', 'جهش سفید ملات عطر')).toBe(false);
    });
});

describe('the send sheet says which words their phone may ask about (UX-28)', () => {
    it('the line and both sets under the ways out', async () => {
        const ways = { share: noop, qr: noop, copy: noop, save: noop };
        const m = await rig.mount(<SendSheet t={t} name="Maman" ways={ways} onClose={noop} words={WORDS} />);
        const body = m.container.ownerDocument?.body ?? m.container;
        const line = byAttr(body, 'data-testid', 'send-words');
        expect(line).toBeTruthy();
        expect(line!.textContent).toContain(EN['pub.send.words']);
        expect(words(body, 'en')).toEqual(['flow', 'mighty', 'thrifty', 'picnic']);
        expect(words(body, 'fa')).toEqual(['جهش', 'سفید', 'ملات', 'عطر']);
    });
    it('no words from the shell: no line at all', async () => {
        const ways = { share: noop, qr: noop, copy: noop, save: noop };
        const m = await rig.mount(<SendSheet t={t} name="Maman" ways={ways} onClose={noop} words={null} />);
        const body = m.container.ownerDocument?.body ?? m.container;
        expect(byAttr(body, 'data-testid', 'send-words')).toBeNull();
    });
});

describe('the relay page', () => {
    async function page(backup = 'last', onBackup: (() => void) | undefined = noop) {
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(
            <Page t={t} operatorId={7} onBack={noop} onBackup={onBackup} backup={harnessBackupApi({ status: backup })} />,
        );
        await rig.settle(8);
        return m;
    }

    it('a live relay that was never backed up says so on opening, with one button (SD-3)', async () => {
        shell();
        markCheckWordsSeen(7);
        let opened = 0;
        const m = await page('never', () => opened++);
        const card = byAttr(m.container, 'data-testid', 'backup-card');
        expect(card).toBeTruthy();
        // The title is the state, the button the step (CALM-TEXT 2).
        expect(card!.textContent).toBe(`${EN['pub.backup.badge.never']}${EN['pub.backup.card.make']}`);
        await rig.click(byAttr(card!, 'data-button', 'backup'));
        expect(opened).toBe(1);
    });

    it('a current backup: no backup notice', async () => {
        shell();
        markCheckWordsSeen(7);
        const m = await page('last');
        expect(byAttr(m.container, 'data-testid', 'backup-card')).toBeNull();
    });

    it('a relay set up before the words changed shows them once, until "Got it" (WORDS-mismatch)', async () => {
        shell();
        expect(checkWordsSeen(7)).toBe(false);
        const m = await page('last');
        const card = byAttr(m.container, 'data-testid', 'check-words-changed');
        expect(card).toBeTruthy();
        expect(card!.textContent).toContain(EN['pub.words.changed.title']);
        // Title, the words and "OK": no line (CALM-TEXT).
        expect(card!.textContent).not.toContain('Use these from now on.');
        expect(words(card!, 'en')).toEqual(['flow', 'mighty', 'thrifty', 'picnic']);
        await rig.click(byAttr(card!, 'data-button', 'words-seen'));
        expect(byAttr(m.container, 'data-testid', 'check-words-changed')).toBeNull();
        expect(checkWordsSeen(7)).toBe(true);
        await m.unmount();
        const again = await page('last');
        expect(byAttr(again.container, 'data-testid', 'check-words-changed')).toBeNull();
    });

    it('the changed words come before "Not backed up", which follows on "Got it" (2C-R3)', async () => {
        shell();
        const m = await page('never', noop);
        expect(byAttr(m.container, 'data-testid', 'check-words-changed')).toBeTruthy();
        expect(byAttr(m.container, 'data-testid', 'backup-card')).toBeNull();
        await rig.click(byAttr(m.container, 'data-button', 'words-seen'));
        expect(byAttr(m.container, 'data-testid', 'backup-card')).toBeTruthy();
    });

    it('after a restore the relay page does not say the words changed (W-1)', async () => {
        const { wordsKnown } = await import('./RestorePage');
        const { restoreNoticeFixture } = await import('./backup');
        const r = { notice: restoreNoticeFixture() };
        expect(r.notice.relays.length).toBeGreaterThan(0);
        for (const rl of r.notice.relays) expect(checkWordsSeen(rl.id)).toBe(false);
        wordsKnown(r.notice);
        for (const rl of r.notice.relays) expect(checkWordsSeen(rl.id)).toBe(true);
        // The page of a restored relay (7 here) shows no words notice.
        wordsKnown({ ...r.notice, relays: [{ ...r.notice.relays[0], id: 7 }] });
        shell();
        const m = await page('last');
        expect(byAttr(m.container, 'data-testid', 'check-words-changed')).toBeNull();
    });

    it('a relay made on this build is marked when its row is made (2C-R4)', () => {
        expect(wizardSource).toMatch(/setOperatorId\(dbId\);\s*(\/\/[^\n]*\s*)*markCheckWordsSeen\(dbId\)/);
    });

    it('no words from the shell: no words notice, never words from elsewhere', async () => {
        shell({ wizard_publisher_check_words: () => Promise.reject('E_NO_KEY') });
        const m = await page('last');
        expect(byAttr(m.container, 'data-testid', 'check-words-changed')).toBeNull();
    });

    it('the plain key file is offered only with developer tools on (PB-21)', async () => {
        shell();
        markCheckWordsSeen(7);
        const m = await page('last');
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        expect(byAttr(m.container, 'data-button', 'recovery-key')).toBeNull();
        await React.act(async () => setDeveloperMode(true));
        await rig.settle(2);
        expect(byAttr(m.container, 'data-button', 'recovery-key')).toBeTruthy();
    });
});

describe('the key-store card (PB-21, 2C-R2)', () => {
    const BROKEN = {
        level: 'os_keystore',
        unlocked: true,
        ok: false,
        error: 'E_CUSTODY_IO: keystore unreachable',
        legacy_pending: false,
        legacy_aliases: [],
        passphrase_set: false,
    };
    const OPS = [{ ...OP }];

    it('developer tools off: Restart and Retry only, no dead-end backup button, no plain key export (2C-R2)', async () => {
        shell({ publisher_custody_status: () => Promise.resolve(BROKEN) });
        const { default: CustodyGate } = await import('./CustodyGate');
        const m = await rig.mount(
            <CustodyGate t={t} operators={OPS as never}>
                <div data-testid="inside" />
            </CustodyGate>,
        );
        await rig.settle(6);
        expect(byAttr(m.container, 'data-testid', 'inside')).toBeNull();
        expect(m.container.textContent).toContain(EN['pub.custody.broken.body']);
        expect(EN['pub.custody.broken.body']).not.toMatch(/backup/i);
        expect(m.container.textContent).not.toContain(EN['pub.custody.recovery.export']);
        expect(byAttr(m.container, 'data-button', 'custody-backup')).toBeNull();
    });

    it('developer tools on: the plain export is there too', async () => {
        setDeveloperMode(true);
        shell({ publisher_custody_status: () => Promise.resolve(BROKEN) });
        const { default: CustodyGate } = await import('./CustodyGate');
        const m = await rig.mount(
            <CustodyGate t={t} operators={OPS as never}>
                <div data-testid="inside" />
            </CustodyGate>,
        );
        await rig.settle(6);
        expect(m.container.textContent).toContain(EN['pub.custody.recovery.export']);
    });
});

describe('words come from one place', () => {
    it('the setup-done screen and the trust question use CheckWords and work out nothing', () => {
        for (const src of [wizardSource, trustSource]) {
            expect(src).toContain('<CheckWords');
            // No screen splits a key into words itself.
            expect(src).not.toMatch(/wordlist|-2048|crypto\.subtle|% ?16\b/i);
        }
        // A publisher who opens the app again gets the words from the shell.
        expect(wizardSource).toContain('Wizard.publisherCheckWords(resumeOperatorId)');
        // The done screen's backup line (SD-3).
        expect(wizardSource).toContain('data-testid="wizard-backup"');
        expect(wizardSource).toContain("t('wiz.build.done.backup')");
    });
});
