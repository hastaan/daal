package mgmt

// F19-SWAP-OVER-BUDGET and HEALTH-SLOW-DEAD (relay-v1.7.1 walk): with
// the in-use address dead, an address change ran over its 15 s budget
// (two firewall windows, each spending a whole handshake timeout alone
// on the dead address and then a whole fresh attempt) and "Check now"
// took minutes. These tests hold the time down with a dead in-use
// address that accepts a connection and never answers the handshake (a
// dropped SYN looks the same to the caller: a timeout), at the real
// locateTimeout, and keep the safety properties around it.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// deadAddress accepts on ip:port and never says a word: every handshake
// times out. Connections are held until the test ends.
func deadAddress(t *testing.T, ip string, port int) *atomic.Int32 {
	t.Helper()
	l := listenOn(t, ip, port)
	var n atomic.Int32
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			n.Add(1)
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
	return &n
}

// addressFlowBox serves /health, /bind-address and /unbind-address.
func addressFlowBox(t *testing.T, pub ed25519.PublicKey, binds, unbinds *atomic.Int32) http.Handler {
	return bindingBox(t, pub, map[string]http.HandlerFunc{
		"/bind-address": func(w http.ResponseWriter, r *http.Request) {
			binds.Add(1)
			var req bindAddressReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(BindAddressResp{IP: req.IP, Persisted: true})
		},
		"/unbind-address": func(w http.ResponseWriter, r *http.Request) {
			unbinds.Add(1)
			var req bindAddressReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(UnbindAddressResp{IP: req.IP, WasBound: true, Removed: true, PersistenceRemoved: true})
		},
	})
}

// THE WALK, AT THE REAL TIMEOUTS. In-use address dead, the server's own
// address alive: the address change's whole management side — probe,
// bind, the undo's unbind — runs in ONE firewall window and spends about
// 0.6 of one handshake timeout on the dead address, not two whole
// timeouts per window. Before the fix this was over 20 s (two windows of
// 5 s alone + 5 s fresh); the L3 budget is 15 s for everything.
func TestAddressFlow_DeadInUseAddressOneWindowInsideTheBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time: about 3 s")
	}
	if locateTimeout != 5*time.Second {
		t.Fatalf("locateTimeout = %v: this test is about the shipped value", locateTimeout)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var binds, unbinds atomic.Int32
	srv := startAddrBox(t, "127.0.0.1", port, addressFlowBox(t, pub, &binds, &unbinds), nil)
	dead := deadAddress(t, "127.0.0.2", port)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	rec.FloatingIPID = "77"
	prior := append(net.IP(nil), rec.PublicIP...)
	prov := &stubProvider{}

	start := time.Now()
	var route net.IP
	err := WithAddressFlow(context.Background(), prov, rec, "1.2.3.4", func(f *AddressFlow) error {
		caps, err := f.Capabilities(context.Background())
		if err != nil || !caps.Has(CapBindAddress) {
			t.Fatalf("capabilities: %v %+v", err, caps)
		}
		// The provider attach rewrites the caller's record; the session
		// keeps the address it located on.
		rec.PublicIP = net.ParseIP("203.0.113.5")
		if _, err := f.Bind(context.Background(), priv, prior, rec.PublicIP); err != nil {
			t.Fatalf("bind: %v", err)
		}
		if _, err := f.Unbind(context.Background(), priv, prior, rec.PublicIP); err != nil {
			t.Fatalf("unbind: %v", err)
		}
		route = f.Route()
		return nil
	})
	el := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	assertWindowBalanced(t, prov, 1)
	if route.String() != "127.0.0.1" {
		t.Fatalf("route = %v, want the server's own address", route)
	}
	if binds.Load() != 1 || unbinds.Load() != 1 {
		t.Fatalf("binds=%d unbinds=%d, want each sent once", binds.Load(), unbinds.Load())
	}
	if dead.Load() == 0 {
		t.Fatal("the dead in-use address was never tried (the test would prove nothing)")
	}
	if srv.requests.Load() < 3 {
		t.Fatalf("server address served %d requests", srv.requests.Load())
	}
	// Head start (1.5 s) + an answer + one fresh attempt (1.5 s), plus
	// slack for a loaded machine. Two old-style windows: >= 20 s.
	if el > 4500*time.Millisecond {
		t.Fatalf("the address flow took %v with the in-use address dead", el)
	}
}

