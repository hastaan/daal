#!/usr/bin/env bash
# tools/build-engine-desktop.sh — builds the DESKTOP engine: the real
# in-process sing-box data plane, run in proxy mode (no TUN, no admin
# rights; specs/desktop-proxy-mode-v1.md §1), plus the libcronet the
# naive family loads beside it.
#
#   tools/build-engine-desktop.sh <OUT_DIR>
#
# Env:
#   DAAL_NAIVE        1 (default) build with the naive/Cronet outbound and
#                     stage libcronet beside the engine; 0 leave both out.
#   DAAL_FIELD_TEST   1 builds the FIELD-TEST engine (test mode compiled in,
#                     specs/field-test-v1.md §9). Anything else: the release
#                     engine, tag `nofieldtest`. The sentinel is checked
#                     after the link, both ways.
#   DAAL_ENGINE_BUDGET_MB  unpacked budget for engine + Cronet (default 60);
#                     over it the build FAILS (a finding, not a silent change).
#
# Outputs, in OUT_DIR:
#   libdaalcore.so                     the engine (c-shared)       linux/amd64
#   libcronet.so, libcronet.so.stamp   unless DAAL_NAIVE=0
#   libdaalcore.dll                    the engine (c-shared)       windows/amd64
#   libcronet.dll, libcronet.dll.stamp unless DAAL_NAIVE=0
#
# Targets: the Go environment's GOOS/GOARCH (set GOOS=windows GOARCH=amd64
# for the Windows DLL). linux/amd64 builds with the host C compiler.
# windows/amd64 (specs/desktop-packaging-v1.md M4.1) builds with mingw-w64
# in the WIN32 thread model, x86_64-w64-mingw32-gcc-win32 (CC overrides
# it): the posix model would make the DLL need libwinpthread-1.dll, which
# family PCs do not have. The DLL may import only KERNEL32.dll and
# msvcrt.dll; anything else fails the build. Any other target is refused
# rather than half-built.
#
# ---------------------------------------------------------------------
# TAGS. Android's list (tools/build-engine-android.sh) plus ONE:
# `daal_proxy`, which registers sing-box's `mixed` inbound, the loopback
# proxy (core/desync proxy_inbound_on.go). It is a tag because it costs
# the Android arm64 engine 218 KB, measured 2026-12-16, and Android never
# runs proxy mode. Nothing else Android-only is a tag: androidlog, the
# soname branch of the Cronet loader, NDK flags, 16 KB pages and packed
# relocs are chosen by GOOS=android or that script's linker flags.
#
# CRONET. The desktop uses the prebuilt libcronet.so that ships inside the
# Go module github.com/sagernet/cronet-go/lib/<goos>_<goarch>, at exactly
# the version core/go.mod resolves, AS SHIPPED (go.sum pins its bytes).
# Android relinks its own from the module's .a (16 KB pages, API level);
# the desktop needs neither. The pair check then compares the version the
# engine binary was compiled against (its Go build info) with the stamp,
# and the stamp's sha256 with the file and the module cache's copy
# (tools/cronet/check-libcronet-stamp.sh --desktop-pair). The engine
# loads it from beside itself (core/engine cronetLibraryArg + selfdir).
#
# NO NETWORK. `go list -m` runs with GOPROXY=off and -mod=readonly: a
# missing module is a hard error naming `go mod download`, and this script
# can never rewrite core/go.mod or go.sum.
# ---------------------------------------------------------------------
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:?usage: tools/build-engine-desktop.sh <OUT_DIR>}"
: "${DAAL_NAIVE:=1}"
: "${DAAL_ENGINE_BUDGET_MB:=60}"
mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"

GOOS_T="$(cd "$ROOT/core" && go env GOOS)"
GOARCH_T="$(cd "$ROOT/core" && go env GOARCH)"
case "$GOOS_T/$GOARCH_T" in
  linux/amd64) LIB=libdaalcore.so; CRONET=libcronet.so ;;
  windows/amd64)
    LIB=libdaalcore.dll; CRONET=libcronet.dll
    export CC="${CC:-x86_64-w64-mingw32-gcc-win32}"
    command -v "$CC" >/dev/null 2>&1 || {
      echo "FATAL: windows/amd64 needs the mingw-w64 C compiler '$CC' (win32 threads)." >&2
      echo "       It is in the build container (tools/release/desktop/Dockerfile.jammy)." >&2
      exit 1
    } ;;
  *) echo "FATAL: no desktop engine target for $GOOS_T/$GOARCH_T (linux/amd64, windows/amd64)" >&2; exit 1 ;;
esac

# The tag list: tools/build-engine-android.sh's, plus daal_proxy.
TAGS="cshared,singbox,daal_proxy,with_gvisor,with_quic,with_wireguard,with_utls"
if [ "$DAAL_NAIVE" != "0" ]; then
  TAGS="$TAGS,with_naive_outbound,with_purego"
fi
FT_SENTINEL="daal-fieldtest-compiled-v1"
if [ "${DAAL_FIELD_TEST:-}" = "1" ]; then
  FIELD_TEST=1
  echo "==> FIELD-TEST engine (DAAL_FIELD_TEST=1): test mode is compiled in. Never ship it as the release." >&2
else
  FIELD_TEST=0
  TAGS="$TAGS,nofieldtest"
fi

echo "==> desktop engine $GOOS_T/$GOARCH_T, tags: $TAGS"
(
  cd "$ROOT/core"
  # -trimpath: without it the library holds the build machine's home
  # folder (and so the login of whoever built it).
  CGO_ENABLED=1 go build -buildmode=c-shared -tags "$TAGS" -trimpath -buildvcs=false \
    -ldflags "-s -w" -o "$OUT/$LIB" ./cmd/libdaalcore
)
# go build writes a C header beside the library; nothing uses it.
rm -f "$OUT/libdaalcore.h"

