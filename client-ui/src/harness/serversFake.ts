// serversFake — the harness's pretend answers for server visibility
// (spec §9): the Servers page's overview and delete, the reminder line,
// and the wizard's labelled server list. Nothing here is real; every id,
// name, address and price is made up (documentation address ranges).
//
// URL parameters (FakeShell.params):
//   servers=mixed|empty|failed|partial|nokey|usd|too_old|busy  the overview
//   del=deleted|gone|changed|claimed|protected|failed|ip_left  a delete's result
//   reminder=show|none                                         the reminder line
//   existing=mixed|failed|vultr                                the wizard's list
//   fresh=extras|address                                       why "Start fresh" is not offered

import type {
    AccountCleanupReport,
    AccountItem,
    ExistingServers,
    LeftoverRow,
    ServerDeleteReport,
    ServerRow,
    ServersAccount,
    ServersOverview,
    ServersReminder,
} from '../publisher/wizardCommands';

type Args = Record<string, unknown> | undefined;
type Table = Record<string, (a: Args) => unknown>;

const NOW = () => Math.floor(Date.now() / 1000);
const DAY = 86400;

/** Must match publisherFake's fixtures. */
const LIVE_RELAY_ID = 1;
const UNFINISHED_RELAY_ID = 2;

function server(over: Partial<ServerRow>): ServerRow {
    return {
        id: '0',
        name: '',
        status: 'running',
        server_type: 'cx23',
        location: 'fsn1',
        public_ip: '',
        public_ipv6: '',
        created_unix: NOW() - 30 * DAY,
        place: 'not_daal',
        relay_id: null,
        relay_name: '',
        match_by: '',
        monthly_cents: 459,
        saves_cents: 459,
        price_known: true,
        price_parts: { server: 359, primary_ipv4: 100, backups: 0, volumes: 0, floating_ips: 0 },
        delete_protected: false,
        can_delete: false,
        can_pick: true,
        fresh_blocked: '',
        floating_ip_ids: [],
        volume_ids: [],
        primary_ip_left_risk: false,
        ...over,
    };
}

/** The `mixed` set: the working relay's server, the unfinished setup's,
 *  one made by Daal elsewhere, one not made by Daal (backups on, price
 *  unknown), a second server for the working relay, a protected one,
 *  and one being deleted. */
function mixedServers(f: { params?: Record<string, string> }): ServerRow[] {
    const fresh = (f.params?.fresh ?? '') as ServerRow['fresh_blocked'];
    return [
        server({
            id: '51200001',
            name: 'daal-fsn1-7c1a2b3c',
            public_ip: '203.0.113.24',
            public_ipv6: '2001:db8:24::1',
            created_unix: NOW() - 41 * DAY,
            place: 'here',
            relay_id: LIVE_RELAY_ID,
            relay_name: 'Family relay',
            match_by: fresh === 'address' ? 'address' : 'id',
            fresh_blocked: fresh,
            floating_ip_ids: fresh === 'extras' ? ['8810'] : [],
        }),
        server({
            id: '51299901',
            name: 'daal-fsn1-0d9e8f7a',
            public_ip: '203.0.113.77',
            created_unix: NOW() - 2 * DAY,
            place: 'here_setup',
            relay_id: UNFINISHED_RELAY_ID,
            relay_name: 'Second relay',
            match_by: 'journal',
            can_pick: false,
        }),
        server({
            id: '51244410',
            name: 'daal-nbg1-9f8e7d6c',
            location: 'nbg1',
            public_ip: '198.51.100.40',
            created_unix: NOW() - 12 * DAY,
            place: 'daal_elsewhere',
            can_delete: true,
        }),
        server({
            id: '51233320',
            name: 'web-shop',
            server_type: 'cx33',
            location: 'hel1',
            public_ip: '198.51.100.52',
            created_unix: NOW() - 200 * DAY,
            place: 'not_daal',
            monthly_cents: null,
            saves_cents: null,
            price_known: false,
            price_parts: { server: null, primary_ipv4: 100, backups: null, volumes: 0, floating_ips: 0 },
            can_delete: true,
        }),
        server({
            id: '51200002',
            name: 'daal-fsn1-7c1a2b3c',
            public_ip: '203.0.113.31',
            created_unix: NOW() - 5 * DAY,
            place: 'spare',
            relay_id: LIVE_RELAY_ID,
            relay_name: 'Family relay',
            match_by: 'relay',
            can_delete: true,
        }),
        server({
            id: '51222230',
            name: 'archive',
            server_type: 'cx22',
            public_ip: '198.51.100.61',
            created_unix: NOW() - 400 * DAY,
            place: 'not_daal',
            monthly_cents: 439,
            saves_cents: 439,
            price_parts: { server: 339, primary_ipv4: 100, backups: 0, volumes: 0, floating_ips: 0 },
            delete_protected: true,
        }),
        server({
            id: '51211140',
            name: 'daal-hel1-1a2b3c4d',
            status: 'deleting',
            location: 'hel1',
            public_ip: '198.51.100.70',
            created_unix: NOW() - 60 * DAY,
            place: 'deleting',
            can_pick: false,
        }),
    ];
}

