// AddonsSection — «More protection» on the relay page (the build wizard
// asks the same three on its own step: WizardAddons.tsx)
// (docs/optional-addons-plan.md, X3; owner review
// 2026-11-21: "Hetzner setup is very straightforward", make these so).
//
// Rows: a title, the cost, a switch (CALM-TEXT: no line under the
// title; the section has one «Details» fold, last). With every row off
// and idle the section is one closed drawer named «More protection»
// (CALM-TEXT 2); in every other state it is drawn open. Daal decides
// everything else (the standby is always sealed, no plain fallback, ECH
// as the zone allows); none of it is a choice here.
//
//   switch on, account missing → that account's sheet (Accounts); once
//                                connected, the switch carries on. Google
//                                is an account like Cloudflare: its sheet
//                                adds the one script, and the switch only
//                                takes a place in it
//   switch on                  → «Setting up…», then «On», or one plain
//                                failure line with «Try again»
//   switch off                 → a confirm (one sentence where something
//                                is given back or keeps billing), then it runs
//
// The standby code shows only after a switch to the standby, or from
// «Show the code» on the Standby address row.
//
// The two update-note switches (GitHub, DNS) write by themselves from
// then on; their row says when the last write went through, or that it
// did not and Daal will try again, and whether that write carried
// something a phone can use or was only filler, and why (LAD-6). Right after one is turned on, people
// who already have a file are told once that they need a new one, with
// «New files for everyone» when the page can offer it. The engine's choices (open standby, plain fallback) stay in
// the CLI and the Rust layer; this UI never asks for them.

import { useCallback, useEffect, useRef, useState } from 'react';
import { Button, Icon, Sheet, StateIcon, Toggle } from '../../design/primitives';
import { WhatIsThis } from '../Disclosure';
import { num, useConfirm } from '../ui';
import { Addons } from '../wizardCommands';
import type { AddonKind, AddonRemoveReport, AddonRow, StandbyPromoteResult } from './addonTypes';
import { ADDON_COPY, NOTE_KINDS, liveRow } from './addonText';
import type { AddonCopy } from './addonText';
import { addonErrorText, classifyAddonError } from './addonErrors';
import { CloudflareSheet, GithubSheet, GoogleSheet, githubPermissionList } from './AccountSheets';
import { useDensity } from '../../design/DensityProvider';
import { useAccounts } from './accounts';
import type { AccountsState } from './accounts';
import { BODY, ErrorNote, MONO, MUTED, copyText, openExternal, useRun } from './addonUi';
import { formatAgo } from '../../lib/format';
import type { NotesDetail } from './addonTypes';
import { NOTE_FILLER_REASONS } from './addonTypes';
import { addonNeed, clearAddonFailure, failedAddons, onNotesWritten, runAddon, waitsForPerson } from './wizardAddons';
import { notePeopleCount, noteReadable, noteWriteFailed } from '../noteCover';

export interface AddonsSectionProps {
    t: (key: string) => string;
    /** The relay; absent while it does not exist yet. */
    operatorId?: number | null;
    /** `relay`: the relay page (the only place it is shown). */
    variant?: 'relay';
    /** The accounts, for tests; read from the shell otherwise. */
    accounts?: AccountsState;
    /** «New files for everyone» (the people section's sheet), when the
     *  page can offer it: shown once after a note switch is turned on
     *  while people already have files. */
    onNewFiles?: () => void;
    /** The relay has a file for everyone: the note switches never reach
     *  it, and people get new files one by one from their own menu. */
    everyoneFile?: boolean;
    /** The people on the relay (the page's live count): the note rows'
     *  count line takes its number from the same helper as the address
     *  sheet (noteCover `notePeopleCount`). 0 when not known. */
    people?: number;
    /** F12: the relay itself changed (the standby switch moved it to a
     *  new address, and the files were signed again): the page reads the
     *  relay and its files again. */
    onRelayChanged?: () => void;
    /** The rows as read from the shell, after each read that went
     *  through (the page's test-phone line asks for an update place). */
    onRows?: (rows: AddonRow[]) => void;
    /** A switch was turned on or off here: who needs a new file changed,
     *  so the page reads its people again. */
    onSwitched?: () => void;
    /** Bumped by the page's «Turn on» under a test phone: open the section
     *  and turn on an update place, Google when its account is connected,
     *  else GitHub when that one is, else Google (its sheet opens). */
    turnOnUpdates?: number;
}

/** What a row is doing now, beyond what the ledger says. */
type Phase =
    | { k: 'idle' }
    | { k: 'running' }
    | { k: 'stopping' }
    | { k: 'failed'; op: 'on' | 'off'; error: unknown }
    | { k: 'billing'; what: string[]; repo?: string; owner?: string };

type Open =
    | { k: 'cloudflare'; then?: AddonKind }
    | { k: 'google'; then?: AddonKind }
    | { k: 'github'; then?: AddonKind; newKey?: boolean }
    | { k: 'code'; code: string; wrapped: boolean; plain?: string; notice?: CodeNotice };

/** After a switch to the standby: whether people's apps were told. */
interface CodeNotice {
    /** 'no': the note naming the standby did not go out (or there was no
     *  working update route to carry it). 'maybe': the GitHub write may
     *  or may not have gone through. null: apps were told. */
    notTold: 'no' | 'maybe' | null;
    /** The wizard's own words, shown raw. */
    warnings: string[];
}

/**
 * Were people's apps told about a switch to the standby?
 *
 * `priorMirrors`: refresh addresses in the pack before the switch, that
 * is in the files people hold; null when not known. It comes from the
 * answer itself (`priorMirrorsOf`), the fact the wizard decides from
 * (relay_identity.rs, `prior_pack_had_refresh_addresses`); an older app
 * does not send it, and "not known" then says "could not confirm".
 *
 * With refresh addresses, `refresh_note_published` says whether enough
 * of them took the new pack: those people were told, whatever the
 * GitHub note did. With none, only the GitHub note can tell them, and
 * `refresh_note_published` then means only that the note was signed
 * (shapes.md §2, REV2-10): `note_outcome` says whether it was written.
 * An older app (no `note_outcome`) keeps the earlier rule. When the
 * answer itself says the note is not surely written, silence is the
 * costly side (the publisher may not send the code), so a failed read or
 * a word this build does not know says "could not confirm" (R5).
 */
export function standbyNotTold(
    r: Pick<StandbyPromoteResult, 'refresh_note_published' | 'note_outcome'>,
    priorMirrors: number | null,
): 'no' | 'maybe' | null {
    const before = r.refresh_note_published === false ? 'no' : null;
    if (r.note_outcome == null || (priorMirrors != null && priorMirrors > 0)) return before;
    // Cannot tell whether people's files name refresh addresses: with
    // some, `before` is the answer; with none, only `written` told them.
    if (priorMirrors == null) return r.note_outcome === 'written' ? before : before ?? 'maybe';
    switch (r.note_outcome) {
        case 'written':
            return null;
        // The switch writes the note once more afterwards, and this
        // build folds that write into the outcome (STANDBY-SECOND-WRITE):
        // not_written means neither write carried it.
        case 'unconfirmed':
            return 'maybe';
        case 'not_written':
        // '' is no GitHub switch on: with no refresh address either,
        // nothing could tell anyone.
        case '':
        case 'not_signed':
            return 'no';
        default:
            return before ?? 'maybe';
    }
}

