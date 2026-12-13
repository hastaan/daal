package abi

import (
	"context"
	"testing"

	"daal/core/engine"
	"daal/core/netmem"
)

// LANE B, wave 9: "Worked before" right after a normal Disconnect.
//
// A route that carried here must still read "works here" after the
// person disconnects (a check cut short by our own stop is no failure),
// while a route whose latest try here got only silence — a deleted
// relay, in a pass where nothing answered and which is therefore
// forgiven — must not (REUSED-IP-ALIVE, W8-A5).

// The (a) guard: a liveness check of the connected route that is still
// out when the person disconnects records nothing about the route here,
// even when the driver comes back with a failure afterwards.
func TestClearRoute_ACheckCutShortByDisconnectRecordsNothingHere(t *testing.T) {
	c, stub := checkInit(t, "r-st")
	if err := SetRoute("r-st"); err != nil {
		t.Fatalf("connect: %v", err)
	}
	before := routeMeasured(c.routeMemory(), "r-st")
	if before.Carried == 0 || before.LastFailed {
		t.Fatalf("premise: the connect was not remembered as carried here: %+v", before)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	stub.SetProofHook(func(ctx context.Context, _ engine.ProofConfig) engine.ProofResult {
		close(entered)
		select {
		case <-ctx.Done():
		case <-release:
		}
		// What a relay that went quiet under a check looks like.
		return deadSYN()
	})
	done := make(chan CheckResult, 1)
	go func() { done <- c.checkActiveRoute(context.Background()) }()
	<-entered
	if err := ClearRoute(); err != nil {
		t.Fatalf("ClearRoute: %v", err)
	}
	close(release)
	if res := <-done; res.Checked || res.State == RouteCheckFailed {
		t.Fatalf("a check cut short by Disconnect reported %+v", res)
	}
	after := routeMeasured(c.routeMemory(), "r-st")
	if after.LastFailed || after.Failed != 0 || after.Carried != before.Carried {
		t.Fatalf("a check cut short by Disconnect was remembered here: before %+v after %+v", before, after)
	}
	row, _ := c.store.GetRoute("r-st")
	if row.ConsecutiveFailures != 0 || row.CooldownUntil != "" {
		t.Fatalf("a check cut short by Disconnect left a durable failure: %+v", row)
	}
}

// A pass in which nothing answered is forgiven (no cooldown, no durable
// row, grade untouched) — and a route that had carried here gets the
// silent mark: its latest try here did not carry. A carry clears it.
func TestConnectAuto_ASilentPassMarksARouteThatWorkedHereAsNotWorkingNow(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes[:1])
	if res := rig.connectAuto(); !res.Connected {
		t.Fatalf("premise: first press %+v", res)
	}
	good := routeMeasured(rig.c.routeMemory(), "r1")
	if good.Carried == 0 || good.LastFailed {
		t.Fatalf("premise: r1 carried here: %+v", good)
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	// The relay is deleted: its address answers nothing.
	rig.fail("r1", deadSYN())
	if res := rig.connectAuto(); res.Connected {
		t.Fatalf("premise: a dead relay connected: %+v", res)
	}
	if ok, why := rig.c.pm.CanAttempt("r1", "vless-reality"); !ok {
		t.Fatalf("the forgiven pass put r1 in cooldown: %s", why)
	}
	row, err := rig.c.store.GetRoute("r1")
	if err != nil {
		t.Fatal(err)
	}
	if row.ConsecutiveFailures != 0 || row.CooldownUntil != "" {
		t.Fatalf("the forgiven pass wrote a durable failure: %+v", row)
	}
	mem := rig.c.routeMemory()
	got := routeMeasured(mem, "r1")
	if !got.LastFailed {
		t.Fatalf("r1's latest try here got only silence and still reads as working here: %+v", got)
	}
	if got.Grade != good.Grade || got.Failed != 0 || got.Carried != good.Carried {
		t.Fatalf("the silent mark moved the grade or the counts: before %+v after %+v", good, got)
	}
	if !mem["r1"].CarriedLast() {
		t.Fatal("the silent mark changed the connect order (CarriedLast)")
	}

	// The relay is back.
	rig.carry("r1")
	if res := rig.connectAuto(); !res.Connected {
		t.Fatalf("third press: %+v", res)
	}
	if again := routeMeasured(rig.c.routeMemory(), "r1"); again.LastFailed {
		t.Fatalf("a carry after the silent mark still reads as not working: %+v", again)
	}
}

// When the host says there is no network at all, silence is about the
// device: nothing is marked.
func TestConnectAuto_ASilentPassWithNoNetworkMarksNothing(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes[:1])
	if _, err := NetworkFacts(NetKindWiFi, "home", 1, 0); err != nil {
		t.Fatal(err)
	}
	if res := rig.connectAuto(); !res.Connected {
		t.Fatalf("premise: first press %+v", res)
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	if _, err := NetworkFacts(NetKindNone, "", 0, -1); err != nil {
		t.Fatal(err)
	}
	rig.fail("r1", deadSYN())
	_ = rig.connectAuto()
	// "none" keeps the memory filed under the last network.
	mem := rig.c.routeMemory()
	if mem["r1"].SilentSeq != 0 || routeMeasured(mem, "r1").LastFailed {
		t.Fatalf("a silent pass with no network marked r1: %+v", mem["r1"])
	}
}

// On a network with no memory, an all-silent first pass still writes
// nothing (wave 9): nothing is marked, not even the routes it tried.
func TestConnectAuto_ASilentPassDoesNotMarkARouteThatNeverCarriedHere(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes[:2])
	rig.fail("r1", deadSYN())
	rig.fail("r2", deadSYN())
	_ = rig.connectAuto()
	if mem := rig.c.routeMemory(); len(mem) != 0 {
		t.Fatalf("routes that never carried here were marked: %+v", mem)
	}
}

