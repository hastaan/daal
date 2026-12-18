//go:build !nofieldtest

package fieldtest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"daal/bundle-go/fieldtestreport"
	"daal/core/bootstrap"
	"daal/core/refresh"
)

// ---- fakes ------------------------------------------------------------

type uplReport struct {
	rid     string
	trigger string
	parts   [][]byte
	acked   map[int]bool
}

// uplQueue is an outbox as L2 keeps it: Due orders `reconnected`
// reports first, then oldest first, parts in index order.
type uplQueue struct {
	mu       sync.Mutex
	reports  []*uplReport
	dropped  map[string]string
	revoked  chan struct{}
	attempts []time.Time
	dueCalls int
	// dueExtra, when set, replaces Due's answer (shape tests).
	dueExtra []Part
}

func newUplQueue() *uplQueue {
	return &uplQueue{dropped: map[string]string{}, revoked: make(chan struct{}, 4)}
}

func uplRID(n int) string { return fmt.Sprintf("rid%013d", n) }

func (q *uplQueue) add(rid, trigger string, sizes ...int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	r := &uplReport{rid: rid, trigger: trigger, acked: map[int]bool{}}
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte(i + 1)
		}
		r.parts = append(r.parts, b)
	}
	q.reports = append(q.reports, r)
}

func (q *uplQueue) Due(maxParts, maxBytes int) []Part {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.dueCalls++
	if q.dueExtra != nil {
		return q.dueExtra
	}
	var order []*uplReport
	for _, r := range q.reports {
		if r.trigger == "reconnected" {
			order = append(order, r)
		}
	}
	for _, r := range q.reports {
		if r.trigger != "reconnected" {
			order = append(order, r)
		}
	}
	var out []Part
	size := 0
	for _, r := range order {
		if _, gone := q.dropped[r.rid]; gone {
			continue
		}
		for i, b := range r.parts {
			if r.acked[i+1] {
				continue
			}
			if len(out) == maxParts || size+len(b) > maxBytes {
				return out
			}
			out = append(out, Part{RID: r.rid, I: i + 1, N: len(r.parts), Data: b})
			size += len(b)
		}
	}
	return out
}

func (q *uplQueue) Acked(rid string, i int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, r := range q.reports {
		if r.rid == rid {
			r.acked[i] = true
		}
	}
}

func (q *uplQueue) Drop(rid, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.dropped[rid] = why
}

func (q *uplQueue) Revoked() { q.revoked <- struct{}{} }

func (q *uplQueue) NoteAttempt(at time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.attempts = append(q.attempts, at)
}

func (q *uplQueue) AttemptsSince(t time.Time) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, a := range q.attempts {
		if !a.Before(t) {
			n++
		}
	}
	return n
}

func (q *uplQueue) ackedCount(rid string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, r := range q.reports {
		if r.rid == rid {
			return len(r.acked)
		}
	}
	return 0
}

type uplEnv struct {
	mu    sync.Mutex
	route Route
	why   string
	calls int
	hook  func()
}

func (e *uplEnv) Route() (Route, string) {
	if e.hook != nil {
		e.hook()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.why != "" {
		return Route{}, e.why
	}
	return e.route, ""
}

func (e *uplEnv) Facts() (string, *bool) {
	v := true
	return "wifi", &v
}

type uplNoDial struct{}

func (uplNoDial) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("the fake transport never dials")
}

// uplNetErr is a NETWORK failure as the fake transport reports it.
type uplNetErr struct{ error }

func (e uplNetErr) Unwrap() error { return e.error }

// uplPost is one POST the fake transport saw.
type uplPost struct {
	fronted bool
	body    uploadBody
	raw     []byte
}

// uplTransport scripts the connections and answers.
type uplTransport struct {
	mu sync.Mutex
	// openErr[fronted] fails the open of that kind.
	openErr map[bool]error
	// answer gives the answer (or error) for the n-th POST (0-based),
	// on a fronted or plain connection.
	answer func(n int, fronted bool, b uploadBody) ([]byte, error)
	// block makes every POST wait for its context.
	block bool

	opens    []bool
	deadline []time.Duration // the open's context's time left
	posts    []uplPost
	closed   int
}

type uplConn struct {
	t       *uplTransport
	fronted bool
}

func (c *uplConn) Post(ctx context.Context, body []byte) ([]byte, bootstrap.PostTrace, error) {
	t := c.t
	tr := bootstrap.PostTrace{Fronted: c.fronted, Dial: "ok", TLS: "ok", Redirect: "ok", HTTP: 200}
	if t.block {
		<-ctx.Done()
	}
	if err := ctx.Err(); err != nil {
		return nil, tr, uplNetErr{err}
	}
	var b uploadBody
	if err := json.Unmarshal(body, &b); err != nil {
		panic(err)
	}
	t.mu.Lock()
	n := len(t.posts)
	t.posts = append(t.posts, uplPost{fronted: c.fronted, body: b, raw: body})
	ans := t.answer
	t.mu.Unlock()
	if ans == nil {
		return []byte(`{"ok":true}`), tr, nil
	}
	out, err := ans(n, c.fronted, b)
	if err != nil {
		tr.HTTP = 0
	}
	return out, tr, err
}

