// publisherFake.ts — a pretend Tauri shell for the browser harness.
//
// The publisher screens (relay list, relay page, people, health,
// sharing, backup) and the recipient's QR / address screens call Tauri
// commands through `invoke` from @tauri-apps/api/core. That resolves to
// `window.__TAURI_INTERNALS__.invoke`, which a plain browser does not
// have, so those screens could only be seen with a real relay.
//
// `installPublisherFake()` gives the page a `__TAURI_INTERNALS__` that
// answers those commands from canned fixtures (via the official
// `mockIPC` helper, which also delivers events such as QR frames) — and
// does it ONLY when all of these hold:
//
//   * the URL carries `?harness=<id>` naming a known scenario, AND
//   * that scenario declares a `fake` block (scenarios.ts), AND
//   * there is no real `__TAURI_INTERNALS__` already (the real app is
//     never touched, whatever its URL says).
//
// Otherwise it returns false and changes nothing. The engine contract
// is NOT affected: backends/index.ts checks `isHarnessActive()` before
// `isTauriRuntime()`, so a harness page keeps the HarnessContract even
// though `isTauriRuntime()` now reads true. Every other
// `isTauriRuntime()` caller in the app is likewise paired with
// `!isHarnessActive()` (App.tsx, backupHarness.ts, RestorePage.tsx,
// PublisherWizard.tsx), except the wizard's "open in browser", which
// falls back to window.open when the fake refuses `open_external_url`.
//
// Commands the fake does not know are refused, exactly as they fail
// in a plain browser today. Nothing here is real and nothing leaves
// the page: while the fake is installed, fetches to any other origin
// are refused too (the helper-IP lookup would otherwise ask the
// internet).

import { mockIPC, mockWindows } from '@tauri-apps/api/mocks';
import { emit } from '@tauri-apps/api/event';
import { scenarioFromUrl, type FakeShell, type Scenario } from './scenarios';
import { refileFake } from '../publisher/refile/refileHarness';
import { clearCheckWordsSeen, markCheckWordsSeen } from '../lib/checkWordsSeen';
import type {
    AccountCheck,
    ArtifactInfo,
    FreshnessStatus,
    OperatorSummary,
    PublisherCustodyStatus,
    RecipientSummary,
    RelayHealth,
    KeptAddressSummary,
    RestoreUnsettled,
} from '../publisher/wizardCommands';
import { runDrive } from './driver';
import { activeContract } from '../backends';
import { HarnessContract } from '../backends/harness';
import { netTestCommands } from './netTestFake';

// ---- fixtures ----------------------------------------------------------

const NOW = () => Math.floor(Date.now() / 1000);
const DAY = 86400;

export const LIVE_RELAY_ID = 1;
export const UNFINISHED_RELAY_ID = 2;

function operators(f: FakeShell): OperatorSummary[] {
    if (f.relays === 'none') return [];
    const both = twoRelays(f);
    return f.relays === 'one' ? [both[0]] : both;
}

function twoRelays(f: FakeShell): OperatorSummary[] {
    const now = NOW();
    const live: OperatorSummary = {
        id: LIVE_RELAY_ID,
        // ?gone=1: a rebuild deleted the server and could not build a new one.
        status: f.params?.gone === '1' ? 'rebuild_failed' : 'provisioned',
        provider: 'hetzner',
        region: 'fsn1',
        server_type: 'cax11',
        publisher_pub_hex: 'c0ffee'.repeat(10) + 'beef',
        created_at_unix: now - 41 * DAY,
        nickname: 'Family relay',
        public_ip: '203.0.113.24',
        public_ipv6: '2001:db8::24',
        server_id: '51234567',
        helper_ip: '198.51.100.7',
        last_provisioned_at_unix: now - 41 * DAY,
        decommissioned_at_unix: 0,
        has_signed_sbp: true,
        signed_sbp_at_unix: now - 12 * DAY,
        live_recipient_count: 2,
        total_recipient_count: 3,
        // ?fip=<id>: the relay is already on a reserved address (a later
        // move); ?reserve=0: Daal cannot rent one at this company.
        floating_ip_id: f.params?.fip ?? '',
        can_reserve_address: f.params?.reserve !== '0',
        toolbox_profile: 'iran-default',
        served_families: ['vless-reality', 'websocket-tls', 'naive', 'hysteria2'],
        has_cloud_token: true,
        setup_interrupted: false,
        people_needing_renewal: 0,
        people_needing_answer: f.waiting ? 1 : 0,
        unreleased_addresses: [],
        has_site_name: !!f.siteName,
        hello_name_on: f.siteName !== 'off',
    };
    const unfinished: OperatorSummary = {
        ...live,
        id: UNFINISHED_RELAY_ID,
        status: 'pre-provision',
        nickname: 'Second relay',
        public_ip: '',
        public_ipv6: '',
        server_id: '',
        created_at_unix: now - 2 * DAY,
        last_provisioned_at_unix: 0,
        has_signed_sbp: false,
        signed_sbp_at_unix: 0,
        live_recipient_count: 0,
        total_recipient_count: 0,
        served_families: [],
        setup_interrupted: true,
        people_needing_answer: 0,
    };
    return [live, unfinished];
}

function people(): RecipientSummary[] {
    const now = NOW();
    const p = (id: number, name: string, days: number, revokedDays = 0): RecipientSummary => ({
        id,
        name: `r${id}`,
        display_name: name,
        address_str: `daal1q${'x7k2m9p4'.repeat(4)}${id}`,
        fingerprint_hex: `${id}`.repeat(64).slice(0, 64),
        provisioned_at_unix: now - days * DAY,
        revoked_at_unix: revokedDays ? now - revokedDays * DAY : 0,
        sbpx_path: `/data/daal/relay-1/r${id}.sbpx`,
    });
    return [p(1, 'Maman', 30), p(2, 'Baba', 29), p(3, 'Ali', 20, 6)];
}

function artifacts(): ArtifactInfo[] {
    const now = NOW();
    const file = (over: Partial<ArtifactInfo>): ArtifactInfo => ({
        kind: 'sbpx',
        path: '',
        exists: true,
        size_bytes: 6_412,
        modified_at_unix: now - 12 * DAY,
        recipient_id: null,
        recipient_label: '',
        ...over,
    });
    return [
        file({ kind: 'shared_sbp', path: '/data/daal/relay-1/1.shared.sbp', size_bytes: 5_980 }),
        file({ kind: 'raw_sbp', path: '/data/daal/relay-1/1.sbp', size_bytes: 5_120 }),
        ...people().map((r) =>
            file({
                path: r.sbpx_path,
                recipient_id: r.id,
                recipient_label: r.display_name,
                exists: r.revoked_at_unix === 0,
            }),
        ),
    ];
}

const ALL_WAYS = ['vless-reality', 'websocket-tls', 'naive', 'hysteria2'];

