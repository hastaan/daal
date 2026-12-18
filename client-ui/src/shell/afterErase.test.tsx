// After an in-app erase the page is loaded again (shell/afterErase.ts).
// On desktop the erase sits in a Modal, which holds a Back entry in the
// browser history (lib/backStack.ts). Closing the Modal used to remove
// that entry with history.back() a tick after location.reload() had
// started, and in WebView2 that history traversal cancels the reload:
// the page stayed on the wiped state (Windows VM, 2026-12-17). Android
// never adds a history entry, so it was not affected.
//
// The fake below keeps that order visible: every pushState, back and
// reload is logged, and a back() after reload() counts as a cancelled
// reload, as Chromium treats it.
import { afterAll, describe, expect, it } from 'vitest';
import { useState } from 'react';
import { createRig } from '../test/rig';
import { byText } from '../test/miniDom';

describe('reload after an erase', () => {
    const r = createRig();
    afterAll(() => r.unmountAll());

    it('closing the erase sheet does not traverse history after the reload started', async () => {
        const { Modal } = await import('../design/primitives/Modal');
        const { reloadAfterErase } = await import('./afterErase');
        const { appBackStack } = await import('../lib/backStack');

        const log: string[] = [];
        let reloadCancelled = false;
        const w = r.win as unknown as {
            __TAURI_INTERNALS__?: unknown;
            location: { href: string; reload?: () => void };
        };
        w.__TAURI_INTERNALS__ = {};
        w.location.reload = () => {
            log.push('reload');
        };
        const push = r.win.history.pushState.bind(r.win.history);
        const back = r.win.history.back.bind(r.win.history);
        r.win.history.pushState = () => {
            log.push('pushState');
            push();
        };
        r.win.history.back = () => {
            log.push('back');
            if (log.includes('reload')) reloadCancelled = true;
            back();
        };

        // useShellNav.afterErase's order: the sheet is closed by state,
        // then the page is reloaded in the same handler; React unmounts
        // the Modal only after the handler returns.
        function EraseSheet() {
            const [open, setOpen] = useState(true);
            return open ? (
                <Modal title="Erase" onClose={() => setOpen(false)}>
                    <button
                        onClick={() => {
                            setOpen(false);
                            reloadAfterErase(r.win as unknown as Window);
                        }}
                    >
                        erased
                    </button>
                </Modal>
            ) : (
                <p>closed</p>
            );
        }

        const { container } = await r.mount(<EraseSheet />);
        expect(log).toEqual(['pushState']);
        expect(appBackStack()?.hasSentinel()).toBe(true);

        await r.click(byText(container, 'erased'));
        await r.settle(6);

        expect(log).toEqual(['pushState', 'reload']);
        expect(reloadCancelled).toBe(false);
        // Until the new page replaces this one, nothing touches history
        // again: a sheet opened now adds no entry.
        const un = appBackStack()!.register('sheet', () => {});
        appBackStack()!.flush();
        un();
        appBackStack()!.flush();
        expect(log).toEqual(['pushState', 'reload']);
    });

    it('a reload that throws gives Back back', async () => {
        const { reloadAfterErase } = await import('./afterErase');
        const { createBackStack } = await import('../lib/backStack');
        const queue: (() => void)[] = [];
        const stack = createBackStack(
            { pushState: () => {}, back: () => {} },
            { addEventListener: () => {}, removeEventListener: () => {} },
            (fn) => queue.push(fn),
            true,
        );
        let backs = 0;
        stack.register('sheet', () => {
            backs += 1;
        });
        const win = {
            __TAURI_INTERNALS__: {},
            location: {
                reload: () => {
                    throw new Error('blocked');
                },
            },
        } as unknown as Window;
        expect(reloadAfterErase(win, stack)).toBe(false);
        expect(stack.answerNative()).toBe(true);
        expect(backs).toBe(1);
    });
});
