package importer_test

// The hello switch (NAME-HELLO, specs/relay-v1.7.0.md §5), fed to the
// rules phones in the field already run (internal/oldrules, frozen at
// 079ef96) and to today's.
//
// The switch is the value of a member old phones already read: the
// signed endpoint's server_name for websocket-tls, hysteria2, anytls and
// tuic. On, it is the relay's site name; off, the relay's address (which
// uTLS and Go send as no name at all). These tests prove an old phone
// imports a pack in either form, follows the publisher from one form to
// the other and back through the freshness path, keeps the name across
// an address move, and that naive, which is not switched, verifies the
// site name on a relay whose certificate names only it.

import (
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
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/importer"
	"daal/bundle-go/importer/internal/oldrules"
)

const (
	helloSite    = "www.bluefield.com"
	helloAddr    = "5.75.0.1"
	helloMovedTo = "198.51.100.200"
	helloStandby = "203.0.113.20"
)

var helloPin = func() string {
	s := sha256.Sum256([]byte("hello-switch test key"))
	return base64.StdEncoding.EncodeToString(s[:])
}()

type helloFamily struct {
	family string
	port   int
	spec   int
}

var helloFamilies = []helloFamily{
	{"websocket-tls", 8445, 3},
	{"hysteria2", 443, 3},
	{"tuic", 8443, 3},
	{"anytls", 8447, bundle.SpecVersionAnyTLS},
}

// helloOutbound is the outbound the publisher's minter writes for the
// family (publisher/deploy/relaypack client_outbound.go), with name as
// tls.server_name.
func helloOutbound(family string, port int, server, name string) []byte {
	tls := map[string]any{"enabled": true, "server_name": name, "certificate_public_key_sha256": helloPin}
	ob := map[string]any{"tag": "active", "server": server, "server_port": port}
	switch family {
	case "websocket-tls":
		ob["type"] = "vless"
		ob["uuid"] = "11111111-2222-3333-4444-555555555555"
		ob["transport"] = map[string]any{"type": "ws", "path": "/r1/abcdef"}
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": "chrome"}
	case "hysteria2":
		ob["type"] = "hysteria2"
		ob["password"] = "hy2-secret"
	case "tuic":
		ob["type"] = "tuic"
		ob["uuid"] = "11111111-2222-3333-4444-555555555555"
		ob["password"] = "tuic-secret"
		ob["congestion_control"] = "bbr"
		tls["alpn"] = []string{"h3"}
	case "anytls":
		ob["type"] = "anytls"
		ob["password"] = "anytls-secret"
		ob["min_idle_session"] = 1
		tls["utls"] = map[string]any{"enabled": true, "fingerprint": "chrome"}
	}
	ob["tls"] = tls
	b, _ := json.Marshal(ob)
	return b
}

func helloEndpoint(f helloFamily, server, name string) bundle.Endpoint {
	return bundle.Endpoint{V: bundle.EndpointVersion, Server: server, Port: f.port, TLSSPKISHA256: helloPin, ServerName: name}
}

