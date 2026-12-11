package main

import (
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// F18 layer 1: the networkd keep rule (address_keep.go).

// networkdTree is a fake networkd layout in a temporary folder.
type networkdTree struct {
	links, run, etc string
}

// withNetworkd points srv's networkd paths at a temporary tree; eth0 is
// interface index 2.
func withNetworkd(t *testing.T, srv *server) networkdTree {
	t.Helper()
	root := t.TempDir()
	tr := networkdTree{
		links: filepath.Join(root, "run", "systemd", "netif", "links"),
		run:   filepath.Join(root, "run", "systemd", "network"),
		etc:   filepath.Join(root, "etc", "systemd", "network"),
	}
	for _, d := range []string{tr.links, tr.run, tr.etc} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	srv.networkdLinkStateDir, srv.networkdRunDir, srv.networkdEtcDir = tr.links, tr.run, tr.etc
	srv.ifaceIndex = func(name string) (int, error) {
		if name == "eth0" {
			return 2, nil
		}
		return 0, errors.New("no such interface")
	}
	return tr
}

func (tr networkdTree) linkState(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(tr.links, "2"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (tr networkdTree) netplanUnit(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(tr.run, "10-netplan-eth0.network"), []byte("[Match]\nName=eth0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (tr networkdTree) keepPath() string {
	return filepath.Join(tr.etc, "10-netplan-eth0.network.d", networkdKeepDropInName)
}

// The body is a constant: no address, nothing a caller sent, the same for
// every record set (T2: no caller byte reaches /etc/systemd/network).
func TestNetworkdKeepBody_IsConstantAndAddressFree(t *testing.T) {
	if regexp.MustCompile(`[0-9]\.[0-9]`).MatchString(networkdKeepBody) || strings.Contains(networkdKeepBody, "::") {
		t.Fatalf("the keep body looks like it names an address:\n%s", networkdKeepBody)
	}
	if !strings.Contains(networkdKeepBody, "\n[Network]\nKeepConfiguration=static\n") {
		t.Fatalf("the keep body lost its rule:\n%s", networkdKeepBody)
	}
	if strings.Contains(networkdKeepBody, "[Address]") {
		t.Fatal("the keep body must not carry an [Address] section (unbind would have to take it out again)")
	}
	var bodies []string
	for _, set := range [][]string{nil, {"5.161.0.1"}, {"5.161.0.1", "198.51.100.7", "2a01:4f9::5"}} {
		srv, _, _, _ := newAddrTestServer(t)
		tr := withNetworkd(t, srv)
		tr.netplanUnit(t)
		for _, a := range set {
			if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP(a)); err != nil {
				t.Fatal(err)
			}
		}
		if st, w := srv.ensureNetworkdKeep("eth0"); st != keepStateWritten || w != "" {
			t.Fatalf("state %q warn %q", st, w)
		}
		b, err := os.ReadFile(tr.keepPath())
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, string(b))
	}
	for _, b := range bodies {
		if b != networkdKeepBody {
			t.Fatalf("written bytes differ from the constant:\n%s", b)
		}
	}
}

func TestNetworkdUnitFor_FromLinkState(t *testing.T) {
	srv, _, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.linkState(t, "# This is private data. Do not parse.\nADMIN_STATE=configured\nOPER_STATE=routable\n"+
		"NETWORK_FILE=/run/systemd/network/10-netplan-eth0.network\nDNS=\n")
	unit, why, hostile := srv.networkdUnitFor("eth0")
	if unit != "10-netplan-eth0.network" || hostile {
		t.Fatalf("unit %q why %q hostile %v", unit, why, hostile)
	}
	st, w := srv.ensureNetworkdKeep("eth0")
	if st != keepStateWritten || w != "" {
		t.Fatalf("state %q warn %q", st, w)
	}
	if _, err := os.Stat(tr.keepPath()); err != nil {
		t.Fatalf("the drop-in is not at %s: %v", tr.keepPath(), err)
	}

	// A unit under /etc (a hand-written one, or another renderer) gets
	// its drop-in by its own name.
	tr.linkState(t, "NETWORK_FILE=/etc/systemd/network/50-wan.network\n")
	if unit, _, _ := srv.networkdUnitFor("eth0"); unit != "50-wan.network" {
		t.Fatalf("unit %q", unit)
	}
}

// What networkd lists as the link's drop-ins turns "written" into "loaded".
func TestNetworkdKeep_LoadedWhenNetworkdListsIt(t *testing.T) {
	srv, _, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.linkState(t, "NETWORK_FILE=/run/systemd/network/10-netplan-eth0.network\n"+
		`NETWORK_FILE_DROPINS="/etc/systemd/network/10-netplan-eth0.network.d/`+networkdKeepDropInName+`"`+"\n")
	if st, _ := srv.ensureNetworkdKeep("eth0"); st != keepStateLoaded {
		t.Fatalf("state %q, want loaded", st)
	}
}

func TestNetworkdUnitFor_RejectsHostileNetworkFile(t *testing.T) {
	for name, v := range map[string]string{
		"traversal":      "/run/systemd/network/../../../etc/passwd.network",
		"dotdot base":    "/run/systemd/network/..network",
		"space":          "/run/systemd/network/10 netplan.network",
		"outside":        "/tmp/10-netplan-eth0.network",
		"relative":       "run/systemd/network/10-netplan-eth0.network",
		"empty":          "",
		"not a .network": "/run/systemd/network/10-netplan-eth0.conf",
		"subfolder":      "/run/systemd/network/x/10-netplan-eth0.network",
		"quote inside":   `/run/systemd/network/a"b.network`,
	} {
		srv, _, _, _ := newAddrTestServer(t)
		tr := withNetworkd(t, srv)
		tr.netplanUnit(t) // present, and still must not be used instead
		tr.linkState(t, "NETWORK_FILE="+v+"\n")
		st, w := srv.ensureNetworkdKeep("eth0")
		if !strings.HasPrefix(st, "absent: ") || w == "" {
			t.Errorf("%s: state %q warn %q, want absent with a warning", name, st, w)
		}
		var files []string
		_ = filepath.Walk(tr.etc, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				files = append(files, p)
			}
			return nil
		})
		if len(files) != 0 {
			t.Errorf("%s: wrote %v", name, files)
		}
	}
	// A newline cannot get in: the state file is read line by line.
	if _, err := checkNetworkFile("/run/systemd/network/a\nb.network"); err == nil {
		t.Error("a newline was accepted")
	}
}

