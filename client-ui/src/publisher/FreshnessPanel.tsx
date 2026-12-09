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
import { failureBlock } from './failureText';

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

export function FreshnessPanel({ t, operatorId, reloadToken, action }: Props) {
    const locale = useLocale();
    const [status, setStatus] = useState<FreshnessStatus | null>(null);
    const [err, setErr] = useState<string | null>(null);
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
            setErr(failureBlock(t, e));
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
            // The per-company report below is the result; the banner
            // carries its headline so it is seen wherever the page is
            // scrolled.
            { ok: null, fail: t('pub.fb.publish.fail') },
        );
        if (r.ok) {
            setReport(r.value);
            const written = noteOnly(r.value) ? await noteWrittenBy(r.value, operatorId, startedAt) : null;
            setNoteWritten(written);
            if (r.value.blocked_reason) {
                action.report('fresh:publish', 'fail', t(blockedKey(r.value)));
            } else if (noteOnly(r.value) && noAddress) {
                // L8: a relay with no refresh address at all. A note
                // signed and written is the normal good result; one that
                // was not written says so and where to look.
                action.report(
                    'fresh:publish',
                    written ? 'ok' : 'fail',
                    t(written ? 'pub.fresh.result.note_written' : 'pub.fresh.result.note_not_written'),
                );
            } else if (noteOnly(r.value)) {
                // Not green: no refresh address took anything (rule 1:
                // green only from a provider's 2xx), and the person still
                // has a step left on this page.
                action.report('fresh:publish', 'fail', t('pub.fresh.result.note_only'));
            } else if (r.value.succeeded >= r.value.min_mirrors) {
                action.report('fresh:publish', 'ok', t('pub.fresh.result.ok'));
            } else {
                action.report('fresh:publish', 'fail', t('pub.fresh.result.degraded'));
            }
        }
        if (r.ran) await reload();
    };

    const onDelete = async (id: number) => {
        if (action.busy !== null) return;
        const yes = await confirm.ask({
            title: t('pub.keep.remove_address'),
            body: t('pub.fresh.remove.confirm'),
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
    const googleOnly = status?.google_only === true;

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
            {/* MUST KEEP 14, visible above the forms: switching this on
                makes the readership countable at a hosting company. */}
            <div
                data-testid="keep-privacy"
                style={{
                    fontSize: 13,
                    lineHeight: 1.55,
                    color: 'var(--fg)',
                    borderInlineStart: '3px solid var(--amber)',
                    paddingInlineStart: 10,
                }}
            >
                <div style={{ fontWeight: 600 }}>{t('pub.fresh.privacy.title')}</div>
                {/* The two facts, in view; the reasoning behind Details. */}
                <div>{t('pub.fresh.privacy.line')}</div>
                <div>{t('pub.fresh.privacy.key_line')}</div>
                <WhatIsThis label={t('ui.details')} dataButton="keep-privacy-details">
                    <div>{t('pub.fresh.privacy.body')}</div>
                </WhatIsThis>
            </div>
            <WhatIsThis label={t('pub.what')}>
                <div>{t('pub.keep.what')}</div>
                <div>{t('pub.fresh.none.body')}</div>
            </WhatIsThis>

            {!status && err && (
                <Card>
                    <div style={{ display: 'grid', gap: 8 }}>
                        <div
                            style={{
                                color: 'var(--red)',
                                fontSize: 12,
                                whiteSpace: 'pre-line',
                                lineHeight: 1.5,
                            }}
                        >
                            {err}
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
                {/* ---- What the files people already hold can do. This
                    is FIRST because it is the only line that answers
                    "do I still need to walk files around?", and it is
                    computed from the signed pack, never from the list
                    below it. ---- */}
                <ListRow
                    wrapSubtitle
                    title={
                        packCanHeal
                            ? t('pub.fresh.pack.healing')
                            : noteHeals
                              ? t('pub.fresh.pack.note_healing')
                              : t('pub.fresh.pack.not_healing')
                    }
                    subtitle={
                        packCanHeal
                            ? status.mirrors_in_pack.length === 1
                                ? t('pub.fresh.pack.healing.body.one')
                                : t('pub.fresh.pack.healing.body').replace(
                                      '{count}',
                                      String(status.mirrors_in_pack.length),
                                  )
                            : noteHeals
                              ? t('pub.fresh.pack.note_healing.body')
                              : status.pack_signed_at_unix
                              ? t('pub.fresh.pack.not_healing.body_dated').replace(
                                    '{date}',
                                    dayLabel(status.pack_signed_at_unix, locale),
                                )
                              : t('pub.fresh.pack.not_healing.body')
                    }
                />

                {/* ---- The intent-vs-reality warning. Shown whenever
                    fewer than the floor of DISTINCT providers exist,
                    including the "exactly one" case, which is the one
                    that feels done and is not. ---- */}
                {!enough && (
                    <ListRow
                        wrapSubtitle
                        title={
                            status.distinct_providers === 0
                                ? t('pub.fresh.none.title')
                                : t('pub.fresh.single.title')
                        }
                        subtitle={
                            // The explanation of what a refresh address
                            // IS sits behind "What is this?" above; it
                            // is not said a second time here.
                            status.distinct_providers === 0
                                ? t('pub.fresh.none.short')
                                : t('pub.fresh.single.body')
                        }
                    />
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
                <WhatIsThis label={t('pub.fresh.pack_url.what.label')}>
                    <div>{t('pub.fresh.pack_url.what')}</div>
                </WhatIsThis>

                {/* ---- The mirrors themselves. ---- */}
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
                                    <span style={MONO}>{ep.public_url}</span>
                                    <span style={MONO}>{ep.target}</span>
                                    {/* The provider's own words, verbatim.
                                        "SignatureDoesNotMatch" is worth an
                                        hour of a publisher's life;
                                        "publish failed" is worth none. */}
                                    {!ep.last_publish_ok && !never && (
                                        <span style={{ ...MONO, color: 'var(--red)' }}>
                                            {ep.last_publish_detail}
                                        </span>
                                    )}
                                    {!ep.has_credential && (
                                        <span style={{ ...MONO, color: 'var(--amber)' }}>
                                            {t('pub.fresh.no_credential')}
                                        </span>
                                    )}
                                </span>
                            }
                            meta={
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
                                        {t('pub.keep.remove_address')}
                                    </ActionButton>
                                )
                            }
                        />
                    );
                })}

                {/* ---- Adding one. Named in full — "Add a refresh
                    address" — because the page's other add button adds
                    a PERSON, and two buttons that differ by a noun
                    nobody explained was the owner's exact complaint. ---- */}
                <ListRow
                    wrapSubtitle
                    title={t('pub.keep.addresses.count')
                        .replace('{have}', num(locale, status.distinct_providers))
                        .replace('{need}', num(locale, status.min_mirrors))}
                    trailing={
                        <Button variant="secondary" onClick={() => setShowAdd(true)}>
                            {t('pub.fresh.add.title')}
                        </Button>
                    }
                    last={!enough}
                />
                {status.google_only && (
                    // D-3: one Google channel is accepted alone, and said.
                    <p data-testid="fresh-google-only" style={{ fontSize: 13, color: 'var(--amber)', lineHeight: 1.55, margin: '6px 0' }}>
                        {t('pub.addons.google.only')}
                    </p>
                )}

                {(enough || (noAddress && noteSwitchOn)) && (
                    <ListRow
                        wrapSubtitle
                        title={t('pub.fresh.publish.title')}
                        subtitle={t(
                            enough
                                ? googleOnly
                                    ? 'pub.fresh.publish.body_google'
                                    : 'pub.fresh.publish.body'
                                : 'pub.fresh.publish.body_note',
                        )}
                        trailing={
                            <ActionButton
                                action={action}
                                k="fresh:publish"
                                busyLabel={t('pub.fresh.publish.working')}
                                onClick={() => void onPublish()}
                            >
                                {t('pub.fresh.publish.action')}
                            </ActionButton>
                        }
                        last
                    />
                )}
            </Card>
            )}

            {/* ---- The result of the last publish, spelled out per
                provider. Never collapsed into one line: "R2 took it and
                GitHub refused" is the case the operator has to act on,
                and it is neither a success nor a failure. ---- */}
            {report && (
                <Card>
                    <PublishReportRows t={t} report={report} noAddress={noAddress} noteWritten={noteWritten} />
                </Card>
            )}

            {status && err && (
                <div
                    style={{
                        color: 'var(--red)',
                        fontSize: 12,
                        whiteSpace: 'pre-line',
                        lineHeight: 1.5,
                    }}
                >
                    {err}
                </div>
            )}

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
    const [err, setErr] = useState<string | null>(null);

    const set = (k: keyof FreshnessEndpointInput, v: string) =>
        setF((prev) => ({ ...prev, [k]: v }));

    const submit = async () => {
        setBusy(true);
        setErr(null);
        try {
            await Wizard.addFreshnessEndpoint(operatorId, { ...f, kind });
            onAdded();
        } catch (e) {
            setErr(failureBlock(t, e));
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
                <div style={BODY}>{t('pub.fresh.add.body')}</div>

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
                        {field('pub.fresh.field.gh_pat', 'gh_pat')}
                    </>
                )}

                <div style={{ ...BODY, color: 'var(--muted)' }}>
                    {t('pub.fresh.add.credential_note')}
                </div>

                {err && (
                    <div
                        style={{
                            color: 'var(--red)',
                            fontSize: 12,
                            whiteSpace: 'pre-line',
                            lineHeight: 1.5,
                        }}
                    >
                        {err}
                    </div>
                )}
            </div>
        </Sheet>
    );
}


