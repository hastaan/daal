package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func init() { Ops["prober"] = opProber }

// opProber: the prober's-eye audit (W1-E). Findings: docs/prober-audit.md.
//
//	<family> capture.ja4    the ClientHello the engine sent for the route
//	                        (flow tap, censor-side) parses whole and has a
//	                        JA4; the evidence holds it, its raw form, and
//	                        how it compares with Chrome's (chromeJA4)
//	<family> ja4_vs_chrome  recorded, not judged: same, or which sections
//	                        differ
//	stranger.<port>         a stranger on the phone's network does a full
//	                        handshake to the port (no SNI, the cover name,
//	                        an unrelated name, the site name) and a plain
//	                        GET: nothing it gets back names Daal. Where
//	                        the port chose h2 (naive) it also speaks
//	                        HTTP/2: GET / and a CONNECT with no
//	                        credentials, which must not open a tunnel.
//	                        Elsewhere it sends HEAD /, GET /x and 16
//	                        random bytes and times the answer (recorded)
//	stranger.udp<port>      the same with a QUIC handshake, on 443/udp
//	                        and on tuic's port when the relay serves it
//
// Evidence of every port: prober-stranger.json in the run directory.
func opProber(rc *RunCtx) {
	const phase = "op:prober"
	t0 := time.Now()
	if err := StartFlowTap(rc.Ctx, rc.P); err != nil {
		rc.R.Add("", phase, "flowtap", Pass, Fail, err.Error(), nil, t0)
		return
	}
	for _, f := range rc.activeFamilies() {
		if f.Name != "vless-reality" && f.Name != "websocket-tls" {
			continue
		}
		from := time.Now()
		outcome := rc.sub(f, phase, "capture", rc.Pack, Pass)
		rc.proberHello(f, phase, outcome, from)
	}
	rc.proberStranger(phase)
}

func (rc *RunCtx) proberHello(f Family, phase, outcome string, from time.Time) {
	t0 := time.Now()
	if outcome == Skipped || outcome == Refused {
		rc.R.Add(f.Name, phase, "capture.ja4", Skipped, Skipped, "the session did not dial ("+outcome+")", nil, t0)
		return
	}
	pkts, err := ReadFlowTap(rc.P)
	if err != nil {
		rc.R.Add(f.Name, phase, "capture.ja4", Pass, Fail, "flow tap: "+err.Error(), nil, t0)
		return
	}
	var why []string
	for _, fd := range firstData(pkts, f.Endpoint.Port, from, time.Now()) {
		h, err := helloFromFlow(fd)
		if err != nil {
			why = append(why, err.Error())
			continue
		}
		diff := ja4Diff(h.JA4, chromeJA4)
		ev := map[string]any{"hello": h, "chrome_ja4": chromeJA4, "chrome_source": "FoxIO-LLC/ja4 README examples (Chrome, TCP; version/platform not stated; Android unverified)", "differs_in": diff}
		rc.R.Add(f.Name, phase, "capture.ja4", Pass, Pass, h.JA4, ev, t0)
		note := "same JA4 as the reference Chrome"
		if len(diff) > 0 {
			note = fmt.Sprintf("%s differs from Chrome's %s in %s", h.JA4, chromeJA4, strings.Join(diff, ", "))
		}
		rc.R.Add(f.Name, phase, "ja4_vs_chrome", Skipped, Skipped, "recorded, not judged: "+note, ev, t0)
		return
	}
	rc.R.Add(f.Name, phase, "capture.ja4", Pass, Fail, "no flow to the route's port opened with a whole ClientHello: "+strings.Join(why, "; "),
		map[string]any{"port": f.Endpoint.Port}, t0)
}

