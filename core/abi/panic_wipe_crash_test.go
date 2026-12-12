package abi

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// PANIC-WIPE-CRASH (walk 2026-12-12): a panic wipe while connected
// crashed the app and erased nothing. See export_guard.go and
// wipe_marker.go.

// guarded runs f the way every C-ABI export runs its body: with
// exportGuard deferred (the same decision, without cgo types). It
// returns -1 when the guard answered for a panic, 0 otherwise; a panic
// the guard re-raises escapes to the test.
func guarded(call string, f func()) (rc int) {
	defer func() {
		if recoverExport(call, recover()) {
			rc = -1
		}
	}()
	f()
	return 0
}

// The teardown the VPN service runs (set_tunnel_refresh(false),
// clear_route, clear_tun_fd) and every other call behind an export,
// made after the engine was shut down and after a panic wipe: none of
// them may panic past the guard. The teardown calls must not even need
// the guard: they are no-ops without a Core.
func TestPanicWipe_EveryExportCallAfterTheWipeIsSafe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "daal")
	rig := newAutoRigIn(t, dir, autoFourRoutes)
	if res := rig.connectAuto(); res.RouteID == "" {
		t.Fatalf("not connected: %+v", res)
	}
	if err := PanicWipe(); err != nil {
		t.Fatal(err)
	}
	if loadedCore() != nil {
		t.Fatal("a Core is still loaded after the wipe")
	}

	// The teardown, called directly (no guard): defined answers.
	if _, err := SetTunnelRefresh(false); err != nil {
		t.Fatalf("set_tunnel_refresh(false) after the wipe: %v", err)
	}
	if err := ClearRoute(); err != nil {
		t.Fatalf("clear_route after the wipe: %v", err)
	}
	if _, err := ClearTunFD(); err != nil {
		t.Fatalf("clear_tun_fd after the wipe: %v", err)
	}
	if err := Shutdown(); err != nil {
		t.Fatalf("shutdown after the wipe: %v", err)
	}

	calls := map[string]func(){
		"engine_set_route":         func() { _ = SetRoute("r1") },
		"engine_clear_route":       func() { _ = ClearRoute() },
		"engine_set_mode":          func() { _ = SetMode("normal") },
		"engine_apply_cooldown":    func() { _ = ApplyCooldown("r1", 5) },
		"engine_stats_redacted":    func() { _, _ = StatsRedacted() },
		"engine_export_diag":       func() { _, _ = ExportDiagnostics() },
		"engine_import_sbp":        func() { _, _ = ImportSBP(filepath.Join(dir, "none.sbp")) },
		"engine_resolve_trust":     func() { _, _ = ResolveTrustPrompt("00", 0) },
		"engine_route_summary":     func() { _, _ = RouteSummary("r1") },
		"engine_available_routes":  func() { _, _ = AvailableRoutes() },
		"engine_throughput":        func() { _, _ = ThroughputSnapshot() },
		"engine_panic_wipe":        func() { _ = PanicWipe() },
		"engine_connect_auto":      func() { _, _ = ConnectAuto() },
		"engine_route_precheck":    func() { _, _ = RouteConnectPrecheck("r1") },
		"engine_route_delete":      func() { _ = RouteDelete("r1") },
		"engine_publisher_delete":  func() { _, _ = PublisherDelete("p") },
		"engine_diag_explain":      func() { _, _ = DiagnosticsExplain() },
		"engine_pointer_rotation":  func() { _, _ = PointerRotationStatus() },
		"engine_scheduler_status":  func() { _, _ = SchedulerStatus() },
		"engine_scheduler_tick":    func() { _ = SchedulerTick(time.Now()) },
		"engine_network_changed":   func() { _, _ = NetworkChanged("wifi", "", "") },
		"engine_network_facts":     func() { _, _ = NetworkFacts("wifi", "", 1, 0) },
		"engine_set_route_budget":  func() { _, _ = SetRouteBudget("r1", "x") },
		"engine_set_tun_fd":        func() { _, _ = SetTunFD(-1) },
		"engine_set_tunnel_ref":    func() { _, _ = SetTunnelRefresh(true) },
		"engine_set_tunnel_socks":  func() { _, _ = SetTunnelSocks("127.0.0.1", 1, "", "") },
		"engine_clear_tun_fd":      func() { _, _ = ClearTunFD() },
		"engine_set_auto_scope":    func() { _, _ = SetAutoScope("[]") },
		"engine_set_link_resolv":   func() { _, _ = SetLinkResolvers("[]") },
		"engine_set_auto_promo":    func() { SetAutoPromotion(true) },
		"engine_set_bulk":          func() { SetAllowBulkCapable(true) },
		"engine_set_experimental":  func() { SetExperimentalFamiliesEnabled(false) },
		"engine_set_push":          func() { _ = SetPushRendezvousEnabled(false) },
		"engine_subscription_list": func() { _, _ = SubscriptionList() },
		"engine_subscription_rm":   func() { _ = SubscriptionRemove("s") },
		"engine_unlock_secrets":    func() { _ = UnlockSecrets("0000") },
		"engine_standby_key":       func() { _, _ = StandbyKey("", "x") },
		"engine_survey_routes":     func() { _, _ = SurveyRoutes(false) },
		"engine_relaypack_refresh": func() { _, _ = RelayPackRefresh("p") },
		"engine_share_end":         func() { _ = ShareEnd("s") },
		"engine_fountain_next":     func() { _, _ = FountainNextFrame("s") },
		"engine_field_status":      func() { _, _ = FieldProbeStatus() },
		"engine_field_cancel":      func() { _ = FieldProbeCancel("x") },
		"engine_field_discard":     func() { _, _ = FieldProbeDiscard() },
		"engine_bootstrap_status":  func() { _, _ = BootstrapStatus() },
		"engine_uri_detect":        func() { _, _ = URIDetect("x") },
		"engine_redistribute":      func() { _ = RedistributeRoute("r1", "00") },
	}
	for name, f := range calls {
		rc := guarded(name, f)
		if rc != 0 && rc != -1 {
			t.Fatalf("%s: rc %d", name, rc)
		}
	}
	// What the guard answered for is in recent_errors under the call's
	// own name, with a fixed text.
	for _, e := range recentErrors() {
		if e.Text == "engine not running" && !strings.HasPrefix(e.Call, "engine_") {
			t.Fatalf("guard entry without a call name: %+v", e)
		}
	}
}

