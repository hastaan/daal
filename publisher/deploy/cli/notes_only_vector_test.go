package cli

// The shared vector of specs/update-ladder-v2.md §6.8: one set of bytes
// the Go helper produces and the Go reader (core/refresh) and the Rust
// app (daal-wizard) both consume, so the three sides cannot drift.
//
//	go test ./deploy/cli -run TestNotesOnlyVector                 compare
//	DAAL_UPDATE_VECTORS=1 go test ./deploy/cli -run ...           write
//	DAAL_MAKE_VECTOR_INPUTS=1 DAAL_UPDATE_VECTORS=1 go test ...   make the
//	                     three committed input packs too, only where missing
//
// The three packs are inputs, made once and committed: they carry a
// TLS key pair made at that moment, so they cannot be made again byte
// for byte. Everything else is a pure function of them and is compared
// byte for byte on every run.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/freshness"
	"daal/publisher/deploy/freshness/backends/appsscript"
	"daal/publisher/deploy/freshness/backends/gittag"
)

const (
	vectorDir = "../freshness/testdata/notes-only-v1"

	vecPrevNow = int64(1796558400) // pack-prev.sbp, 2026-12-06T12:00:00Z
	vecNow     = int64(1796644800) // pack.sbp and the document, 2026-12-07T12:00:00Z, e = 2970
	vecEpoch   = uint64(2970)
	vecSlot    = "opgkzxkc3nb4tqx4" // name(gittag, 2970) with u (people) of §5
	vecMovedIP = "203.0.113.201"    // the address after the L3 move

	// u (people) of §5.
	vecUpdateSecretHex = "92b41abddf99cd530b5f2603f924f47059d1614d763b9aa012b71e39870ca072"

	// The app's placeholder slot (addon_notes.rs).
	vecAppSlot = "aaaaaaaaaaaaaaaa"

	vecTooBigBytes  = 47011
	vecTooBigSHA256 = "ea1bf9728412350a29e113f615697a2f5f0a647109cd23a3999398fcb896cac4"
)

// vectorKey is the Ed25519 key whose seed is the 32 bytes 00 01 … 1f.
// A published test value; it signs nothing real.
func vectorKey() ed25519.PrivateKey {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i)
	}
	return ed25519.NewKeyFromSeed(seed)
}

func vecPath(name string) string { return filepath.Join(vectorDir, name) }

func packIDAndSHA(t *testing.T, sbp []byte) (string, string) {
	t.Helper()
	b, err := bundle.ParseSBP(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		t.Fatalf("parse pack: %v", err)
	}
	if b.Manifest.RelayPack == nil {
		t.Fatal("pack has no relay pack member")
	}
	sum := sha256.Sum256(sbp)
	return b.Manifest.RelayPack.RelayPackID, hex.EncodeToString(sum[:])
}

// vecArgs is the argument list of §6.8, with {KEY}, {PACK} and {OUT}
// in place of the three paths.
func vecArgs(packID, packSHA, pubHex, prevID string) []string {
	return []string{"sign-freshness",
		"--relay-pack-id", packID,
		"--current-bundle-sha256", packSHA,
		"--publisher-pub-hex", pubHex,
		"--root-priv-file", "{KEY}",
		"--pack-file", "{PACK}",
		"--out-file", "{OUT}",
		"--sequence", strconv.FormatInt(vecNow, 10),
		"--min-sequence", "0",
		"--supersedes", prevID,
		"--ttl-hours", "360",
		"--now-unix", strconv.FormatInt(vecNow, 10),
	}
}

func fillArgs(args []string, key, pack, out string) []string {
	r := strings.NewReplacer("{KEY}", key, "{PACK}", pack, "{OUT}", out)
	got := make([]string, len(args))
	for i, a := range args {
		got[i] = r.Replace(a)
	}
	return got
}

