//go:build singbox

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"daal/core/desync"
	"daal/core/diagnostics"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/constant"
	boxoption "github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
)

// NewDefaultDriver returns the real in-process sing-box driver. The ABI
// dispatcher in core/abi/abi.go calls NewDefaultDriver() at engine_init
// time; the //go:build tag chooses between this and engine_default.go's
// stub.
func NewDefaultDriver() Driver {
	return newSingBox()
}

// HasRealDataPlane — see the twin in engine_default.go. TRUE here: this
// build links the in-process sing-box driver, whose Start() refuses to
// run without a TUN fd (or proxy mode, proxymode.go) and returns a real
// error when the instance cannot be brought up. The ABI's fail-closed guard in
// core/abi/dataplane.go is therefore inert on singbox builds.
const HasRealDataPlane = true

// HasByteAccounting — see the twin in engine_default.go.
//
// FALSE, and deliberately so on a build that CAN carry traffic. The
// counters singBox.Stats() reads live in platformInterface
// (platform_singbox.go) and are declared "reserved for the stats
// follow-up phase": nothing in this repository ever writes them, so
// Stats() returns (0, 0, nil) on a tunnel that is moving megabytes.
// Reporting that as a measured zero is the lie; core/abi's
// ThroughputSnapshot reads this constant and reports "unmeasured"
// instead. Flip it to true in the same change that starts writing
// platformInterface.bytesIn/bytesOut, and the UI begins rendering
// numbers with no further edits.
const HasByteAccounting = false

// singBox embeds Stub so Subscribe / event publishing / hourBucket all
// stay shared with the stub driver — only the lifecycle below differs.
type singBox struct {
	*Stub

	mu       sync.Mutex
	instance *box.Box
	platform *androidPlatform
	// kind describes the active outbound of `instance` (proof_singbox.go).
	kind outboundKind
	// twin opens a second outbound like the active one for one
	// diagnostic attempt (proof_singbox.go, proofSubject.diagnose).
	twin func() (N.Dialer, func(), error)
	// cancel ends the context `instance` was built on. Close alone does
	// not interrupt a dial that is already waiting on a dead address —
	// sing-box lets it run out its own 5 s connect timeout, and Close
	// waits for it (the end-to-end rig's finding O-2: Disconnect hung for 5 s
	// exactly when the relay was blackholed). Every connection the
	// instance handles derives its context from this one, so cancelling
	// first makes those dials return at once.
	cancel context.CancelFunc
	// stall watches the instance's app connections for traffic that
	// stopped coming back (stall.go); nil with no instance.
	stall *stallWatch
	// flows counts what those connections carried (flows.go); nil with no
	// instance.
	flows *flowBook
}

// boxBuildMu serialises the BUILDING of sing-box instances in this
// process: include.Context, the option parse and box.New. sing-box's
// registries are assembled by functions that write package-level state
// (include.Context → registerQUICInbounds is one the race detector
// names), which was harmless while the engine built one instance at a
// time and is not now that a side instance (side_singbox.go) can be
// built while the tunnel's instance, or another side instance, is.
// Held for the build only — never across Start or a proof.
var boxBuildMu sync.Mutex

func newSingBox() *singBox {
	return &singBox{Stub: NewStub()}
}

// defaultDNSBlock is the dns block Start adds when the profile brought
// none: one DNS-over-TCP server reached through the active outbound.
//
// It is a function, not an inline literal, so that
// TestHijackedDNSConfigIsAcceptedBySingBox can hand the REAL block to
// the real sing-box together with dnsHijackRule (config.go). Since that
// rule exists this block answers every app lookup on a UDP-less route
// (naive, http), and it is written in the legacy server format
// (`address: tcp://…`) that sing-box deprecated in 1.12 and has
// scheduled for removal. A sing-box bump that drops it must fail a unit
// test, not a phone.
func defaultDNSBlock() map[string]any {
	return map[string]any{
		"servers": []any{
			map[string]any{"tag": "remote", "address": "tcp://1.1.1.1", "detour": "active"},
		},
		"final":    "remote",
		"strategy": "prefer_ipv4",
	}
}

