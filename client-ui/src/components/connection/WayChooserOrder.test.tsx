// The way list while it is open (F3) and the relay each way belongs to
// (F4), mounted in the mini DOM so a re-render with a re-ordered list
// can be clicked.
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import { all, type FakeNode } from '../../test/miniDom';
import { createRig, type Rig } from '../../test/rig';
import type { RouteDisplayRow } from '../../contract/D2Contract';
import WayChooser, { fileNames, keepOrder, routeLabel } from './WayChooser';
import legacyEn from '../../i18n/en.json';
import en from '../../i18n/d2/d2-extra.en.json';

const EN = { ...(legacyEn as Record<string, string>), ...(en as Record<string, string>) };
const t = (k: string) => EN[k] ?? k;

function route(id: string, over: Partial<RouteDisplayRow> = {}): RouteDisplayRow {
    return {
        routeId: id,
        publisherId: 'owner',
        publisherName: 'Pars',
        routeNickname: id,
        trustClass: 'trusted',
        family: 'vless-reality',
        ...over,
    };
}

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

const radios = (n: FakeNode) => all(n, (x) => x.getAttribute?.('role') === 'radio');

describe('keepOrder', () => {
    it('keeps the first order, appends new ways, drops gone ones', () => {
        const a = route('a');
        const b = route('b');
        const c = route('c');
        const first = keepOrder(null, [a, b, c]);
        expect(first.order).toEqual(['a', 'b', 'c']);
        const again = keepOrder(first.order, [c, a, route('d'), b]);
        expect(again.rows.map((r) => r.routeId)).toEqual(['a', 'b', 'c', 'd']);
        expect(keepOrder(again.order, [b, route('d')]).order).toEqual(['b', 'd']);
    });
});

describe('the open list (F3)', () => {
    it('a re-read that re-orders the ways leaves every row where it was, and a tap picks the row under the finger', async () => {
        const picked: string[] = [];
        const first = [
            route('r1', { family: 'vless-reality' }),
            route('r2', { family: 'hysteria2' }),
            route('r3', { family: 'naive' }),
        ];
        const el = (routes: RouteDisplayRow[]) => (
            <WayChooser
                t={t}
                bare
                pinned={null}
                routes={routes}
                busy={false}
                open
                onToggle={() => {}}
                onPick={(id) => picked.push(id)}
                onBackToAuto={() => {}}
                onManage={() => {}}
            />
        );
        const React = await import('react');
        let set: (r: RouteDisplayRow[]) => void = () => {};
        function Host() {
            const [routes, setRoutes] = React.useState(first);
            set = setRoutes;
            return el(routes);
        }
        const m = await rig.mount(<Host />);
        const before = radios(m.container).map((n) => n.textContent);
        // The engine's health order changed: r3 is best now.
        await React.act(async () => set([first[2], first[0], first[1]]));
        await rig.settle();
        const after = radios(m.container).map((n) => n.textContent);
        expect(after).toEqual(before);
        // Row 2 (after Automatic) is still r1's.
        await rig.click(radios(m.container)[1]);
        expect(picked).toEqual(['r1']);
    });

    it('a re-read that failed (routes undefined) does not forget the order: the next good read keeps it', async () => {
        const first = [
            route('r1', { family: 'vless-reality' }),
            route('r2', { family: 'hysteria2' }),
            route('r3', { family: 'naive' }),
        ];
        const React = await import('react');
        let set: (r: RouteDisplayRow[] | undefined) => void = () => {};
        function Host() {
            const [routes, setRoutes] = React.useState<RouteDisplayRow[] | undefined>(first);
            set = setRoutes;
            return (
                <WayChooser
                    t={t}
                    bare
                    pinned={null}
                    routes={routes}
                    busy={false}
                    open
                    onToggle={() => {}}
                    onPick={() => {}}
                    onBackToAuto={() => {}}
                    onManage={() => {}}
                />
            );
        }
        const m = await rig.mount(<Host />);
        const before = radios(m.container).map((n) => n.textContent);
        await React.act(async () => set(undefined));
        await rig.settle();
        await React.act(async () => set([first[2], first[1], first[0]]));
        await rig.settle();
        expect(radios(m.container).map((n) => n.textContent)).toEqual(before);
    });
});

