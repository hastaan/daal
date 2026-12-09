// CheckWords.tsx — the one way the app lays out a set of check words.
//
// The words themselves are never worked out here, or anywhere in the
// page: they come from the engine's import verdict (the family's phone)
// or from the shell's `wizard_publisher_check_words` (the publisher's
// phone). Both use one rule (specs/fingerprint-rendering-v1.md): four
// numbers read in a 2048-word English list and the same four numbers in
// a 2048-word Persian list. So the two sets name the same key; one is
// not a translation of the other, and a person may read either.
//
// Layout: the set in the page's language first. Words of up to seven
// letters in either language must fit whole: a cell is never narrower
// than its word (`minmax(max-content, …)`), a word is never cut or
// ellipsed, and the rows are even (4 across, 2 on a phone where the
// large size would not fit 4), so no word sits alone on a line. Each
// set keeps its own direction, whatever the page's.

import { useDensity } from '../design/DensityProvider';
import { Icon } from '../design/primitives';

/** Words in a set: the shell joins them with a space, the engine's
 *  preview with "-". */
export const WORDS_PER_SET = 4;

export function splitWords(s: string | undefined | null): string[] {
    return (s ?? '').split(/[\s-]+/).filter(Boolean);
}

/** True when both sets are whole. A screen shows a set only then: a
 *  short or missing set cannot be checked, and must never be filled in
 *  from anywhere else (H1). */
export function checkWordsComplete(en: string | undefined | null, fa: string | undefined | null): boolean {
    return splitWords(en).length === WORDS_PER_SET && splitWords(fa).length === WORDS_PER_SET;
}

/** How many columns a set gets: even rows, 2 on a phone (a seven-letter
 *  Persian word at 18px needs about a third of a phone's width with its
 *  padding; at the compact size four long English words spill past a
 *  notice on a 360dp phone, or with a larger font, review 2C-R5), 4
 *  otherwise. */
export function wordColumns(_size: 'large' | 'compact', phone: boolean): number {
    return phone ? 2 : 4;
}

interface Props {
    en: string;
    fa: string;
    /** The page's language: its set comes first. */
    locale: 'en' | 'fa';
    labelEn: string;
    labelFa: string;
    /** `large`: the trust question and the setup-done screen (the page's
     *  set big, the other smaller). `compact`: one line in a sheet, both
     *  the same size. */
    size?: 'large' | 'compact';
    testId?: string;
}

export default function CheckWords({ en, fa, locale, labelEn, labelFa, size = 'large', testId }: Props) {
    const { density } = useDensity();
    const cols = wordColumns(size, density === 'phone');
    const sets = [
        { lang: 'fa' as const, words: splitWords(fa), label: labelFa },
        { lang: 'en' as const, words: splitWords(en), label: labelEn },
    ];
    if (locale === 'en') sets.reverse();
    return (
        <div data-testid={testId} data-check-words style={{ display: 'grid', gap: size === 'large' ? 12 : 8 }}>
            {sets.map((s, i) => (
                <WordSet
                    key={s.lang}
                    lang={s.lang}
                    words={s.words}
                    label={s.label}
                    cols={cols}
                    big={size === 'large' && i === 0}
                    compact={size === 'compact'}
                />
            ))}
        </div>
    );
}

function WordSet({
    lang,
    words,
    label,
    cols,
    big,
    compact,
}: {
    lang: 'en' | 'fa';
    words: string[];
    label: string;
    cols: number;
    big: boolean;
    compact: boolean;
}) {
    const rtl = lang === 'fa';
    return (
        <div role="group" aria-label={label} style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
            <span aria-hidden style={{ color: 'var(--muted)', display: 'inline-flex', flexShrink: 0 }}>
                <Icon name="globe" size={14} />
            </span>
            <span
                lang={lang}
                dir={rtl ? 'rtl' : 'ltr'}
                data-word-set={lang}
                style={{
                    flex: 1,
                    minWidth: 0,
                    display: 'grid',
                    gridTemplateColumns: `repeat(${cols}, minmax(max-content, 1fr))`,
                    gap: 6,
                }}
            >
                {words.map((w, i) => (
                    <span
                        key={i}
                        data-check-word
                        style={{
                            textAlign: 'center',
                            // A check word is never broken, cut or ellipsed.
                            whiteSpace: 'nowrap',
                            background: 'var(--surface-2)',
                            border: '1px solid var(--line-soft)',
                            borderRadius: 'var(--radius-sm)',
                            padding: big ? '7px 6px' : compact ? '3px 6px' : '5px 6px',
                            fontFamily: rtl ? 'var(--font-fa, var(--font-body))' : 'var(--font-body)',
                            fontSize: big ? 18 : compact ? 14 : 15,
                            lineHeight: 1.4,
                            color: big || compact ? 'var(--fg)' : 'var(--muted)',
                        }}
                    >
                        {w}
                    </span>
                ))}
            </span>
        </div>
    );
}
