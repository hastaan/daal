// HealthPanel — "is my relay working?", answered as far as this phone
// can answer it (D3). Logic and wording rules live in relayHealth.ts.
//
// One row (spec C7.2 §3): a badge, the time of the check and a "check
// now" icon. Under it, always, the hedge (MUST KEEP 7): this phone
// cannot see blocking inside Iran, so no badge reads as a verdict on
// Iran (the longer limit is in Details). Only the checks that FAILED are listed on the card, ways
// that do not answer as one count when there are several, and never a
// line the renew banner above already says; why, the full checklist and
// the raw text are behind one "Details" fold (CALM-TEXT pattern §3.4).

import { Badge, Card, Disclosure, IconButton, Icon, StateIcon } from '../design/primitives';
import type { BadgeTone } from '../design/primitives';
import { formatTime } from '../lib/format';
import type { RelayHealth } from './wizardCommands';
import type { Failure } from './failureText';
import { CERT_FIX, certAndReleaseDetails, certLine, healthIsFresh, healthLines, renderLine } from './relayHealth';
import type { CertFix, HealthLine } from './relayHealth';
import { num, useDeviceT, useLocale } from './ui';

const SUB: React.CSSProperties = { fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 };

const BADGE: Record<RelayHealth['overall'], { tone: BadgeTone; key: string }> = {
    working: { tone: 'good', key: 'pub.relays.status.working' },
    partly: { tone: 'warn', key: 'pub.relays.status.partly' },
    not_working: { tone: 'bad', key: 'pub.relays.status.not_working' },
    unknown: { tone: 'neutral', key: 'pub.relays.status.not_checked' },
};

/** At most this many failing lines on the card; the rest are in Details. */
export const HEALTH_FAILING_MAX = 5;

const PEOPLE_KEYS = new Set(['pub.renew.banner.missing', 'pub.renew.banner.missing_one']);
const EVERYONE_KEY = 'pub.renew.banner.everyone_missing';

/** True when the renew banner above (its key, `renewBannerText`) already
 *  shows this line: "Everyone needs a new file." covers both missing
 *  lines; a people count covers the people line only (the file for
 *  everyone is not in that count); the everyone line covers itself. */
export function bannerSays(bannerKey: string | undefined, key: string): boolean {
    if (!bannerKey) return false;
    if (bannerKey === 'pub.renew.banner') return PEOPLE_KEYS.has(key) || key === EVERYONE_KEY;
    if (PEOPLE_KEYS.has(bannerKey)) return PEOPLE_KEYS.has(key);
    return bannerKey === EVERYONE_KEY && key === EVERYONE_KEY;
}

/** The lines a person must see without opening anything: only failures,
 *  without what the banner says, and two or more ways that do not answer
 *  as one line with their count (Details still names each). */
export function failingLines(lines: HealthLine[], bannerKey?: string): HealthLine[] {
    const bad = lines.filter((l) => l.tone === 'bad' && !l.detailsOnly && !bannerSays(bannerKey, l.key));
    const silent = bad.filter((l) => l.key === 'pub.health.way.no_answer').length;
    const out: HealthLine[] = [];
    for (const l of bad) {
        if (silent >= 2 && l.key === 'pub.health.way.no_answer') {
            if (!out.some((o) => o.key === 'pub.health.ways_no_answer')) {
                out.push({ key: 'pub.health.ways_no_answer', n: silent, tone: 'bad' });
            }
            continue;
        }
        out.push(l);
    }
    return out.slice(0, HEALTH_FAILING_MAX);
}

function LineRow({ t, l }: { t: (k: string) => string; l: HealthLine }) {
    const locale = useLocale();
    return (
        <li style={{ display: 'flex', gap: 8, alignItems: 'flex-start', fontSize: 13, lineHeight: 1.5 }}>
            <span style={{ display: 'inline-flex', paddingBlockStart: 1, flexShrink: 0 }}>
                <StateIcon state={l.tone === 'good' ? 'ok' : l.tone === 'bad' ? 'bad' : 'off'} size={16} />
            </span>
            <span style={{ color: l.tone === 'neutral' ? 'var(--muted)' : 'var(--fg)', fontWeight: l.serious ? 600 : 400 }}>
                {renderLine(t, l, (n) => num(locale, n))}
            </span>
        </li>
    );
}

