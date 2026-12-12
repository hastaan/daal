package cloudinit

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Test-fixture sentinels (NOT real cryptographic material).
// All four are visible-prefix placeholders so secret-scanners do
// not flag them. FRP-7 release pipeline never touches this file.
const (
	fixtureSSHKey      = "TEST-FIXTURE-NOT-A-REAL-KEY ssh-ed25519 PUB daal-deploy"
	fixtureHelperIP    = "1.2.3.4"
	fixtureHealthToken = "changeme-not-a-real-value-test-only"
	fixtureSingBox     = `{"log":{"level":"info"},"inbounds":[]}`
)

// fixedInput returns a fixed RenderInput for golden-byte tests.
// FRP-7's release pipeline updates the pinned-artefact placeholders;
// the rest of the template is locked at FRP-4a.
func fixedInput() RenderInput {
	return RenderInput{
		EphemeralSSHPublicKey: fixtureSSHKey,
		ProvisioningClientIP:  fixtureHelperIP,
		HealthToken:           fixtureHealthToken,
		SingBoxConfigJSON:     fixtureSingBox,
	}
}

func TestRender_DeterministicForFixedInput(t *testing.T) {
	a, err := Render(fixedInput())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(fixedInput())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("Render must be deterministic for fixed input; differ")
	}
}

func TestRender_RoundTripsThroughYAMLv3(t *testing.T) {
	body, err := Render(fixedInput())
	if err != nil {
		t.Fatal(err)
	}
	// The cloud-init document begins with #cloud-config and is
	// otherwise a YAML document. Parse the YAML body.
	var doc map[string]any
	// Strip the #cloud-config first-line comment for the parser.
	yamlBody := body
	if i := bytes.IndexByte(yamlBody, '\n'); i >= 0 && bytes.HasPrefix(yamlBody, []byte("#")) {
		yamlBody = yamlBody[i+1:]
	}
	if err := yaml.Unmarshal(yamlBody, &doc); err != nil {
		t.Fatalf("rendered YAML does not parse: %v\nbody:\n%s", err, body)
	}
	for _, key := range []string{
		"hostname", "packages", "users", "ssh_authorized_keys",
		"write_files", "runcmd", "final_message",
	} {
		if _, ok := doc[key]; !ok {
			t.Errorf("rendered YAML missing top-level key %q", key)
		}
	}
}

func TestRender_EmbedsHelperIPInUFWRules(t *testing.T) {
	body, _ := Render(fixedInput())
	src := string(body)
	for _, want := range []string{
		"ufw allow from 1.2.3.4 to any port 22 proto tcp",
		"ufw allow from 1.2.3.4 to any port 9876 proto tcp",
		"ufw --force delete allow from 1.2.3.4 to any port 22 proto tcp",
		"ufw --force delete allow from 1.2.3.4 to any port 9876 proto tcp",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rendered YAML missing rule %q", want)
		}
	}
}

func TestRender_EmbedsHealthToken(t *testing.T) {
	body, _ := Render(fixedInput())
	wantSubstring := []byte(fixtureHealthToken)
	if !bytes.Contains(body, wantSubstring) {
		t.Errorf("rendered YAML missing fixtureHealthToken; body:\n%s", body)
	}
}

func TestRender_EmbedsDaalUserPosture(t *testing.T) {
	body, _ := Render(fixedInput())
	src := string(body)
	for _, want := range []string{
		"name: daal",
		"sudo: false",
		"shell: /usr/sbin/nologin",
		"lock_passwd: true",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rendered YAML missing daal-user posture %q", want)
		}
	}
}

func TestRender_EmbedsSSHSelfDestructAndUFWClose(t *testing.T) {
	body, _ := Render(fixedInput())
	src := string(body)
	for _, want := range []string{
		"sleep 60",
		"rm -f /root/.ssh/authorized_keys",
		"systemctl disable --now ssh.service",
		"systemctl stop daal-health",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("rendered YAML missing self-destruct line %q", want)
		}
	}
}

