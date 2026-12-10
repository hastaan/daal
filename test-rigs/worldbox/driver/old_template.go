package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

// The old first-boot template (run --old-template; run.sh --old-template,
// review finding RR-R1).
//
// The relays in the field today were set up before wave 3: their
// first-boot file wrote no /etc/daal/site-name, their record holds no
// site_name, and their data-plane certificate names the address (IP
// SANs) and the cover host (first DNS name, and the subject). They keep
// running until their publisher rebuilds them, and this tree's helper
// must keep managing, health-checking, rotating and connecting to them
// exactly as before (wave 3, rule 8).
//
// The rig builds every other box with this tree's helper, which draws a
// site name. With --old-template, run.sh builds the provisioning helper
// with one change: the drawn site name is thrown away. The template
// (publisher/deploy/cloudinit/v2.yaml.tmpl) then writes the certificate
// of the old shape, as it did before wave 3. Everything after provision
// is this tree's own helper. Only a released box (previous or pinned)
// can carry it: the relays in the field run released programs.
//
// What changes in the judging, for such a box:
//
//	provision  the record must hold NO site name, and the box's
//	           certificate must have the old shape (else the world
//	           does not model the field: red)
//	l2         the certificate is re-issued for the new cover host
//	           (first DNS name), not renewed
//	l3         a new file's naive route verifies the cover host
//	hello      the helper signs the address whatever the switch says,
//	           and the hello carries no name
//	prober     every data-plane certificate names the cover host first
//	renew      the names do not change

// oldTemplateAllowed says whether --old-template fits the box: only
// released programs ran on the relays built before wave 3.
func oldTemplateAllowed(b BoxRelease) error {
	if b.Kind == "previous" || b.Kind == "pinned" {
		return nil
	}
	return fmt.Errorf("--old-template models a relay already in the field, which runs released programs: it wants --box-release previous:<tag> or pinned:<tag>, not %s", b)
}

// siteNameRecordProblem is the provision record's site name rule: this
// tree's helper draws one for every relay, and an old-template relay
// has none.
func siteNameRecordProblem(oldTemplate bool, site string) string {
	switch {
	case oldTemplate && site != "":
		return "site_name present: an --old-template relay is set up with no site name, so this world does not model the relays in the field"
	case !oldTemplate && site == "":
		return "site_name missing: the helper drew no site name"
	}
	return ""
}

// oldTemplateCertProblems checks that the box's first-boot certificate
// has the shape the old template made: the cover host as its first DNS
// name, the address among its IP SANs, and no site-name file beside it.
func oldTemplateCertProblems(cert boxCertInfo, cover, addr string, siteFile bool) []string {
	var p []string
	if cert.Err != "" {
		return []string{"could not read the relay's certificate: " + cert.Err}
	}
	if len(cert.DNS) == 0 || cert.DNS[0] != cover {
		p = append(p, fmt.Sprintf("the certificate's first DNS name is %v, the old template puts the cover host %q first", cert.DNS, cover))
	}
	if !contains(cert.IPs, addr) {
		p = append(p, fmt.Sprintf("the certificate's addresses are %v, the old template names the relay's address %s", cert.IPs, addr))
	}
	if siteFile {
		p = append(p, "the box has /etc/daal/site-name")
	}
	return p
}

// oldTemplateShape is the provision check that the world really is an
// old-template relay: without it every check below would prove
// nothing about the relays in the field.
func (rc *RunCtx) oldTemplateShape() bool {
	t0 := time.Now()
	cert := rc.boxCert()
	_, err := rc.BoxFile("daal/site-name")
	siteFile := !errors.Is(err, os.ErrNotExist)
	p := oldTemplateCertProblems(cert, rc.Rec.CoverSNI, rc.Rec.PublicIP, siteFile)
	return rc.R.Add("", "provision", "old_template.shape", Pass, got(len(p) == 0, Pass, Fail), strings.Join(p, "; "),
		map[string]any{"dns": cert.DNS, "ips": cert.IPs, "cover_sni": rc.Rec.CoverSNI, "site_name_file": siteFile, "box": rc.box.String()}, t0)
}

