package abi

import (
	"errors"
	"runtime"

	"daal/core/engine"
)

// dataPlaneLinked mirrors engine.HasRealDataPlane — a compile-time
// fact, not a runtime probe. It is a var only so the package's own
// tests can pin it (see dataplane_testhook_test.go); nothing in
// production writes it.
//
// WHY THIS EXISTS. `newEngineDriver` resolves to engine.NewStub() on
// every build that lacks `-tags singbox`, and Stub.Start() returns nil
// and publishes a "Connected" state event without touching the
// network. SetRoute then calls pm.Connected() and advances the posture
// to ImportedActive, which the GUIs map straight onto "Connected ·
// Routing" (client-ui/src/backends/tauri.ts postureToConnState). The
// desktop is exactly such a build: every route by which the desktop
// engine is actually produced compiles ./cmd/libdaalcore with `-tags
// cshared` and nothing else, so a desktop user could press Connect, be
// told they were connected, and browse in the clear.
//
// The tag set per artefact, for the record (verified by reading each
// build site, not by recollection — there is no `daal build` command):
//
//	tools/build-engine-android.sh   cshared,singbox,...  real
//	tools/build-engine-ios.sh       cshared,singbox,...  real
//	client-shell/tauri/README.md    cshared              STUB
//
// The Windows and macOS AppVeyor jobs that also built the STUB were
// removed in wave 2 (decision 6); no CI builds a desktop library now.
//
// Fixing the desktop's data plane is a wave of its own. Fixing the LIE
// is not, so SetRoute refuses to activate a route on a build that
// cannot carry it.
var dataPlaneLinked = engine.HasRealDataPlane

// ErrNoDataPlane is returned by SetRoute when the running binary has no
// data plane linked. The message is user-facing (it reaches the GUI via
// the C ABI error string) and deliberately says what is missing rather
// than failing with a generic error.
var ErrNoDataPlane = errors.New(
	"abi: no data plane linked in this build — this binary cannot carry traffic, " +
		"so it refuses to report a connection it does not have " +
		"(rebuild libdaalcore with -tags singbox)")

// DataPlaneKind is the value rendered as `data_plane` in the
// diagnostics blob. "singbox" means a real in-process data plane is
// linked; "none" means the Stub is linked and the binary cannot tunnel.
//
// Surfacing this lets a GUI warn BEFORE the user presses Connect
// instead of only reacting to the refusal.
func DataPlaneKind() string {
	if dataPlaneLinked {
		return "singbox"
	}
	return "none"
}

// inletOptional: does a route on this OS need no way in set up by the
// ABI's caller beyond what the host always provides? TRUE on Android
// and iOS, where the host's VPN service hands the engine a TUN before
// every connect, and where nothing below changes anything. FALSE on a
// desktop OS, where the engine has no TUN (proxy mode first,
// specs/desktop-proxy-mode-v1.md) and a route can carry only once the
// host turned proxy mode on (engine_set_proxy_mode) or handed it a TUN.
//
// A var only so the package's tests can pin it: the ABI suite drives the
// engine on Linux with no TUN fd, and pins it true
// (dataplane_testhook_test.go) so its route tests keep testing routes.
var inletOptional = runtime.GOOS == "android" || runtime.GOOS == "ios"

// ErrNoInlet is returned by SetRoute when this build links a data plane
// but nothing would let traffic into it: a desktop engine with proxy
// mode off and no TUN fd. The host turns proxy mode on first
// (engine_set_proxy_mode). Reported as result=no_inlet.
var ErrNoInlet = errors.New(
	"abi: no way in for traffic — this engine has neither proxy mode on nor a TUN, " +
		"so a route started now would carry nothing (call engine_set_proxy_mode first)")

// canCarry: can a route started now carry an app's traffic? The data
// plane is linked, AND traffic has a way in: always on Android/iOS (the
// host's TUN, inletOptional), else proxy mode on or a TUN fd held. It
// replaces dataPlaneLinked at the refusal sites (SetRoute, ConnectAuto,
// RouteConnectPrecheck); the stub still answers ErrNoDataPlane first.
func canCarry() bool {
	return dataPlaneLinked && (inletOptional || engine.ProxyModeOn() || engine.CurrentTunFD() >= 0)
}
