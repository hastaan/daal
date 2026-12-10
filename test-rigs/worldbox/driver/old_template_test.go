package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The relays in the field were set up before wave 3, with no site name
// (review finding RR-R1). The rig must keep a world of that shape, and
// judge it by what such a relay did then, not by the site-name rules.

func TestOldTemplateOnlyOnAReleasedBox(t *testing.T) {
	for _, arg := range []string{"previous:relay-v1.6.0", "pinned:relay-v1.6.0", "pinned:relay-v1.7.0"} {
		b, _ := parseBoxRelease(arg)
		if err := oldTemplateAllowed(b); err != nil {
			t.Errorf("%s: %v", arg, err)
		}
	}
	for _, arg := range []string{"tree", "staged:relay-v1.7.0"} {
		b, _ := parseBoxRelease(arg)
		if oldTemplateAllowed(b) == nil {
			t.Errorf("%s: --old-template accepted on a box no relay in the field runs", arg)
		}
	}
}

func TestSiteNameRecordRule(t *testing.T) {
	if siteNameRecordProblem(false, "") == "" {
		t.Error("a site-name relay with no site name must be red (finding R5)")
	}
	if p := siteNameRecordProblem(false, "a.example"); p != "" {
		t.Error(p)
	}
	if p := siteNameRecordProblem(true, ""); p != "" {
		t.Errorf("an old-template relay has no site name: %s", p)
	}
	if siteNameRecordProblem(true, "a.example") == "" {
		t.Error("an old-template world whose record holds a site name models nothing in the field: it must be red")
	}
}

func TestOldTemplateCertShape(t *testing.T) {
	good := boxCertInfo{DNS: []string{"cover.example"}, IPs: []string{"203.0.113.10"}}
	if p := oldTemplateCertProblems(good, "cover.example", "203.0.113.10", false); len(p) != 0 {
		t.Errorf("the old certificate shape: %v", p)
	}
	// The site-name shape (wave 3): the site first, no address.
	site := boxCertInfo{DNS: []string{"site.example"}}
	if p := oldTemplateCertProblems(site, "cover.example", "203.0.113.10", false); len(p) != 2 {
		t.Errorf("a site-name certificate passed as old: %v", p)
	}
	if p := oldTemplateCertProblems(good, "cover.example", "203.0.113.10", true); len(p) != 1 {
		t.Errorf("a box with /etc/daal/site-name passed as old: %v", p)
	}
	if p := oldTemplateCertProblems(boxCertInfo{Err: "no certificate"}, "c", "a", false); len(p) != 1 {
		t.Errorf("an unreadable certificate: %v", p)
	}
}

func TestCoverMoveCertWant(t *testing.T) {
	v16, _ := parseBoxRelease("previous:relay-v1.6.0")
	v17, _ := parseBoxRelease("pinned:relay-v1.7.0")
	// Old template, any daemon: re-issued for the new cover host.
	for _, b := range []BoxRelease{v16, v17} {
		first, p := coverMoveCertWant(true, b, false, "", "new.example")
		if first != "new.example" || len(p) != 0 {
			t.Errorf("%s old template: first %q, problems %v", b, first, p)
		}
		if _, p := coverMoveCertWant(true, b, true, "", "new.example"); len(p) != 1 {
			t.Errorf("%s old template: a renewal must be red, got %v", b, p)
		}
	}
	// Site name on a 1.7.0 daemon: renewed, the site stays first.
	first, p := coverMoveCertWant(false, v17, true, "site.example", "new.example")
	if first != "site.example" || len(p) != 0 {
		t.Errorf("site name, renewed: first %q, problems %v", first, p)
	}
	if _, p := coverMoveCertWant(false, v17, false, "site.example", "new.example"); len(p) != 1 {
		t.Errorf("site name on a 1.7.0 daemon, no renewal: want one problem, got %v", p)
	}
	if _, p := coverMoveCertWant(false, v16, false, "", "new.example"); len(p) != 1 {
		t.Errorf("no site name without --old-template: want red, got %v", p)
	}
}

func TestNaiveNameAfterCoverMove(t *testing.T) {
	rec := Record{CoverSNI: "cover.example"}
	if want, _, p := naiveNameWant(true, rec); want != "cover.example" || p != "" {
		t.Errorf("old template: want %q (%s)", want, p)
	}
	if _, _, p := naiveNameWant(false, rec); p == "" {
		t.Error("no site name without --old-template must be red")
	}
	rec.SiteName = "site.example"
	if want, _, p := naiveNameWant(false, rec); want != "site.example" || p != "" {
		t.Errorf("site name: want %q (%s)", want, p)
	}
	if _, _, p := naiveNameWant(true, rec); p == "" {
		t.Error("old template with a site name must be red")
	}
}

func TestHelloWant(t *testing.T) {
	for _, mode := range []string{"on", "off", "on-again"} {
		signed, wire := helloWant(true, mode, "", "203.0.113.10")
		if signed != "203.0.113.10" || wire != "" {
			t.Errorf("old template, %s: signed %q wire %q; the switch has no name to pass", mode, signed, wire)
		}
	}
	if s, w := helloWant(false, "on", "site.example", "203.0.113.10"); s != "site.example" || w != "site.example" {
		t.Errorf("site name, on: %q %q", s, w)
	}
	if s, w := helloWant(false, "off", "site.example", "203.0.113.10"); s != "203.0.113.10" || w != "" {
		t.Errorf("site name, off: %q %q", s, w)
	}
}

