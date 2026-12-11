// ImportResult.tsx — what the add sheet and the scanner show once a file
// has been read (spec C3.5, C3.6, C3.3a key-changed).
//
//   done     "File added", "From {name}", one gold "Connect", "Not now".
//            When the file gave this phone fewer ways than it lists, a
//            developer gets one "Details" fold with a line per way; a
//            person gets the fold only for ways they can act on (update
//            Daal, ask for a new file), with only those lines.
//   refused  "File not added" + the reason, and only Close. The raw text
//            of an error nothing matched sits under "Details".
//            When another card on this phone holds the file's relay
//            (pack_held_by_other_card: the engine says so only for a
//            file whose signer this phone trusts), one more button:
//            "Replace {name}", which asks "Remove {name} from this
//            phone?" first; only then does the engine put the file in
//            that card's place, removing the card once the file is in.
//   changed  the publisher's key changed or was withdrawn: "Don't use
//            this file", the warning to check with them, and only Close.
//            Blocking: nothing to accept here.
//
// `importOutcome` is the one reading of an engine verdict that the
// paste, file and scan lanes share: a verdict that needs the trust
// question, one that was refused (and how), or one that was imported.

import { useState } from 'react';
import type { PreviewedBundle } from '../contract/D2Contract';
import { Button, Disclosure, StateIcon } from '../design/primitives';
import { RawDetails } from './RawDetails';
import { familyName } from '../lib/familyName';
import { useDeveloperMode } from '../lib/devMode';
import {
    KIND_REJECTED,
    KIND_TRUST_PROMPT_NEEDED,
    friendlyReason,
    trustFailureParts,
    trustFromVerdict,
    unavailableLines,
    type ImportVerdict,
    type TrustResolution,
} from '../lib/importVerdict';

type T = (k: string) => string;

/** The two refusals that mean "the person who sent it is not who this
 *  phone trusts any more": blocking, with the check-in-person warning. */
const CHANGED_REASONS = new Set(['publisher_key_changed', 'publisher_revoked']);

/** Left-out ways a person can get back: by updating Daal, or by asking
 *  for a new file. Only these are drawn for a person (closed "Details"). */
const ACTIONABLE_REASONS = new Set(['needs_newer_app', 'needs_new_file']);

export type ImportOutcome =
    | { kind: 'trust'; preview: PreviewedBundle }
    | { kind: 'done'; verdict: ImportVerdict | null }
    /** `raw`: the message as it came, when `text` is the general
     *  sentence; shown under "Details". */
    | { kind: 'refused'; text: string; changed: boolean; raw?: string };

/** What a verdict from importSbp / importSbpBytes / the scanner means.
 *  A non-JSON answer (an older engine) parses to null upstream and is an
 *  import, as it always was. */
export function importOutcome(t: T, v: ImportVerdict | null, base: PreviewedBundle | null): ImportOutcome {
    if (v && v.Kind === KIND_TRUST_PROMPT_NEEDED) return { kind: 'trust', preview: trustFromVerdict(base, v) };
    if (v && v.Kind === KIND_REJECTED) {
        const reason = v.Reason || '';
        return { kind: 'refused', text: friendlyReason(t, reason), changed: CHANGED_REASONS.has(reason) };
    }
    if (nothingUsable(v)) {
        // UX-28-REST: the engine refuses a file that leaves no usable way
        // (pack_has_no_credentials); an answer that still says "added"
        // with nothing stored is said as what it is: not added. The one
        // thing to do, when the left-out ways name it (update Daal),
        // else "Ask for a new file."
        const rows = v!.Unavailable!;
        const newer = rows.findIndex((r) => r?.Reason === 'needs_newer_app');
        const text =
            newer >= 0
                ? unavailableLines(t, { ...v!, Unavailable: [rows[newer]] }, (f) => familyName(t, f))[0]
                : friendlyReason(t, 'pack_has_no_credentials');
        return { kind: 'refused', text, changed: false };
    }
    return { kind: 'done', verdict: v };
}

/** An "imported" answer that stored no route and updated none, while it
 *  lists ways it left out: nothing on this phone can connect with it. */
function nothingUsable(v: ImportVerdict | null): boolean {
    if (!v || v.Kind !== 0) return false;
    if (v.RouteCount !== 0 || (v.Merged ?? 0) > 0) return false;
    return Array.isArray(v.Unavailable) && v.Unavailable.length > 0;
}

/** What the answer to the trust question means. `null` = the person
 *  said No: nothing was added and there is nothing to report. */
export function trustOutcome(t: T, r: TrustResolution): ImportOutcome | null {
    if (r.decision === 2) return null;
    const failure = trustFailureParts(t, r);
    if (failure) {
        const reason = r.verdict?.Kind === KIND_REJECTED ? r.verdict.Reason || '' : '';
        const o: ImportOutcome = { kind: 'refused', text: failure.text, changed: CHANGED_REASONS.has(reason) };
        return failure.raw ? { ...o, raw: failure.raw } : o;
    }
    return { kind: 'done', verdict: r.verdict };
}

