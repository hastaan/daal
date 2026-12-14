// Package pathmanager is the deterministic state machine that decides
// whether to attempt a route, leave it cooling down, or surface a failure
// to the user. Phase 1B ships the minimal slice: per-route cooldown,
// per-family cooldown, the auth_failed exemption, and the "why this
// route?" explanation strings.
//
// Phase 2 (V2) adds shortlist racing, per-network memory, route budgets,
// and mode-aware selection. None of those are implemented here.
package pathmanager

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"daal/core/diagnostics"
)

// sortRouteHealth sorts a RouteHealth slice in-place by route_id
// (stable, ascending) so diagnostics output is byte-stable.
func sortRouteHealth(rh []RouteHealth) {
	sort.SliceStable(rh, func(i, j int) bool { return rh[i].RouteID < rh[j].RouteID })
}

// sortSkipped sorts a SkippedFamily slice in-place by family name.
func sortSkipped(s []SkippedFamily) {
	sort.SliceStable(s, func(i, j int) bool { return s[i].Family < s[j].Family })
}

// State is the FSM state.
type State string

const (
	StateNoRoute    State = "NoRoute"
	StateConnecting State = "Connecting"
	// StateVerifying: the engine instance is running and the route's
	// data plane has not been proved yet (engine/proof.go). It is NOT
	// connected: sing-box dials lazily, so an instance that started says
	// nothing about whether the relay can be reached. Entered by
	// Verifying(); left by Connected() or Failed().
	StateVerifying State = "Verifying"
	StateConnected State = "Connected"
	StateCooldown  State = "Cooldown"
	StateFailed    State = "Failed"
	// StateBudgetExhausted (Phase 2A) is entered when a route's hourly
	// byte cap is hit. The state clears at the next hour bucket; the
	// scheduler's KindBudgetReset action fires HourRollover and the
	// caller flips back to NoRoute. The 8-state FSM landing in 2B
	// expands this into per-cause cooldowns; 2A keeps it minimal.
	StateBudgetExhausted State = "BudgetExhausted"
)

// RouteHealth is the per-route attribute tracked by the FSM. Phase
// 2B surfaces it through `engine_export_diagnostics.route_health[]`.
// It is the projection the desktop's RouteHealthTable consumes.
type RouteHealth struct {
	RouteID         string               `json:"route_id"`
	InCooldown      bool                 `json:"in_cooldown"`
	CooldownReason  diagnostics.Category `json:"cooldown_reason,omitempty"`
	CooldownUntil   time.Time            `json:"cooldown_until,omitempty"`
	BudgetExhausted bool                 `json:"budget_exhausted"`
	// Degraded is set when the route's last proof succeeded but was a
	// degraded outcome (today only diagnostics.PathTooSlow). It is not
	// a failure: no cooldown accompanies it. Cleared by the next clean
	// Connected().
	Degraded diagnostics.Category `json:"degraded,omitempty"`
}

// Manager owns the FSM. Phase 2B widens it with a parallel `posture`
// axis (V2.3 8-state vocabulary), per-route health (`routeHealth`),
// and the V2.3 family-escalation counter (`familyEscalation`). All
// existing fields and methods that 1B/1C/1.5/2A callers rely on are
// preserved untouched.
type Manager struct {
	mu             sync.Mutex
	state          State
	currentRoute   string
	currentFamily  string
	routeCooldown  map[string]time.Time
	familyCooldown map[string]time.Time
	failures       map[string][]time.Time // family → recent failure timestamps (hour-bucketed)
	lastReason     string
	now            func() time.Time

	// Phase 2B additions:

	// posture is the V2.3 application-posture axis. Orthogonal to
	// `state`. Default is PostureNoRoute.
	posture Posture

	// routeHealth carries per-route cooldown/budget attributes.
	// Updated on Failed and on BudgetExhausted; consumed by
	// RouteHealth().
	routeHealth map[string]RouteHealth

	// familyEscalation is the family-cooldown ladder step counter
	// keyed by `familyEscKey(family, activeNetwork)`. 0 = no
	// cooldown. Reset on a successful Connected() in the same
	// family on the same network.
	//
	// Phase 2C widens the key from `family` to `(family,
	// network_id)`; the empty-string activeNetwork case (which is
	// what every pre-2C call site supplies) collapses to the legacy
	// `family` form so 2B tests stay byte-stable.
	familyEscalation map[string]int

	// familyLastReason carries the V0.3 category that drove the most
	// recent family cooldown. Surfaced as part of LastReason for the
	// V2.3 user-visible "VLESS-Reality routes are cooling down…"
	// message. Keyed identically to familyEscalation.
	familyLastReason map[string]diagnostics.Category

	// familyChargedBy names the route whose family-class failure set
	// the family's current cooldown (the latest step). Keyed
	// identically to familyCooldown. For ForgiveFamilyChargedBy: a
	// charge is taken back only by the route that made it, on the
	// network it was made on.
	familyChargedBy map[string]string

	// activeNetwork is the V2.4 hashed network ID the manager is
	// currently bound to. Empty string == sentinel "unset" / "global"
	// for back-compat with pre-2C callers.
	activeNetwork string
}

