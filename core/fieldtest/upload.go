//go:build !nofieldtest

package fieldtest

// upload.go — the field-test uploader (specs/field-test-v1.md §5.1,
// §5.3–§5.5, §11.2): it sends the outbox's report parts to the report
// inbox (an Apps Script web app) through Google's front
// (core/bootstrap/front_post.go).
//
// L2 drives it: Env says which path an attempt may take and hands the
// GUARDED dialer of §5.2 (it refuses with refresh.ErrTunnelRequired the
// moment its path is no longer allowed, re-checked on every dial);
// Queue is the outbox and the persisted attempt counts. This file owns
// the attempt itself:
//
//   - shape: at most 16 parts / 512 KiB, in the order Queue.Due gives
//     (L2 puts the parts of `reconnected` reports first, then the oldest
//     report first, parts in index order); one connection, fronted
//     first, plus at most one plain connection after a NETWORK failure,
//     within the route's budget (≤ 2);
//   - time: 30 s per POST, 90 s per attempt (a recovery slot: 30 s in
//     all);
//   - limits: ≤ 6 attempts an hour, ≤ 48 a day (Queue.NoteAttempt /
//     AttemptsSince, persisted by L2); an in-memory backoff of 1, 5, 15,
//     60, 60… minutes (±20 %) after an attempt that delivered nothing,
//     reset by any `ok`; 60 minutes after quota/full/busy/refused;
//   - answers (§7.2): ok → Acked; too_large/malformed → Drop that report
//     and go on; quota/full/busy/refused → stop; revoked → stop,
//     Queue.Revoked (called on its own goroutine), and this uploader
//     sends nothing more;
//   - one Attempt record per attempt and per (rate-limited) skip: the
//     control signal of §5.5.
//
// A refused guarded dial ends the attempt (answer tunnel_required); it
// never falls through to another path or to the plain connection.
//
// Nothing here is logged; no error carries the URL, slot, token or
// body. Every goroutine runs under recover(): a panic makes the
// uploader inert for the rest of the process and calls the OnPanic
// hook (L2 turns test mode off there, §3.10).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"daal/bundle-go/fieldtestreport"
	"daal/core/bootstrap"
	"daal/core/refresh"
)

// DropTarget is the tester's inbox: the /exec URL, the slot and its
// token (§1.2, from the tester member).
type DropTarget struct{ URL, Slot, Tok string }

// Part is one queued report part: RID the outbox id (16 base64url), I
// its 1-based index of N (the body's "i" and "n", §7.2), Data the
// sealed bytes (≤ 32 KiB).
type Part struct {
	RID  string
	I, N int
	Data []byte
}

// Queue is the outbox (L2).
type Queue interface {
	// Due returns at most maxParts not-yet-acked parts of at most
	// maxBytes of Data in all, in sending order (§5.3).
	Due(maxParts, maxBytes int) []Part
	Acked(rid string, i int)
	Drop(rid, why string)
	Revoked()
	NoteAttempt(at time.Time)      // persisted (fieldtest-state)
	AttemptsSince(t time.Time) int // for the 6/h, 48/day limits
}

// Route is the path an attempt may take. Path: tunnel|direct|recovery.
// Dialer is the GUARDED dialer of §5.2 (L2 builds it). Conns is the
// connection budget (≤ 2: fronted, then plain).
type Route struct {
	Dialer bootstrap.Dialer
	Path   string
	Conns  int
}

// Env is the engine side the uploader asks at every wake.
type Env interface {
	// Route returns the route, or "" and a skip reason (§5.2:
	// lifeline_strict, tunnel_required, quiet words). It is called on
	// every wake, including the 5-minute one.
	Route() (Route, string)
	Facts() (netKind string, validated *bool)
}

// quietWords are Env.Route's skip reasons that last a short while (a
// pass, the 30 s after one, the network test, the route's liveness
// check, a recovery walk). A wake that meets one asks again
// UploadQuietRetry later while something is due (§5.1).
var quietWords = map[string]bool{"pass": true, "settle": true, "net_test": true, "check": true, "recovery": true}

// Leg is one connection of an attempt (§5.5).
type Leg = fieldtestreport.Leg

