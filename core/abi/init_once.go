package abi

import (
	"errors"
	"path/filepath"
	"sync"

	"daal/core/engine"
)

// ErrInitOtherDir is InitOnce's answer when the process already runs a
// Core on a different state directory. One process keeps one Core.
var ErrInitOtherDir = errors.New("abi: engine already running on another state directory")

// initMu serialises InitOnce callers, so two shells asking at once (the
// activity's run() and the VPN service's ensureEngine) build one Core.
var initMu sync.Mutex

// InitOnce is what engine_init calls (F17). On Android, Tauri runs the
// shell's run() again every time the activity is created, and the VPN
// service can now start the engine with no activity at all. Init
// itself publishes a fresh Core every time, which would replace the
// Core whose driver is carrying the tunnel and open a second handle on
// the route store. InitOnce therefore:
//
//   - keeps a running Core on the same state directory and reports
//     already=true (nothing is touched: the active route, the driver and
//     the store stay as they are);
//   - refuses a different state directory with ErrInitOtherDir;
//   - otherwise runs Init.
//
// A Core stopped by Shutdown (or by a panic wipe) is gone, so the next
// InitOnce builds a fresh one. The log level of a second call is
// ignored: it is fixed for the process. Init and Shutdown are left as
// they were; tests call them directly.
func InitOnce(stateDir, logLevel string) (already bool, err error) {
	initMu.Lock()
	defer initMu.Unlock()
	if c := loadedCore(); c != nil {
		if filepath.Clean(c.stateDir) == filepath.Clean(stateDir) {
			engine.LogInfo("init: already running; kept")
			return true, nil
		}
		return false, ErrInitOtherDir
	}
	return false, Init(stateDir, logLevel)
}
