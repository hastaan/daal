//go:build singbox && linux

package engine

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"syscall"
	"testing"
	"time"

	"daal/core/diagnostics"
)

// silentAddress is an address whose SYN nobody answers, on loopback: a
// listener with a backlog of 0 whose one queued connection is never
// accepted. Linux drops every SYN to a listener whose accept queue is
// full (tcp_conn_request), so a connect there waits out its own timeout,
// as one to a blocked relay address does. Skips where the kernel
// answers anyway.
func silentAddress(t *testing.T) int {
	t.Helper()
	_, port := silentListener(t)
	return port
}

// silentListener is silentAddress with the listening socket's fd.
func silentListener(t *testing.T) (fd, port int) {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Listen(fd, 0); err != nil {
		t.Fatal(err)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatal(err)
	}
	port = sa.(*syscall.SockaddrInet4).Port
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for i := 0; i < 2; i++ {
		if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
			t.Cleanup(func() { _ = c.Close() })
		}
	}
	if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		_ = c.Close()
		t.Skip("this kernel answers a SYN beyond a full accept queue; no silent address on loopback")
	}
	return fd, port
}

const plainVless = `{"type":"vless","server":"127.0.0.1","server_port":%d,"uuid":"b831381d-6324-4d53-ad4f-8cda48b30811",` +
	`"tls":{"enabled":true,"server_name":"cover.example","insecure":true}}`

// AUTO-2 / MP-38. The automatic connect's proof (StopAtUnreachedRelay)
// of a route whose address answers nothing ends after ONE attempt
// budget: the reach check settles the first attempt's timeout as it
// ends, and the stop sees a relay that was never reached. Without
// StopAtUnreachedRelay the proof keeps every attempt, as before.
func TestProveInstance_SilentAddressCostsOneAttempt(t *testing.T) {
	for _, profile := range []string{plainVless, muxedVless} {
		if profile == muxedVless {
			// Only the multiplexed case dials sing-mux; the plain one
			// still runs under -race.
			skipMuxUnderRace(t)
		}
		port := silentAddress(t)
		inst, kind, cancel := startTestBox(t, fmt.Sprintf(profile, port))
		cfg := quickProof("192.0.2.1:443", "192.0.2.2:443")
		cfg.StopAtUnreachedRelay = true
		t0 := time.Now()
		res := proveInstance(context.Background(), inst, kind, cfg)
		took := time.Since(t0)
		if res.OK {
			t.Fatal("a silent address proved")
		}
		lead, _ := earlyReachTiming(cfg.AttemptTimeout)
		if res.Attempts != 1 || took > cfg.AttemptTimeout+lead+700*time.Millisecond {
			t.Errorf("muxed=%t: %d attempts in %s; a silent address costs one attempt (%s, lead %s)", profile == muxedVless,
				res.Attempts, took.Round(10*time.Millisecond), cfg.AttemptTimeout, lead)
		}
		if res.Observation.Phase != diagnostics.PhaseReach || res.Observation.Progress {
			t.Errorf("phase %q progress=%t (%q), want the relay unreached", res.Observation.Phase, res.Observation.Progress, res.Observation.Message)
		}
		if got := res.Category(); got != diagnostics.TCPConnectTimeout {
			t.Errorf("category %s, want tcp_connect_timeout", got)
		}

		// The same proof without the stop keeps both attempts.
		cfg.StopAtUnreachedRelay = false
		if res := proveInstance(context.Background(), inst, kind, cfg); res.OK || res.Attempts != 2 {
			t.Errorf("without StopAtUnreachedRelay: %d attempts, want 2", res.Attempts)
		}
		_ = closeInstance(inst, cancel)
	}
}

// The early check does not stop a proof whose relay answers its SYN:
// a swallowed ClientHello is tls_handshake_failed and every attempt is
// made.
func TestProveInstance_StopAtUnreachedRelayKeepsAnAnsweringAddress(t *testing.T) {
	skipMuxUnderRace(t)
	port := silentRelay(t)
	inst, kind, cancel := startTestBox(t, fmt.Sprintf(muxedVless, port))
	defer closeInstance(inst, cancel)
	cfg := quickProof("192.0.2.1:443", "192.0.2.2:443")
	cfg.StopAtUnreachedRelay = true
	res := proveInstance(context.Background(), inst, kind, cfg)
	if res.OK {
		t.Fatal("a relay that never answers the ClientHello proved")
	}
	if res.Attempts < 2 {
		t.Fatalf("%d attempts; an address that answers is not an unreached relay", res.Attempts)
	}
	if got := res.Category(); got != diagnostics.TLSHandshakeFailed {
		t.Fatalf("category = %s (phase %q), want tls_handshake_failed", got, res.Observation.Phase)
	}
}

