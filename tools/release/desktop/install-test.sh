#!/usr/bin/env bash
# tools/release/desktop/install-test.sh: install the Linux packages the
# release script made into a fresh distribution container, check what
# landed, run the `daal` command, then remove the package and check that
# nothing of it is left. specs/desktop-packaging-v1.md M3.4, M3.5, M5.
#
#   tools/release/desktop/install-test.sh <dir> [image...]
#
# <dir> holds Daal_<v>_amd64.deb and Daal_<v>_amd64.AppImage (for example
# dist-release/desktop/<v>/linux). Images default to ubuntu:22.04 (the
# floor), plus ubuntu:24.04 when that image is already on this machine
# (it is never pulled here). The container runs as root, with network
# for apt (the package's dependencies); the packages are mounted read-only
# and nothing is written outside the container. Through tools/heavy.sh.
#
# What it checks, per image:
#   1. apt-get install ./Daal_*.deb resolves every dependency.
#   2. The files: the three programs (daal-desktop, daal, the publisher
#      helper daal-deploy), the engine and Cronet once each, the menu
#      entry (desktop-file-validate clean), hicolor icons 16-512 and the
#      scalable one, the MIME XML, the systemd user unit (not enabled).
#   3. MIME: *.sbp and *.sbpx by name and an .sbpx by its magic alone are
#      Daal's types, and Daal.desktop is their default application.
#   4. `daal-deploy users-unpack-sbpx -h` (0: the .sbpx verb is there),
#      a seal and unseal round trip with a test key pair through the
#      installed helper (the bytes come back, a wrong key is refused),
#      `daal --help` (0), `daal status` with nothing running (3),
#      `daal-desktop status` (dispatched to daal, 3), `daal address` (3),
#      and a headless `daal run`: status --json (0), `daal address` (6:
#      no keyring in the container), quit (0). No route exists, so
#      nothing connects anywhere.
#   5. The AppImage: --appimage-extract, the same programs and engine
#      inside; `--appimage-extract-and-run status` (3).
#   6. apt-get purge: none of the package's files is left, nothing named
#      daal is left under /usr, and the MIME types are gone again.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)"
ME="install-test"
die() { echo "$ME: FATAL: $*" >&2; exit 1; }

dir="${1:?usage: install-test.sh <dir with the .deb and .AppImage> [image...]}"
shift
dir="$(cd "$dir" && pwd -P)"
ls "$dir"/*.deb >/dev/null 2>&1 || die "no .deb in $dir"
ls "$dir"/*.AppImage >/dev/null 2>&1 || die "no .AppImage in $dir"

images=("$@")
if [[ ${#images[@]} -eq 0 ]]; then
  images=(ubuntu:22.04)
  if docker image inspect ubuntu:24.04 >/dev/null 2>&1; then images+=(ubuntu:24.04); fi
fi
for img in "${images[@]}"; do
  docker image inspect "$img" >/dev/null 2>&1 || die "$img is not on this machine (this script never pulls an image)"
done

if [[ -z "${DAAL_HEAVY_JOB:-}" ]]; then
  exec "$ROOT/tools/heavy.sh" "$0" "$dir" "${images[@]}"
fi

# The checks that run inside each container (bash, as root).
inner="$(cat <<'IN'
set -uo pipefail
fail=0
ok()  { echo "  ok: $*"; }
bad() { echo "  FAILED: $*"; fail=1; }
step() { echo "-- $*"; }
want_rc() { # <rc> <label> <cmd...>
  local want="$1" label="$2"; shift 2
  local out got
  out="$("$@" 2>&1)"; got=$?
  if [ "$got" = "$want" ]; then ok "$label (exit $got): $(printf '%s' "$out" | head -n1)"
  else bad "$label: exit $got, want $want; output: $(printf '%s' "$out" | head -n3 | tr '\n' ' ')"; fi
}

. /etc/os-release; echo "image: $PRETTY_NAME, $(ldd --version | head -n1)"
deb="$(ls /pkg/*.deb | head -n1)"
app="$(ls /pkg/*.AppImage | head -n1)"
pkg="$(dpkg-deb -f "$deb" Package)"

step "1. apt-get install ./$(basename "$deb")"
apt-get update -qq >/dev/null
# What a desktop has, so the triggers that rebuild the MIME, menu and icon
# caches run as they would there. Not dependencies of Daal.
apt-get install -y -qq desktop-file-utils shared-mime-info libgtk-3-bin >/dev/null 2>&1 || bad "the desktop tools did not install"
find /usr -xdev | sort > /tmp/usr-before
cp "$deb" /tmp/
if apt-get install -y -qq "/tmp/$(basename "$deb")" > /tmp/apt.log 2>&1; then
  ok "installed $pkg $(dpkg-query -W -f '${Version}' "$pkg")"
else
  tail -n 20 /tmp/apt.log; bad "apt-get install"; echo "FAIL"; exit 1
fi
dpkg -L "$pkg" | sort > /tmp/files

step "2. files"
for f in /usr/bin/daal-desktop /usr/bin/daal /usr/bin/daal-deploy /usr/lib/Daal/resources/libdaalcore.so /usr/lib/Daal/resources/libcronet.so \
         /usr/share/applications/Daal.desktop /usr/share/mime/packages/org.daal.desktop.xml \
         /usr/lib/systemd/user/daal.service /usr/share/icons/hicolor/scalable/apps/daal-desktop.svg; do
  [ -f "$f" ] && ok "$f" || bad "missing $f"
done
for s in 16 24 32 48 64 128 256 512; do
  [ -f "/usr/share/icons/hicolor/${s}x${s}/apps/daal-desktop.png" ] || bad "no ${s}x${s} icon"
done
ok "hicolor icons: $(ls -d /usr/share/icons/hicolor/*/apps/daal-desktop.* | sed 's|/usr/share/icons/hicolor/||; s|/apps/.*||' | sort -V | tr '\n' ' ')"
if grep -q '@2' /tmp/files; then bad "an @2 icon folder (a 2x icon under a wrong size)"; fi
[ "$(grep -c 'libdaalcore.so$' /tmp/files)" = 1 ] || bad "libdaalcore.so is not there exactly once"
[ "$(grep -c 'libcronet.so$' /tmp/files)" = 1 ] || bad "libcronet.so is not there exactly once"
if desktop-file-validate /usr/share/applications/Daal.desktop; then ok "desktop-file-validate: clean"; else bad "desktop-file-validate"; fi
grep -qx 'Categories=Network;' /usr/share/applications/Daal.desktop || bad "Categories is not Network;"
grep -qx 'StartupWMClass=daal-desktop' /usr/share/applications/Daal.desktop || bad "StartupWMClass is not daal-desktop"
grep -qx 'Exec=daal-desktop %f' /usr/share/applications/Daal.desktop || bad "Exec does not pass the file (%f)"
if grep -q '^Comment' /usr/share/applications/Daal.desktop; then bad "the menu entry has a Comment (D20)"; fi
echo "  Daal.desktop:"; sed 's/^/    /' /usr/share/applications/Daal.desktop
if find / -xdev -path '*systemd/user/*.wants/*daal*' 2>/dev/null | grep -q .; then bad "the user unit is enabled"; fi
[ -f /usr/share/icons/hicolor/icon-theme.cache ] && ok "icon cache rebuilt by the trigger" || echo "  note: no hicolor icon cache"

