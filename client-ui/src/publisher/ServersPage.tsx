// ServersPage — every server on each hosting account this phone holds a
// key for, with where it stands against this phone's relays, what it
// costs, and the monthly total (server visibility, spec §6.2).
//
// The shell decides everything that matters for safety: where a server
// stands, whether it may be deleted, and again at press time whether it
// is still the one the person saw. This page only shows it. A server a
// relay here uses opens that relay (its Danger zone is the one delete
// path for it); a server not on this phone may be deleted here, after a
// confirm that names it and says what it may be. Nothing is pre-ticked,
// one delete runs at a time, and the list is read again after each.
//
// A partial read never shows "0 servers", a total or a Delete (S5).

import { useCallback, useEffect, useState } from 'react';
import { Button, Card, GroupLabel, Icon, PageHeader } from '../design/primitives';
import { formatDate, isolate, sep } from '../lib/format';
import { useBack } from '../lib/useBack';
import { WhatIsThis } from './Disclosure';
import { PageColumn, num, useConfirm, useDeviceT, useLocale } from './ui';
import { Wizard, classifyPublisherError } from './wizardCommands';
import type {
    AccountCleanupReport,
    AccountItem,
    LeftoverRow,
    ResourceRef,
    ServerDeleteReport,
    ServerRow,
    ServersAccount,
    ServersOverview,
} from './wizardCommands';
import { kindKey } from './setupRecovery';
import { money } from './addons/addonErrors';
import { rawErrorText } from './failureText';
import {
    accountCounted,
    canDeleteLeftover,
    canDeleteRow,
    confirmLines,
    confirmTitle,
    deleteResultKey,
    isLocal,
    leftoverKindKey,
    placeLine,
    priceLine,
    providerLabel,
    relayLabel,
    sortServers,
    totalLine,
    totalsByCurrency,
} from './serversView';

type T = (k: string) => string;

/** The commands the page runs; tests and the harness pass their own. */
export interface ServersApi {
    overview: () => Promise<ServersOverview>;
    deleteServer: (
        accountKey: string,
        /** The key that read this account (`ServersAccount.key_id`): a key
         *  replaced since is refused (E_STALE). */
        keyId: string,
        serverId: string,
        expectName: string,
        expectCreatedUnix: number,
        expectIpv4: string | null,
    ) => Promise<ServerDeleteReport>;
    cleanup: (accountKey: string, items: ResourceRef[]) => Promise<AccountCleanupReport>;
    seen: (sig: string) => Promise<void>;
}

export const serversApi: ServersApi = {
    overview: () => Wizard.serversOverview(),
    deleteServer: (a, k, id, name, created, ip) => Wizard.serverDelete(a, k, id, name, created, ip),
    cleanup: (a, items) => Wizard.accountCleanup(a, items),
    seen: (sig) => Wizard.serversReminderSeen(sig),
};

/** The add-on an account item is, in words (a standby address bills
 *  every month until it is removed or the relay is deleted). */
export function addonItemLine(
    t: T,
    item: AccountItem | { addon: string; monthly_cost_cents: number; cost_currency: string },
): string | null {
    if (item.addon !== 'standby') return null;
    const cents = item.monthly_cost_cents ?? 0;
    return cents > 0 && item.cost_currency
        ? t('pub.addons.account.standby').replace('{price}', money(t, cents, item.cost_currency))
        : t('pub.addons.account.standby_nocost');
}

const BODY: React.CSSProperties = { fontSize: 14, color: 'var(--fg)', lineHeight: 1.5 };
// unicodeBidi 'plaintext': each line takes its direction from its own
// text, so an English stand-in in the Persian layout keeps its
// punctuation where it belongs ("Deleted.", "Reading your servers…").
const SUB: React.CSSProperties = { fontSize: 12, color: 'var(--muted)', lineHeight: 1.5, unicodeBidi: 'plaintext' };
const MONO: React.CSSProperties = { fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--muted)' };
const RED: React.CSSProperties = { ...SUB, fontSize: 13, color: 'var(--red)' };