/** The refresh addresses before the switch as `standbyNotTold` reads
 *  them: 1 for some, 0 for none, null when the answer does not say. */
export function priorMirrorsOf(r: Pick<StandbyPromoteResult, 'prior_pack_had_refresh_addresses'>): number | null {
    const v = r.prior_pack_had_refresh_addresses;
    return v === true ? 1 : v === false ? 0 : null;
}

export function AddonsSection({
    t,
    operatorId,
    variant = 'relay',
    accounts: given,
    onNewFiles,
    everyoneFile = false,
    people = 0,
    onRelayChanged,
    onRows,
    onSwitched,
    turnOnUpdates = 0,
}: AddonsSectionProps) {
    const [rows, setRows] = useState<AddonRow[]>([]);
    const [generation, setGeneration] = useState(0);
    const reload = useCallback(() => setGeneration((g) => g + 1), []);
    const read = useAccounts(given == null);
    const accounts = given ?? read.accounts;
    const [phases, setPhases] = useState<Partial<Record<AddonKind, Phase>>>({});
    const [open, setOpen] = useState<Open | null>(null);
    const confirm = useConfirm();
    const code = useRun();

    // An extra chosen in the build wizard that did not turn on: one line
    // with «Try again» here, never a failed relay (wizardAddons.ts).
    useEffect(() => {
        if (operatorId == null) return;
        const failed = failedAddons(operatorId);
        const kinds = Object.keys(failed) as AddonKind[];
        if (kinds.length === 0) return;
        setPhases((all) => {
            const next = { ...all };
            for (const k of kinds) if (next[k] == null) next[k] = { k: 'failed', op: 'on', error: failed[k] };
            return next;
        });
    }, [operatorId]);

    useEffect(() => {
        let gone = false;
        if (operatorId == null) {
            setRows([]);
            return;
        }
        // A shell that predates the ledger, or a relay that went: all
        // off. Never an error on a section about extras.
        Addons.list(operatorId)
            .then((r) => {
                if (gone) return;
                const list = Array.isArray(r) ? r : [];
                setRows(list);
                onRows?.(list);
            })
            .catch(() => {
                if (!gone) setRows([]);
            });
        return () => {
            gone = true;
        };
    }, [operatorId, generation]);

    // The app-open pass wrote a note: the rows say how, so read them
    // again rather than show the state from before the pass (S-13).
    useEffect(() => onNotesWritten(reload), [reload]);

    // A Cloudflare door that waits for the relay's first person: ask
    // once per visit whether it can open now (someone may have been
    // added since; the shell only asks the relay when this phone knows
    // of someone on it). Quiet: the row keeps its one line either way.
    const doorAsked = useRef(false);
    const cdnWaits = waitsForPerson(liveRow(rows, 'cdn'));
    useEffect(() => {
        if (operatorId == null || !cdnWaits || doorAsked.current) return;
        doorAsked.current = true;
        Addons.cdnPosture({ operator_id: operatorId, test: true })
            .then((p) => {
                if (p && p.door_waits === false) reload();
            })
            .catch(() => {});
    }, [operatorId, cdnWaits, reload]);

    const setPhase = (kind: AddonKind, p: Phase) => setPhases((all) => ({ ...all, [kind]: p }));

    /** Turn one on with what is connected now (`acc`, since a sheet may
     *  have just connected the account). */
    const turnOn = async (kind: AddonKind, acc: AccountsState = accounts) => {
        if (operatorId == null) return;
        const need = addonNeed(kind, acc);
        if (need !== 'ready') {
            setOpen({ k: need, then: kind });
            return;
        }
        setPhase(kind, { k: 'running' });
        clearAddonFailure(operatorId, kind);
        try {
            await runAddon(kind, operatorId, acc);
            setPhase(kind, { k: 'idle' });
        } catch (e) {
            setPhase(kind, { k: 'failed', op: 'on', error: e });
            // The key went (a restore, another phone): connect again.
            const code = classifyAddonError(e);
            if (code === 'E_CDN_NO_TOKEN') {
                read.reload();
                setOpen({ k: 'cloudflare', then: kind });
            } else if (code === 'E_GOOGLE_NO_ACCOUNT') {
                read.reload();
                setOpen({ k: 'google', then: 'google' });
            } else if (code === 'E_GITHUB_NO_ACCOUNT') {
                read.reload();
                setOpen({ k: 'github', then: 'gittag' });
            } else if (code === 'E_GITTAG_REFUSED') {
                // The kept key cannot do it (a permission, expired,
                // revoked): the row names what, and the sheet takes a new one.
                read.reload();
                setOpen({ k: 'github', then: 'gittag', newKey: true });
            }
        }
        reload();
        onSwitched?.();
    };

    const turnOff = async (kind: AddonKind, ask: boolean) => {
        const row = liveRow(rows, kind);
        const copy = ADDON_COPY.find((c) => c.kind === kind)!;
        if (!row) return;
        if (ask) {
            const yes = await confirm.ask({
                title: t('pub.addons.off.title').replace('{name}', t(copy.titleKey)),
                body: copy.offKey ? t(copy.offKey) : null,
                confirmLabel: t('pub.addons.off.go'),
                cancelLabel: t('pub.addons.cancel'),
                danger: true,
            });
            if (!yes) return;
        }
        setPhase(kind, { k: 'stopping' });
        try {
            const r: AddonRemoveReport = await Addons.remove(row.id);
            // What stays: what still bills, and a GitHub repository the
            // publisher may delete themselves.
            const billing = [...(r.still_billing ?? []), ...(r.by_hand ?? []).filter((w) => w === 'github_repository')];
            const repo = typeof row.detail?.repo === 'string' ? (row.detail.repo as string) : '';
            const owner = typeof row.detail?.owner === 'string' ? (row.detail.owner as string) : '';
            if (!r.removed) setPhase(kind, { k: 'failed', op: 'off', error: '' });
            else setPhase(kind, billing.length > 0 ? { k: 'billing', what: billing, repo, owner } : { k: 'idle' });
        } catch (e) {
            setPhase(kind, { k: 'failed', op: 'off', error: e });
        }
        reload();
        onSwitched?.();
    };

    const retry = (kind: AddonKind) => {
        const p = phases[kind];
        const row = liveRow(rows, kind);
        if ((p?.k === 'failed' && p.op === 'off') || row?.state === 'removing') void turnOff(kind, false);
        else void turnOn(kind);
    };

    const showCode = async () => {
        if (operatorId == null) return;
        const r = await code.run(() => Addons.standbyKey({ operator_id: operatorId }));
        if (r) setOpen({ k: 'code', code: r.key, wrapped: r.form === 'wrapped', plain: r.plain_key });
    };
    const switchToStandby = async () => {
        if (operatorId == null) return;
        const yes = await confirm.ask({
            title: t('pub.addons.standby.switch.title'),
            body: t('pub.addons.standby.switch.body'),
            confirmLabel: t('pub.addons.standby.switch.go'),
            cancelLabel: t('pub.addons.cancel'),
        });
        if (!yes) return;
        // Whether the files people hold name refresh addresses comes with
        // the answer (S3): no read before the switch.
        const r = await code.run(async () => Addons.standbyPromote({ operator_id: operatorId }));
        reload();
        // F12: the Server fold and the file time come from the page.
        if (r) onRelayChanged?.();
        // What the switch could not tell apps is said on the code sheet,
        // not thrown away (S-17).
        if (r)
            setOpen({
                k: 'code',
                code: r.key,
                wrapped: r.key_form === 'wrapped',
                plain: r.plain_key,
                notice: { notTold: standbyNotTold(r, priorMirrorsOf(r)), warnings: r.warnings ?? [] },
            });
    };

    const standby = liveRow(rows, 'standby');
    const promoted = rows.some((r) => r.kind === 'standby' && r.state === 'promoted');
    const cdn = liveRow(rows, 'cdn');
    const nameHidden = cdn?.state === 'ready' && cdn.detail?.name_hidden === true;
    // The people added one by one get the note updates; the file for
    // everyone never does. Said once, in the fold, while a note switch is
    // on or turning on (it was a line on each note row before CALM-TEXT).
    const notEveryone =
        everyoneFile && NOTE_KINDS.some((k) => liveRow(rows, k) != null || phases[k]?.k === 'running');
    // The raw text of a failed row, after its title: data for whoever
    // helps, in the section's one fold (the row draws its line only).
    const raws = ADDON_COPY.flatMap((c) => {
        const p = phases[c.kind];
        if (p?.k !== 'failed') return [];
        const raw = addonErrorText(t, p.error).detail;
        return raw ? [{ kind: c.kind, title: t(c.titleKey), raw }] : [];
    });
    // The helper's code word for an empty note, as data (NoteCarries).
    const signCodes = NOTE_KINDS.flatMap((k) => {
        const row = liveRow(rows, k);
        const p = phases[k] ?? { k: 'idle' };
        if (row?.state !== 'ready' || p.k === 'running' || p.k === 'stopping' || p.k === 'failed') return [];
        const word = noteCarriesOf(k, row.detail as NotesDetail)?.signCode;
        return word ? [{ kind: k, word }] : [];
    });
    // A failed «Show the code» or switch: its line is on the Standby
    // address row, its raw text here with the others.
    const codeRaw = code.error != null ? addonErrorText(t, code.error).detail : '';
    const details = nameHidden || notEveryone || raws.length > 0 || signCodes.length > 0 || !!codeRaw;

    // At rest: no row on, nothing running or failed, not on the standby
    // address. The section then holds only five offers and is one closed
    // drawer (CALM-TEXT 2, keep A). In every other state it is drawn open,
    // and once open in a visit it stays open until the page is left.
    const atRest =
        ADDON_COPY.every((c) => liveRow(rows, c.kind) == null && (phases[c.kind]?.k ?? 'idle') === 'idle') && !promoted;
    const [opened, setOpened] = useState(false);
    useEffect(() => {
        if (!atRest) setOpened(true);
    }, [atRest]);

    // The page's «Turn on» under a test phone (FT walk 2026-12-14,
    // finding a): bring the section into view and turn on an update
    // place, unless one is on or turning on already.
    const sectionRef = useRef<HTMLElement | null>(null);
    const askedUpdates = useRef(turnOnUpdates);
    useEffect(() => {
        if (turnOnUpdates === askedUpdates.current) return;
        askedUpdates.current = turnOnUpdates;
        setOpened(true);
        sectionRef.current?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
        const kinds: AddonKind[] = ['google', 'gittag'];
        if (kinds.some((k) => liveRow(rows, k) != null || phases[k]?.k === 'running')) return;
        const kind: AddonKind = accounts.google.connected ? 'google' : accounts.github?.connected === true ? 'gittag' : 'google';
        void turnOn(kind);
        // Only a new press acts; the rest is read as it is then.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [turnOnUpdates]);

    // The two standby buttons and a failed press's line sit on the
    // Standby address row (L7), under the same conditions as before.
    const standbyActions =
        standby?.state === 'ready' || promoted || code.error != null ? (
            <div data-testid="standby-actions" style={{ display: 'grid', gap: 6, justifyItems: 'start' }}>
                {(standby?.state === 'ready' || promoted) && (
                    <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                        {standby?.state === 'ready' && (
                            <Button size="sm" variant="secondary" onClick={() => void switchToStandby()} disabled={code.busy} dataButton="standby-switch">
                                {t('pub.addons.standby.switch')}
                            </Button>
                        )}
                        <Button size="sm" variant="ghost" onClick={() => void showCode()} disabled={code.busy} dataButton="standby-show-key">
                            {t('pub.addons.standby.key.show')}
                        </Button>
                    </div>
                )}
                {code.error != null && <ErrorNote t={t} error={code.error} noFold />}
            </div>
        ) : null;

    const afterConnect = (kind: AddonKind | undefined, acc: AccountsState) => {
        setOpen(null);
        read.reload();
        if (kind) void turnOn(kind, acc);
    };

    const body = (
        <>
            {ADDON_COPY.map((c, i) => (
                <ProtectRow
                    key={c.kind}
                    t={t}
                    copy={c}
                    row={liveRow(rows, c.kind)}
                    phase={phases[c.kind] ?? { k: 'idle' }}
                    needsStandby={c.kind === 'dnsnote' && !standby && !promoted}
                    everyoneFile={everyoneFile}
                    people={people}
                    onNewFiles={onNewFiles}
                    onFixKey={(acct) => setOpen(acct === 'github' ? { k: 'github', newKey: true } : { k: 'cloudflare' })}
                    first={i === 0}
                    disabled={operatorId == null}
                    onToggle={(on) => void (on ? turnOn(c.kind) : turnOff(c.kind, true))}
                    onRetry={() => retry(c.kind)}
                    actions={c.kind === 'standby' ? standbyActions : null}
                    inUse={c.kind === 'standby' && promoted && !standby}
                />
            ))}
            {details && (
                <div data-testid="addons-details" style={{ borderTop: '1px solid var(--line)', padding: '10px 0' }}>
                    <WhatIsThis label={t('ui.details')} dataButton="addons-details">
                        <div style={{ display: 'grid', gap: 10, paddingTop: 6 }}>
                            {notEveryone && (
                                <p data-testid="addons-not-everyone" style={MUTED}>
                                    {t('pub.addons.notes.not_everyone')}
                                </p>
                            )}
                            {codeRaw && (
                                <div data-testid="standby-code-raw" style={MONO} dir="ltr">
                                    {codeRaw}
                                </div>
                            )}
                            {nameHidden && (
                                <p data-testid="cdn-name-hidden" style={MUTED}>
                                    {t('pub.addons.cdn.name_hidden')}
                                </p>
                            )}
                            {raws.map((r) => (
                                <div key={r.kind} data-testid={`addon-${r.kind}-raw`} style={{ display: 'grid', gap: 2 }}>
                                    <span style={{ ...MUTED, fontWeight: 600 }}>{r.title}</span>
                                    <div style={MONO} dir="ltr">
                                        {r.raw}
                                    </div>
                                </div>
                            ))}
                            {signCodes.map((c) => (
                                <span
                                    key={c.kind}
                                    data-testid={`addon-${c.kind}-sign-code`}
                                    dir="ltr"
                                    style={{ ...MONO, fontSize: 12, color: 'var(--muted)', justifySelf: 'start' }}
                                >
                                    {c.word}
                                </span>
                            ))}
                        </div>
                    </WhatIsThis>
                </div>
            )}
        </>
    );

    return (
        <section ref={sectionRef} data-testid={`addons-${variant}`} style={{ width: '100%', textAlign: 'start', display: 'grid', gap: 8 }}>
            {/* One card holds the rows in both states, so a switch keeps
                its focus when the first one turns on (review CR-7): at rest
                the card's header is the drawer, otherwise the title sits
                above the card and the rows are always drawn. */}
            {atRest ? null : <h2 style={H2}>{t('pub.addons.title')}</h2>}
            <div
                data-addons-card={atRest ? 'drawer' : 'open'}
                style={{
                    width: '100%',
                    background: 'var(--surface)',
                    border: '1px solid var(--line-soft)',
                    borderRadius: 'var(--r-card)',
                    padding: '0 16px',
                }}
            >
                {atRest ? (
                    <button
                        type="button"
                        aria-expanded={opened}
                        data-button="addons-drawer"
                        onClick={() => setOpened(!opened)}
                        style={DRAWER}
                    >
                        <span style={DRAWER_TITLE}>{t('pub.addons.title')}</span>
                        <span
                            aria-hidden
                            style={{
                                display: 'inline-flex',
                                color: 'var(--muted)',
                                transition: 'transform var(--t-fast)',
                                transform: opened ? 'rotate(180deg)' : 'none',
                            }}
                        >
                            <Icon name="chevronDown" size={20} />
                        </span>
                    </button>
                ) : null}
                {(!atRest || opened) && (
                    <div
                        data-testid="addons-rows"
                        style={atRest ? { borderTop: '1px solid var(--line)', paddingBottom: 16 } : undefined}
                    >
                        {body}
                    </div>
                )}
            </div>

            {open?.k === 'cloudflare' && (
                <CloudflareSheet
                    t={t}
                    zone={accounts.cloudflare.connected ? accounts.cloudflare.zone : null}
                    extra={accounts.cloudflare.extra}
                    onClose={() => setOpen(null)}
                    onConnected={(zone) => {
                        const acc = { ...accounts, cloudflare: { connected: true, zone } };
                        afterConnect(open.then, acc);
                    }}
                />
            )}
            {open?.k === 'google' && (
                <GoogleSheet
                    t={t}
                    google={accounts.google}
                    onClose={() => setOpen(null)}
                    onConnected={() => afterConnect(open.then, { ...accounts, google: { ...accounts.google, connected: true } })}
                />
            )}
            {open?.k === 'github' && (
                <GithubSheet
                    t={t}
                    github={accounts.github}
                    newKey={open.newKey}
                    onClose={() => setOpen(null)}
                    onConnected={(login) =>
                        afterConnect(open.then, { ...accounts, github: { connected: true, login } })
                    }
                />
            )}
            {open?.k === 'code' && (
                <CodeSheet t={t} code={open.code} wrapped={open.wrapped} plain={open.plain} notice={open.notice} onClose={() => setOpen(null)} />
            )}
            {confirm.node}
        </section>
    );
}

function ProtectRow({
    t,
    copy,
    row,
    phase,
    first,
    disabled,
    onToggle,
    onRetry,
    onNewFiles,
    needsStandby = false,
    everyoneFile = false,
    people = 0,
    onFixKey,
    actions = null,
    inUse = false,
}: {
    t: (key: string) => string;
    copy: AddonCopy;
    onNewFiles?: () => void;
    /** The DNS switch carries only the standby address: none is held. */
    needsStandby?: boolean;
    /** The relay has a file for everyone (notes never reach it). */
    everyoneFile?: boolean;
    /** The people on the relay, for the count line; 0 when not known. */
    people?: number;
    /** Open the account's sheet to take a new key. */
    onFixKey?: (account: 'github' | 'cloudflare') => void;
    row: AddonRow | null;
    phase: Phase;
    first: boolean;
    disabled: boolean;
    onToggle: (on: boolean) => void;
    onRetry: () => void;
    /** Buttons that belong to this row (the standby's two, L7). */
    actions?: React.ReactNode;
    /** The relay now runs on this row's address (the standby, promoted). */
    inUse?: boolean;
}) {
    const titleId = `addon-${copy.kind}-title`;
    const busy = phase.k === 'running' || phase.k === 'stopping';
    // F8: the relay runs on the promoted standby's address: the switch
    // stays on, and cannot be turned off from here.
    const checked = phase.k === 'running' || (phase.k !== 'stopping' && (row != null || inUse));
    // The same words on or off: the cost never loses its "+ VAT".
    const cost = t(copy.costKey);
    // Rows that cost money keep their cost on the «On» line too; a free
    // row that is on does not say "Free".
    const paid = copy.kind === 'standby' || copy.kind === 'cdn';
    const { isRTL } = useDensity();
    const isNote = NOTE_KINDS.includes(copy.kind);
    // People had files when the switch went on: they need new ones. Read
    // from the row, so the line comes back on the next visit too.
    const before = Number(row?.detail?.people_before ?? 0);
    const newFiles = isNote && row?.state === 'ready' && before > 0;
    // One line for the people who need a file (CALM-TEXT): with `newFiles`
    // it carries the number of the helper the address sheet uses, and
    // NoteCarries does not draw its own.
    const behind = isNote && row?.state === 'ready' ? (noteCarriesOf(copy.kind, row.detail as NotesDetail)?.behind ?? 0) : 0;
    const locale = /[؀-ۿ]/.test(t('pub.addons.title')) ? 'fa' : 'en';
    // A refused GitHub write names what GitHub said.
    const failLine = phase.k === 'failed' && copy.kind === 'gittag' ? gittagRefusalLine(t, phase.error, isRTL) : undefined;
    // The standby is the one extra Daal rents: an unfinished or failed
    // step with no code of its own may have left an address that costs
    // money (finding SH-2).
    const isStandby = copy.kind === 'standby';
    const failedGeneric = phase.k === 'failed' && (!phase.error || addonErrorText(t, phase.error).generic);
    const standbyFailLine =
        isStandby && phase.k === 'failed' && failedGeneric
            ? t(phase.op === 'off' ? 'pub.addons.standby.unfinished.off' : 'pub.addons.standby.unfinished.on')
            : undefined;
    const state =
        phase.k === 'idle' || phase.k === 'billing' ? (row ? row.state : 'off') : phase.k;
    // The «On» line: on and idle. The cost then sits on it (paid rows),
    // not on a line of its own under the title.
    const onLine = !busy && phase.k !== 'failed' && row?.state === 'ready' && !waitsForPerson(row);
    // What follows «On» is a problem (review OE2-15): no green tick then.
    const onProblem =
        onLine &&
        ((copy.kind === 'dnsnote' && needsStandby) || (isNote && noteInlineProblem(copy.kind, row.detail as NotesDetail)));

    return (
        <div
            data-testid={`addon-${copy.kind}`}
            data-state={state}
            role="group"
            aria-labelledby={titleId}
            style={{ display: 'grid', gap: 6, padding: '14px 0', borderTop: first ? 'none' : '1px solid var(--line)' }}
        >
            <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
                <span style={{ flex: 1, minWidth: 0, display: 'grid', gap: 2 }}>
                    <span id={titleId} style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)' }}>
                        {t(copy.titleKey)}
                    </span>
                    {!onLine && (
                        <span data-testid={`addon-${copy.kind}-cost`} style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.5 }}>
                            {cost}
                        </span>
                    )}
                </span>
                <Toggle
                    checked={checked}
                    onChange={onToggle}
                    disabled={disabled || busy || (inUse && row == null)}
                    ariaLabel={t(copy.titleKey)}
                    dataButton={`addon-${copy.kind}-toggle`}
                />
            </div>

            {busy && (
                <div data-testid={`addon-${copy.kind}-status`} style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    <StateIcon state="busy" size={16} />
                    <span style={MUTED}>{t(phase.k === 'running' ? 'pub.addons.state.running' : 'pub.addons.state.stopping')}</span>
                </div>
            )}

            {onLine && (
                <div data-testid={`addon-${copy.kind}-status`} style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    {!onProblem && <StateIcon state="ok" size={16} />}
                    <span style={{ ...MUTED, color: onProblem ? 'var(--fg)' : 'var(--green)', fontWeight: 600 }}>
                        {t('pub.addons.state.on')}
                    </span>
                    {/* «On · €3 a month + VAT», «On · Updated 2 hours ago»,
                        «On · Last update empty»: one line. */}
                    {paid && (
                        <span style={MUTED}>
                            {' · '}
                            <span data-testid={`addon-${copy.kind}-cost`}>{cost}</span>
                        </span>
                    )}
                    {copy.kind === 'dnsnote' && needsStandby ? (
                        <span data-testid={`addon-${copy.kind}-needs-standby`} style={{ ...MUTED, color: 'var(--amber)' }}>
                            {' · '}
                            {t('pub.addons.needs.standby')}
                        </span>
                    ) : (
                        isNote && <NoteStatus t={t} kind={copy.kind} detail={row.detail as NotesDetail} part="inline" />
                    )}
                </div>
            )}

            {/* The relay runs on the standby address: its state, where «On»
                would be (review OE2-16). */}
            {inUse && !busy && phase.k !== 'failed' && row == null && (
                <div data-testid={`addon-${copy.kind}-status`} data-in-use="true">
                    <span style={{ ...MUTED, color: 'var(--fg)', fontWeight: 600 }}>{t('pub.addons.standby.in_use')}</span>
                </div>
            )}

            {/* A note switch writes by itself: a refused key says so here,
                with its button; anything else is on the «On» line. */}
            {!busy && phase.k !== 'failed' && row?.state === 'ready' && isNote && (
                <NoteStatus t={t} kind={copy.kind} detail={row.detail as NotesDetail} onFix={onFixKey} part="block" />
            )}
            {!busy && phase.k !== 'failed' && row?.state === 'ready' && isNote && (
                <NoteCarries t={t} kind={copy.kind} detail={row.detail as NotesDetail} hideBehind={newFiles} people={people} />
            )}

            {!busy && phase.k !== 'failed' && newFiles && (
                <div data-testid={`addon-${copy.kind}-new-files`} style={{ display: 'grid', gap: 6, justifyItems: 'start' }}>
                    <p data-testid={`addon-${copy.kind}-behind`} style={{ ...MUTED, color: 'var(--amber)' }}>
                        {behindLine(t, locale, before, behind, people)}
                    </p>
                    {onNewFiles && !everyoneFile && (
                        <Button size="sm" variant="secondary" onClick={onNewFiles} dataButton={`addon-${copy.kind}-new-files`}>
                            {t('pub.refile.menu')}
                        </Button>
                    )}
                    {/* A relay with a file for everyone has no button here:
                        the step is the menu of each person (review PV-02),
                        and the count says enough (lead ruling B). */}
                </div>
            )}

            {/* Set up and signed; the relay's door opens with the first
                person (addon_cdn.rs `door_waits`). Not a failure. */}
            {!busy && phase.k !== 'failed' && waitsForPerson(row) && (
                <p data-testid={`addon-${copy.kind}-waits`} style={MUTED}>
                    {t('pub.addons.cdn.waits_person')}
                </p>
            )}

            {phase.k === 'billing' &&
                phase.what.map((w) =>
                    w === 'github_repository' ? (
                        // Nothing is wrong: the repository is the publisher's
                        // to delete. Named on this screen only, never logged.
                        // Daal's key may not delete it (no delete_repo
                        // permission, and none is asked for): the button
                        // opens the repository's settings on github.com,
                        // where "Delete this repository" is at the bottom.
                        <div key={w} style={{ display: 'grid', gap: 4, justifyItems: 'start' }}>
                            <p data-testid={`addon-${copy.kind}-billing`} style={MUTED}>
                                {t('pub.addons.gittag.repo_left').replace('{name}', phase.repo || '…')}
                            </p>
                            {repoSettingsUrl(phase.owner, phase.repo) && (
                                <Button
                                    size="sm"
                                    variant="link"
                                    leading="external"
                                    dataButton={`addon-${copy.kind}-repo-delete`}
                                    onClick={() => void openExternal(repoSettingsUrl(phase.owner, phase.repo)!)}
                                >
                                    {t('pub.addons.gittag.repo_delete')}
                                </Button>
                            )}
                        </div>
                    ) : (
                        <p key={w} data-testid={`addon-${copy.kind}-billing`} style={{ ...MUTED, color: 'var(--amber)' }}>
                            {t(w === 'domain' ? 'pub.addons.billing.domain' : 'pub.addons.billing.address')}
                        </p>
                    ),
                )}

            {/* An unfinished step found on a later visit. In the billing
                state the amber line above says it: only «Try again». */}
            {!busy && phase.k !== 'failed' && (row?.state === 'building' || row?.state === 'removing') && (
                <Failed
                    t={t}
                    line={
                        phase.k === 'billing'
                            ? undefined
                            : isStandby
                              ? t(row.state === 'removing' ? 'pub.addons.standby.unfinished.off' : 'pub.addons.standby.unfinished.on')
                              : t(`pub.addons.state.${row.state}`)
                    }
                    buttonOnly={phase.k === 'billing'}
                    onRetry={onRetry}
                    kind={copy.kind}
                />
            )}

            {phase.k === 'failed' && (
                <Failed
                    t={t}
                    error={phase.error}
                    line={failLine ?? standbyFailLine ?? (phase.error ? undefined : t('pub.addons.state.removing'))}
                    onRetry={onRetry}
                    kind={copy.kind}
                />
            )}

            {actions}
        </div>
    );
}

