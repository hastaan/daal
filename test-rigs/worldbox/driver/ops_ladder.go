package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"daal/bundle-go/bundle"
	"daal/bundle-go/fullnote"
)

func init() { Ops["ladder"] = opLadder }

// opLadder is the update ladder end to end (specs/update-ladder-v2.md
// §6, the wave 1 gate): a relay with NO update mirror, the real helper
// writing a sealed note to GitHub, and a lab phone that finds the note,
// checks it, applies it and connects at the relay's new address with
// the credentials it already holds.
//
// What is real: bind-and-sign, users-pack-sbpx and users-unpack-sbpx
// (the person's file, with the update secret and the carriers member in
// it, as the app makes it), sign-freshness (the notes-only document),
// note-gittag publish (the sealed note, through GitHub's API), assign-fip
// (rung L3), the engine's ladder reader through engine_relaypack_refresh.
// What stands in: GitHub and its readers (fakegithub.go; the API is the
// publisher side's own fake), Google's front for door 3 (fakegfe.go),
// and the app's container, which the rig builds the way addon_notes.rs
// container() does (§6.8, lane 1E: any member order, any slot).
//
// The change the note carries is an address move on the same server
// (L3), never a rebuild: a rebuilt server knows none of the people, so a
// note cannot bring a phone back from one (§6.1 "What a note cannot
// carry").
//
// Phones, each a fresh state directory (a fresh phone is also the
// FIRST-READ case of §6.8 b2):
//
//	same-pack     a note that names the pack the phone holds: no change
//	scope         (a note exists now) connected by the button; while a
//	              route is up neither the update button nor the
//	              backup-routes check sends anything (no request reaches
//	              any reader); then "connect with this file"
//	              (engine_set_auto_scope) keeps the connect to the named
//	              route, and the next connect is not scoped (RIG-SCOPE)
//	audience      a note sealed for another audience: nothing new
//	week          a note sealed for a week the phone does not read
//	              (e − 2): nothing new
//	name-control  the rig's own seal with the right slot: verified, no
//	              change (so the name refusal is for the name)
//	name          a note that opens but names another slot (the rig
//	              seals it; the real writer cannot make one): nothing new
//	lost          connected before the move; the old address is
//	              null-routed under it and the engine's own walk must
//	              apply the note and connect again
//	button        after the move: the person's update button
//	moved         after the move: the backup-routes check finds the note,
//	              applies it; the phone connects at the new address with
//	              the old address blocked
//	pack-mismatch after the move: the real document with the before-move
//	no-pack       pack beside it, or none: nothing new (§6.1 P2)
//
// The no-change, audience, week and name phones use the backup-routes
// check (the drill), which asks every class: their walks carry the
// order and connection-budget checks.
const (
	ladderPhase = "op:ladder"
	ladderTable = "wb_op_ladder"
	ladderRepo  = "family-notes"
	// ladderAsk bounds one refresh or drill: the ladder's own 120 s,
	// a pack download and a loaded machine.
	ladderAsk = 200 * time.Second
)

type ladderOp struct {
	phase string
	rc    *RunCtx
	// carriers: the person's file's carriers member (update_carriers).
	carriers map[string]any
	a        *autoOp
	hosts    string
	u        [bundle.UpdateSecretLen]byte
	// tagSeq: the last note tag's sequence; docSeq: the last document's.
	tagSeq, docSeq uint64
	pubHex         string
	held           string // the person's file from before the move
	oldID, oldSHA  string
	oldBase        string // the signed pack the person's file was made from
	sameCont       string // the no-change container (names oldBase)
}

func opLadder(rc *RunCtx) {
	if caps, _, _, _ := rc.Health(); !contains(caps, "bind-address") {
		rc.R.Add("", ladderPhase, "address_move", Skipped, Skipped,
			"this relay's daal-relay-mgmt does not advertise bind-address, so the relay cannot be moved to a new address (run with --mgmt=tree)", nil, time.Now())
		return
	}
	a := &autoOp{rc: rc, phase: ladderPhase}
	if a.scenarioBlocks() {
		rc.R.Add("", ladderPhase, "ladder", Skipped, Skipped, "the scenario already blocks a family; this op needs a world where the phone can connect first", nil, time.Now())
		return
	}
	l := &ladderOp{phase: ladderPhase, rc: rc, a: a,
		carriers: map[string]any{"v": 1, "gittag": map[string]any{"owner": GitHubLogin, "repo": ladderRepo}}}
	defer rc.unwatch(ladderConnTable)
	if !l.world() || !l.personFile() {
		return
	}
	if !l.noteSamePack() {
		return
	}
	// After the first note: while a route is up there is a note a walk
	// could find, so "nothing while connected" is not true by default.
	l.scopePhone()
	l.refusals()
	l.move()
}

// world brings up GitHub and Google (door 3 of the ladder reads the Go
// proxy through Google's front) and the phone's view of them.
func (l *ladderOp) world() bool {
	rc := l.rc
	t0 := time.Now()
	err := firstErr(rc.BringUpGoogle(), rc.BringUpGitHub())
	var hosts string
	if err == nil {
		hosts, err = rc.phoneHostsWithGitHub()
	}
	if err == nil {
		err = l.watchConns()
	}
	l.hosts = hosts
	pubRaw, _ := os.ReadFile(rc.Pub.Path("publisher.pub"))
	l.pubHex = hex.EncodeToString(pubRaw)
	_, _ = rand.Read(l.u[:])
	l.docSeq = uint64(time.Now().Unix())
	return rc.R.Add("", l.phase, "world.github_up", Pass, got(err == nil, Pass, Fail), errStr(err),
		map[string]any{"addresses": GitHubNet}, t0)
}

