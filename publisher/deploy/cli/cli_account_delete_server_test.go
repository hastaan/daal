package cli

// account-delete-server: the CLI half. The deciding is tested in each
// adapter (providers/*/delete_server_test.go). Here: the flags that
// must be there before anything is built, the pick handed to the
// adapter, and that every answer is a report with exit 0.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// fakeDeleterProvider records the pick it was handed.
type fakeDeleterProvider struct {
	*fakeAuditProvider
	rep      *provider.ReclaimReport
	err      error
	calls    int
	lastPick provider.ServerDeletePick
}

func (f *fakeDeleterProvider) DeleteAccountServer(_ context.Context, recs []*provider.OperatorRecord, pick provider.ServerDeletePick) (*provider.ReclaimReport, error) {
	f.calls++
	f.lastRecords = len(recs)
	f.lastPick = pick
	return f.rep, f.err
}

func deleteArgs(t *testing.T, extra ...string) []string {
	return append([]string{"account-delete-server", "--token-file", tokenFileFor(t),
		"--server-id", "58123401", "--expect-name", "web-1", "--expect-created", "2026-11-19T10:02:11Z"}, extra...)
}

func TestAccountDeleteServer_FlagErrorsExit2AndBuildNothing(t *testing.T) {
	prev := buildProviderFn
	built := 0
	buildProviderFn = func(string, string, bool) (providerFace, error) {
		built++
		return nil, errors.New("should not be reached")
	}
	t.Cleanup(func() { buildProviderFn = prev })
	tok := tokenFileFor(t)
	base := func(drop string, extra ...string) []string {
		all := map[string]string{"--token-file": tok, "--server-id": "1", "--expect-name": "web-1", "--expect-created": "2026-11-19T10:02:11Z"}
		args := []string{"account-delete-server"}
		for _, k := range []string{"--token-file", "--server-id", "--expect-name", "--expect-created"} {
			if k != drop {
				args = append(args, k, all[k])
			}
		}
		return append(args, extra...)
	}
	cases := map[string][]string{
		"missing --yes":                base(""),
		"empty --server-id":            base("--server-id", "--yes"),
		"empty --expect-name":          base("--expect-name", "--yes"),
		"empty --expect-created":       base("--expect-created", "--yes"),
		"missing --token-file":         base("--token-file", "--yes"),
		"blank --server-id":            append(base("--server-id", "--yes"), "--server-id", "  "),
		"--expect-created not RFC3339": append(base("--expect-created", "--yes"), "--expect-created", "2026-11-19 10:02"),
		"--expect-ipv4 not IPv4":       base("", "--yes", "--expect-ipv4", "2a01::1"),
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if rc := Run(args, &stdout, &stderr); rc != 2 {
				t.Fatalf("rc=%d, want 2 (stderr=%s)", rc, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q on a flag error", stdout.String())
			}
		})
	}
	if built != 0 {
		t.Fatalf("built a provider %d time(s) on a flag error", built)
	}
}

func TestAccountDeleteServer_HandsThePickToTheAdapter(t *testing.T) {
	rep := provider.NewReclaimReport("hetzner")
	rep.Add(provider.ReclaimOutcome{Kind: provider.KindServer, ID: "58123401", Name: "web-1", Deleted: true, Code: provider.ReclaimDeleted, Reason: "deleted"})
	rep.Add(provider.ReclaimOutcome{Kind: provider.KindFirewall, ID: "9", Name: "daal-relay-58123401", Deleted: true, Code: provider.ReclaimDeleted, Reason: "deleted"})
	rep.Warnf("primary_ip_left:777")
	f := &fakeDeleterProvider{fakeAuditProvider: &fakeAuditProvider{}, rep: rep}
	withFakeProvider(t, f)
	var stdout, stderr bytes.Buffer
	rc := Run(deleteArgs(t, "--yes", "--json", "--expect-ipv4", "203.0.113.7",
		"--claim-server-id", "1", "--claim-server-id", "2", "--claim-ip", "198.51.100.1"), &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, stderr.String())
	}
	want := provider.ServerDeletePick{ID: "58123401", ExpectName: "web-1",
		ExpectCreated: time.Date(2026, 11, 19, 10, 2, 11, 0, time.UTC), ExpectIPv4: "203.0.113.7",
		ClaimServerIDs: []string{"1", "2"}, ClaimIPs: []string{"198.51.100.1"}}
	got := f.lastPick
	if f.calls != 1 || got.ID != want.ID || got.ExpectName != want.ExpectName || !got.ExpectCreated.Equal(want.ExpectCreated) ||
		got.ExpectIPv4 != want.ExpectIPv4 || strings.Join(got.ClaimServerIDs, ",") != "1,2" || strings.Join(got.ClaimIPs, ",") != "198.51.100.1" {
		t.Fatalf("pick = %+v (calls %d), want %+v", got, f.calls, want)
	}
	var back provider.ReclaimReport
	if err := json.Unmarshal(stdout.Bytes(), &back); err != nil {
		t.Fatalf("stdout is not the report: %v\n%s", err, stdout.String())
	}
	if len(back.Outcomes) != 2 || back.Outcomes[0].Code != "deleted" || back.Outcomes[1].Kind != "firewall" ||
		len(back.Warnings) != 1 || back.Warnings[0] != "primary_ip_left:777" {
		t.Fatalf("report = %+v", back)
	}
}

