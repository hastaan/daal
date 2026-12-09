// AddressSwap — Wave 3 Step 9, the rotation ladder's L3 rung, given a
// screen for the first time.
//
// WHY IT HAD NONE UNTIL NOW
//
// L3 replaces the internet address a relay answers on by re-pointing a
// reserved ("floating") IP. It is the rung that attacks the failure
// mode that actually kills a relay — an address-level block — and it is
// the only rung that finishes in seconds instead of minutes, because
// nothing is rebuilt.
//
// It was unreachable from the UI, and the reason is instructive: the
// command needed `new_floating_ip_id`, a numeric id issued by the cloud
// provider, and no screen ever asked for one. A publisher could not
// have guessed it.
//
// THE FIRST VERSION OF THIS FILE THEN RE-CREATED THE PROBLEM, and it is
// worth writing down because the mistake is subtle and it disabled the
// whole wave. It gated the rung on `currentFloatingIpId !== ''` and
// pre-filled the field with that same id. Both halves were wrong for
// the same reason: before Step 9 nothing in the repo could MINT a
// floating IP, so no relay in the field has one, so the gate disabled
// L3 on 100% of relays — and on the few where it did open, the default
// action was to re-attach the address the relay was already on, which
// completes, reports a successful rotation, writes a history row and
// publishes a freshness document while the relay stays on the burned
// address. The whole point of Step 9 is that an empty id now means
// "reserve one for this relay", so availability is a property of the
// PROVIDER ADAPTER (`can_reserve_address`), not of what happens to be
// attached today, and the field starts empty.
//
// THE THING THE OPERATOR MUST BE TOLD, AND THE REASON THIS FILE EXISTS
//
// Swapping the address invalidates nothing about anyone's keys, and the
// server keeps running — but every file already handed out names the
// OLD address. What happens next depends entirely on whether those
// files carry refresh addresses:
//
//   * they do  → the apps find the new address themselves. Not
//     instantly, and NOT while someone's tunnel is up: Daal refuses to
//     fetch new settings through the tunnel it is trying to repair
//     (Wave 1's fail-closed rule), so a recipient who is still
//     connected on the old address follows only once that connection
//     drops. Saying "instant" here would be a lie with a support
//     ticket attached.
//   * they do not → nothing tells them. Every file dies at the moment
//     the swap completes and each one has to be rebuilt and delivered
//     by hand.
//
// The confirm sheet branches on `mirrorsInPack`, which comes from the
// SIGNED PACK and not from what the publisher has configured — see
// FreshnessPanel's header for why those are different questions.
//
// A THIRD CASE (lead decision L6, wave 1 closing round): no refresh
// address, but "Updates through GitHub" is on and its last note carries
// a real update. Then the people whose file was made after the switch
// went on find the new address by themselves the next time their app
// looks; everyone else needs a new file. The screen says so only when
// the gittag row proves it (noteCover.ts); when it cannot tell it keeps
// the no-self-heal sentence.
//
// The facts are read ONCE, when the sheet opens, and the result sheet
// uses that same copy (review S-2): the parent re-reads `mirrorsInPack`
// after the move, from the pack the move has just signed, and adding a
// refresh address signs nothing, so the live value can say "the files
// carry refresh addresses" about files made before them. After the move
// the result follows what the wizard says happened (`note_outcome`,
// the warning codes), never the absence of a warning.
//
// One exception to "the copy from when the sheet opened" (review REV2-2):
// "people find the new address by themselves" also needs the pack the
// move has just signed to name refresh addresses. A refresh address
// removed since the last signing leaves the new pack with none, nothing
// goes to the old ones, and the files people hold learn nothing. So the
// self-heal result needs both the copy from before AND the count read
// again after the move; until that read answers the line stays empty.

import { useState } from 'react';
import { Addons, Wizard, classifyPublisherError } from './wizardCommands';
import type { RotateExecuteOutput } from './wizardCommands';
import type { AddonRow } from './addons/addonTypes';
import { ListRow, Button, Sheet, Input, Disclosure } from '../design/primitives';
import { coverAfter, gittagRow, noteCover, noteSwitchOn } from './noteCover';
import type { NoteCover } from './noteCover';
import type { Locale } from '../lib/i18n';
import { num } from './ui';
import { isolate } from '../lib/format';
import { mirrorsFellShort } from './rotationWarnings';
import { RotationWarningList } from './RotationWarningList';

