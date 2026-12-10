import { describe, expect, it } from 'vitest';
import type { PublisherTreeRow } from '../contract/D2Contract';
import { heldCard, replaceHeldCard } from './replaceHeldCard';

function card(publisherId: string, displayName: string, ids: string[]): PublisherTreeRow {
    return {
        fileKey: `${publisherId}|${displayName}`,
        publisherId,
        displayName,
        cells: [{ routes: ids.map((routeId) => ({ routeId, publisherId })) }],
    } as unknown as PublisherTreeRow;
}

describe('heldCard', () => {
    const tree = [card('aa11', 'Relay', ['r1']), card('AA11', 'Relay 2', ['r9']), card('bb22', 'Relay', ['ns/r1'])];

    it('is the card that lists the route the verdict names', () => {
        expect(heldCard(tree, { PublisherID: 'aa11', Label: 'Relay', RouteID: 'r9' })?.displayName).toBe('Relay 2');
    });

    it('else the card of that publisher and label', () => {
        expect(heldCard(tree, { PublisherID: 'AA11', Label: 'Relay', RouteID: 'gone' })?.fileKey).toBe('aa11|Relay');
    });

    it('else none: never a card of another publisher with the same name', () => {
        expect(heldCard(tree, { PublisherID: 'cc33', Label: 'Relay', RouteID: 'gone' })).toBeNull();
        expect(heldCard(tree, null)).toBeNull();
    });
});

describe('replaceHeldCard', () => {
    const HELD = { PublisherID: 'aa11', Label: 'Relay', RouteID: 'r1' };
    function contract(tree: PublisherTreeRow[], answer: () => Promise<string>, running = 'r2') {
        const calls: string[] = [];
        return {
            calls,
            c: {
                listPublishers: async () => tree,
                connectionSummary: async () => ({ state: 'connected', activeRoute: { routeId: running } }) as never,
                disconnect: async () => void calls.push('disconnect'),
                resolveTrustPrompt: async (fp: string, d: number) => {
                    calls.push(`resolve:${fp}:${d}`);
                    return answer();
                },
            },
        };
    }
    const tree = () => [card('aa11', 'Relay', ['r1', 'r2']), card('bb22', 'Relay', ['ns/r1'])];

    it('asks the engine to put the kept file in that card\'s place; the way in use was that card\'s, so the tunnel drops', async () => {
        const { c, calls } = contract(tree(), async () => JSON.stringify({ Kind: 0, Fingerprint: 'bb22' }));
        const raw = await replaceHeldCard(c, 'bb22', HELD);
        expect(JSON.parse(raw!).Kind).toBe(0);
        expect(calls).toEqual(['resolve:bb22:3', 'disconnect']);
    });

    it('a refusal: the engine removed nothing, and the tunnel stays', async () => {
        const refused = JSON.stringify({ Kind: 3, Reason: 'pack_held_by_other_card', Fingerprint: 'bb22', HeldBy: { PublisherID: 'cc33', Label: 'X', RouteID: 'x1' } });
        const { c, calls } = contract(tree(), async () => refused);
        expect(await replaceHeldCard(c, 'bb22', HELD)).toBe(refused);
        expect(calls).toEqual(['resolve:bb22:3']);
    });

    it('a way of another card in use: no disconnect', async () => {
        const { c, calls } = contract(tree(), async () => JSON.stringify({ Kind: 0 }), 'ns/r1');
        await replaceHeldCard(c, 'bb22', HELD);
        expect(calls).not.toContain('disconnect');
    });

    it('the engine kept no file: null, nothing else happens', async () => {
        for (const answer of [async () => Promise.reject(new Error('abi: no file waiting')), async () => '']) {
            const { c, calls } = contract(tree(), answer);
            expect(await replaceHeldCard(c, 'bb22', HELD)).toBeNull();
            expect(calls).toEqual(['resolve:bb22:3']);
        }
    });
});

describe('heldCard and pasted links', () => {
    it('never offers the card of links pasted on this phone', () => {
        const mine = card('dd44', 'Mine', ['p1']);
        (mine.cells[0].routes[0] as { pastedByYou?: boolean }).pastedByYou = true;
        expect(heldCard([mine], { PublisherID: 'dd44', Label: 'Mine', RouteID: 'p1' })).toBeNull();
    });
});
