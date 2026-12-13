package abi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/netmem"
)

// A person's connect of one way (connect_pinned.go): PINNED-WAY-NO-STANDBY
// and ONE-WAY-NO-END, wave 10.

const sbPrimaryAddr = "198.51.100.10"

// pinRig is the standby rig with the proof config of each attempt kept
// beside the address it dialled. fail, when set, is what a dead address
// answers (deadSYN by default).
type pinRig struct {
	*autoRig
	pmu     sync.Mutex
	alive   map[string]bool
	started []string
	pcfgs   []engine.ProofConfig
	fail    func() engine.ProofResult
}

func newPinRig(t *testing.T, routes [][3]string) *pinRig {
	t.Helper()
	rig := &pinRig{autoRig: newAutoRig(t, routes), alive: map[string]bool{}}
	rig.stub.SetProofHook(func(ctx context.Context, cfg engine.ProofConfig) engine.ProofResult {
		id, _ := rig.c.activeRouteFromMemory()
		server := activeServer(t, rig.stub.LastConfig())
		rig.pmu.Lock()
		rig.started = append(rig.started, id+"@"+server)
		rig.pcfgs = append(rig.pcfgs, cfg)
		ok := rig.alive[server]
		f := rig.fail
		rig.pmu.Unlock()
		if ok {
			return engine.ProofResult{OK: true, Attempts: 1}
		}
		if f != nil {
			return f()
		}
		return deadSYN()
	})
	return rig
}

func (r *pinRig) starts() []string {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	return append([]string(nil), r.started...)
}

func (r *pinRig) cfgAt(i int) engine.ProofConfig {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	if i >= len(r.pcfgs) {
		r.t.Fatalf("no attempt %d (started %v)", i, r.started)
	}
	return r.pcfgs[i]
}

func (r *pinRig) reset() {
	r.pmu.Lock()
	r.started, r.pcfgs = nil, nil
	r.pmu.Unlock()
}

func (r *pinRig) setAlive(addr string, ok bool) {
	r.pmu.Lock()
	r.alive[addr] = ok
	r.pmu.Unlock()
}

// newPinnedStandby: r1 (with an open standby) and r2, both of one file.
func newPinnedStandby(t *testing.T, standby bool) *pinRig {
	t.Helper()
	rig := newPinRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
	})
	packRoute(t, rig.c, "r1", "p1")
	packRoute(t, rig.c, "r2", "p1")
	if standby {
		putStandby(t, rig.c, "r1", sbOpen)
	}
	return rig
}

func pinNextOf(c *Core) bool {
	c.check.mu.Lock()
	defer c.check.mu.Unlock()
	return c.check.pinNext
}

// The RT-W9 finding: the way's own address was given back, the standby
// the code opened answers. "Use only this way" reaches it, and nothing
// but that way is started.
func TestPinned_DeadAddressGoesToTheStandby(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("SetRoute: %v (started %v)", err, rig.starts())
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr, "r1@" + sbAddr}) {
		t.Fatalf("started %v", got)
	}
	if !rig.cfgAt(0).StopAtUnreachedRelay {
		t.Fatal("the first attempt waited a second budget at a silent address before the standby")
	}
	if !rig.c.variantInUse("r1").standby {
		t.Fatal("the standby is not the way's variant in use")
	}
	if mem := netmemStore().LookupRouteMemory(activeNetworkID()); !mem["r1#a:standby"].CarriedLast() {
		t.Fatalf("the standby is not remembered as carried: %v", mem)
	}
	if !canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("the way that carried at its standby is cooling down")
	}
	if b := autoBlock(t); b["mode"] != false {
		t.Fatalf("a pinned connect left the automatic connect in charge: %v", b)
	}
	blob := diagBlob(t)
	if blob["route_check"] != RouteCheckOK || blob["active_route"] != "r1" {
		t.Fatalf("after the standby carried: %v %v", blob["route_check"], blob["active_route"])
	}

	// Next time on this network the remembered standby goes first, and
	// alone.
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	rig.c.setVariantInUse("r1", routeVariant{})
	rig.reset()
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("second SetRoute: %v (started %v)", err, rig.starts())
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbAddr}) {
		t.Fatalf("the remembered standby was not the first and only attempt: %v", got)
	}
}

// A reset at the hello is about the name: the address does not move.
func TestPinned_NameStopMovesNoAddress(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	rig.fail = resetHello
	err := SetRoute("r1")
	if err == nil {
		t.Fatal("SetRoute carried")
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr}) {
		t.Fatalf("started %v", got)
	}
	if !rig.cfgAt(0).StopAtUnreachedRelay {
		t.Fatal("the attempt with a standby behind it did not stop at an unreached relay")
	}
}

