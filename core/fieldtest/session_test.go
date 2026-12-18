//go:build !nofieldtest

package fieldtest

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	ftr "daal/bundle-go/fieldtestreport"
	"daal/core/bootstrap"
	"daal/core/refresh"
	"daal/core/routestore"
)

// ---- rig ---------------------------------------------------------------------

// memStore is a Store in memory (PutSecret keeps a copy, as the real one
// keeps the ciphertext; it zeroes what it was handed, like the real one).
type memStore struct {
	mu   sync.Mutex
	m    map[string][]byte
	fail atomic.Bool
	// readFail: reads of keys with this prefix fail (not "absent");
	// listFail: listing fails.
	readFail atomic.Pointer[string]
	listFail atomic.Bool
}

func newMemStore() *memStore { return &memStore{m: map[string][]byte{}} }

func (s *memStore) GetSecret(k string) ([]byte, error) {
	if p := s.readFail.Load(); p != nil && strings.HasPrefix(k, *p) {
		return nil, fmt.Errorf("decrypt")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[k]
	if !ok {
		return nil, fmt.Errorf("absent: %w", sql.ErrNoRows)
	}
	return append([]byte(nil), v...), nil
}

func (s *memStore) PutSecret(k string, v []byte) error {
	if s.fail.Load() {
		return fmt.Errorf("disk")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[k] = append([]byte(nil), v...)
	for i := range v {
		v[i] = 0
	}
	return nil
}

func (s *memStore) DeleteSecret(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, k)
	return nil
}

func (s *memStore) ListSecretKeys(p string) ([]string, error) {
	if s.listFail.Load() {
		return nil, fmt.Errorf("db")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.m {
		if strings.HasPrefix(k, p) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (s *memStore) keys(p string) []string {
	out, _ := s.ListSecretKeys(p)
	return out
}

// fakeHost is the engine's side.
type fakeHost struct {
	diag    func() json.RawMessage
	deny    []string
	denyErr atomic.Bool
	probe   *fieldreport.Report
}

func (h *fakeHost) Diagnostics() json.RawMessage {
	if h.diag != nil {
		return h.diag()
	}
	return json.RawMessage(`{"version":"daal-core 0.9.0+v3-share","auto":{"state":"idle"}}`)
}
func (h *fakeHost) Deny() ([]string, error) {
	if h.denyErr.Load() {
		return nil, fmt.Errorf("store")
	}
	return h.deny, nil
}
func (h *fakeHost) PackOf() map[string]string { return map[string]string{"r1": "pack-one"} }
func (h *fakeHost) NetMem() []ftr.NetMem      { return nil }
func (h *fakeHost) LastProbe() (*fieldreport.Report, time.Time) {
	return h.probe, time.Now()
}
func (h *fakeHost) Engine() string { return "daal-core 0.9.0+v3-share" }

// clock is a settable clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)} }
func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

const testDrop = "https://script.google.com/macros/s/AKfycbz0123456789abcdefABCDEF_-xyz/exec"

// testKey is a report key and its address.
func testKey(t *testing.T) ([32]byte, string) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var priv, pub [32]byte
	copy(priv[:], k.Bytes())
	copy(pub[:], k.PublicKey().Bytes())
	return priv, fieldreport.EncodeAddress(pub)
}

func testMember(reportTo string) bundle.FieldTestMember {
	slot := "AbCdEfGhIjk"
	return bundle.FieldTestMember{Until: "2027-01-20", ReportTo: reportTo, Drop: testDrop, Slot: slot,
		Tok: bundle.FieldTestDropToken([]byte(strings.Repeat("k", 32)), slot)}
}

func testGate(m bundle.FieldTestMember) bundle.FieldTestGate {
	slots := []string{bundle.FieldTestSlotRef(m.Slot)}
	for i := 0; len(slots) < bundle.FieldTestGateSlots; i++ {
		slots = append(slots, bundle.FieldTestSlotRef(fmt.Sprintf("decoy%06d", i)))
	}
	return bundle.FieldTestGate{Until: "2027-01-20", ReportTo: m.ReportTo, DropRef: bundle.FieldTestDropRef(m.Drop), Slots: slots}
}

type rig struct {
	t    *testing.T
	st   Store
	ms   *memStore
	host *fakeHost
	clk  *clock
	priv [32]byte
	act  Active
	s    *Session
	offs chan string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	priv, addr := testKey(t)
	m := testMember(addr)
	ms := newMemStore()
	r := &rig{t: t, st: ms, ms: ms, host: &fakeHost{}, clk: newClock(), priv: priv, offs: make(chan string, 8),
		act: Active{RouteID: "r1", Member: m, Until: time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC), SlotRef: bundle.FieldTestSlotRef(m.Slot)}}
	return r
}

func (r *rig) start() *Session {
	r.t.Helper()
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, NoUploader: true, Now: r.clk.now,
		OnOff: func(w string) { r.offs <- w }})
	r.t.Cleanup(func() { r.s.Stop(StopKeep) })
	return r.s
}

// mustStart starts a session or fails the test.
func mustStart(t *testing.T, cfg Config) *Session {
	t.Helper()
	s, err := Start(cfg)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	return s
}

// sync waits until the recorder has handled everything handed to it.
func (r *rig) sync() {
	r.t.Helper()
	done := make(chan struct{})
	deadline := time.After(10 * time.Second)
	for {
		select {
		case r.s.evCh <- func() { close(done) }:
			select {
			case <-done:
				// One more round: a pass handed over before may still be
				// on passCh (select order is random).
				for len(r.s.passCh) > 0 || len(r.s.logCh) > 0 {
					time.Sleep(time.Millisecond)
				}
				d2 := make(chan struct{})
				r.s.evCh <- func() { close(d2) }
				<-d2
				return
			case <-deadline:
				r.t.Fatal("recorder did not drain")
			}
		case <-deadline:
			r.t.Fatal("recorder busy")
		}
	}
}

func (r *rig) outbox() []outEntry {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return append([]outEntry(nil), r.s.s.Outbox...)
}

func (r *rig) triggers() []string {
	var out []string
	for _, e := range r.outbox() {
		out = append(out, e.Trigger)
	}
	return out
}

// open decrypts a queued report.
func (r *rig) open(rid string) *ftr.Bundle {
	r.t.Helper()
	var v outValue
	if !getJSON(r.st, KeyOutPrefix+rid, &v) {
		r.t.Fatalf("no outbox value for %s", rid)
	}
	_, b, err := ftr.Open(v.Sealed, r.priv)
	if err != nil || b == nil {
		r.t.Fatalf("open: %v", err)
	}
	return b
}