// The guard answers only for "the engine is not running". A panic with
// a Core loaded is a bug and must still take the process down: going on
// with a lock held would be worse.
func TestExportGuard_OnlyTheEngineNotRunning(t *testing.T) {
	if recoverExport("engine_x", nil) {
		t.Fatal("no panic, yet answered")
	}
	// No Core loaded: mustCore's panic, and any panic at all (a call
	// that took the Core just before Shutdown).
	if loadedCore() != nil {
		t.Skip("a Core is loaded by another test")
	}
	if guarded("engine_clear_route", func() { mustCore() }) != -1 {
		t.Fatal("mustCore's panic was not answered")
	}
	if guarded("engine_stats_redacted", func() { var p *Core; _ = p.stateDir }) != -1 {
		t.Fatal("a panic without a Core was not answered")
	}

	rig := newAutoRig(t, autoFourRoutes)
	_ = rig
	if guarded("engine_x", func() { panic(errNotInitialized) }) != -1 {
		t.Fatal("the not-initialized panic was not answered with a Core loaded")
	}
	bug := errors.New("a real bug")
	func() {
		defer func() {
			if r := recover(); r != bug {
				t.Fatalf("a bug with a Core loaded was answered, not raised: %v", r)
			}
		}()
		guarded("engine_x", func() { panic(bug) })
	}()
}

