#!/usr/bin/env bash
# tools/release/build-desktop.sh: make the desktop installers that are
# handed over (Windows NSIS, Linux deb/rpm/AppImage), inside one Ubuntu 22.04
# container, and refuse to make a wrong one.
#
# specs/desktop-packaging-v1.md M3.1, M3.2, M4.1, M4.4, M4.7.
#
# WHY A CONTAINER. The shell built on this laptop needs GLIBC_2.39 and
# would not start on Ubuntu 22.04 or Debian 12; built in ubuntu:22.04 it
# needs at most 2.35, which the Linux check enforces. The same image holds
# mingw-w64 (win32 threads) and NSIS for the Windows build
# (x86_64-pc-windows-gnu, spec D1): no Windows machine, no Microsoft SDK.
#
# MODES (one per run)
#
#   --image         build the image daal-desktop-build:jammy from
#                   tools/release/desktop/Dockerfile.jammy. NETWORK (apt,
#                   rustup, Node; each pinned or hash-checked there).
#   --fetch         NETWORK: cargo fetch for both targets, npm ci for the
#                   Tauri CLI and client-ui, into the build cache, the
#                   AppImage bundler's tools (linuxdeploy, its gtk and
#                   gstreamer plugins, AppRun; GitHub) and the Windows
#                   bundler's tools (as --fetch-windows-tools), each checked
#                   against tools/release/desktop/tools.sha256. Not the
#                   appimage plugin: the pinned linuxdeploy's built-in one
#                   packs the image. The Go modules come from the host's
#                   module cache.
#   --fetch-windows-tools
#                   NETWORK (owner approval 2026-12-17), only these three,
#                   into the bundler's cache: nsis_tauri_utils.dll v0.5.3
#                   (GitHub; must also match the SHA1 the bundler pins),
#                   the WebView2 Evergreen bootstrapper and the WebView2
#                   Standalone installer x64 (Microsoft's fwlinks; each must
#                   carry Microsoft Corporation's Authenticode signature,
#                   verified up to tools/release/desktop/microsoft-roots.crt).
#                   Each is pinned by sha256 in tools.sha256.
#   --windows       offline: engine DLL, daal-deploy, Windows shell, both NSIS installers
#                   (Daal_<v>_x64-setup.exe with the WebView2 bootstrapper,
#                   Daal_<v>_x64-setup-full.exe with the offline WebView2
#                   installer; the full one is the default to hand out),
#                   and, outside the version folder, the app folder for the
#                   VM tests only (dist-release/desktop/vm/<v>/, NOT for
#                   handing out).
#                   Per user, no admin. Unsigned (no code-signing key yet).
#   --linux         offline: engine .so, the daal command, daal-deploy, Linux shell,
#                   .deb, .rpm and AppImage.
#   --all           --linux then --windows.
#   --check-windows offline: spike S1 only (cargo check for the Windows
#                   target, the app and daal-cli; GOOS=windows go vet), no
#                   artefacts.
#
# FLAGS
#   --compile-only  build and check, then delete the output.
#   --update-pins   with --fetch or --fetch-windows-tools: a downloaded tool whose sha256 is new or
#                   changed is pinned in tools.sha256 (the change is
#                   printed) instead of refused. Check the diff.
#   --dev           allow a dirty tree; output goes to
#                   dist-release/desktop/<v>-dev/ and SOURCE_COMMIT says
#                   "-dirty". Never hand a --dev build to anyone.
#
# WHAT A BUILD DOES, in order (a red step stops it)
#   1. One run at a time (a lock in .git); the whole run holds
#      tools/heavy.sh's lock, so no other heavy job runs beside it.
#   2. VERSION == tauri.conf.json version == src-tauri/Cargo.toml version
#      == daal-cli/Cargo.toml version;
#      no "-dev" in a release; a clean tree unless --dev.
#   3. client-ui/dist, built once in the container (npm ci --offline).
#   4. The engine for the target (tools/build-engine-desktop.sh, in the
#      container), staged fresh into client-shell/tauri/src-tauri/stage/.
#      Windows: imports only KERNEL32/msvcrt; exports equal the Linux
#      engine's when that is staged too.
#   4a. Linux: the daal command (daal-cli, release, CARGO_TARGET_DIR
#      client-shell/tauri/target-jammy) into src-tauri/binaries/ for the
#      bundle's externalBin (/usr/bin/daal); it links no window library
#      (tools/check-cli-linkage.sh).
#   4b. Both: the publisher helper daal-deploy (cmd/daal-deploy, pure Go,
#      in the container) into src-tauri/binaries/, an externalBin beside
#      daal-desktop: the app runs it for publisher steps and to open a
#      person's .sbpx. Static on Linux; on Windows only kernel32.dll and
#      the GUI subsystem (no console window).
#   5. npx tauri build with --network none, CARGO_TARGET_DIR
#      src-tauri/target-jammy, the release-only config in
#      client-shell/tauri/packaging/tauri.release.<os>.json (spec D30).
#   5b. Linux: the AppImage's AppDir gets the engine, Cronet and daal
#      back byte for byte (linuxdeploy strips and patches every ELF) and
#      is packed again with the appimagetool inside the pinned linuxdeploy.
#   5a. Before and after each bundler run: every tool the bundler downloaded
#      into its cache matches tools/release/desktop/tools.sha256 (M3.5,
#      M4.4), or the run stops. The WebView2 files also need Microsoft's
#      signature. Windows: the three Windows tools must be there.
#   5c. Windows: the bundler runs once (embedBootstrapper); both
#      installers are made from its installer.nsi (in-container.sh
#      nsis-installers): one line changed so an upgrade keeps the person's
#      settings, and in the full one the WebView2 offline installer (the
#      bundler's offlineInstaller mode asks Microsoft on every build).
#   6. Checks (M3.6, M4.7), then copies to dist-release/desktop/<v>/<os>/
#      with SHA256SUMS, SOURCE_COMMIT and toolchain.txt.
#   7. SHA256SUMS.sig with the desktop release key (spec D23) when
#      DAAL_DESKTOP_RELEASE_KEY names one OUTSIDE the repository. With no
#      key configured the sums are left unsigned and the run says so.
#
# ENV
#   DAAL_DESKTOP_CACHE         build cache on disk (default
#                              ~/.cache/daal-desktop-build; never /tmp,
#                              which is a RAM disk here)
#   DAAL_DESKTOP_RELEASE_KEY   path of the Ed25519 private key (optional)
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
ME="build-desktop"
IMAGE="daal-desktop-build:jammy"
CACHE="${DAAL_DESKTOP_CACHE:-$HOME/.cache/daal-desktop-build}"
GOROOT_HOST="/usr/lib/go-1.26"
# Ubuntu's Go keeps src/, lib/, api/ under /usr/share (links from GOROOT).
GOSHARE_HOST="/usr/share/go-1.26"
GOMOD_HOST="${GOMODCACHE:-$HOME/go/pkg/mod}"
TAURI_DIR="$ROOT/client-shell/tauri"
SRC_TAURI="$TAURI_DIR/src-tauri"

