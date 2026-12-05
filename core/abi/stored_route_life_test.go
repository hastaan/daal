package abi

// FILE-LIFE (specs/update-ladder-v2.md §6.2): a stored route never dies by
// date alone. The dates a pack carries (its expires_at, each route's
// valid_until, the mirror set's not_after) are checked when a file is
// imported and when a refresh is applied, never when a stored route
// connects. The written answer is build/finish/wave-1/stored-route-answer.md.
//
// The test cannot import "on day 0" with a fixed time: the importer checks
// a pack against the real clock (bundle.VerifyBundle). So it imports the
// long-lived fixture today, then moves the engine's clock and the stored
// route's end date, and asks the connect check.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daal/core/bootstrap"
	"daal/core/refresh"
	"daal/core/routestore"
)

func TestStoredRouteConnectsAfterItsDates(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(); clockOverride.Store(0) })

	v := importFixture(t, freshnessFixture)
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt: %v", err)
	}
	c := mustCore()
	rows, err := c.store.ListRoutes()
	if err != nil || len(rows) == 0 {
		t.Fatalf("routes: %v %v", rows, err)
	}
	day0 := time.Now().UTC().Truncate(time.Second)
	fileEnd := day0.Add(30 * 24 * time.Hour) // what a pack signed with --expiry-days 30 holds

	check := func(label string) {
		t.Helper()
		rows, err := c.store.ListRoutes()
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.TrustState == "expired" {
				t.Fatalf("%s: route %s was moved to trust state expired", label, row.RouteID)
			}
			out, err := RouteConnectPrecheck(row.RouteID)
			if err != nil {
				t.Fatalf("%s: precheck %s: %v", label, row.RouteID, err)
			}
			var got struct {
				Refused string `json:"refused"`
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			if got.Refused != ConnectRefusedNone {
				t.Fatalf("%s: route %s (%s) is refused %q: a stored route must not die by date alone",
					label, row.RouteID, row.TransportFamily, got.Refused)
			}
		}
	}

	for _, day := range []int{31, 45, 181} {
		clockOverride.Store(day0.Add(time.Duration(day) * 24 * time.Hour).Unix())
		rows, err := c.store.ListRoutes()
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			row.ExpiresAt = fileEnd.Format(time.RFC3339)
			if err := c.store.UpsertRoute(row); err != nil {
				t.Fatal(err)
			}
		}
		check("day " + itoa(day))
	}

	// The same with the end date in the real past and no clock override:
	// a date check written against time.Now() instead of the engine clock
	// would refuse here and pass above.
	clockOverride.Store(0)
	for _, row := range mustRoutes(t, c) {
		row.ExpiresAt = time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
		if err := c.store.UpsertRoute(row); err != nil {
			t.Fatal(err)
		}
	}
	check("end date in the real past, wall clock")

	// Past the pack's own end and the end of the mirror set it carried
	// (the fixture signs both for ten years). The mirror set is dropped,
	// as §6.2 says it must be; the routes still connect.
	clockOverride.Store(day0.Add(3700 * 24 * time.Hour).Unix())
	check("past the pack's expires_at")
	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	rp.Now = nowUTC
	targets, err := rp.Targets()
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range targets {
		for _, ep := range tg.Endpoints {
			if ep != fixtureScalar {
				t.Fatalf("an expired mirror set is still asked: %v", tg.Endpoints)
			}
		}
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// FIRST-READ (§6.10 question 12 and its answer): a phone that imported a
// person's file has never applied a pack. The first document it reads
// names the very pack that file was made from. The pack is applied as any
// other, and the answer is "no change", not "a newer file came". Nothing
// taken from the imported file seeds the record: its digest is the hash of
// the pack bytes that passed the apply.
func TestFirstReadOfTheImportedPackIsNoChange(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	refresh.SetTunnelRequired(false)
	t.Cleanup(func() { refresh.SetTunnelRequired(false) })

	v := importFixture(t, freshnessFixture)
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt: %v", err)
	}
	c := mustCore()
	before := routeSnapshot(t)

	signed := readDoc(t, "testdata/freshness-3mirrors-signed.sbp")
	doc := readDoc(t, docCurrent)
	var probe struct {
		Sha string `json:"current_bundle_sha256"`
		Seq uint64 `json:"sequence"`
	}
	if err := json.Unmarshal(doc, &probe); err != nil {
		t.Fatal(err)
	}
	if probe.Sha != sha256HexOf(signed) {
		t.Fatal("premise: docCurrent must name freshness-3mirrors-signed.sbp; re-mint the fixtures")
	}

	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	targets, err := rp.Targets()
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets: %+v %v", targets, err)
	}
	downloads := 0
	rp.Fetch = fixedFetch(t, targets[0].Endpoints, doc, signed, &downloads)
	rp.Now = func() time.Time { return fixtureNow }

	res, err := rp.RefreshUser(t.Context(), fixturePackID)
	if err != nil {
		t.Fatalf("refresh: %v (%+v)", err, res)
	}
	if res.Applied || res.Changed || res.Outcome != refresh.OutcomeFreshnessUnchanged {
		t.Fatalf("the pack the phone already holds read as news: %+v", res)
	}
	// Answer 12 keeps the download on a mirror document: the phone cannot
	// know what the pack holds without its bytes. A note carries them.
	if downloads != 1 {
		t.Fatalf("downloads = %d, want 1", downloads)
	}
	if after := routeSnapshot(t); after != before {
		t.Fatalf("the routes changed:\nbefore %s\nafter  %s", before, after)
	}
	raw, err := c.store.GetSecret("freshness:" + fixturePackID)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Current   string `json:"current_bundle_sha256"`
		HighWater uint64 `json:"high_water_sequence"`
		HWBundle  string `json:"high_water_bundle_sha256"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Current != probe.Sha || rec.HighWater != probe.Seq || rec.HWBundle != probe.Sha {
		t.Fatalf("record %+v, want both hashes %s at %d", rec, probe.Sha, probe.Seq)
	}

	// The second read is the ordinary unchanged path: no download.
	res2, err := rp.RefreshUser(t.Context(), fixturePackID)
	if err != nil || res2.Outcome != refresh.OutcomeFreshnessUnchanged || res2.Applied {
		t.Fatalf("second read: %+v %v", res2, err)
	}
	if downloads != 1 {
		t.Fatalf("the second read downloaded the pack again (%d)", downloads)
	}
}

// routeSnapshot renders what the store holds for every route that a pack
// can change, profile included, so a test can tell "applied" from "no
// change" on the real store.
func routeSnapshot(t *testing.T) string {
	t.Helper()
	c := mustCore()
	rows, err := c.store.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, row := range rows {
		p, _ := c.store.GetSecret("route:" + row.RouteID)
		e, _ := c.store.GetSecret("endpoint:" + row.RouteID)
		b.WriteString(row.RouteID + "|" + row.RelayPackID + "|" + row.ExpiresAt + "|" + row.TrustState + "|" +
			sha256HexOf(p) + "|" + sha256HexOf(e) + ";")
	}
	return b.String()
}

func sha256HexOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// fixedFetch serves doc on every mirror and pack at the fixtures' pack
// address, counting pack downloads. Nothing reaches a network.
func fixedFetch(t *testing.T, mirrors []string, doc, pack []byte, downloads *int) refresh.FetchFn {
	t.Helper()
	served := map[string][]byte{}
	for _, ep := range mirrors {
		served[ep] = doc
	}
	const packURL = "https://cdn-r2.invalid/daal/packs/abc.sbp"
	return func(_ context.Context, url string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		if url == packURL {
			*downloads++
			return pack, nil
		}
		body, ok := served[url]
		if !ok {
			return nil, errors.New("no route to the test host")
		}
		return body, nil
	}
}

// GOOGLE-ONLY (specs/update-ladder-v2.md §6.7): a file whose mirror set is
// one appsscript mirror, signed by the real helper, imports with that set
// kept, and the person's walk reaches the Google mirror (through the
// front fetcher, faked here: nothing reaches a network).
func TestGoogleOnlyFileImportsAndIsWalked(t *testing.T) {
	const googleMirror = "https://script.google.com/macros/s/AKfycbFixtureScriptIdentifier0001/exec?s=fixtureslot&k=fixturetokenfixture012"
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	refresh.SetTunnelRequired(false)
	t.Cleanup(func() { refresh.SetTunnelRequired(false) })

	v := importFixture(t, "testdata/freshness-appsscript.sbp")
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt: %v", err)
	}
	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	rp.Now = func() time.Time { return fixtureNow }
	targets, err := rp.Targets()
	if err != nil || len(targets) != 1 {
		t.Fatalf("targets: %+v %v", targets, err)
	}
	if !containsStr(targets[0].Endpoints, googleMirror) {
		t.Fatalf("the lone Google mirror was not kept: %v", targets[0].Endpoints)
	}

	var asked []string
	rp.Fetch = func(_ context.Context, url string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		asked = append(asked, url)
		return nil, errors.New("no route to the test host")
	}
	rp.FrontFetch = func(_ context.Context, url string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		asked = append(asked, url)
		return nil, errors.New("the front is cut (test)")
	}
	rp.GoogleJitter = func(time.Duration) time.Duration { return 0 }
	rp.LadderCarriers = []refresh.Carrier{}
	rp.DirectDialer = refresh.DialerFn(func() (bootstrap.Dialer, bool, error) { return refusingDialer{err: errors.New("test")}, false, nil })

	res, _ := rp.RefreshOnDemand(t.Context(), targets[0].RelayPackID)
	if !containsStr(asked, googleMirror) {
		t.Fatalf("the walk never reached the Google mirror: asked %v, result %+v", asked, res)
	}
}

func mustRoutes(t *testing.T, c *Core) []routestore.RouteRow {
	t.Helper()
	rows, err := c.store.ListRoutes()
	if err != nil || len(rows) == 0 {
		t.Fatalf("routes: %v %v", rows, err)
	}
	return rows
}
