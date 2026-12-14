// Where the Servers page opens from (server visibility, spec §6.2, §10):
// the Accounts page's row under the hosting company, and the relay
// list's "More tools" item, which shows with a relay's key or with the
// Accounts key alone (no relay yet).
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import type { ServersReminder } from './wizardCommands';

type Handler = (a: Record<string, unknown> | undefined) => unknown;
let table: Record<string, Handler> = {};
vi.mock('@tauri-apps/api/core', () => ({
    invoke: (cmd: string, args?: Record<string, unknown>) => {
        const h = table[cmd];
        return h ? Promise.resolve().then(() => h(args)) : Promise.reject(`not mocked: ${cmd}`);
    },
}));
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
    table = {};
});

const { translate } = await import('../lib/i18n');
const { default: AccountsPage } = await import('./AccountsPage');
const { default: RelayListPage } = await import('./RelayListPage');
const { harnessBackupApi } = await import('./backupHarness');
const t = (k: string) => translate('en', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);
const tid = (root: FakeNode, id: string) => byAttr(root, 'data-testid', id);
const body = () => rig.win.document.body as unknown as FakeNode;

const reminder = (over: Partial<ServersReminder> = {}): ServersReminder => ({
    show: true,
    count: 2,
    totals: [{ currency: 'EUR', cents: 918 }],
    unknown: 0,
    sig: 's',
    checked_at_unix: 1,
    ...over,
});

describe('the Accounts page row', () => {
    it('shows with a hosting key, says what the last check found, and opens the page', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
        let asked = 0;
        const opened: string[] = [];
        const m = await rig.mount(
            <AccountsPage
                t={t}
                onBack={() => {}}
                backLabel="Relays"
                onServers={() => opened.push('servers')}
                reminder={async () => {
                    asked++;
                    return reminder();
                }}
            />,
        );
        expect(btn(m.container, 'account-servers')).not.toBeNull();
        expect(tid(m.container, 'account-servers-state')?.textContent).toBe('2 servers not on this phone · €9.18/month');
        expect(asked).toBe(1);
        await rig.click(btn(m.container, 'account-servers'));
        expect(opened).toEqual(['servers']);
    });

    it('no line when the last check found nothing, or could not say', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
        const m = await rig.mount(
            <AccountsPage t={t} onBack={() => {}} backLabel="Relays" onServers={() => {}} reminder={async () => reminder({ count: 0 })} />,
        );
        expect(btn(m.container, 'account-servers')).not.toBeNull();
        expect(tid(m.container, 'account-servers-state')).toBeNull();
        await rig.unmountAll();
        const m2 = await rig.mount(
            <AccountsPage t={t} onBack={() => {}} backLabel="Relays" onServers={() => {}} reminder={() => Promise.reject('E_X')} />,
        );
        expect(btn(m2.container, 'account-servers')).not.toBeNull();
        expect(tid(m2.container, 'account-servers-state')).toBeNull();
    });

    it('a read that was not whole (no set) gives no line, even with a count (S5)', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
        const m = await rig.mount(
            <AccountsPage
                t={t}
                onBack={() => {}}
                backLabel="Relays"
                onServers={() => {}}
                reminder={async () => reminder({ show: false, sig: '', count: 1 })}
            />,
        );
        expect(btn(m.container, 'account-servers')).not.toBeNull();
        expect(tid(m.container, 'account-servers-state')).toBeNull();
    });

    it('a parent re-render with a new onServers arrow does not ask again', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
        let asked = 0;
        const ask = async () => {
            asked++;
            return reminder();
        };
        const { useState } = await import('react');
        function Parent() {
            const [n, setN] = useState(0);
            return (
                <div>
                    <button data-button="bump" onClick={() => setN(n + 1)}>
                        {n}
                    </button>
                    <AccountsPage t={t} onBack={() => {}} backLabel="Relays" onServers={() => void n} reminder={ask} />
                </div>
            );
        }
        const m = await rig.mount(<Parent />);
        expect(asked).toBe(1);
        await rig.click(btn(m.container, 'bump'));
        await rig.click(btn(m.container, 'bump'));
        expect(asked).toBe(1);
    });

    it('no hosting key: no row, and nothing is read', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: false, account: false } });
        let asked = 0;
        const m = await rig.mount(
            <AccountsPage
                t={t}
                onBack={() => {}}
                backLabel="Relays"
                onServers={() => {}}
                reminder={async () => {
                    asked++;
                    return reminder();
                }}
            />,
        );
        expect(btn(m.container, 'account-servers')).toBeNull();
        expect(asked).toBe(0);
    });

    it('Connect from the Servers page opens the hosting sheet at once', async () => {
        table.wizard_hosting_account_status = () => ({ hetzner: { connected: false, account: false } });
        await rig.mount(<AccountsPage t={t} onBack={() => {}} backLabel="Servers" initialOpen="hetzner" />);
        expect(body().textContent).toContain(t('wiz.provider.hetzner.label'));
        expect(byAttr(body(), 'role', 'dialog') ?? byAttr(body(), 'data-sheet')).not.toBeNull();
    });
});

describe('the relay list tool', () => {
    const op = {
        id: 6,
        status: 'provisioned',
        provider: 'hetzner',
        region: 'fsn1',
        nickname: 'Bahar',
        has_signed_sbp: true,
        live_recipient_count: 0,
        total_recipient_count: 0,
        has_cloud_token: true,
    };

    async function list(ops: unknown[], hosting: { connected: boolean; account: boolean }) {
        table.wizard_list_operators = () => ops;
        table.wizard_hosting_account_status = () => ({ hetzner: hosting });
        const opened: string[] = [];
        const m = await rig.mount(
            <RelayListPage
                t={t}
                onOpen={() => {}}
                onNew={() => {}}
                onResume={() => {}}
                onAccounts={() => {}}
                onServers={() => opened.push('servers')}
                onRestore={() => {}}
                backup={harnessBackupApi()}
            />,
        );
        return { m, opened };
    }

    it('with a relay key: "Servers" in More tools opens the page', async () => {
        const { m, opened } = await list([op], { connected: true, account: false });
        await rig.click(btn(m.container, 'more-tools'));
        const item = btn(body(), 'servers');
        expect(item?.textContent).toContain(t('pub.servers.title'));
        expect(btn(body(), 'check-account')).toBeNull();
        await rig.click(item);
        expect(opened).toEqual(['servers']);
    });

    it('with only the Accounts key (no relay holds one): still there', async () => {
        const { m } = await list([{ ...op, has_cloud_token: false }], { connected: true, account: true });
        await rig.click(btn(m.container, 'more-tools'));
        expect(btn(body(), 'servers')).not.toBeNull();
    });

    it('with no key at all: not there', async () => {
        const { m } = await list([{ ...op, has_cloud_token: false }], { connected: false, account: false });
        const more = btn(m.container, 'more-tools');
        if (more) await rig.click(more);
        expect(btn(body(), 'servers')).toBeNull();
    });
});

describe('the Servers view in the publisher page', () => {
    it('Back returns where it was opened from', async () => {
        const { serversBackView } = await import('../d2pages/PublisherPage');
        expect(serversBackView({ k: 'servers', from: 'list' })).toEqual({ k: 'list' });
        expect(serversBackView({ k: 'servers', from: 6 })).toEqual({ k: 'relay', operatorId: 6 });
        expect(serversBackView({ k: 'servers', from: 'accounts', accountsFrom: 6 })).toEqual({ k: 'accounts', from: 6 });
        expect(serversBackView({ k: 'servers', from: 'accounts' })).toEqual({ k: 'accounts', from: 'list' });
    });
});
