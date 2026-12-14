package hetzner

// account-audit --with-servers, Hetzner half: every server on the
// account with its price, and the paid things attached to nothing.
//
// Money is the part that must not be approximately right. Every price
// below is worked out by hand from the seeded price list, in cents,
// rounded half up.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

var listCreated = time.Date(2026, 11, 19, 10, 2, 11, 0, time.UTC)

// seedPricing is a price list shaped like Hetzner's: gross EUR strings.
func seedPricing(f *fakeClient) {
	f.pricing = &AccountPricing{
		Currency: "EUR",
		PrimaryIPMonthly: map[string]map[string]string{
			"ipv4": {"fsn1": "0.6000", "nbg1": "0.6000", "hel1": "0.6000"},
			"ipv6": {"fsn1": "0.0000"},
		},
		FloatingIPMonthly: map[string]map[string]string{
			"ipv4": {"fsn1": "3.5700", "hel1": "3.5700"},
			"ipv6": {"fsn1": "1.1900"},
		},
		BackupPercentage:   "20.00",
		VolumePerGBMonthly: "0.0440",
	}
}

// seedListedServer plants a server with the facts the list reads.
func (f *fakeClient) seedListedServer(id, name, loc, gross string, labels map[string]string) *ServerInfo {
	s := f.seedServer(id, name, loc, labels)
	f.mu.Lock()
	defer f.mu.Unlock()
	s.Location = loc
	s.Created = listCreated
	s.TypeMonthlyGross = gross
	s.Currency = "EUR"
	return s
}

func auditWithServers(t *testing.T, f *fakeClient, recs ...*provider.OperatorRecord) *provider.AccountAudit {
	t.Helper()
	a, err := New(f).AuditAccountWithServers(context.Background(), recs)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func listed(t *testing.T, a *provider.AccountAudit, id string) provider.ListedServer {
	t.Helper()
	for _, s := range a.Servers {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("server %s not listed: %+v", id, a.Servers)
	return provider.ListedServer{}
}

func leftover(a *provider.AccountAudit, kind, id string) *provider.Leftover {
	for i := range a.Leftovers {
		if a.Leftovers[i].Kind == kind && a.Leftovers[i].ID == id {
			return &a.Leftovers[i]
		}
	}
	return nil
}

func cents(t *testing.T, what string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s = unknown, want %d", what, want)
		return
	}
	if *got != want {
		t.Errorf("%s = %d, want %d", what, *got, want)
	}
}

func unknown(t *testing.T, what string, got *int64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s = %d, want unknown (null)", what, *got)
	}
}

