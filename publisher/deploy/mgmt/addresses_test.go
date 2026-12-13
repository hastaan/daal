package mgmt

// F19: the management client reaches the relay on whichever of its
// addresses answers, never sends a request twice, never sends a token
// to a wrong certificate, and tells a dead relay from a firewall that
// does not know the caller. Loopback 127.0.0.1 / 127.0.0.2 on one port
// stand for two addresses of one server.

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// addrBox is one fake relay address: a TLS server on ip:port.
type addrBox struct {
	ts       *httptest.Server
	requests atomic.Int32
	conns    atomic.Int32
}

func listenOn(t *testing.T, ip string, port int) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		t.Skipf("cannot listen on %s:%d (%v)", ip, port, err)
	}
	return l
}

// startAddrBox serves h on ip:port. cert nil uses httptest's own
// certificate (the same for every box, so one pin fits all); a cert
// makes a box that is not this relay.
func startAddrBox(t *testing.T, ip string, port int, h http.Handler, cert *tls.Certificate) *addrBox {
	t.Helper()
	return startAddrBoxOn(t, listenOn(t, ip, port), h, cert)
}

// startAddrBoxOn is startAddrBox on a listener the caller opened (safe
// from a goroutine other than the test's).
func startAddrBoxOn(t *testing.T, l net.Listener, h http.Handler, cert *tls.Certificate) *addrBox {
	t.Helper()
	b := &addrBox{}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.requests.Add(1)
		h.ServeHTTP(w, r)
	}))
	ts.Listener.Close()
	ts.Listener = l
	ts.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			b.conns.Add(1)
		}
	}
	ts.Config.ErrorLog = nil
	if cert != nil {
		ts.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}}
	}
	ts.StartTLS()
	t.Cleanup(ts.Close)
	b.ts = ts
	fp := sha256.Sum256(ts.Certificate().Raw)
	fakeBoxFingerprints.Store(ts.Listener.Addr().String(), hex.EncodeToString(fp[:]))
	return b
}

