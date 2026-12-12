// adviceText — the advice panel's text layer, extracted so it can be
// tested without a renderer (the same split as rebuildPlan.ts).
//
// EVERY FUNCTION HERE ANSWERS ONE QUESTION: what does a Farsi operator
// read? The recommender computes the whole substance of that panel in
// Go — which rung, why, what was seen, what could not be seen — and Go
// builds it in English. Rendering it gave a Farsi reader a translated
// frame around untranslated content, on a screen where three of the six
// rungs DESTROY the relay and provisioning has no rollback.
//
// So the Go side emits a stable CODE beside each English sentence, and
// every lookup below has the same shape: key the code, and fall back to
// the English prose when the catalog does not carry it. The fallback is
// the designed degradation, not an oversight — a rule or an absence
// added in Go must show up as an English sentence, never as a blank or
// a bare key. `translate` returns the key itself on a total miss, which
// is what makes the miss detectable here instead of silent.

import type { RelayHealth, RotationRecommendation } from './wizardCommands';
import { healthIsFresh, nowUnix } from './relayHealth';

/** A translator: `t(key)` returns the key itself when neither catalog
 *  carries it, which is what every fallback below tests for. */
export type T = (k: string) => string;

/** Human name for a rung. The Go side has `Level.String()` but it is a
 *  log-line rendering, not translated copy. */
export function levelKey(level: string): string {
    switch (level) {
        case 'L1':
            return 'pub.danger.advice.level.l1';
        case 'L2':
            return 'pub.danger.advice.level.l2';
        case 'L3':
            return 'pub.danger.advice.level.l3';
        case 'L4':
            return 'pub.danger.advice.level.l4';
        case 'L5':
            return 'pub.danger.advice.level.l5';
        case 'L6':
            return 'pub.danger.advice.level.l6';
        default:
            return 'pub.danger.advice.level.unknown';
    }
}

export function confidenceKey(c: string): string {
    switch (c) {
        case 'high':
            return 'pub.danger.advice.confidence.high';
        case 'medium':
            return 'pub.danger.advice.confidence.medium';
        default:
            return 'pub.danger.advice.confidence.low';
    }
}

/**
 * One absence, in the operator's own language where Daal has a
 * sentence for it.
 *
 * The recommender emits English prose plus a stable code per entry. The
 * absences are the half of this panel that carries its honesty — they
 * are what distinguishes "checked and fine" from "never measured" — so
 * they are the last thing that should reach a Farsi reader in English.
 *
 * Falls back to the Go prose when the catalog has no key for the code,
 * which is the intended degradation: a NEW absence must show up as an
 * English sentence, never vanish. `translate` returns the key on a
 * miss, so a miss is detectable rather than silent.
 */
export function absentText(
    t: T,
    code: string | undefined,
    prose: string,
): string {
    if (!code) return prose;
    const key = `pub.danger.advice.absent.${code}`;
    const s = t(key);
    return s === key ? prose : s;
}

/**
 * The recommendation's reason, in the operator's own language.
 *
 * This is the sentence the whole panel is for. It is the substance of
 * the answer — what Daal thinks is wrong and why — and three of the six
 * rungs it can point at DESTROY the relay. An operator deciding whether
 * to rebuild was reading it in English, inside a Farsi frame.
 *
 * Same shape as `absentText`, and for the same reason: the Go side
 * emits a stable code per rule and the English prose beside it, the
 * catalog carries a sentence per code, and a code the catalog does not
 * know falls back to the prose. `{detail}` takes the untranslatable
 * fragment — a provider's note, or the list of inputs that matched no
 * rung — which stays as Go wrote it. A Farsi sentence with an English
 * parenthetical beats an English paragraph.
 */
export function reasonText(
    t: T,
    rec: RotationRecommendation,
): string {
    if (!rec.reason_code) return rec.reason;
    const key = `pub.danger.advice.reason.${rec.reason_code}`;
    const s = t(key);
    if (s === key) return rec.reason;
    return s.replace('{detail}', rec.reason_detail ?? '');
}

/**
 * One evidence term — a classification or a network signal — as a
 * phrase rather than an identifier.
 *
 * These arrive as the closed diagnostics vocabulary (`tcp_reset`,
 * `udp_collapsed`), which is unreadable to most operators in ANY
 * language, and this app has already written that vocabulary out in
 * both languages for the recipient-side cooldown copy. Reuse those
 * keys: a second translation of `tcp_reset` under a publisher-only
 * namespace is a second thing to keep in step, and the two would drift.
 *
 * An unknown term renders as the raw identifier, which is honest — it
 * is exactly what `Evidence.Unrecognised` will also be naming — and
 * keeps a new classification visible instead of blank.
 */
export function termText(t: T, term: string): string {
    const key = `cooldown.${term}`;
    const s = t(key);
    return s === key ? term : s;
}

/** The same, as the comma-joined list the catalog strings interpolate.
 *  `, ` matches how the override rungs are already joined below, in
 *  both languages. */
export function termList(t: T, terms: string[]): string {
    return terms.map((x) => termText(t, x)).join(', ');
}

// ---- the relay's own health (HELP-CHOOSE-BLIND) ------------------------
//
// The recommender reads what THIS phone's engine recorded while
// connecting. On the walk it answered "Daal found no record of a failed
// connection." while the health card on the same page said "Not working
// · Address 49.12.115.59 does not answer." Both were true, and the
// answer to "Help me choose" was useless. The health check is the
// freshest fact this page has about the relay, so it is read first: a
// dead address, a dead standby or ways that fail while the address
// answers decide the advice; a relay that answers leaves it to the
// recorded failures, and says it answers when there are none.

