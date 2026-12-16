package engine

import (
	"os"
	"path/filepath"
	"sync/atomic"
)

// Cronet availability, recorded rather than discarded.
//
// The naive tier is the only family whose dialability depends on a
// SECOND artifact shipping next to the engine: libcronet.so, which
// tools/build-engine-android.sh relinks from the archive of the
// cronet-go module this module pins and refuses to finish without
// (tools/check-android-so-manifest.sh checks the pair again before a
// push). So there are three ways to end up with an engine that cannot
// dial naive, and the build can only rule out the second:
//
//  1. built with DAAL_NAIVE=0 → the outbound is not compiled in;
//  2. built with the tags but no libcronet.so for that ABI → the build
//     script fails; an APK assembled some other way can still lack it;
//  3. libcronet.so present but unloadable on the device.
//
// In all three the family table still grades `naive` MaturityStable
// and the UI draws it exactly like a vless-reality route, right up
// until connect fails. That is the same "confident claim backed by
// nothing" the Wave-1 honesty pass removed from five UI surfaces, so
// the loader now records its result instead of `_ =`-ing it.
//
// THREE states, not two, and the distinction matters: "we tried and it
// failed" is a fact worth telling the user, "we have not tried yet"
// is not. loadCronet runs when the driver starts, so before the first
// connect the honest answer is "unknown" — reporting `unsupported`
// there would be a fresh lie in the opposite direction.
var (
	cronetAttempted atomic.Bool
	cronetLoaded    atomic.Bool
)

// markCronet records the outcome of the one load attempt. Called by
// loadCronet in both build variants — including the no-naive variant,
// where "attempted, failed" is the correct description of an engine
// that has no naive outbound compiled in at all.
func markCronet(ok bool) {
	cronetLoaded.Store(ok)
	cronetAttempted.Store(true)
}

// CronetStatus reports whether the engine has tried to make the naive
// tier dialable, and whether it succeeded. Consumers must treat
// (false, _) as "unknown", never as "unsupported".
func CronetStatus() (attempted bool, ok bool) {
	return cronetAttempted.Load(), cronetLoaded.Load()
}

// cronetLibraryArg is the argument loadCronet hands cronet-go's
// LoadLibrary, which is a sync.Once: the FIRST call decides, for the
// life of the process, whether the naive tier can dial.
//
//   - Android: the bare soname. purego.Dlopen resolves it through the
//     app's linker namespace (jniLibs/<abi>/); cronet-go's own search
//     (executable directory, LD_LIBRARY_PATH, /usr/local/lib, /usr/lib)
//     never looks there.
//   - everywhere else: the full path of libcronet.so (libcronet.dll on
//     Windows) in selfDir — the directory of the module that holds the
//     engine code (selfdir_*.go) — when that file exists. On a desktop
//     package the engine library and Cronet ship side by side in the
//     app's resources directory, which is NOT the executable's
//     (/usr/bin/daal-desktop beside /usr/lib/<product>/resources/), so
//     cronet-go's own search would miss it and naive would die at
//     connect. When the engine is linked into an executable instead,
//     the module IS the executable, and the same rule finds a library
//     staged beside it.
//   - otherwise "": cronet-go's own search, whose first stop is the
//     executable's directory (a raw `go test` binary, a !cgo build with
//     no selfDir). Never the bare soname off Android: dlopen("libcronet.so")
//     does NOT search the executable's directory, so the soname fails
//     there and the Once caches the failure — every naive route then
//     dies at connect with "cannot open shared object file".
//
// Lives in this untagged file so the default test build covers it.
func cronetLibraryArg(goos, selfDir string) string {
	if goos == "android" {
		return "libcronet.so"
	}
	if selfDir == "" {
		return ""
	}
	name := "libcronet.so"
	if goos == "windows" {
		name = "libcronet.dll"
	}
	p := filepath.Join(selfDir, name)
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return p
}
