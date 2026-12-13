package abi

import (
	"testing"
	"time"

	"daal/core/diagnostics"
	"daal/core/engine"
)

// waitProofs waits up to d for the stub to have run at least n proofs.
func waitProofs(stubCount func() int, n int, d time.Duration) int {
	deadline := time.Now().Add(d)
	for stubCount() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	return stubCount()
}

// DEAD-RELAY-3MIN: the tunnel's instance says the apps' traffic stopped
// coming back (engine.StallNotifier), and the connected route is checked
// NOW instead of at the next LivenessInterval. A route already failed
// keeps its own cadence; a stall from before the connect, or after the
// disconnect, checks nothing.
func TestLiveness_StallChecksNow(t *testing.T) {
	c, stub := checkInit(t, "r-st")
	c.proofCfg.LivenessInterval = time.Hour
	c.proofCfg.RecheckInterval = time.Hour
	// A stall about an earlier instance, read by nobody.
	stub.SignalStall()
	if err := SetRoute("r-st"); err != nil {
		t.Fatal(err)
	}
	if n := stub.ProofCount(); n != 1 {
		t.Fatalf("proofs after connect = %d, want 1", n)
	}
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 1 {
		t.Fatalf("a stall from before the connect checked the route (%d proofs)", n)
	}

	// Connected and carrying: a stall checks now.
	stub.SignalStall()
	if n := waitProofs(stub.ProofCount, 2, time.Second); n != 2 {
		t.Fatalf("proofs after a stall = %d, want 2", n)
	}

	// That check found the route carrying: the stall was a false one,
	// and the next stall right after it is held back (stallHold), so an
	// app that keeps a connection unanswered does not set a check a
	// minute going.
	stub.SignalStall()
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 2 {
		t.Fatalf("a stall right after a passing stall check checked the route (%d proofs, want 2)", n)
	}

	// The next check fails: the route is failed, and a stall does not
	// add to the failed route's own re-checks.
	stub.InjectProof(failedProof(errSYNTimeout, diagnostics.PhaseHandshake, false, true))
	c.kickLiveness()
	if n := waitProofs(stub.ProofCount, 3, time.Second); n != 3 {
		t.Fatalf("proofs after a kick = %d, want 3", n)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, _ := c.check.get(); st == RouteCheckFailed {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st, _ := c.check.get(); st != RouteCheckFailed {
		t.Fatalf("route_check = %q, want failed", st)
	}
	stub.SignalStall()
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 3 {
		t.Fatalf("a stall checked a failed route (%d proofs, want 3)", n)
	}

	// Disconnected: nothing is watched.
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	stub.DrainStalls()
	stub.SignalStall()
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 3 {
		t.Fatalf("a stall after the disconnect checked something (%d proofs)", n)
	}
}

// The hold after stall-started checks: it grows while they pass (never
// past LivenessInterval, never the same length twice), clears when one
// fails, and clears when the stalls stopped for longer than the
// interval.
func TestStallHold_BacksOffWhileStallsAreFalse(t *testing.T) {
	const interval = 3 * time.Minute
	var h stallHold
	now := time.Unix(1_000_000, 0)
	if !h.ready(now, false, interval) {
		t.Fatal("a fresh hold is not ready")
	}
	var prev time.Duration
	for i := 0; i < 6; i++ {
		h.after(now, true, false, interval, 0.25)
		wait := h.until.Sub(now)
		if wait < time.Duration(0.75*float64(engine.StallGap)) || wait > time.Duration(1.25*float64(interval)) {
			t.Fatalf("pass %d: hold %v outside [0.75 gap, 1.25 interval]", i, wait)
		}
		if h.ready(now.Add(wait-time.Second), false, interval) {
			t.Fatalf("pass %d: ready before the hold ended", i)
		}
		if h.backoff < prev {
			t.Fatalf("pass %d: back-off shrank %v -> %v", i, prev, h.backoff)
		}
		prev = h.backoff
		now = now.Add(wait)
		if !h.ready(now, false, interval) {
			t.Fatalf("pass %d: not ready once the hold ended", i)
		}
	}
	if h.backoff != interval {
		t.Fatalf("back-off %v, want capped at %v", h.backoff, interval)
	}
	// A stall-started check that fails: the signal was right.
	h.after(now, false, false, interval, 0.25)
	if h.backoff != 0 || !h.ready(now, false, interval) {
		t.Fatalf("a failed stall check left a hold: %+v", h)
	}
	// Stalls that stopped for longer than the interval start over.
	h.after(now, true, false, interval, 0.25)
	h.after(now, true, false, interval, 0.25)
	later := h.until.Add(interval + time.Second)
	if !h.ready(later, false, interval) || h.backoff != 0 {
		t.Fatalf("a quiet spell did not clear the back-off: %+v", h)
	}
}

// A passing check the timer started (review repair-D1): with no false
// stall seen yet it changes nothing (the next stall checks at once);
// once a back-off runs it holds the stalls back from that check for the
// back-off, so a steady false stall does not add a check right after
// each timer check. A failing one clears the hold.
func TestStallHold_ATimerCheckAlsoHolds(t *testing.T) {
	const interval = 3 * time.Minute
	now := time.Unix(2_000_000, 0)
	var h stallHold
	h.afterOther(now, true, interval, 0.25)
	if !h.ready(now.Add(time.Second), false, interval) || h.backoff != 0 {
		t.Fatalf("a timer check with no back-off held the stalls: %+v", h)
	}
	// False stalls up to the cap.
	for i := 0; i < 4; i++ {
		h.after(now, true, false, interval, 0)
	}
	if h.backoff != interval {
		t.Fatalf("back-off %v, want %v", h.backoff, interval)
	}
	// The hold ends; the timer's check passes a little later.
	now = h.until.Add(10 * time.Second)
	h.afterOther(now, true, interval, 0)
	if h.ready(now.Add(time.Minute), false, interval) {
		t.Fatal("a stall a minute after a passing timer check started a check")
	}
	if h.backoff != interval {
		t.Fatalf("a timer check changed the back-off: %v", h.backoff)
	}
	if !h.ready(now.Add(interval), false, interval) {
		t.Fatal("not ready once the back-off from the timer check ended")
	}
	// That stall came more than an interval after the last false
	// stall's hold ended: the false stalls have stopped, and the hold
	// is gone (wave 11).
	if h.backoff != 0 {
		t.Fatalf("the back-off outlived the false stalls: %v", h.backoff)
	}
	for i := 0; i < 4; i++ {
		h.after(now, true, false, interval, 0)
	}
	// A timer check never shortens a longer hold.
	h.after(now, true, false, interval, 0)
	long := h.until
	h.afterOther(now.Add(-time.Minute), true, interval, 0)
	if h.until != long {
		t.Fatalf("a timer check shortened the hold: %v -> %v", long, h.until)
	}
	// A failing check clears it.
	h.afterOther(now, false, interval, 0.25)
	if h.backoff != 0 || !h.ready(now, false, interval) {
		t.Fatalf("a failed timer check left a hold: %+v", h)
	}
}

// GIVEBACK-STALL-MISSED (wave 11): false stalls early in a session, then
// none, then a timer check passing every few minutes. Before wave 11
// each passing timer check renewed the hold, so it never ended and a
// relay that died later was only noticed by the timer. The renewals end
// one interval after the last false stall's hold.
func TestStallHold_TimerRenewalsEndWithTheFalseStalls(t *testing.T) {
	const interval = 3 * time.Minute
	now := time.Unix(3_000_000, 0)
	var h stallHold
	for i := 0; i < 4; i++ {
		h.after(now, true, false, interval, 0.25)
		now = h.until
	}
	if h.backoff != interval {
		t.Fatalf("back-off %v, want %v", h.backoff, interval)
	}
	last := h.stallUntil
	// Timer checks pass every 3 min for 15 min; no stall in between.
	for i := 0; i < 5; i++ {
		now = now.Add(interval)
		h.afterOther(now, true, interval, 0.25)
	}
	at := last.Add(interval + time.Second)
	if at.Before(now) {
		at = now.Add(time.Second)
	}
	if !h.ready(at, false, interval) {
		t.Fatalf("a stall 15 min after the last false one was held: %+v", h)
	}
	if h.backoff != 0 {
		t.Fatalf("the back-off outlived the false stalls: %v", h.backoff)
	}
	// And right after a passing timer check while false stalls still
	// come, the hold still holds (repair-D1 is kept).
	h.after(at, true, false, interval, 0)
	h.afterOther(at.Add(30*time.Second), true, interval, 0)
	if h.ready(at.Add(time.Minute), false, interval) {
		t.Fatal("a false stall right after a passing timer check was not held")
	}
}

// A fresh stall (no passing proof covers its silence) is checked
// through the hold of the false stalls; a fresh check that passes makes
// the next fresh one wait ~2x StallGap and does not grow the back-off.
// A failed fresh check clears everything.
func TestStallHold_FreshSkipsTheHold(t *testing.T) {
	const interval = 3 * time.Minute
	now := time.Unix(4_000_000, 0)
	var h stallHold
	for i := 0; i < 4; i++ {
		h.after(now, true, false, interval, 0)
	}
	h.afterOther(now, true, interval, 0)
	if h.ready(now.Add(time.Minute), false, interval) {
		t.Fatal("the hold of the false stalls is not on")
	}
	if !h.ready(now.Add(time.Minute), true, interval) {
		t.Fatal("a fresh stall was held by the false stalls' hold")
	}
	// A fresh check that passes.
	at := now.Add(time.Minute)
	backoff := h.backoff
	h.after(at, true, true, interval, 0.25)
	if h.backoff != backoff {
		t.Fatalf("a fresh check grew the back-off: %v -> %v", backoff, h.backoff)
	}
	wait := h.freshUntil.Sub(at)
	if wait < time.Duration(0.75*float64(stallFreshHold)) || wait > time.Duration(1.25*float64(stallFreshHold)) {
		t.Fatalf("fresh hold %v, want 2x StallGap ±25%%", wait)
	}
	if h.ready(at.Add(wait-time.Second), true, interval) {
		t.Fatal("a fresh stall right after a fresh check that passed was not held")
	}
	// A timer check does not extend the fresh hold.
	fu := h.freshUntil
	h.afterOther(at.Add(10*time.Second), true, interval, 0.25)
	if h.freshUntil != fu {
		t.Fatal("a timer check extended the fresh hold")
	}
	if !h.ready(fu, true, interval) {
		t.Fatal("a fresh stall not ready once its hold ended")
	}
	// A fresh check that fails clears everything.
	h.after(fu, false, true, interval, 0.25)
	if h != (stallHold{}) {
		t.Fatalf("a failed fresh check left a hold: %+v", h)
	}
}

// The loop: a fresh stall checks through the hold a false one set; a
// second fresh stall right after a passing fresh check is held; on a
// failed route a fresh stall checks nothing.
func TestLiveness_FreshStallChecksThroughTheHold(t *testing.T) {
	c, stub := checkInit(t, "r-fr")
	c.proofCfg.LivenessInterval = time.Hour
	c.proofCfg.RecheckInterval = time.Hour
	if err := SetRoute("r-fr"); err != nil {
		t.Fatal(err)
	}
	if n := stub.ProofCount(); n != 1 {
		t.Fatalf("proofs after connect = %d, want 1", n)
	}
	time.Sleep(150 * time.Millisecond) // the loop has started
	stub.SignalStall()
	if n := waitProofs(stub.ProofCount, 2, time.Second); n != 2 {
		t.Fatalf("proofs after a stall = %d, want 2", n)
	}
	stub.SignalStall()
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 2 {
		t.Fatalf("a false stall right after a passing stall check checked (%d proofs)", n)
	}
	// A fresh stall: through the hold.
	stub.SignalStallInfo(engine.Stall{Fresh: true})
	if n := waitProofs(stub.ProofCount, 3, time.Second); n != 3 {
		t.Fatalf("proofs after a fresh stall = %d, want 3", n)
	}
	stub.SignalStallInfo(engine.Stall{Fresh: true})
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 3 {
		t.Fatalf("a fresh stall right after a passing fresh check checked (%d proofs)", n)
	}
	// The route fails.
	stub.InjectProof(failedProof(errSYNTimeout, diagnostics.PhaseHandshake, false, true))
	c.kickLiveness()
	if n := waitProofs(stub.ProofCount, 4, time.Second); n != 4 {
		t.Fatalf("proofs after a kick = %d, want 4", n)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st, _ := c.check.get(); st == RouteCheckFailed {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st, _ := c.check.get(); st != RouteCheckFailed {
		t.Fatalf("route_check = %q, want failed", st)
	}
	stub.SignalStallInfo(engine.Stall{Fresh: true})
	time.Sleep(150 * time.Millisecond)
	if n := stub.ProofCount(); n != 4 {
		t.Fatalf("a fresh stall checked a failed route (%d proofs, want 4)", n)
	}
}
