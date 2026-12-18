// After an erase that finished, the app goes on in place: the shell has
// reopened an empty operator database and started a fresh engine
// (WIPE-AFTER-CARD). What the PAGE still holds from before the wipe has
// to go as well, or the first screen is not a first start:
//
//   - pages that asked "did the engine start?" once at mount and caught
//     the engine in the middle of its restart keep the red "Daal did not
//     start" card (review A-safety-1: the Desktop and Tablet erase sits
//     beside the page, which was never mounted again);
//   - module-level caches keep the wiped state: a relay's last health by
//     operator id (a new relay gets id 1 again), the custody probe, the
//     last backup check (review A-tests-rules-3).
//
// So: the caches below are forgotten, the shells mount their page anew
// (`eraseEpoch` in useShellNav), and inside the app the webview is
// loaded again, which drops every other cache there is and runs the
// start's own wipe step (lib/localTraces.ts finishWipeAtStart).
import { forgetRememberedHealth } from '../publisher/relayHealth';
import { forgetCustodyStatus } from '../publisher/CustodyGate';
import { setKeptCheck } from '../lib/backupCheck';
import { appBackStack } from '../lib/backStack';
import type { BackStack } from '../lib/backStack';

/** The page's own memory of the state before the wipe. */
export function forgetPageMemory(): void {
    forgetRememberedHealth();
    forgetCustodyStatus();
    setKeptCheck(null);
}

/** Inside the app (Tauri), load the page again; elsewhere (the browser
 *  harness, tests) nothing. Returns whether it reloaded.
 *
 *  The back stack is abandoned first: the erase sheet closes in the same
 *  handler, and its Back entry must not be removed by going back in the
 *  history after the reload has started (WebView2 cancels the reload
 *  then; the page stayed on the wiped state on Windows). A reload that
 *  throws undoes that. */
export function reloadAfterErase(
    win: Window | undefined = typeof window === 'undefined' ? undefined : window,
    stack: Pick<BackStack, 'abandonForReload'> | null = null,
): boolean {
    if (!win) return false;
    if (!(win as unknown as { __TAURI_INTERNALS__?: unknown }).__TAURI_INTERNALS__) return false;
    let undo: (() => void) | undefined;
    try {
        undo = (stack ?? appBackStack())?.abandonForReload();
        win.location.reload();
        return true;
    } catch {
        // No reload is coming: give Back its handlers again, or Back
        // would do nothing (Android: never leave the app) from now on.
        undo?.();
        return false;
    }
}
