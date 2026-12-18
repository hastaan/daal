package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fieldtestreport"
)

// Test mode's report delivery (specs/field-test-v1.md §5–§7), from both
// seats: a TEST phone (wb-client, the field-test engine every go build
// without `nofieldtest` makes) holding a person's file with the tester
// member, on a relay whose signed routes carry the gate naming its slot;
// and the publisher with the report inbox (Drop.gs pasted on the lab's
// Google, fakedrop.go), pulling the parts and opening them with the
// field-test report key.
//
//	report-drop           connected: the phone's reports go up THROUGH
//	                      THE TUNNEL (the inbox sees the relay's egress,
//	                      never the phone); the publisher pulls, joins,
//	                      opens (trigger, tester slot ref) and acks; the
//	                      person's "Copy a report" armor opens too.
//	report-drop-blackout  the relay blocked by the censor:
//	                      (a) no route active: the pass_failed report
//	                          goes DIRECT through the front, from the
//	                          phone's own address;
//	                      (b) failed-but-running (connected, then
//	                          blocked; the mirrors cut too so the engine's
//	                          walk finds nothing): the report leaves only
//	                          in the recovery window's one slot; the
//	                          relay back → reconnected, and the
//	                          reconnected bundle's upload ring shows the
//	                          slot (path recovery, answer ok).
//	report-drop-guard     no direct dial to Google while a route is
//	                      active and not carrying outside a recovery
//	                      window (a pack with no mirror: no walk, no
//	                      window), and none at all — tunnel or direct —
//	                      in lifeline-strict; each with a positive
//	                      control that the same watch sees a delivery.
//
// What is real: report-keygen, report-drop-keygen, report-drop-script,
// report-drop-slot, reports-pull (ping, FT-G3 selftest, pull, ack),
// report-open (sealed and --armored), bind-and-sign
// --field-test-gate-file, users-pack-sbpx with the tester member,
// users-unpack-sbpx; the engine's recorder, triggers, outbox, uploader,
// guarded dialers, recovery slot and front POST. What stands in: Google
// (fakegfe.go, fakedrop.go) and the Android host's events (wb-client
// ft-event, fieldtest.go).
//
// The gate is written the way the wizard writes it: 16 sorted slot refs,
// the tester's and 15 random decoys; the drop ref and slot ref from
// §1.3's formulas, computed here, not by the publisher's code.

func init() {
	Ops["report-drop"] = opReportDrop
	Ops["report-drop-blackout"] = opReportDropBlackout
	Ops["report-drop-guard"] = opReportDropGuard
}

const (
	ftConnTable = "wb_op_ft"
	ftCutTable  = "wb_op_ft_cut"
	// ftUploadWait bounds "the uploader delivers": 30 s after a report
	// is queued or a pass ends, an attempt of at most 90 s, a loaded
	// machine.
	ftUploadWait = 200 * time.Second
	// ftQuietWatch: how long a guard watches for a dial that must not
	// come — past the uploader's 30 s wakes after the report was queued
	// and after the pass ended, with room for an attempt.
	ftQuietWatch = 100 * time.Second
	// ftProcessStart is a host event whose exit reason makes a
	// `restart` report (§4.1).
	ftProcessStart = `{"kind":"process_start","exit":{"reason":"low_memory","status":0,"at":"2026-12-13T08:00:00.000Z"},"vpn_wanted":true,"vpn_running":false,"sdk":30,"release":"11","maker":"samsung","model":"SM-A125F","low_ram":true}`
	// ftNetValidated: the network callback's "validated" (it wakes the
	// uploader 30 s later, §5.1).
	ftNetValidated = `{"kind":"net","type":"wifi","validated":true,"metered":false,"roaming":false,"captive":false,"ipv6":false,"sim_mccmnc":"","sim_operator":"","net_operator":"","dns":[],"private_dns":"off","private_dns_name":""}`
)

// ftWorld is one op's inbox, keys and tester slot.
type ftWorld struct {
	rc       *RunCtx
	phase    string
	tag      string
	reportTo string // the field-test report address (daal1…)
	keyFile  string // the report private key (publisher dir, 0600)
	dropKey  string // the drop key file
	url      string // the inbox /exec address
	slot     string
	tok      string
	until    string
	hosts    string // the phone's view: storage mirrors + Google
}

func (w *ftWorld) add(id, expect, gotV, detail string, ev map[string]any, t0 time.Time) bool {
	return w.rc.R.Add("", w.phase, id, expect, gotV, detail, ev, t0)
}

// verb runs one publisher verb and parses its JSON line.
func (w *ftWorld) verb(label string, stdin []byte, args ...string) (map[string]any, Verb) {
	var v Verb
	if stdin != nil {
		v = w.rc.Pub.deployStdin(w.rc.Ctx, stdin, args...)
	} else {
		v = w.rc.Pub.Deploy(w.rc.Ctx, args...)
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(strings.TrimSpace(v.Stdout)), &out)
	return out, v
}

