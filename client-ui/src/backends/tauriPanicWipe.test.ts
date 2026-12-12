// PANIC-WIPE-CRASH (walk 2026-12-12): the order of a panic wipe on the
// page side. The webview's own traces go first (they must be gone even
// if the app dies mid-wipe), then the VPN is stopped — and the wipe
// waits for that stop to come back, which on Android is when the VPN
// service has finished its engine teardown — and only then is the shell
// asked to wipe. On the Sony the teardown was still calling into the
// engine while the wipe shut it down.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const calls: string[] = [];
let releaseStop: (() => void) | null = null;
let stopFails = false;
let disconnectFails = false;
let duringWipe: (() => void) | null = null;

vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string) => {
        calls.push(`start:${cmd}`);
        if (cmd === 'plugin:daal-platform|vpn_stop') {
            // The service's teardown takes a while.
            await new Promise<void>((r) => (releaseStop = r));
            calls.push(`end:${cmd}`);
            if (stopFails) throw 'vpnStop failed';
            return { applied: true, platform: 'android', stopped: true };
        }
        if (cmd === 'disconnect' && disconnectFails) throw 'engine_unavailable: the engine was wiped';
        if (cmd === 'panic_wipe') duringWipe?.();
        calls.push(`end:${cmd}`);
        return undefined;
    },
}));

import { TauriContract } from './tauri';
import { getPinnedRoute, setPinnedRoute } from '../lib/autoConnect';

const store = new Map<string, string>();
beforeEach(() => {
    calls.length = 0;
    releaseStop = null;
    stopFails = false;
    disconnectFails = false;
    duringWipe = null;
    store.clear();
    vi.stubGlobal('localStorage', {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: (k: string) => void store.delete(k),
    });
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (Linux; Android 12) daal-test' });
});
afterEach(() => vi.unstubAllGlobals());

async function until(cond: () => boolean): Promise<void> {
    for (let i = 0; i < 100 && !cond(); i++) await new Promise((r) => setTimeout(r, 1));
    expect(cond()).toBe(true);
}

describe('panicWipe: the order', () => {
    it('traces first, then the VPN stop is waited for, then the wipe', async () => {
        setPinnedRoute('route-4f2a');
        const done = new TauriContract().panicWipe();
        await until(() => releaseStop !== null);
        // The traces are already gone while the stop is still running.
        expect(getPinnedRoute()).toBeNull();
        // Nothing reached the shell's wipe while the service tears down.
        expect(calls).toEqual(['start:plugin:daal-platform|vpn_stop']);
        releaseStop!();
        await done;
        expect(calls).toEqual([
            'start:plugin:daal-platform|vpn_stop',
            'end:plugin:daal-platform|vpn_stop',
            'start:disconnect',
            'end:disconnect',
            'start:panic_wipe',
            'end:panic_wipe',
        ]);
    });

    it('a trace written while the wipe ran (a poll, a timer) is cleared at the end too', async () => {
        duringWipe = () => setPinnedRoute('route-written-during-the-wipe');
        const done = new TauriContract().panicWipe();
        await until(() => releaseStop !== null);
        releaseStop!();
        await done;
        expect(getPinnedRoute()).toBeNull();
    });

    it('a stop or a disconnect that fails does not keep the wipe from running', async () => {
        stopFails = true;
        disconnectFails = true;
        const done = new TauriContract().panicWipe();
        await until(() => releaseStop !== null);
        releaseStop!();
        await done;
        expect(calls.filter((c) => c.startsWith('start:'))).toEqual([
            'start:plugin:daal-platform|vpn_stop',
            'start:disconnect',
            'start:panic_wipe',
        ]);
        expect(calls[calls.length - 1]).toBe('end:panic_wipe');
    });
});
