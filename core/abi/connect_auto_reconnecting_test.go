package abi

import (
	"context"
	"sync"
	"testing"

	"daal/core/engine"
)

// autoAt is what the `auto` block says while one check runs.
type autoAt struct {
	route        string
	reconnecting bool
	index, total int
}

// readAutoAt reads the block's fields the way the blob does (under the
// auto state's own lock), from inside a proof.
func readAutoAt(c *Core, route string) autoAt {
	b := c.auto.block()
	r, _ := b["reconnecting"].(bool)
	return autoAt{route: route, reconnecting: r, index: b["index"].(int), total: b["total"].(int)}
}

// FALLOVER-SAYS-CONNECTING (R19). The block says `reconnecting` for the
// whole of a pass the engine starts because the connected route stopped
// carrying, never during a person's own Connect, and not once either
// pass has ended — carried or not.
func TestAutoBlock_ReconnectingOnlyDuringAFallOver(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes)
	fastRecheck(rig.c)
	var mu sync.Mutex
	var seen []autoAt
	record := func(id string, then func() engine.ProofResult) {
		rig.set(id, func(context.Context) engine.ProofResult {
			at := readAutoAt(rig.c, id)
			mu.Lock()
			seen = append(seen, at)
			mu.Unlock()
			return then()
		})
	}
	ok := func() engine.ProofResult { return engine.ProofResult{OK: true, Attempts: 1} }
	record("r1", ok)
	if res := rig.connectAuto(); !res.Connected || res.RouteID != "r1" {
		t.Fatalf("got %+v", res)
	}
	mu.Lock()
	if len(seen) != 1 || seen[0].reconnecting {
		t.Fatalf("a person's Connect read as reconnecting: %+v", seen)
	}
	seen = nil
	mu.Unlock()
	if a := autoBlock(t); a["reconnecting"] != false {
		t.Fatalf("connected: %v", a)
	}

	// The relay of r1 dies: the engine's own pass, r2 dead too, r3 carries.
	rig.fail("r1", deadSYN())
	record("r2", deadSYN)
	record("r3", ok)
	rig.c.kickLiveness()
	waitFor(t, "the engine to be connected on r3", func() bool {
		r, _ := rig.c.activeRouteFromMemory()
		st, _ := rig.c.check.get()
		as, _ := rig.c.auto.snapshot()
		return r == "r3" && st == RouteCheckOK && as == AutoStateConnected
	})
	mu.Lock()
	got := append([]autoAt(nil), seen...)
	seen = nil
	mu.Unlock()
	if len(got) < 2 {
		t.Fatalf("checks seen during the fall-over: %+v", got)
	}
	for _, at := range got {
		if !at.reconnecting {
			t.Fatalf("a fall-over check of %s read as a fresh connect: %+v", at.route, got)
		}
	}
	if a := autoBlock(t); a["reconnecting"] != false {
		t.Fatalf("connected after the fall-over: %v", a)
	}

	// Again, and nothing else carries: the pass ends failed, the route
	// that was connected is put back, and the block no longer says
	// reconnecting (the failed check says "lost" on its own).
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		rig.fail(id, deadSYN())
	}
	rig.c.kickLiveness()
	waitFor(t, "the pass to fail", func() bool {
		as, _ := rig.c.auto.snapshot()
		return as == AutoStateFailed
	})
	if a := autoBlock(t); a["reconnecting"] != false {
		t.Fatalf("after a failed fall-over: %v", a)
	}
}

// R16: the `total` of a person's pass over a dead relay is never below
// the tries made — the tries the connect ladder adds (a hello variant,
// the standby) are counted as the pass begins.
func TestAutoBlock_TotalNeverBelowTheTriesMade(t *testing.T) {
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
		{"r3", "shadowsocks", sbShadowsocks},
	})
	for _, id := range []string{"r1", "r2", "r3"} {
		packRoute(t, rig.c, id, "p1")
	}
	putStandby(t, rig.c, "r1", sbOpen)
	var mu sync.Mutex
	var seen []autoAt
	rig.stub.SetProofHook(func(ctx context.Context, cfg engine.ProofConfig) engine.ProofResult {
		id, _ := rig.c.activeRouteFromMemory()
		at := readAutoAt(rig.c, id)
		mu.Lock()
		seen = append(seen, at)
		mu.Unlock()
		if id == "r2" {
			// Stopped at its hello: the ladder has variants for it.
			return resetHello()
		}
		return deadSYN() // every address, the standby's included
	})
	res := rig.connectAuto()
	if res.Connected {
		t.Fatalf("got %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("nothing was checked")
	}
	first := seen[0].total
	made := 0
	for _, tr := range res.Tried {
		if tr.Result == AutoResultNotCarrying || tr.Result == AutoResultStartFailed || tr.Result == AutoResultCarried {
			made++
		}
	}
	if made <= 3 {
		t.Fatalf("premise: the ladder added nothing (tried %+v)", res.Tried)
	}
	for _, at := range seen {
		if at.index < 1 || at.index > at.total {
			t.Fatalf("the block said %d of %d: %+v", at.index, at.total, seen)
		}
		if at.total > first {
			t.Fatalf("the total grew from %d to %d during the pass: %+v", first, at.total, seen)
		}
	}
	if made > first {
		t.Fatalf("%d tries made, but the first total said %d: %+v", made, first, seen)
	}
}
