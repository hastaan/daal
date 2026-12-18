//go:build !nofieldtest

package abi

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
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
	"daal/core/engine"
	"daal/core/fieldtest"
	"daal/core/refresh"
	"daal/core/trust"
)

// Test mode in the engine (specs/field-test-v1.md): the predicate and
// the OFF transition, the pass-end hook, the uploader's dialer rule and
// the recovery-window slot. No test here reaches a real network: every
// direct dial goes to a dialer that only counts and refuses.

const ftTestDrop = "https://script.google.com/macros/s/AKfycbz0123456789abcdefABCDEF_-xyz/exec"

type ftCountDialer struct{ n atomic.Int32 }

func (d *ftCountDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	d.n.Add(1)
	return nil, errors.New("refused in test")
}

type ftTestRig struct {
	c    *Core
	priv [32]byte
	m    bundle.FieldTestMember
	dial *ftCountDialer
}

// ftGuardNetwork makes every direct dial of test mode a counting refusal
// and points the front at a documentation address.
func ftGuardNetwork(t *testing.T) *ftCountDialer {
	t.Helper()
	d := &ftCountDialer{}
	prev := ftNewDirect
	ftNewDirect = func() bootstrap.Dialer { return d }
	SetFieldTestFrontOptionsForTest(&bootstrap.FrontOptions{FrontAddrs: []string{"192.0.2.1:443"}})
	t.Cleanup(func() {
		ftNewDirect = prev
		SetFieldTestFrontOptionsForTest(nil)
		ftDisabled.Store(false)
		ftHookPanicForTest.Store(false)
		refresh.SetTunnelRequired(false)
		refresh.SetRecoveryWindow(false)
		refresh.SetGlobalDialer(nil)
		ftPassEnd.Store(0)
		ftNetTestEnd.Store(0)
		modeLifelineStrict.Store(false)
	})
	return d
}

