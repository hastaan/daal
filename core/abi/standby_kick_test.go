package abi

import (
	"context"
	"strings"
	"testing"

	"daal/core/engine"
)

// Wave 11, STANDBY-CODE-NO-KICK (walk 2026-12-13): the person entered
// the switch code during an outage, "Code accepted.", and nothing
// started — the engine waited out its 5-minute fall-over back-off, then
// dialled the other dead ways before the standby. The code is the
// person's act and the fix for exactly that outage (standby.go
// standbyKickLocked, connect_standby.go standbyOpenedFront).

// kickRig: r1 and r2, two REALITY ways of one file on two addresses,
// each with the sealed standby the test key opens. The kick runs on the
// caller's goroutine.
func kickRig(t *testing.T) *standbyRig {
	t.Helper()
	prev := standbyKickRun
	standbyKickRun = func(f func()) { f() }
	t.Cleanup(func() { standbyKickRun = prev })
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbOtherREALITY},
	})
	for _, id := range []string{"r1", "r2"} {
		packRoute(t, rig.c, id, "p1")
		putStandby(t, rig.c, id, sbSealed)
	}
	return rig
}

func (r *standbyRig) setAlive(addrs ...string) {
	r.mu.Lock()
	r.alive = map[string]bool{}
	for _, a := range addrs {
		r.alive[a] = true
	}
	r.mu.Unlock()
}

func (r *standbyRig) startedN() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.started)
}

func (r *standbyRig) dialledStandby() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.started {
		if strings.HasSuffix(s, "@"+sbAddr) {
			return true
		}
	}
	return false
}

func autoTried(c *Core) []AutoTried {
	a := &c.auto
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AutoTried(nil), a.tried...)
}

func openedNote(c *Core) map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]bool{}
	for k, v := range c.auto.standbyOpened {
		out[k] = v
	}
	return out
}

// outageOnR1: connected on r1, then every address but the (sealed)
// standby's goes dark; the engine's own fall-over finds nothing and
// holds on its back-off, r1's instance back behind the tunnel.
func outageOnR1(t *testing.T, rig *standbyRig) {
	t.Helper()
	fastRecheck(rig.c)
	rig.setAlive("198.51.100.10")
	if res := rig.connectAuto(); !res.Connected || res.RouteID != "r1" {
		t.Fatalf("premise: connected on r1: %+v", res)
	}
	rig.setAlive(sbAddr)
	rig.c.kickLiveness()
	waitFor(t, "the fall-over to find nothing and hold", func() bool {
		a := autoBlock(t)
		st, _, running := rig.c.check.snapshot()
		rig.c.mu.Lock()
		active := rig.c.activeRoute
		rig.c.mu.Unlock()
		return a["state"] == AutoStateFailed && active == "r1" && running && st == RouteCheckFailed
	})
	rig.c.mu.Lock()
	next := rig.c.auto.nextFallAt
	rig.c.mu.Unlock()
	if !nowUTC().Before(next) {
		t.Fatalf("premise: the outage holds on its back-off (next %v)", next)
	}
	if rig.dialledStandby() {
		t.Fatalf("the sealed standby was dialled without the code: %v", rig.started)
	}
}

// The walk's case: the code during the all_failed back-off starts a
// pass at once, and its first try is the standby the code opened —
// alone, before any other way.
func TestStandbyKey_CodeDuringAnOutageStartsAPassAtOnce(t *testing.T) {
	rig := kickRig(t)
	outageOnR1(t, rig)
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted || got.Routes != 2 {
		t.Fatalf("key: %+v", got)
	}
	a := autoBlock(t)
	if a["state"] != AutoStateConnected || a["route_id"] != "r1" || a["variant"] != variantStandbyWord {
		t.Fatalf("not connected on r1's standby right after the code: %v\n%s", a, logs())
	}
	if got := variants(autoTried(rig.c)); !eq(got, []string{"r1//not_carrying", "r1/a:standby/carried"}) {
		t.Fatalf("tried %v (started %v)", got, rig.started)
	}
	if n := openedNote(rig.c); len(n) != 0 {
		t.Fatalf("the note outlived the pass that took it: %v", n)
	}
	rig.c.mu.Lock()
	next := rig.c.auto.nextFallAt
	rig.c.mu.Unlock()
	if !next.IsZero() {
		t.Fatalf("the outage's back-off outlived the carry: %v", next)
	}
	l := logs()
	if !strings.Contains(l, "standby key kick=pass") || !strings.Contains(l, "next variant=a:standby opened=true") {
		t.Fatalf("log:\n%s", l)
	}
	// The word comes as soon as it is decided, before the pass's own
	// lines (the phone walk reads them in this order).
	kick, start, done := strings.Index(l, "standby key kick=pass"), strings.Index(l, "auto start"), strings.LastIndex(l, "auto done")
	if start < 0 || done < 0 || kick > start || kick > done {
		t.Fatalf("kick=pass not logged before the pass (kick %d, start %d, done %d):\n%s", kick, start, done, l)
	}
	if strings.Contains(l, sbAddr) {
		t.Fatalf("the log names the standby address:\n%s", l)
	}
}