// Attempt is one Upload record (§5.5): the bundle's Upload type, so L2
// stores it as it is.
type Attempt = fieldtestreport.Upload

// The attempt's shape, times and limits (§5.3, §5.4).
const (
	UploadMaxParts        = 16
	UploadMaxBytes        = 512 << 10
	UploadPostTimeout     = 30 * time.Second
	UploadAttemptTimeout  = 90 * time.Second
	UploadRecoveryTimeout = 30 * time.Second
	UploadPerHour         = 6
	UploadPerDay          = 48
	// UploadStopWait: no attempt for this long after quota, full,
	// busy or refused.
	UploadStopWait = 60 * time.Minute
	// UploadTick: the uploader wakes at least this often.
	UploadTick = 5 * time.Minute
	// UploadSkipEvery: at most one `skipped` record this often.
	UploadSkipEvery = 10 * time.Minute
	// UploadQuietRetry: after a wake that found the engine quiet for a
	// short while (quietWords), the uploader asks again this much later
	// while something is due, not only at the next UploadTick. Each
	// retry in a row waits twice as long (30 s, 1, 2, 4 min); one that
	// would wait UploadTick or more is not asked (the tick comes
	// anyway). A quiet that lasts (a long pass in a blackout, a network
	// test that never ends) costs four extra wakes, not two an hour.
	UploadQuietRetry = 30 * time.Second

	// inboxMaxBody / inboxMaxB64: the inbox's own size checks (§7.2
	// rule 1 and 2); a part over them is dropped here, unsent.
	inboxMaxBody = 48000
	inboxMaxB64  = 44000
)

// uploadBackoff is the wait after an attempt that delivered nothing;
// the last step repeats.
var uploadBackoff = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 60 * time.Minute}

// Answer words of an Attempt (besides the inbox's own, §7.2).
const (
	AnswerOK             = "ok"
	AnswerTunnelRequired = "tunnel_required" // the guarded dialer refused
	AnswerNetwork        = "network"         // dial, TLS, HTTP/2 failure
	AnswerTimeout        = "timeout"
	AnswerHTTP           = "http"       // a status other than 200 (see the leg's http)
	AnswerRedirect       = "redirect"   // a refused or second redirect
	AnswerTooLong        = "too_long"   // an answer over 4 KiB
	AnswerBadAnswer      = "bad_answer" // not the inbox's JSON (an HTML page)
	AnswerCancelled      = "cancelled"  // stopped, quiesced, or the caller's context ended
)

// inboxAnswers are the inbox's error words (§7.2). `drive` (Drive
// refused the write, or setup() never ran) is recorded as itself, so the
// control signal points at the inbox's Drive, not at a page or a front.
var inboxAnswers = map[string]bool{
	"too_large": true, "malformed": true, "refused": true, "revoked": true,
	"busy": true, "quota": true, "full": true, "drive": true,
}

var reB64URL = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func b64urlLen(s string, n int) bool { return len(s) == n && reB64URL.MatchString(s) }

// postConn is one open connection (bootstrap.PostSession; a fake in
// tests).
type postConn interface {
	Post(ctx context.Context, body []byte) ([]byte, bootstrap.PostTrace, error)
	Close()
}

type openFunc func(ctx context.Context, url string, d bootstrap.Dialer, timeout time.Duration, fronted bool, opts bootstrap.FrontOptions) (postConn, bootstrap.PostTrace, error)

func openPost(ctx context.Context, url string, d bootstrap.Dialer, timeout time.Duration, fronted bool, opts bootstrap.FrontOptions) (postConn, bootstrap.PostTrace, error) {
	s, tr, err := bootstrap.OpenAppsScriptPost(ctx, url, d, timeout, fronted, opts)
	if err != nil {
		return nil, tr, err
	}
	return s, tr, nil
}

