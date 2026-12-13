package netmem

import (
	"encoding/json"
	"sort"
	"time"
)

// FamilyStats is the per-route-family success/failure counter for a
// single network. Roadmap V2.4 bullet "route-family-level
// success/failure counts per network".
//
// FRP-2 (Phase 30): widened with optional sparse per-RelayPack-key
// sub-counters so the FRP-3 selector can read mode-aware per-network
// success memory keyed on
// `(family × exposure_mode × public_risk_tag_signature × outcome)`
// per supplement §13.4. The outer (family-keyed) counters are
// preserved for legacy entries; FRP-3 prefers entries with matching
// `public_risk_tag_signature` and falls back to the outer counters
// otherwise.
//
// Wire-compat: ByRelayPack uses `omitempty`, so pre-FRP-2 snapshots
// round-trip byte-identical (no `"by_relay_pack": null` injected).
type FamilyStats struct {
	Successes   uint64          `json:"successes"`
	Failures    uint64          `json:"failures"`
	ByRelayPack []RelayPackStat `json:"by_relay_pack,omitempty"`
}

// RelayPackKey is the FRP-2-widened netmem dimension. Sparse: only
// populated when the FRP-3 selector records a RelayPack-aware
// outcome. Legacy entries (no RelayPack) leave this struct
// zero-valued; readers treat zero-valued keys as wildcard fall-through.
//
// Field semantics:
//   - Family: the route family the outcome was observed against
//     (e.g. "vless-reality"). Cross-checked against the outer
//     RouteFamilyStats key.
//   - ExposureMode ∈ {direct_vps, cdn_fronted, ""}. "" = wildcard.
//   - PublicRiskTagSignature: canonical-sorted-and-comma-joined
//     `public_risk_tags[]` of the candidate that produced the
//     outcome. Computed by FRP-3 at write time. "" = wildcard.
//   - Outcome ∈ {success, classified_failure, ""}.
type RelayPackKey struct {
	Family                 string `json:"family,omitempty"`
	ExposureMode           string `json:"exposure_mode,omitempty"`
	PublicRiskTagSignature string `json:"public_risk_tag_signature,omitempty"`
	Outcome                string `json:"outcome,omitempty"`
}

// RelayPackStat is the per-key (key, successes, failures) tuple
// stored in FamilyStats.ByRelayPack. FRP-3 is the writer.
type RelayPackStat struct {
	Key       RelayPackKey `json:"key"`
	Successes uint64       `json:"successes"`
	Failures  uint64       `json:"failures"`
}

// RouteHealthSlim is the persisted projection of pathmanager's
// RouteHealth row — only what's needed to restore last-known good
// state. Reasons are V0.3 categories (string).
type RouteHealthSlim struct {
	Posture         string    `json:"posture"`
	CooldownReason  string    `json:"cooldown_reason,omitempty"`
	CooldownUntil   time.Time `json:"cooldown_until,omitempty"`
	BudgetExhausted bool      `json:"budget_exhausted,omitempty"`
}

