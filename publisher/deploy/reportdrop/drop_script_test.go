package reportdrop

// Drives the REAL Drop.gs (the text report-drop-script prints) under
// node, with stand-ins for the Apps Script services
// (testdata/gas-harness.js), through every rule of §7.2–§7.3. Skipped
// when node is not installed.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type gas struct {
	t   *testing.T
	in  *json.Encoder
	out *bufio.Scanner
	now time.Time
}

func startGAS(t *testing.T, code string, now time.Time) *gas {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; Drop.gs is not run")
	}
	_, file, _, _ := runtime.Caller(0)
	cmd := exec.Command(node, filepath.Join(filepath.Dir(file), "testdata", "gas-harness.js"))
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	g := &gas{t: t, in: json.NewEncoder(stdin), out: sc, now: now}
	g.call(map[string]any{"do": "load", "code": code, "now": now.UnixMilli()})
	return g
}

func (g *gas) call(req map[string]any) map[string]any {
	g.t.Helper()
	if err := g.in.Encode(req); err != nil {
		g.t.Fatal(err)
	}
	if !g.out.Scan() {
		g.t.Fatalf("harness ended: %v", g.out.Err())
	}
	var out map[string]any
	if err := json.Unmarshal(g.out.Bytes(), &out); err != nil {
		g.t.Fatalf("harness answer %q: %v", g.out.Text(), err)
	}
	if e, ok := out["harness_error"]; ok {
		g.t.Fatalf("Drop.gs threw: %v", e)
	}
	return out
}

func (g *gas) post(body string) map[string]any {
	return g.call(map[string]any{"do": "post", "body": body})
}

func (g *gas) op(key []byte, op string, args any) map[string]any {
	g.t.Helper()
	body, nonce, err := BuildOp(key, op, args, g.now)
	if err != nil {
		g.t.Fatal(err)
	}
	a := g.post(string(body))
	if op == OpPing && a["ok"] == true && a["m"] != PongMAC(key, nonce) {
		g.t.Errorf("ping m = %v, want the pong MAC", a["m"])
	}
	return a
}

func word(a map[string]any) string {
	if a["ok"] == true {
		return "ok"
	}
	s, _ := a["error"].(string)
	return s
}

func (g *gas) upload(key []byte, slot, rid string, i, n int, part []byte) string {
	g.t.Helper()
	body, err := BuildUpload(slot, Token(key, slot), rid, i, n, part)
	if err != nil {
		g.t.Fatal(err)
	}
	return word(g.post(string(body)))
}

func (g *gas) setClock(t time.Time) {
	g.now = t
	g.call(map[string]any{"do": "clock", "ms": t.UnixMilli()})
}

