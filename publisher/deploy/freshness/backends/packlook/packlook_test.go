package packlook

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	// packlook -> backends -> freshness -> deploy -> publisher -> root
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "..", "..")
}

// declTexts returns the source text of each top-level function and of the
// const requestUserAgent, keyed by name, without doc comments.
func declTexts(t *testing.T, path string) map[string]string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	out := map[string]string{}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			out[d.Name.Name] = text(d)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				if vs, ok := s.(*ast.ValueSpec); ok {
					for _, n := range vs.Names {
						if n.Name == "requestUserAgent" {
							out[n.Name] = text(vs)
						}
					}
				}
			}
		}
	}
	return out
}

// The look must send what a phone sends and read the answer as a phone
// reads it. This fails when the copy and the phone's text part ways.
func TestTheCopyIsThePhonesFetch(t *testing.T) {
	phone := declTexts(t, filepath.Join(repoRoot(t), "core", "bootstrap", "fetcher.go"))
	_, file, _, _ := runtime.Caller(0)
	mine := declTexts(t, filepath.Join(filepath.Dir(file), "phonefetch.go"))
	names := []string{"requestUserAgent", "buildRequest", "splitHTTPSURL", "splitHTTPResponse",
		"headerValue", "isChunked", "contentLength", "dechunk"}
	for _, n := range names {
		p, ok := phone[n]
		if !ok {
			t.Errorf("%s is gone from the phone's fetcher.go: look again at what the phone sends", n)
			continue
		}
		if mine[n] != p {
			t.Errorf("%s in phonefetch.go differs from core/bootstrap/fetcher.go: copy it again", n)
		}
	}
	if len(mine) != len(names) {
		t.Errorf("phonefetch.go holds %d declarations, want exactly the %d copied ones", len(mine), len(names))
	}
}

