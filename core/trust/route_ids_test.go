package trust_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/core/routestore"
	"daal/core/trust"
)

// The two relays of the field bug (2026-12-10): both packs number their
// routes r1, r2, …. NT is the first file a phone took (r1..r4), RT the
// second one (r1..r3), signed with another key.
func ntFixture(t *testing.T) []byte {
	return mustReadFile(t, filepath.Join(testRepoRoot(), "core", "abi", "testdata", "freshness-3mirrors.sbp"))
}

func rtFixture(t *testing.T) []byte {
	return mustReadFile(t, filepath.Join(testRepoRoot(), "core", "abi", "testdata", "other-publisher.sbp"))
}

func fixtureFP(t *testing.T, body []byte) string {
	t.Helper()
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	return bundle.PublisherFingerprint(parsed.PublisherPub).Hex
}

func fixturePack(t *testing.T, body []byte) string {
	t.Helper()
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Manifest.RelayPack.RelayPackID
}

// trustImport imports body and answers its trust prompt.
func trustImport(t *testing.T, a *trust.StoreAdapter, body []byte) importer.Verdict {
	t.Helper()
	now := time.Now().UTC()
	v, err := importer.ImportBytes(body, a, wordlists(), now)
	if err != nil {
		t.Fatalf("import: %+v %v", v, err)
	}
	if v.Kind == importer.VerdictTrustPromptNeeded {
		if v, err = importer.AcceptTrustPrompt("trust", body, a, wordlists(), now); err != nil {
			t.Fatalf("trust: %+v %v", v, err)
		}
	}
	if v.Kind != importer.VerdictImported {
		t.Fatalf("import: %+v", v)
	}
	return v
}

func endpointServer(t *testing.T, s *routestore.Store, id string) string {
	t.Helper()
	raw, err := s.GetSecret(trust.RouteEndpointKey(id))
	if err != nil {
		t.Fatalf("%s: no endpoint: %v", id, err)
	}
	var ep struct {
		Server string `json:"server"`
	}
	if bundle.IsCDNCommitment(raw) {
		_ = json.Unmarshal(raw, &ep)
		return ep.Server
	}
	_ = json.Unmarshal(raw, &ep)
	return ep.Server
}

func TestSaveImport_TwoPublishersSameManifestIDs(t *testing.T) {
	s := openStore(t)
	rebound := 0
	a := &trust.StoreAdapter{S: s, OnRouteRebound: func(string) { rebound++ }}
	nt, rt := ntFixture(t), rtFixture(t)
	ntFP, rtFP := fixtureFP(t, nt), fixtureFP(t, rt)
	if ntFP == rtFP {
		t.Fatal("the fixtures share a key")
	}
	trustImport(t, a, nt)
	trustImport(t, a, rt)
	if rebound != 0 {
		t.Fatalf("OnRouteRebound called %d times: the second file was saved over the first", rebound)
	}
	rows, err := s.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 7 {
		ids := []string{}
		for _, r := range rows {
			ids = append(ids, r.RouteID)
		}
		t.Fatalf("%d rows %v, want 7", len(rows), ids)
	}
	ns := trust.RouteNamespace(rtFP)
	want := map[string]struct{ pub, mid, label, pack, server, uuid string }{}
	for _, m := range []string{"r1", "r2", "r3", "r4"} {
		want[m] = struct{ pub, mid, label, pack, server, uuid string }{ntFP, m, "Family Relay Publisher", fixturePack(t, nt), "203.0.113.9", "11111111-2222-3333-4444-555555555555"}
	}
	for _, m := range []string{"r1", "r2", "r3"} {
		want[ns+"/"+m] = struct{ pub, mid, label, pack, server, uuid string }{rtFP, m, "Other Relay", fixturePack(t, rt), "203.0.113.77", "99999999-8888-7777-6666-555555555555"}
	}
	for _, r := range rows {
		w, ok := want[r.RouteID]
		if !ok {
			t.Fatalf("unexpected row %q", r.RouteID)
		}
		if r.PublisherID != w.pub || r.ManifestRouteID != w.mid || r.PublisherLabel != w.label || r.RelayPackID != w.pack {
			t.Fatalf("row %s: %s %s %q %s", r.RouteID, r.PublisherID, r.ManifestRouteID, r.PublisherLabel, r.RelayPackID)
		}
		if got := endpointServer(t, s, r.RouteID); got != w.server {
			t.Fatalf("row %s endpoint at %s, want %s", r.RouteID, got, w.server)
		}
		profile, err := s.GetSecret("route:" + r.RouteID)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(profile), w.server) {
			t.Fatalf("row %s: profile is not its own relay's", r.RouteID)
		}
		if r.TransportFamily == "vless-reality" && !strings.Contains(string(profile), w.uuid) {
			t.Fatalf("row %s: profile carries another file's credential", r.RouteID)
		}
	}
	// Importing either file again lands on the same rows.
	trustImport(t, a, rt)
	trustImport(t, a, nt)
	if rows2, _ := s.ListRoutes(); len(rows2) != 7 || rebound != 0 {
		t.Fatalf("re-import: %d rows, %d rebinds", len(rows2), rebound)
	}
}

