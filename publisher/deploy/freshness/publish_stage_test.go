package freshness

// sent and answered on each publish row (lane 2G, G2). The app keeps a
// moved relay's old address when a mirror may hold the new document;
// "may not hold" must only come from a backend that proved it.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPublishAll_SentAndAnswered(t *testing.T) {
	results, err := PublishAll(context.Background(), []byte("{}"), []Target{
		{Provider: ProviderR2, Backend: &fakeBackend{url: "https://a/x"}},
		{Provider: ProviderGHPages, Backend: &fakeBackend{url: "https://b/x", err: NotSent(errors.New("ghpages: GET status 500"))}},
		{Provider: ProviderIPFS, Backend: &fakeBackend{url: "https://c/x", err: Refused(errors.New("ipfs: PUT status 403"))}},
		{Provider: ProviderAppsScript, Backend: &fakeBackend{url: "https://d/x", err: errors.New("connection reset")}},
	})
	if !errors.Is(err, ErrPublishDegraded) {
		t.Fatalf("want degraded, got %v", err)
	}
	want := []struct{ ok, sent, answered bool }{
		{true, true, true},
		{false, false, false},
		{false, true, true},
		{false, true, false}, // nobody classified it: the mirror may hold it
	}
	for i, w := range want {
		r := results[i]
		if r.OK != w.ok || r.Sent != w.sent || r.Answered != w.answered {
			t.Fatalf("row %d (%s) = %+v, want ok %v sent %v answered %v", i, r.Provider, r, w.ok, w.sent, w.answered)
		}
	}
	// The text is the inner error's, not a wrapper's.
	if results[1].Error != "ghpages: GET status 500" || results[2].Error != "ipfs: PUT status 403" {
		t.Fatalf("error text changed: %q %q", results[1].Error, results[2].Error)
	}
	// Both members are always written, also on a success.
	b, _ := json.Marshal(results[0])
	if !strings.Contains(string(b), `"sent":true`) || !strings.Contains(string(b), `"answered":true`) {
		t.Fatalf("row JSON %s", b)
	}
	b, _ = json.Marshal(results[1])
	if !strings.Contains(string(b), `"sent":false`) || !strings.Contains(string(b), `"answered":false`) {
		t.Fatalf("row JSON %s", b)
	}
}

func TestPutError_WrapsAndKeepsNil(t *testing.T) {
	if NotSent(nil) != nil || Refused(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	inner := errors.New("x")
	if !errors.Is(NotSent(inner), inner) || !errors.Is(Refused(inner), inner) {
		t.Fatal("the inner error must stay reachable")
	}
}
