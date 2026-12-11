package hetzner

import (
	"context"
	"net"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"

	"github.com/hetznercloud/hcloud-go/v2/hcloud"
)

// F20: after the standby switch the record's own address IS the old
// standby (rec.FloatingIPID labelled daal-role=standby, rec.Standby
// nil). The relay delete gives it back exactly once.
func TestReleaseRelayAddresses_PromotedStandbyIsReleasedOnce(t *testing.T) {
	f := newFake()
	seedStandby(f, "fip-s", "203.0.113.93", "")
	rec := fipRecord()
	rec.FloatingIPID = "fip-s"
	rec.PublicIP = net.ParseIP("203.0.113.93")
	out := New(f).ReleaseRelayAddresses(context.Background(), rec, "1")
	n := 0
	for _, a := range out {
		if a.ID == "fip-s" {
			n++
			if a.Code != provider.AddrReleased {
				t.Errorf("outcome %+v", a)
			}
		}
	}
	if n != 1 || len(out) != 1 {
		t.Fatalf("want one released outcome, got %+v", out)
	}
	if len(f.fips) != 0 {
		t.Error("the promoted standby still bills")
	}
}

func TestReleaseRelayAddresses_LockedDeleteIsReleaseFailedWithPlainReason(t *testing.T) {
	f := newFake()
	f.seedFIP("fip-rec", "203.0.113.1", "fsn1", "", ownedLabels(relayA()))
	f.failFloatingIPDelete = hcloud.Error{Code: hcloud.ErrorCodeLocked, Message: "cannot perform operation because floating_ip is locked"}
	rec := recordFor(pubKeyA, "fsn1", "10")
	rec.FloatingIPID = "fip-rec"
	out := New(f).ReleaseRelayAddresses(context.Background(), rec, "10")
	a := addrFor(t, out, "fip-rec")
	if a.Code != provider.AddrReleaseFailed || !strings.Contains(a.Error, "locked") ||
		!strings.HasPrefix(a.Error, "the hosting company was still busy") {
		t.Fatalf("outcome %+v", a)
	}
}

// F20: a record with its own floating IP and a standby, both labelled.
// After Decommission + ReleaseRelayAddresses nothing is left billing,
// and a bare Decommission names the standby it keeps.
func TestDecommission_ThenRelease_StandbyAndPromotedAddressBothGo(t *testing.T) {
	f := newFake()
	p := New(f)
	rec, opts := provisionLive(t, p)
	relay := derivedServerName(opts.PublisherPubKey, opts.Region)
	f.seedFIP("fip-a", "203.0.113.10", opts.Region, "", ownedLabels(relay))
	f.seedFIP("fip-s", "203.0.113.11", opts.Region, "", ownedLabels(relay))
	rec.FloatingIPID = "fip-a"
	rec.Standby = &provider.StandbyAddress{FloatingIPID: "fip-s", IP: net.ParseIP("203.0.113.11")}
	rep, err := p.Decommission(context.Background(), rec)
	if err != nil {
		t.Fatal(err)
	}
	if !warnsContain(rep.Warnings, "fip-s") || !preservedContains(rep.Preserved, "floating-ip:fip-s") {
		t.Errorf("a bare decommission must name the standby it keeps: %v %v", rep.Warnings, rep.Preserved)
	}
	out := p.ReleaseRelayAddresses(context.Background(), rec, rep.ServerID)
	for _, a := range out {
		if a.Code != provider.AddrReleased {
			t.Errorf("outcome %+v", a)
		}
	}
	if len(f.fips) != 0 {
		t.Errorf("still billing: %v", f.fips)
	}
}

// W3-12: a reused server keeps its old name while the record carries a
// fresh publisher key. The key sweep proves liveness by the server id.
func TestSweepEphemeralKeys_SweepByIDKeepsTheKeyOfALiveReusedServer(t *testing.T) {
	f := newFake()
	p := New(f)
	f.seedServer("77", "daal-fsn1-oldname0", "fsn1", nil)
	rec := recordFor(pubKeyA, "fsn1", "77")
	key := f.seedSSHKey(relayA()+"-ephemeral", nil)
	rep := provider.NewDecommissionReport("hetzner", "")
	p.sweepEphemeralKeys(context.Background(), rec, rep)
	if rep.SSHKeyDeleted {
		t.Error("claimed the key gone while its server runs")
	}
	if _, ok := f.sshKeys[key]; !ok {
		t.Error("deleted the key of a live relay")
	}
	// Once the server is gone the key goes.
	delete(f.servers, "77")
	rep = provider.NewDecommissionReport("hetzner", "")
	p.sweepEphemeralKeys(context.Background(), rec, rep)
	if !rep.SSHKeyDeleted {
		t.Errorf("key kept after the server is gone: %v", rep.Warnings)
	}
}

