package abi

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"daal/core/engine"
)

// Proxy mode (specs/desktop-proxy-mode-v1.md §2.6): the desktop's way
// in for traffic. No TUN, no admin rights: the engine's instance listens
// on 127.0.0.1:<port> (sing-box `mixed`: HTTP CONNECT, HTTP
// absolute-form, SOCKS4/5) and the desktop shell points the OS system
// proxy at it. The engine-side state is core/engine proxymode.go; this
// file is the ABI's half — who may turn it on, when, and what a host
// is told.
//
// Only a real engine built with the proxy inbound (`daal_proxy`) on a
// desktop OS is capable: never the stub (no data plane), never a build
// without the tag, never android/ios (their host always hands the engine a TUN,
// inletOptional). Android never calls this; its Rust host loads the
// export as an optional symbol.

// Result codes of SetProxyMode, in the `result` member of the answer
// and as result=<code> in recent_errors.
const (
	ProxyModeOK            = "ok"
	ProxyModeNoProxyMode   = "no_proxy_mode"
	ProxyModeBusy          = "busy"
	ProxyModeBadRequest    = "bad_request"
	proxyModeNotInitedText = "abi: not initialized"
)

var (
	// ErrNoProxyMode: the stub, or GOOS android/ios.
	ErrNoProxyMode = errors.New("abi: this engine has no proxy mode (stub build, or a mobile OS)")
	// ErrProxyModeBusy: a route is running (or a connect holds the
	// engine) and the request would change the mode or the port.
	ErrProxyModeBusy = errors.New("abi: proxy mode cannot change while a route runs")
	// ErrProxyModeBadRequest: unparseable, an unknown member, no
	// `enabled`, or a port outside 1024-65535.
	ErrProxyModeBadRequest = errors.New("abi: bad proxy mode request")
)

// ProxyModeRequest is engine_set_proxy_mode's argument:
//
//	{"enabled": true, "port": 34567}   port 0 (or absent) = draw one
//	{"enabled": false}                 back to "a TUN is needed"
type ProxyModeRequest struct {
	Enabled *bool `json:"enabled"`
	Port    int   `json:"port,omitempty"`
}

// ProxyModeStatus is the answer, refusals included.
type ProxyModeStatus struct {
	// Result is ok | no_proxy_mode | busy | bad_request.
	Result string `json:"result"`
	// Capable: this engine can run proxy mode at all.
	Capable bool `json:"capable"`
	// Enabled and Listen describe the state AFTER the call (unchanged
	// by a refusal). Listen is "127.0.0.1:<port>", or "" when off.
	Enabled bool   `json:"enabled"`
	Listen  string `json:"listen"`
	// PortMoved: the port the host asked for could not be bound, and
	// the engine drew another. The host stores the new one.
	PortMoved bool `json:"port_moved"`
}

// proxyInboundLinked mirrors engine.HasProxyInbound (a `daal_proxy`
// build). A var only so the package's tests can pin it.
var proxyInboundLinked = engine.HasProxyInbound

// proxyModeCapable: a real engine, with the proxy inbound, on a desktop
// OS.
func proxyModeCapable() bool { return dataPlaneLinked && proxyInboundLinked && !inletOptional }

// proxyModeMu serialises SetProxyMode calls with each other.
var proxyModeMu sync.Mutex

// proxyModeLockWait bounds how long SetProxyMode waits for Core.mu
// before answering busy. A connect (engine_set_route,
// engine_connect_auto) holds Core.mu for as long as it runs; a
// diagnostics read holds it for a moment. A var so a test can shorten
// it.
var proxyModeLockWait = 2 * time.Second

