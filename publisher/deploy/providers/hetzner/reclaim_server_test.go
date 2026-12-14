package hetzner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"daal/publisher/deploy/provider"
)

// seedUnclaimedRelay plants a labelled server for relayA with its
// firewall, a stale one-shot key and an unattached reserved address —
// what a setup finished on another phone (or a lost record) leaves.
func seedUnclaimedRelay(f *fakeClient) {
	f.seedServer("10", relayA(), "fsn1", ownedLabels(relayA()))
	f.seedFirewall("10", nil)
	f.seedSSHKey(relayA()+"-ephemeral-0badc0de", ownedLabels(relayA()))
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
}

func serverRef(id string) []provider.ResourceRef {
	return []provider.ResourceRef{{Kind: provider.KindServer, ID: id}}
}

func TestReclaimServer_DeletesANamedUnclaimedDaalServerAndEverythingWithIt(t *testing.T) {
	f := newFake()
	seedUnclaimedRelay(f)
	rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
		provider.ReclaimOpts{IncludeUnclaimedServers: true})
	if err != nil {
		t.Fatal(err)
	}
	if o := outcomeFor(t, rep, provider.KindServer, "10"); !o.Deleted || o.Code != provider.ReclaimDeleted {
		t.Fatalf("server outcome = %+v", o)
	}
	if len(f.servers) != 0 {
		t.Fatal("the server is still billing")
	}
	if len(f.ensuredFirewalls) != 0 {
		t.Error("its firewall was left behind")
	}
	if len(f.sshKeys) != 0 {
		t.Error("its one-shot key was left behind")
	}
	if _, ok := f.fips["fip-1"]; ok {
		t.Error("its reserved address is still billing")
	}
	if o := outcomeFor(t, rep, provider.KindFloatingIP, "fip-1"); o.Code != provider.ReclaimReleased {
		t.Errorf("address outcome = %+v", o)
	}
}

func TestReclaimServer_NeverWithoutTheFlagOrWithoutNamingIt(t *testing.T) {
	cases := []struct {
		name string
		only []provider.ResourceRef
		opts provider.ReclaimOpts
	}{
		{"named but no flag", serverRef("10"), provider.ReclaimOpts{}},
		{"flag but the server is not named", []provider.ResourceRef{{Kind: provider.KindFloatingIP, ID: "fip-1"}}, provider.ReclaimOpts{IncludeUnclaimedServers: true}},
		{"flag and no --only at all", nil, provider.ReclaimOpts{IncludeUnclaimedServers: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			seedUnclaimedRelay(f)
			if _, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, tc.only, tc.opts); err != nil {
				t.Fatal(err)
			}
			if _, alive := f.servers["10"]; !alive {
				t.Fatal("a server was deleted without being named with the flag")
			}
		})
	}
}

func TestReclaimServer_RefusesWhatItCannotProve(t *testing.T) {
	t.Run("a record claims the server id", func(t *testing.T) {
		f := newFake()
		seedUnclaimedRelay(f)
		rec := recordFor(pubKeyB, "hel1", "10") // another relay's record naming id 10
		rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), []*provider.OperatorRecord{rec}, serverRef("10"),
			provider.ReclaimOpts{IncludeUnclaimedServers: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, alive := f.servers["10"]; !alive {
			t.Fatal("deleted a server a record claims")
		}
		if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Deleted || o.Code == provider.ReclaimDeleted {
			t.Fatalf("outcome = %+v", o)
		}
	})
	t.Run("unlabelled server named like a relay", func(t *testing.T) {
		f := newFake()
		f.seedServer("10", relayA(), "fsn1", nil)
		rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
			provider.ReclaimOpts{IncludeUnclaimedServers: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, alive := f.servers["10"]; !alive {
			t.Fatal("deleted an unlabelled server")
		}
		if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Code != provider.ReclaimKeptUnproven {
			t.Fatalf("outcome = %+v, want kept_unproven", o)
		}
	})
	t.Run("labels name a different relay than the server's name", func(t *testing.T) {
		f := newFake()
		f.seedServer("10", relayA(), "fsn1", ownedLabels(relayB()))
		rep, _ := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
			provider.ReclaimOpts{IncludeUnclaimedServers: true})
		if _, alive := f.servers["10"]; !alive {
			t.Fatal("deleted a server whose labels do not match its name")
		}
		if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Code != provider.ReclaimKeptNotDaal {
			t.Fatalf("outcome = %+v, want kept_not_daal", o)
		}
	})
	t.Run("server list unreadable", func(t *testing.T) {
		f := newFake()
		seedUnclaimedRelay(f)
		f.failServerList = errors.New("503")
		rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
			provider.ReclaimOpts{IncludeUnclaimedServers: true})
		if err == nil {
			t.Fatal("reclaim ran on an incomplete server list")
		}
		if _, alive := f.servers["10"]; !alive {
			t.Fatal("deleted a server while the list was unreadable")
		}
		if o := outcomeFor(t, rep, provider.KindServer, "10"); o.Code != provider.ReclaimKeptListUnreadable {
			t.Fatalf("outcome = %+v, want kept_list_unreadable", o)
		}
	})
}

