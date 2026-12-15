// Command android-syscalls fails when Go code linked into the Android
// engine makes a system call that Android's app seccomp filter kills.
//
// Run it through tools/check-android-syscalls.sh, which passes the
// engine's build tags. Standard library only; no build; a few seconds.
//
// # WHY
//
// Android runs every app under a seccomp filter: the system calls bionic
// itself makes for that ABI, plus a short app list, minus calls apps may
// not make (setuid, mount, ...). Anything else kills the app with SIGSYS,
// with no Go panic and no error to handle. bionic never makes the old
// path and id calls that have an *at or *32 replacement (open, stat,
// lstat, access, 16-bit geteuid on ARM, ...). modernc libc made them raw,
// and pressing Connect closed the app on 32-bit phones (geteuid, ARM
// call 49) and on x86_64 (lstat); see third_party/modernc-libc.
//
// # WHAT IT CHECKS
//
// For android/arm, android/arm64 and android/amd64, for every package
// `go list -deps` links into ./cmd/libdaalcore with the given tags:
//
//  1. a SYS_<NAME> constant whose call is blocked on that ABI, named in a
//     Go file of any package other than syscall and golang.org/x/sys/unix
//     (where they are defined);
//  2. a numeric system call: Syscall(5, ...), X__syscall3(tls, 240, ...);
//  3. a call to a syscall or golang.org/x/sys/unix function that, on that
//     ABI, makes a blocked call (worked out from their sources: unix.Lstat
//     is lstat64 on arm, unix.Pause is pause on amd64);
//  4. assembly or C files outside the standard library that hold a system
//     call instruction or syscall() call, for review.
//
// Every finding must be on tools/android-syscalls/allow.txt with the
// reason it cannot happen on a phone (a fallback only taken on ENOSYS, a
// platform the engine never runs, a call the app allowlist permits, ...).
// A finding not on the list fails; a list entry nothing matches fails too,
// so the list cannot rot.
//
// The standard library is trusted (Go supports Android; its own calls are
// Android's business upstream) except where 3 applies to it: a std package
// calling a blocked syscall-package wrapper is still reported.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// appBlocked: calls bionic makes but Android forbids apps
// (bionic/libc/SECCOMP_BLOCKLIST_APP.TXT), on every ABI.
var appBlocked = words(`
	SETGID SETGID32 SETUID SETUID32 SETREGID SETREGID32 SETREUID SETREUID32
	SETRESGID SETRESGID32 SETFSGID SETFSGID32 SETFSUID SETFSUID32
	SETGROUPS SETGROUPS32 ADJTIMEX CLOCK_ADJTIME CLOCK_SETTIME SETTIMEOFDAY
	ACCT SYSLOG CAPSET CHROOT INIT_MODULE FINIT_MODULE DELETE_MODULE MOUNT
	UMOUNT UMOUNT2 SWAPON SWAPOFF SETDOMAINNAME SETHOSTNAME REBOOT`)

// legacy: per ABI, calls bionic never makes because it uses a newer one
// (the *at family, *32 ids, pipe2, dup3, pselect6, ppoll, epoll_pwait,
// getdents64, fstatat64, ...). Some of them are on Android's app allowlist
// on some releases; geteuid on ARM and lstat on x86_64 are not, and which
// ones are has changed between releases, so all of them count here.
// Not listed: fcntl on ARM (bionic makes fcntl64), because Go's own os
// and net packages make it on every file and socket, and the app ran on a
// 32-bit phone until it reached modernc's geteuid; it is on the app list.
var legacy = map[string]map[string]bool{
	"arm": words(`
		OPEN CREAT LINK UNLINK MKNOD CHMOD LCHOWN LCHOWN32 CHOWN CHOWN32 FCHOWN
		GETUID GETGID GETEUID GETEGID GETGROUPS GETRESUID GETRESGID
		PAUSE ACCESS NICE RENAME MKDIR RMDIR PIPE DUP2 USTAT GETPGRP
		SIGACTION SIGSUSPEND SIGPENDING SIGRETURN SIGPROCMASK SYMLINK READLINK
		USELIB TRUNCATE FTRUNCATE STATFS FSTATFS STAT LSTAT FSTAT STAT64 LSTAT64
		GETDENTS _NEWSELECT SELECT POLL EPOLL_CREATE EPOLL_WAIT UTIMES UTIME
		FUTIMESAT INOTIFY_INIT SIGNALFD EVENTFD TIME ALARM GETRLIMIT MMAP
		READDIR SOCKETCALL IPC _SYSCTL BDFLUSH VHANGUP FORK`),
	"amd64": words(`
		OPEN STAT LSTAT POLL ACCESS PIPE SELECT DUP2 PAUSE ALARM FORK GETDENTS
		RENAME MKDIR RMDIR CREAT LINK UNLINK SYMLINK READLINK CHMOD CHOWN LCHOWN
		UTIME MKNOD USELIB USTAT SYSFS GETPGRP TIME FUTIMESAT UTIMES
		EPOLL_CREATE EPOLL_WAIT EPOLL_CTL_OLD EPOLL_WAIT_OLD INOTIFY_INIT
		SIGNALFD EVENTFD _SYSCTL CREATE_MODULE GET_KERNEL_SYMS QUERY_MODULE
		NFSSERVCTL GETPMSG PUTPMSG AFS_SYSCALL TUXCALL SECURITY VSERVER
		IOPERM IOPL MODIFY_LDT REMAP_FILE_PAGES`),
	// arm64 has none of the legacy calls: its table starts at the *at family.
	"arm64": {},
}

