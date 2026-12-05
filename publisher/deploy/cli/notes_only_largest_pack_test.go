package cli

// The largest real pack must fit in a full note beside a 4096-byte
// document (specs/update-ladder-v2.md §6.8): 44 961 bytes. 4096 and not
// 2048, so a document with a sub-key certificate or a full mirror set
// still leaves room. Tested on what the binder really writes: every
// family the toolbox offers with the material each needs, a standby in
// both modes, the way in through Cloudflare, a Google mirror and a
// revocation list.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/publisher/deploy/cloudflare"
	"daal/publisher/deploy/freshness"
)

const largestPackLimit = 44961

func TestLargestRealPackFitsInANote(t *testing.T) {
	if got := freshness.NotePackMax(4096); got != largestPackLimit {
		t.Fatalf("NotePackMax(4096) = %d, want %d", got, largestPackLimit)
	}
	dir := t.TempDir()
	priv := vectorKey()
	pub := priv.Public().(ed25519.PublicKey)
	privPath := writeTemp(t, "priv", priv)
	pubPath := writeTemp(t, "pub", pub)

	families := "vless-reality,websocket-tls,naive,hysteria2,shadowsocks,anytls,tuic"
	recPath := filepath.Join(dir, "rec.json")
	if rc, _, se := runG(t, "provision", "--dry-run", "--pubkey-file", pubPath, "--region", "fsn1",
		"--toolbox-profile", "iran-default", "--families", families, "--helper-ip", "203.0.113.9", "-o", recPath); rc != 0 {
		t.Fatalf("provision: %s", se)
	}
	body, _ := os.ReadFile(recPath)
	var rec map[string]any
	if err := json.Unmarshal(body, &rec); err != nil {
		t.Fatal(err)
	}
	ip, _ := rec["public_ip"].(string)
	cover, _ := rec["cover_sni"].(string)
	certPEM, pin := vectorTLSCert(t, ip, cover)
	creds, _ := json.Marshal(map[string]any{
		"name": "r1", "vless_uuid": "11111111-2222-3333-4444-555555555555", "reality_short_id": "deadbeef",
		"reality_public_key": fixtureRealityPub, "hy2_password": "largest-hy2-password",
		"naive_password": "largest-naive-password", "ws_path": "/r1/cafebabe",
		"tls_cert_sha256": pin, "tls_cert_pem": certPEM, "cover_sni": cover, "mux_inbound": true,
		"tuic_uuid": "66666666-7777-8888-9999-000000000000", "tuic_password": "largest-tuic-password",
		"ss_password": base64.StdEncoding.EncodeToString(make([]byte, 32)) + ":" + base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"ss_method":   "2022-blake3-aes-256-gcm", "anytls_password": "largest-anytls-password",
	})
	credsPath := writeTemp(t, "creds.json", creds)

	front := cloudflare.FrontRecord{
		Hostname: "a-rather-long-door-name.example-zone-name.org", Zone: "example-zone-name.org", ZoneID: "z1",
		OriginPath: "/0123456789abcdef0123456789abcdef", FirewallID: "4711",
		OriginCAFingerprint: strings.Repeat("ab", 32), AOPEnabled: true,
		ECH: cloudflare.ECHPosture{ZoneSetting: "on", Published: true,
			ConfigListB64: echConfigList(71), PublicName: "cloudflare-ech.com"},
	}
	fb, _ := json.Marshal(front)
	frontPath := writeTemp(t, "front.json", fb)
	var roots []byte
	for i := 0; i < 3; i++ {
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(int64(i + 10)), Subject: pkix.Name{CommonName: "edge root"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
			IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
		roots = append(roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	rootsPath := writeTemp(t, "roots.pem", roots)

	largest, largestMode := 0, ""
	for _, mode := range []string{"sealed", "open"} {
		rec["standby"] = map[string]any{"floating_ip_id": "123456", "ip": "203.0.113.77", "mode": mode,
			"salt": base64.StdEncoding.EncodeToString([]byte("0123456789ab"))}
		b, _ := json.Marshal(rec)
		rp := writeTemp(t, "rec-"+mode+".json", b)
		out := filepath.Join(dir, "rp-"+mode+".sbp")
		rc, so, se := runG(t, "bind-and-sign", "--operator-record", rp, "--priv-key", privPath, "--output", out,
			"--endpoint-creds", credsPath, "--now-unix", "1796644800",
			"--publisher-name", "A Publisher Name Of Some Length",
			"--freshness-mirror", "appsscript="+testAppsScriptMirrorURL,
			"--revocation-url", "https://revocation.example-host-name.org/daal/revocations/list.json",
			"--revocation-pub-hex", hex.EncodeToString(pub),
			"--cdn-front", frontPath, "--cdn-edge-seeds", "104.16.0.0/13,104.24.0.0/14,172.64.0.0/13,2606:4700::/32",
			"--cdn-roots-file", rootsPath)
		if rc != 0 {
			t.Fatalf("bind-and-sign (%s standby): rc=%d %s %s", mode, rc, so, se)
		}
		var sum struct {
			Uncommitted []string `json:"uncommitted_families"`
		}
		if err := json.Unmarshal([]byte(so), &sum); err != nil {
			t.Fatalf("%s standby: bind summary does not parse: %v\n%s", mode, err, so)
		}
		if len(sum.Uncommitted) > 0 {
			t.Errorf("%s standby: families signed without an endpoint: %v", mode, sum.Uncommitted)
		}
		packBytes, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		// The size is only worth proving for the pack that really holds
		// every family: a bind that dropped one would measure smaller.
		pack, err := bundle.ParseSBP(bytes.NewReader(packBytes), int64(len(packBytes)))
		if err != nil {
			t.Fatalf("%s standby: pack does not parse: %v", mode, err)
		}
		signed := map[string]bool{}
		for _, r := range pack.Manifest.Routes {
			signed[r.TransportFamily] = true
		}
		for _, f := range strings.Split(families, ",") {
			if !signed[f] {
				t.Fatalf("%s standby: family %s is not in the pack (routes: %v)", mode, f, signed)
			}
		}
		t.Logf("largest real pack, %s standby: %d bytes (limit %d)", mode, len(packBytes), largestPackLimit)
		if len(packBytes) > largest {
			largest, largestMode = len(packBytes), mode
		}
	}
	if largest > largestPackLimit {
		t.Fatalf("the largest real pack is %d bytes (%s standby), over %d: it cannot ride in a note", largest, largestMode, largestPackLimit)
	}
}

// echConfigList is an ECHConfigList-shaped blob of n bytes: a two-byte
// length and the rest. Cloudflare's own is about 71 bytes.
func echConfigList(n int) string {
	b := make([]byte, n)
	b[0], b[1] = byte((n-2)>>8), byte(n-2)
	return base64.StdEncoding.EncodeToString(b)
}
