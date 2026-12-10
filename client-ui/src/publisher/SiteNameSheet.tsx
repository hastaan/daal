// SiteNameSheet — relay page ⋯ → "Site name…" (NAME-HELLO,
// specs/relay-v1.7.0.md section 5).
//
// A relay built with a site name can let some of its ways send that name
// when they connect, or send nothing, as relays did before. The switch is
// the publisher's way back if the name turns out to hurt: it signs the
// relay's pack again, and people get the change with their next update.
// Both forms connect, so no file stops working either way.
//
// One line, one button, Details (docs/style/screen-text.md). While the
// name is on, the line says when to turn it off: one tap re-signs for
// everyone, so the sheet must not invite a curious tap (review W3-3C-R8).
// After a change the sheet says only what happened: people get it with
// their next update only when that update went out (W3-3C-R1).
// The site name itself is never shown.

import { useEffect, useState } from 'react';
import { Button, Disclosure, Sheet } from '../design/primitives';
import { Wizard } from './wizardCommands';
import type { HelloNameSet } from './wizardCommands';
import { explainFailure, failureKey } from './failureText';
import type { Failure } from './failureText';

export interface SiteNameApi {
    set(operatorId: number, on: boolean): Promise<HelloNameSet>;
}

export const siteNameApi: SiteNameApi = {
    set: (id, on) => Wizard.setHelloName(id, on),
};

interface Props {
    t: (k: string) => string;
    operatorId: number;
    /** The switch as the relay list last read it. */
    on: boolean;
    onClose: () => void;
    /** After a change: the relay list is read again. */
    onChanged?: () => void;
    api?: SiteNameApi;
}

const BODY: React.CSSProperties = { fontSize: 14, lineHeight: 1.55, color: 'var(--fg)', margin: 0 };
const SUB: React.CSSProperties = { fontSize: 13, lineHeight: 1.55, color: 'var(--muted)', margin: 0 };

/** The sheet's failure line: the plain sentence for a cause the app knows
 *  (custody locked, the address changed…), else "Not changed. Try again
 *  later." The raw text goes to Details. */
export function siteNameFailure(t: (k: string) => string, e: unknown): Failure {
    const f = explainFailure(t, e);
    return failureKey(e) === 'pub.fail.generic' ? { ...f, message: t('pub.sitename.failed') } : f;
}

const WHY = 'pub.danger.rotate_tls.done.why';

/** The lines after a change that went through: what happened, and, when
 *  no update reached people's apps, why (the disguise result's words). */
export function siteNameDone(r: HelloNameSet): { key: string; why: string | null } {
    if (r.refresh_note_published) return { key: 'pub.sitename.done', why: null };
    // No pack yet: nobody holds a file, there is nothing to send.
    if (!r.resigned) return { key: 'pub.sitename.changed', why: null };
    const tried = r.prior_pack_had_refresh_addresses === true || (r.refresh_note_problem_code ?? '') !== '';
    return { key: 'pub.sitename.changed', why: tried ? `${WHY}.note_not_published` : `${WHY}.no_refresh_address` };
}

export function SiteNameSheet({ t, operatorId, on: initial, onClose, onChanged, api = siteNameApi }: Props) {
    const [on, setOn] = useState(initial);
    const [busy, setBusy] = useState(false);
    const [done, setDone] = useState<{ key: string; why: string | null } | null>(null);
    const [failure, setFailure] = useState<Failure | null>(null);
    // The value asked for when the change failed. The wizard keeps a
    // change whose signature was recorded before a later step failed;
    // the relay list read after the failure then shows it (W3-3C-R5).
    const [failedWant, setFailedWant] = useState<boolean | null>(null);

    // Follow the relay list: after a failure it is read again, and the
    // sheet must show the switch as the wizard holds it.
    useEffect(() => {
        setOn(initial);
    }, [initial]);

    const change = async () => {
        const want = !on;
        setBusy(true);
        setFailure(null);
        setFailedWant(null);
        setDone(null);
        try {
            const r = await api.set(operatorId, want);
            setOn(r.on);
            setDone(siteNameDone(r));
            onChanged?.();
        } catch (e) {
            setFailure(siteNameFailure(t, e));
            setFailedWant(want);
            onChanged?.();
        } finally {
            setBusy(false);
        }
    };
    // The change failed, yet the list read after it shows it made.
    const tookAnyway = failure !== null && failedWant !== null && on === failedWant;

    return (
        <Sheet title={t('pub.sitename.title')} width={480} onClose={() => !busy && onClose()}>
            <div style={{ display: 'grid', gap: 14 }} data-testid="site-name-sheet" data-on={on ? '1' : '0'}>
                <p style={BODY} data-testid="site-name-line">
                    {t(on ? 'pub.sitename.detail' : 'pub.sitename.off')}
                </p>

                {busy && (
                    <p style={SUB} data-testid="site-name-working">
                        {t('pub.sitename.working')}
                    </p>
                )}
                {done && !busy && (
                    <p style={SUB} data-testid="site-name-done">
                        {t(done.key)}
                    </p>
                )}
                {done?.why && !busy && (
                    <p style={SUB} data-testid="site-name-why">
                        {t(done.why)}
                    </p>
                )}
                {tookAnyway && !busy && (
                    <p style={SUB} data-testid="site-name-done">
                        {t('pub.sitename.changed')}
                    </p>
                )}
                {failure && !tookAnyway && !busy && (
                    <p role="alert" style={{ ...SUB, color: 'var(--red)' }} data-testid="site-name-failed">
                        {failure.message}
                    </p>
                )}

                {(on || failure?.detail) && (
                    <Disclosure summary={t('ui.details')} dataButton="site-name-details">
                        <div style={{ display: 'grid', gap: 8 }}>
                            {failure?.detail && (
                                <div
                                    dir="ltr"
                                    style={{ fontFamily: 'var(--font-mono)', fontSize: 12, color: 'var(--muted)', overflowWrap: 'anywhere' }}
                                >
                                    {failure.detail}
                                </div>
                            )}
                            {on && <p style={SUB}>{t('pub.sitename.on')}</p>}
                        </div>
                    </Disclosure>
                )}

                {/* Two buttons, not one with a computed id: the harness
                    finds each by its literal data-button. */}
                <div style={{ display: 'grid', justifyItems: 'start' }}>
                    {on ? (
                        <Button variant="secondary" dataButton="site-name-off" disabled={busy} onClick={() => void change()}>
                            {t('pub.sitename.turn_off')}
                        </Button>
                    ) : (
                        <Button variant="primary" dataButton="site-name-on" disabled={busy} onClick={() => void change()}>
                            {t('pub.sitename.turn_on')}
                        </Button>
                    )}
                </div>
            </div>
        </Sheet>
    );
}
