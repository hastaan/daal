// Package reportdroptest is a fake report inbox for tests: the Apps
// Script web app of Drop.gs, run in Go on one TLS listener that answers
// for script.google.com and script.googleusercontent.com, with Google's
// 302 between them. Nothing here reaches the network; no shipped program
// imports it (publisher/deploy/opsec_test.go lets it use net/http as a
// test fake).
//
// The drop key is read out of the script text that was "pasted"
// (Deploy), so a test proves what Daal would deploy. The rules are those
// of specs/field-test-v1.md §7.2–§7.3, in the script's order.
package reportdroptest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"daal/publisher/deploy/reportdrop"
)

// Names the fake answers for.
var Names = []string{"script.google.com", "script.googleusercontent.com", "www.google.com"}

// Limits of Drop.gs.
const (
	SlotPartsDay = 160
	SlotBytesDay = 6 * 1024 * 1024
	AllPartsDay  = 2000
	AllBytesDay  = 64 * 1024 * 1024
	MaxFiles     = 20000
	MaxRevoked   = 200
	KeepDays     = 30
)

// Fake is one fake Google with any number of deployed inboxes.
type Fake struct {
	srv  *httptest.Server
	pool *x509.CertPool

	mu sync.Mutex
	// Knobs.
	Down        bool             // every connection fails (unreachable)
	DriveFail   bool             // Drive refuses to create files ("drive")
	ReadCorrupt bool             // fetch hands back other content
	SignInWall  bool             // web apps answer with an HTML sign-in page
	FailAfter   int              // nonzero: this many more POSTs are answered, then the connection drops (unreachable)
	Busy        bool             // the script lock is never free ("busy")
	RedirectTo  string           // nonzero: the 302 leads to this host instead of script.googleusercontent.com
	Now         func() time.Time // the script's clock (time.Now when nil)

	// Observations.
	Posts  int // POSTs that reached a deployed web app
	apps   map[string]*inbox
	echo   map[string]echoed
	nextID int
}

type echoed struct {
	status      int
	contentType string
	body        string
}

type inbox struct {
	key      []byte
	stranger bool // a web app that is not the inbox
	files    []*file
	revoked  []string
	counters map[string][2]int // "q.<day>" / "q.<day>.<slot>" → parts, bytes
	count    int               // Script Properties "files"
	nonces   map[string]time.Time
}

type file struct {
	id, name, b string
	created     time.Time
	trashed     bool
}

// New starts a fake. Close it when done.
func New() *Fake {
	f := &Fake{apps: map[string]*inbox{}, echo: map[string]echoed{}}
	cert, pool := selfSigned()
	f.pool = pool
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.srv.EnableHTTP2 = true
	f.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	f.srv.StartTLS()
	return f
}

// Close stops the fake.
func (f *Fake) Close() { f.srv.Close() }

// Network is a reportdrop.Network that reaches this fake.
func (f *Fake) Network() reportdrop.Network {
	return reportdrop.Network{
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			f.mu.Lock()
			down := f.Down
			f.mu.Unlock()
			if down {
				return nil, errors.New("fake: network down")
			}
			var d net.Dialer
			return d.DialContext(ctx, network, f.srv.Listener.Addr().String())
		},
		RootCAs: f.pool,
		Timeout: 10 * time.Second,
	}
}

func (f *Fake) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Fake) newID(prefix string, n int) string {
	f.nextID++
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b) + strconv.Itoa(f.nextID)
}

// Deploy is the owner pasting a script and deploying it as a web app:
// it returns the /exec address. The script must carry a drop key.
func (f *Fake) Deploy(code string) (string, error) {
	key, err := reportdrop.KeyFromScript(code)
	if err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.newID("AKfy", 30)
	f.apps[id] = &inbox{key: key, counters: map[string][2]int{}, nonces: map[string]time.Time{}}
	return "https://script.google.com/macros/s/" + id + "/exec", nil
}

// DeployStranger deploys a web app that is not the inbox (it answers
// every POST like the update channel's script refusing it).
func (f *Fake) DeployStranger() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.newID("AKfy", 30)
	f.apps[id] = &inbox{stranger: true}
	return "https://script.google.com/macros/s/" + id + "/exec"
}

func (f *Fake) app(execURL string) *inbox {
	id := strings.TrimSuffix(strings.TrimPrefix(execURL, "https://script.google.com/macros/s/"), "/exec")
	return f.apps[id]
}

