package abi

// D-2.1 — display-summary ABI extensions.
//
// These methods produce the cross-platform shapes that the GUI binds
// to (D2FunctionalContract). They never expose engine-internal types;
// they emit small JSON envelopes designed for direct render.
//
// New surface (all return JSON):
//   RouteSummary(routeId)        -> {route_id, relay_pack_id, publisher_name, route_nickname, trust_class, family, family_maturity, in_cooldown, cooldown_until_unix_ms, budget_exhausted, health_pct, proven, ..., manual_only, pasted_by_you, name_from_link}
//   AvailableRoutes()            -> {routes: [...routesummary...]}
//   ThroughputSnapshot()         -> {up_bps, down_bps, window_ms}  (rates are null when unmeasured)
//
// Plus PanicWipe() (no JSON; tears down state and returns error|nil).
//
// MEASURED-vs-UNMEASURED (Wave-1 honesty pass). `in_cooldown`,
// `budget_exhausted` and `health_pct` are JSON `null` when the engine
// has observed nothing about the route, and a real value otherwise.
// They used to be non-nullable, which meant every route on a fresh
// install reported `in_cooldown:false, budget_exhausted:false,
// health_pct:50` — three confident claims backed by nothing, because
// the three routestore columns they read (`last_success_bucket`,
// `consecutive_failures`, `cooldown_until`) had no writer at all. A UI
// cannot distinguish "measured healthy" from "never measured" through a
// non-nullable field, so the field is nullable and the UI renders "not
// measured yet" on null.
//
// AS OF THE SOLIDIFICATION PASS those columns DO have a writer, and
// exactly one: abi.SetRoute calls routestore.RecordSuccess on a connect
// that succeeded and routestore.RecordFailure (with the classified
// category and the FSM's cooldown expiry) on one that did not. So the
// nullability above is no longer decorative — null still means "never
// attempted", and a value now means a connect really happened.
//
// The limit worth knowing before trusting these numbers: they used to
// accrue only to routes that carried the tunnel, so on a fresh install
// one route carried history and every other route none. Since the
// survey (survey.go) a route proved in a side instance beside the
// tunnel gets the same success row a connect writes (RecordSuccess /
// RecordDegraded), so the other routes of the file get a score too. A
// survey FAILURE writes no row here — it is remembered for the network
// only (netmem), never charged like a failed connect.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"daal/core/engine"
	"daal/core/netmem"
	"daal/core/pathmanager"
	"daal/core/refresh"
	"daal/core/routestore"
)

// ---- public functions used by the gomobile + cshared facades --------