step "3. MIME"
cd /tmp
printf 'PK\005\006\0\0\0\0\0\0\0\0\0\0\0\0\0\0\0\0' > x.sbp
printf 'DSBP\0\001age-encryption.org/v1\n' > x.sbpx
cp x.sbpx noextension
cp x.sbp x.zip
for pair in "x.sbp application/vnd.daal.sbp" "x.sbpx application/vnd.daal.sbpx" \
            "noextension application/vnd.daal.sbpx" "x.zip application/zip"; do
  set -- $pair
  got="$(XDG_CURRENT_DESKTOP=GNOME xdg-mime query filetype "$1" 2>/dev/null)"
  [ "$got" = "$2" ] && ok "xdg-mime: $1 -> $got" || bad "xdg-mime: $1 -> '$got', want $2"
done
for t in sbp sbpx; do
  f="/usr/share/mime/application/vnd.daal.$t.xml"
  if grep -qF '<comment>Daal file</comment>' "$f" 2>/dev/null && grep -qF '<comment xml:lang="fa">فایل دال</comment>' "$f"; then
    ok "MIME database: vnd.daal.$t is \"Daal file\" / «فایل دال»"
  else
    bad "MIME database: no en/fa name for vnd.daal.$t"
  fi
done
for t in application/vnd.daal.sbp application/vnd.daal.sbpx; do
  got="$(XDG_CURRENT_DESKTOP=GNOME xdg-mime query default "$t" 2>/dev/null)"
  [ "$got" = "Daal.desktop" ] && ok "default for $t: $got" || bad "default for $t: '$got'"
done

step "4. the daal command"
export XDG_RUNTIME_DIR=/tmp/run; mkdir -p -m 0700 $XDG_RUNTIME_DIR
want_rc 0 "daal-deploy users-unpack-sbpx -h (the .sbpx verb)" daal-deploy users-unpack-sbpx -h
# The shipped helper really unseals: seal step 3's fixture .sbp to a test
# X25519 pair (RFC 7748 section 6.1, Alice's keys; never a real key), open
# it with the private half on stdin as the app does, compare.
rt_priv=77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a
rt_pub=8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a
want_rc 0 "daal-deploy users-pack-sbpx (test key)" daal-deploy users-pack-sbpx --in /tmp/x.sbp --recipient-pub-hex "$rt_pub" --out /tmp/rt.sbpx
if printf '%s' "$rt_priv" | daal-deploy users-unpack-sbpx --in /tmp/rt.sbpx --out /tmp/rt.sbp >/dev/null 2>&1 \
   && cmp -s /tmp/x.sbp /tmp/rt.sbp; then
  ok "daal-deploy users-unpack-sbpx: the sealed fixture opens to the same bytes"
else
  bad "daal-deploy users-unpack-sbpx: the round trip failed"
