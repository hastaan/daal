package importer_test

// Route ids per publisher (2026-12-10): every RelayPack numbers its
// routes r1, r2, …, so the importer looks at and writes each route under
// the key the State keeps it under (RouteIDResolver), and the freshness
// path's signed statement of succession covers only the pack it was
// fetched for.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
)

// TestApplyVerifiedRefresh_ContinuityOnlyIntoGovernedPack: a freshness
// document fetched for one pack is no statement about another pack of
// the same publisher. A skeleton under a new pack id does not merge into
// routes held in a pack the refresh was not for.
func TestApplyVerifiedRefresh_ContinuityOnlyIntoGovernedPack(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	genuine := makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) })
	st := newDeviceState()
	mustImport(t, st, genuine)
	before := st.saveCalls
	moved, _ := movedPack(t, pub, priv)
	skeleton := skeletonOf(t, moved, nil)
	sum := sha256.Sum256(skeleton)
	v, err := importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), []string{"rp-other"}, st, wordlists(), time.Now().UTC())
	if err == nil || v.Merged != 0 || v.Reason != importer.ReasonNoCredentials || st.saveCalls != before {
		t.Fatalf("a refresh for rp-other merged into rp-importer-test-001: %+v %v (saves %d → %d)", v, err, before, st.saveCalls)
	}
	// The pack it was fetched for: merged.
	v, err = importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), []string{"rp-importer-test-001"}, st, wordlists(), time.Now().UTC())
	if err != nil || v.Merged != 2 {
		t.Fatalf("governed refresh: %+v %v", v, err)
	}
}

// The same rule for a CDN-fronted route.
func TestApplyVerifiedRefresh_ContinuityOnlyIntoGovernedPack_CDN(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	root := newTestRoot(t)
	st := newDeviceState()
	mustImport(t, st, defaultAddonPack(t, pub, priv, root))
	before := st.saveCalls
	moved := fixtureEndpoint()
	moved.Server = "198.51.100.200"
	next := buildAddonPack(t, pub, priv, root, addonPackOpts{packID: "rp-addons-002",
		endpoint: moved, cdn: cdnFixtureEndpoint(root, "edge9.example.com")})
	skeleton := skeletonOf(t, next, nil)
	sum := sha256.Sum256(skeleton)
	v, err := importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), []string{"rp-other"}, st, wordlists(), time.Now().UTC())
	if err == nil || v.Merged != 0 || st.saveCalls != before {
		t.Fatalf("a refresh for rp-other merged: %+v %v", v, err)
	}
	v, err = importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), []string{"rp-addons-001"}, st, wordlists(), time.Now().UTC())
	if err != nil || v.Merged != 3 {
		t.Fatalf("governed refresh: %+v %v", v, err)
	}
}

// No governed pack: no continuity at all (fail closed).
func TestApplyVerifiedRefresh_EmptyGovernsNoContinuity(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	genuine := makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) })
	st := newDeviceState()
	mustImport(t, st, genuine)
	before := st.saveCalls
	moved, _ := movedPack(t, pub, priv)
	skeleton := skeletonOf(t, moved, nil)
	sum := sha256.Sum256(skeleton)
	for _, governed := range [][]string{nil, {}, {""}} {
		v, err := importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), governed, st, wordlists(), time.Now().UTC())
		if err == nil || v.Merged != 0 || st.saveCalls != before {
			t.Fatalf("governed %q: %+v %v", governed, v, err)
		}
	}
}

// A manifest that lists one route id twice is refused before anything.
func TestImport_DuplicateManifestIDsRefused(t *testing.T) {
	body := makeBundle(t, func(m *bundle.Manifest) {
		m.Routes[1].ID = m.Routes[0].ID
	})
	st := newDeviceState()
	v, err := importer.ImportBytes(body, st, wordlists(), time.Now().UTC())
	if err == nil || v.Kind != importer.VerdictRejected || v.Reason != "bundle_corrupted" || st.saveCalls != 0 {
		t.Fatalf("verdict %+v err %v saves %d", v, err, st.saveCalls)
	}
}

// resolverState is deviceState with a RouteIDResolver that keeps every
// route under "ns/<manifest id>", recording what it is asked.
type resolverState struct {
	*deviceState
	asked     []string // DeviceRoute ids
	committed []string // RouteCommitted ids
	conflict  bool
}