type Load = { k: 'loading' } | { k: 'failed'; error: unknown } | { k: 'ok'; ov: ServersOverview };

interface Result {
    good: boolean;
    lines: string[];
    details: string[];
}

/** One outcome of the leftover cleanup, as the old account check said it. */
function outcomeLine(t: T, o: AccountCleanupReport['outcomes'][number]): string {
    return `${t(kindKey(o.kind))} ${isolate(o.name || o.id)}: ${t(`pub.account.out.${o.code}`)}`;
}

const GOOD_OUT = new Set(['deleted', 'released', 'already_gone']);

export default function ServersPage({
    t,
    onBack,
    backLabel,
    onOpenRelay,
    onConnect,
    api = serversApi,
}: {
    t: T;
    onBack: () => void;
    /** The page Back returns to. */
    backLabel: string;
    /** A relay on this phone: open it (its own page holds its delete). */
    onOpenRelay: (relayId: number) => void;
    /** No hosting key yet: connect one. */
    onConnect: (provider: string) => void;
    api?: ServersApi;
}) {
    const dt = useDeviceT(t);
    const locale = useLocale();
    const confirm = useConfirm();
    const [load, setLoad] = useState<Load>({ k: 'loading' });
    // What runs now: a server id, `fip:<id>` or `free:<account>`. While
    // set, every Delete on the page is off (S4).
    const [running, setRunning] = useState<string | null>(null);
    const [result, setResult] = useState<Result | null>(null);
    useBack(true, onBack, 'page');

    const refresh = useCallback(async () => {
        try {
            const ov = await api.overview();
            setLoad({ k: 'ok', ov });
            // The reminder hides until this set of servers changes. Only a
            // complete read has a set (the shell leaves the sig empty).
            if (ov.not_here_sig) void api.seen(ov.not_here_sig).catch(() => undefined);
        } catch (error) {
            setLoad({ k: 'failed', error });
        }
    }, [api]);

    useEffect(() => {
        void refresh();
    }, [refresh]);

    const retry = () => {
        setLoad({ k: 'loading' });
        setResult(null);
        void refresh();
    };

    const deleteServer = async (acc: ServersAccount, row: ServerRow) => {
        if (running) return;
        const ok = await confirm.ask({
            title: confirmTitle(t, row),
            body: confirmLines(t, row, acc.currency).join('\n'),
            confirmLabel: t('pub.servers.delete.go'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (!ok) return;
        setRunning(row.id);
        setResult(null);
        let res: Result;
        try {
            const rep = await api.deleteServer(
                acc.account_key,
                acc.key_id ?? '',
                row.id,
                row.name,
                row.created_unix,
                row.public_ip || null,
            );
            const lines = [dt(deleteResultKey(rep.code))];
            if (rep.code === 'deleted' && rep.primary_ip_left) lines.push(t('pub.servers.result.ip_left'));
            res = {
                good: rep.code === 'deleted' || rep.code === 'already_gone',
                lines,
                details: [...(rep.swept ?? []).map((o) => outcomeLine(t, o)), ...(rep.warnings ?? [])],
            };
        } catch (e) {
            res = { good: false, lines: [dt(deleteResultKey(classifyPublisherError(e) ?? ''))], details: [rawErrorText(e)] };
        }
        setResult(res);
        // Read again in every case: never remove a row by hand.
        await refresh();
        setRunning(null);
    };

    const runCleanup = async (acc: ServersAccount, refs: ResourceRef[], tag: string) => {
        setRunning(tag);
        setResult(null);
        let res: Result;
        try {
            const rep = await api.cleanup(acc.account_key, refs);
            res = {
                good: rep.outcomes.every((o) => GOOD_OUT.has(o.code)),
                lines: rep.outcomes.map((o) => outcomeLine(t, o)),
                details: rep.details ?? [],
            };
        } catch (e) {
            res = { good: false, lines: [t('pub.account.cleanup_failed')], details: [rawErrorText(e)] };
        }
        setResult(res);
        await refresh();
        setRunning(null);
    };

    const deleteLeftover = async (acc: ServersAccount, l: LeftoverRow) => {
        if (running) return;
        const ok = await confirm.ask({
            title: t('pub.setup.recover.confirm.title'),
            body: `${t(leftoverKindKey(l.kind))} ${isolate(l.address || l.name || l.id)}`,
            confirmLabel: t('pub.account.delete_confirm'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (!ok) return;
        await runCleanup(acc, [{ kind: l.item_kind as ResourceRef['kind'], id: l.id }], `fip:${l.id}`);
    };

    const cleanFree = async (acc: ServersAccount, items: AccountItem[]) => {
        if (running) return;
        const ok = await confirm.ask({
            title: t('pub.setup.recover.confirm.title'),
            body: t('pub.account.free_leftovers.count').replace('{n}', num(locale, items.length)),
            confirmLabel: t('pub.account.delete_confirm'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (!ok) return;
        await runCleanup(
            acc,
            items.map((i) => ({ kind: i.kind, id: i.id })),
            `free:${acc.account_key}`,
        );
    };

    const ov = load.k === 'ok' ? load.ov : null;
    const accounts = ov?.accounts ?? [];
    const totals = totalsByCurrency(accounts, 'all');
    const anyCounted = accounts.some(accountCounted);

    return (
        <PageColumn gap={12}>
            <PageHeader title={t('pub.servers.title')} back={{ label: backLabel, onClick: onBack }} />

            {load.k === 'loading' && <div style={SUB}>{t('pub.servers.loading')}</div>}

            {load.k === 'failed' && (
                <div style={{ display: 'grid', gap: 8 }} data-testid="servers-failed">
                    <div style={RED}>
                        {classifyPublisherError(load.error) === 'E_CUSTODY_LOCKED'
                            ? t('pub.fail.locked')
                            : t('pub.account.load_failed')}
                    </div>
                    <div>
                        <Button variant="secondary" size="sm" onClick={retry} dataButton="servers-retry">
                            {t('wiz.build.retry')}
                        </Button>
                    </div>
                    <WhatIsThis label={t('ui.details')}>
                        <div dir="ltr" style={MONO}>
                            {rawErrorText(load.error)}
                        </div>
                    </WhatIsThis>
                </div>
            )}

            {ov && accounts.length === 0 && (
                <div style={{ display: 'grid', gap: 8 }} data-testid="servers-no-key">
                    <div style={BODY}>{t('pub.servers.no_key')}</div>
                    <div>
                        <Button variant="secondary" size="sm" onClick={() => onConnect('hetzner')} dataButton="servers-connect">
                            {t('pub.accounts.connect')}
                        </Button>
                    </div>
                </div>
            )}

            {ov && anyCounted && totals.length > 0 && (
                <div data-testid="servers-total" style={{ ...BODY, fontSize: 17, fontWeight: 600 }}>
                    {totals.map((x) => totalLine(t, x)).join(sep())}
                </div>
            )}

            {result && (
                <div data-testid="servers-result" data-good={String(result.good)} style={{ display: 'grid', gap: 4 }}>
                    {result.lines.map((l, i) => (
                        <div key={i} style={result.good ? { ...BODY, unicodeBidi: 'plaintext' } : { ...RED, fontSize: 14 }}>
                            {l}
                        </div>
                    ))}
                    {result.details.length > 0 && (
                        <WhatIsThis label={t('ui.details')}>
                            {result.details.map((d, i) => (
                                <div key={i} dir="ltr" style={MONO}>
                                    {d}
                                </div>
                            ))}
                        </WhatIsThis>
                    )}
                </div>
            )}

            {accounts.map((acc) => (
                <AccountBlock
                    key={acc.account_key}
                    t={t}
                    dt={dt}
                    acc={acc}
                    heading={accounts.length > 1}
                    running={running}
                    onRetry={retry}
                    onOpenRelay={onOpenRelay}
                    onDelete={(row) => void deleteServer(acc, row)}
                    onDeleteLeftover={(l) => void deleteLeftover(acc, l)}
                    onCleanFree={(items) => void cleanFree(acc, items)}
                />
            ))}

            {confirm.node}
        </PageColumn>
    );
}

/** One hosting account: its state line, its servers, what else costs
 *  money, Daal's free leftovers, and one Details. */
function AccountBlock({
    t,
    dt,
    acc,
    heading,
    running,
    onRetry,
    onOpenRelay,
    onDelete,
    onDeleteLeftover,
    onCleanFree,
}: {
    t: T;
    dt: T;
    acc: ServersAccount;
    heading: boolean;
    running: string | null;
    onRetry: () => void;
    onOpenRelay: (id: number) => void;
    onDelete: (row: ServerRow) => void;
    onDeleteLeftover: (l: LeftoverRow) => void;
    onCleanFree: (items: AccountItem[]) => void;
}) {
    const locale = useLocale();
    const provider = providerLabel(t, acc.provider);
    const readError = acc.error_code === 'offline' || acc.error_code === 'token_rejected' || acc.error_code === 'failed';
    const tooOld = !acc.servers_listed || acc.error_code === 'deploy_too_old';
    const rows = sortServers(acc.servers ?? []);
    const leftovers = acc.leftovers ?? [];
    const free = acc.complete && acc.servers_listed && !acc.busy && acc.error_code === ''
        ? (acc.free_leftovers ?? []).filter((i) => i.can_delete)
        : [];
    const showRows = !readError && acc.error_code !== 'cannot_list';
    const details = [
        ...(acc.error_detail ? [acc.error_detail] : []),
        ...(acc.details ?? []),
    ];

    return (
        <div style={{ display: 'grid', gap: 8 }} data-account-key={acc.account_key} data-complete={String(acc.complete)}>
            {heading && <GroupLabel>{provider}</GroupLabel>}

            {readError && (
                <div style={{ display: 'grid', gap: 8 }}>
                    <div style={RED} data-testid="servers-account-error">
                        {t('pub.servers.err').replace('{provider}', provider)}
                    </div>
                    <div>
                        <Button variant="secondary" size="sm" onClick={onRetry} dataButton="servers-retry">
                            {t('wiz.build.retry')}
                        </Button>
                    </div>
                </div>
            )}
            {acc.error_code === 'cannot_list' && (
                <div style={SUB} data-testid="servers-cannot-list">
                    {t('pub.servers.cannot_list').replace('{provider}', provider)}
                </div>
            )}
            {showRows && tooOld && (
                <div style={{ ...SUB, color: 'var(--gold)' }} data-testid="servers-too-old">
                    {t('pub.servers.too_old')}
                </div>
            )}
            {showRows && !tooOld && !acc.complete && (
                <div style={{ ...SUB, color: 'var(--gold)' }} data-testid="servers-partial">
                    {t('pub.servers.partial')}
                </div>
            )}
            {showRows && acc.busy && (
                <div style={SUB} data-testid="servers-busy">
                    {t('pub.servers.result.busy')}
                </div>
            )}
            {showRows && acc.complete && acc.servers_listed && rows.length === 0 && leftovers.length === 0 && (
                <div style={SUB} data-testid="servers-empty">
                    {t('pub.servers.empty')}
                </div>
            )}

            {showRows && rows.length > 0 && (
                <Card style={{ padding: '0 16px' }}>
                    {rows.map((row, i) => (
                        <ServerLine
                            key={row.id}
                            t={t}
                            dt={dt}
                            acc={acc}
                            row={row}
                            last={i === rows.length - 1}
                            running={running}
                            onOpenRelay={onOpenRelay}
                            onDelete={onDelete}
                        />
                    ))}
                </Card>
            )}

            {showRows && leftovers.length > 0 && (
                <>
                    <GroupLabel>{t('pub.servers.leftovers')}</GroupLabel>
                    <Card style={{ padding: '0 16px' }}>
                        {leftovers.map((l, i) => (
                            <LeftoverLine
                                key={`${l.kind}:${l.id}`}
                                t={t}
                                acc={acc}
                                l={l}
                                last={i === leftovers.length - 1}
                                running={running}
                                onDelete={onDeleteLeftover}
                            />
                        ))}
                    </Card>
                </>
            )}

            {free.length > 0 && (
                <div
                    style={{ display: 'flex', alignItems: 'center', gap: 8, justifyContent: 'space-between', flexWrap: 'wrap' }}
                    data-testid="servers-free"
                >
                    {/* One string with its count: Persian reads «…: ۱», not
                        a comma before the number (walk 2026-12-14). */}
                    <span style={SUB}>{t('pub.account.free_leftovers.count').replace('{n}', num(locale, free.length))}</span>
                    <Button
                        variant="ghost"
                        size="sm"
                        disabled={running !== null}
                        onClick={() => onCleanFree(free)}
                        dataButton="servers-clean"
                    >
                        {t('pub.servers.clean')}
                    </Button>
                </div>
            )}

            {(showRows || details.length > 0) && (
                <WhatIsThis label={t('ui.details')} dataButton="servers-details">
                    <div style={{ display: 'grid', gap: 6 }}>
                        {showRows &&
                            rows.map((r) => (
                                <div key={r.id} dir="ltr" style={MONO} data-detail-server={r.id}>
                                    {[
                                        r.name,
                                        `id ${r.id}`,
                                        r.server_type,
                                        r.public_ip,
                                        r.public_ipv6,
                                        r.status,
                                        r.match_by ? `match ${r.match_by}` : '',
                                        priceParts(r),
                                        r.floating_ip_ids.length ? `floating ${r.floating_ip_ids.join(',')}` : '',
                                        r.volume_ids.length ? `volumes ${r.volume_ids.join(',')}` : '',
                                    ]
                                        .filter(Boolean)
                                        .join(' · ')}
                                </div>
                            ))}
                        {showRows && leftovers.some((l) => !l.addon && !canDeleteLeftover(acc, l)) && (
                            <div style={SUB} data-testid="leftover-console">
                                {t('pub.servers.leftover.console').replace('{provider}', provider)}
                            </div>
                        )}
                        {details.map((d, i) => (
                            <div key={`d${i}`} dir="ltr" style={MONO}>
                                {d}
                            </div>
                        ))}
                        {showRows && <div style={SUB}>{t('pub.servers.not_counted')}</div>}
                        {showRows && acc.provider === 'hetzner' && <div style={SUB}>{t('pub.servers.one_project')}</div>}
                    </div>
                </WhatIsThis>
            )}
        </div>
    );
}

/** "server 3.59 · ipv4 1.00 · backups ?" in cents' units, for Details. */
function priceParts(r: ServerRow): string {
    const parts = Object.entries(r.price_parts ?? {})
        .map(([k, v]) => `${k} ${v == null ? '?' : (v / 100).toFixed(2)}`)
        .join(' ');
    return parts ? `price ${parts}` : '';
}

const ROW: React.CSSProperties = {
    display: 'flex',
    alignItems: 'center',
    gap: 12,
    padding: '12px 0',
    minHeight: 52,
};

function ServerLine({
    t,
    dt,
    acc,
    row,
    last,
    running,
    onOpenRelay,
    onDelete,
}: {
    t: T;
    dt: T;
    acc: ServersAccount;
    row: ServerRow;
    last: boolean;
    running: string | null;
    onOpenRelay: (id: number) => void;
    onDelete: (row: ServerRow) => void;
}) {
    const locale = useLocale();
    const local = isLocal(row) && row.place !== 'this_setup';
    const opens = local && row.relay_id != null;
    const deletable = canDeleteRow(acc, row);
    const title = local && relayLabel(row) ? <bdi>{relayLabel(row)}</bdi> : <bdi dir="ltr">{row.name || row.id}</bdi>;
    const place = placeLine(dt, row);
    const since = [
        row.location
            ? row.created_unix > 0
                ? t('pub.servers.since')
                      .replace('{location}', isolate(row.location))
                      .replace('{date}', formatDate(locale, row.created_unix, 'day'))
                : isolate(row.location)
            : '',
        acc.servers_listed ? priceLine(t, row.monthly_cents, acc.currency) : '',
    ]
        .filter(Boolean)
        .join(sep());
    const body = (
        <div style={{ flex: 1, minWidth: 0, display: 'grid', gap: 2, textAlign: 'start' }}>
            <div style={{ ...BODY, fontWeight: 600 }}>{title}</div>
            <div style={SUB} data-testid="server-place">
                {running === row.id ? t('pub.account.deleting') : place}
            </div>
            {since && <div style={SUB}>{since}</div>}
        </div>
    );
    return (
        <div
            data-server={row.id}
            data-place={row.place}
            style={{ borderBottom: last ? undefined : '1px solid var(--line-soft)' }}
        >
            {opens ? (
                <button
                    type="button"
                    data-button={`servers-open-${row.id}`}
                    onClick={() => onOpenRelay(row.relay_id!)}
                    style={{
                        ...ROW,
                        width: '100%',
                        background: 'none',
                        border: 'none',
                        color: 'inherit',
                        font: 'inherit',
                        cursor: 'pointer',
                        textAlign: 'start',
                    }}
                >
                    {body}
                    <span style={{ color: 'var(--muted)', display: 'inline-flex', flexShrink: 0 }}>
                        <Icon name="chevron" size={18} />
                    </span>
                </button>
            ) : (
                <div style={ROW}>
                    {body}
                    {deletable ? (
                        <Button
                            variant="ghost"
                            size="sm"
                            style={{ color: 'var(--red)' }}
                            disabled={running !== null}
                            onClick={() => onDelete(row)}
                            dataButton="server-delete"
                            data-server={row.id}
                        >
                            {t('pub.servers.delete')}
                        </Button>
                    ) : row.delete_protected ? (
                        <span style={SUB} data-testid="server-protected">
                            {t('pub.servers.protected')}
                        </span>
                    ) : null}
                </div>
            )}
        </div>
    );
}

function LeftoverLine({
    t,
    acc,
    l,
    last,
    running,
    onDelete,
}: {
    t: T;
    acc: ServersAccount;
    l: LeftoverRow;
    last: boolean;
    running: string | null;
    onDelete: (l: LeftoverRow) => void;
}) {
    const deletable = !l.addon && canDeleteLeftover(acc, l);
    const what = l.address || l.name || l.id;
    const addon = l.addon
        ? addonItemLine(t, { addon: 'standby', monthly_cost_cents: l.monthly_cents ?? 0, cost_currency: acc.currency })
        : null;
    const facts = [
        l.location ? isolate(l.location) : '',
        l.size_gb > 0 ? isolate(`${l.size_gb} GB`) : '',
        acc.servers_listed ? priceLine(t, l.monthly_cents, acc.currency) : '',
    ]
        .filter(Boolean)
        .join(sep());
    return (
        <div
            data-leftover={l.id}
            data-kind={l.kind}
            style={{ ...ROW, borderBottom: last ? undefined : '1px solid var(--line-soft)' }}
        >
            <div style={{ flex: 1, minWidth: 0, display: 'grid', gap: 2, textAlign: 'start' }}>
                <div style={BODY}>
                    {t(leftoverKindKey(l.kind))} <bdi dir="ltr">{what}</bdi>
                </div>
                {running === `fip:${l.id}` ? (
                    <div style={SUB}>{t('pub.account.deleting')}</div>
                ) : addon ? (
                    <div style={SUB} data-testid="leftover-addon">
                        {addon}
                    </div>
                ) : (
                    facts && <div style={SUB}>{facts}</div>
                )}
            </div>
            {deletable && (
                <Button
                    variant="ghost"
                    size="sm"
                    style={{ color: 'var(--red)' }}
                    disabled={running !== null}
                    onClick={() => onDelete(l)}
                    dataButton="leftover-delete"
                    data-leftover={l.id}
                >
                    {t('pub.servers.delete')}
                </Button>
            )}
        </div>
    );
}
