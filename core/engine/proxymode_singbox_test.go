//go:build singbox && daal_proxy

package engine

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"daal/core/desync"
	"daal/core/routestore"

	boxoption "github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
)

// Proxy mode on the REAL embedded sing-box (specs/desktop-proxy-mode-v1.md
// §6.1 #1-5). The relay is a local HTTP CONNECT proxy (mappingRelay) that
// knows names nobody else does, the far side local echo / HTTP servers:
// everything a desktop session does except leave the machine. The
// shipped families end to end are the end-to-end rig's business.

// mappingRelay is an HTTP CONNECT relay. A name in `names` is dialled at
// the address it maps to — only the relay can resolve it, so a fetch
// that reaches it proves the PC sent the NAME, unresolved. Every CONNECT
// it receives is recorded, answered or not.
type mappingRelay struct {
	port  int
	mu    sync.Mutex
	hosts []string
}

func newMappingRelay(t *testing.T, names map[string]string) *mappingRelay {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	r := &mappingRelay{port: ln.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				r.mu.Lock()
				r.hosts = append(r.hosts, req.Host)
				r.mu.Unlock()
				host, port, _ := net.SplitHostPort(req.Host)
				to, ok := names[host]
				if !ok {
					fmt.Fprint(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				up, err := net.DialTimeout("tcp", net.JoinHostPort(to, port), 2*time.Second)
				if err != nil {
					fmt.Fprint(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
					return
				}
				defer up.Close()
				fmt.Fprint(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				go io.Copy(up, br)
				io.Copy(c, up)
			}(c)
		}
	}()
	return r
}

func (r *mappingRelay) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.hosts...)
}

// proxyModeDriver starts a singBox driver in proxy mode, with no TUN fd,
// over an `http` route to the relay. It returns the driver and the
// proxy's address.
func proxyModeDriver(t *testing.T, relayPort int) (*singBox, string) {
	t.Helper()
	if CurrentTunFD() >= 0 {
		t.Fatal("a TUN fd is set: this test is about proxy mode WITHOUT one")
	}
	port, err := DrawProxyPort()
	if err != nil {
		t.Fatal(err)
	}
	if err := SetProxyInbound(port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ClearProxyInbound)
	s := newSingBox()
	startProxyRoute(t, s, relayPort)
	t.Cleanup(func() { _ = s.Stop() })
	return s, ProxyListenAddr(port)
}

func startProxyRoute(t *testing.T, s *singBox, relayPort int) {
	t.Helper()
	cfg, err := BuildSingBoxConfig(routestore.RouteRow{RouteID: "r1", TransportFamily: "http"}, []byte(httpRoute(relayPort)))
	if err != nil {
		t.Fatal(err)
	}
	body, err := MarshalSingBox(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background(), body); err != nil {
		t.Fatalf("Start in proxy mode with no TUN fd: %v", err)
	}
}

// httpConnect opens a CONNECT tunnel through the proxy and returns the
// conn after the proxy's answer, and the status line.
func httpConnect(t *testing.T, proxy, target string) (net.Conn, string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return c, "no answer: " + err.Error()
	}
	return &bufferedConn{Conn: c, r: br}, resp.Status
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// socks5Connect opens a SOCKS5 CONNECT (no auth) through the proxy.
// host is sent as a domain unless it parses as an IP. Returns the reply
// code (0 = succeeded), or -1 with the conn closed.
func socks5Connect(t *testing.T, proxy, host string, port int) (net.Conn, int) {
	t.Helper()
	c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return c, -1
	}
	var hello [2]byte
	if _, err := io.ReadFull(c, hello[:]); err != nil || hello != [2]byte{5, 0} {
		return c, -1
	}
	req := []byte{5, 1, 0}
	if a, err := netip.ParseAddr(host); err == nil {
		if a.Is4() {
			req = append(req, 1)
		} else {
			req = append(req, 4)
		}
		req = append(req, a.AsSlice()...)
	} else {
		req = append(req, 3, byte(len(host)))
		req = append(req, host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := c.Write(req); err != nil {
		return c, -1
	}
	var rep [4]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil {
		return c, -1
	}
	skip := 0
	switch rep[3] {
	case 1:
		skip = 4 + 2
	case 4:
		skip = 16 + 2
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return c, -1
		}
		skip = int(l[0]) + 2
	}
	if _, err := io.CopyN(io.Discard, c, int64(skip)); err != nil {
		return c, -1
	}
	return c, int(rep[1])
}

