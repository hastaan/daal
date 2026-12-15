//go:build linux && amd64

package routestore

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// The store under Android's x86_64 app seccomp filter.
//
// Android kills an app (SIGSYS) on a system call bionic never makes. The
// store's SQLite (modernc) made raw lstat, stat, open, access, unlink and
// geteuid-era calls, so on x86_64 Android the engine died the first time
// it opened the store, and on 32-bit ARM it died on geteuid (call 49).
// third_party/modernc-libc fixes that; tools/check-android-syscalls.sh
// guards every ABI from the source. This test runs the real store in a
// child process under a filter that traps the legacy x86_64 calls, the
// way the phone would. (ARM's geteuid cannot be trapped on this machine;
// the source check covers it.)

const seccompChildEnv = "DAAL_ROUTESTORE_SECCOMP_CHILD"

// x86_64 calls bionic never makes: it uses the *at family, pipe2, dup3,
// ppoll, pselect6, epoll_pwait, getdents64, setitimer, clock_gettime.
var androidLegacyAMD64 = map[uint32]string{
	2: "open", 4: "stat", 6: "lstat", 7: "poll", 21: "access", 22: "pipe",
	23: "select", 33: "dup2", 34: "pause", 37: "alarm", 57: "fork",
	78: "getdents", 82: "rename", 83: "mkdir", 84: "rmdir", 85: "creat",
	86: "link", 87: "unlink", 88: "symlink", 89: "readlink", 90: "chmod",
	92: "chown", 94: "lchown", 111: "getpgrp", 132: "utime", 133: "mknod",
	201: "time", 213: "epoll_create", 232: "epoll_wait", 235: "utimes",
	253: "inotify_init", 261: "futimesat", 282: "signalfd", 284: "eventfd",
}

func TestStoreUnderAndroidSeccomp(t *testing.T) {
	if dir := os.Getenv(seccompChildEnv); dir != "" {
		seccompChild(t, dir)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStoreUnderAndroidSeccomp$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), seccompChildEnv+"="+t.TempDir())
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "seccomp unavailable:") {
		t.Skipf("this machine cannot install a seccomp filter:\n%s", out)
	}
	if err != nil {
		t.Fatalf("the store made a system call Android kills the app for (SIGSYS = a trapped call; "+
			"see third_party/modernc-libc/DAAL-PATCH.md): %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "store ok under the filter") {
		t.Fatalf("child did not finish:\n%s", out)
	}
}

func seccompChild(t *testing.T, dir string) {
	if err := trapSyscalls(androidLegacyAMD64); err != nil {
		t.Logf("seccomp unavailable: %v", err)
		return
	}
	for round := 0; round < 2; round++ { // create, then reopen
		s, _, err := OpenOrRecover(dir, time.Now())
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		if err := s.PutSecret("k", []byte("v")); err != nil {
			t.Fatalf("put: %v", err)
		}
		if v, err := s.GetSecret("k"); err != nil || string(v) != "v" {
			t.Fatalf("get: %q %v", v, err)
		}
		if err := s.DeleteSecret("k"); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if err := s.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
	}
	t.Log("store ok under the filter")
}

// trapSyscalls installs, on every thread of this process, a seccomp filter
// that raises SIGSYS on the given x86_64 calls, as Android's does.
func trapSyscalls(nrs map[uint32]string) error {
	type sockFilter struct {
		code   uint16
		jt, jf uint8
		k      uint32
	}
	type sockFprog struct {
		len    uint16
		filter *sockFilter
	}
	const (
		ldAbsW            = 0x00 | 0x00 | 0x20 // BPF_LD|BPF_W|BPF_ABS
		jeqK              = 0x05 | 0x10 | 0x00 // BPF_JMP|BPF_JEQ|BPF_K
		retK              = 0x06               // BPF_RET|BPF_K
		retAllow          = 0x7fff0000         // SECCOMP_RET_ALLOW
		retTrap           = 0x00030000         // SECCOMP_RET_TRAP
		auditArchX8664    = 0xc000003e
		prSetNoNewPrivs   = 38
		sysSeccomp        = 317
		seccompModeFilter = 1
		filterFlagTsync   = 1
	)
	prog := []sockFilter{
		{code: ldAbsW, k: 4}, // seccomp_data.arch
		{code: jeqK, jt: 1, k: auditArchX8664},
		{code: retK, k: retAllow},
		{code: ldAbsW, k: 0}, // seccomp_data.nr
	}
	for nr := range nrs {
		prog = append(prog, sockFilter{code: jeqK, jf: 1, k: nr}, sockFilter{code: retK, k: retTrap})
	}
	prog = append(prog, sockFilter{code: retK, k: retAllow})
	fp := sockFprog{len: uint16(len(prog)), filter: &prog[0]}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, _, e := syscall.RawSyscall(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0); e != 0 {
		return e
	}
	if _, _, e := syscall.RawSyscall(sysSeccomp, seccompModeFilter, filterFlagTsync, uintptr(unsafe.Pointer(&fp))); e != 0 {
		return e
	}
	return nil
}
