// "Same place" (rung L2, server visibility §6.5): a new server in the same
// datacentre for the same people. Its sheet has nothing to choose, so it
// opens on the typed name; the call carries no region, provider or
// profile. `startMode="L2"` (the wizard's "Rebuild <relay>") opens it at
// once, and says when it closes.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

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
});
afterEach(async () => {
    await rig.unmountAll();
});
beforeEach(() => {
    calls.length = 0;
    handlers = {};
});

const { translate } = await import('../lib/i18n');
const { RelayRebuild } = await import('./RelayRebuild');
const en = (k: string) => translate('en', k);
const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (id: string) => byAttr(body(), 'data-button', id);
const disabled = (n: FakeNode | null) => n?.getAttribute('disabled') != null;

const OUT = {
    level: 'L2',
    new_sbp_path: '/tmp/x.sbp',
    new_fingerprint_hex: 'aa',
    prior_pack_fate: 'dead',
    warnings: [],
};

async function mount(extra: { startMode?: 'L2'; onStartClosed?: () => void; disabled?: boolean } = {}) {
    let done = 0;
    await rig.mount(
        <RelayRebuild
            t={en}
            operatorId={1}
            relayLabel="Family relay"
            confirmPhrase="family"
            provider="hetzner"
            currentRegion="fsn1"
            serverType="cx22"
            currentProfile="iran-default"
            servedFamilies={['vless-reality', 'websocket-tls', 'naive', 'hysteria2']}
            mirrorsInPack={0}
            liveRecipients={3}
            runMgmt={async (fn, setErr) => {
                setErr(null);
                try {
                    await fn();
                    return true;
                } catch (e) {
                    setErr(String(e));
                    return false;
                }
            }}
            onDone={() => done++}
            startMode={extra.startMode}
            onStartClosed={extra.onStartClosed}
            disabled={extra.disabled}
        />,
    );
    return () => done;
}

async function typeAndGo() {
    const inputs = all(body(), (n) => n.nodeName === 'INPUT');
    await rig.type(inputs[0], 'family');
    expect(disabled(btn('rebuild-go'))).toBe(false);
    await rig.click(btn('rebuild-go'));
    await rig.settle();
}

describe('Same place (L2)', () => {
    it('is the first rung, and its sheet opens on the typed name', async () => {
        await mount();
        const rungs = all(body(), (n) => /^rebuild-(same|region|provider|profile)$/.test(n.getAttribute?.('data-button') ?? ''));
        expect(rungs.map((n) => n.getAttribute('data-button'))).toEqual([
            'rebuild-same',
            'rebuild-region',
            'rebuild-provider',
            'rebuild-profile',
        ]);
        expect(body().textContent).toContain(en('pub.danger.rebuild.same.title'));
        await rig.click(btn('rebuild-same'));
        expect(btn('rebuild-next')).toBeNull();
        expect(btn('rebuild-go')).not.toBeNull();
        expect(disabled(btn('rebuild-go'))).toBe(true);
        // Its Back is Cancel: there is no choose step to go back to.
        expect(btn('rebuild-back')!.textContent).toBe(en('common.cancel'));
    });

    it('sends L2 with nothing to change', async () => {
        handlers.wizard_rotate_execute = () => OUT;
        const done = await mount();
        await rig.click(btn('rebuild-same'));
        await typeAndGo();
        const c = calls.filter((x) => x.cmd === 'wizard_rotate_execute');
        expect(c).toHaveLength(1);
        expect(c[0].args).toEqual({
            operatorId: 1,
            level: 'L2',
            reason: 'same place, new server',
            newFloatingIpId: null,
            newRegion: null,
            newProvider: null,
            newProviderToken: null,
            newServerType: null,
            newToolboxProfile: null,
        });
        expect(done()).toBe(1);
    });

    it('startMode="L2" opens on it at once, and its closing is told', async () => {
        let closed = 0;
        await mount({ startMode: 'L2', onStartClosed: () => closed++ });
        expect(btn('rebuild-go')).not.toBeNull();
        expect(body().textContent).toContain('Family relay');
        await rig.click(btn('rebuild-back'));
        expect(btn('rebuild-go')).toBeNull();
        expect(closed).toBe(1);
        // A later open by hand does not tell it again.
        await rig.click(btn('rebuild-same'));
        await rig.click(btn('rebuild-back'));
        expect(closed).toBe(1);
    });

    it('startMode does not open the sheet while another change runs (the rung is disabled)', async () => {
        await mount({ startMode: 'L2', disabled: true });
        expect(btn('rebuild-go')).toBeNull();
    });
});
