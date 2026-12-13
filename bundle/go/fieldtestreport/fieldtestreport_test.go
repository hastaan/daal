package fieldtestreport

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"daal/bundle-go/envelope"
	"daal/bundle-go/fieldreport"
)

func mustJSON(t *testing.T, b *Bundle) []byte {
	t.Helper()
	raw, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSampleIsValidAndParsesBack(t *testing.T) {
	for name, b := range map[string]*Bundle{"full": sampleBundle(t), "short": sampleShort(t)} {
		raw := mustJSON(t, b)
		back, err := Parse(raw)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if again := mustJSON(t, back); !bytes.Equal(again, raw) {
			t.Fatalf("%s: round trip changed the bundle\n%s\n%s", name, raw, again)
		}
	}
}

func TestSealOpenRoundTrip(t *testing.T) {
	priv, addr := testKey(t)
	for _, short := range []bool{false, true} {
		b := sampleBundle(t)
		if short {
			b = sampleShort(t)
		}
		want := mustJSON(t, b)
		sealed, err := Seal(b, addr, short)
		if err != nil {
			t.Fatalf("short=%v: %v", short, err)
		}
		if !envelope.SniffReportMagic(sealed) {
			t.Fatal("sealed file must start with the DSBR magic")
		}
		v2, got, err := Open(sealed, priv)
		if err != nil || v2 != nil || got == nil {
			t.Fatalf("short=%v: open %v %v %v", short, v2, got, err)
		}
		if !bytes.Equal(mustJSON(t, got), want) {
			t.Fatalf("short=%v: opened bundle differs", short)
		}
		plain, err := envelope.DecryptReport(sealed, priv)
		if err != nil {
			t.Fatal(err)
		}
		pad := PadFull
		if short {
			pad = PadShort
		}
		if len(plain)%pad != 0 || !bytes.Equal(plain[:4], FrameMagic) {
			t.Fatalf("short=%v: frame %d bytes, head %x", short, len(plain), plain[:4])
		}
		if _, err := Seal(b, addr, !short); err == nil {
			t.Fatal("Seal must refuse a short flag that does not match the bundle")
		}
	}
	// A wrong key does not open it.
	other, _ := testKey(t)
	sealed, _ := Seal(sampleBundle(t), addr, false)
	if _, _, err := Open(sealed, other); err == nil {
		t.Fatal("opened with the wrong key")
	}
}

func TestOpenStillReadsV2Reports(t *testing.T) {
	priv, addr := testKey(t)
	sealed, err := fieldreport.Seal(sampleV2(t), addr)
	if err != nil {
		t.Fatal(err)
	}
	v2, b, err := Open(sealed, priv)
	if err != nil || b != nil || v2 == nil || v2.ReportID != sampleV2(t).ReportID {
		t.Fatalf("v2: %v %v %v", v2, b, err)
	}
}

// sealFrame encrypts an arbitrary plaintext frame.
func sealFrame(t *testing.T, addr string, plain []byte) []byte {
	t.Helper()
	pub, err := fieldreport.DecodeAddress(addr)
	if err != nil {
		t.Fatal(err)
	}
	s, err := envelope.EncryptReport(plain, pub)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func gz(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(data)
	w.Close()
	return buf.Bytes()
}

func rawFrame(gzData []byte, padTo int, padByte byte) []byte {
	n := 8 + len(gzData)
	total := (n + padTo - 1) / padTo * padTo
	out := make([]byte, total)
	copy(out, FrameMagic)
	binary.BigEndian.PutUint32(out[4:], uint32(len(gzData)))
	copy(out[8:], gzData)
	for i := n; i < total; i++ {
		out[i] = padByte
	}
	return out
}

func TestOpenRefusesBadFrames(t *testing.T) {
	priv, addr := testKey(t)
	good := mustJSON(t, sampleBundle(t))

	// A gzip bomb: 3 MiB of spaces compress to a few KiB.
	bomb := gz(t, append(good[:len(good)-1:len(good)-1], append(bytes.Repeat([]byte(" "), 3<<20), '}')...))
	if _, _, err := Open(sealFrame(t, addr, rawFrame(bomb, PadFull, 0)), priv); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("gzip bomb: %v", err)
	}
	// Non-zero padding.
	f := rawFrame(gz(t, good), PadFull, 0)
	f[len(f)-1] = 1
	if _, _, err := Open(sealFrame(t, addr, f), priv); !errors.Is(err, ErrFrame) {
		t.Fatalf("non-zero padding: %v", err)
	}
	// L past the end; L zero.
	f = rawFrame(gz(t, good), PadFull, 0)
	binary.BigEndian.PutUint32(f[4:], uint32(len(f)))
	if _, _, err := Open(sealFrame(t, addr, f), priv); err == nil {
		t.Fatal("L past the end accepted")
	}
	binary.BigEndian.PutUint32(f[4:], 0)
	if _, _, err := Open(sealFrame(t, addr, f), priv); err == nil {
		t.Fatal("L = 0 accepted")
	}
	// Data after the gzip stream inside L.
	g := append(gz(t, good), gz(t, []byte("{}"))...)
	if _, _, err := Open(sealFrame(t, addr, rawFrame(g, PadFull, 0)), priv); err == nil {
		t.Fatal("a second gzip member accepted")
	}
	// An oversize sealed file (zero padding past 256 KiB).
	big := rawFrame(gz(t, good), MaxSealed+PadFull, 0)
	if _, _, err := Open(sealFrame(t, addr, big), priv); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize sealed file: %v", err)
	}
	// Neither '{' nor the frame magic.
	if _, _, err := Open(sealFrame(t, addr, []byte("xx not a report")), priv); err == nil {
		t.Fatal("garbage accepted")
	}
	// A good frame opens (the helpers are right).
	if _, b, err := Open(sealFrame(t, addr, rawFrame(gz(t, good), PadFull, 0)), priv); err != nil || b == nil {
		t.Fatalf("good frame: %v", err)
	}
}

