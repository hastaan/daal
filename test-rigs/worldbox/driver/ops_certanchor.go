package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func init() { Ops["certanchor"] = opCertAnchor }

// opCertAnchor runs the CERT-ANCHOR probe (wave 3 design note 3.4 and
// 7.1; labclient/certanchor) and records its cases as checks.
//
// The question it answered on 2026-12-09 (outcome A, build/finish/wave-3
// handoff.md): naive's client, Chromium through Cronet, keeps accepting
// the certificate a phone holds as its root after that certificate's own
// date has passed, as long as what the relay serves is in date. The
// product is built on that answer (relay-v1.7.0 renews in place; the
// health screen offers "Change the disguise" for an old relay), so the
// probe case is JUDGED here: a Cronet that stops accepting it turns this
// red, and the anchor shape (design note 4.2) is then needed.
//
//	certanchor.<case>   see labclient/certanchor: the controls must do
//	                    what they say (a valid root connects, an unrelated
//	                    or an expired served certificate is refused), the
//	                    probe case (2) must connect; the exact re-date
//	                    (1x, 2x) and the anchor shape (5) are recorded
//
// It needs nothing of the world but the lab's Cronet: it runs on loopback
// in the phone's namespace, against sing-box's own naive inbound.
func opCertAnchor(rc *RunCtx) {
	const phase = "op:certanchor"
	t0 := time.Now()
	dir := filepath.Join(rc.P.Run, "certanchor")
	argv := inNS(NSClient, filepath.Join(rc.P.Bin, "wb-certanchor"), "--dir", dir)
	cmd := exec.CommandContext(rc.Ctx, argv[0], argv[1:]...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	type line struct {
		ID        string `json:"id"`
		Held      string `json:"held"`
		Served    string `json:"served"`
		What      string `json:"what"`
		Expect    string `json:"expect"`
		Connected bool   `json:"connected"`
		Error     string `json:"error"`
		Verdict   string `json:"verdict"`
	}
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(so.Bytes()))
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.ID == "" {
			continue
		}
		n++
		ev := map[string]any{"held": l.Held, "served": l.Served, "what": l.What, "connected": l.Connected, "error": l.Error}
		id := "certanchor." + l.ID
		gotV := got(l.Connected, Pass, Blocked)
		switch {
		case l.ID == "2-probe":
			// Outcome A: the product relies on it.
			rc.R.Add("naive", phase, id, Pass, gotV, got(l.Connected, "outcome A: the expired held root still verifies a renewed certificate", "outcome B: "+l.Error), ev, t0)
		case l.Expect == "connect":
			rc.R.Add("naive", phase, id, Pass, gotV, l.Error, ev, t0)
		case l.Expect == "refuse":
			rc.R.Add("naive", phase, id, Blocked, gotV, l.Error, ev, t0)
		default:
			rc.R.Add("naive", phase, id, Skipped, Skipped, "recorded, not judged: "+got(l.Connected, "connects", "refused ("+l.Error+")"), ev, t0)
		}
	}
	if n == 0 {
		rc.R.Add("naive", phase, "certanchor", Pass, Fail, fmt.Sprintf("the probe reported nothing: %v: %s", runErr, strings.TrimSpace(se.String())), nil, t0)
	}
}
