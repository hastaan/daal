// Copyright 2026 The Daal Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Added by Daal (see DAAL-PATCH.md): helpers for the Android seccomp
// changes. Android kills an app (SIGSYS) that makes a system call bionic
// itself never makes, so the legacy path calls (stat, open, geteuid, ...)
// are made through their *at / *32 replacements instead.

package libc // import "modernc.org/libc"

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// atFdcwd is AT_FDCWD as a raw system call argument. A variable, because
// the negative constant does not convert to uintptr.
var atFdcwd = func() uintptr { fd := unix.AT_FDCWD; return uintptr(fd) }()

// utimensatAt sets the times of pathname through utimensat(2), as utimes(2)
// would: a nil ts means "now".
func utimensatAt(pathname uintptr, ts *[2]unix.Timespec) unix.Errno {
	_, _, err := unix.Syscall6(unix.SYS_UTIMENSAT, atFdcwd, pathname, uintptr(unsafe.Pointer(ts)), 0, 0, 0)
	return err
}
