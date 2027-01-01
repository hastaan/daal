package bootstrap

// front_post.go — a POST to the field-test report inbox (an Apps Script
// web app) through Google's front (specs/field-test-v1.md §6.2).
//
// It follows front.go's fetch, with a body:
//
//	session   OpenAppsScriptPost: ONE connection. Fronted: dial
//	          www.google.com:443 (system DNS; the shipped front address
//	          only if the NAME did not resolve or the answer was forged,
//	          forged.go), uTLS Chrome hello, SNI www.google.com,
//	          certificate verified for that name, ALPN h2. Plain: the
//	          same with SNI and certificate name script.google.com.
//	request   (*PostSession).Post: HTTP/2 POST, :authority
//	          script.google.com, :path /macros/s/<id>/exec, a JSON body
//	          of at most AppsScriptPostMaxBody (h2mini.go: DATA frames
//	          under the peer's flow-control windows).
//	redirect  Apps Script answers 302: followed EXACTLY once, only to an
//	          https URL on script.googleusercontent.com (no port, no
//	          userinfo), as a GET on the SAME connection. A second
//	          redirect, or one anywhere else, ends the request.
//	answer    at most AppsScriptAnswerMax bytes; more is an error, never
//	          a truncation.
//
// PostAppsScript is one POST with front.go's fallback: fronted first;
// on a NETWORK failure (dial, TLS, HTTP/2 framing, a timeout) and a
// budget of 2, one plain attempt. An answer FROM Google is not retried.
// At most two connections.
//
// The URL, the body (slot, token, report bytes) and the answer are never
// logged and never put in an error.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	utls "github.com/metacubex/utls"
)

const (
	// AppsScriptPostMaxBody bounds one POST body: a 32 KiB report part
	// in base64 inside its JSON envelope fits (§6.1), and stays under
	// HTTP/2's 65 535-byte initial window.
	AppsScriptPostMaxBody = 48 << 10
	// AppsScriptAnswerMax bounds the inbox's answer.
	AppsScriptAnswerMax = 4 << 10
)

// reAppsScriptExec is the one URL shape a POST may go to: exactly
// https://script.google.com/macros/s/<id>/exec, no query, fragment,
// port or userinfo (bundle.FieldTestDropURLOK's shape).
var reAppsScriptExec = regexp.MustCompile(`^https://script\.google\.com/macros/s/[A-Za-z0-9_-]{20,120}/exec$`)

// AppsScriptExecURLOK reports whether u is a URL a POST may go to.
func AppsScriptExecURLOK(u string) bool { return reAppsScriptExec.MatchString(u) }

// postReadBudget bounds every byte read for one Post: two answers'
// bodies (the 302's and the final one), their header blocks, and the
// connection's own frames.
const postReadBudget = 2*AppsScriptAnswerMax + 4*h2MaxHeaderBlock + 64<<10

// PostTrace says how one connection (and its last request) went: the
// Leg of an upload record (specs/field-test-v1.md §5.5). Words:
//
//	Dial     ok|timeout|refused|reset|dns|unreachable|local_blocked|other ("" = no dial)
//	TLS      ok|alert|eof|reset|timeout|cert|alpn ("" = no hello);
//	         alert is any TLS failure that is not one of the others
//	Redirect ok|refused|none ("" = no request yet)
type PostTrace struct {
	Fronted  bool
	Dial     string
	DialMs   int
	TLS      string
	TLSMs    int
	HTTP     int // the last answer's status; 0 none
	Redirect string
	Ms       int // from the dial to the end of the last request
}

// PostSession is ONE connection to Google on which Posts go one after
// the other. Close it when done.
type PostSession struct {
	path   string
	c      *h2Client
	conn   net.Conn
	ctx    context.Context
	cancel context.CancelFunc
	close  func()
	start  time.Time
	trace  PostTrace

	mu     sync.Mutex
	broken bool // a failed request leaves the connection's state unknown
}

// ErrPostSessionBroken: a request on this session failed before; the
// session takes no more.
var ErrPostSessionBroken = errors.New("fetcher: the connection failed before")

// PostNetworkFailure reports whether err (from OpenAppsScriptPost or
// Post) is a failure of the NETWORK — dial, TLS, HTTP/2 framing, a
// timeout — after which a plain attempt is worth making. An answer from
// Google (a status, a refused redirect, an answer too long) is not.
func PostNetworkFailure(err error) bool {
	var ne *frontNetErr
	return err != nil && errors.As(err, &ne)
}

