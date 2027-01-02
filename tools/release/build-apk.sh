#!/usr/bin/env bash
# tools/release/build-apk.sh — make the Android APKs that are handed over,
# and refuse to make a wrong one.
#
# WHY IT EXISTS
#
# The APK used to be made by hand from runbook steps 11-15, and
# `npm run android:build` alone does three wrong things without a word:
# it rebuilds none of the native libraries (so a new app can carry an old
# engine or a helper with old pins; that has shipped once), it makes one
# universal file of about 110 MB with an x86 folder that cannot start,
# and with no key store it signed with the Android debug key and still
# said "release". An APK signed with the wrong key cannot be installed
# over the publisher's Daal; the only way past that is to uninstall, and
# that destroys the relay records and the keys that manage every relay.
#
# WHAT IT DOES, in order (a red step stops it)
#
#   1. Asks for the key store: path and password from the environment, or
#      a prompt at the terminal. They are never written into the project
#      folder: Gradle reads them from the environment of the build step
#      only (tools/patch-android-signing.sh). Refuses the Android debug
#      key. For a release, refuses any key store whose certificate is not
#      the device signing key's (DAAL_APK_EXPECT_CERT_SHA256).
#   2. Checks the version (VERSION and tauri.conf.json agree; no "-dev"
#      in a release) and that the tree has no uncommitted change, so the
#      commit id shown in Settings names the build.
#   3. Always rebuilds both Android libraries, engine and publisher helper
#      (tools/build-engine-android.sh, tools/build-deploy-android.sh), for
#      the ABIs the APKs ship.
#   4. Runs tools/check-engine-so-manifest.sh, check-deploy-so-manifest.sh
#      and check-android-so-manifest.sh.
#   5. Applies the four patch scripts to gen/android and builds one APK per
#      processor: arm64 (most phones) and arm32 (older phones). No x86.
#      rustc runs through a small wrapper that rewrites the home and
#      project folder names in the app library.
#   6. Puts back the tracked desktop icons that `tauri icon` rewrites
#      (icon.icns and the five beside it), and stops the Gradle and Kotlin
#      daemons. Both also happen when a step fails.
#   7. Checks each APK: apksigner verifies it, with exactly one signer whose
#      certificate is the key store's; the merged manifest inside it has
#      Android backup off and no "share text" target; it ships only its
#      own ABI, with the engine and the helper that were just built; no
#      library holds this machine's home or project folder name.
#   8. Moves the checked copies to dist-release/apk/ with plain names and
#      prints each file's size and SHA-256 (also written to SHA256SUMS
#      there). Gradle's own APKs of the run are deleted at the end, in
#      every mode and on every failure.
#
# Every heavy step (each library build, the app build) goes through
# tools/heavy.sh, one at a time on this machine. Only one run of this
# script builds at a time (a lock in .git); a second one stops.
#
# MODES
#
#   (none)          the release build described above
#   --compile-only  proves the Android build compiles: rebuilds the arm64
#                   libraries, compiles the Rust and Kotlin and packages
#                   one arm64 APK, signed with the key store given (a
#                   throwaway one is fine), checks it, then DELETES it. The
#                   packaging step costs little next to the compile, and
#                   stopping before it would need Gradle tasks that only
#                   work when the Tauri CLI starts them. A dirty tree is
#                   allowed. Agents run this one, alone under the lock.
#   --dry-run       every check that needs no compile: tools, key store
#                   (the debug key is refused; any other key passes, with
#                   a note when it is not the device key), version, the
#                   patch scripts applied to scratch copies (backup off, no
#                   share-text target, no debug-key fallback), and the
#                   three library checks on what is staged now. An
#                   uncommitted change is a note here, not a failure.
#                   Builds nothing and changes nothing.
#   --self-test     the script's own refusal tests, on fixtures in a
#                   scratch folder. Needs keytool; builds nothing.
#   --out DIR       where the release APKs go (default dist-release/apk,
#                   git-ignored)
#
# ENVIRONMENT
#
#   DAAL_ANDROID_KEYSTORE            key store path (else asked)
#   DAAL_ANDROID_KEYSTORE_PASSWORD   its password (else asked, not shown)
#   DAAL_ANDROID_KEY_ALIAS           key alias (default: daal)
#   DAAL_ANDROID_KEY_PASSWORD        the key's own password, if it has one
#                                    (default: the store password)
#   DAAL_APK_EXPECT_CERT_SHA256      certificate a release must be signed
#                                    with (default: the device signing key,
#                                    docs/release-runbook.md step 13)
#   DAAL_ALLOW_CANDIDATE_WORDS=1     allow a release while the check-word
#                                    lists are still candidates (line 1 of
#                                    bundle/go/publisher/wordlists/STATUS);
#                                    the files are then named "test" and
#                                    are not for a family (decision 5)
#   DAAL_APK_ALLOW_DIRTY=1           allow a release from a tree with
#                                    uncommitted changes (the commit id then
#                                    ends in -dirty)
#   DAAL_FIELD_TEST=1                a FIELD-TEST build (specs/field-test-v1.md
#                                    §9): the engine has test mode compiled in,
#                                    the Settings line and the file names end
#                                    in "-ft", and every engine in the APK must
#                                    carry the field-test sentinel. Without it
#                                    (the default) the engine is built with
#                                    `nofieldtest` and an APK whose engine
#                                    carries the sentinel is refused. Read
#                                    once, before the environment is cleaned;
#                                    nothing else turns it on. For test phones
#                                    only, never for a family.
#   DAAL_HEAVY_WAIT                  seconds to wait for the heavy lock per
#                                    step (default 3600)
#   DAAL_GOOGLE_DESKTOP_CLIENT_ID, DAAL_GOOGLE_DESKTOP_CLIENT_SECRET
#                                    passed through untouched if set; sign
#                                    in with Google is hidden without them
#
#   Build environment. Defaults, used only when unset, are where this
#   project's build machine keeps them; each is checked before use:
#     ANDROID_HOME      $HOME/Android/sdk
#     JAVA_HOME         $HOME/Android/jdk21
#     ANDROID_NDK_HOME  $HOME/Android/android-ndk-r27
#     NDK_HOME          $ANDROID_NDK_HOME
#   CARGO_BUILD_JOBS, GOMAXPROCS, GOFLAGS (-p) and GRADLE_OPTS
#   (org.gradle.workers.max) get gentle defaults from tools/heavy.sh.
#
# The build exports DAAL_BUILD_COMMIT (short commit id, "-dirty" when the
# tree has changes, "-test" on a test build from candidate check-word
# lists, "-ft" on a field-test build) for the Settings version line.
#
# Exit status: 0 good; 1 a check or step failed; 2 usage; 75 the heavy
# lock stayed busy and nothing more ran.

set -euo pipefail
export LC_ALL=C
# The library scripts and the checks read OUT_DIR, and the patch scripts
# read MANIFEST, APP_GRADLE and FILE_PATHS, from the environment. One of
# them left set in the caller's shell would build or check files
# somewhere else while the APK packages the old ones. This script sets
# them per command where it needs them. The scripts it runs also read
# APP_DIR, MAIN_ACTIVITY, DAAL_KEYSTORE, PROGUARD_KEEP, DAAL_NAIVE,
# CRONET_LIB_DIR, ANDROID_API_LEVEL and DAAL_ENGINE_RES_DIR: DAAL_NAIVE=0
# left in a shell built an engine without the naive route and every
# check passed (APK-ENV-LEAK). None of them is an option of this script.
#
# DAAL_FIELD_TEST is read here, before it goes: a field-test engine is
# asked for in so many words, by this script's caller, and then passed
# to the engine step explicitly. Left in the environment it would reach
# every step (specs/field-test-v1.md §9).
# field_test_wanted <value of DAAL_FIELD_TEST>: 1 only for exactly "1".
field_test_wanted() { if [ "${1:-}" = "1" ]; then echo 1; else echo 0; fi; }
FIELD_TEST="$(field_test_wanted "${DAAL_FIELD_TEST:-}")"
unset OUT_DIR MANIFEST APP_GRADLE FILE_PATHS APP_DIR MAIN_ACTIVITY DAAL_KEYSTORE PROGUARD_KEEP DAAL_NAIVE CRONET_LIB_DIR ANDROID_API_LEVEL DAAL_ENGINE_RES_DIR DAAL_FIELD_TEST

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SELF="$ROOT/tools/release/build-apk.sh"
TAURI_DIR="$ROOT/client-shell/tauri"
GEN="$TAURI_DIR/src-tauri/gen/android"
JNILIBS="$GEN/app/src/main/jniLibs"
HEAVY="$ROOT/tools/heavy.sh"
ICONS_DIR="$TAURI_DIR/src-tauri/icons"
# The tracked desktop icons `tauri icon` rewrites (tools/patch-android-icons.sh).
TRACKED_ICONS=(32x32.png 128x128.png 128x128@2x.png icon.icns icon.ico icon.png)

# The device signing key's certificate (docs/release-runbook.md step 13).
# A certificate digest is public; it is not a secret.
DEVICE_CERT_SHA256="6026ec39c12cedc3112c9693b6cd2e6ba9c502fcb3716ee43261890977bb4796"
# The start of the debug key's digest on the build machine (runbook step 13).
DEBUG_CERT_PREFIX="c1024abe"

TAG="[build-apk]"
# One scratch folder per run, removed on exit whatever happens.
SCRATCH=""
make_scratch() { SCRATCH="$(mktemp -d "${TMPDIR:-/tmp}/daal-build-apk.XXXXXX")"; }
say()  { printf '%s %s\n' "$TAG" "$*"; }
warn() { printf '%s WARN: %s\n' "$TAG" "$*" >&2; }
die()  { printf '%s STOP: %s\n' "$TAG" "$*" >&2; exit 1; }

usage() { sed -n '2,/^set -euo/{/^#/p}' "$SELF" | sed 's/^# \{0,1\}//'; }

# ---- targets -------------------------------------------------------------

target_abi() {
  case "$1" in
    aarch64) echo arm64-v8a ;;
    armv7)   echo armeabi-v7a ;;
    *) die "unknown target $1" ;;
  esac
}
# The Gradle flavor Tauri's RustPlugin names for a target.
target_flavor() {
  case "$1" in
    aarch64) echo arm64 ;;
    armv7)   echo arm ;;
    *) die "unknown target $1" ;;
  esac
}
# The word in the file name a person sees.
target_label() {
  case "$1" in
    aarch64) echo arm64 ;;
    armv7)   echo arm32 ;;
    *) die "unknown target $1" ;;
  esac
}

# ---- build environment ---------------------------------------------------

setup_env() {
  : "${ANDROID_HOME:=$HOME/Android/sdk}"
  : "${JAVA_HOME:=$HOME/Android/jdk21}"
  : "${ANDROID_NDK_HOME:=$HOME/Android/android-ndk-r27}"
  : "${NDK_HOME:=$ANDROID_NDK_HOME}"
  export ANDROID_HOME JAVA_HOME ANDROID_NDK_HOME NDK_HOME
  export PATH="$JAVA_HOME/bin:$PATH"
}

