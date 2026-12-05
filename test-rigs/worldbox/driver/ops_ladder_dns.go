package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"daal/bundle-go/bundle"
)

func init() { Ops["ladder-dns"] = opLadderDNS }

// opLadderDNS is rung 3 of the update ladder end to end (2E-DNS): the
// publisher's note-dns writer puts this week's six A records into its
// zone through Cloudflare's API (the rig's fakecf), and a lab phone
// whose primary address is dead asks the NETWORK's resolver for them
// (ispdns.go), opens the sealed standby key they carry against the
// standby commitment its file holds, and connects on the standby.
//
// DNS carries micro notes only: 16 bytes, the sealed standby's key. So
// the relay of this world has a sealed standby and no mirror, and the
// person's file names a DNS zone and no other carrier: rungs 1, 2 and 4
// have nothing to read, and the check of the backup routes (the drill)
// says so (not_in_file).
//
// Phones, each fresh:
//
//	public    told only a public resolver (1.1.1.1): the engine keeps
//	          none (the DNS reader never asks a public resolver)
//	domestic  the network's resolver does not recurse abroad (profile
//	          domestic): the check finds nothing; the phone never dials
//	          the standby
//	isp       the network's resolver recurses (profile isp: A only,
//	          names to 101 characters, a per-client rate): the check
//	          finds the key; the phone connects on the standby with the
//	          primary null-routed
const (
	ladderDNSPhase = "op:ladder-dns"
	// ladderDNSZone: the publisher's note zone, a zone of the lab's
	// Cloudflare account (fakecf_api.go initialCFState) other than the
	// CDN's.
	ladderDNSZone  = "otherzone.example"
	ladderDNSWatch = "wb_ldns_watch"
)

func opLadderDNS(rc *RunCtx) {
	const phase = ladderDNSPhase
	if !rc.standbyPrecheck(phase) {
		return
	}
	t0 := time.Now()
	err := firstErr(rc.BringUpCDN(), rc.BringUpISPDNS())
	if !rc.R.Add("", phase, "world.resolver_up", Pass, got(err == nil, Pass, Fail), errStr(err),
		map[string]any{"isp": ISPResolverIP, "domestic": DomesticResolverIP}, t0) {
		return
	}
	oldIP := rc.Rec.PublicIP
	addr, _, keyText, ok := rc.standbyAdd(phase, "sealed")
	if !ok || keyText == "" {
		rc.standbyRemove(phase)
		return
	}
	defer rc.standbyRestore(phase, oldIP)
	defer rc.unwatch(ladderDNSWatch)

	a := &autoOp{rc: rc, phase: phase}
	l := &ladderOp{phase: phase, rc: rc, a: a,
		carriers: map[string]any{"v": 1, "dns": map[string]any{"zone": ladderDNSZone}}}
	l.docSeq = uint64(time.Now().Unix())
	if !l.dnsSecret() || !l.personFile() {
		return
	}
	if !l.noteDNS(keyText) {
		return
	}
	t0 = time.Now()
	if err := rc.watchDials(ladderDNSWatch, addr); err != nil {
		rc.R.Add("", phase, "watch", Pass, Fail, err.Error(), nil, t0)
		return
	}
	if err := c0BlockWith(rc, oldIP, false); err != nil {
		rc.R.Add("", phase, "censor.blocks_primary", Blocked, Fail, err.Error(), nil, t0)
		return
	}
	rc.R.Add("", phase, "censor.blocks_primary", Blocked, got(rc.tcpFromClient(oldIP, 443), Pass, Blocked), "", nil, t0)

	l.dnsPublic()
	l.dnsDomestic()
	l.dnsISP(addr)
}

// dnsSecret draws the person's u (the DNS reader refuses the Everyone
// audience; this is People).
func (l *ladderOp) dnsSecret() bool {
	_, err := rand.Read(l.u[:])
	return err == nil
}