func (c *uplConn) Close() {
	c.t.mu.Lock()
	c.t.closed++
	c.t.mu.Unlock()
}

func (t *uplTransport) open(ctx context.Context, url string, d bootstrap.Dialer, timeout time.Duration, fronted bool, _ bootstrap.FrontOptions) (postConn, bootstrap.PostTrace, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.opens = append(t.opens, fronted)
	if dl, ok := ctx.Deadline(); ok {
		t.deadline = append(t.deadline, time.Until(dl))
	}
	tr := bootstrap.PostTrace{Fronted: fronted, Dial: "ok", TLS: "ok"}
	if err := t.openErr[fronted]; err != nil {
		tr.TLS = "reset"
		return nil, tr, err
	}
	return &uplConn{t: t, fronted: fronted}, tr, nil
}

func (t *uplTransport) postCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.posts)
}

type uplHarness struct {
	u     *Uploader
	q     *uplQueue
	env   *uplEnv
	tp    *uplTransport
	clock time.Time
	mu    sync.Mutex
	recs  []Attempt
}

const uplURL = "https://script.google.com/macros/s/AKfycbTEST0000000000000001/exec"

func newUplHarness(t *testing.T) *uplHarness {
	t.Helper()
	h := &uplHarness{
		q:     newUplQueue(),
		env:   &uplEnv{route: Route{Dialer: uplNoDial{}, Path: "direct", Conns: 2}},
		tp:    &uplTransport{openErr: map[bool]error{}},
		clock: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC),
	}
	h.u = NewUploader(h.env, h.q, DropTarget{URL: uplURL, Slot: "AbCdEfGhIjK", Tok: "0123456789abcdefABCD_-"}, func(a Attempt) {
		h.mu.Lock()
		h.recs = append(h.recs, a)
		h.mu.Unlock()
	})
	h.u.now = func() time.Time {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.clock
	}
	h.u.jitter = func() float64 { return 0.5 } // ±0 %
	h.u.open = h.tp.open
	h.u.netFail = func(err error) bool {
		var ne uplNetErr
		return errors.As(err, &ne)
	}
	return h
}

func (h *uplHarness) advance(d time.Duration) {
	h.mu.Lock()
	h.clock = h.clock.Add(d)
	h.mu.Unlock()
}

func (h *uplHarness) records() []Attempt {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Attempt(nil), h.recs...)
}

func (h *uplHarness) last(t *testing.T) Attempt {
	t.Helper()
	r := h.records()
	if len(r) == 0 {
		t.Fatal("no record")
	}
	return r[len(r)-1]
}

// valid checks a record against the bundle's own schema.
func uplValid(t *testing.T, a Attempt) {
	t.Helper()
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"at", "path", "why", "net_kind", "validated", "conns", "front", "plain", "parts_sent", "parts_ok", "bytes", "answer", "total_ms"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("record without %q: %s", k, raw)
		}
	}
	if len(m) != 13 {
		t.Fatalf("record members %d: %s", len(m), raw)
	}
	if !fieldtestreport.UploadPaths[a.Path] || !fieldtestreport.LegDials[a.Front.Dial] || !fieldtestreport.LegTLSs[a.Front.TLS] || !fieldtestreport.LegRedirects[a.Front.Redirect] {
		t.Fatalf("record words: %s", raw)
	}
	if a.Plain != nil && (!fieldtestreport.LegDials[a.Plain.Dial] || !fieldtestreport.LegTLSs[a.Plain.TLS] || !fieldtestreport.LegRedirects[a.Plain.Redirect]) {
		t.Fatalf("plain leg words: %s", raw)
	}
	for _, s := range []string{"AKfycb", "0123456789abcdef", "AbCdEfGhIjK"} {
		if strings.Contains(string(raw), s) {
			t.Fatalf("the record carries %q: %s", s, raw)
		}
	}
}

// ---- tests ------------------------------------------------------------

