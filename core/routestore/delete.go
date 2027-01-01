package routestore

import (
	"database/sql"
	"errors"
	"fmt"
)

// PerRouteSecretKeys returns the secrets_kv keys owned by a single
// route, so a hard delete leaves no orphaned per-route secrets behind.
// Keep in sync with the writers (TestPerRouteSecretKeys_CoverEveryWriter
// greps core/ and bundle/go for them and fails on a prefix missing
// here):
//
//   - "route:" — the outbound profile (core/trust SaveImport);
//   - "endpoint:" / "endpoint-signed-at:" — the signed commitment and
//     when it was signed (core/trust RouteEndpointKey,
//     RouteEndpointSignedAtKey);
//   - delegate.counterSecretKey (core/abi);
//   - the budget engine (core/budget/persist.go, `budget:bucket:<route_id>`);
//   - "masque_submode:" — the MASQUE sub-mode that last worked
//     (core/abi masque.go);
//   - "ladder_bind:" — what the route's connect variants were recorded
//     against (core/abi ladderRebindLocked);
//   - "echretry:" — the ECH key a CDN gave in place of the route's
//     signed one (core/abi connect_cdn.go);
//   - the standby address (add-on 1): the route's `_standby` as signed
//     (bundle.StandbyStoreKey, written by core/trust SaveImport; in
//     open mode it holds the address) and a standby key the device
//     accepted (bundle.StandbyKeyStoreKey, written by core/abi
//     acceptStandbyKey);
//   - the update secrets of the route's files (bundle.UpdateSecretStoreKey,
//     written by core/trust SaveImport): a person who removes a relay's
//     file must not keep that relay's audience secret on the phone;
//   - the update carriers of those files (bundle.UpdateCarriersStoreKey,
//     written by core/trust SaveImport: they name the publisher's
//     repository and note zone);
//   - the field-test tester member of those files
//     (bundle.FieldTestMemberStoreKey, written by core/trust SaveImport;
//     specs/field-test-v1.md §1.2): it holds the report inbox URL and the
//     upload token;
//   - the engine's own meta of a pasted route (RouteMetaKey: its
//     manual-only bit and the link's name).
func PerRouteSecretKeys(routeID string) []string {
	return []string{
		"route:" + routeID,
		"endpoint:" + routeID,
		"endpoint-signed-at:" + routeID,
		"delegate_share_counter:" + routeID,
		"budget:bucket:" + routeID,
		"masque_submode:" + routeID,
		"ladder_bind:" + routeID,
		"echretry:" + routeID,
		"standby:" + routeID,
		"standby-key:" + routeID,
		"update-secret:" + routeID,
		"update-carriers:" + routeID,
		"fieldtest-member:" + routeID,
		RouteMetaKey(routeID),
	}
}

// execer is the part of *sql.Tx deleteRouteTx needs.
type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// deleteRouteTx removes one route row and its per-route secrets inside
// a transaction.
func deleteRouteTx(tx execer, routeID string) error {
	if _, err := tx.Exec(`DELETE FROM routes WHERE route_id = ?`, routeID); err != nil {
		return fmt.Errorf("delete route: %w", err)
	}
	for _, k := range PerRouteSecretKeys(routeID) {
		if _, err := tx.Exec(`DELETE FROM secrets_kv WHERE k = ?`, k); err != nil {
			return fmt.Errorf("delete route secret: %w", err)
		}
	}
	return nil
}