// After Disconnect nothing starts: the key is kept, the note waits, and
// the person's next Connect starts at the standby, alone.
func TestStandbyKey_CodeWhileDisconnectedStartsNothing(t *testing.T) {
	rig := kickRig(t)
	rig.setAlive("198.51.100.10")
	if res := rig.connectAuto(); !res.Connected {
		t.Fatalf("premise: %+v", res)
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	rig.setAlive(sbAddr)
	n := rig.startedN()
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if rig.startedN() != n {
		t.Fatalf("something was dialled after a Disconnect: %v", rig.started)
	}
	rig.c.mu.Lock()
	active := rig.c.activeRoute
	rig.c.mu.Unlock()
	if _, mode := rig.c.auto.snapshot(); mode || active != "" {
		t.Fatalf("the code connected a disconnected phone: mode %v active %q", mode, active)
	}
	if !openedNote(rig.c)["r1"] {
		t.Fatalf("the note was dropped: %v", openedNote(rig.c))
	}
	if !strings.Contains(logs(), "standby key kick=off") {
		t.Fatalf("log:\n%s", logs())
	}
	res := rig.connectAuto()
	if got := variants(res.Tried); !res.Connected || len(got) == 0 || got[0] != "r1/a:standby/carried" {
		t.Fatalf("the next Connect did not start at the standby: %+v (%v)", res, got)
	}
}

// Connected and carrying: the code tears nothing down. When the old
// address then goes, the engine's own fall-over tries the opened
// standby first, before the other way.
func TestStandbyKey_CodeWhileCarryingTearsNothingDown(t *testing.T) {
	rig := kickRig(t)
	fastRecheck(rig.c)
	rig.setAlive("198.51.100.10")
	if res := rig.connectAuto(); !res.Connected || res.RouteID != "r1" {
		t.Fatalf("premise: %+v", res)
	}
	rig.c.mu.Lock()
	epoch := rig.c.routeEpoch
	rig.c.mu.Unlock()
	n := rig.startedN()
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	rig.c.mu.Lock()
	epoch2, active := rig.c.routeEpoch, rig.c.activeRoute
	inUse := rig.c.variantInUse("r1")
	rig.c.mu.Unlock()
	st, _ := rig.c.check.get()
	if epoch2 != epoch || rig.startedN() != n || active != "r1" || !inUse.zero() || st != RouteCheckOK {
		t.Fatalf("the code moved a carrying connection: epoch %d->%d started %d->%d active %q variant %q check %q",
			epoch, epoch2, n, rig.startedN(), active, inUse.suffix(), st)
	}
	if a := autoBlock(t); a["state"] != AutoStateConnected {
		t.Fatalf("auto: %v", a)
	}
	if !strings.Contains(logs(), "standby key kick=carrying") {
		t.Fatalf("log:\n%s", logs())
	}
	rig.setAlive(sbAddr)
	rig.c.kickLiveness()
	waitFor(t, "the fall-over to land on r1's standby", func() bool {
		a := autoBlock(t)
		return a["state"] == AutoStateConnected && a["route_id"] == "r1" && a["variant"] == variantStandbyWord
	})
	if got := variants(autoTried(rig.c)); !eq(got, []string{"r1//not_carrying", "r1/a:standby/carried"}) {
		t.Fatalf("tried %v", got)
	}
}

// The hourly side-probe allowance spent by the day: the opened standby
// is still tried first (the person typed the code), and counted.
func TestStandbyKey_OpenedStandbyIsNotHeldToTheAllowance(t *testing.T) {
	rig := kickRig(t)
	onNetwork(t, "home")
	outageOnR1(t, rig)
	n := spendSideAllowance(rig.c)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if got := variants(autoTried(rig.c)); !eq(got, []string{"r1//not_carrying", "r1/a:standby/carried"}) {
		t.Fatalf("tried %v", got)
	}
	if got := sideSpent(rig.c); got != n+1 {
		t.Fatalf("allowance %d -> %d, want one more", n, got)
	}
}

// A code that comes while the person's Connect is still trying: that
// pass is not cancelled; its next try is the opened standby, and the
// Connect ends connected.
func TestStandbyKey_CodeDuringAPassInFlightGoesNext(t *testing.T) {
	rig := kickRig(t)
	rig.setAlive(sbAddr)
	hold, release := make(chan struct{}), make(chan struct{})
	var once bool
	rig.stub.SetProofHook(func(ctx context.Context, cfg engine.ProofConfig) engine.ProofResult {
		id, _ := rig.c.activeRouteFromMemory()
		server := activeServer(t, rig.stub.LastConfig())
		rig.mu.Lock()
		rig.started = append(rig.started, id+"@"+server)
		ok := rig.alive[server]
		first := server == "198.51.100.30" && !once
		if first {
			once = true
		}
		rig.mu.Unlock()
		if first {
			close(hold)
			<-release
		}
		if ok {
			return engine.ProofResult{OK: true, Attempts: 1}
		}
		return deadSYN()
	})
	done := make(chan AutoResult, 1)
	go func() { done <- rig.connectAuto() }()
	<-hold
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if !strings.Contains(logs(), "standby key kick=in_pass") {
		t.Fatalf("log:\n%s", logs())
	}
	close(release)
	res := <-done
	if !res.Connected || res.RouteID != "r1" || res.Variant != variantStandbyWord || res.Verdict == AutoVerdictCancelled {
		t.Fatalf("got %+v (%v)", res, variants(res.Tried))
	}
	if got := variants(res.Tried); !eq(got, []string{"r1//not_carrying", "r2//not_carrying", "r1/a:standby/carried"}) {
		t.Fatalf("tried %v", got)
	}
}

// A Connect that found nothing leaves the automatic connect in charge
// with nothing running. With no TUN held (desktop, or after the host's
// teardown) the code connects nothing: no route is ever brought up with
// no tunnel to carry it. With the host's TUN held (Android holding
// "Reconnecting…"), the code starts the pass, the standby first.
func TestStandbyKey_NothingRunningNeedsTheHostsTUN(t *testing.T) {
	rig := kickRig(t)
	rig.setAlive(sbAddr)
	engine.SetCurrentTunFD(-1)
	t.Cleanup(func() { engine.SetCurrentTunFD(-1) })
	if res := rig.connectAuto(); res.Connected {
		t.Fatalf("premise: nothing carries: %+v", res)
	}
	if _, mode := rig.c.auto.snapshot(); !mode {
		t.Fatal("premise: the automatic connect stays in charge")
	}
	n := rig.startedN()
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if rig.startedN() != n || !strings.Contains(logs(), "standby key kick=none") {
		t.Fatalf("a route was started with no TUN held: %v\n%s", rig.started, logs())
	}
	engine.SetCurrentTunFD(1000)
	rig.c.mu.Lock()
	w := rig.c.standbyKickLocked(nil)
	rig.c.mu.Unlock()
	if w != standbyKickPass {
		t.Fatalf("kick=%s", w)
	}
	if got := variants(autoTried(rig.c)); len(got) == 0 || got[0] != "r1/a:standby/carried" {
		t.Fatalf("tried %v", got)
	}
}

// The desktop's twin of the case above: no TUN ever, but proxy mode on —
// the shell keeps it on from its connect to its disconnect, which is the
// desktop's "the person wants a connection". A code then starts the
// pass exactly as the held TUN does on Android (standby.go).
func TestStandbyKey_NothingRunningWithProxyModeOnStartsAPass(t *testing.T) {
	rig := kickRig(t)
	rig.setAlive(sbAddr)
	engine.SetCurrentTunFD(-1)
	engine.ClearProxyInbound()
	t.Cleanup(engine.ClearProxyInbound)
	if res := rig.connectAuto(); res.Connected {
		t.Fatalf("premise: nothing carries: %+v", res)
	}
	rig.c.mu.Lock()
	w := rig.c.standbyKickLocked(nil)
	rig.c.mu.Unlock()
	if w == standbyKickPass {
		t.Fatal("a pass started with neither a TUN nor proxy mode")
	}
	if err := engine.SetProxyInbound(23456); err != nil {
		t.Fatal(err)
	}
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if got := variants(autoTried(rig.c)); len(got) == 0 || got[0] != "r1/a:standby/carried" {
		t.Fatalf("with proxy mode on the code did not start the pass: tried %v", got)
	}
}

// A pass scoped to another file (the person tapped Connect on file B's
// card) takes only the opened standbys within its scope: the others stay
// noted for the pass that may try them (review finding engine-A-2).
func TestStandbyKey_AScopedPassLeavesTheOtherFilesNote(t *testing.T) {
	rig := kickRig(t)
	logs := logTap(t)
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted || got.Routes != 2 {
		t.Fatalf("key: %+v", got)
	}
	if !strings.Contains(logs(), "standby key kick=off") {
		t.Fatalf("premise: nothing connected, the note waits:\n%s", logs())
	}
	c := rig.c
	c.mu.Lock()
	gen := c.auto.gen + 1000 // not a running pass: the `auto` block is left alone
	prevScope := c.auto.scope
	c.auto.scope = map[string]bool{"elsewhere": true}
	p := &autoPass{c: c, gen: gen}
	got := p.standbyOpenedFront(nil)
	note := map[string]bool{}
	for k, v := range c.auto.standbyOpened {
		note[k] = v
	}
	c.auto.scope = map[string]bool{"r2": true}
	p2 := &autoPass{c: c, gen: gen + 1}
	got2 := p2.standbyOpenedFront(nil)
	left := map[string]bool{}
	for k, v := range c.auto.standbyOpened {
		left[k] = v
	}
	c.auto.scope = prevScope
	c.mu.Unlock()
	if len(got) != 0 || !note["r1"] || !note["r2"] {
		t.Fatalf("a pass outside the opened file took its note: front %v, note %v", got, note)
	}
	if len(got2) != 1 || got2[0].routeID != "r2" || !got2[0].variant.standby || !got2[0].alone {
		t.Fatalf("the scoped pass did not front its own opened standby: %+v", got2)
	}
	if !left["r1"] || left["r2"] {
		t.Fatalf("the scoped pass took the wrong part of the note: %v", left)
	}
}
