package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/fieldreport"
)

const ftDrop = "https://script.google.com/macros/s/AKfycbz0123456789abcdefABCDEF_-xyz/exec"

func ftAddr(seed byte) string {
	var pub [32]byte
	for i := range pub {
		pub[i] = seed + byte(i)
	}
	return fieldreport.EncodeAddress(pub)
}

var ftKey = bytes.Repeat([]byte{7}, 32)

func ftMember() FieldTestMember {
	slot := "AbCdEfGhIjk"
	return FieldTestMember{Until: "2027-02-10", ReportTo: ftAddr(1), Drop: ftDrop, Slot: slot,
		Tok: FieldTestDropToken(ftKey, slot)}
}

// ftGate lists the member's slot among 15 decoys.
func ftGate(m FieldTestMember) FieldTestGate {
	slots := []string{FieldTestSlotRef(m.Slot)}
	for i := 0; len(slots) < FieldTestGateSlots; i++ {
		slots = append(slots, FieldTestSlotRef(fmt.Sprintf("decoy%06d", i)))
	}
	return FieldTestGate{Until: "2027-02-10", ReportTo: m.ReportTo, DropRef: FieldTestDropRef(m.Drop), Slots: slots}
}

func TestFieldTestMemberRoundTripAndStrictSet(t *testing.T) {
	m := ftMember()
	raw, err := MarshalFieldTestMember(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"v":1,"until":"2027-02-10","report_to":"` + m.ReportTo + `","drop":"` + ftDrop +
		`","slot":"AbCdEfGhIjk","tok":"` + m.Tok + `"}`
	if string(raw) != want {
		t.Fatalf("canonical form\n%s\n%s", raw, want)
	}
	back, err := ParseFieldTestMemberJSON(raw)
	if err != nil || *back != m {
		t.Fatalf("round trip: %+v %v", back, err)
	}
	if len(m.Tok) != 22 || len(FieldTestDropRef(ftDrop)) != 32 || len(FieldTestSlotRef(m.Slot)) != 32 {
		t.Fatal("shapes")
	}
	edit := func(f func(map[string]any)) []byte {
		var o map[string]any
		json.Unmarshal(raw, &o)
		f(o)
		b, _ := json.Marshal(o)
		return b
	}
	bad := map[string][]byte{
		"extra member":   edit(func(o map[string]any) { o["x"] = 1 }),
		"missing tok":    edit(func(o map[string]any) { delete(o, "tok") }),
		"v2":             edit(func(o map[string]any) { o["v"] = 2 }),
		"null slot":      edit(func(o map[string]any) { o["slot"] = nil }),
		"bad date":       edit(func(o map[string]any) { o["until"] = "2027-02-30" }),
		"loose date":     edit(func(o map[string]any) { o["until"] = "2027-2-10" }),
		"upper address":  edit(func(o map[string]any) { o["report_to"] = strings.ToUpper(m.ReportTo) }),
		"uri address":    edit(func(o map[string]any) { o["report_to"] = "daal://addr/" + m.ReportTo }),
		"query":          edit(func(o map[string]any) { o["drop"] = ftDrop + "?x=1" }),
		"port":           edit(func(o map[string]any) { o["drop"] = strings.Replace(ftDrop, ".com/", ".com:443/", 1) }),
		"userinfo":       edit(func(o map[string]any) { o["drop"] = strings.Replace(ftDrop, "https://", "https://u@", 1) }),
		"http":           edit(func(o map[string]any) { o["drop"] = strings.Replace(ftDrop, "https", "http", 1) }),
		"other host":     edit(func(o map[string]any) { o["drop"] = strings.Replace(ftDrop, "script.google", "script.googl", 1) }),
		"short id":       edit(func(o map[string]any) { o["drop"] = "https://script.google.com/macros/s/short/exec" }),
		"slot length":    edit(func(o map[string]any) { o["slot"] = "AbCdEfGhIj" }),
		"slot alphabet":  edit(func(o map[string]any) { o["slot"] = "AbCdEfGhIj+" }),
		"slot bits":      edit(func(o map[string]any) { o["slot"] = "AbCdEfGhIjl" }), // non-zero spare bits
		"reserved slot":  edit(func(o map[string]any) { o["slot"] = FieldTestReservedSlot }),
		"tok length":     edit(func(o map[string]any) { o["tok"] = m.Tok[:21] }),
		"duplicate":      []byte(`{"v":1,"v":1,` + string(raw[7:])),
		"trailing":       append(append([]byte(nil), raw...), []byte(`{}`)...),
		"not an object":  []byte(`[]`),
		"too long":       append(raw[:len(raw)-1:len(raw)-1], []byte(`,"pad":"`+strings.Repeat("x", 2100)+`"}`)...),
		"number as date": edit(func(o map[string]any) { o["until"] = 20270210 }),
	}
	for name, b := range bad {
		if _, err := ParseFieldTestMemberJSON(b); !errors.Is(err, ErrFieldTestMemberMalformed) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), m.Tok) || strings.Contains(err.Error(), "AKfyc") {
			t.Errorf("%s: the error quotes a value", name)
		}
	}
	if !FieldTestSlotOK(FieldTestReservedSlot) {
		t.Fatal("the reserved slot has a slot's shape")
	}
}