/** The settings page of the relay's GitHub repository, where it can be
 *  deleted; null without both names, or with a name GitHub would never
 *  give (so nothing else is ever opened). */
export function repoSettingsUrl(owner?: string, repo?: string): string | null {
    const ok = (s?: string) => typeof s === 'string' && /^[A-Za-z0-9._-]{1,100}$/.test(s) && s !== '.' && s !== '..';
    if (!ok(owner) || !ok(repo)) return null;
    return `https://github.com/${owner}/${repo}/settings`;
}

/** The last write's code words that retrying never fixes: the person
 *  must act. These are the words the wizard keeps on the row (the
 *  helper's own, or a lower-cased wizard code: shapes-1B.md §1), never a
 *  wizard error code like E_GITTAG_REFUSED, which is never on a row
 *  (review S-6). `key`: the sentence; `fix`: the sheet that takes a new
 *  key, or none when a new key does not help. */
export const NOTE_ACT_CODES: Record<string, { key: string; fix?: 'github' | 'cloudflare' }> = {
    // GitHub: the kept key cannot do it. A new key fixes it.
    invalid_token: { key: 'pub.addons.err.E_GITTAG_REFUSED', fix: 'github' },
    missing_permission: { key: 'pub.addons.err.E_GITTAG_REFUSED', fix: 'github' },
    repo_unseen: { key: 'pub.addons.err.E_GITTAG_REFUSED', fix: 'github' },
    other_account: { key: 'pub.addons.err.E_GITTAG_REFUSED', fix: 'github' },
    e_github_no_account: { key: 'pub.addons.err.E_GITHUB_NO_ACCOUNT', fix: 'github' },
    // GitHub: the repository itself. A new key does not help.
    repo_private: { key: 'pub.addons.gittag.err.repo_private' },
    repo_archived: { key: 'pub.addons.gittag.err.repo_archived' },
    repo_not_ours: { key: 'pub.addons.gittag.err.repo_not_ours' },
    // Cloudflare: the key or the domain.
    not_authorised: { key: 'pub.addons.err.E_DNSNOTE_REFUSED', fix: 'cloudflare' },
    zone_not_found: { key: 'pub.addons.err.E_DNSNOTE_REFUSED', fix: 'cloudflare' },
    name_taken: { key: 'pub.addons.err.E_DNSNOTE_REFUSED', fix: 'cloudflare' },
    e_cdn_no_token: { key: 'pub.addons.err.E_CDN_NO_TOKEN', fix: 'cloudflare' },
    // The bundled helper has no note verb: only an app update helps.
    helper_too_old: { key: 'pub.addons.err.E_DEPLOY_TOO_OLD' },
};

