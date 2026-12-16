package abi

import (
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daal/core/engine"
)

// desktopEngine makes this test binary a real engine on a desktop OS for
// the length of a test: the data plane linked, no TUN from a host
// (inletOptional off). The suite's own default (dataplane_testhook_test.go)
// is the opposite, so every other test keeps testing routes.
func desktopEngine(t *testing.T) {
	t.Helper()
	saved := proxyInboundLinked
	dataPlaneLinked, inletOptional, proxyInboundLinked = true, false, true
	t.Cleanup(func() {
		dataPlaneLinked, inletOptional, proxyInboundLinked = true, true, saved
		engine.ClearProxyInbound()
	})
	engine.ClearProxyInbound()
}

func initWithSamplePack(t *testing.T) {
	t.Helper()
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	verdict, _ := ImportSBP(filepath.Join(samplesDir, "signed-A.sbp"))
	fp := extractField(verdict, "Fingerprint")
	if fp == "" {
		t.Fatalf("could not parse fingerprint from verdict: %s", verdict)
	}
	if _, err := ResolveTrustPrompt(fp, 0); err != nil {
		t.Fatalf("resolve trust: %v", err)
	}
}

func setProxy(t *testing.T, body string) ProxyModeStatus {
	t.Helper()
	out, err := SetProxyModeJSON(body)
	if err != nil {
		t.Fatalf("SetProxyModeJSON(%s): %v", body, err)
	}
	var st ProxyModeStatus
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("answer %q: %v", out, err)
	}
	return st
}

func portOf(t *testing.T, listen string) int {
	t.Helper()
	_, p, err := net.SplitHostPort(listen)
	if err != nil {
		t.Fatalf("listen %q: %v", listen, err)
	}
	var n int
	for _, c := range p {
		n = n*10 + int(c-'0')
	}
	return n
}

