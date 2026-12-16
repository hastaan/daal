//go:build singbox && linux

package engine

import (
	"context"
	"encoding/json"
	"testing"

	boxoption "github.com/sagernet/sing-box/option"
)

// Split from side_singbox_test.go: this test opens a pipe as a stand-in
// TUN fd and uses the Android platform's interface, both Linux-only
// (tunfd_singbox_test.go), so the rest of the side-probe tests still
// compile for a Windows vet.

// A side instance has no way in and no TUN: what sing-box is handed
// carries no inbound at all, the platform refuses to open an interface,
// and a whole side probe duplicates the host's TUN fd zero times.
func TestSideProbe_HoldsNoTunAndNoInlet(t *testing.T) {
	target := tlsTarget(t)
	proxy, _ := connectProxy(t)
	cfg := sideCfgFor(t, "other", httpRoute(proxy.Port))

	var engineSide map[string]any
	_ = json.Unmarshal(cfg, &engineSide)
	if in, _ := engineSide["inbounds"].([]any); len(in) == 0 {
		t.Fatal("premise: the engine-side config carries no refresh inlet to strip")
	}
	merged, _, err := sideConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var handed map[string]any
	_ = json.Unmarshal(merged, &handed)
	if in, ok := handed["inbounds"].([]any); ok {
		// (Not printed: the inlet's inbound carries its credential.)
		t.Fatalf("a side instance was handed %d inbound(s)", len(in))
	}

	p := &sidePlatform{newAndroidPlatform()}
	if _, err := p.OpenInterface(tunOptions(), boxoption.TunPlatformOptions{}); err == nil {
		t.Fatal("a side instance's platform opened a TUN")
	}

	host := pipeRead(t)
	SetCurrentTunFD(host)
	t.Cleanup(func() { SetCurrentTunFD(-1) })
	dups := 0
	origDup := dupFD
	dupFD = func(fd int) (int, error) { dups++; return origDup(fd) }
	t.Cleanup(func() { dupFD = origDup })
	cc := countCloses(t)

	s := newSingBox()
	if res, err := s.SideProbe(context.Background(), cfg, quickProof(target)); err != nil || !res.OK {
		t.Fatalf("side probe: %+v %v", res, err)
	}
	if dups != 0 {
		t.Fatalf("a side probe duplicated the TUN fd %d time(s)", dups)
	}
	cc.mu.Lock()
	closed := cc.closes[host]
	cc.mu.Unlock()
	if closed != 0 || !fdOpen(host) {
		t.Fatal("a side probe closed the host's TUN fd")
	}
	if CurrentRefreshInlet() != nil {
		t.Fatal("a side probe published a refresh inlet")
	}
}
