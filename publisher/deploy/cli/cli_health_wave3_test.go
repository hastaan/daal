package cli

import (
	"context"
	"net"
	"testing"

	"daal/publisher/deploy/cloudinit"
	"daal/publisher/deploy/health"
	"daal/publisher/deploy/mgmt"
	"daal/publisher/deploy/provider"
)

func TestRelayReleaseOlder_Table(t *testing.T) {
	cases := []struct {
		stated, pinned string
		older          bool
	}{
		{"", "relay-v1.6.0", false},
		{"", "relay-v1.7.0", true},
		{"relay-v1.6.0", "relay-v1.7.0", true},
		{"relay-v1.7.0", "relay-v1.7.0", false},
		{"relay-v1.8.0", "relay-v1.7.0", false},
		{"relay-v1.7.1", "relay-v1.7.10", true},
		{"relay-v1.10.0", "relay-v1.9.9", false},
		{"relay-v0.9.0", "relay-v1.0.0", true},
		{"tree", "relay-v1.7.0", false},
		{"garbage", "relay-v1.7.0", false},
		{"relay-v1.7", "relay-v1.8.0", false},
		{"relay-v1.07.0", "relay-v1.8.0", false},
		{"relay-v1.-1.0", "relay-v1.8.0", false},
		{"relay-v1.6.0", "tree", false},
	}
	for _, c := range cases {
		if got := relayReleaseOlder(c.stated, c.pinned); got != c.older {
			t.Errorf("stated %q pinned %q: older=%v, want %v", c.stated, c.pinned, got, c.older)
		}
	}
}

func TestHealthCert_EarliestPinnedAnswer(t *testing.T) {
	ways := []health.WayResult{
		{Family: "vless-reality", State: health.WayAnswers},
		{Family: "naive", State: health.WayAnswers, CertNotAfterUnix: 1800},
		{Family: "websocket-tls", State: health.WayAnswers, CertNotAfterUnix: 1700},
		{Family: "anytls", State: health.WayWrongServer, CertNotAfterUnix: 100},
		{Family: "hysteria2", State: health.WayNotTestableHere},
	}
	c := healthCert(ways, &mgmt.RelayIdentity{RenewsCert: true})
	if c == nil || c.NotAfterUnix != 1700 || !c.Renews || c.Source != "handshake" {
		t.Fatalf("cert = %+v", c)
	}
	if c := healthCert(ways, nil); c == nil || c.Renews {
		t.Fatalf("no identity: renews must be false, got %+v", c)
	}
	if c := healthCert(ways[:1], nil); c != nil {
		t.Fatalf("no pinned way answered, yet cert = %+v", c)
	}
}

// End to end through the verb: a 1.7.0 relay, an old relay, and a relay
// whose /identity could not be read.
func TestRelayHealthCLI_CertAndRelay(t *testing.T) {
	stubCert := func(t *testing.T, notAfter int64) {
		prev := healthProbeWays
		healthProbeWays = func(_ context.Context, _ net.IP, ways []health.Way, _ health.WayProbeOpts) []health.WayResult {
			out := []health.WayResult{}
			for _, w := range ways {
				r := health.WayResult{Family: w.Family, Port: w.Port, UDP: w.UDP, State: health.WayAnswers}
				if w.Family == "naive" {
					r.CertNotAfterUnix = notAfter
				}
				out = append(out, r)
			}
			return out
		}
		t.Cleanup(func() { healthProbeWays = prev })
	}

	t.Run("a relay that states its release", func(t *testing.T) {
		box := &cliBox{users: map[string]bool{}, identity: true, release: "relay-v1.7.0", renews: true}
		common, _ := boxFixture(t, box.handler())
		withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
		stubCert(t, 1790000000)
		out := runHealth(t, append([]string{"relay-health"}, common...))
		cert, _ := out["cert"].(map[string]any)
		if cert == nil || cert["not_after_unix"] != float64(1790000000) || cert["renews"] != true || cert["source"] != "handshake" {
			t.Errorf("cert = %v", out["cert"])
		}
		relay, _ := out["relay"].(map[string]any)
		if relay == nil || relay["release"] != "relay-v1.7.0" || relay["pinned"] != cloudinit.PinnedRelayRelease {
			t.Errorf("relay = %v", out["relay"])
		}
	})
	t.Run("an old relay", func(t *testing.T) {
		box := &cliBox{users: map[string]bool{}, identity: true}
		common, _ := boxFixture(t, box.handler())
		withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
		stubCert(t, 1780000000)
		out := runHealth(t, append([]string{"relay-health"}, common...))
		cert, _ := out["cert"].(map[string]any)
		if cert == nil || cert["renews"] != false {
			t.Errorf("cert = %v", out["cert"])
		}
		relay, _ := out["relay"].(map[string]any)
		if relay == nil || relay["release"] != "" || relay["older"] != relayReleaseOlder("", cloudinit.PinnedRelayRelease) {
			t.Errorf("relay = %v", out["relay"])
		}
	})
	t.Run("no identity, no pinned answer", func(t *testing.T) {
		box := &cliBox{users: map[string]bool{}}
		common, _ := boxFixture(t, box.handler())
		withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
		stubCert(t, 0)
		out := runHealth(t, append([]string{"relay-health"}, common...))
		if _, ok := out["cert"]; ok {
			t.Errorf("cert present with no pinned answer: %v", out["cert"])
		}
		if _, ok := out["relay"]; ok {
			t.Errorf("relay present with no identity: %v", out["relay"])
		}
	})
}