// ftSeedMember gives route id a signed gate and a tester member.
func ftSeedMember(t *testing.T, c *Core, id string, withGate bool) (bundle.FieldTestMember, [32]byte) {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var priv, pub [32]byte
	copy(priv[:], k.Bytes())
	copy(pub[:], k.PublicKey().Bytes())
	slot := "AbCdEfGhIjk"
	m := bundle.FieldTestMember{Until: nowUTC().AddDate(0, 0, 20).Format("2006-01-02"), ReportTo: fieldreport.EncodeAddress(pub),
		Drop: ftTestDrop, Slot: slot, Tok: bundle.FieldTestDropToken([]byte(strings.Repeat("k", 32)), slot)}
	ftSetGate(t, c, id, m, withGate)
	mb, err := bundle.MarshalFieldTestMember(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.store.PutSecret(bundle.FieldTestMemberStoreKey(id), mb); err != nil {
		t.Fatal(err)
	}
	if err := c.store.PutSecret(trust.RouteEndpointSignedAtKey(id), []byte(nowUTC().AddDate(0, 0, -2).Format(time.RFC3339))); err != nil {
		t.Fatal(err)
	}
	return m, priv
}

func ftSetGate(t *testing.T, c *Core, id string, m bundle.FieldTestMember, withGate bool) {
	t.Helper()
	row, err := c.store.GetRoute(id)
	if err != nil {
		t.Fatal(err)
	}
	cfg := `{"type":"vless"}`
	if withGate {
		slots := []string{bundle.FieldTestSlotRef(m.Slot)}
		for i := 0; len(slots) < bundle.FieldTestGateSlots; i++ {
			slots = append(slots, bundle.FieldTestSlotRef(fmt.Sprintf("decoy%06d", i)))
		}
		gb, err := bundle.MarshalFieldTestGate(bundle.FieldTestGate{Until: m.Until, ReportTo: m.ReportTo,
			DropRef: bundle.FieldTestDropRef(m.Drop), Slots: slots})
		if err != nil {
			t.Fatal(err)
		}
		cfg = `{"type":"vless","_field_test":` + string(gb) + `}`
	}
	row.FamilySpecificConfigJSON = cfg
	row.RelayPackID = "pack-" + id
	if err := c.store.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
}

func newFTRig(t *testing.T) (*autoRig, *ftTestRig) {
	t.Helper()
	d := ftGuardNetwork(t)
	ar := newAutoRig(t, autoFourRoutes)
	m, priv := ftSeedMember(t, ar.c, "r1", true)
	ar.c.fieldTestEvaluate("test", false)
	if !fieldTestOn() {
		v, err := ar.c.fieldTestVerdict()
		t.Fatalf("test mode not on: %+v %v", v, err)
	}
	return ar, &ftTestRig{c: ar.c, priv: priv, m: m, dial: d}
}

func ftStatus(t *testing.T) map[string]any {
	t.Helper()
	body, err := FieldTestStatus()
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// ftPersonBundle presses the button and opens the armor.
func ftPersonBundle(t *testing.T, r *ftTestRig) *ftr.Bundle {
	t.Helper()
	body, err := FieldTestReport("person")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Armor   string `json:"armor"`
		Refused string `json:"refused"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Armor == "" {
		t.Fatalf("report: %s %v", body, err)
	}
	chunks, err := ftr.Dearmor(out.Armor)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := ftr.JoinParts(chunks)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := ftr.Open(sealed, r.priv)
	if err != nil || b == nil {
		t.Fatalf("open: %v", err)
	}
	return b
}

// ftOutbox opens every queued report.
func ftOutbox(t *testing.T, r *ftTestRig) []*ftr.Bundle {
	t.Helper()
	keys, _ := r.c.store.ListSecretKeys(fieldtest.KeyOutPrefix)
	var out []*ftr.Bundle
	for _, k := range keys {
		raw, err := r.c.store.GetSecret(k)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Sealed []byte `json:"sealed"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		_, b, err := ftr.Open(v.Sealed, r.priv)
		if err != nil || b == nil {
			t.Fatalf("open %s: %v", k, err)
		}
		out = append(out, b)
	}
	return out
}

func TestFieldTest_OnStatusDiagnosticsThenOffWipes(t *testing.T) {
	_, r := newFTRig(t)
	st := ftStatus(t)
	if st["compiled"] != true || st["on"] != true || st["build"] != fieldtest.Sentinel || st["until"] != r.m.Until {
		t.Fatalf("status: %v", st)
	}
	ft, ok := diagBlob(t)["field_test"].(map[string]any)
	if !ok || ft["on"] != true || ft["compiled"] != true || len(ft) != 4 {
		t.Fatalf("diagnostics field_test: %v", ft)
	}
	if !fieldTestMemberRoutes()["r1"] {
		t.Fatal("member routes")
	}
	if n, err := FieldTestEvent(`{"kind":"power","power_save":false,"idle":false,"battery_exempt":true,"data_saver":"disabled","always_on":null,"lockdown":null,"charging":true}`); n != 0 || err != nil {
		t.Fatalf("event: %d %v", n, err)
	}
	if n, _ := FieldTestEvent(`{"kind":"power"}`); n != -1 {
		t.Fatalf("malformed event: %d", n)
	}
	// Something queued, then a refreshed pack whose gate is gone: OFF.
	_ = ftPersonBundle(t, r)
	if !fieldtest.HasLeftovers(r.c.store) {
		t.Fatal("nothing kept while on")
	}
	ftSetGate(t, r.c, "r1", r.m, false)
	r.c.fieldTestEvaluate("refresh", false)
	if fieldTestOn() || ftStatus(t)["on"] != false {
		t.Fatal("still on without a gate")
	}
	if fieldtest.HasLeftovers(r.c.store) {
		t.Fatal("rings or outbox kept after OFF")
	}
	if _, err := r.c.store.GetSecret(bundle.FieldTestMemberStoreKey("r1")); err == nil {
		t.Fatal("member kept after OFF")
	}
	if n, _ := FieldTestEvent(`{"kind":"power","power_save":false,"idle":false,"battery_exempt":true,"data_saver":"disabled","always_on":null,"lockdown":null,"charging":true}`); n != 1 {
		t.Fatalf("event while off: %d", n)
	}
	if body, _ := FieldTestReport("person"); !strings.Contains(body, `"refused":"off"`) {
		t.Fatalf("report while off: %s", body)
	}
	if _, err := FieldTestReport("daily"); err == nil {
		t.Fatal("another trigger accepted")
	}
	if r.dial.n.Load() != 0 {
		t.Fatalf("dialled %d times", r.dial.n.Load())
	}
}

func TestFieldTest_UntrustedKeepsTheMemberAndInitWipesLeftovers(t *testing.T) {
	_, r := newFTRig(t)
	_ = ftPersonBundle(t, r)
	row, _ := r.c.store.GetRoute("r1")
	row.TrustState = "pending"
	if err := r.c.store.UpsertRoute(row); err != nil {
		t.Fatal(err)
	}
	r.c.fieldTestEvaluate("trust", false)
	if fieldTestOn() || fieldtest.HasLeftovers(r.c.store) {
		t.Fatal("on, or rings kept, while untrusted")
	}
	if _, err := r.c.store.GetSecret(bundle.FieldTestMemberStoreKey("r1")); err != nil {
		t.Fatal("a pending trust prompt deleted the member")
	}
	// Leftover rings with nothing qualifying (the app was killed while
	// on): the next evaluation wipes them.
	_ = r.c.store.PutSecret(fieldtest.KeyRingPrefix+"pass", []byte("[]"))
	r.c.fieldTestEvaluate("init", true)
	if fieldtest.HasLeftovers(r.c.store) {
		t.Fatal("leftover rings kept while off")
	}
}

func TestFieldTest_PassRecordedWithoutAddresses(t *testing.T) {
	ar, r := newFTRig(t)
	ar.fail("r1", deadSYN())
	ar.fail("r2", resetHello())
	res := ar.connectAuto()
	if !res.Connected {
		t.Fatalf("connect: %+v", res)
	}
	b := ftPersonBundle(t, r)
	if len(b.Passes) != 1 {
		t.Fatalf("passes: %+v", b.Passes)
	}
	p := b.Passes[0]
	if p.Origin != "person" || len(p.Tries) < 3 || p.Verdict != res.Verdict {
		t.Fatalf("pass: %+v", p)
	}
	var r1 *ftr.Try
	for i := range p.Tries {
		if tr := &p.Tries[i]; tr.Result != "refused" && tr.Relay != 1 {
			t.Fatalf("relay index: %+v", tr)
		}
		if p.Tries[i].Route == "r1" {
			r1 = &p.Tries[i]
		}
	}
	if r1 == nil || r1.PackRef != ftr.PackRef("pack-r1") || r1.Result == "carried" || (r1.Result == "refused") != (r1.Relay == 0) {
		t.Fatalf("r1's try: %+v", r1)
	}
	raw, _ := json.Marshal(b)
	for _, bad := range []string{"relay-a.example", "cover.example", "own.example", ":8443", r.m.Tok, r.m.Slot} {
		if strings.Contains(string(raw), bad) {
			t.Fatalf("bundle holds %q", bad)
		}
	}
	keys, _ := r.c.store.ListSecretKeys(fieldtest.KeyPrefix)
	for _, k := range keys {
		v, _ := r.c.store.GetSecret(k)
		if strings.Contains(string(v), "relay-a.example") {
			t.Fatalf("%s holds the relay host", k)
		}
	}
}

func TestFieldTest_NoCandidatePassIsRecorded(t *testing.T) {
	ar, r := newFTRig(t)
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		ar.fail(id, deadSYN())
	}
	_ = ar.connectAuto()
	_ = ar.connectAuto() // everything cooling down: no candidate
	b := ftPersonBundle(t, r)
	if len(b.Passes) != 2 {
		t.Fatalf("passes: %d", len(b.Passes))
	}
	if b.Passes[0].N == b.Passes[1].N {
		t.Fatal("the second pass replaced the first")
	}
}

