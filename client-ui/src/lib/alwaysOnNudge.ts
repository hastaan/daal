// "Keep Daal on after a restart" — the Home nudge toward Android's
// Always-on VPN (F17-D).
//
// After an Android kill (a WebView update, a reboot, a phone that put
// Daal to sleep) the system restarts the VPN only for the Always-on
// app; Daal's own watchdog job is the fallback and may be refused. So
// Home asks once, while connected on Android, and only when the VPN
// service says Daal is not the Always-on VPN (`vpn_status.always_on`,
// Android 10 and later; absent below that and then asked too, since
// the setting exists there as well). "Turn on" opens the system's VPN
// settings; "Not now" and "Turn on" both end the nudge for good on
// this phone (localStorage, with a module variable behind it for a
// webview that has no storage, like lib/storeNotice.ts).

const KEY = 'daal.d2.always_on_nudge.done';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

let doneInMemory = false;

function defaultStore(): Store | undefined {
    try {
        return typeof localStorage === 'undefined' ? undefined : localStorage;
    } catch {
        return undefined;
    }
}

/** `vpn_status.always_on`: a boolean, or undefined when the service did
 *  not say (older Android, desktop, the service not running, an older
 *  plugin). */
export function parseAlwaysOn(vpnStatus: unknown): boolean | undefined {
    const v = (vpnStatus as Record<string, unknown> | null | undefined)?.always_on;
    return typeof v === 'boolean' ? v : undefined;
}

/** Whether Home shows the nudge. */
export function alwaysOnNudgeDue(
    facts: { android: boolean; state: string | undefined; alwaysOn: boolean | undefined },
    store: Store | undefined = defaultStore(),
): boolean {
    if (!facts.android) return false;
    if (facts.state !== 'connected') return false;
    if (facts.alwaysOn === true) return false;
    if (doneInMemory) return false;
    try {
        if (store?.getItem(KEY) === '1') return false;
    } catch { /* storage unavailable: the module variable decides */ }
    return true;
}

/** The person answered ("Turn on" or "Not now"): never again here. */
export function markAlwaysOnNudgeDone(store: Store | undefined = defaultStore()): void {
    doneInMemory = true;
    try {
        store?.setItem(KEY, '1');
    } catch { /* storage unavailable */ }
}

/** Test seam: forget the in-memory half. */
export function resetAlwaysOnNudgeMemoryForTest(): void {
    doneInMemory = false;
}
