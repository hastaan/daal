package cli

// Lane 2G: an old address kept answering after an address move.
//
// The app keeps the old address when it cannot confirm that people's
// apps learned the new one, and gives it back later from a stored
// (floating IP id, address) pair with `floating-ip release`. Two things
// in the helper must hold for that to be safe:
//
//   - `floating-ip release` refuses a pair that names the address the
//     relay is advertised on now, or its standby: the relay's unbind
//     would drop an address people connect to (G3);
//   - `standby add` and `standby remove` never take a kept address for a
//     stray standby (--keep-fip-id), so they neither release nor adopt
//     it (G4).

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

// writeL3Record puts the record on floating IP id at addr, with an
// optional standby.
func writeL3Record(t *testing.T, recordFile, id, addr string, sb *provider.StandbyAddress) {
	t.Helper()
	rec, err := readRecord(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	rec.FloatingIPID = id
	rec.PublicIP = net.ParseIP(addr)
	rec.Standby = sb
	body, _ := json.Marshal(rec)
	if err := os.WriteFile(recordFile, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func releaseFIPArgs(recordFile, tokenFile, keyFile string, extra ...string) []string {
	return append([]string{"floating-ip", "release", "--record-file", recordFile, "--token-file", tokenFile,
		"--priv-key", keyFile, "--helper-ip", "1.2.3.4"}, extra...)
}

func TestReleaseFIP_RefusesAnAddressInUse(t *testing.T) {
	standby := &provider.StandbyAddress{FloatingIPID: "fip-sb", IP: net.ParseIP("203.0.113.20"), Mode: "sealed", Salt: "AAECAwQFBgcICQoL"}
	cases := []struct {
		name  string
		extra []string
	}{
		// Another id with the address the relay is advertised on now.
		{"current address under another id", []string{"--fip-id", "fip-old", "--fip-address", "203.0.113.5"}},
		// The standby, by id and by address.
		{"standby id", []string{"--fip-id", "fip-sb", "--fip-address", "203.0.113.20"}},
		{"standby address", []string{"--fip-id", "fip-old", "--fip-address", "203.0.113.20"}},
		{"standby id without an address", []string{"--fip-id", "fip-sb"}},
		// --skip-unbind does not lift the refusal.
		{"standby id, skip-unbind", []string{"--fip-id", "fip-sb", "--skip-unbind"}},
		{"current address, skip-unbind", []string{"--fip-id", "fip-old", "--fip-address", "203.0.113.5", "--skip-unbind"}},
	}
	for _, tc := range cases {
		box := withFakeBox(t, newFakeBox())
		f := &fakeFIPProvider{newIP: "203.0.113.5", releaseOwned: true, box: box}
		withFakeProvider(t, f)
		recordFile, tokenFile, keyFile := l3Fixture(t)
		writeL3Record(t, recordFile, "fip-new", "203.0.113.5", standby)
		before, _ := os.ReadFile(recordFile)

		var stdout, stderr bytes.Buffer
		rc := Run(releaseFIPArgs(recordFile, tokenFile, keyFile, tc.extra...), &stdout, &stderr)
		if rc != 2 {
			t.Fatalf("%s: rc=%d, want 2; stderr=%s", tc.name, rc, stderr.String())
		}
		if !strings.HasPrefix(stderr.String(), "E_ADDRESS_IN_USE:") {
			t.Fatalf("%s: first stderr line %q", tc.name, stderr.String())
		}
		// Neither the relay nor the hosting company was touched.
		if len(box.calls) != 0 || len(f.released) != 0 || len(box.unbound) != 0 {
			t.Fatalf("%s: calls=%v released=%v unbound=%v", tc.name, box.calls, f.released, box.unbound)
		}
		if after, _ := os.ReadFile(recordFile); string(after) != string(before) {
			t.Fatalf("%s: the record was rewritten", tc.name)
		}
		if stdout.Len() != 0 {
			t.Fatalf("%s: stdout %q", tc.name, stdout.String())
		}
		// No address in the refusal text.
		for _, a := range []string{"203.0.113.5", "203.0.113.20"} {
			if strings.Contains(stderr.String(), a) {
				t.Fatalf("%s: the refusal names an address: %s", tc.name, stderr.String())
			}
		}
	}
}

// The give-back of a kept address: the record is on N, the kept address
// A is unbound over N and then released. And the rotation shape (record
// on the new address, the previous id released) still works with a
// standby on the record.
func TestReleaseFIP_KeptAddressUnbindsOverTheCurrentOne(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	f := &fakeFIPProvider{newIP: "203.0.113.5", releaseOwned: true, box: box}
	withFakeProvider(t, f)
	recordFile, tokenFile, keyFile := l3Fixture(t)
	writeL3Record(t, recordFile, "fip-new", "203.0.113.5",
		&provider.StandbyAddress{FloatingIPID: "fip-sb", IP: net.ParseIP("203.0.113.20"), Mode: "sealed", Salt: "AAECAwQFBgcICQoL"})

	var stdout, stderr bytes.Buffer
	rc := Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-kept", "--fip-address", "203.0.113.9"), &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	if want := "unbind 203.0.113.9|release fip-kept"; strings.Join(box.calls, "|") != want {
		t.Fatalf("calls = %v, want %s", box.calls, want)
	}
	if box.unbound[0][0] != "203.0.113.5" {
		t.Fatalf("the unbind travelled over %s, want the current address", box.unbound[0][0])
	}
	out, err := readRecord(recordFile)
	if err != nil {
		t.Fatalf("the record file: %v", err)
	}
	if out.FloatingIPID != "fip-new" || !out.PublicIP.Equal(net.ParseIP("203.0.113.5")) || out.Standby == nil {
		t.Fatalf("the release moved the record: %+v", out)
	}
}

// Releasing the record's own id is unchanged: it detaches first.
func TestReleaseFIP_RecordsOwnIDStillAllowed(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	f := &fakeFIPProvider{newIP: "203.0.113.5", releaseOwned: true, box: box}
	withFakeProvider(t, f)
	recordFile, tokenFile, keyFile := l3Fixture(t)
	writeL3Record(t, recordFile, "fip-new", "203.0.113.5", nil)
	var stdout, stderr bytes.Buffer
	rc := Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-new", "--fip-address", "203.0.113.5"), &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	if want := "detach|unbind 203.0.113.5|release fip-new"; strings.Join(box.calls, "|") != want {
		t.Fatalf("calls = %v", box.calls)
	}
}

func TestStandbyAdd_KeptAddressIsNotAStray(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	f := newStandbyFake(box)
	f.ensure.Strays = []provider.StandbyAddress{
		{FloatingIPID: "fip-kept", IP: net.ParseIP("203.0.113.21")},
		{FloatingIPID: "fip-stray", IP: net.ParseIP("203.0.113.22")},
	}
	withFakeProvider(t, f)
	recordFile, tokenFile, keyFile := standbyFixture(t, nil)
	var stdout, stderr bytes.Buffer
	if rc := Run(standbyAddArgs(recordFile, tokenFile, keyFile, "--keep-fip-id", "fip-kept"), &stdout, &stderr); rc != 0 {
		t.Fatalf("rc=%d %s", rc, stderr.String())
	}
	if f.keepCalls != 1 || strings.Join(f.kept, ",") != "fip-kept" {
		t.Fatalf("KeepFloatingIPs calls=%d kept=%v", f.keepCalls, f.kept)
	}
	all := strings.Join(box.calls, "|")
	if strings.Contains(all, "203.0.113.21") || strings.Contains(all, "fip-kept") {
		t.Fatalf("the kept address was touched: %v", box.calls)
	}
	if !strings.HasSuffix(all, "unbind 203.0.113.22|release fip-stray") {
		t.Fatalf("the real stray was not released: %v", box.calls)
	}
}

func TestStandbyRemove_KeptAddressIsNotAStray(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	f := newStandbyFake(box)
	f.strays = []provider.StandbyAddress{
		{FloatingIPID: "fip-kept", IP: net.ParseIP("203.0.113.21")},
		{FloatingIPID: "fip-kept2", IP: net.ParseIP("203.0.113.23")},
	}
	withFakeProvider(t, f)
	recordFile, tokenFile, keyFile := standbyFixture(t, func(r *provider.OperatorRecord) {
		r.Standby = &provider.StandbyAddress{FloatingIPID: "fip-sb", IP: net.ParseIP("203.0.113.20"), Mode: "sealed", Salt: "AAECAwQFBgcICQoL"}
	})
	var stdout, stderr bytes.Buffer
	rc := Run([]string{"standby", "remove", "--record-file", recordFile, "--token-file", tokenFile,
		"--priv-key", keyFile, "--helper-ip", "1.2.3.4", "--keep-fip-id", "fip-kept", "--keep-fip-id", "fip-kept2"}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("rc=%d %s", rc, stderr.String())
	}
	if f.keepCalls != 1 || strings.Join(f.kept, ",") != "fip-kept,fip-kept2" {
		t.Fatalf("KeepFloatingIPs calls=%d kept=%v", f.keepCalls, f.kept)
	}
	if want := "unbind 203.0.113.20|release fip-sb"; strings.Join(box.calls, "|") != want {
		t.Fatalf("calls = %v, want %s", box.calls, want)
	}
}

// promote takes no --keep-fip-id: it sweeps nothing, and an unknown flag
// is a usage error the app reads as an older helper.
func TestStandbyPromote_HasNoKeepFlag(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	withFakeProvider(t, newStandbyFake(box))
	recordFile, tokenFile, _ := standbyFixture(t, nil)
	var stdout, stderr bytes.Buffer
	if rc := Run([]string{"standby", "promote", "--record-file", recordFile, "--token-file", tokenFile, "--keep-fip-id", "x"}, &stdout, &stderr); rc != 2 {
		t.Fatalf("rc=%d", rc)
	}
}
