// deadWays — the kinds of connection that have stopped working for
// everyone who sends reports (specs/field-test-v1.md §3.3 Pass, Try).
//
// One person's way dying is their network or their file. The same kind
// dying for each of them within a day is the filter, and the publisher
// should hear it before the last kind goes too. This reads the reports
// already on this phone and nothing else.
//
// A report is UNTRUSTED (anyone with a tester's file can make one), so the
// answer is only ever a family token to look up in a closed list
// (lib/familyName.ts), and it takes two senders. At worst it is a false
// warning; nothing acts on it.

/** How far back a way's last failure may be. */
export const DEAD_WINDOW_MS = 24 * 3600_000;
/** How many senders must have lost it. */
export const DEAD_MIN_PEOPLE = 2;
/** How many tries in a row must have failed, per way. */
const DEAD_TRIES = 2;

export interface WayReport {
    /** Who sent it: the tester's slot. */
    who: string;
    raw: string;
}

interface Way {
    who: string;
    family: string;
    tries: { at: number; ok: boolean }[];
}

const FAILED = new Set(['not_carrying', 'start_failed']);

function rec(v: unknown): Record<string, unknown> {
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}

function collect(reports: WayReport[], now: number): Way[] {
    const ways = new Map<string, Way>();
    const seen = new Set<string>();
    for (const { who, raw } of reports) {
        if (!who) continue;
        let passes: unknown;
        try {
            passes = rec(JSON.parse(raw)).passes;
        } catch {
            continue;
        }
        if (!Array.isArray(passes)) continue;
        for (const x of passes) {
            const p = rec(x);
            const start = Date.parse(String(p.start));
            // A phone with no network at all says nothing about a way.
            if (Number.isNaN(start) || start > now || p.verdict === 'network_down' || !Array.isArray(p.tries)) continue;
            p.tries.forEach((y, i) => {
                const t = rec(y);
                const ok = t.result === 'carried';
                if ((!ok && !FAILED.has(String(t.result))) || typeof t.route !== 'string' || typeof t.family !== 'string') return;
                // Two reports of one phone may carry the same pass.
                const once = JSON.stringify([who, p.start, p.n, i]);
                if (seen.has(once)) return;
                seen.add(once);
                const key = JSON.stringify([who, t.route, t.family]);
                const way = ways.get(key) ?? { who, family: t.family, tries: [] };
                way.tries.push({ at: start + (typeof t.off_ms === 'number' ? t.off_ms : 0), ok });
                ways.set(key, way);
            });
        }
    }
    return [...ways.values()];
}

/** Families that worked for at least two senders and now fail for every
 *  sender who still tries them. A family with one working way left for
 *  anyone is not dead. */
export function deadFamilies(reports: WayReport[], now: number): string[] {
    const byFamily = new Map<string, Map<string, { alive: boolean; died: boolean }>>();
    for (const w of collect(reports, now)) {
        w.tries.sort((a, b) => a.at - b.at);
        const last = w.tries[w.tries.length - 1];
        if (now - last.at > DEAD_WINDOW_MS) continue;
        const tail = w.tries.slice(-DEAD_TRIES);
        const failing = tail.length === DEAD_TRIES && tail.every((x) => !x.ok);
        const people = byFamily.get(w.family) ?? new Map<string, { alive: boolean; died: boolean }>();
        const person = people.get(w.who) ?? { alive: false, died: false };
        if (!failing) person.alive = true;
        else if (w.tries.some((x) => x.ok)) person.died = true;
        people.set(w.who, person);
        byFamily.set(w.family, people);
    }
    return [...byFamily]
        .filter(([, people]) => {
            const all = [...people.values()];
            return all.every((p) => !p.alive) && all.filter((p) => p.died).length >= DEAD_MIN_PEOPLE;
        })
        .map(([family]) => family)
        .sort();
}