BUILD_TOOLS=""
find_build_tools() {
  local d best=""
  for d in "$ANDROID_HOME"/build-tools/*/; do
    d="${d%/}"
    [ -x "$d/apksigner" ] && [ -x "$d/aapt2" ] || continue
    if [ -z "$best" ] || [ "$(printf '%s\n%s\n' "$(basename "$best")" "$(basename "$d")" | sort -V | tail -1)" = "$(basename "$d")" ]; then
      best="$d"
    fi
  done
  BUILD_TOOLS="$best"
  [ -n "$BUILD_TOOLS" ]
}

check_tools() {
  local missing=() t
  [ -d "$ANDROID_HOME" ] || missing+=("ANDROID_HOME ($ANDROID_HOME)")
  [ -x "$JAVA_HOME/bin/java" ] || missing+=("JAVA_HOME ($JAVA_HOME)")
  [ -x "$JAVA_HOME/bin/keytool" ] || missing+=("keytool in $JAVA_HOME/bin")
  [ -d "$ANDROID_NDK_HOME/toolchains/llvm/prebuilt" ] || missing+=("ANDROID_NDK_HOME ($ANDROID_NDK_HOME)")
  find_build_tools || missing+=("apksigner and aapt2 under $ANDROID_HOME/build-tools")
  for t in python3 sha256sum unzip go cargo npx node git; do
    command -v "$t" >/dev/null 2>&1 || missing+=("$t")
  done
  if command -v rustup >/dev/null 2>&1; then
    local installed tg
    installed="$(rustup target list --installed 2>/dev/null || true)"
    for tg in "$@"; do
      printf '%s\n' "$installed" | grep -qx "$tg" || missing+=("rust target $tg (rustup target add $tg)")
    done
  fi
  if [ "${#missing[@]}" -ne 0 ]; then
    local m
    for m in "${missing[@]}"; do printf '%s missing: %s\n' "$TAG" "$m" >&2; done
    return 1
  fi
  say "tools: build-tools $(basename "$BUILD_TOOLS"), NDK $(basename "$ANDROID_NDK_HOME"), $("$JAVA_HOME/bin/java" -version 2>&1 | head -1)"
}

rust_triple() {
  case "$1" in
    aarch64) echo aarch64-linux-android ;;
    armv7)   echo armv7-linux-androideabi ;;
  esac
}

# ---- the key store -------------------------------------------------------
#
# The password is kept in an unexported shell variable. It is exported
# only inside the subshells that need it (keytool through -storepass:env,
# and the app build), so the library builds and the checks never see it,
# and it is never on a command line.

KS_PATH=""
KS_ALIAS=""
KS_PASS=""
KS_KEYPASS=""
KS_CERT_SHA256=""

have_tty() { { : </dev/tty; } 2>/dev/null; }

read_keystore_inputs() {
  KS_PATH="${DAAL_ANDROID_KEYSTORE:-}"
  KS_ALIAS="${DAAL_ANDROID_KEY_ALIAS:-daal}"
  KS_PASS="${DAAL_ANDROID_KEYSTORE_PASSWORD:-}"
  KS_KEYPASS="${DAAL_ANDROID_KEY_PASSWORD:-}"
  # Out of the environment from here on; see above.
  unset DAAL_ANDROID_KEYSTORE_PASSWORD DAAL_ANDROID_KEY_PASSWORD
  if [ -z "$KS_PATH" ]; then
    if have_tty; then
      printf 'Key store file (the .jks the phone app is signed with): ' >/dev/tty
      IFS= read -r KS_PATH </dev/tty
    fi
  fi
  # The shell does not expand a ~ typed at the prompt; the key store
  # lives under the home folder, so this is the first thing typed.
  case "$KS_PATH" in
    "~/"*) KS_PATH="$HOME/${KS_PATH#\~/}" ;;
  esac
  [ -n "$KS_PATH" ] || die "no key store path. Set DAAL_ANDROID_KEYSTORE or run this at a terminal. This script never signs with the debug key."
  if [ -z "$KS_PASS" ]; then
    if have_tty; then
      printf 'Key store password (not shown): ' >/dev/tty
      IFS= read -rs KS_PASS </dev/tty
      printf '\n' >/dev/tty
    fi
  fi
  [ -n "$KS_PASS" ] || die "no key store password. Set DAAL_ANDROID_KEYSTORE_PASSWORD or run this at a terminal."
  [ -n "$KS_KEYPASS" ] || KS_KEYPASS="$KS_PASS"
}

keytool_q() { # keytool with the store password from the environment, English output
  ( export DAAL_KS_PASS="$KS_PASS"
    "$JAVA_HOME/bin/keytool" -J-Duser.language=en -J-Duser.country=US \
      -keystore "$KS_PATH" -storepass:env DAAL_KS_PASS "$@" )
}

# check_keystore <mode>: refuse the debug key; in a release, refuse any key
# that is not the expected one. Sets KS_CERT_SHA256.
check_keystore() {
  local mode="$1" abs base listing owner
  [ -f "$KS_PATH" ] || die "key store not found: $KS_PATH"
  [ -r "$KS_PATH" ] || die "key store not readable: $KS_PATH"
  abs="$(cd "$(dirname "$KS_PATH")" && pwd -P)/$(basename "$KS_PATH")"
  KS_PATH="$abs"
  base="$(basename "$KS_PATH")"
  case "$base" in
    debug.keystore|debug.jks) die "this is the Android debug key store ($KS_PATH). Refused: a phone with Daal installed will not take an update signed with it." ;;
  esac
  local root_p
  root_p="$(cd "$ROOT" && pwd -P)"
  case "$KS_PATH" in
    "$ROOT"/*|"$root_p"/*) die "this key store is inside the project folder ($KS_PATH). No key material is kept in the tree; move it out (for example to ~/daal-release-keys) and give that path." ;;
  esac
  case "$KS_PATH" in
    "$HOME"/.android/*) die "this key store is in ~/.android, where the debug key lives ($KS_PATH). Refused." ;;
  esac
  [ "$KS_ALIAS" != "androiddebugkey" ] || die "the alias is androiddebugkey, the Android debug key. Refused."
  if ! listing="$(keytool_q -list -v -alias "$KS_ALIAS" 2>&1)"; then
    die "keytool cannot open alias '$KS_ALIAS' in $KS_PATH (wrong password, wrong alias, or not a key store)"
  fi
  owner="$(printf '%s\n' "$listing" | sed -n 's/^Owner: //p' | head -1)"
  case "$owner" in
    *"CN=Android Debug"*) die "the certificate is the Android debug certificate ($owner). Refused." ;;
  esac
  KS_CERT_SHA256="$(keytool_q -exportcert -alias "$KS_ALIAS" 2>/dev/null | sha256sum | awk '{print $1}')"
  [ "${#KS_CERT_SHA256}" -eq 64 ] && [ "$KS_CERT_SHA256" != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" ] \
    || die "could not read the certificate of '$KS_ALIAS' in $KS_PATH"
  case "$KS_CERT_SHA256" in
    "$DEBUG_CERT_PREFIX"*) die "the certificate digest starts $DEBUG_CERT_PREFIX, the debug key of this build machine. Refused." ;;
  esac
  if [ "$mode" = release ]; then
    local want="${DAAL_APK_EXPECT_CERT_SHA256:-$DEVICE_CERT_SHA256}"
    want="$(printf '%s' "$want" | tr 'A-F' 'a-f' | tr -d ': ')"
    if [ "$KS_CERT_SHA256" != "$want" ]; then
      die "this key store's certificate is $KS_CERT_SHA256, not the device signing key $want. A phone with Daal installed would refuse the update, and the only way past that is an uninstall that destroys the relay keys. Use the device signing key store, or set DAAL_APK_EXPECT_CERT_SHA256 if the key really changed."
    fi
    say "key store: $base, alias $KS_ALIAS, the device signing key"
  elif [ "$mode" = dry-run ]; then
    local want="${DAAL_APK_EXPECT_CERT_SHA256:-$DEVICE_CERT_SHA256}"
    want="$(printf '%s' "$want" | tr 'A-F' 'a-f' | tr -d ': ')"
    if [ "$KS_CERT_SHA256" = "$want" ]; then
      say "key store: $base, alias $KS_ALIAS, the device signing key"
    else
      say "key store: $base, alias $KS_ALIAS, certificate $KS_CERT_SHA256"
      say "   NOTE: this is not the device signing key. A release build with it would be refused; --compile-only accepts it."
    fi
  else
    say "key store: $base, alias $KS_ALIAS, certificate $KS_CERT_SHA256 (not checked against the device key in this mode)"
  fi
}

# ---- version and tree ----------------------------------------------------

APP_VERSION=""
BUILD_COMMIT=""

check_version_and_tree() {
  local mode="$1" conf_version dirty
  APP_VERSION="$(tr -d ' \n\r\t' < "$ROOT/VERSION")"
  conf_version="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "$TAURI_DIR/src-tauri/tauri.conf.json")"
  [ "$APP_VERSION" = "$conf_version" ] \
    || die "VERSION says $APP_VERSION but client-shell/tauri/src-tauri/tauri.conf.json says $conf_version. The phone takes its version from the second; make them the same."
  if [ "$mode" = release ] || [ "$mode" = dry-run ]; then
    printf '%s' "$APP_VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' \
      || die "VERSION is $APP_VERSION; a build that is handed over has a plain version like 0.3.0"
  fi
  BUILD_COMMIT="$(git -C "$ROOT" rev-parse --short=7 HEAD)"
  # Not `| head -1`: under pipefail a long listing makes git die of
  # SIGPIPE and the script stop with no line (APK-SMALL).
  dirty="$(git -C "$ROOT" status --porcelain 2>/dev/null)" || dirty=""
  if [ -n "$dirty" ]; then
    BUILD_COMMIT="$BUILD_COMMIT-dirty"
    if [ "$mode" = release ] && [ "${DAAL_APK_ALLOW_DIRTY:-0}" != 1 ]; then
      die "the tree has uncommitted changes, so the commit id in Settings would not name this build. Commit first, or set DAAL_APK_ALLOW_DIRTY=1."
    fi
    if [ "$mode" = dry-run ]; then
      say "   NOTE: the tree has uncommitted changes; a release build would stop here until they are committed."
    fi
  fi
  export DAAL_BUILD_COMMIT="$BUILD_COMMIT"
  say "version $APP_VERSION, commit $BUILD_COMMIT"
}

# The check-word lists (decision 5). Line 1 of the STATUS file beside them
# is "candidate" until the owner approves the lists; a family build waits
# for that, because every family phone shows words from these lists and
# they cannot change after it is installed. The Go copy and the Rust copy
# must say the same. A test build from candidate lists needs
# DAAL_ALLOW_CANDIDATE_WORDS=1 and gets "test" in its file names.
WORDS_STATUS_GO="$ROOT/bundle/go/publisher/wordlists/STATUS"
WORDS_STATUS_RS="$TAURI_DIR/bundle-rs/wordlists/STATUS"
WORDS_TEST=0
check_wordlists() {
  local mode="$1" go rs
  [ -f "$WORDS_STATUS_GO" ] || die "no check-word STATUS file at ${WORDS_STATUS_GO#"$ROOT"/}"
  [ -f "$WORDS_STATUS_RS" ] || die "no check-word STATUS file at ${WORDS_STATUS_RS#"$ROOT"/}"
  go="$(head -n1 "$WORDS_STATUS_GO")"
  rs="$(head -n1 "$WORDS_STATUS_RS")"
  [ "$go" = "$rs" ] \
    || die "the two check-word STATUS files differ (bundle/go/publisher/wordlists and bundle-rs/wordlists); copy the Go one over the other"
  case "$go" in
    candidate)
      # The copies must match whatever the STATUS line says: a test build
      # from drifted copies shows the publisher other words than the
      # family (APK-CANDIDATE-CMP).
      check_list_copies "$(dirname "$WORDS_STATUS_GO")" "$(dirname "$WORDS_STATUS_RS")"
      if [ "$mode" = release ]; then
        [ "${DAAL_ALLOW_CANDIDATE_WORDS:-0}" = 1 ] \
          || die "the check-word lists are candidates, not approved by the owner (decision 5). No family build until line 1 of bundle/go/publisher/wordlists/STATUS says approved. For a test build only, set DAAL_ALLOW_CANDIDATE_WORDS=1."
        WORDS_TEST=1
        say "Check words: candidate lists. Not for a family."
      else
        say "   NOTE: the check-word lists are candidates; a release would stop here until the owner approves them."
      fi ;;
    "approved "*)
      check_approved_lists "$go" "$(dirname "$WORDS_STATUS_GO")" "$(dirname "$WORDS_STATUS_RS")"
      say "check words: $go" ;;
    *) die "line 1 of the check-word STATUS file is neither candidate nor an approved line: $go" ;;
  esac
}

# check_approved_lists <status line> <Go list folder> <Rust list folder>:
# an approval names the lists by their SHA-256, and those must be the
# lists in the tree now, with the Rust copies equal to the Go ones. A
# word changed after the owner approved, a hash pasted wrong, or a Rust
# copy that drifted would otherwise build a family APK with lists nobody
# approved, or a publisher phone (Rust) that shows other words than the
# family's (Go).
check_approved_lists() {
  local line="$1" godir="$2" rsdir="$3" lang want got
  printf '%s' "$line" | grep -Eq '^approved [0-9]{4}-[0-9]{2}-[0-9]{2} en=[0-9a-f]{64} fa=[0-9a-f]{64}$' \
    || die "the approved line in the check-word STATUS file is not in the form 'approved YYYY-MM-DD en=<sha256> fa=<sha256>': $line"
  check_list_copies "$godir" "$rsdir"
  for lang in en fa; do
    want="$(printf '%s' "$line" | sed -n "s/.* $lang=\([0-9a-f]*\).*/\1/p")"
    got="$(sha256sum < "$godir/$lang-2048.txt" | awk '{print $1}')"
    [ "$want" = "$got" ] \
      || die "the check-word list $lang-2048.txt is not the one the owner approved (STATUS says $lang=$want, the file is $got). Nothing for a family until the owner approves the lists as they are."
  done
}

# check_list_copies <Go list folder> <Rust list folder>: both lists are
# there, and the Rust copies are the Go ones byte for byte.
check_list_copies() {
  local godir="$1" rsdir="$2" lang
  for lang in en fa; do
    [ -f "$godir/$lang-2048.txt" ] || die "no check-word list $lang-2048.txt beside the Go STATUS file"
    [ -f "$rsdir/$lang-2048.txt" ] || die "no check-word list $lang-2048.txt beside the Rust STATUS file"
    cmp -s "$godir/$lang-2048.txt" "$rsdir/$lang-2048.txt" \
      || die "the Rust copy of $lang-2048.txt (bundle-rs/wordlists) differs from the Go one; the publisher's phone would show other check words than the family's. Copy the Go one over it."
  done
}

check_gen() {
  [ -f "$GEN/app/build.gradle.kts" ] && [ -f "$GEN/app/src/main/AndroidManifest.xml" ] \
    || die "$GEN is missing or incomplete. Make it once with: (cd client-shell/tauri && npx tauri android init)"
  if [ -e "$GEN/keystore.properties" ]; then
    die "$GEN/keystore.properties exists. It keeps a key store password inside the project folder. Move it out (or delete it); this script asks for the key store instead."
  fi
  # A key store left in the generated Android folder is key material in
  # the project folder. The release refuses it anyway (check_keystore),
  # but the person should know it is there and delete it.
  local f found=()
  while IFS= read -r f; do found+=("$f"); done < <(
    find "$GEN" -path "$GEN/app/build" -prune -o -type f \( -name '*.jks' -o -name '*.keystore' -o -name '*.p12' \) -print 2>/dev/null | sort)
  if [ "${#found[@]}" -ne 0 ]; then
    warn "key store files are lying in the project folder. No key material belongs in the tree; delete them (or move them out) when you are sure:"
    for f in "${found[@]}"; do
      printf '%s WARN:   %s\n' "$TAG" "${f#"$ROOT"/}" >&2
    done
  fi
}

# ---- manifest checks -----------------------------------------------------

