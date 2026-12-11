import { describe, expect, it } from 'vitest';
import { ANSWER_TOAST_MS, LOOKING_TOAST_MS, parseRefresh, refreshMessage } from './relayRefresh';

describe('check for a new address', () => {
    it('reads the engine outcome and retry hint', () => {
        expect(parseRefresh('{"outcome":"updated","retry_after_s":0}')).toEqual({ outcome: 'updated', retryAfterS: 0 });
        expect(parseRefresh('{"outcome":"rate_limited","retry_after_s":42.4}')).toEqual({ outcome: 'rate_limited', retryAfterS: 42 });
    });
    it('an unknown word or bad JSON is "unavailable", never a success', () => {
        expect(parseRefresh('{"outcome":"wat"}').outcome).toBe('unavailable');
        expect(parseRefresh('nope').outcome).toBe('unavailable');
    });
    it('every outcome has a line; only "updated" is good news', () => {
        for (const o of ['updated', 'unchanged', 'unreachable', 'rejected', 'clock', 'tunnel_required', 'rate_limited', 'no_endpoints', 'unknown_pack', 'in_progress', 'cancelled', 'unavailable'] as const) {
            const m = refreshMessage({ outcome: o, retryAfterS: 0 });
            expect(m.key).toMatch(/^files\.(refresh|check)\./);
            expect(m.tone === 'good').toBe(o === 'updated');
        }
    });
    it('a walk cut short by a connect or disconnect is "cancelled", not "this version cannot check" (E3, S-19)', () => {
        expect(parseRefresh('{"outcome":"cancelled"}').outcome).toBe('cancelled');
        expect(refreshMessage({ outcome: 'cancelled', retryAfterS: 0 })).toEqual({ key: 'files.check.cancelled', tone: 'neutral' });
    });
    it('a phone with a wrong date hears about its date, not about a bad address (CLOCK-REASON)', () => {
        expect(parseRefresh('{"outcome":"clock"}').outcome).toBe('clock');
        expect(refreshMessage({ outcome: 'clock', retryAfterS: 0 })).toEqual({ key: 'files.refresh.clock', tone: 'bad' });
    });
    it('the looking toast outlasts a ladder walk of three files (E5)', () => {
        // 0 means it stays until the answer replaces it.
        expect(LOOKING_TOAST_MS === 0 || LOOKING_TOAST_MS > 3 * 175 * 1000).toBe(true);
    });
    it('"No new address" says when, and stays long enough to be read (F14)', () => {
        expect(refreshMessage({ outcome: 'unchanged', retryAfterS: 0 }).key).toBe('files.refresh.unchanged_at');
        expect(ANSWER_TOAST_MS).toBeGreaterThanOrEqual(8000);
    });
});
