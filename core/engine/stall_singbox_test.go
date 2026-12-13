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
	"sync"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	boxoption "github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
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
	inst.Router().AppendTracker(stallTracker{w: w})
	if err := inst.Start(); err != nil {
		cancel()
		t.Fatalf("client Start: %v", err)
	}
	t.Cleanup(func() { w.close(); _ = closeInstance(inst, cancel) })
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
			w := newStallWatch(300*time.Millisecond, time.Hour, func() {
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
