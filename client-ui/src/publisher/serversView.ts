// serversView — the pure rules of the Servers page, the wizard's server
// list and the "N servers not on this phone" line (server visibility,
// spec §6.1).
//
// The shell decides where each server stands (`place`) and whether it
// may be deleted or picked (`can_delete`, `can_pick`); it checks again
// at press time. Nothing here widens those verdicts: `canDeleteRow`
// only ANDs them with the account's own flags, so a partial read, an
// old helper or a running change never shows a Delete.

import { isolate, sep } from '../lib/format';
import { toFaDigits } from '../lib/i18n';
import { money } from './addons/addonErrors';
import type {
    CurrencyCents,
    LeftoverRow,
    ServerDeleteReport,
    ServerRow,
    ServersAccount,
    ServersReminder,
} from './wizardCommands';

type T = (k: string) => string;

/** "Hetzner", not the raw token "hetzner". */
export function providerLabel(t: T, provider: string): string {
    const k = `pub.danger.rebuild.provider.name.${provider}`;
    const v = t(k);
    if (v && v !== k) return v;
    return provider ? provider.charAt(0).toUpperCase() + provider.slice(1) : provider;
}

/** The place line's key. A `_desktop` twin ("this computer") is picked
 *  by the caller's device `t` (useDeviceT). */
export function placeKey(row: Pick<ServerRow, 'place'>): string {
    switch (row.place) {
        case 'here':
            return 'pub.servers.place.here';
        case 'here_setup':
            return 'pub.servers.place.setup';
        case 'this_setup':
            return 'pub.servers.place.this_setup';
        case 'here_spare':
            return 'pub.servers.place.here_spare';
        case 'spare':
            return 'pub.servers.place.spare';
        case 'daal_elsewhere':
            return 'pub.servers.place.elsewhere';
        case 'not_daal':
            return 'pub.servers.place.not_daal';
        case 'deleting':
            return 'pub.servers.place.deleting';
        case 'unknown':
        default:
            return 'pub.servers.place.unknown';
    }
}

/** The relay a row names, or "" when none. A relay never named gets
 *  its number, as on the relay list. */
export function relayLabel(row: Pick<ServerRow, 'relay_id' | 'relay_name'>): string {
    if (row.relay_name) return row.relay_name;
    return row.relay_id != null ? `#${row.relay_id}` : '';
}

/** The place line, with `{relay}` filled (isolated: a Latin name in a
 *  Persian line keeps its order). */
export function placeLine(t: T, row: ServerRow): string {
    return t(placeKey(row)).replace('{relay}', isolate(relayLabel(row)));
}

/** A server a relay on this phone uses or is being set up on: its row
 *  opens the relay and never offers Delete. */
export function isLocal(row: Pick<ServerRow, 'place'>): boolean {
    return row.place === 'here' || row.place === 'here_setup' || row.place === 'here_spare' || row.place === 'this_setup';
}

/** The relays' own servers first (by relay name), then the rest, newest
 *  first. A copy; the input is not changed. */
export function sortServers(rows: ServerRow[]): ServerRow[] {
    const local = rows.filter(isLocal);
    const rest = rows.filter((r) => !isLocal(r));
    local.sort((a, b) => {
        const n = relayLabel(a).localeCompare(relayLabel(b));
        return n !== 0 ? n : a.id.localeCompare(b.id);
    });
    rest.sort((a, b) => b.created_unix - a.created_unix || a.id.localeCompare(b.id));
    return [...local, ...rest];
}

/** An account whose numbers may be added up: read in full, by a helper
 *  that lists servers, without an error. */
export function accountCounted(a: ServersAccount): boolean {
    return a.complete && a.servers_listed && a.error_code === '';
}

export interface CurrencyTotal {
    currency: string;
    cents: number;
    /** Some price was unknown: the total is a floor ("At least …"). */
    atLeast: boolean;
}

/** Totals per currency across the complete accounts. `all`: every
 *  server and leftover; `not_here`: the servers not on this phone.
 *  A currency with nothing known to add is left out. Any account left
 *  out makes every total "At least". */
export function totalsByCurrency(accounts: ServersAccount[], which: 'all' | 'not_here'): CurrencyTotal[] {
    const by = new Map<string, CurrencyTotal>();
    for (const a of accounts) {
        if (!accountCounted(a)) continue;
        const cur = (a.totals?.currency || a.currency || '').toUpperCase();
        if (!cur) continue;
        const cents = which === 'all' ? a.totals.all_cents : a.totals.not_here_cents;
        const unknown = which === 'all' ? a.totals.all_unknown : a.totals.not_here_unknown;
        const prev = by.get(cur) ?? { currency: cur, cents: 0, atLeast: false };
        by.set(cur, { currency: cur, cents: prev.cents + cents, atLeast: prev.atLeast || unknown > 0 });
    }
    // An account that could not be added up (failed, partly read, an old
    // helper, a company Daal cannot list) may bill too: every total is
    // then a floor, never shown as the whole bill.
    const partial = accounts.some((a) => !accountCounted(a));
    return [...by.values()]
        .filter((x) => x.cents > 0)
        .map((x) => (partial ? { ...x, atLeast: true } : x))
        .sort((a, b) => a.currency.localeCompare(b.currency));
}

/** "€9.18/month" or "At least €9.18/month". */
export function totalLine(t: T, x: CurrencyTotal): string {
    return t(x.atLeast ? 'pub.servers.total_partial' : 'pub.servers.total').replace('{money}', money(t, x.cents, x.currency));
}

