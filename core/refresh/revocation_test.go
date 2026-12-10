package refresh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"daal/bundle-go/publisher"
	"daal/core/bootstrap"
	"daal/core/routestore"
)

// fakeRevStore implements RevocationStore.
type fakeRevStore struct {
	pubs              []routestore.PublisherRow
	revokedRoutes     []string
	revokedPublishers []string
	checkedAt         map[string]time.Time
	audit             []auditEntry
}

func newFakeRevStore() *fakeRevStore {
	return &fakeRevStore{checkedAt: map[string]time.Time{}}
}
func (s *fakeRevStore) ListPublishersWithRevocationURL() ([]routestore.PublisherRow, error) {
	return s.pubs, nil
}
func (s *fakeRevStore) MarkRouteRevoked(publisherID, id string) error {
	s.revokedRoutes = append(s.revokedRoutes, id)
	return nil
}
func (s *fakeRevStore) MarkPublisherRoutesRevoked(id string) error {
	s.revokedPublishers = append(s.revokedPublishers, id)
	return nil
}
func (s *fakeRevStore) MarkPublisherRevocationChecked(id string, now time.Time) error {
	s.checkedAt[id] = now
	return nil
}
func (s *fakeRevStore) AppendRefreshAudit(kind, refID, outcome string, n int64, via bool, _ time.Time) error {
	s.audit = append(s.audit, auditEntry{kind, refID, outcome, n, via})
	return nil
}

