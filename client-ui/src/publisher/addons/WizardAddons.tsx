// WizardAddons — «More protection (optional)» while building a relay.
//
//   WizardAddonsStep — the build wizard's step before «Create my relay»:
//     the relay page's rows (the standby, Cloudflare, Google, and the two
//     update-note switches, GitHub and DNS), each a title, its cost and a
//     switch, all off. A switch whose account is not connected opens that
//     account's sheet (Cloudflare, Google) here, then comes back on.
//     Nothing is rented or set up here: it is only the choice.
//   WizardAddonsProgress — the finishing screen: each chosen extra as it
//     is turned on after the relay is built (wizardAddons.ts). A failure
//     is one plain line and «Try again» (the raw error under the card's
//     one Details, after the extra's title);
//     the relay works either way, and its page offers the same. The
//     status sits beside the title on a wide screen and under it on a
//     narrow one, so a long status never squeezes the title.

import { useState } from 'react';
import { Button, StateIcon, Toggle } from '../../design/primitives';
import { CloudflareSheet, GithubSheet, GoogleSheet } from './AccountSheets';
import { useAccounts } from './accounts';
import type { AccountsState } from './accounts';
import { ADDON_COPY } from './addonText';
import type { AddonKind } from './addonTypes';
import { ErrorNote, MONO, MUTED } from './addonUi';
import { addonErrorText } from './addonErrors';
import { WhatIsThis } from '../Disclosure';
import { ADDON_ORDER, addonNeed } from './wizardAddons';
import type { ApplyState } from './wizardAddons';

const CARD: React.CSSProperties = {
    background: 'var(--surface)',
    border: '1px solid var(--line-soft)',
    borderRadius: 'var(--r-card)',
    padding: '0 16px',
};

export function WizardAddonsStep({
    t,
    chosen,
    onChange,
    accounts: given,
}: {
    t: (k: string) => string;
    chosen: readonly AddonKind[];
    onChange: (next: AddonKind[]) => void;
    /** The accounts, for tests; read from the shell otherwise. */
    accounts?: AccountsState;
}) {
    const read = useAccounts(given == null);
    const accounts = given ?? read.accounts;
    // The account sheet open, and the switch it turns on once connected.
    const [open, setOpen] = useState<{ k: 'cloudflare' | 'google' | 'github'; then: AddonKind } | null>(null);

    const set = (kind: AddonKind, on: boolean) => {
        const next = ADDON_ORDER.filter((k) => (k === kind ? on : chosen.includes(k)));
        onChange(next);
    };
    const toggle = (kind: AddonKind, on: boolean) => {
        if (!on) return set(kind, false);
        const need = addonNeed(kind, accounts);
        if (need !== 'ready') return setOpen({ k: need, then: kind });
        set(kind, true);
    };

    return (
        <div data-testid="wizard-addons" style={{ display: 'grid', gap: 12 }}>
            <div style={CARD}>
                {ADDON_COPY.map((c, i) => {
                    const on = chosen.includes(c.kind);
                    // The same cost words as the relay page; a missing
                    // account is not said: the switch opens its sheet.
                    const cost = t(c.costKey);
                    const titleId = `wizard-addon-${c.kind}-title`;
                    return (
                        <div
                            key={c.kind}
                            data-testid={`wizard-addon-${c.kind}`}
                            data-chosen={String(on)}
                            role="group"
                            aria-labelledby={titleId}
                            style={{ display: 'flex', alignItems: 'center', gap: 12, padding: '14px 0', borderTop: i === 0 ? 'none' : '1px solid var(--line)' }}
                        >
                            <span style={{ flex: 1, minWidth: 0, display: 'grid', gap: 2 }}>
                                <span id={titleId} style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)' }}>
                                    {t(c.titleKey)}
                                </span>
                                <span data-testid={`wizard-addon-${c.kind}-cost`} style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.5 }}>
                                    {cost}
                                </span>
                            </span>
                            <Toggle
                                checked={on}
                                onChange={(v) => toggle(c.kind, v)}
                                ariaLabel={t(c.titleKey)}
                                dataButton={`wizard-addon-${c.kind}-toggle`}
                            />
                        </div>
                    );
                })}
            </div>

            {open?.k === 'cloudflare' && (
                <CloudflareSheet
                    t={t}
                    zone={null}
                    onClose={() => setOpen(null)}
                    onConnected={() => {
                        setOpen(null);
                        read.reload();
                        set(open.then, true);
                    }}
                />
            )}
            {open?.k === 'google' && (
                <GoogleSheet
                    t={t}
                    google={accounts.google}
                    onClose={() => setOpen(null)}
                    onConnected={() => {
                        setOpen(null);
                        read.reload();
                        set('google', true);
                    }}
                />
            )}
            {open?.k === 'github' && (
                <GithubSheet
                    t={t}
                    github={accounts.github}
                    onClose={() => setOpen(null)}
                    onConnected={() => {
                        setOpen(null);
                        read.reload();
                        set('gittag', true);
                    }}
                />
            )}
        </div>
    );
}