// Both addresses dead: two attempts, one verdict, and the blob says
// "failed" with nothing running once the connect has ended.
func TestPinned_BothDeadEndsOnceAsFailed(t *testing.T) {
	rig := newPinnedStandby(t, true)
	err := SetRoute("r1")
	if err == nil || !errors.Is(err, ErrRouteNotCarrying) {
		t.Fatalf("SetRoute: %v", err)
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr, "r1@" + sbAddr}) {
		t.Fatalf("started %v", got)
	}
	blob := diagBlob(t)
	if blob["route_check"] != RouteCheckFailed || blob["route_running"] != false ||
		blob["route_check_category"] != string(diagnostics.TCPConnectTimeout) {
		t.Fatalf("blob: %v %v %v", blob["route_check"], blob["route_running"], blob["route_check_category"])
	}
	if pinNextOf(rig.c) {
		t.Fatal("pinNext outlived the connect")
	}
}

// Between the two attempts the blob never reads "failed": a host would
// end the person's wait before the standby had its turn.
func TestPinned_InBetweenReadsVerifying(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	var mu sync.Mutex
	n := 0
	var seen []string
	rig.stub.SetStartHook(func() {
		mu.Lock()
		n++
		second := n == 2
		mu.Unlock()
		if !second {
			return
		}
		body, err := ExportDiagnostics()
		if err != nil {
			t.Error(err)
			return
		}
		var blob map[string]any
		_ = json.Unmarshal([]byte(body), &blob)
		mu.Lock()
		seen = append(seen, blob["route_check"].(string))
		mu.Unlock()
	})
	t.Cleanup(func() { rig.stub.SetStartHook(nil) })
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("SetRoute: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0] != RouteCheckVerifying {
		t.Fatalf("between the attempts the blob read %v", seen)
	}
}

// A way with no standby is connected exactly as before: one attempt, the
// manual proof's full budget.
func TestPinned_NoStandbyWithoutOne(t *testing.T) {
	rig := newPinnedStandby(t, false)
	if err := SetRoute("r1"); err == nil {
		t.Fatal("SetRoute carried")
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr}) {
		t.Fatalf("started %v", got)
	}
	if rig.cfgAt(0).StopAtUnreachedRelay {
		t.Fatal("the manual proof of a way with nothing behind it was shortened")
	}
}

// lifeline-strict: only a standby that carried here is shown.
func TestPinned_StrictModeNeedsAProvenStandby(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	if err := SetMode("lifeline-strict"); err != nil {
		t.Fatal(err)
	}
	_ = SetRoute("r1")
	for _, s := range rig.starts() {
		if strings.HasSuffix(s, "@"+sbAddr) {
			t.Fatalf("lifeline-strict dialled an unproven standby: %v", rig.starts())
		}
	}
}

// A standby marked blocked here is not tried.
func TestPinned_BlockedStandbySkipped(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	rig.c.mu.Lock()
	rig.c.ladderRebindLocked("r1")
	rig.c.mu.Unlock()
	rig.c.rememberOutcome(netmem.VariantKey("r1", variantStandbyWord), netmem.RouteOutcome{Category: string(diagnostics.TLSSNIOrCertBlockSuspected)})
	_ = SetRoute("r1")
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr}) {
		t.Fatalf("started %v", got)
	}
}

// The hourly allowance: counted, not held to.
func TestPinned_HourlyAllowanceCountedNotHeldTo(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	c := rig.c
	c.mu.Lock()
	c.sideCountNowLocked(sideProbesPerHour)
	before := len(c.sideSpentLocked(activeNetworkID(), nowUTC()))
	c.mu.Unlock()
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("SetRoute: %v (started %v)", err, rig.starts())
	}
	c.mu.Lock()
	after := len(c.sideSpentLocked(activeNetworkID(), nowUTC()))
	c.mu.Unlock()
	if after != before+1 {
		t.Fatalf("allowance %d -> %d; want one more", before, after)
	}
	// One that carried here is neither held to it nor counted.
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	c.setVariantInUse("r1", routeVariant{})
	if err := SetRoute("r1"); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	again := len(c.sideSpentLocked(activeNetworkID(), nowUTC()))
	c.mu.Unlock()
	if again != after {
		t.Fatalf("a remembered standby was counted: %d -> %d", after, again)
	}
}

// Past the window no standby attempt starts.
func TestPinned_WindowStopsTheStandby(t *testing.T) {
	old := pinnedStandbyWindow
	pinnedStandbyWindow = 0
	t.Cleanup(func() { pinnedStandbyWindow = old })
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	if err := SetRoute("r1"); err == nil {
		t.Fatal("SetRoute carried")
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr}) {
		t.Fatalf("started %v", got)
	}
}