// Every part of every report goes, in Due's order, in the §7.2 body;
// every `ok` acks it; one record says so.
func TestUpload_DeliversAndAcks(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 1000, 2000)
	h.q.add(uplRID(2), "daily", 300)
	h.u.wake()
	if h.q.ackedCount(uplRID(1)) != 2 || h.q.ackedCount(uplRID(2)) != 1 {
		t.Fatal("not every part was acked")
	}
	if len(h.tp.posts) != 3 || fmt.Sprint(h.tp.opens) != "[true]" {
		t.Fatalf("posts %d, opens %v", len(h.tp.posts), h.tp.opens)
	}
	p := h.tp.posts[0]
	if p.body.V != 1 || p.body.S != "AbCdEfGhIjK" || p.body.K != "0123456789abcdefABCD_-" || p.body.R != uplRID(1) || p.body.I != 1 || p.body.N != 2 {
		t.Fatalf("body %+v", p.body)
	}
	data, err := base64.StdEncoding.DecodeString(p.body.B)
	if err != nil || len(data) != 1000 || data[0] != 1 {
		t.Fatalf("b: %v %d", err, len(data))
	}
	if !strings.HasPrefix(string(p.raw), `{"v":1,"s":"AbCdEfGhIjK","k":"0123456789abcdefABCD_-","r":"`) {
		t.Fatalf("member order: %.60s", p.raw)
	}
	a := h.last(t)
	uplValid(t, a)
	if a.Path != "direct" || a.Conns != 1 || a.PartsSent != 3 || a.PartsOK != 3 || a.Answer != "ok" ||
		a.Front.Dial != "ok" || a.Front.HTTP != 200 || a.Plain != nil || a.NetKind != "wifi" || a.Validated == nil || !*a.Validated {
		t.Fatalf("record %+v", a)
	}
	if len(h.q.attempts) != 1 {
		t.Fatalf("attempts noted %d", len(h.q.attempts))
	}
	// Nothing due: no attempt, no record.
	h.u.wake()
	if len(h.tp.opens) != 1 || len(h.records()) != 1 {
		t.Fatal("an attempt with nothing due")
	}
}

// Parts go in §5.3 order (Due's: reconnected first, then oldest, index
// order), and an attempt carries at most 16 parts / 512 KiB whatever Due
// returns.
func TestUpload_PartsOrderAndShape(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100, 100)
	h.q.add(uplRID(2), "daily", 100)
	h.q.add(uplRID(3), "reconnected", 100, 100)
	h.u.wake()
	var got []string
	for _, p := range h.tp.posts {
		got = append(got, fmt.Sprintf("%s.%d", p.body.R[len(p.body.R)-1:], p.body.I))
	}
	if fmt.Sprint(got) != "[3.1 3.2 1.1 1.2 2.1]" {
		t.Fatalf("order %v", got)
	}

	h2 := newUplHarness(t)
	var many []Part
	for i := 0; i < 20; i++ {
		many = append(many, Part{RID: uplRID(100 + i), I: 1, N: 1, Data: make([]byte, 30<<10)})
	}
	h2.q.dueExtra = many
	h2.u.wake()
	sent := 0
	for _, p := range h2.tp.posts {
		d, _ := base64.StdEncoding.DecodeString(p.body.B)
		sent += len(d)
	}
	if len(h2.tp.posts) != 16 || sent > UploadMaxBytes {
		t.Fatalf("sent %d parts, %d bytes", len(h2.tp.posts), sent)
	}
	h3 := newUplHarness(t)
	many = nil
	for i := 0; i < 20; i++ {
		many = append(many, Part{RID: uplRID(200 + i), I: 1, N: 1, Data: make([]byte, 32<<10)})
	}
	h3.q.dueExtra = many
	h3.u.wake()
	if len(h3.tp.posts) != 16 {
		t.Fatalf("512 KiB of 32 KiB parts is 16, sent %d", len(h3.tp.posts))
	}
	h4 := newUplHarness(t)
	h4.q.dueExtra = []Part{{RID: uplRID(1), I: 1, N: 1, Data: make([]byte, 40<<10)}, {RID: uplRID(2), I: 1, N: 1, Data: make([]byte, 100)}}
	h4.u.wake()
	if h4.q.dropped[uplRID(1)] != "too_large" || len(h4.tp.posts) != 1 || h4.tp.posts[0].body.R != uplRID(2) {
		t.Fatalf("a part over the inbox's size: dropped %v, posts %d", h4.q.dropped, len(h4.tp.posts))
	}
}

// quota and full keep the report and wait 60 minutes; so does refused.
// (busy takes the ordinary backoff: TestUpload_BusyTakesTheBackoff.)
func TestUpload_StopAnswersKeepReportAndWait60(t *testing.T) {
	for _, word := range []string{"quota", "full", "refused"} {
		h := newUplHarness(t)
		h.q.add(uplRID(1), "pass_failed", 100, 100)
		h.tp.answer = func(n int, _ bool, _ uploadBody) ([]byte, error) {
			return []byte(`{"ok":false,"error":"` + word + `"}`), nil
		}
		h.u.wake()
		a := h.last(t)
		uplValid(t, a)
		if a.Answer != word || a.PartsSent != 1 || a.PartsOK != 0 {
			t.Fatalf("%s: record %+v", word, a)
		}
		if len(h.q.dropped) != 0 || h.q.ackedCount(uplRID(1)) != 0 {
			t.Fatalf("%s: the report was not kept", word)
		}
		h.advance(59 * time.Minute)
		h.u.wake()
		if len(h.tp.opens) != 1 {
			t.Fatalf("%s: an attempt before 60 minutes", word)
		}
		h.advance(2 * time.Minute)
		h.tp.answer = nil
		h.u.wake()
		if len(h.tp.opens) != 2 || h.q.ackedCount(uplRID(1)) != 2 {
			t.Fatalf("%s: no attempt after 60 minutes", word)
		}
	}
}

