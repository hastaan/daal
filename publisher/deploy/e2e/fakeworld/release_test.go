package fakeworld

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"daal/publisher/deploy/cli"
	"daal/publisher/deploy/cloudinit"
)

// The real helper against a box in each mode of the fake management
// program (design section 7, review finding C6): a relay-v1.6.0 box
// states none of the wave 3 members; a relay-v1.7.0 box states its
// release, the site name the first-boot file gave it, its certificate's
// end date and that it renews it. relay-identity prints what came, and
// relay-health's relay block follows the stated release.
func TestIdentityAndHealthFollowTheBoxRelease(t *testing.T) {
	w := world(t)
	for _, c := range []struct{ release string }{
		{""}, // relay-v1.6.0 or older: compared as relay-v1.6.0
		{"relay-v1.7.0"},
	} {
		t.Run("release="+c.release, func(t *testing.T) {
			before := w.snapshotIDs()
			t.Cleanup(func() { w.forgetNewer(before) })
			w.SetRelayRelease(c.release)
			t.Cleanup(func() { w.SetRelayRelease("") })

			dir := t.TempDir()
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			pubFile, privFile := filepath.Join(dir, "publisher.pub"), filepath.Join(dir, "publisher.key")
			tokFile, recFile := filepath.Join(dir, "token"), filepath.Join(dir, "record.json")
			for f, b := range map[string][]byte{pubFile: pub, privFile: priv, tokFile: []byte(w.Token)} {
				if err := os.WriteFile(f, b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errb bytes.Buffer
			if rc := cli.Run([]string{"provision", "--pubkey-file", pubFile, "--token-file", tokFile, "--region", "fsn1",
				"--helper-ip", "198.51.100.7", "--families", "anytls", "-o", recFile}, &out, &errb); rc != 0 {
				t.Fatalf("provision rc %d: %s", rc, tail(errb.String()))
			}
			var rec struct {
				SiteName string `json:"site_name"`
			}
			body, _ := os.ReadFile(recFile)
			if err := json.Unmarshal(body, &rec); err != nil || rec.SiteName == "" {
				t.Fatalf("the record holds no site name (%v): %s", err, body)
			}

			out.Reset()
			errb.Reset()
			if rc := cli.Run([]string{"relay-identity", "--record-file", recFile, "--priv-key", privFile,
				"--helper-ip", "198.51.100.7", "--token-file", tokFile}, &out, &errb); rc != 0 {
				t.Fatalf("relay-identity rc %d: %s", rc, tail(errb.String()))
			}
			var id map[string]any
			if err := json.Unmarshal(out.Bytes(), &id); err != nil {
				t.Fatalf("relay-identity output: %v: %s", err, out.String())
			}
			wave3 := []string{"relay_release", "site_name", "tls_cert_not_after_unix", "renews_cert"}
			for _, k := range wave3 {
				_, has := id[k]
				if has != (c.release != "") {
					t.Errorf("relay-identity %s present=%v on a box of release %q: %s", k, has, c.release, out.String())
				}
			}
			if c.release != "" && (id["relay_release"] != c.release || id["site_name"] != rec.SiteName || id["renews_cert"] != true) {
				t.Errorf("relay-identity: %s; want release %q and the record's site name %q", out.String(), c.release, rec.SiteName)
			}

			out.Reset()
			errb.Reset()
			rc := cli.Run([]string{"relay-health", "--record-file", recFile, "--priv-key", privFile,
				"--helper-ip", "198.51.100.7", "--token-file", tokFile}, &out, &errb)
			var h struct {
				Relay *struct {
					Release string `json:"release"`
					Pinned  string `json:"pinned"`
					Older   bool   `json:"older"`
				} `json:"relay"`
			}
			if err := json.Unmarshal(out.Bytes(), &h); err != nil || h.Relay == nil {
				t.Fatalf("relay-health rc %d: no relay block (%v): %s / %s", rc, err, out.String(), tail(errb.String()))
			}
			// The stated release (none: relay-v1.6.0) against the pin, by
			// number, so the next pin bump (relay-v1.7.1) does not need
			// this test rewritten: a relay-v1.7.0 box is older then.
			wantOlder := tagBefore(c.release, cloudinit.PinnedRelayRelease)
			if h.Relay.Release != c.release || h.Relay.Pinned != cloudinit.PinnedRelayRelease || h.Relay.Older != wantOlder {
				t.Errorf("relay-health relay block %+v; want release %q, pinned %q, older %v", *h.Relay, c.release, cloudinit.PinnedRelayRelease, wantOlder)
			}
		})
	}
}

// FAKEWORLD-RENEWS (reviews RR-6, RR-RIG5): a relay-v1.7.0 box states
// renews_cert only when it has a site name, as a real one does; without
// one the member is left out, while the other wave 3 members stay.
func TestBoxIdentity_RenewsCertOnlyWithASiteName(t *testing.T) {
	for _, c := range []struct {
		release, site string
		renews        bool
	}{
		{"relay-v1.7.0", "quietmaple.net", true},
		{"relay-v1.7.0", "", false},
		{"tree", "", false},
		{"", "quietmaple.net", false}, // relay-v1.6.0 states none of them
	} {
		t.Run(c.release+"/"+c.site, func(t *testing.T) {
			b := &box{release: c.release, siteName: c.site, families: []string{"anytls"}, ssKey: "k"}
			id := b.identity()
			if id.RenewsCert != c.renews {
				t.Errorf("renews_cert = %v, want %v", id.RenewsCert, c.renews)
			}
			raw, _ := json.Marshal(id)
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			if _, has := m["renews_cert"]; has != c.renews {
				t.Errorf("renews_cert on the wire: %v, want %v (%s)", has, c.renews, raw)
			}
			if _, has := m["relay_release"]; has != (c.release != "") {
				t.Errorf("relay_release on the wire: %v (%s)", has, raw)
			}
		})
	}
}

// tagBefore reports whether relay tag a (empty: relay-v1.6.0) is older
// than b, numerically. Written here rather than borrowed, so the test
// does not share the code it checks (cli's relayReleaseOlder).
func tagBefore(a, b string) bool {
	if a == "" {
		a = "relay-v1.6.0"
	}
	var x, y [3]int
	if n, _ := fmt.Sscanf(a, "relay-v%d.%d.%d", &x[0], &x[1], &x[2]); n != 3 {
		return false
	}
	if n, _ := fmt.Sscanf(b, "relay-v%d.%d.%d", &y[0], &y[1], &y[2]); n != 3 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}