// Uploader sends the outbox. Make one per ON period (NewUploader, then
// Start); Stop ends it for good.
type Uploader struct {
	env Env
	q   Queue
	t   DropTarget
	rec func(Attempt)

	// Seams (tests).
	now     func() time.Time
	jitter  func() float64 // in [0, 1)
	open    openFunc
	netFail func(error) bool // a NETWORK failure (a plain attempt may follow)
	opts    bootstrap.FrontOptions
	// quietRetry / quietCap: UploadQuietRetry and UploadTick (tests
	// shorten them).
	quietRetry time.Duration
	quietCap   time.Duration
	// quietStreak: quiet retries asked in a row (loop goroutine only).
	quietStreak int

	ctx    context.Context // ends at Stop
	cancel context.CancelFunc
	kickCh chan struct{}
	done   chan struct{}

	// attemptMu is held for the whole of an attempt: one at a time.
	attemptMu sync.Mutex
	// inCallback is set while the loop goroutine runs rec, so a Stop
	// called from there does not wait for itself.
	inCallback atomic.Bool

	mu         sync.Mutex
	started    bool
	stopped    bool
	dead       bool // revoked, a panic, or no usable target
	inflight   context.CancelFunc
	quiesceGen uint64 // counts Quiesce calls: an attempt decided before one is cancelled
	// wakeAt / wakeLate: the earliest and the latest pending kick. Every
	// kick is honoured (§5.1): when wakeAt fires, a later kick still
	// pending becomes the next wakeAt. (A kick between the two is
	// covered by the later one: the wake it asked for comes, later.)
	wakeAt     time.Time
	wakeLate   time.Time
	backoffIdx int
	notBefore  time.Time
	lastSkip   time.Time
	onPanic    func()
}

// NewUploader makes an uploader for target t; rec gets every Attempt
// record and must return at once (§3.10: a non-blocking hand-off). A
// Stop or Quiesce called from inside rec does not wait. A target whose
// URL, slot or token is not of the inbox's shape makes an uploader that
// never sends.
func NewUploader(env Env, q Queue, t DropTarget, rec func(Attempt)) *Uploader {
	ctx, cancel := context.WithCancel(context.Background())
	u := &Uploader{
		env: env, q: q, t: t, rec: rec,
		now:        time.Now,
		jitter:     rand.Float64,
		open:       openPost,
		netFail:    bootstrap.PostNetworkFailure,
		quietRetry: UploadQuietRetry,
		quietCap:   UploadTick,
		ctx:        ctx,
		cancel:     cancel,
		kickCh:     make(chan struct{}, 1),
		done:       make(chan struct{}),
	}
	if !bootstrap.AppsScriptExecURLOK(t.URL) || !b64urlLen(t.Slot, 11) || !b64urlLen(t.Tok, 22) {
		u.dead = true
	}
	return u
}

// SetFrontOptions replaces the front's options (tests and the rig: a
// fake front's roots). Call before Start.
func (u *Uploader) SetFrontOptions(o bootstrap.FrontOptions) {
	u.mu.Lock()
	u.opts = o
	u.mu.Unlock()
}

// OnPanic sets f, called (on its own goroutine) once if an uploader
// goroutine panics; the uploader is inert from then on.
func (u *Uploader) OnPanic(f func()) {
	u.mu.Lock()
	u.onPanic = f
	u.mu.Unlock()
}

// Start starts the uploader's goroutine. A second Start, or a Start
// after Stop, does nothing.
func (u *Uploader) Start() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.started || u.stopped {
		return
	}
	u.started = true
	go u.loop()
}

// Stop ends the uploader: it cancels an attempt in flight (the loop's
// or a RunOnce) and waits (at most 3 s) for it to return. No attempt
// starts after Stop was called.
func (u *Uploader) Stop() {
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	u.stopped = true
	started := u.started
	if u.inflight != nil {
		u.inflight()
	}
	u.mu.Unlock()
	u.cancel()
	if u.inCallback.Load() {
		return
	}
	deadline := time.After(3 * time.Second)
	if started {
		select {
		case <-u.done:
		case <-deadline:
			return
		}
	}
	u.waitIdle(deadline)
}

// Quiesce cancels an attempt in flight (a connect pass or a network test
// is starting) and waits for it to return, at most 2 s. The uploader
// goes on; its next wake asks Env again.
func (u *Uploader) Quiesce() {
	u.mu.Lock()
	u.quiesceGen++
	if u.inflight != nil {
		u.inflight()
	}
	u.mu.Unlock()
	if u.inCallback.Load() {
		return
	}
	u.waitIdle(time.After(2 * time.Second))
}

