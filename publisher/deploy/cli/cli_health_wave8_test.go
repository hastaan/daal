package cli

// HEALTH-SLOW-DEAD (relay-v1.7.1 walk): with the in-use address dead,
// "Check now" stayed on "Checking…" for more than 30 s and settled
// after about 2.5 min. The way probes now run while the management leg
// does, and the relay's own statement still decides what is reported.

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"daal/publisher/deploy/health"
	"daal/publisher/deploy/mgmt"
	"daal/publisher/deploy/provider"
)

type wayCalls struct {
	mu    sync.Mutex
	calls [][]health.Way
	opts  []health.WayProbeOpts
}

func (w *wayCalls) record(ways []health.Way, opts health.WayProbeOpts) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, ways)
	w.opts = append(w.opts, opts)
}

// slowHealth stubs both legs, each taking d.
func slowHealth(t *testing.T, d time.Duration, id *mgmt.RelayIdentity) *wayCalls {
	t.Helper()
	wc := &wayCalls{}
	prevM, prevW := relayHealthMgmt, healthProbeWays
	relayHealthMgmt = func(context.Context, provider.Provider, *provider.OperatorRecord, ed25519.PrivateKey, string, time.Duration, bool) *mgmt.MgmtHealth {
		time.Sleep(d)
		return &mgmt.MgmtHealth{State: mgmt.MgmtAnswers, Identity: id}
	}
	healthProbeWays = func(_ context.Context, _ net.IP, ways []health.Way, opts health.WayProbeOpts) []health.WayResult {
		wc.record(ways, opts)
		time.Sleep(d)
		out := []health.WayResult{}
		for _, w := range ways {
			out = append(out, health.WayResult{Family: w.Family, Port: w.Port, UDP: w.UDP, State: health.WayAnswers})
		}
		return out
	}
	t.Cleanup(func() { relayHealthMgmt, healthProbeWays = prevM, prevW })
	return wc
}

// The ways the record names are probed next to the management leg: the
// check costs the longer of the two, not their sum, and a relay that
// states nothing new is not probed twice.
func TestRelayHealth_WaysRunNextToTheManagementLeg(t *testing.T) {
	box := &cliBox{users: map[string]bool{}}
	common, _ := boxFixture(t, box.handler())
	withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
	const d = 400 * time.Millisecond
	wc := slowHealth(t, d, nil)
	start := time.Now()
	out := runHealth(t, append([]string{"relay-health"}, common...))
	if el := time.Since(start); el > d+d/2 {
		t.Fatalf("took %v: the ways waited for the management leg (%v each)", el, d)
	}
	if len(wc.calls) != 1 {
		t.Fatalf("way probes = %d calls, want 1", len(wc.calls))
	}
	if got := fmt.Sprint(out["ways"]); got != "[map[error: family:vless-reality port:443 state:answers udp:false] map[error: family:shadowsocks port:8446 state:answers udp:false]]" {
		t.Fatalf("ways = %s", got)
	}
}

// The relay states another way and the same cover host and pin: only
// the new way is probed after the management leg, and the report is in
// the relay's order, without the way it no longer serves.
func TestRelayHealth_OnlyTheWaysTheRelayAddsAreProbedAfter(t *testing.T) {
	box := &cliBox{users: map[string]bool{}}
	common, rec := boxFixture(t, box.handler())
	withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
	id := &mgmt.RelayIdentity{CoverSNI: rec.CoverSNI, TLSCertSHA256: rec.TLSCertSHA256,
		Families: []mgmt.RelayIdentityFamily{{Family: "naive", Port: 8444}, {Family: "vless-reality", Port: 443}}}
	wc := slowHealth(t, 10*time.Millisecond, id)
	out := runHealth(t, append([]string{"relay-health"}, common...))
	if len(wc.calls) != 2 || fmt.Sprint(wc.calls[1]) != "[{naive 8444 false}]" {
		t.Fatalf("way probe calls = %v", wc.calls)
	}
	if got := fmt.Sprint(out["ways"]); got != "[map[error: family:naive port:8444 state:answers udp:false] map[error: family:vless-reality port:443 state:answers udp:false]]" {
		t.Fatalf("ways = %s", got)
	}
}

// The relay states another cover host: every way is probed again with
// it (an early answer with the record's cover host proves nothing).
func TestRelayHealth_AnotherCoverHostProbesEveryWayAgain(t *testing.T) {
	box := &cliBox{users: map[string]bool{}}
	common, rec := boxFixture(t, box.handler())
	withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
	id := &mgmt.RelayIdentity{CoverSNI: "other-cover.example.org", TLSCertSHA256: rec.TLSCertSHA256,
		Families: []mgmt.RelayIdentityFamily{{Family: "vless-reality", Port: 443}}}
	wc := slowHealth(t, 10*time.Millisecond, id)
	runHealth(t, append([]string{"relay-health"}, common...))
	if len(wc.calls) != 2 || fmt.Sprint(wc.calls[1]) != "[{vless-reality 443 false}]" || wc.opts[1].CoverSNI != "other-cover.example.org" {
		t.Fatalf("way probe calls = %v opts = %+v", wc.calls, wc.opts)
	}
}
