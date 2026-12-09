// TrustPrompt.tsx — "Is this file from {name}?" (spec C3.3a).
//
// A file from a publisher this phone has never met is not added until
// the person answers. The check words come from the engine's verdict and
// from nowhere else: four English words and four Persian words for the
// same key (one set is not a translation of the other), laid out by
// CheckWords, the page's language first and large.
//
// No words, no question (H1): a verdict without two whole sets cannot be
// checked, so the screen says so and offers only "No", which tells the
// engine to drop the file. It never fills the grid from the preview.
//
// Two answers: "Yes, I know them" (trust) and "No". "Use this file only"
// (trust this bundle, not the publisher) is behind "Other choices".
// Used by the add sheet for pasted, chosen, opened and scanned files.

import { useState } from 'react';
import { useContract } from '../contract/ContractProvider';
import type { PreviewedBundle, TrustDecision } from '../contract/D2Contract';
import { useDensity } from '../design/DensityProvider';
import { Button, Disclosure, FingerprintThumb } from '../design/primitives';
import CheckWords, { checkWordsComplete } from './CheckWords';
import { effectiveLocale } from '../lib/i18n';
import { parseVerdict, type TrustResolution } from '../lib/importVerdict';

interface Props {
    t: (k: string) => string;
    preview: PreviewedBundle;
    /** Receives what the ENGINE said, not merely what the user tapped.
     *  Callers must not report success without checking it — see
     *  `trustFailure` in lib/importVerdict. */
    onResolve: (r: TrustResolution) => void;
    /** The page language; read from the app when absent. */
    locale?: 'en' | 'fa';
}

export function trustTitle(t: (k: string) => string, name: string): string {
    return name.trim() ? t('trust.title').replace('{name}', name.trim()) : t('trust.title_anon');
}

export default function TrustPrompt({ t, preview, onResolve, locale }: Props) {
    const contract = useContract();
    const { density } = useDensity();
    const isPhone = density === 'phone';
    const [busy, setBusy] = useState(false);
    const lang = locale ?? effectiveLocale();
    const choose = async (decision: TrustDecision) => {
        if (busy) return;
        setBusy(true);
        // resolveTrustPrompt is the call that COMMITS the routes, and it
        // re-verifies the pending bundle first, so it can legitimately
        // refuse here — a revocation that landed while the words were on
        // screen, an expiry, or a failed save. Both its return value and
        // its exception are load-bearing.
        let verdict = null;
        let error: string | null = null;
        try {
            const raw = await contract.resolveTrustPrompt(preview.fingerprintHex, decision);
            verdict = parseVerdict(raw ?? '');
        } catch (e) {
            error = e instanceof Error ? e.message : String(e);
        } finally {
            setBusy(false);
        }
        onResolve({ decision, verdict, error });
    };

    const wordsOk = checkWordsComplete(preview.fingerprintEN, preview.fingerprintFA);
    const title = trustTitle(t, preview.publisherName);

    return (
        <div role="region" aria-label={title} data-testid="trust-prompt" style={{ display: 'grid', gap: 16 }}>
            <div style={{ display: 'flex', alignItems: 'flex-start', gap: 12 }}>
                <h2
                    style={{
                        flex: 1,
                        minWidth: 0,
                        fontFamily: 'var(--font-display)',
                        fontSize: 'var(--fs-xl)',
                        lineHeight: 1.25,
                        fontWeight: 600,
                        color: 'var(--fg)',
                        margin: 0,
                    }}
                >
                    <bdi>{title}</bdi>
                </h2>
                {preview.fingerprintHex && <FingerprintThumb fingerprint={preview.fingerprintHex} size={48} />}
            </div>
            {wordsOk ? (
                <>
                    <p style={{ color: 'var(--muted)', fontSize: 14, margin: 0 }}>{t('trust.body')}</p>
                    <CheckWords
                        en={preview.fingerprintEN}
                        fa={preview.fingerprintFA}
                        locale={lang}
                        labelEn={t('trust.words.en')}
                        labelFa={t('trust.words.fa')}
                        testId="trust-words"
                    />
                </>
            ) : (
                <p data-testid="trust-no-words" style={{ color: 'var(--red)', fontSize: 14, margin: 0 }}>
                    {t('trust.no_words')}
                </p>
            )}
            <div
                style={{
                    display: 'flex',
                    gap: 8,
                    flexDirection: isPhone ? 'column' : 'row-reverse',
                    justifyContent: isPhone ? undefined : 'flex-start',
                }}
            >
                {wordsOk && (
                    <Button onClick={() => void choose(0)} block={isPhone} disabled={busy} dataButton="trust-yes">
                        {t('trust.trust')}
                    </Button>
                )}
                <Button
                    variant="secondary"
                    onClick={() => void choose(2)}
                    block={isPhone}
                    disabled={busy}
                    dataButton="trust-no"
                >
                    {t('trust.cancel')}
                </Button>
            </div>
            {wordsOk && (
                <Disclosure summary={t('trust.more')} dataButton="trust-more">
                    <Button variant="secondary" block onClick={() => void choose(1)} disabled={busy} dataButton="trust-once">
                        {t('trust.once')}
                    </Button>
                </Disclosure>
            )}
        </div>
    );
}