fi
if printf '%s' "${rt_priv%?}0" | daal-deploy users-unpack-sbpx --in /tmp/rt.sbpx --out /tmp/rt-wrong.sbp >/dev/null 2>&1; then
  bad "daal-deploy users-unpack-sbpx opened the file with the wrong key"
else
  ok "daal-deploy users-unpack-sbpx: the wrong key is refused"
fi
rm -f /tmp/rt.sbpx /tmp/rt.sbp /tmp/rt-wrong.sbp
want_rc 0 "daal --help" daal --help
want_rc 3 "daal status (nothing running)" daal status
want_rc 3 "daal-desktop status (dispatched)" daal-desktop status
want_rc 3 "daal address (nothing running; nothing is started)" daal address
daal run --no-connect > /tmp/run.log 2>&1 &
runpid=$!
for i in $(seq 1 100); do daal status --no-start >/dev/null 2>&1 && break; sleep 0.2; done
want_rc 0 "daal status --json (daal run)" daal --json status
want_rc 0 "daal version (daal run)" daal version
# No session bus and no keyring in the container: the address cannot be
# kept here, so `daal address` says so (6) and makes none.
want_rc 6 "daal address (daal run, no keyring here)" daal address
want_rc 0 "daal quit" daal quit
for i in $(seq 1 50); do kill -0 $runpid 2>/dev/null || break; sleep 0.2; done
if kill -0 $runpid 2>/dev/null; then bad "daal run did not end after quit"; kill $runpid; else wait $runpid; r=$?; [ $r = 0 ] && ok "daal run ended (0)" || bad "daal run ended $r"; fi
echo "  daal run said:"; sed 's/^/    /' /tmp/run.log | head -n 20

step "5. AppImage $(basename "$app")"
mkdir -p /tmp/ai && cd /tmp/ai && cp "$app" ./Daal.AppImage && chmod +x Daal.AppImage
./Daal.AppImage --appimage-extract >/dev/null 2>&1 || bad "--appimage-extract"
r=squashfs-root
for f in usr/bin/daal-desktop usr/bin/daal usr/bin/daal-deploy usr/lib/Daal/resources/libdaalcore.so usr/lib/Daal/resources/libcronet.so; do
  [ -f "$r/$f" ] && ok "AppImage: $f" || bad "AppImage: missing $f"
done
[ "$(find $r -name libdaalcore.so | wc -l)" = 1 ] || bad "AppImage: libdaalcore.so not exactly once"
ls $r/usr/lib/libayatana-appindicator3.so.1 >/dev/null 2>&1 && ok "AppImage: libayatana-appindicator3.so.1 inside" || bad "AppImage: no libayatana-appindicator3.so.1"
for d in $r/*.desktop; do desktop-file-validate "$d" && ok "AppImage: $(basename "$d") validates" || bad "AppImage: $(basename "$d")"; done
cmp -s $r/usr/lib/Daal/resources/libdaalcore.so /usr/lib/Daal/resources/libdaalcore.so && ok "AppImage: same engine as the deb" || bad "AppImage: the engine differs from the deb's"
want_rc 3 "AppImage --appimage-extract-and-run status" ./Daal.AppImage --appimage-extract-and-run status
cd /tmp && rm -rf /tmp/ai

step "6. apt-get purge $pkg"
apt-get purge -y -qq "$pkg" >/dev/null 2>&1 || bad "apt-get purge"
left=0
while IFS= read -r f; do
  [ -f "$f" ] || [ -L "$f" ] || continue
  grep -qxF "$f" /tmp/usr-before && continue
  echo "    left: $f"; left=1
done < /tmp/files
[ $left = 0 ] && ok "none of the package's files is left" || bad "files left after purge"
extra="$(find /usr -xdev -iname '*daal*' 2>/dev/null)"
[ -z "$extra" ] && ok "nothing named daal under /usr" || { bad "left under /usr:"; echo "$extra" | sed 's/^/    /'; }
got="$(XDG_CURRENT_DESKTOP=GNOME xdg-mime query filetype /tmp/x.sbpx 2>/dev/null)"
[ "$got" != application/vnd.daal.sbpx ] && ok "after purge, x.sbpx is '$got'" || bad "the MIME type outlived the package"

[ $fail = 0 ] && echo "PASS" || echo "FAIL"
exit $fail
IN
)"

logs="${DAAL_DESKTOP_CACHE:-$HOME/.cache/daal-desktop-build}/logs"
mkdir -p "$logs"
rc=0
for img in "${images[@]}"; do
  echo "$ME: ==== $img ====" >&2
  log="$logs/install-test-${img//[:\/]/-}.log"
  printf '%s\n' "$inner" | docker run --rm -i --memory 3g --memory-swap 3g \
       -v "$dir:/pkg:ro" -e DEBIAN_FRONTEND=noninteractive \
       "$img" bash -s 2>&1 | tee "$log" || true
  # The script ends with PASS or FAIL; no such last line (it did not run
  # to the end) is a failure too.
  if [ "$(tail -n1 "$log")" = PASS ]; then
    echo "$ME: $img: PASS ($log)" >&2
  else
    echo "$ME: $img: FAIL ($log)" >&2; rc=1
  fi
done
exit $rc
