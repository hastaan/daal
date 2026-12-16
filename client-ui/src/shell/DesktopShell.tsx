// DesktopShell.tsx — the computer host (≥1024 px), spec C9.
//
// A calm desktop window, not a stretched phone or a cockpit (layout B,
// "one centred column", 2026-12-16):
//   - a 200 px sidebar: the mark and name on top (and the test-mode
//     marker under them while test mode is on); the same places as the
//     phone tabs, no section labels, shortcut hints on hover/focus only,
//     and a dot on Connection for the connection's state; a warning
//     only when the engine stops answering; at the bottom a quiet
//     "Erase Daal…" row and the version;
//   - the page, one centred column. No status strip on top: the dot,
//     the time under the headline and the sidebar warning do its jobs.
//     Status is an inner page of Settings, as on the phone.

import { useEffect, useState } from 'react';
import type { Locale } from '../lib/i18n';
import { Prefs } from '../lib/prefs';
import { Badge, DaalGlyph, SidebarFull, Icon, shortcutLabel } from '../design/primitives';
import type { ConnState } from '../contract/D2Contract';
import { useContract } from '../contract/ContractProvider';
import { markerText, useFieldTestStatus } from '../lib/fieldTest';
import ConnectionPage from '../d2pages/ConnectionPage';
import NetworkPage from '../d2pages/NetworkPage';
import SettingsPage, { VersionText } from '../d2pages/SettingsPage';
import PublisherPage from '../d2pages/PublisherPage';
import PanicWipeDialog from '../components/PanicWipeDialog';
import OpenedFileToast from './OpenedFileToast';
import { useConnStatus } from './StatusStrip';
import { useShellNav, visibleSections, type ShellSection } from './useShellNav';

interface Props {
    locale: Locale;
    onLocaleChange: (l: Locale) => void;
    engineHealthy: boolean;
    appVersion: string;
    t: (k: string) => string;
}

export const NAV_LABEL_KEY: Record<ShellSection, string> = {
    connection: 'nav.connection',
    network: 'nav.network',
    publisher: 'nav.publisher',
    settings: 'nav.settings',
};

