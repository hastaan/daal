package reportdrop

// The publisher's calls to the inbox. This is the one file of the
// package that talks HTTP (publisher/deploy/opsec_test.go allows it and
// no other file here). The publisher is outside the censored network, so
// it reaches script.google.com directly; Apps Script answers every POST
// with a 302 to script.googleusercontent.com, which is followed exactly
// once, only to that host, as a GET.
//
// Nothing here puts the drop key, a token or the inbox address in an
// error.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RedirectHost is the one host a redirect may lead to.
const RedirectHost = "script.googleusercontent.com"

// MaxAnswer bounds every answer read (a fetch answer is a part's base64
// and a little JSON; a list answer is ≤ 200 short entries).
const MaxAnswer = 128 << 10

// Network is how connections are made. The zero value dials the real
// host with the system roots; tests point Dial at a fake inbox.
type Network struct {
	// Dial replaces the dialer (addr is always "<host>:443").
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// RootCAs replaces the system roots.
	RootCAs *x509.CertPool
	// Timeout bounds one request (with its redirect); zero means 3 min:
	// the first list of an hour also cleans up, and Drive takes its time
	// over a few hundred files.
	Timeout time.Duration
}

func (n Network) client() *http.Client {
	dial := n.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: 20 * time.Second}
		dial = d.DialContext
	}
	tr := &http.Transport{
		DialContext:         dial,
		TLSClientConfig:     &tls.Config{RootCAs: n.RootCAs, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 20 * time.Second,
		MaxIdleConns:        2,
		Proxy:               nil,
	}
	timeout := n.Timeout
	if timeout == 0 {
		timeout = 3 * time.Minute
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 1 {
				return errRedirect
			}
			u := req.URL
			if u.Scheme != "https" || u.Host != RedirectHost || u.User != nil {
				return errRedirect
			}
			return nil
		},
	}
}

var errRedirect = errors.New("redirect refused")

// Failure kinds.
const (
	KindUnreachable = "unreachable" // no answer: dial, TLS, timeout, a refused redirect
	KindNotDrop     = "not_drop"    // an answer, but not this inbox's (HTML, another script, a bad MAC, another key)
	KindRefused     = "refused"     // the inbox refused the request (its error word is in Word)
)

// Failure is a call that did not work. Word is the script's error word
// when it answered one.
type Failure struct {
	Kind   string
	Word   string
	Detail string
}

func (f *Failure) Error() string {
	s := "reportdrop: " + f.Kind
	if f.Word != "" {
		s += " (" + f.Word + ")"
	}
	if f.Detail != "" {
		s += ": " + f.Detail
	}
	return s
}

// KindOf is the failure kind of err ("" when it is not a *Failure).
func KindOf(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Kind
	}
	return ""
}

// WordOf is the script's error word of err, else its kind.
func WordOf(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		if f.Word != "" {
			return f.Word
		}
		return f.Kind
	}
	return "error"
}

// Client calls one inbox with its drop key.
type Client struct {
	url  string
	key  []byte
	http *http.Client // one for all calls: a pull is hundreds of them
	// Now is the clock ops are stamped with (time.Now when nil).
	Now func() time.Time
}

// NewClient checks the address (exactly the /exec form a member
// carries) and the key. The client keeps a copy of the key; Close
// zeroes it.
func NewClient(execURL string, dropKey []byte, n Network) (*Client, error) {
	if !URLOK(execURL) {
		return nil, errors.New("reportdrop: the inbox address is not https://script.google.com/macros/s/<id>/exec")
	}
	if len(dropKey) != KeySize {
		return nil, errors.New("reportdrop: the drop key must be 32 bytes")
	}
	return &Client{url: execURL, key: append([]byte(nil), dropKey...), http: n.client()}, nil
}

