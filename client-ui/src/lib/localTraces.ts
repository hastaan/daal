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
// the phone runs relays, so it goes too. So do the answers to Home's
// Always-on and battery lines (lib/alwaysOnNudge.ts: those are only
// shown while connected, so they say Daal connected here, and a new
// setup must be asked again) and the id of a store reset already read
// (lib/storeNotice.ts).
//
// Language, theme and the other display preferences (lib/prefs.ts) say
// nothing about routes and are left alone.
import { forgetNudges } from './alwaysOnNudge';
import { forgetPinnedRoute, setPinnedRoute } from './autoConnect';
import { clearCheckWordsSeen } from './checkWordsSeen';
import { clearImportOrigins, forgetImportOrigin } from './importOrigin';
import { forgetStoreResetNotice } from './storeNotice';

/** Panic wipe. Called BEFORE the engine is asked: if that call fails, or
 *  the app is killed half-way, this side is already clean. */
export function clearLocalTraces(): void {
    setPinnedRoute(null);
    clearImportOrigins();
    clearCheckWordsSeen();
    forgetNudges();
    forgetStoreResetNotice();
}

/** At start: the shell found a panic wipe that had been cut off (the
 *  app was killed in the middle of it) and finished it before anything
 *  was loaded; `engine_status.wiped_at_start` says so. This side's half
 *  is finished here, in case the webview's own clear above had not
 *  reached its storage before the process died (PANIC-WIPE-CRASH).
 *  Anything else — no status, an older shell — clears nothing. Returns
 *  whether it cleared. */
export function finishWipeAtStart(status: unknown): boolean {
    if (!status || typeof status !== 'object') return false;
    if ((status as { wiped_at_start?: unknown }).wiped_at_start !== true) return false;
    clearLocalTraces();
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
