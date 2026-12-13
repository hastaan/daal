package abi

import (
	"encoding/json"
	"strings"
	"testing"

	"daal/core/diagnostics"
	"daal/core/netmem"
)

// Wave 11, STANDBY-AFTER-DIRECT (walk 2026-12-13, RT-W10): the relay's
// address was given back, every direct route of the file shares it, and
// the fall-over pass spent 5 s on each of the two other routes to that
// dead address before r1's standby carried in 310 ms. When the address
// did not answer, the standby now goes before the next direct route to
// that same address.

// Two more Reality routes of the same relay, at the same address on
// other ports (their own keys).
const (
	sbSameHostREALITY  = `{"type":"vless","server":"198.51.100.10","server_port":8443,"uuid":"u","tls":{"enabled":true,"server_name":"cover.example","reality":{"enabled":true,"public_key":"pk3","short_id":"ab"}}}`
	sbSameHostREALITY2 = `{"type":"vless","server":"198.51.100.10","server_port":2053,"uuid":"u","tls":{"enabled":true,"server_name":"cover.example","reality":{"enabled":true,"public_key":"pk4","short_id":"ab"}}}`
)

// sameHostRig: three routes of one file at one address, each with the
// given standby; connected on that address. Returns the route that
// carried.
func sameHostRig(t *testing.T, standby string) (*standbyRig, string) {
	t.Helper()
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbSameHostREALITY},
		{"r3", "vless-reality", sbSameHostREALITY2},
	})
	fastRecheck(rig.c)
	for _, id := range []string{"r1", "r2", "r3"} {
		packRoute(t, rig.c, id, "p1")
		putStandby(t, rig.c, id, standby)
	}
	rig.mu.Lock()
	rig.alive[sbPrimaryAddr] = true
	rig.mu.Unlock()
	res := rig.connectAuto()
	if !res.Connected || res.Variant != "" {
		t.Fatalf("premise: connected on the relay's own address: %+v", res)
	}
	return rig, res.RouteID
}

func triedBlock(t *testing.T) []string {
	t.Helper()
	raw, _ := autoBlock(t)["tried"].([]any)
	out := []string{}
	for _, x := range raw {
		m, _ := x.(map[string]any)
		v, _ := m["variant"].(string)
		r, _ := m["route_id"].(string)
		res, _ := m["result"].(string)
		out = append(out, r+"/"+v+"/"+res)
	}
	return out
}

func (r *standbyRig) startedSince(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.started[n:]...)
}

func (r *standbyRig) startedLen() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.started)
}

// The walk's pass: the connected route's address stops answering a
// connect, the other routes go to that same address, and the standby
// is open: it is the fall-over's first try, and no other route is
// dialled at the dead address.
func TestStandby_LostOnADeadSharedAddressTriesTheStandbyFirst(t *testing.T) {
	rig, up := sameHostRig(t, sbOpen)
	logs := logTap(t)
	mark := rig.startedLen()
	rig.mu.Lock()
	rig.alive = map[string]bool{sbAddr: true}
	rig.mu.Unlock()
	rig.c.kickLiveness()
	waitFor(t, "the engine to be connected at the standby", func() bool {
		a := autoBlock(t)
		st, _ := rig.c.check.get()
		return a["state"] == AutoStateConnected && a["variant"] == variantStandbyWord && st == RouteCheckOK
	})
	if got := triedBlock(t); !eq(got, []string{up + "//not_carrying", up + "/a:standby/carried"}) {
		t.Fatalf("tried %v (started %v)", got, rig.startedSince(mark))
	}
	after := rig.startedSince(mark)
	sawStandby := false
	for _, s := range after {
		if strings.HasSuffix(s, "@"+sbPrimaryAddr) && !strings.HasPrefix(s, up+"@") {
			t.Fatalf("another route was dialled at the dead address: %v", after)
		}
		if s == up+"@"+sbAddr {
			sawStandby = true
		}
	}
	if !sawStandby {
		t.Fatalf("the standby was not dialled: %v", after)
	}
	if !strings.Contains(logs(), "standby at=before_direct") {
		t.Fatal("the early standby is not in the log")
	}
}

