// relayHealth — the health check, in plain words, with its honest limit
// (D3).
//
// The check runs from wherever the publisher's phone is: it asks the
// hosting company whether the server exists and runs, asks the relay's
// management a signed question, and knocks on each way in. None of that
// can see what a phone inside the censored country sees. The screen
// says so once, plainly, and never turns "answers from here" into
// "works for your family".

import { Wizard } from './wizardCommands';
import type { RelayHealth } from './wizardCommands';
import { reAllowlist, withHelperIp } from './helperIp';
import { explainFailure, failureKey } from './failureText';
import type { Failure } from './failureText';

/** Rust refuses to re-run within this window unless forced; the badge
 *  goes back to the recorded state after it. */
export const HEALTH_FRESH_SECONDS = 600;

export function healthIsFresh(h: RelayHealth | null | undefined, nowUnix: number): boolean {
    if (!h || !h.checked_at_unix) return false;
    return nowUnix - h.checked_at_unix <= HEALTH_FRESH_SECONDS;
}

/** The only condition under which a relay may be shown green. */
export function checkedWorking(h: RelayHealth | null | undefined, nowUnix: number): boolean {
    return !!h && h.overall === 'working' && healthIsFresh(h, nowUnix);
}

export function nowUnix(): number {
    return Math.floor(Date.now() / 1000);
}

export function serverLineKey(s: RelayHealth['server']): string | null {
    switch (s) {
        case 'running':
        case 'starting':
        case 'stopped':
        case 'missing':
        case 'error':
            return `pub.health.server.${s}`;
        // No token stored, or a hosting company Daal cannot ask: say
        // nothing rather than "fine".
        default:
            return 'pub.health.server.not_checked';
    }
}

export function managementLineKey(h: RelayHealth): string {
    if (h.management === 'no_answer' && h.management_reason === 'address_may_have_changed') {
        return 'pub.health.mgmt.address_changed';
    }
    switch (h.management) {
        case 'answers':
        case 'no_answer':
        case 'refused':
        case 'too_old':
        case 'error':
            return `pub.health.mgmt.${h.management}`;
        default:
            return 'pub.health.mgmt.not_checked';
    }
}

const KNOWN_FAMILIES = new Set([
    'vless-reality',
    'websocket-tls',
    'naive',
    'anytls',
    'shadowsocks',
    'hysteria2',
    'tuic',
    'wireguard',
]);

/** A way, by the name every other screen uses (pattern 3.1: way names
 *  are data). An unknown family is "Another way". */
export function familyNameKey(family: string): string {
    return KNOWN_FAMILIES.has(family)
        ? `pub.health.family.${family.replace(/-/g, '_')}`
        : 'pub.health.family.other';
}

export function wayStateKey(state: RelayHealth['ways'][number]['state']): string {
    return `pub.health.way.${state}`;
}

export interface HealthLine {
    key: string;
    /** Substituted for {name} / {n} / {ip}. */
    name?: string;
    n?: number;
    ip?: string;
    /** F19: shown under Details only, never on the card (a way that does
     *  not answer because the address it was probed on is dead). */
    detailsOnly?: boolean;
    tone: 'good' | 'bad' | 'neutral';
    /** keys_match === false: serious, reads like E_RELAY_KEYS_CHANGED. */
    serious?: boolean;
}