function health(f: FakeShell, op: number): RelayHealth {
    const base: RelayHealth = {
        operator_id: op,
        checked_at_unix: NOW() - 90,
        from_cache: false,
        overall: 'working',
        server: 'running',
        management: 'answers',
        management_reason: '',
        keys_match: true,
        people_missing: 0,
        everyone_missing: false,
        people_unknown: f.relayOnly ? 1 : 0,
        relay_only: f.relayOnly ? ['r7'] : [],
        people_needing_answer: f.waiting ? 1 : 0,
        ways: ALL_WAYS.map((family) => ({ family, state: 'answers' as const })),
        details: ['server 51234567 running (hetzner fsn1)', 'mgmt 203.0.113.24:8443 answered in 212 ms'],
    };
    // CERT-90D and M-NO-UPGRADE: what a relay-v1.7.0 check adds.
    if (f.cert === 'soon') Object.assign(base, { cert_not_after_unix: NOW() + 12 * DAY, cert_renews: false });
    if (f.cert === 'ended') Object.assign(base, { cert_not_after_unix: NOW() - 2 * DAY, cert_renews: false });
    if (f.cert === 'renews') Object.assign(base, { cert_not_after_unix: NOW() + 80 * DAY, cert_renews: true });
    if (f.olderRelay) base.relay_older = true;
    switch (f.health ?? 'good') {
        case 'way_failing':
            return {
                ...base,
                overall: 'partly',
                ways: ALL_WAYS.map((family) => ({
                    family,
                    state: family === 'hysteria2' ? ('no_answer' as const) : ('answers' as const),
                })),
                details: [...base.details, 'hysteria2 udp/443: no answer in 5 s'],
            };
        case 'unreachable':
            return {
                ...base,
                overall: 'not_working',
                server: 'running',
                management: 'no_answer',
                // Not `address_may_have_changed`: that one asks the
                // internet for this computer's address.
                management_reason: 'timeout',
                keys_match: null,
                people_missing: null,
                everyone_missing: null,
                people_unknown: null,
                relay_only: null,
                ways: ALL_WAYS.map((family) => ({ family, state: 'no_answer' as const })),
                details: ['mgmt 203.0.113.24:8443: timed out after 10 s'],
            };
        case 'missing':
            return {
                ...base,
                overall: 'partly',
                people_missing: 2,
                everyone_missing: true,
            };
        default:
            return base;
    }
}

function unsettled(f: FakeShell): RestoreUnsettled {
    return f.waiting
        ? { people: [{ recipient_id: 2, name: 'Baba', relay_user: 'r2' }], checked: true, check_error: null }
        : { people: [], checked: true, check_error: null };
}

const FRESHNESS: FreshnessStatus = {
    endpoints: [],
    distinct_providers: 0,
    min_mirrors: 2,
    pack_url: '',
    mirrors_in_pack: [],
    pack_signed_at_unix: 0,
};

/** `?mirrors=2`: two refresh addresses at two companies, both in the
 *  signed pack, no download address (so a publish signs the GitHub note
 *  and skips the upload: no_pack_url). `&packurl=1` adds a download
 *  address: the wizard runs the upload only then, so a mirrors_short
 *  answer needs it (REV2-11). Anything else: none. */
function freshness(f: FakeShell): FreshnessStatus {
    if (f.params?.mirrors !== '2') return FRESHNESS;
    const ep = (id: number, kind: string, url: string) => ({
        id,
        kind,
        public_url: url,
        target: kind === 'r2' ? 'daal-notes/freshness.json' : 'notes-family/notes@main',
        has_credential: true,
        last_publish_at_unix: 0,
        last_publish_ok: false,
        last_publish_detail: '',
        last_published_url: '',
    });
    return {
        endpoints: [ep(1, 'r2', 'https://notes.example.org/freshness.json'), ep(2, 'ghpages', 'https://notes-family.github.io/notes/freshness.json')],
        distinct_providers: 2,
        min_mirrors: 2,
        pack_url: f.params?.packurl === '1' ? 'https://files.example.org/relay-1.sbp' : '',
        mirrors_in_pack: ['https://notes.example.org/freshness.json', 'https://notes-family.github.io/notes/freshness.json'],
        pack_signed_at_unix: NOW() - 12 * DAY,
    };
}

/** What `wizard_rotate_execute` answers for `?move=<case>` (the address
 *  change, lead decision L6/L7). Warnings carry the wizard's codes
 *  (build/finish/wave-1b/shapes.md §1). `noteOn`: the relay's GitHub
 *  switch is on; with it off the wizard says nothing about a note
 *  (note_outcome '', shapes.md §1b). */
function rotateAnswer(f: FakeShell, noteOn: boolean): Record<string, unknown> {
    const move = f.params?.move ?? 'written';
    const base = {
        summary: 'L3 done',
        level: 'L3',
        // The wizard sends the pack's id as a number.
        signed_sbp_id: 2,
        signed_at_unix: NOW(),
        // The relay's first move: the server's own address keeps answering.
        prior_address_still_serves: '203.0.113.24',
        warnings: [] as string[],
        warning_codes: [] as string[],
        warning_reasons: [] as string[],
        note_outcome: noteOn ? 'written' : '',
        note_reason: '',
    };
    const warn = (text: string, code: string, reason: string) => {
        base.warnings.push(text);
        base.warning_codes.push(code);
        base.warning_reasons.push(reason);
    };
    switch (move) {
        case 'unconfirmed':
            base.note_outcome = 'unconfirmed';
            base.note_reason = 'network';
            warn('the GitHub note write failed (network); it may have been written', 'note_write_unconfirmed', 'network');
            break;
        case 'not_written':
            base.note_outcome = 'not_written';
            base.note_reason = 'missing_permission';
            warn('the GitHub note was not written: missing_permission', 'note_not_written', 'missing_permission');
            break;
        case 'not_signed':
            // Right after a move the pack has just been signed and stored:
            // the wizard's error branch sends sign_failed or helper_too_old
            // (commands.rs), never pack_missing.
            base.note_outcome = 'not_signed';
            base.note_reason = 'sign_failed';
            warn('the note document could not be signed: sign_failed', 'note_not_signed', 'sign_failed');
            break;
        case 'mirrors_short':
            warn('only 1 of 2 refresh addresses took the document', 'mirrors_short', 'e_secret_missing');
            break;
        case 'held':
            // A relay with a floating address whose note is not
            // confirmed: the old address is kept (design-2G D4).
            (base as Record<string, unknown>).prior_address_still_serves = null;
            (base as Record<string, unknown>).prior_address_kept = '203.0.113.24';
            (base as Record<string, unknown>).prior_address_kept_why = 'note_unconfirmed';
            base.note_outcome = 'unconfirmed';
            base.note_reason = 'network';
            warn('the GitHub note write failed (network); it may have been written', 'note_write_unconfirmed', 'network');
            break;
        case 'raw':
            // A warning with no code: shown as the wizard's text.
            warn('release: the provider answered 409 conflict for action 77', '', '');
            break;
        default:
    }
    return base;
}

/** The old addresses an address move kept on the working relay, for
 *  `?kept=<case>` (design-2G S1). `wait`: the update naming the new
 *  address is not confirmed out (GitHub). `pack`: the relay's new file is
 *  not yet at the download address (packseen). `safe`: it is. `code`: a
 *  switch to a sealed standby every person's file carries (KEPT-CODE),
 *  shown with `?standby=promoted`. `everyone_made`: the same switch on a
 *  relay with nobody on the list, the file for everyone already made on
 *  the new address (wave 11 E3). Each but `code` and `everyone_made` adds
 *  one spare address an undone move could not give back. */
export function keptAddresses(f: FakeShell): KeptAddressSummary[] {
    const kept = f.params?.kept;
    if (kept !== 'wait' && kept !== 'safe' && kept !== 'pack' && kept !== 'code' && kept !== 'everyone_made') return [];
    const sw = kept === 'code' || kept === 'everyone_made';
    const at = NOW() - 2 * 3600;
    return [
        {
            ip: '203.0.113.24',
            fip_id: 'fip-4471',
            kept: sw ? 'standby_switch' : 'not_told',
            at_unix: at,
            safe_to_release: kept === 'safe',
            wait_on: kept === 'safe' ? 'none' : kept === 'pack' ? 'pack' : kept === 'code' ? 'code' : kept === 'everyone_made' ? 'everyone_made' : 'github',
        },
        // The `code` and `everyone_made` cases are the switch alone (pair
        // them with `?standby=promoted`, as pub-relay-kept-code does).
        ...(sw
            ? []
            : [{ ip: '203.0.113.77', fip_id: 'fip-9902', kept: 'leaked_new', at_unix: at, safe_to_release: true, wait_on: 'none' }]),
    ];
}