// A person's Connect with the relay's address dead: the standby of the
// first route that met the silence goes before the next route to that
// address (the first try may be a raced pair; never all three).
func TestStandby_PersonPassPutsTheStandbyBeforeTheSameAddress(t *testing.T) {
	rig := newStandbyRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbSameHostREALITY},
		{"r3", "vless-reality", sbSameHostREALITY2},
	})
	for _, id := range []string{"r1", "r2", "r3"} {
		packRoute(t, rig.c, id, "p1")
		putStandby(t, rig.c, id, sbOpen)
	}
	rig.alive[sbAddr] = true
	res := rig.connectAuto()
	if !res.Connected || res.Variant != variantStandbyWord {
		t.Fatalf("got %+v", res)
	}
	got := variants(res.Tried)
	plain := 0
	for _, e := range got[:len(got)-1] {
		if strings.HasSuffix(e, "//not_carrying") {
			plain++
		}
	}
	if plain >= 3 || !strings.HasSuffix(got[len(got)-1], "/a:standby/carried") {
		t.Fatalf("every direct route to the dead address went before the standby: %v", got)
	}
}

// A sealed standby with no key is never dialled: the pass is as before
// (the other routes are tried, nothing moves to the standby).
func TestStandby_LostOnADeadSharedAddressWithASealedStandbyIsUnchanged(t *testing.T) {
	rig, up := sameHostRig(t, sbSealed)
	logs := logTap(t)
	mark := rig.startedLen()
	rig.mu.Lock()
	rig.alive = map[string]bool{sbAddr: true}
	rig.mu.Unlock()
	rig.c.kickLiveness()
	waitFor(t, "the fall-over pass to try the other routes and end", func() bool {
		a := autoBlock(t)
		if a["state"] == AutoStateTrying {
			return false
		}
		n := 0
		for _, e := range triedBlock(t) {
			if !strings.HasPrefix(e, up+"/") && strings.HasSuffix(e, "/not_carrying") {
				n++
			}
		}
		return n == 2
	})
	for _, e := range triedBlock(t) {
		if strings.Contains(e, "/a:standby/") {
			t.Fatalf("a sealed standby was tried: %v", triedBlock(t))
		}
	}
	for _, s := range rig.startedSince(mark) {
		if strings.HasSuffix(s, "@"+sbAddr) {
			t.Fatalf("the sealed standby was dialled: %v", rig.startedSince(mark))
		}
	}
	if strings.Contains(logs(), "at=before_direct") {
		t.Fatal("an early standby was filed for a sealed standby")
	}
}

// ladderMerge's order, on its own: an early standby goes right before
// the first direct route to its address (routes to other addresses that
// rank above stay ahead), never before `front`; with no route to its
// address left, before the first CDN-fronted one; a standby filed after
// the direct routes (standbyQ) stays there.
func TestStandby_LadderMergePutsAnEarlyStandbyBeforeTheSameAddress(t *testing.T) {
	rig := newAutoRig(t, nil)
	c := rig.c
	c.mu.Lock()
	gen := c.auto.gen + 1000 // not the running pass: the `auto` block is left alone
	c.mu.Unlock()
	sb := autoCandidate{routeID: "r1", relayHost: "A", variant: routeVariant{standby: true}}
	b1 := autoCandidate{routeID: "b1", relayHost: "B"}
	r2 := autoCandidate{routeID: "r2", relayHost: "A"}
	r3 := autoCandidate{routeID: "r3", relayHost: "A"}
	cdn := autoCandidate{routeID: "cdn", relayHost: "A", cdn: true}
	ids := func(q []autoCandidate) []string {
		out := []string{}
		for _, cd := range q {
			out = append(out, cd.routeID)
		}
		return out
	}
	merge := func(early, late, front, queue []autoCandidate) []string {
		p := &autoPass{c: c, gen: gen}
		l := p.ladderState()
		l.standbyEarly, l.standbyQ = early, late
		c.mu.Lock()
		defer c.mu.Unlock()
		out := p.ladderMerge(front, queue)
		if l.standbyEarly != nil || l.standbyQ != nil {
			t.Fatal("ladderMerge left standbys waiting")
		}
		if p.ladderExtra() != len(early)+len(late)+len(front) {
			t.Fatalf("counted %d added tries", p.ladderExtra())
		}
		return ids(out)
	}
	one := []autoCandidate{sb}
	if got := merge(one, nil, nil, []autoCandidate{b1, r3, r2, cdn}); !eq(got, []string{"b1", "r1", "r3", "r2", "cdn"}) {
		t.Fatalf("early: %v", got)
	}
	if got := merge(one, nil, []autoCandidate{{routeID: "f", relayHost: "A"}}, []autoCandidate{r3, r2}); !eq(got, []string{"f", "r1", "r3", "r2"}) {
		t.Fatalf("with a front: %v", got)
	}
	if got := merge(one, nil, nil, []autoCandidate{b1, cdn}); !eq(got, []string{"b1", "r1", "cdn"}) {
		t.Fatalf("no direct route to its address left: %v", got)
	}
	if got := merge(one, nil, nil, []autoCandidate{b1}); !eq(got, []string{"b1", "r1"}) {
		t.Fatalf("nothing after it: %v", got)
	}
	if got := merge(nil, one, nil, []autoCandidate{b1, r3, r2, cdn}); !eq(got, []string{"b1", "r3", "r2", "r1", "cdn"}) {
		t.Fatalf("filed after the direct routes: %v", got)
	}
}

