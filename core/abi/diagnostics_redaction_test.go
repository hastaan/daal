package abi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"daal/core/diagnostics"
	"daal/core/engine"
)

// The diagnostics report is what a person inside Iran copies and pastes
// into a messenger when something does not work. It must never carry the
// relay's address, its host name, a route's user id or password, a key, or
// the name of the network the phone is on.
//
// Before this test the only whole-report check was a grep over a sample
// file written by hand in May 2026. That sample does not change when the
// engine adds a field, so it could not catch a new leak. This test builds
// the report the app really exports (ExportDiagnostics, the same call the
// Status and Connection pages copy to the clipboard) from a real store
// that holds known secrets, and fails if any of them comes out.
//
// tools/check-diagnostics-redaction.sh runs it with DAAL_DIAG_REPORT_OUT
// set and greps the written report a second time, with its own patterns,
// so a leak has to get past two independent checks.

// Known values planted in the store. Each one is distinctive enough that
// finding it in the report can only mean it leaked.
const (
	redactHost     = "relay-7.leak-test.example.org"
	redactSNI      = "cover-9.leak-test.example.net"
	redactIP       = "203.0.113.77"
	redactPort     = "8443"
	redactUUID     = "5f1c0f3e-9a41-4f7b-8f55-0d5c3a1b2c9d"
	redactTrojanPW = "hunter2-very-secret-pw"
	redactShortID  = "a1b2c3d4"
	redactSSID     = "FamilyWifi-LEAKTEST-77"
	redactCarrier  = "MCI-LEAKTEST-77"
	redactErrToken = "token=abcdef0123456789"
	// A relay by IPv6 address (the documentation range) and a key in the
	// shape most keys take: 43 characters of URL-safe base64. Neither
	// shape was planted before, so the IPv6 and long-token scrubbers
	// could be switched off with this test still green.
	redactIPv6   = "2001:db8:77::7a"
	redactB64Key = "Lk7qWm2ZpR9xTb4NvC8yHd3JfG6sKa1EuYo5Xi0Pw-_"
)

// ipv6Shape is an IPv6 address in either the short form (with "::") or
// all eight groups. It does not match a clock time ("06:45:11").
const ipv6Shape = `\b[0-9a-fA-F]{1,4}(?::[0-9a-fA-F]{1,4})*::(?:[0-9a-fA-F]{1,4}(?::[0-9a-fA-F]{1,4})*)?|\b(?:[0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}\b`

