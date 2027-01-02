#!/usr/bin/env bash
# tools/release/desktop/in-container.sh: the steps tools/release/build-desktop.sh
# runs INSIDE daal-desktop-build:jammy. Not meant to be run by hand.
#
#   in-container.sh fetch [--update-pins]
#                                       network: cargo fetch (both targets), npm ci,
#                                       then fetch-appimage-tools
#   in-container.sh fetch-appimage-tools [--update-pins]
#                                       network: the AppImage bundler's tools into
#                                       its cache, checked against tools.sha256
#   in-container.sh fetch-windows-tools [--update-pins]
#                                       network: nsis_tauri_utils.dll (GitHub) and
#                                       the WebView2 bootstrapper and offline
#                                       installer (Microsoft) into the bundler's
#                                       cache, checked (SHA1 / Authenticode) and
#                                       pinned in tools.sha256
#   in-container.sh ui                  client-ui/dist, offline
#   in-container.sh engine <goos>       libdaalcore + libcronet into src-tauri/stage/<plat>/
#   in-container.sh cli                 the `daal` command (release) into src-tauri/binaries/
#   in-container.sh deploy <goos>       the publisher helper daal-deploy into src-tauri/binaries/
#   in-container.sh check-windows       cargo check, x86_64-pc-windows-gnu (spike S1; daal-cli too)
#   in-container.sh go-vet-windows      GOOS=windows go vet with the release tags
#   in-container.sh go-test <pkgs...>   go test (linux) for the given core packages
#   in-container.sh verify-tools [windows]
#                                       the bundler's downloaded tools match tools.sha256;
#                                       `windows`: the three Windows tools are there too
#   in-container.sh nsis-installers     both installers (small; full with the offline
#                                       WebView2) from the bundler's installer.nsi, with
#                                       the upgrade fix (M4.4, M4.6)
#   in-container.sh appimage-repack     the AppImage again with the engine as built (M3.5)
#   in-container.sh verify-linux <dir>  the deb, rpm and AppImage checks (M3.4-M3.6)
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

# The ELF files under a folder, one per line.
elf_files() {
  find "$1" -type f -print0 | while IFS= read -r -d '' f; do
    if file -b "$f" | has '^ELF'; then printf '%s\n' "$f"; fi
  done
}

# no_build_traces <file> <login>: the build machine's paths and login are
# not in the file (8-bit and UTF-16 strings). `/home/` counts only where
# a path starts (a URL such as https://…/home/privacy in a third-party
# library is no trace); our own binaries are held to any `/home/`.
no_build_traces() {
  local f="$1" user="$2" n enc pat
  n="$(basename "$f")"
  for enc in s l; do
    for pat in /work/ /src/client-shell; do
      if strings -a -e"$enc" "$f" | has -F -- "$pat"; then bad "$n contains '$pat' ($enc)"; fi
    done
    if strings -a -e"$enc" "$f" | has -E -- '(^|[[:space:]"'"'"'=:;(,])/home/'; then bad "$n contains a /home/ path ($enc)"; fi
    case "$n" in
      daal-desktop|daal-desktop.exe|daal|daal.exe|libdaalcore.so|libdaalcore.dll)
        if strings -a -e"$enc" "$f" | has -F -- /home/; then bad "$n contains '/home/' ($enc)"; fi ;;
    esac
    # The login as a whole word ("animation" must not count). A login
    # that is the app's own name says nothing; the paths above still do.
    if [ -n "$user" ] && [ "$user" != daal ] && strings -a -e"$enc" "$f" | has -wF -- "$user"; then bad "$n contains the build login ($enc)"; fi
  done
}

# authenticode_microsoft <file>: the file's primary Authenticode signature
# verifies (osslsigncode, PKCS7 + the file digest) up to a Microsoft root
# in tools/release/desktop/microsoft-roots.crt, its time stamp verifies up
# to one too, and the signer is Microsoft Corporation. The roots were
# exported from the offline Windows VM's own root store (no download) and
# are themselves pinned by SHA-256 below. Only the primary signature
# counts: the WebView2 bootstrapper also carries a second, self-signed
# "EdgeBuild" signature that holds its install tag.
MS_ROOTS="$SRC/tools/release/desktop/microsoft-roots.crt"
MS_ROOTS_SHA256="847DF6A78497943F27FC72EB93F9A637320A02B561D0A91B09E87A7807ED7C61 DF545BF919A2439C36983B54CDFC903DFA4F37D3996D8D84B4C31EEC6F3C163E"
ms_roots_ok() {
  local d got
  [ -f "$MS_ROOTS" ] || return 1
  d="$(mktemp -d)"
  awk -v d="$d" '/-----BEGIN CERTIFICATE-----/{n++; f = d "/" n ".pem"} f {print > f} /-----END CERTIFICATE-----/{close(f); f = ""}' "$MS_ROOTS"
  got="$(for c in "$d"/*.pem; do openssl x509 -in "$c" -noout -fingerprint -sha256 | sed 's/^.*=//; s/://g'; done)"
  rm -rf "$d"
  [ "$(echo $got)" = "$MS_ROOTS_SHA256" ]
}
authenticode_microsoft() {
  local f="$1" out sig0 cur calc subj
  if ! ms_roots_ok; then
    bad "tools/release/desktop/microsoft-roots.crt is missing or not the two pinned Microsoft roots"
    return
  fi
  out="$(osslsigncode verify -CAfile "$MS_ROOTS" -TSA-CAfile "$MS_ROOTS" -in "$f" 2>&1 || true)"
  sig0="$(printf '%s\n' "$out" | awk '/^Signature Index: /{s = ($3 == "0")} s')"
  cur="$(printf '%s\n' "$sig0" | sed -n 's/^Current message digest *: *//p' | head -n1)"
  calc="$(printf '%s\n' "$sig0" | sed -n 's/^Calculated message digest *: *//p' | head -n1)"
  subj="$(printf '%s\n' "$sig0" | awk '/Signer #0:/{s=1} s && /Subject:/{sub(/^[[:space:]]*Subject:[[:space:]]*/,""); print; exit}')"
  if [ -z "$sig0" ] || [ -z "$cur" ] || [ "$cur" != "$calc" ]; then
    bad "$(basename "$f"): no intact Authenticode signature"
  elif ! printf '%s\n' "$sig0" | has -x 'Signature verification: ok'; then
    bad "$(basename "$f"): its signature does not verify up to a pinned Microsoft root"
  elif ! printf '%s\n' "$sig0" | has -x 'Timestamp Server Signature verification: ok'; then
    bad "$(basename "$f"): its time stamp does not verify up to a pinned Microsoft root"
  elif [ "$subj" != "/C=US/ST=Washington/L=Redmond/O=Microsoft Corporation/CN=Microsoft Corporation" ]; then
    bad "$(basename "$f"): signed by '$subj', not Microsoft Corporation"
  fi
}

# offline_webview2_rel: the pinned WebView2 offline installer(s), path
# below the bundler's cache (x64/<GUID>/<file>), one per line.
offline_webview2_rel() {
  awk '$1 !~ /^#/ && $2 ~ /^x64\/[^\/]+\/MicrosoftEdgeWebView2RuntimeInstallerX64\.exe$/ {print $2}' \
    "$SRC/tools/release/desktop/tools.sha256"
}

# deploy_checks <file>: daal-deploy as built is what the app expects: a
# static ELF with no program interpreter, or a PE for the Windows GUI
# subsystem importing only kernel32.dll. Prints what fails; 1 on a failure.
deploy_checks() {
  local f="$1" r=0 imports
  case "$(file -b "$f")" in
    ELF*)
      file -b "$f" | has 'statically linked' || { echo "in-container: CHECK FAILED: $(basename "$f") is not statically linked" >&2; r=1; }
      if readelf -lW "$f" | has INTERP; then echo "in-container: CHECK FAILED: $(basename "$f") has a program interpreter" >&2; r=1; fi ;;
    PE32+*)
      imports="$(x86_64-w64-mingw32-objdump -p "$f" | awk '/DLL Name:/ {print $3}' | tr 'A-Z' 'a-z' | sort -u)"
      [ "$(echo $imports)" = kernel32.dll ] || { echo "in-container: CHECK FAILED: $(basename "$f") imports $(echo $imports), want only kernel32.dll" >&2; r=1; }
      x86_64-w64-mingw32-objdump -p "$f" | has -E '^Subsystem[[:space:]]+0+2[[:space:]]+\(Windows GUI\)' \
        || { echo "in-container: CHECK FAILED: $(basename "$f") is not a Windows GUI program (a console would flash)" >&2; r=1; } ;;
    *) echo "in-container: CHECK FAILED: $(basename "$f") is neither ELF nor PE32+" >&2; r=1 ;;
  esac
  return $r
}

step="${1:?step}"; shift