// New returns a fresh Manager.
func New() *Manager {
	return &Manager{
		state:            StateNoRoute,
		routeCooldown:    map[string]time.Time{},
		familyCooldown:   map[string]time.Time{},
		failures:         map[string][]time.Time{},
		now:              func() time.Time { return time.Now().UTC() },
		posture:          PostureNoRoute,
		routeHealth:      map[string]RouteHealth{},
		familyEscalation: map[string]int{},
		familyLastReason: map[string]diagnostics.Category{},
		familyChargedBy:  map[string]string{},
	}
}

// SetNow overrides the clock for tests.
func (m *Manager) SetNow(f func() time.Time) { m.now = f }

// SetActiveNetwork records the network ID the manager is currently
// bound to. Phase 2C. The family-escalation counter is keyed by
// (family, network_id); a roam to a different network resets the
// ladder for that family on the new network. Empty string is the
// legacy "global" key (preserves 2B test behaviour).
//
// MUST NOT touch state or session-level structures.
func (m *Manager) SetActiveNetwork(networkID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activeNetwork = networkID
}

// ActiveNetwork returns the manager's currently bound network ID.
func (m *Manager) ActiveNetwork() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.activeNetwork
}

// familyEscKey is the composite key used by familyEscalation,
// familyLastReason, and familyCooldown. Pre-2C callers (and 2B
// tests) supply activeNetwork == "" and observe the legacy
// `family`-only key.
func familyEscKey(family, networkID string) string {
	if networkID == "" {
		return family
	}
	return family + "@" + networkID
}

// State returns the current state.
func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// LastReason returns the last "why this route?" explanation.
func (m *Manager) LastReason() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastReason
}

// CanAttempt reports whether routeID is currently outside its cooldown
// window. The reason is human-readable and shown in Diagnostics.
func (m *Manager) CanAttempt(routeID, family string) (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if t, ok := m.routeCooldown[routeID]; ok && now.Before(t) {
		return false, fmt.Sprintf("route cooling down until %s", t.UTC().Format(time.RFC3339))
	}
	famKey := familyEscKey(family, m.activeNetwork)
	if t, ok := m.familyCooldown[famKey]; ok && now.Before(t) {
		return false, fmt.Sprintf("transport family %s cooling down until %s",
			family, t.UTC().Format(time.RFC3339))
	}
	return true, ""
}

// Attempt records that we are about to try routeID.
func (m *Manager) Attempt(routeID, family string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = StateConnecting
	m.currentRoute = routeID
	m.currentFamily = family
	m.lastReason = "attempting route " + routeID
}

// Verifying records that the engine instance for the current route is
// up and its data plane is being proved. Nothing about cooldowns or
// escalation changes: no outcome exists yet.
func (m *Manager) Verifying() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = StateVerifying
	m.lastReason = "checking that " + m.currentRoute + " carries traffic"
}

// MarkDegraded records that the current route is connected but its
// proof was a degraded outcome. Call after Connected().
func (m *Manager) MarkDegraded(cat diagnostics.Category) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rid := m.currentRoute
	if rid == "" {
		return
	}
	h := m.routeHealth[rid]
	h.RouteID = rid
	h.Degraded = cat
	m.routeHealth[rid] = h
	m.lastReason = fmt.Sprintf("tunnel up on %s, but degraded: %s", rid, cat)
}

// Resume makes routeID the current route again without recording an
// attempt. The liveness check uses it when a route that failed while
// connected is about to be reported on (Failed and Connected both act
// on the current route's family and health entry).
func (m *Manager) Resume(routeID, family string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.currentRoute = routeID
	m.currentFamily = family
}