// noteDNS writes this week's six records with the standby key (a
// reveal) through note-dns publish, as the app calls it: a 0600 creds
// file deleted after the call.
func (l *ladderOp) noteDNS(keyText string) bool {
	rc := l.rc
	t0 := time.Now()
	tok, err := rc.noteDNSToken()
	if err != nil {
		rc.R.Add("", l.phase, "verb.note-dns", Pass, Fail, err.Error(), nil, t0)
		return false
	}
	c := map[string]any{"cf_token": tok, "update_secret": base64.StdEncoding.EncodeToString(l.u[:]),
		"update_audience": bundle.AudiencePeople, "zone": ladderDNSZone, "standby_key": keyText}
	body, _ := json.Marshal(c)
	creds := rc.Pub.Path("note-dns-creds.json")
	if err := os.WriteFile(creds, body, 0o600); err != nil {
		rc.R.Add("", l.phase, "verb.note-dns", Pass, Fail, err.Error(), nil, t0)
		return false
	}
	v := rc.Pub.Deploy(rc.Ctx, "note-dns", "publish", "--creds-file", creds)
	_ = os.Remove(creds)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	created, _ := ans["created"].(float64)
	replaced, _ := ans["replaced"].(float64)
	ok := v.OK() && ans["ok"] == true && ans["mode"] == "reveal" && created+replaced == 6
	if !rc.R.Add("", l.phase, "verb.note-dns", Pass, got(ok, Pass, Fail), v.Tail(),
		map[string]any{"mode": ans["mode"], "created": ans["created"], "replaced": ans["replaced"], "epoch": ans["epoch"]}, t0) {
		return false
	}
	// The zone as Cloudflare holds it: six unproxied A records under the
	// note zone (no name is printed: the evidence is the count).
	st, err := LoadCFState(rc.P.Run)
	n := 0
	if err == nil {
		for _, z := range st.Zones {
			if z.Name != ladderDNSZone {
				continue
			}
			for _, r := range z.Records {
				if r.Type == "A" && !r.Proxied {
					n++
				}
			}
		}
	}
	return rc.R.Add("", l.phase, "zone.six_a_records", Pass, got(n == 6, Pass, Fail), fmt.Sprintf("%d unproxied A records in the note zone", n), nil, t0)
}

// noteDNSToken adds a token for the note zone (zone read, DNS edit: what
// the app asks of a DNS-only token) to the lab account, keeping any
// token another op wrote.
func (rc *RunCtx) noteDNSToken() (string, error) {
	path := filepath.Join(rc.P.Run, cfTokensFile)
	var toks []CFToken
	_ = loadJSON(path, &toks)
	t := CFToken{Token: "cfwb_" + randHex(20), ID: "toknotedns", Status: "active", Zones: []string{ladderDNSZone}, Perms: []string{"zone_read", "dns_edit"}}
	toks = append(toks, t)
	body, _ := json.MarshalIndent(toks, "", "  ")
	return t.Token, os.WriteFile(path, body, 0o600)
}

// dnsPhone is a fresh phone holding the person's file, told the
// network's resolvers.
func (l *ladderOp) dnsPhone(label string, resolvers []string) (*autoPhone, float64) {
	p := l.phone(label)
	if p == nil {
		return nil, -1
	}
	t0 := time.Now()
	b, _ := json.Marshal(resolvers)
	ev := p.ask("link-dns", "link-dns "+string(b), "link-dns", 20*time.Second, t0)
	if ev == nil {
		return p, -1
	}
	n, _ := ev["usable"].(float64)
	return p, n
}

func (l *ladderOp) dnsPublic() {
	p, n := l.dnsPhone("public", []string{"1.1.1.1"})
	if p == nil {
		return
	}
	defer p.stop()
	p.add("link-dns", "", "public_resolver_not_kept", Pass, got(n == 0, Pass, Fail), fmt.Sprintf("usable=%v", n), nil, time.Now())
}

// dnsChecks: what the resolver saw of one walk: A questions only, no
// EDNS, at most six, one every 1 to 3 s.
func (l *ladderOp) dnsChecks(p *autoPhone, profile string, x *refreshAnswer, t0 time.Time) []ISPDNSRequest {
	var qs []ISPDNSRequest
	for _, q := range ISPDNSRequests(l.rc.P.Run) {
		ts, err := time.Parse(time.RFC3339Nano, q.TS)
		if err != nil || ts.Before(x.from) || ts.After(x.to) || q.Profile != profile || q.From != ClientIP {
			continue
		}
		qs = append(qs, q)
	}
	sort.Slice(qs, func(i, j int) bool { return qs[i].TS < qs[j].TS })
	var bad []string
	if len(qs) == 0 || len(qs) > 6 {
		bad = append(bad, fmt.Sprintf("%d questions (want 1 to 6)", len(qs)))
	}
	var prev time.Time
	for _, q := range qs {
		if q.QType != 1 {
			bad = append(bad, fmt.Sprintf("a question of type %d", q.QType))
		}
		if q.EDNS {
			bad = append(bad, "a question with EDNS")
		}
		if q.NameLen > ispMaxName {
			bad = append(bad, fmt.Sprintf("a name of %d characters", q.NameLen))
		}
		ts, _ := time.Parse(time.RFC3339Nano, q.TS)
		if !prev.IsZero() && ts.Sub(prev) < 900*time.Millisecond {
			bad = append(bad, fmt.Sprintf("two questions %s apart", ts.Sub(prev).Round(time.Millisecond)))
		}
		prev = ts
	}
	p.add("check", "", "resolver_saw_a_polite_reader", Pass, got(len(bad) == 0, Pass, Fail), strings.Join(bad, "; "), map[string]any{"questions": len(qs)}, t0)
	return qs
}