func TestFieldTest_PanickingHookLeavesConnectWorking(t *testing.T) {
	ar, _ := newFTRig(t)
	ftHookPanicForTest.Store(true)
	res := ar.connectAuto()
	if !res.Connected {
		t.Fatalf("connect after a hook panic: %+v", res)
	}
	if fieldTestOn() {
		t.Fatal("test mode on after a panic")
	}
	ar.c.fieldTestEvaluate("tick", false)
	if fieldTestOn() {
		t.Fatal("test mode back on after a panic")
	}
	if ftStatus(t)["on"] != false {
		t.Fatal("status on")
	}
}

func TestFieldTest_DialerRule(t *testing.T) {
	_, r := newFTRig(t)
	env := ftEnv{r.c}
	route := func() (fieldtest.Route, string) { return env.Route() }

	// No route, no window: direct, guarded on every dial.
	rt, why := route()
	if why != "" || rt.Path != "direct" || rt.Conns != 2 {
		t.Fatalf("direct: %+v %q", rt, why)
	}
	refresh.SetTunnelRequired(true) // a route became active mid-attempt
	if _, err := rt.Dialer.DialContext(context.Background(), "tcp", "192.0.2.1:443"); !errors.Is(err, refresh.ErrTunnelRequired) || r.dial.n.Load() != 0 {
		t.Fatalf("direct dial after a route went active: %v (%d)", err, r.dial.n.Load())
	}
	// Route active, inlet cleared: no attempt.
	if _, why := route(); why != "tunnel_required" {
		t.Fatalf("route active without a tunnel dialer: %q", why)
	}
	// Route active with an inlet but the route check not carrying: no.
	refresh.SetGlobalDialer(func() (bootstrap.Dialer, bool, error) { return r.dial, true, nil })
	if _, why := route(); why != "tunnel_required" {
		t.Fatalf("route not carrying: %q", why)
	}
	refresh.SetGlobalDialer(nil)
	refresh.SetTunnelRequired(false)
	// The recovery window: never direct from the wake.
	refresh.SetRecoveryWindow(true)
	if _, why := route(); why != "tunnel_required" {
		t.Fatalf("recovery window: %q", why)
	}
	refresh.SetRecoveryWindow(false)
	// Lifeline-strict: nothing.
	if err := SetMode("lifeline-strict"); err != nil {
		t.Fatal(err)
	}
	if _, why := route(); why != "lifeline_strict" {
		t.Fatalf("lifeline-strict: %q", why)
	}
	_ = SetMode("normal")
	// Quiet rules.
	ftPassActive.Add(1)
	if _, why := route(); why != "pass" {
		t.Fatalf("pass in flight: %q", why)
	}
	ftPassActive.Add(-1)
	ftPassEnd.Store(time.Now().UnixNano())
	if _, why := route(); why != "settle" {
		t.Fatalf("pass ended now: %q", why)
	}
	ftPassEnd.Store(time.Now().Add(-time.Minute).UnixNano())
	fieldTestQuiesce()
	if _, why := route(); why != "net_test" {
		t.Fatalf("network test running: %q", why)
	}
	fieldTestNetTestDone(nil, "wifi")
	if _, why := route(); why != "net_test" {
		t.Fatalf("network test ended now: %q", why)
	}
	ftNetTestEnd.Store(time.Now().Add(-time.Minute).UnixNano())
	if _, why := route(); why != "" {
		t.Fatalf("quiet again: %q", why)
	}
	if r.dial.n.Load() != 0 {
		t.Fatalf("dialled %d", r.dial.n.Load())
	}
}

