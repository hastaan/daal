//go:build !unix && !windows

package provjournal

import (
	"io"
	"os"
)

// lockJournal is a no-op where neither flock nor LockFileEx exists. No
// shell runs there; the journal is still written.
func lockJournal(string, *os.File) (io.Closer, error) { return nil, nil }
