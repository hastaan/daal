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
// settings and ends the nudge only when a settings screen did open;
// "Not now" ends it too. Ended means for good on this phone
// (localStorage, with a module variable behind it for a webview that
// has no storage, like lib/storeNotice.ts).
//
// The battery line is its own one-time row (owner, 2026-12-11: the
// watchdog is the critical piece on old Samsung phones that put apps
// to sleep). It is asked while connected on Android, after the
// Always-on nudge (one notice at most), whether or not Daal is the
// Always-on VPN, and not when the service says Daal is already left
// out of battery optimisation (`vpn_status.battery_exempt`; absent =
// not told, and then asked).

const KEY = 'daal.d2.always_on_nudge.done';
const BATTERY_KEY = 'daal.d2.battery_nudge.done';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

let doneInMemory = false;
let batteryDoneInMemory = false;

function defaultStore(): Storage | undefined {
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

/** `vpn_status.battery_exempt`: whether Android already leaves Daal out
 *  of battery optimisation. undefined when the service did not say. */
export function parseBatteryExempt(vpnStatus: unknown): boolean | undefined {
    const v = (vpnStatus as Record<string, unknown> | null | undefined)?.battery_exempt;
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

/** Whether Home shows the battery line (asked after the Always-on
 *  nudge by the caller: one notice at most). */
export function batteryNudgeDue(
    facts: { android: boolean; state: string | undefined; batteryExempt: boolean | undefined },
    store: Store | undefined = defaultStore(),
): boolean {
    if (!facts.android) return false;
    if (facts.state !== 'connected') return false;
    if (facts.batteryExempt === true) return false;
    if (batteryDoneInMemory) return false;
    try {
        if (store?.getItem(BATTERY_KEY) === '1') return false;
    } catch { /* storage unavailable: the module variable decides */ }
    return true;
}

/** The person answered the battery line: never again here. */
export function markBatteryNudgeDone(store: Store | undefined = defaultStore()): void {
    batteryDoneInMemory = true;
    try {
        store?.setItem(BATTERY_KEY, '1');
    } catch { /* storage unavailable */ }
}

/** Wipe: forget both answers, on disk and in memory, so a wiped phone
 *  keeps no sign that Daal was connected here and a new setup is asked
 *  again (lib/localTraces.ts). */
export function forgetNudges(store: Pick<Storage, 'removeItem'> | undefined = defaultStore()): void {
    doneInMemory = false;
    batteryDoneInMemory = false;
    for (const k of [KEY, BATTERY_KEY]) {
        try {
            store?.removeItem(k);
        } catch { /* storage unavailable */ }
    }
}

/** Test seam: forget the in-memory half. */
export function resetAlwaysOnNudgeMemoryForTest(): void {
    doneInMemory = false;
    batteryDoneInMemory = false;
}
