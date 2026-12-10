// Two relays' files on one phone (2026-12-10): both packs number their
// routes r1, r2, …, and the engine keeps the second one's under its own
// ids. The Files tab keeps them as two files even when they share a
// name, and Remove file takes only its own.
import { describe, expect, it } from 'vitest';
import { buildPublisherTree, followOpenFile, subKey } from '../contract/derive_tree';
import type { RouteDisplayRow, SubscriptionRow } from '../contract/D2Contract';
import { removeFile } from './removeFile';

const NT = 'aa11';
const RT = 'bb22';
const DEVICE = 'dd44';
// What AddSheet and PasteList store for a web subscription
// (syntheticSubscriptionFingerprint): never the device's key, although
// the routes its refresh imports are signed with it.
const SUB_ID = 'sub:0123456789abcdef';

function route(id: string, publisherId: string, publisherName: string, over: Partial<RouteDisplayRow> = {}): RouteDisplayRow {
    return {
        routeId: id,
        publisherId,
        publisherName,
        routeNickname: id,
        trustClass: 'pinned',
        family: 'vless-reality',
        familyMaturity: 'stable',
        inCooldown: false,
        ...(publisherId === DEVICE ? { pastedByYou: true } : {}),
        ...over,
    };
}

function sub(over: Partial<SubscriptionRow>): SubscriptionRow {
    return {
        subscriptionId: 'sub-1',
        publisherId: SUB_ID,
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

    it('a web subscription goes to the file of its routes, under the device key, not to a relay of its name', () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'Relay'), route('s1', DEVICE, 'Relay')],
            [sub({ displayName: 'Relay' })],
            [],
            () => '',
        );
        expect(tree).toHaveLength(2);
        expect(tree.find((p) => p.publisherId === DEVICE)!.subscription?.subscriptionId).toBe('sub-1');
        expect(tree.find((p) => p.publisherId === NT)!.subscription).toBeUndefined();
    });

    it('a subscription under its own publisher id goes to that file', () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'Relay'), route('ns/r1', RT, 'Relay')],
            [sub({ displayName: 'Relay', publisherId: RT.toUpperCase() })],
            [],
            () => '',
        );
        expect(tree.find((p) => p.publisherId === RT)!.subscription?.subscriptionId).toBe('sub-1');
        expect(tree.find((p) => p.publisherId === NT)!.subscription).toBeUndefined();
    });

    it('a subscription whose first refresh has not landed still has a card', () => {
        const tree = buildPublisherTree([], [sub({})], [], () => '');
        expect(tree).toHaveLength(1);
        expect(tree[0].publisherId).toBe('');
        expect(tree[0].subscription?.subscriptionId).toBe('sub-1');
    });

    it('a pending subscription whose name a relay\'s file carries gets its own card', () => {
        const tree = buildPublisherTree([route('r1', NT, 'Relay')], [sub({ displayName: 'Relay' })], [], () => '');
        expect(tree).toHaveLength(2);
        expect(tree.find((p) => p.publisherId === NT)!.subscription).toBeUndefined();
        const own = tree.find((p) => p.subscription)!;
        expect(own.publisherId).toBe('');
        expect(own.routeCount).toBe(0);
    });

    it('each subscription goes to one card, the newest first', () => {
        const older = sub({ subscriptionId: 'sub-old', lastGoodRefreshBucket: '2026-12-01T10:00:00Z', lastRefreshBucket: '2026-12-01T10:00:00Z' });
        const tree = buildPublisherTree([route('s1', DEVICE, 'My sub')], [older, sub({})], [], () => '');
        expect(tree).toHaveLength(2);
        expect(tree.find((p) => p.routeCount === 1)!.subscription?.subscriptionId).toBe('sub-1');
        expect(tree.find((p) => p.routeCount === 0)!.subscription?.subscriptionId).toBe('sub-old');
    });

    it('a subscription\'s card keeps its key before and after its first refresh', () => {
        const before = buildPublisherTree([], [sub({})], [], () => '');
        const after = buildPublisherTree([route('s1', DEVICE, 'My sub')], [sub({})], [], () => '');
        expect(before[0].fileKey).toBe(subKey('sub-1'));
        expect(after).toHaveLength(1);
        expect(after[0].fileKey).toBe(before[0].fileKey);
        expect(followOpenFile(after, { displayName: 'My sub', subscriptionId: 'sub-1' })).toBe(before[0].fileKey);
    });

    it('an open sheet follows its file to a new key, and closes when the name is not one card', () => {
        const before = buildPublisherTree([route('r1', NT, 'Relay')], [], [], () => '');
        const after = buildPublisherTree([route('r1', RT, 'Relay')], [], [], () => '');
        expect(after.some((p) => p.fileKey === before[0].fileKey)).toBe(false);
        expect(followOpenFile(after, { displayName: 'Relay' })).toBe(after[0].fileKey);
        const two = buildPublisherTree([route('r1', RT, 'Relay'), route('ns/r1', NT, 'Relay')], [], [], () => '');
        expect(followOpenFile(two, { displayName: 'Relay' })).toBeNull();
        expect(followOpenFile(after, null)).toBeNull();
    });

    it('a relay\'s routes and its quarantined copies under another name are two cards; the copies say so', () => {
        // The test phone (G2): RT's file imported again beside the copy an
        // old build saved under NT's id. The engine removes the copy on
        // that import; before it, the copy is its own card.
        const tree = buildPublisherTree(
            [route('r4', NT, 'RT-1.7.0', { family: 'naive', needsNewFile: true }), route('r1', NT, 'NT'), route('ns/r1', RT, 'RT-1.7.0')],
            [],
            [],
            () => '',
        );
        expect(tree.filter((p) => p.displayName === 'RT-1.7.0')).toHaveLength(2);
        const after = buildPublisherTree([route('r1', NT, 'NT'), route('ns/r1', RT, 'RT-1.7.0')], [], [], () => '');
        expect(after.filter((p) => p.displayName === 'RT-1.7.0')).toHaveLength(1);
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

    it('a subscription\'s file ends the subscription and never removes the device\'s own key', async () => {
        const tree = buildPublisherTree([route('s1', DEVICE, 'My sub'), route('r1', NT, 'My sub')], [sub({})], [], () => '');
        const s = tree.find((p) => p.publisherId === DEVICE)!;
        const { c, calls } = fakeContract();
        await removeFile(c, s, tree, null);
        expect(calls).toEqual(['route:s1', 'sub:sub-1']);
    });

    it('pasted links alone never remove the device\'s own key', async () => {
        const tree = buildPublisherTree([route('p1', DEVICE, 'Pasted links')], [], [], () => '');
        const { c, calls } = fakeContract();
        await removeFile(c, tree[0], tree, null);
        expect(calls).toEqual(['route:p1']);
    });

    it('keeps the publisher another file still holds a live route of', async () => {
        const tree = buildPublisherTree([route('r1', NT, 'NT'), route('x1', NT, 'NT second')], [], [], () => '');
        const nt = tree.find((p) => p.displayName === 'NT')!;
        const { c, calls } = fakeContract();
        await removeFile(c, nt, tree, null);
        expect(calls).toEqual(['route:r1']);
    });

    it('another relay\'s quarantined copies under this publisher do not keep it: the engine keeps their card, the pin goes', async () => {
        const tree = buildPublisherTree(
            [route('r1', NT, 'NT'), route('r3', NT, 'RT', { needsNewFile: true })],
            [],
            [],
            () => '',
        );
        const nt = tree.find((p) => p.displayName === 'NT')!;
        const { c, calls } = fakeContract();
        await removeFile(c, nt, tree, null);
        // The publisher delete keeps r3 (its quarantine owner is RT:
        // routestore DeletePublisher) and drops NT's pin, so no removed
        // relay stays pinned once RT's file clears r3.
        expect(calls).toEqual(['route:r1', `publisher:${NT}`]);
        // The copies' card, removed on its own, asks for the publisher
        // too; the engine has nothing left of it by then.
        const left = buildPublisherTree([route('r3', NT, 'RT', { needsNewFile: true })], [], [], () => '');
        const more = fakeContract();
        await removeFile(more.c, left[0], left, null);
        expect(more.calls).toEqual(['route:r3', `publisher:${NT}`]);
    });

    it('a live route of the publisher on another card still keeps it', async () => {
        const tree = buildPublisherTree([route('r1', NT, 'NT'), route('r2', NT, 'NT old name')], [], [], () => '');
        const nt = tree.find((p) => p.displayName === 'NT')!;
        const { c, calls } = fakeContract();
        await removeFile(c, nt, tree, null);
        expect(calls).toEqual(['route:r1']);
    });

    it('a subscription with no publisher yet removes only the subscription', async () => {
        const tree = buildPublisherTree([], [sub({})], [], () => '');
        const { c, calls } = fakeContract();
        await removeFile(c, tree[0], tree, null);
        expect(calls).toEqual(['sub:sub-1']);
    });
});
