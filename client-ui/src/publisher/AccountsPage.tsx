// AccountsPage — «حساب‌ها»: the outside services Daal works with, each
// connected once from here, the way the wizard connects Hetzner.
//
//   Hetzner    — HetznerSheet: the wizard's three steps, paste the key,
//                "✓ Connected". Kept for every new relay, with no relay
//                needed (accounts come before relays). Also connected
//                when a relay already holds a key (older phones).
//   Cloudflare — CloudflareSheet: three steps, paste the key, "✓ Connected".
//   Google     — GoogleSheet: the account's one update script, added by
//                hand (copy, paste in Apps Script, deploy, paste the
//                address back), checked through Google, "✓ Connected".
//   GitHub     — GithubSheet: an account only for this, the key page,
//                paste the key, "✓ Connected as <name>". Relays' «Updates
//                through GitHub» switch writes under it.
//   The hosting companies still being built are listed only on the
//   wizard's first screen (CALM-TEXT: a row here had nothing to connect).
//
// A relay's «More protection» switch opens the same sheets when the
// account it needs is not connected yet.
//
//   Reports inbox — ReportsInbox: the field test's own Apps Script inbox
//                on a Google account of its own (specs/field-test-v1.md
//                §7); test phones send their reports there.
//
//   Servers    — under the hosting company once a key is here: every
//                server on the account, with prices (ServersPage). Its
//                line is the last check's "N servers not on this phone".

import { useEffect, useState } from 'react';
import { Button, Card, GroupLabel, Icon, ListRow, PageHeader } from '../design/primitives';
import type { IconName } from '../design/primitives/icons';
import { useBack } from '../lib/useBack';
import { PageColumn, useDeviceT } from './ui';
import { Wizard } from './wizardCommands';
import type { ServersReminder } from './wizardCommands';
import { reminderText } from './serversView';
import { CloudflareSheet, GithubSheet, GoogleSheet, HetznerSheet } from './addons/AccountSheets';
import { useAccounts } from './addons/accounts';
import type { ServiceId } from './addons/accounts';
import { ReportsInbox, inboxApi } from './ReportsInbox';
import type { InboxApi } from './ReportsInbox';


/** The reminder as the last check left it (the shell reads the accounts
 *  again only when it is a day old). */
const lastServersCheck = () => Wizard.serversReminder(false);

const ICON: Record<ServiceId, IconName> = { hetzner: 'server', cloudflare: 'shield', google: 'refresh', github: 'key' };

