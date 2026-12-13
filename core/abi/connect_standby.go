package abi

// connect_standby.go — the ladder's ADDRESS VARIANT: a route dialled at
// its standby address (optional add-ons S7; docs/optional-addons-plan.md
// §1.5 and §4 position 3; specs/optional-addons-v1.md §3.3).
//
// WHAT IT IS. The same outbound with `server` swapped for the address
// routeStandbyAddress gives — the route's open `_standby`, or the
// address inside a held standby key that opens its sealed one. Nothing
// else changes: port, name, keys and credentials are the route's own,
// and the set-route guard runs on the moved outbound before it is
// dialled (variantBodyLocked), so it can only reach an address the
// publisher signed. Never for shadowsocks (the store holds no standby
// for it, and routeStandby refuses one) and never for a CDN-fronted
// route (it has no address to stand in for).
//
// WHEN. Only for an ADDRESS-SHAPED stop of the route in this pass:
//
//   - its TCP connect timed out (autoObs.synUnanswered);
//   - its attempt is refined `address_blocked` (two names to the same
//     address and port stopped alike);
//   - its hello went unanswered, and so did that of every other TCP
//     route to the same relay address the pass tried (relaySilent).
//
// A name-shaped stop (a reset at the hello, `name_blocked`) does not
// move the address: the hello ladder runs instead. And in a fall-over
// pass, the route that was connected and stopped carrying with
// tcp_connect_timeout gets it too (ladderLostStandby).
// A person's connect of one way (engine_set_route, connect_pinned.go)
// gets it too, after that way's TCP connect timed out: counted against
// the hourly allowance (unless it carried here before) but not held to
// it, and never as another way.
//
// A STANDBY THE PERSON JUST OPENED (wave 11, STANDBY-CODE-NO-KICK). A
// code typed and accepted (standby.go StandbyKey) leaves a note of the
// routes it opened; the next pass — the one the code starts at once
// when the phone wants to be connected and is not carrying
// (standbyKickLocked), a natural fall-over, or the person's Connect —
// takes the note and tries ONE of those standbys before anything else,
// alone, with no address-shaped stop needed (the person was sent the
// code because the address moved). One attempt per note: the routes a
// code opens share the one address, and if it is silent the others
// would be too; they keep the ordinary ladder below. Like the pinned
// connect it is counted against the hourly allowance (unless it carried
// here before) but not held to it, nor to the per-pass limit: each one
// needs a typed code.
//
// WHERE IN THE QUEUE. When the route's address did not answer (its TCP
// connect timed out, or every hello to it went unanswered: relaySilent)
// — and so for the fall-over's lost route, whose liveness check timed
// out at the TCP connect — before the next direct route to that same
// address, which would meet the same silence (wave 11,
// STANDBY-AFTER-DIRECT: a pass spent 5 s on each of two other routes to
// a given-back address before the standby carried in 310 ms). Routes to
// other addresses that rank above it stay ahead. Otherwise (a stop
// refined only as `address_blocked`, which is port-level evidence, or
// no direct route to that address is left) after every direct route of
// the pass and before the first CDN-fronted one (ladderMerge):
// zero-fetch before fetch, and a path no third party sees before the
// one Cloudflare sees. Never for a UDP or CDN-fronted route.
//
// HOW MUCH. One per route per pass; each counts against the ladder's
// per-pass limit (ladderPerPass) and, unless it carried here before,
// the network's hourly side-probe allowance (sideProbesPerHour); none
// is added once the limit that applies is spent. The allowance exists
// to stop probing addresses this network has not seen work: a standby
// that carried here (and has not failed or gone unanswered here since:
// standbyKnown) neither needs it nor spends it (wave 10,
// RESTORE-NO-STANDBY: a restore pass found the
// allowance spent by the day's tests and never tried the one address
// that last worked on this Wi-Fi). Unlike a hello variant it is offered
// in a pass the engine started by itself (a fall-over): the address it
// shows the network is the same relay with the same handshake, and
// recovering from a blocked address without the person doing anything
// is the add-on's whole purpose. In lifeline-strict only a standby that carried here
// before is used.
//
// MEMORY. Like any variant (`a:standby`): remembered per network when
// it carried, marked blocked for 72 h when it failed at the hello. A
// new standby address — a refreshed `_standby`, or a key accepted for a
// sealed one — rebinds the route (ladderBindOf) and the old record goes.

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/netmem"
	"daal/core/routestore"
)

// variantStandbyWord is the standby variant's closed word (its netmem
// key suffix and `tried[].variant`). Never an address.
const variantStandbyWord = "a:standby"

