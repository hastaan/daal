import { describe, expect, it } from 'vitest';
import { AUTOSTART_UNAVAILABLE, parseAutostart } from './autostart';

describe('parseAutostart', () => {
    it('reads the shell answer', () => {
        expect(parseAutostart({ available: true, enabled: true, blocked_by_os: false })).toEqual({
            available: true,
            enabled: true,
            blockedByOs: false,
        });
        expect(parseAutostart({ available: true, enabled: false, blocked_by_os: false }).enabled).toBe(false);
    });

    it('an entry turned off by the OS reads off', () => {
        expect(parseAutostart({ available: true, enabled: true, blocked_by_os: true })).toEqual({
            available: true,
            enabled: false,
            blockedByOs: true,
        });
    });

    it('anything else hides the row', () => {
        for (const raw of [null, undefined, 'x', 3, {}, { available: false, enabled: true }, { available: 'yes' }]) {
            expect(parseAutostart(raw)).toEqual(AUTOSTART_UNAVAILABLE);
        }
    });
});
