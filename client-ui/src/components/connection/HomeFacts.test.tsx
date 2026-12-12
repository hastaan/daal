// The Home facts card, its Details fold (why this way, then the ways)
// and the Files pieces, rendered: what reaches the page is only what the engine sent,
// no engine id or "r1" reaches a person, and a state disc says what the
// engine saw.
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { HomeDetails, HomeFactsCard, TriedList, TryingSteps, WayList } from './HomeFacts';
import { FileCard, WayRow } from '../files/FileParts';
import { connectedFacts, triedRows, wayRows } from '../../lib/homeFacts';
import { wayTitles } from '../../lib/fileFacts';
import { fileNames } from './WayChooser';
import type { FileState, WayState } from '../../lib/fileFacts';
import type { PublisherTreeRow, RouteDisplayRow } from '../../contract/D2Contract';
import { byAttr, byText } from '../../test/miniDom';
import { createRig } from '../../test/rig';
import type { Rig } from '../../test/rig';
import legacyEn from '../../i18n/en.json';
import en from '../../i18n/d2/d2-extra.en.json';

const EN = { ...(legacyEn as object), ...(en as object) } as Record<string, string>;
const t = (k: string) => EN[k] ?? k;

const way = (id: string, over: Partial<RouteDisplayRow> = {}): RouteDisplayRow => ({
    routeId: id,
    publisherId: 'pub',
    publisherName: 'Pars',
    routeNickname: id,
    trustClass: 'trusted',
    family: 'vless-reality',
    ...over,
});

describe('HomeFactsCard', () => {
    let rig: Rig;
    beforeAll(() => {
        rig = createRig();
    });
    afterEach(async () => {
        await rig.unmountAll();
    });
    it('a bare connected summary draws no card at all', () => {
        const facts = connectedFacts({ t, locale: 'en', conn: { state: 'connected', mode: 'normal' }, throughput: null, pinnedId: null });
        expect(renderToStaticMarkup(<HomeFactsCard t={t} facts={facts} />)).toBe('');
    });
    it('draws the rows the engine sent, never a "valid for" row; why this way is inside Details, not on the face', async () => {
        const facts = connectedFacts({
            t,
            locale: 'en',
            conn: {
                state: 'connected',
                mode: 'normal',
                routeCheck: 'ok',
                activeRoute: way('r1'),
                pointerValidDays: 2,
                network: { fromHost: true, kind: 'wifi', validated: 1, metered: 0 },
                auto: {
                    state: 'connected',
                    mode: true,
                    trying: '',
                    index: 1,
                    total: 2,
                    tried: [{ routeId: 'r1', family: 'vless-reality', result: 'carried', category: '', why: 'carried_here' }],
                    verdict: '',
                    routeId: 'r1',
                },
            },
            throughput: { upBytesPerSec: 1024, downBytesPerSec: 4096, windowMs: 1000 },
            pinnedId: null,
        });
        const html = renderToStaticMarkup(<HomeFactsCard t={t} facts={facts} />);
        expect(html).toContain('data-testid="home-facts"');
        expect(html).not.toContain('fact-why');
        expect(html).toContain('data-testid="fact-network"');
        expect(html).toContain('data-testid="fact-speed"');
        expect(html).toContain('data-testid="fact-quality"');
        expect(html).not.toContain('fact-valid');
        expect(html).not.toContain('r1');

        // The why line is the first line inside the card's own Details,
        // closed by default; with no ways to list, the fold still holds it.
        expect(facts.why).toBeTruthy();
        const m = await rig.mount(
            <HomeFactsCard t={t} facts={facts}>
                <HomeDetails t={t} locale="en" ways={[]} why={facts.why} title="Ways on this phone" />
            </HomeFactsCard>,
        );
        expect(byAttr(m.container, 'data-testid', 'fact-why')).toBeNull();
        await rig.click(byAttr(m.container, 'data-button', 'home-details'));
        expect(byAttr(m.container, 'data-testid', 'fact-why')?.getAttribute('data-why')).toBe('worked_here');
    });
    it('no fold at all with no why and no ways', () => {
        expect(renderToStaticMarkup(<HomeDetails t={t} locale="en" ways={[]} title="Ways on this phone" />)).toBe('');
    });
});

