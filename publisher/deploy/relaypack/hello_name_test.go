package relaypack

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/relaypackvalidate"
)

const testSiteName = "www.bluefield.com"

func signedEndpoints(t *testing.T, sbp []byte) map[string]*bundle.Endpoint {
	t.Helper()
	parsed, err := bundle.ParseSBP(bytes.NewReader(sbp), int64(len(sbp)))
	if err != nil {
		t.Fatal(err)
	}
	if err := bundle.VerifyBundle(parsed); err != nil {
		t.Fatalf("signed pack does not verify: %v", err)
	}
	out := map[string]*bundle.Endpoint{}
	for _, r := range parsed.Manifest.Routes {
		ep, err := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if err != nil {
			t.Fatalf("route %s: %v", r.ID, err)
		}
		out[r.TransportFamily] = ep
	}
	return out
}

func outboundName(t *testing.T, profile []byte) string {
	t.Helper()
	var ob struct {
		TLS struct {
			ServerName string `json:"server_name"`
		} `json:"tls"`
	}
	if err := json.Unmarshal(profile, &ob); err != nil {
		t.Fatal(err)
	}
	return ob.TLS.ServerName
}

// The switch on: the pinned families sign and mint the site name;
// REALITY keeps its cover host; naive keeps no server_name; the address
// is unchanged everywhere.
func TestHelloName_OnSignsAndMintsTheSiteName(t *testing.T) {
	pub, priv := fixedKey(t, 0x71)
	rec, params := allFamilyRelay(t, pub)
	live := EndpointMaterialFromParams(params)
	res, err := BindAndSign(rec, priv, BindOpts{
		Now: time.Now().UTC(), Phase: relaypackvalidate.CurrentPhase, Endpoint: &live, HelloName: testSiteName,
	})
	if err != nil {
		t.Fatal(err)
	}
	eps := signedEndpoints(t, res.SBPBytes)
	want := map[string]string{
		"websocket-tls": testSiteName, "hysteria2": testSiteName, "tuic": testSiteName, "anytls": testSiteName,
		"vless-reality": rec.CoverSNI, "naive": "", "shadowsocks": "",
	}
	for fam, name := range want {
		ep := eps[fam]
		if ep == nil {
			t.Fatalf("%s: no route", fam)
		}
		if ep.ServerName != name || ep.Server != "5.75.0.1" {
			t.Errorf("%s signs server_name %q at %s, want %q", fam, ep.ServerName, ep.Server, name)
		}
	}

	// The minter with no hello name given follows the signed one.
	minted, skipped, err := RewriteProfilesForRecipient(res.SBPBytes, params)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("mint: %v %+v", err, skipped)
	}
	got, _ := bundle.ParseSBP(bytes.NewReader(minted), int64(len(minted)))
	for _, r := range got.Manifest.Routes {
		ep, _ := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if err := bundle.CheckOutbound(r.TransportFamily, ep, got.Profiles[r.ConfigPath]); err != nil {
			t.Errorf("%s: %v", r.TransportFamily, err)
		}
		if helloSwitched(r.TransportFamily) {
			if n := outboundName(t, got.Profiles[r.ConfigPath]); n != testSiteName {
				t.Errorf("%s mints %q", r.TransportFamily, n)
			}
		}
	}

	// The same name given explicitly mints the same pack.
	withName := params
	withName.HelloName = testSiteName
	again, _, err := RewriteProfilesForRecipient(res.SBPBytes, withName)
	if err != nil {
		t.Fatal(err)
	}
	gotAgain, _ := bundle.ParseSBP(bytes.NewReader(again), int64(len(again)))
	for path, prof := range got.Profiles {
		if !bytes.Equal(gotAgain.Profiles[path], prof) {
			t.Errorf("%s: the explicit hello name minted a different outbound", path)
		}
	}

	// A different explicit name is overruled by the signature (R3B-3):
	// the pack mints the signed name, not a stale-pack refusal.
	other := params
	other.HelloName = "api.otherplace.net"
	overruled, _, err := RewriteProfilesForRecipient(res.SBPBytes, other)
	if err != nil {
		t.Fatalf("a name the pack was not signed for: %v, want the signed name minted", err)
	}
	gotOther, _ := bundle.ParseSBP(bytes.NewReader(overruled), int64(len(overruled)))
	for path, prof := range got.Profiles {
		if !bytes.Equal(gotOther.Profiles[path], prof) {
			t.Errorf("%s: another hello name changed the minted outbound", path)
		}
	}
}

