package trust

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"daal/bundle-go/importer"
	"daal/core/routestore"
)

// ROUTE IDS PER PUBLISHER (2026-12-10).
//
// Every RelayPack numbers its routes r1, r2, … (publisher/deploy/relaypack
// candidate_render.go), and a phone may hold files from several relays.
// The store's key for a route (routes.route_id) is therefore not the
// manifest id in general:
//
//   - a route keeps its bare manifest id when that id is free on the
//     phone — so a phone with one file, the common case, keeps every id
//     it ever had, and with it every per-route secret, history column,
//     network memory, standby key, pinned way and manual-only bit;
//   - it gets "<RouteNamespace(publisher)>/<manifest id>" only when the
//     bare id is already held by a different publisher, or when the
//     manifest id has a '/' in it (so no file can name another
//     publisher's namespaced key).
//
// The store maps (publisher, manifest id) to the key through the
// manifest_route_id column (routestore RouteIDFor), so keys are opaque
// and never recomputed. The same publisher's next file — a refresh, a
// new pack after a move, a re-import — resolves to the same keys, which
// is what route_identity.go's "same publisher, new pack replaces the old
// rows" rests on.
//
// Two relays signed with ONE key still share keys (the later file
// replaces the earlier file's same-numbered routes, as before); only the
// CLI's --priv-key or a key import can produce that.

// RouteNamespace is the prefix a publisher's routes get when their bare
// manifest ids are taken: the first 16 hex characters of
// SHA-256("daal/route-ns/v1\x00" + lower(fingerprint)).
func RouteNamespace(fp string) string {
	sum := sha256.Sum256([]byte("daal/route-ns/v1\x00" + strings.ToLower(fp)))
	return hex.EncodeToString(sum[:])[:16]
}

// StoredRouteIDs implements importer.RouteIDResolver.
//
// A file whose relay pack id is held by another publisher's live rows is
// refused (a pack id names one relay of one publisher) with an
// importer.PackHeldError that names the card holding it. For a signer
// this device trusts, the person may choose to put the file in that
// card's place (importer.ImportReplacing, StoredRouteIDsReplacing), or
// remove the card and add the file again; nothing else lets the file
// in. Then, for each
// manifest id: the key of the publisher's own live row (or, during a
// verified rotation, the old key's row); else the bare id when no row
// has it; else the namespaced id. Anything it cannot settle without
// guessing — the namespaced id taken too, two manifest ids on one key —
// is importer.ErrRouteOwnerConflict.
func (a *StoreAdapter) StoredRouteIDs(fp, prior, packID string, mids []string) (map[string]string, error) {
	return a.storedRouteIDs(fp, prior, packID, mids, nil)
}

// StoredRouteIDsReplacing implements importer.CardReplacer: StoredRouteIDs
// for a file the person chose to put in place of the card replace. That
// card's live rows do not hold the pack; any other card's still do. Its
// rows keep their keys (the file's routes do not take them): the card
// goes only after the file is saved (SaveImport).
func (a *StoreAdapter) StoredRouteIDsReplacing(fp, prior, packID string, mids []string, replace importer.HeldBy) (map[string]string, error) {
	return a.storedRouteIDs(fp, prior, packID, mids, replacedCard(&replace))
}

// replacedCard is the routestore card a replace names, or nil.
func replacedCard(h *importer.HeldBy) *routestore.Card {
	if h == nil {
		return nil
	}
	return &routestore.Card{PublisherID: h.PublisherID, Label: h.Label}
}

func (a *StoreAdapter) storedRouteIDs(fp, prior, packID string, mids []string, skip *routestore.Card) (map[string]string, error) {
	if err := a.EnsureOwnerRepair(); err != nil {
		return nil, err
	}
	if packID != "" {
		h, held, err := a.S.PackHeldByOtherThan(packID, skip, fp, prior)
		if err != nil {
			return nil, err
		}
		if held {
			return nil, packHeld(packID, h)
		}
	}
	ns := RouteNamespace(fp)
	out := make(map[string]string, len(mids))
	used := map[string]string{}
	for _, mid := range mids {
		id, ok, err := a.S.RouteIDFor(fp, mid)
		if err != nil {
			return nil, err
		}
		if !ok && prior != "" {
			if id, ok, err = a.S.RouteIDFor(prior, mid); err != nil {
				return nil, err
			}
		}
		if !ok {
			// A manifest id with a '/' in it is never a key as it is:
			// keys of that shape are namespaced ones, and a file could
			// otherwise take another publisher's ahead of time.
			taken := strings.Contains(mid, "/")
			if !taken {
				if taken, err = a.S.RouteExists(mid); err != nil {
					return nil, err
				}
			}
			id = mid
			if taken {
				id = ns + "/" + mid
				taken, err = a.S.RouteExists(id)
				if err != nil {
					return nil, err
				}
				if taken {
					return nil, fmt.Errorf("%w: route %s", importer.ErrRouteOwnerConflict, mid)
				}
			}
		}
		if other, dup := used[id]; dup && other != mid {
			return nil, fmt.Errorf("%w: routes %s and %s", importer.ErrRouteOwnerConflict, other, mid)
		}
		used[id] = mid
		out[mid] = id
	}
	return out, nil
}

// packHeld is the refusal of a file whose relay pack the card h holds.
func packHeld(packID string, h routestore.PackHolder) error {
	return &importer.PackHeldError{PackID: packID, HeldBy: importer.HeldBy{
		PublisherID: h.PublisherID, Label: h.Label, RouteID: h.RouteID,
	}}
}

var (
	_ importer.RouteIDResolver = (*StoreAdapter)(nil)
	_ importer.CardReplacer    = (*StoreAdapter)(nil)
)
