package health

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func selfSigned(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "relay"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	sum := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, base64.StdEncoding.EncodeToString(sum[:])
}

// tlsListener serves TLS handshakes with cert and records the SNI seen.
func tlsListener(t *testing.T, cert tls.Certificate, sawSNI *atomic.Value) int {
	t.Helper()
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		if sawSNI != nil {
			sawSNI.Store(h.ServerName)
		}
		return nil, nil
	}}
	l, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func tcpListener(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func deadPort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

func TestProbeWays_EachStateFromHere(t *testing.T) {
	relayCert, pin := selfSigned(t)
	strangerCert, _ := selfSigned(t)
	var sni atomic.Value
	reality := tlsListener(t, strangerCert, &sni) // REALITY serves the cover host's certificate
	naive := tlsListener(t, relayCert, nil)
	impostor := tlsListener(t, strangerCert, nil)
	ss := tcpListener(t)
	dead := deadPort(t)

	ways := []Way{
		{Family: "vless-reality", Port: reality},
		{Family: "naive", Port: naive},
		{Family: "websocket-tls", Port: impostor},
		{Family: "shadowsocks", Port: ss},
		{Family: "anytls", Port: dead},
		{Family: "hysteria2", Port: 443, UDP: true},
	}
	got := ProbeWays(context.Background(), net.ParseIP("127.0.0.1"), ways,
		WayProbeOpts{CoverSNI: "www.example.org", CertPin: pin, Timeout: 2 * time.Second})
	want := []string{WayAnswers, WayAnswers, WayWrongServer, WayAnswers, WayNoAnswer, WayNotTestableHere}
	for i, w := range want {
		if got[i].State != w {
			t.Errorf("%s: %s (%s), want %s", got[i].Family, got[i].State, got[i].Error, w)
		}
	}
	if got, _ := sni.Load().(string); got != "www.example.org" {
		t.Errorf("REALITY probe presented SNI %q, want the cover host", got)
	}
}

func TestProbeWays_NoPinMeansAHandshakeIsEnough(t *testing.T) {
	cert, _ := selfSigned(t)
	port := tlsListener(t, cert, nil)
	got := ProbeWays(context.Background(), net.ParseIP("127.0.0.1"), []Way{{Family: "naive", Port: port}},
		WayProbeOpts{Timeout: 2 * time.Second})
	if got[0].State != WayAnswers {
		t.Fatalf("%+v", got[0])
	}
}

// CERT-90D: the relay's certificate end date is read from the handshake,
// and only from a leaf on the pinned key. A stranger's certificate (an
// impostor on the address) and a handshake with no pin to compare give
// no date.
func TestProbeWays_CertEndDateOnlyFromThePinnedLeaf(t *testing.T) {
	relayCert, pin := selfSigned(t)
	strangerCert, _ := selfSigned(t)
	relay := tlsListener(t, relayCert, nil)
	impostor := tlsListener(t, strangerCert, nil)
	reality := tlsListener(t, relayCert, nil)

	got := ProbeWays(context.Background(), net.ParseIP("127.0.0.1"), []Way{
		{Family: "naive", Port: relay},
		{Family: "websocket-tls", Port: impostor},
		{Family: "vless-reality", Port: reality},
	}, WayProbeOpts{CoverSNI: "www.example.org", CertPin: pin, Timeout: 2 * time.Second})
	if got[0].State != WayAnswers || got[0].CertNotAfterUnix != relayCert.Leaf.NotAfter.Unix() {
		t.Errorf("pinned leaf: %+v, want answers with NotAfter %d", got[0], relayCert.Leaf.NotAfter.Unix())
	}
	if got[1].CertNotAfterUnix != 0 {
		t.Errorf("impostor: a date %d was taken from a certificate that is not the relay's", got[1].CertNotAfterUnix)
	}
	if got[2].CertNotAfterUnix != 0 {
		t.Errorf("REALITY serves the cover host's certificate; its date %d is not the relay's", got[2].CertNotAfterUnix)
	}

	unpinned := ProbeWays(context.Background(), net.ParseIP("127.0.0.1"), []Way{{Family: "naive", Port: relay}},
		WayProbeOpts{Timeout: 2 * time.Second})
	if unpinned[0].CertNotAfterUnix != 0 {
		t.Errorf("no pin: date %d taken from a leaf nothing vouched for", unpinned[0].CertNotAfterUnix)
	}
}

// HEALTH-SLOW-DEAD: every way of a dead address (it accepts and never
// answers a handshake) is probed at once, so the check costs one
// timeout, not one per way; the result keeps the order of the ways.
func TestProbeWays_DeadAddressCostsOneTimeoutNotOnePerWay(t *testing.T) {
	var ports []int
	var mu sync.Mutex
	var held []net.Conn
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
	for i := 0; i < 4; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				mu.Lock()
				held = append(held, c)
				mu.Unlock()
			}
		}()
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	ways := []Way{
		{Family: "vless-reality", Port: ports[0]},
		{Family: "naive", Port: ports[1]},
		{Family: "hysteria2", Port: 443, UDP: true},
		{Family: "anytls", Port: ports[2]},
		{Family: "websocket-tls", Port: ports[3]},
	}
	const timeout = 400 * time.Millisecond
	start := time.Now()
	got := ProbeWays(context.Background(), net.ParseIP("127.0.0.1"), ways, WayProbeOpts{CoverSNI: "example.com", CertPin: "x", Timeout: timeout})
	if el := time.Since(start); el > 2*timeout {
		t.Fatalf("took %v for %d ways of %v each", el, len(ways), timeout)
	}
	if len(got) != len(ways) {
		t.Fatalf("got %d results", len(got))
	}
	for i, r := range got {
		if r.Family != ways[i].Family || r.Port != ways[i].Port {
			t.Fatalf("result %d is %s:%d, want %s:%d (order kept)", i, r.Family, r.Port, ways[i].Family, ways[i].Port)
		}
		want := WayNoAnswer
		if ways[i].UDP {
			want = WayNotTestableHere
		}
		if r.State != want {
			t.Fatalf("%s: state %s, want %s", r.Family, r.State, want)
		}
	}
}