interface Props {
    t: (k: string) => string;
    operatorId: number;
    relayLabel: string;
    /** Provider-side id of the floating IP already attached, or "" when
     *  the relay has none. Read from the operator record — never typed
     *  by a human, never invented.
     *
     *  Used to SHOW which address the relay is on and to refuse a
     *  re-attach of it. NOT an availability gate: see `canReserve`. */
    currentFloatingIpId: string;
    /** Whether this relay's provider adapter can reserve an address on
     *  its own. When true, leaving the field empty is a valid answer
     *  and the rung is available on a relay that has never had an
     *  address — which is every relay provisioned before this wave. */
    canReserve: boolean;
    /** How many refresh addresses are inside the pack recipients hold.
     *  Zero means this swap ends in hand-delivery. */
    mirrorsInPack: number;
    /** How many people are holding a file from this relay. */
    liveRecipients: number;
    /** The relay has a file for everyone. GitHub notes never reach it. */
    everyoneFile?: boolean;
    /** The only refresh address is the Google channel: the pack travels
     *  inside it, so there is no download address to fill. */
    googleOnly?: boolean;
    /** The reader's language, for the digits of a count. */
    locale?: Locale;
    /** The clock, for tests (unix seconds). */
    now?: () => number;
    disabled?: boolean;
    /** The page's shared mgmt-call wrapper — the SAME one every other
     *  box-touching action uses.
     *
     *  This sheet used to call `Wizard.rotateExecute` directly and
     *  render `String(e)`, which was harmless while L3 was a pure
     *  cloud-API rung. It is not one any more: since the guest-OS half
     *  landed, an L3 opens an ephemeral firewall window for this
     *  device's public IP and makes a signed call to the relay, so it
     *  now fails in the two ways every other mgmt action fails —
     *  E_HELPER_IP_MISSING / E_HELPER_IP_STALE (the operator's address
     *  changed; re-detect and retry, which this wrapper offers) and
     *  E_RELAY_TOO_OLD (the relay's pinned mgmt binary cannot bind an
     *  address; not retryable, and the answer EVERY relay in the field
     *  gives until the box artifact is re-released). Both need the
     *  page's classification and translated copy rather than a raw
     *  developer sentence in front of a Farsi-speaking operator.
     *
     *  Returns true when the call succeeded. */
    runMgmt: (
        fn: () => Promise<void>,
        setErr: (s: string | null) => void,
        /** Gets the untouched error: a rotation that stands although it
         *  failed (E_ROTATION_NOT_RECORDED) still changed the relay. */
        onRaw?: (e: unknown) => void,
    ) => Promise<boolean>;
    /** Called after a successful swap so the parent can re-read the
     *  relay (the address it displays has just changed). */
    onDone: () => void;
}

const BODY: React.CSSProperties = {
    fontSize: 13,
    color: 'var(--fg)',
    lineHeight: 1.55,
};
const LABEL: React.CSSProperties = { fontSize: 12, color: 'var(--muted)' };

