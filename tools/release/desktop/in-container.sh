#!/usr/bin/env bash
# tools/release/desktop/in-container.sh: the steps tools/release/build-desktop.sh
# runs INSIDE daal-desktop-build:jammy. Not meant to be run by hand.
#
#   in-container.sh fetch               network: cargo fetch (both targets), npm ci
#   in-container.sh ui                  client-ui/dist, offline
#   in-container.sh engine <goos>       libdaalcore + libcronet into src-tauri/stage/<plat>/
#   in-container.sh check-windows       cargo check, x86_64-pc-windows-gnu (spike S1)
#   in-container.sh go-vet-windows      GOOS=windows go vet with the release tags
#   in-container.sh go-test <pkgs...>   go test (linux) for the given core packages
#   in-container.sh tauri <target> <bundles|-> <config.json>
#                                       npx tauri build; prints the bundle dir
#
# The layout it expects (build-desktop.sh sets it up):
#   /src     the repository (read-write: stage/, target-jammy/, dist)
#   /work    the build cache on the host's disk: home/, cargo/, npm/,
#            gocache/, ui/
#   /gomod   the host's Go module cache (read-only unless fetching)
#   /usr/lib/go-1.26  the host's Go (read-only)
set -euo pipefail

SRC=/src
TAURI="$SRC/client-shell/tauri"
SRC_TAURI="$TAURI/src-tauri"
export CARGO_TARGET_DIR="$SRC_TAURI/target-jammy"
# No build path in the binaries: the home and the mount point are
# rewritten (the CARGO_HOME registry sources live under /work).
export RUSTFLAGS="${RUSTFLAGS:-} --remap-path-prefix=/src=/daal --remap-path-prefix=${CARGO_HOME:-/work/cargo}=/cargo --remap-path-prefix=/work=/build"

say() { echo "in-container: $*" >&2; }
# grep that reads ALL its input. `producer | grep -q` under pipefail can
# fail with the producer's SIGPIPE after a match, which would turn a found
# home path into "not found".
has() { grep "$@" >/dev/null; }
die() { echo "in-container: FATAL: $*" >&2; exit 1; }

step="${1:?step}"; shift