// #6: who may turn proxy mode on, and the idempotent rule.
func TestSetProxyMode(t *testing.T) {
	initWithSamplePack(t)

	// Android / iOS (the suite's default): no proxy mode.
	if st := setProxy(t, `{"enabled":true}`); st.Result != ProxyModeNoProxyMode || st.Capable || st.Enabled {
		t.Fatalf("inletOptional (mobile): %+v, want no_proxy_mode", st)
	}
	desktopEngine(t)
	// The stub on a desktop OS: no proxy mode.
	dataPlaneLinked = false
	if st := setProxy(t, `{"enabled":true}`); st.Result != ProxyModeNoProxyMode || st.Capable {
		t.Fatalf("stub: %+v, want no_proxy_mode", st)
	}
	// A real engine without the proxy inbound (no daal_proxy): no proxy
	// mode either.
	dataPlaneLinked, proxyInboundLinked = true, false
	if st := setProxy(t, `{"enabled":true}`); st.Result != ProxyModeNoProxyMode || st.Capable {
		t.Fatalf("no daal_proxy: %+v, want no_proxy_mode", st)
	}
	proxyInboundLinked = true

	for _, bad := range []string{`{}`, `{"enabled":true,"port":80}`, `{"enabled":true,"port":70000}`,
		`{"enabled":true,"listen":"0.0.0.0"}`, `not json`, `{"enabled":true}{"enabled":false}`} {
		if st := setProxy(t, bad); st.Result != ProxyModeBadRequest || st.Enabled {
			t.Errorf("%s: %+v, want bad_request and nothing changed", bad, st)
		}
	}

	st := setProxy(t, `{"enabled":true,"port":0}`)
	if st.Result != ProxyModeOK || !st.Capable || !st.Enabled || st.PortMoved {
		t.Fatalf("enable with a draw: %+v", st)
	}
	if !strings.HasPrefix(st.Listen, "127.0.0.1:") {
		t.Fatalf("listen %q is not loopback", st.Listen)
	}
	p := portOf(t, st.Listen)
	if p < engine.ProxyPortMin || p > engine.ProxyPortMax {
		t.Fatalf("drew %d, outside %d-%d", p, engine.ProxyPortMin, engine.ProxyPortMax)
	}
	// The same state again: ok, nothing changes (the shell calls this
	// before every connect).
	for _, same := range []string{`{"enabled":true}`, `{"enabled":true,"port":` + itoa(p) + `}`} {
		if st2 := setProxy(t, same); st2.Result != ProxyModeOK || st2.Listen != st.Listen || st2.PortMoved {
			t.Errorf("%s: %+v, want ok and the same %s", same, st2, st.Listen)
		}
	}

	// A route runs: the same request is still ok; a change is busy.
	c := loadedCore()
	c.mu.Lock()
	c.activeRoute = "sample-route-1"
	c.mu.Unlock()
	if st2 := setProxy(t, `{"enabled":true,"port":`+itoa(p)+`}`); st2.Result != ProxyModeOK {
		t.Errorf("same request while a route runs: %+v, want ok (a route switch)", st2)
	}
	other := p + 1
	if other > engine.ProxyPortMax {
		other = p - 1
	}
	if st2 := setProxy(t, `{"enabled":true,"port":`+itoa(other)+`}`); st2.Result != ProxyModeBusy || st2.Listen != st.Listen {
		t.Errorf("another port while a route runs: %+v, want busy and unchanged", st2)
	}
	if st2 := setProxy(t, `{"enabled":false}`); st2.Result != ProxyModeBusy || !st2.Enabled {
		t.Errorf("off while a route runs: %+v, want busy and unchanged", st2)
	}
	c.mu.Lock()
	c.activeRoute = ""
	c.mu.Unlock()

	// A connect holds the engine (Core.mu): a change waits, then is busy.
	saved := proxyModeLockWait
	proxyModeLockWait = 50 * time.Millisecond
	t.Cleanup(func() { proxyModeLockWait = saved })
	c.mu.Lock()
	t0 := time.Now()
	st2 := setProxy(t, `{"enabled":true,"port":`+itoa(other)+`}`)
	same := setProxy(t, `{"enabled":true}`)
	c.mu.Unlock()
	if st2.Result != ProxyModeBusy || time.Since(t0) > time.Second {
		t.Errorf("a change while a connect holds the engine: %+v after %v, want busy at once", st2, time.Since(t0))
	}
	if same.Result != ProxyModeOK {
		t.Errorf("the same request while a connect holds the engine: %+v, want ok", same)
	}

	// The stored port is taken by another program: a new one is drawn.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	held := ln.Addr().(*net.TCPAddr).Port
	if st2 := setProxy(t, `{"enabled":false}`); st2.Result != ProxyModeOK || st2.Enabled || st2.Listen != "" {
		t.Fatalf("off: %+v", st2)
	}
	st3 := setProxy(t, `{"enabled":true,"port":`+itoa(held)+`}`)
	if st3.Result != ProxyModeOK || !st3.PortMoved || portOf(t, st3.Listen) == held {
		t.Errorf("a held port: %+v, want ok, port_moved and another port", st3)
	}
	if q := portOf(t, st3.Listen); q < engine.ProxyPortMin || q > engine.ProxyPortMax {
		t.Errorf("redrawn port %d outside the range", q)
	}

	// The diagnostics say so.
	body, err := ExportDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ProxyMode map[string]any `json:"proxy_mode"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ProxyMode["capable"] != true || doc.ProxyMode["enabled"] != true || doc.ProxyMode["listen"] != st3.Listen {
		t.Errorf("diagnostics proxy_mode = %v", doc.ProxyMode)
	}
	// ClearRoute does not turn it off: the host does, on disconnect.
	if err := ClearRoute(); err != nil {
		t.Fatal(err)
	}
	if !engine.ProxyModeOn() {
		t.Error("ClearRoute turned proxy mode off")
	}
}

// Shutdown ends proxy mode: a later Init in the same process (a panic
// wipe, then a fresh start) begins with it off, not on a dead port.
func TestShutdown_EndsProxyMode(t *testing.T) {
	desktopEngine(t)
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	if st := setProxy(t, `{"enabled":true}`); st.Result != ProxyModeOK || !st.Enabled {
		t.Fatalf("enable: %+v", st)
	}
	Shutdown()
	if err := Init(t.TempDir(), "warn"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown() })
	body, err := ExportDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ProxyMode map[string]any `json:"proxy_mode"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.ProxyMode["enabled"] != false || doc.ProxyMode["listen"] != "" {
		t.Errorf("after Shutdown and Init, proxy_mode = %v, want off", doc.ProxyMode)
	}
	if engine.ProxyModeOn() {
		t.Error("engine.ProxyModeOn after Shutdown")
	}
}

