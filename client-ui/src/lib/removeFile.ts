import type { D2Contract, PublisherTreeRow } from '../contract/D2Contract';

/** Remove one file from this device: its own routes, its subscription,
 *  and its publisher only when no other file on the screen still holds a
 *  live route of that publisher. A card that needs a new file does not
 *  hold it: its rows are usually ANOTHER relay's, set aside under this
 *  publisher's id by an old build (core/trust owner_repair.go), and the
 *  engine's publisher delete keeps those rows as that relay's card while
 *  the publisher's pin goes (routestore DeletePublisher). So no relay
 *  the person removed stays pinned with no card left to remove it. Links made on this device
 *  and a subscription's routes are under the device's own sharing key
 *  (`pastedByYou`): that publisher is never removed. Two files never go
 *  together because they share a name or a publisher.
 *
 *  The tunnel is dropped ONLY if the live route is one of this file's:
 *  tidying up file B must not kill a working tunnel through file A. */
export async function removeFile(
    contract: Pick<D2Contract, 'disconnect' | 'routeDelete' | 'subscriptionRemove' | 'publisherDelete'>,
    p: PublisherTreeRow,
    tree: readonly PublisherTreeRow[],
    activeRouteId: string | null,
): Promise<void> {
    const routes = p.cells.flatMap((c) => c.routes);
    const ids = routes.map((r) => r.routeId);
    if (activeRouteId !== null && ids.includes(activeRouteId)) {
        await contract.disconnect().catch(() => {});
    }
    for (const id of ids) {
        await contract.routeDelete(id);
    }
    if (p.subscription) {
        await contract.subscriptionRemove(p.subscription.subscriptionId);
    }
    if (p.publisherId === '' || routes.some((r) => r.pastedByYou === true)) return;
    const same = (id: string) => id.toLowerCase() === p.publisherId.toLowerCase();
    const heldElsewhere = tree.some(
        (o) =>
            o.fileKey !== p.fileKey &&
            o.cells.some((c) => c.routes.some((r) => same(r.publisherId) && r.needsNewFile !== true)),
    );
    if (!heldElsewhere) {
        await contract.publisherDelete(p.publisherId);
    }
}
