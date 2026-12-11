package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// F18 layer 3: /identity states the bound addresses, /health never does.

// withFakeAddresses gives an identity test server the address seams of
// newAddrTestServer: a fake eth0 holding the primary, a temporary record
// folder, and a box that can configure addresses.
func withFakeAddresses(t *testing.T, srv *server) *fakeIface {
	t.Helper()
	dir := t.TempDir()
	fi := &fakeIface{name: "eth0", live: []net.IP{net.ParseIP("203.0.113.9").To4()}}
	srv.boundAddrDir = filepath.Join(dir, "bound-addresses")
	srv.bootUnitPath = filepath.Join(dir, "systemd", bootUnitName)
	srv.bootUnitWantsPath = filepath.Join(dir, "systemd", "multi-user.target.wants", bootUnitName)
	srv.addrList, srv.addrAdd, srv.addrDel = fi.list, fi.add, fi.del
	srv.primaryIface = func() (string, error) { return "eth0", nil }
	srv.systemdReload = func() error { return nil }
	srv.systemdStart = func(string) error { return nil }
	srv.addrCapability = func() (bool, string) { return true, "test: capable" }
	return fi
}

func TestIdentity_BoundAddressesMember(t *testing.T) {
	withSiteName(t, "")
	srv, priv, _, _ := identityServer(t, famVLESSReality, famNaive)
	fi := withFakeAddresses(t, srv)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()

	// Nothing bound: neither member is stated.
	before := getIdentity(t, ts, priv)
	resp := getURL(t, ts.URL+"/identity", priv, identityOp)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, k := range []string{`"bound_addresses"`, `"networkd_started_unix"`} {
		if strings.Contains(string(raw), k) {
			t.Errorf("%s stated with nothing bound: %s", k, raw)
		}
	}

	// A standby, lost once and put back by the keep loop.
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	srv.keepBoundOnce()
	if !containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatal("not restored")
	}
	srv.mgmtPort = 12345
	var dialed []string
	srv.dialLocal = func(ip net.IP, port int) error {
		dialed = append(dialed, net.JoinHostPort(ip.String(), "x"))
		if port != 12345 {
			t.Errorf("dialled port %d, want the management port", port)
		}
		return nil
	}
	srv.networkdStarted = func() int64 { return 1765432100 }

	id := getIdentity(t, ts, priv)
	if id.IdentityVersion != 1 {
		t.Fatalf("identity_version = %d: the shape version stays 1", id.IdentityVersion)
	}
	if len(id.BoundAddresses) != 1 {
		t.Fatalf("bound_addresses = %+v", id.BoundAddresses)
	}
	b := id.BoundAddresses[0]
	if b.IP != "5.161.0.1" || !b.OnInterface || !b.AcceptsLocally || b.LostCount != 1 || b.RestoredCount != 1 ||
		b.LastLostUnix == 0 || b.LastRestoredUnix == 0 || b.NetworkdKeep != keepStateWritten || b.LastError != "" {
		t.Fatalf("entry %+v", b)
	}
	if len(dialed) != 1 {
		t.Errorf("dialled %v, want one local connect", dialed)
	}
	if id.NetworkdStartedUnix != 1765432100 {
		t.Errorf("networkd_started_unix = %d", id.NetworkdStartedUnix)
	}
	// Everything a publisher signs is unchanged by the new members.
	if id.RealityPublicKey != before.RealityPublicKey || id.TLSCertSHA256 != before.TLSCertSHA256 ||
		id.CoverSNI != before.CoverSNI || !reflect.DeepEqual(id.Families, before.Families) ||
		!reflect.DeepEqual(id.PendingFamilies, before.PendingFamilies) {
		t.Fatal("the signed endpoint fields moved")
	}

	// Gone from the interface and not accepting: stated as such.
	fi.live = []net.IP{net.ParseIP("203.0.113.9").To4()}
	srv.dialLocal = func(net.IP, int) error { return os.ErrDeadlineExceeded }
	id = getIdentity(t, ts, priv)
	if b := id.BoundAddresses[0]; b.OnInterface || b.AcceptsLocally {
		t.Fatalf("a lost address is stated as held: %+v", b)
	}
}