// Start parses the engine-side config produced by BuildSingBoxConfig,
// rewrites it into sing-box's option.Options, attaches a TUN inbound
// from the file descriptor the Android VpnService handed to the ABI —
// or, in proxy mode (desktop, proxymode.go), a loopback proxy inbound
// and no TUN — and boots a *box.Box. The route's "udp_gated" flag is honored by the
// caller's path manager (engine doesn't activate the route unless the
// UDP probe passed); when Start is reached the route is considered
// activatable.
func (s *singBox) Start(ctx context.Context, configJSON []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// From here the previously-live refresh inlet is gone (either this
	// call tears the old instance down, or it fails and leaves nothing
	// running). Retract it before doing anything else so no window
	// exists in which the host is told to dial a dead loopback port —
	// the staged inlet for THIS activation survives, and is published
	// again only once the new instance is up. See engine/inlet.go.
	unpublishRefreshInlet()
	if s.instance != nil {
		// Route switch: the host establishes a fresh TUN and calls
		// set_route for the new route, which can race ahead of the old
		// VpnService's onRevoke teardown — so the previous instance is
		// still live here. Tear it down and start the new one rather
		// than failing "already started" (which left the switch dead).
		s.closeStallLocked()
		t0 := time.Now()
		closeInstance(s.instance, s.cancel)
		logSlow("instance close", time.Since(t0))
		s.instance, s.cancel, s.twin = nil, nil, nil
		s.Stub.mu.Lock()
		s.Stub.connected = false
		s.Stub.mu.Unlock()
	}

	var raw map[string]any
	if err := json.Unmarshal(configJSON, &raw); err != nil {
		return fmt.Errorf("engine: parse config: %w", err)
	}

	// Proxy mode (proxymode.go; desktop only, the ABI decides): no TUN
	// at all. The way in for app traffic is a loopback proxy inbound
	// instead, and everything else below is the same.
	proxyPort, proxyMode := CurrentProxyInbound()

	// The fd itself is NOT written into the config — sing-box v1.13's
	// TUN options have no file_descriptor field. It travels through
	// androidPlatform.OpenInterface, which sing-tun consults because a
	// PlatformInterface is present in the box context. We only refuse
	// early here so the error names the actual contract violation.
	if proxyMode && !HasProxyInbound {
		// The ABI never turns it on in such a build (proxyModeCapable);
		// a config naming `mixed` would fail the parse anyway. Say so.
		LogError("start: proxy mode on in a build without the proxy inbound")
		return errors.New("engine: proxy mode is not in this build (no daal_proxy tag)")
	}
	if !proxyMode && CurrentTunFD() < 0 {
		LogError("start: TUN fd not set before set_route")
		return errors.New("engine: TUN fd not set; VpnService must call engine_set_tun_fd before engine_set_route")
	}

	shapeStartConfig(raw, proxyPort, proxyMode)

	merged, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("engine: re-marshal: %w", err)
	}

	// PlatformInterface lets sing-box ask us for socket-protection
	// each time it opens an upstream socket (essential — without it
	// outbound packets are routed *back* through the TUN, causing a
	// loop that wedges the VPN) and for the TUN device built from the
	// host-supplied fd.
	s.platform = newAndroidPlatform()
	// The instance gets a context of its own to be cancelled at Stop
	// (see singBox.cancel). It is detached from the caller's: Start's
	// ctx bounds the START, and an instance must outlive it.
	ictx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()
	// Building an instance is serialised across the process: see
	// boxBuildMu. Released before the instance is started.
	boxBuildMu.Lock()
	built := false
	defer func() {
		if !built {
			boxBuildMu.Unlock()
		}
	}()
	// sing-box's own registries plus the daal-desync outbound type
	// (core/desync BoxContext; include.Context otherwise).
	bctx := desync.BoxContext(ictx)
	bctx = service.ContextWith[adapter.PlatformInterface](bctx, s.platform)

	// Load libcronet.so before box.New builds any naive outbound (no-op
	// unless the engine was built with the naive/Cronet tags). See
	// cronet_loader_naive.go.
	loadCronet()

	options, err := singjson.UnmarshalExtendedContext[boxoption.Options](bctx, merged)
	if err != nil {
		// The class of the error and which kind of outbound it was
		// about — never the error text (sing-box quotes the offending
		// VALUE, which can be a credential) and never the config: this
		// line used to append the whole merged config, passwords and
		// server addresses included, to logcat.
		LogError(fmt.Sprintf("start: option parse failed class=%s outbound=%s", errorClass(err), activeOutboundType(raw)))
		return fmt.Errorf("engine: option parse: %w", err)
	}

	inst, err := box.New(box.Options{Context: bctx, Options: options})
	if err != nil {
		LogError(fmt.Sprintf("start: box.New failed class=%s category=%s outbound=%s", errorClass(err), diagnostics.Classify(err.Error()), activeOutboundType(raw)))
		return fmt.Errorf("engine: box.New: %w", err)
	}
	built = true
	boxBuildMu.Unlock()
	// The stall watch (stall.go) sees the instance's app connections.
	// Appended BEFORE Start: the router reads its trackers without a
	// lock once connections flow.
	flows := newFlowBook(activeOutboundType(raw))
	stall := newStallWatch(StallAfter, StallGap, func(st Stall) {
		s.Stub.SignalStallInfo(st)
		go flows.note("stall") // fire must not block
	})
	inst.Router().AppendTracker(stallTracker{w: stall, flows: flows})
	t0 := time.Now()
	err = inst.Start()
	logSlow("start", time.Since(t0))
	if err != nil {
		stall.close()
		LogError(fmt.Sprintf("start: instance.Start failed class=%s category=%s outbound=%s", errorClass(err), diagnostics.Classify(err.Error()), activeOutboundType(raw)))
		_ = inst.Close()
		s.Stub.mu.Lock()
		s.Stub.publishLocked(Event{
			Type:     "failure",
			Category: diagnostics.Classify(err.Error()),
			Reason:   err.Error(),
			Bucket:   hourBucket(time.Now()),
		})
		s.Stub.mu.Unlock()
		return err
	}

	s.instance, s.cancel, started = inst, cancel, true
	s.stall, s.flows = stall, flows
	// A stall signal nobody read was about the instance that is gone.
	s.Stub.DrainStalls()
	s.kind = kindOfActive(raw)
	s.twin = makeTwin(bctx, inst, options.Outbounds)

	// The instance is up, which means sing-box has bound every inbound
	// in the config — including the loopback SOCKS5 refresh inlet. Only
	// NOW may the host be told the inlet exists: publishing it earlier
	// would let the first scheduled refresh dial a port nobody is
	// listening on. See engine/inlet.go.
	promoteRefreshInlet()

	s.Stub.mu.Lock()
	s.Stub.connected = true
	// "Verifying": sing-box is running and has dialled nothing. Whether
	// the route carries traffic is what Prove finds out, and only the
	// ABI, having seen that, publishes "Connected". See proof.go.
	s.Stub.publishLocked(Event{Type: "state", State: StateVerifying, Bucket: hourBucket(time.Now())})
	s.Stub.mu.Unlock()
	return nil
}

