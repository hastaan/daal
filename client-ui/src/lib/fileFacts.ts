// What the Files tab says about one file and the ways inside it, from
// what the engine sent — pure functions, tested without a webview.
//
// The file card and its sheet used to name each way by the nickname the
// publisher's relay gave it ("r1", "r2"…) and put the same green tick on
// every one: nothing a person could use. They now say, per way, the
// KIND of connection (its protocol family: "VLESS Reality",
// "Hysteria 2" — names people in Iran know from V2Ray apps) and what
// Daal has seen of it on the network the phone is on now.
//
// Nothing here guesses:
//   * "here" is only ever said from a `measured` block, and the backends
//     drop that block when it is not about the network the device is on
//     now (lib/measured.ts rowForThisNetwork). No block: no claim.
//   * `healthPct` undefined is "not measured yet", never 0.
//   * `proven` says it carried at least once, somewhere: "Worked
//     before", not "works here".
import type { MeasuredGrade, PublisherTreeRow, RouteDisplayRow } from '../contract/D2Contract';
import type { RowState } from './networkRows';
import { restingNow } from './networkRows';
import { lapsedHere, silentHere, worksHere } from './measured';
import { familyName, meaningfulNickname, type KindOf } from './familyName';

// Shared with Home and the way chooser: one name per kind everywhere.
export { familyName, meaningfulNickname };

type T = (k: string) => string;

/** The family token as i18n keys spell it ("vless-reality" → "vless_reality"). */
function famKey(family: string): string {
    return family.trim().toLowerCase().replace(/[-\s]/g, '_');
}

function lookup(t: T, key: string): string | undefined {
    const v = t(key);
    return v && v !== key ? v : undefined;
}

/** One plain paragraph about the kind: the dated Iran caveat where one
 *  is owed (family.*.about: Hysteria 2), else the long help line the
 *  Files tab already had for the less usual ones (network.family.*.help),
 *  else a short one of our own (files.fam.*.about). `undefined` when
 *  none. A route through Cloudflare says so first, in one line
 *  (route.label.ws_cdn.help); pass the route to get it. */
export function familyAbout(t: T, kind: KindOf): string | undefined {
    const family = typeof kind === 'string' ? kind : kind?.family;
    if (!family) return undefined;
    const k = famKey(family);
    const about = lookup(t, `family.${k}.about`) ?? lookup(t, `files.fam.${k}.about`) ?? lookup(t, `network.family.${k}.help`);
    const cdn = typeof kind === 'object' && kind.viaCdn === true && k === 'websocket_tls' ? lookup(t, 'route.label.ws_cdn.help') : undefined;
    return cdn ?? about;
}

/** Ways of one kind are counted together; a route through Cloudflare is
 *  its own kind for that ("WebSocket TLS · Cloudflare", not "· 2"). */
function kindGroup(r: RouteDisplayRow): string {
    return r.viaCdn ? `${famKey(r.family)}#cdn` : famKey(r.family);
}

export interface WayTitle {
    /** "VLESS Reality", or "VLESS Reality · 2" when the file holds two. */
    title: string;
    /** The file's own name for it, when meaningful. */
    nickname?: string;
}

/** The title of every way of a file, by route id. Two ways of one kind
 *  are told apart by their place among that kind: "· 1", "· 2". */
export function wayTitles(t: T, routes: readonly RouteDisplayRow[], locale = 'en'): Map<string, WayTitle> {
    const total = new Map<string, number>();
    for (const r of routes) total.set(kindGroup(r), (total.get(kindGroup(r)) ?? 0) + 1);
    const seen = new Map<string, number>();
    const out = new Map<string, WayTitle>();
    for (const r of routes) {
        const k = kindGroup(r);
        const name = familyName(t, r);
        const n = (seen.get(k) ?? 0) + 1;
        seen.set(k, n);
        const title = (total.get(k) ?? 1) > 1 ? `${name} · ${digits(n, locale)}` : name;
        const nickname = meaningfulNickname(r, name);
        out.set(r.routeId, nickname ? { title, nickname } : { title });
    }
    return out;
}

const FA = ['۰', '۱', '۲', '۳', '۴', '۵', '۶', '۷', '۸', '۹'];
function digits(n: number | string, locale: string): string {
    const s = String(n);
    return locale === 'fa' ? s.replace(/[0-9]/g, (d) => FA[Number(d)]).replace(/\./g, '٫') : s;
}

// ---- one way ------------------------------------------------------------

/** "Ask for a new file." — the step the connect refusal needs_new_file
 *  asks for, said on a way and a file that cannot be used until its file
 *  is imported again. */
