// The "N servers not on this phone · €X/month" line on the relay list
// (server visibility §6.6, §10): asked on open and whenever the app comes
// back to the front; drawn in the Accounts card only when the shell says
// so; a tap opens the Servers page; any failure draws nothing.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { byAttr, FakeEvent } from '../test/miniDom';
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
const { default: RelayListPage } = await import('./RelayListPage');
const { harnessBackupApi } = await import('./backupHarness');
const t = (k: string) => translate('en', k);
const btn = (root: FakeNode, id: string) => byAttr(root, 'data-button', id);

const reminder = (over: Partial<ServersReminder> = {}): ServersReminder => ({
    show: true,
    count: 2,
    totals: [{ currency: 'EUR', cents: 918 }],
    unknown: 0,
    sig: 's',
    checked_at_unix: 1,
    ...over,
});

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

async function list(answer: () => unknown, withServers = true) {
    let asked: boolean[] = [];
    table.wizard_list_operators = () => [op];
    table.wizard_hosting_account_status = () => ({ hetzner: { connected: true, account: true } });
    table.wizard_servers_reminder = (a) => {
        asked.push(a?.force as boolean);
        return answer();
    };
    const opened: string[] = [];
    const m = await rig.mount(
        <RelayListPage
            t={t}
            onOpen={() => {}}
            onNew={() => {}}
            onResume={() => {}}
            onAccounts={() => {}}
            onServers={withServers ? () => opened.push('servers') : undefined}
            onRestore={() => {}}
            backup={harnessBackupApi()}
        />,
    );
    return { m, opened, asked: () => asked, reset: () => void (asked = []) };
}

/** Either twin: this phone or this computer. */
const either = (phone: string) => [phone, phone.replace('this phone', 'this computer')];

describe('the servers reminder on the relay list', () => {
    it('show: one line in the Accounts card with the count and the money; a tap opens Servers', async () => {
        const { m, opened, asked } = await list(() => reminder());
        expect(asked()).toEqual([false]);
        const line = btn(m.container, 'servers-reminder');
        expect(line).not.toBeNull();
        expect(either('2 servers not on this phone · €9.18/month')).toContain(line!.textContent);
        await rig.click(line);
        expect(opened).toEqual(['servers']);
    });

    it('a price unknown: the count only', async () => {
        const { m } = await list(() => reminder({ count: 1, unknown: 1 }));
        expect(either('1 server not on this phone')).toContain(btn(m.container, 'servers-reminder')!.textContent);
    });

    it('show:false draws nothing', async () => {
        const { m } = await list(() => reminder({ show: false }));
        expect(btn(m.container, 'servers-reminder')).toBeNull();
        expect(btn(m.container, 'accounts')).not.toBeNull();
    });

    it('a failure draws nothing', async () => {
        const { m } = await list(() => {
            throw 'E_CUSTODY_LOCKED';
        });
        expect(btn(m.container, 'servers-reminder')).toBeNull();
        expect(btn(m.container, 'accounts')).not.toBeNull();
    });

    it('asked again when the app comes back to the front, never forced', async () => {
        let show = false;
        const { m, asked } = await list(() => reminder({ show }));
        expect(btn(m.container, 'servers-reminder')).toBeNull();
        show = true;
        const doc = rig.win.document as unknown as FakeNode & { visibilityState?: string };
        doc.visibilityState = 'visible';
        const React = await import('react');
        await React.act(async () => {
            doc.dispatchEvent(new FakeEvent('visibilitychange'));
        });
        await rig.settle();
        expect(asked()).toEqual([false, false]);
        expect(btn(m.container, 'servers-reminder')).not.toBeNull();
    });

    it('without a Servers page to open, nothing is asked', async () => {
        const { m, asked } = await list(() => reminder(), false);
        expect(asked()).toEqual([]);
        expect(btn(m.container, 'servers-reminder')).toBeNull();
    });
});
