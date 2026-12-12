package engine

// THE STALL SIGNAL (wave 10, DEAD-RELAY-3MIN).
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
// the active outbound and every byte that comes back on one. "The apps
// sent, and for StallAfter nothing at all came back on any connection"
// is the stall. It covers every family, the multiplexed ones included:
// on a dead relay a new app connection opens a stream on a dead mux
// session, the "dial" succeeds, the app writes, and nothing returns.
//
// The stall does not decide anything. It asks the ABI's liveness loop
// for a check now (core/abi route_check.go); the check, with its confirm
// five seconds later, is what moves the automatic connect. A stall on a
// healthy route (a long upload the server answers only at the end, a
// preconnect that never writes) costs one check — two TLS handshakes —
// and at most one per StallGap. Nothing is sent by the watch itself, and
// an idle phone holds no timer at all.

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
)

// stallWatch turns "requested" and "answered" into at most one fire()
// per stall. request and answered are called on every read and write
// of every app connection, so they are one atomic load when nothing
// changes.
type stallWatch struct {
	// pendingSince: unix nanos of the first request not followed by any
	// byte back; 0 = none.
	pendingSince atomic.Int64

	mu    sync.Mutex
	timer *time.Timer
	armed bool
	// closed: the instance is gone; nothing fires any more.
	closed bool
	// quietUntil: unix nanos before which no stall fires (StallGap).
	quietUntil int64

	after, gap time.Duration
	// fire is called with mu held and must not block.
	fire func()
	now  func() time.Time
}

func newStallWatch(after, gap time.Duration, fire func()) *stallWatch {
	return &stallWatch{after: after, gap: gap, fire: fire, now: time.Now}
}

// request: an app connection was opened, or an app sent bytes on one.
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
	if w.pendingSince.Load() != 0 {
		w.pendingSince.Store(0)
	}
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
	due := max(since+int64(w.after), w.quietUntil)
	if now < due {
		w.armed = true
		w.timer = time.AfterFunc(time.Duration(due-now), w.tick)
		return
	}
	w.quietUntil = now + int64(float64(w.gap)*(1-StallGapJitter+2*StallGapJitter*rand.Float64()))
	// This stall is spent: the next request starts a new one.
	w.pendingSince.CompareAndSwap(since, 0)
	w.fire()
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
// At most one signal is buffered; a reader that was busy finds one
// waiting, never a queue.
type StallNotifier interface {
	Stalls() <-chan struct{}
}

func (s *Stub) stallCh() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stall == nil {
		s.stall = make(chan struct{}, 1)
	}
	return s.stall
}

// Stalls implements StallNotifier.
func (s *Stub) Stalls() <-chan struct{} { return s.stallCh() }

// SignalStall reports a stall. Never blocks: a signal already waiting
// says the same.
func (s *Stub) SignalStall() {
	select {
	case s.stallCh() <- struct{}{}:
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