func (r *resolverState) StoredRouteIDs(fp, prior, pack string, mids []string) (map[string]string, error) {
	if r.conflict {
		return nil, importer.ErrRouteOwnerConflict
	}
	out := map[string]string{}
	for _, m := range mids {
		out[m] = "ns/" + m
	}
	return out, nil
}

func (r *resolverState) DeviceRoute(id string) (importer.DeviceRoute, bool, error) {
	r.asked = append(r.asked, id)
	return r.deviceState.DeviceRoute(id)
}

func (r *resolverState) RouteCommitted(id string) (bool, error) {
	r.committed = append(r.committed, id)
	return false, nil
}

func TestImport_ResolverMapsIDs(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	genuine := makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) })
	st := &resolverState{deviceState: newDeviceState()}
	mustImport(t, st, genuine)
	for _, r := range st.saved[len(st.saved)-1] {
		if r.RouteID != "ns/"+r.ManifestRouteID || (r.ManifestRouteID != "rA" && r.ManifestRouteID != "rB") {
			t.Fatalf("saved %q (manifest %q)", r.RouteID, r.ManifestRouteID)
		}
	}
	// A skeleton merges into the device's routes, read under the stored ids.
	v, err := importer.ImportBytes(skeletonOf(t, genuine, nil), st, wordlists(), time.Now().UTC())
	if err != nil || v.Merged != 2 {
		t.Fatalf("skeleton: %+v %v", v, err)
	}
	for _, id := range st.asked {
		if id != "ns/rA" && id != "ns/rB" {
			t.Fatalf("DeviceRoute asked for %q", id)
		}
	}
	if len(st.asked) == 0 {
		t.Fatal("DeviceRoute never asked")
	}
	// A bundle that is not a RelayPack is checked for commitments under
	// the stored ids too.
	plain := makeBundle(t, nil)
	if _, err := importer.ImportBytes(plain, st, wordlists(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if len(st.committed) != 2 || st.committed[0] != "ns/rA" || st.committed[1] != "ns/rB" {
		t.Fatalf("RouteCommitted asked %v", st.committed)
	}
	// An owner conflict refuses the file with the existing reason.
	st.conflict = true
	before := st.saveCalls
	v, err = importer.ImportBytes(genuine, st, wordlists(), time.Now().UTC())
	if err == nil || v.Reason != "publisher_key_changed" || st.saveCalls != before {
		t.Fatalf("conflict: %+v %v", v, err)
	}
	// Unavailable routes are reported under their manifest ids.
	st.conflict = false
	other, _ := movedPack(t, pub, priv)
	v, _ = importer.ImportBytes(skeletonOf(t, other, nil), st, wordlists(), time.Now().UTC())
	for _, u := range v.Unavailable {
		if u.RouteID != "rA" && u.RouteID != "rB" {
			t.Fatalf("unavailable reported as %q", u.RouteID)
		}
	}
}

// withRevocation adds an unsigned revocation.json to a signed .sbp (the
// member is not covered by the manifest signature).
func withRevocation(t *testing.T, body []byte, rev bundle.RevocationList) []byte {
	t.Helper()
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rev)
	files := map[string][]byte{"manifest.sig": parsed.Signature, "publisher.pub": parsed.PublisherPub, "revocation.json": raw}
	for k, v := range parsed.Profiles {
		files[k] = v
	}
	out, err := bundle.BuildUnsignedBundle(parsed.Manifest, files)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A file's revocation list speaks for its signer only.
func TestInArchiveRevocation_ScopedToSigner(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	fp := bundle.PublisherFingerprint(pub).Hex
	other := "ab" + fp[2:]
	if other == fp {
		other = "cd" + fp[2:]
	}
	body := withRevocation(t, makeBundleSignedBy(t, pub, priv, func(m *bundle.Manifest) { addRelayPack(t, m) }),
		bundle.RevocationList{RevokedPublishers: []string{other}, RevokedRoutes: []string{"rZ"}})
	st := newFakeState()
	st.pinned[fp] = importer.Pin{TrustLevel: "tofu_friend", KeyStatus: "active"}
	v, err := importer.ImportBytes(body, st, wordlists(), time.Now().UTC())
	if err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("import: %+v %v", v, err)
	}
	if len(st.revokedPubs) != 0 {
		t.Fatalf("a file revoked another publisher: %v", st.revokedPubs)
	}
	if len(st.revokedRoutes) != 1 || st.revokedRoutes[0] != fp+"/rZ" {
		t.Fatalf("route revocation not scoped to the signer: %v", st.revokedRoutes)
	}
}
