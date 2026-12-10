package routestore

import (
	"database/sql"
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
		"standby:" + routeID,
		"standby-key:" + routeID,
		"update-secret:" + routeID,
		"update-carriers:" + routeID,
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
func (s *Store) DeleteRoute(routeID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteRouteTx(tx, routeID); err != nil {
		return err
	}
	return tx.Commit()
}

// DeletePublisher hard-deletes a publisher and ALL of its imported routes
// (and their per-route secrets), plus the publisher's own device-local
// bookkeeping. Returns the number of routes removed. Because
// routes.publisher_id has a foreign key onto publishers, the routes MUST
// be deleted first; both happen in one transaction. Deleting an absent
// publisher is a no-op (0, nil).
func (s *Store) DeletePublisher(publisherID string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// Collect the route ids first so we can purge their secrets.
	rows, err := tx.Query(`SELECT route_id FROM routes WHERE publisher_id = ?`, publisherID)
	if err != nil {
		return 0, fmt.Errorf("list publisher routes: %w", err)
	}
	var routeIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		routeIDs = append(routeIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	for _, id := range routeIDs {
		for _, k := range PerRouteSecretKeys(id) {
			if _, err := tx.Exec(`DELETE FROM secrets_kv WHERE k = ?`, k); err != nil {
				return 0, fmt.Errorf("delete route secret: %w", err)
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM routes WHERE publisher_id = ?`, publisherID); err != nil {
		return 0, fmt.Errorf("delete publisher routes: %w", err)
	}
	// trust_audit rows are keyed by publisher_id but carry no FK; drop them
	// so a re-import starts clean.
	if _, err := tx.Exec(`DELETE FROM trust_audit WHERE publisher_id = ?`, publisherID); err != nil {
		return 0, fmt.Errorf("delete trust audit: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM publishers WHERE publisher_id = ?`, publisherID); err != nil {
		return 0, fmt.Errorf("delete publisher: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(routeIDs), nil
}
