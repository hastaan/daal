// RelayGonePanel — what the app says after a rebuild deleted the relay
// and could not build the replacement.
//
// WHY THIS IS A PANEL AND NOT AN ERROR TOAST
//
// The failure it reports outlives the sheet that caused it. L4/L5/L6
// delete the server before building the new one (`reprovision`
// deliberately does not re-create), so a failure in the second half
// leaves no relay — and the error string that reported it disappears
// the moment the operator closes the sheet. Everything after that
// point is a screen offering actions against a machine that no longer
// exists: swap the address, rotate credentials, change the disguise,
// delete the server. Each fails as a transport error, which reads as
// network trouble rather than "your relay was destroyed".
//
// So the state is persisted (operators.status = 'rebuild_failed') and
// rendered here, at the top of the danger zone, above every action it
// invalidates.
//
// WHY THE AUDIT IS ON THIS PANEL
//
// The worst part of this failure is not the lost relay, it is what may
// still be running. A failed provision can leave a half-built server
// billing and an SSH key that BLOCKS the next attempt — which has
// already happened to this project's own operator. The verb that finds
// those is `daal-deploy account-audit`, and until now the only thing
// pointing at it was an English sentence telling the operator to run a
// command with `--token-file <token>`: a shell they do not have, and a
// file that does not exist because the credential lives in device
// custody. Same verb, same report, reachable.
//
// It is READ-ONLY. `account-reclaim` deletes, and it is deliberately
// not wired to a button here — the read-only verb and the destructive
// one should not be one tap apart any more than they are one typo
// apart in the CLI.
import { useState } from 'react';
import { Wizard } from './wizardCommands';
import { failureKey, failureParts } from './failureText';
import type { AccountAuditReport } from './wizardCommands';
import { Button, Card, Disclosure } from '../design/primitives';

const BODY: React.CSSProperties = { fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 };
const MUTED: React.CSSProperties = { ...BODY, color: 'var(--muted)', fontSize: 12 };
const MONO: React.CSSProperties = { fontFamily: 'var(--font-mono)', fontSize: 12 };

/** The kind of a leftover in plain words, as data: the auditor's
 *  kinds (provider/audit.go: server, floating-ip, ssh-key, firewall;
 *  the harness writes primary_ip and ssh_key). An unknown kind is
 *  shown as it came. The id goes under Details. */
const KIND_KEY: Record<string, string> = {
    server: 'pub.danger.gone.kind.server',
    'floating-ip': 'pub.danger.gone.kind.address',
    'primary-ip': 'pub.danger.gone.kind.address',
    'ssh-key': 'pub.danger.gone.kind.key',
    firewall: 'pub.danger.gone.kind.firewall',
};

export function kindLabel(t: (k: string) => string, kind: string): string {
    const k = KIND_KEY[kind.replace(/_/g, '-')];
    return k ? t(k) : kind;
}

