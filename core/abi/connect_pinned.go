package abi

// connect_pinned.go — a person's connect of ONE way (engine_set_route:
// "Use only this way", a row's Connect, the main button with a way
// pinned). Wave 10, PINNED-WAY-NO-STANDBY: SetRoute made one attempt at
// the way's committed address, so a person who had pinned a way stayed
// on an address the owner had given back, while the standby the
// person's code had opened was a variant of the automatic pass only.
//
// WHAT. The same way, and only that way, at the addresses the ladder
// would use for it. Never another route: the person asked for this one.
//
// ORDER.
//
//  1. The way as remembered on this network: its variant in use, else
//     the variant that carried here (ladderPreferredLocked, the pass's
//     "remembered first" rule). Its route's cooldown is not checked
//     (connectOpts.pastCooldown, as in the pass): a variant's failure is
//     its own.
//  2. The way as it is (the plain route), charged as a manual connect
//     always was — skipped when the route is cooling down because its
//     address did not answer a TCP connect here (the way of a given-back
//     address after any pass has tried it): the standby is what stands
//     in for that address.
//  3. The way at its signed standby address, only when step 2's TCP
//     connect went unanswered or step 2 was skipped as above (an
//     address-shaped stop; a name-shaped stop does not move the
//     address — connect_standby.go WHEN), the
//     way has a standby, step 1 was not already the standby, and the
//     ladder's rules allow it (pinnedStandbyOKLocked).
//
// BUDGET. Steps 1 and 2 stop at an unreached relay
// (ProofConfig.StopAtUnreachedRelay) when another attempt follows, so a
// silent address costs one attempt budget. No standby attempt starts
// once the connect has run pinnedStandbyWindow, so the whole connect
// ends inside the app's own wait (client-ui PENDING_TIMEOUT_MS). The
// standby attempt is counted against the network's hourly side-probe
// allowance unless it carried here before (as in the pass,
// connect_standby.go HOW MUCH), but not held to it: the person asked
// for this way, and the address is one its publisher signed.
//
// WHAT IS SAID. Between two attempts the diagnostics blob reads
// "verifying" (routeCheck.pinNext), never the first attempt's "failed":
// a host that saw "failed" would end the person's wait too early. The
// connect's verdict is its last attempt's: the plain route's when no
// standby was tried or the standby could not be built, else the
// standby's. When the standby carries, the way's own charge from step 2
// is taken back, as ladderCarried does in a pass.

import (
	"errors"
	"fmt"
	"time"

	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/netmem"
	"daal/core/pathmanager"
)

// pinnedStandbyWindow: no standby attempt is started once the connect
// has run this long, so the whole connect ends well inside the app's
// own wait (client-ui PENDING_TIMEOUT_MS, 90 s). A var for tests.
var pinnedStandbyWindow = 40 * time.Second