// proberStranger looks at every TCP port of the relay a stranger could
// try: each served family's, the mgmt port, the provisioning health
// port, 22 and 80.
func (rc *RunCtx) proberStranger(phase string) {
	t0 := time.Now()
	owner := map[int]string{rc.Rec.MgmtPort: "(mgmt)", 9876: "(health)", 22: "(ssh)", 80: "(http)"}
	for _, n := range rc.Serve {
		if f := rc.Fams[n]; f.Endpoint.Proto == "tcp" {
			owner[f.Endpoint.Port] = n
		}
	}
	if rec, err := rc.Pub.Record(); err == nil {
		rc.Rec = rec
	}
	snis := []string{"", rc.Rec.CoverSNI, "www.example.org"}
	if rc.Rec.SiteName != "" {
		snis = append(snis, rc.Rec.SiteName)
	}
	var targets []FaceTarget
	for port := range owner {
		if port > 0 {
			targets = append(targets, FaceTarget{Port: port, SNIs: snis})
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Port < targets[j].Port })
	in, _ := json.Marshal(targets)
	argv := inNS(NSClient, filepath.Join(rc.P.Bin, "wb"), "tlsface", "--host", Relay1IP)
	cmd := exec.CommandContext(rc.Ctx, argv[0], argv[1:]...)
	cmd.Stdin = bytes.NewReader(in)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	var res []FaceResult
	if err := json.Unmarshal(so.Bytes(), &res); err != nil {
		rc.R.Add("", phase, "stranger", Pass, Fail, fmt.Sprintf("tlsface: %v / %v: %s", runErr, err, strings.TrimSpace(se.String())), nil, t0)
		return
	}
	// 443/udp, whatever the relay serves: a stranger does not know.
	// And tuic's port when the relay serves tuic (PROBER-QUIC, STR-8).
	udpPorts := []int{443}
	udpOwner := map[int]string{443: "(udp)"}
	if contains(rc.Serve, "hysteria2") {
		udpOwner[443] = "hysteria2"
	}
	if f, ok := rc.Fams["tuic"]; ok && contains(rc.Serve, "tuic") && f.Endpoint.Port != 443 {
		udpPorts = append(udpPorts, f.Endpoint.Port)
		udpOwner[f.Endpoint.Port] = "tuic"
	}
	udp := rc.proberQUIC(phase, snis, udpPorts)
	res = append(res, udp...)
	all, _ := json.Marshal(res)
	_ = os.WriteFile(filepath.Join(rc.P.Run, "prober-stranger.json"), append(all, '\n'), 0o644)
	for _, r := range udp {
		owner[-r.Port] = udpOwner[r.Port]
	}
	for _, r := range res {
		if r.Proto == "udp" {
			rc.proberUDPVerdict(phase, r, owner[-r.Port])
			continue
		}
		fam := owner[r.Port]
		if strings.HasPrefix(fam, "(") {
			fam = ""
		}
		ev := map[string]any{"face": r, "port_of": owner[r.Port]}
		got, note := Pass, ""
		var bad []string
		if len(r.Markers) > 0 {
			bad = append(bad, "a stranger's handshake shows "+strings.Join(r.Markers, ", "))
		}
		// REALITY hands a stranger to the cover site itself: what answers
		// on its port is that site (the lab's stand-in says 200 to every
		// method), not the relay.
		for _, t := range r.TLS {
			if owner[r.Port] != "vless-reality" && t.H2ConnectStatus >= 200 && t.H2ConnectStatus < 300 {
				bad = append(bad, fmt.Sprintf("a CONNECT with no credentials got %d (sni %q): an open proxy", t.H2ConnectStatus, t.SNI))
				break
			}
		}
		if len(bad) > 0 {
			got, note = Fail, strings.Join(bad, "; ")
		}
		if !r.Open {
			note = "closed to a stranger"
		}
		rc.R.Add(fam, phase, fmt.Sprintf("stranger.%d", r.Port), Pass, got, note, ev, t0)
	}
	rc.proberSiteName(phase, res, owner)
}