interface Props {
    t: T;
    outcome: Exclude<ImportOutcome, { kind: 'trust' }>;
    /** The publisher's name, when known: "From {name}". */
    name?: string;
    /** The heading when something else than a file was added (a link). */
    title?: string;
    /** Present when "Connect" can start a connection from here. */
    onConnect?: () => void;
    /** A refusal another card causes: that card's name, and what runs
     *  once the person confirms its removal. */
    replace?: { name: string; onConfirm: () => void };
    onClose: () => void;
}

function Heading({ state, title }: { state: 'ok' | 'bad'; title: string }) {
    return (
        <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 12, textAlign: 'center' }}>
            <StateIcon state={state} size={56} />
            <h2
                style={{
                    fontFamily: 'var(--font-display)',
                    fontSize: 'var(--fs-xl)',
                    fontWeight: 600,
                    margin: 0,
                    color: 'var(--fg)',
                }}
            >
                {title}
            </h2>
        </div>
    );
}

export default function ImportResult({ t, outcome, name, title, onConnect, replace, onClose }: Props) {
    const dev = useDeveloperMode();
    const [confirmReplace, setConfirmReplace] = useState(false);
    // Never beside the warning that the key does not match.
    const offer = outcome.kind === 'refused' && !outcome.changed ? replace : undefined;
    if (offer && confirmReplace) {
        // The same question Remove file asks on that card.
        return (
            <div role="alert" data-testid="import-replace-confirm" style={{ display: 'grid', gap: 14, padding: '8px 0 4px' }}>
                <p style={{ margin: 0, fontSize: 15, color: 'var(--fg)' }}>
                    <bdi>{t('network.remove_publisher_confirm').replace('{name}', offer.name)}</bdi>
                </p>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <Button variant="danger" onClick={offer.onConfirm} dataButton="import-replace-confirm">
                        {t('network.remove')}
                    </Button>
                    <Button variant="secondary" onClick={() => setConfirmReplace(false)} dataButton="import-replace-cancel">
                        {t('common.cancel')}
                    </Button>
                </div>
            </div>
        );
    }
    if (outcome.kind === 'refused') {
        return (
            <div role="alert" data-testid="import-refused" style={{ display: 'grid', gap: 16, padding: '8px 0 4px' }}>
                <Heading state="bad" title={t(outcome.changed ? 'trust.changed.title' : 'add.refused.title')} />
                <p style={{ margin: 0, fontSize: 14, color: 'var(--muted)', textAlign: 'center', lineHeight: 1.5 }}>
                    {outcome.text}
                </p>
                {outcome.raw && (
                    <div style={{ display: 'flex', justifyContent: 'center' }}>
                        <RawDetails t={t} raw={outcome.raw} dataButton="import-raw" />
                    </div>
                )}
                {offer && (
                    <Button block onClick={() => setConfirmReplace(true)} dataButton="import-replace">
                        <bdi>{t('add.held.replace').replace('{name}', offer.name)}</bdi>
                    </Button>
                )}
                <Button variant="secondary" block onClick={onClose} dataButton="import-close">
                    {t('ui.close')}
                </Button>
            </div>
        );
    }
    // The way's readable name ("NaiveProxy"), never the engine's token.
    const lines = unavailableLines(t, outcome.verdict, (f) => familyName(t, f));
    // A person sees only the left-out ways they can do something about
    // (update Daal, ask for a new file), and those under a closed
    // "Details"; a developer sees every one.
    const rows = Array.isArray(outcome.verdict?.Unavailable) ? outcome.verdict!.Unavailable! : [];
    const shown = dev ? lines : lines.filter((_, i) => ACTIONABLE_REASONS.has(String(rows[i]?.Reason ?? '')));
    return (
        <div data-testid="import-done" style={{ display: 'grid', gap: 14, padding: '8px 0 4px' }}>
            <Heading state="ok" title={title ?? t('add.done')} />
            {name && (
                <p style={{ margin: 0, fontSize: 14, color: 'var(--muted)', textAlign: 'center' }}>
                    <bdi>{t('add.done.from').replace('{name}', name)}</bdi>
                </p>
            )}
            {/* Ways the file held that this phone did not get, under a
                closed "Details": all of them for a developer; for a person
                only those they can act on, else nothing is drawn. */}
            {shown.length > 0 && (
                <div data-testid="unavailable-routes" style={{ display: 'flex', justifyContent: 'center' }}>
                    <Disclosure summary={t('ui.details')} dataButton="import-partial">
                        <ul data-dev={dev ? '' : undefined} style={{ margin: 0, paddingInlineStart: 18, fontSize: 13, color: 'var(--muted)', textAlign: 'start' }}>
                            {shown.map((line, i) => (
                                <li key={i}>{line}</li>
                            ))}
                        </ul>
                    </Disclosure>
                </div>
            )}
            <div style={{ display: 'grid', gap: 4 }}>
                {onConnect && (
                    <Button block onClick={onConnect} dataButton="import-connect">
                        {t('add.done.connect')}
                    </Button>
                )}
                {onConnect ? (
                    <Button variant="link" block onClick={onClose} dataButton="import-later">
                        {t('add.done.later')}
                    </Button>
                ) : (
                    <Button variant="secondary" block onClick={onClose} dataButton="import-close">
                        {t('ui.close')}
                    </Button>
                )}
            </div>
        </div>
    );
}