// The owner check runs before anything is written.
func TestSaveImport_OwnerPrecheckWritesNothing(t *testing.T) {
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	nt := ntFixture(t)
	trustImport(t, a, nt)
	before, _ := s.GetRoute("r1")
	beforeProfile, _ := s.GetSecret("route:r1")
	err := a.SaveImport(importer.PublisherInput{Fingerprint: "ff00", DisplayName: "Intruder", TrustLevel: "tofu_friend",
		KeyStatus: "active", FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z"},
		[]importer.RouteInput{{RouteID: "r1", ManifestRouteID: "r1", TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", TrustState: "tofu", ScarcityClass: "normal", ExpiresAt: "2030-01-01T00:00:00Z",
			ImportedAt: "2026-01-01T00:00:00Z", Profile: []byte(`{"type":"vless","server":"192.0.2.66","server_port":443}`)}})
	if !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("err = %v, want ErrRouteOwnerConflict", err)
	}
	if _, err := s.GetPublisher("ff00"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the refused publisher was written: %v", err)
	}
	after, _ := s.GetRoute("r1")
	afterProfile, _ := s.GetSecret("route:r1")
	if after.PublisherID != before.PublisherID || after.PublisherLabel != before.PublisherLabel || !bytes.Equal(beforeProfile, afterProfile) {
		t.Fatal("r1 changed")
	}
}

// A file whose relay pack id another publisher holds is refused, by the
// resolver and by the store.
func TestSaveImport_PackIDHeldByOtherPublisherRefused(t *testing.T) {
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	nt := ntFixture(t)
	trustImport(t, a, nt)
	pack := fixturePack(t, nt)
	if _, err := a.StoredRouteIDs("ff00", "", pack, []string{"x1"}); !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("resolver: %v", err)
	}
	err := a.SaveImport(importer.PublisherInput{Fingerprint: "ff00", DisplayName: "Intruder", TrustLevel: "tofu_friend",
		KeyStatus: "active", FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z"},
		[]importer.RouteInput{{RouteID: "x1", ManifestRouteID: "x1", TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", TrustState: "tofu", ScarcityClass: "normal", ExpiresAt: "2030-01-01T00:00:00Z",
			ImportedAt: "2026-01-01T00:00:00Z", Endpoint: []byte(`{"v":1,"server":"192.0.2.66","port":443}`),
			RelayPack: &importer.RelayPackMeta{RelayPackID: pack}}})
	if !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("store: %v", err)
	}
	if ok, _ := s.RouteExists("x1"); ok {
		t.Fatal("x1 written")
	}
}

// A quarantined row is replaced by the next import of its file and
// removed with its secrets.
func TestSaveImport_ReimportRemovesQuarantined(t *testing.T) {
	s := openStore(t)
	var removed []string
	a := &trust.StoreAdapter{S: s, OnRoutesRemoved: func(ids []string) { removed = append(removed, ids...) }}
	nt := ntFixture(t)
	trustImport(t, a, nt)
	if err := s.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: "r1", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := a.DeviceRoute("r1"); ok {
		t.Fatal("DeviceRoute offered a quarantined row")
	}
	trustImport(t, a, nt)
	if len(removed) != 1 || removed[0] != "r1" {
		t.Fatalf("removed %v", removed)
	}
	if ok, _ := s.RouteExists("r1"); ok {
		t.Fatal("the quarantined row stayed")
	}
	fp := fixtureFP(t, nt)
	id, ok, err := s.RouteIDFor(fp, "r1")
	if err != nil || !ok {
		t.Fatalf("r1 not re-imported: %v", err)
	}
	row, _ := s.GetRoute(id)
	if row.NeedsReimport || row.PublisherID != fp {
		t.Fatalf("new row %+v", row)
	}
	if _, err := s.GetSecret("route:" + id); err != nil {
		t.Fatal("new row has no profile")
	}
	rows, _ := s.ListRoutes()
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}
}