// Snapshot is the per-network memory blob serialised as canonical
// JSON. Stable across versions: adding a field is allowed, removing
// or renaming requires a v2 spec.
type Snapshot struct {
	// Mode last active on this network. One of {"lifeline",
	// "normal", "bulk"} at 2C; widens to "lifeline-strict" at 2D.
	Mode string `json:"mode"`

	// LastSeen is updated on every Put. Drives the 30-day Sweep.
	LastSeen time.Time `json:"last_seen"`

	// RouteFamilyStats — per-family success/failure counts. Sparse:
	// only families that have been exercised on this network appear.
	RouteFamilyStats map[string]FamilyStats `json:"route_family_stats,omitempty"`

	// RouteHealth — per-route FSM at swap-out time. NO LONGER WRITTEN
	// (B2-d): nothing ever read it back, and the durable
	// routes.cooldown_until column and RouteMemory below hold what it
	// was meant to restore. Kept only so records written by older
	// builds still parse; the next write of such a record drops it.
	RouteHealth map[string]RouteHealthSlim `json:"route_health,omitempty"`

	// BudgetUsage — per-route consumed bytes for THE LAST observed
	// hour bucket. Restored on reconnect IF the bucket is still
	// current; if the bucket has rolled, Snapshot.applyBucket()
	// discards.
	BudgetUsage  map[string]uint64 `json:"budget_usage,omitempty"`
	BudgetBucket time.Time         `json:"budget_bucket,omitempty"`

	// Network-diagnosis indicators — V0.3 + V2.4 roadmap bullets.
	UDPProbeOK  bool      `json:"udp_probe_ok,omitempty"`
	UDPProbeAt  time.Time `json:"udp_probe_at,omitempty"`
	DNSPoisoned bool      `json:"dns_poisoned,omitempty"`

	// DEAD HINT (B5): nothing in the field sets or reads this; see
	// Store.RecordWinningRendezvousChannel.
	//
	// Phase 3B. The rendezvous channel that most recently
	// completed a successful Solicit on THIS network. Empty
	// string means "no winner recorded on this network." The
	// 3B Selector consults this field as a soft hint: with a
	// recorded winner, the Selector fires that channel at t=0
	// regardless of bundle-supplied or per-engine-overridden
	// priority. The hint is per-network and never leaves the
	// device. See specs/network-memory-v1.md "Phase 3B widening"
	// and specs/rendezvous-channels-v1.md.
	LastWinningRendezvousChannel string `json:"last_winning_rendezvous_channel,omitempty"`

	// DEAD HINT (B5): nothing in the field sets or reads this; see
	// Store.RecordLastUsedMasqueSubmode.
	//
	// Phase 3C. The MASQUE sub-mode that most recently
	// completed a successful Dial on THIS network. One of
	// {"masque_h3_quic", "masque_h2_connect", "masque_lifeline"}
	// or "" (no record). The 3C masque handler's chooseSubmode
	// cascade consults this field as a soft hint: with a
	// recorded value, the handler biases the start rung to it
	// (step 3 of the cascade), running before the per-session
	// UDP probe. The hint is per-network and never leaves the
	// device. See specs/network-memory-v1.md "Phase 3C widening"
	// and specs/masque-ladder-v1.md.
	LastUsedMasqueSubmode string `json:"last_used_masque_submode,omitempty"`

	// RouteMemory — what each route did the last times it was tried on
	// THIS network, for the automatic connect's ordering ("the route
	// that carried here last goes first; a route that failed here
	// recently goes last"). Keyed by route id. RouteMemorySeq is the
	// counter the entries are ordered by. See RouteMemory.
	RouteMemory    map[string]RouteMemory `json:"route_memory,omitempty"`
	RouteMemorySeq uint64                 `json:"route_memory_seq,omitempty"`

	// CoverNamesShown — the connect ladder's per-relay name count on
	// THIS network (variant.go RecordCoverNameShown): for each relay
	// (ShownKey of its address), the ShownKey of every cover name ever
	// presented to it from here. Hashes only, never a name or an
	// address. Not keyed by route, so forgetting or re-minting a route
	// does not reset it; it goes with the snapshot (Sweep, Forget).
	CoverNamesShown map[string][]string `json:"cover_names_shown,omitempty"`

	// SideProbeHours — the hourly side-probe allowance spent on THIS
	// network (abi connect_race.go sideProbesPerHour): hour bucket (unix
	// seconds, truncated, as RouteMemory keeps its times) → how many side
	// probes started in it. Only the last two hours are kept. Written
	// when a probe starts, read when the engine adopts the network, so a
	// restart does not hand the network a fresh allowance (MP-34).
	SideProbeHours map[int64]int `json:"side_probe_hours,omitempty"`
}

