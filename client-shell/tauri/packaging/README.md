# Desktop packaging

How the desktop app becomes installers: `specs/desktop-packaging-v1.md`.
Everything is built by `tools/release/build-desktop.sh` inside the
`daal-desktop-build:jammy` container (`tools/release/desktop/Dockerfile.jammy`).

| Target | Artefact | How |
|---|---|---|
| Windows 10/11 x64 | `Daal_<v>_x64-setup-full.exe` (WebView2 offline installer inside; the one to hand out) | Tauri NSIS bundler, `x86_64-pc-windows-gnu` |
| Windows 10/11 x64 | `Daal_<v>_x64-setup.exe` (WebView2 bootstrapper inside; needs Microsoft reachable when WebView2 is missing) | same |
| Linux x86_64 | `Daal_<v>_amd64.deb` (the main Linux package), `Daal-<v>-1.x86_64.rpm` | Tauri deb/rpm bundlers, built on Ubuntu 22.04 (glibc 2.35 floor) |
| Linux x86_64 | `Daal_<v>_amd64.AppImage` (no install; about 116 MB) | Tauri AppImage bundler (linuxdeploy), then packed again (below) |

No 32-bit Windows build. Proxy mode needs no privileges: no setuid
helper, no maintainer scripts.

## Layout

```
packaging/
├── README.md                     this file
├── tauri.release.linux.json      release-only config (resources map, the daal command), passed with --config
├── tauri.release.windows.json    release-only config (resources map), passed with --config
├── linux/
│   ├── daal.desktop.hbs          the menu entry (deb, rpm, AppImage): Categories=Network;, Exec=daal-desktop %f, StartupWMClass=daal-desktop, no Comment (spec D20)
│   ├── daal-desktop.svg          the scalable icon (tools/gen-desktop-icons.py)
│   ├── mime/org.daal.desktop.xml the .sbp/.sbpx types, "Daal file" / «فایل دال» (desktop.file_type)
│   └── systemd/daal.service      a systemd user unit for `daal run`, installed, never enabled (spec M2.3)
└── windows/nsis/
    ├── hooks.nsh                 installer/uninstaller hooks (spec M4.6, first version)
    └── Farsi.nsh                 the installer's Persian strings (NSIS language "Farsi")
```

Config that every build of an OS needs lives beside `tauri.conf.json`:
`src-tauri/tauri.windows.conf.json` (NSIS settings, file associations)
and `src-tauri/tauri.linux.conf.json` (bundle targets, icons, file
associations, deb/rpm fields and the files above). Resource maps
point at `src-tauri/stage/<os>-x64/`, which only the release script
fills; that is why they are release-only (spec D30).

## The `daal` command (Linux)

The deb and rpm install `/usr/bin/daal` beside `/usr/bin/daal-desktop`
(spec M2). It is the `daal-cli` crate in the root workspace
(`client-shell/tauri/daal-cli`), built by the release script into
`src-tauri/binaries/daal-x86_64-unknown-linux-gnu` and bundled through
`externalBin`. It links no window library (`tools/check-cli-linkage.sh`).
`daal-desktop status` (and any other verb) runs `daal` beside it.

`daal run` runs Daal without a window: the engine, proxy mode and the
control channel, nothing else. The system proxy is left alone unless
`--system-proxy`. The packages also install
`/usr/lib/systemd/user/daal.service` for it; nothing enables it. A user
unit stops at logout unless lingering is on (`loginctl enable-linger
$USER`); the unit's header says so.

Windows has no `daal` in v1 (spec D26); `--check-windows` keeps it
compiling.

## Linux packages (spec M3)

What the deb and rpm install, besides the two programs and
`/usr/lib/Daal/resources/{libdaalcore.so,libcronet.so}`:

- `/usr/share/applications/Daal.desktop` from `linux/daal.desktop.hbs`.
  `StartupWMClass=daal-desktop` is the window's app id (spec D5), so the
  dash and Alt-Tab show Daal's icon.
- Icons in `/usr/share/icons/hicolor/`: 16, 24, 32, 48, 64, 128, 256 and
  512 px and `scalable/`, all named `daal-desktop`, all the teal app icon
  (spec D18). The PNGs live in `src-tauri/icons/` (the 32/128/512 ones
  every OS shares, the rest in `icons/linux/`); `tools/gen-desktop-icons.py`
  draws every size from `client-shared/branding/daal-app-icon-1024.png`
  (`--check` compares). The window icon is the 512 px one (first PNG in the
  icon list, spec D18).