// RouteSummaryDisplay is the wire shape (D2FunctionalContract).
//
// The three pointer fields are the measured/unmeasured seam: `null`
// means "the engine has observed nothing", never "observed a zero".
// None of them carries `omitempty` — an absent key and a null key must
// not be distinguishable to the client, and `omitempty` on a *bool
// would hide a legitimate `false`.
type RouteSummaryDisplay struct {
	RouteID     string `json:"route_id"`
	PublisherID string `json:"publisher_id"`
	// RelayPackID: the relay pack (one relay's file) the route came in
	// (routestore RouteRow.RelayPackID). One owner's two relays share a
	// publisher key but never a pack, so the app groups and names ways
	// by this, not by publisher_id (F4). Absent for a route that came
	// in no relay pack (a pasted link, an older import).
	RelayPackID string `json:"relay_pack_id,omitempty"`
	// PublisherName is the file's name: for a relay pack, the relay's own
	// name (the wizard signs each pack with it).
	PublisherName string `json:"publisher_name"`
	RouteNickname string `json:"route_nickname"`
	TrustClass    string `json:"trust_class"`
	Family        string `json:"family"`
	// FamilyMaturity is the routestore taxonomy label:
	// stable | experimental | promotion-candidate | unsupported |
	// unhandled. Carried so the UI can say "this build cannot dial
	// it" (unsupported) rather than guessing from the family string.
	FamilyMaturity string `json:"family_maturity"`
	// InCooldown / BudgetExhausted come from the LIVE pathmanager FSM,
	// which is the only component that records them today. It holds an
	// entry only for routes attempted in this engine session, so nil
	// means "not attempted yet", not "healthy".
	InCooldown          *bool `json:"in_cooldown"`
	CooldownUntilUnixMs int64 `json:"cooldown_until_unix_ms,omitempty"`
	BudgetExhausted     *bool `json:"budget_exhausted"`
	// HealthPct is nil until at least one outcome has been recorded
	// durably. See the measured-vs-unmeasured note at the top of the
	// file: today no writer exists, so this is nil for every route and
	// the UI shows "not measured yet" instead of the old fixed 50%.
	HealthPct *float64 `json:"health_pct"`
	// Proven is true once the route has recorded at least one success
	// (LastSuccessBucket set). It is the coarse form of the same fact
	// HealthPct==nil carries; kept because existing UI binds to it.
	Proven bool `json:"proven"`
	// Measured: how the route has done ON THE NETWORK THE DEVICE IS ON
	// NOW (core/netmem/measure.go) — {grade, setup_ms, samples, carried,
	// failed, last}. Always an object; a route never tried here is
	// {"grade":"unknown",0,0,0,0,0}. grade is "unknown", "good", "ok",
	// "slow" or "failing"; setup_ms the smoothed time from starting the
	// route to its first round trip; last the unix seconds of the HOUR
	// of the latest recorded check. Read from the store; a poll writes
	// nothing.
	Measured netmem.Measured `json:"measured"`
	// CheckedWhenUsed: the engine cannot prove this route beside a
	// running tunnel (its family cannot be side-probed: tor, wireguard,
	// amneziawg, anything detoured — engine.SurveyProbeable),
	// so it is checked only when it is used: the survey (survey.go)
	// never fills its score by itself. Always present; false also when
	// the route's outbound could not be read (nothing is claimed).
	CheckedWhenUsed bool `json:"checked_when_used"`
	// ViaCDN: the route reaches its relay through a CDN (Cloudflare)
	// rather than straight at the relay's address — a `cdn_fronted`
	// websocket-tls route, the one that carries `_cdn_endpoint`
	// (bundle/go/bundle/cdn_endpoint.go). Without it the UI shows a
	// second, indistinguishable "WebSocket TLS". Taken from the route's
	// signed exposure mode (the minter refuses a `_cdn_endpoint` route
	// that is not cdn_fronted, relaypack/client_pack.go), never guessed
	// from the family. Always present; false for every legacy row.
	ViaCDN bool `json:"via_cdn"`
	// ManualOnly: the route is dialled only when the person picks it
	// (routestore RouteRow.ManualOnly: a pasted WireGuard conf); the
	// automatic connect never tries it (refusal chosen_only). The app
	// says "only when you choose it". Always present.
	ManualOnly bool `json:"manual_only"`
	// PastedByYou: the route came from a link or conf pasted on THIS
	// phone (its publisher is the phone's own sharing identity, whose
	// display name is the fixed "My Daal"). The app titles that group
	// with its own words instead of publisher_name. Always present.
	PastedByYou bool `json:"pasted_by_you"`
	// NameFromLink: route_nickname is the name the pasted link gave
	// itself (its #fragment), cleaned (routestore.CleanRouteName), not a
	// piece of the route id. Display only. Always present.
	NameFromLink bool `json:"name_from_link"`
	// BackupRoutes: the backup update routes the route's file holds, from
	// {"gittag","dns"} in that order (core/refresh BackupRoutes): "gittag"
	// when an update secret and the git-tag carrier are held for the
	// file's routes, "dns" when a secret DNS may use, the DNS carrier and
	// a sealed standby are. Absent when the file holds none. Never a
	// repository, a zone or a name. Every route of one file (one relay
	// pack) carries the same list.
	BackupRoutes []string `json:"backup_routes,omitempty"`
	// NeedsNewFile: the route is quarantined (core/trust owner_repair.go:
	// it may hold another relay's credentials) and is refused at connect
	// until its file is imported again (connect refusal
	// "needs_new_file"). Such a row claims nothing healthy: proven,
	// health_pct, in_cooldown, measured and checked_when_used are sent
	// as for a route never tried. Absent when false.
	NeedsNewFile bool `json:"needs_new_file,omitempty"`
}

// routeObservations is everything the engine has actually MEASURED
// about one route. Every field is a pointer on purpose: the whole
// point of this struct is that "not measured" and "measured zero"
// are different answers and must survive the trip to the UI.
type routeObservations struct {
	InCooldown      *bool
	CooldownUntilMs int64
	BudgetExhausted *bool
	HealthPct       *float64
}

