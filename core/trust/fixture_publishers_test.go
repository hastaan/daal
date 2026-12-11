package trust_test

import (
	"sort"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/bootstrap"
	"daal/core/bootstrap/embedded"
	"daal/core/routestore"
	"daal/core/trust"
)

// LOOKUP-3: the list names exactly the keys an older build pinned from
// the embedded fixtures.
func TestFixturePublishers_MatchTheEmbeddedKeys(t *testing.T) {
	m, err := embedded.LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{bundle.PublisherFingerprint(m.ProjectRootPub).Hex}
	for fp := range m.PublisherRootPubs {
		want = append(want, fp)
	}
	got := append([]string(nil), trust.FixturePublisherIDs...)
	sort.Strings(want)
	sort.Strings(got)
	if len(got) != len(want) {
		t.Fatalf("fixture publishers %v, embedded keys %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("fixture publishers %v, embedded keys %v", got, want)
		}
	}
}

// A store an older build left: the three fixture pins at "official"
// (bootstrap.Provider.PinTier1, which engine_bootstrap_install_seeds ran)
// and a seed route under one of them, beside a real publisher's route.
// The next start's repair removes the fixture pins and their routes,
// keeps the real one, and does nothing the second time. (The embedded
// seed packs themselves expired in 2026-06 and no longer import, so the
// seed route is written directly.)
func TestFixturePublishers_DroppedAtTheNextStart(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 5, 8, 9, 0, 0, 0, time.UTC)

	m, err := embedded.LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	p := bootstrap.NewProvider(s, &trust.StoreAdapter{S: s}, m, nil, func() time.Time { return now })
	if err := p.PinTier1(); err != nil {
		t.Fatalf("older build's pins: %v", err)
	}
	for _, fp := range trust.FixturePublisherIDs {
		row, err := s.GetPublisher(fp)
		if err != nil || row.TrustLevel != "official" {
			t.Fatalf("premise: fixture %s not pinned official: %+v %v", fp[:8], row, err)
		}
	}
	seedOwner := trust.FixturePublisherIDs[1]
	if err := s.UpsertRoute(routestore.RouteRow{RouteID: "seed-1", PublisherID: seedOwner, TrustState: "trusted",
		SourceType: bootstrap.SourceTypeTier2Seed, ScarcityClass: "emergency", ModesAllowed: []string{"lifeline"}}); err != nil {
		t.Fatal(err)
	}

	// A real publisher with a route of its own.
	const real = "1111111111111111111111111111111111111111111111111111111111111111"
	if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: real, DisplayName: "Relay", TrustLevel: "trusted",
		KeyStatus: "active", RotationChain: []string{}, RevocationSources: []string{}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertRoute(routestore.RouteRow{RouteID: "real-1", PublisherID: real, TrustState: "trusted",
		ModesAllowed: []string{"normal"}}); err != nil {
		t.Fatal(err)
	}

	// The next start: a fresh adapter, whose first EnsureOwnerRepair
	// (the engine's Init) drops the fixtures.
	next := &trust.StoreAdapter{S: s}
	if err := next.EnsureOwnerRepair(); err != nil {
		t.Fatal(err)
	}
	for _, fp := range trust.FixturePublisherIDs {
		if row, err := s.GetPublisher(fp); err == nil && row.PublisherID != "" {
			t.Fatalf("fixture %s still held: %+v", fp[:8], row)
		}
		if n := countRoutes(t, s, fp); n != 0 {
			t.Fatalf("fixture %s still has %d routes", fp[:8], n)
		}
	}
	if row, err := s.GetPublisher(real); err != nil || row.TrustLevel != "trusted" {
		t.Fatalf("the real publisher went: %+v %v", row, err)
	}
	if countRoutes(t, s, real) != 1 {
		t.Fatal("the real publisher's route went")
	}

	if countRoutes(t, s, "") != 1 {
		t.Fatal("a route other than the real one is left")
	}

	// Idempotent.
	if pubs, routes, err := trust.DropFixturePublishers(s); err != nil || pubs != 0 || routes != 0 {
		t.Fatalf("second run: %d publishers, %d routes, %v", pubs, routes, err)
	}
}

// countRoutes counts the store's routes of publisher fp ("" = all).
func countRoutes(t *testing.T, s *routestore.Store, fp string) int {
	t.Helper()
	rows, err := s.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if fp == "" || r.PublisherID == fp {
			n++
		}
	}
	return n
}
