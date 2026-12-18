import { beforeEach, describe, expect, it, vi } from 'vitest';

const handlers = new Map<string, () => void>();
const unlistened: string[] = [];

vi.mock('@tauri-apps/api/event', () => ({
    listen: async (name: string, h: () => void) => {
        handlers.set(name, h);
        return () => {
            unlistened.push(name);
            handlers.delete(name);
        };
    },
}));

import { CONN_CHANGED_EVENT, onConnChanged } from './connChanged';

describe('onConnChanged', () => {
    beforeEach(() => {
        handlers.clear();
        unlistened.length = 0;
    });

    it('calls back on each change until unsubscribed', async () => {
        const cb = vi.fn();
        const off = onConnChanged(cb);
        await vi.waitFor(() => expect(handlers.has(CONN_CHANGED_EVENT)).toBe(true));
        handlers.get(CONN_CHANGED_EVENT)?.();
        handlers.get(CONN_CHANGED_EVENT)?.();
        expect(cb).toHaveBeenCalledTimes(2);
        off();
        expect(unlistened).toEqual([CONN_CHANGED_EVENT]);
    });

    it('an unsubscribe before the listener is in place still removes it', async () => {
        const cb = vi.fn();
        const off = onConnChanged(cb);
        off();
        await vi.waitFor(() => expect(unlistened).toEqual([CONN_CHANGED_EVENT]));
        expect(handlers.size).toBe(0);
        expect(cb).not.toHaveBeenCalled();
    });
});