// ftSetup: Google up, the phone's hosts, the report key, the inbox
// pasted and checked the way the wizard connects it (§7.6: ping, then
// the FT-G3 selftest), one tester slot.
func ftSetup(rc *RunCtx, phase, tag string) (*ftWorld, bool) {
	w := &ftWorld{rc: rc, phase: phase, tag: tag, until: time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")}
	t0 := time.Now()
	if err := rc.BringUpGoogle(); err != nil {
		return nil, w.add("google.up", Pass, Fail, err.Error(), nil, t0)
	}
	fc, ok := rc.freshChannel(phase)
	if !ok {
		return nil, false
	}
	hosts, err := rc.phoneHostsWithGoogle(fc.hosts)
	if err != nil {
		return nil, w.add("phone.hosts", Pass, Fail, err.Error(), nil, t0)
	}
	w.hosts = hosts

	w.keyFile = rc.Pub.Path("ft-" + tag + "-report.key")
	w.dropKey = rc.Pub.Path("ft-" + tag + "-drop.key")
	_ = os.Remove(w.keyFile)
	_ = os.Remove(w.dropKey)
	out, v := w.verb("report-keygen", nil, "report-keygen", "--out", w.keyFile)
	w.reportTo, _ = out["report_to"].(string)
	if !w.add("verb.report-keygen", Pass, got(v.OK() && strings.HasPrefix(w.reportTo, "daal1"), Pass, Fail), v.Tail(), nil, t0) {
		return nil, false
	}
	t0 = time.Now()
	_, v = w.verb("report-drop-keygen", nil, "report-drop-keygen", "--out", w.dropKey)
	if !w.add("verb.report-drop-keygen", Pass, got(v.OK(), Pass, Fail), v.Tail(), nil, t0) {
		return nil, false
	}
	// The owner pastes the script the helper filled in. (Its text holds
	// the drop key, as the update channel's Code.gs holds its write key;
	// the lab's keys are made for this run.)
	t0 = time.Now()
	out, v = w.verb("report-drop-script", nil, "report-drop-script", "--drop-key-file", w.dropKey)
	script, _ := out["script"].(string)
	if !w.add("verb.report-drop-script", Pass, got(v.OK() && script != "", Pass, Fail), oneLine(v.Stderr, 200), nil, t0) {
		return nil, false
	}
	dep := "AKfycbFt" + tag + randHex(14)
	if err := os.MkdirAll(filepath.Join(rc.P.Run, googlePasteDir), 0o755); err == nil {
		err = os.WriteFile(filepath.Join(rc.P.Run, googlePasteDir, dep+".gs"), []byte(script), 0o644)
	}
	if err != nil {
		return nil, w.add("inbox.pasted", Pass, Fail, err.Error(), nil, t0)
	}
	w.url = "https://script.google.com/macros/s/" + dep + "/exec"
	for _, mode := range []string{"--ping", "--selftest"} {
		t0 = time.Now()
		out, v = w.verb("reports-pull", nil, "reports-pull", "--url", w.url, "--drop-key-file", w.dropKey, mode)
		if !w.add("verb.reports-pull"+mode, Pass, got(v.OK() && out["ok"] == true, Pass, Fail), v.Tail()+" "+v.Stdout, nil, t0) {
			return nil, false
		}
	}
	t0 = time.Now()
	out, v = w.verb("report-drop-slot", nil, "report-drop-slot", "--drop-key-file", w.dropKey)
	w.slot, _ = out["slot"].(string)
	w.tok, _ = out["tok"].(string)
	if !w.add("verb.report-drop-slot", Pass, got(v.OK() && len(w.slot) == 11 && len(w.tok) == 22, Pass, Fail), oneLine(v.Stderr, 200), nil, t0) {
		return nil, false
	}
	return w, true
}

// ftRef is §1.3's ref: hex(SHA-256(label + "\n" + s))[0:32].
func ftRef(label, s string) string {
	h := sha256.Sum256([]byte(label + "\n" + s))
	return hex.EncodeToString(h[:16])
}

// sign is bind-and-sign with the gate naming this tester; mirrors: the
// storage freshness mirrors (a walk has somewhere to go) or none (no
// walk, no recovery window).
func (w *ftWorld) sign(label string, mirrors bool) (string, bool) {
	rc := w.rc
	t0 := time.Now()
	slots := []string{ftRef("daal-fieldtest-slot", w.slot)}
	for len(slots) < 16 {
		slots = append(slots, randHex(16))
	}
	sort.Strings(slots)
	gate, _ := json.Marshal(map[string]any{"until": w.until, "report_to": w.reportTo,
		"drop_ref": ftRef("daal-fieldtest-drop", w.url), "slots": slots})
	gf := rc.Pub.Path("ft-" + w.tag + "-gate.json")
	if err := os.WriteFile(gf, gate, 0o600); err != nil {
		return "", w.add("gate_file", Pass, Fail, err.Error(), nil, t0)
	}
	args := []string{"--field-test-gate-file", gf}
	if mirrors {
		args = append(append([]string{}, freshMirrorFlags...), args...)
	}
	out := "ft-" + w.tag + "-" + label + ".sbp"
	v := rc.Pub.BindAndSign(rc.Ctx, out, args...)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	return out, w.add("verb.bind-and-sign."+label, Pass, got(v.OK() && ans["field_test_gate"] == true, Pass, Fail), v.Tail(),
		map[string]any{"field_test_gate": ans["field_test_gate"], "mirrors": mirrors}, t0)
}

// personFile is the tester's file: r1's credentials, the person's
// update secret (people) and the tester member, sealed to the phone and
// opened on it.
func (w *ftWorld) personFile(label, base string) (string, bool) {
	rc := w.rc
	t0 := time.Now()
	raw, err := os.ReadFile(rc.Pub.Path("creds-r1.json"))
	var c map[string]any
	if err == nil {
		err = json.Unmarshal(raw, &c)
	}
	if err != nil {
		return "", w.add("person_file."+label, Pass, Fail, errStr(err), nil, t0)
	}
	u := make([]byte, bundle.UpdateSecretLen)
	_, _ = rand.Read(u)
	c["update_secret"] = base64.StdEncoding.EncodeToString(u)
	c["update_audience"] = bundle.AudiencePeople
	c["field_test"] = map[string]any{"v": 1, "until": w.until, "report_to": w.reportTo, "drop": w.url, "slot": w.slot, "tok": w.tok}
	body, _ := json.Marshal(c)
	creds := rc.Pub.Path("creds-r1-ft-" + w.tag + ".json")
	if err := os.WriteFile(creds, body, 0o600); err != nil {
		return "", w.add("person_file."+label, Pass, Fail, err.Error(), nil, t0)
	}
	defer os.Remove(creds)
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", w.add("person_file."+label, Pass, Fail, err.Error(), nil, t0)
	}
	rec, _ := rc.Pub.Record()
	sbpx := "ft-" + w.tag + "-" + label + ".sbpx"
	args := []string{"users-pack-sbpx", "--in", rc.Pub.Path(base), "--recipient-pub-hex", hex.EncodeToString(priv.PublicKey().Bytes()),
		"--out", rc.Pub.Path(sbpx), "--creds-file", creds, "--server", rec.PublicIP}
	if rec.CoverSNI != "" {
		args = append(args, "--cover-sni", rec.CoverSNI)
	}
	ans, v := w.verb("users-pack-sbpx", nil, args...)
	if !w.add("verb.users-pack-sbpx."+label, Pass, got(v.OK() && ans["field_test"] == true, Pass, Fail), v.Tail(),
		map[string]any{"field_test": ans["field_test"]}, t0) {
		return "", false
	}
	if strings.Contains(v.Stdout+v.Stderr, w.tok) {
		w.add("users-pack-sbpx."+label+".token_not_printed", Pass, Fail, "users-pack-sbpx printed the tester's upload token", nil, t0)
	}
	t0 = time.Now()
	held := "ft-" + w.tag + "-" + label + ".sbp"
	_, v = w.verb("users-unpack-sbpx", []byte(hex.EncodeToString(priv.Bytes())+"\n"), "users-unpack-sbpx",
		"--in", rc.Pub.Path(sbpx), "--out", rc.Pub.Path(held))
	return rc.Pub.Path(held), w.add("verb.users-unpack-sbpx."+label, Pass, got(v.OK(), Pass, Fail), v.Tail(), nil, t0)
}

