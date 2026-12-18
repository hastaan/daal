//go:build !nofieldtest

package abi

// fieldtest.go — test mode on a TEST phone (specs/field-test-v1.md): the
// §1.1 predicate and the OFF transition of §1.5, the hooks that feed the
// recorder (core/fieldtest), the uploader's view of the engine (§5.2),
// the recovery-window slot, and the Go side of the three exports
// (§11.1). Built only without the `nofieldtest` tag; fieldtest_off.go
// is the release build's.
//
// Isolation (§3.10): every hook here returns at once. It copies the few
// fields it needs and hands them to the session, which only does
// non-blocking sends; nothing here takes a store lock on a connect path,
// waits on the uploader, or returns an error to a caller outside test
// mode.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	ftr "daal/bundle-go/fieldtestreport"
	"daal/core/bootstrap"
	"daal/core/diagnostics"
	"daal/core/engine"
	"daal/core/fieldtest"
	"daal/core/refresh"
	"daal/core/routestore"
	"daal/core/trust"
)

var (
	// ftSess is the running session (nil while test mode is off).
	ftSess atomic.Pointer[fieldtest.Session]
	// ftEvalMu serialises evaluations of §1.1 and the transitions.
	ftEvalMu sync.Mutex
	// ftDisabled: a panic turned test mode off for the rest of the
	// process (§3.10).
	ftDisabled atomic.Bool
	// ftLastEval: when §1.1 was last evaluated (unix nanoseconds).
	ftLastEval atomic.Int64
	// ftPassActive: connect passes in flight; ftPassEnd: when the last
	// one ended (unix nanoseconds). The uploader's quiet rules (§5.2).
	ftPassActive atomic.Int32
	ftPassEnd    atomic.Int64
	// ftNetTestEnd: when a network test last ended.
	ftNetTestEnd atomic.Int64
	// ftCheckActive: liveness checks of the connected route in flight
	// (route_check.go). A tunnel upload yields to them (§5.2).
	ftCheckActive atomic.Int32
	// ftStoreRetry: a re-evaluation after a store error is armed.
	ftStoreRetry atomic.Bool
	// ftRecovering: the engine's own recovery walk is in flight (its
	// walks are recorded with trigger `recovery`).
	ftRecovering atomic.Int32
	// ftStopping: sessions being stopped off the caller's goroutine
	// (after a panic); engine_shutdown waits for them before the store
	// closes.
	ftStopping sync.WaitGroup
	// ftShutting: engine_shutdown has begun.
	ftShutting atomic.Bool
	// ftObserverOnce installs the ladder observer once per process.
	ftObserverOnce sync.Once
	// ftFrontOptions: the rig's or a test's front options for the
	// uploader (nil: the real front).
	ftFrontOptions atomic.Pointer[bootstrap.FrontOptions]
)

// ftQuietAfter: no upload within this long after a pass or a network
// test ended (§5.2 rule 1).
const ftQuietAfter = 30 * time.Second

// ftEvalEvery: the predicate is evaluated at least this often while on
// (§1.5: every 5 minutes, by the uploader's wake).
const ftEvalEvery = 5 * time.Minute

// ftSlotTimeout: the recovery-window slot's own limit (§5.2).
const ftSlotTimeout = 30 * time.Second

// ftStoreRetryAfter: after the store could not be read, §1.1 is
// evaluated again this long after (test mode paused meanwhile, nothing
// wiped).
var ftStoreRetryAfter = 2 * time.Minute

// ftNewDirect makes the plain dialer the guarded direct and recovery
// dialers wrap (tests replace it with one that only counts).
var ftNewDirect = func() bootstrap.Dialer { return bootstrap.NewDirectDialer(15 * time.Second) }

// SetFieldTestFrontOptionsForTest makes the next sessions' uploaders use
// o (the rig's fake front, tests); nil restores the real front.
func SetFieldTestFrontOptionsForTest(o *bootstrap.FrontOptions) {
	ftFrontOptions.Store(o)
}

// ---- the §11.2 seams (core/abi callers, L3) --------------------------------

// fieldTestOn: test mode is on now.
func fieldTestOn() bool {
	s := ftSess.Load()
	return s != nil && s.Alive()
}

// fieldTestQuiesce cancels an upload in flight (the network test is
// starting); returns within 2 s.
func fieldTestQuiesce() {
	ftNetTestEnd.Store(time.Now().Add(time.Hour).UnixNano()) // "running" until Done
	if s := ftSess.Load(); s != nil {
		s.Quiesce()
	}
}

// fieldTestMemberRoutes: the route ids holding a member that passes
// §1.1 rules 3–5.
func fieldTestMemberRoutes() map[string]bool {
	c := loadedCore()
	if c == nil {
		return map[string]bool{}
	}
	v, err := c.fieldTestVerdict()
	if err != nil {
		return map[string]bool{}
	}
	return v.Matching
}