// proberQUIC is the stranger's QUIC handshake to UDP ports (PROBER-QUIC):
// wb-quicface, from the phone's network, offering ALPN h3 with each name.
func (rc *RunCtx) proberQUIC(phase string, snis []string, ports []int) []FaceResult {
	t0 := time.Now()
	var targets []FaceTarget
	for _, p := range ports {
		targets = append(targets, FaceTarget{Port: p, SNIs: snis})
	}
	in, _ := json.Marshal(targets)
	argv := inNS(NSClient, filepath.Join(rc.P.Bin, "wb-quicface"), "--host", Relay1IP)
	cmd := exec.CommandContext(rc.Ctx, argv[0], argv[1:]...)
	cmd.Stdin = bytes.NewReader(in)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	runErr := cmd.Run()
	var res []FaceResult
	if err := json.Unmarshal(so.Bytes(), &res); err != nil || len(res) != len(ports) {
		rc.R.Add("", phase, "stranger.udp443", Pass, Fail, fmt.Sprintf("quicface: %v / %v: %s", runErr, err, strings.TrimSpace(se.String())), nil, t0)
		return nil
	}
	for i := range res {
		res[i].Proto = "udp"
		markFace(&res[i])
	}
	return res
}

// markFace fills Markers and Software the way faceOne does for TCP.
func markFace(r *FaceResult) {
	r.Markers, r.Software = nil, nil
	j, _ := json.Marshal(r)
	all := bytes.ToLower(j)
	for _, m := range daalMarkers {
		if bytes.Contains(all, []byte(m)) {
			r.Markers = append(r.Markers, m)
		}
	}
	for _, m := range softwareMarkers {
		if bytes.Contains(all, []byte(m)) {
			r.Software = append(r.Software, m)
		}
	}
}

// proberUDPVerdict judges a UDP port: nothing that names Daal, and when
// the relay does not serve hysteria2 (DEC-HY2: off by default) 443/udp
// says nothing at all to a stranger.
func (rc *RunCtx) proberUDPVerdict(phase string, r FaceResult, owner string) {
	t0 := time.Now()
	fam := ""
	if owner == "hysteria2" || owner == "tuic" {
		fam = owner
	}
	ev := map[string]any{"face": r, "port_of": owner}
	gotV, note := Pass, ""
	if len(r.Markers) > 0 {
		gotV, note = Fail, "a stranger's QUIC handshake shows "+strings.Join(r.Markers, ", ")
	}
	if !r.Open {
		note = "silent to a stranger's QUIC handshake"
	}
	rc.R.Add(fam, phase, fmt.Sprintf("stranger.udp%d", r.Port), Pass, gotV, note, ev, t0)
	if r.Port == 443 && owner != "hysteria2" {
		rc.R.Add("", phase, fmt.Sprintf("stranger.udp%d.silent_when_not_served", r.Port), Pass, got(!r.Open, Pass, Fail),
			got(!r.Open, "", "the relay does not serve hysteria2, yet 443/udp answered a stranger"), ev, t0)
	}
}

