package abi

// connect_address.go — leaving an address that keeps going silent.
//
// Some networks let every connection to a hosting address carry a little
// and then swallow the rest. The routes of one file mostly share one such
// address, and each of them still passes its connection check there: the
// check is small. So the automatic connect moved from one route to the next
// at the SAME address, each carried for a moment and went silent, and the
// route that goes another way, last in the order, was never reached.
//
// One route going silent may be the protocol. A second one, at the same
// address, soon after, is the address. So: the engine notes the address of
// each route it has to move away from, and once addressLosses of them on
// one network came within addressLossWindow, the routes at that address go
// after every route that goes elsewhere (addressLast), for addressAsideFor
// after the latest one. This changes the order and nothing else: no route
// is left out, a pass still reaches them all, and a file with one address
// is tried exactly as before.
//
// Only a route that carried and then stopped counts, not one that never
// connected (the pass itself deals with those), and only the first loss of
// an outage. Not counted: a UDP route (UDP alone may be what is blocked), a
// CDN-fronted one (its address is the CDN's and the ladder picks another)
// and a route running on its standby (not the address its profile names).
// In memory only, and never logged or reported.

import (
	"fmt"
	"time"

	"daal/core/engine"
)

const (
	addressLosses     = 2
	addressLossWindow = 15 * time.Minute
	addressAsideFor   = 30 * time.Minute
	// addressLossMax bounds what is kept.
	addressLossMax = 16
)

// addressLoss is one route that stopped carrying.
type addressLoss struct {
	net, host string
	at        time.Time
}

// noteAddressLossLocked records that the running route has stopped
// carrying. Called with Core.mu held, before the fall-over pass.
func (c *Core) noteAddressLossLocked(routeID string) {
	if c.auto.fallPasses > 0 || c.variantInUse(routeID).standby {
		return
	}
	row, err := c.store.GetRoute(routeID)
	if err != nil || engine.IsUDPFamily(row.TransportFamily) {
		return
	}
	if _, cdn := c.cdnEndpointLocked(row); cdn {
		return
	}
	profile, err := c.store.GetSecret("route:" + routeID)
	if err != nil {
		return
	}
	host, _, _ := profileRelay(profile)
	if host == "" {
		return
	}
	l := append(c.auto.addressLost, addressLoss{activeNetworkID(), host, nowUTC()})
	if len(l) > addressLossMax {
		l = l[len(l)-addressLossMax:]
	}
	c.auto.addressLost = l
	if c.addressAsideLocked(host) {
		engine.LogInfo(fmt.Sprintf("auto address aside losses=%d", addressLosses))
	}
}

// addressAsideLocked: do the routes at host go last on this network now?
func (c *Core) addressAsideLocked(host string) bool {
	net, now := activeNetworkID(), nowUTC()
	var at []time.Time
	for _, l := range c.auto.addressLost {
		if l.net == net && l.host == host && !l.at.After(now) && now.Sub(l.at) < addressAsideFor+addressLossWindow {
			at = append(at, l.at)
		}
	}
	for i := addressLosses - 1; i < len(at); i++ {
		if at[i].Sub(at[i-addressLosses+1]) <= addressLossWindow && now.Sub(at[i]) < addressAsideFor {
			return true
		}
	}
	return false
}

// addressLast moves the candidates whose address keeps going silent after
// the others, keeping the order within both groups. Unlike cdnLast and
// slowLast it makes no exception for the route that carried here last: that
// is the route that went silent.
func addressLast(cands []autoCandidate, aside func(host string) bool) []autoCandidate {
	var other, same []autoCandidate
	for _, cd := range cands {
		if cd.relayHost != "" && !cd.cdn && !cd.variant.standby && aside(cd.relayHost) {
			same = append(same, cd)
			continue
		}
		other = append(other, cd)
	}
	return append(other, same...)
}
