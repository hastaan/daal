// Two relays' files on one phone (2026-12-10): both packs number their
// routes r1, r2, …, and the engine keeps the second one's under its own
// ids. The Files tab keeps them as two files even when they share a
// name, and Remove file takes only its own.
import { describe, expect, it } from 'vitest';
import { buildPublisherTree } from '../contract/derive_tree';
import type { RouteDisplayRow, SubscriptionRow } from '../contract/D2Contract';
import { removeFile } from './removeFile';

function route(id: string, publisherId: string, publisherName: string): RouteDisplayRow {
    return {
        routeId: id,
        publisherId,
        publisherName,
        routeNickname: id,
        trustClass: 'pinned',
        family: 'vless-reality',
        familyMaturity: 'stable',
        inCooldown: false,
    };
}

const NT = 'aa11';
const RT = 'bb22';
const DEVICE = 'dd44';

function sub(over: Partial<SubscriptionRow>): SubscriptionRow {
    return {
        subscriptionId: 'sub-1',
        publisherId: DEVICE,
        displayName: 'My sub',
        profileTitle: '',
        lastRefreshBucket: '2026-12-10T10:00:00Z',
        lastRefreshOutcome: 'ok',
        lastGoodRefreshBucket: '2026-12-10T10:00:00Z',
        ...over,
    };
}

function fakeContract() {
    const calls: string[] = [];
    return {
        calls,
        c: {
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

describe('buildPublisherTree: one card per file', () => {
    it('two publishers with the same name stay two files', () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'Relay'), route('r2', NT, 'Relay'), route('ns1/r1', RT, 'Relay')],
            [],
            [],
            () => '',
        );
        expect(tree).toHaveLength(2);
        expect(new Set(tree.map((p) => p.fileKey)).size).toBe(2);
        const nt = tree.find((p) => p.publisherId === NT)!;
        const rt = tree.find((p) => p.publisherId === RT)!;
        expect(nt.routeCount).toBe(2);
        expect(rt.routeCount).toBe(1);
    });

    it('a subscription and pasted links made on this device stay two files', () => {
        const tree = buildPublisherTree(
            [route('s1', DEVICE, 'My sub'), route('p1', DEVICE, 'Pasted links')],
            [sub({})],
            [],
            () => '',
        );
        expect(tree).toHaveLength(2);
        const s = tree.find((p) => p.displayName === 'My sub')!;
        const p = tree.find((p) => p.displayName === 'Pasted links')!;
        expect(s.subscription?.subscriptionId).toBe('sub-1');
        expect(p.subscription).toBeUndefined();
        expect(s.publisherId).toBe(DEVICE);
        expect(p.publisherId).toBe(DEVICE);
    });

    it('a subscription goes only to the file of its publisher when two share its name', () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'Relay'), route('s1', DEVICE, 'Relay')],
            [sub({ displayName: 'Relay' })],
            [],
            () => '',
        );
        expect(tree.find((p) => p.publisherId === DEVICE)!.subscription?.subscriptionId).toBe('sub-1');
        expect(tree.find((p) => p.publisherId === NT)!.subscription).toBeUndefined();
    });

    it('a subscription whose first refresh has not landed still has a card', () => {
        const tree = buildPublisherTree([], [sub({})], [], () => '');
        expect(tree).toHaveLength(1);
        expect(tree[0].publisherId).toBe('');
        expect(tree[0].subscription?.subscriptionId).toBe('sub-1');
    });
});

describe('removeFile', () => {
    it('removes only its own routes, and the publisher when no other file holds it', async () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'Relay'), route('r2', NT, 'Relay'), route('ns1/r1', RT, 'Relay')],
            [],
            [],
            () => '',
        );
        const rt = tree.find((p) => p.publisherId === RT)!;
        const { c, calls } = fakeContract();
        await removeFile(c, rt, tree, 'r1');
        expect(calls).toEqual(['route:ns1/r1', `publisher:${RT}`]);
    });

    it('drops the tunnel only when the live route is the file\'s own', async () => {
        const tree = buildPublisherTree([route('r1', NT, 'NT'), route('ns1/r1', RT, 'RT')], [], [], () => '');
        const nt = tree.find((p) => p.publisherId === NT)!;
        const { c, calls } = fakeContract();
        await removeFile(c, nt, tree, 'r1');
        expect(calls).toEqual(['disconnect', 'route:r1', `publisher:${NT}`]);
    });

    it('keeps the publisher another file on this device still holds', async () => {
        const tree = buildPublisherTree(
            [route('s1', DEVICE, 'My sub'), route('p1', DEVICE, 'Pasted links')],
            [sub({})],
            [],
            () => '',
        );
        const s = tree.find((p) => p.displayName === 'My sub')!;
        const { c, calls } = fakeContract();
        await removeFile(c, s, tree, null);
        expect(calls).toEqual(['route:s1', 'sub:sub-1']);
    });

    it('a subscription with no publisher yet removes only the subscription', async () => {
        const tree = buildPublisherTree([], [sub({})], [], () => '');
        const { c, calls } = fakeContract();
        await removeFile(c, tree[0], tree, null);
        expect(calls).toEqual(['sub:sub-1']);
    });
});
