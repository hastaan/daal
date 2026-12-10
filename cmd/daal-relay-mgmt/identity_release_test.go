package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// M-NO-UPGRADE and the other relay-v1.7.0 members of /identity
// (specs/relay-v1.7.0.md §4).
func TestIdentity_StatesReleaseSiteNameAndCertificateEnd(t *testing.T) {
	withSiteName(t, "")
	srv, priv, _, _ := identityServer(t, famVLESSReality, famNaive)
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()

	id := getIdentity(t, ts, priv)
	if id.RelayRelease != "tree" {
		t.Errorf("relay_release = %q, want tree for a build that is not a release", id.RelayRelease)
	}
	// This test relay's certificate names only addresses, so a renewed
	// one could not be told apart from it and it is never renewed
	// (R3A-1): renews_cert must not be stated.
	if id.RenewsCert {
		t.Error("renews_cert stated for a certificate that is never renewed")
	}
	if id.SiteName != "" {
		t.Errorf("site_name = %q on a relay without one", id.SiteName)
	}
	want := readCert(t, srv.tlsCertPath).NotAfter.Unix()
	if id.TLSCertNotAfterUnix != want {
		t.Errorf("tls_cert_not_after_unix = %d, want the served certificate's %d", id.TLSCertNotAfterUnix, want)
	}

	// On the wire: site_name is left out when empty, relay_release is
	// always there (its absence is what an old relay says).
	resp := getURL(t, ts.URL+"/identity", priv, identityOp)
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["site_name"]; ok {
		t.Error("site_name present while empty")
	}
	if _, ok := raw["renews_cert"]; ok {
		t.Error("renews_cert present on a relay that cannot renew")
	}
	if raw["relay_release"] != "tree" {
		t.Errorf("relay_release on the wire = %v", raw["relay_release"])
	}
	if raw["identity_version"] != float64(1) {
		t.Errorf("identity_version = %v: the shape version stays 1", raw["identity_version"])
	}

	// A release build, on a relay with a site name.
	prev := relayRelease
	relayRelease = "relay-v1.7.0"
	t.Cleanup(func() { relayRelease = prev })
	withSiteName(t, "quietmaple.net")
	srv.tlsRootPath = filepath.Join(filepath.Dir(srv.tlsCertPath), "tls-root.pem")
	writeSiteNameCert(t, srv, "quietmaple.net", srv.now().Add(80*24*time.Hour))
	id = getIdentity(t, ts, priv)
	if id.RelayRelease != "relay-v1.7.0" || id.SiteName != "quietmaple.net" {
		t.Errorf("relay_release %q site_name %q", id.RelayRelease, id.SiteName)
	}
	if !id.RenewsCert {
		t.Error("renews_cert absent on a relay with a site name: this program renews its certificate")
	}
}