func failedPass(at time.Time, verdict string, tries int) PassIn {
	p := PassIn{Start: at, Dur: 3 * time.Second, Origin: "auto", Verdict: verdict, Candidates: tries, NetID: "net-1"}
	for i := 0; i < tries; i++ {
		p.Tries = append(p.Tries, TryIn{RouteID: fmt.Sprintf("r%d", i+1), Family: "vless-reality", Result: "failed",
			Category: "timeout", RelayKey: RelayKey("relay-a.example"), Took: time.Second, Phase: "reach", Stop: "timeout"})
	}
	return p
}

func carriedPass(at time.Time) PassIn {
	return PassIn{Start: at, Dur: time.Second, Origin: "auto", Verdict: "connected", Candidates: 1, NetID: "net-1", Carried: true,
		Tries: []TryIn{{RouteID: "r1", Family: "vless-reality", Result: "carried", RelayKey: RelayKey("relay-a.example")}}}
}

// ---- tests -------------------------------------------------------------------

func TestRings_SurviveStoreCloseAndReopen(t *testing.T) {
	dir := t.TempDir()
	st, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t)
	r.st = st
	s := r.start()
	s.PassEnd(carriedPass(r.clk.now()))
	v := true
	s.HostFacts("wifi", &v, nil, "net-1")
	s.Log(0, "auto done connected=true")
	r.sync()
	s.Stop(StopShutdown)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st2, err := routestore.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	r.st = st2
	s2 := r.start()
	s2.mu.Lock()
	defer s2.mu.Unlock()
	if len(s2.rs.pass.items) != 1 || !strings.HasPrefix(s2.rs.pass.items[0].Verdict, "connected") {
		t.Fatalf("pass ring after reopen: %+v", s2.rs.pass.items)
	}
	if len(s2.rs.net.items) != 1 || s2.rs.net.items[0].Kind != "wifi" {
		t.Fatalf("net ring after reopen: %+v", s2.rs.net.items)
	}
	if len(s2.rs.log.items) != 1 {
		t.Fatalf("log ring after reopen: %+v", s2.rs.log.items)
	}
	kinds := ""
	for _, l := range s2.rs.life.items {
		kinds += l.Kind + ","
	}
	if !strings.Contains(kinds, "engine_shutdown") || strings.Count(kinds, "test_mode") != 2 {
		t.Fatalf("life after reopen: %s", kinds)
	}
	// No address in any stored value, in plaintext.
	keys, _ := st2.ListSecretKeys(KeyPrefix)
	for _, k := range keys {
		b, _ := st2.GetSecret(k)
		if strings.Contains(string(b), "relay-a.example") {
			t.Fatalf("%s holds the relay host", k)
		}
	}
}

func TestPass_SecondAllCoolingDownKeepsTheFirst(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_cooling_down", 0))
	r.sync()
	r.clk.add(time.Minute)
	s.PassEnd(failedPass(r.clk.now(), "all_cooling_down", 0))
	r.sync()
	s.mu.Lock()
	ps := append([]ftr.Pass(nil), s.rs.pass.items...)
	s.mu.Unlock()
	if len(ps) != 2 || ps[0].N != 1 || ps[1].N != 2 || ps[0].Start == ps[1].Start {
		t.Fatalf("passes: %+v", ps)
	}
	// One report (20 min cap), and it carries both passes once the
	// second is in.
	if got := r.triggers(); len(got) != 1 || got[0] != "pass_failed" {
		t.Fatalf("outbox: %v", got)
	}
	// The pass ring is written at once (§3.6), not at the minute flush,
	// as segments of passSeg passes (one key here).
	var stored []ftr.Pass
	if !getJSON(r.st, KeyRingPrefix+"pass:0", &stored) || len(stored) != 2 {
		t.Fatalf("stored pass ring: %d", len(stored))
	}
}

// A pass rewrites only its own segment of the pass ring, never the whole
// ring (Repair 1, EV-3); a reopened session reads every segment back,
// and segments left empty by the count cap are deleted.
func TestPass_RingIsWrittenInSegments(t *testing.T) {
	r := newRig(t)
	s := r.start()
	n := 200 + passSeg + 3
	for i := 0; i < n; i++ {
		s.PassEnd(PassIn{Start: r.clk.now(), Dur: time.Millisecond, Origin: "auto", Verdict: "cancelled", NetID: "n"})
		r.sync()
		r.clk.add(time.Second)
	}
	keys, err := r.st.ListSecretKeys(KeyRingPrefix + "pass")
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, k := range keys {
		var part []ftr.Pass
		if !getJSON(r.st, k, &part) {
			t.Fatalf("%s unreadable", k)
		}
		if len(part) > passSeg {
			t.Fatalf("%s holds %d passes", k, len(part))
		}
		total += len(part)
	}
	if total != 200 || len(keys) > 200/passSeg+1 {
		t.Fatalf("stored %d passes in %d keys", total, len(keys))
	}
	s.Stop(StopKeep)
	s2 := r.start()
	s2.mu.Lock()
	defer s2.mu.Unlock()
	items := s2.rs.pass.items
	if len(items) != 200 || items[0].N != n-199 || items[199].N != n {
		t.Fatalf("reopened: %d passes, first %d", len(items), items[0].N)
	}
}

func TestPass_NoCandidatePassIsRecordedAndFires(t *testing.T) {
	r := newRig(t)
	s := r.start()
	p := PassIn{Start: r.clk.now(), Dur: time.Millisecond, Origin: "auto", Verdict: "no_usable_route", NetID: "n", NoCandidate: true}
	s.PassEnd(p)
	r.sync()
	s.mu.Lock()
	n := len(s.rs.pass.items)
	s.mu.Unlock()
	if n != 1 {
		t.Fatalf("no-candidate pass not recorded (%d)", n)
	}
	out := r.outbox()
	if len(out) != 1 || out[0].Trigger != "pass_failed" {
		t.Fatalf("outbox: %+v", out)
	}
	b := r.open(out[0].RID)
	if len(b.Passes) != 1 || len(b.Passes[0].Tries) != 0 || b.Passes[0].Candidates != 0 {
		t.Fatalf("bundle passes: %+v", b.Passes)
	}
	if b.App.Build != "fieldtest" || !strings.HasSuffix(b.App.Commit, "-ft") || b.Tester.SlotRef != r.act.SlotRef[:8] {
		t.Fatalf("app/tester: %+v %+v", b.App, b.Tester)
	}
}

