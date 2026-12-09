// The warnings block of an address move or a rebuild result (L7). Known
// codes read as sentences in the reader's language with their next step;
// anything else is the wizard's own text, shown raw and left to right so
// a Persian page does not scramble it.

import { rotationWarningLines } from './rotationWarnings';
import type { RotateExecuteOutput } from './wizardCommands';

const BODY: React.CSSProperties = { fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 };

export function RotationWarningList({
    t,
    out,
    titleKey,
}: {
    t: (k: string) => string;
    out: Pick<RotateExecuteOutput, 'warnings' | 'warning_codes' | 'warning_reasons'>;
    /** The heading; plural-safe ("Not everything finished:"). None:
     *  no heading. */
    titleKey?: string;
}) {
    const lines = rotationWarningLines(t, out);
    if (lines.length === 0) return null;
    return (
        <div data-testid="rotation-warnings" style={{ display: 'grid', gap: 6 }}>
            {titleKey && <div style={{ ...BODY, color: 'var(--red)' }}>{t(titleKey)}</div>}
            {lines.map((l, i) => (
                <div key={i} data-testid="rotation-warning" data-code={l.code || undefined} style={{ display: 'grid', gap: 2 }}>
                    <div
                        dir={l.raw ? 'ltr' : undefined}
                        data-raw={l.raw ? 'true' : undefined}
                        style={{ ...BODY, color: 'var(--muted)', fontSize: 12, ...(l.raw ? { textAlign: 'start' } : {}) }}
                    >
                        {l.text}
                    </div>
                    {l.next && (
                        <div data-testid="rotation-warning-next" style={{ ...BODY, fontSize: 12 }}>
                            {l.next}
                        </div>
                    )}
                </div>
            ))}
        </div>
    );
}
