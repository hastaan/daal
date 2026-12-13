package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The report inbox (specs/field-test-v1.md §7, Drop.gs) as the lab's
// Google runs it: a web app on script.google.com whose source was
// PASTED by the owner (google-paste/<deployment id>.gs, as for Path B of
// the update channel). The drop key is read out of that source, the way
// fakegas_api.go and fakegfe.go read Code.gs's write key, so a run
// proves what `daal-deploy report-drop-script` actually writes.
//
// The rules are §7.2–§7.3 in Drop.gs's own order, written here from the
// spec and the script, not borrowed from the publisher's Go code: a
// token or MAC the publisher side got wrong must be refused here, not
// agreed with. (The publisher has its own Go fake for its unit tests,
// publisher/deploy/reportdrop/reportdroptest; this one sits behind the
// lab's Google front, where the PHONE reaches it.)
//
// What is stood in: Drive (a list of files in memory; setup() is taken
// as run), the script lock (always free unless the drop_busy knob says
// otherwise), CacheService (a map of nonces with their time).
//
// Nothing of a request body is logged: google-requests.jsonl gets
// "drop:<upload|op>:<op name>:<answer word>" as its detail.

const (
	dropMaxBody      = 48000
	dropMaxB         = 44000
	dropMaxParts     = 8
	dropSlotPartsDay = 160
	dropSlotBytesDay = 6 * 1024 * 1024
	dropAllPartsDay  = 2000
	dropAllBytesDay  = 64 * 1024 * 1024
	dropMaxFiles     = 20000
	dropMaxRevoked   = 200
	dropKeepDays     = 30
	dropOpSkew       = 300 // seconds
	dropNonceTTL     = 600 * time.Second
	dropListMax      = 200
	dropDeleteMax    = 100
	dropProtocol     = "daal-drop-v1"
)

var (
	reDropKey   = regexp.MustCompile(`var DROP_KEY_B64 = '([A-Za-z0-9+/=]+)';`)
	reDropSlot  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	reDropTok   = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	reDropRID   = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	reDropNonce = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	reDropMAC   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reDropB64   = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
	reDropID    = regexp.MustCompile(`^[A-Za-z0-9_-]{10,128}$`)
	dropOps     = []string{"ping", "list", "fetch", "delete", "revoke", "unrevoke", "sweep"}
)

// parseDropScript reads the drop key Drop.gs is set up with; a source
// that is not the report inbox (or whose key was not filled in) is
// refused.
func parseDropScript(src string) ([]byte, error) {
	km := reDropKey.FindStringSubmatch(src)
	if km == nil || !strings.Contains(src, "var PROTOCOL = '"+dropProtocol+"';") ||
		!strings.Contains(src, "function doPost") || !strings.Contains(src, "function doGet") {
		return nil, fmt.Errorf("not the report inbox script, or its drop key was not filled in")
	}
	key, err := base64.StdEncoding.Strict().DecodeString(km[1])
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("drop key is not 32 bytes of base64")
	}
	return key, nil
}

type dropFile struct {
	id, name, b string
	created     time.Time
	trashed     bool
}

// dropInbox is one deployed Drop.gs: its Script Properties, its Drive
// folder and its nonce cache.
type dropInbox struct {
	key      []byte
	files    []*dropFile
	revoked  []string
	counters map[string][2]int // "q.<day>" / "q.<day>.<slot>" → parts, bytes of b
	count    int               // Script Properties "files"
	nonces   map[string]time.Time
	nextID   int
}

func newDropInbox(key []byte) *dropInbox {
	return &dropInbox{key: key, counters: map[string][2]int{}, nonces: map[string]time.Time{}}
}

// dropKnobs: the inbox's part of the lab Google's switches.
type dropKnobs struct {
	Busy  bool // the script lock is never free: "busy"
	Drive bool // Drive refuses to create a file: "drive"
}

func (d *dropInbox) hmac(s string) []byte {
	m := hmac.New(sha256.New, d.key)
	m.Write([]byte(s))
	return m.Sum(nil)
}

// token is Drop.gs token_: b64url_nopad(HMAC-SHA256(drop key,
// "daal-drop-v1\n" + slot)[0:16]).
func (d *dropInbox) token(slot string) string {
	return base64.RawURLEncoding.EncodeToString(d.hmac(dropProtocol + "\n" + slot)[:16])
}

