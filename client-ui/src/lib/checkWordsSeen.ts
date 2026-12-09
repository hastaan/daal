// checkWordsSeen — which relays' check words this phone has shown since
// the words changed (wave 2: one rule for Go and Rust, 2048-word lists).
//
// A publisher who set up a relay before 0.3.0 read out other words: the
// old setup screen used a different rule. The relay page shows the new
// words once, with one line saying they changed, until the person taps
// "Got it". A relay set up on this version shows them on the setup-done
// screen, which marks it seen, so it never gets that line.
//
// Only relay numbers are kept, never a key or a word. Still, the record
// says this phone runs relays, so a panic wipe clears it
// (lib/localTraces.ts).

const KEY = 'daal.d2.pub.check_words_seen.v1';

function read(): number[] {
    try {
        const raw = localStorage.getItem(KEY);
        const v: unknown = raw ? JSON.parse(raw) : [];
        return Array.isArray(v) ? v.filter((x): x is number => typeof x === 'number') : [];
    } catch {
        return [];
    }
}

/** True once this phone has shown the relay's words since they changed. */
export function checkWordsSeen(operatorId: number): boolean {
    return read().includes(operatorId);
}

export function markCheckWordsSeen(operatorId: number): void {
    const now = read();
    if (now.includes(operatorId)) return;
    try {
        localStorage.setItem(KEY, JSON.stringify([...now, operatorId]));
    } catch {
        /* storage refused: the line shows again next time, which is safe */
    }
}

/** Panic wipe. */
export function clearCheckWordsSeen(): void {
    try {
        localStorage.removeItem(KEY);
    } catch {
        /* nothing to clear */
    }
}
