// "Daal had to reset your saved connections" — said once per reset.
//
// The engine reports `store_recovered` for as long as the reset is
// pending: from the start that found its route store damaged until a
// file is imported again, across launches (the daal.db.recovered
// marker). The pages poll that every two seconds; the notice must not
// come back on every poll, every page or every launch once the person
// has read it (PH-24a). The engine names the reset (`store_recovered_id`,
// a short hash of the marker's write time): "read" is remembered for
// that id in localStorage, so the same reset is said once, and a LATER
// reset, with a new id, is said again.
//
// An engine that names no reset (an older one, or a marker it could not
// write): "read" lasts for this run of the app (sessionStorage), as
// before. A module variable stands behind both for a webview that has
// no storage.

const KEY = 'daal.d2.store_reset_notice.seen';
const KEY_ID = 'daal.d2.store_reset_notice.seen_id';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

export interface NoticeStores {
    /** For one run of the app (an unnamed reset). */
    session?: Store;
    /** Across launches (a named reset). */
    local?: Store;
}

let seenInMemory = false;
let seenIdInMemory: string | undefined;

function pick(get: () => Storage): Store | undefined {
    try {
        return get();
    } catch {
        return undefined;
    }
}

function defaultStores(): NoticeStores {
    return {
        session: typeof sessionStorage === 'undefined' ? undefined : pick(() => sessionStorage),
        local: typeof localStorage === 'undefined' ? undefined : pick(() => localStorage),
    };
}

function read(store: Store | undefined, key: string): string | null {
    try {
        return store?.getItem(key) ?? null;
    } catch {
        return null;
    }
}

function write(store: Store | undefined, key: string, value: string): void {
    try {
        store?.setItem(key, value);
    } catch { /* storage unavailable: the module variables decide */ }
}

/** Whether the notice should be on screen. `id`: the engine's name for
 *  the reset (`store_recovered_id`), or undefined. */
export function storeResetNoticeDue(
    storeRecovered: boolean,
    id?: string,
    stores: NoticeStores = defaultStores(),
): boolean {
    if (!storeRecovered) return false;
    if (id) return seenIdInMemory !== id && read(stores.local, KEY_ID) !== id;
    if (seenInMemory) return false;
    return read(stores.session, KEY) !== '1';
}

export function markStoreResetNoticeSeen(id?: string, stores: NoticeStores = defaultStores()): void {
    seenInMemory = true;
    write(stores.session, KEY, '1');
    if (id) {
        seenIdInMemory = id;
        write(stores.local, KEY_ID, id);
    }
}

/** Panic wipe (lib/localTraces.ts): forget that a reset was read, on
 *  disk and in memory. A kept id would say Daal was used here. */
export function forgetStoreResetNotice(
    stores: { session?: Pick<Storage, 'removeItem'>; local?: Pick<Storage, 'removeItem'> } = defaultStores() as {
        session?: Storage;
        local?: Storage;
    },
): void {
    seenInMemory = false;
    seenIdInMemory = undefined;
    for (const [store, key] of [
        [stores.session, KEY],
        [stores.local, KEY_ID],
    ] as const) {
        try {
            store?.removeItem(key);
        } catch { /* storage unavailable */ }
    }
}

/** Test seam: forget the in-memory half. */
export function resetStoreNoticeMemoryForTest(): void {
    seenInMemory = false;
    seenIdInMemory = undefined;
}