/** The line for a refused GitHub write: what GitHub said is missing, or
 *  that it does not accept the key; undefined for anything else. */
export function gittagRefusalLine(t: (k: string) => string, e: unknown, rtl: boolean): string | undefined {
    const msg = typeof e === 'string' ? e : e instanceof Error ? e.message : '';
    const m = /^E_GITTAG_REFUSED:\s*([a-z_]+)(?::\s*(.*))?/.exec(msg);
    if (!m) return undefined;
    if (m[1] === 'invalid_token') return t('pub.accounts.github.verdict.invalid');
    if (m[1] !== 'missing_permission') return undefined;
    const names = (m[2] ?? '').split(',').map((x) => x.trim()).filter(Boolean);
    const list = githubPermissionList(t, names, rtl) || t('pub.accounts.cf.perm.some');
    return t('pub.accounts.github.verdict.missing_permission').replace('{list}', list);
}

/** The words for a refused key on the row, where the button under the
 *  line is the step (CALM-TEXT 2): the line does not say it again. */
const NOTE_REFUSED_SHORT: Record<string, string> = {
    'pub.addons.err.E_GITTAG_REFUSED': 'pub.addons.gittag.refused',
    'pub.addons.err.E_DNSNOTE_REFUSED': 'pub.addons.dnsnote.refused',
};

