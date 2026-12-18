// backStack — the ONE place the app answers the system Back.
//
// The UI navigates by React state and kept no browser history, so on
// Android the generated WryActivity's back callback found nothing to go
// back to and finished the activity: with a sheet open, Back closed the
// whole app (PA-25). WryActivity already calls `webView.goBack()` while
// `canGoBack()` is true, and a same-document `history.pushState` entry
// makes it true; `goBack()` then fires `popstate` here. The same entry
// answers browser Back and Alt+Left on desktop.
//
// Whatever wants Back (an open sheet, an inner page) registers a
// handler. While anything is registered there is exactly one sentinel
// history entry; Back pops it, and the topmost handler runs. With
// nothing registered there is no sentinel, `canGoBack()` is false, and
// Back leaves the app exactly as before.
//
// Order: every `sheet` is above every `page`; within a layer, the most
// recently registered is on top. A handler that refuses (a busy sheet,
// a setup that must not be interrupted) simply does nothing: its entry
// stays, so the sentinel comes back and the next Back asks it again.
//
// Only this module may call pushState / history.back or listen to
// popstate (a grep test holds that).
//
// Before the page is loaded again (shell/afterErase.ts) the stack is
// abandoned: no handler runs and history is never touched again (undone
// only when location.reload() throws).
// Removing our entry the usual way (history.back() a tick later, when
// the closed sheet unmounts) would start a history traversal after
// location.reload(), and WebView2/Chromium then cancels the reload. Our
// entry stays in the history; the reloaded page treats it as its own
// first entry.

export type BackLayer = 'page' | 'sheet';

export interface HistoryLike {
    pushState(state: unknown, title: string, url?: string | null): void;
    back(): void;
}

export interface WinLike {
    addEventListener(type: string, fn: (e: never) => void): void;
    removeEventListener(type: string, fn: (e: never) => void): void;
    location?: { href: string };
}

interface Entry {
    layer: BackLayer;
    seq: number;
    onBack: () => void;
}

export interface BackStack {
    register(layer: BackLayer, onBack: () => void): () => void;
    /** The native shell's Back: run the topmost handler and say true,
     *  or say false when nothing is registered (Back then leaves). */
    answerNative(): boolean;
    /** Test/inspection: how many handlers are registered. */
    size(): number;
    /** Test/inspection: whether our history entry is in place. */
    hasSentinel(): boolean;
    /** Run reconcile now (tests; the real one is scheduled). */
    flush(): void;
    /** Before `location.reload()`: forget every handler and never touch
     *  history again (no pushState, no history.back()). Back does
     *  nothing until the new page is up. Returns an undo for a reload
     *  that threw: the handlers and Back work again. */
    abandonForReload(): () => void;
    /** Remove the listeners (tests). */
    dispose(): void;
}

const RANK: Record<BackLayer, number> = { page: 0, sheet: 1 };

interface KeyLike {
    key?: string;
    altKey?: boolean;
    preventDefault?: () => void;
    target?: { nodeName?: string; isContentEditable?: boolean } | null;
}

/** Alt+Left inside a text field moves the caret by a word (macOS
 *  Option+Left): it is not Back there. */
function inTextField(ev: KeyLike): boolean {
    const n = ev.target;
    if (!n) return false;
    const name = (n.nodeName ?? '').toUpperCase();
    return name === 'INPUT' || name === 'TEXTAREA' || n.isContentEditable === true;
}

/**
 * The pure core. `schedule` defaults to `setTimeout(fn, 0)` so that a
 * reconcile runs after React has committed the state change a handler
 * made; tests pass their own.
 */
