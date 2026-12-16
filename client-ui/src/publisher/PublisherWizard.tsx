// PublisherWizard.tsx — three-screen Family Relay setup.
//
// This file used to be a seven-step wizard. Six of those seven steps
// held no decision: "keys", "provision" and "sign" were buttons that
// kicked off machine work, "pricing" was a review page with nothing to
// review, and "distribute" was a *routine operation* (send the pack,
// add a recipient) wearing a setup step's clothes — its own blurb told
// the user to walk backwards through the wizard to do it again. The
// only real questions are: which cloud account, and how big a box.
//
// So there are now three screens:
//   1. cloud  — provider + API token.                (a real decision)
//   2. plan   — name + region/size + real price.     (a real decision)
//   3. build  — one continuous progress screen that runs profile →
//               keygen → provision → sign → shared-pack back to back
//               and then hands off to the relay home via onDone().
//
// Two things that used to live here are deliberately gone:
//   * The PIN. Publisher secrets now sit under DeviceCustody
//     (hardware-backed where the platform offers it), so there is
//     nothing for the user to type and nothing to forget.
//   * Recipient management / re-sharing. That is the relay home's job
//     and exists in exactly one place now.
//
// In harness / plain-browser dev (engine not available) the wizard uses
// an in-memory mock so the screens render meaningfully and you can click
// through end-to-end. In Tauri it talks to the real wizard_* commands.

import { useEffect, useMemo, useRef, useState } from 'react';
import {
    Wizard,
    onProvisionEvent,
    onSignEvent,
    classifyPublisherError,
    type Fingerprint,
    type ProgressEvent,
    type BindResult,
    type ServerTypeOption,
    type ServerRow,
    type DestroyReport,
    type SetupRecovery,
} from './wizardCommands';
import { SetupRecoveryCard, CancelSetupSheet } from './SetupRecoveryCard';
import {
    DESTRUCTIVE,
    afterRecovery,
    cancelDelete,
    cancelPlan,
    existingAfterFailure,
    isMissingCommand,
    performRecovery,
    recoveryCheckFailed,
    recoveryFixture,
} from './setupRecovery';
import type { RecoveryButton } from './setupRecovery';
import { explainFailure } from './failureText';
import { ServerPickSheet } from './ServerPickSheet';
import type { PickChoice } from './ServerPickSheet';
import { placeLine, priceLine, relayLabel, sortServers } from './serversView';
import { isolate } from '../lib/format';
import { appendEvent, cancelOutcome as readCancelOutcome, clock, healthWait, lineTime, upButNotAnswering, visibleLines } from './buildLog';
import type { CancelOutcome } from './buildLog';
import { RelayDestroySheet } from './RelayListPage';
import { RELAYPACK_PHASE } from './phase';
import { MoreWaysToConnect } from './MoreWaysToConnect';
import { WizardAddonsProgress, WizardAddonsStep } from './addons/WizardAddons';
import {
    applyAddonChoices,
    recallAddonChoices,
    rememberAddonChoices,
    retryAddon,
} from './addons/wizardAddons';
import type { ApplyState } from './addons/wizardAddons';
import type { AddonKind } from './addons/addonTypes';
import { readAccounts } from './addons/accounts';
import {
    enabledFamiliesFor,
    recallExtraFamilies,
    rememberExtraFamilies,
    toggleExtraFamily,
} from './extraFamilies';
import { ensureHelperIp, reAllowlist, detectPublicIp, isValidIp } from './helperIp';
import { isHarnessActive } from '../harness/scenarios';
import { isTauriRuntime } from '../backends';
import { invoke } from '@tauri-apps/api/core';
import {
    Badge,
    Button,
    Card,
    Disclosure,
    Icon,
    Input,
    PageHeader,
    StateIcon,
} from '../design/primitives';
import { useDensity } from '../design/DensityProvider';
import { useBack } from '../lib/useBack';
import { toFaDigits } from '../lib/i18n';
import { useConfirm, useDeviceT, useLocale } from './ui';
import CheckWords, { checkWordsComplete } from '../components/CheckWords';
import { markCheckWordsSeen } from '../lib/checkWordsSeen';
import { readClipboardText } from '../lib/clipboard';

/** Open a URL in the system's default browser (not Custom Tabs). */
async function openExternal(url: string) {
    if (isTauriRuntime()) {
        try {
            await invoke('open_external_url', { url });
            return;
        } catch { /* fall through */ }
    }
    window.open(url, '_blank');
}

interface Props {
    t: (k: string) => string;
    /** Resume an existing half-built relay. Omit/null for a new one. */
    operatorId?: number | null;
    /** Fired exactly once when the shared .sbp is confirmed live.
     *  PublisherPage routes to relay detail. This IS the death of the
     *  old "distribute" step. */
    /** `addPerson`: open the relay with "Add a person" showing. */
    onDone: (operatorId: number, addPerson?: boolean) => void;
    /** User backed out of screen 1 with no relay created. */
    onCancel: () => void;
    /** System Back at the first step. Set only when the wizard was
     *  opened from the relay list; it goes back there and never cancels
     *  or cleans anything up. Absent on a fresh install, where Back at
     *  the first step leaves the app. */
    rootBack?: () => void;
    /** "I have a backup from another phone" on the first step. */
    onRestore?: () => void;
    /** The done screen's "Make a backup" (SD-3): opens the backup page. */
    onBackup?: () => void;
    /** "Rebuild <relay>" on a server a relay here runs on: open that
     *  relay with its "Same place" rebuild (server visibility, §6.4). */
    onRebuildRelay?: (relayId: number) => void;
}

/** What the system Back does in the wizard. */
export type WizardBack = 'refuse' | 'wait' | 'done' | 'step' | 'host' | 'root' | 'none';

export function wizardBack(o: {
    building: boolean;
    stepIdx: number;
    hasRootBack: boolean;
    /** Another call is running on this screen (a recovery delete, a
     *  cancel): Back would hide its outcome, so it waits. */
    busyElsewhere?: boolean;
    /** The relay row is already gone and the screen leaves only through
     *  Done: Back does what Done does, never a step onto a dead relay. */
    leavesOnlyByDone?: boolean;
    /** Screen 1 shows the key field after the hosting-company list:
     *  Back returns to the list before it leaves the wizard. */
    keyAfterHost?: boolean;
}): WizardBack {
    // A setup in progress keeps its guard: Back never interrupts it.
    if (o.building) return 'refuse';
    if (o.busyElsewhere) return 'wait';
    if (o.leavesOnlyByDone) return 'done';
    if (o.stepIdx > 0) return 'step';
    if (o.keyAfterHost) return 'host';
    if (o.hasRootBack) return 'root';
    return 'none';
}

// ---- Step model ----

type StepId = 'cloud' | 'plan' | 'extras' | 'build';

interface StepDef {
    id: StepId;
    titleKey: string;
    /** Only the cloud step has one (CALM-TEXT): the cost, before anything is typed. */
    blurbKey?: string;
}

const STEPS: StepDef[] = [
    {
        id: 'cloud',
        titleKey: 'wiz.step.cloud.title',
        // MUST KEEP 4: what it costs, before anything is typed.
        blurbKey: 'wiz.step.cloud.line',
    },
    {
        id: 'plan',
        titleKey: 'wiz.step.plan.title',
    },
    {
        // «More protection (optional)»: each relay picks its own extras
        // before it is built; they are turned on once it works.
        id: 'extras',
        titleKey: 'wiz.step.extras.title',
    },
    {
        id: 'build',
        titleKey: 'wiz.step.build.title',
    },
];

const NO_MARKS: Record<StepId, boolean> = {
    cloud: false,
    plan: false,
    extras: false,
    build: false,
};

/** The build screen's index (the extras step comes before it). */
const BUILD_IDX = STEPS.findIndex((s) => s.id === 'build');
const EXTRAS_IDX = STEPS.findIndex((s) => s.id === 'extras');
const PLAN_IDX = STEPS.findIndex((s) => s.id === 'plan');

/** Rust derives `wizard_step` from DB state and still speaks the old
 *  seven-step vocabulary ("provider" | "pricing" | "keys" | "provision"
 *  | "sign" | "distribute"). Map it onto the four screens here — this
 *  is the ONLY place in the app that knows both vocabularies, and the
 *  Rust strings must not be renamed to match. */
function stepIdToIdx(rustStep: string): number {
    switch (rustStep) {
        case 'provider': return 0;   // cloud
        case 'pricing': return 1;    // plan
        case 'keys':
        case 'provision':
        case 'sign': return BUILD_IDX; // build
        // PublisherPage never mounts the wizard for a provisioned relay,
        // so "distribute" should be unreachable. Land on the build
        // screen in its already-complete state rather than screen 1.
        case 'distribute': return BUILD_IDX;
        default: return 0;
    }
}

// Provider IDs and engine-side identifiers — labels are looked up via
// i18n at render time so Persian translations flow through.
//
// `defaultServer` is only a seed for the very first render; the plan
// screen re-syncs it from the live catalogue (see the fetch effect), so
// a deprecated id can never survive a successful lookup. Hetzner's
// cx-series is retired ("server type 104 is deprecated") — cpx12 is the
// cheapest currently-valid type in fsn1.
const CLOUD_PROVIDERS = [
    {
        id: 'hetzner',
        labelKey: 'wiz.provider.hetzner.label',
        defaultServer: 'cpx12',
        signupUrl: 'https://console.hetzner.cloud/register',
        recommended: true,
        available: true,
    },
    {
        id: 'vultr',
        labelKey: 'wiz.provider.vultr.label',
        defaultServer: 'vc2-1c-1gb',
        signupUrl: 'https://www.vultr.com/',
        recommended: false,
        available: false,
    },
    {
        id: 'digitalocean',
        labelKey: 'wiz.provider.do.label',
        defaultServer: 's-1vcpu-1gb',
        signupUrl: 'https://cloud.digitalocean.com/registrations/new',
        recommended: false,
        available: false,
    },
    {
        id: 'linode',
        labelKey: 'wiz.host.linode',
        defaultServer: 'g6-nanode-1',
        signupUrl: 'https://login.linode.com/signup',
        recommended: false,
        available: false,
    },
    {
        id: 'custom',
        labelKey: 'wiz.host.own',
        defaultServer: 'custom',
        signupUrl: '',
        recommended: false,
        available: false,
    },
] as const;
type ProviderId = (typeof CLOUD_PROVIDERS)[number]['id'];

/** The hosting companies Daal can rent from today. The others are shown
 *  on the first screen as "In development" and cannot be chosen: there
 *  is no engine path behind them, so the card says nothing else about
 *  them (no price, no region). */
const AVAILABLE_PROVIDERS = CLOUD_PROVIDERS.filter((p) => p.available);

/** What the first screen says under a company that works. Only facts the
 *  wizard already holds: the region it rents in (REGION_MAP) and the
 *  price range of the cost line. */
const HOST_LINE: Partial<Record<ProviderId, string>> = {
    hetzner: 'wiz.host.hetzner.line',
};

const REGION_MAP: Record<string, string> = {
    hetzner: 'fsn1',
    vultr: 'fra',
    digitalocean: 'fra1',
    linode: 'eu-central',
};

// Tiny helper for the `{name}` placeholder style used throughout the
// dictionary so callers don't repeat the .replace pattern.
function fmt(s: string, args: Record<string, string | number>): string {
    return s.replace(/\{(\w+)\}/g, (_, k) =>
        args[k] !== undefined ? String(args[k]) : `{${k}}`,
    );
}

/** The only architecture the relay's cloud-init can actually bring up.
 *
 *  `publisher/deploy/cloudinit/artifacts.go` pins one manifest and it is
 *  amd64-only — `sing-box-…-linux-amd64`, `daal-relay-mgmt-…-linux-amd64`,
 *  `daal-relay-health-…-linux-amd64` — with no arm64 variants and no
 *  runtime arch selection. Provisioning an ARM box therefore creates a
 *  server, bills for it, and downloads binaries that cannot execute.
 *
 *  This matters because Hetzner's ARM line (`cax`) is both cheaper and
 *  bigger than every x86 shared type: cax11 is 2 vCPU / 4 GB at €3.79
 *  against cpx12's 1 vCPU / 2 GB at €14.36. Sorting by price and hiding
 *  dominated options would otherwise delete every runnable option from
 *  the list and leave the user with nothing but boxes that cannot work. */
const SUPPORTED_ARCH = 'x86';

/** After an ascending-price sort, drop any option that a
 *  cheaper-or-equal option already beats or matches on every axis.
 *  Offering a strictly worse machine for more money is noise, and the
 *  user has no way to tell that it is worse without doing the
 *  comparison by hand.
 *
 *  `arch` is a comparison axis, not a spec axis: an ARM type can never
 *  dominate an x86 one, because they are not substitutes. The list is
 *  already filtered to SUPPORTED_ARCH before it gets here; this is the
 *  belt to that braces, so a future arm64 manifest cannot silently
 *  reintroduce the same disappearing-options bug. */
function hideDominated(sorted: ServerTypeOption[]): ServerTypeOption[] {
    const kept: ServerTypeOption[] = [];
    for (const opt of sorted) {
        const dominated = kept.some(
            (k) =>
                k.arch === opt.arch &&
                k.cpus >= opt.cpus &&
                k.memory_gb >= opt.memory_gb &&
                k.disk_gb >= opt.disk_gb,
        );
        if (!dominated) kept.push(opt);
    }
    return kept;
}

// ---- Build state machine ----

type BuildStage =
    | 'idle'
    | 'profile'
    | 'keys'
    | 'provision'
    | 'sign'
    | 'share'
    | 'done'
    | 'failed'
    /** Stopped with Cancel; what it removed is read from the log. */
    | 'cancelled';

/** The sub-stages, in execution order; the build step shows their number. */
const BUILD_STAGES: Array<{ id: BuildStage }> = [
    { id: 'profile' },
    { id: 'keys' },
    { id: 'provision' },
    { id: 'sign' },
    { id: 'share' },
];

const FAIL_KEY: Partial<Record<BuildStage, string>> = {
    profile: 'wiz.build.fail.profile',
    keys: 'wiz.build.fail.keys',
    provision: 'wiz.build.fail.provision',
    sign: 'wiz.build.fail.sign',
    share: 'wiz.build.fail.share',
};

/** Sentinel returned by `stageRun` when a sub-stage failed. Using a
 *  symbol rather than null/undefined matters: `provisionRun` resolves
 *  to `undefined` on SUCCESS, so a truthiness test would read every
 *  successful provision as a failure. */
const STAGE_FAILED = Symbol('stage-failed');

// Harness-only operator id counter — the real ids come from
// storeCloudToken.
let mockNextId = 1;

