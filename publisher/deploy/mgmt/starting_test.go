package mgmt

// R33 (MGMT-LATE-AFTER-BOOT): right after a power-on the relay serves
// people on 443 while its management service still waits for the clock.
// The management port then REFUSES (nothing listens; the firewall let
// the call in). That is not "this network's address": the call waits a
// bounded time for the port, and if it never comes it says the relay may
// still be starting (E_RELAY_STARTING). Nothing is sent twice.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func init() {
	// No test waits the real 100 s for a relay that never starts.
	startWait = 2 * time.Second
	startPause = 50 * time.Millisecond
}

// neverRefused models a cloud firewall that drops (loopback refuses).
func neverRefused(t *testing.T) {
	t.Helper()
	old := isRefused
	isRefused = func(error) bool { return false }
	t.Cleanup(func() { isRefused = old })
}

func setStartWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := startWait
	startWait = d
	t.Cleanup(func() { startWait = old })
}

func allData(net.IP) error { return nil }

// startLater starts a box on ip:port after d, from a goroutine.
func startLater(t *testing.T, ip string, port int, pub ed25519.PublicKey, d time.Duration) <-chan *addrBox {
	t.Helper()
	h := rotateBox(t, pub)
	ch := make(chan *addrBox, 1)
	go func() {
		time.Sleep(d)
		l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
		if err != nil {
			t.Errorf("listen %s:%d: %v", ip, port, err)
			ch <- nil
			return
		}
		ch <- startAddrBoxOn(t, l, h, nil)
	}()
	return ch
}

// Two addresses, both refuse at first (the relay is booting), the data
// port answers: the call waits and then goes through, once.
func TestLocate_StartingRelayIsWaitedFor(t *testing.T) {
	quickLocate(t, allData)
	setStartWait(t, 3*time.Second)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	later := startLater(t, "127.0.0.2", port, pub, 400*time.Millisecond)
	rec := addrRec(testPin(t), port, "127.0.0.2", "127.0.0.1")
	prov := &stubProvider{}
	if _, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatalf("rotate on a relay that started late: %v", err)
	}
	b := <-later
	if b == nil {
		t.FailNow()
	}
	if n := b.requests.Load(); n != 2 { // /health + /rotate-credentials
		t.Fatalf("requests = %d, want 2 (one capability probe, one rotation)", n)
	}
	assertWindowBalanced(t, prov, 1)
}

// A one-address record makes no locate handshake: the call's own
// connect is refused, nothing was sent, so it is run again once the
// port answers.
func TestLocate_SingleAddressStartingRelayIsWaitedFor(t *testing.T) {
	quickLocate(t, allData)
	setStartWait(t, 3*time.Second)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	later := startLater(t, "127.0.0.1", port, pub, 400*time.Millisecond)
	rec := addrRec(testPin(t), port, "127.0.0.1", "")
	prov := &stubProvider{}
	if _, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2"); err != nil {
		t.Fatalf("rotate on a one-address relay that started late: %v", err)
	}
	b := <-later
	if b == nil {
		t.FailNow()
	}
	if n := b.requests.Load(); n != 2 {
		t.Fatalf("requests = %d, want 2 (the call is sent once)", n)
	}
	assertWindowBalanced(t, prov, 1)
}

// The port never comes: the call ends within the bound, with its own
// code, and the text does not blame this network's address.
func TestLocate_StartingRelayGivesUpWithItsOwnCode(t *testing.T) {
	for _, server := range []string{"127.0.0.1", ""} {
		t.Run("server="+server, func(t *testing.T) {
			quickLocate(t, allData)
			setStartWait(t, 600*time.Millisecond)
			_, priv, _ := ed25519.GenerateKey(rand.Reader)
			port := freePort(t)
			rec := addrRec(testPin(t), port, "127.0.0.2", server)
			prov := &stubProvider{}
			start := time.Now()
			_, err := RotateCredentialsWithFW(context.Background(), prov, rec, priv, "1.2.3.4", "r2")
			if !errors.Is(err, ErrRelayStarting) || errors.Is(err, ErrCallerNotAllowed) || errors.Is(err, ErrRelayUnreachable) {
				t.Fatalf("err = %v", err)
			}
			if !strings.HasPrefix(err.Error(), "E_RELAY_STARTING:") {
				t.Fatalf("text %q", err.Error())
			}
			// Refused connects only, in locate or in the call: nothing
			// was sent (wave 11 E2).
			if !strings.HasPrefix(err.Error(), "E_RELAY_STARTING: sent=none: ") || !NothingSent(err) {
				t.Fatalf("not marked as nothing sent: %q", err.Error())
			}
			for _, m := range []string{"firewall", "network's address"} {
				if strings.Contains(err.Error(), m) {
					t.Fatalf("text carries %q: %s", m, err)
				}
			}
			if el := time.Since(start); el > 3*time.Second {
				t.Fatalf("took %v", el)
			}
			assertWindowBalanced(t, prov, 1)
		})
	}
}

