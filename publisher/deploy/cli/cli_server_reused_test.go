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
	if fake.releaseCalls != 0 {
		t.Fatal("addresses were released for a server another relay runs")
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
