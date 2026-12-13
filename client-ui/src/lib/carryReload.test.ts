import { describe, expect, it } from 'vitest';
import { CARRY_START, carryReload, type CarryWatch } from './carryReload';

type S = { state?: string; activeRoute?: { routeId: string } };
const up = (id: string): S => ({ state: 'connected', activeRoute: { routeId: id } });
const down: S = { state: 'disconnected' };

/** The reload answers of a run of polls from the start. */
function run(polls: S[]): boolean[] {
    let w: CarryWatch = CARRY_START;
    return polls.map((s) => {
        const r = carryReload(w, s);
        w = r.next;
        return r.reload;
    });
}

describe('reading the way list again after a connect carried', () => {
    it('not on the first poll, whatever it says (the page reads the list when it opens)', () => {
        expect(run([up('r2')])).toEqual([false]);
        expect(run([down])).toEqual([false]);
    });
    it('a way that comes up: on that poll and the next, then no more', () => {
        expect(run([down, up('r2'), up('r2'), up('r2'), up('r2')])).toEqual([false, true, true, false, false]);
    });
    it('another way up: read again', () => {
        expect(run([up('r1'), up('r2'), up('r2')])).toEqual([false, true, true]);
    });
    it('going down, or staying up on the same way: not read', () => {
        expect(run([up('r2'), down, down])).toEqual([false, false, false]);
        expect(run([up('r2'), up('r2'), up('r2')])).toEqual([false, false, false]);
    });
    it('a way still being checked is not up yet', () => {
        expect(run([down, { state: 'connecting', activeRoute: { routeId: 'r2' } }, up('r2'), up('r2')])).toEqual([false, false, true, true]);
    });
    it('down and up again on the same way: read again', () => {
        expect(run([up('r2'), down, up('r2'), up('r2')])).toEqual([false, false, true, true]);
    });
});
