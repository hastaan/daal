// disguiseMaybeSent — relays where a "Change the disguise" press may have
// reached the relay and then failed (wave 11 E2, review finding
// ui-tests-E2-unchanged-after-remount).
//
// The disguise sheet says "The disguise was not changed." only for a
// failed press that sent the relay nothing (failureText.nothingSent). That
// is true of that press alone: an EARLIER press may have changed the cover
// on the relay while its answer was lost (the record is written back only
// after the relay answers). So once a press may have reached the relay,
// later unsent presses keep the old hedge ("may have changed") until a
// press succeeds. The mark must outlive the relay page and the app: a
// page-only memory said "not changed" after the owner left and came back.
//
// The mark is written BEFORE the press goes out (beginDisguisePress), so a
// press whose answer never arrives (the app or WebView killed while the
// request was in flight) still leaves it. A press that worked clears it; a
// press that sent nothing puts back what was there before; any other
// failure keeps it (re-review finding repair-E2-mark-after-failure-only).
// Storage that cannot be read, parsed or written reads as marked: the
// sheet then keeps the hedge, never a false "not changed".
//
// Only relay numbers are kept. The record says this phone runs relays, so
// a panic wipe clears it (lib/localTraces.ts).

const KEY = 'daal.d2.pub.disguise_maybe_sent.v1';

/** The relay numbers kept, or null when the store cannot be read or
 *  parsed (callers treat that as "every relay marked"). */
function read(): number[] | null {
    try {
        const raw = localStorage.getItem(KEY);
        if (!raw) return [];
        const v: unknown = JSON.parse(raw);
        if (!Array.isArray(v) || !v.every((x) => typeof x === 'number')) return null;
        return v as number[];
    } catch {
        return null;
    }
}

function write(ids: number[]): void {
    try {
        if (ids.length === 0) localStorage.removeItem(KEY);
        else localStorage.setItem(KEY, JSON.stringify(ids));
    } catch {
        /* storage refused: read back by the caller */
    }
}

/** True when an earlier disguise press on this relay may have reached it
 *  and no press has succeeded since. Unreadable storage reads as true. */
export function disguiseMaybeSent(operatorId: number): boolean {
    const now = read();
    return now === null || now.includes(operatorId);
}

/** Mark the relay; true only when the mark is read back from storage. */
export function markDisguiseMaybeSent(operatorId: number): boolean {
    const now = read();
    if (now === null) return false;
    if (!now.includes(operatorId)) write([...now, operatorId]);
    const back = read();
    return back !== null && back.includes(operatorId);
}

/** A press succeeded (or sent nothing and the relay was not marked
 *  before it): drop this relay's mark. A store that cannot be parsed is
 *  left alone, so no other relay loses its mark. */
export function clearDisguiseMaybeSent(operatorId: number): void {
    const now = read();
    if (now !== null && now.includes(operatorId)) write(now.filter((id) => id !== operatorId));
}

/** What a disguise press found before it went out. */
export interface DisguisePress {
    /** An earlier press may have reached the relay (or storage is unreadable). */
    readonly wasMarked: boolean;
    /** This press's own mark is stored (read back). */
    readonly marked: boolean;
}

/** Call right before the press goes out: marks the relay first, so a
 *  press whose answer never arrives still leaves the mark. */
export function beginDisguisePress(operatorId: number): DisguisePress {
    const wasMarked = disguiseMaybeSent(operatorId);
    const marked = markDisguiseMaybeSent(operatorId);
    return { wasMarked, marked };
}

/** The press failed. `unsent`: the relay was sent nothing by it
 *  (failureText.nothingSent). Puts back the state from before the press
 *  when nothing was sent; keeps the mark otherwise. Returns whether the
 *  sheet may say "The disguise was not changed.": only when this press
 *  sent nothing, no earlier press may have reached the relay, and the
 *  mark could be kept (else a lost mark could hide an earlier press). */
export function endDisguisePressFailed(operatorId: number, press: DisguisePress, unsent: boolean): boolean {
    if (!unsent) return false;
    if (!press.wasMarked) clearDisguiseMaybeSent(operatorId);
    return !press.wasMarked && press.marked;
}

/** Panic wipe. */
export function clearAllDisguiseMaybeSent(): void {
    try {
        localStorage.removeItem(KEY);
    } catch {
        /* nothing to clear */
    }
}
