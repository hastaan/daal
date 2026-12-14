package vultr

// account-audit --with-servers, Vultr half, through the real REST
// client against the fake API.

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

func vultrListed(t *testing.T, a *provider.AccountAudit, id string) provider.ListedServer {
	t.Helper()
	for _, s := range a.Servers {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("instance %s not listed: %+v", id, a.Servers)
	return provider.ListedServer{}
}

func vcents(t *testing.T, what string, got *int64, want int64) {
	t.Helper()
	if got == nil || *got != want {
		t.Errorf("%s = %v, want %d", what, got, want)
	}
}

func vunknown(t *testing.T, what string, got *int64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %d, want unknown", what, *got)
	}
}

func seedInstance(f *fakeVultr, id, label string, tags []string) *wireInstance {
	inst := &wireInstance{ID: id, Label: label, Status: "active", Plan: testPlan, Region: testRegion,
		MainIP: "78.141.10." + id[len(id)-1:], V6MainIP: "2001:db8::5", Tags: tags,
		DateCreated: "2026-11-19T10:02:11+00:00", Backups: "disabled"}
	f.instances[id] = inst
	return inst
}

func TestAuditServersVultr_CreatedAndPlanPrice(t *testing.T) {
	f := newFakeVultr(t)
	seedInstance(f, "inst-1", relayLabel(), []string{tagManagedBy, tagRelayPrefix + relayLabel(), "toolbox:iran-default"})
	a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !a.ServersListed || !a.PricingComplete || !a.LeftoversComplete || a.Currency != "USD" {
		t.Fatalf("flags = %+v", a)
	}
	got := vultrListed(t, a, "inst-1")
	if got.Created != "2026-11-19T10:02:11Z" {
		t.Errorf("created = %q", got.Created)
	}
	if got.ServerType != testPlan || got.Location != testRegion || got.PublicIP != "78.141.10.1" || got.PublicIPv6 != "2001:db8::5" {
		t.Errorf("identity = %+v", got)
	}
	if !got.DaalMarked || got.DaalRelay != relayLabel() || !got.DerivedName || !got.Provable {
		t.Errorf("ownership = %+v", got)
	}
	if got.Labels["managed-by"] != "daal-deploy" || got.Labels["daal-relay"] != relayLabel() || got.Labels["toolbox"] != "iran-default" {
		t.Errorf("labels = %v", got.Labels)
	}
	// /plans says monthly_cost 5.0 for testPlan.
	vcents(t, "server", got.PriceParts.Server, 500)
	vcents(t, "primary_ipv4", got.PriceParts.PrimaryIPv4, 0)
	vcents(t, "backups", got.PriceParts.Backups, 0)
	vcents(t, "monthly", got.MonthlyCents, 500)
	vcents(t, "saves", got.SavesCents, 500)
	if !got.PriceKnown || got.DeleteProtected || got.RebuildProtected || got.PrimaryIPv4ID != "" {
		t.Errorf("got %+v", got)
	}
	if got.AuditVerdict != string(provider.VerdictUnclaimed) || got.Claim != nil {
		t.Errorf("verdict %q claim %+v", got.AuditVerdict, got.Claim)
	}
}

func TestAuditServersVultr_BackupsMakeThePriceUnknown(t *testing.T) {
	f := newFakeVultr(t)
	seedInstance(f, "inst-1", "web-1", nil).Backups = "enabled"
	a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := vultrListed(t, a, "inst-1")
	if !got.Backups || got.PriceKnown {
		t.Fatalf("backups=%v price_known=%v", got.Backups, got.PriceKnown)
	}
	vunknown(t, "backups", got.PriceParts.Backups)
	vcents(t, "monthly (at least)", got.MonthlyCents, 500)
}