// fieldTestNetTestDone queues the network_test bundle (§2.5).
func fieldTestNetTestDone(r *fieldreport.Report, netKind string) {
	ftNetTestEnd.Store(time.Now().UnixNano())
	if s := ftSess.Load(); s != nil {
		s.NetTestDone(r, netKind)
	}
}

// fieldTestNetTestEnded: the network test's run returned (every way out,
// a report that could not be built included): the uploader's quiet time
// counts from now, not from the hour fieldTestQuiesce set.
func fieldTestNetTestEnded() {
	ftNetTestEnd.Store(time.Now().UnixNano())
}

// fieldTestLogLine puts one per-step line of the network test into the
// log ring — never through emitLog, so never into logcat (§2.4).
func fieldTestLogLine(line string) {
	if s := ftSess.Load(); s != nil {
		s.Log(0, line)
	}
}

// ---- lifecycle -------------------------------------------------------------

// fieldTestInit evaluates §1.1 at engine init.
func (c *Core) fieldTestInit() {
	ftShutting.Store(false)
	ftObserverOnce.Do(func() { refresh.SetLadderObserver(fieldTestLadder) })
	c.fieldTestEvaluate("init", true)
}

// fieldTestShutdown stops the session, keeping what it recorded.
func (c *Core) fieldTestShutdown() {
	ftShutting.Store(true)
	ftEvalMu.Lock()
	if s := ftSess.Swap(nil); s != nil {
		engine.SetLogSink(nil)
		s.Stop(fieldtest.StopShutdown)
	}
	ftEvalMu.Unlock()
	done := make(chan struct{})
	go func() { ftStopping.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
	}
}

// fieldTestReevaluate asks for an evaluation of §1.1 (after an import,
// a trust answer, a refresh that applied, a lifecycle event), off the
// caller's goroutine.
func (c *Core) fieldTestReevaluate(why string) {
	go func() {
		defer ftRecover()
		if loadedCore() == c && !ftShutting.Load() {
			c.fieldTestEvaluate(why, false)
		}
	}()
}

// ftStoreView is the slice of the route store test mode reads in core/abi.
type ftStoreView interface {
	fieldtest.Store
	ListRoutes() ([]routestore.RouteRow, error)
}

// ftReadFault, when set (tests only), fails the store reads it names:
// it is called with the operation ("get", "list_keys", "list_routes")
// and the key or prefix, and a non-nil answer is returned as the read's
// error.
var ftReadFault atomic.Pointer[func(op, key string) error]

type ftFaultStore struct {
	*routestore.Store
	fault func(op, key string) error
}

func (f ftFaultStore) GetSecret(k string) ([]byte, error) {
	if err := f.fault("get", k); err != nil {
		return nil, err
	}
	return f.Store.GetSecret(k)
}

func (f ftFaultStore) ListSecretKeys(p string) ([]string, error) {
	if err := f.fault("list_keys", p); err != nil {
		return nil, err
	}
	return f.Store.ListSecretKeys(p)
}

func (f ftFaultStore) ListRoutes() ([]routestore.RouteRow, error) {
	if err := f.fault("list_routes", ""); err != nil {
		return nil, err
	}
	return f.Store.ListRoutes()
}

// ftStore is the store test mode reads and writes (the route store, or
// it behind a test's read faults).
func (c *Core) ftStore() ftStoreView {
	if f := ftReadFault.Load(); f != nil && *f != nil {
		return ftFaultStore{Store: c.store, fault: *f}
	}
	return c.store
}

// fieldTestVerdict evaluates §1.1 over the store (no side effects). An
// error is "the store could not be read", never a verdict: every read
// tells "absent" (sql.ErrNoRows) from a read that failed (§1.5, EV-6;
// Repair 2, RS-2/RR-1 for the signed-at and revoked reads).
func (c *Core) fieldTestVerdict() (fieldtest.Verdict, error) {
	if c == nil || c.store == nil {
		return fieldtest.Verdict{}, errors.New("abi: no store")
	}
	st := c.ftStore()
	keys, err := st.ListSecretKeys(bundle.FieldTestMemberStoreKey(""))
	if err != nil {
		return fieldtest.Verdict{}, err
	}
	if len(keys) == 0 {
		return fieldtest.Evaluate(nil, nil, nowUTC()), nil
	}
	held := map[string]bool{}
	for _, k := range keys {
		held[strings.TrimPrefix(k, bundle.FieldTestMemberStoreKey(""))] = true
	}
	rows, err := st.ListRoutes()
	if err != nil {
		return fieldtest.Verdict{}, err
	}
	var in []fieldtest.RouteInput
	for _, row := range rows {
		if !held[row.RouteID] {
			continue
		}
		m, err := st.GetSecret(bundle.FieldTestMemberStoreKey(row.RouteID))
		if errors.Is(err, sql.ErrNoRows) {
			continue // deleted since it was listed
		}
		if err != nil {
			// Not "no member": the store could not be read (§1.5: the
			// caller pauses, it never wipes on this).
			return fieldtest.Verdict{}, err
		}
		signed, err := st.GetSecret(trust.RouteEndpointSignedAtKey(row.RouteID))
		if errors.Is(err, sql.ErrNoRows) {
			signed = nil // none kept: rule 6 has no date (a definite OFF)
		} else if err != nil {
			return fieldtest.Verdict{}, err
		}
		in = append(in, fieldtest.RouteInput{RouteID: row.RouteID, TrustState: row.TrustState,
			EngineConfig: row.FamilySpecificConfigJSON, SignedAt: string(signed), Member: m})
	}
	revoked, err := fieldtest.LoadRevoked(st)
	if err != nil {
		return fieldtest.Verdict{}, err
	}
	return fieldtest.Evaluate(in, revoked, nowUTC()), nil
}