// The words of the "key of sevens" in
// specs/test-vectors/fingerprints/check-words-v1.json: four and four, as
// a phone shows them. Only the harness uses these.
const MOCK_FP: Fingerprint = {
    hex: 'aa'.repeat(16),
    en_words: 'flow mighty thrifty picnic',
    fa_words: 'جهش سفید ملات عطر',
};

// ---- Component ----

export default function PublisherWizard({
    t,
    operatorId: resumeOperatorId,
    onDone,
    onCancel,
    rootBack,
    onRestore,
    onBackup,
    onRebuildRelay,
}: Props) {
    const { density, isRTL } = useDensity();
    const locale = useLocale();
    const confirm = useConfirm();
    const isPhone = density === 'phone';
    const isDesktop = density === 'desktop';
    const dt = useDeviceT(t);
    // Numbers in the reader's digits: Persian digits and the Persian
    // decimal sign (۱۴٫۳۶) in Persian prose, so one card never mixes two.
    const readerNum = (v: number | string): string =>
        isRTL ? toFaDigits(String(v)).replace('.', '\u066B') : String(v);
    const live = isTauriRuntime() && !isHarnessActive();

    // Step navigation.
    const [stepIdx, setStepIdx] = useState(0);
    const [completed, setCompleted] = useState<Record<StepId, boolean>>(NO_MARKS);

    // The relay being built. Seeded from the prop on a resume; set by
    // storeCloudToken on a fresh run.
    const [operatorId, setOperatorId] = useState<number | null>(
        resumeOperatorId ?? null,
    );

    // Screen 1 — provider & token.
    const [provider, setProvider] = useState<ProviderId>('hetzner');
    // Screen 1 opens on "Where should your relay live?" (the hosting
    // companies), then shows the key field for the one chosen. A resume
    // already has its company (the relay row holds it), so it starts on
    // the key field and the list is never offered again.
    const canPickHost = resumeOperatorId == null;
    const [hostChosen, setHostChosen] = useState(!canPickHost);
    const onHostList = stepIdx === 0 && !hostChosen;
    const [token, setToken] = useState('');
    // On a resume the token is already sealed under custody and never
    // comes back over IPC. Without this flag the Next gate would demand
    // the user re-paste a key they already gave us.
    const [hasStoredToken, setHasStoredToken] = useState(false);
    // A hosting key another relay already saved for this company: a new
    // relay can start with it, so the person does not paste it again.
    const [savedElsewhere, setSavedElsewhere] = useState<
        { operator_id: number; nickname: string } | null
    >(null);
    // The hosting account connected on the Accounts page (or, on older
    // phones, a relay's key): the key step is skipped and the new relay
    // takes a copy. `null` while unknown or when the shell cannot say.
    const [accountConnected, setAccountConnected] = useState<boolean | null>(null);
    const [useOtherKey, setUseOtherKey] = useState(false);
    useEffect(() => {
        let dead = false;
        if (!live || operatorId != null) {
            setAccountConnected(null);
            return;
        }
        Wizard.hostingAccountStatus()
            .then((st) => !dead && setAccountConnected(!!st?.[provider]?.connected))
            .catch(() => !dead && setAccountConnected(null));
        return () => {
            dead = true;
        };
    }, [live, provider, operatorId]);
    useEffect(() => {
        let dead = false;
        if (!live || operatorId != null) {
            setSavedElsewhere(null);
            return;
        }
        Wizard.savedCloudToken(provider)
            .then((s) => !dead && setSavedElsewhere(s))
            .catch(() => !dead && setSavedElsewhere(null));
        return () => {
            dead = true;
        };
    }, [live, provider, operatorId]);

    // Screen 2 — name, region, size.
    const providerDef = useMemo(
        () => CLOUD_PROVIDERS.find((p) => p.id === provider)!,
        [provider],
    );
    const autoRegion = REGION_MAP[provider] || 'fsn1';
    const [nickname, setNickname] = useState('');
    const [serverType, setServerType] = useState<string>(providerDef.defaultServer);
    // F2: the size was restored from the saved setup or picked by hand.
    // Only then does it survive the live list; otherwise the list's
    // cheapest (the one marked best value) is chosen.
    const serverTypeChosen = useRef(false);
    const [serverOptions, setServerOptions] = useState<ServerTypeOption[]>([]);
    // Every server on the account this setup's key opens, each with its
    // place (server visibility §6.4). `existingError`: the list could not
    // be read, which is said, never shown as "no servers".
    const [existingServers, setExistingServers] = useState<ServerRow[]>([]);
    const [existingError, setExistingError] = useState(false);
    /** The currency of the existing servers' prices (the shell's). */
    const [existingCurrency, setExistingCurrency] = useState('EUR');
    // The hosting company can build on a server it has (Hetzner only).
    const [reuseSupported, setReuseSupported] = useState(true);
    const [useExisting, setUseExisting] = useState<string | null>(null);
    // "Start fresh" on a relay's server: the relay the build takes it
    // from. React state only, like `useExisting`; after a kill the draft's
    // journal names the server and the list shows it as this setup's.
    const [takeOver, setTakeOver] = useState<{ relayId: number; serverId: string; relay: string } | null>(null);
    // The "Use <relay>'s server?" sheet, open on this row.
    const [pickRow, setPickRow] = useState<ServerRow | null>(null);
    // One line over the list after a Build the shell refused before it
    // ran anything (the server changed, a change is running, …).
    const [pickNote, setPickNote] = useState<string | null>(null);
    const [loadingOptions, setLoadingOptions] = useState(false);
    // Toolbox profile name MUST match a profile shipped with
    // daal-deploy. At V1.5 only "iran-default" exists; passing a wrong
    // name (or an empty family list with non-matching identifiers)
    // makes the provider's candidatesForProfile() return [], which
    // later fails bind-and-sign with "OperatorRecord carries no
    // candidates".
    const toolboxProfile = 'iran-default';
    // "More ways to connect": the profile's opt-in families the operator
    // ticked on screen 2. Nothing is ticked by default and the section
    // starts collapsed.
    const [extraFamilies, setExtraFamilies] = useState<string[]>([]);
    const [moreWaysOpen, setMoreWaysOpen] = useState(false);
    // «More protection (optional)»: the extras chosen for THIS relay, and
    // how each is doing once the build is done.
    const [addonChoices, setAddonChoices] = useState<AddonKind[]>([]);
    const [addonProgress, setAddonProgress] = useState<Partial<Record<AddonKind, ApplyState>>>({});
    // Empty array = use the profile's DefaultEnabled candidates
    // (vless-reality, websocket-tls, naive, hysteria2). Otherwise the
    // defaults PLUS the ticked extras — the list replaces the defaults,
    // it is not added to them (see extraFamilies.ts).
    const enabledFamilies = useMemo<string[]>(
        () => enabledFamiliesFor(toolboxProfile, extraFamilies),
        [extraFamilies],
    );

    // Screen 3 — the build.
    const [stage, setStage] = useState<BuildStage>('idle');
    const [failedAt, setFailedAt] = useState<BuildStage | null>(null);
    const [buildLog, setBuildLog] = useState<ProgressEvent[]>([]);
    const [fp, setFp] = useState<Fingerprint | null>(null);
    // Set from the DB on resume so the chain skips work already done —
    // re-running provision on an already-live box would rent a second
    // server, and re-minting the shared pack would invalidate every
    // copy already handed out.
    const [alreadyProvisioned, setAlreadyProvisioned] = useState(false);
    /** A resume landed on the build screen with no server yet, so the
     *  next thing the chain does is rent one. The consent given on
     *  screen 2 belongs to a session that no longer exists — ask again
     *  rather than auto-starting a purchase. */
    const [awaitingBuildConsent, setAwaitingBuildConsent] = useState(false);
    const [alreadySigned, setAlreadySigned] = useState(false);
    // Non-null while the "your address changed" repair card is open.
    // Holds the draft IP. NOTE: no button is ever disabled because of
    // the helper IP — the action repairs it and retries once, and only
    // if that also fails does this card appear.
    const [helperIpRepair, setHelperIpRepair] = useState<string | null>(null);

    // The red box. Raw text from a command, shown as one plain line with
    // the raw text under "Details" (CALM-TEXT); `errorPlain` marks a line
    // that is already a translated sentence (the paste failure).
    const [error, setErrorText] = useState<string | null>(null);
    const [errorPlain, setErrorPlain] = useState(false);
    const setError = (s: string | null) => {
        setErrorText(s);
        setErrorPlain(false);
    };
    const [busy, setBusy] = useState(false);

    // D1 — what an interrupted setup left behind. Asked before a resume
    // does anything that costs money; `null` while the question is out.
    const [recovery, setRecovery] = useState<SetupRecovery | null>(null);
    /** The shell predates the command: fall back to the plain consent
     *  card, which at least never auto-rents. */
    const [recoveryUnavailable, setRecoveryUnavailable] = useState(false);
    const [recoveryBusy, setRecoveryBusy] = useState(false);
    const [recoveryError, setRecoveryError] = useState<{ message: string; detail: string } | null>(null);
    const [recoveryOutcome, setRecoveryOutcome] = useState<DestroyReport | null>(null);
    /** A recovery delete removed (or is removing) the relay itself: the
     *  card shows its report and a Done that leaves. */
    const [recoveryLeaving, setRecoveryLeaving] = useState(false);
    /** The delete button whose report is on the card: its Try again. */
    const [recoveryRetryButton, setRecoveryRetryButton] = useState<RecoveryButton | null>(null);
    /** The server id "Finish setting up on this server" chose: Daal's
     *  own, rolled back (deleted) on failure. */
    const adoptedIdRef = useRef<string | null>(null);
    // Cancel: the sheet for a setup that may have rented something, or
    // the two-choice teardown for one that already has a server.
    const [cancelRec, setCancelRec] = useState<SetupRecovery | null>(null);
    const [cancelBusy, setCancelBusy] = useState(false);
    const [cancelOutcome, setCancelOutcome] = useState<DestroyReport | null>(null);
    const [cancelError, setCancelError] = useState<{ message: string; detail: string } | null>(null);
    const [cancelDestroyOpen, setCancelDestroyOpen] = useState(false);
    // Cancel DURING the build (the provision stage): asked once, then
    // the running provision stops and rolls back what it rented.
    const buildCancelAsked = useRef(false);
    const [buildCancelling, setBuildCancelling] = useState(false);

    // ---- Streaming logs ----

    // Provision and sign both stream into ONE combined log. The old
    // wizard kept two separate EventLists on two separate screens; on
    // a single progress screen that split is meaningless.
    useEffect(() => {
        if (!live) return;
        const unsubs: Array<() => void> = [];
        // Both channels below carry the same events: appendEvent keeps
        // the first copy of each (every line used to show twice).
        const add = (ev: ProgressEvent) => setBuildLog((l) => appendEvent(l, ev, Date.now()));
        onProvisionEvent(add).then((u) => unsubs.push(u));
        onSignEvent(add).then((u) => unsubs.push(u));
        // Fallback: CustomEvent injected via webview.eval() on platforms
        // where the Tauri event bridge is flaky.
        const handleCustom = (e: Event) => {
            const detail = (e as CustomEvent).detail;
            if (detail?.step) add({ ...detail, message: detail.message ?? '' });
        };
        window.addEventListener('daal-provision-event', handleCustom);
        return () => {
            unsubs.forEach((u) => u());
            window.removeEventListener('daal-provision-event', handleCustom);
        };
    }, [live]);

    // ---- Resume ----

    // All wizard state lives in the DB, so a relaunch mid-build resumes
    // exactly where it left off. The wizard no longer *finds* the relay
    // to resume — PublisherPage owns that decision and passes the id —
    // because auto-adopting the first non-decommissioned operator would
    // hijack the "+ New relay" action.
    useEffect(() => {
        setOperatorId(resumeOperatorId ?? null);
        if (!live || !resumeOperatorId) return;
        let cancelled = false;
        Wizard.getOperatorState(resumeOperatorId)
            .then((state) => {
                if (cancelled) return;
                setProvider((state.provider || 'hetzner') as ProviderId);
                if (state.server_type) {
                    setServerType(state.server_type);
                    serverTypeChosen.current = true;
                }
                if (state.nickname) setNickname(state.nickname);
                // The ticked extras are chosen on screen 2 and used by
                // the build; a relaunch in between must not silently
                // fall back to the defaults.
                setAddonChoices(recallAddonChoices(resumeOperatorId));
                const recalled = recallExtraFamilies(resumeOperatorId, toolboxProfile);
                setExtraFamilies(recalled);
                if (recalled.length > 0) setMoreWaysOpen(true);
                setHasStoredToken(state.has_cloud_token);
                // The old wizard never hydrated the fingerprint, so a
                // resumed operator was re-offered "Generate keypair"
                // for a key it already had. The words come from the
                // shell, worked out the way the family's phone does it
                // (WORDS-mismatch); until they answer, or if they
                // cannot, the key is known and no words are shown.
                if (state.publisher_pub_hex) {
                    setFp({
                        hex: state.publisher_pub_hex,
                        en_words: '',
                        fa_words: '',
                    });
                    Wizard.publisherCheckWords(resumeOperatorId)
                        .then((w) => {
                            if (!cancelled) setFp(w);
                        })
                        .catch(() => {
                            /* no words is safer than wrong words */
                        });
                }
                setAlreadyProvisioned(state.is_provisioned);
                setAlreadySigned(state.has_signed_sbp);

                const idx = stepIdToIdx(state.wizard_step);
                const marks = { ...NO_MARKS };
                for (let i = 0; i < idx; i++) marks[STEPS[i].id] = true;
                setCompleted(marks);
                setStepIdx(idx);
                // Resuming straight into a build that would create (and
                // start billing for) a server. See the auto-start effect.
                setAwaitingBuildConsent(
                    idx === BUILD_IDX && !state.is_provisioned,
                );
                // Defensive: a fully-finished relay should have been
                // routed to relay detail, not here. Render the build
                // screen in its completed state instead of re-running
                // a chain that would re-mint the shared pack.
                if (state.wizard_step === 'distribute') {
                    setStage('done');
                    setCompleted({ cloud: true, plan: true, extras: true, build: true });
                }
            })
            .catch((e) => setError(String(e)));
        return () => { cancelled = true; };
    }, [live, resumeOperatorId]);

    // ---- Small helpers ----

    const mark = (id: StepId) => setCompleted((c) => ({ ...c, [id]: true }));

    /** Run a command, surfacing failure as an error banner. Returns the
     *  value, or null when it threw. Only safe for value-returning
     *  commands — see STAGE_FAILED for why. */
    const run = async <T,>(fn: () => Promise<T>): Promise<T | null> => {
        setBusy(true);
        setError(null);
        try {
            return await fn();
        } catch (e) {
            setError(String(e));
            return null;
        } finally {
            setBusy(false);
        }
    };

    /**
     * Wrap a mgmt-plane call so a missing or stale helper IP repairs
     * itself instead of surfacing as an inert disabled button.
     *
     * The helper IP is the publisher's own outbound address; daal-deploy
     * punches an ephemeral cloud-firewall rule for it via the provider
     * API before each mgmt call. Because that goes through the cloud
     * API and not the box, a stale value is always repairable from
     * anywhere — no reprovision, no redeploy.
     */
    async function withHelperIp<T>(
        opId: number,
        fn: () => Promise<T>,
    ): Promise<T> {
        await ensureHelperIp(opId); // no-op when already stored
        try {
            return await fn();
        } catch (e) {
            const code = classifyPublisherError(e);
            if (code === 'E_HELPER_IP_MISSING' || code === 'E_HELPER_IP_STALE') {
                const fresh = await reAllowlist(opId);
                if (fresh) return await fn(); // exactly one retry
            }
            throw e;
        }
    }

    /** Run one build sub-stage. On failure it names the stage, shows the
     *  raw error, and — when the failure was an address problem that
     *  survived the automatic retry — opens the repair card with a
     *  freshly detected IP prefilled. */
    /** The plan screen's line for a Build the shell refused before it
     *  ran anything, or null for any other failure. E_SETUP_RUNNING is
     *  one only on a take-over (the other relay's setup is running); for
     *  this setup's own journal it is the recovery card's (D1). */
    const pickRefusalLine = (code: string | null): string | null => {
        switch (code) {
            case 'E_SERVER_IN_USE_HERE':
                return dt('pub.fail.server_in_use');
            case 'E_STALE':
                return t('pub.servers.result.changed');
            case 'E_HAS_EXTRAS':
                return t('wiz.pick.fresh.extras').replace('{relay}', isolate(takeOver?.relay ?? ''));
            case 'E_BUSY':
                return t('pub.servers.result.busy');
            case 'E_SETUP_RUNNING':
                return takeOver ? t('pub.servers.result.busy') : null;
            default:
                return null;
        }
    };

    const stageRun = async <T,>(
        s: BuildStage,
        fn: () => Promise<T>,
    ): Promise<T | typeof STAGE_FAILED> => {
        setStage(s);
        try {
            return await fn();
        } catch (e) {
            if (s === 'provision' && buildCancelAsked.current) {
                // The person stopped it; the screen says what was removed.
                setError(null);
                setFailedAt('provision');
                setStage('cancelled');
                return STAGE_FAILED;
            }
            const code = classifyPublisherError(e);
            // Server visibility §6.4: the shell refused the server picked
            // under "Your existing servers" before it ran anything (a
            // relay here uses it, it changed, the relay it is taken from
            // holds more than it, or a change is running). Back to the
            // plan with one line; the list is read again there.
            const refusal = pickRefusalLine(code);
            if (s === 'provision' && refusal !== null) {
                setPickNote(refusal);
                if (code !== 'E_BUSY' && code !== 'E_SETUP_RUNNING') {
                    setTakeOver(null);
                    setUseExisting(null);
                }
                setError(null);
                setFailedAt(null);
                setStage('idle');
                setStepIdx(PLAN_IDX);
                return STAGE_FAILED;
            }
            // Any other failure of a take-over build may have come after
            // the relay was forgotten here: never name it again. The
            // server stays chosen; the setup's journal names it now.
            if (s === 'provision' && takeOver) setTakeOver(null);
            // D1: provision found a server for this relay already there,
            // or another setup still holds the journal. Neither is a
            // failure to retry — ask what exists and show the card that
            // says so, which never rents a second server.
            if (
                s === 'provision' &&
                (code === 'E_SERVER_EXISTS' || code === 'E_SETUP_RUNNING') &&
                operatorId
            ) {
                setStage('idle');
                setFailedAt(null);
                setError(null);
                // The effect below asks setupRecovery when this flips.
                setAwaitingBuildConsent(true);
                return STAGE_FAILED;
            }
            setError(String(e));
            setFailedAt(s);
            setStage('failed');
            if (code === 'E_HELPER_IP_MISSING' || code === 'E_HELPER_IP_STALE') {
                const guess = await detectPublicIp();
                setHelperIpRepair(guess?.ip ?? '');
            }
            return STAGE_FAILED;
        }
    };

    // ---- D1: interrupted setup ----

    /** Ask the shell what an interrupted setup left behind. */
    async function queryRecovery(opId: number): Promise<SetupRecovery | null> {
        setRecovery(null);
        setRecoveryError(null);
        if (!live) {
            const r = recoveryFixture(harnessRecoverState() ?? 'none');
            setRecovery(r);
            return r;
        }
        try {
            const r = await Wizard.setupRecovery(opId);
            setRecovery(r);
            setRecoveryUnavailable(false);
            return r;
        } catch (e) {
            if (isMissingCommand(e)) {
                // An app whose shell predates the command: keep the old
                // consent card, which at least never rents by itself.
                setRecoveryUnavailable(true);
                setRecoveryError(explainFailure(t, e));
                return null;
            }
            // Any other failure is "we couldn't check", never the old
            // card that says the next step rents a server: a server may
            // already be billing.
            const r = recoveryCheckFailed(e);
            setRecovery(r);
            setRecoveryUnavailable(false);
            return r;
        }
    }

    const onRecoveryButton = async (b: RecoveryButton) => {
        if (!operatorId || !recovery) return;
        const opId = operatorId;
        setRecoveryBusy(true);
        setRecoveryError(null);
        setRecoveryOutcome(null);
        try {
            const res = await performRecovery(b, opId, recovery, {
                // The auto-start effect runs the chain once consent is
                // given; setting the id first makes that run adopt the
                // server that exists instead of renting another.
                setExisting: (id) => {
                    setUseExisting(id);
                    adoptedIdRef.current = b === 'finish_here' ? id : null;
                },
                runBuild: () => {
                    setAwaitingBuildConsent(false);
                },
                setupRemoveServer: (op) =>
                    live ? Wizard.setupRemoveServer(op) : Promise.resolve(mockDestroyReport()),
                relayDestroy: (op, del, own) =>
                    live ? Wizard.relayDestroy(op, del, own) : Promise.resolve(mockDestroyReport()),
            });
            const next = afterRecovery(b, res);
            if (res.kind === 'deleted') {
                // The report stays on the card until the person has read
                // it; a relay that is gone leaves only through Done.
                setRecoveryOutcome(res.report);
                setRecoveryRetryButton(b);
            }
            if (next.leave) setRecoveryLeaving(true);
            if (next.requery) await queryRecovery(opId);
        } catch (e) {
            setRecoveryError(DESTRUCTIVE.has(b) ? deleteFailure(t, e, recovery) : explainFailure(t, e));
        } finally {
            setRecoveryBusy(false);
        }
    };

    /** Forget everything about the relay that was being built. */
    function resetAfterCancel() {
        setOperatorId(null);
        setStepIdx(0);
        setHostChosen(!canPickHost);
        setCompleted(NO_MARKS);
        setStage('idle');
        setFailedAt(null);
        setFp(null);
        setAlreadyProvisioned(false);
        setAlreadySigned(false);
        setHasStoredToken(false);
        setUseOtherKey(false);
        setAddonChoices([]);
        setAddonProgress({});
        setCancelRec(null);
        setCancelDestroyOpen(false);
        buildCancelAsked.current = false;
        setBuildCancelling(false);
        setRecoveryLeaving(false);
        setRecoveryOutcome(null);
        onCancel();
    }

    /** Cancel. Deleting what a setup rented is offered whenever there is
     *  a token to do it with; forgetting the relay alone is left for the
     *  case where nothing was rented or nothing can be looked at. */
    const onCancelPress = async () => {
        if (operatorId == null) return;
        const opId = operatorId;
        if (live && alreadyProvisioned) {
            // A server exists and is recorded: the same two-choice
            // teardown the relay list uses.
            setCancelDestroyOpen(true);
            return;
        }
        let rec: SetupRecovery | null = null;
        if (live) {
            try {
                rec = await Wizard.setupRecovery(opId);
            } catch (e) {
                // With a token stored, "could not look" must not turn
                // into a local-only cancel that strands a paid server:
                // offer the delete, which refuses safely if it cannot
                // look either.
                rec = hasStoredToken
                    ? recoveryFixture('unknown', {
                          provider: '',
                          check_error: 'failed',
                          started_at_unix: 0,
                          details: [String(e)],
                      })
                    : null;
            }
        } else if (harnessRecoverState()) {
            rec = recoveryFixture(harnessRecoverState()!);
        }
        if (rec && cancelPlan(rec) !== 'local') {
            setCancelOutcome(null);
            setCancelError(null);
            setCancelRec(rec);
            return;
        }
        // The app's own sheet (H-29); the body keeps the money line.
        const yes = await confirm.ask({
            title: t('pub.setup.cancel.title'),
            body: t(localCancelKey(rec)),
            confirmLabel: t('wiz.cancel.go'),
            cancelLabel: t('pub.setup.cancel.back'),
            danger: true,
        });
        if (!yes) return;
        if (live) {
            // The command returns nothing, which arrives as null: say
            // `true` ourselves, or success looks like run()'s failure and
            // the wizard stays open on a relay that no longer exists
            // (seen on the phone 2026-11-19).
            const ok = await run(() => Wizard.cancelAndCleanup(opId).then(() => true));
            if (ok === null) return;
        }
        resetAfterCancel();
    };

    /** "Remove this relay" after a stopped build. When the rollback said
     *  the server is deleted, the unfinished relay is only forgotten (it
     *  was already confirmed once); otherwise the usual cancel, which
     *  asks the hosting account what is left first. */
    const onCancelledRemove = async (confirmed: boolean) => {
        if (operatorId == null) return;
        if (!confirmed) {
            await onCancelPress();
            return;
        }
        if (live) {
            const ok = await run(() => Wizard.cancelAndCleanup(operatorId).then(() => true));
            if (ok === null) return;
        }
        resetAfterCancel();
    };

    const onCancelDelete = async () => {
        if (operatorId == null) return;
        setCancelBusy(true);
        setCancelError(null);
        try {
            // The report is shown in the sheet; the wizard leaves only
            // when the person presses Done (CancelSetupSheet.onDone).
            const { report } = await cancelDelete(operatorId, cancelPlan(cancelRec), (op, del, own) =>
                live ? Wizard.relayDestroy(op, del, own) : Promise.resolve(mockDestroyReport()),
            );
            setCancelOutcome(report);
        } catch (e) {
            setCancelError(deleteFailure(t, e, cancelRec));
        } finally {
            setCancelBusy(false);
        }
    };

    const onCancelKeep = async () => {
        if (operatorId == null) return;
        setCancelBusy(true);
        try {
            if (live) await Wizard.cancelAndCleanup(operatorId);
            resetAfterCancel();
        } catch (e) {
            setCancelError(explainFailure(t, e));
        } finally {
            setCancelBusy(false);
        }
    };

    const fakeProgress = async (
        phaseName: string,
        steps: Array<[string, number]>,
    ) => {
        for (const [detail, pct] of steps) {
            await new Promise((r) => setTimeout(r, 220));
            setBuildLog((l) => [
                ...l,
                { step: phaseName, message: detail, phase: phaseName, detail, pct },
            ]);
        }
    };

    /** Harness only (`?build=wait|unreachable`): the provision as the
     *  phone sees it on a slow network, slow enough to look at, and
     *  stoppable with Cancel like the real one. */
    const fakeHealthWait = async (mode: 'wait' | 'unreachable') => {
        const add = (ev: ProgressEvent) => setBuildLog((l) => appendEvent(l, ev, Date.now()));
        const box = '203.0.113.5';
        const helper = '198.51.100.7';
        const pause = (ms: number) => new Promise((r) => setTimeout(r, ms));
        for (const [step, message] of [
            ['provision_start', 'starting provisioning'],
            ['provision_create_server', 'Creating server on Hetzner'],
            ['provision_server_ready', `Server ready: ${box} — waiting for boot (up to 3 min)`],
            ['provision_cloud_firewall', 'Attaching Daal baseline firewall to server'],
            ['provision_cloud_firewall', `Opened a temporary cloud firewall window on port 9876 (the relay's health check) for ${helper}`],
            ['provision_cloud_firewall', `(optional log viewer) Opened a temporary cloud firewall window on port 22 for ${helper}`],
            ['provision_ssh_debug', '(optional log viewer) SSH observer waiting: dial tcp 203.0.113.5:22: i/o timeout'],
        ] as const) {
            add({ step, message });
            await pause(150);
        }
        const max = 60;
        for (let n = 1; n <= max; n++) {
            if (buildCancelAsked.current) {
                add({ step: 'provision_rollback', message: `Cancelled — removing the server that was just created (server_id=4242 ip=${box})`, rollback: 'start', cancelled: true, server_id: '4242', public_ip: box });
                await pause(600);
                add({ step: 'provision_rollback', message: 'Rolled back: the server has been deleted, nothing is billing', rollback: 'done', cancelled: true, server_id: '4242', public_ip: box, server_deleted: true, firewall_deleted: true, warnings: 0 });
                throw new Error('E_CANCELLED: setup cancelled');
            }
            const elapsed = 360 + n * 5;
            add({
                step: 'provision_health_wait',
                message: `Waiting for the relay to answer at ${box}:9876 (try ${n} of ${max}, ${clock(elapsed)} so far, window open for ${helper})`,
                attempt: n, max_attempts: max, elapsed_s: elapsed, box_ip: box, helper_ip: helper, port: 9876,
            });
            if (mode === 'unreachable' && n === 3) {
                add({ step: 'provision_health_unreachable', message: 'The relay is up (port 443 answers) but its health check on port 9876 has not answered this device in 6:15. That may be the network between this device and the relay. Still waiting, up to 60 tries.', box_ip: box, helper_ip: helper });
            }
            await pause(900);
        }
        throw new Error('hetzner: health check timed out after 60 attempts');
    };

    /** Cancel during the build: asks once, then stops the provision,
     *  which deletes the server and firewall it rented. */
    const onBuildCancel = async () => {
        if (operatorId == null || buildCancelAsked.current) return;
        const yes = await confirm.ask({
            title: t('wiz.build.cancel.title'),
            body: t('wiz.build.cancel.body'),
            confirmLabel: t('wiz.build.cancel.go'),
            cancelLabel: t('wiz.build.cancel.keep'),
            danger: true,
        });
        if (!yes || buildCancelAsked.current) return;
        buildCancelAsked.current = true;
        setBuildCancelling(true);
        if (live) {
            try {
                await Wizard.provisionCancel(operatorId);
            } catch (e) {
                buildCancelAsked.current = false;
                setBuildCancelling(false);
                setError(String(e));
            }
        }
    };

    // ---- Screen 2: load sizes + existing servers on entry ----

    /** Every server on the account, each with its place. A failure is
     *  said (`existingError`) and never read as "none": a server the list
     *  did not show may still be billing, or be a relay's. The sizes stay
     *  usable either way. Outside the app (the harness) the list comes
     *  from the fake shell when it answers, and is empty otherwise. */
    async function loadExisting(opId: number): Promise<void> {
        try {
            const r = await Wizard.listExistingServers(opId);
            const rows = sortServers(r.servers ?? []);
            setExistingServers(rows);
            setExistingCurrency(r.currency || 'EUR');
            setReuseSupported(r.reuse_supported !== false);
            setExistingError(false);
            // A pick the new list no longer offers is dropped, never
            // carried into the build.
            setUseExisting((cur) => (cur && rows.some((x) => x.id === cur && x.can_pick) ? cur : null));
            setTakeOver((cur) =>
                cur && rows.some((x) => x.id === cur.serverId && x.place === 'here' && x.relay_id === cur.relayId) ? cur : null,
            );
        } catch (e) {
            setExistingServers([]);
            // Outside the app a shell that does not answer the command at
            // all (a plain browser, a harness page without it) is "none";
            // a fake shell that answers with an error shows the error.
            const missing = !live && /E_NOT_BUILT|fake shell has no|TypeError|Cannot read/i.test(String(e));
            if (!missing) {
                setExistingError(true);
                setUseExisting(null);
                setTakeOver(null);
            }
        }
    }

    useEffect(() => {
        if (STEPS[stepIdx]?.id !== 'plan') return;
        if (!operatorId) return;
        setLoadingOptions(true);
        (async () => {
            try {
                if (!live) await loadExisting(operatorId);
                if (live) {
                    const [types] = await Promise.all([
                        Wizard.listServerTypes(operatorId, autoRegion),
                        loadExisting(operatorId),
                    ]);
                    const filtered = hideDominated(
                        types
                            .filter(
                                (st) =>
                                    // Never offer a machine the relay
                                    // artifacts cannot run on — see
                                    // SUPPORTED_ARCH.
                                    st.arch === SUPPORTED_ARCH &&
                                    st.monthly_eur > 0 &&
                                    st.monthly_eur <= 20,
                            )
                            .sort((a, b) => a.monthly_eur - b.monthly_eur),
                    );
                    setServerOptions(filtered);
                    // A stale or hardcoded default must never survive a
                    // successful fetch — that is exactly how the retired
                    // `cx22` kept reaching the provisioner. Nor may the
                    // seed beat the cheapest size the list marks best
                    // value (F2): only a restored or picked size stays.
                    if (
                        filtered.length > 0 &&
                        (!serverTypeChosen.current || !filtered.some((o) => o.id === serverType))
                    ) {
                        setServerType(filtered[0].id);
                    }
                } else {
                    // Harness data mirrors the real catalogue shape,
                    // including the ARM rows the live filter drops —
                    // this is the case that must never reach the UI.
                    const preview = hideDominated(
                        [
                            { id: 'cax11', description: 'CAX11', cpus: 2, memory_gb: 4, disk_gb: 40, monthly_eur: 3.79, hourly_eur: 0.006, location: 'fsn1', arch: 'arm' },
                            { id: 'cpx12', description: 'CPX12', cpus: 1, memory_gb: 2, disk_gb: 40, monthly_eur: 14.36, hourly_eur: 0.023, location: 'fsn1', arch: 'x86' },
                            { id: 'cpx22', description: 'CPX22', cpus: 2, memory_gb: 4, disk_gb: 80, monthly_eur: 19.36, hourly_eur: 0.031, location: 'fsn1', arch: 'x86' },
                        ]
                            .filter((st) => st.arch === SUPPORTED_ARCH)
                            .sort((a, b) => a.monthly_eur - b.monthly_eur),
                    );
                    setServerOptions(preview);
                    if (!serverTypeChosen.current && preview.length > 0) setServerType(preview[0].id);
                }
            } catch (e) {
                setError(String(e));
            } finally {
                setLoadingOptions(false);
            }
        })();
    }, [stepIdx, operatorId]); // eslint-disable-line react-hooks/exhaustive-deps

    /** A tap on a server under "Your existing servers". `useExisting`
     *  is set only here and in onPickChoice, never straight from a row:
     *  a server that may be in use, or that Daal did not make, is wiped
     *  only after a confirm that says so. */
    async function onPickServer(srv: ServerRow) {
        setPickNote(null);
        if (!srv.can_pick) return;
        if (useExisting === srv.id) {
            setUseExisting(null);
            setTakeOver(null);
            return;
        }
        if (srv.place === 'this_setup') {
            // This setup's own server (its journal names it): today's
            // silent pick.
            setTakeOver(null);
            setUseExisting(srv.id);
            return;
        }
        if (srv.place === 'here') {
            setPickRow(srv);
            return;
        }
        const yes = await confirm.ask({
            title: t('wiz.pick.title'),
            body:
                srv.place === 'not_daal'
                    ? t('pub.servers.warn.not_daal')
                    : [t('pub.servers.warn.elsewhere'), t('wiz.pick.wipe')].join('\n'),
            confirmLabel: t('wiz.pick.use'),
            cancelLabel: t('common.cancel'),
            danger: true,
        });
        if (!yes) return;
        setTakeOver(null);
        setUseExisting(srv.id);
    }

    /** The choice on "Use <relay>'s server?". */
    async function onPickChoice(row: ServerRow, c: PickChoice) {
        setPickRow(null);
        if (row.relay_id == null) return;
        if (c === 'fresh') {
            // Only where the sheet offered it; the shell checks again at
            // Build, under the relay's lock.
            if (row.fresh_blocked !== '') return;
            setTakeOver({ relayId: row.relay_id, serverId: row.id, relay: relayLabel(row) });
            setUseExisting(row.id);
            return;
        }
        // Rebuild <relay>: nothing is built here. The draft goes only if
        // it holds nothing (the shell decides); otherwise it stays in the
        // list as unfinished.
        if (!onRebuildRelay) return;
        if (operatorId) {
            try {
                await Wizard.discardEmptyDraft(operatorId);
            } catch {
                // Kept: it stays resumable from the list.
            }
        }
        onRebuildRelay(row.relay_id);
    }

    // ---- Screen 3: the build chain ----

    // Ordering is a hard constraint: selectProfile writes region +
    // server_type into the pre-provision record and publisherKeygen
    // writes the pubkey into it; provisionRun reads all three back out.
    const runBuild = async (existingOverride?: string) => {
        if (!operatorId) return;
        const existingId = existingOverride ?? useExisting ?? undefined;
        const opId = operatorId;
        setError(null);
        setFailedAt(null);
        setHelperIpRepair(null);
        setBuildLog([]);
        buildCancelAsked.current = false;
        setBuildCancelling(false);
        setBusy(true);
        try {
            // 0. Helper IP must exist before ANY mgmt-plane call.
            //    Detect + persist once; every command reads it from the
            //    DB from here on. Failure here is not fatal — the
            //    per-call withHelperIp wrapper gets a second chance.
            if (live) await ensureHelperIp(opId);

            // 1. Profile — cheap, idempotent, no secrets. Skipped once
            //    the box exists: the record then holds the provisioned
            //    OperatorRecord (mgmt port, TLS pin, box connection
            //    material), and region/server_type are facts about a
            //    running machine rather than a pending choice. Rust
            //    refuses the write for the same reason; this keeps the
            //    stage strip honest about what actually ran.
            if (!alreadyProvisioned) {
                if (
                    (await stageRun('profile', () =>
                        live
                            ? Wizard.selectProfile(
                                  opId,
                                  autoRegion,
                                  serverType,
                                  toolboxProfile,
                                  enabledFamilies,
                              )
                            : Promise.resolve(),
                    )) === STAGE_FAILED
                ) {
                    return;
                }
            } else {
                setStage('profile');
            }

            // 2. Keys — skipped when the operator already has a pubkey.
            if (!fp) {
                const k = await stageRun('keys', () =>
                    live ? Wizard.publisherKeygen(opId) : Promise.resolve(MOCK_FP),
                );
                if (k === STAGE_FAILED) return;
                setFp(k);
            }

            // 3. Provision — streams into the combined log. Skipped on a
            //    resume where the box is already up, or renting a second
            //    server would be the "fix".
            if (!alreadyProvisioned) {
                const p = await stageRun('provision', () =>
                    live
                        ? withHelperIp(opId, () =>
                              Wizard.provisionRun(
                                  opId,
                                  existingId,
                                  // "Start fresh": the relay whose server
                                  // this is. The shell takes it over only
                                  // if it still is, under its lock.
                                  takeOver && takeOver.serverId === existingId ? takeOver.relayId : null,
                              ),
                          )
                        : harnessBuildPreview()
                          ? fakeHealthWait(harnessBuildPreview()!)
                          : fakeProgress('provision', [
                              ['create server', 10],
                              ['await SSH', 40],
                              ['toolbox bring-up', 80],
                              ['done', 100],
                          ]),
                );
                if (p === STAGE_FAILED) {
                    // A failed finish-on-this-server was rolled back,
                    // which deleted that server: its id must not ride
                    // into the next try. The person's own server is
                    // never rolled back and stays chosen.
                    const origin = existingId && existingId === adoptedIdRef.current ? 'created' : 'yours';
                    setUseExisting((cur) => existingAfterFailure(cur, origin));
                    adoptedIdRef.current = null;
                    return;
                }
                setAlreadyProvisioned(true);
                if (buildCancelAsked.current) {
                    // The relay finished before the stop reached it: it
                    // is a real server now, so the stop is the same
                    // teardown the relay list offers.
                    setBuildCancelling(false);
                    setFailedAt('sign');
                    setStage('cancelled');
                    setCancelDestroyOpen(true);
                    return;
                }
            } else {
                setStage('provision');
            }

            // 4. Sign — streams wizard://sign-event into the same log.
            //    Skipped once it has succeeded, so a retry triggered by
            //    a later stage doesn't redo the ~30s bind.
            if (!alreadySigned) {
                const bind = await stageRun('sign', () =>
                    live
                        ? Wizard.signRelaypack(
                              opId,
                              // One constant, shared with the Go and
                              // Rust sides; see ./phase.ts.
                              RELAYPACK_PHASE,
                              '',
                              nickname.trim() || `daal-relay-${opId}`,
                          )
                        : fakeProgress('sign', [
                              ['collect endpoints', 25],
                              ['canonicalize', 60],
                              ['sign', 90],
                              ['done', 100],
                          ]).then<BindResult>(() => ({
                              sbp_path: 'Daal app storage',
                              fingerprint_hex: 'aa'.repeat(16),
                              sbp_sha256: 'bb'.repeat(32),
                          })),
                );
                if (bind === STAGE_FAILED) return;
                // The BindResult itself is not kept: the relay home
                // enumerates artifacts from disk, so a React copy of the
                // path would only be a second source of truth.
                setAlreadySigned(true);
            }

            // 5. Produce the CONNECTABLE shared .sbp. This mints the
            //    shared r0 user and rewrites the profiles with its
            //    working credentials (~10-20s). Without it the user
            //    would be handed the raw signed bundle, which no phone
            //    can actually connect with.
            const shared = await stageRun('share', () =>
                live
                    ? withHelperIp(opId, () => Wizard.produceSharedSbp(opId))
                    : Promise.resolve({
                          sbp_path: 'Daal app storage',
                          server: 'mock',
                      }),
            );
            if (shared === STAGE_FAILED) return;

            setStage('done');
            mark('build');
            // No automatic hand-off: the done screen's next step is "Add
            // the first person" (H-54), so it stays until it is chosen.
        } finally {
            setBusy(false);
        }
    };

    // Auto-start the build on entering screen 3. Machine work does not
    // need a consent tap it already got on screen 2; the old "Provision
    // now" and "Build relay pack" buttons only existed because each
    // phase had its own step to fill.
    //
    // The one exception is a RESUME that lands here with no box yet.
    // The consent on screen 2 was given in a session that is gone, and
    // with it the "use a server I already own" choice: `useExisting`
    // lives only in React state, so an auto-started resume takes the
    // create-new branch and rents a second billable server — after the
    // plan screen said "no new charges". Hetzner's idempotency is keyed
    // on the derived name, which an existing server does not have, so
    // nothing catches it. Ask before spending money.
    // A resume that would rent a server first asks what is already
    // there (D1). Re-asked whenever the card comes back.
    useEffect(() => {
        if (!awaitingBuildConsent || !operatorId) return;
        if (STEPS[stepIdx]?.id !== 'build') return;
        void queryRecovery(operatorId);
    }, [awaitingBuildConsent, operatorId, stepIdx]); // eslint-disable-line react-hooks/exhaustive-deps

    // Harness preview: `?recover=<state>` lands on the recovery card.
    useEffect(() => {
        if (live) return;
        if (!harnessRecoverState()) return;
        setOperatorId((id) => id ?? 1);
        setStepIdx(BUILD_IDX);
        setAwaitingBuildConsent(true);
    }, [live]);

    // The extras chosen before the build, once the relay is built: the
    // share stage has just had the relay's management answer, so it
    // works. Applied once per relay; each is taken out of the stored
    // choice before it runs (wizardAddons.ts), and a failure is kept for
    // the relay page, never a failed build.
    const addonsAppliedFor = useRef<number | null>(null);
    useEffect(() => {
        if (stage !== 'done' || !operatorId) return;
        if (addonsAppliedFor.current === operatorId) return;
        const kinds = addonChoices;
        if (kinds.length === 0) return;
        addonsAppliedFor.current = operatorId;
        void applyAddonChoices(operatorId, kinds, {
            accounts: readAccounts,
            onState: (kind, st) => setAddonProgress((p) => ({ ...p, [kind]: st })),
            run: live ? undefined : () => new Promise<void>((r) => setTimeout(r, 220)),
        });
    }, [stage, operatorId, addonChoices, live]);

    const runBuildRef = useRef(runBuild);
    runBuildRef.current = runBuild;
    useEffect(() => {
        if (STEPS[stepIdx]?.id !== 'build') return;
        if (stage !== 'idle') return;
        if (!operatorId) return;
        if (awaitingBuildConsent) return;
        const h = setTimeout(() => { void runBuildRef.current(); }, 400);
        return () => clearTimeout(h);
    }, [stepIdx, stage, operatorId, awaitingBuildConsent]);

    const step = STEPS[stepIdx];
    const wait = healthWait(buildLog);
    const notAnswering = upButNotAnswering(buildLog);
    const building =
        stage !== 'idle' && stage !== 'done' && stage !== 'failed' && stage !== 'cancelled';

    // System Back: one step back, else back to the list it came from.
    // While the build runs it is refused and says why.
    const [backNotice, setBackNotice] = useState<string | null>(null);
    useEffect(() => {
        if (!backNotice) return;
        const h = setTimeout(() => setBackNotice(null), 4000);
        return () => clearTimeout(h);
    }, [backNotice]);
    const keyAfterHost = stepIdx === 0 && hostChosen && canPickHost;
    useBack(
        stepIdx > 0 || keyAfterHost || !!rootBack || recoveryLeaving,
        () => {
            switch (
                wizardBack({
                    building,
                    stepIdx,
                    hasRootBack: !!rootBack,
                    busyElsewhere: recoveryBusy || cancelBusy || busy,
                    leavesOnlyByDone: recoveryLeaving,
                    keyAfterHost,
                })
            ) {
                case 'refuse':
                    setBackNotice('pub.back.setup_running');
                    return;
                case 'wait':
                    setBackNotice('pub.back.wait');
                    return;
                case 'done':
                    resetAfterCancel();
                    return;
                case 'step':
                    setStepIdx(stepIdx - 1);
                    return;
                case 'host':
                    setHostChosen(false);
                    return;
                case 'root':
                    rootBack?.();
                    return;
                default:
                    return;
            }
        },
        'page',
    );
    // How far the chain got: the number on the build step.
    const stageIdx = BUILD_STAGES.findIndex(
        (s) => s.id === (stage === 'failed' || stage === 'cancelled' ? failedAt : stage),
    );

    /** The hosting account is connected: no key to paste (the person
     *  can still choose a different one). */
    const skipKey =
        accountConnected === true && !useOtherKey && !hasStoredToken && operatorId == null;

    /** A failed build step has its own line; the red box stays away. */
    const errorInBuildCard = step.id === 'build' && stage === 'failed';
    /** The raw text goes into the build log's "Details" when it is drawn. */
    const errorRawInLog = step.id === 'build' && buildLog.length > 0 && stage !== 'done';

    // ---- Render ----

    return (
        <div
            // A computer: the centred column every desktop page uses.
            className={isDesktop ? 'd2-col d2-col--list' : undefined}
            style={
                isDesktop
                    ? { color: 'var(--fg)' }
                    : {
                          width: '100%',
                          boxSizing: 'border-box',
                          // A --content-max column on a tablet.
                          maxWidth: isPhone ? undefined : 'calc(var(--content-max) + 64px)',
                          // On phones the MobileShell <main> already provides the
                          // horizontal gutter; doubling it crushes the content.
                          padding: isPhone ? '0 0 16px' : '16px 32px 32px',
                          color: 'var(--fg)',
                      }
            }
        >
            <PageHeader
                title={t('wiz.heading')}
                badge={
                    !live ? (
                        <Badge tone="neutral" size="sm">
                            {t('wiz.harness.preview')}
                        </Badge>
                    ) : undefined
                }
            />

            {/* Three screens fit in a strip. The old build had a 220px
                desktop side rail and a separate phone pager component
                for seven steps; neither earns its space at three. */}
            {backNotice && (
                <div
                    role="status"
                    data-testid="wizard-back-refused"
                    style={{ fontSize: 13, color: 'var(--gold)', margin: '0 0 10px', lineHeight: 1.5 }}
                >
                    {t(backNotice)}
                </div>
            )}

            <StepStrip
                stepIdx={stepIdx}
                completed={completed}
                ready={step.id === 'build' && stage === 'done'}
                locked={building}
                onJump={setStepIdx}
                t={t}
                digits={readerNum}
                titleKey={onHostList ? 'wiz.host.title' : undefined}
            />

            <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <Card>
                    {!(step.id === 'build' && stage === 'done') && !onHostList && step.blurbKey && (
                        <p
                            style={{
                                color: step.id === 'cloud' ? 'var(--fg)' : 'var(--muted)',
                                fontSize: 14,
                                lineHeight: 1.5,
                                margin: '0 0 14px',
                                maxInlineSize: '64ch',
                            }}
                            data-testid={step.id === 'cloud' ? 'wizard-cost' : undefined}
                        >
                            {t(step.blurbKey)}
                        </p>
                    )}

                    {/* One plain line (CALM-TEXT). A failed build step
                        says what was not made in its own line below, so
                        the box stays away there; the raw text goes into
                        the build log's "Details", or a fold of its own. */}
                    {error && !errorInBuildCard && (
                        <div
                            data-testid="wizard-error"
                            style={{
                                background: 'rgba(200,85,61,0.10)',
                                border: '1px solid rgba(200,85,61,0.40)',
                                color: 'var(--red)',
                                padding: 10,
                                borderRadius: 'var(--radius-md)',
                                marginBottom: 10,
                                fontSize: 13,
                                lineHeight: 1.5,
                                wordBreak: 'break-word',
                            }}
                        >
                            {errorPlain ? error : explainFailure(t, error).message}
                            {!errorPlain && !errorRawInLog && (
                                <div style={{ color: 'var(--muted)' }}>
                                    <Disclosure summary={t('ui.details')} dataButton="wizard-error-details">
                                        <RawText text={error} />
                                    </Disclosure>
                                </div>
                            )}
                        </div>
                    )}

                    {/* ===== SCREEN 1a: WHERE THE RELAY LIVES ===== */}
                    {onHostList && (
                        <HostList
                            t={t}
                            provider={provider}
                            onPick={(id) => {
                                if (id === provider) return;
                                const def = CLOUD_PROVIDERS.find((p) => p.id === id)!;
                                setProvider(id);
                                setServerType(def.defaultServer);
                                serverTypeChosen.current = false;
                                setServerOptions([]);
                                setUseExisting(null);
                                setTakeOver(null);
                                setExistingServers([]);
                            }}
                            onCancel={onCancel}
                            onContinue={() => {
                                setError(null);
                                setHostChosen(true);
                            }}
                        />
                    )}

                    {/* ===== SCREEN 1b: CLOUD ACCOUNT ===== */}
                    {step.id === 'cloud' && !onHostList && (
                        <div>
                            {/* No provider chooser (H-46): Hetzner is the
                                only one that works. The provider code path
                                stays; only the "Coming soon" tiles went.
                                The token path appears once, here, as a
                                numbered guide (H-47). */}
                            {skipKey ? (
                                <div data-testid="wizard-account-connected" style={{ display: 'grid', gap: 6, justifyItems: 'start', marginBottom: 14 }}>
                                    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                                        <StateIcon state="ok" size={20} />
                                        <span style={{ fontSize: 14, lineHeight: 1.5, color: 'var(--fg)', fontWeight: 600 }}>
                                            {fmt(t('wiz.provider.account.using'), { name: t(providerDef.labelKey) })}
                                        </span>
                                    </div>
                                    <Button
                                        variant="link"
                                        size="sm"
                                        onClick={() => setUseOtherKey(true)}
                                        dataButton="use-other-key"
                                        style={{ paddingInline: 0 }}
                                    >
                                        {t('wiz.provider.account.other')}
                                    </Button>
                                </div>
                            ) : (
                            <>
                            <ol
                                data-testid="wizard-guide"
                                style={{
                                    listStyle: 'none',
                                    margin: '0 0 16px',
                                    padding: 0,
                                    display: 'grid',
                                    gap: 10,
                                }}
                            >
                                {(['signup', 'wiz.guide.2'] as const).map((k, i) => (
                                    <li key={k} style={{ display: 'flex', gap: 10, alignItems: 'flex-start' }}>
                                        <span
                                            aria-hidden
                                            style={{
                                                width: 24,
                                                height: 24,
                                                flexShrink: 0,
                                                borderRadius: '50%',
                                                background: 'var(--surface-3)',
                                                color: 'var(--fg)',
                                                display: 'inline-flex',
                                                alignItems: 'center',
                                                justifyContent: 'center',
                                                fontSize: 13,
                                                fontWeight: 600,
                                            }}
                                        >
                                            {isRTL ? toFaDigits(String(i + 1)) : i + 1}
                                        </span>
                                        <span style={{ fontSize: 14, lineHeight: 1.5, color: 'var(--fg)', minWidth: 0 }}>
                                            {/* CALM-TEXT: step 1 is its link alone, as on the Accounts sheets. */}
                                            {k !== 'signup' && t(k)}
                                            {i === 0 && providerDef.signupUrl && (
                                                <>
                                                    <Button
                                                        variant="link"
                                                        trailing={<Icon name="external" size={14} />}
                                                        onClick={() => openExternal(providerDef.signupUrl)}
                                                        dataButton="hetzner-signup"
                                                        style={{ paddingBlock: 0, minHeight: 44, marginBlock: -6 }}
                                                    >
                                                        {t('wiz.provider.signup')}
                                                    </Button>
                                                </>
                                            )}
                                        </span>
                                    </li>
                                ))}
                            </ol>

                            <Label>{t('wiz.provider.token')}</Label>
                            <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 6 }}>
                                <Input
                                    type="password"
                                    placeholder={t('wiz.provider.token.placeholder')}
                                    value={token}
                                    onChange={(e) => setToken(e.target.value)}
                                    autoCapitalize="off"
                                    autoCorrect="off"
                                    spellCheck={false}
                                    style={{ flex: 1, minWidth: 0 }}
                                />
                                <Button
                                    variant="secondary"
                                    leading="paste"
                                    dataButton="paste-key"
                                    onClick={async () => {
                                        try {
                                            const text = await readClipboardText();
                                            if (text && text.trim()) {
                                                setToken(text.trim());
                                                return;
                                            }
                                        } catch {
                                            /* the web view would not read it */
                                        }
                                        setErrorText(t('wiz.provider.token.paste_failed'));
                                        setErrorPlain(true);
                                    }}
                                >
                                    {t('ui.paste')}
                                </Button>
                            </div>
                            {/* CALM-TEXT: a line only when a key is already
                                saved; the default case says nothing. */}
                            {hasStoredToken || (!useOtherKey && canReuseSaved(savedElsewhere, token, hasStoredToken)) ? (
                                <div
                                    style={{
                                        fontSize: 13,
                                        color: 'var(--muted)',
                                        lineHeight: 1.5,
                                        marginBottom: 14,
                                    }}
                                >
                                    {hasStoredToken
                                        ? t('wiz.provider.token.stored')
                                        : savedKeyLine(t, savedElsewhere!.nickname)}
                                </div>
                            ) : (
                                <div style={{ height: 8 }} />
                            )}

                            {useOtherKey && accountConnected && (
                                <Button
                                    variant="link"
                                    size="sm"
                                    onClick={() => {
                                        setUseOtherKey(false);
                                        setToken('');
                                    }}
                                    dataButton="use-account-key"
                                    style={{ paddingInline: 0, marginBottom: 8 }}
                                >
                                    {t('wiz.provider.account.back')}
                                </Button>
                            )}
                            </>
                            )}

                            <NavRow
                                t={t}
                                backLabel={t(canPickHost ? 'wiz.nav.back' : 'wiz.nav.cancel')}
                                onBack={canPickHost ? () => setHostChosen(false) : onCancel}
                                nextDisabled={
                                    busy ||
                                    (!skipKey &&
                                        !token.trim() &&
                                        !hasStoredToken &&
                                        (!savedElsewhere || useOtherKey))
                                }
                                onNext={async () => {
                                    if (!live) {
                                        setOperatorId((id) => id ?? mockNextId++);
                                        mark('cloud');
                                        setStepIdx(1);
                                        return;
                                    }
                                    // Passing the existing operatorId is
                                    // what stops Back→Next from silently
                                    // creating a duplicate operator row:
                                    // store_cloud_token used to INSERT on
                                    // every call.
                                    if (!token.trim() && hasStoredToken) {
                                        mark('cloud');
                                        setStepIdx(1);
                                        return;
                                    }
                                    const dbId = await run(() =>
                                        skipKey ||
                                        (!useOtherKey && canReuseSaved(savedElsewhere, token, hasStoredToken))
                                            ? Wizard.reuseCloudToken(provider)
                                            : Wizard.storeCloudToken(
                                                  provider,
                                                  token,
                                                  operatorId ?? undefined,
                                              ),
                                    );
                                    if (dbId == null) return;
                                    setOperatorId(dbId);
                                    // A relay made on this build never had
                                    // other words: its page must not say
                                    // they changed, even when the done
                                    // screen is never shown (review 2C-R4).
                                    markCheckWordsSeen(dbId);
                                    setHasStoredToken(true);
                                    mark('cloud');
                                    setStepIdx(1);
                                }}
                            />
                        </div>
                    )}

                    {/* ===== SCREEN 2: NAME, REGION & SIZE ===== */}
                    {step.id === 'plan' && (
                        <div>
                            {/* One name field, not two. The old wizard had
                                a "Server name" on step 1 that was typed and
                                thrown away, plus a separate relay-pack name
                                on step 6 that lived only in React state —
                                so two relays were indistinguishable in the
                                picker and every share staged to the same
                                filename. */}
                            <Label>{t('wiz.plan.name.label')}</Label>
                            <Input
                                placeholder={t('wiz.plan.name.default')}
                                value={nickname}
                                onChange={(e) => setNickname(e.target.value)}
                            />
<div style={{ height: 16 }} />

                            {loadingOptions && (
                                <div
                                    style={{
                                        textAlign: 'center',
                                        padding: 20,
                                        color: 'var(--muted)',
                                        fontSize: 13,
                                    }}
                                >
                                    {t('wiz.plan.loading')}
                                </div>
                            )}

                            {/* Servers already on the account: every one,
                                each with where it stands (server visibility
                                §6.4). A row the shell will not let this
                                setup use is shown, dimmed, and does
                                nothing. A list that could not be read says
                                so, with Try again; the sizes stay usable. */}
                            {!loadingOptions &&
                                reuseSupported &&
                                (existingServers.length > 0 || existingError || pickNote !== null) && (
                                <>
                                    <SubHead>{t('wiz.plan.existing.title')}</SubHead>
                                    {pickNote !== null && (
                                        <div
                                            data-testid="existing-note"
                                            style={{ fontSize: 13, color: 'var(--red)', lineHeight: 1.5, marginBottom: 8 }}
                                        >
                                            {pickNote}
                                        </div>
                                    )}
                                    {existingError && (
                                        <div
                                            data-testid="existing-failed"
                                            style={{
                                                display: 'flex',
                                                alignItems: 'center',
                                                gap: 10,
                                                flexWrap: 'wrap',
                                                fontSize: 13,
                                                color: 'var(--muted)',
                                                marginBottom: 10,
                                            }}
                                        >
                                            <span>{t('wiz.plan.existing.failed')}</span>
                                            <Button
                                                variant="secondary"
                                                size="sm"
                                                dataButton="existing-retry"
                                                onClick={() => {
                                                    if (!operatorId) return;
                                                    setPickNote(null);
                                                    void loadExisting(operatorId);
                                                }}
                                            >
                                                {t('common.retry')}
                                            </Button>
                                        </div>
                                    )}
                                    <div
                                        style={{
                                            display: 'flex',
                                            flexDirection: 'column',
                                            gap: 8,
                                            marginBottom: 10,
                                        }}
                                    >
                                        {existingServers.map((srv) => {
                                            const sel = useExisting === srv.id;
                                            return (
                                                <button
                                                    key={srv.id}
                                                    type="button"
                                                    data-button="existing-server"
                                                    data-server={srv.id}
                                                    data-place={srv.place}
                                                    aria-disabled={!srv.can_pick || undefined}
                                                    aria-pressed={sel}
                                                    onClick={() => void onPickServer(srv)}
                                                    style={{
                                                        ...optionStyle(
                                                            sel,
                                                            '#4caf50',
                                                            'rgba(76,175,80,0.10)',
                                                        ),
                                                        ...(srv.can_pick ? null : { opacity: 0.55, cursor: 'default' }),
                                                    }}
                                                >
                                                    <div style={{ flex: 1, minWidth: 0, textAlign: 'start' }}>
                                                        <div style={{ fontSize: 14, fontWeight: 600 }}>
                                                            <bdi dir="ltr">{srv.name || srv.id}</bdi>
                                                        </div>
                                                        <div
                                                            data-testid="existing-place"
                                                            // Each line takes its own direction: an English
                                                            // stand-in in a Persian list keeps its word order.
                                                            style={{ fontSize: 12, color: 'var(--fg)', marginTop: 2, unicodeBidi: 'plaintext' }}
                                                        >
                                                            {placeLine(dt, srv)}
                                                        </div>
                                                        <div
                                                            style={{
                                                                fontSize: 11,
                                                                color: 'var(--muted)',
                                                                marginTop: 2,
                                                            }}
                                                        >
                                                            <bdi dir="ltr">
                                                                {srv.server_type.toUpperCase()} · {srv.location}
                                                            </bdi>
                                                            {' · '}
                                                            {priceLine(t, srv.monthly_cents, existingCurrency)}
                                                        </div>
                                                    </div>
                                                </button>
                                            );
                                        })}
                                    </div>
                                </>
                            )}

                            {/* New-server sizes. Strictly dominated plans
                                are filtered out upstream — a worse machine
                                for more money is noise the user has to
                                spot by hand. */}
                            {!loadingOptions &&
                                serverOptions.length > 0 &&
                                !useExisting && (
                                    <>
                                        {reuseSupported && (existingServers.length > 0 || existingError) && (
                                            <SubHead>
                                                {t('wiz.plan.new.title')}
                                            </SubHead>
                                        )}
                                        <div
                                            style={{
                                                display: 'flex',
                                                flexDirection: 'column',
                                                gap: 8,
                                                marginBottom: 14,
                                            }}
                                        >
                                            {serverOptions.map((opt, i) => {
                                                const sel = serverType === opt.id;
                                                return (
                                                    <button
                                                        key={opt.id}
                                                        onClick={() => {
                                                            setUseExisting(null);
                                                            setTakeOver(null);
                                                            setServerType(opt.id);
                                                            serverTypeChosen.current = true;
                                                        }}
                                                        style={optionStyle(
                                                            sel,
                                                            'var(--gold)',
                                                            'rgba(201,162,58,0.10)',
                                                        )}
                                                    >
                                                        <div style={{ flex: 1 }}>
                                                            <div
                                                                style={{
                                                                    display: 'flex',
                                                                    alignItems:
                                                                        'center',
                                                                    gap: 6,
                                                                }}
                                                            >
                                                                <span
                                                                    style={{
                                                                        fontSize: 14,
                                                                        fontWeight: 600,
                                                                    }}
                                                                >
                                                                    {opt.id.toUpperCase()}
                                                                </span>
                                                                {i === 0 && (
                                                                    <Badge tone="gold" size="sm">
                                                                        {t('wiz.plan.badge.best')}
                                                                    </Badge>
                                                                )}
                                                            </div>
                                                            <div
                                                                style={{
                                                                    fontSize: 12,
                                                                    color: 'var(--muted)',
                                                                    marginTop: 2,
                                                                }}
                                                            >
                                                                {fmt(
                                                                    t('wiz.plan.spec'),
                                                                    {
                                                                        cpus: readerNum(opt.cpus),
                                                                        mem: readerNum(opt.memory_gb),
                                                                        disk: readerNum(opt.disk_gb),
                                                                    },
                                                                )}
                                                            </div>
                                                        </div>
                                                        <div
                                                            style={{
                                                                fontSize: 15,
                                                                fontWeight: 700,
                                                                color: sel
                                                                    ? 'var(--gold)'
                                                                    : 'var(--fg)',
                                                                whiteSpace: 'nowrap',
                                                            }}
                                                        >
                                                            {fmt(
                                                                t('wiz.plan.price'),
                                                                {
                                                                    eur: readerNum(opt.monthly_eur.toFixed(2)),
                                                                },
                                                            )}
                                                        </div>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    </>
                                )}

                            {/* A failed catalogue fetch used to be
                                invisible: the hardcoded default stayed
                                selected and Next stayed enabled, so the
                                user shipped a dead server type to the
                                provisioner. */}
                            {!loadingOptions &&
                                serverOptions.length === 0 &&
                                existingServers.length === 0 && (
                                    <EmptyHint>{t('wiz.plan.empty')}</EmptyHint>
                                )}

                            {/* Opt-in transport families. Hidden once the
                                box exists: the family set is baked into
                                the server at build time and cannot be
                                changed from here. */}
                            {!alreadyProvisioned && (
                                <MoreWaysToConnect
                                    t={t}
                                    profileSlug={toolboxProfile}
                                    locale={locale}
                                    open={moreWaysOpen}
                                    onToggleOpen={() => setMoreWaysOpen((o) => !o)}
                                    selected={extraFamilies}
                                    disabled={busy}
                                    onChange={(family, on) => {
                                        const next = toggleExtraFamily(
                                            toolboxProfile,
                                            extraFamilies,
                                            family,
                                            on,
                                        );
                                        setExtraFamilies(next);
                                        if (operatorId) {
                                            rememberExtraFamilies(
                                                operatorId,
                                                toolboxProfile,
                                                next,
                                            );
                                        }
                                    }}
                                />
                            )}

                            {useExisting && (
                                <div
                                    style={{
                                        fontSize: 13,
                                        color: 'var(--muted)',
                                        margin: '8px 0 14px',
                                        lineHeight: 1.5,
                                    }}
                                >
                                    {takeOver && takeOver.serverId === useExisting ? (
                                        <span data-testid="existing-fresh-line">
                                            {t('wiz.plan.existing.fresh.line').replace('{relay}', isolate(takeOver.relay))}
                                        </span>
                                    ) : (
                                        t('wiz.plan.footnote.existing')
                                    )}
                                </div>
                            )}

                            <NavRow
                                t={t}
                                backLabel={t('wiz.nav.back')}
                                onBack={() => setStepIdx(0)}
                                nextDisabled={
                                    busy ||
                                    loadingOptions ||
                                    !operatorId ||
                                    (!serverOptions.some(
                                        (o) => o.id === serverType,
                                    ) &&
                                        !useExisting)
                                }
                                nextLabel={t('common.continue')}
                                onNext={async () => {
                                    if (!operatorId) return;
                                    if (live) {
                                        await run(() =>
                                            Wizard.setOperatorNickname(
                                                operatorId,
                                                nickname.trim(),
                                            ),
                                        );
                                    }
                                    rememberExtraFamilies(
                                        operatorId,
                                        toolboxProfile,
                                        extraFamilies,
                                    );
                                    mark('plan');
                                    setStepIdx(EXTRAS_IDX);
                                }}
                            />
                        </div>
                    )}

                    {/* ===== SCREEN 3: MORE PROTECTION (OPTIONAL) =====
                        Only the choice: nothing is rented or set up until
                        the relay is built and works. */}
                    {step.id === 'extras' && (
                        <div>
                            <WizardAddonsStep
                                t={t}
                                chosen={addonChoices}
                                onChange={(next) => {
                                    setAddonChoices(next);
                                    if (operatorId) rememberAddonChoices(operatorId, next);
                                }}
                            />
                            <NavRow
                                t={t}
                                backLabel={t('wiz.nav.back')}
                                onBack={() => setStepIdx(EXTRAS_IDX - 1)}
                                nextDisabled={busy || !operatorId}
                                nextLabel={t('wiz.plan.next')}
                                onNext={() => {
                                    if (!operatorId) return;
                                    rememberAddonChoices(operatorId, addonChoices);
                                    mark('extras');
                                    setStepIdx(BUILD_IDX);
                                }}
                            />
                        </div>
                    )}

                    {/* ===== SCREEN 4: BUILD ===== */}
                    {step.id === 'build' && (
                        <div>
                            {/* Resumed straight into a build that would
                                rent a server. The consent tap on screen 2
                                belongs to a session that is gone, and so
                                does the "use a server I already own"
                                choice — auto-starting here would silently
                                create a SECOND billable box. */}
                            {awaitingBuildConsent && stage === 'idle' && !recoveryUnavailable && (
                                <SetupRecoveryCard
                                    t={t}
                                    rec={recovery}
                                    busy={recoveryBusy}
                                    error={recoveryError}
                                    outcome={recoveryOutcome}
                                    onButton={(b) => void onRecoveryButton(b)}
                                    onRetry={
                                        recoveryRetryButton
                                            ? () => void onRecoveryButton(recoveryRetryButton)
                                            : undefined
                                    }
                                    onDone={recoveryLeaving ? () => resetAfterCancel() : undefined}
                                    onReview={() => {
                                        setAwaitingBuildConsent(false);
                                        setStepIdx(1);
                                    }}
                                />
                            )}
                            {awaitingBuildConsent && stage === 'idle' && recoveryUnavailable && (
                                <Card
                                    style={{
                                        marginBottom: 14,
                                        background: 'var(--surface-2)',
                                    }}
                                >
                                    <div
                                        style={{
                                            fontSize: 13,
                                            fontWeight: 600,
                                            marginBottom: 4,
                                        }}
                                    >
                                        {t('wiz.build.resume.title')}
                                    </div>
                                    <p
                                        style={{
                                            fontSize: 12,
                                            color: 'var(--muted)',
                                            margin: '0 0 10px',
                                            lineHeight: 1.55,
                                        }}
                                    >
                                        {t('wiz.build.resume.body')}
                                    </p>
                                    <div
                                        style={{
                                            display: 'flex',
                                            gap: 8,
                                            flexWrap: 'wrap',
                                        }}
                                    >
                                        <Button
                                            onClick={() => {
                                                setAwaitingBuildConsent(false);
                                            }}
                                        >
                                            {t('wiz.build.resume.start')}
                                        </Button>
                                        <Button
                                            variant="ghost"
                                            onClick={() => {
                                                setAwaitingBuildConsent(false);
                                                setStepIdx(1);
                                            }}
                                        >
                                            {t('wiz.build.resume.review')}
                                        </Button>
                                    </div>
                                </Card>
                            )}

                            {/* How far the build is, as a number (CALM-TEXT):
                                no stage names; the build log has every stage.
                                Drawn only while building: the fail line and
                                the stopped card say where it ended. */}
                            {building && (
                                <div
                                    role="status"
                                    data-testid="build-progress"
                                    style={{
                                        display: 'flex',
                                        alignItems: 'center',
                                        gap: 10,
                                        fontSize: 14,
                                        color: 'var(--fg)',
                                        margin: '0 0 14px',
                                    }}
                                >
                                    <StateIcon state="busy" size={20} />
                                    <span>
                                        {fmt(t('wiz.step.label'), {
                                            n: readerNum(Math.max(stageIdx, 0) + 1),
                                            total: readerNum(BUILD_STAGES.length),
                                        })}
                                    </span>
                                </div>
                            )}

                            {building && (
                                <div
                                    style={{
                                        fontSize: 13,
                                        color: 'var(--muted)',
                                        marginBottom: 10,
                                        lineHeight: 1.5,
                                    }}
                                >
                                    {t('wiz.build.hint')}
                                </div>
                            )}

                            {/* The health wait, live: which try, how long.
                                It used to run 10-20 minutes with nothing
                                on screen but a spinner. */}
                            {stage === 'provision' && wait && !buildCancelling && (
                                <div
                                    role="status"
                                    data-testid="build-wait"
                                    style={{ fontSize: 13, color: 'var(--fg)', marginBottom: 8, lineHeight: 1.5 }}
                                >
                                    {fmt(t('wiz.build.wait.line'), {
                                        n: readerNum(wait.attempt),
                                        max: readerNum(wait.max),
                                        // Isolated: in Persian the m:ss
                                        // keeps its own order beside the
                                        // words (FT walk, finding h).
                                        time: isolate(readerNum(clock(wait.elapsedS))),
                                    })}
                                </div>
                            )}
                            {stage === 'provision' && notAnswering && !buildCancelling && (
                                <div
                                    role="status"
                                    data-testid="build-not-answering"
                                    style={{
                                        fontSize: 13,
                                        color: 'var(--fg)',
                                        background: 'var(--surface-2)',
                                        borderInlineStart: '3px solid var(--gold)',
                                        borderRadius: 'var(--radius-md)',
                                        padding: '8px 10px',
                                        marginBottom: 10,
                                        lineHeight: 1.5,
                                    }}
                                >
                                    {dt('wiz.build.wait.not_answering')}
                                </div>
                            )}
                            {stage === 'provision' && buildCancelling && (
                                <div role="status" data-testid="build-cancelling" style={{ fontSize: 13, color: 'var(--fg)', marginBottom: 10, lineHeight: 1.5 }}>
                                    {t('wiz.build.cancelling')}
                                </div>
                            )}
                            {stage === 'provision' && !buildCancelling && (live || harnessBuildPreview()) && (
                                <div style={{ marginBottom: 10 }}>
                                    <Button variant="secondary" size="sm" onClick={() => void onBuildCancel()} dataButton="build-cancel">
                                        {t('wiz.build.cancel')}
                                    </Button>
                                </div>
                            )}

                            {stage === 'cancelled' && (
                                <CancelledCard
                                    t={t}
                                    outcome={readCancelOutcome(buildLog)}
                                    provisioned={alreadyProvisioned}
                                    busy={busy || cancelBusy}
                                    onRemove={(confirmed) => void onCancelledRemove(confirmed)}
                                    onAgain={() => { void runBuild(); }}
                                />
                            )}

                            {/* The raw log is for someone helping (H-52). */}
                            {buildLog.length > 0 && stage !== 'done' && (
                                <Disclosure summary={t('ui.details')} dataButton="build-log">
                                    {error && !errorPlain && <RawText text={error} />}
                                    <EventList events={buildLog} />
                                </Disclosure>
                            )}

                            {/* Helper-IP repair. Reached only when the
                                automatic detect + one retry both failed;
                                the alternative (what this replaces) was a
                                permanently disabled button with no visible
                                cause. */}
                            {helperIpRepair !== null && (
                                <Card
                                    style={{
                                        marginTop: 12,
                                        background: 'var(--surface-2)',
                                    }}
                                >
                                    <div
                                        style={{
                                            fontSize: 13,
                                            fontWeight: 600,
                                            marginBottom: 8,
                                        }}
                                    >
                                        {t('wiz.helperip.title')}
                                    </div>
                                    <Input
                                        aria-label={t('wiz.helperip.label')}
                                        value={helperIpRepair}
                                        placeholder={t('wiz.helperip.placeholder')}
                                        invalid={
                                            helperIpRepair !== '' &&
                                            !isValidIp(helperIpRepair)
                                        }
                                        onChange={(e) =>
                                            setHelperIpRepair(e.target.value)
                                        }
                                        style={{ marginBottom: 8 }}
                                    />
                                    {helperIpRepair !== '' &&
                                        !isValidIp(helperIpRepair) && (
                                            <div
                                                style={{
                                                    fontSize: 11,
                                                    color: 'var(--red)',
                                                    marginBottom: 8,
                                                }}
                                            >
                                                {t('wiz.helperip.invalid')}
                                            </div>
                                        )}
                                    <Button
                                        disabled={
                                            busy || !isValidIp(helperIpRepair)
                                        }
                                        onClick={async () => {
                                            if (!operatorId) return;
                                            const ok = await run(() =>
                                                // Returns nothing (null): see onCancelPress.
                                                Wizard.setHelperIp(
                                                    operatorId,
                                                    helperIpRepair.trim(),
                                                    'manual',
                                                ).then(() => true),
                                            );
                                            if (ok === null) return;
                                            setHelperIpRepair(null);
                                            setStage('idle'); // re-arms auto-start
                                        }}
                                    >
                                        {t('wiz.helperip.retry')}
                                    </Button>
                                </Card>
                            )}

                            {/* Failure. Every sub-stage is idempotent or
                                skipped when already done, so "Try again"
                                can safely re-enter the chain from the
                                top. */}
                            {stage === 'failed' && helperIpRepair === null && (
                                <div style={{ marginTop: 12 }}>
                                    <p
                                        style={{
                                            fontSize: 13,
                                            color: 'var(--fg)',
                                            margin: '0 0 10px',
                                            lineHeight: 1.5,
                                        }}
                                    >
                                        {/* TW-15d: a relay whose key changed under the
                                            Sign step is said in plain words, naming
                                            no step this screen does not offer. */}
                                        {failedAt === 'sign' && !!error && classifyPublisherError(error) === 'E_RELAY_KEYS_CHANGED'
                                            ? <span data-testid="wizard-keys-changed">{t('wiz.build.fail.keys_changed')}</span>
                                            : t(
                                                  (failedAt && FAIL_KEY[failedAt]) ||
                                                      'wiz.build.fail.provision',
                                              )}
                                    </p>
                                    {error && !errorPlain && buildLog.length === 0 && (
                                        <Disclosure summary={t('ui.details')} dataButton="wizard-error-details">
                                            <RawText text={error} />
                                        </Disclosure>
                                    )}
                                    <div
                                        style={{
                                            display: 'flex',
                                            gap: 8,
                                            flexWrap: 'wrap',
                                        }}
                                    >
                                        {failedAt === 'profile' ? (
                                            <Button
                                                variant="secondary"
                                                leading="back"
                                                onClick={() => {
                                                    setStage('idle');
                                                    setFailedAt(null);
                                                    setStepIdx(1);
                                                }}
                                            >
                                                {t('wiz.build.back_to_plan')}
                                            </Button>
                                        ) : null}
                                        <Button
                                            disabled={busy}
                                            onClick={() => { void runBuild(); }}
                                        >
                                            {t('wiz.build.retry')}
                                        </Button>
                                        {/* The relay itself exists and is
                                            provisioned by this point — only
                                            the shareable pack is missing,
                                            and the relay home can rebuild
                                            it. Don't strand the user here. */}
                                        {failedAt === 'share' && operatorId && (
                                            <Button
                                                variant="ghost"
                                                onClick={() => onDone(operatorId)}
                                            >
                                                {t('wiz.build.finish_anyway')}
                                            </Button>
                                        )}
                                    </div>
                                </div>
                            )}

                            {stage === 'done' && (
                                <div data-testid="wizard-done" style={{ display: 'grid', gap: 16, justifyItems: 'center', textAlign: 'center' }}>
                                    <StateIcon state="ok" size={56} />
                                    <h2
                                        style={{
                                            fontFamily: 'var(--font-display)',
                                            fontSize: 24,
                                            fontWeight: 500,
                                            margin: 0,
                                            color: 'var(--fg)',
                                        }}
                                    >
                                        {t('wiz.build.done.eyebrow')}
                                    </h2>
                                    {/* The words the family may be asked to
                                        check when they add the file (C-09,
                                        H-53). Both sets name the same key.
                                        Shown only when both are whole. */}
                                    {fp && checkWordsComplete(fp.en_words, fp.fa_words) && (
                                        <div
                                            data-testid="wizard-keys"
                                            style={{
                                                width: '100%',
                                                textAlign: 'start',
                                                background: 'var(--surface-2)',
                                                borderRadius: 'var(--r-card)',
                                                padding: '14px 16px',
                                                display: 'grid',
                                                gap: 10,
                                            }}
                                        >
                                            <div style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)' }}>{t('wiz.keys.title')}</div>
                                            <div style={{ fontSize: 13, color: 'var(--muted)', lineHeight: 1.5 }}>{t('wiz.keys.line')}</div>
                                            <WordsShown operatorId={operatorId} />
                                            <CheckWords
                                                en={fp.en_words}
                                                fa={fp.fa_words}
                                                locale={locale}
                                                labelEn={t('wiz.keys.en_label')}
                                                labelFa={t('wiz.keys.fa_label')}
                                            />
                                        </div>
                                    )}
                                    {/* SD-3: a new relay is in no backup yet.
                                        Only this phone can manage it. */}
                                    {operatorId && onBackup && (
                                        <div
                                            data-testid="wizard-backup"
                                            style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', justifyContent: 'center' }}
                                        >
                                            <span style={{ fontSize: 13, color: 'var(--muted)' }}>{t('wiz.build.done.backup')}</span>
                                            <Button size="compact" variant="secondary" onClick={onBackup} dataButton="wizard-backup">
                                                {t('pub.backup.card.make')}
                                            </Button>
                                        </div>
                                    )}
                                    {operatorId && (
                                        <div style={{ display: 'grid', gap: 4, justifyItems: 'center' }}>
                                            <Button leading="plus" onClick={() => onDone(operatorId, true)} dataButton="add-first-person">
                                                {t('wiz.build.done.add')}
                                            </Button>
                                            <Button variant="link" onClick={() => onDone(operatorId)} dataButton="open-relay">
                                                {t('wiz.build.done.open')}
                                            </Button>
                                        </div>
                                    )}
                                    {/* The extras chosen before the build, turned
                                        on now that the relay works. A failure
                                        here never fails the relay. */}
                                    {operatorId && (
                                        <WizardAddonsProgress
                                            t={t}
                                            progress={addonProgress}
                                            onRetry={(kind) =>
                                                void retryAddon(operatorId, kind, {
                                                    accounts: readAccounts,
                                                    onState: (k, st) => setAddonProgress((p) => ({ ...p, [k]: st })),
                                                    run: live ? undefined : () => new Promise<void>((r) => setTimeout(r, 220)),
                                                })
                                            }
                                        />
                                    )}
                                </div>
                            )}
                        </div>
                    )}
                </Card>

                {/* Cancel & clean up. Deliberately kept: wizard state is
                    persisted in the DB and survives relaunch, so this is
                    the only way to abandon a half-built relay and stop it
                    being resumed forever. */}
                {operatorId != null && !building && stepIdx > 0 && stage !== 'done' && stage !== 'cancelled' && (
                    <div>
                        <Button variant="link" onClick={() => void onCancelPress()} dataButton="wizard-cancel" style={{ color: 'var(--red)' }}>
                            {t('wiz.cancel')}
                        </Button>
                    </div>
                )}
                {onRestore && stepIdx === 0 && !resumeOperatorId && (
                    <div>
                        <Button variant="link" onClick={onRestore} dataButton="restore-link">
                            {dt('pub.restore.link.wizard')}
                        </Button>
                    </div>
                )}
                {confirm.node}
                {pickRow && (
                    <ServerPickSheet
                        t={t}
                        row={pickRow}
                        onCancel={() => setPickRow(null)}
                        onChoose={(c) => void onPickChoice(pickRow, c)}
                    />
                )}
                {cancelRec && (
                    <CancelSetupSheet
                        t={t}
                        rec={cancelRec}
                        busy={cancelBusy}
                        outcome={cancelOutcome}
                        error={cancelError}
                        onDelete={() => void onCancelDelete()}
                        onKeep={() => void onCancelKeep()}
                        onCheckAgain={async () => {
                            if (operatorId == null || !live) return;
                            try {
                                setCancelRec(await Wizard.setupRecovery(operatorId));
                            } catch (e) {
                                setCancelError(explainFailure(t, e));
                            }
                        }}
                        onClose={() => setCancelRec(null)}
                        onDone={() => resetAfterCancel()}
                    />
                )}
                {cancelDestroyOpen && operatorId != null && (
                    <RelayDestroySheet
                        t={t}
                        target={{ operatorId, name: nickname.trim() || `#${operatorId}`, where: '' }}
                        onClose={(removed) => {
                            setCancelDestroyOpen(false);
                            if (removed) resetAfterCancel();
                        }}
                    />
                )}
            </div>
        </div>
    );
}

// ---- Helpers ----

/** Shared style for the "pick one" option rows on screen 2. Existing
 *  servers get the green accent (reusing something you already pay for),
 *  new sizes get the gold one. */
function optionStyle(selected: boolean, accent: string, tint: string) {
    return {
        width: '100%',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        gap: 10,
        padding: '12px 14px',
        background: selected ? tint : 'var(--surface-2)',
        border: `1.5px solid ${selected ? accent : 'var(--line-soft)'}`,
        borderRadius: 'var(--r-tile)',
        cursor: 'pointer',
        color: 'var(--fg)',
        fontFamily: 'var(--font-body)',
        textAlign: 'start' as const,
    };
}

// StepStrip — three equal segments with the current step's title. It
// replaces both the desktop side rail and the phone-only step pager:
// at seven steps those were worth 220px and a whole component, at three
// they are not.
function StepStrip({
    stepIdx,
    completed,
    locked,
    onJump,
    t,
    ready,
    titleKey,
    digits = String,
}: {
    stepIdx: number;
    completed: Record<StepId, boolean>;
    /** True while the build chain is running — jumping mid-provision
     *  would leave the chain writing into a screen the user left. */
    locked: boolean;
    onJump: (i: number) => void;
    t: (k: string) => string;
    /** The relay is built: the step name says "Ready", not "Building". */
    ready?: boolean;
    /** The current screen's own title, when a step has two screens
     *  (step 1: the hosting company, then its key). */
    titleKey?: string;
    /** Numbers in the reader's digits (Persian digits in Persian). */
    digits?: (v: number) => string;
}) {
    // A compact stepper: three dots, then the current step's name. The
    // dots are buttons (a done step can be revisited); each has a 44 px
    // hit area around a small dot.
    return (
        <div style={{ display: 'flex', alignItems: 'center', gap: 4, marginBottom: 8, minWidth: 0 }}>
            <div style={{ display: 'flex', alignItems: 'center', flexShrink: 0, marginInlineStart: -16 }}>
                {STEPS.map((s, i) => {
                    const active = i === stepIdx;
                    const done = completed[s.id];
                    const reachable = !locked && (i < stepIdx || done);
                    return (
                        <button
                            key={s.id}
                            type="button"
                            disabled={!reachable || active}
                            onClick={() => onJump(i)}
                            title={t(s.titleKey)}
                            aria-label={`${fmt(t('wiz.step.label'), {
                                n: digits(i + 1),
                                total: digits(STEPS.length),
                            })} — ${t(s.titleKey)}`}
                            aria-current={active ? 'step' : undefined}
                            data-button={`wizard-step-${i + 1}`}
                            style={{
                                appearance: 'none',
                                background: 'transparent',
                                border: 0,
                                padding: 0,
                                // 44 px, the smallest comfortable tap (E.1.5).
                                inlineSize: 44,
                                blockSize: 44,
                                display: 'grid',
                                placeItems: 'center',
                                cursor: reachable && !active ? 'pointer' : 'default',
                            }}
                        >
                            <span
                                aria-hidden
                                style={{
                                    inlineSize: active ? 12 : 10,
                                    blockSize: active ? 12 : 10,
                                    borderRadius: '50%',
                                    background: active ? 'var(--gold)' : done ? 'var(--green)' : 'transparent',
                                    border: `2px solid ${active ? 'var(--gold)' : done ? 'var(--green)' : 'var(--line)'}`,
                                }}
                            />
                        </button>
                    );
                })}
            </div>
            {/* One small label, not a second heading: the page title
                above is the only heading (the owner counted three
                layers of title on the phone, 2026-11-22). */}
            <span
                data-testid="wizard-step-label"
                aria-current="step"
                style={{
                    fontSize: 13,
                    fontWeight: 600,
                    margin: 0,
                    minWidth: 0,
                    color: 'var(--muted)',
                    lineHeight: 1.3,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                }}
            >
                {ready ? null : t(titleKey ?? STEPS[stepIdx]?.titleKey ?? 'wiz.step.cloud.title')}
            </span>
        </div>
    );
}

/** The done screen showed this relay's words: the relay page then never
 *  says they changed (lib/checkWordsSeen.ts). Renders nothing. */
function WordsShown({ operatorId }: { operatorId: number | null }) {
    useEffect(() => {
        if (operatorId) markCheckWordsSeen(operatorId);
    }, [operatorId]);
    return null;
}

function Label({ children }: { children: React.ReactNode }) {
    return (
        <div
            style={{
                fontSize: 13,
                fontWeight: 600,
                color: 'var(--muted)',
                margin: '4px 0 6px',
            }}
        >
            {children}
        </div>
    );
}

function SubHead({ children }: { children: React.ReactNode }) {
    return (
        <div
            style={{
                fontSize: 14,
                fontWeight: 600,
                color: 'var(--fg)',
                marginBottom: 6,
            }}
        >
            {children}
        </div>
    );
}

function EmptyHint({ children }: { children: React.ReactNode }) {
    return (
        <div
            style={{
                background: 'var(--surface-2)',
                border: '1px dashed var(--line)',
                borderRadius: 'var(--r-tile)',
                padding: 14,
                color: 'var(--muted)',
                fontSize: 13,
                marginBottom: 14,
            }}
        >
            {children}
        </div>
    );
}

/**
 * Screen 1a — "Where should your relay live?": the hosting companies.
 *
 * Only the ones Daal can rent from today are choosable. The rest are
 * dimmed, carry "In development" and do nothing when pressed: they are
 * there so a publisher sees what is coming (the owner's call of
 * 2026-11-20; lead ruling C keeps them, name and tag only). With one
 * company available it is already chosen, so the screen is one tap
 * ("Continue").
 */
export function HostList({
    t,
    provider,
    onPick,
    onCancel,
    onContinue,
}: {
    t: (k: string) => string;
    provider: ProviderId;
    onPick?: (id: ProviderId) => void;
    onCancel: () => void;
    onContinue: () => void;
}) {
    const chosenOk = AVAILABLE_PROVIDERS.some((p) => p.id === provider);
    return (
        <div>
            <div
                role="radiogroup"
                aria-label={t('wiz.host.title')}
                data-testid="wizard-hosts"
                style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 14 }}
            >
                {AVAILABLE_PROVIDERS.map((p) => {
                    const sel = provider === p.id;
                    const lineKey = HOST_LINE[p.id];
                    return (
                        <button
                            key={p.id}
                            type="button"
                            role="radio"
                            aria-checked={sel}
                            data-button={`host-${p.id}`}
                            data-host="available"
                            onClick={() => onPick?.(p.id)}
                            style={{
                                inlineSize: '100%',
                                minBlockSize: 64,
                                display: 'flex',
                                alignItems: 'center',
                                gap: 12,
                                padding: '10px 14px',
                                background: 'var(--surface-2)',
                                border: `1.5px solid ${sel ? 'var(--gold)' : 'var(--line-soft)'}`,
                                borderRadius: 'var(--r-tile)',
                                cursor: 'pointer',
                                color: 'var(--fg)',
                                fontFamily: 'var(--font-body)',
                                textAlign: 'start',
                            }}
                        >
                            <span
                                aria-hidden
                                style={{
                                    inlineSize: 36,
                                    blockSize: 36,
                                    flexShrink: 0,
                                    borderRadius: '50%',
                                    display: 'grid',
                                    placeItems: 'center',
                                    background: 'var(--surface-3)',
                                    color: sel ? 'var(--gold)' : 'var(--muted)',
                                }}
                            >
                                <Icon name="server" size={18} />
                            </span>
                            <span style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 2 }}>
                                <span dir="auto" style={{ fontSize: 15, fontWeight: 600, unicodeBidi: 'isolate' }}>
                                    {t(p.labelKey)}
                                </span>
                                {lineKey && (
                                    <span style={{ fontSize: 13, color: 'var(--muted)', lineHeight: 1.4 }}>
                                        {t(lineKey)}
                                    </span>
                                )}
                            </span>
                            <span
                                aria-hidden
                                style={{
                                    inlineSize: 22,
                                    blockSize: 22,
                                    flexShrink: 0,
                                    borderRadius: '50%',
                                    boxSizing: 'border-box',
                                    border: `2px solid ${sel ? 'var(--gold)' : 'var(--line)'}`,
                                    display: 'grid',
                                    placeItems: 'center',
                                }}
                            >
                                {sel && (
                                    <span
                                        style={{
                                            inlineSize: 10,
                                            blockSize: 10,
                                            borderRadius: '50%',
                                            background: 'var(--gold)',
                                        }}
                                    />
                                )}
                            </span>
                        </button>
                    );
                })}
                {/* The ones still being built: smaller, dimmed, inert. */}
                <div
                    style={{
                        display: 'grid',
                        gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                        gap: 8,
                    }}
                >
                    {CLOUD_PROVIDERS.filter((p) => !p.available).map((p) => (
                        <button
                            key={p.id}
                            type="button"
                            role="radio"
                            aria-checked={false}
                            aria-disabled
                            disabled
                            data-button={`host-${p.id}`}
                            data-host="in-development"
                            style={{
                                minBlockSize: 64,
                                display: 'flex',
                                flexDirection: 'column',
                                alignItems: 'flex-start',
                                justifyContent: 'center',
                                gap: 4,
                                padding: '8px 12px',
                                background: 'transparent',
                                border: '1px dashed var(--line)',
                                borderRadius: 'var(--r-tile)',
                                cursor: 'default',
                                color: 'var(--muted)',
                                fontFamily: 'var(--font-body)',
                                textAlign: 'start',
                                minWidth: 0,
                            }}
                        >
                            <span
                                dir="auto"
                                style={{
                                    fontSize: 14,
                                    fontWeight: 600,
                                    unicodeBidi: 'isolate',
                                    maxInlineSize: '100%',
                                }}
                            >
                                {t(p.labelKey)}
                            </span>
                            <Badge tone="neutral" size="sm" icon="clock">
                                {t('wiz.host.soon')}
                            </Badge>
                        </button>
                    ))}
                </div>
            </div>
            <NavRow
                t={t}
                backLabel={t('wiz.nav.cancel')}
                onBack={onCancel}
                nextDisabled={!chosenOk}
                nextLabel={t('common.continue')}
                onNext={onContinue}
            />
        </div>
    );
}