# Field-test sentinel: present only when asked for.
if grep -aqF "$FT_SENTINEL" "$OUT/$LIB"; then
  if [ "$FIELD_TEST" != "1" ]; then
    rm -f "$OUT/$LIB"
    echo "FATAL: the release engine carries the field-test sentinel (tags were '$TAGS')." >&2
    exit 1
  fi
elif [ "$FIELD_TEST" = "1" ]; then
  rm -f "$OUT/$LIB"
  echo "FATAL: DAAL_FIELD_TEST=1 asked for a field-test engine, and the sentinel is absent." >&2
  exit 1
fi

# The proxy-mode export must be there (it is untagged: every build has it).
case "$LIB" in
  *.so)
    if command -v nm >/dev/null 2>&1; then
      if ! nm -D --defined-only "$OUT/$LIB" | grep ' T engine_set_proxy_mode$' >/dev/null; then
        echo "FATAL: $OUT/$LIB does not export engine_set_proxy_mode." >&2
        exit 1
      fi
    fi ;;
  *.dll)
    PE_OBJDUMP="${PE_OBJDUMP:-x86_64-w64-mingw32-objdump}"
    if ! command -v "$PE_OBJDUMP" >/dev/null 2>&1; then
      rm -f "$OUT/$LIB"
      echo "FATAL: $PE_OBJDUMP is missing; the DLL's exports and imports cannot be checked." >&2
      exit 1
    fi
    pe="$("$PE_OBJDUMP" -p "$OUT/$LIB")"
    # A here-string, not a pipe: grep -q stops reading at the first match
    # and, under pipefail, the writer's SIGPIPE would read as "missing".
    if ! grep -qw engine_set_proxy_mode <<<"$pe"; then
      rm -f "$OUT/$LIB"
      echo "FATAL: $OUT/$LIB does not export engine_set_proxy_mode." >&2
      exit 1
    fi
    # Imports: KERNEL32.dll and msvcrt.dll only. Anything else (most of
    # all libwinpthread-1.dll from a posix-thread mingw, or libgcc_s) is a
    # DLL family PCs do not have, and LoadLibrary would fail there.
    bad="$(printf '%s\n' "$pe" | awk '/DLL Name:/ {print $3}' | grep -viE '^(KERNEL32|msvcrt)\.dll$' || true)"
    if [ -n "$bad" ]; then
      rm -f "$OUT/$LIB"
      echo "FATAL: $LIB imports DLLs beyond KERNEL32.dll and msvcrt.dll:" >&2
      printf '    %s\n' $bad >&2
      exit 1
    fi
    echo "==> $LIB imports: $(printf '%s\n' "$pe" | awk '/DLL Name:/ {print $3}' | sort -u | tr '\n' ' ')" ;;
esac

engine_bytes="$(wc -c < "$OUT/$LIB" | tr -d ' ')"
cronet_bytes=0
if [ "$DAAL_NAIVE" != "0" ]; then
  mod="github.com/sagernet/cronet-go/lib/${GOOS_T}_${GOARCH_T}"
  dir="$(cd "$ROOT/core" && GOFLAGS="${GOFLAGS:-} -mod=readonly" GOPROXY=off go list -m -f '{{.Dir}}' "$mod" 2>/dev/null || true)"
  ver="$(cd "$ROOT/core" && GOFLAGS="${GOFLAGS:-} -mod=readonly" GOPROXY=off go list -m -f '{{.Version}}' "$mod" 2>/dev/null || true)"
  if [ -z "$dir" ] || [ -z "$ver" ] || [ ! -f "$dir/$CRONET" ]; then
    echo "FATAL: $mod ($CRONET) is not in the Go module cache." >&2
    echo "       Run 'go mod download' once in core/ (needs the network), then re-run." >&2
    echo "       Or build without naive: DAAL_NAIVE=0 $0 $OUT" >&2
    exit 1
  fi
  install -m 0755 "$dir/$CRONET" "$OUT/.$CRONET.$$"
  mv -f "$OUT/.$CRONET.$$" "$OUT/$CRONET"
  {
    echo "module=$mod"
    echo "version=$ver"
    echo "so_sha256=$(sha256sum "$OUT/$CRONET" | awk '{print $1}')"
    echo "source=gomodcache"
  } > "$OUT/$CRONET.stamp"
  "$ROOT/tools/cronet/check-libcronet-stamp.sh" --desktop-pair "$OUT/$LIB" "$OUT/$CRONET" "${GOOS_T}_${GOARCH_T}"
  cronet_bytes="$(wc -c < "$OUT/$CRONET" | tr -d ' ')"
else
  rm -f "$OUT/$CRONET" "$OUT/$CRONET.stamp"
fi

total=$((engine_bytes + cronet_bytes))
mb() { awk -v b="$1" 'BEGIN { printf "%.1f MB", b / 1048576 }'; }
echo "==> $LIB: $(mb "$engine_bytes") ($engine_bytes bytes)"
if [ "$DAAL_NAIVE" != "0" ]; then
  echo "==> $CRONET: $(mb "$cronet_bytes") ($cronet_bytes bytes), $(sed -n 's/^version=//p' "$OUT/$CRONET.stamp")"
fi
echo "==> unpacked total: $(mb "$total") (budget ${DAAL_ENGINE_BUDGET_MB} MB)"
if [ "$total" -gt $((DAAL_ENGINE_BUDGET_MB * 1048576)) ]; then
  echo "FATAL: engine + Cronet are over the ${DAAL_ENGINE_BUDGET_MB} MB budget (specs/desktop-proxy-mode-v1.md §1.3)." >&2
  exit 1
fi
echo "==> done: $OUT"