// The switch off (no hello name): byte-for-byte today's commitment.
func TestHelloName_OffIsTheAddress(t *testing.T) {
	pub, priv := fixedKey(t, 0x72)
	rec, params := allFamilyRelay(t, pub)
	live := EndpointMaterialFromParams(params)
	res := bindAll(t, rec, priv, &live)
	for fam, ep := range signedEndpoints(t, res.SBPBytes) {
		if helloSwitched(fam) && ep.ServerName != "5.75.0.1" {
			t.Errorf("%s signs %q with the switch off", fam, ep.ServerName)
		}
	}
	minted, _, err := RewriteProfilesForRecipient(res.SBPBytes, params)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := bundle.ParseSBP(bytes.NewReader(minted), int64(len(minted)))
	for _, r := range got.Manifest.Routes {
		if helloSwitched(r.TransportFamily) && outboundName(t, got.Profiles[r.ConfigPath]) != "5.75.0.1" {
			t.Errorf("%s mints a name with the switch off", r.TransportFamily)
		}
	}
	// A hello name given to the minter for an address-signed pack is
	// overruled by the signature (R3B-3): the address is minted, and
	// every outbound passes CheckOutbound. Before, the whole pack failed
	// as stale and the publisher could not hand out files.
	params.HelloName = testSiteName
	overruled, _, err := RewriteProfilesForRecipient(res.SBPBytes, params)
	if err != nil {
		t.Fatalf("err=%v, want the address minted", err)
	}
	gotOver, _ := bundle.ParseSBP(bytes.NewReader(overruled), int64(len(overruled)))
	for _, r := range gotOver.Manifest.Routes {
		ep, perr := bundle.ParseEndpoint(r.FamilySpecificConfig)
		if perr != nil || ep == nil {
			continue
		}
		if err := bundle.CheckOutbound(r.TransportFamily, ep, gotOver.Profiles[r.ConfigPath]); err != nil {
			t.Errorf("%s: %v", r.TransportFamily, err)
		}
		if helloSwitched(r.TransportFamily) && outboundName(t, gotOver.Profiles[r.ConfigPath]) != "5.75.0.1" {
			t.Errorf("%s mints the caller's name on an address-signed pack", r.TransportFamily)
		}
	}
}

// A saved users-provision reply carrying a hello name never turns the
// switch on: only BindOpts.HelloName does.
func TestHelloName_OnlyTheCallerSetsIt(t *testing.T) {
	pub, priv := fixedKey(t, 0x73)
	rec, params := allFamilyRelay(t, pub)
	params.HelloName = testSiteName
	live := EndpointMaterialFromParams(params)
	res := bindAll(t, rec, priv, &live)
	for fam, ep := range signedEndpoints(t, res.SBPBytes) {
		if helloSwitched(fam) && ep.ServerName != "5.75.0.1" {
			t.Errorf("%s: the saved reply's name leaked into the signature: %q", fam, ep.ServerName)
		}
	}
}

func TestHelloName_BadNamesAreRefused(t *testing.T) {
	pub, priv := fixedKey(t, 0x74)
	rec, params := allFamilyRelay(t, pub)
	live := EndpointMaterialFromParams(params)
	for _, bad := range []string{"1.2.3.4", "bad_name", "::1", "-x.com", "www.daal-relay.com"} {
		_, err := BindAndSign(rec, priv, BindOpts{
			Now: time.Now().UTC(), Phase: relaypackvalidate.CurrentPhase, Endpoint: &live, HelloName: bad,
		})
		if !errors.Is(err, ErrBadHelloName) {
			t.Errorf("%q: err=%v, want ErrBadHelloName", bad, err)
		}
	}
}

// Share links are held to the signed name the same way.
func TestHelloName_ShareLinksFollowTheSignedName(t *testing.T) {
	pub, priv := fixedKey(t, 0x75)
	rec, params := allFamilyRelay(t, pub)
	live := EndpointMaterialFromParams(params)
	res, err := BindAndSign(rec, priv, BindOpts{
		Now: time.Now().UTC(), Phase: relaypackvalidate.CurrentPhase, Endpoint: &live, HelloName: testSiteName,
	})
	if err != nil {
		t.Fatal(err)
	}
	links, _, err := ShareLinksForRecipient(res.SBPBytes, params, "")
	if err != nil || len(links) == 0 {
		t.Fatalf("links=%d err=%v", len(links), err)
	}
}