// The early place needs a silent address: a TCP connect timeout or
// relaySilent goes early; anything else (address_blocked) stays after
// the direct routes. And it is never for a UDP or CDN-fronted attempt.
func TestStandby_QueueStandbyNeedsASilentAddress(t *testing.T) {
	p := &autoPass{}
	l := p.ladderState()
	p.queueStandby(autoCandidate{routeID: "a", relayHost: "A"}, true)
	p.queueStandby(autoCandidate{routeID: "b", relayHost: "A"}, false)
	p.queueStandby(autoCandidate{routeID: "c", relayHost: "A", udp: true}, true)
	p.queueStandby(autoCandidate{routeID: "d", relayHost: "A", cdn: true}, true)
	p.queueStandby(autoCandidate{routeID: "e"}, true)
	early, late := []string{}, []string{}
	for _, cd := range l.standbyEarly {
		early = append(early, cd.routeID)
	}
	for _, cd := range l.standbyQ {
		late = append(late, cd.routeID)
	}
	if !eq(early, []string{"a"}) || !eq(late, []string{"b", "c", "d", "e"}) {
		t.Fatalf("early %v, late %v", early, late)
	}
}

// Never a standby for a UDP way (the stated rule; only the pinned path
// enforced it): neither for the fall-over's lost route nor in the pass.
func TestStandby_UDPWayGetsNoStandby(t *testing.T) {
	hy := `{"type":"hysteria2","server":"198.51.100.10","server_port":443,"tls":{"enabled":true,"server_name":"own.example","certificate_public_key_sha256":["` + testPin + `"]}}`
	rig := newAutoRig(t, [][3]string{{"h1", "hysteria2", hy}})
	c := rig.c
	packRoute(t, c, "h1", "p1")
	putStandby(t, c, "h1", sbOpen)
	c.mu.Lock()
	defer c.mu.Unlock()
	if lr, ok := c.ladderRouteByID("h1"); !ok || lr.standby == "" {
		t.Fatalf("premise: the UDP route holds a standby: %+v %v", lr.standby, ok)
	}
	if c.ladderLostStandbyWantedLocked(autoLost{routeID: "h1", family: "hysteria2", cat: diagnostics.TCPConnectTimeout}) {
		t.Fatal("a UDP way's standby was wanted for the fall-over")
	}
	p := &autoPass{c: c, gen: c.auto.gen + 1000}
	base, ok := c.ladderBaseCandidateLocked("h1")
	if !ok || !base.udp {
		t.Fatalf("premise: a UDP candidate: %+v", base)
	}
	rl := p.routeLadderOf(base)
	o := autoObs{result: AutoResultNotCarrying, category: diagnostics.TCPConnectTimeout, host: base.relayHost}
	if _, ok := p.ladderStandby(rl, o, true); ok {
		t.Fatal("a UDP way got a standby attempt")
	}
}