func TestDropScript_UnderNode(t *testing.T) {
	key := vectorKey()
	code, _, err := Script(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	g := startGAS(t, code, now)

	// token_ equals the Go port on the fixed vectors.
	for _, v := range tokenVectors {
		if got := g.call(map[string]any{"do": "token", "slot": v.slot})["tok"]; got != v.tok {
			t.Errorf("token_(%s) = %v, want %s", v.slot, got, v.tok)
		}
	}

	// setup: one folder, one daily trigger, however often it runs.
	g.call(map[string]any{"do": "setup"})
	g.call(map[string]any{"do": "setup"})
	st := g.call(map[string]any{"do": "state"})
	if tr := fmt.Sprint(st["triggers"]); tr != "[daily/1]" {
		t.Errorf("triggers %s", tr)
	}
	folders, _ := st["folders"].([]any)
	if len(folders) != 1 || !strings.HasPrefix(fmt.Sprint(folders[0]), "d-") || len(fmt.Sprint(folders[0])) != 8 {
		t.Errorf("folders %v", folders)
	}

	if got := g.call(map[string]any{"do": "get"})["text"]; got != "Nothing here." {
		t.Errorf("doGet = %v", got)
	}

	slot := "AAECAwQFBgc"
	rid, _ := NewRID()
	part := []byte("sealed part bytes")
	if w := g.upload(key, slot, rid, 1, 2, part); w != "ok" {
		t.Fatalf("upload = %s", w)
	}

	// Rule order: size, shape, token, revoked, lock, quotas.
	if w := word(g.post(strings.Repeat(" ", MaxBody+1))); w != AnsTooLarge {
		t.Errorf("oversize body: %s", w)
	}
	if w := word(g.post("{not json")); w != AnsMalformed {
		t.Errorf("not JSON: %s", w)
	}
	good, _ := BuildUpload(slot, Token(key, slot), rid, 2, 2, part)
	var u map[string]any
	_ = json.Unmarshal(good, &u)
	mut := func(f func(m map[string]any)) string {
		m := map[string]any{}
		for k, v := range u {
			m[k] = v
		}
		f(m)
		b, _ := json.Marshal(m)
		return word(g.post(string(b)))
	}
	for name, f := range map[string]func(m map[string]any){
		"extra member": func(m map[string]any) { m["x"] = 1 },
		"v 2":          func(m map[string]any) { m["v"] = 2 },
		"i > n":        func(m map[string]any) { m["i"] = 3 },
		"n 9":          func(m map[string]any) { m["n"] = 9; m["i"] = 1 },
		"i 1.5":        func(m map[string]any) { m["i"] = 1.5 },
		"slot shape":   func(m map[string]any) { m["s"] = "abc" },
		"b not b64":    func(m map[string]any) { m["b"] = "%%%%" },
		"b too long":   func(m map[string]any) { m["b"] = strings.Repeat("A", MaxB+4) },
	} {
		if w := mut(f); w != AnsMalformed {
			t.Errorf("%s: %s", name, w)
		}
	}
	if w := mut(func(m map[string]any) { m["k"] = Token(key, "__________8") }); w != AnsRefused {
		t.Errorf("another slot's token: %s", w)
	}
	other, _ := NewKey()
	if w := mut(func(m map[string]any) { m["k"] = Token(other, slot) }); w != AnsRefused {
		t.Errorf("another key's token: %s", w)
	}

	// Ops: ping proves the key; a replayed nonce, a stale time, a wrong
	// key and a changed body are refused.
	if w := word(g.op(key, OpPing, struct{}{})); w != "ok" {
		t.Fatalf("ping: %s", w)
	}
	body, _, _ := BuildOp(key, OpPing, struct{}{}, g.now)
	if w := word(g.post(string(body))); w != "ok" {
		t.Fatalf("first use: %s", w)
	}
	if w := word(g.post(string(body))); w != AnsRefused {
		t.Errorf("replayed nonce: %s", w)
	}
	stale, _, _ := BuildOp(key, OpPing, struct{}{}, g.now.Add(-301*time.Second))
	if w := word(g.post(string(stale))); w != AnsRefused {
		t.Errorf("stale op: %s", w)
	}
	edge, _, _ := BuildOp(key, OpPing, struct{}{}, g.now.Add(299*time.Second))
	if w := word(g.post(string(edge))); w != "ok" {
		t.Errorf("op within 300 s: %s", w)
	}
	if w := word(g.op(other, OpPing, struct{}{})); w != AnsRefused {
		t.Errorf("another key's op: %s", w)
	}
	var r OpRequest
	_ = json.Unmarshal(body, &r)
	r.Nonce, r.A = "CCCCCCCCCCCCCCCC", `{"x":1}`
	forged, _ := json.Marshal(r)
	if w := word(g.post(string(forged))); w != AnsRefused {
		t.Errorf("changed op: %s", w)
	}
	if w := word(g.op(key, OpPing, map[string]int{"x": 1})); w != AnsMalformed {
		t.Errorf("ping with args: %s", w)
	}

	// list → fetch → delete.
	ls := g.op(key, OpList, map[string]any{"after": "", "max": 200})
	files, _ := ls["files"].([]any)
	if word(ls) != "ok" || len(files) != 1 || ls["next"] != nil {
		t.Fatalf("list %v", ls)
	}
	f0, _ := files[0].(map[string]any)
	pn, ok := ParseName(fmt.Sprint(f0["name"]))
	if !ok || pn.Slot != slot || pn.RID != rid || pn.I != 1 || pn.N != 2 {
		t.Errorf("stored name %v", f0["name"])
	}
	id := fmt.Sprint(f0["id"])
	fe := g.op(key, OpFetch, map[string]any{"id": id})
	if b, _ := base64.StdEncoding.DecodeString(fmt.Sprint(fe["b"])); string(b) != string(part) {
		t.Errorf("fetch %v", fe)
	}
	if w := word(g.op(key, OpFetch, map[string]any{"id": "nosuchfile0000"})); w != AnsNotFound {
		t.Errorf("fetch unknown: %s", w)
	}

	// Paging: 3 more files, max 2 per page.
	for i := 0; i < 3; i++ {
		if w := g.upload(key, slot, rid, 1, 1, part); w != "ok" {
			t.Fatal(w)
		}
	}
	p1 := g.op(key, OpList, map[string]any{"after": "", "max": 2})
	next, _ := p1["next"].(string)
	p2 := g.op(key, OpList, map[string]any{"after": next, "max": 2})
	if l1, l2 := len(p1["files"].([]any)), len(p2["files"].([]any)); next == "" || l1 != 2 || l2 != 2 || p2["next"] != nil {
		t.Errorf("paging %d/%d next %q", l1, l2, next)
	}
	if w := word(g.op(key, OpList, map[string]any{"after": "", "max": 201})); w != AnsMalformed {
		t.Errorf("max 201: %s", w)
	}

	if d := g.op(key, OpDelete, map[string]any{"ids": []string{id, id, "nosuchfile0000"}}); word(d) != "ok" || d["n"] != float64(1) {
		t.Errorf("delete %v", d)
	}
	if w := word(g.op(key, OpDelete, map[string]any{"ids": make([]string, 101)})); w != AnsMalformed {
		t.Errorf("delete 101: %s", w)
	}

	// Revoke one slot without touching another; unrevoke.
	if w := word(g.op(key, OpRevoke, map[string]any{"slot": slot})); w != "ok" {
		t.Fatal(w)
	}
	if w := g.upload(key, slot, rid, 1, 1, part); w != AnsRevoked {
		t.Errorf("revoked slot: %s", w)
	}
	if w := g.upload(key, "__________8", rid, 1, 1, part); w != "ok" {
		t.Errorf("other slot after a revoke: %s", w)
	}
	if w := word(g.op(key, OpUnrevoke, map[string]any{"slot": slot})); w != "ok" {
		t.Fatal(w)
	}
	if w := g.upload(key, slot, rid, 1, 1, part); w != "ok" {
		t.Errorf("unrevoked slot: %s", w)
	}

	// Per-slot daily quota: 160 parts, then "quota"; another slot goes on.
	q := "AAAAAAAAAAA"
	for i := 0; i < 160; i++ {
		if w := g.upload(key, q, rid, 1, 1, []byte{byte(i)}); w != "ok" {
			t.Fatalf("part %d: %s", i, w)
		}
	}
	if w := g.upload(key, q, rid, 1, 1, []byte{1}); w != AnsQuota {
		t.Errorf("part 161: %s", w)
	}
	if w := g.upload(key, slot, rid, 1, 1, part); w != "ok" {
		t.Errorf("another slot after a quota: %s", w)
	}
	// The next UTC day the slot may send again.
	g.setClock(now.Add(24 * time.Hour))
	if w := g.upload(key, q, rid, 1, 1, []byte{1}); w != "ok" {
		t.Errorf("next day: %s", w)
	}

	// Sweep: only authenticated ops (and the trigger) run it; it trashes
	// what is 30 days old and drops old day counters.
	g.call(map[string]any{"do": "age", "ms": int64(31 * 24 * time.Hour / time.Millisecond)})
	before := g.call(map[string]any{"do": "state"})
	if before["trashed"] != float64(1) {
		t.Errorf("an anonymous upload swept: %v", before["trashed"])
	}
	g.setClock(now.Add(3 * 24 * time.Hour))
	sw := g.op(key, OpSweep, struct{}{})
	if word(sw) != "ok" || sw["n"].(float64) < 160 {
		t.Errorf("sweep %v", sw)
	}
	after := g.call(map[string]any{"do": "state"})
	props, _ := after["props"].(map[string]any)
	if props["files"] != "0" || after["live"] != float64(0) {
		t.Errorf("after sweep: files=%v live=%v", props["files"], after["live"])
	}
	for k := range props {
		if strings.HasPrefix(k, "q.") {
			t.Errorf("old day counter %s kept", k)
		}
	}
	g.call(map[string]any{"do": "daily"})
}

// Repair 1, T5: a Drive or Properties failure is answered with the word
// "drive", never Apps Script's HTML error page; an upload whose file was
// made answers ok even when its counters could not be written.
func TestDropScript_ServiceFailuresAnswerDrive(t *testing.T) {
	key := vectorKey()
	code, _, _ := Script(key)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	g := startGAS(t, code, now)
	g.call(map[string]any{"do": "setup"})
	slot := "AAECAwQFBgc"
	rid, _ := NewRID()
	if w := g.upload(key, slot, rid, 1, 1, []byte("x")); w != "ok" {
		t.Fatal(w)
	}
	ls := g.op(key, OpList, map[string]any{"after": "", "max": 200})
	files, _ := ls["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("list %v", ls)
	}
	id := fmt.Sprint(files[0].(map[string]any)["id"])
	fault := func(what string, on bool) { g.call(map[string]any{"do": "fault", "what": what, "on": on}) }

	fault("blob", true)
	if w := word(g.op(key, OpFetch, map[string]any{"id": id})); w != AnsDrive {
		t.Errorf("fetch with Drive failing: %s", w)
	}
	fault("blob", false)
	fault("trash", true)
	if w := word(g.op(key, OpDelete, map[string]any{"ids": []string{id}})); w != AnsDrive {
		t.Errorf("delete with Drive failing: %s", w)
	}
	fault("trash", false)
	fault("setprops", true)
	if w := g.upload(key, slot, rid, 1, 1, []byte("y")); w != "ok" {
		t.Errorf("an upload whose counters failed: %s (the file is stored)", w)
	}
	fault("setprops", false)
	if st := g.call(map[string]any{"do": "state"}); st["live"] != float64(2) {
		t.Errorf("live files %v", st["live"])
	}
}

func TestDropScript_NoFolderAnswersDrive(t *testing.T) {
	key := vectorKey()
	code, _, _ := Script(key)
	g := startGAS(t, code, time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC))
	rid, _ := NewRID()
	// setup was never run: the upload is answered "drive", nothing more.
	if w := g.upload(key, "AAECAwQFBgc", rid, 1, 1, []byte("x")); w != AnsDrive {
		t.Errorf("upload without setup: %s", w)
	}
	if w := word(g.op(key, OpList, map[string]any{"after": "", "max": 10})); w != AnsDrive {
		t.Errorf("list without setup: %s", w)
	}
	if w := word(g.op(key, OpPing, struct{}{})); w != "ok" {
		t.Errorf("ping without setup: %s", w)
	}
}
