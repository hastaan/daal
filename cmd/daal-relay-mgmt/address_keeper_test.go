package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// F18 layer 2: the keep loop (address_keep.go).

// snapshotDir reads every file under dir, so a test can prove a folder
// was not touched.
func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		out[p] = string(b) + "|" + info.Mode().String()
		return nil
	})
	return out
}

func sameSnapshot(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestKeepOnce_RestoresMissingRecord(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	at := time.Date(2026, 12, 11, 6, 30, 0, 0, time.UTC)
	srv.now = func() time.Time { return at }
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	// networkd dropped it: only the primary is left.
	fi.live = []net.IP{net.ParseIP("203.0.113.9").To4()}

	restored, failed := srv.keepBoundOnce()
	if restored != 1 || failed != 0 {
		t.Fatalf("restored %d failed %d", restored, failed)
	}
	if len(fi.addCalls) != 1 || fi.addCalls[0] != "eth0 5.161.0.1" {
		t.Fatalf("add calls %v, want exactly one for the record", fi.addCalls)
	}
	if !containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatal("not restored")
	}
	st := srv.addrState["5.161.0.1"]
	if st == nil || st.LostCount != 1 || st.RestoredCount != 1 || st.LastLostUnix != at.Unix() || st.LastRestoredUnix != at.Unix() || st.LastErr != "" {
		t.Fatalf("state %+v", st)
	}
	// Present now: the next look adds nothing and counts nothing.
	if r, f := srv.keepBoundOnce(); r != 0 || f != 0 || len(fi.addCalls) != 1 {
		t.Fatalf("second look: restored %d failed %d calls %v", r, f, fi.addCalls)
	}
	if st.LostCount != 1 {
		t.Errorf("lost count moved without a loss: %d", st.LostCount)
	}
}

// T4/T5: the loop never adopts an address, never removes one and never
// writes a record.
func TestKeepOnce_NeverAdoptsRemovesOrWrites(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	stray := net.ParseIP("198.51.100.44").To4()
	fi.live = []net.IP{net.ParseIP("203.0.113.9").To4(), stray}
	before := snapshotDir(t, srv.boundAddrDir)

	srv.keepBoundOnce()

	if len(fi.delCalls) != 0 {
		t.Fatalf("the loop removed addresses: %v", fi.delCalls)
	}
	for _, c := range fi.addCalls {
		if !strings.HasSuffix(c, " 5.161.0.1") {
			t.Errorf("the loop added a non-record: %q", c)
		}
	}
	if !containsIP(fi.live, stray) || !containsIP(fi.live, net.ParseIP("203.0.113.9")) {
		t.Fatal("the loop took a non-record off the interface")
	}
	if after := snapshotDir(t, srv.boundAddrDir); !sameSnapshot(before, after) {
		t.Fatalf("the record folder changed:\nbefore %v\nafter  %v", before, after)
	}
}

func TestKeepOnce_NoCapabilityDoesNothing(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	fi.live = nil
	srv.addrCapability = func() (bool, string) { return false, "test: incapable" }
	listed := 0
	srv.addrList = func(string) ([]net.IP, error) { listed++; return nil, nil }
	srv.primaryIface = func() (string, error) { t.Error("interface asked for on an incapable box"); return "eth0", nil }

	if r, f := srv.keepBoundOnce(); r != 0 || f != 0 {
		t.Fatalf("restored %d failed %d", r, f)
	}
	if len(fi.addCalls) != 0 || len(fi.delCalls) != 0 || listed != 0 {
		t.Fatalf("calls on an incapable box: add %v del %v list %d", fi.addCalls, fi.delCalls, listed)
	}
}