/** On the «On» line (`part="inline"`): «· Updated 2 hours ago», or what
 *  is wrong with the last update in its place: «· Last update not sent»
 *  when the last try did not go through for a reason that may pass,
 *  «· Last update empty» / «· Last update incomplete» for a GitHub note
 *  that did not carry the relay's file. On a line of its own
 *  (`part="block"`): a refused key, or an account that is gone, will
 *  never pass by itself: that says what is wrong, in amber, with a way to
 *  give a new key. */
export function NoteStatus({
    t,
    kind,
    detail,
    onFix,
    part,
}: {
    t: (k: string) => string;
    kind: AddonKind;
    detail: NotesDetail | undefined;
    onFix?: (account: 'github' | 'cloudflare') => void;
    /** inline: the fragment on the «On» line; block: a refused key. */
    part: 'inline' | 'block';
}) {
    // The reader's words follow the catalogue `t` reads (as money() does).
    const locale = /[؀-ۿ]/.test(t('pub.addons.title')) ? 'fa' : 'en';
    const ok = Number(detail?.last_ok_at_unix ?? 0);
    const code = String(detail?.last_error ?? '').toLowerCase();
    const failed = noteWriteFailed(detail);
    if (!failed && ok <= 0) return null;
    const act = failed ? NOTE_ACT_CODES[code] : undefined;
    if (part === 'inline') {
        if (act) return null;
        if (failed) {
            return (
                <span data-testid={`addon-${kind}-note`} data-note="retry" style={MUTED}>
                    {' · '}
                    {t(`pub.addons.${kind}.retry`)}
                </span>
            );
        }
        // A GitHub note that did not carry the relay's file says so in
        // place of the time (an update that carried nothing helps nobody).
        const st = noteCarriesOf(kind, detail);
        const wrongKey = st?.lineKey ?? (st?.carries === 'key_only' ? 'pub.addons.gittag.key_only' : null);
        if (wrongKey) {
            return (
                <span data-testid={`addon-${kind}-note`} data-note={st?.carries} style={{ ...MUTED, color: 'var(--amber)' }}>
                    {' · '}
                    {t(wrongKey)}
                </span>
            );
        }
        return (
            <span data-testid={`addon-${kind}-note`} data-note="updated" style={MUTED}>
                {' · '}
                {t(`pub.addons.${kind}.updated`).replace('{when}', formatAgo(locale, Date.now() - ok * 1000))}
            </span>
        );
    }
    if (!act) return null;
    const fix = act.fix;
    const withButton = !!(onFix && fix);
    const key = withButton ? (NOTE_REFUSED_SHORT[act.key] ?? act.key) : act.key;
    return (
        <div data-testid={`addon-${kind}-note`} data-note="act" data-code={code} style={{ display: 'grid', gap: 6, justifyItems: 'start' }}>
            <p style={{ ...MUTED, color: 'var(--amber)' }}>{t(key)}</p>
            {withButton && (
                <Button size="sm" variant="secondary" onClick={() => onFix!(fix!)} dataButton={`addon-${kind}-fix-key`}>
                    {fix === 'github' ? t('pub.accounts.github.new_key') : t('pub.addons.notes.fix')}
                </Button>
            )}
        </div>
    );
}

