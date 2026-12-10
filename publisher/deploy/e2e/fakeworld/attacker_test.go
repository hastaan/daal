package fakeworld

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"daal/publisher/deploy/cli"
)

// TW-15c (design note 7.8): a machine in the middle of a provision
// answers the log viewer's SSH with its own host key and the first
// bootstrap health answers with its own management certificate. The
// real daal-deploy provision runs against it.
//
// It must: refuse the attacker's SSH (the viewer dialled, and offered
// nothing: no password, no key, because the host key check comes
// first); and finish (or fail) with a record that holds nothing of the
// attacker's: its management fingerprint is the box's own.
//
// It fails if the viewer accepts any host key (it would then offer the
// one-shot key: KeyOffers > 0), if a password is ever offered, or if
// the helper takes a fingerprint whose MAC it did not check.
func TestTW15c_MachineInTheMiddleGetsNothingIntoTheRecord(t *testing.T) {
	w := world(t)
	dir := t.TempDir()
	port := freePort(t)
	a, err := w.Attack(port, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.StopAttack()
	// The world is shared by the package's tests (see world()), and some
	// expect an empty account: take away what this provision made.
	before := w.snapshotIDs()
	t.Cleanup(func() { w.forgetNewer(before) })

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubFile := filepath.Join(dir, "publisher.pub")
	tokFile := filepath.Join(dir, "token")
	recFile := filepath.Join(dir, "record.json")
	if err := os.WriteFile(pubFile, pub, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokFile, []byte(w.Token), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	rc := cli.Run([]string{"provision", "--pubkey-file", pubFile, "--token-file", tokFile, "--region", "fsn1",
		"--helper-ip", "198.51.100.7", "--ssh-port", strconv.Itoa(port), "--families", "anytls", "-o", recFile}, &out, &errb)

	saw := w.AttackerSaw()
	if saw.SSHConns == 0 {
		t.Errorf("the log viewer never dialled the attacker's SSH listener on port %d, so this test proves nothing about its host key check; stderr:\n%s", port, tail(errb.String()))
	}
	if saw.PasswordsOffers != 0 {
		t.Errorf("the log viewer offered a PASSWORD to a server with the wrong host key (%d times)", saw.PasswordsOffers)
	}
	if saw.KeyOffers != 0 {
		t.Errorf("the log viewer went on to authenticate (%d key offers) to a server with the wrong host key: it does not pin the host key", saw.KeyOffers)
	}
	if saw.ForgedAnswers == 0 {
		t.Errorf("no health answer was forged, so this test proves nothing about the fingerprint's MAC")
	}

	body, _ := os.ReadFile(recFile)
	if rc != 0 {
		// A refusal is an acceptable outcome; a record left behind must
		// still be clean.
		t.Logf("provision refused (rc %d): %s", rc, tail(errb.String()))
	}
	text := string(body) + out.String()
	for what, v := range map[string]string{"management fingerprint": a.MgmtFP, "SSH host key": a.HostKey, "SSH host key (base64)": strings.Fields(a.HostKey)[1]} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(v)) {
			t.Errorf("the record holds the attacker's %s", what)
		}
	}
	if rc == 0 {
		var rec struct {
			ServerID string `json:"server_id"`
			FP       string `json:"mgmt_tls_fingerprint"`
		}
		if err := json.Unmarshal(body, &rec); err != nil {
			t.Fatalf("record: %v", err)
		}
		w.mu.Lock()
		want := ""
		for _, s := range w.servers {
			if strconv.FormatInt(s.ID, 10) == rec.ServerID && s.box != nil {
				want = s.box.mgmtFP
			}
		}
		w.mu.Unlock()
		if want == "" || rec.FP != want {
			t.Errorf("the record's management fingerprint is %q; the box's own is %q", rec.FP, want)
		}
	}
	if strings.Contains(errb.String(), "assword") && saw.PasswordsOffers == 0 {
		t.Logf("stderr mentions a password: %s", tail(errb.String()))
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func tail(s string) string {
	if len(s) > 1500 {
		return s[len(s)-1500:]
	}
	return s
}

// snapshotIDs is the set of servers and firewalls the world has now.
func (w *World) snapshotIDs() map[int64]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[int64]bool{}
	for id := range w.servers {
		out[id] = true
	}
	for id := range w.fws {
		out[id] = true
	}
	return out
}

// forgetNewer stops and removes every server and firewall not in keep.
func (w *World) forgetNewer(keep map[int64]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, s := range w.servers {
		if keep[id] {
			continue
		}
		if s.box != nil {
			s.box.stop()
		}
		delete(w.ipsInUse, s.PublicNet.IPv4.IP)
		delete(w.servers, id)
	}
	for id := range w.fws {
		if !keep[id] {
			delete(w.fws, id)
		}
	}
}
