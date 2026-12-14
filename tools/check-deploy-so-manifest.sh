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
# The same holds for the settings the download addresses are built
# from: PinnedRelayRelease, ReleaseRepo and SecondHost (when set). Go
# keeps each as a string in .rodata, so a helper built before a new
# release, a moved repository or a new second host lacks one of them,
# even when the pins are the same (a new host needs no new tag).
#
# A missing literal proves the .so predates the current artifacts.go.
# (The converse is not proven: a .so can carry extra literals from a
# manifest entry that was since deleted. Deletions are rare and this
# check is deliberately the cheap direction.)
#
# THE VERBS (PA-6)
# ---------------
# The pins say nothing about verbs. A helper built before a new verb was
# added, with the same pins, answers that verb with "unknown subcommand",
# and the person sees only that something failed (Try again cannot
# release a reserved address, say). Every verb of the dispatch switch in
# publisher/deploy/cli/cli.go (func Run) is a string literal in the
# binary, so each must appear in the .so. Like the pins this is the cheap
# direction: it proves a verb is missing, not that one works.
#
# Exit 0 and skip when no .so has been built — a source checkout that
# has never run the Android build is not broken. With DAAL_ANDROID_ABIS
# set (tools/release/build-apk.sh sets it), only those ABIs are checked
# and a missing helper in one of them fails.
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

# The settings the download addresses are built from (mirrorsFor). Each
# must be there exactly once; SecondHost may be empty, the others not.
SETTINGS=()
for name in PinnedRelayRelease ReleaseRepo SecondHost; do
    mapfile -t vals < <(sed -n "s/^const $name = \"\([^\"]*\)\"\$/\1/p" "$MANIFEST_SRC")
    if [ "${#vals[@]}" -ne 1 ]; then
        echo "[check-deploy-so-manifest] FATAL: const $name is not in $MANIFEST_SRC exactly once; fix the parse in this script" >&2
        exit 1
    fi
    if [ -z "${vals[0]}" ]; then
        if [ "$name" != SecondHost ]; then
            echo "[check-deploy-so-manifest] FATAL: const $name is empty in $MANIFEST_SRC" >&2
            exit 1
        fi
        continue
    fi
    SETTINGS+=("${vals[0]}")
done

# The verbs of the dispatch switch in Run(): one quoted name per case
# line, up to its default branch. Help aliases ("-h", "--help", "help")
# share a line and are left out.
VERB_SRC="publisher/deploy/cli/cli.go"
mapfile -t VERBS < <(
    awk '/^func Run\(/ { inrun = 1; next }
         inrun && /^[[:space:]]*default:/ { exit }
         inrun && /^[[:space:]]*case "[a-z0-9-]+":[[:space:]]*$/ {
             v = $0; sub(/^[[:space:]]*case "/, "", v); sub(/":.*$/, "", v); print v
         }' "$VERB_SRC" 2>/dev/null | sort -u
)
# Fewer than this means the parse broke (the switch was moved or
# reshaped), and the check would pass with nothing to compare.
if [ "${#VERBS[@]}" -lt 20 ] || ! printf '%s\n' "${VERBS[@]}" | grep -qx 'sign-freshness'; then
    echo "[check-deploy-so-manifest] FATAL: could not read the verb list out of $VERB_SRC (found ${#VERBS[@]}); fix the parse in this script" >&2
    exit 1
fi

# Wave 2 markers. The wizard reads `tag_tried` on a failed note write to
# know whether the note may have been written, and passes --keep-fip-id
# to standby add and remove while an old address is kept. A helper built
# before wave 2 has every verb above but neither of these, so every
# standby add or remove would fail and every note failure would read as
# "may have been written". Each must still be in the Go source, so a
# rename here cannot leave the check passing on nothing.
# Wave 3 markers: --hello-name on bind-and-sign, its refusal code, and
# the relay record's site_name. A helper built before wave 3 lacks all
# three and would fail every signing with the site-name switch.
# Server-visibility markers (specs/server-visibility-v1.md): the
# --with-servers flag of account-audit and its servers_listed field,
# and the daal-uses label a rebuilt relay's server carries. A helper
# built before them still answers account-audit, but with no server
# list (the app then shows no prices and offers no delete), and it
# neither writes daal-uses nor refuses to delete a server another relay
# took over. The new verb account-delete-server is checked with the
# verbs above.
# Server-visibility review markers: account-delete-server may delete a
# relay's SECOND server only while the record's own server is still on
# the account ("which is no longer on the account" is the audit's word
# for the other case), and its sweep never gives back an address this
# device holds ("refused: this device still holds"). A helper with the
# verb but built before these refuses every "Second server for <relay>"
# delete as claimed, or would delete a relay's only server, with the
# same verbs and the same markers above.
# Recycled-address marker (2026-12-14 phone walk): the server list's
# ipv4_kept field, from the helper whose claim by address ignores an
# IPv4 the hosting company handed on from a deleted server. The app no
# longer refuses that server itself and leaves the address to the
# helper; an older helper still claims it by address, so a plain server
# at a relay's old address would read as that relay's and never delete.
# Server-visibility walk markers (2026-12-14): decommission's
# server_already_gone (an older helper reports a server removed in the
# console as "deleted"), and reprovision's note when the old server's
# firewall could not go with it (an older helper leaves every rebuilt
# relay's daal-relay-<old id> firewall on the account).
MARKERS=(tag_tried keep-fip-id hello-name E_HELLO_NAME_INVALID site_name with-servers servers_listed daal-uses
    "your record for %s names server %s, which is no longer on the account"
    "refused: this device still holds this address"
    ipv4_kept
    server_already_gone
    "reprovision: could not delete the old server's firewall")
