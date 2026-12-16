package engine

import (
	"net"
	"strings"
	"testing"
)

func TestProxyInboundState(t *testing.T) {
	t.Cleanup(ClearProxyInbound)
	for _, p := range []int{0, 80, 1023, 65536, -1} {
		if err := SetProxyInbound(p); err == nil {
			t.Errorf("SetProxyInbound(%d) accepted", p)
		}
	}
	if ProxyModeOn() {
		t.Fatal("proxy mode on after refused calls")
	}
	if err := SetProxyInbound(23456); err != nil {
		t.Fatal(err)
	}
	if p, on := CurrentProxyInbound(); !on || p != 23456 {
		t.Errorf("CurrentProxyInbound = %d, %t", p, on)
	}
	ClearProxyInbound()
	if p, on := CurrentProxyInbound(); on || p != 0 {
		t.Errorf("after Clear: %d, %t", p, on)
	}
	if got := ProxyListenAddr(23456); got != "127.0.0.1:23456" {
		t.Errorf("ProxyListenAddr = %q", got)
	}
}

func TestDrawProxyPort_RangeFreeAndNotWellKnown(t *testing.T) {
	seen := map[int]bool{}
	for i := 0; i < 200; i++ {
		p, err := DrawProxyPort()
		if err != nil {
			t.Fatal(err)
		}
		if p < ProxyPortMin || p > ProxyPortMax || proxyPortAvoid[p] {
			t.Fatalf("drew %d", p)
		}
		seen[p] = true
	}
	if len(seen) < 150 {
		t.Errorf("200 draws gave only %d distinct ports: not random", len(seen))
	}
	// A port that is held is never drawn.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if ProxyPortFree(ln.Addr().(*net.TCPAddr).Port) {
		t.Error("ProxyPortFree says a held port is free")
	}
	saved := proxyPortFree
	t.Cleanup(func() { proxyPortFree = saved })
	proxyPortFree = func(int) bool { return false }
	if _, err := DrawProxyPort(); err == nil || !strings.Contains(err.Error(), "no free") {
		t.Errorf("every port taken: %v", err)
	}
}

func TestProxyRejectRulesShape(t *testing.T) {
	rules := proxyRejectRules()
	if len(rules) != 2 {
		t.Fatalf("%d rules", len(rules))
	}
	in := proxyInboundJSON(23456)
	if in["listen"] != "127.0.0.1" || in["type"] != "mixed" || in["tag"] != ProxyInboundTag {
		t.Errorf("inbound %v", in)
	}
	want := map[string]bool{"127.0.0.0/8": true, "::1/128": true, "169.254.0.0/16": true, "::ffff:0:0/96": true,
		"10.0.0.0/8": true, "172.16.0.0/12": true, "192.168.0.0/16": true, "fc00::/7": true, "fe80::/10": true, "0.0.0.0/8": true}
	for _, c := range proxyRejectCIDRs {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("reject list lacks %v", want)
	}
}
