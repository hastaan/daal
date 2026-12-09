// failureText — why something failed, in words a person can act on.
//
// Publisher commands reject with a Rust/Go error string. Showing that
// string as the message is how "context deadline exceeded" ends up in
// front of someone who wanted to send their mother a file. So the raw
// text is never the sentence: it is classified into one of a few plain
// explanations, and kept alongside as `detail` for the "Details"
// disclosure — still one tap away, because it is the only thing a
// maintainer can work from.

import { isolate } from '../lib/format';
import { mirrorNextKey } from './rotationWarnings';
import { classifyPublisherError } from './wizardCommands';

export interface Failure {
    /** Plain words, already translated. */
    message: string;
    /** The untouched error text. Empty when there was none. */
    detail: string;
}

export function rawErrorText(e: unknown): string {
    if (typeof e === 'string') return e;
    if (e instanceof Error) return e.message;
    if (e == null) return '';
    try {
        return String(e);
    } catch {
        return '';
    }
}

/** True when the round-trip died before it reached the relay. */
export function looksUnreachable(msg: string): boolean {
    return /(context deadline exceeded|connection refused|i\/o timeout|no route to host|network is unreachable|timed out)/i.test(
        msg,
    );
}

/** Which plain explanation applies. Exported for the tests. */
export function failureKey(e: unknown): string {
    const raw = rawErrorText(e);
    switch (classifyPublisherError(e)) {
        case 'E_HELPER_IP_MISSING':
        case 'E_HELPER_IP_STALE':
            return 'pub.helper_ip.stale';
        case 'E_RELAY_TOO_OLD':
            return 'pub.rotate.too_old';
        case 'E_RELAY_KEYS_CHANGED':
            return 'pub.relay_keys_changed';
        case 'E_CUSTODY_LOCKED':
        case 'E_CUSTODY_WRONG_PASS':
        case 'E_CUSTODY_BACKEND':
        case 'E_LEGACY_PIN_REQUIRED':
        case 'E_SECRET_MISSING':
            return 'pub.fail.locked';
        case 'E_SETUP_RUNNING':
            return 'pub.fail.setup_running';
        case 'E_SERVER_EXISTS':
            return 'pub.fail.server_exists';
        case 'E_NOT_SUPPORTED':
            return 'pub.fail.not_supported';
        case 'E_RELAY_UNREACHABLE':
            return 'pub.fail.unreachable';
        case 'E_FILE_MISSING':
            return 'pub.fail.file_missing';
        case 'E_DEPLOY_TOO_OLD':
            return 'pub.fail.deploy_too_old';
        case 'E_RESTORE_UNANSWERED':
            return 'pub.fail.restore_unanswered';
        case 'E_RESTORE_NOT_ASKED':
        case 'E_RESTORE_ALREADY_ANSWERED':
            return 'pub.fail.restore_answered';
        case 'E_RELAY_USER_IN_LIST':
            return 'pub.fail.relay_user_in_list';
        case 'E_RELAY_USER_INVALID':
            return 'pub.fail.relay_user_invalid';
        case 'E_RESTORE_UNFINISHED':
            // A restore committed and must finish before anything else.
            return 'pub.backup.err.unfinished';
        // A failed rotation: the first line says what stands. The rest
        // of the message is built by rotationFailureKeys.
        case 'E_ADDRESS_MOVE_UNDONE':
            return 'pub.rotate.undone';
        case 'E_ROTATION_NOT_RECORDED':
            return rotationFailureKeys(raw)[0].key;
        // Kept old addresses (design-2G): each refused, nothing changed.
        case 'E_ADDRESS_IS_KEPT':
            return 'pub.danger.address.field.fip_kept';
        case 'E_RELAY_ADDRESSES_FULL':
            return 'pub.rotate.addresses_full';
        case 'E_ADDRESS_STILL_NEEDED':
            return 'pub.relays.kept.still_needed';
        default:
            break;
    }
    if (looksUnreachable(raw)) return 'pub.fail.unreachable';
    return 'pub.fail.generic';
}

/** One line of a failed rotation's message: a key, and the values of
 *  its placeholders ({address}, {id}) when it has any. */
export interface FailureLine {
    key: string;
    vars?: Record<string, string>;
}

/** The words after `E_ADDRESS_MOVE_UNDONE: `, '' for `-` or when the
 *  tail does not have them (commands.rs `address_move_undone`). The
 *  third, the id of a new address that could not be given back, is new
 *  in this build: `leaked` is null when an older app sent two words. */
