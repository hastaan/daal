// noteCover — can the relay's GitHub note repair the files people hold?
//
// A relay with no refresh address in its signed pack used to be one
// answer on every screen: "nothing can tell people". That is false when
// "Updates through GitHub" is on and its last note carries a real
// update (specs/update-ladder-v2.md §6.1): a phone whose file was made
// after the switch went on reads that note and finds a moved address or
// a new disguise by itself. Everyone else (a file made before the switch,
// a file of an older people generation, the file for everyone) still
// needs a new file.
//
// The screens decide from the gittag row of `Addons.list` only
// (build/finish/wave-1b/shapes.md §3). When any fact is missing the
// answer is "cannot tell", and the caller keeps the old sentence: saying
// people are covered when they are not is the way that cuts someone off.

import type { AddonRow, NotesDetail } from './addons/addonTypes';

/** Seconds in one note week (core/refresh/carrier.go: epochs are weeks). */
export const NOTE_WEEK_SECONDS = 7 * 24 * 60 * 60;

/** Fallback when a row has no `epoch` (written by an older build): a
 *  note older than this reaches no phone (a reader looks only at this
 *  week and the last). */
export const NOTE_READABLE_FALLBACK_SECONDS = 14 * 24 * 60 * 60;

/** The relay's GitHub note row, or null. */
export function gittagRow(rows: readonly AddonRow[] | null | undefined): AddonRow | null {
    return (rows ?? []).find((r) => r.kind === 'gittag') ?? null;
}

/** Is the last note that went through still found by phones? Phones read
 *  the current week and the one before (carrier.go `Tries`, e and e-1).
 *  `exact` false: the row has no epoch, the 14-day fallback answered. */
export function noteReadable(d: NotesDetail | undefined, nowUnix: number): { readable: boolean; exact: boolean } {
    // 0 is the serde default of a row that never recorded one.
    const epoch = Number(d?.epoch);
    if (d?.epoch != null && Number.isFinite(epoch) && epoch > 0) {
        return { readable: Math.floor(nowUnix / NOTE_WEEK_SECONDS) - epoch <= 1, exact: true };
    }
    const ok = Number(d?.last_ok_at_unix ?? 0);
    return { readable: ok > 0 && nowUnix - ok <= NOTE_READABLE_FALLBACK_SECONDS, exact: false };
}

/** Did the last note attempt fail (a write that did not go through)?
 *  The same test the row's status line uses. */
export function noteWriteFailed(d: NotesDetail | undefined): boolean {
    const ok = Number(d?.last_ok_at_unix ?? 0);
    const tried = Number(d?.last_try_at_unix ?? 0);
    return !!String(d?.last_error ?? '') && tried >= ok;
}

/** Who a real note reaches, as far as the row can say. */
export interface NoteCover {
    /** People whose file is of an older people generation: they cannot
     *  open the next note (rule B7). */
    behind: number;
    /** People whose file is from before the switch went on: the note
     *  never reaches them (the row's `people_before`). */
    before: number;
    /** `people_before === 0 && people_behind === 0`: the only state in
     *  which "everyone you added one by one" is true (shapes.md §3). */
    everyone: boolean;
}

/** The note covers the files made after the switch went on: the switch
 *  is on, the last write went through, it carried a document, the last
 *  signing did not fail, and phones still find it. Null when any part is
 *  false or missing: the screen cannot tell, and keeps the old sentence.
 *  Never true for a relay whose pack names refresh addresses: the caller
 *  asks that first. */
export function noteCover(row: AddonRow | null, nowUnix: number): NoteCover | null {
    if (!row || row.state !== 'ready') return null;
    const d = row.detail as NotesDetail | undefined;
    if (!d) return null;
    if (String(d.last_error ?? 'x') !== '') return null;
    if (d.carried_document !== true) return null;
    if (String(d.sign_code ?? 'x') !== '') return null;
    // shapes.md §3: the exact week test only. A row with no epoch is
    // "cannot tell" here, unlike the row's own line, which may fall back.
    const r = noteReadable(d, nowUnix);
    if (!r.exact || !r.readable) return null;
    const behind = Math.max(0, Math.floor(Number(d.people_behind ?? 0)));
    const before = Math.max(0, Math.floor(Number(d.people_before ?? 0)));
    return { behind, before, everyone: behind === 0 && before === 0 };
}

/** The switch is on (the row may still be failing): a rotation will sign
 *  and write a note for the new pack. */
export function noteSwitchOn(row: AddonRow | null): boolean {
    return row?.state === 'ready';
}

/** Counts from the row read after an event, falling back to the one read
 *  before when the second read failed. */
export function coverAfter(before: NoteCover | null, rowAfter: AddonRow | null): NoteCover | null {
    const d = rowAfter?.detail as NotesDetail | undefined;
    if (!d) return before;
    const behind = Math.max(0, Math.floor(Number(d.people_behind ?? before?.behind ?? 0)));
    const pb = Math.max(0, Math.floor(Number(d.people_before ?? 0)));
    return { behind, before: pb, everyone: behind === 0 && pb === 0 };
}

/** How many people need a new file when a real note does not cover
 *  everyone (CALM-TEXT, danger-address design 2 §2.1). The people who
 *  need one are those counted in `before` together with those counted
 *  in `behind`; the two groups can overlap, so the number is at least
 *  the larger and at most their sum, and never more than the people on
 *  the relay. `exact` when those bounds meet; otherwise `n` is the
 *  ceiling ("Up to {n}"). Null with nobody on the relay: the caller says
 *  the zero line. Counts that are not known (no row read: both 0) give
 *  the ceiling of everyone on the relay. Never too low; a row from an
 *  older build can keep a `people_before` that is too high. */
export function notePeopleCount(
    cover: Pick<NoteCover, 'before' | 'behind'>,
    liveRecipients: number,
): { n: number; exact: boolean } | null {
    if (!(liveRecipients > 0)) return null;
    const before = Math.max(0, Math.floor(Number(cover.before) || 0));
    const behind = Math.max(0, Math.floor(Number(cover.behind) || 0));
    if (before + behind === 0) return { n: liveRecipients, exact: false };
    const lo = Math.max(before, behind);
    const hi = Math.min(liveRecipients, before + behind);
    // Exact only where the bounds meet. Counts that do not fit the people
    // on the relay (lo > hi: an older build's row can keep a too-high
    // people_before) give the ceiling, never an exact number (PV-11).
    return { n: hi, exact: lo === hi };
}
