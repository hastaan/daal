// PublisherRecipientsPage — RELAY DETAIL.
//
// This file used to be a standalone "recipients dashboard" that sat
// behind a RECIPIENTS tab, next to a SETUP tab holding the 7-step
// wizard. Setup is a one-time event, not a permanent tab, and the
// wizard's step 7 ("distribute") was a second copy of this screen — so
// routine work (hand the pack to a new phone, revoke a lost one) meant
// walking *backwards* through a setup wizard. Both are gone. This is
// now the single permanent home for everything you do with a relay
// after it exists:
//
//   header        — which relay this is
//   1 PEOPLE      — who has access; each person's own file is on
//                   their row (PeopleSection)
//   2 ONE FILE    — the file that works for anybody
//                   (EveryoneFileSection)
//   3 KEEP IT     — whether people's apps can repair themselves, and
//     WORKING       the settings behind that (FreshnessPanel), closed
//                   until tapped
//   4 DANGER      — recovery key, rotations, removal; closed until
//                   tapped
//   details       — what only a maintainer asks about
//
// Each section has ONE job and ONE visible sentence. The page was
// reorganised after the first real-phone session, where the owner could
// not tell what was for everyone and what was for one person, what
// "refresh" meant, or how "+ Add" differed from "+ Add address" — and
// pressed Save four times because nothing answered. Longer explanations
// sit behind "What is this?"; every action answers through `useAction`.
//
// Three things that were load-bearing in the old file are simply not
// here any more, and their absence is the feature:
//
//   * The PIN. Every action used to demand a 6-digit PIN before it
//     would talk to the box. The signing key now lives under
//     DeviceCustody (hardware-backed where the device has it), so the
//     honest thing to show is a one-line label saying which tier is
//     protecting it — not a prompt.
//   * The helper-IP text fields. They were optional-looking inputs
//     whose placeholder promised a "saved one" that did not exist
//     anywhere. The address now lives in operators.helper_ip and
//     repairs itself (see helperIp.ts); the user only ever sees a
//     field if automatic detection failed twice.
//   * The operator <select>. Relay choice happens on RelayListPage,
//     explicitly. This page is told which relay it is.

import { sep } from '../lib/format';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Addons, Wizard, classifyPublisherError, storedFileName } from './wizardCommands';
import type {
    ArtifactInfo,
    OperatorSummary,
    PublisherCustodyStatus,
    RecipientSummary,
    RotateCredentialsSummary,
    RotateTlsSummary,
} from './wizardCommands';
import {
    ListRow,
    Button,
    Sheet,
    Input,
    PageHeader,
    OverflowMenu,
    Disclosure,
    StateIcon,
} from '../design/primitives';
import type { MenuItem } from '../design/primitives';
import { formatDate } from '../lib/format';
import {
    detectPublicIp,
    helperIpCode,
    setHelperIpManually,
    withHelperIp,
} from './helperIp';
import { custodyLabelKey, fetchCustodyStatus } from './CustodyGate';
// Wave 3 Step 8 + 9. Both live in their own files because both are
// substantial screens in their own right, and this page is already the
// single busiest file in the publisher surface.
import { FreshnessPanel } from './FreshnessPanel';
import { AddressSwap } from './AddressSwap';
import { RelayRebuild } from './RelayRebuild';
import { RelayGonePanel } from './RelayGonePanel';
import { RotationAdvice } from './RotationAdvice';
import { compareLine } from './rosterCompare';
import { RelayKeptCard } from './RelayKeptCard';
import { RelayDestroySheet, destroyAddressesOf, relayTitle } from './RelayListPage';
// Wave 4 Step 11. The one share affordance that needs no network at
// all: the pack leaves this device as light, off the screen.
import { QrSendSheet } from './QrSendSheet';
import { RefileOffer, useRefileOffer } from './refile/RefileOffer';
import { RefileSheet, type RefileKept } from './refile/RefileSheet';
import { ActionButton, ActionToast, actionExplain, useAction } from './useAction';
import { explainFailure, failureBlock, nothingSent } from './failureText';
import { beginDisguisePress, clearDisguiseMaybeSent, endDisguisePressFailed } from '../lib/disguiseMaybeSent';
import type { Failure } from './failureText';
import { PeopleSection, joinPeople, personLabel, personStateOf } from './PeopleSection';
import type { PersonRow } from './PeopleSection';
import { EveryoneFileSheet, ReplaceEveryoneSheet } from './EveryoneFileSection';
import { TestRelaySheet } from './TestRelaySheet';
import { SiteNameSheet } from './SiteNameSheet';
import { ReportViewer } from './ReportViewer';
import { Notice, PageColumn, RelayBadge, SendSheet, num, relayLook, useConfirm, useLocale } from './ui';
import type { Locale } from '../lib/i18n';
import { WhatIsThis } from './Disclosure';
import { useBack } from '../lib/useBack';
import { rotateTlsVerdict } from './rotateTlsVerdict';
// Publisher-alone wave: health (D3), renew after a rebuild (D2), one
// person's file as QR / text (D5).
import { HealthPanel } from './HealthPanel';
import { certHeals as certHealsFor, checkHealth, healthFailure, nowUnix } from './relayHealth';
import { RenewBanner, RenewSheet } from './RenewSheet';
import { renewBannerText, renewBannerVisible } from './renew';
import { recipientArtifact } from './wizardCommands';
import type { BackupStatus, Fingerprint, PackArtifact, RelayHealth } from './wizardCommands';
import CheckWords, { checkWordsComplete } from '../components/CheckWords';
import { checkWordsSeen, markCheckWordsSeen } from '../lib/checkWordsSeen';
import { useDeveloperMode } from '../lib/devMode';
import { backupCard, countKey } from './backup';
// After a restore (PB-1 / PB-2).
import {
    RelayOnlyRemoveSheet,
    RestoreQuestionCard,
    settleCard,
    healthWithoutWaiting,
    relayOnlyRows,
    withoutRelayOnly,
    settleApi,
    useRestoreSettle,
    waitingLabel,
} from './restoreSettle';
import type { RestoreUnsettledPerson } from './wizardCommands';
import { backupApi } from './backupHarness';
import type { BackupApi } from './backupHarness';
// Optional add-ons: standby address, Cloudflare, Google channel (X3).
import { AddonsSection } from './addons/AddonsSection';
import type { AddonRow } from './addons/addonTypes';
import { gittagRow, noteCover, notePeopleCount } from './noteCover';
import type { NoteCover } from './noteCover';
import { ShareLinksSheet } from './links/ShareLinksSheet';
import { readClipboardText, writeClipboardText } from '../lib/clipboard';
import { isDaalAddress, normalizeDaalAddress } from './daalAddress';

interface Props {
    t: (k: string) => string;
    operatorId: number;
    onBack: () => void;
    /** Open the backup page (the stale-backup card's button). */
    onBackup?: () => void;
    /** Open «حساب‌ها». */
    onAccounts?: () => void;
    backup?: BackupApi;
    /** Open with the "Add a person" sheet showing (the wizard's
     *  "Add the first person"). */
    openAdd?: boolean;
    /** `'same'`: open the Danger zone with the "Same place" rebuild's
     *  sheet showing (the wizard's "Rebuild <relay>"). */
    rebuild?: 'same';
    /** That sheet was closed: the view drops the flag. */
    onRebuildShown?: () => void;
}

export { normalizeDaalAddress };

/** The same check as the Rust codec, so a mistyped address never
 *  reaches the relay. */
export function looksLikeDaalAddress(s: string): boolean {
    return isDaalAddress(s);
}

function baseName(path: string): string {
    const i = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
    return i >= 0 ? path.slice(i + 1) : path;
}

/** Anything the relay or the cloud plane said during a rotation, shown
 *  verbatim.
 *
 *  Verbatim is the whole point. These strings are the only channel by
 *  which a box reports a half-applied change — a config that reloaded
 *  but a firewall rule that did not, a field an older mgmt binary could
 *  not set — and paraphrasing them into a friendly summary is how a
 *  partial rotation gets mistaken for a clean one. */
function RotationWarnings({
    t,
    warnings,
}: {
    t: (k: string) => string;
    warnings: string[];
}) {
    if (!warnings.length) return null;
    return (
        <div style={{ display: 'grid', gap: 4 }}>
            <div style={LABEL}>{t('pub.rotate.warnings')}</div>
            {warnings.map((w, i) => (
                <div key={i} style={{ ...MONO, color: 'var(--red)' }}>
                    {w}
                </div>
            ))}
        </div>
    );
}

interface ConfirmRevoke {
    recipient: RecipientSummary;
}

interface ConfirmRemove {
    recipient: RecipientSummary;
}

type MgmtRunner = (
    fn: () => Promise<void>,
    setErr: (s: string | null) => void,
    /** Gets the untouched error, for callers that explain it themselves. */
    onRaw?: (e: unknown) => void,
    /** REBUILD-AUTO-RETRY: `autoRetry: false` for an action that must
     *  never run twice by itself (rebuild, disguise change, address
     *  move); the repair card's button is then the only retry. */
    opts?: { autoRetry?: boolean },
) => Promise<boolean>;

/** A failure held in one string: the plain explanation, a blank line,
 *  then the relay's own words. */
const ERR_BLOCK: React.CSSProperties = {
    color: 'var(--red)',
    fontSize: 12,
    whiteSpace: 'pre-line',
    lineHeight: 1.5,
};

/** A failure held in one string (failureBlock), drawn as the pattern's
 *  error shape (CALM-TEXT 1.6): the plain sentence in view, everything
 *  after the first blank line (the relay's own words) under Details. */
