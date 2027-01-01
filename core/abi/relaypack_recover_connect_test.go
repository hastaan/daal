package abi

import (
	"testing"

	"daal/core/refresh"
)

// The relay moved before the person pressed Connect: no route was ever
// up, so nothing is "lost". The press itself finds the new address.
func TestConnectRecover_FindsTheNewAddressOnAFreshConnect(t *testing.T) {
	r := newC0Rig(t)
	r.serveRotation()
	r.block(r.oldHost)
	res := r.connectAutoOrFail()
	if !res.Connected {
		t.Fatalf("a Connect on a moved relay: %+v", res)
	}
	if id, _ := r.c.activeRouteFromMemory(); r.hostOf(id) != fixtureRotatedServer {
		t.Fatalf("connected on %q, want the rotated address", r.hostOf(id))
	}
	for _, f := range r.fetchLog() {
		if f.routeActive || f.tunnelDialer || !f.window {
			t.Fatalf("a fetch outside the walk's rules: %+v", f)
		}
	}
	if refresh.RecoveryWindowOpen() || !refresh.TunnelRequired() {
		t.Fatal("connected, but the window is open or the guard is down")
	}
}

// Nothing new: the press ends with its own verdict, and pressing again at
// once does not walk again.
func TestConnectRecover_NothingNewKeepsTheVerdictAndTheFloor(t *testing.T) {
	r := newC0Rig(t)
	r.block(r.oldHost)
	guard := refresh.TunnelRequired()
	res := r.connectAutoOrFail()
	if res.Connected || res.Verdict == "" || res.Verdict == AutoVerdictLookingForAddress {
		t.Fatalf("res = %+v", res)
	}
	if a := autoBlock(t); a["state"] != AutoStateFailed || a["verdict"] != res.Verdict {
		t.Fatalf("auto = %v, want failed with %q", a, res.Verdict)
	}
	if recoveryBlock(t)["state"] != RecoverUnreachable {
		t.Fatalf("relay_recovery = %v", recoveryBlock(t))
	}
	if refresh.RecoveryWindowOpen() || refresh.TunnelRequired() != guard {
		t.Fatal("the walk left the guard or the window changed")
	}
	walked := len(r.fetchLog())
	if walked == 0 {
		t.Fatal("no walk")
	}
	r.connectAutoOrFail()
	if n := len(r.fetchLog()); n != walked {
		t.Fatalf("a second press walked again: %d more fetches", n-walked)
	}
}

// A disconnect during the walk ends it, and the press says cancelled.
func TestConnectRecover_ADisconnectCutsItOff(t *testing.T) {
	r := newC0Rig(t)
	r.serveRotation()
	r.block(r.oldHost)
	r.mu.Lock()
	r.gate = make(chan struct{})
	r.mu.Unlock()
	done := make(chan AutoResult, 1)
	go func() { done <- r.connectAutoOrFail() }()
	waitFor(t, "the walk", func() bool { return len(r.fetchLog()) > 0 })
	if a := autoBlock(t); a["state"] != AutoStateTrying || a["verdict"] != AutoVerdictLookingForAddress {
		t.Fatalf("auto during the walk = %v", a)
	}
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.Connected || res.Verdict != AutoVerdictCancelled {
		t.Fatalf("res = %+v", res)
	}
	if refresh.RecoveryWindowOpen() || refresh.TunnelRequired() {
		t.Fatal("disconnected, but the window is open or the guard is up")
	}
}

func TestConnectRecover_NotInLifelineStrict(t *testing.T) {
	r := newC0Rig(t)
	r.serveRotation()
	r.block(r.oldHost)
	if err := SetMode("lifeline-strict"); err != nil {
		t.Fatal(err)
	}
	r.connectAutoOrFail()
	if n := len(r.fetchLog()); n != 0 {
		t.Fatalf("%d fetches in lifeline-strict", n)
	}
}
