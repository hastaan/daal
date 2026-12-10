package hetzner

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"

	"daal/publisher/deploy/provider"
)

// fakeSSHBox is a box's SSH server for the provisioning window: it
// presents one host key, lets in one client key, answers any command
// with a fixed log, and records every way a client tried to log in.
type fakeSSHBox struct {
	port int

	mu        sync.Mutex
	pubkeys   int // public-key attempts
	passwords int // password attempts (must stay 0)
	keyboard  int // keyboard-interactive attempts (must stay 0)
	execs     []string
}

func newFakeSSHBox(t *testing.T, hostKey ed25519.PrivateKey, client ed25519.PublicKey, output string) *fakeSSHBox {
	t.Helper()
	hs, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := ssh.NewPublicKey(client)
	if err != nil {
		t.Fatal(err)
	}
	b := &fakeSSHBox{}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			b.mu.Lock()
			b.pubkeys++
			b.mu.Unlock()
			if string(k.Marshal()) == string(allowed.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errBadKey
		},
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			b.mu.Lock()
			b.passwords++
			b.mu.Unlock()
			return nil, errBadKey
		},
		KeyboardInteractiveCallback: func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			b.mu.Lock()
			b.keyboard++
			b.mu.Unlock()
			return nil, errBadKey
		},
	}
	cfg.AddHostKey(hs)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	b.port = l.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go b.serve(c, cfg, output)
		}
	}()
	return b
}

var errBadKey = &net.AddrError{Err: "refused"}

func (b *fakeSSHBox) serve(c net.Conn, cfg *ssh.ServerConfig, output string) {
	defer c.Close()
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, in, err := nc.Accept()
		if err != nil {
			return
		}
		go func() {
			defer ch.Close()
			for req := range in {
				if req.Type != "exec" {
					_ = req.Reply(false, nil)
					continue
				}
				var p struct{ Cmd string }
				_ = ssh.Unmarshal(req.Payload, &p)
				b.mu.Lock()
				b.execs = append(b.execs, p.Cmd)
				b.mu.Unlock()
				_ = req.Reply(true, nil)
				_, _ = ch.Write([]byte(output))
				var st [4]byte
				binary.BigEndian.PutUint32(st[:], 0)
				_, _ = ch.SendRequest("exit-status", false, st[:])
				return
			}
		}()
	}
}

func (b *fakeSSHBox) counts() (pub, pw, kb, ex int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pubkeys, b.passwords, b.keyboard, len(b.execs)
}