// The two-servers case: a record claims the relay but names another
// server id. The second server is deletable; the record's own is not,
// and the relay's address the record names is kept.
func TestReclaimServer_SecondServerForARelayIsDeletableTheRecordedOneIsNot(t *testing.T) {
	f := newFake()
	f.seedServer("10", relayA(), "fsn1", ownedLabels(relayA()))
	f.seedServer("77", "relay-a-own", "fsn1", nil) // the record's own server
	f.seedFIP("fip-1", "198.51.100.9", "fsn1", "", ownedLabels(relayA()))
	rec := recordFor(pubKeyA, "fsn1", "77")
	rec.FloatingIPID = "fip-1"
	rep, err := New(f).ReclaimOrphansWithOpts(context.Background(), []*provider.OperatorRecord{rec}, serverRef("10"),
		provider.ReclaimOpts{IncludeUnclaimedServers: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, alive := f.servers["10"]; alive {
		t.Fatalf("second server survived: %+v", rep.Outcomes)
	}
	if _, ok := f.fips["fip-1"]; !ok {
		t.Fatal("released an address a record still names")
	}
	// The relay still runs on server 77: none of its addresses is
	// touched, and the report says so.
	said := false
	for _, w := range rep.Warnings {
		said = said || strings.Contains(w, "addresses were left in place")
	}
	if !said {
		t.Fatalf("no word about the kept addresses: %v", rep.Warnings)
	}
}

func TestAudit_ReportsRecordIndexAndAddresses(t *testing.T) {
	f := newFake()
	f.seedServer("10", relayB(), "hel1", ownedLabels(relayB()))
	f.seedFIP("fip-1", "198.51.100.9", "hel1", "", ownedLabels(relayB()))
	recs := []*provider.OperatorRecord{recordFor(pubKeyA, "fsn1", ""), recordFor(pubKeyB, "hel1", "10")}
	a, err := New(f).AuditAccount(context.Background(), recs)
	if err != nil {
		t.Fatal(err)
	}
	idx := map[string]int{}
	for _, k := range a.Known {
		idx[k.Relay] = k.RecordIndex
	}
	if idx[relayA()] != 0 || idx[relayB()] != 1 {
		t.Fatalf("record_index = %v, want relayA:0 relayB:1", idx)
	}
	if got := find(t, a, provider.KindServer, "10").Address; got != "5.75.0.10" {
		t.Errorf("server address = %q", got)
	}
	if got := find(t, a, provider.KindFloatingIP, "fip-1").Address; got != "198.51.100.9" {
		t.Errorf("address = %q", got)
	}
}

// provablyDaalCase is one row of the shared Daal-proven table. The same
// table drives reclaim (here) and the account list's `provable` flag
// (audit_servers_test.go), so the two cannot disagree about a server.
type provablyDaalCase struct {
	name       string
	serverName string
	labels     map[string]string
	want       bool
}

func provablyDaalCases() []provablyDaalCase {
	return []provablyDaalCase{
		{"both labels plus the derived name", relayA(), ownedLabels(relayA()), true},
		{"missing managed-by", relayA(), map[string]string{labelRelay: relayA()}, false},
		{"managed-by has another value", relayA(), map[string]string{labelManagedBy: "someone-else", labelRelay: relayA()}, false},
		{"daal-relay names another relay", relayA(), ownedLabels(relayB()), false},
		{"name is not the derived shape", "web-1", ownedLabels("web-1"), false},
		{"no labels", relayA(), nil, false},
		{"daal-uses names another relay", relayA(), usesLabels(relayA(), relayB()), false},
		{"daal-uses equals its own name", relayA(), usesLabels(relayA(), relayA()), true},
	}
}

// usesLabels is a Daal server for relay, taken over by uses (the
// daal-uses stamp "use a server I already own" writes).
func usesLabels(relay, uses string) map[string]string {
	l := ownedLabels(relay)
	l[labelUses] = uses
	return l
}

func TestProvablyDaal_Table(t *testing.T) {
	for _, tc := range provablyDaalCases() {
		t.Run(tc.name, func(t *testing.T) {
			if got := provablyDaal(tc.serverName, tc.labels); got != tc.want {
				t.Fatalf("provablyDaal(%q, %v) = %v, want %v", tc.serverName, tc.labels, got, tc.want)
			}
			// Reclaim's server delete obeys the same rule: it deletes
			// exactly the servers the predicate proves.
			f := newFake()
			f.seedServer("10", tc.serverName, "fsn1", tc.labels)
			if _, err := New(f).ReclaimOrphansWithOpts(context.Background(), nil, serverRef("10"),
				provider.ReclaimOpts{IncludeUnclaimedServers: true}); err != nil {
				t.Fatal(err)
			}
			_, alive := f.servers["10"]
			if alive == tc.want {
				t.Fatalf("reclaim deleted=%v, want %v", !alive, tc.want)
			}
		})
	}
}