// echoes: a line written through c comes back.
func echoes(c net.Conn) bool {
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.WriteString(c, "daal-proxy-ping\n"); err != nil {
		return false
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	return err == nil && line == "daal-proxy-ping\n"
}

// #1: the proxy-mode config, as Start shapes it.
func TestProxyModeConfig_Shape(t *testing.T) {
	cfg, err := BuildSingBoxConfig(routestore.RouteRow{RouteID: "r1", TransportFamily: "http"}, []byte(httpRoute(9)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stageRefreshInlet(nil) })
	body, _ := MarshalSingBox(cfg)
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DAAL_SINGBOX_LOG", "")
	shapeStartConfig(raw, 23456, true)

	ins, _ := raw["inbounds"].([]any)
	if len(ins) != 2 {
		t.Fatalf("inbounds: %d, want the proxy and the refresh inlet", len(ins))
	}
	first, _ := ins[0].(map[string]any)
	if first["tag"] != ProxyInboundTag || first["type"] != "mixed" || first["listen"] != "127.0.0.1" || first["listen_port"] != 23456 {
		t.Errorf("first inbound: %v, want mixed daal-proxy-in on 127.0.0.1:23456", first)
	}
	if _, ok := first["users"]; ok {
		t.Error("the proxy inbound has users: no OS system proxy can carry them")
	}
	if in, _ := ins[1].(map[string]any); in["tag"] != refreshInletTag {
		t.Errorf("second inbound: %v, want the refresh inlet", in)
	}
	for _, in := range ins {
		if m, _ := in.(map[string]any); m["type"] == "tun" {
			t.Error("a tun inbound in proxy mode")
		}
	}
	route, _ := raw["route"].(map[string]any)
	rules, _ := route["rules"].([]any)
	if len(rules) < 3 {
		t.Fatalf("rules: %v, want the two reject rules then the config's own", rules)
	}
	for i := 0; i < 2; i++ {
		r, _ := rules[i].(map[string]any)
		if r["action"] != "reject" {
			t.Errorf("rule %d: %v, want a reject", i, r)
		}
	}
	r0, _ := rules[0].(map[string]any)
	if fmt.Sprint(r0["inbound"]) != "["+ProxyInboundTag+"]" {
		t.Errorf("rule 0 is not limited to the proxy inbound: %v", r0)
	}
	if !strings.Contains(fmt.Sprint(r0["ip_cidr"]), "::ffff:0:0/96") {
		t.Errorf("rule 0 lacks the IPv4-mapped prefix: %v", r0["ip_cidr"])
	}
	r1, _ := rules[1].(map[string]any)
	inner, _ := r1["rules"].([]any)
	if r1["type"] != "logical" || len(inner) != 2 {
		t.Fatalf("rule 1: %v, want a logical and of two", r1)
	}
	if a, _ := inner[0].(map[string]any); a["invert"] != nil {
		t.Error("the inbound half of the empty-host rule is inverted: it would match every OTHER inbound")
	}
	if b, _ := inner[1].(map[string]any); b["invert"] != true {
		t.Error("the destination half of the empty-host rule is not inverted")
	}
	if r2, _ := rules[2].(map[string]any); r2["action"] != "hijack-dns" {
		t.Errorf("rule 2: %v, want the config's own hijack-dns", r2)
	}
	if lg, _ := raw["log"].(map[string]any); lg["disabled"] != true {
		t.Errorf("log: %v, want sing-box's log disabled in proxy mode", raw["log"])
	}

	blob, _ := json.Marshal(raw)
	if _, err := singjson.UnmarshalExtendedContext[boxoption.Options](desync.BoxContext(context.Background()), blob); err != nil {
		t.Fatalf("the proxy-mode config does not parse in the engine context: %v", err)
	}
	// The engine context still has no other way in.
	raw["inbounds"] = append(ins, map[string]any{"tag": "x", "type": "http", "listen": "127.0.0.1", "listen_port": 1})
	blob, _ = json.Marshal(raw)
	if _, err := singjson.UnmarshalExtendedContext[boxoption.Options](desync.BoxContext(context.Background()), blob); err == nil {
		t.Error("an `http` inbound parsed in the engine context: it registers only tun, socks and mixed")
	}

	// TUN mode is untouched: no reject rules, the log as built.
	raw2 := map[string]any{}
	_ = json.Unmarshal(body, &raw2)
	shapeStartConfig(raw2, 0, false)
	if in, _ := raw2["inbounds"].([]any)[0].(map[string]any); in["type"] != "tun" {
		t.Errorf("TUN mode: first inbound %v", in)
	}
	if rs, _ := raw2["route"].(map[string]any)["rules"].([]any); len(rs) != 1 {
		t.Errorf("TUN mode: rules %v, want only the config's own", rs)
	}
	if lg, _ := raw2["log"].(map[string]any); lg["disabled"] == true {
		t.Error("TUN mode: sing-box's log disabled")
	}
}

// #2: Start with no TUN fd carries, by HTTP CONNECT, by SOCKS5 with a
// domain and by an absolute-form GET, to names only the relay can
// resolve: the PC sent the name, not an address.
func TestProxyMode_StartsWithoutTunAndCarriesNamesToTheRelay(t *testing.T) {
	echo := echoServer(t)
	web := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello from %s", r.Host)
	})}
	wl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go web.Serve(wl)
	t.Cleanup(func() { web.Close() })
	relay := newMappingRelay(t, map[string]string{"echo.relay-only.test": "127.0.0.1", "web.relay-only.test": "127.0.0.1", "127.0.0.1": "127.0.0.1"})
	s, proxy := proxyModeDriver(t, relay.port)

	if !s.Connected() {
		t.Error("the driver does not report the instance up")
	}
	if CurrentRefreshInlet() == nil {
		t.Error("no refresh inlet published in proxy mode")
	}
	// The connection check is the same in both modes: it dials the
	// active outbound directly, not through an inbound.
	proofTarget := tlsTarget(t)
	if res := s.Prove(context.Background(), quickProof(proofTarget)); !res.OK {
		t.Errorf("the connection check failed in proxy mode: %+v", res)
	}

	c, status := httpConnect(t, proxy, fmt.Sprintf("echo.relay-only.test:%d", echo.Port))
	if !strings.HasPrefix(status, "200") || !echoes(c) {
		t.Errorf("HTTP CONNECT to a relay-only name: status %q, echo failed", status)
	}
	c.Close()

	c, rep := socks5Connect(t, proxy, "echo.relay-only.test", echo.Port)
	if rep != 0 || !echoes(c) {
		t.Errorf("SOCKS5 with a domain to a relay-only name: reply %d, echo failed", rep)
	}
	c.Close()

	pc, err := net.DialTimeout("tcp", proxy, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = pc.SetDeadline(time.Now().Add(5 * time.Second))
	port := wl.Addr().(*net.TCPAddr).Port
	fmt.Fprintf(pc, "GET http://web.relay-only.test:%d/ HTTP/1.1\r\nHost: web.relay-only.test:%d\r\nConnection: close\r\n\r\n", port, port)
	resp, err := http.ReadResponse(bufio.NewReader(pc), nil)
	if err != nil {
		t.Fatalf("absolute-form GET: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	pc.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(string(b), "hello from web.relay-only.test") {
		t.Errorf("absolute-form GET: %d %q", resp.StatusCode, b)
	}
	for _, h := range relay.seen() {
		if h != proofTarget && !strings.HasSuffix(strings.SplitN(h, ":", 2)[0], ".relay-only.test") {
			t.Errorf("the relay was asked for %q: something was resolved on the PC", h)
		}
	}
}

// #3: what a DNS-rebinding page can send — origin-form — is refused and
// reaches nothing. `GET /` is answered 400; `GET /` with Connection:
// Upgrade (which sing routes with an EMPTY host) is closed by the
// empty-host rule. The relay sees neither.
func TestProxyMode_OriginFormReachesNothing(t *testing.T) {
	relay := newMappingRelay(t, nil)
	_, proxy := proxyModeDriver(t, relay.port)

	ask := func(req string) (string, error) {
		c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		io.WriteString(c, req)
		b, err := io.ReadAll(c)
		return string(b), err
	}
	got, _ := ask("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n")
	if !strings.HasPrefix(got, "HTTP/1.1 400") {
		t.Errorf("origin-form GET: %q, want 400", firstLine(got))
	}
	got, _ = ask("GET / HTTP/1.1\r\nHost: 127.0.0.1\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	if strings.HasPrefix(got, "HTTP/1.1 1") || strings.HasPrefix(got, "HTTP/1.1 2") {
		t.Errorf("origin-form Upgrade: %q, want it closed without a success", firstLine(got))
	}
	time.Sleep(200 * time.Millisecond)
	if h := relay.seen(); len(h) != 0 {
		t.Errorf("the relay was asked for %v by origin-form requests", h)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// #4: loopback, private, link-local (the metadata address), IPv4-mapped
// and `localhost`, by CONNECT and by SOCKS5, carry nothing and reach
// nothing at the relay.
func TestProxyMode_PrivateDestinationsAreRejected(t *testing.T) {
	echo := echoServer(t)
	relay := newMappingRelay(t, map[string]string{"echo.relay-only.test": "127.0.0.1"})
	_, proxy := proxyModeDriver(t, relay.port)

	targets := []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "192.168.1.1", "10.1.2.3", "172.20.0.1",
		"169.254.169.254", "0.0.0.0", "::", "100.64.0.1", "224.0.0.1", "255.255.255.255", "ff02::1",
		"fe80::1", "fd00::1", "localhost", "a.localhost", "localhost.", "a.localhost."}
	for _, h := range targets {
		hp := net.JoinHostPort(h, fmt.Sprint(echo.Port))
		c, status := httpConnect(t, proxy, hp)
		if strings.HasPrefix(status, "200") && echoes(c) {
			t.Errorf("CONNECT %s carried", hp)
		}
		c.Close()
		c, rep := socks5Connect(t, proxy, h, echo.Port)
		if rep == 0 && echoes(c) {
			t.Errorf("SOCKS5 %s carried", hp)
		}
		c.Close()
	}
	// The control: the same session still carries a public name.
	c, status := httpConnect(t, proxy, fmt.Sprintf("echo.relay-only.test:%d", echo.Port))
	if !strings.HasPrefix(status, "200") || !echoes(c) {
		t.Errorf("control: CONNECT to a relay-only name failed (%q): the rejects proved nothing", status)
	}
	c.Close()
	for _, h := range relay.seen() {
		if !strings.HasPrefix(h, "echo.relay-only.test:") {
			t.Errorf("the relay was asked for %q", h)
		}
	}
}

// #4a: no destination in the output. sing-box writes "open connection to
// <destination>" at error level when the outbound's dial fails; in proxy
// mode its log is off. The control run (DAAL_SINGBOX_LOG=1, which sends
// it to stderr in a development build) shows the capture would see it.
// In a release build (`nofieldtest`) the variable is ignored, so the same
// run must show NO destination.
func TestProxyMode_NoDestinationInTheLogs(t *testing.T) {
	for _, logOn := range []bool{false, true} {
		t.Run(fmt.Sprintf("singbox_log=%t", logOn), func(t *testing.T) {
			if logOn {
				t.Setenv("DAAL_SINGBOX_LOG", "1")
			} else {
				t.Setenv("DAAL_SINGBOX_LOG", "")
			}
			name := fmt.Sprintf("unique-%d.nowhere.test", time.Now().UnixNano())
			var engineLines strings.Builder
			var elMu sync.Mutex
			restore := SetLogTapForTest(func(_ int, line string) {
				elMu.Lock()
				engineLines.WriteString(line + "\n")
				elMu.Unlock()
			})
			defer restore()
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			saved := os.Stderr
			os.Stderr = w
			var captured strings.Builder
			done := make(chan struct{})
			go func() { io.Copy(&captured, r); close(done) }()

			// A relay that is gone: the outbound's dial fails at once,
			// which is the path that logs "open connection to <name>".
			gone, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			gonePort := gone.Addr().(*net.TCPAddr).Port
			gone.Close()
			s, proxy := proxyModeDriver(t, gonePort)
			c, _ := httpConnect(t, proxy, name+":443")
			io.WriteString(c, "x")
			_, _ = io.ReadAll(c)
			c.Close()
			time.Sleep(300 * time.Millisecond)
			_ = s.Stop()
			os.Stderr = saved
			w.Close()
			<-done
			elMu.Lock()
			out := captured.String() + engineLines.String()
			elMu.Unlock()
			has := strings.Contains(out, name)
			logShown := logOn && singBoxLogEnvHonoured
			if !logShown && has {
				t.Errorf("the destination %q is in the output with sing-box's log off (DAAL_SINGBOX_LOG=1: %t)", name, logOn)
			}
			if logShown && !has {
				t.Errorf("control: with DAAL_SINGBOX_LOG=1 the destination is NOT in the output — the capture sees nothing, so the off case proves nothing; captured: %q", out)
			}
		})
	}
}

// #5: a move (a second Start) binds the same port; Stop frees it.
func TestProxyMode_MoveKeepsThePortAndStopFreesIt(t *testing.T) {
	echo := echoServer(t)
	relay := newMappingRelay(t, map[string]string{"echo.relay-only.test": "127.0.0.1"})
	s, proxy := proxyModeDriver(t, relay.port)
	port, _ := CurrentProxyInbound()
	if ProxyPortFree(port) {
		t.Fatal("the proxy port is free while the instance runs")
	}
	startProxyRoute(t, s, relay.port) // the move: Start again over a running instance
	c, status := httpConnect(t, proxy, fmt.Sprintf("echo.relay-only.test:%d", echo.Port))
	if !strings.HasPrefix(status, "200") || !echoes(c) {
		t.Errorf("after the move the same port does not carry: %q", status)
	}
	c.Close()
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	ok := false
	for i := 0; i < 50 && !ok; i++ {
		ok = ProxyPortFree(port)
		if !ok {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !ok {
		t.Error("Stop left the proxy port bound")
	}
}

// Without proxy mode and without a TUN, Start still refuses: the desktop
// engine never runs a route with no way in.
func TestProxyMode_OffAndNoTunStillRefuses(t *testing.T) {
	ClearProxyInbound()
	if CurrentTunFD() >= 0 {
		t.Skip("a TUN fd is set")
	}
	s := newSingBox()
	cfg, _ := BuildSingBoxConfig(routestore.RouteRow{RouteID: "r1", TransportFamily: "http"}, []byte(httpRoute(9)))
	body, _ := MarshalSingBox(cfg)
	if err := s.Start(context.Background(), body); err == nil || !strings.Contains(err.Error(), "TUN fd not set") {
		_ = s.Stop()
		t.Fatalf("Start with neither: %v, want the TUN refusal", err)
	}
}
