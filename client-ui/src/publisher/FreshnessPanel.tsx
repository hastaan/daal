// FreshnessPanel — Wave 3 Step 8, the publisher-facing half of remote
// pack replacement.
//
// WHAT THIS SCREEN IS FOR
//
// Until now every rotation ended with the same sentence in the UI:
// "rebuild each file and deliver it by hand". That sentence was
// honest, and it was also the reason rotating was something publishers
// avoided. A refresh address is the way out: Daal puts a small signed
// note on ordinary web hosting and each recipient's app finds the new
// settings on its own.
//
// THREE HONESTY RULES, EACH OF WHICH HAD TO BE DESIGNED FOR
//
//  1. A green tick is only ever drawn from a provider's own 2xx. There
//     is no "probably fine", no optimistic state, and no state derived
//     from configuration. `last_publish_ok` is the one field allowed to
//     produce it; `has_credential` is a custody probe, not a guess.
//
//  2. Configuring a mirror does not repair a file somebody already
//     imported. The panel therefore has TWO status lines that people
//     will want to conflate and must not: what is configured, and what
//     is inside the pack recipients are holding (`mirrors_in_pack`,
//     stamped at sign time). Only a fresh signature moves the second
//     one, and until it does, a rotation still needs a courier.
//
//  3. One mirror is worse than none, and the copy says so rather than
//     showing a lone green row. A freshness URL is a fixed address in
//     every file the publisher hands out — small, unique, pollable. A
//     censor who can block the relay can block one hosting company just
//     as easily, and then the recovery path is off while the publisher
//     believes it is on. Daal refuses to bake a single address into a
//     pack (`freshness::mirror_args` returns nothing below the floor),
//     so the panel's job is to explain that refusal, not to hide it.
//
// AND ONE COST THAT IS NOT HIDDEN
//
// Everyone holding a file polls the same addresses on a schedule.
// Whoever can read that host's logs can count and locate a publisher's
// readers. Because refresh fails closed while a tunnel is up (Wave 1),
// the request goes over the plain network — which is what makes it
// visible to the local ISP, and also the only reason it still works
// when the tunnel is already dead. Both halves are in the copy.

import { useCallback, useEffect, useState } from 'react';
import { Addons, Wizard } from './wizardCommands';
import type { AddonRow, NotesDetail } from './addons/addonTypes';
import { gittagRow, noteCover } from './noteCover';
import type {
    FreshnessEndpointInput,
    FreshnessStatus,
    PublishReport,
} from './wizardCommands';
import { Card, ListRow, Button, Sheet, Input, StatusPill } from '../design/primitives';
import { WhatIsThis } from './Disclosure';
import { num, useConfirm, useLocale } from './ui';
import { formatDate } from '../lib/format';
import type { Locale } from '../lib/i18n';
import { ActionButton } from './useAction';
import type { Action } from './useAction';
import { failureKey, packSeenKey, rawErrorText } from './failureText';
import { useDeveloperMode } from '../lib/devMode';

/** A failure as the page draws it: one plain line, the raw text for the
 *  page's one fold. */
interface PageFailure {
    line: string;
    raw: string;
}

function pageFailure(t: (k: string) => string, e: unknown): PageFailure {
    return { line: t(failureKey(e)), raw: rawErrorText(e) };
}

interface Props {
    t: (k: string) => string;
    operatorId: number;
    /** Bumped by the parent after anything that re-signs the pack, so
     *  the "inside the pack" line cannot go stale while the operator is
     *  looking at it. */
    reloadToken?: number;
    /** The page's action controller: one lock and one result banner for
     *  the whole screen, so nothing here ends silently either. */
    action: Action;
}

const LABEL: React.CSSProperties = { fontSize: 12, color: 'var(--muted)' };
const MONO: React.CSSProperties = {
    fontFamily: 'var(--font-mono)',
    fontSize: 11,
    color: 'var(--muted)',
    wordBreak: 'break-all',
};
const BODY: React.CSSProperties = {
    fontSize: 13,
    color: 'var(--fg)',
    lineHeight: 1.55,
};

function dayLabel(unix: number, locale: Locale): string {
    if (!unix) return '';
    // Never an ISO date in prose (spec F.2): the app's own format.
    return formatDate(locale, unix);
}

