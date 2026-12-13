// relaypack_refresh.go is the caller core/refresh/relaypack.go never
// had: the thing that notices a publisher has rotated, fetches the new
// signed pack, and applies it — over the network, without a courier.
//
// It is the recipient half of Step 8. The publisher half writes a
// signed freshness document to N storage providers; this walks them.
//
// THE SHAPE OF ONE ATTEMPT
//
//	resolve endpoints   mirror set (signed, from the pack or from the
//	                    last verified document) ∪ the legacy scalar,
//	                    de-duplicated by host
//	shuffle             crypto/rand, every attempt, so no host is the
//	                    fleet's "primary" and a censor watching one
//	                    provider sees ~1/N of a publisher's recipients
//	dial once           through refresh.dial() — the SAME path the
//	                    subscription and revocation refreshers use, so
//	                    Wave 1's fail-closed guard applies here by
//	                    construction rather than by remembering to
//	                    check
//	walk                per-URL timeout, bounded total budget; a
//	                    blackholed first host costs one timeout, not
//	                    the attempt
//	verify              signature first, policy after: publisher
//	                    fingerprint, pack id, monotonic sequence,
//	                    signed expiry
//	compare             digest equal → done, no bundle fetch. This is
//	                    the common case and it keeps the request small
//	                    and constant
//	apply               fetch the signed .sbp, re-check it belongs to
//	                    THIS publisher and does not re-home another
//	                    publisher's routes, then hand to the importer's
//	                    atomic swap
//	ladder              every endpoint dead → the update ladder
//	                    (ladder.go) on the direct unscheduled walks.
//	                    The bootstrap-pointer layer that used to sit
//	                    here is retired (wave 1, LAD-3): its hosts were
//	                    placeholders, and asking for them named the app
//	                    to the local resolver.
//
// WHAT AN OBSERVER LEARNS, STATED PLAINLY
//
//   - Correlation. Every device fetching this host+path is a recipient
//     of the same publisher. That is inherent to a shared fixed
//     endpoint. N mirrors in randomised order splits the observation
//     across providers; it does not remove it. What removes it is not
//     polling in the clear — see the tunnel note below.
//   - Timing. The cadence is a fingerprint, and it is the one an
//     observer gets for free. It is owned by core/scheduler
//     (15-minute floor, 6-hour staleness ceiling, 5-minute BASE retry
//     gap) and by the tick pump that drives it. Two properties matter
//     and neither was there before this wave: every due time carries a
//     per-device random offset drawn from crypto/rand and persisted
//     beside the stamps, so devices holding the same pack do not share
//     a lattice; and the retry gap DOUBLES per consecutive failure up
//     to the staleness ceiling, so a device whose mirrors are all
//     blocked gets quieter instead of settling into a fixed-period
//     beacon from its real address — which is what a flat 5-minute
//     retry made it, in exactly the situation this file exists for.
//   - Size. The document is padded publisher-side to a fixed bucket, so
//     an observer cannot read "the object changed size today" as "a
//     rotation is in flight" and time an IP block to it. We cap reads
//     at 64 KB, which is above the bucket and below anything that could
//     be used to make us buffer.
//
// AND THE INTERACTION WITH WAVE 1's FAIL-CLOSED GUARD, precisely:
//
//   - Route ACTIVE + tunnel dialer installed → the poll rides the
//     tunnel; ViaTunnel is true and the audit row says so.
//   - Route ACTIVE + no tunnel dialer (today's Android without the
//     inlet) → refresh.ErrTunnelRequired. The fetch does NOT happen.
//     We record a failure stamp so the retry backoff applies and the
//     device does not re-attempt every tick, and we do NOT fall
//     through to the pointer layer, because that would be a direct
//     dial wearing a different name.
//   - No route active → a direct fetch is permitted. This is also the
//     case freshness exists for: the relay is burned, so the recipient
//     is fetching the recovery document in the clear, from its real
//     address, at the moment its traffic is most interesting. Every
//     mitigation available lives in that window — mirrors on
//     high-traffic shared providers, randomised order, constant object
//     size — and none of them makes the fetch invisible. The guard is
//     not weakened here to make the feature work.

package refresh

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/bundle-go/publisher"
	"daal/core/bootstrap"
	"daal/core/internal/selection"
	"daal/core/routestore"
	"daal/core/trust"
)

// RelayPackStore is the routestore subset the RelayPack refresher
// uses. Interface, not the concrete store, so tests do not need
// sqlite and so the ABI can inject an adapter.
type RelayPackStore interface {
	AuditWriter
	GetSecret(key string) ([]byte, error)
	PutSecret(key string, value []byte) error
	ListRoutes() ([]routestore.RouteRow, error)
}

// Audit kind for every row this file writes.
const auditKindFreshness = "freshness"

// Outcome strings. They are the only observability this path has on a
// device with no logs, so they are specific: "it failed" is not a
// diagnosis, and the difference between "every mirror is blocked" and
// "the publisher's document expired" is the difference between a
// censorship event and a publisher who stopped publishing.
const (
	OutcomeFreshnessOK          = "ok"
	OutcomeFreshnessUnchanged   = "ok_unchanged"
	OutcomeFreshnessNoEndpoints = "freshness_no_endpoints"
	OutcomeFreshnessRateLimited = "skipped_rate_limited"
	OutcomeFreshnessTunnel      = "tunnel_required"
	OutcomeFreshnessUnreachable = "freshness_unreachable"
	OutcomeFreshnessRejected    = "freshness_rejected"
	// OutcomeFreshnessClock: a document the publisher signed was refused
	// only for where the phone's clock stands (phoneClockSuspect: its
	// sub-key certificate is outside its window here, or it is dated too
	// far ahead). Nothing was applied; the person's remedy is the phone's
	// date, not a new file (CLOCK-REASON).
	OutcomeFreshnessClock        = "freshness_clock"
	OutcomeFreshnessBundleFetch  = "bundle_unreachable"
	OutcomeFreshnessBundleReject = "bundle_rejected"
	OutcomeFreshnessRebind       = "route_publisher_rebind"
	OutcomeFreshnessAmbiguous    = "relaypack_ambiguous"
	// OutcomeFreshnessRecovery is no longer written: the bootstrap-pointer
	// layer is retired. Kept so audit rows of older builds still have a name.
	OutcomeFreshnessRecovery     = "pointer_recovery"
	OutcomeFreshnessImportFailed = "import_failed"
	// OutcomeFreshnessCancelled: an unscheduled walk (relaypack_recover.go)
	// whose caller's context was cancelled under it — a disconnect, a
	// route picked by hand, a newer pass, Shutdown. Nothing about the
	// mirrors was learned, and it is never recorded as "unreachable".
	OutcomeFreshnessCancelled = "cancelled"
)

// Defaults for the walk. PerURL is short because a blocked host in
// Iran fails by timeout, not by RST, and the whole point of N mirrors
// is that the first one being a black hole costs one slot rather than
// the attempt. Total bounds the worst case so a scheduler tick cannot
// be occupied indefinitely by one pack.
const (
	defaultPerURLTimeout    = 8 * time.Second
	defaultTotalBudget      = 30 * time.Second
	defaultBundleTimeout    = 25 * time.Second
	maxFreshnessDocBytes    = 64 * 1024
	maxFreshnessBundleBytes = 8 << 20
)

