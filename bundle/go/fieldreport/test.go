package fieldreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// THE TEST BLOCK (specs/field-test-v1.md §3.9; specs/field-probe-v2.md
// "Test block").
//
// A report made on a phone whose test mode is on (a field-test build,
// a publisher-signed gate and the tester's own member) carries one more
// member, `test`: the exact timings, the link resolvers, the raw DNS
// answers for the list's FIXED public names, the Cloudflare trace (the
// tester's own public IP, country and colo), the side probes'
// observations, the B6 byte curve and the per-step lines production
// turns off. It is the ONLY place in a v2 report where an address may
// appear, and only in the named fields: resolvers[], trace.ip,
// probes[].answers[] (Stage A) and probes[].resolver (Stage A). A
// Stage C probe carries timings and its observation only — never an
// address, a port or a cover name of the Test relay.
//
// A report without the block is byte-identical to a v2 report as it was
// before the block existed (`omitempty`), and every release build
// (nofieldtest) makes reports without it.

// TestBlockVersion is the test block's own version.
const TestBlockVersion = 1

// Caps of the test block.
const (
	TestMaxResolvers = 4
	TestMaxProbes    = 40
	TestMaxAnswers   = 8
	TestMaxCurve     = 64
	TestMaxLog       = 200
	TestMaxLogChars  = 200
	TestMaxMsg       = 160
	// TestMaxNameLen caps a hostname in answers[].
	TestMaxNameLen = 64
	// TestMaxMs caps every millisecond field (a run stops at 4 min).
	TestMaxMs = 10 * 60 * 1000
	// TestMaxRx caps a byte count (B6 reads at most 256 KiB).
	TestMaxRx = 1 << 24
)

// Markers the field-test bundle builder puts in place of a value it
// must not carry (bundle/go/fieldtestreport MarkerHeld / MarkerWithheld,
// §3.5): valid in every free string field of the block.
const (
	testMarkerHeld     = "=held"
	testMarkerWithheld = "=withheld"
)

func isTestMarker(s string) bool { return s == testMarkerHeld || s == testMarkerWithheld }

// TestBlock is `test`.
type TestBlock struct {
	V         int    `json:"v"`
	StartedAt string `json:"started_at"`
	ElapsedMs int64  `json:"elapsed_ms"`
	// StageC: ran | skipped_rate (the relay-facing allowance said no) |
	// skipped_no_relay.
	StageC string `json:"stage_c"`
	// RelayHellos: connections the run made to the Test relay.
	RelayHellos int `json:"relay_hellos"`
	// Resolvers: the link's resolvers the run was given (addresses).
	Resolvers []string     `json:"resolvers"`
	Trace     *TestTrace   `json:"trace"`
	Probes    []TestProbe  `json:"probes"`
	Curve     []CurvePoint `json:"curve"`
	Log       []string     `json:"log"`
}

// TestTrace is what Cloudflare's /cdn-cgi/trace said (B7 or B8): the
// tester's own public address, its country and the edge's colo.
type TestTrace struct {
	IP   string `json:"ip"`
	Loc  string `json:"loc"`
	Colo string `json:"colo"`
	Via  string `json:"via"`
}

// TestProbe is one report probe's exact measurements, in the order of
// the report's `probes` (the first TestMaxProbes of them).
type TestProbe struct {
	ID           string   `json:"id"`
	Variant      string   `json:"variant"`
	StartMs      int64    `json:"start_ms"`
	DurMs        int64    `json:"dur_ms"`
	RTTMs        int64    `json:"rtt_ms"`
	FirstEventMs int64    `json:"first_event_ms"`
	RxBytes      int64    `json:"rx_bytes"`
	HTTPStatus   int      `json:"http_status"`
	ALPN         string   `json:"alpn"`
	End          string   `json:"end"`
	DNSRcode     string   `json:"dns_rcode"`
	Answers      []string `json:"answers"`
	Resolver     string   `json:"resolver"`
	Obs          *TestObs `json:"obs"`
}

// TestObs is a Test-relay side probe's observation (C2, C3, C7–C9).
type TestObs struct {
	Phase      string `json:"phase"`
	Stop       string `json:"stop"`
	Progress   bool   `json:"progress"`
	DialMs     int    `json:"dial_ms"`
	ConnectMs  int    `json:"connect_ms"`
	FastReset  bool   `json:"fast_reset"`
	ServerStop bool   `json:"server_stop"`
	// Msg: the engine's error text, scrubbed (engine.Scrub) and cut.
	Msg string `json:"msg"`
}

// CurvePoint is one B6 sample: bytes received so far, t_ms after the
// probe began.
type CurvePoint struct {
	TMs   int64 `json:"t_ms"`
	Bytes int64 `json:"bytes"`
}

