// derive_tree.ts — client-side aggregator that turns the engine's flat
// `availableRoutes` + `subscriptionList` projection into the
// publisher-rooted tree the new Network page renders.
//
// This lives in the contract layer because both backends (tauri.ts and
// harness.ts) share the same derivation rules. Until the engine grows
// a dedicated `list_publishers` aggregator (deferred to a follow-up),
// this function is the single source of truth for the tree shape.

import { familyHere } from '../lib/measured';
import type {
    BurnpressureVerdict,
    CellRow,
    FamilyChip,
    FamilyMaturity,
    PublisherTreeRow,
    RouteDisplayRow,
    SkippedFamilyRow,
    SourceKind,
    SubscriptionRow,
} from './D2Contract';

// Taxonomy mirror of core/routestore/family.go's `familyMaturity` map.
//
// This mirrors the WHOLE map, not just one bucket of it. The previous
// version listed only the experimental families and answered a boolean
// question ("is this experimental?"). That made every family missing
// from the list — including tuic, shadowsocks, tor-bridge, wireguard
// and amneziawg, all of which the Go table then wrongly graded Stable —
// render as a fully-supported family with no badge whatsoever. Three of
// those five cannot be expressed in the config the engine builds at all.
//
// A family absent from this map is `unhandled`, matching
// routestore.FamilyMaturity's default for an unknown key. Adding a
// family here without adding it there (or vice versa) is a drift bug;
// the Go side is the source of truth.
const FAMILY_MATURITY: Record<string, FamilyMaturity> = {
    // The four field-proven tiers: mintable by the publisher AND
    // dialable by the shipped engine.
    'vless-reality': 'stable',
    naive: 'stable',
    'websocket-tls': 'stable',
    hysteria2: 'stable',

    // Wave 5 built the whole tuic chain: an opt-in tuic-in inbound on
    // the box, per-recipient uuid+password, 8443/udp in both firewalls
    // on relays that serve it, a client outbound the strict parser
    // accepts, rotation. So "no publisher path mints it" — the reason
    // this entry used to give — is no longer true.
    //
    // It stays experimental, and in Iran it is worth approximately
    // nothing: 8443 is outside the 53/80/443 egress whitelist, and it
    // is UDP, which the adversary document names for complete and
    // permanent blocking — the same rule that takes hysteria2. What it
    // buys is a differently-shaped QUIC handshake on networks where UDP
    // still works. Nothing user-visible may imply a new way through.
    tuic: 'experimental',

    // Wave 5: shadowsocks (2022-blake3-aes-128-gcm only). The whole
    // chain exists now — box inbound with per-recipient uPSKs, both
    // firewalls, a client outbound the engine accepts, rotation — so
    // the old "nothing mints it" reason no longer applies.
    //
    // Still experimental, and the badge must not be read as a ranking.
    // It has carried no real traffic, and its value is not strength: it
    // is the only family with no TLS handshake, so it fails
    // INDEPENDENTLY of vless-reality / websocket-tls / naive when a
    // nested-TLS classifier comes for them. On its own it is the
    // best-studied target of entropy classifiers. See
    // network.family.shadowsocks.help, which is what the user reads.
    shadowsocks: 'experimental',

    // Wave 5: anytls. Whole chain exists — the engine registers the
    // outbound unconditionally, the publisher mints per-recipient
    // credentials, the box serves an anytls-in inbound, relayports
    // assigns it a port. Experimental only because nothing has dialled
    // one on a device yet.
    anytls: 'experimental',

    // Wave 5: wireguard became expressible. core/engine/config.go grew
    // the `endpoints[]` slot sing-box needs and the importer emits a
    // real endpoint object instead of the 1.x outbound shape sing-box
    // removed. Experimental, and the badge must not borrow AmneziaWG's
    // Iran track record: plain WireGuard is a named immediate-block
    // target there, and it is all this build can dial.
    wireguard: 'experimental',

    // amneziawg STAYS unsupported. sing-box 1.13.12 contains no
    // AmneziaWG code at all, so there is nowhere to put the Jc/S1/H1..H4
    // obfuscation parameters that ARE the family; an amneziawg conf is
    // imported as a DOWNGRADED plain-wireguard route and labelled
    // `wireguard`, because WireGuard is what goes on the wire.
    amneziawg: 'unsupported',

    // tor-bridge: the CODE is dialable, the ARTIFACT is not, and the
    // badge is a claim about the artifact. Wave 5 made the importer
    // emit sing-box's real `tor` outbound (it emitted a nonexistent
    // "tor-bridge" type before) — but that outbound EXECS a tor binary,
    // and no build this repo can produce contains one: jniLibs carries
    // no libtor.so for any ABI and tools/build-tor-android.sh has never
    // been run. Every tor route therefore fails at config time on every
    // installable build, which is exactly `unsupported`.
    //
    // Flip to 'experimental' in the same commit that packages the
    // binaries, and flip core/routestore/family.go in that same commit
    // — check-family-maturity.mjs compares the two.
    'tor-bridge': 'unsupported',

    // Wave 5: the V3 families, all demoted experimental →
    // unsupported. sing-box 1.13.12 registers no outbound for any of
    // them, so "experimental" ("unproven, may fail") was the wrong
    // promise — the badge now says this build cannot dial it, which
    // is what `network.family.unsupported.help` tells the user.
    //
    // webtunnel and snowflake are Tor pluggable transports. The
    // capability IS reachable in this build — as a bridge line inside
    // a `tor-bridge` route — but the family VALUE has no dialer, so a
    // pack declaring transport_family "webtunnel" loses where the same
    // bridge declared as "tor-bridge" connects.
    //
    // masque, psiphon and conjure are structural: no masque server
    // exists in sing-box 1.13.12; psiphon is a third party's
    // proprietary network you hand off to rather than host; conjure
    // needs a cooperating ISP running a refraction station. See the
    // enum doc comments in bundle/go/bundle/types.go.
    //
    // transport_module has a real wazero runtime and no production
    // caller for core/wasm.Dial; lifeline_relay has no package at all.
    webtunnel: 'unsupported',
    snowflake: 'unsupported',
    masque: 'unsupported',
    psiphon: 'unsupported',
    conjure: 'unsupported',
    transport_module: 'unsupported',
    lifeline_relay: 'unsupported',

    // V0 forward-compat slot.
    other: 'unhandled',
};