/** The error `wizard_rotate_execute` throws for `?move=<case>` when the
 *  move failed, in the shapes commands.rs writes (`address_move_undone`,
 *  `rotation_not_recorded`); '' for a move that went through.
 *  `undone_mirrors`: undone because a refresh address refused the
 *  update (mirrors_short, e_secret_missing). `undone_locked`: undone
 *  because the key store was locked (an inner E_ code). `undone_leaked`:
 *  undone, but the new address could not be given back.
 *  `not_recorded`: the move stands, the history row failed, and the
 *  previous floating IP is still reserved and billing. `standby_id`: the
 *  standby's id typed as the new address, refused before anything was
 *  touched (wave 9). */
function rotateFailure(f: FakeShell): string {
    switch (f.params?.move) {
        case 'undone_mirrors':
            return 'E_ADDRESS_MOVE_UNDONE: mirrors_short e_secret_missing: The address was not changed. E_SECRET_MISSING: the write-key of refresh address 2 is not on this phone';
        // The wizard sends this shape only when the give-back of the new
        // address worked: when it fails, the inner code is wrapped and
        // arrives as cause `error` (wave-1c handoff item 1b).
        case 'undone_locked':
            return 'E_ADDRESS_MOVE_UNDONE: E_CUSTODY_LOCKED -: The address was not changed. E_CUSTODY_LOCKED: the key store is locked';
        // The give-back of the new address failed: the same cause word as
        // a clean undo, and only the raw words say the new address is
        // still reserved (commands.rs `unwind_failed_rotation`, `leaked`).
        case 'undone_leaked':
            return 'E_ADDRESS_MOVE_UNDONE: over_budget -: The address was not changed. pricing: the address swap took 31s, over the 15s budget the fast path promises. — and the address this rotation had already taken (floating IP fip-9902, 203.0.113.77) could NOT be given back (relay unreachable). It is attached to the relay, still billing, and the record no longer names it: release it in your provider console before retrying, or the retry will reserve another one.';
        // This build's tails: the undone move names the id it could not
        // give back; the not-recorded one says what went out.
        case 'undone_leaked_id':
            return 'E_ADDRESS_MOVE_UNDONE: over_budget - fip-9902: The address was not changed. the address swap took 31s, over the 15s budget';
        // CALM-TEXT (danger-address, second pass): an undone move whose
        // cause is a server that shows a different key; a failure with no
        // code (the hosting company refused); a move that did not finish.
        case 'undone_keys':
            return 'E_ADDRESS_MOVE_UNDONE: E_RELAY_KEYS_CHANGED - -: The address was not changed. E_RELAY_KEYS_CHANGED: the relay answered with a different reality key';
        case 'standby_id':
            return "E_ADDRESS_IS_STANDBY: that address is this relay's standby; nothing was changed";
        case 'failed_plain':
            return 'hetzner: assign floating ip 9902 to server 51234567: 503 service unavailable';
        case 'unfinished':
            return 'E_ROTATION_NOT_RECORDED: L3 fip-4471 203.0.113.24 not_tried not_tried: The address move did not finish. Cause: relay: bind address: context deadline exceeded';
        case 'not_recorded_told':
            return "E_ROTATION_NOT_RECORDED: L3 fip-4471 203.0.113.24 written -: The address move stands and was not undone. The update that names the new address went out. The rotation was not added to the history. Cause: db: operator 1 not found";
        case 'not_recorded':
            return "E_ROTATION_NOT_RECORDED: L3 fip-4471 203.0.113.24: The address move stands and was not undone, because the relay's note or refresh addresses may already name the new address. The rotation was not added to the history. The previous address (floating IP fip-4471, 203.0.113.24) was not released: it is still attached and billing. Release it in the provider's console. Cause: db: operator 1 not found";
        default:
            return '';
    }
}

const CUSTODY: PublisherCustodyStatus = {
    level: 'hardware',
    unlocked: true,
    ok: true,
    error: '',
    legacy_pending: false,
    legacy_aliases: [],
    passphrase_set: false,
};

function accountCheck(): AccountCheck {
    return {
        checked_at_unix: NOW(),
        accounts: [
            {
                account_key: 'hetzner:1',
                provider: 'hetzner',
                relay_ids: [LIVE_RELAY_ID, UNFINISHED_RELAY_ID],
                complete: true,
                error_code: '',
                details: [],
                items: [
                    {
                        kind: 'server',
                        id: '51234567',
                        name: 'daal-family-relay',
                        address: '203.0.113.24',
                        billing: true,
                        verdict: 'in-use',
                        finding: 'yours_in_use',
                        belongs_to_relay_id: LIVE_RELAY_ID,
                        can_delete: false,
                    },
                    {
                        kind: 'server',
                        id: '51299901',
                        name: 'daal-second-relay',
                        address: '203.0.113.77',
                        billing: true,
                        verdict: 'unclaimed',
                        finding: 'unfinished_setup',
                        belongs_to_relay_id: UNFINISHED_RELAY_ID,
                        can_delete: true,
                    },
                ],
            },
        ],
    };
}

/** A base64url string that looks like a pasted file. */
function pasteable(prefix: string, n: number, seed = 7): string {
    const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_';
    let s = prefix;
    let x = seed;
    for (let i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) & 0x7fffffff;
        s += alphabet[x % 64];
    }
    return s;
}

/** One QR fountain frame (~110 bytes, base64url). */
function qrFrame(i: number, k: number) {
    // 12-byte header + 96-byte block = 108 bytes = 144 base64url chars,
    // which is what the fixed QR version is sized for.
    return { i, k, frame_b64: pasteable('', 144, 1000 + i) };
}

// ---- verdicts ---------------------------------------------------------

export const FINGERPRINT_HEX = '3f9a1c07d2e84b56a0c3e1f9b7d4205e';
// Four and four, as a phone shows them (UX-23): the words of the "key of
// sevens" in specs/test-vectors/fingerprints/check-words-v1.json.
export const WORDS_EN = 'flow mighty thrifty picnic';
export const WORDS_FA = 'جهش سفید ملات عطر';
// Seven letters in both languages, the longest the lists allow: for the
// layout captures (`words: 'long'`).
export const WORDS_LONG_EN = 'wingtip workout wrapper yawning';
export const WORDS_LONG_FA = 'هنرستان هواپیما هواشناس یوزپلنگ';

/** The relay's words as the shell would give them, by `f.words`. */
export function fakeCheckWords(f: FakeShell): { hex: string; en_words: string; fa_words: string } {
    const long = f.words === 'long';
    return {
        hex: FINGERPRINT_HEX,
        en_words: long ? WORDS_LONG_EN : WORDS_EN,
        fa_words: long ? WORDS_LONG_FA : WORDS_FA,
    };
}

export function verdictJson(kind: FakeShell['importVerdict']): string {
    switch (kind) {
        case 'trust':
            return JSON.stringify({
                Kind: 1,
                Fingerprint: FINGERPRINT_HEX,
                HexEN: WORDS_EN,
                HexFA: WORDS_FA,
                BundleID: 'family-relay-1',
                RouteCount: 4,
            });
        case 'trust_no_words':
            // H1: a first-seen publisher whose verdict carries no words.
            return JSON.stringify({
                Kind: 1,
                Fingerprint: FINGERPRINT_HEX,
                HexEN: '',
                HexFA: '',
                BundleID: 'family-relay-1',
                RouteCount: 4,
            });
        case 'refused':
            return JSON.stringify({ Kind: 3, Reason: 'bundle_signature_invalid' });
        case 'changed':
            return JSON.stringify({ Kind: 3, Reason: 'publisher_key_changed' });
        case 'partial_newer':
            return JSON.stringify({
                Kind: 0,
                Fingerprint: FINGERPRINT_HEX,
                BundleID: 'family-relay-1',
                RouteCount: 4,
                Unavailable: [{ RouteID: 'family-relay-1/naive', Family: 'naive', Reason: 'needs_newer_app' }],
            });
        case 'partial':
            return JSON.stringify({
                Kind: 0,
                Fingerprint: FINGERPRINT_HEX,
                BundleID: 'family-relay-1',
                RouteCount: 4,
                Unavailable: [{ RouteID: 'family-relay-1/hysteria2', Family: 'hysteria2', Reason: 'not_offered' }],
            });
        default:
            return JSON.stringify({
                Kind: 0,
                Fingerprint: FINGERPRINT_HEX,
                BundleID: 'family-relay-1',
                RouteCount: 4,
                Unavailable: null,
            });
    }
}

