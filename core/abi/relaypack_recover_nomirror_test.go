package abi

import (
	"context"
	"errors"
	"testing"
	"time"

	"daal/core/bootstrap"
	"daal/core/refresh"
)

// A relay with no mirror (§6.1): its pack names no freshness endpoint,
// and its routes hold an update secret and a carriers member. The
// person's update button and the engine's own walk after a lost route
// must both reach the ladder for it. Both used to build their pack list
// from Targets(), which drops every pack with no endpoint, so the button
// answered unknown_pack and the failure walk found nothing to walk.

func TestRecover_NoMirrorPackReachesTheLadder(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	refresh.SetTunnelRequired(false)
	refresh.SetGlobalDialer(nil)
	t.Cleanup(func() { refresh.SetTunnelRequired(false); refresh.SetGlobalDialer(nil) })

	seedFreshnessPack(t, nil) // route r-fresh, pack rp-1, one pinned publisher, no endpoint
	c := mustCore()
	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	var fetched []string
	rp.Fetch = func(ctx context.Context, url string, d bootstrap.Dialer, _ time.Duration) ([]byte, error) {
		fetched = append(fetched, url)
		return nil, errors.New("connect timeout")
	}
	r := &c0Rig{t: t, c: c, rp: rp}

	probe := c.relayPackProbeLocked()
	if ts, _ := probe.Targets(); len(ts) != 0 {
		t.Fatalf("premise: the pack names an endpoint: %+v", ts)
	}

	// An older file (no ladder secrets): still nothing to walk, and the
	// button says so as before.
	if res := drillCall(t, "rp-1"); res.Outcome != RecoverUnknownPack {
		t.Fatalf("older no-mirror file: %+v", res)
	}
	if res := drillCall(t, ""); res.Outcome != RecoverNoEndpoints {
		t.Fatalf("older no-mirror file, every pack: %+v", res)
	}

	seedLadder(t, r)
	fakes := installDrillFakes(t, r)
	if !probe.LadderHeld("rp-1") {
		t.Fatal("premise: the ladder is not held")
	}

	// The engine's own walk after the route was lost: the list it walks,
	// and the ladder's budget for it.
	c.mu.Lock()
	packs, _, _ := c.recoverPacksLocked("r-fresh", true, "")
	c.mu.Unlock()
	if len(packs) != 1 || packs[0] != "rp-1" {
		t.Fatalf("failure walk packs: %v", packs)
	}

	// The person's button, by id and for every pack.
	// The fakes hold no note, so the ladder asks and finds nothing: the
	// common answer (L5), unreachable, not "your file has no way to get
	// a new address".
	res := drillCall(t, "rp-1")
	if len(res.Packs) != 1 || res.Outcome != RecoverUnreachable || res.Packs[0].Outcome != refresh.OutcomeFreshnessUnreachable {
		t.Fatalf("button by id, ladder found nothing: %+v", res)
	}
	if res.Outcome == RecoverUnknownPack || len(res.Packs) != 1 || res.Packs[0].Kind != "on_demand" ||
		res.Packs[0].RelayPackID != "rp-1" || len(res.Packs[0].Ladder) == 0 {
		t.Fatalf("button by id: %+v", res)
	}
	if fakes.calls() == 0 {
		t.Fatal("the button did not walk the ladder")
	}
	if len(fetched) != 0 {
		t.Fatalf("a no-mirror walk fetched: %v", fetched)
	}
	advanceClockReal(t, refresh.DrillFloor)
	n := fakes.calls()
	res = drillCall(t, "")
	if len(res.Packs) != 1 || res.Packs[0].RelayPackID != "rp-1" || len(res.Packs[0].Ladder) == 0 || fakes.calls() == n {
		t.Fatalf("button, every pack: %+v", res)
	}
}

// advanceClockReal moves the engine clock from wall time: this test does
// not start from the fixture's clock.
func advanceClockReal(t *testing.T, d time.Duration) {
	t.Helper()
	if clockOverride.Load() == 0 {
		clockOverride.Store(time.Now().Unix())
		t.Cleanup(func() { clockOverride.Store(0) })
	}
	advanceClock(d)
}