for m in "${MARKERS[@]}"; do
    if ! grep -rqF --include='*.go' --exclude='*_test.go' -- "\"$m" publisher/deploy/cli publisher/deploy/freshness publisher/deploy/provider publisher/deploy/providers; then
        echo "[check-deploy-so-manifest] FATAL: marker $m is no longer in publisher/deploy; fix MARKERS in this script" >&2
        exit 1
    fi
done

# Only the jniLibs copies are the build INPUT that ships. The Gradle
# intermediates under app/build/ are derived and get regenerated.
ABIS="$(printf '%s' "${DAAL_ANDROID_ABIS:-}" | tr ',' ' ' | xargs)"
if [ -n "$ABIS" ]; then
    SOS=()
    for abi in $ABIS; do
        if [ -f "$JNILIBS/$abi/libdaal_deploy.so" ]; then
            SOS+=("$JNILIBS/$abi/libdaal_deploy.so")
        else
            echo "[check-deploy-so-manifest] FAIL: $abi: no libdaal_deploy.so under $JNILIBS/$abi, and an APK for $abi is being built. Build it with tools/build-deploy-android.sh" >&2
            exit 1
        fi
    done
else
    mapfile -t SOS < <(find "$JNILIBS" -name libdaal_deploy.so -type f 2>/dev/null | sort)
fi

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
    for m in "${MARKERS[@]}"; do
        if ! grep -a -F -q -- "$m" "$so"; then
            echo "[check-deploy-so-manifest] FAIL: $so has no $m (an older helper). Rebuild it with tools/build-deploy-android.sh"
            missing=$((missing + 1))
        fi
    done
    for pin in "${PINS[@]}"; do
        if ! grep -a -F -q "$pin" "$so"; then
            echo "[check-deploy-so-manifest] FAIL: $so is missing pin $pin"
            missing=$((missing + 1))
        fi
    done
    for v in "${SETTINGS[@]}"; do
        if ! grep -a -F -q -- "$v" "$so"; then
            echo "[check-deploy-so-manifest] FAIL: $so is missing the release setting $v (built before the pin, repository or second host moved)"
            missing=$((missing + 1))
        fi
    done
    for verb in "${VERBS[@]}"; do
        if ! grep -a -F -q "$verb" "$so"; then
            echo "[check-deploy-so-manifest] FAIL: $so has no verb $verb (built before it was added)"
            missing=$((missing + 1))
        fi
    done
    if [ "$missing" -ne 0 ]; then
        echo "[check-deploy-so-manifest]   -> $so is STALE ($missing problem(s): pins, release settings, verbs or markers absent)"
        violations=$((violations + 1))
    else
        echo "[check-deploy-so-manifest] OK: $so carries all ${#PINS[@]} pins, the ${#SETTINGS[@]} release settings, all ${#VERBS[@]} verbs and the ${#MARKERS[@]} markers"
    fi
done

if [ "$violations" -ne 0 ]; then
    cat >&2 <<'MSG'

ERROR: a shipped libdaal_deploy.so is stale. Either it does not match
publisher/deploy/cloudinit/artifacts.go (its pins, release tag,
repository or second host), and an APK built from this tree would
provision relays from a stale artefact manifest, or it lacks a verb
of publisher/deploy/cli/cli.go (sign-freshness, say), and the app would
get "unknown subcommand" where it expects an answer.

Fix: ANDROID_NDK_HOME=... bash tools/build-deploy-android.sh
MSG
    exit 1
fi

echo "[check-deploy-so-manifest] OK"
