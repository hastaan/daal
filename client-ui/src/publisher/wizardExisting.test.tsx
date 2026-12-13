// The wizard's "Your existing servers", in live mode against a fake shell
// (server visibility §6.4, §10): every server is listed with its place;
// a list that could not be read says so; a relay's server opens the pick
// sheet; servers that may be in use or that Daal did not make are taken
// only after a confirm; "Start fresh" names the relay at Build; "Rebuild"
// hands off to the relay.
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/d2/d2-extra.en.json';
import uiEn from '../i18n/en.json';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';
import { serverRowFixture } from './serversView';
import type { ServerRow } from './wizardCommands';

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

const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (id: string) => byAttr(body(), 'data-button', id);
const tid = (id: string) => byAttr(body(), 'data-testid', id);
const row = (id: string) => byAttr(body(), 'data-server', id);
const disabled = (n: FakeNode | null) => n?.getAttribute('disabled') != null;

const CX23 = { id: 'cx23', description: 'CX23', cpus: 2, memory_gb: 4, disk_gb: 40, monthly_eur: 4.5, hourly_eur: 0.007, location: 'fsn1', arch: 'x86' };

/** A relay here (1), its pre-provision setup (2), this setup's own
 *  server, one made by Daal elsewhere, one Daal did not make. */
function mixed(over: Partial<Record<string, Partial<ServerRow>>> = {}): ServerRow[] {
    return [
        serverRowFixture({ id: '501', name: 'daal-fsn1-aa', place: 'here', relay_id: 1, relay_name: 'Family relay', match_by: 'id', can_delete: false, ...over.here }),
        serverRowFixture({ id: '502', name: 'daal-fsn1-bb', place: 'here_setup', relay_id: 2, relay_name: 'Bahar', can_delete: false, can_pick: false }),
        serverRowFixture({ id: '503', name: 'daal-fsn1-cc', place: 'this_setup', relay_id: 7, can_delete: false }),
        serverRowFixture({ id: '504', name: 'daal-nbg1-dd', place: 'daal_elsewhere', created_unix: 1_790_000_100 }),
        serverRowFixture({ id: '505', name: 'web-1', place: 'not_daal', monthly_cents: null, saves_cents: null, created_unix: 1_790_000_200 }),
    ];
}

function shell(existing: () => unknown = () => ({ reuse_supported: true, complete: true, servers: mixed() })) {
    handlers = {
        wizard_google_account: () => ({ connected: false, script_made: false, url: '', sign_in: false }),
        wizard_hosting_account_status: () => ({
            hetzner: { connected: true, account: true },
            vultr: { connected: false, account: false },
        }),
        wizard_saved_cloud_token: () => ({ operator_id: 0, nickname: '', account: true }),
        wizard_reuse_cloud_token: () => 7,
        wizard_store_cloud_token: () => 7,
        wizard_list_server_types: () => [CX23],
        wizard_list_existing_servers: existing,
        wizard_set_operator_nickname: () => null,
        wizard_addon_cdn_account: () => ({ connected: false, zone: '' }),
        wizard_get_helper_ip: () => '198.51.100.1',
        wizard_select_profile: () => null,
        wizard_publisher_keygen: () => ({ hex: 'aa'.repeat(16), en_words: 'a b c d', fa_words: 'ا ب پ ت' }),
        wizard_provision_run: () => null,
        wizard_sign_relaypack: () => ({ sbp_path: 'x', fingerprint_hex: 'aa', sbp_sha256: 'bb' }),
        wizard_produce_shared_sbp: () => ({ sbp_path: 'x', server: 's' }),
        wizard_addons_list: () => [],
        wizard_discard_empty_draft: () => true,
    };
}

async function until(cond: () => boolean, what: string, rounds = 400) {
    for (let i = 0; i < rounds && !cond(); i++) await rig.settle(1);
    expect(cond(), what).toBe(true);
}

async function toPlan(onRebuildRelay?: (id: number) => void) {
    const { default: PublisherWizard } = await import('./PublisherWizard');
    await rig.mount(
        <PublisherWizard t={t} onDone={() => {}} onCancel={() => {}} onRebuildRelay={onRebuildRelay} />,
    );
    await rig.click(btn('wiz-next')); // companies → key
    await rig.click(btn('wiz-next')); // key → plan
    await until(() => callsOf('wizard_list_existing_servers').length > 0, 'the list asked');
    await rig.settle();
}