// busy (the inbox's script lock was held, Repair 1 T3) keeps the report
// and takes the ordinary backoff: the next attempt comes after about a
// minute, not an hour. drive is recorded as itself (T6).
func TestUpload_BusyTakesTheBackoff(t *testing.T) {
	for _, word := range []string{"busy", "drive"} {
		h := newUplHarness(t)
		h.q.add(uplRID(1), "pass_failed", 100, 100)
		h.tp.answer = func(n int, _ bool, _ uploadBody) ([]byte, error) {
			return []byte(`{"ok":false,"error":"` + word + `"}`), nil
		}
		h.u.wake()
		a := h.last(t)
		uplValid(t, a)
		if a.Answer != word || a.PartsOK != 0 || len(h.q.dropped) != 0 {
			t.Fatalf("%s: record %+v, dropped %v", word, a, h.q.dropped)
		}
		h.advance(2 * time.Minute)
		h.tp.answer = nil
		h.u.wake()
		if len(h.tp.opens) != 2 || h.q.ackedCount(uplRID(1)) != 2 {
			t.Fatalf("%s: no attempt after the first backoff step (opens %d)", word, len(h.tp.opens))
		}
	}
}

// revoked: Queue.Revoked is called, the attempt stops, and the uploader
// sends nothing more.
func TestUpload_RevokedCallsQueueRevoked(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100, 100)
	h.tp.answer = func(int, bool, uploadBody) ([]byte, error) {
		return []byte(`{"ok":false,"error":"revoked"}`), nil
	}
	h.u.wake()
	select {
	case <-h.q.revoked:
	case <-time.After(2 * time.Second):
		t.Fatal("Queue.Revoked was not called")
	}
	if a := h.last(t); a.Answer != "revoked" || a.PartsSent != 1 {
		t.Fatalf("record %+v", a)
	}
	h.advance(24 * time.Hour)
	h.u.wake()
	if a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2}); a.Path != "skipped" {
		t.Fatalf("RunOnce after revoked: %+v", a)
	}
	if len(h.tp.opens) != 1 {
		t.Fatal("an attempt after revoked")
	}
}

// too_large and malformed drop that report and go on with the next.
func TestUpload_DropAnswersContinue(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100, 100, 100)
	h.q.add(uplRID(2), "pass_failed", 100)
	h.tp.answer = func(n int, _ bool, b uploadBody) ([]byte, error) {
		if b.R == uplRID(1) {
			return []byte(`{"ok":false,"error":"malformed"}`), nil
		}
		return []byte(`{"ok":true}`), nil
	}
	h.u.wake()
	if h.q.dropped[uplRID(1)] != "malformed" || h.q.ackedCount(uplRID(2)) != 1 {
		t.Fatalf("dropped %v", h.q.dropped)
	}
	if len(h.tp.posts) != 2 {
		t.Fatalf("the dropped report's other parts went too: %d posts", len(h.tp.posts))
	}
	if a := h.last(t); a.PartsOK != 1 || a.PartsSent != 2 {
		t.Fatalf("record %+v", a)
	}
}

// At most 6 attempts an hour and 48 a day, from the persisted count.
func TestUpload_HourlyAndDailyLimits(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	for i := 0; i < UploadPerHour; i++ {
		h.q.NoteAttempt(h.clock.Add(-time.Duration(i) * time.Minute))
	}
	h.u.wake()
	if len(h.tp.opens) != 0 {
		t.Fatal("a seventh attempt within the hour")
	}
	if a := h.last(t); a.Path != "skipped" || a.Why != "limit" {
		t.Fatalf("record %+v", a)
	}
	if a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2}); a.Why != "limit" {
		t.Fatalf("the recovery slot past the limit: %+v", a)
	}
	h.advance(61 * time.Minute)
	h.u.wake()
	if len(h.tp.opens) != 1 {
		t.Fatal("no attempt once the hour passed")
	}

	d := newUplHarness(t)
	d.q.add(uplRID(1), "pass_failed", 100)
	for i := 0; i < UploadPerDay; i++ {
		d.q.NoteAttempt(d.clock.Add(-2*time.Hour - time.Duration(i)*20*time.Minute))
	}
	d.u.wake()
	if len(d.tp.opens) != 0 {
		t.Fatal("a 49th attempt within the day")
	}
}