// TestAppSectionFrom: the build stamps (tools/build-engine-android.sh)
// name the app's version and the Settings commit id; junk or overlong
// stamps fall back, and no case ever gets a report refused at seal time.
func TestAppSectionFrom(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 2))
	r.sync()
	out := r.outbox()
	if len(out) != 1 {
		t.Fatalf("outbox: %+v", out)
	}
	b := r.open(out[0].RID)
	const eng = "daal-core 0.9.0+v3-share"
	cases := []struct {
		name, engine, ver, commit string
		wantVer, wantCommit       string // "" = fallback (not checked exactly)
	}{
		{"stamped", eng, "0.3.0", "06e0620-ft", "0.3.0", "06e0620-ft"},
		{"stamped without -ft", eng, "0.3.0", "06e0620", "0.3.0", "06e0620-ft"},
		{"dirty test", eng, "0.3.0", "06e0620-dirty-test-ft", "0.3.0", "06e0620-dirty-test-ft"},
		{"longest kept (24)", eng, "0.3.0", "0123456789-dirty-test-ft", "0.3.0", "0123456789-dirty-test-ft"},
		{"hash too long", eng, "0.3.0", "0123456789ab-dirty-test-ft", "0.3.0", ""},
		{"no stamps", "daal-core 0.9.0", "", "", "0.9.0", ""},
		{"junk stamps", eng, "0.3.0 (x)", "zz", "0.9.0", ""},
		{"spaces in commit", eng, " 0.3.0 ", "06e0620 -X x", "0.3.0", ""},
		{"no engine", "", "", "", "0", ""},
	}
	for _, c := range cases {
		a := appSectionFrom(c.engine, c.ver, c.commit)
		if a.Version != c.wantVer {
			t.Errorf("%s: version %q, want %q", c.name, a.Version, c.wantVer)
		}
		if c.wantCommit != "" && a.Commit != c.wantCommit {
			t.Errorf("%s: commit %q, want %q", c.name, a.Commit, c.wantCommit)
		}
		if !strings.HasSuffix(a.Commit, "-ft") || strings.HasSuffix(a.Commit, "-ft-ft") {
			t.Errorf("%s: commit %q must end in one -ft", c.name, a.Commit)
		}
		if c.wantCommit == "" && strings.HasPrefix(a.Commit, "0123456789ab") {
			t.Errorf("%s: overlong stamp kept: %q", c.name, a.Commit)
		}
		if a.Build != "fieldtest" || (c.engine != "" && a.Engine != c.engine) {
			t.Errorf("%s: %+v", c.name, a)
		}
		bb := *b
		bb.App = a
		if err := bb.Validate(nil); err != nil {
			t.Errorf("%s: %+v refused: %v", c.name, a, err)
		}
	}
}

func TestCoalescing_PassFailedReconnectedRestartDaily(t *testing.T) {
	r := newRig(t)
	s := r.start()
	// pass_failed: one per 20 min.
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 2))
	r.sync()
	r.clk.add(5 * time.Minute)
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 2))
	r.sync()
	if got := r.triggers(); strings.Join(got, ",") != "pass_failed" {
		t.Fatalf("after 2 fails in 5 min: %v", got)
	}
	r.clk.add(16 * time.Minute)
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 2))
	r.sync()
	if got := r.triggers(); strings.Join(got, ",") != "pass_failed,pass_failed" {
		t.Fatalf("after 21 min: %v", got)
	}
	// reconnected: once per outage.
	r.clk.add(time.Minute)
	s.PassEnd(carriedPass(r.clk.now()))
	r.clk.add(time.Minute)
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	if got := r.triggers(); strings.Count(strings.Join(got, ","), "reconnected") != 1 {
		t.Fatalf("reconnected: %v", got)
	}
	// restart: one per 30 min; a user stop never.
	crash := `{"kind":"process_start","exit":{"reason":"low_memory"},"vpn_wanted":true,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F"}`
	quiet := `{"kind":"process_start","exit":{"reason":"user_requested"},"vpn_wanted":false,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F"}`
	ev := func(raw string) {
		e, err := ParseEvent([]byte(raw), r.clk.now())
		if err != nil {
			t.Fatal(err)
		}
		s.Event(e)
		r.sync()
	}
	count := func(tr string) int { return strings.Count(strings.Join(r.triggers(), ","), tr) }
	ev(quiet)
	if count("restart") != 0 {
		t.Fatal("restart on a user stop")
	}
	ev(crash)
	r.clk.add(10 * time.Minute)
	ev(crash)
	if count("restart") != 1 {
		t.Fatalf("restart within 30 min: %v", r.triggers())
	}
	r.clk.add(21 * time.Minute)
	ev(crash)
	if count("restart") != 2 {
		t.Fatalf("restart after 31 min: %v", r.triggers())
	}
	// daily: 24 h after the last report, only with something recorded.
	r.clk.add(23 * time.Hour)
	s.tick()
	if count("daily") != 0 {
		t.Fatal("daily before 24 h")
	}
	r.clk.add(2 * time.Hour)
	s.tick()
	if count("daily") != 0 {
		t.Fatal("daily with nothing recorded since the last report")
	}
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	r.clk.add(time.Minute)
	s.tick()
	if count("daily") != 1 {
		t.Fatalf("daily: %v", r.triggers())
	}
	r.clk.add(25 * time.Hour)
	s.tick()
	if count("daily") != 1 {
		t.Fatal("daily with nothing recorded since")
	}
}

func TestOutbox_OrderBoundsAndAcks(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	r.clk.add(time.Minute)
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	parts := s.Due(16, 512<<10)
	if len(parts) != 2 || parts[0].RID != r.outbox()[1].RID {
		t.Fatalf("reconnected is not first: %+v / %+v", parts, r.outbox())
	}
	for _, p := range parts {
		s.Acked(p.RID, p.I)
	}
	if len(r.outbox()) != 0 || len(r.ms.keys(KeyOutPrefix)) != 0 || s.Status().Sent != 2 {
		t.Fatalf("after acks: %+v sent=%d", r.outbox(), s.Status().Sent)
	}
	// Bounds: 30 reports; a reconnected report is not dropped while
	// another is droppable.
	s.mu.Lock()
	sealed := []byte(strings.Repeat("x", 100))
	for i := 0; i < 35; i++ {
		tr := "pass_failed"
		if i == 0 {
			tr = "reconnected"
		}
		r.clk.add(time.Second)
		if err := s.queueLocked(tr, r.clk.now(), sealed); err != nil {
			s.mu.Unlock()
			t.Fatal(err)
		}
	}
	out := append([]outEntry(nil), s.s.Outbox...)
	dropped := s.s.Dropped
	s.mu.Unlock()
	if len(out) != 30 || out[0].Trigger != "reconnected" || dropped.Reports != 5 {
		t.Fatalf("bounds: %d first=%s dropped=%+v", len(out), out[0].Trigger, dropped)
	}
	// 14 days.
	r.clk.add(15 * 24 * time.Hour)
	_ = s.Due(1, 1<<20)
	if len(r.outbox()) != 0 {
		t.Fatalf("expired reports kept: %d", len(r.outbox()))
	}
}

