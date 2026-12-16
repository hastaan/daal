package engine

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strconv"
	"sync"
)

// Proxy mode (specs/desktop-proxy-mode-v1.md §2): the desktop has no
// TUN. Instead the engine's own sing-box instance listens on a local
// proxy — sing-box's `mixed` inbound, HTTP CONNECT + HTTP absolute-form
// + SOCKS4/5 on one port — and the shell points the OS system proxy at
// it. Everything else about a route (the outbound, the connection
// check, selection, racing, standby, the refresh inlet) is unchanged:
// none of them looks at the inbound.
//
// This file is the engine-side STATE only and is untagged, so every
// build compiles it (the stub, Android, desktop). Whether a build may
// turn it on is the ABI's decision (core/abi/proxymode.go): never on
// android/ios, never on the stub. The singBox driver reads it in Start
// (engine_singbox.go): proxy mode on = no TUN-fd check, no TUN inbound,
// the proxy inbound first.

// ProxyInboundTag is the proxy inbound's tag. The two reject rules
// (proxyRejectRules) name it, so they apply to app traffic that came in
// through the proxy and to nothing else (the refresh inlet's fetches,
// the connection check's own dials).
const ProxyInboundTag = "daal-proxy-in"

// ProxyListenHost is the only address the proxy ever binds. It is a
// constant, not a parameter: no ABI call can make the engine listen on
// 0.0.0.0 or a LAN address.
const ProxyListenHost = "127.0.0.1"

// The range a port is drawn from (§2.2). Below Linux's ephemeral range
// (32768-60999), so an outgoing connection never holds it, and well
// below Windows' dynamic range (49152-65535).
const (
	ProxyPortMin = 20000
	ProxyPortMax = 32767
)

// proxyPortAvoid are the well-known local-proxy ports. A drawn port is
// never one of them, so a page that sweeps the usual suspects finds no
// "Daal is here" port. (All of them are below the range today; they are
// listed anyway so a change of range cannot bring one in.)
var proxyPortAvoid = map[int]bool{1080: true, 2080: true, 7890: true, 8080: true, 10808: true, 10809: true}

var (
	proxyMu   sync.Mutex
	proxyOn   bool
	proxyPort int
)

// ErrProxyPort is returned for a port outside 1024-65535.
var ErrProxyPort = errors.New("engine: proxy port must be 1024-65535")

// SetProxyInbound turns proxy mode on with the inbound on
// 127.0.0.1:port. It takes effect at the next Start; a running instance
// is not touched (the ABI refuses a change while a route runs).
func SetProxyInbound(port int) error {
	if port < 1024 || port > 65535 {
		return ErrProxyPort
	}
	proxyMu.Lock()
	proxyOn, proxyPort = true, port
	proxyMu.Unlock()
	return nil
}

// ClearProxyInbound turns proxy mode off: the next Start needs a TUN
// fd again, as on Android.
func ClearProxyInbound() {
	proxyMu.Lock()
	proxyOn, proxyPort = false, 0
	proxyMu.Unlock()
}

// CurrentProxyInbound returns the proxy port and whether proxy mode is
// on.
func CurrentProxyInbound() (port int, on bool) {
	proxyMu.Lock()
	defer proxyMu.Unlock()
	return proxyPort, proxyOn
}

// ProxyModeOn reports whether proxy mode is on.
func ProxyModeOn() bool {
	_, on := CurrentProxyInbound()
	return on
}

// ProxyListenAddr is "127.0.0.1:port".
func ProxyListenAddr(port int) string {
	return net.JoinHostPort(ProxyListenHost, strconv.Itoa(port))
}