// shapeStartConfig turns the config BuildSingBoxConfig produced into
// what Start hands sing-box: the way in for app traffic first, the
// daal-only route marker stripped, the proxy-mode rules and log, and
// the default dns block. A function of its own so the tests parse
// exactly what Start runs (TestEveryMintedConfigParsesInEngineContext,
// the proxy-mode tests).
func shapeStartConfig(raw map[string]any, proxyPort int, proxyMode bool) {
	// The way in first — the TUN (see tunInbound) or, in proxy mode,
	// the loopback proxy (proxyInboundJSON) — then the config's own
	// inbounds: only the refresh inlet's socks (BuildSingBoxConfig).
	inbounds, _ := raw["inbounds"].([]any)
	wayIn := tunInbound()
	if proxyMode {
		wayIn = proxyInboundJSON(proxyPort)
	}
	raw["inbounds"] = append([]any{wayIn}, inbounds...)

	// route.udp_gated is daal's marker (BuildSingBoxConfig), not
	// sing-box schema — the path manager already enforced the gate
	// before this route reached Start, so strip it.
	//
	// We deliberately do NOT set auto_detect_interface. On Android that
	// flag makes the dialer bind every upstream socket to an auto-
	// detected underlying interface, which requires enumerating
	// interfaces — impossible in the app sandbox (netlink RTM_GETLINK,
	// /proc/net/*, and /sys/class/net are all SELinux-denied), so it
	// fails every dial with "no available network interface". Instead
	// the VpnService excludes our own package (addDisallowedApplication),
	// so the engine's upstream sockets bypass the TUN at the routing
	// layer and can dial normally without binding to an interface.
	route, _ := raw["route"].(map[string]any)
	if route == nil {
		route = map[string]any{}
	}
	delete(route, "udp_gated")
	if proxyMode {
		// The two reject rules go before every other rule (proxymode.go,
		// proxyRejectRules): private and loopback literals, and an empty
		// host, through the proxy inbound only.
		rules, _ := route["rules"].([]any)
		route["rules"] = append(proxyRejectRules(), rules...)
		// sing-box's own log off. It writes "open connection to
		// <destination>" at error level, which passes the engine's
		// `warn`; on a Linux desktop an app started from the menu has
		// its stderr in the systemd journal, on disk, so every site
		// that failed to load could be written there. Today that output
		// already goes nowhere — box.New gives an instance whose context
		// holds a PlatformInterface (ours, always) io.Discard as its
		// default writer — but that is a sing-box detail one config
		// member (`output`) or one upgrade away from changing, and in
		// proxy mode the destinations are the person's browsing. So it
		// is off outright. The engine's own log lines (an error class,
		// never a value) are unaffected. DAAL_SINGBOX_LOG=1 sends it to
		// stderr instead, for a developer (singBoxLogOff).
		if singBoxLogOff() {
			raw["log"] = map[string]any{"disabled": true}
		} else {
			raw["log"] = map[string]any{"level": "warn", "output": "stderr"}
		}
	}
	raw["route"] = route

	// DNS must resolve THROUGH the tunnel (detour=active) or the whole
	// point is defeated (and, more immediately, name lookups fail so no
	// connection starts). Use DNS-over-TCP (tcp://): the active outbound
	// may be a TCP-only transport (naive is an HTTP proxy) that cannot
	// carry UDP, so plain UDP DNS fails "UDP is not supported by
	// outbound". TCP DNS works over every transport. Only add a default
	// if the profile didn't bring its own dns block. Legacy server shape —
	// still accepted in v1.13.
	if _, ok := raw["dns"]; !ok {
		raw["dns"] = defaultDNSBlock()
	}
}