export function RelayGonePanel({
    t,
    operatorId,
}: {
    t: (k: string) => string;
    operatorId: number;
}) {
    const [busy, setBusy] = useState(false);
    const [report, setReport] = useState<AccountAuditReport | null>(null);
    const [err, setErr] = useState<{ lines: string[]; more: string[]; raw: string } | null>(null);

    const run = async () => {
        setBusy(true);
        setErr(null);
        try {
            setReport(await Wizard.accountAudit(operatorId));
        } catch (e) {
            const p = failureParts(t, e);
            // The panel says there is no relay, and what was not reached
            // is the hosting company: "Daal could not reach the relay."
            // would be false here (CALM-TEXT design 2 §2.5).
            const lines = failureKey(e) === 'pub.fail.unreachable' ? [t('pub.fail.generic')] : p.lines;
            setErr({ lines, more: p.fold, raw: p.raw });
        } finally {
            setBusy(false);
        }
    };

    return (
        <Card>
            <div style={{ display: 'grid', gap: 10 }}>
                <div style={{ ...BODY, fontWeight: 600, color: 'var(--red)' }}>
                    {t('pub.danger.gone.title')}
                </div>
                {/* The next step (floor 3). */}
                <div style={BODY}>{t('pub.danger.gone.next')}</div>
                {/* What may still cost money, beside the button that finds
                    it (floor 7); the report says the rest once it is in. */}
                {!report && <div style={BODY}>{t('pub.danger.gone.audit_why')}</div>}
                <span>
                    <Button variant="secondary" onClick={() => void run()} disabled={busy} dataButton="gone-check">
                        {busy ? t('pub.danger.gone.checking') : t('pub.danger.gone.check')}
                    </Button>
                </span>
                {err && (
                    <div data-testid="gone-error" style={{ ...MUTED, color: 'var(--red)', whiteSpace: 'pre-line' }}>
                        {err.lines.join('\n')}
                    </div>
                )}

                {report && (
                    <div data-testid="gone-report" style={{ display: 'grid', gap: 6 }}>
                        {/* THE FIELD THAT DECIDES WHETHER ANY OF THIS
                            MEANS ANYTHING. A resource is an orphan
                            because no server stands behind it; if the
                            server list could not be read, that claim
                            cannot be made about anything, and an empty
                            list would otherwise read as a clean
                            account. */}
                        {/* "This list may be incomplete." only over a
                            list: with nothing found it would name a list
                            that is not there (RR-03). */}
                        {!report.server_list_complete && report.resources.length > 0 && (
                            <div style={{ ...BODY, color: 'var(--red)' }}>
                                {t('pub.danger.gone.incomplete')}
                            </div>
                        )}
                        {report.resources.length === 0 ? (
                            // "Nothing is left" only when the check could
                            // read everything: a warning (a list of
                            // addresses or keys it could not read) or an
                            // incomplete server list leaves the money line
                            // in view instead (floor 7).
                            report.server_list_complete && report.warnings.length === 0 ? (
                                <div style={BODY}>{t('pub.danger.gone.nothing')}</div>
                            ) : (
                                <div style={BODY} data-testid="gone-money">
                                    {t('pub.danger.gone.audit_why')}
                                </div>
                            )
                        ) : (
                            <>
                                {/* Not "remove these": the check runs
                                    without any relay's record, so a server
                                    another relay uses is listed too. */}
                                <div style={BODY}>{t('pub.danger.gone.found')}</div>
                                {report.resources.map((r, i) => (
                                    <div
                                        key={`${r.kind}:${r.id}:${i}`}
                                        style={{
                                            border: '1px solid var(--line)',
                                            borderRadius: 'var(--radius-md)',
                                            padding: '8px 10px',
                                            display: 'flex',
                                            flexWrap: 'wrap',
                                            alignItems: 'baseline',
                                            gap: 8,
                                        }}
                                    >
                                        <span style={BODY}>
                                            {kindLabel(t, r.kind)}
                                            {r.name ? (
                                                <>
                                                    {' · '}
                                                    <span style={MONO} dir="ltr">
                                                        {r.name}
                                                    </span>
                                                </>
                                            ) : null}
                                        </span>
                                        {/* Which leftovers charge them
                                            (floor 7), as a chip. */}
                                        {r.billing && (
                                            <span
                                                data-testid="gone-billing"
                                                style={{ ...BODY, fontSize: 12, color: 'var(--red)', fontWeight: 600 }}
                                            >
                                                {t('pub.danger.gone.billing')}
                                            </span>
                                        )}
                                    </div>
                                ))}
                            </>
                        )}
                    </div>
                )}

                <Disclosure summary={t('ui.details')} dataButton="gone-details">
                    <div style={{ display: 'grid', gap: 6 }}>
                        <div style={MUTED}>{t('pub.danger.gone.body')}</div>
                        {report && !report.server_list_complete && (
                            <div style={MUTED}>{t('pub.danger.gone.incomplete_why')}</div>
                        )}
                        {report && !report.server_list_complete && report.resources.length === 0 && (
                            <div style={MUTED}>{t('pub.danger.gone.nothing_unproven')}</div>
                        )}
                        {/* The auditor's own words, in English: evidence to
                            check against the hosting company's website. */}
                        {/* Each leftover's id is here, never on the row. */}
                        {report?.resources.map((r, i) => (
                            <div key={`d${i}`} dir="ltr" style={{ ...MUTED, textAlign: 'start' }}>
                                {[`${r.kind} ${r.id}`, r.reason, r.hint].filter(Boolean).join(' · ')}
                            </div>
                        ))}
                        {report?.warnings.map((w, i) => (
                            <div key={`w${i}`} dir="ltr" style={{ ...MUTED, textAlign: 'start' }}>
                                {w}
                            </div>
                        ))}
                        {err?.more.map((l, i) => (
                            <div key={`e${i}`} style={{ ...MUTED, whiteSpace: 'pre-line', unicodeBidi: 'plaintext', textAlign: 'start' }}>
                                {l}
                            </div>
                        ))}
                        {/* The raw text, left to right, as it came. */}
                        {err?.raw && (
                            <div dir="ltr" data-raw="true" style={{ ...MUTED, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}>
                                {err.raw}
                            </div>
                        )}
                    </div>
                </Disclosure>
            </div>
        </Card>
    );
}