// Files lists the inbox's live (not trashed) files.
func (f *Fake) Files(execURL string) []reportdrop.File {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []reportdrop.File
	if a := f.app(execURL); a != nil {
		for _, x := range a.files {
			if !x.trashed {
				out = append(out, reportdrop.File{ID: x.id, Name: x.name, Size: int64(len(x.b)), T: x.created.Unix()})
			}
		}
	}
	return out
}

// Content is a live file's stored text (the part's base64).
func (f *Fake) Content(execURL, id string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.app(execURL); a != nil {
		for _, x := range a.files {
			if x.id == id && !x.trashed {
				return x.b, true
			}
		}
	}
	return "", false
}

// Revoked is the inbox's revoked list.
func (f *Fake) Revoked(execURL string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.app(execURL); a != nil {
		return append([]string(nil), a.revoked...)
	}
	return nil
}

// Age moves every file's creation time back by d (to test the sweep).
func (f *Fake) Age(execURL string, d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.app(execURL); a != nil {
		for _, x := range a.files {
			x.created = x.created.Add(-d)
		}
	}
}

// Counter is the Script Properties "files" counter.
func (f *Fake) Counter(execURL string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a := f.app(execURL); a != nil {
		return a.count
	}
	return 0
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Host {
	case "script.google.com":
		if f.FailAfter < 0 {
			panic(http.ErrAbortHandler)
		}
		if f.FailAfter > 0 {
			if f.FailAfter--; f.FailAfter == 0 {
				f.FailAfter = -1
			}
		}
		f.exec(w, r, body)
	case "script.googleusercontent.com":
		key := r.URL.Query().Get("user_content_key")
		out, ok := f.echo[key]
		if !ok || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		delete(f.echo, key)
		w.Header().Set("Content-Type", out.contentType)
		w.WriteHeader(out.status)
		_, _ = io.WriteString(w, out.body)
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) exec(w http.ResponseWriter, r *http.Request, body []byte) {
	const pre, suf = "/macros/s/", "/exec"
	if !strings.HasPrefix(r.URL.Path, pre) || !strings.HasSuffix(r.URL.Path, suf) {
		http.NotFound(w, r)
		return
	}
	a, ok := f.apps[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, pre), suf)]
	if !ok {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(404)
		_, _ = io.WriteString(w, "<html><body>Sorry, unable to open the file at this time.</body></html>")
		return
	}
	var out echoed
	switch {
	case f.SignInWall:
		out = echoed{200, "text/html", "<html><body>Sign in - Google Accounts</body></html>"}
	case r.Method == http.MethodGet:
		out = echoed{200, "text/plain", "Nothing here."}
	case r.Method == http.MethodPost && a.stranger:
		f.Posts++
		out = echoed{200, "application/json", `{"ok":false,"error":"malformed"}`}
	case r.Method == http.MethodPost:
		f.Posts++
		out = echoed{200, "application/json", f.doPost(a, string(body))}
	default:
		http.Error(w, "method", 405)
		return
	}
	key := f.newID("echo", 8)
	f.echo[key] = out
	host := "script.googleusercontent.com"
	if f.RedirectTo != "" {
		host = f.RedirectTo
	}
	http.Redirect(w, r, "https://"+host+"/macros/echo?user_content_key="+key, http.StatusFound)
}