// fieldTestPauseLocked: the store could not be read. That is not a
// verdict: test mode pauses (nothing recorded or uploaded, everything
// kept) and §1.1 is evaluated again a little later. Only a definite OFF
// wipes. Called with ftEvalMu held.
func (c *Core) fieldTestPauseLocked(cur *fieldtest.Session) {
	if cur != nil {
		ftSess.Store(nil)
		engine.SetLogSink(nil)
		cur.Stop(fieldtest.StopKeep)
		engine.LogInfo("fieldtest paused why=store")
	}
	if ftStoreRetry.CompareAndSwap(false, true) {
		time.AfterFunc(ftStoreRetryAfter, func() {
			ftStoreRetry.Store(false)
			c.fieldTestReevaluate("store")
		})
	}
}

// fieldTestEvaluate is §1.5: evaluate, and make the transition.
func (c *Core) fieldTestEvaluate(why string, atInit bool) {
	defer ftRecover()
	ftEvalMu.Lock()
	defer ftEvalMu.Unlock()
	ftLastEval.Store(time.Now().UnixNano())
	cur := ftSess.Load()
	if ftDisabled.Load() || ftShutting.Load() || loadedCore() != c {
		if cur != nil && ftDisabled.Load() {
			ftSess.Store(nil)
			engine.SetLogSink(nil)
			cur.Stop(fieldtest.StopKeep)
		}
		return
	}
	v, err := c.fieldTestVerdict()
	if err != nil {
		c.fieldTestPauseLocked(cur)
		return
	}
	if v.On {
		if cur != nil && cur.Alive() && cur.Active().Same(v.Active) {
			return
		}
		if cur != nil {
			// Another member or end date: the same phone, the same rings.
			ftSess.Store(nil)
			engine.SetLogSink(nil)
			cur.Stop(fieldtest.StopKeep)
		}
		s, err := fieldtest.Start(fieldtest.Config{
			Store: c.ftStore(), Host: ftHost{c}, Active: v.Active, Env: ftEnv{c},
			Busy: c.fieldTestBusy, Carrying: c.fieldTestCarrying,
			OnOff: func(w string) {
				if w == "panic" {
					ftDisabled.Store(true)
				}
				c.fieldTestReevaluate(w)
			},
			AtInit:       atInit,
			FrontOptions: ftFrontOptions.Load(),
		})
		if err != nil {
			// What the session keeps could not be read (Repair 2, RR-4):
			// paused, nothing overwritten. cur was stopped above.
			engine.LogInfo("fieldtest paused why=store")
			c.fieldTestPauseLocked(nil)
			return
		}
		ftSess.Store(s)
		engine.SetLogSink(s.Log)
		// The new session starts from the network the engine already
		// knows (a hand-over or a resume on an unchanged network gets
		// no new host facts): its rows, and the phone's next `net`
		// event, carry that network's net_ref. A change landing at the
		// same moment is posted too; the repeat adds no row.
		if f := hostFacts(); f.seen {
			s.HostFacts(f.kind, ftTri(f.validated), ftTri(f.metered), activeNetworkID())
		}
		engine.LogInfo("fieldtest on")
		return
	}
	// OFF: a definite verdict, read from the store.
	if cur != nil {
		ftSess.Store(nil)
		engine.SetLogSink(nil)
		cur.Stop(fieldtest.StopWipe) // uploader, recorder, then rings, state and outbox
		rid := cur.Active().RouteID
		if v.Fail[rid] != fieldtest.WhyUntrusted {
			_ = c.store.DeleteSecret(bundle.FieldTestMemberStoreKey(rid))
		}
		engine.LogInfo("fieldtest off why=" + fieldProbeLogWord(v.Why))
		return
	}
	if fieldtest.HasLeftovers(c.store) {
		// Rings a session left (the app was killed while on, and the
		// member expired or was dropped since): nothing is kept off.
		fieldtest.Wipe(c.store, false)
	}
}

// fieldTestEvaluateDue re-evaluates when the last evaluation is older
// than ftEvalEvery (the uploader's wake).
func (c *Core) fieldTestEvaluateDue() {
	if time.Since(time.Unix(0, ftLastEval.Load())) >= ftEvalEvery {
		c.fieldTestReevaluate("tick")
	}
}

// ---- hooks -------------------------------------------------------------------