export default function AccountsPage({
    t,
    onBack,
    backLabel,
    onServers,
    initialOpen,
    inbox = inboxApi,
    reminder = lastServersCheck,
}: {
    t: (k: string) => string;
    onBack: () => void;
    /** The page Back returns to ("Relays", the relay's name). */
    backLabel: string;
    /** Open the Servers page. Without it the row is not drawn. */
    onServers?: () => void;
    /** A sheet to open at once (the Servers page's Connect). */
    initialOpen?: ServiceId;
    inbox?: InboxApi;
    /** The last servers check (at most a day old); its line is the row's. */
    reminder?: () => Promise<ServersReminder>;
}) {
    const { accounts, loaded, reload } = useAccounts();
    const dt = useDeviceT(t);
    const [open, setOpen] = useState<ServiceId | 'inbox' | null>(initialOpen ?? null);
    // The Servers row's line: what the last check found not on this
    // phone. Nothing when it found nothing or could not say: a read that
    // was not whole has no set (sig "") and never gives a count or a
    // total (S5).
    const [lastCheck, setLastCheck] = useState<ServersReminder | null>(null);
    // A boolean, not the callback: the parent passes a new arrow on every
    // render, and each new one would ask (and, with a stale cache, read
    // every account) again.
    const hasServers = onServers !== undefined;
    useEffect(() => {
        if (!hasServers || !accounts.hetzner) return;
        let gone = false;
        reminder()
            .then((r) => {
                if (!gone) setLastCheck(r);
            })
            .catch(() => undefined);
        return () => {
            gone = true;
        };
    }, [hasServers, accounts.hetzner, reminder]);
    const serversLine =
        lastCheck && lastCheck.sig !== '' && lastCheck.count > 0 ? reminderText(dt, lastCheck) : '';
    // The reports inbox (field test): connected or not. An older shell
    // without the command leaves it "not connected".
    const [inboxOn, setInboxOn] = useState<boolean | null>(null);
    const reloadInbox = () => {
        inbox
            .status()
            .then((s) => setInboxOn(s.connected))
            .catch(() => setInboxOn(false));
    };
    useEffect(reloadInbox, [inbox]);
    useBack(true, onBack, 'page');

    const connected: Record<ServiceId, boolean> = {
        hetzner: accounts.hetzner,
        cloudflare: accounts.cloudflare.connected,
        google: accounts.google.connected,
        github: accounts.github?.connected === true,
    };
    const subtitle = (s: ServiceId): string => {
        if (!connected[s]) return t(`pub.accounts.${s}.line`);
        if (s === 'cloudflare' && accounts.cloudflare.zone) {
            return t('pub.accounts.connected_to').replace('{name}', accounts.cloudflare.zone);
        }
        if (s === 'github' && accounts.github?.login) {
            return t('pub.accounts.github.connected_as').replace('{name}', accounts.github.login);
        }
        return t('pub.accounts.connected');
    };
    const onRow = (s: ServiceId) => setOpen(s);

    const labelOf: Record<ServiceId, string> = {
        hetzner: t('wiz.provider.hetzner.label'),
        cloudflare: 'Cloudflare',
        google: 'Google',
        github: 'GitHub',
    };
    const serviceRow = (s: { id: ServiceId; label: string }, last: boolean) => {
                    const on = connected[s.id];
                    const green = on;
                    return (
                        <div key={s.id} data-account={s.id} data-connected={loaded ? String(on) : 'unknown'}>
                            <ListRow
                                leading={
                                    <span
                                        aria-hidden
                                        style={{
                                            inlineSize: 36,
                                            blockSize: 36,
                                            borderRadius: '50%',
                                            display: 'grid',
                                            placeItems: 'center',
                                            background: 'var(--surface-3)',
                                            color: green ? 'var(--green)' : 'var(--muted)',
                                        }}
                                    >
                                        <Icon name={ICON[s.id]} size={18} />
                                    </span>
                                }
                                title={<span dir="auto">{s.label}</span>}
                                subtitle={
                                    <span style={{ color: green ? 'var(--green)' : undefined }} data-testid={`account-${s.id}-state`}>
                                        {subtitle(s.id)}
                                    </span>
                                }
                                trailing={
                                    !on ? (
                                        <Button size="compact" variant="secondary" onClick={() => onRow(s.id)} dataButton={`account-${s.id}-connect`}>
                                            {t('pub.accounts.connect')}
                                        </Button>
                                    ) : undefined
                                }
                                chevron={on}
                                onClick={() => onRow(s.id)}
                                stack={false}
                                dataButton={`account-${s.id}`}
                                last={last}
                            />
                        </div>
                    );
    };

    return (
        <PageColumn gap={12}>
            <PageHeader title={t('pub.accounts.title')} back={{ label: backLabel, onClick: onBack }} />

            {/* The hosting company: needed, and one is enough. */}
            <GroupLabel>{t('pub.accounts.group.hosting')}</GroupLabel>
            <Card style={{ padding: '0 16px' }}>
                {serviceRow({ id: 'hetzner', label: labelOf.hetzner }, !(onServers && accounts.hetzner))}
                {onServers && accounts.hetzner && (
                    <ListRow
                        leading={
                            <span
                                aria-hidden
                                style={{
                                    inlineSize: 36,
                                    blockSize: 36,
                                    borderRadius: '50%',
                                    display: 'grid',
                                    placeItems: 'center',
                                    background: 'var(--surface-3)',
                                    color: 'var(--muted)',
                                }}
                            >
                                <Icon name="server" size={18} />
                            </span>
                        }
                        title={t('pub.servers.title')}
                        subtitle={serversLine ? <span data-testid="account-servers-state" style={{ unicodeBidi: 'plaintext' }}>{serversLine}</span> : undefined}
                        chevron
                        onClick={onServers}
                        stack={false}
                        dataButton="account-servers"
                        last
                    />
                )}
            </Card>


            {/* Extras: not needed to run a relay. */}
            <GroupLabel>{t('pub.accounts.group.extra')}</GroupLabel>
            <Card style={{ padding: '0 16px' }}>
                {serviceRow({ id: 'cloudflare', label: labelOf.cloudflare }, false)}
                {serviceRow({ id: 'google', label: labelOf.google }, false)}
                {serviceRow({ id: 'github', label: labelOf.github }, false)}
                <div data-account="inbox" data-connected={inboxOn === null ? 'unknown' : String(inboxOn)}>
                    <ListRow
                        leading={
                            <span
                                aria-hidden
                                style={{
                                    inlineSize: 36,
                                    blockSize: 36,
                                    borderRadius: '50%',
                                    display: 'grid',
                                    placeItems: 'center',
                                    background: 'var(--surface-3)',
                                    color: inboxOn ? 'var(--green)' : 'var(--muted)',
                                }}
                            >
                                <Icon name="download" size={18} />
                            </span>
                        }
                        title={t('pub.ft.inbox.title')}
                        subtitle={
                            inboxOn ? (
                                <span style={{ color: 'var(--green)' }} data-testid="account-inbox-state">
                                    {t('pub.ft.inbox.connected')}
                                </span>
                            ) : undefined
                        }
                        chevron
                        onClick={() => setOpen('inbox')}
                        stack={false}
                        dataButton="account-inbox"
                        last
                    />
                </div>
            </Card>

            {open === 'hetzner' && (
                <HetznerSheet
                    t={t}
                    connected={accounts.hetzner}
                    account={accounts.hetznerAccount}
                    onClose={() => {
                        setOpen(null);
                        reload();
                    }}
                    onConnected={() => reload()}
                    onDisconnected={() => {
                        setOpen(null);
                        reload();
                    }}
                />
            )}
            {open === 'cloudflare' && (
                <CloudflareSheet
                    t={t}
                    zone={accounts.cloudflare.connected ? accounts.cloudflare.zone : null}
                    extra={accounts.cloudflare.extra}
                    onClose={() => {
                        setOpen(null);
                        reload();
                    }}
                    onConnected={() => reload()}
                    onDisconnected={() => {
                        setOpen(null);
                        reload();
                    }}
                />
            )}
            {open === 'google' && (
                <GoogleSheet
                    t={t}
                    google={accounts.google}
                    onClose={() => {
                        setOpen(null);
                        reload();
                    }}
                    onConnected={() => reload()}
                    onDisconnected={() => {
                        setOpen(null);
                        reload();
                    }}
                />
            )}
            {open === 'inbox' && (
                <ReportsInbox
                    t={t}
                    api={inbox}
                    onClose={() => {
                        setOpen(null);
                        reloadInbox();
                    }}
                />
            )}
            {open === 'github' && (
                <GithubSheet
                    t={t}
                    github={accounts.github}
                    onClose={() => {
                        setOpen(null);
                        reload();
                    }}
                    onConnected={() => reload()}
                    onDisconnected={() => {
                        setOpen(null);
                        reload();
                    }}
                />
            )}
        </PageColumn>
    );
}