/** From the plan through the extras to the build. */
async function planToBuild() {
    await until(() => !disabled(btn('wiz-next')), 'Continue enabled');
    await rig.click(btn('wiz-next')); // plan → extras
    await until(() => tid('wizard-addons') != null, 'extras step');
    await rig.click(btn('wiz-next')); // extras → build
}

const pressed = (id: string) => row(id)?.getAttribute('aria-pressed') === 'true';

describe('the labelled list', () => {
    it('lists every server with its place, the relays first; the old note is gone', async () => {
        shell();
        await toPlan();
        const rows = all(body(), (n) => n.getAttribute?.('data-button') === 'existing-server');
        expect(rows.map((r) => r.getAttribute('data-server'))).toEqual(['503', '502', '501', '505', '504']);
        expect(row('501')!.textContent).toContain('Family relay');
        expect(row('503')!.textContent).toContain(EN['pub.servers.place.this_setup']);
        expect(row('505')!.textContent).toContain(EN['pub.servers.place.not_daal']);
        expect(row('505')!.textContent).toContain(EN['pub.servers.price_unknown']);
        // Nothing is chosen until a tap.
        expect(rows.some((r) => r.getAttribute('aria-pressed') === 'true')).toBe(false);
        expect(EN['wiz.plan.existing.note']).toBeUndefined();
    });

    it('a list that could not be read says so, with Try again; the sizes stay', async () => {
        let n = 0;
        shell(() => {
            n++;
            if (n === 1) throw 'E_CLOUD_HTTP: 503';
            return { reuse_supported: true, complete: true, servers: mixed() };
        });
        await toPlan();
        expect(tid('existing-failed')!.textContent).toContain(EN['wiz.plan.existing.failed']);
        expect(row('501')).toBeNull();
        expect(disabled(btn('wiz-next'))).toBe(false);
        await rig.click(btn('existing-retry'));
        await until(() => row('501') != null, 'read again');
        expect(tid('existing-failed')).toBeNull();
    });

    it('Vultr: the section is not drawn', async () => {
        shell(() => ({ reuse_supported: false, complete: true, servers: mixed() }));
        await toPlan();
        expect(row('501')).toBeNull();
        expect(body().textContent).not.toContain(EN['wiz.plan.existing.title']);
    });

    it('a row the shell will not let this setup use does nothing', async () => {
        shell();
        await toPlan();
        expect(row('502')!.getAttribute('aria-disabled')).toBe('true');
        await rig.click(row('502')!);
        expect(pressed('502')).toBe(false);
        expect(btn('pick-confirm')).toBeNull();
        expect(btn('confirm-yes')).toBeNull();
    });

    it("this setup's own server is picked without a question", async () => {
        shell();
        await toPlan();
        await rig.click(row('503')!);
        expect(btn('confirm-yes')).toBeNull();
        expect(pressed('503')).toBe(true);
        await planToBuild();
        await until(() => callsOf('wizard_provision_run').length > 0, 'built');
        expect(callsOf('wizard_provision_run')[0].args).toMatchObject({ existingServerId: '503', takeOverFrom: null });
    });
});

describe('servers that may be in use, or that Daal did not make', () => {
    it('made by Daal elsewhere: the confirm warns and wipes; cancel picks nothing', async () => {
        shell();
        await toPlan();
        await rig.click(row('504')!);
        expect(tid('confirm-body')!.textContent).toContain(EN['pub.servers.warn.elsewhere']);
        expect(tid('confirm-body')!.textContent).toContain(EN['wiz.pick.wipe']);
        expect(btn('confirm-yes')!.textContent).toBe(EN['wiz.pick.use']);
        await rig.click(btn('confirm-cancel'));
        expect(pressed('504')).toBe(false);
        await rig.click(row('504')!);
        await rig.click(btn('confirm-yes'));
        expect(pressed('504')).toBe(true);
    });

    it('not made by Daal: its own warning, then picked on yes', async () => {
        shell();
        await toPlan();
        await rig.click(row('505')!);
        expect(tid('confirm-body')!.textContent).toBe(EN['pub.servers.warn.not_daal']);
        await rig.click(btn('confirm-yes'));
        expect(pressed('505')).toBe(true);
    });
});

