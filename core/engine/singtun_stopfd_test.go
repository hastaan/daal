//go:build with_gvisor && linux

package engine

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/logger"
)

// SW-3 / MP-39. Every sing-box instance with a TUN starts and closes a
// gVisor stack on its own duplicate of the TUN fd. gVisor's fd endpoint
// opens a stop eventfd per packet reader that nothing upstream ever
// closes, so each connect/disconnect cycle left one descriptor open for
// the life of the process (end-to-end rig finding SW-3).
// third_party/sing-tun closes it (DAAL-PATCH.md, change 2).
//
// This drives the sing-tun this module LINKS through 20 start/close
// cycles of the packet stack the engine uses ("stack": "gvisor") on a
// socketpair standing in for the TUN, and counts the process's open
// descriptors. Named TestSingTunDetach* so the `daal test` run of the
// sing-tun detach test picks it up.
func TestSingTunDetachClosesTheStopFD(t *testing.T) {
	cycle := func() {
		t.Helper()
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer syscall.Close(pair[1])
		// The instance's copy: sing-tun owns it and closes it on Close,
		// as it does the duplicate androidPlatform.OpenInterface hands it.
		dev, err := tun.New(tun.Options{Name: "daal-test", MTU: 1500, FileDescriptor: pair[0]})
		if err != nil {
			_ = syscall.Close(pair[0])
			t.Fatal(err)
		}
		st, err := tun.NewGVisor(tun.StackOptions{
			Context:    context.Background(),
			Tun:        dev,
			TunOptions: tun.Options{Name: "daal-test", MTU: 1500},
			UDPTimeout: time.Minute,
			Logger:     logger.NOP(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Start(); err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		if err := dev.Close(); err != nil {
			t.Fatal(err)
		}
	}
	cycle() // anything opened once per process
	before := countFDs(t)
	for i := 0; i < 20; i++ {
		cycle()
	}
	if after := countFDs(t); after > before {
		t.Fatalf("open descriptors: %d before 20 connect/disconnect cycles, %d after; "+
			"a closed instance leaks its stop eventfd. Is the sing-tun replace in go.mod missing?", before, after)
	}
}

func countFDs(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("cannot count fds here: %v", err)
	}
	return len(ents)
}
