// Copyright 2026 The Daal Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Added by Daal (see DAAL-PATCH.md). The functions moved from legacy
// system calls to their *at / modern replacements must behave as before.
// Run from core/ (which points modernc.org/libc here):
//
//	go test modernc.org/libc -run TestDaal

package libc // import "modernc.org/libc"

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
	"modernc.org/libc/sys/types"
)

func daalErrno(tls *TLS) unix.Errno {
	return unix.Errno(*(*int32)(unsafe.Pointer(tls.errnop)))
}

func daalCString(t *testing.T, s string) uintptr {
	p, err := CString(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Xfree(nil, p) })
	return p
}

func TestDaalSeccompReplacements(t *testing.T) {
	tls := NewTLS()
	defer tls.Close()
	dir := t.TempDir()
	c := func(name string) uintptr { return daalCString(t, filepath.Join(dir, name)) }
	st := Xmalloc(tls, types.Size_t(unsafe.Sizeof(unix.Stat_t{})))
	defer Xfree(tls, st)
	stat := (*unix.Stat_t)(unsafe.Pointer(st))
	wantErr := func(what string, rc int64, errno unix.Errno) {
		t.Helper()
		if rc != -1 || daalErrno(tls) != errno {
			t.Fatalf("%s: rc %d errno %v, want -1 %v", what, rc, daalErrno(tls), errno)
		}
	}
	ok := func(what string, rc int64) {
		t.Helper()
		if rc != 0 {
			t.Fatalf("%s: rc %d errno %v", what, rc, daalErrno(tls))
		}
	}

	// mkdir, stat, lstat, symlink, readlink
	ok("mkdir", int64(Xmkdir(tls, c("d"), 0o755)))
	wantErr("mkdir again", int64(Xmkdir(tls, c("d"), 0o755)), unix.EEXIST)
	ok("stat dir", int64(Xstat64(tls, c("d"), st)))
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		t.Fatalf("stat dir: mode %#o", stat.Mode)
	}
	wantErr("stat missing", int64(Xstat64(tls, c("missing"), st)), unix.ENOENT)
	ok("symlink", int64(Xsymlink(tls, c("d"), c("l"))))
	ok("lstat link", int64(Xlstat64(tls, c("l"), st)))
	if stat.Mode&unix.S_IFMT != unix.S_IFLNK {
		t.Fatalf("lstat link: mode %#o", stat.Mode)
	}
	ok("stat link", int64(Xstat64(tls, c("l"), st)))
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		t.Fatalf("stat link: mode %#o", stat.Mode)
	}
	buf := Xmalloc(tls, 4096)
	defer Xfree(tls, buf)
	if n := Xreadlink(tls, c("l"), buf, 4096); n != types.Ssize_t(len(filepath.Join(dir, "d"))) {
		t.Fatalf("readlink: %d errno %v", n, daalErrno(tls))
	}
	if got := GoString(buf)[:len(filepath.Join(dir, "d"))]; got != filepath.Join(dir, "d") {
		t.Fatalf("readlink: %q", got)
	}

	// open (through fopen), access, chmod, chown
	f := Xfopen64(tls, c("f"), daalCString(t, "w"))
	if f == 0 {
		t.Fatalf("fopen: errno %v", daalErrno(tls))
	}
	ok("fclose", int64(Xfclose(tls, f)))
	if Xfopen64(tls, c("missing"), daalCString(t, "r")) != 0 || daalErrno(tls) != unix.ENOENT {
		t.Fatalf("fopen missing: errno %v", daalErrno(tls))
	}
	ok("access", int64(Xaccess(tls, c("f"), unix.F_OK)))
	wantErr("access missing", int64(Xaccess(tls, c("missing"), unix.F_OK)), unix.ENOENT)
	ok("chmod", int64(Xchmod(tls, c("f"), 0o640)))
	if fi, err := os.Stat(filepath.Join(dir, "f")); err != nil || fi.Mode().Perm() != 0o640 {
		t.Fatalf("chmod: %v %v", fi.Mode(), err)
	}
	ok("chown -1 -1", int64(Xchown(tls, c("f"), ^types.Uid_t(0), ^types.Gid_t(0))))
	fd, err := unix.Open(filepath.Join(dir, "f"), unix.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	ok("fchown -1 -1", int64(Xfchown(tls, int32(fd), ^types.Uid_t(0), ^types.Gid_t(0))))
	unix.Close(fd)
	if got := Xgeteuid(tls); int(got) != os.Geteuid() {
		t.Fatalf("geteuid: %d, want %d", got, os.Geteuid())
	}

	// utimes, utime
	tv := Xmalloc(tls, types.Size_t(2*unsafe.Sizeof(unix.Timeval{})))
	defer Xfree(tls, tv)
	*(*[2]unix.Timeval)(unsafe.Pointer(tv)) = [2]unix.Timeval{{Sec: 1, Usec: 0}, {Sec: 2, Usec: 500000}}
	ok("utimes", int64(Xutimes(tls, c("f"), tv)))
	if fi, _ := os.Stat(filepath.Join(dir, "f")); !fi.ModTime().Equal(time.Unix(2, 500000000)) {
		t.Fatalf("utimes: mtime %v", fi.ModTime())
	}
	*(*[2]unix.Timeval)(unsafe.Pointer(tv)) = [2]unix.Timeval{{Sec: 1, Usec: 1000000}, {}}
	wantErr("utimes bad usec", int64(Xutimes(tls, c("f"), tv)), unix.EINVAL)
	ub := Xmalloc(tls, types.Size_t(unsafe.Sizeof(unix.Utimbuf{})))
	defer Xfree(tls, ub)
	*(*unix.Utimbuf)(unsafe.Pointer(ub)) = unix.Utimbuf{Actime: 3, Modtime: 4}
	ok("utime", int64(Xutime(tls, c("f"), ub)))
	if fi, _ := os.Stat(filepath.Join(dir, "f")); !fi.ModTime().Equal(time.Unix(4, 0)) {
		t.Fatalf("utime: mtime %v", fi.ModTime())
	}
	ok("utime now", int64(Xutime(tls, c("f"), 0)))
	ok("utimes now", int64(Xutimes(tls, c("f"), 0)))
	if fi, _ := os.Stat(filepath.Join(dir, "f")); time.Since(fi.ModTime()) > time.Minute {
		t.Fatalf("utimes now: mtime %v", fi.ModTime())
	}
	wantErr("utimes missing", int64(Xutimes(tls, c("missing"), 0)), unix.ENOENT)

	// link, rename, unlink, rmdir, mknod
	ok("link", int64(Xlink(tls, c("f"), c("g"))))
	ok("rename", int64(Xrename(tls, c("g"), c("h"))))
	wantErr("rename missing", int64(Xrename(tls, c("g"), c("h"))), unix.ENOENT)
	ok("unlink", int64(Xunlink(tls, c("h"))))
	wantErr("unlink again", int64(Xunlink(tls, c("h"))), unix.ENOENT)
	wantErr("unlink dir", int64(Xunlink(tls, c("d"))), unix.EISDIR)
	wantErr("rmdir file", int64(Xrmdir(tls, c("f"))), unix.ENOTDIR)
	ok("rmdir", int64(Xrmdir(tls, c("d"))))
	ok("mknod fifo", int64(Xmknod(tls, c("p"), unix.S_IFIFO|0o600, 0)))
	ok("lstat fifo", int64(Xlstat64(tls, c("p"), st)))
	if stat.Mode&unix.S_IFMT != unix.S_IFIFO {
		t.Fatalf("mknod: mode %#o", stat.Mode)
	}

	// pipe, dup2
	pfd := Xmalloc(tls, 8)
	defer Xfree(tls, pfd)
	ok("pipe", int64(Xpipe(tls, pfd)))
	p := *(*[2]int32)(unsafe.Pointer(pfd))
	defer unix.Close(int(p[0]))
	defer unix.Close(int(p[1]))
	if got := Xdup2(tls, p[0], p[0]); got != p[0] {
		t.Fatalf("dup2 same fd: %d errno %v", got, daalErrno(tls))
	}
	wantErr("dup2 same closed fd", int64(Xdup2(tls, 1000, 1000)), unix.EBADF)
	if got := Xdup2(tls, p[0], 1001); got != 1001 {
		t.Fatalf("dup2: %d errno %v", got, daalErrno(tls))
	}
	unix.Close(1001)

	// time, alarm, select
	tl := Xmalloc(tls, 8)
	defer Xfree(tls, tl)
	now := time.Now().Unix()
	if got := Xtime(tls, tl); got < types.Time_t(now) || got > types.Time_t(now+2) || *(*types.Time_t)(unsafe.Pointer(tl)) != got {
		t.Fatalf("time: %d, want about %d", got, now)
	}
	if got := Xalarm(tls, 0); got != 0 {
		t.Fatalf("alarm(0) with none pending: %d", got)
	}
	Xalarm(tls, 100)
	if got := Xalarm(tls, 0); got != 100 {
		t.Fatalf("alarm(0) after alarm(100): %d", got)
	}
	*(*unix.Timeval)(unsafe.Pointer(tv)) = unix.Timeval{Usec: 1000}
	if got := Xselect(tls, 0, 0, 0, 0, tv); got != 0 {
		t.Fatalf("select timeout: %d errno %v", got, daalErrno(tls))
	}
}