function leftover(over: Partial<LeftoverRow>): LeftoverRow {
    return {
        kind: 'primary-ip',
        id: '0',
        name: '',
        location: 'fsn1',
        address: '',
        size_gb: 0,
        created_unix: NOW() - 90 * DAY,
        place: 'not_daal',
        addon: false,
        monthly_cents: 100,
        price_known: true,
        can_delete: false,
        item_kind: '',
        ...over,
    };
}

const MIXED_LEFTOVERS = (): LeftoverRow[] => [
    leftover({ kind: 'primary-ip', id: '7781', name: 'primary_ip-7781', address: '198.51.100.4', location: 'nbg1' }),
    leftover({ kind: 'volume', id: '9901', name: 'data-10g', size_gb: 10, monthly_cents: 44 }),
    leftover({
        kind: 'floating-ip',
        id: '8820',
        name: 'daal-relay-old',
        address: '203.0.113.90',
        place: 'daal_elsewhere',
        can_delete: true,
        item_kind: 'floating-ip',
    }),
];

function freeItem(over: Partial<AccountItem>): AccountItem {
    return {
        kind: 'ssh-key',
        id: '0',
        name: '',
        address: '',
        billing: false,
        verdict: 'orphan',
        finding: 'leftover',
        belongs_to_relay_id: null,
        can_delete: true,
        ...over,
    };
}

const MIXED_FREE = (): AccountItem[] => [
    freeItem({ kind: 'ssh-key', id: '3301', name: 'daal-oneshot-0d9e8f7a' }),
    freeItem({ kind: 'firewall', id: '4401', name: 'daal-relay-51244499' }),
];

const NOT_HERE = new Set(['daal_elsewhere', 'not_daal', 'spare']);

/** Totals the way servers.rs adds them: every server and non-add-on
 *  leftover; and the servers not on this phone. */
function totals(currency: string, servers: ServerRow[], leftovers: LeftoverRow[]): ServersAccount['totals'] {
    const t = { currency, all_cents: 0, all_unknown: 0, not_here_cents: 0, not_here_count: 0, not_here_unknown: 0 };
    for (const s of servers) {
        if (s.monthly_cents == null) t.all_unknown++;
        else t.all_cents += s.monthly_cents;
        if (NOT_HERE.has(s.place)) {
            t.not_here_count++;
            if (s.monthly_cents == null) t.not_here_unknown++;
            else t.not_here_cents += s.monthly_cents;
        }
    }
    for (const l of leftovers) {
        if (l.addon) continue;
        if (l.monthly_cents == null) t.all_unknown++;
        else t.all_cents += l.monthly_cents;
    }
    return t;
}