// patchServer is the route's outbound with `server` replaced; nothing
// else changes.
func patchServer(profile []byte, server string) ([]byte, error) {
	var ob map[string]any
	if err := json.Unmarshal(profile, &ob); err != nil {
		return nil, errVariantUnusable
	}
	if _, ok := ob["server"].(string); !ok {
		return nil, errVariantUnusable
	}
	ob["server"] = server
	return json.Marshal(ob)
}

// relaySilent: o went unanswered at its hello, and every other TCP
// attempt of this pass to the same relay address that failed went
// unanswered at the hello or at the TCP connect too.
func (p *autoPass) relaySilent(o autoObs) bool {
	silent := func(x autoObs) bool {
		return x.stoppedAtHello() && x.obs.Timeout && !x.obs.Reset && !x.obs.Closed
	}
	if o.host == "" || !silent(o) {
		return false
	}
	for _, x := range p.obs {
		if x.host != o.host || x.udp || x.unplaced || !x.failed() {
			continue
		}
		if !silent(x) && !x.synUnanswered() {
			return false
		}
	}
	return true
}

// standbyKnown: the standby carried on this network, and no try of it
// here since has failed or gone unanswered. Only such a standby is
// exempt from the hourly allowance. A standby that went dark (dropped,
// given back, re-assigned) stops being "known" at its first try that
// got no answer (standbySilentLocked writes the record's SilentSeq), so
// it is probed under the allowance again — never once a pass for good
// on the strength of one old success (Confidence never reaches 0 with
// age alone).
func standbyKnown(m netmem.RouteMemory, now time.Time) bool {
	return m.Confidence(now) > 0 && m.SilentSeq < m.CarriedSeq
}

// standbySilentLocked notes, on the standby's record for this network,
// that a try of it got no answer (a TCP connect or hello that timed
// out): its "carried here" no longer exempts it from the allowance
// (standbyKnown). Not a failure: no count, streak, grade or block moves
// (netmem RouteOutcome.Silent). Nothing is noted when the host says
// there is no network, or for network_offline: that silence is about
// the device.
func (c *Core) standbySilentLocked(routeID string, cat diagnostics.Category) {
	if cat == diagnostics.NetworkOffline || hostFacts().noNetwork() {
		return
	}
	c.rememberOutcome(netmem.VariantKey(routeID, variantStandbyWord), netmem.RouteOutcome{Silent: true, Category: string(cat)})
}

// standbyAllowedLocked: may the pass add one more standby attempt for
// this route? The per-pass limit, the hourly allowance, and
// lifeline-strict's "only what carried here before". counted: the
// attempt spends the hourly allowance — false for a standby that
// carried on this network and has not failed here since, which is
// neither refused by the allowance nor counted against it (the
// allowance exists to stop probing unknown addresses, not to block the
// one that last worked here).
func (p *autoPass) standbyAllowedLocked(routeID string) (ok, counted bool) {
	c, l := p.c, p.ladderState()
	if l.variants >= ladderPerPass {
		engine.LogInfo(fmt.Sprintf("auto ladder route=%s standby stop=per_pass", engine.LogID(routeID)))
		return false, false
	}
	key := netmem.VariantKey(routeID, variantStandbyWord)
	now := nowUTC()
	m := c.routeMemory()[key]
	if m.VariantBlockedAt(now) || c.variantUnusable(key) {
		return false, false
	}
	known := standbyKnown(m, now)
	if c.mode == "lifeline-strict" && m.Confidence(now) <= 0 {
		return false, false
	}
	if !known && !c.ladderBudgetLocked() {
		engine.LogInfo(fmt.Sprintf("auto ladder route=%s standby stop=hourly", engine.LogID(routeID)))
		return false, false
	}
	return true, !known
}

// ladderStandby returns the standby attempt of a route whose attempt o
// failed in an address-shaped way, when it has a standby and the
// budget allows. Counted at once.
func (p *autoPass) ladderStandby(rl *routeLadder, o autoObs, addressBlocked bool) (autoCandidate, bool) {
	if rl.standbyTried || rl.base.udp || rl.base.cdn {
		// One per route per pass; never for a UDP route or a
		// CDN-fronted one (see the top of this file).
		return autoCandidate{}, false
	}
	if !(o.synUnanswered() || addressBlocked || p.relaySilent(o)) {
		return autoCandidate{}, false
	}
	p.ladderBuild(rl, p.c.routeMemory(), nowUTC())
	if rl.lr.standby == "" {
		return autoCandidate{}, false
	}
	rl.standbyTried = true
	allowed, counted := p.standbyAllowedLocked(rl.base.routeID)
	if !allowed {
		return autoCandidate{}, false
	}
	v := routeVariant{standby: true}
	if _, ok := variantUsable(rl.lr, v); !ok {
		return autoCandidate{}, false
	}
	if counted {
		p.c.ladderNoteLocked()
	}
	p.ladderState().variants++
	rl.tried[v] = true
	remembered := ""
	if !counted {
		remembered = " remembered=true"
	}
	engine.LogInfo(fmt.Sprintf("auto ladder route=%s next%s%s", engine.LogID(rl.base.routeID), v.logField(), remembered))
	return p.ladderCandidate(rl, v), true
}

