package abi

// The bootstrap-pointer layer is retired (wave 1: LAD-3, LAD-3B,
// M-BOOT-DNS, W3-1). Its embedded pointers name placeholder hosts under
// .example, and every try asked the phone's own resolver for a name with
// the app's name in it. These tests prove at the dialer seam, not by
// reading, that none of the three callers dials anything for it: the
// scheduler's tick, the developer button, and the freshness walk.
//
// The seam is the process-wide dialer factory (refresh.SetGlobalDialer):
// bootstrapDialer and every refresher take it before anything else, and a
// name is only ever resolved inside a dialer. A dialer that records and
// refuses therefore sees every connection, and every lookup, that would
// have left the phone.

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"daal/bundle-go/bundle"
	"daal/core/bootstrap"
	"daal/core/bootstrap/embedded"
	"daal/core/refresh"
)

type recordingDialer struct {
	mu    sync.Mutex
	addrs []string
}

func (d *recordingDialer) DialContext(_ context.Context, _, address string) (net.Conn, error) {
	d.mu.Lock()
	d.addrs = append(d.addrs, address)
	d.mu.Unlock()
	return nil, errors.New("dial refused (test)")
}

func (d *recordingDialer) dialled() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.addrs...)
}

// placeholderHost: a host under a name reserved for examples, which no
// real deployment can own.
func placeholderHost(address string) bool {
	host := address
	if h, _, err := net.SplitHostPort(address); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "example" || strings.HasSuffix(host, ".example") || strings.Contains(host, "daal.example")
}

func installRecordingDialer(t *testing.T) (*recordingDialer, *int) {
	t.Helper()
	rec := &recordingDialer{}
	calls := 0
	var mu sync.Mutex
	refresh.SetTunnelRequired(false)
	refresh.SetGlobalDialer(func() (bootstrap.Dialer, bool, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return rec, false, nil
	})
	t.Cleanup(func() {
		refresh.SetGlobalDialer(nil)
		refresh.SetTunnelRequired(false)
	})
	return rec, &calls
}

// The premise: the embedded pointers really are placeholders, so a dial
// of them is what the tests below would catch.
func TestPointerLayer_EmbeddedPointersArePlaceholders(t *testing.T) {
	m, err := embedded.LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, set := range []bootstrap.PointerSet{m.PrimaryPointers, m.FallbackPointers} {
		for _, p := range set.Pointers {
			n++
			host := strings.TrimPrefix(p.URL, "https://")
			if i := strings.IndexByte(host, '/'); i >= 0 {
				host = host[:i]
			}
			if !placeholderHost(host) {
				t.Fatalf("an embedded pointer names a real-looking host; this test no longer proves anything")
			}
		}
	}
	if n == 0 {
		t.Fatal("no embedded pointers")
	}
}

// A scheduler tick with no route makes no dial and no lookup: the
// bootstrap task is no longer planned, and nothing else is due on a phone
// with no route and no pack.
func TestPointerLayer_TickWithNoRouteDialsNothing(t *testing.T) {
	SetBootstrapManifestForTest(nil)
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	rec, calls := installRecordingDialer(t)

	start := time.Now().UTC()
	for i := 0; i < 3; i++ {
		// A day apart, so anything on a daily cadence would be due.
		if err := SchedulerTick(start.Add(time.Duration(i) * 25 * time.Hour)); err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
	}
	if got := rec.dialled(); len(got) != 0 {
		t.Fatalf("a tick with no route dialled %d addresses", len(got))
	}
	if *calls != 0 {
		t.Fatalf("a tick with no route asked for a dialer %d times", *calls)
	}
	status, err := SchedulerStatus()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(status, `"kind":"bootstrap"`) {
		t.Fatalf("the scheduler still lists the retired bootstrap task: %s", status)
	}
}

// The developer button answers "retired", dials nothing, and pins no
// fixture publisher as official.
func TestPointerLayer_ButtonIsRetired(t *testing.T) {
	SetBootstrapManifestForTest(nil)
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	rec, calls := installRecordingDialer(t)

	body, err := BootstrapRefresh(500)
	if err != nil {
		t.Fatalf("BootstrapRefresh: %v", err)
	}
	if !strings.Contains(body, `"reason":"retired"`) || strings.Contains(body, `"directory_fetched":true`) {
		t.Fatalf("answer %s", body)
	}
	if got := rec.dialled(); len(got) != 0 || *calls != 0 {
		t.Fatalf("the button dialled %d addresses (%d dialer requests)", len(got), *calls)
	}
	// engine_bootstrap_install_seeds is retired with it: it used to pin the
	// same fixture keys at trust "official" (PinTier1).
	seeds, err := BootstrapInstallSeeds()
	if err != nil {
		t.Fatalf("BootstrapInstallSeeds: %v", err)
	}
	if seeds != `{"installed_count":0,"skipped_existing":0}` {
		t.Fatalf("install seeds answer %s", seeds)
	}
	if rows, err := mustCore().store.ListRoutes(); err != nil || len(rows) != 0 {
		t.Fatalf("install seeds imported routes: %d %v", len(rows), err)
	}
	m, err := embedded.LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	c := mustCore()
	for fp := range m.PublisherRootPubs {
		if _, err := c.store.GetPublisher(fp); err == nil {
			t.Fatal("a fixture publisher was pinned by the retired refresh or install seeds")
		}
	}
	if _, err := c.store.GetPublisher(bundle.PublisherFingerprint(m.ProjectRootPub).Hex); err == nil {
		t.Fatal("the fixture project root was pinned by the retired refresh or install seeds")
	}
}

// A freshness walk whose mirrors all fail ends there: it dials the pack's
// own mirrors (through the recording dialer, refused) and nothing under
// .example. Before wave 1 the same walk went on to the pointer layer.
func TestPointerLayer_FreshnessWalkDoesNotReachIt(t *testing.T) {
	SetBootstrapManifestForTest(nil)
	dir := t.TempDir()
	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	v := importFixture(t, freshnessFixture)
	if _, err := ResolveTrustPrompt(v.Fingerprint, 0); err != nil {
		t.Fatalf("ResolveTrustPrompt: %v", err)
	}
	rec, _ := installRecordingDialer(t)

	rp, err := ensureRelayPackRefresh()
	if err != nil {
		t.Fatal(err)
	}
	rp.LadderCarriers = []refresh.Carrier{}
	rp.PerURLTimeout = 200 * time.Millisecond
	rp.TotalBudget = 2 * time.Second
	for _, run := range []func() (refresh.RelayPackResult, error){
		func() (refresh.RelayPackResult, error) { return rp.Refresh(context.Background(), fixturePackID) },
		func() (refresh.RelayPackResult, error) { return rp.RefreshUser(context.Background(), fixturePackID) },
	} {
		res, _ := run()
		if res.Recovered {
			t.Fatalf("the walk reports a pointer recovery: %+v", res)
		}
	}
	got := rec.dialled()
	if len(got) == 0 {
		t.Fatal("premise: the walk dialled nothing at all, so it proves nothing")
	}
	for _, a := range got {
		if placeholderHost(a) {
			t.Fatalf("the freshness walk dialled a placeholder host")
		}
		if !strings.HasSuffix(strings.SplitN(a, ":", 2)[0], ".invalid") {
			t.Fatalf("the walk dialled something other than the pack's own mirrors")
		}
	}
}
