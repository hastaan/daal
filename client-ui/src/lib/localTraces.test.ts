// What the webview remembers about the routes on this phone must not
// outlive them: a panic wipe clears it, a removed publisher or route
// takes its own entry along.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getPinnedRoute, setPinnedRoute } from './autoConnect';
import { importOriginOf, recordImportOrigin } from './importOrigin';
import { clearLocalTraces, finishWipeAtStart, forgetPublisher, forgetRoute, WIPE_SETTLE_MS } from './localTraces';
import { checkWordsSeen, markCheckWordsSeen } from './checkWordsSeen';
import { clearDisguiseMaybeSent, disguiseMaybeSent, markDisguiseMaybeSent } from './disguiseMaybeSent';
import { Prefs } from './prefs';

const store = new Map<string, string>();
beforeEach(() => {
    store.clear();
    vi.stubGlobal('localStorage', {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: (k: string) => void store.delete(k),
    });
});
afterEach(() => vi.unstubAllGlobals());

const everything = () => [...store.entries()].map(([k, v]) => `${k}=${v}`).join('\n');

describe('local traces', () => {
    it('panic wipe leaves no publisher fingerprint and no route id behind — and keeps display preferences', () => {
        store.set('daal.d2.locale', 'fa'); // a display preference: not ours to clear
        recordImportOrigin('AABBCCDDEEFF0011', 'file');
        recordImportOrigin('99887766', 'scan');
        setPinnedRoute('route-4f2a');
        expect(everything()).toContain('aabbccddeeff0011');
        expect(everything()).toContain('route-4f2a');
        clearLocalTraces();
        expect(everything()).not.toContain('aabbccddeeff0011');
        expect(everything()).not.toContain('99887766');
        expect(everything()).not.toContain('route-4f2a');
        expect(getPinnedRoute()).toBeNull();
        expect(importOriginOf('aabbccddeeff0011')).toBeUndefined();
        expect(store.get('daal.d2.locale')).toBe('fa');
    });
    it('panic wipe forgets the publisher role and its tab, and keeps the language and theme', () => {
        store.set('daal.locale_pref', 'fa');
        store.set('daal.d2.theme', 'dark');
        store.set('daal.d2.onboarding.completed', '1');
        // What "I'm helping family connect" writes (onboarding chooseLane).
        Prefs.setLane('publisher');
        Prefs.setPublisherEnabled(true);
        Prefs.setFirstSection('publisher');
        expect(Prefs.publisherEnabled()).toBe(true);
        clearLocalTraces();
        expect(Prefs.publisherEnabled()).toBe(false);
        expect(Prefs.lane()).toBeNull();
        expect(Prefs.takeFirstSection()).toBeNull();
        expect(everything()).not.toContain('publisher');
        expect(everything()).not.toContain('lane');
        // Kept: the app lands on Home in the language it had.
        expect(store.get('daal.locale_pref')).toBe('fa');
        expect(store.get('daal.d2.theme')).toBe('dark');
        expect(Prefs.onboardingCompleted()).toBe(true);
    });
    it('panic wipe forgets which relays had their check words shown', () => {
        markCheckWordsSeen(3);
        markCheckWordsSeen(3);
        markCheckWordsSeen(7);
        expect(checkWordsSeen(3)).toBe(true);
        expect(checkWordsSeen(4)).toBe(false);
        clearLocalTraces();
        expect(checkWordsSeen(3)).toBe(false);
        expect(everything()).not.toContain('check_words');
    });
    it('panic wipe forgets where a disguise press may have reached the relay', () => {
        markDisguiseMaybeSent(3);
        markDisguiseMaybeSent(3);
        markDisguiseMaybeSent(8);
        expect(disguiseMaybeSent(3)).toBe(true);
        expect(disguiseMaybeSent(4)).toBe(false);
        clearDisguiseMaybeSent(3);
        expect(disguiseMaybeSent(3)).toBe(false);
        expect(disguiseMaybeSent(8)).toBe(true);
        clearLocalTraces();
        expect(disguiseMaybeSent(8)).toBe(false);
        expect(everything()).not.toContain('disguise');
    });
    it('removing a publisher forgets that publisher only', () => {
        recordImportOrigin('aabbcc', 'file');
        recordImportOrigin('ddeeff', 'paste');
        forgetPublisher('AABBCC');
        expect(everything()).not.toContain('aabbcc');
        expect(importOriginOf('ddeeff')).toBe('paste');
        forgetPublisher('ddeeff');
        // The last entry gone: no empty record is left lying there.
        expect(store.size).toBe(0);
    });
    it('removing a route forgets a pin on it', () => {
        setPinnedRoute('r3');
        forgetRoute('r1');
        expect(getPinnedRoute()).toBe('r3');
        forgetRoute('r3');
        expect(getPinnedRoute()).toBeNull();
    });
    it('never throws without storage', () => {
        vi.stubGlobal('localStorage', {
            getItem: () => {
                throw new Error('denied');
            },
            setItem: () => {
                throw new Error('denied');
            },
            removeItem: () => {
                throw new Error('denied');
            },
        });
        expect(() => clearLocalTraces()).not.toThrow();
        expect(() => forgetPublisher('aabbcc')).not.toThrow();
        expect(() => forgetRoute('r1')).not.toThrow();
    });
});

describe('a wipe finished at start (PANIC-WIPE-CRASH)', () => {
    it('clears the traces only when the shell says it finished a cut-off wipe', () => {
        setPinnedRoute('route-4f2a');
        expect(finishWipeAtStart(null)).toBe(false);
        expect(finishWipeAtStart({ engine_ready: true })).toBe(false);
        expect(finishWipeAtStart({ engine_ready: true, wiped_at_start: 'yes' })).toBe(false);
        expect(getPinnedRoute()).toBe('route-4f2a');
        expect(finishWipeAtStart({ engine_ready: true, wiped_at_start: true })).toBe(true);
        expect(getPinnedRoute()).toBeNull();
    });
    it('tells the shell only after the clear has had time to reach the disk, and only when it cleared', async () => {
        const timers: Array<[() => void, number]> = [];
        const later = (f: () => void, ms: number) => timers.push([f, ms]);
        let told = 0;
        const done = async () => {
            told += 1;
        };
        expect(finishWipeAtStart({ engine_ready: true }, done, later)).toBe(false);
        expect(timers).toHaveLength(0);
        setPinnedRoute('route-4f2a');
        expect(finishWipeAtStart({ engine_ready: true, wiped_at_start: true }, done, later)).toBe(true);
        expect(getPinnedRoute()).toBeNull();
        // Not at once: a WebView writes localStorage some seconds later.
        expect(told).toBe(0);
        expect(timers.map(([, ms]) => ms)).toEqual([WIPE_SETTLE_MS]);
        expect(WIPE_SETTLE_MS).toBeGreaterThanOrEqual(10_000);
        timers[0][0]();
        await Promise.resolve();
        expect(told).toBe(1);
        // A shell that refuses: no throw, the next start asks again.
        const refuse = () => Promise.reject(new Error('no such command'));
        expect(finishWipeAtStart({ wiped_at_start: true }, refuse, (f) => f())).toBe(true);
    });
});