func TestNetworkdUnitFor_FallbackToNetplanName(t *testing.T) {
	srv, _, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t) // and no link state file at all
	if unit, _, _ := srv.networkdUnitFor("eth0"); unit != "10-netplan-eth0.network" {
		t.Fatalf("unit %q", unit)
	}
}

func TestNetworkdUnitFor_UnmanagedLink(t *testing.T) {
	srv, _, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.linkState(t, "ADMIN_STATE=unmanaged\n")
	st, w := srv.ensureNetworkdKeep("eth0")
	if st != "absent: networkd does not manage eth0" || w != "" {
		t.Fatalf("state %q warn %q", st, w)
	}
}

// Bind writes the boot unit, then the keep rule, then the record, then
// the address; the files have networkd's modes; a second bind writes
// nothing; systemd is never asked to reload for the keep rule.
func TestBind_WritesKeepDropInBeforeRecord(t *testing.T) {
	srv, priv, fi, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	reloads := 0
	srv.systemdReload = func() error { reloads++; return nil }
	addSeen := false
	inner := srv.addrAdd
	srv.addrAdd = func(iface string, ip net.IP) error {
		addSeen = true
		for _, p := range []string{srv.bootUnitPath, tr.keepPath(), boundRecordFile(srv.boundAddrDir, ip)} {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s not on disk when the address was added", p)
			}
		}
		return inner(iface, ip)
	}
	rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1")
	if rec.Code != http.StatusOK {
		t.Fatalf("bind: %d %s", rec.Code, rec.Body.String())
	}
	if !addSeen || !containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatal("the address was not added")
	}
	if reloads != 1 {
		t.Errorf("%d daemon-reloads, want exactly the boot unit's one", reloads)
	}
	fst, err := os.Stat(tr.keepPath())
	if err != nil {
		t.Fatal(err)
	}
	if fst.Mode().Perm() != 0o644 {
		t.Errorf("drop-in mode %v, want 0644", fst.Mode().Perm())
	}
	dst, _ := os.Stat(filepath.Dir(tr.keepPath()))
	if dst.Mode().Perm() != 0o755 {
		t.Errorf("drop-in folder mode %v, want 0755", dst.Mode().Perm())
	}

	// Same bytes: not written again (the mtime does not move).
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(tr.keepPath(), old, old); err != nil {
		t.Fatal(err)
	}
	rec = doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1")
	if rec.Code != http.StatusOK {
		t.Fatalf("re-bind: %d %s", rec.Code, rec.Body.String())
	}
	if fst2, _ := os.Stat(tr.keepPath()); fst2.ModTime().After(old.Add(time.Second)) {
		t.Errorf("the drop-in was rewritten by a re-bind (mtime %v)", fst2.ModTime())
	}

	// And the order between the keep rule and the record: with the record
	// folder readable but not writable, the bind fails at the record,
	// after the keep rule. (Root writes anyway, so not provable as root.)
	if os.Geteuid() == 0 {
		return
	}
	srv2, priv2, _, _ := newAddrTestServer(t)
	tr2 := withNetworkd(t, srv2)
	tr2.netplanUnit(t)
	if err := os.MkdirAll(srv2.boundAddrDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(srv2.boundAddrDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(srv2.boundAddrDir, 0o700) })
	rec = doAddrCall(t, srv2, priv2, "/bind-address", "5.161.0.1")
	if rec.Code == http.StatusOK {
		t.Fatal("bind succeeded with no record folder")
	}
	if _, err := os.Stat(tr2.keepPath()); err != nil {
		t.Error("the keep rule was not written before the record")
	}
}

