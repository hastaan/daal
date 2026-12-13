import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import {
    beginDisguisePress,
    clearDisguiseMaybeSent,
    disguiseMaybeSent,
    endDisguisePressFailed,
    markDisguiseMaybeSent,
} from './disguiseMaybeSent';

const KEY = 'daal.d2.pub.disguise_maybe_sent.v1';
const stored = new Map<string, string>();
const ls = {
    getItem: (k: string): string | null => stored.get(k) ?? null,
    setItem: (k: string, v: string): void => void stored.set(k, v),
    removeItem: (k: string): void => void stored.delete(k),
};
const realSet = ls.setItem;
beforeAll(() => {
    (globalThis as { localStorage?: unknown }).localStorage = ls;
});
afterAll(() => {
    delete (globalThis as { localStorage?: unknown }).localStorage;
});
afterEach(() => {
    stored.clear();
    ls.setItem = realSet;
});

describe('disguiseMaybeSent (wave 11 E2, repair 2)', () => {
    it('the mark is written before the press goes out: a press that never ends leaves it', () => {
        const p = beginDisguisePress(4);
        expect(p).toEqual({ wasMarked: false, marked: true });
        expect(disguiseMaybeSent(4)).toBe(true);
        // The app died here. Next time, a press that sent nothing keeps the hedge.
        const next = beginDisguisePress(4);
        expect(next.wasMarked).toBe(true);
        expect(endDisguisePressFailed(4, next, true)).toBe(false);
        expect(disguiseMaybeSent(4)).toBe(true);
    });

    it('a press that sent nothing on an unmarked relay puts it back unmarked and may say "not changed"', () => {
        const p = beginDisguisePress(5);
        expect(endDisguisePressFailed(5, p, true)).toBe(true);
        expect(disguiseMaybeSent(5)).toBe(false);
    });

    it('a failure that may have gone out keeps the mark and never says "not changed"', () => {
        const p = beginDisguisePress(6);
        expect(endDisguisePressFailed(6, p, false)).toBe(false);
        expect(disguiseMaybeSent(6)).toBe(true);
    });

    it('a success clears only that relay', () => {
        markDisguiseMaybeSent(1);
        beginDisguisePress(2);
        clearDisguiseMaybeSent(2);
        expect(disguiseMaybeSent(2)).toBe(false);
        expect(disguiseMaybeSent(1)).toBe(true);
    });

    it('a store that refuses the write: the mark is not kept, so "not changed" is not said', () => {
        ls.setItem = () => {
            throw new Error('QuotaExceededError');
        };
        const p = beginDisguisePress(7);
        expect(p).toEqual({ wasMarked: false, marked: false });
        expect(endDisguisePressFailed(7, p, true)).toBe(false);
    });

    it('a store that cannot be parsed reads as marked for every relay and is never overwritten', () => {
        stored.set(KEY, '{not json');
        expect(disguiseMaybeSent(9)).toBe(true);
        expect(markDisguiseMaybeSent(9)).toBe(false);
        clearDisguiseMaybeSent(9);
        expect(stored.get(KEY)).toBe('{not json');
        stored.set(KEY, '[1,"x"]');
        expect(disguiseMaybeSent(2)).toBe(true);
        const p = beginDisguisePress(2);
        expect(endDisguisePressFailed(2, p, true)).toBe(false);
    });

    it('unreadable storage reads as marked', () => {
        const get = ls.getItem;
        ls.getItem = () => {
            throw new Error('SecurityError');
        };
        try {
            expect(disguiseMaybeSent(3)).toBe(true);
        } finally {
            ls.getItem = get;
        }
    });
});
