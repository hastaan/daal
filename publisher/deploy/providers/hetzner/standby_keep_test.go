package hetzner

// KeepFloatingIPs (lane 2G, G4). After an address move the app may keep
// the old address answering until people's apps learn the new one. When
// that old address was once a promoted standby it still carries the
// standby label, and the stray sweep would release it (cutting off the
// people still on it) or adopt it as the next standby.

import (
	"context"
	"testing"
)

func TestStandbyStrays_KeptAddressIsNotAStray(t *testing.T) {
	f := newFake()
	seedStandby(f, "fip-kept", "203.0.113.94", "1") // attached to this relay's server
	rec := fipRecord()
	rec.FloatingIPID = "fip-now"
	p := New(f)
	strays, err := p.StandbyStrays(context.Background(), rec)
	if err != nil || len(strays) != 1 || strays[0].FloatingIPID != "fip-kept" {
		t.Fatalf("without the keep list: %v %v (the hole this closes)", strays, err)
	}
	p.KeepFloatingIPs([]string{"fip-kept", " "})
	strays, err = p.StandbyStrays(context.Background(), rec)
	if err != nil || len(strays) != 0 {
		t.Fatalf("with the keep list: %v %v", strays, err)
	}
	if _, err := p.RemoveStandby(context.Background(), rec, "fip-kept"); err == nil {
		t.Fatal("released a kept address as a standby")
	}
	if _, ok := f.fips["fip-kept"]; !ok {
		t.Fatal("the kept address left the account")
	}
}

func TestEnsureStandby_DoesNotAdoptAKeptAddress(t *testing.T) {
	f := newFake()
	seedStandby(f, "fip-kept", "203.0.113.94", "1")
	rec := fipRecord()
	p := New(f)
	p.KeepFloatingIPs([]string{"fip-kept"})
	res, err := p.EnsureStandby(context.Background(), rec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Adopted || res.Standby.FloatingIPID == "fip-kept" || len(res.Strays) != 0 || !res.Created {
		t.Fatalf("res = %+v, want a fresh rent that leaves the kept address alone", res)
	}
	if f.fips["fip-kept"].ServerID != "1" {
		t.Fatal("the kept address moved")
	}
}