func answer(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func fail(word string) string { return answer(map[string]any{"ok": false, "error": word}) }

var (
	slotRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	tokRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	ridRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	nonceRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
	macRe   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	b64Re   = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
	idRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{10,128}$`)
)

func exactKeys(m map[string]any, keys ...string) bool {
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

func str(m map[string]any, k string, re *regexp.Regexp) (string, bool) {
	s, ok := m[k].(string)
	if !ok || (re != nil && !re.MatchString(s)) {
		return "", false
	}
	return s, true
}

// smallInt is a JSON number that is a safe integer in [lo, hi].
func smallInt(v any, lo, hi int) (int, bool) {
	x, ok := v.(float64)
	if !ok || x != float64(int64(x)) || x < float64(lo) || x > float64(hi) {
		return 0, false
	}
	return int(x), true
}

func day(t time.Time, offset int) string {
	return t.UTC().AddDate(0, 0, offset).Format("20060102")
}

// doPost is Drop.gs doPost.
func (f *Fake) doPost(a *inbox, raw string) string {
	if len(raw) > reportdrop.MaxBody {
		return fail(reportdrop.AnsTooLarge)
	}
	var req map[string]any
	if err := json.Unmarshal([]byte(raw), &req); err != nil || req == nil {
		return fail(reportdrop.AnsMalformed)
	}
	if _, isOp := req["op"]; isOp {
		return f.op(a, req)
	}
	return f.upload(a, req)
}

func (f *Fake) upload(a *inbox, req map[string]any) string {
	if !exactKeys(req, "v", "s", "k", "r", "i", "n", "b") {
		return fail(reportdrop.AnsMalformed)
	}
	v, okV := smallInt(req["v"], 1, 1)
	s, okS := str(req, "s", slotRe)
	k, okK := str(req, "k", tokRe)
	_, okR := str(req, "r", ridRe)
	n, okN := smallInt(req["n"], 1, reportdrop.MaxParts)
	i, okI := smallInt(req["i"], 1, n)
	b, okB := str(req, "b", b64Re)
	if !okV || v != 1 || !okS || !okK || !okR || !okN || !okI || !okB || len(b) > reportdrop.MaxB {
		return fail(reportdrop.AnsMalformed)
	}
	if !hmac.Equal([]byte(k), []byte(reportdrop.Token(a.key, s))) {
		return fail(reportdrop.AnsRefused)
	}
	for _, r := range a.revoked {
		if r == s {
			return fail(reportdrop.AnsRevoked)
		}
	}
	if f.Busy {
		return fail(reportdrop.AnsBusy)
	}
	now := f.now()
	d := day(now, 0)
	slotKey, allKey := "q."+d+"."+s, "q."+d
	sc, ac := a.counters[slotKey], a.counters[allKey]
	size := len(b)
	if sc[0]+1 > SlotPartsDay || sc[1]+size > SlotBytesDay {
		return fail(reportdrop.AnsQuota)
	}
	if ac[0]+1 > AllPartsDay || ac[1]+size > AllBytesDay || a.count+1 > MaxFiles {
		return fail(reportdrop.AnsFull)
	}
	if f.DriveFail {
		return fail(reportdrop.AnsDrive)
	}
	suffix := make([]byte, 6)
	_, _ = rand.Read(suffix)
	for j := range suffix {
		suffix[j] = "abcdefghijklmnopqrstuvwxyz234567"[suffix[j]&31]
	}
	name := fmt.Sprintf("%s.%s.%d.%d.%s", s, req["r"].(string), i, n, suffix)
	a.files = append(a.files, &file{id: f.newID("1f", 18), name: name, b: b, created: now})
	a.counters[slotKey] = [2]int{sc[0] + 1, sc[1] + size}
	a.counters[allKey] = [2]int{ac[0] + 1, ac[1] + size}
	a.count++
	return answer(map[string]any{"ok": true})
}

func (f *Fake) op(a *inbox, req map[string]any) string {
	if !exactKeys(req, "op", "t", "nonce", "a", "mac") {
		return fail(reportdrop.AnsMalformed)
	}
	op, okOp := req["op"].(string)
	tf, okT := req["t"].(float64)
	nonce, okN := str(req, "nonce", nonceRe)
	args, okA := req["a"].(string)
	mac, okM := str(req, "mac", macRe)
	known := false
	for _, o := range reportdrop.Ops {
		known = known || o == op
	}
	if !okOp || !known || !okT || tf != float64(int64(tf)) || !okN || !okA || !okM {
		return fail(reportdrop.AnsMalformed)
	}
	r := reportdrop.OpRequest{Op: op, T: int64(tf), Nonce: nonce, A: args, MAC: mac}
	if err := reportdrop.VerifyOp(a.key, r, f.now()); err != nil {
		if errors.Is(err, reportdrop.ErrOpRefused) {
			return fail(reportdrop.AnsRefused)
		}
		return fail(reportdrop.AnsMalformed)
	}
	var am map[string]any
	if err := json.Unmarshal([]byte(args), &am); err != nil || am == nil {
		return fail(reportdrop.AnsMalformed)
	}
	if f.Busy {
		return fail(reportdrop.AnsBusy)
	}
	now := f.now()
	for k, at := range a.nonces {
		if now.Sub(at) > reportdrop.NonceTTL {
			delete(a.nonces, k)
		}
	}
	if _, seen := a.nonces[nonce]; seen {
		return fail(reportdrop.AnsRefused)
	}
	a.nonces[nonce] = now
	return f.run(a, op, am, nonce)
}

func (f *Fake) own(a *inbox, v any) *file {
	id, ok := v.(string)
	if !ok || !idRe.MatchString(id) {
		return nil
	}
	for _, x := range a.files {
		if x.id == id && !x.trashed {
			return x
		}
	}
	return nil
}

func (f *Fake) run(a *inbox, op string, args map[string]any, nonce string) string {
	switch op {
	case reportdrop.OpPing:
		if !exactKeys(args) {
			return fail(reportdrop.AnsMalformed)
		}
		return answer(map[string]any{"ok": true, "p": reportdrop.Protocol, "m": reportdrop.PongMAC(a.key, nonce)})
	case reportdrop.OpList:
		after, okA := args["after"].(string)
		max, okM := smallInt(args["max"], 1, reportdrop.ListMax)
		if !exactKeys(args, "after", "max") || !okA || !okM {
			return fail(reportdrop.AnsMalformed)
		}
		if after == "" {
			// Drop.gs sweeps on a listing's first page only (and at most
			// once an hour; the fake sweeps on every first page).
			f.sweep(a)
		}
		var live []*file
		for _, x := range a.files {
			if !x.trashed {
				live = append(live, x)
			}
		}
		start := 0
		if after != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(after, "c"))
			if err != nil || !strings.HasPrefix(after, "c") || n < 0 || n > len(live) {
				return fail(reportdrop.AnsDrive)
			}
			start = n
		}
		end := min(start+max, len(live))
		out := []map[string]any{}
		for _, x := range live[start:end] {
			out = append(out, map[string]any{"id": x.id, "name": x.name, "size": len(x.b), "t": x.created.Unix()})
		}
		var next any
		if end < len(live) {
			next = "c" + strconv.Itoa(end)
		}
		return answer(map[string]any{"ok": true, "files": out, "next": next})
	case reportdrop.OpFetch:
		if !exactKeys(args, "id") {
			return fail(reportdrop.AnsMalformed)
		}
		x := f.own(a, args["id"])
		if x == nil {
			return fail(reportdrop.AnsNotFound)
		}
		b := x.b
		if f.ReadCorrupt {
			b = base64.StdEncoding.EncodeToString([]byte("not what was stored"))
		}
		return answer(map[string]any{"ok": true, "b": b})
	case reportdrop.OpDelete:
		ids, ok := args["ids"].([]any)
		if !exactKeys(args, "ids") || !ok || len(ids) > reportdrop.DeleteMax {
			return fail(reportdrop.AnsMalformed)
		}
		n := 0
		for _, id := range ids {
			if x := f.own(a, id); x != nil {
				x.trashed = true
				n++
			}
		}
		a.count = max(0, a.count-n)
		return answer(map[string]any{"ok": true, "n": n})
	case reportdrop.OpRevoke, reportdrop.OpUnrevoke:
		slot, ok := str(args, "slot", slotRe)
		if !exactKeys(args, "slot") || !ok {
			return fail(reportdrop.AnsMalformed)
		}
		var list []string
		for _, s := range a.revoked {
			if s != slot {
				list = append(list, s)
			}
		}
		if op == reportdrop.OpRevoke {
			if len(list) >= MaxRevoked {
				return fail(reportdrop.AnsFull)
			}
			list = append(list, slot)
		}
		a.revoked = list
		return answer(map[string]any{"ok": true})
	case reportdrop.OpSweep:
		if !exactKeys(args) {
			return fail(reportdrop.AnsMalformed)
		}
		return answer(map[string]any{"ok": true, "n": f.sweep(a)})
	}
	return fail(reportdrop.AnsMalformed)
}

// sweep is Drop.gs sweep_.
func (f *Fake) sweep(a *inbox) int {
	now := f.now()
	cutoff := now.Add(-KeepDays * 24 * time.Hour)
	n, kept := 0, 0
	for _, x := range a.files {
		if x.trashed {
			continue
		}
		if x.created.Before(cutoff) {
			x.trashed = true
			n++
		} else {
			kept++
		}
	}
	keep := map[string]bool{"q." + day(now, 0): true, "q." + day(now, -1): true}
	var drop []string
	for k := range a.counters {
		parts := strings.SplitN(k, ".", 3)
		if !keep[parts[0]+"."+parts[1]] {
			drop = append(drop, k)
		}
	}
	sort.Strings(drop)
	for _, k := range drop {
		delete(a.counters, k)
	}
	a.count = kept
	return n
}

// Counters is a copy of the day counters (for tests).
func (f *Fake) Counters(execURL string) map[string][2]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][2]int{}
	if a := f.app(execURL); a != nil {
		for k, v := range a.counters {
			out[k] = v
		}
	}
	return out
}

func selfSigned() (tls.Certificate, *x509.CertPool) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "fake google"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		DNSNames:              Names,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}
