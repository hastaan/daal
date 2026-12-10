package main

import (
	"bytes"
	"log"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// RELAY-LOGS: the health listener's error log keeps nothing. net/http
// writes the remote address when a handler fails ("http: panic serving
// <addr>"); on a relay that line would name the publisher.
func TestHealthServer_ErrorLogKeepsNothing(t *testing.T) {
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })

	srv := newHTTPServer("127.0.0.1:0", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	c := &http.Client{Timeout: 3 * time.Second}
	if resp, err := c.Get("http://" + ln.Addr().String() + "/healthz/x"); err == nil {
		resp.Body.Close()
	}
	time.Sleep(200 * time.Millisecond)
	if strings.TrimSpace(buf.String()) != "" {
		t.Fatalf("the health server logged: %q", buf.String())
	}
}