// RouteMemory is one route's record on one network.
//
// PRIVACY SHAPE. Times are HOUR BUCKETS (unix seconds, truncated), the
// resolution the route store keeps its own outcomes at: a seized device
// must not show the minute its owner connected. Hour buckets cannot
// order a success and a failure inside one hour — the hour in which a
// recovery matters most — so every record also takes the next value of
// the snapshot's counter (RouteMemorySeq). The counter orders events
// exactly and says nothing about when they happened. The failure is a
// category from the closed taxonomy, never an error text.
type RouteMemory struct {
	CarriedHour    int64  `json:"carried_hour,omitempty"`
	CarriedSeq     uint64 `json:"carried_seq,omitempty"`
	FailedHour     int64  `json:"failed_hour,omitempty"`
	FailedSeq      uint64 `json:"failed_seq,omitempty"`
	FailedCategory string `json:"failed_category,omitempty"`
	// SilentSeq: the latest check of the route here got no answer at all,
	// in a pass where nothing answered — forgiven, so NOT a failure (the
	// automatic connect's autoSettleLocked). Ordered by the same counter.
	// It moves no grade, count, streak or hour, and CarriedLast /
	// FailedSince ignore it on purpose: the connect order after a network
	// blip is unchanged. Only Measured().LastFailed reads it, so a page
	// does not say "works here" of a route whose latest try here got
	// silence (a deleted relay), nor "not tried here" of a route that was
	// tried.
	SilentSeq uint64 `json:"silent_seq,omitempty"`

	// Measurement (measure.go): the smoothed setup time and how many
	// samples went into it, how many recorded checks carried and failed,
	// the two streaks the grade reads, and the committed speed word with
	// the candidate one sample has proposed.
	SetupMs    int    `json:"setup_ms,omitempty"`
	Samples    int    `json:"samples,omitempty"`
	Carried    int    `json:"carried,omitempty"`
	Failed     int    `json:"failed,omitempty"`
	FailStreak int    `json:"fail_streak,omitempty"`
	SlowStreak int    `json:"slow_streak,omitempty"`
	Speed      string `json:"speed,omitempty"`
	SpeedNext  string `json:"speed_next,omitempty"`
}

// CarriedLast reports whether the route's most recent recorded outcome
// on this network was a round trip.
func (m RouteMemory) CarriedLast() bool { return m.CarriedSeq > m.FailedSeq }

// FailedSince reports whether the route's most recent recorded outcome
// on this network was a failure no older than the hour bucket of
// `cutoff`. An older failure is history, not a reason to try the route
// last.
func (m RouteMemory) FailedSince(cutoff time.Time) bool {
	return m.FailedSeq > m.CarriedSeq && m.FailedHour >= cutoff.UTC().Truncate(time.Hour).Unix()
}

// Empty reports whether the snapshot has no observed data. A fresh
// Get() that misses returns (Snapshot{}, false); callers may also
// call Empty() defensively after Get to know whether they should
// treat the network as fresh.
func (s Snapshot) Empty() bool {
	return s.Mode == "" &&
		s.LastSeen.IsZero() &&
		len(s.RouteFamilyStats) == 0 &&
		len(s.RouteHealth) == 0 &&
		len(s.BudgetUsage) == 0 &&
		!s.UDPProbeOK && s.UDPProbeAt.IsZero() &&
		!s.DNSPoisoned &&
		s.LastWinningRendezvousChannel == "" &&
		s.LastUsedMasqueSubmode == "" &&
		len(s.RouteMemory) == 0 && s.RouteMemorySeq == 0 &&
		len(s.CoverNamesShown) == 0 &&
		len(s.SideProbeHours) == 0
}

// MarshalCanonical returns the canonical-JSON encoding (sorted keys
// at every level). The package uses encoding/json with map keys
// already sorted by stdlib; the wrapper exists so future
// non-stdlib serialisers preserve the contract.
func (s Snapshot) MarshalCanonical() ([]byte, error) {
	// encoding/json's map handling sorts keys lexicographically,
	// which is what we want. Round-trip through Marshal to keep
	// the contract explicit.
	return json.Marshal(s)
}

// UnmarshalSnapshot parses a canonical-JSON-encoded Snapshot. Empty
// input returns a zero-value Snapshot, no error.
func UnmarshalSnapshot(b []byte) (Snapshot, error) {
	var s Snapshot
	if len(b) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

// SortedFamilies returns the family keys in deterministic order;
// useful for tests and diagnostics rendering.
func (s Snapshot) SortedFamilies() []string {
	out := make([]string, 0, len(s.RouteFamilyStats))
	for k := range s.RouteFamilyStats {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