function NavRow({
    t,
    backLabel,
    onBack,
    nextDisabled,
    nextLabel,
    onNext,
}: {
    t: (k: string) => string;
    backLabel: string;
    onBack: () => void;
    nextDisabled: boolean;
    nextLabel?: string;
    onNext: () => void;
}) {
    return (
        <div
            style={{
                display: 'flex',
                gap: 8,
                justifyContent: 'space-between',
                marginTop: 8,
            }}
        >
            <Button variant="ghost" leading="back" onClick={onBack} dataButton="wiz-back">
                {backLabel}
            </Button>
            <Button
                disabled={nextDisabled}
                onClick={onNext}
                dataButton="wiz-next"
                trailing={<Icon name="chevron" size={16} />}
            >
                {nextLabel ?? t('wiz.nav.next')}
            </Button>
        </div>
    );
}

/** Raw text from a command, under "Details": left to right, as it came. */
function RawText({ text }: { text: string }) {
    return (
        <div
            dir="ltr"
            data-raw="true"
            style={{ fontSize: 12, color: 'var(--muted)', lineHeight: 1.5, whiteSpace: 'pre-line', textAlign: 'start', overflowWrap: 'anywhere' }}
        >
            {text}
        </div>
    );
}

function EventList({ events: all }: { events: ProgressEvent[] }) {
    const listRef = useRef<HTMLUListElement | null>(null);
    // The health wait is one live line (its latest try), not sixty.
    const events = visibleLines(all);
    useEffect(() => {
        const el = listRef.current;
        if (el) el.scrollTop = el.scrollHeight;
    }, [all.length]);
    if (events.length === 0) return null;
    return (
        <ul
            ref={listRef}
            dir="ltr"
            data-testid="build-log-lines"
            style={{
                listStyle: 'none',
                margin: '10px 0 0',
                maxHeight: 200,
                overflow: 'auto',
                background: 'var(--bg)',
                borderRadius: 'var(--radius-md)',
                padding: 10,
                fontFamily: 'var(--font-mono)',
                fontSize: 11,
                color: 'var(--muted)',
                border: '1px solid var(--line-soft)',
            }}
        >
            {events.map((ev, i) => (
                <li
                    key={i}
                    data-step={ev.step || ev.phase}
                    style={{
                        whiteSpace: 'pre-wrap',
                        marginBottom: 4,
                        // The live line stands out; the optional log
                        // viewer's lines step back.
                        color: ev.step === 'provision_health_wait' || ev.step === 'provision_health_unreachable'
                            ? 'var(--fg)'
                            : undefined,
                        opacity: ev.step === 'provision_ssh_debug' ? 0.7 : undefined,
                    }}
                >
                    <span style={{ opacity: 0.65 }}>{lineTime(ev)}</span> [{ev.step || ev.phase}] {ev.message || ev.detail}
                    {ev.pct !== undefined && ` · ${ev.pct}%`}
                </li>
            ))}
        </ul>
    );
}