/** The fragment NoteStatus draws after «On» says something is wrong
 *  («Last update not sent», «Last update empty», «… incomplete»). */
export function noteInlineProblem(kind: AddonKind, detail: NotesDetail | undefined): boolean {
    const ok = Number(detail?.last_ok_at_unix ?? 0);
    const failed = noteWriteFailed(detail);
    if (!failed && ok <= 0) return false;
    if (failed) return NOTE_ACT_CODES[String(detail?.last_error ?? '').toLowerCase()] == null;
    const st = noteCarriesOf(kind, detail);
    return !!(st?.lineKey ?? (st?.carries === 'key_only' ? 'key_only' : null));
}

/** A note older than this reaches no phone, for a row with no week
 *  (an older build): a reader looks only at this week's names and last
 *  week's (specs/update-ladder-v2.md §4.2). A row with its week is
 *  judged by the week: a note of week e is found in weeks e and e+1
 *  only, so 7 to 14 days after the write (review S-18). */
export const GITTAG_NOTE_READABLE_SECONDS = 14 * 24 * 60 * 60;

/** What the last note that went through carries, read from the row
 *  (specs/update-ladder-v2.md §6.1). A GitHub write has two parts: the
 *  full note (a signed document, or filler) and the micro note in the
 *  tag (the standby key once revealed). The full note is real when it
 *  held a document; when it did not but the tag carries the standby key,
 *  the key still went out and the row says that, not "empty". A DNS note
 *  never holds a document: it is real only once it carries the standby
 *  key. Beside a real note: how many people hold a file too old to open
 *  it (rule B7). Nothing is shown before the first write went through,
 *  nor for a GitHub note too old for a phone to find. */
