// The Servers page (server visibility, spec §6.2, §10), rendered with a
// fake api: every state line, no Delete when the read is partial, the
// helper old, a change running or the account errored; a relay's own
// server opens the relay; the delete confirm names the server and its
// lines follow the place; each result code has its line; the list is
// read again after every delete; nothing is pre-ticked.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type {
    AccountCleanupReport,
    AccountItem,
    LeftoverRow,
    ResourceRef,
    ServerDeleteReport,
    ServersAccount,
    ServersOverview,
} from './wizardCommands';

vi.mock('@tauri-apps/api/core', () => ({ invoke: async (cmd: string) => Promise.reject(`not mocked: ${cmd}`) }));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

const { translate } = await import('../lib/i18n');
const { default: ServersPage } = await import('./ServersPage');
const { serverRowFixture: row, serversAccountFixture: account } = await import('./serversView');
const t = (k: string) => translate('en', k);
const iso = (v: string) => `⁨${v}⁩`;
const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const tid = (root: FakeNode, id: string) => byAttr(root, 'data-testid', id);
const serverNode = (root: FakeNode, id: string) => byAttr(root, 'data-server', id);
const deletes = (root: FakeNode) => all(root, (n) => n.nodeType === 1 && n.getAttribute('data-button') === 'server-delete');

const TOT = { currency: 'EUR', all_cents: 1377, all_unknown: 1, not_here_cents: 918, not_here_count: 2, not_here_unknown: 1 };

function mixed(over: Partial<ServersAccount> = {}): ServersAccount {
    return account({
        key_id: 'key-acct-1',
        relay_ids: [4],
        servers: [
            row({ id: '10', name: 'daal-family', place: 'here', relay_id: 4, relay_name: 'Family', can_delete: false, created_unix: 1_700_000_000 }),
            row({ id: '11', name: 'daal-other-phone', place: 'daal_elsewhere', created_unix: 1_790_000_000 }),
            row({ id: '12', name: 'web-1', place: 'not_daal', monthly_cents: null, saves_cents: null, price_known: false, created_unix: 1_780_000_000 }),
            row({ id: '13', name: 'locked-box', place: 'not_daal', delete_protected: true, can_delete: false, created_unix: 1_770_000_000 }),
            row({ id: '14', name: 'going', place: 'deleting', can_delete: false, created_unix: 1_760_000_000 }),
        ],
        totals: TOT,
        ...over,
    });
}

function leftover(over: Partial<LeftoverRow> = {}): LeftoverRow {
    return {
        kind: 'floating-ip',
        id: '77',
        name: 'daal-fip',
        location: 'nbg1',
        address: '198.51.100.9',
        size_gb: 0,
        created_unix: 1_790_000_000,
        place: 'daal_elsewhere',
        addon: false,
        monthly_cents: 300,
        price_known: true,
        can_delete: false,
        item_kind: '',
        ...over,
    };
}

function freeItem(id: string, can_delete = true): AccountItem {
    return {
        kind: 'ssh-key',
        id,
        name: `daal-key-${id}`,
        address: '',
        billing: false,
        verdict: 'orphan',
        finding: 'leftover',
        belongs_to_relay_id: null,
        can_delete,
    };
}

function fakeApi(overviews: (ServersOverview | Error)[], del?: (args: unknown[]) => Promise<ServerDeleteReport>) {
    const calls = { overview: 0, deleteServer: [] as unknown[][], cleanup: [] as [string, ResourceRef[]][], seen: [] as string[] };
    let i = 0;
    const api = {
        overview: async () => {
            calls.overview++;
            const o = overviews[Math.min(i++, overviews.length - 1)];
            if (o instanceof Error) throw o.message;
            return o;
        },
        deleteServer: async (...args: unknown[]) => {
            calls.deleteServer.push(args);
            return del ? del(args) : { code: 'deleted' as const, swept: [], primary_ip_left: null, warnings: [] };
        },
        cleanup: async (key: string, items: ResourceRef[]): Promise<AccountCleanupReport> => {
            calls.cleanup.push([key, items]);
            return { outcomes: items.map((x) => ({ ...x, name: x.id, deleted: true, code: 'deleted' as const })), details: [] };
        },
        seen: async (sig: string) => void calls.seen.push(sig),
    };
    return { api, calls };
}

const ov = (accounts: ServersAccount[], sig = 'sig-1'): ServersOverview => ({ accounts, checked_at_unix: 1_800_000_000, not_here_sig: sig });

