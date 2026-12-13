package fieldprobe

import (
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"daal/bundle-go/fieldreport"
)

// TEST MODE: the report's test block (specs/field-test-v1.md §3.9,
// specs/field-probe-v2.md "Test block").
//
// Only with Env.Test. What is kept here is the run's own exact
// measurements and the TESTER's own network (the link resolvers, the raw
// answers for the list's fixed public names, the Cloudflare trace: their
// public address, country and colo — an owner decision for test phones).
// Nothing here ever holds the Test relay's address, port or cover name:
// a Stage C probe keeps timings and the side instance's observation
// (its message scrubbed, the relay's address and cover name cut out
// first), never a resolver or an answer.

// probeTest is one probe's exact measurements.
type probeTest struct {
	start, dur time.Duration
	rtt, first time.Duration
	rx         int64
	httpStatus int
	alpn, end  string
	rcode      string
	answers    []string
	resolver   string
	obs        *fieldreport.TestObs
}

// testRec is the run-wide part of the block.
type testRec struct {
	started   time.Time
	resolvers []string
	trace     *fieldreport.TestTrace
	curve     []fieldreport.CurvePoint
	stageC    string
}

func newTestRec(start time.Time, env Env) *testRec {
	t := &testRec{started: start, resolvers: []string{}}
	if !env.PrivateDNSStrict {
		// The link resolvers the run was given (Stage A asks one of
		// them); none when the phone sends no cleartext DNS of its own.
		seen := map[netip.Addr]bool{}
		for _, r := range env.Resolvers {
			a := r.Addr().Unmap()
			if !a.IsValid() || seen[a] || len(t.resolvers) >= fieldreport.TestMaxResolvers {
				continue
			}
			seen[a] = true
			t.resolvers = append(t.resolvers, a.String())
		}
	}
	return t
}

// noteTest attaches the probe's measurements (test mode only).
func (r *runner) noteTest(rec *ProbeRecord, began time.Time, fill func(*probeTest)) {
	if r.res.test == nil {
		return
	}
	now := time.Now()
	if began.IsZero() {
		began = now
	}
	pt := &probeTest{start: began.Sub(r.res.test.started), dur: now.Sub(began)}
	if fill != nil {
		fill(pt)
	}
	// Belt and braces: a Test-relay probe never carries an answer or a
	// resolver, whatever a fill did.
	if rec.ID[0] != 'A' {
		pt.answers, pt.resolver = nil, ""
	}
	rec.test = pt
}

// dnsFill: a Stage A question — the resolver asked, the rcode and the
// raw answers (addresses and names; the list's fixed public names only
// are ever asked).
func dnsFill(server netip.AddrPort, ans DNSAnswer, err error) func(*probeTest) {
	return func(pt *probeTest) {
		pt.resolver = netip.AddrPortFrom(server.Addr().Unmap(), server.Port()).String()
		if err != nil {
			pt.end = dnsEnd(err)
			return
		}
		pt.end = "ok"
		pt.rcode = dnsRcode(ans.Rcode)
		for _, a := range ans.Addrs {
			pt.answers = appendAnswer(pt.answers, a.Unmap().String())
		}
		for _, c := range ans.CNAME {
			pt.answers = appendAnswer(pt.answers, strings.TrimSuffix(strings.ToLower(c), "."))
		}
	}
}

func appendAnswer(xs []string, s string) []string {
	if len(xs) >= fieldreport.TestMaxAnswers || !fieldreport.IsTestAnswer(s) {
		return xs
	}
	return append(xs, s)
}

func dnsEnd(err error) string {
	switch k := errKind(err); k {
	case "timeout", "cancelled", "refused", "rst", "fin":
		return k
	case "local_error", "local_blocked":
		return "local_error"
	}
	return ""
}

