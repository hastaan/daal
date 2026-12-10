// replaceHeldCard.ts — the way out of `pack_held_by_other_card`.
//
// The engine refuses a file whose relay is already on this phone under
// another publisher's card (core/trust route_ids.go): a label or a pack
// id is not proof of whose routes those are, so nothing is moved on its
// own. It says so, and names the card (`HeldBy`), only for a file whose
// signer this phone already trusts; any other file keeps the warning
// that the key does not match (bundle/go/importer ImportReplacing).
//
// The person may choose to replace that card. The engine kept the
// refused file's bytes (whichever lane they came by, a scanned code
// too), and `resolveTrustPrompt(fingerprint, DECISION_REPLACE)` puts
// them in the card's place: every check of an import runs again, and
// the card is removed only once the file is saved. A refusal or an
// error leaves it where it is. Nothing here runs without that choice.

import type { D2Contract, PublisherTreeRow, TrustDecision } from '../contract/D2Contract';
import { KIND_REJECTED, KIND_TRUST_PROMPT_NEEDED, parseVerdict, type HeldBy } from './importVerdict';
import { runningRouteId } from './activeRoute';

/** `resolveTrustPrompt`'s answer for "Replace" (core/abi DecisionReplace). */
export const DECISION_REPLACE: TrustDecision = 3;

/** The card on the screen that holds the route the verdict names; else
 *  the card of that publisher and label; null when neither is listed.
 *  A card of links pasted on this phone is never offered: its key is
 *  the one this phone shares with. */
export function heldCard(tree: readonly PublisherTreeRow[], held: HeldBy | null | undefined): PublisherTreeRow | null {
    if (!held) return null;
    const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();
    const card =
        tree.find((p) => p.cells.some((c) => c.routes.some((r) => r.routeId === held.RouteID))) ??
        tree.find((p) => same(p.publisherId, held.PublisherID) && p.displayName === held.Label) ??
        null;
    if (card && card.cells.some((c) => c.routes.some((r) => r.pastedByYou === true))) return null;
    return card;
}

/** Put the file the engine kept for `fingerprint` in place of the card
 *  `held` names. Returns the verdict JSON, or null when the engine kept
 *  no file (it restarted, or it was answered already): then nothing was
 *  removed, and the caller adds the file again the ordinary way. When
 *  the file went in and the way in use was one of that card's, the
 *  tunnel is dropped, as Remove file drops it. */
export async function replaceHeldCard(
    contract: Pick<D2Contract, 'listPublishers' | 'connectionSummary' | 'disconnect' | 'resolveTrustPrompt'>,
    fingerprint: string,
    held: HeldBy,
): Promise<string | null> {
    const card = heldCard(await contract.listPublishers().catch(() => []), held);
    const ids = card ? card.cells.flatMap((c) => c.routes.map((r) => r.routeId)) : [];
    const summary = await contract.connectionSummary().catch(() => null);
    const running = summary ? runningRouteId(summary) : null;
    let raw: string;
    try {
        raw = await contract.resolveTrustPrompt(fingerprint, DECISION_REPLACE);
    } catch {
        return null;
    }
    const v = parseVerdict(raw);
    if (!v) return null;
    const added = v.Kind !== KIND_REJECTED && v.Kind !== KIND_TRUST_PROMPT_NEEDED;
    if (added && running !== null && ids.includes(running)) {
        await contract.disconnect().catch(() => {});
    }
    return raw;
}
