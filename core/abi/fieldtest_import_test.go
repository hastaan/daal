//go:build !nofieldtest

package abi

import (
	"archive/zip"
	"bytes"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	"daal/bundle-go/importer"
)

// Finding j (field-test walk, 2026-12-13): after the Publisher turned
// "Test phone" off, a person's file was imported on the test phone and
// test mode stayed on until the inbox answered `revoked`.
//
// The engine is not where that went wrong. A file made AFTER the off is
// signed without the slot (the gate is gone: no active tester on the
// relay) and carries no member; importing it replaces the row's engine
// config and the predicate's rule 4/5 fails at once. What keeps test mode
// on is the file made BEFORE the off: it carries the gate that lists the
// slot and the member, so importing it again changes nothing. The
// Publisher kept offering that file as "ready" after the off (fixed in
// the wizard: recipient_list marks it as needing a new file).

type ftPackKeys struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

// ftImportMember is a tester member for the real-import tests.
func ftImportMember(t *testing.T) bundle.FieldTestMember {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var pub [32]byte
	copy(pub[:], k.PublicKey().Bytes())
	slot := "Sony1SlotAA"
	return bundle.FieldTestMember{Until: nowUTC().AddDate(0, 0, 50).Format("2006-01-02"),
		ReportTo: fieldreport.EncodeAddress(pub), Drop: ftTestDrop, Slot: slot,
		Tok: bundle.FieldTestDropToken([]byte(strings.Repeat("k", 32)), slot)}
}

// ftGateFor lists m's slot among decoys (nil m: no gate).
func ftGateFor(t *testing.T, m *bundle.FieldTestMember) json.RawMessage {
	t.Helper()
	if m == nil {
		return nil
	}
	slots := []string{bundle.FieldTestSlotRef(m.Slot)}
	for i := 0; len(slots) < bundle.FieldTestGateSlots; i++ {
		slots = append(slots, bundle.FieldTestSlotRef(fmt.Sprintf("decoy%06d", i)))
	}
	g := bundle.FieldTestGate{Until: m.Until, ReportTo: m.ReportTo, DropRef: bundle.FieldTestDropRef(m.Drop), Slots: slots}
	raw, err := bundle.MarshalFieldTestGate(g)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// ftPersonFile is a person's file of one relay, signed at created: the
// gate in every route's signed config when gated, and the tester member
// beside the manifest when member is not nil.
func ftPersonFile(t *testing.T, k ftPackKeys, created time.Time, gate json.RawMessage, member *bundle.FieldTestMember) []byte {
	t.Helper()
	ep := bundle.Endpoint{V: bundle.EndpointVersion, Server: "5.75.0.1", Port: 443,
		ServerName: "cover.example", RealityPublicKey: "fixture-reality-public-key"}
	entry := bundle.RelayPackEntry{ExposureMode: "direct_vps", FamilyClass: "vps-native", ProbingRiskClass: "low",
		PublicRiskTags: []string{"public_ip:5.75.0.1"}, OriginRiskTags: []string{}}
	fc := map[string]any{"_relaypack": entry, bundle.EndpointKey: ep}
	if gate != nil {
		fc[bundle.FieldTestGateKey] = gate
	}
	fsc, _ := json.Marshal(fc)
	m := bundle.Manifest{
		SpecVersion: 3,
		Publisher: bundle.PublisherInfo{Name: "RT-FT", KeyFingerprintHex: bundle.PublisherFingerprint(k.pub).Hex,
			KeyCreatedAt: created.Add(-24 * time.Hour).Format(time.RFC3339), TrustClass: "unknown"},
		Bundle: bundle.BundleInfo{ID: "bundle-ft-" + created.Format("150405"), Type: "provider",
			CreatedAt: created.Format(time.RFC3339), ExpiresAt: created.Add(180 * 24 * time.Hour).Format(time.RFC3339),
			SupersedesKeys: []string{}},
		RelayPack: &bundle.RelayPack{RelayPackID: "rp-ft-walk",
			SharedRiskGraph: []bundle.SharedRiskEdge{{Tag: "public_ip:5.75.0.1", Members: []string{"rA", "rB"}}}},
	}
	for _, id := range []string{"rA", "rB"} {
		m.Routes = append(m.Routes, bundle.RouteManifestEntry{ID: id, ScarcityClass: "normal", TransportFamily: "vless-reality",
			ConfigPath: "profiles/" + id + ".json", ValidUntil: created.Add(180 * 24 * time.Hour).Format(time.RFC3339),
			FamilySpecificConfig: json.RawMessage(fsc)})
	}
	profile := []byte(`{"type":"vless","tag":"active","server":"5.75.0.1","server_port":443,` +
		`"uuid":"11111111-2222-3333-4444-555555555555","flow":"xtls-rprx-vision",` +
		`"tls":{"enabled":true,"server_name":"cover.example",` +
		`"utls":{"enabled":true,"fingerprint":"chrome"},` +
		`"reality":{"enabled":true,"public_key":"fixture-reality-public-key","short_id":"abcd"}}}`)
	body, err := bundle.BuildSignedBundle(m, map[string][]byte{"profiles/rA.json": profile, "profiles/rB.json": profile}, k.pub, k.priv)
	if err != nil {
		t.Fatal(err)
	}
	if member == nil {
		return body
	}
	raw, err := bundle.MarshalFieldTestMember(*member)
	if err != nil {
		t.Fatal(err)
	}
	return ftWithArchiveMember(t, body, bundle.FieldTestMemberPath, raw)
}

// ftWithArchiveMember adds one archive member (outside the signature,
// as the helper's users pack-sbpx does).
func ftWithArchiveMember(t *testing.T, body []byte, name string, data []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		w, _ := zw.Create(f.Name)
		_, _ = w.Write(b)
	}
	w, _ := zw.Create(name)
	_, _ = w.Write(data)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ftImportFile imports body through the production ABI (ImportSBP),
// trusting the signer at its first file, then evaluates §1.1 at once
// (the import's own evaluation runs on another goroutine).
func ftImportFile(t *testing.T, c *Core, body []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "person.sbp")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := ImportSBP(path)
	if err != nil {
		t.Fatalf("import: %v %s", err, out)
	}
	var v importer.Verdict
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	switch v.Kind {
	case importer.VerdictTrustPromptNeeded:
		if out, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
			t.Fatalf("trust: %v %s", err, out)
		}
	case importer.VerdictImported:
	default:
		t.Fatalf("not imported: %s", out)
	}
	c.fieldTestEvaluate("import", false)
}

