package bootstrap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeInbox is a local stand-in for Google's front in front of the
// report inbox: POST /macros/s/<id>/exec on script.google.com answers
// 302 to script.googleusercontent.com, whose GET carries the answer
// (the shape of Apps Script's doPost). Same certificate and dialer
// helpers as front_test.go.
type fakeInbox struct {
	srv  *httptest.Server
	pool *x509.CertPool

	mu sync.Mutex
	// Knobs.
	answer     string
	status     int    // the final answer's status; 0 = 200
	postStatus int    // the POST's own status; 0 = the 302
	location   string // replaces the redirect target
	redirects  int    // redirects in a row (default 1)
	blockFront bool
	blockPlain bool
	noH2       bool
	slowRead   time.Duration // the handler waits before reading the body
	// Observations.
	snis    []string
	calls   []string // "METHOD host path"
	remotes []string
	bodies  [][]byte
	ctypes  []string
}

func newFakeInbox(t *testing.T, perStreamWindow int) *fakeInbox {
	t.Helper()
	f := &fakeInbox{answer: `{"ok":true}`, redirects: 1}
	cert, pool := fakeGoogleCert(t)
	f.pool = pool
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(f.serve))
	f.srv.EnableHTTP2 = true
	if perStreamWindow > 0 {
		f.srv.Config.HTTP2 = &http.HTTP2Config{MaxReceiveBufferPerStream: perStreamWindow}
	}
	f.srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.snis = append(f.snis, h.ServerName)
			if (h.ServerName == GoogleFrontSNI && f.blockFront) || (h.ServerName != GoogleFrontSNI && f.blockPlain) {
				return nil, errors.New("cut")
			}
			if f.noH2 {
				return &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"http/1.1"}}, nil
			}
			return nil, nil
		},
	}
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeInbox) opts() FrontOptions {
	return FrontOptions{RootCAs: f.pool}
}

func (f *fakeInbox) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	slow := f.slowRead
	f.mu.Unlock()
	if slow > 0 {
		time.Sleep(slow)
	}
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.Host+" "+r.URL.RequestURI())
	f.remotes = append(f.remotes, r.RemoteAddr)
	f.bodies = append(f.bodies, body)
	f.ctypes = append(f.ctypes, r.Header.Get("Content-Type"))
	answer, status, postStatus, loc, redirects := f.answer, f.status, f.postStatus, f.location, f.redirects
	f.mu.Unlock()
	switch r.Host {
	case "script.google.com":
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/macros/s/") {
			http.NotFound(w, r)
			return
		}
		if postStatus != 0 {
			w.WriteHeader(postStatus)
			_, _ = io.WriteString(w, answer)
			return
		}
		if loc == "" {
			loc = "https://script.googleusercontent.com/macros/echo?user_content_key=abc&lib=x"
		}
		http.Redirect(w, r, loc, http.StatusFound)
	case "script.googleusercontent.com":
		if r.Method != http.MethodGet {
			http.Error(w, "method", 405)
			return
		}
		n := strings.Count(r.URL.RawQuery, "hop")
		if n+1 < redirects {
			http.Redirect(w, r, "https://script.googleusercontent.com/macros/echo?hop"+strings.Repeat("hop", n+1), http.StatusFound)
			return
		}
		if status == 0 {
			status = 200
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	default:
		http.NotFound(w, r)
	}
}

const testInboxURL = "https://script.google.com/macros/s/AKfycbTEST0000000000000001/exec"

func testPostBody(n int) []byte {
	return []byte(`{"v":1,"s":"AAAAAAAAAAA","k":"SECRETSECRETSECRETSECR","r":"rrrrrrrrrrrrrrrr","i":1,"n":1,"b":"` + strings.Repeat("Q", n) + `"}`)
}

func (f *fakeInbox) dialer() *frontDialer {
	return &frontDialer{target: f.srv.Listener.Addr().String()}
}

func noLeak(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	for _, s := range []string{"AKfycb", "SECRET", "QQQQ", "user_content_key"} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("the error carries %q: %v", s, err)
		}
	}
}