/** A row's price: "€4.59/month", or "Price unknown". */
export function priceLine(t: T, cents: number | null, currency: string): string {
    return cents == null ? t('pub.servers.price_unknown') : t('pub.servers.total').replace('{money}', money(t, cents, currency));
}

/** Delete is offered only when the shell says so AND the account was
 *  read in full by a helper that lists servers AND nothing is running. */
export function canDeleteRow(account: ServersAccount, row: ServerRow): boolean {
    return account.complete && account.servers_listed && !account.busy && account.error_code === '' && row.can_delete === true;
}

/** The same rule for a leftover (only a Daal-proven orphan address). */
export function canDeleteLeftover(account: ServersAccount, l: LeftoverRow): boolean {
    return account.complete && account.servers_listed && !account.busy && account.error_code === '' && l.can_delete === true && l.item_kind !== '';
}

function persian(t: T): boolean {
    return /[؀-ۿ]/.test(t('pub.addons.title'));
}

/** "2 servers not on this phone · €9.18/month". The money only when
 *  every price is known (D13); the count alone otherwise. */
export function reminderText(t: T, r: Pick<ServersReminder, 'count' | 'totals' | 'unknown'>): string {
    const n = persian(t) ? toFaDigits(String(r.count)) : String(r.count);
    const head = r.count === 1 ? t('pub.servers.reminder_one') : t('pub.servers.reminder').replace('{n}', n);
    const totals = (r.totals ?? []).filter((c: CurrencyCents) => c.cents > 0);
    if (r.unknown !== 0 || totals.length === 0) return head;
    return [head, ...totals.map((c) => t('pub.servers.total').replace('{money}', money(t, c.cents, c.currency)))].join(sep());
}

/** The two lines of the delete confirm (§6.3): what the server may be,
 *  then what deleting it stops, or only that it cannot be undone. */
export function confirmLines(t: T, row: ServerRow, currency: string): string[] {
    const warn = row.place === 'not_daal' ? 'pub.servers.warn.not_daal' : 'pub.servers.warn.elsewhere';
    const cost =
        row.saves_cents != null && row.saves_cents > 0
            ? t('pub.servers.delete.cost').replace('{money}', money(t, row.saves_cents, currency))
            : t('pub.servers.delete.final');
    return [t(warn), cost];
}

/** The confirm's title: the server's own name. */
export function confirmTitle(t: T, row: ServerRow): string {
    return t('pub.servers.delete.title').replace('{name}', isolate(row.name || row.id));
}

/** The result line of a delete, by its report code or a refusal's
 *  error code (§6.2.6). */
export function deleteResultKey(code: ServerDeleteReport['code'] | string): string {
    switch (code) {
        case 'deleted':
            return 'pub.servers.result.deleted';
        case 'already_gone':
            return 'pub.servers.result.gone';
        case 'kept_changed':
        case 'E_STALE':
            return 'pub.servers.result.changed';
        case 'kept_claimed':
        case 'E_ON_THIS_PHONE':
            return 'pub.servers.result.claimed';
        case 'kept_protected':
            return 'pub.servers.result.protected';
        case 'E_BUSY':
        case 'E_SETUP_RUNNING':
            return 'pub.servers.result.busy';
        case 'E_DEPLOY_TOO_OLD':
            return 'pub.fail.deploy_too_old';
        case 'kept_list_unreadable':
        case 'delete_failed':
        default:
            return 'pub.servers.result.failed';
    }
}

/** A leftover's kind in words: an address or a disk. */
export function leftoverKindKey(kind: string): string {
    return kind === 'volume' || kind === 'block' || kind === 'block-storage'
        ? 'pub.account.kind.volume'
        : 'pub.account.kind.floating_ip';
}

/** Every place key, for the key-exists tests. */
export const PLACE_KEYS = [
    'pub.servers.place.here',
    'pub.servers.place.setup',
    'pub.servers.place.this_setup',
    'pub.servers.place.here_spare',
    'pub.servers.place.spare',
    'pub.servers.place.elsewhere',
    'pub.servers.place.not_daal',
    'pub.servers.place.deleting',
    'pub.servers.place.unknown',
];

/** A row for tests and the harness. */
export function serverRowFixture(over: Partial<ServerRow> = {}): ServerRow {
    return {
        id: '1001',
        name: 'daal-relay-1001',
        status: 'running',
        server_type: 'cx23',
        location: 'nbg1',
        public_ip: '203.0.113.10',
        public_ipv6: '',
        created_unix: 1_790_000_000,
        place: 'not_daal',
        relay_id: null,
        relay_name: '',
        match_by: '',
        monthly_cents: 459,
        saves_cents: 459,
        price_known: true,
        price_parts: { server: 359, primary_ipv4: 100, backups: null, volumes: null, floating_ips: null },
        delete_protected: false,
        can_delete: true,
        can_pick: true,
        fresh_blocked: '',
        floating_ip_ids: [],
        volume_ids: [],
        primary_ip_left_risk: false,
        ...over,
    };
}

/** An account for tests and the harness. */
export function serversAccountFixture(over: Partial<ServersAccount> = {}): ServersAccount {
    return {
        account_key: 'hetzner:acct',
        provider: 'hetzner',
        source: 'accounts_page',
        relay_ids: [],
        error_code: '',
        error_detail: '',
        complete: true,
        servers_listed: true,
        leftovers_complete: true,
        pricing_complete: true,
        currency: 'EUR',
        busy: false,
        servers: [],
        leftovers: [],
        free_leftovers: [],
        totals: { currency: 'EUR', all_cents: 0, all_unknown: 0, not_here_cents: 0, not_here_count: 0, not_here_unknown: 0 },
        details: [],
        ...over,
    };
}
