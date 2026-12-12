// RotationAdvice — Wave 6. The rotation recommender, given a caller.
//
// WHY IT HAD NONE
//
// `publisher/deploy/rotation/recommender.go`, the Tauri command
// `wizard_rotate_recommend` and the TS wrapper `Wizard.rotateRecommend`
// have all existed since FRP-7 and **no component ever called any of
// them**. Worse, two of the three inputs the recommender reads had no
// producer anywhere in the tree, so had a component called it, every
// real run would have fallen through the rule list and answered
// "L1, confidence low" whatever was actually wrong.
//
// The two halves were fixed together, and neither is any use alone:
//
//   * core/abi now projects the durable per-route failure columns onto
//     `Explanation.failures` (they were `[]` in every blob this app has
//     ever emitted), so a recorded `tcp_reset` reaches the recommender
//     as a `tcp_reset`.
//   * the recommender now says "I don't know" out loud instead of
//     answering L1 in a sentence that reads like advice.
//
// WHAT THIS SCREEN MUST NOT DO
//
// It must not rotate anything. Three of the six rungs DESTROY the
// server and rebuild it — new address, new keys, and every file ever
// handed out dead — and provisioning has no rollback, so a failed
// rebuild can leave a second billing server behind. Advice next to a
// button that acts on it is how that happens by accident. Every rung on
// this page is pressed deliberately, below; this panel only tells the
// operator which one to read first.
//
// WHERE THE EVIDENCE COMES FROM, STATED PLAINLY
//
// From THIS computer's own engine — the failures it recorded while
// connecting, in the hour-bucketed, closed-vocabulary form
// `routestore.RecordFailure` writes. That is real measurement, and it
// is also NOT scoped to this relay: the engine records outcomes for
// every route this device holds, and nothing in the store maps a route
// back to the operator record on this page. So the panel says whose
// observations these are rather than implying the relay was surveyed.
// A recipient in the field who is actually being blocked is not
// visible here at all; their diagnostics have to reach the operator by
// hand, which is what the recommender's `context` path is for.
//
// And the absences are rendered, not swallowed. Four of the nine
// network signals have no prober, and the cooldown-tag vocabulary the
// destroy-and-rebuild rungs key off has no producer at all. Showing
// only what was observed would turn "never measured" into "checked and
// fine", which is the exact failure this whole lane exists to remove.
//
// WHY THE SUBSTANCE IS KEYED AND NOT PRINTED
//
// Everything decisive on this screen is computed in Go, and Go builds
// it in English. This is a D-2 surface that ships in Farsi, so printing
// it gave a Farsi operator a translated frame around untranslated
// content — the frame being the part that says "here is some advice"
// and the content being the advice. The reason, the recommendation's
// evidence terms and the named absences each arrive with a stable code
// beside the prose, and each is rendered through a helper that keys the
// code and falls back to the prose. A rule or an absence added in Go
// and not yet in a catalog therefore degrades to an English sentence,
// never to a blank or a bare key.
//
// TWO THINGS ARE DELIBERATELY NOT TRANSLATED, and both would be wrong
// to translate:
//
//   * `est_wallclock` — no longer drawn (CALM-TEXT, 2026-12-09): it was
//     raw Go English, and the rebuild confirm gives the time.
//   * `evidence.unrecognised` — the inputs that were present and that
//     NO rung consumes. An unrecognised input is by definition one Daal
//     has no sentence for; giving it a Farsi phrase would claim an
//     understanding the recommender has just finished disclaiming. The
//     sentence around the list is translated, the identifiers inside it
//     are not, and that is the honest split.

import { useCallback, useEffect, useState } from 'react';
import { Wizard } from './wizardCommands';
import { explainFailure } from './failureText';
import type { Failure } from './failureText';
import { WhatIsThis } from './Disclosure';
import type { RelayHealth, RotationRecommendation } from './wizardCommands';
import { diagnosticsExplain } from '../lib/bridge';
import { renderLine } from './relayHealth';
import { ListRow, Button, Card, Badge } from '../design/primitives';
// The text layer lives next door so it can be tested without a
// renderer. Every lookup in it keys a Go-emitted code and falls back to
// the Go prose; see adviceText.ts for why that shape is load-bearing.
import {
    adviceFromHealth,
    adviceView,
    confidenceKey,
    levelKey,
    reasonText,
    termText,
} from './adviceText';

interface Props {
    t: (k: string) => string;
    operatorId: number;
    /** Bumped by the parent after anything that could change the
     *  relay's situation, so the advice does not go stale on screen. */
    reloadToken?: number;
    /** The page's last health check (HELP-CHOOSE-BLIND): a dead address
     *  or failing ways decide the advice before the recorded failures. */
    health?: RelayHealth | null;
    /** The addresses the relay is on now (the record's): a check that
     *  names another address is from before a change, and is not used. */
    inUse?: readonly string[];
}