func TestRender_RejectsMissingFields(t *testing.T) {
	cases := []struct {
		name string
		mut  func(in *RenderInput)
	}{
		{"no-ssh-key", func(in *RenderInput) { in.EphemeralSSHPublicKey = "" }},
		{"no-helper-ip", func(in *RenderInput) { in.ProvisioningClientIP = "" }},
		{"no-token", func(in *RenderInput) { in.HealthToken = "" }},
		{"no-singbox", func(in *RenderInput) { in.SingBoxConfigJSON = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := fixedInput()
			tc.mut(&in)
			if _, err := Render(in); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

// TestVerifierShim_LineCount pins the shim at <= 60 lines per phase
// doc invariant 19 (shim uses only base-image tools, kept minimal).
func TestVerifierShim_LineCount(t *testing.T) {
	n := VerifierShimLineCount()
	if n > 60 {
		t.Errorf("verifier shim too long: %d lines (≤60)", n)
	}
	if n < 20 {
		t.Errorf("verifier shim suspiciously short: %d lines", n)
	}
}

// TestVerifierShim_SHA256Pinned captures the shim's SHA-256 so
// FRP-7 / FRP-8 amendments are auditable. If the shim changes
// legitimately, update this constant in the same commit.
//
// 2026-11-18 (finding F-001): re-pinned. The shim downloaded each
// artefact to the default temp directory and rename(2)d it into the
// install directory, which is EXDEV when the two are different mounts
// (a tmpfs /tmp — systemd's default — or /usr/local on its own volume),
// and it swallowed that error, so a verified artefact was reported as
// "no mirror passed verification". It now stages beside the destination,
// fsyncs, and prints the per-mirror reason. The gate itself — SHA-256,
// then the Ed25519 signature via openssl, before anything is installed —
// is unchanged; shim_exec_test.go runs these exact bytes against a good,
// a missing and a wrongly-signed artefact.
func TestVerifierShim_SHA256Pinned(t *testing.T) {
	const want = "cfbb59086294fb5a806319436d8913878fe7e4705fa9e7e9194f91fc4b605949"
	got := sha256.Sum256(VerifierShimSource())
	gotHex := hex.EncodeToString(got[:])
	if gotHex != want {
		t.Errorf("verifier shim sha256 drift: got %s want %s", gotHex, want)
	}
}

// TestVerifierShim_UsesOnlyBaseImageTools enforces invariant 19
// by scanning the shim source for forbidden binary references.
func TestVerifierShim_UsesOnlyBaseImageTools(t *testing.T) {
	src := string(VerifierShimSource())
	allowed := []string{"bash", "python3", "openssl", "urllib", "hashlib", "subprocess", "tempfile"}
	forbidden := []string{"wget", "git", "go", "rustc", "cargo", "npm"}
	for _, w := range forbidden {
		if strings.Contains(src, w+" ") || strings.Contains(src, " "+w) {
			t.Errorf("shim uses forbidden tool %q (invariant 19)", w)
		}
	}
	have := 0
	for _, a := range allowed {
		if strings.Contains(src, a) {
			have++
		}
	}
	if have == 0 {
		t.Errorf("shim uses none of the allowed tools (something is very wrong)")
	}
}

// TestRender_GoldenSHA256 pins the rendered cloud-init bytes for
// the fixed input. FRP-8 amends this when adding cdn_fronted; the
// drift is then auditable in the diff.
func TestRender_GoldenSHA256(t *testing.T) {
	body, err := Render(fixedInput())
	if err != nil {
		t.Fatal(err)
	}
	got := sha256.Sum256(body)
	gotHex := hex.EncodeToString(got[:])
	// FRP-8: the conditional `{{ if .CDNEnabled }}` block introduces
	// a tiny whitespace pad even when disabled. Re-pinned post FRP-8.
	// FRP-14: re-pinned after shortening the data-plane cert validity
	// to 90 days (Cronet/naive rejects longer certs, ERR_CERT_VALIDITY_
	// TOO_LONG; see v2.yaml.tmpl).
	// Wave 3c (2026-08-18): re-pinned after the relay re-release that
	// ships /bind-address. Render embeds the artefact manifest, so every
	// pin bump in artifacts.go lands here — this drift is the release,
	// not a template edit.
	//
	// daal-relay-health moved too, with no source change, because Go was
	// stamping vcs.revision into every artefact: the commit changed, so
	// the bytes changed. That stamp also made the hash depend on whether
	// the working tree was dirty, which produced two different binaries
	// from identical source in one afternoon and a pin that could never
	// be stable (the commit carrying the pin necessarily differs from
	// the commit stamped into the binary it pins). tools/release builds
	// with -buildvcs=false now and refuses to ship a stamped artefact,
	// so this value should only ever move on a real source change.
	// Wave 5 (tuic): re-pinned after the box-side ufw data-plane rules
	// became a rendered list instead of a constant. The V1.5 template
	// had NO data-plane rules at all (naive/8444 and websocket-tls/8445
	// were opened only in the V2 template), so this render gains them —
	// which is the latent gap the shared source of truth closes, not a
	// cosmetic edit. The list comes from
	// relayports.FirewallPortsFor(<this relay's families>), so this
	// pin now moves whenever a served family's port set moves.
	// Wave 5 (shadowsocks-2022, anytls): re-pinned again as those
	// families joined relayports.ExtraFirewallPorts — 8446/tcp and
	// 8447/tcp are now baseline ufw rules on every relay, because the
	// box creates both inbounds for every recipient it provisions and a
	// served family behind a shut port is a route that mints and cannot
	// be dialled. This pin moves with the port set BY DESIGN: it is the
	// tripwire that makes "one more open port on the whole fleet" a
	// visible decision rather than a diff nobody reads.
	// 2026-08-18: re-pinned after 8446 (shadowsocks) and 8447 (anytls)
	// moved out of the fleet-wide baseline into ExtraFirewallPortsFor.
	// Both families are default_enabled:false in every shipped profile,
	// so keeping their ports baseline opened two constant, unadvertised
	// ports on every relay — a free fingerprint for a tool whose premise
	// is not looking like a proxy. The rendered ufw rules are part of
	// this golden, so the drift IS that change.
	// 2026-11-18: re-pinned for three changes that land together and
	// reach the box only with the next relay build (cloud-init has no
	// upgrade path, so every one of them needs a fresh provision):
	//   - F-001: the verifier shim's bytes (see its own pin above);
	//   - FAM-4 / backlog W5-1: `ufw allow 443/tcp` and `443/udp` are no
	//     longer literal lines. Every data-plane rule now comes from
	//     relayports.FirewallPortsFor(<this relay's families>), so a
	//     relay provisioned without vless-reality or hysteria2 does not
	//     open 443. For THIS fixed input (no declared family set, i.e.
	//     the four legacy tiers) the rules are the same four as before,
	//     in the same order; only the comment above them moved;
	//   - INT-O1: sing-box.service gained `ExecReload=/bin/kill -HUP
	//     $MAINPID`, so applying a config is an in-process reload.
	//   - 2026-11-19: the pin bump to relay-v1.5.1 (artefact URLs and
	//     hashes in the rendered user-data).
	// 2026-11-20: re-pinned for the hostname alone (review C1, prober's-eye
	// audit): `hostname: daal-relay` became `hostname: ubuntu`, with a
	// comment above it. No port, rule or unit moved. Fresh relays only.
	// 2026-11-21: the pin bump to relay-v1.6.0 (artefact URLs, and the
	// daal-relay-health / daal-relay-mgmt hashes and signatures, in the
	// rendered user-data). Nothing else: at HEAD before the bump the
	// old value still matched.
	// 2026-12-10: the pin bump to relay-v1.7.0 (artefact URLs, and the
	// daal-relay-health / daal-relay-mgmt hashes and signatures, in the
	// rendered user-data). Nothing else: at HEAD before the bump the old
	// value still matched.
	// 2026-12-10: a third download address per artefact, the stopgap
	// second host hastaan/assets (SecondHostIsGitHub, backlog
	// SECOND-HOST-GITHUB). Nothing else moved.
	// 2026-12-12: the pin bump to relay-v1.7.1 (artefact URLs, and the
	// daal-relay-health / daal-relay-mgmt hashes and signatures). The
	// time-sync wait of the same release was pinned by wave 7 before it.
	const want = "8dacf1c05e55578646b326d27c7e9107cfee8b9772e4d1125a989c9c9888f190"
	if gotHex != want {
		t.Errorf("rendered cloud-init drift: got %s want %s", gotHex, want)
	}
}

// TestPinnedArtefactManifest_Shape pins the V1.5 artefact set
// shape: 2 entries (sing-box + daal-relay-health), each with
// at least 2 mirrors, sha256+sig_hex non-empty (placeholders
// are non-empty strings at FRP-4a).
func TestPinnedArtefactManifest_Shape(t *testing.T) {
	if V15Artifacts.Version == "" {
		t.Errorf("V15Artifacts.Version empty")
	}
	if len(V15Artifacts.Artefacts) != 2 {
		t.Fatalf("V1.5 artefact count = %d; want 2", len(V15Artifacts.Artefacts))
	}
	wantNames := map[string]bool{"sing-box": false, "daal-relay-health": false}
	for _, a := range V15Artifacts.Artefacts {
		if a.Sha256 == "" || a.SigHex == "" {
			t.Errorf("artefact %s missing sha256/sig_hex", a.Name)
		}
		if len(a.Mirrors) < 2 {
			t.Errorf("artefact %s needs ≥2 mirrors; got %d", a.Name, len(a.Mirrors))
		}
		if _, ok := wantNames[a.InstallAs]; ok {
			wantNames[a.InstallAs] = true
		}
	}
	for n, ok := range wantNames {
		if !ok {
			t.Errorf("expected install_as %q in manifest", n)
		}
	}
}

func TestPinnedArtefactManifest_V2HasMgmt(t *testing.T) {
	if V2Artifacts.Version == "" {
		t.Errorf("V2Artifacts.Version empty")
	}
	if len(V2Artifacts.Artefacts) != 3 {
		t.Fatalf("V2 artefact count = %d; want 3", len(V2Artifacts.Artefacts))
	}
	wantNames := map[string]bool{
		"sing-box":          false,
		"daal-relay-health": false,
		"daal-relay-mgmt":   false,
	}
	for _, a := range V2Artifacts.Artefacts {
		if _, ok := wantNames[a.InstallAs]; ok {
			wantNames[a.InstallAs] = true
		}
	}
	for n, ok := range wantNames {
		if !ok {
			t.Errorf("expected install_as %q in V2 manifest", n)
		}
	}
}

func TestArtifacts_NoPlaceholders(t *testing.T) {
	manifest, err := canonicalManifestJSON(V2Artifacts)
	if err != nil {
		t.Fatal(err)
	}
	src := manifest + DaalReleasePubKeyPEM
	for _, bad := range []string{"FRP-4A-PLACEHOLDER", ".invalid"} {
		if strings.Contains(src, bad) {
			t.Fatalf("artifact metadata still contains %q", bad)
		}
	}
}

func TestArtifacts_FieldFormats(t *testing.T) {
	for _, m := range []ArtifactManifest{V15Artifacts, V2Artifacts} {
		for _, a := range m.Artefacts {
			if _, err := hex.DecodeString(a.Sha256); err != nil || len(a.Sha256) != 64 {
				t.Fatalf("%s sha256 invalid: len=%d err=%v", a.Name, len(a.Sha256), err)
			}
			if _, err := hex.DecodeString(a.SigHex); err != nil || len(a.SigHex) != 128 {
				t.Fatalf("%s sig_hex invalid: len=%d err=%v", a.Name, len(a.SigHex), err)
			}
			if len(a.Mirrors) < 2 {
				t.Fatalf("%s needs at least two mirrors", a.Name)
			}
			for _, mirror := range a.Mirrors {
				u, err := url.Parse(mirror)
				if err != nil || u.Scheme != "https" || u.Host == "" {
					t.Fatalf("%s mirror invalid: %q err=%v", a.Name, mirror, err)
				}
			}
		}
	}
}

func TestArtifacts_AllSigsVerifyAgainstPubkey(t *testing.T) {
	dir := os.Getenv("DAAL_ARTIFACT_TESTDATA_DIR")
	if dir == "" {
		dir = filepath.Clean("../../../dist-release/relay-v1.7.1")
	}
	if _, err := os.Stat(filepath.Join(dir, V2Artifacts.Artefacts[0].Name)); err != nil {
		// ./daal test sets DAAL_REQUIRE_RELAY_ARTIFACTS=1 in CI and whenever
		// dist-release is present. There a missing file fails: a quiet skip
		// would leave the signatures a relay checks at boot unchecked here.
		if os.Getenv("DAAL_REQUIRE_RELAY_ARTIFACTS") == "1" {
			t.Fatalf("release artifacts not staged under %s, and DAAL_REQUIRE_RELAY_ARTIFACTS=1 says this check must run", dir)
		}
		t.Skipf("release artifacts not staged under %s", dir)
	}
	block, _ := pem.Decode([]byte(DaalReleasePubKeyPEM))
	if block == nil {
		t.Fatal("release pubkey PEM did not decode")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pub, ok := key.(ed25519.PublicKey)
	if !ok {
		t.Fatalf("release pubkey type = %T, want ed25519.PublicKey", key)
	}
	for _, a := range V2Artifacts.Artefacts {
		body, err := os.ReadFile(filepath.Join(dir, a.Name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		if got := hex.EncodeToString(sum[:]); got != a.Sha256 {
			t.Fatalf("%s sha256 = %s, want %s", a.Name, got, a.Sha256)
		}
		sig, err := hex.DecodeString(a.SigHex)
		if err != nil {
			t.Fatal(err)
		}
		if !ed25519.Verify(pub, body, sig) {
			t.Fatalf("%s signature did not verify; pubkey fingerprint %s", a.Name, releasePubFingerprint(t, pub))
		}
	}
}

func releasePubFingerprint(t *testing.T, pub ed25519.PublicKey) string {
	t.Helper()
	sum := sha256.Sum256(pub)
	return base64.RawStdEncoding.EncodeToString(sum[:])
}

// FRP-10 commit 6: V2 cloud-init template tests.

func fixedInputV2() RenderInputV2 {
	return RenderInputV2{
		RenderInput:   fixedInput(),
		MgmtPubKeyHex: hex.EncodeToString(bytes.Repeat([]byte{0xAB}, 32)),
		MgmtPort:      42424,
	}
}

func TestRenderV2_DeterministicForFixedInput(t *testing.T) {
	a, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	b, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("RenderV2 not deterministic")
	}
}

func TestRenderV2_InstallsMgmtUnit(t *testing.T) {
	body, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{
		"daal-relay-mgmt.service",
		"systemctl enable --now daal-relay-mgmt",
		"/etc/daal/mgmt/pubkey",
		"/etc/daal/mgmt/port",
		"42424",
	}
	for _, w := range wants {
		if !bytes.Contains(body, []byte(w)) {
			t.Errorf("V2 template missing %q", w)
		}
	}
}

func TestRenderV2_RemovesDebugEndpoint(t *testing.T) {
	body, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"daal-provision-debug",
		"/run/daal-boot-debug.py",
		"boot-debug",
	} {
		if bytes.Contains(body, []byte(forbidden)) {
			t.Errorf("V2 template still contains debug endpoint marker %q", forbidden)
		}
	}
}

func TestRenderV2_FailFastProvisioningMarker(t *testing.T) {
	body, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"/var/log/daal-provision.fail",
		"artifact verification failed",
		"systemctl enable --now daal-relay-mgmt",
		"chown daal:daal /etc/daal-health/config.json",
	} {
		if !bytes.Contains(body, []byte(want)) {
			t.Errorf("V2 template missing fail-fast marker %q", want)
		}
	}
}

func TestRenderV2_NoBoxTokenInTemplate(t *testing.T) {
	// FRP-10 invariant 18 + supplement §10: no cloud-provider
	// token ever lands on the box. The cloud-init template must
	// not embed any cloud-provider API token (Hetzner / Vultr /
	// Stark / Cloudflare). The mgmt-plane pubkey is publisher-
	// issued, not a cloud-provider token.
	body, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{
		"HCLOUD_TOKEN",
		"VULTR_API_KEY",
		"STARK_API_KEY",
		"CLOUDFLARE_API_TOKEN",
		"CF_API_TOKEN",
	}
	for _, f := range forbidden {
		if bytes.Contains(body, []byte(f)) {
			t.Errorf("V2 template contains forbidden token marker %q (invariant 18)", f)
		}
	}
}

func TestRenderV2_MgmtPortFromInput(t *testing.T) {
	// Different ports must produce different outputs (no
	// hardcoded constant).
	in1 := fixedInputV2()
	in1.MgmtPort = 12345
	b1, err := RenderV2(in1)
	if err != nil {
		t.Fatal(err)
	}
	in2 := fixedInputV2()
	in2.MgmtPort = 54321
	b2, err := RenderV2(in2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(b1, b2) {
		t.Errorf("V2 template ignores MgmtPort (must vary by port)")
	}
	if !bytes.Contains(b1, []byte("12345")) {
		t.Errorf("port 12345 missing from output")
	}
	if !bytes.Contains(b2, []byte("54321")) {
		t.Errorf("port 54321 missing from output")
	}
}

func TestRenderV2_RejectsBadPort(t *testing.T) {
	for _, p := range []int{0, 1, 80, 443, 9999, 65001, 70000, -1} {
		in := fixedInputV2()
		in.MgmtPort = p
		if _, err := RenderV2(in); err == nil {
			t.Errorf("port %d must be rejected", p)
		}
	}
}

func TestRenderV2_RejectsMissingPubkey(t *testing.T) {
	in := fixedInputV2()
	in.MgmtPubKeyHex = ""
	if _, err := RenderV2(in); err == nil {
		t.Errorf("missing MgmtPubKeyHex must be rejected")
	}
}

func TestRenderV1vsV2Selection(t *testing.T) {
	// V1 output must NOT contain the V2 mgmt-plane unit.
	v1, err := Render(fixedInput())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(v1, []byte("daal-relay-mgmt.service")) {
		t.Errorf("V1 template contains V2 mgmt unit")
	}
	if bytes.Contains(v1, []byte("/etc/daal/mgmt/")) {
		t.Errorf("V1 template references V2 mgmt paths")
	}
	// V2 output MUST contain it.
	v2, err := RenderV2(fixedInputV2())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(v2, []byte("daal-relay-mgmt.service")) {
		t.Errorf("V2 template does not install mgmt unit")
	}
}

// silence unused-import warnings on environments that strip
// strings/sha256 if the V1 tests above are pruned.
var (
	_ = strings.TrimSpace
	_ = sha256.New
)

// yaml import is referenced by the V1 tests. Ensure it stays.
var _ = yaml.Unmarshal