func TestNotesOnlyVector(t *testing.T) {
	update := os.Getenv("DAAL_UPDATE_VECTORS") == "1"
	ensureVectorInputs(t)

	priv := vectorKey()
	pub := priv.Public().(ed25519.PublicKey)
	pubHex := hex.EncodeToString(pub)
	scratch := t.TempDir()
	keyPath := filepath.Join(scratch, "key")
	if err := os.WriteFile(keyPath, priv, 0o600); err != nil {
		t.Fatal(err)
	}

	prev, err := os.ReadFile(vecPath("pack-prev.sbp"))
	if err != nil {
		t.Fatal(err)
	}
	pack, err := os.ReadFile(vecPath("pack.sbp"))
	if err != nil {
		t.Fatal(err)
	}
	recipient, err := os.ReadFile(vecPath("recipient.sbp"))
	if err != nil {
		t.Fatal(err)
	}
	prevID, prevSHA := packIDAndSHA(t, prev)
	packID, packSHA := packIDAndSHA(t, pack)
	if prevID == packID {
		t.Fatal("the two packs have one id; the vector is an L3 move")
	}
	recSum := sha256.Sum256(recipient)

	// The document, through the command-line entry point.
	args := vecArgs(packID, packSHA, pubHex, prevID)
	outPath := filepath.Join(scratch, "document.json")
	packCopy := filepath.Join(scratch, "pack.sbp")
	if err := os.WriteFile(packCopy, pack, 0o600); err != nil {
		t.Fatal(err)
	}
	rc, stdout, stderr := runG(t, fillArgs(args, keyPath, packCopy, outPath)...)
	if rc != 0 {
		t.Fatalf("sign-freshness rc=%d stdout=%s stderr=%s", rc, stdout, stderr)
	}
	document, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	okJSON := strings.Replace(stdout, strconv.Quote(outPath), `"{OUT}"`, 1)
	if okJSON == stdout {
		t.Fatal("signed_doc_path is not in the answer")
	}

	// The same list with a pack of 47 011 zero bytes.
	zeros := make([]byte, vecTooBigBytes)
	if s := sha256.Sum256(zeros); hex.EncodeToString(s[:]) != vecTooBigSHA256 {
		t.Fatalf("zero file hash %x", s)
	}
	zeroPath := filepath.Join(scratch, "zeros")
	if err := os.WriteFile(zeroPath, zeros, 0o600); err != nil {
		t.Fatal(err)
	}
	bigArgs := fillArgs(args, keyPath, zeroPath, filepath.Join(scratch, "big.json"))
	bigArgs[4] = vecTooBigSHA256
	rc, tooBig, stderr := runG(t, bigArgs...)
	if rc != exitSignPackTooBig {
		t.Fatalf("too big: rc=%d %s %s", rc, tooBig, stderr)
	}
	if _, err := os.Stat(filepath.Join(scratch, "big.json")); err == nil {
		t.Fatal("pack_too_big wrote a document")
	}
	if want := `{"ok":false,"verb":"sign-freshness","code":"pack_too_big","pack_bytes":47011,"pack_max":47010}` + "\n"; tooBig != want {
		t.Fatalf("too-big answer\n got %q\nwant %q", tooBig, want)
	}

	// The containers and the sealed note.
	containerApp := []byte(`{"freshness":"` + base64.StdEncoding.EncodeToString(document) +
		`","kind":"daal-refresh-v2","pack":"` + base64.StdEncoding.EncodeToString(pack) +
		`","slot":"` + vecAppSlot + `"}`)
	var u [bundle.UpdateSecretLen]byte
	if _, err := hex.Decode(u[:], []byte(vecUpdateSecretHex)); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(vecNow, 0).UTC()
	if e := bundle.NoteEpochAt(gittag.Label, now); e != vecEpoch {
		t.Fatalf("epoch %d, want %d", e, vecEpoch)
	}
	slot, err := bundle.NoteName(u, gittag.Label, vecEpoch)
	if err != nil || slot != vecSlot {
		t.Fatalf("slot %q (%v), want %q", slot, err, vecSlot)
	}
	container, err := gittag.SlotContainer(containerApp, slot, "")
	if err != nil {
		t.Fatal(err)
	}
	note, err := gittag.NoteFile(gittag.PublishInput{
		Owner: "vector-owner", Repo: "notes",
		Secret:    bundle.UpdateSecret{Audience: bundle.AudiencePeople, Secret: u},
		Container: containerApp, Seq: 1, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	argsJSON, _ := json.MarshalIndent(args, "", " ")
	argsJSON = append(argsJSON, '\n')
	notAfter := now.Add(freshness.NoteTTL).Format(time.RFC3339)
	inputs := map[string]any{
		"about": "specs/update-ladder-v2.md §6.8. The publisher root key is the Ed25519 key whose seed is the 32 bytes 00 01 .. 1f; " +
			"the update secret is u (people) of §5. No private key is in this file.",
		"publisher_pub_hex": pubHex,
		"pack_prev":         map[string]any{"file": "pack-prev.sbp", "relay_pack_id": prevID, "sha256": prevSHA, "bytes": len(prev), "signed_at_unix": vecPrevNow},
		"pack":              map[string]any{"file": "pack.sbp", "relay_pack_id": packID, "sha256": packSHA, "bytes": len(pack), "signed_at_unix": vecNow, "public_ip": vecMovedIP},
		"recipient":         map[string]any{"file": "recipient.sbp", "of": "pack-prev.sbp", "sha256": hex.EncodeToString(recSum[:])},
		"update_secret_hex": vecUpdateSecretHex,
		"update_audience":   bundle.AudiencePeople,
		"sequence":          vecNow,
		"min_sequence":      0,
		"now_unix":          vecNow,
		"ttl_hours":         360,
		"last_modified":     now.Format(time.RFC3339),
		"not_after":         notAfter,
		"epoch":             vecEpoch,
		"slot":              vecSlot,
		"app_slot":          vecAppSlot,
		"too_big":           map[string]any{"pack": "47011 zero bytes", "sha256": vecTooBigSHA256, "pack_max": 47010},
	}
	inputsJSON, _ := json.MarshalIndent(inputs, "", "  ")
	inputsJSON = append(inputsJSON, '\n')

	produced := []struct {
		name string
		body []byte
	}{
		{"inputs.json", inputsJSON},
		{"sign-freshness.args.json", argsJSON},
		{"sign-freshness.ok.json", []byte(okJSON)},
		{"sign-freshness.too-big.json", []byte(tooBig)},
		{"document.json", document},
		{"container-app.json", containerApp},
		{"container.json", container},
		{"note.txt", note},
	}
	for _, f := range produced {
		if update {
			if err := os.WriteFile(vecPath(f.name), f.body, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(vecPath(f.name))
		if err != nil {
			t.Fatalf("%s: %v (DAAL_UPDATE_VECTORS=1 writes it)", f.name, err)
		}
		if !bytes.Equal(want, f.body) {
			t.Errorf("%s differs from the committed vector (%d bytes made, %d committed)", f.name, len(f.body), len(want))
		}
	}

	// What the bytes say.
	if len(document) != 2048 {
		t.Errorf("document is %d bytes, want 2048", len(document))
	}
	var ok signFreshnessOK
	if err := json.Unmarshal([]byte(okJSON), &ok); err != nil {
		t.Fatal(err)
	}
	if !ok.OK || !ok.NotesOnly || !ok.PackInline || ok.DocBytes != 2048 || ok.PackMax != 47010 ||
		ok.PackBytes != len(pack) || ok.NotAfter != "2026-12-22T12:00:00Z" || ok.Sequence != uint64(vecNow) || ok.SignedDocPath != "{OUT}" {
		t.Errorf("ok answer: %+v", ok)
	}
	doc, err := freshness.VerifyDocument(document, freshness.VerifyOpts{
		PublisherRootPub: pub, Now: now, ExpectRelayPackID: prevID,
	})
	if err != nil {
		t.Fatalf("VerifyDocument: %v", err)
	}
	if !doc.NotesOnly() || doc.CurrentBundleSHA256 != packSHA || doc.RelayPackID != packID || len(doc.Mirrors) != 0 {
		t.Errorf("document: %+v", doc)
	}
	if !bytes.Contains(document, []byte(`"current_signed_url":""`)) || !bytes.Contains(document, []byte(`"mirrors":[]`)) {
		t.Error("the document must carry current_signed_url \"\" and mirrors []")
	}
	if _, err := freshness.VerifyDocument(document, freshness.VerifyOpts{PublisherRootPub: pub, Now: now.Add(14 * 24 * time.Hour)}); err != nil {
		t.Errorf("14 days later: %v", err)
	}
	if _, err := freshness.VerifyDocument(document, freshness.VerifyOpts{PublisherRootPub: pub, Now: now.Add(15*24*time.Hour + 11*time.Minute)}); err == nil {
		t.Error("15 days and 11 minutes later it still verifies")
	}
	if len(container) > bundle.MaxFullNoteContainer || !bytes.HasPrefix(container, []byte(`{"kind":"daal-refresh-v2","slot":"`+vecSlot+`","freshness":"`)) {
		t.Errorf("container.json shape: %.80s", container)
	}
}

// A pack of 47 010 bytes fits beside a 2048-byte document; the life
// bounds of the two signing verbs.
func TestSignFreshness_Limits(t *testing.T) {
	priv := vectorKey()
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key")
	_ = os.WriteFile(keyPath, priv, 0o600)
	pack := func(n int) (string, string) {
		b := make([]byte, n)
		p := filepath.Join(dir, "p"+strconv.Itoa(n))
		_ = os.WriteFile(p, b, 0o600)
		s := sha256.Sum256(b)
		return p, hex.EncodeToString(s[:])
	}
	base := func(packPath, sha, out string, extra ...string) []string {
		return append([]string{"sign-freshness", "--relay-pack-id", "rp-limits", "--current-bundle-sha256", sha,
			"--publisher-pub-hex", pubHex, "--root-priv-file", keyPath, "--pack-file", packPath,
			"--out-file", out, "--sequence", "1796644800", "--min-sequence", "0", "--now-unix", "1796644800"}, extra...)
	}
	p, sha := pack(47010)
	out := filepath.Join(dir, "fits.json")
	rc, so, se := runG(t, base(p, sha, out)...)
	if rc != 0 || !strings.Contains(so, `"pack_inline":true`) || !strings.Contains(so, `"pack_max":47010`) {
		t.Fatalf("47010: rc=%d %s %s", rc, so, se)
	}
	// With an address, a pack that does not fit is still signed, not inline.
	p, sha = pack(47011)
	rc, so, _ = runG(t, base(p, sha, filepath.Join(dir, "addr.json"), "--current-signed-url", "https://p.example/pack.sbp")...)
	if rc != 0 || !strings.Contains(so, `"notes_only":false,"pack_inline":false`) {
		t.Fatalf("47011 with an address: rc=%d %s", rc, so)
	}

	p, sha = pack(100)
	for _, c := range []struct {
		ttl  string
		want int
	}{{"384", 0}, {"385", 2}, {"0", 2}, {"1", 0}} {
		rc, so, _ := runG(t, base(p, sha, filepath.Join(dir, "ttl"+c.ttl), "--ttl-hours", c.ttl)...)
		if rc != c.want {
			t.Errorf("--ttl-hours %s: rc=%d, want %d (%s)", c.ttl, rc, c.want, so)
		}
		if c.want == 2 && so != `{"ok":false,"verb":"sign-freshness","code":"bad_input"}`+"\n" {
			t.Errorf("--ttl-hours %s: %q", c.ttl, so)
		}
	}
	// The default life is 360 hours.
	rc, so, _ = runG(t, base(p, sha, filepath.Join(dir, "default.json"))...)
	if rc != 0 || !strings.Contains(so, `"not_after":"2026-12-22T12:00:00Z"`) {
		t.Fatalf("default life: %s", so)
	}

	// The other codes.
	_, otherSHA := pack(101)
	rc, so, _ = runG(t, base(p, otherSHA, filepath.Join(dir, "mm.json"))...)
	if rc != exitSignPackMismatch || so != `{"ok":false,"verb":"sign-freshness","code":"pack_mismatch"}`+"\n" {
		t.Errorf("mismatch: rc=%d %q", rc, so)
	}
	args := base(p, sha, filepath.Join(dir, "behind.json"))
	args[16] = "1796644800" // --min-sequence equal to --sequence
	rc, so, _ = runG(t, args...)
	if rc != exitSignSeqBehind || so != `{"ok":false,"verb":"sign-freshness","code":"seq_behind","min_sequence":1796644800}`+"\n" {
		t.Errorf("seq_behind: rc=%d %q", rc, so)
	}
	rc, so, _ = runG(t, base(filepath.Join(dir, "missing"), sha, filepath.Join(dir, "io.json"))...)
	if rc != exitSignIO || so != `{"ok":false,"verb":"sign-freshness","code":"io"}`+"\n" {
		t.Errorf("io: rc=%d %q", rc, so)
	}
	for name, extra := range map[string][]string{
		"one r2 mirror":   {"--mirror", "r2=https://r2.example/f.json"},
		"http address":    {"--current-signed-url", "http://p.example/pack.sbp"},
		"address no host": {"--current-signed-url", "https:///pack.sbp"},
		"unknown flag":    {"--upload", "yes"},
		"both keys":       {"--subkey-priv-file", keyPath, "--subkey-cert-file", keyPath},
	} {
		rc, so, se := runG(t, base(p, sha, filepath.Join(dir, "bad.json"), extra...)...)
		if rc != exitSignBadInput || !strings.Contains(so, `"code":"bad_input"`) {
			t.Errorf("%s: rc=%d %s %s", name, rc, so, se)
		}
		if strings.Contains(se, keyPath) || strings.Contains(so, keyPath) {
			t.Errorf("%s: a path was printed", name)
		}
	}
	// No sequence: bad_input.
	noSeq := base(p, sha, filepath.Join(dir, "noseq.json"))
	noSeq[14] = "0"
	if rc, _, _ := runG(t, noSeq...); rc != exitSignBadInput {
		t.Errorf("--sequence 0: rc=%d", rc)
	}
	// One Google mirror alone meets the floor.
	rc, so, se = runG(t, base(p, sha, filepath.Join(dir, "g.json"), "--mirror", "appsscript="+testAppsScriptMirrorURL)...)
	if rc != 0 {
		t.Errorf("one appsscript mirror: rc=%d %s %s", rc, so, se)
	}
}

// publish-freshness signs at most 96 hours: everything it signs goes
// to a mirror or to the Google channel (§6.3).
func TestPublishFreshness_TTLAtMost96(t *testing.T) {
	priv := vectorKey()
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	keyPath := writeTemp(t, "key", priv)
	for _, c := range []struct {
		ttl  string
		want int
	}{{"96", 0}, {"97", 2}, {"72", 0}, {"360", 2}} {
		out := filepath.Join(t.TempDir(), "doc.json")
		rc, _, se := runG(t, "publish-freshness", "--relay-pack-id", "rp-limits",
			"--current-bundle-sha256", strings.Repeat("ab", 32), "--current-signed-url", "https://p.example/pack.sbp",
			"--publisher-pub-hex", pubHex, "--root-priv-file", keyPath, "--now-unix", "1796644800",
			"--ttl-hours", c.ttl, "--out-file", out)
		if rc != c.want {
			t.Errorf("--ttl-hours %s: rc=%d, want %d (%s)", c.ttl, rc, c.want, se)
		}
		if _, err := os.Stat(out); (err == nil) != (c.want == 0) {
			t.Errorf("--ttl-hours %s: document written = %v", c.ttl, err == nil)
		}
	}
}

// ensureVectorInputs makes the three committed input packs when they
// are missing and DAAL_MAKE_VECTOR_INPUTS=1, the way
// core/abi/testdata/mint-freshness-fixtures.sh makes its packs: a
// dry-run record, a self-made TLS certificate, one made-up set of
// credentials, and an L3 move that changes only the address.
func ensureVectorInputs(t *testing.T) {
	t.Helper()
	missing := false
	for _, n := range []string{"pack-prev.sbp", "pack.sbp", "recipient.sbp"} {
		if _, err := os.Stat(vecPath(n)); err != nil {
			missing = true
		}
	}
	if !missing {
		return
	}
	if os.Getenv("DAAL_MAKE_VECTOR_INPUTS") != "1" {
		t.Fatalf("the vector's input packs are missing from %s; DAAL_MAKE_VECTOR_INPUTS=1 DAAL_UPDATE_VECTORS=1 makes them", vectorDir)
	}
	if err := os.MkdirAll(vectorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	priv := vectorKey()
	privPath := filepath.Join(dir, "priv")
	pubPath := filepath.Join(dir, "pub")
	_ = os.WriteFile(privPath, priv, 0o600)
	_ = os.WriteFile(pubPath, priv.Public().(ed25519.PublicKey), 0o600)

	recPath := filepath.Join(dir, "rec.json")
	if rc, _, se := runG(t, "provision", "--dry-run", "--pubkey-file", pubPath, "--region", "fsn1",
		"--toolbox-profile", "iran-default", "--helper-ip", "203.0.113.9", "-o", recPath); rc != 0 {
		t.Fatalf("provision: %s", se)
	}
	var rec map[string]any
	body, _ := os.ReadFile(recPath)
	if err := json.Unmarshal(body, &rec); err != nil {
		t.Fatal(err)
	}
	ip, _ := rec["public_ip"].(string)
	cover, _ := rec["cover_sni"].(string)
	certPEM, pin := vectorTLSCert(t, ip, cover)
	creds, _ := json.Marshal(map[string]any{
		"name": "r1", "vless_uuid": "11111111-2222-3333-4444-555555555555", "reality_short_id": "deadbeef",
		"reality_public_key": fixtureRealityPub, "hy2_password": "vector-hy2-password",
		"naive_password": "vector-naive-password", "ws_path": "/r1/cafebabe",
		"tls_cert_sha256": pin, "tls_cert_pem": certPEM, "cover_sni": cover,
	})
	credsPath := filepath.Join(dir, "creds.json")
	_ = os.WriteFile(credsPath, creds, 0o600)

	sign := func(record, out string, now int64) {
		rc, so, se := runG(t, "bind-and-sign", "--operator-record", record, "--priv-key", privPath, "--output", out,
			"--endpoint-creds", credsPath, "--expiry-days", "3650", "--now-unix", strconv.FormatInt(now, 10))
		if rc != 0 {
			t.Fatalf("bind-and-sign: rc=%d %s %s", rc, so, se)
		}
		if strings.Contains(so, `"freshness_mirrors":1`) || strings.Contains(so, `"freshness_mirrors":2`) {
			t.Fatal("the vector pack must name no mirror")
		}
	}
	sign(recPath, vecPath("pack-prev.sbp"), vecPrevNow)
	if rc, _, se := runG(t, "users-pack-sbp", "--in", vecPath("pack-prev.sbp"), "--out", vecPath("recipient.sbp"),
		"--creds-file", credsPath, "--server", ip); rc != 0 {
		t.Fatalf("users-pack-sbp: %s", se)
	}
	// The L3 move: only public_ip and the candidates' public_ip:* tags.
	rec["public_ip"] = vecMovedIP
	if cs, ok := rec["candidates"].([]any); ok {
		for _, c := range cs {
			cm := c.(map[string]any)
			tags, _ := cm["public_risk_tags"].([]any)
			for i, tag := range tags {
				if s, _ := tag.(string); strings.HasPrefix(s, "public_ip:") {
					tags[i] = "public_ip:" + vecMovedIP
				}
			}
		}
	}
	moved, _ := json.Marshal(rec)
	movedPath := filepath.Join(dir, "rec-moved.json")
	_ = os.WriteFile(movedPath, moved, 0o600)
	sign(movedPath, vecPath("pack.sbp"), vecNow)
	t.Logf("made the vector's input packs in %s", vectorDir)
}

// vectorTLSCert is the relay's data-plane certificate as cloud-init
// mints it: the first-boot address and one stable DNS name, ten years.
func vectorTLSCert(t *testing.T, ip, cover string) (string, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "daal-relay"},
		NotBefore: time.Unix(vecPrevNow, 0).Add(-24 * time.Hour), NotAfter: time.Unix(vecPrevNow, 0).Add(3650 * 24 * time.Hour),
		IPAddresses: []net.IP{net.ParseIP(ip)}, DNSNames: []string{cover},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), base64.StdEncoding.EncodeToString(sum[:])
}

const testAppsScriptMirrorURL = "https://script.google.com/macros/s/AKfycbx0123456789abcdefghij/exec?s=AAAAAAAAAAA&k=AAAAAAAAAAAAAAAAAAAAAA"

// §6.7: one appsscript mirror alone binds; one r2 mirror alone is refused.
func TestBindAndSign_MirrorFloor(t *testing.T) {
	recPath, privPath, _, _ := mkBindFixture(t)
	out := filepath.Join(t.TempDir(), "rp.sbp")
	rc, so, se := runG(t, "bind-and-sign", "--operator-record", recPath, "--priv-key", privPath, "--output", out,
		"--phase", testPhase, "--freshness-mirror", "appsscript="+testAppsScriptMirrorURL)
	if rc != 0 || !strings.Contains(so, `"freshness_mirrors": 1`) {
		t.Fatalf("one appsscript mirror: rc=%d %s %s", rc, so, se)
	}
	body, _ := os.ReadFile(out)
	if !bytes.Contains(body, []byte("script.google.com")) {
		t.Fatal("the Google mirror is not in the pack")
	}
	out2 := filepath.Join(t.TempDir(), "rp2.sbp")
	rc, _, se = runG(t, "bind-and-sign", "--operator-record", recPath, "--priv-key", privPath, "--output", out2,
		"--phase", testPhase, "--freshness-mirror", "r2=https://r2.example.com/f.json")
	if rc == 0 {
		t.Fatal("one r2 mirror alone was bound")
	}
	if _, err := os.Stat(out2); err == nil {
		t.Fatal("a refused pack was written")
	}
	_ = se
}

// §6.6: publish-freshness without --current-signed-url only when the
// Google channel is the one target and the pack goes with it.
func TestPublishFreshness_NotesOnlyGoogleChannel(t *testing.T) {
	f := withFakeGoogle(t)
	keyPath, key := gKeyFile(t)
	code, _, _ := appsscript.Script(key)
	shown, _ := f.DeployByHand(code)
	base, _ := appsscript.NormalizeExecURL(shown)
	url, _ := appsscript.SlotURL(base, key, "AAAAAAAAAAA")
	depID, _ := appsscript.ValidateBaseURL(base)

	priv := vectorKey()
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	rootPath := writeTemp(t, "root.key", priv)
	argv := func(packPath, sha, out string, extra ...string) []string {
		return append([]string{"publish-freshness", "--relay-pack-id", "rp-google-only",
			"--current-bundle-sha256", sha, "--publisher-pub-hex", pubHex, "--root-priv-file", rootPath,
			"--mirror", "appsscript=" + url, "--now-unix", "1796644800", "--out-file", out}, extra...)
	}
	mkPack := func(n int) (string, string) {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i)
		}
		s := sha256.Sum256(b)
		return writeTemp(t, "pack"+strconv.Itoa(n), b), hex.EncodeToString(s[:])
	}

	// A pack that fits: the container carries it, the document has no address.
	packPath, sha := mkPack(5000)
	out := filepath.Join(t.TempDir(), "doc.json")
	rc, so, se := runG(t, argv(packPath, sha, out, "--appsscript-url", url, "--appsscript-write-key-file", keyPath,
		"--appsscript-pack-file", packPath)...)
	if rc != 0 {
		t.Fatalf("google only: rc=%d %s %s", rc, so, se)
	}
	doc, _ := os.ReadFile(out)
	if !bytes.Contains(doc, []byte(`"current_signed_url":""`)) {
		t.Fatal("the document names an address")
	}
	_, blob, ok := f.Stored(depID, "AAAAAAAAAAA")
	if !ok {
		t.Fatal("nothing reached the script")
	}
	parts, err := appsscript.Parse([]byte(blob))
	if err != nil || len(parts.Pack) != 5000 || !bytes.Equal(parts.Freshness, doc) {
		t.Fatalf("stored container: %v", err)
	}

	// A pack that does not fit: exit 3, the one line, no upload, no file.
	f.ResetObservations()
	before, _, _ := f.Stored(depID, "AAAAAAAAAAA")
	bigPath, bigSHA := mkPack(appsscript.MaxPack + 1)
	out = filepath.Join(t.TempDir(), "big.json")
	rc, _, se = runG(t, argv(bigPath, bigSHA, out, "--sequence", "1796644801", "--appsscript-url", url,
		"--appsscript-write-key-file", keyPath, "--appsscript-pack-file", bigPath)...)
	if rc != 3 {
		t.Fatalf("too big: rc=%d %s", rc, se)
	}
	if !strings.Contains(se, "publish-freshness: pack_too_big pack_bytes=49153 pack_max=") {
		t.Fatalf("stderr: %s", se)
	}
	if after, _, _ := f.Stored(depID, "AAAAAAAAAAA"); after != before {
		t.Fatal("an update was sent for a pack that does not fit")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a document was written for a refused call")
	}

	// Without the pack file, or with another target: the address stays required.
	for name, extra := range map[string][]string{
		"no pack file": {"--appsscript-url", url, "--appsscript-write-key-file", keyPath},
		"r2 beside google": {"--appsscript-url", url, "--appsscript-write-key-file", keyPath, "--appsscript-pack-file", packPath,
			"--r2-account", "a", "--r2-bucket", "b", "--r2-object-key", "k", "--r2-public-url", "https://r2.example/f.json",
			"--r2-access-key-id", "id", "--r2-secret-file", keyPath},
		"no upload at all": {},
	} {
		rc, _, se := runG(t, argv(packPath, sha, filepath.Join(t.TempDir(), "x.json"), extra...)...)
		if rc != 2 || !strings.Contains(se, "--current-signed-url") {
			t.Errorf("%s: rc=%d %s", name, rc, se)
		}
	}
}