// ftRecover is every hook's deferred guard (§3.10): a panic turns test
// mode off for the rest of the process (nothing is wiped) and never
// reaches the caller.
func ftRecover() {
	if p := recover(); p != nil {
		ftPanicked()
	}
}

func ftPanicked() {
	ftDisabled.Store(true)
	if s := ftSess.Swap(nil); s != nil {
		engine.SetLogSink(nil)
		ftStopping.Add(1)
		go func() {
			defer ftStopping.Done()
			defer func() { _ = recover() }()
			s.Stop(fieldtest.StopKeep)
		}()
	}
	engine.LogError("fieldtest: stopped after an internal error")
}

// ftHookPanicForTest makes the pass-end hook panic (tests of §3.10).
var ftHookPanicForTest atomic.Bool

// ftPassMark is a pass's start.
type ftPassMark struct {
	start  time.Time
	origin string
}

// fieldTestPassBegin marks a pass's start: an upload in flight is
// cancelled (without waiting) and the direct dialer refuses from now on.
// Called with Core.mu held.
func (c *Core) fieldTestPassBegin(origin string) *ftPassMark {
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return nil
	}
	ftPassActive.Add(1)
	go func() {
		defer ftRecover()
		s.Quiesce()
	}()
	return &ftPassMark{start: time.Now(), origin: origin}
}

// fieldTestPassEnd hands the finished pass to the recorder. Called with
// Core.mu held: it copies closed words and numbers, hashes the relay
// hosts, and returns.
func (c *Core) fieldTestPassEnd(m *ftPassMark, res AutoResult, obs []autoObs) {
	if m == nil {
		return
	}
	ftPassActive.Add(-1)
	ftPassEnd.Store(time.Now().UnixNano())
	defer ftRecover()
	if ftHookPanicForTest.Load() {
		panic("fieldtest: test panic")
	}
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return
	}
	end := time.Now()
	derived := c.ftDerived
	c.ftDerived = ""
	in := fieldtest.PassIn{
		Start: m.start, Dur: end.Sub(m.start), Origin: m.origin, Verdict: res.Verdict, Derived: derived,
		Candidates: res.Candidates, NetID: activeNetworkID(), Carried: res.Connected,
		NoCandidate: !res.Connected && res.Candidates == 0 && res.Verdict != AutoVerdictCancelled,
	}
	for i, t := range res.Tried {
		if i >= ftr.MaxTries {
			break
		}
		ti := fieldtest.TryIn{RouteID: t.RouteID, Family: t.Family, Variant: t.Variant, Why: t.Why,
			Result: t.Result, Category: t.Category, Refined: t.Refined, Refused: t.Refused,
			RacedWith: t.RacedWith, SetupMs: t.SetupMs}
		if i < len(obs) {
			o := obs[i]
			if !o.unplaced {
				// The host is read here for the relay index alone.
				ti.RelayKey = fieldtest.RelayKey(o.host)
			}
			ti.SideOnly, ti.Took, ti.UDP = o.sideOnly, o.took, o.udp
			if !o.end.IsZero() {
				// o.end is the try's own end (a raced probe's, not the
				// race's), so this is when the try began.
				ti.Off = max(o.end.Sub(m.start)-o.took, 0)
			}
			ti.Phase = string(o.obs.Phase)
			ti.Stop = ftStopWord(o.obs)
			ti.Progress, ti.TLS = o.obs.Progress, o.obs.TLS
			ti.DialMs, ti.ConnectMs = o.obs.DialMs, o.obs.ConnectMs
			ti.FastReset, ti.ServerStop, ti.NoEgress = o.obs.FastReset(), o.obs.ServerStop(), o.obs.RelayNoEgress
			ti.Msg = o.obs.Message
		}
		in.Tries = append(in.Tries, ti)
	}
	s.PassEnd(in)
}

// fieldTestBusy: the engine is connecting, checking its route or looking
// for a new address (the recorder's deferral, §3.10). Atomics and the
// recovery state's own lock only: never Core.mu.
func (c *Core) fieldTestBusy() bool {
	return ftPassActive.Load() > 0 || ftCheckActive.Load() > 0 || refresh.RecoveryWindowOpen() || c.recoverLooking()
}

// fieldTestCarrying: a route is active and its check says it carries.
func (c *Core) fieldTestCarrying() bool {
	if !refresh.RouteActive() {
		return false
	}
	st, _, running := c.check.snapshot()
	return running && (st == RouteCheckOK || st == RouteCheckDegraded)
}

// fieldTestRouteUp: a proof succeeded (routeUpLocked), prev the check's
// state before it. Outside a pass (a pass records its own end), a route
// that was not carrying and now is ends the outage (§4.1
// `reconnected`): the liveness check after a route healed by itself.
// Called with Core.mu held; returns at once.
func (c *Core) fieldTestRouteUp(prev string) {
	if prev == RouteCheckOK || prev == RouteCheckDegraded || ftPassActive.Load() > 0 {
		return
	}
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return
	}
	defer ftRecover()
	s.RouteUp()
}

