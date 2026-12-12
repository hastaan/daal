// Wave 9, lane B (review B-bars-2): the score bars of a way row are
// rendered in the tone lib/fileFacts.ts scoreTone gives. The score is the
// route's durable health, so beside "Worked before" (a lapsed way) the
// filled bars are grey, and green only beside a way that works here.
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { all, type FakeNode } from '../../test/miniDom';
import { createRig, type Rig } from '../../test/rig';
import type { RouteDisplayRow } from '../../contract/D2Contract';

vi.mock('@tauri-apps/api/core', () => ({ invoke: () => Promise.reject('not mocked') }));

const en = (await import('../../i18n/d2/d2-extra.en.json')).default as Record<string, string>;
const legacyEn = (await import('../../i18n/en.json')).default as Record<string, string>;
const EN = { ...legacyEn, ...en };
const t = (k: string) => EN[k] ?? k;
const { WayRow } = await import('./FileParts');
const { wayState } = await import('../../lib/fileFacts');

let rig: Rig;
beforeAll(() => {
    rig = createRig();
});
afterEach(async () => {
    await rig.unmountAll();
});

function route(lastFailed: boolean): RouteDisplayRow {
    return {
        routeId: 'r1',
        publisherId: 'p1',
        publisherName: 'Relay',
        routeNickname: 'r1',
        trustClass: 'pinned',
        family: 'vless-reality',
        proven: true,
        healthPct: 100,
        measured: { grade: 'good', samples: 2, carried: 2, failed: 0, ...(lastFailed ? { lastFailed: true } : {}) },
    } as unknown as RouteDisplayRow;
}

/** The filled bars' colours of the row's score meter. */
async function barColours(r: RouteDisplayRow): Promise<string[]> {
    const state = wayState(r, 'idle', Date.now());
    const m = await rig.mount(
        <WayRow
            t={t}
            locale="en"
            r={r}
            title={{ title: 'VLESS Reality' }}
            state={state}
            open={false}
            onToggle={vi.fn()}
            pinned={false}
            chosenByDaal={false}
            busy={false}
            onUseOnly={vi.fn()}
            onBackToAuto={vi.fn()}
            last
        />,
    );
    const label = `${t('files.way.facts.score')}: `;
    const meters = all(m.container, (n: FakeNode) => n.nodeType === 1 && (n.getAttribute('aria-label') ?? '').startsWith(label));
    expect(meters).toHaveLength(1);
    return meters[0].childNodes.map((b) => String(b.style.background)).filter((c) => c !== 'var(--surface-3)');
}

describe('the score bars of a way row', () => {
    it('are grey beside "Worked before" (the latest try here did not carry)', async () => {
        const bars = await barColours(route(true));
        expect(bars).toHaveLength(4);
        expect(new Set(bars)).toEqual(new Set(['var(--muted)']));
    });
    it('are green beside a way that works here', async () => {
        const bars = await barColours(route(false));
        expect(bars).toHaveLength(4);
        expect(new Set(bars)).toEqual(new Set(['var(--green)']));
    });
});