// phone starts a test phone holding pack, seeing the mirrors and Google
// with no tunnel (its own /etc/hosts, the lab CA). It turns tunnelled
// refresh on after every connect, as the Android service does: without
// it the engine has no tunnel dialer and a connected phone's uploads
// stop at tunnel_required (§5.2 rule 3), which no family phone does.
func (w *ftWorld) phone(a *autoOp, label, pack string) *autoPhone {
	saved := w.rc.Pack
	w.rc.Pack = pack
	defer func() { w.rc.Pack = saved }()
	return a.start("ft-"+label, ClientOpts{LivenessS: c0Liveness, RecheckS: c0Recheck, Hosts: w.hosts, CAFile: w.rc.P.CA(), EngineLog: true,
		TunnelRefresh: true})
}

// ftStatus is engine_fieldtest_status and the diagnostics beside it.
type ftStatus struct {
	ev                     map[string]any
	on                     bool
	until, lastTry         string
	queued, sent           int
	build                  string
	autoState, routeCheck  string
	recoveryState          string
	routeRunning, answered bool
}

func ftNum(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func (p *autoPhone) ftStatus(step string, t0 time.Time) ftStatus {
	ev := p.ask(step, "ft-status", "ft-status", 20*time.Second, t0)
	if ev == nil {
		return ftStatus{}
	}
	st, _ := ev["status"].(map[string]any)
	s := ftStatus{ev: ev, answered: st != nil}
	s.on, _ = st["on"].(bool)
	s.until, _ = st["until"].(string)
	s.lastTry, _ = st["last_try"].(string)
	s.build, _ = st["build"].(string)
	s.queued, s.sent = ftNum(st["queued"]), ftNum(st["sent"])
	blk, _ := ev["auto"].(map[string]any)
	s.autoState, _ = blk["state"].(string)
	s.routeCheck, _ = ev["route_check"].(string)
	rec, _ := ev["relay_recovery"].(map[string]any)
	s.recoveryState, _ = rec["state"].(string)
	s.routeRunning, _ = ev["route_running"].(bool)
	return s
}

func (s ftStatus) evidence() map[string]any {
	return map[string]any{"on": s.on, "until": s.until, "queued": s.queued, "sent": s.sent, "last_try": s.lastTry,
		"auto": s.autoState, "route_check": s.routeCheck, "relay_recovery": s.recoveryState, "route_running": s.routeRunning}
}

// onCheck: test mode is on for this tester, with the build's sentinel.
func (w *ftWorld) onCheck(p *autoPhone, step string, t0 time.Time) bool {
	s := p.ftStatus(step, t0)
	ok := s.on && s.until == w.until && s.build == "daal-fieldtest-compiled-v1"
	return p.add(step, "", "test_mode_on", Pass, got(ok, Pass, Fail),
		got(ok, "", fmt.Sprintf("engine_fieldtest_status: on=%v until=%q (want %q) build=%q", s.on, s.until, w.until, s.build)), s.evidence(), t0)
}

// event sends one host event; want: the engine's answer (0 recorded).
func (p *autoPhone) ftEvent(step, js string, t0 time.Time) int {
	ev := p.ask(step, "ft-event "+js, "ft-event", 20*time.Second, t0)
	if ev == nil {
		return -9
	}
	return ftNum(ev["rc"])
}

// personReport presses "Copy a report"; it returns the armor.
func (p *autoPhone) ftPersonReport(step string, t0 time.Time) (armor string, queued bool, ok bool) {
	ev := p.ask(step, "ft-report", "ft-report", 30*time.Second, t0)
	if ev == nil {
		return "", false, false
	}
	ans, _ := ev["answer"].(map[string]any)
	armor, _ = ans["armor"].(string)
	queued, _ = ans["queued"].(bool)
	ok = armor != "" && ans["refused"] == nil
	p.add(step, "", "person_report", Pass, got(ok, Pass, Fail), got(ok, "", fmt.Sprintf("engine_fieldtest_report: %v %v", ans, ev["error"])),
		map[string]any{"queued": queued, "chunks": ans["chunks"]}, t0)
	return armor, queued, ok
}

// waitSent polls until the engine counts a delivery beyond sentBefore.
func (p *autoPhone) ftWaitSent(step string, sentBefore int, t0 time.Time) (ftStatus, bool) {
	rc := p.op.rc
	deadline := time.Now().Add(ftUploadWait)
	var s ftStatus
	for time.Now().Before(deadline) && rc.Ctx.Err() == nil {
		s = p.ftStatus(step, t0)
		if !s.answered {
			return s, false
		}
		if s.sent > sentBefore {
			return s, true
		}
		time.Sleep(2 * time.Second)
	}
	return s, false
}

// dropUploads: the inbox's upload requests since index from, split by
// who made them (the phone's own address, or anything else: the relay's
// egress for an upload through the tunnel).
func ftDropUploads(run string, from int) (fromPhone, other int, words []string) {
	reqs := GoogleRequests(run)
	if from > len(reqs) {
		from = len(reqs)
	}
	for _, q := range reqs[from:] {
		if !strings.HasPrefix(q.Detail, "drop:upload:") {
			continue
		}
		words = append(words, strings.TrimPrefix(q.Detail, "drop:upload:"))
		if strings.HasPrefix(q.From, ClientIP+":") {
			fromPhone++
		} else {
			other++
		}
	}
	return
}

// ftOpened is one report the publisher pulled and opened.
type ftOpened struct {
	rid, slot string
	bundle    map[string]any
}

func (o ftOpened) trigger() string { s, _ := o.bundle["trigger"].(string); return s }

func (o ftOpened) slotRef() string {
	t, _ := o.bundle["tester"].(map[string]any)
	s, _ := t["slot_ref"].(string)
	return s
}

// uploads is the bundle's upload ring: path/answer pairs.
func (o ftOpened) uploads() []string {
	rows, _ := o.bundle["uploads"].([]any)
	var out []string
	for _, r := range rows {
		m, _ := r.(map[string]any)
		out = append(out, fmt.Sprintf("%v/%v", m["path"], m["answer"]))
	}
	return out
}

// pull is the publisher's fetch: reports-pull, the parts joined per
// report in index order, report-open with the field-test key, then the
// parts acked — what the wizard's inbox page does.
func (w *ftWorld) pull(label string) ([]ftOpened, bool) {
	rc := w.rc
	t0 := time.Now()
	dir := rc.Pub.Path("ft-" + w.tag + "-pull-" + label)
	_ = os.RemoveAll(dir)
	out, v := w.verb("reports-pull", nil, "reports-pull", "--url", w.url, "--drop-key-file", w.dropKey, "--out-dir", dir)
	rows, _ := out["parts"].([]any)
	if !w.add("verb.reports-pull."+label, Pass, got(v.OK() && len(rows) > 0, Pass, Fail), v.Tail()+" "+oneLine(v.Stdout, 300),
		map[string]any{"parts": len(rows)}, t0) {
		return nil, false
	}
	byRID := map[string][]fieldtestreport.IndexedPart{}
	slotOf := map[string]string{}
	var ids []string
	for _, r := range rows {
		m, _ := r.(map[string]any)
		id, _ := m["id"].(string)
		rid, _ := m["rid"].(string)
		slot, _ := m["slot"].(string)
		data, err := os.ReadFile(filepath.Join(dir, id+".part"))
		if err != nil {
			w.add("pull."+label+".part_on_disk", Pass, Fail, err.Error(), nil, t0)
			return nil, false
		}
		byRID[rid] = append(byRID[rid], fieldtestreport.IndexedPart{I: ftNum(m["i"]), N: ftNum(m["n"]), Data: data})
		slotOf[rid] = slot
		ids = append(ids, id)
	}
	var opened []ftOpened
	var bad []string
	for rid, parts := range byRID {
		sealed, err := fieldtestreport.JoinIndexed(parts)
		if err != nil {
			bad = append(bad, rid+": "+err.Error())
			continue
		}
		f := filepath.Join(dir, rid+".sealed")
		if err := os.WriteFile(f, sealed, 0o600); err != nil {
			bad = append(bad, rid+": "+err.Error())
			continue
		}
		_, ov := w.verb("report-open", nil, "report-open", "--in", f, "--key", w.keyFile)
		var b map[string]any
		if err := json.Unmarshal([]byte(ov.Stdout), &b); err != nil || !ov.OK() || b["kind"] != "daal-fieldtest-v1" {
			bad = append(bad, rid+": report-open "+oneLine(ov.Tail(), 200))
			continue
		}
		opened = append(opened, ftOpened{rid: rid, slot: slotOf[rid], bundle: b})
	}
	var trig []string
	for _, o := range opened {
		trig = append(trig, o.trigger())
	}
	w.add("pull."+label+".opened", Pass, got(len(bad) == 0 && len(opened) > 0, Pass, Fail), strings.Join(bad, "; "),
		map[string]any{"reports": len(opened), "triggers": trig}, t0)
	// Every report is this tester's: the part names carry the slot, the
	// bundle its ref (what the Publisher turns into the person's name).
	var wrong []string
	for _, o := range opened {
		if o.slot != w.slot || o.slotRef() != ftRef("daal-fieldtest-slot", w.slot)[:8] {
			wrong = append(wrong, fmt.Sprintf("%s: slot ok=%v slot_ref=%s", o.trigger(), o.slot == w.slot, o.slotRef()))
		}
	}
	w.add("pull."+label+".this_tester", Pass, got(len(wrong) == 0, Pass, Fail), strings.Join(wrong, "; "), nil, t0)
	// Acked after a successful open (§7.5 joining).
	t0 = time.Now()
	idsFile := filepath.Join(dir, "ack.json")
	body, _ := json.Marshal(ids)
	_ = os.WriteFile(idsFile, body, 0o600)
	ack, av := w.verb("reports-pull", nil, "reports-pull", "--url", w.url, "--drop-key-file", w.dropKey, "--ack-ids-file", idsFile)
	w.add("verb.reports-pull.ack."+label, Pass, got(av.OK() && ftNum(ack["deleted"]) == len(ids), Pass, Fail), av.Tail()+" "+av.Stdout, nil, t0)
	return opened, len(opened) > 0
}

func ftFind(opened []ftOpened, trigger string) *ftOpened {
	for i := range opened {
		if opened[i].trigger() == trigger {
			return &opened[i]
		}
	}
	return nil
}

// watchGoogle counts the phone's NEW connections to any address of the
// lab's Google: a dial straight from the phone, never one through the
// tunnel (that one leaves from the relay).
func (rc *RunCtx) ftWatchGoogle() error {
	rule := fmt.Sprintf("add table inet %[1]s; delete table inet %[1]s; add table inet %[1]s; add counter inet %[1]s dials; "+
		"add chain inet %[1]s f { type filter hook forward priority -20; }; "+
		"add rule inet %[1]s f ip saddr %[2]s ip daddr %[3]s ct state new counter name dials",
		ftConnTable, ClientIP, GoogleNet)
	_, err := sh(rc.Ctx, inNS(NSCensor, "nft", rule)...)
	return err
}

// ftCutMirrors drops the phone's way to the freshness mirrors: the
// engine's walk then finds nothing.
func (rc *RunCtx) ftCutMirrors() error {
	rule := "add table inet " + ftCutTable + "; add chain inet " + ftCutTable + " f { type filter hook forward priority -6; }; " +
		"add rule inet " + ftCutTable + " f ip daddr " + StorageIP + " drop"
	_, err := sh(rc.Ctx, inNS(NSCensor, "nft", rule)...)
	return err
}

func ftPrecheck(rc *RunCtx, phase, name string) bool {
	if (&autoOp{rc: rc}).scenarioBlocks() {
		rc.R.Add("", phase, name, Skipped, Skipped, "the scenario already blocks a family; this op needs a phone that can connect first", nil, time.Now())
		return false
	}
	return true
}

// ---- report-drop ---------------------------------------------------------

func opReportDrop(rc *RunCtx) {
	const phase = "op:report-drop"
	if !ftPrecheck(rc, phase, "report-drop") {
		return
	}
	w, ok := ftSetup(rc, phase, "rd")
	if !ok {
		return
	}
	base, ok := w.sign("base", false)
	if !ok {
		return
	}
	pack, ok := w.personFile("r1", base)
	if !ok {
		return
	}
	a := &autoOp{rc: rc, phase: phase}
	p := w.phone(a, "connected", pack)
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	if !w.onCheck(p, "on", t0) {
		return
	}
	x := p.press("connect", "auto", t0)
	if x == nil || !p.connectedOn("connect", x, t0) {
		return
	}
	// The process start a low-memory kill leaves (a `restart` report),
	// then the person's button (a `person` report and its armor).
	t0 = time.Now()
	reqBefore := len(GoogleRequests(rc.P.Run))
	n := p.ftEvent("restart", ftProcessStart, t0)
	p.add("restart", "", "event_recorded", Pass, got(n == 0, Pass, Fail), fmt.Sprintf("engine_fieldtest_event answered %d", n), nil, t0)
	armor, _, aok := p.ftPersonReport("person", t0)
	// The recorder builds and seals off the caller's goroutine: give it
	// a moment, and read the count before the uploader's first wake
	// (30 s after the first report was queued).
	before := p.ftStatus("queued", t0)
	for i := 0; i < 10 && before.answered && before.queued+before.sent < 2; i++ {
		time.Sleep(time.Second)
		before = p.ftStatus("queued", t0)
	}
	p.add("queued", "", "reports_queued", Pass, got(before.queued+before.sent >= 2, Pass, Fail),
		fmt.Sprintf("queued=%d sent=%d (restart and person)", before.queued, before.sent), before.evidence(), t0)

	s, sent := p.ftWaitSent("delivered", before.sent, t0)
	for sent && s.queued > 0 && time.Since(t0) < ftUploadWait {
		time.Sleep(3 * time.Second)
		s = p.ftStatus("delivered", t0)
	}
	p.add("delivered", "", "uploaded_while_connected", Pass, got(sent && s.queued == 0, Pass, Fail),
		got(sent && s.queued == 0, "", fmt.Sprintf("after %s: sent=%d queued=%d last_try=%q", time.Since(t0).Round(time.Second), s.sent, s.queued, s.lastTry)), s.evidence(), t0)
	phone, other, words := ftDropUploads(rc.P.Run, reqBefore)
	p.add("delivered", "", "through_the_tunnel", Pass, got(phone == 0 && other > 0, Pass, Fail),
		fmt.Sprintf("inbox uploads from the phone's own address=%d, from elsewhere (the relay)=%d; answers %v", phone, other, words),
		map[string]any{"from_phone": phone, "from_relay": other}, t0)

	opened, ok := w.pull("connected")
	if ok {
		for _, want := range []string{"restart", "person"} {
			o := ftFind(opened, want)
			p.add("opened", "", "report_"+want, Pass, got(o != nil, Pass, Fail), got(o != nil, "", "no "+want+" report among the pulled ones"), nil, t0)
		}
		if o := ftFind(opened, "restart"); o != nil {
			life, _ := o.bundle["life"].([]any)
			exit := false
			for _, l := range life {
				m, _ := l.(map[string]any)
				if m["kind"] == "process_start" && strings.Contains(fmt.Sprint(m), "low_memory") {
					exit = true
				}
			}
			p.add("opened", "", "restart_names_the_exit_reason", Pass, got(exit, Pass, Fail), "", nil, t0)
		}
	}
	// The armored copy, pasted on the Publisher (FT-5's lab half).
	if aok {
		t0 = time.Now()
		f := rc.Pub.Path("ft-rd-armor.txt")
		_ = os.WriteFile(f, []byte("from the messenger:\n"+armor+"\n"), 0o600)
		_, v := w.verb("report-open", nil, "report-open", "--in", f, "--armored", "--key", w.keyFile)
		var b map[string]any
		_ = json.Unmarshal([]byte(v.Stdout), &b)
		ok := v.OK() && b["kind"] == "daal-fieldtest-v1" && b["short"] == true && b["trigger"] == "person"
		p.add("armor", "", "opens_on_the_publisher", Pass, got(ok, Pass, Fail), oneLine(v.Tail(), 300),
			map[string]any{"trigger": b["trigger"], "short": b["short"]}, t0)
	}
}

// ---- report-drop-blackout --------------------------------------------------

func opReportDropBlackout(rc *RunCtx) {
	const phase = "op:report-drop-blackout"
	if !ftPrecheck(rc, phase, "report-drop-blackout") {
		return
	}
	w, ok := ftSetup(rc, phase, "rb")
	if !ok {
		return
	}
	base, ok := w.sign("base", true)
	if !ok {
		return
	}
	relayIP := rc.Rec.PublicIP
	a := &autoOp{rc: rc, phase: phase}

	// (a) No route active: the person presses Connect while the relay is
	// blocked. The pass fails, nothing runs, no window: the report goes
	// direct through the front from the phone's own address.
	if pack, ok := w.personFile("direct", base); ok {
		if p := w.phone(a, "direct", pack); p != nil {
			t0 := time.Now()
			if w.onCheck(p, "on", t0) {
				if err := c0BlockWith(rc, relayIP, false); err != nil {
					w.add("direct.censor", Blocked, Fail, err.Error(), nil, t0)
				} else {
					reqBefore := len(GoogleRequests(rc.P.Run))
					x := p.press("connect", "auto", t0)
					if x != nil {
						p.add("connect", "", "pass_failed", Blocked, got(!x.connected, Blocked, Pass), x.triedText(), x.evidence(), t0)
					}
					s, sent := p.ftWaitSent("direct", 0, t0)
					p.add("direct", "", "delivered_with_no_route", Pass, got(sent, Pass, Fail),
						got(sent, "", fmt.Sprintf("after %s: sent=%d queued=%d last_try=%q", time.Since(t0).Round(time.Second), s.sent, s.queued, s.lastTry)), s.evidence(), t0)
					phone, other, words := ftDropUploads(rc.P.Run, reqBefore)
					p.add("direct", "", "from_the_phone_through_the_front", Pass, got(phone > 0 && other == 0, Pass, Fail),
						fmt.Sprintf("inbox uploads from the phone=%d, from elsewhere=%d; answers %v", phone, other, words), nil, t0)
					if opened, ok := w.pull("direct"); ok {
						o := ftFind(opened, "pass_failed")
						p.add("direct", "", "pass_failed_report_opened", Pass, got(o != nil, Pass, Fail), "", nil, t0)
					}
				}
				_ = c0Unblock(rc)
			}
			p.stop()
		}
	}

	// (b) Failed-but-running: connected, then the relay blocked and the
	// mirrors cut. The engine's fall-over pass fails (pass_failed), its
	// walk finds nothing, and the report leaves in the window's one slot.
	pack, ok := w.personFile("slot", base)
	if !ok {
		return
	}
	p := w.phone(a, "slot", pack)
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	if !w.onCheck(p, "on", t0) {
		return
	}
	x := p.press("connect", "auto", t0)
	if x == nil || !p.connectedOn("connect", x, t0) {
		return
	}
	if err := rc.ftCutMirrors(); err != nil {
		w.add("slot.censor.mirrors", Blocked, Fail, err.Error(), nil, t0)
		return
	}
	defer rc.unwatch(ftCutTable)
	t0 = time.Now()
	reqBefore := len(GoogleRequests(rc.P.Run))
	if err := c0BlockWith(rc, relayIP, false); err != nil {
		w.add("slot.censor.relay", Blocked, Fail, err.Error(), nil, t0)
		return
	}
	defer c0Unblock(rc)
	s, sent := p.ftWaitSent("slot", 0, t0)
	p.add("slot", "", "delivered_in_the_recovery_window", Pass, got(sent, Pass, Fail),
		got(sent, "", fmt.Sprintf("after %s: sent=%d queued=%d last_try=%q", time.Since(t0).Round(time.Second), s.sent, s.queued, s.lastTry)), s.evidence(), t0)
	phone, other, words := ftDropUploads(rc.P.Run, reqBefore)
	p.add("slot", "", "from_the_phone_through_the_front", Pass, got(phone > 0 && other == 0, Pass, Fail),
		fmt.Sprintf("inbox uploads from the phone=%d, from elsewhere=%d; answers %v", phone, other, words), nil, t0)
	// After the window: the walk found nothing, the route's instance is
	// back and failed, and the engine does not say connected.
	d, states, done := c0WaitFor(p, "slot-after", t0, func(diag, blk, rec map[string]any) bool {
		return rec["state"] != "idle" && rec["state"] != "looking" && blk["state"] == "failed"
	})
	if d != nil {
		diag, _ := d["diag"].(map[string]any)
		ok := done && diag["route_running"] == true && diag["route_check"] == "failed"
		p.add("slot-after", "", "failed_but_running_said_plainly", Pass, got(ok, Pass, Fail), "seen: "+strings.Join(states, " → "),
			map[string]any{"relay_recovery": c0Recovery(diag), "route_check": diag["route_check"]}, t0)
	}
	if opened, ok := w.pull("slot"); ok {
		o := ftFind(opened, "pass_failed")
		p.add("slot", "", "pass_failed_report_opened", Pass, got(o != nil, Pass, Fail), "", nil, t0)
	}
	// The relay back: reconnected, delivered through the tunnel, and the
	// reconnected bundle's upload ring holds the slot's attempt.
	_ = c0Unblock(rc)
	rc.unwatch(ftCutTable)
	t0 = time.Now()
	before := p.ftStatus("back", t0)
	_, _, _ = c0WaitFor(p, "back", t0, func(diag, blk, rec map[string]any) bool { return blk["state"] == "connected" })
	if st := p.ftStatus("back", t0); st.autoState != "connected" {
		if x := p.press("back", "auto", t0); x == nil || !p.connectedOn("back", x, t0) {
			return
		}
	}
	s, sent = p.ftWaitSent("back", before.sent, t0)
	p.add("back", "", "reconnected_report_delivered", Pass, got(sent, Pass, Fail), "", s.evidence(), t0)
	if opened, ok := w.pull("back"); ok {
		o := ftFind(opened, "reconnected")
		var ups []string
		slot := false
		if o != nil {
			ups = o.uploads()
			for _, u := range ups {
				slot = slot || u == "recovery/ok"
			}
		}
		p.add("back", "", "reconnected_shows_the_slot", Pass, got(o != nil && slot, Pass, Fail),
			fmt.Sprintf("reconnected report=%v uploads=%v", o != nil, ups), nil, t0)
	}
}

// ---- report-drop-guard -----------------------------------------------------

func opReportDropGuard(rc *RunCtx) {
	const phase = "op:report-drop-guard"
	if !ftPrecheck(rc, phase, "report-drop-guard") {
		return
	}
	w, ok := ftSetup(rc, phase, "rg")
	if !ok {
		return
	}
	// No mirror: a failed route has no walk and so no window.
	base, ok := w.sign("base", false)
	if !ok {
		return
	}
	pack, ok := w.personFile("r1", base)
	if !ok {
		return
	}
	a := &autoOp{rc: rc, phase: phase}
	p := w.phone(a, "guard", pack)
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	if !w.onCheck(p, "on", t0) {
		return
	}
	if err := rc.ftWatchGoogle(); err != nil {
		w.add("guard.watch", Pass, Fail, err.Error(), nil, t0)
		return
	}
	defer rc.unwatch(ftConnTable)
	x := p.press("connect", "auto", t0)
	if x == nil || !p.connectedOn("connect", x, t0) {
		return
	}

	// 1. Active and not carrying, no window: nothing leaves directly.
	t0 = time.Now()
	if err := c0BlockWith(rc, rc.Rec.PublicIP, false); err != nil {
		w.add("guard.censor", Blocked, Fail, err.Error(), nil, t0)
		return
	}
	_, states, failed := c0WaitFor(p, "not-carrying", t0, func(diag, blk, rec map[string]any) bool {
		return diag["route_check"] == "failed" && diag["route_running"] == true
	})
	p.add("not-carrying", "", "route_active_not_carrying", Pass, got(failed, Pass, Fail), "seen: "+strings.Join(states, " → "), nil, t0)
	dialsBefore := rc.dialCount(ftConnTable)
	reqBefore := len(GoogleRequests(rc.P.Run))
	_, _, _ = p.ftPersonReport("not-carrying", t0)
	time.Sleep(ftQuietWatch)
	s := p.ftStatus("not-carrying", t0)
	dials := rc.dialCount(ftConnTable) - dialsBefore
	phone, other, _ := ftDropUploads(rc.P.Run, reqBefore)
	quiet := dialsBefore >= 0 && dials == 0 && phone == 0 && other == 0
	p.add("not-carrying", "", "no_direct_dial_to_google", Pass, got(quiet && s.recoveryState == "idle", Pass, Fail),
		fmt.Sprintf("new connections from the phone to Google=%d, inbox uploads=%d/%d, relay_recovery=%q (a walk would open a window)", dials, phone, other, s.recoveryState),
		s.evidence(), t0)
	p.add("not-carrying", "", "attempt_skipped", Pass, got(s.lastTry == "skipped" && s.queued > 0, Pass, Fail),
		fmt.Sprintf("last_try=%q queued=%d", s.lastTry, s.queued), nil, t0)

	// Control: the relay back; the queued report goes through the
	// tunnel, still no direct dial.
	_ = c0Unblock(rc)
	t0 = time.Now()
	if st := p.ftStatus("control", t0); st.autoState != "connected" || st.routeCheck == "failed" {
		_, _, _ = c0WaitFor(p, "control", t0, func(diag, blk, rec map[string]any) bool {
			return blk["state"] == "connected" && diag["route_check"] == "ok"
		})
	}
	if st := p.ftStatus("control", t0); st.autoState != "connected" {
		if x := p.press("control", "auto", t0); x == nil || !p.connectedOn("control", x, t0) {
			return
		}
	}
	reqBefore = len(GoogleRequests(rc.P.Run))
	s2, sent := p.ftWaitSent("control", s.sent, t0)
	dials = rc.dialCount(ftConnTable) - dialsBefore
	phone, other, _ = ftDropUploads(rc.P.Run, reqBefore)
	p.add("control", "", "delivered_through_the_tunnel", Pass, got(sent && other > 0 && phone == 0 && dials == 0, Pass, Fail),
		fmt.Sprintf("sent=%v inbox uploads from the relay=%d from the phone=%d; direct connections to Google=%d", sent, other, phone, dials), s2.evidence(), t0)

	// 2. Lifeline-strict: nothing automatic, tunnel or direct.
	t0 = time.Now()
	p.disconnect("strict", x.family, t0)
	if ev := p.ask("strict", "ft-mode lifeline-strict", "ft-mode", 20*time.Second, t0); ev == nil || ev["error"] != "" {
		w.add("strict.mode", Pass, Fail, fmt.Sprint(ev), nil, t0)
		return
	}
	dialsBefore = rc.dialCount(ftConnTable)
	reqBefore = len(GoogleRequests(rc.P.Run))
	before := p.ftStatus("strict", t0)
	n := p.ftEvent("strict", ftProcessStart, t0)
	_ = p.ftEvent("strict", ftNetValidated, t0)
	_ = p.ask("strict", "net wifi - 1 0", "net", 20*time.Second, t0)
	time.Sleep(ftQuietWatch)
	s = p.ftStatus("strict", t0)
	dials = rc.dialCount(ftConnTable) - dialsBefore
	phone, other, _ = ftDropUploads(rc.P.Run, reqBefore)
	p.add("strict", "", "nothing_leaves", Pass, got(n == 0 && s.queued > before.queued && dials == 0 && phone == 0 && other == 0 && s.sent == before.sent, Pass, Fail),
		fmt.Sprintf("event rc=%d queued %d→%d sent %d→%d; direct connections to Google=%d, inbox uploads=%d/%d", n, before.queued, s.queued, before.sent, s.sent, dials, phone, other),
		s.evidence(), t0)

	// Control: back to normal; with no route and no window the report
	// goes direct, and the same watch sees it.
	t0 = time.Now()
	if ev := p.ask("strict-control", "ft-mode normal", "ft-mode", 20*time.Second, t0); ev == nil || ev["error"] != "" {
		w.add("strict-control.mode", Pass, Fail, fmt.Sprint(ev), nil, t0)
		return
	}
	// The phone's network comes back: not validated, then validated. The
	// engine's facts turn validated, and the uploader wakes 30 s later
	// (§5.1). (The same "validated" again is no change and wakes
	// nothing: the strict phase above already said it, so the facts
	// must go through "not validated" first, as a real network does.)
	_ = p.ask("strict-control", "net wifi - 0 0", "net", 20*time.Second, t0)
	_ = p.ftEvent("strict-control", ftNetValidated, t0)
	_ = p.ask("strict-control", "net wifi - 1 0", "net", 20*time.Second, t0)
	s2, sent = p.ftWaitSent("strict-control", s.sent, t0)
	dials = rc.dialCount(ftConnTable) - dialsBefore
	phone, _, _ = ftDropUploads(rc.P.Run, reqBefore)
	p.add("strict-control", "", "direct_when_allowed", Pass, got(sent && dials > 0 && phone > 0, Pass, Fail),
		fmt.Sprintf("sent=%v direct connections to Google=%d, inbox uploads from the phone=%d", sent, dials, phone), s2.evidence(), t0)
}
