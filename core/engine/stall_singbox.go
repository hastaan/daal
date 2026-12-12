//go:build singbox

package engine

import (
	"context"
	"net"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

// stallTracker feeds the tunnel instance's app connections to a
// stallWatch (stall.go). It is a sing-box ConnectionTracker: the router
// hands it every TCP connection it has routed, before the outbound sees
// it — the same hook sing-box's own traffic counters use (clash API
// trafficontrol.NewTCPTracker). Only the active outbound's connections
// are watched; nothing is logged, and nothing is learned about where a
// connection goes.
type stallTracker struct{ w *stallWatch }

var _ adapter.ConnectionTracker = stallTracker{}

func (t stallTracker) RoutedConnection(ctx context.Context, conn net.Conn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) net.Conn {
	if matchOutbound == nil || matchOutbound.Tag() != activeTag {
		return conn
	}
	// A new connection is a request: on a dead multiplexed session it
	// is often all an app gets to do before it waits.
	t.w.request()
	// Read: bytes the app sent (toward the relay). Write: bytes coming
	// back to the app.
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

// RoutedPacketConnection leaves UDP alone: some of it is one-way by
// design (QUIC's own keep-alives, games, media), and a silent UDP flow
// says nothing about the relay.
func (t stallTracker) RoutedPacketConnection(ctx context.Context, conn N.PacketConn, metadata adapter.InboundContext, matchedRule adapter.Rule, matchOutbound adapter.Outbound) N.PacketConn {
	return conn
}