async function mount(api: ReturnType<typeof fakeApi>['api'], opened: number[] = [], connect: string[] = []) {
    return rig.mount(
        <ServersPage
            t={t}
            onBack={() => {}}
            backLabel="Accounts"
            onOpenRelay={(id) => opened.push(id)}
            onConnect={(p) => connect.push(p)}
            api={api}
        />,
    );
}

describe('states', () => {
    it('loading, then the list with the total, place lines and prices', async () => {
        let release!: (o: ServersOverview) => void;
        const slow = {
            ...fakeApi([]).api,
            overview: () => new Promise<ServersOverview>((r) => (release = r)),
        };
        const m = await mount(slow);
        expect(m.container.textContent).toContain(t('pub.servers.loading'));
        release(ov([mixed()]));
        await rig.settle();
        expect(m.container.textContent).not.toContain(t('pub.servers.loading'));
        expect(tid(m.container, 'servers-total')?.textContent).toBe('At least €13.77/month');
        const here = serverNode(m.container, '10')!;
        expect(here.textContent).toContain(`${iso('Family')} on this phone`);
        expect(serverNode(m.container, '11')!.textContent).toContain('Made by Daal, not on this phone');
        expect(serverNode(m.container, '11')!.textContent).toContain('€4.59/month');
        expect(serverNode(m.container, '11')!.textContent).toContain('since');
        expect(serverNode(m.container, '12')!.textContent).toContain('Not made by Daal');
        expect(serverNode(m.container, '12')!.textContent).toContain('Price unknown');
        // The relays here first, then newest first.
        const order = all(m.container, (n) => n.nodeType === 1 && n.getAttribute('data-server') !== null && n.nodeName === 'DIV').map((n) =>
            n.getAttribute('data-server'),
        );
        expect(order).toEqual(['10', '11', '12', '13', '14']);
    });

    it('no key: one line and Connect', async () => {
        const connect: string[] = [];
        const m = await mount(fakeApi([ov([], '')]).api, [], connect);
        expect(tid(m.container, 'servers-no-key')?.textContent).toContain(t('pub.servers.no_key'));
        await rig.click(btn(m.container, 'servers-connect'));
        expect(connect).toEqual(['hetzner']);
        expect(tid(m.container, 'servers-total')).toBeNull();
    });

    it('the call fails: one line, Try again reads again, the raw text under Details', async () => {
        const { api, calls } = fakeApi([new Error('E_NOPE: boom'), ov([mixed()])]);
        const m = await mount(api);
        expect(tid(m.container, 'servers-failed')?.textContent).toContain(t('pub.account.load_failed'));
        expect(m.container.textContent).toContain('E_NOPE: boom');
        expect(deletes(m.container)).toHaveLength(0);
        await rig.click(btn(m.container, 'servers-retry'));
        expect(calls.overview).toBe(2);
        expect(deletes(m.container).length).toBeGreaterThan(0);
    });

    it('locked: the lock line', async () => {
        const m = await mount(fakeApi([new Error('E_CUSTODY_LOCKED: locked')]).api);
        expect(tid(m.container, 'servers-failed')?.textContent).toContain(t('pub.fail.locked'));
    });

    it('an account that could not be read: its line, Try again, no rows, no Delete, no total', async () => {
        const m = await mount(fakeApi([ov([mixed({ error_code: 'offline', complete: false, error_detail: 'dial tcp: timeout' })], '')]).api);
        expect(tid(m.container, 'servers-account-error')?.textContent).toBe('Could not read Hetzner.');
        expect(btn(m.container, 'servers-retry')).not.toBeNull();
        expect(serverNode(m.container, '11')).toBeNull();
        expect(deletes(m.container)).toHaveLength(0);
        expect(tid(m.container, 'servers-total')).toBeNull();
        expect(m.container.textContent).toContain('dial tcp: timeout');
        expect(m.container.textContent).not.toContain(t('pub.servers.empty'));
    });

    it('a company Daal cannot list', async () => {
        const m = await mount(fakeApi([ov([account({ provider: 'digitalocean', error_code: 'cannot_list', complete: false })], '')]).api);
        expect(tid(m.container, 'servers-cannot-list')?.textContent).toBe('Daal cannot list Digitalocean servers yet.');
        expect(m.container.textContent).not.toContain(t('pub.servers.empty'));
    });

    it('partial: rows shown, no Delete, no total, never "No servers"', async () => {
        const m = await mount(fakeApi([ov([mixed({ complete: false })], '')]).api);
        expect(tid(m.container, 'servers-partial')?.textContent).toBe(t('pub.servers.partial'));
        expect(serverNode(m.container, '11')).not.toBeNull();
        expect(deletes(m.container)).toHaveLength(0);
        expect(tid(m.container, 'servers-total')).toBeNull();
        expect(m.container.textContent).not.toContain(t('pub.servers.empty'));
    });

    it('old helper: the update line, no prices, no Delete, no total', async () => {
        const m = await mount(fakeApi([ov([mixed({ servers_listed: false })], '')]).api);
        expect(tid(m.container, 'servers-too-old')?.textContent).toBe(t('pub.servers.too_old'));
        expect(m.container.textContent).not.toContain('/month');
        expect(deletes(m.container)).toHaveLength(0);
    });

    it('busy: the busy line and no Delete', async () => {
        const m = await mount(fakeApi([ov([mixed({ busy: true })], '')]).api);
        expect(tid(m.container, 'servers-busy')?.textContent).toBe(t('pub.servers.result.busy'));
        expect(deletes(m.container)).toHaveLength(0);
    });

    it('complete and empty: one line', async () => {
        const m = await mount(fakeApi([ov([account()], '')]).api);
        expect(tid(m.container, 'servers-empty')?.textContent).toBe(t('pub.servers.empty'));
    });

    it('two accounts: a heading each, one total per currency', async () => {
        const vultr = account({
            account_key: 'vultr:acct',
            provider: 'vultr',
            currency: 'USD',
            servers: [row({ id: 'v1', name: 'vultr-box' })],
            totals: { ...TOT, currency: 'USD', all_cents: 600, all_unknown: 0 },
        });
        const m = await mount(fakeApi([ov([mixed(), vultr])]).api);
        expect(tid(m.container, 'servers-total')?.textContent).toBe('At least €13.77/month · $6.00/month');
        expect(m.container.textContent).toContain('Hetzner');
        expect(m.container.textContent).toContain('Vultr');
    });

    it('the fold holds the facts and the two notes', async () => {
        const m = await mount(fakeApi([ov([mixed({ details: ['two keys open this account'] })])]).api);
        const fold = btn(m.container, 'servers-details')!.parentNode as FakeNode;
        expect(fold.nodeName).toBe('DETAILS');
        expect(fold.textContent).toContain('id 11');
        expect(fold.textContent).toContain('203.0.113.10');
        expect(fold.textContent).toContain(t('pub.servers.not_counted'));
        expect(fold.textContent).toContain(t('pub.servers.one_project'));
        expect(fold.textContent).toContain('two keys open this account');
    });
});