export function AddressSwap({
    t,
    operatorId,
    relayLabel,
    currentFloatingIpId,
    canReserve,
    mirrorsInPack,
    liveRecipients,
    everyoneFile = false,
    googleOnly = false,
    locale = 'en',
    now = () => Math.floor(Date.now() / 1000),
    runMgmt,
    disabled,
    onDone,
}: Props) {
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState<string | null>(null);
    // The move failed but stands (E_ROTATION_NOT_RECORDED). The sheet
    // then shows only what happened: its question and its button belong
    // to a move that is already made, and a second press would reserve
    // one more address and move people off the one just taken.
    const [stands, setStands] = useState(false);
    const [done, setDone] = useState<RotateExecuteOutput | null>(null);
    // What the sheet was decided from, read when it opens (S-2).
    const [facts, setFacts] = useState<Facts | null>(null);
    // The gittag row read again after the move, for the counts.
    const [rowAfter, setRowAfter] = useState<AddonRow | null>(null);
    // Refresh addresses in the pack the move has just signed (REV2-2):
    // null until read, 'failed' when the read failed.
    const [mirrorsAfter, setMirrorsAfter] = useState<number | 'failed' | null>(null);
    // Starts EMPTY, never pre-filled with the current id. A pre-filled
    // field makes "press the confirm button" mean "re-attach the
    // address you are already on", which is a no-op the system used to
    // report as a successful rotation.
    const [fipId, setFipId] = useState('');
    const [reason, setReason] = useState('');

    // Available when the adapter can mint an address, or when one is
    // already attached and can be swapped for another. Gating on the
    // attached id alone disabled the rung on every relay in the field.
    const available = canReserve || currentFloatingIpId !== '';
    // Re-attaching the same address changes nothing a censor can see.
    // The wizard refuses it and the CLI's post-condition would catch it
    // anyway; saying so before the press is cheaper than either.
    const isNoOp = fipId.trim() !== '' && fipId.trim() === currentFloatingIpId;
    // An empty field is a valid answer only where the adapter can
    // reserve. Elsewhere the operator has to supply an id they reserved
    // in the provider console.
    const canSubmit = !isNoOp && (canReserve || fipId.trim() !== '');

    const openSheet = () => {
        setErr(null);
        setStands(false);
        const snap: Facts = { mirrors: mirrorsInPack, googleOnly, everyoneFile, row: null, read: false };
        setFacts(snap);
        setOpen(true);
        // A shell without the ledger, or a failed read: "cannot tell",
        // which keeps the no-self-heal sentence.
        Addons.list(operatorId)
            .then((rows) => setFacts((f) => (f === snap ? { ...snap, row: gittagRow(Array.isArray(rows) ? rows : []), read: true } : f)))
            .catch(() => setFacts((f) => (f === snap ? { ...snap, read: true } : f)));
    };

    const run = async () => {
        setBusy(true);
        // Boxed because runMgmt's callback returns void; a bare `let`
        // assigned inside it narrows to null for the compiler.
        const out: { v: RotateExecuteOutput | null } = { v: null };
        const ok = await runMgmt(async () => {
            out.v = await Wizard.rotateExecute(
                operatorId,
                'L3',
                reason.trim() || 'address blocked',
                // Empty means "reserve one" — the self-service path.
                // Sending an empty string rather than omitting it keeps
                // the boundary explicit; the Rust side trims either way.
                { newFloatingIpId: fipId.trim() },
            );
        }, setErr, (e) => {
            // The move failed but stands: the relay's address did change,
            // so the page re-reads it. The sheet stays open with the
            // explanation.
            if (classifyPublisherError(e) === 'E_ROTATION_NOT_RECORDED') {
                setStands(true);
                onDone();
            }
        });
        setBusy(false);
        if (ok && out.v) {
            setRowAfter(null);
            setMirrorsAfter(null);
            setDone(out.v);
            setOpen(false);
            onDone();
            // The counts may have moved with the write (people_behind is
            // filled on every write). Best effort: the copy read before
            // the move stands in when this fails.
            Addons.list(operatorId)
                .then((rows) => setRowAfter(gittagRow(Array.isArray(rows) ? rows : [])))
                .catch(() => {});
            Wizard.freshnessStatus(operatorId)
                .then((f) => setMirrorsAfter(Array.isArray(f?.mirrors_in_pack) ? f.mirrors_in_pack.length : 0))
                .catch(() => setMirrorsAfter('failed'));
        }
    };

    // After a failed read, the parent's own value (it re-reads on onDone
    // and falls back to 0 itself).
    const mirrorsNow = mirrorsAfter === 'failed' ? mirrorsInPack : mirrorsAfter;

    const confirmCase = facts ? consequenceBefore(facts, now()) : null;
    const firstMove = currentFloatingIpId === '';

    return (
        <>
            <ListRow
                title={t('pub.danger.address.title')}
                subtitle={
                    available
                        ? t('pub.danger.address.body')
                        : t('pub.danger.address.unavailable')
                }
                stack
                wrapSubtitle
                trailing={
                    <Button
                        variant="danger"
                        leading="refresh"
                        onClick={(e) => {
                            e.stopPropagation();
                            openSheet();
                        }}
                        // Not hidden when unavailable: a rung the
                        // operator cannot see is a rung they will never
                        // learn exists. It is shown, disabled, with the
                        // subtitle explaining what to go and do.
                        disabled={disabled || busy || !available}
                        dataButton="address-change"
                    >
                        {t('pub.danger.address.action')}
                    </Button>
                }
            />

            {open && (
                <Sheet
                    title={t('pub.danger.address.confirm.title').replace(
                        '{relay}',
                        relayLabel,
                    )}
                    onClose={() => {
                        if (!busy) setOpen(false);
                    }}
                    width={560}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setOpen(false)}
                                disabled={busy}
                                dataButton="address-change-cancel"
                            >
                                {stands ? t('common.close') : t('common.cancel')}
                            </Button>
                            <Button
                                variant="danger"
                                onClick={() => void run()}
                                disabled={stands || busy || !canSubmit || !facts?.read}
                                dataButton="address-change-go"
                            >
                                {busy
                                    ? t('pub.danger.address.working')
                                    : t('pub.danger.address.confirm.action')}
                            </Button>
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {!stands && (
                            <>
                                <div style={BODY}>{t('pub.danger.address.confirm.body')}</div>

                                {/* The consequence for people who have not
                                    refreshed yet. This is the whole point of the
                                    sheet and it branches on the signed pack. */}
                                <ConfirmConsequence
                                    t={t}
                                    c={confirmCase}
                                    firstMove={firstMove}
                                    everyoneFile={facts?.everyoneFile ?? everyoneFile}
                                    locale={locale}
                                />

                                <div style={BODY}>
                                    {liveRecipients === 0
                                        ? t('pub.danger.address.confirm.count_none')
                                        : t('pub.danger.address.confirm.count').replace(
                                              '{count}',
                                              num(locale, liveRecipients),
                                          )}
                                </div>

                                {/* Which promise is true depends on whether
                                    there is anything to release. With no
                                    floating IP yet, the relay sits on the
                                    server's own primary address and the move
                                    ADDS a way in rather than closing the old
                                    one — which matters most in exactly the case
                                    people rotate for, a blocked address. */}
                                <div style={BODY}>
                                    {currentFloatingIpId
                                        ? t('pub.danger.address.confirm.old_ip')
                                        : t('pub.danger.address.confirm.old_ip_primary')}
                                </div>

                                <label style={LABEL}>{t('pub.danger.address.field.fip')}</label>
                                <Input
                                    value={fipId}
                                    onChange={(e) => setFipId(e.target.value)}
                                    style={{ fontFamily: 'var(--font-mono)' }}
                                />
                                <div style={{ ...BODY, color: 'var(--muted)' }}>
                                    {canReserve
                                        ? t('pub.danger.address.field.fip_help')
                                        : t('pub.danger.address.field.fip_help_manual')}
                                </div>
                                {isNoOp && (
                                    <div style={{ color: 'var(--red)', fontSize: 12 }}>
                                        {t('pub.danger.address.field.fip_same')}
                                    </div>
                                )}

                                <label style={LABEL}>{t('pub.danger.address.field.reason')}</label>
                                <Input
                                    value={reason}
                                    onChange={(e) => setReason(e.target.value)}
                                />
                            </>
                        )}

                        {err && (
                            <div
                                data-testid="address-error"
                                style={{
                                    color: 'var(--red)',
                                    fontSize: 12,
                                    whiteSpace: 'pre-line',
                                    lineHeight: 1.5,
                                    // Each line takes its own direction: the
                                    // Persian lines right to left, the
                                    // wizard's raw English left to right.
                                    unicodeBidi: 'plaintext',
                                    textAlign: 'start',
                                }}
                            >
                                {err}
                            </div>
                        )}
                    </div>
                </Sheet>
            )}

            {done && (
                <Sheet
                    title={t('pub.danger.address.done.title')}
                    onClose={() => setDone(null)}
                    width={520}
                    footer={
                        <Button onClick={() => setDone(null)} dataButton="address-change-close">
                            {t('common.close')}
                        </Button>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {/* The old address is only gone if it was
                            RELEASED. On a relay's first L3 it never is:
                            the relay is moving off the server's own
                            primary address, which the provider will not
                            release to anyone, and the release leg is
                            gated on a prior floating IP existing so it
                            does not even run. Confirmed on hardware
                            2026-08-18 — both the primary and the new
                            floating IP answered TLS afterwards. Since
                            the reason to rotate is usually "this address
                            got blocked", claiming the burned address is
                            dead when it still answers is the dangerous
                            way to be wrong. */}
                        <div style={BODY} data-testid="address-done-first">
                            {/* Kept because the update naming the new
                                address is not confirmed out (design-2G
                                D4): it still answers and still bills, and
                                the relay's card lists it. */}
                            {done.prior_address_kept
                                ? t('pub.danger.address.done.body_held').replace('{ip}', isolate(done.prior_address_kept))
                                : done.prior_address_still_serves
                                ? t('pub.danger.address.done.body_kept').replace(
                                      '{ip}',
                                      done.prior_address_still_serves,
                                  )
                                : t('pub.danger.address.done.body')}
                        </div>
                        {done.prior_address_kept && (
                            <Disclosure summary={t('ui.details')} dataButton="address-held-details">
                                <div style={{ ...BODY, color: 'var(--muted)' }}>
                                    {t('pub.danger.address.done.body_held_more')}
                                </div>
                            </Disclosure>
                        )}
                        {/* The self_heal copy used to end "Nothing else
                            to do." It was wrong, and wrong in the
                            direction that costs a family their relay.
                            Daal publishes the NOTE to the mirrors; it
                            never uploads the .sbp to the download
                            address the note points at (`pack_url`) —
                            `freshness::publish` → `PublishAll` writes
                            exactly one body, the document. The recipient
                            then fetches doc.current_signed_url
                            (relaypack_refresh.go:619) and, if the
                            operator has not put the re-signed pack
                            there, gets a 404 or a digest that does not
                            match, refuses it, and stays on the burned
                            address — while this screen had said the job
                            was finished. The copy now names the step. */}
                        <DoneConsequence
                            t={t}
                            facts={facts}
                            done={done}
                            rowAfter={rowAfter}
                            mirrorsNow={mirrorsNow}
                            nowUnix={now()}
                            locale={locale}
                        />
                        {/* The success copy above says the old address no
                            longer serves. That is only true once the
                            previous reservation has been released, and
                            that leg runs after the commit and can fail on
                            its own. When it does, the truth goes here
                            rather than the screen asserting the opposite.
                            Known codes read in the reader's language (L7). */}
                        <RotationWarningList t={t} out={done} titleKey="pub.danger.address.done.warnings" />
                    </div>
                </Sheet>
            )}
        </>
    );
}

