import { describe, expect, it } from 'vitest';
import { DEAD_WINDOW_MS, deadFamilies } from './deadWays';

const NOW = Date.parse('2026-12-31T22:00:00Z');
let n = 0;
/** One report: tries as [minutes ago, route, family, result]. */
const report = (who: string, tries: [number, string, string, string][], verdict = 'all_failed') => ({
    who,
    raw: JSON.stringify({
        passes: tries.map(([ago, route, family, result]) => ({
            n: n++,
            start: new Date(NOW - ago * 60_000).toISOString(),
            verdict,
            tries: [{ route, family, result, off_ms: 0 }],
        })),
    }),
});
const died = (who: string, family = 'vless-reality', route = 'r1') =>
    report(who, [
        [600, route, family, 'carried'],
        [30, route, family, 'not_carrying'],
        [10, route, family, 'start_failed'],
    ]);

describe('deadFamilies', () => {
    it('names a kind that worked for two people and now fails for both', () => {
        expect(deadFamilies([died('a'), died('b')], NOW)).toEqual(['vless-reality']);
    });
    it('needs two people', () => {
        expect(deadFamilies([died('a')], NOW)).toEqual([]);
        // The same phone twice is one person.
        expect(deadFamilies([died('a'), died('a')], NOW)).toEqual([]);
    });
    it('says nothing while it still works for someone', () => {
        expect(deadFamilies([died('a'), died('b'), report('c', [[5, 'r1', 'vless-reality', 'carried']])], NOW)).toEqual([]);
        // A second way of the same kind still works for one of them.
        expect(deadFamilies([died('a'), died('b'), report('b', [[5, 'r2', 'vless-reality', 'carried']])], NOW)).toEqual([]);
    });
    it('needs two failures in a row, and a way that worked before', () => {
        const once = (who: string) =>
            report(who, [
                [60, 'r1', 'naive', 'carried'],
                [5, 'r1', 'naive', 'not_carrying'],
            ]);
        expect(deadFamilies([once('a'), once('b')], NOW)).toEqual([]);
        const never = (who: string) =>
            report(who, [
                [60, 'r1', 'tuic', 'not_carrying'],
                [5, 'r1', 'tuic', 'not_carrying'],
            ]);
        expect(deadFamilies([never('a'), never('b')], NOW)).toEqual([]);
    });
    it('leaves out old failures, a phone with no network, and tries that say nothing', () => {
        expect(deadFamilies([died('a'), died('b')], NOW + DEAD_WINDOW_MS)).toEqual([]);
        const offline = (who: string) => [
            report(who, [[600, 'r1', 'naive', 'carried']]),
            report(who, [[30, 'r1', 'naive', 'not_carrying'], [10, 'r1', 'naive', 'not_carrying']], 'network_down'),
            report(who, [[9, 'r1', 'naive', 'stopped'], [8, 'r1', 'naive', 'refused']]),
        ];
        expect(deadFamilies([...offline('a'), ...offline('b')], NOW)).toEqual([]);
    });
    it('counts a pass that came in two reports once', () => {
        const r = (who: string) => {
            const one = report(who, [[600, 'r1', 'naive', 'carried'], [10, 'r1', 'naive', 'not_carrying']]);
            return [one, one];
        };
        expect(deadFamilies([...r('a'), ...r('b')], NOW)).toEqual([]);
    });
    it('reads past anything that is not a report', () => {
        for (const raw of ['', 'x', '[]', 'null', '{"passes":{}}', '{"passes":[1,{"start":"x","tries":[1]}]}']) {
            expect(deadFamilies([{ who: 'a', raw }, died('b')], NOW)).toEqual([]);
        }
    });
});
