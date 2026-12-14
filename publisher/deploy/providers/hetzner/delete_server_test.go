package hetzner

// account-delete-server, Hetzner half. A delete here cannot be undone
// and the server may be someone's live relay on another device, so the
// refusals get most of the tests: each one proves NOTHING was deleted,
// by counting the delete calls, not by reading the outcome alone.

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/provider"
)

// seedPlainServer plants a server Daal did not make: no ownership
// labels, a name that is not the derived shape.
func (f *fakeClient) seedPlainServer(id string) *ServerInfo {
	return f.seedListedServer(id, "web-"+id, "fsn1", "4.5100", map[string]string{"env": "old"})
}

// pickFor is what the Servers page saw of s.
func pickFor(s *ServerInfo) provider.ServerDeletePick {
	return provider.ServerDeletePick{ID: s.ID, ExpectName: s.Name, ExpectCreated: s.Created, ExpectIPv4: s.PublicIP.String()}
}

func deleteServer(t *testing.T, f *fakeClient, pick provider.ServerDeletePick, recs ...*provider.OperatorRecord) *provider.ReclaimReport {
	t.Helper()
	rep, err := New(f).DeleteAccountServer(context.Background(), recs, pick)
	if err != nil {
		t.Fatalf("DeleteAccountServer returned an error; every refusal must be an outcome: %v", err)
	}
	return rep
}

func wantKept(t *testing.T, f *fakeClient, rep *provider.ReclaimReport, id, code string) {
	t.Helper()
	o := outcomeFor(t, rep, provider.KindServer, id)
	if o.Deleted || o.Code != code {
		t.Fatalf("outcome = %+v, want %s", o, code)
	}
	if !strings.HasPrefix(o.Reason, "refused") {
		t.Errorf("reason %q does not say it refused", o.Reason)
	}
	if f.serverDeleteCalls != 0 || f.fwDeleteForSrvCalls != 0 || f.sshKeyDeleteCalls != 0 || f.floatingIPDeleteCalls != 0 {
		t.Fatalf("a refusal made delete calls: server=%d firewall=%d key=%d fip=%d",
			f.serverDeleteCalls, f.fwDeleteForSrvCalls, f.sshKeyDeleteCalls, f.floatingIPDeleteCalls)
	}
}

func TestDeleteServer_ListUnreadableDeletesNothing(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	f.failServerList = errors.New("hcloud: 503")
	rep := deleteServer(t, f, pickFor(s))
	wantKept(t, f, rep, "10", provider.ReclaimKeptListUnreadable)
	if !strings.Contains(outcomeFor(t, rep, provider.KindServer, "10").Reason, "503") {
		t.Error("the provider's words are not in the reason")
	}
}

func TestDeleteServer_AbsentOrDeletingIsAlreadyGone(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		pick := pickFor(s)
		pick.ID = "11"
		rep := deleteServer(t, f, pick)
		o := outcomeFor(t, rep, provider.KindServer, "11")
		if !o.Deleted || o.Code != provider.ReclaimAlreadyGone || f.serverDeleteCalls != 0 {
			t.Fatalf("outcome = %+v, delete calls = %d", o, f.serverDeleteCalls)
		}
	})
	t.Run("deleting", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		s.Status = "deleting"
		rep := deleteServer(t, f, pickFor(s))
		o := outcomeFor(t, rep, provider.KindServer, "10")
		if !o.Deleted || o.Code != provider.ReclaimAlreadyGone || f.serverDeleteCalls != 0 {
			t.Fatalf("outcome = %+v, delete calls = %d", o, f.serverDeleteCalls)
		}
	})
}