// tcpFill: a TCP probe's timings, bytes, status and how it ended.
func tcpFill(o tcpObs) func(*probeTest) {
	return func(pt *probeTest) {
		pt.rtt, pt.first, pt.rx, pt.httpStatus = o.ConnectRTT, o.FirstAfter, o.Rx, o.HTTPStatus
		switch o.ALPN {
		case "h2", "http/1.1":
			pt.alpn = o.ALPN
		}
		pt.end = tcpEnd(o)
	}
}

func tcpEnd(o tcpObs) string {
	if o.Cancelled {
		return "cancelled"
	}
	switch o.ConnectKind {
	case "":
	case "refused", "timeout":
		return o.ConnectKind
	case "local_error", "local_blocked":
		return "local_error"
	default:
		return ""
	}
	if !o.HandshakeOK {
		switch o.HandshakeEnd {
		case "alert":
			return "tls_alert"
		case "rst", "fin", "timeout":
			return o.HandshakeEnd
		case "":
			// No TLS: how the first event went.
			switch o.FirstEvent {
			case "rst", "fin", "timeout":
				return o.FirstEvent
			}
		}
		return ""
	}
	switch o.EndKind {
	case "fin", "rst", "timeout":
		return o.EndKind
	case "limit", "":
		return "ok"
	}
	return ""
}

func quicFill(ok bool, kind string) func(*probeTest) {
	return func(pt *probeTest) {
		switch {
		case ok:
			pt.end, pt.alpn = "ok", "h3"
		case kind == "refused", kind == "timeout":
			pt.end = kind
		case kind == "local_error", kind == "local_blocked":
			pt.end = "local_error"
		}
	}
}

// relayFill: a side-instance proof of the Test relay — its observation,
// the message scrubbed. No address, port or name of the relay.
func (r *runner) relayFill(out RelayOutcome) func(*probeTest) {
	return func(pt *probeTest) {
		switch {
		case out.Unsupported:
			return
		case out.Cancelled:
			pt.end = "cancelled"
		case out.OK:
			pt.end = "ok"
		case out.Obs.Refused:
			pt.end = "refused"
		case out.Obs.Reset:
			pt.end = "rst"
		case out.Obs.Closed:
			pt.end = "fin"
		case out.Obs.Timeout:
			pt.end = "timeout"
		}
		if out.OK {
			return
		}
		o := out.Obs
		stop := ""
		switch {
		case o.Timeout:
			stop = "timeout"
		case o.Reset:
			stop = "reset"
		case o.Refused:
			stop = "refused"
		case o.Closed:
			stop = "closed"
		}
		phase := string(o.Phase)
		if !fieldreport.TestPhases[phase] {
			phase = ""
		}
		pt.obs = &fieldreport.TestObs{
			Phase: phase, Stop: stop, Progress: o.Progress,
			DialMs: clampMs(o.DialMs), ConnectMs: clampMs(o.ConnectMs),
			FastReset: o.FastReset(), ServerStop: o.ServerStop(),
			Msg: r.scrubMsg(o.Message),
		}
	}
}

func clampMs(v int) int {
	switch {
	case v < 0:
		return 0
	case v > fieldreport.TestMaxMs:
		return fieldreport.TestMaxMs
	}
	return v
}

// scrubMsg: the relay's own address and cover name are cut out by value
// first, then Env.Scrub (engine.Scrub: URLs, addresses, host names,
// tokens) runs, then the cap. Without a Scrub the message is dropped.
func (r *runner) scrubMsg(m string) string {
	if m == "" || r.env.Scrub == nil {
		return ""
	}
	if r.haveRelay {
		for _, v := range []string{r.relay.CoverName, r.relay.Addr.String(), r.relay.Addr.Unmap().String()} {
			if len(v) >= 3 {
				m = strings.ReplaceAll(m, v, "<x>")
			}
		}
	}
	return capRunes(r.env.Scrub(m), fieldreport.TestMaxMsg)
}

func capRunes(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f {
			return ' '
		}
		return c
	}, s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// noteTrace keeps the Cloudflare trace B7 or B8 fetched (the first one
