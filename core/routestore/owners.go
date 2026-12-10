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

// PackHeldByOther reports whether a live, checked row of relay pack
// packID belongs to a publisher that is not one of owners (empty owners
// are ignored). A pack id names one relay of one publisher; another
// publisher's file that claims it is refused rather than guessed about.
// Rows whose owner was never checked (owner_unchecked) are left out
// here: whether they let a file in is checkRouteOwners' decision (core/
// trust), which knows the file's signed name (PackRowsOfOthers).
func (s *Store) PackHeldByOther(packID string, owners ...string) (bool, error) {
	if packID == "" {
		return false, nil
	}
	q := `SELECT 1 FROM routes WHERE relay_pack_id = ? AND needs_reimport = 0 AND owner_unchecked = 0`
	args := []any{packID}
	if not, a := notOwners(owners); not != "" {
		q += not
		args = append(args, a...)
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

// notOwners is the " AND lower(publisher_id) NOT IN (…)" clause for the
// non-empty owners, and its arguments; "" when there are none.
func notOwners(owners []string) (string, []any) {
	var in []string
	var args []any
	for _, o := range owners {
		if o == "" {
			continue
		}
		in = append(in, "?")
		args = append(args, strings.ToLower(o))
	}
	if len(in) == 0 {
		return "", nil
	}
	return ` AND lower(publisher_id) NOT IN (` + strings.Join(in, ",") + `)`, args
}

// PackRow is what a pack check needs of one row (PackRowsOfOthers).
type PackRow struct {
	RouteID        string
	PublisherID    string
	PublisherLabel string
	OwnerUnchecked bool
}

// PackRowsOfOthers returns the live (not quarantined) rows of relay pack
// packID whose publisher is not one of owners (empty owners are
// ignored), checked or not.
func (s *Store) PackRowsOfOthers(packID string, owners ...string) ([]PackRow, error) {
	if packID == "" {
		return nil, nil
	}
	q := `SELECT route_id, publisher_id, publisher_label, owner_unchecked FROM routes
WHERE relay_pack_id = ? AND needs_reimport = 0`
	args := []any{packID}
	if not, a := notOwners(owners); not != "" {
		q += not
		args = append(args, a...)
	}
	rows, err := s.db.Query(q+` ORDER BY route_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PackRow
	for rows.Next() {
		var r PackRow
		if err := rows.Scan(&r.RouteID, &r.PublisherID, &r.PublisherLabel, &r.OwnerUnchecked); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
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

// DeleteSuperseded removes, in one transaction and with their
// per-route secrets, the rows a file just saved has superseded. fp is
// the file's signer, prior the key it verifiably rotated from ("" for
// none), label its signed display name, relayPack whether it carried a
// RelayPack, packs its relay pack ids. Two kinds of row go:
//
//	(a) quarantined rows (needs_reimport) whose publisher is fp or prior,
//	    or — on a RelayPack save only — whose trimmed label is the
//	    file's (non-empty) name;
//	(b) live rows whose owner was never checked (owner_unchecked), in
//	    one of packs, labelled with the file's (non-empty) name, of a
//	    publisher that is neither fp nor prior: the copies an old build
//	    saved of THIS file's routes under the id of the first relay
//	    (core/trust checkRouteOwners let the file in because of them).
//
// Manifest ids play no part: the file is that relay's whole file now.
// Returns the keys removed.
func (s *Store) DeleteSuperseded(fp, prior, label string, relayPack bool, packs []string) ([]string, error) {
	label = strings.TrimSpace(label)
	isSigner := func(pid string) bool {
		return (fp != "" && strings.EqualFold(pid, fp)) || (prior != "" && strings.EqualFold(pid, prior))
	}
	inPack := map[string]bool{}
	for _, p := range packs {
		if p != "" {
			inPack[p] = true
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`
SELECT route_id, publisher_id, publisher_label, relay_pack_id, needs_reimport, owner_unchecked
FROM routes WHERE needs_reimport = 1 OR owner_unchecked = 1`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id, pid, lab, pack string
		var quarantined, unchecked bool
		if err := rows.Scan(&id, &pid, &lab, &pack, &quarantined, &unchecked); err != nil {
			_ = rows.Close()
			return nil, err
		}
		named := label != "" && strings.TrimSpace(lab) == label
		switch {
		case quarantined && (isSigner(pid) || (relayPack && named)):
			ids = append(ids, id)
		case !quarantined && unchecked && named && inPack[pack] && !isSigner(pid):
			ids = append(ids, id)
		}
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
// (core/trust owner_repair.go): quarantine one row (set needs_reimport).
// The repair never moves a row to another publisher.
type OwnerRepairAction struct {
	RouteID    string
	Quarantine bool
}

// ownerRepairVersion is the PRAGMA user_version the repair leaves.
//
//	1  the label quarantines were applied (the first build of the
//	   repair, on the two test phones, also applied broader rules)
//	2  every RelayPack row the store held then is marked
//	   owner_unchecked
const ownerRepairVersion = 2

// OwnerRepairVersion is the store's PRAGMA user_version: how far the
// one-time owner repair has run (ownerRepairVersion is done).
func (s *Store) OwnerRepairVersion() (int, error) {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

// OwnerRepairDone reports whether the one-time owner repair has run on
// this store to the end (PRAGMA user_version >= 2).
func (s *Store) OwnerRepairDone() (bool, error) {
	v, err := s.OwnerRepairVersion()
	if err != nil {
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

// ApplyOwnerRepair applies actions, marks the rows of a store that has
// not been marked yet owner_unchecked, and marks the repair done, all in
// one transaction: a failure leaves the store exactly as it was and the
// repair runs again at the next open. Errors are reported with %v so
// they can never be mistaken for damage (routestore isDamage).
func (s *Store) ApplyOwnerRepair(actions []OwnerRepairAction) error {
	_, err := s.applyOwnerRepair(actions, false)
	return err
}

// ApplyOwnerRepairOnce is the repair's own step, read against the
// version inside the transaction: nothing at all when the repair is
// done (applied false: another caller ran it meanwhile); the
// quarantines only on a store the repair never saw (version 0); the
// owner_unchecked mark on any store below version 2.
func (s *Store) ApplyOwnerRepairOnce(actions []OwnerRepairAction) (applied bool, err error) {
	return s.applyOwnerRepair(actions, true)
}

func (s *Store) applyOwnerRepair(actions []OwnerRepairAction, once bool) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("routestore: owner repair: begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	var v int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return false, fmt.Errorf("routestore: owner repair: version: %v", err)
	}
	if once && v >= ownerRepairVersion {
		return false, nil
	}
	if !once || v < 1 {
		for _, a := range actions {
			if !a.Quarantine {
				return false, fmt.Errorf("routestore: owner repair: %s: not a quarantine", a.RouteID)
			}
			if _, err := tx.Exec(`UPDATE routes SET needs_reimport = 1 WHERE route_id = ?`, a.RouteID); err != nil {
				return false, fmt.Errorf("routestore: owner repair: quarantine: %v", err)
			}
		}
	}
	if v < 2 {
		if _, err := tx.Exec(`UPDATE routes SET owner_unchecked = 1 WHERE relay_pack_id <> ''`); err != nil {
			return false, fmt.Errorf("routestore: owner repair: mark unchecked: %v", err)
		}
	}
	if applyOwnerRepairHook != nil {
		if err := applyOwnerRepairHook(); err != nil {
			return false, fmt.Errorf("routestore: owner repair: %v", err)
		}
	}
	if v < ownerRepairVersion {
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, ownerRepairVersion)); err != nil {
			return false, fmt.Errorf("routestore: owner repair: mark done: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("routestore: owner repair: commit: %v", err)
	}
	return true, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