// Backoff after attempts that delivered nothing: 1, 5, 15, 60, 60
// minutes (±20 %), reset by any ok.
func TestUpload_Backoff(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	h.env.route.Conns = 1
	h.tp.openErr[true] = uplNetErr{errors.New("cut")}
	for _, want := range []time.Duration{1, 5, 15, 60, 60} {
		n := len(h.tp.opens)
		h.u.wake()
		if len(h.tp.opens) != n+1 {
			t.Fatalf("step %v: no attempt", want)
		}
		if a := h.last(t); a.Answer != AnswerNetwork || a.Front.TLS != "reset" {
			t.Fatalf("record %+v", a)
		}
		h.advance(want*time.Minute - time.Second)
		h.u.wake()
		if len(h.tp.opens) != n+1 {
			t.Fatalf("step %v: an attempt before the backoff ended", want)
		}
		h.advance(2 * time.Second)
		h.q.mu.Lock()
		h.q.attempts = nil // keep the hourly limit out of this test
		h.q.mu.Unlock()
	}
	// Jitter stays within ±20 %.
	h.u.jitter = func() float64 { return 0.999 }
	h.u.backoffIdx = 0
	h.u.wake()
	if nb := h.u.notBefore.Sub(h.clock); nb > 72*time.Second || nb < 71*time.Second {
		t.Fatalf("jittered first step %v", nb)
	}
	// An ok resets it.
	h.advance(2 * time.Minute)
	delete(h.tp.openErr, true)
	h.q.add(uplRID(2), "daily", 100)
	h.u.wake()
	if !h.u.notBefore.IsZero() || h.u.backoffIdx != 0 {
		t.Fatalf("an ok did not reset the backoff: %v %d", h.u.notBefore, h.u.backoffIdx)
	}
}

// A NETWORK failure of the fronted connection: one plain connection
// within the budget, the same part again; an HTTP answer: none.
func TestUpload_PlainFallback(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100, 100)
	h.tp.answer = func(n int, fronted bool, _ uploadBody) ([]byte, error) {
		if fronted && n == 1 {
			return nil, uplNetErr{errors.New("reset")}
		}
		return []byte(`{"ok":true}`), nil
	}
	h.u.wake()
	a := h.last(t)
	uplValid(t, a)
	if fmt.Sprint(h.tp.opens) != "[true false]" || a.Conns != 2 || a.Plain == nil || a.PartsOK != 2 || a.PartsSent != 3 {
		t.Fatalf("opens %v, record %+v", h.tp.opens, a)
	}
	if h.tp.posts[2].fronted || h.tp.posts[2].body.I != 2 {
		t.Fatal("the failed part was not sent again on the plain connection")
	}

	// The fronted open fails: plain carries all.
	h2 := newUplHarness(t)
	h2.q.add(uplRID(1), "pass_failed", 100)
	h2.tp.openErr[true] = uplNetErr{errors.New("cut")}
	h2.u.wake()
	if a := h2.last(t); fmt.Sprint(h2.tp.opens) != "[true false]" || a.Answer != "ok" || a.Front.TLS != "reset" || a.Plain == nil || a.Plain.TLS != "ok" {
		t.Fatalf("opens %v, record %+v", h2.tp.opens, a)
	}

	// Budget 1: no plain.
	h3 := newUplHarness(t)
	h3.env.route.Conns = 1
	h3.q.add(uplRID(1), "pass_failed", 100)
	h3.tp.openErr[true] = uplNetErr{errors.New("cut")}
	h3.u.wake()
	if fmt.Sprint(h3.tp.opens) != "[true]" {
		t.Fatalf("budget 1: opens %v", h3.tp.opens)
	}

	// An answer from Google (a status): no plain.
	h4 := newUplHarness(t)
	h4.q.add(uplRID(1), "pass_failed", 100)
	h4.tp.answer = func(int, bool, uploadBody) ([]byte, error) {
		return nil, fmt.Errorf("%w: HTTP 500", bootstrap.ErrFrontRefused)
	}
	h4.u.wake()
	if a := h4.last(t); fmt.Sprint(h4.tp.opens) != "[true]" || a.Answer != AnswerHTTP {
		t.Fatalf("opens %v, record %+v", h4.tp.opens, a)
	}

	// An HTML page: bad_answer, stop, backoff.
	h5 := newUplHarness(t)
	h5.q.add(uplRID(1), "pass_failed", 100, 100)
	h5.tp.answer = func(int, bool, uploadBody) ([]byte, error) { return []byte("<html>sign in</html>"), nil }
	h5.u.wake()
	if a := h5.last(t); a.Answer != AnswerBadAnswer || a.PartsSent != 1 || h5.u.notBefore.IsZero() {
		t.Fatalf("record %+v", a)
	}
}

// A guarded dial that refuses (the route came up) ends the attempt:
// no plain connection, no other path, no backoff.
func TestUpload_GuardRefusalEndsAttempt(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	h.tp.openErr[true] = uplNetErr{fmt.Errorf("fetcher: dial: %w", refresh.ErrTunnelRequired)}
	h.u.wake()
	a := h.last(t)
	uplValid(t, a)
	if fmt.Sprint(h.tp.opens) != "[true]" || a.Answer != AnswerTunnelRequired || a.Front.Dial != "local_blocked" || a.Conns != 1 {
		t.Fatalf("opens %v, record %+v", h.tp.opens, a)
	}
	if !h.u.notBefore.IsZero() {
		t.Fatal("a refused guard started a backoff")
	}
	// Mid-attempt: the second part's dial on plain refuses after a
	// network failure — never a third connection.
	h2 := newUplHarness(t)
	h2.q.add(uplRID(1), "pass_failed", 100, 100)
	h2.tp.answer = func(n int, fronted bool, _ uploadBody) ([]byte, error) {
		if n == 1 {
			return nil, uplNetErr{errors.New("reset")}
		}
		return []byte(`{"ok":true}`), nil
	}
	h2.tp.openErr[false] = uplNetErr{fmt.Errorf("fetcher: dial: %w", refresh.ErrTunnelRequired)}
	h2.u.wake()
	if a := h2.last(t); a.Answer != AnswerTunnelRequired || a.Conns != 2 || a.PartsOK != 1 || a.Plain == nil || a.Plain.Dial != "local_blocked" {
		t.Fatalf("record %+v", a)
	}
}

