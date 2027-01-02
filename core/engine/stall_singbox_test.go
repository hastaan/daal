//go:build singbox

package engine

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	boxoption "github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/buf"
	singjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// echoTarget answers every byte it is sent with the same byte.
func echoTarget(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range held {
			c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
			go io.Copy(c, c)
		}
	}()
	return ln.Addr().String()
}

// startTrackedClient starts a client box with an HTTP/SOCKS inbound on
// loopback whose traffic goes to the active outbound `profile`, with the
// stall tracker on it exactly as singBox.Start wires it. Returns the
// inbound's address.
func startTrackedClient(t *testing.T, profile string, w *stallWatch) string {
	t.Helper()
	return startTrackedClientWith(t, profile, stallTracker{w: w})
}

func startTrackedClientWith(t *testing.T, profile string, tracker stallTracker) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	var ob map[string]any
	if err := json.Unmarshal([]byte(profile), &ob); err != nil {
		t.Fatal(err)
	}
	ob["tag"] = activeTag
	cfg := map[string]any{
		"log":       map[string]any{"disabled": true},
		"inbounds":  []any{map[string]any{"type": "mixed", "tag": "in", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds": []any{ob, map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"final": activeTag},
	}
	body, _ := json.Marshal(cfg)
	ctx, cancel := context.WithCancel(include.Context(context.Background()))
	options, err := singjson.UnmarshalExtendedContext[boxoption.Options](ctx, body)
	if err != nil {
		cancel()
		t.Fatalf("client options: %v", err)
	}
	inst, err := box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		cancel()
		t.Fatalf("client box.New: %v", err)
	}
	inst.Router().AppendTracker(tracker)
	if err := inst.Start(); err != nil {
		cancel()
		t.Fatalf("client Start: %v", err)
	}
	t.Cleanup(func() { tracker.w.close(); _ = closeInstance(inst, cancel) })
	return fmt.Sprintf("127.0.0.1:%d", port)
}

// connectThrough opens a tunnel to target through the client's HTTP
// CONNECT inbound.
func connectThrough(t *testing.T, proxy, target string) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", proxy, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target)
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		c.Close()
		t.Fatalf("CONNECT: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		c.Close()
		t.Fatalf("CONNECT: %s", resp.Status)
	}
	_ = c.SetDeadline(time.Time{})
	return c
}

// The tracker on a real instance: traffic that comes back holds the
// stall off; once a filter swallows the relay, a request that gets
// nothing back fires it within `after` — multiplexed or not.
func TestStallTracker_SwallowedRelayFires(t *testing.T) {
	for _, tc := range []struct {
		name, profile string
		mux           bool
	}{
		{"plain", plainTrojan, false},
		{"muxed", muxedTrojan, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mux {
				skipMuxUnderRace(t)
			}
			echo := echoTarget(t)
			hop := startCensorHop(t, startRelayBox(t))
			fired := make(chan struct{}, 4)
			w := newStallWatch(300*time.Millisecond, time.Hour, func(Stall) {
				select {
				case fired <- struct{}{}:
				default:
				}
			})
			proxy := startTrackedClient(t, fmt.Sprintf(tc.profile, hop.port), w)

			// Healthy: a request answered at once fires nothing.
			c := connectThrough(t, proxy, echo)
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			if _, err := c.Write([]byte("hi")); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 2)
			if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hi" {
				t.Fatalf("echo through the tunnel: %q %v", buf, err)
			}
			select {
			case <-fired:
				t.Fatal("a stall fired on a tunnel that answered")
			case <-time.After(700 * time.Millisecond):
			}

			// The relay is swallowed: the app sends and nothing returns.
			hop.block()
			start := time.Now()
			if _, err := c.Write([]byte("again")); err != nil {
				t.Fatal(err)
			}
			select {
			case <-fired:
				if took := time.Since(start); took > 2*time.Second {
					t.Fatalf("the stall fired after %s", took)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("no stall on a swallowed relay")
			}
		})
	}
}

// fakeOutbound is an outbound that is only a tag.
type fakeOutbound struct {
	adapter.Outbound
	tag string
}

func (o fakeOutbound) Tag() string { return o.tag }

// fakePacketConn hands out one packet per ReadPacket and swallows writes.
type fakePacketConn struct {
	N.PacketConn
}

