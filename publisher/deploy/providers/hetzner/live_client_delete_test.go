package hetzner

// F20: a relay delete left its floating IP reserved and billing. The
// server delete returned before Hetzner's delete_server action had
// detached the address, and the one floating-IP delete that followed
// was refused with "locked". These tests run the live client against a
// fake Hetzner API (httptest).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

type fakeDeleteAPI struct {
	mu sync.Mutex
	// actionPolls is how many action polls answer "running" before
	// "success".
	actionPolls   int
	polls         int
	serverDeleted bool
	// fipAnswers is the status per DELETE /floating_ips/9 call, in
	// order; the last one repeats.
	fipAnswers []int
	fipCalls   int
}

func (f *fakeDeleteAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	write := func(code int, v any) {
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	action := func(status string) map[string]any {
		return map[string]any{"id": 55, "command": "delete_server", "status": status, "progress": 0,
			"started": "2026-12-11T10:00:00Z", "resources": []any{}}
	}
	switch {
	case r.Method == http.MethodDelete && r.URL.Path == "/servers/1":
		write(200, map[string]any{"action": action("running")})
	case r.Method == http.MethodGet && r.URL.Path == "/actions":
		f.polls++
		st := "running"
		if f.polls > f.actionPolls {
			st = "success"
			f.serverDeleted = true
		}
		write(200, map[string]any{"actions": []any{action(st)},
			"meta": map[string]any{"pagination": map[string]any{"page": 1, "per_page": 25, "last_page": 1, "total_entries": 1}}})
	case r.Method == http.MethodDelete && r.URL.Path == "/floating_ips/9":
		i := f.fipCalls
		if i >= len(f.fipAnswers) {
			i = len(f.fipAnswers) - 1
		}
		f.fipCalls++
		switch f.fipAnswers[i] {
		case 204:
			w.WriteHeader(204)
		case 404:
			write(404, map[string]any{"error": map[string]any{"code": "not_found", "message": "floating_ip not found"}})
		case 423:
			write(423, map[string]any{"error": map[string]any{"code": "locked", "message": "cannot perform operation because floating_ip is locked"}})
		default:
			write(500, map[string]any{"error": map[string]any{"code": "server_error", "message": "boom"}})
		}
	default:
		write(404, map[string]any{"error": map[string]any{"code": "not_found", "message": r.Method + " " + r.URL.Path}})
	}
}

func newDeleteLive(t *testing.T, f *fakeDeleteAPI) *liveClient {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &liveClient{c: hcloud.NewClient(
		hcloud.WithEndpoint(srv.URL),
		hcloud.WithToken("fake-test-token"),
		hcloud.WithRetryOpts(hcloud.RetryOpts{MaxRetries: 0}),
		hcloud.WithPollOpts(hcloud.PollOpts{BackoffFunc: hcloud.ConstantBackoff(time.Millisecond)}),
	)}
}

// instantFIPRetries replaces the retry clock and sleep with a fake
// that advances time without waiting.
func instantFIPRetries(t *testing.T) *[]time.Duration {
	t.Helper()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var slept []time.Duration
	oldNow, oldSleep := fipDeleteNow, fipDeleteSleep
	fipDeleteNow = func() time.Time { return now }
	fipDeleteSleep = func(ctx context.Context, d time.Duration) error {
		slept = append(slept, d)
		now = now.Add(d)
		return ctx.Err()
	}
	t.Cleanup(func() { fipDeleteNow, fipDeleteSleep = oldNow, oldSleep })
	return &slept
}

func TestServerDelete_WaitsForTheDeleteAction(t *testing.T) {
	f := &fakeDeleteAPI{actionPolls: 2}
	l := newDeleteLive(t, f)
	if err := l.ServerDelete(context.Background(), "1"); err != nil {
		t.Fatalf("ServerDelete: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.serverDeleted || f.polls != 3 {
		t.Fatalf("ServerDelete returned before the delete action finished: polls=%d deleted=%v", f.polls, f.serverDeleted)
	}
}

func TestFloatingIPDelete_RetriesWhileLocked(t *testing.T) {
	slept := instantFIPRetries(t)
	f := &fakeDeleteAPI{fipAnswers: []int{423, 423, 204}}
	l := newDeleteLive(t, f)
	if err := l.FloatingIPDelete(context.Background(), "9"); err != nil {
		t.Fatalf("FloatingIPDelete: %v", err)
	}
	if f.fipCalls != 3 || len(*slept) != 2 {
		t.Fatalf("calls=%d sleeps=%v, want 3 calls and 2 pauses", f.fipCalls, *slept)
	}
}

func TestFloatingIPDelete_LockOutlastsTheLimit_ReturnsTheProviderError(t *testing.T) {
	instantFIPRetries(t)
	f := &fakeDeleteAPI{fipAnswers: []int{423}}
	l := newDeleteLive(t, f)
	err := l.FloatingIPDelete(context.Background(), "9")
	if err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("want an error naming the lock, got %v", err)
	}
	if f.fipCalls < 2 || f.fipCalls > 20 {
		t.Fatalf("calls=%d: the retry must be bounded and must retry", f.fipCalls)
	}
	if got := plainReleaseError(err); !strings.HasPrefix(got, "the hosting company was still busy") {
		t.Fatalf("plain reason missing: %q", got)
	}
}

func TestFloatingIPDelete_GoneBetweenRetriesIsSuccess(t *testing.T) {
	instantFIPRetries(t)
	f := &fakeDeleteAPI{fipAnswers: []int{423, 404}}
	l := newDeleteLive(t, f)
	if err := l.FloatingIPDelete(context.Background(), "9"); err != nil {
		t.Fatalf("a delete that finds the address gone is a release: %v", err)
	}
}

func TestFloatingIPDelete_OtherErrorsAreNotRetried(t *testing.T) {
	instantFIPRetries(t)
	f := &fakeDeleteAPI{fipAnswers: []int{500, 204}}
	l := newDeleteLive(t, f)
	if err := l.FloatingIPDelete(context.Background(), "9"); err == nil {
		t.Fatal("a server error must come back at once")
	}
	if f.fipCalls != 1 {
		t.Fatalf("calls=%d, want 1", f.fipCalls)
	}
}