// A refusal is the command working: exit 0, the code in the report.
func TestAccountDeleteServer_RefusalIsExit0(t *testing.T) {
	rep := provider.NewReclaimReport("hetzner")
	rep.Add(provider.ReclaimOutcome{Kind: provider.KindServer, ID: "58123401", Code: provider.ReclaimKeptChanged, Reason: "refused: renamed"})
	withFakeProvider(t, &fakeDeleterProvider{fakeAuditProvider: &fakeAuditProvider{}, rep: rep})
	var stdout, stderr bytes.Buffer
	if rc := Run(deleteArgs(t, "--yes", "--json"), &stdout, &stderr); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if !strings.Contains(stdout.String(), `"code": "kept_changed"`) {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

// An adapter error it did not foresee is still a refusal, not a crash.
func TestAccountDeleteServer_AdapterErrorIsAKeptOutcome(t *testing.T) {
	withFakeProvider(t, &fakeDeleterProvider{fakeAuditProvider: &fakeAuditProvider{}, err: errors.New("boom")})
	var stdout, stderr bytes.Buffer
	if rc := Run(deleteArgs(t, "--yes", "--json"), &stdout, &stderr); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	var back provider.ReclaimReport
	if err := json.Unmarshal(stdout.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Outcomes) != 1 || back.Outcomes[0].Deleted || back.Outcomes[0].Code != provider.ReclaimKeptListUnreadable {
		t.Fatalf("report = %+v", back)
	}
}

func TestAccountDeleteServer_AdapterWithoutTheVerbIsKeptUnsupported(t *testing.T) {
	withFakeProvider(t, &fakeAuditProvider{})
	var stdout, stderr bytes.Buffer
	if rc := Run(deleteArgs(t, "--yes", "--json"), &stdout, &stderr); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	if !strings.Contains(stdout.String(), `"code": "kept_unsupported"`) {
		t.Fatalf("stdout = %s", stdout.String())
	}
}

func TestAccountDeleteServer_UnreadableTokenOrRecordExits1(t *testing.T) {
	t.Run("record", func(t *testing.T) {
		f := &fakeDeleterProvider{fakeAuditProvider: &fakeAuditProvider{}, rep: provider.NewReclaimReport("hetzner")}
		withFakeProvider(t, f)
		var stdout, stderr bytes.Buffer
		if rc := Run(deleteArgs(t, "--yes", "--record-file", t.TempDir()+"/missing.json"), &stdout, &stderr); rc != 1 {
			t.Fatalf("rc=%d, want 1", rc)
		}
		if f.calls != 0 {
			t.Fatal("deleted with a record it could not read")
		}
	})
	t.Run("token", func(t *testing.T) {
		prev := buildProviderFn
		buildProviderFn = func(string, string, bool) (providerFace, error) { return nil, errors.New("read token: no such file") }
		t.Cleanup(func() { buildProviderFn = prev })
		var stdout, stderr bytes.Buffer
		if rc := Run(deleteArgs(t, "--yes"), &stdout, &stderr); rc != 1 {
			t.Fatalf("rc=%d, want 1", rc)
		}
	})
}

func TestAccountDeleteServer_IsDispatchedAndDocumented(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if rc := Run([]string{"account-delete-server"}, &stdout, &stderr); rc != 2 {
		t.Errorf("rc=%d, want 2", rc)
	}
	if !strings.Contains(stderr.String(), "--token-file") {
		t.Errorf("stderr does not name the required flags: %s", stderr.String())
	}
	if !strings.Contains(usage(), "account-delete-server") {
		t.Error("usage() does not document account-delete-server")
	}
}
