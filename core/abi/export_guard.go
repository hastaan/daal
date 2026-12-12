package abi

import "errors"

// No exported call may take the process down because the engine is not
// running (PANIC-WIPE-CRASH, walk 2026-12-12).
//
// WHAT HAPPENED. A panic wipe while connected: the shell's wipe ran
// PanicWipe, whose Shutdown took the Core away; at the same moment the
// Android VPN service's teardown thread called engine_clear_route. The
// shell's own readiness gate had not yet been closed (it is closed after
// the wipe returns), so the call reached ClearRoute, mustCore panicked
// with "abi: not initialized", and a Go panic on a cgo call aborts the
// whole process. The wipe died with it, before os.RemoveAll: every file
// and every way was still on the phone.
//
// WHAT THIS DOES. Every C-ABI export (core/abi/*_export.go) defers
// exportGuard. A panic that is the engine not running — the
// errNotInitialized panic of mustCore, or any panic raised while no Core
// is loaded (a call that took the Core a moment before Shutdown and then
// found its parts closed) — becomes the export's ordinary failure: -1,
// noted in recent_errors as "engine not running". Any other panic, with a
// Core loaded, is a real bug and is raised again unchanged: a process
// that dies loudly is better than one that goes on with a lock held.
//
// The teardown calls (ClearRoute, ClearTunFD, SetTunnelRefresh(false))
// also check for a Core themselves and are no-ops without one, so they
// never reach mustCore in the first place; the guard is the net under
// everything else.

// errNotInitialized is mustCore's panic value. Its text is the one the
// gomobile bindings have always surfaced.
var errNotInitialized = errors.New("abi: not initialized — call Init first")

// errNotRunning is what a teardown call returns when there is no Core.
// Callers that only want the engine stopped treat it as done.
var errNotRunning = errors.New("abi: engine not running")

// notRunningPanic reports whether a recovered panic value is the engine
// not running: mustCore's own panic, or any panic while no Core is
// loaded (the Shutdown race above).
func notRunningPanic(r any) bool {
	if err, ok := r.(error); ok && errors.Is(err, errNotInitialized) {
		return true
	}
	return loadedCore() == nil
}

// recoverExport is the decision behind exportGuard, without cgo types so
// it is tested in the ordinary build. r is what recover() returned.
// Returns true when the panic was the engine not running and has been
// noted; false when there was no panic. Any other panic is raised again.
func recoverExport(call string, r any) bool {
	if r == nil {
		return false
	}
	if !notRunningPanic(r) {
		panic(r)
	}
	// The call name and a fixed text only: a panic value can quote
	// anything the call was handed. (noteExportFailure also writes the
	// engine log line.)
	noteExportFailure(call, "engine not running")
	return true
}