// A call that got an answer is never run again, even when a later
// connect of it was refused: it may have changed something.
func TestWindow_NeverRerunsAfterAnAnswer(t *testing.T) {
	refused := func() error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	for _, tc := range []struct {
		name     string
		answered bool
		want     int32
	}{{"answered", true, 1}, {"nothing answered", false, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			quickLocate(t, allData)
			pub, _, _ := ed25519.GenerateKey(rand.Reader)
			port := freePort(t)
			// The port answers a handshake, so the wait ends at once.
			startAddrBox(t, "127.0.0.1", port, rotateBox(t, pub), nil)
			rec := addrRec(testPin(t), port, "127.0.0.1", "")
			prov := &stubProvider{}
			var calls atomic.Int32
			_, err := withFirewallWindowOpts(context.Background(), prov, rec, "1.2.3.4", defaultReach, func(cli *Client) (struct{}, error) {
				calls.Add(1)
				if tc.answered {
					cli.answered.Add(1)
				}
				return struct{}{}, refused()
			})
			if !errors.Is(err, ErrRelayStarting) {
				t.Fatalf("err = %v", err)
			}
			if n := calls.Load(); n != tc.want {
				t.Fatalf("fn ran %d times, want %d", n, tc.want)
			}
			assertWindowBalanced(t, prov, 1)
		})
	}
}

// Health reports a relay still starting at once, and not as a stale
// caller.
func TestHealth_StartingRelayIsNotCallerSuspect(t *testing.T) {
	quickLocate(t, allData)
	setStartWait(t, 10*time.Second)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	port := freePort(t)
	rec := addrRec(testPin(t), port, "127.0.0.2", "")
	start := time.Now()
	h := HealthWithFWOpts(context.Background(), &stubProvider{}, rec, priv, "1.2.3.4", time.Second, false)
	if h.State != MgmtNoAnswer || h.CallerSuspect {
		t.Fatalf("health = %+v", h)
	}
	if !strings.HasPrefix(h.Error, "E_RELAY_STARTING:") {
		t.Fatalf("error = %q", h.Error)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Fatalf("health waited %v", el)
	}
}

// classifyUnreached: a refusal on every address that answers people is
// a relay starting; any such address that was silent keeps the stale
// caller reading.
func TestClassifyUnreached_RefusedVersusDropped(t *testing.T) {
	quickLocate(t, allData)
	c := &Client{}
	cands := []candidate{{ip: net.ParseIP("203.0.113.1"), role: RoleInUse}, {ip: net.ParseIP("203.0.113.2"), role: RoleServer}}
	mk := func(r1, r2 bool) []AddressState {
		return []AddressState{
			{IP: "203.0.113.1", Mgmt: AddrNoAnswer, Data: AddrAnswers, refused: r1},
			{IP: "203.0.113.2", Mgmt: AddrNoAnswer, Data: AddrAnswers, refused: r2},
		}
	}
	err := c.classifyUnreached(context.Background(), cands, mk(true, true), nil)
	if !errors.Is(err, ErrRelayStarting) || len(startingAddrs(err)) != 2 {
		t.Fatalf("refused only: %v", err)
	}
	if err := c.classifyUnreached(context.Background(), cands, mk(true, false), nil); !errors.Is(err, ErrCallerNotAllowed) || startingAddrs(err) != nil {
		t.Fatalf("refused + dropped: %v", err)
	}
	dead := []AddressState{
		{IP: "203.0.113.1", Mgmt: AddrNoAnswer, Data: AddrNoAnswer, refused: true},
		{IP: "203.0.113.2", Mgmt: AddrNoAnswer, Data: AddrNoAnswer, refused: true},
	}
	if err := c.classifyUnreached(context.Background(), cands, dead, nil); !errors.Is(err, ErrRelayUnreachable) {
		t.Fatalf("nothing answers: %v", err)
	}
	if !isRefused(&net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}) || isRefused(context.DeadlineExceeded) {
		t.Fatal("isRefused")
	}
}
