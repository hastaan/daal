package refresh

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"daal/core/bootstrap"
)

// MirrorDocumentSigner is the proof the one-time owner repair asks for
// (core/trust owner_repair.go): which pinned publisher signed a pack's
// mirror document. Every check of VerifyMirrorDocument holds, expiry
// included.
func TestMirrorDocumentSigner(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "abi", "testdata", "other-publisher.sbp"))
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := bootstrap.ArchiveEntry(body, MirrorsArchivePath)
	if !ok {
		t.Fatal("fixture carries no mirror document")
	}
	pack := "rp-fd66a66ed095f3890ae535ac90c10ced"
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var seen string
	pinned := func(f string) bool { seen = f; return true }
	got := MirrorDocumentSigner(raw, pack, pinned, now)
	if got == "" || got != seen {
		t.Fatalf("signer %q (asked about %q)", got, seen)
	}
	if MirrorDocumentSigner(raw, pack, func(string) bool { return false }, now) != "" {
		t.Fatal("an unpinned signer proved ownership")
	}
	if MirrorDocumentSigner(raw, "rp-other", pinned, now) != "" {
		t.Fatal("a document for another pack proved ownership")
	}
	if MirrorDocumentSigner(raw, "", pinned, now) != "" {
		t.Fatal("no pack id: proved ownership")
	}
	if MirrorDocumentSigner(raw, pack, pinned, time.Date(2036, 1, 1, 0, 0, 0, 0, time.UTC)) != "" {
		t.Fatal("an expired document proved ownership")
	}
	bad := append([]byte(nil), raw...)
	for i := len(bad) - 10; i < len(bad); i++ {
		if bad[i] >= '0' && bad[i] <= '8' {
			bad[i]++
			break
		}
	}
	if MirrorDocumentSigner(bad, pack, pinned, now) != "" {
		t.Fatal("a tampered document proved ownership")
	}
}