// W3-12 in the audit: the record names a running server under another
// name. Its key and its unattached address are in use, not orphans.
func TestAudit_AuditByIDSeesARenamedLiveRelay(t *testing.T) {
	f := newFake()
	f.seedServer("77", "daal-fsn1-oldname0", "fsn1", nil)
	f.seedSSHKey(relayA()+"-ephemeral", nil)
	f.seedFIP("fip-x", "203.0.113.5", "fsn1", "", ownedLabels(relayA()))
	audit, err := New(f).AuditAccount(context.Background(), []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", "77")})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range audit.Resources {
		if (r.Kind == provider.KindSSHKey || r.Kind == provider.KindFloatingIP) && r.Verdict == provider.VerdictOrphan {
			t.Errorf("%s %s called an orphan while its relay runs: %s", r.Kind, r.ID, r.Reason)
		}
	}
}

// KEPT-ID-CHECK: the adapter reads the address of an id.
func TestFloatingIPAddress_ReleaseChecksIPOfID(t *testing.T) {
	f := newFake()
	f.seedFIP("fip-k", "203.0.113.44", "fsn1", "", nil)
	p := New(f)
	ip, found, err := p.FloatingIPAddress(context.Background(), "fip-k")
	if err != nil || !found || !ip.Equal(net.ParseIP("203.0.113.44")) {
		t.Fatalf("got %v %v %v", ip, found, err)
	}
	if _, found, err := p.FloatingIPAddress(context.Background(), "fip-none"); err != nil || found {
		t.Fatalf("a missing id: found=%v err=%v", found, err)
	}
}

// F19: the record keeps the server's own IPv4 across a standby switch
// and an address change.
func TestPromoteStandby_PromoteSetsServerIPv4(t *testing.T) {
	f := newFake()
	seedStandby(f, "fip-s", "203.0.113.93", "1")
	rec := fipRecord()
	rec.PublicIP = net.ParseIP("203.0.113.50")
	rec.Standby = &provider.StandbyAddress{FloatingIPID: "fip-s", IP: net.ParseIP("203.0.113.93"), Mode: "sealed", Salt: "AAECAwQFBgcICQoL"}
	if _, _, err := New(f).PromoteStandby(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	if !rec.ServerIPv4.Equal(net.ParseIP("203.0.113.50")) || !rec.PublicIP.Equal(net.ParseIP("203.0.113.93")) {
		t.Fatalf("server_ipv4=%v public_ip=%v", rec.ServerIPv4, rec.PublicIP)
	}
}

func TestAssignFloatingIP_KeepsServerIPv4(t *testing.T) {
	f := newFake()
	f.seedFloatingIP("fip-n", "203.0.113.60", "fsn1", true)
	rec := fipRecord()
	rec.PublicIP = net.ParseIP("203.0.113.50")
	p := New(f)
	if err := p.AssignFloatingIP(context.Background(), rec, "fip-n"); err != nil {
		t.Fatal(err)
	}
	if !rec.ServerIPv4.Equal(net.ParseIP("203.0.113.50")) {
		t.Fatalf("server_ipv4=%v", rec.ServerIPv4)
	}
	// A second move keeps the first server address, not the floating IP.
	f.seedFloatingIP("fip-m", "203.0.113.61", "fsn1", true)
	if err := p.AssignFloatingIP(context.Background(), rec, "fip-m"); err != nil {
		t.Fatal(err)
	}
	if !rec.ServerIPv4.Equal(net.ParseIP("203.0.113.50")) {
		t.Fatalf("after a second move server_ipv4=%v", rec.ServerIPv4)
	}
}

func TestRelayAddresses_ServerPlusAttachedOnly(t *testing.T) {
	f := newFake()
	f.seedServer("1", "x", "fsn1", nil)
	f.servers["1"].PublicIP = net.ParseIP("203.0.113.50")
	f.seedFIP("a", "203.0.113.70", "fsn1", "1", nil)
	f.seedFIP("b", "203.0.113.71", "fsn1", "2", nil)
	f.seedFIP("c", "203.0.113.72", "fsn1", "", nil)
	got, err := New(f).RelayAddresses(context.Background(), recordFor(pubKeyA, "fsn1", "1"))
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, ip := range got {
		s = append(s, ip.String())
	}
	if strings.Join(s, ",") != "203.0.113.50,203.0.113.70" {
		t.Fatalf("addresses = %v", s)
	}
}
