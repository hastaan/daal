package trust_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/importer"
	"daal/core/routestore"
	"daal/core/trust"
)

// rotationWindowNow derives a deterministic "now" that sits inside the
// sample rotation chain's transition window. The samples are generated
// with real timestamps, so tests anchored to time.Now() start failing
// the day the window closes; anchoring to the fixture keeps the tests
// asserting rotation semantics, not fixture freshness.
func rotationWindowNow(t *testing.T) time.Time {
	t.Helper()
	raw := mustReadFile(t, filepath.Join(samplesDir, "rotation-A-to-B.json"))
	var doc struct {
		TransitionStartsAt string `json:"transition_starts_at"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse rotation sample: %v", err)
	}
	from, err := time.Parse(time.RFC3339, doc.TransitionStartsAt)
	if err != nil {
		t.Fatalf("parse transition_starts_at: %v", err)
	}
	return from.Add(time.Hour).UTC()
}

func TestValidRotationAcceptedWhenOldPubPinned(t *testing.T) {
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	now := rotationWindowNow(t)

	// Pin publisher A by importing signed-A and trusting it.
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
		t.Fatal(err)
	}

	// Now import the B-signed bundle with rotation chain A -> B.
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	v, err := importer.ImportBytes(rotation, a, wordlists(), now)
	if err != nil {
		t.Fatalf("rotation import error: %v (verdict %+v)", err, v)
	}
	if v.Kind != importer.VerdictRotationAccepted {
		t.Fatalf("expected rotation accepted, got %v reason=%q", v.Kind, v.Reason)
	}
}

func TestRotationRejectedWhenOldPubNotPinned(t *testing.T) {
	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	// In-window on purpose: outside the window the import is rejected
	// for the wrong reason and the unpinned-publisher assertion below
	// would pass vacuously.
	now := rotationWindowNow(t)

	// No prior pin for A. Rotation must NOT silently install B.
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	v, _ := importer.ImportBytes(rotation, a, wordlists(), now)
	if v.Kind == importer.VerdictRotationAccepted || v.Kind == importer.VerdictImported {
		t.Fatalf("rotation must be rejected when old pub unpinned, got %v", v.Kind)
	}
}

// withMember returns body (a .sbp) with one more stored member, every
// other member copied as it is. revocation.json is not covered by the
// manifest signature, so a signed file stays signed.
func withMember(t *testing.T, body []byte, name string, data []byte) []byte {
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
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(raw)
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(data)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func revocationOf(t *testing.T, fps ...string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string][]string{"revoked_publishers": fps})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The answer to a leaked key: a file of the new key with a rotation
// chain from the old one AND a revocation of the old one. The new key's
// routes are saved (the old key's carried over to it), and the old key
// ends revoked.
func TestRotation_WithRevocationOfOldKey(t *testing.T) {
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	fpA, fpB := fixtureFP(t, signedA), fixtureFP(t, rotation)
	now := rotationWindowNow(t)

	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
		t.Fatal(err)
	}
	v, err := importer.ImportBytes(withMember(t, rotation, "revocation.json", revocationOf(t, fpA)), a, wordlists(), now)
	if err != nil || v.Kind != importer.VerdictRotationAccepted {
		t.Fatalf("rotation with revocation: %+v %v", v, err)
	}
	row, err := s.GetRoute("sample-route-1")
	if err != nil || row.PublisherID != fpB || row.TrustState == "revoked" {
		t.Fatalf("route after rotation: %+v %v", row, err)
	}
	old, err := s.GetPublisher(fpA)
	if err != nil || (old.TrustLevel != "revoked" && old.KeyStatus != "revoked") {
		t.Fatalf("old key not revoked: %+v %v", old, err)
	}
	pin, err := s.GetPublisher(fpB)
	if err != nil || len(pin.RotationChain) != 1 || !strings.EqualFold(pin.RotationChain[0], fpA) {
		t.Fatalf("new key's pin: %+v %v", pin, err)
	}
}

// After a rotation, a later file of the new key may still revoke the
// key it rotated from (kept on its pin); it may not revoke anyone else.
func TestRotation_LaterFileRevokesPredecessor(t *testing.T) {
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	fpA := fixtureFP(t, signedA)
	now := rotationWindowNow(t)

	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
		t.Fatal(err)
	}
	if v, err := importer.ImportBytes(rotation, a, wordlists(), now); err != nil || v.Kind != importer.VerdictRotationAccepted {
		t.Fatalf("rotation: %+v %v", v, err)
	}
	if old, _ := s.GetPublisher(fpA); old.TrustLevel == "revoked" {
		t.Fatal("revoked without being asked")
	}
	// A stranger's key named beside it is not revoked.
	stranger := "ab" + fpA[2:]
	if stranger == fpA {
		stranger = "cd" + fpA[2:]
	}
	if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: stranger, DisplayName: "S", TrustLevel: "tofu_friend",
		FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", KeyStatus: "active"}); err != nil {
		t.Fatal(err)
	}
	v, err := importer.ImportBytes(withMember(t, rotation, "revocation.json", revocationOf(t, fpA, stranger)), a, wordlists(), now)
	if err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("later file: %+v %v", v, err)
	}
	if old, _ := s.GetPublisher(fpA); old.TrustLevel != "revoked" && old.KeyStatus != "revoked" {
		t.Fatalf("predecessor not revoked: %+v", old)
	}
	if st, _ := s.GetPublisher(stranger); st.TrustLevel == "revoked" || st.KeyStatus == "revoked" {
		t.Fatal("a stranger was revoked")
	}
}

// A rotation carries over only the routes its file names; the old key
// may keep others. A later file of the new key that revokes such a
// route revokes it under the old key too (the pin's rotation chain),
// and never another publisher's route of the same number.
func TestRotation_LaterFileRevokesRouteKeptUnderPredecessor(t *testing.T) {
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	fpA := fixtureFP(t, signedA)
	now := rotationWindowNow(t)

	s := openStore(t)
	a := &trust.StoreAdapter{S: s}
	if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
		t.Fatal(err)
	}
	if v, err := importer.ImportBytes(rotation, a, wordlists(), now); err != nil || v.Kind != importer.VerdictRotationAccepted {
		t.Fatalf("rotation: %+v %v", v, err)
	}
	third := strings.Repeat("cd", 32)
	if err := s.UpsertPublisher(routestore.PublisherRow{PublisherID: third, DisplayName: "C", TrustLevel: "tofu_friend",
		FirstSeen: "2026-01-01T00:00:00Z", LastSeenBundle: "2026-01-01T00:00:00Z", KeyStatus: "active"}); err != nil {
		t.Fatal(err)
	}
	row := func(id, pub string) routestore.RouteRow {
		return routestore.RouteRow{RouteID: id, ManifestRouteID: "r3", TransportFamily: "vless-reality", Engine: "sing-box",
			SourceType: "trusted_provider", PublisherID: pub, TrustState: "tofu", ScarcityClass: "normal",
			ExpiresAt: "2030-01-01T00:00:00Z", ImportedAt: "2026-01-01T00:00:00Z"}
	}
	for _, r := range []routestore.RouteRow{row("r3", fpA), row("ns-c/r3", third)} {
		if err := s.UpsertRoute(r); err != nil {
			t.Fatal(err)
		}
	}
	rev, err := json.Marshal(map[string][]string{"revoked_routes": {"r3"}})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := importer.ImportBytes(withMember(t, rotation, "revocation.json", rev), a, wordlists(), now); err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("later file: %+v %v", v, err)
	}
	if got, _ := s.GetRoute("r3"); got.TrustState != "revoked" {
		t.Fatalf("the predecessor's r3: %q", got.TrustState)
	}
	if got, _ := s.GetRoute("ns-c/r3"); got.TrustState == "revoked" {
		t.Fatal("another publisher's r3 was revoked")
	}
}

// A rotation whose signature is not the old key's gives the file
// nothing of the old key: it is refused, the old key's routes stay
// its own, the old key is not revoked (even when the file asks), and
// the file's key is not pinned.
func TestRotation_ForgedSignatureIsRefused(t *testing.T) {
	signedA := mustReadFile(t, filepath.Join(samplesDir, "signed-A.sbp"))
	rotation := mustReadFile(t, filepath.Join(samplesDir, "valid-rotation-B.sbp"))
	fpA, fpB := fixtureFP(t, signedA), fixtureFP(t, rotation)
	now := rotationWindowNow(t)

	var doc map[string]any
	if err := json.Unmarshal(mustReadFile(t, filepath.Join(samplesDir, "rotation-A-to-B.json")), &doc); err != nil {
		t.Fatal(err)
	}
	doc["signature_hex"] = strings.Repeat("00", 64)
	forgedDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	withoutPub := replaceMember(t, rotation, "trust/old.pub", nil)
	cases := map[string][]byte{
		"garbage signature":  replaceMember(t, rotation, "trust/rotation.json", forgedDoc),
		"no old public key":  withoutPub,
		"old key of another": replaceMember(t, rotation, "trust/old.pub", mustReadFile(t, filepath.Join(samplesDir, "keys-B", "publisher.pub"))),
	}
	for name, file := range cases {
		t.Run(name, func(t *testing.T) {
			s := openStore(t)
			a := &trust.StoreAdapter{S: s}
			if _, err := importer.AcceptTrustPrompt("trust", signedA, a, wordlists(), now); err != nil {
				t.Fatal(err)
			}
			v, err := importer.ImportBytes(withMember(t, file, "revocation.json", revocationOf(t, fpA)), a, wordlists(), now)
			if err == nil || v.Kind == importer.VerdictRotationAccepted || v.Kind == importer.VerdictImported {
				t.Fatalf("forged rotation accepted: %+v %v", v, err)
			}
			if v.Reason != "publisher_key_changed" {
				t.Fatalf("reason %q", v.Reason)
			}
			row, err := s.GetRoute("sample-route-1")
			if err != nil || !strings.EqualFold(row.PublisherID, fpA) || row.TrustState == "revoked" {
				t.Fatalf("A's route after a forged rotation: %+v %v", row, err)
			}
			if old, _ := s.GetPublisher(fpA); old.TrustLevel == "revoked" || old.KeyStatus == "revoked" {
				t.Fatal("A revoked by a forged rotation")
			}
			if _, err := s.GetPublisher(fpB); err == nil {
				t.Fatal("the forged rotation's key was pinned")
			}
		})
	}
}
