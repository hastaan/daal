package vultr

// account-delete-server, Vultr half, through the real REST client
// against the fake API. Every refusal is proven by counting DELETE
// requests, not by reading the outcome alone.

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

var vultrCreated = time.Date(2026, 11, 19, 10, 2, 11, 0, time.UTC)

func ownedTags() []string { return []string{tagManagedBy, tagRelayPrefix + relayLabel()} }

func vpickFor(w *wireInstance) provider.ServerDeletePick {
	return provider.ServerDeletePick{ID: w.ID, ExpectName: w.Label, ExpectCreated: vultrCreated, ExpectIPv4: w.MainIP}
}

func (f *fakeVultr) deletes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "DELETE ") {
			out = append(out, c)
		}
	}
	return out
}

func vdelete(t *testing.T, f *fakeVultr, pick provider.ServerDeletePick, recs ...*provider.OperatorRecord) *provider.ReclaimReport {
	t.Helper()
	rep, err := f.provider(t).DeleteAccountServer(context.Background(), recs, pick)
	if err != nil {
		t.Fatalf("DeleteAccountServer returned an error; every refusal must be an outcome: %v", err)
	}
	return rep
}

func voutcome(t *testing.T, rep *provider.ReclaimReport, kind, id string) provider.ReclaimOutcome {
	t.Helper()
	for _, o := range rep.Outcomes {
		if o.Kind == kind && o.ID == id {
			return o
		}
	}
	t.Fatalf("no outcome for %s:%s in %+v", kind, id, rep.Outcomes)
	return provider.ReclaimOutcome{}
}

func vwantKept(t *testing.T, f *fakeVultr, rep *provider.ReclaimReport, id, code string) {
	t.Helper()
	o := voutcome(t, rep, provider.KindServer, id)
	if o.Deleted || o.Code != code {
		t.Fatalf("outcome = %+v, want %s", o, code)
	}
	if d := f.deletes(); len(d) != 0 {
		t.Fatalf("a refusal made delete calls: %v", d)
	}
}

func TestDeleteServerVultr_ListUnreadableDeletesNothing(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	f.failOn = func(method, path string) (int, bool) {
		return http.StatusServiceUnavailable, method == http.MethodGet && path == "/instances"
	}
	vwantKept(t, f, vdelete(t, f, vpickFor(w)), "inst-1", provider.ReclaimKeptListUnreadable)
}

func TestDeleteServerVultr_AbsentIsAlreadyGone(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	pick := vpickFor(w)
	pick.ID = "inst-2"
	o := voutcome(t, vdelete(t, f, pick), provider.KindServer, "inst-2")
	if !o.Deleted || o.Code != provider.ReclaimAlreadyGone || len(f.deletes()) != 0 {
		t.Fatalf("outcome = %+v, deletes = %v", o, f.deletes())
	}
}

func TestDeleteServerVultr_FingerprintMismatchIsKeptChanged(t *testing.T) {
	for name, change := range map[string]func(*provider.ServerDeletePick){
		"label":   func(p *provider.ServerDeletePick) { p.ExpectName = "web-2" },
		"created": func(p *provider.ServerDeletePick) { p.ExpectCreated = p.ExpectCreated.Add(-time.Second) },
		"ipv4":    func(p *provider.ServerDeletePick) { p.ExpectIPv4 = "198.51.100.1" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeVultr(t)
			w := seedInstance(f, "inst-1", "web-1", nil)
			pick := vpickFor(w)
			change(&pick)
			vwantKept(t, f, vdelete(t, f, pick), "inst-1", provider.ReclaimKeptChanged)
		})
	}
}

