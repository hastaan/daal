package abi

// "Replace" for a file whose relay another card on this phone holds
// (importer.ReasonPackHeldByOtherCard). The engine keeps the refused
// file's bytes; ResolveTrustPrompt with DecisionReplace puts them in
// place of the card the refusal named, removing it only once the file
// is saved. Nothing is removed without that answer, nor when nothing is
// kept.

import (
	"encoding/json"
	"testing"

	"daal/bundle-go/importer"
	"daal/core/routestore"
)

// The damaged store of two relays with one name: an old build saved
// RT's file over every row of another relay (aa11), so aa11's rows carry
// RT's label and pack. RT's key is pinned (its file was imported before);
// NT's file is a card of its own that has nothing to do with it.
func sameNameCopies(t *testing.T) (c *Core, nt, rt string) {
	t.Helper()
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c = mustCore()
	rt = importAndTrust(t, otherFixture)
	if err := c.store.UpsertPublisher(routestore.PublisherRow{PublisherID: heldFP, DisplayName: "Other Relay",
		TrustLevel: "tofu_friend", KeyStatus: "active", FirstSeen: "2026-11-01T10:00:00Z",
		LastSeenBundle: "2026-11-01T10:00:00Z", RotationChain: []string{}, RevocationSources: []string{}}); err != nil {
		t.Fatal(err)
	}
	for _, r := range rowsOf(t, c, rt) {
		if moved, err := c.store.RehomeRoute(r.RouteID, rt, heldFP); err != nil || !moved {
			t.Fatalf("rehome %s: %v %v", r.RouteID, moved, err)
		}
	}
	nt = importAndTrust(t, freshnessFixture)
	return c, nt, rt
}

const heldFP = "aa11"

func verdictOf(t *testing.T, out string) importer.Verdict {
	t.Helper()
	var v importer.Verdict
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("verdict %q: %v", out, err)
	}
	return v
}

func TestReplace_PutsTheSameFileInTheCardsPlace(t *testing.T) {
	c, nt, rt := sameNameCopies(t)
	ntOwn := len(rowsOf(t, c, nt))
	out, _ := ImportSBP(otherFixture)
	v := verdictOf(t, out)
	if v.Reason != importer.ReasonPackHeldByOtherCard || v.HeldBy == nil || v.HeldBy.PublisherID != heldFP {
		t.Fatalf("refusal %+v", v)
	}
	if len(rowsOf(t, c, heldFP)) != 3 || len(rowsOf(t, c, rt)) != 0 {
		t.Fatal("a refusal changed rows")
	}
	// The person confirms: the same bytes, kept by the engine (a scanned
	// code is not scanned again).
	out, err := ResolveTrustPrompt(rt, DecisionReplace)
	if v = verdictOf(t, out); err != nil || v.Kind != importer.VerdictImported {
		t.Fatalf("replace: %+v %v", v, err)
	}
	if got := len(rowsOf(t, c, rt)); got != 3 {
		t.Fatalf("RT has %d rows", got)
	}
	// The card the refusal named went, with its pin; NT's card stays.
	if len(rowsOf(t, c, heldFP)) != 0 {
		t.Fatal("the replaced card's rows stayed")
	}
	if _, err := c.store.GetPublisher(heldFP); err == nil {
		t.Fatal("the replaced card's publisher is still pinned")
	}
	if got := len(rowsOf(t, c, nt)); got != ntOwn {
		t.Fatalf("NT has %d rows, want %d", got, ntOwn)
	}
	// Answered once: nothing is kept any more.
	if _, err := ResolveTrustPrompt(rt, DecisionReplace); err == nil {
		t.Fatal("a second Replace found a file")
	}
}

// Nothing kept (the engine restarted, or the file never was refused):
// an error, and no card is touched. A trust question's file is not
// taken by it either.
func TestReplace_NothingKeptRemovesNothing(t *testing.T) {
	c, _, rt := sameNameCopies(t)
	before := len(rowsOf(t, c, heldFP))
	if _, err := ResolveTrustPrompt(rt, DecisionReplace); err == nil {
		t.Fatal("Replace with nothing kept")
	}
	if len(rowsOf(t, c, heldFP)) != before {
		t.Fatal("rows changed")
	}
	out, _ := ImportSBP(otherFixture)
	if v := verdictOf(t, out); v.Reason != importer.ReasonPackHeldByOtherCard {
		t.Fatalf("refusal %+v", v)
	}
	// Restart: what was kept for Replace is gone with the process.
	c.mu.Lock()
	c.pendingReplace = nil
	c.mu.Unlock()
	if _, err := ResolveTrustPrompt(rt, DecisionReplace); err == nil || len(rowsOf(t, c, heldFP)) != before {
		t.Fatalf("Replace after a restart: %v", err)
	}
}