function undoneWords(raw: string): { cause: string; reason: string; leaked: string | null } {
    // No word has a colon, so the first word of the cause's own text
    // after an older two-word tail is never read as the id.
    const m = /^E_ADDRESS_MOVE_UNDONE: ([^\s:]+) ([^\s:]+)(?: ([^\s:]+))?:/.exec(raw);
    const word = (s: string | undefined) => (s && s !== '-' ? s : '');
    return { cause: word(m?.[1]), reason: word(m?.[2]), leaked: m?.[3] === undefined ? null : word(m[3]) };
}

/** The next step after an undone address move, from its cause and reason
 *  word (shapes.md §1d). Empty when there is none to say. */
function undoneNext(cause: string, reason: string): FailureLine[] {
    if (cause === 'over_budget') return [{ key: 'pub.rotate.undone.over_budget' }];
    // Nothing better is known: the inner error was not coded. Details
    // carries its words.
    if (cause === 'error') return [];
    // A publish that failed on this phone's key store: the sentence of
    // that code, as when the code arrives alone.
    if (cause === 'mirrors_blocked' && /^e_[a-z_]+$/.test(reason)) {
        return [{ key: failureKey(`${reason.toUpperCase()}: `) }];
    }
    if (cause === 'mirrors_short' || cause === 'mirrors_blocked' || cause === 'mirrors_skipped') {
        const k = mirrorNextKey(cause, reason);
        // A reason word this build does not know: as before this code
        // existed, "try again, or send Details".
        if (!k) return [{ key: 'pub.fail.generic' }];
        // sign_failed: the publish itself failed, and its own code (a
        // locked key store, a missing key) rides only in Details, so
        // "try later" may be the wrong step. "Try again, or send
        // Details" is true either way. "Daal tries again" is never said:
        // nothing moves the address again by itself.
        if (k === 'pub.rotate.next.retry') return [{ key: 'pub.fail.generic' }];
        return [{ key: k }, { key: 'pub.rotate.undone.then_again' }];
    }
    // The inner error's own code, said as it is said when it arrives
    // alone (for E_CUSTODY_LOCKED the unlock sentence). An unknown code,
    // or an unknown word, falls back to the generic sentence.
    if (/^E_[A-Z_]+$/.test(cause)) {
        const key = failureKey(`${cause}: `);
        // The helper-address sentence names no step, and the repair card
        // opens only on the outer code: say to try again.
        if (key === 'pub.helper_ip.stale') return [{ key }, { key: 'pub.rotate.undone.retry' }];
        return [{ key }];
    }
    return [{ key: 'pub.fail.generic' }];
}

/** The rungs that build a new server (new keys, new address). */
const REBUILD_LEVELS = new Set(['L1', 'L2', 'L4', 'L5', 'L6']);

/** The words after `E_ROTATION_NOT_RECORDED: `: the rung, then the
 *  previous floating IP's id and address of an L3, then what went out
 *  (the note's outcome and the mirrors' word), '' for `-`
 *  (commands.rs `rotation_not_recorded`). An older app sends only the
 *  first three: `facts` is false then. */
function notRecordedWords(raw: string): {
    level: string;
    fip: string;
    address: string;
    facts: boolean;
    note: string;
    mirrors: string;
} {
    // \S+ for the address: an IPv6 address has colons but no space. No
    // other word has a colon, so a sentence after an older three-word
    // tail is never read as the two new words.
    const m = /^E_ROTATION_NOT_RECORDED: ([^\s:]+) ([^\s:]+) (\S+)(?: ([^\s:]+) ([^\s:]+))?:/.exec(raw);
    const word = (s: string | undefined) => (s && s !== '-' ? s : '');
    return {
        level: word(m?.[1]),
        fip: word(m?.[2]),
        address: word(m?.[3]),
        facts: m?.[4] !== undefined,
        note: word(m?.[4]),
        mirrors: word(m?.[5]),
    };
}

/**
 * The lines of a failed rotation, for the two codes of
 * `wizard_rotate_execute` (shapes.md §1d); empty for any other error.
 *
 * E_ADDRESS_MOVE_UNDONE: an L3 failed after its new address landed and
 * was put back before anything naming the new address could leave the
 * phone. First what stands (the address did not change, so people
 * connect as before), then the next step from the cause.
 *
 * E_ROTATION_NOT_RECORDED: the rotation failed after its update was
 * published, so it stands. The wizard sets this code only once the
 * publish ran, but it does not say whether the GitHub note was written
 * or the refresh addresses took it (a note that could not be written
 * on a relay with no refresh address still ends here). So the screen
 * says people may or may not have been told, never that they were. After
 * a rebuild, being told does not help: it says every file must be renewed.
 */