/** Harness only: `?build=wait|unreachable` makes the fake provision
 *  wait for the relay like a slow real one. */
function harnessBuildPreview(): 'wait' | 'unreachable' | null {
    if (typeof window === 'undefined') return null;
    const q = new URLSearchParams(window.location.search || window.location.hash.split('?')[1] || '');
    const v = q.get('build');
    return v === 'wait' || v === 'unreachable' ? v : null;
}

/** After Cancel: what was removed, and the two ways on. */
function CancelledCard({
    t,
    outcome,
    provisioned,
    busy,
    onRemove,
    onAgain,
}: {
    t: (k: string) => string;
    outcome: CancelOutcome;
    /** The relay finished before the stop arrived: the destroy sheet
     *  is open, and this card only says so. */
    provisioned: boolean;
    busy: boolean;
    /** `confirmed`: the rollback said the server is deleted. */
    onRemove: (confirmed: boolean) => void;
    onAgain: () => void;
}) {
    const gone = outcome.serverDeleted && outcome.warnings === 0;
    const nothingRented = !outcome.rented && !provisioned;
    const removed: string[] = [];
    if (outcome.serverDeleted) {
        removed.push(outcome.ip ? fmt(t('wiz.build.cancelled.server'), { ip: outcome.ip }) : t('wiz.build.cancelled.server_noip'));
    }
    const status = provisioned
        ? t('wiz.build.cancelled.finished_first')
        : nothingRented
          ? t('wiz.build.cancelled.nothing')
          : gone
            ? t('wiz.build.cancelled.not_billing')
            : t('wiz.build.cancelled.unsure');
    return (
        <div data-testid="build-cancelled" data-outcome={provisioned ? 'provisioned' : nothingRented ? 'nothing' : gone ? 'removed' : 'unsure'} style={{ display: 'grid', gap: 10, margin: '4px 0 12px' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                <StateIcon state={gone || nothingRented ? 'ok' : 'warn'} size={20} />
                <span style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)' }}>{t(provisioned ? 'wiz.build.cancelled.title.finished' : 'wiz.build.cancelled.title')}</span>
            </div>
            {removed.length > 0 && (
                <ul style={{ margin: 0, paddingInlineStart: 18, fontSize: 13, color: 'var(--fg)', lineHeight: 1.6 }}>
                    {removed.map((r) => (
                        <li key={r}>
                            <bdi>{r}</bdi>
                        </li>
                    ))}
                </ul>
            )}
            <p style={{ margin: 0, fontSize: 13, color: gone || nothingRented ? 'var(--muted)' : 'var(--gold)', lineHeight: 1.5 }}>
                {status}
            </p>
            {!provisioned && (
                <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                    <Button variant={gone || nothingRented ? 'secondary' : 'primary'} disabled={busy} onClick={() => onRemove(gone)} dataButton="build-cancelled-remove">
                        {gone || nothingRented ? t('wiz.build.cancelled.remove') : t('wiz.build.cancelled.check')}
                    </Button>
                    <Button variant="ghost" disabled={busy} onClick={onAgain} dataButton="build-cancelled-again">
                        {t('wiz.build.cancelled.again')}
                    </Button>
                </div>
            )}
        </div>
    );
}

/** Harness only: `?recover=<state>` previews the recovery card. */
function harnessRecoverState(): SetupRecovery['state'] | null {
    if (typeof window === 'undefined') return null;
    const q = new URLSearchParams(window.location.search || window.location.hash.split('?')[1] || '');
    const v = q.get('recover');
    const states: SetupRecovery['state'][] = [
        'none',
        'running',
        'finished_unsaved',
        'server_running',
        'nothing_billing',
        'unknown',
    ];
    return v && (states as string[]).includes(v) ? (v as SetupRecovery['state']) : null;
}

function mockDestroyReport(): DestroyReport {
    return {
        server_deleted: true,
        ssh_key_deleted: true,
        firewall_deleted: true,
        local_removed: false,
        warnings: [],
        addresses: [],
        retry_needed: false,
    };
}

/**
 * A new relay may start with the hosting key another relay saved when
 * the person typed no key of their own and this relay has none yet.
 */
export function canReuseSaved(
    saved: { operator_id: number; nickname: string } | null,
    typed: string,
    hasOwn: boolean,
): boolean {
    return saved != null && !typed.trim() && !hasOwn;
}

/** The line under the key box when a saved key will be used. */
export function savedKeyLine(t: (k: string) => string, nickname: string): string {
    return nickname.trim()
        ? fmt(t('wiz.provider.token.saved_other.named'), { relay: nickname.trim() })
        : t('wiz.provider.token.saved_other');
}

/**
 * The question asked before an unfinished relay is only forgotten.
 * When the setup never made anything, say so; the warning about a
 * server that may still be charged is for when Daal could not look.
 */
export function localCancelKey(rec: SetupRecovery | null): string {
    return rec && rec.state === 'none' && !rec.check_error
        ? 'wiz.cancel.confirm.nothing'
        : 'wiz.cancel.confirm';
}

/** A delete press that failed with no code (L2): the line says what may
 *  be left, not the general sentence; the raw text stays under Details.
 *  When the card has just said the server is gone, "the server may
 *  still cost money" would be false: say that deleting did not finish.
 *  A coded failure keeps its own sentence. */
export function deleteFailure(
    t: (k: string) => string,
    e: unknown,
    rec: SetupRecovery | null,
): { message: string; detail: string } {
    const f = explainFailure(t, e);
    if (classifyPublisherError(e) !== null) return { message: f.message, detail: f.detail };
    return {
        message: t(rec?.state === 'nothing_billing' ? 'pub.account.cleanup_failed' : 'wiz.build.cancelled.unsure'),
        detail: f.detail,
    };
}