func TestOff_WipesAndNothingIsDueAfter(t *testing.T) {
	r := newRig(t)
	_ = AddRevoked(r.st, "OtherSlot01")
	_ = r.st.PutSecret(bundle.FieldTestMemberStoreKey("r1"), []byte(`{}`))
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	s.Log(0, "x")
	r.sync()
	if len(r.outbox()) != 1 || !HasLeftovers(r.st) {
		t.Fatal("nothing queued")
	}
	s.Stop(StopWipe)
	if HasLeftovers(r.st) {
		t.Fatalf("left: %v", r.ms.keys(KeyPrefix))
	}
	if len(r.ms.keys(KeyRevoked)) != 1 || len(r.ms.keys(KeyMemberPfx)) != 1 {
		t.Fatalf("revoked list or member wiped by the session: %v", r.ms.keys(KeyPrefix))
	}
	if p := s.Due(16, 1<<20); len(p) != 0 || s.HasDue() || s.Status().On {
		t.Fatalf("due after OFF: %d", len(p))
	}
	// Hooks after OFF record nothing.
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	s.Log(0, "y")
	time.Sleep(20 * time.Millisecond)
	if HasLeftovers(r.st) {
		t.Fatal("a hook after OFF wrote")
	}
}

func TestTruncation_LogFirstThenOldPasses(t *testing.T) {
	r := newRig(t)
	s := r.start()
	rng := mrand.New(mrand.NewSource(7))
	words := func(n int) string {
		var b strings.Builder
		for b.Len() < n {
			w := make([]byte, 3+rng.Intn(5))
			for i := range w {
				w[i] = byte('a' + rng.Intn(26))
			}
			b.Write(w)
			b.WriteByte(' ')
		}
		return strings.TrimSpace(b.String())[:n-1]
	}
	s.mu.Lock()
	for i := 0; i < 2000; i++ {
		s.rs.log.add(ftr.LogLine{T: ftr.Time(r.clk.now()), M: words(120)})
	}
	for i := 0; i < 200; i++ {
		p := ftr.Pass{N: i + 1, Start: ftr.Time(r.clk.now().Add(time.Duration(i) * time.Second)), Origin: "auto", Verdict: "all_failed", NetRef: NetRef("n")}
		for k := 0; k < 12; k++ {
			p.Tries = append(p.Tries, ftr.Try{Route: "r1", PackRef: "00000000", Family: "vless-reality", Relay: 1, Result: "failed", Msg: words(150)})
		}
		s.rs.pass.add(p)
	}
	s.s.LastRecorded = ftr.Time(r.clk.now())
	s.mu.Unlock()
	if !s.makeReport("person", nil) {
		t.Fatal("no report made")
	}
	out := r.outbox()
	b := r.open(out[0].RID)
	if b.Cut.Log == 0 {
		t.Fatalf("log not cut first: %+v", b.Cut)
	}
	if b.Cut.Passes > 0 && len(b.Log) != 0 {
		t.Fatalf("passes cut while log lines remain: %+v log=%d", b.Cut, len(b.Log))
	}
	if n := len(b.Passes); n == 0 || b.Passes[n-1].N != 200 {
		t.Fatalf("newest pass not kept: %d", n)
	}
}

