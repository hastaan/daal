import { useEffect, useMemo, useState } from 'react';
import { applyDir, detectLocale, setLocalePref, translate, type Locale } from './lib/i18n';
import { useContract } from './contract/ContractProvider';
import { Prefs } from './lib/prefs';
import { isHarnessActive } from './harness/scenarios';
import { isTauriRuntime } from './backends';
import ShellRouter from './shell/ShellRouter';
import Onboarding from './onboarding/Onboarding';
import { Badge } from './design/primitives';
import { versionWithCommit } from './lib/buildInfo';
import { isVersionMismatch } from './lib/engineStart';
import { isAndroid } from './lib/bridge';

export default function App() {
    const contract = useContract();
    const [locale, setLocale] = useState<Locale>('en');
    const [engineHealthy, setEngineHealthy] = useState(true);
    const [engineVersion, setEngineVersion] = useState('');
    const [versionMismatch, setVersionMismatch] = useState(false);
    // The engine-only effects below run only with a real engine. In the
    // harness or in a plain dev browser they are skipped.
    //
    // There is no PIN screen (decision 22, VAULT-shell): nothing could
    // turn the lock on, and unlocking protected nothing. The app has no
    // lock of its own, and the consent text says so.
    const engineLive = isTauriRuntime() && !isHarnessActive();
    const [onboardingDone, setOnboardingDone] = useState<boolean>(() => {
        // Harness / plain-browser dev mode jumps straight to the shell
        // so screens are visible without going through onboarding —
        // EXCEPT when the scenario explicitly targets an onboarding step.
        if (isHarnessActive()) {
            try {
                const params = new URLSearchParams(window.location.search);
                const scenario = params.get('harness') ?? '';
                if (scenario.startsWith('onboarding-')) return false;
            } catch { /* ignore */ }
            return true;
        }
        if (!isTauriRuntime()) return true;
        return Prefs.onboardingCompleted();
    });

    useEffect(() => {
        const detected = detectLocale();
        setLocale(detected);
        applyDir(detected);
    }, []);

    useEffect(() => {
        if (!engineLive) return; // harness or plain-browser dev: skip
        let cancelled = false;
        contract.versionInfo()
            .then((v) => {
                if (cancelled) return;
                setEngineVersion(v.engineVersion);
                // Keep this prefix in lockstep with REQUIRED_VERSION_PREFIX
                // in client-shell/tauri/daal-desktop-core/src/engine.rs and
                // the engine_version pin in core/abi/abi.go.
                if (isVersionMismatch(v.engineVersion)) {
                    setVersionMismatch(true);
                }
            })
            .catch(() => setVersionMismatch(true));
        return () => {
            cancelled = true;
        };
    }, [contract, engineLive]);

    useEffect(() => {
        if (!engineLive) return;
        const id = setInterval(async () => {
            try {
                const ok = await contract.heartbeatTick();
                setEngineHealthy(ok);
            } catch {
                setEngineHealthy(false);
            }
        }, 2000);
        return () => clearInterval(id);
    }, [contract, engineLive]);

    // Desktop: the tray and the shell's own messages speak the page's
    // language, at start and on each change (desktop packaging spec D15).
    useEffect(() => {
        if (!engineLive) return;
        contract.setShellLocale(locale).catch(() => { /* an older shell */ });
    }, [contract, engineLive, locale]);

    // Lifecycle event emitter — wake/sleep + memory pressure hints.
    // Not on the desktop (M1.7): there a hidden window is Daal living in
    // the tray, not a phone going to sleep, and the hint is diagnostics
    // only.
    useEffect(() => {
        if (!engineLive || !isAndroid()) return;
        const onVisibility = () => {
            const token = document.hidden ? 'will_sleep' : 'did_wake';
            contract.lifecycleEvent(token).catch(() => {});
        };
        document.addEventListener('visibilitychange', onVisibility);
        return () => document.removeEventListener('visibilitychange', onVisibility);
    }, [contract, engineLive]);

    // Device Custody B6 — lock-on-background for session-passphrase
    // devices. We only attach the listener if custody is currently
    // session-passphrase (the only level where `lock()` is more
    // than a no-op). The OS-keystore and hardware paths re-fetch
    // the DWK per call, so a forced lock there gains nothing and
    // would spam the audit log.
    useEffect(() => {
        if (!engineLive) return;
        let cancelled = false;
        let cleanup: (() => void) | null = null;
        (async () => {
            try {
                const { DeviceCustody } = await import('./recipient/recipientCommands');
                const lvl = await DeviceCustody.level();
                if (cancelled || lvl !== 'session_passphrase') return;
                const onHide = () => {
                    if (!document.hidden) return;
                    DeviceCustody.lock().catch(() => { /* best-effort */ });
                };
                document.addEventListener('visibilitychange', onHide);
                cleanup = () => document.removeEventListener('visibilitychange', onHide);
            } catch {
                /* custody not available — harness or pre-init */
            }
        })();
        return () => {
            cancelled = true;
            if (cleanup) cleanup();
        };
    }, [engineLive]);

    // NOTE-3, LAD-5: the update notes' pass for the whole app, from the
    // start and every 10 minutes while it is open, not only when the
    // Relays page opens. It does nothing on a phone with no relay.
    useEffect(() => {
        if (!engineLive) return;
        let stop: (() => void) | null = null;
        let cancelled = false;
        import('./publisher/addons/wizardAddons')
            .then((m) => {
                if (!cancelled) stop = m.startNotesPass();
            })
            .catch(() => {});
        return () => {
            cancelled = true;
            if (stop) stop();
        };
    }, [engineLive]);

    // Network change emitter — basic browser online/offline as a
    // best-effort signal, with no kind and no identity. On Android the
    // VPN service reports the real fact while it runs, and the backend
    // then keeps this poor one to itself (lib/networkFacts.ts); it
    // still serves desktop, and Android while the service is down.
    useEffect(() => {
        if (!engineLive) return;
        const fire = (kind: string) => () =>
            contract.networkChanged(kind, '', '').catch(() => {});
        const on = fire('unknown');
        const off = fire('unknown');
        window.addEventListener('online', on);
        window.addEventListener('offline', off);
        return () => {
            window.removeEventListener('online', on);
            window.removeEventListener('offline', off);
        };
    }, [contract, engineLive]);

    const t = useMemo(() => (k: string) => translate(locale, k), [locale]);

    const handleLocaleChange = (next: Locale) => {
        setLocale(next);
        applyDir(next);
        // Persist the choice; effectiveLocale() reads it back on the
        // next launch. Without this the selection is lost on restart.
        setLocalePref(next);
    };

    if (versionMismatch) {
        // Engine version mismatch is a full-screen blocker per the
        // brief's hard-state inventory.
        return (
            <div
                style={{
                    height: '100%',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    background: 'var(--bg)',
                    color: 'var(--fg)',
                    padding: 32,
                    textAlign: 'center',
                }}
            >
                <div>
                    <div style={{ marginBlockEnd: 14 }}>
                        <Badge tone="bad">{t('common.error')}</Badge>
                    </div>
                    <h1 style={{ fontFamily: 'var(--font-display)', fontSize: 28, fontWeight: 500, maxWidth: 560 }}>
                        {t('engine.mismatch')}
                    </h1>
                    <p dir="ltr" style={{ color: 'var(--muted)', fontFamily: 'var(--font-mono)', fontSize: 13 }}>
                        {engineVersion || '?'}
                    </p>
                </div>
            </div>
        );
    }

    if (!onboardingDone) {
        return (
            <Onboarding
                locale={locale}
                onLocaleChange={handleLocaleChange}
                onComplete={() => {
                    Prefs.setOnboardingCompleted(true);
                    setOnboardingDone(true);
                }}
                t={t}
            />
        );
    }

    return (
        <ShellRouter
            locale={locale}
            onLocaleChange={handleLocaleChange}
            engineHealthy={engineHealthy}
            appVersion={APP_VERSION}
            t={t}
        />
    );
}

// Injected by Vite at build time from the repo-root VERSION file
// (see vite.config.ts `define: { __APP_VERSION__ }`), with the build's
// short commit id after it when the config defines `__APP_COMMIT__`
// (lib/buildInfo.ts). Read with typeof: a config without it leaves the
// name undefined, which must not stop the app.
declare const __APP_VERSION__: string;
declare const __APP_COMMIT__: string | undefined;
const APP_VERSION = versionWithCommit(
    __APP_VERSION__,
    typeof __APP_COMMIT__ === 'undefined' ? '' : __APP_COMMIT__,
);