/** The blocked sentence of a publish. `sign_failed` with the code
 *  `pack_missing` is not "try again in a little while": nothing retries
 *  it (L9, review S-11). */
export function blockedKey(report: PublishReport): string {
    if (report.blocked_reason === 'sign_failed' && report.note_sign_code === 'pack_missing') {
        return 'pub.addons.gittag.pack_missing';
    }
    return `pub.fresh.blocked.${report.blocked_reason}`;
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

/** The rows of the publish result card (the comment where the card is
 *  drawn says why they are never collapsed). */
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
    // The next step for a note that could not be signed, when there is
    // one the app can name: an update, or the missing file (S-11).
    const noteNext =
        report.note_sign_code === 'helper_too_old'
            ? t('pub.addons.err.E_DEPLOY_TOO_OLD')
            : report.note_sign_code === 'pack_missing'
              ? t('pub.addons.gittag.pack_missing')
              : undefined;
    return report.blocked_reason ? (
        <ListRow
            wrapSubtitle
            title={t('pub.fresh.blocked.title')}
            subtitle={t(blockedKey(report))}
            last
        />
    ) : noteOnly(report) && noAddress ? (
        // L8: no refresh address at all. The note is the whole result:
        // written is the good result, not written says where to look.
        <ListRow
            wrapSubtitle
            title={t(noteWritten ? 'pub.fresh.result.note_written' : 'pub.fresh.result.note_not_written')}
            trailing={noteWritten ? <StatusPill tone="good">{t('pub.fresh.state.accepted')}</StatusPill> : undefined}
            last
        />
    ) : noteOnly(report) ? (
        // No mirror took part: the note document for GitHub was
        // signed alone. The blocked sentences are not repeated here:
        // they say the note has nowhere to point, which is false for
        // a notes-only document (§6.1 B6). What stopped the upload and
        // what to do is the subtitle (S-10).
        <ListRow
            wrapSubtitle
            title={t('pub.fresh.result.note_only')}
            subtitle={
                report.mirrors_skipped === 'no_pack_url' || report.mirrors_skipped === 'too_few_providers'
                    ? t(`pub.fresh.skipped.${report.mirrors_skipped}`)
                    : undefined
            }
            last
        />
    ) : (
        <>
            {report.note_sign_code ? (
                <ListRow wrapSubtitle title={t('pub.fresh.result.note_failed')} subtitle={noteNext} />
            ) : null}
            <ListRow
                wrapSubtitle
                title={
                    report.succeeded >= report.min_mirrors
                        ? t('pub.fresh.result.ok')
                        : t('pub.fresh.result.degraded')
                }
                subtitle={t('pub.fresh.result.count')
                    .replace('{ok}', String(report.succeeded))
                    .replace('{total}', String(report.results.length))
                    .replace('{min}', String(report.min_mirrors))}
                trailing={
                    <StatusPill
                        tone={
                            report.succeeded >= report.min_mirrors
                                ? 'good'
                                : 'bad'
                        }
                    >
                        {`${report.succeeded}/${report.results.length}`}
                    </StatusPill>
                }
            />
            {report.results.map((r, i) => (
                <ListRow
                    wrapSubtitle
                    key={r.endpoint_id}
                    title={t(providerKey(r.kind))}
                    subtitle={
                        <span style={{ ...MONO, color: r.ok ? undefined : 'var(--red)' }}>
                            {r.ok ? r.url : r.detail}
                        </span>
                    }
                    trailing={
                        <StatusPill tone={r.ok ? 'good' : 'bad'}>
                            {r.ok
                                ? t('pub.fresh.state.accepted')
                                : t('pub.fresh.state.refused_short')}
                        </StatusPill>
                    }
                    last={i === report.results.length - 1}
                />
            ))}
        </>
    );
}

/** The upload could not run and only the note document for GitHub was
 *  signed (specs/update-ladder-v2.md §6.1 B6): no mirror took part, so
 *  "0 of 0 accepted it" would say nothing true. */
export function noteOnly(r: PublishReport): boolean {
    return !r.blocked_reason && r.note_signed === true && (!!r.mirrors_skipped || r.results.length === 0);
}
