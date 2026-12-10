// replaceHeldCard.ts — the way out of `pack_held_by_other_card`.
//
// The engine refuses a file whose relay is already on this phone under
// another publisher's card (core/trust route_ids.go): a label or a pack
// id is not proof of whose routes those are, so nothing is moved on its
// own. The verdict names the card (`HeldBy`). The person may choose to
// replace it: the card goes exactly as "Remove file" takes it
// (lib/removeFile.ts), and the same file is added again. Nothing here
// runs without that choice.

import type { D2Contract, PublisherTreeRow } from '../contract/D2Contract';
import type { HeldBy } from './importVerdict';
import { removeFile } from './removeFile';
import { runningRouteId } from './activeRoute';

/** The card on the screen that holds the route the verdict names; else
 *  the card of that publisher and label; null when neither is listed. */
export function heldCard(tree: readonly PublisherTreeRow[], held: HeldBy | null | undefined): PublisherTreeRow | null {
    if (!held) return null;
    const byRoute = tree.find((p) => p.cells.some((c) => c.routes.some((r) => r.routeId === held.RouteID)));
    if (byRoute) return byRoute;
    const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
    return tree.find((p) => same(p.publisherId, held.PublisherID) && p.displayName === held.Label) ?? null;
}

/** Remove the card the verdict names, as Remove file does, then add the
 *  file again (`retry`). The card is looked up afresh, so what goes is
 *  what the list holds now; when it is no longer there nothing is
 *  removed and the file is simply added again. Returns whether a card
 *  was removed. */
export async function replaceHeldCard(
    contract: Pick<D2Contract, 'listPublishers' | 'connectionSummary' | 'disconnect' | 'routeDelete' | 'subscriptionRemove' | 'publisherDelete'>,
    held: HeldBy,
    retry: () => Promise<void>,
): Promise<boolean> {
    const tree = await contract.listPublishers();
    const card = heldCard(tree, held);
    if (card) {
        const summary = await contract.connectionSummary().catch(() => null);
        await removeFile(contract, card, tree, summary ? runningRouteId(summary) : null);
    }
    await retry();
    return card !== null;
}