// coverMoveCertWant is what a cover move (l2) must leave as the
// certificate's first DNS name, and the problems that follow from the
// template alone. A relay with a site name keeps that name first and is
// renewed (on a relay-v1.7.0 or tree daemon); an old-template relay has
// its certificate re-issued with the new cover host first, as before
// wave 3, by any daemon.
func coverMoveCertWant(oldTemplate bool, box BoxRelease, renewed bool, site, newSNI string) (string, []string) {
	var p []string
	if oldTemplate {
		if site != "" {
			p = append(p, "the record holds a site name, yet the relay was set up with the old template")
		}
		if renewed {
			p = append(p, "the daemon renewed the certificate (tls_cert_renewed) on a relay with no site name: it should re-issue it for the new cover host")
		}
		return newSNI, p
	}
	first := newSNI
	if renewed && site != "" {
		first = site
	}
	if site == "" {
		// Every rig relay is built by this tree's helper, which draws
		// one (review finding R5): without it the cover host is back
		// on every port.
		p = append(p, "the record holds no site name")
	}
	if !renewed && box.New() {
		// A relay-v1.7.0 or tree daemon with a site name answers a
		// cover move with a renewal; a re-issue for the cover host
		// puts it on the data-plane ports again (TW-11b).
		p = append(p, fmt.Sprintf("the box runs %s, yet the daemon did not answer the cover move with a renewal (no tls_cert_renewed)", box))
	}
	return first, p
}

// naiveNameWant is the name a new file's naive route must verify after
// a cover move: the site name, or on an old-template relay the cover
// host (its certificate follows the cover host).
func naiveNameWant(oldTemplate bool, rec Record) (want, what, problem string) {
	if oldTemplate {
		if rec.SiteName != "" {
			problem = "the record holds a site name, yet the relay was set up with the old template"
		}
		return rec.CoverSNI, "cover host", problem
	}
	if rec.SiteName == "" {
		problem = "the record holds no site name (this tree's helper draws one for every relay)"
	}
	return rec.SiteName, "site name", problem
}

// helloWant is what a hello mode must sign into the pinned routes and
// put in the ClientHello. With no site name in the record (an
// old-template relay) the helper has no name to pass, so every mode is
// the address and the hello carries no name, as before wave 3.
func helloWant(oldTemplate bool, mode, site, addr string) (signed, wire string) {
	if oldTemplate || mode == "off" {
		return addr, ""
	}
	return site, site
}

// dataPlanePorts are the ports whose certificate is the relay's own
// (not REALITY's cover site, not shadowsocks): "8444", "udp443"…
func (rc *RunCtx) dataPlanePorts() map[string]bool {
	ports := map[string]bool{}
	for _, n := range rc.Serve {
		f := rc.Fams[n]
		switch n {
		case "vless-reality", "shadowsocks":
			continue // REALITY shows the cover site; shadowsocks has no TLS
		}
		k := fmt.Sprint(f.Endpoint.Port)
		if f.Endpoint.Proto != "tcp" {
			k = "udp" + k
		}
		ports[k] = true
	}
	return ports
}

// proberOldTemplate judges what an old-template relay shows a
// stranger: what it showed before wave 3. Every data-plane certificate
// names the current cover host first (the old template's certificate,
// re-issued on every cover move).
//
//	old_template.data_plane_names_cover
func (rc *RunCtx) proberOldTemplate(phase string, res []FaceResult) {
	t0 := time.Now()
	cover := strings.ToLower(rc.Rec.CoverSNI)
	data := rc.dataPlanePorts()
	var seen, notCover []string
	for _, r := range res {
		k := fmt.Sprint(r.Port)
		if r.Proto == "udp" {
			k = "udp" + k
		}
		if !data[k] {
			continue
		}
		for _, t := range r.TLS {
			if !t.OK {
				continue
			}
			if !contains(seen, k) {
				seen = append(seen, k)
			}
			first := ""
			for _, san := range t.SANs {
				if net.ParseIP(san) == nil {
					first = strings.ToLower(san)
					break
				}
			}
			if first != cover && !contains(notCover, k) {
				notCover = append(notCover, k)
			}
		}
	}
	var why []string
	if rc.Rec.SiteName != "" {
		why = append(why, "the record holds a site name, yet the relay was set up with the old template")
	}
	if len(seen) == 0 {
		why = append(why, "no data-plane port completed a stranger's handshake")
	}
	if len(notCover) > 0 {
		why = append(why, "the first name is not the cover host on "+strings.Join(notCover, ", "))
	}
	rc.R.Add("", phase, "old_template.data_plane_names_cover", Pass, got(len(why) == 0, Pass, Fail), strings.Join(why, "; "),
		map[string]any{"cover_host": rc.Rec.CoverSNI, "ports_seen": seen}, t0)
}
