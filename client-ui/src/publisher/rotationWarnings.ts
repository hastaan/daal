// rotationWarnings — the warnings of an address move or a rebuild, in the
// reader's language (lead decision L7).
//
// The wizard sends each warning three ways at once: its English text, a
// stable code, and a reason word (build/finish/wave-1b/shapes.md §1a).
// The screen shows a code it knows as a sentence of its own, with the
// next step the reason word names, and shows anything else as the
// wizard's text, raw and left to right. It never parses the text.

import { isolate } from '../lib/format';
import type { RotateExecuteOutput } from './wizardCommands';

/** One line of the warnings block. */
export interface WarningLine {
    /** The code, '' when the wizard gave none. */
    code: string;
    /** The sentence (translated), or the wizard's raw text. */
    text: string;
    /** True when `text` is the wizard's own words (show it left to right). */
    raw: boolean;
    /** The next step, translated, when the reason names one. */
    next?: string;
}

/** Codes this build has a sentence for (shapes.md §1a). */
export const KNOWN_WARNING_CODES: readonly string[] = [
    'note_not_signed',
    'note_not_written',
    'note_write_unconfirmed',
    'mirrors_short',
    'mirrors_blocked',
    'mirrors_skipped',
    'prior_address_not_released',
    'prior_address_release_not_staged',
    'fip_other_provider',
    'fip_not_attached',
    'fip_other_location',
    'standby_other_provider',
    'standby_not_attached',
    'standby_other_location',
    'mgmt_key_not_recorded',
];

/** Codes whose reason is a provider's id for an address (not the address
 *  itself): it goes into the sentence as {id}. */
const ID_CODES = new Set([
    'prior_address_not_released',
    'prior_address_release_not_staged',
    'fip_other_provider',
    'fip_not_attached',
    'fip_other_location',
    'standby_other_provider',
    'standby_not_attached',
    'standby_other_location',
]);

/** The GitHub write's words that a new key fixes. */
const GITHUB_KEY_WORDS = new Set(['invalid_token', 'missing_permission', 'repo_unseen', 'other_account']);
/** The GitHub write's words about the repository itself. */
const GITHUB_REPO_WORDS = new Set(['repo_private', 'repo_archived', 'repo_not_ours']);

/** The mirror warnings: the refresh addresses did not all take the note. */
export const MIRROR_WARNING_CODES: readonly string[] = ['mirrors_short', 'mirrors_blocked', 'mirrors_skipped'];

/** The next step for a note warning's reason word, or undefined when the
 *  word names none the screen can say truly. */
/** The step for a publish that failed on this phone's own key store
 *  (BLOCKED-REASON-WORD): the reason word is the lower-case code. A
 *  missing secret here is the relay's own key, so the "refresh address
 *  key" sentence would be false: say the locked-key sentence instead. */
export function keyStoreNextKey(reason: string): string | undefined {
    switch (reason) {
        case 'e_custody_locked':
        case 'e_custody_backend':
        case 'e_custody_wrong_pass':
        case 'e_legacy_pin_required':
            return 'pub.rotate.next.e_custody_locked';
        case 'e_secret_missing':
            return 'pub.fail.locked';
        default:
            return undefined;
    }
}

function noteNext(t: (k: string) => string, code: string, reason: string): string | undefined {
    if (reason === 'helper_too_old') return t('pub.addons.err.E_DEPLOY_TOO_OLD');
    if (code === 'note_not_signed') {
        const k = keyStoreNextKey(reason);
        if (k) return t(k);
    }
    if (reason === 'pack_missing') return t('pub.addons.gittag.pack_missing');
    if (reason === 'pack_too_big') return t('pub.addons.gittag.next.pack_too_big');
    if (code === 'note_not_written') {
        if (GITHUB_KEY_WORDS.has(reason)) return t('pub.addons.err.E_GITTAG_REFUSED');
        if (GITHUB_REPO_WORDS.has(reason)) return t(`pub.addons.gittag.err.${reason}`);
        if (reason === 'e_github_no_account') return t('pub.addons.err.E_GITHUB_NO_ACCOUNT');
        // Not on, or a filler reason with no step of its own: the
        // GitHub row says the rest.
        if (reason === 'not_on' || reason === 'no_signed_pack' || reason === 'signed_pack_changed' || reason === 'pack_expired') {
            return undefined;
        }
    }
    if (code === 'note_not_signed' && (reason === 'signed_pack_changed' || reason === 'no_signed_pack')) return undefined;
    // Every other word is retried by the app-open pass (shapes.md §4).
    return t('pub.rotate.next.retry');
}

/** The key of the next step for a mirror warning's code and reason word,
 *  or undefined when the word names none. Also read by failureText for an
 *  address move that was undone for the same cause (shapes.md §1d). */
export function mirrorNextKey(code: string, reason: string): string | undefined {
    if (code === 'mirrors_short') {
        if (reason === 'e_secret_missing') return 'pub.rotate.next.e_secret_missing';
        if (reason === 'e_custody_locked') return 'pub.rotate.next.e_custody_locked';
        return 'pub.rotate.next.mirrors_short';
    }
    // The upload could not run for want of a download address or of a
    // second company: the same step under both codes (shapes.md §1a).
    if (code === 'mirrors_skipped' || code === 'mirrors_blocked') {
        if (reason === 'no_pack_url') return 'pub.fresh.skipped.no_pack_url';
        if (reason === 'too_few_providers') return 'pub.fresh.skipped.too_few_providers';
    }
    if (code === 'mirrors_blocked') {
        // The publish's blocked word, read as for note_not_signed.
        if (reason === 'pack_too_big') return 'pub.addons.gittag.next.pack_too_big';
        if (reason === 'helper_too_old') return 'pub.addons.err.E_DEPLOY_TOO_OLD';
        if (reason === 'sign_failed') return 'pub.rotate.next.retry';
        const k = keyStoreNextKey(reason);
        if (k) return k;
    }
    return undefined;
}

function mirrorNext(t: (k: string) => string, code: string, reason: string): string | undefined {
    const k = mirrorNextKey(code, reason);
    return k ? t(k) : undefined;
}

/** The lines of a rotation's warnings block, in the wizard's order. */
export function rotationWarningLines(
    t: (k: string) => string,
    out: Pick<RotateExecuteOutput, 'warnings' | 'warning_codes' | 'warning_reasons'>,
): WarningLine[] {
    const texts = out.warnings ?? [];
    const codes = out.warning_codes ?? [];
    const reasons = out.warning_reasons ?? [];
    return texts.map((raw, i) => {
        const code = String(codes[i] ?? '');
        const reason = String(reasons[i] ?? '');
        if (!KNOWN_WARNING_CODES.includes(code)) return { code, text: raw, raw: true };
        let text = t(`pub.rotate.warn.${code}`);
        // Isolated, so the id keeps its order inside a Persian line: the
        // person copies it into the control panel.
        if (ID_CODES.has(code)) text = text.replace('{id}', reason ? isolate(reason) : '…');
        let next: string | undefined;
        if (code.startsWith('note_')) next = noteNext(t, code, reason);
        else if (code.startsWith('mirrors_')) next = mirrorNext(t, code, reason);
        return next ? { code, text, raw: false, next } : { code, text, raw: false };
    });
}

/** Did the refresh addresses fall short in this rotation? */
export function mirrorsFellShort(out: Pick<RotateExecuteOutput, 'warning_codes'>): boolean {
    return (out.warning_codes ?? []).some((c) => MIRROR_WARNING_CODES.includes(c));
}