say() { echo "$ME: $*" >&2; }
die() { echo "$ME: FATAL: $*" >&2; exit 1; }

mode=""; compile_only=0; dev=0; update_pins=0
for a in "$@"; do
  case "$a" in
    --image|--fetch|--fetch-windows-tools|--windows|--linux|--all|--check-windows)
      [[ -z "$mode" ]] || die "one mode per run (got $mode and $a)"
      mode="$a" ;;
    --compile-only) compile_only=1 ;;
    --dev) dev=1 ;;
    --update-pins) update_pins=1 ;;
    -h|--help) sed -n '2,/^set /{/^#/p}' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument '$a' (see --help)" ;;
  esac
done
[[ -n "$mode" ]] || die "no mode given (see --help)"
[[ $update_pins -eq 0 || "$mode" == --fetch || "$mode" == --fetch-windows-tools ]] \
  || die "--update-pins goes with --fetch or --fetch-windows-tools only"

case "$CACHE" in /tmp/*) die "DAAL_DESKTOP_CACHE is under /tmp (a RAM disk here); use a folder on disk" ;; esac

# ---- one heavy job at a time ----------------------------------------------
# Re-run this script under tools/heavy.sh unless a parent already holds it.
if [[ -z "${DAAL_HEAVY_JOB:-}" ]]; then
  exec "$ROOT/tools/heavy.sh" "$0" "$@"
fi

# ---- one run of this script at a time --------------------------------------
gd="$(git -C "$ROOT" rev-parse --git-common-dir)"
case "$gd" in /*) ;; *) gd="$ROOT/$gd" ;; esac
exec 8>>"$gd/daal-build-desktop.lock"
flock -n 8 || die "another run of build-desktop.sh is building now (lock $gd/daal-build-desktop.lock)"

mkdir -p "$CACHE"/{home,cargo,npm,gocache,ui-npm,logs}

# ---- the container --------------------------------------------------------
# run_in <net|offline> <step> [args...]: one in-container step.
run_in() {
  local net="$1"; shift
  local netflag=(--network none) gomod_mode=ro
  if [[ "$net" == net ]]; then netflag=(); fi
  docker image inspect "$IMAGE" >/dev/null 2>&1 \
    || die "the image $IMAGE is missing: run tools/release/build-desktop.sh --image first"
  # client-ui/node_modules. In a worktree it is an absolute link to
  # another checkout's folder: the cache's folder $CACHE/ui-npm is mounted
  # as the link target's parent, so npm ci installs there and never
  # deletes through the link. In a plain checkout npm ci runs in client-ui.
  local nm="$ROOT/client-ui/node_modules" ui_npm_dir=/src/client-ui ui_mount=() t
  if [[ -L "$nm" ]]; then
    t="$(readlink "$nm")"
    [[ "$t" == /* && "$(basename "$t")" == node_modules ]] \
      || die "client-ui/node_modules is a link this script does not handle ($t)"
    ui_npm_dir="$(dirname "$t")"
    mkdir -p "$CACHE/ui-npm"
    ui_mount=(-v "$CACHE/ui-npm:$ui_npm_dir")
  fi
  # Under rootless Docker the container's root is this user, and this
  # user's own number is a stranger there who may not write the mounts.
  local who; who="$(id -u):$(id -g)"
  if docker info --format '{{.SecurityOptions}}' 2>/dev/null | grep -q 'name=rootless'; then who=0:0; fi
  docker run --rm "${netflag[@]}" "${ui_mount[@]}" "${RUN_EXTRA[@]}" \
    -e DAAL_UI_NPM_DIR="$ui_npm_dir" \
    --memory 6g --memory-swap 6g \
    --user "$who" \
    -e HOME=/work/home -e CARGO_HOME=/work/cargo -e npm_config_cache=/work/npm \
    -e GOCACHE=/work/gocache -e GOMODCACHE=/gomod -e GOPROXY=off -e GOTOOLCHAIN=local \
    -e GOFLAGS="-mod=readonly -p=3" -e GOMAXPROCS=4 \
    -e CARGO_BUILD_JOBS=4 -e APPIMAGE_EXTRACT_AND_RUN=1 \
    -e CARGO_NET_OFFLINE="$([[ "$net" == net ]] && echo false || echo true)" \
    -e DAAL_BUILD_COMMIT="$COMMIT" -e DAAL_HOST_USER="$(id -un)" \
    -e TAURI_SIGNING_PRIVATE_KEY= \
    -v "$ROOT:/src" -v "$CACHE:/work" \
    -v "$GOMOD_HOST:/gomod:$gomod_mode" -v "$GOROOT_HOST:$GOROOT_HOST:ro" -v "$GOSHARE_HOST:$GOSHARE_HOST:ro" \
    -w /src "$IMAGE" bash /src/tools/release/desktop/in-container.sh "$@"
}

# Extra docker arguments for one run_in call (the output folder to check:
# dist-release may be a link out of the repository).
RUN_EXTRA=()

COMMIT="$(git -C "$ROOT" rev-parse --short=7 HEAD)"
if [[ -n "$(git -C "$ROOT" status --porcelain)" ]]; then COMMIT="$COMMIT-dirty"; fi

# ---- version and tree -----------------------------------------------------
check_version_and_tree() {
  local v tv cv
  v="$(tr -d '[:space:]' < "$ROOT/VERSION")"
  tv="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$SRC_TAURI/tauri.conf.json")"
  cv="$(sed -n 's/^version = "\(.*\)"$/\1/p' "$SRC_TAURI/Cargo.toml" | head -n1)"
  [[ "$v" == "$tv" ]] || die "VERSION ($v) and tauri.conf.json ($tv) differ"
  [[ "$v" == "$cv" ]] || die "VERSION ($v) and src-tauri/Cargo.toml ($cv) differ"
  cv="$(sed -n 's/^version = "\(.*\)"$/\1/p' "$TAURI_DIR/daal-cli/Cargo.toml" | head -n1)"
  [[ "$v" == "$cv" ]] || die "VERSION ($v) and daal-cli/Cargo.toml ($cv) differ"
  if [[ $dev -eq 0 ]]; then
    [[ "$v" != *-dev* ]] || die "VERSION $v is a -dev version; a release needs a plain a.b.c (or pass --dev)"
    [[ "$COMMIT" != *-dirty ]] || die "the tree has uncommitted changes; commit first (or pass --dev for a build nobody gets)"
  fi
  VERSION="$v"
  OUTDIR="$ROOT/dist-release/desktop/$v"
  [[ $dev -eq 0 ]] || OUTDIR="$ROOT/dist-release/desktop/$v-dev"
}

# ---- signing (spec D23) ---------------------------------------------------
sign_sums() {
  local dir="$1" key="${DAAL_DESKTOP_RELEASE_KEY:-}"
  if [[ -z "$key" ]]; then
    say "NOT SIGNED: no desktop release key is configured (DAAL_DESKTOP_RELEASE_KEY)."
    say "  $dir/SHA256SUMS is written unsigned. The key does not exist yet (spec §5 item 4)."
    rm -f "$dir/SHA256SUMS.sig"
    return 0
  fi
  [[ -f "$key" ]] || die "DAAL_DESKTOP_RELEASE_KEY does not name a file"
  local rk; rk="$(cd "$(dirname "$key")" && pwd -P)/$(basename "$key")"
  case "$rk" in "$ROOT"/*) die "the release key is inside the repository; keep it outside the tree" ;; esac
  openssl pkeyutl -sign -inkey "$rk" -rawin -in "$dir/SHA256SUMS" -out "$dir/SHA256SUMS.sig"
  say "signed: $dir/SHA256SUMS.sig"
}

write_meta() { # <dir> <os>
  local dir="$1" os="$2"
  local files
  files="$(cd "$dir" && find . -type f ! -name SHA256SUMS ! -name SHA256SUMS.sig ! -name SOURCE_COMMIT ! -name toolchain.txt | sed 's|^\./||' | sort)"
  (cd "$dir" && printf '%s\n' "$files" | xargs -d '\n' sha256sum -- > SHA256SUMS)
  echo "$COMMIT" > "$dir/SOURCE_COMMIT"
  run_in offline toolchain > "$dir/toolchain.txt"
  {
    echo "image: $(docker image inspect --format '{{.Id}}' "$IMAGE")"
    echo "os: $os"
    echo "sizes:"
    (cd "$dir" && printf '%s\n' "$files" | while IFS= read -r f; do printf '  %s %s\n' "$f" "$(stat -c %s "$f")"; done)
  } >> "$dir/toolchain.txt"
  sign_sums "$dir"
}

# ---- builds ---------------------------------------------------------------
release_config() { # <os> <extra-json-or-empty> -> path of a merged config file under src-tauri/target-jammy
  local os="$1" extra="$2" out
  out="$SRC_TAURI/target-jammy/release-config-$os.json"
  mkdir -p "$SRC_TAURI/target-jammy"
  python3 - "$TAURI_DIR/packaging/tauri.release.$os.json" "$extra" "$out" <<'PY'
import json, sys
base = json.load(open(sys.argv[1]))
extra = json.loads(sys.argv[2]) if sys.argv[2] else {}
def merge(a, b):
    for k, v in b.items():
        if isinstance(v, dict) and isinstance(a.get(k), dict):
            merge(a[k], v)
        else:
            a[k] = v
    return a
cfg = merge(base, extra)
cfg = merge(cfg, {"build": {"beforeBuildCommand": ""}})
json.dump(cfg, open(sys.argv[3], "w"), indent=2)
PY
  echo "/src/${out#"$ROOT"/}"
}

# stage_unpackaged: the app folder as built (exe, WebView2Loader.dll,
# resources/), for the VM tests only. NOT an installer; never hand it to
# anyone. It goes OUTSIDE the version folder that is copied to hand out
# (dist-release/desktop/vm/<v>/windows-unpackaged-VM-ONLY/), with a
# NOT-FOR-HANDOUT.txt inside.
stage_unpackaged() {
  local rel="$SRC_TAURI/target-jammy/x86_64-pc-windows-gnu/release"
  local u="$ROOT/dist-release/desktop/vm/$(basename "$OUTDIR")/windows-unpackaged-VM-ONLY"
  rm -rf "$OUTDIR/windows-unpackaged"   # where builds before 2026-12-17 put it
  rm -rf "$u"; mkdir -p "$u/resources"
  cp "$rel/daal-desktop.exe" "$rel/WebView2Loader.dll" "$u/"
  cp "$SRC_TAURI/binaries/daal-deploy-x86_64-pc-windows-gnu.exe" "$u/daal-deploy.exe"
  cp "$SRC_TAURI"/stage/windows-x64/* "$u/resources/"
  RUN_EXTRA=(-v "$u:/out"); run_in offline verify-windows /out; RUN_EXTRA=()
  printf '%s\n' "NOT FOR HANDOUT. The raw, unsigned Windows app folder of build $COMMIT," \
    "for tests in the Windows VM only. Hand out Daal_${VERSION}_x64-setup-full.exe from" \
    "dist-release/desktop/$(basename "$OUTDIR")/windows/ instead." > "$u/NOT-FOR-HANDOUT.txt"
  write_meta "$u" windows-unpackaged-VM-ONLY
  say "staged for the VM tests only (not an installer, not for handing out): $u"
}

build_windows() {
  check_version_and_tree
  # The installer's sidebar image is what tools/gen-installer-images.py
  # draws from the app icon (host Pillow, like gen-desktop-icons.py). The
  # script says why on stderr: exit 1 stale, 2 no Pillow.
  python3 "$ROOT/tools/gen-installer-images.py" --check \
    || die "the sidebar image check failed (tools/gen-installer-images.py, above)"
  run_in offline ui
  run_in offline engine windows
  run_in offline deploy windows
  if [[ -f "$SRC_TAURI/stage/linux-x64/libdaalcore.so" ]]; then
    run_in offline compare-exports
  fi
  local rel="$SRC_TAURI/target-jammy/x86_64-pc-windows-gnu/release"
  local nsis="$rel/bundle/nsis" x64="$rel/nsis/x64"
  local out="$OUTDIR/windows"
  local small="Daal_${VERSION}_x64-setup.exe" full="Daal_${VERSION}_x64-setup-full.exe"
  rm -rf "$out"; mkdir -p "$out"
  # One bundler run, in embedBootstrapper mode: the installer.nsi both
  # installers are made from (in-container.sh nsis-installers: the upgrade
  # fix, and why the bundler's offlineInstaller mode cannot run offline).
  local cfg
  cfg="$(release_config windows '{"bundle":{"windows":{"webviewInstallMode":{"type":"embedBootstrapper","silent":true}}}}')"
  rm -rf "$nsis" "$x64"
  rm -f "$rel/daal-desktop.exe"   # so a failed run never leaves an old exe behind
  run_in offline verify-tools windows
  if ! run_in offline tauri x86_64-pc-windows-gnu - "$cfg"; then
    say "the Windows build or its NSIS bundling failed (offline). If the log above shows a"
    say "download, a bundler tool is missing from the cache: build-desktop.sh --fetch-windows-tools"
    rm -rf "$out"
    if [[ -f "$rel/daal-desktop.exe" && $compile_only -eq 0 ]]; then stage_unpackaged; fi
    exit 1
  fi
  # The bundler must not have fetched or changed a tool.
  run_in offline verify-tools windows
  local built; built="$(ls "$nsis"/*-setup.exe 2>/dev/null | head -n1)"
  [[ -n "$built" ]] || die "no installer in $nsis"
  # Both installers from its script: the upgrade fix in both, the
  # WebView2 offline installer in the full one.
  run_in offline nsis-installers
  cp "$x64/nsis-output-small.exe" "$out/$small"
  cp "$x64/nsis-output-full.exe" "$out/$full"
  cp "$x64/installer.nsi" "$out/.installer-bundler.nsi"
  cp "$x64/installer-small.nsi" "$out/.installer-small.nsi"
  cp "$x64/installer-full.nsi" "$out/.installer-full.nsi"
  RUN_EXTRA=(-v "$out:/out"); run_in offline verify-windows /out; RUN_EXTRA=()
  rm -f "$out"/.installer-*.nsi
  if [[ $compile_only -eq 1 ]]; then rm -rf "$out"; say "compile-only: built and checked, output deleted"; return; fi
  write_meta "$out" windows
  ls -l "$out" >&2
  stage_unpackaged
  say "UNSIGNED: $full, $small and Daal's own programs in them carry no Authenticode signature"
  say "  (no code-signing certificate yet, spec §5 item 10). Windows shows \"Unknown publisher\";"
  say "  SmartScreen needs \"More info\" -> \"Run anyway\". Hand out $full by default."
}

build_linux() {
  check_version_and_tree
  run_in offline ui
  run_in offline engine linux
  run_in offline cli
  run_in offline deploy linux
  local bdir="$SRC_TAURI/target-jammy/x86_64-unknown-linux-gnu/release/bundle"
  local out="$OUTDIR/linux"
  rm -rf "$out" "$bdir/deb" "$bdir/rpm" "$bdir/appimage"; mkdir -p "$out"
  local cfg; cfg="$(release_config linux "")"
  run_in offline verify-tools
  run_in offline tauri x86_64-unknown-linux-gnu deb,rpm,appimage "$cfg"
  # The AppImage bundler must not have fetched or changed a tool.
  run_in offline verify-tools
  # The engine, Cronet and daal back as built (linuxdeploy rewrote them),
  # relative icon links, packed again (M3.5).
  run_in offline appimage-repack
  cp "$bdir"/deb/*.deb "$bdir"/rpm/*.rpm "$bdir"/appimage/*.AppImage "$out/"
  RUN_EXTRA=(-v "$out:/out"); run_in offline verify-linux /out; RUN_EXTRA=()
  if [[ $compile_only -eq 1 ]]; then rm -rf "$out"; say "compile-only: built and checked, output deleted"; return; fi
  write_meta "$out" linux
  ls -l "$out" >&2
}

case "$mode" in
  --image)
    docker build -t "$IMAGE" -f "$ROOT/tools/release/desktop/Dockerfile.jammy" "$ROOT/tools/release/desktop"
    ;;
  --fetch)
    # Go modules: the host's cache, read-only; a missing module fails the
    # engine build with a hint, it is never fetched silently here.
    if [[ $update_pins -eq 1 ]]; then run_in net fetch --update-pins; else run_in net fetch; fi
    ;;
  --fetch-windows-tools)
    if [[ $update_pins -eq 1 ]]; then run_in net fetch-windows-tools --update-pins; else run_in net fetch-windows-tools; fi
    ;;
  --check-windows)
    run_in offline check-windows
    run_in offline go-vet-windows
    ;;
  --windows) build_windows ;;
  --linux) build_linux ;;
  --all) build_linux; build_windows ;;
esac
say "done ($mode)"