func TestDeleteServer_FingerprintMismatchIsKeptChanged(t *testing.T) {
	cases := []struct {
		name   string
		change func(*provider.ServerDeletePick)
	}{
		{"name", func(p *provider.ServerDeletePick) { p.ExpectName = "web-other" }},
		{"created", func(p *provider.ServerDeletePick) { p.ExpectCreated = p.ExpectCreated.Add(time.Second) }},
		{"ipv4", func(p *provider.ServerDeletePick) { p.ExpectIPv4 = "198.51.100.1" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			s := f.seedPlainServer("10")
			pick := pickFor(s)
			tc.change(&pick)
			wantKept(t, f, deleteServer(t, f, pick), "10", provider.ReclaimKeptChanged)
		})
	}
	t.Run("a server with no created time never matches", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		pick := pickFor(s)
		s.Created = time.Time{}
		pick.ExpectCreated = time.Unix(0, 0)
		wantKept(t, f, deleteServer(t, f, pick), "10", provider.ReclaimKeptChanged)
	})
	t.Run("sub-second differences are the same second", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		pick := pickFor(s)
		pick.ExpectCreated = pick.ExpectCreated.Add(400 * time.Millisecond)
		rep := deleteServer(t, f, pick)
		if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Code != provider.ReclaimDeleted {
			t.Fatalf("outcome = %+v", o)
		}
	})
}

func TestDeleteServer_AnythingThisDeviceHoldsClaimsIt(t *testing.T) {
	cases := []struct {
		name string
		seed func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord)
	}{
		{"a record names its id", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			return s, pickFor(s), []*provider.OperatorRecord{recordFor(pubKeyB, "hel1", "10")}
		}},
		{"a record's relay is its relay label", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
			return s, pickFor(s), []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", "")}
		}},
		{"a record's address is its address", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			rec := recordFor(pubKeyB, "hel1", "")
			rec.PublicIP = net.ParseIP("5.75.0.10")
			return s, pickFor(s), []*provider.OperatorRecord{rec}
		}},
		{"--claim-server-id", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			p := pickFor(s)
			p.ClaimServerIDs = []string{"7", "10"}
			return s, p, nil
		}},
		{"--claim-ip names its address", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			p := pickFor(s)
			p.ClaimIPs = []string{"5.75.0.10"}
			return s, p, nil
		}},
		{"--claim-ip names an attached floating IP", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			s.FloatingIPIDs = []string{"fip-1"}
			f.seedFIP("fip-1", "198.51.100.9", "fsn1", "10", nil)
			p := pickFor(s)
			p.ClaimIPs = []string{"198.51.100.9"}
			return s, p, nil
		}},
		{"a record names an attached floating IP", func(f *fakeClient) (*ServerInfo, provider.ServerDeletePick, []*provider.OperatorRecord) {
			s := f.seedPlainServer("10")
			f.seedFIP("fip-1", "198.51.100.9", "fsn1", "10", nil) // attached per the address list only
			rec := recordFor(pubKeyB, "hel1", "")
			rec.PublicIP = nil
			rec.FloatingIPID = "fip-1"
			return s, pickFor(s), []*provider.OperatorRecord{rec}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			s, pick, recs := tc.seed(f)
			wantKept(t, f, deleteServer(t, f, pick, recs...), s.ID, provider.ReclaimKeptClaimed)
			if _, alive := f.servers[s.ID]; !alive {
				t.Fatal("a claimed server is gone")
			}
		})
	}
}

// The audit's in-use verdict refuses on its own, even when no claim
// was recorded for the server.
func TestDeleteServer_InUseVerdictIsKeptClaimed(t *testing.T) {
	s := &ServerInfo{ID: "10", PublicIP: net.ParseIP("5.75.0.10")}
	ls := provider.ListedServer{ID: "10", AuditVerdict: string(provider.VerdictInUse)}
	code, why := deleteClaim(ls, s, auditSnapshot{claims: claimsFrom(nil)}, provider.ServerDeletePick{ID: "10"})
	if code != provider.ReclaimKeptClaimed || !strings.Contains(why, "in use") {
		t.Fatalf("deleteClaim = %q, %q", code, why)
	}
}

// An attached floating IP whose address cannot be read might be one
// this device uses: refused.
func TestDeleteServer_UnreadableAttachedAddressRefuses(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	s.FloatingIPIDs = []string{"fip-1"}
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "10", nil)
	f.failFloatingIPList = errors.New("503")
	wantKept(t, f, deleteServer(t, f, pickFor(s)), "10", provider.ReclaimKeptListUnreadable)
}

func TestDeleteServer_ProtectedIsKept(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	s.DeleteProtected = true
	wantKept(t, f, deleteServer(t, f, pickFor(s)), "10", provider.ReclaimKeptProtected)
}

