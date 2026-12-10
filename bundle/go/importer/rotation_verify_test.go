package importer

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"daal/bundle-go/bundle"
)

// signedRotation is a rotation document old -> newPub, signed by old
// over the importer's canonical form, with old_root_pub_hex when withPub.
func signedRotation(t *testing.T, oldPub ed25519.PublicKey, oldPriv ed25519.PrivateKey, newPub ed25519.PublicKey, now time.Time, withPub bool) RotationChainDoc {
	t.Helper()
	doc := RotationChainDoc{
		V: 1, Kind: "root_rotation",
		OldRootFingerprintHex: bundle.PublisherFingerprint(oldPub).Hex,
		NewRootPubHex:         hex.EncodeToString(newPub),
		TransitionStartsAt:    now.Add(-time.Hour).Format(time.RFC3339),
		TransitionEndsAt:      now.Add(time.Hour).Format(time.RFC3339),
	}
	if withPub {
		doc.OldRootPubHex = hex.EncodeToString(oldPub)
	}
	doc.SignatureHex = hex.EncodeToString(ed25519.Sign(oldPriv, canonicalRotation(doc)))
	return doc
}

// A rotation is accepted only when the OLD root signed it: the old
// public key comes from the document or from trust/old.pub, must hash
// to the old fingerprint, and must verify the signature.
func TestVerifyRotation_ChecksTheOldRootsSignature(t *testing.T) {
	now := time.Now().UTC()
	oldPub, oldPriv, _ := ed25519.GenerateKey(rand.Reader)
	newPub, newPriv, _ := ed25519.GenerateKey(rand.Reader)
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	oldFP := bundle.PublisherFingerprint(oldPub).Hex

	good := signedRotation(t, oldPub, oldPriv, newPub, now, true)
	if err := verifyRotation(good, nil, newPub, oldFP, now); err != nil {
		t.Fatalf("signed chain with old_root_pub_hex: %v", err)
	}
	bare := signedRotation(t, oldPub, oldPriv, newPub, now, false)
	if err := verifyRotation(bare, oldPub, newPub, oldFP, now); err != nil {
		t.Fatalf("signed chain with trust/old.pub: %v", err)
	}

	cases := map[string]func() (RotationChainDoc, []byte){
		"garbage signature": func() (RotationChainDoc, []byte) {
			d := good
			d.SignatureHex = hex.EncodeToString(make([]byte, ed25519.SignatureSize))
			return d, nil
		},
		"not hex signature": func() (RotationChainDoc, []byte) {
			d := good
			d.SignatureHex = "zz"
			return d, nil
		},
		"signed by the new key": func() (RotationChainDoc, []byte) {
			d := bare
			d.SignatureHex = hex.EncodeToString(ed25519.Sign(newPriv, canonicalRotation(d)))
			return d, oldPub
		},
		"no old public key": func() (RotationChainDoc, []byte) { return bare, nil },
		"old pub of another key": func() (RotationChainDoc, []byte) {
			return bare, otherPub
		},
		"old_root_pub_hex of another key": func() (RotationChainDoc, []byte) {
			d := good
			d.OldRootPubHex = hex.EncodeToString(otherPub)
			return d, oldPub
		},
		"document changed after signing": func() (RotationChainDoc, []byte) {
			d := good
			d.TransitionEndsAt = now.Add(48 * time.Hour).Format(time.RFC3339)
			return d, nil
		},
	}
	for name, mk := range cases {
		d, member := mk()
		if err := verifyRotation(d, member, newPub, oldFP, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The repository's sample chain (A -> B, signed by A) verifies with A's
// public key: the canonical form the importer checks is the one the
// publisher CLI signs.
func TestVerifyRotation_SampleChainSignedByA(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "specs", "test-vectors", "bundles", "samples")
	raw, err := os.ReadFile(filepath.Join(dir, "rotation-A-to-B.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc RotationChainDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	oldPub, err := os.ReadFile(filepath.Join(dir, "keys-A", "publisher.pub"))
	if err != nil {
		t.Fatal(err)
	}
	newPub, _ := hex.DecodeString(doc.NewRootPubHex)
	start, _ := time.Parse(time.RFC3339, doc.TransitionStartsAt)
	now := start.Add(time.Minute)
	if err := verifyRotation(doc, oldPub, newPub, doc.OldRootFingerprintHex, now); err != nil {
		t.Fatalf("sample chain: %v", err)
	}
	doc.SignatureHex = doc.SignatureHex[:len(doc.SignatureHex)-2] + "00"
	if err := verifyRotation(doc, oldPub, newPub, doc.OldRootFingerprintHex, now); err == nil {
		t.Fatal("sample chain with a changed signature accepted")
	}
}