// fieldTestRouteDown: the liveness check found the connected route not
// carrying (a new outage). Its observation is kept for the next
// fall-over pass's `was_connected` try (§3.3). Called with Core.mu
// held: closed words and numbers are copied, nothing else.
func fieldTestRouteDown(routeID string, res engine.ProofResult) {
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return
	}
	defer ftRecover()
	o := res.Observation
	s.RouteDown(fieldtest.DownIn{
		RouteID: routeID, Phase: string(o.Phase), Stop: ftStopWord(o), Progress: o.Progress, TLS: o.TLS,
		DialMs: o.DialMs, ConnectMs: o.ConnectMs, FastReset: o.FastReset(), ServerStop: o.ServerStop(),
		NoEgress: o.RelayNoEgress, Msg: o.Message,
	})
}

// fieldTestCheckBegin / fieldTestCheckEnd bracket a liveness check of
// the connected route: an upload through the tunnel yields to it — the
// attempt in flight is cancelled (without waiting) and no tunnel dial
// is made until the check ends (§5.2), so the check never reads an
// upload's backlog as a slow or dead route.
func fieldTestCheckBegin() {
	ftCheckActive.Add(1)
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return
	}
	go func() {
		defer ftRecover()
		s.Quiesce()
	}()
}

func fieldTestCheckEnd() { ftCheckActive.Add(-1) }

// fieldTestRouteSet records a connect to a route picked by hand
// (engine_set_route) as a pass of origin `route` (§3.3): its one try,
// and the way back to the route that was carrying when there was one.
// Called with Core.mu held.
func (c *Core) fieldTestRouteSet(m *ftPassMark, routeID string, out connectOutcome, backRoute string, back *connectOutcome) {
	if m == nil {
		return
	}
	// One candidate: the route picked (a hand pick never takes the
	// no-candidate path, Repair 2, RR-2).
	res := AutoResult{Connected: out.result == AutoResultCarried, RouteID: routeID, Family: out.family, Candidates: 1}
	if back != nil && back.result == AutoResultCarried {
		res.Connected = true
	}
	end := time.Now()
	add := func(id, why string, o connectOutcome) {
		res.Tried = append(res.Tried, AutoTried{RouteID: id, Family: o.family, Why: why, Result: o.result,
			Category: string(o.category), Refused: o.refused, SetupMs: o.setupMs})
	}
	add(routeID, "picked", out)
	obs := []autoObs{{obs: out.obs, end: end, took: end.Sub(m.start)}}
	switch {
	case out.result == AutoResultCarried:
		res.Verdict = "connected"
	case out.result == AutoResultCancelled:
		res.Verdict = AutoVerdictCancelled
	case out.result == AutoResultRefused:
		res.Verdict = "refused"
	default:
		res.Verdict = out.result
	}
	if back != nil && back.result != AutoResultCancelled {
		add(backRoute, "switch_back", *back)
		obs = append(obs, autoObs{obs: back.obs, end: end})
	}
	c.fieldTestPassEnd(m, res, obs)
}

func ftStopWord(o diagnostics.Observation) string {
	switch {
	case o.Timeout:
		return "timeout"
	case o.Reset:
		return "reset"
	case o.Refused:
		return "refused"
	case o.Closed:
		return "closed"
	}
	return ""
}

// fieldTestFactsChanged: the host's network facts changed.
func fieldTestFactsChanged(kind string, validated, metered int, netID string) {
	s := ftSess.Load()
	if s == nil {
		return
	}
	defer ftRecover()
	s.HostFacts(kind, ftTri(validated), ftTri(metered), netID)
}

func ftTri(v int) *bool {
	switch v {
	case 0:
		f := false
		return &f
	case 1:
		t := true
		return &t
	}
	return nil
}

// fieldTestStandbyAccepted counts standby keys the store kept.
func fieldTestStandbyAccepted(n int, fromWalk bool) {
	if s := ftSess.Load(); s != nil && n > 0 {
		defer ftRecover()
		s.StandbyAccepted(n, fromWalk)
	}
}

// fieldTestRecoveryDone records a recovery walk's end.
func fieldTestRecoveryDone(state, outcome string) {
	if s := ftSess.Load(); s != nil {
		defer ftRecover()
		s.Recovery(state, outcome)
	}
}

// fieldTestLadder is the ladder observer (installed once per process).
func fieldTestLadder(e refresh.LadderEvent) {
	defer ftRecover()
	if e.End && (e.Applied || e.Standby) {
		// A verified refresh applied: the gate may have changed (§1.5).
		if c := loadedCore(); c != nil {
			c.fieldTestReevaluate("refresh")
		}
	}
	if s := ftSess.Load(); s != nil {
		s.Ladder(e, ftRecovering.Load() > 0 && e.Kind == "failure")
	}
}

