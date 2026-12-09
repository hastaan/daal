// RawDetails — raw error text as it came (the engine's or the system's
// own words), under the one fold "Details", closed by default (CALM-TEXT
// pattern 1.6 and 2). The line above it is the person's sentence; this is
// only for someone helping them.

import { Disclosure } from '../design/primitives';

export function RawDetails({ t, raw, dataButton = 'raw-details' }: { t: (k: string) => string; raw: string; dataButton?: string }) {
    return (
        <Disclosure summary={t('ui.details')} dataButton={dataButton}>
            <div
                dir="ltr"
                data-raw="true"
                style={{ fontSize: 12, color: 'var(--muted)', whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}
            >
                {raw}
            </div>
        </Disclosure>
    );
}
