package routestore

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func ownerTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func ownerRow(id, pub, pack string) RouteRow {
	return RouteRow{
		RouteID: id, TransportFamily: "vless-reality", Engine: "sing-box",
		SourceType: "trusted_provider", PublisherID: pub, PublisherLabel: "label-" + pub,
		TrustState: "tofu", ScarcityClass: "normal", ModesAllowed: []string{"normal"},
		ExpiresAt: "2026-05-26T19:00:00Z", ImportedAt: "2026-04-26T19:00:00Z",
		RelayPackID: pack,
	}
}

func secretsOf(t *testing.T, s *Store, id string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, k := range PerRouteSecretKeys(id) {
		if v, err := s.GetSecret(k); err == nil {
			out[k] = v
		}
	}
	return out
}

func TestUpsertRoute_RefusesAnotherPublishersRow(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "r1")
	seedPubRoute(t, s, "fpB", "r9")
	if err := s.PutSecret("route:r1", []byte(`{"type":"vless","server":"198.51.100.1"}`)); err != nil {
		t.Fatal(err)
	}
	before, _ := s.GetRoute("r1")
	beforeSecrets := secretsOf(t, s, "r1")

	in := ownerRow("r1", "fpB", "rp-b")
	in.PublisherLabel = "B"
	err := s.UpsertRoute(in)
	if !errors.Is(err, ErrRouteOwnerConflict) {
		t.Fatalf("UpsertRoute over another publisher's row: err = %v, want ErrRouteOwnerConflict", err)
	}
	after, _ := s.GetRoute("r1")
	if after.PublisherID != before.PublisherID || after.PublisherLabel != before.PublisherLabel ||
		after.RelayPackID != before.RelayPackID || after.TransportFamily != before.TransportFamily {
		t.Fatalf("row changed: before %+v after %+v", before, after)
	}
	afterSecrets := secretsOf(t, s, "r1")
	if len(afterSecrets) != len(beforeSecrets) {
		t.Fatalf("secrets changed: %d → %d", len(beforeSecrets), len(afterSecrets))
	}
	for k, v := range beforeSecrets {
		if !bytes.Equal(afterSecrets[k], v) {
			t.Fatalf("secret %s changed", k)
		}
	}
}

func TestUpsertRoute_SamePublisherUpdatesInPlace(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "r1")
	if err := s.RecordSuccess("r1", time.Date(2026, 4, 26, 20, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	in := ownerRow("r1", "fpA", "rp-a2")
	in.PublisherLabel = "A renamed"
	if err := s.UpsertRoute(in); err != nil {
		t.Fatalf("same publisher update: %v", err)
	}
	got, _ := s.GetRoute("r1")
	if got.PublisherLabel != "A renamed" || got.RelayPackID != "rp-a2" {
		t.Fatalf("not updated: %+v", got)
	}
	if got.LastSuccessBucket == "" {
		t.Fatal("history lost by an update")
	}
	if got.ManifestRouteID != "r1" {
		t.Fatalf("manifest id %q, want r1", got.ManifestRouteID)
	}
	// Case of the fingerprint does not make it another publisher.
	in.PublisherID = "FPA"
	if err := s.UpsertRoute(in); err != nil {
		t.Fatalf("same publisher, other case: %v", err)
	}
}

func TestUpsertRoute_KeepsManifestIDWhenNotGiven(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "x")
	in := ownerRow("abcd/r1", "fpA", "rp")
	in.ManifestRouteID = "r1"
	if err := s.UpsertRoute(in); err != nil {
		t.Fatal(err)
	}
	row, _ := s.GetRoute("abcd/r1")
	row.ManifestRouteID = ""
	if err := s.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	row, _ = s.GetRoute("abcd/r1")
	if row.ManifestRouteID != "r1" {
		t.Fatalf("manifest id %q, want r1", row.ManifestRouteID)
	}
	if id, ok, err := s.RouteIDFor("fpA", "r1"); err != nil || !ok || id != "abcd/r1" {
		t.Fatalf("RouteIDFor = %q %v %v", id, ok, err)
	}
}

