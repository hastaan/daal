package routestore

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Route ownership (2026-12-10).
//
// Every RelayPack numbers its routes r1, r2, …, and routes.route_id is
// the row's key. Before this, a phone holding two relays' files stored
// both under the same ids: the second file overwrote the first file's
// rows and the rows kept the first publisher's id, which later let the
// first publisher's refresh merge its address into the second relay's
// credentials. The store now keeps, per row, the id the route has in its
// file (manifest_route_id) beside the row's key, and the importer maps
// (publisher, manifest id) to the key through RouteIDFor (core/trust
// route_ids.go). Keys are opaque and never recomputed, so a phone with
// one file keeps every id it had.

// RouteExists reports whether a row with this key exists.
func (s *Store) RouteExists(id string) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM routes WHERE route_id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RouteIDFor returns the key of publisherID's live (not quarantined) row
// for the manifest id mid. A row whose manifest_route_id is still empty
// (a backfill that did not run) matches by its key.
func (s *Store) RouteIDFor(publisherID, mid string) (string, bool, error) {
	if publisherID == "" || mid == "" {
		return "", false, nil
	}
	var id string
	err := s.db.QueryRow(`
SELECT route_id FROM routes
WHERE lower(publisher_id) = lower(?1) AND needs_reimport = 0
  AND (manifest_route_id = ?2 OR (manifest_route_id = '' AND route_id = ?2))
ORDER BY (manifest_route_id = ?2) DESC, route_id
LIMIT 1`, publisherID, mid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// PackHeldByOther reports whether a live row of relay pack packID
// belongs to a publisher that is not one of owners (empty owners are
// ignored). A pack id names one relay of one publisher; another
// publisher's file that claims it is refused rather than guessed about.
func (s *Store) PackHeldByOther(packID string, owners ...string) (bool, error) {
	if packID == "" {
		return false, nil
	}
	q := `SELECT 1 FROM routes WHERE relay_pack_id = ? AND needs_reimport = 0`
	args := []any{packID}
	var in []string
	for _, o := range owners {
		if o == "" {
			continue
		}
		in = append(in, "?")
		args = append(args, strings.ToLower(o))
	}
	if len(in) > 0 {
		q += ` AND lower(publisher_id) NOT IN (` + strings.Join(in, ",") + `)`
	}
	q += ` LIMIT 1`
	var one int
	err := s.db.QueryRow(q, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RehomeRoute moves route id from publisher from to publisher to, only
// if it still belongs to from (compare and set). For a verified key
// rotation only (core/trust SaveImport). moved false: the row is absent
// or belongs to someone else; nothing changed.
func (s *Store) RehomeRoute(id, from, to string) (bool, error) {
	res, err := s.db.Exec(`UPDATE routes SET publisher_id = ? WHERE route_id = ? AND lower(publisher_id) = lower(?)`,
		to, id, from)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// MarkPublisherRouteRevoked sets publisherID's rows for the manifest id
// mid to revoked, quarantined rows included. A revocation list names its
// signer's routes; another publisher's route with the same number is not
// touched. Returns the number of rows changed.
func (s *Store) MarkPublisherRouteRevoked(publisherID, mid string) (int, error) {
	if publisherID == "" || mid == "" {
		return 0, nil
	}
	res, err := s.db.Exec(`
UPDATE routes SET trust_state = 'revoked'
WHERE lower(publisher_id) = lower(?1)
  AND (manifest_route_id = ?2 OR (manifest_route_id = '' AND route_id = ?2))`, publisherID, mid)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// ListPublishers returns every publisher row.
func (s *Store) ListPublishers() ([]PublisherRow, error) {
	rows, err := s.db.Query(`
SELECT publisher_id, display_name, trust_level, first_seen, last_seen_bundle, key_status,
       COALESCE(user_assigned_label, '')
FROM publishers ORDER BY publisher_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublisherRow
	for rows.Next() {
		var p PublisherRow
		if err := rows.Scan(&p.PublisherID, &p.DisplayName, &p.TrustLevel, &p.FirstSeen,
			&p.LastSeenBundle, &p.KeyStatus, &p.UserAssignedLabel); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteQuarantined removes, in one transaction, the quarantined rows
// (needs_reimport = 1) for the manifest ids mids that belong to pack
// packID or to publisher publisherID, with their per-route secrets. It
// is called after a file that covers them was saved: the rows it saved
// replace them. Returns the keys removed.
func (s *Store) DeleteQuarantined(packID, publisherID string, mids []string) ([]string, error) {
	if len(mids) == 0 || (packID == "" && publisherID == "") {
		return nil, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	ph := make([]string, len(mids))
	args := []any{packID, publisherID}
	for i, m := range mids {
		ph[i] = fmt.Sprintf("?%d", i+3)
		args = append(args, m)
	}
	rows, err := tx.Query(`
SELECT route_id FROM routes
WHERE needs_reimport = 1
  AND ((?1 <> '' AND relay_pack_id = ?1) OR (?2 <> '' AND lower(publisher_id) = lower(?2)))
  AND COALESCE(NULLIF(manifest_route_id, ''), route_id) IN (`+strings.Join(ph, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	for _, id := range ids {
		if err := deleteRouteTx(tx, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// OwnerRepairAction is one step of the one-time owner repair
// (core/trust owner_repair.go).
type OwnerRepairAction struct {
	RouteID string
	// Quarantine: set needs_reimport. Otherwise a repair: publisher_id
	// From → To, compare and set.
	Quarantine bool
	From, To   string
}

// ownerRepairVersion is the PRAGMA user_version the repair leaves.
const ownerRepairVersion = 1

// OwnerRepairDone reports whether the one-time owner repair has run on
// this store (PRAGMA user_version >= 1).
func (s *Store) OwnerRepairDone() (bool, error) {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return false, err
	}
	return v >= ownerRepairVersion, nil
}

// applyOwnerRepairHook, when set, is called inside ApplyOwnerRepair's
// transaction before the commit; an error aborts it. Tests only.
var applyOwnerRepairHook func() error

// SetApplyOwnerRepairHookForTest sets the hook and returns a restore.
func SetApplyOwnerRepairHookForTest(fn func() error) (restore func()) {
	prev := applyOwnerRepairHook
	applyOwnerRepairHook = fn
	return func() { applyOwnerRepairHook = prev }
}

// ApplyOwnerRepair applies actions and marks the repair done, all in one
// transaction: a failure leaves the store exactly as it was and the
// repair runs again at the next open. A repair that does not change
// exactly one row (the row moved on since it was planned) aborts the
// whole transaction. Errors are reported with %v so they can never be
// mistaken for damage (routestore isDamage).
func (s *Store) ApplyOwnerRepair(actions []OwnerRepairAction) error {
	_, err := s.applyOwnerRepair(actions, false)
	return err
}

// ApplyOwnerRepairOnce is ApplyOwnerRepair unless the repair has been
// marked done meanwhile (read inside the transaction): then nothing is
// applied and applied is false. Two callers racing to run the repair
// apply it once.
func (s *Store) ApplyOwnerRepairOnce(actions []OwnerRepairAction) (applied bool, err error) {
	return s.applyOwnerRepair(actions, true)
}

func (s *Store) applyOwnerRepair(actions []OwnerRepairAction, once bool) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("routestore: owner repair: begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if once {
		var v int
		if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
			return false, fmt.Errorf("routestore: owner repair: version: %v", err)
		}
		if v >= ownerRepairVersion {
			return false, nil
		}
	}
	for _, a := range actions {
		if a.Quarantine {
			if _, err := tx.Exec(`UPDATE routes SET needs_reimport = 1 WHERE route_id = ?`, a.RouteID); err != nil {
				return false, fmt.Errorf("routestore: owner repair: quarantine: %v", err)
			}
			continue
		}
		res, err := tx.Exec(`UPDATE routes SET publisher_id = ? WHERE route_id = ? AND publisher_id = ?`,
			a.To, a.RouteID, a.From)
		if err != nil {
			return false, fmt.Errorf("routestore: owner repair: repair: %v", err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return false, fmt.Errorf("routestore: owner repair: a row changed since it was planned (%d, %v)", n, err)
		}
	}
	if applyOwnerRepairHook != nil {
		if err := applyOwnerRepairHook(); err != nil {
			return false, fmt.Errorf("routestore: owner repair: %v", err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, ownerRepairVersion)); err != nil {
		return false, fmt.Errorf("routestore: owner repair: mark done: %v", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("routestore: owner repair: commit: %v", err)
	}
	return true, nil
}
