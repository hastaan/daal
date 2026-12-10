package abi

// Two relays' files on one phone (field bug, 2026-12-10). Both packs
// number their routes r1, r2, …; before route ids were kept per
// publisher (core/trust route_ids.go) the second file was saved over the
// first file's rows, and the first publisher's refresh then merged its
// address into the second relay's credentials and deleted its standby
// key. These tests drive the real publisher output of both relays
// (testdata/freshness-3mirrors.sbp and testdata/other-publisher.sbp,
// mint-freshness-fixtures.sh) through the engine's own entry points.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/bootstrap"
	"daal/core/engine"
	"daal/core/refresh"
	"daal/core/routestore"
)

const (
	otherFixture       = "testdata/other-publisher.sbp"
	otherRotatedPack   = "testdata/other-publisher-rotated.sbp"
	otherDocRotated    = "testdata/other-doc-rotated.json"
	otherPackID        = "rp-fd66a66ed095f3890ae535ac90c10ced"
	otherRotatedPackID = "rp-3e4a5acf081c60f49b53f2d6f76a1ab1"
	otherServer        = "203.0.113.77"
	otherRotatedServer = "203.0.113.202"
	otherUUID          = "99999999-8888-7777-6666-555555555555"
	otherPackURL       = "https://other-r2.invalid/daal/packs/def.sbp"
)

var otherMirrors = []string{
	"https://other.pages.invalid/f/def.json",
	"https://other-r2.invalid/daal/f/def.json",
	"https://other.b-cdn.invalid/daal/freshness/def.json",
}

func importAndTrust(t *testing.T, path string) string {
	t.Helper()
	v := importFixture(t, path)
	if v.Fingerprint == "" {
		t.Fatalf("import %s: %+v", path, v)
	}
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt(%s): %v", path, err)
	}
	return v.Fingerprint
}

func rowsOf(t *testing.T, c *Core, publisher string) []routestore.RouteRow {
	t.Helper()
	rows, err := c.store.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var out []routestore.RouteRow
	for _, r := range rows {
		if strings.EqualFold(r.PublisherID, publisher) {
			out = append(out, r)
		}
	}
	return out
}

// secretsOfRows reads every per-route secret of rows (absent ones left
// out).
func secretsOfRows(t *testing.T, c *Core, rows []routestore.RouteRow) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, r := range rows {
		for _, k := range routestore.PerRouteSecretKeys(r.RouteID) {
			if v, err := c.store.GetSecret(k); err == nil {
				out[k] = v
			}
		}
	}
	return out
}

func profileServerUUID(t *testing.T, c *Core, id string) (server, uuid string) {
	t.Helper()
	p, err := c.store.GetSecret("route:" + id)
	if err != nil {
		t.Fatal(err)
	}
	var ob map[string]any
	if err := json.Unmarshal(p, &ob); err != nil {
		t.Fatal(err)
	}
	server, _ = ob["server"].(string)
	uuid, _ = ob["uuid"].(string)
	return server, uuid
}

