package main

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"
	"time"
)

func init() { Ops["renew"] = opRenew }

// opRenew: a short-life certificate is renewed by itself (wave 3 gate
// line; design note 7.4, CERT-90D).
//
// The data-plane certificate a relay-v1.7.0 box makes lives 90 days, and
// its management daemon renews it on its own. The rig cannot wait 60
// days, so it writes the daemon's test seam (/etc/daal/cert-renew-test.
// json: certificates that live two minutes, renewed with 90 s left,
// checked every 5 s; absent on real relays) and restarts the daemon. The
// first check after a start with the seam renews at once; the next
// renews about 30 s later.
//
//	renew.twice            the certificate on the box got two new NotAfter
//	                       dates in 75 s, the second later than the first
//	renew.served           the relay SERVES a renewed one (read from the
//	                       phone's side on the naive / websocket-tls port)
//	renew.same_key         the key, the subject and the site name stayed:
//	                       the pin in every file in the field still holds
//	<family>.after         r1's file, minted before the renewals, still
//	                       connects on every family under test (naive
//	                       through Cronet trusts the first-boot root it
//	                       holds: CERT-ANCHOR outcome A)
//	renew.back_to_90_days  without the seam (removed, daemon restarted)
//	                       the next check renews to the normal life
//
// On a box whose programs predate renewal (relay-v1.6.0, as the rig
// built it: box_release.go) renew.twice is recorded, not judged. What the
// relay says about itself does not decide it.
func opRenew(rc *RunCtx) {
	const phase = "op:renew"
	fams := rc.liveFamilies(phase)
	judged := rc.box.New()
	verdict := func(ok bool) string {
		switch {
		case !judged:
			return Skipped
		case ok:
			return Pass
		}
		return Fail
	}
	expect := Pass
	if !judged {
		expect = Skipped
	}

	first := rc.boxCertDates()
	t0 := time.Now()
	seam := `{"validity_seconds": 120, "renew_before_seconds": 90, "check_every_seconds": 5}`
	_, err := rc.BoxExec("sh", "-c", "printf '%s\\n' '"+seam+"' > /etc/daal/cert-renew-test.json && systemctl restart daal-relay-mgmt")
	if err != nil || !rc.mgmtUp(20*time.Second) {
		rc.R.Add("", phase, "renew.seam_written", Pass, Fail, fmt.Sprintf("%v", err), nil, t0)
		return
	}
	defer func() {
		// Leave the box as a real one: no seam, a certificate with its
		// normal life (the next check renews a two-minute one at once).
		t0 := time.Now()
		_, err := rc.BoxExec("sh", "-c", "rm -f /etc/daal/cert-renew-test.json && systemctl restart daal-relay-mgmt")
		var last certDates
		ok := err == nil && waitFor(rc.Ctx, 20*time.Second, func() bool {
			last = rc.boxCertDates()
			return last.NotAfter.Sub(time.Now()) > 80*24*time.Hour
		})
		rc.R.Add("", phase, "renew.back_to_90_days", expect, verdict(ok),
			fmt.Sprintf("after the seam is gone the certificate ends %s (%v)", last.NotAfter.Format(time.RFC3339), err), nil, t0)
	}()

	// Watch the file the daemon writes.
	seen := []certDates{first}
	waitFor(rc.Ctx, 75*time.Second, func() bool {
		d := rc.boxCertDates()
		if d.Err == "" && !d.NotAfter.Equal(seen[len(seen)-1].NotAfter) {
			seen = append(seen, d)
		}
		return len(seen) >= 3
	})
	var dates []string
	ordered := true
	for i, d := range seen {
		dates = append(dates, d.NotAfter.UTC().Format(time.RFC3339))
		// The first renewal SHORTENS the life (90 days to the seam's two
		// minutes); from then on each must end later than the last.
		if i > 1 && !d.NotAfter.After(seen[i-1].NotAfter) {
			ordered = false
		}
	}
	twice := len(seen) >= 3 && ordered
	note := got(twice, "", fmt.Sprintf("NotAfter dates seen in 75 s: %v", dates))
	if !judged {
		note = rc.box.notJudged() + fmt.Sprintf("; NotAfter dates seen in 75 s: %v", dates)
	}
	rc.R.Add("", phase, "renew.twice", expect, verdict(twice), note,
		map[string]any{"not_after": dates, "relay_release": rc.identity.RelayRelease, "box": rc.box.String()}, t0)
	if !twice {
		return // nothing renewed to look at (and seen[1] below needs it)
	}
	last := seen[len(seen)-1]

	t0 = time.Now()
	var problems []string
	if last.SPKI != first.SPKI {
		problems = append(problems, "the key changed")
	}
	if last.Subject != first.Subject {
		problems = append(problems, "the subject changed: "+first.Subject+" -> "+last.Subject)
	}
	if rc.oldTemplate {
		// An old-template relay (old_template.go): a renewal keeps the
		// names its certificate had, the cover host first.
		if strings.Join(last.DNS, ",") != strings.Join(first.DNS, ",") {
			problems = append(problems, fmt.Sprintf("the names changed: %v -> %v", first.DNS, last.DNS))
		}
	} else if rc.Rec.SiteName == "" {
		problems = append(problems, "the record holds no site name")
	} else if len(last.DNS) == 0 || last.DNS[0] != rc.Rec.SiteName {
		problems = append(problems, fmt.Sprintf("the first name is %v, the site name is %q", last.DNS, rc.Rec.SiteName))
	}
	if pin, _ := rc.BoxFile("daal/tls-spki-sha256.b64"); strings.TrimSpace(pin) != last.SPKI {
		problems = append(problems, "tls-spki-sha256.b64 no longer matches the certificate")
	}
	rc.R.Add("", phase, "renew.same_key", Pass, got(len(problems) == 0, Pass, Fail), strings.Join(problems, "; "),
		map[string]any{"dns": last.DNS}, t0)

	// What the relay serves, from the phone's side.
	t0 = time.Now()
	port := 0
	for _, f := range fams {
		if f.Name == "naive" || f.Name == "websocket-tls" || f.Name == "anytls" {
			port = f.Endpoint.Port
			break
		}
	}
	if port > 0 {
		// A handshake that lands while sing-box reloads gets no
		// certificate at all: try again for a few seconds. Which
		// certificate comes back is still judged below.
		var (
			out, served string
			err, perr   error
			at          time.Time
		)
		waitFor(rc.Ctx, 10*time.Second, func() bool {
			out, err = sh(rc.Ctx, inNS(NSClient, "sh", "-c", fmt.Sprintf(
				"openssl s_client -connect %s:%d -servername %s </dev/null 2>/dev/null | openssl x509 -noout -enddate", rc.Rec.PublicIP, port, rc.Rec.SiteName))...)
			served = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "notAfter="))
			at, perr = time.Parse("Jan _2 15:04:05 2006 MST", served)
			return err == nil && perr == nil
		})
		// The daemon renews every 30 s here, and sing-box takes a moment
		// to reload, so the handshake may see any certificate renewed in
		// this op: one no older than the first renewal and no newer than
		// what the box holds now. The first-boot one would be red.
		now := rc.boxCertDates()
		ok := err == nil && perr == nil && !at.Before(seen[1].NotAfter) && !at.After(now.NotAfter)
		rc.R.Add("", phase, "renew.served", Pass, got(ok, Pass, Fail),
			got(ok, "", fmt.Sprintf("port %d serves a certificate ending %q; renewed ones end from %s to %s (%v)", port, served,
				seen[1].NotAfter.UTC().Format(time.RFC3339), now.NotAfter.UTC().Format(time.RFC3339), err)), nil, t0)
	}

	for _, f := range fams {
		rc.sub(f, phase, "after", rc.Pack, Pass)
	}
}

type certDates struct {
	NotAfter time.Time
	SPKI     string
	Subject  string
	DNS      []string
	Err      string
}

func (rc *RunCtx) boxCertDates() certDates {
	raw, err := rc.BoxFile("daal/tls-cert.pem")
	if err != nil {
		return certDates{Err: err.Error()}
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return certDates{Err: "no certificate"}
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return certDates{Err: err.Error()}
	}
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return certDates{NotAfter: c.NotAfter, SPKI: base64.StdEncoding.EncodeToString(sum[:]), Subject: c.Subject.String(), DNS: c.DNSNames}
}
