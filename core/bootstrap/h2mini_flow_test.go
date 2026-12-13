package bootstrap

// Send-side flow control of h2mini's POST (specs/field-test-v1.md §6.1)
// against a hand-driven HTTP/2 server: the server's frames, windows and
// timing are the test's, so a client that overruns a window, ignores a
// SETTINGS change or keeps sending after an early answer is caught.

import (
	"bytes"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// flowServer is one accepted connection driven by a test function.
type flowServer struct {
	t    *testing.T
	conn net.Conn
	fr   *http2.Framer
	// Accounting of what the client sent.
	connWin   int64 // the window the client may still use on the connection
	streamWin map[uint32]int64
	initWin   int64
	got       map[uint32]*bytes.Buffer
	ended     map[uint32]bool
	headers   map[uint32][]hpack.HeaderField
	maxFrame  int
	rstFrom   map[uint32]http2.ErrCode
	pingAcks  int
	violation string
}

func startFlowServer(t *testing.T, run func(s *flowServer)) (net.Conn, <-chan *flowServer) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan *flowServer, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(20 * time.Second))
		pre := make([]byte, len(h2ClientPreface))
		if _, err := io.ReadFull(c, pre); err != nil || string(pre) != h2ClientPreface {
			out <- nil
			return
		}
		s := &flowServer{
			t: t, conn: c, fr: http2.NewFramer(c, c),
			connWin: h2DefaultWindow, initWin: h2DefaultWindow,
			streamWin: map[uint32]int64{}, got: map[uint32]*bytes.Buffer{},
			ended: map[uint32]bool{}, headers: map[uint32][]hpack.HeaderField{},
			rstFrom: map[uint32]http2.ErrCode{},
		}
		s.fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
		run(s)
		out <- s
	}()
	cc, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cc.Close() })
	_ = cc.SetDeadline(time.Now().Add(20 * time.Second))
	return cc, out
}

// settings sends the server's SETTINGS with the given initial window.
func (s *flowServer) settings(initWin uint32) {
	_ = s.fr.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: initWin})
	for id := range s.streamWin {
		s.streamWin[id] += int64(initWin) - s.initWin
	}
	s.initWin = int64(initWin)
}

// next reads one frame and accounts for it. It returns nil at EOF.
func (s *flowServer) next() http2.Frame {
	f, err := s.fr.ReadFrame()
	if err != nil {
		return nil
	}
	switch f := f.(type) {
	case *http2.SettingsFrame:
		if !f.IsAck() {
			_ = s.fr.WriteSettingsAck()
		}
	case *http2.MetaHeadersFrame:
		id := f.StreamID
		s.headers[id] = f.Fields
		s.streamWin[id] = s.initWin
		s.got[id] = &bytes.Buffer{}
		if f.StreamEnded() {
			s.ended[id] = true
		}
	case *http2.DataFrame:
		id := f.StreamID
		n := int64(len(f.Data()))
		if len(f.Data()) > s.maxFrame {
			s.maxFrame = len(f.Data())
		}
		s.connWin -= n
		s.streamWin[id] -= n
		if s.connWin < 0 || s.streamWin[id] < 0 {
			s.violation = "the client sent past a flow-control window"
		}
		if s.got[id] == nil {
			s.got[id] = &bytes.Buffer{}
		}
		s.got[id].Write(f.Data())
		if f.StreamEnded() {
			s.ended[id] = true
		}
	case *http2.RSTStreamFrame:
		s.rstFrom[f.StreamID] = f.ErrCode
	case *http2.PingFrame:
		if f.IsAck() {
			s.pingAcks++
		}
	}
	return f
}

// until reads frames until cond holds (or the connection ends).
func (s *flowServer) until(cond func() bool) bool {
	for !cond() {
		if s.next() == nil {
			return false
		}
	}
	return true
}

func (s *flowServer) grant(stream uint32, n uint32) {
	_ = s.fr.WriteWindowUpdate(stream, n)
	if stream == 0 {
		s.connWin += int64(n)
	} else {
		s.streamWin[stream] += int64(n)
	}
}

func (s *flowServer) respond(stream uint32, status string, body string) {
	var hb bytes.Buffer
	enc := hpack.NewEncoder(&hb)
	_ = enc.WriteField(hpack.HeaderField{Name: ":status", Value: status})
	_ = enc.WriteField(hpack.HeaderField{Name: "content-type", Value: "application/json"})
	_ = s.fr.WriteHeaders(http2.HeadersFrameParam{StreamID: stream, BlockFragment: hb.Bytes(), EndHeaders: true, EndStream: body == ""})
	if body != "" {
		_ = s.fr.WriteData(stream, true, []byte(body))
	}
}

