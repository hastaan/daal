# Desktop packaging

How the desktop app becomes installers: `specs/desktop-packaging-v1.md`.
Everything is built by `tools/release/build-desktop.sh` inside the
`daal-desktop-build:jammy` container (`tools/release/desktop/Dockerfile.jammy`).

| Target | Artefact | How |
|---|---|---|
| Windows 10/11 x64 | `Daal_<v>_x64-setup-full.exe` (WebView2 offline installer inside; the one to hand out) | Tauri NSIS bundler, `x86_64-pc-windows-gnu` |
| Windows 10/11 x64 | `Daal_<v>_x64-setup.exe` (WebView2 bootstrapper inside; needs Microsoft reachable when WebView2 is missing) | same |
| Linux x86_64 | `Daal_<v>_amd64.deb`, `Daal-<v>-1.x86_64.rpm` | Tauri deb/rpm bundlers, built on Ubuntu 22.04 (glibc 2.35 floor) |

No 32-bit Windows build. Proxy mode needs no privileges: no setuid
helper, no maintainer scripts.

## Layout

```
packaging/
├── README.md                     this file
├── tauri.release.linux.json      release-only config (resources map, the daal command, deb/rpm fields), passed with --config
├── tauri.release.windows.json    release-only config (resources map), passed with --config
├── linux/systemd/daal.service    a systemd user unit for `daal run`, installed, never enabled (spec M2.3)
└── windows/nsis/
    ├── hooks.nsh                 installer/uninstaller hooks (spec M4.6, first version)
    └── Farsi.nsh                 the installer's Persian strings (NSIS language "Farsi")
```

Config that every build of an OS needs lives beside `tauri.conf.json`:
`src-tauri/tauri.windows.conf.json` (NSIS settings, file associations)
and `src-tauri/tauri.linux.conf.json` (bundle targets). Resource maps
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
