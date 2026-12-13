package engine

import (
	"sync/atomic"
	"testing"
	"time"
)

func countingWatch(after, gap time.Duration) (*stallWatch, *atomic.Int32) {
	w, n, _ := recordingWatch(after, gap)
	return w, n
}

// recordingWatch counts the fires and keeps whether the latest one was
// fresh.
func recordingWatch(after, gap time.Duration) (*stallWatch, *atomic.Int32, *atomic.Bool) {
	var n atomic.Int32
	var fresh atomic.Bool
	return newStallWatch(after, gap, func(st Stall) { fresh.Store(st.Fresh); n.Add(1) }), &n, &fresh
}

// waitFires waits up to d for at least want fires.
func waitFires(n *atomic.Int32, want int32, d time.Duration) int32 {
	deadline := time.Now().Add(d)
	for n.Load() < want && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	return n.Load()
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

// The Stub's signal: never blocks, at most one waits (the latest),
// drained on demand.
func TestStub_StallSignal(t *testing.T) {
	s := NewStub()
	var sn StallNotifier = s
	ch := sn.Stalls()
	s.SignalStall()
	s.SignalStall() // does not block
	select {
	case st := <-ch:
		if st.Fresh {
			t.Fatal("SignalStall sent a fresh stall")
		}
	default:
		t.Fatal("no signal waiting")
	}
	select {
	case <-ch:
		t.Fatal("two signals were queued; one says the same")
	default:
	}
	// A newer signal replaces the one waiting.
	s.SignalStall()
	s.SignalStallInfo(Stall{Fresh: true})
	select {
	case st := <-ch:
		if !st.Fresh {
			t.Fatal("the waiting signal was not replaced by the newer fresh one")
		}
	default:
		t.Fatal("no signal waiting")
	}
	select {
	case <-ch:
		t.Fatal("two signals were queued")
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

// Opens after the latest passing proof and after the latest answer,
// none answered: the stall is fresh.
func TestStallWatch_FreshAfterTheProof(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, time.Hour)
	defer w.close()
	w.provedUpTo(w.proofMark())
	w.answered()
	w.open()
	w.open()
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
	if !fresh.Load() {
		t.Fatal("a silence after the proof was not fresh")
	}
	time.Sleep(50 * time.Millisecond)
	if got := n.Load(); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
}

// A proof that started after the opens vouches for them; new opens
// after it, unanswered, make the next stall fresh.
func TestStallWatch_ProofDuringTheSilenceVouches(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, 30*time.Millisecond)
	defer w.close()
	w.open()
	w.open()
	w.provedUpTo(w.proofMark())
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
	if fresh.Load() {
		t.Fatal("a silence a passing proof covered was fresh")
	}
	w.open()
	w.open()
	if got := waitFires(n, 2, time.Second); got != 2 {
		t.Fatalf("fired %d times, want 2", got)
	}
	if !fresh.Load() {
		t.Fatal("new opens after the proof, unanswered, were not fresh")
	}
}

// What was opened while a proof ran is not vouched for by it: the mark
// is taken when the proof starts.
func TestStallWatch_OpensDuringTheProofAreNotVouched(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, time.Hour)
	defer w.close()
	mark := w.proofMark()
	w.open()
	w.open()
	w.provedUpTo(mark)
	w.provedUpTo(0) // never backwards
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
	if !fresh.Load() {
		t.Fatal("opens made while the proof ran were counted as vouched for")
	}
}

// Something came back between the opens: not fresh.
func TestStallWatch_AnswerResetsTheOpens(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, time.Hour)
	defer w.close()
	w.open()
	w.answered()
	w.open()
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("fired %d times, want 1", got)
	}
	if fresh.Load() {
		t.Fatal("one unanswered open after an answer was fresh")
	}
}

// A false stall's gap does not delay a fresh one; a second fresh one
// inside the gap waits.
func TestStallWatch_FreshNotDelayedByAFalseStallsGap(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, 500*time.Millisecond)
	defer w.close()
	w.request()
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("first stall: fired %d", got)
	}
	if fresh.Load() {
		t.Fatal("a request alone made a fresh stall")
	}
	start := time.Now()
	w.open()
	w.open()
	if got := waitFires(n, 2, time.Second); got != 2 {
		t.Fatalf("fired %d times, want 2", got)
	}
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatalf("the fresh stall waited %v: the false stall's gap delayed it", took)
	}
	if !fresh.Load() {
		t.Fatal("the second stall was not fresh")
	}
	w.open()
	w.open()
	time.Sleep(150 * time.Millisecond)
	if got := n.Load(); got != 2 {
		t.Fatalf("a second fresh stall fired inside the gap (%d fires)", got)
	}
}

// A silence that turns fresh while a false stall's gap runs fires when
// it does, not at the gap's end.
func TestStallWatch_TurnsFreshInsideTheGap(t *testing.T) {
	w, n, fresh := recordingWatch(20*time.Millisecond, time.Hour)
	defer w.close()
	w.request()
	if got := waitFires(n, 1, time.Second); got != 1 {
		t.Fatalf("first stall: fired %d", got)
	}
	w.open() // one open: not yet fresh, and inside the gap
	time.Sleep(50 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatal("a stall that is not fresh fired inside the gap")
	}
	w.open()
	if got := waitFires(n, 2, time.Second); got != 2 || !fresh.Load() {
		t.Fatalf("fired %d (fresh=%v), want a second, fresh stall", got, fresh.Load())
	}
}

// Answers and proofs alone: no timer, no fire.
func TestStallWatch_IdleNeverFires(t *testing.T) {
	w, n, _ := recordingWatch(10*time.Millisecond, time.Hour)
	defer w.close()
	w.answered()
	w.provedUpTo(w.proofMark())
	w.answered()
	if w.hasTimer() {
		t.Fatal("an idle watch holds a timer")
	}
	time.Sleep(40 * time.Millisecond)
	if n.Load() != 0 {
		t.Fatal("an idle watch fired")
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