case "$step" in
  fetch)
    # Network. Crates for both targets, the Tauri CLI, the UI's packages.
    say "cargo fetch (linux + windows-gnu)"
    (cd "$SRC_TAURI" && cargo fetch --locked --target x86_64-unknown-linux-gnu --target x86_64-pc-windows-gnu)
    say "cargo fetch, root workspace (the daal command)"
    (cd "$TAURI" && cargo fetch --locked --target x86_64-unknown-linux-gnu --target x86_64-pc-windows-gnu)
    say "npm ci (Tauri CLI)"
    (cd "$TAURI" && npm ci --no-audit --no-fund)
    "$0" ui-deps net
    "$0" fetch-appimage-tools "$@"
    "$0" fetch-windows-tools "$@"
    ;;

  fetch-windows-tools)
    # Network. The three files the Tauri 2.10.1 NSIS bundler (tauri-bundler
    # 2.8.1, windows/nsis/mod.rs and windows/util.rs, read from the CLI
    # binary) downloads into its tool cache, fetched here once so every
    # Windows build runs offline (owner approval 2026-12-17: these three
    # only, M4.4):
    #   NSIS/Plugins/x86-unicode/additional/nsis_tauri_utils.dll
    #       GitHub tauri-apps/nsis-tauri-utils v0.5.3; must also match the
    #       SHA1 the bundler itself pins.
    #   MicrosoftEdgeWebview2Setup.exe
    #       the WebView2 Evergreen bootstrapper (the small installer).
    #   x64/<GUID>/MicrosoftEdgeWebView2RuntimeInstallerX64.exe
    #       the WebView2 Evergreen Standalone installer, x64 (the full
    #       installer), at the path the bundler would use: the GUID is the
    #       folder of Microsoft's download the fwlink redirects to.
    # Both Microsoft files must carry an Authenticode signature by
    # Microsoft Corporation that verifies up to a pinned Microsoft root
    # (authenticode_microsoft) before they are pinned. Each file must match
    # its pin in tools.sha256; a new or changed file is refused unless
    # --update-pins (which writes the pin and prints the change).
    tools="$HOME/.cache/tauri"
    pins="$SRC/tools/release/desktop/tools.sha256"
    update=0
    [ "${1:-}" = --update-pins ] && update=1
    fail=0
    bad() { echo "in-container: CHECK FAILED: $*" >&2; fail=1; }
    pinned() { awk -v p="$1" '$1 !~ /^#/ && $2 == p {print $1}' "$pins"; }
    # accept <rel> <file>: the file's sha256 is the pin of <rel>, or
    # becomes it with --update-pins.
    accept() {
      local rel="$1" f="$2" want got
      want="$(pinned "$rel")"
      got="$(sha256sum "$f" | cut -d' ' -f1)"
      if [ "$got" = "$want" ]; then return 0; fi
      if [ "$update" = 1 ]; then
        if [ -n "$want" ]; then
          say "PIN CHANGED: $rel: $want -> $got"
          awk -v p="$rel" -v h="$got" '$1 !~ /^#/ && $2 == p {print h "  " p; next} {print}' "$pins" > "$stage/pins" \
            && cat "$stage/pins" > "$pins"
        else
          say "PIN ADDED: $got  $rel"
          printf '%s  %s\n' "$got" "$rel" >> "$pins"
        fi
        return 0
      fi
      if [ -n "$want" ]; then
        bad "$rel: downloaded sha256 $got, pinned $want"
      else
        bad "$rel has no pin (sha256 $got); check it, then rerun with --update-pins"
      fi
      return 1
    }
    cached() { # <rel>: in the cache and equal to its pin
      local want; want="$(pinned "$1")"
      [ -n "$want" ] && [ -f "$tools/$1" ] && [ "$(sha256sum "$tools/$1" | cut -d' ' -f1)" = "$want" ]
    }
    # sig_summary <name> <file>: what osslsigncode says, for the log.
    sig_summary() {
      osslsigncode verify -CAfile "$MS_ROOTS" -TSA-CAfile "$MS_ROOTS" -in "$2" 2>&1 \
        | grep -E 'Signer #0|Subject:|Issuer :|message digest|Signature verification|Timestamp|Signing time' \
        | head -n 16 | sed "s|^|in-container: $1: Authenticode: |" >&2 || true
    }
    # get <url> <out>: https only, redirects too; prints the final URL.
    get() {
      curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL --retry 3 \
        -o "$2" -w '%{url_effective}' "$1"
    }
    stage="$(mktemp -d "$HOME/windows-tools.XXXXXX")"
    trap 'rm -rf "$stage"' EXIT
    mkdir -p "$tools"

    # 1. nsis_tauri_utils.dll
    rel="NSIS/Plugins/x86-unicode/additional/nsis_tauri_utils.dll"
    url="https://github.com/tauri-apps/nsis-tauri-utils/releases/download/nsis_tauri_utils-v0.5.3/nsis_tauri_utils.dll"
    sha1_bundler="75197FEE3C6A814FE035788D1C34EAD39349B860"
    if cached "$rel"; then
      say "$rel: cached, matches its pin"
    else
      say "$rel: downloading $url"
      get "$url" "$stage/nsis_tauri_utils.dll" >/dev/null
      sha1="$(sha1sum "$stage/nsis_tauri_utils.dll" | cut -d' ' -f1 | tr 'a-f' 'A-F')"
      say "$rel: $(stat -c %s "$stage/nsis_tauri_utils.dll") bytes, sha1 $sha1, sha256 $(sha256sum "$stage/nsis_tauri_utils.dll" | cut -d' ' -f1)"
      if [ "$sha1" != "$sha1_bundler" ]; then
        bad "$rel: sha1 $sha1, the bundler pins $sha1_bundler"
      elif ! file -b "$stage/nsis_tauri_utils.dll" | has '^PE32 executable (DLL)'; then
        bad "$rel: not a PE32 DLL ($(file -b "$stage/nsis_tauri_utils.dll"))"
      elif accept "$rel" "$stage/nsis_tauri_utils.dll"; then
        mkdir -p "$tools/$(dirname "$rel")"
        mv -f "$stage/nsis_tauri_utils.dll" "$tools/$rel"
      fi
    fi

    # 2. The WebView2 bootstrapper.
    rel="MicrosoftEdgeWebview2Setup.exe"
    url="https://go.microsoft.com/fwlink/p/?LinkId=2124703"
    if cached "$rel"; then
      say "$rel: cached, matches its pin"
    else
      say "$rel: downloading $url"
      final="$(get "$url" "$stage/$rel")"
      say "$rel: from $final, $(stat -c %s "$stage/$rel") bytes, sha256 $(sha256sum "$stage/$rel" | cut -d' ' -f1)"
      # The host part only (a glob `*` would also match a '/').
      host="${final#https://}"; host="${host%%/*}"; host="${host%%:*}"
      case "$final" in https://*) ;; *) host="" ;; esac
      case "$host" in
        *.microsoft.com) ;;
        *) bad "$rel: the download ended at $final, not on a microsoft.com host" ;;
      esac
      case "$host" in *[!a-z0-9.-]*|"") bad "$rel: odd host '$host' in $final" ;; esac
      f0=$fail
      authenticode_microsoft "$stage/$rel"
      sig_summary "$rel" "$stage/$rel"
      if [ "$fail" = "$f0" ] && [ "$fail" = 0 ] && accept "$rel" "$stage/$rel"; then
        mv -f "$stage/$rel" "$tools/$rel"
      fi
    fi

    # 3. The WebView2 Standalone (offline) installer, x64. The bundler
    # keeps it at x64/<GUID>/<file name>, both taken from the address the
    # fwlink redirects to.
    url="https://go.microsoft.com/fwlink/?linkid=2124701"
    prefix="https://msedge.sf.dl.delivery.mp.microsoft.com/filestreamingservice/files/"
    have="$(offline_webview2_rel)"
    if [ -n "$have" ] && [ "$(printf '%s\n' "$have" | wc -l)" = 1 ] && cached "$have"; then
      say "$have: cached, matches its pin"
    else
      say "WebView2 offline installer (x64): downloading $url"
      final="$(get "$url" "$stage/offline.exe")"
      rest="${final#"$prefix"}"
      guid="${rest%%/*}"; name="${rest#*/}"
      if [ "$rest" = "$final" ] || [ -z "$guid" ] || [ "$name" = "$rest" ] || [ "$name" != "${name%/*}" ]; then
        bad "WebView2 offline installer: the download ended at $final, not $prefix<GUID>/<FILE>"
      elif [ "$name" != MicrosoftEdgeWebView2RuntimeInstallerX64.exe ]; then
        bad "WebView2 offline installer: the file is named $name, not MicrosoftEdgeWebView2RuntimeInstallerX64.exe"
      else
        rel="x64/$guid/$name"
        say "$rel: from $final, $(stat -c %s "$stage/offline.exe") bytes, sha256 $(sha256sum "$stage/offline.exe" | cut -d' ' -f1)"
        f0=$fail
        authenticode_microsoft "$stage/offline.exe"
        sig_summary "$rel" "$stage/offline.exe"
        if [ "$fail" = "$f0" ] && [ "$fail" = 0 ] && accept "$rel" "$stage/offline.exe"; then
          # A new GUID replaces the old one: its pin and its file go.
          for old in $have; do
            [ "$old" = "$rel" ] && continue
            say "PIN REMOVED: $old (replaced by $rel)"
            awk -v p="$old" '!($1 !~ /^#/ && $2 == p)' "$pins" > "$stage/pins" && cat "$stage/pins" > "$pins"
            rm -rf "${tools:?}/x64/$(basename "$(dirname "$old")")"
          done
          mkdir -p "$tools/x64/$guid"
          mv -f "$stage/offline.exe" "$tools/$rel"
        fi
      fi
    fi
    [ "$fail" = 0 ] || die "Windows bundler tools: not cached (see above)"
    say "Windows bundler tools: cached in $tools, every one pinned"
    ;;

  fetch-appimage-tools)
    # Network. The files the Tauri 2.10.1 AppImage bundler downloads into
    # its tool cache when they are missing (names and URLs as in its
    # tauri-bundler linuxdeploy.rs, read from the CLI binary): fetched here,
    # once, so every build runs offline. Each one must match its pin in
    # tools.sha256; a new or changed file is refused unless --update-pins
    # (which writes the pin and prints the change). M3.5.
    #
    # Not fetched: linuxdeploy-plugin-appimage.AppImage ("continuous").
    # Its appimagetool (2026) downloads the AppImage runtime from GitHub
    # (AppImage/type2-runtime) while it packs, which an offline build
    # cannot, and that download is not approved. Without the file the
    # bundler's own download fails offline and linuxdeploy uses the
    # appimage plugin built into it (appimagetool of 2023-03 with its
    # runtime embedded). That runtime needs libfuse2 on the PC to mount
    # the image; without it the AppImage runs with
    # --appimage-extract-and-run (packaging README).
    tools="$HOME/.cache/tauri"
    pins="$SRC/tools/release/desktop/tools.sha256"
    update=0
    [ "${1:-}" = --update-pins ] && update=1
    mkdir -p "$tools"
    stage="$(mktemp -d "$HOME/appimage-tools.XXXXXX")"
    trap 'rm -rf "$stage"' EXIT
    fail=0
    while read -r name url; do
      [ -n "$name" ] || continue
      want="$(awk -v p="$name" '$1 !~ /^#/ && $2 == p {print $1}' "$pins")"
      if [ -f "$tools/$name" ] && [ -n "$want" ] && [ "$(sha256sum "$tools/$name" | cut -d' ' -f1)" = "$want" ]; then
        say "$name: cached, matches its pin"
        continue
      fi
      say "$name: downloading"
      curl --proto '=https' --tlsv1.2 -fsSL --retry 3 -o "$stage/$name" "$url"
      case "$name" in
        linuxdeploy-*.AppImage)
          # The bundler clears the AppImage magic bytes (offset 8, 3 bytes)
          # of linuxdeploy so it runs in a container with no AppImage
          # binfmt handler; done here too, so the pinned file is the one
          # the bundler uses.
          dd if=/dev/zero bs=1 count=3 seek=8 conv=notrunc of="$stage/$name" 2>/dev/null ;;
      esac
      chmod 0755 "$stage/$name"
      got="$(sha256sum "$stage/$name" | cut -d' ' -f1)"
      if [ "$got" = "$want" ]; then
        :
      elif [ "$update" = 1 ]; then
        if [ -n "$want" ]; then
          say "PIN CHANGED: $name: $want -> $got"
          awk -v p="$name" -v h="$got" '$1 !~ /^#/ && $2 == p {print h "  " p; next} {print}' "$pins" > "$stage/pins" \
            && cat "$stage/pins" > "$pins"
        else
          say "PIN ADDED: $got  $name"
          printf '%s  %s\n' "$got" "$name" >> "$pins"
        fi
      else
        if [ -n "$want" ]; then
          echo "in-container: CHECK FAILED: $name: downloaded sha256 $got, pinned $want" >&2
        else
          echo "in-container: CHECK FAILED: $name has no pin (sha256 $got); check it, then rerun with --update-pins" >&2
        fi
        fail=1
        continue
      fi
      mv -f "$stage/$name" "$tools/$name"
    done <<'EOF'
