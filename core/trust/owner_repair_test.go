package trust_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/core/bootstrap"
	"daal/core/refresh"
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

func legacyPublisherLevel(id, name, level string) string {
	return fmt.Sprintf(`INSERT INTO publishers (publisher_id, display_name, trust_level, first_seen, last_seen_bundle, key_status)
VALUES ('%s', '%s', '%s', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'active')`, id, name, level)
}

// rawPublishers reads every publishers row as stored.
func rawPublishers(t *testing.T, dir string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT * FROM publishers ORDER BY publisher_id`)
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

func openLegacy(t *testing.T, stmts ...string) (string, *routestore.Store) {
	t.Helper()
	dir := t.TempDir()
	legacyStore(t, dir, stmts...)
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return dir, s
}

// A phone with one relay's file — the common case — opens under this
// build and keeps every id, every history column, every per-route secret
// (standby key, update secrets, endpoint and its date) and every pin,
// byte for byte. The repair takes no action; it marks the RelayPack rows
// (and only those) owner_unchecked and the store version 2.
func TestRepairRouteOwners_SingleFileStoreUntouched(t *testing.T) {
	dir := t.TempDir()
	stmts := []string{legacyPublisher("aa11", "Family Relay Publisher"), legacyPublisher("cc33", "My Daal"),
		legacyPublisherLevel("ff99", "Daal Project Root", "official")}
	for i, id := range []string{"r1", "r2", "r3", "r4"} {
		manual := 0
		if i == 3 {
			manual = 1
		}
		stmts = append(stmts, legacyRoute(id, "aa11", "Family Relay Publisher", "rp-one", graph14, manual))
	}
	// A link pasted on this phone: not a RelayPack row.
	stmts = append(stmts, legacyRoute("p1", "cc33", "My Daal", "", `[]`, 0))
	legacyStore(t, dir, stmts...)
	before := rawRows(t, dir, legacyColumns)
	pinsBefore := rawPublishers(t, dir)

	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2", "r3", "r4", "p1"} {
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
	quar, err := trust.RepairRouteOwners(s, "cc33")
	if err != nil || len(quar) != 0 {
		t.Fatalf("repair on a one-file store: %v %v", quar, err)
	}
	s.Close()
	if v := userVersion(t, dir); v != 2 {
		t.Fatalf("user_version %d, want 2", v)
	}
	check := func(when string) {
		if got := rawRows(t, dir, legacyColumns); !reflect.DeepEqual(got, before) {
			t.Fatalf("%s: rows changed:\n%v\n%v", when, before, got)
		}
		if got := rawSecrets(t, dir); !reflect.DeepEqual(got, secretsBefore) {
			t.Fatalf("%s: secrets changed", when)
		}
		if got := rawPublishers(t, dir); !reflect.DeepEqual(got, pinsBefore) {
			t.Fatalf("%s: pins changed", when)
		}
		want := []string{
			"[]interface {}{\"p1\", 1, 0, 0}",
			"[]interface {}{\"r1\", 1, 0, 1}", "[]interface {}{\"r2\", 1, 0, 1}",
			"[]interface {}{\"r3\", 1, 0, 1}", "[]interface {}{\"r4\", 1, 0, 1}",
		}
		if got := rawRows(t, dir, "route_id, route_id = manifest_route_id, needs_reimport, owner_unchecked"); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: manifest id / quarantine / mark:\n%v", when, got)
		}
	}
	check("after the repair")
	// A second open and repair change nothing.
	s2, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if quar, err := trust.RepairRouteOwners(s2, "cc33"); err != nil || quar != nil {
		t.Fatalf("second repair: %v %v", quar, err)
	}
	row, _ := s2.GetRoute("r4")
	if !row.ManualOnly {
		t.Fatal("manual_only lost")
	}
	s2.Close()
	check("after a second open")
}

// T1: a phone that only ever held one relay's file, with everything a
// real one carries beside it: the relay renamed itself (X → Y; the
// refresh relabelled the new pack's rows, a leftover row of the old pack
// kept X), no usable mirror document, the Tier-1 "official" pin that
// holds no row, the phone's own sharing key with a pasted link, and a
// seed (directory) publisher with a pack of its own. Nothing is
// quarantined.
func TestRepairRouteOwners_OneRelayPhoneLosesNothing(t *testing.T) {
	_, s := openLegacy(t,
		legacyPublisher("aa11", "Y"),
		legacyPublisherLevel("ff99", "Daal Project Root", "official"),
		legacyPublisher("cc33", "My Daal"),
		legacyPublisherLevel("dd44", "Daal Directory", "official"),
		legacyRoute("r1", "aa11", "Y", "rp-new", graph14, 0),
		legacyRoute("r2", "aa11", "Y", "rp-new", graph14, 0),
		legacyRoute("r3", "aa11", "Y", "rp-new", graph14, 0),
		legacyRoute("r5", "aa11", "X", "rp-old", `[{"tag":"t","members":["r1","r5"]}]`, 0),
		legacyRoute("p1", "cc33", "My Daal", "", `[]`, 0),
		legacyRoute("d1", "dd44", "Daal Directory", "rp-seed", `[]`, 0))
	// An expired or foreign document under the pack's slot proves
	// nothing either way; the repair does not read it.
	if err := s.PutSecret(trust.FreshnessMirrorsKey("rp-new"), []byte(`{"kind":"daal/freshness-mirrors-v1","not_after":"2020-01-01T00:00:00Z"}`)); err != nil {
		t.Fatal(err)
	}
	quar, err := trust.RepairRouteOwners(s, "cc33")
	if err != nil || len(quar) != 0 {
		t.Fatalf("quarantined %v (%v)", quar, err)
	}
	rows, _ := s.ListRoutes()
	for _, r := range rows {
		if r.NeedsReimport {
			t.Fatalf("%s quarantined", r.RouteID)
		}
	}
}

// T3: the label rule, and only it.
func TestPlanOwnerRepair_LabelRule(t *testing.T) {
	pubs := []routestore.PublisherRow{
		{PublisherID: "aa11", DisplayName: "Alpha"},
		{PublisherID: "bb22", DisplayName: "Beta"},
		{PublisherID: "cc33", DisplayName: "Gamma"},
		{PublisherID: "dd44", DisplayName: "Gamma"},
		{PublisherID: "ee55", DisplayName: "Mine"},
		{PublisherID: "k1", DisplayName: "Kay"},
		{PublisherID: "k2", DisplayName: "Kay"},
	}
	row := func(id, pid, label, pack string) routestore.RouteRow {
		return routestore.RouteRow{RouteID: id, PublisherID: pid, PublisherLabel: label, RelayPackID: pack, TrustState: "tofu"}
	}
	quarantined := row("q4", "AA11", "Beta", "rp")
	revoked := row("k9", "aa11", "Beta", "rp")
	revoked.TrustState = "revoked"
	already := row("k10", "aa11", "Beta", "rp")
	already.NeedsReimport = true
	rows := []routestore.RouteRow{
		row("q1", "aa11", "Beta", "rp"),   // names exactly one other publisher
		row("q2", "aa11", " Beta ", "rp"), // trimmed
		row("q3", "zz99", "Beta", "rp"),   // a publisher with no pin
		quarantined,                       // id case does not matter
		row("k1", "aa11", "Gamma", "rp"),  // two others carry it
		row("k2", "aa11", "", "rp"),       // no label
		row("k3", "aa11", "Alpha", "rp"),  // its own name
		row("k4", "aa11", "Mine", "rp"),   // the own sharing key's name
		row("k5", "k1", "Kay", "rp"),      // a rotated pair with one name
		row("k6", "k2", "Kay", "rp"),
		row("k7", "aa11", "Beta", ""),   // not a RelayPack row
		row("k8", "ee55", "Beta", "rp"), // the own sharing key's row
		revoked, already,
		row("k11", "aa11", "Nobody", "rp"), // a name nobody carries
	}
	var got []string
	for _, a := range trust.PlanOwnerRepair(rows, pubs, "EE55") {
		if !a.Quarantine {
			t.Fatalf("%s: not a quarantine", a.RouteID)
		}
		got = append(got, a.RouteID)
	}
	if strings.Join(got, ",") != "q1,q2,q3,q4" {
		t.Fatalf("quarantined %v", got)
	}
}

// T4: a store the first build of the repair saw (version 1) gets the
// mark only: no new quarantine, the old ones stay.
func TestRepairRouteOwners_VersionOneGetsMarkOnly(t *testing.T) {
	dir, s := openLegacy(t, legacyPublisher("aa11", "Alpha"), legacyPublisher("bb22", "Beta"),
		legacyRoute("r1", "aa11", "Alpha", "rp-a", `[]`, 0),
		legacyRoute("r2", "aa11", "Beta", "rp-b", `[]`, 0),
		legacyRoute("r3", "aa11", "Alpha", "rp-a", `[]`, 0))
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "daal.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{`UPDATE routes SET needs_reimport = 1 WHERE route_id = 'r3'`, `PRAGMA user_version = 1`} {
		if _, err := db.Exec(st); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err = routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	quar, err := trust.RepairRouteOwners(s, "")
	if err != nil || len(quar) != 0 {
		t.Fatalf("quarantined %v (%v)", quar, err)
	}
	if got := rawRows(t, dir, "route_id, needs_reimport, owner_unchecked"); strings.Join(got, ";") !=
		`[]interface {}{"r1", 0, 1};[]interface {}{"r2", 0, 1};[]interface {}{"r3", 1, 1}` {
		t.Fatalf("%v", got)
	}
	if v, _ := s.OwnerRepairVersion(); v != 2 {
		t.Fatalf("version %d", v)
	}
}

// fieldDamage is the test phones' damage (2026-12-10), with the
// fixtures' keys and names: NT's file first (r1..r5), RT's over r3 (the
// row kept NT's id, took RT's label and pack), RT's Naive route over a
// number RT's file no longer has (r6, a pack no document proves), then
// NT's refresh merged its address into r1/r2 (hybrids: NT's label and
// pack, nothing signed tells them apart) and moved NT's rows to a new
// pack.
func fieldDamage(t *testing.T) (stmts []string, ntFP, rtFP, rtPack string) {
	nt, rt := ntFixture(t), rtFixture(t)
	ntFP, rtFP, rtPack = fixtureFP(t, nt), fixtureFP(t, rt), fixturePack(t, rt)
	const ntName, rtName = "Family Relay Publisher", "Other Relay"
	ntGraph := `[{"tag":"public_ip:203.0.113.9","members":["r1","r2","r3","r4","r5"]}]`
	rtGraph := `[{"tag":"public_ip:203.0.113.77","members":["r1","r2","r3"]}]`
	naive := strings.Replace(legacyRoute("r6", ntFP, rtName, "rp-rt-unproven", rtGraph, 0), "'vless-reality'", "'naive'", 1)
	return []string{
		legacyPublisher(ntFP, ntName),
		legacyPublisher(rtFP, rtName),
		legacyRoute("r1", ntFP, ntName, "rp-nt2", ntGraph, 0),
		legacyRoute("r2", ntFP, ntName, "rp-nt2", ntGraph, 0),
		legacyRoute("r3", ntFP, rtName, rtPack, rtGraph, 0),
		legacyRoute("r4", ntFP, ntName, "rp-nt2", ntGraph, 0),
		legacyRoute("r5", ntFP, ntName, "rp-nt2", ntGraph, 0),
		naive,
	}, ntFP, rtFP, rtPack
}

// T6 / T7: the Sony's damage (G2). The repair quarantines the rows
// whose label names RT (r3, and the Naive r6 in a pack nothing proves);
// RT's file, imported again, removes both (by its signed name) and
// leaves one card of RT's: every row labelled with RT's name is RT's
// and live. NT's rows, hybrids included, are not touched.
func TestRepairRouteOwners_FieldDamage(t *testing.T) {
	stmts, ntFP, rtFP, _ := fieldDamage(t)
	dir, s := openLegacy(t, stmts...)
	quar, err := trust.RepairRouteOwners(s, "")
	sort.Strings(quar)
	if err != nil || strings.Join(quar, ",") != "r3,r6" {
		t.Fatalf("quarantined %v (%v)", quar, err)
	}
	ntRows := func() []string {
		var out []string
		for _, r := range rawRows(t, dir, "route_id, publisher_id, publisher_label, relay_pack_id, needs_reimport, last_success_bucket") {
			if !strings.Contains(r, "Other Relay") {
				out = append(out, r)
			}
		}
		return out
	}
	before := ntRows()
	var removed []string
	a := &trust.StoreAdapter{S: s, OnRoutesRemoved: func(ids []string) { removed = append(removed, ids...) }}
	trustImport(t, a, rtFixture(t))
	sort.Strings(removed)
	if strings.Join(removed, ",") != "r3,r6" {
		t.Fatalf("removed %v", removed)
	}
	if got := ntRows(); !reflect.DeepEqual(got, before) {
		t.Fatalf("NT's rows changed:\n%v\n%v", before, got)
	}
	rows, _ := s.ListRoutes()
	n := 0
	for _, r := range rows {
		if strings.TrimSpace(r.PublisherLabel) != "Other Relay" {
			if r.PublisherID != ntFP {
				t.Fatalf("%s: %s", r.RouteID, r.PublisherID)
			}
			continue
		}
		n++
		if r.PublisherID != rtFP || r.NeedsReimport {
			t.Fatalf("a second RT card: %s %s %v", r.RouteID, r.PublisherID, r.NeedsReimport)
		}
	}
	if n != 3 {
		t.Fatalf("%d RT rows", n)
	}
}

// The repair runs once. After it, two files saved by this build number
// the same routes; a second run must not see that as damage.
func TestRepairRouteOwners_OneShot(t *testing.T) {
	stmts, _, _, _ := fieldDamage(t)
	_, s := openLegacy(t, stmts...)
	if quar, err := trust.RepairRouteOwners(s, ""); err != nil || len(quar) == 0 {
		t.Fatalf("no damage found: %v", err)
	}
	a := &trust.StoreAdapter{S: s}
	trustImport(t, a, ntFixture(t))
	trustImport(t, a, rtFixture(t))
	before, err := s.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	quar, err := trust.RepairRouteOwners(s, "")
	if err != nil || quar != nil {
		t.Fatalf("second run: %v %v", quar, err)
	}
	after, _ := s.ListRoutes()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("a second run changed rows")
	}
}

// tryImport imports body, answering a trust prompt, and returns what
// came of it.
func tryImport(a *trust.StoreAdapter, body []byte) (importer.Verdict, error) {
	now := time.Now().UTC()
	v, err := importer.ImportBytes(body, a, wordlists(), now)
	if err == nil && v.Kind == importer.VerdictTrustPromptNeeded {
		v, err = importer.AcceptTrustPrompt("trust", body, a, wordlists(), now)
	}
	return v, err
}

// T8: both relays kept one name, and the old build saved B's file over
// every one of A's rows: each row is A's id, B's pack, the shared name.
// No label rule can see it, so every row is kept, marked unchecked.
// B's file, imported again, is let in by the mark (every other row in
// its pack is unchecked and carries its signed name), and the copies
// go: one card, under B, and B's pack has one publisher.
func TestSaveImport_UncheckedCopiesLetTheirFileIn(t *testing.T) {
	rt := rtFixture(t)
	rtFP, rtPack := fixtureFP(t, rt), fixturePack(t, rt)
	const name = "Other Relay"
	setup := func(t *testing.T, label string) *routestore.Store {
		_, s := openLegacy(t, legacyPublisher("aa11", label), legacyPublisher(rtFP, name),
			legacyRoute("r1", "aa11", label, rtPack, `[]`, 0),
			legacyRoute("r2", "aa11", label, rtPack, `[]`, 0),
			legacyRoute("r3", "aa11", label, rtPack, `[]`, 0))
		if quar, err := trust.RepairRouteOwners(s, ""); err != nil || len(quar) != 0 {
			t.Fatalf("quarantined %v (%v)", quar, err)
		}
		return s
	}

	s := setup(t, name)
	var removed []string
	a := &trust.StoreAdapter{S: s, OnRoutesRemoved: func(ids []string) { removed = append(removed, ids...) }}
	trustImport(t, a, rt)
	sort.Strings(removed)
	if strings.Join(removed, ",") != "r1,r2,r3" {
		t.Fatalf("removed %v", removed)
	}
	rows, _ := s.ListRoutes()
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	for _, r := range rows {
		if r.PublisherID != rtFP || r.RelayPackID != rtPack || r.OwnerUnchecked || r.NeedsReimport {
			t.Fatalf("%+v", r)
		}
	}
	if got := endpointServer(t, s, rows[0].RouteID); got != "203.0.113.77" {
		t.Fatalf("B's route points at %s", got)
	}

	// A row of A's written since the fix holds the pack: refused.
	s = setup(t, name)
	if err := s.UpsertRoute(routestore.RouteRow{RouteID: "x1", ManifestRouteID: "x1", TransportFamily: "vless-reality",
		Engine: "sing-box", SourceType: "trusted_provider", PublisherID: "aa11", PublisherLabel: name, TrustState: "tofu",
		ScarcityClass: "normal", ExpiresAt: "2030-01-01T00:00:00Z", ImportedAt: "2026-12-10T00:00:00Z", RelayPackID: rtPack}); err != nil {
		t.Fatal(err)
	}
	a = &trust.StoreAdapter{S: s}
	if v, err := tryImport(a, rt); v.Kind == importer.VerdictImported || !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("a checked row of another publisher let the file in: %+v %v", v, err)
	}

	// Unchecked rows with another name: refused, nothing removed.
	s = setup(t, "Family Relay Publisher")
	a = &trust.StoreAdapter{S: s}
	if v, err := tryImport(a, rt); v.Kind == importer.VerdictImported || !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("rows with another name let the file in: %+v %v", v, err)
	}
	if rows, _ := s.ListRoutes(); len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
}

// T8, the mark: a save by the row's own publisher clears it; a
// read-modify-write (what bootstrap does) keeps it.
func TestSaveImport_ClearsOwnerUnchecked(t *testing.T) {
	nt := ntFixture(t)
	ntFP, ntPack := fixtureFP(t, nt), fixturePack(t, nt)
	const name = "Family Relay Publisher"
	_, s := openLegacy(t, legacyPublisher(ntFP, name),
		legacyRoute("r1", ntFP, name, ntPack, `[]`, 0),
		legacyRoute("r2", ntFP, name, ntPack, `[]`, 0))
	if _, err := trust.RepairRouteOwners(s, ""); err != nil {
		t.Fatal(err)
	}
	row, _ := s.GetRoute("r1")
	if !row.OwnerUnchecked {
		t.Fatal("not marked")
	}
	if err := s.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	if row, _ = s.GetRoute("r1"); !row.OwnerUnchecked {
		t.Fatal("a read-modify-write cleared the mark")
	}
	trustImport(t, &trust.StoreAdapter{S: s}, nt)
	for _, id := range []string{"r1", "r2"} {
		if row, _ := s.GetRoute(id); row.OwnerUnchecked || row.PublisherID != ntFP {
			t.Fatalf("%s after its file: %+v", id, row)
		}
	}
}

// T9: a hybrid row (NT's address merged into RT's credentials, NT's
// label and pack) cannot be told apart by anything signed: it is kept,
// and NT's file, imported again, rewrites it in place under its key.
func TestRepairRouteOwners_HybridKeptAndRewritten(t *testing.T) {
	nt, rt := ntFixture(t), rtFixture(t)
	ntFP, rtFP, ntPack := fixtureFP(t, nt), fixtureFP(t, rt), fixturePack(t, nt)
	_, s := openLegacy(t, legacyPublisher(ntFP, "Family Relay Publisher"), legacyPublisher(rtFP, "Other Relay"),
		legacyRoute("r1", ntFP, "Family Relay Publisher", ntPack, `[]`, 0))
	if err := s.PutSecret("route:r1", []byte(`{"type":"vless","server":"203.0.113.9","server_port":443,"uuid":"99999999-8888-7777-6666-555555555555"}`)); err != nil {
		t.Fatal(err)
	}
	if quar, err := trust.RepairRouteOwners(s, ""); err != nil || len(quar) != 0 {
		t.Fatalf("quarantined %v (%v)", quar, err)
	}
	trustImport(t, &trust.StoreAdapter{S: s}, nt)
	id, ok, err := s.RouteIDFor(ntFP, "r1")
	if err != nil || !ok || id != "r1" {
		t.Fatalf("NT's r1 under %q %v %v", id, ok, err)
	}
	profile, _ := s.GetSecret("route:r1")
	if !strings.Contains(string(profile), "11111111-2222-3333-4444-555555555555") {
		t.Fatal("the hybrid was not rewritten with NT's credential")
	}
}

// resignMirrors is raw (a mirror document) signed by priv instead.
func resignMirrors(t *testing.T, raw []byte, priv ed25519.PrivateKey) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "signature_hex")
	delete(doc, "subkey_cert")
	doc["publisher_pub_hex"] = hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc["signature_hex"] = hex.EncodeToString(ed25519.Sign(priv, body))
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// replaceMember returns body (a .sbp) with member name's bytes replaced.
func replaceMember(t *testing.T, body []byte, name string, data []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == name {
			raw = data
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(raw)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func verifyMirrorsNow(raw []byte, pack string, ok func(string) bool) string {
	return refresh.MirrorDocumentSigner(raw, pack, ok, time.Now().UTC())
}

// T5: the mirror member is not covered by manifest.sig. A valid
// document of another pinned key, planted in a pack's slot (as an old
// build stored any file's member raw), proves nothing: the repair takes
// no action and every save of the pack's own publisher goes on. A file
// carrying another key's document, or a junk one claiming the right
// key, never replaces what is stored; the file's own signer's document,
// or one of the key it rotated from, does.
func TestSaveImport_MirrorDocumentsVerifiedAtWrite(t *testing.T) {
	nt := ntFixture(t)
	ntFP, ntPack := fixtureFP(t, nt), fixturePack(t, nt)
	ntDoc, ok := bootstrap.ArchiveEntry(nt, refresh.MirrorsArchivePath)
	if !ok {
		t.Fatal("fixture carries no mirror document")
	}
	_, forgerPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(forgerPriv.Public().(ed25519.PublicKey))
	forgerFP := hex.EncodeToString(sum[:])
	forged := resignMirrors(t, ntDoc, forgerPriv)
	if got := verifyMirrorsNow(forged, ntPack, func(string) bool { return true }); got != forgerFP {
		t.Fatalf("the forged document does not verify (%q): the test proves nothing", got)
	}
	const name = "Family Relay Publisher"
	_, s := openLegacy(t, legacyPublisher(ntFP, name), legacyPublisher(forgerFP, "Forger"),
		legacyRoute("r1", ntFP, name, ntPack, `[]`, 0),
		legacyRoute("r2", ntFP, name, ntPack, `[]`, 0))
	if err := s.PutSecret(trust.FreshnessMirrorsKey(ntPack), bytes.Clone(forged)); err != nil {
		t.Fatal(err)
	}
	if quar, err := trust.RepairRouteOwners(s, ""); err != nil || len(quar) != 0 {
		t.Fatalf("the repair acted on a document: %v %v", quar, err)
	}
	stored := func() []byte {
		raw, _ := s.GetSecret(trust.FreshnessMirrorsKey(ntPack))
		return raw
	}
	a := &trust.StoreAdapter{S: s, VerifyMirrors: verifyMirrorsNow}

	// Carrying another key's document, or a junk one: imported, the
	// slot as it was.
	tampered := bytes.Replace(ntDoc, []byte("bunny"), []byte("bunnz"), 1)
	for _, doc := range [][]byte{forged, tampered} {
		trustImport(t, a, replaceMember(t, nt, refresh.MirrorsArchivePath, doc))
		if !bytes.Equal(stored(), forged) {
			t.Fatal("a document not signed by the file's signer was stored")
		}
	}
	// Its own: stored.
	trustImport(t, a, nt)
	if !bytes.Equal(stored(), ntDoc) {
		t.Fatal("the file's own document was not stored")
	}
	trustImport(t, a, replaceMember(t, nt, refresh.MirrorsArchivePath, forged))
	if !bytes.Equal(stored(), ntDoc) {
		t.Fatal("another key's document replaced the publisher's own")
	}

	// A freshness refresh of the pack (its L3 move) goes on.
	rotated := mustReadFile(t, filepath.Join(testRepoRoot(), "core", "abi", "testdata", "freshness-3mirrors-rotated.sbp"))
	sha := sha256.Sum256(rotated)
	if v, err := importer.ApplyVerifiedRefresh(rotated, hex.EncodeToString(sha[:]), []string{ntPack}, a, wordlists(), time.Now().UTC()); err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("refresh: %+v %v", v, err)
	}

	// A verified rotation's save goes on, and a document signed by the
	// key it rotates from is stored.
	if err := s.DeleteSecret(trust.FreshnessMirrorsKey(ntPack)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSecret(trust.FreshnessMirrorsKey(ntPack), bytes.Clone(forged)); err != nil {
		t.Fatal(err)
	}
	newFP := strings.Repeat("ab", 32)
	err = a.SaveImport(importer.PublisherInput{Fingerprint: newFP, DisplayName: name, TrustLevel: "tofu_friend",
		KeyStatus: "active", FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", RotatedFrom: ntFP},
		[]importer.RouteInput{{RouteID: "k2/x1", ManifestRouteID: "x1", TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", TrustState: "tofu", ScarcityClass: "normal", ExpiresAt: "2030-01-01T00:00:00Z",
			ImportedAt: "2026-01-01T00:00:00Z", Endpoint: []byte(`{"v":1,"server":"203.0.113.9","port":443}`),
			RelayPack: &importer.RelayPackMeta{RelayPackID: ntPack, FreshnessMirrorsJSON: string(ntDoc)}}})
	if err != nil {
		t.Fatalf("rotation save: %v", err)
	}
	if !bytes.Equal(stored(), ntDoc) {
		t.Fatal("the rotation prior's document was not stored")
	}
}

// Nothing is saved beside rows the repair has not looked at: a save
// runs it first, and is refused while it cannot run.
func TestSaveImport_WaitsForOwnerRepair(t *testing.T) {
	_, s := openLegacy(t, legacyPublisher("aa11", "X"),
		legacyRoute("r1", "aa11", "X", "rp-x", `[]`, 0))
	restore := routestore.SetApplyOwnerRepairHookForTest(func() error { return errors.New("disk full") })
	a := &trust.StoreAdapter{S: s}
	v, err := tryImport(a, rtFixture(t))
	if err == nil || v.Kind == importer.VerdictImported {
		t.Fatalf("saved before the repair ran: %+v %v", v, err)
	}
	if rows, _ := s.ListRoutes(); len(rows) != 1 {
		t.Fatalf("%d rows written", len(rows))
	}
	restore()
	trustImport(t, a, rtFixture(t))
	if done, _ := s.OwnerRepairDone(); !done {
		t.Fatal("repair not marked done by the save")
	}
}