/** What the last health check says about which change helps. null: the
 *  check says nothing that picks a change (not checked, the server
 *  itself is down, nothing answers from here at all). */
export type HealthAdvice =
    | { k: 'in_use_dead'; ip: string; standbyAnswers?: boolean }
    | { k: 'in_use_wrong_server'; ip: string }
    | { k: 'standby_dead' }
    | { k: 'ways_failing' }
    | { k: 'working' };

/** What the page knows besides the check: the addresses the relay is on
 *  now (the operator record's `public_ip` / `public_ipv6`), and the
 *  clock. */
export interface HealthAdviceCtx {
    inUse?: readonly string[];
    now?: number;
}

export function adviceFromHealth(h: RelayHealth | null | undefined, ctx: HealthAdviceCtx = {}): HealthAdvice | null {
    if (!h || h.overall === 'unknown' || !(h.checked_at_unix > 0)) return null;
    // An old check is not a fact to act on (the health card's own 600 s
    // rule): a stale "does not answer" would advise renting an address
    // for a relay that was already fixed (review C-safety-2).
    if (!healthIsFresh(h, ctx.now ?? nowUnix())) return null;
    // A check of an address the relay has since left (an address change
    // or a switch finished after it): it says nothing about the relay now.
    const inUse = (ctx.inUse ?? []).filter((a) => !!a);
    const deadIsCurrent = (ip: string) => inUse.length === 0 || inUse.includes(ip);
    if ((h.address_problem === 'in_use_dead' || h.address_problem === 'in_use_wrong_server') && h.dead_address) {
        if (!deadIsCurrent(h.dead_address)) return null;
    }
    // The address people dial is the problem: change it, or switch to a
    // standby that answers (it costs nothing more, review C-safety-3).
    if (h.address_problem === 'in_use_dead' && h.dead_address) {
        return standbyAnswers(h)
            ? { k: 'in_use_dead', ip: h.dead_address, standbyAnswers: true }
            : { k: 'in_use_dead', ip: h.dead_address };
    }
    if (h.address_problem === 'in_use_wrong_server' && h.dead_address) {
        return { k: 'in_use_wrong_server', ip: h.dead_address };
    }
    if (h.address_problem === 'standby_dead') return { k: 'standby_dead' };
    // The relay answers on its address, and some ways in do not: the
    // disguise (and the ways) are what to change, not the address.
    const ways = Array.isArray(h.ways) ? h.ways : [];
    if (h.management === 'answers' && ways.some((w) => w.state === 'no_answer' || w.state === 'wrong_server')) {
        return { k: 'ways_failing' };
    }
    if (h.overall === 'working') return { k: 'working' };
    return null;
}

/** The standby address answered this check. A sealed standby the check
 *  left alone is `not_checked`: not known, so not offered. */
function standbyAnswers(h: RelayHealth): boolean {
    const addrs = Array.isArray(h.addresses) ? h.addresses : [];
    return addrs.some((a) => a.role === 'standby' && (a.mgmt === 'answers' || a.data === 'answers'));
}

/** What the advice card shows: a rung (with how sure), one line, an
 *  optional step, and whether the recommender's own answer is the card. */
export interface AdviceView {
    /** 'L2' | 'L3' | ... or null for no headline. */
    level: string | null;
    confidence: string;
    /** The visible line: a catalog key, `{ip}` filled from `ip`. */
    line: { key: string; ip?: string } | null;
    /** A step under the line, a catalog key. */
    step: string | null;
    /** The recommender's answer stands (health said nothing that wins). */
    fromRecommender: boolean;
}

export function adviceView(health: HealthAdvice | null, rec: RotationRecommendation | null): AdviceView {
    const fromRec: AdviceView = { level: null, confidence: 'low', line: null, step: null, fromRecommender: true };
    switch (health?.k) {
        case 'in_use_dead':
            if (health.standbyAnswers) {
                return {
                    level: null,
                    confidence: 'low',
                    line: { key: 'pub.health.addr.in_use_dead', ip: health.ip },
                    step: 'pub.danger.advice.health.use_standby',
                    fromRecommender: false,
                };
            }
            return {
                level: 'L3',
                confidence: 'high',
                line: { key: 'pub.health.addr.in_use_dead', ip: health.ip },
                step: null,
                fromRecommender: false,
            };
        case 'in_use_wrong_server':
            return {
                level: 'L3',
                confidence: 'high',
                line: { key: 'pub.health.addr.in_use_wrong_server', ip: health.ip },
                step: null,
                fromRecommender: false,
            };
        case 'standby_dead':
            return {
                level: null,
                confidence: 'low',
                line: { key: 'pub.health.addr.standby_dead' },
                step: 'pub.danger.advice.health.standby_dead',
                fromRecommender: false,
            };
        case 'ways_failing':
            return {
                level: 'L2',
                confidence: 'medium',
                line: { key: 'pub.danger.advice.health.ways_failing' },
                step: null,
                fromRecommender: false,
            };
        case 'working':
            // Recorded failures still count: the relay answering from
            // here says nothing about a network inside the country.
            if (rec?.grounded === true) return fromRec;
            return {
                level: null,
                confidence: 'low',
                line: { key: 'pub.danger.advice.health.working' },
                step: null,
                fromRecommender: false,
            };
        default:
            return fromRec;
    }
}
