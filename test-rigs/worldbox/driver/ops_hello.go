package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func init() { Ops["hello"] = opHello }

// helloFamilies are the families whose hello name the wizard's switch
// moves (specs/relay-v1.7.0.md §5): the pinned families. naive derives
// its name from the certificate, REALITY and shadowsocks carry none of
// the relay's own.
var helloFamilies = []string{"websocket-tls", "hysteria2", "anytls", "tuic"}

// opHello: both forms of the hello connect (wave 3 gate line, NAME-HELLO).
//
// The relay has a site name (the helper drew one at provision). The
// publisher signs with the switch ON (the wizard's default: bind-and-sign
// --hello-name <site>), a fresh recipient's file is minted from that,
// and a phone connects on every pinned family under test. Then the
// publisher turns the switch OFF and signs again (no --hello-name: the
// address, today's form), a new file, and the same phone sessions.
// Then ON again: the phone that holds the OFF file is not involved, the
// switch only reaches people through their next file or update.
//
// On an old-template relay (--old-template, old_template.go) the record
// holds no site name, so the switch changes nothing: every mode signs
// the address and the hello carries no name.
//
//	<mode>.signed.server_name   every pinned route's signed endpoint
//	                            names the site (on) or the address (off)
//	<mode>.<family>.*           the ordinary session: verified bytes
//	                            through the relay, the controls
//	<mode>.<family>.wire_sni    the ClientHello the engine sent, read at
//	                            the censor (flow tap): the site name (on)
//	                            or no server_name at all (off). TCP
//	                            families only: the QUIC families' hello
//	                            is inside the Initial packets, which the
//	                            tap does not keep (recorded as skipped)
//
// How each can fail: a helper that ignores --hello-name signs the
// address in both modes (signed.server_name red, wire_sni red in "on");
// a relay that checks the hello name against its own setting refuses
// one of the two forms (the session goes red).
func opHello(rc *RunCtx) {
	const phase = "op:hello"
	t0 := time.Now()
	if rec, err := rc.Pub.Record(); err == nil {
		rc.Rec = rec
	}
	site := rc.Rec.SiteName
	switch {
	case rc.oldTemplate && site != "":
		rc.R.Add("", phase, "hello", Pass, Fail, "the record holds a site name, yet the relay was set up with the old template", nil, t0)
		return
	case !rc.oldTemplate && site == "":
		// This tree's helper built the relay and draws a site name for
		// every build: a record without one is the regression.
		rc.R.Add("", phase, "hello", Pass, Fail, "the record holds no site name: the helper drew none, or lost it", nil, t0)
		return
	}
	var fams []Family
	for _, f := range rc.liveFamilies(phase) {
		if contains(helloFamilies, f.Name) {
			fams = append(fams, f)
		}
	}
	if len(fams) == 0 {
		rc.R.Add("", phase, "hello", Skipped, Skipped, "no pinned family (websocket-tls, hysteria2, anytls, tuic) is under test", nil, t0)
		return
	}
	if err := StartFlowTap(rc.Ctx, rc.P); err != nil {
		rc.R.Add("", phase, "flowtap", Pass, Fail, err.Error(), nil, t0)
		return
	}
	was := rc.Pub.HelloOff
	defer func() {
		// Leave the world as the run asked for it: the switch as it was,
		// base.sbp signed with it, r1's file minted from that.
		rc.Pub.HelloOff = was
		if rc.Resign(phase) {
			if p1, ok := rc.Rebuild("r1", phase, "base.sbp", "after-hello"); ok {
				rc.Pack = p1
			}
		}
	}()
	for _, mode := range []string{"on", "off", "on-again"} {
		rc.Pub.HelloOff = mode == "off"
		if !rc.Resign(phase) {
			return
		}
		// An old-template relay has no site name: the switch has
		// nothing to pass, so every mode signs the address and the
		// hello carries no name, as before wave 3 (old_template.go).
		want, wire := helloWant(rc.oldTemplate, mode, site, rc.Rec.PublicIP)
		rc.helloSigned(phase, mode, want)
		pack, ok := rc.Rebuild("r31", phase, "base.sbp", "hello-"+mode)
		if !ok {
			return
		}
		for _, f := range fams {
			from := time.Now()
			outcome := rc.sub(f, phase, mode, pack, Pass)
			rc.helloOnWire(f, phase, mode, outcome, wire, from)
		}
	}
}

// helloSigned: what the signed pack commits each pinned route to.
func (rc *RunCtx) helloSigned(phase, mode, want string) {
	t0 := time.Now()
	routes, _, err := packManifest(rc.Pub.Path("base.sbp"))
	if err != nil {
		rc.R.Add("", phase, mode+".signed.server_name", Pass, Fail, "base.sbp: "+err.Error(), nil, t0)
		return
	}
	names := map[string]string{}
	var wrong []string
	for _, r := range routes {
		if !contains(helloFamilies, r.Family) {
			continue
		}
		var fsc struct {
			EP struct {
				ServerName string `json:"server_name"`
			} `json:"_endpoint"`
		}
		_ = json.Unmarshal(r.FSC, &fsc)
		names[r.Family] = fsc.EP.ServerName
		if fsc.EP.ServerName != want {
			wrong = append(wrong, fmt.Sprintf("%s signs %q", r.Family, fsc.EP.ServerName))
		}
	}
	if len(names) == 0 {
		wrong = append(wrong, "no pinned route in the signed pack")
	}
	rc.R.Add("", phase, mode+".signed.server_name", Pass, got(len(wrong) == 0, Pass, Fail),
		got(len(wrong) == 0, "", "want "+want+": "+strings.Join(wrong, "; ")), map[string]any{"signed": names, "want": want}, t0)
}

// helloOnWire reads the server_name of the first whole ClientHello the
// phone sent to the family's endpoint since from.
func (rc *RunCtx) helloOnWire(f Family, phase, mode, outcome, want string, from time.Time) {
	t0 := time.Now()
	id := mode + ".wire_sni"
	if outcome == Skipped || outcome == Refused {
		rc.R.Add(f.Name, phase, id, Skipped, Skipped, "the session did not dial ("+outcome+")", nil, t0)
		return
	}
	if f.Endpoint.Proto != "tcp" {
		rc.R.Add(f.Name, phase, id, Skipped, Skipped, "a QUIC family: its hello is inside encrypted Initial packets, which the flow tap does not keep; the session above is the proof that this form connects", nil, t0)
		return
	}
	pkts, err := ReadFlowTap(rc.P)
	if err != nil {
		rc.R.Add(f.Name, phase, id, Pass, Fail, "flow tap: "+err.Error(), nil, t0)
		return
	}
	for _, fd := range firstData(pkts, f.Endpoint.Port, from, time.Now()) {
		h, err := helloFromFlow(fd)
		if err != nil {
			continue
		}
		ok := h.SNI == want
		note := ""
		if !ok {
			note = fmt.Sprintf("the hello carried server_name %q, want %q", h.SNI, want)
		}
		rc.R.Add(f.Name, phase, id, Pass, got(ok, Pass, Fail), note, map[string]any{"sni": h.SNI, "want": want, "ja4": h.JA4}, t0)
		return
	}
	rc.R.Add(f.Name, phase, id, Pass, Fail, "no flow to the route's port opened with a whole ClientHello", map[string]any{"port": f.Endpoint.Port}, t0)
}
