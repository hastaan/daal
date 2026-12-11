package abi

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// PH-24a: the store-reset notice is said once per reset across launches,
// so the diagnostics name the reset: the same id after a restart, a new
// one for a new reset, "" when nothing is pending.
func TestStoreRecoveredID_SameAcrossLaunchesNewForANewReset(t *testing.T) {
	dir := t.TempDir()
	damage := func() {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "daal.db"), bytes.Repeat([]byte("damaged "), 2000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	damage()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	first, _ := diagBlob(t)["store_recovered_id"].(string)
	if first == "" {
		t.Fatal("no store_recovered_id after a reset")
	}
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	if again, _ := diagBlob(t)["store_recovered_id"].(string); again != first {
		t.Fatalf("after a restart: %q, want %q", again, first)
	}
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	// A second reset rewrites the marker: a new id. (Filesystems with a
	// coarse clock: wait past it.)
	time.Sleep(20 * time.Millisecond)
	damage()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	second, _ := diagBlob(t)["store_recovered_id"].(string)
	if second == "" || second == first {
		t.Fatalf("a new reset: %q (first %q)", second, first)
	}
	// Routes again: nothing pending, no id.
	seedStableRoute(t, mustCore(), "r-st")
	if got := diagBlob(t)["store_recovered_id"]; got != "" {
		t.Fatalf("store_recovered_id = %v once routes exist again", got)
	}
}