describe('WayList (Details)', () => {
    it('one row per way, a disc per state, a score bar only where the engine has a score', () => {
        const rows = wayRows({
            t,
            locale: 'en',
            routes: [way('r1', { healthPct: 96 }), way('r2', { family: 'hysteria2', measured: { grade: 'failing', samples: 2, carried: 0, failed: 2 } })],
            activeId: 'r1',
            nowMs: 0,
        });
        const html = renderToStaticMarkup(<WayList t={t} locale="en" ways={rows} title="Ways on this phone" />);
        expect(html.match(/data-way-row=/g)?.length).toBe(2);
        expect(html).toContain('data-way-row="ok"');
        expect(html).toContain('data-way-row="bad"');
        expect(html).toContain('96%');
        expect(html).toContain('In use now');
        expect(html).not.toMatch(/>r[12]</);
    });    it('HOME-WORKED-BEFORE-GREEN: a lapsed way keeps its high score but in grey; the way in use stays green', () => {
        const rows = wayRows({
            t,
            locale: 'en',
            routes: [
                way('r1', { healthPct: 96 }),
                way('r2', { family: 'websocket-tls', measured: { grade: 'good', samples: 3, carried: 2, failed: 1, lastFailed: true }, healthPct: 100 }),
            ],
            activeId: 'r1',
            nowMs: 0,
        });
        const lapsed = renderToStaticMarkup(<WayList t={t} locale="en" ways={[rows[1]]} />);
        expect(lapsed).toContain('100%');
        expect(lapsed).toContain('background:var(--muted)');
        expect(lapsed).not.toContain('var(--green)');
        const inUse = renderToStaticMarkup(<WayList t={t} locale="en" ways={[rows[0]]} />);
        expect(inUse).toContain('background:var(--green)');
    });
    it('names each row\'s file only when the row carries one', () => {
        const routes = [
            way('a1', { family: 'websocket-tls', relayPackId: 'p8', publisherName: 'RT-W8' }),
            way('b1', { family: 'websocket-tls', relayPackId: 'p9', publisherName: 'RT-W9' }),
        ];
        const named = renderToStaticMarkup(
            <WayList t={t} locale="en" ways={wayRows({ t, locale: 'en', routes, activeId: undefined, fileOf: fileNames(t, routes), nowMs: 0 })} />,
        );
        expect(named.match(/data-testid="way-file"/g)?.length).toBe(2);
        expect(named).toContain('RT-W8');
        expect(named).toContain('RT-W9');
        const bare = renderToStaticMarkup(<WayList t={t} locale="en" ways={wayRows({ t, locale: 'en', routes, activeId: undefined, nowMs: 0 })} />);
        expect(bare).not.toContain('way-file');
    });
});

describe('TriedList and TryingSteps', () => {
    it('a red cross only for a way that failed; a stopped one is a hollow ring', () => {
        const rows = triedRows(
            t,
            [
                { routeId: 'r1', family: 'vless-reality', result: 'carried', category: '' },
                { routeId: 'r2', family: 'tuic', result: 'stopped', category: '' },
                { routeId: 'r3', family: 'hysteria2', result: 'not_carrying', category: 'udp_no_reply' },
            ],
            undefined,
        );
        const html = renderToStaticMarkup(<TriedList rows={rows} />);
        expect(html).toContain('data-tried-glyph="ok"');
        expect(html).toContain('data-tried-glyph="none"');
        expect(html).toContain('data-tried-glyph="bad"');
        expect(html.match(/data-state="bad"/g)?.length).toBe(1);
    });
    it('steps only when the engine said where it is', () => {
        expect(renderToStaticMarkup(<TryingSteps fact={{ text: 'x' }} />)).toBe('');
        expect(renderToStaticMarkup(<TryingSteps fact={{ text: 'x', index: 2, total: 4 }} />)).toContain('data-testid="trying-steps"');
    });
});

