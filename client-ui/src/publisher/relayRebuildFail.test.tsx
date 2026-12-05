// A rebuild that failed after its update went out stands (R9, R2): the
// page re-reads the relay, the sheet says what stands, and it offers no
// second press. Driven through the real command wrappers against a fake
// shell.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { all, byAttr, byText } from '../test/miniDom';
import type { FakeNode } from '../test/miniDom';
import { createRig } from '../test/rig';
import type { Rig } from '../test/rig';

type Handler = (args: Record<string, unknown> | undefined) => unknown;
let handlers: Record<string, Handler> = {};
const calls: string[] = [];

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string, args?: Record<string, unknown>) => {
        calls.push(cmd);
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
const { failureBlock } = await import('./failureText');
const en = (k: string) => translate('en', k);
const body = () => rig.win.document.body as unknown as FakeNode;
const btn = (id: string) => byAttr(body(), 'data-button', id);
const disabled = (n: FakeNode | null) => n?.getAttribute('disabled') != null;

async function mount(onDone: () => void) {
    return rig.mount(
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
            // The page's runMgmt: the raw error to onRaw, then the
            // explanation and the raw words in one block.
            runMgmt={async (fn, setErr, onRaw) => {
                setErr(null);
                try {
                    await fn();
                    return true;
                } catch (e) {
                    onRaw?.(e);
                    setErr(failureBlock(en, e));
                    return false;
                }
            }}
            onDone={onDone}
        />,
    );
}

/** Open L6, pick the narrower profile, continue, type the name, press go. */
async function runL6() {
    await rig.click(byText(body(), en('pub.danger.rebuild.profile.action')));
    await rig.click(byText(body(), 'iran-tcp443'));
    await rig.click(byText(body(), en('pub.danger.rebuild.confirm.next')));
    const inputs = all(body(), (n) => n.nodeName === 'INPUT');
    await rig.type(inputs[inputs.length - 1], 'family');
    expect(disabled(btn('rebuild-go'))).toBe(false);
    await rig.click(btn('rebuild-go'));
    await rig.settle();
}

describe('a rebuild that fails', () => {
    it('stands but was not recorded: the page re-reads, every file must be renewed, no second press', async () => {
        const raw = 'E_ROTATION_NOT_RECORDED: L6 - -: The relay was changed and its update was published. Cause: db';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mount(() => done++);
        await runL6();
        expect(calls.filter((c) => c === 'wizard_rotate_execute')).toHaveLength(1);
        expect(done).toBe(1);
        const text = body().textContent;
        expect(text).toContain(`${en('pub.rotate.not_recorded.other')}\n${en('pub.renew.after_rebuild')}\n\n${raw}`);
        // The old server is gone: no second press, and Back cannot lead
        // to another choice.
        expect(disabled(btn('rebuild-go'))).toBe(true);
        expect(btn('rebuild-back')?.textContent).toBe(en('common.close'));
    });

    it('an ordinary failure: the page is not told the relay changed, and the button stays', async () => {
        const raw = 'E_RELAY_UNREACHABLE: dial tcp: i/o timeout';
        handlers.wizard_rotate_execute = () => {
            throw raw;
        };
        let done = 0;
        await mount(() => done++);
        await runL6();
        expect(done).toBe(0);
        expect(body().textContent).toContain(`${en('pub.fail.unreachable')}\n\n${raw}`);
        expect(disabled(btn('rebuild-go'))).toBe(false);
        expect(btn('rebuild-back')?.textContent).toBe(en('pub.danger.rebuild.confirm.back'));
    });
});
