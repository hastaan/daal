#!/usr/bin/env bash
# tools/check-deploy-so-manifest.sh — catch a STALE libdaal_deploy.so.
#
# THE FAILURE THIS EXISTS TO CATCH
# --------------------------------
# `libdaal_deploy.so` is cmd/daal-deploy cross-compiled for Android's
# jniLibs directory. It is built ONLY by tools/build-deploy-android.sh —
# `tauri android build` does not rebuild it, it just packages whatever
# .so is already sitting in gen/android/.../jniLibs/, and gen/android is
# gitignored. So editing publisher/deploy/cloudinit/artifacts.go (new
# relay release, new pin, new mirror) and then running `tauri android
# build` produces an APK that provisions relays from the PREVIOUS
# manifest, silently. That mismatch has already cost a full debugging
# cycle.
#
# HOW IT CHECKS
# -------------
# The manifest is Go source compiled INTO the binary, so every pinned
# Sha256 / SigHex literal in artifacts.go must appear verbatim in the
# .so's string data. `-ldflags "-s -w"` strips symbols and DWARF, not
# .rodata, so this holds for release builds too — and it is arch-neutral,
# which matters because the host cannot execute an Android arm64 binary.
#
# A missing literal proves the .so predates the current artifacts.go.
# (The converse is not proven: a .so can carry extra literals from a
# manifest entry that was since deleted. Deletions are rare and this
# check is deliberately the cheap direction.)
#
# Exit 0 and skip when no .so has been built — a source checkout that
# has never run the Android build is not broken.
#
# THE REST OF THE SET
# -------------------
# libdaal_deploy.so is packaged from the same jniLibs directory as the
# engine and libcronet.so, by the same `tauri android build` that
# rebuilds none of them. Whether THOSE are consistent — the engine and
# libcronet.so from the same cronet-go, everything linked for 16 KB
# pages, this binary included — is tools/check-android-so-manifest.sh.
# It runs from here as well as from check-engine-so-manifest.sh so that
# neither gate can pass alone over a mismatched set. It also holds the
# marker check for this binary (no sign-freshness verb means a helper
# from before wave 1), beside the engine's marker, so the logic lives
# in one place.

set -euo pipefail

cd "$(dirname "$0")/.."

bash tools/check-android-so-manifest.sh

MANIFEST_SRC="publisher/deploy/cloudinit/artifacts.go"
JNILIBS="${OUT_DIR:-client-shell/tauri/src-tauri/gen/android/app/src/main/jniLibs}"

if [ ! -f "$MANIFEST_SRC" ]; then
    echo "[check-deploy-so-manifest] FATAL: $MANIFEST_SRC missing" >&2
    exit 1
fi

# Every 64-hex Sha256 and 128-hex SigHex literal in the manifest source.
mapfile -t PINS < <(
    grep -oE '(Sha256|SigHex): *"[0-9a-f]+"' "$MANIFEST_SRC" \
        | grep -oE '"[0-9a-f]+"' | tr -d '"' | sort -u
)

if [ "${#PINS[@]}" -eq 0 ]; then
    echo "[check-deploy-so-manifest] FATAL: no pins parsed out of $MANIFEST_SRC" >&2
    exit 1
fi

# Only the jniLibs copies are the build INPUT that ships. The Gradle
# intermediates under app/build/ are derived and get regenerated.
mapfile -t SOS < <(find "$JNILIBS" -name libdaal_deploy.so -type f 2>/dev/null | sort)

if [ "${#SOS[@]}" -eq 0 ]; then
    echo "[check-deploy-so-manifest] no libdaal_deploy.so under $JNILIBS — skipping"
    echo "[check-deploy-so-manifest] (build it with tools/build-deploy-android.sh)"
    exit 0
fi

violations=0
for so in "${SOS[@]}"; do
    missing=0
    # The sign-freshness marker again, for every helper found. The shared
    # script above checks it only beside an engine, and skips everything
    # when no engine is staged.
    if [ "$(grep -a -c 'sign-freshness' "$so" || true)" -lt 1 ]; then
        echo "[check-deploy-so-manifest] FAIL: $so has no sign-freshness verb (built before wave 1). Rebuild it with tools/build-deploy-android.sh"
        missing=$((missing + 1))
    fi
    for pin in "${PINS[@]}"; do
        if ! grep -a -F -q "$pin" "$so"; then
            echo "[check-deploy-so-manifest] FAIL: $so is missing pin $pin"
            missing=$((missing + 1))
        fi
    done
    if [ "$missing" -ne 0 ]; then
        echo "[check-deploy-so-manifest]   -> $so is STALE ($missing problem(s): pins absent or no sign-freshness verb)"
        violations=$((violations + 1))
    else
        echo "[check-deploy-so-manifest] OK: $so carries all ${#PINS[@]} pins"
    fi
done

if [ "$violations" -ne 0 ]; then
    cat >&2 <<'MSG'

ERROR: a shipped libdaal_deploy.so is stale. Either it does not match
publisher/deploy/cloudinit/artifacts.go, and an APK built from this tree
would provision relays from a stale artefact manifest, or it has no
sign-freshness verb, and a relay with no update mirror cannot sign its
note.

Fix: ANDROID_NDK_HOME=... bash tools/build-deploy-android.sh
MSG
    exit 1
fi

echo "[check-deploy-so-manifest] OK"