// #7: canCarry. A desktop engine with neither a TUN nor proxy mode
// refuses every way a route can be started, and says no_inlet; the stub
// still says no_data_plane first; a mobile OS is unchanged.
func TestCanCarry_DesktopNeedsAWayIn(t *testing.T) {
	initWithSamplePack(t)
	desktopEngine(t)
	engine.SetCurrentTunFD(-1)

	if err := SetRoute("sample-route-1"); !errors.Is(err, ErrNoInlet) {
		t.Fatalf("SetRoute with no way in = %v, want ErrNoInlet", err)
	}
	if got := routeErrorSummary(ErrNoInlet); got != "result=no_inlet" {
		t.Errorf("routeErrorSummary = %q", got)
	}
	body, err := ConnectAuto()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"verdict":"no_inlet"`) || strings.Contains(body, `"connected":true`) {
		t.Errorf("ConnectAuto with no way in = %s, want verdict no_inlet", body)
	}
	pre, err := RouteConnectPrecheck("sample-route-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pre, `"refused":"no_inlet"`) {
		t.Errorf("precheck = %s, want refused no_inlet", pre)
	}
	if got := loadedCore().pm.Posture(); string(got) != "NoRoute" {
		t.Errorf("posture after the refusals = %s, want NoRoute", got)
	}

	// The stub: no_data_plane, before anything else.
	dataPlaneLinked = false
	if err := SetRoute("sample-route-1"); !errors.Is(err, ErrNoDataPlane) {
		t.Errorf("stub SetRoute = %v, want ErrNoDataPlane", err)
	}
	if body, _ := ConnectAuto(); !strings.Contains(body, `"verdict":"no_data_plane"`) {
		t.Errorf("stub ConnectAuto = %s", body)
	}
	dataPlaneLinked = true

	// A way in: proxy mode on, or a TUN. Neither refuses.
	if st := setProxy(t, `{"enabled":true}`); st.Result != ProxyModeOK {
		t.Fatalf("proxy on: %+v", st)
	}
	if !canCarry() {
		t.Error("canCarry false with proxy mode on")
	}
	if err := SetRoute("sample-route-1"); errors.Is(err, ErrNoInlet) || errors.Is(err, ErrNoDataPlane) {
		t.Errorf("SetRoute with proxy mode on = %v", err)
	}
	_ = ClearRoute()
	if st := setProxy(t, `{"enabled":false}`); st.Result != ProxyModeOK {
		t.Fatalf("proxy off: %+v", st)
	}
	engine.SetCurrentTunFD(1000)
	t.Cleanup(func() { engine.SetCurrentTunFD(-1) })
	if !canCarry() {
		t.Error("canCarry false with a TUN held")
	}
	engine.SetCurrentTunFD(-1)

	// Android / iOS: nothing changes, with no TUN and no proxy mode.
	inletOptional = true
	if !canCarry() {
		t.Error("canCarry false on a mobile OS")
	}
	if pre, _ := RouteConnectPrecheck("sample-route-1"); strings.Contains(pre, "no_inlet") {
		t.Errorf("mobile precheck = %s", pre)
	}
}