// A provably-Daal server goes the reclaim way: the server, its
// firewall, its relay's one-shot key and its unrecorded address.
func TestDeleteServer_ProvableGoesWithItsSweep(t *testing.T) {
	f := newFake()
	s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
	f.seedFirewall("10", []string{"10"})
	f.seedSSHKey(relayA()+"-ephemeral-0badc0de", ownedLabels(relayA()))
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
	rep := deleteServer(t, f, pickFor(s))
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("server outcome = %+v", o)
	}
	if f.serverDeleteCalls != 1 {
		t.Fatalf("server delete calls = %d, want 1", f.serverDeleteCalls)
	}
	if f.fwDeleteForSrvCalls != 1 || len(f.ensuredFirewalls) != 0 {
		t.Error("its firewall was not swept")
	}
	if f.sshKeyDeleteCalls != 1 || len(f.sshKeys) != 0 {
		t.Error("its one-shot key was not swept")
	}
	if f.floatingIPDeleteCalls != 1 {
		t.Error("its unrecorded address was not released")
	}
}

// A server Daal did not make goes ALONE: exactly one server delete and
// one per-server firewall delete; no key or address is touched, even
// ones that look like Daal's.
func TestDeleteServer_UnmarkedGoesAlone(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	f.seedFirewall("10", []string{"10"})
	f.seedSSHKey(relayA()+"-ephemeral-0badc0de", ownedLabels(relayA()))
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
	rep := deleteServer(t, f, pickFor(s))
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("server outcome = %+v", o)
	}
	if f.serverDeleteCalls != 1 || f.fwDeleteForSrvCalls != 1 {
		t.Fatalf("server deletes = %d, firewall deletes = %d; want 1 and 1", f.serverDeleteCalls, f.fwDeleteForSrvCalls)
	}
	if f.sshKeyDeleteCalls != 0 || f.floatingIPDeleteCalls != 0 {
		t.Fatalf("an unmarked delete touched keys (%d) or addresses (%d)", f.sshKeyDeleteCalls, f.floatingIPDeleteCalls)
	}
	if o := outcomeFor(t, rep, provider.KindFirewall, "fw-10"); !o.Deleted {
		t.Fatalf("firewall outcome = %+v", o)
	}
}

// A plain server at the old address of a relay's deleted server (an
// IPv4 Hetzner recycled, made with the server) is not the relay's: it
// goes like any other unmarked server, and so does a server marked for
// another relay. One under the record's own derived name at that
// address, or one on an address kept from before it, is refused.
func TestDeleteServer_ARecycledAddressDoesNotProtectAPlainServer(t *testing.T) {
	rtftt := func() *provider.OperatorRecord {
		r := recordFor(pubKeyA, "fsn1", "47") // server 47 is gone
		r.PublicIP = net.ParseIP("5.75.0.10")
		return r
	}
	// The server's primary IPv4, made with it (fresh) or long before
	// (kept).
	withPrimary := func(f *fakeClient, s *ServerInfo, created time.Time) *ServerInfo {
		s.PrimaryIPv4ID = "1000"
		f.primaryIPs = []PrimaryIPInfo{{ID: "1000", Type: "ipv4", AssigneeID: s.ID, AutoDelete: true, Location: "fsn1", Created: created}}
		return s
	}
	t.Run("plain", func(t *testing.T) {
		f := newFake()
		s := withPrimary(f, f.seedPlainServer("10"), listCreated)
		rep := deleteServer(t, f, pickFor(s), rtftt())
		if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
			t.Fatalf("server outcome = %+v", o)
		}
		if f.serverDeleteCalls != 1 {
			t.Fatalf("server deletes = %d", f.serverDeleteCalls)
		}
	})
	t.Run("marked for another relay", func(t *testing.T) {
		f := newFake()
		s := withPrimary(f, f.seedListedServer("10", "web-10", "fsn1", "4.5100", ownedLabels(relayB())), listCreated)
		rep := deleteServer(t, f, pickFor(s), rtftt())
		if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
			t.Fatalf("server outcome = %+v", o)
		}
	})
	t.Run("the record's derived name", func(t *testing.T) {
		f := newFake()
		s := withPrimary(f, f.seedListedServer("10", relayA(), "fsn1", "4.5100", nil), listCreated)
		wantKept(t, f, deleteServer(t, f, pickFor(s), rtftt()), "10", provider.ReclaimKeptClaimed)
	})
	t.Run("a kept address", func(t *testing.T) {
		f := newFake()
		s := withPrimary(f, f.seedPlainServer("10"), listCreated.Add(-30*24*time.Hour))
		wantKept(t, f, deleteServer(t, f, pickFor(s), rtftt()), "10", provider.ReclaimKeptClaimed)
	})
}

