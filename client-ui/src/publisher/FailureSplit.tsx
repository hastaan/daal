// FailureSplit — a failure held in one string (`failureBlock`: the plain
// sentence, a blank line, then the relay's or the provider's own words),
// drawn in the error shape of CALM-TEXT (pattern §1.6): the sentence in
// view, the raw text under one "Details" fold, closed by default.

import { WhatIsThis } from './Disclosure';

export function splitFailureBlock(block: string): { head: string; tail: string } {
    const cut = block.indexOf('\n\n');
    return cut < 0 ? { head: block, tail: '' } : { head: block.slice(0, cut), tail: block.slice(cut + 2).trim() };
}

export function FailureSplit({
    t,
    block,
    dataButton,
    style,
}: {
    t: (k: string) => string;
    block: string;
    dataButton?: string;
    /** The sentence's own look; red, 13 px by default. */
    style?: React.CSSProperties;
}) {
    const { head, tail } = splitFailureBlock(block);
    return (
        <div style={{ display: 'grid', gap: 4 }}>
            <div
                data-testid="failure-sentence"
                style={style ?? { color: 'var(--red)', fontSize: 13, whiteSpace: 'pre-line', lineHeight: 1.5 }}
            >
                {head}
            </div>
            {tail && (
                <WhatIsThis label={t('ui.details')} dataButton={dataButton}>
                    <div
                        dir="ltr"
                        data-raw="true"
                        style={{ fontSize: 12, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}
                    >
                        {tail}
                    </div>
                </WhatIsThis>
            )}
        </div>
    );
}
