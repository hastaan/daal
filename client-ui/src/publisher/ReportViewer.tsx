// ReportViewer — "Open a network test report" (network test,
// specs/field-probe-v2.md).
//
// Someone ran the network test and sent a `net-xxxxxxxx.dat`. This
// opens it with the report key on this phone and says, per stage, what
// went through: the answers in words, every raw row under Details, the
// closed codes kept for "Copy as text".
//
// A report is UNTRUSTED (anyone with the address can make one): only
// closed fields are read (reportView.ts), the note is shown as text.
//
// Field test (specs/field-test-v1.md §10.3): a picked file may also be a
// test phone's report (`daal-fieldtest-v1`); `FieldTestReport` shows it
// whole (every section, fieldTestView.ts), and the reports inbox opens
// its kept reports with the same component.

import { useState } from 'react';
import { open as openDialog } from '@tauri-apps/plugin-dialog';
import { Badge, Button, Disclosure, Sheet, StateIcon, useToast } from '../design/primitives';
import { Wizard } from './wizardCommands';
import { PickedFile } from '../recipient/recipientCommands';
import { abortKey } from '../lib/netTest';
import {
    STAGES,
    findingAnswerKey,
    findingLabelKey,
    findingTone,
    openFailureKey,
    parseReport,
    probeKey,
    reportText,
    resultKey,
    resultTone,
    shownVariant,
    stageOf,
} from './reportView';
import type { ReportView } from './reportView';
import { fieldTestText, parseFieldTest } from './fieldTestView';
import type { Block, FieldTestView } from './fieldTestView';
import { writeClipboardText } from '../lib/clipboard';
import { isAndroid } from '../lib/bridge';
import { WhatIsThis } from './Disclosure';

export interface ReportApi {
    /** A file the person picked, staged; null when they picked none. */
    pick(): Promise<string | null>;
    open(path: string): Promise<string>;
    copy(text: string): Promise<void>;
    /** Save the report's JSON as a file (the browser's own download).
     *  Absent where a download goes nowhere (Android's WebView drops a
     *  blob link without a word): the button then copies the JSON. */
    saveJson?(name: string, json: string): Promise<void>;
}

/** The webview's download, where there is one. */
export function jsonSaver(): ReportApi['saveJson'] {
    return isAndroid() ? undefined : saveJsonDownload;
}