const BODY: React.CSSProperties = {
    fontSize: 13,
    color: 'var(--fg)',
    lineHeight: 1.55,
};
const MUTED: React.CSSProperties = { ...BODY, color: 'var(--muted)', fontSize: 12 };

/** The two reasons that are a step to take first: the card's only
 *  visible line (CALM-TEXT 2, design2-danger-rebuild B). */
const STEP_REASONS = new Set(['address_timeout_attributed', 'address_timeout_unattributed']);

export function RotationAdvice({ t, operatorId, reloadToken, health = null, inUse }: Props) {
    const [rec, setRec] = useState<RotationRecommendation | null>(null);
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState<Failure | null>(null);
    const [shown, setShown] = useState(false);

    const load = useCallback(async () => {
        setBusy(true);
        setErr(null);
        try {
            // The recipient-diagnostics path, fed by this device's own
            // engine. `diagnosticsExplain` returns the parsed blob; the
            // recommender wants the JSON text, and it tolerates an
            // empty body (which is what an engine that has not started
            // yet produces) by returning its no-evidence answer — which
            // is the right answer for "we could not look".
            let explanation = '';
            try {
                explanation = JSON.stringify(await diagnosticsExplain());
            } catch {
                // Engine not up. Deliberately NOT an error: the
                // recommendation that comes back says it saw nothing,
                // which is true and is more useful than a red box.
                explanation = '';
            }
            const out = await Wizard.rotateRecommend(operatorId, {
                mode: 'explanation',
                explanation_json: explanation,
            });
            setRec(out);
        } catch (e) {
            setErr(explainFailure(t, e));
        } finally {
            // Shown after a failed ask too: the health check's advice
            // does not need the recorder (HELP-CHOOSE-BLIND).
            setShown(true);
            setBusy(false);
        }
    }, [operatorId]);

    // Refresh what is already on screen when the relay changes under
    // it; never open by itself.
    useEffect(() => {
        if (shown) void load();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [reloadToken]);

    // The health check first (HELP-CHOOSE-BLIND); the recorded failures
    // when it says nothing that picks a change.
    const healthSays = shown ? adviceFromHealth(health, { inUse }) : null;
    const view = adviceView(healthSays, rec);
    const byHealth = shown && !view.fromRecommender;
    const grounded = rec?.grounded === true;
    const ev = rec?.evidence;
    const stepReason = !!rec && STEP_REASONS.has(rec.reason_code ?? '');
    const showOverride = grounded && (rec?.override ?? []).length > 0;
    // The reason is the card's visible line when it is a step, or when
    // there is no grounded answer and it is all the press brings back.
    const reasonInView = !!rec && (stepReason || !grounded);
    // One list: the conditions and signals as phrases, then the terms
    // Daal has no sentence for, as they came.
    const sawList = ev
        ? [
              ...[...ev.classifications, ...ev.signals].map((x) => termText(t, x)),
              ...ev.unrecognised,
          ].join(', ')
        : '';

    return (
        <>
            <ListRow
                title={t('pub.danger.advice.title')}
                stack={false}
                wrapSubtitle
                trailing={
                    <Button
                        variant="secondary"
                        dataButton="rotation-advice"
                        onClick={(e) => {
                            e.stopPropagation();
                            void load();
                        }}
                        disabled={busy}
                    >
                        {busy
                            ? t('pub.danger.advice.working')
                            : t('pub.danger.advice.action')}
                    </Button>
                }
            />

            {/* A failed ask: one line; the row's own button is the
                retry; the raw text goes under Details (CALM-TEXT). */}
            {err && (
                <div style={{ padding: '0 14px 12px', display: 'grid', gap: 4 }}>
                    <div
                        data-testid="rotation-advice-error"
                        style={{ color: 'var(--red)', fontSize: 12, whiteSpace: 'pre-line', lineHeight: 1.5 }}
                    >
                        {err.message}
                    </div>
                    {(err.more || err.detail) && (
                        <WhatIsThis label={t('ui.details')} dataButton="rotation-advice-error-details">
                            {err.more && <div style={{ whiteSpace: 'pre-line' }}>{err.more}</div>}
                            {err.detail && (
                                <div
                                    dir="ltr"
                                    data-raw="true"
                                    style={{ fontSize: 12, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}
                                >
                                    {err.detail}
                                </div>
                            )}
                        </WhatIsThis>
                    )}
                </div>
            )}

            {byHealth && (
                <div style={{ padding: '0 14px 14px', display: 'grid', gap: 10 }}>
                    <Card raised>
                        <div data-testid="rotation-advice-card" data-from="health" style={{ display: 'grid', gap: 10 }}>
                            {view.level && (
                                <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
                                    <div style={{ ...BODY, fontWeight: 600 }} data-testid="rotation-advice-level" data-level={view.level}>
                                        {t('pub.danger.advice.suggests').replace('{rung}', t(levelKey(view.level)))}
                                    </div>
                                    <span data-testid="rotation-advice-confidence">
                                        <Badge tone="neutral" size="sm" icon={false}>
                                            {t(confidenceKey(view.confidence))}
                                        </Badge>
                                    </span>
                                </div>
                            )}
                            {view.line && (
                                <div style={BODY} data-testid="rotation-advice-reason">
                                    {/* The address isolated, as on the health card. */}
                                    {renderLine(t, { key: view.line.key, ip: view.line.ip, tone: 'bad' })}
                                </div>
                            )}
                            {view.step && (
                                <div style={BODY} data-testid="rotation-advice-step">
                                    {t(view.step)}
                                </div>
                            )}
                            {/* What the recorded failures said, under the fold. */}
                            {(rec || sawList !== '') && (
                                <WhatIsThis label={t('ui.details')} dataButton="rotation-advice-details">
                                    {rec && <div style={MUTED}>{reasonText(t, rec)}</div>}
                                    {sawList !== '' && (
                                        <div style={MUTED}>
                                            {t('pub.danger.advice.saw').replace('{list}', sawList)}
                                        </div>
                                    )}
                                </WhatIsThis>
                            )}
                        </div>
                    </Card>
                </div>
            )}

            {rec && !byHealth && (
                <div style={{ padding: '0 14px 14px', display: 'grid', gap: 10 }}>
                    <Card raised>
                        <div data-testid="rotation-advice-card" style={{ display: 'grid', gap: 10 }}>
                            {/* THE HEADLINE. When the recommender is not
                                grounded there is no rung here at all —
                                printing "L1" with a caveat underneath is
                                how a caveat gets skipped. How sure it is
                                sits beside it as a badge (CALM-TEXT 2). */}
                            {grounded ? (
                                <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
                                    <div style={{ ...BODY, fontWeight: 600 }}>
                                        {t('pub.danger.advice.suggests').replace(
                                            '{rung}',
                                            t(levelKey(rec.level)),
                                        )}
                                    </div>
                                    <span data-testid="rotation-advice-confidence">
                                        <Badge tone="neutral" size="sm" icon={false}>
                                            {t(confidenceKey(rec.confidence))}
                                        </Badge>
                                    </span>
                                </div>
                            ) : null}
                            {/* No grounded answer: no headline. The hedge
                                ("This phone can't see blocking inside
                                Iran.") is said once, under the health badge
                                on the same page (lead ruling B). */}

                            {/* The card's one visible line (CALM-TEXT 2):
                                the two reasons that are a step to take
                                first; and, with no grounded answer, the
                                reason itself, since it is then the only
                                answer to the press (a result has one line,
                                CT-R7, OWN-2). A grounded answer's other
                                reasons are a "because" and go under
                                Details. */}
                            {reasonInView && (
                                <div
                                    style={BODY}
                                    data-testid={stepReason ? 'rotation-advice-step' : 'rotation-advice-reason'}
                                >
                                    {reasonText(t, rec)}
                                </div>
                            )}

                            {/* Everything else under the one fold: the
                                reason, the other rungs that fit, and one
                                list of what was seen. The override list
                                stays read-only on purpose: turning it
                                into buttons would put a one-tap rebuild
                                next to a sentence that was never a
                                decision. */}
                            {(!reasonInView || showOverride || sawList !== '') && (
                                <WhatIsThis label={t('ui.details')} dataButton="rotation-advice-details">
                                    {!reasonInView && <div style={MUTED}>{reasonText(t, rec)}</div>}
                                    {showOverride && (
                                        <div style={MUTED}>
                                            {t('pub.danger.advice.override').replace(
                                                '{rungs}',
                                                (rec.override ?? [])
                                                    .map((l) => t(levelKey(l)))
                                                    .join(', '),
                                            )}
                                        </div>
                                    )}
                                    {sawList !== '' && (
                                        <div style={MUTED}>
                                            {t('pub.danger.advice.saw').replace('{list}', sawList)}
                                        </div>
                                    )}
                                </WhatIsThis>
                            )}
                        </div>
                    </Card>
                </div>
            )}
        </>
    );
}