// DeleteRoute hard-deletes a single imported route and its per-route
// secrets. Unlike MarkRouteRevoked (a soft trust_state flip that keeps the
// row), this removes the route entirely so it vanishes from the UI and can
// never be re-selected. Deleting an absent route is a no-op (nil error).
// A removed publisher (TrustLevelRemoved) that this leaves with no row
// goes too.
func (s *Store) DeleteRoute(routeID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteRouteTx(tx, routeID); err != nil {
		return err
	}
	if err := dropRemovedPublishersTx(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// TrustLevelRemoved is the trust level of a publisher the person removed
// while rows another publisher owns still name it (DeletePublisher). It
// is no pin: core/trust reads it as a publisher this phone does not
// know, so its next file asks the trust question again. The row is kept
// only because routes.publisher_id references it, and it goes with the
// last of those rows.
const TrustLevelRemoved = "removed"

// Removed reports whether p is the placeholder of a removed publisher
// (TrustLevelRemoved).
func (p PublisherRow) Removed() bool { return p.TrustLevel == TrustLevelRemoved }

// DeletePublisher hard-deletes a publisher: its pin, its trust audit
// rows, its device-local bookkeeping and its imported routes with their
// per-route secrets, in one transaction. Returns the number of routes
// removed. Deleting an absent publisher is a no-op (0, nil).
//
// One kind of row is kept: a quarantined row whose quarantine_owner is
// ANOTHER publisher. Such a row is that other relay's, set aside under
// this publisher's id by an old build (core/trust owner_repair.go); it
// is that relay's "Ask for a new file" card, and its file removes it
// (DeleteSuperseded). While such rows are left, routes.publisher_id
// still needs the publisher row, so it stays as a placeholder with no
// trust (TrustLevelRemoved), no rotation chain and no revocation
// address; it goes with the last of those rows (DeleteSuperseded,
// DeleteRoute). Nothing is left that pins the key.
func (s *Store) DeletePublisher(publisherID string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	routeIDs, err := deletePublisherTx(tx, publisherID)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(routeIDs), nil
}

// ReplaceCard removes the card c, as Remove file on it does (the UI's
// lib/removeFile.ts), in one transaction: its live rows with their
// per-route secrets, and then its publisher (DeletePublisher) when no
// live row of that publisher is left on any other card. Quarantined
// rows are left as they are. Returns the keys of the rows removed.
//
// For core/trust SaveImport only, AFTER it has saved a file the person
// chose to put in place of c: nothing is removed unless that file went
// in.
func (s *Store) ReplaceCard(c Card) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`
SELECT route_id FROM routes
WHERE lower(publisher_id) = lower(?) AND publisher_label = ? AND needs_reimport = 0
ORDER BY route_id`, c.PublisherID, c.Label)
	if err != nil {
		return nil, fmt.Errorf("list card routes: %w", err)
	}
	var removed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		removed = append(removed, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	for _, id := range removed {
		if err := deleteRouteTx(tx, id); err != nil {
			return nil, err
		}
	}
	var pub string
	err = tx.QueryRow(`SELECT publisher_id FROM publishers WHERE lower(publisher_id) = lower(?)`, c.PublisherID).Scan(&pub)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read card publisher: %w", err)
	}
	if pub != "" {
		var live int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM routes WHERE publisher_id = ? AND needs_reimport = 0`, pub).Scan(&live); err != nil {
			return nil, fmt.Errorf("count publisher routes: %w", err)
		}
		if live == 0 {
			more, err := deletePublisherTx(tx, pub)
			if err != nil {
				return nil, err
			}
			removed = append(removed, more...)
		}
	}
	if err := dropRemovedPublishersTx(tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return removed, nil
}

// deletePublisherTx is DeletePublisher inside tx; it returns the keys of
// the rows it removed.
func deletePublisherTx(tx *sql.Tx, publisherID string) ([]string, error) {
	rows, err := tx.Query(`
SELECT route_id FROM routes
WHERE publisher_id = ?1
  AND NOT (needs_reimport = 1 AND COALESCE(quarantine_owner, '') <> ''
           AND lower(quarantine_owner) <> lower(?1))`, publisherID)
	if err != nil {
		return nil, fmt.Errorf("list publisher routes: %w", err)
	}
	var routeIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		routeIDs = append(routeIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	for _, id := range routeIDs {
		if err := deleteRouteTx(tx, id); err != nil {
			return nil, err
		}
	}
	// trust_audit rows are keyed by publisher_id but carry no FK; drop them
	// so a re-import starts clean.
	if _, err := tx.Exec(`DELETE FROM trust_audit WHERE publisher_id = ?`, publisherID); err != nil {
		return nil, fmt.Errorf("delete trust audit: %w", err)
	}
	var kept int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM routes WHERE publisher_id = ?`, publisherID).Scan(&kept); err != nil {
		return nil, fmt.Errorf("count kept routes: %w", err)
	}
	if kept == 0 {
		if _, err := tx.Exec(`DELETE FROM publishers WHERE publisher_id = ?`, publisherID); err != nil {
			return nil, fmt.Errorf("delete publisher: %w", err)
		}
	} else if _, err := tx.Exec(`
UPDATE publishers SET trust_level = ?, key_status = ?, rotation_chain_json = '[]',
  revocation_sources_json = '[]', user_assigned_label = NULL, revocation_url = '',
  revocation_fp_hex = '', last_revocation_check = ''
WHERE publisher_id = ?`, TrustLevelRemoved, TrustLevelRemoved, publisherID); err != nil {
		return nil, fmt.Errorf("unpin publisher: %w", err)
	}
	return routeIDs, nil
}

// dropRemovedPublishersTx deletes every removed publisher
// (TrustLevelRemoved) that no route names any more.
func dropRemovedPublishersTx(tx execer) error {
	if _, err := tx.Exec(`
DELETE FROM publishers WHERE trust_level = ?
  AND NOT EXISTS (SELECT 1 FROM routes WHERE routes.publisher_id = publishers.publisher_id)`, TrustLevelRemoved); err != nil {
		return fmt.Errorf("drop removed publishers: %w", err)
	}
	return nil
}