// Wave 11 walk: on a network that remembers something, a route that was
// tried in a silent pass and never carried here is marked too, so it
// reads "no answer here last time" rather than "not tried here yet". The
// mark is still no failure: no grade, count, hour, cooldown or durable
// row moves.
func TestConnectAuto_ASilentPassMarksATriedRouteThatNeverCarriedHere(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes[:2])
	if res := rig.connectAuto(); !res.Connected {
		t.Fatalf("premise: first press %+v", res)
	}
	before := routeMeasured(rig.c.routeMemory(), "r1")
	if before.Carried == 0 || before.LastFailed {
		t.Fatalf("premise: r1 carried here: %+v", before)
	}
	if got := routeMeasured(rig.c.routeMemory(), "r2"); got != (netmem.Measured{Grade: netmem.GradeUnknown}) {
		t.Fatalf("premise: r2 untried here: %+v", got)
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	tried := len(rig.provedRoutes())
	rig.fail("r1", deadSYN())
	rig.fail("r2", deadSYN())
	if res := rig.connectAuto(); res.Connected {
		t.Fatalf("premise: a dead pass connected: %+v", res)
	}
	triedR2 := false
	for _, id := range rig.provedRoutes()[tried:] {
		triedR2 = triedR2 || id == "r2"
	}
	if !triedR2 {
		t.Fatalf("premise: the dead pass did not try r2: %v", rig.provedRoutes())
	}
	mem := rig.c.routeMemory()
	want := netmem.Measured{Grade: netmem.GradeUnknown, LastFailed: true}
	if got := routeMeasured(mem, "r2"); got != want {
		t.Fatalf("r2, tried here in a silent pass: got %+v, want %+v", got, want)
	}
	if mem["r2"].FailedSeq != 0 || mem["r2"].Failed != 0 || mem["r2"].FailedHour != 0 || mem["r2"].CarriedSeq != 0 {
		t.Fatalf("the silent mark on r2 wrote a failure or a carry: %+v", mem["r2"])
	}
	row, err := rig.c.store.GetRoute("r2")
	if err == nil && (row.ConsecutiveFailures != 0 || row.CooldownUntil != "") {
		t.Fatalf("the forgiven pass wrote a durable failure for r2: %+v", row)
	}
	if ok, why := rig.c.pm.CanAttempt("r2", "websocket-tls"); !ok {
		t.Fatalf("the forgiven pass put r2 in cooldown: %s", why)
	}
	r1 := routeMeasured(mem, "r1")
	if !r1.LastFailed || r1.Grade != before.Grade || r1.Carried != before.Carried || r1.Failed != 0 {
		t.Fatalf("r1 (worked before): before %+v after %+v", before, r1)
	}
}

// A silent mark alone (no carry, no failure on record) reads as tried
// and not carried, with no grade.
func TestRouteMeasured_ASilentMarkAloneIsTriedNotGraded(t *testing.T) {
	mem := map[string]netmem.RouteMemory{"r1": {SilentSeq: 3}}
	got := routeMeasured(mem, "r1")
	if got != (netmem.Measured{Grade: netmem.GradeUnknown, LastFailed: true}) {
		t.Fatalf("a silent mark alone: %+v", got)
	}
}

// The silent mark lives on the route's own record; routeMeasured shows
// it even when a variant's record is the one it reports, unless that
// variant carried after it.
func TestRouteMeasured_SilentMarkOnBaseBeatsAnOlderVariantCarry(t *testing.T) {
	v := netmem.VariantKey("r1", "h")
	mem := map[string]netmem.RouteMemory{
		"r1": {CarriedSeq: 1, Carried: 1, SilentSeq: 5},
		v:    {CarriedSeq: 3, Carried: 1},
	}
	if got := routeMeasured(mem, "r1"); !got.LastFailed {
		t.Fatalf("a silent mark newer than the variant's carry: %+v", got)
	}
}

func TestRouteMeasured_ALaterVariantCarryClearsIt(t *testing.T) {
	v := netmem.VariantKey("r1", "h")
	mem := map[string]netmem.RouteMemory{
		"r1": {CarriedSeq: 1, Carried: 1, SilentSeq: 5},
		v:    {CarriedSeq: 7, Carried: 1},
	}
	if got := routeMeasured(mem, "r1"); got.LastFailed {
		t.Fatalf("a variant that carried after the silent mark: %+v", got)
	}
	// And a variant that failed after the silent mark still reads failed.
	mem[v] = netmem.RouteMemory{CarriedSeq: 3, Carried: 1, FailedSeq: 8, Failed: 1}
	if got := routeMeasured(mem, "r1"); !got.LastFailed {
		t.Fatalf("a variant that failed last: %+v", got)
	}
}