function maturityOf(family: string): FamilyMaturity {
    return FAMILY_MATURITY[family] ?? 'unhandled';
}

// Naming-only: pick a sourceKind from the raw RouteDisplayRow. Real
// engine source_type values would come from the routestore but the
// flat projection collapses everything; we infer.
//   - has a sourceName  → produced by a subscription
//   - publisherName looks like "Pasted" / "Imported"  → pasted
//   - everything else inherits from the trustClass (trusted/pinned → sbpx/sbp)
function inferSourceKind(routes: RouteDisplayRow[]): SourceKind {
    if (routes.length === 0) return 'pasted';
    const sourceNames = new Set(
        routes.map((r) => r.sourceName ?? '').filter(Boolean),
    );
    const allFromSub = sourceNames.size > 0 && routes.every((r) => !!r.sourceName);
    const someFromSub = sourceNames.size > 0;
    const trusted = routes.every((r) => r.trustClass === 'trusted');
    const pinned = routes.every(
        (r) => r.trustClass === 'pinned' || r.trustClass === 'trusted',
    );
    if (allFromSub) return 'subscription';
    if (someFromSub) return 'mixed';
    if (trusted) return 'sbpx';
    if (pinned) return 'sbp';
    return 'pasted';
}

function chipFor(
    family: string,
    routes: RouteDisplayRow[],
    skipped: Map<string, SkippedFamilyRow>,
): FamilyChip {
    // Only measured routes contribute a health number. Averaging in a
    // placeholder — or emitting 0 when there is nothing to average —
    // would fabricate a score, so an all-unmeasured family gets
    // `healthPct: undefined`. The number is a score, not a success
    // rate, and the chip no longer prints it as a percentage: it says
    // how many of the family's routes worked on this network (`here`)
    // and keeps the score, in words, for its tap-to-open text.
    const measured = routes.filter((r) => typeof r.healthPct === 'number');
    const totalPct = measured.reduce((acc, r) => acc + (r.healthPct ?? 0), 0);
    // `inCooldown` is itself measured-or-unknown: `undefined` must not
    // be counted as "not cooled", but it cannot be counted as cooled
    // either, so it simply does not contribute to the count.
    const cooledCount = routes.filter((r) => r.inCooldown === true).length;
    const skip = skipped.get(family);
    return {
        family,
        count: routes.length,
        healthPct:
            measured.length === 0
                ? undefined
                : Math.round(totalPct / measured.length),
        here: familyHere(routes),
        proven: routes.some((r) => r.proven === true),
        cooledCount: skip ? Math.max(cooledCount, 1) : cooledCount,
        // The engine's per-route `family_maturity` wins when present.
        // The table below is a MIRROR of the Go family table, and the
        // Go table describes the family in principle; the engine can
        // narrow it to what this artifact can actually dial (`naive`
        // without libcronet.so → unsupported). Preferring the mirror
        // would let a chip say "stable" over routes the row beneath it
        // labels unsupported.
        maturity: routes.find((r) => r.familyMaturity)?.familyMaturity
            ?? maturityOf(family),
        lastErrorTag: skip?.reasonTag,
    };
}