// A POST lands and the 302 is followed once, as a GET, on the SAME
// connection; a second Post on the session reuses it.
func TestPostAppsScript_LandsAndFollowsOneRedirectOnSameConnection(t *testing.T) {
	f := newFakeInbox(t, 0)
	d := f.dialer()
	s, tr, err := OpenAppsScriptPost(context.Background(), testInboxURL, d, 5*time.Second, true, f.opts())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !tr.Fronted || tr.Dial != "ok" || tr.TLS != "ok" {
		t.Fatalf("open trace %+v", tr)
	}
	body := testPostBody(40000)
	for i := 0; i < 2; i++ {
		ans, tr, err := s.Post(context.Background(), body)
		if err != nil {
			t.Fatal(err)
		}
		if string(ans) != `{"ok":true}` || tr.HTTP != 200 || tr.Redirect != "ok" {
			t.Fatalf("answer %q, trace %+v", ans, tr)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	want := []string{
		"POST script.google.com /macros/s/AKfycbTEST0000000000000001/exec",
		"GET script.googleusercontent.com /macros/echo?user_content_key=abc&lib=x",
	}
	if fmt.Sprint(f.calls) != fmt.Sprint(append(want, want...)) {
		t.Fatalf("calls %v", f.calls)
	}
	for i := range f.remotes {
		if f.remotes[i] != f.remotes[0] {
			t.Fatalf("requests on more than one connection: %v", f.remotes)
		}
	}
	if string(f.bodies[0]) != string(body) || f.ctypes[0] != "application/json" {
		t.Fatalf("the body did not land whole (%d bytes, %q)", len(f.bodies[0]), f.ctypes[0])
	}
	if len(f.snis) != 1 || f.snis[0] != GoogleFrontSNI || fmt.Sprint(d.addrs) != "[www.google.com:443]" {
		t.Fatalf("SNIs %v, dials %v", f.snis, d.addrs)
	}
}

// Against a real HTTP/2 server whose per-stream window is 16 KiB and
// whose handler reads late, a full 48 KiB body still lands (the
// server's WINDOW_UPDATEs are honoured).
func TestPostAppsScript_SmallServerWindow(t *testing.T) {
	f := newFakeInbox(t, 16<<10)
	f.slowRead = 200 * time.Millisecond
	body := testPostBody(AppsScriptPostMaxBody - 200)
	if len(body) > AppsScriptPostMaxBody {
		t.Fatalf("test body %d", len(body))
	}
	ans, traces, err := PostAppsScript(context.Background(), testInboxURL, body, f.dialer(), 5*time.Second, 2, f.opts())
	if err != nil {
		t.Fatal(err)
	}
	if string(ans) != `{"ok":true}` || len(traces) != 1 {
		t.Fatalf("answer %q, traces %+v", ans, traces)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(f.bodies[0]) != string(body) {
		t.Fatalf("the server got %d bytes of %d", len(f.bodies[0]), len(body))
	}
}

func TestPostAppsScript_SecondRedirectRefused(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.redirects = 2
	_, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
	if !errors.Is(err, ErrFrontRefused) || PostNetworkFailure(err) {
		t.Fatalf("got %v", err)
	}
	noLeak(t, err)
	if len(traces) != 1 || traces[0].Redirect != "refused" {
		t.Fatalf("traces %+v", traces)
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls %v", f.calls)
	}
}

func TestPostAppsScript_ForeignRedirectRefused(t *testing.T) {
	for _, loc := range []string{
		"https://evil.example/macros/echo?x=1",
		"http://script.googleusercontent.com/macros/echo",
		"https://script.googleusercontent.com:8443/macros/echo",
		"https://user@script.googleusercontent.com/macros/echo",
		"https://script.googleusercontent.com.evil.example/x",
	} {
		f := newFakeInbox(t, 0)
		f.location = loc
		_, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
		if !errors.Is(err, ErrFrontRefused) {
			t.Fatalf("%q: got %v", loc, err)
		}
		noLeak(t, err)
		if len(traces) != 1 || traces[0].Redirect != "refused" || traces[0].HTTP != 302 || len(f.calls) != 1 {
			t.Fatalf("%q: traces %+v, calls %v", loc, traces, f.calls)
		}
	}
}

// A front that does not speak HTTP/2 is not the front: nothing is sent
// over HTTP/1.1, and (a network failure) one plain attempt follows.
func TestPostAppsScript_NoH2Refused(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.noH2 = true
	_, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
	if err == nil || !PostNetworkFailure(err) {
		t.Fatalf("got %v", err)
	}
	if len(traces) != 2 || traces[0].TLS != "alpn" || traces[1].TLS != "alpn" {
		t.Fatalf("traces %+v", traces)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a request went over HTTP/1.1: %v", f.calls)
	}
}

func TestPostAppsScript_AnswerBound(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.answer = strings.Repeat("x", AppsScriptAnswerMax)
	ans, _, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
	if err != nil || len(ans) != AppsScriptAnswerMax {
		t.Fatalf("an answer of exactly the bound: %v (%d)", err, len(ans))
	}
	f.answer = strings.Repeat("x", AppsScriptAnswerMax+1)
	ans, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
	if !errors.Is(err, ErrResponseTooLarge) || ans != nil {
		t.Fatalf("an answer over the bound: %v", err)
	}
	if len(traces) != 1 {
		t.Fatalf("an oversized answer was retried: %d", len(traces))
	}
}

// A network failure of the fronted connection: one plain attempt, SNI
// script.google.com. With a budget of 1: none.
func TestPostAppsScript_PlainOnlyAfterNetworkFailure(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.blockFront = true
	d := f.dialer()
	ans, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), d, 5*time.Second, 2, f.opts())
	if err != nil || string(ans) != `{"ok":true}` {
		t.Fatalf("got %v %q", err, ans)
	}
	if len(traces) != 2 || !traces[0].Fronted || traces[1].Fronted || traces[0].TLS == "ok" || traces[1].TLS != "ok" {
		t.Fatalf("traces %+v", traces)
	}
	if fmt.Sprint(d.addrs) != "[www.google.com:443 script.google.com:443]" || fmt.Sprint(f.snis) != "[www.google.com script.google.com]" {
		t.Fatalf("dials %v, SNIs %v", d.addrs, f.snis)
	}

	f2 := newFakeInbox(t, 0)
	f2.blockFront = true
	d2 := f2.dialer()
	_, traces, err = PostAppsScript(context.Background(), testInboxURL, testPostBody(10), d2, 5*time.Second, 1, f2.opts())
	if err == nil || len(traces) != 1 || len(d2.addrs) != 1 {
		t.Fatalf("budget 1: %v, traces %+v, dials %v", err, traces, d2.addrs)
	}
	noLeak(t, err)

	// Both cut: two connections, never a third.
	f3 := newFakeInbox(t, 0)
	f3.blockFront, f3.blockPlain = true, true
	d3 := f3.dialer()
	_, traces, err = PostAppsScript(context.Background(), testInboxURL, testPostBody(10), d3, 5*time.Second, 2, f3.opts())
	if err == nil || len(traces) != 2 || len(d3.addrs) != 2 {
		t.Fatalf("both cut: %v, traces %d, dials %v", err, len(traces), d3.addrs)
	}
	noLeak(t, err)
}

// An answer FROM Google (a status) is not retried on the plain route.
func TestPostAppsScript_HTTPAnswerNotRetried(t *testing.T) {
	for _, tc := range []struct{ status, postStatus int }{{500, 0}, {0, 413}, {0, 404}} {
		f := newFakeInbox(t, 0)
		f.status, f.postStatus = tc.status, tc.postStatus
		d := f.dialer()
		_, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), d, 5*time.Second, 2, f.opts())
		if !errors.Is(err, ErrFrontRefused) || PostNetworkFailure(err) {
			t.Fatalf("%+v: got %v", tc, err)
		}
		want := tc.status + tc.postStatus
		if len(traces) != 1 || len(d.addrs) != 1 || traces[0].HTTP != want {
			t.Fatalf("%+v: traces %+v, dials %v", tc, traces, d.addrs)
		}
	}
}

