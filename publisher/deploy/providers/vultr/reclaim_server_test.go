package vultr

import (
	"context"
	"testing"

	"daal/publisher/deploy/provider"
)

func TestReclaimServer_VultrDeletesANamedUnclaimedInstanceAndItsLeftovers(t *testing.T) {
	f := newFakeVultr(t)
	p, rec := mustProvision(t, f, mkOpts())
	f.rips["rip-x"] = &wireReservedIP{ID: "rip-x", Region: testRegion, IPType: "v4", Subnet: "95.179.20.9",
		SubnetSize: 32, Label: ownershipMark(relayLabel(), "fip-1")}
	only := []provider.ResourceRef{{Kind: provider.KindServer, ID: rec.ServerID}}

	// Without the flag: kept.
	rep, err := p.ReclaimOrphansWithOpts(context.Background(), nil, only, provider.ReclaimOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.instances) != 1 {
		t.Fatal("deleted an instance without --include-unclaimed-servers")
	}
	if rep.Outcomes[0].Code != provider.ReclaimKeptUnsupported {
		t.Fatalf("outcome = %+v, want kept_unsupported", rep.Outcomes[0])
	}

	rep, err = p.ReclaimOrphansWithOpts(context.Background(), nil, only, provider.ReclaimOpts{IncludeUnclaimedServers: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.instances) != 0 {
		t.Fatalf("instance survived: %+v", rep.Outcomes)
	}
	if _, ok := f.rips["rip-x"]; ok {
		t.Fatal("its reserved IP is still billing")
	}
	if len(f.groups) != 0 {
		t.Errorf("its firewall group was left behind: %+v", rep.Outcomes)
	}
}

func TestReclaimServer_VultrRefusesAnInstanceARecordClaims(t *testing.T) {
	f := newFakeVultr(t)
	p, rec := mustProvision(t, f, mkOpts())
	other := *rec
	other.PublisherPubKey = make([]byte, 32) // a different relay's record naming this id
	only := []provider.ResourceRef{{Kind: provider.KindServer, ID: rec.ServerID}}
	if _, err := p.ReclaimOrphansWithOpts(context.Background(), []*provider.OperatorRecord{&other}, only,
		provider.ReclaimOpts{IncludeUnclaimedServers: true}); err != nil {
		t.Fatal(err)
	}
	if len(f.instances) != 1 {
		t.Fatal("deleted an instance a record names")
	}
}

// provablyDaalCase is one row of the shared Daal-proven table. The same
// table drives reclaim (here) and the account list's `provable` flag
// (audit_servers_test.go), so the two cannot disagree about an instance.
type provablyDaalCase struct {
	name  string
	label string
	tags  []string
	want  bool
}

func provablyDaalCases() []provablyDaalCase {
	other := derivedInstanceLabel(make([]byte, 32), "ams")
	return []provablyDaalCase{
		{"both tags plus the derived label", relayLabel(), []string{tagManagedBy, tagRelayPrefix + relayLabel()}, true},
		{"missing managed-by", relayLabel(), []string{tagRelayPrefix + relayLabel()}, false},
		{"daal-relay names another relay", relayLabel(), []string{tagManagedBy, tagRelayPrefix + other}, false},
		{"label is not the derived shape", "web-1", []string{tagManagedBy, tagRelayPrefix + "web-1"}, false},
		{"no tags", relayLabel(), nil, false},
	}
}

func TestProvablyDaal_Table(t *testing.T) {
	for _, tc := range provablyDaalCases() {
		t.Run(tc.name, func(t *testing.T) {
			if got := provablyDaal(tc.label, tc.tags); got != tc.want {
				t.Fatalf("provablyDaal(%q, %v) = %v, want %v", tc.label, tc.tags, got, tc.want)
			}
			// Reclaim's server delete obeys the same rule.
			f := newFakeVultr(t)
			f.instances["inst-1"] = &wireInstance{ID: "inst-1", Label: tc.label, Status: "active",
				Plan: testPlan, Region: testRegion, MainIP: "78.141.10.5", Tags: tc.tags}
			only := []provider.ResourceRef{{Kind: provider.KindServer, ID: "inst-1"}}
			if _, err := f.provider(t).ReclaimOrphansWithOpts(context.Background(), nil, only,
				provider.ReclaimOpts{IncludeUnclaimedServers: true}); err != nil {
				t.Fatal(err)
			}
			_, alive := f.instances["inst-1"]
			if alive == tc.want {
				t.Fatalf("reclaim deleted=%v, want %v", !alive, tc.want)
			}
		})
	}
}

// date_created and backups reach InstanceInfo; a time that does not
// parse is zero, never a guess.
func TestInstanceInfo_CreatedAndBackups(t *testing.T) {
	w := &wireInstance{ID: "i", DateCreated: "2026-11-19T10:02:11+00:00", Backups: "enabled"}
	info := w.toInfo()
	if info.Created.Unix() != 1795082531 || !info.BackupsOn {
		t.Fatalf("info = %+v", info)
	}
	w = &wireInstance{ID: "i", DateCreated: "yesterday", Backups: "disabled"}
	info = w.toInfo()
	if !info.Created.IsZero() || info.BackupsOn {
		t.Fatalf("info = %+v", info)
	}
}