// queueStandby files a standby attempt for ladderMerge. hostSilent: the
// route's address did not answer (a TCP connect timeout, or relaySilent)
// — the attempt goes before the next direct route to that same address
// (standbyEarly); otherwise after the direct routes (standbyQ). See
// WHERE IN THE QUEUE at the top of this file.
func (p *autoPass) queueStandby(cd autoCandidate, hostSilent bool) {
	l := p.ladderState()
	if hostSilent && !cd.udp && !cd.cdn && cd.relayHost != "" {
		l.standbyEarly = append(l.standbyEarly, cd)
		return
	}
	l.standbyQ = append(l.standbyQ, cd)
}

// standbyLostShaped: the connected route's liveness failure is an
// address-shaped one (its relay address stopped answering a connect).
func standbyLostShaped(cat diagnostics.Category) bool {
	return cat == diagnostics.TCPConnectTimeout
}

// ladderLostStandbyWantedLocked: would a fall-over pass away from this
// route have its standby to try? Reads only; spends nothing.
func (c *Core) ladderLostStandbyWantedLocked(lost autoLost) bool {
	if !standbyLostShaped(lost.cat) || engine.IsUDPFamily(lost.family) || c.variantInUse(lost.routeID).standby {
		return false
	}
	lr, ok := c.ladderRouteByID(lost.routeID)
	if !ok || lr.standby == "" {
		return false
	}
	key := netmem.VariantKey(lost.routeID, variantStandbyWord)
	m := c.routeMemory()[key]
	now := nowUTC()
	if m.VariantBlockedAt(now) || c.variantUnusable(key) {
		return false
	}
	// As standbyAllowedLocked: one that carried here needs no allowance.
	if !standbyKnown(m, now) && !c.ladderBudgetLocked() {
		return false
	}
	return c.mode != "lifeline-strict" || m.Confidence(now) > 0
}

// ladderLostStandby files the standby attempt of the route the
// fall-over moved away from, when its address stopped answering.
func (p *autoPass) ladderLostStandby() {
	if p.lost == nil || !p.c.ladderLostStandbyWantedLocked(*p.lost) {
		return
	}
	cd, ok := p.c.ladderBaseCandidateLocked(p.lost.routeID)
	if !ok {
		return
	}
	cd.why = AutoWhyWasConnected
	rl := p.routeLadderOf(autoCandidate{routeID: cd.routeID})
	rl.base = cd
	if c, ok := p.ladderStandby(rl, autoObs{result: AutoResultNotCarrying, category: diagnostics.TCPConnectTimeout}, false); ok {
		// Its address stopped answering a connect (standbyLostShaped):
		// before the other direct routes to it.
		p.queueStandby(c, true)
	}
}

// standbyOpenedOKLocked: may a pass try this route's just-opened
// standby first? The pinned connect's rules (pinnedStandbyOKLocked: a
// standby is held, not CDN-fronted or UDP, not blocked or unusable
// here, lifeline-strict's "only what carried here", buildable) plus
// what keeps a route out of any automatic pass. Reads only.
func (c *Core) standbyOpenedOKLocked(id string) bool {
	if c.auto.scope != nil && !c.auto.scope[id] {
		return false
	}
	if c.variantInUse(id).standby || c.ladderModeRefusedLocked(id) {
		return false
	}
	lr, ok := c.ladderRouteByID(id)
	if !ok || lr.row.ManualOnly || lr.row.NeedsReimport || !routestore.IsSelectableFamily(lr.row.TransportFamily) {
		return false
	}
	return c.pinnedStandbyOKLocked(lr)
}

// standbyOpenedAnyLocked: does the note hold a standby a pass may try
// first? Reads only.
func (c *Core) standbyOpenedAnyLocked() bool {
	for id := range c.auto.standbyOpened {
		if c.standbyOpenedOKLocked(id) {
			return true
		}
	}
	return false
}