func TestTwoRelayFiles_ImportStandbyRefreshKeepEachFileIntact(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c := mustCore()
	nt := importAndTrust(t, freshnessFixture)
	rt := importAndTrust(t, otherFixture)
	refresh.SetTunnelRequired(false)
	t.Cleanup(func() { refresh.SetTunnelRequired(false) })

	ntRows, rtRows := rowsOf(t, c, nt), rowsOf(t, c, rt)
	if len(ntRows) != 4 || len(rtRows) != 3 {
		t.Fatalf("rows: NT %d RT %d, want 4 and 3", len(ntRows), len(rtRows))
	}
	for _, r := range rtRows {
		if r.RouteID == r.ManifestRouteID || !strings.HasSuffix(r.RouteID, "/"+r.ManifestRouteID) {
			t.Fatalf("RT's %s stored under %q: the bare id is NT's", r.ManifestRouteID, r.RouteID)
		}
		if r.PublisherLabel != "Other Relay" || r.RelayPackID != otherPackID {
			t.Fatalf("RT row %s: %q %s", r.RouteID, r.PublisherLabel, r.RelayPackID)
		}
	}
	for _, r := range ntRows {
		if r.RouteID != r.ManifestRouteID || r.RelayPackID != fixturePackID {
			t.Fatalf("NT row %s (%s) in %s", r.RouteID, r.ManifestRouteID, r.RelayPackID)
		}
	}

	// A sealed standby on every route of both files; the key is RT's.
	for _, r := range append(append([]routestore.RouteRow(nil), ntRows...), rtRows...) {
		if r.TransportFamily != "shadowsocks" {
			putStandby(t, c, r.RouteID, sbSealed)
		}
	}
	if res := standbyKeyCall(t, otherPackID, sbKeyText); res.Outcome != StandbyKeyAccepted || res.Routes != len(rtRows) {
		t.Fatalf("standby key for RT: %+v", res)
	}
	for _, r := range ntRows {
		if _, err := c.store.GetSecret(bundle.StandbyKeyStoreKey(r.RouteID)); err == nil {
			t.Fatalf("NT's %s got RT's standby key", r.RouteID)
		}
	}
	rtRowsBefore := rowsOf(t, c, rt)
	rtSecretsBefore := secretsOfRows(t, c, rtRowsBefore)
	for _, r := range rtRowsBefore {
		if _, ok := rtSecretsBefore[bundle.StandbyKeyStoreKey(r.RouteID)]; !ok {
			t.Fatalf("RT's %s holds no standby key", r.RouteID)
		}
	}

	// NT's publisher moves its relay (an L3) and the phone checks for a
	// new address of NT's file.
	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	ntPack, _ := os.ReadFile(fixtureRotatedPack)
	rtPack, _ := os.ReadFile(otherRotatedPack)
	served := map[string][]byte{
		"https://cdn-r2.invalid/daal/packs/abc.sbp": ntPack,
		otherPackURL: rtPack,
	}
	for _, ep := range fixtureMirrors {
		served[ep] = readDoc(t, docRotated)
	}
	for _, ep := range otherMirrors {
		served[ep] = readDoc(t, otherDocRotated)
	}
	rp.Fetch = func(_ context.Context, url string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		body, ok := served[url]
		if !ok {
			return nil, errors.New("no route to " + url)
		}
		return body, nil
	}
	rp.Now = func() time.Time { return fixtureNow }
	res, err := rp.RefreshUser(context.Background(), fixturePackID)
	if err != nil || !res.Applied {
		t.Fatalf("NT's refresh: %v (outcome=%s verdict=%s)", err, res.Outcome, res.Verdict)
	}
	for _, r := range rowsOf(t, c, nt) {
		if r.RelayPackID != fixtureRotatedPackID {
			t.Fatalf("NT's %s not moved to the rotated pack: %s", r.RouteID, r.RelayPackID)
		}
		if r.TransportFamily == "vless-reality" {
			if server, uuid := profileServerUUID(t, c, r.RouteID); server != fixtureRotatedServer || uuid != fixtureRecipientUUID {
				t.Fatalf("NT's %s: %s %s", r.RouteID, server, uuid)
			}
		}
	}
	// RT's file: every row field and every per-route secret, the standby
	// key included, exactly as before.
	if got := rowsOf(t, c, rt); !reflect.DeepEqual(got, rtRowsBefore) {
		t.Fatalf("NT's refresh changed RT's rows:\nbefore %+v\nafter  %+v", rtRowsBefore, got)
	}
	got := secretsOfRows(t, c, rtRowsBefore)
	if len(got) != len(rtSecretsBefore) {
		t.Fatalf("RT's secrets: %d before, %d after", len(rtSecretsBefore), len(got))
	}
	for k, v := range rtSecretsBefore {
		if !bytes.Equal(got[k], v) {
			t.Fatalf("NT's refresh changed RT's %s", strings.SplitN(k, ":", 2)[0])
		}
	}

	// RT's own refresh: its pack is its own, nothing is a re-home.
	res, err = rp.RefreshUser(context.Background(), otherPackID)
	if err != nil || !res.Applied {
		t.Fatalf("RT's refresh: %v (outcome=%s verdict=%s)", err, res.Outcome, res.Verdict)
	}
	if res.Verdict == "publisher_mismatch" || res.Verdict == "route_publisher_rebind" {
		t.Fatalf("RT's refresh refused: %s", res.Verdict)
	}
	for _, r := range rowsOf(t, c, rt) {
		if r.RelayPackID != otherRotatedPackID || r.PublisherLabel != "Other Relay" {
			t.Fatalf("RT's %s after its refresh: %s %q", r.RouteID, r.RelayPackID, r.PublisherLabel)
		}
		if r.TransportFamily == "vless-reality" {
			if server, uuid := profileServerUUID(t, c, r.RouteID); server != otherRotatedServer || uuid != otherUUID {
				t.Fatalf("RT's %s: %s %s", r.RouteID, server, uuid)
			}
		}
	}
	for _, r := range rowsOf(t, c, nt) {
		if r.PublisherLabel != "Family Relay Publisher" || r.RelayPackID != fixtureRotatedPackID {
			t.Fatalf("RT's refresh changed NT's %s: %q %s", r.RouteID, r.PublisherLabel, r.RelayPackID)
		}
	}

	// Removing NT's file leaves RT's intact.
	rtNow := rowsOf(t, c, rt)
	rtSecretsNow := secretsOfRows(t, c, rtNow)
	for _, r := range rowsOf(t, c, nt) {
		if err := RouteDelete(r.RouteID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PublisherDelete(nt); err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(t, c, rt); !reflect.DeepEqual(got, rtNow) {
		t.Fatal("removing NT's file changed RT's rows")
	}
	if got := secretsOfRows(t, c, rtNow); !reflect.DeepEqual(got, rtSecretsNow) {
		t.Fatal("removing NT's file changed RT's secrets")
	}
	if left := rowsOf(t, c, nt); len(left) != 0 {
		t.Fatalf("NT rows left: %d", len(left))
	}
}

// A quarantined row (core/trust owner_repair.go) is refused at connect
// with the existing "needs a new file" answer, and the refusal is not
// filed as a failure of the route.
func TestEndpointGuard_NeedsReimportRefused(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c := mustCore()
	importAndTrust(t, freshnessFixture)
	rows, _ := c.store.ListRoutes()
	var target routestore.RouteRow
	for _, r := range rows {
		if r.TransportFamily == "vless-reality" {
			target = r
		}
	}
	if err := c.store.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: target.RouteID, Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	err := SetRoute(target.RouteID)
	if !errors.Is(err, ErrRouteNeedsNewFile) || !errors.Is(err, ErrRouteEndpoint) {
		t.Fatalf("SetRoute on a quarantined row: %v", err)
	}
	if code, id := c.check.refusal(); code != ConnectRefusedNeedsNewFile || id != target.RouteID {
		t.Fatalf("connect_refused = %q (%s), want %q", code, id, ConnectRefusedNeedsNewFile)
	}
	after, _ := c.store.GetRoute(target.RouteID)
	if after.ConsecutiveFailures != 0 || after.LastFailureCategory != "" {
		t.Fatalf("the refusal was recorded as a route failure: %+v", after)
	}
}

// A quarantined row is not handed on: neither shared nor redistributed.
func TestShare_RefusesQuarantined(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c := mustCore()
	importAndTrust(t, freshnessFixture)
	if err := c.store.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: "r1", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ShareBegin("r1", false, ""); !errors.Is(err, ErrRouteNeedsNewFile) {
		t.Fatalf("ShareBegin on a quarantined row: %v", err)
	}
	if out := RedistributeRoute("r1", strings.Repeat("ab", 32)); !strings.Contains(out, "needs_new_file") {
		t.Fatalf("RedistributeRoute on a quarantined row: %s", out)
	}
}

// The automatic connect never races a quarantined row.
func TestAutoConnect_SkipsQuarantined(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes)
	if err := rig.c.store.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: "r1", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	rig.fail("r2", engine.ProofResult{OK: false, Attempts: 1})
	res := rig.connectAuto()
	for _, id := range rig.provedRoutes() {
		if id == "r1" {
			t.Fatalf("a quarantined route was tried: %v", rig.provedRoutes())
		}
	}
	found := false
	for _, tr := range res.Tried {
		if tr.RouteID == "r1" {
			found = tr.Result == AutoResultRefused && tr.Refused == ConnectRefusedNeedsNewFile
		}
	}
	if !found {
		t.Fatalf("r1 not listed as refused needs_new_file: %+v", res.Tried)
	}
}

// Init runs the one-time owner repair before anything reads a route:
// rows a store kept from before route ids were per publisher whose label
// names another publisher are quarantined, once.
func TestInit_RepairsRouteOwnersOnce(t *testing.T) {
	dir := t.TempDir()
	s, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"aa11", "New Test"}, {"bb22", "RT-1.7.0"}} {
		if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: p[0], DisplayName: p[1], TrustLevel: "tofu_friend",
			FirstSeen: "2026-12-01T00:00:00Z", LastSeenBundle: "2026-12-01T00:00:00Z", KeyStatus: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id, label, pack string) routestore.RouteRow {
		return routestore.RouteRow{RouteID: id, TransportFamily: "vless-reality", Engine: "sing-box", SourceType: "trusted_provider",
			PublisherID: "aa11", PublisherLabel: label, TrustState: "tofu", ScarcityClass: "normal",
			ExpiresAt: "2030-01-01T00:00:00Z", ImportedAt: "2026-12-01T00:00:00Z", RelayPackID: pack,
			SharedRiskGraphJSON: `[{"tag":"t","members":["r1","r2","r3"]}]`}
	}
	for _, r := range []routestore.RouteRow{row("r1", "New Test", "rp-nt"), row("r3", "RT-1.7.0", "rp-rt"), row("r4", "New Test", "rp-nt")} {
		if err := s.UpsertRoute(r); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	c := mustCore()
	// Only r3's label names another publisher (RT): r1 and r4 carry
	// their own publisher's name and are kept.
	want := map[string]bool{"r1": false, "r3": true, "r4": false}
	for id, q := range want {
		got, err := c.store.GetRoute(id)
		if err != nil || got.NeedsReimport != q {
			t.Fatalf("%s: needs_reimport %v, want %v (%v)", id, got.NeedsReimport, q, err)
		}
	}
	if done, _ := c.store.OwnerRepairDone(); !done {
		t.Fatal("repair not marked done")
	}
	_ = Shutdown()
}

