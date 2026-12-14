package hetzner

// The daal-uses label: a server a relay took over with "use a server I
// already own" is stamped for that relay, and every path that deletes
// or judges a server honours the stamp. Without it, the old relay's
// record (on another device, or a stale row here) could still delete a
// server that now carries someone else's relay.

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

// seedTakenOver plants server "10": built for relayA (both marks, its
// name), then taken over by uses.
func (f *fakeClient) seedTakenOver(uses string) *ServerInfo {
	return f.seedServer("10", relayA(), "fsn1", usesLabels(relayA(), uses))
}

// --- writing the label -------------------------------------------------

func TestDaalUses_RebuildYoursStampsTheRelayAndKeepsTheOtherLabels(t *testing.T) {
	f := newFake()
	f.servers["4242"] = &ServerInfo{ID: "4242", Name: relayB(), Status: "running", Region: "fsn1",
		PublicIP: net.ParseIP("5.75.0.42"),
		Labels:   map[string]string{labelManagedBy: labelManagedByValue, labelRelay: relayB(), "env": "home"}}
	opts := liveOpts()
	opts.ExistingServerID = "4242"
	rec, err := New(f).Provision(context.Background(), opts)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if len(f.setLabelsCalls) != 1 {
		t.Fatalf("label writes = %d, want 1", len(f.setLabelsCalls))
	}
	got := f.servers["4242"].Labels
	want := derivedServerName(opts.PublisherPubKey, rec.Region)
	if got[labelUses] != want {
		t.Fatalf("daal-uses = %q, want %q (the relay the record derives)", got[labelUses], want)
	}
	if got["env"] != "home" || got[labelManagedBy] != labelManagedByValue || got[labelRelay] != relayB() {
		t.Fatalf("the other labels were not kept: %v", got)
	}
	// The relay that now runs there can still decommission it.
	if err := New(f).refuseReusedServer(context.Background(), rec, "4242"); err != nil {
		t.Fatalf("the new relay's own record is refused: %v", err)
	}
}

func TestDaalUses_ALabelWriteFailureStopsBeforeTheRebuild(t *testing.T) {
	f := newFake()
	f.servers["4242"] = &ServerInfo{ID: "4242", Name: "my-own-box", Status: "running", Region: "fsn1",
		PublicIP: net.ParseIP("5.75.0.42")}
	f.failServerSetLabels = errors.New("hcloud: forbidden")
	opts := liveOpts()
	opts.ExistingServerID = "4242"
	_, err := New(f).Provision(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "could not mark the server for this relay") {
		t.Fatalf("err = %v", err)
	}
	if f.serverRebuildCalls != 0 {
		t.Fatal("the server was rebuilt without the daal-uses mark")
	}
	if f.servers["4242"].Status != "running" {
		t.Fatal("the server was touched")
	}
}

func TestDaalUses_CreateAndAdoptWriteNoLabel(t *testing.T) {
	f := newFake()
	if _, err := New(f).Provision(context.Background(), liveOpts()); err != nil {
		t.Fatal(err)
	}
	if len(f.setLabelsCalls) != 0 {
		t.Fatalf("a create wrote labels: %v", f.setLabelsCalls)
	}
}

// --- the audit -----------------------------------------------------------

