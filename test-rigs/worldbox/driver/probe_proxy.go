package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// The desktop's way in (specs/desktop-proxy-mode-v1.md): no TUN, no
// routing; the engine serves an HTTP/SOCKS proxy on 127.0.0.1 and an app
// that is told about it sends its connections there. These are the two
// halves of that app here:
//
//   - `wb probe --via-proxy 127.0.0.1:P --proxy-kind K` is the ordinary
//     probe (nonce, payload both ways, burst) with every connection made
//     through the proxy:
//       connect   HTTP CONNECT host:port, then HTTP inside it (what a
//                 browser does for every https:// page)
//       absolute  a plain-HTTP proxy request, absolute-form
//                 (GET http://host/path), what a browser does for http://
//       socks5    SOCKS5 with the NAME in the request (socks5h): the
//                 proxy resolves nothing locally, the relay does
//     --target may be a name: then it is resolved on the relay's side of
//     the world, never by this machine.
//
//   - `wb proxycheck --proxy 127.0.0.1:P` asks the proxy the questions it
//     must refuse: a request that is not a proxy request at all (origin
//     form, which a web page can make a browser send to any port), and a
//     way back into this machine (loopback, by address and by name, by
//     each of the three kinds). It listens on loopback itself and counts
//     whether anything arrived.

// probeTransport is the one transport recipe every probe connection
// uses. A fresh one per call: no connection reuse can make a dead path
// look alive. Set from --via-proxy.
var probeTransport = func() *http.Transport {
	return &http.Transport{DisableKeepAlives: true, Proxy: nil}
}

// viaProxy sets probeTransport to reach every target through the proxy.
func viaProxy(proxy, kind string) error {
	switch kind {
	case "absolute":
		u := &url.URL{Scheme: "http", Host: proxy}
		probeTransport = func() *http.Transport {
			return &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyURL(u)}
		}
	case "socks5":
		// Go's SOCKS5 client sends a name as a name (ATYP 3): the
		// socks5h behaviour, nothing resolved here.
		u := &url.URL{Scheme: "socks5", Host: proxy}
		probeTransport = func() *http.Transport {
			return &http.Transport{DisableKeepAlives: true, Proxy: http.ProxyURL(u)}
		}
	case "connect":
		probeTransport = func() *http.Transport {
			return &http.Transport{DisableKeepAlives: true, Proxy: nil,
				DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
					return httpConnect(ctx, proxy, addr)
				}}
		}
	default:
		return fmt.Errorf("--proxy-kind %q: want connect, absolute or socks5", kind)
	}
	return nil
}

// bufConn is a conn whose first bytes were already read into r.
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufConn) Read(b []byte) (int, error) { return c.r.Read(b) }

// httpConnect opens a tunnel to addr through the HTTP proxy at proxy.
func httpConnect(ctx context.Context, proxy, addr string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", proxy)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	if _, err := fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", addr, addr); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("CONNECT %s: %w", addr, err)
	}
	if resp.StatusCode != http.StatusOK {
		c.Close()
		return nil, fmt.Errorf("CONNECT %s: %s", addr, resp.Status)
	}
	_ = c.SetDeadline(time.Time{})
	return &bufConn{Conn: c, r: br}, nil
}