# check_manifest <file> <kind: xml|aapt2> [<expected versionName>] [stay-on]
# Android backup is off (allowBackup false, both rule files named), and no
# intent filter puts Daal in the menu for sharing text. With stay-on (the
# merged manifest of a finished APK only: the parts come from the
# plugin's manifest, F17 plan B), the tunnel can come back without the
# app's screen: RECEIVE_BOOT_COMPLETED, a StayOnReceiver for
# BOOT_COMPLETED and MY_PACKAGE_REPLACED, and the StayOnJob watchdog
# guarded by BIND_JOB_SERVICE (any other app could start it otherwise). kind xml reads a
# manifest file (the patched source, or Gradle's merged one); aapt2 reads
# the output of `aapt2 dump xmltree --file AndroidManifest.xml <apk>`,
# which is the merged manifest exactly as it ships.
check_manifest() {
  python3 - "$@" <<'PY'
import re, sys
path, kind = sys.argv[1], sys.argv[2]
want_version = sys.argv[3] if len(sys.argv) > 3 else ''
want_stay_on = len(sys.argv) > 4 and sys.argv[4] == 'stay-on'
ANDROID = 'http://schemas.android.com/apk/res/android'

class El:
    def __init__(self, name):
        self.name, self.attrs, self.kids = name, {}, []

def parse_aapt2(text):
    root = El('#root')
    stack = [(-1, root)]
    attr_re = re.compile(r'^A: (?:(\S+?):)?([A-Za-z_]+)(?:\(0x[0-9a-f]+\))?=(.*)$')
    for raw in text.splitlines():
        stripped = raw.lstrip(' ')
        depth = len(raw) - len(stripped)
        if stripped.startswith('E: '):
            name = stripped[3:].split(' ')[0]
            while stack[-1][0] >= depth:
                stack.pop()
            el = El(name)
            stack[-1][1].kids.append(el)
            stack.append((depth, el))
        elif stripped.startswith('A: '):
            m = attr_re.match(stripped)
            if not m:
                continue
            val = m.group(3)
            if val.startswith('"'):
                val = val[1:val.index('"', 1)]
            stack[-1][1].attrs[m.group(2)] = val
    return root

def parse_xml(text):
    import xml.etree.ElementTree as ET
    def conv(e):
        el = El(e.tag)
        for k, v in e.attrib.items():
            el.attrs[k.split('}')[-1]] = v
        el.kids = [conv(c) for c in e]
        return el
    root = El('#root')
    root.kids = [conv(ET.fromstring(text))]
    return root

def walk(el):
    yield el
    for k in el.kids:
        yield from walk(k)

text = open(path, encoding='utf-8', errors='replace').read()
try:
    root = parse_aapt2(text) if kind == 'aapt2' else parse_xml(text)
except Exception as e:
    print('cannot read the manifest %s: %s' % (path, e))
    sys.exit(1)

problems = []
apps = [e for e in walk(root) if e.name == 'application']
if len(apps) != 1:
    problems.append('expected one <application>, found %d' % len(apps))
else:
    a = apps[0].attrs
    if a.get('allowBackup') not in ('false', '0x0', '0'):
        problems.append('Android backup is ON: allowBackup is %s (must be false)'
                        % (a['allowBackup'] if 'allowBackup' in a else 'not set, and Android defaults to on'))
    if not a.get('fullBackupContent'):
        problems.append('no fullBackupContent rules: Android 11 and older may back up the app files')
    if not a.get('dataExtractionRules'):
        problems.append('no dataExtractionRules: Android 12 and later copy the app files to a new phone in a phone-to-phone transfer')

for f in (e for e in walk(root) if e.name == 'intent-filter'):
    actions = [k.attrs.get('name', '') for k in f.kids if k.name == 'action']
    mimes = [k.attrs.get('mimeType', '') for k in f.kids if k.name == 'data']
    if any(a in ('android.intent.action.SEND', 'android.intent.action.SEND_MULTIPLE') for a in actions):
        for m in mimes:
            if m.startswith('text/') or m == '*/*':
                problems.append('a SEND filter for %s puts Daal in every share menu for text (UX-15)' % m)

if want_stay_on:
    BOOT = 'android.intent.action.BOOT_COMPLETED'
    REPLACED = 'android.intent.action.MY_PACKAGE_REPLACED'
    perms = {e.attrs.get('name', '') for e in walk(root) if e.name == 'uses-permission'}
    if 'android.permission.RECEIVE_BOOT_COMPLETED' not in perms:
        problems.append('no RECEIVE_BOOT_COMPLETED permission: the tunnel cannot come back after a restart (F17)')
    recv = [e for e in walk(root) if e.name == 'receiver' and e.attrs.get('name', '').endswith('.StayOnReceiver')]
    if not recv:
        problems.append('no StayOnReceiver: nothing brings the tunnel back after a restart or an update (F17)')
    else:
        acts = {k.attrs.get('name', '') for r in recv for k in walk(r) if k.name == 'action'}
        for a in (BOOT, REPLACED):
            if a not in acts:
                problems.append('StayOnReceiver does not listen for %s (F17)' % a)
    jobs = [e for e in walk(root) if e.name == 'service' and e.attrs.get('name', '').endswith('.StayOnJob')]
    if not jobs:
        problems.append('no StayOnJob: no watchdog restarts the tunnel after a kill (F17)')
    for j in jobs:
        if j.attrs.get('permission') != 'android.permission.BIND_JOB_SERVICE':
            problems.append('StayOnJob is not guarded by BIND_JOB_SERVICE: any app could start it')

if want_version:
    mans = [e for e in walk(root) if e.name == 'manifest']
    got = mans[0].attrs.get('versionName') if mans else None
    if got != want_version:
        problems.append('versionName is %s, VERSION says %s' % (got, want_version))

for p in problems:
    print(p)
sys.exit(1 if problems else 0)
PY
}

# ---- signature check -----------------------------------------------------

# check_signer_output <apksigner verify --print-certs -v output file> <expected sha256>
check_signer_output() {
  python3 - "$1" "$2" "$DEBUG_CERT_PREFIX" <<'PY'
import re, sys
text = open(sys.argv[1], encoding='utf-8', errors='replace').read()
want, debug_prefix = sys.argv[2].lower(), sys.argv[3]
problems = []
if not re.search(r'^Verifies\s*$', text, re.M):
    problems.append('apksigner does not say "Verifies"')
m = re.search(r'^Number of signers: (\d+)', text, re.M)
if not m or m.group(1) != '1':
    problems.append('expected exactly one signer, apksigner says %s' % (m.group(1) if m else 'nothing'))
digests = re.findall(r'^Signer #\d+ certificate SHA-256 digest: ([0-9a-f]+)', text, re.M)
dns = re.findall(r'^Signer #\d+ certificate DN: (.*)$', text, re.M)
if len(digests) != 1:
    problems.append('expected one signer certificate digest, found %d' % len(digests))
for d in digests:
    if d.startswith(debug_prefix):
        problems.append('signed with the debug key of this build machine (%s...)' % debug_prefix)
    elif d != want:
        problems.append('signed with certificate %s, expected %s' % (d, want))
for dn in dns:
    if 'CN=Android Debug' in dn:
        problems.append('signed with the Android debug certificate (%s)' % dn)
if not re.search(r'^Verified using v[23](?:\.\d)? scheme.*: true', text, re.M):
    problems.append('no v2 or v3 signature: Android 7 and later expect one')
for p in problems:
    print(p)
sys.exit(1 if problems else 0)
PY
}

# ---- one APK -------------------------------------------------------------

# The check-word lists every engine embeds (bundle/go/publisher/checkwords.go).
WORDLIST_FILES=("$ROOT/bundle/go/publisher/wordlists/en-2048.txt" "$ROOT/bundle/go/publisher/wordlists/fa-2048.txt")

# engine_has_words <engine> <list>: the engine holds the whole list as
# one run, the same test as check 2d of tools/check-android-so-manifest.sh.
# go:embed stores the file whole, so the whole file is the needle: a
# revised list (one word struck, one added) keeps almost every run of a
# few neighbours, so a part of the list cannot tell the two apart. An
# engine built before the lists changed shows the family other words than
# the publisher's phone. grep reads line by line, so newlines become 0x01,
# a byte in neither list. -c, not -q: with pipefail, grep -q stopping
# early fails the pipe.
engine_has_words() {
  local needle
  [ -f "$2" ] && [ "$(wc -l < "$2")" -ge 1003 ] || die "check-word list $2 is missing or short"
  needle="$(tr '\n' '\001' < "$2")"
  needle="${needle%$'\001'}"
  [ "$(tr '\n' '\001' < "$1" | grep -a -F -c -- "$needle" || true)" -ge 1 ]
}

# ---- builder paths in the app library ------------------------------------
#
# rustc writes the full path of every source file into the library it
# builds (panic messages, debug info): the home folder, so the login of
# the person who built the APK, and the project folder. --remap-path-prefix
# rewrites them. It cannot go in CARGO_TARGET_<triple>_RUSTFLAGS: the
# Tauri CLI sets that variable itself for each Android target and drops
# any value from outside. A config file cannot read $HOME. So the flags go
# in through RUSTC_WRAPPER, a small script cargo runs instead of rustc.
# Cargo does not rebuild when the wrapper changes, so a build folder from
# before is deleted once (the stamp below records that it was).

RUST_TARGET_DIR="${CARGO_TARGET_DIR:-$TAURI_DIR/src-tauri/target}"
REMAP_STAMP=".daal-path-remap-v1"

target_triple() {
  case "$1" in
    aarch64) echo aarch64-linux-android ;;
    armv7)   echo armv7-linux-androideabi ;;
    *) die "unknown target $1" ;;
  esac
}

# write_rustc_remap <file>: the wrapper. It reads the folders from
# DAAL_REMAP_HOME, DAAL_REMAP_CARGO and DAAL_REMAP_ROOT. When two prefixes
# match, rustc takes the last one, so the project folder goes last (it is
# usually inside the home folder). A wrapper already set by the caller
# (DAAL_REMAP_NEXT, from RUSTC_WRAPPER) still runs.
write_rustc_remap() {
  cat >"$1" <<'EOF'
#!/bin/sh
# Cargo runs: <this file> <rustc> <arguments>
case " $* " in
  *" --crate-name "*)
    set -- "$@" "--remap-path-prefix=$DAAL_REMAP_HOME=/home/builder" \
      "--remap-path-prefix=$DAAL_REMAP_CARGO=/cargo" \
      "--remap-path-prefix=$DAAL_REMAP_ROOT=/daal" ;;
esac
if [ -n "${DAAL_REMAP_NEXT:-}" ]; then exec "$DAAL_REMAP_NEXT" "$@"; fi
exec "$@"
EOF
  chmod 755 "$1"
}

# fresh_rust_build_dirs <target dir> <triple...>: delete a release build
# folder made without the wrapper, once, and mark it.
fresh_rust_build_dirs() {
  local tdir="$1" triple dir; shift
  for triple in "$@"; do
    dir="$tdir/$triple/release"
    if [ -d "$dir" ] && [ ! -f "$dir/$REMAP_STAMP" ]; then
      say "the Rust build for $triple is from before the path rewriting; it is built again from the start (this once)"
      rm -rf "$dir"
    fi
    mkdir -p "$dir"
    : >"$dir/$REMAP_STAMP"
  done
}

# lib_names_builder <file>: true when the file holds this machine's home
# folder, cargo folder or project folder.
lib_names_builder() {
  local p
  for p in "${HOME:-}" "${CARGO_HOME:-}" "$ROOT"; do
    [ -n "$p" ] && [ "$p" != / ] || continue
    if grep -a -q -F -- "${p%/}/" "$1"; then return 0; fi
  done
  return 1
}

# The string a field-test engine carries (core/fieldtest.Sentinel).
FT_SENTINEL="daal-fieldtest-compiled-v1"

# check_field_test_sentinel <apk> <field test: 1|0> — every libdaalcore.so
# in the APK carries the field-test sentinel (a field-test build), or none
# does (every other build). Prints why on failure. specs/field-test-v1.md §9.
check_field_test_sentinel() {
  local apk="$1" want="$2" tmp entries e n=0 bad=""
  tmp="$(mktemp -d "${SCRATCH:-${TMPDIR:-/tmp}}/ft.XXXXXX")"
  entries="$(unzip -Z1 "$apk" 2>/dev/null | grep -E '(^|/)libdaalcore\.so$' || true)"
  if [ -z "$entries" ]; then
    echo "no libdaalcore.so in $(basename "$apk")"
    rm -rf "$tmp"; return 1
  fi
  while IFS= read -r e; do
    n=$((n + 1))
    unzip -p "$apk" "$e" >"$tmp/lib.so" 2>/dev/null || { echo "cannot read $e"; rm -rf "$tmp"; return 1; }
    if grep -aqF "$FT_SENTINEL" "$tmp/lib.so"; then
      [ "$want" = 1 ] || bad="$bad $e"
    else
      [ "$want" != 1 ] || bad="$bad $e"
    fi
  done <<<"$entries"
  rm -rf "$tmp"
  if [ -n "$bad" ]; then
    if [ "$want" = 1 ]; then
      echo "a field-test build, but these engines lack the field-test sentinel:$bad"
    else
      echo "not a field-test build, but these engines carry the field-test sentinel (test mode compiled in):$bad"
    fi
    return 1
  fi
  echo "$n engine(s) checked: field test $( [ "$want" = 1 ] && echo compiled in || echo absent)"
}

# check_locales <file of `aapt2 dump configurations` output> — the resource
# table holds no language but the app's two, English and Persian
# (tools/patch-android-signing.sh, DAAL_LOCALE_FILTER; 360 KB of every
# APK otherwise). Prints the extra languages on failure. A language is
# always the first qualifier: two letters (de), three (fil, ast), or b+.
# The one three-letter non-language qualifier there is `car` (UI mode).
check_locales() {
  local extra
  extra="$(awk -F- '{print $1}' "$1" | grep -E '^([a-z]{2,3}|b\+.*)$' | grep -vx 'car' \
    | grep -vE '^(en|fa|b\+(en|fa)(\+.*)?)$' | sort -u | xargs || true)"
  if [ -n "$extra" ]; then
    echo "the resource table holds languages the app does not speak: $extra"
    return 1
  fi
}

# apk_file_name <version> <commit> <words test: 1|0> <field test: 1|0> <label>
apk_file_name() {
  local name="daal-$1-$2"
  [ "$3" = 1 ] && name="$name-test"
  [ "$4" = 1 ] && name="$name-ft"
  printf '%s-%s.apk\n' "$name" "$5"
}

