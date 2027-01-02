package engine

// HOW MUCH PASSED BEFORE THE SILENCE.
//
// Some filters do not block a hosting address: they let every connection
// to it carry a little and then swallow the rest. Whether a network does
// that, and after how much, decides what can work there (many short
// connections, a door at another address, or nothing but another way).
// The stall watch (stall.go) says THAT the traffic stopped; this file says
// how much had passed on each connection when it did.
//
// Every TCP connection an app opens through the active outbound is
// counted: bytes up, bytes down, and whether its last request is still
// unanswered. The counts come out as one log line, which a test-mode
// report carries like any other engine line, so the report's format does
// not change. The line holds totals over all connections: never where one
// went, and nothing about a single one but the two largest sizes.
//
//	flows out=vless why=stall s=212 ended=42 wait=12 down=3,1,0,30,8,0,0,0
//	  up=40,2,0,0,0,0,0,0 max_kb=31,3 open=7 open_wait=5 open_down=…
//
// s is the length of the window in seconds; each line starts a new one.
// down and up sort the ended connections by size, one number per bucket of
// flowBucketsKB: under 1 KB, 1–4, 4–8, 8–16, 16–32, 32–64, 64–256, more.
// wait counts those whose last request had gone StallAfter or longer with
// no byte back. open, open_wait and open_down say the same of the
// connections still open. A filter that cuts by size shows as a wall: no
// connection, in line after line, gets past one bucket.
//
// On a multiplexed route many app connections share one to the relay, so
// there the sizes are what each app got, not what the wire carried. DNS and
// other UDP are not counted.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// flowNoteGap: connections that end write at most one line per this long.
// A stall, and the end of the instance, write theirs at once.
const flowNoteGap = 10 * time.Minute

// flowBucketsKB are the upper bounds of the size buckets; the last bucket
// has none.
var flowBucketsKB = [...]int64{1, 4, 8, 16, 32, 64, 256}

type flowHist [len(flowBucketsKB) + 1]int

func (h *flowHist) add(n int64) {
	for i, kb := range flowBucketsKB {
		if n < kb<<10 {
			h[i]++
			return
		}
	}
	h[len(h)-1]++
}

func (h flowHist) String() string {
	return strings.Trim(strings.ReplaceAll(fmt.Sprint([len(h)]int(h)), " ", ","), "[]")
}

// flow is one app connection.
type flow struct {
	b        *flowBook
	up, down atomic.Int64
	// waiting: unix nanos of the first request since anything last came
	// back; 0 = none.
	waiting atomic.Int64
}

func (f *flow) sent(n int64) {
	f.up.Add(n)
	if f.waiting.Load() == 0 {
		f.waiting.CompareAndSwap(0, f.b.now().UnixNano())
	}
}

func (f *flow) got(n int64) {
	f.down.Add(n)
	if f.waiting.Load() != 0 {
		f.waiting.Store(0)
	}
}

// unanswered: has its last request waited StallAfter or longer?
func (f *flow) unanswered(now time.Time) bool {
	w := f.waiting.Load()
	return w != 0 && now.UnixNano()-w >= int64(StallAfter)
}

// flowBook counts the app connections of one instance.
type flowBook struct {
	out string // the outbound's type, for the line
	now func() time.Time
	log func(string)

	mu             sync.Mutex
	open           map[*flow]struct{}
	since          time.Time
	ended, wait    int
	down, up       flowHist
	maxDown, maxUp int64
	closed         bool
}

func newFlowBook(out string) *flowBook {
	return &flowBook{out: out, now: time.Now, log: LogInfo, open: map[*flow]struct{}{}, since: time.Now()}
}

func (b *flowBook) start() *flow {
	f := &flow{b: b}
	b.mu.Lock()
	b.open[f] = struct{}{}
	b.mu.Unlock()
	return f
}

// end takes a connection that closed into the totals. Only the first call
// for a connection counts.
func (b *flowBook) end(f *flow) {
	now := b.now()
	b.mu.Lock()
	if _, ok := b.open[f]; !ok {
		b.mu.Unlock()
		return
	}
	delete(b.open, f)
	line := ""
	if !b.closed {
		up, down := f.up.Load(), f.down.Load()
		b.ended++
		b.up.add(up)
		b.down.add(down)
		b.maxUp, b.maxDown = max(b.maxUp, up), max(b.maxDown, down)
		if f.unanswered(now) {
			b.wait++
		}
		if now.Sub(b.since) >= flowNoteGap {
			line = b.lineLocked("time", now)
		}
	}
	b.mu.Unlock()
	if line != "" {
		b.log(line)
	}
}

// note writes the line now, unless there is nothing to say.
func (b *flowBook) note(why string) {
	b.mu.Lock()
	line := ""
	if !b.closed {
		line = b.lineLocked(why, b.now())
	}
	b.mu.Unlock()
	if line != "" {
		b.log(line)
	}
}

// close writes the last line; nothing is counted after it.
func (b *flowBook) close() {
	b.note("end")
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}

// lineLocked is the line of the window that ends now, and starts the next
// one. "" when no connection ended in it and none is open.
func (b *flowBook) lineLocked(why string, now time.Time) string {
	if b.ended == 0 && len(b.open) == 0 {
		b.since = now
		return ""
	}
	openWait, openDown := 0, flowHist{}
	maxUp, maxDown := b.maxUp, b.maxDown
	for f := range b.open {
		up, down := f.up.Load(), f.down.Load()
		openDown.add(down)
		maxUp, maxDown = max(maxUp, up), max(maxDown, down)
		if f.unanswered(now) {
			openWait++
		}
	}
	line := fmt.Sprintf("flows out=%s why=%s s=%d ended=%d wait=%d down=%s up=%s max_kb=%d,%d open=%d open_wait=%d open_down=%s",
		b.out, why, int(now.Sub(b.since).Seconds()), b.ended, b.wait, b.down, b.up,
		maxDown>>10, maxUp>>10, len(b.open), openWait, openDown)
	b.since, b.ended, b.wait = now, 0, 0
	b.down, b.up, b.maxDown, b.maxUp = flowHist{}, flowHist{}, 0, 0
	return line
}