// The race a separate timer process would open: unbind deletes the live
// address, then removes the record. A keep look in between would put the
// address back with no record left (T4: unremovable; T5: held after the
// provider took it back). addrMu closes it.
func TestKeepOnce_SerialisedWithUnbind(t *testing.T) {
	srv, priv, fi, _ := newAddrTestServer(t)
	if rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	inDel := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex // the fake interface is shared by two goroutines
	list, add, del := fi.list, fi.add, fi.del
	srv.addrList = func(i string) ([]net.IP, error) { mu.Lock(); defer mu.Unlock(); return list(i) }
	srv.addrAdd = func(i string, ip net.IP) error { mu.Lock(); defer mu.Unlock(); return add(i, ip) }
	srv.addrDel = func(i string, ip net.IP) error {
		mu.Lock()
		err := del(i, ip)
		mu.Unlock()
		close(inDel)
		<-release // the address is gone, the record is still there
		return err
	}

	unbindDone := make(chan int)
	go func() {
		rec := doAddrCall(t, srv, priv, "/unbind-address", "5.161.0.1")
		unbindDone <- rec.Code
	}()
	<-inDel
	keepDone := make(chan struct{})
	go func() {
		srv.keepBoundOnce()
		close(keepDone)
	}()
	select {
	case <-keepDone:
		t.Fatal("the keep look ran while unbind held addrMu")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if code := <-unbindDone; code != http.StatusOK {
		t.Fatalf("unbind: %d", code)
	}
	<-keepDone

	mu.Lock()
	defer mu.Unlock()
	if containsIP(fi.live, net.ParseIP("5.161.0.1")) {
		t.Fatal("the keep look put the address back after unbind removed it")
	}
	if recs, _, _ := listBoundRecords(srv.boundAddrDir); len(recs) != 0 {
		t.Fatalf("records left: %v", recs)
	}
}

func TestKeepOnce_AddFailureRecordedNotPanicking(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	fi.live = nil
	fi.addErr = errors.New("RTNETLINK answers: Operation not permitted")

	if r, f := srv.keepBoundOnce(); r != 0 || f != 1 {
		t.Fatalf("restored %d failed %d", r, f)
	}
	st := srv.addrState["5.161.0.1"]
	if st == nil || st.LastErr == "" || st.LostCount != 1 || st.RestoredCount != 0 {
		t.Fatalf("state %+v", st)
	}
	// The next tick tries again, and a still-missing address is one loss.
	if _, f := srv.keepBoundOnce(); f != 1 || len(fi.addCalls) != 2 || st.LostCount != 1 {
		t.Fatalf("second tick: failed %d calls %v lost %d", f, fi.addCalls, st.LostCount)
	}
	fi.addErr = nil
	if r, _ := srv.keepBoundOnce(); r != 1 || st.LastErr != "" || st.RestoredCount != 1 {
		t.Fatalf("recovery: restored %d state %+v", r, st)
	}

	// An add that claims success and changes nothing is a failure too.
	fi.live = nil
	fi.addSilent = true
	if _, f := srv.keepBoundOnce(); f != 1 || st.LastErr == "" {
		t.Fatalf("silent add: failed %d state %+v", f, st)
	}
}

// The journal gets a count, never the address.
func TestKeepLoop_LogsNoAddress(t *testing.T) {
	srv, _, fi, _ := newAddrTestServer(t)
	if err := writeBoundRecord(srv.boundAddrDir, net.ParseIP("5.161.0.1")); err != nil {
		t.Fatal(err)
	}
	fi.live = nil
	var logs bytes.Buffer
	srv.logf = func(f string, a ...any) { fmt.Fprintf(&logs, f+"\n", a...) }
	ticks := 0
	srv.sleep = func(d time.Duration, stop <-chan struct{}) bool {
		if d != defaultKeepEvery {
			t.Errorf("period %v, want %v", d, defaultKeepEvery)
		}
		ticks++
		if ticks == 1 {
			fi.live = nil // lost again
			fi.addErr = errors.New("ip addr add 5.161.0.1/32 dev eth0: exit status 2")
		}
		return ticks < 3
	}
	srv.boundAddrKeepLoop(nil)
	out := logs.String()
	if strings.Contains(out, "5.161.0.1") {
		t.Fatalf("the journal names the address:\n%s", out)
	}
	if !strings.Contains(out, "put back 1 bound address") || strings.Count(out, "could not be put back") != 1 {
		t.Fatalf("journal:\n%s", out)
	}
}

// What the loop saw is forgotten for an address that is no longer a
// record, so /identity cannot keep naming it.
func TestKeepState_PrunedOnUnbind(t *testing.T) {
	srv, priv, fi, _ := newAddrTestServer(t)
	if rec := doAddrCall(t, srv, priv, "/bind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	fi.live = []net.IP{net.ParseIP("203.0.113.9").To4()}
	srv.keepBoundOnce()
	if srv.addrState["5.161.0.1"] == nil {
		t.Fatal("no state after a restore")
	}
	if rec := doAddrCall(t, srv, priv, "/unbind-address", "5.161.0.1"); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	keys := []string{}
	for k := range srv.addrState {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) != 0 {
		t.Fatalf("state kept for %v", keys)
	}
}
