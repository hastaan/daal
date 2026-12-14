package hetzner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

// --- D4: decommission releases every address Daal reserved ---

func addrFor(t *testing.T, out []provider.AddressOutcome, id string) provider.AddressOutcome {
	t.Helper()
	for _, a := range out {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no outcome for address %s: %+v", id, out)
	return provider.AddressOutcome{}
}

func TestReleaseRelayAddresses_ReleasesDaalsKeepsTheRest(t *testing.T) {
	f := newFake()
	// The record's own address, labelled for this relay.
	f.seedFIP("fip-rec", "198.51.100.1", "fsn1", "", ownedLabels(relayA()))
	// A second labelled address the record does not name (an L3 swap
	// that never got written back).
	f.seedFIP("fip-extra", "198.51.100.2", "fsn1", "", ownedLabels(relayA()))
	// Labelled for this relay but attached to some other server.
	f.seedFIP("fip-other", "198.51.100.3", "fsn1", "99", ownedLabels(relayA()))
	// The person's own address, named by the record but unlabelled.
	f.seedFIP("fip-mine", "198.51.100.4", "fsn1", "", nil)
	// Another relay's address: never touched, never mentioned.
	f.seedFIP("fip-b", "198.51.100.5", "hel1", "", ownedLabels(relayB()))

	rec := recordFor(pubKeyA, "fsn1", "10")
	rec.FloatingIPID = "fip-rec"
	out := New(f).ReleaseRelayAddresses(context.Background(), rec, "10")

	if a := addrFor(t, out, "fip-rec"); !a.Released || a.Code != provider.AddrReleased || a.IP != "198.51.100.1" {
		t.Errorf("record's address: %+v", a)
	}
	if a := addrFor(t, out, "fip-extra"); a.Code != provider.AddrReleased {
		t.Errorf("unrecorded labelled address: %+v", a)
	}
	if a := addrFor(t, out, "fip-other"); a.Released || a.Code != provider.AddrStillAttached {
		t.Errorf("address on another server: %+v", a)
	}
	for _, id := range []string{"fip-rec", "fip-extra"} {
		if _, ok := f.fips[id]; ok {
			t.Errorf("%s still reserved", id)
		}
	}
	for _, id := range []string{"fip-other", "fip-b"} {
		if _, ok := f.fips[id]; !ok {
			t.Errorf("%s was released but is not this relay's to release", id)
		}
	}
	for _, a := range out {
		if a.ID == "fip-b" {
			t.Errorf("another relay's address appears in the report: %+v", a)
		}
	}

	// The person's own address named by the record: kept, said so.
	rec.FloatingIPID = "fip-mine"
	out = New(f).ReleaseRelayAddresses(context.Background(), rec, "10")
	if a := addrFor(t, out, "fip-mine"); a.Released || a.Code != provider.AddrNotDaal {
		t.Errorf("person's own address: %+v", a)
	}
	if _, ok := f.fips["fip-mine"]; !ok {
		t.Error("released an address Daal did not reserve")
	}
}

func TestReleaseRelayAddresses_AFailedReleaseIsReported(t *testing.T) {
	f := newFake()
	f.seedFIP("fip-rec", "198.51.100.1", "fsn1", "", ownedLabels(relayA()))
	f.failFloatingIPDelete = errors.New("503 from the cloud")
	rec := recordFor(pubKeyA, "fsn1", "10")
	rec.FloatingIPID = "fip-rec"
	out := New(f).ReleaseRelayAddresses(context.Background(), rec, "10")
	if a := addrFor(t, out, "fip-rec"); a.Released || a.Code != provider.AddrReleaseFailed || a.Error == "" {
		t.Fatalf("failed release reported as %+v", a)
	}
}

func TestReleaseRelayAddresses_AnUnreadableListIsAFailureNotSilence(t *testing.T) {
	f := newFake()
	f.failFloatingIPList = errors.New("503")
	out := New(f).ReleaseRelayAddresses(context.Background(), recordFor(pubKeyA, "fsn1", "10"), "10")
	if len(out) != 1 || out[0].Code != provider.AddrReleaseFailed {
		t.Fatalf("an unreadable address list must be release_failed (something may still bill): %+v", out)
	}
}

// A retried teardown: the first attempt deleted the server, then the
// API errors on the second delete. The server is provably gone, so it
// counts as deleted (contract D1-GO decommission).
func TestDecommission_AServerThatIsAlreadyGoneCountsAsDeleted(t *testing.T) {
	f := newFake()
	f.failServerDelete = errors.New("404-ish: server not found")
	rep, err := New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", "10"))
	if err != nil {
		t.Fatalf("a missing server failed the teardown: %v (%+v)", err, rep)
	}
	if !rep.ServerDeleted {
		t.Fatalf("server_deleted=false for a server that does not exist: %+v", rep)
	}
	// And a server that IS still there with a failing delete is not.
	f.seedServer("10", relayA(), "fsn1", ownedLabels(relayA()))
	rep, err = New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", "10"))
	if err == nil || rep.ServerDeleted {
		t.Fatalf("a surviving server was reported deleted: %+v %v", rep, err)
	}
}

// --- D3: server state ---

func TestServerState_MapsHetznerStatuses(t *testing.T) {
	f := newFake()
	p := New(f)
	for status, want := range map[string]string{
		"running": provider.ServerRunning, "off": provider.ServerStopped, "stopping": provider.ServerStopped,
		"initializing": provider.ServerStarting, "starting": provider.ServerStarting, "rebuilding": provider.ServerStarting,
	} {
		s := f.seedServer("10", relayA(), "fsn1", ownedLabels(relayA()))
		s.Status = status
		got, err := p.ServerState(context.Background(), recordFor(pubKeyA, "fsn1", "10"))
		if err != nil || got != want {
			t.Errorf("status %q: got %q, %v; want %q", status, got, err, want)
		}
	}
	delete(f.servers, "10")
	if got, err := p.ServerState(context.Background(), recordFor(pubKeyA, "fsn1", "10")); err != nil || got != provider.ServerMissing {
		t.Errorf("gone server: %q, %v", got, err)
	}
	// No id on the record: found by the derived name.
	f.seedServer("11", relayA(), "fsn1", ownedLabels(relayA()))
	if got, err := p.ServerState(context.Background(), recordFor(pubKeyA, "fsn1", "")); err != nil || got != provider.ServerRunning {
		t.Errorf("by derived name: %q, %v", got, err)
	}
}

// Phone walk 2026-12-14: "Delete the server too" on a relay whose server
// was removed in the console said "Server deleted". The report now says
// it was already gone, and asks the API to delete nothing; a server that
// was there is still reported deleted now, not "already gone".
func TestDecommission_AServerGoneBeforehandIsReportedAlreadyGone(t *testing.T) {
	f := newFake()
	rep, err := New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", "10"))
	if err != nil {
		t.Fatalf("a missing server failed the teardown: %v (%+v)", err, rep)
	}
	if !rep.ServerDeleted || !rep.ServerAlreadyGone {
		t.Fatalf("a server gone beforehand: want deleted and already gone, got %+v", rep)
	}
	if f.serverDeleteCalls != 0 {
		t.Fatalf("a server that is not there was deleted %d time(s)", f.serverDeleteCalls)
	}

	f.seedServer("10", relayA(), "fsn1", ownedLabels(relayA()))
	rep, err = New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", "10"))
	if err != nil {
		t.Fatalf("teardown: %v", err)
	}
	if !rep.ServerDeleted || rep.ServerAlreadyGone {
		t.Fatalf("a server deleted now: want deleted and not already gone, got %+v", rep)
	}
	if _, still := f.servers["10"]; still {
		t.Fatal("the server is still there")
	}
}

// Phone walk 2026-12-14: rebuilding SV-A "Same place" deleted its server
// and left that server's firewall daal-relay-180789208 on the account.
// The rebuild's delete now takes the old server's firewall with it; a
// firewall another server still sits behind is kept and said.
func TestReprovision_TheOldServersFirewallGoesWithIt(t *testing.T) {
	f := newFake()
	p := New(f)
	rec, err := p.Provision(context.Background(), seededOpts(0x5b))
	if err != nil {
		t.Fatal(err)
	}
	old := rec.ServerID
	if _, ok := f.ensuredFirewalls[old]; !ok {
		t.Fatalf("provision made no firewall for server %s", old)
	}
	var notes []string
	if err := p.Reprovision(context.Background(), rec, provider.ReprovisionOpts{Warn: func(s string) { notes = append(notes, s) }}); err != nil {
		t.Fatalf("Reprovision: %v", err)
	}
	if _, left := f.ensuredFirewalls[old]; left {
		t.Fatalf("the old server's firewall %s was left on the account", firewallNameForServer(old))
	}
	if len(notes) != 0 {
		t.Fatalf("a clean sweep said something: %q", notes)
	}

	// Shared with another server: kept, and the rebuild still goes on.
	rec2, err := p.Provision(context.Background(), seededOpts(0x5c))
	if err != nil {
		t.Fatal(err)
	}
	fw := f.ensuredFirewalls[rec2.ServerID]
	f.fwAppliedTo[fw] = append(f.fwAppliedTo[fw], "777")
	notes = nil
	if err := p.Reprovision(context.Background(), rec2, provider.ReprovisionOpts{Warn: func(s string) { notes = append(notes, s) }}); err != nil {
		t.Fatalf("Reprovision with a shared firewall: %v", err)
	}
	if _, kept := f.ensuredFirewalls[rec2.ServerID]; !kept {
		t.Fatal("a firewall another server sits behind was deleted")
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "was kept") {
		t.Fatalf("the kept firewall was not said: %q", notes)
	}

	// A failing firewall delete does not fail the rebuild: the old
	// server is already gone.
	rec3, err := p.Provision(context.Background(), seededOpts(0x5d))
	if err != nil {
		t.Fatal(err)
	}
	f.failFirewallDelete = errors.New("boom")
	notes = nil
	if err := p.Reprovision(context.Background(), rec3, provider.ReprovisionOpts{Warn: func(s string) { notes = append(notes, s) }}); err != nil {
		t.Fatalf("a firewall that could not be deleted failed the rebuild: %v", err)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "could not delete the old server's firewall") {
		t.Fatalf("the failed delete was not said: %q", notes)
	}
}