const file = (routes: RouteDisplayRow[]): PublisherTreeRow =>
    ({
        publisherId: 'pub',
        displayName: 'Test',
        trustLevel: 'trusted',
        revoked: false,
        cells: [{ routes }],
    }) as unknown as PublisherTreeRow;

describe('FileCard', () => {
    const card = (state: FileState) =>
        renderToStaticMarkup(
            <FileCard
                t={t}
                p={file([way('r1')])}
                state={state}
                summary="1 way"
                last
                onOpen={() => {}}
            />,
        );
    it('a filled green disc only for the file in use; "works here" is the outline', () => {
        expect(card('in_use')).toMatch(/data-state="ok"(?! data-variant)/);
        expect(card('in_use')).not.toContain('data-variant="outline"');
        expect(card('works')).toContain('data-variant="outline"');
        expect(card('untried')).not.toContain('data-state="ok"');
        expect(card('untried')).toContain('data-state="none"');
    });
    it('draws no family chips on the card (CALM-TEXT, L14): the sheet lists the ways', () => {
        const html = renderToStaticMarkup(
            <FileCard
                t={t}
                p={file([way('r1', { measured: { grade: 'good', samples: 1, carried: 1, failed: 0 } })])}
                state="works"
                summary="1 way"
                last
                onOpen={() => {}}
            />,
        );
        expect(html).not.toContain('data-family-tag');
        expect(html).not.toContain('VLESS Reality');
    });
});

describe('WayRow', () => {
    let rig: Rig;
    beforeAll(() => {
        rig = createRig();
    });
    afterEach(async () => {
        await rig.unmountAll();
    });
    const r = way('r1', { routeNickname: 'r1', measured: { grade: 'good', setupMs: 400, samples: 3, carried: 3, failed: 0 } });
    const el = (state: WayState, over: Partial<Parameters<typeof WayRow>[0]> = {}) => (
        <WayRow
            t={t}
            locale="en"
            r={r}
            title={wayTitles(t, [r]).get('r1')!}
            state={state}
            open
            onToggle={() => {}}
            pinned={false}
            chosenByDaal={false}
            busy={false}
            onUseOnly={() => {}}
            onBackToAuto={() => {}}
            last
            {...over}
        />
    );
    it('no "Use only this way" for an unusable, resting or in-use way', () => {
        for (const s of ['unsupported', 'resting', 'in_use'] as WayState[]) {
            expect(renderToStaticMarkup(el(s))).not.toContain('data-button="way-use-only"');
        }
        expect(renderToStaticMarkup(el('good'))).toContain('data-button="way-use-only"');
    });
    it('never prints "r1" as a name, and no route id without developer tools', () => {
        const html = renderToStaticMarkup(el('good'));
        expect(html).not.toContain('Name in the file');
        expect(html).not.toMatch(/>r1</);
        const dev = renderToStaticMarkup(el('good', { dev: <code>r1</code> }));
        expect(dev).toContain('<code>r1</code>');
    });
    it('an opened way: one line about the way and the tries, no repeated grade, time, score or hint (CALM-TEXT)', () => {
        const text = renderToStaticMarkup(el('good')).replace(/<[^>]+>/g, '');
        expect(text).toContain(t('files.way.facts.tries'));
        expect(text).toContain('3 of 3 worked');
        for (const gone of ['On this network', 'Connects in', 'Score', 'won’t switch', "won't switch", 'switches your connection']) {
            expect(text, gone).not.toContain(gone);
        }
    });
    it('says it connects now when another way is up', () => {
        expect(renderToStaticMarkup(el('good', { otherConnected: true }))).toContain('Connect with only this way');
        expect(renderToStaticMarkup(el('good'))).toContain('Use only this way');
    });
    it('pinned: "Back to automatic", and it calls back', async () => {
        let back = 0;
        const m = await rig.mount(el('in_use', { pinned: true, onBackToAuto: () => back++ }));
        expect(byAttr(m.container, 'data-button', 'way-use-only')).toBeNull();
        await rig.click(byText(m.container, 'Back to automatic'));
        expect(back).toBe(1);
    });
});