const LIST: React.CSSProperties = { listStyle: 'none', margin: 0, padding: 0, display: 'grid', gap: 6 };

export function HealthPanel({
    t,
    health,
    busy,
    failed,
    now,
    onCheck,
    onRenew,
    bannerKey,
    onCertFix,
    certHeals = false,
    certFix = CERT_FIX,
}: {
    t: (k: string) => string;
    health: RelayHealth | null;
    busy: boolean;
    /** The check itself could not run: a plain sentence, and the raw
     *  text for Details (see `healthFailure`). */
    failed: Failure | null;
    now: number;
    onCheck: () => void;
    /** Present when people are missing on the server: go to D2. */
    onRenew?: () => void;
    /** The key of the renew banner above the card, when it shows. */
    bannerKey?: string;
    /** CERT-90D: opens "Change the disguise" for a certificate that ends.
     *  Offered only when that renews it for people (`certFix`) and
     *  `certHeals`. */
    onCertFix?: () => void;
    /** People's apps learn a disguise change by themselves (the pack
     *  names a refresh address, or the GitHub note covers everyone): the
     *  test the disguise confirm uses for its "nobody needs a new file"
     *  line. Without it the change costs the main way for everyone who
     *  holds a file, so the card offers no button (review W3-3C-R3).
     *  Details still names the disguise change as the fix: under outcome
     *  A a new file alone does not renew it (review W3-REP-APP-1). */
    certHeals?: boolean;
    /** A parameter only so both outcomes can be tested. */
    certFix?: CertFix;
}) {
    const locale = useLocale();
    const dt = useDeviceT(t);
    const lines = health ? healthLines(t, health) : [];
    const failing = health && health.overall !== 'working' ? failingLines(lines, bannerKey) : [];
    const stale = health ? !healthIsFresh(health, now) : false;
    const b = health ? BADGE[health.overall] : BADGE.unknown;
    const showRenew = !!onRenew && !!health && ((health.people_missing ?? 0) > 0 || health.everyone_missing === true);
    // The certificate line shows whatever the badge says: a relay that
    // works today loses a way on the date (CERT-90D).
    const cert = certLine(health, now);
    const certText = cert ? t(cert.key).replace('{days}', num(locale, cert.days)) : '';
    const fixable = certFix === 'disguise' && certHeals;
    // Details follows the outcome, not the button. Under outcome A a new
    // file carries the same certificate, so "people need a new file"
    // would be a false fix; the disguise change renews it, and its
    // confirm shows who then needs a file (review W3-REP-APP-1).
    const more = certAndReleaseDetails(health, now, certFix);
    return (
        <Card>
            <div style={{ display: 'grid', gap: 8 }} data-testid="health-panel">
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, minHeight: 44 }}>
                    <div style={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                        {busy ? (
                            <Badge tone="neutral" pulse>
                                {t('pub.health.checking')}
                            </Badge>
                        ) : (
                            <Badge tone={b.tone}>{t(b.key)}</Badge>
                        )}
                        {health && health.checked_at_unix > 0 && (
                            <span style={{ ...SUB, color: stale ? 'var(--amber)' : 'var(--muted)' }} data-testid="health-time">
                                {'· '}
                                {formatTime(locale, health.checked_at_unix)}
                            </span>
                        )}
                    </div>
                    <IconButton
                        label={busy ? t('pub.health.checking') : t('pub.health.check_now')}
                        dataButton="check-now"
                        disabled={busy}
                        onClick={onCheck}
                    >
                        <Icon name="refresh" size={20} />
                    </IconButton>
                </div>

                {/* MUST KEEP 7, always, under the badge. */}
                <div style={SUB} data-testid="health-hedge">
                    {dt('pub.health.hedge')}
                </div>

                {failed && <div style={{ ...SUB, color: 'var(--red)' }}>{failed.message}</div>}

                {failing.length > 0 && (
                    <ul style={LIST} data-testid="health-failing">
                        {failing.map((l, i) => (
                            <LineRow key={i} t={t} l={l} />
                        ))}
                    </ul>
                )}

                {cert && (
                    <div data-testid="health-cert" style={{ display: 'grid', gap: 2 }}>
                        <ul style={LIST}>
                            <li style={{ display: 'flex', gap: 8, alignItems: 'flex-start', fontSize: 13, lineHeight: 1.5 }}>
                                <span style={{ display: 'inline-flex', paddingBlockStart: 1, flexShrink: 0 }}>
                                    <StateIcon state="bad" size={16} />
                                </span>
                                <span style={{ color: 'var(--fg)' }}>{certText}</span>
                            </li>
                        </ul>
                        {fixable && onCertFix && (
                            <div>
                                <button
                                    type="button"
                                    onClick={onCertFix}
                                    data-button="cert-fix"
                                    style={{
                                        appearance: 'none',
                                        background: 'transparent',
                                        border: 0,
                                        padding: '10px 4px',
                                        minHeight: 44,
                                        color: 'var(--gold-warm)',
                                        font: 'inherit',
                                        fontSize: 14,
                                        fontWeight: 600,
                                        cursor: 'pointer',
                                    }}
                                >
                                    {t('pub.danger.rotate_tls.title')}
                                </button>
                            </div>
                        )}
                    </div>
                )}

                {showRenew && (
                    <div>
                        <button
                            type="button"
                            onClick={onRenew}
                            data-button="renew"
                            style={{
                                appearance: 'none',
                                background: 'transparent',
                                border: 0,
                                padding: '10px 4px',
                                minHeight: 44,
                                color: 'var(--gold-warm)',
                                font: 'inherit',
                                fontSize: 14,
                                fontWeight: 600,
                                cursor: 'pointer',
                            }}
                        >
                            {t('pub.renew.action')}
                        </button>
                    </div>
                )}

                {/* One fold (CALM-TEXT): why this phone cannot tell, the
                    whole checklist, and the raw text. */}
                <Disclosure summary={t('ui.details')} dataButton="health-details">
                    <div style={{ display: 'grid', gap: 8 }}>
                        <div style={SUB}>{t('pub.health.limits')}</div>
                        {lines.length > 0 && (
                            <ul style={LIST}>
                                {lines.map((l, i) => (
                                    <LineRow key={i} t={t} l={l} />
                                ))}
                            </ul>
                        )}
                        {more.length > 0 && (
                            <div style={{ display: 'grid', gap: 4 }} data-testid="health-cert-details">
                                {more.map((m) => (
                                    <div key={m.key} style={SUB}>
                                        {m.n == null ? t(m.key) : t(m.key).replace('{days}', num(locale, m.n))}
                                    </div>
                                ))}
                            </div>
                        )}
                        {/* L9: the one Details line of a changed key. */}
                        {lines.some((l) => l.key === 'pub.health.keys_changed') && (
                            <div style={SUB}>{t('pub.relay_keys_changed.more')}</div>
                        )}
                        {failed && failed.detail && (
                            <div dir="ltr" style={{ fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--muted)' }}>
                                {failed.detail}
                            </div>
                        )}
                        {/* F1: a shell before wave 7 put the raw limit
                            tokens here; pub.health.limits says them. */}
                        {(health?.details ?? []).filter((d) => !d.startsWith('limit: ')).map((d, i) => (
                            <div
                                key={i}
                                dir="ltr"
                                style={{ fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--muted)', wordBreak: 'break-word' }}
                            >
                                {d}
                            </div>
                        ))}
                    </div>
                </Disclosure>
            </div>
        </Card>
    );
}
