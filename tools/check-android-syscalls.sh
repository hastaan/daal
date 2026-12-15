#!/usr/bin/env bash
# tools/check-android-syscalls.sh — fail when the Android engine can make a
# system call Android's seccomp filter kills the app for.
#
# Android kills an app (SIGSYS, no error, no Go panic) on a system call
# bionic itself never makes, such as the old path calls (open, stat,
# lstat, access) and, on 32-bit ARM, the 16-bit geteuid. modernc libc made
# those raw and pressing Connect closed the app on 32-bit phones; see
# third_party/modernc-libc/DAAL-PATCH.md and tools/android-syscalls/main.go.
#
# Checks every package linked into libdaalcore.so for android/arm,
# android/arm64 and android/amd64, with the release tags and the
# field-test tags of tools/build-engine-android.sh. No build, a few seconds,
# offline outside CI. Reviewed exceptions, each with its reason:
# tools/android-syscalls/allow.txt.
#
#   tools/check-android-syscalls.sh            check
#   tools/check-android-syscalls.sh -report    also list the reviewed ones

set -euo pipefail
cd "$(dirname "$0")/.."

# The tag sets, read from the build script so the two cannot drift: the
# four engines it can build (naive or not, release or field test).
BUILD=tools/build-engine-android.sh
base="$(sed -n 's/^TAGS="\([a-z_,]*\)"$/\1/p' "$BUILD")"
naive="$(sed -n 's/^  TAGS="\$TAGS,\(with_naive[a-z_,]*\)"$/\1/p' "$BUILD")"
release="$(sed -n 's/^  TAGS="\$TAGS,\(nofieldtest\)"$/\1/p' "$BUILD")"
if [ -z "$base" ] || [ -z "$naive" ] || [ "$release" != nofieldtest ] || [[ "$base" != cshared,* ]]; then
  echo "[check-android-syscalls] FATAL: could not read the engine tags from $BUILD" >&2
  echo "  (base='$base' naive='$naive' release='$release'); refusing to check nothing" >&2
  exit 1
fi
tagsets="$base,$naive,$release;$base,$naive;$base,$release;$base"

# Offline on a developer machine: the modules are the ones the engine build
# already fetched, and a missing one is an error, not a download. CI (where
# CI is set) may fetch the Android-only modules on a cold cache.
if [ -z "${CI:-}" ]; then
  export GOPROXY=off
fi
GOFLAGS=-mod=readonly go run tools/android-syscalls/main.go -tags "$tagsets" "$@"