func TestDeleteServer_UnmarkedKeepsASharedFirewall(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	f.seedFirewall("10", []string{"10", "11"})
	rep := deleteServer(t, f, pickFor(s))
	if o := outcomeFor(t, rep, provider.KindFirewall, "fw-10"); o.Deleted || o.Code != provider.ReclaimKeptInUse {
		t.Fatalf("firewall outcome = %+v", o)
	}
}

// Between the snapshot and the delete the server changed: refused.
func TestDeleteServer_ChangedBeforeTheReRead(t *testing.T) {
	t.Run("renamed", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		f.serverByIDHook = func(id string) (*ServerInfo, error) {
			cp := *s
			cp.Name = "web-renamed"
			return &cp, nil
		}
		wantKept(t, f, deleteServer(t, f, pickFor(s)), "10", provider.ReclaimKeptChanged)
	})
	t.Run("now carries Daal's labels", func(t *testing.T) {
		f := newFake()
		s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", nil)
		f.serverByIDHook = func(id string) (*ServerInfo, error) {
			cp := *s
			cp.Labels = ownedLabels(relayA())
			return &cp, nil
		}
		wantKept(t, f, deleteServer(t, f, pickFor(s)), "10", provider.ReclaimKeptChanged)
	})
	t.Run("provable, created time differs on the re-read", func(t *testing.T) {
		f := newFake()
		s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
		f.serverByIDHook = func(id string) (*ServerInfo, error) {
			cp := *s
			cp.Created = cp.Created.Add(time.Hour)
			return &cp, nil
		}
		wantKept(t, f, deleteServer(t, f, pickFor(s)), "10", provider.ReclaimKeptChanged)
	})
	t.Run("gone by the re-read", func(t *testing.T) {
		f := newFake()
		s := f.seedPlainServer("10")
		f.serverByIDHook = func(id string) (*ServerInfo, error) { return nil, errServerNotFound }
		rep := deleteServer(t, f, pickFor(s))
		if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimAlreadyGone || f.serverDeleteCalls != 0 {
			t.Fatalf("outcome = %+v, delete calls = %d", o, f.serverDeleteCalls)
		}
	})
}

func TestDeleteServer_DeleteErrorIsDeleteFailed(t *testing.T) {
	f := newFake()
	s := f.seedPlainServer("10")
	f.failServerDelete = errors.New("hcloud: locked")
	rep := deleteServer(t, f, pickFor(s))
	if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Deleted || o.Code != provider.ReclaimDeleteFailed {
		t.Fatalf("outcome = %+v", o)
	}
	if f.fwDeleteForSrvCalls != 0 {
		t.Error("the firewall was swept while the server still runs")
	}
}

func TestDeleteServer_PrimaryIPLeftIsWarned(t *testing.T) {
	for _, autoDelete := range []bool{false, true} {
		f := newFake()
		s := f.seedPlainServer("10")
		s.PrimaryIPv4ID = "777"
		f.primaryIPs = []PrimaryIPInfo{{ID: "777", Type: "ipv4", AssigneeID: "10", AutoDelete: autoDelete}}
		rep := deleteServer(t, f, pickFor(s))
		warned := false
		for _, w := range rep.Warnings {
			if w == "primary_ip_left:777" {
				warned = true
			}
		}
		if warned == autoDelete {
			t.Errorf("auto_delete=%v: warned=%v, warnings=%v", autoDelete, warned, rep.Warnings)
		}
	}
}

