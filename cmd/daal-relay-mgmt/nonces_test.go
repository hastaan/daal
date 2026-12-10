package main

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// secondInstance is the same relay after a restart of this program: a
// new process on the same files.
func secondInstance(t *testing.T, first *server, pub ed25519.PublicKey, configPath string) *server {
	t.Helper()
	srv := newServer(pub, configPath)
	srv.audience = first.audience
	srv.singboxControl = first.singboxControl
	srv.singboxCheck = first.singboxCheck
	srv.realityPubPath = first.realityPubPath
	srv.tlsCertPath = first.tlsCertPath
	srv.coverSNIPath = first.coverSNIPath
	srv.tlsAnchorPath = first.tlsAnchorPath
	srv.tlsRootPath = first.tlsRootPath
	srv.certRenewSeamPath = first.certRenewSeamPath
	srv.now = first.now
	srv.logf = func(string, ...any) {}
	srv.nonceStatePath = first.nonceStatePath
	srv.loadNonceState()
	return srv
}

func callWith(srv *server, method, path, tok, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Daal-Mgmt-Token "+tok)
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// TW-12: a token used before a restart is refused after it.
func TestNonces_ATokenUsedBeforeARestartIsRefusedAfterIt(t *testing.T) {
	srv, pub, priv, configPath := newTestServer(t)
	srv.logf = func(string, ...any) {}
	// The folder does not exist yet: the program makes it.
	srv.nonceStatePath = filepath.Join(t.TempDir(), "var-lib-daal", "mgmt-nonces.json")
	srv.loadNonceState()

	body := `{"new_sni":"mirror.example.net"}`
	tok := mintToken(priv, "rotate-tls", "POST", "/rotate-tls", []byte(body), srv.now().Unix())
	if code, msg := callWith(srv, "POST", "/rotate-tls", tok, body); code != 200 {
		t.Fatalf("first use: %d %s", code, msg)
	}

	st, err := os.Stat(srv.nonceStatePath)
	if err != nil {
		t.Fatalf("the nonce file was not written: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("nonce file mode %o, want 600", st.Mode().Perm())
	}
	if dst, _ := os.Stat(filepath.Dir(srv.nonceStatePath)); dst == nil || dst.Mode().Perm() != 0o700 {
		t.Errorf("nonce folder mode %v, want 700", dst)
	}

	again := secondInstance(t, srv, pub, configPath)
	code, msg := callWith(again, "POST", "/rotate-tls", tok, body)
	if code != 401 || !strings.Contains(msg, "already used") {
		t.Fatalf("after a restart the used token got %d %q, want 401 already used", code, msg)
	}
	// A fresh token still works on the restarted instance.
	tok2 := mintToken(priv, "rotate-tls", "POST", "/rotate-tls", []byte(`{"new_sni":"other.example.net"}`), srv.now().Unix())
	if code, msg := callWith(again, "POST", "/rotate-tls", tok2, `{"new_sni":"other.example.net"}`); code != 200 {
		t.Fatalf("fresh token after restart: %d %s", code, msg)
	}
}

// Entries older than the window are dropped on load, and at most
// maxSeenAddrNonces are kept, oldest first out.
func TestNonces_LoadDropsOldEntriesAndCaps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "n.json")
	now := int64(1_800_000_000)
	set := map[string]int64{"old": now - 301, "edge": now - 300, "new": now}
	for i := 0; i < maxSeenAddrNonces+10; i++ {
		set[fmt.Sprintf("bulk-%05d", i)] = now - 100 + int64(i%50)
	}
	if err := saveNonces(path, set); err != nil {
		t.Fatal(err)
	}
	got, err := loadNonces(path, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["old"]; ok {
		t.Error("an entry past the window was kept")
	}
	if len(got) != maxSeenAddrNonces {
		t.Errorf("%d entries kept, want the cap %d", len(got), maxSeenAddrNonces)
	}
	if _, ok := got["new"]; !ok {
		t.Error("the newest entry was dropped by the cap")
	}
	if _, ok := got["edge"]; ok {
		t.Error("the oldest entry survived the cap")
	}
	raw, _ := os.ReadFile(path)
	var f nonceFile
	if err := json.Unmarshal(raw, &f); err != nil || f.V != 1 {
		t.Errorf("file shape: v=%d err=%v", f.V, err)
	}
}

// A broken file is an empty set, said once, and the program serves.
func TestNonces_ABrokenFileIsEmptyAndReported(t *testing.T) {
	srv, _, priv, _ := newTestServer(t)
	srv.nonceStatePath = filepath.Join(t.TempDir(), "mgmt-nonces.json")
	if err := os.WriteFile(srv.nonceStatePath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []string
	srv.logf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	srv.loadNonceState()
	if len(lines) != 1 {
		t.Fatalf("log lines %q, want one", lines)
	}
	body := `{"new_sni":"mirror.example.net"}`
	tok := mintToken(priv, "rotate-tls", "POST", "/rotate-tls", []byte(body), srv.now().Unix())
	if code, msg := callWith(srv, "POST", "/rotate-tls", tok, body); code != 200 {
		t.Fatalf("%d %s", code, msg)
	}
	// The next write repairs the file.
	if _, err := loadNonces(srv.nonceStatePath, srv.now().Unix()); err != nil {
		t.Errorf("file still broken after a use: %v", err)
	}
}

// A folder that cannot be written does not stop the relay: the token is
// still taken once, the failure is logged once without the nonce.
func TestNonces_AReadOnlyFolderStillServes(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder anyway")
	}
	srv, _, priv, _ := newTestServer(t)
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	srv.nonceStatePath = filepath.Join(ro, "mgmt-nonces.json")
	var lines []string
	srv.logf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }

	var toks []string
	for i, sni := range []string{"a.example.net", "b.example.net"} {
		body := `{"new_sni":"` + sni + `"}`
		tok := mintToken(priv, "rotate-tls", "POST", "/rotate-tls", []byte(body), srv.now().Unix())
		toks = append(toks, tok)
		if code, msg := callWith(srv, "POST", "/rotate-tls", tok, body); code != 200 {
			t.Fatalf("use %d: %d %s", i, code, msg)
		}
	}
	if len(lines) != 1 {
		t.Errorf("log lines %q, want exactly one for two failed writes", lines)
	}
	for _, tok := range toks {
		nonce := strings.Split(tok, ":")[1]
		if strings.Contains(strings.Join(lines, "\n"), nonce) {
			t.Error("a nonce reached the log")
		}
	}
	// In memory, single use still holds.
	if code, _ := callWith(srv, "POST", "/rotate-tls", toks[0], `{"new_sni":"a.example.net"}`); code != 401 {
		t.Errorf("replay with a read-only folder: %d, want 401", code)
	}
}

// newServer alone never points at a file under /var/lib/daal or
// /etc/daal that the 1.7.0 additions write: only run does.
func TestNonces_NewServerKeepsThemInMemory(t *testing.T) {
	srv := newServer(nil, filepath.Join(t.TempDir(), "c.json"))
	for name, p := range map[string]string{
		"nonceStatePath": srv.nonceStatePath, "tlsAnchorPath": srv.tlsAnchorPath,
		"tlsRootPath": srv.tlsRootPath, "certRenewSeamPath": srv.certRenewSeamPath,
	} {
		if p != "" {
			t.Errorf("newServer sets %s %q; only run may", name, p)
		}
	}
}