// A key rotation moves the old key's routes to the new key only with a
// chain the importer verified; nothing else may move them.
func TestRotation_RehomesRoutesOnlyWithVerifiedChain(t *testing.T) {
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	fpA, fpB := fixtureFP(t, signedA), fixtureFP(t, rotation)
	now := rotationWindowNow(t)

	// Outside the window: refused, the route stays A's.
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
		t.Fatal(err)
	}
	late := now.Add(10 * 365 * 24 * time.Hour)
	if v, _ := importer.ImportBytes(rotation, a, wordlists(), late); v.Kind == importer.VerdictRotationAccepted || v.Kind == importer.VerdictImported {
		t.Fatalf("an expired chain was accepted: %+v", v)
	}
	if row, _ := s.GetRoute("sample-route-1"); row.PublisherID != fpA {
		t.Fatalf("route moved to %s without a valid chain", row.PublisherID)
	}
	// A store-level save claiming a rotation from an unpinned key moves
	// nothing.
	err := a.SaveImport(importer.PublisherInput{Fingerprint: fpB, DisplayName: "B", TrustLevel: "tofu_friend", KeyStatus: "active",
		FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", RotatedFrom: "00ff"},
		[]importer.RouteInput{{RouteID: "sample-route-1", ManifestRouteID: "sample-route-1", TransportFamily: "vless-reality",
			Engine: "sing-box", SourceType: "trusted_provider", TrustState: "tofu", ScarcityClass: "normal",
			ExpiresAt: "2030-01-01T00:00:00Z", ImportedAt: "2026-01-01T00:00:00Z"}})
	if !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("unverified rotation: %v", err)
	}

	// In the window: accepted, the route is B's now, under the same key.
	v, err := importer.ImportBytes(rotation, a, wordlists(), now)
	if err != nil || v.Kind != importer.VerdictRotationAccepted {
		t.Fatalf("rotation: %+v %v", v, err)
	}
	row, err := s.GetRoute("sample-route-1")
	if err != nil || row.PublisherID != fpB {
		t.Fatalf("route owner after rotation: %s %v", row.PublisherID, err)
	}
}

// A pack id is something any file can name. A pack whose signed
// document is another publisher's cannot be claimed (its rows live or
// quarantined), and a quarantined row is removed by pack only for the
// publisher its document proves.
func TestSaveImport_PackNamedByAnotherPublishersDocument(t *testing.T) {
	s := openStore(t)
	nt := ntFixture(t)
	ntFP, pack := fixtureFP(t, nt), fixturePack(t, nt)
	a := &trust.StoreAdapter{S: s}
	trustImport(t, a, nt)
	if err := s.ApplyOwnerRepair([]routestore.OwnerRepairAction{{RouteID: "r1", Quarantine: true}, {RouteID: "r2", Quarantine: true},
		{RouteID: "r3", Quarantine: true}, {RouteID: "r4", Quarantine: true}}); err != nil {
		t.Fatal(err)
	}
	intruder := func(pk string) error {
		return a.SaveImport(importer.PublisherInput{Fingerprint: "ff00", DisplayName: "Intruder", TrustLevel: "tofu_friend",
			KeyStatus: "active", FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z"},
			[]importer.RouteInput{{RouteID: "x1", ManifestRouteID: "r1", TransportFamily: "vless-reality", Engine: "sing-box",
				SourceType: "trusted_provider", TrustState: "tofu", ScarcityClass: "normal", ExpiresAt: "2030-01-01T00:00:00Z",
				ImportedAt: "2026-01-01T00:00:00Z", Endpoint: []byte(`{"v":1,"server":"192.0.2.66","port":443}`),
				RelayPack: &importer.RelayPackMeta{RelayPackID: pk}}})
	}
	// With NT's document: refused, by the resolver and by the store.
	a.PackSigner = func(pk string) string {
		if pk == pack {
			return ntFP
		}
		return ""
	}
	if _, err := a.StoredRouteIDs("ff00", "", pack, []string{"r1"}); !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("resolver: %v", err)
	}
	if err := intruder(pack); !errors.Is(err, importer.ErrRouteOwnerConflict) {
		t.Fatalf("store: %v", err)
	}
	// Without one: saved, but NT's quarantined rows are not its to remove.
	a.PackSigner = nil
	if err := intruder(pack); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		if row, err := s.GetRoute(id); err != nil || !row.NeedsReimport || row.PublisherID != ntFP {
			t.Fatalf("%s: %+v %v", id, row, err)
		}
	}
}

// A manifest id with a '/' in it is always namespaced: no file can take
// another publisher's namespaced key ahead of time.
func TestStoredRouteIDs_SlashIDsNamespaced(t *testing.T) {
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	victim := trust.RouteNamespace("bb22") + "/r1"
	got, err := a.StoredRouteIDs("aa11", "", "", []string{victim, "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if got[victim] != trust.RouteNamespace("aa11")+"/"+victim || got["r1"] != "r1" {
		t.Fatalf("%v", got)
	}
}