/** What the last note that went through carries, as data; null when
 *  the row says nothing about it (see NoteCarries). */
export interface NoteCarriesState {
    carries: 'real' | 'key_only' | 'filler';
    /** The filler reason word, '' for a real note. */
    reason: string;
    /** The line's key: only an empty GitHub note has one (CALM-TEXT). */
    lineKey: string | null;
    /** The bundled helper cannot sign at all: only an app update helps. */
    tooOld: boolean;
    /** The next step the row can name truly. */
    nextKey: string | null;
    /** The helper's code word, data for the section fold. */
    signCode: string;
    /** People who hold a file too old to open the note. */
    behind: number;
}

export function noteCarriesOf(kind: AddonKind, detail: NotesDetail | undefined): NoteCarriesState | null {
    const ok = Number(detail?.last_ok_at_unix ?? 0);
    if (ok <= 0) return null;
    // Phones no longer read a note this old, whatever it held. The "Last
    // updated" line above still says when it was written. Both kinds.
    if (!noteReadable(detail, Math.floor(Date.now() / 1000)).readable) return null;
    // The last attempt failed: what the last write that went through
    // carried may name a pack from before a move or a switch, so the row
    // does not claim phones learn the latest file (review S-7). The retry
    // or act line above stands alone.
    if (noteWriteFailed(detail)) return null;
    let real: boolean;
    let carries: 'real' | 'key_only' | 'filler';
    let lineKey: string | null = null;
    let reason = '';
    // The bundled helper cannot sign at all: trying again never helps,
    // only an app update does (rule B5).
    let tooOld = false;
    // The next step the row can name truly (L9, S-22): the signed pack
    // file is gone from this phone, or it does not fit and needs a
    // download address. Shown under a filler line and under key_only.
    let nextKey: string | null = null;
    if (kind === 'gittag') {
        // The last signing failed (an address move whose note could not
        // be signed): the note that went through carries the pack from
        // before, so "this relay's latest file" would be false (REV2-5).
        // The act line above stands alone, as after a failed write.
        if (detail?.carried_document === true && String(detail?.sign_code ?? '') !== '') return null;
        if (detail?.carried_document === true) {
            real = true;
            carries = 'real';
        } else {
            const r = String(detail?.filler_reason ?? '');
            // A row from an older build has no reason: say only that
            // it was filler, never guess why.
            reason = (NOTE_FILLER_REASONS as readonly string[]).includes(r) ? r : 'unknown';
            tooOld = reason === 'sign_failed' && detail?.sign_code === 'helper_too_old';
            // pack_missing is never retried by itself (addon_notes.rs
            // due_for_document): "Daal will try again" would be false.
            const missing = detail?.sign_code === 'pack_missing';
            if (missing) nextKey = 'pub.addons.gittag.pack_missing';
            else if (reason === 'pack_too_big') nextKey = 'pub.addons.gittag.next.pack_too_big';
            if (detail?.revealed === true) {
                real = true;
                carries = 'key_only';
            } else {
                real = false;
                carries = 'filler';
                lineKey =
                    tooOld || (detail?.sign_code === 'pack_missing' && reason === 'sign_failed')
                        ? 'pub.addons.gittag.filler.unknown'
                        : `pub.addons.gittag.filler.${reason}`;
            }
        }
    } else if (kind === 'dnsnote') {
        // A DNS note says nothing on the row: «On · Updated …» is the
        // good state, and a DNS note with nothing to send is normal.
        real = detail?.revealed === true;
        carries = real ? 'real' : 'filler';
    } else {
        return null;
    }
    const behind = real ? Math.max(0, Math.floor(Number(detail?.people_behind ?? 0))) : 0;
    const signCode = reason === 'sign_failed' && detail?.sign_code ? String(detail.sign_code) : '';
    return { carries, reason, lineKey, tooOld, nextKey, signCode, behind };
}

/** «{n} people need a new file.», with the number of the helper the
 *  address sheet uses (noteCover `notePeopleCount`), so the row and the
 *  sheet never differ: exact where the two groups cannot overlap,
 *  otherwise «Up to {n} …». `people` 0 (not known): the bounds of the
 *  two numbers alone. */
export function behindLine(t: (k: string) => string, locale: 'fa' | 'en', before: number, behind: number, people: number): string {
    const b = Math.max(0, Math.floor(before) || 0);
    const h = Math.max(0, Math.floor(behind) || 0);
    let p = notePeopleCount({ before: b, behind: h }, people);
    if (!p) {
        const lo = Math.max(b, h);
        const hi = b + h;
        p = { n: hi, exact: lo >= hi };
    }
    if (p.n === 1) return t('pub.addons.notes.behind.one');
    return t(p.exact ? 'pub.addons.notes.behind' : 'pub.addons.notes.behind.unsure').replace('{n}', num(locale, p.n));
}

/** What the last note that went through carries, read from the row
 *  (specs/update-ladder-v2.md §6.1). A GitHub write has two parts: the
 *  full note (a signed document, or filler) and the micro note in the
 *  tag (the standby key once revealed). What it carried is said on the
 *  «On» line (NoteStatus); here, under it, at most one step (an app too
 *  old, a lost file, a file too big) and the count line: how many people
 *  hold a file too old to open a real note (rule B7), unless the row
 *  draws that count itself (`hideBehind`). The wrapper keeps its data
 *  attributes. Nothing is shown before the first write went through, nor
 *  for a GitHub note too old for a phone to find. The helper's code word
 *  is in the section fold. */
export function NoteCarries({
    t,
    kind,
    detail,
    hideBehind = false,
    people = 0,
}: {
    t: (k: string) => string;
    kind: AddonKind;
    detail: NotesDetail | undefined;
    hideBehind?: boolean;
    /** The people on the relay, for the count line; 0 when not known. */
    people?: number;
}) {
    const st = noteCarriesOf(kind, detail);
    if (!st) return null;
    const { carries, reason, tooOld, nextKey } = st;
    const behind = hideBehind ? 0 : st.behind;
    // The reader's digits follow the catalogue `t` reads (as NoteStatus).
    const locale = /[؀-ۿ]/.test(t('pub.addons.title')) ? 'fa' : 'en';
    return (
        <div
            data-testid={`addon-${kind}-carries`}
            data-carries={carries}
            data-reason={reason || undefined}
            style={{ display: 'grid', gap: 2 }}
        >
            {tooOld && (
                <p data-testid={`addon-${kind}-too-old`} style={{ ...MUTED, color: 'var(--amber)' }}>
                    {t('pub.addons.err.E_DEPLOY_TOO_OLD')}
                </p>
            )}
            {nextKey && (
                <p data-testid={`addon-${kind}-next`} data-next={nextKey} style={{ ...MUTED, color: 'var(--amber)' }}>
                    {t(nextKey)}
                </p>
            )}
            {behind > 0 && (
                <p data-testid={`addon-${kind}-behind`} style={{ ...MUTED, color: 'var(--amber)' }}>
                    {behindLine(t, locale, 0, behind, people)}
                </p>
            )}
        </div>
    );
}