AppRun-x86_64 https://github.com/tauri-apps/binary-releases/releases/download/apprun-old/AppRun-x86_64
linuxdeploy-x86_64.AppImage https://github.com/tauri-apps/binary-releases/releases/download/linuxdeploy/linuxdeploy-x86_64.AppImage
linuxdeploy-plugin-gtk.sh https://raw.githubusercontent.com/tauri-apps/linuxdeploy-plugin-gtk/master/linuxdeploy-plugin-gtk.sh
linuxdeploy-plugin-gstreamer.sh https://raw.githubusercontent.com/tauri-apps/linuxdeploy-plugin-gstreamer/master/linuxdeploy-plugin-gstreamer.sh
EOF
    [ "$fail" = 0 ] || die "AppImage tools: not cached (see above)"
    say "AppImage tools: cached in $tools, every one pinned"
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

  cli)
    # Desktop packaging spec M2.2 / M3.2 step 6: the root workspace, its
    # own target folder (never the host's target/), the release profile
    # (strip = "symbols"). Named by the externalBin rule.
    out="$SRC_TAURI/binaries"
    rm -rf "$out"; mkdir -p "$out"
    say "daal command: cargo build --release -p daal-cli"
    (cd "$TAURI" && CARGO_TARGET_DIR="$TAURI/target-jammy" \
      cargo build --locked --offline --release -p daal-cli --target x86_64-unknown-linux-gnu)
    cp "$TAURI/target-jammy/x86_64-unknown-linux-gnu/release/daal" "$out/daal-x86_64-unknown-linux-gnu"
    bash "$SRC/tools/check-cli-linkage.sh" "$out/daal-x86_64-unknown-linux-gnu"
    ;;

  deploy)
    # The publisher helper (cmd/daal-deploy), an externalBin beside
    # daal-desktop: daal_host::wizard::deploy_beside_exe runs it for every
    # publisher verb and for a person's .sbpx (users-unpack-sbpx). The
    # packages shipped without it until M5 (2026-12-17), so a desktop could
    # open no .sbpx (ErrBridge) and no publisher step ran. Android ships the
    # same program as libdaal_deploy.so (tools/build-deploy-android.sh).
    # Pure Go (CGO_ENABLED=0): static on Linux (no glibc floor to keep),
    # only kernel32.dll on Windows. Windows: the GUI subsystem, so no
    # console window flashes up each time the app runs it (its pipes work
    # as before).
    goos="${1:?goos}"
    case "$goos" in
      linux) f=daal-deploy-x86_64-unknown-linux-gnu; ld="-s -w" ;;
      windows) f=daal-deploy-x86_64-pc-windows-gnu.exe; ld="-s -w -H=windowsgui" ;;
      *) die "deploy: unknown goos $goos" ;;
    esac
    out="$SRC_TAURI/binaries"
    mkdir -p "$out"; rm -f "$out/$f"
    say "daal-deploy: go build ($goos)"
    (cd "$SRC/cmd/daal-deploy" && CGO_ENABLED=0 GOOS="$goos" GOARCH=amd64 \
      go build -trimpath -buildvcs=false -ldflags "$ld" -o "$out/$f" .)
    deploy_checks "$out/$f" || die "deploy: $f fails its checks (above)"
    say "daal-deploy: $f, $(stat -c %s "$out/$f") bytes"
    ;;

  check-windows)
    say "cargo check --target x86_64-pc-windows-gnu (src-tauri, with daal-desktop-core and daal-wizard)"
    (cd "$SRC_TAURI" && cargo check --locked --offline --target x86_64-pc-windows-gnu --lib --bins)
    # D26: no Windows `daal` in v1; it is kept compiling.
    say "cargo check --target x86_64-pc-windows-gnu (daal-cli, daal-host)"
    (cd "$TAURI" && CARGO_TARGET_DIR="$TAURI/target-jammy" \
      cargo check --locked --offline --target x86_64-pc-windows-gnu -p daal-cli -p daal-host)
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

  appimage-repack)
    # M3.5. The Tauri bundler builds the AppDir with linuxdeploy, and
    # linuxdeploy rewrites every ELF file it finds there: it strips them
    # and sets an rpath with patchelf. For the engine and Cronet that is
    # wrong: libcronet.so no longer matches the so_sha256 in its stamp, and
    # neither library is the file the engine checks staged. So the AppDir
    # gets them back byte for byte (and `daal`, which links only libc, and
    # the static daal-deploy), the
    # icon links are made relative (the bundler writes an absolute
    # .DirIcon link with this container's path in it, and linuxdeploy picks
    # the 24 px icon for the root), and the image is packed again with the
    # appimagetool built into the pinned linuxdeploy (no download).
    bdir="$CARGO_TARGET_DIR/x86_64-unknown-linux-gnu/release/bundle/appimage"
    appdir="$bdir/Daal.AppDir"
    img="$(ls "$bdir"/*.AppImage 2>/dev/null | head -n1)"
    [ -d "$appdir" ] && [ -n "$img" ] || die "appimage-repack: no AppDir or AppImage in $bdir"
    res="$appdir/usr/lib/Daal/resources"
    for f in libdaalcore.so libcronet.so libcronet.so.stamp; do
      [ -f "$res/$f" ] || die "appimage-repack: the AppDir has no $f"
      cp -f "$SRC_TAURI/stage/linux-x64/$f" "$res/$f"
    done
    cp -f "$SRC_TAURI/binaries/daal-x86_64-unknown-linux-gnu" "$appdir/usr/bin/daal"
    [ -f "$appdir/usr/bin/daal-deploy" ] || die "appimage-repack: the AppDir has no usr/bin/daal-deploy"
    cp -f "$SRC_TAURI/binaries/daal-deploy-x86_64-unknown-linux-gnu" "$appdir/usr/bin/daal-deploy"
    big="usr/share/icons/hicolor/512x512/apps/daal-desktop.png"
    [ -f "$appdir/$big" ] || die "appimage-repack: no $big"
    (cd "$appdir" && rm -f .DirIcon daal-desktop.png Daal.png \
      && ln -s "$big" daal-desktop.png && ln -s daal-desktop.png .DirIcon)
    if find "$appdir" -type l -lname '/*' | has .; then
      find "$appdir" -type l -lname '/*' >&2
      die "appimage-repack: absolute links in the AppDir"
    fi
    t="$(mktemp -d /work/appimagetool.XXXXXX)"
    trap 'rm -rf "$t"' EXIT
    cp "$HOME/.cache/tauri/linuxdeploy-x86_64.AppImage" "$t/linuxdeploy"
    chmod +x "$t/linuxdeploy"
    (cd "$t" && ./linuxdeploy --appimage-extract >/dev/null)
    tool="$t/squashfs-root/plugins/linuxdeploy-plugin-appimage/usr/bin/appimagetool"
    [ -x "$tool" ] || die "appimage-repack: no appimagetool inside linuxdeploy"
    say "appimage-repack: $("$tool" --version 2>&1 | head -n1)"
    rm -f "$img.new"
    ARCH=x86_64 VERSION="$(tr -d '[:space:]' < "$SRC/VERSION")" "$tool" --no-appstream "$appdir" "$img.new" >&2
    mv -f "$img.new" "$img"
    say "appimage-repack: $(basename "$img"), $(stat -c %s "$img") bytes"
    ;;

  toolchain)
    echo "commit: ${DAAL_BUILD_COMMIT:-unknown}"
    echo "base: $(. /etc/os-release && echo "$PRETTY_NAME"), $(ldd --version | head -n1)"
    echo "base image pin: $(sed -n 's/^FROM[[:space:]]\{1,\}//p' "$SRC/tools/release/desktop/Dockerfile.jammy" | head -n1)"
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
    # daal-deploy.exe (the publisher helper, beside the exe): as built.
    deploy="$SRC_TAURI/binaries/daal-deploy-x86_64-pc-windows-gnu.exe"
    # The VM app folder (daal-desktop.exe copied out): its own helper must
    # be there, never the build output standing in for it (compared with
    # itself, that passed).
    if [ -f "$out/daal-desktop.exe" ]; then
      [ -f "$out/daal-deploy.exe" ] || bad "$out has daal-desktop.exe but no daal-deploy.exe"
      deploy="$out/daal-deploy.exe"
    fi
    if [ -f "$deploy" ]; then
      deploy_checks "$deploy" || bad "daal-deploy.exe fails its checks (above)"
      cmp -s "$deploy" "$SRC_TAURI/binaries/daal-deploy-x86_64-pc-windows-gnu.exe" || bad "$out/daal-deploy.exe is not the one built"
    else
      bad "no daal-deploy.exe (in-container.sh deploy windows)"
    fi
    # No build machine paths or names in any PE file (M4.7).
    pes=("$exe" "$stage"/*.dll)
    [ -f "$deploy" ] && pes+=("$deploy")
    wv="$(dirname "$exe")/WebView2Loader.dll"
    [ -f "$wv" ] && pes+=("$wv")
    for f in "${pes[@]}"; do
      no_build_traces "$f" "$user"
    done
    # WebView2Loader.dll comes from Microsoft's SDK (a crate's copy).
    [ -f "$wv" ] && authenticode_microsoft "$wv"
    if grep -aqF daal-fieldtest-compiled-v1 "$stage/libdaalcore.dll"; then bad "libdaalcore.dll carries the field-test sentinel"; fi
    # Version resource.
    strings -a -el "$exe" | has -x "$v" || bad "daal-desktop.exe has no version resource string $v"
    # The installers (M4.4, M4.7): names as decided, the same program
    # files in both, and the WebView2 piece each one should carry, equal
    # to the pinned file in the bundler's cache.
    tools="$HOME/.cache/tauri"
    boot_pin="$tools/MicrosoftEdgeWebview2Setup.exe"
    off_pin="$tools/$(offline_webview2_rel | head -n1)"
    ls "$out"/*-setup*.exe >/dev/null 2>&1 && {
      [ -f "$out/Daal_${v}_x64-setup-full.exe" ] || bad "no Daal_${v}_x64-setup-full.exe"
      [ -f "$out/Daal_${v}_x64-setup.exe" ] || bad "no Daal_${v}_x64-setup.exe"
      for inst in "$out"/*-setup*.exe; do
        case "$(basename "$inst")" in
          "Daal_${v}_x64-setup-full.exe"|"Daal_${v}_x64-setup.exe") ;;
          *) bad "an installer with an unexpected name: $(basename "$inst")" ;;
        esac
      done
    }
    xt="$(mktemp -d /work/verify-win.XXXXXX)"
    trap 'rm -rf "$xt"' EXIT
    for inst in "$out"/*-setup*.exe; do
      [ -f "$inst" ] || continue
      n="$(basename "$inst")"
      list="$(7z l -ba "$inst" 2>/dev/null | awk '{print $NF}')"
      for want in daal-desktop.exe daal-deploy.exe WebView2Loader.dll resources/libdaalcore.dll resources/libcronet.dll resources/libcronet.dll.stamp; do
        echo "$list" | has -xF "$want" || bad "$n does not contain $want"
      done
      if echo "$list" | has -E '\.so$'; then bad "$n contains a .so"; fi
      if echo "$list" | has 'README'; then bad "$n contains a README from resources/"; fi
      # Per user: the manifest asks for no elevation (RequestExecutionLevel user).
      strings -a "$inst" | has -F 'requestedExecutionLevel level="asInvoker"' || bad "$n: its manifest does not run asInvoker (per user, no UAC)"
      if strings -a "$inst" | has -E 'requestedExecutionLevel level="(requireAdministrator|highestAvailable)"'; then bad "$n asks for elevation"; fi
      d="$xt/${n%.exe}"; mkdir -p "$d"
      7z x -y -o"$d" "$inst" >/dev/null 2>&1 || bad "$n: 7z cannot unpack it"
      case "$n" in
        *-setup-full.exe)
          [ -f "$d/\$TEMP/MicrosoftEdgeWebView2RuntimeInstaller.exe" ] || bad "$n does not carry the WebView2 offline installer"
          [ -e "$d/\$TEMP/MicrosoftEdgeWebview2Setup.exe" ] && bad "$n carries the WebView2 bootstrapper"
          cmp -s "$d/\$TEMP/MicrosoftEdgeWebView2RuntimeInstaller.exe" "$off_pin" || bad "$n: its WebView2 offline installer is not the pinned one"
          [ -f "$d/\$TEMP/MicrosoftEdgeWebView2RuntimeInstaller.exe" ] && authenticode_microsoft "$d/\$TEMP/MicrosoftEdgeWebView2RuntimeInstaller.exe" ;;
        *-setup.exe)
          [ -f "$d/\$TEMP/MicrosoftEdgeWebview2Setup.exe" ] || bad "$n does not carry the WebView2 bootstrapper"
          [ -e "$d/\$TEMP/MicrosoftEdgeWebView2RuntimeInstaller.exe" ] && bad "$n carries the WebView2 offline installer"
          cmp -s "$d/\$TEMP/MicrosoftEdgeWebview2Setup.exe" "$boot_pin" || bad "$n: its WebView2 bootstrapper is not the pinned one"
          [ -f "$d/\$TEMP/MicrosoftEdgeWebview2Setup.exe" ] && authenticode_microsoft "$d/\$TEMP/MicrosoftEdgeWebview2Setup.exe" ;;
      esac
      # The program files are the ones built and staged, byte for byte.
      cmp -s "$d/daal-desktop.exe" "$exe" || bad "$n: daal-desktop.exe is not the one built"
      cmp -s "$d/WebView2Loader.dll" "$(dirname "$exe")/WebView2Loader.dll" || bad "$n: WebView2Loader.dll is not the one built"
      cmp -s "$d/daal-deploy.exe" "$SRC_TAURI/binaries/daal-deploy-x86_64-pc-windows-gnu.exe" || bad "$n: daal-deploy.exe is not the one built"
      for f in libdaalcore.dll libcronet.dll libcronet.dll.stamp; do
        cmp -s "$d/resources/$f" "$stage/$f" || bad "$n: resources/$f is not the staged one"
      done
      cmp -s "$d/\$PLUGINSDIR/nsis_tauri_utils.dll" "$tools/NSIS/Plugins/x86-unicode/additional/nsis_tauri_utils.dll" \
        || bad "$n: nsis_tauri_utils.dll is not the pinned one"
      say "$n: $(stat -c %s "$inst") bytes; files: $(echo $list)"
    done
    # Both installers carry the same files, apart from the WebView2 piece.
    full_d="$xt/Daal_${v}_x64-setup-full"; small_d="$xt/Daal_${v}_x64-setup"
    if [ -d "$full_d" ] && [ -d "$small_d" ]; then
      a="$(cd "$full_d" && find . -type f ! -path './$TEMP/*' -exec sha256sum {} + | sort -k2)"
      b="$(cd "$small_d" && find . -type f ! -path './$TEMP/*' -exec sha256sum {} + | sort -k2)"
      [ "$a" = "$b" ] || { diff <(echo "$a") <(echo "$b") >&2 || true; bad "the two installers carry different program files"; }
    fi
    # The scripts: the hooks before the template's running-app check
    # (M4.6 accept), per user, English + Persian from our Farsi.nsh, the
    # two file types, the uninstaller; the full one differs from the
    # small one only in the WebView2 mode, its file and the output name.
    for nsi in "$out"/.installer-*.nsi; do
      [ -f "$nsi" ] || continue
      nn="$(basename "$nsi")"
      grep -qxF '!include "/src/client-shell/tauri/packaging/windows/nsis/hooks.nsh"' "$nsi" || bad "$nn does not include packaging/windows/nsis/hooks.nsh"
      pre="$(grep -n 'insertmacro NSIS_HOOK_PREINSTALL' "$nsi" | head -n1 | cut -d: -f1)"
      chk="$(grep -n 'insertmacro CheckIfAppIsRunning' "$nsi" | head -n1 | cut -d: -f1)"
      { [ -n "$pre" ] && [ -n "$chk" ] && [ "$pre" -lt "$chk" ]; } || bad "$nn: PREINSTALL hook not before CheckIfAppIsRunning"
      pre="$(grep -n 'insertmacro NSIS_HOOK_PREUNINSTALL' "$nsi" | head -n1 | cut -d: -f1)"
      chk="$(awk '/^Section Uninstall/{u=1} u && /insertmacro CheckIfAppIsRunning/{print NR; exit}' "$nsi")"
      { [ -n "$pre" ] && [ -n "$chk" ] && [ "$pre" -lt "$chk" ]; } || bad "$nn: PREUNINSTALL hook not before the uninstaller's CheckIfAppIsRunning"
      grep -qxF '!define INSTALLMODE "currentUser"' "$nsi" || bad "$nn: INSTALLMODE is not currentUser"
      grep -qxF '!define MAINBINARYNAME "daal-desktop"' "$nsi" || bad "$nn: MAINBINARYNAME is not daal-desktop"
      grep -q 'MUI_LANGUAGE "English"' "$nsi" || bad "$nn has no English"
      grep -q 'MUI_LANGUAGE "Farsi"' "$nsi" || bad "$nn has no Persian language"
      en="$(sed -n 's|^ *!include "\(.*/English\.nsh\)"$|\1|p' "$nsi" | head -n1)"
      if [ -z "$en" ] || [ ! -f "$en" ]; then
        bad "$nn does not include an English.nsh"
      elif ! cmp -s <(printf '\357\273\277'; cat "$SRC/client-shell/tauri/packaging/windows/nsis/English.nsh") "$en"; then
        bad "$nn: its English.nsh is not packaging/windows/nsis/English.nsh"
      fi
      fa="$(sed -n 's|^ *!include "\(.*/Farsi\.nsh\)"$|\1|p' "$nsi" | head -n1)"
      if [ -z "$fa" ] || [ ! -f "$fa" ]; then
        bad "$nn does not include a Farsi.nsh"
      elif ! cmp -s <(printf '\357\273\277'; cat "$SRC/client-shell/tauri/packaging/windows/nsis/Farsi.nsh") "$fa"; then
        bad "$nn: its Farsi.nsh is not packaging/windows/nsis/Farsi.nsh"
      fi
      for e in sbp sbpx; do
        grep -q "APP_ASSOCIATE \"$e\" \"Daal.File\"" "$nsi" || bad "$nn does not associate .$e"
      done
      grep -q 'WriteUninstaller "$INSTDIR\\uninstall.exe"' "$nsi" || bad "$nn writes no uninstaller"
      grep -q 'CreateShortcut "$DESKTOP\\${PRODUCTNAME}.lnk"' "$nsi" || bad "$nn makes no desktop shortcut"
      grep -q 'CreateShortcut "$SMPROGRAMS\\${PRODUCTNAME}.lnk"' "$nsi" || bad "$nn makes no Start menu shortcut"
    done
    # The upgrade fix (nsis-installers): the small script is the
    # bundler's with exactly the /UPDATE line and OUTFILE changed.
    if ! ls "$out"/*-setup*.exe >/dev/null 2>&1; then
      :
    elif [ -f "$out/.installer-bundler.nsi" ] && [ -f "$out/.installer-small.nsi" ]; then
      grep -qxF '      StrCpy $R1 "$R1 /UPDATE /P" ; Daal: an uninstall for the update that follows (in-container.sh nsis-installers)' "$out/.installer-small.nsi" \
        || bad "the small installer script does not run the old uninstaller with /UPDATE /P"
      if grep -qF 'StrCpy $R1 "$R1 /UPDATE" ${|}' "$out/.installer-small.nsi"; then bad "the small installer script still has the template's conditional /UPDATE"; fi
      grep -qxF '!define MUI_PAGE_CUSTOMFUNCTION_SHOW un.DaalConfirmShow ; Daal: hooks.nsh, runs un.ConfirmShow, then the right-to-left fixes (in-container.sh nsis-installers)' "$out/.installer-small.nsi" \
        || bad "the small installer script does not give the uninstall confirm page un.DaalConfirmShow"
      grep -qxF '!define MUI_PAGE_CUSTOMFUNCTION_SHOW un.ConfirmShow' "$out/.installer-bundler.nsi" \
        || bad "the bundler's script does not give the uninstall confirm page un.ConfirmShow (a new template?)"
      dl="$(diff "$out/.installer-bundler.nsi" "$out/.installer-small.nsi" | grep -c '^[<>]' || true)"
      [ "$dl" = 6 ] || bad "the small installer script differs from the bundler's in $dl lines, want 3 changed"
    else
      bad "no bundler and small installer scripts to compare"
    fi
    # The hooks delete the WebView2 installer from %TEMP% after the install
    # and after a failed one (the template leaves up to 295 MB there).
    hooks="$SRC/client-shell/tauri/packaging/windows/nsis/hooks.nsh"
    for want in '!macro NSIS_HOOK_POSTINSTALL' 'Function .onInstFailed' \
                'Delete "$TEMP\MicrosoftEdgeWebView2RuntimeInstaller.exe"' 'Delete "$TEMP\MicrosoftEdgeWebview2Setup.exe"'; do
      grep -qF -- "$want" "$hooks" || bad "hooks.nsh lacks: $want"
    done
    # A real uninstall leaves no association, Explorer record or
    # Software\Daal key behind (VM run 2026-12-17, B1/B2), a reinstall does
    # not back up Daal.File as the previous class, the uninstaller has
    # Daal's icon, the confirm page's RTL fixes exist.
    for want in '!define MUI_UNICON "${__FILEDIR__}/../../../src-tauri/icons/icon.ico"' \
                'Function un.DaalConfirmShow' 'Call un.ConfirmShow'; do
      grep -qF -- "$want" "$hooks" || bad "hooks.nsh lacks: $want"
    done
    for f in English Farsi; do
      grep -q '^LangString ^Branding ' "$SRC/client-shell/tauri/packaging/windows/nsis/$f.nsh" \
        || bad "$f.nsh does not set the footer (^Branding): NSIS would show its own name"
      grep -q '^LangString daalRelayBusy ' "$SRC/client-shell/tauri/packaging/windows/nsis/$f.nsh" \
        || bad "$f.nsh lacks daalRelayBusy (hooks.nsh step 4b)"
    done
    # Where each piece sits in the hooks, not only that it is in the file
    # (hooks-structure, below): the update guard around all of
    # POSTUNINSTALL, the association guards for every associated type.
    for nsi in "$out"/.installer-small.nsi "$out"/.installer-full.nsi; do
      [ -f "$nsi" ] || continue
      want="$(sed -n 's/^!insertmacro APP_ASSOCIATE "\([^"]*\)" "Daal.File".*/\1/p' "$nsi" | sort | tr '\n' ' ')"
      [ -n "$want" ] || bad "$(basename "$nsi") associates no type with Daal.File"
      while IFS= read -r line; do
        [ -n "$line" ] && bad "$(basename "$nsi"): hooks.nsh: $line"
      done < <(python3 - "$hooks" $want <<'PY'
import re, sys
src = open(sys.argv[1], encoding="utf-8-sig").read()
exts = sorted(sys.argv[2:])
def block(start, end):
    m = re.search(r"^%s[ \t]*$(.*?)^%s[ \t]*$" % (re.escape(start), re.escape(end)), src, re.S | re.M)
    if not m:
        print("no %s ... %s" % (start, end))
        return []
    out = []
    for l in m.group(1).splitlines():
        l = l.split(";", 1)[0].strip() if not l.strip().startswith(";") else ""
        if l:
            out.append(l)
    return out
OPEN = ("${If}", "${IfNot}", "${Unless}", "${Do}")
CLOSE = ("${EndIf}", "${EndUnless}", "${Loop}")
def depths(body):
    d, out = 0, []
    for l in body:
        if l.startswith(CLOSE):
            d -= 1
        out.append(d)
        if l.startswith(OPEN):
            d += 1
    return out
def at_top(body, line):
    return [d for l, d in zip(body, depths(body)) if l == line] == [0]
def ext_list(body, macro):
    return sorted(l.split()[2] for l in body if l.startswith("!insertmacro %s " % macro))
def need(cond, msg):
    if not cond:
        print(msg)

pre_i = block("!macro NSIS_HOOK_PREINSTALL", "!macroend")
post_i = block("!macro NSIS_HOOK_POSTINSTALL", "!macroend")
pre_u = block("!macro NSIS_HOOK_PREUNINSTALL", "!macroend")
post_u = block("!macro NSIS_HOOK_POSTUNINSTALL", "!macroend")
failed = block("Function .onInstFailed", "FunctionEnd")

# A real uninstall only: every statement of POSTUNINSTALL inside one
# ${If} $UpdateMode <> 1 ... ${EndIf}, so the uninstall an update runs
# (/UPDATE /P) keeps Software\Daal\Daal and the associations.
need(post_u[:1] == ["${If} $UpdateMode <> 1"], "POSTUNINSTALL does not start with ${If} $UpdateMode <> 1")
d = depths(post_u)
need(post_u[-1:] == ["${EndIf}"] and d[-1] == 0 and all(x >= 1 for x in d[1:-1]),
     "POSTUNINSTALL has statements outside its ${If} $UpdateMode <> 1")
for l in ['DeleteRegKey HKCU "${MANUPRODUCTKEY}"', 'DeleteRegKey SHCTX "Software\\Classes\\Applications\\${MAINBINARYNAME}.exe"',
          "!insertmacro UPDATEFILEASSOC"]:
    need(l in post_u[1:-1], "POSTUNINSTALL lacks, inside the update guard: " + l)
need(ext_list(post_u, "DAAL_UNASSOCIATE") == exts,
     "the installer associates %s, POSTUNINSTALL cleans %s" % (exts, ext_list(post_u, "DAAL_UNASSOCIATE")))
un = block("!macro DAAL_UNASSOCIATE EXT", "!macroend")
need('DeleteRegValue SHCTX "Software\\Classes\\.${EXT}" "Daal.File_backup"' in un, "DAAL_UNASSOCIATE does not delete the backup value")
need('DeleteRegKey HKCU "${DAAL_FE}\\UserChoice"' in un, "DAAL_UNASSOCIATE does not delete a UserChoice of Daal's")
need('DeleteRegValue HKCU "Software\\Microsoft\\Windows\\CurrentVersion\\ApplicationAssociationToasts" "Daal.File_.${EXT}"' in un,
     "DAAL_UNASSOCIATE does not delete Windows' ApplicationAssociationToasts value for Daal.File")

# Both an uninstall and an update: the backup becomes the type's current
# class when that is not Daal.File, before the template's APP_UNASSOCIATE.
need(ext_list(pre_u, "DAAL_UNASSOC_GUARD") == exts,
     "the installer associates %s, PREUNINSTALL guards %s" % (exts, ext_list(pre_u, "DAAL_UNASSOC_GUARD")))
for e in exts:
    need(at_top(pre_u, "!insertmacro DAAL_UNASSOC_GUARD " + e), "PREUNINSTALL's DAAL_UNASSOC_GUARD %s is inside a condition" % e)
ug = block("!macro DAAL_UNASSOC_GUARD EXT", "!macroend")
need(ug == ['ReadRegStr $R0 SHCTX "Software\\Classes\\.${EXT}" ""', '${If} $R0 != "Daal.File"',
            'WriteRegStr SHCTX "Software\\Classes\\.${EXT}" "Daal.File_backup" $R0', "${EndIf}"],
     "DAAL_UNASSOC_GUARD is not the reviewed one")

# Install: PREINSTALL only reads the previous class (an install can still
# stop before APP_ASSOCIATE); POSTINSTALL writes it as the backup.
need(ext_list(pre_i, "DAAL_ASSOC_GUARD") == exts,
     "the installer associates %s, PREINSTALL guards %s" % (exts, ext_list(pre_i, "DAAL_ASSOC_GUARD")))
ag = block("!macro DAAL_ASSOC_GUARD EXT", "!macroend")
need(ag and not any(re.match(r"(Write|Delete)Reg", l) for l in ag + pre_i), "PREINSTALL or DAAL_ASSOC_GUARD writes the registry")
need(ext_list(post_i, "DAAL_ASSOC_BACKUP") == exts,
     "the installer associates %s, POSTINSTALL backs up %s" % (exts, ext_list(post_i, "DAAL_ASSOC_BACKUP")))
for e in exts:
    need(at_top(post_i, "!insertmacro DAAL_ASSOC_BACKUP " + e), "POSTINSTALL's DAAL_ASSOC_BACKUP %s is inside a condition" % e)
need(block("!macro DAAL_ASSOC_BACKUP EXT", "!macroend") == ['WriteRegStr SHCTX "Software\\Classes\\.${EXT}" "Daal.File_backup" $DaalPrevClass_${EXT}'],
     "DAAL_ASSOC_BACKUP is not the reviewed one")

# The status line: hidden in PREINSTALL, shown again after the install and
# after a failed one.
for name, body, l in [("PREINSTALL", pre_i, "!insertmacro DAAL_STATUS_LINE ${SW_HIDE}"),
                      ("POSTINSTALL", post_i, "!insertmacro DAAL_STATUS_LINE ${SW_SHOW}"),
                      (".onInstFailed", failed, "!insertmacro DAAL_STATUS_LINE ${SW_SHOW}")]:
    need(at_top(body, l), "%s lacks (unconditionally): %s" % (name, l))

# A running publisher helper (daal-deploy.exe, it can outlive a killed
# Daal mid-rent) stops an update or an uninstall with $(daalRelayBusy)
# ("setting up a relay", not $(appRunning): no Daal is left to close):
# looked for after the proxy restore (step 4), never killed (review of the
# daal-deploy ship, M6).
stop = block("!macro DAAL_STOP_AND_RESTORE", "!macroend")
find_d = 'nsis_tauri_utils::FindProcessCurrentUser "daal-deploy.exe"'
restore_l = [i for i, l in enumerate(stop) if "--restore-proxy" in l]
find_i = [i for i, l in enumerate(stop) if l == find_d]
need(find_i and restore_l and min(find_i) > max(restore_l),
     "DAAL_STOP_AND_RESTORE does not look for daal-deploy.exe after --restore-proxy")
need(not any("KillProcess" in l and "daal-deploy" in l for l in stop), "DAAL_STOP_AND_RESTORE kills daal-deploy.exe")
if find_i:
    after = stop[min(find_i):]
    need('Abort "$R1"' in after, "DAAL_STOP_AND_RESTORE goes on while daal-deploy.exe runs")
    need('StrCpy $R1 "$(daalRelayBusy)"' in after and not any("$(appRunning)" in l for l in after),
         "DAAL_STOP_AND_RESTORE answers a running daal-deploy.exe with something other than $(daalRelayBusy)")
need(at_top(pre_i, "!insertmacro DAAL_STOP_AND_RESTORE") and at_top(pre_u, "!insertmacro DAAL_STOP_AND_RESTORE"),
     "PREINSTALL or PREUNINSTALL does not run DAAL_STOP_AND_RESTORE unconditionally")
PY
      )
      grep -qxF '!define INSTALLERICON "/src/client-shell/tauri/src-tauri/icons/icon.ico"' "$nsi" || bad "$(basename "$nsi"): the installer icon is not icons/icon.ico"
      grep -qxF '!define SIDEBARIMAGE "/src/client-shell/tauri/packaging/windows/nsis/sidebar.bmp"' "$nsi" || bad "$(basename "$nsi"): no Daal sidebar image"
    done
    # In each installer: the Welcome/Finish picture is Daal's, and the
    # uninstaller it writes carries Daal's icon, not an NSIS stock one.
    # (MUI's default is modern-uninstall.ico; the uninstaller's icon data
    # sits in the installer's LZMA stream, which 7z 16.02 does not show as
    # a file, so the stream is decoded here. No image of any stock .ico may
    # be in it: checked on 2026-12-17 against a test installer with the
    # default icon, all 7 images of modern-uninstall.ico found. Every image
    # of icons/icon.ico must be there as NSIS writes the uninstaller's
    # icon, each one right after its size (DWORD) and an offset (DWORD);
    # daal-desktop.exe's own copy of the icon in the same stream has no
    # such frame, so it does not count.)
    for d in "$xt"/*/; do
      [ -d "$d" ] || continue
      n="$(basename "$d")"
      cmp -s "$d/\$PLUGINSDIR/modern-wizard.bmp" "$SRC/client-shell/tauri/packaging/windows/nsis/sidebar.bmp" \
        || bad "$n: its Welcome/Finish picture is not packaging/windows/nsis/sidebar.bmp"
      if ! python3 - "$out/$n.exe" "$SRC_TAURI/icons/icon.ico" /usr/share/nsis/Contrib/Graphics/Icons/*.ico <<'PY'
import lzma, struct, sys
exe = open(sys.argv[1], "rb").read()
def images(f):
    ico = open(f, "rb").read()
    out = []
    for i in range(struct.unpack("<H", ico[4:6])[0]):
        size, off = struct.unpack("<II", ico[6 + 16 * i + 8:6 + 16 * i + 16])
        out.append(ico[off:off + size])
    return out
ours = images(sys.argv[2])
imgs = [(f, x) for f in sys.argv[3:] for x in images(f)]
framed = set()
h = exe.find(b"\xef\xbe\xad\xdeNullsoftInst") - 4
data = exe[h + 28:]
p = data[0]
dec = lzma.LZMADecompressor(lzma.FORMAT_RAW, filters=[{"id": lzma.FILTER_LZMA1,
      "dict_size": int.from_bytes(data[1:5], "little"), "lc": p % 9, "lp": (p % 45) // 9, "pb": p // 45}])
keep = max(len(x) for x in [x for _, x in imgs] + ours) + 8
tail, pos, total, hits = b"", 5, 0, set()
while pos < len(data):
    try:
        out = dec.decompress(data[pos:pos + (1 << 20)])
    except lzma.LZMAError:
        break
    pos += 1 << 20
    total += len(out)
    buf = tail + out
    hits |= {f for f, x in imgs if x in buf}
    for k, x in enumerate(ours):
        i = buf.find(x)
        while i >= 8:
            if buf[i - 8:i - 4] == struct.pack("<I", len(x)):
                framed.add(k)
                break
            i = buf.find(x, i + 1)
    tail = buf[-keep:]
missing = [len(ours[k]) for k in range(len(ours)) if k not in framed]
if h < 0 or total < 1000000 or hits or missing:
    print("decoded %d bytes; stock icons inside: %s; images of icon.ico (by size) not there as the uninstaller's icon: %s"
          % (total, sorted(hits), missing), file=sys.stderr)
    sys.exit(1)
PY
      then
        bad "$n: its uninstaller's icon is not icons/icon.ico (or an NSIS stock icon is inside, or its data could not be decoded)"
      fi
    done
    # ... and MUI reads hooks.nsh's MUI_UNICON: the include comes before the
    # script's first page, and nothing else defines it.
    for nsi in "$out"/.installer-small.nsi "$out"/.installer-full.nsi; do
      [ -f "$nsi" ] || continue
      inc="$(grep -n '^!include "/src/client-shell/tauri/packaging/windows/nsis/hooks.nsh"$' "$nsi" | head -n1 | cut -d: -f1)"
      pg="$(grep -n 'insertmacro MUI_\(UN\)\?PAGE_' "$nsi" | head -n1 | cut -d: -f1)"
      { [ -n "$inc" ] && [ -n "$pg" ] && [ "$inc" -lt "$pg" ]; } || bad "$(basename "$nsi"): hooks.nsh is not included before the first page"
      if grep -q 'MUI_UNICON' "$nsi"; then bad "$(basename "$nsi") defines MUI_UNICON itself"; fi
    done
    if [ -f "$out/.installer-small.nsi" ] && [ -f "$out/.installer-full.nsi" ]; then
      grep -qxF '!define INSTALLWEBVIEW2MODE "embedBootstrapper"' "$out/.installer-small.nsi" || bad "the small installer is not embedBootstrapper"
      grep -qxF '!define INSTALLWEBVIEW2MODE "offlineInstaller"' "$out/.installer-full.nsi" || bad "the full installer is not offlineInstaller"
      dl="$(diff "$out/.installer-small.nsi" "$out/.installer-full.nsi" | grep -c '^[<>]' || true)"
      [ "$dl" = 6 ] || bad "the two installer scripts differ in $dl lines, want 3 changed"
    fi
    [ "$fail" = 0 ] || die "Windows checks failed"
    say "Windows checks passed"
    ;;

  verify-tools)
    # M3.5, M4.4: the bundler's own downloads (nsis_tauri_utils.dll, the
    # WebView2 bootstrapper and offline installer, linuxdeploy and its
    # plugins) sit in its tool cache, $HOME/.cache/tauri, and are used by
    # every offline build. Each file there must match its pin in
    # tools/release/desktop/tools.sha256 ("<sha256>  <path below the
    # cache>"); a missing pin or a mismatch refuses the build. Copies of
    # the image's own NSIS files (apt) must equal them byte for byte.
    # WebView2 files must also carry Microsoft's Authenticode signature,
    # verified up to the pinned roots (authenticode_microsoft).
    #
    # `verify-tools windows` (before and after every Windows bundler run)
    # also needs the three Windows files to be there, pinned:
    # nsis_tauri_utils.dll (and equal to the SHA1 the bundler pins), the
    # WebView2 bootstrapper, and exactly one WebView2 offline installer.
    tools="$HOME/.cache/tauri"
    pins="$SRC/tools/release/desktop/tools.sha256"
    windows=0
    [ "${1:-}" = windows ] && windows=1
    fail=0
    bad() { echo "in-container: CHECK FAILED: $*" >&2; fail=1; }
    [ -f "$pins" ] || die "no $pins"
    if [ ! -d "$tools" ]; then
      [ "$windows" = 0 ] || die "the bundler's tool cache is empty: run build-desktop.sh --fetch-windows-tools first"
      say "the bundler's tool cache is empty; nothing to check (an offline build cannot download)"
      exit 0
    fi
    if [ "$windows" = 1 ]; then
      for rel in NSIS/Plugins/x86-unicode/additional/nsis_tauri_utils.dll MicrosoftEdgeWebview2Setup.exe; do
        [ -f "$tools/$rel" ] || bad "$rel is not in the bundler's cache (build-desktop.sh --fetch-windows-tools)"
        awk -v p="$rel" '$1 !~ /^#/ && $2 == p {f=1} END {exit f ? 0 : 1}' "$pins" || bad "$rel has no pin in tools.sha256"
      done
      dll="$tools/NSIS/Plugins/x86-unicode/additional/nsis_tauri_utils.dll"
      if [ -f "$dll" ]; then
        sha1="$(sha1sum "$dll" | cut -d' ' -f1 | tr 'a-f' 'A-F')"
        [ "$sha1" = 75197FEE3C6A814FE035788D1C34EAD39349B860 ] || bad "nsis_tauri_utils.dll: sha1 $sha1, not the bundler's pin"
      fi
      off="$(offline_webview2_rel)"
      if [ "$(printf '%s' "$off" | grep -c .)" != 1 ]; then
        bad "tools.sha256 must pin exactly one x64/<GUID>/MicrosoftEdgeWebView2RuntimeInstallerX64.exe (has: $(echo $off))"
      elif [ ! -f "$tools/$off" ]; then
        bad "$off is not in the bundler's cache (build-desktop.sh --fetch-windows-tools)"
      fi
    fi
    n=0
    while IFS= read -r -d '' f; do
      rel="${f#"$tools"/}"
      n=$((n + 1))
      case "$rel" in
        NSIS/*/additional/*) ;;
        NSIS/*)
          sys="/usr/share/nsis/${rel#NSIS/}"
          if [ -f "$sys" ] && cmp -s "$f" "$sys"; then continue; fi
          bad "$rel is not a copy of the image's NSIS file ${sys}"
          continue ;;
      esac
      want="$(awk -v p="$rel" '$1 !~ /^#/ && $2 == p {print $1}' "$pins")"
      if [ -z "$want" ]; then
        bad "$rel has no pin in tools.sha256 (check where it came from, then pin its sha256)"
        continue
      fi
      got="$(sha256sum "$f" | cut -d' ' -f1)"
      [ "$got" = "$want" ] || bad "$rel: sha256 $got, pinned $want"
      case "$rel" in
        *[Ww]eb[Vv]iew2*.exe|*Webview2*/*.exe|*WebView2*/*.exe) authenticode_microsoft "$f" ;;
      esac
    done < <(find "$tools" -type f -print0)
    [ "$fail" = 0 ] || die "the bundler's tool cache holds unpinned, changed or missing files ($tools)"
    say "bundler tools: $n files, every one pinned or the image's own$([ "$windows" = 1 ] && echo '; the three Windows tools present')"
    ;;

  nsis-installers)
    # M4.4, M4.6: both installers, from the bundler's installer.nsi.
    #   Daal_<v>_x64-setup.exe       the WebView2 bootstrapper (small)
    #   Daal_<v>_x64-setup-full.exe  the WebView2 Standalone installer
    #                                inside: the one handed out by default
    #
    # 1. The upgrade fix (review 2026-12-17, "a normal upgrade wipes the
    # autostart choice"). When an older or newer Daal is installed, the
    # template's reinstall page preselects "uninstall the current version
    # first" and then runs the OLD uninstaller with `_?=<dir>` but without
    # /UPDATE (the template appends /UPDATE only when this installer was
    # itself started with /UPDATE, which only Tauri's updater does; Daal has
    # none). So the old uninstaller did a full uninstall: our
    # PREUNINSTALL deleted the prefs file (autostart "already seeded"),
    # StartupApproved and RunOnce, the template deleted the Run value, the
    # shortcuts (unpinning them) and showed its "delete app data" page in
    # the middle of the upgrade; the new version then seeded start at login
    # ON again (D12). This installer always reinstalls right after that
    # uninstall, so it is an uninstall for an update, every time: exactly
    # ONE line of the bundler's script is changed so the old uninstaller
    # gets `/UPDATE /P` (every Tauri 2 uninstaller understands both: keep
    # Run, shortcuts, pins, app data, and the hook keeps the rest; /P skips
    # its confirm page). The template's own /P line may add a second /P in
    # a passive install, which is harmless. OUTFILE is renamed too.
    #
    # 1b. The uninstaller's confirm page in Persian (VM run 2026-12-17): the
    # SHOW function the template gives that page, un.ConfirmShow, becomes
    # hooks.nsh's un.DaalConfirmShow, which calls it and then fixes the
    # right-to-left layout (the folder path, the "page data" box). No hook
    # or setting reaches that page once it is shown; one line changed.
    #
    # 2. The full installer: the patched script with three more defines
    # changed. Why not the bundler's own offlineInstaller mode:
    # tauri-bundler 2.8.1 (CLI 2.10.1; windows/util.rs webview2_guid_path)
    # sends a HEAD request to Microsoft's fwlink on EVERY build to learn
    # the download's <GUID>/<file name>, even when that file is already in
    # its cache, so that mode cannot build with --network none. So the
    # bundler runs once, in embedBootstrapper mode (no network: the
    # bootstrapper's cache path is fixed), and its installer.nsi is the base:
    #   INSTALLWEBVIEW2MODE    embedBootstrapper -> offlineInstaller
    #   WEBVIEW2INSTALLERPATH  ""                -> the pinned offline installer
    #   OUTFILE                                  -> nsis-output-full.exe
    # The template's offlineInstaller branch then embeds that file.
    #
    # The makensis call is the bundler's (seen with a wrapper on 2026-12-17:
    # cwd nsis/x64, `-INPUTCHARSET UTF8 -OUTPUTCHARSET UTF8 -V1 <abs nsi>`,
    # no NSIS variables in the environment), with -V2 for the warnings. The
    # bundler's own installer (bundle/nsis/*-setup.exe) is not used. The
    # output is not byte for byte reproducible (makensis stamps the plugin
    # DLLs it embeds with the time of the run), so verify-windows compares
    # what the two installers carry instead: the same files, but the
    # WebView2 one.
    x64="$CARGO_TARGET_DIR/x86_64-pc-windows-gnu/release/nsis/x64"
    nsi="$x64/installer.nsi"
    [ -f "$nsi" ] || die "nsis-installers: no installer.nsi from the bundler run"
    grep -qxF '!define INSTALLWEBVIEW2MODE "embedBootstrapper"' "$nsi" \
      || die "nsis-installers: installer.nsi was not made in embedBootstrapper mode"
    off="$(offline_webview2_rel)"
    [ "$(printf '%s' "$off" | grep -c .)" = 1 ] && [ -f "$HOME/.cache/tauri/$off" ] \
      || die "nsis-installers: no single pinned WebView2 offline installer (verify-tools windows)"
    offabs="$HOME/.cache/tauri/$off"
    small="$x64/installer-small.nsi"
    full="$x64/installer-full.nsi"
    rm -f "$x64/nsis-output-small.exe" "$x64/nsis-output-full.exe" "$small" "$full"
    awk '
      $0 == "      ${IfThen} $UpdateMode = 1 ${|} StrCpy $R1 \"$R1 /UPDATE\" ${|} ; append /UPDATE" {
        print "      StrCpy $R1 \"$R1 /UPDATE /P\" ; Daal: an uninstall for the update that follows (in-container.sh nsis-installers)"; a++; next }
      $0 == "!define OUTFILE \"nsis-output.exe\"" { print "!define OUTFILE \"nsis-output-small.exe\""; b++; next }
      $0 == "!define MUI_PAGE_CUSTOMFUNCTION_SHOW un.ConfirmShow" {
        print "!define MUI_PAGE_CUSTOMFUNCTION_SHOW un.DaalConfirmShow ; Daal: hooks.nsh, runs un.ConfirmShow, then the right-to-left fixes (in-container.sh nsis-installers)"; c++; next }
      { print }
      END { if (a != 1 || b != 1 || c != 1) exit 1 }' "$nsi" > "$small" \
      || die "nsis-installers: installer.nsi does not have the /UPDATE line, OUTFILE and the confirm page SHOW line exactly once (a new bundler template?)"
    n="$(diff "$nsi" "$small" | grep -c '^>' || true)"
    [ "$n" = 3 ] || die "nsis-installers: $n lines of the small script differ from the bundler's, want 3"
    awk -v p="$offabs" '
      $0 == "!define INSTALLWEBVIEW2MODE \"embedBootstrapper\"" { print "!define INSTALLWEBVIEW2MODE \"offlineInstaller\""; a++; next }
      $0 == "!define WEBVIEW2INSTALLERPATH \"\"" { print "!define WEBVIEW2INSTALLERPATH \"" p "\""; b++; next }
      $0 == "!define OUTFILE \"nsis-output-small.exe\"" { print "!define OUTFILE \"nsis-output-full.exe\""; c++; next }
      { print }
      END { if (a != 1 || b != 1 || c != 1) exit 1 }' "$small" > "$full" \
      || die "nsis-installers: installer.nsi does not have each of the three defines exactly once"
    n="$(diff "$small" "$full" | grep -c '^>' || true)"
    [ "$n" = 3 ] || die "nsis-installers: $n lines of the full script differ from the small one, want 3"
    for s in "$small" "$full"; do
      (cd "$x64" && env -u NSISDIR -u NSISCONFDIR makensis -INPUTCHARSET UTF8 -OUTPUTCHARSET UTF8 -V2 "$s" >&2)
    done
    [ -f "$x64/nsis-output-small.exe" ] && [ -f "$x64/nsis-output-full.exe" ] || die "nsis-installers: makensis made no installer"
    say "nsis-installers: small $(stat -c %s "$x64/nsis-output-small.exe") bytes, full $(stat -c %s "$x64/nsis-output-full.exe") bytes, WebView2 offline installer $off"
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
    # glibc floor: 2.35 (Ubuntu 22.04). A root with no ELF, or no answer
    # from objdump, is a failure, never a silent pass (an empty extract
    # would otherwise sort below 2.35).
    # objdump answers 1 for the static daal-deploy (no dynamic symbols):
    # not an error, and it may come last in the list.
    for root in "$tmp/deb" "$tmp/rpm"; do
      elfs="$(elf_files "$root")"
      n="$(printf '%s' "$elfs" | grep -c . || true)"
      for want in daal-desktop daal daal-deploy libdaalcore.so libcronet.so; do
        printf '%s\n' "$elfs" | has "/$want\$" || bad "$(basename "$root"): no $want among its ELF files"
      done
      max=""
      [ "$n" -gt 0 ] && max="$(printf '%s\n' "$elfs" | while IFS= read -r f; do objdump -T "$f" || true; done 2>/dev/null \
        | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/GLIBC_//' | sort -V | tail -n1)"
      say "$(basename "$root"): $n ELF files; highest GLIBC_ symbol version ${max:-none}"
      if [ -z "$max" ]; then
        bad "$(basename "$root"): no GLIBC_ symbol version found (empty or unreadable package)"
      elif [ "$(printf '%s\n2.35\n' "$max" | sort -V | tail -n1)" != "2.35" ]; then
        bad "$(basename "$root") needs GLIBC_$max (> 2.35)"
      fi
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
    # The daal command (M2.2): /usr/bin/daal in both, no window library
    # linked; the systemd user unit, not enabled (M2.3).
    for root in "$tmp/deb" "$tmp/rpm"; do
      r="$(basename "$root")"
      if [ -x "$root/usr/bin/daal" ]; then
        bash "$SRC/tools/check-cli-linkage.sh" "$root/usr/bin/daal" || bad "$r: /usr/bin/daal links a window library"
      else
        bad "$r: no /usr/bin/daal"
      fi
      [ -f "$root/usr/lib/systemd/user/daal.service" ] || bad "$r: no /usr/lib/systemd/user/daal.service"
      # The publisher helper beside daal-desktop and daal, as built.
      if [ -x "$root/usr/bin/daal-deploy" ]; then
        deploy_checks "$root/usr/bin/daal-deploy" || bad "$r: /usr/bin/daal-deploy fails its checks (above)"
        cmp -s "$root/usr/bin/daal-deploy" "$SRC_TAURI/binaries/daal-deploy-x86_64-unknown-linux-gnu" || bad "$r: /usr/bin/daal-deploy is not the one built"
      else
        bad "$r: no /usr/bin/daal-deploy"
      fi
      if find "$root" -path '*systemd*' -name '*.wants' | has .; then bad "$r: enables a systemd unit"; fi
    done
    n_engine="$(find "$tmp/deb" -name libdaalcore.so | wc -l)"
    n_cronet="$(find "$tmp/deb" -name libcronet.so | wc -l)"
    [ "$n_engine" = 1 ] || bad "deb has $n_engine libdaalcore.so"
    [ "$n_cronet" = 1 ] || bad "deb has $n_cronet libcronet.so"
    if find "$tmp/deb" -path '*resources*' -name 'README*' | has .; then bad "deb carries a README from resources/"; fi
    if find "$tmp/deb" -name '*.dll' | has .; then bad "deb carries a .dll"; fi
    # Every ELF in both packages (M3.6): no build paths, no login.
    for root in "$tmp/deb" "$tmp/rpm"; do
      while IFS= read -r f; do
        [ -n "$f" ] || continue
        no_build_traces "$f" "$user"
      done <<< "$(elf_files "$root")"
    done
    for f in $(find "$tmp/deb" -type f -name 'daal-desktop' -o -type f -name 'libdaalcore.so'); do
      if grep -aqF daal-fieldtest-compiled-v1 "$f"; then bad "$(basename "$f") carries the field-test sentinel"; fi
    done
    for d in $(find "$tmp/deb" -name '*.desktop'); do desktop-file-validate "$d" || bad "$(basename "$d") does not validate"; done
    # The menu entry, the icons and the MIME types (M3.4).
    de="$tmp/deb/usr/share/applications/Daal.desktop"
    for want in 'Categories=Network;' 'StartupWMClass=daal-desktop' 'Exec=daal-desktop %f' 'Icon=daal-desktop' \
                'MimeType=application/vnd.daal.sbp;application/vnd.daal.sbpx;'; do
      grep -qxF -- "$want" "$de" 2>/dev/null || bad "Daal.desktop lacks the line '$want'"
    done
    if grep -q '^Comment' "$de" 2>/dev/null; then bad "Daal.desktop has a Comment (spec D20)"; fi
    for s in 16 24 32 48 64 128 256 512; do
      [ -f "$tmp/deb/usr/share/icons/hicolor/${s}x${s}/apps/daal-desktop.png" ] || bad "deb: no ${s}x${s} icon"
      if [ -f "$tmp/deb/usr/share/icons/hicolor/${s}x${s}/apps/daal-desktop.png" ]; then
        got="$(file -b "$tmp/deb/usr/share/icons/hicolor/${s}x${s}/apps/daal-desktop.png" | grep -o '[0-9]* x [0-9]*')"
        [ "$got" = "$s x $s" ] || bad "deb: the ${s}x${s} icon is $got"
      fi
    done
    [ -f "$tmp/deb/usr/share/icons/hicolor/scalable/apps/daal-desktop.svg" ] || bad "deb: no scalable icon"
    if find "$tmp/deb/usr/share/icons" -path '*@2*' | has .; then bad "deb: an @2 icon folder (a 2x icon filed under a wrong size)"; fi
    mx="$tmp/deb/usr/share/mime/packages/org.daal.desktop.xml"
    if [ -f "$mx" ]; then
      # The file-type name is desktop.file_type in the shared strings.
      for l in en fa; do
        s="$(jq -r .file_type "$SRC/client-shared/i18n/desktop.$l.json")"
        if [ "$l" = en ]; then pat="<comment>$s</comment>"; else pat="<comment xml:lang=\"fa\">$s</comment>"; fi
        [ "$(grep -cF -- "$pat" "$mx")" = 2 ] || bad "org.daal.desktop.xml: the $l comment is not desktop.file_type ('$s') for both types"
      done
      mdb="$tmp/mime"; mkdir -p "$mdb/packages"; cp "$mx" "$mdb/packages/"
      update-mime-database "$mdb" >/dev/null 2>&1 || bad "update-mime-database rejects org.daal.desktop.xml"
      grep -q 'application/vnd.daal.sbpx' "$mdb/magic" 2>/dev/null || bad "the .sbpx magic did not reach the MIME database"
    else
      bad "deb: no /usr/share/mime/packages/org.daal.desktop.xml"
    fi
    for root in "$tmp/rpm"; do
      [ -f "$root/usr/share/mime/packages/org.daal.desktop.xml" ] || bad "rpm: no MIME XML"
      [ -f "$root/usr/share/icons/hicolor/scalable/apps/daal-desktop.svg" ] || bad "rpm: no scalable icon"
      cmp -s "$root/usr/share/applications/Daal.desktop" "$de" || bad "rpm: Daal.desktop differs from the deb's"
    done
    # Maintainer scripts: none (the distributions' triggers rebuild the
    # MIME, menu and icon caches; proxy mode needs no privileges).
    mkdir -p "$tmp/ctl" && dpkg-deb -e "$deb" "$tmp/ctl"
    for s in preinst postinst prerm postrm; do [ -e "$tmp/ctl/$s" ] && bad "deb has a $s script"; done
    if rpm -qp --scripts "$rpmf" 2>/dev/null | has -E 'scriptlet'; then bad "rpm has scriptlets"; fi

    # The AppImage (M3.5): extracted, held to the same rules.
    img="$(ls "$out"/*.AppImage 2>/dev/null | head -n1)"
    if [ -z "$img" ]; then
      bad "no AppImage in $out"
    else
      cp "$img" "$tmp/Daal.AppImage" && chmod +x "$tmp/Daal.AppImage"
      (cd "$tmp" && ./Daal.AppImage --appimage-extract >/dev/null 2>&1) || bad "AppImage: --appimage-extract failed"
      ai="$tmp/squashfs-root"
      elfs="$(elf_files "$ai")"
      n="$(printf '%s' "$elfs" | grep -c . || true)"
      for want in usr/bin/daal-desktop usr/bin/daal usr/bin/daal-deploy usr/lib/Daal/resources/libdaalcore.so usr/lib/Daal/resources/libcronet.so; do
        printf '%s\n' "$elfs" | has -x "$ai/$want" || bad "AppImage: no $want"
      done
      max=""
      [ "$n" -gt 0 ] && max="$(printf '%s\n' "$elfs" | while IFS= read -r f; do objdump -T "$f" || true; done 2>/dev/null \
        | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/GLIBC_//' | sort -V | tail -n1)"
      say "AppImage: $n ELF files; highest GLIBC_ symbol version ${max:-none}; $(stat -c %s "$img") bytes"
      if [ -z "$max" ]; then
        bad "AppImage: no GLIBC_ symbol version found"
      elif [ "$(printf '%s\n2.35\n' "$max" | sort -V | tail -n1)" != "2.35" ]; then
        bad "AppImage needs GLIBC_$max (> 2.35)"
        printf '%s\n' "$elfs" | while IFS= read -r f; do
          objdump -T "$f" 2>/dev/null | grep -q "GLIBC_$max" && echo "  needs GLIBC_$max: ${f#"$ai"/}" >&2
        done
      fi
      [ "$(find "$ai" -name libdaalcore.so | wc -l)" = 1 ] || bad "AppImage: libdaalcore.so is not there exactly once"
      [ "$(find "$ai" -name libcronet.so | wc -l)" = 1 ] || bad "AppImage: libcronet.so is not there exactly once"
      if find "$ai" -name '*.dll' | has .; then bad "AppImage carries a .dll"; fi
      if find "$ai" -path '*resources*' -name 'README*' | has .; then bad "AppImage carries a README from resources/"; fi
      [ -e "$ai/usr/lib/libayatana-appindicator3.so.1" ] || bad "AppImage: no usr/lib/libayatana-appindicator3.so.1 (tray)"
      # Our files are the deb's, byte for byte: linuxdeploy neither
      # stripped nor patched the engine, Cronet, the daal command or daal-deploy.
      for f in usr/lib/Daal/resources/libdaalcore.so usr/lib/Daal/resources/libcronet.so usr/lib/Daal/resources/libcronet.so.stamp usr/bin/daal usr/bin/daal-deploy; do
        cmp -s "$ai/$f" "$tmp/deb/$f" || bad "AppImage: $f differs from the deb's"
      done
      bash "$SRC/tools/check-cli-linkage.sh" "$ai/usr/bin/daal" || bad "AppImage: usr/bin/daal links a window library"
      if grep -aqF daal-fieldtest-compiled-v1 "$ai/usr/lib/Daal/resources/libdaalcore.so" "$ai/usr/bin/daal-desktop"; then
        bad "AppImage: the field-test sentinel"
      fi
      # Build traces: our programs in full; the libraries linuxdeploy
      # copied from Ubuntu's packages for the build login and this
      # container's paths.
      while IFS= read -r f; do
        [ -n "$f" ] || continue
        case "${f#"$ai"/}" in
          usr/bin/daal-desktop|usr/bin/daal|usr/bin/daal-deploy|usr/lib/Daal/resources/*) no_build_traces "$f" "$user" ;;
          *)
            # Ubuntu's own binaries: only this build's paths count (the
            # login as a bare word occurs in ICU's and WebKit's data).
            for enc in s l; do
              for pat in /work/home /src/client-shell ${user:+/home/$user}; do
                if strings -a -e"$enc" "$f" | has -F -- "$pat"; then bad "AppImage: ${f#"$ai"/} contains '$pat'"; fi
              done
            done ;;
        esac
      done <<< "$elfs"
      if find "$ai" -type l -lname '/*' | has .; then bad "AppImage: absolute links: $(find "$ai" -type l -lname '/*' | sed "s|$ai/||" | tr '\n' ' ')"; fi
      got="$(file -bL "$ai/.DirIcon" | grep -o '[0-9]* x [0-9]*')"
      [ "$got" = "512 x 512" ] || bad "AppImage: .DirIcon is '$got', want the 512 px icon"
      ad="$(ls "$ai"/*.desktop 2>/dev/null | head -n1)"
      if [ -n "$ad" ]; then
        desktop-file-validate "$ad" || bad "AppImage: $(basename "$ad") does not validate"
        # appimagetool adds X-AppImage-Version; nothing else may differ.
        grep -v '^X-AppImage-Version=' "$ad" | cmp -s - "$de" || bad "AppImage: $(basename "$ad") differs from the deb's menu entry"
      else
        bad "AppImage: no .desktop at its root"
      fi
      if grep -rqs 'GDK_BACKEND' "$ai/apprun-hooks" 2>/dev/null; then say "AppImage: an AppRun hook sets GDK_BACKEND: $(grep -rhs 'GDK_BACKEND' "$ai/apprun-hooks" | head -n1)"; fi
      # `Daal.AppImage status` reaches `daal` (D6): nothing runs, exit 3.
      r=0; o="$(cd "$tmp" && HOME="$tmp/h" XDG_RUNTIME_DIR= ./Daal.AppImage --appimage-extract-and-run status 2>&1)" || r=$?
      [ "$r" = 3 ] || bad "AppImage: 'status' exit $r, want 3 (not running): $o"
      say "AppImage: 'status' -> exit $r: $(printf '%s' "$o" | head -n1)"
    fi
    say "deb contents:"; dpkg-deb -c "$deb" | awk '{print "  " $NF}' >&2
    [ "$fail" = 0 ] || die "Linux checks failed"
    say "Linux checks passed"
    ;;

  *) die "unknown step '$step'" ;;
esac