// SetProxyMode turns proxy mode on (with the port the host stored, or a
// fresh draw) or off. It takes effect at the next instance start.
//
// IDEMPOTENT: a request equal to the current state (on, and port 0 or
// the same port; or off while off) succeeds even while a route runs and
// changes nothing. The desktop shell calls it before every connect, and
// a connect while connected is a route switch. Only a CHANGE while a
// route runs, a connect holds the engine, or an automatic pass is trying
// is refused busy.
//
// ClearRoute does not turn proxy mode off; the host does, on
// disconnect, so a later connect cannot inherit a stale mode.
//
// The status is always filled in; the error is ErrNoProxyMode,
// ErrProxyModeBusy, ErrProxyModeBadRequest, or "not initialized".
func SetProxyMode(req ProxyModeRequest) (ProxyModeStatus, error) {
	c := loadedCore()
	if c == nil {
		return ProxyModeStatus{Result: ProxyModeNoProxyMode}, errors.New(proxyModeNotInitedText)
	}
	proxyModeMu.Lock()
	defer proxyModeMu.Unlock()
	st := currentProxyModeStatus()
	if !st.Capable {
		st.Result = ProxyModeNoProxyMode
		return st, ErrNoProxyMode
	}
	if req.Enabled == nil || (*req.Enabled && req.Port != 0 && (req.Port < 1024 || req.Port > 65535)) {
		st.Result = ProxyModeBadRequest
		return st, ErrProxyModeBadRequest
	}
	want := *req.Enabled
	curPort, curOn := engine.CurrentProxyInbound()
	if want == curOn && (!want || req.Port == 0 || req.Port == curPort) {
		st.Result = ProxyModeOK
		return st, nil
	}
	// A change. Not while anything could be using the current mode.
	if !tryLockFor(&c.mu, proxyModeLockWait) {
		st.Result = ProxyModeBusy
		return st, ErrProxyModeBusy
	}
	defer c.mu.Unlock()
	_, _, running := c.check.snapshot()
	as, _ := c.auto.snapshot()
	if c.activeRoute != "" || running || as == AutoStateTrying {
		st.Result = ProxyModeBusy
		return st, ErrProxyModeBusy
	}
	moved := false
	if want {
		port := req.Port
		if port != 0 && !engine.ProxyPortFree(port) {
			// Another program holds it (or a Windows excluded range):
			// draw a new one and say so.
			port, moved = 0, true
		}
		if port == 0 {
			p, err := engine.DrawProxyPort()
			if err != nil {
				st.Result = ProxyModeBusy
				return st, err
			}
			port = p
		}
		if err := engine.SetProxyInbound(port); err != nil {
			st.Result = ProxyModeBadRequest
			return st, ErrProxyModeBadRequest
		}
		engine.LogInfo("proxy mode on")
	} else {
		engine.ClearProxyInbound()
		engine.LogInfo("proxy mode off")
	}
	st = currentProxyModeStatus()
	st.Result, st.PortMoved = ProxyModeOK, moved
	return st, nil
}

// SetProxyModeJSON is SetProxyMode for the C ABI: the request and the
// answer as JSON. A request that does not parse, or carries a member
// this engine does not know, is bad_request. The error is non-nil only
// when the engine is not initialised; a refusal is in the answer.
func SetProxyModeJSON(body string) (string, error) {
	var req ProxyModeRequest
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	dec.DisallowUnknownFields()
	var st ProxyModeStatus
	var err error
	if derr := dec.Decode(&req); derr != nil || dec.More() {
		if loadedCore() == nil {
			return "", errors.New(proxyModeNotInitedText)
		}
		proxyModeMu.Lock()
		st = currentProxyModeStatus()
		proxyModeMu.Unlock()
		st.Result = ProxyModeBadRequest
	} else {
		st, err = SetProxyMode(req)
		if err != nil && err.Error() == proxyModeNotInitedText {
			return "", err
		}
	}
	out, merr := json.Marshal(st)
	if merr != nil {
		return "", merr
	}
	return string(out), nil
}

// currentProxyModeStatus is the state as it stands, Result unset.
func currentProxyModeStatus() ProxyModeStatus {
	st := ProxyModeStatus{Capable: proxyModeCapable()}
	if port, on := engine.CurrentProxyInbound(); on {
		st.Enabled, st.Listen = true, engine.ProxyListenAddr(port)
	}
	return st
}

// proxyModeBlock is the diagnostics' `proxy_mode`: {capable, enabled,
// listen}. The listen address is a loopback port and no secret.
// resetProxyModeForShutdown is called from Shutdown, beside the TUN fd's
// reset: proxy mode is the desktop's way in, and a later Init in the same
// process (a panic wipe, then a fresh start) must not inherit it. A kept
// "on" would report a dead port and count as a wish to connect (canCarry,
// standby).
func resetProxyModeForShutdown() { engine.ClearProxyInbound() }

func proxyModeBlock() map[string]any {
	st := currentProxyModeStatus()
	return map[string]any{"capable": st.Capable, "enabled": st.Enabled, "listen": st.Listen}
}

// tryLockFor takes mu if it can within d.
func tryLockFor(mu *sync.Mutex, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if mu.TryLock() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// proxyModeResultOf reads `result` out of a SetProxyModeJSON answer.
func proxyModeResultOf(body string) string {
	var st ProxyModeStatus
	if json.Unmarshal([]byte(body), &st) != nil {
		return ProxyModeBadRequest
	}
	return st.Result
}