/** What the sheet was decided from, read once when it opened. */
interface Facts {
    mirrors: number;
    googleOnly: boolean;
    everyoneFile: boolean;
    /** The gittag row, or null (none, or not read). */
    row: AddonRow | null;
    /** The row read has answered (or failed). */
    read: boolean;
}

/** The consequence for people holding a file, before the move. */
export type Consequence =
    | { k: 'self_heal' }
    | { k: 'note'; cover: NoteCover }
    | { k: 'no_self_heal' };

export function consequenceBefore(f: Pick<Facts, 'mirrors' | 'row'>, nowUnix: number): Consequence {
    if (f.mirrors > 0) return { k: 'self_heal' };
    const cover = noteCover(f.row, nowUnix);
    return cover ? { k: 'note', cover } : { k: 'no_self_heal' };
}

/** The consequence after the move, from what the wizard says happened. */
export type Outcome =
    | { k: 'reading' }
    | { k: 'self_heal' }
    | { k: 'self_heal_short' }
    | { k: 'note_written'; cover: NoteCover }
    | { k: 'note_pending' }
    | { k: 'no_self_heal' };

export function consequenceAfter(
    f: Pick<Facts, 'mirrors' | 'row'> | null,
    done: Pick<RotateExecuteOutput, 'note_outcome' | 'warning_codes'>,
    rowAfter: AddonRow | null,
    nowUnix: number,
    /** Refresh addresses in the pack the move signed, read after it;
     *  null while that read has not answered. */
    mirrorsNow: number | null = null,
): Outcome {
    const mirrors = f?.mirrors ?? 0;
    if (mirrors > 0) {
        if (mirrorsNow === null) return { k: 'reading' };
        // The files people hold name refresh addresses, and so does the
        // new pack (REV2-2: a pack left with none sends nothing to them).
        if (mirrorsNow > 0) {
            // "A fresh note has been published" only when no refresh
            // address fell short (S-8: PUB-1 keeps a move with 0 or 1 of 2).
            return mirrorsFellShort(done) ? { k: 'self_heal_short' } : { k: 'self_heal' };
        }
    }
    const row = f?.row ?? null;
    const outcome = String(done.note_outcome ?? '');
    // The wizard's own word about this move's note comes first (REV2-8,
    // shapes.md §3): it says 'written' only when a switch was on, also when
    // the row could not be read when the sheet opened.
    if (outcome === 'written') {
        // The note now carries the new pack; who can read it is what the
        // row says (B7), read again after the write when possible.
        const before = noteCover(row, nowUnix) ?? coverFromRow(row);
        return { k: 'note_written', cover: coverAfter(before, rowAfter) ?? before };
    }
    if (!noteSwitchOn(row)) return { k: 'no_self_heal' };
    // The switch was on and the note does not (surely) carry the new pack:
    // only when it was covering people before is there anything to say
    // beyond the no-self-heal sentence.
    if (outcome === 'unconfirmed' || outcome === 'not_written' || outcome === 'not_signed') {
        return noteCover(row, nowUnix) ? { k: 'note_pending' } : { k: 'no_self_heal' };
    }
    return { k: 'no_self_heal' };
}