func dropAnswer(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func dropFail(word string) string { return dropAnswer(map[string]any{"ok": false, "error": word}) }

// dropExact: an exact member set.
func dropExact(m map[string]any, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

func dropStr(m map[string]any, k string, re *regexp.Regexp) (string, bool) {
	s, ok := m[k].(string)
	return s, ok && re.MatchString(s)
}

// dropInt is Number.isSafeInteger(x) && lo ≤ x ≤ hi.
func dropInt(v any, lo, hi int) (int, bool) {
	x, ok := v.(float64)
	if !ok || x != math.Trunc(x) || math.Abs(x) > 1<<53-1 || x < float64(lo) || x > float64(hi) {
		return 0, false
	}
	return int(x), true
}

func dropDay(t time.Time, offset int) string {
	return t.UTC().AddDate(0, 0, offset).Format("20060102")
}

// word is the answer's error word, or "ok".
func dropWord(answer string) string {
	var a struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(answer), &a) != nil {
		return "?"
	}
	if a.OK {
		return "ok"
	}
	return a.Error
}

// doGet is Drop.gs doGet: always the same bland text.
func (d *dropInbox) doGet() string { return "Nothing here." }

// doPost is Drop.gs doPost. detail is what the request log may say.
func (d *dropInbox) doPost(raw string, now time.Time, k dropKnobs) (answer, detail string) {
	if len(raw) > dropMaxBody {
		return dropFail("too_large"), "drop:upload:too_large"
	}
	var req map[string]any
	if json.Unmarshal([]byte(raw), &req) != nil || req == nil {
		return dropFail("malformed"), "drop:upload:malformed"
	}
	if _, isOp := req["op"]; isOp {
		name, _ := req["op"].(string)
		if !dropKnownOp(name) {
			name = "?"
		}
		out := d.op(req, now, k)
		return out, "drop:op:" + name + ":" + dropWord(out)
	}
	out := d.upload(req, now, k)
	return out, "drop:upload:" + dropWord(out)
}

func dropKnownOp(op string) bool {
	for _, o := range dropOps {
		if o == op {
			return true
		}
	}
	return false
}

// upload is Drop.gs upload_: shape, token, revoked list, lock, quotas,
// Drive — and nothing is stored before the token checked.
func (d *dropInbox) upload(req map[string]any, now time.Time, k dropKnobs) string {
	v, okV := dropInt(req["v"], 1, 1)
	s, okS := dropStr(req, "s", reDropSlot)
	tok, okK := dropStr(req, "k", reDropTok)
	rid, okR := dropStr(req, "r", reDropRID)
	n, okN := dropInt(req["n"], 1, dropMaxParts)
	i, okI := 0, false
	if okN {
		i, okI = dropInt(req["i"], 1, n)
	}
	b, okB := dropStr(req, "b", reDropB64)
	if !dropExact(req, "b", "i", "k", "n", "r", "s", "v") || !okV || v != 1 || !okS || !okK || !okR || !okN || !okI ||
		!okB || len(b) > dropMaxB {
		return dropFail("malformed")
	}
	if subtle.ConstantTimeCompare([]byte(tok), []byte(d.token(s))) != 1 {
		return dropFail("refused")
	}
	for _, r := range d.revoked {
		if r == s {
			return dropFail("revoked")
		}
	}
	if k.Busy {
		return dropFail("busy")
	}
	day := dropDay(now, 0)
	slotKey, allKey := "q."+day+"."+s, "q."+day
	sc, ac := d.counters[slotKey], d.counters[allKey]
	size := len(b)
	if sc[0]+1 > dropSlotPartsDay || sc[1]+size > dropSlotBytesDay {
		return dropFail("quota")
	}
	if ac[0]+1 > dropAllPartsDay || ac[1]+size > dropAllBytesDay || d.count+1 > dropMaxFiles {
		return dropFail("full")
	}
	if k.Drive {
		return dropFail("drive")
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	for j := range suffix {
		suffix[j] = "abcdefghijklmnopqrstuvwxyz234567"[suffix[j]&31]
	}
	d.nextID++
	idb := make([]byte, 18)
	_, _ = rand.Read(idb)
	d.files = append(d.files, &dropFile{
		id:   "1f" + base64.RawURLEncoding.EncodeToString(idb) + strconv.Itoa(d.nextID),
		name: fmt.Sprintf("%s.%s.%d.%d.%s", s, rid, i, n, suffix), b: b, created: now})
	d.counters[slotKey] = [2]int{sc[0] + 1, sc[1] + size}
	d.counters[allKey] = [2]int{ac[0] + 1, ac[1] + size}
	d.count++
	return dropAnswer(map[string]any{"ok": true})
}

// op is Drop.gs op_: shape, MAC, time, args, lock, nonce once.
func (d *dropInbox) op(req map[string]any, now time.Time, k dropKnobs) string {
	op, okOp := req["op"].(string)
	t, okT := req["t"].(float64)
	nonce, okN := dropStr(req, "nonce", reDropNonce)
	args, okA := req["a"].(string)
	mac, okM := dropStr(req, "mac", reDropMAC)
	if !dropExact(req, "a", "mac", "nonce", "op", "t") || !okOp || !dropKnownOp(op) || !okT || t != math.Trunc(t) ||
		math.Abs(t) > 1<<53-1 || !okN || !okA || !okM {
		return dropFail("malformed")
	}
	ts := strconv.FormatInt(int64(t), 10)
	want := hex.EncodeToString(d.hmac(dropProtocol + "-op\n" + op + "\n" + ts + "\n" + nonce + "\n" + args))
	if subtle.ConstantTimeCompare([]byte(mac), []byte(want)) != 1 {
		return dropFail("refused")
	}
	if skew := now.Unix() - int64(t); skew > dropOpSkew || skew < -dropOpSkew {
		return dropFail("refused")
	}
	var am map[string]any
	if json.Unmarshal([]byte(args), &am) != nil || am == nil {
		return dropFail("malformed")
	}
	if k.Busy {
		return dropFail("busy")
	}
	for n, at := range d.nonces {
		if now.Sub(at) > dropNonceTTL {
			delete(d.nonces, n)
		}
	}
	if _, seen := d.nonces[nonce]; seen {
		return dropFail("refused")
	}
	d.nonces[nonce] = now
	return d.run(op, am, nonce, now)
}

func (d *dropInbox) own(v any) *dropFile {
	id, ok := v.(string)
	if !ok || !reDropID.MatchString(id) {
		return nil
	}
	for _, f := range d.files {
		if f.id == id && !f.trashed {
			return f
		}
	}
	return nil
}

func (d *dropInbox) live() []*dropFile {
	var out []*dropFile
	for _, f := range d.files {
		if !f.trashed {
			out = append(out, f)
		}
	}
	return out
}

func (d *dropInbox) run(op string, args map[string]any, nonce string, now time.Time) string {
	switch op {
	case "ping":
		if !dropExact(args) {
			return dropFail("malformed")
		}
		return dropAnswer(map[string]any{"ok": true, "p": dropProtocol, "m": hex.EncodeToString(d.hmac(dropProtocol + "-pong\n" + nonce))})
	case "list":
		after, okA := args["after"].(string)
		max, okM := dropInt(args["max"], 1, dropListMax)
		if !dropExact(args, "after", "max") || !okA || !okM {
			return dropFail("malformed")
		}
		d.sweep(now)
		live := d.live()
		start := 0
		if after != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(after, "c"))
			if err != nil || !strings.HasPrefix(after, "c") || n < 0 || n > len(live) {
				return dropFail("drive")
			}
			start = n
		}
		end := min(start+max, len(live))
		files := []map[string]any{}
		for _, f := range live[start:end] {
			files = append(files, map[string]any{"id": f.id, "name": f.name, "size": len(f.b), "t": f.created.Unix()})
		}
		var next any
		if end < len(live) {
			next = "c" + strconv.Itoa(end)
		}
		return dropAnswer(map[string]any{"ok": true, "files": files, "next": next})
	case "fetch":
		if !dropExact(args, "id") {
			return dropFail("malformed")
		}
		f := d.own(args["id"])
		if f == nil {
			return dropFail("not_found")
		}
		if len(f.b) > dropMaxB {
			return dropFail("too_large")
		}
		return dropAnswer(map[string]any{"ok": true, "b": f.b})
	case "delete":
		ids, ok := args["ids"].([]any)
		if !dropExact(args, "ids") || !ok || len(ids) > dropDeleteMax {
			return dropFail("malformed")
		}
		n := 0
		for _, id := range ids {
			if f := d.own(id); f != nil {
				f.trashed = true
				n++
			}
		}
		d.count = max(0, d.count-n)
		return dropAnswer(map[string]any{"ok": true, "n": n})
	case "revoke", "unrevoke":
		slot, ok := dropStr(args, "slot", reDropSlot)
		if !dropExact(args, "slot") || !ok {
			return dropFail("malformed")
		}
		var list []string
		for _, s := range d.revoked {
			if s != slot {
				list = append(list, s)
			}
		}
		if op == "revoke" {
			if len(list) >= dropMaxRevoked {
				return dropFail("full")
			}
			list = append(list, slot)
		}
		d.revoked = list
		return dropAnswer(map[string]any{"ok": true})
	case "sweep":
		if !dropExact(args) {
			return dropFail("malformed")
		}
		return dropAnswer(map[string]any{"ok": true, "n": d.sweep(now)})
	}
	return dropFail("malformed")
}

// sweep is Drop.gs sweep_: files older than 30 days trashed, day
// counters older than yesterday dropped, the file count recounted.
func (d *dropInbox) sweep(now time.Time) int {
	cutoff := now.Add(-dropKeepDays * 24 * time.Hour)
	n, kept := 0, 0
	for _, f := range d.files {
		if f.trashed {
			continue
		}
		if f.created.Before(cutoff) {
			f.trashed = true
			n++
		} else {
			kept++
		}
	}
	keep := map[string]bool{"q." + dropDay(now, 0): true, "q." + dropDay(now, -1): true}
	var drop []string
	for key := range d.counters {
		p := strings.SplitN(key, ".", 3)
		if len(p) < 2 || !keep[p[0]+"."+p[1]] {
			drop = append(drop, key)
		}
	}
	sort.Strings(drop)
	for _, key := range drop {
		delete(d.counters, key)
	}
	d.count = kept
	return n
}
