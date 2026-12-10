package relaypack

import (
	"bytes"
	"testing"
	"time"

	"daal/bundle-go/bundle"
)

// A caller that passes no expiry gets the same 180 days the CLI
// passes, not the old 30 (finishing plan, changes after wave 0).
func TestBindAndSign_ZeroExpiryIs180Days(t *testing.T) {
	rec := minimalRec(t)
	_, priv := fixedKey(t, 0x42)
	opts := defaultOpts()
	opts.Expiry = 0
	res, err := BindAndSign(rec, priv, opts)
	if err != nil {
		t.Fatalf("BindAndSign: %v", err)
	}
	b, err := bundle.ParseSBP(bytes.NewReader(res.SBPBytes), int64(len(res.SBPBytes)))
	if err != nil {
		t.Fatalf("ParseSBP: %v", err)
	}
	got, err := time.Parse(time.RFC3339, b.Manifest.Bundle.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at %q: %v", b.Manifest.Bundle.ExpiresAt, err)
	}
	want := opts.Now.UTC().Add(180 * 24 * time.Hour)
	if d := got.Sub(want); d < -time.Minute || d > time.Minute {
		t.Fatalf("expires_at = %s, want %s (now + 180 days)", got, want)
	}
}