const NEEDS_FILE_KEY = 'auto.verdict.all_need_new_file.do';

/** What one way's row says, first match wins:
 *    in_use      the engine has it up and proved
 *    checking    the engine is proving it
 *    lost        the engine has it running and it stopped carrying:
 *                "Reconnecting…", as Home says (wave 11: "Connecting…"
 *                here while the engine only waited was not true)
 *    needs_file  refused until its file is imported again (needsNewFile)
 *    unsupported this build cannot dial the kind
 *    resting     in its cooldown now
 *    good/ok/slow/failing/untried   the engine's grade on THIS network
 *    proven      no word about this network, but it carried before
 *    unknown     nothing known: the row claims nothing */
export type WayState =
    | 'in_use'
    | 'checking'
    | 'lost'
    | 'needs_file'
    | 'unsupported'
    | 'resting'
    | MeasuredGrade
    | 'untried'
    | 'no_answer'
    | 'proven'
    | 'none';

export function wayState(r: RouteDisplayRow, st: RowState, nowMs: number): WayState {
    if (st === 'connected') return 'in_use';
    if (st === 'lost') return 'lost';
    if (st === 'checking') return 'checking';
    if (r.needsNewFile === true) return 'needs_file';
    if (r.familyMaturity === 'unsupported') return 'unsupported';
    if (restingNow(r, nowMs)) return 'resting';
    // Worked here, and the latest check here failed: "worked before",
    // not its old grade (REUSED-IP-ALIVE).
    if (lapsedHere(r.measured)) return 'proven';
    // Tried here in a pass where nothing answered, never carried here:
    // not "not tried", and not a failure either (wave 11 walk).
    if (silentHere(r.measured)) return 'no_answer';
    const g = r.measured?.grade;
    if (g === 'unknown') return 'untried';
    if (g) return g;
    return r.proven ? 'proven' : 'none';
}

export type Glyph = 'ok' | 'warn' | 'bad' | 'busy' | 'off' | 'none';

export function wayGlyph(s: WayState): Glyph {
    switch (s) {
        case 'in_use':
        case 'good':
        case 'ok':
            return 'ok';
        case 'checking':
        case 'lost':
            return 'busy';
        case 'slow':
        case 'resting':
            return 'warn';
        case 'failing':
        case 'needs_file':
            return 'bad';
        case 'unsupported':
            return 'off';
        default:
            return 'none';
    }
}

/** The short words under a way's title, or `undefined` for none. A
 *  resting way's time is added by the caller (it needs the clock). */
export function wayStateKey(s: WayState): string | undefined {
    switch (s) {
        case 'in_use':
            return 'network.in_use';
        case 'checking':
            return 'conn.headline_connecting';
        case 'lost':
            return 'conn.headline_lost';
        case 'needs_file':
            return NEEDS_FILE_KEY;
        case 'unsupported':
            return 'files.way.unsupported';
        case 'resting':
            return 'files.way.resting_until';
        case 'good':
        case 'ok':
        case 'slow':
        case 'failing':
            return `measure.grade.${s}`;
        case 'untried':
            return 'measure.grade.unknown';
        case 'no_answer':
            return 'measure.grade.no_answer';
        case 'proven':
            return 'files.state.proven';
        default:
            return undefined;
    }
}

/** Seconds with one decimal: "0.4 s" / «۰٫۴ ثانیه». Under 0.1 s it is
 *  "0.1 s" — a time was measured, and "0.0" would read as none. */
export function setupText(t: T, locale: string, ms: number | undefined): string | undefined {
    if (typeof ms !== 'number' || !Number.isFinite(ms) || ms <= 0) return undefined;
    const s = Math.max(0.1, Math.round(ms / 100) / 10);
    const n = s >= 10 ? String(Math.round(s)) : s.toFixed(1);
    return t('files.way.setup').replace('{n}', digits(n, locale));
}

/** The health meter's colour, or `undefined` when there is no score. */
export function healthTone(pct: number | undefined): 'good' | 'warn' | 'bad' | undefined {
    if (typeof pct !== 'number' || !Number.isFinite(pct)) return undefined;
    return pct >= 70 ? 'good' : pct >= 40 ? 'warn' : 'bad';
}

/** The colour of a way's score bars. The score is the route's durable
 *  health, the same on every network, and a deleted relay keeps a high
 *  one, so green bars may sit only beside a green dot (glyph 'ok'). Any
 *  other state ("Worked before", "Not tried here yet", needs a new file,
 *  resting, slow, failing, checking, unsupported, none) turns green bars
 *  grey ('neutral', fill kept). Amber and red stay: a low score never
 *  says more than the row. `undefined` when there is no score. */
