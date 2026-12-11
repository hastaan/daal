import { beforeEach, describe, expect, it } from 'vitest';
import {
    alwaysOnNudgeDue,
    markAlwaysOnNudgeDone,
    parseAlwaysOn,
    resetAlwaysOnNudgeMemoryForTest,
} from './alwaysOnNudge';

function memStore() {
    const m = new Map<string, string>();
    return {
        getItem: (k: string) => m.get(k) ?? null,
        setItem: (k: string, v: string) => void m.set(k, v),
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