func ftOnAfterTheTesterFile(t *testing.T) (*autoRig, ftPackKeys, bundle.FieldTestMember, []byte) {
	t.Helper()
	ftGuardNetwork(t)
	ar := newAutoRig(t, nil)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k := ftPackKeys{pub: pub, priv: priv}
	m := ftImportMember(t)
	// The file made while the switch was on (19:52 in the walk).
	onFile := ftPersonFile(t, k, nowUTC().Add(-2*time.Hour), ftGateFor(t, &m), &m)
	ftImportFile(t, ar.c, onFile)
	if !fieldTestOn() {
		v, err := ar.c.fieldTestVerdict()
		t.Fatalf("the tester file did not turn test mode on: %+v %v", v, err)
	}
	return ar, k, m, onFile
}

// A file made after the off (signed without the gate, no member)
// ends test mode at its import: the engine does not wait for the inbox.
func TestFieldTest_FileMadeAfterOffEndsTestModeAtImport(t *testing.T) {
	ar, k, _, _ := ftOnAfterTheTesterFile(t)
	offFile := ftPersonFile(t, k, nowUTC().Add(-time.Hour), nil, nil)
	ftImportFile(t, ar.c, offFile)
	if fieldTestOn() {
		v, _ := ar.c.fieldTestVerdict()
		t.Fatalf("still on after the file made after the off: %+v", v)
	}
	v, err := ar.c.fieldTestVerdict()
	if err != nil || v.On || v.Why != "no_gate" {
		t.Fatalf("verdict after the import: %+v %v (want off, no_gate)", v, err)
	}
}

// The file made BEFORE the off, imported again, keeps test mode on (and
// brings it back after an off, until the inbox's `revoked` reaches the
// phone): the walk's case. Only a new file ends it at import, which is
// why the Publisher must not offer the old file as ready after the off.
func TestFieldTest_TheFileMadeBeforeTheOffKeepsTestModeOn(t *testing.T) {
	ar, k, _, onFile := ftOnAfterTheTesterFile(t)
	ftImportFile(t, ar.c, onFile)
	if !fieldTestOn() {
		t.Fatal("the same tester file turned test mode off")
	}
	// The pack signed without the slot reaches the phone (a refresh, or
	// a new file): off. The old file again: the old gate and member.
	ftImportFile(t, ar.c, ftPersonFile(t, k, nowUTC().Add(-time.Hour), nil, nil))
	if fieldTestOn() {
		t.Fatal("still on after the pack without the slot")
	}
	ftImportFile(t, ar.c, onFile)
	if !fieldTestOn() {
		t.Fatal("documented: the old tester file brings test mode back until the slot is revoked")
	}
}