var archs = []string{"arm", "arm64", "amd64"}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

func blocked(arch, name string) bool { return appBlocked[name] || legacy[arch][name] }

// union returns a with the names of b it lacks appended.
func union(a, b []string) []string {
	have := map[string]bool{}
	for _, s := range a {
		have[s] = true
	}
	for _, s := range b {
		if !have[s] {
			a = append(a, s)
			have[s] = true
		}
	}
	return a
}

type pkg struct {
	ImportPath string
	Dir        string
	Standard   bool
	GoFiles    []string
	CgoFiles   []string
	SFiles     []string
	CFiles     []string
}

type finding struct {
	arch, pkg, file, what string
	line                  int
}

// key is what allow.txt matches: arch, package, file base name, what.
func (f finding) key() string {
	return fmt.Sprintf("%s %s %s %s", f.arch, f.pkg, filepath.Base(f.file), f.what)
}

func main() {
	tagsets := flag.String("tags", "", "build tag sets, separated by ';' (each a comma list)")
	moddir := flag.String("C", "core", "module directory holding ./cmd/libdaalcore")
	allow := flag.String("allow", "tools/android-syscalls/allow.txt", "reviewed findings")
	report := flag.Bool("report", false, "print every finding, allowed ones too, with the reason")
	flag.Parse()
	if *tagsets == "" {
		fatal("no -tags given")
	}

	allowed, err := readAllow(*allow)
	if err != nil {
		fatal(err.Error())
	}

	seen := map[string]finding{}
	npkgs := map[string]int{}
	for _, arch := range archs {
		pkgs := map[string]*pkg{}
		for _, tags := range strings.Split(*tagsets, ";") {
			ps, err := goList(*moddir, arch, tags)
			if err != nil {
				fatal(err.Error())
			}
			// A package can hold different files under different tags
			// (core/engine's naive loader, core/abi's field-test file):
			// scan the union, not the last tag set's list.
			for _, p := range ps {
				if q := pkgs[p.ImportPath]; q != nil {
					q.GoFiles = union(q.GoFiles, p.GoFiles)
					q.CgoFiles = union(q.CgoFiles, p.CgoFiles)
					q.SFiles = union(q.SFiles, p.SFiles)
					q.CFiles = union(q.CFiles, p.CFiles)
					continue
				}
				pkgs[p.ImportPath] = p
			}
		}
		npkgs[arch] = len(pkgs)
		for _, f := range scan(arch, pkgs) {
			seen[f.key()] = f
		}
	}

	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	bad := 0
	for _, k := range keys {
		f := seen[k]
		reason, ok := allowed[k]
		switch {
		case !ok:
			bad++
			fmt.Printf("BLOCKED  %s\n         %s:%d\n", k, f.file, f.line)
		case *report:
			fmt.Printf("allowed  %s\n         %s\n", k, reason)
		}
	}
	stale := 0
	for k := range allowed {
		if _, ok := seen[k]; !ok {
			stale++
			fmt.Printf("STALE    %s (on %s, matched by nothing: delete the line)\n", k, *allow)
		}
	}
	fmt.Printf("android-syscalls: %d/%d/%d packages (arm/arm64/amd64), %d findings, %d reviewed, %d not reviewed, %d stale\n",
		npkgs["arm"], npkgs["arm64"], npkgs["amd64"], len(seen), len(seen)-bad, bad, stale)
	if bad > 0 || stale > 0 {
		fmt.Println("A system call Android's seccomp filter kills is reachable in the engine, or allow.txt is out of date.")
		fmt.Println("Use the *at / *32 / pipe2 / dup3 / ppoll / pselect6 call bionic makes, or, if the call cannot")
		fmt.Println("happen on a phone, add the line with the reason to " + *allow + ".")
		os.Exit(1)
	}
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "android-syscalls: FATAL: "+msg)
	os.Exit(2)
}