// hasDurableOutcome reports whether ANY outcome has ever been written
// to this route's history columns. It is the guard that keeps
// computeHealthPctLastHour from manufacturing a score out of three
// structurally-empty columns.
//
// Today it returns false for every route in every install, because
// nothing writes those columns (routestore.RecordOutcome does not
// exist yet). That is the correct answer and it is why health_pct is
// null everywhere: the moment the Wave-3 outcome hook lands, this
// starts returning true and the number lights up on its own.
func hasDurableOutcome(r routestore.RouteRow) bool {
	return strings.TrimSpace(r.LastSuccessBucket) != "" ||
		strings.TrimSpace(r.LastFailureBucket) != "" ||
		strings.TrimSpace(r.CooldownUntil) != "" ||
		r.ConsecutiveFailures > 0
}

// observeRoute collects the measured facts for one route from the two
// places that can hold them: the live FSM (session-scoped) and the
// routestore's history columns (durable).
func observeRoute(r routestore.RouteRow, live map[string]pathmanager.RouteHealth) routeObservations {
	var out routeObservations

	// Live FSM. `pathmanager` records a route only once it has been
	// attempted (Attempt/Failed/BudgetExhausted), so presence in the
	// map IS the evidence that these two booleans mean something.
	if h, ok := live[r.RouteID]; ok {
		inCooldown := h.InCooldown
		budget := h.BudgetExhausted
		out.InCooldown = &inCooldown
		out.BudgetExhausted = &budget
		if h.InCooldown && !h.CooldownUntil.IsZero() {
			out.CooldownUntilMs = h.CooldownUntil.UTC().UnixMilli()
		}
	}

	// Durable history. Only compute a percentage when at least one
	// column carries evidence; otherwise leave HealthPct nil.
	if hasDurableOutcome(r) {
		// A health PERCENTAGE is a statement about successes. A route
		// with failures and no success has no rate to report: the old
		// code answered "50" there — a cap, not a measurement — and
		// that placeholder is exactly what this pass exists to delete.
		// `Proven` already carries "has it ever worked", and
		// in_cooldown / budget_exhausted carry the failure side, so
		// nothing is hidden by leaving the number nil.
		//
		// This also keeps ONE rule across every surface: healthPct
		// present ⇔ proven. RouteHealthBars.tsx tests `proven` and
		// NetworkPage tests presence; if those two could disagree,
		// the same route would render "50%" on one screen and
		// "not tested yet" on the other.
		if strings.TrimSpace(r.LastSuccessBucket) != "" {
			pct := computeHealthPctLastHour(r)
			out.HealthPct = &pct
		}
		// A durable cooldown timestamp is also an observation, and it
		// outlives the session the live FSM is scoped to.
		if out.InCooldown == nil {
			if t, err := time.Parse(time.RFC3339, r.CooldownUntil); err == nil {
				cooled := t.After(time.Now().UTC())
				out.InCooldown = &cooled
				if cooled {
					out.CooldownUntilMs = t.UnixMilli()
				}
			}
		}
	}

	return out
}

// displayMaturity is routestore's family taxonomy narrowed by what
// THIS ARTIFACT can actually dial.
//
// The taxonomy in core/routestore/family.go is a property of the
// family: "has this transport been soaked, does a publisher mint it,
// can the engine express it." That is the right thing for the family
// table to hold and the wrong thing to render on its own, because one
// family's dialability is a property of the BUILD: `naive` needs
// libcronet.so shipped beside the engine, and tools/build-engine-android.sh
// warns-and-continues when it cannot find one. An APK built on a fresh
// machine therefore renders naive routes exactly like vless-reality
// routes — no badge, full standing — and they die at connect. That is
// strictly worse than the three families this pass demoted to
// `unsupported` for the same reason.
//
// Only narrows, never widens: a family the table calls experimental
// does not become stable because a library loaded.
func displayMaturity(family string) string {
	m := routestore.FamilyMaturity(family)
	if family == "naive" && m != routestore.MaturityUnsupported {
		// (false, _) means the driver has not started yet, so we have
		// not looked — say nothing rather than guess "unsupported".
		if attempted, ok := engine.CronetStatus(); attempted && !ok {
			return routestore.MaturityUnsupported.String()
		}
	}
	return m.String()
}