// RelayPackRefresher polls freshness endpoints and applies the packs
// they point at. It holds no goroutines; the scheduler drives it.
type RelayPackRefresher struct {
	Store   RelayPackStore
	Adapter importer.State
	Dialer  DialerFn
	Fetch   FetchFn
	Now     func() time.Time
	Mode    string // "" / "normal" / "lifeline" / "bulk" / "lifeline-strict"

	// Policy is the FRP-8 trigger policy. The scheduler already gates
	// on it; we re-check here so a host that drives Refresh directly
	// (a UI button, a soak rig, a future ABI verb) cannot bypass the
	// floor and turn the endpoint into a per-tap beacon.
	Policy selection.FreshnessPolicy

	PerURLTimeout time.Duration
	TotalBudget   time.Duration

	// DirectDialer is the dialer the failure-triggered and on-demand
	// kinds use when NO route is active (relaypack_recover.go). nil
	// means bootstrap's plain direct dialer. It is consulted only after
	// TunnelRequired() has said false, and what it returns is wrapped so
	// that a dial attempted after a route came up is refused.
	DirectDialer DialerFn

	// FailureFloor / OnDemandFloor rate-limit the two unscheduled kinds
	// (relaypack_recover.go); zero means the defaults there.
	FailureFloor  time.Duration
	OnDemandFloor time.Duration

	// TunnelHealthy reports whether the route the tunnel dialer rides is
	// carrying (the engine's connection check has not failed it). nil
	// means "assume it is". A scheduled poll whose dialer is the tunnel's
	// and whose tunnel is NOT healthy is treated like one the guard
	// refused: stamped, not escalated, no pointer recovery — a walk
	// through a dead tunnel says nothing about the mirrors (blackout plan
	// C0, review M3).
	TunnelHealthy func() bool

	// The Google update channel (frontmirror.go). FrontFetch replaces
	// the front fetcher (tests); StandbyKeys receives the standby key
	// a verified container carries (nil: such keys are dropped);
	// GoogleJitter replaces the random wait before the first Google
	// connection (it is given the bound and returns a wait below it);
	// MaxGoogleJitter lowers MaxGoogleJitter.
	FrontFetch      FrontFetchFn
	StandbyKeys     StandbyKeySink
	GoogleJitter    func(max time.Duration) time.Duration
	MaxGoogleJitter time.Duration

	// The update ladder (ladder.go), walked after the mirrors by the
	// direct unscheduled walks only. LadderCarriers replaces the
	// registry (tests; nil: RegisteredCarriers()); LadderBudget the
	// 120 s; LadderGap the 2–10 s wait before each host. Resolver gives
	// the resolver the network handed the phone ("host:port", "" when
	// unknown) for the DNS carrier. NetworkKey gives the (already
	// hashed) network id for the person's button, whose entry point has
	// none; nil means "unknown network", one strike bucket of its own.
	LadderCarriers []Carrier
	LadderBudget   time.Duration
	LadderGap      func() time.Duration
	Resolver       func() string
	NetworkKey     func() string
}

// RelayPackTarget is one refreshable pack.
type RelayPackTarget struct {
	RelayPackID string
	// PublisherID is the pinned publisher fingerprint hex. Every
	// route of the pack must agree on it; if they do not, the pack is
	// ambiguous and is refused rather than guessed.
	PublisherID string
	Endpoints   []string
	// Providers is the number of DISTINCT hosts in Endpoints. One is
	// a real weakness and the UI must be able to say so.
	Providers int
}

// RelayPackResult summarises one refresh attempt.
type RelayPackResult struct {
	RelayPackID    string `json:"relay_pack_id"`
	Outcome        string `json:"outcome"`
	ViaTunnel      bool   `json:"via_tunnel"`
	BytesIn        int64  `json:"bytes_in"`
	EndpointsTried int    `json:"endpoints_tried"`
	Providers      int    `json:"providers"`
	Changed        bool   `json:"changed"`
	Applied        bool   `json:"applied"`
	Verdict        string `json:"verdict_kind,omitempty"`
	// Recovered is kept for the shape of the engine's answer. The
	// bootstrap-pointer layer it reported on is retired, so it is always
	// false.
	Recovered bool `json:"pointer_recovery_attempted"`
	// Kind: "scheduled", "user", "failure", "on_demand" or "drill" (which entry
	// point ran this attempt; relaypack_recover.go). Additive.
	Kind string `json:"kind,omitempty"`
	// RetryAfterS: for a rate-limited unscheduled attempt, how many
	// seconds until this pack may be tried that way again. 0 otherwise.
	RetryAfterS int `json:"retry_after_s,omitempty"`
	// ViaGoogle: the document that verified came from an appsscript
	// mirror through the Google front (frontmirror.go). Additive.
	ViaGoogle bool `json:"via_google,omitempty"`
	// StandbyKeyAccepted: that container carried a standby key and the
	// engine's store accepted it for a held route. Like Applied, it is
	// new information: the caller restarts its pass. Additive.
	StandbyKeyAccepted bool `json:"standby_key_accepted,omitempty"`
	// Ladder: per carrier class the update ladder (ladder.go) reached on
	// this attempt, one coarse word (LadderReached / LadderNothingNew /
	// LadderFailed). Never a host, a name or an address. Additive.
	Ladder map[string]string `json:"ladder,omitempty"`
	// ViaLadder: the document that verified came from a full note of
	// the ladder. Additive.
	ViaLadder bool `json:"via_ladder,omitempty"`
	// Drill: for the drill only (drill.go, RefreshDrill), per class its
	// DrillClass. Not marshalled here: the engine's answer carries it at
	// its top level (core/abi engine_relaypack_refresh).
	Drill map[string]DrillClass `json:"-"`
	// GoogleConns: the walk's connections to Google's front (the Apps
	// Script mirror and the ladder's Google class). Never in an ABI JSON
	// (specs/field-test-v1.md §5.2: the recovery-window upload slot's
	// budget is 2 minus this).
	GoogleConns int `json:"-"`
	// drill: what the ladder saw, for RefreshDrill to finish.
	drill *drillTrace
	// ladderRan: the ladder got past its entry checks, even when it
	// then had nobody to ask (EndpointsTried 0). The engine's floor
	// keeps the stamp of such a walk (RefreshFailureTriggered): it is
	// not a walk that never happened.
	ladderRan bool
}

// freshnessRecord is the persisted per-pack state. Stored in
// secrets_kv (age-encrypted like every other secret) under
// freshnessKey(relayPackID).
//
// HighWaterSequence is the load-bearing field: rollback protection
// held only in memory protects a process, not a device, and the
// device is what an adversary gets to restart.
type freshnessRecord struct {
	V                   int               `json:"v"`
	LastSuccessAt       string            `json:"last_success_at,omitempty"`
	LastFailureAt       string            `json:"last_failure_at,omitempty"`
	LastOutcome         string            `json:"last_outcome,omitempty"`
	CurrentBundleSHA256 string            `json:"current_bundle_sha256,omitempty"`
	HighWaterSequence   uint64            `json:"high_water_sequence,omitempty"`
	Mirrors             []FreshnessMirror `json:"mirrors,omitempty"`
	// HighWaterBundleSHA256 is the pack named by the document that set
	// HighWaterSequence (P6, specs/update-ladder-v2.md §6.1). Written only
	// in the save that raises the mark to a strictly higher sequence
	// (adoptDocument), never at an equal one. It moves with the record on
	// a re-key, like the rest of it. Absent in a record of an older build.
	HighWaterBundleSHA256 string `json:"high_water_bundle_sha256,omitempty"`

	// ConsecutiveFailures drives the escalating retry gap. Reset to
	// zero by a success.
	ConsecutiveFailures int `json:"consecutive_failures,omitempty"`

	// JitterMillis is the persisted random offset added to every due
	// time for this pack, redrawn on every stamped attempt. It lives
	// here rather than being drawn at decision time because the
	// scheduler's projection and the trigger policy are two gates
	// that must produce the same instant, and because the policy is
	// Position B (no randomness, no clocks).
	JitterMillis int64 `json:"jitter_ms,omitempty"`

	// The unscheduled kinds' own bookkeeping (relaypack_recover.go). It
	// is deliberately separate from LastFailureAt / ConsecutiveFailures:
	// a walk the engine makes because the route went dead, or one the
	// person asked for, must not push the SCHEDULED poll further out —
	// that escalation is what left a device hours from its first direct
	// try after it had sat connected-but-dead (blackout plan, C0).
	//
	// OnFailureAt / OnFailureMisses: the last failure-triggered walk of
	// this pack on ANY network, and how many walks in a row found nothing.
	// OnFailureNets: the same per network (hashed tag, at most
	// failureNetsMax, most recent first), so a phone flapping between two
	// networks is held to each network's own escalating floor.
	// OnFailureLog: when each walk that reached the network went out, for
	// the hard ceiling (failureHourCeiling / failureDayCeiling); pruned to
	// the last 24 h.
	OnFailureAt     string            `json:"on_failure_at,omitempty"`
	OnFailureMisses int               `json:"on_failure_misses,omitempty"`
	OnFailureNets   []failureNetStamp `json:"on_failure_nets,omitempty"`
	OnFailureLog    []string          `json:"on_failure_log,omitempty"`
	OnDemandAt      string            `json:"on_demand_at,omitempty"`
	// OnDemandStreak: consecutive presses of the person's button that
	// reached the network and found nothing new (its floor escalates).
	OnDemandStreak int `json:"on_demand_streak,omitempty"`
	// DrillAt: the last drill of this pack (drill.go) that went out.
	DrillAt string `json:"drill_at,omitempty"`
}