/** Hand `json` to the webview as a download named `name`. */
export async function saveJsonDownload(name: string, json: string): Promise<void> {
    const blob = new Blob([json], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    try {
        const a = document.createElement('a');
        a.href = url;
        a.download = name;
        a.rel = 'noopener';
        document.body.appendChild(a);
        a.click();
        a.remove();
    } finally {
        setTimeout(() => URL.revokeObjectURL(url), 1000);
    }
}

export const reportApi: ReportApi = {
    async pick() {
        // No extension filter: Android's picker cannot filter by an
        // extension it does not know.
        const picked = await openDialog({ multiple: false, directory: false });
        if (typeof picked !== 'string') return null;
        return PickedFile.stage(picked);
    },
    open: (path) => Wizard.reportOpen(path),
    copy: async (text) => {
        await writeClipboardText(text);
    },
    saveJson: jsonSaver(),
};

interface Props {
    t: (k: string) => string;
    onClose: () => void;
    api?: ReportApi;
}

const SUB: React.CSSProperties = { fontSize: 13, lineHeight: 1.55, color: 'var(--muted)', margin: 0 };
const H3: React.CSSProperties = { margin: 0, fontSize: 14, fontWeight: 600, color: 'var(--fg)' };
const MONO_MUTED: React.CSSProperties = { fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--muted)' };
const MONO: React.CSSProperties = {
    fontFamily: 'var(--font-mono)',
    fontSize: 12,
    lineHeight: 1.5,
    color: 'var(--fg)',
    overflowWrap: 'anywhere',
};

export function ReportViewer({ t, onClose, api = reportApi }: Props) {
    const [busy, setBusy] = useState(false);
    const [report, setReport] = useState<ReportView | null>(null);
    const [bundle, setBundle] = useState<{ view: FieldTestView; raw: string } | null>(null);
    const [failure, setFailure] = useState<string | null>(null);
    const toast = useToast();

    const choose = async () => {
        setBusy(true);
        setFailure(null);
        try {
            const path = await api.pick();
            if (!path) return;
            const json = await api.open(path);
            const r = parseReport(json);
            const ft = r ? null : parseFieldTest(json);
            if (r) setReport(r);
            else if (ft) setBundle({ view: ft, raw: json });
            else setFailure(t('netTest.open.notReport'));
        } catch (e) {
            setFailure(t(openFailureKey(e)));
        } finally {
            setBusy(false);
        }
    };

    const copy = async () => {
        if (!report) return;
        try {
            await api.copy(reportText(t, report));
            toast.show('good', t('ui.copied'));
        } catch {
            toast.show('bad', t('netTest.report.copyFailed'));
        }
    };

    const why = report ? abortKey(report.abortReason, report.complete) : '';

    return (
        <Sheet title={t('pub.report.title')} width={560} onClose={() => !busy && onClose()}>
            <div style={{ display: 'grid', gap: 14 }} data-testid="report-viewer">
                {bundle && (
                    <>
                        <FieldTestReport t={t} view={bundle.view} raw={bundle.raw} tester="" api={api} />
                        <div>
                            <Button
                                variant="ghost"
                                dataButton="report-another"
                                onClick={() => {
                                    setBundle(null);
                                    setFailure(null);
                                }}
                            >
                                {t('pub.report.another')}
                            </Button>
                        </div>
                    </>
                )}

                {!report && !bundle && (
                    <>
                        {failure && (
                            <p role="alert" data-testid="report-failure" style={{ ...SUB, color: 'var(--red)' }}>
                                {failure}
                            </p>
                        )}
                        <div>
                            <Button leading="file" dataButton="report-pick" disabled={busy} onClick={() => void choose()}>
                                {busy ? t('pub.report.opening') : t('pub.report.pick.go')}
                            </Button>
                        </div>
                    </>
                )}

                {report && (
                    <>
                        <div style={{ display: 'grid', gap: 4 }} data-testid="report-head">
                            <div style={{ fontSize: 14, color: 'var(--fg)', fontWeight: 600 }}>
                                {t(`netTest.label.${report.networkLabel}`)}
                                {report.netKind ? ` · ${t(`netTest.kind.${report.netKind}`)}` : ''}
                            </div>
                            {report.hour && (
                                <div style={SUB}>
                                    <bdi dir="ltr">{report.hour.replace('T', ' ').replace(':00Z', ':00 UTC')}</bdi>
                                </div>
                            )}
                            {/* Only an early stop is news; a finished test says nothing. */}
                            {!report.complete && <div style={SUB}>{t('netTest.report.incomplete')}</div>}
                        </div>

                        {report.findings.length > 0 && (
                            <section style={{ display: 'grid', gap: 6 }} data-testid="report-findings">
                                {report.findings.map((f, i) => (
                                    <div
                                        key={`${f.question}-${f.variant}-${i}`}
                                        style={{ display: 'flex', gap: 8, alignItems: 'flex-start' }}
                                    >
                                        <span style={{ paddingBlockStart: 2, flexShrink: 0 }}>
                                            <StateIcon
                                                state={findingTone(f) === 'good' ? 'ok' : findingTone(f) === 'bad' ? 'bad' : 'none'}
                                                size={16}
                                            />
                                        </span>
                                        <span style={{ fontSize: 13, lineHeight: 1.5, color: 'var(--fg)' }}>
                                            {t(findingLabelKey(f.question))}
                                            {f.variant && (
                                                <>
                                                    {' '}
                                                    <bdi dir="ltr" style={MONO_MUTED}>
                                                        {f.variant}
                                                    </bdi>
                                                </>
                                            )}
                                            <span style={{ color: 'var(--muted)' }}> · {t(findingAnswerKey(f))}</span>
                                        </span>
                                    </div>
                                ))}
                            </section>
                        )}

                        {report.notes.trim() !== '' && (
                            <section style={{ display: 'grid', gap: 6 }}>
                                <h3 style={H3}>{t('netTest.report.notes')}</h3>
                                <div
                                    dir="auto"
                                    style={{ ...SUB, color: 'var(--fg)', whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}
                                >
                                    {report.notes.trim()}
                                </div>
                            </section>
                        )}

                        {/* The raw rows, whole, under the one Details (the
                            stop reason as its code: its sentence was
                            written for the person who ran the test). */}
                        <WhatIsThis label={t('ui.details')} dataButton="report-details">
                            <div style={{ display: 'grid', gap: 14 }}>
                                {/* Where it applies: anyone with the file
                                    can make a report (OE2-22). */}
                                <p style={SUB} data-testid="report-untrusted">
                                    {t('pub.testRelay.what.untrusted')}
                                </p>
                                {why && (
                                    <div style={SUB} data-testid="report-abort">
                                        <bdi dir="ltr" style={{ fontFamily: 'var(--font-mono)', fontSize: 12 }}>
                                            {report.abortReason}
                                        </bdi>
                                    </div>
                                )}
                                {STAGES.map((st) => {
                                    const ps = report.probes.filter((p) => stageOf(p) === st);
                                    if (ps.length === 0) return null;
                                    return (
                                        <section key={st} style={{ display: 'grid', gap: 6 }} data-testid={`report-stage-${st}`}>
                                            <h3 style={H3}>{t(`netTest.stage.${st}`)}</h3>
                                            {ps.map((p, i) => {
                                                const tone = resultTone(p.result, p.name);
                                                return (
                                                    <div
                                                        key={`${p.id}-${p.variant}-${i}`}
                                                        style={{
                                                            display: 'flex',
                                                            gap: 8,
                                                            alignItems: 'flex-start',
                                                            paddingBlock: 4,
                                                            borderBlockEnd: '1px solid var(--line-soft)',
                                                        }}
                                                    >
                                                        <span style={{ paddingBlockStart: 2, flexShrink: 0 }}>
                                                            <StateIcon state={tone === 'good' ? 'ok' : tone === 'bad' ? 'bad' : 'none'} size={16} />
                                                        </span>
                                                        <span style={{ display: 'grid', gap: 1, minWidth: 0 }}>
                                                            <span style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.45 }}>
                                                                {t(probeKey(p.name))}
                                                                {shownVariant(p.variant) && (
                                                                    <>
                                                                        {' '}
                                                                        <bdi
                                                                            dir="ltr"
                                                                            style={{ fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--muted)' }}
                                                                        >
                                                                            {shownVariant(p.variant)}
                                                                        </bdi>
                                                                    </>
                                                                )}
                                                            </span>
                                                            <span style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.45 }}>
                                                                {t(resultKey(p.result))}
                                                            </span>
                                                            {/* Every field, as codes: which target, the
                                                                variant, phase and each signal (the v2
                                                                losses, fixed). */}
                                                            <bdi dir="ltr" style={MONO_MUTED} data-testid="report-probe-codes">
                                                                {[
                                                                    p.id,
                                                                    p.role ? `@${p.role}` : '',
                                                                    p.variant,
                                                                    p.phase,
                                                                    ...p.signals.map(([k, v]) => `${k}=${v}`),
                                                                ]
                                                                    .filter((x) => x !== '')
                                                                    .join(' ')}
                                                            </bdi>
                                                        </span>
                                                    </div>
                                                );
                                            })}
                                        </section>
                                    );
                                })}
                                {report.failures.length > 0 && (
                                    <section style={{ display: 'grid', gap: 4 }} data-testid="report-failures">
                                        <bdi dir="ltr" style={MONO_MUTED}>
                                            {report.failures.map((f) => `${f.category}=${f.count}`).join(' ')}
                                        </bdi>
                                    </section>
                                )}
                                {report.relayRef && (
                                    <bdi dir="ltr" style={MONO_MUTED}>
                                        relay_ref {report.relayRef}
                                    </bdi>
                                )}
                                {report.context.length > 0 && (
                                    <section data-testid="report-context">
                                        <Blocks blocks={[{ head: '', rows: report.context }]} />
                                    </section>
                                )}
                                {report.test.length > 0 && (
                                    <section data-testid="report-test">
                                        <Blocks blocks={report.test} />
                                    </section>
                                )}
                            </div>
                        </WhatIsThis>

                        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            <Button leading="copy" dataButton="report-copy" onClick={() => void copy()}>
                                {t('netTest.report.copy')}
                            </Button>
                            <Button
                                variant="ghost"
                                dataButton="report-another"
                                onClick={() => {
                                    setReport(null);
                                    setFailure(null);
                                }}
                            >
                                {t('pub.report.another')}
                            </Button>
                        </div>
                    </>
                )}
            </div>
            {toast.node}
        </Sheet>
    );
}