// Env's skip reasons are recorded at most once per 10 minutes, and only
// when something waits to be sent.
func TestUpload_SkipRecordsRateLimited(t *testing.T) {
	h := newUplHarness(t)
	h.env.why = "tunnel_required"
	h.u.wake()
	if len(h.records()) != 0 {
		t.Fatal("a skip recorded with nothing due")
	}
	h.q.add(uplRID(1), "pass_failed", 100)
	h.u.wake()
	h.advance(5 * time.Minute)
	h.u.wake()
	r := h.records()
	if len(r) != 1 || r[0].Path != "skipped" || r[0].Why != "tunnel_required" || r[0].Front.Dial != "" || r[0].Conns != 0 {
		t.Fatalf("records %+v", r)
	}
	uplValid(t, r[0])
	h.advance(6 * time.Minute)
	h.env.why = "lifeline_strict"
	h.u.wake()
	if r := h.records(); len(r) != 2 || r[1].Why != "lifeline_strict" {
		t.Fatalf("records %+v", r)
	}
	if len(h.tp.opens) != 0 {
		t.Fatal("a skip dialled")
	}
}

// The recovery slot: its own budget, 30 s in all, never waits for a
// running attempt, skipped (unrecorded) when it may not run.
func TestUpload_RunOnceRecoverySlot(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	h.tp.openErr[true] = uplNetErr{errors.New("cut")}
	a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 1})
	if a.Path != "recovery" || fmt.Sprint(h.tp.opens) != "[true]" || a.Answer != AnswerNetwork {
		t.Fatalf("budget 1: opens %v, %+v", h.tp.opens, a)
	}
	if len(h.tp.deadline) != 1 || h.tp.deadline[0] > UploadRecoveryTimeout {
		t.Fatalf("the slot's bound %v", h.tp.deadline)
	}
	if len(h.records()) != 1 {
		t.Fatal("the slot's attempt was not recorded")
	}
	// In backoff now: skipped, unrecorded.
	if a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2}); a.Path != "skipped" || a.Why != "backoff" || len(h.records()) != 1 {
		t.Fatalf("%+v", a)
	}
	h.advance(2 * time.Minute)
	if a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 0}); a.Why != "budget" {
		t.Fatalf("budget 0: %+v", a)
	}
	// Budget 2: front, then plain.
	a = h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2})
	if a.Answer != "ok" || a.Conns != 2 {
		t.Fatalf("budget 2: %+v", a)
	}
	// Nothing due.
	if a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2}); a.Why != "nothing_due" {
		t.Fatalf("%+v", a)
	}

	// The caller's context ending (a disconnect) cancels the slot.
	c := newUplHarness(t)
	c.q.add(uplRID(1), "pass_failed", 100)
	c.tp.block = true
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	a = c.u.RunOnce(ctx, Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2})
	if a.Answer != AnswerCancelled || time.Since(start) > 2*time.Second || a.Conns != 1 {
		t.Fatalf("a cancelled slot: %+v after %v", a, time.Since(start))
	}
	if !c.u.notBefore.IsZero() {
		t.Fatal("a cancelled slot started a backoff")
	}

	// A slot while another attempt runs: busy, at once.
	b := newUplHarness(t)
	b.q.add(uplRID(1), "pass_failed", 100)
	b.tp.block = true
	go b.u.wake()
	for b.tp.postCount() == 0 && func() bool { b.tp.mu.Lock(); defer b.tp.mu.Unlock(); return len(b.tp.opens) == 0 }() {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if a := b.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2}); a.Why != "busy" {
		t.Fatalf("%+v", a)
	}
	b.u.Stop()
}