// ---- the command table -------------------------------------------------

type Args = Record<string, unknown> | undefined;

/** The fake shell's answer to one command, or `undefined` for a
 *  command it does not know (refused, like a plain browser). */
export function makeHandler(f: FakeShell): (cmd: string, args: Args) => unknown {
    let scanReceived = 0;
    const SCAN_TOTAL = 40;
    const identity = {
        address: `daal1q${'m3n8v2c5'.repeat(5)}`,
        fingerprint_hex: 'ab'.repeat(32),
        created_at_unix: NOW() - 3 * DAY,
    };
    let identityMade = f.identity === 'made';
    // Kept old addresses: a give-back removes one, as the wizard does.
    let kept = keptAddresses(f);
    // "Open with Daal": the path the shell hands over, once.
    let opened = f.opened ?? null;
    // The relay page says "Your check words changed" only for a relay set
    // up before 0.3.0: the fake's relays count as seen unless the
    // scenario asks for that line.
    if (f.wordsChanged) clearCheckWordsSeen();
    else markCheckWordsSeen(LIVE_RELAY_ID);
    const op = (a: Args) => Number(a?.operatorId ?? LIVE_RELAY_ID);
    // The fake add-on ledger (optional add-ons).
    type FakeAddon = {
        id: number;
        operator_id: number;
        kind: 'standby' | 'cdn' | 'google' | 'gittag' | 'dnsnote';
        state: 'building' | 'ready' | 'promoted' | 'removing';
        provider_ids: Record<string, string>;
        monthly_cost_cents: number;
        cost_currency: string;
        has_secret: boolean;
        detail: Record<string, unknown>;
        created_at_unix: number;
        updated_at_unix: number;
    };
    let addons: FakeAddon[] = [];
    let cfAccount: { connected: boolean; zone: string; extra?: string[] } = { connected: false, zone: '' };
    let googleAccount = { connected: false, script_made: false, url: '', sign_in: false };
    let hostingAccount = false;
    // The GitHub account (update notes). `?github=connected` starts with
    // one; `?notes=on|retry|refused` also starts the live relay with its
    // GitHub switch on, its last write fine, failed (tried again), or
    // refused by GitHub (the key must be replaced).
    const GITHUB_OFF = { connected: false, login: '', token_kind: '', extra: [] as string[], expires_at: '' };
    const githubOn = () => ({
        connected: true,
        login: 'notes-family',
        token_kind: 'fine_grained',
        extra: [] as string[],
        expires_at: new Date((NOW() + 300 * DAY) * 1000).toISOString(),
    });
    let githubAccount = f.params?.github === 'connected' || f.params?.notes ? githubOn() : GITHUB_OFF;
    if (f.params?.notes) cfAccount = { connected: true, zone: 'example.com' };
    const STANDBY_KEY = '000G40 R40M3 0E209 185WP 03H2G';
    const addonOp = (a: Args) => Number((a?.input as { operator_id?: number })?.operator_id ?? LIVE_RELAY_ID);
    const addonStep = async (operator_id: number, kind: FakeAddon['kind'], step: string) => {
        await emit('wizard://addon-progress', { operator_id, kind, step, state: 'running', detail: '' });
        await new Promise((r) => setTimeout(r, 250));
        await emit('wizard://addon-progress', { operator_id, kind, step, state: 'ok', detail: '' });
    };
    const addAddon = (
        operator_id: number,
        kind: FakeAddon['kind'],
        detail: Record<string, unknown>,
        cents: number,
        currency: string,
    ): FakeAddon => {
        const r: FakeAddon = {
            id: addons.length + 100,
            operator_id,
            kind,
            state: 'ready',
            provider_ids: {},
            monthly_cost_cents: cents,
            cost_currency: currency,
            has_secret: kind === 'google',
            detail,
            created_at_unix: NOW(),
            updated_at_unix: NOW(),
        };
        addons = [...addons.filter((x) => !(x.operator_id === operator_id && x.kind === kind && x.state !== 'promoted')), r];
        return r;
    };

    if (f.params?.notes) {
        const refused = f.params.notes === 'refused';
        const failed = f.params.notes === 'retry' || refused;
        // 'filler': the last note went out but carried no document;
        // `?filler=<reason>` picks the reason (default pack_too_big) and
        // `?sign=<code>` the sign code. 'real': a real note.
        // `?behind=<n>` and `?before=<n>` set the two counts.
        const filler = f.params.notes === 'filler';
        const fillerReason = f.params.filler ?? 'pack_too_big';
        const signCode = f.params.sign ?? (fillerReason === 'pack_too_big' ? 'pack_too_big' : fillerReason === 'sign_failed' ? 'io' : '');
        const count = (k: string, d: number) => (f.params?.[k] != null ? Number(f.params[k]) : d);
        addons = [
            {
                id: 200,
                operator_id: LIVE_RELAY_ID,
                kind: 'gittag',
                state: 'ready',
                provider_ids: { repository: 'notes-family/k3j9q2mxw7aa' },
                monthly_cost_cents: 0,
                cost_currency: '',
                has_secret: true,
                detail: {
                    owner: 'notes-family',
                    repo: 'k3j9q2mxw7aa',
                    last_ok_at_unix: NOW() - 2 * 3600 - (failed ? DAY : 0),
                    last_try_at_unix: NOW() - (failed ? 600 : 2 * 3600),
                    // A word the wizard really keeps on the row (shapes-1B.md
                    // §1): GitHub refused the key's permission.
                    last_error: refused ? 'missing_permission' : failed ? 'network' : '',
                    people_before: count('before', 2),
                    carried_document: !filler,
                    revealed: false,
                    filler_reason: filler ? fillerReason : '',
                    sign_code: filler ? signCode : '',
                    people_behind: count('behind', filler ? 0 : 1),
                    // The note week of the last write that went through.
                    epoch: Math.floor((NOW() - 2 * 3600 - (failed ? DAY : 0)) / (7 * DAY)),
                },
                created_at_unix: NOW() - 9 * DAY,
                updated_at_unix: NOW() - 600,
            },
        ];
    }
    // `?standby=ready`: the standby address is on and ready to switch to.
    // `?standby=promoted`: the relay already switched to its sealed
    // standby (Show the code stays; the KEPT-CODE card, wave 9).
    if (f.params?.standby === 'ready' || f.params?.standby === 'promoted') {
        addons = [
            ...addons,
            {
                id: 210,
                operator_id: LIVE_RELAY_ID,
                kind: 'standby',
                state: f.params?.standby === 'promoted' ? 'promoted' : 'ready',
                provider_ids: { floating_ip: 'fip-5120' },
                monthly_cost_cents: 300,
                cost_currency: 'EUR',
                has_secret: false,
                detail: { mode: 'sealed' },
                created_at_unix: NOW() - 5 * DAY,
                updated_at_unix: NOW() - 5 * DAY,
            },
        ];
    }
    /** A note switch, on: its first write, then the row. */
    const noteOn = async (a: Args, kind: 'gittag' | 'dnsnote') => {
        const o = addonOp(a);
        if (kind === 'gittag' && !githubAccount.connected) throw 'E_GITHUB_NO_ACCOUNT: GitHub is not connected';
        if (kind === 'dnsnote' && !cfAccount.connected) throw 'E_CDN_NO_TOKEN: Cloudflare is not connected';
        await addonStep(o, kind, kind === 'gittag' ? 'github' : 'dns');
        const now = NOW();
        return addAddon(
            o,
            kind,
            {
                ...(kind === 'gittag' ? { owner: githubAccount.login, repo: 'k3j9q2mxw7aa' } : { zone: cfAccount.zone }),
                last_ok_at_unix: now,
                last_try_at_unix: now,
                last_error: '',
                people_before: o === LIVE_RELAY_ID ? 2 : 0,
                // The first GitHub note of a switch is a real one (§6.1
                // B4); a DNS note has nothing to send before a switch to
                // the standby.
                carried_document: kind === 'gittag',
                revealed: false,
                filler_reason: '',
                sign_code: '',
                people_behind: 0,
            },
            0,
            '',
        );
    };

    const table: Record<string, (a: Args) => unknown> = {
        // ---- publisher: relays
        // The read-only account check of the relay-gone panel (?audit=).
        wizard_account_audit: async () => {
            await new Promise((r) => setTimeout(r, 300));
            if (f.params?.audit === 'failed') throw 'hetzner: list servers: dial tcp: i/o timeout';
            const found = f.params?.audit === 'found' || f.params?.audit === 'partial';
            return {
                provider: 'hetzner',
                server_list_complete: f.params?.audit !== 'partial',
                warnings: f.params?.audit === 'partial' ? ['servers: page 2 could not be read (429 rate limited)'] : [],
                resources: found
                    ? [
                          { kind: 'server', id: '51234999', name: 'daal-family-2', verdict: 'unclaimed', reason: 'no relay record names this server', hint: 'delete it in the console if unused', reclaimable: true, billing: true },
                          { kind: 'primary_ip', id: '7781', name: 'daal-family-2-v4', verdict: 'unclaimed', reason: 'not attached to any server', hint: '', reclaimable: true, billing: true },
                          { kind: 'ssh_key', id: '3301', name: 'daal-family', verdict: 'unclaimed', reason: 'no server uses this key', hint: 'blocks the next build with the same name', reclaimable: true, billing: false },
                      ]
                    : [],
            };
        },
        wizard_list_operators: () =>
            operators(f).map((o) => (o.id === LIVE_RELAY_ID ? { ...o, kept_addresses: kept } : o)),
        // A kept address that is not safe needs the person's "anyway".
        wizard_release_kept_address: async (a) => {
            await new Promise((r) => setTimeout(r, 400));
            const entry = kept.find((k) => k.ip === a?.address);
            if (!entry) throw 'invalid input: that address is not kept for this relay';
            if (!entry.safe_to_release && !a?.anyway) {
                throw 'E_ADDRESS_STILL_NEEDED: the update naming the current address is not confirmed out';
            }
            kept = kept.filter((k) => k !== entry);
            return {
                address: entry.ip,
                code: 'released',
                error: '',
                still_billing: kept.map((k) => k.ip),
            };
        },
        // "Give a new file" for one person (CALM-TEXT, publisher-daily):
        // `?rekey=bad` comes back with no file, nothing confirmed and the
        // relay's own words.
        wizard_rotate_credentials: async (a) => {
            await new Promise((r) => setTimeout(r, 300));
            const p = people().find((x) => x.name === a?.recipientName) ?? people()[0];
            const bad = f.params?.rekey === 'bad';
            return {
                recipient_id: p.id,
                name: p.name,
                display_name: p.display_name,
                rotated_at_unix: NOW(),
                sbpx_path: bad ? '' : `/data/daal/relay-1/${p.name}.sbpx`,
                updated_inbounds: bad ? [] : ['vless-reality', 'websocket-tls', 'naive', 'hysteria2'],
                box_keys_rotated: false,
                warnings: bad ? ['sbpx: write /data/daal/relay-1/r1.sbpx: no space left on device'] : [],
            };
        },
        // Remove a relay, "Delete the server too": the hosting company
        // refuses (the harness never deletes anything). `?destroy=done`
        // a clean delete; `?destroy=kept` the server deleted but an
        // address still costs money, so the relay stays in Daal.
        wizard_relay_destroy: async () => {
            await new Promise((r) => setTimeout(r, 300));
            if (f.params?.destroy === 'done') {
                return {
                    server_deleted: true,
                    ssh_key_deleted: true,
                    firewall_deleted: true,
                    local_removed: true,
                    warnings: [],
                    addresses: [{ id: '81234', ip: '203.0.113.24', released: true, code: 'released' }],
                };
            }
            if (f.params?.destroy === 'kept') {
                return {
                    server_deleted: true,
                    ssh_key_deleted: true,
                    firewall_deleted: false,
                    local_removed: false,
                    warnings: ['hetzner: delete firewall 4411: resource in use'],
                    // F20: the provider's own words, under Details.
                    addresses: [
                        {
                            id: '81234',
                            ip: '203.0.113.24',
                            released: false,
                            code: 'release_failed',
                            error: 'the hosting company was still busy with this address (locked) after 1m0s: hcloud: floating IP is locked (locked)',
                        },
                    ],
                    retry_needed: true,
                };
            }
            throw 'hetzner: delete server 51234567: 503 service unavailable';
        },
        wizard_publisher_check_words: () => fakeCheckWords(f),
        wizard_set_operator_nickname: () => null,
        wizard_get_helper_ip: () => '198.51.100.7',
        wizard_set_helper_ip: () => null,
        publisher_custody_status: () => CUSTODY,
        wizard_freshness_status: () => freshness(f),
        // The address change (L6). Takes a moment, like the real one.
        wizard_rotate_execute: async () => {
            await new Promise((r) => setTimeout(r, 400));
            // A rebuild that failed (CALM-TEXT 2, danger-rebuild H5):
            // `?rebuild=unreachable` a coded error, `?rebuild=nocode` the
            // wizard's uncoded sentence after the delete.
            if (f.params?.rebuild === 'unreachable') throw 'E_RELAY_UNREACHABLE: dial tcp 203.0.113.24:443: i/o timeout';
            if (f.params?.rebuild === 'nocode') throw 'the old server was deleted, but the new one could not be built: hetzner: 422 server type not available';
            // A move that failed: the wizard's coded error (shapes.md §1d).
            const failed = rotateFailure(f);
            if (failed) throw failed;
            const g = addons.find((x) => x.kind === 'gittag' && x.operator_id === LIVE_RELAY_ID);
            const out = rotateAnswer(f, g?.state === 'ready');
            // A note written by the move: the row says so too.
            if (g && out.note_outcome === 'written') {
                g.detail = { ...g.detail, last_ok_at_unix: NOW(), last_try_at_unix: NOW(), last_error: '', carried_document: true, filler_reason: '', sign_code: '', epoch: Math.floor(NOW() / (7 * DAY)) };
            }
            return out;
        },
        // "Help me choose" (CALM-TEXT, danger-rebuild): `?advice=rebuild`
        // answers a grounded "move datacentre" that rebuilds the server;
        // anything else the usual "cannot tell" with nothing recorded.
        wizard_rotate_recommend: async () => {
            await new Promise((r) => setTimeout(r, 200));
            const evidence = {
                source: 'explanation',
                classifications: f.params?.advice === 'rebuild' ? ['tcp_reset', 'tls_handshake_timeout'] : [],
                signals: [],
                cooldown_tags: [],
                unrecognised: [],
                absent: ['nothing produces cooldown tags', 'no network prober'],
                absent_codes: ['no_cooldown_producer', 'no_prober'],
            };
            if (f.params?.advice === 'rebuild') {
                return {
                    level: 'L4',
                    confidence: 'medium',
                    reason: 'several transport families failing at once',
                    reason_code: 'protocol_families_burned',
                    est_wallclock: '~3min',
                    override: ['L5', 'L6'],
                    grounded: true,
                    evidence,
                    action: { kind: 'rebuild_region', cli_verb: 'rotate', scope: 'server', destroys_server: true, availability: 'unknown' },
                };
            }
            return {
                level: 'L1',
                confidence: 'low',
                reason: 'no failures recorded',
                reason_code: 'no_evidence_at_all',
                est_wallclock: '',
                grounded: false,
                evidence: { ...evidence, absent: ['no failures', ...evidence.absent], absent_codes: ['no_failures', ...evidence.absent_codes] },
            };
        },
        // "Change disguise" (CALM-TEXT, danger-rebuild): `?tls=everyone`
        // says every file needs replacing (a relay with only the disguised
        // way); anything else "nobody", the apps update themselves.
        // CALM-TEXT 2: `?tls=sign_failed` the relay's file could not be
        // signed again (D8); `?tls=fail` a press that failed with no code (C5).
        wizard_rotate_tls: async () => {
            await new Promise((r) => setTimeout(r, 400));
            if (f.params?.tls === 'fail') throw 'the relay closed the connection before it answered';
            // A press that never reached the relay (the helper's locate
            // phase, wave 11 E2): the sheet says the disguise was not changed.
            if (f.params?.tls === 'unsent')
                throw 'E_HELPER_IP_STALE: sent=none: daal-deploy failed: rc=1 stderr=rotate-tls: E_HELPER_IP_STALE: sent=none: the relay answers people but not on its management port';
            const everyone = f.params?.tls === 'everyone';
            if (f.params?.tls === 'sign_failed') {
                return {
                    applied_at_unix: NOW(),
                    cover_sni: 'www.example.org',
                    previous_cover_sni: 'www.example.com',
                    cover_sni_unknown: false,
                    record_updated: true,
                    live_recipients: 2,
                    shared_pack_stale: true,
                    needs_file: 'nobody',
                    pack_resigned: false,
                    refresh_note_published: false,
                    signed_pack_path: '',
                    warnings: ["the disguise was changed, but signing the relay's file again failed, so nothing was published: disk full"],
                };
            }
            return {
                applied_at_unix: NOW(),
                cover_sni: 'www.example.org',
                previous_cover_sni: 'www.example.com',
                cover_sni_unknown: false,
                record_updated: true,
                live_recipients: 2,
                shared_pack_stale: false,
                needs_file: everyone ? 'everyone' : 'nobody_heals_itself',
                pack_resigned: true,
                refresh_note_published: !everyone,
                signed_pack_path: '/home/family/daal/relay-1.sbp',
                warnings: [],
            };
        },
        // "Publish now": the note is signed; the upload is skipped (no
        // download address, or no refresh address at all). `?publish=fail`:
        // the GitHub write did not go through. `?packseen=<word>` (with
        // `mirrors=2`): both update addresses take the update and the send
        // looked at the download address (PublishReport.pack_seen).
        wizard_freshness_publish: async () => {
            await new Promise((r) => setTimeout(r, 400));
            const fr = freshness(f);
            const packSeen = f.params?.packseen;
            if (packSeen !== undefined && fr.endpoints.length > 0) {
                return {
                    results: fr.endpoints.map((e) => ({ endpoint_id: e.id, kind: e.kind, url: e.public_url, ok: true, detail: '' })),
                    succeeded: fr.endpoints.length,
                    min_mirrors: fr.min_mirrors,
                    sequence: 7,
                    not_after: new Date((NOW() + 3 * DAY) * 1000).toISOString(),
                    blocked_reason: '',
                    signed_pack_path: '/data/daal/relay-1/1.sbp',
                    note_signed: false,
                    note_sign_code: '',
                    mirrors_skipped: '',
                    pack_seen: packSeen,
                };
            }
            const g = addons.find((x) => x.kind === 'gittag' && x.operator_id === LIVE_RELAY_ID);
            if (g) {
                const fail = f.params?.publish === 'fail';
                g.detail = fail
                    ? { ...g.detail, last_try_at_unix: NOW(), last_error: 'network' }
                    : { ...g.detail, last_ok_at_unix: NOW(), last_try_at_unix: NOW(), last_error: '', carried_document: true, filler_reason: '', sign_code: '', epoch: Math.floor(NOW() / (7 * DAY)) };
            }
            return {
                results: [],
                succeeded: 0,
                min_mirrors: 0,
                sequence: 7,
                not_after: new Date((NOW() + 15 * DAY) * 1000).toISOString(),
                blocked_reason: g ? '' : fr.pack_url ? 'too_few_providers' : 'no_pack_url',
                signed_pack_path: '/data/daal/relay-1/1.sbp',
                note_signed: !!g,
                note_sign_code: '',
                mirrors_skipped: g ? (fr.pack_url ? 'too_few_providers' : 'no_pack_url') : '',
            };
        },
        wizard_freshness_set_pack_url: () => null,
        wizard_recipient_list: (a) => (op(a) === LIVE_RELAY_ID ? people() : []),
        // "Links for other apps": one link (made-up values, a
        // documentation address) and the ways left out.
        wizard_recipient_share_links: () => ({
            links: [
                {
                    way: 'vless-reality',
                    label: 'Home · VLESS Reality',
                    link: 'vless://00000000-0000-4000-8000-000000000000@203.0.113.10:443?encryption=none&security=reality&sni=cover.example.org&fp=chrome&pbk=AAAA&sid=00&type=tcp#Home',
                },
            ],
            left_out: ['hysteria2', 'websocket-tls', 'naive', 'tuic'].map((way) => ({ way, reason: 'needs_insecure' })),
        }),
        wizard_list_artifacts: (a) => (op(a) === LIVE_RELAY_ID ? artifacts() : []),
        wizard_relay_health: (a) => health(f, op(a)),
        // NAME-HELLO: signs again (a second here), or fails as a full
        // disk would (the generic line).
        wizard_set_hello_name: async (a) => {
            await new Promise((r) => setTimeout(r, 900));
            if (f.siteName === 'fails') throw 'bind-and-sign: write pack: no space left on device';
            // No refresh address in the fake pack and no note switch:
            // nothing goes out (review W3-3C-R1).
            return {
                operator_id: op(a),
                on: a?.on === true,
                resigned: true,
                refresh_note_published: false,
                prior_pack_had_refresh_addresses: false,
                refresh_note_problem_code: '',
            };
        },
        // Optional add-ons: none on any relay until a sheet turns one on.
        // The fake ledger keeps what the sheets make, so the cards can be
        // walked in a browser end to end.
        wizard_addons_list: (a) => addons.filter((r) => r.operator_id === op(a)),
        wizard_addon_remove: (a) => {
            const id = Number(a?.addonId);
            const r = addons.find((x) => x.id === id);
            addons = addons.filter((x) => x.id !== id);
            return {
                addon_id: id,
                removed: true,
                still_billing: [],
                by_hand:
                    r?.kind === 'cdn'
                        ? ['delete_cloudflare_token', 'cancel_domain']
                        : r?.kind === 'gittag'
                          ? ['github_repository']
                          : [],
                warnings: [],
            };
        },
        wizard_addon_standby_price: () => ({ monthly_cents: 300, currency: 'EUR', vat_included: false }),
        wizard_addon_standby_add: async (a) => {
            const o = addonOp(a);
            for (const step of ['renting', 'attaching', 'checking', 'signing']) await addonStep(o, 'standby', step);
            return addAddon(o, 'standby', { mode: String((a?.input as { mode?: string })?.mode ?? 'sealed') }, 300, 'EUR');
        },
        wizard_addon_standby_promote: async (a) => {
            const o = addonOp(a);
            await addonStep(o, 'standby', 'signing');
            const r = addons.find((x) => x.operator_id === o && x.kind === 'standby' && x.state === 'ready');
            if (r) r.state = 'promoted';
            // `?switch=<note_outcome>` (shapes.md §1b, §2): what the switch
            // did to the GitHub note. A relay with no refresh address
            // counts as published once the note is signed, whatever the
            // write did (REV2-10). Absent: an older app's answer.
            const outcome = f.params?.switch;
            if (outcome == null) return { addon: r, key: STANDBY_KEY, refresh_note_published: true, warnings: [] };
            return {
                addon: r,
                key: STANDBY_KEY,
                refresh_note_published: outcome !== 'not_signed',
                warnings: [],
                note_outcome: outcome,
                note_reason: outcome === 'written' ? '' : outcome === 'not_signed' ? 'sign_failed' : outcome === 'unconfirmed' ? 'network' : 'missing_permission',
            };
        },
        wizard_addon_standby_key: () => ({ key: STANDBY_KEY }),
        // The Cloudflare account (Accounts page): kept for every relay.
        wizard_addon_cdn_account: () => cfAccount,
        // A key with "short" in it lacks a permission; "broad" can do
        // more (kept, named); "two" sees two domains and asks which.
        wizard_addon_cdn_connect: (a) => {
            const input = (a?.input as { token?: string; zone?: string }) ?? {};
            const tok = String(input.token ?? '');
            const want = String(input.zone ?? '');
            if (tok.includes('short'))
                return { zones: ['example.com'], zone: 'example.com', verdict: 'missing_permission', stored: false, missing: ['Zone — DNS'] };
            if (tok.includes('two') && !want) return { zones: ['example.com', 'other.org'], verdict: 'pick_zone', stored: false };
            const zone = want || 'example.com';
            const zones = tok.includes('two') ? ['example.com', 'other.org'] : [zone];
            if (tok.includes('broad')) {
                cfAccount = { connected: true, zone, extra: ['Account — Billing'] };
                return { zones, zone, verdict: 'ok_broad', stored: true, extra: ['Account — Billing'] };
            }
            cfAccount = { connected: true, zone };
            return { zones, zone, verdict: 'ok', stored: true };
        },
        wizard_addon_cdn_disconnect: () => {
            cfAccount = { connected: false, zone: '' };
            return null;
        },
        wizard_addon_cdn_set_token: (a) => {
            const tok = String((a?.input as { token?: string })?.token ?? '');
            return tok.includes('short')
                ? { zones: ['example.com'], zone: 'example.com', verdict: 'missing_permission', stored: false, missing: ['Zone — DNS'] }
                : { zones: ['example.com'], zone: 'example.com', verdict: 'ok', stored: true };
        },
        wizard_addon_cdn_build: async (a) => {
            const o = addonOp(a);
            for (const step of ['cloudflare', 'firewall', 'door', 'testing', 'signing']) await addonStep(o, 'cdn', step);
            return addAddon(o, 'cdn', { hostname: 'k3j9.example.com', zone: 'example.com', name_hidden: true, plain_fallback: false }, 0, '');
        },
        wizard_addon_cdn_posture: (a) => ({
            name_hidden: true,
            door_closed_to_others: true,
            last_test_at_unix: NOW() - 60,
            last_test_ok: true,
            renews_at_unix: 0,
            needs_rebuild: false,
            hostname: 'k3j9.example.com',
            zone: 'example.com',
            plain_fallback: !!addons.find((x) => x.operator_id === addonOp(a) && x.kind === 'cdn')?.detail.plain_fallback,
            notes: '',
        }),
        wizard_addon_cdn_set_plain_fallback: (a) => {
            const r = addons.find((x) => x.operator_id === addonOp(a) && x.kind === 'cdn');
            if (r) r.detail = { ...r.detail, plain_fallback: !!(a?.input as { allow?: boolean })?.allow };
            return r;
        },
        // The Google account (Accounts page): one script for every relay.
        wizard_google_account: () => googleAccount,
        wizard_google_account_script: () => {
            if (!googleAccount.connected) googleAccount = { ...googleAccount, script_made: true };
            return {
                code_gs: '// Daal update channel\nvar WRITE_KEY_B64 = "harness-not-a-real-key";\nfunction doGet(e) { /* … */ }',
                manifest_json: '{}',
            };
        },
        wizard_google_account_attach: async (a) => {
            const url = String((a?.input as { url?: string })?.url ?? '').trim();
            await addonStep(0, 'google', 'checking');
            if (!/^https:\/\/script\.google\.com\/macros\/s\/[A-Za-z0-9_-]{20,}\/exec\/?$/.test(url))
                throw 'E_GOOGLE_BAD_ADDRESS: the address must look like script.google.com/macros/s/…/exec';
            googleAccount = { ...googleAccount, connected: true, script_made: false, url: url.replace(/\/$/, '') };
            return googleAccount;
        },
        wizard_google_account_disconnect: () => {
            googleAccount = { connected: false, script_made: false, url: '', sign_in: false };
            return null;
        },
        wizard_addon_google_on: async (a) => {
            const o = addonOp(a);
            if (!googleAccount.connected) throw 'E_GOOGLE_NO_ACCOUNT: connect Google on the Accounts page first';
            for (const step of ['slot', 'checking']) await addonStep(o, 'google', step);
            return addAddon(o, 'google', { slot: 'AAAAAAAAAAA', url: `${googleAccount.url}?s=AAAAAAAAAAA&k=harness` }, 0, '');
        },
        wizard_addon_google_check: () => ({ ok: true, via_front: true, checked_at_unix: NOW(), reason: '' }),
        // The GitHub account (update notes). A key with "short" in it
        // cannot make a repository; "wrong" is refused by GitHub.
        wizard_github_account: () => githubAccount,
        wizard_github_connect: async (a) => {
            const tok = String((a?.input as { token?: string })?.token ?? '');
            await addonStep(0, 'gittag', 'token');
            if (tok.includes('wrong')) return { verdict: 'invalid', stored: false };
            if (tok.includes('short'))
                return { verdict: 'missing_permission', stored: false, login: 'notes-family', token_kind: 'classic', missing: ['public_repo'] };
            githubAccount = githubOn();
            return { verdict: 'ok', stored: true, ...githubAccount, unproven: ['Administration: Read and write', 'Contents: Read and write'] };
        },
        wizard_github_disconnect: () => {
            githubAccount = GITHUB_OFF;
            return null;
        },
        wizard_addon_gittag_on: (a) => noteOn(a, 'gittag'),
        wizard_addon_dnsnote_on: (a) => noteOn(a, 'dnsnote'),
        wizard_notes_tick: () => ({ written: 0, failed: 0 }),
        wizard_restore_unsettled: () => unsettled(f),
        wizard_setup_recovery: (a) => ({
            state: 'server_running',
            provider: 'hetzner',
            server_origin: 'created',
            can_finish_here: true,
            server_id: '51299901',
            public_ip: '203.0.113.77',
            billing: 'yes',
            leftovers: [{ kind: 'server', id: '51299901', name: 'daal-second-relay', billing: true }],
            check_error: '',
            started_at_unix: NOW() - 2 * DAY,
            details: [`relay ${op(a)}: journal open since 2 days`],
        }),
        wizard_account_check: () => accountCheck(),
        wizard_saved_cloud_token: () => (hostingAccount ? { operator_id: 0, nickname: '', account: true } : null),
        // The hosting account (Accounts page): kept for every new relay.
        wizard_hosting_account_status: () => ({
            hetzner: { connected: hostingAccount || operators(f).length > 0, account: hostingAccount },
        }),
        wizard_hosting_account_connect: (a) => {
            const tok = String((a?.input as { token?: string })?.token ?? '');
            if (tok.includes('wrong')) throw 'pricing: list-server-types: hetzner: 401 unauthorized';
            hostingAccount = true;
            return { connected: true, account: true };
        },
        wizard_hosting_account_disconnect: () => {
            hostingAccount = false;
            return null;
        },
        wizard_get_sbp_path: () => '/data/daal/relay-1/1.sbp',
        // ---- publisher: handing files out
        share_invite: (a) => `/cache/share/${String(a?.friendlyName ?? 'relay')}.sbp`,
        share_invite_sbpx: (a) => `/cache/share/${String(a?.friendlyName ?? 'person')}.sbpx`,
        save_shared_sbp_to_downloads: (a) => String(a?.fileName ?? 'Family relay.sbp'),
        save_sbpx_to_downloads: (a) => String(a?.fileName ?? 'Maman.sbpx'),
        wizard_copy_pasteable: (a) =>
            String(a?.artifact ?? '').startsWith('recipient:')
                ? pasteable('RFNCU', 7900)
                : pasteable('UEsDB', 7400),
        wizard_produce_shared_sbp: () => ({ sbp_path: '/data/daal/relay-1/1.shared.sbp', server: '203.0.113.24' }),
        wizard_qr_render: async (a) => {
            const max = Math.min(Number(a?.maxFrames ?? 60), 60);
            for (let i = 0; i < max; i++) await emit('wizard://qr-frame', qrFrame(i, 58));
            return null;
        },
        platform_secure_screen: () => null,
        // The desktop answer: the page's own clipboard (fakeClipboard).
        platform_clipboard_read: () => null,
        platform_clipboard_write: () => false,
        // ---- recipient: QR receive, address, custody
        recipient_qr_session_new: () => 'harness-scan-1',
        recipient_qr_feed_frame: () => {
            scanReceived = Math.min(SCAN_TOTAL, scanReceived + 3);
            const complete = scanReceived >= SCAN_TOTAL;
            return {
                session_id: 'harness-scan-1',
                received: scanReceived,
                total_frames: SCAN_TOTAL,
                bytes_decoded: scanReceived * 96,
                complete,
                verdict: complete ? JSON.parse(verdictJson(f.importVerdict)) : null,
            };
        },
        recipient_qr_status: () => ({
            session_id: 'harness-scan-1',
            received: scanReceived,
            total_frames: SCAN_TOTAL,
            bytes_decoded: scanReceived * 96,
            complete: false,
            verdict: null,
        }),
        recipient_qr_finalize: () => verdictJson(f.importVerdict),
        recipient_qr_cancel: () => null,
        recipient_identity_get: () => (identityMade ? identity : null),
        recipient_identity_get_or_create: () => {
            identityMade = true;
            return identity;
        },
        device_custody_level: () => 'hardware',
        device_custody_is_unlocked: () => true,
        // The file chooser: nothing chosen, or the scenario's file.
        'plugin:dialog|open': () => f.picked ?? null,
        stage_picked_file: (a) => {
            const uri = String(a?.uri ?? a?.path ?? f.picked ?? 'picked.sbp');
            return `/staging/${uri.split('/').pop() || 'picked.sbp'}`;
        },
        // A sealed file would need this phone's key; the fixtures are not.
        recipient_sbpx_sniff: () => false,
        // ---- Android hand-over (spec G.1, G.2)
        take_opened_file: () => {
            const p = opened;
            opened = null;
            return p;
        },
        release_opened_file: () => true,
        share_text: () => null,
    };
    // The network test (lib/netTestCommands.ts) and its publisher half,
    // only for a scenario that asks: without it the row stays hidden, as
    // with a shell that predates the test.
    if (f.netTest) Object.assign(table, netTestCommands(f.netTest, 'pars-relays'));
    Object.assign(table, refileFake(f, table)); // "New files for everyone" (params.refile)
    if (f.engineDown) {
        table.engine_status = () => ({
            engine_ready: false,
            engine_error: 'the engine library did not load',
        });
    }
    return (cmd, args) => {
        const h = table[cmd];
        return h ? h(args) : undefined;
    };
}

