package engine

// THE STALL SIGNAL (wave 10, DEAD-RELAY-3MIN; wave 11, GIVEBACK-STALL-MISSED).
//
// A connected route is proved again every LivenessInterval (3 min ±25 %)
// and at once on a network change. A relay that dies under a connected
// phone was therefore noticed up to four minutes late: on the phone walk
// of 2026-12-12 it was powered off at 21:05:38 and the engine found out
// at 21:08:42, while every app on the phone sent into a tunnel that
// answered nothing.
//
// What tells it sooner costs nothing on the wire: the person's own
// traffic. The tunnel's instance sees every app connection it routes to
// the active outbound and every byte that comes back on one, and every
// DNS query it carries there (UDP port 53, and each write on a TCP
// connection to port 53 or 853, where Android's Private DNS keeps one
// connection for many queries) and every answer. "The apps
// sent, and for StallAfter nothing at all came back on any connection"
// is the stall. It covers every family, the multiplexed ones included:
// on a dead relay a new app connection opens a stream on a dead mux
// session, the "dial" succeeds, the app writes, and nothing returns. An
// app whose names are not cached fails at DNS on a dead relay and opens
// no connection at all; its unanswered queries are what the watch sees.
//
// FRESH OR NOT. A stall is Fresh when at least StallFreshOpens app
// connections or DNS queries were opened after the instance's latest
// passing proof STARTED and after anything last came back, and none was
// answered: no check has vouched for this silence. A stall that is not
// fresh may be the same silence a passing check already looked at (an
// app's long poll, a preconnect that never writes, a retry to a host the
// relay cannot reach). The ABI's liveness loop holds back stalls that
// are not fresh after false ones (route_check.go stallHold); a fresh one
// is checked through that hold. A pass from before the relay died never
// vouches for a silence that began after it (the give-back walk of
// 2026-12-13: a hold from earlier false stalls kept the loss unseen for
// 3 min 20 s).
//
// The stall does not decide anything. It asks the ABI's liveness loop
// for a check now (core/abi route_check.go); the check, with its confirm
// five seconds later, is what moves the automatic connect. A stall on a
// healthy route costs one check — two TLS handshakes — and at most one
// per StallGap. Nothing is sent by the watch itself, and an idle phone
// holds no timer at all.

import (
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// StallAfter: how long the apps' requests may go without a single
	// byte back before the route is checked.
	StallAfter = 10 * time.Second
	// StallGap: at most one stall per this long (±StallGapJitter), so a
	// healthy route with one-way traffic costs a check a minute at the
	// very most. The ABI's liveness loop holds stalls back for longer
	// still after a stall-started check found the route carrying
	// (route_check.go stallHold).
	StallGap = 60 * time.Second
	// StallGapJitter: the gap is never the same twice, so the checks a
	// stall starts are not a metronome an observer of the relay's traffic
	// could key on (the same rule as LivenessJitter).
	StallGapJitter = 0.25
	// StallFreshOpens: how many app connections or DNS queries, opened
	// since the latest passing proof and since anything last came back,
	// make a stall Fresh. Two: one alone is too often an app's own
	// single retry.
	StallFreshOpens = 2
)

// Stall is one stall signal.
type Stall struct {
	// Fresh: no passing proof covers this silence (see FRESH OR NOT
	// above). The liveness loop checks a fresh stall through the hold
	// earlier false stalls set.
	Fresh bool
}

// stallWatch turns "requested" and "answered" into at most one fire()
// per stall. request and answered are called on every read and write
// of every app connection, so they are one or two atomic loads when
// nothing changes.
type stallWatch struct {
	// pendingSince: unix nanos of the first request not followed by any
	// byte back; 0 = none.
	pendingSince atomic.Int64
	// openedTotal counts the app connections and DNS queries opened
	// (open). openedAtAnswer is its value when something last came
	// back; openedAtProof its value when the latest passing proof
	// started (provedUpTo). Each is a snapshot of openedTotal, so
	// neither is ever above it (see fresh for the load order).
	openedTotal, openedAtAnswer, openedAtProof atomic.Uint64

	mu    sync.Mutex
	timer *time.Timer
	armed bool
	// closed: the instance is gone; nothing fires any more.
	closed bool
	// quietUntil: unix nanos before which no stall fires (StallGap).
	// freshQuietUntil: the same for fresh stalls, set by fresh ones
	// only, so a false stall's gap never delays a fresh one.
	quietUntil, freshQuietUntil int64

	after, gap time.Duration
	// fire is called with mu held and must not block.
	fire func(Stall)
	now  func() time.Time
}

func newStallWatch(after, gap time.Duration, fire func(Stall)) *stallWatch {
	return &stallWatch{after: after, gap: gap, fire: fire, now: time.Now}
}