func otherCert(t *testing.T) *tls.Certificate {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "not-the-relay"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

// freePort finds a port free on 127.0.0.1 and 127.0.0.2.
func freePort(t *testing.T) int {
	t.Helper()
	for i := 0; i < 20; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		if port < provider.MinMgmtPort || port > provider.MaxMgmtPort {
			continue
		}
		l2, err := net.Listen("tcp", net.JoinHostPort("127.0.0.2", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		l2.Close()
		return port
	}
	t.Skip("no port free on both loopback addresses")
	return 0
}

// testPin is httptest's own certificate fingerprint.
func testPin(t *testing.T) string {
	t.Helper()
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	defer ts.Close()
	fp := sha256.Sum256(ts.Certificate().Raw)
	return hex.EncodeToString(fp[:])
}

func rotateBox(t *testing.T, pub ed25519.PublicKey) http.Handler {
	mux, _ := capableBox(t, pub, map[string]http.HandlerFunc{
		"/rotate-credentials": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(RotatedCreds{UserCreds: UserCreds{Name: "r2", VLESSUUID: "u"}})
		},
	})
	return mux
}

func addrRec(pin string, port int, inUse, server string) *provider.OperatorRecord {
	rec := &provider.OperatorRecord{Provider: "hetzner", ServerID: "1", Region: "fsn1", CoverSNI: "mirror.init7.net",
		PublicIP: net.ParseIP(inUse), MgmtPort: port, MgmtTLSFingerprint: pin}
	if server != "" {
		rec.ServerIPv4 = net.ParseIP(server)
	}
	return rec
}

func quickLocate(t *testing.T, data func(ip net.IP) error) {
	t.Helper()
	oldT, oldP := locateTimeout, probeData
	locateTimeout = 500 * time.Millisecond
	probeData = func(_ context.Context, ip net.IP) error { return data(ip) }
	t.Cleanup(func() { locateTimeout, probeData = oldT, oldP })
}

func noData(net.IP) error { return errors.New("connection refused") }

// The in-use address is dead; the server's own address answers. The
// call goes through it, and the request is sent exactly once.
func TestLocate_FallbackToTheServerAddress(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	srv := startAddrBox(t, "127.0.0.1", port, rotateBox(t, pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	if _, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatalf("rotate over the server address: %v", err)
	}
	if n := srv.requests.Load(); n != 2 { // /health (capability) + /rotate-credentials
		t.Fatalf("requests on the answering address = %d, want 2 (one capability probe, one rotation)", n)
	}
	assertWindowBalanced(t, prov, 1)
}

// A wrong certificate on the in-use address, the right one on the
// server address: the token never reaches the wrong one.
func TestLocate_WrongServerNeverGetsAToken(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	wrong := startAddrBox(t, "127.0.0.2", port, rotateBox(t, pub), otherCert(t))
	right := startAddrBox(t, "127.0.0.1", port, rotateBox(t, pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	if _, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatal(err)
	}
	if n := wrong.requests.Load(); n != 0 {
		t.Fatalf("the wrong certificate's address received %d requests", n)
	}
	if right.requests.Load() == 0 {
		t.Fatal("the right address got nothing")
	}
}

// Only wrong certificates: a refusal, as before.
func TestLocate_WrongServerOnlyIsARefusal(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	startAddrBox(t, "127.0.0.2", port, rotateBox(t, pub), otherCert(t))
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	_, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2")
	if !errors.Is(err, ErrFingerprintMismatch) {
		t.Fatalf("err = %v, want a fingerprint mismatch", err)
	}
}

// Nothing answers anywhere: E_RELAY_UNREACHABLE, and the text does
// not carry the transport words the app used to read as a stale
// network address.
func TestLocate_UnreachableWhenNothingAnswers(t *testing.T) {
	quickLocate(t, noData)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	_, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2")
	if !errors.Is(err, ErrRelayUnreachable) || errors.Is(err, ErrCallerNotAllowed) {
		t.Fatalf("err = %v", err)
	}
	if !strings.HasPrefix(err.Error(), "E_RELAY_UNREACHABLE:") {
		t.Fatalf("text %q", err.Error())
	}
	// Locate found nothing: no request was sent (wave 11 E2).
	if !strings.HasPrefix(err.Error(), "E_RELAY_UNREACHABLE: sent=none: ") || !NothingSent(err) {
		t.Fatalf("not marked as nothing sent: %q", err.Error())
	}
	for _, m := range []string{"i/o timeout", "connection refused", "dial tcp", "deadline exceeded"} {
		if strings.Contains(err.Error(), m) {
			t.Fatalf("text carries %q: %s", m, err)
		}
	}
}

// Nothing on the management port, but the data port answers: the
// firewall does not know this caller (E_HELPER_IP_STALE).
func TestLocate_CallerNotAllowedWhenOnlyTheDataPortAnswers(t *testing.T) {
	// Loopback refuses; a cloud firewall that does not know the caller
	// drops. Model the drop.
	neverRefused(t)
	quickLocate(t, func(ip net.IP) error {
		if ip.Equal(net.ParseIP("127.0.0.1")) {
			return nil
		}
		return errors.New("refused")
	})
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	_, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2")
	if !errors.Is(err, ErrCallerNotAllowed) || !strings.HasPrefix(err.Error(), "E_HELPER_IP_STALE:") {
		t.Fatalf("err = %v", err)
	}
	// The locate phase: nothing was sent (wave 11 E2).
	if !strings.HasPrefix(err.Error(), "E_HELPER_IP_STALE: sent=none: ") || !NothingSent(err) {
		t.Fatalf("not marked as nothing sent: %q", err.Error())
	}
}

// A single-address record behaves as before: one connection, no
// locating handshake.
func TestLocate_SingleAddressMakesNoExtraHandshake(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	srv := startAddrBox(t, "127.0.0.1", port, rotateBox(t, pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.1", "")
	if _, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatal(err)
	}
	if n := srv.conns.Load(); n != 1 {
		t.Fatalf("connections = %d, want 1 (keep-alive carries both requests; no locate handshake)", n)
	}
}

// A single-address relay that does not answer at all still gets the
// honest code, after the call failed (no handshake before it).
func TestLocate_SingleAddressUnreachableIsTyped(t *testing.T) {
	quickLocate(t, noData)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	_, err := RotateCredentialsWithFW(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", "r2")
	if !errors.Is(err, ErrRelayUnreachable) {
		t.Fatalf("err = %v", err)
	}
	// The call's own dial failed: no request was written (wave 11 E2).
	if !NothingSent(err) || !strings.HasPrefix(err.Error(), "E_RELAY_UNREACHABLE: sent=none: ") {
		t.Fatalf("not marked as nothing sent: %q", err.Error())
	}
}

// The address being bound or removed is never a way to reach the
// relay; "only" keeps the in-use address alone; the automatic health
// check leaves the standby alone.
func TestLocate_CandidatesExcludeOnlyAndStandby(t *testing.T) {
	rec := addrRec("", 1, "203.0.113.1", "203.0.113.3")
	rec.Standby = &provider.StandbyAddress{FloatingIPID: "9", IP: net.ParseIP("203.0.113.2")}
	ips := func(cs []candidate) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.role+"="+c.ip.String())
		}
		return strings.Join(out, ",")
	}
	if got := ips(candidates(rec, reachOpts{})); got != "in_use=203.0.113.1,standby=203.0.113.2,server=203.0.113.3" {
		t.Errorf("all: %s", got)
	}
	if got := ips(candidates(rec, reachOpts{exclude: net.ParseIP("203.0.113.2")})); got != "in_use=203.0.113.1,server=203.0.113.3" {
		t.Errorf("exclude: %s", got)
	}
	if got := ips(candidates(rec, reachOpts{only: true})); got != "in_use=203.0.113.1" {
		t.Errorf("only: %s", got)
	}
	if got := ips(candidates(rec, reachOpts{skipStandby: true})); got != "in_use=203.0.113.1,server=203.0.113.3" {
		t.Errorf("skip standby: %s", got)
	}
}

// Health: the in-use address is dead, the server address answers. The
// state is "answers", the report names where, and the in-use address
// is listed as not answering.
func TestHealthWithFW_FallbackNamesTheDeadAddress(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	startAddrBox(t, "127.0.0.1", port, b.mux(pub), nil)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	h := HealthWithFWOpts(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", time.Second, false)
	if h.State != MgmtAnswers || h.AnsweredOn != "127.0.0.1" || h.CallerSuspect {
		t.Fatalf("health = %+v", h)
	}
	var inUse *AddressState
	for i := range h.Addresses {
		if h.Addresses[i].Role == RoleInUse {
			inUse = &h.Addresses[i]
		}
	}
	if inUse == nil || inUse.Mgmt != AddrNoAnswer || inUse.IP != "127.0.0.2" {
		t.Fatalf("addresses = %+v", h.Addresses)
	}
}

// Health: nothing on management, data answers → caller_suspect.
func TestHealthWithFW_CallerNotAllowedSetsCallerSuspect(t *testing.T) {
	neverRefused(t) // a dropping cloud firewall (loopback refuses)
	quickLocate(t, func(net.IP) error { return nil })
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	h := HealthWithFWOpts(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", time.Second, false)
	if h.State != MgmtNoAnswer || !h.CallerSuspect {
		t.Fatalf("health = %+v", h)
	}
	quickLocate(t, noData)
	h = HealthWithFWOpts(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", time.Second, false)
	if h.State != MgmtNoAnswer || h.CallerSuspect {
		t.Fatalf("dead relay: %+v", h)
	}
}

// FT walk 2026-12-13 (c): a firewall rule that applies after health's
// short reach window. The management port is silent for the first
// window while people are answered (ErrCallerNotAllowed); health looks
// once more under the same rule and finds it, so the caller is not
// called stale and no second window is opened.
func TestHealthWithFW_LateRuleGetsASecondLook(t *testing.T) {
	neverRefused(t)
	quickLocate(t, allData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	// Bound, not accepting: the TCP connect lands in the backlog and the
	// TLS handshake hangs, which is what a dropping firewall looks like.
	l := listenOn(t, "127.0.0.1", port)
	timeout := time.Second
	b := &rosterBox{users: map[string]int{"r1": 1}, identityOK: true}
	go func() {
		time.Sleep(timeout + 200*time.Millisecond)
		startAddrBoxOn(t, l, b.mux(pub), nil)
	}()
	rec := addrRec(testPin(t), port, "127.0.0.1", "")
	prov := &stubProvider{}
	h := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", timeout, false)
	if h.State != MgmtAnswers || h.CallerSuspect || len(h.Users) != 1 {
		t.Fatalf("health = %+v", h)
	}
	assertWindowBalanced(t, prov, 1)
}

// FT walk 2026-12-13 (c): both read-only calls lost on the link once.
// The pair is asked again (Identity first) and the relay answers.
// A relay that never answers still reads no_answer, after one more
// Identity only.
func TestHealthWithFW_RetriesBothReadOnlyCallsOnceOnALostLink(t *testing.T) {
	quickLocate(t, allData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	for _, tc := range []struct {
		name  string
		hangs int32 // how many /identity and /users/list requests hang
		want  string
		reqs  int32
	}{
		{"lost once", 2, MgmtAnswers, 4},
		{"never answers", 1 << 20, MgmtNoAnswer, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := freePort(t)
			roster := (&rosterBox{users: map[string]int{"r1": 1}, identityOK: true}).mux(pub)
			var reqs atomic.Int32
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/identity" || r.URL.Path == "/users/list" {
					if reqs.Add(1) <= tc.hangs {
						select {
						case <-r.Context().Done():
						case <-time.After(5 * time.Second):
						}
						return
					}
				}
				roster.ServeHTTP(w, r)
			})
			startAddrBox(t, "127.0.0.1", port, h, nil)
			rec := addrRec(testPin(t), port, "127.0.0.1", "")
			prov := &stubProvider{}
			got := HealthWithFWOpts(context.Background(), prov, rec, priv, "1.2.3.4", 500*time.Millisecond, false)
			if got.State != tc.want {
				t.Fatalf("health = %+v", got)
			}
			if tc.want == MgmtAnswers && (got.Identity == nil || len(got.Users) != 1) {
				t.Fatalf("answers without the reads: %+v", got)
			}
			if n := reqs.Load(); n != tc.reqs {
				t.Fatalf("%d read-only requests, want %d", n, tc.reqs)
			}
			assertWindowBalanced(t, prov, 1)
		})
	}
}

// F18 join: the relay's bound_addresses land on the same list.
func TestJoinBoundAddresses_OneList(t *testing.T) {
	states := []AddressState{{IP: "203.0.113.1", Role: RoleInUse, Mgmt: AddrAnswers}}
	id := &RelayIdentity{BoundAddresses: []RelayIdentityBoundAddress{
		{IP: "203.0.113.1", OnInterface: true, AcceptsLocally: true},
		{IP: "203.0.113.2", OnInterface: false, LostCount: 2, RestoredCount: 1},
	}}
	got := JoinBoundAddresses(states, id)
	if len(got) != 2 || !got[0].Bound || got[0].OnInterface == nil || !*got[0].OnInterface {
		t.Fatalf("joined = %+v", got)
	}
	if got[1].Role != RoleBound || got[1].OnInterface == nil || *got[1].OnInterface || got[1].LostCount != 2 {
		t.Fatalf("relay-only address = %+v", got[1])
	}
}

// assign-fip after the standby switch with the in-use address dead:
// the bind is delivered over the server's own address, never over the
// target, and sent once.
func TestBindAddressWithFW_FallbackOverTheServerAddress(t *testing.T) {
	quickLocate(t, noData)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	var binds atomic.Int32
	mux := bindingBox(t, pub, map[string]http.HandlerFunc{
		"/bind-address": func(w http.ResponseWriter, r *http.Request) {
			binds.Add(1)
			var req bindAddressReq
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(BindAddressResp{IP: req.IP, Persisted: true})
		},
	})
	startAddrBox(t, "127.0.0.1", port, mux, nil)
	rec := addrRec(testPin(t), port, "203.0.113.5", "127.0.0.1")
	prov := &stubProvider{}
	if _, err := BindAddressWithFW(context.Background(), prov, rec, priv, "1.2.3.4", net.ParseIP("127.0.0.2"), net.ParseIP("203.0.113.5")); err != nil {
		t.Fatalf("bind over the server address: %v", err)
	}
	if binds.Load() != 1 {
		t.Fatalf("bind sent %d times", binds.Load())
	}
	assertWindowBalanced(t, prov, 1)
}

// W3-11: the health check says whether the relay can bind an address,
// from its unauthenticated /health in the same window; unknown when that
// read fails.
func TestHealthWithFW_CanBindAddress(t *testing.T) {
	for _, tc := range []struct {
		name string
		caps []string
		want *bool
	}{
		{"advertises bind-address", []string{CapBindAddress}, func() *bool { b := true; return &b }()},
		{"does not", []string{CapRotateTLSScoped}, func() *bool { b := false; return &b }()},
		{"no /health", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, priv, prov, _ := newRosterBox(t, "r1")
			b.identityOK = true
			pub := priv.Public().(ed25519.PublicKey)
			inner := b.mux(pub)
			mux := http.NewServeMux()
			mux.Handle("/", inner)
			if tc.caps != nil {
				caps := tc.caps
				mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
					_ = json.NewEncoder(w).Encode(BoxCapabilities{OK: true, MgmtAPIVersion: MgmtAPIVersionSplitRotation, Capabilities: caps})
				})
			}
			rec, closeFn := mkLiveRec(t, mux)
			defer closeFn()
			h := HealthWithFW(context.Background(), prov, rec, priv, "198.51.100.7", 2*time.Second)
			if h.State != MgmtAnswers {
				t.Fatalf("health = %+v", h)
			}
			switch {
			case tc.want == nil && h.CanBindAddress != nil:
				t.Fatalf("CanBindAddress = %v, want unknown", *h.CanBindAddress)
			case tc.want != nil && (h.CanBindAddress == nil || *h.CanBindAddress != *tc.want):
				t.Fatalf("CanBindAddress = %v, want %v", h.CanBindAddress, *tc.want)
			}
			assertWindowBalanced(t, prov, 1)
		})
	}
}