func TestEvent_OperatorWithDotsBecomesALabel(t *testing.T) {
	r := newRig(t)
	s := r.start()
	e, err := ParseEvent([]byte(`{"kind":"net","type":"cellular","validated":true,"metered":true,"roaming":false,"captive":false,"ipv6":false,"sim_mccmnc":"43211","sim_operator":"MCI.Hamrah-e.Aval","net_operator":"IR.MCI","dns":["10.0.0.1"]}`), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.Net.SimOperator, ".") || e.Net.SimOperator == "" {
		t.Fatalf("label %q", e.Net.SimOperator)
	}
	s.Event(e)
	r.sync()
	if !s.makeReport("person", nil) {
		t.Fatal("bundle not made")
	}
	b := r.open(r.outbox()[0].RID)
	if len(b.Networks) != 1 || b.Networks[0].SimOperator != e.Net.SimOperator {
		t.Fatalf("networks: %+v", b.Networks)
	}
	for _, bad := range []string{`{"kind":"nope"}`, `{"kind":"net"}`, `not json`, `{"kind":"vpn","what":"start","gen":1,"origin":"user","why":"x","retry":0,"extra":1}`} {
		if _, err := ParseEvent([]byte(bad), r.clk.now()); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

// newestNet is the newest network row the session holds.
func newestNet(t *testing.T, s *Session) ftr.Net {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.rs.net.items
	if len(items) == 0 {
		t.Fatal("no network rows")
	}
	return items[len(items)-1]
}

const phoneNetWiFi = `{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":false,"sim_mccmnc":"","sim_operator":"","net_operator":"","dns":["192.168.1.1"],"private_dns":"off"}`

func TestHostFacts_KeepsPhoneFactsFromEvent(t *testing.T) {
	r := newRig(t)
	s := r.start()
	e, err := ParseEvent([]byte(phoneNetWiFi), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	s.Event(e)
	r.sync()
	yes, no := true, false
	s.HostFacts("wifi", &yes, &no, "idA")
	r.sync()
	n := newestNet(t, s)
	if len(n.DNSServers) != 1 || n.DNSServers[0] != "192.168.1.1" || n.PrivateDNS != "off" || n.NetRef != NetRef("idA") {
		t.Fatalf("newest row lost the phone facts: %+v", n)
	}
}

// TestStart_SeedsPhoneFactsOnSameNetwork: a new session (hand-over,
// resume, engine re-init) on an unchanged network keeps the phone facts
// of the last kept row; on another network it never does.
func TestStart_SeedsPhoneFactsOnSameNetwork(t *testing.T) {
	r := newRig(t)
	s := r.start()
	e, err := ParseEvent([]byte(phoneNetWiFi), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	s.Event(e)
	r.sync()
	yes, no := true, false
	s.HostFacts("wifi", &yes, &no, "idA")
	r.sync()
	s.Stop(StopKeep)

	r.clk.add(time.Minute)
	s2 := r.start()
	s2.HostFacts("wifi", &no, &no, "idA")
	r.sync()
	n := newestNet(t, s2)
	if n.NetRef != NetRef("idA") || n.Validated == nil || *n.Validated {
		t.Fatalf("host facts not taken: %+v", n)
	}
	if len(n.DNSServers) != 1 || n.DNSServers[0] != "192.168.1.1" || n.PrivateDNS != "off" {
		t.Fatalf("same network, phone facts not kept: %+v", n)
	}
	s2.Stop(StopKeep)

	r.clk.add(time.Minute)
	s3 := r.start()
	s3.HostFacts("wifi", &yes, &no, "idB")
	r.sync()
	n = newestNet(t, s3)
	if n.NetRef != NetRef("idB") || len(n.DNSServers) != 0 || n.PrivateDNS != "unknown" {
		t.Fatalf("other network inherited phone facts: %+v", n)
	}
}

const phoneNetCell = `{"kind":"net","type":"cellular","validated":true,"metered":true,"roaming":false,"captive":false,"ipv6":true,"sim_mccmnc":"43211","sim_operator":"MCI","net_operator":"MCI","dns":["10.0.0.1"],"private_dns":"opportunistic"}`

func phoneEvent(t *testing.T, r *rig, s *Session, raw string) {
	t.Helper()
	e, err := ParseEvent([]byte(raw), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	s.Event(e)
	r.sync()
}

// TestHostFacts_NetworkChangeNeverTakesTheOldNetworksPhoneFacts: inside
// a session, a new network starts with no phone facts (or the newest
// kept row of that same network), never the facts of the one before.
func TestHostFacts_NetworkChangeNeverTakesTheOldNetworksPhoneFacts(t *testing.T) {
	r := newRig(t)
	s := r.start()
	yes, no := true, false
	s.HostFacts("wifi", &yes, &no, "idA")
	r.sync()
	r.clk.add(2 * time.Second)
	phoneEvent(t, r, s, phoneNetWiFi)

	r.clk.add(time.Minute)
	s.HostFacts("cellular", &yes, &yes, "idB")
	r.sync()
	n := newestNet(t, s)
	if n.NetRef != NetRef("idB") || n.Kind != "cellular" || len(n.DNSServers) != 0 || n.PrivateDNS != "unknown" {
		t.Fatalf("new network took the old one's phone facts: %+v", n)
	}
	r.clk.add(2 * time.Second)
	phoneEvent(t, r, s, phoneNetCell)
	n = newestNet(t, s)
	if n.NetRef != NetRef("idB") || len(n.DNSServers) != 1 || n.DNSServers[0] != "10.0.0.1" {
		t.Fatalf("phone facts not filed under the new network: %+v", n)
	}

	// Back on A: its own kept facts, not B's.
	r.clk.add(time.Minute)
	s.HostFacts("wifi", &yes, &no, "idA")
	r.sync()
	n = newestNet(t, s)
	if n.NetRef != NetRef("idA") || len(n.DNSServers) != 1 || n.DNSServers[0] != "192.168.1.1" || n.PrivateDNS != "off" {
		t.Fatalf("back on A: %+v", n)
	}
}

// TestHostFacts_PhoneFactsJustAheadOfAChangeAreTheNewNetworks: Android
// tells the two sides of one change separately; a `net` event that came
// just before the engine's new network is that network's.
func TestHostFacts_PhoneFactsJustAheadOfAChangeAreTheNewNetworks(t *testing.T) {
	r := newRig(t)
	s := r.start()
	yes, no := true, false
	s.HostFacts("wifi", &yes, &no, "idA")
	r.sync()
	r.clk.add(2 * time.Second)
	phoneEvent(t, r, s, phoneNetWiFi)

	r.clk.add(time.Minute)
	phoneEvent(t, r, s, phoneNetCell) // the phone side first
	r.clk.add(time.Second)
	s.HostFacts("cellular", &yes, &yes, "idB")
	r.sync()
	n := newestNet(t, s)
	if n.NetRef != NetRef("idB") || len(n.DNSServers) != 1 || n.DNSServers[0] != "10.0.0.1" {
		t.Fatalf("facts that came just ahead were lost: %+v", n)
	}

	// Long after the last event, a change takes nothing.
	r.clk.add(time.Minute)
	s.HostFacts("wifi", &yes, &no, "idC")
	r.sync()
	n = newestNet(t, s)
	if n.NetRef != NetRef("idC") || len(n.DNSServers) != 0 || n.PrivateDNS != "unknown" {
		t.Fatalf("idC: %+v", n)
	}
}

func TestBundle_DenySetAndSecretsNeverInAReport(t *testing.T) {
	r := newRig(t)
	r.host.deny = []string{"relay-a.example", "203.0.113.9"}
	s := r.start()
	m := r.act.Member
	s.Log(0, "dial relay-a.example failed")
	s.Log(0, "token "+m.Tok+" slot "+m.Slot)
	s.Log(0, "upload to "+m.Drop)
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	out := r.outbox()
	if len(out) != 1 {
		t.Fatalf("outbox %v", out)
	}
	b := r.open(out[0].RID)
	raw, _ := json.Marshal(b)
	for _, bad := range []string{"relay-a.example", m.Tok, m.Slot, "AKfycbz0123456789abcdefABCDEF_-xyz", "203.0.113.9"} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("bundle holds %q", bad)
		}
	}
	if len(b.Passes) != 1 || b.Passes[0].Tries[0].Relay != 1 || b.Passes[0].Tries[0].PackRef != ftr.PackRef("pack-one") {
		t.Fatalf("try: %+v", b.Passes[0].Tries)
	}
}

func TestPersonReport_ArmorCachedTwoMinutes(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	a1, n1, q1, err := s.PersonReport()
	if err != nil || a1 == "" || n1 < 1 || !q1 {
		t.Fatalf("person: %d %v %v", n1, q1, err)
	}
	a2, _, _, err := s.PersonReport()
	if err != nil || a2 != a1 || len(r.outbox()) != 1 {
		t.Fatalf("second tap: same=%v outbox=%d", a2 == a1, len(r.outbox()))
	}
	r.clk.add(3 * time.Minute)
	a3, _, _, _ := s.PersonReport()
	if a3 == a1 || len(r.outbox()) != 2 {
		t.Fatalf("after 2 min: outbox=%d", len(r.outbox()))
	}
	chunks, err := ftr.Dearmor(a3)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := ftr.JoinParts(chunks)
	if err != nil {
		t.Fatal(err)
	}
	if _, b, err := ftr.Open(sealed, r.priv); err != nil || b == nil || !b.Short {
		t.Fatalf("short bundle: %v", err)
	}
}

func TestLimits_AttemptsSurviveRestart(t *testing.T) {
	r := newRig(t)
	s := r.start()
	for i := 0; i < 6; i++ {
		s.NoteAttempt(r.clk.now())
	}
	s.Stop(StopShutdown)
	s2 := r.start()
	if n := s2.AttemptsSince(r.clk.now().Add(-time.Hour)); n != 6 {
		t.Fatalf("attempts after restart: %d", n)
	}
}

func TestIsolation_BlockedRecorderNeverBlocksAHook(t *testing.T) {
	r := newRig(t)
	block := make(chan struct{})
	defer close(block)
	r.host.diag = func() json.RawMessage { <-block; return nil }
	s := r.start()
	// The first failed pass makes a report: the recorder is stuck in
	// Diagnostics from then on.
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	time.Sleep(20 * time.Millisecond)
	start := time.Now()
	for i := 0; i < 500; i++ {
		s.PassEnd(failedPass(r.clk.now(), "all_failed", 24))
		s.Log(0, "line")
		v := true
		s.HostFacts("wifi", &v, &v, "n")
		s.Ladder(refreshLadderEnd(), false)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("hooks waited %v on a stuck recorder", d)
	}
	if s.lost.Load() == 0 {
		t.Fatal("no hand-off counted as lost")
	}
}

func TestIsolation_PanicTurnsTestModeOffWithoutWiping(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	s.mu.Lock()
	s.flushAllLocked(r.clk.now())
	s.mu.Unlock()
	r.host.diag = func() json.RawMessage { panic("boom") }
	r.clk.add(time.Hour)
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	select {
	case w := <-r.offs:
		if w != "panic" {
			t.Fatalf("off why %q", w)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no OFF after a panic")
	}
	if s.Alive() || s.Status().On {
		t.Fatal("still on after a panic")
	}
	if !HasLeftovers(r.st) {
		t.Fatal("a panic wiped the rings")
	}
	if _, _, _, err := s.PersonReport(); err != ErrOff {
		t.Fatalf("person after panic: %v", err)
	}
}

func TestRevoked_AddsTheSlotAndAsksForOff(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.Revoked()
	if w := <-r.offs; w != "revoked" {
		t.Fatalf("why %q", w)
	}
	if rv, err := LoadRevoked(r.st); err != nil || !rv[r.act.SlotRef] {
		t.Fatal("slot not on the revoked list")
	}
	if s.Alive() {
		t.Fatal("still alive")
	}
}

// ---- the predicate (§1.1) ------------------------------------------------------

func predInput(t *testing.T, m bundle.FieldTestMember, g *bundle.FieldTestGate, trust string) RouteInput {
	t.Helper()
	mb, err := bundle.MarshalFieldTestMember(m)
	if err != nil {
		t.Fatal(err)
	}
	cfg := `{"type":"vless"}`
	if g != nil {
		gb, err := bundle.MarshalFieldTestGate(*g)
		if err != nil {
			t.Fatal(err)
		}
		cfg = `{"type":"vless","_field_test":` + string(gb) + `}`
	}
	return RouteInput{RouteID: "r1", TrustState: trust, EngineConfig: cfg, SignedAt: "2026-12-01T00:00:00Z", Member: mb}
}

func TestEvaluate_EveryRuleFailsClosed(t *testing.T) {
	_, addr := testKey(t)
	_, other := testKey(t)
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	m := testMember(addr)
	g := testGate(m)
	on := Evaluate([]RouteInput{predInput(t, m, &g, "trusted")}, nil, now)
	if !on.On || on.Active.RouteID != "r1" || on.Active.UntilDay() != "2027-01-20" || !on.Matching["r1"] {
		t.Fatalf("on: %+v", on)
	}
	badSlot := g
	badSlot.Slots = append([]string{bundle.FieldTestSlotRef("decoyXXXXXX")}, g.Slots[1:]...)
	badTo := g
	badTo.ReportTo = other
	cases := map[string]struct {
		in      RouteInput
		revoked map[string]bool
		now     time.Time
		why     string
	}{
		"no gate":   {predInput(t, m, nil, "trusted"), nil, now, "no_gate"},
		"slot":      {predInput(t, m, &badSlot, "trusted"), nil, now, "slot"},
		"report_to": {predInput(t, m, &badTo, "trusted"), nil, now, "report_to"},
		"expired":   {predInput(t, m, &g, "trusted"), nil, now.AddDate(0, 2, 0), "expired"},
		"untrusted": {predInput(t, m, &g, "pending"), nil, now, WhyUntrusted},
		"revoked":   {predInput(t, m, &g, "tofu"), map[string]bool{bundle.FieldTestSlotRef(m.Slot): true}, now, "revoked"},
	}
	for name, c := range cases {
		v := Evaluate([]RouteInput{c.in}, c.revoked, c.now)
		if v.On || v.Why != c.why {
			t.Errorf("%s: on=%v why=%q", name, v.On, v.Why)
		}
	}
	// A refreshed pack whose gate dropped the slot: off.
	noSlot := predInput(t, m, &badSlot, "trusted")
	if v := Evaluate([]RouteInput{noSlot}, nil, now); v.On {
		t.Fatal("on after the gate dropped the slot")
	}
	// A malformed member is absent.
	bad := predInput(t, m, &g, "trusted")
	bad.Member = []byte(`{"v":1}`)
	if v := Evaluate([]RouteInput{bad}, nil, now); v.On || v.Why != "no_member" {
		t.Fatalf("malformed: %+v", v)
	}
}

// ---- recovery slot through the uploader -----------------------------------------

type countDialer struct{ n atomic.Int32 }

func (d *countDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d.n.Add(1)
	return nil, fmt.Errorf("refused in test")
}

type nopEnv struct{}

func (nopEnv) Route() (Route, string) { return Route{}, "pass" }
func (nopEnv) Facts() (string, *bool) { return "wifi", nil }

func TestRecoverySlot_RunsOnceWithTheBudget(t *testing.T) {
	r := newRig(t)
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, Env: nopEnv{}, Now: r.clk.now,
		FrontOptions: &bootstrap.FrontOptions{FrontAddrs: []string{"192.0.2.1:443"}}})
	t.Cleanup(func() { r.s.Stop(StopKeep) })
	s := r.s
	if a := s.RecoverySlot(context.Background(), &countDialer{}, 1); a.Path != "skipped" || a.Why != "nothing_due" {
		t.Fatalf("empty outbox: %+v", a)
	}
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	d := &countDialer{}
	a := s.RecoverySlot(context.Background(), d, 1)
	if a.Path != "recovery" || d.n.Load() != 1 {
		t.Fatalf("slot: %+v dials=%d", a, d.n.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d2 := &countDialer{}
	_ = s.RecoverySlot(ctx, d2, 2)
	if d2.n.Load() != 0 {
		t.Fatalf("a cancelled slot dialled %d", d2.n.Load())
	}
}

// The recovery window counts as busy, so the failed pass's report waits
// (§3.10); the slot in that same window must make it and send it, not
// find nothing due (the nightly report-drop-blackout red, 2026-12-13 on).
func TestRecoverySlot_MakesTheReportThatWaits(t *testing.T) {
	r := newRig(t)
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, Env: nopEnv{}, Now: r.clk.now,
		Busy:         func() bool { return true }, // the window is open
		FrontOptions: &bootstrap.FrontOptions{FrontAddrs: []string{"192.0.2.1:443"}}})
	t.Cleanup(func() { r.s.Stop(StopKeep) })
	s := r.s
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	if got := r.triggers(); len(got) != 0 {
		t.Fatalf("made while busy: %v", got)
	}
	d := &countDialer{}
	a := s.RecoverySlot(context.Background(), d, 1)
	if a.Path != "recovery" || d.n.Load() != 1 {
		t.Fatalf("slot: %+v dials=%d (the waiting report was not made)", a, d.n.Load())
	}
	if got := r.triggers(); len(got) != 1 || got[0] != "pass_failed" {
		t.Fatalf("reports %v", got)
	}
	// Made once: the deferral's own retry finds nothing left to make.
	s.mu.Lock()
	left := s.deferred
	s.mu.Unlock()
	if left != "" {
		t.Fatalf("still waiting: %q", left)
	}
}

// A pass handed over a moment before the slot (not yet taken by the
// recorder) is taken first: its report is the one the slot sends.
func TestMakeWaiting_TakesAPassNotYetRecorded(t *testing.T) {
	r := newRig(t)
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, NoUploader: true, Now: r.clk.now,
		Busy: func() bool { return true }})
	t.Cleanup(func() { r.s.Stop(StopKeep) })
	s := r.s
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	s.MakeWaiting(context.Background())
	if got := r.triggers(); len(got) != 1 || got[0] != "pass_failed" {
		t.Fatalf("reports %v", got)
	}
}

