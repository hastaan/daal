package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/reportdrop"
)

// dropLab is the lab's Google with the product's own Drop.gs pasted
// under one deployment, filled in as `report-drop-script` fills it.
type dropLab struct {
	t    *testing.T
	run  string
	g    *googleFake
	key  []byte
	exec string
}

func newDropLab(t *testing.T) *dropLab {
	t.Helper()
	run := labRun(t)
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "publisher/deploy/reportdrop/Drop.gs"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(src), "__DAAL_DROP_KEY_B64__") != 1 {
		t.Fatal("Drop.gs has no single key placeholder")
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	code := strings.ReplaceAll(string(src), "__DAAL_DROP_KEY_B64__", base64.StdEncoding.EncodeToString(key))
	_ = os.MkdirAll(filepath.Join(run, googlePasteDir), 0o755)
	dep := "AKfycbDropDeployment0123456789ab"
	if err := os.WriteFile(filepath.Join(run, googlePasteDir, dep+".gs"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &googleFake{run: run, projects: map[string]*gProject{}, apps: map[string]*gWebApp{}, drops: map[string]*dropInbox{},
		echo: map[string]string{}, revoked: map[string]bool{}, stageHit: map[string]bool{}}
	g.logf, _ = os.Create(filepath.Join(run, googleReqFile))
	t.Cleanup(func() { g.logf.Close() })
	return &dropLab{t: t, run: run, g: g, key: key, exec: "https://script.google.com/macros/s/" + dep + "/exec"}
}

// call is one request to the fake, by its handler.
func (l *dropLab) call(method, u string, body []byte) (int, string, string) {
	r := httptest.NewRequest(method, u, bytes.NewReader(body))
	w := httptest.NewRecorder()
	l.g.ServeHTTP(w, r)
	return w.Code, w.Header().Get("Location"), w.Body.String()
}

// follow: Apps Script's 302 to script.googleusercontent.com, then the
// output.
func (l *dropLab) follow(method string, body []byte) string {
	l.t.Helper()
	code, loc, _ := l.call(method, l.exec, body)
	if code != 302 {
		l.t.Fatalf("%s: %d, want Apps Script's 302", method, code)
	}
	if lu, _ := url.Parse(loc); lu.Host != "script.googleusercontent.com" {
		l.t.Fatalf("redirect to %q", lu.Host)
	}
	_, _, out := l.call("GET", loc, nil)
	return out
}

func (l *dropLab) post(v any) string {
	l.t.Helper()
	b, _ := json.Marshal(v)
	return l.follow("POST", b)
}

// tok is the slot's upload token, from §7.2's formula (not the
// publisher's code).
func dropTok(key []byte, slot string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("daal-drop-v1\n" + slot))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// opBody is a §7.3 op, MAC'd with key.
func dropOp(key []byte, op string, t int64, nonce string, args any) map[string]any {
	a, _ := json.Marshal(args)
	m := hmac.New(sha256.New, key)
	m.Write([]byte("daal-drop-v1-op\n" + op + "\n" + strconv.FormatInt(t, 10) + "\n" + nonce + "\n" + string(a)))
	return map[string]any{"op": op, "t": t, "nonce": nonce, "a": string(a), "mac": hex.EncodeToString(m.Sum(nil))}
}

func dropUpload(key []byte, slot, rid string, i, n int, part []byte) map[string]any {
	return map[string]any{"v": 1, "s": slot, "k": dropTok(key, slot), "r": rid, "i": i, "n": n, "b": base64.StdEncoding.EncodeToString(part)}
}

func wantWord(t *testing.T, what, out, word string) {
	t.Helper()
	if got := dropWord(out); got != word {
		t.Fatalf("%s: answer %s, want %s", what, out, word)
	}
}

var dropNonceN int

func nonce16() string {
	dropNonceN++
	return ("nonce" + strconv.Itoa(dropNonceN) + "AAAAAAAAAAAAAAAA")[:16]
}

// TestFakeDropRunsTheProductScript: §7.2 and §7.3, in the script's
// order, on the product's own Drop.gs.
func TestFakeDropRunsTheProductScript(t *testing.T) {
	l := newDropLab(t)
	const slot, slot2 = "AbCdEfGhIjK", "ZyXwVuTsRqP"
	const rid = "rid0123456789abc"
	part := bytes.Repeat([]byte{0xA5}, 1000)

	// doGet is bland.
	if out := l.follow("GET", nil); out != "Nothing here." {
		t.Fatalf("doGet: %q", out)
	}
	// An upload as a phone makes it.
	wantWord(t, "upload", l.post(dropUpload(l.key, slot, rid, 1, 2, part)), "ok")
	wantWord(t, "upload part 2", l.post(dropUpload(l.key, slot, rid, 2, 2, part[:10])), "ok")
	// Size first, before parsing.
	wantWord(t, "too large", l.follow("POST", bytes.Repeat([]byte("x"), dropMaxBody+1)), "too_large")
	wantWord(t, "not JSON", l.follow("POST", []byte("{")), "malformed")
	// Shape.
	for name, mut := range map[string]func(m map[string]any){
		"extra member":   func(m map[string]any) { m["x"] = 1 },
		"missing member": func(m map[string]any) { delete(m, "r") },
		"v 2":            func(m map[string]any) { m["v"] = 2 },
		"short slot":     func(m map[string]any) { m["s"] = "abc" },
		"i > n":          func(m map[string]any) { m["i"], m["n"] = 3, 2 },
		"n 9":            func(m map[string]any) { m["i"], m["n"] = 1, 9 },
		"i 1.5":          func(m map[string]any) { m["i"] = 1.5 },
		"b not base64":   func(m map[string]any) { m["b"] = "a-b_" },
		"b too long":     func(m map[string]any) { m["b"] = strings.Repeat("A", dropMaxB+4) },
		"rid 15":         func(m map[string]any) { m["r"] = rid[:15] },
	} {
		m := dropUpload(l.key, slot, rid, 1, 1, part)
		mut(m)
		wantWord(t, name, l.post(m), "malformed")
	}
	// The token: another key's, another slot's.
	other := make([]byte, 32)
	m := dropUpload(other, slot, rid, 1, 1, part)
	wantWord(t, "stranger's token", l.post(m), "refused")
	m = dropUpload(l.key, slot, rid, 1, 1, part)
	m["k"] = dropTok(l.key, slot2)
	wantWord(t, "another slot's token", l.post(m), "refused")

	// Ops: MAC, time, nonce.
	now := time.Now().Unix()
	n := nonce16()
	out := l.post(dropOp(l.key, "ping", now, n, map[string]any{}))
	var pong struct {
		OK bool   `json:"ok"`
		P  string `json:"p"`
		M  string `json:"m"`
	}
	_ = json.Unmarshal([]byte(out), &pong)
	pm := hmac.New(sha256.New, l.key)
	pm.Write([]byte("daal-drop-v1-pong\n" + n))
	if !pong.OK || pong.P != "daal-drop-v1" || pong.M != hex.EncodeToString(pm.Sum(nil)) {
		t.Fatalf("ping: %s", out)
	}
	wantWord(t, "the same nonce again", l.post(dropOp(l.key, "ping", now, n, map[string]any{})), "refused")
	wantWord(t, "another key's MAC", l.post(dropOp(other, "ping", now, nonce16(), map[string]any{})), "refused")
	wantWord(t, "six minutes old", l.post(dropOp(l.key, "ping", now-360, nonce16(), map[string]any{})), "refused")
	wantWord(t, "six minutes ahead", l.post(dropOp(l.key, "ping", now+360, nonce16(), map[string]any{})), "refused")
	wantWord(t, "unknown op", l.post(dropOp(l.key, "drop-all", now, nonce16(), map[string]any{})), "malformed")
	wantWord(t, "ping with args", l.post(dropOp(l.key, "ping", now, nonce16(), map[string]any{"x": 1})), "malformed")

	// list → fetch → delete.
	out = l.post(dropOp(l.key, "list", now, nonce16(), map[string]any{"after": "", "max": 1}))
	var list struct {
		OK    bool `json:"ok"`
		Files []struct {
			ID, Name string
			Size     int
		} `json:"files"`
		Next *string `json:"next"`
	}
	_ = json.Unmarshal([]byte(out), &list)
	if !list.OK || len(list.Files) != 1 || list.Next == nil || !strings.HasPrefix(list.Files[0].Name, slot+"."+rid+".1.2.") {
		t.Fatalf("list page 1: %s", out)
	}
	first := list.Files[0].ID
	out = l.post(dropOp(l.key, "list", now, nonce16(), map[string]any{"after": *list.Next, "max": 200}))
	list.Files, list.Next = nil, nil
	_ = json.Unmarshal([]byte(out), &list)
	if len(list.Files) != 1 || list.Next != nil || !strings.HasPrefix(list.Files[0].Name, slot+"."+rid+".2.2.") {
		t.Fatalf("list page 2: %s", out)
	}
	out = l.post(dropOp(l.key, "fetch", now, nonce16(), map[string]any{"id": first}))
	var f struct {
		OK bool   `json:"ok"`
		B  string `json:"b"`
	}
	_ = json.Unmarshal([]byte(out), &f)
	if got, _ := base64.StdEncoding.DecodeString(f.B); !f.OK || !bytes.Equal(got, part) {
		t.Fatalf("fetch: %.80s", out)
	}
	wantWord(t, "fetch of no file", l.post(dropOp(l.key, "fetch", now, nonce16(), map[string]any{"id": "1fNoSuchFile000"})), "not_found")
	out = l.post(dropOp(l.key, "delete", now, nonce16(), map[string]any{"ids": []string{first, "1fNoSuchFile000"}}))
	if !strings.Contains(out, `"n":1`) {
		t.Fatalf("delete: %s", out)
	}
	wantWord(t, "fetch of a deleted file", l.post(dropOp(l.key, "fetch", now, nonce16(), map[string]any{"id": first})), "not_found")

	// revoke → the slot's uploads are refused as revoked; unrevoke.
	wantWord(t, "revoke", l.post(dropOp(l.key, "revoke", now, nonce16(), map[string]any{"slot": slot})), "ok")
	wantWord(t, "revoked upload", l.post(dropUpload(l.key, slot, rid, 1, 1, part)), "revoked")
	wantWord(t, "another slot still", l.post(dropUpload(l.key, slot2, rid, 1, 1, part)), "ok")
	wantWord(t, "unrevoke", l.post(dropOp(l.key, "unrevoke", now, nonce16(), map[string]any{"slot": slot})), "ok")
	wantWord(t, "after unrevoke", l.post(dropUpload(l.key, slot, rid, 1, 1, part)), "ok")

	// Quotas per slot per day: 160 parts.
	d := l.g.drops["AKfycbDropDeployment0123456789ab"]
	day := dropDay(time.Now(), 0)
	d.counters["q."+day+"."+slot2] = [2]int{dropSlotPartsDay, 0}
	wantWord(t, "slot's day quota", l.post(dropUpload(l.key, slot2, rid, 1, 1, part)), "quota")
	d.counters["q."+day] = [2]int{0, dropAllBytesDay}
	wantWord(t, "everyone's day bytes", l.post(dropUpload(l.key, slot, rid, 1, 1, part)), "full")
	delete(d.counters, "q."+day)

	// Knobs: busy, Drive refusing.
	_ = os.WriteFile(filepath.Join(l.run, googleKnobsFile), []byte(`{"drop_busy":true}`), 0o644)
	wantWord(t, "busy", l.post(dropUpload(l.key, slot, rid, 1, 1, part)), "busy")
	_ = os.WriteFile(filepath.Join(l.run, googleKnobsFile), []byte(`{"drop_drive":true}`), 0o644)
	wantWord(t, "drive", l.post(dropUpload(l.key, slot, rid, 1, 1, part)), "drive")
	_ = os.Remove(filepath.Join(l.run, googleKnobsFile))

	// The sweep: a file older than 30 days goes, yesterday's counter
	// stays, older ones go.
	d.files[1].created = time.Now().Add(-31 * 24 * time.Hour)
	d.counters["q."+dropDay(time.Now(), -1)] = [2]int{1, 1}
	d.counters["q."+dropDay(time.Now(), -2)] = [2]int{1, 1}
	out = l.post(dropOp(l.key, "sweep", now, nonce16(), map[string]any{}))
	if !strings.Contains(out, `"n":1`) {
		t.Fatalf("sweep: %s", out)
	}
	if _, ok := d.counters["q."+dropDay(time.Now(), -2)]; ok {
		t.Fatal("a counter from two days ago survived the sweep")
	}
	if _, ok := d.counters["q."+dropDay(time.Now(), -1)]; !ok {
		t.Fatal("yesterday's counter was swept")
	}

	// The update channel's script is not the inbox, and the inbox does
	// not take the update channel's body.
	wantWord(t, "an update-channel body", l.post(map[string]any{"slot": slot, "seq": 1, "blob": "x", "mac": "00"}), "malformed")

	// Nothing of a body in the log: no part, no token, no slot.
	logb, _ := os.ReadFile(filepath.Join(l.run, googleReqFile))
	for _, secret := range []string{base64.StdEncoding.EncodeToString(part)[:40], dropTok(l.key, slot), slot, rid} {
		if bytes.Contains(logb, []byte(secret)) {
			t.Fatalf("the request log holds a body value %q", secret)
		}
	}
	if !bytes.Contains(logb, []byte(`"detail":"drop:upload:ok"`)) || !bytes.Contains(logb, []byte(`"detail":"drop:op:list:ok"`)) {
		t.Fatalf("the request log does not say what each request was:\n%s", logb)
	}
}

// TestFakeDropScriptParse: only Drop.gs with its key filled in is the
// inbox; Code.gs is not, and a script carrying both keys is not the
// inbox either when its protocol line is missing.
func TestFakeDropScriptParse(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "publisher/deploy/reportdrop/Drop.gs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseDropScript(string(src)); err == nil {
		t.Fatal("the unfilled template was taken")
	}
	code := strings.ReplaceAll(string(src), "__DAAL_DROP_KEY_B64__", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if _, err := parseDropScript(code); err != nil {
		t.Fatalf("the filled script: %v", err)
	}
	if _, err := parseDropScript(strings.ReplaceAll(code, "'daal-drop-v1'", "'daal-drop-v2'")); err == nil {
		t.Fatal("another protocol was taken")
	}
	short := strings.ReplaceAll(string(src), "__DAAL_DROP_KEY_B64__", base64.StdEncoding.EncodeToString(make([]byte, 16)))
	if _, err := parseDropScript(short); err == nil {
		t.Fatal("a 16-byte key was taken")
	}
	upd, err := os.ReadFile(filepath.Join(repoRoot(t), "publisher/deploy/freshness/backends/appsscript/Code.gs"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseDropScript(strings.ReplaceAll(string(upd), "__DAAL_WRITE_KEY_B64__", base64.StdEncoding.EncodeToString(make([]byte, 32)))); err == nil {
		t.Fatal("the update script was taken for the inbox")
	}
	if _, err := parseDaalScript(code); err == nil {
		t.Fatal("the inbox was taken for the update script")
	}
}

// TestFakeDropAgainstThePublisherClient: the publisher's own client
// (what `reports-pull` runs) against the lab's inbox over TLS — ping,
// the FT-G3 selftest, a phone's upload, list, fetch, delete, revoke.
func TestFakeDropAgainstThePublisherClient(t *testing.T) {
	l := newDropLab(t)
	ca, caKey, err := loadCA(l.run)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(l.g)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return mintLeaf(ca, caKey, h.ServerName)
	}}
	srv.StartTLS()
	defer srv.Close()
	nw := reportdrop.Network{
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
		RootCAs: labPool(t, l.run),
		Timeout: 10 * time.Second,
	}
	c, err := reportdrop.NewClient(l.exec, l.key, nw)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := c.Selftest(ctx); err != nil {
		t.Fatalf("selftest (FT-G3): %v", err)
	}
	slot, err := reportdrop.NewSlot()
	if err != nil {
		t.Fatal(err)
	}
	if reportdrop.Token(l.key, slot) != dropTok(l.key, slot) {
		t.Fatal("the publisher's token is not §7.2's")
	}
	rid, _ := reportdrop.NewRID()
	part := bytes.Repeat([]byte{7}, 2048)
	if w, err := c.Upload(ctx, slot, rid, 1, 1, part); err != nil || w != "ok" {
		t.Fatalf("upload: %q %v", w, err)
	}
	files, next, err := c.List(ctx, "", 200)
	if err != nil || next != "" || len(files) != 1 {
		t.Fatalf("list: %v next=%q files=%+v (the selftest's part must be gone)", err, next, files)
	}
	pn, ok := reportdrop.ParseName(files[0].Name)
	if !ok || pn.Slot != slot || pn.RID != rid || pn.I != 1 || pn.N != 1 {
		t.Fatalf("part name %q", files[0].Name)
	}
	got, err := c.Fetch(ctx, files[0].ID)
	if err != nil || !bytes.Equal(got, part) {
		t.Fatalf("fetch: %v", err)
	}
	if n, err := c.Delete(ctx, []string{files[0].ID}); err != nil || n != 1 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if err := c.Revoke(ctx, slot); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if w, err := c.Upload(ctx, slot, rid, 1, 1, part); err != nil || w != "revoked" {
		t.Fatalf("upload after revoke: %q %v", w, err)
	}
	// Another key is not this inbox.
	other, _ := reportdrop.NewKey()
	c2, _ := reportdrop.NewClient(l.exec, other, nw)
	defer c2.Close()
	if err := c2.Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindNotDrop {
		t.Fatalf("ping with another key: %v, want not_drop", err)
	}
}