// /health has no signature: it must never name a bound address (a sealed
// standby would be handed to whoever finds the port).
func TestHealth_NeverNamesBoundAddresses(t *testing.T) {
	srv, priv, fi, _ := newAddrTestServer(t)
	if rec := doAddrCall(t, srv, priv, "/bind-address", "198.51.100.7"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	fi.live = []net.IP{net.ParseIP("203.0.113.9").To4()}
	srv.keepBoundOnce()
	req := httptest.NewRequest("GET", "/health", nil)
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/health: %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "198.51.100.7") || strings.Contains(body, "bound_addresses") || strings.Contains(body, "networkd") {
		t.Fatalf("/health names the bound set: %s", body)
	}
}

// identityFixtureFile is the relay-v1.7.1 /identity reply with every member
// stated, shared with publisher/deploy/mgmt (TestRelayIdentity_
// KeepsEveryRelayV171Member): this binary is its own module, so a file is
// the seam. Regenerate with DAAL_UPDATE_IDENTITY_FIXTURE=1.
const identityFixtureFile = "../../publisher/deploy/mgmt/testdata/identity_relay_v1_7_1.json"

func identityFixture() relayIdentity {
	return relayIdentity{
		IdentityVersion:   1,
		RealityPublicKey:  testRealityPub,
		TLSCertSHA256:     "q83vEjRWeJq83vEjRWeJq83vEjRWeJq83vEjRWeJq80=",
		CoverSNI:          "www.example.com",
		SSMethod:          ssMethod,
		SSServerKeySHA256: ssServerKeyDigest("fixture"),
		Families: []identityFamily{
			{Family: famNaive, Port: naiveListenPort, Listening: true},
			{Family: famVLESSReality, Port: 443, Listening: true},
		},
		PendingFamilies:     []string{},
		GeneratedAtUnix:     1765432200,
		RelayRelease:        "relay-v1.7.1",
		SiteName:            "quietmaple.net",
		TLSCertNotAfterUnix: 1772000000,
		RenewsCert:          true,
		BoundAddresses: []identityBoundAddress{{
			IP: "5.161.0.1", OnInterface: true, AcceptsLocally: true, LostCount: 2, RestoredCount: 1,
			LastLostUnix: 1765430000, LastRestoredUnix: 1765420000, LastError: "fixture: add refused",
			NetworkdKeep: keepStateLoaded,
		}},
		NetworkdStartedUnix: 1765429990,
	}
}

// The publisher must read every member this box states: encoding/json
// drops unknown keys silently (the cover_sni / mux_inbound lesson). The
// box half: the fixture file is exactly what this struct encodes, and
// every member of it is present (no omitempty hides one).
func TestIdentityBoundAddressesAgreeWithPublisher(t *testing.T) {
	got, err := json.MarshalIndent(identityFixture(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("DAAL_UPDATE_IDENTITY_FIXTURE") == "1" {
		if err := os.WriteFile(identityFixtureFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(identityFixtureFile)
	if err != nil {
		t.Fatalf("read %s: %v (regenerate with DAAL_UPDATE_IDENTITY_FIXTURE=1)", identityFixtureFile, err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s is not what this box encodes; regenerate with DAAL_UPDATE_IDENTITY_FIXTURE=1 and update the publisher's RelayIdentity\n got: %s", identityFixtureFile, got)
	}
	// Every json member of relayIdentity and identityBoundAddress is in
	// the fixture, so the publisher's test sees all of them.
	var m map[string]any
	_ = json.Unmarshal(got, &m)
	for _, typ := range []reflect.Type{reflect.TypeOf(relayIdentity{}), reflect.TypeOf(identityBoundAddress{})} {
		obj := m
		if typ.Name() == "identityBoundAddress" {
			obj = m["bound_addresses"].([]any)[0].(map[string]any)
		}
		for i := 0; i < typ.NumField(); i++ {
			name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
			if _, ok := obj[name]; !ok {
				t.Errorf("%s.%s is not in the fixture", typ.Name(), name)
			}
		}
	}
}