// Connected records a successful tunnel. Phase 2B: also resets the
// family-escalation counter so a freshly-recovered family starts the
// next cooldown event at ladder step 1.
func (m *Manager) Connected() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = StateConnected
	m.lastReason = "tunnel up on " + m.currentRoute
	if m.currentFamily != "" {
		// Family is healthy on THIS network → reset escalation for
		// (family, activeNetwork). Pre-existing family cooldown
		// (still pending in familyCooldown) keeps its expiry, but
		// the next family cooldown event on this same network
		// re-starts at step 1. A different network's escalation for
		// the same family is intentionally untouched (V2.4: per-
		// network memory).
		key := familyEscKey(m.currentFamily, m.activeNetwork)
		delete(m.familyEscalation, key)
		delete(m.familyLastReason, key)
	}
	if rid := m.currentRoute; rid != "" {
		// A successful Connected() clears the route's cooldown.
		delete(m.routeCooldown, rid)
		h := m.routeHealth[rid]
		h.RouteID = rid
		h.InCooldown = false
		h.CooldownReason = ""
		h.CooldownUntil = time.Time{}
		h.Degraded = ""
		m.routeHealth[rid] = h
	}
}

// Disconnect clears the active state without recording a failure.
func (m *Manager) Disconnect() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = StateNoRoute
	m.currentRoute = ""
	m.currentFamily = ""
	m.lastReason = "user disconnected"
}

// Failed records a failure with its V0.3 category, applies cooldown
// according to category rules, and updates the FSM.
//
// Phase 2B: the family-cooldown trigger is now hybrid:
//   - Family-class categories (TLS-SNI, UDP-unavailable,
//     QUIC-unavailable per `IsFamilyClass`) fire a family cooldown
//     immediately at ladder step 1, advancing through the V2.3
//     5min/15min/1h/4h/24h ladder on subsequent events.
//   - Per-route classes keep the legacy "3 failures in 1h on the
//     same family → fire family cooldown" trigger; the duration is
//     now drawn from the same V2.3 ladder rather than a hard-coded
//     1 h.
//
// `route_health[routeID]` is updated on every call; it carries the
// V0.3 category and the cooldown expiry into the diagnostics blob.
func (m *Manager) Failed(routeID, family string, cat diagnostics.Category) {
	m.failed(routeID, family, cat, true)
}

// FailedCandidate is Failed for a route that was one candidate of an
// automatic pass (abi.ConnectAuto). The route cools down exactly as it
// does after Failed, and a family-class category still cools the family
// at once. What it leaves out is the "three failures of a family in an
// hour" count: that count measures somebody trying one family again and
// again, and a pass that walks every route the person holds — started by
// a button, by the host's retry loop or by the engine itself — would
// trip it for every family at once and then climb the 5 min … 24 h
// ladder for as long as an outage lasts.
func (m *Manager) FailedCandidate(routeID, family string, cat diagnostics.Category) {
	m.failed(routeID, family, cat, false)
}

// Forgive lifts the cooldown of ONE route and nothing else: the reason
// it last failed stays in RouteHealth, the FSM state and any family
// cooldown are untouched. For a failure that turned out to say nothing
// about the route (abi: a pass in which nothing at all answered — the
// device had no working network, and every route "failed" alike).
func (m *Manager) Forgive(routeID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.routeCooldown, routeID)
	if h, ok := m.routeHealth[routeID]; ok {
		h.InCooldown = false
		h.CooldownUntil = time.Time{}
		m.routeHealth[routeID] = h
	}
}

// ForgiveFamily takes back ONE family-class charge of a family on the
// ACTIVE network: its cooldown is lifted and its escalation goes one step
// back down (an escalation earned before stays). Route cooldowns,
// RouteHealth and every other network's state are untouched. For a
// family whose cooldown a route's hello-shaped failure started, when a
// changed hello of the SAME route then carried on the same network (abi
// connect_ladder.go): the family is not what the censor stopped. The
// caller decides that this route's charge is the one being taken back.
func (m *Manager) ForgiveFamily(family string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forgiveFamilyLocked(familyEscKey(family, m.activeNetwork))
}

