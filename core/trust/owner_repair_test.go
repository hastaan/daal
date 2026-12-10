package trust_test

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"daal/bundle-go/bundle"
	"daal/core/routestore"
	"daal/core/trust"
)

// legacyStore writes daal.db in dir with the DDL of 5c1ffdc
// (testdata/schema_5c1ffdc.sql) and raw SQL, exactly as that build left
// it: no manifest_route_id, no needs_reimport, no user_version.
func legacyStore(t *testing.T, dir string, stmts ...string) {
	t.Helper()
	ddl := mustReadFile(t, filepath.Join("testdata", "schema_5c1ffdc.sql"))
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// As that build opened a store: the schema, then every migration,
	// an ALTER for a column that is already there failing quietly.
	text := string(ddl)
	cut := strings.Index(text, "\nALTER TABLE")
	if _, err := db.Exec(text[:cut]); err != nil {
		t.Fatalf("ddl: %v", err)
	}
	for _, m := range strings.Split(text[cut:], ";") {
		if strings.TrimSpace(m) != "" {
			_, _ = db.Exec(m)
		}
	}
	for _, st := range stmts {
		if _, err := db.Exec(st); err != nil {
			t.Fatalf("%q: %v", st, err)
		}
	}
}

func legacyPublisher(id, name string) string {
	return fmt.Sprintf(`INSERT INTO publishers (publisher_id, display_name, trust_level, first_seen, last_seen_bundle, key_status)
VALUES ('%s', '%s', 'tofu_friend', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'active')`, id, name)
}

func legacyRoute(id, pub, label, pack, graph string, manual int) string {
	return fmt.Sprintf(`INSERT INTO routes (route_id, transport_family, engine, source_type, publisher_id, publisher_label,
  trust_state, scarcity_class, modes_allowed_json, expires_at, imported_at,
  last_success_bucket, last_failure_bucket, last_failure_category, consecutive_failures, cooldown_until,
  relay_pack_id, shared_risk_graph_json, manual_only, last_winning_rendezvous_channel)
VALUES ('%s', 'vless-reality', 'sing-box', 'trusted_provider', '%s', '%s',
  'tofu', 'normal', '["normal"]', '2030-01-01T00:00:00Z', '2026-11-01T10:00:00Z',
  '2026-12-01T08:00:00Z', '2026-12-02T09:00:00Z', 'tls_handshake_failed', 2, '2026-12-02T09:30:00Z',
  '%s', '%s', %d, 'h2')`, id, pub, label, pack, graph, manual)
}

// rawRows reads every routes row column by column, as stored.
func rawRows(t *testing.T, dir string, cols string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT ` + cols + ` FROM routes ORDER BY route_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cn, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]any, len(cn))
		ptrs := make([]any, len(cn))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%#v", vals))
	}
	return out
}