// A quarantined row is listed as needing a new file, and claims nothing
// healthy whatever was observed of it; the connect refusal stays
// needs_new_file. The mirror document verifier is wired at Init.
func TestAvailableRoutes_QuarantinedNeedsNewFile(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c := mustCore()
	if c.adapter.VerifyMirrors == nil {
		t.Fatal("no mirror document verifier: a file's document would be stored unverified")
	}
	importAndTrust(t, freshnessFixture)
	if err := c.store.RecordSuccess("r1", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := c.store.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: "r1", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	body, err := AvailableRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Routes []map[string]any `json:"routes"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range got.Routes {
		switch r["route_id"] {
		case "r1":
			seen++
			m, _ := r["measured"].(map[string]any)
			if r["needs_new_file"] != true || r["proven"] != false || r["health_pct"] != nil ||
				r["in_cooldown"] != nil || m["grade"] != "unknown" || r["checked_when_used"] != false {
				t.Fatalf("quarantined row: %v", r)
			}
		default:
			if _, ok := r["needs_new_file"]; ok {
				t.Fatalf("a live row says needs_new_file: %v", r)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("r1 listed %d times", seen)
	}
	one, err := RouteSummary("r1")
	if err != nil || !strings.Contains(one, `"needs_new_file":true`) || !strings.Contains(one, `"proven":false`) {
		t.Fatalf("RouteSummary: %s %v", one, err)
	}
	if err := SetRoute("r1"); !errors.Is(err, ErrRouteNeedsNewFile) {
		t.Fatalf("SetRoute: %v", err)
	}
	if code, _ := c.check.refusal(); code != ConnectRefusedNeedsNewFile {
		t.Fatalf("connect_refused = %q", code)
	}
}