func readAllow(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]string{}
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, reason, ok := strings.Cut(line, "#")
		fs := strings.Fields(k)
		if !ok || len(fs) != 4 || strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("%s:%d: want `<arch> <package> <file> <what> # reason`", path, n)
		}
		m[strings.Join(fs, " ")] = strings.TrimSpace(reason)
	}
	return m, sc.Err()
}

func goList(dir, arch, tags string) ([]*pkg, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=ImportPath,Dir,Standard,GoFiles,CgoFiles,SFiles,CFiles",
		"-tags", tags, "./cmd/libdaalcore")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=android", "GOARCH="+arch, "CGO_ENABLED=1", "GOFLAGS=-mod=readonly")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list (android/%s, tags %s): %v\n%s", arch, tags, err, stderr.String())
	}
	var ps []*pkg
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		p := new(pkg)
		if err := dec.Decode(p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		ps = append(ps, p)
	}
	if len(ps) < 50 {
		return nil, fmt.Errorf("go list (android/%s) found only %d packages; refusing to pass on that", arch, len(ps))
	}
	return ps, nil
}

const xsys = "golang.org/x/sys/unix"

func scan(arch string, pkgs map[string]*pkg) []finding {
	var out []finding
	// What each wrapper package's exported functions end up calling.
	// syscall first: golang.org/x/sys/unix calls into it (unix.Setuid is
	// syscall.Setuid).
	wrappers := map[string]map[string][]string{}
	for _, path := range []string{"syscall", xsys} {
		if p := pkgs[path]; p != nil {
			wrappers[path] = blockedFuncs(arch, p, wrappers["syscall"])
		}
	}
	numbers := sysNumbers(arch, pkgs[xsys])

	for _, p := range pkgs {
		files := append(append([]string{}, p.GoFiles...), p.CgoFiles...)
		for _, name := range files {
			path := filepath.Join(p.Dir, name)
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				fatal(err.Error())
			}
			// import name -> path, for the two wrapper packages
			imports := map[string]string{}
			for _, im := range f.Imports {
				ip, _ := strconv.Unquote(im.Path.Value)
				if ip != "syscall" && ip != xsys {
					continue
				}
				n := filepath.Base(ip)
				if im.Name != nil {
					n = im.Name.Name
				}
				imports[n] = ip
			}
			add := func(pos token.Pos, what string) {
				out = append(out, finding{arch, p.ImportPath, path, what, fset.Position(pos).Line})
			}
			inWrapper := p.ImportPath == "syscall" || p.ImportPath == xsys
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					id, ok := x.X.(*ast.Ident)
					if !ok || inWrapper {
						return true
					}
					ip := imports[id.Name]
					if ip == "" {
						return true
					}
					if name, ok := strings.CutPrefix(x.Sel.Name, "SYS_"); ok {
						if blocked(arch, name) {
							add(x.Pos(), "SYS_"+name)
						}
					} else if calls := wrappers[ip][x.Sel.Name]; len(calls) > 0 {
						add(x.Pos(), filepath.Base(ip)+"."+x.Sel.Name+"="+strings.Join(calls, ","))
					}
				case *ast.Ident:
					// a bare SYS_X outside the wrapper packages (a package
					// with its own table) counts too
					if name, ok := strings.CutPrefix(x.Name, "SYS_"); ok && !inWrapper && !p.Standard && blocked(arch, name) {
						add(x.Pos(), "SYS_"+name)
					}
				case *ast.CallExpr:
					if p.Standard || inWrapper || len(x.Args) == 0 {
						return true
					}
					fn := calleeName(x.Fun)
					if !rawSyscallFunc.MatchString(fn) {
						return true
					}
					args := x.Args
					if strings.HasPrefix(fn, "X__syscall") && len(args) > 1 {
						args = args[1:] // (tls, trap, ...)
					}
					if num, ok := intLit(args[0]); ok {
						name := numbers[num]
						if name == "" || blocked(arch, name) {
							add(x.Pos(), fmt.Sprintf("syscall#%d(%s)", num, name))
						}
					}
				}
				return true
			})
		}
		if p.Standard {
			continue
		}
		for _, name := range append(append([]string{}, p.SFiles...), p.CFiles...) {
			path := filepath.Join(p.Dir, name)
			b, err := os.ReadFile(path)
			if err != nil {
				fatal(err.Error())
			}
			// Which call it makes is for a person to read; the hash makes
			// any change to the file a new finding to review.
			if line := asmSyscall(b, name); line > 0 {
				sum := sha256.Sum256(b)
				out = append(out, finding{arch, p.ImportPath, path, "native-syscall@" + hex.EncodeToString(sum[:6]), line})
			}
		}
	}
	return out
}