export function createBackStack(
    history: HistoryLike,
    win: WinLike,
    schedule: (fn: () => void) => void = (fn) => {
        setTimeout(fn, 0);
    },
    /** True where the shell answers the system Back itself and calls
     *  `answerNative` (Android): then no history entry is used at all.
     *  Chromium skips an entry a page added without a touch, so after
     *  one Back the re-added entry no longer held the app open. */
    native = false,
): BackStack {
    const entries: Entry[] = [];
    let seq = 0;
    let sentinel = false;
    let ignorePops = 0;
    let pending = false;
    let abandoned = false;

    const top = (): Entry | null => {
        let best: Entry | null = null;
        for (const e of entries) {
            if (
                !best ||
                RANK[e.layer] > RANK[best.layer] ||
                (RANK[e.layer] === RANK[best.layer] && e.seq > best.seq)
            ) {
                best = e;
            }
        }
        return best;
    };

    const reconcileNow = () => {
        pending = false;
        // The native shell asks `answerNative` directly: no history entry.
        // A page about to reload never touches history again.
        if (native || abandoned) return;
        if (entries.length > 0 && !sentinel) {
            sentinel = true;
            history.pushState({ daalBack: true }, '', win.location?.href ?? null);
        } else if (entries.length === 0 && sentinel) {
            sentinel = false;
            ignorePops += 1;
            history.back();
        }
    };

    const reconcile = () => {
        if (pending) return;
        pending = true;
        schedule(reconcileNow);
    };

    const runTop = () => {
        const e = top();
        if (!e) return;
        try {
            e.onBack();
        } finally {
            reconcile();
        }
    };

    const onPop = () => {
        if (abandoned) return;
        if (ignorePops > 0) {
            ignorePops -= 1;
            return;
        }
        // The browser has just removed our entry, whatever happens next.
        sentinel = false;
        runTop();
    };

    const onKey = (ev: KeyLike) => {
        const isBack =
            ev.key === 'BrowserBack' || (ev.altKey === true && ev.key === 'ArrowLeft' && !inTextField(ev));
        if (!isBack) return;
        // Never let the webview itself navigate away from the app.
        ev.preventDefault?.();
        if (abandoned || entries.length === 0) return;
        if (sentinel) history.back();
        // A reconcile is still pending: there is no entry to pop yet, so
        // answer directly — the result is the same as a popped Back.
        else runTop();
    };

    if (!native) win.addEventListener('popstate', onPop as (e: never) => void);
    win.addEventListener('keydown', onKey as (e: never) => void);

    return {
        register(layer, onBack) {
            if (abandoned) return () => {};
            const e: Entry = { layer, seq: ++seq, onBack };
            entries.push(e);
            reconcile();
            let done = false;
            return () => {
                if (done) return;
                done = true;
                const i = entries.indexOf(e);
                if (i >= 0) entries.splice(i, 1);
                reconcile();
            };
        },
        answerNative() {
            // Reloading: swallow Back rather than leave the app.
            if (abandoned) return true;
            if (entries.length === 0) return false;
            runTop();
            return true;
        },
        size: () => entries.length,
        hasSentinel: () => sentinel,
        flush: () => reconcileNow(),
        abandonForReload() {
            if (abandoned) return () => {};
            abandoned = true;
            // Kept, unreachable while abandoned (register's undo still
            // removes its own entry), so a reload that never started can
            // give them back.
            return () => {
                if (!abandoned) return;
                abandoned = false;
                reconcile();
            };
        },
        dispose() {
            win.removeEventListener('popstate', onPop as (e: never) => void);
            win.removeEventListener('keydown', onKey as (e: never) => void);
        },
    };
}

let shared: BackStack | null = null;

/** The app's one stack, or null outside a browser (tests, SSR). */
export function appBackStack(): BackStack | null {
    if (typeof window === 'undefined' || typeof window.history === 'undefined') return null;
    if (!shared) {
        const native = /Android/i.test(window.navigator?.userAgent ?? '');
        const made = createBackStack(window.history, window as unknown as WinLike, undefined, native);
        shared = made;
        // Asked by the Android shell on every system Back
        // (DaalPlatformPlugin.load). Must answer synchronously.
        (window as unknown as { __daalBack?: () => boolean }).__daalBack = () => made.answerNative();
    }
    return shared;
}