/** Provider label. Kept as an i18n key rather than the raw token so
 *  "ghpages" never reaches a screen. The Google channel is its own
 *  kind: calling it GitHub Pages sent a failing publish to the wrong
 *  account (review S-15). */
export function providerKey(kind: string): string {
    if (kind === 'r2') return 'pub.fresh.provider.r2';
    if (kind === 'appsscript') return 'pub.addons.google.title';
    return 'pub.fresh.provider.ghpages';
}

/** F5: an update address as the page may draw it. The Google channel's
 *  address carries its deployment id and key (`/macros/s/<id>/exec?k=…`),
 *  and some other hosts put a token in the address: those show only the
 *  host, and the whole address only in developer mode. */
export function shownAddress(kind: string, url: string, dev: boolean): string {
    if (dev || !url) return url;
    let u: URL;
    try {
        u = new URL(url);
    } catch {
        return kind === 'appsscript' ? '' : url;
    }
    const secretish =
        kind === 'appsscript' ||
        /\/macros\/s\//.test(u.pathname) ||
        [...u.searchParams.keys()].some((k) => /^(k|key|token|secret|sig|signature|auth|access_token)$/i.test(k));
    return secretish ? u.host : url;
}

/** A provider's own words with any secret-holding address in them cut to
 *  its host (F5): a refusal can repeat the address it was sent to. */
export function scrubAddresses(text: string, eps: { kind: string; public_url: string }[], dev: boolean): string {
    if (dev) return text;
    let out = text;
    for (const ep of eps) {
        const shown = shownAddress(ep.kind, ep.public_url, false);
        if (ep.public_url && shown !== ep.public_url) out = out.split(ep.public_url).join(shown);
    }
    return out;
}