// standbyOpenedFront takes the note of the standbys the person's code
// opened (autoState.standbyOpened) — the part within this pass's scope
// is this pass's, whatever comes of it; a route outside the scope stays
// noted — and returns the attempt that goes first, alone: the standby of
// the route the pass is moving away from when the code opened it, else
// the first opened route in the queue's order, else the first by id.
// At most one per note (see the top of this file). nil when there is
// nothing to try.
func (p *autoPass) standbyOpenedFront(queue []autoCandidate) []autoCandidate {
	c := p.c
	if len(c.auto.standbyOpened) == 0 {
		return nil
	}
	note := c.auto.standbyOpened
	c.auto.standbyOpened = nil
	// A route outside this pass's scope (the person connected another
	// file) is not this pass's to take: its standby stays noted for the
	// pass that may try it (a later fall-over of that file, or the next
	// Connect of it).
	for id := range note {
		if c.auto.scope != nil && !c.auto.scope[id] {
			if c.auto.standbyOpened == nil {
				c.auto.standbyOpened = map[string]bool{}
			}
			c.auto.standbyOpened[id] = true
			delete(note, id)
		}
	}
	var ids []string
	seen := map[string]bool{}
	add := func(id string) {
		if note[id] && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if p.lost != nil {
		add(p.lost.routeID)
	}
	inQueue := map[string]autoCandidate{}
	for _, qc := range queue {
		if _, ok := inQueue[qc.routeID]; !ok {
			inQueue[qc.routeID] = qc
		}
		add(qc.routeID)
	}
	var rest []string
	for id := range note {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	for _, id := range rest {
		add(id)
	}
	sb := routeVariant{standby: true}
	l := p.ladderState()
	for _, id := range ids {
		if !c.standbyOpenedOKLocked(id) {
			continue
		}
		rl, ok := l.routes[id]
		if !ok {
			qc, listed := inQueue[id]
			if !listed {
				base, ok := c.ladderBaseCandidateLocked(id)
				if !ok {
					continue
				}
				qc = base
			}
			rl = p.routeLadderOf(qc)
			if !listed {
				// The route is not in this pass's list (it was left out,
				// or it is the one the pass is moving away from): its
				// standby is all that is tried of it, never a plain
				// retry.
				rl.tried[routeVariant{}] = true
			}
		}
		if rl.standbyTried || rl.tried[sb] {
			continue
		}
		p.ladderBuild(rl, c.routeMemory(), nowUTC())
		if rl.lr.standby == "" {
			// Read before the code opened it (the route's earlier
			// attempt in this pass).
			if lr, ok := c.ladderRouteByID(id); ok {
				rl.lr = lr
			}
		}
		rl.standbyTried = true
		rl.tried[sb] = true
		known := standbyKnown(c.routeMemory()[netmem.VariantKey(id, variantStandbyWord)], nowUTC())
		if !known {
			// Counted, never refused: the person typed the code, and the
			// address is the publisher's signed one.
			c.ladderNoteLocked()
		}
		l.variants++
		remembered := ""
		if known {
			remembered = " remembered=true"
		}
		engine.LogInfo(fmt.Sprintf("auto ladder route=%s next%s opened=true%s", engine.LogID(id), sb.logField(), remembered))
		cd := p.ladderCandidate(rl, sb)
		cd.alone = true
		return []autoCandidate{cd}
	}
	return nil
}

// ladderMerge puts what the ladder decided into the queue: `front` at
// the head (a hello variant goes at once, alone); each standby attempt
// waiting in standbyEarly right before the next direct route to its
// route's (silent) address, never before `front`; and those waiting in
// standbyQ — with any early one no direct route to its address is left
// for — after the last direct route, before the first CDN-fronted
// candidate, or at the end.
func (p *autoPass) ladderMerge(front, queue []autoCandidate) []autoCandidate {
	l := p.ladderState()
	sb, early := l.standbyQ, l.standbyEarly
	l.standbyQ, l.standbyEarly = nil, nil
	p.ladderEnqueued(len(front) + len(sb) + len(early))
	out := append(append([]autoCandidate(nil), front...), queue...)
	for _, cd := range early {
		at := -1
		for i := len(front); i < len(out); i++ {
			if !out[i].cdn && !out[i].variant.standby && out[i].relayHost == cd.relayHost {
				at = i
				break
			}
		}
		if at < 0 {
			sb = append(sb, cd)
			continue
		}
		engine.LogInfo(fmt.Sprintf("auto ladder route=%s standby at=before_direct", engine.LogID(cd.routeID)))
		out = append(out[:at], append([]autoCandidate{cd}, out[at:]...)...)
	}
	if len(sb) == 0 {
		return out
	}
	at := len(out)
	for i, cd := range out {
		if cd.cdn {
			at = i
			break
		}
	}
	merged := append(append(append([]autoCandidate(nil), out[:at]...), sb...), out[at:]...)
	return merged
}
