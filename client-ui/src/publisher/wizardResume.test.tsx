// The setup wizard, rendered in live mode against a fake shell:
//   - F2: the size the list marks best value (its cheapest) is the one
//     chosen, unless the person picked or a resumed setup restored one;
//   - TW-15d: a Sign step refused with E_RELAY_KEYS_CHANGED says so in
//     plain words, not the coded English line;
//   - PA-5: a resumed setup's recovery card and Cancel, pressed for real:
//     «Finish here» builds on the server that exists, Cancel with a
//     rented server deletes it;
//   - PA-2: the card names the person's own server beside a rented one.
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import uiEn from '../i18n/en.json';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import { recoveryFixture } from './setupRecovery';
import type { SetupRecoveryOwn } from './setupRecovery';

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
vi.mock('@tauri-apps/api/event', () => ({ listen: async () => () => {} }));

const EN = { ...(uiEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? k;
const btn = (c: FakeNode, name: string) => byAttr(c, 'data-button', name);
const tid = (c: FakeNode, id: string) => byAttr(c, 'data-testid', id);
const callsOf = (cmd: string) => calls.filter((c) => c.cmd === cmd);

let rig: Rig;
const kept = new Map<string, string>();
beforeAll(() => {
    rig = createRig();
    (globalThis as unknown as { window: Record<string, unknown> }).window.__TAURI_INTERNALS__ = {};
    Object.defineProperty(globalThis, 'localStorage', {
        configurable: true,
        value: {
            getItem: (k: string) => kept.get(k) ?? null,
            setItem: (k: string, v: string) => void kept.set(k, String(v)),
            removeItem: (k: string) => void kept.delete(k),
        },
    });
});
afterAll(() => {
    delete (globalThis as unknown as { window: Record<string, unknown> }).window.__TAURI_INTERNALS__;
});
beforeEach(() => {
    calls.length = 0;
    kept.clear();
});
afterEach(async () => {
    await rig.unmountAll();
});

// The seed for Hetzner is cpx12; the list's cheapest is cx23. cpx12 has
// more disk, so it is not hidden as dominated: only F2 decides.
const CPX12 = { id: 'cpx12', description: 'CPX12', cpus: 1, memory_gb: 2, disk_gb: 80, monthly_eur: 14.36, hourly_eur: 0.023, location: 'fsn1', arch: 'x86' };
const CX23 = { id: 'cx23', description: 'CX23', cpus: 2, memory_gb: 4, disk_gb: 40, monthly_eur: 4.5, hourly_eur: 0.007, location: 'fsn1', arch: 'x86' };

const DESTROYED = {
    server_deleted: true,
    ssh_key_deleted: true,
    firewall_deleted: true,
    local_removed: true,
    warnings: [],
    addresses: [],
    retry_needed: false,
};

function shell() {
    handlers = {
        wizard_google_account: () => ({ connected: false, script_made: false, url: '', sign_in: false }),
        wizard_hosting_account_status: () => ({
            hetzner: { connected: true, account: true },
            vultr: { connected: false, account: false },
        }),
        wizard_saved_cloud_token: () => ({ operator_id: 0, nickname: '', account: true }),
        wizard_reuse_cloud_token: () => 7,
        wizard_store_cloud_token: () => 7,
        wizard_list_server_types: () => [CPX12, CX23],
        wizard_list_existing_servers: () => ({ reuse_supported: true, complete: true, servers: [] }),
        wizard_set_operator_nickname: () => null,
        wizard_addon_cdn_account: () => ({ connected: false, zone: '' }),
        wizard_get_helper_ip: () => '198.51.100.1',
        wizard_select_profile: () => null,
        wizard_publisher_keygen: () => ({ hex: 'aa'.repeat(16), en_words: 'a b c d', fa_words: 'ا ب پ ت' }),
        wizard_provision_run: () => null,
        wizard_sign_relaypack: () => ({ sbp_path: 'x', fingerprint_hex: 'aa', sbp_sha256: 'bb' }),
        wizard_produce_shared_sbp: () => ({ sbp_path: 'x', server: 's' }),
        wizard_addons_list: () => [],
    };
}

/** A setup stopped on the build screen before its server was recorded. */
function resumed(serverType = '', step = 'provision') {
    handlers.wizard_get_operator_state = () => ({
        id: 7,
        status: 'draft',
        provider: 'hetzner',
        region: 'fsn1',
        server_type: serverType,
        publisher_pub_hex: '',
        has_cloud_token: true,
        has_publisher_key: false,
        is_provisioned: false,
        has_signed_sbp: false,
        wizard_step: step,
        created_at_unix: 1_763_546_400,
        nickname: 'Bahar',
        public_ip: '',
        helper_ip: '198.51.100.1',
    });
}

async function until(cond: () => boolean, what: string, rounds = 400) {
    for (let i = 0; i < rounds && !cond(); i++) await rig.settle(1);
    expect(cond(), what).toBe(true);
}

async function mountWizard(operatorId?: number) {
    const { default: PublisherWizard } = await import('./PublisherWizard');
    return rig.mount(<PublisherWizard t={t} operatorId={operatorId} onDone={() => {}} onCancel={() => {}} />);
}

/** From the plan screen through the extras to the build. */
async function planToBuild(m: { container: FakeNode }) {
    await until(() => callsOf('wizard_list_server_types').length > 0, 'sizes asked');
    await until(() => btn(m.container, 'wiz-next')?.getAttribute('disabled') == null, 'a size chosen');
    await rig.click(btn(m.container, 'wiz-next')); // plan → extras
    await until(() => tid(m.container, 'wizard-addons') != null, 'extras step');
    await rig.click(btn(m.container, 'wiz-next')); // extras → build
}

describe('F2: the size chosen by default', () => {
    it('is the cheapest in the list, not the seed', async () => {
        shell();
        const m = await mountWizard();
        await rig.click(btn(m.container, 'wiz-next')); // companies → key
        await rig.click(btn(m.container, 'wiz-next')); // key → plan
        await planToBuild(m);
        await until(() => callsOf('wizard_select_profile').length > 0, 'profile written');
        expect(callsOf('wizard_select_profile')[0].args).toMatchObject({ serverType: 'cx23' });
    });

    it('a size a resumed setup restored stays chosen', async () => {
        shell();
        resumed('cpx12', 'pricing');
        const m = await mountWizard(7);
        await planToBuild(m);
        await until(() => callsOf('wizard_select_profile').length > 0, 'profile written');
        expect(callsOf('wizard_select_profile')[0].args).toMatchObject({ serverType: 'cpx12' });
    });

    it('a restored size the list no longer has gives way to the cheapest', async () => {
        shell();
        resumed('cx22', 'pricing');
        const m = await mountWizard(7);
        await planToBuild(m);
        await until(() => callsOf('wizard_select_profile').length > 0, 'profile written');
        expect(callsOf('wizard_select_profile')[0].args).toMatchObject({ serverType: 'cx23' });
    });
});

describe('TW-15d: a key that changed under the Sign step', () => {
    it('is said in plain words; the code stays under Details', async () => {
        shell();
        handlers.wizard_sign_relaypack = () => {
            throw 'E_RELAY_KEYS_CHANGED: the relay answered with a different reality key';
        };
        const m = await mountWizard();
        await rig.click(btn(m.container, 'wiz-next'));
        await rig.click(btn(m.container, 'wiz-next'));
        await planToBuild(m);
        await until(() => tid(m.container, 'wizard-keys-changed') != null, 'the plain line', 2000);
        expect(tid(m.container, 'wizard-keys-changed')!.textContent).toBe(EN['wiz.build.fail.keys_changed']);
        expect(EN['wiz.build.fail.keys_changed']).not.toMatch(/E_RELAY/);
        // A first setup has no Rebuild and no people yet: the line names
        // neither, only what happened (the screen offers Try again).
        expect(EN['wiz.build.fail.keys_changed']).not.toMatch(/rebuild|people/i);
        expect(m.container.textContent).toContain(EN['wiz.build.retry']);
        // No second red box repeats it.
        expect(tid(m.container, 'wizard-error')).toBeNull();
    });
});

describe('PA-5: a resumed setup, pressed for real', () => {
    it('«Finish here» builds on the server that exists and never rents another', async () => {
        shell();
        resumed();
        handlers.wizard_setup_recovery = () => recoveryFixture('server_running');
        const m = await mountWizard(7);
        await until(() => tid(m.container, 'setup-recovery')?.getAttribute('data-state') === 'server_running', 'card');
        // Nothing runs before the person answers.
        expect(callsOf('wizard_provision_run')).toHaveLength(0);
        await rig.click(btn(m.container, 'finish_here'));
        await until(() => callsOf('wizard_provision_run').length > 0, 'provision ran', 2000);
        const runs = callsOf('wizard_provision_run');
        expect(runs).toHaveLength(1);
        expect(runs[0].args).toMatchObject({ operatorId: 7, existingServerId: '123' });
        expect(callsOf('wizard_relay_destroy')).toHaveLength(0);
        expect(callsOf('wizard_setup_remove_server')).toHaveLength(0);
    });

    it('Cancel with a rented server deletes it, after the sheet', async () => {
        shell();
        resumed();
        handlers.wizard_setup_recovery = () => recoveryFixture('server_running');
        handlers.wizard_relay_destroy = () => DESTROYED;
        handlers.wizard_cancel_and_cleanup = () => null;
        const m = await mountWizard(7);
        await until(() => tid(m.container, 'setup-recovery') != null, 'card');
        await rig.click(btn(m.container, 'wizard-cancel'));
        await until(() => btn(m.container, 'delete') != null, 'cancel sheet');
        expect(callsOf('wizard_relay_destroy')).toHaveLength(0);
        await rig.click(btn(m.container, 'delete'));
        await until(() => callsOf('wizard_relay_destroy').length > 0, 'delete called');
        expect(callsOf('wizard_relay_destroy')[0].args).toEqual({ operatorId: 7, deleteServer: true, deleteOwnServer: false });
        // Never the local-only cancel, which would strand the server.
        expect(callsOf('wizard_cancel_and_cleanup')).toHaveLength(0);
        expect(callsOf('wizard_provision_run')).toHaveLength(0);
    });

    it('a failed «Finish here» drops the rolled-back server; «Try again» rents fresh', async () => {
        shell();
        resumed();
        handlers.wizard_setup_recovery = () => recoveryFixture('server_running');
        let n = 0;
        handlers.wizard_provision_run = () => {
            n += 1;
            if (n === 1) throw 'E_PROVISION_FAILED: health check never answered';
            return null;
        };
        const m = await mountWizard(7);
        await until(() => btn(m.container, 'finish_here') != null, 'card');
        await rig.click(btn(m.container, 'finish_here'));
        await until(() => n === 1, 'first run', 2000);
        const retry = () => all(m.container, (x) => x.nodeName === 'BUTTON' && (x.textContent ?? '').includes(EN['wiz.build.retry'] ?? '\u0000'))[0];
        await until(() => retry() != null, 'Try again', 2000);
        await rig.click(retry());
        await until(() => n === 2, 'second run', 2000);
        const runs = callsOf('wizard_provision_run');
        expect(runs[0].args).toMatchObject({ existingServerId: '123' });
        expect(runs[1].args).toMatchObject({ existingServerId: null });
    });
});

describe('PA-2: the person\'s own server beside a rented one', () => {
    it('is named on the card; never when the card is about the own server', async () => {
        const { SetupRecoveryCard } = await import('./SetupRecoveryCard');
        const rec: SetupRecoveryOwn = { ...recoveryFixture('server_running'), also_own_server_id: '555', also_own_public_ip: '192.0.2.9' };
        const byIdRec: SetupRecoveryOwn = { ...recoveryFixture('server_running'), also_own_server_id: '555' };
        const ownRec: SetupRecoveryOwn = {
            ...recoveryFixture('server_running', { server_origin: 'yours', server_id: '555' }),
            also_own_server_id: '555',
        };
        const m = await rig.mount(
            <SetupRecoveryCard t={t} rec={rec} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        const line = tid(m.container, 'setup-recovery-also-yours');
        expect(line?.textContent).toBe(EN['pub.setup.recover.also_yours'].replace('{where}', '192.0.2.9'));
        await rig.unmountAll();
        const byId = await rig.mount(
            <SetupRecoveryCard
                t={t}
                rec={byIdRec}
                busy={false}
                error={null}
                outcome={null}
                onButton={() => {}}
            />,
        );
        expect(tid(byId.container, 'setup-recovery-also-yours')?.textContent).toContain('555');
        await rig.unmountAll();
        const own = await rig.mount(
            <SetupRecoveryCard
                t={t}
                rec={ownRec}
                busy={false}
                error={null}
                outcome={null}
                onButton={() => {}}
            />,
        );
        expect(tid(own.container, 'setup-recovery-also-yours')).toBeNull();
        await rig.unmountAll();
        const none = await rig.mount(
            <SetupRecoveryCard t={t} rec={recoveryFixture('server_running')} busy={false} error={null} outcome={null} onButton={() => {}} />,
        );
        expect(tid(none.container, 'setup-recovery-also-yours')).toBeNull();
    });
});
