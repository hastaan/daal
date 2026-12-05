// The disguise change's confirm sheet reads the GitHub row again when it
// opens (review REV2-9): the switch can be turned off on the same page,
// and the sheet must not then say people pick the new disguise up from
// the note. The relay page mounted against a mocked shell.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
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
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    answer.fn = () => new Promise(() => {});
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
        expect(text).toContain(EN['pub.danger.rotate_tls.confirm.body']);
        expect(text).not.toContain(EN['pub.danger.rotate_tls.confirm.body_note']);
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
        expect(m.container.textContent ?? '').toContain(EN['pub.danger.rotate_tls.confirm.body_note']);
    });
});