// The goroutine: a kick wakes it; Stop cancels an attempt in flight
// and returns promptly; nothing starts after Stop.
func TestUpload_LoopKickStopQuiesce(t *testing.T) {
	h := newUplHarness(t)
	h.u.now = time.Now
	h.q.add(uplRID(1), "pass_failed", 100)
	h.tp.block = true
	h.u.Start()
	h.u.Kick(10 * time.Millisecond)
	deadline := time.Now().Add(3 * time.Second)
	for {
		h.tp.mu.Lock()
		n := len(h.tp.opens)
		h.tp.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a kick did not wake the uploader")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Quiesce: the attempt in flight ends within 2 s; the uploader
	// goes on.
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	h.u.Quiesce()
	if time.Since(start) > 2*time.Second {
		t.Fatal("Quiesce took too long")
	}
	waitRec := func(n int) Attempt {
		end := time.Now().Add(2 * time.Second)
		for len(h.records()) < n {
			if time.Now().After(end) {
				t.Fatalf("no record %d", n)
			}
			time.Sleep(5 * time.Millisecond)
		}
		return h.records()[n-1]
	}
	if a := waitRec(1); a.Answer != AnswerCancelled {
		t.Fatalf("a quiesced attempt: %+v", a)
	}
	h.u.Kick(0)
	for func() bool { h.tp.mu.Lock(); defer h.tp.mu.Unlock(); return len(h.tp.opens) < 2 }() {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	start = time.Now()
	h.u.Stop()
	if time.Since(start) > 3*time.Second {
		t.Fatal("Stop took too long")
	}
	if a := waitRec(2); a.Answer != AnswerCancelled {
		t.Fatalf("a stopped attempt: %+v", a)
	}
	h.u.Kick(0)
	h.u.Start()
	time.Sleep(100 * time.Millisecond)
	h.tp.mu.Lock()
	defer h.tp.mu.Unlock()
	if len(h.tp.opens) != 2 {
		t.Fatal("an attempt after Stop")
	}
}

// A target not of the inbox's shape: the uploader never sends.
func TestUpload_BadTargetNeverSends(t *testing.T) {
	for _, tg := range []DropTarget{
		{URL: "https://example.com/macros/s/AKfycbTEST0000000000000001/exec", Slot: "AbCdEfGhIjK", Tok: "0123456789abcdefABCD_-"},
		{URL: uplURL, Slot: "short", Tok: "0123456789abcdefABCD_-"},
		{URL: uplURL, Slot: "AbCdEfGhIjK", Tok: "not a token"},
	} {
		h := newUplHarness(t)
		u := NewUploader(h.env, h.q, tg, nil)
		u.open = h.tp.open
		h.q.add(uplRID(1), "pass_failed", 100)
		u.wake()
		if a := u.RunOnce(context.Background(), h.env.route); a.Path != "skipped" {
			t.Fatalf("%+v", a)
		}
		if len(h.tp.opens) != 0 {
			t.Fatalf("%+v: sent", tg)
		}
	}
}

// A panic in an attempt makes the uploader inert and calls OnPanic.
func TestUpload_PanicMakesInert(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	called := make(chan struct{}, 1)
	h.u.OnPanic(func() { called <- struct{}{} })
	h.tp.answer = func(int, bool, uploadBody) ([]byte, error) { panic("boom") }
	a := h.u.RunOnce(context.Background(), Route{Dialer: uplNoDial{}, Path: "recovery", Conns: 2})
	if a.Path != "skipped" || a.Why != "internal" {
		t.Fatalf("%+v", a)
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("OnPanic was not called")
	}
	h.tp.answer = nil
	h.u.wake()
	if len(h.tp.opens) != 1 {
		t.Fatal("an attempt after a panic")
	}
}

// A Quiesce that comes after the decision (Env said go) but before the
// attempt registered itself still cancels it.
func TestUpload_QuiesceAfterDecision(t *testing.T) {
	h := newUplHarness(t)
	h.q.add(uplRID(1), "pass_failed", 100)
	h.env.hook = func() {
		h.env.hook = nil
		h.u.Quiesce()
	}
	h.u.wake()
	if a := h.last(t); a.Answer != AnswerCancelled || a.PartsOK != 0 {
		t.Fatalf("record %+v", a)
	}
	if h.q.ackedCount(uplRID(1)) != 0 {
		t.Fatal("a part went after a Quiesce")
	}
}

// uplQuietEnv answers why until a moment, then the route.
type uplQuietEnv struct {
	route Route
	mu    sync.Mutex
	why   string
	until time.Time
	words []string // every answer, "" for the route
}

func (e *uplQuietEnv) Route() (Route, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if time.Now().Before(e.until) {
		e.words = append(e.words, e.why)
		return Route{}, e.why
	}
	e.words = append(e.words, "")
	return e.route, ""
}

func (e *uplQuietEnv) Facts() (string, *bool) {
	v := true
	return "wifi", &v
}

func (e *uplQuietEnv) answers() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.words...)
}

func (h *uplHarness) waitPosts(t *testing.T, n int, within time.Duration) time.Duration {
	t.Helper()
	start := time.Now()
	for h.tp.postCount() < n {
		if time.Since(start) > within {
			t.Fatalf("no POST within %s (posts %d, records %+v)", within, h.tp.postCount(), h.records())
		}
		time.Sleep(5 * time.Millisecond)
	}
	return time.Since(start)
}

