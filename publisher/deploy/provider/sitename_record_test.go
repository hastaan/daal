package provider

import (
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

// site_name is optional both ways: a record written before wave 3 reads
// the same and writes back byte-equal, and a new record carries it.
func TestOperatorRecord_SiteNameIsOptional(t *testing.T) {
	old := []byte(`{"provider":"hetzner","server_id":"1","server_type":"cx22","region":"fsn1","public_ip":"5.75.0.1","toolbox_profile":"iran-default","publisher_pub_key":null,"candidates":[],"provisioned_at":"2026-05-01T00:00:00Z","cover_sni":"mirror.xtom.de"}`)
	var rec OperatorRecord
	if err := json.Unmarshal(old, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.SiteName != "" {
		t.Fatalf("old record read a site name %q", rec.SiteName)
	}
	back, err := json.Marshal(&rec)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(back, old) {
		t.Fatalf("old record changed on a round trip:\n%s\n%s", old, back)
	}
	rec.SiteName = "bluefield.com"
	rec.PublicIP = net.ParseIP("5.75.0.1")
	body, _ := json.Marshal(&rec)
	if !strings.Contains(string(body), `"site_name":"bluefield.com"`) {
		t.Fatalf("site_name missing: %s", body)
	}
}

func TestProvisionOpts_SSHHostKeyNotSerialised(t *testing.T) {
	opts := ProvisionOpts{SSHHostKey: bytes.Repeat([]byte{0xCD}, 64), SiteName: "bluefield.com"}
	body, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte{0xCD}) || strings.Contains(string(body), "zc3N") || strings.Contains(string(body), "ssh_host") {
		t.Fatalf("host key leaked into JSON: %s", body)
	}
}