func TestFieldTest_RecoverySlotRules(t *testing.T) {
	_, r := newFTRig(t)
	_ = ftPersonBundle(t, r) // one report due
	ticket := func(trigger string) recoverTicket {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		return recoverTicket{ctx: ctx, base: ctx, trigger: trigger}
	}
	none := []refresh.RelayPackResult{{GoogleConns: 1}}
	slot := func(tk recoverTicket, res []refresh.RelayPackResult) int32 {
		before := r.dial.n.Load()
		r.c.fieldTestRecoverySlot(tk, res)
		return r.dial.n.Load() - before
	}
	refresh.SetRecoveryWindow(true)
	if n := slot(ticket(RecoverTriggerUser), none); n != 0 {
		t.Fatalf("the person's walk opened the slot (%d)", n)
	}
	if n := slot(ticket(RecoverTriggerFailure), []refresh.RelayPackResult{{Applied: true}}); n != 0 {
		t.Fatalf("a walk that applied a pack opened the slot (%d)", n)
	}
	if n := slot(ticket(RecoverTriggerFailure), []refresh.RelayPackResult{{StandbyKeyAccepted: true}}); n != 0 {
		t.Fatalf("a walk that opened a standby opened the slot (%d)", n)
	}
	if n := slot(ticket(RecoverTriggerFailure), []refresh.RelayPackResult{{GoogleConns: 2}}); n != 0 {
		t.Fatalf("no budget left, yet %d dials", n)
	}
	cancelled := ticket(RecoverTriggerFailure)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled.base = ctx
	if n := slot(cancelled, none); n != 0 {
		t.Fatalf("a cancelled ticket dialled %d", n)
	}
	modeLifelineStrict.Store(true)
	if n := slot(ticket(RecoverTriggerFailure), none); n != 0 {
		t.Fatalf("lifeline-strict dialled %d", n)
	}
	modeLifelineStrict.Store(false)
	refresh.SetTunnelRequired(true)
	if n := slot(ticket(RecoverTriggerFailure), none); n != 0 {
		t.Fatalf("a route active dialled %d", n)
	}
	refresh.SetTunnelRequired(false)
	refresh.SetRecoveryWindow(false)
	if n := slot(ticket(RecoverTriggerFailure), none); n != 0 {
		t.Fatalf("a closed window dialled %d", n)
	}
	refresh.SetRecoveryWindow(true)
	// The engine's own walk, nothing applied, one Google connection
	// used: one attempt, front only (budget 1).
	if n := slot(ticket(RecoverTriggerFailure), none); n != 1 {
		t.Fatalf("slot dials: %d (want exactly 1)", n)
	}
}