/** One red line and «Try again». The raw text is in the section's one
 *  fold, never in a fold of the row's own. `buttonOnly`: an amber line
 *  above already says what is wrong. */
function Failed({
    t,
    kind,
    error,
    line,
    onRetry,
    buttonOnly = false,
}: {
    t: (k: string) => string;
    kind: AddonKind;
    error?: unknown;
    line?: string;
    onRetry: () => void;
    buttonOnly?: boolean;
}) {
    return (
        <div data-testid={`addon-${kind}-failed`} style={{ display: 'grid', gap: 4, justifyItems: 'start' }}>
            {buttonOnly ? null : line ? (
                <p style={{ ...MUTED, color: 'var(--red)' }}>{line}</p>
            ) : (
                <ErrorNote t={t} error={error} noFold />
            )}
            <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center' }}>
                <Button size="sm" variant="secondary" onClick={onRetry} dataButton={`addon-${kind}-retry`}>
                    {t('pub.addons.try_again')}
                </Button>
            </div>
        </div>
    );
}

/** The standby code: after a switch, or from «Show the code» on the
 *  Standby address row. The title is the step («Send this code to
 *  everyone»). A wrapped code opens only with the person's own file, so
 *  the sheet adds that it may go by SMS or a call.
 *  Beside a wrapped code, one quiet action shows the plain one, with the
 *  plain code's caution: for a person whose phone cannot open the
 *  wrapped form (an older build, or a file not imported yet). */
function CodeSheet({
    t,
    code: shown,
    wrapped: shownWrapped,
    plain,
    notice,
    onClose,
}: {
    t: (k: string) => string;
    code: string;
    wrapped: boolean;
    plain?: string;
    notice?: CodeNotice;
    onClose: () => void;
}) {
    const [copied, setCopied] = useState(false);
    const [showPlain, setShowPlain] = useState(false);
    const usePlain = showPlain && shownWrapped && !!plain;
    const code = usePlain ? plain! : shown;
    const wrapped = shownWrapped && !usePlain;
    const share = async () => {
        const nav = navigator as Navigator & { share?: (d: { text: string }) => Promise<void> };
        if (typeof nav.share === 'function') {
            try {
                await nav.share({ text: code });
                return;
            } catch {
                /* closed, or not allowed: copy instead */
            }
        }
        setCopied(await copyText(code));
    };
    return (
        <Sheet title={t('pub.addons.standby.key.title')} onClose={onClose} width={440}>
            <div data-testid="standby-code-sheet" data-form={wrapped ? 'wrapped' : 'plain'} style={{ display: 'grid', gap: 12 }}>
                <div
                    data-testid="standby-key"
                    dir="ltr"
                    style={{ ...MONO, fontSize: 20, letterSpacing: 1, textAlign: 'center', padding: '12px 0', userSelect: 'all' }}
                >
                    {code}
                </div>
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', justifyContent: 'center' }}>
                    <Button variant="secondary" leading="copy" onClick={async () => setCopied(await copyText(code))} dataButton="standby-key-copy">
                        {copied ? t('pub.addons.copied') : t('pub.addons.copy')}
                    </Button>
                    <Button variant="secondary" leading="share" onClick={() => void share()} dataButton="standby-key-share">
                        {t('pub.addons.share')}
                    </Button>
                </div>
                {/* The title is the step; a wrapped code adds only that SMS
                    or a call is fine. */}
                {wrapped && (
                    <p style={BODY} data-form="wrapped">
                        {t('standby.wrap.body')}
                    </p>
                )}
                <p data-testid="standby-key-where" style={BODY}>
                    {t('pub.addons.standby.key.where')}
                </p>
                {/* Known: apps were not told. In view (floor 3). */}
                {notice?.notTold === 'no' && (
                    <div data-testid="standby-not-told" data-told="no">
                        <p style={{ ...BODY, color: 'var(--amber)' }}>{t('pub.addons.standby.switch.not_told')}</p>
                    </div>
                )}
                {/* A guess (apps may not know) and what the switch could not
                    do, raw, under the sheet's one Details. Raw warnings are
                    kept even when people were told (S-17): refresh
                    addresses added since the last signing may still have
                    refused the pack. */}
                {notice && (notice.notTold === 'maybe' || notice.warnings.length > 0) && (
                    <WhatIsThis label={t('ui.details')} dataButton="standby-warnings-details">
                        <div style={{ display: 'grid', gap: 4 }}>
                            {notice.notTold === 'maybe' && (
                                <p data-testid="standby-not-told" data-told="maybe" style={{ ...MUTED, textAlign: 'start' }}>
                                    {t('pub.addons.standby.switch.maybe_not_told')}
                                </p>
                            )}
                            {notice.warnings.length > 0 && (
                                <div data-testid="standby-warnings" style={{ display: 'grid', gap: 4 }}>
                                    {notice.warnings.map((w, i) => (
                                        <p key={i} dir="ltr" style={{ ...MUTED, textAlign: 'start' }}>
                                            {w}
                                        </p>
                                    ))}
                                </div>
                            )}
                        </div>
                    </WhatIsThis>
                )}
                {wrapped && plain && (
                    <div>
                        <Button
                            size="sm"
                            variant="link"
                            onClick={() => {
                                setCopied(false);
                                setShowPlain(true);
                            }}
                            dataButton="standby-key-plain"
                        >
                            {t('standby.wrap.fallback')}
                        </Button>
                    </div>
                )}
                <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                    <Button onClick={onClose} dataButton="standby-key-close">
                        {t('pub.addons.close')}
                    </Button>
                </div>
            </div>
        </Sheet>
    );
}

/** The drawer's header at rest: the look of a card Disclosure's header. */
const DRAWER: React.CSSProperties = {
    appearance: 'none',
    width: '100%',
    minHeight: 56,
    display: 'flex',
    alignItems: 'center',
    gap: 12,
    padding: '14px 0',
    background: 'transparent',
    border: 0,
    color: 'var(--fg)',
    cursor: 'pointer',
    textAlign: 'start',
};

const DRAWER_TITLE: React.CSSProperties = {
    flex: 1,
    minWidth: 0,
    fontFamily: 'var(--font-display)',
    fontSize: 16,
    fontWeight: 500,
    lineHeight: 1.3,
};

const H2: React.CSSProperties = {
    fontFamily: 'var(--font-display)',
    fontSize: 20,
    fontWeight: 500,
    lineHeight: 1.2,
    margin: 0,
    color: 'var(--fg)',
};
