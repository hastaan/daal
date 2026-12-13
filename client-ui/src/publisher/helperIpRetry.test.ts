// REBUILD-AUTO-RETRY and HELPER-IP-IN-UNDONE: what the helper-address
// wrapper re-runs by itself, and which failures open its repair card.
import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const calls: string[] = [];
vi.mock('@tauri-apps/api/core', () => ({
    invoke: async (cmd: string) => {
        calls.push(cmd);
        if (cmd === 'wizard_get_helper_ip') return '198.51.100.1';
        if (cmd === 'wizard_set_helper_ip') return undefined;
        throw `E_NOT_BUILT: ${cmd} is not mocked`;
    },
}));

const realFetch = globalThis.fetch;
const g = globalThis as unknown as { window?: unknown };
const hadWindow = 'window' in g;
beforeAll(() => {
    // The detector's echo services: one answer, no network.
    globalThis.fetch = (async () => new Response('198.51.100.2', { status: 200 })) as typeof fetch;
    if (!hadWindow) g.window = globalThis;
});
afterAll(() => {
    globalThis.fetch = realFetch;
    if (!hadWindow) delete g.window;
});
beforeEach(() => {
    calls.length = 0;
});

const { helperIpCode, withHelperIp } = await import('./helperIp');

describe('withHelperIp', () => {
    it('re-runs a plain call once after a stale address', async () => {
        let runs = 0;
        const v = await withHelperIp(1, async () => {
            runs += 1;
            if (runs === 1) throw 'E_HELPER_IP_STALE: dial tcp 203.0.113.9:42424: i/o timeout';
            return 'ok';
        });
        expect(v).toBe('ok');
        expect(runs).toBe(2);
    });

    it('never re-runs a rebuild, disguise change or address move by itself; the new address is still stored', async () => {
        let runs = 0;
        await expect(
            withHelperIp(
                2,
                async () => {
                    runs += 1;
                    throw 'E_HELPER_IP_STALE: dial tcp 203.0.113.9:42424: i/o timeout';
                },
                { autoRetry: false },
            ),
        ).rejects.toContain('E_HELPER_IP_STALE');
        expect(runs).toBe(1);
        expect(calls).toContain('wizard_set_helper_ip');
    });
});

describe('helperIpCode', () => {
    it('reads the outer code', () => {
        expect(helperIpCode('E_HELPER_IP_STALE: x')).toBe('E_HELPER_IP_STALE');
        expect(helperIpCode('E_HELPER_IP_MISSING: x')).toBe('E_HELPER_IP_MISSING');
        expect(helperIpCode('E_RELAY_UNREACHABLE: x')).toBeNull();
        // R33: a relay still starting never re-detects this network's address.
        expect(helperIpCode('E_RELAY_STARTING: x')).toBeNull();
    });

    it('reads the inner code of an undone address move (cause word or detail)', () => {
        expect(helperIpCode('E_ADDRESS_MOVE_UNDONE: E_HELPER_IP_STALE - -: The address was not changed. E_HELPER_IP_STALE: timeout')).toBe(
            'E_HELPER_IP_STALE',
        );
        expect(helperIpCode('E_ADDRESS_MOVE_UNDONE: error - -: The address was not changed. E_HELPER_IP_MISSING: no address')).toBe(
            'E_HELPER_IP_MISSING',
        );
        expect(helperIpCode('E_ADDRESS_MOVE_UNDONE: E_CUSTODY_LOCKED -: The address was not changed. E_CUSTODY_LOCKED: unlock first')).toBeNull();
    });
});