// ForgiveFamilyChargedBy is ForgiveFamily when, and only when, the
// family's cooldown on the ACTIVE network is still running and its
// latest step was set by routeID's own family-class failure. Reports
// whether it forgave. For a route whose profile changed (abi
// routeRefreshed: new credentials for the same server): the charge it
// made goes, while a step another route earned — or one earned on
// another network — stays.
func (m *Manager) ForgiveFamilyChargedBy(routeID, family string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := familyEscKey(family, m.activeNetwork)
	until, ok := m.familyCooldown[key]
	if !ok || !m.now().Before(until) || m.familyChargedBy[key] != routeID {
		return false
	}
	m.forgiveFamilyLocked(key)
	return true
}

func (m *Manager) forgiveFamilyLocked(key string) {
	delete(m.familyCooldown, key)
	delete(m.familyChargedBy, key)
	if m.familyEscalation[key] > 1 {
		m.familyEscalation[key]--
	} else {
		delete(m.familyEscalation, key)
		delete(m.familyLastReason, key)
	}
}

// EndAttempt closes the attempt in flight on routeID without an outcome
// for the route: no cooldown, no health entry, no family count. For an
// attempt that tried something OTHER than the route as it is (abi
// connect_ladder.go: a variant of its first flight) and did not carry —
// the route is not what failed, but the FSM must not go on saying it is
// being checked. A no-op when routeID is not the current route.
func (m *Manager) EndAttempt(routeID, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentRoute != routeID {
		return
	}
	m.state = StateFailed
	m.lastReason = reason
}

func (m *Manager) failed(routeID, family string, cat diagnostics.Category, countFamily bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !diagnostics.IsCensorshipClass(cat) {
		// ONE rule decides which failures cool a route down: the
		// taxonomy's (diagnostics.IsCensorshipClass). This used to be
		// a list of its own, and it drifted: `unknown` (the taxonomy:
		// "no automatic action") and `origin_unhealthy` fell through to
		// a 5-minute cooldown. A VLESS credential the relay revoked
		// fails as carry + closed, which is `unknown` — so the person
		// whose helper had just sent a new file found every route
		// "cooling down" for minutes (seen on a phone, 2026-12-14).
		//
		// Not censorship-class: credentials refused, a path that is
		// only slow, a relay that answers but reaches nothing, a
		// failure nobody can name, … A cooldown of this ROUTE (or,
		// three times, of its whole family) helps none of them.
		// Surface the failure via routeHealth (no cooldown, but the
		// reason is recorded so the desktop can render a badge).
		m.failedUncooledLocked(routeID, cat)
		return
	}
	m.coolLocked(routeID, family, cat, perRouteCooldown(cat), countFamily)
}

// FailedUncharged records a failure of routeID with no cooldown and no
// family count, whatever its category: the reason is kept in
// RouteHealth, the FSM is Failed. For a failure of a profile the route
// no longer has (abi: a body dialled before an import replaced the
// route's profile, failing after it) — the route as it now is has not
// been tried.
func (m *Manager) FailedUncharged(routeID string, cat diagnostics.Category) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failedUncooledLocked(routeID, cat)
}

func (m *Manager) failedUncooledLocked(routeID string, cat diagnostics.Category) {
	m.state = StateFailed
	m.lastReason = string(cat) + " — no automatic cooldown"
	h := m.routeHealth[routeID]
	h.RouteID = routeID
	h.InCooldown = false
	h.CooldownReason = cat
	h.CooldownUntil = time.Time{}
	m.routeHealth[routeID] = h
}

// ApplyCooldown cools routeID down for dur whatever the reason, and
// records cat as that reason. For a cooldown somebody ASKED for
// (engine_apply_cooldown: the desktop's "rest this route"), which is not
// a classified failure and so is not subject to the no-cooldown rule
// Failed applies. The family is charged as Failed charges it for cat.
// dur <= 0 takes the category's own duration (perRouteCooldown).
func (m *Manager) ApplyCooldown(routeID, family string, cat diagnostics.Category, dur time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if dur <= 0 {
		dur = perRouteCooldown(cat)
	}
	m.coolLocked(routeID, family, cat, dur, true)
}