// waitIdle waits until no attempt holds attemptMu, or deadline.
func (u *Uploader) waitIdle(deadline <-chan time.Time) {
	idle := make(chan struct{})
	go func() {
		u.attemptMu.Lock()
		u.attemptMu.Unlock()
		close(idle)
	}()
	select {
	case <-idle:
	case <-deadline:
	}
}

// Kick asks for a wake after the given delay (30 s after a report is
// queued, a pass ends, host facts turn validated). The uploader wakes at
// the earliest pending kick and again at the latest one: a later kick is
// never dropped for an earlier one. (It was: a kick 30 s after test mode
// turned on swallowed the kicks of the pass that ended a moment later
// and of the reports it queued; that wake met the pass's 30 s of quiet
// and the next came 5 minutes on.)
func (u *Uploader) Kick(after time.Duration) {
	if after < 0 {
		after = 0
	}
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return
	}
	at := time.Now().Add(after)
	if u.wakeAt.IsZero() || at.Before(u.wakeAt) {
		u.wakeAt = at
	}
	if at.After(u.wakeLate) {
		u.wakeLate = at
	}
	u.mu.Unlock()
	select {
	case u.kickCh <- struct{}{}:
	default:
	}
}

// RunOnce is the recovery-window slot (§5.2): ONE attempt on route r
// (path recovery: 30 s in all; budget r.Conns), now, under ctx (L2
// passes the ticket's cancel-only context). It honours the backoff and
// the hourly and daily limits, never waits for another attempt, and
// returns a `skipped` Attempt (not recorded) when it made none:
// why stopped, budget, backoff, limit, busy or nothing_due. An attempt
// it makes is recorded through rec, as the loop's are.
func (u *Uploader) RunOnce(ctx context.Context, r Route) (out Attempt) {
	start := u.now()
	gen := u.gen()
	defer func() {
		if p := recover(); p != nil {
			u.die()
			out = u.skipped(start, "internal")
		}
	}()
	if u.isOff() {
		return u.skipped(start, "stopped")
	}
	if r.Conns < 1 || r.Dialer == nil || !routePathOK(r.Path) {
		return u.skipped(start, "budget")
	}
	if u.backingOff(start) {
		return u.skipped(start, "backoff")
	}
	if !u.limitsOK(start) {
		return u.skipped(start, "limit")
	}
	if !u.attemptMu.TryLock() {
		return u.skipped(start, "busy")
	}
	total := UploadAttemptTimeout
	if r.Path == "recovery" {
		total = UploadRecoveryTimeout
	}
	a, made := func() (Attempt, bool) {
		defer u.attemptMu.Unlock()
		if u.isOff() {
			return u.skipped(start, "stopped"), false
		}
		actx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(u.ctx, cancel)
		defer stop()
		return u.attempt(actx, r, total, start, gen)
	}()
	if !made {
		return a
	}
	u.record(a)
	return a
}

// loop is the uploader's goroutine: it wakes on a kick, on the backoff
// timer and every UploadTick.
func (u *Uploader) loop() {
	defer close(u.done)
	defer func() {
		if p := recover(); p != nil {
			u.die()
		}
	}()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	lastWake := time.Now()
	for {
		next := lastWake.Add(UploadTick)
		u.mu.Lock()
		if !u.wakeAt.IsZero() && u.wakeAt.Before(next) {
			next = u.wakeAt
		}
		if nb := u.notBefore; !nb.IsZero() && nb.After(time.Now()) && nb.Before(next) {
			next = nb
		}
		u.mu.Unlock()
		timer.Reset(max(time.Until(next), 0))
		select {
		case <-u.ctx.Done():
			return
		case <-u.kickCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-timer.C:
		}
		now := time.Now()
		u.mu.Lock()
		if !u.wakeAt.IsZero() && !now.Before(u.wakeAt) {
			// This wake answers every kick due by now; a later one
			// still pending is the next.
			u.wakeAt = time.Time{}
			if u.wakeLate.After(now) {
				u.wakeAt = u.wakeLate
			} else {
				u.wakeLate = time.Time{}
			}
		}
		u.mu.Unlock()
		lastWake = now
		u.wake()
	}
}

