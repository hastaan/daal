import { beforeEach, describe, expect, it } from 'vitest';
import {
    alwaysOnNudgeDue,
    batteryNudgeDue,
    forgetNudges,
    markAlwaysOnNudgeDone,
    markBatteryNudgeDone,
    parseAlwaysOn,
    parseBatteryExempt,
    resetAlwaysOnNudgeMemoryForTest,
} from './alwaysOnNudge';

function memStore() {
    const m = new Map<string, string>();
    return {
        getItem: (k: string) => m.get(k) ?? null,
        setItem: (k: string, v: string) => void m.set(k, v),
        removeItem: (k: string) => void m.delete(k),
    };
}

const broken = {
    getItem: () => {
        throw new Error('no storage');
    },
    setItem: () => {
        throw new Error('no storage');
    },
};

beforeEach(() => resetAlwaysOnNudgeMemoryForTest());

describe('parseAlwaysOn', () => {
    it('reads a boolean and ignores anything else', () => {
        expect(parseAlwaysOn({ always_on: true })).toBe(true);
        expect(parseAlwaysOn({ always_on: false })).toBe(false);
        expect(parseAlwaysOn({ always_on: 'true' })).toBeUndefined();
        expect(parseAlwaysOn({ always_on: 1 })).toBeUndefined();
        expect(parseAlwaysOn({})).toBeUndefined();
        expect(parseAlwaysOn(null)).toBeUndefined();
        expect(parseAlwaysOn(undefined)).toBeUndefined();
    });
});

describe('alwaysOnNudgeDue', () => {
    it('only on Android, while connected, when Daal is not the Always-on VPN', () => {
        const s = memStore();
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, s)).toBe(true);
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: undefined }, s)).toBe(true);
        expect(alwaysOnNudgeDue({ android: false, state: 'connected', alwaysOn: false }, s)).toBe(false);
        expect(alwaysOnNudgeDue({ android: true, state: 'connecting', alwaysOn: false }, s)).toBe(false);
        expect(alwaysOnNudgeDue({ android: true, state: 'disconnected', alwaysOn: false }, s)).toBe(false);
        expect(alwaysOnNudgeDue({ android: true, state: undefined, alwaysOn: false }, s)).toBe(false);
    });

    it('never when Daal already is the Always-on VPN', () => {
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: true }, memStore())).toBe(false);
    });

    it('never again after the person answered, through storage', () => {
        const s = memStore();
        markAlwaysOnNudgeDone(s);
        // A new run of the app: the module variable is gone, storage is not.
        resetAlwaysOnNudgeMemoryForTest();
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, s)).toBe(false);
    });

    it('never again in this run when storage cannot be used', () => {
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, broken)).toBe(true);
        markAlwaysOnNudgeDone(broken);
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, broken)).toBe(false);
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, undefined)).toBe(false);
    });
});

describe('the battery line', () => {
    it('parses battery_exempt as a boolean only', () => {
        expect(parseBatteryExempt({ battery_exempt: true })).toBe(true);
        expect(parseBatteryExempt({ battery_exempt: false })).toBe(false);
        expect(parseBatteryExempt({ battery_exempt: 'yes' })).toBeUndefined();
        expect(parseBatteryExempt(null)).toBeUndefined();
    });

    it('Android, connected, not already left out; asked once, separately from the Always-on nudge', () => {
        const s = memStore();
        const due = (over: Partial<{ android: boolean; state: string; batteryExempt: boolean | undefined }> = {}) =>
            batteryNudgeDue({ android: true, state: 'connected', batteryExempt: undefined, ...over }, s);
        expect(due()).toBe(true);
        expect(due({ batteryExempt: false })).toBe(true);
        expect(due({ batteryExempt: true })).toBe(false);
        expect(due({ android: false })).toBe(false);
        expect(due({ state: 'connecting' })).toBe(false);
        markAlwaysOnNudgeDone(s);
        expect(due()).toBe(true);
        markBatteryNudgeDone(s);
        resetAlwaysOnNudgeMemoryForTest();
        expect(due()).toBe(false);
    });

    it('a wipe forgets both answers, on disk and in memory', () => {
        const s = memStore();
        markAlwaysOnNudgeDone(s);
        markBatteryNudgeDone(s);
        forgetNudges(s);
        expect(s.getItem('daal.d2.always_on_nudge.done')).toBeNull();
        expect(s.getItem('daal.d2.battery_nudge.done')).toBeNull();
        expect(alwaysOnNudgeDue({ android: true, state: 'connected', alwaysOn: false }, s)).toBe(true);
        expect(batteryNudgeDue({ android: true, state: 'connected', batteryExempt: undefined }, s)).toBe(true);
    });
});