func TestReadFieldTestMember_AbsentAndMalformed(t *testing.T) {
	mk := func(members map[string][]byte) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		names := make([]string, 0, len(members))
		for n := range members {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			w, _ := zw.Create(n)
			w.Write(members[n])
		}
		zw.Close()
		return buf.Bytes()
	}
	raw, _ := MarshalFieldTestMember(ftMember())
	// An Everyone-style file: no member.
	if _, err := ReadFieldTestMember(mk(map[string][]byte{"manifest.json": []byte("{}")})); !errors.Is(err, ErrNoFieldTestMember) {
		t.Fatalf("absent: %v", err)
	}
	got, err := ReadFieldTestMember(mk(map[string][]byte{"manifest.json": []byte("{}"), FieldTestMemberPath: raw}))
	if err != nil || *got != ftMember() {
		t.Fatalf("present: %v", err)
	}
	if _, err := ReadFieldTestMember(mk(map[string][]byte{FieldTestMemberPath: []byte(`{"v":1}`)})); !errors.Is(err, ErrFieldTestMemberMalformed) {
		t.Fatalf("malformed: %v", err)
	}
	if _, err := ReadFieldTestMember(mk(map[string][]byte{FieldTestMemberPath: bytes.Repeat([]byte(" "), 4096)})); !errors.Is(err, ErrFieldTestMemberMalformed) {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := ReadFieldTestMember([]byte("not a zip")); !errors.Is(err, ErrFieldTestMemberMalformed) {
		t.Fatalf("not a zip: %v", err)
	}
}