func TestSealRefusesOversize(t *testing.T) {
	_, addr := testKey(t)
	b := sampleBundle(t)
	// Incompressible log lines: 2,000 × 300 random characters ≈ 600 KiB
	// of JSON whose gzip stays over 256 KiB.
	b.Log = randomLog(t, MaxLog)
	if _, err := Seal(b, addr, false); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	s := sampleShort(t)
	s.Passes = []Pass{s.Passes[0], s.Passes[0], s.Passes[0]}
	for i := range s.Passes {
		s.Passes[i].Tries = nil
		for j := 0; j < MaxTries; j++ {
			tr := sampleBundle(t).Passes[0].Tries[0]
			tr.Msg = randomText(MaxMsg)
			s.Passes[i].Tries = append(s.Passes[i].Tries, tr)
		}
	}
	if _, err := Seal(s, addr, true); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("short oversize: %v", err)
	}
}

const textAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGH"

func randomText(n int) string {
	raw := make([]byte, n)
	rand.Read(raw)
	for i := range raw {
		raw[i] = textAlphabet[int(raw[i])%len(textAlphabet)]
	}
	// No 12-word runs, no 40-char runs: break with a comma every 30.
	for i := 29; i < n; i += 30 {
		raw[i] = ','
	}
	return string(raw)
}

func randomLog(t *testing.T, n int) []LogLine {
	out := make([]LogLine, n)
	for i := range out {
		out[i] = LogLine{T: at(i), M: randomText(MaxLogLine)}
	}
	return out
}