// ---- the way's history after forget=endpoint_changed -------------------

// The walk's WebSocket row: the way failed at the relay's address, the
// person's code opened the sealed standby (its records about variants
// were dropped: forget=endpoint_changed), and "Use only this way"
// carried on the standby. Its row counts that carry beside the failure
// its own record keeps, and has a score.
func TestRouteMeasured_StandbyCarryAfterEndpointChangedCounts(t *testing.T) {
	rig := newPinRig(t, [][3]string{
		{"r1", "vless-reality", sbPrimaryREALITY},
		{"r2", "vless-reality", sbSameHostREALITY},
	})
	c := rig.c
	for _, id := range []string{"r1", "r2"} {
		packRoute(t, c, id, "p1")
		putStandby(t, c, id, sbSealed)
	}
	rig.setAlive(sbAddr, true)
	logs := logTap(t)
	// The outage pass before the code: r2's connect timed out at the
	// relay's address, and its variant records were bound to the
	// sealed standby (no address).
	c.mu.Lock()
	c.rememberRoute("r2", false, diagnostics.TCPConnectTimeout)
	c.ladderRebindLocked("r2")
	c.mu.Unlock()
	if got := standbyKeyCall(t, "p1", sbKeyText); got.Outcome != StandbyKeyAccepted {
		t.Fatalf("key: %+v", got)
	}
	if err := SetRoute("r2"); err != nil {
		t.Fatalf("SetRoute: %v (started %v)", err, rig.starts())
	}
	if !rig.c.variantInUse("r2").standby {
		t.Fatalf("premise: r2 carried on its standby (started %v)", rig.starts())
	}
	if !strings.Contains(logs(), "forget=endpoint_changed") {
		t.Fatal("premise: the key rebinds the route's variant records")
	}
	body, err := AvailableRoutes()
	if err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Routes []struct {
			RouteID   string           `json:"route_id"`
			HealthPct *float64         `json:"health_pct"`
			Measured  *netmem.Measured `json:"measured"`
		} `json:"routes"`
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	found := false
	for _, r := range listed.Routes {
		if r.RouteID != "r2" {
			continue
		}
		found = true
		m := r.Measured
		if m == nil || m.Carried != 1 || m.Failed < 1 {
			t.Fatalf("r2's tries: %+v", m)
		}
		if m.Grade == netmem.GradeFailing || m.Grade == netmem.GradeUnknown || m.LastFailed {
			t.Fatalf("r2 just carried: %+v", m)
		}
		if r.HealthPct == nil {
			t.Fatal("r2 just carried and has no score")
		}
	}
	if !found {
		t.Fatalf("r2 not listed: %s", body)
	}
}

// Tries are counted over every record of the route on this network:
// one failure on its own record, one carry on its standby's.
func TestRouteMeasured_TriesCountEveryRecord(t *testing.T) {
	v := netmem.VariantKey("r1", "a:standby")
	mem := map[string]netmem.RouteMemory{
		"r1": {FailedSeq: 5, Failed: 1, FailStreak: 1},
		v:    {CarriedSeq: 6, Carried: 1, Samples: 1, SetupMs: 300, Speed: "good"},
	}
	got := routeMeasured(mem, "r1")
	if got.Carried != 1 || got.Failed != 1 || got.Grade != netmem.GradeGood || got.LastFailed {
		t.Fatalf("one failure, then a standby carry: %+v", got)
	}
	// A hello variant that failed twice after a plain carry: three tries.
	mem = map[string]netmem.RouteMemory{
		"r1":                           {CarriedSeq: 2, Carried: 1, Speed: "good", Samples: 1},
		netmem.VariantKey("r1", "d:x"): {FailedSeq: 4, Failed: 2, FailStreak: 2},
	}
	if got := routeMeasured(mem, "r1"); got.Carried != 1 || got.Failed != 2 {
		t.Fatalf("counts over two records: %+v", got)
	}
	// Nothing recorded: nothing counted.
	if got := routeMeasured(map[string]netmem.RouteMemory{}, "r1"); got.Carried != 0 || got.Failed != 0 || got.Grade != netmem.GradeUnknown {
		t.Fatalf("no history: %+v", got)
	}
}