// wake is one decision (§5.2's order is Env's; the limits and the
// backoff are here) and, when allowed, one attempt.
func (u *Uploader) wake() {
	if u.isOff() {
		return
	}
	gen := u.gen()
	r, why := u.env.Route()
	now := u.now()
	if why == "" && (r.Conns < 1 || r.Dialer == nil || !routePathOK(r.Path)) {
		why = "no_route"
	}
	if why != "" {
		u.skip(now, why)
		u.quietRetryAfter(why)
		return
	}
	u.quietStreak = 0
	if u.backingOff(now) {
		return
	}
	if !u.limitsOK(now) {
		u.skip(now, "limit")
		return
	}
	a, made := func() (Attempt, bool) {
		u.attemptMu.Lock()
		defer u.attemptMu.Unlock()
		if u.isOff() {
			return Attempt{}, false
		}
		return u.attempt(u.ctx, r, UploadAttemptTimeout, now, gen)
	}()
	if made {
		u.recordFromLoop(a)
	}
}

// quietRetryAfter: a wake skipped for why. A short quiet ends soon and
// nothing else may kick when it does (a liveness check, a network test
// that queued nothing): while a part is due, ask again then, not at the
// next 5-minute tick — 30 s, then twice as long each time in a row,
// never UploadTick or more. Any other answer ends the streak. Loop
// goroutine only.
func (u *Uploader) quietRetryAfter(why string) {
	if !quietWords[why] || len(u.q.Due(1, UploadMaxBytes)) == 0 {
		u.quietStreak = 0
		return
	}
	d := u.quietRetry << min(u.quietStreak, 20)
	if d <= 0 || d >= u.quietCap {
		return
	}
	u.quietStreak++
	u.Kick(d)
}

func routePathOK(p string) bool { return p == "tunnel" || p == "direct" || p == "recovery" }

// skip records a `skipped` decision, at most once per UploadSkipEvery,
// and only when something is waiting to be sent.
func (u *Uploader) skip(now time.Time, why string) {
	u.mu.Lock()
	recent := !u.lastSkip.IsZero() && now.Sub(u.lastSkip) < UploadSkipEvery && !now.Before(u.lastSkip)
	u.mu.Unlock()
	if recent || len(u.q.Due(1, UploadMaxBytes)) == 0 {
		return
	}
	u.mu.Lock()
	u.lastSkip = now
	u.mu.Unlock()
	u.recordFromLoop(u.skipped(now, why))
}

func (u *Uploader) skipped(at time.Time, why string) Attempt {
	nk, v := u.env.Facts()
	return Attempt{
		At: fieldtestreport.Time(at), Path: "skipped", Why: why,
		NetKind: nk, Validated: v,
		Front: Leg{Redirect: "none"},
	}
}

func (u *Uploader) gen() uint64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.quiesceGen
}

func (u *Uploader) isOff() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.stopped || u.dead
}

func (u *Uploader) backingOff(now time.Time) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return !u.notBefore.IsZero() && now.Before(u.notBefore)
}

func (u *Uploader) limitsOK(now time.Time) bool {
	return u.q.AttemptsSince(now.Add(-time.Hour)) < UploadPerHour &&
		u.q.AttemptsSince(now.Add(-24*time.Hour)) < UploadPerDay
}

func (u *Uploader) record(a Attempt) {
	if u.rec != nil {
		u.rec(a)
	}
}

// recordFromLoop is record on the loop goroutine: a Stop from inside
// rec must not wait for the loop.
func (u *Uploader) recordFromLoop(a Attempt) {
	u.inCallback.Store(true)
	defer u.inCallback.Store(false)
	u.record(a)
}

func (u *Uploader) die() {
	u.mu.Lock()
	u.dead = true
	f := u.onPanic
	u.onPanic = nil
	u.mu.Unlock()
	if f != nil {
		go func() {
			defer func() { _ = recover() }()
			f()
		}()
	}
}

// uploadBody is the anonymous doPost body (§7.2), fields in its order.
type uploadBody struct {
	V int    `json:"v"`
	S string `json:"s"`
	K string `json:"k"`
	R string `json:"r"`
	I int    `json:"i"`
	N int    `json:"n"`
	B string `json:"b"`
}

