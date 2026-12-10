package main

import (
	"bytes"
	"crypto/tls"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func logLevel(t *testing.T, path string) (string, any) {
	t.Helper()
	doc := readDoc(t, path)
	lg, _ := doc["log"].(map[string]any)
	if lg == nil {
		return "", nil
	}
	lvl, _ := lg["level"].(string)
	return lvl, lg["timestamp"]
}

// RELAY-LOGS: the scaffold a box with no config starts from says fatal.
func TestLogs_ScaffoldIsFatal(t *testing.T) {
	doc, err := loadSingboxDoc(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatal(err)
	}
	lg, _ := doc["log"].(map[string]any)
	if lg["level"] != "fatal" || lg["timestamp"] != false {
		t.Errorf("scaffold log block %v, want level fatal and no timestamp", lg)
	}
}

// Every rewrite of the config by this program heals a level that writes
// client addresses: the provision path and the rotation path.
func TestLogs_EveryRewriteHealsTheLevel(t *testing.T) {
	srv, _, priv, configPath := newTestServer(t)
	// The fixture has no log block at all.
	ts := httptest.NewServer(srv.routes())
	defer ts.Close()
	rotateTLS(t, ts, priv, `{"new_sni":"mirror.example.net"}`, 200)
	if lvl, stamp := logLevel(t, configPath); lvl != "fatal" || stamp != false {
		t.Errorf("after rotate-tls: level %q timestamp %v", lvl, stamp)
	}

	// An info level written by somebody else is healed by a provision.
	doc := readDoc(t, configPath)
	doc["log"] = map[string]any{"level": "info"}
	if err := writeSingboxDoc(configPath+".seed", doc, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(configPath + ".seed")
	// writeSingboxDoc itself heals, so put the info level back by hand.
	raw = bytes.Replace(raw, []byte(`"level": "fatal"`), []byte(`"level": "info"`), 1)
	if err := os.WriteFile(configPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if lvl, _ := logLevel(t, configPath); lvl != "info" {
		t.Fatalf("fixture: level %q", lvl)
	}
	if _, err := addUserToSingbox(configPath, userCreds{Name: "r9", VLESSUUID: "u9", RealityShortID: "0a0b0c0d"}, nil); err != nil {
		t.Fatal(err)
	}
	if lvl, _ := logLevel(t, configPath); lvl != "fatal" {
		t.Errorf("after a provision: level %q, want fatal", lvl)
	}
}

func TestHealLogLevel(t *testing.T) {
	for _, lvl := range []string{"", "trace", "debug", "info", "warn", "error"} {
		doc := map[string]any{"log": map[string]any{"level": lvl}}
		healLogLevel(doc)
		if got := doc["log"].(map[string]any)["level"]; got != "fatal" {
			t.Errorf("%q healed to %v", lvl, got)
		}
	}
	for _, lvl := range []string{"fatal", "panic"} {
		doc := map[string]any{"log": map[string]any{"level": lvl}}
		healLogLevel(doc)
		if got := doc["log"].(map[string]any)["level"]; got != lvl {
			t.Errorf("%q changed to %v", lvl, got)
		}
	}
	doc := map[string]any{"log": map[string]any{"disabled": true}}
	healLogLevel(doc)
	if _, set := doc["log"].(map[string]any)["level"]; set {
		t.Error("a disabled log was given a level")
	}
}

// The management server's error log keeps nothing: a failed TLS
// handshake (which net/http logs with the remote address) leaves no line
// in the program's log.
func TestLogs_AFailedHandshakeLeavesNoLine(t *testing.T) {
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })

	dir := t.TempDir()
	cert, err := ensureSelfSignedCert(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), filepath.Join(dir, "fpr"))
	if err != nil {
		t.Fatal(err)
	}
	srv, _, _, _ := newTestServer(t)
	hs := srv.httpServer("127.0.0.1:0", cert)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go hs.Serve(tls.NewListener(ln, hs.TLSConfig))
	t.Cleanup(func() { hs.Close() })

	// Not TLS at all: the server fails the handshake and would log it.
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	b := make([]byte, 512)
	c.Read(b)
	c.Close()
	// A TLS client that gives up half way.
	c2, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12})
	if err == nil {
		c2.Close()
	}
	time.Sleep(200 * time.Millisecond)
	if strings.TrimSpace(buf.String()) != "" {
		t.Fatalf("the management server logged: %q", buf.String())
	}
}
