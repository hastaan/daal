// vpnConsent — why Android's VPN permission step did not give Daal the
// VPN, from the code the platform plugin rejects with
// (DaalPlatformPlugin.vpnStart, vpn/ConsentVerdict.kt).
//
// Field finding 2026-12-15 (Iran): another app (Psiphon) was the phone's
// "Always-on VPN". Android closed its permission screen unseen, and both
// connect surfaces said only "something went wrong". Now each says why,
// in one line, with the way out:
//
//   'blocked'  another VPN app is set to always on: a button opens
//              Android's VPN settings, where it is switched off;
//   'denied'   the person did not allow it: try again and allow it.
//
// The codes exist only on Android; on a desktop nothing ever matches and
// every page behaves as before. The raw text stays under Details.
import { errorText } from './errorText';

export type VpnConsentRefusal = 'blocked' | 'denied';

const CODE = /\bconsent_(blocked_other_vpn|denied)\b/;

/** The refusal a failed connect carries, or undefined for any other
 *  failure (and always on a desktop). */
export function vpnConsentRefusal(e: unknown): VpnConsentRefusal | undefined {
    if (e === undefined || e === null) return undefined;
    const m = CODE.exec(errorText(e));
    if (!m) return undefined;
    return m[1] === 'denied' ? 'denied' : 'blocked';
}

/** i18n key of the one line that says why. */
export function vpnConsentKey(r: VpnConsentRefusal): string {
    return r === 'blocked' ? 'vpn.consent.other_vpn' : 'vpn.consent.denied';
}

/** i18n key of the button beside the line ('blocked' only: Android's
 *  VPN settings). */
export const VPN_SETTINGS_KEY = 'vpn.consent.settings';
