// PanicWipeDialog.tsx — the erase confirm (spec C5.4): type a word, then
// press and hold the red Erase button for five seconds. Cancel, Back,
// Escape or a tap outside close it, until the erase has fired.
//
// A Sheet: a bottom sheet on a phone, a centred Modal on a computer.
//
// A failed erase is said, never swallowed (UX-26): a person who thinks
// the phone is clean when it is not is in danger. The page cannot tell
// "the erase failed" from "it was already erased" (both reject), so the
// line says the smaller true thing, that Daal could not confirm it, and
// the sheet stays open with the next step and "Try again".

import { useEffect, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import { useContract } from '../contract/ContractProvider';
import { useDensity } from '../design/DensityProvider';
import { Button, Input, Sheet } from '../design/primitives';
import { mix } from '../design/mix';

/** The word typed to confirm. Every language accepts it, so a person
 *  who knows it never has to look it up. */
export const ERASE_WORD = 'erase';
export const HOLD_MS = 5000;

/** The word this language asks for (`settings.panic_wipe.word`: «پاک» in
 *  Farsi, so nobody under stress has to switch keyboards), and whether
 *  `typed` matches it or the English word. */
export function eraseWord(t: (k: string) => string): string {
    const w = t('settings.panic_wipe.word');
    return w && w !== 'settings.panic_wipe.word' ? w : ERASE_WORD;
}
export function eraseWordMatches(t: (k: string) => string, typed: string): boolean {
    const v = typed.trim().toLowerCase();
    return v === ERASE_WORD || v === eraseWord(t).toLowerCase();
}

interface Props {
    t: (k: string) => string;
    onClose: () => void;
    /** After an erase that finished (instead of onClose): the shell
     *  closes the sheet and goes to the first screen, which now shows a
     *  clean start (WIPE-AFTER-CARD, walk 2026-12-12). */
    onErased?: () => void;
    /** How long the button is held. Tests shorten it. */
    holdMs?: number;
}

/** True when the words should say "this phone" (a phone layout or an
 *  Android device); false on a computer, where they say "this computer". */
export function useEraseWording(): boolean {
    const { density } = useDensity();
    if (density === 'phone') return true;
    try {
        return /Android/i.test(navigator.userAgent || '');
    } catch {
        return false;
    }
}

export default function PanicWipeDialog({ t, onClose, onErased, holdMs = HOLD_MS }: Props) {
    const contract = useContract();
    const { isRTL } = useDensity();
    const onPhone = useEraseWording();
    const [typed, setTyped] = useState('');
    const [holdSince, setHoldSince] = useState<number | null>(null);
    const [progress, setProgress] = useState(0);
    const [done, setDone] = useState(false);
    // The engine refused the wipe, or could not be reached.
    const [failed, setFailed] = useState(false);
    // The wipe fires once. The callers pass a new onClose arrow on every
    // render, which re-runs the hold effect with the same holdSince; without
    // this a re-render after the hold would call panicWipe() again.
    const firedRef = useRef(false);
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;
    const onErasedRef = useRef(onErased);
    onErasedRef.current = onErased;

    useEffect(() => {
        if (holdSince == null) {
            setProgress(0);
            return;
        }
        const id = setInterval(() => {
            if (firedRef.current) {
                clearInterval(id);
                return;
            }
            const elapsed = Date.now() - holdSince;
            const p = Math.min(1, elapsed / holdMs);
            setProgress(p);
            if (p >= 1) {
                clearInterval(id);
                firedRef.current = true;
                setDone(true);
                // Fire the engine wipe; close once it is done. The engine
                // handles the actual key/route shred.
                wipe();
            }
        }, 50);
        return () => clearInterval(id);
        // `wipe` reads only refs and the contract.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [holdSince, holdMs, contract]);

    function wipe() {
        setFailed(false);
        contract.panicWipe().then(
            () => setTimeout(() => (onErasedRef.current ?? onCloseRef.current)(), 250),
            () => setFailed(true),
        );
    }

    // Back, Escape and a tap outside are Cancel; once the wipe has fired
    // there is nothing to cancel. After a failure they close the sheet.
    const close = () => {
        if (!done || failed) onClose();
    };

    const word = eraseWord(t);
    const wordOk = eraseWordMatches(t, typed);
    const start = () => {
        if (wordOk && !done) setHoldSince(Date.now());
    };
    const stop = () => {
        if (!done) setHoldSince(null);
    };
    const onKey = (e: ReactKeyboardEvent<HTMLButtonElement>) => {
        if (e.key !== ' ' && e.key !== 'Enter') return;
        e.preventDefault();
        if (e.type === 'keydown' && !e.repeat && holdSince == null) start();
        if (e.type === 'keyup') stop();
    };

    const [before, after] = t('settings.panic_wipe.type_word').split('{word}');
    const fill = `${Math.round(progress * 100)}%`;

    return (
        <Sheet
            title={t(onPhone ? 'settings.panic_wipe.confirm.title' : 'settings.panic_wipe.confirm.title_desktop')}
            onClose={close}
            width={460}
        >
            <div data-panic-dialog style={{ display: 'grid', gap: 14, marginBlockStart: 8 }}>
                {/* The warning before the decision; once an erase was tried and
                    could not be confirmed, the failure lines say the state. The
                    title names the device, so one body serves both. */}
                {!failed && (
                    <p style={{ margin: 0, fontSize: 15, lineHeight: 1.5, color: 'var(--fg)' }}>
                        {t('settings.panic_wipe.confirm.body')}
                    </p>
                )}

                {/* After an erase that could not be confirmed the word field and
                    the hold button are dead (`done` stays true): not drawn, so the
                    one way to retry is "Try again" below. */}
                {!failed && (
                    <>
                        <label style={{ display: 'grid', gap: 6 }}>
                            <span style={{ fontSize: 13, color: 'var(--muted)' }}>
                                {before}
                                <bdi style={{ fontWeight: 700, color: 'var(--fg)' }}>{word}</bdi>
                                {after ?? ''}
                            </span>
                            <Input
                                value={typed}
                                onChange={(e) => setTyped(e.target.value)}
                                aria-label={t('settings.panic_wipe.type_word').replace('{word}', word)}
                                data-button="erase-word"
                                dir="auto"
                                autoCapitalize="off"
                                autoCorrect="off"
                                autoComplete="off"
                                spellCheck={false}
                                disabled={done}
                                style={{ fontSize: 15 }}
                            />
                        </label>

                        <div>
                            <button
                                type="button"
                                data-button="erase-hold"
                                disabled={!wordOk || done}
                                onPointerDown={start}
                                onPointerUp={stop}
                                onPointerLeave={stop}
                                onPointerCancel={stop}
                                onKeyDown={onKey}
                                onKeyUp={onKey}
                                onContextMenu={(e) => e.preventDefault()}
                                style={{
                                    width: '100%',
                                    minHeight: 52,
                                    border: 0,
                                    borderRadius: 'var(--r-tile)',
                                    background: !wordOk
                                        ? 'var(--surface-3)'
                                        : `linear-gradient(${isRTL ? 'to left' : 'to right'}, ${mix('var(--red)', 55, 'var(--bg-deep)')} ${fill}, var(--red) ${fill})`,
                                    color: !wordOk ? 'var(--muted)' : '#fff',
                                    fontFamily: 'var(--font-body)',
                                    fontSize: 16,
                                    fontWeight: 700,
                                    cursor: !wordOk ? 'not-allowed' : 'pointer',
                                    opacity: !wordOk ? 0.7 : 1,
                                    userSelect: 'none',
                                    WebkitUserSelect: 'none',
                                    touchAction: 'none',
                                }}
                            >
                                {done ? t('settings.panic_wipe.erasing') : t('settings.panic_wipe.erase')}
                            </button>
                        </div>
                    </>
                )}

                {failed && (
                    <div role="alert" data-testid="erase-failed" style={{ display: 'grid', gap: 6 }}>
                        <div style={{ fontSize: 15, fontWeight: 600, color: 'var(--red)' }}>
                            {t('settings.panic_wipe.failed')}
                        </div>
                        <div style={{ fontSize: 13, lineHeight: 1.5, color: 'var(--muted)' }}>
                            {t(onPhone ? 'settings.panic_wipe.failed_next' : 'settings.panic_wipe.failed_next_desktop')}
                        </div>
                        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                            <Button variant="danger" dataButton="erase-retry" onClick={wipe}>
                                {t('common.retry')}
                            </Button>
                            <Button variant="ghost" dataButton="erase-failed-close" onClick={onClose}>
                                {t('common.close')}
                            </Button>
                        </div>
                    </div>
                )}

                {!failed && (
                    <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                        <Button variant="ghost" dataButton="erase-cancel" onClick={close} disabled={done}>
                            {t('settings.panic_wipe.cancel')}
                        </Button>
                    </div>
                )}
            </div>
        </Sheet>
    );
}