- `/usr/share/mime/packages/org.daal.desktop.xml`: `application/vnd.daal.sbp`
  (`*.sbp`, a zip) and `application/vnd.daal.sbpx` (`*.sbpx`, or the
  `DSBP\0\1` magic), and `MimeType=` in the menu entry, so a double-clicked
  file opens in Daal.
- No maintainer scripts. dpkg's and rpm's triggers rebuild the MIME, menu
  and icon caches.

Depends (deb): `libwebkit2gtk-4.1-0`, `libgtk-3-0`,
`libayatana-appindicator3-1` (added by Tauri), `libglib2.0-bin`
(`gsettings`, the system proxy), `dconf-gsettings-backend`,
`gsettings-desktop-schemas`, `xdg-utils`; Recommends
`gnome-keyring | kwalletmanager`. No `Homepage` (spec D20).

### The AppImage

- Built by Tauri's AppImage bundler with linuxdeploy and its gtk plugin.
  Their files are fetched once by `build-desktop.sh --fetch` and pinned in
  `tools/release/desktop/tools.sha256`; builds are offline and refuse an
  unpinned or changed tool.
- linuxdeploy strips and patches every ELF file in the image, which would
  change the engine and Cronet (`libcronet.so` would no longer match its
  stamp). `in-container.sh appimage-repack` puts them (and `daal`) back
  byte for byte, makes the icon links relative, and packs the image again
  with the appimagetool built into the pinned linuxdeploy.
- That appimagetool (2023) embeds the older AppImage runtime, which needs
  **libfuse2** to mount the image. Ubuntu 22.04 desktops have it; Ubuntu
  24.04 and newer do not. Without it: `sudo apt install libfuse2`, or run
  `./Daal_<v>_amd64.AppImage --appimage-extract-and-run`. (The newer,
  static runtime would need one more download, from AppImage's GitHub
  releases, that is not approved.) The deb stays the main Linux package.
- Tauri's gtk hook sets `GDK_BACKEND=x11` (and the Adwaita theme): on
  Wayland the AppImage runs under XWayland.
- AppRun points `LD_LIBRARY_PATH`, `GSETTINGS_SCHEMA_DIR`, `PATH` and the
  GTK variables into the image. The PC's own programs Daal starts
  (`gsettings` for the system proxy, `gio`, `xdg-open`) get those taken
  out again (`daal-desktop-core/src/hostenv.rs`); with them, `gsettings`
  silently wrote to a memory store.
- `Daal.AppImage status` (any `daal` verb) runs the `daal` inside it
  (spec D6); there is no custom AppRun.
- At its first start from `$APPIMAGE` (release builds) Daal writes its own
  menu entry, `~/.local/share/applications/daal-desktop.desktop` (Exec =
  the AppImage), and the hicolor icons under `~/.local/share/icons/`; when
  the file moves, the entry follows. Every package also puts a launcher on
  the person's desktop folder once (`daal.desktop`, marked trusted). A
  panic wipe removes what Daal wrote. (`daal-desktop-core/src/launcher.rs`,
  spec D22, M3.5 b.)

### Checks

`build-desktop.sh --linux` checks every package before it is copied out
(`in-container.sh verify-linux`): the glibc 2.35 floor over every ELF file
(deb, rpm and the extracted AppImage), one engine and one Cronet, the
engine, Cronet and `daal` in the AppImage equal to the deb's, no build
paths or login, the field-test sentinel absent, `daal` linking no window
library, `desktop-file-validate`, the menu-entry lines, every icon size,
the MIME XML (accepted by `update-mime-database`, its names equal to
`desktop.file_type`), no maintainer scripts, no absolute links in the
AppImage, `Daal.AppImage status` answering.

`tools/release/desktop/install-test.sh <dir>` installs the deb into a
fresh `ubuntu:22.04` container (and `ubuntu:24.04` when that image is
already here), checks the files, `xdg-mime` and the default application,
runs `daal --help`, `daal status`, a headless `daal run`, extracts and
runs the AppImage, then purges the package and checks nothing of it is
left.