func TestUpsertRoute_NeverClearsNeedsReimport(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "r1")
	if err := s.ApplyOwnerRepair([]OwnerRepairAction{{RouteID: "r1", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	row, _ := s.GetRoute("r1")
	if !row.NeedsReimport {
		t.Fatal("not quarantined")
	}
	// What bootstrap does: read the row and write it back.
	row.NeedsReimport = false
	if err := s.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	row, _ = s.GetRoute("r1")
	if !row.NeedsReimport {
		t.Fatal("UpsertRoute cleared needs_reimport")
	}
	if _, ok, _ := s.RouteIDFor("fpA", "r1"); ok {
		t.Fatal("RouteIDFor returned a quarantined row")
	}
}

func TestDeleteRoute_RemovesProfileEndpointSignedAtSubmode(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "r1")
	seedPubRoute(t, s, "fpB", "r2")
	for _, id := range []string{"r1", "r2"} {
		for _, k := range PerRouteSecretKeys(id) {
			if err := s.PutSecret(k, []byte("x")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.DeleteRoute("r1"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"route:r1", "endpoint:r1", "endpoint-signed-at:r1", "masque_submode:r1", "ladder_bind:r1"} {
		if _, err := s.GetSecret(k); err == nil {
			t.Fatalf("%s survived DeleteRoute", k)
		}
	}
	if got := secretsOf(t, s, "r2"); len(got) != len(PerRouteSecretKeys("r2")) {
		t.Fatalf("another route's secrets went: %d left", len(got))
	}
	if _, err := s.DeletePublisher("fpB"); err != nil {
		t.Fatal(err)
	}
	for _, k := range PerRouteSecretKeys("r2") {
		if _, err := s.GetSecret(k); err == nil {
			t.Fatalf("%s survived DeletePublisher", k)
		}
	}
}

// TestPerRouteSecretKeys_CoverEveryWriter reads the engine's sources
// for secrets_kv keys built as "<prefix>:" + <a route id> (or a
// "...Prefix" constant + a route id) and fails on any prefix that
// PerRouteSecretKeys does not remove: a new per-route secret must go
// with its route.
func TestPerRouteSecretKeys_CoverEveryWriter(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	known := map[string]bool{}
	for _, k := range PerRouteSecretKeys("\x00") {
		known[strings.TrimSuffix(k, "\x00")] = true
	}
	routeVar := `(?:[A-Za-z_][A-Za-z0-9_]*\.)?(?:[A-Za-z_]*[Rr]oute[Ii][Dd]|RouteID)\b`
	literal := regexp.MustCompile(`"([a-z][a-z0-9_:-]*:)"\s*\+\s*` + routeVar)
	constUse := regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*Prefix)\s*\+\s*` + routeVar)
	constDef := regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*Prefix)\s*=\s*"([^"]+)"`)
	consts := map[string]string{}
	type use struct{ file, name string }
	var uses []use
	found := map[string]string{}
	for _, dir := range []string{filepath.Join(root, "core"), filepath.Join(root, "bundle", "go")} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range literal.FindAllSubmatch(body, -1) {
				found[string(m[1])] = p
			}
			for _, m := range constDef.FindAllSubmatch(body, -1) {
				consts[string(m[1])] = string(m[2])
			}
			for _, m := range constUse.FindAllSubmatch(body, -1) {
				uses = append(uses, use{p, string(m[1])})
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range uses {
		if v, ok := consts[u.name]; ok {
			found[v] = u.file
		}
	}
	if len(found) < 5 {
		t.Fatalf("the scan found only %d prefixes; the patterns no longer match the sources", len(found))
	}
	// Strings built the same way that are not secrets_kv keys.
	notKeys := map[string]bool{
		"daal-3f:": true, // core/abi delegate.go: a signed payload's domain prefix
	}
	var missing []string
	for prefix, where := range found {
		if !known[prefix] && !notKeys[prefix] {
			rel, _ := filepath.Rel(root, where)
			missing = append(missing, prefix+" ("+rel+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("per-route secrets_kv prefixes that DeleteRoute leaves behind: %v", missing)
	}
}

func TestApplyOwnerRepair_FailureRollsBackAndIsNotDamage(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	seedPubRoute(t, s, "fpA", "r1")
	seedPubRoute(t, s, "fpB", "r2")
	restore := SetApplyOwnerRepairHookForTest(func() error { return errors.New("injected") })
	err = s.ApplyOwnerRepair([]OwnerRepairAction{{RouteID: "r1", Quarantine: true}})
	restore()
	if err == nil {
		t.Fatal("injected failure not reported")
	}
	if isDamage(err) || errors.Is(err, ErrDamaged) {
		t.Fatalf("a repair failure reads as damage: %v", err)
	}
	if done, _ := s.OwnerRepairDone(); done {
		t.Fatal("user_version set by a failed repair")
	}
	r1, _ := s.GetRoute("r1")
	if r1.NeedsReimport || r1.OwnerUnchecked {
		t.Fatalf("row changed by a failed repair: %+v", r1)
	}
	// An action that is not a quarantine aborts the whole: the repair
	// never moves a row.
	err = s.ApplyOwnerRepair([]OwnerRepairAction{{RouteID: "r1", Quarantine: true}, {RouteID: "r2"}})
	if err == nil {
		t.Fatal("a non-quarantine action was applied")
	}
	if r1, _ = s.GetRoute("r1"); r1.NeedsReimport {
		t.Fatal("half a repair applied")
	}
	s.Close()
	// The store still opens normally.
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen after a failed repair: %v", err)
	}
	defer s2.Close()
	if err := s2.ApplyOwnerRepair(nil); err != nil {
		t.Fatal(err)
	}
	if done, _ := s2.OwnerRepairDone(); !done {
		t.Fatal("an empty repair did not mark the store done")
	}
}

func TestDeleteSuperseded_OnlyMatchingRows(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "x")
	seedPubRoute(t, s, "fpB", "y")
	seedPubRoute(t, s, "fpC", "z")
	rows := []struct {
		row        RouteRow
		label      string
		quarantine bool
	}{
		{ownerRow("q1", "fpB", "rp-x"), "Beta", true},     // (a) quarantined, its label is the file's name
		{ownerRow("q2", "fpA", "rp-x"), "Other", true},    // (a) quarantined, the signer's own
		{ownerRow("q3", "fpP", "rp-y"), "Old", true},      // (a) quarantined, the rotation prior's
		{ownerRow("q4", "fpC", "rp-x"), "Gamma", true},    // quarantined, someone else's: kept
		{ownerRow("u1", "fpC", "rp-a"), " Alpha ", false}, // (b) unchecked, file's pack and name
		{ownerRow("u2", "fpC", "rp-z"), "Alpha", false},   // unchecked, another pack: kept
		{ownerRow("u3", "fpC", "rp-a"), "Gamma", false},   // unchecked, another name: kept
		{ownerRow("u4", "fpA", "rp-a"), "Alpha", false},   // unchecked, the signer's own: kept
		{ownerRow("l1", "fpC", "rp-a"), "Alpha", false},   // checked (written since): kept
	}
	for _, r := range rows {
		r.row.PublisherLabel = r.label
		r.row.OwnerUnchecked = r.row.RouteID[0] == 'u' || r.row.RouteID[0] == 'q'
		if r.row.PublisherID == "fpP" {
			if err := s.UpsertPublisher(PublisherRow{PublisherID: "fpP", DisplayName: "p", TrustLevel: "tofu_friend",
				FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", KeyStatus: "active"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.UpsertRoute(r.row); err != nil {
			t.Fatal(err)
		}
		if err := s.PutSecret("route:"+r.row.RouteID, []byte("p")); err != nil {
			t.Fatal(err)
		}
		if r.quarantine {
			if err := s.ApplyOwnerRepair([]OwnerRepairAction{{RouteID: r.row.RouteID, Quarantine: true}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Name match on a quarantined row needs a RelayPack save.
	got, err := s.DeleteSuperseded("fpA", "fpP", "Beta", false, nil)
	sort.Strings(got)
	if err != nil || strings.Join(got, ",") != "q2,q3" {
		t.Fatalf("no RelayPack: deleted %v %v, want q2,q3", got, err)
	}
	got, err = s.DeleteSuperseded("fpA", "", "Beta", true, []string{"rp-a"})
	if err != nil || strings.Join(got, ",") != "q1" {
		t.Fatalf("by name: deleted %v %v, want q1", got, err)
	}
	got, err = s.DeleteSuperseded("fpA", "", " Alpha", true, []string{"rp-a"})
	if err != nil || strings.Join(got, ",") != "u1" {
		t.Fatalf("unchecked copies: deleted %v %v, want u1", got, err)
	}
	for _, id := range []string{"q4", "u2", "u3", "u4", "l1"} {
		if ok, _ := s.RouteExists(id); !ok {
			t.Fatalf("%s removed", id)
		}
	}
	if _, err := s.GetSecret("route:u1"); err == nil {
		t.Fatal("a removed row's profile stayed")
	}
	if _, err := s.GetSecret("route:u2"); err != nil {
		t.Fatal("a kept row's profile went")
	}
	// An empty name matches nothing.
	if got, _ := s.DeleteSuperseded("fpZ", "", "", true, []string{"rp-a", "rp-z"}); len(got) != 0 {
		t.Fatalf("empty name deleted %v", got)
	}
}

// owner_unchecked round-trips: a save builds rows with false and clears
// it; a read-modify-write (bootstrap) carries it back.
func TestUpsertRoute_OwnerUncheckedRoundTrip(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "x")
	in := ownerRow("r1", "fpA", "rp-a")
	in.OwnerUnchecked = true
	if err := s.UpsertRoute(in); err != nil {
		t.Fatal(err)
	}
	row, _ := s.GetRoute("r1")
	if !row.OwnerUnchecked {
		t.Fatal("not stored")
	}
	if err := s.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	if row, _ = s.GetRoute("r1"); !row.OwnerUnchecked {
		t.Fatal("a read-modify-write cleared it")
	}
	if err := s.UpsertRoute(ownerRow("r1", "fpA", "rp-a")); err != nil {
		t.Fatal(err)
	}
	if row, _ = s.GetRoute("r1"); row.OwnerUnchecked {
		t.Fatal("a save did not clear it")
	}
}

// The repair's own step: version 0 gets the quarantines and the mark,
// version 1 (the first build of the repair) the mark only, version 2
// nothing. Only RelayPack rows are marked.
func TestApplyOwnerRepairOnce_Versions(t *testing.T) {
	for _, v := range []int{0, 1, 2} {
		s := ownerTestStore(t)
		seedPubRoute(t, s, "fpA", "x")
		for _, r := range []RouteRow{ownerRow("r1", "fpA", "rp-a"), ownerRow("r2", "fpA", "rp-a"), ownerRow("p1", "fpA", "")} {
			if err := s.UpsertRoute(r); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v)); err != nil {
			t.Fatal(err)
		}
		applied, err := s.ApplyOwnerRepairOnce([]OwnerRepairAction{{RouteID: "r1", Quarantine: true}})
		if err != nil || applied != (v < 2) {
			t.Fatalf("v%d: applied %v %v", v, applied, err)
		}
		r1, _ := s.GetRoute("r1")
		r2, _ := s.GetRoute("r2")
		p1, _ := s.GetRoute("p1")
		if r1.NeedsReimport != (v == 0) {
			t.Fatalf("v%d: quarantine %v", v, r1.NeedsReimport)
		}
		if r2.OwnerUnchecked != (v < 2) || r2.NeedsReimport || p1.OwnerUnchecked {
			t.Fatalf("v%d: marks %+v %+v", v, r2, p1)
		}
		if got, _ := s.OwnerRepairVersion(); got != 2 {
			t.Fatalf("v%d: version %d after", v, got)
		}
	}
}

func TestPackRowsOfOthers(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "x")
	seedPubRoute(t, s, "fpB", "y")
	a := ownerRow("r1", "fpA", "rp")
	a.OwnerUnchecked = true
	for _, r := range []RouteRow{a, ownerRow("r2", "fpB", "rp"), ownerRow("r3", "fpA", "rp-other")} {
		if err := s.UpsertRoute(r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.PackRowsOfOthers("rp", "FPB")
	if err != nil || len(got) != 1 || got[0].RouteID != "r1" || !got[0].OwnerUnchecked || got[0].PublisherID != "fpA" {
		t.Fatalf("%+v %v", got, err)
	}
	// An unchecked row does not hold the pack for PackHeldByOther.
	if held, _ := s.PackHeldByOther("rp", "fpB"); held {
		t.Fatal("an unchecked row held the pack")
	}
	if held, _ := s.PackHeldByOther("rp", "fpA"); !held {
		t.Fatal("fpB's checked row did not hold the pack")
	}
}

func TestPackHeldByOtherAndRehome(t *testing.T) {
	s := ownerTestStore(t)
	seedPubRoute(t, s, "fpA", "x")
	seedPubRoute(t, s, "fpB", "y")
	if err := s.UpsertRoute(ownerRow("r1", "fpA", "rp-a")); err != nil {
		t.Fatal(err)
	}
	if held, _ := s.PackHeldByOther("rp-a", "fpB"); !held {
		t.Fatal("rp-a is held by fpA")
	}
	if held, _ := s.PackHeldByOther("rp-a", "fpB", "FPA"); held {
		t.Fatal("fpA is listed as an owner")
	}
	if moved, err := s.RehomeRoute("r1", "fpZ", "fpB"); err != nil || moved {
		t.Fatalf("rehome from a non-owner: %v %v", moved, err)
	}
	if moved, err := s.RehomeRoute("r1", "fpA", "fpB"); err != nil || !moved {
		t.Fatalf("rehome: %v %v", moved, err)
	}
	if n, err := s.MarkPublisherRouteRevoked("fpA", "r1"); err != nil || n != 0 {
		t.Fatalf("revoked under the old owner: %d %v", n, err)
	}
	if n, err := s.MarkPublisherRouteRevoked("fpB", "r1"); err != nil || n != 1 {
		t.Fatalf("revoke: %d %v", n, err)
	}
}
