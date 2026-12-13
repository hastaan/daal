// DestroyAddresses — after a delete, what happened to each address Daal
// reserved for the relay (D4).
//
// A reserved address is billed on its own, whether or not a server uses
// it. Deleting the server used to leave it reserved and print a command
// line as a "warning". Now the shell releases every one Daal reserved
// and reports each; this says, per address, whether it still costs
// money and — when a release failed — offers the same delete again.
// Never a command line: provider text stays under Details.

import { Button, Disclosure } from '../design/primitives';
import { isolate } from '../lib/format';
import type { AddressOutcome, KeptAddressSummary } from './wizardCommands';
import { useConfirm } from './ui';

export function addressLineKey(code: AddressOutcome['code']): string {
    switch (code) {
        case 'released':
            return 'pub.relays.destroy.addr.released';
        case 'not_daal':
            return 'pub.relays.destroy.addr.not_daal';
        case 'still_attached':
            return 'pub.relays.destroy.addr.still_attached';
        case 'in_use':
            return 'pub.relays.destroy.addr.in_use';
        default:
            return 'pub.relays.destroy.addr.release_failed';
    }
}

export { retryNeeded, stillBills } from './destroyReport';

const LINE: React.CSSProperties = { fontSize: 12, lineHeight: 1.55 };

/** One address line. A failed release with neither an address nor an
 *  id is the helper saying it could not read the account's address
 *  list at all: say that, instead of "Address  is still reserved". */
export function addressLineText(t: (k: string) => string, code: AddressOutcome['code'], label: string): string {
    if (label === '' && code === 'release_failed') return t('pub.relays.destroy.addr.list_unreadable');
    return t(addressLineKey(code)).replace('{ip}', label);
}

export function AddressLines({
    t,
    addresses,
    onRetry,
    retryBusy,
    errorsInDetails = true,
}: {
    t: (k: string) => string;
    addresses: AddressOutcome[];
    onRetry?: () => void;
    retryBusy?: boolean;
    /** Draw the provider text in a Details fold of its own (F20). */
    errorsInDetails?: boolean;
}) {
    if (addresses.length === 0) return null;
    const failed = addresses.some((a) => a.code === 'release_failed');
    return (
        <div style={{ display: 'grid', gap: 6 }} data-testid="destroy-addresses">
            {addresses.map((a) => {
                const bad = a.code === 'release_failed' || a.code === 'still_attached';
                return (
                    <div
                        key={a.id || a.ip || a.code}
                        style={{
                            ...LINE,
                            color: bad ? 'var(--red)' : a.code === 'released' ? 'var(--fg)' : 'var(--muted)',
                        }}
                    >
                        {addressLineText(t, a.code, a.ip || a.id)}
                    </div>
                );
            })}
            {failed && onRetry && (
                <div>
                    <Button variant="danger" size="sm" disabled={retryBusy} onClick={onRetry}>
                        {retryBusy ? t('pub.relays.destroy.addr.retrying') : t('pub.relays.destroy.addr.retry')}
                    </Button>
                </div>
            )}
            {/* F20: what the hosting company said about each address that
                was not given back. A screen with its own Details passes
                `errorsInDetails={false}` and puts AddressErrors there. */}
            {errorsInDetails && addresses.some(hasError) && (
                <Disclosure summary={t('ui.details')} dataButton="destroy-address-details">
                    <AddressErrors addresses={addresses} />
                </Disclosure>
            )}
        </div>
    );
}

function hasError(a: AddressOutcome): boolean {
    return a.code !== 'released' && !!a.error;
}

/** F20: the provider's own text for each address not given back,
 *  verbatim (mono, LTR): data for whoever helps. Nothing when none. */
export function AddressErrors({ addresses }: { addresses: AddressOutcome[] }) {
    const errors = addresses.filter(hasError);
    if (errors.length === 0) return null;
    return (
        <div style={{ display: 'grid', gap: 4 }} data-testid="destroy-address-errors">
            {errors.map((a) => (
                <div key={a.id || a.ip} dir="ltr" style={MONO}>
                    {(a.ip || a.id) + ': ' + a.error}
                </div>
            ))}
        </div>
    );
}

const MONO: React.CSSProperties = {
    fontFamily: 'var(--font-mono)',
    fontSize: 11,
    color: 'var(--muted)',
    wordBreak: 'break-word',
};

/** A relay card whose delete left addresses reserved: name them. */
export function UnreleasedAddresses({
    t,
    ips,
    onRetry,
    retryBusy,
}: {
    t: (k: string) => string;
    ips: string[];
    /** Absent when there is nothing safe to retry. */
    onRetry?: () => void;
    retryBusy?: boolean;
    /** A working relay (PA-1): Try again gives back only the address,
     *  never the server. */
    live?: boolean;
}) {
    if (ips.length === 0) return null;
    return (
        <div style={{ display: 'grid', gap: 6 }} data-testid="unreleased-addresses">
            {ips.map((ip, i) => (
                <div key={ip || i} style={{ ...LINE, color: 'var(--red)' }}>
                    {addressLineText(t, 'release_failed', ip)}
                </div>
            ))}
            {onRetry ? (
                <div>
                    <Button
                        variant="danger"
                        size="sm"
                        disabled={retryBusy}
                        onClick={(e) => {
                            e.stopPropagation();
                            onRetry();
                        }}
                    >
                        {retryBusy ? t('pub.relays.destroy.addr.retrying') : t('pub.relays.destroy.addr.retry')}
                    </Button>
                </div>
            ) : (
                <div style={{ ...LINE, color: 'var(--muted)' }}>{t('pub.relays.destroy.addr.earlier_try')}</div>
            )}
        </div>
    );
}