func TestRevocationRefreshAppliesRevocations(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := publisher.BuildSignedRevocationList(priv,
		time.Now().UTC().Format(time.RFC3339),
		[]string{"pubA"}, []string{"routeX", "routeY"}, "key compromised")
	if err != nil {
		t.Fatal(err)
	}

	st := newFakeRevStore()
	st.pubs = []routestore.PublisherRow{{
		PublisherID:              "pubA",
		RevocationURL:            "https://example.invalid/rev.json",
		RevocationFingerprintHex: hex.EncodeToString(pub),
	}}
	r := &RevocationRefresher{
		Store: st, Now: func() time.Time { return time.Now().UTC() },
		Dialer: func() (bootstrap.Dialer, bool, error) { return nil, true, nil },
		Fetch: func(_ context.Context, _ string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
			return body, nil
		},
	}
	out, err := r.RefreshAll(context.Background(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Outcome != "ok" {
		t.Fatalf("unexpected: %+v", out)
	}
	if len(st.revokedRoutes) != 2 {
		t.Fatalf("expected 2 routes revoked, got %v", st.revokedRoutes)
	}
	if len(st.revokedPublishers) != 1 || st.revokedPublishers[0] != "pubA" {
		t.Fatalf("expected pubA revoked, got %v", st.revokedPublishers)
	}
	if _, ok := st.checkedAt["pubA"]; !ok {
		t.Fatal("expected MarkPublisherRevocationChecked")
	}
}

func TestRevocationRefreshTamperedSignatureRejected(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := publisher.BuildSignedRevocationList(priv,
		time.Now().UTC().Format(time.RFC3339),
		[]string{"pubA"}, nil, "x")
	body[10] ^= 0xff // flip a byte

	st := newFakeRevStore()
	st.pubs = []routestore.PublisherRow{{
		PublisherID:              "pubA",
		RevocationURL:            "https://example.invalid/rev.json",
		RevocationFingerprintHex: hex.EncodeToString(pub),
	}}
	r := &RevocationRefresher{
		Store: st, Now: func() time.Time { return time.Now().UTC() },
		Fetch: func(_ context.Context, _ string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
			return body, nil
		},
	}
	out, _ := r.RefreshAll(context.Background(), time.Second)
	if len(out) != 1 || out[0].Outcome == "ok" {
		t.Fatalf("expected non-ok outcome, got %+v", out)
	}
	if len(st.revokedRoutes) != 0 || len(st.revokedPublishers) != 0 {
		t.Fatal("must not apply revocations on signature failure")
	}
}

// realRevStore is the RevocationStore over a real routestore, as
// core/abi wires it.
type realRevStore struct {
	*fakeRevStore
	s *routestore.Store
}

func (r realRevStore) MarkRouteRevoked(publisherID, mid string) error {
	n, err := r.s.MarkPublisherRouteRevoked(publisherID, mid)
	if err == nil && n == 0 {
		return errors.New("no such route")
	}
	return err
}

// A publisher's revocation list names ITS routes. Another publisher's
// route that carries the same number (every RelayPack numbers r1, r2,
// …) is not touched.
func TestRevocation_RoutesScopedToSigner(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := publisher.BuildSignedRevocationList(priv,
		time.Now().UTC().Format(time.RFC3339), nil, []string{"r1"}, "relay gone")
	if err != nil {
		t.Fatal(err)
	}
	s, err := routestore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, p := range []string{"pubA", "pubB"} {
		if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: p, DisplayName: p, TrustLevel: "tofu_friend",
			FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", KeyStatus: "active"}); err != nil {
			t.Fatal(err)
		}
	}
	row := func(id, mid, p string) routestore.RouteRow {
		return routestore.RouteRow{RouteID: id, ManifestRouteID: mid, TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", PublisherID: p, TrustState: "tofu", ScarcityClass: "normal",
			ExpiresAt: "2027-01-01T00:00:00Z", ImportedAt: "2026-01-01T00:00:00Z"}
	}
	for _, r := range []routestore.RouteRow{row("r1", "r1", "pubB"), row("nsA/r1", "r1", "pubA"), row("r2", "r2", "pubA")} {
		if err := s.UpsertRoute(r); err != nil {
			t.Fatal(err)
		}
	}
	st := realRevStore{fakeRevStore: newFakeRevStore(), s: s}
	st.pubs = []routestore.PublisherRow{{
		PublisherID:              "pubA",
		RevocationURL:            "https://example.invalid/rev.json",
		RevocationFingerprintHex: hex.EncodeToString(pub),
	}}
	r := &RevocationRefresher{
		Store: st, Now: func() time.Time { return time.Now().UTC() },
		Dialer: func() (bootstrap.Dialer, bool, error) { return nil, true, nil },
		Fetch: func(_ context.Context, _ string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
			return body, nil
		},
	}
	out, err := r.RefreshAll(context.Background(), 5*time.Second)
	if err != nil || len(out) != 1 || out[0].Outcome != "ok" || out[0].RevokedRoutes != 1 {
		t.Fatalf("refresh: %+v %v", out, err)
	}
	for id, want := range map[string]string{"nsA/r1": "revoked", "r1": "tofu", "r2": "tofu"} {
		got, err := s.GetRoute(id)
		if err != nil || got.TrustState != want {
			t.Fatalf("%s: trust_state %q, want %q (%v)", id, got.TrustState, want, err)
		}
	}
}

// A rotation carries over only the routes its file names, so the key it
// rotated from may keep one. The new key's revocation list revokes it
// there too (the pin's rotation chain); a third publisher's route of
// the same number stays.
func TestRevocation_RoutesKeptUnderRotatedFromKey(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, body, err := publisher.BuildSignedRevocationList(priv,
		time.Now().UTC().Format(time.RFC3339), nil, []string{"r3"}, "relay gone")
	if err != nil {
		t.Fatal(err)
	}
	s, err := routestore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, p := range []string{"pubK1", "pubK2", "pubC"} {
		chain := []string{}
		if p == "pubK2" {
			chain = []string{"pubK1"}
		}
		if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: p, DisplayName: p, TrustLevel: "tofu_friend",
			FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", KeyStatus: "active",
			RotationChain: chain}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetPublisherRevocation("pubK2", "https://example.invalid/rev.json", hex.EncodeToString(pub)); err != nil {
		t.Fatal(err)
	}
	row := func(id, p string) routestore.RouteRow {
		return routestore.RouteRow{RouteID: id, ManifestRouteID: "r3", TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", PublisherID: p, TrustState: "tofu", ScarcityClass: "normal",
			ExpiresAt: "2027-01-01T00:00:00Z", ImportedAt: "2026-01-01T00:00:00Z"}
	}
	for _, r := range []routestore.RouteRow{row("r3", "pubK1"), row("nsC/r3", "pubC")} {
		if err := s.UpsertRoute(r); err != nil {
			t.Fatal(err)
		}
	}
	st := realRevStore{fakeRevStore: newFakeRevStore(), s: s}
	st.pubs, err = s.ListPublishersWithRevocationURL()
	if err != nil || len(st.pubs) != 1 || len(st.pubs[0].RotationChain) != 1 {
		t.Fatalf("listed %+v %v", st.pubs, err)
	}
	r := &RevocationRefresher{
		Store: st, Now: func() time.Time { return time.Now().UTC() },
		Dialer: func() (bootstrap.Dialer, bool, error) { return nil, true, nil },
		Fetch: func(_ context.Context, _ string, _ bootstrap.Dialer, _ time.Duration) ([]byte, error) {
			return body, nil
		},
	}
	out, err := r.RefreshAll(context.Background(), 5*time.Second)
	if err != nil || len(out) != 1 || out[0].Outcome != "ok" || out[0].RevokedRoutes != 1 {
		t.Fatalf("refresh: %+v %v", out, err)
	}
	for id, want := range map[string]string{"r3": "revoked", "nsC/r3": "tofu"} {
		got, err := s.GetRoute(id)
		if err != nil || got.TrustState != want {
			t.Fatalf("%s: trust_state %q, want %q (%v)", id, got.TrustState, want, err)
		}
	}
}