describe('rows', () => {
    it('a relay here opens the relay and never offers Delete; protected says so; deleting has no control', async () => {
        const opened: number[] = [];
        const m = await mount(fakeApi([ov([mixed()])]).api, opened);
        const here = serverNode(m.container, '10')!;
        expect(byAttr(here, 'data-button', 'server-delete')).toBeNull();
        await rig.click(btn(m.container, 'servers-open-10'));
        expect(opened).toEqual([4]);
        const prot = serverNode(m.container, '13')!;
        expect(byAttr(prot, 'data-button', 'server-delete')).toBeNull();
        expect(prot.textContent).toContain(t('pub.servers.protected'));
        const going = serverNode(m.container, '14')!;
        expect(byAttr(going, 'data-button', 'server-delete')).toBeNull();
        expect(going.textContent).toContain(t('pub.servers.place.deleting'));
        // Delete only on what the shell allowed.
        expect(deletes(m.container).map((n) => n.getAttribute('data-server'))).toEqual(['11', '12']);
    });
});

describe('delete', () => {
    it('the confirm names the server, its lines follow the place; Cancel runs nothing', async () => {
        const { api, calls } = fakeApi([ov([mixed()])]);
        const m = await mount(api);
        await rig.click(byAttr(serverNode(m.container, '11')!, 'data-button', 'server-delete'));
        expect(body().textContent).toContain(`Delete ${iso('daal-other-phone')}?`);
        const cb = tid(body(), 'confirm-body')!.textContent;
        expect(cb).toContain(t('pub.servers.warn.elsewhere'));
        expect(cb).toContain('Stops €4.59/month. This cannot be undone.');
        await rig.click(btn(body(), 'confirm-cancel'));
        expect(calls.deleteServer).toHaveLength(0);

        await rig.click(byAttr(serverNode(m.container, '12')!, 'data-button', 'server-delete'));
        const cb2 = tid(body(), 'confirm-body')!.textContent;
        expect(cb2).toContain(t('pub.servers.warn.not_daal'));
        expect(cb2).toContain(t('pub.servers.delete.final'));
        await rig.click(btn(body(), 'confirm-cancel'));
        expect(calls.deleteServer).toHaveLength(0);
    });

    it('confirmed: the fingerprint goes with the call, the list is read again, every Delete is off meanwhile', async () => {
        let finish!: (r: ServerDeleteReport) => void;
        const { api, calls } = fakeApi(
            [ov([mixed()]), ov([mixed({ servers: mixed().servers.filter((s) => s.id !== '11') })])],
            () => new Promise((r) => (finish = r)),
        );
        const m = await mount(api);
        await rig.click(byAttr(serverNode(m.container, '11')!, 'data-button', 'server-delete'));
        await rig.click(btn(body(), 'confirm-yes'));
        // The key that read the page goes too: a key replaced since is refused.
        expect(calls.deleteServer).toEqual([['hetzner:acct', 'key-acct-1', '11', 'daal-other-phone', 1_790_000_000, '203.0.113.10']]);
        expect(deletes(m.container).every((n) => n.getAttribute('disabled') !== null)).toBe(true);
        expect(serverNode(m.container, '11')!.textContent).toContain(t('pub.account.deleting'));
        finish({ code: 'deleted', swept: [{ kind: 'firewall', id: '9', name: 'daal-relay-11', deleted: true, code: 'deleted' }], primary_ip_left: null, warnings: [] });
        await rig.settle();
        expect(calls.overview).toBe(2);
        expect(tid(m.container, 'servers-result')?.textContent).toContain(t('pub.servers.result.deleted'));
        expect(tid(m.container, 'servers-result')?.textContent).toContain('daal-relay-11');
        expect(serverNode(m.container, '11')).toBeNull();
        expect(deletes(m.container).every((n) => n.getAttribute('disabled') === null)).toBe(true);
    });

    it.each<[string, ServerDeleteReport | string, string[]]>([
        ['deleted', { code: 'deleted', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.deleted']],
        ['ip left', { code: 'deleted', swept: [], primary_ip_left: '555', warnings: [] }, ['pub.servers.result.deleted', 'pub.servers.result.ip_left']],
        ['gone', { code: 'already_gone', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.gone']],
        ['changed', { code: 'kept_changed', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.changed']],
        ['claimed', { code: 'kept_claimed', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.claimed']],
        ['protected', { code: 'kept_protected', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.protected']],
        ['unreadable', { code: 'kept_list_unreadable', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.failed']],
        ['failed', { code: 'delete_failed', swept: [], primary_ip_left: null, warnings: [] }, ['pub.servers.result.failed']],
        ['E_STALE', 'E_STALE: no key opens hetzner:acct', ['pub.servers.result.changed']],
        ['E_ON_THIS_PHONE', 'E_ON_THIS_PHONE: 11', ['pub.servers.result.claimed']],
        ['E_BUSY', 'E_BUSY: one delete at a time', ['pub.servers.result.busy']],
        ['E_SETUP_RUNNING', 'E_SETUP_RUNNING: relay 4', ['pub.servers.result.busy']],
        ['E_DEPLOY_TOO_OLD', 'E_DEPLOY_TOO_OLD: account-delete-server', ['pub.fail.deploy_too_old']],
        ['other', 'something odd', ['pub.servers.result.failed']],
    ])('%s → its line, and the list read again', async (_n, out, keys) => {
        const { api, calls } = fakeApi([ov([mixed()])], async () => {
            if (typeof out === 'string') throw out;
            return out;
        });
        const m = await mount(api);
        await rig.click(byAttr(serverNode(m.container, '11')!, 'data-button', 'server-delete'));
        await rig.click(btn(body(), 'confirm-yes'));
        const res = tid(m.container, 'servers-result')!;
        for (const k of keys) expect(res.textContent).toContain(t(k));
        expect(calls.overview).toBe(2);
    });
});

describe('leftovers', () => {
    it('shown with kind and price; Delete only on a proven orphan, through the cleanup', async () => {
        const acc = mixed({
            leftovers: [
                leftover({ id: '77', can_delete: true, item_kind: 'floating-ip' }),
                leftover({ id: '78', kind: 'primary-ip', address: '198.51.100.10', monthly_cents: 100 }),
                leftover({ id: '79', kind: 'volume', address: '', name: 'data-disk', size_gb: 10, monthly_cents: null }),
                leftover({ id: '80', addon: true, place: 'here', monthly_cents: 300 }),
            ],
        });
        const { api, calls } = fakeApi([ov([acc])]);
        const m = await mount(api);
        expect(m.container.textContent).toContain(t('pub.servers.leftovers'));
        const l79 = byAttr(m.container, 'data-leftover', '79')!;
        expect(l79.textContent).toContain('Disk');
        expect(l79.textContent).toContain('Price unknown');
        expect(byAttr(byAttr(m.container, 'data-leftover', '80')!, 'data-testid', 'leftover-addon')?.textContent).toContain('standby');
        const dels = all(m.container, (n) => n.nodeType === 1 && n.getAttribute('data-button') === 'leftover-delete');
        expect(dels.map((n) => n.getAttribute('data-leftover'))).toEqual(['77']);
        expect(tid(m.container, 'leftover-console')?.textContent).toBe('Remove it in the Hetzner console.');
        await rig.click(dels[0]);
        await rig.click(btn(body(), 'confirm-yes'));
        expect(calls.cleanup).toEqual([['hetzner:acct', [{ kind: 'floating-ip', id: '77' }]]]);
        expect(calls.overview).toBe(2);
    });

    it('no leftover Delete when the account is busy', async () => {
        const m = await mount(fakeApi([ov([mixed({ busy: true, leftovers: [leftover({ can_delete: true, item_kind: 'floating-ip' })] })], '')]).api);
        expect(btn(m.container, 'leftover-delete')).toBeNull();
    });

    it('free leftovers: one Clean up for all deletable, after a confirm; nothing pre-selected', async () => {
        const acc = mixed({ free_leftovers: [freeItem('1'), freeItem('2'), freeItem('3', false)] });
        const { api, calls } = fakeApi([ov([acc])]);
        const m = await mount(api);
        expect(m.container.textContent).not.toContain('type="checkbox"');
        expect(all(m.container, (n) => n.nodeName === 'INPUT')).toHaveLength(0);
        expect(tid(m.container, 'servers-free')?.textContent).toContain(t('pub.account.free_leftovers.count').replace('{n}', '2'));
        await rig.click(btn(m.container, 'servers-clean'));
        await rig.click(btn(body(), 'confirm-cancel'));
        expect(calls.cleanup).toHaveLength(0);
        await rig.click(btn(m.container, 'servers-clean'));
        await rig.click(btn(body(), 'confirm-yes'));
        expect(calls.cleanup).toEqual([
            [
                'hetzner:acct',
                [
                    { kind: 'ssh-key', id: '1' },
                    { kind: 'ssh-key', id: '2' },
                ],
            ],
        ]);
    });
});

describe('Persian on the Servers page (walk 2026-12-14)', () => {
    const fa = (k: string) => translate('fa', k);
    it('the free leftovers count reads «…: ۱», not a comma before the number', () => {
        expect(fa('pub.account.free_leftovers.count')).toBe('باقی‌مانده‌های بدون هزینه: {n}');
        expect(fa('pub.account.free_leftovers.count')).not.toContain('،');
        expect(t('pub.account.free_leftovers.count')).toBe('Leftovers that cost nothing · {n}');
    });
    it('a monthly price is «ماهی …» on the Servers page and in the wizard alike', () => {
        expect(fa('pub.servers.total')).toMatch(/^ماهی /);
        expect(fa('wiz.plan.price')).toMatch(/^ماهی /);
        for (const k of ['wiz.plan.price', 'pub.servers.total', 'pub.servers.total_partial', 'pub.servers.delete.cost']) {
            expect(fa(k), k).not.toContain('ماهانه');
        }
    });
});

describe('the reminder', () => {
    it('a complete read marks its set seen', async () => {
        const { api, calls } = fakeApi([ov([mixed()], 'abc')]);
        await mount(api);
        expect(calls.seen).toEqual(['abc']);
    });
    it('a read that was not complete marks nothing', async () => {
        const { api, calls } = fakeApi([ov([mixed({ complete: false })], '')]);
        await mount(api);
        expect(calls.seen).toEqual([]);
    });
});