// A relay's SECOND server: it carries the relay's name and labels, but
// the relay's record names another server (one replaced at the hosting
// company's website, PA-3). The Servers page lists it as "Second server
// for <relay>" and may delete it; the relay's own server stays. A
// record naming it by address still refuses.
func TestDeleteServer_ARelaysSecondServerGoes(t *testing.T) {
	f := newFake()
	s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
	f.seedListedServer("99", "web-99", "fsn1", "4.5100", nil)
	rec := recordFor(pubKeyA, "fsn1", "99")
	rep := deleteServer(t, f, pickFor(s), rec)
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("outcome = %+v", o)
	}
	if f.serverDeleteCalls != 1 {
		t.Fatalf("server delete calls = %d, want 1", f.serverDeleteCalls)
	}
	if _, alive := f.servers["99"]; !alive {
		t.Fatal("the relay's own server was deleted")
	}

	// The same server, at the address the record names: claimed.
	f = newFake()
	s = f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
	rec = recordFor(pubKeyA, "fsn1", "99")
	rec.PublicIP = s.PublicIP
	wantKept(t, f, deleteServer(t, f, pickFor(s), rec), "10", provider.ReclaimKeptClaimed)
}

func TestSpareOfItsRelay_Table(t *testing.T) {
	relay := &provider.ServerClaim{By: provider.ClaimByRelay, RecordIndex: 0}
	other := recordFor(pubKeyA, "fsn1", "99")
	cases := []struct {
		name  string
		claim *provider.ServerClaim
		recs  []*provider.OperatorRecord
		want  bool
	}{
		{"record names another server", relay, []*provider.OperatorRecord{other}, true},
		{"record names no server yet", relay, []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", "")}, false},
		{"record names this server", relay, []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", "10")}, false},
		{"another record names it", relay, []*provider.OperatorRecord{other, recordFor(pubKeyB, "hel1", "10")}, false},
		{"a record has its address", relay, []*provider.OperatorRecord{other, {PublicIP: net.ParseIP("5.75.0.10")}}, false},
		{"a record has it as server_ipv4", relay, []*provider.OperatorRecord{other, {ServerIPv4: net.ParseIP("5.75.0.10")}}, false},
		{"a claim by id", &provider.ServerClaim{By: provider.ClaimByID}, []*provider.OperatorRecord{other}, false},
		{"a claim by address", &provider.ServerClaim{By: provider.ClaimByAddress}, []*provider.OperatorRecord{other}, false},
		{"no claim", nil, []*provider.OperatorRecord{other}, false},
		{"an index past the records", &provider.ServerClaim{By: provider.ClaimByRelay, RecordIndex: 3}, []*provider.OperatorRecord{other}, false},
	}
	// The record's own server is no longer on the account: this one is
	// most likely the relay's only server, never a spare.
	if provider.SpareOfItsRelay(relay, "10", "5.75.0.10", []*provider.OperatorRecord{other}, map[string]bool{"10": true}) {
		t.Error("record's server gone: got spare")
	}
	for _, tc := range cases {
		if got := provider.SpareOfItsRelay(tc.claim, "10", "5.75.0.10", tc.recs, map[string]bool{"10": true, "99": true}); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A relay's second server goes, but the relay still runs on its own
// server: an address labelled for the relay is what that server is
// reached on, so none is given back, and an address this device still
// holds (--claim-ip) is never given back either.
func TestDeleteServer_SparesSweepKeepsTheLiveRelaysAddresses(t *testing.T) {
	f := newFake()
	s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
	f.seedListedServer("99", "web-99", "fsn1", "4.5100", nil)
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
	rec := recordFor(pubKeyA, "fsn1", "99")
	rep := deleteServer(t, f, pickFor(s), rec)
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted {
		t.Fatalf("outcome = %+v", o)
	}
	if f.floatingIPDeleteCalls != 0 {
		t.Fatal("released an address of a relay that still runs")
	}

	// No server of the relay left, but this device still holds the
	// address: kept.
	f = newFake()
	s = f.seedListedServer("10", relayA(), "fsn1", "4.5100", ownedLabels(relayA()))
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
	pick := pickFor(s)
	pick.ClaimIPs = []string{"198.51.100.9"}
	rep = deleteServer(t, f, pick)
	if f.floatingIPDeleteCalls != 0 {
		t.Fatal("released an address this device holds")
	}
	if o := outcomeFor(t, rep, provider.KindFloatingIP, "fip-1"); o.Code != provider.ReclaimKeptClaimed {
		t.Fatalf("address outcome = %+v, want kept_claimed", o)
	}
}