var rawSyscallFunc = regexp.MustCompile(`^(Raw)?Syscall(6|9)?(NoError)?$|^X__syscall[0-9]$|^syscall$`)

func calleeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return ""
}

// intLit reads 49, int32(49), int64(49), uintptr(49).
func intLit(e ast.Expr) (int, bool) {
	for {
		switch x := e.(type) {
		case *ast.BasicLit:
			if x.Kind != token.INT {
				return 0, false
			}
			n, err := strconv.ParseInt(x.Value, 0, 64)
			return int(n), err == nil
		case *ast.ParenExpr:
			e = x.X
		case *ast.CallExpr:
			if len(x.Args) != 1 {
				return 0, false
			}
			e = x.Args[0]
		default:
			return 0, false
		}
	}
}

var (
	asmSys = regexp.MustCompile(`(?m)^\s*(SYSCALL|SVC|SWI|INVOKE_SYSCALL)\b|\bsyscall\s*\(|__NR_`)
)

func asmSyscall(b []byte, name string) int {
	loc := asmSys.FindIndex(b)
	if loc == nil {
		return 0
	}
	return bytes.Count(b[:loc[0]], []byte("\n")) + 1
}

// sysNumbers maps a system call number to its SYS_ name on arch, from
// x/sys's own table.
func sysNumbers(arch string, xs *pkg) map[int]string {
	m := map[int]string{}
	if xs == nil {
		return m
	}
	b, err := os.ReadFile(filepath.Join(xs.Dir, "zsysnum_linux_"+arch+".go"))
	if err != nil {
		fatal(err.Error())
	}
	re := regexp.MustCompile(`(?m)^\s*SYS_(\w+)\s*=\s*(\d+)`)
	for _, s := range re.FindAllSubmatch(b, -1) {
		n, _ := strconv.Atoi(string(s[2]))
		if _, dup := m[n]; !dup {
			m[n] = string(s[1])
		}
	}
	return m
}

// blockedFuncs: for each exported function of a wrapper package, the
// blocked SYS_ names it reaches through the package's own functions.
func blockedFuncs(arch string, p *pkg, syscallPkg map[string][]string) map[string][]string {
	direct := map[string]map[string]bool{} // func -> SYS names it names
	callees := map[string]map[string]bool{}
	alias := map[string]string{} // package-level const/var -> SYS name
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range append(append([]string{}, p.GoFiles...), p.CgoFiles...) {
		f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			fatal(err.Error())
		}
		files = append(files, f)
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range g.Specs {
				vs, ok := s.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, v := range vs.Values {
					if id, ok := v.(*ast.Ident); ok && strings.HasPrefix(id.Name, "SYS_") && i < len(vs.Names) {
						alias[vs.Names[i].Name] = id.Name
					}
				}
			}
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || fd.Recv != nil {
				continue
			}
			name := fd.Name.Name
			if direct[name] == nil {
				direct[name], callees[name] = map[string]bool{}, map[string]bool{}
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					s := x.Name
					if a, ok := alias[s]; ok {
						s = a
					}
					if sys, ok := strings.CutPrefix(s, "SYS_"); ok && blocked(arch, sys) {
						direct[name][s] = true
					}
				case *ast.CallExpr:
					if id, ok := x.Fun.(*ast.Ident); ok {
						callees[name][id.Name] = true
					}
					// x/sys/unix forwarding to the syscall package
					if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "syscall" {
							for _, s := range syscallPkg[sel.Sel.Name] {
								direct[name][s] = true
							}
						}
					}
				}
				return true
			})
		}
	}
	memo := map[string]map[string]bool{}
	var reach func(string, map[string]bool) map[string]bool
	reach = func(fn string, onPath map[string]bool) map[string]bool {
		if r, ok := memo[fn]; ok {
			return r
		}
		if onPath[fn] {
			return nil
		}
		onPath[fn] = true
		r := map[string]bool{}
		for s := range direct[fn] {
			r[s] = true
		}
		for c := range callees[fn] {
			for s := range reach(c, onPath) {
				r[s] = true
			}
		}
		delete(onPath, fn)
		memo[fn] = r
		return r
	}
	out := map[string][]string{}
	for fn := range direct {
		if !ast.IsExported(fn) {
			continue
		}
		var ss []string
		for s := range reach(fn, map[string]bool{}) {
			ss = append(ss, s)
		}
		if len(ss) > 0 {
			sort.Strings(ss)
			out[fn] = ss
		}
	}
	return out
}