describe("a relay's server on this phone", () => {
    it('opens the pick sheet: nothing chosen, the button disabled', async () => {
        shell();
        await toPlan();
        await rig.click(row('501')!);
        expect(btn('pick-rebuild')!.getAttribute('aria-checked')).toBe('false');
        expect(btn('pick-fresh')!.getAttribute('aria-checked')).toBe('false');
        expect(disabled(btn('pick-confirm'))).toBe(true);
        expect(tid('pick-body')!.textContent).toContain('Family relay');
        expect(pressed('501')).toBe(false);
    });

    it('Rebuild: the empty draft is discarded, then the relay opens', async () => {
        shell();
        const opened: number[] = [];
        await toPlan((id) => opened.push(id));
        await rig.click(row('501')!);
        await rig.click(btn('pick-rebuild'));
        expect(disabled(btn('pick-confirm'))).toBe(false);
        await rig.click(btn('pick-confirm'));
        await until(() => opened.length > 0, 'handed off');
        expect(callsOf('wizard_discard_empty_draft')[0].args).toEqual({ operatorId: 7 });
        expect(opened).toEqual([1]);
        expect(callsOf('wizard_provision_run')).toHaveLength(0);
    });

    it('Start fresh: the line says the relay goes, and Build names it', async () => {
        shell();
        await toPlan();
        await rig.click(row('501')!);
        await rig.click(btn('pick-fresh'));
        expect(btn('pick-confirm')!.textContent).toBe(EN['wiz.pick.fresh']);
        await rig.click(btn('pick-confirm'));
        expect(pressed('501')).toBe(true);
        expect(tid('existing-fresh-line')!.textContent).toContain('Family relay');
        await planToBuild();
        await until(() => callsOf('wizard_provision_run').length > 0, 'built');
        expect(callsOf('wizard_provision_run')[0].args).toEqual({
            operatorId: 7,
            existingServerId: '501',
            takeOverFrom: 1,
        });
    });

    it('extra addresses: Start fresh is replaced by its line', async () => {
        shell(() => ({ reuse_supported: true, complete: true, servers: mixed({ here: { fresh_blocked: 'extras' } }) }));
        await toPlan();
        await rig.click(row('501')!);
        expect(btn('pick-fresh')).toBeNull();
        expect(tid('pick-fresh-blocked')!.textContent).toContain('has extra addresses');
        expect(tid('pick-fresh-blocked')!.textContent).toContain('Family relay');
    });

    it('known only by its address: "open the relay first"', async () => {
        shell(() => ({ reuse_supported: true, complete: true, servers: mixed({ here: { fresh_blocked: 'address', match_by: 'address' } }) }));
        await toPlan();
        await rig.click(row('501')!);
        expect(btn('pick-fresh')).toBeNull();
        expect(tid('pick-fresh-blocked')!.textContent).toContain('to check this server first');
    });
});

describe('Build refused before anything ran', () => {
    it('E_SERVER_IN_USE_HERE: back on the plan with its line, the list read again, nothing chosen', async () => {
        shell();
        handlers.wizard_provision_run = () => {
            throw 'E_SERVER_IN_USE_HERE: relay 1 on this phone runs on server 504; nothing was run';
        };
        await toPlan();
        await rig.click(row('504')!);
        await rig.click(btn('confirm-yes'));
        await planToBuild();
        await until(() => tid('existing-note') != null, 'back on the plan', 2000);
        expect([EN['pub.fail.server_in_use'], EN['pub.fail.server_in_use_desktop']]).toContain(
            tid('existing-note')!.textContent,
        );
        expect(callsOf('wizard_list_existing_servers').length).toBeGreaterThan(1);
        expect(pressed('504')).toBe(false);
    });

    it('E_HAS_EXTRAS on Start fresh names the relay; the take-over is dropped', async () => {
        shell();
        handlers.wizard_provision_run = () => {
            throw 'E_HAS_EXTRAS: relay 1 holds more than its server; nothing was run';
        };
        await toPlan();
        await rig.click(row('501')!);
        await rig.click(btn('pick-fresh'));
        await rig.click(btn('pick-confirm'));
        await planToBuild();
        await until(() => tid('existing-note') != null, 'back on the plan', 2000);
        expect(tid('existing-note')!.textContent).toContain('Family relay');
        expect(tid('existing-note')!.textContent).toContain('has extra addresses');
        expect(pressed('501')).toBe(false);
        expect(tid('existing-fresh-line')).toBeNull();
    });
});
