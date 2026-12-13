package fieldreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"daal/bundle-go/envelope"
)

func sampleTest(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(repoFile(t, "test-rigs/field-probe/sample-report-v2-test.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTestBlock_SampleIsValidAndRoundTrips(t *testing.T) {
	r, err := Parse(sampleTest(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.Test == nil || r.Test.Trace == nil || r.Test.Trace.IP != "198.51.100.200" || len(r.Test.Probes) != len(r.Probes) {
		t.Fatalf("test block not read: %+v", r.Test)
	}
	body, err := r.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	again, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := again.Marshal()
	if !bytes.Equal(body, b2) {
		t.Fatal("marshal is not stable")
	}
	pub, priv, _ := envelope.NewReportKey()
	sealed, err := Seal(r, EncodeAddress(pub))
	if err != nil {
		t.Fatal(err)
	}
	got, err := Open(sealed, priv)
	if err != nil || got.Test == nil || len(got.Test.Log) != len(r.Test.Log) {
		t.Fatalf("open: %v", err)
	}
}

// A report without the block is byte-identical to what it was before
// the block existed: no "test" member, the same bytes.
func TestTestBlock_AbsentIsByteIdentical(t *testing.T) {
	r, err := Parse(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.Test != nil {
		t.Fatal("the v2 sample grew a test block")
	}
	body, err := r.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte(`"test"`)) {
		t.Fatal(`"test" in a report without the block`)
	}
	// The same bytes as the report type had before the block: a copy of
	// its members, without `test`.
	type before struct {
		SchemaVersion       int       `json:"schema_version"`
		ReportID            string    `json:"report_id"`
		GeneratedHourBucket string    `json:"generated_hour_bucket"`
		Platform            string    `json:"platform"`
		CountryHint         string    `json:"country_hint"`
		CarrierClass        string    `json:"carrier_class"`
		NetworkLabel        string    `json:"network_label"`
		Net                 Net       `json:"net"`
		App                 App       `json:"app"`
		RelayRef            string    `json:"relay_ref"`
		Run                 Run       `json:"run"`
		Probes              []Probe   `json:"probes"`
		Findings            []Finding `json:"findings"`
		Failures            []Failure `json:"failures"`
		Notes               string    `json:"notes,omitempty"`
	}
	for _, notes := range []string{"", "a note"} {
		r.Notes = notes
		got, _ := json.Marshal(r)
		want, _ := json.Marshal(before{r.SchemaVersion, r.ReportID, r.GeneratedHourBucket, r.Platform, r.CountryHint,
			r.CarrierClass, r.NetworkLabel, r.Net, r.App, r.RelayRef, r.Run, r.Probes, r.Findings, r.Failures, r.Notes})
		if !bytes.Equal(got, want) {
			t.Fatalf("a report without the block changed bytes\n got %s\nwant %s", got, want)
		}
	}
	// And the test sample without its block is the plain sample's shape.
	rt, err := Parse(sampleTest(t))
	if err != nil {
		t.Fatal(err)
	}
	rt.Test = nil
	tb, _ := rt.Marshal()
	if bytes.Contains(tb, []byte(`"test"`)) {
		t.Fatal("a nil block was encoded")
	}
}

func TestTestBlock_StrictParse(t *testing.T) {
	base := string(sampleTest(t))
	for name, mut := range map[string]string{
		"unknown block member":  strings.Replace(base, `"stage_c": "ran",`, `"stage_c": "ran", "relay_addr": "x",`, 1),
		"unknown probe member":  strings.Replace(base, `"end": "ok",`, `"end": "ok", "port": 443,`, 1),
		"unknown trace member":  strings.Replace(base, `"via": "B8"`, `"via": "B8", "host": "x"`, 1),
		"unknown obs member":    strings.Replace(base, `"fast_reset": true,`, `"fast_reset": true, "addr": "x",`, 1),
		"unknown curve member":  strings.Replace(base, `"t_ms": 250,`, `"t_ms": 250, "x": 1,`, 1),
		"missing member":        strings.Replace(base, `"relay_hellos": 4,`, ``, 1),
		"missing probe member":  strings.Replace(base, `"alpn": "h2",`, ``, 1),
		"bad stage_c":           strings.Replace(base, `"stage_c": "ran"`, `"stage_c": "maybe"`, 1),
		"bad trace ip":          strings.Replace(base, `"ip": "198.51.100.200"`, `"ip": "relay.example.net"`, 1),
		"bad loc":               strings.Replace(base, `"loc": "IR"`, `"loc": "Iran"`, 1),
		"bad end":               strings.Replace(base, `"end": "rst"`, `"end": "blocked"`, 1),
		"bad resolver":          strings.Replace(base, `"resolver": "192.0.2.53:53"`, `"resolver": "dns.example.net"`, 1),
		"bad answer":            strings.Replace(base, `"203.0.113.20"`, `"has space.example"`, 1),
		"minute in started_at":  strings.Replace(base, `"2026-11-20T19:07:12.345Z"`, `"2026-11-20T19:07Z"`, 1),
		"version":               strings.Replace(base, `"v": 1,`, `"v": 2,`, 1),
		"log line control char": strings.Replace(base, `result=ok phase=reach"`, `result=ok\u0007phase=reach"`, 1),
	} {
		if mut == base {
			t.Fatalf("%s: mutation did not apply", name)
		}
		if _, err := Parse([]byte(mut)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
	// null where the block has an array.
	for _, path := range [][]string{{"log"}, {"resolvers"}, {"probes"}, {"probes", "0", "answers"}} {
		var m map[string]any
		if err := json.Unmarshal(sampleTest(t), &m); err != nil {
			t.Fatal(err)
		}
		var cur any = m["test"]
		for _, k := range path[:len(path)-1] {
			switch c := cur.(type) {
			case map[string]any:
				cur = c[k]
			case []any:
				cur = c[0]
			}
		}
		cur.(map[string]any)[path[len(path)-1]] = nil
		body, _ := json.Marshal(m)
		if _, err := Parse(body); !errors.Is(err, ErrInvalid) {
			t.Errorf("null %v accepted (%v)", path, err)
		}
	}
}

func TestTestBlock_RelayProbesCarryNoAddress(t *testing.T) {
	r, err := Parse(sampleTest(t))
	if err != nil {
		t.Fatal(err)
	}
	for i := range r.Test.Probes {
		if r.Test.Probes[i].ID == "C4" {
			r.Test.Probes[i].Answers = []string{"198.51.100.77"}
		}
	}
	if err := r.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatal("an answer on a relay probe was accepted")
	}
	r, _ = Parse(sampleTest(t))
	for i := range r.Test.Probes {
		if r.Test.Probes[i].ID == "C2" {
			r.Test.Probes[i].Resolver = "198.51.100.77:443"
		}
	}
	if err := r.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatal("a resolver on a relay probe was accepted")
	}
	r, _ = Parse(sampleTest(t))
	r.Test.Probes[0].Obs = &TestObs{}
	if err := r.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatal("an observation on a DNS probe was accepted")
	}
}

// The field-test bundle's builder (§3.5) puts a marker where it must not
// keep a value; the block stays valid.
func TestTestBlock_MarkersAreValid(t *testing.T) {
	r, err := Parse(sampleTest(t))
	if err != nil {
		t.Fatal(err)
	}
	r.Test.Trace.IP, r.Test.Trace.Loc, r.Test.Trace.Colo = "=held", "=withheld", "=withheld"
	r.Test.Resolvers[0] = "=held"
	r.Test.Probes[0].Answers[0] = "=withheld"
	r.Test.Probes[0].Resolver = "=held"
	r.Test.Log[0] = "=withheld"
	r.Test.Curve = nil
	r.Test.Log = append(r.Test.Log[:0:0], r.Test.Log...)
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(r)
	if _, err := Parse(body); err != nil {
		t.Fatal(err)
	}
}

func TestTestBlock_Caps(t *testing.T) {
	r, err := Parse(sampleTest(t))
	if err != nil {
		t.Fatal(err)
	}
	for len(r.Test.Log) <= TestMaxLog {
		r.Test.Log = append(r.Test.Log, "x")
	}
	if err := r.Validate(); err == nil {
		t.Fatal("201 log lines accepted")
	}
	r, _ = Parse(sampleTest(t))
	r.Test.Log[0] = strings.Repeat("y", TestMaxLogChars+1)
	if err := r.Validate(); err == nil {
		t.Fatal("a long log line accepted")
	}
	r, _ = Parse(sampleTest(t))
	for len(r.Test.Probes) <= TestMaxProbes {
		r.Test.Probes = append(r.Test.Probes, r.Test.Probes[0])
	}
	if err := r.Validate(); err == nil {
		t.Fatal("41 probes accepted")
	}
	r, _ = Parse(sampleTest(t))
	r.Test.Probes[8].Obs.Msg = strings.Repeat("z", TestMaxMsg+1)
	if err := r.Validate(); err == nil {
		t.Fatal("a long msg accepted")
	}
}
