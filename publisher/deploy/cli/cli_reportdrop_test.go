package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldreport"
	"daal/bundle-go/fieldtestreport"
	"daal/publisher/deploy/reportdrop"
	"daal/publisher/deploy/reportdrop/reportdroptest"
)

// dropFixture: a fake inbox deployed with the script report-drop-script
// printed for a key report-drop-keygen made, and the 0600 key file.
type dropFixture struct {
	fake    *reportdroptest.Fake
	url     string
	key     []byte
	keyHex  string
	keyFile string
}

func newDropFixture(t *testing.T) *dropFixture {
	t.Helper()
	var out, errb bytes.Buffer
	if rc := Run([]string{"report-drop-keygen", "--out", "-"}, &out, &errb); rc != 0 {
		t.Fatalf("keygen rc=%d %s", rc, errb.String())
	}
	var kg struct {
		Key string `json:"drop_key_hex"`
	}
	if err := json.Unmarshal(out.Bytes(), &kg); err != nil || len(kg.Key) != 64 {
		t.Fatalf("keygen output %q", out.String())
	}
	keyFile := filepath.Join(t.TempDir(), "drop.key")
	if err := os.WriteFile(keyFile, []byte(kg.Key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if rc := Run([]string{"report-drop-script", "--drop-key-file", keyFile}, &out, &errb); rc != 0 {
		t.Fatalf("script rc=%d %s", rc, errb.String())
	}
	var sc struct {
		Script   string `json:"script"`
		Manifest string `json:"manifest"`
	}
	if err := json.Unmarshal(out.Bytes(), &sc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sc.Script, "__DAAL_DROP_KEY_B64__") || !strings.Contains(sc.Manifest, "auth/drive\"") {
		t.Fatal("the printed script still has its placeholder, or the manifest lacks its scope")
	}
	f := reportdroptest.New()
	t.Cleanup(f.Close)
	u, err := f.Deploy(sc.Script)
	if err != nil {
		t.Fatal(err)
	}
	old := reportDropNetwork
	reportDropNetwork = f.Network
	t.Cleanup(func() { reportDropNetwork = old })
	key, _ := hex.DecodeString(kg.Key)
	return &dropFixture{fake: f, url: u, key: key, keyHex: kg.Key, keyFile: keyFile}
}

func (d *dropFixture) run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := Run(args, &out, &errb)
	// No verb that talks to the inbox ever prints the key.
	if strings.Contains(out.String()+errb.String(), d.keyHex) {
		t.Fatalf("%s printed the drop key", args[0])
	}
	return rc, out.String(), errb.String()
}

func (d *dropFixture) client(t *testing.T) *reportdrop.Client {
	c, err := reportdrop.NewClient(d.url, d.key, d.fake.Network())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReportDropSlot(t *testing.T) {
	d := newDropFixture(t)
	rc, out, errs := d.run(t, "report-drop-slot", "--drop-key-file", d.keyFile)
	if rc != 0 {
		t.Fatalf("rc=%d %s", rc, errs)
	}
	var s struct{ Slot, Tok string }
	_ = json.Unmarshal([]byte(out), &s)
	if !bundle.FieldTestSlotOK(s.Slot) || s.Slot == bundle.FieldTestReservedSlot || s.Tok != bundle.FieldTestDropToken(d.key, s.Slot) {
		t.Fatalf("slot output %q", out)
	}
	rc, out, _ = d.run(t, "report-drop-slot", "--drop-key-file", d.keyFile, "--slot", "AAECAwQFBgc")
	if rc != 0 || !strings.Contains(out, bundle.FieldTestDropToken(d.key, "AAECAwQFBgc")) {
		t.Fatalf("given slot: rc=%d %s", rc, out)
	}
	for _, bad := range [][]string{
		{"--slot", bundle.FieldTestReservedSlot},
		{"--slot", "short"},
		{"--revoke", "AAECAwQFBgc"}, // no --url
		{"--revoke", "AAECAwQFBgc", "--unrevoke", "AAECAwQFBgc", "--url", d.url},
		{"--url", d.url},
	} {
		if rc, _, _ := d.run(t, append([]string{"report-drop-slot", "--drop-key-file", d.keyFile}, bad...)...); rc != 2 {
			t.Errorf("%v: rc=%d, want 2", bad, rc)
		}
	}

	// Revoke and unrevoke at the inbox.
	rc, out, errs = d.run(t, "report-drop-slot", "--drop-key-file", d.keyFile, "--url", d.url, "--revoke", s.Slot)
	if rc != 0 || strings.TrimSpace(out) != `{"ok":true}` || len(d.fake.Revoked(d.url)) != 1 {
		t.Fatalf("revoke rc=%d %s %s", rc, out, errs)
	}
	if rc, _, _ := d.run(t, "report-drop-slot", "--drop-key-file", d.keyFile, "--url", d.url, "--unrevoke", s.Slot); rc != 0 || len(d.fake.Revoked(d.url)) != 0 {
		t.Fatalf("unrevoke rc=%d", rc)
	}
	d.fake.Down = true
	rc, out, _ = d.run(t, "report-drop-slot", "--drop-key-file", d.keyFile, "--url", d.url, "--revoke", s.Slot)
	if rc != 1 || strings.TrimSpace(out) != `{"error":"unreachable"}` {
		t.Fatalf("revoke while down: rc=%d %s", rc, out)
	}
}

func TestReportsPull_PingAndSelftest(t *testing.T) {
	d := newDropFixture(t)
	base := []string{"reports-pull", "--url", d.url, "--drop-key-file", d.keyFile}
	if rc, out, errs := d.run(t, append(base, "--ping")...); rc != 0 || strings.TrimSpace(out) != `{"ok":true}` {
		t.Fatalf("ping rc=%d %s %s", rc, out, errs)
	}
	if rc, out, errs := d.run(t, append(base, "--selftest")...); rc != 0 || strings.TrimSpace(out) != `{"ok":true}` {
		t.Fatalf("selftest rc=%d %s %s", rc, out, errs)
	}
	if n := len(d.fake.Files(d.url)); n != 0 {
		t.Fatalf("the selftest left %d files", n)
	}
	// Drive does not keep the part: exit 5.
	d.fake.DriveFail = true
	if rc, out, _ := d.run(t, append(base, "--selftest")...); rc != 5 || strings.TrimSpace(out) != `{"error":"drive"}` {
		t.Fatalf("drive failing: rc=%d %s", rc, out)
	}
	d.fake.DriveFail = false
	// Another script at the address: exit 4.
	stranger := d.fake.DeployStranger()
	for _, mode := range []string{"--ping", "--selftest"} {
		if rc, out, _ := d.run(t, "reports-pull", "--url", stranger, "--drop-key-file", d.keyFile, mode); rc != 4 || strings.TrimSpace(out) != `{"error":"not_drop"}` {
			t.Fatalf("%s stranger: rc=%d %s", mode, rc, out)
		}
	}
	// No network: exit 3.
	d.fake.Down = true
	for _, mode := range []string{"--ping", "--selftest"} {
		if rc, out, _ := d.run(t, append(base, mode)...); rc != 3 || strings.TrimSpace(out) != `{"error":"unreachable"}` {
			t.Fatalf("%s down: rc=%d %s", mode, rc, out)
		}
	}
	d.fake.Down = false
	// Flag errors: exit 2 before any connection.
	posts := d.fake.Posts
	for _, bad := range [][]string{
		{"reports-pull", "--url", d.url, "--drop-key-file", d.keyFile},
		{"reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--ping", "--selftest"},
		{"reports-pull", "--url", d.url + "?x=1", "--drop-key-file", d.keyFile, "--ping"},
		{"reports-pull", "--url", d.url, "--drop-key-file", "/nonexistent", "--ping"},
		{"reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", t.TempDir(), "--max", "0"},
	} {
		if rc, _, _ := d.run(t, bad...); rc != 2 {
			t.Errorf("%v: rc=%d", bad[3:], rc)
		}
	}
	if d.fake.Posts != posts {
		t.Error("a flag error reached the inbox")
	}
}

func TestReportsPull_OutDirAndAck(t *testing.T) {
	d := newDropFixture(t)
	c := d.client(t)
	ctx := context.Background()
	slot, _ := reportdrop.NewSlot()
	ridA, _ := reportdrop.NewRID()
	ridB, _ := reportdrop.NewRID()
	want := map[string][]byte{}
	put := func(rid string, i, n int) {
		p := make([]byte, 100+i)
		_, _ = rand.Read(p)
		if w, err := c.Upload(ctx, slot, rid, i, n, p); w != "ok" {
			t.Fatalf("upload: %s %v", w, err)
		}
		want[rid+"/"+string(rune('0'+i))] = p
	}
	put(ridA, 1, 2)
	put(ridA, 2, 2)
	put(ridB, 1, 1)
	// A selftest's leftover under the reserved slot is not handed out.
	if w, _ := c.Upload(ctx, reportdrop.ReservedSlot, ridB, 1, 1, []byte("x")); w != "ok" {
		t.Fatal(w)
	}

	dir := filepath.Join(t.TempDir(), "parts")
	rc, out, errs := d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", dir)
	if rc != 0 {
		t.Fatalf("pull rc=%d %s", rc, errs)
	}
	var res struct {
		Parts []pulledPart `json:"parts"`
		More  bool         `json:"more"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Parts) != 3 || res.More {
		t.Fatalf("pull output %s", out)
	}
	ids := []string{}
	for _, p := range res.Parts {
		path := filepath.Join(dir, p.ID+".part")
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("part mode %v", fi.Mode())
		}
		if p.Slot != slot || !bytes.Equal(got, want[p.RID+"/"+string(rune('0'+p.I))]) || p.Size != len(got) {
			t.Errorf("part %+v does not match", p)
		}
		ids = append(ids, p.ID)
	}
	if strings.Contains(out, reportdrop.Token(d.key, slot)) {
		t.Fatal("pull printed a token")
	}

	// --skip-ids-file: parts already held are neither fetched nor
	// counted (Repair 1, T4).
	skipFile := filepath.Join(t.TempDir(), "skip.json")
	sb, _ := json.Marshal([]string{res.Parts[0].ID, res.Parts[1].ID})
	_ = os.WriteFile(skipFile, sb, 0o600)
	var skipped struct {
		Parts []pulledPart `json:"parts"`
		More  bool         `json:"more"`
	}
	rc, out, _ = d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", t.TempDir(), "--max", "1", "--skip-ids-file", skipFile)
	if err := json.Unmarshal([]byte(out), &skipped); rc != 0 || err != nil || len(skipped.Parts) != 1 || skipped.Parts[0].ID != res.Parts[2].ID {
		t.Fatalf("--skip-ids-file: rc=%d %s", rc, out)
	}
	_ = os.WriteFile(skipFile, []byte(`["../x"]`), 0o600)
	if rc, _, _ := d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", t.TempDir(), "--skip-ids-file", skipFile); rc != 2 {
		t.Fatalf("a bad skip id: rc=%d", rc)
	}

	// --max cuts the list and says there is more.
	rc, out, _ = d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", t.TempDir(), "--max", "2")
	_ = json.Unmarshal([]byte(out), &res)
	if rc != 0 || len(res.Parts) != 2 || !res.More {
		t.Fatalf("--max 2: rc=%d %s", rc, out)
	}

	// Ack (delete) what was opened.
	ackFile := filepath.Join(t.TempDir(), "ids.json")
	b, _ := json.Marshal(ids)
	_ = os.WriteFile(ackFile, b, 0o600)
	rc, out, _ = d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--ack-ids-file", ackFile)
	if rc != 0 || strings.TrimSpace(out) != `{"deleted":3}` || len(d.fake.Files(d.url)) != 1 {
		t.Fatalf("ack rc=%d %s left=%d", rc, out, len(d.fake.Files(d.url)))
	}
	_ = os.WriteFile(ackFile, []byte(`["../../etc/passwd"]`), 0o600)
	if rc, _, _ := d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--ack-ids-file", ackFile); rc != 2 {
		t.Fatalf("a path in the ack list: rc=%d", rc)
	}
}

func goldenDir() string {
	return filepath.Join("..", "..", "..", "bundle", "go", "fieldtestreport", "testdata")
}

// report-open opens L1's golden bundle and its armor; a v2 report opens
// exactly as before.
func TestReportOpen_FieldTestBundleAndArmor(t *testing.T) {
	key, err := os.ReadFile(filepath.Join(goldenDir(), "report-key.hex"))
	if err != nil {
		t.Fatal(err)
	}
	open := func(args ...string) (int, string, string) {
		var out, errb bytes.Buffer
		rc := runReportOpen(context.Background(), args, bytes.NewReader(key), &out, &errb)
		return rc, out.String(), errb.String()
	}
	for _, c := range []struct{ in, golden string }{{"full.sealed", "full.json"}, {"short.sealed", "short.json"}} {
		rc, out, errs := open("--in", filepath.Join(goldenDir(), c.in))
		if rc != 0 {
			t.Fatalf("%s: rc=%d %s", c.in, rc, errs)
		}
		b, err := fieldtestreport.Parse([]byte(out))
		if err != nil || b.Kind != fieldtestreport.Kind {
			t.Fatalf("%s: output is not a bundle: %v", c.in, err)
		}
		golden, _ := os.ReadFile(filepath.Join(goldenDir(), c.golden))
		gb, err := fieldtestreport.Parse(golden)
		if err != nil {
			t.Fatal(err)
		}
		x, _ := b.Marshal()
		y, _ := gb.Marshal()
		if !bytes.Equal(x, y) {
			t.Fatalf("%s: opened bundle differs from %s", c.in, c.golden)
		}
	}
	if rc, out, _ := open("--in", filepath.Join(goldenDir(), "full.sealed"), "--findings"); rc != 0 || !strings.HasPrefix(out, "bundle ") {
		t.Fatalf("--findings: rc=%d %q", rc, out)
	}

	// The armor, as a messenger pastes it: chunks in another order,
	// names and dates around them.
	armor, err := os.ReadFile(filepath.Join(goldenDir(), "short.armor.txt"))
	if err != nil {
		t.Fatal(err)
	}
	chunks := strings.Split(strings.TrimSpace(string(armor)), "\n\n")
	sort.Sort(sort.Reverse(sort.StringSlice(chunks)))
	pasted := "Maman, [13/12/2026 10:01]\n" + strings.Join(chunks, "\n\nMaman, [13/12/2026 10:02]\n") + "\n\nok?\n"
	in := filepath.Join(t.TempDir(), "pasted.txt")
	_ = os.WriteFile(in, []byte(pasted), 0o600)
	rc, out, errs := open("--in", in, "--armored")
	if rc != 0 {
		t.Fatalf("armored: rc=%d %s", rc, errs)
	}
	if b, err := fieldtestreport.Parse([]byte(out)); err != nil || !b.Short {
		t.Fatalf("armored output: %v", err)
	}
	if strings.Contains(errs, "more") {
		t.Fatalf("one report said more: %s", errs)
	}
	// Two complete reports: the first, and {"more":1} on stderr.
	shortSealed, _ := os.ReadFile(filepath.Join(goldenDir(), "short.sealed"))
	second, _, err := fieldtestreport.Armor(shortSealed) // a new rid: another report
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(in, []byte(string(armor)+"\n\n"+second), 0o600)
	if rc, _, errs := open("--in", in, "--armored"); rc != 0 || !strings.Contains(errs, `{"more":1}`) {
		t.Fatalf("two reports: rc=%d %s", rc, errs)
	}
	// A missing chunk opens nothing.
	_ = os.WriteFile(in, []byte(chunks[0]), 0o600)
	if rc, _, _ := open("--in", in, "--armored"); rc == 0 {
		t.Fatal("an incomplete armor opened")
	}
	// A sealed file is not armored text, nor the other way round.
	if rc, _, _ := open("--in", filepath.Join(goldenDir(), "full.sealed"), "--armored"); rc == 0 {
		t.Fatal("a sealed file opened as armor")
	}
	if rc, _, _ := open("--in", filepath.Join(goldenDir(), "short.armor.txt")); rc == 0 {
		t.Fatal("armored text opened as a sealed file")
	}
}

// The network test's v2 report, sealed to the field-test key, still
// opens as the v2 JSON it always printed.
func TestReportOpen_V2Unchanged(t *testing.T) {
	key, _ := os.ReadFile(filepath.Join(goldenDir(), "report-key.hex"))
	addr, _ := os.ReadFile(filepath.Join(goldenDir(), "report-address.txt"))
	sample, err := os.ReadFile(filepath.Join("..", "..", "..", "test-rigs", "field-probe", "sample-report-v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := fieldreport.Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := fieldreport.Seal(r, strings.TrimSpace(string(addr)))
	if err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(t.TempDir(), "net-abcdefgh.dat")
	_ = os.WriteFile(in, sealed, 0o600)
	var out, errb bytes.Buffer
	if rc := runReportOpen(context.Background(), []string{"--in", in}, bytes.NewReader(key), &out, &errb); rc != 0 {
		t.Fatalf("rc=%d %s", rc, errb.String())
	}
	var want bytes.Buffer
	enc := json.NewEncoder(&want)
	enc.SetIndent("", "  ")
	_ = enc.Encode(r)
	if out.String() != want.String() {
		t.Fatal("a v2 report no longer prints as before")
	}
}

// bind-and-sign --field-test-gate-file: every route carries the gate;
// every rule refuses with exit 2.
func TestBindAndSign_FieldTestGateFile(t *testing.T) {
	recPath, privPath, _, _ := mkBindFixture(t)
	addr, _ := os.ReadFile(filepath.Join(goldenDir(), "report-address.txt"))
	report := strings.TrimSpace(string(addr))
	now := time.Now().UTC().Truncate(time.Second)
	slots := func(n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			out = append(out, hex.EncodeToString(b))
		}
		return out
	}
	gate := func(m map[string]any) string {
		g := map[string]any{"until": now.AddDate(0, 0, 60).Format("2006-01-02"), "report_to": report,
			"drop_ref": bundle.FieldTestDropRef("https://script.google.com/macros/s/AKfycbTestInboxDeployment0123456789/exec"),
			"slots":    slots(16)}
		for k, v := range m {
			if v == nil {
				delete(g, k)
			} else {
				g[k] = v
			}
		}
		b, _ := json.Marshal(g)
		p := filepath.Join(t.TempDir(), "gate.json")
		_ = os.WriteFile(p, b, 0o600)
		return p
	}
	bind := func(extra ...string) (int, string, string, string) {
		out := filepath.Join(t.TempDir(), "rp.sbp")
		var stdout, stderr bytes.Buffer
		args := append([]string{"bind-and-sign", "--operator-record", recPath, "--priv-key", privPath,
			"--output", out, "--phase", testPhase, "--now-unix", strconv.FormatInt(now.Unix(), 10)}, extra...)
		rc := Run(args, &stdout, &stderr)
		return rc, out, stdout.String(), stderr.String()
	}
	rc, out, stdout, stderr := bind("--field-test-gate-file", gate(nil))
	if rc != 0 {
		t.Fatalf("rc=%d %s", rc, stderr)
	}
	if !strings.Contains(stdout, `"field_test_gate": true`) {
		t.Errorf("summary: %s", stdout)
	}
	sbp, _ := os.ReadFile(out)
	b, err := bundle.ParseSBP(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range b.Manifest.Routes {
		if _, err := bundle.FieldTestGateFromEngineConfig(bundle.EngineFamilyConfig(r.FamilySpecificConfig)); err != nil {
			t.Fatalf("route %s: %v", r.ID, err)
		}
	}
	if rc, _, stdout, _ := bind(); rc != 0 || !strings.Contains(stdout, `"field_test_gate": false`) {
		t.Fatalf("no gate: rc=%d %s", rc, stdout)
	}
	for name, p := range map[string]string{
		"61 days":       gate(map[string]any{"until": now.AddDate(0, 0, 61).Format("2006-01-02")}),
		"15 slots":      gate(map[string]any{"slots": slots(15)}),
		"17 slots":      gate(map[string]any{"slots": slots(17)}),
		"bad report_to": gate(map[string]any{"report_to": "daal1nope"}),
		"no drop_ref":   gate(map[string]any{"drop_ref": nil}),
		"extra member":  gate(map[string]any{"drop": "https://script.google.com/macros/s/AKfycbTestInboxDeployment0123456789/exec"}),
		"v 2":           gate(map[string]any{"v": 2}),
	} {
		if rc, _, _, stderr := bind("--field-test-gate-file", p); rc != 2 {
			t.Errorf("%s: rc=%d %s", name, rc, stderr)
		}
	}
	if rc, _, _, _ := bind("--field-test-gate-file", gate(map[string]any{"v": 1})); rc != 0 {
		t.Errorf("v 1: rc=%d", rc)
	}
	if rc, _, _, stderr := bind("--field-test-gate-file", gate(nil), "--report-to", report); rc != 2 {
		t.Errorf("with --report-to: rc=%d %s", rc, stderr)
	}
	dup := filepath.Join(t.TempDir(), "dup.json")
	raw, _ := os.ReadFile(gate(nil))
	_ = os.WriteFile(dup, append([]byte(`{"until":"2027-01-01",`), raw[1:]...), 0o600)
	if rc, _, _, _ := bind("--field-test-gate-file", dup); rc != 2 {
		t.Errorf("duplicate member: rc=%d", rc)
	}
}

func TestReportDropVerbs_AreDispatchedAndDocumented(t *testing.T) {
	for _, verb := range []string{"report-drop-keygen", "report-drop-script", "report-drop-slot", "reports-pull"} {
		var stdout, stderr bytes.Buffer
		if rc := Run([]string{verb}, &stdout, &stderr); rc != 2 {
			t.Errorf("%s with no flags gave rc=%d, want 2", verb, rc)
		}
		if !strings.Contains(usage(), verb) {
			t.Errorf("usage() does not document %s", verb)
		}
	}
}

// A pull that loses the line half way hands over what it has, and the next
// one goes on from there; only a pull that got nothing fails.
func TestReportsPull_KeepsWhatCameBeforeAFailure(t *testing.T) {
	d := newDropFixture(t)
	c := d.client(t)
	slot, _ := reportdrop.NewSlot()
	for range 4 {
		rid, _ := reportdrop.NewRID()
		if w, err := c.Upload(context.Background(), slot, rid, 1, 1, []byte("sealed")); w != "ok" {
			t.Fatalf("upload: %s %v", w, err)
		}
	}
	type result struct {
		Parts []pulledPart `json:"parts"`
		More  bool         `json:"more"`
	}
	dir := filepath.Join(t.TempDir(), "parts")
	d.fake.FailAfter = 3 // the list and two parts
	rc, out, errs := d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", dir)
	var first result
	if err := json.Unmarshal([]byte(out), &first); rc != 0 || err != nil || len(first.Parts) != 2 || !first.More {
		t.Fatalf("rc=%d out=%s err=%s", rc, out, errs)
	}
	if rc, out, _ = d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", dir); rc != 3 || !strings.Contains(out, "unreachable") {
		t.Fatalf("with no line at all: rc=%d out=%s", rc, out)
	}
	d.fake.FailAfter = 0
	skipFile := filepath.Join(t.TempDir(), "skip.json")
	sb, _ := json.Marshal([]string{first.Parts[0].ID, first.Parts[1].ID})
	_ = os.WriteFile(skipFile, sb, 0o600)
	rc, out, errs = d.run(t, "reports-pull", "--url", d.url, "--drop-key-file", d.keyFile, "--out-dir", dir, "--skip-ids-file", skipFile)
	var rest result
	if err := json.Unmarshal([]byte(out), &rest); rc != 0 || err != nil || len(rest.Parts) != 2 || rest.More {
		t.Fatalf("rc=%d out=%s err=%s", rc, out, errs)
	}
}
