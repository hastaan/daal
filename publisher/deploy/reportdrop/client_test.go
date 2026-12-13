package reportdrop_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"daal/publisher/deploy/reportdrop"
	"daal/publisher/deploy/reportdrop/reportdroptest"
)

func deployed(t *testing.T) (*reportdroptest.Fake, string, []byte) {
	t.Helper()
	f := reportdroptest.New()
	t.Cleanup(f.Close)
	key, _ := reportdrop.NewKey()
	code, _, err := reportdrop.Script(key)
	if err != nil {
		t.Fatal(err)
	}
	u, err := f.Deploy(code)
	if err != nil {
		t.Fatal(err)
	}
	return f, u, key
}

func client(t *testing.T, f *reportdroptest.Fake, u string, key []byte) *reportdrop.Client {
	t.Helper()
	c, err := reportdrop.NewClient(u, key, f.Network())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestClient_PingSelftestRoundTrip(t *testing.T) {
	f, u, key := deployed(t)
	c := client(t, f, u, key)
	ctx := context.Background()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := c.Selftest(ctx); err != nil {
		t.Fatalf("selftest: %v", err)
	}
	if n := len(f.Files(u)); n != 0 {
		t.Errorf("the selftest left %d files", n)
	}

	// A tester's parts: upload, list, fetch, delete.
	slot, _ := reportdrop.NewSlot()
	rid, _ := reportdrop.NewRID()
	parts := [][]byte{bytes.Repeat([]byte{1}, 32<<10), []byte("tail")}
	for i, p := range parts {
		if w, err := c.Upload(ctx, slot, rid, i+1, 2, p); err != nil || w != "ok" {
			t.Fatalf("upload %d: %s %v", i, w, err)
		}
	}
	files, next, err := c.List(ctx, "", 200)
	if err != nil || len(files) != 2 || next != "" {
		t.Fatalf("list %v %q %v", files, next, err)
	}
	for _, fl := range files {
		pn, ok := reportdrop.ParseName(fl.Name)
		if !ok || pn.Slot != slot || pn.RID != rid {
			t.Fatalf("name %q", fl.Name)
		}
		got, err := c.Fetch(ctx, fl.ID)
		if err != nil || !bytes.Equal(got, parts[pn.I-1]) {
			t.Fatalf("fetch %d: %v", pn.I, err)
		}
	}
	n, err := c.Delete(ctx, []string{files[0].ID, files[1].ID})
	if err != nil || n != 2 || len(f.Files(u)) != 0 || f.Counter(u) != 0 {
		t.Fatalf("delete n=%d err=%v left=%d", n, err, len(f.Files(u)))
	}

	// Revoke one slot: its uploads are refused, another slot's are not.
	other, _ := reportdrop.NewSlot()
	if err := c.Revoke(ctx, slot); err != nil {
		t.Fatal(err)
	}
	if w, _ := c.Upload(ctx, slot, rid, 1, 1, []byte("x")); w != reportdrop.AnsRevoked {
		t.Errorf("revoked slot: %s", w)
	}
	if w, _ := c.Upload(ctx, other, rid, 1, 1, []byte("x")); w != "ok" {
		t.Errorf("other slot: %s", w)
	}
	if err := c.Unrevoke(ctx, slot); err != nil || len(f.Revoked(u)) != 0 {
		t.Fatalf("unrevoke %v %v", err, f.Revoked(u))
	}
	if sw, err := c.Sweep(ctx); err != nil || sw != 0 {
		t.Errorf("sweep %d %v", sw, err)
	}
	f.Age(u, 31*24*time.Hour)
	if sw, err := c.Sweep(ctx); err != nil || sw != 1 {
		t.Errorf("sweep after a month: %d %v", sw, err)
	}
}

func TestClient_Failures(t *testing.T) {
	ctx := context.Background()
	f, u, key := deployed(t)

	// Another key: the address answers, but it is not this inbox.
	other, _ := reportdrop.NewKey()
	if err := client(t, f, u, other).Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindNotDrop {
		t.Errorf("another key: %v", err)
	}
	// Another web app (the update channel's script, say).
	stranger := f.DeployStranger()
	if err := client(t, f, stranger, key).Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindNotDrop {
		t.Errorf("a stranger script: %v", err)
	}
	// A sign-in page.
	f.SignInWall = true
	if err := client(t, f, u, key).Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindNotDrop {
		t.Errorf("sign-in page: %v", err)
	}
	f.SignInWall = false
	// A redirect anywhere but script.googleusercontent.com is not followed.
	f.RedirectTo = "www.google.com"
	if err := client(t, f, u, key).Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindUnreachable {
		t.Errorf("foreign redirect: %v", err)
	}
	f.RedirectTo = ""
	// No network.
	f.Down = true
	err := client(t, f, u, key).Ping(ctx)
	if reportdrop.KindOf(err) != reportdrop.KindUnreachable {
		t.Errorf("down: %v", err)
	}
	if strings.Contains(err.Error(), "macros") {
		t.Errorf("the error names the address: %v", err)
	}
	f.Down = false
	// A clock 10 minutes off: the inbox refuses the op.
	c := client(t, f, u, key)
	c.Now = func() time.Time { return time.Now().Add(-10 * time.Minute) }
	if err := c.Ping(ctx); reportdrop.KindOf(err) != reportdrop.KindNotDrop {
		t.Errorf("stale clock: %v", err)
	}
	// Drive refuses: the selftest says drive.
	f.DriveFail = true
	if err := client(t, f, u, key).Selftest(ctx); reportdrop.KindOf(err) != reportdrop.SelftestDrive {
		t.Errorf("drive failing: %v", err)
	}
	f.DriveFail = false
	f.ReadCorrupt = true
	if err := client(t, f, u, key).Selftest(ctx); reportdrop.KindOf(err) != reportdrop.SelftestDrive {
		t.Errorf("read-back differs: %v", err)
	}
	f.ReadCorrupt = false
	// Errors never carry the key or a token.
	for _, e := range []error{err} {
		if e != nil && (strings.Contains(e.Error(), reportdrop.Token(key, reportdrop.ReservedSlot))) {
			t.Error("an error carries a token")
		}
	}
	// Bad addresses are refused before any connection.
	for _, bad := range []string{"https://script.google.com/macros/s/short/exec", u + "?x=1", "http://script.google.com/macros/s/AKfyabcdefghijklmnopqrstuvwxyz/exec"} {
		if _, err := reportdrop.NewClient(bad, key, f.Network()); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestFake_QuotaAndFull(t *testing.T) {
	f, u, key := deployed(t)
	c := client(t, f, u, key)
	ctx := context.Background()
	slot, _ := reportdrop.NewSlot()
	rid, _ := reportdrop.NewRID()
	for i := 0; i < reportdroptest.SlotPartsDay; i++ {
		if w, err := c.Upload(ctx, slot, rid, 1, 1, []byte{byte(i)}); w != "ok" {
			t.Fatalf("part %d: %s %v", i, w, err)
		}
	}
	if w, _ := c.Upload(ctx, slot, rid, 1, 1, []byte{1}); w != reportdrop.AnsQuota {
		t.Errorf("part 161: %s", w)
	}
	f.Busy = true
	other, _ := reportdrop.NewSlot()
	if w, _ := c.Upload(ctx, other, rid, 1, 1, []byte{1}); w != reportdrop.AnsBusy {
		t.Errorf("busy: %s", w)
	}
}