func (l *ladderOp) dnsDomestic() {
	p, n := l.dnsPhone("domestic", []string{DomesticResolverIP})
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	p.add("link-dns", "", "resolver_kept", Pass, got(n == 1, Pass, Fail), fmt.Sprintf("usable=%v", n), nil, t0)
	x := l.refresh(p, "check", drillArg(firstRoute(p)), t0)
	if x == nil {
		return
	}
	dns, why := x.drillWord("dns")
	ok := dns != "reached" && dns != "verified" && x.outcome != "updated"
	p.add("check", "", "nothing_found", Refused, got(ok, Refused, Pass),
		got(ok, "", fmt.Sprintf("dns=%s(%s) outcome=%s from a resolver that does not recurse abroad", dns, why, x.outcome)), x.evidence(), t0)
	l.dnsChecks(p, "domestic", x, t0)
	// The drill dials no relay, so the counter after it alone proves
	// nothing. The person presses connect: the primary is null-routed
	// and this phone has no key, so nothing may carry and the sealed
	// standby must not be dialled. The ISP phone below is the other half:
	// the same connect, after DNS gave it the key, does dial it.
	t0 = time.Now()
	c := p.press("connect", "auto", t0)
	if c == nil {
		return
	}
	p.add("connect", c.family, "does_not_carry", Blocked, got(c.connected, Fail, Blocked),
		got(c.connected, fmt.Sprintf("connected on %s with the primary null-routed and no standby key", c.routeID), ""), c.evidence(), t0)
	n0 := l.rc.dialCount(ladderDNSWatch)
	p.add("connect", "", "never_dialled_the_standby", Pass, got(n0 == 0, Pass, Fail), fmt.Sprintf("flows to the standby: %d", n0), nil, t0)
}

func (l *ladderOp) dnsISP(addr string) {
	p, n := l.dnsPhone("isp", []string{ISPResolverIP})
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	p.add("link-dns", "", "resolver_kept", Pass, got(n == 1, Pass, Fail), fmt.Sprintf("usable=%v", n), nil, t0)
	x := l.refresh(p, "check", drillArg(firstRoute(p)), t0)
	if x == nil {
		return
	}
	dns, why := x.drillWord("dns")
	var others []string
	for class := range x.drill {
		if class == "dns" {
			continue
		}
		if r, w := x.drillWord(class); r != "skipped" || w != "not_in_file" {
			others = append(others, class+"="+r+"/"+w)
		}
	}
	found := dns == "reached" || dns == "verified"
	p.add("check", "", "dns_found_the_key", Pass, got(found, Pass, Fail),
		got(found, "", fmt.Sprintf("dns=%s(%s) outcome=%s", dns, why, x.outcome)), x.evidence(), t0)
	p.add("check", "", "other_classes_not_in_file", Pass, got(len(others) == 0, Pass, Fail), strings.Join(others, "; "), nil, t0)
	qs := l.dnsChecks(p, "isp", x, t0)
	dropped := 0
	for _, q := range qs {
		if q.Result == "dropped" {
			dropped++
		}
	}
	p.add("check", "", "under_the_rate_limit", Pass, got(dropped == 0, Pass, Fail), fmt.Sprintf("%d questions dropped by the resolver's per-client rate", dropped), nil, t0)
	if b, _ := json.Marshal(x.ev); strings.Contains(string(b), addr) {
		p.add("check", "", "answer_names_no_address", Pass, Fail, "the engine's answer names the sealed standby's address", nil, t0)
	}
	t0 = time.Now()
	c := p.press("connect", "auto", t0)
	if c == nil || !p.connectedOn("connect", c, t0) {
		return
	}
	n1 := l.rc.dialCount(ladderDNSWatch)
	p.add("connect", c.family, "on_the_standby", Pass, got(n1 > 0, Pass, Fail), fmt.Sprintf("flows to the standby: %d", n1), nil, t0)
}