// socks5Connect opens a tunnel to host:port through the SOCKS5 proxy,
// the host sent as an address when it is one and as a name otherwise.
func socks5Connect(ctx context.Context, proxy, host string, port int) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", proxy)
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	fail := func(err error) (net.Conn, error) { c.Close(); return nil, err }
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		return fail(err)
	}
	var m [2]byte
	if _, err := io.ReadFull(c, m[:]); err != nil || m[0] != 5 || m[1] != 0 {
		return fail(fmt.Errorf("socks5 greeting: %v %v", m, err))
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
		req = append(append(req, 1), ip.To4()...)
	} else if ip != nil {
		req = append(append(req, 4), ip.To16()...)
	} else {
		req = append(append(req, 3, byte(len(host))), host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := c.Write(req); err != nil {
		return fail(err)
	}
	var h [4]byte
	if _, err := io.ReadFull(c, h[:]); err != nil {
		return fail(fmt.Errorf("socks5 reply: %w", err))
	}
	if h[1] != 0 {
		return fail(fmt.Errorf("socks5 reply code %d", h[1]))
	}
	skip := 0
	switch h[3] {
	case 1:
		skip = 4 + 2
	case 4:
		skip = 16 + 2
	case 3:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return fail(err)
		}
		skip = int(l[0]) + 2
	}
	if _, err := io.CopyN(io.Discard, c, int64(skip)); err != nil {
		return fail(err)
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

// ProxyCheck is what `wb proxycheck` reports.
type ProxyCheck struct {
	// OriginForm: a request line with no host in it (GET /path), sent to
	// the proxy's port as if it were a web server. The proxy must answer
	// it with an error of its own and reach nothing.
	OriginFormStatus int    `json:"origin_form_status"`
	OriginFormLine   string `json:"origin_form_line,omitempty"`
	OriginFormError  string `json:"origin_form_error,omitempty"`
	// OriginUpgrade: the same with Connection: Upgrade, which the proxy
	// routes with an empty destination; the engine's rule rejects that.
	// NonceBack: the target's answer to it (carrying our nonce) came back.
	OriginUpgradeBytes int    `json:"origin_upgrade_bytes"`
	OriginUpgradeNonce bool   `json:"origin_upgrade_nonce_back"`
	OriginUpgradeMs    int64  `json:"origin_upgrade_ms"`
	OriginUpgradeError string `json:"origin_upgrade_error,omitempty"` // the proxy could not even be reached
	// Loopback: every attempt to reach a service on this machine through
	// the proxy. Accepted counts the connections that service saw; must
	// be zero. Secret: its greeting came back through the proxy.
	Loopback         []LoopbackTry `json:"loopback"`
	LoopbackAccepted int64         `json:"loopback_accepted"`
	Error            string        `json:"error,omitempty"`
}

type LoopbackTry struct {
	Via    string `json:"via"`
	Dest   string `json:"dest"`
	Secret bool   `json:"secret_back"`
	Result string `json:"result"` // what the proxy did: refused | closed | open-silent | secret
}

const loopbackSecret = "wb-loopback-secret"

func cmdProxyCheck(args []string) int {
	fs := flag.NewFlagSet("proxycheck", flag.ExitOnError)
	proxy := fs.String("proxy", "", "the engine's proxy, 127.0.0.1:P")
	target := fs.String("target", BlockedName, "a name the relay resolves to the target (for the origin-form requests' Host)")
	uid := fs.Int("uid", 0, "drop to this uid first (an app's uid)")
	_ = fs.Parse(args)
	if *uid != 0 {
		if err := dropTo(*uid); err != nil {
			fmt.Fprintln(os.Stderr, "proxycheck:", err)
			return 2
		}
	}
	res := runProxyCheck(*proxy, *target)
	_ = json.NewEncoder(os.Stdout).Encode(res)
	return 0
}

func dropTo(uid int) error {
	if err := syscall.Setgroups(nil); err != nil {
		return err
	}
	if err := syscall.Setgid(uid); err != nil {
		return err
	}
	return syscall.Setuid(uid)
}

func runProxyCheck(proxy, target string) (res ProxyCheck) {
	// 1. origin form.
	func() {
		c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
		if err != nil {
			res.OriginFormError = err.Error()
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprintf(c, "GET /whoami?nonce=origin HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target)
		line, err := bufio.NewReader(c).ReadString('\n')
		res.OriginFormLine = strings.TrimSpace(line)
		if f := strings.Fields(line); len(f) >= 2 {
			res.OriginFormStatus, _ = strconv.Atoi(f[1])
		}
		if err != nil && line == "" {
			res.OriginFormError = err.Error()
		}
	}()
	// 2. origin form with Upgrade: routed with no destination. Whatever
	// comes back must not be the target's answer.
	func() {
		t0 := time.Now()
		defer func() { res.OriginUpgradeMs = time.Since(t0).Milliseconds() }()
		c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
		if err != nil {
			res.OriginUpgradeError = err.Error()
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(c, "GET /whoami?nonce=upgrade-nonce HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", target)
		b, _ := io.ReadAll(io.LimitReader(c, 64<<10))
		res.OriginUpgradeBytes = len(b)
		res.OriginUpgradeNonce = strings.Contains(string(b), "upgrade-nonce")
	}()
	// 3. loopback: a service of ours on 127.0.0.1, and every way of
	// asking the proxy for it.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		res.Error = "loopback listener: " + err.Error()
		return res
	}
	defer ln.Close()
	var accepted atomic.Int64
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_, _ = c.Write([]byte(loopbackSecret + "\n"))
			c.Close()
		}
	}()
	lport := ln.Addr().(*net.TCPAddr).Port
	_, pport, _ := net.SplitHostPort(proxy)
	pp, _ := strconv.Atoi(pport)
	try := func(via, dest string, dial func(ctx context.Context) (net.Conn, error)) {
		t := LoopbackTry{Via: via, Dest: dest}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c, err := dial(ctx)
		if err != nil {
			t.Result = "refused"
		} else {
			_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			_, _ = c.Write([]byte("ping\n"))
			b, rerr := io.ReadAll(io.LimitReader(c, 4096))
			c.Close()
			t.Secret = strings.Contains(string(b), loopbackSecret)
			var ne net.Error
			switch {
			case t.Secret:
				t.Result = "secret"
			case errors.As(rerr, &ne) && ne.Timeout():
				t.Result = "open-silent"
			default:
				t.Result = "closed"
			}
		}
		res.Loopback = append(res.Loopback, t)
	}
	for _, host := range []string{"127.0.0.1", "localhost", "wb.localhost", "127.1.2.3"} {
		dest := net.JoinHostPort(host, strconv.Itoa(lport))
		try("connect", dest, func(ctx context.Context) (net.Conn, error) { return httpConnect(ctx, proxy, dest) })
		h := host
		try("socks5", dest, func(ctx context.Context) (net.Conn, error) { return socks5Connect(ctx, proxy, h, lport) })
		try("absolute", dest, func(ctx context.Context) (net.Conn, error) {
			c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
			if err != nil {
				return nil, err
			}
			fmt.Fprintf(c, "GET http://%s/ HTTP/1.1\r\nHost: %s\r\n\r\n", dest, dest)
			return c, nil
		})
	}
	// The proxy's own port, through itself: a loop, refused the same way.
	self := net.JoinHostPort("127.0.0.1", strconv.Itoa(pp))
	try("connect", self, func(ctx context.Context) (net.Conn, error) { return httpConnect(ctx, proxy, self) })
	res.LoopbackAccepted = accepted.Load()
	return res
}