/** Ctrl/⌘ + 1..n picks the n-th visible place. */
export function useNavShortcuts(order: ShellSection[], pick: (s: ShellSection) => void) {
    const key = order.join(',');
    useEffect(() => {
        const order = key.split(',') as ShellSection[];
        const onKey = (e: KeyboardEvent) => {
            if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
            const n = Number(e.key);
            if (!Number.isInteger(n) || n < 1 || n > order.length) return;
            e.preventDefault();
            pick(order[n - 1]);
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, [key, pick]);
}

/** The dot on "Connection": the state the old strip's badge showed, in
 *  its words. */
export function connDot(state: ConnState, t: (k: string) => string) {
    if (state === 'connected') return { tone: 'good' as const, label: t('connection.connected') };
    if (state === 'connecting') return { tone: 'gold' as const, label: t('status.badge.connecting') };
    if (state === 'error') return { tone: 'bad' as const, label: t('connection.disconnected') };
    return { tone: 'none' as const, label: t('connection.disconnected') };
}

export default function DesktopShell({ locale, onLocaleChange, engineHealthy, appVersion, t }: Props) {
    const [publisherEnabled, setPublisherEnabled] = useState(Prefs.publisherEnabled());
    const nav = useShellNav(publisherEnabled);
    const order = visibleSections(publisherEnabled);
    useNavShortcuts(order, nav.pick);
    const { state } = useConnStatus();
    // Test mode (specs/field-test-v1.md §10): the marker stays in sight
    // on every page, under the name.
    const ft = useFieldTestStatus(useContract());

    return (
        <div
            style={{
                height: '100%',
                display: 'flex',
                flexDirection: 'column',
                background: 'var(--bg)',
                color: 'var(--fg)',
                minHeight: 0,
            }}
        >
            <div
                style={{
                    flex: 1,
                    minHeight: 0,
                    display: 'grid',
                    gridTemplateColumns: '200px minmax(0, 1fr)',
                }}
            >
                <SidebarFull
                    width={200}
                    header={<SidebarHeader t={t} marker={ft.on ? markerText(t, locale, ft) : null} />}
                    afterNav={
                        engineHealthy ? null : (
                            <div style={{ padding: '12px 16px 0' }}>
                                <Badge tone="warn" size="sm" wrap onClick={() => nav.navigate('status')} dataButton="engine-warning">
                                    {t('engine.degraded')}
                                </Badge>
                            </div>
                        )
                    }
                    active={nav.section}
                    onChange={(id) => nav.pick(id as ShellSection)}
                    sections={[
                        {
                            label: '',
                            items: order.map((id, i) => ({
                                id,
                                label: t(NAV_LABEL_KEY[id]),
                                shortcut: shortcutLabel(i + 1),
                                dot: id === 'connection' ? connDot(state, t) : undefined,
                            })),
                        },
                    ]}
                    footer={<SidebarFooter t={t} appVersion={appVersion} onErase={() => nav.setEraseOpen(true)} />}
                />
                <main
                    key={nav.eraseEpoch}
                    style={{
                        minWidth: 0,
                        minHeight: 0,
                        overflow: 'auto',
                        background: 'var(--bg)',
                        display: 'flex',
                    }}
                >
                    {nav.section === 'connection' && <ConnectionPage t={t} onNavigate={nav.navigate} />}
                    {nav.section === 'network' && <NetworkPage t={t} onNavigate={nav.navigate} />}
                    {nav.section === 'settings' && (
                        <SettingsPage
                            t={t}
                            locale={locale}
                            appVersion={appVersion}
                            onLocaleChange={onLocaleChange}
                            publisherEnabled={publisherEnabled}
                            onPublisherEnabledChange={(v) => {
                                Prefs.setPublisherEnabled(v);
                                setPublisherEnabled(v);
                            }}
                            subPage={nav.settingsPage}
                            onSubPageChange={nav.setSettingsPage}
                            onErased={nav.afterErase}
                        />
                    )}
                    {nav.section === 'publisher' && publisherEnabled && <PublisherPage t={t} locale={locale} />}
                </main>
            </div>

            {nav.eraseOpen && <PanicWipeDialog t={t} onClose={() => nav.setEraseOpen(false)} onErased={nav.afterErase} />}
            {nav.fileWaiting && (
                <OpenedFileToast t={t} onOpen={nav.openWaitingFile} onDismiss={nav.dismissFileWaiting} />
            )}
        </div>
    );
}

/** The sidebar's top: the eagle and the name; under them, while test
 *  mode is on, its marker. */
function SidebarHeader({ t, marker }: { t: (k: string) => string; marker: string | null }) {
    return (
        <div style={{ paddingInline: 16, paddingBlockEnd: 8 }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8, height: 64 }}>
                <DaalGlyph variant="raster" size={38} />
                <span style={{ fontFamily: 'var(--font-display)', fontSize: 20, fontWeight: 600, lineHeight: 1, color: 'var(--fg)' }}>
                    {t('app.title')}
                </span>
            </div>
            {marker && (
                <span data-fieldtest-marker style={{ display: 'inline-flex', minWidth: 0, maxWidth: '100%' }}>
                    <Badge tone="info" size="sm" wrap>
                        {marker}
                    </Badge>
                </span>
            )}
        </div>
    );
}

/** The sidebar's foot: a quiet erase row (red only on hover or focus,
 *  never a filled red button) and the version. */
export function SidebarFooter({ t, appVersion, onErase }: { t: (k: string) => string; appVersion: string; onErase: () => void }) {
    const [hot, setHot] = useState(false);
    return (
        <div style={{ display: 'grid', gap: 2, marginInline: -10 }}>
            <button
                type="button"
                data-button="erase"
                onClick={onErase}
                onMouseEnter={() => setHot(true)}
                onMouseLeave={() => setHot(false)}
                onFocus={() => setHot(true)}
                onBlur={() => setHot(false)}
                style={{
                    appearance: 'none',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    minHeight: 36,
                    width: '100%',
                    paddingInline: 10,
                    background: 'transparent',
                    border: 0,
                    borderRadius: 8,
                    color: hot ? 'var(--red)' : 'var(--muted)',
                    fontFamily: 'var(--font-body)',
                    fontSize: 12,
                    textAlign: 'start',
                    cursor: 'pointer',
                    transition: 'color var(--t-fast)',
                }}
            >
                <Icon name="erase" size={16} />
                <span>{t('nav.erase')}</span>
            </button>
            {appVersion && (
                <div style={{ fontSize: 11, color: 'var(--muted)', paddingInline: 10 }}>
                    <VersionText t={t} version={appVersion} />
                </div>
            )}
        </div>
    );
}