func TestEarlyReachTiming(t *testing.T) {
	// The budget is always the whole attempt's: the SYN window of the
	// early check is never shorter than the one beside a second attempt
	// was (CEN-O5).
	for _, tc := range []struct{ attempt, lead, budget time.Duration }{
		{4 * time.Second, time.Second, 4 * time.Second},
		{10 * time.Second, time.Second, 10 * time.Second},
		{1500 * time.Millisecond, 375 * time.Millisecond, 1500 * time.Millisecond},
		{0, 0, 0},
	} {
		if l, b := earlyReachTiming(tc.attempt); l != tc.lead || b != tc.budget {
			t.Errorf("earlyReachTiming(%s) = %s, %s; want %s, %s", tc.attempt, l, b, tc.lead, tc.budget)
		}
	}
}

// lateAddress is an address whose SYN is answered only from `after` on,
// and then held open with nothing said (a relay behind a path with
// seconds of queue, or one that lost the first SYNs): a listener with a
// backlog of 0 whose accept queue is kept full until `after`, then
// drained and kept accepting. Linux drops every SYN to a full accept
// queue, and the client resends at 1 s, 3 s, 7 s, so the first SYN sent
// or resent after `after` is answered. start begins the clock.
func lateAddress(t *testing.T, after time.Duration) (port int, start func()) {
	t.Helper()
	fd, port := silentListener(t)
	var mu sync.Mutex
	var held []int
	// Runs before silentListener's close: a shutdown wakes a blocked
	// accept on Linux, a close does not.
	t.Cleanup(func() {
		_ = syscall.Shutdown(fd, syscall.SHUT_RDWR)
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = syscall.Close(c)
		}
	})
	return port, func() {
		go func() {
			time.Sleep(after)
			for {
				nfd, _, err := syscall.Accept(fd)
				if err != nil {
					return
				}
				mu.Lock()
				held = append(held, nfd)
				mu.Unlock()
			}
		}()
	}
}

// SLOW IS NOT SILENT (CEN-O5) on the automatic connect's proof: an
// address whose SYN is answered only 3.3 s into the proof (after the
// family's own SYNs at 0, 1 and 3 s, and the early reach check's first
// two) is a slow path, not an unreached relay. The early check's window
// is a whole attempt, so its SYN resent at lead+3 s is answered, the
// first attempt settles as Handshake with Progress, and the proof does
// not stop after one attempt as tcp_connect_timeout. With a 2 s window
// started 2 s into the attempt (the first AUTO-2 cut) both its SYNs fell
// before the answer and the proof stopped.
func TestProveInstance_StopAtUnreachedRelayKeepsALateSYN(t *testing.T) {
	port, start := lateAddress(t, 3300*time.Millisecond)
	inst, kind, cancel := startTestBox(t, fmt.Sprintf(plainVless, port))
	defer closeInstance(inst, cancel)
	cfg := ProofConfig{
		Targets:        []string{"192.0.2.1:443", "192.0.2.2:443"},
		AttemptTimeout: 4 * time.Second,
		Attempts:       2,
		SlowAfter:      time.Second,
		SlowBudget:     2 * time.Second,
	}
	cfg.StopAtUnreachedRelay = true
	start()
	res := proveInstance(context.Background(), inst, kind, cfg)
	if res.OK {
		t.Fatal("a relay that never answers the ClientHello proved")
	}
	if res.Attempts < 2 {
		t.Fatalf("%d attempt(s), phase %q progress=%t: a SYN answered late is a slow path, not an unreached relay",
			res.Attempts, res.Observation.Phase, res.Observation.Progress)
	}
	if got := res.Category(); got == diagnostics.TCPConnectTimeout {
		t.Fatalf("category %s: a SYN answered late was read as a silent address", got)
	}
	if !sawProgress(res.Failed) {
		t.Fatalf("no failed attempt saw the path moving: %+v", res.Failed)
	}
}