func refreshLadderEnd() refresh.LadderEvent {
	return refresh.LadderEvent{RelayPackID: "pack-one", Kind: "failure", End: true, Classes: map[string]string{"mirror": "ok"}}
}

// ---- Repair 1 ------------------------------------------------------------------

// The route healing by itself (the liveness check after an outage, no
// pass) ends the outage: `reconnected` once, and the outage's clocks are
// cleared so a later unrelated pass fires nothing (EV-1).
func TestRouteUp_EndsTheOutageWithoutAPass(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	r.clk.add(time.Minute)
	s.RouteUp()
	r.sync()
	if got := r.triggers(); len(got) != 2 || got[1] != "reconnected" {
		t.Fatalf("outbox: %v", got)
	}
	s.mu.Lock()
	fp, ws := s.s.FailedPasses, s.s.WantSince
	s.mu.Unlock()
	if fp != 0 || ws != "" {
		t.Fatalf("outage clocks kept: %d %q", fp, ws)
	}
	r.clk.add(10 * time.Minute)
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	if got := r.triggers(); len(got) != 2 {
		t.Fatalf("a later carried pass fired: %v", got)
	}
}

// A VPN start while the engine already carries (an AlreadyConnected
// answer) begins no outage: a carried pass much later fires nothing
// (EV-1).
func TestEvent_VPNStartWhileCarryingBeginsNoOutage(t *testing.T) {
	r := newRig(t)
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, NoUploader: true, Now: r.clk.now,
		Carrying: func() bool { return true }})
	s := r.s
	t.Cleanup(func() { s.Stop(StopKeep) })
	ev, err := ParseEvent([]byte(`{"kind":"vpn","what":"start","gen":1,"origin":"user","why":"","retry":0}`), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	s.Event(ev)
	r.sync()
	r.clk.add(10 * time.Minute)
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	if got := r.triggers(); len(got) != 0 {
		t.Fatalf("a reconnected for no outage: %v", got)
	}
}