// that came from a verified Cloudflare answer): the tester's own public
// address, country and colo.
func (r *runner) noteTrace(via string, o tcpObs) {
	t := r.res.test
	if t == nil || t.trace != nil || !o.HandshakeOK || !o.CertChecked || !o.CertValid || o.HTTPStatus != 200 {
		return
	}
	var tr fieldreport.TestTrace
	for _, line := range strings.Split(string(o.Body), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "ip":
			if a, err := netip.ParseAddr(v); err == nil {
				tr.IP = a.Unmap().String()
			}
		case "loc":
			if len(v) == 2 && isUpper(v) {
				tr.Loc = v
			}
		case "colo":
			if len(v) >= 3 && len(v) <= 4 && isUpper(v) {
				tr.Colo = v
			}
		}
	}
	if tr.IP == "" {
		return
	}
	tr.Via = via
	t.trace = &tr
}

func isUpper(s string) bool {
	for _, c := range s {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

// buildTestBlock makes the report's test block from a test-mode run.
// log: the run's per-step lines (already scrubbed by the caller's
// Env.Log; cut here to the caps).
func buildTestBlock(res *Result, log []string) *fieldreport.TestBlock {
	t := res.test
	b := &fieldreport.TestBlock{
		V:           fieldreport.TestBlockVersion,
		StartedAt:   t.started.UTC().Format("2006-01-02T15:04:05.000Z"),
		ElapsedMs:   clampMs64(res.Elapsed.Milliseconds()),
		StageC:      t.stageC,
		RelayHellos: res.RelayHellos,
		Resolvers:   append([]string{}, t.resolvers...),
		Trace:       t.trace,
		Probes:      []fieldreport.TestProbe{},
		Log:         []string{},
	}
	if b.StageC == "" {
		b.StageC = "ran"
	}
	if len(t.curve) > 0 {
		b.Curve = append([]fieldreport.CurvePoint(nil), t.curve...)
		if len(b.Curve) > fieldreport.TestMaxCurve {
			b.Curve = b.Curve[:fieldreport.TestMaxCurve]
		}
	}
	for _, p := range res.Probes {
		if len(b.Probes) >= fieldreport.TestMaxProbes {
			break
		}
		tp := fieldreport.TestProbe{ID: p.ID, Variant: p.Variant, Answers: []string{}}
		if pt := p.test; pt != nil {
			tp.StartMs, tp.DurMs = clampMs64(pt.start.Milliseconds()), clampMs64(pt.dur.Milliseconds())
			tp.RTTMs, tp.FirstEventMs = clampMs64(pt.rtt.Milliseconds()), clampMs64(pt.first.Milliseconds())
			tp.RxBytes = min(max(pt.rx, 0), fieldreport.TestMaxRx)
			if pt.httpStatus > 0 && pt.httpStatus <= 999 {
				tp.HTTPStatus = pt.httpStatus
			}
			tp.ALPN, tp.End, tp.DNSRcode, tp.Obs = pt.alpn, pt.end, pt.rcode, pt.obs
			if p.ID[0] == 'A' {
				tp.Answers = append(tp.Answers, pt.answers...)
				tp.Resolver = pt.resolver
			}
			if tp.Obs != nil && !testObsIDs(p.ID) {
				tp.Obs = nil
			}
		}
		b.Probes = append(b.Probes, tp)
	}
	for _, l := range log {
		if len(b.Log) >= fieldreport.TestMaxLog {
			break
		}
		b.Log = append(b.Log, capRunes(l, fieldreport.TestMaxLogChars))
	}
	return b
}

func testObsIDs(id string) bool {
	switch id {
	case "C2", "C3", "C7", "C8", "C9":
		return true
	}
	return false
}

func clampMs64(v int64) int64 {
	switch {
	case v < 0:
		return 0
	case v > fieldreport.TestMaxMs:
		return fieldreport.TestMaxMs
	}
	return v
}