/** Every plain line the panel shows, in order. */
export function healthLines(t: (k: string) => string, h: RelayHealth): HealthLine[] {
    const out: HealthLine[] = [];
    // F19: one address dead while the relay answers on another. First,
    // because it is the reason for the lines under it. The standby is
    // never named (a sealed standby stays private).
    const addrDead = h.address_problem === 'in_use_dead' && !!h.dead_address;
    if (addrDead) {
        out.push({ key: 'pub.health.addr.in_use_dead', ip: h.dead_address ?? '', tone: 'bad' });
    } else if (h.address_problem === 'in_use_wrong_server' && !!h.dead_address) {
        // Someone else holds the address people dial: serious.
        out.push({ key: 'pub.health.addr.in_use_wrong_server', ip: h.dead_address, tone: 'bad', serious: true });
    } else if (h.address_problem === 'standby_dead') {
        out.push({ key: 'pub.health.addr.standby_dead', tone: 'bad' });
    }
    const sk = serverLineKey(h.server);
    if (sk) {
        out.push({
            key: sk,
            tone: h.server === 'running' ? 'good' : h.server === 'not_checked' ? 'neutral' : 'bad',
        });
    }
    out.push({
        key: managementLineKey(h),
        tone: h.management === 'answers' ? 'good' : h.management === 'not_checked' ? 'neutral' : 'bad',
    });
    if (h.keys_match === false) {
        out.push({ key: 'pub.health.keys_changed', tone: 'bad', serious: true });
    }
    for (const w of h.ways ?? []) {
        out.push({
            key: wayStateKey(w.state),
            name: t(familyNameKey(w.family)),
            tone: w.state === 'answers' ? 'good' : w.state === 'not_testable_here' ? 'neutral' : 'bad',
            // The ways are probed on the dead address: the address line
            // says it once; each way stays under Details.
            ...(addrDead && w.state === 'no_answer' ? { detailsOnly: true } : {}),
        });
    }
    // The banner's own sentences (X-12): the card leaves one out only
    // while the banner above shows that same line (HealthPanel).
    const missing = h.people_missing ?? 0;
    if (missing > 0) {
        out.push({ key: missing === 1 ? 'pub.renew.banner.missing_one' : 'pub.renew.banner.missing', n: missing, tone: 'bad' });
    }
    if (h.everyone_missing === true) {
        out.push({ key: 'pub.renew.banner.everyone_missing', tone: 'bad' });
    }
    // Let in by the relay, unknown to this phone's list: people added on
    // another phone after the backup this list was restored from.
    if ((h.people_unknown ?? 0) > 0) {
        out.push({ key: 'pub.health.people_unknown', n: h.people_unknown ?? 0, tone: 'bad' });
    }
    return out;
}

// ---- the relay's own certificate (CERT-90D) and its release (M-NO-UPGRADE)

/** The visible certificate line shows from this many days left. */
export const CERT_WARN_DAYS = 30;
/** A relay that renews its certificate does so at 30 days left. With
 *  this many days or fewer, its renewal has failed for ten days, and the
 *  line shows for it too (review W3-3C-R7). */
export const CERT_RENEW_FAILED_DAYS = 20;

/**
 * What the publisher can do about a certificate that ends.
 *
 * `'disguise'`: changing the disguise makes the relay a new certificate
 * on the same key, and phones keep connecting with the copy they hold
 * (rig probe CERT-ANCHOR, outcome A). `'new_file'`: phones stop trusting
 * the copy in their file once it has ended, so people need a new file
 * (outcome B). Set from the probe's result in
 * build/finish/wave-3/handoff.md; see specs/relay-v1.7.0.md section 6.1.
 */
export type CertFix = 'disguise' | 'new_file';
export const CERT_FIX: CertFix = 'disguise';

/** Whole days until `notAfterUnix`, counted up: 30 days and one second
 *  is 31. Never below 0. A count, not a date: the lines that show it say
 *  "within", which is true for any time left in the day counted
 *  (review W3-3C-R2). */
export function certDaysLeft(notAfterUnix: number, nowUnix: number): number {
    return Math.max(0, Math.ceil((notAfterUnix - nowUnix) / 86400));
}

export interface CertLine {
    key: 'pub.health.cert.soon' | 'pub.health.cert.soon.one' | 'pub.health.cert.ended';
    days: number;
}

/**
 * The certificate line a person sees on the card, or null.
 *
 * Shown when the relay does not renew it and 30 days or fewer are left,
 * when it says it renews and 20 days or fewer are left (its renewal has
 * failed), and always once the date has passed. The date comes from the
 * check, so it works for a relay-v1.6.0 relay as well; a check without
 * it shows nothing.
 */