/** The counts of a row whose last note was not (yet) a real one. */
function coverFromRow(row: AddonRow | null): NoteCover {
    // No row: the counts are unknown, so never "everyone" (shapes.md §3).
    if (!row?.detail) return { behind: 0, everyone: false };
    const d = row.detail as { people_behind?: number; people_before?: number };
    const behind = Math.max(0, Math.floor(Number(d.people_behind ?? 0)));
    const before = Math.max(0, Math.floor(Number(d.people_before ?? 0)));
    return { behind, everyone: behind === 0 && before === 0 };
}

function BehindLine({ t, behind, locale }: { t: (k: string) => string; behind: number; locale: Locale }) {
    if (behind <= 0) return null;
    return (
        <div data-testid="address-note-behind" style={{ ...BODY, color: 'var(--amber)' }}>
            {behind === 1
                ? t('pub.danger.address.note_behind.one')
                : t('pub.danger.address.note_behind').replace('{n}', num(locale, behind))}
        </div>
    );
}

function ConfirmConsequence({
    t,
    c,
    firstMove,
    everyoneFile,
    locale,
}: {
    t: (k: string) => string;
    c: Consequence | null;
    firstMove: boolean;
    everyoneFile: boolean;
    locale: Locale;
}) {
    // Until the row read answers, the safe sentence.
    const k = c?.k ?? 'no_self_heal';
    if (k === 'self_heal') {
        return (
            <div data-testid="address-consequence" data-case="self_heal" style={BODY}>
                {t('pub.danger.address.confirm.self_heal')}
            </div>
        );
    }
    if (c && c.k === 'note') {
        return (
            <div data-testid="address-consequence" data-case="note" style={{ display: 'grid', gap: 6 }}>
                <div style={BODY}>
                    {t(c.cover.everyone ? 'pub.danger.address.confirm.note_heal_all' : 'pub.danger.address.confirm.note_heal')}
                </div>
                <BehindLine t={t} behind={c.cover.behind} locale={locale} />
                {everyoneFile && <div style={BODY}>{t('pub.danger.address.note_everyone')}</div>}
            </div>
        );
    }
    // A first move leaves the old address answering: the files do not
    // stop working, they just never learn the new one (S-8).
    return (
        <div data-testid="address-consequence" data-case="no_self_heal" style={BODY}>
            {t(firstMove ? 'pub.danger.address.confirm.no_self_heal_kept' : 'pub.danger.address.confirm.no_self_heal')}
        </div>
    );
}