// Close forgets the key.
func (c *Client) Close() {
	for i := range c.key {
		c.key[i] = 0
	}
	c.http.CloseIdleConnections()
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// post sends one body and reads the answer after the one redirect.
func (c *Client) post(ctx context.Context, body []byte) (Answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return Answer{}, &Failure{Kind: KindUnreachable, Detail: "request"}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return Answer{}, &Failure{Kind: KindUnreachable, Detail: scrub(err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxAnswer+1))
	if err != nil {
		return Answer{}, &Failure{Kind: KindUnreachable, Detail: "reading the answer"}
	}
	if len(raw) > MaxAnswer {
		return Answer{}, &Failure{Kind: KindNotDrop, Detail: "answer too long"}
	}
	if resp.StatusCode/100 != 2 {
		return Answer{}, &Failure{Kind: KindNotDrop, Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	a, err := ParseAnswer(raw)
	if err != nil {
		return Answer{}, &Failure{Kind: KindNotDrop, Detail: "the answer is not from the inbox script"}
	}
	return a, nil
}

// scrub is an error text without the URL a *url.Error carries.
func scrub(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if errors.Is(ue.Err, errRedirect) {
			return "redirect refused"
		}
		err = ue.Err
	}
	s := err.Error()
	if strings.Contains(s, "script.google.com/macros") {
		return "request failed"
	}
	return s
}

// op sends an authenticated op. A refused MAC or a stale time is
// KindNotDrop (the address answers, but with another key); every other
// error word is KindRefused with the word.
func (c *Client) op(ctx context.Context, op string, args any) (Answer, string, error) {
	body, nonce, err := BuildOp(c.key, op, args, c.now())
	if err != nil {
		return Answer{}, "", err
	}
	a, err := c.post(ctx, body)
	if err != nil {
		return Answer{}, "", err
	}
	if !a.OK {
		if a.Error == AnsRefused {
			return a, nonce, &Failure{Kind: KindNotDrop, Word: AnsRefused, Detail: "the inbox refused this key (or the clock is off by more than 5 minutes)"}
		}
		return a, nonce, &Failure{Kind: KindRefused, Word: a.Error}
	}
	return a, nonce, nil
}

// Ping checks that the address is this inbox: the pong MAC can only be
// made with the drop key.
func (c *Client) Ping(ctx context.Context) error {
	a, nonce, err := c.op(ctx, OpPing, struct{}{})
	if err != nil {
		var f *Failure
		if errors.As(err, &f) && f.Kind == KindRefused {
			f.Kind = KindNotDrop
		}
		return err
	}
	if a.P != Protocol || !hmac.Equal([]byte(a.M), []byte(PongMAC(c.key, nonce))) {
		return &Failure{Kind: KindNotDrop, Detail: "the ping answer does not prove the drop key"}
	}
	return nil
}

// List returns up to max files after the cursor ("" = from the start)
// and the next cursor ("" when there are no more).
func (c *Client) List(ctx context.Context, after string, max int) ([]File, string, error) {
	if max < 1 || max > ListMax {
		max = ListMax
	}
	a, _, err := c.op(ctx, OpList, struct {
		After string `json:"after"`
		Max   int    `json:"max"`
	}{after, max})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if a.Next != nil {
		next = *a.Next
		if next == "" {
			return nil, "", &Failure{Kind: KindNotDrop, Detail: "empty cursor"}
		}
	}
	if len(a.Files) > max {
		return nil, "", &Failure{Kind: KindNotDrop, Detail: "more files than asked for"}
	}
	return a.Files, next, nil
}

// Fetch returns one stored part's bytes.
func (c *Client) Fetch(ctx context.Context, id string) ([]byte, error) {
	if !IDRe.MatchString(id) {
		return nil, errors.New("reportdrop: not a file id")
	}
	a, _, err := c.op(ctx, OpFetch, struct {
		ID string `json:"id"`
	}{id})
	if err != nil {
		return nil, err
	}
	if len(a.B) > MaxB || !stdB64Re.MatchString(a.B) {
		return nil, &Failure{Kind: KindNotDrop, Detail: "the part is not base64"}
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(a.B)
	if err != nil {
		return nil, &Failure{Kind: KindNotDrop, Detail: "the part is not base64"}
	}
	return raw, nil
}

// Delete trashes files by id, DeleteMax per op, and returns how many
// the inbox trashed.
func (c *Client) Delete(ctx context.Context, ids []string) (int, error) {
	for _, id := range ids {
		if !IDRe.MatchString(id) {
			return 0, errors.New("reportdrop: not a file id")
		}
	}
	total := 0
	for len(ids) > 0 {
		k := min(len(ids), DeleteMax)
		a, _, err := c.op(ctx, OpDelete, struct {
			IDs []string `json:"ids"`
		}{ids[:k]})
		if err != nil {
			return total, err
		}
		total += a.N
		ids = ids[k:]
	}
	return total, nil
}

// Revoke puts a slot on the inbox's revoked list: its uploads are
// answered "revoked" and the phone turns test mode off.
func (c *Client) Revoke(ctx context.Context, slot string) error {
	return c.slotOp(ctx, OpRevoke, slot)
}

// Unrevoke takes a slot off the revoked list (a mistaken revoke only).
func (c *Client) Unrevoke(ctx context.Context, slot string) error {
	return c.slotOp(ctx, OpUnrevoke, slot)
}

func (c *Client) slotOp(ctx context.Context, op, slot string) error {
	if !SlotOK(slot) {
		return errors.New("reportdrop: not a slot")
	}
	_, _, err := c.op(ctx, op, struct {
		Slot string `json:"slot"`
	}{slot})
	return err
}

// Sweep runs the inbox's clean-up now and returns how many files it
// trashed.
func (c *Client) Sweep(ctx context.Context) (int, error) {
	a, _, err := c.op(ctx, OpSweep, struct{}{})
	if err != nil {
		return 0, err
	}
	return a.N, nil
}

// Upload posts one part the way a phone does (anonymous, slot + token)
// and returns the inbox's word: "ok" or its error word.
func (c *Client) Upload(ctx context.Context, slot, rid string, i, n int, part []byte) (string, error) {
	body, err := BuildUpload(slot, Token(c.key, slot), rid, i, n, part)
	if err != nil {
		return "", err
	}
	a, err := c.post(ctx, body)
	if err != nil {
		return "", err
	}
	if a.OK {
		return "ok", nil
	}
	return a.Error, nil
}

// SelftestDrive is the failure kind of a selftest whose write or
// read-back did not work.
const SelftestDrive = "drive"

// Selftest is gate FT-G3 (§7.5 reports-pull --selftest): ping, then
// upload one 64-byte random part under the reserved slot as a phone
// would, list until it shows, fetch it, compare, delete it. A failed
// ping is its own kind (unreachable / not_drop); anything after it that
// does not round-trip is Kind "drive".
func (c *Client) Selftest(ctx context.Context) error {
	if err := c.Ping(ctx); err != nil {
		return err
	}
	drive := func(detail string, err error) error {
		if KindOf(err) == KindUnreachable {
			return err
		}
		return &Failure{Kind: SelftestDrive, Word: WordOf(err), Detail: detail}
	}
	part := make([]byte, 64)
	rid, err := NewRID()
	if err == nil {
		_, err = rand.Read(part)
	}
	if err != nil {
		return err
	}
	word, err := c.Upload(ctx, ReservedSlot, rid, 1, 1, part)
	if err != nil {
		return drive("upload", err)
	}
	if word != "ok" {
		return &Failure{Kind: SelftestDrive, Word: word, Detail: "upload"}
	}
	prefix := ReservedSlot + "." + rid + ".1.1."
	id := ""
	after := ""
	for pages := 0; id == "" && pages < 200; pages++ {
		files, next, err := c.List(ctx, after, ListMax)
		if err != nil {
			return drive("list", err)
		}
		for _, f := range files {
			if strings.HasPrefix(f.Name, prefix) {
				id = f.ID
				break
			}
		}
		if next == "" {
			break
		}
		after = next
	}
	if id == "" {
		return &Failure{Kind: SelftestDrive, Detail: "the test part was not listed"}
	}
	got, err := c.Fetch(ctx, id)
	if err != nil {
		return drive("fetch", err)
	}
	if !bytes.Equal(got, part) {
		return &Failure{Kind: SelftestDrive, Detail: "the test part came back different"}
	}
	if n, err := c.Delete(ctx, []string{id}); err != nil {
		return drive("delete", err)
	} else if n != 1 {
		return &Failure{Kind: SelftestDrive, Detail: "the test part was not deleted"}
	}
	return nil
}