func field(fs []hpack.HeaderField, name string) string {
	for _, f := range fs {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func testBody(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte('a' + i%26)
	}
	return b
}

// A server with a 16 KiB initial window that sends its SETTINGS late,
// opens the window later (WINDOW_UPDATE, then a SETTINGS raise), and
// PINGs while the client waits, gets the whole 48 KiB body, in frames
// of at most 16 KiB, never past a window.
func TestH2Post_FlowControlDeliversWholeBody(t *testing.T) {
	body := testBody(AppsScriptPostMaxBody)
	cc, done := startFlowServer(t, func(s *flowServer) {
		// The client must wait for this before any DATA.
		time.Sleep(150 * time.Millisecond)
		s.settings(16 << 10)
		s.until(func() bool { return s.got[1] != nil && s.got[1].Len() >= 16<<10 })
		// The client is blocked now. A PING while it waits, then
		// a late WINDOW_UPDATE.
		time.Sleep(200 * time.Millisecond)
		_ = s.fr.WritePing(false, [8]byte{1, 2, 3, 4, 5, 6, 7, 8})
		s.grant(1, 16<<10)
		s.until(func() bool { return s.got[1].Len() >= 32<<10 })
		time.Sleep(100 * time.Millisecond)
		// Raising the initial window opens the open stream by the
		// difference (RFC 9113 §6.9.2).
		s.settings(32 << 10)
		s.until(func() bool { return s.ended[1] })
		s.respond(1, "200", `{"ok":true}`)
		s.until(func() bool { return s.pingAcks > 0 })
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.post(AppsScriptHost, "/macros/s/x/exec", body, AppsScriptAnswerMax)
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != 200 || string(resp.body) != `{"ok":true}` {
		t.Fatalf("answer %d %q", resp.status, resp.body)
	}
	cc.Close()
	s := <-done
	if s == nil {
		t.Fatal("no server")
	}
	if s.violation != "" {
		t.Fatal(s.violation)
	}
	if !bytes.Equal(s.got[1].Bytes(), body) {
		t.Fatalf("the server got %d bytes, want %d", s.got[1].Len(), len(body))
	}
	if s.maxFrame > h2MaxFrameSize {
		t.Fatalf("a DATA frame of %d bytes", s.maxFrame)
	}
	h := s.headers[1]
	if field(h, ":method") != "POST" || field(h, ":authority") != AppsScriptHost ||
		field(h, ":path") != "/macros/s/x/exec" || field(h, "content-type") != "application/json" ||
		field(h, "content-length") != "49152" || field(h, "user-agent") == "" {
		t.Fatalf("request headers %v", h)
	}
	if s.pingAcks == 0 {
		t.Fatal("the PING sent while the client waited was not answered")
	}
}

// A window that never opens ends the request with ErrFlowStalled after
// h2FlowStallTimeout (10 s in production).
func TestH2Post_StalledWindow(t *testing.T) {
	if h2FlowStallTimeout != 10*time.Second {
		t.Fatalf("the stall bound is %v, the spec says 10 s", h2FlowStallTimeout)
	}
	old := h2FlowStallTimeout
	h2FlowStallTimeout = 300 * time.Millisecond
	t.Cleanup(func() { h2FlowStallTimeout = old })

	var mu sync.Mutex
	got := 0
	cc, _ := startFlowServer(t, func(s *flowServer) {
		s.settings(16 << 10)
		for s.next() != nil {
			mu.Lock()
			if s.got[1] != nil {
				got = s.got[1].Len()
			}
			mu.Unlock()
		}
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = c.post(AppsScriptHost, "/macros/s/x/exec", testBody(40<<10), AppsScriptAnswerMax)
	if !errors.Is(err, ErrFlowStalled) {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(start); d < 250*time.Millisecond || d > 3*time.Second {
		t.Fatalf("stalled after %v", d)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if got != 16<<10 {
		t.Fatalf("the server got %d bytes before the stall, want exactly the window", got)
	}
}

// A server that never sends its SETTINGS gets no DATA, and the request
// stalls out rather than guessing the window.
func TestH2Post_NoServerSettingsNoData(t *testing.T) {
	old := h2FlowStallTimeout
	h2FlowStallTimeout = 300 * time.Millisecond
	t.Cleanup(func() { h2FlowStallTimeout = old })
	var mu sync.Mutex
	data := 0
	cc, _ := startFlowServer(t, func(s *flowServer) {
		for {
			f := s.next()
			if f == nil {
				return
			}
			if _, ok := f.(*http2.DataFrame); ok {
				mu.Lock()
				data++
				mu.Unlock()
			}
		}
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.post(AppsScriptHost, "/macros/s/x/exec", testBody(100), AppsScriptAnswerMax); !errors.Is(err, ErrFlowStalled) {
		t.Fatalf("got %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if data != 0 {
		t.Fatalf("%d DATA frames before the server's SETTINGS", data)
	}
}

// An early 413 (after the first window's worth) stops the sending at
// once, is returned as the answer, and the client closes its half of
// the stream; the connection stays usable for the next request.
func TestH2Post_EarlyAnswerStopsTheSend(t *testing.T) {
	cc, done := startFlowServer(t, func(s *flowServer) {
		s.settings(16 << 10)
		s.until(func() bool { return s.got[1] != nil && s.got[1].Len() >= 16<<10 })
		s.respond(1, "413", "")
		_ = s.fr.WriteRSTStream(1, http2.ErrCodeNo)
		// The client's RST, then its next request.
		s.until(func() bool { _, ok := s.rstFrom[1]; return ok })
		s.until(func() bool { return s.ended[3] })
		s.respond(3, "200", "fine")
		time.Sleep(100 * time.Millisecond)
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := c.post(AppsScriptHost, "/macros/s/x/exec", testBody(AppsScriptPostMaxBody), AppsScriptAnswerMax)
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != 413 {
		t.Fatalf("status %d", resp.status)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("the early answer did not stop the wait")
	}
	resp, err = c.get(AppsScriptRedirectHost, "/next", AppsScriptAnswerMax)
	if err != nil || resp.status != 200 || string(resp.body) != "fine" {
		t.Fatalf("the next request on the connection: %v %+v", err, resp)
	}
	s := <-done
	if s.violation != "" {
		t.Fatal(s.violation)
	}
	if s.got[1].Len() != 16<<10 || s.ended[1] {
		t.Fatalf("after the 413 the client went on sending: %d bytes, ended %v", s.got[1].Len(), s.ended[1])
	}
	if code, ok := s.rstFrom[1]; !ok || code != http2.ErrCodeCancel {
		t.Fatalf("the client did not close its half of the stream (%v %v)", ok, code)
	}
}

// A reset of the stream while the body waits ends the request.
func TestH2Post_ResetWhileSending(t *testing.T) {
	cc, _ := startFlowServer(t, func(s *flowServer) {
		s.settings(16 << 10)
		s.until(func() bool { return s.got[1] != nil && s.got[1].Len() >= 16<<10 })
		_ = s.fr.WriteRSTStream(1, http2.ErrCodeRefusedStream)
		time.Sleep(200 * time.Millisecond)
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.post(AppsScriptHost, "/macros/s/x/exec", testBody(40<<10), AppsScriptAnswerMax)
	if err == nil || !strings.Contains(err.Error(), "reset") {
		t.Fatalf("got %v", err)
	}
}

// A WINDOW_UPDATE that pushes a window past 2^31-1 is a protocol error.
func TestH2Post_WindowOverflow(t *testing.T) {
	cc, _ := startFlowServer(t, func(s *flowServer) {
		s.settings(16 << 10)
		s.until(func() bool { return s.got[1] != nil && s.got[1].Len() >= 16<<10 })
		_ = s.fr.WriteWindowUpdate(0, 1<<31-1)
		time.Sleep(200 * time.Millisecond)
	})
	c, err := newH2Client(cc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.post(AppsScriptHost, "/macros/s/x/exec", testBody(40<<10), AppsScriptAnswerMax)
	if err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Fatalf("got %v", err)
	}
}

// The POST header block decodes back to exactly the fields of §6.1.
func TestH2PostHeaders_DecodeBack(t *testing.T) {
	d := hpack.NewDecoder(4096, nil)
	fs, err := d.DecodeFull(h2PostHeaders(AppsScriptHost, "/macros/s/abc/exec", 1234))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.Name+"="+f.Value)
	}
	want := []string{
		":method=POST", ":authority=script.google.com", ":scheme=https", ":path=/macros/s/abc/exec",
		"content-type=application/json", "content-length=1234",
		"user-agent=" + requestUserAgent, "accept=*/*", "accept-encoding=identity", "accept-language=en-US,en;q=0.9",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}
