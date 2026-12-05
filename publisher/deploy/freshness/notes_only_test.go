package freshness

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

var notesT0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func notesOnlyDoc(t *testing.T, pub ed25519.PublicKey, url string, ttl time.Duration) *Document {
	t.Helper()
	doc, err := Build(BuildOpts{
		RelayPackID:      "rp-notes",
		Sequence:         uint64(notesT0.Unix()),
		BundleBytes:      []byte("the pack"),
		CurrentSignedURL: url,
		PublisherPubHex:  hex.EncodeToString(pub),
		LastModified:     notesT0,
		TTL:              ttl,
	})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// resign edits a signed document's members and signs the result again
// with priv, the way a buggy or hostile signer would.
func resign(t *testing.T, signed []byte, priv ed25519.PrivateKey, edit func(map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(signed, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	m["signature_hex"] = strings.Repeat("0", 128)
	raw, _ := json.Marshal(m)
	body, err := canonicalRawExcluding(raw, "signature_hex")
	if err != nil {
		t.Fatal(err)
	}
	m["signature_hex"] = hex.EncodeToString(ed25519.Sign(priv, body))
	out, _ := json.Marshal(m)
	return out
}

func TestNotesOnly_SignsAndVerifiesWithTheMemberPresent(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	signed, err := Sign(notesOnlyDoc(t, pub, "", NoteTTL), priv)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(signed, []byte(`"current_signed_url":""`)) {
		t.Fatal("the member must be present and empty, never left out")
	}
	if len(signed)%padBucket != 0 {
		t.Fatalf("len %d is not padded", len(signed))
	}
	got, err := VerifyDocument(signed, VerifyOpts{PublisherRootPub: pub, Now: notesT0.Add(14 * 24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if !got.NotesOnly() {
		t.Fatal("NotesOnly is false for an empty address")
	}
	if got.NotAfter != "2026-12-22T12:00:00Z" {
		t.Fatalf("not_after = %s", got.NotAfter)
	}
	// 15 days and 11 minutes later it has expired (10 minutes of skew).
	if _, err := VerifyDocument(signed, VerifyOpts{PublisherRootPub: pub, Now: notesT0.Add(15*24*time.Hour + 11*time.Minute)}); !errors.Is(err, ErrExpired) {
		t.Fatalf("err = %v, want expired", err)
	}
}

// A reader treats a missing member like an empty one; a value that is
// not empty must still be https with a host, even when signed.
func TestNotesOnly_VerifyAddressRules(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	signed, err := Sign(notesOnlyDoc(t, pub, "", NoteTTL), priv)
	if err != nil {
		t.Fatal(err)
	}
	opts := VerifyOpts{PublisherRootPub: pub, Now: notesT0}
	missing := resign(t, signed, priv, func(m map[string]any) { delete(m, "current_signed_url") })
	if d, err := VerifyDocument(missing, opts); err != nil || !d.NotesOnly() {
		t.Fatalf("missing member: err=%v", err)
	}
	for _, bad := range []string{"http://x.example/p.sbp", "https:///p.sbp", "not a url", "https://"} {
		b := resign(t, signed, priv, func(m map[string]any) { m["current_signed_url"] = bad })
		if _, err := VerifyDocument(b, opts); err == nil {
			t.Errorf("address %q accepted", bad)
		}
	}
	ok := resign(t, signed, priv, func(m map[string]any) { m["current_signed_url"] = "https://x.example/p.sbp" })
	if d, err := VerifyDocument(ok, opts); err != nil || d.NotesOnly() {
		t.Fatalf("https address: err=%v", err)
	}
	// The signature is still checked first: an unsigned edit fails on it.
	var m map[string]any
	_ = json.Unmarshal(signed, &m)
	m["current_signed_url"] = "https://evil.example/p.sbp"
	tampered, _ := json.Marshal(m)
	if _, err := VerifyDocument(tampered, opts); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("tampered: %v", err)
	}
}

// §6.3: Build signs at most 384 hours, VerifyDocument refuses two dates
// further apart.
func TestLife_384HoursIsTheMost(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Build(BuildOpts{RelayPackID: "rp-notes", Sequence: 1, BundleBytes: []byte("p"),
		PublisherPubHex: hex.EncodeToString(pub), LastModified: notesT0, TTL: MaxTTL + time.Hour}); err == nil {
		t.Fatal("Build signed 385 hours")
	}
	signed, err := Sign(notesOnlyDoc(t, pub, "", MaxTTL), priv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyDocument(signed, VerifyOpts{PublisherRootPub: pub, Now: notesT0}); err != nil {
		t.Fatalf("384 hours refused: %v", err)
	}
	long := resign(t, signed, priv, func(m map[string]any) {
		m["not_after"] = notesT0.Add(MaxTTL + time.Second).Format(time.RFC3339)
	})
	if _, err := VerifyDocument(long, VerifyOpts{PublisherRootPub: pub, Now: notesT0}); !errors.Is(err, ErrLifeTooLong) {
		t.Fatalf("err = %v, want ErrLifeTooLong", err)
	}
	// Mirror documents keep their 72 hours and are not touched.
	m, err := Sign(notesOnlyDoc(t, pub, "https://x.example/p.sbp", 0), priv)
	if err != nil {
		t.Fatal(err)
	}
	d, err := VerifyDocument(m, VerifyOpts{PublisherRootPub: pub, Now: notesT0})
	if err != nil || d.NotAfter != notesT0.Add(DefaultTTL).Format(time.RFC3339) {
		t.Fatalf("mirror document: %v", err)
	}
}

func TestNotePackMax(t *testing.T) {
	frame := `{"kind":"daal-refresh-v2","slot":"` + strings.Repeat("s", 16) + `","freshness":"","pack":"","standby_key":"` +
		strings.Repeat("K", 26) + `"}`
	if len(frame) != noteContainerFrame {
		t.Fatalf("frame is %d bytes, constant says %d", len(frame), noteContainerFrame)
	}
	for d, want := range map[int]int{2048: 47010, 4096: 44961, 6144: 42915} {
		got := NotePackMax(d)
		if got != want {
			t.Errorf("NotePackMax(%d) = %d, want %d", d, got, want)
		}
		if n := noteContainerFrame + b64Len(d) + b64Len(got); n > 65532 {
			t.Errorf("D=%d P=%d gives %d bytes", d, got, n)
		}
		if n := noteContainerFrame + b64Len(d) + b64Len(got+1); n <= 65532 {
			t.Errorf("D=%d: P=%d still fits", d, got+1)
		}
	}
	if NotePackMax(70000) != 0 {
		t.Error("a document that fills the note leaves room for a pack")
	}
}

func TestSignedSize_IsTheSignedLength(t *testing.T) {
	rootPub, rootPriv, _ := ed25519.GenerateKey(rand.Reader)
	doc := notesOnlyDoc(t, rootPub, "", NoteTTL)
	n, err := SignedSize(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := Sign(doc, rootPriv)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(signed) {
		t.Fatalf("SignedSize %d, signed %d", n, len(signed))
	}

	subPub, subPriv, _ := ed25519.GenerateKey(rand.Reader)
	cert := subkeyCertWire{
		V: 1, Kind: "subkey_cert", RootFingerprintHex: publisherFingerprintHex(rootPub),
		SubkeyPubHex: hex.EncodeToString(subPub),
		ValidFrom:    notesT0.Add(-time.Hour).Format(time.RFC3339),
		ValidUntil:   notesT0.Add(90 * 24 * time.Hour).Format(time.RFC3339),
		Label:        "a label long enough to matter " + strings.Repeat("x", 40),
	}
	body, _ := canonicalCertBytesExcludingSignature(cert)
	cert.SignatureHex = hex.EncodeToString(ed25519.Sign(rootPriv, body))
	certJSON, _ := json.Marshal(cert)
	doc = notesOnlyDoc(t, rootPub, "", NoteTTL)
	n, err = SignedSize(doc, certJSON)
	if err != nil {
		t.Fatal(err)
	}
	if doc.SubkeyCert != nil || doc.Pad != "" {
		t.Fatal("SignedSize changed the document")
	}
	signed, err = SignWithSubkey(doc, subPriv, certJSON)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(signed) {
		t.Fatalf("sub-key: SignedSize %d, signed %d", n, len(signed))
	}
}