function account(over: Partial<ServersAccount> & { servers: ServerRow[]; leftovers?: LeftoverRow[] }): ServersAccount {
    const leftovers = over.leftovers ?? [];
    const currency = over.currency ?? 'EUR';
    return {
        account_key: 'hetzner:acct',
        key_id: 'harness-key-0',
        provider: 'hetzner',
        source: 'accounts_page',
        relay_ids: [LIVE_RELAY_ID, UNFINISHED_RELAY_ID],
        error_code: '',
        error_detail: '',
        complete: true,
        servers_listed: true,
        leftovers_complete: true,
        pricing_complete: true,
        currency,
        busy: false,
        free_leftovers: [],
        details: [],
        ...over,
        leftovers,
        totals: over.totals ?? totals(currency, over.servers, leftovers),
    };
}

function vultrAccount(): ServersAccount {
    const servers = [
        server({
            id: 'b6c0d9a4-1f2e-4c3d-9a8b-7e6f5d4c3b2a',
            name: 'daal-ams-5e6f7a8b',
            server_type: 'vc2-1c-1gb',
            location: 'ams',
            public_ip: '192.0.2.15',
            place: 'daal_elsewhere',
            monthly_cents: 500,
            saves_cents: 500,
            price_parts: { server: 500, primary_ipv4: null, backups: 0, volumes: 0, floating_ips: 0 },
            can_delete: true,
            can_pick: false,
        }),
    ];
    const leftovers = [
        leftover({ kind: 'reserved-ip', id: 'rip-1', name: 'reserved', address: '192.0.2.99', location: 'ams', monthly_cents: null, price_known: false }),
    ];
    return account({ account_key: 'vultr:r9', provider: 'vultr', source: 'relay', relay_ids: [], currency: 'USD', servers, leftovers });
}