// The connected route's death is recorded with how it failed: the next
// fall-over pass's was_connected try carries the liveness check's
// observation and the route's relay index, and the pass keeps the
// verdict it came to under looking_for_address (EV-2).
func TestPass_WasConnectedTryCarriesTheLivenessObservation(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.PassEnd(carriedPass(r.clk.now()))
	r.sync()
	r.clk.add(time.Minute)
	s.RouteDown(DownIn{RouteID: "r1", Phase: "handshake", Stop: "reset", DialMs: 40, ConnectMs: 41, FastReset: true, Msg: "read: connection reset by peer"})
	r.sync()
	r.clk.add(time.Second)
	p := PassIn{Start: r.clk.now(), Dur: time.Second, Origin: "fall", Verdict: "looking_for_address", Derived: "all_failed", NetID: "net-1",
		Tries: []TryIn{{RouteID: "r1", Family: "vless-reality", Why: "was_connected", Result: "not_carrying", Category: "tls_reset"}}}
	s.PassEnd(p)
	r.sync()
	s.mu.Lock()
	last := s.rs.pass.items[len(s.rs.pass.items)-1]
	first := s.rs.pass.items[0]
	s.mu.Unlock()
	try := last.Tries[0]
	if try.Phase != "handshake" || try.Stop != "reset" || try.DialMs != 40 || !try.FastReset || try.Relay == 0 || try.Relay != first.Tries[0].Relay {
		t.Fatalf("was_connected try: %+v", try)
	}
	if last.Derived != "all_failed" || last.Verdict != "looking_for_address" {
		t.Fatalf("pass verdicts: %q / %q", last.Verdict, last.Derived)
	}
	b := r.open(r.outbox()[0].RID)
	if got := b.Passes[len(b.Passes)-1]; got.Derived != "all_failed" {
		t.Fatalf("the bundle's pass: %+v", got)
	}
}