// A live in-use address answers inside its head start: nothing else is
// contacted (the standby stays unlinked), and the call goes over it.
func TestAddressFlow_LiveInUseAddressAloneIsEnough(t *testing.T) {
	quickLocate(t, noData)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var b, u atomic.Int32
	inUse := startAddrBox(t, "127.0.0.2", port, addressFlowBox(t, pub, &b, &u), nil)
	srv := startAddrBox(t, "127.0.0.1", port, addressFlowBox(t, pub, &b, &u), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	rec.Standby = &provider.StandbyAddress{FloatingIPID: "9", IP: net.ParseIP("127.0.0.1")}
	prov := &stubProvider{}
	err := WithAddressFlow(context.Background(), prov, rec, "1.2.3.4", func(f *AddressFlow) error {
		if got := f.Route().String(); got != "127.0.0.2" {
			t.Fatalf("route = %s, want the in-use address", got)
		}
		_, err := f.Capabilities(context.Background())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if srv.conns.Load() != 0 {
		t.Fatalf("another address got %d connections while the in-use one answered", srv.conns.Load())
	}
	if inUse.requests.Load() != 1 {
		t.Fatalf("in-use requests = %d", inUse.requests.Load())
	}
	assertWindowBalanced(t, prov, 1)
}

// The firewall rule applies late, after the in-use address's first
// attempt went out (its SYN was dropped). The server's address answers
// first; the in-use address's fresh attempt, sent once the rule is
// proven, still wins: a live in-use address is not passed over in an
// address flow either.
func TestAddressFlow_LateRuleStillPrefersALiveInUseAddress(t *testing.T) {
	oldT := locateTimeout
	locateTimeout = time.Second
	t.Cleanup(func() { locateTimeout = oldT })
	rec := addrRec(testPin(t), 40000, "203.0.113.1", "203.0.113.3")
	start := time.Now()
	at := start.Add(250 * time.Millisecond) // one rule for every address
	l := &lateRule{at: map[string]time.Time{"203.0.113.1": at, "203.0.113.3": at}, hits: map[string]int{}}
	c := lateClient(t, rec, l)
	if err := c.locate(context.Background(), &stubProvider{}, rec, addressFlowReach); err != nil {
		t.Fatal(err)
	}
	if got := c.Route().String(); got != "203.0.113.1" {
		t.Fatalf("route = %s, want the in-use address", got)
	}
	if l.hits["203.0.113.1"] < 2 {
		t.Fatalf("hits = %v, want a fresh attempt on the in-use address", l.hits)
	}
	if el := time.Since(start); el > 900*time.Millisecond {
		t.Fatalf("took %v", el)
	}
}

// A wrong certificate on the in-use address is never given a token, and
// does not hold the flow: the others start at once.
func TestAddressFlow_WrongServerOnTheInUseAddress(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var b, u atomic.Int32
	impostor := startAddrBox(t, "127.0.0.2", port, addressFlowBox(t, pub, &b, &u), otherCert(t))
	startAddrBox(t, "127.0.0.1", port, addressFlowBox(t, pub, &b, &u), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	start := time.Now()
	err := WithAddressFlow(context.Background(), prov, rec, "1.2.3.4", func(f *AddressFlow) error {
		_, err := f.Bind(context.Background(), priv, net.ParseIP("127.0.0.2"), net.ParseIP("203.0.113.5"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if impostor.requests.Load() != 0 {
		t.Fatalf("the impostor got %d requests", impostor.requests.Load())
	}
	if b.Load() != 1 {
		t.Fatalf("binds = %d", b.Load())
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("a refusing in-use address held the flow for %v", el)
	}
	assertWindowBalanced(t, prov, 1)
}

// Never over the address being brought up or removed, even when the
// locate found it answering (an address already attached and bound).
func TestAddressFlow_NeverDeliversOverTheTarget(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var b, u atomic.Int32
	startAddrBox(t, "127.0.0.2", port, addressFlowBox(t, pub, &b, &u), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	err := WithAddressFlow(context.Background(), prov, rec, "1.2.3.4", func(f *AddressFlow) error {
		if _, err := f.Bind(context.Background(), priv, net.ParseIP("127.0.0.2"), net.ParseIP("127.0.0.2")); err == nil {
			t.Fatal("bind delivered over the address it brings up")
		}
		if _, err := f.Unbind(context.Background(), priv, net.ParseIP("127.0.0.2"), net.ParseIP("127.0.0.2")); err == nil {
			t.Fatal("unbind delivered over the address it removes")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if b.Load() != 0 || u.Load() != 0 {
		t.Fatalf("binds=%d unbinds=%d", b.Load(), u.Load())
	}
	assertWindowBalanced(t, prov, 1)
}

// Nothing answers: the flow never runs, the window still closes, and
// the error is typed.
func TestAddressFlow_UnreachableNeverRunsTheFlow(t *testing.T) {
	quickLocate(t, noData)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	ran := false
	err := WithAddressFlow(context.Background(), prov, rec, "1.2.3.4", func(*AddressFlow) error {
		ran = true
		return nil
	})
	if !errors.Is(err, ErrRelayUnreachable) || ran {
		t.Fatalf("err=%v ran=%v", err, ran)
	}
	assertWindowBalanced(t, prov, 1)
}

// HEALTH-SLOW-DEAD, at the real timeouts the app passes (8 s). The
// in-use address is dead, the server's answers: the management leg
// settles one fresh attempt after the server answered, with the data
// ports probed meanwhile, not after. Before: the whole 8 s window on
// the dead address, then 3 s more for its data port.
func TestHealth_DeadInUseAddressSettlesQuickly(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time: about 5 s")
	}
	oldP := probeData
	probeData = func(ctx context.Context, ip net.IP) error {
		if ip.String() == "127.0.0.2" {
			select {
			case <-time.After(dataProbeTimeout):
			case <-ctx.Done():
			}
			return errors.New("i/o timeout")
		}
		return nil
	}
	t.Cleanup(func() { probeData = oldP })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	startAddrBox(t, "127.0.0.1", port, b.mux(pub), nil)
	deadAddress(t, "127.0.0.2", port)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	start := time.Now()
	h := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", 8*time.Second, true)
	el := time.Since(start)
	if h.State != MgmtAnswers || h.AnsweredOn != "127.0.0.1" {
		t.Fatalf("health = %+v", h)
	}
	got := map[string]AddressState{}
	for _, a := range h.Addresses {
		got[a.IP] = a
	}
	if a := got["127.0.0.2"]; a.Mgmt != AddrNoAnswer || a.Data != AddrNoAnswer || a.Role != RoleInUse {
		t.Fatalf("in-use = %+v", a)
	}
	if a := got["127.0.0.1"]; a.Mgmt != AddrAnswers || a.Data != AddrAnswers {
		t.Fatalf("server = %+v", a)
	}
	assertWindowBalanced(t, prov, 1)
	if el > 6500*time.Millisecond {
		t.Fatalf("health took %v with the in-use address dead", el)
	}
}

// A health check with every address alive is not slowed by any of this.
func TestHealth_AllAliveIsQuick(t *testing.T) {
	oldP := probeData
	probeData = func(context.Context, net.IP) error { return nil }
	t.Cleanup(func() { probeData = oldP })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	startAddrBox(t, "127.0.0.1", port, b.mux(pub), nil)
	startAddrBox(t, "127.0.0.2", port, b.mux(pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	start := time.Now()
	h := HealthWithFWOpts(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", 8*time.Second, false)
	if h.State != MgmtAnswers || h.AnsweredOn != "127.0.0.2" {
		t.Fatalf("health = %+v", h)
	}
	for _, a := range h.Addresses {
		if a.Mgmt != AddrAnswers || a.Data != AddrAnswers {
			t.Fatalf("address %+v", a)
		}
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("took %v", el)
	}
}

// A one-address check of the standby (standby add's STEP 3 hands a
// record naming only the standby) must not fall back to an address the
// provider lists: then the pin "over the standby" would be proved over
// another address. With the floating-IP id still on the record it did
// (needsLookup); the CLI clears it, and then nothing else is dialled.
func TestCapabilitiesForAddressFlow_StandbyOnlyRecordDoesNotFallBack(t *testing.T) {
	quickLocate(t, noData)
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var b, u atomic.Int32
	srv := startAddrBox(t, "127.0.0.1", port, addressFlowBox(t, pub, &b, &u), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "") // the standby, dead
	prov := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.1")}}
	if _, err := CapabilitiesForAddressFlowWithFW(context.Background(), prov, rec, "1.2.3.4"); err == nil {
		t.Fatal("a dead standby passed its own check")
	}
	if srv.conns.Load() != 0 || prov.calls != 0 {
		t.Fatalf("fell back: server conns=%d provider lookups=%d", srv.conns.Load(), prov.calls)
	}
}

// A health check of a live one-address record asks the provider
// nothing and dials no address the record does not name: the provider
// is asked only when the in-use address gave no answer in its head
// start (review of wave 8: every automatic check had made two provider
// calls and dialled every attached address). Both shapes: on the
// server's own address, and a pre-wave-7 floating-IP record.
func TestHealth_LiveOneAddressRecordDoesNotAskTheProvider(t *testing.T) {
	quickLocate(t, func(net.IP) error { return nil })
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	startAddrBox(t, "127.0.0.2", port, b.mux(pub), nil)
	other := startAddrBox(t, "127.0.0.3", port, b.mux(pub), nil)
	for _, fipID := range []string{"", "7"} {
		rec := addrRec(testPin(t), port, "127.0.0.2", "")
		rec.FloatingIPID = fipID
		prov := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.2"), net.ParseIP("127.0.0.3")}}
		for _, checkStandby := range []bool{false, true} {
			h := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", 8*time.Second, checkStandby)
			if h.State != MgmtAnswers || h.AnsweredOn != "127.0.0.2" {
				t.Fatalf("fip=%q health = %+v", fipID, h)
			}
			if len(h.Addresses) != 1 {
				t.Fatalf("fip=%q addresses = %+v", fipID, h.Addresses)
			}
		}
		if prov.calls != 0 || other.conns.Load() != 0 {
			t.Fatalf("fip=%q: provider lookups=%d, unnamed address dialled %d times", fipID, prov.calls, other.conns.Load())
		}
	}
}

// The other side of it: a pre-wave-7 floating-IP record whose address
// is dead. The provider is asked once the head start ran out (not after
// the whole 30 s window), and the check settles on the server's address.
func TestHealth_DeadOneAddressRecordAsksTheProviderAfterTheHeadStart(t *testing.T) {
	quickLocate(t, func(ip net.IP) error {
		if ip.String() == "127.0.0.3" {
			return nil
		}
		return errors.New("i/o timeout")
	})
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	deadAddress(t, "127.0.0.2", port)
	startAddrBox(t, "127.0.0.3", port, b.mux(pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	rec.FloatingIPID = "7"
	prov := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.3")}}
	start := time.Now()
	h := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", 8*time.Second, false)
	el := time.Since(start)
	if h.State != MgmtAnswers || h.AnsweredOn != "127.0.0.3" || prov.calls != 1 {
		t.Fatalf("lookups=%d health = %+v", prov.calls, h)
	}
	got := map[string]AddressState{}
	for _, a := range h.Addresses {
		got[a.IP] = a
	}
	if a := got["127.0.0.2"]; a.Mgmt != AddrNoAnswer || a.Role != RoleInUse {
		t.Fatalf("in-use = %+v", a)
	}
	if a := got["127.0.0.3"]; a.Mgmt != AddrAnswers || a.Data != AddrAnswers || a.Role != RoleAttached {
		t.Fatalf("listed = %+v", a)
	}
	// head start 0.5 s + one fresh 0.5 s attempt, far from the window.
	if el > 3*time.Second {
		t.Fatalf("took %v", el)
	}
}