// The prober on an old-template relay: the data-plane certificate names
// the cover host first. The site-name checks are not run (they would be
// red for every relay in the field).
func TestProberOldTemplate(t *testing.T) {
	newRC := func(old bool, sans []string) *RunCtx {
		f, err := os.Create(filepath.Join(t.TempDir(), "results.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		rc := &RunCtx{Ctx: context.Background(), P: Paths{Run: t.TempDir()},
			R: &Results{run: "t", scenario: "clean", file: f, human: io.Discard, box: BoxPinned}}
		rc.oldTemplate = old
		rc.box, _ = parseBoxRelease("previous:relay-v1.6.0")
		rc.Rec = Record{CoverSNI: "cover.example", PublicIP: "203.0.113.10"}
		rc.Serve = []string{"vless-reality", "websocket-tls"}
		ws := Family{Name: "websocket-tls"}
		ws.Endpoint.Port, ws.Endpoint.Proto = 8444, "tcp"
		rc.Fams = map[string]Family{"vless-reality": {Name: "vless-reality"}, "websocket-tls": ws}
		res := []FaceResult{{Port: 8444, Open: true, TLS: []FaceTLS{{SNI: "", OK: true, SANs: sans}}}}
		rc.proberSiteName("op:prober", res, map[int]string{8444: "websocket-tls"})
		return rc
	}
	verdict := func(rc *RunCtx, id string) (Check, bool) {
		for _, c := range rc.R.all {
			if c.Check == id {
				return c, true
			}
		}
		return Check{}, false
	}
	rc := newRC(true, []string{"cover.example", "203.0.113.10"})
	if c, ok := verdict(rc, "old_template.data_plane_names_cover"); !ok || !c.OK {
		t.Fatalf("the old certificate must pass: %+v", rc.R.all)
	}
	if _, ok := verdict(rc, "site_name"); ok {
		t.Fatal("the site-name check ran on an old-template relay")
	}
	if _, ok := verdict(rc, "ws_alpn"); !ok {
		t.Fatal("ws_alpn must still be recorded on an old-template relay")
	}
	rc = newRC(true, []string{"site.example"})
	if c, ok := verdict(rc, "old_template.data_plane_names_cover"); !ok || c.OK {
		t.Fatalf("a site-name certificate on an old-template relay must be red: %+v", rc.R.all)
	}
	// Without --old-template the site-name rule stands (finding R5).
	rc = newRC(false, []string{"cover.example", "203.0.113.10"})
	if c, ok := verdict(rc, "site_name"); !ok || c.OK {
		t.Fatalf("no site name without --old-template must be red: %+v", rc.R.all)
	}
}

// The full plan keeps worlds of the relays in the field: a previous
// box set up with the old template, run through the lifecycle, the
// standby, and a cover move then an address move (l2 before l3, so the
// naive check after both runs) with the hello switch and the prober.
func TestFullPlanRunsTheOldTemplate(t *testing.T) {
	plan := e2ePlan(t, "full")
	need := map[string]bool{"lifecycle": false, "standby-promote": false, "hello": false, "prober": false, "l2-then-l3": false}
	for label, args := range plan {
		if !strings.Contains(args, "--old-template") {
			continue
		}
		if !strings.Contains(args, "--mgmt=previous:") {
			t.Errorf("%s: --old-template on a box that is not a previous release", label)
		}
		if !strings.HasPrefix(label, "previous.oldtemplate.") {
			t.Errorf("%s: an old-template world is named previous.oldtemplate.*", label)
		}
		f := strings.Fields(args)
		for i := 0; i+1 < len(f); i++ {
			if f[i] != "--ops" {
				continue
			}
			ops := strings.Split(f[i+1], ",")
			l2 := -1
			for j, o := range ops {
				if _, ok := need[o]; ok {
					need[o] = true
				}
				if o == "l2" {
					l2 = j
				}
				if o == "l3" && l2 >= 0 && l2 < j {
					need["l2-then-l3"] = true
				}
			}
		}
	}
	for o, seen := range need {
		if !seen {
			t.Errorf("full mode runs %s on no old-template box", o)
		}
	}
}

// old-template.py must find the draw in today's cli.go exactly once,
// and the copy must throw the drawn name away.
func TestOldTemplateOverlay(t *testing.T) {
	out := t.TempDir()
	cmd := exec.Command("python3", filepath.Join(rigDir(t), "old-template.py"), out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("old-template.py: %v\n%s", err, b)
	}
	body, err := os.ReadFile(filepath.Join(out, "cli.go"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	draw := strings.Index(s, "siteName, err := sni.NewSiteName(rand.Reader)")
	drop := strings.Index(s, "\tsiteName = \"\"")
	use := strings.Index(s, "SiteName:          siteName,")
	if draw < 0 || drop < draw || (use >= 0 && use < drop) {
		t.Fatalf("the copy does not drop the name between the draw (%d) and its use (%d): %d", draw, use, drop)
	}
	ov, err := os.ReadFile(filepath.Join(out, "overlay.json"))
	if err != nil || !strings.Contains(string(ov), "publisher/deploy/cli/cli.go") {
		t.Fatalf("overlay.json: %v %s", err, ov)
	}
}