// errorClass is the Go type of the innermost error in err's chain: a
// name from a closed set of types, never a value.
func errorClass(err error) string {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			break
		}
		err = inner
	}
	return fmt.Sprintf("%T", err)
}

// activeOutboundType is the `type` of the outbound tagged "active" in a
// merged config ("vless", "naive", …) — a protocol family name, the
// only thing about the config a log line may say.
func activeOutboundType(raw map[string]any) string {
	outs, _ := raw["outbounds"].([]any)
	for _, o := range outs {
		m, _ := o.(map[string]any)
		if tag, _ := m["tag"].(string); tag == "active" {
			if t, _ := m["type"].(string); t != "" {
				return LogID(t)
			}
		}
	}
	eps, _ := raw["endpoints"].([]any)
	for _, o := range eps {
		m, _ := o.(map[string]any)
		if t, _ := m["type"].(string); t != "" {
			return LogID(t)
		}
	}
	return "-"
}

// closeStallLocked ends the running instance's stall watch. Called
// with s.mu held.
func (s *singBox) closeStallLocked() {
	if s.stall != nil {
		s.stall.close()
		s.stall = nil
	}
	if s.flows != nil {
		s.flows.close()
		s.flows = nil
	}
}

// slowLifecycle: a start or close of the tunnel's instance that takes
// longer than this is logged (logSlow), so a phone walk can tell where a
// long automatic try went (REALITY-45S-TIMEOUT: a try to a dead address
// that took 45 s, not explained by the check's own bounds).
const slowLifecycle = time.Second

func logSlow(what string, took time.Duration) {
	if took > slowLifecycle {
		LogInfo(fmt.Sprintf("%s slow ms=%d", what, took.Milliseconds()))
	}
}

// naiveCloseLimit bounds the wait for an instance that holds a naive
// outbound. That outbound's close waits for every connection it carried,
// and the box closes those only after the outbound: with a relay that
// answers nothing, one close held a connect pass for five minutes (field
// report of 2027-01-01), and no other way was tried meanwhile.
var naiveCloseLimit = 3 * time.Second