// While the engine is busy (a pass, a check, a recovery walk) the report
// a failed pass fires waits, and is made once it is not (EV-3).
func TestFire_WaitsWhileTheEngineIsBusy(t *testing.T) {
	old := reportDeferEvery
	reportDeferEvery = 20 * time.Millisecond
	t.Cleanup(func() { reportDeferEvery = old })
	var busy atomic.Bool
	busy.Store(true)
	r := newRig(t)
	r.s = mustStart(r.t, Config{Store: r.st, Host: r.host, Active: r.act, NoUploader: true, Now: r.clk.now,
		Busy: busy.Load})
	s := r.s
	t.Cleanup(func() { s.Stop(StopKeep) })
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	time.Sleep(100 * time.Millisecond)
	r.sync()
	if got := r.triggers(); len(got) != 0 {
		t.Fatalf("made while busy: %v", got)
	}
	busy.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for len(r.triggers()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.triggers(); len(got) != 1 || got[0] != "pass_failed" {
		t.Fatalf("after busy: %v", got)
	}
}

// fieldtest-state is written only when it changed (EV-3).
func TestState_WrittenOnlyWhenChanged(t *testing.T) {
	st := newMemStore()
	s := newState()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	if err := s.store(st, now); err != nil {
		t.Fatal(err)
	}
	_ = st.DeleteSecret(KeyState)
	if err := s.store(st, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSecret(KeyState); err == nil {
		t.Fatal("an unchanged state was written again")
	}
	s.Seq++
	if err := s.store(st, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSecret(KeyState); err != nil {
		t.Fatal("a changed state was not written")
	}
}

// A session that takes over kept rings records test_mode "resume", not
// "on" (EV-9).
func TestStart_ResumeIsNotATurnOn(t *testing.T) {
	r := newRig(t)
	s := r.start()
	s.Stop(StopKeep)
	s2 := r.start()
	s2.mu.Lock()
	defer s2.mu.Unlock()
	var whys []string
	for _, l := range s2.rs.life.items {
		if l.Kind == ftr.LifeKindTestMode {
			whys = append(whys, l.TestMode.Why)
		}
	}
	if strings.Join(whys, ",") != "on,resume" {
		t.Fatalf("test_mode entries: %v", whys)
	}
}

// Repair 2, RS-1: a deny set that could not be read builds nothing — no
// bundle is queued, the person's report says "error" — and a report a
// pass fired is made once it can be read again.
func TestBundle_UnreadableDenySetBuildsNothing(t *testing.T) {
	old := denyRetryEvery
	denyRetryEvery = 20 * time.Millisecond
	t.Cleanup(func() { denyRetryEvery = old })
	r := newRig(t)
	r.host.denyErr.Store(true)
	s := r.start()
	s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	if got := r.triggers(); len(got) != 0 {
		t.Fatalf("built without a deny set: %v", got)
	}
	if _, _, _, err := s.PersonReport(); err != ErrInternal {
		t.Fatalf("person report without a deny set: %v", err)
	}
	if got := r.triggers(); len(got) != 0 || len(r.ms.keys(KeyOutPrefix)) != 0 {
		t.Fatalf("queued without a deny set: %v", got)
	}
	r.host.denyErr.Store(false)
	deadline := time.Now().Add(5 * time.Second)
	for len(r.triggers()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.triggers(); len(got) != 1 || got[0] != "pass_failed" {
		t.Fatalf("after the store came back: %v", got)
	}
}

// Repair 2, RR-4: kept rings or state that cannot be read stop the
// start; nothing is deleted or overwritten, and the next start resumes.
func TestStart_RefusesWhenKeptDataCannotBeRead(t *testing.T) {
	r := newRig(t)
	s := r.start()
	for i := 0; i < 3; i++ {
		s.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	}
	r.sync()
	s.Stop(StopKeep)
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, k := range r.ms.keys(KeyPrefix) {
			v, _ := r.ms.GetSecret(k)
			out[k] = string(v)
		}
		return out
	}
	before := snapshot()
	if len(r.ms.keys(KeyRingPrefix+"pass:")) == 0 || before[KeyState] == "" {
		t.Fatalf("nothing kept: %v", before)
	}
	cfg := Config{Store: r.st, Host: r.host, Active: r.act, NoUploader: true, Now: r.clk.now}
	for _, p := range []string{KeyRingPrefix + "pass:", KeyRingPrefix + "life", KeyState} {
		r.ms.readFail.Store(&p)
		if s, err := Start(cfg); err == nil || s != nil {
			t.Fatalf("started with %s unreadable", p)
		}
		r.ms.readFail.Store(nil)
	}
	r.ms.listFail.Store(true)
	if _, err := Start(cfg); err == nil {
		t.Fatal("started with the segments unlisted")
	}
	r.ms.listFail.Store(false)
	if after := snapshot(); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("kept data changed:\n%v\n%v", before, after)
	}
	s2 := r.start()
	s2.PassEnd(failedPass(r.clk.now(), "all_failed", 1))
	r.sync()
	s2.mu.Lock()
	defer s2.mu.Unlock()
	if items := s2.rs.pass.items; len(items) != 4 || items[3].N != 4 {
		t.Fatalf("passes after the resume: %d", len(items))
	}
}

// Repair 2, RS-2: a revoked list that cannot be read is an error, never
// "nothing revoked", and adding to it never writes over it.
func TestRevoked_UnreadableListIsAnError(t *testing.T) {
	st := newMemStore()
	if err := AddRevoked(st, "OtherSlot01"); err != nil {
		t.Fatal(err)
	}
	k := KeyRevoked
	st.readFail.Store(&k)
	if rv, err := LoadRevoked(st); err == nil || rv != nil {
		t.Fatalf("unreadable list read as %v", rv)
	}
	if err := AddRevoked(st, "NewSlot0001"); err == nil {
		t.Fatal("added over an unreadable list")
	}
	st.readFail.Store(nil)
	rv, err := LoadRevoked(st)
	if err != nil || len(rv) != 1 || !rv[bundle.FieldTestSlotRef("OtherSlot01")] {
		t.Fatalf("list after: %v %v", rv, err)
	}
	if rv, err := LoadRevoked(newMemStore()); err != nil || len(rv) != 0 {
		t.Fatalf("absent list: %v %v", rv, err)
	}
}

// Repair 2, RR-2: a route picked by hand that does not carry is not a
// failed automatic pass: no pass_failed, no outage clock.
func TestPass_HandPickedRouteNeverFails(t *testing.T) {
	r := newRig(t)
	s := r.start()
	for _, v := range []string{"refused", "not_carrying", "start_failed", "cancelled"} {
		p := PassIn{Start: r.clk.now(), Dur: time.Second, Origin: "route", Verdict: v, Candidates: 0, NetID: "net-1",
			NoCandidate: v != "cancelled",
			Tries:       []TryIn{{RouteID: "r2", Family: "vless-reality", Why: "picked", Result: v}}}
		s.PassEnd(p)
	}
	r.sync()
	s.mu.Lock()
	fp, ws, n := s.s.FailedPasses, s.s.WantSince, len(s.rs.pass.items)
	s.mu.Unlock()
	if fp != 0 || ws != "" || n != 4 {
		t.Fatalf("failed=%d want_since=%q passes=%d", fp, ws, n)
	}
	if got := r.triggers(); len(got) != 0 {
		t.Fatalf("fired: %v", got)
	}
}
