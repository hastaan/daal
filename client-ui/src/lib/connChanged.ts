// "daal://conn-changed": the desktop shell's watcher saw the connection
// change without the page asking for it (tray Connect or Disconnect, the
// reconnect at start, a second Daal start). Pages that poll the
// connection read it again at once instead of up to two seconds later
// (desktop packaging spec M1.2). Android and the browser never send it:
// listening is guarded, and nothing changes there.

export const CONN_CHANGED_EVENT = 'daal://conn-changed';

/** Call `cb` on each change. Returns the unsubscribe, safe to call
 *  before the listener is in place (it is then removed once it is). */
export function onConnChanged(cb: () => void): () => void {
    let off: (() => void) | null = null;
    let stopped = false;
    void (async () => {
        try {
            const { listen } = await import('@tauri-apps/api/event');
            const unlisten = await listen(CONN_CHANGED_EVENT, () => {
                if (!stopped) cb();
            });
            if (stopped) unlisten();
            else off = unlisten;
        } catch {
            /* a plain browser, or an older shell: nothing arrives */
        }
    })();
    return () => {
        stopped = true;
        if (off) off();
        off = null;
    };
}