export function FreshnessPanel({ t, operatorId, reloadToken, action }: Props) {
    const locale = useLocale();
    const dev = useDeveloperMode();
    const [status, setStatus] = useState<FreshnessStatus | null>(null);
    const [err, setErr] = useState<PageFailure | null>(null);
    const [report, setReport] = useState<PublishReport | null>(null);
    const [showAdd, setShowAdd] = useState(false);
    const [packUrlDraft, setPackUrlDraft] = useState('');
    // The relay's GitHub note row: a relay with no refresh address whose
    // note is real is not "cannot repair themselves" (S-9), and the
    // note-only publish is judged by what the row says after it (L8).
    const [noteRow, setNoteRow] = useState<AddonRow | null>(null);
    // What the row said after the last publish: was the note written?
    const [noteWritten, setNoteWritten] = useState<boolean | null>(null);
    // The app's own confirm, not window.confirm (H-29).
    const confirm = useConfirm();

    const reload = useCallback(async () => {
        try {
            const s = await Wizard.freshnessStatus(operatorId);
            setStatus(s);
            setPackUrlDraft(s.pack_url);
            setErr(null);
        } catch (e) {
            setErr(pageFailure(t, e));
        }
        setNoteRow(await readNoteRow(operatorId));
    }, [operatorId, t]);

    useEffect(() => {
        void reload();
    }, [reload, reloadToken]);

    const onSavePackUrl = async () => {
        const r = await action.run(
            'fresh:url',
            () => Wizard.setFreshnessPackUrl(operatorId, packUrlDraft.trim()),
            { ok: t('pub.fb.url_saved'), fail: t('pub.fb.url_saved.fail') },
        );
        if (r.ok) {
            // A note that did not fit (pack_too_big) is signed again with
            // the address by the app-open pass; run it now so the row
            // shows it (shapes.md §4). Quiet: the row says how it went.
            if (packUrlDraft.trim() !== '') await Addons.notesTick().catch(() => {});
            await reload();
        }
    };

    const onPublish = async () => {
        setReport(null);
        setNoteWritten(null);
        // The note write is judged from the row: written at or after
        // this second, with nothing failed (shapes-1B.md §1).
        const startedAt = Math.floor(Date.now() / 1000);
        const r = await action.run(
            'fresh:publish',
            () => Wizard.publishFreshness(operatorId),
            // The result card below is the result (CALM-TEXT: said once,
            // not again in the banner); the banner is for a send that threw.
            { ok: null, fail: t('pub.fb.publish.fail') },
        );
        if (r.ok) {
            setReport(r.value);
            const written = noteOnly(r.value) ? await noteWrittenBy(r.value, operatorId, startedAt) : null;
            setNoteWritten(written);
        }
        if (r.ran) await reload();
    };

    const onDelete = async (id: number) => {
        if (action.busy !== null) return;
        const yes = await confirm.ask({
            title: t('pub.fresh.remove.confirm'),
            body: null,
            confirmLabel: t('pub.keep.remove_address'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (!yes) return;
        const r = await action.run(
            `fresh:del:${id}`,
            () => Wizard.deleteFreshnessEndpoint(id),
            { ok: t('pub.fb.address_removed'), fail: t('pub.fb.address_removed.fail') },
        );
        if (r.ok) await reload();
    };

    const enough = status ? status.distinct_providers >= status.min_mirrors : false;
    const packCanHeal = status ? status.mirrors_in_pack.length > 0 : false;
    // No refresh address at all: none configured, none in the pack.
    const noAddress = status ? status.endpoints.length === 0 && status.mirrors_in_pack.length === 0 : false;
    // The third answer (S-9): no refresh address in the pack, but the
    // GitHub note is real. Only from the row's facts; otherwise the old
    // answer stands.
    const noteHeals = !!status && !packCanHeal && noteCover(noteRow, Math.floor(Date.now() / 1000)) !== null;
    // L8: the Publish row is also the way to send the GitHub note now on
    // a relay with no refresh address.
    const noteSwitchOn = noteRow?.state === 'ready';
    // The only update address is the Google channel: no download address
    // step, whatever else carries the update.
    const googleOnly = status?.google_only === true;
    // F6: «Google is the only update address.» is said only when no
    // GitHub or DNS note carries the update too.
    const notesReady = (status as (FreshnessStatus & { notes_ready?: boolean }) | null)?.notes_ready === true || noteSwitchOn;
    // The «Send the update» row (the only Send button).
    const sendRow = !!status && (enough || (noAddress && noteSwitchOn));
    // Under it, before a send and after one alike, the one step only the
    // person can do outside Daal, with ordinary update addresses only
    // (floor 7, review PV-04); not under a result that already says to add
    // the download address (lead ruling B). Nor under a send that has just
    // seen the file there ("The relay's file is at your download address."):
    // the step is done, and saying it again would contradict that line.
    const sendStep =
        enough &&
        !googleOnly &&
        !(report && ADDRESS_STEPS.has(reportStepKey(report, noAddress) ?? '')) &&
        report?.pack_seen !== 'yes';

    // THE ONE LINE. Computed from the signed file people hold, never
    // from what is configured — and "could not check" is its own
    // answer, not a spinner that never ends.
    const summary = status
        ? packCanHeal
            ? t('pub.keep.summary.can')
            : noteHeals
              ? t('pub.keep.summary.note')
              : t('pub.keep.summary.cannot')
        : err
          ? t('pub.keep.summary.unknown')
          : t('common.loading');

    return (
        <div style={{ display: 'grid', gap: 12 }} data-testid="keep-page">
            <div style={{ fontSize: 14, lineHeight: 1.55, color: 'var(--fg)' }}>{summary}</div>

            {!status && err && (
                <Card>
                    <div style={{ display: 'grid', gap: 8 }}>
                        <div data-testid="keep-load-failed" style={{ color: 'var(--red)', fontSize: 13, lineHeight: 1.5 }}>
                            {err.line}
                        </div>
                        <div>
                            <Button variant="secondary" onClick={() => void reload()}>
                                {t('pub.keep.retry')}
                            </Button>
                        </div>
                    </div>
                </Card>
            )}

            {status && (
            <Card>
                {/* ---- People's files do not name enough update addresses
                    although enough are set up: everyone needs a new file.
                    The other states are the one line at the top; with too
                    few addresses the count row says what is missing. ---- */}
                {!packCanHeal && !noteHeals && enough && (
                    <ListRow wrapSubtitle title={t('pub.fresh.pack.not_healing')} />
                )}

                {/* ---- Where the rebuilt pack will be downloadable.
                    The note says "the file changed, get it here"; with
                    no "here" there is nothing to publish at all. ---- */}
                <ListRow
                    wrapSubtitle
                    title={t('pub.fresh.pack_url.title')}
                    subtitle={t('pub.fresh.pack_url.body')}
                    stack
                    trailing={
                        <span
                            style={{
                                display: 'inline-flex',
                                gap: 8,
                                width: '100%',
                            }}
                        >
                            <Input
                                value={packUrlDraft}
                                onChange={(e) => setPackUrlDraft(e.target.value)}
                                placeholder="https://…/relay.sbp"
                                style={{ flex: 1, fontFamily: 'var(--font-mono)' }}
                            />
                            <ActionButton
                                action={action}
                                k="fresh:url"
                                busyLabel={t('pub.fb.saving')}
                                variant="secondary"
                                onClick={() => void onSavePackUrl()}
                            >
                                {t('common.save')}
                            </ActionButton>
                        </span>
                    }
                />

                {/* ---- The mirrors themselves. A refused send's own words
                    are in the page's Details, after the company. ---- */}
                {status.endpoints.map((ep) => {
                    const never = ep.last_publish_at_unix === 0;
                    const tone = never ? 'neutral' : ep.last_publish_ok ? 'good' : 'bad';
                    return (
                        <ListRow
                            wrapSubtitle
                            key={ep.id}
                            title={t(providerKey(ep.kind))}
                            subtitle={
                                <span style={{ display: 'grid', gap: 3 }}>
                                    {shownAddress(ep.kind, ep.public_url, dev) && (
                                        <span style={MONO} dir="ltr" data-testid="keep-endpoint-address">
                                            {shownAddress(ep.kind, ep.public_url, dev)}
                                        </span>
                                    )}
                                    {ep.kind !== 'appsscript' && <span style={MONO}>{ep.target}</span>}
                                    {!ep.has_credential && (
                                        <span style={{ ...MONO, color: 'var(--amber)' }}>
                                            {t('pub.fresh.no_credential')}
                                        </span>
                                    )}
                                </span>
                            }
                            // The chip in the title's line: on a phone a
                            // `meta` hangs under the button (CALM-TEXT 2).
                            badge={
                                <StatusPill tone={tone}>
                                    {never
                                        ? t('pub.fresh.state.never')
                                        : ep.last_publish_ok
                                          ? `${t('pub.fresh.state.published')} ${dayLabel(ep.last_publish_at_unix, locale)}`
                                          : `${t('pub.fresh.state.refused')} ${dayLabel(ep.last_publish_at_unix, locale)}`}
                                </StatusPill>
                            }
                            trailing={
                                // The Google channel is removed by its own
                                // switch under More protection; the wizard
                                // refuses it here (freshness.rs).
                                ep.kind === 'appsscript' ? undefined : (
                                    <ActionButton
                                        action={action}
                                        k={`fresh:del:${ep.id}`}
                                        busyLabel={t('pub.fb.removing')}
                                        variant="ghost"
                                        onClick={() => void onDelete(ep.id)}
                                    >
                                        {t('common.remove')}
                                    </ActionButton>
                                )
                            }
                        />
                    );
                })}

                {/* ---- How many update addresses, and «Add». ---- */}
                <ListRow
                    wrapSubtitle
                    title={t('pub.keep.addresses.count')
                        .replace('{have}', num(locale, status.distinct_providers))
                        .replace('{need}', num(locale, status.min_mirrors))}
                    trailing={
                        <Button variant="secondary" onClick={() => setShowAdd(true)} dataButton="keep-add-address">
                            {t('pub.fresh.add.submit')}
                        </Button>
                    }
                    last={!enough}
                />
                {status.google_only && !notesReady && (
                    // D-3: one Google channel is accepted alone, and said.
                    <p data-testid="fresh-google-only" style={{ fontSize: 13, color: 'var(--amber)', lineHeight: 1.55, margin: '6px 0' }}>
                        {t('pub.addons.google.only')}
                    </p>
                )}

                {sendRow && (
                    <ListRow
                        wrapSubtitle
                        title={t('pub.fresh.publish.title')}
                        // The result of the last send is this row's state
                        // (CALM-TEXT 2). Under it, before a send and after
                        // one alike, the one step only the person can do
                        // outside Daal, with ordinary update addresses only
                        // (floor 7, review PV-04).
                        subtitle={
                            report || sendStep ? (
                                <span style={{ display: 'grid', gap: 4 }}>
                                    {report && (
                                        <PublishReportRows t={t} report={report} noAddress={noAddress} noteWritten={noteWritten} />
                                    )}
                                    {sendStep && <span data-testid="keep-send-step">{t('pub.fresh.publish.body')}</span>}
                                </span>
                            ) : undefined
                        }
                        trailing={
                            <ActionButton
                                action={action}
                                k="fresh:publish"
                                busyLabel={t('pub.fresh.publish.working')}
                                onClick={() => void onPublish()}
                                dataButton="keep-send"
                            >
                                {t('pub.fresh.publish.action')}
                            </ActionButton>
                        }
                        last
                    />
                )}
            </Card>
            )}

            {/* ---- The result of the last send is the send row's state.
                Each company's own result is the chip on its address row
                after the reload; a refusing company's words are in the
                page's Details. Should the send row be gone after the
                reload, the result still shows, alone. ---- */}
            {report && !sendRow && (
                <Card>
                    <PublishReportRows t={t} report={report} noAddress={noAddress} noteWritten={noteWritten} />
                </Card>
            )}

            {status && err && (
                <div style={{ color: 'var(--red)', fontSize: 13, lineHeight: 1.5 }}>{err.line}</div>
            )}

            {/* ---- The page's one fold, last (CALM-TEXT, pattern H7): who
                can see what, then data. MUST KEEP 14 moved here: the
                same cost is said visibly on the «Add» sheet, where the
                choice is made. ---- */}
            <div data-testid="keep-privacy">
                <WhatIsThis label={t('ui.details')} dataButton="keep-privacy-details">
                    <div>{t('pub.fresh.privacy.line')}</div>
                    <div>{t('pub.fresh.privacy.body')}</div>
                    <div>{t('pub.fresh.privacy.key_line')}</div>
                    {status?.endpoints
                        .filter((ep) => !ep.last_publish_ok && ep.last_publish_at_unix !== 0 && ep.last_publish_detail)
                        .map((ep) => (
                            <div key={`ep-${ep.id}`} data-testid="keep-refused-detail" style={{ display: 'grid', gap: 2 }}>
                                <span style={{ fontWeight: 600 }}>{t(providerKey(ep.kind))}</span>
                                <span style={MONO} dir="ltr">
                                    {scrubAddresses(ep.last_publish_detail, status.endpoints, dev)}
                                </span>
                            </div>
                        ))}
                    {report && <ReportDetails t={t} report={report} scrub={(x) => scrubAddresses(x, status?.endpoints ?? [], dev)} />}
                    {err?.raw && (
                        <div style={MONO} dir="ltr">
                            {err.raw}
                        </div>
                    )}
                </WhatIsThis>
            </div>

            {showAdd && status && (
                <AddEndpointSheet
                    t={t}
                    operatorId={operatorId}
                    existingKinds={status.endpoints.map((e) => e.kind)}
                    onClose={() => setShowAdd(false)}
                    onAdded={() => {
                        setShowAdd(false);
                        action.report('fresh:add', 'ok', t('pub.fb.address_added'));
                        void reload();
                    }}
                />
            )}
            {confirm.node}
        </div>
    );
}

/** The add form. Two providers, two field sets; the credential is typed
 *  here, handed to Rust once, and never comes back. */
function AddEndpointSheet({
    t,
    operatorId,
    existingKinds,
    onClose,
    onAdded,
}: {
    t: (k: string) => string;
    operatorId: number;
    existingKinds: string[];
    onClose: () => void;
    onAdded: () => void;
}) {
    // Default to a provider the relay does NOT have yet: adding a second
    // endpoint at the same company is refused by Rust, and offering it
    // as the default would make the refusal look like a bug.
    const [kind, setKind] = useState<'r2' | 'ghpages'>(
        existingKinds.includes('r2') ? 'ghpages' : 'r2',
    );
    const [f, setF] = useState<FreshnessEndpointInput>({ kind: 'r2', public_url: '' });
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState<PageFailure | null>(null);

    const set = (k: keyof FreshnessEndpointInput, v: string) =>
        setF((prev) => ({ ...prev, [k]: v }));

    const submit = async () => {
        setBusy(true);
        setErr(null);
        try {
            await Wizard.addFreshnessEndpoint(operatorId, { ...f, kind });
            onAdded();
        } catch (e) {
            setErr(pageFailure(t, e));
        } finally {
            setBusy(false);
        }
    };

    const field = (labelKey: string, k: keyof FreshnessEndpointInput, ph?: string) => (
        <>
            <label style={LABEL}>{t(labelKey)}</label>
            <Input
                value={(f[k] as string) ?? ''}
                onChange={(e) => set(k, e.target.value)}
                placeholder={ph}
                style={{ fontFamily: 'var(--font-mono)' }}
            />
        </>
    );

    return (
        <Sheet
            title={t('pub.fresh.add.title')}
            onClose={() => {
                if (!busy) onClose();
            }}
            width={560}
            footer={
                <span style={{ display: 'inline-flex', gap: 8 }}>
                    <Button variant="ghost" onClick={onClose} disabled={busy}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={() => void submit()} disabled={busy}>
                        {busy ? t('pub.fresh.add.working') : t('pub.fresh.add.submit')}
                    </Button>
                </span>
            }
        >
            <div style={{ display: 'grid', gap: 10 }}>
                <label style={LABEL}>{t('pub.fresh.add.provider')}</label>
                <span style={{ display: 'inline-flex', gap: 8 }}>
                    <Button
                        variant={kind === 'r2' ? 'primary' : 'ghost'}
                        onClick={() => setKind('r2')}
                        disabled={existingKinds.includes('r2')}
                    >
                        {t('pub.fresh.provider.r2')}
                    </Button>
                    <Button
                        variant={kind === 'ghpages' ? 'primary' : 'ghost'}
                        onClick={() => setKind('ghpages')}
                        disabled={existingKinds.includes('ghpages')}
                    >
                        {t('pub.fresh.provider.ghpages')}
                    </Button>
                </span>
                {/* What the chosen company can see, said where the choice
                    is made (pattern H7; MUST KEEP 14). */}
                <div data-testid="keep-add-cost" style={BODY}>
                    {t('pub.fresh.add.body')}
                </div>

                {field('pub.fresh.field.public_url', 'public_url', 'https://…/freshness.json')}

                {kind === 'r2' ? (
                    <>
                        {field('pub.fresh.field.account_id', 'account_id')}
                        {field('pub.fresh.field.bucket', 'bucket')}
                        {field('pub.fresh.field.object_key', 'object_key', 'freshness.json')}
                        {field('pub.fresh.field.access_key_id', 'access_key_id')}
                        {field('pub.fresh.field.secret_access_key', 'secret_access_key')}
                    </>
                ) : (
                    <>
                        {field('pub.fresh.field.gh_owner', 'gh_owner')}
                        {field('pub.fresh.field.gh_repo', 'gh_repo')}
                        {field('pub.fresh.field.gh_path', 'gh_path', 'freshness.json')}
                        {field('pub.fresh.field.gh_branch', 'gh_branch', 'main')}
                        {field('pub.fresh.field.gh_pat', 'gh_pat', t('pub.fresh.field.gh_pat.needs'))}
                    </>
                )}

                {err && (
                    <div style={{ display: 'grid', gap: 2 }}>
                        <div data-testid="keep-add-failed" style={{ color: 'var(--red)', fontSize: 13, lineHeight: 1.5 }}>
                            {err.line}
                        </div>
                        {err.raw && (
                            <WhatIsThis label={t('ui.details')} dataButton="keep-add-details">
                                <div style={MONO} dir="ltr">
                                    {err.raw}
                                </div>
                            </WhatIsThis>
                        )}
                    </div>
                )}
            </div>
        </Sheet>
    );
}


/** The reasons a send that did not run has a line for under its title
 *  (CALM-TEXT). For `signed_pack_changed` it is a state line only: no
 *  control re-signs a live relay, and a restore rolls back the whole
 *  phone (review RR-02; handoff, keep item 6). */
const BLOCKED_WITH_STEP = new Set(['no_pack_url', 'pack_too_big', 'too_few_providers', 'no_signed_pack', 'signed_pack_changed']);

/** The step under «Update not sent», or null when there is none: the
 *  title stands alone and «Send» is the retry; the reason word is in the
 *  page's Details. `sign_failed` with the code `pack_missing` is not "try
 *  again in a little while": nothing retries it (L9, review S-11). */
export function blockedKey(report: PublishReport): string | null {
    if (report.blocked_reason === 'sign_failed' && report.note_sign_code === 'pack_missing') {
        return 'pub.addons.gittag.pack_missing';
    }
    return BLOCKED_WITH_STEP.has(report.blocked_reason) ? `pub.fresh.blocked.${report.blocked_reason}` : null;
}

/** Whether this publish wrote the note. The report says it itself (A10,
 *  PUB-4); an older app does not, and the row read after it stands in. */
export async function noteWrittenBy(report: PublishReport, operatorId: number, since: number): Promise<boolean | null> {
    // '' is no switch on: nothing to say from the report.
    if (typeof report.note_outcome === 'string' && report.note_outcome !== '') return report.note_outcome === 'written';
    return noteWrittenSince(await readNoteRow(operatorId), since);
}

/** The note was written by this publish: the row read after it says the
 *  last write went through at or after `since`, carried a document and
 *  nothing failed since. Null when the row could not be read. */
export function noteWrittenSince(row: AddonRow | null, since: number): boolean | null {
    if (!row) return null;
    const d = row.detail as NotesDetail | undefined;
    if (!d) return null;
    return (
        String(d.last_error ?? 'x') === '' &&
        d.carried_document === true &&
        Number(d.last_ok_at_unix ?? 0) >= since
    );
}

async function readNoteRow(operatorId: number): Promise<AddonRow | null> {
    try {
        const rows = await Addons.list(operatorId);
        return gittagRow(Array.isArray(rows) ? rows : []);
    } catch {
        return null;
    }
}

/** The result of the last send, as the state of the «Send the update»
 *  row (CALM-TEXT 2): one state line, and under it the result's own step
 *  when it has one. A note that failed beside a send that went out is a
 *  second state line with its step. Each company's result is its address
 *  row's chip after the reload, not a row here. */
export function PublishReportRows({
    t,
    report,
    noAddress = false,
    noteWritten = null,
}: {
    t: (k: string) => string;
    report: PublishReport;
    /** The relay has no refresh address at all (L8). */
    noAddress?: boolean;
    /** The GitHub row read after the publish says the note was written;
     *  null when it could not be read. */
    noteWritten?: boolean | null;
}) {
    const locale = useLocale();
    // The next step for a note that could not be signed, when there is
    // one the app can name: an update, or the missing file (S-11).
    const noteNext =
        report.note_sign_code === 'helper_too_old'
            ? t('pub.addons.err.E_DEPLOY_TOO_OLD')
            : report.note_sign_code === 'pack_missing'
              ? t('pub.addons.gittag.pack_missing')
              : undefined;
    const step = reportStepKey(report, noAddress);
    // What the send saw at the download address: one line, nothing when
    // it did not look (packseen D-P5).
    const seenKey = packSeenKey(report.pack_seen);
    const seen = seenKey ? (
        <span data-testid="keep-pack-seen" data-word={report.pack_seen} style={{ color: report.pack_seen === 'yes' ? 'var(--fg)' : 'var(--amber)' }}>
            {t(seenKey)}
        </span>
    ) : null;
    const withSeen = (el: React.ReactElement) =>
        seen ? (
            <span style={{ display: 'grid', gap: 4 }}>
                {el}
                {seen}
            </span>
        ) : (
            el
        );
    const lines = (state: React.ReactNode, next?: string, tone: 'good' | 'bad' = 'bad', chip?: React.ReactNode) => (
        <span data-testid="keep-result" data-tone={tone} style={{ display: 'grid', gap: 2 }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <span data-testid="keep-result-state" style={{ fontWeight: 600, color: tone === 'good' ? 'var(--green)' : 'var(--amber)' }}>
                    {state}
                </span>
                {chip}
            </span>
            {next && <span data-testid="keep-result-step">{next}</span>}
        </span>
    );
    if (report.blocked_reason) return withSeen(lines(t('pub.fresh.blocked.title'), step ? t(step) : undefined));
    if (noteOnly(report) && noAddress) {
        // L8: no refresh address at all. The note is the whole result.
        return withSeen(
            lines(
                t(noteWritten ? 'pub.fresh.result.note_written' : 'pub.fresh.result.note_not_written'),
                undefined,
                noteWritten ? 'good' : 'bad',
            ),
        );
    }
    if (noteOnly(report)) {
        // No mirror took part: the note document for GitHub was signed
        // alone (§6.1 B6). The step is the line under it (S-10).
        return withSeen(lines(t('pub.fresh.result.note_only'), step ? t(step) : undefined));
    }
    const ok = report.succeeded >= report.min_mirrors;
    // FA-DIGITS: the count in the sentence's digits.
    const count = `${num(locale, report.succeeded)}/${num(locale, report.results.length)}`;
    return (
        <span style={{ display: 'grid', gap: 4 }}>
            {lines(
                ok ? t('pub.fresh.result.ok') : t('pub.fresh.result.degraded'),
                undefined,
                ok ? 'good' : 'bad',
                <StatusPill tone={ok ? 'good' : 'bad'}>{count}</StatusPill>,
            )}
            {report.note_sign_code ? lines(t('pub.fresh.result.note_failed'), noteNext) : null}
            {seen}
        </span>
    );
}

/** The one line for what a send saw at the download address: in
 *  failureText, shared with the refused give-back (CT-R1). */
export { packSeenKey };

/** The step line the send result draws under its state, or null: the
 *  blocked reason's step, or, when only the GitHub note was signed, the
 *  missing download or update address. */
export function reportStepKey(report: PublishReport, noAddress = false): string | null {
    if (report.blocked_reason) return blockedKey(report);
    if (!noteOnly(report) || noAddress) return null;
    return report.mirrors_skipped === 'no_pack_url' || report.mirrors_skipped === 'too_few_providers'
        ? `pub.fresh.blocked.${report.mirrors_skipped}`
        : null;
}

/** Result steps that already say "Add a download address first.": the
 *  send row's own download-address step is not drawn under them (lead
 *  ruling B, the same step twice). */
const ADDRESS_STEPS = new Set(['pub.fresh.blocked.no_pack_url', 'pub.fresh.blocked.pack_too_big']);

/** The data of a send for the page's Details: the reason word of a send
 *  that did not run, and each refusing company with its own words. */
function ReportDetails({
    t,
    report,
    scrub = (x) => x,
}: {
    t: (k: string) => string;
    report: PublishReport;
    scrub?: (text: string) => string;
}) {
    const refused = report.results.filter((r) => !r.ok && r.detail);
    const word = report.blocked_reason || report.mirrors_skipped || '';
    if (!word && refused.length === 0) return null;
    return (
        <div data-testid="keep-report-detail" style={{ display: 'grid', gap: 4 }}>
            {word && (
                <span style={MONO} dir="ltr">
                    {word}
                    {report.note_sign_code ? ` · ${report.note_sign_code}` : ''}
                </span>
            )}
            {refused.map((r) => (
                <div key={r.endpoint_id} style={{ display: 'grid', gap: 2 }}>
                    <span style={{ fontWeight: 600 }}>{t(providerKey(r.kind))}</span>
                    <span style={MONO} dir="ltr">
                        {scrub(r.detail)}
                    </span>
                </div>
            ))}
        </div>
    );
}

/** The upload could not run and only the note document for GitHub was
 *  signed (specs/update-ladder-v2.md §6.1 B6): no mirror took part, so
 *  "0 of 0 accepted it" would say nothing true. */
export function noteOnly(r: PublishReport): boolean {
    return !r.blocked_reason && r.note_signed === true && (!!r.mirrors_skipped || r.results.length === 0);
}