// Failed-but-running: the pass fails, the recovery window opens (the
// engine is busy, so the pass_failed report waits, §3.10), the walk
// finds nothing. The slot must carry that outage's own report: it makes
// the waiting report, then dials. (It returned on "nothing due".)
func TestFieldTest_RecoverySlotCarriesTheOutagesReport(t *testing.T) {
	_, r := newFTRig(t)
	refresh.SetRecoveryWindow(true)
	t.Cleanup(func() { refresh.SetRecoveryWindow(false) })
	s := ftSess.Load()
	at := time.Now().Add(-3 * time.Second)
	s.PassEnd(fieldtest.PassIn{Start: at, Dur: 3 * time.Second, Origin: "auto", Verdict: "all_failed", Candidates: 1,
		Tries: []fieldtest.TryIn{{RouteID: "r1", Family: "vless-reality", Result: "failed", Category: "timeout",
			Took: time.Second, Phase: "reach", Stop: "timeout"}}})
	if s.HasDue() {
		t.Fatal("the report was made while the window was open: the busy rule is gone")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	before := r.dial.n.Load()
	r.c.fieldTestRecoverySlot(recoverTicket{ctx: ctx, base: ctx, trigger: RecoverTriggerFailure},
		[]refresh.RelayPackResult{{GoogleConns: 1}})
	if n := r.dial.n.Load() - before; n != 1 {
		t.Fatalf("slot dials: %d (want 1: the outage's report)", n)
	}
	var trig []string
	for _, b := range ftOutbox(t, r) {
		trig = append(trig, b.Trigger)
	}
	if len(trig) != 1 || trig[0] != "pass_failed" {
		t.Fatalf("outbox %v", trig)
	}
}

func TestFieldTest_RecoverySlotCancelledByADisconnect(t *testing.T) {
	_, r := newFTRig(t)
	_ = ftPersonBundle(t, r)
	block := make(chan struct{})
	var entered atomic.Bool
	prev := ftNewDirect
	ftNewDirect = func() bootstrap.Dialer {
		return ftFuncDialer(func(ctx context.Context) (net.Conn, error) {
			entered.Store(true)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-block:
				return nil, errors.New("late")
			}
		})
	}
	t.Cleanup(func() { ftNewDirect = prev; close(block) })
	refresh.SetRecoveryWindow(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		r.c.fieldTestRecoverySlot(recoverTicket{ctx: ctx, base: ctx, trigger: RecoverTriggerFailure}, nil)
		close(done)
	}()
	waitFor(t, "the slot dials", entered.Load)
	start := time.Now()
	cancel() // a disconnect cancels the ticket
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the slot outlived its ticket")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("slot took %v to stop", d)
	}
}

type ftFuncDialer func(ctx context.Context) (net.Conn, error)

func (f ftFuncDialer) DialContext(ctx context.Context, _, _ string) (net.Conn, error) { return f(ctx) }

func TestFieldTest_LogSinkFeedsTheRingOnly(t *testing.T) {
	_, r := newFTRig(t)
	engine.LogInfo("fieldtest-sink-probe line")
	fieldTestLogLine("probe step dns ok")
	_ = ftPersonBundle(t, r)
	bs := ftOutbox(t, r)
	if len(bs) != 1 {
		t.Fatalf("outbox: %d", len(bs))
	}
	b := bs[0]
	got := ""
	for _, l := range b.Log {
		got += l.M + "\n"
	}
	if !strings.Contains(got, "fieldtest-sink-probe") || !strings.Contains(got, "probe step dns ok") {
		t.Fatalf("log ring: %q", got)
	}
}

