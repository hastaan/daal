package fieldprobe

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/fieldreport"
	"daal/core/diagnostics"
)

// TEST MODE (specs/field-test-v1.md §2.4, §3.9).

func testMeta(w *world, log []string) Meta {
	return Meta{Platform: "android", NetKind: "wifi", Validated: 1, Metered: 0,
		PrivateDNS: "auto", Resolvers: []string{linkDNS.Addr().String()}, NetworkLabel: "home_internet",
		Build: "daal-core-test", Targets: w.t, Now: time.Date(2026, 11, 20, 19, 42, 13, 0, time.UTC), TestLog: log}
}

// scrubForTest stands in for engine.Scrub (which core/fieldprobe does
// not import): addresses and host names out.
func scrubForTest(s string) string {
	s = regexp.MustCompile(`\d{1,3}(\.\d{1,3}){3}(:\d+)?`).ReplaceAllString(s, "<addr>")
	return regexp.MustCompile(`(?i)\b([a-z0-9-]+\.)+[a-z]{2,}\b`).ReplaceAllString(s, "<host>")
}

func testWorldRun(t *testing.T, test bool, mut func(*Env)) (*world, *Result, []string) {
	t.Helper()
	w := newWorld(t)
	// C2 is reset; its message names the relay's address and cover name.
	w.relay.outcomes["route-main|off"] = RelayOutcome{Obs: diagnostics.Observation{Phase: diagnostics.PhaseHandshake, TLS: true,
		Reset: true, DialMs: 300, ConnectMs: 200,
		Message: "read tcp 10.0.0.2:5555->" + addrRelay.String() + ":443: connection reset (" + coverName + ")"}}
	env := w.env()
	env.Test = test
	env.Scrub = scrubForTest
	var lines []string
	env.Log = func(s string) { lines = append(lines, s) }
	if mut != nil {
		mut(&env)
	}
	res := Run(context.Background(), env)
	return w, res, lines
}

func TestTestMode_NoBlockWhenOff(t *testing.T) {
	w, res, lines := testWorldRun(t, false, nil)
	r, err := BuildReport(res, testMeta(w, lines))
	if err != nil {
		t.Fatal(err)
	}
	if r.Test != nil {
		t.Fatal("a test block without test mode")
	}
	body, _ := json.Marshal(r)
	if strings.Contains(string(body), `"test"`) || strings.Contains(string(body), "192.0.2.200") {
		t.Fatalf("test-mode data in a normal report: %s", body)
	}
}

func TestTestMode_BlockCarriesTheTesterNetworkAndNoRelayAddress(t *testing.T) {
	w, res, lines := testWorldRun(t, true, nil)
	r, err := BuildReport(res, testMeta(w, lines))
	if err != nil {
		t.Fatal(err)
	}
	tb := r.Test
	if tb == nil {
		t.Fatal("no test block in test mode")
	}
	if tb.Trace == nil || tb.Trace.IP != "192.0.2.200" || tb.Trace.Loc != "IR" || tb.Trace.Colo != "FRA" || tb.Trace.Via != "B8" {
		t.Fatalf("trace %+v", tb.Trace)
	}
	if strings.Join(tb.Resolvers, ",") != linkDNS.Addr().String() {
		t.Fatalf("resolvers %v", tb.Resolvers)
	}
	if tb.StageC != "ran" || tb.RelayHellos == 0 || tb.RelayHellos > MaxRelayFlows {
		t.Fatalf("stage_c=%s relay_hellos=%d", tb.StageC, tb.RelayHellos)
	}
	if len(tb.Probes) != min(len(r.Probes), fieldreport.TestMaxProbes) {
		t.Fatalf("%d test probes for %d probes", len(tb.Probes), len(r.Probes))
	}
	var sawAnswer, sawResolver, sawObs, sawRTT bool
	for i, p := range tb.Probes {
		if p.ID != r.Probes[i].ID || p.Variant != r.Probes[i].Variant {
			t.Fatalf("probe %d is %s/%s, report says %s/%s", i, p.ID, p.Variant, r.Probes[i].ID, r.Probes[i].Variant)
		}
		if p.ID == "A1" && p.Variant == "a" && !sawAnswer {
			sawAnswer = strings.Join(p.Answers, ",") == addrGoogle.String()
			sawResolver = p.Resolver == linkDNS.String()
		}
		if p.ID[0] == 'C' && (len(p.Answers) > 0 || p.Resolver != "") {
			t.Fatalf("%s carries an answer or a resolver", p.ID)
		}
		if p.ID == "C2" && p.Obs != nil {
			sawObs = p.Obs.Stop == "reset" && p.Obs.DialMs == 300 && p.Obs.ConnectMs == 200 && p.End == "rst"
		}
		if p.ID == "B1" && p.RTTMs >= 0 && p.HTTPStatus == 204 && p.End != "" {
			sawRTT = true
		}
	}
	if !sawAnswer || !sawResolver || !sawObs || !sawRTT {
		t.Fatalf("answer=%v resolver=%v obs=%v b1=%v: %+v", sawAnswer, sawResolver, sawObs, sawRTT, tb.Probes)
	}
	if len(tb.Curve) == 0 || tb.Curve[len(tb.Curve)-1].Bytes < 9000 {
		t.Fatalf("B6 curve %v", tb.Curve)
	}
	if len(tb.Log) == 0 || len(tb.Log) != min(len(lines), fieldreport.TestMaxLog) {
		t.Fatalf("log %d lines of %d", len(tb.Log), len(lines))
	}
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	// No relay address, port pairing, cover name, route handle or pack id.
	for _, f := range []string{addrRelay.String(), coverName, "route-main", "route-8444", "route-hy2", "pack-test-1"} {
		if strings.Contains(s, f) {
			t.Errorf("test-mode report contains %q", f)
		}
	}
	if _, err := fieldreport.Parse(body); err != nil {
		t.Fatalf("the report does not parse: %v", err)
	}
}