// A 200 straight from the POST (no redirect) is the answer.
func TestPostAppsScript_DirectAnswer(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.postStatus = 200
	ans, traces, err := PostAppsScript(context.Background(), testInboxURL, testPostBody(10), f.dialer(), 5*time.Second, 2, f.opts())
	if err != nil || string(ans) != `{"ok":true}` || traces[0].Redirect != "none" {
		t.Fatalf("got %v %q %+v", err, ans, traces)
	}
}

func TestPostAppsScript_RefusesOtherURLsAndBigBodies(t *testing.T) {
	for _, u := range []string{
		"https://example.com/macros/s/AKfycbTEST0000000000000001/exec",
		"http://script.google.com/macros/s/AKfycbTEST0000000000000001/exec",
		"https://script.google.com:444/macros/s/AKfycbTEST0000000000000001/exec",
		"https://u:p@script.google.com/macros/s/AKfycbTEST0000000000000001/exec",
		"https://script.google.com/macros/s/AKfycbTEST0000000000000001/exec?k=1",
		"https://script.google.com/macros/s/short/exec",
		"https://script.google.com/a/macros/s/AKfycbTEST0000000000000001/exec",
	} {
		d := &frontDialer{target: "127.0.0.1:1"}
		if _, _, err := PostAppsScript(context.Background(), u, []byte("{}"), d, time.Second, 2, FrontOptions{}); err == nil {
			t.Fatalf("%s accepted", u)
		}
		if _, _, err := OpenAppsScriptPost(context.Background(), u, d, time.Second, true, FrontOptions{}); err == nil {
			t.Fatalf("%s opened", u)
		}
		if len(d.addrs) != 0 {
			t.Fatalf("%s dialled", u)
		}
	}
	d := &frontDialer{target: "127.0.0.1:1"}
	if _, _, err := PostAppsScript(context.Background(), testInboxURL, make([]byte, AppsScriptPostMaxBody+1), d, time.Second, 2, FrontOptions{}); err == nil || len(d.addrs) != 0 {
		t.Fatalf("an oversized body: %v, dials %v", err, d.addrs)
	}
}

