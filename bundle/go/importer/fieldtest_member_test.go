package importer_test

// The field-test switch (specs/field-test-v1.md §1.2, §1.3) on the
// import path: the signed gate `_field_test` reaches the route row
// (EngineFamilyConfigKeys), the tester member in a person's file reaches
// the store beside the commitment, a refresh never carries a member, and
// the rules phones in the field already run (internal/oldrules, frozen)
// import a gated pack exactly as before.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	"daal/bundle-go/importer"
	"daal/bundle-go/importer/internal/oldrules"
)

const ftDropURL = "https://script.google.com/macros/s/AKfycbzFieldTestInbox0123456789/exec"

// ftUntil: the importer reads the real clock, so a fixed day runs out.
var ftUntil = time.Now().UTC().AddDate(0, 0, 14).Format("2006-01-02")

func ftReportTo() string {
	var pub [32]byte
	for i := range pub {
		pub[i] = byte(40 + i)
	}
	return fieldreport.EncodeAddress(pub)
}

func ftTestMember(slot, until string) bundle.FieldTestMember {
	return bundle.FieldTestMember{Until: until, ReportTo: ftReportTo(), Drop: ftDropURL, Slot: slot,
		Tok: bundle.FieldTestDropToken(bytes.Repeat([]byte{9}, 32), slot)}
}