func TestDiagnosticsReport_FromARealStoreCarriesNoSecrets(t *testing.T) {
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	c := mustCore()

	// Three routes as a person would paste them: one by host name with a
	// REALITY key, one by bare address with a password, one by IPv6
	// address.
	vless := "vless://" + redactUUID + "@" + redactHost + ":443?security=reality&pbk=" + testPBK +
		"&sid=" + redactShortID + "&sni=" + redactSNI + "#Home"
	trojan := "trojan://" + redactTrojanPW + "@" + redactIP + ":" + redactPort + "?sni=" + redactSNI + "#Aunt"
	trojan6 := "trojan://" + redactTrojanPW + "@[" + redactIPv6 + "]:" + redactPort + "?sni=" + redactSNI + "#Uncle"
	pasteAndTrust(t, vless)
	pasteAndTrust(t, trojan)
	pasteAndTrust(t, trojan6)
	rows := pastedRows(t)
	if len(rows) != 3 {
		t.Fatalf("premise: want 3 pasted routes in the store, have %d", len(rows))
	}

	// The network the phone is on.
	if _, err := NetworkChanged("wifi", redactCarrier, redactSSID); err != nil {
		t.Fatalf("NetworkChanged: %v", err)
	}

	// The phone's own sharing key: its fingerprint is an identity.
	if _, err := loadOrCreateIdentity(c); err != nil {
		t.Fatalf("share identity: %v", err)
	}
	ownFP := ownShareFingerprint(c)
	if ownFP == "" {
		t.Fatal("premise: the phone has no sharing key fingerprint")
	}

	// A connect that fails with the relay's address in the error, the
	// way a real dial error reads, so the failure paths (route health,
	// the last error list) have something to leak.
	stub, ok := c.driver.(*engine.Stub)
	if !ok {
		t.Skipf("driver is %T, not the stub", c.driver)
	}
	dialErr := &net.OpError{Op: "dial", Net: "tcp",
		Addr: &net.TCPAddr{IP: net.ParseIP(redactIP), Port: 8443}, Err: context.DeadlineExceeded}
	for _, r := range rows {
		stub.InjectProof(failedProof(dialErr, diagnostics.PhaseHandshake, false, true))
		_ = SetRoute(r.RouteID)
	}
	noteExportError("engine_subscription_list", fmt.Errorf(
		"dial tcp %s:%s: connection refused (host %s, sni %s, uuid %s, password=%q, from https://%s/pack?%s; "+
			"then dial tcp [%s]:%s and %s: no route; key %s)",
		redactIP, redactPort, redactHost, redactSNI, redactUUID, redactTrojanPW, redactHost, redactErrToken,
		redactIPv6, redactPort, redactIPv6, redactB64Key))

	report, err := ExportDiagnostics()
	if err != nil {
		t.Fatalf("ExportDiagnostics: %v", err)
	}
	if !json.Valid([]byte(report)) {
		t.Fatalf("the report is not JSON: %s", report)
	}

	planted := []string{
		redactHost, redactSNI, redactIP, redactUUID, redactTrojanPW, redactShortID,
		redactSSID, redactCarrier, redactErrToken, testPBK, ownFP, redactIPv6, redactB64Key,
		// Parts that still identify the relay on their own.
		"leak-test.example.org", "leak-test.example.net", strings.ToLower(ownFP),
	}
	if out := os.Getenv("DAAL_DIAG_REPORT_OUT"); out != "" {
		if err := os.MkdirAll(out, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "report.json"), []byte(report+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "planted.txt"), []byte(strings.Join(planted, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// The planted failures must have reached the report. If the error
	// list or the failure path changes shape, an empty report would pass
	// every check below with nothing in it that could leak.
	var got struct {
		RecentErrors []struct {
			Text string `json:"text"`
		} `json:"recent_errors"`
		RouteHealth []struct {
			RouteID string `json:"route_id"`
		} `json:"route_health"`
		CurrentNetworkID string `json:"current_network_id"`
	}
	if err := json.Unmarshal([]byte(report), &got); err != nil {
		t.Fatalf("decode the report: %v", err)
	}
	scrubbedErr := false
	for _, e := range got.RecentErrors {
		if strings.Contains(e.Text, "<addr>") && strings.Contains(e.Text, "<redacted>") {
			scrubbedErr = true
		}
	}
	if !scrubbedErr {
		t.Errorf("premise: the planted error is not in recent_errors (scrubbed): %+v", got.RecentErrors)
	}
	inHealth := map[string]bool{}
	for _, h := range got.RouteHealth {
		inHealth[h.RouteID] = true
	}
	for _, r := range rows {
		if !inHealth[r.RouteID] {
			t.Errorf("premise: route %s that failed is not in route_health", r.RouteID)
		}
	}
	if got.CurrentNetworkID == "" {
		t.Error("premise: current_network_id is empty after NetworkChanged")
	}

	for _, p := range planted {
		if strings.Contains(report, p) {
			t.Errorf("the report carries %q", p)
		}
	}
	// Generic shapes, for values this test did not think to plant.
	for name, re := range map[string]*regexp.Regexp{
		"an IPv4 address":     regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`),
		"a UUID":              regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`),
		"32 or more hex":      regexp.MustCompile(`[0-9a-fA-F]{32}`),
		"a URL":               regexp.MustCompile(`[a-z0-9]+://`),
		"a host name example": regexp.MustCompile(`example\.(?:org|net|com)`),
		// Keep in step with FORBIDDEN in tools/check-diagnostics-redaction.sh.
		"an IPv6 address": regexp.MustCompile(ipv6Shape),
	} {
		if m := re.FindString(report); m != "" {
			t.Errorf("the report carries %s: %q", name, m)
		}
	}
	if t.Failed() {
		t.Logf("report: %s", report)
	}
}