export function rotationFailureKeys(raw: string): FailureLine[] {
    if (raw.startsWith('E_ADDRESS_MOVE_UNDONE')) {
        const { cause, reason, leaked } = undoneWords(raw);
        const head: FailureLine[] = [{ key: 'pub.rotate.undone' }, ...undoneNext(cause, reason)];
        // This build names the new address that could not be given back
        // (UNDO-LEAKED), or `-` when it was given back: no check then.
        if (leaked !== null) {
            return leaked ? [...head, { key: 'pub.rotate.undone.leaked', vars: { id: leaked } }] : head;
        }
        // An older app: when the give-back of the new address failed, it
        // still sent this code with the same cause words, and only
        // Details said that address is still reserved and billing
        // (wave-1c handoff item 1). Each blind retry would reserve one
        // more. So every such message ends with the check.
        return [...head, { key: 'pub.rotate.undone.check' }];
    }
    if (raw.startsWith('E_ROTATION_NOT_RECORDED')) {
        const { level, fip, address, facts, note, mirrors } = notRecordedWords(raw);
        // A rebuild rung: the server and its keys are new, so every file
        // handed out has stopped working whether or not anyone was told
        // (lead decision M5). Only RelayRebuild sends these.
        if (REBUILD_LEVELS.has(level)) {
            return [{ key: 'pub.rotate.not_recorded.other' }, { key: 'pub.renew.after_rebuild' }];
        }
        if (level !== 'L3') {
            return [{ key: 'pub.rotate.not_recorded.other' }, { key: 'pub.rotate.not_recorded.people' }];
        }
        if (facts) {
            // This build says what went out (NOT-RECORDED-FACTS), and a
            // previous floating address is kept on the relay's card.
            const prior: FailureLine[] = fip
                ? [{ key: 'pub.rotate.not_recorded.prior_kept', vars: { address: address || '…', id: fip } }]
                : address
                  ? [{ key: 'pub.rotate.not_recorded.prior_own', vars: { address } }]
                  : [];
            if (note === 'not_tried') return [{ key: 'pub.rotate.not_recorded.unfinished' }, ...prior];
            let told = 'pub.rotate.not_recorded.not_told';
            if (note === 'written' || mirrors === 'mirrors_ok') told = 'pub.rotate.not_recorded.told';
            // A refresh address was sent the update and gave no answer:
            // it may hold it (review G-8), so "not told" would be false.
            else if (note === 'unconfirmed' || mirrors === 'mirrors_unconfirmed') told = 'pub.rotate.not_recorded.people';
            else if (mirrors === 'mirrors_short') told = 'pub.rotate.warn.mirrors_short';
            return [{ key: 'pub.rotate.not_recorded.l3' }, { key: told }, ...prior];
        }
        const lines: FailureLine[] = [{ key: 'pub.rotate.not_recorded.l3' }, { key: 'pub.rotate.not_recorded.people' }];
        // The release of the previous address runs only after the history
        // row, so it never ran: a floating IP is still reserved and
        // billing; the server's own address cannot be released and
        // still answers.
        if (fip) lines.push({ key: 'pub.rotate.not_recorded.prior_fip', vars: { address: address || '…', id: fip } });
        else if (address) lines.push({ key: 'pub.rotate.not_recorded.prior_own', vars: { address } });
        return lines;
    }
    return [];
}

export function explainFailure(t: (k: string) => string, e: unknown): Failure {
    const raw = rawErrorText(e);
    const code = classifyPublisherError(e);
    if (code === 'E_ADDRESS_MOVE_UNDONE' || code === 'E_ROTATION_NOT_RECORDED') {
        const message = rotationFailureKeys(raw)
            // Isolated: an id or address dropped into a Persian line keeps
            // its own order, so it can be copied into the control panel.
            .map((l) => Object.entries(l.vars ?? {}).reduce((s, [k, v]) => s.replace(`{${k}}`, isolate(v)), t(l.key)))
            .join('\n');
        return { message, detail: raw };
    }
    return { message: t(failureKey(e)), detail: raw };
}

/** The same thing as one block of text, for the places that hold an
 *  error in a single string and render it `pre-line`: the explanation,
 *  a blank line, then the relay's own words. */
export function failureBlock(t: (k: string) => string, e: unknown): string {
    const f = explainFailure(t, e);
    return f.detail ? `${f.message}\n\n${f.detail}` : f.message;
}
