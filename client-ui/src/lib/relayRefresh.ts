// relayRefresh — "Check for a new address": ask the engine to look for a
// newer signed relay file now (core/abi/relaypack_recover.go,
// engine_relaypack_refresh). The answer is one closed outcome word; the
// page turns it into one plain line.

import { invoke } from '@tauri-apps/api/core';

export type RefreshOutcome =
    | 'updated'
    | 'unchanged'
    | 'unreachable'
    | 'rejected'
    /** A signed answer was refused only for the phone's date (CLOCK-REASON). */
    | 'clock'
    | 'tunnel_required'
    | 'rate_limited'
    | 'no_endpoints'
    | 'unknown_pack'
    | 'in_progress'
    | 'cancelled'
    | 'unavailable';

export interface RefreshAnswer {
    outcome: RefreshOutcome;
    retryAfterS: number;
}

const KNOWN: ReadonlySet<string> = new Set([
    'updated',
    'unchanged',
    'unreachable',
    'rejected',
    'clock',
    'tunnel_required',
    'rate_limited',
    'no_endpoints',
    'unknown_pack',
    'in_progress',
    // A connect, a disconnect, a route picked by hand or shutdown cut the
    // walk short (core/abi/relaypack_recover.go). Not "this version
    // cannot check".
    'cancelled',
]);

export function parseRefresh(body: string): RefreshAnswer {
    try {
        const v = JSON.parse(body) as { outcome?: unknown; retry_after_s?: unknown };
        const o = typeof v.outcome === 'string' && KNOWN.has(v.outcome) ? (v.outcome as RefreshOutcome) : 'unavailable';
        const r = typeof v.retry_after_s === 'number' && v.retry_after_s > 0 ? Math.round(v.retry_after_s) : 0;
        return { outcome: o, retryAfterS: r };
    } catch {
        return { outcome: 'unavailable', retryAfterS: 0 };
    }
}

/** How long the "Looking for a new address…" toast stays: 0 = until the
 *  answer replaces it. A walk for a file with no mirror runs the ladder,
 *  up to about 175 s per file and three files (core/refresh ladder.go
 *  ladderBudget), so any fixed time would end before the walk (E5). */
export const LOOKING_TOAST_MS = 0;

/** "" = every held relay file. Never throws: an old engine or a failed
 *  call is 'unavailable'. */
export async function checkForNewAddress(relayPackId = ''): Promise<RefreshAnswer> {
    try {
        return parseRefresh(await invoke<string>('relaypack_refresh', { relayPackId }));
    } catch {
        return { outcome: 'unavailable', retryAfterS: 0 };
    }
}

/** How long the answer stays (F14): the default 3.5 s toast was gone
 *  before a person looking away during a ~12 s walk looked back. */
export const ANSWER_TOAST_MS = 8000;

/** The i18n key and toast tone for an answer. "No new address" carries
 *  the time it was said ({time}), so a line seen late is not mistaken
 *  for a new answer. */
export function refreshMessage(a: RefreshAnswer): { key: string; tone: 'good' | 'neutral' | 'bad' } {
    switch (a.outcome) {
        case 'updated':
            return { key: 'files.refresh.updated', tone: 'good' };
        case 'unchanged':
            return { key: 'files.refresh.unchanged_at', tone: 'neutral' };
        case 'tunnel_required':
            return { key: 'files.refresh.while_connected', tone: 'neutral' };
        case 'rate_limited':
        case 'in_progress':
            return { key: 'files.refresh.wait', tone: 'neutral' };
        case 'no_endpoints':
        case 'unknown_pack':
            return { key: 'files.refresh.no_channel', tone: 'neutral' };
        case 'cancelled':
            return { key: 'files.check.cancelled', tone: 'neutral' };
        case 'rejected':
            return { key: 'files.refresh.rejected', tone: 'bad' };
        case 'clock':
            return { key: 'files.refresh.clock', tone: 'bad' };
        case 'unreachable':
            return { key: 'files.refresh.unreachable', tone: 'bad' };
        default:
            return { key: 'files.refresh.unavailable', tone: 'bad' };
    }
}
