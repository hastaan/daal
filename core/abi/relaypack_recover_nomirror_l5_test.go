package abi

import (
	"errors"
	"testing"
	"time"

	"daal/core/refresh"
	"daal/core/trust"
)

// The wave-1 closing round's review of the engine (E1, E2), through the
// engine's own walk and the person's button. A one-route file with no
// mirror whose routes hold the update ladder.

// noMirrorOneRouteRig: newC0Rig with one route left, its pack signed
// with no mirror, the ladder held, every carrier a fake.
func noMirrorOneRouteRig(t *testing.T) (*c0Rig, string, *drillFakes) {
	t.Helper()
	r := newC0Rig(t)
	rows, _ := r.c.store.ListRoutes()
	for _, row := range rows[1:] {
		if err := r.c.store.DeleteRoute(row.RouteID); err != nil {
			t.Fatal(err)
		}
	}
	row := rows[0]
	pack := row.RelayPackID
	row.FreshnessURL = ""
	if err := r.c.store.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	if err := r.c.store.PutSecret(trust.FreshnessMirrorsKey(pack), []byte{}); err != nil {
		t.Fatal(err)
	}
	seedLadder(t, r)
	fakes := installDrillFakes(t, r)
	probe := r.c.relayPackProbeLocked()
	if ts, _ := probe.Targets(); len(ts) != 0 {
		t.Fatalf("premise: the pack still names an endpoint: %+v", ts)
	}
	if ts, _ := probe.RecoverTargets(); len(ts) != 1 {
		t.Fatalf("premise: recover targets %+v", ts)
	}
	return r, pack, fakes
}

// E1. Every carrier fails. Once every class is held by its strikes, the
// engine's own walk asks nobody. Before the fix that walk gave its floor
// stamp back, so the next liveness pass started it again at once: with
// the clock standing still, a dozen more walks in a second, each one
// stopping and restarting the instance. Now the floor holds it.
func TestRecover_NoMirrorWalkThatAsksNobodyKeepsTheFloor(t *testing.T) {
	r, pack, fakes := noMirrorOneRouteRig(t)
	for _, f := range fakes.all {
		f.Err = errors.New("connect timeout")
	}
	if res := r.connectAutoOrFail(); !res.Connected {
		t.Fatalf("premise: %+v", res)
	}
	r.block(r.oldHost)
	r.c.kickLiveness()
	waitFor(t, "a first walk", func() bool { return r.walks() >= 1 })
	r.waitSettled("the first walk to end")

	zero := false
	for i := 2; i <= 8 && !zero; i++ {
		before := fakes.calls()
		n := r.walks()
		advanceClock(61 * time.Minute)
		r.c.kickLiveness()
		waitFor(t, "the next walk", func() bool { return r.walks() > n })
		r.waitSettled("the walk to end")
		time.Sleep(50 * time.Millisecond)
		if fakes.calls() == before {
			zero = true
		}
	}
	if !zero {
		t.Fatal("premise: no walk asked nobody")
	}
	// The clock stands still: no walk may start by itself.
	n0 := r.walks()
	time.Sleep(time.Second)
	if n1 := r.walks(); n1 > n0 {
		t.Fatalf("%d more walks with the clock standing still after a walk that asked nobody (record %v)",
			n1-n0, r.record(pack))
	}
	if due, _ := r.c.relayPackProbeLocked().FailureTriggeredDue(pack, activeNetworkID()); due {
		t.Fatal("the floor does not hold a walk that asked nobody")
	}
}

// E2. The button, pressed while a healthy route is up, for a file with no
// mirror that holds the ladder: tunnel_required, never "your file has no
// way to get a new address". The ladder never rides a tunnel, so nothing
// is asked while the route is up; the file is looked at when the route
// stops carrying (the engine's walk) or when the person presses while not
// connected.
func TestRecover_NoMirrorButtonWhileConnected(t *testing.T) {
	r, pack, fakes := noMirrorOneRouteRig(t)
	if res := r.connectAutoOrFail(); !res.Connected {
		t.Fatalf("premise: %+v", res)
	}
	for _, req := range []string{"", pack} {
		res := drillCall(t, req)
		if res.Outcome != RecoverTunnelRequired || len(res.Packs) != 1 ||
			res.Packs[0].Outcome != refresh.OutcomeFreshnessTunnel {
			t.Fatalf("button %q while connected: %+v", req, res)
		}
	}
	if fakes.calls() != 0 || len(r.fetchLog()) != 0 {
		t.Fatalf("asked %d carriers, fetched %v while connected", fakes.calls(), r.fetchLog())
	}
}
