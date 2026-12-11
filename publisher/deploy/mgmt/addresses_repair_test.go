package mgmt

// Wave 7 L3 review repairs (F19):
//   - the standby is contacted only by "Check now" and the address
//     flows, never by an automatic check or a people call, not even
//     through the provider's address list;
//   - a firewall rule that takes effect seconds late is waited for, so
//     a live address is not called dead (or the caller stale), and a
//     live in-use address is not passed over for another one;
//   - a one-address record from before wave 7 (a reserved address, no
//     server_ipv4) asks the provider before the request is written.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// listerProv is a stub provider that also lists the server's addresses
// as Hetzner does: the server's own one and every reserved address
// attached to it, the sealed standby included.
type listerProv struct {
	*stubProvider
	ips   []net.IP
	calls int
}

func (l *listerProv) RelayAddresses(context.Context, *provider.OperatorRecord) ([]net.IP, error) {
	l.calls++
	return l.ips, nil
}

// dataLog records every data-port probe.
type dataLog struct {
	mu  sync.Mutex
	ips []string
}

func (d *dataLog) probe(ip net.IP) error {
	d.mu.Lock()
	d.ips = append(d.ips, ip.String())
	d.mu.Unlock()
	return noData(ip)
}

func (d *dataLog) saw(ip string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, x := range d.ips {
		if x == ip {
			return true
		}
	}
	return false
}

