package cli

// account-audit --with-servers: the CLI half. The listing itself is
// tested in each adapter (providers/*/audit_servers_test.go); here, the
// flag's three paths and the wire shape, pinned by a golden file the
// app's bridge also reads (its round-trip test parses it).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// -update-account-golden rewrites testdata/account_audit_with_servers.golden.json.
// Read the diff: the file is the wire contract with the app.
var updateAccountGolden = flag.Bool("update-account-golden", false,
	"rewrite testdata/account_audit_with_servers.golden.json")

const accountServersGolden = "testdata/account_audit_with_servers.golden.json"

// fakeListerProvider is an auditor that can also list servers.
type fakeListerProvider struct {
	*fakeAuditProvider
	listed    *provider.AccountAudit
	listErr   error
	listCalls int
}

func (f *fakeListerProvider) AuditAccountWithServers(_ context.Context, recs []*provider.OperatorRecord) (*provider.AccountAudit, error) {
	f.listCalls++
	f.lastRecords = len(recs)
	return f.listed, f.listErr
}

// goldenServerAudit is the spec's example, plus a server that is not
// Daal's with unknown parts, and one leftover of each Hetzner kind.
func goldenServerAudit() *provider.AccountAudit {
	a := provider.NewAccountAudit("hetzner", time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC))
	a.ServerListComplete = true
	a.Known = []provider.KnownRelay{{Relay: "daal-fsn1-0011223344556677", RecordServerID: "58123401",
		LiveServerID: "58123401", Region: "fsn1", RecordIndex: 0}}
	a.Add(provider.AuditedResource{Kind: provider.KindServer, ID: "58123401", Name: "daal-fsn1-0011223344556677",
		Relay: "daal-fsn1-0011223344556677", Verdict: provider.VerdictInUse, Reason: "a record you supplied claims this relay",
		Billing: true, Address: "203.0.113.7"})
	a.Add(provider.AuditedResource{Kind: provider.KindFloatingIP, ID: "888", Name: "daal-fip-888",
		Relay: "daal-fsn1-0011223344556677", Verdict: provider.VerdictInUse, Reason: "attached to server 58123401 and answering on it",
		Billing: true, Address: "198.51.100.8"})
	a.ServersListed, a.LeftoversComplete, a.PricingComplete, a.Currency = true, true, true, "EUR"
	a.Servers = []provider.ListedServer{
		{
			ID: "58123401", Name: "daal-fsn1-0011223344556677", Status: "running", ServerType: "cx22", Location: "fsn1",
			PublicIP: "203.0.113.7", PublicIPv6: "2a01:4f8:c0c:1::", Created: "2026-11-19T10:02:11Z",
			Labels:     map[string]string{"managed-by": "daal-deploy", "daal-relay": "daal-fsn1-0011223344556677"},
			DaalMarked: true, DaalRelay: "daal-fsn1-0011223344556677", DerivedName: true, Provable: true,
			PrimaryIPv4ID: "777", PrimaryIPv4AutoDelete: true, FloatingIPIDs: []string{"888"},
			PriceParts: provider.PriceParts{Server: provider.Cents(399), PrimaryIPv4: provider.Cents(60),
				Backups: provider.Cents(0), Volumes: provider.Cents(0), FloatingIPs: provider.Cents(60)},
			Claim: &provider.ServerClaim{By: provider.ClaimByID, RecordIndex: 0}, AuditVerdict: string(provider.VerdictInUse),
		},
		{
			ID: "60000002", Name: "web-1", Status: "off", ServerType: "cx11", Location: "nbg1",
			PublicIP: "198.51.100.20", Created: "2025-03-02T08:00:00Z", Labels: map[string]string{"env": "old"},
			DeleteProtected: true, Backups: true, PrimaryIPv4ID: "778", VolumeIDs: []string{"31"},
			PriceParts: provider.PriceParts{Server: provider.Cents(329), PrimaryIPv4: provider.Cents(60),
				Backups: provider.Cents(66), Volumes: nil, FloatingIPs: provider.Cents(0)},
		},
	}
	a.Servers[0].Finish(true, true)
	a.Servers[1].Finish(false, true)
	a.Leftovers = []provider.Leftover{
		{Kind: provider.LeftoverFloatingIP, ID: "889", Name: "daal-fip-889", Location: "fsn1", Address: "198.51.100.9",
			Created: "2026-10-01T00:00:00Z", DaalMarked: true, DaalRelay: "daal-hel1-8899aabbccddeeff",
			MonthlyCents: provider.Cents(357), PriceKnown: true, AuditVerdict: string(provider.VerdictOrphan), Reclaimable: true},
		{Kind: provider.LeftoverPrimaryIP, ID: "999", Name: "primary_ip-999", Location: "nbg1", Address: "198.51.100.4",
			Created: "2026-10-01T00:00:00Z", MonthlyCents: provider.Cents(60), PriceKnown: true},
		{Kind: provider.LeftoverVolume, ID: "32", Name: "old", Location: "fsn1", SizeGB: 50,
			Created: "2026-10-01T00:00:00Z"},
	}
	return a
}