// ---- install -----------------------------------------------------------

interface TauriWindow {
    __TAURI_INTERNALS__?: unknown;
}

/** The scenario's fake shell, or null when this page is not a harness
 *  page that asked for one. */
export function fakeShellFor(s: Scenario | null): FakeShell | null {
    return s?.fake ?? null;
}

let installed = false;

/**
 * Install the fake shell if, and only if, this is a harness page whose
 * scenario asks for it and no real Tauri runtime is present. Returns
 * whether it did. Safe to call more than once.
 */
export function installPublisherFake(): boolean {
    if (installed) return true;
    if (typeof window === 'undefined') return false;
    const scenario = scenarioFromUrl();
    const fake = fakeShellFor(scenario);
    if (!scenario || !fake) return false;
    // Never shadow a real shell.
    if ((window as unknown as TauriWindow).__TAURI_INTERNALS__) return false;

    // Parameters other harness fakes read (`backup=stale`), unless the
    // URL already says otherwise. Those fakes read `location.search`
    // themselves, so the page is reloaded once with them added — a
    // `location.replace`, which adds no history entry (only
    // lib/backStack.ts may touch history; backStack.test.ts holds that).
    if (fake.params) {
        try {
            const url = new URL(window.location.href);
            let changed = false;
            for (const [k, v] of Object.entries(fake.params)) {
                if (!url.searchParams.has(k)) {
                    url.searchParams.set(k, v);
                    changed = true;
                }
            }
            if (changed) {
                window.location.replace(url.toString());
                return false;
            }
        } catch {
            /* ignore */
        }
    }

    const handle = makeHandler(fake);
    mockWindows('main');
    mockIPC(
        (cmd, args) => {
            const r = handle(cmd, args as Args);
            if (r === undefined) {
                return Promise.reject(`harness: the fake shell has no "${cmd}"`);
            }
            return r;
        },
        { shouldMockEvents: true },
    );
    guardFetch();
    fakeClipboard();
    if (fake.android) pretendAndroid();
    patchImports(fake);
    installed = true;
    void runDrive(scenario, fake);
    return true;
}