// A switch away from a carrying way to a pinned way that is dead at both
// addresses goes back to the way that carried; with its standby alive it
// connects there instead.
func TestPinned_SwitchBackStillWorks(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive("198.51.100.30", true)
	if err := SetRoute("r2"); err != nil {
		t.Fatal(err)
	}
	rig.reset()
	if err := SetRoute("r1"); err == nil {
		t.Fatal("the dead way carried")
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbPrimaryAddr, "r1@" + sbAddr, "r2@198.51.100.30"}) {
		t.Fatalf("started %v", got)
	}
	blob := diagBlob(t)
	sb, _ := blob["switch_back"].(map[string]any)
	if sb == nil || sb["restored"] != true || blob["active_route"] != "r2" || blob["route_running"] != true {
		t.Fatalf("switch_back %v active %v running %v", sb, blob["active_route"], blob["route_running"])
	}
	rig.setAlive(sbAddr, true)
	rig.reset()
	// No Forgive: the failed tap left r1's address cooling down for
	// tcp_connect_timeout, and the next tap still reaches the standby
	// (straight there: the plain address is what is cooling).
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("with the standby alive: %v (started %v)", err, rig.starts())
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbAddr}) {
		t.Fatalf("started %v, want the standby only", got)
	}
	if blob := diagBlob(t); blob["active_route"] != "r1" || !rig.c.variantInUse("r1").standby {
		t.Fatalf("active %v variant %+v", blob["active_route"], rig.c.variantInUse("r1"))
	}
	for _, s := range rig.starts() {
		if strings.HasPrefix(s, "r2@") {
			t.Fatalf("a pinned connect started another way: %v", rig.starts())
		}
	}
}

// engine-C-1: the usual field state of a way whose address was given
// back — an automatic pass, a restore or an earlier tap failed it there,
// so its plain route is cooling down for tcp_connect_timeout. "Use only
// this way" goes straight to the standby (never refused before it), and
// the cooldown is lifted when the standby carries. A cooldown that says
// nothing about the address (a TLS handshake failure) is refused as
// before, with no standby.
func TestPinned_CoolingAddressGoesStraightToTheStandby(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	rig.c.mu.Lock()
	rig.c.pm.Failed("r1", "vless-reality", diagnostics.TCPConnectTimeout)
	rig.c.mu.Unlock()
	if canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("setup: r1 is not cooling down")
	}
	if err := SetRoute("r1"); err != nil {
		t.Fatalf("SetRoute: %v (started %v)", err, rig.starts())
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbAddr}) {
		t.Fatalf("started %v, want the standby only", got)
	}
	if !rig.c.variantInUse("r1").standby {
		t.Fatal("the standby is not the way's variant in use")
	}
	if !canAttempt(rig.c, "r1", "vless-reality") {
		t.Fatal("the cooldown of the way's dead address outlived the standby carrying")
	}
	for _, s := range rig.starts() {
		if strings.HasPrefix(s, "r2@") {
			t.Fatalf("a pinned connect started another way: %v", rig.starts())
		}
	}
}

func TestPinned_CoolingForAnotherReasonIsRefused(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.setAlive(sbAddr, true)
	rig.c.mu.Lock()
	rig.c.pm.Failed("r1", "vless-reality", diagnostics.TLSHandshakeFailed)
	rig.c.mu.Unlock()
	if err := SetRoute("r1"); err == nil {
		t.Fatalf("a way cooling down for a TLS failure connected (started %v)", rig.starts())
	}
	if got := rig.starts(); len(got) != 0 {
		t.Fatalf("started %v, want nothing", got)
	}
}

// Cooling address, standby dead too: one try at the standby, and the
// connect fails (not refused): the person sees the way did not work.
func TestPinned_CoolingAddressStandbyDeadFails(t *testing.T) {
	rig := newPinnedStandby(t, true)
	rig.c.mu.Lock()
	rig.c.pm.Failed("r1", "vless-reality", diagnostics.TCPConnectTimeout)
	rig.c.mu.Unlock()
	if err := SetRoute("r1"); err == nil {
		t.Fatal("connected with both addresses dead")
	}
	if got := rig.starts(); !eq(got, []string{"r1@" + sbAddr}) {
		t.Fatalf("started %v, want the standby once", got)
	}
	blob := diagBlob(t)
	if blob["route_check"] != "failed" || blob["route_running"] != false {
		t.Fatalf("route_check %v running %v", blob["route_check"], blob["route_running"])
	}
}