# check_apk <apk> <abi> <expected cert sha256>
check_apk() {
  local apk="$1" abi="$2" want="$3" tmp out abis lib staged packaged
  tmp="$SCRATCH/apk-$abi"
  rm -rf "$tmp"; mkdir -p "$tmp"
  if ! "$BUILD_TOOLS/apksigner" verify --print-certs -v "$apk" >"$tmp/signer.txt" 2>&1; then
    sed 's/^/    /' "$tmp/signer.txt" | head -20 >&2
    die "apksigner does not verify $apk"
  fi
  if ! out="$(check_signer_output "$tmp/signer.txt" "$want")"; then
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    die "wrong signature on $(basename "$apk"). Do not install it."
  fi
  "$BUILD_TOOLS/aapt2" dump xmltree --file AndroidManifest.xml "$apk" >"$tmp/manifest.txt" \
    || die "aapt2 cannot read the manifest of $apk"
  if ! out="$(check_manifest "$tmp/manifest.txt" aapt2 "$APP_VERSION" stay-on)"; then
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    die "the merged manifest in $(basename "$apk") is wrong (above)"
  fi
  "$BUILD_TOOLS/aapt2" dump configurations "$apk" >"$tmp/configs.txt" \
    || die "aapt2 cannot read the resource table of $apk"
  if ! out="$(check_locales "$tmp/configs.txt")"; then
    die "$(basename "$apk"): $out. tools/patch-android-signing.sh (DAAL_LOCALE_FILTER) should keep them out."
  fi
  abis="$(unzip -Z1 "$apk" 'lib/*' 2>/dev/null | awk -F/ 'NF >= 3 {print $2}' | sort -u | xargs)"
  [ "$abis" = "$abi" ] || die "$(basename "$apk") ships native libraries for '$abis', expected only $abi"
  for lib in libdaalcore.so libdaal_deploy.so libdaal_desktop_tauri_lib.so; do
    unzip -Z1 "$apk" "lib/$abi/$lib" >/dev/null 2>&1 || die "$(basename "$apk") has no lib/$abi/$lib"
  done
  if [ -f "$JNILIBS/$abi/libcronet.so" ]; then
    unzip -Z1 "$apk" "lib/$abi/libcronet.so" >/dev/null 2>&1 || die "$(basename "$apk") has no lib/$abi/libcronet.so, but the engine beside it was built with the naive outbound"
  fi
  # The libraries that went in are the ones just built: the same markers
  # the library checks use, read from the packaged copies.
  unzip -p "$apk" "lib/$abi/libdaalcore.so" >"$tmp/libdaalcore.so"
  unzip -p "$apk" "lib/$abi/libdaal_deploy.so" >"$tmp/libdaal_deploy.so"
  [ "$(grep -a -c 'pointer layer is retired' "$tmp/libdaalcore.so" || true)" -ge 1 ] \
    || die "the engine inside $(basename "$apk") is from before wave 1 (it still makes the pointer lookups)"
  [ "$(grep -a -c 'sign-freshness' "$tmp/libdaal_deploy.so" || true)" -ge 1 ] \
    || die "the publisher helper inside $(basename "$apk") has no sign-freshness verb"
  local wl
  for wl in "${WORDLIST_FILES[@]}"; do
    engine_has_words "$tmp/libdaalcore.so" "$wl" \
      || die "the engine inside $(basename "$apk") does not hold the current check-word list $(basename "$wl"); it would show other check words than the publisher's phone"
  done
  for lib in libdaalcore.so libdaal_deploy.so; do
    staged="$(sha256sum < "$JNILIBS/$abi/$lib" | awk '{print $1}')"
    packaged="$(sha256sum < "$tmp/$lib" | awk '{print $1}')"
    if [ "$staged" = "$packaged" ]; then
      say "  $abi/$lib: the copy just built"
    else
      say "  $abi/$lib: differs from the staged file byte for byte (the build strips libraries); its markers are current"
    fi
  done
  # No library may hold the build machine's home folder or project
  # folder: that names the person who built the APK, in a file handed to
  # families inside. The Go libraries are built with -trimpath; the app
  # library gets its paths rewritten by the rustc wrapper (write_rustc_remap).
  unzip -p "$apk" "lib/$abi/libdaal_desktop_tauri_lib.so" >"$tmp/libdaal_desktop_tauri_lib.so"
  for lib in libdaalcore.so libdaal_deploy.so; do
    if lib_names_builder "$tmp/$lib"; then die "$abi/$lib inside $(basename "$apk") holds this machine's home or project folder path; it names the person who built it. tools/build-engine-android.sh and tools/build-deploy-android.sh must build with -trimpath."; fi
  done
  if lib_names_builder "$tmp/libdaal_desktop_tauri_lib.so"; then
    # The next run starts the Rust build over, so no old unrewritten
    # object file is reused.
    rm -f "$RUST_TARGET_DIR"/*/release/"$REMAP_STAMP"
    die "$abi/libdaal_desktop_tauri_lib.so inside $(basename "$apk") holds this machine's home or project folder path; it names the person who built it. The path rewriting did not take. The next run builds the Rust part from the start."
  fi
  # Tauri copies bundle.resources (the desktop engine for Linux, about
  # 12 MB packed, and a README) into the assets; no phone can use them
  # (tools/patch-android-signing.sh keeps them out).
  # Field test (specs/field-test-v1.md §9): the engines say what was asked.
  if ! out="$(check_field_test_sentinel "$apk" "$FIELD_TEST")"; then
    die "$(basename "$apk"): $out"
  fi
  say "  $(basename "$apk"): $out"
  if [ -n "$(unzip -Z1 "$apk" 'assets/resources/*' 2>/dev/null | head -1)" ]; then
    die "$(basename "$apk") carries the desktop files under assets/resources/ ($(unzip -Z1 "$apk" 'assets/resources/*' 2>/dev/null | xargs)): dead weight on a slow line. tools/patch-android-signing.sh should keep them out."
  fi
  say "  $(basename "$apk"): signature, manifest and libraries checked"
}

# ---- daemons and icons ---------------------------------------------------

stop_gradle_daemons() {
  # A Gradle daemon left behind once got this machine killed for running
  # out of memory. Stop them all, then the Kotlin compile daemon.
  if pgrep -u "$(id -u)" -f 'org.gradle.launcher.daemon.bootstrap.GradleDaemon' >/dev/null 2>&1; then
    if [ -x "$GEN/gradlew" ]; then
      (cd "$GEN" && timeout 120 ./gradlew --stop >/dev/null 2>&1) || true
    fi
    pkill -u "$(id -u)" -f 'org.gradle.launcher.daemon.bootstrap.GradleDaemon' 2>/dev/null || true
  fi
  pkill -u "$(id -u)" -f 'org.jetbrains.kotlin.daemon.KotlinCompileDaemon' 2>/dev/null || true
  say "Gradle and Kotlin daemons stopped"
}

ICON_BACKUP=""
backup_icons() {
  ICON_BACKUP="$SCRATCH/icons"
  mkdir -p "$ICON_BACKUP"
  local f
  for f in "${TRACKED_ICONS[@]}"; do
    [ -f "$ICONS_DIR/$f" ] && cp -p "$ICONS_DIR/$f" "$ICON_BACKUP/$f"
  done
  return 0
}
restore_icons() {
  [ -n "$ICON_BACKUP" ] && [ -d "$ICON_BACKUP" ] || return 0
  local f restored=()
  for f in "${TRACKED_ICONS[@]}"; do
    [ -f "$ICON_BACKUP/$f" ] || continue
    if ! cmp -s "$ICON_BACKUP/$f" "$ICONS_DIR/$f" 2>/dev/null; then
      cp -p "$ICON_BACKUP/$f" "$ICONS_DIR/$f"
      restored+=("$f")
    fi
  done
  ICON_BACKUP=""
  if [ "${#restored[@]}" -ne 0 ]; then
    say "put back the desktop icons the build rewrote: ${restored[*]}"
  fi
}

# ---- heavy steps ---------------------------------------------------------

heavy() {
  local rc=0
  # 8>&-: the build lock (take_build_lock) stays with this script; a
  # daemon started by a build step must not keep it after the run ends.
  "$HEAVY" --wait-max "${DAAL_HEAVY_WAIT:-3600}" "$@" 8>&- || rc=$?
  if [ "$rc" -eq 75 ]; then
    printf '%s STOP: the heavy lock stayed busy; nothing more ran (%s)\n' "$TAG" "$*" >&2
    exit 75
  fi
  return "$rc"
}

# The ABIs any APK of this script ships. No x86: an x86 folder cannot
# start the app (C1, MP-42).
SHIPPED_ABIS="arm64-v8a armeabi-v7a"

# set_aside_unshipped_abis <jnilibs dir>: move every ABI folder this script
# never ships (x86, x86_64: emulator leftovers) out of jniLibs, to
# jniLibs-not-shipped beside gen/android/app. Nothing rebuilds them here,
# so they go stale, and the pre-push hook checks every folder it finds
# in jniLibs: a stale x86_64 helper kept the hook red after a good build.
# Moved, not deleted: libcronet.so in there is a build of its own. An
# emulator build puts them back (tools/build-engine-android.sh and
# tools/build-deploy-android.sh build x86_64 by default).
set_aside_unshipped_abis() {
  local jni="$1" dest dir abi
  dest="$(dirname "$(dirname "$(dirname "$(dirname "$jni")")")")/jniLibs-not-shipped"
  [ -d "$jni" ] || return 0
  for dir in "$jni"/*/; do
    dir="${dir%/}"
    [ -d "$dir" ] || continue
    abi="$(basename "$dir")"
    case " $SHIPPED_ABIS " in *" $abi "*) continue ;; esac
    mkdir -p "$dest"
    rm -rf "${dest:?}/$abi"
    mv "$dir" "$dest/$abi"
    say "moved jniLibs/$abi out of the build (no APK ships it) to $dest/$abi"
  done
}

# warn_old_apks: name every APK left where the old runbook said to pick
# one up (Gradle's output folder, build/daal-latest.apk). Such a file may
# be signed with the device key and still carry Android backup on and the
# old check words, so it would install over a phone. Only this script's
# copies under dist-release/apk are for handing over. It warns and does
# not delete: the person decides about those files.
warn_old_apks() {
  local f found=()
  while IFS= read -r f; do found+=("$f"); done < <(
    { find "$GEN/app/build/outputs/apk" -type f -name '*.apk' 2>/dev/null
      [ -f "$ROOT/build/daal-latest.apk" ] && echo "$ROOT/build/daal-latest.apk"
    } | sort)
  [ "${#found[@]}" -ne 0 ] || return 0
  warn "old APK files are lying where the old steps picked them up. Do not hand any of them out; only files under dist-release/apk from this script are for a phone. Delete them when you are sure:"
  for f in "${found[@]}"; do
    printf '%s WARN:   %s (%s)\n' "$TAG" "${f#"$ROOT"/}" "$(date -r "$f" '+%Y-%m-%d %H:%M')" >&2
  done
}

so_checks() { # <abis>
  local s
  export DAAL_ANDROID_ABIS="$1"
  for s in check-engine-so-manifest.sh check-deploy-so-manifest.sh check-android-so-manifest.sh; do
    say "== tools/$s"
    bash "$ROOT/tools/$s" || { printf '%s FAIL: tools/%s is red\n' "$TAG" "$s" >&2; return 1; }
  done
}

# ---- dry run -------------------------------------------------------------

DRY_FAILS=0
dry_step() { # <name> <command...>; a failure is counted, the run goes on
  local name="$1"; shift
  say "== $name"
  if ( "$@" ); then
    say "   ok: $name"
  else
    printf '%s FAIL: %s\n' "$TAG" "$name" >&2
    DRY_FAILS=$((DRY_FAILS + 1))
  fi
}

dry_patches() {
  local tmp="$SCRATCH/patches" out
  rm -rf "$tmp"; mkdir -p "$tmp/res/xml"
  cp "$GEN/app/src/main/AndroidManifest.xml" "$tmp/AndroidManifest.xml"
  cp "$GEN/app/build.gradle.kts" "$tmp/build.gradle.kts"
  MANIFEST="$tmp/AndroidManifest.xml" FILE_PATHS="$tmp/res/xml/file_paths.xml" \
    bash "$ROOT/tools/patch-android-manifest.sh" >/dev/null || { echo "patch-android-manifest.sh failed"; return 1; }
  APP_GRADLE="$tmp/build.gradle.kts" bash "$ROOT/tools/patch-android-signing.sh" >/dev/null \
    || { echo "patch-android-signing.sh failed"; return 1; }
  if ! out="$(check_manifest "$tmp/AndroidManifest.xml" xml)"; then
    printf '   %s\n' "$out"; return 1
  fi
  if grep -qF 'else signingConfigs.getByName("debug")' "$tmp/build.gradle.kts"; then
    echo "   the release build still falls back to the debug key"; return 1
  fi
  grep -qF 'DAAL_RELEASE_SIGNING_V2' "$tmp/build.gradle.kts" || { echo "   signing patch marker missing"; return 1; }
  grep -qF '"<dir>resources"' "$tmp/build.gradle.kts" || { echo "   the desktop assets are not kept out of the APK"; return 1; }
  grep -qF 'localeFilters += listOf("en", "fa")' "$tmp/build.gradle.kts" || { echo "   the resource table is not limited to English and Persian"; return 1; }
  grep -qF 'DAAL_RELEASE_JNI_STRIP' "$tmp/build.gradle.kts" || { echo "   release builds would keep the app library's symbols"; return 1; }
  say "   patched copies: backup off, no share-text target, no debug-key fallback, no desktop assets, en and fa only, release symbols stripped"
}