// hangUp reads the request and then closes the connection without an
// answer: the request reached the relay, which may have acted on it.
func hangUp(w http.ResponseWriter, _ *http.Request) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		panic("no hijacker")
	}
	conn, _, err := hj.Hijack()
	if err == nil {
		_ = conn.Close()
	}
}

// Wave 11 E2: a request that was written and never answered is never
// "nothing sent", whether it was the first request of the window or one
// after an answer.
func TestReach_WrittenRequestIsNeverNothingSent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		health bool // /health answers; the rotation hangs up
	}{{"the first request hangs up", false}, {"after an answer", true}} {
		t.Run(tc.name, func(t *testing.T) {
			quickLocate(t, noData)
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			port := freePort(t)
			var h http.Handler = http.HandlerFunc(hangUp)
			if tc.health {
				mux, _ := capableBox(t, pub, map[string]http.HandlerFunc{"/rotate-credentials": hangUp})
				h = mux
			}
			srv := startAddrBox(t, "127.0.0.1", port, h, nil)
			rec := addrRec(testPin(t), port, "127.0.0.1", "")
			prov := &stubProvider{}
			_, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2")
			if err == nil {
				t.Fatal("no error")
			}
			if srv.requests.Load() == 0 {
				t.Fatal("the box saw no request")
			}
			if NothingSent(err) || strings.Contains(err.Error(), sentNone) {
				t.Fatalf("a written request is marked as nothing sent: %v", err)
			}
			assertWindowBalanced(t, prov, 1)
		})
	}
}