// rowToDisplay maps a routestore.RouteRow to the wire shape.
func rowToDisplay(r routestore.RouteRow, obs routeObservations) RouteSummaryDisplay {
	publisherName := strings.TrimSpace(r.PublisherLabel)
	if publisherName == "" {
		publisherName = r.PublisherID
	}
	// Nickname: parse from UserNote if populated; otherwise fall back to
	// the engine routestore's UserNote (often empty), then the route_id
	// short suffix.
	nickname := strings.TrimSpace(r.UserNote)
	if nickname == "" {
		// Best-effort: take the last path segment of the route_id.
		if i := strings.LastIndex(r.RouteID, "/"); i >= 0 && i < len(r.RouteID)-1 {
			nickname = r.RouteID[i+1:]
		} else if len(r.RouteID) > 8 {
			nickname = r.RouteID[len(r.RouteID)-8:]
		} else {
			nickname = r.RouteID
		}
	}

	trustClass := mapTrustClass(r.TrustState, r.SourceType)

	return RouteSummaryDisplay{
		FamilyMaturity:      displayMaturity(r.TransportFamily),
		RouteID:             r.RouteID,
		PublisherID:         r.PublisherID,
		RelayPackID:         r.RelayPackID,
		PublisherName:       publisherName,
		RouteNickname:       nickname,
		TrustClass:          trustClass,
		Family:              r.TransportFamily,
		InCooldown:          obs.InCooldown,
		CooldownUntilUnixMs: obs.CooldownUntilMs,
		BudgetExhausted:     obs.BudgetExhausted,
		HealthPct:           obs.HealthPct,
		Proven:              strings.TrimSpace(r.LastSuccessBucket) != "",
		ViaCDN:              routeViaCDN(r),
		ManualOnly:          r.ManualOnly,
		NeedsNewFile:        r.NeedsReimport,
	}
}

// quarantinedDisplay makes a quarantined row's display (NeedsNewFile)
// say nothing healthy: whatever was observed of it may have been
// another relay's, and it cannot be used until its file comes again.
// Called after every field is filled.
func quarantinedDisplay(d *RouteSummaryDisplay) {
	if !d.NeedsNewFile {
		return
	}
	d.Proven = false
	d.HealthPct = nil
	d.InCooldown = nil
	d.CooldownUntilUnixMs = 0
	d.BudgetExhausted = nil
	d.Measured = netmem.RouteMemory{}.Measured()
	d.CheckedWhenUsed = false
}

// pastedDisplay fills what only the store knows: whether the route was
// pasted on this phone (own = ownShareFingerprint) and, for such a
// route, the link's own name as its nickname. The name is read from the
// route's meta (routestore.RouteMeta, encrypted) and cleaned again on
// the way out; it is used for nothing but this field.
func (c *Core) pastedDisplay(d *RouteSummaryDisplay, r routestore.RouteRow, own string) {
	if own == "" || r.PublisherID != own {
		return
	}
	d.PastedByYou = true
	if strings.TrimSpace(r.UserNote) != "" {
		return
	}
	if m, ok := c.store.GetRouteMeta(r.RouteID); ok && m.Name != "" {
		d.RouteNickname, d.NameFromLink = m.Name, true
	}
}

// routeViaCDN reports whether the route reaches its relay through a CDN.
// The exposure mode is copied from the signed pack (core/trust/state.go)
// and the minter only writes `_cdn_endpoint` on a cdn_fronted route.
func routeViaCDN(r routestore.RouteRow) bool {
	return strings.EqualFold(strings.TrimSpace(r.ExposureMode), "cdn_fronted")
}

// mapTrustClass collapses engine trust_state + source_type to the four
// UI classes the design uses: trusted | pinned | lan | unknown.
func mapTrustClass(trustState, sourceType string) string {
	switch strings.ToLower(trustState) {
	case "trusted":
		return "trusted"
	case "pinned", "verify_once", "verify-once":
		return "pinned"
	case "revoked":
		return "unknown"
	}
	if strings.HasPrefix(strings.ToLower(sourceType), "lan") {
		return "lan"
	}
	return "unknown"
}