// fieldTestRecoverySlot is the recovery-window upload slot (§5.2): one
// RunOnce on path recovery, in the walk's goroutine, outside Core.mu,
// before recoverFinishLocked closes the window. Only after the
// engine's own walk that applied nothing, on the ticket's cancel-only
// context, with the budget 2 − the walk's Google connections, ≤ 30 s.
func (c *Core) fieldTestRecoverySlot(t recoverTicket, results []refresh.RelayPackResult) {
	defer ftRecover()
	s := ftSess.Load()
	if s == nil || !s.Alive() || t.trigger != RecoverTriggerFailure || t.base == nil || t.base.Err() != nil {
		return
	}
	google := 0
	for _, r := range results {
		if r.Applied || r.StandbyKeyAccepted {
			// A new pack: the route is re-checked at once; nothing delays it.
			return
		}
		google += r.GoogleConns
	}
	budget := 2 - google
	if budget < 1 || modeLifelineStrict.Load() {
		return
	}
	if !refresh.RecoveryWindowOpen() || refresh.RouteActive() {
		return
	}
	// The 30 s count from here: RecoverySlot first makes the report the
	// outage's failed pass fired (it waited while the engine was busy,
	// and the open window is busy), then makes its one attempt if a
	// part is due.
	ctx, cancel := context.WithTimeout(t.base, ftSlotTimeout)
	defer cancel()
	s.RecoverySlot(ctx, ftRecoveryDialer{inner: ftNewDirect()}, budget)
}

// ---- guarded dialers (§5.2: re-checked on every dial) ------------------------

// ftDirectDialer refuses once TunnelRequired() reads true, or a pass is
// in flight.
type ftDirectDialer struct{ inner bootstrap.Dialer }

