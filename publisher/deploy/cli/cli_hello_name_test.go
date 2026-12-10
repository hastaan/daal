package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/mgmt"
)

// A bad --hello-name stops every verb that takes it before anything is
// read or written, with the stable code and without echoing the value.
func TestHelloName_BadValueExitsWithTheCode(t *testing.T) {
	verbs := [][]string{
		{"bind-and-sign"},
		{"users-pack-sbp"},
		{"users-pack-sbpx"},
		{"users-share-links"},
	}
	for _, v := range verbs {
		for _, bad := range []string{"1.2.3.4", "bad_name", "2001:db8::1", strings.Repeat("a", 30) + "." + strings.Repeat("b", 30) + ".com"} {
			var out, errb bytes.Buffer
			rc := Run(append(append([]string(nil), v...), "--hello-name", bad), &out, &errb)
			if rc != 2 || !strings.HasPrefix(errb.String(), "E_HELLO_NAME_INVALID:") {
				t.Errorf("%s --hello-name %q: rc=%d stderr=%q", v[0], bad, rc, errb.String())
			}
			if strings.Contains(errb.String(), bad) {
				t.Errorf("%s: the refused value is echoed", v[0])
			}
			if out.Len() != 0 {
				t.Errorf("%s: wrote to stdout on a refusal", v[0])
			}
		}
	}
}

// Signed with the switch on, minted by an old caller that passes no
// --hello-name: the per-person pack presents the site name, and it
// matches the signature. Then the switch off: the address again.
func TestHelloName_BindOnMintFollows(t *testing.T) {
	const site = "www.bluefield.com"
	barePath, privPath, server, cover := bareRecord(t)
	idPath := writeIdentity(t, mgmt.RelayIdentity{
		RealityPublicKey: fixtureRealityPub, TLSCertSHA256: fixtureTLSPin, CoverSNI: cover,
		SSMethod: "2022-blake3-aes-128-gcm", SSServerKeySHA256: fixtureSSDigest,
		PendingFamilies: []string{},
	})
	creds := map[string]any{
		"name": "r1", "vless_uuid": "11111111-2222-3333-4444-555555555555", "reality_short_id": "deadbeef",
		"hy2_password": "hy2secretpassword22ch", "reality_public_key": fixtureRealityPub,
		"tls_cert_sha256": fixtureTLSPin, "cover_sni": cover,
		"ss_method": "2022-blake3-aes-128-gcm", "ss_password": "AAECAwQFBgcICQoLDA0ODw==:EBESExQVFhcYGRobHB0eHw==",
	}
	cb, _ := json.Marshal(creds)
	credsPath := filepath.Join(t.TempDir(), "creds.json")
	if err := os.WriteFile(credsPath, cb, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		flag []string
		want string
	}{
		{[]string{"--hello-name", site}, site},
		{nil, server},
		{[]string{"--hello-name", ""}, server},
	} {
		out := filepath.Join(t.TempDir(), "rp.sbp")
		rc, _, stderr := bindWith(t, barePath, privPath, out, append([]string{"--relay-identity", idPath}, tc.flag...)...)
		if rc != 0 {
			t.Fatalf("bind %v: rc=%d stderr=%s", tc.flag, rc, stderr)
		}
		ep := endpointsOf(t, out)["hysteria2"]
		if ep == nil || ep.ServerName != tc.want || ep.Server != server {
			t.Fatalf("bind %v: hysteria2 endpoint %+v, want name %q", tc.flag, ep, tc.want)
		}
		if ep := endpointsOf(t, out)["vless-reality"]; ep == nil || ep.ServerName != cover {
			t.Fatalf("bind %v: REALITY must keep its cover host: %+v", tc.flag, ep)
		}

		// Minting follows the signed endpoint whatever --hello-name says
		// (R3B-3): no flag (an old caller), the same name, the other
		// state of the switch, or a name the pack was never signed for.
		// Each one writes a pack whose hysteria2 hello is the signed
		// value, and users-pack-sbp's own CheckOutbound pass accepts it.
		// Before, a flag that disagreed with the signature failed the
		// whole pack as stale and the publisher could hand out nothing.
		for _, mintFlag := range [][]string{nil, {"--hello-name", site}, {"--hello-name", ""}, {"--hello-name", "api.otherplace.net"}} {
			minted := filepath.Join(t.TempDir(), "r1.sbp")
			var stdout, errb bytes.Buffer
			if rc := Run(append([]string{"users-pack-sbp", "--in", out, "--out", minted,
				"--creds-file", credsPath, "--server", server}, mintFlag...), &stdout, &errb); rc != 0 {
				t.Fatalf("bind %v, mint %v: rc=%d stderr=%s", tc.flag, mintFlag, rc, errb.String())
			}
			if got := mintedHy2Name(t, minted); got != tc.want {
				t.Fatalf("bind %v, mint %v: hysteria2 presents %q, want the signed %q", tc.flag, mintFlag, got, tc.want)
			}
		}
	}
}

// mintedHy2Name reads the hysteria2 hello name of a minted pack, after
// checking that the route is there and verified.
func mintedHy2Name(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := bundle.ParseSBP(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range parsed.Manifest.Routes {
		if r.TransportFamily != "hysteria2" {
			continue
		}
		ep, err := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if err != nil || ep == nil {
			t.Fatalf("minted hysteria2 route has no signed endpoint: %v", err)
		}
		if err := bundle.CheckOutbound(r.TransportFamily, ep, parsed.Profiles[r.ConfigPath]); err != nil {
			t.Fatalf("minted hysteria2 outbound fails the signed endpoint: %v", err)
		}
		var ob struct {
			TLS struct {
				ServerName string `json:"server_name"`
			} `json:"tls"`
		}
		if err := json.Unmarshal(parsed.Profiles[r.ConfigPath], &ob); err != nil {
			t.Fatal(err)
		}
		return ob.TLS.ServerName
	}
	t.Fatal("minted pack has no hysteria2 route")
	return ""
}