// coolLocked starts routeID's cooldown of dur for cat and charges its
// family. Called with m.mu held.
func (m *Manager) coolLocked(routeID, family string, cat diagnostics.Category, dur time.Duration, countFamily bool) {
	now := m.now()
	m.routeCooldown[routeID] = now.Add(dur)

	// === Hybrid family-cooldown trigger (Phase 2B) ===
	//
	// Family-class categories: fire the next ladder step immediately.
	// Per-route classes: keep the 3-failures-in-1h preamble; on trip,
	// fire the next ladder step.
	famKey := familyEscKey(family, m.activeNetwork)
	if IsFamilyClass(cat) {
		m.familyEscalation[famKey]++
		step := m.familyEscalation[famKey]
		m.familyCooldown[famKey] = now.Add(FamilyCooldownStep(step))
		m.familyLastReason[famKey] = cat
		m.familyChargedBy[famKey] = routeID
	} else if countFamily {
		// Per-route class: track failures within the current hour
		// bucket on this (family, network) and trip family cooldown
		// after 3 (preserves legacy 2A behaviour for these classes,
		// now correctly partitioned by network).
		bucket := now.Truncate(time.Hour)
		bucketed := append([]time.Time{}, m.failures[famKey]...)
		bucketed = append(bucketed, bucket)
		prune := bucketed[:0]
		for _, t := range bucketed {
			if !t.Before(bucket.Add(-1 * time.Hour)) {
				prune = append(prune, t)
			}
		}
		m.failures[famKey] = prune
		if len(prune) >= 3 {
			m.familyEscalation[famKey]++
			step := m.familyEscalation[famKey]
			m.familyCooldown[famKey] = now.Add(FamilyCooldownStep(step))
			m.familyLastReason[famKey] = cat
			// Three failures, not one route's: nobody's to take back.
			delete(m.familyChargedBy, famKey)
		}
	}

	m.state = StateCooldown
	m.lastReason = fmt.Sprintf("%s on %s; cooldown %s", cat, routeID, dur)
	h := m.routeHealth[routeID]
	h.RouteID = routeID
	h.InCooldown = true
	h.CooldownReason = cat
	h.CooldownUntil = m.routeCooldown[routeID]
	m.routeHealth[routeID] = h
}

func perRouteCooldown(cat diagnostics.Category) time.Duration {
	switch cat {
	case diagnostics.TCPConnectTimeout, diagnostics.DNSTimeout:
		return 5 * time.Minute
	case diagnostics.TCPReset, diagnostics.TLSHandshakeFailed:
		return 30 * time.Minute
	case diagnostics.TLSSNIOrCertBlockSuspected:
		return 1 * time.Hour
	case diagnostics.UDPUnavailable, diagnostics.QUICUnavailable:
		return 2 * time.Hour
	case diagnostics.UDPNoReply:
		// One silent UDP endpoint is the UDP twin of an unanswered SYN:
		// the route cools down like tcp_connect_timeout. It is NOT a
		// family-class category — nothing is known about UDP elsewhere.
		return 5 * time.Minute
	case diagnostics.UDPAddressBlocked:
		return 30 * time.Minute
	case diagnostics.UDPPortBlocked:
		return 30 * time.Minute
	case diagnostics.DNSPoisoned:
		return 30 * time.Minute
	case diagnostics.EngineCrash:
		return 5 * time.Minute
	}
	return 5 * time.Minute
}

// BudgetExhausted (Phase 2A) is the FSM entry-point invoked when a
// route hits its hourly byte cap. The route is added to the cooldown
// map until the next hour bucket; LastReason carries the V2.1 message
// the GUI / diagnostics surfaces.
//
// The cooldown duration is set to the time until the next hour bucket
// rolls; the scheduler's KindBudgetReset action also clears the
// counter at that boundary, so the route is selectable again on the
// next attempt.
func (m *Manager) BudgetExhausted(routeID, family string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	nextHour := now.Truncate(time.Hour).Add(time.Hour)
	m.routeCooldown[routeID] = nextHour
	m.state = StateBudgetExhausted
	m.lastReason = fmt.Sprintf("route %s exhausted hourly budget; resumes %s",
		routeID, nextHour.UTC().Format(time.RFC3339))
	h := m.routeHealth[routeID]
	h.RouteID = routeID
	h.BudgetExhausted = true
	h.CooldownUntil = nextHour
	m.routeHealth[routeID] = h
	_ = family
}

// === Phase 2B posture-axis accessors ===

// Posture returns the current V2.3 posture state.
func (m *Manager) Posture() Posture {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.posture
}

