import { beforeEach, describe, expect, it } from 'vitest';
import {
    forgetStoreResetNotice,
    markStoreResetNoticeSeen,
    resetStoreNoticeMemoryForTest,
    storeResetNoticeDue,
} from './storeNotice';
import en from '../i18n/en.json';
import fa from '../i18n/fa.json';

function fakeStore() {
    const m = new Map<string, string>();
    return {
        getItem: (k: string) => m.get(k) ?? null,
        setItem: (k: string, v: string) => void m.set(k, v),
        removeItem: (k: string) => void m.delete(k),
    };
}

describe('the "saved connections were reset" notice', () => {
    beforeEach(() => resetStoreNoticeMemoryForTest());
    const stores = () => ({ session: fakeStore(), local: fakeStore() });

    it('a panic wipe forgets a read reset, on disk and in memory', () => {
        const s = stores();
        markStoreResetNoticeSeen('r1', s);
        markStoreResetNoticeSeen(undefined, s);
        forgetStoreResetNotice(s);
        expect(s.local.getItem('daal.d2.store_reset_notice.seen_id')).toBeNull();
        expect(s.session.getItem('daal.d2.store_reset_notice.seen')).toBeNull();
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(true);
        expect(storeResetNoticeDue(true, undefined, s)).toBe(true);
    });
    it('is not shown unless the engine reports store_recovered', () => {
        expect(storeResetNoticeDue(false, undefined, stores())).toBe(false);
        expect(storeResetNoticeDue(false, 'abc', stores())).toBe(false);
    });
    it('an unnamed reset: shown on every poll until read, then never again in this run', () => {
        const s = stores();
        expect(storeResetNoticeDue(true, undefined, s)).toBe(true);
        expect(storeResetNoticeDue(true, undefined, s)).toBe(true);
        markStoreResetNoticeSeen(undefined, s);
        expect(storeResetNoticeDue(true, undefined, s)).toBe(false);
        // Another page (a fresh module state, the same storage).
        resetStoreNoticeMemoryForTest();
        expect(storeResetNoticeDue(true, undefined, s)).toBe(false);
    });
    it('a named reset is said once across launches, and a new reset is said again (PH-24a)', () => {
        const local = fakeStore();
        // Launch 1.
        let s = { session: fakeStore(), local };
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(true);
        markStoreResetNoticeSeen('r1', s);
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(false);
        // Launch 2: a new session, the same reset still pending.
        resetStoreNoticeMemoryForTest();
        s = { session: fakeStore(), local };
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(false);
        // Launch 3: the store was reset again.
        resetStoreNoticeMemoryForTest();
        s = { session: fakeStore(), local };
        expect(storeResetNoticeDue(true, 'r2', s)).toBe(true);
    });
    it('still shows once, then stops, in a webview with no storage', () => {
        expect(storeResetNoticeDue(true, undefined, {})).toBe(true);
        markStoreResetNoticeSeen(undefined, {});
        expect(storeResetNoticeDue(true, undefined, {})).toBe(false);
        expect(storeResetNoticeDue(true, 'r1', {})).toBe(true);
        markStoreResetNoticeSeen('r1', {});
        expect(storeResetNoticeDue(true, 'r1', {})).toBe(false);
    });
    it('survives a storage that throws', () => {
        const broken = {
            getItem: () => { throw new Error('denied'); },
            setItem: () => { throw new Error('denied'); },
        };
        const s = { session: broken, local: broken };
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(true);
        markStoreResetNoticeSeen('r1', s);
        expect(storeResetNoticeDue(true, 'r1', s)).toBe(false);
        expect(storeResetNoticeDue(true, undefined, s)).toBe(false);
    });
    it('says it in plain words, in both languages (the page under it says "Add your file")', () => {
        const e = en as Record<string, string>;
        const f = fa as Record<string, string>;
        for (const k of ['store.reset.title', 'store.reset.dismiss']) {
            expect(e[k], k).toBeTruthy();
            expect(f[k], k).toBeTruthy();
            expect(f[k]).not.toBe(e[k]);
        }
        expect(e['store.reset.body']).toBeUndefined();
        expect(e['store.reset.title']).not.toMatch(/sqlite|database|store|corrupt/i);
    });
});