func TestAuditServersVultr_ReservedIPsAndBlocks(t *testing.T) {
	f := newFakeVultr(t)
	seedInstance(f, "inst-1", "web-1", nil)
	f.rips["rip-a"] = &wireReservedIP{ID: "rip-a", Region: testRegion, IPType: "v4", Subnet: "95.179.20.1", SubnetSize: 32, InstanceID: "inst-1"}
	f.rips["rip-b"] = &wireReservedIP{ID: "rip-b", Region: testRegion, IPType: "v4", Subnet: "95.179.20.2", SubnetSize: 32, Label: "mine"}
	f.blocks = []map[string]any{
		{"id": "blk-1", "cost": 2.5, "size_gb": 25, "region": testRegion, "attached_to_instance": "inst-1", "label": "data",
			"date_created": "2026-10-01T00:00:00+00:00"},
		{"id": "blk-2", "cost": 10, "size_gb": 100, "region": testRegion, "attached_to_instance": "", "label": "old",
			"date_created": "2026-10-01T00:00:00+00:00"},
	}
	a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := vultrListed(t, a, "inst-1")
	if !reflect.DeepEqual(got.VolumeIDs, []string{"blk-1"}) || !reflect.DeepEqual(got.FloatingIPIDs, []string{"rip-a"}) {
		t.Errorf("attachments: volumes %v reserved ips %v", got.VolumeIDs, got.FloatingIPIDs)
	}
	vcents(t, "volumes", got.PriceParts.Volumes, 250)
	vunknown(t, "floating_ips (attached reserved ip)", got.PriceParts.FloatingIPs)
	vcents(t, "saves", got.SavesCents, 500)

	if len(a.Leftovers) != 2 {
		t.Fatalf("leftovers = %+v", a.Leftovers)
	}
	for _, l := range a.Leftovers {
		switch l.Kind {
		case provider.LeftoverReservedIP:
			if l.ID != "rip-b" || l.Address != "95.179.20.2" || l.PriceKnown || l.MonthlyCents != nil {
				t.Errorf("reserved ip leftover = %+v (price unknown)", l)
			}
		case provider.LeftoverBlock:
			if l.ID != "blk-2" || l.SizeGB != 100 || l.Created != "2026-10-01T00:00:00Z" {
				t.Errorf("block leftover = %+v", l)
			}
			vcents(t, "block cost", l.MonthlyCents, 1000)
		default:
			t.Errorf("unexpected leftover %+v", l)
		}
	}
}

func TestAuditServersVultr_ClaimsAndOneInstanceRead(t *testing.T) {
	f := newFakeVultr(t)
	p, rec := mustProvision(t, f, mkOpts())
	other := seedInstance(f, "inst-9", "web-9", nil)
	addrRec := &provider.OperatorRecord{Provider: "vultr", PublicIP: net.ParseIP(other.MainIP)}
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()

	a, err := p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{addrRec, rec})
	if err != nil {
		t.Fatal(err)
	}
	if c := vultrListed(t, a, rec.ServerID).Claim; c == nil || c.By != provider.ClaimByID || c.RecordIndex != 1 {
		t.Errorf("relay's own instance claim = %+v", c)
	}
	if c := vultrListed(t, a, "inst-9").Claim; c == nil || c.By != provider.ClaimByAddress || c.RecordIndex != 0 {
		t.Errorf("address claim = %+v", c)
	}
	// Record without its id: the relay tag claims it.
	noID := *rec
	noID.ServerID = ""
	a, err = p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{&noID})
	if err != nil {
		t.Fatal(err)
	}
	if c := vultrListed(t, a, rec.ServerID).Claim; c == nil || c.By != provider.ClaimByRelay || c.RecordIndex != 0 {
		t.Errorf("relay claim = %+v", c)
	}

	n := 0
	f.mu.Lock()
	for _, c := range f.calls {
		if c == "GET /instances" {
			n++
		}
	}
	f.mu.Unlock()
	if n != 2 { // two audits above, one instance list each
		t.Errorf("GET /instances called %d times for two audits", n)
	}
}