func TestDeleteServerVultr_AnythingThisDeviceHoldsClaimsIt(t *testing.T) {
	o := mkOpts()
	cases := []struct {
		name string
		seed func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord)
	}{
		{"a record names its id", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			return vpickFor(w), []*provider.OperatorRecord{{Provider: "vultr", ServerID: "inst-1"}}
		}},
		{"a record's relay is its relay tag", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", relayLabel(), ownedTags())
			return vpickFor(w), []*provider.OperatorRecord{{Provider: "vultr", PublisherPubKey: o.PublisherPubKey, Region: o.Region}}
		}},
		{"a record's address is its address", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			return vpickFor(w), []*provider.OperatorRecord{{Provider: "vultr", PublicIP: net.ParseIP(w.MainIP)}}
		}},
		{"--claim-server-id", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			p := vpickFor(w)
			p.ClaimServerIDs = []string{"inst-1"}
			return p, nil
		}},
		{"--claim-ip names its address", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			p := vpickFor(w)
			p.ClaimIPs = []string{w.MainIP}
			return p, nil
		}},
		{"--claim-ip names an attached reserved IP", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			f.rips["rip-1"] = &wireReservedIP{ID: "rip-1", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
				SubnetSize: 32, InstanceID: "inst-1"}
			p := vpickFor(w)
			p.ClaimIPs = []string{"95.179.20.9"}
			return p, nil
		}},
		{"a record names an attached reserved IP", func(f *fakeVultr) (provider.ServerDeletePick, []*provider.OperatorRecord) {
			w := seedInstance(f, "inst-1", "web-1", nil)
			f.rips["rip-1"] = &wireReservedIP{ID: "rip-1", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
				SubnetSize: 32, InstanceID: "inst-1"}
			return vpickFor(w), []*provider.OperatorRecord{{Provider: "vultr", FloatingIPID: "rip-1"}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeVultr(t)
			pick, recs := tc.seed(f)
			vwantKept(t, f, vdelete(t, f, pick, recs...), "inst-1", provider.ReclaimKeptClaimed)
		})
	}
}

// Attachments are known only from the reserved-IP list: unreadable is
// a refusal.
func TestDeleteServerVultr_UnreadableReservedIPListRefuses(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	f.failOn = func(method, path string) (int, bool) {
		return http.StatusServiceUnavailable, method == http.MethodGet && path == "/reserved-ips"
	}
	vwantKept(t, f, vdelete(t, f, vpickFor(w)), "inst-1", provider.ReclaimKeptListUnreadable)
}

func TestDeleteServerVultr_InUseVerdictIsKeptClaimed(t *testing.T) {
	inst := &InstanceInfo{ID: "inst-1"}
	ls := provider.ListedServer{ID: "inst-1", AuditVerdict: string(provider.VerdictInUse)}
	code, _ := deleteClaim(ls, inst, auditSnapshot{claims: claimsFrom(nil)}, provider.ServerDeletePick{ID: "inst-1"})
	if code != provider.ReclaimKeptClaimed {
		t.Fatalf("code = %q", code)
	}
}

// Provably Daal's: the instance and its relay's unrecorded reserved IP.
func TestDeleteServerVultr_ProvableGoesWithItsSweep(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", relayLabel(), ownedTags())
	f.rips["rip-x"] = &wireReservedIP{ID: "rip-x", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
		SubnetSize: 32, Label: ownershipMark(relayLabel(), "fip-1")}
	rep := vdelete(t, f, vpickFor(w))
	if o := voutcome(t, rep, provider.KindServer, "inst-1"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("outcome = %+v", o)
	}
	if _, alive := f.instances["inst-1"]; alive {
		t.Fatal("the instance is still billing")
	}
	if _, ok := f.rips["rip-x"]; ok {
		t.Fatal("its unrecorded reserved IP was not released")
	}
}

// Not Daal's: exactly one DELETE, the instance's. No firewall group,
// key or address is touched.
func TestDeleteServerVultr_UnmarkedGoesAlone(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	f.rips["rip-x"] = &wireReservedIP{ID: "rip-x", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
		SubnetSize: 32, Label: ownershipMark(relayLabel(), "fip-1")}
	rep := vdelete(t, f, vpickFor(w))
	if o := voutcome(t, rep, provider.KindServer, "inst-1"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("outcome = %+v", o)
	}
	if d := f.deletes(); len(d) != 1 || d[0] != "DELETE /instances/inst-1" {
		t.Fatalf("deletes = %v, want exactly the instance", d)
	}
}