// connectPinnedLocked is SetRoute's connect: the attempts above, the
// last one's outcome returned. c.mu held.
func (c *Core) connectPinnedLocked(routeID string) connectOutcome {
	defer c.check.clearPinNext()
	started := time.Now()
	// Stale variant records of an old endpoint go first.
	c.ladderRebindLocked(routeID)
	lr, haveLR := c.ladderRouteByID(routeID)
	triedStandby := false

	// 1. The way as remembered on this network.
	first := c.variantInUse(routeID)
	if first.zero() && haveLR {
		if v, _, ok := c.ladderPreferredLocked(c.routeMemory(), lr, nowUTC()); ok {
			first = v
		}
	}
	var firstOut *connectOutcome
	if !first.zero() {
		v := first
		out := c.connectRouteLocked(routeID, connectOpts{manual: true, record: true, variant: &v, pastCooldown: true, pinMore: true})
		switch out.result {
		case AutoResultCarried, AutoResultCancelled:
			return out
		case AutoResultRefused:
			if !errors.Is(out.err, errVariantUnusable) {
				return out // revoked, expired, the endpoint guard...: as before
			}
			c.setVariantInUse(routeID, routeVariant{})
		default:
			triedStandby = first.standby
			firstOut = &out
		}
		engine.LogInfo(fmt.Sprintf("route pinned route=%s next=plain", engine.LogID(routeID)))
	}

	// 2. The way as it is — unless its address is cooling down for not
	// answering a TCP connect here (pinnedAddressSilentLocked): that is
	// the state of a way whose address was given back once any pass,
	// restore or earlier tap has tried it, and refusing the plain route
	// there must not keep the person from the standby (the way's
	// cooldown says its ADDRESS is dead, which is what the standby
	// stands in for).
	more := haveLR && !triedStandby && c.pinnedStandbyOKLocked(lr)
	skipPlain := more && c.pinnedAddressSilentLocked(routeID)
	var out connectOutcome
	if skipPlain {
		engine.LogInfo(fmt.Sprintf("route pinned route=%s plain skip=address_cooling", engine.LogID(routeID)))
	} else {
		zero := routeVariant{}
		out = c.connectRouteLocked(routeID, connectOpts{manual: true, record: firstOut == nil, variant: &zero, pinMore: more})
		if out.result == AutoResultRefused && firstOut != nil {
			// Step 1 was tried and failed; the plain route is refused only
			// by what step 1 was let past (its cooldown). The attempt that
			// was made is the answer.
			return *firstOut
		}
		if !more || out.result != AutoResultNotCarrying {
			return out
		}
		if !(autoObs{result: out.result, category: out.category, obs: out.obs, udp: engine.IsUDPFamily(out.family)}).synUnanswered() {
			return out // a name-shaped stop does not move the address
		}
	}
	// plainAnswer: what the connect says when the standby is not tried
	// or cannot be built — the plain route's own outcome; when it was
	// skipped, step 1's attempt, else the plain route asked now (its
	// refusal, recorded as any refused connect is).
	plainAnswer := func() connectOutcome {
		if !skipPlain {
			return out
		}
		if firstOut != nil {
			return *firstOut
		}
		zero := routeVariant{}
		return c.connectRouteLocked(routeID, connectOpts{manual: true, record: true, variant: &zero})
	}
	if time.Since(started) > pinnedStandbyWindow {
		engine.LogInfo(fmt.Sprintf("route pinned route=%s standby skip=window", engine.LogID(routeID)))
		return plainAnswer()
	}

	// 3. The same way at its signed standby address.
	sb := routeVariant{standby: true}
	key := netmem.VariantKey(routeID, variantStandbyWord)
	known := standbyKnown(c.routeMemory()[key], nowUTC())
	if !known {
		c.ladderNoteLocked()
	}
	remembered := ""
	if known {
		remembered = " remembered=true"
	}
	engine.LogInfo(fmt.Sprintf("route pinned route=%s next%s%s", engine.LogID(routeID), sb.logField(), remembered))
	sout := c.connectRouteLocked(routeID, connectOpts{manual: true, variant: &sb, ladder: true})
	switch sout.result {
	case AutoResultCarried:
		// The way carried at its standby: its own charge (step 2's, or
		// the earlier one that cooled its address) is taken back, as
		// ladderCarried does in a pass.
		c.pm.Forgive(routeID)
		if !skipPlain && pathmanager.IsFamilyClass(out.category) {
			c.pm.ForgiveFamily(out.family)
		}
		return sout
	case AutoResultRefused:
		// The standby could not be built: the way's own failure is the
		// answer.
		return plainAnswer()
	}
	return sout
}

// pinnedAddressSilentLocked: is the way's plain route cooling down
// because its address did not answer a TCP connect here? Reads only.
func (c *Core) pinnedAddressSilentLocked(routeID string) bool {
	for _, h := range c.pm.RouteHealth() {
		if h.RouteID == routeID {
			return h.InCooldown && h.CooldownReason == diagnostics.TCPConnectTimeout
		}
	}
	return false
}

// pinnedStandbyOKLocked: may a pinned connect of this way try its
// standby? Reads only. The ladder's rules (connect_standby.go
// standbyAllowedLocked) except the hourly allowance.
func (c *Core) pinnedStandbyOKLocked(lr ladderRoute) bool {
	if lr.standby == "" || lr.cdn != nil || engine.IsUDPFamily(lr.row.TransportFamily) {
		return false
	}
	key := netmem.VariantKey(lr.row.RouteID, variantStandbyWord)
	m, now := c.routeMemory()[key], nowUTC()
	if m.VariantBlockedAt(now) || c.variantUnusable(key) {
		return false
	}
	if c.mode == "lifeline-strict" && m.Confidence(now) <= 0 {
		return false
	}
	_, ok := variantUsable(lr, routeVariant{standby: true})
	return ok
}
