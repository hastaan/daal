package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/health"
	"daal/publisher/deploy/mgmt"
	"daal/publisher/deploy/provider"
)

// F20: a failed release carries the provider's own text in the
// warnings, and the decommission's "stays reserved" sentence for that
// address is gone (the address row speaks for it).
func TestDecommissionReleaseAddresses_ProviderTextNotTheKeepSentence(t *testing.T) {
	fake := &fakeReleasingProvider{report: goneReportWithAddressWarning(), addrs: []provider.AddressOutcome{
		{ID: "fip-1", IP: "203.0.113.9", Code: provider.AddrReleaseFailed,
			Error: "the hosting company was still busy with this address (locked); try again in a minute"},
	}}
	withFakeProvider(t, fake)
	recordFile, tokenFile := writeRecordWithFIP(t, "fip-1")
	var stdout, stderr bytes.Buffer
	if rc := Run([]string{"decommission", "--record-file", recordFile, "--token-file", tokenFile, "--json", "--release-addresses"}, &stdout, &stderr); rc != 6 {
		t.Fatalf("rc=%d, want 6; stderr=%s", rc, stderr.String())
	}
	var rep provider.DecommissionReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(rep.Warnings, "\n")
	if strings.Contains(all, "stays reserved on your account") {
		t.Errorf("the keep sentence survived next to a failed release: %q", all)
	}
	if !strings.Contains(all, "locked") || !strings.Contains(all, "203.0.113.9") {
		t.Errorf("the provider text is missing: %q", all)
	}
}

// fipAddressProvider adds the KEPT-ID-CHECK read to the L3 fake.
type fipAddressProvider struct {
	*fakeFIPProvider
	addr  map[string]string
	err   error
	reads int
}

func (f *fipAddressProvider) FloatingIPAddress(_ context.Context, id string) (net.IP, bool, error) {
	f.reads++
	if f.err != nil {
		return nil, false, f.err
	}
	a, ok := f.addr[id]
	if !ok {
		return nil, false, nil
	}
	return net.ParseIP(a), true, nil
}

// KEPT-ID-CHECK: a stored (id, address) pair that disagrees with the
// hosting company is refused before the relay or the account is
// touched.
func TestReleaseFIP_ReleaseChecksIPOfID(t *testing.T) {
	box := withFakeBox(t, newFakeBox())
	f := &fipAddressProvider{fakeFIPProvider: &fakeFIPProvider{newIP: "203.0.113.5", releaseOwned: true, box: box},
		addr: map[string]string{"fip-kept": "203.0.113.77"}}
	withFakeProvider(t, f)
	recordFile, tokenFile, keyFile := l3Fixture(t)
	writeL3Record(t, recordFile, "fip-new", "203.0.113.5", nil)
	var stdout, stderr bytes.Buffer
	rc := Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-kept", "--fip-address", "203.0.113.9"), &stdout, &stderr)
	if rc != 2 || !strings.HasPrefix(stderr.String(), "E_ADDRESS_MISMATCH:") {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	if len(box.calls) != 0 || len(f.released) != 0 {
		t.Fatalf("touched: calls=%v released=%v", box.calls, f.released)
	}

	// The read says the id is the relay's current address: refused.
	f.addr["fip-kept"] = "203.0.113.5"
	stderr.Reset()
	rc = Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-kept", "--skip-unbind"), &stdout, &stderr)
	if rc != 2 || !strings.HasPrefix(stderr.String(), "E_ADDRESS_IN_USE:") {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}

	// A matching pair goes through as before.
	f.addr["fip-kept"] = "203.0.113.9"
	stderr.Reset()
	rc = Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-kept", "--fip-address", "203.0.113.9"), &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	if want := "unbind 203.0.113.9|release fip-kept"; strings.Join(box.calls, "|") != want {
		t.Fatalf("calls = %v", box.calls)
	}

	// An unreadable id stops the release.
	f.err = errors.New("503")
	box.calls = nil
	stderr.Reset()
	if rc := Run(releaseFIPArgs(recordFile, tokenFile, keyFile, "--fip-id", "fip-kept", "--fip-address", "203.0.113.9"), &stdout, &stderr); rc != 1 {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	if len(box.calls) != 0 {
		t.Fatalf("touched after an unreadable id: %v", box.calls)
	}
}

// STARK-and-soon: the adapter with an invented API cannot be picked.
func TestBuildProvider_StarkIsRefused(t *testing.T) {
	for _, dry := range []bool{true, false} {
		if _, err := buildProvider("stark", "", dry); err == nil || !strings.Contains(err.Error(), "not available") {
			t.Fatalf("dry=%v: err=%v", dry, err)
		}
	}
}

// F19: relay-health carries the per-address list, where the relay
// answered and caller_suspect; --probe-standby reaches the management
// leg; the way probes still target rec.PublicIP.
func TestRelayHealth_Addresses(t *testing.T) {
	box := &cliBox{users: map[string]bool{}, identity: true}
	common, fixRec := boxFixture(t, box.handler())
	withFakeProvider(t, &windowProvider{state: provider.ServerRunning})
	var sawStandby []bool
	prevM, prevW := relayHealthMgmt, healthProbeWays
	relayHealthMgmt = func(_ context.Context, _ provider.Provider, _ *provider.OperatorRecord, _ ed25519.PrivateKey, _ string, _ time.Duration, probeStandby bool) *mgmt.MgmtHealth {
		sawStandby = append(sawStandby, probeStandby)
		return &mgmt.MgmtHealth{State: mgmt.MgmtAnswers, AnsweredOn: "203.0.113.3", Addresses: []mgmt.AddressState{
			{IP: "203.0.113.1", Role: mgmt.RoleInUse, Mgmt: mgmt.AddrNoAnswer, Data: mgmt.AddrNoAnswer},
			{IP: "203.0.113.3", Role: mgmt.RoleServer, Mgmt: mgmt.AddrAnswers, Data: mgmt.AddrAnswers},
		}}
	}
	var wayIP net.IP
	healthProbeWays = func(_ context.Context, ip net.IP, _ []health.Way, _ health.WayProbeOpts) []health.WayResult {
		wayIP = ip
		return []health.WayResult{}
	}
	t.Cleanup(func() { relayHealthMgmt, healthProbeWays = prevM, prevW })

	out := runHealth(t, append([]string{"relay-health"}, common...))
	m, _ := out["management"].(map[string]any)
	if m == nil || m["answered_on"] != "203.0.113.3" || m["caller_suspect"] != false {
		t.Fatalf("management = %v", out["management"])
	}
	addrs, _ := m["addresses"].([]any)
	if len(addrs) != 2 {
		t.Fatalf("addresses = %v", m["addresses"])
	}
	if !wayIP.Equal(fixRec.PublicIP) {
		t.Errorf("ways probed %v, want the record's address %v", wayIP, fixRec.PublicIP)
	}
	runHealth(t, append([]string{"relay-health", "--probe-standby"}, common...))
	if len(sawStandby) != 2 || sawStandby[0] || !sawStandby[1] {
		t.Fatalf("probe-standby passed as %v", sawStandby)
	}
}
