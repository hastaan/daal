package trust_test

import (
	"testing"

	"daal/bundle-go/importer"
	"daal/core/trust"
)

// A file for a route this device holds, on the SAME server, with new
// credentials (the publisher revoked the old ones on the relay) keeps
// the route's history and tells the engine (OnRouteRefreshed), which
// takes back what the old credentials were charged with. Nothing else is
// a refresh: the same file again, the same profile written differently,
// a file with no profile, or another server (that is a rebound).
func TestSaveImport_NewCredentialsOnTheSameServerAreARefresh(t *testing.T) {
	var refreshed, rebound []string
	a := &trust.StoreAdapter{
		S:                openStore(t),
		OnRouteRebound:   func(id string) { rebound = append(rebound, id) },
		OnRouteRefreshed: func(id, family string) { refreshed = append(refreshed, id+"/"+family) },
	}
	saveWithHistory(t, a, historyRoute("203.0.113.9", "rp-old", "key-a"))
	before, _, _ := historyOf(t, a, "r1")
	save := func(r importer.RouteInput) {
		t.Helper()
		if err := a.SaveImport(testPublisherInput(), []importer.RouteInput{r}); err != nil {
			t.Fatal(err)
		}
	}

	// The same file again. (A fresh copy: the store wipes the profile
	// bytes it was handed once they are sealed.)
	save(historyRoute("203.0.113.9", "rp-old", "key-a"))
	same := historyRoute("203.0.113.9", "rp-old", "key-a")
	same.Profile = []byte(`{ "uuid": "u-1", "server_port": 443, "server": "203.0.113.9", "type": "vless" }`)
	save(same) // the same profile, written differently
	none := historyRoute("203.0.113.9", "rp-old", "key-a")
	none.Profile = nil
	save(none) // no profile: the held one is kept
	if len(refreshed) != 0 || len(rebound) != 0 {
		t.Fatalf("no credential changed: refreshed=%v rebound=%v", refreshed, rebound)
	}

	fresh := historyRoute("203.0.113.9", "rp-old", "key-a")
	fresh.Profile = []byte(`{"type":"vless","server":"203.0.113.9","server_port":443,"uuid":"u-2"}`)
	save(fresh)
	if len(refreshed) != 1 || refreshed[0] != "r1/"+fresh.TransportFamily || len(rebound) != 0 {
		t.Fatalf("new credentials: refreshed=%v rebound=%v", refreshed, rebound)
	}
	if s, _, ch := historyOf(t, a, "r1"); s != before || ch != "dns" {
		t.Fatalf("a refresh lost the route's history: success=%q (was %q) channel=%q", s, before, ch)
	}
	if got, _ := a.S.GetSecret("route:r1"); string(got) != `{"type":"vless","server":"203.0.113.9","server_port":443,"uuid":"u-2"}` {
		t.Fatalf("the new profile was not saved: %s", got)
	}

	// Another server is a rebound, never a refresh too.
	refreshed = nil
	moved := historyRoute("198.51.100.7", "rp-old", "key-a")
	moved.Profile = []byte(`{"type":"vless","server":"198.51.100.7","server_port":443,"uuid":"u-3"}`)
	save(moved)
	if len(refreshed) != 0 || len(rebound) != 1 {
		t.Fatalf("another server: refreshed=%v rebound=%v", refreshed, rebound)
	}
}