func TestAuditServers_FieldsEmitted(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("58123401", relayA(), "fsn1", "3.9900", ownedLabels(relayA()))
	s.PublicIP = net.ParseIP("203.0.113.7")
	s.PublicIPv6 = net.ParseIP("2a01:4f8:c0c:1::")
	s.PrimaryIPv4ID = "777"
	s.FloatingIPIDs = []string{"888"}
	f.primaryIPs = []PrimaryIPInfo{{ID: "777", Type: "ipv4", AssigneeID: "58123401", AutoDelete: true, Location: "fsn1"}}
	f.seedFIP("888", "198.51.100.8", "fsn1", "58123401", ownedLabels(relayA()))

	a := auditWithServers(t, f, recordFor(pubKeyA, "fsn1", "58123401"))
	if !a.ServersListed || !a.PricingComplete || !a.LeftoversComplete || a.Currency != "EUR" {
		t.Fatalf("flags: listed=%v pricing=%v leftovers=%v currency=%q", a.ServersListed, a.PricingComplete, a.LeftoversComplete, a.Currency)
	}
	got := listed(t, a, "58123401")
	if got.Name != relayA() || got.Status != "running" || got.ServerType != "cx22" || got.Location != "fsn1" ||
		got.PublicIP != "203.0.113.7" || got.PublicIPv6 != "2a01:4f8:c0c:1::" || got.Created != "2026-11-19T10:02:11Z" {
		t.Errorf("identity fields = %+v", got)
	}
	if !got.DaalMarked || got.DaalRelay != relayA() || got.DaalUses != "" || !got.DerivedName || !got.Provable {
		t.Errorf("ownership fields = %+v", got)
	}
	if got.PrimaryIPv4ID != "777" || !got.PrimaryIPv4AutoDelete || !reflect.DeepEqual(got.FloatingIPIDs, []string{"888"}) {
		t.Errorf("attachments = %+v", got)
	}
	// 3.99 + 0.60 + 3.57 = 8.16; deleting it saves 3.99 + 0.60.
	cents(t, "server", got.PriceParts.Server, 399)
	cents(t, "primary_ipv4", got.PriceParts.PrimaryIPv4, 60)
	cents(t, "backups", got.PriceParts.Backups, 0)
	cents(t, "volumes", got.PriceParts.Volumes, 0)
	cents(t, "floating_ips", got.PriceParts.FloatingIPs, 357)
	cents(t, "monthly", got.MonthlyCents, 816)
	cents(t, "saves", got.SavesCents, 459)
	if !got.PriceKnown {
		t.Error("every part is known")
	}
	if got.Claim == nil || got.Claim.By != provider.ClaimByID || got.Claim.RecordIndex != 0 {
		t.Errorf("claim = %+v", got.Claim)
	}
	if got.AuditVerdict != string(provider.VerdictInUse) {
		t.Errorf("audit_verdict = %q", got.AuditVerdict)
	}

	// Every key of the wire shape is there.
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Servers []map[string]any `json:"servers"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"id", "name", "status", "server_type", "location", "public_ip", "public_ipv6", "created",
		"labels", "daal_marked", "daal_relay", "daal_uses", "derived_name", "provable", "delete_protected",
		"rebuild_protected", "backups", "primary_ipv4_id", "primary_ipv4_auto_delete", "floating_ip_ids", "volume_ids",
		"monthly_cents", "price_known", "price_parts", "saves_cents", "claim", "audit_verdict"} {
		if _, ok := wire.Servers[0][k]; !ok {
			t.Errorf("servers[0] has no %q", k)
		}
	}
}

func TestAuditServers_EmptyListsAreNeverNull(t *testing.T) {
	f := newFake()
	seedPricing(f)
	raw, err := json.Marshal(auditWithServers(t, f))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	for _, k := range []string{"servers", "leftovers"} {
		if string(m[k]) != "[]" {
			t.Errorf("%s = %s, want []", k, m[k])
		}
	}

	f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	raw, _ = json.Marshal(auditWithServers(t, f))
	var wire struct {
		Servers []map[string]json.RawMessage `json:"servers"`
	}
	_ = json.Unmarshal(raw, &wire)
	for _, k := range []string{"floating_ip_ids", "volume_ids"} {
		if string(wire.Servers[0][k]) != "[]" {
			t.Errorf("%s = %s, want []", k, wire.Servers[0][k])
		}
	}
	if string(wire.Servers[0]["labels"]) != "{}" {
		t.Errorf("labels = %s, want {}", wire.Servers[0]["labels"])
	}
	if string(wire.Servers[0]["claim"]) != "null" {
		t.Errorf("claim = %s, want null", wire.Servers[0]["claim"])
	}
}

// A retired type has no entry in the price list's server types any
// more, but the server object still carries its price.
func TestAuditServers_RetiredTypePricedFromTheServerObject(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "old-box", "nbg1", "3.2900", nil)
	s.ServerType = "cx11"
	got := listed(t, auditWithServers(t, f), "10")
	cents(t, "server", got.PriceParts.Server, 329)
}

func TestAuditServers_PrimaryIPv4Added(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "web-1", "hel1", "3.9900", nil)
	s.PrimaryIPv4ID = "5"
	f.primaryIPs = []PrimaryIPInfo{{ID: "5", Type: "ipv4", AssigneeID: "10", AutoDelete: true, Location: "hel1"}}
	got := listed(t, auditWithServers(t, f), "10")
	cents(t, "primary_ipv4", got.PriceParts.PrimaryIPv4, 60)
	cents(t, "monthly", got.MonthlyCents, 459)
	cents(t, "saves", got.SavesCents, 459)
}

func TestAuditServers_BackupsPercentage(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "web-1", "fsn1", "4.5100", nil)
	s.BackupsOn = true
	got := listed(t, auditWithServers(t, f), "10")
	// 4.51 × 20 / 100 = 0.902 -> 90 cents.
	cents(t, "backups", got.PriceParts.Backups, 90)
	cents(t, "monthly", got.MonthlyCents, 541)
	cents(t, "saves", got.SavesCents, 541)
	if !got.Backups {
		t.Error("backups flag lost")
	}

	// Half up, exactly: 4.5250 × 20% = 0.905 -> 91 cents (a float
	// would give 0.90499999… and round down).
	f.servers["10"].TypeMonthlyGross = "4.5250"
	got = listed(t, auditWithServers(t, f), "10")
	cents(t, "backups at the half", got.PriceParts.Backups, 91)
	cents(t, "server at the half", got.PriceParts.Server, 453)
}

func TestAuditServers_VolumeSizeTimesPerGB(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	s.VolumeIDs = []string{"31", "32"}
	s.VolumeSizesGB = []int{0, 0} // the server answer names volumes by id only
	f.volumes = []VolumeInfo{
		{ID: "31", SizeGB: 10, ServerID: "10", Location: "fsn1"},
		{ID: "32", SizeGB: 25, ServerID: "10", Location: "fsn1"},
	}
	got := listed(t, auditWithServers(t, f), "10")
	// (10 + 25) × 0.044 = 1.54
	cents(t, "volumes", got.PriceParts.Volumes, 154)
	// Volumes keep billing after the server is deleted.
	cents(t, "saves", got.SavesCents, 399)
	if !reflect.DeepEqual(got.VolumeIDs, []string{"31", "32"}) {
		t.Errorf("volume ids = %v", got.VolumeIDs)
	}
}

// An attached floating IP is part of what the server costs, but it
// keeps billing when only the server is deleted.
func TestAuditServers_AttachedFloatingIPPricedButNotSaved(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "web-1", "hel1", "3.9900", nil)
	s.FloatingIPIDs = []string{"fip-9"}
	f.seedFIP("fip-9", "198.51.100.9", "hel1", "10", nil)
	got := listed(t, auditWithServers(t, f), "10")
	cents(t, "floating_ips", got.PriceParts.FloatingIPs, 357)
	cents(t, "monthly", got.MonthlyCents, 756)
	cents(t, "saves", got.SavesCents, 399)
}

func TestAuditServers_PrimaryIPKeptOnDeleteIsNotSaved(t *testing.T) {
	f := newFake()
	seedPricing(f)
	s := f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	s.PrimaryIPv4ID = "5"
	f.primaryIPs = []PrimaryIPInfo{{ID: "5", Type: "ipv4", AssigneeID: "10", AutoDelete: false, Location: "fsn1"}}
	got := listed(t, auditWithServers(t, f), "10")
	if got.PrimaryIPv4AutoDelete {
		t.Fatal("auto_delete is false on the primary IP")
	}
	cents(t, "monthly", got.MonthlyCents, 459)
	cents(t, "saves", got.SavesCents, 399)
}

func TestAuditServers_PriceListFailureKeepsTheServerPart(t *testing.T) {
	f := newFake()
	f.failPricing = errors.New("503 from /pricing")
	s := f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	s.PrimaryIPv4ID = "5"
	s.BackupsOn = true
	f.primaryIPs = []PrimaryIPInfo{{ID: "5", Type: "ipv4", AssigneeID: "10", AutoDelete: true, Location: "fsn1"}}
	a := auditWithServers(t, f)
	if a.PricingComplete {
		t.Fatal("pricing_complete with no price list")
	}
	if len(a.Warnings) == 0 {
		t.Fatal("no warning for the missing price list")
	}
	got := listed(t, a, "10")
	cents(t, "server", got.PriceParts.Server, 399)
	unknown(t, "primary_ipv4", got.PriceParts.PrimaryIPv4)
	unknown(t, "backups", got.PriceParts.Backups)
	if got.PriceKnown {
		t.Error("price_known with unknown parts")
	}
	cents(t, "monthly (at least)", got.MonthlyCents, 399)
	// The backups and the primary IPv4 go with the server, and their
	// price is unknown: the saving is unknown, never stated short.
	unknown(t, "saves", got.SavesCents)

	t.Run("no server price at all", func(t *testing.T) {
		f.servers["10"].TypeMonthlyGross = ""
		got := listed(t, auditWithServers(t, f), "10")
		unknown(t, "monthly", got.MonthlyCents)
		unknown(t, "saves", got.SavesCents)
	})
}

func TestAuditServers_Leftovers(t *testing.T) {
	f := newFake()
	seedPricing(f)
	f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	f.primaryIPs = []PrimaryIPInfo{
		{ID: "1", Name: "primary_ip-1", Type: "ipv4", AssigneeID: "10", Location: "fsn1"},                                      // assigned
		{ID: "2", Name: "primary_ip-2", Type: "ipv4", Location: "nbg1", IP: net.ParseIP("198.51.100.4"), Created: listCreated}, // LEFT
		{ID: "3", Name: "primary_ip-3", Type: "ipv6", Location: "nbg1"},                                                        // free
	}
	f.volumes = []VolumeInfo{
		{ID: "31", Name: "data", SizeGB: 10, ServerID: "10", Location: "fsn1"},
		{ID: "32", Name: "old", SizeGB: 50, Location: "fsn1"}, // LEFT
	}
	f.seedFIP("fip-a", "198.51.100.10", "fsn1", "10", nil)                 // attached
	f.seedFIP("fip-b", "198.51.100.11", "fsn1", "", nil)                   // LEFT, unlabelled
	f.seedFIP("fip-c", "198.51.100.12", "hel1", "", ownedLabels(relayB())) // LEFT, Daal orphan

	a := auditWithServers(t, f)
	if len(a.Leftovers) != 4 {
		t.Fatalf("leftovers = %+v, want primary 2, volume 32, fip-b, fip-c", a.Leftovers)
	}
	if l := leftover(a, provider.LeftoverPrimaryIP, "2"); l == nil || l.Address != "198.51.100.4" || l.Location != "nbg1" ||
		l.Created != "2026-11-19T10:02:11Z" || !l.PriceKnown {
		t.Errorf("primary ip leftover = %+v", l)
	} else {
		cents(t, "primary ip", l.MonthlyCents, 60)
	}
	if l := leftover(a, provider.LeftoverVolume, "32"); l == nil || l.SizeGB != 50 {
		t.Errorf("volume leftover = %+v", l)
	} else {
		cents(t, "volume 50 GB", l.MonthlyCents, 220)
	}
	if l := leftover(a, provider.LeftoverFloatingIP, "fip-b"); l == nil || l.DaalMarked || l.AuditVerdict != "" || l.Reclaimable {
		t.Errorf("unlabelled floating ip leftover = %+v", l)
	} else {
		cents(t, "floating ip", l.MonthlyCents, 357)
	}
	if l := leftover(a, provider.LeftoverFloatingIP, "fip-c"); l == nil || !l.DaalMarked || l.DaalRelay != relayB() ||
		l.AuditVerdict != string(provider.VerdictOrphan) || !l.Reclaimable {
		t.Errorf("Daal floating ip leftover = %+v (verdict and reclaimable come from the audit)", l)
	}
}

func TestAuditServers_LeftoverListFailureIsAWarningNotAnError(t *testing.T) {
	for name, set := range map[string]func(*fakeClient){
		"primary ips":  func(f *fakeClient) { f.failPrimaryIPList = errors.New("503") },
		"volumes":      func(f *fakeClient) { f.failVolumeList = errors.New("503") },
		"floating ips": func(f *fakeClient) { f.failFloatingIPList = errors.New("503") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			seedPricing(f)
			f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
			set(f)
			a := auditWithServers(t, f)
			if a.LeftoversComplete {
				t.Fatal("leftovers_complete after a failed list")
			}
			if len(a.Warnings) == 0 {
				t.Fatal("no warning")
			}
			if len(a.Servers) != 1 {
				t.Fatal("the server list is still whole")
			}
		})
	}
}

func TestAuditServers_Claims(t *testing.T) {
	f := newFake()
	seedPricing(f)
	f.seedListedServer("10", relayA(), "fsn1", "3.9900", ownedLabels(relayA())) // by relay (record 1)
	f.seedListedServer("11", "box-11", "fsn1", "3.9900", nil)                   // by id (record 2)
	f.seedListedServer("12", "box-12", "fsn1", "3.9900", nil)                   // by address (record 0)
	reused := ownedLabels(relayB())                                             // built for B, re-used for A
	reused[labelUses] = relayA()
	f.seedListedServer("13", relayB(), "hel1", "3.9900", reused) // by daal-uses -> A (record 1)
	f.seedListedServer("14", "box-14", "fsn1", "3.9900", nil)    // no claim

	addr := recordFor(pubKeyB, "nbg1", "")
	addr.PublicIP = net.ParseIP("203.0.113.99")
	addr.ServerIPv4 = net.ParseIP("5.75.0.12") // box-12's own address
	byRelay := recordFor(pubKeyA, "fsn1", "")
	byID := recordFor([]byte("CCCCCCCCCCCCCCCC"), "fsn1", "11")
	a := auditWithServers(t, f, addr, byRelay, byID)

	want := map[string]*provider.ServerClaim{
		"10": {By: provider.ClaimByRelay, RecordIndex: 1},
		"11": {By: provider.ClaimByID, RecordIndex: 2},
		"12": {By: provider.ClaimByAddress, RecordIndex: 0},
		"13": {By: provider.ClaimByRelay, RecordIndex: 1},
		"14": nil,
	}
	for id, w := range want {
		got := listed(t, a, id).Claim
		if !reflect.DeepEqual(got, w) {
			t.Errorf("server %s claim = %+v, want %+v", id, got, w)
		}
	}
	if got := listed(t, a, "13"); got.DaalUses != relayA() || got.DaalRelay != relayB() {
		t.Errorf("daal_uses/daal_relay = %q/%q", got.DaalUses, got.DaalRelay)
	}
	// A relay claim outranks another record's address.
	byID.PublicIP = net.ParseIP("5.75.0.10")
	if got := listed(t, auditWithServers(t, f, addr, byRelay, byID), "10").Claim; got == nil || got.By != provider.ClaimByRelay {
		t.Errorf("relay claim should win over address: %+v", got)
	}
}

// The 2026-12-14 phone walk: relay RT-FTT's record names server 47,
// which was deleted at Hetzner; the next day a plain server (61) was
// rented and Hetzner handed it 47's old IPv4. An address alone is not
// a claim when the record names a server of its own: 61 is nobody's
// here. It still is when the record names no server, when the server
// carries a Daal mark, or when its IPv4 was kept on the account from
// before it (a primary IPv4 a person moved there).
func TestAuditServers_ARecycledAddressIsNoClaim(t *testing.T) {
	plainAt := func(f *fakeClient, pipCreated time.Time) *ServerInfo {
		s := f.seedListedServer("61", "plain-c", "fsn1", "3.9900", nil)
		s.PrimaryIPv4ID = "6100"
		f.primaryIPs = []PrimaryIPInfo{{ID: "6100", Type: "ipv4", AssigneeID: "61", AutoDelete: true, Location: "fsn1", Created: pipCreated}}
		return s
	}
	rtftt := func(serverID string) *provider.OperatorRecord {
		r := recordFor(pubKeyA, "fsn1", serverID)
		r.PublicIP = net.ParseIP("5.75.0.61") // the server's old IPv4
		return r
	}
	addressClaim := &provider.ServerClaim{By: provider.ClaimByAddress, RecordIndex: 0}

	t.Run("a record that names a gone server does not claim a plain server at its address", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		plainAt(f, listCreated)
		got := listed(t, auditWithServers(t, f, rtftt("47")), "61")
		if got.Claim != nil || got.IPv4Kept {
			t.Fatalf("claim = %+v, ipv4_kept = %v; want no claim, a fresh address", got.Claim, got.IPv4Kept)
		}
		// Through server_ipv4 the same.
		r := rtftt("47")
		r.PublicIP, r.ServerIPv4 = net.ParseIP("198.51.100.4"), net.ParseIP("5.75.0.61")
		if c := listed(t, auditWithServers(t, f, r), "61").Claim; c != nil {
			t.Fatalf("server_ipv4 claim = %+v", c)
		}
	})
	t.Run("a record with no server id still claims by address", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		plainAt(f, listCreated)
		if c := listed(t, auditWithServers(t, f, rtftt("")), "61").Claim; !reflect.DeepEqual(c, addressClaim) {
			t.Fatalf("claim = %+v", c)
		}
		// A later record without an id claims, even behind one with an id.
		other := rtftt("")
		other.PublisherPubKey = []byte("CCCCCCCCCCCCCCCC")
		c := listed(t, auditWithServers(t, f, rtftt("47"), other), "61").Claim
		if !reflect.DeepEqual(c, &provider.ServerClaim{By: provider.ClaimByAddress, RecordIndex: 1}) {
			t.Fatalf("claim = %+v", c)
		}
	})
	t.Run("a Daal-derived name of the record's relay at the address is still claimed", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		s := plainAt(f, listCreated)
		s.Name = relayA()
		if c := listed(t, auditWithServers(t, f, rtftt("47")), "61").Claim; !reflect.DeepEqual(c, addressClaim) {
			t.Fatalf("claim = %+v", c)
		}
	})
	// A Daal mark that names ANOTHER relay (one built from another
	// device on the same account) is that relay's server, even at this
	// record's old address: no claim.
	for name, mark := range map[string]func(s *ServerInfo){
		"both ownership labels": func(s *ServerInfo) { s.Labels = ownedLabels(relayB()) },
		"a daal-uses label":     func(s *ServerInfo) { s.Labels = map[string]string{labelUses: relayB()} },
		"a derived name":        func(s *ServerInfo) { s.Name = relayB() },
		"labels for another relay, the record's derived name": func(s *ServerInfo) {
			s.Name, s.Labels = relayA(), map[string]string{labelUses: relayB()}
		},
	} {
		t.Run("a server marked for another relay is not claimed by address: "+name, func(t *testing.T) {
			f := newFake()
			seedPricing(f)
			mark(plainAt(f, listCreated))
			if c := listed(t, auditWithServers(t, f, rtftt("47")), "61").Claim; c != nil {
				t.Fatalf("claim = %+v, want none", c)
			}
			// Kept on the account from before the server: still claimed.
			f.primaryIPs[0].Created = listCreated.Add(-30 * 24 * time.Hour)
			if c := listed(t, auditWithServers(t, f, rtftt("47")), "61").Claim; !reflect.DeepEqual(c, addressClaim) {
				t.Fatalf("kept: claim = %+v", c)
			}
		})
		t.Run("any Daal mark claims for a record with no relay to compare: "+name, func(t *testing.T) {
			f := newFake()
			seedPricing(f)
			mark(plainAt(f, listCreated))
			r := rtftt("47")
			r.PublisherPubKey = nil
			if c := listed(t, auditWithServers(t, f, r), "61").Claim; !reflect.DeepEqual(c, addressClaim) {
				t.Fatalf("claim = %+v", c)
			}
		})
	}
	t.Run("a public IPv4 with no primary-IP id counts as kept", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		s := plainAt(f, listCreated)
		s.PrimaryIPv4ID = ""
		got := listed(t, auditWithServers(t, f, rtftt("47")), "61")
		if !got.IPv4Kept || !reflect.DeepEqual(got.Claim, addressClaim) {
			t.Fatalf("ipv4_kept = %v, claim = %+v", got.IPv4Kept, got.Claim)
		}
	})
	t.Run("an address kept on the account from before the server is still claimed", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		plainAt(f, listCreated.Add(-30*24*time.Hour))
		got := listed(t, auditWithServers(t, f, rtftt("47")), "61")
		if !got.IPv4Kept || !reflect.DeepEqual(got.Claim, addressClaim) {
			t.Fatalf("ipv4_kept = %v, claim = %+v", got.IPv4Kept, got.Claim)
		}
		// Made with the server, a few minutes apart: fresh.
		f.primaryIPs[0].Created = listCreated.Add(-2 * time.Minute)
		if got := listed(t, auditWithServers(t, f, rtftt("47")), "61"); got.IPv4Kept || got.Claim != nil {
			t.Fatalf("ipv4_kept = %v, claim = %+v", got.IPv4Kept, got.Claim)
		}
	})
	t.Run("an unreadable primary-IP list keeps the claim", func(t *testing.T) {
		f := newFake()
		seedPricing(f)
		plainAt(f, listCreated)
		f.failPrimaryIPList = errors.New("503")
		got := listed(t, auditWithServers(t, f, rtftt("47")), "61")
		if !got.IPv4Kept || !reflect.DeepEqual(got.Claim, addressClaim) {
			t.Fatalf("ipv4_kept = %v, claim = %+v", got.IPv4Kept, got.Claim)
		}
	})
}

func TestAuditServers_ProvableFollowsTheSharedTable(t *testing.T) {
	for _, tc := range provablyDaalCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			seedPricing(f)
			f.seedListedServer("10", tc.serverName, "fsn1", "3.9900", tc.labels)
			if got := listed(t, auditWithServers(t, f), "10").Provable; got != tc.want {
				t.Fatalf("provable = %v, want %v", got, tc.want)
			}
		})
	}
}

// The audit half of the report is byte-for-byte what it was without
// the flag: the list is added beside the audit, never mixed into it.
func TestAuditServers_AuditResourcesUnchangedByTheFlag(t *testing.T) {
	f := newFake()
	seedPricing(f)
	seedUnclaimedRelay(f)
	f.seedListedServer("11", relayB(), "hel1", "3.9900", nil) // unproven
	f.seedListedServer("12", "web-1", "fsn1", "3.9900", nil)  // not Daal's: not in the audit at all
	recs := []*provider.OperatorRecord{recordFor(pubKeyB, "hel1", "")}
	p := New(f)
	p.SetClock(func() time.Time { return listCreated })

	plain, err := p.AuditAccount(context.Background(), recs)
	if err != nil {
		t.Fatal(err)
	}
	with, err := p.AuditAccountWithServers(context.Background(), recs)
	if err != nil {
		t.Fatal(err)
	}
	pick := func(a *provider.AccountAudit) []byte {
		b, _ := json.Marshal(struct {
			Known     []provider.KnownRelay
			Resources []provider.AuditedResource
			Complete  bool
			Warnings  []string
		}{a.Known, a.Resources, a.ServerListComplete, a.Warnings})
		return b
	}
	if string(pick(plain)) != string(pick(with)) {
		t.Fatalf("the audit changed with the flag:\nwithout: %s\nwith:    %s", pick(plain), pick(with))
	}

	raw, _ := json.Marshal(plain)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	for _, k := range []string{"servers_listed", "servers", "leftovers", "currency", "pricing_complete", "leftovers_complete"} {
		if _, ok := m[k]; ok {
			t.Errorf("the plain audit carries %q", k)
		}
	}
	if len(with.Servers) != 3 {
		t.Errorf("listed %d servers, want 3 (Daal's or not)", len(with.Servers))
	}
}

func TestAuditServers_OneServerListRead(t *testing.T) {
	f := newFake()
	seedPricing(f)
	seedUnclaimedRelay(f)
	auditWithServers(t, f)
	if f.serverListCalls != 1 {
		t.Fatalf("ServerList called %d times; the audit and the list must share one read", f.serverListCalls)
	}
}

func TestAuditServers_AnUnreadableServerListIsAnError(t *testing.T) {
	f := newFake()
	seedPricing(f)
	f.failServerList = errors.New("hcloud: unauthorized (401)")
	a, err := New(f).AuditAccountWithServers(context.Background(), nil)
	if err == nil || a != nil {
		t.Fatalf("a = %+v, err = %v; want no report and the error", a, err)
	}
	if err.Error() != "hcloud: unauthorized (401)" {
		t.Fatalf("err = %q, want the provider's text unchanged", err)
	}
	// Without the flag the audit still answers, as before.
	if _, err := New(f).AuditAccount(context.Background(), nil); err != nil {
		t.Fatalf("plain audit: %v", err)
	}
}

func TestCentsHalfUp(t *testing.T) {
	for in, want := range map[string]int64{
		"0": 0, "0.004": 0, "0.005": 1, "0.0049999": 0, "1.125": 113, "4.5100": 451, "3.5700": 357, "12": 1200,
	} {
		if got := provider.DecimalCents(in); got == nil || *got != want {
			t.Errorf("DecimalCents(%q) = %v, want %d", in, got, want)
		}
	}
	for _, bad := range []string{"", "-1.00", "abc"} {
		if got := provider.DecimalCents(bad); got != nil {
			t.Errorf("DecimalCents(%q) = %d, want unknown", bad, *got)
		}
	}
}

// The primary-IP list did not return the server's primary IPv4: whether
// it goes with the server is unknown, so the saving is too.
func TestAuditServers_UnreadPrimaryIPMakesTheSavingUnknown(t *testing.T) {
	f := newFake()
	s := f.seedListedServer("10", "web-1", "fsn1", "3.9900", nil)
	s.PrimaryIPv4ID = "5"
	got := listed(t, auditWithServers(t, f), "10")
	cents(t, "server", got.PriceParts.Server, 399)
	unknown(t, "saves", got.SavesCents)
}
