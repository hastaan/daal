package abi

import (
	"strings"
	"testing"
	"time"
)

// Two routes at one address carry and go silent one after the other: the
// next pass goes to the other address first, although the third route at
// the first address is before it in the order.
func TestAddressLast_TwoSilencesMoveTheEngineToAnotherAddress(t *testing.T) {
	routes := append(append([][3]string{}, autoFourRoutes[:3]...),
		[3]string{"r9", "websocket-tls", `{"type":"vless","server":"relay-b.example","server_port":443,"tls":{"enabled":true,"server_name":"b.example"}}`})
	rig := newAutoRig(t, routes)
	fastRecheck(rig.c)
	first := rig.connectAuto()
	if !first.Connected || first.RouteID == "r9" {
		t.Fatalf("premise: got %+v", first)
	}
	on := func(what string, ok func(id string) bool) string {
		t.Helper()
		var id string
		waitFor(t, what, func() bool {
			id, _ = rig.c.activeRouteFromMemory()
			st, _ := rig.c.check.get()
			as, _ := rig.c.auto.snapshot()
			return ok(id) && st == RouteCheckOK && as == AutoStateConnected
		})
		return id
	}
	rig.fail(first.RouteID, deadSYN())
	rig.c.kickLiveness()
	second := on("a second route", func(id string) bool { return id != first.RouteID })
	if second == "r9" {
		t.Fatal("premise: one silence was enough to leave the address")
	}
	// The first route would carry its check again: the check is small.
	rig.carry(first.RouteID)
	rig.fail(second, deadSYN())
	before := len(rig.provedRoutes())
	rig.c.kickLiveness()
	on("the other address", func(id string) bool { return id == "r9" })
	for _, id := range rig.provedRoutes()[before:] {
		if id != second && id != "r9" {
			t.Fatalf("%s was tried before the other address: %v", id, rig.provedRoutes()[before:])
		}
	}
}

func TestAddressAside_WindowNetworkAndExpiry(t *testing.T) {
	rig := newAutoRig(t, autoFourRoutes)
	c := rig.c
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) { clockOverride.Store(t0.Add(d).Unix()) }
	defer clockOverride.Store(0)
	c.mu.Lock()
	defer c.mu.Unlock()
	const host = "relay-a.example"
	check := func(what string, want bool) {
		t.Helper()
		if got := c.addressAsideLocked(host); got != want {
			t.Fatalf("%s: aside = %v", what, got)
		}
	}
	at(0)
	c.noteAddressLossLocked("r1")
	check("one loss", false)
	c.noteAddressLossLocked("r4")
	check("a UDP route is not counted", false)
	c.auto.fallPasses = 1
	c.noteAddressLossLocked("r1")
	check("the same outage is not counted twice", false)
	c.auto.fallPasses = 0
	at(addressLossWindow + time.Minute)
	c.noteAddressLossLocked("r2")
	check("two losses far apart", false)
	at(addressLossWindow + 2*time.Minute)
	c.noteAddressLossLocked("r3")
	check("two losses close together", true)
	if c.addressAsideLocked("relay-b.example") {
		t.Fatal("another address is aside")
	}
	c.auto.addressLost[len(c.auto.addressLost)-1].net = "another network"
	check("a loss on another network", false)
	c.auto.addressLost[len(c.auto.addressLost)-1].net = activeNetworkID()
	at(addressLossWindow + 2*time.Minute + addressAsideFor)
	check("after a while", false)
	for i := 0; i < 3*addressLossMax; i++ {
		c.noteAddressLossLocked("r1")
	}
	if n := len(c.auto.addressLost); n != addressLossMax {
		t.Fatalf("%d losses kept", n)
	}
}

func TestAddressLast_OrderOnly(t *testing.T) {
	cands := []autoCandidate{
		{routeID: "a1", relayHost: "A", why: AutoWhyCarriedHere},
		{routeID: "a2", relayHost: "A"},
		{routeID: "b", relayHost: "B"},
		{routeID: "s", relayHost: "A", variant: routeVariant{standby: true}},
		{routeID: "c", relayHost: "A", cdn: true},
		{routeID: "n"},
		{routeID: "a3", relayHost: "A"},
	}
	order := func(aside string) string {
		var ids []string
		for _, cd := range addressLast(cands, func(h string) bool { return h == aside }) {
			ids = append(ids, cd.routeID)
		}
		return strings.Join(ids, ",")
	}
	if got := order("A"); got != "b,s,c,n,a1,a2,a3" {
		t.Fatalf("order %s", got)
	}
	if got := order("-"); got != "a1,a2,b,s,c,n,a3" {
		t.Fatalf("order changed with nothing aside: %s", got)
	}
}