// personFile is what the app hands a person: the signed pack, no mirror
// in it, made into that person's file with the update secret u (people)
// and the carriers member naming the GitHub repository, sealed to the
// person's phone (users-pack-sbpx) and opened on it (users-unpack-sbpx,
// the shell's half of an import).
func (l *ladderOp) personFile() bool {
	rc := l.rc
	t0 := time.Now()
	l.oldBase = "ladder-base-before.sbp"
	signed, ok := l.sign(l.oldBase, "before")
	if !ok {
		return false
	}
	l.oldID, l.oldSHA = signed["relay_pack_id"].(string), signed["sbp_sha256"].(string)
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		rc.R.Add("", l.phase, "person_file", Pass, Fail, err.Error(), nil, t0)
		return false
	}
	creds, err := l.personCreds()
	if err != nil {
		rc.R.Add("", l.phase, "person_file", Pass, Fail, err.Error(), nil, t0)
		return false
	}
	defer os.Remove(creds)
	rec, _ := rc.Pub.Record()
	args := []string{"users-pack-sbpx", "--in", rc.Pub.Path(l.oldBase), "--recipient-pub-hex", hex.EncodeToString(priv.PublicKey().Bytes()),
		"--out", rc.Pub.Path("ladder-r1.sbpx"), "--creds-file", creds, "--server", rec.PublicIP}
	if rec.CoverSNI != "" {
		args = append(args, "--cover-sni", rec.CoverSNI)
	}
	v := rc.Pub.Deploy(rc.Ctx, args...)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	if !rc.R.Add("", l.phase, "verb.users-pack-sbpx", Pass, got(v.OK() && ans["update_secret"] == true && ans["update_carriers"] == true, Pass, Fail),
		v.Tail(), map[string]any{"update_secret": ans["update_secret"], "update_carriers": ans["update_carriers"]}, t0) {
		return false
	}
	t0 = time.Now()
	v = rc.Pub.deployStdin(rc.Ctx, []byte(hex.EncodeToString(priv.Bytes())+"\n"), "users-unpack-sbpx",
		"--in", rc.Pub.Path("ladder-r1.sbpx"), "--out", rc.Pub.Path("ladder-r1.sbp"))
	l.held = rc.Pub.Path("ladder-r1.sbp")
	return rc.R.Add("", l.phase, "verb.users-unpack-sbpx", Pass, got(v.OK(), Pass, Fail), v.Tail(), nil, t0)
}

