// The VPN permission step's codes (DaalPlatformPlugin.vpnStart,
// vpn/ConsentVerdict.kt), as a failed connect carries them.
import { describe, expect, it } from 'vitest';
import enJson from '../i18n/d2/d2-extra.en.json';
import faJson from '../i18n/d2/d2-extra.fa.json';
import { VPN_SETTINGS_KEY, vpnConsentKey, vpnConsentRefusal } from './vpnConsent';

const en = enJson as Record<string, string>;
const fa = faJson as Record<string, string>;

describe('vpnConsentRefusal', () => {
    it('reads the code however the host wraps it', () => {
        expect(vpnConsentRefusal('daal-platform mobile plugin: consent_blocked_other_vpn')).toBe('blocked');
        expect(vpnConsentRefusal('[x] - consent_denied')).toBe('denied');
        expect(vpnConsentRefusal(new Error('consent_denied'))).toBe('denied');
        expect(vpnConsentRefusal({ message: 'consent_blocked_other_vpn' })).toBe('blocked');
    });

    it('anything else is not a refusal (and a desktop never has one)', () => {
        for (const e of [undefined, null, '', 'VPN consent denied', 'engine call returned -1', 'xconsent_denied', 'consent_blocked', 'not mocked']) {
            expect(vpnConsentRefusal(e), String(e)).toBeUndefined();
        }
    });

    it('each refusal has its line, and the settings button its label, in English and Persian', () => {
        for (const k of [vpnConsentKey('blocked'), vpnConsentKey('denied'), VPN_SETTINGS_KEY]) {
            expect(en[k], k).toBeTruthy();
            expect(fa[k], k).toBeTruthy();
        }
        expect(vpnConsentKey('blocked')).not.toBe(vpnConsentKey('denied'));
        // No gesture narration in the Persian (docs/style/farsi.md).
        for (const k of [vpnConsentKey('blocked'), vpnConsentKey('denied'), VPN_SETTINGS_KEY]) expect(fa[k]).not.toMatch(/بزنید/);
    });
});