func ftMemberJSON(t *testing.T, m bundle.FieldTestMember) []byte {
	t.Helper()
	raw, err := bundle.MarshalFieldTestMember(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// ftTestGate lists the slots among decoys, 16 in all.
func ftTestGate(t *testing.T, until string, slots ...string) json.RawMessage {
	t.Helper()
	g := bundle.FieldTestGate{Until: until, ReportTo: ftReportTo(), DropRef: bundle.FieldTestDropRef(ftDropURL)}
	for _, s := range slots {
		g.Slots = append(g.Slots, bundle.FieldTestSlotRef(s))
	}
	for i := 0; len(g.Slots) < bundle.FieldTestGateSlots; i++ {
		h := sha256.Sum256([]byte(fmt.Sprintf("decoy %d", i)))
		g.Slots = append(g.Slots, hex.EncodeToString(h[:16]))
	}
	raw, err := bundle.MarshalFieldTestGate(g)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// gatedPack signs a RelayPack of one relay with two direct routes, each
// carrying the gate (nil gate: none) in its signed family_specific_config.
func gatedPack(t *testing.T, pub ed25519.PublicKey, priv ed25519.PrivateKey, packID string, gate json.RawMessage) []byte {
	t.Helper()
	now := time.Now().UTC()
	m := bundle.Manifest{
		SpecVersion: 3,
		Publisher: bundle.PublisherInfo{
			Name: "Field Test", KeyFingerprintHex: bundle.PublisherFingerprint(pub).Hex,
			KeyCreatedAt: now.Format(time.RFC3339), TrustClass: "unknown",
		},
		Bundle: bundle.BundleInfo{
			ID: "bundle-fieldtest", Type: "provider", CreatedAt: now.Format(time.RFC3339),
			ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339), SupersedesKeys: []string{},
		},
		RelayPack: &bundle.RelayPack{RelayPackID: packID, SharedRiskGraph: []bundle.SharedRiskEdge{
			{Tag: "public_ip:5.75.0.1", Members: []string{"rA", "rB"}}}},
	}
	direct := bundle.RelayPackEntry{
		ExposureMode: "direct_vps", FamilyClass: "vps-native", ProbingRiskClass: "low",
		PublicRiskTags: []string{"public_ip:5.75.0.1", "public_asn:24940"}, OriginRiskTags: []string{},
	}
	profiles := map[string][]byte{}
	for _, id := range []string{"rA", "rB"} {
		fc := map[string]any{"_relaypack": direct, bundle.EndpointKey: fixtureEndpoint(),
			"_desync": map[string]any{"v": 1}}
		if gate != nil {
			fc[bundle.FieldTestGateKey] = gate
		}
		raw, _ := json.Marshal(fc)
		m.Routes = append(m.Routes, bundle.RouteManifestEntry{
			ID: id, ScarcityClass: "normal", TransportFamily: "vless-reality",
			ConfigPath: "profiles/" + id + ".json", ValidUntil: now.Add(24 * time.Hour).Format(time.RFC3339),
			FamilySpecificConfig: raw,
		})
		profiles["profiles/"+id+".json"] = fixtureOutbound()
	}
	body, err := bundle.BuildSignedBundle(m, profiles, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

const ftSlot = "QWERTYuiop0"

func TestOldBuild_ImportsAGatedPackUnchanged(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	plain := gatedPack(t, pub, priv, "rp-ft-001", nil)
	gated := gatedPack(t, pub, priv, "rp-ft-001", ftTestGate(t, ftUntil, ftSlot))
	gated = withMember(t, gated, bundle.FieldTestMemberPath, ftMemberJSON(t, ftTestMember(ftSlot, ftUntil)))

	_, base := oldImport(t, plain, &oldDevice{routes: map[string]oldrules.DeviceRoute{}}, false)
	_, out := oldImport(t, gated, &oldDevice{routes: map[string]oldrules.DeviceRoute{}}, false)
	if out.Refused || base.Refused {
		t.Fatalf("the old rules refused: %s %v / %s %v", out.Reason, out.Err, base.Reason, base.Err)
	}
	if len(out.Stored) != len(base.Stored) || len(out.Stored) != 2 {
		t.Fatalf("stored %d, without the gate %d", len(out.Stored), len(base.Stored))
	}
	for i, r := range out.Stored {
		b := base.Stored[i]
		if r.RouteID != b.RouteID || !bytes.Equal(r.Profile, b.Profile) || !bytes.Equal(r.Endpoint, b.Endpoint) ||
			r.EngineConfig != b.EngineConfig {
			t.Fatalf("%s: the gate changed what an old build stores", r.RouteID)
		}
		for _, s := range []string{"_field_test", "script.google", ftSlot} {
			if strings.Contains(r.EngineConfig, s) || bytes.Contains(r.Profile, []byte(s)) {
				t.Fatalf("%s: %q reached an old build's store", r.RouteID, s)
			}
		}
	}
}

func TestImport_ExposesTheGateAndCarriesTheMember(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	m := ftTestMember(ftSlot, ftUntil)
	body := gatedPack(t, pub, priv, "rp-ft-001", ftTestGate(t, ftUntil, ftSlot))
	// Not canonical on the wire: the store gets the canonical form.
	loose := []byte(fmt.Sprintf(` { "tok": %q, "slot": %q, "drop": %q, "report_to": %q, "until": %q, "v": 1 } `,
		m.Tok, m.Slot, m.Drop, m.ReportTo, m.Until))
	st := newDeviceState()
	mustImport(t, st, withMember(t, body, bundle.FieldTestMemberPath, loose))
	want := ftMemberJSON(t, m)
	for id, r := range savedByID(t, st) {
		if !bytes.Equal(r.FieldTestMember, want) {
			t.Fatalf("%s: member %q", id, r.FieldTestMember)
		}
		g, err := bundle.FieldTestGateFromEngineConfig(r.EngineConfig)
		if err != nil {
			t.Fatalf("%s: the gate did not reach the row: %v", id, err)
		}
		held, _ := bundle.ParseFieldTestMemberJSON(r.FieldTestMember)
		signed, _ := time.Parse(time.RFC3339, r.SignedAt)
		if _, ok, why := held.Check(g, signed, signed); !ok {
			t.Fatalf("%s: member does not pass the gate: %s", id, why)
		}
		// The row never holds the URL, the slot or the token.
		for _, s := range []string{ftDropURL, ftSlot, m.Tok} {
			if strings.Contains(r.EngineConfig, s) {
				t.Fatalf("%s: the row holds %q", id, s)
			}
		}
	}
}

func TestImport_NoOrMalformedMemberIsAbsent(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	gated := gatedPack(t, pub, priv, "rp-ft-001", ftTestGate(t, ftUntil, ftSlot))
	good := ftMemberJSON(t, ftTestMember(ftSlot, ftUntil))
	for name, body := range map[string][]byte{
		"Everyone-style file": gated,
		"malformed":           withMember(t, gated, bundle.FieldTestMemberPath, []byte(`{"v":1,"until":"`+ftUntil+`"}`)),
		"unknown v":           withMember(t, gated, bundle.FieldTestMemberPath, bytes.Replace(good, []byte(`"v":1`), []byte(`"v":2`), 1)),
		"reserved slot": withMember(t, gated, bundle.FieldTestMemberPath,
			bytes.Replace(good, []byte(ftSlot), []byte(bundle.FieldTestReservedSlot), 1)),
		"not json": withMember(t, gated, bundle.FieldTestMemberPath, []byte("garbage")),
	} {
		st := newDeviceState()
		mustImport(t, st, body)
		for id, r := range savedByID(t, st) {
			if r.FieldTestMember != nil {
				t.Fatalf("%s/%s: carried %q", name, id, r.FieldTestMember)
			}
		}
	}
}

func TestApplyVerifiedRefresh_NeverCarriesAMember(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	member := ftMemberJSON(t, ftTestMember(ftSlot, ftUntil))
	st := newDeviceState()
	mustImport(t, st, withMember(t, gatedPack(t, pub, priv, "rp-ft-001", ftTestGate(t, ftUntil, ftSlot)),
		bundle.FieldTestMemberPath, member))

	// The next signed skeleton — and a fetched archive that (wrongly)
	// carries a member: the refresh path must never pass one on.
	next := gatedPack(t, pub, priv, "rp-ft-002", ftTestGate(t, "2027-01-02", ftSlot))
	other := ftMemberJSON(t, ftTestMember("ZXCVBNmasdE", "2027-01-02"))
	skeleton := withMember(t, skeletonOf(t, next, nil), bundle.FieldTestMemberPath, other)
	sum := sha256.Sum256(skeleton)
	v, err := importer.ApplyVerifiedRefresh(skeleton, hex.EncodeToString(sum[:]), []string{"rp-ft-001"}, st, wordlists(), time.Now().UTC())
	if err != nil || v.Kind != importer.VerdictImported || v.Merged != 2 {
		t.Fatalf("refresh: %+v %v", v, err)
	}
	for id, r := range savedByID(t, st) {
		if r.FieldTestMember != nil {
			t.Fatalf("%s: a refresh carried a member %q", id, r.FieldTestMember)
		}
		if g, err := bundle.FieldTestGateFromEngineConfig(r.EngineConfig); err != nil || g.Until != "2027-01-02" {
			t.Fatalf("%s: the refreshed gate did not reach the row: %v", id, err)
		}
	}
}
