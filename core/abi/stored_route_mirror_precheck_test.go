package abi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"daal/core/refresh"
)

// SEAMS-F3, the precheck half: RouteConnectPrecheck on the REAL fixture
// (testdata/freshness-3mirrors.sbp, real publisher output) once the
// mirror set it carries is past its not_after. No re-mint and no
// fixture key are needed: the fixture's set is signed until 2035-08-15,
// and the engine clock is moved past that date, which is the clock the
// set's date is read against (TestStoredRoute_MirrorSetDatesInTheRealPast).
//
// What must hold: the expired set is dropped (the refresher no longer
// polls its mirrors), and the routes of that pack still pass the
// precheck: a mirror set past its date costs the update path its spare
// hosts, never the connect.
func TestStoredRoute_PrecheckWithAnExpiredMirrorSetOnTheRealFixture(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(); clockOverride.Store(0) })
	clockOverride.Store(0)
	refresh.SetTunnelRequired(false)
	// The fixture manifest's legacy scalar freshness_url, one of the
	// set's three mirrors.
	const scalar = "https://b-cdn.invalid/daal/freshness/abc.json"

	v := importFixture(t, freshnessFixture)
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt: %v", err)
	}
	c := mustCore()
	rows := mustRoutes(t, c)
	if len(rows) == 0 {
		t.Fatal("the fixture imported no routes")
	}
	trustAtImport := map[string]string{}
	for _, row := range rows {
		trustAtImport[row.RouteID] = row.TrustState
	}

	mirrorsPolled := func() []string {
		t.Helper()
		rp, err := ensureRelayPackRefresh()
		if err != nil {
			t.Fatal(err)
		}
		rp.Now = nowUTC
		ts, err := rp.Targets()
		if err != nil || len(ts) == 0 {
			t.Fatalf("targets: %+v %v", ts, err)
		}
		var got []string
		for _, tg := range ts {
			for _, e := range tg.Endpoints {
				if strings.Contains(e, "pages.invalid") || strings.Contains(e, "cdn-r2.invalid") || strings.Contains(e, "b-cdn.invalid") {
					got = append(got, e)
				}
			}
		}
		return got
	}
	precheckAll := func(label string) {
		t.Helper()
		for _, row := range mustRoutes(t, c) {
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
				t.Fatalf("%s: route %s (%s) refused %q", label, row.RouteID, row.TransportFamily, got.Refused)
			}
			if row.TrustState != trustAtImport[row.RouteID] {
				t.Fatalf("%s: route %s moved from trust state %q to %q", label, row.RouteID, trustAtImport[row.RouteID], row.TrustState)
			}
		}
	}

	// Premise: today the fixture's three mirrors are polled and its
	// routes pass the precheck.
	if got := mirrorsPolled(); len(got) != 3 {
		t.Fatalf("premise: the fixture's mirror set is not read today: %v", got)
	}
	precheckAll("today")

	// A month past the set's not_after (2035-08-15) by the engine clock.
	// The manifest's own scalar (the bunny mirror's URL) is still asked;
	// the two the set alone names are not.
	clockOverride.Store(time.Date(2035, 9, 15, 0, 0, 0, 0, time.UTC).Unix())
	if got := mirrorsPolled(); len(got) != 1 || got[0] != scalar {
		t.Fatalf("a mirror set past its not_after: polled %v, want only the manifest's %s", got, scalar)
	}
	precheckAll("mirror set expired")
}