func (d ftDirectDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if refresh.TunnelRequired() || ftPassActive.Load() > 0 || modeLifelineStrict.Load() {
		return nil, refresh.ErrTunnelRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d.inner.DialContext(ctx, network, address)
}

// ftRecoveryDialer refuses unless the recovery window is open and no
// route is active.
type ftRecoveryDialer struct{ inner bootstrap.Dialer }

func (d ftRecoveryDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if !refresh.RecoveryWindowOpen() || refresh.RouteActive() || ftPassActive.Load() > 0 {
		return nil, refresh.ErrTunnelRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d.inner.DialContext(ctx, network, address)
}

// ftTunnelDialer is the global (tunnel) dialer, refusing once no route
// is active (its inlet is gone).
type ftTunnelDialer struct{ inner bootstrap.Dialer }

func (d ftTunnelDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if !refresh.RouteActive() || ftCheckActive.Load() > 0 || ftPassActive.Load() > 0 {
		return nil, refresh.ErrTunnelRequired
	}
	return d.inner.DialContext(ctx, network, address)
}

// ---- the uploader's Env (§5.2) -------------------------------------------------

type ftEnv struct{ c *Core }

// Route is the dialer rule of §5.2, in its order. Short locks only.
func (e ftEnv) Route() (fieldtest.Route, string) {
	c := e.c
	if ftShutting.Load() || loadedCore() != c {
		return fieldtest.Route{}, "shutdown"
	}
	c.fieldTestEvaluateDue()
	now := time.Now()
	// 1. Quiet rules.
	if as, _ := c.auto.snapshot(); as == AutoStateTrying || ftPassActive.Load() > 0 {
		if c.recoverLooking() {
			return fieldtest.Route{}, "recovery"
		}
		return fieldtest.Route{}, "pass"
	}
	if now.Sub(time.Unix(0, ftPassEnd.Load())) < ftQuietAfter {
		return fieldtest.Route{}, "settle"
	}
	if fieldProbeRunning() || now.Sub(time.Unix(0, ftNetTestEnd.Load())) < ftQuietAfter {
		return fieldtest.Route{}, "net_test"
	}
	if ftCheckActive.Load() > 0 {
		// The connected route's liveness check is running: it is never
		// made to measure an upload's traffic.
		return fieldtest.Route{}, "check"
	}
	if c.recoverLooking() {
		return fieldtest.Route{}, "recovery"
	}
	if hostFacts().noNetwork() {
		return fieldtest.Route{}, "no_network"
	}
	// 2. Lifeline-strict: nothing unless the person asks.
	if modeLifelineStrict.Load() {
		return fieldtest.Route{}, "lifeline_strict"
	}
	// 3. Tunnel: a route active AND carrying, and the in-process inlet up.
	if refresh.RouteActive() {
		st, _, running := c.check.snapshot()
		if running && (st == RouteCheckOK || st == RouteCheckDegraded) {
			if g := refresh.CurrentGlobalDialer(); g != nil {
				if d, _, err := g(); err == nil && d != nil {
					return fieldtest.Route{Dialer: ftTunnelDialer{inner: d}, Path: "tunnel", Conns: 2}, ""
				}
			}
		}
		return fieldtest.Route{}, "tunnel_required"
	}
	// 4. Direct: no route active and no recovery window.
	if !refresh.TunnelRequired() {
		return fieldtest.Route{Dialer: ftDirectDialer{inner: ftNewDirect()}, Path: "direct", Conns: 2}, ""
	}
	// 5. Otherwise (the recovery window is open): never a direct dial.
	return fieldtest.Route{}, "tunnel_required"
}

// Facts: the host's network kind and validated flag.
func (e ftEnv) Facts() (string, *bool) {
	f := hostFacts()
	if !f.seen {
		return "unknown", nil
	}
	k := f.kind
	switch k {
	case NetKindWiFi, NetKindCellular, NetKindEthernet, NetKindVPN, NetKindNone:
	default:
		k = "unknown"
	}
	return k, ftTri(f.validated)
}

// recoverLooking: a recovery walk is in flight (its own lock only).
func (c *Core) recoverLooking() bool {
	c.recover.mu.Lock()
	defer c.recover.mu.Unlock()
	return c.recover.state == RecoverLooking
}

// fieldProbeRunning: the network test is running.
func fieldProbeRunning() bool {
	fp := globalFieldProbe
	fp.mu.Lock()
	defer fp.mu.Unlock()
	return fp.running
}

// ---- the builder's Host -------------------------------------------------------

type ftHost struct{ c *Core }

func (h ftHost) Diagnostics() json.RawMessage {
	if loadedCore() != h.c {
		return nil
	}
	body, err := ExportDiagnostics()
	if err != nil {
		return nil
	}
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(body)) != nil {
		return nil
	}
	return buf.Bytes()
}

func (h ftHost) PackOf() map[string]string {
	out := map[string]string{}
	rows, err := h.c.store.ListRoutes()
	if err != nil {
		return out
	}
	for _, r := range rows {
		out[r.RouteID] = r.RelayPackID
	}
	return out
}

func (h ftHost) NetMem() []ftr.NetMem {
	mem := h.c.routeMemory()
	ref := fieldtest.NetRef(activeNetworkID())
	now := nowUTC()
	ids := make([]string, 0, len(mem))
	for id := range mem {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []ftr.NetMem
	for _, id := range ids {
		m := mem[id]
		cat := m.FailedCategory
		if !reFTCat.MatchString(cat) {
			cat = "other"
		}
		out = append(out, ftr.NetMem{NetRef: ref, Route: ftr.RouteRef(id), OK: max(m.Carried, 0), Fails: max(m.Failed, 0),
			LastCat: cat, Cooling: pmCooldownUntil(h.c, id).After(now)})
		if len(out) >= ftr.MaxNetMem {
			break
		}
	}
	return out
}

func (h ftHost) LastProbe() (*fieldreport.Report, time.Time) {
	sr, ok := latestFieldProbeResult(h.c.store)
	if !ok || sr.Report == nil {
		return nil, time.Time{}
	}
	return sr.Report, time.Unix(sr.At, 0)
}

func (h ftHost) Engine() string { return Version }

// Deny is §3.5 rule 4's set: every address, host, host:port, SNI,
// cover name and CDN host the store holds for any route (profiles,
// endpoint commitments, engine configs, standbys) — read from the
// store, never from a log.
//
// It fails closed (Repair 2, RS-1): a store read that failed (anything
// but "absent") is an error, and the builder then builds nothing.
func (h ftHost) Deny() ([]string, error) {
	st := h.c.ftStore()
	set := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len(s) >= 4 {
			set[strings.ToLower(s)] = true
		}
	}
	rows, err := st.ListRoutes()
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		ftDenyJSON([]byte(r.FamilySpecificConfigJSON), add)
		ftDenyString(r.MasqueEndpoint, add)
		for _, k := range []string{"route:" + r.RouteID, trust.RouteEndpointKey(r.RouteID), bundle.StandbyStoreKey(r.RouteID)} {
			b, err := st.GetSecret(k)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			ftDenyJSON(b, add)
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

var (
	reFTHostname = regexp.MustCompile(`^([A-Za-z0-9-]{1,63}\.)+([A-Za-z]{2,24}|[Xx][Nn]--[A-Za-z0-9-]{1,59})\.?$`)
	reFTCat      = regexp.MustCompile(`^[a-z0-9_]{0,32}$`)
)

// ftDenyCred: the members whose value is a route credential or a path
// on the relay. Their values join the deny set WHATEVER their shape (a
// short id, a bare user name or an ss-2022 key has no shape §3.5 rule 2
// knows), when at least ftDenyCredMin long — shorter ones would match
// closed words, and a withheld closed word refuses the whole bundle.
var ftDenyCred = map[string]bool{
	"uuid": true, "password": true, "username": true, "user": true, "short_id": true, "short_ids": true,
	"public_key": true, "private_key": true, "pre_shared_key": true, "psk": true, "auth": true,
	"auth_str": true, "obfs_password": true, "path": true, "service_name": true, "host": true,
	"headers": true, "token": true, "secret": true, "key": true, "pbk": true, "sid": true,
}

const ftDenyCredMin = 6

// ftDenyJSON walks a JSON document and adds every address-shaped
// string, every credential member's value (ftDenyCred), and host:port
// for an object that names a server and a port.
func ftDenyJSON(raw []byte, add func(string)) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	var walk func(v any, cred bool)
	walk = func(v any, cred bool) {
		switch x := v.(type) {
		case map[string]any:
			var host string
			var port float64
			for k, e := range x {
				lk := strings.ToLower(k)
				if s, ok := e.(string); ok && (lk == "server" || lk == "address" || lk == "host") {
					host = s
				}
				if n, ok := e.(float64); ok && (lk == "server_port" || lk == "port") {
					port = n
				}
				walk(e, cred || ftDenyCred[lk])
			}
			if host != "" && port > 0 {
				add(net.JoinHostPort(host, strconv.Itoa(int(port))))
			}
		case []any:
			for _, e := range x {
				walk(e, cred)
			}
		case string:
			if t := strings.TrimSpace(x); cred && len(t) >= ftDenyCredMin {
				add(t)
				if p := strings.Trim(t, "/"); len(p) >= ftDenyCredMin {
					add(p) // a path, also without its slashes
				}
			}
			ftDenyString(x, add)
		}
	}
	walk(v, false)
}

// ftDenyString adds s when it is an address, a host:port, a hostname or
// a URL (its host).
func ftDenyString(s string, add func(string)) {
	s = strings.TrimSpace(s)
	if len(s) < 4 || len(s) > 512 {
		return
	}
	if u, err := url.Parse(s); err == nil && u.Scheme != "" && u.Host != "" {
		add(u.Host)
		add(u.Hostname())
		return
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		add(s)
		add(ap.Addr().String())
		return
	}
	if a, err := netip.ParseAddr(s); err == nil {
		add(a.String())
		return
	}
	if host, port, err := net.SplitHostPort(s); err == nil && port != "" && reFTHostname.MatchString(host) {
		add(s)
		add(strings.TrimSuffix(host, "."))
		return
	}
	if reFTHostname.MatchString(s) {
		add(strings.TrimSuffix(s, "."))
	}
}

// ---- the Go side of the exports (§11.1) -----------------------------------------

// FieldTestStatus is engine_fieldtest_status.
func FieldTestStatus() (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	out := map[string]any{"compiled": true, "on": false, "until": "", "queued": 0, "sent": 0,
		"last_sent": "", "last_try": "", "build": fieldtest.Sentinel}
	if s := ftSess.Load(); s != nil && s.Alive() {
		st := s.Status()
		out["on"], out["until"], out["queued"], out["sent"] = true, st.Until, st.Queued, st.Sent
		out["last_sent"], out["last_try"] = st.LastSent, st.LastTry
	}
	body, _ := json.Marshal(out)
	return string(body), nil
}

// fieldTestDiagnosticsBlock is the diagnostics blob's `field_test`.
func fieldTestDiagnosticsBlock() map[string]any {
	out := map[string]any{"compiled": true, "on": false, "until": "", "queued": 0}
	if s := ftSess.Load(); s != nil && s.Alive() {
		st := s.Status()
		out["on"], out["until"], out["queued"] = true, st.Until, st.Queued
	}
	return out
}

// FieldTestEvent is engine_fieldtest_event: 0 recorded, 1 ignored (test
// mode off), -1 malformed or unknown. It parses, hands over and returns:
// never a store or network wait.
func FieldTestEvent(raw string) (int, error) {
	c := loadedCore()
	if c == nil {
		return -1, errors.New("abi: not initialized")
	}
	ev, err := fieldtest.ParseEvent([]byte(raw), nowUTC())
	if err != nil {
		return -1, nil
	}
	switch ev.Kind {
	case ftr.LifeKindProcessStart, ftr.LifeKindVPN:
		// Every lifecycle event re-evaluates §1.1 (off this goroutine).
		c.fieldTestReevaluate("event")
	}
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return 1, nil
	}
	s.Event(ev)
	return 0, nil
}

// FieldTestReport is engine_fieldtest_report("person"). The JSON is
// {"queued","armor","chunks"} or {"refused": off|busy|too_large|error}.
// The error is non-nil only for an engine that is not initialised or a
// trigger other than "person".
func FieldTestReport(trigger string) (string, error) {
	if loadedCore() == nil {
		return "", errors.New("abi: not initialized")
	}
	if trigger != "person" {
		return "", errors.New("abi: unknown trigger")
	}
	refuse := func(w string) (string, error) {
		body, _ := json.Marshal(map[string]string{"refused": w})
		return string(body), nil
	}
	s := ftSess.Load()
	if s == nil || !s.Alive() {
		return refuse("off")
	}
	armor, n, queued, err := s.PersonReport()
	switch {
	case errors.Is(err, fieldtest.ErrOff):
		return refuse("off")
	case errors.Is(err, fieldtest.ErrBusy):
		return refuse("busy")
	case errors.Is(err, fieldtest.ErrTooLarge):
		return refuse("too_large")
	case err != nil:
		return refuse("error")
	}
	body, _ := json.Marshal(map[string]any{"queued": queued, "armor": armor, "chunks": n})
	return string(body), nil
}
