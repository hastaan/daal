// relaypack_recover_connect.go — the walk for a new address after a
// Connect that got nowhere.
//
// relaypack_recover.go walks when a route that WAS connected goes dead.
// A person who presses Connect on a relay that has already moved never
// gets that far: nothing carries, no route is lost, and the phone kept
// trying the old address at every press while the new one was published
// (a field report of 2027-01-01). So a Connect whose pass found nothing
// runs the same bounded walk before it answers, and passes once more when
// the walk applied something.
//
// Same rules as the engine's other walk: its floors and ceilings
// (core/refresh FailureTriggeredDue, so pressing again and again does not
// walk again and again), one pack, nothing in lifeline-strict, nothing
// with no network, direct dials only while no route is up, and a
// disconnect or a route picked by hand cuts it off. The host sees
// `auto.state` trying, verdict looking_for_address, and keeps its TUN.

package abi

import (
	"fmt"

	"daal/core/engine"
	"daal/core/refresh"
)

// connectRecoverLocked runs the walk for a Connect that ended in res and
// reports whether it applied something a new pass should try, or whether
// somebody else (a disconnect, a route picked by hand) took over. Called
// with Core.mu held; releases it while the walk runs.
func (c *Core) connectRecoverLocked(res AutoResult) (again, cancelled bool) {
	if res.Connected || res.Verdict == AutoVerdictCancelled || res.Verdict == AutoVerdictNetworkDown ||
		c.shuttingDown || c.activeRoute != "" || c.recover.done != nil ||
		c.mode == "lifeline-strict" || hostFacts().noNetwork() {
		return false, false
	}
	// The pack of the first route, in the order tried, whose walk is due.
	var packs []string
	route := ""
	for _, tr := range res.Tried {
		if packs, _, _ = c.recoverPacksLocked(tr.RouteID, true, ""); len(packs) > 0 {
			route = tr.RouteID
			break
		}
	}
	if route == "" {
		return false, false
	}
	budget := recoverAutoBudget
	if c.relayPackProbeLocked().LadderHeld(packs[0]) {
		budget = recoverLadderBudget
	}
	gen := c.auto.gen
	// The window keeps every ordinary fetch waiting while the walk is the
	// only thing that leaves the phone directly.
	guard := refresh.TunnelRequired()
	refresh.SetRecoveryWindow(true)
	refresh.SetTunnelRequired(false)
	t := c.recoverRegisterLocked(packs, RecoverTriggerFailure, budget)
	t.gen = gen
	c.recover.paused, t.paused = true, true
	t.lost = autoLost{routeID: route}
	a := &c.auto
	a.mu.Lock()
	verdict, mode := a.verdict, a.mode
	a.state, a.mode, a.verdict = AutoStateTrying, true, AutoVerdictLookingForAddress
	a.mu.Unlock()
	engine.LogInfo(fmt.Sprintf("recover start route=%s trigger=connect packs=%d", engine.LogID(route), len(packs)))

	c.mu.Unlock()
	results := runRecoverWalk(t, true)
	c.mu.Lock()
	defer close(t.done)

	stopped := c.recover.stops != t.stops || c.shuttingDown
	if c.recover.seq == t.seq {
		if c.recover.cancel != nil {
			c.recover.cancel()
		}
		c.recover.cancel, c.recover.done = nil, nil
		if c.recover.paused {
			// Not stopped from outside: the guard goes back to what the
			// pass left, and only then does the window close.
			c.recover.paused = false
			refresh.SetTunnelRequired(guard)
			refresh.SetRecoveryWindow(false)
		}
	}
	state, outcome, _ := recoverSummary(results)
	applied := map[string]bool{}
	for _, r := range results {
		if r.Applied || r.StandbyKeyAccepted {
			applied[r.RelayPackID] = true
		}
	}
	if stopped {
		// The state is whoever stopped it's. What was applied stays.
		engine.LogInfo(fmt.Sprintf("recover done route=%s result=cancelled", engine.LogID(route)))
		fieldTestRecoveryDone(RecoverCancelled, "")
		return false, true
	}
	c.recover.setResult(state, outcome)
	fieldTestRecoveryDone(state, outcome)
	engine.LogInfo(fmt.Sprintf("recover done route=%s result=%s outcome=%s packs_updated=%d",
		engine.LogID(route), state, engine.LogID(outcome), len(applied)))
	if len(applied) > 0 && c.store != nil && c.pm != nil {
		// Their failures were the old address's.
		if rows, err := c.store.ListRoutes(); err == nil {
			for _, row := range rows {
				if applied[row.RelayPackID] || row.RouteID == route {
					c.pm.Forgive(row.RouteID)
				}
			}
		}
	}
	if c.auto.gen != gen || c.activeRoute != "" {
		return false, true
	}
	// Back to the pass's own answer.
	a.mu.Lock()
	if a.state == AutoStateTrying {
		a.state, a.mode, a.verdict = AutoStateFailed, mode, verdict
	}
	a.mu.Unlock()
	return len(applied) > 0, false
}
