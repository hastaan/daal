package mgmt

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// An old relay's reply (relay-v1.6.0: none of the wave 3 members) reads
// as before, and prints back byte for byte: the relay-identity verb's
// output for an old relay does not change.
func TestParseRelayIdentity_OldReplyReadsAndPrintsTheSame(t *testing.T) {
	id, err := ParseRelayIdentity([]byte(realIdentityBody))
	if err != nil {
		t.Fatal(err)
	}
	if id.RelayRelease != "" || id.SiteName != "" || id.TLSCertNotAfterUnix != 0 || id.RenewsCert {
		t.Fatalf("an old reply grew wave 3 values: %+v", id)
	}
	out, _ := json.Marshal(id)
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	for _, k := range []string{"relay_release", "site_name", "tls_cert_not_after_unix", "renews_cert"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s printed for a relay that did not state it", k)
		}
	}
}

func TestParseRelayIdentity_ReadsTheWave3Members(t *testing.T) {
	body := `{"identity_version":1,"families":[],"pending_families":[],"generated_at_unix":1,
	 "relay_release":"relay-v1.7.0","site_name":"www.bluefield.com",
	 "tls_cert_not_after_unix":1790000000,"renews_cert":true,"some_future_member":{"x":1}}`
	id, err := ParseRelayIdentity([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if id.RelayRelease != "relay-v1.7.0" || id.SiteName != "www.bluefield.com" ||
		id.TLSCertNotAfterUnix != 1790000000 || !id.RenewsCert {
		t.Fatalf("lost in transit: %+v", id)
	}
	out, _ := json.Marshal(id)
	back, err := ParseRelayIdentity(out)
	if err != nil || back.RelayRelease != id.RelayRelease || back.SiteName != id.SiteName ||
		back.TLSCertNotAfterUnix != id.TLSCertNotAfterUnix || back.RenewsCert != id.RenewsCert {
		t.Fatalf("round trip: %+v %v", back, err)
	}
}

// A site name that could never be signed as a hello name is dropped,
// not trusted and not fatal.
func TestParseRelayIdentity_DropsAnUnsignableSiteName(t *testing.T) {
	for _, bad := range []string{"1.2.3.4", "bad_name", "www.daal-relay.com"} {
		b, _ := json.Marshal(map[string]any{"identity_version": 1, "families": []any{}, "pending_families": []any{},
			"site_name": bad, "tls_cert_not_after_unix": -5})
		id, err := ParseRelayIdentity(b)
		if err != nil {
			t.Fatalf("%q: the whole identity was refused: %v", bad, err)
		}
		if id.SiteName != "" || id.TLSCertNotAfterUnix != 0 {
			t.Errorf("%q: kept %+v", bad, id)
		}
	}
}

// F18 (relay-v1.7.1): the box's reply with every member stated, as
// cmd/daal-relay-mgmt encodes it (TestIdentityBoundAddressesAgreeWithPublisher
// keeps the file equal to the box's struct). Reading it and printing it
// back must lose no member: encoding/json drops unknown keys silently.
func TestRelayIdentity_KeepsEveryRelayV171Member(t *testing.T) {
	raw, err := os.ReadFile("testdata/identity_relay_v1_7_1.json")
	if err != nil {
		t.Fatal(err)
	}
	id, err := ParseRelayIdentity(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(id.BoundAddresses) != 1 || id.BoundAddresses[0].IP != "5.161.0.1" ||
		id.BoundAddresses[0].NetworkdKeep != "loaded" || id.NetworkdStartedUnix == 0 {
		t.Fatalf("lost in transit: %+v", id)
	}
	out, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	var want, got map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("a member the relay states was dropped or changed:\nbox:       %s\npublisher: %s", raw, out)
	}
}

// A relay-v1.7.0 reply states no bound addresses: read as "not stated".
func TestRelayIdentity_OldReplyStatesNoBoundAddresses(t *testing.T) {
	id, err := ParseRelayIdentity([]byte(`{"identity_version":1,"families":[],"pending_families":[],"relay_release":"relay-v1.7.0"}`))
	if err != nil {
		t.Fatal(err)
	}
	if id.BoundAddresses != nil || id.NetworkdStartedUnix != 0 {
		t.Fatalf("%+v", id)
	}
	out, _ := json.Marshal(id)
	if strings.Contains(string(out), "bound_addresses") || strings.Contains(string(out), "networkd_started_unix") {
		t.Fatalf("printed members the relay did not state: %s", out)
	}
}