export function certLine(h: RelayHealth | null | undefined, nowUnix: number): CertLine | null {
    const at = h?.cert_not_after_unix;
    if (!h || typeof at !== 'number' || at <= 0) return null;
    if (at <= nowUnix) return { key: 'pub.health.cert.ended', days: 0 };
    const days = certDaysLeft(at, nowUnix);
    if (days > (h.cert_renews === true ? CERT_RENEW_FAILED_DAYS : CERT_WARN_DAYS)) return null;
    return { key: days <= 1 ? 'pub.health.cert.soon.one' : 'pub.health.cert.soon', days };
}

/** The Details lines about the certificate and the relay's software, in
 *  order, as `{key, n}`. Empty when the check said nothing about them. */
export function certAndReleaseDetails(
    h: RelayHealth | null | undefined,
    nowUnix: number,
    fix: CertFix = CERT_FIX,
): { key: string; n?: number }[] {
    const out: { key: string; n?: number }[] = [];
    if (!h) return out;
    const at = h.cert_not_after_unix;
    if (typeof at === 'number' && at > 0) {
        const shown = certLine(h, nowUnix) !== null;
        if (shown) {
            out.push({ key: fix === 'disguise' ? 'pub.health.cert.fix_detail' : 'pub.health.cert.new_file_detail' });
        }
        // The days left are already on the card when the line shows.
        if (at > nowUnix && !shown) {
            const n = certDaysLeft(at, nowUnix);
            out.push(n <= 1 ? { key: 'pub.health.cert.left.one' } : { key: 'pub.health.cert.left', n });
        }
        // Not while the line shows: a renewing relay that close to its
        // date has failed to renew.
        if (h.cert_renews === true && !shown) out.push({ key: 'pub.health.cert.renews' });
    }
    if (h.relay_older === true) {
        out.push({ key: 'pub.health.release.older' });
        out.push({ key: 'pub.health.release.older_detail' });
    }
    return out;
}

/**
 * Whether a disguise change costs nobody a new file, so the card may offer
 * "Change the disguise" for a certificate that ends (CERT-90D). The same
 * test as the disguise confirm: the pack names a refresh address; or there
 * is no file for everyone (else the confirm adds "The file for everyone
 * needs replacing.", reviews W3-LAST-APP-1 and REV-1) and either the
 * GitHub note covers everyone (`noteKind` 'nobody') or the relay has no
 * live people yet (its "No people on this relay yet." line, review
 * W3-REP-APP-1).
 * `liveRecipients` is null until the list has loaded, and `everyoneFile`
 * null until the files have: a list or a file that was never read is not
 * "no people".
 */
export function certHeals(
    mirrorsInPack: number,
    noteKind: string | null,
    liveRecipients: number | null,
    everyoneFile: boolean | null,
): boolean {
    if (mirrorsInPack > 0) return true;
    // The confirm adds "The file for everyone needs replacing." whenever
    // that file exists, after a note that covers everyone too (review
    // REV-1), so neither path heals while it exists or is unread.
    if (everyoneFile !== false) return false;
    return liveRecipients === 0 || noteKind === 'nobody';
}

/** `fmt` writes the number in the reader's digits (the panel passes
 *  `num` with its locale); without it, plain digits. */
export function renderLine(t: (k: string) => string, l: HealthLine, fmt: (n: number) => string = String): string {
    return t(l.key)
        .replace('{name}', l.name ?? '')
        .replace('{n}', fmt(l.n ?? 0))
        // An address reads left to right inside a right-to-left line.
        .replace('{ip}', l.ip ? `\u2066${l.ip}\u2069` : '');
}

/** Why the check itself could not run, in plain words: "Update the app"
 *  for a helper that predates the check, the custody / address
 *  sentences for those — "try again" only when nothing more is known. */
export function healthFailure(t: (k: string) => string, e: unknown): Failure {
    const f = explainFailure(t, e);
    return failureKey(e) === 'pub.fail.generic' ? { ...f, message: t('pub.health.could_not_check') } : f;
}

