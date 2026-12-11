package abi

import (
	"encoding/json"
	"strings"
	"testing"

	"daal/core/routestore"
)

// F4: every route names the relay pack it came in and its file's name,
// so the app can tell one owner's two relays apart (they share a
// publisher key, never a pack). PR23-B: a single summary no longer
// recomputes backup_routes on every call.

func TestRowToDisplay_RelayPackID(t *testing.T) {
	row := routestore.RouteRow{RouteID: "pub/r1", TransportFamily: "vless-reality", RelayPackID: "rp-1", PublisherLabel: "Frankfurt"}
	got := rowToDisplay(row, observeRoute(row, nil))
	if got.RelayPackID != "rp-1" || got.PublisherName != "Frankfurt" {
		t.Fatalf("pack %q name %q", got.RelayPackID, got.PublisherName)
	}
	body, _ := json.Marshal(got)
	if !strings.Contains(string(body), `"relay_pack_id":"rp-1"`) {
		t.Fatalf("relay_pack_id missing: %s", body)
	}
	// No pack (a pasted link, an older import): no key, not "".
	row.RelayPackID = ""
	body, _ = json.Marshal(rowToDisplay(row, observeRoute(row, nil)))
	if strings.Contains(string(body), `relay_pack_id`) {
		t.Fatalf("relay_pack_id on a route with no pack: %s", body)
	}
}

func TestAvailableRoutes_PackIDAndLabelPerRoute(t *testing.T) {
	r := newC0Rig(t)
	rows, err := r.c.store.ListRoutes()
	if err != nil || len(rows) == 0 {
		t.Fatal(rows, err)
	}
	want := map[string]routestore.RouteRow{}
	for _, row := range rows {
		want[row.RouteID] = row
	}
	body, err := AvailableRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Routes []RouteSummaryDisplay `json:"routes"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Routes) == 0 {
		t.Fatal("no routes listed")
	}
	for _, d := range got.Routes {
		row := want[d.RouteID]
		if d.RelayPackID != row.RelayPackID || d.RelayPackID != fixturePackID {
			t.Errorf("%s: relay_pack_id %q, store %q, fixture %q", d.RouteID, d.RelayPackID, row.RelayPackID, fixturePackID)
		}
		if d.PublisherName == "" || d.PublisherName != strings.TrimSpace(row.PublisherLabel) {
			t.Errorf("%s: publisher_name %q, store label %q", d.RouteID, d.PublisherName, row.PublisherLabel)
		}
	}
	// The single summary says the same.
	one, err := RouteSummary(rows[0].RouteID)
	if err != nil || !strings.Contains(one, `"relay_pack_id":"`+fixturePackID+`"`) {
		t.Fatalf("route_summary: %s %v", one, err)
	}
}

func TestBackupRoutes_ComputedOncePerSummaryUntilTheStoreChanges(t *testing.T) {
	r := newC0Rig(t)
	id := seedLadder(t, r)
	read := func() string {
		t.Helper()
		body, err := RouteSummary(id)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(m["backup_routes"])
		return string(b)
	}
	summaryBackup.mu.Lock()
	start := summaryBackup.asks
	summaryBackup.mu.Unlock()
	asks := func() int {
		summaryBackup.mu.Lock()
		defer summaryBackup.mu.Unlock()
		return summaryBackup.asks - start
	}
	for i := 0; i < 5; i++ {
		if got := read(); got != `["gittag","dns"]` {
			t.Fatalf("read %d: %s", i, got)
		}
	}
	if n := asks(); n != 1 {
		t.Fatalf("five summaries computed backup_routes %d times, want 1", n)
	}
	// Any write drops what was kept.
	stamp1, _ := r.c.store.ChangeStamp()
	if err := r.c.store.PutSecret("l5r-test-marker", []byte("x")); err != nil {
		t.Fatal(err)
	}
	stamp2, _ := r.c.store.ChangeStamp()
	if stamp1 == "" || stamp1 == stamp2 {
		t.Fatalf("a write left the change stamp at %q", stamp1)
	}
	read()
	if n := asks(); n != 2 {
		t.Fatalf("after a write: %d computations, want 2", n)
	}
}