/** The harness engine answers every import "imported". A scenario that
 *  shows the trust question or a refusal swaps in the verdict the real
 *  importer gives, on the harness contract only. */
function patchImports(fake: FakeShell) {
    if (!fake.importVerdict) return;
    if (!(activeContract instanceof HarnessContract)) return;
    const c = activeContract as HarnessContract;
    const answer = async () => verdictJson(fake.importVerdict);
    c.importSbpBytes = answer;
    c.importSbp = answer;
}

/** Report an Android user agent, so the page offers what a phone has
 *  (the share sheet). */
function pretendAndroid() {
    try {
        const ua = navigator.userAgent;
        Object.defineProperty(navigator, 'userAgent', {
            configurable: true,
            get: () => (/Android/i.test(ua) ? ua : `${ua} (Linux; Android 10)`),
        });
    } catch {
        /* ignore */
    }
}

/** A headless page may not write the clipboard; a phone can. Copying
 *  succeeds (and goes nowhere) so the screen after "Copy" is the real
 *  one. */
function fakeClipboard() {
    try {
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: { writeText: async () => undefined, readText: async () => '' },
        });
    } catch {
        /* leave the real one */
    }
}

/** While the fake runs, nothing may leave this machine. */
function guardFetch() {
    const real = window.fetch?.bind(window);
    if (!real) return;
    window.fetch = (input: RequestInfo | URL, init?: RequestInit) => {
        try {
            const url = new URL(
                typeof input === 'string' ? input : input instanceof URL ? input.href : input.url,
                window.location.href,
            );
            if (url.origin !== window.location.origin) {
                return Promise.reject(new TypeError(`harness: offline (${url.origin})`));
            }
        } catch {
            /* let the real fetch report it */
        }
        return real(input, init);
    };
}