export function scoreTone(pct: number | undefined, s: WayState): 'good' | 'warn' | 'bad' | 'neutral' | undefined {
    const tone = healthTone(pct);
    if (tone === undefined) return undefined;
    return tone === 'good' && wayGlyph(s) !== 'ok' ? 'neutral' : tone;
}

/** The badge for the kind's maturity: experimental, or not dialable by
 *  this build. Stable and unknown grades get none. */
export function maturityBadgeKey(r: Pick<RouteDisplayRow, 'familyMaturity'>): string | undefined {
    if (r.familyMaturity === 'experimental') return 'files.way.experimental';
    if (r.familyMaturity === 'unsupported') return 'files.way.unsupported_short';
    return undefined;
}

// ---- one file -----------------------------------------------------------

export type FileState =
    | 'revoked'
    | 'checking'
    | 'lost'
    | 'in_use'
    | 'works'
    | 'resting'
    | 'failing'
    | 'some_failed'
    | 'no_answer'
    | 'untried'
    | 'needs_file'
    | 'unsupported'
    | 'proven'
    | 'none';

/** The one state of a file, as its card shows it:
 *    revoked      the sender took it back
 *    in_use       one of its ways is up (checking: being proved; lost:
 *                 running and stopped carrying, "Reconnecting…")
 *    needs_file   no way is left once those refused until the file is
 *                 imported again (needsNewFile) are set aside, and there
 *                 is one such way: "Ask for a new file."
 *    works        one of its ways carried on THIS network
 *    resting      every way it could use is resting
 *    failing      every way tried here failed, and none is left untried
 *    some_failed  some failed here, none worked, others not tried yet
 *    no_answer    none worked or failed here; some got no answer here in a
 *                 pass where nothing answered (forgiven, not a failure)
 *    untried      the engine knows this network and tried none of them
 *    unsupported  this build can dial none of its ways
 *    proven       no word about this network, but a way carried before
 *    none         nothing known */
export function fileState(
    p: Pick<PublisherTreeRow, 'cells' | 'revoked'>,
    activeRouteId: string | null,
    stateOf: (routeId: string) => RowState,
    nowMs: number,
): FileState {
    if (p.revoked) return 'revoked';
    const routes = p.cells.flatMap((c) => c.routes);
    const mine = routes.find((r) => r.routeId === activeRouteId);
    if (mine) {
        const st = stateOf(mine.routeId);
        return st === 'lost' ? 'lost' : st === 'checking' ? 'checking' : 'in_use';
    }
    if (routes.length === 0) return 'none';
    const live = routes.filter((r) => r.needsNewFile !== true);
    if (live.length === 0) return 'needs_file';
    const usable = live.filter((r) => r.familyMaturity !== 'unsupported');
    if (usable.length === 0) return routes.length > live.length ? 'needs_file' : 'unsupported';
    // "Works here" only for a way whose latest check here carried
    // (lib/measured.ts worksHere): one that worked and has just failed is
    // counted with the failed ones, and a file of nothing else "worked
    // before" (REUSED-IP-ALIVE).
    if (usable.some((r) => worksHere(r.measured))) return 'works';
    const free = usable.filter((r) => !restingNow(r, nowMs));
    if (free.length === 0) return 'resting';
    const withBlock = usable.filter((r) => r.measured !== undefined);
    if (withBlock.length > 0) {
        const failed = withBlock.filter((r) => r.measured!.grade === 'failing').length;
        const lapsed = withBlock.filter((r) => lapsedHere(r.measured)).length;
        const bad = failed + lapsed;
        const silent = withBlock.filter((r) => silentHere(r.measured)).length;
        const untried = usable.length - bad - silent;
        // A way that worked here and has just failed reads "Worked before"
        // on its row, so the card does not call it failed: "Some failed
        // here" only when a way's grade here is failing and others are
        // untried (walk 2026-12-12, wave 9: a deleted relay's card said
        // "Some failed here" above rows of "Worked before" and "Not tried
        // here yet").
        if (bad > 0) {
            // A way with no answer here is no failure: it keeps "some".
            if (failed > 0 && untried + silent > 0) return 'some_failed';
            return lapsed > 0 ? 'proven' : 'failing';
        }
        if (silent > 0) return 'no_answer';
        return 'untried';
    }
    return usable.some((r) => r.proven) ? 'proven' : 'none';
}

/** Where a file stands in the list: the one carrying traffic first,
 *  then the ones that work here, resting, untried, the rest. */