func TestDaalUses_AuditCallsATakenOverServerUnproven(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	a, err := New(f).AuditAccount(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := find(t, a, provider.KindServer, "10")
	if r.Verdict != provider.VerdictUnproven || r.Reason != "re-used by another relay" || r.Reclaimable {
		t.Fatalf("resource = %+v", r)
	}
	// The old relay's record does not make it in-use, nor unclaimed.
	a, _ = New(f).AuditAccount(context.Background(), []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", "")})
	if r := find(t, a, provider.KindServer, "10"); r.Verdict != provider.VerdictUnproven {
		t.Fatalf("with the old relay's record: %+v", r)
	}
}

func TestDaalUses_AClaimThroughDaalUsesIsInUse(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	rec := recordFor(pubKeyB, "hel1", "")
	rec.PublicIP = nil
	a, err := New(f).AuditAccountWithServers(context.Background(), []*provider.OperatorRecord{rec})
	if err != nil {
		t.Fatal(err)
	}
	if r := find(t, a, provider.KindServer, "10"); r.Verdict != provider.VerdictInUse || r.Relay != relayB() {
		t.Fatalf("resource = %+v", r)
	}
	ls := listed(t, a, "10")
	if ls.Claim == nil || ls.Claim.By != provider.ClaimByRelay || ls.Provable {
		t.Fatalf("listed = claim %+v provable %v", ls.Claim, ls.Provable)
	}
}

// The relay that took the server over keeps its one-shot key alive:
// its server stands behind it even though the name says relayA.
func TestDaalUses_TheTakingRelaysKeyIsInUse(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	f.seedSSHKey(relayB()+"-ephemeral-0badc0de", ownedLabels(relayB()))
	a, err := New(f).AuditAccount(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range a.Resources {
		if r.Kind == provider.KindSSHKey && r.Verdict != provider.VerdictInUse {
			t.Fatalf("key = %+v", r)
		}
	}
}

func TestDaalUses_ReclaimRefusesATakenOverServer(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
		provider.ReclaimOpts{IncludeUnclaimedServers: true})
	if err != nil {
		t.Fatal(err)
	}
	if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Deleted || o.Code != provider.ReclaimKeptUnproven {
		t.Fatalf("outcome = %+v", o)
	}
	if _, alive := f.servers["10"]; !alive {
		t.Fatal("reclaim deleted a server another relay took over")
	}
	// Even when the old relay's record names another server (the
	// two-servers shape that is otherwise deletable).
	rep, _ = New(f).ReclaimOrphansWithOpts(context.Background(), []*provider.OperatorRecord{recordFor(pubKeyB, "hel1", "77")},
		serverRef("10"), provider.ReclaimOpts{IncludeUnclaimedServers: true})
	if _, alive := f.servers["10"]; !alive {
		t.Fatalf("reclaim deleted a taken-over server: %+v", rep.Outcomes)
	}
}

// --- Decommission and Reprovision ---------------------------------------

func TestDaalUses_DecommissionRefusesAServerAnotherRelayRuns(t *testing.T) {
	cases := []struct {
		name string
		rec  func() *provider.OperatorRecord
	}{
		{"daal-uses names another relay", func() *provider.OperatorRecord { return recordFor(pubKeyA, "fsn1", "10") }},
		{"the record has no publisher key", func() *provider.OperatorRecord {
			r := recordFor(pubKeyA, "fsn1", "10")
			r.PublisherPubKey = nil
			return r
		}},
		{"the record has no region", func() *provider.OperatorRecord {
			r := recordFor(pubKeyA, "fsn1", "10")
			r.Region = ""
			return r
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.seedTakenOver(relayB())
			f.seedFirewall("10", []string{"10"})
			rep, err := New(f).Decommission(context.Background(), tc.rec())
			if !errors.Is(err, provider.ErrServerReused) {
				t.Fatalf("err = %v, want ErrServerReused", err)
			}
			if _, alive := f.servers["10"]; !alive || f.serverDeleteCalls != 0 || f.fwDeleteForSrvCalls != 0 {
				t.Fatal("the server or its firewall was touched")
			}
			if rep.ServerDeleted || rep.ServerID != "10" {
				t.Fatalf("report = %+v", rep)
			}
		})
	}
}

func TestDaalUses_DecommissionProceedsForTheRelayThatTookIt(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	rep, err := New(f).Decommission(context.Background(), recordFor(pubKeyB, "hel1", "10"))
	if err != nil {
		t.Fatal(err)
	}
	if _, alive := f.servers["10"]; alive || !rep.ServerDeleted {
		t.Fatalf("the relay that runs on the server could not remove it: %+v", rep)
	}
}

func TestDaalUses_DecommissionFindsTheServerByNameAndStillRefuses(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	// A record with no server id resolves relayA's server by name.
	_, err := New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", ""))
	if !errors.Is(err, provider.ErrServerReused) {
		t.Fatalf("err = %v", err)
	}
	if _, alive := f.servers["10"]; !alive {
		t.Fatal("deleted")
	}
}

func TestDaalUses_ReprovisionRefusesTheSame(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	err := New(f).Reprovision(context.Background(), recordFor(pubKeyA, "fsn1", "10"), provider.ReprovisionOpts{})
	if !errors.Is(err, provider.ErrServerReused) {
		t.Fatalf("err = %v, want ErrServerReused", err)
	}
	if _, alive := f.servers["10"]; !alive || f.serverDeleteCalls != 0 {
		t.Fatal("reprovision deleted a server another relay runs")
	}
	// The relay that took it may rebuild it.
	if err := New(f).Reprovision(context.Background(), recordFor(pubKeyB, "hel1", "10"), provider.ReprovisionOpts{}); err != nil {
		t.Fatal(err)
	}
	if _, alive := f.servers["10"]; alive {
		t.Fatal("the taking relay's reprovision did not delete")
	}
}

// A server that cannot be read is not deleted on a guess.
func TestDaalUses_UnreadableServerIsNotDeleted(t *testing.T) {
	f := newFake()
	f.seedTakenOver(relayB())
	f.serverByIDHook = func(string) (*ServerInfo, error) { return nil, errors.New("hcloud: 503") }
	if _, err := New(f).Decommission(context.Background(), recordFor(pubKeyA, "fsn1", "10")); err == nil {
		t.Fatal("decommission went on without reading the server")
	}
	if f.serverDeleteCalls != 0 {
		t.Fatal("deleted")
	}
}

// account-delete-server: a taken-over server is not provably Daal's, so
// it goes the unmarked way (server alone), and a record of the relay
// that took it refuses it.
func TestDaalUses_AccountDeleteServerHonoursTheStamp(t *testing.T) {
	f := newFake()
	s := f.seedListedServer("10", relayA(), "fsn1", "4.5100", usesLabels(relayA(), relayB()))
	f.seedSSHKey(relayA()+"-ephemeral-0badc0de", ownedLabels(relayA()))
	rec := recordFor(pubKeyB, "hel1", "")
	rec.PublicIP = nil
	rep := deleteServer(t, f, pickFor(s), rec)
	if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Code != provider.ReclaimKeptClaimed {
		t.Fatalf("with the taking relay's record: %+v", o)
	}
	rep = deleteServer(t, f, pickFor(s))
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted {
		t.Fatalf("without it: %+v", o)
	}
	if f.sshKeyDeleteCalls != 0 {
		t.Fatal("a taken-over server was swept as if it were provably Daal's")
	}
}