function DoneConsequence({
    t,
    facts,
    done,
    rowAfter,
    mirrorsNow,
    nowUnix,
    locale,
}: {
    t: (k: string) => string;
    facts: Facts | null;
    done: RotateExecuteOutput;
    rowAfter: AddonRow | null;
    mirrorsNow: number | null;
    nowUnix: number;
    locale: Locale;
}) {
    const o = consequenceAfter(facts, done, rowAfter, nowUnix, mirrorsNow);
    // The pack is being read again: no sentence yet rather than a wrong one.
    if (o.k === 'reading') return <div data-testid="address-outcome" data-case="reading" />;
    // The old address still answers: the server's own, or one Daal kept.
    const kept = !!done.prior_address_still_serves || !!done.prior_address_kept;
    let body: React.ReactNode;
    switch (o.k) {
        case 'self_heal':
            body = t(facts?.googleOnly ? 'pub.danger.address.done.self_heal_google' : 'pub.danger.address.done.self_heal');
            break;
        case 'self_heal_short':
            body = t('pub.danger.address.done.self_heal_short');
            break;
        case 'note_written':
            body = (
                <>
                    <div style={BODY}>
                        {t(o.cover.everyone ? 'pub.danger.address.done.note_heal_all' : 'pub.danger.address.done.note_heal')}
                    </div>
                    <BehindLine t={t} behind={o.cover.behind} locale={locale} />
                    {facts?.everyoneFile && <div style={BODY}>{t('pub.danger.address.note_everyone')}</div>}
                </>
            );
            break;
        case 'note_pending':
            body = t('pub.danger.address.done.note_pending');
            break;
        default:
            body = t(kept ? 'pub.danger.address.done.no_self_heal_kept' : 'pub.danger.address.done.no_self_heal');
    }
    return (
        <div data-testid="address-outcome" data-case={o.k} style={o.k === 'note_written' ? { display: 'grid', gap: 6 } : BODY}>
            {body}
        </div>
    );
}