export interface HealthDeps {
    relayHealth: (op: number, force: boolean, probeStandby?: boolean) => Promise<RelayHealth>;
    /** This phone's address as stored for the relay, null if none. */
    storedHelperIp: (op: number) => Promise<string | null>;
    /** Re-detect this phone's address and store it; null if it could
     *  not be found. */
    reAllowlist: (op: number) => Promise<string | null>;
    withHelperIp: <T>(op: number, fn: () => Promise<T>) => Promise<T>;
}

const DEFAULT_DEPS: HealthDeps = {
    relayHealth: (op, force, probeStandby) => Wizard.relayHealth(op, force, probeStandby ?? false),
    storedHelperIp: (op) => Wizard.getHelperIp(op).catch(() => null),
    reAllowlist,
    withHelperIp,
};

// ---- F10: the last result per relay, shared between screens

/** The last health result per relay in this session. The relay page
 *  writes it; the relay list reads it on return, so the list never says
 *  "Not checked" for a relay the person just saw checked. */
const lastHealth = new Map<number, RelayHealth>();

export function rememberHealth(h: RelayHealth): void {
    const prev = lastHealth.get(h.operator_id);
    if (!prev || (h.checked_at_unix ?? 0) >= (prev.checked_at_unix ?? 0)) lastHealth.set(h.operator_id, h);
}

export function rememberedHealth(op: number): RelayHealth | null {
    return lastHealth.get(op) ?? null;
}

/** After a panic wipe (the operator database starts over and numbers
 *  relays from 1 again, so nothing remembered by id may stay), and in
 *  tests. */
export function forgetRememberedHealth(): void {
    lastHealth.clear();
}

/** Run the check once. When the management did not answer because this
 *  phone's address may have changed, detect it again with the existing
 *  helper and — only if it DID change — run the check once more, never
 *  more than once.
 *
 *  Only for a fresh result: a cached one must not turn every opening of
 *  a page into a forced check (a firewall rule opened and closed on the
 *  provider, per relay) for a relay that is simply down. And once the
 *  address is ruled out — unchanged, or the re-run with the new one does
 *  not answer either — the line no longer blames it. */
export async function checkHealth(
    op: number,
    force: boolean,
    deps: HealthDeps = DEFAULT_DEPS,
    /** The "Check now" press, and nothing else (F19). The forced re-run
     *  below carries the press it belongs to, never `force`. */
    checkNow = false,
): Promise<RelayHealth> {
    const done = (r: RelayHealth): RelayHealth => {
        rememberHealth(r);
        return r;
    };
    const h = await deps.withHelperIp(op, () => deps.relayHealth(op, force || checkNow, checkNow));
    if (h.management_reason !== 'address_may_have_changed' || h.from_cache) return done(h);
    const before = await deps.storedHelperIp(op);
    const fresh = await deps.reAllowlist(op);
    if (!fresh) return done(h);
    const ruledOut = (r: RelayHealth): RelayHealth =>
        r.management_reason === 'address_may_have_changed' ? { ...r, management_reason: 'timeout' } : r;
    if (fresh === before) return done(ruledOut(h));
    return done(ruledOut(await deps.relayHealth(op, true, checkNow)));
}

/** One relay after another, never in parallel: each opens a temporary
 *  firewall rule on its relay, and a phone on a slow line should not
 *  open five at once. A failure on one does not stop the next. */
export async function checkSequentially(
    ops: number[],
    check: (op: number) => Promise<RelayHealth>,
    onResult: (op: number, h: RelayHealth | null) => void,
): Promise<void> {
    for (const op of ops) {
        try {
            onResult(op, await check(op));
        } catch {
            onResult(op, null);
        }
    }
}

export function healthFixture(over: Partial<RelayHealth> = {}): RelayHealth {
    return {
        operator_id: 1,
        checked_at_unix: nowUnix(),
        from_cache: false,
        overall: 'working',
        server: 'running',
        management: 'answers',
        management_reason: '',
        keys_match: true,
        people_missing: 0,
        everyone_missing: false,
        ways: [
            { family: 'vless-reality', state: 'answers' },
            { family: 'websocket-tls', state: 'answers' },
            { family: 'hysteria2', state: 'not_testable_here' },
        ],
        details: [],
        ...over,
    };
}