/** Rows of codes, as they are (left to right in both languages). */
function Blocks({ blocks }: { blocks: Block[] }) {
    return (
        <div style={{ display: 'grid', gap: 8 }} dir="ltr">
            {blocks.map((b, i) => (
                <div
                    key={i}
                    data-block=""
                    data-after-net-test={b.afterNetTest ? '1' : undefined}
                    style={{ display: 'grid', gap: 1, borderBlockEnd: '1px solid var(--line-soft)', paddingBlockEnd: 6 }}
                >
                    {b.head && (
                        <div style={{ ...MONO, fontWeight: 600 }}>
                            {b.head}
                            {b.afterNetTest && <span style={{ color: 'var(--gold-warm)' }}> · after_net_test</span>}
                        </div>
                    )}
                    {b.rows.map((r, j) => (
                        <div key={j} style={{ ...MONO, color: 'var(--muted)' }}>
                            {r.k}: <span style={{ color: 'var(--fg)' }}>{r.v}</span>
                        </div>
                    ))}
                </div>
            ))}
        </div>
    );
}

/** A test phone's report, whole (specs/field-test-v1.md §10.3): who and
 *  when, the badge that says the sender is not verified, then every
 *  section folded, Copy as text and Save as JSON. The JSON is the one
 *  the opener checked; the screen and the text keep the dot-free rule. */