// OpenAppsScriptPost opens one connection for Posts to the Apps Script
// web app at rawURL (exactly https://script.google.com/macros/s/<id>/exec).
// fronted: SNI www.google.com (else script.google.com). timeout bounds
// the dial and the hello; ctx bounds the session's whole life (its end
// cuts the connection).
func OpenAppsScriptPost(ctx context.Context, rawURL string, dialer Dialer, timeout time.Duration, fronted bool, opts FrontOptions) (*PostSession, PostTrace, error) {
	tr := PostTrace{Fronted: fronted}
	if !reAppsScriptExec.MatchString(rawURL) {
		return nil, tr, errors.New("fetcher: not an Apps Script address")
	}
	path := strings.TrimPrefix(rawURL, "https://"+AppsScriptHost)
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if dialer == nil {
		dialer = NewDirectDialer(timeout)
	}
	if err := ctx.Err(); err != nil {
		return nil, tr, err
	}
	sni := AppsScriptHost
	if fronted {
		sni = GoogleFrontSNI
	}
	sctx, cancel := context.WithCancel(ctx)
	setup, setupCancel := context.WithTimeout(sctx, timeout)
	defer setupCancel()
	start := time.Now()
	c, closeConn, err := frontConnectTraced(sctx, setup, dialer, sni, opts, postReadBudget, &tr)
	tr.Ms = msSince(start)
	if err != nil {
		cancel()
		return nil, tr, err
	}
	s := &PostSession{
		path: path, c: c, conn: c.conn, ctx: sctx, cancel: cancel,
		close: closeConn, start: start, trace: tr,
	}
	return s, tr, nil
}

// Post sends body (at most AppsScriptPostMaxBody) and returns the
// inbox's answer (at most AppsScriptAnswerMax bytes) after the one
// allowed redirect. ctx bounds this request. The trace carries the
// session's dial and hello and this request's status and redirect.
// A non-200 final answer is ErrFrontRefused (the status is in the
// trace); a failed request breaks the session.
func (s *PostSession) Post(ctx context.Context, body []byte) ([]byte, PostTrace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tr := s.trace
	tr.HTTP, tr.Redirect = 0, ""
	defer func() { s.trace.Ms = msSince(s.start) }()
	if len(body) > AppsScriptPostMaxBody {
		return nil, tr, errors.New("fetcher: request body too large")
	}
	if s.broken {
		return nil, tr, ErrPostSessionBroken
	}
	if err := ctx.Err(); err != nil {
		return nil, tr, &frontNetErr{err}
	}
	if err := s.ctx.Err(); err != nil {
		return nil, tr, &frontNetErr{err}
	}
	// This request's bound: the earlier of ctx's and the session's.
	// Either one ending cuts the connection.
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	stopSess := context.AfterFunc(s.ctx, rcancel)
	defer stopSess()
	dl, _ := rctx.Deadline()
	if sdl, ok := s.ctx.Deadline(); ok && (dl.IsZero() || sdl.Before(dl)) {
		dl = sdl
	}
	_ = s.conn.SetDeadline(dl)
	stopReq := context.AfterFunc(rctx, func() { _ = s.conn.SetDeadline(time.Now()) })

	s.c.budget = postReadBudget
	answer, err := s.exchange(&tr, body)
	tr.Ms = msSince(s.start)

	if !stopReq() {
		// The request's context ended: the connection was cut.
		s.broken = true
	} else {
		sdl, _ := s.ctx.Deadline()
		_ = s.conn.SetDeadline(sdl)
		if s.ctx.Err() != nil {
			_ = s.conn.SetDeadline(time.Now())
		}
	}
	if err != nil {
		if PostNetworkFailure(err) || errors.Is(err, ErrResponseTooLarge) {
			s.broken = true
		}
		if rctx.Err() != nil && !errors.Is(err, ErrResponseTooLarge) && !errors.Is(err, ErrFrontRefused) {
			return nil, tr, &frontNetErr{fmt.Errorf("fetcher: %w", rctx.Err())}
		}
		return nil, tr, err
	}
	return answer, tr, nil
}

