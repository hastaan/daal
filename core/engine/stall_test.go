package engine

import (
	"sync/atomic"
	"testing"
	"time"
)

func countingWatch(after, gap time.Duration) (*stallWatch, *atomic.Int32) {
	var n atomic.Int32
	return newStallWatch(after, gap, func() { n.Add(1) }), &n
}

// An app that sent and got nothing back: one stall, after `after`.
func TestStallWatch_UnansweredRequestFiresOnce(t *testing.T) {
	w, n := countingWatch(30*time.Millisecond, time.Hour)
	defer w.close()
	w.request()
	w.request() // more of the same request: no second timer
	time.Sleep(10 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("fired before `after`")
	}
	time.Sleep(60 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
	if w.hasTimer() {
		t.Fatal("a timer is left after the stall fired")
	}
	time.Sleep(60 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("fired %d times with nothing new sent, want 1", got)
	}
}

// Bytes back before `after`: no stall.
func TestStallWatch_AnsweredBeforeAfterDoesNotFire(t *testing.T) {
	w, n := countingWatch(40*time.Millisecond, time.Hour)
	defer w.close()
	w.request()
	time.Sleep(10 * time.Millisecond)
	w.answered()
	time.Sleep(80 * time.Millisecond)
	if got := n.Load(); got != 0 {
		t.Fatalf("fired %d times on an answered request", got)
	}
}

// A request answered, then a new one that goes unanswered: the stall is
// timed from the NEW request, not the first.
func TestStallWatch_TimedFromTheFirstUnansweredRequest(t *testing.T) {
	w, n := countingWatch(50*time.Millisecond, time.Hour)
	defer w.close()
	w.request()
	time.Sleep(30 * time.Millisecond)
	w.answered()
	w.request()
	time.Sleep(35 * time.Millisecond) // 65ms after the first, 35ms after the second
	if n.Load() != 0 {
		t.Fatal("fired 50ms after a request that WAS answered")
	}
	time.Sleep(50 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
}

// A second stall within `gap` waits until the gap is over.
func TestStallWatch_SecondStallWaitsOutTheGap(t *testing.T) {
	w, n := countingWatch(20*time.Millisecond, 200*time.Millisecond)
	defer w.close()
	w.request()
	time.Sleep(40 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("first stall: fired %d", n.Load())
	}
	w.request()
	time.Sleep(60 * time.Millisecond) // past `after`, inside the gap
	if n.Load() != 1 {
		t.Fatal("a second stall fired inside the gap")
	}
	time.Sleep(200 * time.Millisecond) // past the gap
	if got := n.Load(); got != 2 {
		t.Fatalf("fired %d times, want 2 once the gap is over", got)
	}
}

// A closed watch never fires, and holds no timer.
func TestStallWatch_ClosedNeverFires(t *testing.T) {
	w, n := countingWatch(20*time.Millisecond, time.Hour)
	w.request()
	w.close()
	time.Sleep(50 * time.Millisecond)
	w.request()
	time.Sleep(50 * time.Millisecond)
	if n.Load() != 0 || w.hasTimer() {
		t.Fatalf("fired %d times after close (timer=%v)", n.Load(), w.hasTimer())
	}
}

// Nothing sent, nothing pending: no timer at all.
func TestStallWatch_IdleHoldsNoTimer(t *testing.T) {
	w, _ := countingWatch(20*time.Millisecond, time.Hour)
	defer w.close()
	w.answered()
	if w.hasTimer() {
		t.Fatal("an idle watch holds a timer")
	}
}

// The Stub's signal: never blocks, at most one waits, drained on demand.
func TestStub_StallSignal(t *testing.T) {
	s := NewStub()
	var sn StallNotifier = s
	ch := sn.Stalls()
	s.SignalStall()
	s.SignalStall() // does not block
	select {
	case <-ch:
	default:
		t.Fatal("no signal waiting")
	}
	select {
	case <-ch:
		t.Fatal("two signals were queued; one says the same")
	default:
	}
	s.SignalStall()
	s.DrainStalls()
	select {
	case <-ch:
		t.Fatal("DrainStalls left a signal")
	default:
	}
}

// The gap after a stall is jittered: stalls an app keeps causing do not
// fire on an even beat.
func TestStallWatch_GapIsJittered(t *testing.T) {
	w, n := countingWatch(time.Second, time.Minute)
	defer w.close()
	clock := time.Unix(1_000_000, 0)
	w.now = func() time.Time { return clock }
	seen := map[int64]bool{}
	for i := 0; i < 20; i++ {
		w.pendingSince.Store(clock.UnixNano() - int64(2*time.Second))
		w.quietUntil = 0
		w.tick()
		gap := time.Duration(w.quietUntil - clock.UnixNano())
		if gap < 45*time.Second || gap > 75*time.Second {
			t.Fatalf("gap %v outside StallGap ±25%%", gap)
		}
		seen[w.quietUntil] = true
	}
	if int(n.Load()) != 20 {
		t.Fatalf("fired %d times, want 20", n.Load())
	}
	if len(seen) < 2 {
		t.Fatal("the gap was the same every time")
	}
}