func (fakePacketConn) ReadPacket(b *buf.Buffer) (M.Socksaddr, error) {
	_, err := b.Write([]byte("query"))
	return M.ParseSocksaddr("1.1.1.1:53"), err
}

func (fakePacketConn) WritePacket(b *buf.Buffer, _ M.Socksaddr) error {
	b.Release()
	return nil
}

// D1: the apps' DNS to the active outbound is watched. Queries with no
// answer make a fresh stall; an answer holds it off. Other UDP, and DNS
// to any other outbound, is handed back untouched.
func TestStallTracker_DNSCountsAndAnswers(t *testing.T) {
	route := func(w *stallWatch, tag string, port uint16) (N.PacketConn, N.PacketConn) {
		in := fakePacketConn{}
		md := adapter.InboundContext{Destination: M.ParseSocksaddrHostPort("1.1.1.1", port)}
		return in, stallTracker{w: w}.RoutedPacketConnection(context.Background(), in, md, nil, fakeOutbound{tag: tag})
	}
	read := func(c N.PacketConn) {
		b := buf.NewPacket()
		defer b.Release()
		if _, err := c.ReadPacket(b); err != nil {
			t.Fatal(err)
		}
	}
	write := func(c N.PacketConn) {
		b := buf.NewPacket()
		_, _ = b.Write([]byte("answer"))
		if err := c.WritePacket(b, M.ParseSocksaddr("1.1.1.1:53")); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("unanswered", func(t *testing.T) {
		w, n, fresh := recordingWatch(30*time.Millisecond, time.Hour)
		defer w.close()
		_, c := route(w, activeTag, 53)
		read(c)
		read(c)
		if got := waitFires(n, 1, time.Second); got != 1 || !fresh.Load() {
			t.Fatalf("fired %d (fresh=%v), want one fresh stall", got, fresh.Load())
		}
	})
	t.Run("answered", func(t *testing.T) {
		w, n, _ := recordingWatch(30*time.Millisecond, time.Hour)
		defer w.close()
		_, c := route(w, activeTag, 53)
		read(c)
		read(c)
		write(c)
		time.Sleep(80 * time.Millisecond)
		if n.Load() != 0 {
			t.Fatal("an answered query fired a stall")
		}
	})
	t.Run("other UDP untouched", func(t *testing.T) {
		w, n, _ := recordingWatch(10*time.Millisecond, time.Hour)
		defer w.close()
		for _, tc := range []struct {
			tag  string
			port uint16
		}{{activeTag, 443}, {"direct", 53}} {
			in, c := route(w, tc.tag, tc.port)
			if c != in {
				t.Fatalf("%s:%d: the conn was wrapped", tc.tag, tc.port)
			}
			read(c)
			read(c)
		}
		time.Sleep(40 * time.Millisecond)
		if n.Load() != 0 || w.hasTimer() {
			t.Fatal("UDP that is not the apps' DNS through the tunnel was watched")
		}
	})
}

// DNS over TLS (Android's Private DNS, "Automatic") keeps one
// connection to the resolver for many queries: each query there counts
// as an open, so two unanswered ones on a kept connection make a fresh
// stall, and an answer clears them. Other TCP keeps the plain rule (one
// open per connection). Review finding engine-B-2.
func TestStallTracker_KeptDNSConnectionCountsEachQuery(t *testing.T) {
	// The tracked conn is the apps' side: what sing-box reads from it is
	// what the app sent (a query); what it writes is the answer.
	kept := func(w *stallWatch, port uint16) (tracked, app net.Conn) {
		a, b := net.Pipe()
		t.Cleanup(func() { a.Close(); b.Close() })
		md := adapter.InboundContext{Destination: M.ParseSocksaddrHostPort("1.1.1.1", port)}
		tracked = stallTracker{w: w}.RoutedConnection(context.Background(), a, md, nil, fakeOutbound{tag: activeTag})
		// A kept connection that has had its answer: the open of the
		// connection itself is answered for.
		w.answered()
		return tracked, b
	}
	send := func(tracked, app net.Conn, q string) {
		go func() { _, _ = app.Write([]byte(q)) }()
		b := make([]byte, 16)
		if _, err := tracked.Read(b); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("853: two queries on a kept connection", func(t *testing.T) {
		w, n, fresh := recordingWatch(30*time.Millisecond, time.Hour)
		defer w.close()
		c, app := kept(w, 853)
		send(c, app, "q1")
		send(c, app, "q2")
		if got := waitFires(n, 1, time.Second); got != 1 || !fresh.Load() {
			t.Fatalf("fired %d (fresh=%v), want one fresh stall", got, fresh.Load())
		}
	})
	t.Run("853: answered queries fire nothing", func(t *testing.T) {
		w, n, _ := recordingWatch(30*time.Millisecond, time.Hour)
		defer w.close()
		c, app := kept(w, 853)
		send(c, app, "q1")
		send(c, app, "q2")
		go func() { _, _ = io.ReadFull(app, make([]byte, 6)) }()
		if _, err := c.Write([]byte("answer")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(80 * time.Millisecond)
		if n.Load() != 0 {
			t.Fatal("answered queries fired a stall")
		}
	})
	t.Run("443: two writes on a kept connection are not fresh", func(t *testing.T) {
		w, n, fresh := recordingWatch(30*time.Millisecond, time.Hour)
		defer w.close()
		c, app := kept(w, 443)
		send(c, app, "w1")
		send(c, app, "w2")
		if got := waitFires(n, 1, time.Second); got != 1 || fresh.Load() {
			t.Fatalf("fired %d (fresh=%v), want one stall that is not fresh", got, fresh.Load())
		}
	})
}

// GIVEBACK-STALL-MISSED (wave 11): only a proof that passes vouches for
// the silence the apps saw before it, and a multiplexed session that is
// already open cannot fake that pass once the relay is swallowed (its
// stream "dials" and the handshake through it never comes back). So the
// opens before a passing proof are vouched for, and the opens before a
// failing one are not: the stall after them is fresh.
func TestSingBoxProve_OnlyAPassVouchesForTheSilence(t *testing.T) {
	skipMuxUnderRace(t)
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer target.Close()
	hop := startCensorHop(t, startRelayBox(t))
	sub, cancel := startTestSubject(t, fmt.Sprintf(muxedTrojan, hop.port))
	defer closeInstance(sub.inst, cancel)
	w := newStallWatch(time.Hour, time.Hour, func(Stall) {})
	defer w.close()
	s := newSingBox()
	s.instance, s.kind, s.twin, s.stall = sub.inst, sub.kind, sub.twin, w
	cfg := quickProof(target.Listener.Addr().String())
	cfg.AttemptTimeout = 600 * time.Millisecond

	w.open()
	w.open()
	if res := s.Prove(context.Background(), cfg); !res.OK {
		t.Fatalf("the route did not prove before the block: %v", res.Err)
	}
	if w.fresh() {
		t.Fatal("opens before a passing proof are still fresh")
	}

	hop.block()
	w.open()
	w.open()
	if res := s.Prove(context.Background(), cfg); res.OK {
		t.Fatal("a swallowed route proved through its open mux session")
	}
	if !w.fresh() {
		t.Fatal("a failing proof vouched for the silence")
	}
}

// The flow book on a real instance: what an app got before the relay was
// swallowed is counted, its unanswered request is seen, and closing the
// connection moves it from open to ended.
func TestStallTracker_CountsWhatPassedBeforeTheSilence(t *testing.T) {
	echo := echoTarget(t)
	hop := startCensorHop(t, startRelayBox(t))
	w := newStallWatch(time.Hour, time.Hour, func(Stall) {})
	b, lines, pass := testFlowBook()
	proxy := startTrackedClientWith(t, fmt.Sprintf(plainTrojan, hop.port), stallTracker{w: w, flows: b})
	c := connectThrough(t, proxy, echo)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	msg := make([]byte, 20<<10)
	go func() { _, _ = c.Write(msg) }()
	if _, err := io.ReadFull(c, msg); err != nil {
		t.Fatal(err)
	}
	hop.block()
	if _, err := c.Write([]byte("again")); err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("never: %s", what)
			}
		}
	}
	waitFor("the last request counted", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for f := range b.open {
			return f.up.Load() == 20<<10+5 && f.down.Load() == 20<<10
		}
		return false
	})
	pass(StallAfter)
	b.note("stall")
	if got := (*lines)[0]; !strings.Contains(got, " max_kb=20,20 open=1 open_wait=1 open_down=0,0,0,0,1,0,0,0") {
		t.Fatalf("got %q", got)
	}
	c.Close()
	waitFor("the connection ended", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.ended == 1 && b.wait == 1 && len(b.open) == 0
	})
}