// M1 cell partitioning: every publisher gets a single synthetic
// "default" cell holding all of its routes. FRP-11 cells will become a
// real per-route attribute in M5; until then the page renders one cell
// per publisher without losing fidelity (the user sees the same family
// chips they would inside a real cell).
function cellsFor(
    routes: RouteDisplayRow[],
    skipped: Map<string, SkippedFamilyRow>,
    labelLookup: (cellIdFpHex: string) => string,
): CellRow[] {
    if (routes.length === 0) return [];
    // A route through Cloudflare is a websocket-tls route by family, but
    // not the same way in: it gets a chip of its own (viaCdn), after the
    // direct one, so the page can name it "WebSocket TLS · Cloudflare".
    const families = new Map<string, RouteDisplayRow[]>();
    for (const r of routes) {
        const key = r.viaCdn ? `${r.family}\u0000cdn` : r.family;
        const list = families.get(key) ?? [];
        list.push(r);
        families.set(key, list);
    }
    const chips: FamilyChip[] = [];
    for (const list of families.values()) {
        const chip = chipFor(list[0].family, list, skipped);
        chips.push(list[0].viaCdn ? { ...chip, viaCdn: true } : chip);
    }
    chips.sort((a, b) => a.family.localeCompare(b.family) || Number(!!a.viaCdn) - Number(!!b.viaCdn));
    return [
        {
            cellIdFpHex: 'default',
            label: labelLookup('default'),
            families: chips,
            routes,
        },
    ];
}

/** The fileKey of a file that carries a subscription. */
export function subKey(subscriptionId: string): string {
    return `sub\u0000${subscriptionId}`;
}

/** Where an open sheet goes when its fileKey is gone after a reload (a
 *  key rotation moved the file's routes to a new publisher id): the
 *  card of the same subscription, else the only card of the same name;
 *  null (close) when there is none or more than one. */
export function followOpenFile(
    tree: readonly PublisherTreeRow[],
    was: { displayName: string; subscriptionId?: string } | null,
): string | null {
    if (!was) return null;
    if (was.subscriptionId) {
        const bySub = tree.find((p) => p.subscription?.subscriptionId === was.subscriptionId);
        if (bySub) return bySub.fileKey;
    }
    const byName = tree.filter((p) => p.displayName === was.displayName);
    return byName.length === 1 ? byName[0].fileKey : null;
}