// ProxyPortFree reports whether 127.0.0.1:port can be bound right now.
// A check, not a reservation: the port is closed again at once and is
// bound for real by sing-box at the next Start.
func ProxyPortFree(port int) bool {
	ln, err := net.Listen("tcp", ProxyListenAddr(port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// proxyPortFree is ProxyPortFree behind a variable so a test can make a
// port look taken.
var proxyPortFree = ProxyPortFree

// DrawProxyPort draws a port at random (crypto/rand) from
// ProxyPortMin-ProxyPortMax that is not a well-known proxy port and can
// be bound now. It gives up after a bounded number of draws: a loopback
// on which 64 random ports in a 12k range are all taken is not one a
// proxy can be offered on.
func DrawProxyPort() (int, error) {
	span := big.NewInt(int64(ProxyPortMax - ProxyPortMin + 1))
	for i := 0; i < 64; i++ {
		n, err := rand.Int(rand.Reader, span)
		if err != nil {
			return 0, fmt.Errorf("engine: draw proxy port: %w", err)
		}
		p := ProxyPortMin + int(n.Int64())
		if proxyPortAvoid[p] {
			continue
		}
		if proxyPortFree(p) {
			return p, nil
		}
	}
	return 0, errors.New("engine: no free loopback port for the proxy")
}

// proxyInboundJSON is the proxy inbound Start puts first in proxy mode.
// No users: neither OS system proxy can carry credentials (§2.3). The
// listen address is always ProxyListenHost.
//
// It is added by Start ONLY, never by BuildSingBoxConfig: side instances
// (side_singbox.go) are built from that config, and a proxy entry there
// would be a second bind of the same port in a race.
func proxyInboundJSON(port int) map[string]any {
	return map[string]any{
		"tag":         ProxyInboundTag,
		"type":        "mixed",
		"listen":      ProxyListenHost,
		"listen_port": port,
	}
}

// proxyRejectCIDRs are the destinations an app may not reach THROUGH
// the proxy: loopback, this-network, private, link-local (the cloud
// metadata address included) and ULA, plus every IPv4-mapped IPv6
// literal — `[::ffff:127.0.0.1]` does not match the IPv4 prefixes, and
// only the HTTP path is known to unmap it.
//
// On Android loopback never enters the TUN. Through a proxy, an app that
// ignores the bypass list would send 127.0.0.1:… TO THE RELAY, which
// would reach the relay's own loopback and its LAN. What this does NOT
// cover: names are resolved at the relay, so a name that resolves to a
// private address there passes. Only the relay can refuse that (§2.7).
//
// `::` is listed beside 0.0.0.0/8: Linux connects an all-zero IPv6
// destination to its own loopback. CGNAT (100.64.0.0/10, tailnets too),
// multicast and broadcast are listed so SOCKS5 UDP ASSOCIATE cannot reach
// the relay's LAN either.
var proxyRejectCIDRs = []string{
	"127.0.0.0/8", "::1/128", "0.0.0.0/8", "::/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
	"169.254.0.0/16", "fc00::/7", "fe80::/10",
	"224.0.0.0/4", "255.255.255.255/32", "ff00::/8",
	"::ffff:0:0/96",
}

// proxyRejectRules are the two route rules that go before every other
// rule in proxy mode, both limited to the proxy inbound:
//
//  1. private and loopback literals, and the name `localhost` (and
//     anything under `.localhost`), also in the absolute form with a
//     trailing dot: sing keeps a name as given, and systemd-resolved on
//     a relay answers `localhost.` with loopback;
//  2. an EMPTY host. sing's HTTP handler answers 400 to an origin-form
//     request (`GET /`), but routes an origin-form request that carries
//     `Connection: Upgrade` with an empty host — which would reach the
//     relay as a junk dial. A DNS-rebinding page can send exactly that.
//     The `invert` sits on the inner rule only: on a default rule it
//     would invert the `inbound` match too.
func proxyRejectRules() []any {
	cidrs := make([]any, len(proxyRejectCIDRs))
	for i, c := range proxyRejectCIDRs {
		cidrs[i] = c
	}
	return []any{
		map[string]any{
			"inbound":       []any{ProxyInboundTag},
			"ip_cidr":       cidrs,
			"domain":        []any{"localhost", "localhost."},
			"domain_suffix": []any{".localhost", ".localhost."},
			"action":        "reject",
		},
		map[string]any{
			"type": "logical",
			"mode": "and",
			"rules": []any{
				map[string]any{"inbound": []any{ProxyInboundTag}},
				map[string]any{
					"domain_regex": []any{"."},
					"ip_cidr":      []any{"0.0.0.0/0", "::/0"},
					"invert":       true,
				},
			},
			"action": "reject",
		},
	}
}