// jitterOffset renders the persisted jitter as a Duration.
func (f freshnessRecord) jitterOffset() time.Duration {
	if f.JitterMillis <= 0 {
		return 0
	}
	return time.Duration(f.JitterMillis) * time.Millisecond
}

// drawJitter picks a fresh offset in [0, MaxJitter) using crypto/rand
// — the same source ShuffleEndpoints uses, and for the same reason:
// a predictable schedule is a fingerprint, and math/rand seeded from
// a device clock is predictable to anyone who can observe two fetches.
//
// A failure to read the RNG yields zero, which is the pre-jitter
// behaviour: louder, never earlier than the un-jittered floor, and
// never a crash on a device that is already in trouble.
func drawJitter(maxJitter time.Duration) int64 {
	if maxJitter <= 0 {
		return 0
	}
	max := big.NewInt(maxJitter.Milliseconds())
	if max.Sign() <= 0 {
		return 0
	}
	n, err := rand.Int(rand.Reader, max)
	if err != nil {
		return 0
	}
	return n.Int64()
}

func freshnessKey(relayPackID string) string { return "freshness:" + relayPackID }

func (r *RelayPackRefresher) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now().UTC()
}

func (r *RelayPackRefresher) policy() selection.FreshnessPolicy {
	p := r.Policy
	d := selection.DefaultPolicy()
	if p.MinInterval <= 0 {
		p.MinInterval = d.MinInterval
	}
	if p.MaxStaleness <= 0 {
		p.MaxStaleness = d.MaxStaleness
	}
	if p.RetryBackoff <= 0 {
		p.RetryBackoff = d.RetryBackoff
	}
	if p.MaxJitter <= 0 {
		p.MaxJitter = d.MaxJitter
	}
	return p
}

// dial mirrors Refresher.dial exactly: process-wide override first
// (the host's authoritative view of "are we tunnelled right now"),
// then the per-instance dialer, then the fail-closed default.
//
// Sharing the shape is deliberate. A freshness fetch that reached the
// network by any other route would be a second, unaudited egress path
// with the same leak Wave 1 closed on the first one.
func (r *RelayPackRefresher) dial() (bootstrap.Dialer, bool, error) {
	if g := CurrentGlobalDialer(); g != nil {
		return g()
	}
	if r.Dialer != nil {
		return r.Dialer()
	}
	return directFallback()
}

func (r *RelayPackRefresher) shouldFire(userTriggered bool) bool {
	if r.Mode != "lifeline-strict" {
		return true
	}
	return userTriggered
}