func TestFieldTest_DenySetCoversHeldRoutes(t *testing.T) {
	_, r := newFTRig(t)
	d, err := ftHost{r.c}.Deny()
	if err != nil {
		t.Fatal(err)
	}
	deny := strings.Join(d, "\n")
	for _, want := range []string{"relay-a.example", "relay-a.example:8443", "cover.example", "own.example"} {
		if !strings.Contains(deny, want) {
			t.Fatalf("deny set lacks %q: %s", want, deny)
		}
	}
}

// ftFault makes the store reads match names fail (not "absent") until
// the test ends.
func ftFault(t *testing.T, match func(op, key string) bool) {
	t.Helper()
	f := func(op, key string) error {
		if match(op, key) {
			return errors.New("routestore: decrypt: test fault")
		}
		return nil
	}
	ftReadFault.Store(&f)
	t.Cleanup(func() { ftReadFault.Store(nil) })
}

func ftClearFault() { ftReadFault.Store(nil) }

// ftCaptureLog collects the engine's log lines.
func ftCaptureLog(t *testing.T) func() string {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	restore := engine.SetLogTapForTest(func(_ int, line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() })
	t.Cleanup(restore)
	return func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(lines, "\n") }
}

func ftNoStoreRetry(t *testing.T) {
	old := ftStoreRetryAfter
	ftStoreRetryAfter = time.Hour
	t.Cleanup(func() { ftStoreRetryAfter = old; ftStoreRetry.Store(false) })
}

// Repair 2, RS-2 / RR-1: a signed-at or revoked-list read that fails is
// not a verdict. Test mode pauses; the member, rings and outbox stay;
// it comes back when the store reads again.
func TestFieldTest_StoreReadFaultsPauseNeverWipe(t *testing.T) {
	for _, tc := range []struct {
		name  string
		match func(op, key string) bool
	}{
		{"signed_at", func(op, key string) bool { return op == "get" && key == trust.RouteEndpointSignedAtKey("r1") }},
		{"revoked", func(op, key string) bool { return op == "get" && key == fieldtest.KeyRevoked }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ftNoStoreRetry(t)
			_, r := newFTRig(t)
			_ = ftPersonBundle(t, r)
			logs := ftCaptureLog(t)
			ftFault(t, tc.match)
			r.c.fieldTestEvaluate("tick", false)
			if fieldTestOn() {
				t.Fatal("still on while the store cannot be read")
			}
			if !strings.Contains(logs(), "fieldtest paused why=store") || strings.Contains(logs(), "fieldtest off") {
				t.Fatalf("log: %s", logs())
			}
			ftClearFault()
			if _, err := r.c.store.GetSecret(bundle.FieldTestMemberStoreKey("r1")); err != nil {
				t.Fatal("member deleted on a read fault")
			}
			if !fieldtest.HasLeftovers(r.c.store) || len(ftOutbox(t, r)) == 0 {
				t.Fatal("rings or outbox wiped on a read fault")
			}
			r.c.fieldTestEvaluate("store", false)
			if !fieldTestOn() {
				t.Fatal("not back on once the store reads")
			}
		})
	}
}

// Repair 2, RS-2: a slot on the revoked list stays revoked (the
// evaluation is a definite OFF), as before.
func TestFieldTest_RevokedSlotIsOff(t *testing.T) {
	_, r := newFTRig(t)
	if err := fieldtest.AddRevoked(r.c.store, r.m.Slot); err != nil {
		t.Fatal(err)
	}
	r.c.fieldTestEvaluate("tick", false)
	if fieldTestOn() {
		t.Fatal("on with a revoked slot")
	}
}

// Repair 2, RS-1: a deny set that cannot be read in full builds and
// queues nothing.
func TestFieldTest_UnreadableDenySetQueuesNothing(t *testing.T) {
	ftNoStoreRetry(t)
	_, r := newFTRig(t)
	for _, match := range []func(op, key string) bool{
		func(op, key string) bool { return op == "list_routes" },
		func(op, key string) bool { return op == "get" && key == "route:r1" },
		func(op, key string) bool { return op == "get" && key == trust.RouteEndpointKey("r2") },
	} {
		ftFault(t, match)
		if _, err := (ftHost{r.c}).Deny(); err == nil {
			t.Fatal("a partial deny set was returned")
		}
	}
	body, err := FieldTestReport("person")
	if err != nil || !strings.Contains(body, `"refused":"error"`) {
		t.Fatalf("report: %s %v", body, err)
	}
	ftClearFault()
	if n := len(ftOutbox(t, r)); n != 0 {
		t.Fatalf("queued %d without a deny set", n)
	}
}

