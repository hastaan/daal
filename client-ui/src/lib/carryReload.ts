// When the way list must be read again because a connect carried.
//
// The way list's history (each way's `measured` tries and its
// `healthPct` score) moves with every connect that carries, not only
// when the person adds or removes something. The pages read the list
// on their own events (a file added, a survey, a connect call that
// returned), and on Android the connect call returns when the VPN
// service starts, before the engine's verdict: the list read then is
// the one from before the try. Wave 11 walk: after "Use only this way"
// carried on the standby, the way's row still read "Tries 0 of 1
// worked" with no score.
//
// So the list is read on the poll that first sees a new way up, and on
// the one after it (the engine writes its memory of the try just after
// it says connected). Never on every poll: twice per way that comes up.

/** What the last poll saw: the way up (`null`: none; `undefined`: no
 *  poll yet), and whether the next poll reads the list again. */
export interface CarryWatch {
    up: string | null | undefined;
    again: boolean;
}

export const CARRY_START: CarryWatch = { up: undefined, again: false };

export function carryReload(
    prev: CarryWatch,
    s: { state?: string; activeRoute?: { routeId: string } | null },
): { next: CarryWatch; reload: boolean } {
    const up = s.state === 'connected' ? s.activeRoute?.routeId ?? null : null;
    const moved = prev.up !== undefined && up !== null && up !== prev.up;
    return { next: { up, again: moved }, reload: moved || prev.again };
}
