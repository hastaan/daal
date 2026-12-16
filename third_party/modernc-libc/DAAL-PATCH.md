# third_party/modernc-libc

A copy of `modernc.org/libc` v1.22.4 (the version `modernc.org/sqlite`
v1.21.2 requires; BSD-style, see `LICENSE` and `LICENSE-GO`), with the
legacy system calls of its Linux code replaced by the ones Android allows.
Two parts carry their own MIT notice, kept with them: the code generated
from musl (`musl_*.go`; `musl/COPYRIGHT`) and `honnef.co/go/netdb`
(`honnef.co/go/netdb/LICENSE`).

## Why

Android runs every app under a seccomp filter that allows the system calls
bionic itself makes, plus a short app list, and kills the app (SIGSYS) on
anything else. bionic never makes the old path calls that have an `*at` or
`*32` replacement. modernc libc made them raw:

- 32-bit ARM (`armeabi-v7a`): `geteuid` was raw `SYS_GETEUID`, the 16-bit
  call 49. SQLite calls it when it opens a database, so pressing Connect
  closed the app (Sony, Android 12: "seccomp prevented call to disallowed
  arm system call 49").
- x86_64: `lstat`, `stat`, `access`, `mkdir`, ... were raw `SYS_LSTAT`
  etc. The engine died on syscall 6 (`lstat`) on an Android 9 emulator.
- arm64 was never hit: those calls do not exist there, and `x/sys/unix`
  already uses the `*at` forms.

## What changed

Only the system call each function makes. Arguments, results and `errno`
are as before (`daal_seccomp_linux_amd64_test.go` passes on the upstream
code and on this copy).

`libc_linux.go` (every Linux arch):
- `geteuid`: `unix.Geteuid()` (geteuid32 on ARM) instead of raw `SYS_GETEUID`.
- `fchown`: `unix.Fchown` (fchown32 on ARM) instead of raw `SYS_FCHOWN`.
- `select`: `unix.Pselect` (pselect6), as `unix.Select` already was on
  amd64 and arm64; on ARM it was `_newselect`. On ARM the timeout is no
  longer written back with the time left (it is not on amd64 either).
- `pause`: `ppoll` with no descriptors (as `unix.Pause` on arm64).
- `fts_open`: `unix.Fstatat` instead of `unix.Stat`/`unix.Lstat` (those
  are stat64/lstat64 on ARM).

`libc_linux_amd64.go`:
- `stat`, `lstat`: `newfstatat(AT_FDCWD, ..., 0 / AT_SYMLINK_NOFOLLOW)`.
- `fopen64` open: `openat(AT_FDCWD)`. `access`: `faccessat`. `mkdir`:
  `mkdirat`. `rmdir`: `unlinkat(AT_REMOVEDIR)`. `unlink`: `unlinkat`.
  `rename`: `renameat`. `readlink`: `readlinkat`. `chmod`: `fchmodat`.
  `chown`: `fchownat`. `link`: `linkat`. `symlink`: `symlinkat`.
  `mknod`: `mknodat`. `pipe`: `pipe2(0)`.
- `dup2`: `dup3`, with `fcntl(F_GETFD)` for `oldfd == newfd` (as bionic).
- `utime`, `utimes`: `utimensat` (as musl).
- `time`: `gettimeofday`. `alarm`: `setitimer` (with the kernel's rounding).

`libc_linux_arm.go`:
- `stat`, `lstat`: `fstatat64` instead of `stat64`/`lstat64`.
- `fopen64` open: `openat(AT_FDCWD)`.

New: `daal_seccomp_linux.go` (`atFdcwd`, `utimensatAt`) and the test.

Windows amd64 (`*_windows.go`, `*_windows_amd64.go`, in the root and the
subpackages) is in the copy UNCHANGED from upstream: the desktop engine is
built from `core` for Windows (specs/desktop-proxy-mode-v1.md), and
`GOOS=windows go vet` in the gate is how its Windows code gets a compiler
pass on a machine with no Windows toolchain. `dirent/` and `locale/` are
not needed: nothing on Windows imports them.

Left out of the copy: the files of the systems and architectures the
`core` module is never built for (Windows on 386 and arm64, the BSDs,
illumos, 386, ppc64le, riscv64, s390x, mips64le, loong64), the C sources under `musl/` (its
`COPYRIGHT` is kept), the upstream tests and generators. Building `core` for one of those fails at
compile time, not at run time.

## Where it applies

    replace modernc.org/libc => ../third_party/modernc-libc

in `core/go.mod` only: that module builds the Android engine
(`tools/build-engine-android.sh`) and the iOS one. A `replace` applies only
in the module being built; the desktop modules (`cmd/daal-core`,
`cmd/daal-soak-engine`, the rig's `labclient`) keep upstream, which is
fine on desktop Linux, macOS and Windows.

## Guard

`tools/check-android-syscalls.sh` (run by the pre-push hook) lists every
package linked into the Android engine for arm, arm64 and amd64 and fails
on a raw legacy system call, or a call to an `x/sys/unix` / `syscall`
wrapper that makes one on that arch, that is not on its reviewed list.
`core/routestore/seccomp_android_linux_amd64_test.go` opens the real store
under a seccomp filter that traps the legacy x86_64 calls, as Android
does; with upstream libc it dies in `Xlstat64`.

## To drop the copy

Move to a `modernc.org/sqlite` whose libc makes none of these calls on
linux/arm and linux/amd64 (as of libc v1.74.4 it still makes raw `open`,
`stat` and `lstat` on amd64), delete the `replace` line and this
directory, and keep the guard.

Check the copy against upstream:

    diff -r "$(go env GOMODCACHE)/modernc.org/libc@v1.22.4" third_party/modernc-libc

## Do not vet this package on its own

`go vet modernc.org/libc` reports thousands of findings in the generated
code (unsafe.Pointer, unreachable code), as it would upstream. Go 1.26
caches that output under a key that does not say whether the run was the
package itself or a dependency, so afterwards every `go vet` of a package
that imports libc replays it and fails (core's `go vet ./...` in the
pre-push hook included). If that has happened, run `go vet -a ./...` in
`core` once to replace the cached result.