// Closed sets of the test block.
var (
	TestStageC  = set("ran", "skipped_rate", "skipped_no_relay")
	TestALPNs   = set("", "h2", "http/1.1", "h3")
	TestEnds    = set("ok", "rst", "fin", "timeout", "tls_alert", "refused", "local_error", "cancelled", "")
	TestVia     = set("B7", "B8")
	TestPhases  = set("reach", "handshake", "carry", "")
	TestStops   = set("timeout", "reset", "refused", "closed", "")
	testObsIDs  = set("C2", "C3", "C7", "C8", "C9")
	reTestTime  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\.[0-9]{3}Z$`)
	reTestLoc   = regexp.MustCompile(`^[A-Z]{2}$`)
	reTestColo  = regexp.MustCompile(`^[A-Z]{3,4}$`)
	reTestHost  = regexp.MustCompile(`^(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}$`)
	testMembers = map[string][]string{
		"block": {"v", "started_at", "elapsed_ms", "stage_c", "relay_hellos", "resolvers", "trace", "probes", "curve", "log"},
		"trace": {"ip", "loc", "colo", "via"},
		"probe": {"id", "variant", "start_ms", "dur_ms", "rtt_ms", "first_event_ms", "rx_bytes", "http_status", "alpn",
			"end", "dns_rcode", "answers", "resolver", "obs"},
		"obs":   {"phase", "stop", "progress", "dial_ms", "connect_ms", "fast_reset", "server_stop", "msg"},
		"point": {"t_ms", "bytes"},
	}
)

// IsTestAnswer: an entry of answers[] — an IP address or a hostname of
// at most TestMaxNameLen characters (lower case, no trailing dot).
func IsTestAnswer(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	return len(s) <= TestMaxNameLen && reTestHost.MatchString(s)
}

func testIP(s string) bool {
	if isTestMarker(s) {
		return true
	}
	_, err := netip.ParseAddr(s)
	return err == nil
}

func testFree(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && printable(s)
}

func printable(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func ms(v int64) bool { return v >= 0 && v <= TestMaxMs }

func (t *TestBlock) validate() error {
	switch {
	case t.V != TestBlockVersion:
		return errors.New("v")
	case !reTestTime.MatchString(t.StartedAt):
		return errors.New("started_at")
	case !ms(t.ElapsedMs):
		return errors.New("elapsed_ms")
	case !TestStageC[t.StageC]:
		return errors.New("stage_c")
	case t.RelayHellos < 0 || t.RelayHellos > 32:
		return errors.New("relay_hellos")
	case t.Resolvers == nil || len(t.Resolvers) > TestMaxResolvers:
		return errors.New("resolvers")
	case t.Probes == nil || len(t.Probes) > TestMaxProbes:
		return errors.New("probes")
	case t.Curve != nil && len(t.Curve) > TestMaxCurve:
		return errors.New("curve")
	case t.Log == nil || len(t.Log) > TestMaxLog:
		return errors.New("log")
	}
	for i, r := range t.Resolvers {
		if !testIP(r) {
			return fmt.Errorf("resolvers[%d]", i)
		}
	}
	if tr := t.Trace; tr != nil {
		switch {
		case !testIP(tr.IP):
			return errors.New("trace.ip")
		case !(tr.Loc == "" || isTestMarker(tr.Loc) || reTestLoc.MatchString(tr.Loc)):
			return errors.New("trace.loc")
		case !(tr.Colo == "" || isTestMarker(tr.Colo) || reTestColo.MatchString(tr.Colo)):
			return errors.New("trace.colo")
		case !TestVia[tr.Via]:
			return errors.New("trace.via")
		}
	}
	for i, p := range t.Probes {
		if err := p.validate(); err != nil {
			return fmt.Errorf("probes[%d].%v", i, err)
		}
	}
	for i, c := range t.Curve {
		if !ms(c.TMs) || c.Bytes < 0 || c.Bytes > TestMaxRx {
			return fmt.Errorf("curve[%d]", i)
		}
	}
	for i, l := range t.Log {
		if !testFree(l, TestMaxLogChars) {
			return fmt.Errorf("log[%d]", i)
		}
	}
	return nil
}

func (p TestProbe) validate() error {
	if _, ok := ProbeNames[p.ID]; !ok {
		return errors.New("id")
	}
	stageA := p.ID[0] == 'A'
	switch {
	case !reVariant.MatchString(p.Variant):
		return errors.New("variant")
	case !ms(p.StartMs), !ms(p.DurMs), !ms(p.RTTMs), !ms(p.FirstEventMs):
		return errors.New("ms")
	case p.RxBytes < 0 || p.RxBytes > TestMaxRx:
		return errors.New("rx_bytes")
	case p.HTTPStatus < 0 || p.HTTPStatus > 999:
		return errors.New("http_status")
	case !TestALPNs[p.ALPN]:
		return errors.New("alpn")
	case !TestEnds[p.End]:
		return errors.New("end")
	case p.DNSRcode != "" && !DNSRcodes[p.DNSRcode]:
		return errors.New("dns_rcode")
	case p.Answers == nil || len(p.Answers) > TestMaxAnswers:
		return errors.New("answers")
	// Raw answers and the resolver asked: Stage A only (the list's fixed
	// public names). Never on a Test-relay probe.
	case !stageA && (len(p.Answers) > 0 || p.Resolver != ""):
		return errors.New("answers")
	case p.Obs != nil && !testObsIDs[p.ID]:
		return errors.New("obs")
	}
	for _, a := range p.Answers {
		if !isTestMarker(a) && !IsTestAnswer(a) {
			return errors.New("answers")
		}
	}
	if p.Resolver != "" && !isTestMarker(p.Resolver) {
		if _, err := netip.ParseAddrPort(p.Resolver); err != nil {
			return errors.New("resolver")
		}
	}
	if o := p.Obs; o != nil {
		switch {
		case !TestPhases[o.Phase]:
			return errors.New("obs.phase")
		case !TestStops[o.Stop]:
			return errors.New("obs.stop")
		case !ms(int64(o.DialMs)), !ms(int64(o.ConnectMs)):
			return errors.New("obs.ms")
		case !testFree(o.Msg, TestMaxMsg):
			return errors.New("obs.msg")
		}
	}
	return nil
}

// ---- strict decoding ----------------------------------------------------
//
// The block is decoded strictly whatever decoder reads the report: an
// unknown member, a missing member or trailing data inside `test` is
// refused (Parse's DisallowUnknownFields does not reach a custom
// UnmarshalJSON, so each type checks its own member set).

func strictObject(raw []byte, kind string, v any) error {
	raw = bytes.TrimSpace(raw)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if m == nil {
		return fmt.Errorf("test %s: not an object", kind)
	}
	want := testMembers[kind]
	if len(m) != len(want) {
		got := make([]string, 0, len(m))
		for k := range m {
			got = append(got, k)
		}
		sort.Strings(got)
		return fmt.Errorf("test %s: members %s", kind, strings.Join(safeKeys(got), ","))
	}
	for _, k := range want {
		if _, ok := m[k]; !ok {
			return fmt.Errorf("test %s: missing %s", kind, k)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return fmt.Errorf("test %s: trailing data", kind)
	}
	return nil
}

// safeKeys keeps an error message to the member names this package
// knows: an unknown key is not quoted (it could be anything).
func safeKeys(ks []string) []string {
	known := map[string]bool{}
	for _, ms := range testMembers {
		for _, k := range ms {
			known[k] = true
		}
	}
	out := make([]string, 0, len(ks))
	for _, k := range ks {
		if known[k] {
			out = append(out, k)
		} else {
			out = append(out, "?")
		}
	}
	return out
}

// nullArray: these members are arrays, never null.
func nullMember(raw []byte, name string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	return bytes.Equal(bytes.TrimSpace(m[name]), []byte("null"))
}

// UnmarshalJSON decodes the block strictly.
func (t *TestBlock) UnmarshalJSON(raw []byte) error {
	type plain TestBlock
	var p plain
	if err := strictObject(raw, "block", &p); err != nil {
		return err
	}
	for _, n := range []string{"resolvers", "probes", "log"} {
		if nullMember(raw, n) {
			return fmt.Errorf("test block: %s is null", n)
		}
	}
	*t = TestBlock(p)
	return nil
}

// UnmarshalJSON decodes the trace strictly.
func (t *TestTrace) UnmarshalJSON(raw []byte) error {
	type plain TestTrace
	var p plain
	if err := strictObject(raw, "trace", &p); err != nil {
		return err
	}
	*t = TestTrace(p)
	return nil
}

// UnmarshalJSON decodes one probe strictly.
func (t *TestProbe) UnmarshalJSON(raw []byte) error {
	type plain TestProbe
	var p plain
	if err := strictObject(raw, "probe", &p); err != nil {
		return err
	}
	if nullMember(raw, "answers") {
		return errors.New("test probe: answers is null")
	}
	*t = TestProbe(p)
	return nil
}

// UnmarshalJSON decodes an observation strictly.
func (t *TestObs) UnmarshalJSON(raw []byte) error {
	type plain TestObs
	var p plain
	if err := strictObject(raw, "obs", &p); err != nil {
		return err
	}
	*t = TestObs(p)
	return nil
}

// UnmarshalJSON decodes a curve point strictly.
func (t *CurvePoint) UnmarshalJSON(raw []byte) error {
	type plain CurvePoint
	var p plain
	if err := strictObject(raw, "point", &p); err != nil {
		return err
	}
	*t = CurvePoint(p)
	return nil
}
