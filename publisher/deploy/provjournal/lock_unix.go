//go:build unix

package provjournal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
)

// lockJournal takes a non-blocking exclusive flock on f, the journal
// itself. The kernel drops it when the last descriptor closes —
// including when the process is killed — so a dead run can never leave
// the journal locked. Nothing extra to close: the lock goes with f.
func lockJournal(_ string, f *os.File) (io.Closer, error) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("provjournal: lock: %w", err)
	}
	return nil, nil
}
