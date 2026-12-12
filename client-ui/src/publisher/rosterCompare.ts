// rosterCompare — what "Compare the list with the relay" says (F10).
//
// The relay knows people only by their relay name (`r1`, `r2`, ...): the
// list compared used to be Daal addresses on one side and relay names on
// the other, so it said "The lists differ" every time, and said it with
// the green tick of a success. The comparison is made by the wizard now
// (`recipient_book::compare_roster`), by name, with the everyone-file
// user (`r0`) never counted as a person. This turns its answer into the
// one line the result shows, and says whether that line is a success.

import type { RosterCompare } from './wizardCommands';

export interface CompareLine {
    /** 'ok': the lists match. 'warn': a real difference, never green. */
    kind: 'ok' | 'warn';
    message: string;
}

export function compareLine(
    t: (k: string) => string,
    c: RosterCompare,
    n: (x: number) => string = String,
): CompareLine {
    const here = Array.isArray(c?.only_here) ? c.only_here.length : 0;
    const relay = Array.isArray(c?.only_relay) ? c.only_relay.length : 0;
    if (here === 0 && relay === 0) return { kind: 'ok', message: t('pub.details.compare.same') };
    return {
        kind: 'warn',
        message: t('pub.details.compare.differ')
            .replace('{onlyLocal}', n(here))
            .replace('{onlyRemote}', n(relay)),
    };
}
