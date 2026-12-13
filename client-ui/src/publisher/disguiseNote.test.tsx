// The disguise change's confirm sheet reads the GitHub row again when it
// opens (review REV2-9): the switch can be turned off on the same page,
// and the sheet must not then say people pick the new disguise up from
// the note. The relay page mounted against a mocked shell.
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import en from '../i18n/d2/d2-extra.en.json';
import type { AddonRow } from './addons/addonTypes';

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

let rig: Rig;
// The WebView's localStorage (lib/disguiseMaybeSent.ts keeps a mark per
// relay there). Set directly, not with vi.stubGlobal: some tests below
// unstub their fetch with vi.unstubAllGlobals.
const stored = new Map<string, string>();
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

const OP = {
    id: 7,
    status: 'provisioned',
    provider: 'hetzner',
    region: 'fsn1',
    server_type: 'cx22',
    publisher_pub_hex: 'aa',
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

// Two people on the list: the confirm's first line is their count.
const PEOPLE = [1, 2].map((id) => ({
    id,
    name: `r${id}`,
    display_name: `Person ${id}`,
    address_str: '',
    fingerprint_hex: '',
    provisioned_at_unix: 1,
    revoked_at_unix: 0,
    sbpx_path: '',
}));

/** Text outside every closed "Details": what the person sees. */
function visible(n: FakeNode): string {
    if (n.nodeName === 'DETAILS') return '';
    if (n.nodeType === 3) return n.textContent ?? '';
    return n.childNodes.map(visible).join('');
}

function realNote(): AddonRow {
    const now = Math.floor(Date.now() / 1000);
    return {
        id: 3,
        operator_id: 7,
        kind: 'gittag',
        state: 'ready',
        provider_ids: {},
        monthly_cost_cents: 0,
        cost_currency: '',
        has_secret: true,
        detail: {
            last_ok_at_unix: now - 60,
            last_try_at_unix: now - 60,
            last_error: '',
            carried_document: true,
            filler_reason: '',
            sign_code: '',
            epoch: Math.floor(now / 604800),
            people_before: 0,
            people_behind: 0,
        },
        created_at_unix: now - 86400,
        updated_at_unix: now - 60,
    };
}

describe('the disguise confirm sheet (REV2-9)', () => {
    it('a GitHub switch turned off after the page loaded: the sheet does not promise the note', async () => {
        const ledger: { rows: AddonRow[] } = { rows: [realNote()] };
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([OP]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve(ledger.rows);
                case 'wizard_recipient_list':
                    return Promise.resolve(PEOPLE);
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={7} onBack={noop} />);
        await rig.settle(8);
        // The switch goes off on this page (the add-ons section does not
        // tell the page).
        ledger.rows = [];
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        const text = m.container.textContent ?? '';
        // The plain state: one line, and it carries the count (floor 1).
        const plain = EN['pub.danger.rotate_tls.confirm.body'].replace('{count}', '2');
        expect(text).toContain(plain);
        expect(visible(m.container)).toContain(plain);
        // Not the GitHub state's lines (CALM-TEXT 2, C4).
        expect(text).not.toContain(EN['pub.danger.address.confirm.note_heal'].replace('{n}', '2'));
        expect(text).not.toContain(EN['pub.danger.address.note_who']);
        expect(text).not.toContain(EN['pub.danger.rotate_tls.confirm.body_fresh_google']);
        // No file for everyone on this relay: no sentence about it.
        expect(byAttr(m.container, 'data-testid', 'rotate-tls-everyone')).toBeNull();
    });

    it('with the switch still on and a real note, the sheet says the note covers them', async () => {
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([OP]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve([realNote()]);
                case 'wizard_recipient_list':
                    return Promise.resolve(PEOPLE);
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={7} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        const shown = visible(m.container);
        // The note reaches everyone on the list (both row numbers 0): the
        // one line says apps update; no count of holders (CALM-TEXT 2, C4).
        expect(byAttr(m.container, 'data-testid', 'rotate-tls-body')!.textContent).toBe(
            EN['pub.danger.rotate_tls.confirm.body_fresh_google'],
        );
        expect(shown).toContain(EN['pub.danger.rotate_tls.confirm.body_fresh_google']);
        expect(m.container.textContent).not.toContain(EN['pub.danger.address.note_who']);
    });

    // The GitHub state with people the note does not reach: the number
    // from the one helper the address sheet uses (X-06, KP2-1).
    async function openWithNote(before: number, behind: number, artifacts: unknown[] = []) {
        const row = realNote();
        (row.detail as Record<string, unknown>).people_before = before;
        (row.detail as Record<string, unknown>).people_behind = behind;
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([OP]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve([row]);
                case 'wizard_recipient_list':
                    return Promise.resolve(PEOPLE);
                case 'wizard_list_artifacts':
                    return Promise.resolve(artifacts);
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={7} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        return m.container;
    }

    it('the note misses one person: that count in view, who under Details (floor 1)', async () => {
        const c = await openWithNote(1, 0);
        const shown = visible(c);
        expect(shown).toContain(EN['pub.danger.rotate_tls.confirm.body.one']);
        expect(shown).not.toContain(EN['pub.danger.address.note_who']);
        expect(c.textContent).toContain(EN['pub.danger.address.note_who']);
        expect(byAttr(c, 'data-testid', 'rotate-tls-everyone')).toBeNull();
    });

    it('the row cannot give an exact number: the ceiling, and the file for everyone after it (EF)', async () => {
        const c = await openWithNote(1, 1, [
            {
                kind: 'shared_sbp',
                path: '/stage/7.shared.sbp',
                exists: true,
                size_bytes: 1,
                modified_at_unix: 1,
                recipient_id: null,
                display_name: '',
            },
        ]);
        const body = byAttr(c, 'data-testid', 'rotate-tls-body')!;
        expect(visible(body)).toBe(
            `${EN['pub.danger.address.confirm.note_heal'].replace('{n}', '2')} ${EN['pub.danger.address.note_everyone']}`,
        );
    });

    it('nobody on the list: the count line alone, in view', async () => {
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([OP]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve([]);
                case 'wizard_recipient_list':
                    return Promise.resolve([]);
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={7} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        const shown = visible(m.container);
        expect(shown).toContain(EN['pub.danger.rotate_tls.confirm.count_none']);
        expect(shown).not.toContain(EN['pub.danger.rotate_tls.confirm.body'].replace('{count}', '0'));
        // One line: the zero line is the sheet's line (CALM-TEXT 2, C1).
        expect(byAttr(m.container, 'data-testid', 'rotate-tls-body')!.textContent).toBe(
            EN['pub.danger.rotate_tls.confirm.count_none'],
        );
    });
});

describe('the disguise result (CALM-TEXT)', () => {
    // A relay id of its own: an earlier test leaves this page's helper
    // address lookup for relay 7 pending in the module.
    it('the floor lines in view, in order; names, reasons and raw warnings under one closed Details', async () => {
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([{ ...OP, id: 8 }]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve([]);
                case 'wizard_recipient_list':
                    return Promise.resolve(PEOPLE);
                case 'wizard_get_helper_ip':
                    return Promise.resolve('198.51.100.2');
                case 'wizard_rotate_tls':
                    return Promise.resolve({
                        applied_at_unix: 2,
                        cover_sni: 'www.example.org',
                        previous_cover_sni: 'www.example.com',
                        cover_sni_unknown: true,
                        record_updated: true,
                        live_recipients: 2,
                        shared_pack_stale: false,
                        needs_file: 'everyone',
                        pack_resigned: false,
                        refresh_note_published: false,
                        signed_pack_path: '',
                        warnings: ['signing the relay\'s file again failed: disk'],
                    });
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={8} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        const go = all(m.container, (n) => n.nodeName === 'BUTTON' && n.textContent === EN['pub.danger.rotate_tls.confirm.action']).pop();
        await rig.click(go!);
        await rig.settle(8);
        const shown = visible(m.container);
        // CALM-TEXT 2: the relay did not confirm, so that is the title;
        // then the count line, red (floor 3, 4), then the one step after
        // a failed signing (PV-03). No holders count.
        const order = [
            EN['pub.danger.rotate_tls.done.unknown'],
            EN['pub.danger.rotate_tls.done.verdict.everyone'].replace('{count}', '2'),
            EN['pub.danger.rotate_tls.done.step'],
        ].map((line) => shown.indexOf(line));
        expect(order.every((i) => i >= 0)).toBe(true);
        expect([...order].sort((a, b) => a - b)).toEqual(order);
        expect(shown).not.toContain(EN['pub.danger.rotate_tls.done.title']);
        const verdict = byAttr(m.container, 'data-testid', 'rotate-tls-verdict')!;
        expect(verdict.style.color).toBe('var(--red)');
        expect(byAttr(m.container, 'data-testid', 'rotate-tls-done-count')).toBeNull();
        expect(visible(byAttr(m.container, 'data-testid', 'rotate-tls-next')!)).toBe(EN['pub.danger.rotate_tls.done.step']);
        const summary = byAttr(m.container, 'data-button', 'rotate-tls-done-details')!;
        expect(summary.textContent).toBe(EN['ui.details']);
        const details = summary.parentNode!;
        expect(details.nodeName).toBe('DETAILS');
        expect(details.getAttribute('open')).toBeNull();
        for (const line of [
            EN['pub.danger.rotate_tls.done.now'].replace('{sni}', 'www.example.org'),
            EN['pub.danger.rotate_tls.done.was'].replace('{sni}', 'www.example.com'),
            EN['pub.danger.rotate_tls.done.why.not_signed'],
            // The people line asks for new files: the saved-files line
            // stays under Details (PV-12).
            EN['pub.danger.rotate_tls.done.local_files'],
            "signing the relay's file again failed: disk",
        ]) {
            expect(details.textContent).toContain(line);
            expect(shown).not.toContain(line);
        }
    });
});

describe('the disguise sheets, second pass (CALM-TEXT 2)', () => {
    let nextId = 20;
    async function press(rotate: () => Promise<unknown>, opts: { mirrors?: string[]; people?: unknown[]; id?: number } = {}) {
        const id = opts.id ?? nextId++;
        answer.fn = (cmd) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([{ ...OP, id }]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: opts.mirrors ?? [], pack_signed_at_unix: 1 });
                case 'wizard_addons_list':
                    return Promise.resolve([]);
                case 'wizard_recipient_list':
                    return Promise.resolve(opts.people ?? PEOPLE);
                case 'wizard_get_helper_ip':
                    return Promise.resolve('198.51.100.2');
                case 'wizard_rotate_tls':
                    return rotate();
                default:
                    return new Promise(() => {});
            }
        };
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={id} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls'));
        await rig.settle(6);
        await rig.click(byAttr(m.container, 'data-button', 'rotate-tls-go')!);
        await rig.settle(8);
        return m.container;
    }
    const DONE = {
        applied_at_unix: 2,
        cover_sni: 'www.example.org',
        previous_cover_sni: 'www.example.com',
        cover_sni_unknown: false,
        record_updated: true,
        live_recipients: 2,
        shared_pack_stale: false,
        needs_file: 'one_route_until_new_file',
        pack_resigned: true,
        refresh_note_published: false,
        signed_pack_path: '',
        warnings: [] as string[],
    };

    it('a failed press with no code: the sheet\'s own line, red, in place of the general one; raw under Details (L2)', async () => {
        const c = await press(() => Promise.reject('the relay closed the connection: disk'));
        const failed = byAttr(c, 'data-testid', 'rotate-tls-failed')!;
        expect(visible(failed)).toBe(EN['pub.danger.rotate_tls.failed']);
        expect(failed.style.color).toBe('var(--red)');
        expect(byAttr(c, 'data-testid', 'failure-line')).toBeNull();
        expect(visible(c)).not.toContain(EN['pub.fail.generic']);
        const details = byAttr(c, 'data-button', 'rotate-tls-error-details')!.parentNode!;
        expect(details.textContent).toContain('the relay closed the connection: disk');
        expect(visible(c)).not.toContain('the relay closed the connection: disk');
    });

    // Wave 11 E2: the helper's "nothing sent" (a locate-phase reach
    // error) is the truth, not the hedge. The IP lookup the repair card
    // makes is answered "offline" here.
    const STALE_UNSENT =
        'E_HELPER_IP_STALE: sent=none: daal-deploy failed: rc=1 stderr=rotate-tls: E_HELPER_IP_STALE: sent=none: the relay answers people but not on its management port';
    async function pressOffline(rotate: () => Promise<unknown>) {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            return await press(rotate);
        } finally {
            vi.unstubAllGlobals();
        }
    }

    it('a failed press that sent nothing: "not changed", then the code\'s own sentence; never "may have changed" (wave 11 E2)', async () => {
        const c = await pressOffline(() => Promise.reject(STALE_UNSENT));
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-unchanged')!)).toBe(EN['pub.danger.rotate_tls.unchanged']);
        expect(byAttr(c, 'data-testid', 'rotate-tls-failed')).toBeNull();
        expect(visible(byAttr(c, 'data-testid', 'failure-line')!)).toBe(EN['pub.helper_ip.stale']);
        expect(visible(c)).not.toContain(EN['pub.danger.rotate_tls.failed']);
    });

    it('a plain E_HELPER_IP_STALE (a request may have gone out) keeps the hedge (wave 11 E2)', async () => {
        const c = await pressOffline(() =>
            Promise.reject('E_HELPER_IP_STALE: daal-deploy failed: rc=1 stderr=rotate-tls: E_HELPER_IP_STALE: the relay answers people but not on its management port'),
        );
        expect(byAttr(c, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-failed')!)).toBe(EN['pub.danger.rotate_tls.failed']);
    });

    it('after a press that may have gone out, a later press that sent nothing does not say "not changed" (wave 11 E2)', async () => {
        let n = 0;
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            const c = await press(() => Promise.reject(n++ === 0 ? 'the relay closed the connection' : STALE_UNSENT));
            expect(byAttr(c, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
            await rig.click(byAttr(c, 'data-button', 'rotate-tls-go')!);
            await rig.settle(8);
            expect(n).toBe(2);
            expect(byAttr(c, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
            expect(byAttr(c, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
        } finally {
            vi.unstubAllGlobals();
        }
    });

    it('the mark of a press that may have gone out outlives the page: after leaving and coming back, a press that sent nothing keeps the hedge (wave 11 repair)', async () => {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            const id = nextId++;
            const first = await press(() => Promise.reject('the relay closed the connection'), { id });
            expect(byAttr(first, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
            await rig.unmountAll();
            const again = await press(() => Promise.reject(STALE_UNSENT), { id });
            expect(byAttr(again, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
            expect(byAttr(again, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
            // Another relay is not affected by that mark.
            await rig.unmountAll();
            const other = await press(() => Promise.reject(STALE_UNSENT));
            expect(byAttr(other, 'data-testid', 'rotate-tls-unchanged')).not.toBeNull();
        } finally {
            vi.unstubAllGlobals();
        }
    });

    it('a press that worked clears the mark: a later press that sent nothing says "not changed" (wave 11 repair)', async () => {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            const id = nextId++;
            await press(() => Promise.reject('the relay closed the connection'), { id });
            await rig.unmountAll();
            await press(() => Promise.resolve(DONE), { id });
            await rig.unmountAll();
            const c = await press(() => Promise.reject(STALE_UNSENT), { id });
            expect(byAttr(c, 'data-testid', 'rotate-tls-unchanged')).not.toBeNull();
        } finally {
            vi.unstubAllGlobals();
        }
    });

    it('a press whose answer never came (app gone mid-press) leaves the mark: the next press that sent nothing keeps the hedge (wave 11 repair 2)', async () => {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            const id = nextId++;
            // The press goes out and nothing ever comes back; the page goes.
            await press(() => new Promise(() => {}), { id });
            await rig.unmountAll();
            const c = await press(() => Promise.reject(STALE_UNSENT), { id });
            expect(byAttr(c, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
            expect(byAttr(c, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
        } finally {
            vi.unstubAllGlobals();
        }
    });

    it('a press that sent nothing on an unmarked relay leaves it unmarked: the next one still says "not changed" (wave 11 repair 2)', async () => {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        try {
            const id = nextId++;
            const first = await press(() => Promise.reject(STALE_UNSENT), { id });
            expect(byAttr(first, 'data-testid', 'rotate-tls-unchanged')).not.toBeNull();
            await rig.unmountAll();
            const again = await press(() => Promise.reject(STALE_UNSENT), { id });
            expect(byAttr(again, 'data-testid', 'rotate-tls-unchanged')).not.toBeNull();
        } finally {
            vi.unstubAllGlobals();
        }
    });

    it('storage that refuses the mark or cannot be parsed keeps the hedge (wave 11 repair 2)', async () => {
        vi.stubGlobal('fetch', () => Promise.reject(new Error('offline')));
        const ls = (globalThis as { localStorage: { setItem: (k: string, v: string) => void } }).localStorage;
        const setItem = ls.setItem;
        try {
            ls.setItem = () => {
                throw new Error('QuotaExceededError');
            };
            const refused = await press(() => Promise.reject(STALE_UNSENT));
            expect(byAttr(refused, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
            expect(byAttr(refused, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
            ls.setItem = setItem;
            await rig.unmountAll();
            stored.set('daal.d2.pub.disguise_maybe_sent.v1', '{not json');
            const corrupt = await press(() => Promise.reject(STALE_UNSENT));
            expect(byAttr(corrupt, 'data-testid', 'rotate-tls-unchanged')).toBeNull();
            expect(byAttr(corrupt, 'data-testid', 'rotate-tls-failed')).not.toBeNull();
        } finally {
            ls.setItem = setItem;
            vi.unstubAllGlobals();
        }
    });

    it('a failed press the relay refused: its own sentence alone (L2)', async () => {
        const c = await press(() => Promise.reject('E_RELAY_TOO_OLD: no such verb'));
        expect(byAttr(c, 'data-testid', 'rotate-tls-failed')).toBeNull();
        expect(byAttr(c, 'data-testid', 'failure-line')).not.toBeNull();
    });

    it('people connect, the new disguise needs a file: the count line with the file for everyone (D5, EF)', async () => {
        const c = await press(() => Promise.resolve({ ...DONE, shared_pack_stale: true }));
        const verdict = byAttr(c, 'data-testid', 'rotate-tls-verdict')!;
        expect(visible(verdict)).toBe(
            `${EN['pub.danger.rotate_tls.confirm.body'].replace('{count}', '2')} ${EN['pub.danger.address.note_everyone']}`,
        );
        expect(verdict.style.color).toBe('var(--fg)');
        expect(visible(c)).toContain(EN['pub.danger.rotate_tls.done.title']);
    });

    it('nobody on the list, nobody connects, the file for everyone in hands: that sentence, red (D6 at zero)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'everyone', live_recipients: 0, shared_pack_stale: true }),
            { people: [] },
        );
        const verdict = byAttr(c, 'data-testid', 'rotate-tls-verdict')!;
        expect(visible(verdict)).toBe(EN['pub.danger.address.note_everyone']);
        expect(verdict.style.color).toBe('var(--red)');
    });

    it('nobody on the list and no file for everyone: the zero line, never red (D6 at zero)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'everyone', live_recipients: 0 }),
            { people: [] },
        );
        const verdict = byAttr(c, 'data-testid', 'rotate-tls-verdict')!;
        expect(visible(verdict)).toBe(EN['pub.danger.rotate_tls.done.count_none']);
        expect(verdict.style.color).toBe('var(--fg)');
    });

    it('the relay reports the same website: the title says it did not change', async () => {
        const c = await press(() =>
            Promise.resolve({ ...DONE, needs_file: 'nobody', cover_sni: 'www.example.com', previous_cover_sni: 'www.example.com' }),
        );
        expect(visible(c)).toContain(EN['pub.danger.rotate_tls.done.title_same']);
        expect(visible(c)).not.toContain(EN['pub.danger.rotate_tls.done.title']);
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-verdict')!)).toBe(EN['pub.danger.rotate_tls.done.verdict.nobody']);
    });

    it('the update did not go out and nobody connects until it does: the state in red, then the step; no count (DR2-3)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'everyone', shared_pack_stale: true }),
            { mirrors: ['https://m.example/p'] },
        );
        const verdict = byAttr(c, 'data-testid', 'rotate-tls-verdict')!;
        expect(visible(verdict)).toBe(EN['pub.danger.rotate_tls.done.verdict.nobody_heals_itself_offline_meanwhile']);
        expect(verdict.style.color).toBe('var(--red)');
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-why')!)).toBe(EN['pub.danger.rotate_tls.done.why.note_not_published']);
        expect(byAttr(c, 'data-testid', 'rotate-tls-everyone')).toBeNull();
    });

    it('the file could not be signed again: the state in red, then the one step; saved files under Details (D8, PV-03, PV-12)', async () => {
        const c = await press(() => Promise.resolve({ ...DONE, needs_file: 'nobody', pack_resigned: false }));
        const verdict = byAttr(c, 'data-testid', 'rotate-tls-verdict')!;
        expect(visible(verdict)).toBe(EN['pub.danger.rotate_tls.done.verdict.sign_failed']);
        expect(verdict.style.color).toBe('var(--red)');
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-next')!)).toBe(EN['pub.danger.rotate_tls.done.step']);
        expect(EN['pub.danger.rotate_tls.done.step'].split(/\s+/).length).toBeLessThanOrEqual(12);
        const details = byAttr(c, 'data-button', 'rotate-tls-done-details')!.parentNode!;
        expect(details.textContent).toContain(EN['pub.danger.rotate_tls.done.local_files']);
        expect(visible(c)).not.toContain(EN['pub.danger.rotate_tls.done.local_files']);
    });

    it('everyone needs a new file, signed fine: the count, then the one step (D6, PV-03)', async () => {
        const c = await press(() => Promise.resolve({ ...DONE, needs_file: 'everyone' }));
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-verdict')!)).toBe(
            EN['pub.danger.rotate_tls.done.verdict.everyone'].replace('{count}', '2'),
        );
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-next')!)).toBe(EN['pub.danger.rotate_tls.done.step']);
    });

    it('signing failed with nobody on the list, only the file for everyone is old: that line is the step (RR-06)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'nobody', pack_resigned: false, live_recipients: 0, shared_pack_stale: true }),
            { people: [] },
        );
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-verdict')!)).toBe(EN['pub.danger.rotate_tls.done.verdict.sign_failed']);
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-next')!)).toBe(EN['pub.danger.address.note_everyone']);
        expect(visible(c)).not.toContain(EN['pub.danger.rotate_tls.done.step']);
    });

    it('signing failed with nobody on the list and no file for everyone: no step names people (RR-06)', async () => {
        const c = await press(
            () =>
                Promise.resolve({
                    ...DONE,
                    needs_file: 'nobody',
                    pack_resigned: false,
                    live_recipients: 0,
                    shared_pack_stale: false,
                    warnings: ["signing the relay's file again failed: disk"],
                }),
            { people: [] },
        );
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-verdict')!)).toBe(EN['pub.danger.rotate_tls.done.verdict.sign_failed']);
        expect(byAttr(c, 'data-testid', 'rotate-tls-next')).toBeNull();
    });

    it('people connect, signed fine: no step line (the condition of the old step)', async () => {
        const c = await press(() => Promise.resolve({ ...DONE }));
        expect(byAttr(c, 'data-testid', 'rotate-tls-next')).toBeNull();
    });

    it('apps update and nothing above asks for files: the saved-files line in view (PV-12)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'nobody_heals_itself', refresh_note_published: true, signed_pack_path: '/p/x.sbp' }),
            { mirrors: ['https://m.example/p'] },
        );
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-local')!)).toBe(EN['pub.danger.rotate_tls.done.local_files']);
        expect(byAttr(c, 'data-testid', 'rotate-tls-next')).toBeNull();
    });

    it('apps update and the step is to put the file up: the step alone, no people line (D2)', async () => {
        const c = await press(
            () => Promise.resolve({ ...DONE, needs_file: 'nobody_heals_itself', refresh_note_published: true, signed_pack_path: '/p/x.sbp' }),
            { mirrors: ['https://m.example/p'] },
        );
        expect(byAttr(c, 'data-testid', 'rotate-tls-verdict')).toBeNull();
        expect(visible(byAttr(c, 'data-testid', 'rotate-tls-upload')!)).toContain(EN['pub.danger.rotate_tls.done.upload']);
    });
});

describe('the advice card (CALM-TEXT)', () => {
    function page(rec: unknown) {
        return (cmd: string) => {
            switch (cmd) {
                case 'wizard_list_operators':
                    return Promise.resolve([{ ...OP, id: 9 }]);
                case 'wizard_freshness_status':
                    return Promise.resolve({ endpoints: [], distinct_providers: 0, min_mirrors: 2, pack_url: '', mirrors_in_pack: [], pack_signed_at_unix: 1 });
                case 'diagnostics_explain':
                    return Promise.reject('engine not up');
                case 'wizard_rotate_recommend':
                    return rec instanceof Error ? Promise.reject(rec.message) : Promise.resolve(rec);
                default:
                    return new Promise(() => {});
            }
        };
    }
    async function ask(rec: unknown) {
        answer.fn = page(rec);
        const { default: Page } = await import('./PublisherRecipientsPage');
        const m = await rig.mount(<Page t={tEn} operatorId={9} onBack={noop} />);
        await rig.settle(8);
        await rig.click(byAttr(m.container, 'data-button', 'danger-zone'));
        await rig.click(byAttr(m.container, 'data-button', 'rotation-advice'));
        await rig.settle(6);
        return m.container;
    }
    const EVIDENCE = {
        source: 'explanation',
        classifications: ['tcp_reset'],
        signals: [],
        cooldown_tags: [],
        unrecognised: [],
        absent: ['no prober'],
        absent_codes: ['no_prober'],
    };

    it('a rebuild suggestion: headline and how sure in view; reason and the rest under one closed Details', async () => {
        const c = await ask({
            level: 'L4',
            confidence: 'medium',
            reason: 'x',
            reason_code: 'protocol_families_burned',
            est_wallclock: '~3min',
            override: ['L5'],
            grounded: true,
            evidence: EVIDENCE,
            action: { kind: 'k', cli_verb: 'v', scope: 'server', destroys_server: true, availability: 'unknown' },
        });
        const card = byAttr(c, 'data-testid', 'rotation-advice-card')!;
        const shown = visible(card);
        expect(shown).toContain(EN['pub.danger.advice.suggests'].replace('{rung}', EN['pub.danger.advice.level.l4']));
        // How sure: a badge beside the headline (CALM-TEXT 2, DR-6).
        expect(visible(byAttr(card, 'data-testid', 'rotation-advice-confidence')!)).toBe(EN['pub.danger.advice.confidence.medium']);
        // The cost is said by the heading over the rebuild rows and by the
        // confirm with its count; the card has no button.
        expect(byAttr(card, 'data-testid', 'rotation-advice-step')).toBeNull();
        const summary = byAttr(card, 'data-button', 'rotation-advice-details')!;
        expect(summary.textContent).toBe(EN['ui.details']);
        const details = summary.parentNode!;
        expect(details.nodeName).toBe('DETAILS');
        expect(details.getAttribute('open')).toBeNull();
        for (const line of [
            EN['pub.danger.advice.reason.protocol_families_burned'],
            EN['pub.danger.advice.override'].replace('{rungs}', EN['pub.danger.advice.level.l5']),
            EN['pub.danger.advice.saw'].replace('{list}', tEn('cooldown.tcp_reset')),
        ]) {
            expect(details.textContent).toContain(line);
            expect(shown).not.toContain(line);
        }
        // What Daal cannot measure yet, and the raw time, are not drawn.
        expect(card.textContent).not.toContain(EN['pub.danger.advice.absent.no_prober']);
        expect(card.textContent).not.toContain('~3min');
    });

    it('a reason that is a step stays the card\'s one visible line', async () => {
        const c = await ask({
            level: 'L3',
            confidence: 'low',
            reason: 'x',
            reason_code: 'address_timeout_attributed',
            est_wallclock: '',
            override: [],
            grounded: true,
            evidence: { ...EVIDENCE, classifications: [], unrecognised: ['odd_thing'] },
            action: { kind: 'k', cli_verb: 'v', scope: 'server', destroys_server: false, availability: 'unknown' },
        });
        const card = byAttr(c, 'data-testid', 'rotation-advice-card')!;
        expect(visible(byAttr(card, 'data-testid', 'rotation-advice-step')!)).toBe(
            EN['pub.danger.advice.reason.address_timeout_attributed'],
        );
        expect(visible(byAttr(card, 'data-testid', 'rotation-advice-confidence')!)).toBe(EN['pub.danger.advice.confidence.low']);
        // The fold holds only what was seen, as it came.
        const details = byAttr(card, 'data-button', 'rotation-advice-details')!.parentNode!;
        expect(details.textContent).toContain(EN['pub.danger.advice.saw'].replace('{list}', 'odd_thing'));
        expect(details.textContent).not.toContain(EN['pub.danger.advice.reason.address_timeout_attributed']);
    });

    it('no grounded answer: no headline, the hedge once under the health badge; the reason is the one visible line, no fold (lead ruling B, CT-R7, OWN-2)', async () => {
        const c = await ask({
            level: '',
            confidence: 'low',
            reason: 'x',
            reason_code: 'no_evidence_at_all',
            est_wallclock: '',
            override: [],
            grounded: false,
            evidence: { ...EVIDENCE, classifications: [] },
        });
        expect(byAttr(c, 'data-testid', 'rotation-advice-unknown')).toBeNull();
        const card = byAttr(c, 'data-testid', 'rotation-advice-card')!;
        // The press is answered by one line in view: the reason.
        expect(visible(card)).toBe(EN['pub.danger.advice.reason.no_evidence_at_all']);
        expect(visible(byAttr(card, 'data-testid', 'rotation-advice-reason')!)).toBe(
            EN['pub.danger.advice.reason.no_evidence_at_all'],
        );
        expect(byAttr(card, 'data-testid', 'rotation-advice-step')).toBeNull();
        // Nothing else to fold: no Details.
        expect(byAttr(card, 'data-button', 'rotation-advice-details')).toBeNull();
        // Said once on the page: under the health badge.
        const hedges = visible(c).split(EN['pub.health.hedge']).length - 1;
        expect(hedges).toBe(1);
        expect(visible(byAttr(c, 'data-testid', 'health-hedge')!)).toBe(EN['pub.health.hedge']);
    });

    it('no grounded answer with something seen: the reason in view, what was seen under the one closed Details', async () => {
        const c = await ask({
            level: '',
            confidence: 'low',
            reason: 'x',
            reason_code: 'nothing_matched_ladder',
            est_wallclock: '',
            override: ['L5'],
            grounded: false,
            evidence: EVIDENCE,
        });
        const card = byAttr(c, 'data-testid', 'rotation-advice-card')!;
        expect(visible(card)).toBe(EN['pub.danger.advice.reason.nothing_matched_ladder']);
        const details = byAttr(card, 'data-button', 'rotation-advice-details')!.parentNode!;
        expect(details.getAttribute('open')).toBeNull();
        expect(details.textContent).toContain(EN['pub.danger.advice.saw'].replace('{list}', tEn('cooldown.tcp_reset')));
        // The reason is not said twice, and the other rungs only with a grounded answer.
        expect(details.textContent).not.toContain(EN['pub.danger.advice.reason.nothing_matched_ladder']);
        expect(details.textContent).not.toContain(EN['pub.danger.advice.level.l5']);
    });

    it('a failed ask: one line in view, the raw text under Details', async () => {
        const c = await ask(new Error('E_RELAY_UNREACHABLE: dial tcp: i/o timeout'));
        const line = byAttr(c, 'data-testid', 'rotation-advice-error')!;
        expect(line.textContent).toBe(EN['pub.fail.unreachable']);
        const summary = byAttr(c, 'data-button', 'rotation-advice-error-details')!;
        expect(summary.parentNode!.getAttribute('open')).toBeNull();
        expect(summary.parentNode!.textContent).toContain('i/o timeout');
        expect(visible(c)).not.toContain('i/o timeout');
    });
});
