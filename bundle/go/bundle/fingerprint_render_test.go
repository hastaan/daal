package bundle_test

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"

	"daal/bundle-go/bundle"
	"daal/bundle-go/publisher"
)

// Rendering is deterministic, on the real pinned lists (FP-RENDER-ANYLEN:
// this test used to pass 4-word lists, which kept a modulo alive in the
// renderer).
func TestFingerprintRenderingDeterministic(t *testing.T) {
	pub := bytes.Repeat([]byte{7}, ed25519.PublicKeySize)
	fp := bundle.PublisherFingerprint(pub)
	words := publisher.DefaultWordlists()
	a, err := bundle.RenderFingerprint(fp, words)
	if err != nil {
		t.Fatal(err)
	}
	b, err := bundle.RenderFingerprint(fp, words)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("fingerprint rendering is not deterministic")
	}
	if n := len(strings.Split(a.EN, "-")); n != bundle.CheckWordCount {
		t.Fatalf("EN %q has %d words, want %d", a.EN, n, bundle.CheckWordCount)
	}
	if n := len(strings.Split(a.FA, "-")); n != bundle.CheckWordCount {
		t.Fatalf("FA %q has %d words, want %d", a.FA, n, bundle.CheckWordCount)
	}
}

// A list that is not 2048 words long is refused, in either language,
// shorter or longer: never wrapped round.
func TestRenderFingerprint_RefusesListsThatAreNot2048Long(t *testing.T) {
	fp := bundle.PublisherFingerprint(bytes.Repeat([]byte{7}, ed25519.PublicKeySize))
	real := publisher.DefaultWordlists()
	short := []string{"alpha", "bravo", "charlie", "delta"}
	long := append(append([]string{}, real.English...), "extra")
	for name, wl := range map[string]bundle.Wordlists{
		"short English": {English: short, Persian: real.Persian},
		"short Persian": {English: real.English, Persian: short},
		"long English":  {English: long, Persian: real.Persian},
		"both empty":    {},
	} {
		r, err := bundle.RenderFingerprint(fp, wl)
		if err == nil {
			t.Errorf("%s: rendered %q / %q, want a refusal", name, r.EN, r.FA)
		}
	}
}