// SetPosture transitions the posture to `to` via `event`. Returns
// an error if the transition is not in the closed LegalTransitions
// table; the posture is NOT changed on illegal transitions and
// LastReason is updated to surface the violation.
func (m *Manager) SetPosture(event PostureEvent, to Posture) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	from := m.posture
	if !IsLegal(from, event, to) {
		m.lastReason = fmt.Sprintf("posture: illegal transition %s --%s--> %s", from, event, to)
		return fmt.Errorf("pathmanager: illegal posture transition %s --%s--> %s", from, event, to)
	}
	m.posture = to
	return nil
}

// RouteHealth returns the per-route health table sorted by route_id.
// Includes routes in cooldown, with budget exhausted, or with a
// non-cooldown V0.3 category recently surfaced (auth_failed etc).
func (m *Manager) RouteHealth() []RouteHealth {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	out := make([]RouteHealth, 0, len(m.routeHealth))
	for rid, h := range m.routeHealth {
		// Project cooldown freshness against the current time so a
		// stale entry from an earlier bucket doesn't render as still
		// in cooldown.
		if !h.CooldownUntil.IsZero() && now.Before(h.CooldownUntil) {
			h.InCooldown = true
		} else {
			h.InCooldown = false
		}
		// Budget exhaustion clears at the next hour bucket; the FSM
		// caller (engine layer) flips the BudgetExhausted bit back to
		// false on the next successful Connected(). We keep the bit
		// stable here to avoid hiding the state from diagnostics.
		h.RouteID = rid
		out = append(out, h)
	}
	sortRouteHealth(out)
	return out
}

// SkippedFamilies returns the family-cooldown table projected for
// diagnostics. Entries with expired `until` are dropped. Phase 2C
// projects the composite (family, network_id) key down to family
// only — the diagnostics root already carries `current_network_id`,
// and emitting the full composite would needlessly duplicate it on
// every row. If a family is in cooldown on multiple networks, only
// the row matching the active network is surfaced (which is the
// information the user can act on right now).
func (m *Manager) SkippedFamilies() []SkippedFamily {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	out := make([]SkippedFamily, 0, len(m.familyCooldown))
	for famKey, until := range m.familyCooldown {
		if !now.Before(until) {
			continue
		}
		fam, net := splitFamilyEscKey(famKey)
		// Only surface entries that belong to the current network
		// (or the legacy "global" key for pre-2C behaviour).
		if net != "" && net != m.activeNetwork {
			continue
		}
		out = append(out, SkippedFamily{
			Family:     fam,
			Until:      until.UTC(),
			LadderStep: m.familyEscalation[famKey],
		})
	}
	sortSkipped(out)
	return out
}

// splitFamilyEscKey is the inverse of familyEscKey. Returns
// (family, networkID); networkID is empty for legacy keys.
func splitFamilyEscKey(k string) (string, string) {
	for i := len(k) - 1; i >= 0; i-- {
		if k[i] == '@' {
			return k[:i], k[i+1:]
		}
	}
	return k, ""
}

// NextRoute is the engine-facing "best route under the current mode
// and network" picker. It wires pathmanager.Rank (Phase 2B, pure
// filter+sort) into the FSM by additionally filtering out routes
// that are in cooldown OR whose family is in cooldown on the active
// network. Returns the chosen route_id and ok=true; ok=false when
// no route survives all filters.
//
// Phase 2C: the connect path (engine_set_route) still accepts a
// user-chosen route_id verbatim. NextRoute is exposed for the
// desktop's "best route on this network" suggestion and for tests;
// 2D may wire it into the auto-route path.
func (m *Manager) NextRoute(rs []Route, mode string) (string, bool) {
	ranked := Rank(rs, mode)
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for _, r := range ranked {
		if t, ok := m.routeCooldown[r.RouteID]; ok && now.Before(t) {
			continue
		}
		famKey := familyEscKey(r.Family, m.activeNetwork)
		if t, ok := m.familyCooldown[famKey]; ok && now.Before(t) {
			continue
		}
		// Skip routes flagged budget-exhausted in routeHealth (the
		// budget engine has already tripped them at this hour).
		if h, ok := m.routeHealth[r.RouteID]; ok && h.BudgetExhausted {
			continue
		}
		return r.RouteID, true
	}
	return "", false
}