func TestFieldTestGate(t *testing.T) {
	m := ftMember()
	g := ftGate(m)
	raw, err := MarshalFieldTestGate(g)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseFieldTestGateJSON(raw)
	if err != nil || !sort.StringsAreSorted(back.Slots) || len(back.Slots) != 16 {
		t.Fatalf("round trip: %v", err)
	}
	if g.Slots[0] != FieldTestSlotRef(m.Slot) {
		t.Fatal("MarshalFieldTestGate must not reorder its input")
	}
	// It holds no URL, slot or token.
	for _, s := range []string{ftDrop, m.Slot, m.Tok, "script.google"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatalf("the gate carries %q", s)
		}
	}
	for name, mut := range map[string]func(*FieldTestGate){
		"15 slots":     func(g *FieldTestGate) { g.Slots = g.Slots[:15] },
		"17 slots":     func(g *FieldTestGate) { g.Slots = append(g.Slots, strings.Repeat("0", 32)) },
		"duplicate":    func(g *FieldTestGate) { g.Slots[1] = g.Slots[0] },
		"upper hex":    func(g *FieldTestGate) { g.Slots[3] = strings.ToUpper(g.Slots[3]) },
		"short ref":    func(g *FieldTestGate) { g.Slots[3] = g.Slots[3][:31] },
		"bad drop ref": func(g *FieldTestGate) { g.DropRef = "xyz" },
		"bad address":  func(g *FieldTestGate) { g.ReportTo = "daal1xyz" },
		"bad date":     func(g *FieldTestGate) { g.Until = "tomorrow" },
	} {
		c := ftGate(m)
		c.Slots = append([]string(nil), c.Slots...)
		mut(&c)
		if _, err := MarshalFieldTestGate(c); !errors.Is(err, ErrFieldTestGateMalformed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// As signed: unsorted refused, extra member refused.
	var o map[string]any
	json.Unmarshal(raw, &o)
	sl := o["slots"].([]any)
	sl[0], sl[1] = sl[1], sl[0]
	unsorted, _ := json.Marshal(o)
	if _, err := ParseFieldTestGateJSON(unsorted); err == nil {
		t.Fatal("unsorted slots accepted")
	}
	json.Unmarshal(raw, &o)
	o["drop"] = ftDrop
	extra, _ := json.Marshal(o)
	if _, err := ParseFieldTestGateJSON(extra); err == nil {
		t.Fatal("a gate with a drop URL accepted")
	}
	// From the row's engine config.
	cfg := `{"_desync":{"v":1},"_field_test":` + string(raw) + `}`
	if got, err := FieldTestGateFromEngineConfig(cfg); err != nil || got.DropRef != g.DropRef {
		t.Fatalf("engine config: %v", err)
	}
	for _, c := range []string{"", "  ", `{"_desync":{"v":1}}`} {
		if _, err := FieldTestGateFromEngineConfig(c); !errors.Is(err, ErrNoFieldTestGate) {
			t.Errorf("%q: %v", c, err)
		}
	}
	if _, err := FieldTestGateFromEngineConfig(`{"_field_test":{"v":1}}`); !errors.Is(err, ErrFieldTestGateMalformed) {
		t.Fatalf("malformed gate: %v", err)
	}
}

func TestFieldTestEngineConfigKeepsTheGate(t *testing.T) {
	m := ftMember()
	raw, _ := MarshalFieldTestGate(ftGate(m))
	fc := `{"_endpoint":{"v":1,"server":"198.51.100.1"},"_field_test":` + string(raw) + `,"other":1}`
	got := EngineFamilyConfig(json.RawMessage(fc))
	if !strings.Contains(got, `"_field_test"`) || strings.Contains(got, "198.51.100.1") {
		t.Fatalf("engine config %s", got)
	}
	if g, err := FieldTestGateFromEngineConfig(got); err != nil || !m.Matches(g) {
		t.Fatalf("gate from the row: %v", err)
	}
}

func TestFieldTestCheck(t *testing.T) {
	m := ftMember()
	g := ftGate(m)
	day := func(s string) time.Time {
		d, _ := time.Parse("2006-01-02", s)
		return d.Add(13 * time.Hour)
	}
	signed := day("2026-12-13")
	now := day("2027-01-05")
	until, ok, why := m.Check(&g, signed, now)
	if !ok || until.Format("2006-01-02") != "2027-02-10" || why != "" {
		t.Fatalf("valid: %v %v %s", until, ok, why)
	}
	// The effective until is the earlier of the two.
	g2 := g
	g2.Until = "2027-01-20"
	if until, ok, _ := m.Check(&g2, signed, now); !ok || until.Format("2006-01-02") != "2027-01-20" {
		t.Fatalf("min until: %v", until)
	}
	// The last day still counts; the day after does not.
	if _, ok, _ := m.Check(&g, signed, day("2027-02-10")); !ok {
		t.Fatal("last day")
	}
	if _, ok, why := m.Check(&g, signed, day("2027-02-11")); ok || why != "expired" {
		t.Fatalf("expired: %s", why)
	}
	type ck struct {
		m      FieldTestMember
		g      FieldTestGate
		signed time.Time
		now    time.Time
		why    string
	}
	cases := map[string]ck{}
	// Slot not listed.
	mm := m
	mm.Slot = "ZZZZZZZZZZY"
	mm.Tok = FieldTestDropToken(ftKey, mm.Slot)
	cases["slot not listed"] = ck{mm, g, signed, now, "slot"}
	mr := m
	mr.ReportTo = ftAddr(9)
	cases["report_to differs"] = ck{mr, g, signed, now, "report_to"}
	md := m
	md.Drop = strings.Replace(ftDrop, "AKfyc", "AKfyd", 1)
	cases["drop ref differs"] = ck{md, g, signed, now, "drop_ref"}
	// The gate's until more than 60 days after the signing day.
	gl := g
	gl.Until = "2027-02-12" // signed 2026-12-13 + 61
	ml := m
	ml.Until = "2027-02-12"
	cases["gate until > signed + 60 d"] = ck{ml, gl, signed, now, "gate_too_long"}
	// A clock set back does not buy a longer window.
	cases["clock set back"] = ck{m, g, signed, day("2026-12-01"), "too_far"}
	cases["no signing date"] = ck{m, g, time.Time{}, now, "signed_at"}
	for name, c := range cases {
		gg := c.g
		if _, ok, why := c.m.Check(&gg, c.signed, c.now); ok || why != c.why {
			t.Errorf("%s: ok=%v why=%s", name, ok, why)
		}
	}
	// Exactly 60 days after signing is fine.
	g60 := g
	g60.Until = "2027-02-11"
	if _, ok, why := m.Check(&g60, signed, now); !ok {
		t.Fatalf("60 days: %s", why)
	}
	var nilM *FieldTestMember
	if _, ok, why := nilM.Check(&g, signed, now); ok || why != "no_member" {
		t.Fatal("nil member")
	}
	if _, ok, why := m.Check(nil, signed, now); ok || why != "no_gate" {
		t.Fatal("nil gate")
	}
}