run_dry() {
  setup_env
  dry_step "tools" check_tools aarch64-linux-android armv7-linux-androideabi
  find_build_tools || true
  dry_step "key store" check_keystore dry-run
  dry_step "version and tree" check_version_and_tree dry-run
  dry_step "check-word lists" check_wordlists dry-run
  if [ "$FIELD_TEST" = 1 ]; then
    say "FIELD-TEST build asked for (DAAL_FIELD_TEST=1): the engine would have test mode compiled in, and the files would end in -ft. Test phones only."
  else
    say "release engine (nofieldtest); DAAL_FIELD_TEST=1 would make a field-test build"
  fi
  dry_step "gen/android" check_gen
  warn_old_apks
  if [ -f "$GEN/app/build.gradle.kts" ] && [ -f "$GEN/app/src/main/AndroidManifest.xml" ]; then
    dry_step "patch scripts on scratch copies" dry_patches
  fi
  dry_step "native library checks (what is staged now)" so_checks "$SHIPPED_ABIS"
  local d
  for d in "$JNILIBS"/*/; do
    d="$(basename "${d%/}")"
    [ -d "$JNILIBS/$d" ] || continue
    case " $SHIPPED_ABIS " in *" $d "*) continue ;; esac
    say "   note: jniLibs/$d is not shipped; the pre-push hook still checks it. A build moves it out to gen/android/jniLibs-not-shipped."
  done
  if [ "$DRY_FAILS" -ne 0 ]; then
    printf '%s dry run: %d check(s) red (above)\n' "$TAG" "$DRY_FAILS" >&2
    exit 1
  fi
  say "dry run: every check that needs no compile passed"
}

# ---- the build -----------------------------------------------------------

BUILD_STARTED=0
# Gradle's output folders of this run. Every APK in them is deleted when
# the script ends, whatever happens: a file that failed a check (signed
# with the device key, maybe backup on) or one signed with a throwaway
# key must not lie where the old steps picked APKs up. The files that are
# handed over are copies taken into the scratch folder, checked there,
# and moved to dist-release/apk.
DELETE_APK_DIRS=()
delete_gradle_apks() {
  local d
  for d in ${DELETE_APK_DIRS[@]+"${DELETE_APK_DIRS[@]}"}; do
    rm -f "$d"/*.apk
  done
}
on_exit() {
  local rc=$?
  set +e
  # First, before anything slow (stopping Gradle may take two minutes):
  # a Ctrl-C during the rest must not leave an APK behind.
  delete_gradle_apks
  if [ "$BUILD_STARTED" = 1 ]; then
    restore_icons
    stop_gradle_daemons
  fi
  [ -n "$SCRATCH" ] && rm -rf "$SCRATCH"
  exit "$rc"
}

# take_build_lock: one run of this script at a time. Two runs share
# gen/android: a second run deletes and rewrites the APKs the first is
# checking and copying, and its end stops the first one's Gradle. The
# kernel drops the lock when this script ends, however it ends.
take_build_lock() {
  local lock
  lock="$(cd "$ROOT" && git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
  if [ -n "$lock" ] && [ -d "$lock" ]; then lock="$lock/daal-build-apk.lock"; else lock="$ROOT/.build-apk.lock"; fi
  command -v flock >/dev/null 2>&1 \
    || die "flock is not installed (util-linux), so this script cannot keep a second run out of gen/android. Install util-linux, then start again."
  exec 8>>"$lock"
  flock -n 8 || die "another run of tools/release/build-apk.sh is building now (lock $lock). Two runs share gen/android and would mix up each other's files. Wait for it to end, then start again."
}

run_build() {
  local mode="$1" targets abis t abi flavor apk label want
  if [ "$mode" = release ]; then targets="aarch64 armv7"; else targets="aarch64"; fi
  abis=""
  for t in $targets; do abis="$abis $(target_abi "$t")"; done
  abis="$(printf '%s' "$abis" | xargs)"

  setup_env
  local triples=""
  for t in $targets; do triples="$triples $(rust_triple "$t")"; done
  # The key store is checked first: it needs only keytool, so a wrong or
  # debug key is refused with its own reason even on a host without the
  # Android SDK or NDK (the gate runs this self-test on such a host).
  [ -x "$JAVA_HOME/bin/keytool" ] || die "keytool not found in JAVA_HOME ($JAVA_HOME/bin)"
  read_keystore_inputs
  check_keystore "$mode"
  # shellcheck disable=SC2086
  check_tools $triples || die "tools are missing (above)"
  check_version_and_tree "$mode"
  check_wordlists "$mode"
  if [ "$WORDS_TEST" = 1 ]; then
    # The file name is not enough: once it is renamed or installed, the
    # Settings version line is what says this build's check words may
    # still change.
    export DAAL_BUILD_COMMIT="$BUILD_COMMIT-test"
    say "the version line in Settings will end in $DAAL_BUILD_COMMIT"
  fi
  if [ "$FIELD_TEST" = 1 ]; then
    # Settings shows e.g. "0.3.0 (676b630-ft)": a tester and the owner
    # see at a glance that this phone runs the field-test engine.
    export DAAL_BUILD_COMMIT="$DAAL_BUILD_COMMIT-ft"
    say "FIELD-TEST build (DAAL_FIELD_TEST=1): test mode is compiled into the engine; Settings will show $DAAL_BUILD_COMMIT. Test phones only."
  fi
  check_gen
  warn_old_apks
  if [ -n "${DAAL_GOOGLE_DESKTOP_CLIENT_ID:-}" ]; then
    say "Google sign-in: a client id is set and will be compiled in"
  else
    say "Google sign-in: no client id set; it stays hidden in this build"
  fi

  if [ "${DAAL_APK_STOP_BEFORE_BUILD:-0}" = 1 ]; then
    # Set by --self-test, so a refusal test can never start a real build.
    die "stopping before the build (DAAL_APK_STOP_BEFORE_BUILD=1)"
  fi
  take_build_lock
  BUILD_STARTED=1

  say "== 1/5 engine library for $abis"
  heavy env DAAL_ANDROID_ABIS="$abis" DAAL_FIELD_TEST="$FIELD_TEST" bash "$ROOT/tools/build-engine-android.sh" \
    || die "tools/build-engine-android.sh failed"
  say "== 2/5 publisher helper for $abis"
  heavy env DAAL_ANDROID_ABIS="$abis" bash "$ROOT/tools/build-deploy-android.sh" \
    || die "tools/build-deploy-android.sh failed"

  set_aside_unshipped_abis "$JNILIBS"

  say "== 3/5 library checks"
  ( so_checks "$abis" ) || die "a library check is red; nothing was packaged"

  say "== 4/5 patches and app build (targets: $targets)"
  backup_icons
  local p
  for p in patch-android-manifest.sh patch-android-mainactivity.sh patch-android-icons.sh patch-android-signing.sh; do
    bash "$ROOT/tools/$p" || die "tools/$p failed"
  done
  for t in $targets; do
    flavor="$(target_flavor "$t")"
    DELETE_APK_DIRS+=("$GEN/app/build/outputs/apk/$flavor/release")
  done
  delete_gradle_apks
  # Tauri copies bundle.resources here; the Gradle patch keeps them out of
  # the APK, and a copy left from an older build goes too.
  rm -rf "$GEN/app/src/main/assets/resources"
  # The app library must not carry this machine's folder names (see
  # write_rustc_remap).
  local triples=""
  for t in $targets; do triples="$triples $(target_triple "$t")"; done
  # shellcheck disable=SC2086
  fresh_rust_build_dirs "$RUST_TARGET_DIR" $triples
  write_rustc_remap "$SCRATCH/rustc-remap"
  # The key store reaches Gradle through this subshell's environment only.
  local rc=0
  # shellcheck disable=SC2086
  ( cd "$TAURI_DIR"
    export DAAL_ANDROID_KEYSTORE="$KS_PATH" DAAL_ANDROID_KEY_ALIAS="$KS_ALIAS" \
           DAAL_ANDROID_KEYSTORE_PASSWORD="$KS_PASS" DAAL_ANDROID_KEY_PASSWORD="$KS_KEYPASS"
    export DAAL_REMAP_NEXT="${RUSTC_WRAPPER:-}" RUSTC_WRAPPER="$SCRATCH/rustc-remap" \
           DAAL_REMAP_HOME="$HOME" DAAL_REMAP_CARGO="${CARGO_HOME:-$HOME/.cargo}" DAAL_REMAP_ROOT="$ROOT"
    heavy npx tauri android build --apk --split-per-abi --ci --target $targets
  ) || rc=$?
  [ "$rc" -ne 75 ] || exit 75
  [ "$rc" -eq 0 ] || die "the app build failed"
  restore_icons
  stop_gradle_daemons

  say "== 5/5 checking each APK"
  # Each APK is copied into the scratch folder first. The copy is the
  # file that is checked, and the same copy is the one moved to
  # dist-release/apk: nothing can swap the file between the check and
  # the hand-over.
  mkdir -p "$SCRATCH/apks"
  local apks=() gradle_apk
  for t in $targets; do
    flavor="$(target_flavor "$t")"
    abi="$(target_abi "$t")"
    gradle_apk="$GEN/app/build/outputs/apk/$flavor/release/app-$flavor-release.apk"
    if [ ! -f "$gradle_apk" ]; then
      if compgen -G "$GEN/app/build/outputs/apk/$flavor/release/*unsigned*.apk" >/dev/null; then
        die "the $flavor APK came out UNSIGNED: the key store did not reach Gradle"
      fi
      die "no APK at $gradle_apk"
    fi
    apk="$SCRATCH/apks/app-$flavor-release.apk"
    cp -f "$gradle_apk" "$apk"
    apks+=("$apk")
    check_apk "$apk" "$abi" "$KS_CERT_SHA256"
  done

  if [ "$mode" = compile-only ]; then
    for apk in "${apks[@]}"; do
      say "  $(basename "$apk"): $(stat -c %s "$apk") bytes (deleted now: signed with the key store given, not for any phone)"
    done
    say "compile-only: the Android build compiles, packages and passes its checks"
    return 0
  fi

  local out_dir="${OUT_DIR_APK:-$ROOT/dist-release/apk}/$APP_VERSION-$BUILD_COMMIT"
  [ "$FIELD_TEST" = 1 ] && out_dir="$out_dir-ft"
  mkdir -p "$out_dir"
  : > "$out_dir/SHA256SUMS"
  say "== the files ($out_dir)"
  for t in $targets; do
    flavor="$(target_flavor "$t")"
    label="$(target_label "$t")"
    apk="$SCRATCH/apks/app-$flavor-release.apk"
    local dest
    dest="$out_dir/$(apk_file_name "$APP_VERSION" "$BUILD_COMMIT" "$WORDS_TEST" "$FIELD_TEST" "$label")"
    # The checked copy itself, not Gradle's file (see step 5).
    mv -f "$apk" "$dest"
    local sum size
    sum="$(sha256sum < "$dest" | awk '{print $1}')"
    size="$(stat -c %s "$dest")"
    printf '%s  %s\n' "$sum" "$(basename "$dest")" >> "$out_dir/SHA256SUMS"
    printf '%s   %s\n%s     size %s bytes (%s MB)\n%s     SHA-256 %s\n' \
      "$TAG" "$(basename "$dest")" "$TAG" "$size" "$((size / 1048576))" "$TAG" "$sum"
  done
  if [ "$FIELD_TEST" = 1 ]; then
    say "FIELD-TEST BUILD: test mode is compiled in. For the test phones only; never send these files to a family."
  elif [ "$WORDS_TEST" = 1 ]; then
    say "TEST BUILD: candidate check-word lists. Do not send these files to a family."
  else
    say "Send the arm64 file. The arm32 file is only for an older phone that refuses the arm64 one."
  fi
  say "Each is signed with certificate $KS_CERT_SHA256, the one this release must carry; apksigner checked it."
}

# ---- self-test -----------------------------------------------------------

self_test() {
  setup_env
  local tmp="$SCRATCH/self-test" pass=0 failn=0
  mkdir -p "$tmp"
  # Never a real build from here, whatever a test gets wrong.
  export DAAL_APK_STOP_BEFORE_BUILD=1
  : > "$tmp/out.txt"
  expect() { # <want: ok|fail> <name> <command...>; output kept in out.txt
    local want="$1" name="$2" got; shift 2
    if ( "$@" ) >"$tmp/cur.txt" 2>&1; then got=ok; else got=fail; fi
    mv -f "$tmp/cur.txt" "$tmp/out.txt"
    if [ "$got" = "$want" ]; then
      pass=$((pass + 1)); printf '  ok    %s\n' "$name"
    else
      failn=$((failn + 1)); printf '  WRONG %s (wanted %s, got %s)\n' "$name" "$want" "$got"
      sed 's/^/        /' "$tmp/out.txt" | tail -15
    fi
  }

  echo "-- manifest check, aapt2 form"
  local A='http://schemas.android.com/apk/res/android'
  aapt_manifest() { # <application attr lines> <extra filter lines>
    cat <<EOF
N: android=$A (line=2)
  E: manifest (line=2)
    A: $A:versionCode(0x0101021b)=3000
    A: $A:versionName(0x0101021c)="0.3.0" (Raw: "0.3.0")
      E: application (line=44)
        A: $A:icon(0x01010002)=@0x7f0d0000
$1
          E: activity (line=51)
            A: $A:name(0x01010003)="org.daal.desktop.MainActivity" (Raw: "org.daal.desktop.MainActivity")
              E: intent-filter (line=57)
                  E: action (line=58)
                    A: $A:name(0x01010003)="android.intent.action.SEND" (Raw: "android.intent.action.SEND")
                  E: data (line=60)
                    A: $A:mimeType(0x01010026)="application/octet-stream" (Raw: "application/octet-stream")
$2
EOF
  }
  local OFF="        A: $A:allowBackup(0x01010280)=false
        A: $A:fullBackupContent(0x010104eb)=@0x7f120000
        A: $A:dataExtractionRules(0x0101064c)=@0x7f120001"
  local TEXT="              E: intent-filter (line=70)
                  E: action (line=71)
                    A: $A:name(0x01010003)=\"android.intent.action.SEND\" (Raw: \"android.intent.action.SEND\")
                  E: data (line=72)
                    A: $A:mimeType(0x01010026)=\"text/plain\" (Raw: \"text/plain\")"
  aapt_manifest "$OFF" "" > "$tmp/good.txt"
  aapt_manifest "" "" > "$tmp/nobackup.txt"
  aapt_manifest "${OFF/=false/=true}" "" > "$tmp/backupon.txt"
  aapt_manifest "        A: $A:allowBackup(0x01010280)=false" "" > "$tmp/norules.txt"
  aapt_manifest "$OFF" "$TEXT" > "$tmp/text.txt"
  expect ok   "backup off, rules named, no text share: passes"      check_manifest "$tmp/good.txt" aapt2 0.3.0
  expect fail "allowBackup not set (Android default on): refused"   check_manifest "$tmp/nobackup.txt" aapt2
  expect fail "allowBackup true: refused"                           check_manifest "$tmp/backupon.txt" aapt2
  expect fail "no backup rule files: refused"                       check_manifest "$tmp/norules.txt" aapt2
  expect fail "a SEND text/plain filter: refused"                   check_manifest "$tmp/text.txt" aapt2
  expect fail "versionName not the VERSION: refused"                check_manifest "$tmp/good.txt" aapt2 0.2.0
  # F17 plan B: the merged manifest carries the stay-on parts.
  local BOOTP="    E: uses-permission (line=20)
      A: $A:name(0x01010003)=\"android.permission.RECEIVE_BOOT_COMPLETED\" (Raw: \"android.permission.RECEIVE_BOOT_COMPLETED\")"
  stay_recv() { # <action names...>
    printf '%s\n' "          E: receiver (line=90)" \
      "            A: $A:name(0x01010003)=\"org.daal.desktop.vpn.StayOnReceiver\" (Raw: \"org.daal.desktop.vpn.StayOnReceiver\")" \
      "            A: $A:exported(0x01010010)=true" \
      "              E: intent-filter (line=93)"
    local a
    for a in "$@"; do
      printf '%s\n' "                  E: action (line=94)" \
        "                    A: $A:name(0x01010003)=\"$a\" (Raw: \"$a\")"
    done
  }
  stay_job() { # [<permission>]
    printf '%s\n' "          E: service (line=100)" \
      "            A: $A:name(0x01010003)=\"org.daal.desktop.vpn.StayOnJob\" (Raw: \"org.daal.desktop.vpn.StayOnJob\")" \
      "            A: $A:exported(0x01010010)=false"
    if [ -n "${1:-}" ]; then
      printf '%s\n' "            A: $A:permission(0x01010006)=\"$1\" (Raw: \"$1\")"
    fi
  }
  local BOOTA=android.intent.action.BOOT_COMPLETED REPA=android.intent.action.MY_PACKAGE_REPLACED JOBP=android.permission.BIND_JOB_SERVICE
  aapt_manifest "$OFF" "$(stay_recv "$BOOTA" "$REPA"; stay_job "$JOBP"; printf '%s\n' "$BOOTP")" > "$tmp/stay.txt"
  aapt_manifest "$OFF" "$(stay_recv "$BOOTA" "$REPA"; stay_job "$JOBP")" > "$tmp/stay-noperm.txt"
  aapt_manifest "$OFF" "$(stay_job "$JOBP"; printf '%s\n' "$BOOTP")" > "$tmp/stay-norecv.txt"
  aapt_manifest "$OFF" "$(stay_recv "$BOOTA"; stay_job "$JOBP"; printf '%s\n' "$BOOTP")" > "$tmp/stay-noreplaced.txt"
  aapt_manifest "$OFF" "$(stay_recv "$BOOTA" "$REPA"; printf '%s\n' "$BOOTP")" > "$tmp/stay-nojob.txt"
  aapt_manifest "$OFF" "$(stay_recv "$BOOTA" "$REPA"; stay_job; printf '%s\n' "$BOOTP")" > "$tmp/stay-openjob.txt"
  expect ok   "stay-on: receiver, both actions, guarded job, permission: passes" check_manifest "$tmp/stay.txt" aapt2 0.3.0 stay-on
  expect fail "stay-on: no RECEIVE_BOOT_COMPLETED: refused"         check_manifest "$tmp/stay-noperm.txt" aapt2 0.3.0 stay-on
  expect fail "stay-on: no StayOnReceiver: refused"                 check_manifest "$tmp/stay-norecv.txt" aapt2 0.3.0 stay-on
  expect fail "stay-on: no MY_PACKAGE_REPLACED: refused"            check_manifest "$tmp/stay-noreplaced.txt" aapt2 0.3.0 stay-on
  expect ok   "  ... and it says which" grep -q "MY_PACKAGE_REPLACED" "$tmp/out.txt"
  expect fail "stay-on: no StayOnJob: refused"                      check_manifest "$tmp/stay-nojob.txt" aapt2 0.3.0 stay-on
  expect fail "stay-on: StayOnJob without BIND_JOB_SERVICE: refused" check_manifest "$tmp/stay-openjob.txt" aapt2 0.3.0 stay-on
  expect fail "stay-on: today's manifest without them: refused"     check_manifest "$tmp/good.txt" aapt2 0.3.0 stay-on

  echo "-- manifest check, xml form, and the manifest patch"
  mkdir -p "$tmp/m/res/xml"
  cat > "$tmp/m/AndroidManifest.xml" <<'EOF'
<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android">
    <uses-permission android:name="android.permission.INTERNET" />
    <application
        android:allowBackup="true"
        android:icon="@mipmap/ic_launcher">
        <activity
            android:name=".MainActivity"
            android:exported="true">
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.LAUNCHER" />
            </intent-filter>
            <!-- daal:open-with BEGIN (tools/patch-android-manifest.sh) -->
            <intent-filter>
                <action android:name="android.intent.action.SEND" />
                <category android:name="android.intent.category.DEFAULT" />
                <data android:mimeType="text/plain" />
            </intent-filter>
            <!-- daal:open-with END -->
        </activity>
    </application>
</manifest>
EOF
  expect fail "unpatched manifest (backup on, text share): refused" check_manifest "$tmp/m/AndroidManifest.xml" xml
  expect ok   "patch-android-manifest.sh runs on it" \
    env MANIFEST="$tmp/m/AndroidManifest.xml" FILE_PATHS="$tmp/m/res/xml/file_paths.xml" bash "$ROOT/tools/patch-android-manifest.sh"
  expect ok   "patched manifest: passes"                            check_manifest "$tmp/m/AndroidManifest.xml" xml
  expect ok   "patched manifest keeps open-with for Daal files" \
    grep -qF 'android:mimeType="application/octet-stream"' "$tmp/m/AndroidManifest.xml"
  expect ok   "the old open-with block left MainActivity" \
    python3 -c "import sys; s=open(sys.argv[1]).read(); a=s.index('.MainActivity'); sys.exit('daal:open-with' in s[a:s.index('</activity>', a)] or s.count('daal:open-with BEGIN') != 1)" "$tmp/m/AndroidManifest.xml"
  expect ok   "both backup rule files written, every domain excluded" \
    bash -c "[ \$(grep -c 'path=\"\\.\"' '$tmp/m/res/xml/daal_backup_rules.xml') -eq 9 ] && [ \$(grep -c 'path=\"\\.\"' '$tmp/m/res/xml/daal_data_extraction_rules.xml') -eq 18 ]"
  cp "$tmp/m/AndroidManifest.xml" "$tmp/m/before.xml"
  expect ok   "second run changes nothing" \
    bash -c "MANIFEST='$tmp/m/AndroidManifest.xml' FILE_PATHS='$tmp/m/res/xml/file_paths.xml' bash '$ROOT/tools/patch-android-manifest.sh' >/dev/null && cmp -s '$tmp/m/before.xml' '$tmp/m/AndroidManifest.xml'"

  echo "-- signing patch"
  cat > "$tmp/old.gradle.kts" <<'EOF'
import java.io.FileInputStream
import java.util.Properties

android {

    // DAAL_RELEASE_SIGNING — wired by tools/patch-android-signing.sh.
    // CI writes keystore.properties before invoking `tauri android build`.
    // Local dev without secrets falls back to the debug signing config
    // (release builds remain installable for engineers).
    val keystorePropertiesFile = rootProject.file("keystore.properties")
    val keystoreProperties = Properties()
    val hasReleaseKeystore = keystorePropertiesFile.exists()
    if (hasReleaseKeystore) {
        keystoreProperties.load(FileInputStream(keystorePropertiesFile))
    }
    signingConfigs {
        if (hasReleaseKeystore) {
            create("release") {
                keyAlias = keystoreProperties["keyAlias"] as String
                keyPassword = keystoreProperties["password"] as String
                storeFile = file(keystoreProperties["storeFile"] as String)
                storePassword = keystoreProperties["password"] as String
            }
        }
    }
    buildTypes {
        getByName("release") {
            signingConfig = if (hasReleaseKeystore) signingConfigs.getByName("release") else signingConfigs.getByName("debug")
            isShrinkResources = true
            isMinifyEnabled = true
        }
    }
}
EOF
  cat > "$tmp/fresh.gradle.kts" <<'EOF'
import java.util.Properties

android {
    compileSdk = 36
    buildTypes {
        getByName("debug") {
            isDebuggable = true
            packaging {                jniLibs.keepDebugSymbols.add("*/arm64-v8a/*.so")
                jniLibs.keepDebugSymbols.add("*/armeabi-v7a/*.so")
                jniLibs.keepDebugSymbols.add("*/x86/*.so")
                jniLibs.keepDebugSymbols.add("*/x86_64/*.so")
            }
        }
        getByName("release") {
            isMinifyEnabled = true
        }
    }
}
EOF
  local g
  for g in old fresh; do
    expect ok "signing patch on a $g file" env APP_GRADLE="$tmp/$g.gradle.kts" bash "$ROOT/tools/patch-android-signing.sh"
    expect fail "$g file after the patch: no debug-key fallback left" grep -q 'signingConfigs.getByName("debug")' "$tmp/$g.gradle.kts"
    expect ok "$g file after the patch: reads the key store from the environment" grep -qF 'System.getenv(env)' "$tmp/$g.gradle.kts"
    expect ok "$g file after the patch: the desktop assets are kept out" grep -qF '"<dir>resources"' "$tmp/$g.gradle.kts"
    expect fail "$g file after the patch: no Java-resource exclude posing as an asset exclude" \
      grep -qF 'resources.excludes.add("assets/resources/libdaalcore.so")' "$tmp/$g.gradle.kts"
    expect ok "$g file after the patch: only English and Persian resources" \
      grep -qF 'localeFilters += listOf("en", "fa")' "$tmp/$g.gradle.kts"
    expect fail "$g file after the patch: no keep-every-symbol rule left for release" \
      grep -qF 'jniLibs.keepDebugSymbols.add("*/arm64-v8a/*.so")' "$tmp/$g.gradle.kts"
    expect ok "$g file after the patch: debug builds keep their symbols" \
      grep -qF 'onVariants(selector().withBuildType("debug"))' "$tmp/$g.gradle.kts"
    expect ok "$g file after the patch: the Go libraries and libcronet are packaged as built" \
      grep -qF 'jniLibs.keepDebugSymbols.add("**/libdaalcore.so")' "$tmp/$g.gradle.kts"
    cp "$tmp/$g.gradle.kts" "$tmp/$g.again"
    expect ok "$g file: second run changes nothing" \
      bash -c "APP_GRADLE='$tmp/$g.gradle.kts' bash '$ROOT/tools/patch-android-signing.sh' >/dev/null && cmp -s '$tmp/$g.again' '$tmp/$g.gradle.kts'"
  done

  echo "-- languages in the resource table"
  printf '\nland\nldrtl\nxxhdpi\nfa\nldrtl-xhdpi\nv26\ncar\nnight-v8\nsw600dp-v13\n' > "$tmp/loc-ok.txt"
  printf '\nland\nfa\nen-rGB\nb+en+001\n' > "$tmp/loc-en.txt"
  printf '\nland\nfa\nde\nb+sr+Latn\n' > "$tmp/loc-bad.txt"
  expect ok   "only fa (and the default): passes"     check_locales "$tmp/loc-ok.txt"
  expect ok   "English variants: pass"                 check_locales "$tmp/loc-en.txt"
  expect fail "German and Serbian Latin: refused"      check_locales "$tmp/loc-bad.txt"
  printf '\nland\nfa\nfil\nkab-v21\n' > "$tmp/loc-bad3.txt"
  expect fail "three-letter languages (fil, kab): refused" check_locales "$tmp/loc-bad3.txt"

  echo "-- signature output"
  local W=1111111111111111111111111111111111111111111111111111111111111111
  sig() { # <dn> <digest> [extra]
    printf 'Verifies\nVerified using v1 scheme (JAR signing): false\nVerified using v2 scheme (APK Signature Scheme v2): true\nNumber of signers: 1\nSigner #1 certificate DN: %s\nSigner #1 certificate SHA-256 digest: %s\n%s' "$1" "$2" "${3:-}"
  }
  sig "CN=Daal" "$W" > "$tmp/s1"
  sig "CN=Android Debug, O=Android, C=US" "$W" > "$tmp/s2"
  sig "CN=Daal" "2222222222222222222222222222222222222222222222222222222222222222" > "$tmp/s3"
  sig "CN=Daal" "${DEBUG_CERT_PREFIX}22222222222222222222222222222222222222222222222222222222" > "$tmp/s4"
  sed 's/Number of signers: 1/Number of signers: 2/' "$tmp/s1" > "$tmp/s5"
  sed 's/v2 scheme (APK Signature Scheme v2): true/v2 scheme (APK Signature Scheme v2): false/' "$tmp/s1" > "$tmp/s6"
  expect ok   "one signer, the expected certificate: passes"   check_signer_output "$tmp/s1" "$W"
  expect fail "Android Debug certificate: refused"             check_signer_output "$tmp/s2" "$W"
  expect fail "another certificate: refused"                   check_signer_output "$tmp/s3" "$W"
  expect fail "the build machine's debug digest: refused"      check_signer_output "$tmp/s4" "$W"
  expect fail "two signers: refused"                           check_signer_output "$tmp/s5" "$W"
  expect fail "no v2 signature: refused"                       check_signer_output "$tmp/s6" "$W"

  echo "-- key store"
  local KT="$JAVA_HOME/bin/keytool"
  if [ -x "$KT" ]; then
    local pw="throwaway-$$-$RANDOM"
    mk() { # <file> <alias> <dname>
      ( export KPW="$pw"; "$KT" -J-Duser.language=en -genkeypair -keystore "$1" -storetype PKCS12 \
          -storepass:env KPW -keypass:env KPW -alias "$2" -keyalg RSA -keysize 2048 -validity 2 \
          -dname "$3" >/dev/null 2>&1 )
    }
    mk "$tmp/good.jks" daal "CN=Throwaway Test"
    mk "$tmp/debuglike.jks" daal "CN=Android Debug, O=Android, C=US"
    mk "$tmp/aliasdebug.jks" androiddebugkey "CN=Throwaway Test"
    cp "$tmp/good.jks" "$tmp/debug.keystore"
    local gooddigest
    gooddigest="$( export KPW="$pw"; "$KT" -exportcert -keystore "$tmp/good.jks" -storepass:env KPW -alias daal 2>/dev/null | sha256sum | awk '{print $1}')"
    ks() { # <mode> <file> <alias> [password]
      KS_PATH="$2"; KS_ALIAS="$3"; KS_PASS="${4:-$pw}"; check_keystore "$1"
    }
    expect ok   "throwaway key store, compile-only mode: accepted"         ks compile-only "$tmp/good.jks" daal
    expect fail "throwaway key store, release mode: refused (not the device key)" ks release "$tmp/good.jks" daal
    ks_expect() { DAAL_APK_EXPECT_CERT_SHA256="$1"; shift; ks "$@"; }
    expect ok   "release mode with DAAL_APK_EXPECT_CERT_SHA256 set to it: accepted" \
      ks_expect "$gooddigest" release "$tmp/good.jks" daal
    expect fail "certificate CN=Android Debug: refused"                    ks compile-only "$tmp/debuglike.jks" daal
    expect fail "alias androiddebugkey: refused"                           ks compile-only "$tmp/aliasdebug.jks" androiddebugkey
    expect fail "a file named debug.keystore: refused"                     ks compile-only "$tmp/debug.keystore" daal
    expect fail "wrong password: refused"                                  ks compile-only "$tmp/good.jks" daal "not-the-password"
    expect fail "wrong alias: refused"                                     ks compile-only "$tmp/good.jks" nosuchalias
    expect fail "no such file: refused"                                    ks compile-only "$tmp/nothere.jks" daal

    echo "-- the script as a whole"
    expect fail "no key store path and no terminal: refused" \
      bash -c "unset DAAL_ANDROID_KEYSTORE DAAL_ANDROID_KEYSTORE_PASSWORD; setsid -w bash '$SELF' --dry-run </dev/null"
    expect ok   "  ... and it says why" grep -q "no key store path" "$tmp/out.txt"
    expect fail "a release with a throwaway key store: refused before any build" \
      bash -c "DAAL_ANDROID_KEYSTORE='$tmp/good.jks' DAAL_ANDROID_KEYSTORE_PASSWORD='$pw' setsid -w bash '$SELF' </dev/null"
    expect ok   "  ... and it says why" grep -q "not the device signing key" "$tmp/out.txt"
    expect fail "the debug key store, compile-only: refused before any build" \
      bash -c "DAAL_ANDROID_KEYSTORE='$tmp/debug.keystore' DAAL_ANDROID_KEYSTORE_PASSWORD='$pw' setsid -w bash '$SELF' --compile-only </dev/null"
    expect ok   "  ... and it says why" grep -q "Android debug key store" "$tmp/out.txt"
    expect fail "a leftover keystore.properties: refused" \
      bash -c "GEN='$tmp/gen'; mkdir -p \$GEN/app/src/main; touch \$GEN/app/build.gradle.kts \$GEN/app/src/main/AndroidManifest.xml \$GEN/keystore.properties; $(declare -f say warn die check_gen); TAG='$TAG'; ROOT='$tmp'; GEN=\$GEN; check_gen"
    expect ok   "  ... and it says why" grep -q "keeps a key store password inside the project folder" "$tmp/out.txt"
    expect ok   "a key store left in gen/android: named" \
      bash -c "GEN='$tmp/gen2'; mkdir -p \$GEN/app/src/main; touch \$GEN/app/build.gradle.kts \$GEN/app/src/main/AndroidManifest.xml \$GEN/old-test.jks; $(declare -f say warn die check_gen); TAG='$TAG'; ROOT='$tmp'; GEN=\$GEN; check_gen"
    expect ok   "  ... by name" grep -q "gen2/old-test.jks" "$tmp/out.txt"
    # A-09: a key store inside the project folder is refused in every mode.
    # ROOT is pointed at the scratch folder, so no key file is ever written
    # into the real tree.
    ks_inroot() { ROOT="$tmp"; ks "$@"; }
    expect fail "a key store inside the project folder, compile-only: refused" ks_inroot compile-only "$tmp/good.jks" daal
    expect ok   "  ... and it says why" grep -q "inside the project folder" "$tmp/out.txt"
    # A-11: a ~ typed for the key store is the home folder.
    tilde() {
      DAAL_ANDROID_KEYSTORE='~/daal-no-such.jks' DAAL_ANDROID_KEYSTORE_PASSWORD=x
      read_keystore_inputs </dev/null
      [ "$KS_PATH" = "$HOME/daal-no-such.jks" ]
    }
    expect ok   "a key store path starting with ~/ is read as the home folder" tilde
    # W-4: a test build from candidate lists says so in the Settings line.
    if [ "$(head -n1 "$WORDS_STATUS_GO")" = candidate ]; then
      expect fail "a test build from candidate lists: stops before the build" \
        bash -c "DAAL_ANDROID_KEYSTORE='$tmp/good.jks' DAAL_ANDROID_KEYSTORE_PASSWORD='$pw' DAAL_APK_EXPECT_CERT_SHA256='$gooddigest' DAAL_ALLOW_CANDIDATE_WORDS=1 DAAL_APK_ALLOW_DIRTY=1 setsid -w bash '$SELF' </dev/null"
      expect ok   "  ... with -test at the end of the commit in Settings" grep -q "the version line in Settings will end in [0-9a-f]*\(-dirty\)\{0,1\}-test\$" "$tmp/out.txt"
    fi
  else
    echo "  skipped: no keytool at $KT"
  fi

  echo "-- check-word lists"
  mkdir -p "$tmp/wl/go" "$tmp/wl/rs"
  local wlsrc="$ROOT/bundle/go/publisher/wordlists"
  cp "$wlsrc/en-2048.txt" "$wlsrc/fa-2048.txt" "$tmp/wl/go/"
  cp "$wlsrc/en-2048.txt" "$wlsrc/fa-2048.txt" "$tmp/wl/rs/"
  local en_sum fa_sum
  en_sum="$(sha256sum < "$wlsrc/en-2048.txt" | awk '{print $1}')"
  fa_sum="$(sha256sum < "$wlsrc/fa-2048.txt" | awk '{print $1}')"
  local APPROVED="approved 2026-12-31 en=$en_sum fa=$fa_sum"
  wl() { # <mode> <go line> <rust line>
    printf '%s\n' "$2" > "$tmp/wl/go/STATUS"; printf '%s\n' "$3" > "$tmp/wl/rs/STATUS"
    WORDS_STATUS_GO="$tmp/wl/go/STATUS"; WORDS_STATUS_RS="$tmp/wl/rs/STATUS"; check_wordlists "$1"
  }
  expect fail "candidate lists, release: refused"                 wl release candidate candidate
  expect ok   "  ... and it says why" grep -q "candidates, not approved" "$tmp/out.txt"
  wl_allow() { DAAL_ALLOW_CANDIDATE_WORDS=1 wl "$@"; }
  expect ok   "candidate lists, release with DAAL_ALLOW_CANDIDATE_WORDS=1: a test build" \
    wl_allow release candidate candidate
  expect ok   "  ... and it says so" grep -q "Not for a family" "$tmp/out.txt"
  expect ok   "candidate lists, compile-only: allowed"            wl compile-only candidate candidate
  expect fail "the two STATUS copies differ: refused"             wl compile-only candidate "$APPROVED"
  expect fail "a STATUS line that is neither: refused"            wl release "maybe" "maybe"
  expect ok   "an approved line naming these lists, release: accepted" wl release "$APPROVED" "$APPROVED"
  expect fail "an approved line with made-up hashes: refused" \
    wl release "approved 2026-12-31 en=aa fa=bb" "approved 2026-12-31 en=aa fa=bb"
  local WRONG="approved 2026-12-31 en=$fa_sum fa=$fa_sum"
  expect fail "an approved line whose en= is not this list: refused" wl release "$WRONG" "$WRONG"
  expect ok   "  ... and it says why" grep -q "not the one the owner approved" "$tmp/out.txt"
  sed -i '2s/.*/notaword/' "$tmp/wl/rs/en-2048.txt"
  expect fail "approved, but the Rust copy differs from the Go one: refused" wl release "$APPROVED" "$APPROVED"
  expect ok   "  ... and it says why" grep -q "Rust copy of en-2048.txt" "$tmp/out.txt"
  # APK-CANDIDATE-CMP: the copies are compared for candidate lists too.
  expect fail "candidate, but the Rust copy differs from the Go one: refused" wl compile-only candidate candidate
  expect ok   "  ... and it says why" grep -q "Rust copy of en-2048.txt" "$tmp/out.txt"
  expect fail "candidate test build, the Rust copy differs: refused" wl_allow release candidate candidate
  cp "$wlsrc/en-2048.txt" "$tmp/wl/rs/en-2048.txt"

  echo "-- library checks"
  local L="$tmp/jni"
  mkdir -p "$L/arm64-v8a"
  expect fail "an ABI that is shipped but has no engine: refused" \
    env OUT_DIR="$L" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-android-so-manifest.sh"
  expect ok   "  ... and it says why" grep -q "no libdaalcore.so under" "$tmp/out.txt"
  # The staged arm64 engine (with its Cronet pair), and no helper beside it.
  if [ -f "$JNILIBS/arm64-v8a/libdaalcore.so" ]; then
    mkdir -p "$L/e/arm64-v8a"
    cp "$JNILIBS/arm64-v8a/libdaalcore.so" "$L/e/arm64-v8a/"
    cp "$JNILIBS/arm64-v8a/"libcronet.so* "$L/e/arm64-v8a/" 2>/dev/null || true
    expect fail "an engine with no helper beside it: refused" \
      env OUT_DIR="$L/e" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-deploy-so-manifest.sh"
    expect ok   "  ... and it says why" grep -q "libdaal_deploy.so is missing beside the engine" "$tmp/out.txt"
    rm -rf "$L/e"
  else
    echo "  skipped: no staged arm64 engine to build the missing-helper case from"
  fi
  # A fake helper that holds every pin and every verb but one.
  local pins verbs settings second
  pins="$(grep -oE '(Sha256|SigHex): *"[0-9a-f]+"' "$ROOT/publisher/deploy/cloudinit/artifacts.go" | grep -oE '[0-9a-f]{40,}' | sort -u)"
  verbs="$(awk '/^func Run\(/ { inrun = 1; next } inrun && /^[[:space:]]*default:/ { exit }
               inrun && /^[[:space:]]*case "[a-z0-9-]+":[[:space:]]*$/ { v = $0; sub(/^[[:space:]]*case "/, "", v); sub(/":.*$/, "", v); print v }' \
             "$ROOT/publisher/deploy/cli/cli.go")"
  # The release settings the download addresses are built from: the
  # pinned tag, the repository and the second host when set.
  second="$(sed -n 's/^const SecondHost = "\(.*\)"$/\1/p' "$ROOT/publisher/deploy/cloudinit/artifacts.go")"
  settings="$(sed -n 's/^const \(PinnedRelayRelease\|ReleaseRepo\) = "\(.*\)"$/\2/p' "$ROOT/publisher/deploy/cloudinit/artifacts.go")"
  mkdir -p "$L/h/arm64-v8a"
  local markers='tag_tried
keep-fip-id
hello-name
E_HELLO_NAME_INVALID
site_name
with-servers
servers_listed
daal-uses
your record for %s names server %s, which is no longer on the account
refused: this device still holds this address
ipv4_kept
server_already_gone
reprovision: could not delete the old server'\''s firewall'
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers"; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect ok   "a helper with every pin, release setting, verb and marker: passes" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  if [ -n "$second" ]; then
    { printf '%s\n' "$pins" "$settings"; printf '%s\n' "$verbs"; printf '%s\n' "$markers"; } > "$L/h/arm64-v8a/libdaal_deploy.so"
    expect fail "a helper built before the third download address (no SecondHost): refused" \
      env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
    expect ok   "  ... and it names the setting" grep -qF "missing the release setting $second" "$tmp/out.txt"
  else
    echo "  skipped: SecondHost is empty, no third address to leave out"
  fi
  { printf '%s\n' "$pins" "$second"; printf '%s\n' "$settings" | grep -v '^relay-v'; printf '%s\n' "$verbs"; printf '%s\n' "$markers"; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper built for an older release tag (no PinnedRelayRelease): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the setting" grep -q "missing the release setting relay-v" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf 'tag_tried\n'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before wave 2 (no keep-fip-id): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -q "has no keep-fip-id" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf 'tag_tried\nkeep-fip-id\n'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before wave 3 (no hello-name): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -q "has no hello-name" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers" | grep -vx 'daal-uses'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before server visibility (no daal-uses): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -q "has no daal-uses" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers" | grep -v '^refused: this device'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before the server-visibility review fixes: refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -qF "has no refused: this device still holds this address" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers" | grep -vx 'ipv4_kept'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before the recycled-address fix (no ipv4_kept): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -q "has no ipv4_kept" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers" | grep -vx 'server_already_gone'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper from before the server-visibility walk fixes (no server_already_gone): refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -q "has no server_already_gone" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs"; printf '%s\n' "$markers" | grep -v '^reprovision: could not delete'; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper whose rebuild leaves the old server's firewall: refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the marker" grep -qF "has no reprovision: could not delete the old server's firewall" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs" | grep -vx 'account-delete-server'; printf '%s\n' "$markers"; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper without the account-delete-server verb: refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the verb" grep -q "no verb account-delete-server" "$tmp/out.txt"
  { printf '%s\n' "$pins" "$settings" "$second"; printf '%s\n' "$verbs" | grep -vx 'users-share-links'; printf '%s\n' "$markers"; } > "$L/h/arm64-v8a/libdaal_deploy.so"
  expect fail "a helper without the users-share-links verb: refused" \
    env OUT_DIR="$L/h" bash "$ROOT/tools/check-deploy-so-manifest.sh"
  expect ok   "  ... and it names the verb" grep -q "no verb users-share-links" "$tmp/out.txt"

  # The check words (C-07). A text stand-in for an engine: the wave 1
  # marker and the two current lists, as go:embed stores them. nm and
  # readelf cannot read it, so the export and page checks are skipped
  # and only the markers decide.
  local en="$ROOT/bundle/go/publisher/wordlists/en-2048.txt" fa="$ROOT/bundle/go/publisher/wordlists/fa-2048.txt"
  mkdir -p "$L/w/arm64-v8a"
  printf 'sign-freshness\n' > "$L/w/arm64-v8a/libdaal_deploy.so"
  { printf 'pointer layer is retired\n'; cat "$en" "$fa"; } > "$L/w/arm64-v8a/libdaalcore.so"
  expect ok   "an engine that holds both current check-word lists: passes" \
    env OUT_DIR="$L/w" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-android-so-manifest.sh"
  expect ok   "  ... and the in-APK test agrees" engine_has_words "$L/w/arm64-v8a/libdaalcore.so" "$en"
  # One word changed in the middle of the English list: an engine built
  # from another list.
  { printf 'pointer layer is retired\n'; sed '1001s/.*/notaword/' "$en"; cat "$fa"; } > "$L/w/arm64-v8a/libdaalcore.so"
  expect fail "an engine with another English list: refused" \
    env OUT_DIR="$L/w" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-android-so-manifest.sh"
  expect ok   "  ... and it names the list" grep -q "does not hold the current check-word list en-2048.txt" "$tmp/out.txt"
  expect fail "  ... and the in-APK test refuses it too" engine_has_words "$L/w/arm64-v8a/libdaalcore.so" "$en"
  # A revised list: one early word struck and a new last word. Lines
  # 1000-1003 of it are the old lines 1001-1004, so a check on a few
  # neighbours would call the old engine current (W-3).
  { sed '5d' "$en"; printf 'zzznewword\n'; } > "$tmp/en-revised.txt"
  { printf 'pointer layer is retired\n'; cat "$en" "$fa"; } > "$L/w/arm64-v8a/libdaalcore.so"
  expect fail "an engine with the list from before one early word changed: refused" \
    engine_has_words "$L/w/arm64-v8a/libdaalcore.so" "$tmp/en-revised.txt"
  { printf 'pointer layer is retired\n'; sed '2s/.*/notaword/' "$en"; cat "$fa"; } > "$L/w/arm64-v8a/libdaalcore.so"
  expect fail "an engine whose English list differs in one early word: refused" \
    env OUT_DIR="$L/w" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-android-so-manifest.sh"
  expect ok   "  ... and it names the list" grep -q "does not hold the current check-word list en-2048.txt" "$tmp/out.txt"
  { printf 'pointer layer is retired\n'; cat "$en"; } > "$L/w/arm64-v8a/libdaalcore.so"
  expect fail "an engine with no Persian list: refused" \
    env OUT_DIR="$L/w" DAAL_ANDROID_ABIS=arm64-v8a bash "$ROOT/tools/check-android-so-manifest.sh"
  expect ok   "  ... and it names the list" grep -q "does not hold the current check-word list fa-2048.txt" "$tmp/out.txt"
  if [ -f "$JNILIBS/arm64-v8a/libdaalcore.so" ]; then
    if engine_has_words "$JNILIBS/arm64-v8a/libdaalcore.so" "$en"; then
      echo "  note: the staged arm64 engine holds the current English list"
    else
      echo "  note: the staged arm64 engine does NOT hold the current English list (stale until the next build)"
    fi
  fi

  # Unshipped ABI folders are moved out of jniLibs (C-06).
  local G="$tmp/gen-abis"
  mkdir -p "$G/app/src/main/jniLibs/arm64-v8a" "$G/app/src/main/jniLibs/armeabi-v7a" \
           "$G/app/src/main/jniLibs/x86_64" "$G/app/src/main/jniLibs/x86"
  touch "$G/app/src/main/jniLibs/x86_64/libcronet.so" "$G/app/src/main/jniLibs/arm64-v8a/libdaalcore.so"
  expect ok   "set aside the ABIs no APK ships" set_aside_unshipped_abis "$G/app/src/main/jniLibs"
  expect ok   "  ... x86 and x86_64 are out of jniLibs" \
    bash -c "[ ! -e '$G/app/src/main/jniLibs/x86_64' ] && [ ! -e '$G/app/src/main/jniLibs/x86' ]"
  expect ok   "  ... kept beside it, libcronet.so too" test -f "$G/jniLibs-not-shipped/x86_64/libcronet.so"
  expect ok   "  ... arm64 and arm32 stay" \
    bash -c "[ -f '$G/app/src/main/jniLibs/arm64-v8a/libdaalcore.so' ] && [ -d '$G/app/src/main/jniLibs/armeabi-v7a' ]"

  # Old APKs where the old steps picked them up are named (C-13).
  mkdir -p "$G/app/build/outputs/apk/universal/release"
  touch "$G/app/build/outputs/apk/universal/release/app-universal-release.apk"
  expect ok   "an old APK in the Gradle output: warned about" bash -c "GEN='$G'; $(declare -f warn warn_old_apks); TAG='$TAG'; ROOT='$tmp'; warn_old_apks"
  expect ok   "  ... by name" grep -q "app-universal-release.apk" "$tmp/out.txt"

  echo "-- odds and ends"
  # A-10: one line per missing thing.
  tools_missing() {
    ANDROID_HOME=/nonexistent-sdk JAVA_HOME=/nonexistent-jdk ANDROID_NDK_HOME=/nonexistent-ndk check_tools
  }
  expect fail "missing tools: refused" tools_missing
  expect ok   "  ... one line each, none run together" \
    bash -c "[ \$(grep -c '^\[build-apk\] missing: ' '$tmp/out.txt') -ge 4 ] && ! grep -q 'missing: .*missing:' '$tmp/out.txt'"
  # A-07, APK-ENV-LEAK: the variables the library scripts and patches
  # read are cleared, every one of them.
  local leak="OUT_DIR MANIFEST APP_GRADLE FILE_PATHS APP_DIR MAIN_ACTIVITY DAAL_KEYSTORE PROGUARD_KEEP DAAL_NAIVE CRONET_LIB_DIR ANDROID_API_LEVEL DAAL_ENGINE_RES_DIR" v envset=() unsetset=""
  for v in $leak; do envset+=("$v=/nowhere"); unsetset="$unsetset\${$v+x}"; done
  expect ok   "the twelve build variables from the caller are cleared ($leak)" \
    env "${envset[@]}" \
    bash -c "source <(sed -n '1,/^unset OUT_DIR/p' '$SELF') && [ -z \"$unsetset\" ]"
  expect ok   "  ... and a name missing from the unset line would be seen" \
    env DAAL_NAIVE=0 bash -c "source <(sed -n '1,/^unset OUT_DIR/p' '$SELF' | sed 's/ DAAL_NAIVE//') && [ -n \"\${DAAL_NAIVE+x}\" ]"
  # A-05: a second run waits for no one: it stops with a clear line.
  mkdir -p "$tmp/lockroot"
  # A pre-push hook in a git worktree exports an absolute GIT_DIR, which
  # would point take_build_lock at the repository's lock, not lockroot's.
  expect fail "a second build while one holds the build lock: refused" \
    env -u GIT_DIR -u GIT_WORK_TREE flock -n "$tmp/lockroot/.build-apk.lock" bash -c "$(declare -f say die take_build_lock); TAG='$TAG'; ROOT='$tmp/lockroot'; take_build_lock"
  expect ok   "  ... and it says why" grep -q "another run of tools/release/build-apk.sh is building now" "$tmp/out.txt"
  expect ok   "with the lock free: taken" \
    env -u GIT_DIR -u GIT_WORK_TREE bash -c "$(declare -f say die take_build_lock); TAG='$TAG'; ROOT='$tmp/lockroot'; take_build_lock"
  # APK-SMALL: with no flock on the machine it says that, not "another run".
  mkdir -p "$tmp/noflock-bin"
  expect fail "no flock installed: refused" \
    env -u GIT_DIR -u GIT_WORK_TREE PATH="$tmp/noflock-bin" "$BASH" -c "$(declare -f say die take_build_lock); TAG='$TAG'; ROOT='$tmp/lockroot'; take_build_lock"
  expect ok   "  ... and it says flock is missing, not that another run is building" \
    bash -c "grep -q 'flock is not installed' '$tmp/out.txt' && ! grep -q 'another run' '$tmp/out.txt'"
  # A-06: Gradle's APKs of this run are deleted, whatever happened.
  mkdir -p "$tmp/out-apk/arm64/release"
  touch "$tmp/out-apk/arm64/release/app-arm64-release.apk" "$tmp/out-apk/arm64/release/app-arm64-release-unsigned.apk"
  del_apks() { DELETE_APK_DIRS=("$tmp/out-apk/arm64/release"); delete_gradle_apks; ! compgen -G "$tmp/out-apk/arm64/release/*.apk" >/dev/null; }
  expect ok   "Gradle's APKs of the run are deleted" del_apks

  echo "-- builder folder names in the app library"
  local R="$tmp/remap"
  mkdir -p "$R"
  write_rustc_remap "$R/wrap"
  printf '#!/bin/sh\nfor a in "$@"; do printf "%%s\\n" "$a"; done\n' >"$R/fake-rustc"
  printf '#!/bin/sh\necho next-wrapper\nexec "$@"\n' >"$R/next"
  chmod 755 "$R/fake-rustc" "$R/next"
  remap_env() { env DAAL_REMAP_HOME=/h/me DAAL_REMAP_CARGO=/h/me/.cargo DAAL_REMAP_ROOT="/h/me/my proj" "$@"; }
  expect ok   "the wrapper adds the rewrites to a compile, project folder last" \
    bash -c "$(declare -f remap_env); remap_env '$R/wrap' '$R/fake-rustc' --crate-name x src/lib.rs | tail -3 | tr '\n' '|' | grep -qxF -- '--remap-path-prefix=/h/me=/home/builder|--remap-path-prefix=/h/me/.cargo=/cargo|--remap-path-prefix=/h/me/my proj=/daal|'"
  expect ok   "  ... and leaves a version query alone" \
    bash -c "$(declare -f remap_env); [ \"\$(remap_env '$R/wrap' '$R/fake-rustc' -vV)\" = '-vV' ]"
  expect ok   "  ... and still runs a wrapper the caller had set" \
    bash -c "$(declare -f remap_env); remap_env DAAL_REMAP_NEXT='$R/next' '$R/wrap' '$R/fake-rustc' --crate-name x | head -1 | grep -qx next-wrapper"
  printf 'x\0%s/.cargo/registry/src/index.crates.io-1/serde-1/src/de.rs\0y' "$HOME" >"$R/home.so"
  printf 'x\0%s/client-shell/tauri/daal-wizard/src/keystore.rs\0y' "$ROOT" >"$R/root.so"
  printf 'x\0/home/builder/.cargo/registry/src/a.rs\0/cargo/registry/src/b.rs\0/daal/client-shell/tauri/daal-wizard/src/keystore.rs\0y' >"$R/clean.so"
  expect ok   "a library with the home folder in it is caught" lib_names_builder "$R/home.so"
  expect ok   "a library with the project folder in it is caught" lib_names_builder "$R/root.so"
  expect fail "a library with only rewritten folders passes" lib_names_builder "$R/clean.so"
  # The rewrite on a real compile, when rustc is here.
  if command -v rustc >/dev/null 2>&1; then
    mkdir -p "$R/proj"
    printf '#[no_mangle]\npub extern "C" fn daal_remap_test(x: u32) -> u32 { if x > 5 { panic!("big") } x }\n' >"$R/proj/lib.rs"
    remap_real() { # <wrapper or empty> <out>
      local w=() ; [ -n "$1" ] && w=("$1")
      env DAAL_REMAP_HOME="$HOME" DAAL_REMAP_CARGO="${CARGO_HOME:-$HOME/.cargo}" DAAL_REMAP_ROOT="$R/proj" \
        "${w[@]}" rustc --crate-name remaptest --crate-type cdylib -O "$R/proj/lib.rs" -o "$2"
    }
    expect ok   "rustc alone writes the project folder into the library" \
      bash -c "$(declare -f remap_real); R='$R'; remap_real '' '$R/plain.so' && grep -a -q -F '$R/proj/' '$R/plain.so'"
    expect ok   "  ... and through the wrapper it does not" \
      bash -c "$(declare -f remap_real); R='$R'; remap_real '$R/wrap' '$R/wrapped.so' && ! grep -a -q -F '$R/proj/' '$R/wrapped.so' && grep -a -q -F '/daal/lib.rs' '$R/wrapped.so'"
  else
    echo "  (rustc not found: the real compile test did not run)"
  fi
  # A build folder from before the wrapper is deleted once, then kept.
  mkdir -p "$R/target/aarch64-linux-android/release" "$R/target/armv7-linux-androideabi/release"
  touch "$R/target/aarch64-linux-android/release/old.so"
  : >"$R/target/armv7-linux-androideabi/release/$REMAP_STAMP"
  touch "$R/target/armv7-linux-androideabi/release/kept.so"
  expect ok   "a build folder from before the wrapper is deleted, a marked one is kept" \
    bash -c "$(declare -f say fresh_rust_build_dirs); TAG='$TAG'; REMAP_STAMP='$REMAP_STAMP'; fresh_rust_build_dirs '$R/target' aarch64-linux-android armv7-linux-androideabi x86_64-linux-android \
      && [ ! -e '$R/target/aarch64-linux-android/release/old.so' ] && [ -e '$R/target/armv7-linux-androideabi/release/kept.so' ] \
      && [ -f '$R/target/aarch64-linux-android/release/$REMAP_STAMP' ] && [ -f '$R/target/x86_64-linux-android/release/$REMAP_STAMP' ]"
  expect ok   "triples of the two targets" bash -c "$(declare -f die target_triple); [ \"\$(target_triple aarch64) \$(target_triple armv7)\" = 'aarch64-linux-android armv7-linux-androideabi' ]"

  echo "-- field-test sentinel (specs/field-test-v1.md §9)"
  local F="$tmp/ft"
  mkdir -p "$F"
  # mkapk <apk> <entry>=<content> ...: a zip standing in for an APK.
  mkapk() {
    python3 - "$@" <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "w") as z:
    for a in sys.argv[2:]:
        name, _, body = a.partition("=")
        z.writestr(name, body)
PY
  }
  local S="daal-fieldtest-compiled-v1" FTF
  FTF="$(declare -f check_field_test_sentinel); FT_SENTINEL='$S'; SCRATCH='$F'"
  mkapk "$F/ft-ok.apk" "lib/arm64-v8a/libdaalcore.so=x${S}y" "lib/arm64-v8a/libdaal_deploy.so=z"
  mkapk "$F/ft-half.apk" "lib/arm64-v8a/libdaalcore.so=x${S}y" "assets/resources/libdaalcore.so=release"
  mkapk "$F/rel-ok.apk" "lib/arm64-v8a/libdaalcore.so=release engine" "lib/arm64-v8a/libdaal_deploy.so=${S}"
  mkapk "$F/rel-ft.apk" "lib/arm64-v8a/libdaalcore.so=x${S}y"
  mkapk "$F/rel-ft-asset.apk" "lib/arm64-v8a/libdaalcore.so=release" "assets/resources/libdaalcore.so=${S}"
  mkapk "$F/none.apk" "lib/arm64-v8a/libdaal_deploy.so=z"
  expect ok   "a field-test APK whose every engine carries the sentinel passes" bash -c "$FTF; check_field_test_sentinel '$F/ft-ok.apk' 1"
  expect fail "a field-test APK with one engine without the sentinel is refused" bash -c "$FTF; check_field_test_sentinel '$F/ft-half.apk' 1"
  expect ok   "  ... and it names that engine" grep -q "assets/resources/libdaalcore.so" "$tmp/out.txt"
  expect fail "a field-test APK built from release engines is refused" bash -c "$FTF; check_field_test_sentinel '$F/rel-ok.apk' 1"
  expect ok   "a release APK without the sentinel passes (another library's copy does not count)" bash -c "$FTF; check_field_test_sentinel '$F/rel-ok.apk' 0"
  expect fail "a release APK whose engine carries the sentinel is refused" bash -c "$FTF; check_field_test_sentinel '$F/rel-ft.apk' 0"
  expect ok   "  ... and it says the field test is compiled in" grep -q "test mode compiled in" "$tmp/out.txt"
  expect fail "a release APK with the sentinel in any engine copy is refused" bash -c "$FTF; check_field_test_sentinel '$F/rel-ft-asset.apk' 0"
  expect fail "an APK with no engine at all is refused (release)" bash -c "$FTF; check_field_test_sentinel '$F/none.apk' 0"
  expect fail "an APK with no engine at all is refused (field test)" bash -c "$FTF; check_field_test_sentinel '$F/none.apk' 1"
  expect ok   "file name: a field-test build ends in -ft-<label>" bash -c "$(declare -f apk_file_name); [ \"\$(apk_file_name 0.3.0 676b630 0 1 arm64)\" = daal-0.3.0-676b630-ft-arm64.apk ]"
  expect ok   "file name: a release build has no -ft" bash -c "$(declare -f apk_file_name); [ \"\$(apk_file_name 0.3.0 676b630-dirty 1 0 arm32)\" = daal-0.3.0-676b630-dirty-test-arm32.apk ]"
  expect ok   "DAAL_FIELD_TEST is read once and not left in the environment of the steps" bash -c "[ -z \"\${DAAL_FIELD_TEST+x}\" ]"
  expect ok   "only DAAL_FIELD_TEST=1 asks for a field-test build" bash -c "$(declare -f field_test_wanted); for v in '' 0 yes true ' 1' 11 on; do [ \"\$(field_test_wanted \"\$v\")\" = 0 ] || exit 1; done; [ \"\$(field_test_wanted 1)\" = 1 ]"
  expect ok   "the engine step is handed DAAL_FIELD_TEST explicitly" grep -qF 'DAAL_FIELD_TEST="$FIELD_TEST" bash "$ROOT/tools/build-engine-android.sh"' "$SELF"
  expect ok   "the engine build defaults to nofieldtest" grep -qF 'TAGS="$TAGS,nofieldtest"' "$ROOT/tools/build-engine-android.sh"
  expect ok   "the field-test engine is stamped with the app version and commit" grep -qF 'fieldtest.buildAppCommit=$ft_commit' "$ROOT/tools/build-engine-android.sh"

  echo "-- targets"
  expect ok "arm64 -> arm64-v8a, flavor arm64, file arm64" bash -c "$(declare -f die target_abi target_flavor target_label); [ \"\$(target_abi aarch64) \$(target_flavor aarch64) \$(target_label aarch64)\" = 'arm64-v8a arm64 arm64' ]"
  expect ok "armv7 -> armeabi-v7a, flavor arm, file arm32" bash -c "$(declare -f die target_abi target_flavor target_label); [ \"\$(target_abi armv7) \$(target_flavor armv7) \$(target_label armv7)\" = 'armeabi-v7a arm arm32' ]"

  echo
  echo "self-test: $pass ok, $failn wrong"
  [ "$failn" -eq 0 ]
}

# ---- main ----------------------------------------------------------------

main() {
  local mode=release
  while [ $# -gt 0 ]; do
    case "$1" in
      --dry-run) mode=dry-run ;;
      --compile-only) mode=compile-only ;;
      --self-test) mode=self-test ;;
      --out) shift; [ $# -gt 0 ] || { usage >&2; exit 2; }; OUT_DIR_APK="$1" ;;
      -h|--help) usage; exit 0 ;;
      *) echo "unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
    shift
  done
  make_scratch
  trap on_exit EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'exit 129' HUP
  case "$mode" in
    dry-run)
      read_keystore_inputs
      run_dry ;;
    self-test) self_test ;;
    *) run_build "$mode" ;;
  esac
}

main "$@"
