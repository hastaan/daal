package cli

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"

	"daal/bundle-go/bundle"
	"daal/bundle-go/envelope"
)

// The tester member reaches a person's file through the creds JSON
// only, sealed with the rest; it is never printed; it needs a person's
// secret; the Everyone file refuses it; a reused input never carries
// one into another file.
func TestUsersPack_FieldTestMemberTravelsInTheCredsFileOnly(t *testing.T) {
	recPath, privPath, _, _ := mkBindFixture(t)
	body, _ := os.ReadFile(recPath)
	var rec map[string]any
	_ = json.Unmarshal(body, &rec)
	server, _ := rec["public_ip"].(string)

	dir := t.TempDir()
	sbp := filepath.Join(dir, "rp.sbp")
	var stdout, stderr bytes.Buffer
	if rc := Run([]string{"bind-and-sign", "--operator-record", recPath, "--priv-key", privPath,
		"--output", sbp, "--phase", testPhase}, &stdout, &stderr); rc != 0 {
		t.Fatalf("bind-and-sign rc=%d %s", rc, stderr.String())
	}
	today := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	old := packNow
	packNow = func() time.Time { return today }
	t.Cleanup(func() { packNow = old })

	addr, _ := os.ReadFile(filepath.Join(goldenDir(), "report-address.txt"))
	dropKey := bytes.Repeat([]byte{5}, 32)
	const slot = "AAECAwQFBgc"
	tok := bundle.FieldTestDropToken(dropKey, slot)
	const drop = "https://script.google.com/macros/s/AKfycbTestInboxDeployment0123456789/exec"
	member := func(until string) string {
		b, err := bundle.MarshalFieldTestMember(bundle.FieldTestMember{Until: until,
			ReportTo: strings.TrimSpace(string(addr)), Drop: drop, Slot: slot, Tok: tok})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	people := bundle.DeriveUpdateSecret([]byte("root"), "rp-x", bundle.AudiencePeople)
	everyone := bundle.DeriveUpdateSecret([]byte("root"), "rp-x", bundle.AudienceEveryone)
	creds := func(secret *[32]byte, audience string, ft string) string {
		c := map[string]any{
			"name": "r1", "vless_uuid": "11111111-2222-3333-4444-555555555555", "reality_short_id": "deadbeef",
			"hy2_password": "hy2secretpassword22ch", "reality_public_key": fixtureRealityPub,
			"tls_cert_sha256": fixtureTLSPin, "cover_sni": rec["cover_sni"],
		}
		if secret != nil {
			c["update_secret"] = base64.StdEncoding.EncodeToString(secret[:])
			c["update_audience"] = audience
		}
		if ft != "" {
			c["field_test"] = json.RawMessage(ft)
		}
		b, _ := json.Marshal(c)
		p := filepath.Join(t.TempDir(), "creds.json")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		rc := Run(args, &o, &e)
		if strings.Contains(o.String()+e.String(), tok) || strings.Contains(o.String()+e.String(), drop) {
			t.Fatalf("%s printed the token or the inbox address", args[0])
		}
		return rc, o.String(), e.String()
	}
	var xpriv [32]byte
	_, _ = rand.Read(xpriv[:])
	xpub, _ := curve25519.X25519(xpriv[:], curve25519.Basepoint)
	pubHex := hex.EncodeToString(xpub)
	sbpx := filepath.Join(dir, "p.sbpx")
	until := today.AddDate(0, 0, 60).Format("2006-01-02")

	rc, out, errs := run("users-pack-sbpx", "--in", sbp, "--recipient-pub-hex", pubHex,
		"--out", sbpx, "--creds-file", creds(&people, bundle.AudiencePeople, member(until)), "--server", server)
	if rc != 0 || !strings.Contains(out, `"field_test":true`) {
		t.Fatalf("users-pack-sbpx rc=%d %s %s", rc, out, errs)
	}
	sealed, _ := os.ReadFile(sbpx)
	if bytes.Contains(sealed, []byte(tok)) {
		t.Fatal("the token is readable outside the envelope")
	}
	inner, err := envelope.Decrypt(sealed, xpriv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := bundle.ReadFieldTestMember(inner)
	if err != nil || got.Tok != tok || got.Slot != slot || got.Until != until {
		t.Fatalf("inner member: %+v %v", got, err)
	}

	// Without a member: none, and stdout says so.
	rc, out, _ = run("users-pack-sbpx", "--in", sbp, "--recipient-pub-hex", pubHex,
		"--out", filepath.Join(dir, "plain.sbpx"), "--creds-file", creds(&people, bundle.AudiencePeople, ""), "--server", server)
	if rc != 0 || !strings.Contains(out, `"field_test":false`) {
		t.Fatalf("no member: rc=%d %s", rc, out)
	}

	// Refusals (exit 2): no person's secret, more than 60 days, malformed.
	for name, c := range map[string]string{
		"no secret":     creds(nil, "", member(until)),
		"everyone":      creds(&everyone, bundle.AudienceEveryone, member(until)),
		"61 days":       creds(&people, bundle.AudiencePeople, member(today.AddDate(0, 0, 61).Format("2006-01-02"))),
		"extra member":  creds(&people, bundle.AudiencePeople, strings.Replace(member(until), `{"v":1,`, `{"v":1,"x":1,`, 1)),
		"reserved slot": creds(&people, bundle.AudiencePeople, strings.Replace(member(until), slot, bundle.FieldTestReservedSlot, 1)),
	} {
		out := filepath.Join(dir, "x.sbpx")
		_ = os.Remove(out)
		if rc, _, errs := run("users-pack-sbpx", "--in", sbp, "--recipient-pub-hex", pubHex,
			"--out", out, "--creds-file", c, "--server", server); rc != 2 {
			t.Errorf("%s: rc=%d %s", name, rc, errs)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a refused file was written", name)
		}
	}

	// The Everyone file refuses a member, well formed or not.
	shared := filepath.Join(dir, "shared.sbp")
	for _, ft := range []string{member(until), `{"v":9}`} {
		if rc, _, errs := run("users-pack-sbp", "--in", sbp, "--out", shared,
			"--creds-file", creds(&everyone, bundle.AudienceEveryone, ft), "--server", server); rc != 2 ||
			!strings.Contains(errs, "Everyone") {
			t.Fatalf("Everyone file with a member: rc=%d %s", rc, errs)
		}
		if _, err := os.Stat(shared); err == nil {
			t.Fatal("the refused Everyone file was written")
		}
	}

	// An input that already carries a member (a tester's inner .sbp
	// reused): without --creds-file refused; with it, the member is
	// dropped (Everyone file and a person without one alike).
	raw, _ := os.ReadFile(sbp)
	withMember := filepath.Join(dir, "with.sbp")
	if err := os.WriteFile(withMember, addZipMember(t, raw, bundle.FieldTestMemberPath, []byte(member(until))), 0o600); err != nil {
		t.Fatal(err)
	}
	if rc, _, errs := run("users-pack-sbpx", "--in", withMember, "--recipient-pub-hex", pubHex,
		"--out", filepath.Join(dir, "legacy.sbpx")); rc != 2 || !strings.Contains(errs, "already carries a tester member") {
		t.Fatalf("an input with a member, no creds: rc=%d %s", rc, errs)
	}
	rc, _, errs = run("users-pack-sbp", "--in", withMember, "--out", shared,
		"--creds-file", creds(&everyone, bundle.AudienceEveryone, ""), "--server", server)
	if rc != 0 {
		t.Fatalf("Everyone file from a reused input: rc=%d %s", rc, errs)
	}
	sh, _ := os.ReadFile(shared)
	if archiveHasMember(sh, bundle.FieldTestMemberPath) {
		t.Fatal("a member rode into the Everyone file")
	}
	other := filepath.Join(dir, "other.sbpx")
	if rc, _, errs := run("users-pack-sbpx", "--in", withMember, "--recipient-pub-hex", pubHex,
		"--out", other, "--creds-file", creds(&people, bundle.AudiencePeople, ""), "--server", server); rc != 0 {
		t.Fatalf("person from a reused input: rc=%d %s", rc, errs)
	}
	os2, _ := os.ReadFile(other)
	in2, _ := envelope.Decrypt(os2, xpriv)
	if archiveHasMember(in2, bundle.FieldTestMemberPath) {
		t.Fatal("a member rode into another person's file")
	}
}