// The field order of the nightly red (report-drop, 2026-12-13 on): test
// mode turns on and kicks for 30 s on; a pass ends a moment later and
// kicks for 30 s on from then; reports are queued and kick again. The
// first wake meets the pass's quiet (`settle`). The later kicks must
// still bring a wake — they were dropped for the earlier one, and the
// next wake came at the 5-minute tick. Scaled down; the tick and the
// quiet retry out of reach.
func TestUpload_LaterKickIsNotDropped(t *testing.T) {
	h := newUplHarness(t)
	env := &uplQuietEnv{route: h.env.route, why: "settle"}
	h.u.env = env
	h.u.now = time.Now
	h.u.quietRetry = time.Hour
	h.q.add(uplRID(1), "restart", 100)
	t0 := time.Now()
	env.mu.Lock()
	env.until = t0.Add(400 * time.Millisecond) // the pass's quiet
	env.mu.Unlock()
	h.u.Start()
	defer h.u.Stop()
	h.u.Kick(100 * time.Millisecond) // test mode on: wakes inside the quiet
	time.Sleep(20 * time.Millisecond)
	h.u.Kick(400 * time.Millisecond) // the pass's end: wakes after the quiet
	h.u.Kick(410 * time.Millisecond) // a report queued
	h.waitPosts(t, 1, 3*time.Second)
	if took := time.Since(t0); took < 400*time.Millisecond {
		t.Fatalf("an attempt in the quiet, after %s", took)
	}
	if w := env.answers(); len(w) < 2 || w[0] != "settle" || w[len(w)-1] != "" {
		t.Fatalf("Env answers %v: want settle first, then the route", w)
	}
	if a := h.last(t); a.Path != "direct" || a.Answer != AnswerOK {
		t.Fatalf("record %+v", a)
	}
}

// A wake that meets a short quiet (a liveness check, a network test that
// queued nothing: nothing kicks when it ends) asks again after
// UploadQuietRetry while something is due — not at the 5-minute tick.
func TestUpload_QuietSkipAsksAgain(t *testing.T) {
	for word := range quietWords {
		t.Run(word, func(t *testing.T) {
			h := newUplHarness(t)
			env := &uplQuietEnv{route: h.env.route, why: word, until: time.Now().Add(500 * time.Millisecond)}
			h.u.env = env
			h.u.now = time.Now
			h.u.quietRetry = 600 * time.Millisecond
			h.q.add(uplRID(1), "pass_failed", 100)
			h.u.Start()
			defer h.u.Stop()
			h.u.Kick(0)
			h.waitPosts(t, 1, 3*time.Second)
			if w := env.answers(); len(w) != 2 || w[0] != word || w[1] != "" {
				t.Fatalf("Env answers %v", w)
			}
		})
	}
}

// Not after a word that only an event ends (tunnel_required: the pass
// that heals the route kicks; lifeline_strict: the person), and not when
// nothing is due.
func TestUpload_NoQuietRetryWhenNotQuietOrNothingDue(t *testing.T) {
	for _, c := range []struct {
		why string
		due bool
	}{{"tunnel_required", true}, {"lifeline_strict", true}, {"no_network", true}, {"check", false}} {
		t.Run(fmt.Sprintf("%s/due=%v", c.why, c.due), func(t *testing.T) {
			h := newUplHarness(t)
			env := &uplQuietEnv{route: h.env.route, why: c.why, until: time.Now().Add(time.Hour)}
			h.u.env = env
			h.u.now = time.Now
			h.u.quietRetry = 20 * time.Millisecond
			if c.due {
				h.q.add(uplRID(1), "pass_failed", 100)
			}
			h.u.Start()
			defer h.u.Stop()
			h.u.Kick(0)
			end := time.Now().Add(2 * time.Second)
			for len(env.answers()) < 1 {
				if time.Now().After(end) {
					t.Fatal("the kick did not wake the uploader")
				}
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond)
			if w := env.answers(); len(w) != 1 {
				t.Fatalf("Env asked %d times (%v): a retry without a quiet word or anything due", len(w), w)
			}
		})
	}
}

// A quiet that lasts (a long pass in a blackout, a network test that
// never ends) is asked about again 30 s, 1, 2 and 4 min after — each
// retry in a row twice as long — and then only at the tick: never a
// wake every 30 s for as long as it lasts. Scaled down: 20 ms doubling,
// capped at 200 ms (20, 40, 80, 160: four retries).
func TestUpload_QuietRetryBacksOffAndStops(t *testing.T) {
	h := newUplHarness(t)
	env := &uplQuietEnv{route: h.env.route, why: "pass", until: time.Now().Add(time.Hour)}
	h.u.env = env
	h.u.now = time.Now
	h.u.quietRetry = 20 * time.Millisecond
	h.u.quietCap = 200 * time.Millisecond
	h.q.add(uplRID(1), "pass_failed", 100)
	h.u.Start()
	defer h.u.Stop()
	h.u.Kick(0)
	time.Sleep(1200 * time.Millisecond)
	if w := env.answers(); len(w) != 5 {
		t.Fatalf("Env asked %d times (%v): want the kick's wake and four retries", len(w), w)
	}
	// The streak ends when the quiet does: a later quiet gets its 30 s
	// retry again.
	env.mu.Lock()
	env.until = time.Now()
	env.mu.Unlock()
	h.u.Kick(0)
	h.waitPosts(t, 1, 3*time.Second)
	if h.u.quietStreak != 0 {
		t.Fatalf("streak %d after a wake that found the route", h.u.quietStreak)
	}
}