// helloPack signs a RelayPack of one relay with two routes of family f.
func helloPack(t *testing.T, pub ed25519.PublicKey, priv ed25519.PrivateKey, f helloFamily, server, name string, created time.Time) []byte {
	t.Helper()
	m := bundle.Manifest{
		SpecVersion: f.spec,
		Publisher: bundle.PublisherInfo{
			Name: "Hello Test", KeyFingerprintHex: bundle.PublisherFingerprint(pub).Hex,
			KeyCreatedAt: created.Format(time.RFC3339), TrustClass: "unknown",
		},
		Bundle: bundle.BundleInfo{
			ID: "bundle-hello", Type: "provider", CreatedAt: created.Format(time.RFC3339),
			ExpiresAt: created.Add(48 * time.Hour).Format(time.RFC3339), SupersedesKeys: []string{},
		},
		RelayPack: &bundle.RelayPack{RelayPackID: "rp-hello-001"},
	}
	direct := bundle.RelayPackEntry{
		ExposureMode: "direct_vps", FamilyClass: "vps-native", ProbingRiskClass: "low",
		PublicRiskTags: []string{"public_ip:" + helloAddr}, OriginRiskTags: []string{},
	}
	profiles := map[string][]byte{}
	for _, id := range []string{"rA", "rB"} {
		raw, _ := json.Marshal(map[string]any{"_relaypack": direct, bundle.EndpointKey: helloEndpoint(f, server, name)})
		m.Routes = append(m.Routes, bundle.RouteManifestEntry{
			ID: id, ScarcityClass: "normal", TransportFamily: f.family,
			ConfigPath: "profiles/" + id + ".json", ValidUntil: created.Add(48 * time.Hour).Format(time.RFC3339),
			FamilySpecificConfig: raw,
		})
		profiles["profiles/"+id+".json"] = helloOutbound(f.family, f.port, server, name)
	}
	m.RelayPack.SharedRiskGraph = []bundle.SharedRiskEdge{{Tag: "public_ip:" + helloAddr, Members: []string{"rA", "rB"}}}
	body, err := bundle.BuildSignedBundle(m, profiles, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

type helloOutboundView struct {
	Server string `json:"server"`
	TLS    struct {
		ServerName string `json:"server_name"`
	} `json:"tls"`
}

func viewOf(t *testing.T, profile []byte) helloOutboundView {
	t.Helper()
	var v helloOutboundView
	if err := json.Unmarshal(profile, &v); err != nil {
		t.Fatalf("stored profile is not an outbound: %v", err)
	}
	return v
}

// The old build: import with the name, follow the switch off and on
// through the freshness path, then an address move with the name on.
func TestOldBuild_FollowsTheHelloSwitch(t *testing.T) {
	for _, f := range helloFamilies {
		t.Run(f.family, func(t *testing.T) {
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			fp := bundle.PublisherFingerprint(pub).Hex
			base := time.Now().UTC().Add(-4 * time.Hour)

			dev := &oldDevice{routes: map[string]oldrules.DeviceRoute{}}
			on := helloPack(t, pub, priv, f, helloAddr, helloSite, base)
			_, out := oldImport(t, on, dev, false)
			if out.Refused || len(out.Stored) != 2 {
				t.Fatalf("old rules on a hello-on pack: %s %v %+v", out.Reason, out.Err, out)
			}
			keep := func(out oldrules.Outcome, signed time.Time) {
				for _, r := range out.Stored {
					dev.routes[r.RouteID] = oldrules.DeviceRoute{
						PublisherFingerprint: fp, RelayPackID: "rp-hello-001", TransportFamily: r.Family,
						Profile: r.Profile, Endpoint: r.Endpoint, SignedAt: signed.Format(time.RFC3339),
					}
				}
			}
			for _, r := range out.Stored {
				if v := viewOf(t, r.Profile); v.TLS.ServerName != helloSite || v.Server != helloAddr {
					t.Fatalf("%s stored %+v, want the site name at %s", r.RouteID, v, helloAddr)
				}
			}
			keep(out, base)

			steps := []struct {
				what         string
				server, name string
			}{
				{"switch off", helloAddr, helloAddr},
				{"switch on again", helloAddr, helloSite},
				{"address move with the name on", helloMovedTo, helloSite},
			}
			for i, s := range steps {
				signed := base.Add(time.Duration(i+1) * 30 * time.Minute)
				next := helloPack(t, pub, priv, f, s.server, s.name, signed)
				_, out := oldImport(t, skeletonOf(t, next, nil), dev, true)
				if out.Refused || out.Merged != 2 {
					t.Fatalf("%s: the old freshness merge did not take it: %s %v %+v", s.what, out.Reason, out.Err, out)
				}
				for _, r := range out.Stored {
					v := viewOf(t, r.Profile)
					if v.TLS.ServerName != s.name || v.Server != s.server {
						t.Fatalf("%s: %s holds %+v, want name %q at %s", s.what, r.RouteID, v, s.name, s.server)
					}
				}
				keep(out, signed)
			}
		})
	}
}

// Today's build, the same sequence.
func TestThisBuild_FollowsTheHelloSwitch(t *testing.T) {
	for _, f := range helloFamilies {
		t.Run(f.family, func(t *testing.T) {
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			base := time.Now().UTC().Add(-4 * time.Hour)
			st := newDeviceState()
			mustImport(t, st, helloPack(t, pub, priv, f, helloAddr, helloSite, base))
			for _, r := range st.saved[len(st.saved)-1] {
				if v := viewOf(t, r.Profile); v.TLS.ServerName != helloSite {
					t.Fatalf("%s stored %+v", r.RouteID, v)
				}
			}
			steps := []struct{ server, name string }{
				{helloAddr, helloAddr}, {helloAddr, helloSite}, {helloMovedTo, helloSite},
			}
			for i, s := range steps {
				next := skeletonOf(t, helloPack(t, pub, priv, f, s.server, s.name, base.Add(time.Duration(i+1)*30*time.Minute)), nil)
				sum := sha256.Sum256(next)
				v, err := importer.ApplyVerifiedRefresh(next, hex.EncodeToString(sum[:]), []string{"rp-hello-001"}, st, wordlists(), time.Now().UTC())
				if err != nil || v.Kind != importer.VerdictImported || v.Merged != 2 {
					t.Fatalf("step %d: %+v %v", i, v, err)
				}
				ep := helloEndpoint(f, s.server, s.name)
				for _, r := range st.saved[len(st.saved)-1] {
					if err := bundle.CheckOutbound(f.family, &ep, r.Profile); err != nil {
						t.Fatalf("step %d %s: %v", i, r.RouteID, err)
					}
					if v := viewOf(t, r.Profile); v.TLS.ServerName != s.name || v.Server != s.server {
						t.Fatalf("step %d %s holds %+v", i, r.RouteID, v)
					}
				}
			}
		})
	}
}

// A minted outbound that does not carry the signed name is refused by
// both rules: the switch cannot be half applied.
func TestHelloName_MismatchRefusedByBothRules(t *testing.T) {
	for _, f := range helloFamilies {
		ep := helloEndpoint(f, helloAddr, helloSite)
		ob := helloOutbound(f.family, f.port, helloAddr, helloAddr)
		if bundle.CheckOutbound(f.family, &ep, ob) == nil {
			t.Errorf("%s: today's rules accept an outbound without the signed name", f.family)
		}
		var old oldrules.Endpoint
		raw, _ := json.Marshal(ep)
		if err := json.Unmarshal(raw, &old); err != nil {
			t.Fatal(err)
		}
		if oldrules.CheckOutbound(f.family, &old, ob) == nil {
			t.Errorf("%s: the old rules accept an outbound without the signed name", f.family)
		}
		if err := oldrules.CheckOutbound(f.family, &old, helloOutbound(f.family, f.port, helloAddr, helloSite)); err != nil {
			t.Errorf("%s: the old rules refuse the matching outbound: %v", f.family, err)
		}
	}
}

// The standby switch keeps the hello name: the engine changes the
// server only, and the check against the standby commitment accepts it.
func TestHelloName_StandbyKeepsTheName(t *testing.T) {
	sb := bundle.OpenStandby(helloStandby)
	for _, f := range helloFamilies {
		ep := helloEndpoint(f, helloAddr, helloSite)
		dialled := helloOutbound(f.family, f.port, helloStandby, helloSite)
		if err := bundle.CheckOutboundStandby(f.family, &ep, &sb, nil, dialled); err != nil {
			t.Errorf("%s: the standby outbound with the site name is refused: %v", f.family, err)
		}
		off := helloEndpoint(f, helloAddr, helloAddr)
		if err := bundle.CheckOutboundStandby(f.family, &off, &sb, nil, helloOutbound(f.family, f.port, helloStandby, helloAddr)); err != nil {
			t.Errorf("%s: the standby outbound with the switch off is refused: %v", f.family, err)
		}
	}
}

// naive is not switched. On a relay whose certificate names only its
// site name (no IP SAN), both rules verify the site name, before and
// after an address move.
func TestNaive_SiteNameCertificate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: helloSite}, DNSNames: []string{helloSite},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(90 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	for _, server := range []string{helloAddr, helloMovedTo} {
		if got := bundle.NaiveVerificationName(server, []string{certPEM}); got != helloSite {
			t.Errorf("today's rules at %s verify %q, want %q", server, got, helloSite)
		}
		if got := oldrules.NaiveVerificationName(server, []string{certPEM}); got != helloSite {
			t.Errorf("old rules at %s verify %q, want %q", server, got, helloSite)
		}
	}
	// And the endpoint for naive still carries no server_name.
	ep := bundle.Endpoint{V: bundle.EndpointVersion, Server: helloAddr, Port: 8444, TLSSPKISHA256: helloPin, ServerName: helloSite}
	if ep.Validate("naive") == nil {
		t.Error("a naive endpoint with a server_name must stay invalid")
	}
}