/** Build the publisher tree from the existing flat engine projections. */
export function buildPublisherTree(
    routes: RouteDisplayRow[],
    subs: SubscriptionRow[],
    skippedFamilies: SkippedFamilyRow[],
    labelLookup: (cellIdFpHex: string) => string,
): PublisherTreeRow[] {
    const skipMap = new Map<string, SkippedFamilyRow>();
    for (const s of skippedFamilies) skipMap.set(s.family, s);

    // Group routes by publisher id AND display name: a name alone joins
    // two relays' files that happen to share it (their routes then went
    // together on Remove file), and an id alone joins a subscription
    // with the pasted links made on the same device.
    const keyOf = (publisherId: string, name: string) => `${publisherId}\u0000${name}`;
    const groups = new Map<string, { name: string; publisherId: string; list: RouteDisplayRow[] }>();
    for (const r of routes) {
        const name = r.publisherName || '(unknown)';
        const key = keyOf(r.publisherId ?? '', name);
        const g = groups.get(key) ?? { name, publisherId: r.publisherId ?? '', list: [] };
        g.list.push(r);
        groups.set(key, g);
    }

    // A subscription goes to a file of its name whose routes it made:
    // one under its own publisher id, or one of links made on this
    // device (a web subscription keeps its 'sub:<hex>' id, while the
    // routes its refresh imports are signed with the device's own key,
    // so the ids never match). Two files that share a name with it, a
    // relay's and its own, do not both get it. The newest subscription
    // wins, each one goes to at most one file, and one that no file
    // takes gets a card of its own (its first refresh has not landed,
    // or every file of its name is someone else's).
    const time = (s: SubscriptionRow) => s.lastGoodRefreshBucket || s.lastRefreshBucket || '';
    const byNewest = [...subs].sort((a, b) => time(b).localeCompare(time(a)) || a.subscriptionId.localeCompare(b.subscriptionId));
    const subOf = new Map<string, SubscriptionRow>();
    const sameId = (a: string, b: string) => a !== '' && a.toLowerCase() === b.toLowerCase();
    for (const s of byNewest) {
        let pick: string | undefined;
        for (const [key, g] of groups) {
            if (g.name !== s.displayName || subOf.has(key)) continue;
            if (sameId(s.publisherId, g.publisherId)) {
                pick = key;
                break;
            }
            if (pick === undefined && g.list.length > 0 && g.list.every((r) => r.pastedByYou === true)) pick = key;
        }
        if (pick !== undefined) subOf.set(pick, s);
        else {
            const key = subKey(s.subscriptionId);
            groups.set(key, { name: s.displayName, publisherId: '', list: [] });
            subOf.set(key, s);
        }
    }

    const out: PublisherTreeRow[] = [];
    for (const [groupKey, { name, publisherId, list }] of groups) {
        const sub = subOf.get(groupKey);
        // A file with a subscription is keyed by it, before its first
        // refresh lands and after (its routes' publisher id appears
        // then), so an open sheet stays on it.
        const fileKey = sub ? subKey(sub.subscriptionId) : groupKey;
        const cells = cellsFor(list, skipMap, labelLookup);
        // Display heuristic for trust level (M1): trusted if every
        // route says so, else pinned, else unknown.
        let trustLevel = 'unknown';
        if (list.length > 0) {
            if (list.every((r) => r.trustClass === 'trusted')) trustLevel = 'trusted';
            else if (list.every((r) => r.trustClass === 'pinned' || r.trustClass === 'trusted'))
                trustLevel = 'pinned';
        } else if (sub) {
            trustLevel = 'pinned';
        }
        out.push({
            // The real engine publisher_id (fingerprint) from the
            // routes, so delete/forget target the right publisher.
            //
            // Empty — never the display name — for subscription-only
            // groups whose first refresh has not landed yet, because
            // there is no publisher in the engine to name. Substituting
            // the display name made `publisherDelete` a silent no-op
            // (Store::DeletePublisher matches the literal string, finds
            // nothing and returns 0, nil by design) while the caller
            // still tore the tunnel down: the button looked broken and
            // cost the user their connection. Callers must treat "" as
            // "no publisher row to remove".
            fileKey,
            publisherId,
            displayName: name,
            trustLevel,
            sourceKind: sub ? 'subscription' : inferSourceKind(list),
            revoked: false,
            routeCount: list.length,
            cells,
            subscription: sub
                ? {
                      subscriptionId: sub.subscriptionId,
                      profileTitle: sub.profileTitle,
                      lastRefreshBucket: sub.lastRefreshBucket,
                      lastRefreshOutcome: sub.lastRefreshOutcome,
                  }
                : undefined,
        });
    }

    out.sort((a, b) => a.displayName.localeCompare(b.displayName) || a.fileKey.localeCompare(b.fileKey));
    return out;
}

// burnpressure V1 thresholds, mirrored from core/burnpressure/doc.go.
// Keeping them client-side lets us derive the verdict from skippedFamilies
// alone until the engine ABI exposes the real Verdict struct.
const BURNPRESSURE_DISTINCT_MIN = 3;
const BURNPRESSURE_STEP_MIN = 3;

/** The verdict for "we could not run the detector".
 *
 *  Not the same value as "the detector ran and found no pressure":
 *  `evaluated:false` tells the UI to say nothing rather than to imply
 *  the network is fine. */
export const BURNPRESSURE_NOT_EVALUATED: BurnpressureVerdict = {
    evaluated: false,
    promote: false,
    distinctFamilies: 0,
    highestLadderStep: 0,
};

/** Pure-derivation burnpressure verdict from a skippedFamilies list.
 *
 *  Pass `null` when the engine could not supply a snapshot at all — the
 *  detector's inputs are then unknown and an empty-list-shaped answer
 *  would be indistinguishable from a genuinely quiet network. */
export function deriveBurnpressureVerdict(
    skipped: SkippedFamilyRow[] | null,
): BurnpressureVerdict {
    if (skipped === null) return BURNPRESSURE_NOT_EVALUATED;
    const highest = skipped.reduce((m, s) => Math.max(m, s.ladderStep), 0);
    const distinct = skipped.length;
    return {
        evaluated: true,
        promote:
            distinct >= BURNPRESSURE_DISTINCT_MIN && highest >= BURNPRESSURE_STEP_MIN,
        distinctFamilies: distinct,
        highestLadderStep: highest,
    };
}
