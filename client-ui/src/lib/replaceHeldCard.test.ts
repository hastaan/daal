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
    function contract(tree: PublisherTreeRow[]) {
        const calls: string[] = [];
        return {
            calls,
            c: {
                listPublishers: async () => tree,
                connectionSummary: async () => ({ state: 'disconnected' }) as never,
                disconnect: async () => void calls.push('disconnect'),
                routeDelete: async (id: string) => void calls.push(`route:${id}`),
                subscriptionRemove: async (id: string) => void calls.push(`sub:${id}`),
                publisherDelete: async (id: string) => {
                    calls.push(`publisher:${id}`);
                    return 0;
                },
            },
        };
    }

    it('removes that card only, then adds the file again', async () => {
        const { c, calls } = contract([card('aa11', 'Relay', ['r1', 'r2']), card('bb22', 'Relay', ['ns/r1'])]);
        const removed = await replaceHeldCard(c, { PublisherID: 'aa11', Label: 'Relay', RouteID: 'r1' }, async () => void calls.push('retry'));
        expect(removed).toBe(true);
        expect(calls).toEqual(['route:r1', 'route:r2', 'publisher:aa11', 'retry']);
    });

    it('a card that is gone already: nothing is removed, the file is added again', async () => {
        const { c, calls } = contract([card('bb22', 'Relay', ['ns/r1'])]);
        const removed = await replaceHeldCard(c, { PublisherID: 'aa11', Label: 'Relay', RouteID: 'r1' }, async () => void calls.push('retry'));
        expect(removed).toBe(false);
        expect(calls).toEqual(['retry']);
    });
});
