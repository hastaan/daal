//go:build with_gvisor && linux

package tun

import (
	"os"
	"syscall"
	"testing"

	"github.com/sagernet/gvisor/pkg/tcpip/link/fdbased"
	"github.com/sagernet/gvisor/pkg/tcpip/stack"
)

// DAAL PATCH, change 2 (../DAAL-PATCH.md): an fd endpoint that was
// attached and detached leaves no eventfd behind once closeStopFDs ran,
// across 20 rounds; without it every round leaves one (SW-3).
func TestCloseStopFDs_NoEventFDLeftAcrossRounds(t *testing.T) {
	round := func(close bool) {
		t.Helper()
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.Close(pair[0])
		defer syscall.Close(pair[1])
		ep, err := fdbased.New(&fdbased.Options{FDs: []int{pair[0]}, MTU: 1500})
		if err != nil {
			t.Fatal(err)
		}
		filter := &LinkEndpointFilter{LinkEndpoint: ep}
		filter.Attach(nopDispatcher{})
		filter.Attach(nil)
		if close {
			closeStopFDs(filter)
		}
	}
	round(true) // anything lazily opened once
	before := eventFDs(t)
	for i := 0; i < 20; i++ {
		round(true)
	}
	if after := eventFDs(t); after > before {
		t.Fatalf("eventfds: %d before 20 rounds, %d after: the stop eventfd leaks", before, after)
	}
	// The premise: without the close, each round leaves one.
	before = eventFDs(t)
	round(false)
	if after := eventFDs(t); after != before+1 {
		t.Fatalf("premise: a round without closeStopFDs left %d eventfds, want 1 (is the fd endpoint still built this way?)", after-before)
	}
}

// eventFDs counts this process's open eventfds.
func eventFDs(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skip("no /proc/self/fd here")
	}
	n := 0
	for _, e := range ents {
		if target, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && target == "anon_inode:[eventfd]" {
			n++
		}
	}
	return n
}

type nopDispatcher struct{ stack.NetworkDispatcher }