// computeHealthPctLastHour returns a 0..100 score derived from the
// route's recent success/failure buckets and consecutive_failures.
//
// ONLY call this via observeRoute, and only for a route that has a
// recorded success (LastSuccessBucket non-empty). Called
// unconditionally it returned 50 for every route in a fresh install —
// a plausible-looking number computed from three empty columns, which
// is exactly the failure this pass removes. The old "cap an unproven
// route at 50" branch is gone with it: a cap is not a measurement, and
// observeRoute no longer asks for a number it could apply to.
//
// Heuristic (deterministic, no LLM):
//   - Start at 100.
//   - Subtract 20 per consecutive_failures (cap subtract at 60).
//   - If currently in cooldown, subtract another 30.
//   - Floor at 0.
func computeHealthPctLastHour(r routestore.RouteRow) float64 {
	pct := 100.0
	cf := r.ConsecutiveFailures
	if cf > 3 {
		cf = 3
	}
	pct -= float64(cf) * 20.0
	if r.CooldownUntil != "" {
		if t, err := time.Parse(time.RFC3339, r.CooldownUntil); err == nil && t.After(time.Now().UTC()) {
			pct -= 30.0
		}
	}
	if pct < 0 {
		pct = 0
	}
	return pct
}

// RouteSummary returns the display shape for a single route_id.
//
// A route the store does not hold (an empty id, one removed, one a host
// remembered from before a reset) has no summary: the answer is EMPTY
// ("" and no error, so the export writes zero bytes and records no
// failure). It used to be the store's "sql: no rows in result set",
// logged as a failed call on every poll of a phone with no active route;
// the host already reads an empty body as "not there". A store that
// does not answer is still an error.
func RouteSummary(routeID string) (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	c := loadedCore()
	if strings.TrimSpace(routeID) == "" {
		return "", nil
	}
	row, err := c.store.GetRoute(routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	disp := rowToDisplay(row, observeRoute(row, liveRouteHealth(c)))
	disp.Measured = routeMeasured(c.routeMemory(), row.RouteID)
	disp.CheckedWhenUsed = c.checkedWhenUsed(row.RouteID)
	disp.BackupRoutes = c.backupRoutesKept(row)
	c.pastedDisplay(&disp, row, ownShareFingerprint(c))
	quarantinedDisplay(&disp)
	body, _ := json.Marshal(disp)
	return string(body), nil
}

// backupRoutes is the route's file's backup update routes (see
// RouteSummaryDisplay.BackupRoutes); cache, when non-nil, keeps the
// answer per pack for one listing. Reads the store only.
func (c *Core) backupRoutes(r routestore.RouteRow, cache map[string][]string) []string {
	if r.RelayPackID == "" || c.store == nil {
		return nil
	}
	if got, ok := cache[r.RelayPackID]; ok {
		return got
	}
	got := (&refresh.RelayPackRefresher{Store: relayPackStoreAdapter{S: c.store}}).BackupRoutes(r.RelayPackID)
	if cache != nil {
		cache[r.RelayPackID] = got
	}
	return got
}

// summaryBackup keeps backupRoutes' answers between single summaries
// (PR23-B). RouteSummary is asked for the route in use on every poll of
// every page, and each answer used to list the whole store and decrypt
// the file's secrets. The answers are kept per pack for as long as the
// store's change stamp (routestore ChangeStamp) stays the same, so a
// write of any kind (an import, a refresh, a standby key) drops them.
// One Core per process (InitOnce); a new Core starts empty.
var summaryBackup struct {
	mu    sync.Mutex
	core  *Core
	stamp string
	packs map[string][]string
	// asks counts the real computations, for tests.
	asks int
}

// backupRoutesKept is backupRoutes with summaryBackup in front. When the
// stamp cannot be read nothing is kept: the answer is computed, as
// before.
func (c *Core) backupRoutesKept(r routestore.RouteRow) []string {
	if r.RelayPackID == "" || c.store == nil {
		return nil
	}
	stamp, err := c.store.ChangeStamp()
	if err != nil {
		return c.backupRoutes(r, nil)
	}
	summaryBackup.mu.Lock()
	defer summaryBackup.mu.Unlock()
	if summaryBackup.core != c || summaryBackup.stamp != stamp || summaryBackup.packs == nil {
		summaryBackup.core, summaryBackup.stamp = c, stamp
		summaryBackup.packs = map[string][]string{}
	}
	if got, ok := summaryBackup.packs[r.RelayPackID]; ok {
		return got
	}
	summaryBackup.asks++
	return c.backupRoutes(r, summaryBackup.packs)
}

// liveRouteHealth indexes the pathmanager's per-route health by
// route_id. Absent key == "this route has not been attempted in this
// session", which observeRoute turns into a null, not a false.
func liveRouteHealth(c *Core) map[string]pathmanager.RouteHealth {
	if c == nil || c.pm == nil {
		return nil
	}
	rows := c.pm.RouteHealth()
	out := make(map[string]pathmanager.RouteHealth, len(rows))
	for _, h := range rows {
		out[h.RouteID] = h
	}
	return out
}

// AvailableRoutes returns all routes the user could connect to,
// ordered by health_pct descending (routes with no measured health
// sort last, ahead of nothing — see sortByHealthDesc). Revoked routes
// are excluded.
func AvailableRoutes() (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	c := loadedCore()
	rows, err := c.store.ListRoutes()
	if err != nil {
		return "", err
	}
	live := liveRouteHealth(c)
	mem := c.routeMemory()
	own := ownShareFingerprint(c)
	backup := map[string][]string{}
	out := make([]RouteSummaryDisplay, 0, len(rows))
	for _, r := range rows {
		if strings.EqualFold(r.TrustState, "revoked") {
			continue
		}
		d := rowToDisplay(r, observeRoute(r, live))
		d.Measured = routeMeasured(mem, r.RouteID)
		d.CheckedWhenUsed = c.checkedWhenUsed(r.RouteID)
		d.BackupRoutes = c.backupRoutes(r, backup)
		c.pastedDisplay(&d, r, own)
		quarantinedDisplay(&d)
		out = append(out, d)
	}
	// Sort by health_pct desc, then by publisher_name asc for stability.
	sortByHealthDesc(out)
	body, _ := json.Marshal(map[string]any{"routes": out})
	return string(body), nil
}

// sortByHealthDesc orders measured-health routes first (descending),
// then unmeasured ones, each group broken by publisher_name.
//
// Unmeasured routes deliberately do NOT sort as 0: that would bury
// every route on a fresh install under any route with a real score,
// implying they are the worst options when in fact nothing is known
// about them. They sort after the measured ones because a route with
// a known-good record IS a better suggestion than an unknown one.
func sortByHealthDesc(rs []RouteSummaryDisplay) {
	// Tiny insertion sort — we typically have under 20 routes.
	for i := 1; i < len(rs); i++ {
		j := i
		for j > 0 {
			a, b := rs[j-1], rs[j]
			if !healthLess(a, b) {
				break
			}
			rs[j-1], rs[j] = b, a
			j--
		}
	}
}

// healthLess reports whether `a` should sort AFTER `b`.
func healthLess(a, b RouteSummaryDisplay) bool {
	switch {
	case a.HealthPct == nil && b.HealthPct == nil:
		return a.PublisherName > b.PublisherName
	case a.HealthPct == nil:
		return true // unmeasured sorts after measured
	case b.HealthPct == nil:
		return false
	case *a.HealthPct != *b.HealthPct:
		return *a.HealthPct < *b.HealthPct
	default:
		return a.PublisherName > b.PublisherName
	}
}

// ---- ThroughputSnapshot ---------------------------------------------

// throughputWindow remembers the previous cumulative reading from the
// driver so a rate can be derived from the delta. It holds NO byte
// counters of its own.
//
// It used to. `throughputCounters` had upBytes/downBytes fields that
// ThroughputSnapshot divided by the window to produce up_bps/down_bps —
// and no code in this repository ever incremented either field. The
// result was a hard zero on every platform, every build, forever,
// rendered by the Connection page as "↑ 0 B/s ↓ 0 B/s" the whole time a
// tunnel was up. That is precisely the falsehood
// client-shared/contract/d2-contract.ts forbids: "a non-optional number
// is a promise that some Go code writes it; do not add one without a
// writer."
type throughputWindow struct {
	mu        sync.Mutex
	haveLast  bool
	lastIn    int64
	lastOut   int64
	lastStamp time.Time
}

var globalThroughput = &throughputWindow{}

// ThroughputSnapshot is engine_throughput_snapshot. It returns
// {up_bps, down_bps, window_ms}.
//
// up_bps and down_bps are NULL when this build cannot count bytes
// (engine.HasByteAccounting == false). Null means "nobody is counting",
// which is a different fact from 0 ("counted, nothing moved"), and the
// UI must render it differently — the same measured/unmeasured rule
// health_pct and in_cooldown already follow.
//
// When accounting exists, the rate is the delta of the driver's
// cumulative counters over the wall-clock gap since the previous call.
// The first call after connect has no previous reading and reports
// null rather than dividing a cumulative total by a made-up window.
// A counter that went backwards (the driver restarted) is treated the
// same way: drop the sample, re-anchor, report null.
func ThroughputSnapshot() (string, error) {
	globalThroughput.mu.Lock()
	defer globalThroughput.mu.Unlock()

	now := time.Now()
	var windowMs int64
	if globalThroughput.haveLast {
		windowMs = now.Sub(globalThroughput.lastStamp).Milliseconds()
	}
	if windowMs <= 0 {
		windowMs = 1
	}

	if !engine.HasByteAccounting {
		globalThroughput.lastStamp = now
		globalThroughput.haveLast = true
		body, _ := json.Marshal(map[string]any{
			"up_bps":    nil,
			"down_bps":  nil,
			"window_ms": windowMs,
		})
		return string(body), nil
	}

	// NOT mustCore(): this is an entry point the Android UI polls on a
	// timer, including during the init window, and a panic on a
	// gomobile-bound thread is fatal to the whole process (the
	// goroutine is LockOSThread'd to the JNI worker). Unmeasured is the
	// honest answer when there is nothing to ask.
	c := loadedCore()
	if c == nil || c.driver == nil {
		globalThroughput.haveLast = false
		body, _ := json.Marshal(map[string]any{
			"up_bps":    nil,
			"down_bps":  nil,
			"window_ms": windowMs,
		})
		return string(body), nil
	}
	in, out, err := c.driver.Stats()
	if err != nil {
		// Not connected, or the driver cannot answer. Unmeasured, not
		// zero; and forget the anchor so the next connect starts clean.
		globalThroughput.haveLast = false
		body, _ := json.Marshal(map[string]any{
			"up_bps":    nil,
			"down_bps":  nil,
			"window_ms": windowMs,
		})
		return string(body), nil
	}

	var payload map[string]any
	if !globalThroughput.haveLast || in < globalThroughput.lastIn || out < globalThroughput.lastOut {
		payload = map[string]any{"up_bps": nil, "down_bps": nil, "window_ms": windowMs}
	} else {
		payload = map[string]any{
			"up_bps":    (out - globalThroughput.lastOut) * 1000 / windowMs,
			"down_bps":  (in - globalThroughput.lastIn) * 1000 / windowMs,
			"window_ms": windowMs,
		}
	}
	globalThroughput.haveLast = true
	globalThroughput.lastIn = in
	globalThroughput.lastOut = out
	globalThroughput.lastStamp = now

	body, _ := json.Marshal(payload)
	return string(body), nil
}

// ---- PanicWipe ------------------------------------------------------

// PanicWipe shuts down the engine cleanly, removes the on-disk state
// directory, and returns. The caller (UI) is responsible for exiting
// the process — this avoids surprising background services.
//
// Wipe scope:
//   - state_dir directory tree (sqlite db, secrets vault, prefs, logs)
//
// Wipe NEVER touches:
//   - the user's home directory generally
//   - OS keystore entries (those are platform-specific; clients
//     should call platform-specific keystore-wipe before invoking this)
//
// Order (wipe_marker.go): the marker first, then Shutdown, then the
// directory, and the marker last. A process killed anywhere in between
// leaves the marker, and the next Init finishes the wipe before it opens
// anything.
func PanicWipe() error {
	c := loadedCore()
	stateDir := ""
	if c != nil {
		stateDir = c.stateDir
	}
	// Whoever wrote the marker clears it. The shell writes it first
	// (daal-desktop-core wipe.rs) and still has steps after this call
	// (earlier copies of the state beside it); clearing its marker here
	// would leave a process killed in between with nothing to finish.
	hadMarker := stateDir != "" && wipePending(stateDir)
	if stateDir != "" && stateDirIsOurs(stateDir) && !hadMarker {
		if err := writeWipeMarker(stateDir); err != nil {
			// Not a reason to stop: the wipe itself matters more than
			// the note that it is under way.
			engine.LogError("panic_wipe: the wipe marker could not be written; wiping anyway")
		}
	}
	// Best-effort shutdown — Shutdown() may already have been called by
	// the UI's animation; ignore "not initialized" errors.
	_ = Shutdown()
	if stateDir == "" {
		return errors.New("abi: panic_wipe: no state_dir known (engine never initialized)")
	}
	// Sanity: never wipe a directory that doesn't look like ours.
	if err := removeStateDir(stateDir); err != nil {
		return err
	}
	if hadMarker {
		return nil
	}
	if err := clearWipeMarker(stateDir); err != nil {
		// The state is gone; the next Init wipes an empty directory.
		engine.LogError("panic_wipe: the wipe marker could not be removed")
	}
	return nil
}
