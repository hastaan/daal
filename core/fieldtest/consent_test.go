//go:build !nofieldtest

package fieldtest

import (
	"testing"
)

// The plugin's VPN permission step (field finding 2026-12-15: another
// app's Always-on VPN closed Android's permission screen unseen, and
// the report held nothing about it): its words reach the bundle's life
// with elapsed_ms and other_vpn; the net record's other_vpn reaches
// networks. A blocked step begins no outage (no VPN was ever up).
func TestEvent_VPNPermissionStepIsRecorded(t *testing.T) {
	r := newRig(t)
	s := r.start()
	for _, raw := range []string{
		`{"kind":"vpn","what":"consent_asked","gen":0,"origin":"user","why":"prepare","retry":0,"other_vpn":true}`,
		`{"kind":"vpn","what":"consent_blocked","gen":0,"origin":"user","why":"fast_return","retry":0,"elapsed_ms":180,"other_vpn":true}`,
		`{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":false,"sim_mccmnc":"","sim_operator":"","net_operator":"","dns":["192.168.1.1"],"private_dns":"off","other_vpn":true}`,
	} {
		ev, err := ParseEvent([]byte(raw), r.clk.now())
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		s.Event(ev)
	}
	r.sync()
	s.mu.Lock()
	want := s.s.WantSince
	s.mu.Unlock()
	if want != "" {
		t.Fatalf("a refused permission began an outage at %s", want)
	}
	if !s.makeReport("person", nil) {
		t.Fatal("bundle not made")
	}
	b := r.open(r.outbox()[0].RID)
	var asked, blocked bool
	for _, l := range b.Life {
		if l.VPN == nil {
			continue
		}
		switch l.VPN.What {
		case "consent_asked":
			asked = l.VPN.ElapsedMS == nil && l.VPN.OtherVPN != nil && *l.VPN.OtherVPN
		case "consent_blocked":
			blocked = l.VPN.ElapsedMS != nil && *l.VPN.ElapsedMS == 180 && l.VPN.OtherVPN != nil && *l.VPN.OtherVPN && l.VPN.Why == "fast_return"
		}
	}
	if !asked || !blocked {
		t.Fatalf("life: asked %v blocked %v: %+v", asked, blocked, b.Life)
	}
	if len(b.Networks) == 0 || b.Networks[len(b.Networks)-1].OtherVPN == nil || !*b.Networks[len(b.Networks)-1].OtherVPN {
		t.Fatalf("networks: %+v", b.Networks)
	}
}

func TestEvent_VPNPermissionStepShapes(t *testing.T) {
	r := newRig(t)
	// Older phones send neither member: nothing changes for them.
	ev, err := ParseEvent([]byte(`{"kind":"vpn","what":"start_failed","gen":0,"origin":"user","why":"securityexception","retry":0}`), r.clk.now())
	if err != nil || ev.Life.VPN.ElapsedMS != nil || ev.Life.VPN.OtherVPN != nil {
		t.Fatalf("%+v %v", ev.Life, err)
	}
	for _, bad := range []string{
		`{"kind":"vpn","what":"consent","gen":0,"origin":"user","why":"","retry":0}`,
		`{"kind":"vpn","what":"consent_denied","gen":0,"origin":"user","why":"person","retry":0,"elapsed_ms":-1}`,
		`{"kind":"vpn","what":"consent_denied","gen":0,"origin":"user","why":"person","retry":0,"other_vpn":"yes"}`,
		`{"kind":"vpn","what":"consent_denied","gen":0,"origin":"user","why":"person","retry":0,"other_vpn_app":"com.psiphon3"}`,
		`{"kind":"net","type":"wifi","sim_mccmnc":"","sim_operator":"","net_operator":"","other_vpn":1}`,
		// Optional, never null: the desktop checker refuses these too.
		`{"kind":"vpn","what":"consent_denied","gen":0,"origin":"user","why":"person","retry":0,"elapsed_ms":null}`,
		`{"kind":"vpn","what":"consent_denied","gen":0,"origin":"user","why":"person","retry":0,"other_vpn":null}`,
		`{"kind":"net","type":"wifi","sim_mccmnc":"","sim_operator":"","net_operator":"","other_vpn":null}`,
	} {
		if _, err := ParseEvent([]byte(bad), r.clk.now()); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