// A Post whose context ends mid-request returns promptly and breaks the
// session; the session's own end does the same.
func TestPostSession_ContextEnds(t *testing.T) {
	f := newFakeInbox(t, 0)
	f.slowRead = 2 * time.Second
	s, _, err := OpenAppsScriptPost(context.Background(), testInboxURL, f.dialer(), 5*time.Second, true, f.opts())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err = s.Post(ctx, testPostBody(10))
	if err == nil || !PostNetworkFailure(err) || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
	noLeak(t, err)
	if _, _, err := s.Post(context.Background(), testPostBody(10)); !errors.Is(err, ErrPostSessionBroken) {
		t.Fatalf("a broken session took another request: %v", err)
	}

	sctx, scancel := context.WithCancel(context.Background())
	s2, _, err := OpenAppsScriptPost(sctx, testInboxURL, f.dialer(), 5*time.Second, true, f.opts())
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	time.AfterFunc(200*time.Millisecond, scancel)
	start = time.Now()
	if _, _, err := s2.Post(context.Background(), testPostBody(10)); err == nil || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("the session's end did not cut the request: %v after %v", err, time.Since(start))
	}
}

// The trace's words for a dial that fails.
func TestClassifyDialAndTLS(t *testing.T) {
	d := &frontDialer{target: "127.0.0.1:1"} // nothing listens: refused
	_, tr, err := OpenAppsScriptPost(context.Background(), testInboxURL, d, time.Second, true, FrontOptions{})
	if err == nil || tr.Dial != "refused" || tr.TLS != "" {
		t.Fatalf("got %v, trace %+v", err, tr)
	}
	d = &frontDialer{noDNS: map[string]bool{"script.google.com": true}}
	_, tr, _ = OpenAppsScriptPost(context.Background(), testInboxURL, d, time.Second, false, FrontOptions{FrontAddrs: []string{}})
	if tr.Dial != "dns" {
		t.Fatalf("a name that did not resolve: %+v", tr)
	}
	// A certificate no root vouches for.
	f := newFakeInbox(t, 0)
	_, tr, err = OpenAppsScriptPost(context.Background(), testInboxURL, f.dialer(), 5*time.Second, true, FrontOptions{})
	if err == nil || tr.Dial != "ok" || tr.TLS != "cert" {
		t.Fatalf("an untrusted certificate: %v, trace %+v", err, tr)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a request went out: %v", f.calls)
	}
}