// proberSiteName judges what a relay with a site name shows a stranger
// (wave 3 SITE-NAME, PROBER-S-1/H-2, WS-FACE; gate line "two ports no
// longer show one site name with two certificates"):
//
//	site_name.cover_only_on_443      no certificate on any port but
//	                                 443/tcp (REALITY, which shows the
//	                                 real cover site) names the cover host
//	site_name.no_ip_san              no certificate the relay itself
//	                                 serves names an address
//	site_name.data_plane_names_site  every data-plane certificate names
//	                                 the site (its first DNS name)
//	ws_alpn                          the WebSocket port selects http/1.1
//	                                 (relay-v1.7.0 and tree daemons; an
//	                                 older relay is recorded, not judged)
//
// Every rig relay is built by this tree's helper, which draws a site
// name: a record without one is red (the cover host would be back on
// every port).
func (rc *RunCtx) proberSiteName(phase string, res []FaceResult, owner map[int]string) {
	t0 := time.Now()
	if rc.oldTemplate {
		// A relay set up before wave 3 (old_template.go): what it showed
		// then, and the ALPN its daemon sets.
		rc.proberOldTemplate(phase, res)
		rc.proberWSALPN(phase, res)
		return
	}
	site, cover := rc.Rec.SiteName, strings.ToLower(rc.Rec.CoverSNI)
	if site == "" {
		rc.R.Add("", phase, "site_name", Pass, Fail, "the record holds no site name: the helper drew none, or lost it, so the cover host is back on the other ports (TW-11b)", nil, t0)
		return
	}
	dataPorts := rc.dataPlanePorts()
	var coverShown, ipSAN, notSite, seen []string
	for _, r := range res {
		k := fmt.Sprint(r.Port)
		if r.Proto == "udp" {
			k = "udp" + k
		}
		if k == "443" {
			continue
		}
		for _, t := range r.TLS {
			if !t.OK {
				continue
			}
			names := strings.ToLower(t.Subject + " " + strings.Join(t.SANs, " "))
			if cover != "" && strings.Contains(names, cover) && !contains(coverShown, k) {
				coverShown = append(coverShown, k)
			}
			for _, san := range t.SANs {
				if net.ParseIP(san) != nil && !contains(ipSAN, k) {
					ipSAN = append(ipSAN, k)
				}
			}
			if dataPorts[k] {
				if !contains(seen, k) {
					seen = append(seen, k)
				}
				first := ""
				for _, san := range t.SANs {
					if net.ParseIP(san) == nil {
						first = san
						break
					}
				}
				if first != site && !contains(notSite, k) {
					notSite = append(notSite, k)
				}
			}
		}
	}
	ev := map[string]any{"site_name": site, "cover_host": rc.Rec.CoverSNI}
	rc.R.Add("", phase, "site_name.cover_only_on_443", Pass, got(len(coverShown) == 0, Pass, Fail),
		got(len(coverShown) == 0, "", "the cover host is named by the certificate on "+strings.Join(coverShown, ", ")+": one name, two certificates"), ev, t0)
	rc.R.Add("", phase, "site_name.no_ip_san", Pass, got(len(ipSAN) == 0, Pass, Fail),
		got(len(ipSAN) == 0, "", "a certificate names an address on "+strings.Join(ipSAN, ", ")), ev, t0)
	ok := len(notSite) == 0 && len(seen) > 0
	why := ""
	switch {
	case len(seen) == 0:
		why = "no data-plane port completed a stranger's handshake"
	case len(notSite) > 0:
		why = "the first name is not the site name on " + strings.Join(notSite, ", ")
	}
	ev2 := map[string]any{"site_name": site, "ports_seen": seen}
	rc.R.Add("", phase, "site_name.data_plane_names_site", Pass, got(ok, Pass, Fail), why, ev2, t0)
	rc.proberWSALPN(phase, res)
}

// proberWSALPN: ws-in's ALPN, judged on relay-v1.7.0 and tree daemons
// only (the box the rig built says which, box_release.go; not the
// relay's own claim). The daemon sets it whatever the template.
func (rc *RunCtx) proberWSALPN(phase string, res []FaceResult) {
	t0 := time.Now()
	ws, has := rc.Fams["websocket-tls"]
	if !has || !contains(rc.Serve, "websocket-tls") {
		return
	}
	alpn, answered := "", false
	for _, r := range res {
		if r.Proto == "" && r.Port == ws.Endpoint.Port {
			for _, t := range r.TLS {
				if t.OK {
					alpn, answered = t.ALPN, true
					break
				}
			}
		}
	}
	rel := rc.identity.RelayRelease
	evw := map[string]any{"alpn": alpn, "relay_release": rel, "box": rc.box.String()}
	if !rc.box.New() {
		rc.R.Add("websocket-tls", phase, "ws_alpn", Skipped, Skipped,
			fmt.Sprintf("%s, which never set an ALPN; it selected %q", rc.box.notJudged(), alpn), evw, t0)
		return
	}
	good := answered && alpn == "http/1.1"
	rc.R.Add("websocket-tls", phase, "ws_alpn", Pass, got(good, Pass, Fail),
		got(good, "", fmt.Sprintf("a stranger offering h2 and http/1.1 got %q from the WebSocket port", alpn)), evw, t0)
}