// Every export defers the guard, first, under its own name. Three
// exports never touch the Core (the version string and the probe
// stubs) and are left as they are.
func TestExportGuard_EveryExportIsGuarded(t *testing.T) {
	files, err := filepath.Glob("*_export.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no export files: %v", err)
	}
	exempt := map[string]bool{
		"engine_version": true, "engine_probe_udp": true, "engine_probe_dns": true, "engine_probe_tcp443": true,
	}
	exportRe := regexp.MustCompile(`(?m)^//export (\w+)\n((?:.*\n)*?)`)
	n := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, m := range exportRe.FindAllStringSubmatchIndex(src, -1) {
			name := src[m[2]:m[3]]
			n++
			if exempt[name] {
				continue
			}
			rest := src[m[1]:]
			brace := strings.Index(rest, "{\n")
			if brace < 0 {
				t.Fatalf("%s: %s has no body", f, name)
			}
			first := strings.TrimSpace(strings.SplitN(rest[brace+2:], "\n", 2)[0])
			want1 := `defer exportGuard("` + name + `", &rc)`
			want2 := `defer exportGuardVoid("` + name + `")`
			if first != want1 && first != want2 {
				t.Errorf("%s: %s does not defer the guard first (got %q)", f, name, first)
			}
		}
	}
	if n < 70 {
		t.Fatalf("only %d exports found", n)
	}
}

// The marker is written before anything is removed and cleared last; a
// wipe that completes leaves neither the state nor the marker.
func TestPanicWipe_MarkerFirstAndLast(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "daal")
	newAutoRigIn(t, dir, autoFourRoutes)
	if wipePending(dir) {
		t.Fatal("a marker before any wipe")
	}
	if err := PanicWipe(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("state after the wipe: %v", err)
	}
	if wipePending(dir) {
		t.Fatal("the marker outlived a finished wipe")
	}
	if got := WipeMarkerPath(dir + "/"); got != dir+WipeMarkerSuffix {
		t.Fatalf("marker path %q", got)
	}
}

// The shell writes the marker before its own steps and has more after
// the engine's wipe (earlier copies of the state beside it): the engine
// removes the state but leaves a marker it did not write, so a process
// killed between the two still finishes at the next start.
func TestPanicWipe_AMarkerTheShellWroteOutlivesTheEnginesWipe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "daal")
	newAutoRigIn(t, dir, autoFourRoutes)
	if err := writeWipeMarker(dir); err != nil {
		t.Fatal(err)
	}
	if err := PanicWipe(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("state after the wipe: %v", err)
	}
	if !wipePending(dir) {
		t.Fatal("the engine cleared the shell's marker before the shell had finished")
	}
}

// A wipe cut off after its marker (the process died, as on the Sony):
// the next Init finishes it before anything is opened, so nothing of
// the old state is loaded, and the marker goes last.
func TestPanicWipe_AnInterruptedWipeIsFinishedByTheNextInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "daal")
	rig := newAutoRigIn(t, dir, autoFourRoutes)
	if rows, err := rig.c.store.ListRoutes(); err != nil || len(rows) != len(autoFourRoutes) {
		t.Fatalf("seeded: %d %v", len(rows), err)
	}
	// The process "dies" right after the marker: shut down without the
	// rest of the wipe (the state stays on disk).
	if err := writeWipeMarker(dir); err != nil {
		t.Fatal(err)
	}
	if err := Shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir)); err != nil {
		t.Fatalf("the state should still be there before the restart: %v", err)
	}
	body, _ := os.ReadFile(WipeMarkerPath(dir))
	if string(body) != wipeMarkerBody {
		t.Fatalf("the marker holds %q", body)
	}

	if err := Init(dir, "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Shutdown() })
	rows, err := mustCore().store.ListRoutes()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("an interrupted wipe left %d routes loaded", len(rows))
	}
	if wipePending(dir) {
		t.Fatal("the marker outlived the finished wipe")
	}
}

// A marker whose wipe cannot be finished fails Init: nothing the person
// asked to be gone is loaded.
func TestPanicWipe_UnfinishableWipeFailsInit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notours")
	if strings.Contains(dir, "daal") {
		t.Skip("the temp directory itself passes the state-directory rule")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeWipeMarker(dir); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir, "warn"); !errors.Is(err, errWipeUnfinished) {
		_ = Shutdown()
		t.Fatalf("Init with an unfinishable wipe: %v", err)
	}
	if loadedCore() != nil {
		t.Fatal("a Core was published")
	}
}
