// ServerPickSheet — the wizard's choice when the server picked under
// "Your existing servers" is one a relay on this phone runs on (server
// visibility, spec §6.4).
//
// Both choices end that relay's connection for everyone on it, so the
// sheet says so first and then asks which of two things to do:
//
//   * Rebuild <relay>: the relay keeps its people and gets a new server
//     in the same place (the relay page's "Same place" rebuild, rung
//     L2). The wizard hands off to the relay; it builds nothing itself.
//   * Start fresh: the relay is forgotten here and the new relay is
//     built on its server. Offered only when the shell says the server
//     is the relay's by its record and the relay holds nothing else
//     (`fresh_blocked === ""`); otherwise one line says why not.
//
// Nothing is selected when it opens and the confirm stays disabled
// until a choice is made: a red button that is already armed is the
// muscle-memory press this sheet exists to stop. The shell checks the
// take-over again at Build, under the relay's lock.

import { useState } from 'react';
import { Button, Sheet } from '../design/primitives';
import { isolate } from '../lib/format';
import { DestroyOption } from './RelayListPage';
import { relayLabel } from './serversView';
import type { ServerRow } from './wizardCommands';

export type PickChoice = 'rebuild' | 'fresh';

/** The line that replaces "Start fresh" when the shell will not take
 *  the server over, or null when it is offered. */
export function freshBlockedKey(row: Pick<ServerRow, 'fresh_blocked'>): string | null {
    switch (row.fresh_blocked) {
        case '':
            return null;
        case 'extras':
            return 'wiz.pick.fresh.extras';
        // 'address', 'status' and anything newer: the server is not
        // provably the relay's own, so open the relay first.
        default:
            return 'wiz.pick.fresh.unsure';
    }
}

export function ServerPickSheet({
    t,
    row,
    onCancel,
    onChoose,
}: {
    t: (k: string) => string;
    row: ServerRow;
    onCancel: () => void;
    onChoose: (c: PickChoice) => void;
}) {
    const [choice, setChoice] = useState<PickChoice | null>(null);
    const relay = isolate(relayLabel(row));
    const fill = (k: string) => t(k).replace('{relay}', relay);
    const blocked = freshBlockedKey(row);
    const confirmLabel =
        choice === 'fresh' ? t('wiz.pick.fresh') : choice === 'rebuild' ? fill('wiz.pick.rebuild') : t('common.continue');
    return (
        <Sheet
            title={fill('wiz.pick.here.title')}
            onClose={onCancel}
            width={520}
            footer={
                <span style={{ display: 'inline-flex', gap: 8, flexWrap: 'wrap' }}>
                    <Button variant="ghost" onClick={onCancel} dataButton="pick-cancel">
                        {t('common.cancel')}
                    </Button>
                    <Button
                        variant={choice === 'fresh' ? 'danger' : 'primary'}
                        disabled={choice === null}
                        onClick={() => choice && onChoose(choice)}
                        dataButton="pick-confirm"
                    >
                        {confirmLabel}
                    </Button>
                </span>
            }
        >
            <div style={{ display: 'grid', gap: 10 }}>
                <div data-testid="pick-body" style={{ fontSize: 14, lineHeight: 1.55, color: 'var(--fg)' }}>
                    {fill('wiz.pick.here.body')}
                </div>
                <div role="radiogroup" style={{ display: 'grid', gap: 10 }}>
                    <DestroyOption
                        selected={choice === 'rebuild'}
                        title={fill('wiz.pick.rebuild')}
                        line={t('wiz.pick.rebuild.sub')}
                        onSelect={() => setChoice('rebuild')}
                        dataButton="pick-rebuild"
                    />
                    {blocked === null ? (
                        <DestroyOption
                            selected={choice === 'fresh'}
                            heavy
                            title={t('wiz.pick.fresh')}
                            line={fill('wiz.pick.fresh.sub')}
                            onSelect={() => setChoice('fresh')}
                            dataButton="pick-fresh"
                        />
                    ) : (
                        <div data-testid="pick-fresh-blocked" style={{ fontSize: 13, lineHeight: 1.55, color: 'var(--muted)' }}>
                            {fill(blocked)}
                        </div>
                    )}
                </div>
            </div>
        </Sheet>
    );
}