func TestSealFitCutsOldestLogLinesFirst(t *testing.T) {
	priv, addr := testKey(t)
	b := sampleBundle(t)
	b.Log = randomLog(t, MaxLog)
	newest := b.Log[len(b.Log)-1].M
	sealed, err := SealFit(b, addr, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(sealed) > MaxSealed || b.Cut.Log == 0 || b.Cut.Log+len(b.Log) != MaxLog {
		t.Fatalf("sealed %d, cut %d, kept %d", len(sealed), b.Cut.Log, len(b.Log))
	}
	if b.Cut.Passes != 0 || b.Cut.Diagnostics {
		t.Fatalf("cut more than the log: %+v", b.Cut)
	}
	_, got, err := Open(sealed, priv)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cut != b.Cut || got.Log[len(got.Log)-1].M != newest {
		t.Fatalf("opened cut %+v, want %+v", got.Cut, b.Cut)
	}
}

func TestSealFitGoesOnToTheOtherCutsThenRefuses(t *testing.T) {
	_, addr := testKey(t)
	b := sampleBundle(t)
	tr := b.Passes[0].Tries[0]
	b.Passes = nil
	for i := 0; i < MaxPasses; i++ {
		p := Pass{N: i, Start: at(i), Origin: "auto", Verdict: "all_failed", NetRef: "0badf00d"}
		for j := 0; j < MaxTries; j++ {
			x := tr
			x.Msg = randomText(MaxMsg)
			p.Tries = append(p.Tries, x)
		}
		b.Passes = append(b.Passes, p)
	}
	b.Log = randomLog(t, 10)
	sealed, err := SealFit(b, addr, false)
	if err != nil {
		t.Fatal(err)
	}
	if b.Cut.Log != 10 || b.Cut.Passes != MaxPasses-50 || len(b.Passes) != 50 || len(sealed) > MaxSealed {
		t.Fatalf("cut %+v, passes %d", b.Cut, len(b.Passes))
	}
	if b.Passes[49].N != MaxPasses-1 {
		t.Fatal("the newest passes must be kept")
	}
	// Still too large after every cut: refused (a short bundle has
	// nothing left to cut but its log, which it does not carry).
	sh := sampleShort(t)
	sh.Passes = []Pass{sh.Passes[0], sh.Passes[0], sh.Passes[0]}
	for i := range sh.Passes {
		sh.Passes[i].Tries = nil
		for j := 0; j < MaxTries; j++ {
			x := tr
			x.Msg = randomText(MaxMsg)
			sh.Passes[i].Tries = append(sh.Passes[i].Tries, x)
		}
	}
	if _, err := SealFit(sh, addr, true); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("short over the armor cap: %v", err)
	}
}

// ---- Validate ---------------------------------------------------------------

func withMsg(t *testing.T, s string) *Bundle {
	b := sampleBundle(t)
	b.Passes[0].Tries[0].Msg = s
	return b
}

func ruleOf(err error) int {
	var ve *ValidateError
	if errors.As(err, &ve) {
		return ve.Rule
	}
	return -1
}

