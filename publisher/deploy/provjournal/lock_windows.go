//go:build windows

package provjournal

import (
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/windows"
)

// LockSuffix names the lock file beside a journal on Windows
// ("<journal>.lock"). The app's is_locked (daal-wizard
// provision_journal.rs) asks for a shared lock on the same file.
const LockSuffix = ".lock"

// lockJournal takes an exclusive, non-blocking LockFileEx lock on
// "<path>.lock". Windows locks are mandatory: a lock on the journal
// itself would stop the app reading it (and the app's whole-file shared
// probe would block this process's appends), so the lock lives in a
// file of its own that nobody reads or writes. Windows releases it when
// the handle closes or the process ends, however it ends.
//
// Until this existed a Windows run held no lock at all, so a
// daal-deploy.exe that outlived the app (the app killed, an installer's
// kill of daal-desktop.exe) looked finished to the next start, which
// could resume or retry a setup that was still renting.
func lockJournal(path string, _ *os.File) (io.Closer, error) {
	lf, err := os.OpenFile(path+LockSuffix, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("provjournal: lock file: %w", err)
	}
	ol := new(windows.Overlapped)
	err = windows.LockFileEx(windows.Handle(lf.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err != nil {
		lf.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("provjournal: lock: %w", err)
	}
	return lf, nil
}
