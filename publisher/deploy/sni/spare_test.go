package sni

import (
	"reflect"
	"testing"
)

// IDs are in packs people hold: this table may grow and rows may go, but
// a number never comes to mean another host.
func TestPoolIDsArePermanent(t *testing.T) {
	want := map[int]string{
		1:  "mirror.de.leaseweb.net",
		2:  "mirror.eu.oneandone.net",
		3:  "mirror.xtom.de",
		4:  "mirror.dogado.de",
		5:  "ftp.plusline.net",
		6:  "mirror.init7.net",
		7:  "mirrors.dotsrc.org",
		8:  "ftp.lysator.liu.se",
		9:  "mirror.nsc.liu.se",
		10: "mirror.bahnhof.net",
		11: "mirror.wdc1.us.leaseweb.net",
		12: "mirror.us.oneandone.net",
		13: "mirrors.kernel.org",
		14: "mirrors.mit.edu",
		15: "mirror.sfo12.us.leaseweb.net",
		16: "mirrors.ocf.berkeley.edu",
		17: "mirror.arizona.edu",
		18: "mirror.sg.leaseweb.net",
		19: "mirror.xtom.sg",
		20: "mirror.sg.gs",
		21: "mirror.aarnet.edu.au",
	}
	seen := map[int]bool{}
	for _, e := range pool {
		if e.ID < 1 || e.ID > lastID || seen[e.ID] {
			t.Errorf("%s: id %d (last %d, used already: %v)", e.Host, e.ID, lastID, seen[e.ID])
		}
		seen[e.ID] = true
		if want[e.ID] != e.Host {
			t.Errorf("id %d is %q here and %q in this test: add a new row's line, never change one", e.ID, e.Host, want[e.ID])
		}
	}
	if len(want) != lastID {
		t.Errorf("%d lines here, last id %d", len(want), lastID)
	}
}

func TestSpare(t *testing.T) {
	differ := false
	for region, zone := range regionZones {
		cover := Pick("x", region)
		got := Spare("1", region, SpareNames, cover)
		if len(got) < 2 {
			t.Errorf("%s: %d names", region, len(got))
		}
		for _, e := range got {
			if e.Zone != zone || e.Host == cover {
				t.Errorf("%s: %s (zone %v, cover %s)", region, e.Host, e.Zone, cover)
			}
		}
		if !reflect.DeepEqual(got, Spare("1", region, SpareNames, cover)) {
			t.Errorf("%s: not stable", region)
		}
		differ = differ || !reflect.DeepEqual(got, Spare("2", region, SpareNames, cover))
	}
	if !differ {
		t.Error("two relays always get the same list")
	}
}