func TestBind_KeepDropInFailureIsNotFatal(t *testing.T) {
	srv, priv, fi, dir := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	// A file where the etc folder should be: nothing can be written there.
	srv.networkdEtcDir = filepath.Join(dir, "etc-is-a-file")
	if err := os.WriteFile(srv.networkdEtcDir, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1")
	if rec.Code != http.StatusOK {
		t.Fatalf("bind refused over the keep rule: %d %s", rec.Code, rec.Body.String())
	}
	got := decodeBind(t, rec)
	if !got.Persisted || !containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatalf("persisted %v live %v", got.Persisted, fi.live)
	}
	found := false
	for _, w := range got.Warnings {
		if strings.Contains(w, networkdKeepDropInName) {
			found = true
		}
	}
	if !found {
		t.Errorf("no warning names the keep file: %v", got.Warnings)
	}
}

func TestUnbind_LastRecordRemovesKeepDropIn(t *testing.T) {
	srv, priv, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	if rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if rec := doAddrCall(t, srv, priv, "/unbind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if _, err := os.Stat(tr.keepPath()); !os.IsNotExist(err) {
		t.Errorf("the keep rule outlived the last record: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(tr.keepPath())); !os.IsNotExist(err) {
		t.Errorf("the empty drop-in folder was left: %v", err)
	}
}

func TestUnbind_OtherRecordKeepsIt(t *testing.T) {
	srv, priv, _, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	for _, a := range []string{"5.161.0.1", "5.161.0.2"} {
		if rec := doAddrCall(t, srv, priv, "/bind-address", a); rec.Code != http.StatusOK {
			t.Fatal(rec.Body.String())
		}
	}
	if rec := doAddrCall(t, srv, priv, "/unbind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if b, err := os.ReadFile(tr.keepPath()); err != nil || string(b) != networkdKeepBody {
		t.Errorf("the keep rule went while a record remains: %v", err)
	}
}

// A bind whose live half fails undoes its record, and with no record left
// the keep rule goes too.
func TestBind_FailedBindLeavesNoKeepRuleBehind(t *testing.T) {
	srv, priv, fi, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	fi.addErr = errors.New("RTNETLINK answers: Operation not permitted")
	if rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1"); rec.Code == http.StatusOK {
		t.Fatal("bind succeeded with a failing add")
	}
	if _, err := os.Stat(tr.keepPath()); !os.IsNotExist(err) {
		t.Errorf("a refused bind left the keep rule: %v", err)
	}
}

func TestReapply_EnsuresKeepDropIn(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	tr := withNetworkd(t, srv)
	tr.netplanUnit(t)
	logf := func(string, ...any) {}

	// No records: nothing written.
	if err := srv.reapplyBoundAddresses(logf); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tr.keepPath()); !os.IsNotExist(err) {
		t.Fatal("the boot path wrote a keep rule with no records")
	}

	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	var lines []string
	if err := srv.reapplyBoundAddresses(func(f string, a ...any) { lines = append(lines, f) }); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(tr.keepPath()); err != nil || string(b) != networkdKeepBody {
		t.Fatalf("the boot path did not heal the keep rule: %v", err)
	}
	if !containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatal("the boot path did not apply the record")
	}
}
