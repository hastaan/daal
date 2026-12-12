package abi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"daal/core/engine"
)

// The wipe marker: a panic wipe that is cut off still ends wiped.
//
// A wipe is several steps (the shell forgets keys, the engine shuts
// down, the state directory goes). A crash between them — the walk of
// 2026-12-12 had one — used to leave everything in place and nothing to
// say a wipe was ever asked for. So the FIRST thing a wipe does is write
// a marker, and every start looks for it before anything is loaded: a
// marker found means "finish the wipe now", and it is removed only once
// the state is gone.
//
// WHERE. Beside the state directory, not inside it: the wipe deletes the
// directory, and a marker inside would go with the first half of it.
// The path is the state directory's own path plus WipeMarkerSuffix
// (".../files/daal" -> ".../files/daal.wipe-pending"). The shell
// (daal-desktop-core wipe.rs) computes the same path and writes it
// before its own steps; this file is the engine's half: PanicWipe writes
// it too (a host that calls the engine alone is covered), and Init
// finishes a wipe it finds.
//
// WHAT IS IN IT. A fixed line, never a path, a key or a count: the
// marker's existence is the whole message.

// WipeMarkerSuffix is appended to the state directory's path.
const WipeMarkerSuffix = ".wipe-pending"

// wipeMarkerBody is the marker's whole content.
const wipeMarkerBody = "daal wipe pending\n"

// WipeMarkerPath is where the marker for stateDir lives.
func WipeMarkerPath(stateDir string) string {
	return filepath.Clean(stateDir) + WipeMarkerSuffix
}

// stateDirIsOurs: the one sanity rule a wipe keeps — never delete a
// directory whose path does not say "daal".
func stateDirIsOurs(stateDir string) bool {
	return stateDir != "" && strings.Contains(stateDir, "daal")
}

// writeWipeMarker writes the marker and makes it durable (the file and
// the directory entry), so a power cut right after it still finds it.
func writeWipeMarker(stateDir string) error {
	p := WipeMarkerPath(stateDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(wipeMarkerBody)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	if serr != nil {
		return serr
	}
	if cerr != nil {
		return cerr
	}
	syncDir(filepath.Dir(p))
	return nil
}

// syncDir flushes a directory's entries; best effort (not every
// platform can open a directory for it).
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// wipePending reports whether a wipe of stateDir was asked for and not
// finished.
func wipePending(stateDir string) bool {
	_, err := os.Lstat(WipeMarkerPath(stateDir))
	return err == nil
}

// clearWipeMarker removes the marker. Only once the state is gone.
func clearWipeMarker(stateDir string) error {
	err := os.Remove(WipeMarkerPath(stateDir))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	syncDir(filepath.Dir(WipeMarkerPath(stateDir)))
	return nil
}

// removeStateDir deletes the state directory (gone already is done).
func removeStateDir(stateDir string) error {
	if !stateDirIsOurs(stateDir) {
		return fmt.Errorf("abi: panic_wipe: refusing non-daal state_dir %q", stateDir)
	}
	if err := os.RemoveAll(stateDir); err != nil {
		return fmt.Errorf("abi: panic_wipe: %w", err)
	}
	return nil
}

// errWipeUnfinished: Init found a wipe marker and could not finish the
// wipe. Init then fails rather than load state the person asked to be
// gone.
var errWipeUnfinished = errors.New("abi: an interrupted wipe could not be finished")

// finishPendingWipe is Init's first step: when a wipe of stateDir was cut
// off, delete the state now, then the marker. Nothing of the state has
// been opened yet.
func finishPendingWipe(stateDir string) error {
	if !wipePending(stateDir) {
		return nil
	}
	if err := removeStateDir(stateDir); err != nil {
		engine.LogError("init: an interrupted wipe was found and could not be finished")
		return errWipeUnfinished
	}
	if err := clearWipeMarker(stateDir); err != nil {
		// The state is gone; a marker left behind only wipes an empty
		// directory again at the next start.
		engine.LogError("init: an interrupted wipe was finished; its marker could not be removed")
		return nil
	}
	engine.LogInfo("init: an interrupted wipe was found and finished")
	return nil
}