// A record that names its own (gone) instance does not claim a plain
// instance at its old address: Vultr recycled the IPv4. A Daal-derived
// label, or a main IP that is a reserved IP, keeps the claim.
func TestAuditServersVultr_ARecycledAddressIsNoClaim(t *testing.T) {
	f := newFakeVultr(t)
	p := f.provider(t)
	other := seedInstance(f, "inst-9", "web-9", nil)
	named := &provider.OperatorRecord{Provider: "vultr", ServerID: "inst-gone", PublicIP: net.ParseIP(other.MainIP)}
	a, err := p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{named})
	if err != nil {
		t.Fatal(err)
	}
	if c := vultrListed(t, a, "inst-9").Claim; c != nil {
		t.Errorf("recycled address claim = %+v, want none", c)
	}
	// A Daal-derived label at that address is still claimed.
	f.mu.Lock()
	f.instances["inst-9"].Label = "daal-ewr-0011223344556677"
	f.mu.Unlock()
	a, err = p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{named})
	if err != nil {
		t.Fatal(err)
	}
	if c := vultrListed(t, a, "inst-9").Claim; c == nil || c.By != provider.ClaimByAddress {
		t.Errorf("marked instance at the address: claim = %+v", c)
	}
	// A record with a relay: a derived label of ANOTHER relay (built
	// from another device on the account) is that relay's, no claim; the
	// record's own derived label is claimed.
	withRelay := *named
	withRelay.PublisherPubKey, withRelay.Region = []byte("AAAAAAAAAAAAAAAA"), testRegion
	for label, want := range map[string]bool{
		derivedInstanceLabel([]byte("BBBBBBBBBBBBBBBB"), testRegion): false,
		derivedInstanceLabel(withRelay.PublisherPubKey, testRegion):  true,
	} {
		f.mu.Lock()
		f.instances["inst-9"].Label = label
		f.mu.Unlock()
		a, err = p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{&withRelay})
		if err != nil {
			t.Fatal(err)
		}
		if c := vultrListed(t, a, "inst-9").Claim; (c != nil && c.By == provider.ClaimByAddress) != want {
			t.Errorf("label %s at the address: claim = %+v, want claimed = %v", label, c, want)
		}
	}
	// A main IP that is a reserved IP was kept on the account: claimed.
	f.mu.Lock()
	f.instances["inst-9"].Label = "web-9"
	f.rips["rip-9"] = &wireReservedIP{ID: "rip-9", Region: testRegion, IPType: "v4", Subnet: other.MainIP, SubnetSize: 32, InstanceID: "inst-9"}
	f.mu.Unlock()
	a, err = p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{named})
	if err != nil {
		t.Fatal(err)
	}
	if got := vultrListed(t, a, "inst-9"); !got.IPv4Kept || got.Claim == nil || got.Claim.By != provider.ClaimByAddress {
		t.Errorf("reserved main ip: ipv4_kept = %v, claim = %+v", got.IPv4Kept, got.Claim)
	}
	f.mu.Lock()
	delete(f.rips, "rip-9")
	f.mu.Unlock()

	// A record with no instance id still claims by address.
	a, err = p.AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{{Provider: "vultr", PublicIP: net.ParseIP(other.MainIP)}})
	if err != nil {
		t.Fatal(err)
	}
	if c := vultrListed(t, a, "inst-9").Claim; c == nil || c.By != provider.ClaimByAddress {
		t.Errorf("record without an id: claim = %+v", c)
	}
}

func TestAuditServersVultr_ProvableFollowsTheSharedTable(t *testing.T) {
	for _, tc := range provablyDaalCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeVultr(t)
			seedInstance(f, "inst-1", tc.label, tc.tags)
			a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := vultrListed(t, a, "inst-1").Provable; got != tc.want {
				t.Fatalf("provable = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAuditServersVultr_FailuresAreTold(t *testing.T) {
	t.Run("instance list: an error, the text unchanged", func(t *testing.T) {
		f := newFakeVultr(t)
		f.failOn = func(method, path string) (int, bool) {
			return http.StatusTooManyRequests, method == http.MethodGet && path == "/instances"
		}
		a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
		if err == nil || a != nil {
			t.Fatalf("a=%v err=%v", a, err)
		}
		if !strings.Contains(err.Error(), "429") {
			t.Errorf("err = %v, want the provider's status in it", err)
		}
	})
	t.Run("plans: prices unknown, list whole", func(t *testing.T) {
		f := newFakeVultr(t)
		seedInstance(f, "inst-1", "web-1", nil)
		f.failOn = func(method, path string) (int, bool) { return 500, path == "/plans" }
		a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if a.PricingComplete || len(a.Warnings) == 0 {
			t.Fatalf("pricing_complete=%v warnings=%v", a.PricingComplete, a.Warnings)
		}
		vunknown(t, "monthly", vultrListed(t, a, "inst-1").MonthlyCents)
	})
	t.Run("blocks: leftovers incomplete", func(t *testing.T) {
		f := newFakeVultr(t)
		f.failOn = func(method, path string) (int, bool) { return 500, path == "/blocks" }
		a, err := f.provider(t).AuditAccountWithServers(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if a.LeftoversComplete {
			t.Fatal("leftovers_complete after a failed block list")
		}
		raw, _ := json.Marshal(a)
		if !strings.Contains(string(raw), `"servers":[]`) {
			t.Errorf("servers must be [] on an empty account: %s", raw)
		}
	})
}

// PlanPrice reads the same plan map; its answers are what they were.
func TestPlanPrice_FromThePlanMap(t *testing.T) {
	f := newFakeVultr(t)
	c := f.client()
	h, m, err := c.PlanPrice(context.Background(), "FRA", testPlan)
	if err != nil || m != 5.0 || h != 0.007 {
		t.Fatalf("h=%v m=%v err=%v", h, m, err)
	}
	if _, _, err := c.PlanPrice(context.Background(), "fra", "vc2-2c-4gb"); err == nil {
		t.Fatal("a plan not offered in the region was priced")
	}
	if _, _, err := c.PlanPrice(context.Background(), "fra", "nope"); err == nil {
		t.Fatal("an unknown plan was priced")
	}
}
