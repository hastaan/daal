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

// PackHolder is the card that holds a relay pack: the publisher and
// label of one of the pack's live rows (the card a person sees is keyed
// by both), and that row's key.
type PackHolder struct {
	PublisherID string
	Label       string
	RouteID     string
}

// PackHeldByOther reports whether a live (not quarantined) row of relay
// pack packID belongs to a publisher that is not one of owners (empty
// owners are ignored). A pack id names one relay of one publisher;
// another publisher's file that claims it is refused rather than
// guessed about.
func (s *Store) PackHeldByOther(packID string, owners ...string) (bool, error) {
	_, held, err := s.PackHeldBy(packID, owners...)
	return held, err
}

// PackHeldBy is PackHeldByOther that also says which card holds the
// pack: the live row of another publisher that sorts first by
// publisher, label and key. It is for the person to see (and, if they
// choose, remove); it decides nothing.
func (s *Store) PackHeldBy(packID string, owners ...string) (PackHolder, bool, error) {
	return s.PackHeldByOtherThan(packID, nil, owners...)
}

// Card is one card a person sees: a publisher and the label its routes
// are listed under.
type Card struct {
	PublisherID string
	Label       string
}

// PackHeldByOtherThan is PackHeldBy that does not count the live rows of
// the card skip (nil: none). It is for a file the person chose to put in
// place of that card (ReplaceCard): any OTHER card that holds the pack
// still refuses it.
func (s *Store) PackHeldByOtherThan(packID string, skip *Card, owners ...string) (PackHolder, bool, error) {
	if packID == "" {
		return PackHolder{}, false, nil
	}
	q := `SELECT publisher_id, publisher_label, route_id FROM routes WHERE relay_pack_id = ? AND needs_reimport = 0`
	args := []any{packID}
	if not, a := notOwners(owners); not != "" {
		q += not
		args = append(args, a...)
	}
	if skip != nil {
		q += ` AND NOT (lower(publisher_id) = lower(?) AND publisher_label = ?)`
		args = append(args, skip.PublisherID, skip.Label)
	}
	q += ` ORDER BY publisher_id, publisher_label, route_id LIMIT 1`
	var h PackHolder
	err := s.db.QueryRow(q, args...).Scan(&h.PublisherID, &h.Label, &h.RouteID)
	if errors.Is(err, sql.ErrNoRows) {
		return PackHolder{}, false, nil
	}
	if err != nil {
		return PackHolder{}, false, err
	}
	return h, true, nil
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
// per-route secrets, the quarantined rows (needs_reimport) a file just
// saved replaces: those whose owner is the file's signer fp or the key
// it verifiably rotated from (prior, "" for none). A quarantined row's
// owner is its quarantine_owner (the one other publisher its label
// named when the owner repair quarantined it) or, when that is empty,
// the publisher the row names. So a save by the first relay — its
// re-import, its automatic refresh — never removes the rows the repair
// set aside for the second relay, and the second relay's file removes
// them whatever its name is now. Live rows are never removed here. A
// publisher the person removed (TrustLevelRemoved) that this leaves
// with no row goes too. Returns the keys removed.
func (s *Store) DeleteSuperseded(fp, prior string) ([]string, error) {
	isSigner := func(pid string) bool {
		return (fp != "" && strings.EqualFold(pid, fp)) || (prior != "" && strings.EqualFold(pid, prior))
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`SELECT route_id, publisher_id, quarantine_owner FROM routes WHERE needs_reimport = 1`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id, pid, owner string
		if err := rows.Scan(&id, &pid, &owner); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if owner == "" {
			owner = pid
		}
		if isSigner(owner) {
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
	// The publisher these rows were set aside under may be one the
	// person removed (DeletePublisher kept it for them alone).
	if err := dropRemovedPublishersTx(tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// OwnerRepairAction is one step of the one-time owner repair
// (core/trust owner_repair.go). Quarantine: set needs_reimport on a live
// row, with Owner as its quarantine_owner. Not Quarantine: set Owner as
// the quarantine_owner of a row that is already quarantined and has
// none (a quarantine of the repair's first build). The repair never
// moves a row to another publisher.
type OwnerRepairAction struct {
	RouteID    string
	Quarantine bool
	Owner      string
}

// ownerRepairVersion is the PRAGMA user_version the repair leaves.
//
//	1  the label quarantines were applied (the first build of the
//	   repair, on the two test phones, also applied broader rules)
//	2  (a build of 2026-12-10: every RelayPack row marked
//	   owner_unchecked; the mark is no longer read)
//	3  every quarantined row the label rule can attribute names its
//	   owner (quarantine_owner)
const ownerRepairVersion = 3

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
// this store to the end (PRAGMA user_version >= ownerRepairVersion).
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

// ApplyOwnerRepair applies actions and marks the repair done, in one
// transaction: a failure leaves the store exactly as it was and the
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
// owners of rows already quarantined on any store below version 3.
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
	for _, a := range actions {
		switch {
		case a.Quarantine && (!once || v < 1):
			if _, err := tx.Exec(`UPDATE routes SET needs_reimport = 1, quarantine_owner = ? WHERE route_id = ? AND needs_reimport = 0`,
				a.Owner, a.RouteID); err != nil {
				return false, fmt.Errorf("routestore: owner repair: quarantine: %v", err)
			}
		case !a.Quarantine && a.Owner != "":
			if _, err := tx.Exec(`UPDATE routes SET quarantine_owner = ? WHERE route_id = ? AND needs_reimport = 1 AND quarantine_owner = ''`,
				a.Owner, a.RouteID); err != nil {
				return false, fmt.Errorf("routestore: owner repair: owner: %v", err)
			}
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
