package cli

// Exit 8: the record's server now carries daal-uses for another relay.
// decommission and reprovision refuse with nothing deleted, and the
// first stderr line names the server so the app can say which.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

type fakeReprovisionProvider struct {
	providerFace
	err   error
	calls int
}

func (f *fakeReprovisionProvider) Reprovision(_ context.Context, _ *provider.OperatorRecord, _ provider.ReprovisionOpts) error {
	f.calls++
	return f.err
}

func TestDecommission_ServerReusedExits8(t *testing.T) {
	rep := provider.NewDecommissionReport("hetzner", "12345")
	rep.Preserve("server:12345")
	fake := &fakeReleasingProvider{report: rep,
		err: fmt.Errorf("hetzner: %w: server 12345 is marked daal-uses=daal-hel1-0011223344556677", provider.ErrServerReused)}
	fake.addrs = []provider.AddressOutcome{
		{ID: "fip-1", IP: "203.0.113.9", Code: provider.AddrStillAttached, Error: "attached to server 12345"},
		{ID: "fip-2", IP: "203.0.113.10", Code: provider.AddrReleased, Released: true},
	}
	withFakeProvider(t, fake)
	recordFile, tokenFile := writeRecordWithFIP(t, "fip-1")
	var stdout, stderr bytes.Buffer
	rc := Run([]string{"decommission", "--record-file", recordFile, "--token-file", tokenFile, "--json", "--release-addresses"}, &stdout, &stderr)
	if rc != 8 {
		t.Fatalf("rc=%d, want 8; stderr=%s", rc, stderr.String())
	}
	if first := strings.SplitN(stderr.String(), "\n", 2)[0]; first != "server_reused: 12345 now runs another relay" {
		t.Fatalf("first stderr line = %q", first)
	}
	var got provider.DecommissionReport
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("the report still prints: %v", err)
	}
	if got.ServerDeleted {
		t.Fatal("report says the server is deleted")
	}
	// This relay runs nowhere now, so its own reserved addresses are
	// given back, but only ones attached to NO server: "" as the
	// deleted server makes one attached to the taken-over server (or
	// any other) still_attached. Without this the address bills on
	// after the app forgets the relay.
	if fake.releaseCalls != 1 || fake.releasedFor[0] != "" {
		t.Fatalf("release calls = %d for %q, want one with no deleted server", fake.releaseCalls, fake.releasedFor)
	}
	if got.Addresses == nil || len(*got.Addresses) != 2 {
		t.Fatalf("the report must list the addresses: %+v", got.Addresses)
	}
}

// A plain read failure before the delete is no take-over: exit 1, and
// the report does not say another relay runs the server.
func TestDecommission_ReadFailureIsNotReused(t *testing.T) {
	rep := provider.NewDecommissionReport("hetzner", "12345")
	fake := &fakeReleasingProvider{report: rep, err: fmt.Errorf("hetzner: read server 12345 before deleting it: 503")}
	withFakeProvider(t, fake)
	recordFile, tokenFile := writeRecordWithFIP(t, "fip-1")
	var stdout, stderr bytes.Buffer
	rc := Run([]string{"decommission", "--record-file", recordFile, "--token-file", tokenFile, "--json", "--release-addresses"}, &stdout, &stderr)
	if rc != 1 {
		t.Fatalf("rc=%d, want 1", rc)
	}
	if fake.releaseCalls != 0 {
		t.Fatal("addresses released while the server may still be this relay's")
	}
	if strings.Contains(stderr.String(), "server_reused") {
		t.Fatalf("a read failure reported as reused: %s", stderr.String())
	}
}

func TestReprovision_ServerReusedExits8(t *testing.T) {
	fake := &fakeReprovisionProvider{err: fmt.Errorf("hetzner: %w: server 12345", provider.ErrServerReused)}
	withFakeProvider(t, fake)
	recordFile, tokenFile := writeDecommissionFixture(t)
	rec, err := readRecord(recordFile)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	rc := Run([]string{"reprovision", "--record-file", recordFile, "--token-file", tokenFile}, &stdout, &stderr)
	if rc != 8 {
		t.Fatalf("rc=%d, want 8; stderr=%s", rc, stderr.String())
	}
	want := "server_reused: " + rec.ServerID + " now runs another relay"
	if first := strings.SplitN(stderr.String(), "\n", 2)[0]; first != want {
		t.Fatalf("first stderr line = %q, want %q", first, want)
	}
	if stdout.Len() != 0 {
		t.Fatalf("a refused reprovision emitted a record: %s", stdout.String())
	}
	// Any other error is still exit 1.
	fake.err = fmt.Errorf("hetzner: delete during reprovision: 503")
	if rc := Run([]string{"reprovision", "--record-file", recordFile, "--token-file", tokenFile}, &stdout, &stderr); rc != 1 {
		t.Fatalf("plain error rc=%d, want 1", rc)
	}
}