describe('the grade dot (REUSED-IP-ALIVE)', () => {
    it('a way whose latest check here failed reads "worked before" with no green dot', async () => {
        const routes = [
            route('r1', { measured: { grade: 'good', samples: 3, carried: 2, failed: 1, lastFailed: true } }),
            route('r2', { family: 'hysteria2', measured: { grade: 'good', samples: 2, carried: 2, failed: 0 } }),
        ];
        const m = await rig.mount(
            <WayChooser
                t={t}
                bare
                pinned={null}
                routes={routes}
                busy={false}
                open
                onToggle={() => {}}
                onPick={() => {}}
                onBackToAuto={() => {}}
                onManage={() => {}}
            />,
        );
        const dots = all(m.container, (x) => x.getAttribute?.('data-grade') != null);
        expect(dots.map((n) => [n.getAttribute('data-grade'), n.textContent])).toEqual([
            ['none', t('files.state.proven')],
            ['ok', t('measure.grade.good')],
        ]);
    });
});

describe('two relays from one owner (F4)', () => {
    const two = [
        route('a1', { relayPackId: 'rp-a', publisherName: 'Frankfurt' }),
        route('a2', { relayPackId: 'rp-a', publisherName: 'Frankfurt', family: 'hysteria2' }),
        route('b1', { relayPackId: 'rp-b', publisherName: 'Helsinki' }),
    ];

    it('each row names its relay', async () => {
        const m = await rig.mount(
            <WayChooser
                t={t}
                bare
                pinned={null}
                routes={two}
                busy={false}
                open
                onToggle={() => {}}
                onPick={() => {}}
                onBackToAuto={() => {}}
                onManage={() => {}}
            />,
        );
        const rows = radios(m.container).slice(1).map((n) => n.textContent ?? '');
        expect(rows[0]).toContain('Frankfurt');
        expect(rows[1]).toContain('Frankfurt');
        expect(rows[2]).toContain('Helsinki');
        // Each relay has one VLESS Reality: no "· 2" across relays.
        expect(rows[2]).not.toContain('· 2');
    });

    it('one relay alone: no relay name on every row', async () => {
        const m = await rig.mount(
            <WayChooser
                t={t}
                bare
                pinned={null}
                routes={two.slice(0, 2)}
                busy={false}
                open
                onToggle={() => {}}
                onPick={() => {}}
                onBackToAuto={() => {}}
                onManage={() => {}}
            />,
        );
        for (const n of radios(m.container).slice(1)) expect(n.textContent).not.toContain('Frankfurt');
    });

    it('two relays with the same name are told apart', () => {
        const same = [route('a1', { relayPackId: 'rp-a' }), route('b1', { relayPackId: 'rp-b' })];
        const names = fileNames(t, same);
        expect(names.get('a1')).toBe('Pars');
        expect(names.get('b1')).toBe('Pars · 2');
        expect(routeLabel(t, same[1], same)).toContain('Pars · 2');
    });

    it('which one is "· 2" does not follow the order the routes come in', () => {
        const a = route('a1', { relayPackId: 'rp-a' });
        const b = route('b1', { relayPackId: 'rp-b' });
        // The engine's health order flipped: b first now.
        const flipped = fileNames(t, [b, a]);
        expect(flipped.get('a1')).toBe('Pars');
        expect(flipped.get('b1')).toBe('Pars · 2');
        // The list (one order) and the Home chip (another) agree.
        expect(routeLabel(t, b, [a, b])).toBe(routeLabel(t, b, [b, a]));
        expect(routeLabel(t, a, [b, a])).not.toContain('· 2');
    });
});