// open: an app connection was opened, or an app sent a DNS query.
func (w *stallWatch) open() {
	w.openedTotal.Add(1)
	w.request()
}

// request: an app sent bytes on a connection (open: it opened one).
func (w *stallWatch) request() {
	if w.pendingSince.Load() != 0 {
		return
	}
	if !w.pendingSince.CompareAndSwap(0, w.now().UnixNano()) {
		return
	}
	w.mu.Lock()
	if !w.armed && !w.closed {
		w.armed = true
		w.timer = time.AfterFunc(w.after, w.tick)
	}
	w.mu.Unlock()
}

// answered: bytes came back to an app. The timer is left alone; tick
// reads pendingSince again.
func (w *stallWatch) answered() {
	if t := w.openedTotal.Load(); w.openedAtAnswer.Load() != t {
		w.openedAtAnswer.Store(t)
	}
	if w.pendingSince.Load() != 0 {
		w.pendingSince.Store(0)
	}
}

// proofMark: the value to give provedUpTo if the proof that is about to
// start passes. Taken at the START: what was opened while the proof ran
// is not vouched for by it.
func (w *stallWatch) proofMark() uint64 { return w.openedTotal.Load() }

// provedUpTo: a proof that started at mark (proofMark) passed. The
// connections and queries opened before it are vouched for: the relay
// answered after they were sent. Never moves backwards.
func (w *stallWatch) provedUpTo(mark uint64) {
	for {
		cur := w.openedAtProof.Load()
		if mark <= cur || w.openedAtProof.CompareAndSwap(cur, mark) {
			return
		}
	}
}

// fresh: were at least StallFreshOpens connections or queries opened
// since the latest passing proof started and since anything came back?
func (w *stallWatch) fresh() bool {
	// The snapshots first, then the total: the total only grows, so
	// neither difference can go below zero.
	atAnswer, atProof := w.openedAtAnswer.Load(), w.openedAtProof.Load()
	total := w.openedTotal.Load()
	return min(total-atAnswer, total-atProof) >= StallFreshOpens
}

func (w *stallWatch) tick() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.armed, w.timer = false, nil
	if w.closed {
		return
	}
	since := w.pendingSince.Load()
	if since == 0 {
		// Answered since: nothing is waiting. The next request arms
		// a new timer.
		return
	}
	now := w.now().UnixNano()
	fresh := w.fresh()
	gapEnd := w.quietUntil
	if fresh {
		gapEnd = w.freshQuietUntil
	}
	due := max(since+int64(w.after), gapEnd)
	if now < due {
		next := time.Duration(due - now)
		if !fresh && next > w.after {
			// Inside a false stall's gap: look again sooner, the
			// silence may turn fresh (more opens, none answered).
			next = w.after
		}
		w.armed = true
		w.timer = time.AfterFunc(next, w.tick)
		return
	}
	q := now + int64(float64(w.gap)*(1-StallGapJitter+2*StallGapJitter*rand.Float64()))
	w.quietUntil = q
	if fresh {
		w.freshQuietUntil = q
	}
	// This stall is spent: the next request starts a new one.
	w.pendingSince.CompareAndSwap(since, 0)
	w.fire(Stall{Fresh: fresh})
}

// close ends the watch: the timer stops and nothing fires again.
func (w *stallWatch) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.armed = false
}

// hasTimer: is a timer pending? (tests: an idle watch holds none.)
func (w *stallWatch) hasTimer() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.armed
}

// StallNotifier is a Driver whose running instance can say that the
// apps' traffic has stopped coming back (see THE STALL SIGNAL above).
// At most one signal is buffered; a reader that was busy finds the
// latest one waiting, never a queue.
type StallNotifier interface {
	Stalls() <-chan Stall
}

func (s *Stub) stallCh() chan Stall {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stall == nil {
		s.stall = make(chan Stall, 1)
	}
	return s.stall
}

// Stalls implements StallNotifier.
func (s *Stub) Stalls() <-chan Stall { return s.stallCh() }

// SignalStall reports a stall that is not fresh. Never blocks.
func (s *Stub) SignalStall() { s.SignalStallInfo(Stall{}) }

// SignalStallInfo reports a stall. Never blocks: a signal already
// waiting is replaced by this newer one (what the watch knows now).
func (s *Stub) SignalStallInfo(st Stall) {
	ch := s.stallCh()
	select {
	case ch <- st:
		return
	default:
	}
	select {
	case <-ch:
	default:
	}
	select {
	case ch <- st:
	default:
	}
}

// DrainStalls drops a signal nobody has read: it was about an instance
// that is gone.
func (s *Stub) DrainStalls() {
	select {
	case <-s.stallCh():
	default:
	}
}