// body builds a part's POST body, or the word it is dropped with.
func (u *Uploader) body(p Part) ([]byte, string) {
	if !b64urlLen(p.RID, 16) || p.I < 1 || p.I > p.N || p.N > 8 || len(p.Data) == 0 {
		return nil, "malformed"
	}
	b := base64.StdEncoding.EncodeToString(p.Data)
	if len(b) > inboxMaxB64 {
		return nil, "too_large"
	}
	out, err := json.Marshal(uploadBody{V: 1, S: u.t.Slot, K: u.t.Tok, R: p.RID, I: p.I, N: p.N, B: b})
	if err != nil {
		return nil, "malformed"
	}
	if len(out) > inboxMaxBody || len(out) > bootstrap.AppsScriptPostMaxBody {
		return nil, "too_large"
	}
	return out, ""
}

// inboxAnswer reads the inbox's answer: ok, one of its error words, or
// bad_answer.
func inboxAnswer(b []byte) string {
	var a struct {
		OK    *bool  `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(b, &a); err != nil || a.OK == nil {
		return AnswerBadAnswer
	}
	if *a.OK {
		return AnswerOK
	}
	if inboxAnswers[a.Error] {
		return a.Error
	}
	return AnswerBadAnswer
}

func legOf(tr bootstrap.PostTrace) Leg {
	l := Leg{
		Dial: tr.Dial, DialMs: tr.DialMs, TLS: tr.TLS, TLSMs: tr.TLSMs,
		HTTP: tr.HTTP, Redirect: tr.Redirect, Ms: tr.Ms,
	}
	if l.Redirect == "" {
		l.Redirect = "none"
	}
	if l.HTTP < 0 || l.HTTP > 999 {
		l.HTTP = 0
	}
	return l
}

// errAnswer is the Attempt's answer for a failed open or POST. ctx is
// the attempt's context: cancelled (not timed out) means Stop, Quiesce
// or the caller ended it.
func errAnswer(err error, ctx context.Context) string {
	switch {
	case errors.Is(err, refresh.ErrTunnelRequired):
		return AnswerTunnelRequired
	case errors.Is(ctx.Err(), context.Canceled):
		return AnswerCancelled
	case errors.Is(err, bootstrap.ErrResponseTooLarge):
		return AnswerTooLong
	case errors.Is(err, bootstrap.ErrFrontRefused):
		return AnswerHTTP
	case errors.Is(err, context.DeadlineExceeded):
		return AnswerTimeout
	}
	return AnswerNetwork
}

// attempt is one attempt on r within total, started at start. made is
// false when nothing was due (no record, nothing counted). gen is the
// Quiesce count when the attempt was decided.
func (u *Uploader) attempt(parent context.Context, r Route, total time.Duration, start time.Time, gen uint64) (Attempt, bool) {
	t0 := time.Now()
	parts := u.q.Due(UploadMaxParts, UploadMaxBytes)
	// The shape holds whatever Due returned.
	n, size := 0, 0
	for n < len(parts) && n < UploadMaxParts && size+len(parts[n].Data) <= UploadMaxBytes {
		size += len(parts[n].Data)
		n++
	}
	parts = parts[:n]

	// Bodies first: a part the inbox would refuse is dropped here,
	// unsent, with the word the inbox would answer.
	type item struct {
		p    Part
		body []byte
	}
	var items []item
	dropped := map[string]bool{}
	for _, p := range parts {
		if dropped[p.RID] {
			continue
		}
		b, why := u.body(p)
		if why != "" {
			u.q.Drop(p.RID, why)
			dropped[p.RID] = true
			continue
		}
		items = append(items, item{p, b})
	}
	var kept []item
	for _, it := range items {
		if !dropped[it.p.RID] {
			kept = append(kept, it)
		}
	}
	if len(kept) == 0 {
		return u.skipped(start, "nothing_due"), false
	}

	ctx, cancel := context.WithTimeout(parent, total)
	defer cancel()
	u.mu.Lock()
	u.inflight = cancel
	if u.quiesceGen != gen {
		// A Quiesce came after this attempt was decided.
		cancel()
	}
	opts := u.opts
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.inflight = nil
		u.mu.Unlock()
	}()

	nk, v := u.env.Facts()
	a := Attempt{
		At: fieldtestreport.Time(start), Path: r.Path,
		NetKind: nk, Validated: v,
		Front: Leg{Redirect: "none"},
	}
	u.q.NoteAttempt(start)
	budget := min(r.Conns, 2)

	var (
		sess      postConn
		onPlain   bool
		answer    string
		stopWait  bool
		revoked   bool
		guardStop bool
	)
	setLeg := func(tr bootstrap.PostTrace) {
		l := legOf(tr)
		if onPlain {
			a.Plain = &l
		} else {
			a.Front = l
		}
	}
	open := func(fronted bool) error {
		a.Conns++
		onPlain = !fronted
		setup := UploadPostTimeout
		if dl, ok := ctx.Deadline(); ok {
			setup = min(setup, time.Until(dl))
		}
		s, tr, err := u.open(ctx, u.t.URL, r.Dialer, setup, fronted, opts)
		if err != nil && errors.Is(err, refresh.ErrTunnelRequired) {
			tr.Dial = "local_blocked"
		}
		setLeg(tr)
		if err != nil {
			return err
		}
		sess = s
		return nil
	}
	// mayFallBack: one plain connection after a NETWORK failure of the
	// fronted one, within the budget and the time; never after a
	// refused guarded dial.
	mayFallBack := func(err error) bool {
		return !onPlain && budget >= 2 && ctx.Err() == nil &&
			u.netFail(err) && !errors.Is(err, refresh.ErrTunnelRequired)
	}

	err := open(true)
	if err != nil && mayFallBack(err) {
		err = open(false)
	}
	if err != nil {
		answer = errAnswer(err, ctx)
		guardStop = answer == AnswerTunnelRequired
	} else {
		for i := 0; i < len(kept); i++ {
			it := kept[i]
			if dropped[it.p.RID] {
				continue
			}
			pctx, pcancel := context.WithTimeout(ctx, UploadPostTimeout)
			ans, tr, perr := sess.Post(pctx, it.body)
			pcancel()
			a.PartsSent++
			a.Bytes += len(it.body)
			setLeg(tr)
			if perr != nil {
				if mayFallBack(perr) {
					sess.Close()
					sess = nil
					oerr := open(false)
					if oerr == nil {
						i-- // the same part, on the plain connection
						continue
					}
					perr = oerr
				}
				answer = errAnswer(perr, ctx)
				if answer == AnswerHTTP && tr.Redirect == "refused" {
					answer = AnswerRedirect
				}
				guardStop = answer == AnswerTunnelRequired
				break
			}
			answer = inboxAnswer(ans)
			switch answer {
			case AnswerOK:
				u.q.Acked(it.p.RID, it.p.I)
				a.PartsOK++
				continue
			case "too_large", "malformed":
				u.q.Drop(it.p.RID, answer)
				dropped[it.p.RID] = true
				continue
			case "quota", "full", "refused":
				stopWait = true
			case "busy":
				// The script lock was held (a Publisher fetch can hold it
				// for a while): the ordinary backoff, not an hour.
			case "revoked":
				revoked = true
			}
			break
		}
	}
	if sess != nil {
		sess.Close()
	}
	a.Answer = answer
	a.TotalMs = int(time.Since(t0).Milliseconds())

	u.settle(a, start, stopWait, revoked, guardStop)
	return a, true
}

// settle updates the backoff after an attempt and acts on `revoked`.
func (u *Uploader) settle(a Attempt, now time.Time, stopWait, revoked, guardStop bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case a.PartsOK > 0:
		u.backoffIdx = 0
		u.notBefore = time.Time{}
	case guardStop || a.Answer == AnswerCancelled:
		// Not a delivery failure: the path closed, or someone
		// stopped us. The next wake asks Env again.
	default:
		d := uploadBackoff[min(u.backoffIdx, len(uploadBackoff)-1)]
		d = time.Duration(float64(d) * (0.8 + 0.4*u.jitter()))
		u.notBefore = now.Add(d)
		if u.backoffIdx < len(uploadBackoff)-1 {
			u.backoffIdx++
		}
	}
	if stopWait {
		if w := now.Add(UploadStopWait); w.After(u.notBefore) {
			u.notBefore = w
		}
	}
	if revoked {
		u.dead = true
		q := u.q
		go func() {
			defer func() { _ = recover() }()
			q.Revoked()
		}()
	}
}