func TestTestMode_CurveOnlyInTestMode(t *testing.T) {
	for _, test := range []bool{false, true} {
		_, res, _ := testWorldRun(t, test, nil)
		for _, p := range res.Probes {
			if p.tcp != nil && len(p.tcp.Curve) > 0 && (!test || p.ID != "B6") {
				t.Fatalf("test=%v: a curve on %s", test, p.ID)
			}
			if test && p.ID == "B6" && len(p.tcp.Curve) == 0 {
				t.Fatal("no B6 curve in test mode")
			}
		}
	}
}

func TestTestMode_StageCSkippedByTheCHistory(t *testing.T) {
	chargedC := 0
	w, res, lines := testWorldRun(t, true, func(e *Env) {
		e.SkipC = true
		e.OnFirstRelaySend = func() { chargedC++ }
	})
	if chargedC != 0 || len(w.relay.calls) != 0 || res.RelayHellos != 0 {
		t.Fatalf("Stage C went out: charged=%d calls=%v hellos=%d", chargedC, w.relay.calls, res.RelayHellos)
	}
	for _, d := range w.net.dials {
		if d.Addr() == addrRelay {
			t.Fatal("a plain hello was sent to the Test relay")
		}
	}
	nC := 0
	for _, p := range res.Probes {
		if p.ID[0] == 'C' {
			nC++
			if p.Result != "skipped" || p.Variant != "rate" {
				t.Fatalf("%s %s/%s", p.ID, p.Result, p.Variant)
			}
		}
	}
	if nC == 0 || !res.Complete {
		t.Fatalf("C entries %d, complete %v", nC, res.Complete)
	}
	r, err := BuildReport(res, testMeta(w, lines))
	if err != nil {
		t.Fatal(err)
	}
	if r.Test.StageC != "skipped_rate" || r.Test.RelayHellos != 0 {
		t.Fatalf("stage_c %s hellos %d", r.Test.StageC, r.Test.RelayHellos)
	}
}

func TestTestMode_CChargedOnceAtTheFirstRelayPacket(t *testing.T) {
	var order []string
	w, _, _ := testWorldRun(t, true, func(e *Env) {
		e.OnFirstSend = func() { order = append(order, "run") }
		e.OnFirstRelaySend = func() { order = append(order, "c") }
	})
	if strings.Join(order, ",") != "run,c" || len(w.relay.calls) == 0 {
		t.Fatalf("charges %v", order)
	}
}

// The per-step line said what the probe looked like alone; once the
// controls are applied, a revised line says what the report carries.
func TestTestMode_LogAgreesWithTheReclassifiedResult(t *testing.T) {
	_, res, lines := testWorldRun(t, true, nil)
	last := map[string]string{}
	re := regexp.MustCompile(`step=(\S+) variant=(\S*) result=(\S+) phase=(\S+)`)
	for _, l := range lines {
		if m := re.FindStringSubmatch(l); m != nil {
			last[m[1]+"/"+m[2]] = m[3] + "/" + m[4]
		}
	}
	revised := false
	for _, l := range lines {
		if strings.Contains(l, "step=B6") && strings.HasSuffix(l, "revised") {
			revised = true
		}
	}
	if !revised {
		t.Fatalf("no revised line for B6: %v", lines)
	}
	n := map[string]int{}
	for _, p := range res.Probes {
		n[p.ID+"/"+p.Variant]++
	}
	for _, p := range res.Probes {
		if n[p.ID+"/"+p.Variant] != 1 {
			continue // two records share the line's words (A1 for two names)
		}
		if got := last[p.ID+"/"+p.Variant]; got != "" && got != p.Result+"/"+p.Phase {
			t.Errorf("%s/%s: log says %s, report says %s/%s", p.ID, p.Variant, got, p.Result, p.Phase)
		}
	}
}

func TestTestMode_RelaxedAllowance(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 2, 0, 0, time.UTC)
	var h History
	h.NoteWith("n1", now, TestAllowance)
	if at := time.Unix(h.Runs[0].At, 0).UTC(); !at.Equal(time.Date(2026, 12, 13, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("kept at %v", at)
	}
	later := now.Add(30 * time.Minute)
	if ok, _ := h.AllowWith("n1", later, TestAllowance); !ok {
		t.Fatal("test mode: 30 min later refused")
	}
	if ok, _ := h.Allow("n1", later); ok {
		t.Fatal("normal: 30 min later allowed")
	}
	// Twelve a day in test mode, three otherwise.
	var d History
	for i := 0; i < 3; i++ {
		d.NoteWith("n"+string(rune('a'+i)), now.Add(time.Duration(i)*time.Minute), TestAllowance)
	}
	if ok, _ := d.Allow("z", now.Add(time.Hour)); ok {
		t.Fatal("normal allowed a fourth run in a day")
	}
	if ok, _ := d.AllowWith("z", now.Add(time.Hour), TestAllowance); !ok {
		t.Fatal("test mode refused a fourth run")
	}
	for i := 3; i < 12; i++ {
		d.NoteWith("n"+string(rune('a'+i)), now.Add(time.Duration(i)*time.Minute), TestAllowance)
	}
	if ok, _ := d.AllowWith("z", now.Add(time.Hour), TestAllowance); ok {
		t.Fatal("test mode allowed a thirteenth run")
	}
}
