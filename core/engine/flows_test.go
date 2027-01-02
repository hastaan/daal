package engine

import (
	"strings"
	"testing"
	"time"
)

func testFlowBook() (b *flowBook, lines *[]string, pass func(time.Duration)) {
	now := time.Unix(1_000_000, 0)
	lines = &[]string{}
	b = newFlowBook("vless")
	b.now = func() time.Time { return now }
	b.since = now
	b.log = func(s string) { *lines = append(*lines, s) }
	return b, lines, func(d time.Duration) { now = now.Add(d) }
}

// A filter that cuts every connection after about 20 KB shows as a wall in
// the 16–32 KB bucket, for the closed connections and the open ones.
func TestFlows_ACutBySizeShowsInOneBucket(t *testing.T) {
	b, lines, pass := testFlowBook()
	var open []*flow
	for i := 0; i < 5; i++ {
		f := b.start()
		f.sent(700)
		f.got(20 << 10)
		f.sent(100) // and nothing comes back any more
		open = append(open, f)
	}
	pass(StallAfter)
	b.end(open[0])
	b.end(open[1])
	b.end(open[1]) // closed twice, counted once
	b.note("stall")
	want := "flows out=vless why=stall s=10 ended=2 wait=2 down=0,0,0,0,2,0,0,0 up=2,0,0,0,0,0,0,0 max_kb=20,0 open=3 open_wait=3 open_down=0,0,0,0,3,0,0,0"
	if len(*lines) != 1 || (*lines)[0] != want {
		t.Fatalf("got  %q\nwant %q", *lines, want)
	}

	// The next window starts empty; what is still open is still told.
	b.note("stall")
	if got := (*lines)[1]; !strings.Contains(got, " ended=0 wait=0 ") || !strings.Contains(got, " open=3 ") {
		t.Fatalf("second window: %q", got)
	}
}

// An answered request is not waiting, and neither is one sent just now.
func TestFlows_WaitingNeedsAnOldUnansweredRequest(t *testing.T) {
	b, lines, pass := testFlowBook()
	answered, recent := b.start(), b.start()
	answered.sent(1)
	answered.got(1)
	pass(time.Hour)
	recent.sent(1)
	pass(StallAfter - time.Second)
	b.note("stall")
	if got := (*lines)[0]; !strings.Contains(got, " open=2 open_wait=0 ") {
		t.Fatalf("got %q", got)
	}
}

// Connections that end write a line at most once per flowNoteGap, an empty
// window writes none, and nothing is written after close.
func TestFlows_HowOftenItWrites(t *testing.T) {
	b, lines, pass := testFlowBook()
	b.note("stall")
	for i := 0; i < 3; i++ {
		b.end(b.start())
	}
	if len(*lines) != 0 {
		t.Fatalf("wrote too early: %q", *lines)
	}
	pass(flowNoteGap)
	b.end(b.start())
	b.end(b.start())
	if len(*lines) != 1 || !strings.Contains((*lines)[0], "why=time s=600 ended=4 ") {
		t.Fatalf("got %q", *lines)
	}
	left := b.start()
	b.close()
	if len(*lines) != 2 || !strings.Contains((*lines)[1], "why=end") {
		t.Fatalf("got %q", *lines)
	}
	b.end(left)
	b.note("stall")
	b.close()
	if len(*lines) != 2 {
		t.Fatalf("wrote after close: %q", *lines)
	}
}

// The line reaches a log whole: Scrub takes nothing out of it and a busy
// phone's numbers still fit.
func TestFlows_TheLineSurvivesScrub(t *testing.T) {
	b, lines, pass := testFlowBook()
	b.out = "shadowsocks"
	for i := 0; i < 2000; i++ {
		f := b.start()
		f.sent(int64(i) << 8)
		f.got(int64(i) << 20)
		if i%4 != 0 {
			b.ended++
			b.down.add(int64(i) << 10)
			b.up.add(int64(i) << 10)
		}
	}
	pass(9 * time.Hour)
	b.note("stall")
	if got := (*lines)[0]; Scrub(got) != got {
		t.Fatalf("scrubbed:\n%q\n%q", got, Scrub(got))
	}
}