export function fileOrder(s: FileState): number {
    const order: FileState[] = ['in_use', 'checking', 'lost', 'works', 'proven', 'resting', 'some_failed', 'no_answer', 'untried', 'none', 'failing', 'needs_file', 'unsupported', 'revoked'];
    const i = order.indexOf(s);
    return i < 0 ? order.length : i;
}

/** The disc is filled only for the file in use: "works here" is the
 *  same tick as an outline, so the one carrying traffic stands out. */
export function fileGlyphVariant(s: FileState): 'filled' | 'outline' {
    return s === 'works' ? 'outline' : 'filled';
}

export function fileGlyph(s: FileState): Glyph {
    switch (s) {
        case 'in_use':
        case 'works':
            return 'ok';
        case 'checking':
        case 'lost':
            return 'busy';
        case 'resting':
        case 'some_failed':
            return 'warn';
        case 'failing':
        case 'revoked':
        case 'needs_file':
            return 'bad';
        case 'unsupported':
            return 'off';
        default:
            return 'none';
    }
}

export type Tone = 'good' | 'warn' | 'bad' | 'neutral';

/** The card's badge: its words and colour, or `undefined` for none. */
export function fileBadge(s: FileState): { key: string; tone: Tone } | undefined {
    switch (s) {
        case 'revoked':
            return { key: 'files.state.revoked', tone: 'bad' };
        case 'checking':
            return { key: 'files.state.checking', tone: 'neutral' };
        case 'lost':
            return { key: 'conn.headline_lost', tone: 'warn' };
        case 'in_use':
            return { key: 'network.in_use', tone: 'good' };
        case 'works':
            return { key: 'files.state.works', tone: 'good' };
        case 'resting':
            return { key: 'network.resting', tone: 'warn' };
        case 'failing':
            return { key: 'files.state.failing', tone: 'bad' };
        case 'some_failed':
            return { key: 'files.state.some_failed', tone: 'warn' };
        case 'no_answer':
            return { key: 'measure.grade.no_answer', tone: 'neutral' };
        case 'untried':
            return { key: 'measure.grade.unknown', tone: 'neutral' };
        case 'needs_file':
            return { key: NEEDS_FILE_KEY, tone: 'bad' };
        case 'unsupported':
            return { key: 'files.state.unsupported', tone: 'neutral' };
        case 'proven':
            return { key: 'files.state.proven', tone: 'neutral' };
        default:
            return undefined;
    }
}

export type FamilyMark = 'good' | 'warn' | 'bad' | 'off' | 'none';

export interface FamilyTagRow {
    family: string;
    name: string;
    count: number;
    /** What Daal has seen of this kind here: some carried (good), all
     *  tried failed (bad), all resting (warn), not dialable (off), or
     *  nothing known (none). */
    mark: FamilyMark;
}

/** The kinds of connection in a file, once each, in the file's order,
 *  with how many ways of each and one mark for how the kind does here. */
export function familyTags(
    t: T,
    routes: readonly RouteDisplayRow[],
    activeRouteId: string | null,
    nowMs: number,
): FamilyTagRow[] {
    const order: string[] = [];
    const by = new Map<string, RouteDisplayRow[]>();
    for (const r of routes) {
        const k = kindGroup(r);
        if (!by.has(k)) {
            by.set(k, []);
            order.push(k);
        }
        by.get(k)!.push(r);
    }
    return order.map((k) => {
        const list = by.get(k)!;
        let mark: FamilyMark = 'none';
        if (list.some((r) => r.routeId === activeRouteId) || list.some((r) => worksHere(r.measured))) {
            mark = 'good';
        } else if (list.every((r) => r.familyMaturity === 'unsupported')) {
            mark = 'off';
        } else if (list.every((r) => restingNow(r, nowMs))) {
            mark = 'warn';
        } else if (list.every((r) => r.measured?.grade === 'failing')) {
            mark = 'bad';
        }
        return { family: list[0].family, name: familyName(t, list[0]), count: list.length, mark };
    });
}

/** The earliest time a resting way of these comes back, or `undefined`. */
export function restingUntilMs(routes: readonly RouteDisplayRow[], nowMs: number): number | undefined {
    let best: number | undefined;
    for (const r of routes) {
        if (!restingNow(r, nowMs) || r.cooldownUntilUnixMs === undefined) continue;
        if (best === undefined || r.cooldownUntilUnixMs < best) best = r.cooldownUntilUnixMs;
    }
    return best;
}

/** "4 ways" / "1 way", in the page's digits. */
export function waysCountText(t: T, locale: string, n: number): string {
    return t(n === 1 ? 'files.card.ways_one' : 'files.card.ways').replace('{n}', digits(n, locale));
}

export { digits as localNumber };
