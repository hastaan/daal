//go:build singbox

package engine

import (
	"context"
	"net"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

// stallTracker feeds the tunnel instance's app connections, and its
// app DNS queries, to a stallWatch (stall.go). It is a sing-box
// ConnectionTracker: the router hands it every connection it has
// routed, before the outbound sees it — the same hook sing-box's own
// traffic counters use (clash API trafficontrol.NewTCPTracker). Only the
// active outbound's connections are watched; nothing is logged, and
// nothing is learned about where a connection goes.
//
// flows, when set, counts what each of those TCP connections carried
// (flows.go).
type stallTracker struct {
	w     *stallWatch
	flows *flowBook
}

var _ adapter.ConnectionTracker = stallTracker{}

func (t stallTracker) RoutedConnection(ctx context.Context, conn net.Conn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) net.Conn {
	if matchOutbound == nil || matchOutbound.Tag() != activeTag {
		return conn
	}
	// A new connection is a request: on a dead multiplexed session it
	// is often all an app gets to do before it waits. It also counts
	// toward a fresh stall (stall.go, FRESH OR NOT).
	t.w.open()
	if p := metadata.Destination.Port; p == 53 || p == 853 {
		// DNS over TCP, and DNS over TLS: Android's Private DNS
		// ("Automatic", the default) upgrades the resolvers the VPN
		// names (1.1.1.1 and 9.9.9.9 both serve it) to TLS on 853 and
		// sends many queries over one kept connection. Each exchange is
		// a request and an answer, as over UDP, so every write the app
		// makes here counts as an open: queries on a kept connection
		// still make a stall fresh. A live resolver answers within
		// moments, which clears them (review finding engine-B-2).
		return bufio.NewCounterConn(conn,
			[]N.CountFunc{func(n int64) {
				if n > 0 {
					t.w.open()
				}
			}},
			[]N.CountFunc{func(n int64) {
				if n > 0 {
					t.w.answered()
				}
			}})
	}
	// Read: bytes the app sent (toward the relay). Write: bytes coming
	// back to the app.
	if t.flows == nil {
		return bufio.NewCounterConn(conn,
			[]N.CountFunc{func(n int64) {
				if n > 0 {
					t.w.request()
				}
			}},
			[]N.CountFunc{func(n int64) {
				if n > 0 {
					t.w.answered()
				}
			}})
	}
	f := t.flows.start()
	return &flowConn{f: f, ExtendedConn: bufio.NewCounterConn(conn,
		[]N.CountFunc{func(n int64) {
			if n > 0 {
				t.w.request()
				f.sent(n)
			}
		}},
		[]N.CountFunc{func(n int64) {
			if n > 0 {
				t.w.answered()
				f.got(n)
			}
		}})}
}

// flowConn tells the flow book when its connection closes. It is looked
// through for everything else, as sing-box's own trackers are
// (trafficontrol.TCPConn).
type flowConn struct {
	N.ExtendedConn
	f *flow
}

func (c *flowConn) Close() error {
	c.f.b.end(c.f)
	return c.ExtendedConn.Close()
}

func (c *flowConn) Upstream() any           { return c.ExtendedConn }
func (c *flowConn) ReaderReplaceable() bool { return true }
func (c *flowConn) WriterReplaceable() bool { return true }

// RoutedPacketConnection watches the apps' DNS (UDP port 53 to the
// active outbound) and leaves all other UDP alone: some of it is one-way
// by design (QUIC's own keep-alives, games, media), and a silent UDP
// flow says nothing about the relay. DNS is request and answer by
// design, and through a live relay the resolver always answers (with
// SERVFAIL at worst): a query that gets nothing back is the stall an
// app that fails at DNS on a dead relay never shows as a connection
// (wave 10 leftover D1). Android points the apps at 1.1.1.1 and 9.9.9.9
// (DaalVpnService), and every relay-minted family carries UDP, so their
// queries arrive here.
//
// Not seen: on an imported profile that cannot carry UDP, app DNS is
// hijacked (config.go dnsHijackRule) and sing-box answers it before the
// trackers run. A known gap; relay-minted routes are not affected.
func (t stallTracker) RoutedPacketConnection(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) N.PacketConn {
	if matchOutbound == nil || matchOutbound.Tag() != activeTag || metadata.Destination.Port != 53 {
		return conn
	}
	// Read: queries the app sent. Write: answers coming back to it.
	return bufio.NewCounterPacketConn(conn,
		[]N.CountFunc{func(n int64) {
			if n > 0 {
				t.w.open()
			}
		}},
		[]N.CountFunc{func(n int64) {
			if n > 0 {
				t.w.answered()
			}
		}})
}