function FailureWithDetails({ t, block, dataButton }: { t: (k: string) => string; block: string; dataButton?: string }) {
    const cut = block.indexOf('\n\n');
    const head = cut < 0 ? block : block.slice(0, cut);
    const tail = cut < 0 ? '' : block.slice(cut + 2).trim();
    return (
        <div style={{ display: 'grid', gap: 4 }}>
            <div data-testid="failure-line" style={ERR_BLOCK}>
                {head}
            </div>
            {tail && (
                <WhatIsThis label={t('ui.details')} dataButton={dataButton}>
                    <div dir="ltr" data-raw="true" style={{ fontSize: 12, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}>
                        {tail}
                    </div>
                </WhatIsThis>
            )}
        </div>
    );
}

/** The disguise sheets in the GitHub state (CALM-TEXT 2, X-06, KP2-1):
 *  the same three answers as the address sheet, from the one helper.
 *  `nobody`: the note reaches everyone on the list. `known`: an exact
 *  number (or a ceiling of 1). `ceiling`: "Up to {n}". `none`: nobody
 *  on the list. */
type TlsNoteAnswer = { kind: 'nobody' | 'known' | 'ceiling' | 'none'; n: number };
function tlsNoteAnswer(cover: NoteCover, liveRecipients: number): TlsNoteAnswer {
    if (cover.everyone) return { kind: 'nobody', n: 0 };
    const p = notePeopleCount(cover, liveRecipients);
    if (!p) return { kind: 'none', n: 0 };
    return { kind: p.exact || p.n === 1 ? 'known' : 'ceiling', n: p.n };
}

const LABEL: React.CSSProperties = { fontSize: 12, color: 'var(--muted)' };
const MONO: React.CSSProperties = {
    fontFamily: 'var(--font-mono)',
    fontSize: 11,
    color: 'var(--dim)',
    wordBreak: 'break-all',
};


/** The add button while a person is being added: "Adding… (2s)", and in
 *  Persian «در حال افزودن… (۲ ثانیه)» with Persian digits and the Persian
 *  unit (the S8+ showed «در حال افزودن… (2s)»). */
export function addingLabel(t: (k: string) => string, locale: Locale, seconds: number): string {
    return t('pub.recipients.adding_elapsed').replace('{s}', num(locale, seconds));
}

export default function PublisherRecipientsPage({
    t,
    operatorId,
    onBack,
    onBackup,
    onAccounts,
    backup = backupApi(),
    openAdd = false,
    rebuild,
    onRebuildShown,
}: Props) {
    const locale = useLocale();
    const confirm = useConfirm();
    const [operator, setOperator] = useState<OperatorSummary | null>(null);
    // D1: after adding, removing or renewing people the backup no longer
    // has the latest; asked after each of those, shown only when stale.
    const [backupStatus, setBackupStatus] = useState<BackupStatus | null>(null);
    const recheckBackup = useCallback(async () => {
        try {
            setBackupStatus(await backup.status());
        } catch {
            setBackupStatus(null);
        }
    }, [backup]);
    // SD-3: also once on opening, so a relay that was never backed up
    // says so as soon as it is live, not only after a change.
    useEffect(() => {
        void recheckBackup();
    }, [recheckBackup]);
    // The relay's check words, from the shell (one rule with the
    // family's phone). Shown on the send sheet, and once, with a line
    // that they changed, to a publisher who set up before 0.3.0. No
    // words when the shell cannot give them: never words from elsewhere.
    const [checkWords, setCheckWords] = useState<Fingerprint | null>(null);
    const [wordsSeen, setWordsSeen] = useState(() => checkWordsSeen(operatorId));
    useEffect(() => {
        let alive = true;
        setWordsSeen(checkWordsSeen(operatorId));
        Wizard.publisherCheckWords(operatorId)
            .then((w) => {
                if (alive) setCheckWords(checkWordsComplete(w?.en_words, w?.fa_words) ? w : null);
            })
            .catch(() => {
                if (alive) setCheckWords(null);
            });
        return () => {
            alive = false;
        };
    }, [operatorId]);
    // The plain key file only with developer tools on (PB-21).
    const devMode = useDeveloperMode();
    // Wave 3 Step 8. `freshTick` is bumped after anything that re-signs
    // the pack, because the freshness panel's headline answer ("can the
    // files people hold repair themselves?") is stamped at sign time and
    // would otherwise sit there stale.
    const [freshTick, setFreshTick] = useState(0);
    // How many refresh addresses are inside the SIGNED pack. Drives the
    // consequence copy on the address swap; loaded alongside the relay
    // so the sheet never has to ask while the operator is reading it.
    const [mirrorsInPack, setMirrorsInPack] = useState(0);
    // The only refresh address is the Google channel: no download
    // address to fill (S-15).
    const [googleOnly, setGoogleOnly] = useState(false);
    // The relay's GitHub note row, for the sheets that must not say
    // "nothing can tell people" when a real note can (S-9).
    const [noteRow, setNoteRow] = useState<AddonRow | null>(null);
    // Updates through Google or GitHub is on (null: not read yet). A test
    // phone needs one (FT walk 2026-12-14, finding a); «Turn on» under it
    // bumps `turnOnUpdates`, which the More protection section acts on.
    const [updatePlaceOn, setUpdatePlaceOn] = useState<boolean | null>(null);
    const [turnOnUpdates, setTurnOnUpdates] = useState(0);
    useEffect(() => setUpdatePlaceOn(null), [operatorId]);
    const [recipients, setRecipients] = useState<RecipientSummary[]>([]);
    // The list was read at least once: before that, an empty list is not
    // "no people on this relay" (CERT-90D button, review W3-REP-APP-1).
    const [recipientsRead, setRecipientsRead] = useState(false);
    const [artifacts, setArtifacts] = useState<ArtifactInfo[]>([]);
    // The same for the files: before they are read, "no file for
    // everyone" is not known (CERT-90D button, review W3-LAST-APP-1).
    const [artifactsRead, setArtifactsRead] = useState(false);
    const [custody, setCustody] = useState<PublisherCustodyStatus | null>(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);

    // One lock and one result banner for the whole screen: while any
    // action runs no other can start, and every one of them ends with a
    // sentence the person can see wherever the page is scrolled.
    const explain = useCallback((e: unknown) => actionExplain(t)(e), [t]);
    const action = useAction(explain);

    // The send sheet (C7.2a): one person's file, or the everyone file.
    const [sendFor, setSendFor] = useState<PersonRow | 'everyone' | null>(null);
    // "File for everyone" (C7.4) and "Keep files working" (C7.5).
    const [everyoneOpen, setEveryoneOpen] = useState(false);
    // Network test: "Use as test relay" and the report opener.
    const [testRelayOpen, setTestRelayOpen] = useState(false);
    const [siteNameOpen, setSiteNameOpen] = useState(false);
    const [reportOpen, setReportOpen] = useState(false);
    const [keepOpen, setKeepOpen] = useState(false);
    // A refresh address is set up and its last publish failed.
    const [keepFailing, setKeepFailing] = useState(false);
    useBack(keepOpen, () => setKeepOpen(false), 'page');

    // Header rename
    const [renaming, setRenaming] = useState(false);
    const [draftName, setDraftName] = useState('');

    // Add-sheet state — address + display name only. No PIN, no helper IP.
    const [showAdd, setShowAdd] = useState(openAdd);
    /** The person just added: the sheet then offers "Send their file". */
    const [added, setAdded] = useState<RecipientSummary | null>(null);
    const [addAddress, setAddAddress] = useState('');
    const [addDisplayName, setAddDisplayName] = useState('');
    const [addBusy, setAddBusy] = useState(false);
    const [addElapsed, setAddElapsed] = useState(0);
    const [addError, setAddError] = useState<string | null>(null);

    // Revoke / remove confirms
    const [confirmRevoke, setConfirmRevoke] = useState<ConfirmRevoke | null>(null);
    const [revokeBusy, setRevokeBusy] = useState(false);
    const [revokeError, setRevokeError] = useState<string | null>(null);
    const [confirmRemove, setConfirmRemove] = useState<ConfirmRemove | null>(null);
    const [removeBusy, setRemoveBusy] = useState(false);
    const [removeError, setRemoveError] = useState<string | null>(null);

    // Rotate-and-re-share confirm. Kept deliberately separate from the
    // plain Share action — see the sheet copy.
    const [confirmRotate, setConfirmRotate] = useState(false);
    /** First-build confirm. Same command as rotate, same consequence for
     *  anyone already holding a shared pack — see onBuildShared. */
    const [confirmBuild, setConfirmBuild] = useState(false);
    /** Which file the QR sheet streams, and the line that says so. */
    const [qrSend, setQrSend] = useState<{ artifact: PackArtifact; name?: string; onShown?: () => void } | null>(null);
    /** Called when a way out of the send sheet worked (the refile list's
     *  tick). An object, so React never takes it for an updater. */
    const [sendSent, setSendSent] = useState<{ fn: () => void } | null>(null);
    /** "Links for other apps": the person whose links are open. */
    const [linksFor, setLinksFor] = useState<RecipientSummary | null>(null);

    // D3: the last health check of this relay.
    const [health, setHealth] = useState<RelayHealth | null>(null);
    const [healthBusy, setHealthBusy] = useState(false);
    const [healthFailed, setHealthFailed] = useState<Failure | null>(null);
    // D2: renew sheet, and "a rebuild just finished on this screen".
    const [renewOpen, setRenewOpen] = useState(false);
    const [justRebuilt, setJustRebuilt] = useState(false);
    // PB-1 / PB-2: both lists are read after every health check (the
    // check is what reaches the relay), never assumed.
    const [settleTick, setSettleTick] = useState(0);
    const [confirmRelayOnly, setConfirmRelayOnly] = useState<string | null>(null);
    const [relayOnlyBusy, setRelayOnlyBusy] = useState(false);
    const [relayOnlyError, setRelayOnlyError] = useState<string | null>(null);

    // Wave 3 Step 7 — the two rotations, kept apart all the way down to
    // their state. Per-recipient re-keying affects ONE person and lives
    // on that person's row; moving the relay's disguise kills every file
    // ever handed out and lives in the danger zone. Nothing here offers
    // to do both at once.
    const [confirmRotateCreds, setConfirmRotateCreds] =
        useState<RecipientSummary | null>(null);
    // The person is a test phone and the new file is what turns test mode
    // on: the sheet says that, not only that the old file stops (finding c).
    const [rotateForTest, setRotateForTest] = useState(false);
    const [rotateCredsBusy, setRotateCredsBusy] = useState(false);
    const [rotateCredsError, setRotateCredsError] = useState<string | null>(null);
    const [rotateCredsDone, setRotateCredsDone] =
        useState<RotateCredentialsSummary | null>(null);

    const [confirmRotateTls, setConfirmRotateTls] = useState(false);
    const [rotateTlsBusy, setRotateTlsBusy] = useState(false);
    const [rotateTlsError, setRotateTlsError] = useState<string | null>(null);
    const [rotateTlsDone, setRotateTlsDone] = useState<RotateTlsSummary | null>(
        null,
    );
    // What the disguise sheet was decided from, kept for its result: the
    // page re-reads mirrorsInPack after the change, from the pack it has
    // just signed (review S-2).
    // `noteAnswer`: the GitHub state's answer read before the press, for
    // the result's people line (CALM-TEXT 2, D7).
    const [rotateTlsFacts, setRotateTlsFacts] = useState<{
        mirrors: number;
        googleOnly: boolean;
        noteCovers: boolean;
        noteAnswer: TlsNoteAnswer | null;
    } | null>(null);
    // The code of a failed disguise press (null: it had none), for the
    // sheet's own first line (CALM-TEXT 2, L2, DR2-1).
    const [rotateTlsErrCode, setRotateTlsErrCode] = useState<string | null>(null);
    // The failed press sent the relay nothing (failureText.nothingSent):
    // the sheet says the disguise was not changed (wave 11 E2).
    const [rotateTlsUnsent, setRotateTlsUnsent] = useState(false);

    // Nothing in the danger zone may start while another action runs.
    const dangerBusy = action.busy !== null;
    /** Teardown sheet — the two-outcome confirm shared with the relay
     *  list. See RelayDestroySheet. */
    const [confirmDestroy, setConfirmDestroy] = useState(false);

    // Helper-IP repair card. Only ever rendered after the automatic
    // detect-and-retry in withHelperIp has already failed once — no
    // button is disabled waiting for it.
    const [ipRepair, setIpRepair] = useState<{
        retry: () => Promise<boolean>;
    } | null>(null);
    const [ipDraft, setIpDraft] = useState('');
    const [ipBusy, setIpBusy] = useState(false);

    useEffect(() => {
        if (!addBusy) {
            setAddElapsed(0);
            return;
        }
        const start = Date.now();
        const h = window.setInterval(() => {
            setAddElapsed(Math.floor((Date.now() - start) / 1000));
        }, 500);
        return () => window.clearInterval(h);
    }, [addBusy]);

    // ---- loaders -----------------------------------------------------

    const reloadOperator = useCallback(async () => {
        try {
            const ops = await Wizard.listOperators();
            setOperator(ops.find((o) => o.id === operatorId) ?? null);
        } catch (e) {
            setError(failureBlock(t, e));
        }
        // Best-effort: a relay with no freshness configured is the
        // common case and must not turn the whole page red.
        try {
            const f = await Wizard.freshnessStatus(operatorId);
            setMirrorsInPack(f.mirrors_in_pack.length);
            setGoogleOnly(f.google_only === true);
            setKeepFailing(f.endpoints.some((e) => e.last_publish_at_unix > 0 && !e.last_publish_ok));
        } catch {
            setMirrorsInPack(0);
            setGoogleOnly(false);
            setKeepFailing(false);
        }
        try {
            const rows = await Addons.list(operatorId);
            setNoteRow(gittagRow(Array.isArray(rows) ? rows : []));
        } catch {
            setNoteRow(null);
        }
    }, [operatorId, t]);

    const reloadRecipients = useCallback(async () => {
        try {
            setRecipients(await Wizard.recipientList(operatorId));
            setRecipientsRead(true);
        } catch (e) {
            setError(failureBlock(t, e));
        }
    }, [operatorId, t]);

    const reloadArtifacts = useCallback(async () => {
        try {
            // Pure fs::metadata on the Rust side — safe to call after
            // every action that could have produced or invalidated a file.
            setArtifacts(await Wizard.listArtifacts(operatorId));
            setArtifactsRead(true);
        } catch (e) {
            setError(failureBlock(t, e));
        }
    }, [operatorId, t]);

    useEffect(() => {
        let alive = true;
        setLoading(true);
        void (async () => {
            await Promise.all([
                reloadOperator(),
                reloadRecipients(),
                reloadArtifacts(),
            ]);
            try {
                const s = await fetchCustodyStatus();
                if (alive) setCustody(s);
            } catch {
                // A missing custody label is cosmetic; never block the
                // screen on it.
            }
            if (alive) setLoading(false);
        })();
        return () => {
            alive = false;
        };
    }, [reloadOperator, reloadRecipients, reloadArtifacts]);

    // ---- D3: health ----------------------------------------------------

    // `checkNow` only from the panel's "Check now" button: that press
    // alone may contact a sealed standby (F19). Every other forced
    // re-check (after a revoke, a rename, a rebuild) leaves it alone.
    const runHealth = useCallback(
        async (force: boolean, checkNow = false) => {
            setHealthBusy(true);
            setHealthFailed(null);
            try {
                setHealth(await checkHealth(operatorId, force, undefined, checkNow));
            } catch (e) {
                setHealthFailed(healthFailure(t, e));
            } finally {
                setHealthBusy(false);
                setSettleTick((n) => n + 1);
            }
        },
        [operatorId, t],
    );

    // After a change that moves the relay (an address change, a switch to
    // the standby, a rebuild) the last check is about a relay that is no
    // longer there: drop it and check again, so the health card and "Help
    // me choose" never act on it (review C-safety-2: a stale "Address
    // ... does not answer" advised renting a second address).
    const recheckAfterChange = useCallback(() => {
        setHealth(null);
        void runHealth(true);
    }, [runHealth]);

    // Once per opening, for a finished relay. Rust answers from its
    // cache when the last check is younger than ten minutes.
    const provisioned = operator?.status === 'provisioned';
    const settle = useRestoreSettle(operatorId, provisioned, settleTick);
    const { unsettled, reloadUnsettled } = settle;
    const waiting: RestoreUnsettledPerson[] = useMemo(() => unsettled?.people ?? [], [unsettled]);
    const waitingSet = useMemo(() => new Set(waiting.map((p) => p.recipient_id)), [waiting]);
    useEffect(() => {
        if (provisioned) void runHealth(false);
    }, [provisioned, runHealth]);

    // ---- naming ------------------------------------------------------

    // Every share-sheet and Downloads filename is derived from this.
    // The old code passed the constants 'daal-connection' and
    // 'My Family Relay', so two relays silently overwrote each other's
    // staged file and each other's download.
    const friendlyName = useMemo(
        () => operator?.nickname || `daal-relay-${operatorId}`,
        [operator, operatorId],
    );

    const title = operator ? relayTitle(operator) : `#${operatorId}`;

    /** How many people are holding a working file from this relay. The
     *  relay-level rotation confirm needs it to say "N people" instead
     *  of "everyone", which is what turns an abstract warning into a
     *  decision the operator can actually weigh. */
    const liveRecipientCount = useMemo(
        () => recipients.filter((r) => r.revoked_at_unix === 0).length,
        [recipients],
    );
    /** The people count the address / rebuild sheets show (wave 10 E2).
     *  The operator row's count is read before a person is added on this
     *  page; the list is what add and remove reload. The row's count only
     *  until the list has been read. */
    const peopleNow = recipientsRead ? liveRecipientCount : (operator?.live_recipient_count ?? 0);

    const commitRename = useCallback(async () => {
        const r = await action.run(
            'rename',
            () => Wizard.setOperatorNickname(operatorId, draftName.trim()),
            { ok: t('pub.fb.renamed'), fail: t('pub.fb.renamed.fail') },
        );
        if (r.ok) {
            setRenaming(false);
            await reloadOperator();
        }
    }, [action.run, draftName, operatorId, reloadOperator, t]);

    // ---- mgmt-plane action wrapper ------------------------------------

    // Every call that reaches the box goes through here. withHelperIp
    // already re-detects and retries once; this adds the *user-visible*
    // last resort — a card with an editable address — instead of the old
    // behaviour, which was an inertly disabled button and a hint saying
    // "need helper IP".
    const runMgmt: MgmtRunner = useCallback(
        async (fn, setErr, onRaw, opts) => {
            setErr(null);
            try {
                await withHelperIp(operatorId, fn, opts);
                setIpRepair(null);
                return true;
            } catch (e) {
                onRaw?.(e);
                // HELPER-IP-IN-UNDONE: the inner code of an undone
                // address move opens the same repair card.
                if (helperIpCode(e) !== null) {
                    const detected = await detectPublicIp();
                    setIpDraft(detected?.ip ?? '');
                    setIpRepair({ retry: () => runMgmt(fn, setErr, onRaw, opts) });
                }
                // Plain words first, then the relay's own words under
                // them. The raw tail is not noise: for a relay too old
                // to do something it names which half was refused, and
                // for changed keys it names which key — the bit a
                // maintainer needs and the bit a user can forward. But
                // it is never the sentence.
                setErr(failureBlock(t, e));
                return false;
            }
        },
        [operatorId, t],
    );

    /** `runMgmt` for an action that reports through the banner: the
     *  same helper-address repair, but it throws the untouched error so
     *  `action.run` can explain it. */
    const viaMgmt = useCallback(
        <T,>(fn: () => Promise<T>) =>
            async (): Promise<T> => {
                const out: { v?: T } = {};
                const raw: { e: unknown } = { e: null };
                const ok = await runMgmt(
                    async () => {
                        out.v = await fn();
                    },
                    () => {},
                    (e) => {
                        raw.e = e;
                    },
                );
                if (!ok) throw raw.e;
                return out.v as T;
            },
        [runMgmt],
    );

    const onIpRetry = useCallback(async () => {
        if (!ipRepair) return;
        setIpBusy(true);
        try {
            const typed = ipDraft.trim();
            if (typed) await setHelperIpManually(operatorId, typed);
            const ok = await ipRepair.retry();
            if (ok) {
                // The retry re-ran only the call to the relay, not
                // whatever the original button did afterwards — so
                // re-read everything it could have changed, and say it
                // worked.
                await Promise.all([
                    reloadOperator(),
                    reloadRecipients(),
                    reloadArtifacts(),
                ]);
                setFreshTick((n) => n + 1);
                action.report('ip', 'ok', t('pub.fb.retry_ok'));
            } else {
                action.report('ip', 'fail', t('pub.helper_ip.stale'));
            }
        } catch (e) {
            const f = explainFailure(t, e);
            action.report('ip', 'fail', f.message, f.detail);
        } finally {
            setIpBusy(false);
        }
    }, [
        action.report,
        ipDraft,
        ipRepair,
        operatorId,
        reloadArtifacts,
        reloadOperator,
        reloadRecipients,
        t,
    ]);

    // ---- artifact actions ---------------------------------------------

    const sharedArtifact = artifacts.find((a) => a.kind === 'shared_sbp') ?? null;
    const rawArtifact = artifacts.find((a) => a.kind === 'raw_sbp') ?? null;
    const people = useMemo(
        () => joinPeople(recipients, artifacts),
        [recipients, artifacts],
    );
    // "New files for everyone" after a removal (refile/): when to offer it.
    // Open, and why: the standby code, or (from an update switch) the
    // new way to get updates.
    const [refileOpen, setRefileOpenRaw] = useState<false | 'code' | 'updates'>(false);
    const setRefileOpen = (open: boolean | 'code' | 'updates') =>
        setRefileOpenRaw(open === true ? 'code' : open);
    // The list of a sheet closed half way, per relay, for the page's life.
    const [refileKept, setRefileKept] = useState<Record<number, RefileKept | null>>({});
    const refile = useRefileOffer(operatorId, liveRecipientCount, sharedArtifact?.exists === true, provisioned);

    /** "Send" hands the file to the system: the share menu on a phone,
     *  the file's folder on a computer. Daal cannot know whether the
     *  person then actually sent it, so the result says what DID happen
     *  — the file is ready and a window opened — and not "sent". */
    const onShareShared = useCallback(async () => {
        await action.run(
            'everyone:send',
            () => Wizard.shareInvite(operatorId, friendlyName),
            // The share sheet itself is the answer: no toast on success.
            { ok: null, fail: t('pub.fb.send.fail') },
        );
    }, [action.run, friendlyName, operatorId, t]);

    const onSaveShared = useCallback(async () => {
        const name = `${friendlyName}.sbp`;
        await action.run(
            'everyone:save',
            () => Wizard.saveSharedSbpToDownloads(operatorId, name),
            {
                ok: (stored) => t('pub.fb.save.ok').replace('{name}', storedFileName(stored, name)),
                fail: t('pub.fb.save.fail'),
            },
        );
    }, [action.run, friendlyName, operatorId, t]);

    /** Copy the everyone file as pasteable text.
     *
     *  The other half of the paste lane: the client can already IMPORT
     *  a pasted file, but until this button there was no way inside any
     *  Daal app to PRODUCE one — the operator's only offline options
     *  were a QR (needs both people in one room) or a file (the thing
     *  the messenger bans). This is the affordance that still works on
     *  the day file transfer stops.
     *
     *  'shared' is deliberate and matches the QR button: the everyone
     *  file is the only one that can connect anybody.
     */
    const onCopyPasteable = useCallback(async () => {
        await action.run(
            'everyone:copy',
            async () => {
                const text = await Wizard.copyPasteable(operatorId, 'shared');
                await writeClipboardText(text);
            },
            { ok: t('pub.artifacts.copied'), fail: t('pub.fb.copy.fail') },
        );
    }, [action.run, operatorId, t]);

    /** Make the everyone file when it is missing from this device.
     *
     *  It runs the *same* destructive command as "Replace this file":
     *  `produce_shared_sbp` unconditionally revokes the shared `r0` user
     *  before re-minting it, which invalidates every everyone file
     *  already handed out. It used to be the one unguarded caller, gated
     *  purely on whether the staged file happened to exist — and file
     *  existence is not a proxy for "nothing has been distributed": the
     *  staging dir is wiped by panic-wipe, skipped by app-data restores,
     *  and cleanable by hand while the whole family still holds working
     *  copies. In that state the screen said "missing — build it" and
     *  one tap silently killed every relative's connection.
     *
     *  So both paths confirm. The copy differs because the situations
     *  read differently to the user, but the warning is the same. */
    const onBuildShared = useCallback(async () => {
        const r = await action.run(
            'everyone:make',
            viaMgmt(() => Wizard.produceSharedSbp(operatorId)),
            { ok: t('pub.fb.everyone_made'), fail: t('pub.fb.everyone_made.fail') },
        );
        if (!r.ran) return;
        setConfirmBuild(false);
        if (r.ok) await reloadArtifacts();
    }, [action.run, operatorId, reloadArtifacts, t, viaMgmt]);

    /** Replace: re-mints the shared r0 user, which INVALIDATES every
     *  everyone file already distributed. Behind a confirm for exactly
     *  that reason.
     *
     *  The toast says the file was replaced; then Daal's own send sheet
     *  opens (Share / QR / Copy / Save), the same one the row's send
     *  icon opens (wave 10 E3: QR and Save matter to a family). */
    const onRotateShared = useCallback(async () => {
        const made = await action.run(
            'everyone:replace',
            viaMgmt(() => Wizard.produceSharedSbp(operatorId)),
            { ok: t('pub.fb.everyone_replaced'), fail: t('pub.fb.everyone_replaced.fail') },
        );
        if (!made.ran) return;
        setConfirmRotate(false);
        if (!made.ok) return;
        await reloadArtifacts();
        setSendFor('everyone');
    }, [action.run, operatorId, reloadArtifacts, t, viaMgmt]);

    const onResendSbpx = useCallback(
        async (path: string, label: string): Promise<boolean> => {
            const r = await action.run(
                `send:${path}`,
                () => Wizard.shareInviteSbpx(path, label),
                { ok: null, fail: t('pub.fb.send.fail') },
            );
            return r.ok;
        },
        [action.run, t],
    );

    /** The action the owner pressed four times. It always worked; it
     *  never said so. */
    /** D5: one person's own file as text. Only their phone can open it,
     *  and the note says so. */
    const onCopyPerson = useCallback(
        async (id: number): Promise<boolean> => {
            const r = await action.run(
                `copy:${id}`,
                async () => {
                    const text = await Wizard.copyPasteable(operatorId, recipientArtifact(id));
                    await writeClipboardText(text);
                },
                {
                    ok: t('pub.person.copied'),
                    fail: t('pub.fb.copy.fail'),
                },
            );
            return r.ok;
        },
        [action.run, operatorId, t],
    );

    const onSaveSbpx = useCallback(
        async (path: string, label: string): Promise<boolean> => {
            const name = `${label}.sbpx`;
            const r = await action.run(
                `save:${path}`,
                () => Wizard.saveSbpxToDownloads(path, name),
                {
                    ok: (stored) => t('pub.fb.save.ok').replace('{name}', storedFileName(stored, name)),
                    fail: t('pub.fb.save.fail'),
                },
            );
            return r.ok;
        },
        [action.run, t],
    );

    /** A person whose file never got written — the rewrite fails closed
     *  on a pre-Tier-2 box.
     *
     *  It calls `recipientRepackSbpx`, NOT `recipientProvision`. The
     *  latter has no upsert path: it burns a fresh `r<n>`, mints a
     *  second live user on the relay, and only then hits the roster's
     *  UNIQUE (operator_id, pubkey) constraint and errors — so every tap
     *  would leave another credential set on the box that this app can
     *  never see or revoke, counting against the 128-recipient cap. The
     *  repack re-mints the recipient's *existing* box user instead. */
    const onRebuildSbpx = useCallback(
        async (r: RecipientSummary) => {
            const res = await action.run(
                `remake:${r.id}`,
                viaMgmt(() => Wizard.recipientRepackSbpx(operatorId, r.id)),
                {
                    ok: t('pub.fb.person_file_made').replace('{name}', personLabel(r)),
                    fail: t('pub.fb.person_file_made.fail'),
                },
            );
            if (res.ok) {
                await Promise.all([reloadRecipients(), reloadArtifacts()]);
            }
        },
        [action.run, operatorId, reloadArtifacts, reloadRecipients, t, viaMgmt],
    );

    // ---- people actions -------------------------------------------------
    //
    // The sheets below keep their own busy flag and print a failure
    // inside the sheet, next to the button that caused it. What they
    // lacked was the other half: on success they simply closed. Each
    // one now says what it did.

    const addName = addDisplayName.trim();
    const addAddr = normalizeDaalAddress(addAddress);
    const addReady = addName !== '' && looksLikeDaalAddress(addAddr);

    const onAddSubmit = useCallback(async () => {
        if (!addReady) {
            if (!looksLikeDaalAddress(addAddr)) setAddError(t('pub.recipients.add.bad_address'));
            return;
        }
        setAddBusy(true);
        const got: { v: RecipientSummary | null } = { v: null };
        const ok = await runMgmt(async () => {
            const s = await Wizard.recipientProvision(operatorId, addAddr, addName);
            got.v = s;
            setRecipients((prev) => [s, ...prev]);
        }, setAddError);
        setAddBusy(false);
        if (ok) {
            setAddAddress('');
            setAddDisplayName('');
            // The sheet stays open on "{name} added" + "Send their file".
            setAdded(got.v);
            await reloadArtifacts();
            void recheckBackup();
        }
    }, [addAddr, addName, addReady, operatorId, recheckBackup, reloadArtifacts, runMgmt, t]);

    /** "Paste" next to the address: the clipboard, else the field. */
    const pasteAddress = useCallback(async () => {
        try {
            const text = await readClipboardText();
            if (text && text.trim()) {
                setAddAddress(normalizeDaalAddress(text));
                setAddError(null);
                return;
            }
        } catch {
            /* the web view would not read the clipboard: the field below */
        }
        setAddError(t('pub.person.add.paste_failed'));
        try {
            (document.querySelector('[data-field="person-address"]') as HTMLInputElement | null)?.focus();
        } catch {
            /* focus is a nicety */
        }
    }, [t]);

    const onRevokeConfirm = useCallback(async () => {
        if (!confirmRevoke) return;
        setRevokeBusy(true);
        const target = confirmRevoke.recipient;
        const ok = await runMgmt(async () => {
            const s = await Wizard.recipientRevoke(operatorId, target.id);
            setRecipients((prev) => prev.map((r) => (r.id === s.id ? s : r)));
        }, setRevokeError);
        setRevokeBusy(false);
        if (ok) {
            setConfirmRevoke(null);
            await reloadArtifacts();
            void recheckBackup();
            action.report(
                'person:revoke',
                'ok',
                t('pub.fb.access_removed').replace('{name}', personLabel(target)),
            );
            void refile.afterRemoval();
        }
    }, [action.report, confirmRevoke, operatorId, recheckBackup, refile.afterRemoval, reloadArtifacts, runMgmt, t]);

    const onRemoveConfirm = useCallback(async () => {
        if (!confirmRemove) return;
        const target = confirmRemove.recipient;
        setRemoveBusy(true);
        setRemoveError(null);
        try {
            await Wizard.recipientDelete(operatorId, target.id);
            setRecipients((prev) => prev.filter((r) => r.id !== target.id));
            setConfirmRemove(null);
            await reloadArtifacts();
            void recheckBackup();
            action.report(
                'person:remove',
                'ok',
                t('pub.fb.person_removed').replace('{name}', personLabel(target)),
            );
        } catch (e) {
            setRemoveError(failureBlock(t, e));
        } finally {
            setRemoveBusy(false);
        }
    }, [action.report, confirmRemove, operatorId, recheckBackup, reloadArtifacts, t]);

    // ---- after a restore (PB-1 / PB-2) ---------------------------------

    /** PB-1: the person's answer for one restored person the relay does
     *  not know. Stored by the shell, so it is asked once. */
    const onSettleAnswer = useCallback(
        async (p: RestoreUnsettledPerson, keep: boolean) => {
            const name = waitingLabel(p, recipients);
            const r = await action.run(
                `settle:${keep ? 'keep' : 'removed'}:${p.recipient_id}`,
                () => settleApi.restoreAnswer(operatorId, p.recipient_id, keep),
                {
                    ok: t(keep ? 'pub.restore_settle.done.keep' : 'pub.restore_settle.done.removed').replace(
                        /\{name\}/g,
                        name,
                    ),
                    fail: t('pub.restore_settle.failed'),
                },
            );
            if (!r.ok) return;
            await reloadUnsettled();
            await reloadRecipients();
            void recheckBackup();
            // Either answer changes what the relay check counts: the shell
            // leaves a waiting person out of "missing", so after "keep" she
            // is missing (and the renew banner must appear), after "was
            // removed" she is not expected at all. The shell dropped its
            // cached result; ask the relay again.
            void runHealth(true);
        },
        [action.run, operatorId, recheckBackup, recipients, reloadRecipients, reloadUnsettled, runHealth, t],
    );

    /** PB-2: remove a relay user this phone has no name for. */
    const onRelayOnlyConfirm = useCallback(async () => {
        if (!confirmRelayOnly) return;
        const user = confirmRelayOnly;
        setRelayOnlyBusy(true);
        const ok = await runMgmt(() => settleApi.relayOnlyRevoke(operatorId, user), setRelayOnlyError);
        setRelayOnlyBusy(false);
        if (!ok) return;
        setConfirmRelayOnly(null);
        setHealth((h) => withoutRelayOnly(h, user));
        action.report('relay-only:revoke', 'ok', t('pub.people.relay_only.done').replace(/\{user\}/g, user));
        void recheckBackup();
        void runHealth(true);
    }, [action.report, confirmRelayOnly, operatorId, recheckBackup, runHealth, runMgmt, t]);

    // ---- Wave 3 Step 7: rotations ---------------------------------------

    /** Re-key ONE recipient. The relay issues them a fresh credential
     *  across every inbound and cancels the old one; the roster row and
     *  their `.sbpx` are rebuilt in the same call.
     *
     *  Deliberately NOT the same control as "Change disguise" below.
     *  This is a targeted revocation — one person's file dies and
     *  everyone else is untouched — and the relay used to conflate it
     *  with re-keying the whole box, which would have taken every
     *  recipient down at once from a per-row button. */
    const onRotateCredsConfirm = useCallback(async () => {
        if (!confirmRotateCreds) return;
        const target = confirmRotateCreds;
        setRotateCredsBusy(true);
        // Boxed because runMgmt's callback returns void; a bare `let`
        // assigned inside it narrows to null for the compiler.
        const out: { v: RotateCredentialsSummary | null } = { v: null };
        const ok = await runMgmt(async () => {
            out.v = await Wizard.rotateCredentials(operatorId, target.name);
        }, setRotateCredsError);
        setRotateCredsBusy(false);
        if (ok && out.v) {
            setConfirmRotateCreds(null);
            setRotateCredsDone(out.v);
            await Promise.all([reloadRecipients(), reloadArtifacts()]);
        }
    }, [confirmRotateCreds, operatorId, reloadArtifacts, reloadRecipients, runMgmt]);

    /** Move the relay's cover hostname. Nobody's key changes — but every
     *  file already handed out pins the old hostname, so all of them die
     *  at once. Step 8 (remote pack replacement) does not exist, so the
     *  result panel has to send the user back up this page to rebuild
     *  and hand-deliver each file. */
    const onRotateTlsConfirm = useCallback(async () => {
        setRotateTlsBusy(true);
        const out: { v: RotateTlsSummary | null } = { v: null };
        // Read before the call, used by the result (S-2).
        const cover = mirrorsInPack === 0 ? noteCover(noteRow, Math.floor(Date.now() / 1000)) : null;
        setRotateTlsFacts({
            mirrors: mirrorsInPack,
            googleOnly,
            noteCovers: cover !== null,
            noteAnswer: cover ? tlsNoteAnswer(cover, liveRecipientCount) : null,
        });
        setRotateTlsErrCode(null);
        setRotateTlsUnsent(false);
        // A press may reach the relay and change the cover while its answer
        // is lost (even the app killed mid-press): mark the relay BEFORE the
        // press goes out. Until one succeeds, no later press says "not
        // changed". Kept per relay beyond this page (lib/disguiseMaybeSent.ts).
        const press = beginDisguisePress(operatorId);
        const ok = await runMgmt(
            async () => {
                out.v = await Wizard.rotateTls(operatorId);
            },
            setRotateTlsError,
            (e) => {
                setRotateTlsErrCode(classifyPublisherError(e));
                setRotateTlsUnsent(endDisguisePressFailed(operatorId, press, nothingSent(e)));
            },
            { autoRetry: false },
        );
        setRotateTlsBusy(false);
        if (ok) clearDisguiseMaybeSent(operatorId);
        if (ok && out.v) {
            setConfirmRotateTls(false);
            setRotateTlsDone(out.v);
            await Promise.all([reloadOperator(), reloadArtifacts(), reloadRecipients()]);
        }
    }, [googleOnly, liveRecipientCount, mirrorsInPack, noteRow, operatorId, reloadArtifacts, reloadOperator, reloadRecipients, runMgmt]);

    // Compare the list here with the list on the relay. (It was dead in
    // one shipped build: it passed pin: '' and validate_pin rejected it
    // before the call ever left the app.) A maintainer's check, so it
    // lives under Details — but it reaches the relay, takes seconds, and
    // used to answer in grey text at the top of the page.
    //
    // F10 (COMPARE-ALWAYS-DIFFERS): it compared Daal addresses here with
    // relay names there, so it always said "differ", in green. The wizard
    // compares by relay name now and never counts the everyone-file user
    // as a person; a difference is amber, never the success tick.
    const onSync = useCallback(async () => {
        await action.run(
            'details:compare',
            viaMgmt(async () => compareLine(t, await Wizard.recipientListRemote(operatorId), (x) => num(locale, x))),
            {
                warn: (c) => (c.kind === 'warn' ? c.message : null),
                ok: (c) => c.message,
                fail: t('pub.details.compare.fail'),
            },
        );
    }, [action.run, locale, operatorId, t, viaMgmt]);

    // ---- danger zone ---------------------------------------------------

    const onSaveRecoveryKey = useCallback(async () => {
        // The exported blob is the relay's raw Ed25519 signing key in
        // base64 — not encrypted — and it lands in the shared Downloads
        // collection, readable by any app with storage access and out
        // of reach of panic-wipe. That is a deliberate trade (the DWK
        // is non-exportable, so a factory reset otherwise destroys every
        // relay this device publishes, and there is no escrow), but it
        // is not one to make on an unannounced single tap.
        if (action.busy !== null) return;
        const yes = await confirm.ask({
            title: t('pub.danger.recovery.confirm.title'),
            body: t('pub.danger.recovery.confirm'),
            confirmLabel: t('pub.danger.recovery.confirm.go'),
            cancelLabel: t('common.cancel'),
        });
        if (!yes) return;
        await action.run(
            'danger:recovery',
            () =>
                Wizard.saveRecoveryKey(
                    operatorId,
                    `${friendlyName}-recovery.daalkey`,
                ),
            {
                ok: (path) => `${t('pub.danger.recovery.saved')} ${path}`,
                fail: t('pub.fb.recovery.fail'),
            },
        );
    }, [action.busy, action.run, confirm, friendlyName, operatorId, t]);

    /** What the teardown sheet is about to destroy. Detail can be
     *  rendered before the summary lands, so fall back to the id — the
     *  sheet still has to be able to name the relay. */
    const destroyTargetForRelay = useMemo(
        () => ({
            operatorId,
            name: title,
            // F20: a reserved address is never printed as the server.
            ...(operator ? destroyAddressesOf(operator) : { where: '', reserved: [] }),
            // The page says "The server is gone.": the sheet does not
            // say it keeps running (walk 2026-12-14).
            serverGone: health?.server === 'missing',
        }),
        [health?.server, operator, operatorId, title],
    );

    // ---- render --------------------------------------------------------

    // One badge, from the last check, else from the recorded state.
    const look = operator ? relayLook(operator, health) : null;
    const headerLook =
        look && !(provisioned && (!look.recordedOnly || look.labelKey === 'pub.relays.status.not_checked')) ? look : null;
    // People waiting for an answer after a restore are a question, not
    // "missing on the relay": neither the health line nor the banner may
    // invite a renew on their account.
    const healthShown = healthWithoutWaiting(health, waiting.length);
    const showRenew = renewBannerVisible(operator, healthShown, justRebuilt);
    const tlsVerdict = rotateTlsDone
        ? rotateTlsVerdict(rotateTlsDone, rotateTlsFacts?.mirrors ?? 0, {
              googleOnly: rotateTlsFacts?.googleOnly ?? false,
              noteCovers: rotateTlsFacts?.noteCovers ?? false,
          })
        : null;
    // The disguise confirm sheet: a no-mirror relay whose GitHub note is
    // real does not say "their apps cannot learn about it" (S-9).
    const tlsCover = mirrorsInPack === 0 ? noteCover(noteRow, Math.floor(Date.now() / 1000)) : null;
    // The certificate button (CERT-90D) is offered only where the disguise
    // confirm would say nobody needs a new file (review W3-3C-R3), which
    // includes a relay with no people yet (review W3-REP-APP-1) and no
    // file for everyone (review W3-LAST-APP-1).
    const certHeals = certHealsFor(
        mirrorsInPack,
        tlsCover !== null ? tlsNoteAnswer(tlsCover, liveRecipientCount).kind : null,
        recipientsRead ? liveRecipientCount : null,
        artifactsRead ? sharedArtifact?.exists === true : null,
    );
    // The disguise confirm's one line (CALM-TEXT 2, part C): C2/C3 the
    // state's line, C4 the helper's three answers, C1 the count. `everyone`:
    // the fixed sentence for the file for everyone follows (EF). `who`:
    // the line of who needs a file goes under Details.
    const tlsConfirm = ((): { line: string; everyone: boolean; who: boolean } => {
        const ef = sharedArtifact?.exists === true;
        const people = (n: number) =>
            countKey(t, 'pub.danger.rotate_tls.confirm.body', n).replace('{count}', num(locale, n));
        if (mirrorsInPack > 0) {
            return {
                line: t(googleOnly ? 'pub.danger.rotate_tls.confirm.body_fresh_google' : 'pub.danger.rotate_tls.confirm.body_fresh'),
                everyone: false,
                who: false,
            };
        }
        if (tlsCover) {
            const a = tlsNoteAnswer(tlsCover, liveRecipientCount);
            if (a.kind === 'nobody') {
                return ef
                    ? { line: '', everyone: true, who: false }
                    : { line: t('pub.danger.rotate_tls.confirm.body_fresh_google'), everyone: false, who: false };
            }
            if (a.kind === 'none') return { line: t('pub.danger.rotate_tls.confirm.count_none'), everyone: ef, who: false };
            if (a.kind === 'known') return { line: people(a.n), everyone: ef, who: true };
            return {
                line: t('pub.danger.address.confirm.note_heal').replace('{n}', num(locale, a.n)),
                everyone: ef,
                who: true,
            };
        }
        if (liveRecipientCount === 0) return { line: t('pub.danger.rotate_tls.confirm.count_none'), everyone: ef, who: false };
        return { line: people(liveRecipientCount), everyone: ef, who: false };
    })();
    // The disguise result (CALM-TEXT 2, part D). The title by state: the
    // relay did not confirm, then the same website as before, else changed.
    const tlsTitleKey = !rotateTlsDone
        ? 'pub.danger.rotate_tls.done.title'
        : rotateTlsDone.cover_sni_unknown
          ? 'pub.danger.rotate_tls.done.unknown'
          : rotateTlsDone.cover_sni !== '' && rotateTlsDone.cover_sni === rotateTlsDone.previous_cover_sni
            ? 'pub.danger.rotate_tls.done.title_same'
            : 'pub.danger.rotate_tls.done.title';
    // The people line: one element, red when the verdict is alarming
    // (never for the zero line). Null: no people line in this state.
    const tlsPeople = ((): { line: string; red: boolean; everyone: boolean; who: boolean; asks?: boolean } | null => {
        if (!rotateTlsDone || !tlsVerdict) return null;
        const base = 'pub.danger.rotate_tls.done';
        const v = tlsVerdict.verdictKey;
        const live = rotateTlsDone.live_recipients;
        const stale = rotateTlsDone.shared_pack_stale;
        const red = tlsVerdict.alarming;
        const disguisePeople = (n: number) =>
            countKey(t, 'pub.danger.rotate_tls.confirm.body', n).replace('{count}', num(locale, n));
        // D8: one line, nothing after it.
        if (v === `${base}.verdict.sign_failed`) return { line: t(v), red, everyone: false, who: false, asks: true };
        // The update did not go out (DR2-3): the step is the only thing
        // to do; D6 keeps its state in red.
        if (tlsVerdict.whyKey === `${base}.why.note_not_published`) {
            return v === `${base}.verdict.everyone`
                ? { line: t(`${base}.verdict.nobody_heals_itself_offline_meanwhile`), red, everyone: false, who: false }
                : null;
        }
        // Nobody on the list: the file for everyone, or the zero line.
        const zero = () =>
            stale
                ? { line: '', red, everyone: true, who: false, asks: true }
                : { line: t(`${base}.count_none`), red: false, everyone: false, who: false };
        // D5.
        if (v === `${base}.verdict.one_route_until_new_file`) {
            return live === 0 ? zero() : { line: disguisePeople(live), red, everyone: stale, who: false, asks: true };
        }
        // D6.
        if (v === `${base}.verdict.everyone`) {
            if (live === 0) return zero();
            return {
                line: countKey(t, `${base}.verdict.everyone`, live).replace('{count}', num(locale, live)),
                red,
                everyone: stale,
                who: false,
                asks: true,
            };
        }
        // D7: the answer read before the press.
        // Never read as "nobody" when it is missing: the ceiling of
        // everyone on the list is the safe answer.
        const a: TlsNoteAnswer = rotateTlsFacts?.noteAnswer ?? (live > 0 ? { kind: live === 1 ? 'known' : 'ceiling', n: live } : { kind: 'none', n: 0 });
        if (v === `${base}.verdict.one_route_until_new_file_note`) {
            if (a.kind === 'nobody') {
                return stale
                    ? { line: '', red, everyone: true, who: false, asks: true }
                    : { line: t(`${base}.verdict.nobody`), red, everyone: false, who: false };
            }
            if (a.kind === 'none') return zero();
            if (a.kind === 'known') return { line: disguisePeople(a.n), red, everyone: stale, who: true, asks: true };
            return {
                line: t('pub.danger.address.done.note_heal').replace('{n}', num(locale, a.n)),
                red,
                everyone: stale,
                who: true,
                asks: true,
            };
        }
        if (v === `${base}.verdict.everyone_note`) {
            if (a.kind === 'nobody') {
                return { line: t(`${base}.verdict.nobody_heals_itself_offline_meanwhile`), red, everyone: false, who: false };
            }
            return { line: t(v), red, everyone: stale, who: true, asks: true };
        }
        // D1 to D4: the verdict alone. D2: the upload step is the line.
        if (v === `${base}.verdict.nobody_heals_itself` && tlsVerdict.showUpload) return null;
        return { line: t(v), red, everyone: false, who: false };
    })();
    // The one step after the people line (PV-03): after a failed re-sign
    // (the condition the old step had), and on D6 where people cannot
    // connect until they get a file. Not where the update did not go out:
    // that state has its own step.
    const tlsStepDue =
        !!rotateTlsDone &&
        !!tlsVerdict &&
        (tlsVerdict.nextKey !== null ||
            (tlsVerdict.verdictKey === 'pub.danger.rotate_tls.done.verdict.everyone' &&
                rotateTlsDone.live_recipients > 0 &&
                tlsVerdict.whyKey !== 'pub.danger.rotate_tls.done.why.note_not_published'));
    // RR-06: the step names people, so only when someone is on the list.
    // With nobody on it, the file for everyone is the thing to replace:
    // its line is the step, unless the people line already says it.
    const tlsNext: string | null = !tlsStepDue
        ? null
        : rotateTlsDone!.live_recipients > 0
          ? 'pub.danger.rotate_tls.done.step'
          : rotateTlsDone!.shared_pack_stale && !tlsPeople?.everyone
            ? 'pub.danger.address.note_everyone'
            : null;
    // Saved files are old (PV-12): under Details only where the people
    // line already asks for new files; otherwise in view.
    const tlsLocalInView = !!tlsVerdict?.showLocalFiles && !tlsPeople?.asks;
    // A failed disguise press, split as FailureWithDetails does.
    const tlsErrCut = rotateTlsError ? rotateTlsError.indexOf('\n\n') : -1;
    const tlsFailedFirst =
        rotateTlsError !== null && !rotateTlsUnsent && (rotateTlsErrCode === null || rotateTlsErrCode === 'E_HELPER_IP_STALE');
    // The helper proved nothing was sent (one firewall window): the true
    // line, then the code's own sentence (wave 11 E2).
    const tlsUnchanged = rotateTlsError !== null && rotateTlsUnsent;
    const tlsErrHead =
        rotateTlsError && rotateTlsErrCode !== null
            ? tlsErrCut < 0
                ? rotateTlsError
                : rotateTlsError.slice(0, tlsErrCut)
            : '';
    const tlsErrTail = rotateTlsError && tlsErrCut >= 0 ? rotateTlsError.slice(tlsErrCut + 2).trim() : '';
    const relayGone = operator?.status === 'rebuild_failed';
    const askRestore = provisioned && settleCard(settle.unsettled) !== 'hidden';
    const backupState = backupCard(backupStatus);
    // A live relay that was never backed up is asked about too (SD-3).
    const backupStale =
        backupState === 'stale' || backupState === 'words' || (backupState === 'never' && provisioned);
    const wordsNew = provisioned && checkWords !== null && !wordsSeen;

    /** One notice at most (spec C7.2 §2), in this order. */
    // The restore question outranks renew: until it is answered nobody
    // gets a new file, and renewing would bring back someone the old
    // phone may have removed (PB-1). The changed words come before the
    // backup: "Not backed up" shows for every live relay with no backup
    // (SD-3), and a publisher who reads out the old words gets a "No"
    // on the family's phone. The words go on "Got it" (review 2C-R3).
    const notice: 'gone' | 'renew' | 'restore' | 'ip' | 'backup' | 'words' | 'keep' | null = relayGone
        ? 'gone'
        : askRestore
          ? 'restore'
          : showRenew
            ? 'renew'
            : ipRepair
              ? 'ip'
              : wordsNew
                ? 'words'
                : backupStale && onBackup
                  ? 'backup'
                  : keepFailing
                    ? 'keep'
                    : null;

    const everyoneExists = sharedArtifact?.exists === true;

    /** "Change the disguise", its confirm sheet. From the Danger zone and
     *  from the health card's certificate line (CERT-90D). */
    const openRotateTls = () => {
        setRotateTlsError(null);
        setRotateTlsErrCode(null);
        setRotateTlsUnsent(false);
        setConfirmRotateTls(true);
        // The GitHub switch can change on this page without a reload
        // (REV2-9): read the row again. Until it answers the sheet says
        // the safe sentence.
        setNoteRow(null);
        Addons.list(operatorId)
            .then((rows) => setNoteRow(gittagRow(Array.isArray(rows) ? rows : [])))
            .catch(() => setNoteRow(null));
    };

    const relayMenu: MenuItem[] = [
        {
            id: 'rename',
            label: t('pub.more.rename'),
            icon: 'edit',
            disabled: action.busy !== null,
            onSelect: () => {
                setDraftName(operator?.nickname ?? '');
                setRenaming(true);
            },
        },
        { id: 'everyone', label: t('pub.more.everyone'), icon: 'people', onSelect: () => setEveryoneOpen(true) },
        { id: 'keep', label: t('pub.more.keep'), icon: 'refresh', onSelect: () => setKeepOpen(true) },
        // NAME-HELLO: only a relay built with a site name has the switch.
        ...(provisioned && operator?.has_site_name === true
            ? [{ id: 'site-name', label: t('pub.more.sitename'), icon: 'globe' as const, onSelect: () => setSiteNameOpen(true) }]
            : []),
        ...(provisioned
            ? [{ id: 'test-relay', label: t('pub.more.testRelay'), icon: 'signal' as const, onSelect: () => setTestRelayOpen(true) }]
            : []),
        ...(onBackup ? [{ id: 'backup', label: t('pub.more.backup'), icon: 'shield' as const, onSelect: onBackup }] : []),
        ...(onAccounts ? [{ id: 'accounts', label: t('pub.accounts.title'), icon: 'key' as const, onSelect: onAccounts }] : []),
    ];

    const scrollToQuestion = () => {
        try {
            document.querySelector('[data-testid="restore-question"]')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' });
        } catch {
            /* scrolling is a nicety */
        }
    };

    /** The ways out for one person's file (send sheet). `sent` is told
     *  when a way worked: the share sheet opened, the code was shown and
     *  closed, the text copied, the file saved. */
    const personWays = (p: PersonRow, sent?: () => void) => {
        const id = p.recipient?.id ?? p.file?.recipient_id ?? null;
        const path = p.file?.path ?? '';
        const tick = (ok: boolean) => {
            if (ok) sent?.();
        };
        return {
            share: () => void onResendSbpx(path, p.label).then(tick),
            qr: () => {
                if (id != null) setQrSend({ artifact: recipientArtifact(id), name: p.label, onShown: sent });
            },
            copy: () => {
                if (id != null) void onCopyPerson(id).then(tick);
            },
            save: () => void onSaveSbpx(path, p.label).then(tick),
        };
    };
    /** Daal's send sheet for one person's file just made (the New file,
     *  renew and refile sheets): the same choices as the row's send icon,
     *  never the system share alone (wave 10 E3, wave 11 E1). It opens
     *  over the sheet that asked for it; `onSent` hears a way that worked. */
    const openSendFile = (key: string, id: number, path: string, label: string, onSent?: () => void) => {
        setSendFor({
            key,
            label,
            recipient: recipients.find((x) => x.id === id) ?? null,
            file: {
                kind: 'sbpx',
                path,
                exists: true,
                size_bytes: 0,
                modified_at_unix: 0,
                recipient_id: id,
                recipient_label: label,
            },
            revoked: false,
        });
        setSendSent(onSent ? { fn: onSent } : null);
    };
    const everyoneWays = {
        share: () => void onShareShared(),
        qr: () => setQrSend({ artifact: 'shared' as PackArtifact }),
        copy: () => void onCopyPasteable(),
        save: () => void onSaveShared(),
    };

    // "Keep files working (advanced)": a sub-page of the relay (C7.5).
    if (keepOpen) {
        return (
            <PageColumn>
                <PageHeader title={t('pub.keep.title')} back={{ label: title, onClick: () => setKeepOpen(false) }} />
                <FreshnessPanel t={t} operatorId={operatorId} reloadToken={freshTick} action={action} />
                <ActionToast t={t} outcome={action.outcome} onDismiss={action.dismiss} />
            </PageColumn>
        );
    }

    return (
        <PageColumn gap={20}>
            {/* ---------------- Header ---------------- */}
            <div style={{ display: 'grid', gap: 8 }}>
                {renaming ? (
                    <div style={{ display: 'grid', gap: 8, paddingBlockStart: 8 }}>
                        <Input
                            autoFocus
                            value={draftName}
                            onChange={(e) => setDraftName(e.target.value)}
                            placeholder={t('pub.relays.rename.placeholder')}
                            aria-label={t('pub.more.rename')}
                            onKeyDown={(e) => {
                                if (e.key === 'Enter') void commitRename();
                                else if (e.key === 'Escape') setRenaming(false);
                            }}
                        />
                        <div style={{ display: 'flex', gap: 8 }}>
                            <ActionButton
                                action={action}
                                k="rename"
                                busyLabel={t('pub.fb.saving')}
                                onClick={() => void commitRename()}
                                dataButton="rename-save"
                            >
                                {t('common.save')}
                            </ActionButton>
                            <Button
                                variant="ghost"
                                onClick={() => setRenaming(false)}
                                disabled={action.busy !== null}
                            >
                                {t('common.cancel')}
                            </Button>
                        </div>
                    </div>
                ) : (
                    <PageHeader
                        title={title}
                        // The system Back does the same (PublisherPage
                        // registers this page with lib/backStack.ts).
                        back={{ label: t('pub.relays.title'), onClick: onBack }}
                        // One badge per screen for one fact: while the health
                        // card is on the page it carries "Working / Not
                        // working / Not checked"; the header keeps only the
                        // states the card does not show (Unfinished, Server
                        // gone, Retired).
                        badge={headerLook ? <RelayBadge t={t} look={headerLook} pulse={false} /> : undefined}
                        actions={<OverflowMenu label={t('ui.more')} title={title} items={relayMenu} dataButton="relay-more" />}
                    />
                )}

                {/* A page that could not load says so here, in plain
                    words with the relay's own words under them. Results
                    of things the person DID are in the toast. */}
                {error && <FailureWithDetails t={t} block={error} dataButton="relay-error-details" />}
            </div>

            {/* ---------------- One notice at most ---------------- */}

            {/* THE RELAY IS GONE. Never folded away: every section below
                offers an action against a server that no longer exists. */}
            {notice === 'gone' && <RelayGonePanel t={t} operatorId={operatorId} />}

            {/* D2: the server is new, so every file handed out stopped
                working. One action renews them all. */}
            {notice === 'renew' && (
                <RenewBanner
                    t={t}
                    text={renewBannerText(operator, healthShown, justRebuilt)}
                    onRenew={() => setRenewOpen(true)}
                />
            )}

            {/* PB-1: restored from a backup, and the relay no longer knows
                some people on the list. Asked by name, nothing chosen. */}
            {notice === 'restore' && (
                <RestoreQuestionCard
                    t={t}
                    unsettled={settle.unsettled}
                    recipients={recipients}
                    action={action}
                    onAnswer={(p, keep) => void onSettleAnswer(p, keep)}
                    onCheckAgain={() => void runHealth(true)}
                />
            )}

            {/* Last-resort helper-IP repair. Never a gate: by the time
                this renders, the action has already tried a fresh
                detection and one silent retry. */}
            {notice === 'ip' && ipRepair && (
                <Notice
                    tone="warn"
                    testId="ip-repair"
                    title={t('pub.helper_ip.title')}
                    action={
                        <div style={{ display: 'grid', gap: 8, width: '100%' }}>
                            <Input
                                value={ipDraft}
                                onChange={(e) => setIpDraft(e.target.value)}
                                placeholder={t('pub.helper_ip.placeholder')}
                                style={{ fontFamily: 'var(--font-mono)' }}
                                dir="ltr"
                            />
                            <div style={{ display: 'flex', gap: 8 }}>
                                <Button onClick={() => void onIpRetry()} disabled={ipBusy} dataButton="ip-retry">
                                    {ipBusy ? t('pub.helper_ip.retrying') : t('pub.helper_ip.retry')}
                                </Button>
                                <Button variant="ghost" onClick={() => setIpRepair(null)} disabled={ipBusy}>
                                    {t('common.cancel')}
                                </Button>
                            </div>
                        </div>
                    }
                />
            )}

            {/* D1: a change here made the backup out of date. SD-3: or
                there never was one. */}
            {notice === 'backup' && onBackup && (
                <Notice
                    tone="warn"
                    testId="backup-card"
                    title={t(backupState === 'never' ? 'pub.backup.badge.never' : 'pub.backup.badge.stale')}
                    // CALM-TEXT: the title is the state, the button the
                    // step; no line (the Backup page says the old-words case).
                    action={
                        <Button size="compact" variant="secondary" onClick={onBackup} dataButton="backup">
                            {t('pub.backup.card.make')}
                        </Button>
                    }
                />
            )}

            {/* WORDS-mismatch: this relay was set up before the words
                changed. Shown once, until "Got it". */}
            {notice === 'words' && checkWords && (
                <Notice
                    tone="warn"
                    testId="check-words-changed"
                    title={t('pub.words.changed.title')}
                    action={
                        <div style={{ display: 'grid', gap: 10, width: '100%' }}>
                            <CheckWords
                                en={checkWords.en_words}
                                fa={checkWords.fa_words}
                                locale={locale}
                                labelEn={t('wiz.keys.en_label')}
                                labelFa={t('wiz.keys.fa_label')}
                                size="compact"
                            />
                            <div>
                                <Button
                                    size="compact"
                                    variant="secondary"
                                    onClick={() => {
                                        markCheckWordsSeen(operatorId);
                                        setWordsSeen(true);
                                    }}
                                    dataButton="words-seen"
                                >
                                    {t('pub.words.changed.ok')}
                                </Button>
                            </div>
                        </div>
                    }
                />
            )}

            {/* C7.5: only when a refresh address IS set up and failed. */}
            {notice === 'keep' && (
                <Notice
                    tone="warn"
                    testId="keep-failing"
                    title={t('pub.keep.failing')}
                    action={
                        <Button size="compact" variant="secondary" onClick={() => setKeepOpen(true)} dataButton="keep-open">
                            {t('pub.keep.open')}
                        </Button>
                    }
                />
            )}

            {/* D3: is it working, as far as this phone can tell. */}
            {provisioned && (
                <HealthPanel
                    t={t}
                    health={healthShown}
                    busy={healthBusy}
                    failed={healthFailed}
                    now={nowUnix()}
                    onCheck={() => void runHealth(true, true)}
                    onRenew={notice === 'renew' ? undefined : () => setRenewOpen(true)}
                    bannerKey={notice === 'renew' ? renewBannerText(operator, healthShown, justRebuilt).key : undefined}
                    onCertFix={dangerBusy || rotateTlsBusy ? undefined : openRotateTls}
                    certHeals={certHeals}
                />
            )}

            {/* BOUND-UNUSED-FIP: an old address a move or a switch to the
                standby left attached still costs money; give it back here
                as on the Relays list (design-2G S1). */}
            {provisioned && (
                <RelayKeptCard
                    t={t}
                    operatorId={operatorId}
                    kept={Array.isArray(operator?.kept_addresses) ? operator.kept_addresses : []}
                    canAct={operator?.status === 'provisioned'}
                    action={action}
                    onChanged={() => void reloadOperator()}
                />
            )}

            {/* ---------------- People ---------------- */}
            <PeopleSection
                waiting={waitingSet}
                onWaitingTap={scrollToQuestion}
                relayOnly={relayOnlyRows(health, recipients)}
                onRemoveRelayOnly={(u) => {
                    setRelayOnlyError(null);
                    setConfirmRelayOnly(u);
                }}
                t={t}
                action={action}
                loading={loading}
                people={people}
                onAdd={() => {
                    setAddError(null);
                    setAdded(null);
                    setShowAdd(true);
                }}
                onSend={(p) => setSendFor(p)}
                onRemake={(r) => void onRebuildSbpx(r)}
                // Re-key this one person. Its whole blast radius is one
                // file; the relay-wide change lives in the danger zone.
                onReplace={(r, why) => {
                    setRotateCredsError(null);
                    setRotateForTest(why === 'test');
                    setConfirmRotateCreds(r);
                }}
                updatePlace={
                    updatePlaceOn === null
                        ? null
                        : { missing: !updatePlaceOn, onTurnOn: () => setTurnOnUpdates((n) => n + 1) }
                }
                onRemoveAccess={(r) => {
                    setRevokeError(null);
                    setConfirmRevoke({ recipient: r });
                }}
                // Once access is removed (the relay has forgotten them)
                // the row can be cleared from the list.
                onRemoveFromList={(r) => {
                    setRemoveError(null);
                    setConfirmRemove({ recipient: r });
                }}
                everyone={
                    everyoneExists
                        ? {
                              onSend: () => setSendFor('everyone'),
                              onAbout: () => setEveryoneOpen(true),
                              // E4: it names an address the relay left.
                              behind: sharedArtifact?.file_behind === true,
                              onReplace: () => setConfirmRotate(true),
                          }
                        : null
                }
                // "Links for other apps" on the person's ⋯.
                onLinks={(r) => setLinksFor(r)}
                // While the renew banner shows, its «فایل تازه برای همه» is
                // the safe action; the harsher refile of the same name is
                // not offered beside it.
                onRefile={refile.available && notice !== 'renew' ? () => setRefileOpen(refile.reason) : undefined}
                notice={
                    refile.nudge && notice !== 'renew' ? (
                        <RefileOffer
                            t={t}
                            reason={refile.reason}
                            onOpen={() => {
                                refile.dismiss();
                                setRefileOpen(refile.reason);
                            }}
                            onDismiss={refile.dismiss}
                        />
                    ) : undefined
                }
            />
            {refileOpen && (
                <RefileSheet
                    t={t}
                    operatorId={operatorId}
                    relayName={title}
                    reason={refileOpen}
                    kept={refileKept[operatorId] ?? null}
                    onKeep={(k) => setRefileKept((prev) => ({ ...prev, [operatorId]: k }))}
                    people={people.filter((p) => !p.revoked && p.recipient).map((p) => p.label)}
                    mgmt={viaMgmt}
                    onChanged={() => void Promise.all([reloadRecipients(), reloadArtifacts()])}
                    onSend={(r, sent) => openSendFile(`refile${r.id}`, r.id, r.path, r.label, sent)}
                    onClose={() => setRefileOpen(false)}
                />
            )}

            {/* ---------------- More protection ----------------
                Three switches that keep people connecting when the
                relay is blocked. All off by default. */}
            {provisioned && (
                <AddonsSection
                    t={t}
                    operatorId={operatorId}
                    // After an update-note switch goes on, the people who
                    // already have a file need a new one; the refile sheet
                    // makes them (not for a relay with a file for everyone).
                    onNewFiles={
                        liveRecipientCount > 0 && sharedArtifact?.exists !== true ? () => setRefileOpen('updates') : undefined
                    }
                    everyoneFile={sharedArtifact?.exists === true}
                    people={liveRecipientCount}
                    // A switch to the standby moves the address people's
                    // files name: their rows read again (PERSON-READY-AFTER-CHANGE).
                    onRelayChanged={() => {
                        void Promise.all([reloadOperator(), reloadArtifacts(), reloadRecipients()]);
                        recheckAfterChange();
                    }}
                    onRows={(rows) =>
                        setUpdatePlaceOn(rows.some((r) => (r.kind === 'google' || r.kind === 'gittag') && r.state === 'ready'))
                    }
                    // Who needs a new file moves with a note switch: the
                    // rows read again (finding b).
                    onSwitched={() => void reloadRecipients()}
                    turnOnUpdates={turnOnUpdates}
                />
            )}

            {/* ---------------- Server (L7) ----------------
                What a maintainer asks about and a family member never
                does: data, no explaining lines. */}
            <Disclosure variant="card" summary={t('pub.details.title')} dataButton="relay-details">
                <div>
                    <ListRow
                        title={t('pub.details.server')}
                        subtitle={
                            <span style={MONO} dir="ltr">
                                {operator
                                    ? [
                                          operator.public_ip ||
                                              operator.public_ipv6 ||
                                              t('pub.relays.no_ip'),
                                          [operator.provider, operator.server_type, operator.region]
                                              .filter(Boolean)
                                              .join(sep()),
                                      ]
                                          .filter(Boolean)
                                          .join(sep())
                                    : ''}
                            </span>
                        }
                        wrapSubtitle
                    />
                    {operator && (
                        <ListRow
                            title={t('pub.details.created')}
                            subtitle={formatDate(locale, operator.last_provisioned_at_unix || operator.created_at_unix)}
                            wrapSubtitle
                        />
                    )}
                    {/* The custody tier, stated plainly. device_custody.rs
                        is explicit that these strings carry the security
                        promise, so we never print the hardware line on a
                        device that fell back to a weaker tier. The key's
                        hex is data under the same row (L13: no
                        "fingerprint" label). */}
                    {(custody || operator?.publisher_pub_hex) && (
                        <ListRow
                            title={t('pub.details.key')}
                            subtitle={
                                <span style={{ display: 'grid', gap: 3 }}>
                                    {custody && <span>{t(custodyLabelKey(custody.level))}</span>}
                                    {operator?.publisher_pub_hex && (
                                        <span style={MONO} dir="ltr">
                                            {operator.publisher_pub_hex}
                                        </span>
                                    )}
                                </span>
                            }
                            wrapSubtitle
                        />
                    )}
                    {rawArtifact?.exists && (
                        <ListRow
                            title={t('pub.details.signed_file')}
                            subtitle={
                                <span>
                                    <span style={MONO} dir="ltr">
                                        {baseName(rawArtifact.path)}
                                    </span>
                                    {rawArtifact.modified_at_unix > 0 && (
                                        <>
                                            {sep()}
                                            {formatDate(locale, rawArtifact.modified_at_unix, 'dayTime')}
                                        </>
                                    )}
                                </span>
                            }
                            wrapSubtitle
                        />
                    )}
                    <ListRow
                        title={t('pub.details.compare')}
                        stack
                        trailing={
                            <ActionButton
                                action={action}
                                k="details:compare"
                                busyLabel={t('pub.fb.checking')}
                                variant="secondary"
                                size="sm"
                                onClick={() => void onSync()}
                                dataButton="compare"
                            >
                                {t('pub.details.compare.action')}
                            </ActionButton>
                        }
                        last
                    />
                </div>
            </Disclosure>

            {/* ---------------- Danger zone ---------------- */}
            <Disclosure
                variant="card"
                tone="danger"
                icon="shieldAlert"
                summary={t('pub.danger.title')}
                dataButton="danger-zone"
                defaultOpen={rebuild === 'same'}
            >
                <div>
                    {/* The rotation recommender: above the rungs, because it
                        is the question you ask before you choose one. It
                        never rotates anything. */}
                    <RotationAdvice
                        t={t}
                        operatorId={operatorId}
                        reloadToken={freshTick}
                        health={healthShown}
                        inUse={[operator?.public_ip ?? '', operator?.public_ipv6 ?? '']}
                    />
                    {/* The plain key file: developer tools only (PB-21,
                        decision 4). Everyone else uses the encrypted
                        backup (the page's ⋯ menu). */}
                    {devMode && (
                        <ListRow
                            title={t('pub.danger.recovery.title')}
                            // One layout for the drawer's rows (CALM-TEXT OE-03 f).
                            stack={false}
                            trailing={
                                <ActionButton
                                    action={action}
                                    k="danger:recovery"
                                    busyLabel={t('pub.fb.saving')}
                                    variant="secondary"
                                    aria-label={t('pub.danger.recovery.title')}
                                    onClick={() => void onSaveRecoveryKey()}
                                    dataButton="recovery-key"
                                >
                                    {t('pub.danger.recovery.action')}
                                </ActionButton>
                            }
                        />
                    )}
                    {/* Relay-wide (L2). It does NOT invalidate every file:
                        it costs the one route that carries the cover host. */}
                    <ListRow
                        title={t('pub.danger.rotate_tls.title')}
                        subtitle={t('pub.danger.rotate_tls.body')}
                        // One layout for the drawer's rows (CALM-TEXT OE-03 f).
                        stack={false}
                        wrapSubtitle
                        trailing={
                            <Button
                                variant="danger"
                                leading="refresh"
                                aria-label={t('pub.danger.rotate_tls.title')}
                                onClick={(e) => {
                                    e.stopPropagation();
                                    openRotateTls();
                                }}
                                disabled={dangerBusy || rotateTlsBusy}
                                dataButton="rotate-tls"
                            >
                                {t('pub.danger.rotate_tls.action')}
                            </Button>
                        }
                    />
                    {/* L3: keeps the server, its keys and everyone's
                        credentials — only the address people dial moves. */}
                    <AddressSwap
                        t={t}
                        operatorId={operatorId}
                        relayLabel={title}
                        currentFloatingIpId={operator?.floating_ip_id ?? ''}
                        canReserve={operator?.can_reserve_address ?? false}
                        canBindAddress={health?.can_bind_address ?? null}
                        mirrorsInPack={mirrorsInPack}
                        liveRecipients={peopleNow}
                        everyoneFile={sharedArtifact?.exists === true}
                        googleOnly={googleOnly}
                        locale={locale}
                        disabled={dangerBusy || rotateTlsBusy}
                        runMgmt={runMgmt}
                        onDone={() => {
                            void reloadOperator();
                            void reloadArtifacts();
                            void reloadRecipients();
                            recheckAfterChange();
                            setFreshTick((n) => n + 1);
                        }}
                    />
                    {/* L4–L6 delete the server; below them, the one action
                        that ends the relay for good. */}
                    <RelayRebuild
                        t={t}
                        operatorId={operatorId}
                        relayLabel={title}
                        // The name every filename this screen produces
                        // already uses, so the string the operator is
                        // asked to type is one they have seen.
                        confirmPhrase={friendlyName}
                        provider={operator?.provider ?? ''}
                        currentRegion={operator?.region ?? ''}
                        serverType={operator?.server_type ?? ''}
                        currentProfile={operator?.toolbox_profile ?? ''}
                        servedFamilies={operator?.served_families ?? []}
                        mirrorsInPack={mirrorsInPack}
                        liveRecipients={peopleNow}
                        everyoneFile={sharedArtifact?.exists === true}
                        googleOnly={googleOnly}
                        disabled={dangerBusy || rotateTlsBusy}
                        runMgmt={runMgmt}
                        onDone={() => {
                            setJustRebuilt(true);
                            void reloadOperator();
                            void reloadArtifacts();
                            void reloadRecipients();
                            recheckAfterChange();
                            setFreshTick((n) => n + 1);
                        }}
                        onRenew={() => setRenewOpen(true)}
                        locale={locale}
                        // The wizard's "Rebuild <relay>": the sheet opens
                        // on "Same place" once the relay is read.
                        startMode={rebuild === 'same' && operator ? 'L2' : undefined}
                        onStartClosed={onRebuildShown}
                    />
                    <ListRow
                        title={t('pub.danger.decommission.title')}
                        stack={false}
                        trailing={
                            <Button
                                variant="danger"
                                aria-label={t('pub.danger.decommission.title')}
                                onClick={(e) => {
                                    e.stopPropagation();
                                    setConfirmDestroy(true);
                                }}
                                disabled={dangerBusy}
                                dataButton="relay-remove"
                            >
                                {t('pub.relays.decommission')}
                            </Button>
                        }
                        last
                    />
                </div>
            </Disclosure>

            {/* The answer to every tap. Pinned to the screen, above any
                open sheet, so it is seen wherever the page is scrolled. */}
            <ActionToast t={t} outcome={action.outcome} onDismiss={action.dismiss} />

            {/* ---------------- Sheets ---------------- */}

            {showAdd && (
                <Sheet
                    title={added ? undefined : t('pub.recipients.add.title')}
                    onClose={() => {
                        if (!addBusy) {
                            setShowAdd(false);
                            setAdded(null);
                        }
                    }}
                    width={480}
                    footer={
                        added ? undefined : (
                            <Button
                                onClick={() => void onAddSubmit()}
                                disabled={addBusy || !addReady}
                                dataButton="add-submit"
                            >
                                {addBusy
                                    ? addingLabel(t, locale, addElapsed)
                                    : t('pub.recipients.add.submit')}
                            </Button>
                        )
                    }
                >
                    {added ? (
                        <div
                            data-testid="person-added"
                            style={{ display: 'grid', gap: 12, justifyItems: 'center', textAlign: 'center', padding: '8px 0' }}
                        >
                            <StateIcon state="ok" size={48} />
                            <div style={{ fontFamily: 'var(--font-display)', fontSize: 20, color: 'var(--fg)' }}>
                                {t('pub.person.added').replace('{name}', personLabel(added))}
                            </div>
                            <div style={{ display: 'grid', gap: 4, justifyItems: 'center' }}>
                                <Button
                                    leading="share"
                                    dataButton="send-their-file"
                                    onClick={() => {
                                        const p = people.find((x) => x.recipient?.id === added.id) ?? null;
                                        setShowAdd(false);
                                        setAdded(null);
                                        if (p && personStateOf(p) === 'ready') setSendFor(p);
                                        else if (p?.recipient) void onRebuildSbpx(p.recipient);
                                    }}
                                >
                                    {t('pub.person.send_their')}
                                </Button>
                                <Button
                                    variant="link"
                                    dataButton="add-later"
                                    onClick={() => {
                                        setShowAdd(false);
                                        setAdded(null);
                                    }}
                                >
                                    {t('pub.person.later')}
                                </Button>
                            </div>
                        </div>
                    ) : (
                        <div style={{ display: 'grid', gap: 12 }}>
                            <label style={{ display: 'grid', gap: 6 }}>
                                <span style={LABEL}>{t('pub.person.add.name')}</span>
                                <Input
                                    autoFocus
                                    data-field="person-name"
                                    dir="auto"
                                    value={addDisplayName}
                                    onChange={(e) => setAddDisplayName(e.target.value)}
                                    disabled={addBusy}
                                />
                            </label>
                            <label style={{ display: 'grid', gap: 6 }}>
                                <span style={LABEL}>{t('pub.recipients.add.address')}</span>
                                <span style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                                    <Input
                                        data-field="person-address"
                                        value={addAddress}
                                        onChange={(e) => {
                                            setAddAddress(e.target.value);
                                            setAddError(null);
                                        }}
                                        onBlur={() => setAddAddress((a) => normalizeDaalAddress(a))}
                                        placeholder="daal1…"
                                        dir="ltr"
                                        disabled={addBusy}
                                        autoCapitalize="off"
                                        autoCorrect="off"
                                        spellCheck={false}
                                        style={{ fontFamily: 'var(--font-mono)', flex: 1, minWidth: 0 }}
                                    />
                                    <Button
                                        variant="secondary"
                                        leading="paste"
                                        onClick={(e) => {
                                            e.preventDefault();
                                            void pasteAddress();
                                        }}
                                        disabled={addBusy}
                                        dataButton="paste-address"
                                    >
                                        {t('ui.paste')}
                                    </Button>
                                </span>
                            </label>
                            <div style={{ fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 }}>
                                {t('pub.person.add.where')}
                            </div>
                            {addAddress.trim() !== '' && !looksLikeDaalAddress(addAddress) && !addBusy && (
                                <div style={{ fontSize: 13, color: 'var(--amber)', lineHeight: 1.5 }} data-testid="bad-address">
                                    {t('pub.recipients.add.bad_address')}
                                </div>
                            )}
                            {/* While the add is in flight, say that the app
                                is alive: the round-trip takes ~30 s. */}
                            {addBusy && (
                                <div style={{ fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 }}>
                                    {t('pub.recipients.adding_detail')}
                                </div>
                            )}
                            {addError && <FailureWithDetails t={t} block={addError} dataButton="add-error-details" />}
                        </div>
                    )}
                </Sheet>
            )}

            {siteNameOpen && operator && (
                <SiteNameSheet
                    t={t}
                    operatorId={operatorId}
                    on={operator.hello_name_on !== false}
                    onClose={() => setSiteNameOpen(false)}
                    onChanged={() => {
                        void reloadOperator();
                        void reloadArtifacts();
                        void recheckBackup();
                    }}
                />
            )}
            {testRelayOpen && (
                <TestRelaySheet
                    t={t}
                    operatorId={operatorId}
                    onClose={() => setTestRelayOpen(false)}
                    onOpenReport={() => {
                        setTestRelayOpen(false);
                        setReportOpen(true);
                    }}
                    onChanged={() => {
                        void reloadArtifacts();
                        void recheckBackup();
                    }}
                />
            )}

            {reportOpen && <ReportViewer t={t} onClose={() => setReportOpen(false)} />}

            {everyoneOpen && (
                <EveryoneFileSheet
                    t={t}
                    action={action}
                    file={sharedArtifact}
                    onSend={() => {
                        setEveryoneOpen(false);
                        setSendFor('everyone');
                    }}
                    onMake={() => setConfirmBuild(true)}
                    onReplace={() => setConfirmRotate(true)}
                    onClose={() => setEveryoneOpen(false)}
                />
            )}

            {confirm.node}

            {confirmRotate && (
                <ReplaceEveryoneSheet
                    t={t}
                    action={action}
                    onCancel={() => setConfirmRotate(false)}
                    onConfirm={() => void onRotateShared()}
                />
            )}

            {confirmBuild && (
                <Sheet
                    title={t('pub.artifacts.shared.build.title')}
                    onClose={() => {
                        if (action.busy === null) setConfirmBuild(false);
                    }}
                    width={480}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setConfirmBuild(false)}
                                disabled={action.busy !== null}
                            >
                                {t('common.cancel')}
                            </Button>
                            <ActionButton
                                action={action}
                                k="everyone:make"
                                busyLabel={t('pub.artifacts.building')}
                                onClick={() => void onBuildShared()}
                            >
                                {t('pub.everyone.make')}
                            </ActionButton>
                        </span>
                    }
                >
                    {/* "The file is missing" and "nothing has been handed
                        out" are not the same statement. Building re-mints
                        r0 either way, so say what that costs first. */}
                    <div style={{ fontSize: 14, color: 'var(--fg)', lineHeight: 1.55 }}>
                        {t('pub.artifacts.shared.build.body')}
                    </div>
                </Sheet>
            )}

            {confirmRevoke && (
                <Sheet
                    title={t('pub.recipients.revoke.title').replace('{name}', personLabel(confirmRevoke.recipient))}
                    onClose={() => {
                        if (!revokeBusy) setConfirmRevoke(null);
                    }}
                    width={480}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setConfirmRevoke(null)}
                                disabled={revokeBusy}
                            >
                                {t('common.cancel')}
                            </Button>
                            <Button
                                variant="danger"
                                onClick={() => void onRevokeConfirm()}
                                disabled={revokeBusy}
                                dataButton="revoke-confirm"
                            >
                                {revokeBusy
                                    ? t('pub.recipients.revoking')
                                    : t('pub.recipients.revoke')}
                            </Button>
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {/* MUST KEEP 8. */}
                        <div style={{ fontSize: 14, color: 'var(--fg)', lineHeight: 1.55 }}>
                            {t('pub.recipients.revoke.body').replace(
                                '{name}',
                                personLabel(confirmRevoke.recipient),
                            )}
                        </div>
                        {revokeError && <FailureWithDetails t={t} block={revokeError} dataButton="revoke-error-details" />}
                    </div>
                </Sheet>
            )}

            {confirmRemove && (
                <Sheet
                    title={t('pub.recipients.remove.title')}
                    onClose={() => {
                        if (!removeBusy) setConfirmRemove(null);
                    }}
                    width={480}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setConfirmRemove(null)}
                                disabled={removeBusy}
                            >
                                {t('common.cancel')}
                            </Button>
                            <Button
                                variant="danger"
                                onClick={() => void onRemoveConfirm()}
                                disabled={removeBusy}
                            >
                                {removeBusy
                                    ? t('pub.recipients.removing')
                                    : t('pub.recipients.remove')}
                            </Button>
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        <div style={{ fontSize: 14, color: 'var(--fg)', lineHeight: 1.55 }}>
                            {t('pub.recipients.remove.body').replace(
                                '{name}',
                                personLabel(confirmRemove.recipient),
                            )}
                        </div>
                        {removeError && <FailureWithDetails t={t} block={removeError} dataButton="remove-error-details" />}
                    </div>
                </Sheet>
            )}

            {/* ---- Wave 3 Step 7: per-recipient re-key ---- */}

            {confirmRotateCreds && (
                <Sheet
                    title={t('pub.recipients.rotate.title').replace(
                        '{name}',
                        personLabel(confirmRotateCreds),
                    )}
                    onClose={() => {
                        if (!rotateCredsBusy) setConfirmRotateCreds(null);
                    }}
                    width={520}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setConfirmRotateCreds(null)}
                                disabled={rotateCredsBusy}
                            >
                                {t('common.cancel')}
                            </Button>
                            <Button
                                variant="danger"
                                onClick={() => void onRotateCredsConfirm()}
                                disabled={rotateCredsBusy}
                                dataButton="rotate-creds-confirm"
                            >
                                {rotateCredsBusy
                                    ? t('pub.recipients.rotating')
                                    : t('pub.recipients.rotate.confirm')}
                            </Button>
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {/* The one sentence that has to land: this hits
                            exactly one person. The relay-wide rotation is
                            a different button in a different section. */}
                        <div
                            style={{
                                fontSize: 13,
                                color: 'var(--fg)',
                                lineHeight: 1.55,
                            }}
                        >
                            {t(rotateForTest ? 'pub.recipients.rotate.body_test' : 'pub.recipients.rotate.body').replace(
                                /\{name\}/g,
                                personLabel(confirmRotateCreds),
                            )}
                        </div>
                        {rotateCredsError && (
                            <FailureWithDetails t={t} block={rotateCredsError} dataButton="rotate-creds-error-details" />
                        )}
                    </div>
                </Sheet>
            )}

            {rotateCredsDone && (
                <Sheet
                    // Made: say the file exists. Not made: they still need
                    // one (its red line says the file was not made).
                    title={t(
                        rotateCredsDone.sbpx_path
                            ? 'pub.recipients.rotate.done.made'
                            : 'pub.recipients.rotate.done.title',
                    ).replace('{name}', rotateCredsDone.display_name || rotateCredsDone.name)}
                    onClose={() => setRotateCredsDone(null)}
                    width={520}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setRotateCredsDone(null)}
                            >
                                {t('common.close')}
                            </Button>
                            {/* The rotation is only half the job — the
                                other half is getting the file into their
                                hands, and nothing does that for them. */}
                            {rotateCredsDone.sbpx_path && (
                                <Button
                                    leading="share"
                                    dataButton="rotate-creds-send"
                                    onClick={() =>
                                        openSendFile(
                                            `rotated${rotateCredsDone.recipient_id}`,
                                            rotateCredsDone.recipient_id,
                                            rotateCredsDone.sbpx_path,
                                            rotateCredsDone.display_name || rotateCredsDone.name,
                                        )
                                    }
                                >
                                    {t('pub.recipients.rotate.done.send')}
                                </Button>
                            )}
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }} data-testid="rotate-creds-done">
                        {/* The relay is supposed to touch this one
                            recipient. If it reports that it replaced its
                            own identity too, the blast radius silently
                            became the whole roster — so that supersedes
                            the ordinary "one person needs a new file"
                            result rather than sitting below it. */}
                        {/* The title says this person needs a new file. If
                            the relay replaced its own identity too, the blast
                            radius became the whole roster: say that. */}
                        {rotateCredsDone.box_keys_rotated && (
                            <div
                                style={{
                                    fontSize: 13,
                                    color: 'var(--red)',
                                    lineHeight: 1.55,
                                }}
                            >
                                {t('pub.recipients.rotate.done.box_keys')}
                            </div>
                        )}
                        {/* No inbound list means nothing confirmed the
                            old key is gone everywhere. "We don't know"
                            and "all of them" must not look alike. */}
                        {rotateCredsDone.updated_inbounds.length === 0 && (
                            <div style={{ color: 'var(--red)', fontSize: 12, lineHeight: 1.5 }}>
                                {t('pub.recipients.rotate.done.unverified')}
                            </div>
                        )}
                        {/* An empty path is NOT "nothing happened": the
                            relay already moved, so their old file is dead
                            either way. Say only that it was not made. */}
                        {!rotateCredsDone.sbpx_path && (
                            <div style={{ color: 'var(--red)', fontSize: 12, lineHeight: 1.5 }}>
                                {t('pub.recipients.rotate.done.nofile')}
                            </div>
                        )}
                        {/* The relay's own words, verbatim, under Details
                            (CALM-TEXT): the lines above say what the
                            person must act on. */}
                        {rotateCredsDone.warnings.length > 0 && (
                            <WhatIsThis label={t('ui.details')} dataButton="rotate-creds-details">
                                <RotationWarnings t={t} warnings={rotateCredsDone.warnings} />
                            </WhatIsThis>
                        )}
                    </div>
                </Sheet>
            )}

            {/* ---- Wave 3 Step 7: relay-level TLS rotation ---- */}

            {confirmRotateTls && (
                <Sheet
                    title={t('pub.danger.rotate_tls.confirm.title').replace(
                        '{relay}',
                        title,
                    )}
                    onClose={() => {
                        if (!rotateTlsBusy) setConfirmRotateTls(false);
                    }}
                    width={520}
                    footer={
                        <span style={{ display: 'inline-flex', gap: 8 }}>
                            <Button
                                variant="ghost"
                                onClick={() => setConfirmRotateTls(false)}
                                disabled={rotateTlsBusy}
                            >
                                {t('common.cancel')}
                            </Button>
                            <Button
                                variant="danger"
                                onClick={() => void onRotateTlsConfirm()}
                                disabled={rotateTlsBusy}
                                dataButton="rotate-tls-go"
                            >
                                {rotateTlsBusy
                                    ? t('pub.danger.rotate_tls.working')
                                    : t('pub.danger.rotate_tls.confirm.action')}
                            </Button>
                        </span>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {/* CALM-TEXT 2: one line for the state of the
                            SIGNED pack (refresh addresses, Google only,
                            the GitHub note), never what is configured,
                            drawn at every count. Where it counts people
                            who need a file, the file for everyone follows
                            in the same paragraph when it exists (EF). */}
                        <div data-testid="rotate-tls-body" style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 }}>
                            {tlsConfirm.line}
                            {tlsConfirm.everyone && (
                                <>
                                    {tlsConfirm.line ? ' ' : ''}
                                    <span data-testid="rotate-tls-everyone">{t('pub.danger.address.note_everyone')}</span>
                                </>
                            )}
                        </div>
                        {/* A failed press (L2, DR2-1): the sheet's own line
                            when the error has no code, or when it is a relay
                            that stopped answering, which may come after the
                            relay applied the change. When the helper proved
                            it sent nothing (sent=none, wave 11 E2), the true
                            line instead. "Change disguise" is the retry. */}
                        {rotateTlsError && tlsUnchanged && (
                            <div data-testid="rotate-tls-unchanged" style={ERR_BLOCK}>
                                {t('pub.danger.rotate_tls.unchanged')}
                            </div>
                        )}
                        {rotateTlsError && tlsFailedFirst && (
                            <div data-testid="rotate-tls-failed" style={ERR_BLOCK}>
                                {t('pub.danger.rotate_tls.failed')}
                            </div>
                        )}
                        {rotateTlsError && tlsErrHead !== '' && (
                            <div data-testid="failure-line" style={ERR_BLOCK}>
                                {tlsErrHead}
                            </div>
                        )}
                        {(tlsConfirm.who || tlsErrTail !== '') && (
                            <WhatIsThis label={t('ui.details')} dataButton="rotate-tls-error-details">
                                {tlsConfirm.who && <div data-testid="rotate-tls-who">{t('pub.danger.address.note_who')}</div>}
                                {tlsErrTail !== '' && (
                                    <div dir="ltr" data-raw="true" style={{ fontSize: 12, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}>
                                        {tlsErrTail}
                                    </div>
                                )}
                            </WhatIsThis>
                        )}
                    </div>
                </Sheet>
            )}

            {rotateTlsDone && tlsVerdict && (
                <Sheet
                    title={t(tlsTitleKey)}
                    onClose={() => setRotateTlsDone(null)}
                    width={520}
                    footer={
                        <Button
                            variant="ghost"
                            onClick={() => setRotateTlsDone(null)}
                        >
                            {t('common.close')}
                        </Button>
                    }
                >
                    <div style={{ display: 'grid', gap: 10 }}>
                        {/* CALM-TEXT 2 order: the title says whether the
                            relay confirmed the change; then the people
                            line, at most one step, one Details fold. Every
                            state keeps the condition it had. */}
                        {/* WHO NEEDS A NEW FILE — the answer, first.
                            The backend decides which of five things is
                            true for THIS relay; the copy never widens
                            it. When signing the relay's file again
                            FAILED, rotateTlsVerdict never lets "Nobody
                            needs a new file" stand. */}
                        {tlsPeople && (
                            <div
                                data-testid="rotate-tls-verdict"
                                style={{
                                    fontSize: 13,
                                    lineHeight: 1.55,
                                    color: tlsPeople.red ? 'var(--red)' : 'var(--fg)',
                                }}
                            >
                                {tlsPeople.line}
                                {tlsPeople.everyone && (
                                    <>
                                        {tlsPeople.line ? ' ' : ''}
                                        <span data-testid="rotate-tls-everyone">{t('pub.danger.address.note_everyone')}</span>
                                    </>
                                )}
                            </div>
                        )}
                        {/* The one step the app cannot take: Daal
                            publishes the note, never the file. */}
                        {tlsVerdict.showUpload && (
                            <div data-testid="rotate-tls-upload" style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 }}>
                                {t('pub.danger.rotate_tls.done.upload')}
                                {rotateTlsDone.signed_pack_path && (
                                    <div style={MONO} dir="ltr">
                                        {rotateTlsDone.signed_pack_path}
                                    </div>
                                )}
                            </div>
                        )}
                        {/* After a failed re-sign, or when people cannot
                            connect until they get a file: the one step
                            (PV-03). */}
                        {tlsNext && (
                            <div data-testid="rotate-tls-next" style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 }}>
                                {t(tlsNext)}
                            </div>
                        )}
                        {/* Saved files are old, in view where nothing above
                            asks for new files (PV-12). */}
                        {tlsLocalInView && (
                            <div data-testid="rotate-tls-local" style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 }}>
                                {t('pub.danger.rotate_tls.done.local_files')}
                            </div>
                        )}
                        {/* The update did not go out: the one step, in
                            view. The other two reasons are under Details. */}
                        {tlsVerdict.whyKey === 'pub.danger.rotate_tls.done.why.note_not_published' && (
                            <div data-testid="rotate-tls-why" style={{ fontSize: 13, color: 'var(--fg)', lineHeight: 1.55 }}>
                                {t(tlsVerdict.whyKey)}
                            </div>
                        )}
                        {(rotateTlsDone.cover_sni ||
                            rotateTlsDone.previous_cover_sni ||
                            tlsPeople?.who ||
                            (tlsVerdict.whyKey && tlsVerdict.whyKey !== 'pub.danger.rotate_tls.done.why.note_not_published') ||
                            (tlsVerdict.showLocalFiles && !tlsLocalInView) ||
                            (rotateTlsDone.warnings ?? []).length > 0) && (
                        <WhatIsThis label={t('ui.details')} dataButton="rotate-tls-done-details">
                            {tlsPeople?.who && <div data-testid="rotate-tls-who">{t('pub.danger.address.note_who')}</div>}
                            {rotateTlsDone.cover_sni && (
                                <div>
                                    {t('pub.danger.rotate_tls.done.now').replace(
                                        '{sni}',
                                        rotateTlsDone.cover_sni,
                                    )}
                                </div>
                            )}
                            {rotateTlsDone.previous_cover_sni && (
                                <div>
                                    {t('pub.danger.rotate_tls.done.was').replace(
                                        '{sni}',
                                        rotateTlsDone.previous_cover_sni,
                                    )}
                                </div>
                            )}
                            {tlsVerdict.whyKey && tlsVerdict.whyKey !== 'pub.danger.rotate_tls.done.why.note_not_published' && (
                                <div data-testid="rotate-tls-why">{t(tlsVerdict.whyKey)}</div>
                            )}
                            {tlsVerdict.showLocalFiles && !tlsLocalInView && (
                                <div data-testid="rotate-tls-local">{t('pub.danger.rotate_tls.done.local_files')}</div>
                            )}
                            <RotationWarnings t={t} warnings={rotateTlsDone.warnings} />
                        </WhatIsThis>
                        )}
                    </div>
                </Sheet>
            )}

            {confirmRelayOnly && (
                <RelayOnlyRemoveSheet
                    t={t}
                    user={confirmRelayOnly}
                    busy={relayOnlyBusy}
                    error={relayOnlyError}
                    onCancel={() => setConfirmRelayOnly(null)}
                    onConfirm={() => void onRelayOnlyConfirm()}
                />
            )}

            {renewOpen && (
                <RenewSheet
                    t={t}
                    waiting={waiting}
                    operatorId={operatorId}
                    recipients={recipients}
                    hasEveryoneFile={sharedArtifact?.exists === true}
                    renew={viaMgmt(() => Wizard.renewEveryone(operatorId))}
                    send={{
                        onOpen: (id, path, label) => openSendFile(`renew${id}`, id, path, label),
                    }}
                    onClose={(changed) => {
                        setRenewOpen(false);
                        if (changed) {
                            setJustRebuilt(false);
                            void reloadOperator();
                            void reloadRecipients();
                            void reloadArtifacts();
                            void runHealth(true);
                            void recheckBackup();
                        }
                    }}
                />
            )}

            {sendFor && (
                <SendSheet
                    t={t}
                    name={sendFor === 'everyone' ? '' : sendFor.label}
                    everyone={sendFor === 'everyone'}
                    words={checkWords}
                    ways={sendFor === 'everyone' ? everyoneWays : personWays(sendFor, sendSent?.fn)}
                    onClose={() => {
                        setSendFor(null);
                        setSendSent(null);
                    }}
                />
            )}

            {qrSend && (
                <QrSendSheet
                    t={t}
                    operatorId={operatorId}
                    relayName={title}
                    artifact={qrSend.artifact}
                    name={qrSend.name}
                    onClose={() => {
                        // Closing the code after showing it is the hand-over.
                        qrSend.onShown?.();
                        setQrSend(null);
                    }}
                />
            )}

            {linksFor && linksFor.revoked_at_unix === 0 && (
                <ShareLinksSheet
                    t={t}
                    operatorId={operatorId}
                    recipientId={linksFor.id}
                    name={personLabel(linksFor)}
                    onClose={() => setLinksFor(null)}
                />
            )}


            {confirmDestroy && (
                <RelayDestroySheet
                    t={t}
                    target={destroyTargetForRelay}
                    onClose={(removed) => {
                        setConfirmDestroy(false);
                        // Only leave when the row is actually gone. A
                        // failed cloud teardown keeps the relay — and
                        // this screen is where the user retries it.
                        if (removed) onBack();
                        else void reloadOperator();
                    }}
                />
            )}
        </PageColumn>
    );
}
