// What the webview itself remembers about the routes on this phone, and
// how it is forgotten.
//
// The engine's panic wipe deletes the engine's state directory. It
// knows nothing of the webview's localStorage, where two things written
// by this app say something about what the phone held: the fingerprint
// of every publisher a file was imported from (lib/importOrigin.ts) and
// the id of the route the person last chose by hand
// (lib/autoConnect.ts). Left behind, they are readable in clear text
// after a wipe whose whole purpose is that nothing is. The list of
// relays whose new check words were shown (lib/checkWordsSeen.ts) says
// the phone runs relays, so it goes too, as does the list of relays
// where a disguise press may have reached the relay (lib/disguiseMaybeSent.ts).
// So do the answers to Home's
// Always-on and battery lines (lib/alwaysOnNudge.ts: those are only
// shown while connected, so they say Daal connected here, and a new
// setup must be asked again) and the id of a store reset already read
// (lib/storeNotice.ts).
//
// The answer to "Who is this for?" goes too, with the Publisher tab it
// turned on (lib/prefs.ts forgetLane): like the check words above, a
// Publisher tab after an erase says this device ran relays. The app
// still lands on Home after an erase (WIPE-AFTER-CARD), so the first-run
// screens are not shown again; a helper turns the Publisher tab back on
// in Settings.
//
// Language, theme and the other display preferences (lib/prefs.ts) say
// nothing about routes and are left alone (decided with WIPE-AFTER-CARD,
// docs/backlog-post-45.md: "language and theme are kept").
import { forgetNudges } from './alwaysOnNudge';
import { forgetPinnedRoute, setPinnedRoute } from './autoConnect';
import { clearCheckWordsSeen } from './checkWordsSeen';
import { clearAllDisguiseMaybeSent } from './disguiseMaybeSent';
import { clearImportOrigins, forgetImportOrigin } from './importOrigin';
import { forgetStoreResetNotice } from './storeNotice';
import { Prefs } from './prefs';

/** Panic wipe. Called BEFORE the engine is asked: if that call fails, or
 *  the app is killed half-way, this side is already clean. */
export function clearLocalTraces(): void {
    setPinnedRoute(null);
    clearImportOrigins();
    clearCheckWordsSeen();
    clearAllDisguiseMaybeSent();
    forgetNudges();
    forgetStoreResetNotice();
    Prefs.forgetLane();
}

/** How long the page waits after its clear before it tells the shell
 *  the clear is done. A WebView writes localStorage to disk some seconds
 *  after the change (Chromium batches its commits); a process killed
 *  before that comes back with the old values, so the shell's marker
 *  must outlive that window. */
export const WIPE_SETTLE_MS = 10_000;

/** At start: a panic wipe happened and this side's half is not known to
 *  have reached the disk — `engine_status.wiped_at_start`, which the
 *  shell reads from a marker of its own (daal-desktop-core wipe.rs). It
 *  stands after a wipe that was cut off and finished at start, and
 *  after any wipe until the page has answered: a person who erases and
 *  swipes Daal away at once may have killed the WebView before its
 *  clear above was written (PANIC-WIPE-CRASH). The traces are cleared
 *  again here, and once that has had time to reach the disk `done`
 *  tells the shell, so later starts clear nothing the person made since.
 *  Anything else — no status, an older shell — clears nothing. Returns
 *  whether it cleared. */
export function finishWipeAtStart(
    status: unknown,
    done?: () => Promise<unknown>,
    later: (f: () => void, ms: number) => unknown = setTimeout,
): boolean {
    if (!status || typeof status !== 'object') return false;
    if ((status as { wiped_at_start?: unknown }).wiped_at_start !== true) return false;
    clearLocalTraces();
    if (done) {
        later(() => {
            void done().catch(() => undefined);
        }, WIPE_SETTLE_MS);
    }
    return true;
}

/** A publisher (and every route under it) was removed. */
export function forgetPublisher(publisherId: string): void {
    forgetImportOrigin(publisherId);
}

/** One route was removed. */
export function forgetRoute(routeId: string): void {
    forgetPinnedRoute(routeId);
}