/** The line of one kept old address (design-2G S1). `failed`: a
 *  give-back was tried and failed; the entry keeps its reason (G-10). */
export function keptLineKey(kept: string, failed = false, mismatch = false): string {
    if (mismatch) return 'pub.relays.kept.mismatch_line';
    if (failed) return 'pub.relays.kept.failed_line';
    switch (kept) {
        case 'leaked_new':
            return 'pub.relays.kept.spare';
        case 'release_failed':
            return 'pub.relays.kept.failed_line';
        default:
            // not_told, not_recorded, undo_failed, standby_switch, and a
            // word from a newer app: an old address that still answers.
            return 'pub.relays.kept.old';
    }
}

/** An old address people may still be on. A spare one nobody's file
 *  names, or one whose give-back failed, has no update to wait for. */
function isOldAddress(k: KeptAddressSummary): boolean {
    return k.kept !== 'leaked_new' && k.kept !== 'release_failed';
}

/** The wait line of a kept address that is not safe to give back. */
export function keptWaitKey(waitOn: string): string {
    // `pack`: the relay's new file is not yet at the download address
    // (packseen). Not the `none` line: that names the costliest step.
    // `code`: everyone's file reaches the standby now in use; the switch code is the step (KEPT-CODE).
    // `everyone`: every person's file follows; the file for everyone must be replaced first (wave 10 E5).
    // `everyone_made`: nobody on the list; the file for everyone already names the address in use (wave 11 E3).
    if (
        waitOn === 'pack' ||
        waitOn === 'github' ||
        waitOn === 'refresh' ||
        waitOn === 'code' ||
        waitOn === 'everyone' ||
        waitOn === 'everyone_made'
    ) {
        return `pub.relays.kept.wait.${waitOn}`;
    }
    // `made`: every file known already names the address in use; people
    // may not have opened theirs yet. Not "Give each person a new file
    // first." (false there: every person row reads Ready).
    if (waitOn === 'made') return 'pub.relays.kept.still_needed';
    return 'pub.relays.kept.wait.none';
}

/**
 * Old addresses an address move kept answering (design-2G S1). Each
 * still costs money. The wizard says whether giving one back is safe;
 * when it is not, the button asks first, because giving it back cuts
 * off everyone still on it. Never shows a left address: those are
 * `UnreleasedAddresses`.
 */
export function KeptAddresses({
    t,
    kept,
    canAct,
    busy,
    onGiveBack,
}: {
    t: (k: string) => string;
    kept: KeptAddressSummary[];
    /** A working relay: the give-back runs only there. */
    canAct: boolean;
    /** The address being given back now, '' for none. */
    busy: string;
    onGiveBack: (ip: string, anyway: boolean) => void;
}) {
    const confirm = useConfirm();
    if (kept.length === 0) return null;
    // KEPT-STATE-LINE (RR-9): a wait line under each old address that is
    // not safe to give back, so a second one's "Give it back anyway" is
    // never without its reason. A safe address has no state line: its
    // button says "Give it back". A spare address has no update to wait
    // for. The same line twice in a row is said once, under the first.
    const stateOf = (k: KeptAddressSummary): string =>
        isOldAddress(k) && !k.safe_to_release && !k.mismatch ? keptWaitKey(k.wait_on) : '';
    const lineUnder = (i: number): string => {
        const s = stateOf(kept[i]);
        if (s === '') return '';
        return i > 0 && stateOf(kept[i - 1]) === s ? '' : s;
    };
    const ask = async (ip: string) => {
        const yes = await confirm.ask({
            title: t('pub.relays.kept.anyway.title'),
            body: t('pub.relays.kept.anyway.body'),
            confirmLabel: t('pub.relays.kept.give_back_anyway'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (yes) onGiveBack(ip, true);
    };
    return (
        <div style={{ display: 'grid', gap: 6 }} data-testid="kept-addresses">
            {kept.map((k, i) => (
                <div key={k.fip_id || k.ip} style={{ display: 'grid', gap: 6 }} data-kept={k.kept}>
                    <div
                        style={{ ...LINE, color: k.kept === 'release_failed' || k.failed || k.mismatch ? 'var(--red)' : 'var(--fg)' }}
                        data-mismatch={k.mismatch ? 'true' : undefined}
                    >
                        {t(keptLineKey(k.kept, k.failed, k.mismatch)).replace('{ip}', isolate(k.ip))}
                    </div>
                    {lineUnder(i) !== '' && (
                        <div style={{ ...LINE, color: 'var(--gold)' }} data-testid="kept-state">
                            {t(lineUnder(i))}
                        </div>
                    )}
                    {/* A wrong (id, address) pair: a give-back can only fail
                        again (KEPT-ID-CHECK); the line says where to look. */}
                    {canAct && !k.mismatch && (
                        <div>
                            {k.safe_to_release ? (
                                <Button
                                    size="sm"
                                    disabled={busy !== ''}
                                    dataButton="kept-give-back"
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        onGiveBack(k.ip, false);
                                    }}
                                >
                                    {busy === k.ip ? t('pub.relays.kept.giving') : t('pub.relays.kept.give_back')}
                                </Button>
                            ) : (
                                <Button
                                    variant="danger"
                                    size="sm"
                                    disabled={busy !== ''}
                                    dataButton="kept-give-back-anyway"
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        void ask(k.ip);
                                    }}
                                >
                                    {busy === k.ip ? t('pub.relays.kept.giving') : t('pub.relays.kept.give_back_anyway')}
                                </Button>
                            )}
                        </div>
                    )}
                </div>
            ))}
            {confirm.node}
        </div>
    );
}