func TestLookCapIsThePhones(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "core", "refresh", "relaypack_refresh.go"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`maxFreshnessBundleBytes\s*=\s*(\d+)\s*<<\s*(\d+)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("maxFreshnessBundleBytes is not 'N << M' in relaypack_refresh.go any more: read it again")
	}
	a, _ := strconv.Atoi(string(m[1]))
	b, _ := strconv.Atoi(string(m[2]))
	if a<<b != MaxPack {
		t.Fatalf("the phone's pack cap is %d, MaxPack is %d", a<<b, MaxPack)
	}
}

type addrCase struct {
	Address string `json:"address"`
	Usable  bool   `json:"usable"`
	Why     string `json:"why"`
}

// The same table is read by the wizard's test
// the_address_rule_matches_the_helpers_table.
func TestAddressRule(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "addresses.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []addrCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 20 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		if got := Usable(c.Address); got != c.Usable {
			t.Errorf("%s: Usable = %v, want %v", c.Why, got, c.Usable)
		}
		if c.Usable {
			continue
		}
		// An address no phone can use is never dialled.
		dialled := false
		n := Net{Dial: func(ctx context.Context, network, a string) (net.Conn, error) {
			dialled = true
			return nil, fmt.Errorf("no")
		}}
		r := n.Look(context.Background(), c.Address)
		if dialled || r.OK || r.Reason != ReasonBadAddress {
			t.Errorf("%s: dialled=%v result=%+v, want bad_address and no dial", c.Why, dialled, r)
		}
	}
}

// host is a TLS listener on 127.0.0.1 that records each raw request and
// answers with whatever the test says.
type host struct {
	t      *testing.T
	ln     net.Listener
	roots  *x509.CertPool
	mu     sync.Mutex
	reqs   []string
	answer func(conn net.Conn, req string)
}

func newHost(t *testing.T, answer func(conn net.Conn, req string)) *host {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "dl.example"},
		DNSNames:              []string{"dl.example"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &host{t: t, ln: ln, roots: roots, answer: answer}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(20 * time.Second))
				var buf bytes.Buffer
				one := make([]byte, 1)
				for !bytes.HasSuffix(buf.Bytes(), []byte("\r\n\r\n")) {
					if _, err := c.Read(one); err != nil {
						return
					}
					buf.Write(one)
				}
				h.mu.Lock()
				h.reqs = append(h.reqs, buf.String())
				h.mu.Unlock()
				h.answer(c, buf.String())
			}(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return h
}

func (h *host) net() Net {
	return Net{
		RootCAs: h.roots,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, h.ln.Addr().String())
		},
	}
}

func (h *host) requests() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.reqs...)
}

func answerWith(s string) func(net.Conn, string) {
	return func(c net.Conn, _ string) { _, _ = c.Write([]byte(s)) }
}

func ok200(body string) string {
	return fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
}

func shaOf(b string) string {
	s := sha256.Sum256([]byte(b))
	return hex.EncodeToString(s[:])
}

func TestLookSendsThePhonesBytes(t *testing.T) {
	cases := []struct{ address, want string }{
		{"https://dl.example/relay.sbp", buildRequest("/relay.sbp", "dl.example", 443)},
		{"https://dl.example", buildRequest("/", "dl.example", 443)},
		{"https://dl.example:8443/a/b.sbp?v=2&x=%41", buildRequest("/a/b.sbp?v=2&x=%41", "dl.example", 8443)},
	}
	for _, c := range cases {
		h := newHost(t, answerWith(ok200("x")))
		if r := h.net().Look(context.Background(), c.address); !r.OK {
			t.Fatalf("%s: %+v", c.address, r)
		}
		reqs := h.requests()
		if len(reqs) != 1 || reqs[0] != c.want {
			t.Fatalf("%s: sent %q, want %q", c.address, reqs, c.want)
		}
		// The exact text, spelled out once, so a change to buildRequest
		// in both places still shows here.
		if c.address == "https://dl.example:8443/a/b.sbp?v=2&x=%41" {
			want := "GET /a/b.sbp?v=2&x=%41 HTTP/1.1\r\nHost: dl.example:8443\r\nUser-Agent: " + requestUserAgent +
				"\r\nAccept: */*\r\nAccept-Encoding: identity\r\nConnection: close\r\n\r\n"
			if reqs[0] != want {
				t.Fatalf("sent %q", reqs[0])
			}
		}
		for _, bad := range []string{"Cookie", "Authorization", "daal", "Daal"} {
			if strings.Contains(reqs[0], bad) {
				t.Fatalf("request carries %q", bad)
			}
		}
	}
}

const addr = "https://dl.example/relay.sbp"

func TestLookAnswers(t *testing.T) {
	pack := "the relay's signed pack"
	cases := []struct {
		name   string
		answer string
		want   Result
	}{
		{"right file", ok200(pack), Result{OK: true, SHA256: shaOf(pack), Size: int64(len(pack))}},
		{"another file", ok200("other"), Result{OK: true, SHA256: shaOf("other"), Size: 5}},
		{"no length, closed", "HTTP/1.1 200 OK\r\n\r\n" + pack, Result{OK: true, SHA256: shaOf(pack), Size: int64(len(pack))}},
		{"chunked", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n6\r\n world\r\n0\r\n\r\n",
			Result{OK: true, SHA256: shaOf("hello world"), Size: 11}},
		{"broken chunks", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\nhello\r\n", Result{Reason: ReasonNetwork}},
		{"short body", "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nabc", Result{Reason: ReasonNetwork}},
		{"404", "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n", Result{Reason: ReasonNotFound}},
		{"410", "HTTP/1.1 410 Gone\r\n\r\n", Result{Reason: ReasonNotFound}},
		{"403", "HTTP/1.1 403 Forbidden\r\n\r\n", Result{Reason: ReasonWrongAnswer}},
		{"401", "HTTP/1.1 401 Unauthorized\r\n\r\n", Result{Reason: ReasonWrongAnswer}},
		{"301", "HTTP/1.1 301 Moved\r\n\r\n", Result{Reason: ReasonRedirect}},
		{"307", "HTTP/1.1 307 Temporary\r\n\r\n", Result{Reason: ReasonRedirect}},
		{"308", "HTTP/1.1 308 Permanent\r\n\r\n", Result{Reason: ReasonRedirect}},
		// Review H-4: a 304 names no other place; the look sent no
		// condition, so it is a host a phone cannot use, not a redirect.
		{"304", "HTTP/1.1 304 Not Modified\r\n\r\n", Result{Reason: ReasonWrongAnswer}},
		{"503", "HTTP/1.1 503 Service Unavailable\r\n\r\n", Result{Reason: ReasonNetwork}},
		{"429", "HTTP/1.1 429 Too Many\r\n\r\n", Result{Reason: ReasonNetwork}},
		{"1xx first", "HTTP/1.1 100 Continue\r\n\r\n" + ok200(pack), Result{Reason: ReasonWrongAnswer}},
		{"status line a phone cannot read", "HTTP/1.1 200\r\n\r\n" + pack, Result{Reason: ReasonWrongAnswer}},
		{"not http", "SSH-2.0-x\r\n\r\n", Result{Reason: ReasonWrongAnswer}},
		{"closed with nothing", "", Result{Reason: ReasonNetwork}},
		{"headers cut", "HTTP/1.1 200 OK\r\nContent-Length: 3", Result{Reason: ReasonNetwork}},
	}
	for _, c := range cases {
		h := newHost(t, answerWith(c.answer))
		if got := h.net().Look(context.Background(), addr); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A redirect is not followed: a phone follows none, so a file behind a
// redirect is a file no phone gets.
func TestARedirectIsNotFollowed(t *testing.T) {
	next := newHost(t, answerWith(ok200("x")))
	h := newHost(t, answerWith("HTTP/1.1 302 Found\r\nLocation: https://dl.example:"+
		strconv.Itoa(next.ln.Addr().(*net.TCPAddr).Port)+"/relay.sbp\r\n\r\n"))
	if got := h.net().Look(context.Background(), addr); got != (Result{Reason: ReasonRedirect}) {
		t.Fatalf("got %+v", got)
	}
	if len(next.requests()) != 0 {
		t.Fatal("the redirect was followed")
	}
}

func TestAnEndlessStreamStopsAtTheCap(t *testing.T) {
	h := newHost(t, func(c net.Conn, _ string) {
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
		chunk := bytes.Repeat([]byte("a"), 32<<10)
		for {
			if _, err := c.Write(chunk); err != nil {
				return
			}
		}
	})
	n := h.net()
	n.Max = 256 << 10
	start := time.Now()
	if got := n.Look(context.Background(), addr); got != (Result{Reason: ReasonTooBig}) {
		t.Fatalf("got %+v", got)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("the read did not stop at the cap")
	}
}

func TestABodyOverTheCapIsTooBig(t *testing.T) {
	body := strings.Repeat("b", 1000)
	h := newHost(t, answerWith(ok200(body)))
	n := h.net()
	n.Max = 999
	if got := n.Look(context.Background(), addr); got != (Result{Reason: ReasonTooBig}) {
		t.Fatalf("got %+v", got)
	}
	n.Max = 1000
	if got := n.Look(context.Background(), addr); !got.OK {
		t.Fatalf("at the cap: %+v", got)
	}
}

// A slow host and one that never closes both end inside the one deadline.
func TestTheDeadlineBoundsEveryStep(t *testing.T) {
	cases := map[string]func(net.Conn, string){
		"slow answer": func(c net.Conn, _ string) { time.Sleep(3 * time.Second) },
		"never closes": func(c net.Conn, _ string) {
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\npartial"))
			time.Sleep(3 * time.Second)
		},
	}
	for name, a := range cases {
		h := newHost(t, a)
		n := h.net()
		n.Timeout = 700 * time.Millisecond
		start := time.Now()
		got := n.Look(context.Background(), addr)
		if got != (Result{Reason: ReasonNetwork}) {
			t.Errorf("%s: got %+v", name, got)
		}
		if el := time.Since(start); el > 2*time.Second {
			t.Errorf("%s: took %v", name, el)
		}
	}
	// A host that takes the connection and never does the handshake.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	n := Net{Timeout: 700 * time.Millisecond, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}}
	start := time.Now()
	if got := n.Look(context.Background(), addr); got != (Result{Reason: ReasonNetwork}) {
		t.Errorf("silent host: %+v", got)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("silent host: the deadline did not hold")
	}
}

func TestACertificateThePhoneWouldRefuseIsNetwork(t *testing.T) {
	h := newHost(t, answerWith(ok200("x")))
	n := h.net()
	n.RootCAs = x509.NewCertPool() // trusts nothing
	if got := n.Look(context.Background(), addr); got != (Result{Reason: ReasonNetwork}) {
		t.Fatalf("got %+v", got)
	}
}

// Review H-2: the real dialer refuses an address only this device's own
// network reaches, after the name is resolved. A seen file there is a file
// no phone in Iran can fetch.
func TestTheRealDialerRefusesALocalAddress(t *testing.T) {
	for _, a := range []string{"127.0.0.1:443", "10.1.2.3:443", "192.168.0.9:8443", "169.254.169.254:443",
		"0.0.0.0:443", "[::1]:443", "[fe80::1]:443", "[fd00::1]:443", "nonsense"} {
		if err := refuseLocal("tcp", a, nil); err == nil {
			t.Errorf("%s: dial allowed", a)
		}
	}
	for _, a := range []string{"8.8.8.8:443", "[2001:4860:4860::8888]:443", "172.32.0.1:443"} {
		if err := refuseLocal("tcp", a, nil); err != nil {
			t.Errorf("%s: dial refused", a)
		}
	}
	// Review RR2-3: shared address space, and the IPv6 forms of a local
	// IPv4 address, after the name is resolved.
	for _, a := range []string{"100.100.1.2:443", "[::ffff:100.64.0.1]:443", "[64:ff9b::7f00:1]:443",
		"[64:ff9b::a00:1]:443"} {
		if err := refuseLocal("tcp", a, nil); err == nil {
			t.Errorf("%s: dial allowed", a)
		}
	}
	for _, a := range []string{"100.128.0.1:443", "[64:ff9b::808:808]:443"} {
		if err := refuseLocal("tcp", a, nil); err != nil {
			t.Errorf("%s: dial refused", a)
		}
	}
	// The default path uses it: a listener on 127.0.0.1 is never reached.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if c, err := (Net{}).dialer()(context.Background(), "tcp", ln.Addr().String()); err == nil {
		c.Close()
		t.Fatal("the real dialer reached a loopback listener")
	}
}

// Review RR2-3: the local rule in every form a resolved address can take.
// Shared address space 100.64.0.0/10 is local (carrier NAT, Tailscale).
// An IPv4-mapped (::ffff:0:0/96) or NAT64 (64:ff9b::/96) address follows
// the rule of the IPv4 address inside it.
func TestTheLocalRuleCoversEveryForm(t *testing.T) {
	cases := []struct {
		ip    string
		local bool
	}{
		{"100.64.0.0", true},
		{"100.100.1.2", true},
		{"100.127.255.255", true},
		{"100.63.255.255", false},
		{"100.128.0.0", false},
		{"::ffff:127.0.0.1", true},
		{"::ffff:10.0.0.1", true},
		{"::ffff:192.168.1.1", true},
		{"::ffff:169.254.1.1", true},
		{"::ffff:100.64.0.1", true},
		{"::ffff:0.0.0.0", true},
		{"::ffff:8.8.8.8", false},
		{"64:ff9b::7f00:1", true},
		{"64:ff9b::a00:1", true},
		{"64:ff9b::c0a8:101", true},
		{"64:ff9b::a9fe:101", true},
		{"64:ff9b::6440:1", true},
		{"64:ff9b::", true},
		{"64:ff9b::808:808", false},
		{"64:ff9b:0:0:0:1:7f00:1", false},
		{"fd7a:115c:a1e0::1", true},
		{"2001:4860:4860::8888", false},
	}
	for _, c := range cases {
		ip := net.ParseIP(c.ip)
		if ip == nil {
			t.Fatalf("%s: not an address", c.ip)
		}
		if got := isLocalIP(ip); got != c.local {
			t.Errorf("%s: local %v, want %v", c.ip, got, c.local)
		}
	}
}
