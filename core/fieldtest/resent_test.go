//go:build !nofieldtest

package fieldtest

import (
	"strings"
	"testing"
)

// Field finding 2026-12-15: test mode came on after the process had
// started, so the engine had ignored its process_start and the report's
// device block was empty. The plugin sends it again marked `resent`: the
// device facts reach the bundle, but no Life entry and no restart report
// (the process did not start then).
func TestEvent_ResentProcessStartCarriesTheDeviceOnly(t *testing.T) {
	r := newRig(t)
	s := r.start()
	// A crash exit with the VPN wanted but not running: as a first send
	// this fires `restart`; resent it must not.
	raw := `{"kind":"process_start","exit":{"reason":"low_memory"},"vpn_wanted":true,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F","low_ram":true,"resent":true}`
	ev, err := ParseEvent([]byte(raw), r.clk.now())
	if err != nil {
		t.Fatal(err)
	}
	if ev.Life != nil || ev.Restart || ev.Device == nil {
		t.Fatalf("resent: life %v restart %v device %v", ev.Life, ev.Restart, ev.Device)
	}
	s.Event(ev)
	r.sync()
	if got := strings.Join(r.triggers(), ","); strings.Contains(got, "restart") {
		t.Fatalf("a resent process_start fired restart: %s", got)
	}
	if !s.makeReport("person", nil) {
		t.Fatal("bundle not made")
	}
	b := r.open(r.outbox()[len(r.outbox())-1].RID)
	d := b.Device
	if d.SDK != 30 || d.Maker != "samsung" || d.Model != "SM-A125F" || d.Release != "11" || d.LowRAM == nil || !*d.LowRAM {
		t.Fatalf("device: %+v", d)
	}
	for _, l := range b.Life {
		if l.ProcessStart != nil {
			t.Fatalf("a resent process_start made a life entry: %+v", l)
		}
	}
}

func TestEvent_ResentShapes(t *testing.T) {
	now := newRig(t).clk.now()
	base := `{"kind":"process_start","exit":{"reason":"unknown"},"vpn_wanted":false,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F"`
	// resent false is a first send.
	ev, err := ParseEvent([]byte(base+`,"resent":false}`), now)
	if err != nil || ev.Life == nil || ev.Device == nil {
		t.Fatalf("resent false: %v %+v", err, ev)
	}
	for _, bad := range []string{`,"resent":null}`, `,"resent":1}`, `,"resent":"yes"}`} {
		if _, err := ParseEvent([]byte(base+bad), now); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}