export function FieldTestReport({
    t,
    view,
    raw,
    tester,
    api = reportApi,
    actions,
}: {
    t: (k: string) => string;
    view: FieldTestView;
    raw: string;
    /** The person's name from the tester list; '' when not known. */
    tester: string;
    api?: ReportApi;
    /** More buttons beside Copy and Save (the inbox's Delete). */
    actions?: React.ReactNode;
}) {
    const toast = useToast();
    const copy = async () => {
        try {
            await api.copy(fieldTestText(t, view, tester));
            toast.show('good', t('ui.copied'));
        } catch {
            toast.show('bad', t('netTest.report.copyFailed'));
        }
    };
    const save = async () => {
        try {
            if (api.saveJson) {
                await api.saveJson(`daal-report-${view.reportId}.json`, raw);
            } else {
                await api.copy(raw);
                toast.show('good', t('ui.copied'));
            }
        } catch {
            toast.show('bad', t('pub.fail.generic'));
        }
    };
    const who = tester || view.slotRef;
    return (
        <div style={{ display: 'grid', gap: 12 }} data-testid="ft-report" data-kind={view.kind}>
            <div style={{ display: 'grid', gap: 4 }} data-testid="ft-head">
                <div style={{ display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' }}>
                    {who && (
                        <span style={{ fontSize: 14, fontWeight: 600, color: 'var(--fg)' }} dir="auto" data-testid="ft-tester">
                            {who}
                        </span>
                    )}
                    <Badge tone="warn" size="sm">
                        {t('pub.ft.inbox.unverified')}
                    </Badge>
                </div>
                <bdi dir="ltr" style={MONO_MUTED} data-testid="ft-when">
                    {[view.trigger, view.madeAt, view.until ? `until ${view.until}` : '', view.short ? 'short' : '']
                        .filter((x) => x)
                        .join(' · ')}
                </bdi>
                {view.app && (
                    <bdi dir="ltr" style={MONO_MUTED}>
                        {view.app}
                    </bdi>
                )}
                {view.device && (
                    <bdi dir="ltr" style={MONO_MUTED}>
                        {view.device}
                    </bdi>
                )}
            </div>
            {view.sections.map((sec) =>
                sec.blocks.length === 0 ? null : (
                    <div key={sec.id} data-section={sec.id}>
                        <Disclosure
                            summary={`${t(sec.titleKey)} (${sec.blocks.length})`}
                            dataButton={`ft-section-${sec.id}`}
                            defaultOpen={view.kind === 'report'}
                        >
                            <Blocks blocks={sec.blocks} />
                        </Disclosure>
                    </div>
                ),
            )}
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <Button leading="copy" dataButton="ft-copy" onClick={() => void copy()}>
                    {t('netTest.report.copy')}
                </Button>
                <Button
                    variant="secondary"
                    leading={api.saveJson ? 'file' : 'copy'}
                    dataButton="ft-save-json"
                    data-mode={api.saveJson ? 'save' : 'copy'}
                    onClick={() => void save()}
                >
                    {t(api.saveJson ? 'pub.ft.view.save_json' : 'pub.ft.view.copy_json')}
                </Button>
                {actions}
            </div>
            {toast.node}
        </div>
    );
}