func TestValidateRefusesEverySecretShape(t *testing.T) {
	shapes := map[string]string{
		"age key":        "AGE-SECRET-KEY-1QQQQ",
		"age key lower":  "age-secret-key-1qqqq",
		"pem":            "-----BEGIN PRIVATE KEY",
		"vless":          "vless://x",
		"vmess":          "VMESS://x",
		"trojan":         "trojan://x",
		"ss":             "ss://x",
		"ssr":            "ssr://x",
		"hysteria2":      "hysteria2://x",
		"hy2":            "hy2://x",
		"tuic":           "tuic://x",
		"wireguard":      "wireguard://x",
		"wg":             "wg://x",
		"anytls":         "anytls://x",
		"naive":          "naive+https://x",
		"socks5":         "socks5://x",
		"socks":          "socks://x",
		"daal":           "daal://addr/x",
		"userinfo":       "https://user:pw@x",
		"hex32":          "id 0123456789abcdef0123456789ABCDEF",
		"uuid":           "77777777-2222-3333-4444-555555555555",
		"blob40":         "k=" + strings.Repeat("Ab3+/_-", 6)[:40],
		"ghp":            "ghp_abc",
		"gho":            "gho_abc",
		"ghs":            "ghs_abc",
		"github_pat":     "github_pat_abc",
		"glpat":          "glpat-abc",
		"akia":           "AKIAXYZ",
		"standby space":  "7K2M9Q XR4TV B8N3P WH6JC Z5D1A",
		"standby dash":   "7k2m-9qxr-4tvb-8n3p-wh6j",
		"recovery words": "abandon ability able about above absent absorb abstract absurd abuse access accident",
		"key=":           "key=v",
		"token=":         "x token=abc",
		"secret=":        "Secret=abc",
		"password=":      "password=abc",
		"pass=":          "pass=abc",
		"pbk=":           "pbk=abc",
		"sid=":           "sid=abc",
		"uuid=":          "uuid=abc",
	}
	for name, s := range shapes {
		if s == "" {
			continue
		}
		err := withMsg(t, s).Validate(nil)
		if ruleOf(err) != 2 {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(err.Error(), s) {
			t.Errorf("%s: the error quotes the value", name)
		}
	}
	// Not secrets.
	for _, s := range []string{"key=", "connection reset by peer", "tcp_connect_timeout after 30 s",
		"one two three four five six seven eight nine ten eleven", "pass 41: all failed"} {
		if err := withMsg(t, s).Validate(nil); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
}

func TestValidateRefusesAddressesOutsideTheNamedFields(t *testing.T) {
	for _, s := range []string{"dial 5.75.0.1:443 failed", "to 2001:db8::1", "fe80::1%wlan0",
		"to 2001:db8:0:1:2:3:4:5", "relay.example.com refused", "x.example.com.", "edge7.example.co,"} {
		err := withMsg(t, s).Validate(nil)
		if ruleOf(err) != 3 {
			t.Errorf("%q: %v", s, err)
		}
		if err != nil && strings.Contains(err.Error(), s) {
			t.Errorf("%q: the error quotes the value", s)
		}
	}
	// Not addresses.
	for _, s := range []string{"daal-core-0.9.0+v3-share", "2026-11-20.1", "10:04:05", "e.g. this",
		"n:3", "pass 41: 2 candidates"} {
		if err := withMsg(t, s).Validate(nil); err != nil {
			t.Errorf("%q refused: %v", s, err)
		}
	}
	// Inside the named fields they are allowed (the sample has them).
	b := sampleBundle(t)
	if err := b.Validate(nil); err != nil {
		t.Fatal(err)
	}
	// An address in a label, a route ref or the diagnostics is refused.
	b.Networks[0].SimOperator = "x"
	b.Diagnostics = json.RawMessage(`{"server":"198.51.100.7"}`)
	if err := b.Validate(nil); ruleOf(err) != 3 || !strings.HasSuffix(err.(*ValidateError).Path, "diagnostics") {
		t.Fatalf("diagnostics: %v", err)
	}
	// app.version and app.engine: only the IP rules.
	b = sampleBundle(t)
	b.App.Engine = "engine.example-build.tld"
	if err := b.Validate(nil); err != nil {
		t.Fatalf("engine with a dotted name: %v", err)
	}
	b.App.Engine = "engine 5.75.0.1"
	if ruleOf(b.Validate(nil)) != 3 {
		t.Fatal("an IP in app.engine must be refused")
	}
	// v2 exemptions: the targets list hash (64 hex) and build pass.
	b = sampleBundle(t)
	b.Trigger = "network_test"
	b.Diagnostics = nil
	b.Probe = sampleV2(t)
	if err := b.Validate(nil); err != nil {
		t.Fatalf("v2 exemptions: %v", err)
	}
	b.Probe.Notes = "the relay 5.75.0.1 was slow"
	if ruleOf(b.Validate(nil)) != 3 {
		t.Fatal("probe.notes is not exempt")
	}
}

func TestValidateDenySet(t *testing.T) {
	deny := []string{"5.75.0.1", "Edge7.Example.COM", "abc", "AbCdEfGhIjK", "script.google.com/macros/s/AKfyc"}
	b := sampleBundle(t)
	if err := b.Validate(deny); err != nil {
		t.Fatal(err)
	}
	// A deny hit anywhere, named fields included, any case.
	b.Networks[1].PublicIP = "5.75.0.1"
	err := b.Validate(deny)
	if ruleOf(err) != 4 {
		t.Fatalf("named field: %v", err)
	}
	if strings.Contains(err.Error(), "5.75.0.1") {
		t.Fatal("the error quotes the deny entry")
	}
	b = sampleBundle(t)
	b.Log[0].M = "slot abcdefghijk seen"
	if err := b.Validate(deny); ruleOf(err) != 4 || strings.Contains(err.Error(), "abcdefghijk") {
		t.Fatalf("slot in a log line: %v", err)
	}
	// Entries shorter than 4 are ignored ("abc" is in "abcdefghijk" too,
	// but the sample alone passes above).
	b = sampleBundle(t)
	b.Life[3].Watchdog.Why = "edge7.example.com"
	if ruleOf(b.Validate(deny)) != 4 {
		t.Fatal("deny inside a word")
	}
	// The markers never match.
	b = sampleBundle(t)
	b.Networks[1].PublicIP = MarkerHeld
	b.Networks[0].DNSServers = []string{MarkerWithheld, MarkerHeld}
	if err := b.Validate([]string{"held", "=withheld"}); err != nil {
		t.Fatalf("markers: %v", err)
	}
}

func TestMarkersAreSchemaValidInFreeFields(t *testing.T) {
	b := sampleBundle(t)
	for _, m := range []string{MarkerHeld, MarkerWithheld} {
		b.App.Version, b.App.Commit, b.App.Engine = m, m, m
		b.Device.Release, b.Device.Maker, b.Device.Model = m, m, m
		n := &b.Networks[1]
		n.SimMCCMNC, n.SimOperator, n.NetOperator, n.PublicIP, n.Colo, n.Loc, n.PrivateDNSName = m, m, m, m, m, m, m
		tr := &b.Passes[0].Tries[0]
		tr.Route, tr.RacedWith, tr.Msg = m, m, m
		b.NetMem[0].Route = m
		b.Log[0].M = m
		ps := b.Life[0].ProcessStart
		ps.Release, ps.Maker, ps.Model = m, m, m
		if err := b.Validate(nil); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	// Not in closed words, refs, times.
	b = sampleBundle(t)
	b.Passes[0].Verdict = MarkerWithheld
	if ruleOf(b.Validate(nil)) != 1 {
		t.Fatal("a marker in a word must be a schema failure")
	}
}

func TestSanitize(t *testing.T) {
	deny := []string{"5.75.0.1", "edge7.example.com", "SLOTSLOTSLO"}
	b := sampleBundle(t)
	b.Networks[1].PublicIP = "5.75.0.1"                         // exact, named → =held
	b.Networks[0].DNSServers = []string{"5.75.0.10"}            // substring, named → =withheld
	b.Passes[0].Tries[0].Msg = "dial edge7.example.com refused" // → =withheld
	b.Networks[0].SimOperator = "AKIA TEST"                     // secret shape → =withheld
	b.Log[1].M = "token=SLOTSLOTSLO"                            // dropped
	b.Diagnostics = json.RawMessage(`{"x":"vless://a"}`)        // → null
	if err := b.Sanitize(deny); err != nil {
		t.Fatal(err)
	}
	switch {
	case b.Networks[1].PublicIP != MarkerHeld:
		t.Fatalf("public_ip %q", b.Networks[1].PublicIP)
	case b.Networks[0].DNSServers[0] != MarkerWithheld:
		t.Fatalf("dns %q", b.Networks[0].DNSServers[0])
	case b.Passes[0].Tries[0].Msg != MarkerWithheld, b.Networks[0].SimOperator != MarkerWithheld:
		t.Fatal("not withheld")
	case len(b.Log) != 1 || b.Cut.Log != 1:
		t.Fatalf("log %d cut %d", len(b.Log), b.Cut.Log)
	case string(b.Diagnostics) != "null" || !b.Cut.Diagnostics:
		t.Fatalf("diagnostics %s", b.Diagnostics)
	}
	if err := b.Validate(deny); err != nil {
		t.Fatal(err)
	}
	// A refused path with a hostname's shape is withheld, not fatal.
	b = sampleBundle(t)
	b.Life[7].BundleRefused.Path = "probe.test.trace.ip"
	if err := b.Sanitize(nil); err != nil || b.Life[7].BundleRefused.Path != MarkerWithheld {
		t.Fatalf("refused path: %v %q", err, b.Life[7].BundleRefused.Path)
	}
	// A closed word that would need withholding refuses the bundle.
	b = sampleBundle(t)
	b.Passes[0].Tries[0].Family = "5.75.0.1"
	if err := b.Sanitize(deny); ruleOf(err) != 1 {
		t.Fatalf("word: %v", err)
	}
}

func TestParseIsStrict(t *testing.T) {
	good := mustJSON(t, sampleBundle(t))
	var m map[string]any
	json.Unmarshal(good, &m)
	mutate := func(f func(map[string]any)) []byte {
		var c map[string]any
		json.Unmarshal(good, &c)
		f(c)
		out, _ := json.Marshal(c)
		return out
	}
	cases := map[string][]byte{
		"unknown top":    mutate(func(c map[string]any) { c["extra"] = 1 }),
		"missing top":    mutate(func(c map[string]any) { delete(c, "cut") }),
		"null array":     mutate(func(c map[string]any) { c["log"] = nil }),
		"unknown nested": mutate(func(c map[string]any) { c["app"].(map[string]any)["x"] = "y" }),
		"missing nested": mutate(func(c map[string]any) {
			delete(c["passes"].([]any)[0].(map[string]any)["tries"].([]any)[0].(map[string]any), "msg")
		}),
		"life extra":   mutate(func(c map[string]any) { c["life"].([]any)[1].(map[string]any)["why"] = "x" }),
		"life missing": mutate(func(c map[string]any) { delete(c["life"].([]any)[2].(map[string]any), "retry") }),
		"life kind":    mutate(func(c map[string]any) { c["life"].([]any)[2].(map[string]any)["kind"] = "watchdog" }),
		"null object":  mutate(func(c map[string]any) { c["device"] = nil }),
		"bool for int": mutate(func(c map[string]any) { c["seq"] = true }),
		"bad kind":     mutate(func(c map[string]any) { c["kind"] = "daal-fieldtest-v2" }),
		"trailing":     append(append([]byte(nil), good...), []byte(` {}`)...),
		"duplicate":    append([]byte(`{"kind":"x",`), good[1:]...),
	}
	for name, raw := range cases {
		if _, err := Parse(raw); err == nil {
			t.Errorf("%s accepted", name)
		} else if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v does not wrap ErrInvalid", name, err)
		}
	}
	// probe: a v2 report with an unknown member is refused.
	b := sampleBundle(t)
	b.Trigger, b.Diagnostics, b.Probe = "network_test", nil, sampleV2(t)
	pg := mustJSON(t, b)
	if _, err := Parse(pg); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Replace(pg, []byte(`"relay_ref"`), []byte(`"zzz":1,"relay_ref"`), 1)
	if _, err := Parse(bad); err == nil {
		t.Fatal("unknown probe member accepted")
	}
}

func TestShortBundleLimits(t *testing.T) {
	b := sampleShort(t)
	if err := b.Validate(nil); err != nil {
		t.Fatal(err)
	}
	b.Log = []LogLine{{T: at(1), M: "x"}}
	if ruleOf(b.Validate(nil)) != 1 {
		t.Fatal("short with log")
	}
	b = sampleShort(t)
	b.Probe = sampleV2(t)
	if ruleOf(b.Validate(nil)) != 1 {
		t.Fatal("short with probes")
	}
	b = sampleShort(t)
	b.Diagnostics = json.RawMessage(`{}`)
	if ruleOf(b.Validate(nil)) != 1 {
		t.Fatal("short with diagnostics")
	}
}

func TestRouteRef(t *testing.T) {
	for id, raw := range map[string]bool{
		"rA": true, "route-1.x:2": true, "rp-0123456789ab-r1": false, "5.75.0.1": false,
		"relay.example.com": false, strings.Repeat("r", 33): false, "": false, "r a": false,
	} {
		got := RouteRef(id)
		if (got == id) != raw {
			t.Errorf("%q -> %q", id, got)
		}
		if !routeRefOK(got) || len(got) > 32 {
			t.Errorf("%q -> %q is not a route ref", id, got)
		}
	}
	if NormLabel("  Galaxy A12 (SM-A125F)\n", 40) != "Galaxy A12 SM-A125F" {
		t.Fatalf("label %q", NormLabel("  Galaxy A12 (SM-A125F)\n", 40))
	}
}

// ---- parts ------------------------------------------------------------------

func TestPartsSplitJoin(t *testing.T) {
	_, addr := testKey(t)
	b := sampleBundle(t)
	b.Log = randomLog(t, 400)
	sealed, err := SealFit(b, addr, false)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := SplitParts(sealed)
	if err != nil || len(parts) < 2 {
		t.Fatalf("%d parts, %v", len(parts), err)
	}
	var ip []IndexedPart
	for i := len(parts) - 1; i >= 0; i-- { // received in reverse, one twice
		ip = append(ip, IndexedPart{I: i + 1, N: len(parts), Data: parts[i]})
	}
	ip = append(ip, ip[0])
	joined, err := JoinIndexed(ip)
	if err != nil || !bytes.Equal(joined, sealed) {
		t.Fatalf("join: %v", err)
	}
	if _, err := JoinIndexed(ip[1 : len(ip)-1]); err == nil {
		t.Fatal("a missing part was not noticed")
	}
	if _, err := JoinParts([][]byte{parts[0][:100], parts[1]}); err == nil {
		t.Fatal("a short middle part accepted")
	}
	if _, err := SplitParts(make([]byte, MaxSealed+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatal("over the cap split")
	}
	if n := (MaxSealed + PartMax - 1) / PartMax; n > MaxParts {
		t.Fatalf("the caps disagree: %d parts", n)
	}
}

// ---- armor ------------------------------------------------------------------

func shortSealed(t *testing.T) ([32]byte, []byte) {
	priv, addr := testKey(t)
	sealed, err := Seal(sampleShort(t), addr, true)
	if err != nil {
		t.Fatal(err)
	}
	return priv, sealed
}

func chunksOf(text string) []string { return strings.Split(text, "\n\n") }

func TestArmorRoundTripAnyOrder(t *testing.T) {
	priv, sealed := shortSealed(t)
	text, n, err := Armor(sealed)
	if err != nil {
		t.Fatal(err)
	}
	ch := chunksOf(text)
	if n < 2 || len(ch) != n || n > MaxArmorChunks {
		t.Fatalf("n=%d chunks=%d (sealed %d bytes)", n, len(ch), len(sealed))
	}
	for _, c := range ch {
		lines := strings.Split(c, "\n")
		if len(strings.ReplaceAll(c, "\n", "")) > ArmorChunkChars {
			t.Fatal("chunk over 3,500 characters")
		}
		for _, l := range lines[:len(lines)-1] {
			if len(l) != 64 {
				t.Fatalf("line of %d", len(l))
			}
		}
		if strings.Trim(c, "abcdefghijklmnopqrstuvwxyz234567\n") != "" {
			t.Fatal("armor outside the alphabet")
		}
	}
	// Reversed, upper-cased, with chat noise between the chunks.
	var paste []string
	for i := len(ch) - 1; i >= 0; i-- {
		paste = append(paste, "Forwarded message", strings.ToUpper(ch[i]))
	}
	got, err := Dearmor(strings.Join(paste, "\r\n\r\n") + "\n\nthanks!")
	if err != nil || len(got) != 1 || !bytes.Equal(got[0], sealed) {
		t.Fatalf("dearmor: %d %v", len(got), err)
	}
	if _, b, err := Open(got[0], priv); err != nil || b == nil || !b.Short {
		t.Fatalf("open: %v", err)
	}
	// A messenger's copy of several messages: a "Name, [date time]" line
	// above each chunk and no blank line between them.
	var tg []string
	for i, c := range ch {
		tg = append(tg, fmt.Sprintf("Tester, [13.12.2026 10:0%d]", i), c)
	}
	got, err = Dearmor(strings.Join(tg, "\n"))
	if err != nil || len(got) != 1 || !bytes.Equal(got[0], sealed) {
		t.Fatalf("messenger copy: %d %v", len(got), err)
	}
}

func TestArmorCorruptedAndMissingChunks(t *testing.T) {
	_, sealed := shortSealed(t)
	text, n, _ := Armor(sealed)
	ch := chunksOf(text)
	// A corrupted chunk is ignored: with it the report is incomplete.
	bad := []byte(ch[1])
	if bad[10] == 'a' {
		bad[10] = 'b'
	} else {
		bad[10] = 'a'
	}
	broken := append(append([]string(nil), ch...), "")
	broken[1] = string(bad)
	if _, err := Dearmor(strings.Join(broken, "\n\n")); !errors.Is(err, ErrArmorIncomplete) {
		t.Fatalf("corrupted chunk: %v", err)
	}
	// ... and a good copy of it pasted later completes the report.
	broken[len(broken)-1] = ch[1]
	if got, err := Dearmor(strings.Join(broken, "\n\n")); err != nil || len(got) != 1 || !bytes.Equal(got[0], sealed) {
		t.Fatalf("corrupted plus good copy: %v", err)
	}
	// A missing chunk refuses.
	if _, err := Dearmor(strings.Join(ch[:n-1], "\n\n")); !errors.Is(err, ErrArmorIncomplete) {
		t.Fatalf("missing chunk: %v", err)
	}
	if _, err := Dearmor("hello\n\nnothing here"); !errors.Is(err, ErrNoArmor) {
		t.Fatalf("no armor: %v", err)
	}
	// Two reports in one paste: both come back.
	_, other := shortSealed(t)
	t2, _, _ := Armor(other)
	got, err := Dearmor(text + "\n\n" + t2)
	if err != nil || len(got) != 2 || !bytes.Equal(got[0], sealed) || !bytes.Equal(got[1], other) {
		t.Fatalf("two reports: %d %v", len(got), err)
	}
}

func TestArmorHasNoConstantPattern(t *testing.T) {
	_, sealed := shortSealed(t)
	var texts []string
	for i := 0; i < 8; i++ {
		text, _, err := Armor(sealed)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, text)
	}
	if texts[0][:8] == texts[1][:8] {
		t.Fatal("two runs share a prefix")
	}
	// No position among the first 64 characters of a chunk holds the
	// same character in every run (rid, masked header and masked stream).
	for pos := 0; pos < 64; pos++ {
		same := true
		for _, x := range texts[1:] {
			if x[pos] != texts[0][pos] {
				same = false
				break
			}
		}
		if same {
			t.Fatalf("character %d is the same in every run", pos)
		}
	}
	// Too large for 4 chunks: refused.
	big := append(append([]byte(nil), envelope.ReportMagic...), make([]byte, MaxArmorChunks*ArmorPayloadMax+1)...)
	if _, _, err := Armor(big); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if _, _, err := Armor([]byte("not sealed")); err == nil {
		t.Fatal("unsealed input armored")
	}
}

func TestValidateErrorNamesPathAndRuleOnly(t *testing.T) {
	err := withMsg(t, "vless://secret-thing").Validate(nil)
	var ve *ValidateError
	if !errors.As(err, &ve) || ve.Path != "passes[0].tries[0].msg" || ve.Rule != 2 {
		t.Fatalf("%v", err)
	}
	if want := fmt.Sprintf("%s: passes[0].tries[0].msg (rule 2)", ErrInvalid); err.Error() != want {
		t.Fatalf("%q", err.Error())
	}
}

func BenchmarkValidateFullLog(b *testing.B) {
	t := &testing.T{}
	bd := sampleBundle(t)
	bd.Log = randomLog(t, MaxLog)
	deny := []string{"5.75.0.1", "edge7.example.com", "AbCdEfGhIjk", "script.google.com/macros/s/AKfycbz0123456789"}
	for i := 0; i < b.N; i++ {
		if err := bd.Validate(deny); err != nil {
			b.Fatal(err)
		}
	}
}