// An automatic check (and a people call) with a dead in-use address
// never dials the standby, even though the provider lists it; "Check
// now" and an address flow do.
func TestLocate_AutomaticCheckNeverDialsTheStandby(t *testing.T) {
	data := &dataLog{}
	quickLocate(t, data.probe)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	sb := startAddrBox(t, "127.0.0.3", port, b.mux(pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	rec.FloatingIPID = "77"
	rec.Standby = &provider.StandbyAddress{FloatingIPID: "9", IP: net.ParseIP("127.0.0.3")}
	prov := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.2"), net.ParseIP("127.0.0.3")}}

	h := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", time.Second, false)
	if n := sb.conns.Load(); n != 0 {
		t.Fatalf("automatic check: the standby got %d connections", n)
	}
	if data.saw("127.0.0.3") {
		t.Fatal("automatic check: the standby's port 443 was probed")
	}
	for _, a := range h.Addresses {
		if a.IP == "127.0.0.3" {
			t.Fatalf("automatic check: the standby is in the report: %+v", h.Addresses)
		}
	}
	if prov.calls == 0 {
		t.Fatal("the provider list was not asked (the test would prove nothing)")
	}

	if _, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2"); err == nil {
		t.Fatal("a people call succeeded with the in-use address dead and the standby off limits")
	}
	if n := sb.conns.Load(); n != 0 {
		t.Fatalf("people call: the standby got %d connections", n)
	}

	// "Check now": the standby is checked, and the relay is found there.
	h = HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", time.Second, true)
	if sb.conns.Load() == 0 || h.AnsweredOn != "127.0.0.3" {
		t.Fatalf("check now: conns=%d health=%+v", sb.conns.Load(), h)
	}
	// An address flow may use it too.
	before := sb.conns.Load()
	// (This box has no /health: the call fails after it got there.)
	if _, err := CapabilitiesForAddressFlowWithFW(context.Background(), prov, rec, "1.2.3.4"); errors.Is(err, ErrRelayUnreachable) || errors.Is(err, ErrCallerNotAllowed) {
		t.Fatalf("address flow over the standby: %v", err)
	}
	if sb.conns.Load() == before {
		t.Fatal("the address flow did not reach the standby")
	}
}

// lateRule makes a handshake behave like a dropped SYN until at, then
// like a live relay. Every attempt is recorded.
type lateRule struct {
	at   map[string]time.Time // ip -> when it starts answering; absent: never
	mu   sync.Mutex
	hits map[string]int
}

func (l *lateRule) handshake(ctx context.Context, ip net.IP, _ int) error {
	l.mu.Lock()
	l.hits[ip.String()]++
	l.mu.Unlock()
	if at, ok := l.at[ip.String()]; ok && !time.Now().Before(at) {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

func lateClient(t *testing.T, rec *provider.OperatorRecord, l *lateRule) *Client {
	t.Helper()
	c, err := NewClient(rec)
	if err != nil {
		t.Fatal(err)
	}
	c.handshake = l.handshake
	return c
}

// The firewall rule applies 4.5 s after it was set (the provider's
// apply is not waited on). The one-address health check, with its 8 s
// per-probe timeout, still finds the relay: one 5 s attempt is not the
// verdict.
func TestLocate_HealthWaitsForALateFirewallRule(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time: about 5 s")
	}
	oldP := probeData
	probeData = func(context.Context, net.IP) error { return nil }
	t.Cleanup(func() { probeData = oldP })
	rec := addrRec(testPin(t), 40000, "203.0.113.1", "")
	start := time.Now()
	l := &lateRule{at: map[string]time.Time{"203.0.113.1": start.Add(4500 * time.Millisecond)}, hits: map[string]int{}}
	c := lateClient(t, rec, l)
	err := c.locate(context.Background(), &stubProvider{}, rec, reachOpts{full: true, skipStandby: true, window: 8 * time.Second})
	if err != nil {
		t.Fatalf("a rule that applied after 4.5 s read as %v", err)
	}
	if c.Route().String() != "203.0.113.1" || l.hits["203.0.113.1"] < 2 {
		t.Fatalf("route=%v hits=%v", c.Route(), l.hits)
	}
	if el := time.Since(start); el > 7*time.Second {
		t.Fatalf("took %v", el)
	}
}

// Two addresses, both live, the rule late: the call still goes over
// the in-use address, not over the server's because it answered first.
func TestLocate_LateRuleNeverPassesOverALiveInUseAddress(t *testing.T) {
	oldT := locateTimeout
	locateTimeout = 300 * time.Millisecond
	t.Cleanup(func() { locateTimeout = oldT })
	rec := addrRec(testPin(t), 40000, "203.0.113.1", "203.0.113.3")
	start := time.Now()
	l := &lateRule{at: map[string]time.Time{
		"203.0.113.1": start.Add(450 * time.Millisecond),
		"203.0.113.3": start.Add(400 * time.Millisecond),
	}, hits: map[string]int{}}
	c := lateClient(t, rec, l)
	if err := c.locate(context.Background(), &stubProvider{}, rec, reachOpts{skipStandby: true, window: 3 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if got := c.Route().String(); got != "203.0.113.1" {
		t.Fatalf("route = %s, want the in-use address", got)
	}

	// The in-use address really is dead: the server's wins, quickly.
	start = time.Now()
	l = &lateRule{at: map[string]time.Time{"203.0.113.3": start.Add(400 * time.Millisecond)}, hits: map[string]int{}}
	c = lateClient(t, rec, l)
	if err := c.locate(context.Background(), &stubProvider{}, rec, reachOpts{skipStandby: true, window: 3 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if got := c.Route().String(); got != "203.0.113.3" {
		t.Fatalf("route = %s, want the server's address", got)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("a dead in-use address held the call for %v", el)
	}
}

// A relay switched before wave 7: its record names only the reserved
// address (dead), no server_ipv4. The provider knows the server's own
// address; the signed call goes there, once.
func TestLocate_OneReservedAddressAsksTheProvider(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	srv := startAddrBox(t, "127.0.0.1", port, rotateBox(t, pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	rec.FloatingIPID = "77"
	prov := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}}
	if _, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatalf("rotate over the provider's address: %v", err)
	}
	if n := srv.requests.Load(); n != 2 {
		t.Fatalf("requests = %d, want 2 (capability, rotation)", n)
	}
	assertWindowBalanced(t, prov.stubProvider, 1)

	// Without a reserved address nothing changes: no provider call.
	rec2 := addrRec(testPin(t), port, "127.0.0.1", "")
	prov2 := &listerProv{stubProvider: &stubProvider{}, ips: []net.IP{net.ParseIP("127.0.0.1")}}
	if _, err := RotateCredentialsWithFW(context.Background(), prov2, rec2, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatal(err)
	}
	if prov2.calls != 0 {
		t.Fatalf("a plain one-address record asked the provider %d times", prov2.calls)
	}
}