// personCreds is r1's credentials with the app's three members added:
// the update secret, its audience, and where the notes are. A 0600 file
// the caller deletes, as the app does.
func (l *ladderOp) personCreds() (string, error) {
	rc := l.rc
	raw, err := os.ReadFile(rc.Pub.Path("creds-r1.json"))
	if err != nil {
		return "", err
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	c["update_secret"] = base64.StdEncoding.EncodeToString(l.u[:])
	c["update_audience"] = bundle.AudiencePeople
	c["update_carriers"] = l.carriers
	body, _ := json.Marshal(c)
	path := rc.Pub.Path("creds-r1-ladder.json")
	return path, os.WriteFile(path, body, 0o600)
}

// sign is bind-and-sign with NO mirror: the relay this op is about.
func (l *ladderOp) sign(out, label string) (map[string]any, bool) {
	rc := l.rc
	if rc.Pub.identityFile != "" {
		rc.askRelay(l.phase, "before-sign."+label)
	}
	t0 := time.Now()
	v := rc.Pub.BindAndSign(rc.Ctx, out)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	id, _ := ans["relay_pack_id"].(string)
	sha, _ := ans["sbp_sha256"].(string)
	n, _ := ans["freshness_mirrors"].(float64)
	ok := rc.R.Add("", l.phase, "verb.bind-and-sign."+label, Pass, got(v.OK() && id != "" && sha != "" && n == 0, Pass, Fail), v.Tail(),
		map[string]any{"relay_pack_id": id, "freshness_mirrors": n}, t0)
	return ans, ok
}

// note signs a notes-only document for pack (sign-freshness, as the app
// calls it: 360 hours, no address, no mirror), builds the container the
// app builds, and writes it with note-gittag publish. secret and now
// change the audience and the week (zero: the person's u, the clock).
func (l *ladderOp) note(label, pack, packID, sha string, supersedes []string, secret *[bundle.UpdateSecretLen]byte, now time.Time) (string, bool) {
	rc := l.rc
	t0 := time.Now()
	doc := rc.Pub.Path("ladder-doc-" + label + ".json")
	min := l.docSeq
	l.docSeq++
	args := []string{"sign-freshness", "--relay-pack-id", packID, "--current-bundle-sha256", sha,
		"--publisher-pub-hex", l.pubHex, "--root-priv-file", rc.Pub.Path("publisher.priv"),
		"--pack-file", rc.Pub.Path(pack), "--out-file", doc,
		"--sequence", fmt.Sprint(l.docSeq), "--min-sequence", fmt.Sprint(min)}
	for _, s := range supersedes {
		args = append(args, "--supersedes", s)
	}
	args = append(args, "--ttl-hours", "360", "--now-unix", fmt.Sprint(time.Now().Unix()))
	v := rc.Pub.Deploy(rc.Ctx, args...)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	if !rc.R.Add("", l.phase, "verb.sign-freshness."+label, Pass,
		got(v.OK() && ans["ok"] == true && ans["notes_only"] == true && ans["pack_inline"] == true, Pass, Fail), v.Tail(),
		map[string]any{"notes_only": ans["notes_only"], "pack_inline": ans["pack_inline"], "doc_bytes": ans["doc_bytes"],
			"pack_bytes": ans["pack_bytes"], "pack_max": ans["pack_max"], "sequence": ans["sequence"]}, t0) {
		return "", false
	}
	cont, err := l.container(label, doc, pack)
	if err != nil {
		rc.R.Add("", l.phase, "container."+label, Pass, Fail, err.Error(), nil, t0)
		return "", false
	}
	return cont, l.publish(label, cont, secret, now)
}

// container is the app's container (addon_notes.rs container()): the
// note document and the pack, members in alphabetical order, the app's
// placeholder slot. The writer sets the slot.
func (l *ladderOp) container(label, doc, pack string) (string, error) {
	d, err := os.ReadFile(doc)
	if err != nil {
		return "", err
	}
	p, err := os.ReadFile(l.rc.Pub.Path(pack))
	if err != nil {
		return "", err
	}
	body := `{"freshness":"` + base64.StdEncoding.EncodeToString(d) + `","kind":"daal-refresh-v2","pack":"` +
		base64.StdEncoding.EncodeToString(p) + `","slot":"aaaaaaaaaaaaaaaa"}`
	path := l.rc.Pub.Path("ladder-container-" + label + ".json")
	return path, os.WriteFile(path, []byte(body), 0o600)
}

// publish runs note-gittag publish with the container (a reveal). The
// creds file is 0600 and deleted after the call, as the app does it.
func (l *ladderOp) publish(label, container string, secret *[bundle.UpdateSecretLen]byte, now time.Time) bool {
	rc := l.rc
	t0 := time.Now()
	u := l.u
	if secret != nil {
		u = *secret
	}
	l.tagSeq++
	c := map[string]any{"token": rc.githubToken(), "owner": GitHubLogin, "repo": ladderRepo,
		"update_secret": base64.StdEncoding.EncodeToString(u[:]), "update_audience": bundle.AudiencePeople,
		"container_path": container, "seq": l.tagSeq}
	if !now.IsZero() {
		c["now"] = now.UTC().Format(time.RFC3339)
	}
	body, _ := json.Marshal(c)
	creds := rc.Pub.Path("note-gittag-creds.json")
	if err := os.WriteFile(creds, body, 0o600); err != nil {
		rc.R.Add("", l.phase, "verb.note-gittag."+label, Pass, Fail, err.Error(), nil, t0)
		return false
	}
	v := rc.Pub.Deploy(rc.Ctx, "note-gittag", "publish", "--creds-file", creds)
	_ = os.Remove(creds)
	var ans map[string]any
	_ = json.Unmarshal([]byte(v.Stdout), &ans)
	return rc.R.Add("", l.phase, "verb.note-gittag."+label, Pass,
		got(v.OK() && ans["ok"] == true && ans["full"] == "reveal", Pass, Fail), v.Tail(),
		map[string]any{"full": ans["full"], "micro": ans["micro"], "epoch": ans["epoch"], "seq": ans["seq"],
			"full_bucket": ans["full_bucket"], "created_repo": ans["created_repo"]}, t0)
}

// plant writes, as the rig and not the writer, a note sealed for the
// person's u at this week with the container cont, whose slot is set to
// the note name of `back` weeks ago (0: the right slot). The writer
// always sets the right slot (gittag.SlotContainer) and checks the pack
// (pack_mismatch), so only a forger makes a wrong one. The plant is the
// newest tag until the plant file is removed.
func (l *ladderOp) plant(label string, cont map[string]string, back uint64) bool {
	rc := l.rc
	t0 := time.Now()
	fail := func(err error) bool {
		return rc.R.Add("", l.phase, "plant."+label, Pass, Fail, err.Error(), nil, t0)
	}
	e := bundle.NoteEpochAt(bundle.NoteCarrierGitTag, time.Now())
	slot, err := bundle.NoteName(l.u, bundle.NoteCarrierGitTag, e-back)
	if err != nil {
		return fail(err)
	}
	cont["slot"] = slot
	body, _ := json.Marshal(cont)
	sealed, err := fullnote.Seal(l.u, bundle.NoteCarrierGitTag, e, body, rand.Reader)
	if err != nil {
		return fail(err)
	}
	var micro [bundle.MicroNoteLen]byte
	_, _ = rand.Read(micro[:])
	l.tagSeq++
	plants := []gitPlant{{Owner: GitHubLogin, Repo: ladderRepo, Tag: bundle.GitNoteTag(l.tagSeq, micro), N: bundle.EncodeFullNoteText(sealed)}}
	b, _ := json.Marshal(plants)
	if err := os.WriteFile(rc.P.Run+"/"+githubPlantFile, b, 0o644); err != nil {
		return fail(err)
	}
	return rc.R.Add("", l.phase, "plant."+label, Pass, Pass, "", map[string]any{"epoch": e, "seq": l.tagSeq, "slot_weeks_back": back}, t0)
}

// containerOf reads a container the writer was given, as members.
func containerOf(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cont map[string]string
	return cont, json.Unmarshal(raw, &cont)
}

// plantSamePack plants the no-change container with the slot `back`
// weeks ago. With back 0 it is the control for the wrong-name case: the
// same rig-sealed note, right slot, must verify.
func (l *ladderOp) plantSamePack(label string, back uint64) bool {
	cont, err := containerOf(l.sameCont)
	if err != nil {
		return l.rc.R.Add("", l.phase, "plant."+label, Pass, Fail, err.Error(), nil, time.Now())
	}
	return l.plant(label, cont, back)
}

// ---- the phones -------------------------------------------------------

func (l *ladderOp) phone(label string) *autoPhone {
	saved := l.rc.Pack
	l.rc.Pack = l.held
	defer func() { l.rc.Pack = saved }()
	return l.a.start("ladder-"+label, ClientOpts{Hosts: l.hosts, CAFile: l.rc.P.CA(), EngineLog: true})
}

// refreshAnswer is the phone's account of one engine_relaypack_refresh.
type refreshAnswer struct {
	ev      map[string]any
	ans     map[string]any
	outcome string
	pack    map[string]any // packs[0]
	drill   map[string]any
	from    time.Time
	to      time.Time
	routes  string // the route list afterwards, as text
	// conns, googleConns: new flows from the phone the censor counted
	// during the walk, to GitHub's and Google's addresses (-1: unread).
	conns, googleConns int
}

func (x *refreshAnswer) ladderWord(class string) string {
	m, _ := x.pack["ladder"].(map[string]any)
	s, _ := m[class].(string)
	return s
}

func (x *refreshAnswer) drillWord(class string) (string, string) {
	m, _ := x.drill[class].(map[string]any)
	r, _ := m["result"].(string)
	why, _ := m["reason"].(string)
	return r, why
}

// refresh sends `refresh <arg>` and parses the answer.
func (l *ladderOp) refresh(p *autoPhone, step, arg string, t0 time.Time) *refreshAnswer {
	gh0, g0 := l.connCounts()
	x := &refreshAnswer{from: time.Now()}
	ev := p.ask(step, "refresh "+arg, "refresh", ladderAsk, t0)
	x.to = time.Now()
	x.conns, x.googleConns = -1, -1
	if gh1, g1 := l.connCounts(); gh0 >= 0 && g0 >= 0 && gh1 >= 0 && g1 >= 0 {
		x.conns, x.googleConns = gh1-gh0+g1-g0, g1-g0
	}
	if ev == nil {
		return nil
	}
	x.ev = ev
	x.ans, _ = ev["answer"].(map[string]any)
	if x.ans == nil {
		p.add(step, "", "answered", Pass, Fail, fmt.Sprintf("engine_relaypack_refresh gave no answer: %v", ev["error"]), nil, t0)
		return nil
	}
	x.outcome, _ = x.ans["outcome"].(string)
	if ps, _ := x.ans["packs"].([]any); len(ps) > 0 {
		x.pack, _ = ps[0].(map[string]any)
	}
	if x.pack == nil {
		x.pack = map[string]any{}
	}
	x.drill, _ = x.ans["drill"].(map[string]any)
	x.routes = routeIDs(ev["routes"])
	return x
}

// routeIDs is the phone's route list as its sorted route ids. The list
// carries health and cooldown fields that move on their own; the ids
// are what a pack change would change.
func routeIDs(v any) string {
	doc, _ := v.(map[string]any)
	rows, _ := doc["routes"].([]any)
	var ids []string
	for _, r := range rows {
		m, _ := r.(map[string]any)
		id, _ := m["route_id"].(string)
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

func (x *refreshAnswer) evidence() map[string]any {
	return map[string]any{"outcome": x.outcome, "pack_outcome": x.pack["outcome"], "applied": x.pack["applied"],
		"via_ladder": x.pack["via_ladder"], "ladder": x.pack["ladder"], "drill": x.drill, "ms": x.ev["ms"]}
}

func drillArg(routeID string) string {
	b, _ := json.Marshal(map[string]any{"drill": true, "route_id": routeID})
	return string(b)
}

// ladderRead is one request of a walk at a reader, in time order.
type ladderRead struct {
	ts    time.Time
	class string // the engine's class: github, google, jsdelivr, goproxy
	from  string // address:port, one TCP connection
	host  string
	part  string
}

// reads is every reader request from addr ("" = anybody) in [from, to],
// across GitHub's stand-in and Google's front, in time order.
func (l *ladderOp) reads(addr string, from, to time.Time) []ladderRead {
	var out []ladderRead
	keep := func(ts, f string) (time.Time, bool) {
		t, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil || t.Before(from) || t.After(to) {
			return t, false
		}
		h, _, _ := net.SplitHostPort(f)
		return t, addr == "" || h == addr
	}
	for _, q := range GitHubRequests(l.rc.P.Run) {
		if q.Part == "api" {
			continue
		}
		t, ok := keep(q.TS, q.From)
		if !ok {
			continue
		}
		class := "other"
		switch q.Host {
		case "github.com", "raw.githubusercontent.com":
			class = "github"
		case "data.jsdelivr.com", "cdn.jsdelivr.net", "fastly.jsdelivr.net", "gcore.jsdelivr.net":
			class = "jsdelivr"
		case "proxy.golang.org", "goproxy.cn", "goproxy.io":
			class = "goproxy"
		}
		out = append(out, ladderRead{ts: t, class: class, from: q.From, host: q.Host, part: q.Part})
	}
	for _, q := range GoogleRequests(l.rc.P.Run) {
		t, ok := keep(q.TS, q.From)
		if !ok {
			continue
		}
		out = append(out, ladderRead{ts: t, class: "google", from: q.From, host: q.Host, part: q.Part})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ts.Before(out[j].ts) })
	return out
}

// walkShape is the classes in the order they were first asked, whether
// each class's requests were one unbroken stretch, and the connections.
func walkShape(rs []ladderRead) (order []string, contiguous bool, total, google int) {
	contiguous = true
	seen := map[string]bool{}
	var froms, gfroms []string
	for i, r := range rs {
		if i == 0 || rs[i-1].class != r.class {
			if seen[r.class] {
				contiguous = false
			}
			seen[r.class] = true
			order = append(order, r.class)
		}
		froms = append(froms, r.from)
		if r.class == "google" {
			gfroms = append(gfroms, r.from)
		}
	}
	return order, contiguous, conns(froms), conns(gfroms)
}

func readsText(rs []ladderRead) string {
	var parts []string
	for _, r := range rs {
		parts = append(parts, r.class+":"+r.part)
	}
	return strings.Join(parts, " ")
}

// walkChecks holds one walk to the ladder's order (rung 1, then 2, then
// one reader of rung 4) and its budget (8 connections, 2 to Google).
func (l *ladderOp) walkChecks(p *autoPhone, step string, x *refreshAnswer, t0 time.Time) {
	rs := l.reads(ClientIP, x.from, x.to)
	order, contiguous, total, google := walkShape(rs)
	want := []string{"github", "google"}
	okOrder := contiguous && len(order) == 3 && order[0] == want[0] && order[1] == want[1] &&
		(order[2] == "jsdelivr" || order[2] == "goproxy")
	p.add(step, "", "walk_order", Pass, got(okOrder, Pass, Fail),
		got(okOrder, "", "the walk asked, in order: "+strings.Join(order, " → ")+"; want github → google → one reader of rung 4 (jsdelivr or goproxy), each class once"),
		map[string]any{"order": order, "requests": readsText(rs)}, t0)
	// The budget is about connections a censor sees, so it is counted at
	// the censor (new flows), which also sees a connection that carried
	// no request: a failed handshake, a raced dial. The fakes' own count
	// (one per address:port that carried a request) stays as evidence.
	n, ng := x.conns, x.googleConns
	okBudget := n > 0 && n <= 8 && ng <= 2 && ng >= 0
	why := fmt.Sprintf("the censor counted %d new connections (at most 8), %d to Google's front (at most 2); the fakes saw requests on %d and %d", n, ng, total, google)
	if n < 0 {
		why = "the censor's connection counters could not be read"
	}
	p.add(step, "", "connection_budget", Pass, got(okBudget, Pass, Fail), got(okBudget, "", why),
		map[string]any{"connections": n, "google_connections": ng, "request_connections": total, "request_google_connections": google}, t0)
}

// ladderConnTable counts the phone's new flows to the readers at the
// censor: one counter for GitHub's addresses (GitHub, jsDelivr and the
// Go proxies are all served there), one for Google's front.
const ladderConnTable = "wb_ladder_conns"

func (l *ladderOp) watchConns() error {
	t := ladderConnTable
	rule := fmt.Sprintf("add table inet %[1]s; delete table inet %[1]s; add table inet %[1]s; "+
		"add counter inet %[1]s github; add counter inet %[1]s google; "+
		"add chain inet %[1]s f { type filter hook forward priority -20; }; "+
		"add rule inet %[1]s f ip saddr %[2]s ip daddr %[3]s ct state new counter name github; "+
		"add rule inet %[1]s f ip saddr %[2]s ip daddr %[4]s ct state new counter name google",
		t, ClientIP, GitHubNet, GoogleNet)
	_, err := sh(l.rc.Ctx, inNS(NSCensor, "nft", rule)...)
	return err
}

// connCounts reads both counters (-1 when one cannot be read).
func (l *ladderOp) connCounts() (github, google int) {
	read := func(name string) int {
		out, err := sh(l.rc.Ctx, inNS(NSCensor, "nft", "list", "counter", "inet", ladderConnTable, name)...)
		if err != nil {
			return -1
		}
		if m := nftPackets.FindStringSubmatch(out); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		return -1
	}
	return read("github"), read("google")
}

// nothingNew is a walk that must find nothing: no pack applied, the
// routes as they were, and GitHub's class answered with nothing new.
func (l *ladderOp) nothingNew(p *autoPhone, step string, x *refreshAnswer, routesBefore string, t0 time.Time) {
	gh, why := x.drillWord("github")
	ok := x.outcome != "updated" && x.pack["applied"] != true && gh == "nothing_new"
	p.add(step, "", "refused", Refused, got(ok, Refused, got(x.outcome == "updated", Pass, Fail)),
		got(ok, "", fmt.Sprintf("outcome=%s applied=%v github=%s(%s): want no update and github nothing_new", x.outcome, x.pack["applied"], gh, why)),
		x.evidence(), t0)
	p.add(step, "", "routes_unchanged", Pass, got(x.routes == routesBefore, Pass, Fail), "", nil, t0)
}

// verifiedNoChange is a walk whose note verifies and says nothing new:
// GitHub's class verified, no pack applied, the routes as they were.
func (l *ladderOp) verifiedNoChange(p *autoPhone, step string, x *refreshAnswer, routesBefore string, t0 time.Time) {
	gh, why := x.drillWord("github")
	ok := x.outcome == "unchanged" && x.pack["applied"] != true && gh == "verified"
	p.add(step, "", "verified_no_change", Pass, got(ok, Pass, Fail),
		got(ok, "", fmt.Sprintf("outcome=%s applied=%v github=%s(%s): want unchanged and github verified", x.outcome, x.pack["applied"], gh, why)),
		x.evidence(), t0)
	p.add(step, "", "routes_unchanged", Pass, got(x.routes == routesBefore, Pass, Fail), "", nil, t0)
}

// routesNow is the phone's route list as text.
func (l *ladderOp) routesNow(p *autoPhone, step string, t0 time.Time) string {
	ev := p.ask(step, "listing", "listing", 20*time.Second, t0)
	if ev == nil {
		return ""
	}
	return routeIDs(ev["routes"])
}

// scopePhone: nothing of the walk while a route is up, and the scoped
// automatic connect (RIG-SCOPE).
func (l *ladderOp) scopePhone() {
	rc := l.rc
	p := l.phone("scope")
	if p == nil {
		return
	}
	defer p.stop()
	t0 := time.Now()
	x := p.press("connect", "auto", t0)
	if x == nil || !p.connectedOn("connect", x, t0) {
		return
	}
	first := x.routeID

	// While connected: the button and the check. The phone sees every
	// reader (its hosts file), so a walk that went out would be seen.
	from := time.Now()
	b := l.refresh(p, "while-connected", l.oldID, t0)
	d := l.refresh(p, "while-connected", drillArg(first), t0)
	to := time.Now()
	if b != nil && d != nil {
		rs := l.reads("", from, to)
		p.add("while-connected", "", "no_reader_asked", Pass, got(len(rs) == 0, Pass, Fail),
			got(len(rs) == 0, "", "a walk went out while a route was up: "+readsText(rs)),
			map[string]any{"button": b.evidence(), "check": d.evidence()}, t0)
		var notSkipped []string
		for class := range d.drill {
			if r, why := d.drillWord(class); r != "skipped" || why != "route_up" {
				notSkipped = append(notSkipped, class+"="+r+"/"+why)
			}
		}
		okD := d.outcome == "tunnel_required" && len(d.drill) > 0 && len(notSkipped) == 0
		p.add("while-connected", "", "check_says_route_up", Pass, got(okD, Pass, Fail),
			got(okD, "", fmt.Sprintf("outcome=%s; classes not skipped as route_up: %s", d.outcome, strings.Join(notSkipped, ", "))), d.evidence(), t0)
		// The button, pressed while a route is up, must stop AT the
		// route-up guard and say so (tunnel_required), and apply
		// nothing. An unknown_pack answer (FINDINGS LAD-F1, fixed) would
		// mean it stopped before the guard: that is red now, not
		// skipped (RIG-WHILE-CONNECTED, design 7.12).
		okB := b.outcome == "tunnel_required" && b.pack["applied"] != true
		p.add("while-connected", "", "button_applies_nothing", Pass, got(okB, Pass, Fail),
			got(okB, "", fmt.Sprintf("the button answered %s (want tunnel_required, nothing applied)", b.outcome)), b.evidence(), t0)
	}
	p.disconnect("disconnect", x.family, t0)

	// Connect with this file: the scope names one route that is not the
	// one an unscoped connect took.
	var target autoRoute
	for _, r := range p.candidates() {
		if r.ID != first {
			target = r
			break
		}
	}
	if target.ID == "" {
		p.add("scope", "", "connects_in_scope", Pass, Skipped, "the file has one route that may be tried; a scope cannot be told from no scope", nil, t0)
		return
	}
	if ev := p.ask("scope", `scope ["no-such-route"]`, "scope", 20*time.Second, t0); ev != nil {
		n, _ := ev["known"].(float64)
		p.add("scope", "", "unknown_route_is_not_known", Pass, got(n == 0 && ev["error"] == "", Pass, Fail), fmt.Sprintf("known=%v error=%v", n, ev["error"]), nil, t0)
	}
	ev := p.ask("scope", `scope ["`+target.ID+`"]`, "scope", 20*time.Second, t0)
	if ev == nil {
		return
	}
	n, _ := ev["known"].(float64)
	p.add("scope", "", "armed", Pass, got(n == 1 && ev["error"] == "", Pass, Fail), fmt.Sprintf("known=%v error=%v", n, ev["error"]), nil, t0)
	x = p.press("scoped", "auto", t0)
	if x == nil {
		return
	}
	blk := autoBlock(diagOf(x.ev))
	var outside []string
	for _, t := range x.all {
		if id, _ := t["route_id"].(string); id != target.ID && t["result"] != "refused" {
			outside = append(outside, id)
		}
	}
	okScope := x.connected && x.routeID == target.ID && len(outside) == 0 && blk["scoped"] == true
	p.add("scoped", target.Family, "connects_in_scope", Pass, got(okScope, Pass, Fail),
		got(okScope, "", fmt.Sprintf("connected=%v on %s (want %s); tried outside the scope: %v; auto.scoped=%v", x.connected, x.routeID, target.ID, outside, blk["scoped"])),
		x.evidence(), t0)
	if x.connected {
		p.connectedOn("scoped", x, t0)
	}
	p.disconnect("scoped-disconnect", x.family, t0)
	x = p.press("unscoped", "auto", t0)
	if x == nil {
		return
	}
	blk = autoBlock(diagOf(x.ev))
	p.add("unscoped", x.family, "scope_not_inherited", Pass, got(x.connected && blk["scoped"] == false, Pass, Fail),
		fmt.Sprintf("connected=%v auto.scoped=%v", x.connected, blk["scoped"]), x.evidence(), t0)
	_ = rc
}

// noteSamePack: the note names the pack the phone holds. A fresh phone
// (it has never applied a pack) applies it and must say: no change.
func (l *ladderOp) noteSamePack() bool {
	cont, ok := l.note("same-pack", l.oldBase, l.oldID, l.oldSHA, nil, nil, time.Time{})
	if !ok {
		return false
	}
	l.sameCont = cont
	p := l.phone("same-pack")
	if p == nil {
		return false
	}
	defer p.stop()
	t0 := time.Now()
	before := l.routesNow(p, "check", t0)
	x := l.refresh(p, "check", drillArg(firstRoute(p)), t0)
	if x == nil {
		return true
	}
	ok = x.outcome == "unchanged" && x.pack["applied"] != true
	p.add("check", "", "no_change", Pass, got(ok, Pass, got(x.outcome == "updated", Fail, Blocked)),
		got(ok, "", fmt.Sprintf("outcome=%s applied=%v: a note naming the pack this phone holds must read as no change", x.outcome, x.pack["applied"])),
		x.evidence(), t0)
	p.add("check", "", "routes_unchanged", Pass, got(x.routes == before, Pass, Fail), "", nil, t0)
	l.walkChecks(p, "check", x, t0)
	return true
}

func firstRoute(p *autoPhone) string {
	if len(p.routes) == 0 {
		return ""
	}
	return p.routes[0].ID
}

// refusals: three notes the phone must not take, each the newest tag
// when its phone looks.
func (l *ladderOp) refusals() {
	var other [bundle.UpdateSecretLen]byte
	_, _ = rand.Read(other[:])
	cases := []struct {
		label string
		write func() bool
	}{
		{"audience", func() bool { return l.publish("audience", l.sameCont, &other, time.Time{}) }},
		// Two weeks back: the reader tries this week and last week only.
		{"week", func() bool { return l.publish("week", l.sameCont, nil, time.Now().Add(-15*24*time.Hour)) }},
		// The control first: the rig's own seal with the right slot is
		// read and verified, so the wrong-name refusal below is for the
		// name and not for a malformed plant.
		{"name-control", func() bool { return l.plantSamePack("name-control", 0) }},
		{"name", func() bool { return l.plantSamePack("wrong_name", 1) }},
	}
	for _, c := range cases {
		if !c.write() {
			continue
		}
		p := l.phone(c.label)
		if p == nil {
			continue
		}
		t0 := time.Now()
		before := l.routesNow(p, "check", t0)
		if x := l.refresh(p, "check", drillArg(firstRoute(p)), t0); x != nil {
			if c.label == "name-control" {
				l.verifiedNoChange(p, "check", x, before, t0)
			} else {
				l.nothingNew(p, "check", x, before, t0)
			}
			l.walkChecks(p, "check", x, t0)
		}
		p.stop()
	}
	// The planted note leaves with its phone: the next writer's tags
	// must be the newest.
	_ = os.Remove(l.rc.P.Run + "/" + githubPlantFile)
}

// move is the change the note carries: the relay moves to a new address
// on the same server (L3), the publisher signs the pack again and
// writes the note, and the censor null-routes the old address.
func (l *ladderOp) move() {
	rc := l.rc
	oldIP := rc.Rec.PublicIP
	// Connected before the relay moves: the engine's own walk after the
	// route is lost (the failure walk; nobody presses anything).
	lost := l.lostPhone()
	stopLost := func() {
		if lost != nil {
			lost.stop()
			lost = nil
		}
	}
	defer stopLost()
	t0 := time.Now()
	v := rc.Pub.AssignFIP(rc.Ctx)
	okSwap := rc.R.Add("", l.phase, "verb.assign-fip", Pass, got(v.OK(), Pass, Fail), v.Tail(), map[string]any{"rc": v.RC}, t0)
	rc.MgmtWindowClosed(l.phase)
	if !okSwap {
		stopLost()
		rc.l3Leftovers(l.phase, oldIP)
		return
	}
	defer l.restore(oldIP)
	if rec, err := rc.Pub.Record(); err == nil {
		rc.Rec = rec
	}
	newIP := rc.Rec.PublicIP
	signed, ok := l.sign("ladder-base-after.sbp", "after")
	if !ok {
		return
	}
	newID, _ := signed["relay_pack_id"].(string)
	newSHA, _ := signed["sbp_sha256"].(string)
	movedCont, ok := l.note("moved", "ladder-base-after.sbp", newID, newSHA, []string{l.oldID}, nil, time.Time{})
	if !ok {
		return
	}
	t0 = time.Now()
	if err := ladderBlock(rc, oldIP); err != nil {
		rc.R.Add("", l.phase, "censor.blocks_old_address", Blocked, Fail, err.Error(), map[string]any{"address": oldIP}, t0)
		return
	}
	rc.R.Add("", l.phase, "censor.blocks_old_address", Blocked, got(rc.tcpFromClient(oldIP, 443), Pass, Blocked), "",
		map[string]any{"address": oldIP}, t0)

	// The connected phone loses its route and must find the note by
	// itself. It is stopped before the next phone: all phones share one
	// address, and the walks below are told apart by time.
	if lost != nil {
		l.lostRecovers(lost, newIP)
		stopLost()
	}

	// The person's update button, on a phone that holds the file from
	// before the move. The ladder is the whole walk for a pack with no
	// mirror (core/refresh refresh(), ladderOnly).
	if p := l.phone("button"); p != nil {
		t0 := time.Now()
		if x := l.refresh(p, "press", l.oldID, t0); x != nil {
			ok := x.outcome == "updated" && x.pack["applied"] == true
			p.add("press", "", "applied", Pass, got(ok, Pass, Fail),
				got(ok, "", fmt.Sprintf("outcome=%s applied=%v via_ladder=%v", x.outcome, x.pack["applied"], x.pack["via_ladder"])), x.evidence(), t0)
			// The button's walk stops at the first newer note (the
			// drill alone asks every class): GitHub found it, so no
			// other reader may have been asked.
			if ok {
				rs := l.reads(ClientIP, x.from, x.to)
				order, _, _, _ := walkShape(rs)
				only := len(order) == 1 && order[0] == "github"
				p.add("press", "", "stops_at_first_note", Pass, got(only, Pass, Fail),
					got(only, "", "after GitHub's note the walk went on to: "+strings.Join(order, " → ")), map[string]any{"order": order}, t0)
			} else {
				p.add("press", "", "stops_at_first_note", Skipped, Skipped,
					"the button applied nothing, so where its walk stops cannot be seen (FINDINGS LAD-F1)", nil, t0)
			}
		}
		p.stop()
	}

	// The backup-routes check finds the note, checks it and applies it.
	if p := l.phone("moved"); p != nil {
		l.movedPhone(p, oldIP, newIP)
		p.stop()
	}
	l.packRefusals(movedCont)
}

// packRefusals: two notes for the move whose document is the real one
// (it names the after-move pack and supersedes the pack the phone
// holds) but whose container carries the before-move pack, or no pack.
// A notes-only document is usable only with the pack it names beside it
// (§6.1 P2): each phone must apply nothing. The rig seals them (right
// slot); the writer refuses to write either (pack_mismatch).
func (l *ladderOp) packRefusals(movedCont string) {
	before, err := os.ReadFile(l.rc.Pub.Path(l.oldBase))
	if err != nil {
		l.rc.R.Add("", l.phase, "plant.pack_mismatch", Pass, Fail, err.Error(), nil, time.Now())
		return
	}
	cases := []struct {
		label string
		pack  func(m map[string]string)
	}{
		{"pack-mismatch", func(m map[string]string) { m["pack"] = base64.StdEncoding.EncodeToString(before) }},
		{"no-pack", func(m map[string]string) { delete(m, "pack") }},
	}
	for _, c := range cases {
		cont, err := containerOf(movedCont)
		if err != nil {
			l.rc.R.Add("", l.phase, "plant."+c.label, Pass, Fail, err.Error(), nil, time.Now())
			continue
		}
		c.pack(cont)
		if !l.plant(c.label, cont, 0) {
			continue
		}
		p := l.phone(c.label)
		if p == nil {
			continue
		}
		t0 := time.Now()
		routes := l.routesNow(p, "check", t0)
		if x := l.refresh(p, "check", drillArg(firstRoute(p)), t0); x != nil {
			l.nothingNew(p, "check", x, routes, t0)
		}
		p.stop()
	}
	_ = os.Remove(l.rc.P.Run + "/" + githubPlantFile)
}

// lostPhone connects with the file from before the move, with short
// liveness clocks (as op blocked-while-connected) so a lost route is
// seen within seconds. nil when it does not connect.
func (l *ladderOp) lostPhone() *autoPhone {
	saved := l.rc.Pack
	l.rc.Pack = l.held
	p := l.a.start("ladder-lost", ClientOpts{Hosts: l.hosts, CAFile: l.rc.P.CA(), EngineLog: true,
		LivenessS: c0Liveness, RecheckS: c0Recheck})
	l.rc.Pack = saved
	if p == nil {
		return nil
	}
	t0 := time.Now()
	x := p.press("connect", "auto", t0)
	if x == nil || !p.connectedOn("connect", x, t0) {
		p.stop()
		return nil
	}
	return p
}

// lostRecovers: with its old address null-routed, the connected phone's
// engine walks the ladder on its own (trigger failure), applies the
// moved note and is connected again on the new address. FINDINGS LAD-F1
// (fixed): the failure walk once listed packs through Targets(), which
// drops a pack with no mirror.
func (l *ladderOp) lostRecovers(p *autoPhone, newIP string) {
	t0 := time.Now()
	d, states, ok := c0WaitFor(p, "recovered", t0, func(diag, blk, rec map[string]any) bool {
		return blk["state"] == "connected" && rec["state"] == "updated" && diag["route_running"] == true && diag["route_check"] == "ok"
	})
	if d == nil {
		return
	}
	diag, _ := d["diag"].(map[string]any)
	rec := c0Recovery(diag)
	ev := map[string]any{"seen": strings.Join(states, " → "), "relay_recovery": rec, "waited_ms": time.Since(t0).Milliseconds()}
	p.add("recovered", "", "found_the_note_by_itself", Pass, got(ok, Pass, Blocked),
		got(ok, "", fmt.Sprintf("%s after the old address was null-routed under a connected phone, the engine has not applied the note and connected again (seen: %s)",
			time.Since(t0).Round(time.Second), strings.Join(states, " → "))), ev, t0)
	if ok {
		p.add("recovered", "", "by_the_failure_walk", Pass, got(rec["trigger"] == "failure", Pass, Fail),
			fmt.Sprintf("relay_recovery.trigger=%v, want failure (nobody pressed anything)", rec["trigger"]), ev, t0)
		p.add("recovered", "", "at_new_address", Pass, Pass, "", map[string]any{"relay": newIP}, t0)
	}
}

// movedPhone: the check finds the moved note, applies it, and the phone
// connects at the new address.
func (l *ladderOp) movedPhone(p *autoPhone, oldIP, newIP string) {
	t0 := time.Now()
	x := l.refresh(p, "check", drillArg(firstRoute(p)), t0)
	if x == nil {
		return
	}
	gh, _ := x.drillWord("github")
	okApplied := x.outcome == "updated" && x.pack["applied"] == true && x.pack["via_ladder"] == true && gh == "reached"
	p.add("check", "", "applied", Pass, got(okApplied, Pass, Fail),
		got(okApplied, "", fmt.Sprintf("outcome=%s applied=%v via_ladder=%v github=%s", x.outcome, x.pack["applied"], x.pack["via_ladder"], gh)),
		x.evidence(), t0)
	l.walkChecks(p, "check", x, t0)

	// Connect, with the credentials the phone already held: the old
	// address is blocked, so carrying means the new address.
	t0 = time.Now()
	c := p.press("connect", "auto", t0)
	if c == nil {
		return
	}
	if p.connectedOn("connect", c, t0) {
		p.add("connect", c.family, "at_new_address", Pass, Pass, "", map[string]any{"blocked": oldIP, "relay": newIP}, t0)
	}
}

func ladderBlock(rc *RunCtx, addr string) error {
	rule := "add table inet " + ladderTable + "; add chain inet " + ladderTable + " forward { type filter hook forward priority -5; }; " +
		"add rule inet " + ladderTable + " forward ip daddr " + addr + " drop; add rule inet " + ladderTable + " forward ip saddr " + addr + " drop"
	_, err := sh(rc.Ctx, inNS(NSCensor, "nft", rule)...)
	return err
}

// restore leaves the world as op l3 does: block lifted, address given
// back, r1's file valid against the record as it is.
func (l *ladderOp) restore(oldIP string) {
	rc := l.rc
	_, _ = sh(rc.Ctx, inNS(NSCensor, "nft", "delete", "table", "inet", ladderTable)...)
	t0 := time.Now()
	rv := rc.Pub.ReleaseFIP(rc.Ctx)
	rc.R.Add("", l.phase, "verb.floating-ip-release", Pass, got(rv.OK(), Pass, Fail), rv.Tail(), map[string]any{"rc": rv.RC}, t0)
	rc.MgmtWindowClosed(l.phase)
	if rec, err := rc.Pub.Record(); err == nil {
		rc.Rec = rec
	}
	if rc.Rec.PublicIP != oldIP {
		rc.l3Leftovers(l.phase, oldIP)
	}
	if rc.Resign(l.phase) {
		if p1, ok := rc.Rebuild("r1", l.phase, "base.sbp", "after-ladder"); ok {
			rc.Pack = p1
		}
	}
	rc.MgmtWindowClosed(l.phase)
}