// Repair 2, RR-4: what the session keeps cannot be read at its start:
// paused, nothing overwritten; it resumes when the store reads.
func TestFieldTest_UnreadableKeptStatePauses(t *testing.T) {
	ftNoStoreRetry(t)
	_, r := newFTRig(t)
	_ = ftPersonBundle(t, r)
	r.c.fieldTestShutdown()
	before, err := r.c.store.GetSecret(fieldtest.KeyState)
	if err != nil {
		t.Fatal(err)
	}
	logs := ftCaptureLog(t)
	ftFault(t, func(op, key string) bool { return op == "get" && key == fieldtest.KeyState })
	r.c.fieldTestInit()
	if fieldTestOn() || !strings.Contains(logs(), "fieldtest paused why=store") {
		t.Fatalf("on=%v log=%s", fieldTestOn(), logs())
	}
	ftClearFault()
	after, err := r.c.store.GetSecret(fieldtest.KeyState)
	if err != nil || string(after) != string(before) {
		t.Fatal("kept state overwritten")
	}
	r.c.fieldTestEvaluate("store", false)
	if !fieldTestOn() {
		t.Fatal("not back on")
	}
}

// Repair 2, RR-2: a route picked by hand that carries nothing fires no
// pass_failed; it is recorded as one pass with one candidate.
func TestFieldTest_HandPickThatFailsFiresNothing(t *testing.T) {
	ar, r := newFTRig(t)
	ar.fail("r2", deadSYN())
	if err := SetRoute("r2"); err == nil {
		t.Fatal("a dead route carried")
	}
	time.Sleep(300 * time.Millisecond)
	for _, b := range ftOutbox(t, r) {
		if b.Trigger == "pass_failed" {
			t.Fatal("a hand pick fired pass_failed")
		}
	}
	b := ftPersonBundle(t, r)
	if len(b.Passes) != 1 || b.Passes[0].Origin != "route" || b.Passes[0].Candidates != 1 {
		t.Fatalf("passes: %+v", b.Passes)
	}
}

// TestFieldTest_NewSessionStartsOnTheKnownNetwork: a session made while
// the engine already knows its network (a hand-over or a resume on an
// unchanged network: no new host facts come) starts with that network's
// row, so the phone's next `net` event carries its net_ref, not the
// empty id's.
func TestFieldTest_NewSessionStartsOnTheKnownNetwork(t *testing.T) {
	_, r := newFTRig(t)
	if _, err := NetworkFacts(NetKindWiFi, "home", 1, 0); err != nil {
		t.Fatal(err)
	}
	want := fieldtest.NetRef(activeNetworkID())
	// A hand-over: the session ends, keeping its rings; the next
	// evaluation starts another one.
	old := ftSess.Swap(nil)
	old.Stop(fieldtest.StopKeep)
	r.c.fieldTestEvaluate("test", false)
	if ftSess.Load() == nil || ftSess.Load() == old {
		t.Fatal("no new session")
	}
	ev := `{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":false,"sim_mccmnc":"","sim_operator":"","net_operator":"","dns":["192.168.1.1"],"private_dns":"off"}`
	if n, err := FieldTestEvent(ev); n != 0 || err != nil {
		t.Fatalf("net event: %d %v", n, err)
	}
	b := ftPersonBundle(t, r)
	if len(b.Networks) == 0 {
		t.Fatal("no network rows")
	}
	n := b.Networks[len(b.Networks)-1]
	if n.NetRef != want || n.Kind != "wifi" || len(n.DNSServers) != 1 || n.PrivateDNS != "off" {
		t.Fatalf("newest row %+v, want net_ref %s with the phone's facts", n, want)
	}
	for _, x := range b.Networks {
		if x.NetRef == fieldtest.NetRef("") {
			t.Fatalf("a row under the empty id: %+v", b.Networks)
		}
	}
}