// exchange is the POST and, at most once, the redirect's GET.
func (s *PostSession) exchange(tr *PostTrace, body []byte) ([]byte, error) {
	resp, err := s.c.post(AppsScriptHost, s.path, body, AppsScriptAnswerMax)
	if err != nil {
		if errors.Is(err, ErrResponseTooLarge) {
			return nil, err
		}
		return nil, &frontNetErr{err}
	}
	tr.HTTP = resp.status
	tr.Redirect = "none"
	if resp.status >= 300 && resp.status < 400 {
		loc, _ := resp.header("location")
		p, rerr := allowedRedirect(loc)
		if rerr != nil {
			tr.Redirect = "refused"
			return nil, rerr
		}
		tr.Redirect = "ok"
		resp, err = s.c.get(AppsScriptRedirectHost, p, AppsScriptAnswerMax)
		if err != nil {
			if errors.Is(err, ErrResponseTooLarge) {
				return nil, err
			}
			return nil, &frontNetErr{err}
		}
		tr.HTTP = resp.status
		if resp.status >= 300 && resp.status < 400 {
			tr.Redirect = "refused"
			return nil, fmt.Errorf("%w: more than one redirect", ErrFrontRefused)
		}
	}
	if resp.status != 200 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrFrontRefused, resp.status)
	}
	if enc, ok := resp.header("content-encoding"); ok && !strings.EqualFold(enc, "identity") {
		return nil, fmt.Errorf("%w: encoded answer", ErrFrontRefused)
	}
	return resp.body, nil
}

// Close ends the session's connection.
func (s *PostSession) Close() {
	if s == nil {
		return
	}
	s.close()
	s.cancel()
}

// PostAppsScript is one POST of body to rawURL: fronted, and on a
// NETWORK failure with budget ≥ 2, one plain attempt. timeout bounds
// each attempt's dial and hello and its request; ctx bounds the whole.
// The traces are the fronted leg and, when one was made, the plain leg.
func PostAppsScript(ctx context.Context, rawURL string, body []byte, dialer Dialer, timeout time.Duration, budget int, opts FrontOptions) ([]byte, []PostTrace, error) {
	if !reAppsScriptExec.MatchString(rawURL) {
		return nil, nil, errors.New("fetcher: not an Apps Script address")
	}
	if len(body) > AppsScriptPostMaxBody {
		return nil, nil, errors.New("fetcher: request body too large")
	}
	if budget < 1 {
		return nil, nil, errors.New("fetcher: no connection left in the budget")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	var (
		traces []PostTrace
		last   error
	)
	for i, fronted := range []bool{true, false} {
		if i >= budget {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, traces, err
		}
		if dl, ok := ctx.Deadline(); ok && !time.Now().Before(dl) {
			return nil, traces, context.DeadlineExceeded
		}
		answer, tr, err := postOnce(ctx, rawURL, body, dialer, timeout, fronted, opts)
		traces = append(traces, tr)
		if err == nil {
			return answer, traces, nil
		}
		last = err
		if !PostNetworkFailure(err) {
			return nil, traces, err
		}
	}
	return nil, traces, last
}

func postOnce(ctx context.Context, rawURL string, body []byte, dialer Dialer, timeout time.Duration, fronted bool, opts FrontOptions) ([]byte, PostTrace, error) {
	actx, cancel := context.WithTimeout(ctx, 2*timeout)
	defer cancel()
	s, tr, err := OpenAppsScriptPost(actx, rawURL, dialer, timeout, fronted, opts)
	if err != nil {
		return nil, tr, err
	}
	defer s.Close()
	pctx, pcancel := context.WithTimeout(actx, timeout)
	defer pcancel()
	return s.Post(pctx, body)
}

func msSince(t time.Time) int {
	ms := time.Since(t).Milliseconds()
	if ms < 0 {
		return 0
	}
	return int(ms)
}

// classifyDialErr is the dial's word for a trace.
func classifyDialErr(err error) string {
	if err == nil {
		return "ok"
	}
	var (
		dnsErr *net.DNSError
		ne     net.Error
	)
	switch {
	case errors.As(err, &dnsErr):
		return "dns"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "reset"
	case errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return "local_blocked"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "unreachable"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	}
	return "other"
}

// classifyTLSErr is the hello's word for a trace.
func classifyTLSErr(err error) string {
	if err == nil {
		return "ok"
	}
	var (
		ne net.Error
		oe *net.OpError
	)
	switch {
	case errors.As(err, &oe) && oe.Op == "remote error":
		return "alert"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "reset"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case isCertErr(err):
		return "cert"
	}
	return "alert"
}

// isCertErr: the server's certificate did not verify for the name.
func isCertErr(err error) bool {
	var cve *utls.CertificateVerificationError
	if errors.As(err, &cve) {
		return true
	}
	return strings.Contains(err.Error(), "x509:")
}