export function WizardAddonsProgress({
    t,
    progress,
    onRetry,
}: {
    t: (k: string) => string;
    progress: Partial<Record<AddonKind, ApplyState>>;
    /** «Try again» on a failed one. */
    onRetry: (kind: AddonKind) => void;
}) {
    const kinds = ADDON_ORDER.filter((k) => progress[k] != null);
    if (kinds.length === 0) return null;
    // The raw text of each failed one, for the card's one fold.
    const raws = kinds.flatMap((kind) => {
        const st = progress[kind]!;
        if (st.k !== 'failed') return [];
        const raw = addonErrorText(t, st.error).detail;
        const copy = ADDON_COPY.find((c) => c.kind === kind)!;
        return raw ? [{ kind, title: t(copy.titleKey), raw }] : [];
    });
    return (
        <section data-testid="wizard-addons-progress" style={{ width: '100%', textAlign: 'start', display: 'grid', gap: 8 }}>
            <div style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)' }}>{t('pub.addons.title')}</div>
            <div style={CARD}>
                {kinds.map((kind, i) => {
                    const st = progress[kind]!;
                    const copy = ADDON_COPY.find((c) => c.kind === kind)!;
                    const status =
                        st.k === 'on'
                            ? t(st.waitsForPerson ? 'pub.addons.cdn.waits_person' : 'pub.addons.state.on')
                            : st.k === 'running'
                              ? t('pub.addons.state.running')
                              : st.k === 'waiting'
                                ? t('pub.addons.wizard.waiting')
                                : '';
                    return (
                        <div
                            key={kind}
                            data-testid={`wizard-addon-${kind}-progress`}
                            data-state={st.k}
                            style={{ display: 'grid', gap: 4, padding: '12px 0', borderTop: i === 0 ? 'none' : '1px solid var(--line)' }}
                        >
                            <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8 }}>
                                <span style={{ flexShrink: 0, paddingTop: 1 }}>
                                    <StateIcon
                                        state={st.k === 'on' ? 'ok' : st.k === 'failed' ? 'bad' : st.k === 'running' ? 'busy' : 'none'}
                                        size={18}
                                    />
                                </span>
                                {/* Title and status share a line only while both
                                    fit; otherwise the status wraps under the
                                    title, which keeps at least 12em. */}
                                <span style={{ flex: 1, minWidth: 0, display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', columnGap: 8, rowGap: 2 }}>
                                    <span
                                        data-testid={`wizard-addon-${kind}-title`}
                                        style={{ flex: '1 1 12em', minWidth: 0, fontSize: 14, fontWeight: 600, color: 'var(--fg)' }}
                                    >
                                        {t(copy.titleKey)}
                                    </span>
                                    {status && (
                                        <span
                                            data-testid={`wizard-addon-${kind}-status`}
                                            data-waits={st.k === 'on' && st.waitsForPerson ? 'person' : undefined}
                                            style={{
                                                ...MUTED,
                                                flex: '0 1 auto',
                                                minWidth: 0,
                                                color: st.k === 'on' && !st.waitsForPerson ? 'var(--green)' : undefined,
                                            }}
                                        >
                                            {status}
                                        </span>
                                    )}
                                </span>
                            </div>
                            {st.k === 'failed' && (
                                <div data-testid={`wizard-addon-${kind}-failed`} style={{ display: 'grid', gap: 4, justifyItems: 'start', paddingInlineStart: 26 }}>
                                    <ErrorNote t={t} error={st.error} noFold />
                                    <Button size="sm" variant="secondary" onClick={() => onRetry(kind)} dataButton={`wizard-addon-${kind}-retry`}>
                                        {t('pub.addons.try_again')}
                                    </Button>
                                </div>
                            )}
                        </div>
                    );
                })}
                {raws.length > 0 && (
                    <div data-testid="wizard-addons-details" style={{ borderTop: '1px solid var(--line)', padding: '4px 0' }}>
                        <WhatIsThis label={t('ui.details')} dataButton="wizard-addons-details">
                            {raws.map((r) => (
                                <div key={r.kind} style={{ display: 'grid', gap: 2 }}>
                                    <span style={{ ...MUTED, fontWeight: 600 }}>{r.title}</span>
                                    <div style={MONO} dir="ltr">
                                        {r.raw}
                                    </div>
                                </div>
                            ))}
                        </WhatIsThis>
                    </div>
                )}
            </div>
        </section>
    );
}