export function serversFake(f: { params?: Record<string, string> }): Table {
    // Servers a delete removed in this page's life: the reload no longer
    // lists them (the shell re-lists after every delete).
    const gone = new Set<string>();
    const live = (rows: ServerRow[]) => rows.filter((s) => !gone.has(s.id));
    const mode = f.params?.servers ?? 'mixed';

    const overview = async (): Promise<ServersOverview> => {
        await new Promise((r) => setTimeout(r, 300));
        const checked = NOW();
        const mixed = () =>
            account({ servers: live(mixedServers(f)), leftovers: MIXED_LEFTOVERS(), free_leftovers: MIXED_FREE() });
        let accounts: ServersAccount[];
        switch (mode) {
            case 'nokey':
                accounts = [];
                break;
            case 'empty':
                accounts = [account({ servers: [] })];
                break;
            case 'failed':
                accounts = [
                    account({
                        servers: [],
                        complete: false,
                        error_code: 'offline',
                        error_detail: 'hetzner: list servers: dial tcp 213.239.246.1:443: i/o timeout',
                    }),
                ];
                break;
            case 'partial': {
                const a = mixed();
                accounts = [
                    {
                        ...a,
                        complete: false,
                        servers: a.servers.slice(0, 4).map((s) => ({ ...s, can_delete: false })),
                        free_leftovers: [],
                        leftovers: a.leftovers.map((l) => ({ ...l, can_delete: false })),
                        details: ['servers: page 2 could not be read (429 rate limited)'],
                    },
                ];
                break;
            }
            case 'too_old': {
                const rows = mixedServers(f).map((s) =>
                    s.place === 'here' || s.place === 'here_setup'
                        ? { ...s, monthly_cents: null, saves_cents: null, price_known: false, can_delete: false }
                        : { ...s, place: 'unknown' as const, relay_id: null, relay_name: '', monthly_cents: null, saves_cents: null, price_known: false, can_delete: false },
                );
                accounts = [account({ servers: rows, servers_listed: false, pricing_complete: false, details: ['deploy_too_old'] })];
                break;
            }
            case 'busy': {
                const a = mixed();
                accounts = [
                    {
                        ...a,
                        busy: true,
                        servers: a.servers.map((s) => ({ ...s, can_delete: false })),
                        leftovers: a.leftovers.map((l) => ({ ...l, can_delete: false })),
                        free_leftovers: a.free_leftovers.map((i) => ({ ...i, can_delete: false })),
                        details: ['a change is running'],
                    },
                ];
                break;
            }
            case 'usd':
                accounts = [mixed(), vultrAccount()];
                break;
            case 'mixed':
            default:
                accounts = [mixed()];
        }
        const counted = accounts.length > 0 && accounts.every((a) => a.complete && a.servers_listed && a.error_code === '');
        return { accounts, checked_at_unix: checked, not_here_sig: counted ? `harness-sig-${gone.size}` : '' };
    };

    const del = async (a: Args): Promise<ServerDeleteReport> => {
        await new Promise((r) => setTimeout(r, 600));
        const id = String(a?.serverId ?? '');
        const report = (code: ServerDeleteReport['code'], over: Partial<ServerDeleteReport> = {}): ServerDeleteReport => ({
            code,
            swept: [],
            primary_ip_left: null,
            warnings: [],
            ...over,
        });
        switch (f.params?.del ?? 'deleted') {
            case 'gone':
                gone.add(id);
                return report('already_gone');
            case 'changed':
                return report('kept_changed');
            case 'claimed':
                throw `E_ON_THIS_PHONE: server ${id} is a relay's on this phone now; nothing was run`;
            case 'protected':
                return report('kept_protected');
            case 'failed':
                return report('delete_failed', { warnings: ['hetzner: delete server: 503 service unavailable'] });
            case 'ip_left':
                gone.add(id);
                return report('deleted', { primary_ip_left: '7790' });
            case 'deleted':
            default:
                gone.add(id);
                return report('deleted', {
                    swept: [{ kind: 'firewall', id: '4410', name: `daal-relay-${id}`, deleted: true, code: 'deleted' }],
                });
        }
    };

    const existing = async (): Promise<ExistingServers> => {
        await new Promise((r) => setTimeout(r, 200));
        switch (f.params?.existing ?? 'mixed') {
            case 'failed':
                throw 'hetzner: list servers: dial tcp 213.239.246.1:443: i/o timeout';
            case 'vultr':
                return { reuse_supported: false, complete: true, servers: [] };
            case 'mixed':
            default:
                // The wizard never deletes: its list is the same servers
                // with the shell's pick verdict (Vultr's would all be false).
                return { reuse_supported: true, complete: true, servers: mixedServers(f).map((s) => ({ ...s, can_delete: false })) };
        }
    };

    const reminder = (): ServersReminder =>
        f.params?.reminder === 'show'
            ? { show: true, count: 2, totals: [{ currency: 'EUR', cents: 918 }], unknown: 0, sig: 'harness-sig-0', checked_at_unix: NOW() - 3600 }
            : { show: false, count: 0, totals: [], unknown: 0, sig: '', checked_at_unix: NOW() - 3600 };

    const cleanup = async (a: Args): Promise<AccountCleanupReport> => {
        await new Promise((r) => setTimeout(r, 400));
        const items = (a?.items ?? []) as { kind: AccountCleanupReport['outcomes'][number]['kind']; id: string }[];
        return {
            outcomes: items.map((i) => ({ kind: i.kind, id: i.id, name: '', deleted: true, code: 'deleted' as const })),
            details: [],
        };
    };

    return {
        wizard_servers_overview: overview,
        wizard_server_delete: del,
        wizard_servers_reminder: reminder,
        wizard_servers_reminder_seen: () => null,
        wizard_list_existing_servers: existing,
        wizard_discard_empty_draft: () => true,
        wizard_account_cleanup: cleanup,
        // The harness wizard builds with its own pretend progress; a live
        // build through the fake still names the relay it takes over.
        wizard_provision_run: (a) => {
            void a?.takeOverFrom;
            return null;
        },
    };
}