case "$step" in
  fetch)
    # Network. Crates for both targets, the Tauri CLI, the UI's packages.
    say "cargo fetch (linux + windows-gnu)"
    (cd "$SRC_TAURI" && cargo fetch --locked --target x86_64-unknown-linux-gnu --target x86_64-pc-windows-gnu)
    say "npm ci (Tauri CLI)"
    (cd "$TAURI" && npm ci --no-audit --no-fund)
    "$0" ui-deps net
    ;;

  ui-deps)
    # In a worktree client-ui/node_modules is a link to another checkout's
    # folder; build-desktop.sh mounts the build cache's folder at the
    # link's target parent (DAAL_UI_NPM_DIR), so npm ci installs there and
    # never deletes through the link.
    d="${DAAL_UI_NPM_DIR:-$SRC/client-ui}"
    if [ "$d" != "$SRC/client-ui" ]; then
      cp "$SRC/client-ui/package.json" "$SRC/client-ui/package-lock.json" "$d/"
    fi
    if [ "${1:-}" = net ]; then
      say "npm ci (client-ui) in $d"
      (cd "$d" && npm ci --no-audit --no-fund)
    else
      (cd "$d" && npm ci --offline --no-audit --no-fund)
    fi
    ;;

  ui)
    "$0" ui-deps
    [ -f "$SRC/client-ui/node_modules/vite/package.json" ] \
      || die "client-ui/node_modules is not the cache's (the mount is missing)"
    say "client-ui: npm run build"
    (cd "$SRC/client-ui" && npm run build)
    ;;

  engine)
    goos="${1:?goos}"
    case "$goos" in
      linux) plat=linux-x64 ;;
      windows) plat=windows-x64 ;;
      *) die "engine: unknown goos $goos" ;;
    esac
    out="$SRC_TAURI/stage/$plat"
    rm -rf "$out"
    GOOS="$goos" GOARCH=amd64 bash "$SRC/tools/build-engine-desktop.sh" "$out"
    ;;

  check-windows)
    say "cargo check --target x86_64-pc-windows-gnu (src-tauri, with daal-desktop-core and daal-wizard)"
    (cd "$SRC_TAURI" && cargo check --locked --offline --target x86_64-pc-windows-gnu --lib --bins)
    ;;

  go-vet-windows)
    tags="cshared,singbox,daal_proxy,with_gvisor,with_quic,with_wireguard,with_utls,with_naive_outbound,with_purego,nofieldtest"
    cd "$SRC/core"
    say "GOOS=windows go vet (pure Go): engine desync proxy routestore"
    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet -tags "$tags" ./engine/ ./desync/ ./proxy/... ./routestore/...
    say "GOOS=windows go vet (cgo, mingw): abi cmd/libdaalcore engine"
    GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc-win32 \
      go vet -tags "$tags" ./abi/ ./cmd/libdaalcore/ ./engine/
    ;;

  go-test)
    cd "$SRC/core"
    go test -count=1 "$@"
    ;;

  tauri)
    target="${1:?target}"; bundles="${2:?bundles}"; config="${3:?config json}"
    cd "$TAURI"
    case "$target" in
      *-windows-gnu)
        # The app library is also built as a cdylib (Android needs one;
        # cargo has no per-target crate-type). Rust >= 1.72 hides its
        # internal symbols from that DLL with `-exclude-symbols` linker
        # directives, which need binutils >= 2.40; Ubuntu 22.04's mingw
        # binutils is 2.38, ignores them ("corrupt .drectve"), exports
        # every symbol and fails with "export ordinal too large" (and runs
        # out of memory trying). The Windows app ships only the exe, so the
        # unused DLL may export nothing beyond its .def file.
        export RUSTFLAGS="$RUSTFLAGS -C link-arg=-Wl,--exclude-all-symbols" ;;
    esac
    # client-ui/dist is built once (the ui step); no beforeBuildCommand.
    # On a Linux host the CLI accepts only Linux names for --bundles; for
    # Windows ("-") the targets come from tauri.windows.conf.json (nsis).
    if [ "$bundles" = "-" ]; then
      npx --no-install tauri build --ci --target "$target" --config "$config"
    else
      npx --no-install tauri build --ci --target "$target" --bundles "$bundles" --config "$config"
    fi
    ;;

  toolchain)
    echo "commit: ${DAAL_BUILD_COMMIT:-unknown}"
    echo "base: $(. /etc/os-release && echo "$PRETTY_NAME"), $(ldd --version | head -n1)"
    echo "rustc: $(rustc --version)"
    echo "cargo: $(cargo --version)"
    echo "go: $(go version)"
    echo "node: $(node --version), npm $(npm --version)"
    echo "tauri-cli: $(cd "$TAURI" && npx --no-install tauri --version)"
    echo "mingw gcc: $(x86_64-w64-mingw32-gcc-win32 --version | head -n1)"
    echo "makensis: $(makensis -VERSION)"
    echo "dpkg-deb: $(dpkg-deb --version | head -n1)"
    echo "rpm: $(rpm --version)"
    ;;

  compare-exports)
    # M4.1 accept: the DLL exports the same engine_* calls as the .so.
    so="$SRC_TAURI/stage/linux-x64/libdaalcore.so"
    dll="$SRC_TAURI/stage/windows-x64/libdaalcore.dll"
    a="$(nm -D --defined-only "$so" | awk '/ T engine_/{print $3}' | sort)"
    b="$(x86_64-w64-mingw32-objdump -p "$dll" | awk '/^[[:space:]]*\[ *[0-9]+\] engine_/{print $NF}' | sort)"
    if [ "$a" != "$b" ]; then
      diff <(echo "$a") <(echo "$b") >&2 || true
      die "libdaalcore.dll and libdaalcore.so export different engine_* calls"
    fi
    say "exports: $(echo "$b" | wc -l) engine_* in both the .so and the .dll"
    ;;

  verify-windows)
    out="${1:?dir}"
    user="${DAAL_HOST_USER:-}"
    fail=0
    bad() { echo "in-container: CHECK FAILED: $*" >&2; fail=1; }
    v="$(tr -d '[:space:]' < "$SRC/VERSION")"
    exe="$CARGO_TARGET_DIR/x86_64-pc-windows-gnu/release/daal-desktop.exe"
    [ -f "$out/daal-desktop.exe" ] && exe="$out/daal-desktop.exe"
    stage="$SRC_TAURI/stage/windows-x64"
    [ -f "$exe" ] || die "no $exe"
    # Exe imports: system DLLs plus WebView2Loader.dll (shipped in the
    # installer). Never the mingw runtime DLLs family PCs do not have.
    imports="$(x86_64-w64-mingw32-objdump -p "$exe" | awk '/DLL Name:/ {print $3}' | sort -u)"
    say "daal-desktop.exe imports: $(echo $imports)"
    for d in $imports; do
      case "$(echo "$d" | tr 'A-Z' 'a-z')" in
        libgcc_s_seh-1.dll|libwinpthread-1.dll|libstdc++-6.dll) bad "daal-desktop.exe imports $d (a mingw runtime DLL)" ;;
      esac
    done
    dimports="$(x86_64-w64-mingw32-objdump -p "$stage/libdaalcore.dll" | awk '/DLL Name:/ {print $3}' | sort -u)"
    for d in $dimports; do
      case "$d" in KERNEL32.dll|msvcrt.dll) ;; *) bad "libdaalcore.dll imports $d" ;; esac
    done
    # No build machine paths or names in any PE file.
    for f in "$exe" "$stage/libdaalcore.dll"; do
      for pat in /home/ /work/ /src/client-shell; do
        if strings -a "$f" | has -F -- "$pat"; then bad "$(basename "$f") contains '$pat'"; fi
        if strings -a -el "$f" | has -F -- "$pat"; then bad "$(basename "$f") contains '$pat' (UTF-16)"; fi
      done
      # The login as a whole word ("animation" must not count).
      if [ -n "$user" ] && strings -a "$f" | has -wF -- "$user"; then bad "$(basename "$f") contains the build login"; fi
      if [ -n "$user" ] && strings -a -el "$f" | has -wF -- "$user"; then bad "$(basename "$f") contains the build login (UTF-16)"; fi
    done
    if grep -aqF daal-fieldtest-compiled-v1 "$stage/libdaalcore.dll"; then bad "libdaalcore.dll carries the field-test sentinel"; fi
    # Version resource.
    strings -a -el "$exe" | has -x "$v" || bad "daal-desktop.exe has no version resource string $v"
    for inst in "$out"/*-setup*.exe; do
      [ -f "$inst" ] || continue
      n="$(basename "$inst")"
      list="$(7z l -ba "$inst" 2>/dev/null | awk '{print $NF}')"
      for want in daal-desktop.exe WebView2Loader.dll libdaalcore.dll libcronet.dll libcronet.dll.stamp uninstall.exe; do
        echo "$list" | has "$want" || bad "$n does not contain $want"
      done
      if echo "$list" | has -E '\.so$'; then bad "$n contains a .so"; fi
      if echo "$list" | has 'README'; then bad "$n contains a README from resources/"; fi
      say "$n: $(stat -c %s "$inst") bytes; files: $(echo $list)"
    done
    # The hooks are in the generated script, before the template's own
    # running-app check (M4.6 accept).
    for nsi in "$out"/.installer-*.nsi; do
      [ -f "$nsi" ] || continue
      grep -q 'hooks.nsh"' "$nsi" || bad "$(basename "$nsi") does not include hooks.nsh"
      pre="$(grep -n 'insertmacro NSIS_HOOK_PREINSTALL' "$nsi" | head -n1 | cut -d: -f1)"
      chk="$(grep -n 'insertmacro CheckIfAppIsRunning' "$nsi" | head -n1 | cut -d: -f1)"
      { [ -n "$pre" ] && [ -n "$chk" ] && [ "$pre" -lt "$chk" ]; } || bad "$(basename "$nsi"): PREINSTALL hook not before CheckIfAppIsRunning"
      grep -q 'MUI_LANGUAGE "Farsi"' "$nsi" || bad "$(basename "$nsi") has no Persian language"
    done
    [ "$fail" = 0 ] || die "Windows checks failed"
    say "Windows checks passed"
    ;;

  verify-linux)
    out="${1:?dir}"
    user="${DAAL_HOST_USER:-}"
    fail=0
    bad() { echo "in-container: CHECK FAILED: $*" >&2; fail=1; }
    tmp="$(mktemp -d /work/verify.XXXXXX)"
    trap 'rm -rf "$tmp"' EXIT
    deb="$(ls "$out"/*.deb | head -n1)"
    rpmf="$(ls "$out"/*.rpm | head -n1)"
    dpkg-deb -x "$deb" "$tmp/deb"
    # rpm2cpio exits 1 here (no rpm database) after writing the archive.
    mkdir -p "$tmp/rpm" && (cd "$tmp/rpm" && { rpm2cpio "$rpmf" 2>/dev/null || true; } | cpio -idm --quiet)
    # glibc floor: 2.35 (Ubuntu 22.04).
    for root in "$tmp/deb" "$tmp/rpm"; do
      max="$(find "$root" -type f -exec sh -c 'file -b "$1" | grep -q ^ELF && objdump -T "$1"' _ {} \; 2>/dev/null \
        | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/GLIBC_//' | sort -V | tail -n1)"
      say "$(basename "$root"): highest GLIBC_ symbol version $max"
      if [ "$(printf '%s\n2.35\n' "$max" | sort -V | tail -n1)" != "2.35" ]; then bad "$(basename "$root") needs GLIBC_$max (> 2.35)"; fi
    done
    dep="$(dpkg-deb -f "$deb" Depends)"
    say "Depends: $dep"
    for want in libwebkit2gtk-4.1-0 libgtk-3-0 libglib2.0-bin; do
      echo "$dep" | has "$want" || bad "Depends lacks $want"
    done
    echo "$dep" | has appindicator || bad "Depends lacks the appindicator library (tray)"
    say "Maintainer: $(dpkg-deb -f "$deb" Maintainer); Description: $(dpkg-deb -f "$deb" Description | head -n1)"
    if dpkg-deb -f "$deb" Homepage | has .; then bad "deb has a Homepage field (spec D20)"; fi
    say "rpm Requires: $(rpm -qpR "$rpmf" 2>/dev/null | tr '\n' ' ')"
    n_engine="$(find "$tmp/deb" -name libdaalcore.so | wc -l)"
    n_cronet="$(find "$tmp/deb" -name libcronet.so | wc -l)"
    [ "$n_engine" = 1 ] || bad "deb has $n_engine libdaalcore.so"
    [ "$n_cronet" = 1 ] || bad "deb has $n_cronet libcronet.so"
    if find "$tmp/deb" -path '*resources*' -name 'README*' | has .; then bad "deb carries a README from resources/"; fi
    if find "$tmp/deb" -name '*.dll' | has .; then bad "deb carries a .dll"; fi
    for f in $(find "$tmp/deb" -type f -name 'daal-desktop' -o -type f -name 'libdaalcore.so'); do
      if grep -aqF daal-fieldtest-compiled-v1 "$f"; then bad "$(basename "$f") carries the field-test sentinel"; fi
      for pat in /home/ /work/ /src/client-shell; do
        if strings -a "$f" | has -F -- "$pat"; then bad "$(basename "$f") contains '$pat'"; fi
      done
      if [ -n "$user" ] && strings -a "$f" | has -wF -- "$user"; then bad "$(basename "$f") contains the build login"; fi
    done
    for d in $(find "$tmp/deb" -name '*.desktop'); do desktop-file-validate "$d" || bad "$(basename "$d") does not validate"; done
    say "deb contents:"; dpkg-deb -c "$deb" | awk '{print "  " $NF}' >&2
    [ "$fail" = 0 ] || die "Linux checks failed"
    say "Linux checks passed"
    ;;

  *) die "unknown step '$step'" ;;
esac