func TestDeleteServerVultr_ChangedBeforeTheReRead(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	f.failOn = func(method, path string) (int, bool) {
		if method == http.MethodGet && path == "/instances/inst-1" {
			f.instances["inst-1"].Label = "web-renamed" // the handler holds f.mu
		}
		return 0, false
	}
	vwantKept(t, f, vdelete(t, f, vpickFor(w)), "inst-1", provider.ReclaimKeptChanged)
}

func TestDeleteServerVultr_DeleteErrorIsDeleteFailed(t *testing.T) {
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", "web-1", nil)
	f.failOn = func(method, path string) (int, bool) {
		return http.StatusInternalServerError, method == http.MethodDelete
	}
	o := voutcome(t, vdelete(t, f, vpickFor(w)), provider.KindServer, "inst-1")
	if o.Deleted || o.Code != provider.ReclaimDeleteFailed {
		t.Fatalf("outcome = %+v", o)
	}
}

// A relay's SECOND instance: tagged for the relay, but the relay's
// record names another instance. Deletable; the record's own stays.
func TestDeleteServerVultr_ARelaysSecondInstanceGoes(t *testing.T) {
	o := mkOpts()
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", relayLabel(), ownedTags())
	seedInstance(f, "inst-2", "web-2", nil)
	rec := &provider.OperatorRecord{Provider: "vultr", ServerID: "inst-2", PublisherPubKey: o.PublisherPubKey, Region: o.Region}
	rep := vdelete(t, f, vpickFor(w), rec)
	if out := voutcome(t, rep, provider.KindServer, "inst-1"); !out.Deleted || out.Code != provider.ReclaimDeleted {
		t.Fatalf("outcome = %+v", out)
	}
	if _, alive := f.instances["inst-2"]; !alive {
		t.Fatal("the relay's own instance was deleted")
	}
}

// A relay's second instance goes, but the relay still runs on the one
// its record names: its reserved IP is what that instance is reached
// on, so it is kept. With no instance of the relay left, an address
// this device still holds (--claim-ip) is kept too.
func TestDeleteServerVultr_SparesSweepKeepsTheLiveRelaysAddresses(t *testing.T) {
	o := mkOpts()
	f := newFakeVultr(t)
	w := seedInstance(f, "inst-1", relayLabel(), ownedTags())
	seedInstance(f, "inst-2", "web-2", nil)
	f.rips["rip-x"] = &wireReservedIP{ID: "rip-x", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
		SubnetSize: 32, Label: ownershipMark(relayLabel(), "fip-1")}
	rec := &provider.OperatorRecord{Provider: "vultr", ServerID: "inst-2", PublisherPubKey: o.PublisherPubKey, Region: o.Region}
	rep := vdelete(t, f, vpickFor(w), rec)
	if out := voutcome(t, rep, provider.KindServer, "inst-1"); !out.Deleted {
		t.Fatalf("outcome = %+v", out)
	}
	if _, ok := f.rips["rip-x"]; !ok {
		t.Fatal("released the reserved IP of a relay that still runs")
	}

	f = newFakeVultr(t)
	w = seedInstance(f, "inst-1", relayLabel(), ownedTags())
	f.rips["rip-x"] = &wireReservedIP{ID: "rip-x", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
		SubnetSize: 32, Label: ownershipMark(relayLabel(), "fip-1")}
	pick := vpickFor(w)
	pick.ClaimIPs = []string{"95.179.20.9"}
	vdelete(t, f, pick)
	if _, ok := f.rips["rip-x"]; !ok {
		t.Fatal("released an address this device holds")
	}
}