func runAudit(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := Run(append([]string{"account-audit", "--token-file", tokenFileFor(t)}, args...), &stdout, &stderr)
	return rc, stdout.String(), stderr.String()
}

func TestAccountAudit_WithServersGolden(t *testing.T) {
	f := &fakeListerProvider{fakeAuditProvider: &fakeAuditProvider{}, listed: goldenServerAudit()}
	withFakeProvider(t, f)
	rc, out, errs := runAudit(t, "--with-servers", "--json")
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, errs)
	}
	if f.listCalls != 1 {
		t.Fatalf("lister called %d times", f.listCalls)
	}
	path := filepath.FromSlash(accountServersGolden)
	if *updateAccountGolden {
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (regenerate with -update-account-golden)", path, err)
	}
	if out != string(want) {
		t.Fatalf("--with-servers JSON differs from %s (regenerate with -update-account-golden and read the diff):\n%s", path, out)
	}
	// Spot checks on the golden itself, so a regenerated file cannot
	// quietly lose what the app depends on.
	for _, must := range []string{`"servers_listed": true`, `"monthly_cents": 519`, `"saves_cents": 459`,
		`"volumes": null`, `"claim": null`, `"price_known": false`, `"leftovers": [`, `"floating_ip_ids": []`} {
		if !strings.Contains(out, must) {
			t.Errorf("golden lacks %s", must)
		}
	}
}

// An adapter that cannot list servers still audits, says so, and does
// not pretend: servers_listed is absent (false), not an empty list.
func TestAccountAudit_WithServersOnAnAdapterWithoutTheList(t *testing.T) {
	withFakeProvider(t, &fakeAuditProvider{audit: auditWithOneOrphan()})
	rc, out, errs := runAudit(t, "--with-servers", "--json")
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, errs)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"servers_listed", "servers", "leftovers"} {
		if _, ok := m[k]; ok {
			t.Errorf("%q present from an adapter that cannot list servers", k)
		}
	}
	if !strings.Contains(string(m["warnings"]), "servers not listed for this provider") {
		t.Errorf("warnings = %s", m["warnings"])
	}
}

// A server list that cannot be read fails the verb, and the provider's
// words reach stderr unchanged so the app can still classify them.
func TestAccountAudit_WithServersUnreadableListExits1(t *testing.T) {
	f := &fakeListerProvider{fakeAuditProvider: &fakeAuditProvider{}, listErr: errors.New("hcloud: unable to authenticate (unauthorized, 401)")}
	withFakeProvider(t, f)
	rc, out, errs := runAudit(t, "--with-servers", "--json")
	if rc != 1 {
		t.Fatalf("rc=%d, want 1", rc)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
	if !strings.Contains(errs, "hcloud: unable to authenticate (unauthorized, 401)") {
		t.Errorf("stderr = %q", errs)
	}
}

// Without the flag nothing changes: the plain audit, no lister call.
func TestAccountAudit_WithoutTheFlagTheListIsNotRead(t *testing.T) {
	f := &fakeListerProvider{fakeAuditProvider: &fakeAuditProvider{audit: auditWithOneOrphan()}, listed: goldenServerAudit()}
	withFakeProvider(t, f)
	rc, out, _ := runAudit(t, "--json")
	if rc != 0 || f.listCalls != 0 {
		t.Fatalf("rc=%d lister calls=%d", rc, f.listCalls)
	}
	if strings.Contains(out, "servers_listed") {
		t.Errorf("plain audit carries the server list: %s", out)
	}
}

func TestAccountAudit_WithServersProse(t *testing.T) {
	withFakeProvider(t, &fakeListerProvider{fakeAuditProvider: &fakeAuditProvider{}, listed: goldenServerAudit()})
	rc, out, errs := runAudit(t, "--with-servers")
	if rc != 0 {
		t.Fatalf("rc=%d stderr=%s", rc, errs)
	}
	for _, want := range []string{"servers on the account (2), monthly EUR", "58123401", "5.19", "at least 4.55",
		"claimed by record 0 (by id)", "primary_ip-999", "0.60", "volume", "?"} {
		if !strings.Contains(out, want) {
			t.Errorf("prose lacks %q:\n%s", want, out)
		}
	}
}