func rawSecrets(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT k, v FROM secrets_kv`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	return out
}

func userVersion(t *testing.T, dir string) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// legacyColumns are the routes columns of 5c1ffdc.
const legacyColumns = `route_id, transport_family, engine, source_type, publisher_id, publisher_label, trust_state,
 scarcity_class, modes_allowed_json, expires_at, imported_at, last_success_bucket, last_failure_bucket,
 last_failure_category, consecutive_failures, cooldown_until, bytes_used_this_hour, bytes_used_this_session,
 user_note, family_specific_config_json, caveat_fa_ir, experimental_min_engine_version, rendezvous_priority_json,
 last_winning_rendezvous_channel, masque_endpoint, psiphon_bundle_blob, conjure_phantom_subnets_json,
 conjure_station_pubkey_hex, conjure_decoy_pool_json, transport_module_slug, redistribution_policy, exposure_mode,
 family_class, probing_risk_class, public_risk_tags_json, origin_risk_tags_json, modifiers_json, relay_pack_id,
 freshness_url, shared_risk_graph_json, last_degraded_bucket, last_degraded_category, manual_only`

const graph14 = `[{"tag":"public_ip:203.0.113.9","members":["r1","r2","r3","r4"]}]`

// A phone with one file — the common case — opens under this build and
// keeps every id, every history column and every per-route secret,
// byte for byte; the repair takes no action and is marked done.
func TestRepairRouteOwners_SingleFileStoreUntouched(t *testing.T) {
	dir := t.TempDir()
	stmts := []string{legacyPublisher("aa11", "Family Relay Publisher")}
	for i, id := range []string{"r1", "r2", "r3", "r4"} {
		manual := 0
		if i == 3 {
			manual = 1
		}
		stmts = append(stmts, legacyRoute(id, "aa11", "Family Relay Publisher", "rp-one", graph14, manual))
	}
	legacyStore(t, dir, stmts...)
	before := rawRows(t, dir, legacyColumns)

	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		for _, k := range routestore.PerRouteSecretKeys(id) {
			if err := s.PutSecret(k, []byte("value-of-"+k)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.PutSecret(bundle.StandbyKeyStoreKey(id), bytes.Repeat([]byte{7}, 16)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PutRouteMeta("r4", routestore.RouteMeta{ManualOnly: true, Name: "pasted"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	secretsBefore := rawSecrets(t, dir)
	rep, quar, err := trust.RepairRouteOwners(s, "", func(string) string { return "" })
	if err != nil || len(rep) != 0 || len(quar) != 0 {
		t.Fatalf("repair on a one-file store: %v %v %v", rep, quar, err)
	}
	s.Close()
	if userVersion(t, dir) != 1 {
		t.Fatal("repair not marked done")
	}
	check := func(when string) {
		if got := rawRows(t, dir, legacyColumns); !reflect.DeepEqual(got, before) {
			t.Fatalf("%s: rows changed:\n%v\n%v", when, before, got)
		}
		if got := rawSecrets(t, dir); !reflect.DeepEqual(got, secretsBefore) {
			t.Fatalf("%s: secrets changed", when)
		}
		mids := rawRows(t, dir, "route_id = manifest_route_id, needs_reimport")
		for _, m := range mids {
			if m != "[]interface {}{1, 0}" {
				t.Fatalf("%s: manifest id / quarantine: %s", when, m)
			}
		}
	}
	check("after the repair")
	// A second open and repair change nothing.
	s2, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if rep, quar, err := trust.RepairRouteOwners(s2, "", nil); err != nil || rep != nil || quar != nil {
		t.Fatalf("second repair: %v %v %v", rep, quar, err)
	}
	row, _ := s2.GetRoute("r4")
	if !row.ManualOnly {
		t.Fatal("manual_only lost")
	}
	s2.Close()
	check("after a second open")
}

// A publisher that renamed itself: its rows carry the old name, which
// names nobody. Still one owner: kept.
func TestRepairRouteOwners_PublisherRenamedKept(t *testing.T) {
	dir := t.TempDir()
	legacyStore(t, dir, legacyPublisher("aa11", "New Name"),
		legacyRoute("r1", "aa11", "Old Name", "rp-one", graph14, 0),
		legacyRoute("r2", "aa11", "Old Name", "rp-one", graph14, 0))
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if rep, quar, err := trust.RepairRouteOwners(s, "", nil); err != nil || len(rep)+len(quar) != 0 {
		t.Fatalf("%v %v %v", rep, quar, err)
	}
}

// fieldDamage is the Samsung test phone's store (2026-12-10): NT's file
// first (r1..r5), RT's over r1..r3 (rows kept NT's id), then NT's refresh
// merged its address into r1/r2 and moved NT's rows to a new pack.
func fieldDamage() []string {
	ntGraph := `[{"tag":"public_ip:203.0.113.9","members":["r1","r2","r3","r4","r5"]}]`
	rtGraph := `[{"tag":"public_ip:203.0.113.77","members":["r1","r2","r3"]}]`
	return []string{
		legacyPublisher("aa11", "New Test"),
		legacyPublisher("bb22", "RT-1.7.0"),
		legacyRoute("r1", "aa11", "New Test", "rp-nt2", ntGraph, 0),
		legacyRoute("r2", "aa11", "New Test", "rp-nt2", ntGraph, 0),
		legacyRoute("r3", "aa11", "RT-1.7.0", "rp-rt", rtGraph, 0),
		legacyRoute("r4", "aa11", "New Test", "rp-nt2", ntGraph, 0),
		legacyRoute("r5", "aa11", "New Test", "rp-nt2", ntGraph, 0),
	}
}

func repairOutcome(t *testing.T, signer string) (rep, quar []string, s *routestore.Store) {
	t.Helper()
	dir := t.TempDir()
	legacyStore(t, dir, fieldDamage()...)
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	rep, quar, err = trust.RepairRouteOwners(s, "", func(pack string) string {
		if pack == "rp-rt" {
			return signer
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(rep)
	sort.Strings(quar)
	return rep, quar, s
}

func TestRepairRouteOwners_FieldDamage(t *testing.T) {
	rep, quar, s := repairOutcome(t, "bb22")
	if strings.Join(rep, ",") != "r3" || strings.Join(quar, ",") != "r1,r2" {
		t.Fatalf("with RT's mirror document: repaired %v quarantined %v", rep, quar)
	}
	if row, _ := s.GetRoute("r3"); row.PublisherID != "bb22" || row.NeedsReimport {
		t.Fatalf("r3: %+v", row)
	}
	for _, id := range []string{"r4", "r5"} {
		if row, _ := s.GetRoute(id); row.NeedsReimport || row.PublisherID != "aa11" {
			t.Fatalf("%s touched: %+v", id, row)
		}
	}
	rep, quar, _ = repairOutcome(t, "")
	if len(rep) != 0 || strings.Join(quar, ",") != "r1,r2,r3" {
		t.Fatalf("without proof: repaired %v quarantined %v", rep, quar)
	}
	// A document of another publisher proves nothing.
	rep, quar, _ = repairOutcome(t, "aa11")
	if len(rep) != 0 || strings.Join(quar, ",") != "r1,r2,r3" {
		t.Fatalf("wrong signer: repaired %v quarantined %v", rep, quar)
	}
}

// Two relays both keep the default name: a label names nobody for
// sure, and every RelayPack row of a multi-owner store is quarantined.
func TestRepairRouteOwners_AmbiguousLabelQuarantines(t *testing.T) {
	dir := t.TempDir()
	legacyStore(t, dir, legacyPublisher("aa11", "Family Relay Publisher"), legacyPublisher("bb22", "Family Relay Publisher"),
		legacyRoute("r1", "aa11", "Family Relay Publisher", "rp-a", graph14, 0),
		legacyRoute("r2", "bb22", "Family Relay Publisher", "rp-b", graph14, 0))
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rep, quar, err := trust.RepairRouteOwners(s, "", nil)
	sort.Strings(quar)
	if err != nil || len(rep) != 0 || strings.Join(quar, ",") != "r1,r2" {
		t.Fatalf("%v %v %v", rep, quar, err)
	}
}

// The phone's own sharing key never makes a label ambiguous.
func TestRepairRouteOwners_OwnShareFPIgnored(t *testing.T) {
	dir := t.TempDir()
	legacyStore(t, dir, legacyPublisher("aa11", "Alpha"), legacyPublisher("bb22", "Beta"), legacyPublisher("cc33", "Alpha"),
		legacyRoute("r1", "aa11", "Alpha", "rp-a", `[]`, 0),
		legacyRoute("x9", "bb22", "Beta", "rp-b", `[]`, 0))
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rep, quar, err := trust.RepairRouteOwners(s, "cc33", nil)
	if err != nil || len(rep)+len(quar) != 0 {
		t.Fatalf("%v %v %v", rep, quar, err)
	}
}

// The repair runs once. After it, two files saved by this build number
// the same routes; a second run must not see that as damage.
func TestRepairRouteOwners_OneShot(t *testing.T) {
	rep, quar, s := repairOutcome(t, "")
	if len(rep)+len(quar) == 0 {
		t.Fatal("no damage found")
	}
	a := &trust.StoreAdapter{S: s}
	trustImport(t, a, ntFixture(t))
	trustImport(t, a, rtFixture(t))
	before, err := s.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	rep, quar, err = trust.RepairRouteOwners(s, "", nil)
	if err != nil || rep != nil || quar != nil {
		t.Fatalf("second run: %v %v %v", rep, quar, err)
	}
	after, _ := s.ListRoutes()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("a second run changed rows")
	}
}
