// RelayKeptCard — the old addresses a relay still keeps, on the relay's
// own page (BOUND-UNUSED-FIP).
//
// An address move or a switch to the standby leaves the address the relay
// was on attached and billing until the update reaches people
// (specs/address-moves-v1.md A3, A11). The card that gives it back
// (`KeptAddresses`) was drawn only on the Relays list. On the relay's
// page, where a walk looks after the switch, the health check listed the
// address as one more address of the server and nothing offered to give
// it back. The same card, the same rule, here too.

import { useState } from 'react';
import { Card } from '../design/primitives';
import { KeptAddresses } from './DestroyAddresses';
import { ReleaseResults } from './RelayListPage';
import { Wizard } from './wizardCommands';
import type { KeptAddressSummary, ReleaseAddressResult } from './wizardCommands';
import { explainFailure } from './failureText';
import type { Failure } from './failureText';
import type { Action } from './useAction';

export function RelayKeptCard({
    t,
    operatorId,
    kept,
    canAct,
    action,
    onChanged,
}: {
    t: (k: string) => string;
    operatorId: number;
    kept: KeptAddressSummary[];
    canAct: boolean;
    action: Pick<Action, 'busy' | 'run'>;
    /** Read the relay again (its kept list) after a give-back. */
    onChanged: () => void;
}) {
    const [results, setResults] = useState<ReleaseAddressResult[]>([]);
    const [failure, setFailure] = useState<Failure | null>(null);
    if (kept.length === 0 && results.length === 0 && !failure) return null;
    const prefix = `kept:${operatorId}:`;
    const busy = action.busy?.startsWith(prefix) ? action.busy.slice(prefix.length) : '';

    const giveBack = async (ip: string, anyway: boolean) => {
        setFailure(null);
        await action.run(
            `${prefix}${ip}`,
            async () => {
                try {
                    const r = await Wizard.releaseKeptAddress(operatorId, ip, anyway);
                    setResults((m) => [...m.filter((x) => x.address !== r.address), r]);
                    if (r.code === 'release_failed') throw new Error('release_failed');
                    return r;
                } catch (e) {
                    if (!(e instanceof Error && e.message === 'release_failed')) setFailure(explainFailure(t, e));
                    throw e;
                }
            },
            // The line under the card says what happened.
            { ok: '', fail: t('pub.relays.destroy.addr.retry_failed') },
        );
        onChanged();
    };

    return (
        <Card>
            <div style={{ display: 'grid', gap: 8, padding: 14 }} data-testid="relay-kept">
                <KeptAddresses
                    t={t}
                    kept={kept}
                    canAct={canAct}
                    busy={busy}
                    onGiveBack={(ip, anyway) => void giveBack(ip, anyway)}
                />
                <ReleaseResults t={t} results={results} failure={failure} />
            </div>
        </Card>
    );
}
