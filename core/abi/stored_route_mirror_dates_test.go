package abi

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"daal/core/refresh"
	"daal/core/trust"
)

// seams-F3, the part the fixture could not cover: the mirror set's
// not_after in the REAL past, with no engine clock override. The fixture
// pack is signed by the real helper for ten years and its key is not in
// the repository, so this test signs a mirror set with a throwaway
// publisher key (seedFreshnessPack) instead.
//
// What must hold (specs/update-ladder-v2.md §6.2): a mirror set past its
// not_after is dropped and the pack's own address is still asked; the
// date is read from the engine's clock, not from time.Now (a check
// written against the wall clock would drop it where the engine clock
// says it is still valid); and nothing moves the stored route.
func TestStoredRoute_MirrorSetDatesInTheRealPast(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(); clockOverride.Store(0) })
	clockOverride.Store(0)
	refresh.SetTunnelRequired(false)

	const scalar = "https://scalar.invalid/f.json"
	pub, priv, _ := seedFreshnessPack(t, []string{scalar})
	c := mustCore()
	mirrors := []string{"https://a.invalid/f.json", "https://b.invalid/g.json"}

	put := func(issued, notAfter time.Time) {
		t.Helper()
		raw := signedMirrorSet(t, pub, priv, "rp-1", issued, notAfter, mirrors)
		if err := c.store.PutSecret(trust.FreshnessMirrorsKey("rp-1"), raw); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := func() []string {
		t.Helper()
		rp, err := ensureRelayPackRefresh()
		if err != nil {
			t.Fatal(err)
		}
		rp.Now = nowUTC
		ts, err := rp.Targets()
		if err != nil || len(ts) != 1 {
			t.Fatalf("targets: %+v %v", ts, err)
		}
		return ts[0].Endpoints
	}
	has := func(eps []string, u string) bool {
		for _, e := range eps {
			if e == u {
				return true
			}
		}
		return false
	}

	wall := time.Now().UTC().Truncate(time.Second)

	// Control: a set valid today is read, so the document is well formed.
	put(wall.Add(-24*time.Hour), wall.Add(30*24*time.Hour))
	if eps := endpoints(); !has(eps, mirrors[0]) || !has(eps, mirrors[1]) {
		t.Fatalf("premise: a valid mirror set is not read: %v", eps)
	}

	// not_after two days in the real past, no clock override: dropped,
	// the pack's own address is still asked.
	put(wall.Add(-40*24*time.Hour), wall.Add(-48*time.Hour))
	eps := endpoints()
	if has(eps, mirrors[0]) || has(eps, mirrors[1]) || !has(eps, scalar) {
		t.Fatalf("a mirror set past its not_after: endpoints %v", eps)
	}

	// The same set with the engine clock before its not_after: read
	// again. The date is the engine's, not the wall clock's.
	clockOverride.Store(wall.Add(-72 * time.Hour).Unix())
	if eps := endpoints(); !has(eps, mirrors[0]) {
		t.Fatalf("the mirror set's date was read from the wall clock: %v", eps)
	}
	clockOverride.Store(0)

	// Nothing here moved the route: the precheck (route_check.go
	// prepareRouteVariant) reads its trust state, family, cooldown,
	// profile and endpoint guard, never the mirror set or a date. Its
	// answer for real routes with their end date in the real past is
	// TestStoredRouteConnectsAfterItsDates; this seeded route has no
	// profile to dial, so the precheck is not asked here; it is asked on
	// the real fixture with its set expired in
	// TestStoredRoute_PrecheckWithAnExpiredMirrorSetOnTheRealFixture.
	for _, row := range mustRoutes(t, c) {
		if row.TrustState != "trusted" {
			t.Fatalf("route %s moved to trust state %q", row.RouteID, row.TrustState)
		}
	}
}

// signedMirrorSet signs a trust/freshness-mirrors.json document in the
// canonical form (sorted keys, no spaces) the verifier rebuilds.
func signedMirrorSet(t *testing.T, pub ed25519.PublicKey, priv ed25519.PrivateKey, packID string,
	issued, notAfter time.Time, urls []string) []byte {
	t.Helper()
	q := func(s string) string {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	providers := []string{"ghpages", "r2", "netlify"}
	list := ""
	for i, u := range urls {
		if i > 0 {
			list += ","
		}
		list += `{"provider":` + q(providers[i]) + `,"url":` + q(u) + `}`
	}
	body := "{" +
		`"issued_at":` + q(issued.UTC().Format(time.RFC3339)) + "," +
		`"kind":` + q(refresh.MirrorsKind) + "," +
		`"mirrors":[` + list + "]," +
		`"not_after":` + q(notAfter.UTC().Format(time.RFC3339)) + "," +
		`"publisher_pub_hex":` + q(hex.EncodeToString(pub)) + "," +
		`"relay_pack_id":` + q(packID) +
		"}"
	sig := ed25519.Sign(priv, []byte(body))
	return []byte(body[:len(body)-1] + `,"signature_hex":` + q(hex.EncodeToString(sig)) + "}")
}