// Targets enumerates every imported RelayPack that has at least one
// usable freshness endpoint. Packs with none are omitted: emitting them
// would make the scheduler claim a capability the pack does not have.
func (r *RelayPackRefresher) Targets() ([]RelayPackTarget, error) {
	all, err := r.targetsAll()
	if err != nil {
		return nil, err
	}
	out := make([]RelayPackTarget, 0, len(all))
	for _, t := range all {
		if len(t.Endpoints) == 0 {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// RecoverTargets enumerates the imported RelayPacks an unscheduled walk
// (the engine's walk after a lost route, the person's update button) can
// do something for: those with at least one freshness endpoint, and those
// with none whose routes hold what the update ladder needs (§6.1: a relay
// with no mirror). refresh() decides the rest for the second kind: the
// ladder runs only on unscheduled walks and never while a route is up.
// The scheduler keeps Targets: its poll never walks a pack with no mirror.
func (r *RelayPackRefresher) RecoverTargets() ([]RelayPackTarget, error) {
	all, err := r.targetsAll()
	if err != nil {
		return nil, err
	}
	out := make([]RelayPackTarget, 0, len(all))
	for _, t := range all {
		if len(t.Endpoints) == 0 && r.loadLadderHeld(t.RelayPackID) == nil {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// targetsAll enumerates every imported RelayPack, endpoints or not.
// Refresh uses it so that "this pack publishes no freshness endpoint"
// is reported as itself rather than as "unknown pack" — one is a
// publisher who has not enabled remote replacement, the other is a bug.
func (r *RelayPackRefresher) targetsAll() ([]RelayPackTarget, error) {
	rows, err := r.Store.ListRoutes()
	if err != nil {
		return nil, err
	}
	type acc struct {
		publishers map[string]bool
		scalar     string
	}
	byPack := map[string]*acc{}
	order := []string{}
	for _, row := range rows {
		// A quarantined row (core/trust owner_repair.go) may name the
		// wrong publisher: it says nothing about whose pack this is.
		if row.RelayPackID == "" || row.NeedsReimport {
			continue
		}
		a := byPack[row.RelayPackID]
		if a == nil {
			a = &acc{publishers: map[string]bool{}}
			byPack[row.RelayPackID] = a
			order = append(order, row.RelayPackID)
		}
		if row.PublisherID != "" {
			a.publishers[row.PublisherID] = true
		}
		if a.scalar == "" {
			a.scalar = row.FreshnessURL
		}
	}
	out := make([]RelayPackTarget, 0, len(order))
	for _, id := range order {
		a := byPack[id]
		t := RelayPackTarget{RelayPackID: id}
		if len(a.publishers) == 1 {
			for p := range a.publishers {
				t.PublisherID = p
			}
		}
		t.Endpoints = r.endpointsFor(id, t.PublisherID, a.scalar)
		t.Providers = DistinctProviders(t.Endpoints)
		out = append(out, t)
	}
	return out, nil
}

// endpointsFor resolves the endpoint list for one pack as the union of
// three sources, deduped by host and truncated at maxFreshnessEndpoints.
//
// THE ORDER IS A TRUST ORDER, AND IT IS THE POINT OF THIS FUNCTION.
// ParseFreshnessEndpoints truncates at the budget, so position decides
// which sources survive a crowded union — NOT which is polled first,
// which is randomised per attempt by ShuffleEndpoints. Most-trusted
// first, therefore:
//
//  1. the manifest scalar. It arrived on the same signature the routes
//     did, so it is the only endpoint that cannot be altered without
//     breaking the whole pack. It must never be crowded out — and it
//     was: an imported set of MaxMirrors entries filled the budget
//     before the scalar was reached, so the one endpoint an attacker
//     could not touch was the one endpoint no device ever polled.
//  2. rec.Mirrors — the set from a document that verified over the
//     network, i.e. the publisher's most recent statement of where to
//     look, authenticated end-to-end.
//  3. the set that arrived inside the pack at import time. It is
//     verified (importedMirrors checks the publisher signature) but it
//     lives in an archive entry that is NOT covered by manifest.sig,
//     so a courier can substitute an older signed one. It is the
//     source with the weakest in-transit story and therefore the one
//     that loses slots first.
//
// Source 3 is still worth having: it is what makes the N-mirror
// contract true on day ONE. rec.Mirrors is only ever written by a
// SUCCESSFUL refresh, so before the first poll a recipient whose
// scalar host is blocked would otherwise have nothing — while the
// other N-1 endpoints sat unread inside the signed file already in
// their hands, in exactly the case they exist for.
func (r *RelayPackRefresher) endpointsFor(relayPackID, publisherID, scalar string) []string {
	rec := r.loadRecord(relayPackID)
	raw := make([]string, 0, len(rec.Mirrors)+MaxMirrors+1)
	raw = append(raw, ParseFreshnessEndpoints(scalar)...)
	for _, m := range rec.Mirrors {
		raw = append(raw, m.URL)
	}
	for _, m := range r.importedMirrors(relayPackID, publisherID) {
		raw = append(raw, m.URL)
	}
	// Re-run the full validation + host de-duplication over the union.
	joined, _ := json.Marshal(raw)
	return ParseFreshnessEndpoints(string(joined))
}

// importedMirrors returns the mirror set that arrived inside the pack
// at import time, verified here and not before.
//
// The bytes were stored raw by core/trust's StoreAdapter because
// `trust/freshness-mirrors.json` is NOT covered by manifest.sig: it can
// be rewritten in transit without breaking the pack, so anything that
// treated it as trusted-on-arrival would let a courier — or whoever
// handed over the file — choose which hosts a recipient polls. That is
// not a route-injection (a fetched pack is still signature-checked
// against the pinned publisher), but it is a beacon: N attacker URLs
// tell the attacker exactly which devices hold this publisher's pack
// and when they wake up.
//
// So the document's own publisher signature is checked against the
// PINNED fingerprint on every read, and the whole set is dropped on any
// failure. Dropped, never partially trusted: ValidateMirrorSet inside
// VerifyMirrorDocument already refuses a set that degraded below
// MinMirrors, and taking "the members that parsed" from a document that
// failed verification would be picking bytes an attacker chose.
//
// A failure here is silent by design — the pack is installed and its
// scalar endpoint still works, so a malformed spare-endpoint list must
// not cost the user their routes. It costs them redundancy, which the
// UI reads off RelayPackTarget.Providers.
func (r *RelayPackRefresher) importedMirrors(relayPackID, publisherID string) []FreshnessMirror {
	if r.Store == nil || relayPackID == "" || publisherID == "" {
		return nil
	}
	raw, err := r.Store.GetSecret(trust.FreshnessMirrorsKey(relayPackID))
	if err != nil || len(raw) == 0 {
		return nil
	}
	pub, err := PublisherKeyForFingerprint(peekPublisherPubHex(raw), publisherID)
	if err != nil {
		return nil
	}
	mirrors, err := VerifyMirrorDocument(raw, pub, relayPackID, r.now())
	if err != nil {
		return nil
	}
	return mirrors
}

// States projects the persisted per-pack stamps for the scheduler's
// planner.
func (r *RelayPackRefresher) States() ([]RelayPackFreshnessState, error) {
	targets, err := r.Targets()
	if err != nil {
		return nil, err
	}
	out := make([]RelayPackFreshnessState, 0, len(targets))
	for _, t := range targets {
		rec := r.loadRecord(t.RelayPackID)
		out = append(out, RelayPackFreshnessState{
			RelayPackID:         t.RelayPackID,
			LastSuccessAt:       parseStamp(rec.LastSuccessAt),
			LastFailureAt:       parseStamp(rec.LastFailureAt),
			ConsecutiveFailures: rec.ConsecutiveFailures,
			JitterOffset:        rec.jitterOffset(),
		})
	}
	return out, nil
}

// RelayPackFreshnessState is the projection the scheduler's Source
// adapter converts into scheduler.RelayPackState. Declared here rather
// than importing the scheduler so the dependency stays one-way.
type RelayPackFreshnessState struct {
	RelayPackID   string
	LastSuccessAt time.Time
	LastFailureAt time.Time
	// ConsecutiveFailures and JitterOffset are carried through
	// verbatim so the planner computes the same due instant the
	// trigger policy will accept. Re-deriving either on the
	// scheduler side would put the two gates on different lattices.
	ConsecutiveFailures int
	JitterOffset        time.Duration
}

// Refresh is the scheduler-driven entry point.
func (r *RelayPackRefresher) Refresh(ctx context.Context, relayPackID string) (RelayPackResult, error) {
	unlock, ok := lockPack(relayPackID)
	if !ok {
		return packBusy(relayPackID, kindScheduled), nil
	}
	defer unlock()
	return r.refresh(ctx, relayPackID, kindScheduled, "")
}

// RefreshUser is the user-triggered variant; bypasses the
// lifeline-strict gate, exactly as the subscription path does.
func (r *RelayPackRefresher) RefreshUser(ctx context.Context, relayPackID string) (RelayPackResult, error) {
	unlock, ok := lockPack(relayPackID)
	if !ok {
		return packBusy(relayPackID, kindUser), nil
	}
	defer unlock()
	return r.refresh(ctx, relayPackID, kindUser, "")
}

// networkKey is the (hashed) network the walk runs on, for the ladder's
// strikes; "" when the entry point does not know it.
func (r *RelayPackRefresher) refresh(ctx context.Context, relayPackID string, kind refreshKind, networkKey string) (RelayPackResult, error) {
	start := time.Now()
	res, err := r.refreshWalk(ctx, relayPackID, kind, networkKey)
	// The walk's end, for the field-test recorder (ladder.go
	// SetLadderObserver): closed words and counts only.
	observeLadder(LadderEvent{At: r.now(), RelayPackID: relayPackID, Kind: res.Kind, ViaTunnel: res.ViaTunnel,
		Elapsed: time.Since(start), Classes: res.Ladder, GoogleConns: res.GoogleConns,
		Applied: res.Applied, Standby: res.StandbyKeyAccepted, End: true})
	return res, err
}

func (r *RelayPackRefresher) refreshWalk(ctx context.Context, relayPackID string, kind refreshKind, networkKey string) (RelayPackResult, error) {
	now := r.now()
	res := RelayPackResult{RelayPackID: relayPackID, Kind: kind.String()}
	if r.Store == nil {
		return res, errors.New("relaypack refresh: nil store")
	}

	// lifeline-strict means "nothing unless I ask": the person's own
	// kinds (user, on_demand) pass; the scheduled poll and the engine's
	// failure-triggered walk do not.
	if !r.shouldFire(kind == kindUser || kind == kindOnDemand || kind == kindDrill) {
		res.Outcome = SkippedLifelineStrict
		recordAudit(r.Store, auditKindFreshness, relayPackID, SkippedLifelineStrict, 0, false, now)
		return res, nil
	}

	target, err := r.target(relayPackID)
	if err != nil {
		res.Outcome = OutcomeFreshnessAmbiguous
		r.failed(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, false, now)
		return res, err
	}
	res.Providers = target.Providers
	noEndpoints := func() (RelayPackResult, error) {
		res.Outcome = OutcomeFreshnessNoEndpoints
		r.failed(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, false, now)
		return res, nil
	}
	// tunnelRefused: the person's button while a route is up, for a pack
	// whose only walk is one that never rides a tunnel (the ladder, or a
	// Google mirror alone). Nothing is dialled and nothing is asked while
	// the route is up; the file is looked at when the route stops
	// carrying (the engine's walk) or when the person presses while not
	// connected. The answer is not "your file has no way to get a new
	// address", which would be false.
	tunnelRefused := func() (RelayPackResult, error) {
		res.Outcome = OutcomeFreshnessTunnel
		r.refused(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, false, now)
		return res, ErrTunnelRequired
	}
	// ladderOnly: the pack names no mirror (a relay under the two-mirror
	// floor signs its pack with none) but its routes hold what the update
	// ladder needs. On the direct unscheduled walks the ladder is then the
	// whole walk. Every other case returns early with nothing dialled:
	// no_endpoints, or tunnel_required for the person's button while a
	// route is up. An older file (no ladder held) behaves exactly as
	// before.
	ladderOnly := false
	if kind == kindDrill {
		// The drill (drill.go) skips the mirrors: the ladder is the whole
		// walk. RefreshDrill has checked both conditions already.
		if RouteActive() || r.loadLadderHeld(relayPackID) == nil {
			return noEndpoints()
		}
		ladderOnly = true
	} else if len(target.Endpoints) == 0 {
		if !kind.unscheduled() || r.loadLadderHeld(relayPackID) == nil {
			return noEndpoints()
		}
		if RouteActive() {
			if kind == kindOnDemand {
				return tunnelRefused()
			}
			return noEndpoints()
		}
		ladderOnly = true
	}

	rec := r.loadRecord(relayPackID)
	st := selection.FreshnessState{
		LastSuccessAt:       parseStamp(rec.LastSuccessAt),
		LastFailureAt:       parseStamp(rec.LastFailureAt),
		ConsecutiveFailures: rec.ConsecutiveFailures,
		JitterOffset:        rec.jitterOffset(),
	}
	if kind == kindScheduled && !selection.ShouldAttemptRefresh(r.policy(), st, now) {
		// No network, no audit row: a suppressed attempt is not an
		// event, and writing one per tick would itself be a cadence
		// record on disk.
		res.Outcome = OutcomeFreshnessRateLimited
		return res, nil
	}

	dialer, viaTunnel, err := r.dialFor(kind)
	if err == nil && viaTunnel && r.TunnelHealthy != nil && !r.TunnelHealthy() {
		// The tunnel this would ride has stopped carrying. A walk through
		// it reaches nothing and would only escalate the back-off (and
		// try the pointer layer) for a failure of the RELAY: the same
		// bookkeeping as the guard's refusal below.
		dialer, err = nil, ErrTunnelRequired
	}
	if ladderOnly && (err != nil || !ladderAllowed(kind, viaTunnel)) {
		// Nothing to walk but the ladder, and this walk may not run it:
		// nothing dialled. The button stopped by a route that came up
		// (the tunnel dialer, or the guard) says so; every other case
		// keeps the old answer.
		if kind == kindOnDemand && (viaTunnel || errors.Is(err, ErrTunnelRequired)) {
			return tunnelRefused()
		}
		return noEndpoints()
	}
	if err != nil {
		// Wave 1's guard. This is NOT "unreachable" and must never be
		// retried as a direct dial, so we stamp the attempt (the base
		// retry gap applies) and stop — no pointer recovery either,
		// since that would egress from the same address by another name.
		//
		// The stamp does NOT escalate the backoff: nothing reached the
		// network, so nothing was learned about the mirrors, and
		// doubling the gap on every refused tick of a connected-but-dead
		// route is what put the first DIRECT try up to six hours after
		// the person finally disconnected (blackout plan, C0).
		res.Outcome = OutcomeFreshnessTunnel
		r.refused(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, false, now)
		return res, err
	}
	res.ViaTunnel = viaTunnel

	allowGoogle := googleAllowed(kind, viaTunnel)
	if order, _ := orderForWalk(target.Endpoints, allowGoogle); len(order) == 0 && !ladderOnly {
		// Every endpoint is a Google mirror and this walk may not
		// reach it (frontmirror.go). Nothing goes out, so nothing is
		// learned and nothing escalates: stamped like a refusal.
		if kind == kindOnDemand && viaTunnel {
			// The person's button while a route is up: the file does
			// have a way to a new address (with the route off), so
			// "no way" would be false.
			return tunnelRefused()
		}
		res.Outcome = OutcomeFreshnessNoEndpoints
		r.refused(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, viaTunnel, now)
		return res, nil
	}

	var w walkResult
	if ladderOnly {
		// No mirror to walk: the ladder below is the whole walk.
		err = errLadderOnly
	} else {
		w, err = r.walkEndpoints(ctx, target, rec, dialer, now, allowGoogle)
	}
	res.GoogleConns = w.googleConns
	// The update ladder (ladder.go): rungs 1 → 2 → 4 → 3 after today's
	// mirrors found nothing that verified, on the direct unscheduled
	// walks only. With an older file (no update secret or no carriers
	// member) it does nothing.
	ladderKey := false
	if err != nil && ladderAllowed(kind, viaTunnel) && ctx.Err() == nil {
		mode := ladderByEngine
		switch kind {
		case kindOnDemand:
			mode = ladderByPerson
		case kindDrill:
			mode = ladderDrill
		}
		lr := r.runLadder(ctx, target, rec, dialer, now, networkKey, w.googleConns, mode)
		res.GoogleConns = lr.googleConns
		res.Ladder = lr.classes
		res.drill = lr.drill
		res.ladderRan = lr.ran
		if ladderOnly && kind != kindDrill && lr.walk.doc == nil {
			// The only walk was the ladder: when it found nothing, a
			// note that failed verification is the answer (rejected, or
			// the clock), as a mirror's document would be. The drill keeps its own
			// per-class words (drill.go) and its answer of today.
			if lr.rejected != nil {
				err = lr.rejected
			}
		}
		r.recordLadder(relayPackID, lr.classes, now)
		ladderKey = lr.standbyAccepted
		tried := w.tried + lr.tried
		if lr.walk.doc != nil {
			w, err = lr.walk, nil
		}
		w.tried = tried
		if err != nil && ladderKey {
			// No document, but a micro note's standby key that the
			// engine's store kept: a new address for a held route.
			res.EndpointsTried = w.tried
			res.StandbyKeyAccepted = true
			res.Outcome = OutcomeFreshnessStandbyKey
			kept := r.loadRecord(relayPackID)
			kept.LastOutcome = res.Outcome
			r.saveRecord(relayPackID, kept)
			recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, 0, viaTunnel, now)
			return res, nil
		}
	}
	doc, docBytes := w.doc, w.raw
	res.EndpointsTried = w.tried
	res.ViaGoogle = w.container != nil && !w.viaLadder
	res.ViaLadder = w.viaLadder
	res.BytesIn += int64(len(docBytes))
	if err != nil && ladderOnly && ctx.Err() == nil && w.tried == 0 {
		// The ladder asked nobody (every class held by its strikes, no
		// carrier usable, or a route came up before the first): the
		// same answer as a pack with no mirror always gave. A ladder
		// that asked something and found nothing goes on to the common
		// answer below, as the drill always did (L5): unreachable,
		// rejected for a note that failed verification, or cancelled.
		// Never "unchanged": only a verified document says that.
		return noEndpoints()
	}
	if err != nil {
		// The mirror walk and the ladder walk answer alike
		// (REJECTED-SPLIT): rejected only for a document the file's
		// publisher did not sign, the clock for one refused only for the
		// phone's date; a genuine document that is stale, rolled back, for
		// another pack or too long-lived is unreachable, whose sentence
		// names the remedy (a new file).
		outcome := OutcomeFreshnessUnreachable
		switch {
		case phoneClockSuspect(err):
			outcome = OutcomeFreshnessClock
		case notGenuine(err):
			outcome = OutcomeFreshnessRejected
		case isVerificationError(err):
			// Genuine but not usable: unreachable, never "cancelled".
		case kind.unscheduled() && errors.Is(ctx.Err(), context.Canceled):
			outcome = OutcomeFreshnessCancelled
		}
		res.Outcome = outcome
		r.failed(kind, relayPackID, now, outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, outcome, res.BytesIn, viaTunnel, now)
		// Every endpoint is gone and the ladder (where allowed) found
		// nothing. There is no layer beneath: the bootstrap-pointer
		// fallback that used to run here is retired (LAD-3, W3-1). Its
		// hosts were placeholders, and the lookup alone named the app
		// to whoever watches the phone's resolver.
		return res, err
	}

	res.Changed = !equalHex(doc.CurrentBundleSHA256, rec.CurrentBundleSHA256)
	// A container that carried the very pack the verified document
	// names saves the second fetch (C3 for this channel). It goes
	// through applyBundle exactly as a downloaded one would.
	body := inlinePackFor(w.container, doc)
	if res.Changed && body == nil && doc.IsNotesOnly() {
		// P4 and P5 (specs/update-ladder-v2.md §6.1). The walk lets no
		// such document through (usableDocument), so this is the second
		// lock on the same door: a notes-only document that brings no
		// pack is not a result. Nothing is dialled and nothing is
		// stored, above all not the high-water mark, which would make
		// the note that does carry the pack a rollback.
		res.Outcome = OutcomeFreshnessUnreachable
		r.failed(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, res.BytesIn, viaTunnel, now)
		return res, errChannelEmpty
	}
	// Adopt the advertised mirror set and advance the high-water mark
	// even on the unchanged path: both came out of a document that
	// verified, and adopting the endpoint rotation is the point of
	// polling at all when nothing else moved.
	r.adoptDocument(relayPackID, &rec, doc)
	// Persist the adopted state BEFORE the bundle fetch. If that fetch
	// fails we go down the markFailure path, which re-reads the record
	// from disk — so without this write the high-water sequence we
	// just learned would be discarded, and the replay it forbids would
	// become acceptable again on the next attempt.
	r.saveRecord(relayPackID, rec)

	if !res.Changed {
		res.Outcome = OutcomeFreshnessUnchanged
		res.StandbyKeyAccepted = r.offerStandbyKey(relayPackID, w.container) || ladderKey
		r.markSuccess(relayPackID, rec, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, res.BytesIn, viaTunnel, now)
		return res, nil
	}

	if body == nil {
		body, err = r.fetchBundle(ctx, doc.CurrentSignedURL, dialer)
		res.BytesIn += int64(len(body))
	}
	if err != nil {
		res.Outcome = OutcomeFreshnessBundleFetch
		if kind.unscheduled() && errors.Is(ctx.Err(), context.Canceled) {
			res.Outcome = OutcomeFreshnessCancelled
		}
		r.failed(kind, relayPackID, now, res.Outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, res.Outcome, res.BytesIn, viaTunnel, now)
		return res, err
	}

	// FIRST-READ (specs/update-ladder-v2.md §6.10 question 12, answer
	// 12): a phone that imported a person's file has never applied a
	// pack, so the first document it reads looks "changed" even when it
	// names the very pack that file was made from. The file's own bytes
	// are never the pack's (the credentials are written in), so nothing
	// from it may seed the comparison. Instead the pack is applied as any
	// other, and what the phone holds is compared before and after: when
	// the pack brought nothing the routes did not already hold, the
	// answer is "no change", not "a newer file came".
	before := r.heldSnapshot(target.PublisherID)
	verdict, appliedPackID, applyErr := r.applyBundle(target, doc, body, now)
	res.Verdict = verdictKindString(verdict.Kind)
	if applyErr != nil {
		outcome := OutcomeFreshnessBundleReject
		switch {
		case errors.Is(applyErr, ErrFreshnessPublisher):
			outcome = OutcomeFreshnessRejected
		case errors.Is(applyErr, errRoutePublisherRebind):
			outcome = OutcomeFreshnessRebind
		case verdict.Kind == importer.VerdictRejected && verdict.Reason == "":
			outcome = OutcomeFreshnessImportFailed
		}
		res.Outcome = outcome
		r.failed(kind, relayPackID, now, outcome)
		recordAudit(r.Store, auditKindFreshness, relayPackID, outcome, res.BytesIn, viaTunnel, now)
		return res, applyErr
	}

	res.Applied = true
	res.Outcome = OutcomeFreshnessOK
	// Written only from the SHA-256 of pack bytes that passed applyBundle
	// (the importer checked that hash against the bytes): never from the
	// imported file or any member outside the signed manifest.
	rec.CurrentBundleSHA256 = doc.CurrentBundleSHA256
	if before != nil && before.equal(r.heldSnapshot(target.PublisherID)) {
		res.Applied = false
		res.Changed = false
		res.Outcome = OutcomeFreshnessUnchanged
	}

	// RE-KEY. The applied pack may carry a DIFFERENT relay_pack_id
	// than the one we polled under — that is the normal case for every
	// rung of the ladder that changes an attribute the id is derived
	// from (L3 address, L4 region, L5 provider, L6 families, L1/L2
	// server). The importer has just rewritten the route rows with the
	// new id, so the next Targets() enumeration will ask for the pack
	// under its new name and find no persisted state there: high-water
	// sequence back to zero, mirrors forgotten. Zero high-water is a
	// one-document replay window handed to whoever is watching, and
	// forgotten mirrors is losing the endpoint diversity right after
	// the event that needed it. So the record moves with the pack.
	//
	// Keyed writes only; nothing is deleted. The old key becomes
	// unreachable (no route row names it, so it is never a target
	// again) and the secrets store has no delete primitive on this
	// interface. A stale blob is cheaper than a delete that half-runs.
	packID := relayPackID
	if appliedPackID != "" && appliedPackID != relayPackID {
		packID = appliedPackID
		res.RelayPackID = appliedPackID
	}
	// The applied pack may itself carry a newer signed mirror set;
	// adopting it here is what lets a publisher move providers in the
	// same rotation that moves the relay. Verified against the pack's
	// OWN id, which is why this runs after packID is resolved.
	if mirrors, ok := r.mirrorsFromBundle(body, packID, target.PublisherID, now); ok {
		rec.Mirrors = mirrors
	}
	r.markSuccess(packID, rec, now, res.Outcome)
	// The standby key after the pack: it is checked against the
	// commitments of the routes as they are NOW.
	res.StandbyKeyAccepted = r.offerStandbyKey(packID, w.container) || ladderKey
	recordAudit(r.Store, auditKindFreshness, packID, res.Outcome, res.BytesIn, viaTunnel, now)
	return res, nil
}

// target resolves one pack and refuses ambiguity rather than guessing.
func (r *RelayPackRefresher) target(relayPackID string) (RelayPackTarget, error) {
	targets, err := r.targetsAll()
	if err != nil {
		return RelayPackTarget{}, err
	}
	for _, t := range targets {
		if t.RelayPackID != relayPackID {
			continue
		}
		if t.PublisherID == "" {
			// Either no publisher, or two publishers claiming one
			// pack id. Both are states in which "whose document
			// governs this pack" has no answer, and inventing one is
			// how a fetched pack silently changes ownership.
			return t, fmt.Errorf("relaypack %s: no single pinned publisher", relayPackID)
		}
		return t, nil
	}
	return RelayPackTarget{}, fmt.Errorf("relaypack %s: not found or has no freshness endpoint", relayPackID)
}

// walkResult is what walkEndpoints found.
type walkResult struct {
	doc   *FreshnessDocument
	raw   []byte
	tried int
	// container is set when doc came out of a daal-refresh-v2
	// container (an appsscript mirror, or a full note of the ladder);
	// its other parts are usable only because doc verified.
	container *refreshContainer
	// viaLadder: the container was a full note of the ladder.
	viaLadder bool
	// googleConns: connections the walk made to Google's front (the
	// Apps Script mirror); the ladder keeps the walk's total to two.
	googleConns int
}

// walkEndpoints tries the endpoints under a total budget — the ordinary
// mirrors in randomised order, then, when allowGoogle, the Google
// mirror through the front (frontmirror.go) — returning the first
// document that verifies.
func (r *RelayPackRefresher) walkEndpoints(ctx context.Context, t RelayPackTarget,
	rec freshnessRecord, dialer bootstrap.Dialer, now time.Time, allowGoogle bool) (walkResult, error) {

	perURL := r.PerURLTimeout
	if perURL <= 0 {
		perURL = defaultPerURLTimeout
	}
	budget := r.TotalBudget
	if budget <= 0 {
		budget = defaultTotalBudget
	}
	fetch := r.Fetch
	if fetch == nil {
		fetch = bootstrap.FetchRaw
	}

	walkCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var lastErr error
	var w walkResult
	order, _ := orderForWalk(t.Endpoints, allowGoogle)
	for _, ep := range order {
		google := IsAppsScriptMirrorURL(ep)
		if google {
			// The Google mirror has its own time (fetchGoogleMirror);
			// only the caller ending the walk stops it.
			if ctx.Err() != nil {
				break
			}
		} else if walkCtx.Err() != nil {
			continue
		}
		w.tried++
		var (
			raw []byte
			c   *refreshContainer
			err error
		)
		if google {
			c, err = r.fetchGoogleMirror(ctx, walkCtx, ep, dialer, perURL, &w.googleConns)
			if c != nil {
				raw = c.freshness
			}
		} else {
			epCtx, epCancel := context.WithTimeout(walkCtx, perURL)
			raw, err = fetch(epCtx, ep, dialer, perURL)
			epCancel()
			if err == nil && len(raw) > maxFreshnessDocBytes {
				raw = raw[:maxFreshnessDocBytes]
			}
		}
		if err != nil {
			lastErr = err
			continue
		}
		w.raw = raw
		doc, err := r.verifyWalkDocument(raw, t, rec, now, MirrorDocumentMaxLife)
		if err != nil {
			lastErr = err
			continue
		}
		if !usableDocument(doc, c, rec) {
			// P3: a notes-only document with no pack for this phone. The
			// source holds nothing for us, exactly like an empty channel:
			// not a refusal, and nothing from it is kept.
			lastErr = errChannelEmpty
			continue
		}
		w.doc, w.container = doc, c
		return w, nil
	}
	if lastErr == nil {
		lastErr = errors.New("freshness: no endpoint produced a document")
	}
	return w, lastErr
}

// verifyWalkDocument is the one verification every fetched document
// gets, whichever mirror it came from: the publisher key bound to the
// pinned fingerprint, then the signature chain, pack id / supersedes,
// sequence high-water mark, life by source and expiry. maxLife is the
// limit of the source (§6.3): MirrorDocumentMaxLife from a mirror or the
// Google channel, NoteDocumentMaxLife from a full note.
func (r *RelayPackRefresher) verifyWalkDocument(raw []byte, t RelayPackTarget,
	rec freshnessRecord, now time.Time, maxLife time.Duration) (*FreshnessDocument, error) {

	pub, err := PublisherKeyForFingerprint(peekPublisherPubHex(raw), t.PublisherID)
	if err != nil {
		// A document that is not this publisher's is either a
		// mis-pointed URL or a substitution. Either way the next
		// mirror is worth trying.
		return nil, err
	}
	return VerifyFreshnessDocument(raw, FreshnessVerifyOpts{
		PublisherRootPub:  pub,
		Now:               now,
		ExpectRelayPackID: t.RelayPackID,
		MinSequence:       rec.HighWaterSequence,
		// Feeds the equal-sequence rule: a document AT the
		// high-water mark is only acceptable while it names the
		// bundle we are already running, or the one that mark was
		// set with (P6).
		CurrentBundleSHA256:   rec.CurrentBundleSHA256,
		HighWaterBundleSHA256: rec.HighWaterBundleSHA256,
		MaxLife:               maxLife,
	})
}

// usableDocument is P2 of specs/update-ladder-v2.md §6.1. A document that
// names an address is always usable (the pack can be fetched). A
// notes-only document is usable only when (a) it names the pack the phone
// already runs, or (b) the container it came in carries a pack whose
// SHA-256 is the one it names. rec.CurrentBundleSHA256 is written only
// from applied pack bytes, so nothing from an imported file feeds (a).
func usableDocument(doc *FreshnessDocument, c *refreshContainer, rec freshnessRecord) bool {
	if doc == nil {
		return false
	}
	if !doc.IsNotesOnly() {
		return true
	}
	if rec.CurrentBundleSHA256 != "" && equalHex(doc.CurrentBundleSHA256, rec.CurrentBundleSHA256) {
		return true
	}
	return inlinePackFor(c, doc) != nil
}

// fetchBundle pulls the signed .sbp named by a verified document. It never
// dials for an empty address (P4): a notes-only document's pack comes only
// from its container.
func (r *RelayPackRefresher) fetchBundle(ctx context.Context, url string, dialer bootstrap.Dialer) ([]byte, error) {
	if url == "" {
		return nil, errChannelEmpty
	}
	fetch := r.Fetch
	if fetch == nil {
		fetch = bootstrap.FetchRaw
	}
	timeout := defaultBundleTimeout
	if r.TotalBudget > 0 && r.TotalBudget < timeout {
		timeout = r.TotalBudget
	}
	bCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, err := fetch(bCtx, url, dialer, timeout)
	if err != nil {
		return nil, err
	}
	if len(body) > maxFreshnessBundleBytes {
		return nil, fmt.Errorf("freshness: bundle exceeds %d bytes", maxFreshnessBundleBytes)
	}
	return body, nil
}

// errRoutePublisherRebind is returned when a fetched pack would take
// over a route id currently owned by a different publisher.
var errRoutePublisherRebind = errors.New("freshness: fetched pack would re-home another publisher's route")

// errLadderOnly stands in for the mirror walk's failure on a pack with no
// mirror whose routes hold the ladder's secret and carriers.
var errLadderOnly = errors.New("freshness: no mirror; update ladder only")

// applyBundle is the gate in front of the importer's atomic swap.
//
// The importer already refuses an unpinned publisher on this path
// (ApplyVerifiedRefresh: "a freshness-driven swap MUST NOT introduce a
// new publisher"). That is necessary and not sufficient: a device
// typically has SEVERAL pinned publishers, so "pinned" does not mean
// "the one whose pack we asked to refresh". Two checks close the gap:
//
//  1. the fetched pack must be signed by the pack's OWN publisher —
//     the same fingerprint that signed the freshness document, which
//     is the same fingerprint the routes are pinned to;
//  2. no route id in the fetched pack may currently belong to a
//     DIFFERENT publisher. Without this, publisher B — pinned for its
//     own perfectly good reasons — could mint a pack reusing
//     publisher A's route ids and silently take ownership of A's
//     routes on the next refresh.
//
// It also reports the applied pack's OWN relay_pack_id, which the
// caller needs to re-key its persisted state: after any rung that
// changes an attribute DeriveRelayPackID hashes, the pack that
// arrives is named differently from the one that was polled.
func (r *RelayPackRefresher) applyBundle(t RelayPackTarget, doc *FreshnessDocument,
	body []byte, now time.Time) (importer.Verdict, string, error) {

	parsed, err := bundle.ParseSBP(newByteReaderAt(body), int64(len(body)))
	if err != nil {
		return importer.Verdict{Kind: importer.VerdictRejected, Reason: "bundle_corrupted"}, "", err
	}
	fp := bundle.PublisherFingerprint(parsed.PublisherPub)
	if !equalHex(fp.Hex, t.PublisherID) {
		return importer.Verdict{Kind: importer.VerdictRejected, Reason: "publisher_mismatch"}, "",
			fmt.Errorf("%w: pack is signed by %s, this relay pack belongs to %s",
				ErrFreshnessPublisher, fp.Hex, t.PublisherID)
	}
	appliedPackID := ""
	if parsed.Manifest.RelayPack != nil {
		appliedPackID = parsed.Manifest.RelayPack.RelayPackID
	}
	if res, ok := r.Adapter.(importer.RouteIDResolver); ok {
		// Route ids per publisher (core/trust route_ids.go): the pack's
		// routes are mapped to this publisher's own keys, so a route id
		// another publisher also numbers is not "taken". What the
		// resolver cannot settle — the pack id held by another
		// publisher — is a re-home and refused.
		mids := make([]string, 0, len(parsed.Manifest.Routes))
		for _, route := range parsed.Manifest.Routes {
			mids = append(mids, route.ID)
		}
		if _, err := res.StoredRouteIDs(t.PublisherID, "", appliedPackID, mids); err != nil {
			if errors.Is(err, importer.ErrRouteOwnerConflict) {
				return importer.Verdict{Kind: importer.VerdictRejected, Reason: "route_publisher_rebind"}, "",
					fmt.Errorf("%w: %v", errRoutePublisherRebind, err)
			}
			return importer.Verdict{Kind: importer.VerdictRejected, Reason: "lookup_failed"}, "", err
		}
	} else {
		rows, err := r.Store.ListRoutes()
		if err != nil {
			return importer.Verdict{Kind: importer.VerdictRejected, Reason: "lookup_failed"}, "", err
		}
		owner := map[string]string{}
		for _, row := range rows {
			owner[row.RouteID] = row.PublisherID
		}
		for _, route := range parsed.Manifest.Routes {
			if cur, ok := owner[route.ID]; ok && cur != "" && !equalHex(cur, t.PublisherID) {
				return importer.Verdict{Kind: importer.VerdictRejected, Reason: "route_publisher_rebind"}, "",
					fmt.Errorf("%w: route %s belongs to %s", errRoutePublisherRebind, route.ID, cur)
			}
		}
	}
	verdict, err := ApplyRefresh(body, doc, t.RelayPackID, r.Adapter, publisher.DefaultWordlists(), now)
	if err != nil {
		return verdict, "", err
	}
	return verdict, appliedPackID, nil
}

// mirrorsFromBundle extracts and verifies the signed mirror set from
// an applied pack. A malformed or foreign set is dropped silently —
// the pack is already applied and the previously-known endpoints are
// still valid, so refusing the whole refresh over an unusable mirror
// document would trade a working recovery for a cosmetic one.
func (r *RelayPackRefresher) mirrorsFromBundle(body []byte, relayPackID, publisherID string,
	now time.Time) ([]FreshnessMirror, bool) {

	raw, ok := bootstrap.ArchiveEntry(body, MirrorsArchivePath)
	if !ok {
		return nil, false
	}
	pub, err := PublisherKeyForFingerprint(peekPublisherPubHex(raw), publisherID)
	if err != nil {
		return nil, false
	}
	// relayPackID is the APPLIED pack's own id, not the one we polled
	// under: the entry inside the new pack is bound to the new id, so
	// checking it against the old one would drop every mirror set on
	// exactly the rotations that change the id.
	mirrors, err := VerifyMirrorDocument(raw, pub, relayPackID, now)
	if err != nil {
		return nil, false
	}
	return mirrors, true
}

// adoptDocument folds a verified document's advertised state into the
// persisted record: the high-water sequence (monotonic — it only ever
// rises) and the advertised mirror set (only when it is a valid set:
// at least two providers, or the one exception D-3 allows — a single
// appsscript mirror — so a document can never shrink a recipient down
// to one ordinary endpoint).
//
// The pack the document names is recorded with the mark (P6), only when
// the mark rises: a document at an equal sequence never changes it. An
// empty mirror list (every notes-only document of a relay with no mirror)
// leaves the stored set as it is (§6.11).
func (r *RelayPackRefresher) adoptDocument(relayPackID string, rec *freshnessRecord, doc *FreshnessDocument) {
	if doc.Sequence > rec.HighWaterSequence {
		rec.HighWaterSequence = doc.Sequence
		rec.HighWaterBundleSHA256 = doc.CurrentBundleSHA256
	}
	if len(doc.Mirrors) > 0 {
		if set, err := ValidateMirrorSet(doc.Mirrors); err == nil {
			rec.Mirrors = set
		}
	}
	_ = relayPackID
}

func (r *RelayPackRefresher) loadRecord(relayPackID string) freshnessRecord {
	rec := freshnessRecord{V: 1}
	if r.Store == nil {
		return rec
	}
	body, err := r.Store.GetSecret(freshnessKey(relayPackID))
	if err != nil || len(body) == 0 {
		return rec
	}
	var got freshnessRecord
	if err := json.Unmarshal(body, &got); err != nil {
		// A corrupt record must not resurrect a spent sequence, so we
		// keep the conservative zero value and let the next verified
		// document re-establish the high-water mark. That is a
		// one-document replay window on a device whose secrets store
		// is already damaged.
		return rec
	}
	got.V = 1
	return got
}

func (r *RelayPackRefresher) saveRecord(relayPackID string, rec freshnessRecord) {
	if r.Store == nil {
		return
	}
	rec.V = 1
	body, err := json.Marshal(rec)
	if err != nil {
		return
	}
	_ = r.Store.PutSecret(freshnessKey(relayPackID), body)
}

func (r *RelayPackRefresher) markFailure(relayPackID string, now time.Time, outcome string) {
	rec := r.loadRecord(relayPackID)
	rec.LastFailureAt = now.UTC().Format(time.RFC3339)
	rec.LastOutcome = outcome
	// Escalation state. A device whose mirrors are ALL blocked is
	// the device this whole subsystem exists for, and it is also the
	// device with no tunnel — so every one of its attempts leaves the
	// user's real address, in the clear, aimed at a small set of
	// enumerable hosts. It should get quieter, not stay loud.
	rec.ConsecutiveFailures++
	rec.JitterMillis = drawJitter(r.policy().MaxJitter)
	r.saveRecord(relayPackID, rec)
}

func (r *RelayPackRefresher) markSuccess(relayPackID string, rec freshnessRecord, now time.Time, outcome string) {
	rec.LastSuccessAt = now.UTC().Format(time.RFC3339)
	// Clearing the failure stamp is what lets MinInterval (not
	// RetryBackoff) govern the next attempt after a recovery.
	rec.LastFailureAt = ""
	rec.ConsecutiveFailures = 0
	rec.LastOutcome = outcome
	rec.JitterMillis = drawJitter(r.policy().MaxJitter)
	r.saveRecord(relayPackID, rec)
}

func parseStamp(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// isVerificationError distinguishes "the network ate it" from "the
// bytes were wrong". The two demand different responses from a human:
// the first is a censorship signal, the second is a publisher error or
// an attack, and rendering both as "refresh failed" is how a device
// stops being able to tell the difference.
func isVerificationError(err error) bool {
	return errors.Is(err, ErrFreshnessSignature) ||
		errors.Is(err, ErrFreshnessVersion) ||
		errors.Is(err, ErrFreshnessExpired) ||
		errors.Is(err, ErrFreshnessRollback) ||
		errors.Is(err, ErrFreshnessWrongPack) ||
		errors.Is(err, ErrFreshnessPublisher) ||
		errors.Is(err, ErrFreshnessLifeTooLong) ||
		errors.Is(err, ErrFreshnessFromFuture) ||
		errors.Is(err, ErrFreshnessSubkeyWindow)
}

// newByteReaderAt adapts a byte slice to io.ReaderAt for ParseSBP
// without pulling bytes.Reader's full surface into this file's API.
func newByteReaderAt(b []byte) *byteReaderAt { return &byteReaderAt{b: b} }

type byteReaderAt struct{ b []byte }

func (r *byteReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(r.b)) {
		return 0, errReaderEOF
	}
	n := copy(p, r.b[off:])
	if n < len(p) {
		return n, errReaderEOF
	}
	return n, nil
}

var errReaderEOF = errors.New("EOF")

// heldRoute is what one stored route holds that a pack can change: the
// signed parts only. The profile is left out on purpose: it carries the
// person's credentials, which a pack never brings, and its bytes are
// re-rendered on every merge.
type heldRoute struct {
	relayPackID string
	expiresAt   string
	engineCfg   string
	trustState  string
	endpoint    string
	signedAt    string
	standby     string
}

// heldRoutes is the snapshot heldSnapshot takes, by route id.
type heldRoutes map[string]heldRoute

// heldSnapshot reads what the phone holds for one publisher's routes, for
// the FIRST-READ comparison in refresh(). nil when the store cannot be
// read: the caller then reports what the importer did, as before.
func (r *RelayPackRefresher) heldSnapshot(publisherID string) heldRoutes {
	if r.Store == nil {
		return nil
	}
	rows, err := r.Store.ListRoutes()
	if err != nil {
		return nil
	}
	out := heldRoutes{}
	for _, row := range rows {
		if !equalHex(row.PublisherID, publisherID) {
			continue
		}
		get := func(key string) string {
			b, _ := r.Store.GetSecret(key)
			return string(b)
		}
		out[row.RouteID] = heldRoute{
			relayPackID: row.RelayPackID,
			expiresAt:   row.ExpiresAt,
			engineCfg:   row.FamilySpecificConfigJSON,
			trustState:  row.TrustState,
			endpoint:    get(trust.RouteEndpointKey(row.RouteID)),
			signedAt:    get(trust.RouteEndpointSignedAtKey(row.RouteID)),
			standby:     get(bundle.StandbyStoreKey(row.RouteID)),
		}
	}
	return out
}

// equal: the same routes, each holding the same signed parts.
func (h heldRoutes) equal(o heldRoutes) bool {
	if h == nil || o == nil || len(h) != len(o) {
		return false
	}
	for id, a := range h {
		if b, ok := o[id]; !ok || a != b {
			return false
		}
	}
	return true
}
