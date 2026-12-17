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
├── tauri.release.linux.json      release-only config (resources map, deb fields), passed with --config
├── tauri.release.windows.json    release-only config (resources map), passed with --config
└── windows/nsis/
    ├── hooks.nsh                 installer/uninstaller hooks (spec M4.6, first version)
    └── Farsi.nsh                 the installer's Persian strings (NSIS language "Farsi")
```

Config that every build of an OS needs lives beside `tauri.conf.json`:
`src-tauri/tauri.windows.conf.json` (NSIS settings, file associations)
and `src-tauri/tauri.linux.conf.json` (bundle targets). Resource maps
point at `src-tauri/stage/<os>-x64/`, which only the release script
fills; that is why they are release-only (spec D30).