func newEd25519(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// The viewer reads the box that presents the provision's host key, and
// logs in with the one-shot key only.
func TestLogViewerReadsTheBoxWithTheRightHostKey(t *testing.T) {
	hostKey, client := newEd25519(t), newEd25519(t)
	box := newFakeSSHBox(t, hostKey, client.Public().(ed25519.PublicKey), "cloud-init status:\nstatus: running")
	fastHealthWait(t, closedPort(t), 2, false)
	p := New(newFake())
	p.SetSSHPort(box.port)
	rec, srv := waitRec()
	log := &progressLog{}
	opts := provider.ProvisionOpts{HelperIP: net.ParseIP("90.1.2.3"), OnProgressData: log.data,
		EphemeralSSHKey: client, SSHHostKey: hostKey}
	_ = p.waitForHealthy(context.Background(), rec, srv, "tok", opts, log.plain)

	got := log.steps("provision_cloud_init")
	if len(got) == 0 || !strings.Contains(got[0].msg, "status: running") {
		t.Fatalf("viewer did not read the box: %+v", log.lines)
	}
	pub, pw, kb, ex := box.counts()
	if pub == 0 || ex == 0 {
		t.Errorf("no key login or no command (pubkey %d, exec %d)", pub, ex)
	}
	if pw != 0 || kb != 0 {
		t.Errorf("a password was offered (password %d, keyboard %d)", pw, kb)
	}
	// Nothing is read into the record over SSH any more.
	if rec.RealityPublicKey != "" || rec.TLSCertSHA256 != "" {
		t.Errorf("record filled over SSH: %q %q", rec.RealityPublicKey, rec.TLSCertSHA256)
	}
}

// A box (or a machine in the middle) with another host key is refused
// before any login is tried: it learns nothing and feeds nothing.
func TestLogViewerRefusesAnotherHostKey(t *testing.T) {
	hostKey, client, impostor := newEd25519(t), newEd25519(t), newEd25519(t)
	box := newFakeSSHBox(t, impostor, client.Public().(ed25519.PublicKey), "IMPOSTOR LOG")
	fastHealthWait(t, closedPort(t), 2, false)
	p := New(newFake())
	p.SetSSHPort(box.port)
	rec, srv := waitRec()
	log := &progressLog{}
	opts := provider.ProvisionOpts{HelperIP: net.ParseIP("90.1.2.3"), OnProgressData: log.data,
		EphemeralSSHKey: client, SSHHostKey: hostKey}
	_ = p.waitForHealthy(context.Background(), rec, srv, "tok", opts, log.plain)

	for _, ln := range log.lines {
		if strings.Contains(ln.msg, "IMPOSTOR") {
			t.Fatalf("viewer showed the impostor's output: %q", ln.msg)
		}
	}
	pub, pw, kb, ex := box.counts()
	if pub != 0 || pw != 0 || kb != 0 || ex != 0 {
		t.Errorf("a login was tried against the wrong host key (pubkey %d, password %d, keyboard %d, exec %d)", pub, pw, kb, ex)
	}
}

// No host key for the run: no viewer at all, never an unchecked one.
func TestLogViewerOffWithoutAHostKey(t *testing.T) {
	client := newEd25519(t)
	box := newFakeSSHBox(t, newEd25519(t), client.Public().(ed25519.PublicKey), "SHOULD NOT BE READ")
	fastHealthWait(t, closedPort(t), 2, false)
	p := New(newFake())
	p.SetSSHPort(box.port)
	rec, srv := waitRec()
	log := &progressLog{}
	opts := provider.ProvisionOpts{HelperIP: net.ParseIP("90.1.2.3"), OnProgressData: log.data, EphemeralSSHKey: client}
	_ = p.waitForHealthy(context.Background(), rec, srv, "tok", opts, log.plain)
	pub, pw, kb, ex := box.counts()
	if pub+pw+kb+ex != 0 {
		t.Errorf("viewer connected without a host key (pubkey %d, password %d, keyboard %d, exec %d)", pub, pw, kb, ex)
	}
}

// The rebuild path renders the same first-boot file with a fresh host
// key and the record leaves without any key read off the box.
func TestProvisionRebuildCarriesTheHostKeyAndSiteName(t *testing.T) {
	f := newFake()
	f.servers["4242"] = &ServerInfo{ID: "4242", Name: "my-own-box", Status: "running", PublicIP: net.ParseIP("5.75.0.9")}
	p := New(f)
	opts := seededOpts(0x31)
	opts.ExistingServerID = "4242"
	opts.SiteName = "www.bluefield.com"
	opts.SSHHostKey = newEd25519(t)
	rec, err := p.Provision(context.Background(), opts)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if rec.SiteName != "www.bluefield.com" {
		t.Errorf("record site_name = %q", rec.SiteName)
	}
	sp, _ := sshHostPublicKey(opts.SSHHostKey)
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp)))
	if !strings.Contains(f.lastUserData, "ed25519_public: "+pubLine) {
		t.Errorf("first-boot file lacks this run's host key")
	}
	if v, ok := fileFromCloudInit(t, f.lastUserData, "/etc/daal/site-name"); !ok || v != "www.bluefield.com" {
		t.Errorf("/etc/daal/site-name = %q (%v)", v, ok)
	}
	if rec.RealityPublicKey != "" || rec.TLSCertSHA256 != "" {
		t.Errorf("record carries key material it did not get from /identity")
	}
}

// A rebuild (reprovision) forgets the deleted box's site name.
func TestReprovisionForgetsTheSiteName(t *testing.T) {
	f := newFake()
	p := New(f)
	rec, err := p.Provision(context.Background(), func() provider.ProvisionOpts {
		o := seededOpts(0x32)
		o.SiteName = "bluefield.com"
		return o
	}())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Reprovision(context.Background(), rec, provider.ReprovisionOpts{}); err != nil {
		t.Fatal(err)
	}
	if rec.SiteName != "" {
		t.Errorf("site name %q kept across a rebuild", rec.SiteName)
	}
}

// Source check: nothing in this adapter accepts any host key or logs
// in with a password.
func TestNoUncheckedSSHInAdapter(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"InsecureIgnoreHostKey", "ssh.Password(", "KeyboardInteractive("} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %s", f, bad)
			}
		}
	}
}
