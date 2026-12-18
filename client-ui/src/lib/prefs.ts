// prefs.ts — platform-side preferences for D-2 onboarding & UI flags.
//
// We deliberately keep these out of the engine (per onboarding-spec
// §Persistence). For now the dev shell uses localStorage; a future
// Tauri command surface (`set_pref` / `get_pref`) can be wired in
// without changing call sites.

const NS = 'daal.d2.';

export type Lane = 'recipient' | 'publisher' | 'unsure';

export const Prefs = {
    onboardingCompleted(): boolean {
        return localStorage.getItem(NS + 'onboarding.completed') === '1';
    },
    setOnboardingCompleted(v: boolean): void {
        localStorage.setItem(NS + 'onboarding.completed', v ? '1' : '0');
    },
    lane(): Lane | null {
        const v = localStorage.getItem(NS + 'onboarding.lane');
        return (v === 'recipient' || v === 'publisher' || v === 'unsure') ? v : null;
    },
    setLane(v: Lane): void {
        localStorage.setItem(NS + 'onboarding.lane', v);
    },
    /** Where the app opens once, right after the first-run screens
     *  (a person who said they want to help others lands on Publisher). */
    setFirstSection(v: 'publisher'): void {
        localStorage.setItem(NS + 'onboarding.first_section', v);
    },
    /** Reads that once and forgets it. */
    takeFirstSection(): 'publisher' | null {
        const v = localStorage.getItem(NS + 'onboarding.first_section');
        if (v != null) localStorage.removeItem(NS + 'onboarding.first_section');
        return v === 'publisher' ? 'publisher' : null;
    },
    /** Panic wipe (lib/localTraces.ts): forget the answer to "Who is
     *  this for?" and the Publisher tab it turned on. A computer that
     *  shows a Publisher tab after an erase says it ran relays. */
    forgetLane(): void {
        for (const k of ['onboarding.lane', 'onboarding.first_section', 'publisher.enabled']) {
            try { localStorage.removeItem(NS + k); } catch { /* storage unavailable */ }
        }
    },
    publisherEnabled(): boolean {
        return localStorage.getItem(NS + 'publisher.enabled') === '1';
    },
    setPublisherEnabled(v: boolean): void {
        localStorage.setItem(NS + 'publisher.enabled', v ? '1' : '0');
    },
    deepLinkBuffer(): string | null {
        return localStorage.getItem(NS + 'deeplink.buffer');
    },
    setDeepLinkBuffer(url: string | null): void {
        if (url == null) localStorage.removeItem(NS + 'deeplink.buffer');
        else localStorage.setItem(NS + 'deeplink.buffer', url);
    },
    theme(): 'system' | 'light' | 'dark' {
        const v = localStorage.getItem(NS + 'theme');
        return (v === 'light' || v === 'dark') ? v : 'system';
    },
    setTheme(v: 'system' | 'light' | 'dark'): void {
        localStorage.setItem(NS + 'theme', v);
    },
};