// closeInstance cancels the instance's context and then closes it. The
// order is the point: see singBox.cancel. An instance with a naive
// outbound that is still closing after naiveCloseLimit goes on closing in
// the background: its inbounds (the TUN, the listeners) are closed first
// (box.Close), so the next instance can start.
func closeInstance(inst *box.Box, cancel context.CancelFunc) error {
	if cancel != nil {
		cancel()
	}
	for _, o := range inst.Outbound().Outbounds() {
		if o.Type() == constant.TypeNaive {
			return closeWithin(naiveCloseLimit, inst.Close)
		}
	}
	return inst.Close()
}

// closeWithin runs closer and waits at most limit for it.
func closeWithin(limit time.Duration, closer func() error) error {
	done := make(chan error, 1)
	go func() { done <- closer() }()
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		LogInfo("instance close goes on in the background")
		return nil
	}
}

func (s *singBox) Stop() error {
	s.mu.Lock()
	inst, cancel := s.instance, s.cancel
	s.instance, s.cancel, s.twin = nil, nil, nil
	s.closeStallLocked()
	s.mu.Unlock()
	// Unconditionally — even on the no-instance path — so a stop can
	// never leave a live inlet record behind a dead listener.
	retireRefreshInlet()
	if inst == nil {
		return nil
	}
	t0 := time.Now()
	err := closeInstance(inst, cancel)
	logSlow("instance close", time.Since(t0))
	s.Stub.mu.Lock()
	s.Stub.connected = false
	s.Stub.publishLocked(Event{Type: "state", State: StateDisconnected, Bucket: hourBucket(time.Now())})
	s.Stub.mu.Unlock()
	return err
}

// Stats reads bytes via the clash tracker the box wires up internally.
// For Phase 45 we report zero from this path and rely on routestore's
// per-route counters; the device proof for Gap 2 is "real traffic
// flows", not "stats are accurate". A follow-up phase upgrades this.
func (s *singBox) Stats() (int64, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.instance == nil {
		return 0, 0, errors.New("engine: not connected")
	}
	if s.platform != nil {
		in := atomic.LoadInt64(&s.platform.bytesIn)
		out := atomic.LoadInt64(&s.platform.bytesOut)
		return in, out, nil
	}
	return 0, 0, nil
}

// tunInbound is the TUN inbound every engine instance starts with, over
// the fd the host (Android VpnService / desktop tun-helper) already
// established. Critical constraints for that topology:
//
//   - stack MUST be "gvisor": the userspace netstack reads/writes
//     packets on the fd and never binds a host socket. The default
//     "system"/"mixed" stack tries to `listen` on the tun address,
//     which fails on Android ("bind: cannot assign requested
//     address") because the OS owns the interface.
//   - auto_route stays true so sing-box wires the netstack's packet
//     forwarding to the router. It does NOT manipulate system
//     routing here: with a PlatformInterface present
//     (androidPlatform.UsePlatformInterface()==true) sing-box skips
//     the ip-rule/iptables work — the VpnService Builder already
//     installed 0.0.0.0/0 + ::/0 into the fd. Setting it false
//     leaves the gvisor TCP forwarder unwired, so the netstack RSTs
//     every connection ("Connection refused" from the tun address).
//   - address MUST match what the VpnService established
//     (10.20.30.40/30, see DaalVpnService.onStartCommand).
//
// NB: no `sniff` — it is a legacy inbound field removed in sing-box
// 1.13 (box.New rejects it: "legacy inbound fields … removed").
// route.final sends all traffic to the single outbound, so
// destination sniffing is unnecessary.
//
// Its type is one of the only two inbounds core/desync BoxContext
// registers (the other is the refresh inlet's socks).
// TestEveryMintedConfigParsesInEngineContext holds the two together.
func tunInbound() map[string]any {
	return map[string]any{
		"tag":            "tun-in",
		"type":           "tun",
		"interface_name": "daal-tun",
		"address":        []any{"10.20.30.40/30"},
		"mtu":            1500,
		"auto_route":     true,
		"strict_route":   false,
		"stack":          "gvisor",
	}
}
