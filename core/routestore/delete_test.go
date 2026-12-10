package routestore

import (
	"testing"
	"time"

	"daal/bundle-go/bundle"
)

func seedPubRoute(t *testing.T, s *Store, pub, route string) {
	t.Helper()
	if err := s.UpsertPublisher(PublisherRow{
		PublisherID: pub, DisplayName: "P", TrustLevel: "tofu_friend",
		FirstSeen: "2026-04-26T19:00:00Z", LastSeenBundle: "2026-04-26T19:00:00Z",
		KeyStatus: "active", RotationChain: []string{}, RevocationSources: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 26, 19, 30, 0, 0, time.UTC)
	if err := s.UpsertRoute(RouteRow{
		RouteID: route, TransportFamily: "vless-reality", Engine: "sing-box",
		SourceType: "trusted_provider", PublisherID: pub, TrustState: "tofu",
		ScarcityClass: "normal", ModesAllowed: []string{"normal"},
		ExpiresAt: "2026-05-26T19:00:00Z", ImportedAt: HourBucket(now),
	}); err != nil {
		t.Fatal(err)
	}
	// A per-route secret that a delete must also purge.
	if err := s.PutSecret("budget:bucket:"+route, []byte("2026-04-26T19:00:00Z")); err != nil {
		t.Fatal(err)
	}
	// The standby address as signed (open mode holds the address) and an
	// accepted standby key: both are the route's and go with it.
	if err := s.PutSecret("standby:"+route, []byte(`{"v":1,"mode":"open","server":"203.0.113.20"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSecret("standby-key:"+route, make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	// The update secrets of the route's files (bundle.UpdateSecretStoreKey).
	if err := s.PutSecret("update-secret:"+route, []byte(`[]`)); err != nil {
		t.Fatal(err)
	}
	// The update carriers of the route's files (bundle.UpdateCarriersStoreKey):
	// they name the publisher's repository and note zone.
	if err := s.PutSecret(bundle.UpdateCarriersStoreKey(route), []byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	// The engine's meta of a pasted route (its link name).
	if err := s.PutRouteMeta(route, RouteMeta{Name: "Germany 2"}, now); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteRoute(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedPubRoute(t, s, "fp1", "r1")

	if err := s.DeleteRoute("r1"); err != nil {
		t.Fatalf("delete route: %v", err)
	}
	if _, err := s.GetRoute("r1"); err == nil {
		t.Fatal("route still present after delete")
	}
	for _, k := range []string{"budget:bucket:r1", "standby:r1", "standby-key:r1", "update-secret:r1",
		bundle.UpdateCarriersStoreKey("r1"), RouteMetaKey("r1")} {
		if _, err := s.GetSecret(k); err == nil {
			t.Fatalf("per-route secret %s survived delete", k)
		}
	}
	// Deleting an absent route is a no-op.
	if err := s.DeleteRoute("nope"); err != nil {
		t.Fatalf("delete absent route should be nil: %v", err)
	}
}

func TestDeletePublisher(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedPubRoute(t, s, "fp1", "r1")
	seedPubRoute(t, s, "fp1", "r2")
	seedPubRoute(t, s, "fp2", "r3") // a second publisher must survive

	n, err := s.DeletePublisher("fp1")
	if err != nil {
		t.Fatalf("delete publisher: %v", err)
	}
	if n != 2 {
		t.Fatalf("routes removed: want 2 got %d", n)
	}
	if _, err := s.GetPublisher("fp1"); err == nil {
		t.Fatal("publisher fp1 still present")
	}
	all, err := s.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].RouteID != "r3" {
		t.Fatalf("expected only r3 to survive, got %+v", all)
	}
	if _, err := s.GetPublisher("fp2"); err != nil {
		t.Fatal("publisher fp2 should survive")
	}
	for _, id := range []string{"r1", "r2"} {
		for _, k := range []string{bundle.UpdateCarriersStoreKey(id), RouteMetaKey(id)} {
			if _, err := s.GetSecret(k); err == nil {
				t.Fatalf("per-route secret %s survived the publisher's delete", k)
			}
		}
	}
	if _, ok := s.GetRouteMeta("r3"); !ok {
		t.Fatal("r3's meta went with another publisher")
	}
}

// A person removes a publisher whose id also names another relay's
// quarantined rows (an old build saved them there; core/trust
// owner_repair.go). Its own rows, its pin, its audit and its revocation
// address go; the other relay's rows stay as that relay's card, and the
// publisher row is kept for them alone, pinning nothing. It goes with
// the last of them: the other relay's file (DeleteSuperseded) or their
// own removal (DeleteRoute).
func TestDeletePublisher_KeepsAnotherRelaysQuarantinedRows(t *testing.T) {
	for _, clear := range []string{"superseded", "route"} {
		s := ownerTestStore(t)
		for _, id := range []string{"r1", "r2", "r3", "r4"} {
			seedPubRoute(t, s, "fpA", id)
		}
		seedPubRoute(t, s, "fpB", "b1")
		if err := s.ApplyOwnerRepair([]OwnerRepairAction{
			{RouteID: "r2", Quarantine: true, Owner: "FPB"},
			{RouteID: "r3", Quarantine: true},
			{RouteID: "r4", Quarantine: true, Owner: "fpA"},
		}); err != nil {
			t.Fatal(err)
		}
		if err := s.SetPublisherRevocation("fpA", "https://example.org/rev", "ab"); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendTrustAudit("fpA", "*", "tofu_friend", "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		n, err := s.DeletePublisher("fpA")
		if err != nil || n != 3 {
			t.Fatalf("%s: removed %d (%v)", clear, n, err)
		}
		for id, want := range map[string]bool{"r1": false, "r2": true, "r3": false, "r4": false, "b1": true} {
			if got, _ := s.RouteExists(id); got != want {
				t.Fatalf("%s: %s exists=%v", clear, id, got)
			}
		}
		p, err := s.GetPublisher("fpA")
		if err != nil || !p.Removed() || p.KeyStatus != TrustLevelRemoved || len(p.RotationChain) != 0 {
			t.Fatalf("%s: placeholder %+v %v", clear, p, err)
		}
		if revs, _ := s.ListPublishersWithRevocationURL(); len(revs) != 0 {
			t.Fatalf("%s: revocation address kept %+v", clear, revs)
		}
		var audits int
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM trust_audit WHERE publisher_id = 'fpA'`).Scan(&audits)
		if audits != 0 {
			t.Fatalf("%s: %d audit rows kept", clear, audits)
		}
		// Removing it again changes nothing.
		if n, err := s.DeletePublisher("fpA"); err != nil || n != 0 {
			t.Fatalf("%s: again %d %v", clear, n, err)
		}
		switch clear {
		case "superseded":
			if ids, err := s.DeleteSuperseded("fpB", ""); err != nil || len(ids) != 1 || ids[0] != "r2" {
				t.Fatalf("superseded %v %v", ids, err)
			}
		case "route":
			if err := s.DeleteRoute("r2"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.GetPublisher("fpA"); err == nil {
			t.Fatalf("%s: the removed publisher outlived its last row", clear)
		}
		if _, err := s.GetPublisher("fpB"); err != nil {
			t.Fatalf("%s: fpB went", clear)
		}
	}
}
