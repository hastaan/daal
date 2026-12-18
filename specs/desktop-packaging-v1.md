# Desktop packaging v1: background running, CLI, Linux packages, Windows installer

## Status

Spec, 2026-12-17, branch `feat/desktop-packaging` (from main 7ed51ad0).
Nothing here is built yet. It is based on four read-only scout reports from
the same day (Windows, Linux packages, shell behaviour, CLI). Where this
spec relies on how an outside tool behaves (the Tauri bundler, NSIS,
WebView2, AppImage, Flatpak, MSIX), it says how sure that is and which
step proves it. Paths are relative to the repo root. `lib.rs` means
`client-shell/tauri/src-tauri/src/lib.rs` and `core/` means
`client-shell/tauri/daal-desktop-core/src/`.

(critic) Reviewed against the code on 2026-12-17. Every addition from that
review is marked "(critic)". Two path rules apply from here on:
- New packaging files named `packaging/...` in this spec live under the
  existing `client-shell/tauri/packaging/` (there is no repo-root
  `packaging/`). Tauri config paths are relative to `src-tauri/`, so they
  are written `../packaging/...` in the JSON (for example
  `installerHooks: "../packaging/windows/nsis/hooks.nsh"`). The stale
  `client-shell/tauri/packaging/README.md` (it still describes a setuid
  tun-helper and a portable zip) is rewritten in M3.3.
- `core/abi`, `core/engine` and the other Go paths still mean the repo-root
  `core/` Go module, not `daal-desktop-core/src/`.

## 1. Goal and owner decisions

Daal desktop (Tauri 2 shell + `client-ui` + the Go engine as a C shared
library, proxy mode per `specs/desktop-proxy-mode-v1.md`) has to reach
family PCs as real installers:

- **Windows 10/11:** an NSIS `setup.exe`.
- **Linux:** a `.deb`, plus an `.rpm` and an AppImage.

On both, the app has the right icon everywhere, a desktop or menu
shortcut, and runs in the background from the tray.

Owner decisions of 2026-12-17 (binding):

1. A Windows installer and Linux packages, with the correct app icon everywhere and a desktop shortcut.
2. Closing or minimizing keeps Daal running. It stays reachable from the tray (the Windows notification area, the Linux top bar).
3. A Linux CLI: `daal connect|disconnect|status|import FILE`, plus whatever else is natural. It drives the running app, and starts the app hidden in the tray if it is not running. There is also a headless `daal run` for machines with no desktop.
4. Start at login is a Settings switch, ON by default after install. Daal starts hidden in the tray and not connected. It reconnects only if it was connected when it last ran.
5. apt and app stores come later. Lay groundwork now (ids, metadata, packaging that converts cleanly). No store accounts.
6. No Windows CI job. Builds run locally in Docker: `ubuntu:22.04` is already pulled, apt installs happen inside containers, and there is no host sudo. Heavy jobs go one at a time through `tools/heavy.sh`. A Windows 11 VM under qemu/KVM tests the installer.
7. Users are family members in Iran on Windows 10/11, on old PCs with little RAM, and maybe on Linux. Installers travel by hand or through messaging apps. Anything the installer downloads may fail. Binaries are unsigned (SmartScreen: "More info → Run anyway").
8. Standing rules:
   - Never weaken signature, pin, rollback or expiry checks.
   - Never log secrets.
   - Screen text stays minimal (`docs/style/screen-text.md`) and Persian reads naturally (`docs/style/farsi.md`).
   - Add no new string unless it is needed, and every new string gets en + fa.

## 2. Decisions taken in this spec

Each decision below has a one-line reason. Items marked **(owner may
override)** are defaults the build follows unless the owner says otherwise
(§5).

| # | Topic | Decision | Reason |
|---|---|---|---|
| D1 | Windows Rust toolchain | Release build uses **`x86_64-pc-windows-gnu`** (mingw, `gcc-mingw-w64-x86-64` win32 thread model) in the container. `x86_64-pc-windows-msvc` with `cargo-xwin` is the fallback, and only if spike S2 fails **and** the owner accepts the Microsoft CRT/SDK licence that xwin downloads. | The target and mingw are already on the host. The engine DLL is mingw-built already (measured: 29.6 s, imports only KERNEL32/msvcrt). gnu needs no Microsoft licence and no large download. Tauri calls Linux→Windows cross builds "possible with caveats"; S2 proves or refutes gnu early. |
| D2 | NSIS install mode | `installMode: "currentUser"` (the default). Install goes to `%LOCALAPPDATA%\Daal`, with no UAC prompt and HKCU only. | WinINet proxy, Run and RunOnce are all per-user HKCU. perMachine would split the uninstaller (HKLM) from the values it must clean (HKCU). |
| D3 | WebView2 | Two installers from one run: `Daal_<v>_x64-setup.exe` with `embedBootstrapper`, and `Daal_<v>_x64-setup-full.exe` with `offlineInstaller`. `fixedRuntime` is rejected. (critic) Which one is handed out by default is an owner decision (§5 item 11). | Win11 and updated Win10 already have WebView2, so the small file is enough there. A PC with no WebView2 and no reach to Microsoft needs the full file, and Iran filtering makes that a real case. A fixed runtime never gets Chromium security fixes. (critic) Checked in the bundler 2.10.1 template (embedded in `node_modules/@tauri-apps/cli-linux-x64-gnu/cli.linux-x64-gnu.node`, `Section WebView2`): the install is skipped when the `EdgeUpdate\Clients\{F3017226-…}` `pv` value exists; otherwise a bootstrapper failure runs `Abort "$(webview2AbortError)"`, so the small installer **stops with an error and installs nothing** on a PC with no WebView2 and no reach to Microsoft. Besides filtering, Microsoft geo-blocks some downloads for Iranian IPs (sanctions; medium confidence for the WebView2 CDN, not testable from here). Unupdated (often unlicensed) Windows 10 is common in Iran, so "no WebView2" is not rare. The full installer is about +130 MB (record the real size in M4.7). |
| D4 | Bundle targets | `msi`, `app` and `dmg` are dropped, and `bundle.windows.wix` is removed. Targets move into `tauri.linux.conf.json` (`deb`, `rpm`, `appimage`) and `tauri.windows.conf.json` (`nsis`). Release scripts also pass `--bundles` explicitly. | MSI is Windows-host-only, and macOS is out of scope. Per-platform files stop a Windows build from carrying the Linux `.so` files: `"resources/*"` ships whatever is in `src-tauri/resources/`. |
| D5 | Frozen identities | The fixed names are listed below the table. Changing any of them later breaks upgrade detection, the Run/RunOnce paths or the Android applicationId. | MANUFACTURER and MAINBINARYNAME would otherwise be derived values. |
| D6 | CLI layout | A **separate `daal` binary** in a new crate `client-shell/tauri/daal-cli` (root workspace), with no GTK/WebKit linkage. Code shared with the GUI moves into a new Tauri-free crate `client-shell/tauri/daal-host`. `daal-desktop` stays the GUI. When `argv[1]` is a CLI verb, `daal-desktop` execs `<exe_dir>/daal`, so `Daal.AppImage status` works with no custom AppRun. | Measured: `daal-desktop` NEEDs libwebkit2gtk/gtk, so a single binary cannot start on a server without them. A Windows CLI would also need a console-subsystem binary anyway. |
| D7 | Single instance + IPC | Daal's own **instance lock** plus its own **control channel**; `tauri-plugin-single-instance` is not used. The lock is taken at the top of desktop `run()`, before `sysproxy::global` and `ensure_engine`. (critic) Today `sysproxy::global` runs **before** the `--restore-proxy` check (`lib.rs:4912-4920`: the owner is made, then the flag is read), so "after the `--restore-proxy` branch and before `sysproxy::global`" cannot both hold. The order becomes: (1) read argv; (2) `--restore-proxy` → `sysproxy::global` + exit, as today; (3) `--quit` and every other start → instance lock; a **secondary never calls `sysproxy::global`** (it would take `sysproxy.lock` and run `recover()` while the primary may still be starting, which is the very race M1.3 patches); (4) primary only: `sysproxy::global`, `install_proxy_panic_hook`, `ensure_engine`. `--quit` with no primary running exits 0 at once and starts nothing (the NSIS hooks run it on PCs where Daal is not running). Linux: a Unix socket under `$XDG_RUNTIME_DIR/daal/`, checked with SO_PEERCRED. Windows: a named pipe with a user-only DACL. Both use one JSON-lines protocol. Windows IPC is part of M1, not later. | The plugin checks only inside `Builder::build`, after a second engine has already started on the same state dir. On Linux the plugin needs a session bus (absent headless). Windows needs "click the desktop icon while Daal sits in the tray → window shows" from day one. |
| D8 | Instance lock location | Linux: `$XDG_RUNTIME_DIR/daal/instance.lock` (tmpfs, 0700 dir). If XDG_RUNTIME_DIR is unset: `<state_dir>/run/instance.lock`, retaken after a panic wipe. Windows: a named mutex `Local\org.daal.desktop.instance` (no file). (review 2026-12-17) **Replaced on Windows:** `Global\org.daal.desktop.<SID>`, per user across sessions like `%APPDATA%\daal` and the pipe `\\.\pipe\daal-<SID>`, so the same user in two sessions (console + RDP) never runs two engines on one state dir. A mutex of that name owned by another user (not this SID, not BUILTIN\Administrators) counts as "lock not taken". (critic) **Replaced on Linux:** the lock path must not depend on an environment variable. A GUI in the desktop session (XDG_RUNTIME_DIR set) and a `daal run` started from `su`, cron or a container shell (unset) would take two different locks and run two engines on one state dir. The lock is always `<state_dir>.instance.lock` (flock), **beside** the state dir like the wipe marker (`daal-desktop-core/src/wipe.rs` `marker_path`), so a wipe never deletes it and the path is the same in every environment. Only the socket stays in `$XDG_RUNTIME_DIR` (M1.3), and its lookup order is fixed: `$XDG_RUNTIME_DIR/daal/`, else `/run/user/<uid>/daal/` when that dir exists and is owned by the uid, else `<state_dir>/run/`; server and client use the same function. | The lock stays outside the state dir, because panic wipe deletes that dir. The mutex leaves no file trace on Windows. |
| D9 | Close / minimize / quit | **Close** hides the window. **Minimize** is unchanged (taskbar). **Quit** from the tray or `daal quit` is the only path to `disconnect_for_exit`. On Linux with **no tray host** (no owner of `org.kde.StatusNotifierWatcher` at the moment of Close), Close minimizes instead of hiding. A `--hidden` start minimizes instead of hiding in the same case. (critic) libayatana falls back to an XEmbed `GtkStatusIcon` when no SNI watcher exists, so X11 desktops with only a legacy tray (older Xfce, LXDE, MATE without the indicator applet) show an icon but count as "no tray" here: Close minimizes there. That is the safe direction; accepted for v1. Also: on Linux the tray icon has **no click events** (appindicator shows the menu on any click; tray-icon 0.21 does not emit `TrayIconEvent::Click` on Linux), so "Open" in the menu is the only way in from the tray. (review 2026-12-17) **No tray host → Close quits** (`disconnect_for_exit`), not minimize: with no tray, no Quit on the page and `daal quit` not built yet, a minimized Daal could not be ended at all. While publisher work is in flight Close still minimizes (`quit_allowed`). | Vanilla GNOME shows no tray icon and reports no error, so a hidden window would be stranded. Relaunch through IPC is the second safety net. |
| D10 | Window at `--hidden` start | The webview is **not created** at a `--hidden` start: `"create": false` for `main`, built from config on the first Open. Once created, Close only hides it and never destroys it. Normal starts create it as today. **Spike S5 decides.** If lazy creation proves unreliable, the fallback is `"visible": false` + show unless `--hidden`. (critic) `"create": false` must **not** go into the base `tauri.conf.json`: Android builds the same config and would start with no page (the Android re-attach path already builds from config, `lib.rs:5553-5571`, which is useful precedent for S5). It goes into `tauri.linux.conf.json` and `tauri.windows.conf.json` only. Tauri merges platform files as JSON Merge Patch, which **replaces arrays whole**, so each platform file repeats the full `app.windows[0]` object (medium-high confidence; S5 checks `app.config().app.windows` at run time). | WebView2/WebKit cost about 100+ MB each. Family PCs are low-RAM and the tray start happens at every login. Never destroying after creation keeps wizard and page state safe. |
| D11 | Autostart mechanism | An own small module, `core/autostart/` (`mod.rs`, `windows.rs`, `linux.rs`), with no new dependency. It reuses the RegSetKeyValueW FFI and `gnome::exec_arg` quoting. Windows: `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` value **`Daal`** = `"<exe>" --hidden`. Linux: `~/.config/autostart/daal.desktop`. The OS entry is the truth: no "enabled" preference is stored. | The value name `Daal` matches what the NSIS template already deletes on uninstall (`${PRODUCTNAME}`). Reading StartupApproved shows when Task Manager has turned it off. |
| D12 | "ON by default" | A flag `autostart_seeded` lives in the shell prefs file. A first run without the flag creates the entry and sets the flag. A panic wipe deletes the flag, so autostart comes back on at the next start, as for a factory reset. **(owner may override)** (critic) Three corrections: (a) **debug builds never seed** (`cfg!(debug_assertions)` or an exe under a cargo `target/` dir), or every `npm run dev` on the build laptop would put a login entry pointing at `target/debug/daal-desktop`; (b) **the panic wipe removes the autostart entry** (Run value / `~/.config/autostart/daal.desktop`) as it already removes the restore entry (`restore_for_wipe`, `core/sysproxy/mod.rs:872-919`). As written, the entry survives the wipe, Daal starts at every login, re-seeds, and sits in the tray of a PC whose owner asked for all traces gone; whether it may come back on is owner item §5.12 (owner 2026-12-17: off after a wipe); (c) self-heal (M1.4) must never re-enable an entry the person or the OS turned off (Linux: `Hidden=true` or `X-GNOME-Autostart-enabled=false` in the file; Windows: StartupApproved). (review 2026-12-17) **Reinstall:** the NSIS uninstaller (not in update mode) deletes `%APPDATA%\daal\desktop-shell.json`, so a reinstall seeds again and start at login is ON, as after a first install; routes and the operator DB stay. On Linux the package cannot touch home folders: the autostart file outlives a removal (inert, its `TryExec` is gone) and a reinstall keeps the earlier choice. | One code path for NSIS, deb, rpm and AppImage. A root postinst never writes per-user files. |
| D13 | Reconnect wish | `<state_dir>/desktop-connect.json` = `{ "v":1, "want": bool, "way": {"kind":"auto"} \| {"kind":"route","route_id":"…"} }`, written with `sysproxy::marker::write_atomic`. **Set** by every connect the page, tray or CLI starts (records the way). **Cleared** only by a person's disconnect: the `disconnect` command, tray Disconnect, `daal disconnect`. Quit, logout, signals, WM_ENDSESSION and crashes leave it alone. It is replayed at **every** start of the process that owns the engine (GUI any mode, `daal run` unless `--no-connect`). **(owner may override: should tray Quit clear it?)** (critic) A "Connect with this file" (`connectAutoWithin`, `client-ui/src/backends/tauri.ts:744-758`: `set_auto_scope` then `connect_auto`) reaches Rust as `connect_auto` and is recorded as `auto`; the replay then tries every route, not only that file's. Accepted for v1; say so in the code comment. | The owner said "reconnects only if it was connected when it last ran". A Quit while connected therefore means connected at the next start. One rule for every start is simpler and needs no explanation. |
| D14 | Pinned way | The way is recorded in Rust when the `connect` (route_id) / `connect_auto` commands run. The page's localStorage pin stays as it is. | The page's `mainTapPlan` already turns the pin into one of those two calls, so Rust learns the person's choice without moving page logic. |
| D15 | Shell locale | A new command `set_shell_locale(locale)`, called by the page at start and on change, and stored in the shell prefs file. Rust reads tray strings by `include_str!` from `client-shared/i18n/*.json`. First start with no prefs: the system UI language (Windows `GetUserDefaultUILanguage`, Linux `LANG`/`LC_MESSAGES`): `fa*` → fa, else en. | The locale lives in webview localStorage, which a lazy or hidden webview never reads. |
| D16 | Shell prefs file | `<state_dir>/desktop-shell.json` = `{ "v":1, "locale":"fa"\|"en", "autostart_seeded":bool, "close_hint_shown":bool }`, written atomically. | One small file, wiped with the state dir. |
| D17 | First-close hint | Shown **once**, on the first Close that hides to the tray, as a native message box (`tauri-plugin-dialog`). It uses the **existing** strings `tray.first_close` (en/fa in `client-shared/i18n/{en,fa}.json:162/163`). It is not shown when Close minimizes (no tray host). **(owner may override)** (critic) **The string is not really existing.** `tray.first_close` lives only in `client-shared/i18n/{en,fa}.json`, which `client-shared/i18n/README.md` calls "a stale fork" that `tools/sync-i18n.mjs:15-24` never copies; it has never shipped and was never edited per `docs/style/farsi.md`. Its fa narrates a gesture («… راست‌کلیک کنید»), which farsi.md tells writers to avoid, and its en explains mechanism ("Right-click the icon to quit"), against `docs/style/screen-text.md` rule 1. Treat it as a **new string**: one short line in `client-shared/i18n/desktop.{en,fa}.json` (synced), e.g. en "Daal is still running." (the hint's job is only to say the app did not quit), fa written per farsi.md, and listed in §5 item 9. A dead page-side flag `tray.first_close_explained` exists in `client-ui/src/lib/prefs.ts:58-61`; remove it so only `close_hint_shown` (D16) is the truth. | Windows 11 puts new tray icons in the `^` overflow, and an app cannot promote itself, so family users may not find Daal. The string already exists, so nothing new is added. |
| D18 | App icon | The **current teal icon is canonical** (`client-shell/tauri/src-tauri/icons/*`). It matches the Android launcher (`client-shared/branding/daal-app-icon-1024.png`). `tools/gen-assets.sh` and `client-shared/branding/README.md` change to produce teal desktop icons, so a regeneration cannot flip them to white. **(owner may override)** (critic) Verified: the tracked PNGs are an opaque full-bleed teal square (corner pixel `#0D2E35`, same as `daal-app-icon-1024.png`), and `tools/gen-assets.sh:120-144` would write `$EAGLE_W` (white) over them. Two icon facts the spec missed: (1) **the Linux window icon is the first `.png` in `bundle.icon`** (`tauri-codegen-2.6.2/src/context.rs:233-241`, `find_icon`), today `icons/32x32.png`; X11 Alt-Tab, KDE/Xfce taskbars and an AppImage under XWayland show that 32 px image scaled up. The icon list in M3.3 therefore starts with the 512 px PNG. Windows uses the first `.ico` (fine). (2) The current tray uses `app.default_window_icon()` (`lib.rs:5350`), i.e. the same 32 px square, not `tray-*.png`. | Family members already know the Android icon. Today the generator and the shipped files disagree, and the shipped files are what users saw. |
| D19 | Tray icons | Regenerate `tray-on.png` / `tray-off.png` (16, 20, 24, 32, 48 px) from `client-shared/branding/sources/daal-eagle-transparent.png` with a tight crop (mark about 90% of the canvas). Embed them with `include_bytes!`. Three states: Carrying → on; Trying → off plus the status line "connecting"; Idle → off. (critic) The source mark is a **mid-tone** olive (mean opaque pixel ≈ `#6F8164`; the `-modulate 100,0,100` "off" variant is mid grey), which has weak contrast on both a dark taskbar (Win10, GNOME top bar) and a light one (the **Win11 default is light**). S9 tests both themes; if either fails, the tray icon uses the teal tile at tray size (readable on any background) and "off" a desaturated tile, rather than a bare mark. | The current files are faint and unused, and the mark covers only 62% of the width. |
| D20 | On-device descriptive text | The texts are listed below the table. Store-facing descriptions live in `packaging/store/` and are not installed on family PCs. AppStream metainfo is **not** shipped in the v1 `.deb` and is used only for store packages (M6). **(owner may override)** | `dpkg -s`, the `.desktop` Comment and metainfo sit on every PC. The repo treats seized-device evidence as a risk (`docs/adaptive-cover-names-plan.md:105`). |
| D21 | File association | Register `.sbp` / `.sbpx` on Windows (NSIS) and Linux (MIME XML + `MimeType=`), with the bland description "Daal file". **(owner may override; see §5)** (critic) "Daal file" is a new on-device string: it needs fa too (MIME XML `<comment xml:lang="fa">`; NSIS has one description per association, so Windows shows the English one unless the hook writes it), and goes on the §5 item 9 list. | A file received in a messaging app and double-clicked is the main family flow, and Android already opens these files. |
| D22 | Linux "desktop icon" | The deb, rpm and AppImage get an app-menu entry with the icon. Daal does **not** write into `~/Desktop`. (critic) **This departs from the owner's words** ("correct icon and desktop icon") and is not marked as overridable; it is now §5 item 13. If the owner wants it: at the first run (the same seed as D12, release builds only) copy the menu entry to `$(xdg-user-dir DESKTOP)/daal.desktop` (the folder name is localized, never hard-code `~/Desktop`), `chmod +x`, and `gio set <file> metadata::trusted true`, which is what Ubuntu's desktop-icons-ng "Allow Launching" sets (medium confidence; checked on the host GNOME in M5). The AppImage has no menu entry at all unless it writes one (M3.5). | Root postinst cannot write per-user files, and GNOME's desktop-icons extension requires a manual "Allow launching" anyway. The menu entry plus "Add to favourites" is the Linux norm. |
| D23 | Release signature | `SHA256SUMS` is signed with a **separate desktop Ed25519 key** (`openssl pkeyutl -sign -rawin`, as `relay-release.sh:222-227`) into `SHA256SUMS.sig`. The key is made with `tools/release/keygen.sh` into `~/daal-release-keys/desktop/`. It is **not** the relay release key. Windows Authenticode stays off; `bundle.windows.signCommand` is the hook for later. | A desktop key leak must not touch relays. The relay key is pinned in cloud-init. |
| D24 | Build container | One image, `daal-desktop-build:jammy`, built from `tools/release/desktop/Dockerfile.jammy`, serves both the Linux and the Windows builds. Network is used only in an explicit `--fetch` mode; builds run `--offline`. | One glibc 2.35 floor, one toolchain record. Network use is explicit and auditable. |
| D25 | Linux package floor | Everything is built inside `ubuntu:22.04` with its own `CARGO_TARGET_DIR=client-shell/tauri/src-tauri/target-jammy` (gitignored), and the engine is rebuilt inside too. A gate fails on any `GLIBC_` symbol version above 2.35. | The host-built shell needs GLIBC_2.39 (measured), so it would not start on 22.04 or Debian 12. A shared target dir would reuse host-linked objects. |
| D26 | Windows CLI | Not in v1. The pipe protocol is the same, so a console `daal.exe` can come later. | The owner asked for the CLI on Linux. |
| D27 | Package split | v1 ships one `daal` .deb (GUI + CLI + engine). A `daal` (CLI + engine) / `daal-desktop` (GUI) split comes later. | Keep v1 small. The split is only for headless servers that refuse WebKit. |
| D28 (critic) | Engine missing or unloadable | A **load** failure (no `libdaalcore`, a DLL quarantined by antivirus, a missing export) is handled like an **init** failure: the app opens and says Daal did not start (the existing `engine_unavailable` path, `lib.rs:4944-4960`), never `panic!`. Today `run()` panics on it (`lib.rs:4938-4943`, `ensure_engine().unwrap_or_else(… panic!)`); with `windows_subsystem = "windows"` (`main.rs:12-15`) that is a process that silently never opens. | A Go proxy DLL is a likely antivirus false positive (§4). "I double-click and nothing happens" is the worst failure for a family member; a screen that says it did not start can be reported. Needs no new string if the existing not-started screen is reused (check in M4.2). |
| D29 (critic) | No secrets on argv or in the environment | No CLI verb or GUI flag takes bundle contents, keys, passphrases or route secrets as an argument or environment variable; bundles come from a file path or stdin (`daal import -`). Command lines are readable by every local user (`/proc/*/cmdline`, Windows process lists) and are kept by shells. | Standing rule "never log secrets" extended to the places other processes can read. |
| D30 (critic) | Bundle-time-only config | `resources` maps to `stage/…` and `externalBin` go in **release-only** config files passed with `--config` by `build-desktop.sh` (`packaging/tauri.release.linux.json`, `packaging/tauri.release.windows.json`), not in the auto-merged `tauri.linux.conf.json` / `tauri.windows.conf.json`. | `tauri-build` (build.rs) checks that every resource and external binary exists at **compile** time (high confidence; S11 confirms). The CI `desktop-shell` job (`.github/workflows/gate.yml:218-252`) runs `cargo test` / `cargo check` in `src-tauri` with only `resources/README.md` present, and developer `cargo` runs have no `stage/`; both would break. |

(Windows VM, 2026-12-17) Fixes after the first VM walk:
- **Panic wipe on Windows.** The operator DB (`wizard.db`, `-wal`, `-shm`) was still open when the state dir was removed, so the wipe failed ("Daal could not confirm the erase"). `wipe::run` has a step `release_files` between `forget_secrets` and the engine's wipe; the shell moves the DB to an in-memory one there (`OperatorDb::release_for_wipe`). A cut-off wipe finished at the next start also failed on Windows: `sysproxy.lock` (made before `ensure_engine`) was open; `finish_interrupted_wipe` now lets it go (`restore_for_wipe`) and takes it again (`after_wipe`). Removal is tried again after 0.1/0.25/0.5/1 s on Windows only (antivirus, indexer). The failure line on desktop now reads "Quit Daal and open it again to finish." (a start finishes a cut-off wipe), not "uninstall Daal and delete its data".
- **Window size.** The first window is built hidden, cut to its monitor's work area (`ui_life::fit_window`, frame measured, at least 16×40 logical) and centred there when cut, then shown.
- **First-close hint (D17).** en "Daal is still running. Its icon is by the clock or under ^." (fa «دال هنوز باز است. آیکونش کنار ساعت یا پشت ^ است.»; M6 fix: a default Windows 11 puts a new icon in the hidden overflow). Windows: `MessageBoxIndirectW` owned by the main window, Daal's icon (resource 32512, which tauri-build sets), right to left in Persian; the window hides when it is closed.
- **Tray (D19).** `tools/gen-tray-icons.py` draws `tray-{on,off}-{16,20,24,32,48}.png`: the eagle (84 %) on the teal tile with a lighter rim (on), on a mid-grey tile in light greys (off). Windows picks the size from `SM_CXSMICON`, Linux uses 32. The Windows menu is right to left in Persian (`MFT_RIGHTORDER | MFT_RIGHTJUSTIFY` on each item through the menu's HMENU). Linux: the panel draws the menu; no direction can be set from the app.
- Checked in the VM on build c1be0d91: the window opens above the taskbar on the 1280×752 work area; the hint shows with Daal's icon over the window, en and fa (right to left); the fa tray menu is right aligned; the "off" icon is plain in the light overflow flyout; an in-app wipe finishes (no failure line, every state file recreated at the wipe's time, the page back on Connection); a cut-off wipe (marker written by hand) is finished by the next `--hidden` start.
- **After a wipe** the app lands on Home in the language it had (WIPE-AFTER-CARD; language and theme kept). The role answer and the Publisher tab it enabled are now cleared (`Prefs.forgetLane`): a Publisher tab after an erase says the device ran relays.

D5, the frozen identities:
- `identifier` = `org.daal.desktop`. This is also the Android applicationId.
- `productName` = `Daal`.
- `bundle.publisher` = `Daal`.
- `mainBinaryName` = `daal-desktop`, set explicitly.
- Windows Run value `Daal`; RunOnce value `DaalProxyRestore` (exists).
- Linux autostart file `daal.desktop`; restore entry `daal-proxy-restore.desktop` (exists).
- Version scheme `a.b.c`, mapped to `a.b.c.0` for MSIX later.
- (critic) `app.enableGTKAppId` stays **false** (the default; `tauri-2.10.3/src/app.rs:2129`). The Linux window then gets the program name `daal-desktop` as its Wayland app_id / X11 WM_CLASS, which the `.desktop` `StartupWMClass=daal-desktop` matches. Turning it on later makes the app_id `org.daal.desktop` and the dash icon goes generic unless the desktop file is renamed to `org.daal.desktop.desktop` (medium confidence on GTK3's prgname fallback; M5 checks dash and Alt-Tab on Wayland and X11).
- (critic) The Windows shortcuts carry AppUserModelID = `org.daal.desktop` (bundler template `SetLnkAppUserModelId` with `${BUNDLEID}`), while nothing in tauri 2.10.3, tauri-runtime-wry or the vendored tao sets the process's AUMID. A pinned taskbar shortcut may then show a second button for the running window. M5 item 14 checks it; if it splits, call `SetCurrentProcessExplicitAppUserModelID("org.daal.desktop")` first thing in desktop `run()` on Windows.

D20, the on-device texts:
- `shortDescription`: "Daal".
- `longDescription`: "Daal desktop app."
- `.desktop` `Comment` is omitted. `Name=Daal`, `Name[fa]=دال` (the same as `app.title` in `client-ui/src/i18n/fa.json`).

## 3. Work items

Milestones can each be built and verified on their own, in this order:
M1 → M2 → M3 → M4 → M5, with M6 alongside. Spikes (§4) run before the
milestone that depends on them.

(critic) **Order changed.** The family is on Windows; Linux is "maybe", and
the CLI/headless work (M2) serves mainly the owner's own machines. The
highest risks are all on the Windows side and several need lead time from
the owner (ISO download, network fetches, test relay, a possible SDK
licence). New order:

- **M0 (spikes and tools, first week):** M3.1 container image → S1
  (Windows compile) → M4.1 (engine DLL; S2 needs it because the app
  `panic!`s without an engine, see D28) → S2 + S3 in the VM → S6 → S11.
  Ask for §5 items 1-3 on day one: they gate M0.
- **M1** (shell behaviour, Linux + Windows code paths) → **M4** (Windows
  installer) → **M3** (Linux packages) → **M2** (CLI, headless) → **M5**,
  with M6 alongside.
- M2.1's move into `daal-host` happens inside M1.3 for the pieces M1
  already touches (state dir, engine location, instance/IPC), so the same
  code is not rewritten twice. Each step lists files, tests and
acceptance checks. Every new Rust decision function is pure and
unit-tested, as `ui_life` and `sysproxy` are.

### M1: Shell behaviour (Linux built and checked on the host; Windows paths compile in S1)

**M1.0 Wizard keystore persistence (found by the Windows scout; affects Linux today)**
- **The bug:** `daal-wizard/Cargo.toml:25` has `keyring = "3.6"` with no platform feature. keyring 3 then compiles its in-memory **mock** store, so `Keystore::new_os` (`daal-wizard/src/keystore.rs:146-157`, used at `lib.rs:897`, `:4353`) never persists.
- **Fix:**
  - Use target-specific features in `daal-wizard/Cargo.toml`:
    - Windows: `windows-native`.
    - Linux: `async-secret-service`, `async-io`, `crypto-rust` (pure-Rust zbus, the same transport as `keyring` 2.3.3 in `custody.rs`).
  - Android and iOS keep whatever they use today; check `cargo check` for `aarch64-linux-android` stays green.
  - Medium confidence on the exact keyring 3 feature names: confirm them against the crate source after fetching.
- **Test:** `#[ignore]`-gated integration test `keystore_persists_across_entries`: put → new `Entry` → get. Run it on the host with a GNOME session.
- **Accept:** the test passes on the host. A desktop publisher's keystore survives an app restart.
- (critic) Verified: `src-tauri/Cargo.lock` has `keyring 3.6.3` with only `log` and `zeroize` as dependencies, i.e. the mock store. The Windows half (`windows-native`) is untested until the VM: M5 item 15 adds "publisher keystore survives a restart on Windows". Existing desktop publishers lose nothing new (their keys never persisted), but any operator record created before the fix has no key behind it; the fix's PR says so.

**M1.1 Close hides, Quit quits**
- **Files:** `lib.rs`. Add a `RunEvent::WindowEvent { label:"main", event: CloseRequested{api} }` arm next to the existing run closure (~5410). Add a pure `core/ui_life.rs::close_action(platform, tray_host: bool, hint_shown: bool) -> {Hide, HideWithHint, Minimize}`.
- **What happens on Close:**
  - `api.prevent_close()`, then hide or minimize per D9.
  - The tray host check is a `gio` session-bus `NameHasOwner("org.kde.StatusNotifierWatcher")` call (`gio` 0.18 is in the lock). It runs at each Close, cfg(linux). Windows always counts as having a tray.
- **Quit guard:** the tray `tray.quit` arm and IPC `quit` call `ui_life::work_in_flight()` (`core/ui_life.rs:179`). If it is > 0, show the window and do not exit. A quit during provisioning strands paid servers.
  - (critic) IPC `quit` answers `{"ok":false,"error":{"code":"busy"}}` then; `daal quit` exits 9 and `daal-desktop --quit` exits 9. The NSIS hooks (M4.6) must not `KillProcess` on that code: they would bypass the guard and strand paid servers exactly as a killed wizard does today.
  - (critic) The signal path (`install_exit_signals`, `lib.rs:5467-5476`) and Windows logoff still exit during work in flight; that is unchanged and out of scope.
- **Spec update:** change `specs/desktop-proxy-mode-v1.md` §3.4 row "Quit / window closed" to "Quit (tray, `daal quit`, installer `--quit`)". Close no longer quits.
- **Tests:** a `close_action` table test; `quit_blocked_while_work_in_flight`.
- **Accept (host):**
  - Close → window gone, `daal-desktop` alive, proxy still set, browsing works.
  - Minimize → taskbar/dash.
  - Tray Quit → proxy restored and the process exits.
  - With the AppIndicator extension disabled, Close quits and restores the proxy (review 2026-12-17; it minimizes while publisher work runs).

**M1.2 Tray: ids, i18n, state icon, working Connect**
- **Files:** `lib.rs` 5312-5396, rewritten into a new `src-tauri/src/tray.rs`. New `core/shell_prefs.rs` (D16). New `core/shell_i18n.rs`, which uses `include_str!` on `client-shared/i18n/{d2-extra,desktop}.{en,fa}.json` and pulls the keys below.
  - (critic) `tray.first_close` is not in those files (it is in the unshipped `en.json`/`fa.json` fork); it moves to `desktop.{en,fa}.json` as a new string per D17. Never `include_str!` the stale `client-shared/i18n/{en,fa}.json`.
  - (critic) `tray_open`, `tray_quit`, `tray_disconnect` in `desktop.*.json` were written for a D-2 mock-up (the same file has `tray_meta` "↑ 12 KB/s …"); check their fa against farsi.md before reuse.
- **Strings used (all existing):**
  - Status line: `connection.connected`, `tray.connecting`, `connection.disconnected`.
  - Toggle: `conn.connect_action` / `tray_disconnect`.
  - Others: `tray_open`, `tray_quit`, `tray.first_close`.
- **Building the tray:**
  - `TrayIconBuilder::with_id("daal")`, inside `std::panic::catch_unwind`. A panic (libappindicator-sys 0.9.0 `panic!` when neither `libayatana-appindicator3.so.1` nor `libappindicator3.so.1` exists) counts as "no tray". A process-wide `TRAY_OK` flag feeds `close_action`.
  - (critic) **Probe instead of catching.** `catch_unwind` does not stop the process panic hook: `install_proxy_panic_hook` (`lib.rs:5451-5459`) runs `restore_on_panic()` on every panic, caught or not, so a missing libayatana would release the system proxy (and print a panic) at every start. The library is a `once_cell::sync::Lazy` (`libappindicator-sys-0.9.0/src/lib.rs:13-53`) whose init is two `dlopen`s; do the same two `libloading::Library::new` calls first (same names, same order) and build the tray only if one succeeds. Keep `catch_unwind` as a backstop only.
- **Menu:**
  - Status (disabled).
  - One toggle: Connect when Idle; Disconnect when Trying or Carrying.
  - Separator, Open, Quit.
  - Windows tooltip: `Daal · <status>`.
- **Connect:** calls the new `connect_default(app)` (M1.5) on `spawn_blocking`. With no routes it opens the window instead.
- **State updates:** the sysproxy watcher gets an observer callback, called after each 2 s tick and outside the owner mutex (`core/sysproxy/mod.rs:969-982`). It passes the `EngineView` (`mod.rs:413-427`), and the tray updates only when the view changes. The app also emits `daal://conn-changed` so the page re-polls at once.
- **Locale:** new command `set_shell_locale` (register it in `invoke_handler`). `client-ui/src/App.tsx` calls it at start (~40-44) and in `handleLocaleChange` (~159-165). Add it to `client-ui/src/backends/tauri.ts`; on mobile it is a no-op.
- **Icons:** `tools/gen-assets.sh:175-176` regenerates `icons/tray-{on,off}-{16,20,24,32,48}.png` per D19. Use 32 px on Linux. On Windows pick by `GetSystemMetrics(SM_CXSMICON)` (S9 checks 100% and 150%).
- **Tests:**
  - `shell_i18n` loads every key in both locales and fails the build if one is missing.
  - A `tray_model(view, locale) -> (status, toggle, icon)` table test.
  - A `shell_prefs` round-trip test plus corrupt-file → defaults.
- **Accept (host):**
  - The menu follows the language switch.
  - The icon changes within 2 s of a connect or disconnect.
  - Tray Connect connects with the last way.
  - Renaming libayatana in a test container → app starts, Close minimizes.
  - (critic) That container needs a display and a session bus: `xvfb-run dbus-run-session -- …` with `xvfb` and `dbus-x11` apt-installed in the test image (not in the build image). Check also that `sysproxy-saved.json` is not touched and no panic text is printed.
  - (critic) Linux: the menu opens on any click; there is no left-click-to-open (D9).

**M1.3 Instance lock + control channel + file forwarding**
- **New crate:** `client-shell/tauri/daal-host` (root workspace, Tauri-free). This step adds `instance.rs` and `ipc/` (`proto.rs`, `unix.rs`, `windows.rs`). M2 moves the rest of the shared code in.
- **Lock:** see D8. `instance::acquire() -> Primary(Guard) | Secondary`. It is taken in `lib.rs::run()` **after** the `--restore-proxy` branch (`lib.rs:4914-4918`) and **before** `sysproxy::global` and `ensure_engine`. (critic) This needs the reorder in D7: today the owner is created at `lib.rs:4914`, before the flag is read.
- **Socket and pipe paths:**
  - Socket: `$XDG_RUNTIME_DIR/daal/ctl.sock`, 0600, with the dir at 0700. The dir must be owned by the uid with `mode & 077 == 0`, else Daal refuses. Bind under umask 077, and `unlink` a stale socket only while holding the lock. If XDG_RUNTIME_DIR is unset: `<state_dir>/run/ctl.sock`, which must fit `sun_path` (≤107 bytes) or Daal refuses.
  - Never `/tmp`, never the abstract namespace. (`tun-helper/src/main.rs:60-67` does use the abstract namespace without peer checks; that is pre-existing, so do not copy it.)
  - Pipe: `\\.\pipe\daal-<user SID>` with `FILE_FLAG_FIRST_PIPE_INSTANCE | PIPE_REJECT_REMOTE_CLIENTS` and an SDDL DACL `D:P(A;;GA;;;<SID>)`.
  - (critic) Pipe names are one namespace for all sessions and users. If `CreateNamedPipeW` fails because the name exists (`ERROR_ACCESS_DENIED` / `ERROR_PIPE_BUSY` with the first-instance flag), the primary runs **without** a control channel and logs it; it never retries under another name a client would not look for. The client opens the pipe with `SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION`, so a squatting server cannot impersonate the client's token, in addition to the server-SID check below.
- **Peer checks:**
  - Linux server: SO_PEERCRED uid == getuid (`nix` 0.27 `socket` is already in core). Linux client: checks the server's uid the same way.
  - Windows client: verifies the server with `GetNamedPipeServerProcessId` → process token SID == own SID.
  - FFI: `windows-sys` at a version already in `src-tauri/Cargo.lock`, or hand declarations as `sysproxy/windows.rs` does. Signatures are checked in S1 either way.
- **Protocol** (`ipc/proto.rs`): JSON lines, `{"v":1,"id":N,"cmd":…}` → `{"v":1,"id":N,"ok":true,"result":…}` / `{"ok":false,"error":{"code":"…","detail":"scrubbed"}}`.
  - `deny_unknown_fields`.
  - Allowlist: `show`, `open_file{path}`, `status`, `connect{way?,wait}`, `disconnect`, `quit`, `proxy`, `routes`, `use{way}`, `import{name,b64}`, `trust{fp,decision}`, `version`.
  - Limits: lines ≤ 4 MiB (or the importer's real maximum if one exists; check `bundle/go/importer`), a 10 s read timeout for the request line, at most 8 connections, one thread each. Engine calls go off the main thread.
  - (critic) The real maxima: a `.sbpx` is at most `MaxCiphertextBytes` = 4 MiB (`bundle/go/envelope/envelope.go:32`), base64 makes that ~5.6 MiB; a plain `.sbp` may carry up to 16 MiB of transport modules (`bundle/go/bundle/sbp.go:1027-1030`). So: every command except `import` ≤ 64 KiB; `import` ≤ ceil(16 MiB × 4/3) + 4 KiB, one `import` at a time (a second gets `busy`), the buffer freed after the call. Eight 22 MiB lines at once would be 180 MB on a low-RAM PC.
  - Logs carry the command name and outcome code only (`cmdlog::scrub` on any detail).
  - Excluded: wizard/publisher commands, panic wipe, diagnostics export, anything carrying addresses.
- **Secondary GUI launch:**
  1. Canonicalize an argv `.sbp/.sbpx` path against its own cwd (`opened.rs:183` `arg_file`).
  2. On Windows, call `AllowSetForegroundWindow(ASFW_ANY)`.
  3. Connect, retrying for up to 3 s while the primary binds.
     - (review 2026-12-17) 3 s was shorter than a primary's start (up to 5 s for `sysproxy.lock` at login, the engine's load, the Tauri build): **30 s** for `open_file`, `quit` and the CLI (`ipc::CONNECT_RETRY`), **10 s** for a bare `show` (`ipc::SHOW_RETRY`). A second start with `--hidden` and no file (the login entry while Daal runs) sends nothing and exits 0. The client bounds its wait for the answer on Windows too (`exchange_within`, a thread and a timeout: pipe reads are synchronous), so a wedged primary yields exit 1, never a hang of the installer's `ExecWait`.
  4. Send `show`, or `open_file`.
  5. Exit 0.
  6. Forward `XDG_ACTIVATION_TOKEN` if set (medium-low confidence it raises on GNOME Wayland; verify).
- **Primary on `show`:** create the window if absent (D10), then `show(); unminimize(); set_focus()`.
- **Primary on `open_file`:** a desktop pending slot in `opened.rs` (`Mutex<Option<String>>`). If the page listens, emit `daal://opened-file` `{path}` (as the Android path does, `opened.rs:420-450`); otherwise queue it for `take_opened_file`. **Nothing is imported here** (`opened.rs:28-31`).
  - (critic) `open_file` also does everything `show` does (create the window if absent, show, focus). After a `--hidden` start there is no page (D10), so "queue it" alone would leave the file waiting with nothing on screen. The desktop `stage_pending` (`opened.rs:205-211`) must read the new slot as well as argv.
- **New flag `--quit`** on `daal-desktop`: a secondary sends `quit` and exits. The NSIS hooks use it (M4.6).
  - (critic) Exit codes: 0 = no Daal was running, or it quit; 9 = busy (work in flight); 1 = no answer. With no primary it starts nothing (D7). It waits for the primary's answer, which comes after `disconnect_for_exit` has put the proxy back, so the installer does not race the restore.
  - (review 2026-12-17) `--restore-proxy` exit codes (`sysproxy::restore_exit_code`): 0 only when nothing of Daal's is left set (Restored, LeftAlone, or Nothing with no marker); 2 = `sysproxy.lock` not taken within `START_LOCK_WAIT`; 3 = the restore failed or the marker names a backend this process cannot drive (marker and login entry kept).
- **Login race fix:** `Owner::new` (`core/sysproxy/mod.rs:598-602`) retries `try_lock` every 100 ms for up to 5 s at start. A non-owner retries `take_lock` before `set_now` and on each tick. That closes the race with the `--restore-proxy` entry started at the same login (Linux autostart / Windows RunOnce vs Run). It is still one writer.
- **Tests:**
  - Proto parse/deny-unknown/allowlist.
  - Two-process test: second instance forwards `show` and exits 0, with no second `engine_init` (count via a test hook).
  - Socket refused when the dir is 0755.
  - Wrong-uid simulation via a socketpair cred mock.
  - `Owner::new` lock retry with a held lock released after 300 ms.
- **Accept (host):**
  - Launching Daal twice → one process, window raised.
  - Double-clicking a `.sbp` while running → add sheet.
  - `--restore-proxy` and the GUI started together → the GUI still sets the system proxy.

**M1.4 Start at login, default ON**
- **Files:** `core/autostart/{mod,windows,linux}.rs` (D11), commands `autostart_status() -> {available, enabled, blocked_by_os}` and `autostart_set(on)`, `lib.rs` setup (seed + self-heal).
- **Windows:** Run value as in D11. `blocked_by_os` = `HKCU\…\Explorer\StartupApproved\Run\Daal` first byte odd (0x03 = disabled; medium-high confidence, checked in the VM). `autostart_set(true)` deletes that StartupApproved value.
- **Linux entry** (`~/.config/autostart/daal.desktop`):
  - `Type=Application`, `Name=Daal`, `Exec=<exec_arg(exe)> --hidden`, `TryExec=<abs exe>`.
  - `X-GNOME-Autostart-enabled=true`, `X-GNOME-Autostart-Delay=5`, `NoDisplay=true`.
  - The exe is `$APPIMAGE` else `current_exe` (same rule as `sysproxy/mod.rs:210-222`).
- **Self-heal:** on every start with the entry present, rewrite it if the exe path changed (moved AppImage, reinstall).
  - (critic) Self-heal rewrites only `Exec`/`TryExec` and keeps every other key; an entry with `Hidden=true` or `X-GNOME-Autostart-enabled=false` reads as `blocked_by_os` on Linux too and is never turned back on by self-heal or seed.
  - (critic) `NoDisplay=true` hides the entry from GNOME's own "Startup Applications" list, so the Daal switch is the only way to turn it off from a UI. Drop `NoDisplay` (the OS list then shows "Daal", like Windows Task Manager does) unless the owner prefers it hidden (§5.6).
- **Seed** (D12): if `autostart_seeded` is false, create the entry and set the flag. (critic) Release builds only (D12 a).
- (critic) **Panic wipe:** removes the entry (D12 b), beside the restore entry `restore_for_wipe` already removes.
- **UI:** a Settings row in `client-ui/src/d2pages/SettingsPage.tsx` MainList (~322-339), shown only when `available`. When `blocked_by_os` is set, the toggle reads off.
- **New string (the only new UI string of M1):** `settings.autostart`. en "Start with the computer"; the fa draft «با روشن شدن رایانه اجرا شود» goes through `docs/style/farsi.md`. Add it to `client-shared/i18n` and the `client-ui` mirror.
- **Tests:**
  - Entry text and quoting (spaces and `%` in the path).
  - StartupApproved byte parse.
  - Seed logic (no flag → on; flag + off → stays off).
- **Accept (host):** fresh state dir → entry exists after the first run. Log out and in → Daal in the tray, not connected (want=false). Switch off → entry gone, stays off after a restart.
  - (critic) "Log out and in" is a step for the owner at the laptop (it ends the agent's session too); the builder prepares it and records the owner's result. A debug build run from `target/` writes no entry. After a panic wipe the entry is gone.

**M1.5 Reconnect wish and the way**
- **Files:** new `core/connect_wish.rs` (D13), plus the `connect`/`connect_auto`/`disconnect` commands in `lib.rs` (~657-724).
- **`connect_default(app)`:** if `way.kind == route` and that route is still in `available_routes`, then `cmd::connect`; else `cmd::connect_auto`.
- **Replay at start** (after `ensure_engine`, when `want` is true):
  - Backoff 0 s, 5 s, 15 s, 30 s, 60 s, then every 5 min.
  - It stops when a connect succeeds, the person connects or disconnects by any door, or the app quits.
  - (critic) Every 5 min with no end means an automatic `connect_auto` over all routes, every 5 minutes, for days, from an idle PC during a long blackout. `docs/adaptive-cover-names-plan.md:100` lists "probing as a signal" as a risk, and the Android side already has a stay-on cadence. Use the **same cadence as Android** instead of a new one: the VPN service's `SwitchPolicy.retryDelayMs(attempt)` (`plugins/daal-platform/android/.../vpn/DaalVpnService.kt:439`), its retry-now on network change (`NetworkWatch.retryNow`, same file :116), and the 15 min stay-on job (`StayOnStore.kt:51`); port the pure policy to Rust with the same table and a test that pins the numbers. Owner item §5.14 if the cadences differ.
  - (critic) Replay and tray Connect run only after the tray and the IPC server are up, so a panic in either cannot release a proxy the replay just set.
  - The watcher sets the system proxy only once a route carries (`decide()`, `mod.rs:446-470`), so nothing points at a dead port while it waits.
- **`disconnect_for_exit`** (`lib.rs:5436`) and `cmd::disconnect` must not touch the file.
- **Check** that the desktop page never starts a connect on load. `plugins/daal-platform/src/lib.rs:185` says desktop keeps no wish; confirm with a grep of `client-ui` for start-up connect calls. Otherwise the page and the replay would race.
- **Tests:** a set/clear table (page connect, tray connect, CLI connect → set; person disconnect → clear; quit/signal/exit → unchanged); a replay stop-on-person-action test with a fake clock.
- **Accept (host):** connected → Quit → start → reconnects without a tap. Disconnect → Quit → start → stays off. Logout while connected → login → in the tray, connected.

**M1.6 Lazy window at `--hidden` start (after S5)**
- **Files:** `tauri.conf.json` `app.windows[0]` gets `"create": false`. In setup, create it from config (`WebviewWindowBuilder::from_config`) unless `--hidden`. On a `--hidden` start with no tray (D9), create it and minimize. The `show` handler creates it if absent.
  - (critic) Not in `tauri.conf.json`: in `tauri.linux.conf.json` and `tauri.windows.conf.json`, each with the whole window object (D10).
  - (critic) **Webview half of a wipe.** The page clears its localStorage at start while `<state_dir>.webview-wipe-pending` exists (`daal-desktop-core/src/wipe.rs:58-90`). With no page at a `--hidden` start, a wipe cut off before that clear leaves the old localStorage on disk until someone opens the window. At a `--hidden` start with that marker present, create the window hidden (not shown) so the page finishes the clear, then keep it.
  - (critic) Windows: with no window at all, check that logoff still reaches the app (S9: a hidden start with nothing ever opened).
- **Desktop `ui_life::keep_running`** (`core/ui_life.rs:38`) is unchanged for `ExitRequested{code:None}` once windows hide instead of closing. Add a test that no Close path destroys `main`.
- **Accept:** a `--hidden` start on the host → no `WebKitWebProcess` until Open. Win11 VM → no `msedgewebview2.exe` until Open (M5).

**M1.7 Background lifetime details**
- **Desktop page:** `App.tsx:79-88` stops sending `lifecycle_event` `will_sleep`/`did_wake` on hide. It is diagnostics-only and carries iOS-NE meaning.
- **Custody lock on hide** (`App.tsx:96-115`) stays as a security feature.
- **Publisher notes pass** (`client-ui/src/publisher/addons/wizardAddons.ts:255-275`) stays front-only. Record it in `docs/backlog-post-45.md` as a known gap for tray-living desktop publishers; no change in v1.
- **Accept:** hidden for 30 min → still connected, the scheduler still ticks (subscription refresh log line count via the test hook).

### M2: Linux CLI and headless mode

**M2.1 Move shared code into `daal-host`**
- **Moved from `lib.rs`:**
  - engine location (`lib.rs:66-168`, and add the candidate `../lib/daal/resources` for a later split);
  - `default_state_dir` (`:318`, `:386-391`);
  - the `ENGINE` cell + `ensure_engine` (`:5657`);
  - `finish_interrupted_wipe` (`:944-960`);
  - `build_wizard_ctx` + `resolve_deploy_binary` (`:4347`);
  - `custody.rs`;
  - the **one** import pipeline: sniff → `.sbpx` unseal (`daal_wizard::recipient_sbpx::import_sbpx`) → `cmd::import_sbp`, with the staging guard (`:549-632`, `:4182`).
- The page's import commands call the moved pipeline. A grep test asserts there is no second call site of `engine.import_sbp` outside it.
- The debug engine fallback (`lib.rs:93-101`, `env!("CARGO_MANIFEST_DIR")/resources`) becomes a path passed in by src-tauri.
- **Accept:** `cargo test` for core, daal-host and src-tauri is green; GUI behaviour is unchanged (the M1 accept list re-run).
- (critic) `src-tauri` is its own cargo workspace with its own `Cargo.lock` and `[patch.crates-io]` (`src-tauri/Cargo.toml:83-104`); `daal-host` and `daal-cli` sit in the root workspace (`client-shell/tauri/Cargo.toml`). So `daal-host` is resolved twice, once per lockfile; keep its dependencies to crates both locks already have, and `--locked` in both. Moving `custody.rs` brings `keyring 2` into the root workspace.
- (critic) **Test wiring:** the root-workspace crates run only under `./daal test` (`daal:403-470`), never in CI. Add `daal-host` and `daal-cli` to that list, and to the `desktop-shell` CI job (`gate.yml:218`) as a `cargo test --locked -p daal-host -p daal-cli` step in `client-shell/tauri` (the job already has the GTK headers; `daal-cli` needs none). The gate.yml comment saying the laptop lacks GTK/WebKit headers is stale (webkit2gtk-4.1 2.52.6 and gtk+-3.0 dev files are installed now); fix the comment.

**M2.2 `daal-cli` crate**
- **Files:** `client-shell/tauri/daal-cli/` with a binary named `daal`. A hand parser or `lexopt` (new, small; S7 checks it is pure Rust). No clap.
- **Verbs and exit codes** are in the table below this step.
- **Global flags:** `--json`, `--lang en|fa` (default from `LANG`: `fa*` → fa), `--no-start`.
- **Strings:** human output keys go in `client-shared/i18n/cli.{en,fa}.json`, as few as possible. Reuse `connection.*` and the verdict sentences by code. No address, IP, host or site name in any output.
- (critic) **argv:** D29. `--help` / `daal help` is part of "whatever else is natural" and is the largest block of new CLI text: keep it a verb list with one short line each, en + fa. A man page is not in v1 (lintian will warn; accepted).
- (critic) **`import` while the GUI runs** only hands the file to the window (`open_file`); the person decides there. The CLI cannot know the result, so it prints nothing beyond "opened in Daal" and exits **10** ("handed to the window"), never 0, so a script cannot mistake it for "imported".
- **Status:** a server-side `status_json` in daal-host, shared by the tray and IPC. It is built from `export_diagnostics` → `engine_view`, plus `proxy_status` (`commands.rs:358`) and `route_summary`.
- **Starting the GUI:** when nothing answers and `DISPLAY` or `WAYLAND_DISPLAY` is set and `--no-start` is absent:
  - spawn `<exe_dir>/daal-desktop --hidden`, or `$APPIMAGE --hidden`;
  - with `setsid`, stdio on /dev/null;
  - then poll the socket for up to 20 s.
  - Without a display, exit 3 and print a hint to use `daal run`.
- **`daal-desktop` verb dispatch** (D6): in `main.rs`, before `run()`. If `argv[1]` ∈ verbs (exact match, no `/`), `execv(<exe_dir>/daal, argv)` on Unix. A file named like a verb must be passed as `./name`.
- **Gate:**
  - `tools/check-cli-linkage.sh`: `readelf -d target/release/daal` has no NEEDED matching `gtk|webkit|soup|javascriptcore|gdk|cairo|pango`.
  - Add it to the `desktop-shell` job in `.github/workflows/gate.yml` (a Linux job).
- **Tests:**
  - Argument parse table.
  - Exit-code mapping.
  - Status line rendering in en/fa.
  - An end-to-end test with a fake IPC server (socketpair) for every verb.
  - Squatted socket (wrong uid) → the client refuses to send.

| Command | Does | Exit codes |
|---|---|---|
| `daal status [--json] [--check]` | one status line; JSON has stable keys | 0; with `--check`: 0 connected / 1 not; 3 not running |
| `daal connect [--auto \| --route ID] [--no-wait] [--timeout S]` | sets the way and the wish, then waits | 0 connected, 4 nothing carried (closed verdict code), 1 error, 130 SIGINT |
| `daal disconnect` | clears the wish | 0 / 1 |
| `daal import FILE\|-` | GUI running: `open_file` (the page's door). `daal run`: the shared pipeline over IPC (bytes, not a path) | 0 imported, 5 decision needed (prints the fingerprint words), 6 refused (closed reason), 1 error; (critic) 10 handed to the window (GUI running) |
| `daal import … --trust-fingerprint FP` | accepts a first-seen sender only if FP matches | as above |
| `daal trust FP [--once\|--cancel\|--replace]` | resolves a pending prompt (`abi.go:1079-1083`) | 0 / 1 / 6 |
| `daal routes [--json]` | lists the ways | 0 |
| `daal use auto\|ROUTE` | sets the way only | 0 / 1 |
| `daal proxy [--url]` | prints `127.0.0.1:P` | 0; 1 if no port |
| `daal open` | shows the window | 0; 8 under `daal run` |
| `daal quit` | the normal exit (proxy back, wish kept) | 0; (critic) 9 busy (publisher work in flight, M1.1) |
| `daal run …` | headless (M2.3) | 0 / 7 already running / 1 |
| `daal version` | shell and engine versions | 0 |
| `daal restore-proxy` (alias `--restore-proxy`) | needed for the entry `daal run --system-proxy` writes | 0 |
| `daal address [--json]` | (M6 fix) this computer's Daal address, from `daal run` (made at the first ask); the window app answers `window` | 0; 6 the keyring cannot be reached in this session (none on this computer, or none reachable here, e.g. over SSH: custody is a session passphrase, so no address is made or shown); 3 not running; 1 window/error |

No `--yes` for trust: trust on first use stays a real decision.

**M2.3 `daal run`**
1. Choose the state dir and run `finish_interrupted_wipe`.
2. Take the instance lock. If that fails: exit 7, "already running".
3. `sysproxy::global` (recovers a crash leftover).
4. `ensure_engine`.
5. Build `AppState` with the new `manage_system_proxy: bool`. It is false for `run` unless `--system-proxy`, and true for the GUI. `commands::connect` / `connect_auto` (`commands.rs:197`, `:221`) call `set_intent_on` only when it is true, and `proxy_status` then reports `system:"off"`.
6. Start the watcher, the 60 s scheduler thread (as at `lib.rs:5295-5310`) and the IPC server.
7. Replay the wish (`--connect` forces it, `--no-connect` suppresses it).
8. Print `proxy 127.0.0.1:P` once proxy mode is on.
9. Signals: SIGTERM, SIGINT and SIGHUP go through `signal-hook`. That crate is new to the root workspace; it is in src-tauri's lock as `signal-hook-registry`, and its version is aligned there. On a signal: `cmd::disconnect` (the wish is kept), remove the socket, exit 0.
10. Logging: a minimal stderr logger, one line per event, every failure line through `cmdlog::scrub`. No timestamps when `JOURNAL_STREAM` is set.
11. The wizard ctx is optional. `.sbpx` import works where custody works; with no Secret Service it fails with the custody-locked code (exit 6).
12. A GUI started while `daal run` holds the lock: it sends `show`, gets 8, shows one native dialog with the new string `desktop.running_headless` (en "Daal is running without a window."; fa via farsi.md), then exits.

- (critic) A systemd **user** unit stops at logout unless lingering is on (`loginctl enable-linger $USER`, allowed for one's own user by the default polkit rule on Ubuntu; medium confidence). The unit's header comment and the release notes say so; nothing in the package turns it on.
- **Files:** `daal-cli/src/run.rs`; `packaging/linux/systemd/daal.service`, a user unit, not enabled:
  - `ExecStart=/usr/bin/daal run`
  - `Restart=on-failure`
  - `RestartSec=5`
  - `TimeoutStopSec=10`
  - `NoNewPrivileges=yes`
  - `WantedBy=default.target`
- **Tests:**
  - Integration (`#[ignore]`, run by the release script against the built engine): `daal run` → `daal status --json` → `kill -TERM` → exit 0, port free, socket gone, no `sysproxy-saved.json`.
  - Run the "no destination in logs" test from desktop-proxy-mode §6 against `daal run` stderr.
- **Accept:** in a clean `ubuntu:22.04` container with no display: `daal run` + `daal import test.sbp --trust-fingerprint …` + `daal connect` + `curl -x http://127.0.0.1:P https://example.com` works (needs the M5 test relay).

- (review 2026-12-17) **M2 as built** (branch `feat/desktop-packaging`):
  - `daal-host` now holds `paths` (state dir, engine location), `custody` (keyring DWK + fallback), `wizard` (ctx, `forget_secrets_without_db`), `import` (the one pipeline; the grep test covers src-tauri, daal-host and daal-cli), `boot` (interrupted wipe) and `control` (the channel's commands over a `Front`: the window app and `daal run` answer the same verbs; the window answers `window` to `import`/`trust`, `daal run` answers `headless` to `show`/`open_file`). The `ENGINE` cell stays in src-tauri (Android's JNI shares it); `daal run` loads its own engine the same way.
  - `daal run` order: instance lock → `sysproxy::global` → interrupted wipe → engine, as the window app (D7), not wipe-first as step 1 says: the wipe then runs under the lock.
  - Signals: `signal-hook-registry` (already in both locks), not `signal-hook`; the handler only sets a flag.
  - `daal import` sends no file name. Exit 2 is a usage error (not in the table). `disconnect` and `use` with nothing running write the wish file directly; `connect`/`import`/`routes`/`open` start the window app (`$APPIMAGE` first, else `daal-desktop` beside `daal`), `status`/`trust`/`proxy`/`quit` never do.
  - daal-host's desktop-only modules are gated off Android/iOS (the wave-1 `connect_wish` use broke the Android build of daal-host).
  - Windows: `daal-cli` is compile-checked only (`--check-windows`), per D26.
  - Not done here: the M2.3 accept run (needs the M5 test relay), the "no destination in logs" test against a carrying `daal run`.
- (review 2026-12-17, second pass) Fixes:
  - `daal.service`: `RestartPreventExitStatus=7 2`; its header says the service and the window app's start at login are alternatives (one Daal at a time; 7 = already running).
  - A start meets the CLI's lock probe (`Channel::starting` takes and drops the instance lock): `instance::acquire_for_start` (window app, `daal run`) tries a held lock again for up to 300 ms while no control socket exists, so a login `--hidden` start never exits as a secondary of a probe. The CLI waits `ipc::CONNECT_RETRY` (30 s) for a window app it started.
  - A wipe pending or not finished (`AtStart::Unfinished`): the start seeds no login entry and no launcher (`boot::seeding_allowed`), only self-heal; an unfinished wipe still removes the entries. The wipe also removes the user's `*.wants/daal.service` links to the package unit (D12 b).
  - The wipe deletes the desktop Device Wrap Key's keyring entry (`daal`/`dwk-v1`) in both secrets paths. The next start of Daal probes the keyring and makes a new, empty-handed one.
  - Known limit, recorded in `wipe.rs`: the webview's LevelDB / SQLite files may keep removed localStorage values until compaction; the wipe does not delete the webview data directory.
  - `connect` over the channel answers `busy` once quitting, and `run_way` does not begin then.
  - `import`: the base64 travels as `proto::SecretText` (zeroed on drop, redacted in `Debug`); request lines are zeroed, grown without leaving copies, and a long line's one-at-a-time slot is held until the command is handled. The BufReader's 64 KiB buffer is not zeroed.
  - First-close line on Linux: `tray_still_running_linux` (en "Daal is still running.", fa «دال هنوز باز است.»); the clock wording stays for Windows.
  - CLI text: `cli.use_window` "Do this in Daal's window." (the window is shown first); help lines list `--timeout`, `--trust-fingerprint`, `--replace`, `--connect/--no-connect`; `cli.not_carried` removed; fa `no_port`, `run_hint`, `new_sender` reworded.

### M3: Linux packages (built in the ubuntu:22.04 container)

**M3.1 Container image**
- **File:** `tools/release/desktop/Dockerfile.jammy`, `FROM ubuntu:22.04`.
- **apt packages:**
  - Base: `build-essential pkg-config curl ca-certificates git xz-utils file`.
  - GUI: `libwebkit2gtk-4.1-dev libgtk-3-dev libsoup-3.0-dev libjavascriptcoregtk-4.1-dev`.
  - Tray: `libayatana-appindicator3-dev`. **Required**, or the deb loses its tray dependency.
  - Packaging tools: `librsvg2-dev xdg-utils desktop-file-utils appstream shared-mime-info dpkg-dev rpm`.
  - Windows (used by M4): `nsis gcc-mingw-w64-x86-64 binutils-mingw-w64-x86-64 osslsigncode p7zip-full`.
- **Rust:** rustup-init with `--profile minimal --default-toolchain 1.89.0`, targets `x86_64-unknown-linux-gnu` and `x86_64-pc-windows-gnu`. The rustup-init hash is pinned in the Dockerfile.
- **Node:** v22.22.1 tarball checked against SHASUMS256. Not the distro nodejs (12) and not the distro golang.
- **Go:** the host's `/usr/lib/go-1.26` mounted read-only (Go is static). `toolchain.txt` records `go version`.
- **Run shape:**
  - `docker run --rm --memory 6g --user $(id -u):$(id -g) -e HOME=/work/.home`
  - Mounts: the repo at `/src`; `~/go/pkg/mod` read-only; named volumes `daal-cargo-jammy` (CARGO_HOME), `daal-gocache-jammy`, `daal-tauri-cache` (`~/.cache/tauri`) and `daal-npm-cache`.
  - Env: `CARGO_BUILD_JOBS=4`, `GOPROXY=off`, `GOFLAGS=-mod=readonly`.
  - The whole run goes through `tools/heavy.sh`.
  - (critic) Also `APPIMAGE_EXTRACT_AND_RUN=1`: linuxdeploy and its appimage plugin are themselves AppImages and need FUSE, which a container does not have (the bundler 2.10.1 binary contains that variable name; high confidence it is required in Docker). Checked on the host: `/usr/lib/go-1.26/bin/go` and its `pkg/tool` binaries are statically linked, so the read-only mount works in jammy; `libcronet.so` needs at most GLIBC_2.17, under the 2.35 floor.

**M3.2 Release script `tools/release/build-desktop.sh`** (modelled on `build-apk.sh`, with the same header style)
- **Modes:**
  - `--fetch`: network allowed. `cargo fetch` for both targets, `npm ci`, and download plus hash-check of the bundler tools (M3.5/M4.4). It refreshes `tools/release/desktop/tools.sha256` only with `--update-pins`, which prints a diff.
  - `--linux`, `--windows`, `--all`: offline builds.
  - `--compile-only`: builds, checks, deletes the output.
- **Steps:**
  1. A lock in `.git`, as build-apk.sh has.
  2. Clean tree; `VERSION` == `tauri.conf.json` version == `src-tauri/Cargo.toml` and `daal-cli/Cargo.toml` versions (bump `src-tauri` from 0.1.0); no `-dev` in a release.
  3. Build `client-ui/dist` once in the container (`npm ci --offline`, `npm run build`). Later tauri builds pass `--config '{"build":{"beforeBuildCommand":""}}'`.
  4. Engine and stage: `tools/build-engine-desktop.sh` **inside the container** into a fresh `client-shell/tauri/src-tauri/stage/linux-x64/` (gitignored, deleted first). Copy `libcronet.so` and its stamp from the module cache, as today.
  5. Engine checks: `nm -D` export check, field-test sentinel absent, `tools/cronet/check-libcronet-stamp.sh --desktop-pair`.
  6. `daal` CLI build (`cargo build --release -p daal-cli --target x86_64-unknown-linux-gnu --offline`), copied to `src-tauri/binaries/daal-x86_64-unknown-linux-gnu` (gitignored; the `externalBin` naming rule).
     - (critic) With its own `CARGO_TARGET_DIR=client-shell/tauri/target-jammy` too (D25's reason applies to the root workspace's `target/` as well) and `--locked`. The root workspace has no `[profile.release]` strip settings like `src-tauri`'s; add `strip = "symbols"` for the release CLI or strip it here.
     - (critic) `.gitignore` gets explicit rules for `client-shell/tauri/src-tauri/stage/`, `client-shell/tauri/src-tauri/binaries/`, `client-shell/tauri/src-tauri/target-jammy/` and `client-shell/tauri/target-jammy/` (the existing `target/` rule matches only directories named exactly `target`).
  7. `npx tauri build --target x86_64-unknown-linux-gnu --bundles deb,rpm,appimage` with `CARGO_TARGET_DIR=…/target-jammy`. Set `RUSTFLAGS="--remap-path-prefix=/src=/daal --remap-path-prefix=$CARGO_HOME=/cargo"`. If RUSTFLAGS and build scripts clash, use the `build-apk.sh:675-706` wrapper approach instead.
  8. Checks (M3.6).
  9. Copy to `dist-release/desktop/<v>/linux/`, then write `SHA256SUMS`, `SHA256SUMS.sig` (D23; the key path comes from `DAAL_DESKTOP_RELEASE_KEY`, outside the tree, and the script refuses a key inside the tree), `SOURCE_COMMIT` and `toolchain.txt`.
- `./daal build` (`daal:578-650`) stages to the same `stage/linux-x64/`, so the per-platform resource map works for developer builds too. Dev runs keep `src-tauri/resources/` through the debug fallback.
- **Tests:** `tools/release/test/` gets a `build-desktop` dry-run test with fake docker/cargo/go, like the relay-release tests: the version mismatch refused; the field-test sentinel refused; a key inside the tree refused.

**M3.3 Tauri config split**
- **`tauri.conf.json`:**
  - Drop `targets`, `wix` and `resources`.
  - Add `mainBinaryName: "daal-desktop"`, `bundle.publisher: "Daal"` and the neutral `shortDescription`/`longDescription` (D20).
  - Set `homepage`, `license: "GPL-3.0-or-later"` and `category: "Network"`.
    - (critic) **No `homepage` in v1.** It becomes the deb `Homepage:` field, which `dpkg -s daal` shows on every PC, and points at the project's public home: the same seized-device concern as D20. It goes into the store metadata (M6) only.
  - Icon list: `32x32.png`, `64x64.png`, `128x128.png`, `128x128@2x.png`, `256x256.png`, `512x512.png`, `icon.ico`, `icon.icns`.
    - (critic) Order matters: `512x512.png` **first** (it becomes the Linux window icon, D18), then the rest. `icon.icns` can be dropped (macOS is out of scope) unless `tauri icon` in the Android build needs it (`build-apk.sh` step 6 restores the tracked icons; keep its list in step).
- (critic) **Split by when it is read (D30).** In `tauri.linux.conf.json` / `tauri.windows.conf.json` (merged for every build of that OS, including CI `cargo test` and dev runs): `targets`, the window object with `create:false` (D10), deb/rpm/nsis settings, file associations. In `packaging/tauri.release.{linux,windows}.json` (passed only by `build-desktop.sh` with `--config`): `resources` maps and `externalBin`. Dev builds keep finding the engine through the debug fallback (`lib.rs:93-101`).
- **`tauri.linux.conf.json` (new):**
  - `targets` deb/rpm/appimage.
  - `resources` map: `stage/linux-x64/libdaalcore.so` → `resources/libdaalcore.so`, the same for `libcronet.so` and `libcronet.so.stamp`.
  - `externalBin: ["binaries/daal"]`.
  - deb: `section: "net"`, `depends` and `recommends` as listed below, `desktopTemplate`, and `files` (MIME XML, systemd unit, scalable SVG icon). rpm: `desktopTemplate`, `files`, and the requires that S7 settles.
- **deb `depends`:** `libglib2.0-bin` (provides `gsettings`, `core/sysproxy/gnome.rs:33`), `dconf-gsettings-backend`, `gsettings-desktop-schemas`, `xdg-utils`, and `libayatana-appindicator3-1 | libappindicator3-1`. That last one must appear exactly once, whether Tauri adds it or the list does.
- **deb `recommends`:** `gnome-keyring | kwalletmanager`.
- **`tauri.windows.conf.json`:** M4.5.
- **Delete the stale packaging:**
  - `client-shell/tauri/packaging/linux/deb/{postinst,prerm}`: a setuid tun-helper. Never wire it; proxy mode needs no privileges.
  - `client-shell/tauri/packaging/linux/appimage/AppRun`: wrong lib path.
  - `client-shell/tauri/packaging/windows/portable/zip.ps1`, unless the owner wants a portable zip.
  - (critic) Rewrite `client-shell/tauri/packaging/README.md` for the new layout (it documents the setuid helper, the portable zip and an `installer.nsi.tmpl` that does not exist).
- Prune the dead engine candidates 3 and 4 (`lib.rs:131-157`, "Daal Desktop"/"daal-desktop") and fix the doc comment.
- **Accept:** `dpkg-deb -c` shows `/usr/bin/daal-desktop`, `/usr/bin/daal`, `/usr/lib/Daal/resources/{libdaalcore.so,libcronet.so}`, the icons at all sizes, `/usr/share/applications/Daal.desktop`, the MIME XML and the user unit. Nothing else from `resources/`.

**M3.4 Desktop file, icons, MIME**
- **Desktop template:** `packaging/linux/daal.desktop.hbs`, used for both deb and rpm:
  - `[Desktop Entry]`, `Type=Application`, `Name=Daal`, `Name[fa]=دال`
  - `Exec={{exec}} %f`, `Icon={{icon}}`, `StartupWMClass={{exec}}`
  - `Terminal=false`, `StartupNotify=true`, `Categories=Network;`
  - `MimeType={{mime_type}}`
  - No Comment or Keywords (D20).
  - `desktop-file-validate` must pass.
- **Icons:**
  - `tools/gen-assets.sh` (teal, D18) emits `64x64.png`, `256x256.png`, `512x512.png`, and `icon.ico` with 16/20/24/32/40/48/64/256 frames.
  - `packaging/linux/daal-desktop.svg` comes from `client-shared/branding/generated/daal-flat/daal-flat.svg` on the teal tile and is installed to `usr/share/icons/hicolor/scalable/apps/daal-desktop.svg`.
  - Update `build-apk.sh` step 6's list of restored icons if `tauri icon` touches the new files.
- **MIME:** `packaging/linux/mime/org.daal.desktop.xml` → `usr/share/mime/packages/`:
  - `application/vnd.daal.sbp`: glob `*.sbp` weight 80, `sub-class-of application/zip`.
  - `application/vnd.daal.sbpx`: glob `*.sbpx`, magic `DSBP\0\001` at offset 0, priority 60 (`bundle/go/envelope/envelope.go:26`).
  - Both have `generic-icon`.
- **File associations:** `bundle.fileAssociations` gets two entries with these mime types, `name` "Daal file" and role Viewer. The same config feeds NSIS (M4.5).
- Debian triggers update the MIME, desktop and icon caches; no maintainer scripts.
- **Accept** (install-test container): `update-mime-database` result → `xdg-mime query filetype x.sbp` = `application/vnd.daal.sbp`, and the same for an `.sbpx` with the magic.

**M3.5 AppImage**
- The bundler downloads linuxdeploy, `linuxdeploy-plugin-gtk.sh`, linuxdeploy-plugin-appimage and AppRun.
  - `--fetch` downloads them once into the `daal-tauri-cache` volume and checks them against `tools/release/desktop/tools.sha256`.
  - Builds refuse on a mismatch.
  - Which cache path the bundler reads is confirmed in S6 (believed `~/.cache/tauri`; medium confidence).
- `$APPIMAGE` is already used for restore entries (`core/sysproxy/mod.rs:216`) and is used for autostart (M1.4).
- No custom AppRun: CLI verbs reach `daal` through `daal-desktop`'s dispatch (D6).
- (critic) **AppImage icon gap.** An AppImage installs no `.desktop` file, so GNOME has nothing to match: on Wayland the dash and Alt-Tab show a generic icon; if the GTK hook forces X11 (linuxdeploy-plugin-gtk sets `GDK_BACKEND=x11` by default; medium confidence for the version the bundler fetches) GNOME falls back to the window icon, which is why D18 puts the 512 px PNG first. The AppImage also has no app-menu entry. Options for the owner (§5.13): (a) accept, the deb is the primary Linux package; (b) at the first run from `$APPIMAGE` (release builds, seeded like D12) write `~/.local/share/applications/daal-desktop.desktop` (Exec = `$APPIMAGE`, `StartupWMClass=daal-desktop`) and the hicolor icons under `~/.local/share/icons/`, self-healed like the autostart entry and removed by the panic wipe. (b) also gives the AppImage its menu entry.
- (critic) Check which `GDK_BACKEND` the AppImage really runs with on the host Wayland session (M5), because X11-only also changes how XDG activation and the tray behave.
- **Accept:**
  - `./Daal_<v>_amd64.AppImage --appimage-extract-and-run status` prints the status.
  - `usr/lib` inside contains `libayatana-appindicator3.so.1`.
  - Size recorded.
  - Release notes say Ubuntu 22.04+ needs `libfuse2` or `--appimage-extract-and-run`; the deb is primary.

**M3.6 Package checks (in `build-desktop.sh`, any failure stops the run)**
- **glibc gate:** across every ELF in the deb, the rpm (via `rpm2cpio`) and the extracted AppImage, the highest `GLIBC_` in `objdump -T` is ≤ 2.35.
- `dpkg-deb -f Depends` contains `libwebkit2gtk-4.1-0`, `libgtk-3-0`, the appindicator alternative and `libglib2.0-bin`.
- `rpm -qpR` is recorded in `toolchain.txt`.
- (critic) **Control fields:** `dpkg-deb -f` `Maintainer`, `Homepage`, `Description` and the rpm `URL`/`Vendor`/`Summary` hold only the D20 texts (no homepage, no repository URL, no person's name or email). Tauri fills `Maintainer` from `bundle.publisher` or the crate authors; `src-tauri/Cargo.toml` has no `authors`, so check what it writes.
- **Contents:** exactly one `libdaalcore.so` and one `libcronet.so`; no `README.md` from resources; no `.dll`.
- **Field-test sentinel** absent from every packaged engine.
- **Home path:** `strings` over every ELF contains no `/home/`, no `/work/.home`, no host username and no `/src/client-shell`.
- `tools/check-cli-linkage.sh` on the packaged `daal`.
- `desktop-file-validate` on the extracted `Daal.desktop`.

- (review 2026-12-17) **M3 as built** (branch `feat/desktop-packaging`):
  - deb, rpm and AppImage from one `build-desktop.sh --linux`; the deb/rpm settings, file associations and the icon list moved from `packaging/tauri.release.linux.json` into `tauri.linux.conf.json` (release-only is now just `resources` + `externalBin`, D30).
  - **Window icon: 256 px, not 512 (D18 changed).** GTK on X11 silently drops an icon list over `GDK_SELECTION_MAX_SIZE` (262144 longs); 512² + 2 is over it, so the window had **no** `_NET_WM_ICON` at all (xprop, deb and AppImage). The Linux icon list starts with `icons/linux/256x256.png`; a test (`shell::tests::the_linux_window_icon_fits_x11`) holds it.
  - Icons: hicolor 16/24/32/48/64/128/256/512 + `scalable` (`packaging/linux/daal-desktop.svg`, the flat eagle on the teal tile), drawn by the new `tools/gen-desktop-icons.py` (Pillow) from `daal-app-icon-1024.png`; `gen-assets.sh` calls it, so a regeneration stays teal. `128x128@2x.png` is out of the Linux list (the bundler filed it as `256x256@2`). `icon.ico` and the tracked 32/128/512 PNGs are unchanged (the script reproduces them within 8/255; `--check`).
  - Menu entry `packaging/linux/daal.desktop.hbs` (deb, rpm and the AppImage's): `Exec=daal-desktop %f`, `StartupWMClass=daal-desktop`, `Categories=Network;`, `MimeType=…;`, no Comment. MIME XML as M3.4, plus `<icon name="daal-desktop"/>`; its comments are `desktop.file_type` (en/fa), checked against the i18n files. No maintainer scripts on either package (the triggers rebuild the caches; checked in the install test).
  - S6: the bundler reads `$HOME/.cache/tauri` and uses a pre-seeded cache offline. S7: `daal` lands in `/usr/bin` (deb, rpm) and `usr/bin` (AppImage); rpm Requires are the three sonames.
  - **AppImage tools.** `--fetch` downloads and pins (sha256, `--update-pins`) linuxdeploy, AppRun, linuxdeploy-plugin-gtk and -gstreamer. **linuxdeploy-plugin-appimage is not fetched**: its 2026 appimagetool downloads the type2 runtime from GitHub while packing (not an approved download, and impossible offline). linuxdeploy's built-in appimage plugin (appimagetool 2023-03, runtime embedded) is used instead. Its runtime needs **libfuse2** to mount the image: Ubuntu 24.04+ lacks it by default, so there the AppImage needs `sudo apt install libfuse2` or `--appimage-extract-and-run`. The static runtime would remove that; it needs the owner's yes for one more download (`AppImage/type2-runtime` releases), then appimagetool's `--runtime-file` and a pin.
  - **AppImage repack.** linuxdeploy strips and patchelfs every ELF in the AppDir, so `libcronet.so` no longer matched its stamp's `so_sha256`. `in-container.sh appimage-repack` copies the staged engine, Cronet and `daal` back byte for byte, makes the icon links relative (the bundler wrote an absolute `.DirIcon` with `/src/client-shell/…` in it) with the 512 px icon at the root, and packs again with the appimagetool inside the pinned linuxdeploy. `verify-linux` checks the extracted image: glibc ≤ 2.35 over all 178 ELF files, our four files equal to the deb's, one engine, libayatana inside, no absolute links, no build paths, the menu entry equal to the deb's (plus `X-AppImage-Version`), `Daal.AppImage status` → 3.
  - The AppImage's gtk hook does set `GDK_BACKEND=x11` (and `GTK_THEME=Adwaita:…`): it runs under XWayland.
  - **Host programs from the AppImage (new `core/hostenv.rs`).** AppRun points `LD_LIBRARY_PATH`, `GSETTINGS_SCHEMA_DIR`, `GIO_EXTRA_MODULES`, `PATH`, … into the image; the PC's `gsettings` then loads the image's GLib, cannot load its dconf module and writes to a memory store (measured), i.e. a connect would not set the system proxy and a login restore would not clear it. Every host program Daal starts (`gsettings`, `gio`, `xdg-open`, the clipboard tools) now gets those entries taken out (no-op outside an AppImage).
  - Checked: `tools/release/desktop/install-test.sh` on `ubuntu:22.04` (apt install, files, desktop-file-validate, xdg-mime by glob and by magic, default app, `daal --help`/`status`, a headless `daal run`, the AppImage extracted and `status`, purge leaves nothing). `ubuntu:24.04` was not on the machine, so not run (never pulled). Host GNOME (Ubuntu 26.04, Wayland), the AppImage with `--appimage-extract-and-run` in isolated XDG dirs: menu entry, 8 icons, desktop shortcut (trusted), autostart entry, window `_NET_WM_ICON` 256×256 teal, tray item registered (the off icon), `quit` clean, GNOME proxy untouched.
  - Not done here: S8 (`/usr/bin/daal` name clash, needs `apt-file`), the dash/Alt-Tab look on Wayland for the deb (M5), the AppImage's own menu entry does not register the MIME types.

### M4: Windows engine DLL, proxy path and NSIS installer (cross-built in the container)

**M4.1 Engine DLL**
- **`tools/build-engine-desktop.sh:62-65`:** the `windows/amd64` case sets `LIB=libdaalcore.dll`, `CRONET=libcronet.dll` and `CC=x86_64-w64-mingw32-gcc-win32`.
- **Header file:** `rm -f "$OUT/libdaalcore.h"`, since the `${LIB%.so}.h` expansion does not match `.dll`.
- **Export check:** on PE files, use `x86_64-w64-mingw32-objdump -p | grep -w engine_set_proxy_mode` in place of `nm -D`.
- **New import check:** only `KERNEL32.dll` and `msvcrt.dll` may appear. This catches a posix-thread mingw.
- **Cronet:** stage `libcronet.dll` from `~/go/pkg/mod/github.com/sagernet/cronet-go/lib/windows_amd64@<pinned>/`. `tools/cronet/check-libcronet-stamp.sh --desktop-pair` learns the `.dll` / `windows_amd64` names.
- **Tests:**
  - `core/abi/tun_fd_test.go` gets `//go:build unix`.
  - `.github/workflows/gate.yml` gets, in the existing Go job (a Linux job; no Windows runner), `GOOS=windows go vet` for `./engine ./desync ./cmd/libdaalcore ./proxy/... ./routestore/...` and `./abi` with the release tags.
- **Spec fixes:** correct `specs/desktop-proxy-mode-v1.md:769-778`. The modernc-libc Windows files are restored (`third_party/modernc-libc/DAAL-PATCH.md:59-64`).
- **Accept:** the script builds the DLL in the container, the exports equal the `.so`'s 76 `engine_*`, and the imports are clean.

**M4.2 Never unload the Go DLL**
- `core/engine.rs:270-`: on Windows, wrap the `libloading::Library` in `ManuallyDrop`, or `mem::forget` it on every error path after load. FreeLibrary on a Go c-shared DLL is unsafe (golang/go#11100).
- **Test:** a cfg(windows) unit test is not runnable here. Code review plus the S3 VM run with a renamed export: the error is shown, no crash.
- (critic) Verified: `Engine::load` (`daal-desktop-core/src/engine.rs:270-275`) holds the library in an `Arc<Library>`, so every `?` after it drops the last reference and unloads. The "error is shown" part needs D28 first: today a load error is a `panic!` in `run()`.
- (critic) **M4.2b, D28:** make a load failure take the existing engine-unavailable path, on every desktop OS. Test on the host with `DAAL_ENGINE_LIB` pointing at a non-library file: the window opens and says Daal did not start. VM: delete `resources\libdaalcore.dll` (what an antivirus quarantine looks like) → same.

**M4.3 Windows shell compile (spike S1, then fix)**
- With network (`--fetch`): `cargo check --target x86_64-pc-windows-gnu` for `daal-desktop-core`, `daal-host` and `src-tauri`. Fix what fails.
- `sysproxy/windows.rs` (WinINet, RunOnce), `autostart/windows.rs`, `ipc/windows.rs` and the instance mutex all compile there.
- **Accept:** `build-desktop.sh --windows --compile-only` is green.

**M4.4 Installer build**
- **Command:** `npx tauri build --target x86_64-pc-windows-gnu --bundles nsis`, run twice, with `webviewInstallMode` overridden by `--config`:
  - `embedBootstrapper` → `Daal_<v>_x64-setup.exe`;
  - `offlineInstaller` → `Daal_<v>_x64-setup-full.exe`.
- **Staging:** a fresh `src-tauri/stage/windows-x64/` holds `libdaalcore.dll`, `libcronet.dll` and the stamp.
- **Bundler tools:** `nsis_tauri_utils.dll` is fetched once and hash-pinned in `tools.sha256`. The WebView2 bootstrapper and offline installer are fetched in `--fetch`, and their Authenticode signature is checked with `osslsigncode verify` (signer: Microsoft). Microsoft changes these files under fixed URLs, so their hash is recorded, not pinned.
  - (review 2026-12-17) **Built:** `in-container.sh verify-tools` runs before every offline `tauri build` (Linux and Windows). Every file in the bundler's cache (`$CACHE/home/.cache/tauri`) must match `tools/release/desktop/tools.sha256`, except byte-equal copies of the image's own `/usr/share/nsis` files; a missing pin or a mismatch stops the build. The cached WebView2 copies are pinned too (a new Microsoft file means a deliberate re-pin). WebView2 `.exe` files and the shipped `WebView2Loader.dll` must carry an intact Authenticode signature by Microsoft Corporation from a Microsoft code-signing CA; the chain itself is not verified (the Microsoft root is not in the image). The pin file is empty until the downloads are approved. The Dockerfile pins `ubuntu:22.04` by digest; `toolchain.txt` records it.
- **Accept:** both installers build offline from the warm cache.
- (build 2026-12-17) **Done, offline.** Owner approval of 2026-12-17 for three downloads, made by `build-desktop.sh --fetch-windows-tools` (also part of `--fetch`) and pinned by sha256 in `tools.sha256`: `nsis_tauri_utils.dll` v0.5.3 (GitHub; its SHA1 equals the bundler's pin `75197FEE…`, checked again before every build), the WebView2 Evergreen bootstrapper and the Standalone installer x64 (Microsoft fwlinks; both signed by Microsoft Corporation under Microsoft Code Signing PCA 2024, which `authenticode_microsoft` now accepts only when the signature shows it issued by Microsoft Root Certificate Authority 2011). `verify-tools windows` runs before and after the bundler and needs all three. **The bundler's `offlineInstaller` mode cannot run offline**: tauri-bundler 2.8.1 (`webview2_guid_path`) sends a HEAD request to the fwlink on every build to learn `<GUID>/<file>`, even with the file cached. So the bundler runs once in `embedBootstrapper` mode (small installer), and `in-container.sh nsis-full` makes the full one from the same `installer.nsi` with three defines changed (`INSTALLWEBVIEW2MODE`, `WEBVIEW2INSTALLERPATH` → the pinned cache file, `OUTFILE`), run through makensis as the bundler runs it. `verify-windows` checks both: names, per user (`INSTALLMODE currentUser`, manifest `asInvoker`), hooks before both `CheckIfAppIsRunning`, English + our `Farsi.nsh` (the bundler adds a BOM), `.sbp`/`.sbpx`, shortcuts, the same program files in both (byte-equal to the built and staged ones), the WebView2 piece equal to its pin, and the two scripts differing in exactly those three lines. Sizes (build e5c4a20): `Daal_0.3.0_x64-setup.exe` 21,399,001 bytes; `Daal_0.3.0_x64-setup-full.exe` 318,806,914 bytes. The Standalone installer is 295 MB and does not compress, so the full one is about +297 MB, not +130 MB (D3, §5.11). Installers are not byte-reproducible (makensis stamps the plugin DLLs with the build time).
- (review 2 2026-12-17) **Signatures verified, not only read.** `authenticode_microsoft` now runs `osslsigncode verify -CAfile/-TSA-CAfile tools/release/desktop/microsoft-roots.crt` and needs "Signature verification: ok" and "Timestamp Server Signature verification: ok" on the primary signature, a matching file digest and the signer Microsoft Corporation. The PEM holds Microsoft Root Certificate Authority 2011 (code signing) and 2010 (time stamps), exported from the offline Win11 VM's `LocalMachine\Root` by thumbprint (no download); `in-container.sh` refuses it unless it is exactly those two certificates by SHA-256. The bootstrapper's second, self-signed "EdgeBuild" signature (its install tag) is ignored. Before this, the check read DN strings from unverified embedded certificates, and the pins rested on TLS to go.microsoft.com plus that check. The three pinned files were also checked by Windows itself in the VM (`Get-AuthenticodeSignature`: Valid; same sha256 as the pins), as was `WebView2Loader.dll`.
- (review 2 2026-12-17) **Both installers are now made by `in-container.sh nsis-installers`** from the bundler's `installer.nsi` (the bundler's own `bundle/nsis/*-setup.exe` is no longer used): the small one with exactly two lines changed (the upgrade fix in M4.6, and `OUTFILE`), the full one from that with the same three defines changed as before. `verify-windows` diffs the bundler's script against the small one (2 lines) and the small against the full (3 lines), checks the `/UPDATE /P` line and that the template's conditional `/UPDATE` is gone, and checks our `English.nsh` as it does `Farsi.nsh`.
- (build 7c1cab9, 2026-12-17) Offline release build, both installers through `nsis-installers`, all checks green: `Daal_0.3.0_x64-setup.exe` 21,402,026 bytes, sha256 `53ec99c8ab79532189dd23f5fd76f6d95bf39e899188daaa42df365015249e3b`; `Daal_0.3.0_x64-setup-full.exe` 318,809,618 bytes, sha256 `7e1808b9531473506adc850d0e311eb818ed6e914a991e6051fe2b2f309761c4`. Unsigned (no Authenticode key; the build says so).
- (critic) The msvc fallback (D1), if it is ever taken, needs `-C target-feature=+crt-static`, or the exe needs `VCRUNTIME140.dll`, which clean family PCs may not have and which would be one more download.

**M4.5 `tauri.windows.conf.json`**
- `bundle.targets: ["nsis"]`.
- `resources` map: `stage/windows-x64/*` → `resources/*`, three entries.
- `bundle.windows.nsis`:
  - `installMode: "currentUser"`
  - `languages: ["English","Farsi"]`
  - `customLanguageFiles: {"Farsi": "packaging/windows/nsis/Farsi.nsh"}`
  - `displayLanguageSelector: false`
  - `installerIcon: "icons/icon.ico"`
  - `installerHooks: "packaging/windows/nsis/hooks.nsh"`
  - `startMenuFolder` unset (shortcut directly in Programs)
  - no header or sidebar images
  - (VM review 2026-12-17) **Now a sidebar image**: `sidebarImage: "../packaging/windows/nsis/sidebar.bmp"`, 164×314, the eagle of `daal-app-icon-1024.png` on its teal `#0D2E35`, drawn by `tools/gen-installer-images.py` (Pillow; `--check` runs at the start of `build-desktop.sh --windows`). No header image (the header strip stays white with the page title). The footer is no longer "Nullsoft Install System v3.08-2": both language files set `^Branding` (en "Daal", fa «دال»); `bundle.copyright` stays unset, so the exe's version resource is unchanged.
- **Farsi strings:** `packaging/windows/nsis/Farsi.nsh` holds the full LangString set, keyed from the bundler's `English.nsh` for CLI 2.10.1 (about 30 keys: `addOrReinstall`, `createDesktop`, `appRunning`, `deleteAppData`, …). It is written per `docs/style/farsi.md`. Confirm the bundler 2.10.1 ships `Farsi.nsh` as the base.
  - (critic) Checked in the CLI binary: the bundler 2.10.1 has a built-in **Persian** set, `LangString … ${LANG_PERSIAN}`, 27 keys, the same 27 as English. It is poor (typos such as «کامپونتت» and «در حال اجر», `unableToUninstall` says «قابل نصب نیست», «کشته شدن» for "kill", English loanwords «ورژن», «ارور», «دیتا»), so all 27 are rewritten, not reviewed. The language **name** in the config is therefore most likely `"Persian"`, not `"Farsi"` (the template inserts `!insertmacro MUI_LANGUAGE "{{this}}"`, and NSIS's own file is `Farsi.nlf`, so how the bundler maps the two is not visible from here; medium-low confidence). The first M4.4 run tries `languages: ["English","Persian"]` with `customLanguageFiles: {"Persian": "../packaging/windows/nsis/Persian.nsh"}`, falls back to `"Farsi"` if makensis rejects it, and records which one built.
  - (critic) The installer's language follows the Windows display language (`displayLanguageSelector: false`); a family PC with an English Windows gets the English installer. Accepted.
- **Shortcuts:** the desktop shortcut is the bundler's finish-page checkbox, ticked by default; silent installs create it as well. The Start menu shortcut is always created. Both use `icon.ico` from the exe resource.
- **Exe imports:** `x86_64-w64-mingw32-objdump -p daal-desktop.exe`. Allowed DLLs: system DLLs plus `WebView2Loader.dll`, which must be inside the installer (gnu target). Fail on `libgcc_s_seh-1.dll`, `libwinpthread-1.dll` or `libstdc++-6.dll`.

**M4.6 NSIS hooks: `packaging/windows/nsis/hooks.nsh`**
- **`NSIS_HOOK_PREINSTALL`**, when an existing install is found, and **`NSIS_HOOK_PREUNINSTALL`**. Both run **before** the bundler's `CheckIfAppIsRunning`, so each one does this itself:
  - (critic) Order confirmed in the 2.10.1 template: `Section Install` inserts `NSIS_HOOK_PREINSTALL` then `CheckIfAppIsRunning "${MAINBINARYNAME}.exe"`; `Section Uninstall` does the same with `NSIS_HOOK_PREUNINSTALL`. `Section WebView2` runs before both. The hook acts only when `$INSTDIR\daal-desktop.exe` exists.
  1. If `daal-desktop.exe` is running: `ExecWait '"$INSTDIR\daal-desktop.exe" --quit'`. The running app takes `disconnect_for_exit` and the system proxy is put back.
     - (critic) Exit code 9 (busy, M1.3): do **not** kill. Show the bundler's existing `$(appRunning)` message (no new string) and `Abort`; the person finishes or cancels the publisher work and runs the installer again.
  2. Poll `nsis_tauri_utils::FindProcess` for up to 10 s.
  3. Still running → `KillProcess`.
  4. `ExecWait '"$INSTDIR\daal-desktop.exe" --restore-proxy'`.
  5. Uninstall only, when not in update mode: `DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\RunOnce" "DaalProxyRestore"`, then the same for `…\Run` `Daal` (the bundler also does this) and `…\Explorer\StartupApproved\Run` `Daal`.
     - (critic) Confirmed: the template has `${If} $UpdateMode <> 1` → `DeleteRegValue HKCU "…\Run" "${PRODUCTNAME}"`.
     - (critic) Step 4 restores only if the marker is there; RunOnce must be deleted **after** step 4 succeeds, never before (if the restore fails, the RunOnce value is the last way back, but it points into `$INSTDIR`, which is about to be deleted; see §4 "install folder gone").
- **Uninstall "delete app data" checkbox:** default bundler behaviour. It removes `%APPDATA%\org.daal.desktop` and `%LOCALAPPDATA%\org.daal.desktop` (WebView2 data) and never `%APPDATA%\daal`. So routes and the operator DB survive an uninstall, unless the owner decides otherwise (§5).
- (review 2026-12-17) **Built as above** in `packaging/windows/nsis/hooks.nsh`: `--quit` (exit 9 → `$(appRunning)` + Abort, never kill), up to 10 s of `FindProcessCurrentUser`, `KillProcessCurrentUser`, `--restore-proxy`. Uninstall, not update: on exit 0 the RunOnce and StartupApproved values and `%APPDATA%\daal\desktop-shell.json` (D12) are deleted; on any other exit the uninstall stops with the template's `$(unableToUninstall)`, so the exe and the RunOnce value stay to put the setting back. `$(appRunning)` now shows only in the busy case.
- (review 2 2026-12-17) **Upgrades no longer uninstall for real.** The template's reinstall page preselects "Uninstall before installing" for an upgrade or a downgrade and then ran the OLD uninstaller with `_?=` but without `/UPDATE` (the template adds it only when the installer itself got `/UPDATE`, which only Tauri's updater passes; Daal has none). That was a full uninstall in the middle of an upgrade: the prefs file (autostart "already seeded"), StartupApproved, RunOnce, the Run value, the shortcuts and their taskbar pins and the association went, the old uninstaller's confirm page with "delete app data" showed, and the new version seeded start at login ON again (D12), so a person who had turned it off got it back. Fix: `nsis-installers` changes exactly one line of the bundler's script so the old uninstaller always gets `/UPDATE /P` (the installer always installs right after it; every Tauri 2 uninstaller understands both, so this also works over an installed 0.3.0). `/UPDATE` makes the hook and the template keep everything above; `/P` skips the confirm page. A real uninstall (Settings → Apps, `uninstall.exe`) is unchanged. Chosen over a pinned copy of the whole 2.10.1 template (900 lines to keep in step) and over a registry marker set in `.onGUIInit` (hooks.nsh is included before the template declares `$PassiveMode`/`$UpdateMode`, so a hook function cannot set them, and the old uninstaller would need the new hook anyway).
- (review 2 2026-12-17) **WebView2 installer left in %TEMP%.** The template copies the WebView2 installer to `$TEMP` (295 MB in the full installer, 2 MB in the small one), runs it and never deletes it. `hooks.nsh` now deletes both names in `NSIS_HOOK_POSTINSTALL` and in `.onInstFailed` (Section WebView2's `Abort` ends the install before `Section Install`; the template has no `.onInstFailed`). `verify-windows` greps for the deletes.
- (review 2 2026-12-17) **The "delete app data" box says what it does** until §5 item 7 is decided: en "Also clear the app's page data (routes and keys stay)", fa «اطلاعات صفحهٔ برنامه هم پاک شود (راه‌ها و کلیدها می‌مانند)» (review 3: «راه‌ها», the glossary's word for route, was «مسیرها»). It removes only `%APPDATA%`/`%LOCALAPPDATA%\org.daal.desktop` (WebView2), never `%APPDATA%\daal`. The English set is now our own `packaging/windows/nsis/English.nsh` (`customLanguageFiles`): the bundler's 27 keys, only `deleteAppData` changed.
- **Accept:** the generated `target-…/nsis/x64/installer.nsi` contains the hooks in that order (a grep check in the release script).
- (VM review 2026-12-17, clean-VM test of build 7c1cab9) **Fixes, built offline:**
  - **B1 association traces after an uninstall.** The bundler's `FileAssociation.nsh` backs up the type's class to `Daal.File_backup` before writing `Daal.File` (so a reinstall backed up `Daal.File` itself) and its `APP_UNASSOCIATE` only writes the backup back and deletes the `Daal.File` class. `NSIS_HOOK_PREINSTALL` now puts back the real previous class (or "") when the type already says `Daal.File`; a new `NSIS_HOOK_POSTUNINSTALL` (not in update mode) deletes `Daal.File_backup`, the `.sbp`/`.sbpx` (default) only when it is `Daal.File` or empty, Explorer's `FileExts\.<ext>` `OpenWithProgids` `Daal.File`, `OpenWithList` entries for `daal-desktop.exe` (and their `MRUList` letter), `UserChoice` only when its ProgId is `Daal.File`, then each key only when nothing is left in it (values checked, not only subkeys), and `Software\Classes\Applications\daal-desktop.exe`; then `SHChangeNotify`. Another program's class or values are never deleted (true only since review 3 below: before it, the template's `APP_UNASSOCIATE` wrote the class from before Daal over a program that took the type later). `verify-windows` checks the hook's extension lists equal the script's `APP_ASSOCIATE` lines.
  - **B2** the same hook deletes `HKCU\Software\Daal\Daal` (install folder, "Installer Language") and `Software\Daal` if empty; the template did so only with the "page data" box ticked. Daal keeps nothing there.
  - **N3** the uninstaller has Daal's icon: `hooks.nsh` defines `MUI_UNICON` (the installer's `icons/icon.ico`; hooks.nsh is included before the first page, where MUI reads it). `verify-windows` checks that include order, and decodes each installer's LZMA stream (the image's 7z 16.02 does not show the uninstaller) and finds no image of any NSIS stock `.ico` in it (a control installer with the default icon has all 7 of `modern-uninstall.ico`); it also checks `sidebar.bmp` is `$PLUGINSDIR/modern-wizard.bmp`.
  - **N4 page text.** `English.nsh` and `Farsi.nsh` now also set NSIS's own page strings (Modern UI `MUI_TEXT_*`/`MUI_UNTEXT_*` and the `.nlf` `^…` strings: captions, buttons, directory and confirm texts, space lines, details), short, and in Persian with «دال» (`^Name` too); a LangString set after `MUI_LANGUAGE` wins (warning 6030 silenced in those blocks only). The bundler's 27 English keys are shortened to plain words too. **RTL:** the Finish page's boxes already sat right of their labels (nsDialogs handles RTL); the uninstall confirm page's "page data" box did not (the template passes its mirrored style as the string `"0 | 0x00400000"`, which reaches `CreateWindowEx` as 0) and its folder showed as `\C:\Users\…`. `in-container.sh nsis-installers` now changes a third line of the bundler's script, the confirm page's `MUI_PAGE_CUSTOMFUNCTION_SHOW un.ConfirmShow` → `un.DaalConfirmShow` (hooks.nsh: calls `un.ConfirmShow`, then in Persian wraps the shown path in LRM marks, display only, and gives the box `BS_LEFTTEXT|BS_RIGHT` and `WS_EX_RTLREADING|WS_EX_RIGHT`); `verify-windows` now wants 3 changed lines, that line, and the template's original. The English "Size:141 Kb  Files:1  Folders:2" status line (FileFunc `GetSize`, a fixed string) is gone: the hook hides the install page's status line during `Section Install` and shows it again in `POSTINSTALL` and `.onInstFailed` (an Abort's reason stays visible); only with a window.
  - Not yet seen on screen: the VM run of these installers is the next step (Persian pages through a throwaway `StrCpy $LANGUAGE 1065` copy of the script, as before).
  - (build 7bd39ad, 2026-12-17) Offline release build, all `verify-windows` checks green (no makensis warnings beyond the usual 5202/5050): `Daal_0.3.0_x64-setup.exe` 21,407,036 bytes, sha256 `beef8a62014037232ea11deb1c5809751dfa595f61ab7afd67f06c97cbd1e177`; `Daal_0.3.0_x64-setup-full.exe` 318,812,330 bytes, sha256 `1f685bc6e00a2d5db6f7aa3686b33b47857288fb47049002210ebc0491b4bcfb`. A throwaway copy of the small script with `StrCpy $LANGUAGE 1065` in `.onInit` compiles (not kept).
- (review 3 2026-12-17, build 09815cc) **Fixes after the review of build 7bd39ad:**
  - **The PREINSTALL guard no longer writes.** It changed `.sbp`/`.sbpx` (default) before `CheckIfAppIsRunning` and the file copies, so a reinstall that stopped there left Daal installed but the types opening nothing (VM, build 7bd39ad: a locked `libcronet.dll`, Abort on the write error → (default) ""). Now `DAAL_ASSOC_GUARD` only reads the class from before Daal into a variable; `NSIS_HOOK_POSTINSTALL` writes it to `Daal.File_backup` after `APP_ASSOCIATE` (`DAAL_ASSOC_BACKUP`). VM, build 09815cc: the same abort leaves (default) `Daal.File`; a reinstall leaves the backup "".
  - **An uninstall keeps a program that took the type later.** The template's `APP_UNASSOCIATE` wrote the backup into (default) without looking, so install Daal (backup ""), another program takes `.sbp`, uninstall Daal → `.sbp` gone (VM, build 7bd39ad). `NSIS_HOOK_PREUNINSTALL` (uninstall and update) now sets the backup to the type's current class when that is not `Daal.File` (`DAAL_UNASSOC_GUARD`). VM, build 09815cc: `.sbp` = `Other.sbp` survives the uninstall.
  - **Windows' own traces of the "Open with" choice.** After "Open with → Choose another app → Daal → Always" build 26300 writes `FileExts\.sbp\UserChoice` (removed already) and `ApplicationAssociationToasts` `Daal.File_.sbp` = 0, which stayed after the uninstall; it wrote no `UserChoiceLatest`. `DAAL_UNASSOCIATE` now deletes `Daal.File_.<ext>` and, for newer builds, `UserChoiceLatest` when its ProgId (value or `ProgId\ProgId`) is `Daal.File`. VM, build 09815cc: after that choice and an uninstall, `reg query HKCU /f Daal.File /s` finds nothing (`RecentDocs\.sbp`, Windows' list of opened files, stays).
  - **`verify-windows` checks where, not only what.** The hook greps searched the whole file. Now a parser of `hooks.nsh` wants: every statement of `POSTUNINSTALL` inside one `${If} $UpdateMode <> 1` … `${EndIf}`, with `DAAL_UNASSOCIATE` per type, the `MANUPRODUCTKEY` and `Applications\daal-desktop.exe` deletes and `UPDATEFILEASSOC` in it; `DAAL_UNASSOC_GUARD` per type unconditional in `PREUNINSTALL`; `DAAL_ASSOC_GUARD` per type in `PREINSTALL` and no registry write there; `DAAL_ASSOC_BACKUP` per type unconditional in `POSTINSTALL`; `DAAL_STATUS_LINE ${SW_HIDE}`/`${SW_SHOW}` unconditional in `PREINSTALL`, `POSTINSTALL`, `.onInstFailed`; the two guard macros as reviewed. Each mutation tried (guard dropped, a delete moved out, a type dropped, a guard made conditional, a write in the read-only guard, the status call dropped) fails it. The installer scripts still differ from the bundler's in exactly the 3 lines.
  - **The uninstaller's icon is proved to be Daal's**, not only "not stock": every image of `icons/icon.ico` must be in the decoded stream framed as NSIS writes the uninstaller icon (its size, an offset, the image); `daal-desktop.exe`'s own unframed copy of the icon does not count (a different `.ico` fails, checked on 7bd39ad).
  - **Persian:** «راه‌ها» for routes in the "page data" box; the details list's `^CreateFolder` «ساخت پوشه: », `^Extract` «کپی فایل: », `^ErrorWriting` «فایل نوشته نشد: », `^RemoveFolder` «حذف پوشه: », like `^CreateShortcut`/`^Delete`. Not seen on screen yet (Persian pages need the throwaway `$LANGUAGE` copy).
  - **`gen-installer-images.py --check`**: exit 2 with "needs Pillow" when Pillow is missing, exit 1 with the reason when stale; a pixel may differ by up to 8 per channel (the host's Pillow is not pinned; written with 12.1.1), size, 24-bit and the teal edge exact. `build-desktop.sh` shows the script's own message.
  - Offline release build 09815cc, all `verify-windows` checks green (makensis warnings only 5202/5050): `Daal_0.3.0_x64-setup.exe` 21,408,614 bytes, sha256 `f53040d4a221beb8d77b7bc731c10a212e88ff013d05f1777bc6a863c57c6d5c`; `Daal_0.3.0_x64-setup-full.exe` 318,815,215 bytes, sha256 `e09c513202547dfe5c562f2e287aae363fa0f73c18aaed09ce12b258dbe861b8`. VM screenshots `daal-vm-shots/w4-*.png`.

**M4.7 Windows-specific checks in `build-desktop.sh`**
- `7z l` on both installers: no `.so`, the three PE files, and `WebView2Loader.dll`.
- `strings` on every PE: no `/home/`, no host username, no `/src/client-shell`.
- Field-test sentinel absent from the DLL.
- Exe and DLL import checks.
- Version resource = `VERSION`.
- Outputs go to `dist-release/desktop/<v>/windows/`, with the same `SHA256SUMS` and `.sig`.
- Release notes text for testers: SmartScreen "More info → Run anyway". **No UPX**, ever (antivirus heuristics).
- (review 2 2026-12-17) The raw app folder for the VM tests is no longer written next to `windows/` in the version folder (where a copy of the folder for handing out would take it along): it goes to `dist-release/desktop/vm/<v>/windows-unpackaged-VM-ONLY/` with a `NOT-FOR-HANDOUT.txt` inside.
- (critic) Record both installer sizes in `toolchain.txt`; the full one is what travels by messaging app (§5.11).

### M5: Verification

Linux (no host sudo; containers run as root inside):

- Install test: `tools/release/desktop/install-test.sh` runs `ubuntu:22.04` and `ubuntu:24.04` (the latter is pulled only after network approval).
  - `apt-get install -y ./Daal_<v>_amd64.deb` resolves its dependencies. On noble, check that the t64 renames satisfy `libgtk-3-0`.
  - `daal version`; `daal run` headless; `daal status --json`.
  - The M2.3 accept flow through the test relay.
  - `xdg-mime` checks.
  - Uninstall leaves no file under `/usr`.
- GUI on the host GNOME (Ubuntu 26.04, which is above the 2.35 floor). Use the AppImage with `--appimage-extract-and-run`, or `dpkg-deb -x` into a prefix and run `usr/bin/daal-desktop`. Check all of these:
  - Icon in the dash and Alt-Tab (`StartupWMClass` matches).
  - Tray menu in en and fa.
  - Close goes to the tray.
  - A second launch raises the window.
  - Double-clicking an `.sbp` with Daal running opens the add sheet.
  - Autostart after logout and login.
  - Reconnect when the wish is set.
  - Quit restores the proxy.
  - With the AppIndicator extension disabled, Close quits and restores the proxy (review 2026-12-17; it minimizes while publisher work runs).
  - (critic) Dash, Alt-Tab and top-bar icon checked separately for the deb (Wayland) and the AppImage (whatever `GDK_BACKEND` it runs with); the Linux desktop shortcut if §5.13 says yes.
  - (critic) Kill `-9` while connected, then start Daal again from the menu: the proxy is put back at once (the start-up `recover()`), without a logout.
- Optional, with an Ubuntu 24.04 desktop ISO in qemu: a real `apt install`, the menu entry, "Open with Daal" in Nautilus, autostart from the deb path.

Windows 11 VM (qemu/KVM), in this order. Record each item as pass or fail in `docs/` with the build's SHA256.

1. Install `setup.exe` as a standard user:
   - no UAC prompt;
   - SmartScreen flow;
   - Start menu and desktop shortcuts with the teal icon;
   - English and Persian installer text (switch the VM display language), with RTL layout;
   - the `Daal` Run value is present after the first run.
2. The engine and Cronet load, and a naive route works through the test relay.
3. WinINet: apply on connect and restore on disconnect, checked in Settings → Proxy and in Edge.
4. Close goes to the tray:
   - the icon is readable at 100% and 150% DPI on a dark taskbar;
   - the first-close hint shows once;
   - left-click opens the window.
5. Desktop icon while Daal is hidden → the window shows. Double-click on an `.sbp` cold and while running → add sheet. `regedit` shows whether the association went to HKCU.
6. Reboot while not connected → Daal starts in the tray, not connected. Reboot while connected → it reconnects hidden. Turn it off in Task Manager → the Settings switch reads off.
7. Shut down while connected and hidden. After logon the proxy is direct. Tell which path did it from Windows' own records (the app writes no log on Windows, by design: M6 fix note): while connected, `HKCU\…\RunOnce\DaalProxyRestore` exists; after logon, Event Viewer → Applications and Services Logs → Microsoft → Windows → Shell-Core → Operational lists the RunOnce commands Explorer ran. No `DaalProxyRestore` entry: WM_ENDSESSION ran `disconnect_for_exit` and removed the value. An entry: RunOnce restored it.
8. Kill the process while connected, then log on → RunOnce restores the proxy.
9. Upgrade in place keeps `%APPDATA%\daal`. Uninstall while connected → proxy restored, Run and RunOnce values gone.
10. `setup-full.exe` on a VM snapshot with WebView2 removed, or a Win10 VM without it, with networking off → installs and runs.
11. RAM with Daal in the tray after a `--hidden` start, with no `msedgewebview2.exe`, compared with an open window (S5 number).
12. Microsoft Defender scan of all three PE files. Note any detection, for false-positive submission.
13. Second Windows account: its Daal cannot open the first user's pipe.
14. (critic) Pin the Start-menu shortcut to the taskbar, then start Daal from it: one taskbar button, not two (AUMID, D5 note). Icon sharp in the taskbar, Start menu, desktop, Alt-Tab, Task Manager, "Apps" in Settings, and the installer's own window, at 100% and 150%.
15. (critic) Publisher keystore (M1.0 `windows-native`): create a key, quit, start: it is still there.
16. (critic) Tray icon on **both** the light (Win11 default) and dark taskbar themes (D19).
17. (critic) First connect shows **no** Windows Firewall prompt (everything binds 127.0.0.1 only).
18. (critic) Kill the process while connected, then double-click the desktop icon (no logoff): the proxy is put back at once. Then the worse case: kill while connected, delete `%LOCALAPPDATA%\Daal` (a "cleaner" app, or a manual delete), log off and on: record whether the proxy is still set (the RunOnce value points at a missing exe; §4).
19. (critic) A `--hidden` start with the window never opened, connected, then log off: does the app get the end-of-session message with no window (S9)? Read the Shell-Core events as in item 7.
20. (critic) Delete `resources\libdaalcore.dll` and start: the "did not start" screen, not silence (D28).

(critic) Before item 10: confirm the VM really lacks WebView2 (the `pv` value under `HKLM\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}` and the HKCU twin are absent); on Windows 11 it cannot be uninstalled, so item 10 needs a Windows 10 image installed without updates. (critic) Item 1's Persian installer check needs the Persian display language pack in the VM, which is a network download inside the VM.

(review 2 2026-12-17) **VM run of build 7c1cab9** (Win11 26H2, offline, from the clean-install snapshot, standard per-user install started from the logged-on user's limited token; reverted afterwards). Installers copied in without Mark-of-the-Web, so SmartScreen was not exercised. No relay was used, so nothing ran "while connected"; the WinINet proxy read `ProxyEnable=0`, no server, no PAC before and after every step.
- Full installer, fresh, default choices: no UAC prompt; Start menu and desktop shortcuts, `.sbp`/`.sbpx` → `Daal.File`; "Run Daal" on the finish page started it, which wrote `Run\Daal` (`--hidden`) and `autostart_seeded:true`. Dummy `MicrosoftEdgeWebView2RuntimeInstaller.exe`/`MicrosoftEdgeWebview2Setup.exe` put in `%TEMP%` beforehand were gone afterwards (the POSTINSTALL delete). The directory page shows "Space required: 344.4 MB" (it counts the WebView2 copy).
- Pinned to the taskbar from the running window; one button for the pin and the running app.
- **Upgrade, autostart off in Daal** (Daal's switch deletes `Run\Daal` and the StartupApproved value; done the same way in the registry, Daal left running): a VM-only 0.3.1 copy of the small installer (`dist-release/desktop/vm/0.3.0/upgrade-test/`, the same script with `VERSION` changed), default choices. The reinstall page preselected "Uninstall before installing"; the old uninstaller ran with no confirm page, Daal quit. After the install and the finish page's start of 0.3.1: `Run\Daal` still absent, prefs file kept (`autostart_seeded:true`), shortcuts, taskbar pin and association in place. Pass.
- **Downgrade, autostart off in Task Manager** (`Run\Daal` present, `StartupApproved\Run\Daal` = `03 00…`): the full 0.3.0 installer over 0.3.1, default choices ("Uninstall before installing" preselected): both values unchanged after the install and Daal's start, prefs, shortcuts and pin kept. Pass.
- **Uninstall** (`uninstall.exe`, Daal running, box ticked): the box reads "Also clear the app's page data (routes and keys stay)" on one line. Daal quit; `Run`, `StartupApproved`, `RunOnce`, the prefs file, both shortcuts, the taskbar pin, the association and `%LOCALAPPDATA%\org.daal.desktop` gone; `%APPDATA%\daal` (databases, keys) stays, as the box says. Pass.
- **No-WebView2 path, approximated:** Windows 11 cannot drop its runtime, so the machine registration was hidden (HKLM `…\Clients\{F3017226…}\pv` renamed, elevated) and the full installer run with defaults, offline. Section WebView2 ran `MicrosoftEdgeWebView2RuntimeInstaller.exe /silent /install` from the non-elevated installer: no UAC prompt, about 70 s, exit 0 ("WebView2 installed successfully"), a per-user runtime 159.0.4402.55 (HKCU `pv`, `%LOCALAPPDATA%\Microsoft\EdgeWebView\Application`), the 295 MB copy gone from `%TEMP%`, Daal started with its own `EBWebView` folder. The machine-wide runtime's files were still on disk, so a PC that never had WebView2 (Windows 10 without it) stays unverified; a non-zero exit would still abort the whole install (template).

Test relay: rented on Hetzner only after the owner says yes, and **deleted right after the test**. IR-T1 is never used or touched.

(M5 run 2026-12-17) **Connected run through a test relay.** Per-item record: `docs/desktop-m5-results.md`. Relay `desk-test` (Hetzner CX23, fsn1) rented from the S8+ at 21:56 CET, deleted from the S8+ at about 23:18 CET (server, SSH key, firewall, relay); IR-T1 untouched. Builds: Linux 70c0e2d (deb `9afba6ca…92274`, rpm `7cdecde5…1ce5`, AppImage `52c0e85c…bf8d`), Windows 09815cc (`setup-full.exe` `e09c5132…61b8`, `setup.exe` `f53040d4…6c5c`), retest of the one failure on 61f53ac (hashes in the M5 fix note below). Egress was compared with the relay's address; the record says only "egress = relay IP".
- **Headless `ubuntu:22.04`** (M2.3 accept): install, `daal run`, import of the File for everyone with the trust step (words matched the phone), connect, `curl -x` 200, `status --json`, egress = relay IP, no destination in any log or state file, disconnect, purge leaves nothing under `/usr`: all pass. `ubuntu:24.04`: not run (image pull needs network approval).
- **Host GUI** (deb prefix, nested Xwayland): address copy, `.sbp` trust and add, connect sets the GNOME proxy, egress = relay IP by curl and by libsoup with the system resolver (VLESS Reality and Naive), disconnect / quit / no-tray Close / `kill -9` + restart all put the proxy back exactly, second launch hands over to the window, `.sbp` while running → add sheet: pass. `.sbpx`: **fail** (ErrBridge, `daal-deploy` not shipped), pass after the fix. Skipped: tray menu, Close to tray, `--hidden` without a webview (the host's AppIndicator extension is off; enabling it is an owner setting), dash and Alt-Tab icons and logout/login autostart (need the owner's real session).
- **Win11 VM** (online, full installer): SmartScreen with Mark-of-the-Web ("Windows protected your PC" → More info → Run anyway), no UAC; items 2, 3, 4, 5, 6, 7 (and 19: WM_ENDSESSION ran `disconnect_for_exit` with the window never opened), 8, 9, 11 (about 62 MB private hidden vs about 180–190 MB open), 12 (Defender clean), 17, 18 (first half), 20: pass. `.sbpx` by double-click: **fail**, pass after the fix. 15: skip (a publisher key needs a Hetzner token; the device key in Credential Manager persisted over 4 restarts). Not run: Persian installer text, icon sharpness and DPI, light/dark taskbar (16), HKCU association check, Task Manager switch-off, 10 (see review 2), 13, 14 (pin passed in review 2), 18 second half.
- **Found in the run:** a RunOnce race at Windows logon (Run starts Daal, which reconnects and writes its restore entry; Explorer's later RunOnce pass deletes it, so that session has no backstop); the Windows desktop app writes no log; `daal connect` returns about 0.25 s before the GNOME proxy is set; ErrBridge and "could not start" advise a restart that cannot help; the first-close hint says "by the clock" while Windows 11 puts the icon in the overflow. Smaller ones are in the record. What became of each: the "(M6 fix 2026-12-18)" note below.

(M5 fix 2026-12-17) **A person's `.sbpx` could not be opened on any packaged desktop.** The unseal runs `daal-deploy users-unpack-sbpx` (`daal-wizard/src/recipient_sbpx.rs`), found by `daal_host::wizard::deploy_beside_exe`, but no package shipped `daal-deploy`: the add sheet showed ErrBridge (BinaryMissing), on Linux and Windows alike, and every publisher verb on desktop failed the same way. Build 61f53ac ships it as the Tauri `externalBin` `binaries/daal-deploy` (`packaging/tauri.release.<os>.json`), built by `in-container.sh deploy <goos>` from `cmd/daal-deploy` with `CGO_ENABLED=0`: a static ELF (`/usr/bin/daal-deploy`, the AppImage's `usr/bin`), and on Windows `daal-deploy.exe` beside `daal-desktop.exe`, importing only `kernel32.dll`, linked for the GUI subsystem so no console window opens when the app runs it. About 13 MB each. `verify-linux`, `verify-windows`, `appimage-repack` and `install-test.sh` check it is there and is the file built; a `daal-host` test checks both release configs list it. Hashes (61f53ac): deb `3ee65f80…bd499`, rpm `8a9d6793…d2863`, AppImage `e994561c…237d3`, `Daal_0.3.0_x64-setup-full.exe` `be273ec1…22a57`, `Daal_0.3.0_x64-setup.exe` `6f7c167e…76b0e`. Retest through the same test relay with new per-person files from the S8+ (the earlier identities were gone with their test state): Linux GUI (deb prefix, nested X) `.sbpx` → trust words matched the phone → connected → egress = relay IP, GNOME proxy back to 'none' after disconnect; Win11 VM (full installer, online) `.sbpx` opened from Explorer's association → same words → connected (VLESS Reality) → WinINet set, egress = relay IP (curl and system proxy), `ProxyEnable=0` after disconnect. Pass on both. Desktop publisher flows (renting from a PC) were not exercised. **Windows publisher verbs are unverified** until the M6 VM steps below pass: build 61f53ac gave the helper an environment without `SystemRoot`, so its networked verbs would most likely have failed there (fixed in d9f8d213).

(M6 fix 2026-12-18) **Review of the daal-deploy ship, and the M5 found-not-fixed list.** On `feat/desktop-packaging`; no package rebuilt yet (the next step builds and runs the VM). Tests: `cargo test -p daal-desktop-core -p daal-host -p daal-cli -p daal-wizard` 1174 passed, 0 failed, 2 ignored; `cargo check --target x86_64-pc-windows-gnu` of the same four crates with their tests: clean; `go test ./deploy/provjournal ./deploy/cli` ok, and the provjournal tests cross-compile for Windows; client-ui vitest 2479 passed, `tsc --noEmit` clean; `tools/check-screen-text.mjs` ok; `install-test.sh` on the 61f53ac deb (ubuntu:22.04) with the new unseal round trip: pass.
- **The helper's environment on Windows** (d9f8d213): `apply_env` kept only `PATH`; Winsock does not start without `SystemRoot` (WSAStartup 10106), which Go's `os/exec` adds and Rust's `Command` does not. Windows now also keeps `SystemRoot`, `WINDIR`, `TEMP`, `TMP`, `USERPROFILE`, `LOCALAPPDATA`; Linux still `PATH` only; no proxy variable on either. Tests: the list per system (`child_env`), a real Linux spawn that sees only `PATH`, and a `#[cfg(windows)]` spawn that must see `SystemRoot` (runs in the VM).
- **No PATH lookup in release builds** (d9f8d213): `SubprocessRunner::new(None)` ran the first `daal-deploy` on PATH and handed it the token file, private keys on stdin and the records. A release build now runs nothing and answers `BinaryMissing`; a debug build keeps the bare name for development (`with_path_lookup`).
- **Plaintext after a failed unseal** (d9f8d213): every failed attempt now removes its output (it was only `SubprocessFailed`), and a failed stdin write kills and reaps the helper before answering. Test: a stand-in helper that writes the plaintext, exits 0 and answers garbage leaves nothing in `<staging>/sbpx`.
- **Journal lock on Windows** (9a8fcf6d): `provision` takes an exclusive `LockFileEx` lock on `<journal>.lock` (not on the journal: Windows locks are mandatory and the app reads it); `is_locked` asks for a shared lock on the same file (`lock_path`); `remove` deletes both. Unix unchanged (flock on the journal).
- **Installer and a running helper** (158fc236): `DAAL_STOP_AND_RESTORE` step 4b, after the proxy restore: up to 10 s for `daal-deploy.exe` to end, then `$(daalRelayBusy)` (fix 2, below; it was `$(appRunning)`) and Abort; never killed. `verify-windows` checks the lookup's place and that nothing kills it.
- **verify-windows gap** (158fc236): an app folder with `daal-desktop.exe` must have its own `daal-deploy.exe`. **install-test** step 4 seals a fixture to an RFC 7748 test pair and opens it with the installed helper (and a wrong key is refused).
- **`-H=windowsgui`** (review nit): kept. It is how M5 proved "no console window" and it works with pipes and exit codes; a person or support running `daal-deploy.exe` by hand must redirect: `daal-deploy.exe … > out.txt 2>&1`.
- **RunOnce race** (388d609d): the watcher writes the restore entry again on its next tick (2 s, or sooner when poked) when it is missing or is not this program's command, only while the setting is Daal's (set or held), the marker is on disk, and this process holds `sysproxy.lock`, so a real `--restore-proxy` is never fought (it would hold the lock). `RegGetValueW` reads the value. Linux's autostart entry gets the same check (fix 2, below: it only checked that the file was there). Tests: the pure decision `rearm_login_entry`, a deleted entry back on the next tick while set and held and not after a disconnect, a second Daal without the lock writes nothing.
- **`daal connect` before the proxy** (388d609d): a waited connect that carried, on a Daal that sets the system proxy, answers only after the watcher acted (`Owner::wait_settled`, at most 5 s) and adds `"system"` (`set`, `held`, `not_set`, `off`) to the JSON answer. Tests: returns after the tick that writes the setting (not before), reports `not_set` for a desktop without a backend, `off` after the wait when nothing carries.
- **Restart advice that cannot help** (a2c696fd, d9f8d213): "Daal could not start" says "Install Daal again." when the reason is the engine library (not found, or it would not load), else keeps "Close Daal and open it again."; a missing unseal helper is `ErrHelperMissing`, "Could not open the file. Install Daal again." (fa «فایل باز نشد. دال را دوباره نصب کنید.»), and ErrBridge keeps its restart line. Desktop only (fix 2, below): Android keeps the restart line for both.
- **First-close hint** (a2c696fd): above (D17).
- **Settings → Proxy → Edit** shows the per-protocol value: kept as it is. WinINet treats a bare `127.0.0.1:P` as the proxy for every protocol it proxies (HTTP, HTTPS and FTP; Chrome and Edge read it the same way), so FTP would go to an HTTP proxy that does not speak it, where today it goes direct; SOCKS stays unset either way. The per-scheme value is §3.1's choice, and restore stays exact. Windows shows any per-protocol value this way. If a person saves that dialog, the setting is theirs: a restore that no longer finds Daal's address leaves it alone, as designed.
- **No log on Windows**: decided, no log file. The window app installs no logger on Windows or Linux (only Android's logcat and `daal run`'s stderr exist), and a log file of a circumvention app on a family PC is a risk. Items 7 and 19 now read Windows' Shell-Core events instead.
- **Persian add button** (a2c696fd): `pub.recipients.adding_elapsed`, «در حال افزودن… (۲ ثانیه)» with Persian digits.
- **`daal address`** (7399928a): the table above. On a headless box the address exists only where the custody has a keyring; without one the command says so and makes nothing, because a file sealed to it could never be opened there (M2.3 step 11).
- Left as they are (design, the owner may decide): the reconnect wish surviving Quit and uninstall; a way change while connected applying from the next connect.
- **Still to run in the offline Win11 VM** (from the clean-install snapshot, with the next build): Defender scan (item 12) of both new installers and the installed `daal-deploy.exe`; uninstall (item 9) and an upgrade from 09815cc with `daal-deploy.exe` in the folder (the folder gone after the uninstall); one networked helper verb through the app's spawn path, offline, whose error must be "no such host" or "no route", never 10106; the `.sbpx` round trip with the installed helper; the journal lock (a `provision` holding `<journal>.lock` reads as running after `daal-desktop.exe` is killed); the installer with a running `daal-deploy.exe` (waits, then `daalRelayBusy`, nothing killed); the cross-built `#[cfg(windows)]` Rust tests and the Go provjournal test binary.

(M6 fix 2 2026-12-18) **Review of the M6 fix.** On `feat/desktop-packaging`; no package rebuilt.
- **"Install Daal again" is desktop only.** On Android an engine load failure is a dlopen failure that can pass (out of memory on a low-RAM phone), and "install again" reads as "uninstall, then install", which deletes the routes and a publisher's operator database for good. `startFailedAdviceKey` and `errorParts` (ErrHelperMissing) take the platform (`isAndroid()` by default); Android keeps "Close Daal and open it again." and ErrBridge's line. Tests: an Android dlopen detail ("Out of memory") keeps the restart line; ErrHelperMissing on Android says ErrBridge's line.
- **Installer step 4b's message.** When only the windowless `daal-deploy.exe` is left, there is no Daal to close: the box now says `daalRelayBusy`, en "Daal is setting up a relay. Try again when it ends." / fa «دال در حال راه‌اندازی رله است. بعد از تمام شدنش دوباره امتحان کنید.» (the CLI's `cli.busy`), in `English.nsh` and `Farsi.nsh`. `verify-windows` requires it in both files and after the `daal-deploy.exe` lookup, with no `$(appRunning)` there.
- **`wait_settled`** answers `not_set` at once when this connect's apply already failed (`gave_up`, cleared by every connect) before the wait began, instead of sitting out the 5 s. Test: the failing tick before the call.
- **The restore entry check.** Linux now compares the autostart file's whole text with what this program writes for the marker (an older AppImage's entry is rewritten). An entry that can never be written (a Windows command of 260 or more UTF-16 units, a Linux path that is not UTF-8 or holds a newline) reads as unknown, not missing. "Written again" is logged only after a write that worked, and a write that failed is tried again every fifth tick (about 10 s). Tests: a stale entry rewritten, an unwritable one not missing, a failing write retried only after the wait.
- **`daal address` without a reachable keyring**: en "Daal cannot reach this computer's keyring here, so it cannot show the address." / fa «دال اینجا به کی‌رینگ این کامپیوتر دسترسی ندارد، پس نمی‌تواند آدرس دال را نشان دهد.» (true when there is none, and over SSH with no session bus).
- **`daal connect --timeout S`** waits S plus the settle wait (5 s), so a route that carries just before S is still answered "Connected". In text mode a "Connected" whose system proxy was not set adds `cli.system_proxy_not_set` on stderr, en "Daal could not change this computer's proxy settings." (the page's own words), exit 0.
- **Journal lock file test**: a real test that the backup lists `<id>.jsonl` alone and the running-setup check does not read `<id>.jsonl.lock` as a journal.
- **Persian tray hint**: «دال هنوز باز است. آیکونش کنار ساعت یا پشت ^ است.»

(M6 build 2026-12-18) **Packages of b8bf53f, and an offline VM smoke.** `build-desktop.sh --linux`, then `--windows` (one at a time, through `heavy.sh`), from a clean tree at b8bf53f: every check of both passed (deb/rpm highest GLIBC 2.34, AppImage 2.35; `daal` links only libc/libm/libgcc; `verify-windows` with the app folder's own `daal-deploy.exe` and `daalRelayBusy` after the lookup). `SHA256SUMS` unsigned (no release key yet). `install-test.sh … ubuntu:22.04`: pass, with the unseal round trip and, new in this run, `daal address` (3 with nothing running; 6 under `daal run` in the container, which has no keyring).

| File | Bytes | sha256 |
|---|---|---|
| `Daal_0.3.0_amd64.deb` | 35151918 | `7964d05cc51b234dd1b59c8d7ffa2bd465de3ac5b6359a9e2ec59230540f6294` |
| `Daal-0.3.0-1.x86_64.rpm` | 35151642 | `5b9be890ea76dc726280586605cf8378d09aeb1f2d000c27693e45c7f974d471` |
| `Daal_0.3.0_amd64.AppImage` | 120919232 | `16f4b6a9506ec78aecd2e4d6a83483e4e13522303cf5afb6388ac1fc2f45c250` |
| `Daal_0.3.0_x64-setup-full.exe` | 322840961 | `0cf4697bcda600a950595537dc9bc81e20d04f78dbb0fb38796dd4df0b6fb286` |
| `Daal_0.3.0_x64-setup.exe` | 25429120 | `5c60aabc43850557c68b9e86f6078fc467ad3cf9bbcb0abdf86968c52fa545d8` |

Win11 VM, offline, from the clean-install snapshot (reverted after): the full installer silently (`/S`, 0); `%LOCALAPPDATA%\Daal\daal-deploy.exe` = the built helper (`c2c59f9c…5d6e`); Daal starts (version line b8bf53f); first-close hint en "Daal is still running. Its icon is by the clock or under ^." and, after Persian in the page and `close_hint_shown` reset in `desktop-shell.json`, fa «دال هنوز باز است. آیکونش کنار ساعت یا پشت ^ است.», right to left; `resources\libdaalcore.dll` moved away → "Daal could not start / Install Daal again.", details name the missing library; Defender (signatures 1.437.1.0 of 2025-09, old: the image is offline) found nothing in the installed folder or the full installer; silent uninstall (0) with Daal running: no `daal-deploy.exe` anywhere under `%LOCALAPPDATA%`, folder, Run, RunOnce, StartupApproved, shortcuts, `.sbp`/`.sbpx` and the Uninstall key gone, `reg query HKCU /f Daal.File /s` 0 matches, `ProxyEnable=0`, `%APPDATA%\daal` kept (as designed). Shots `w6-*`. Not run (no relay, offline): every connected item, and the rest of the M6 fix note's VM list (an upgrade from 09815cc, a networked helper verb's error, the `.sbpx` round trip, the journal lock, the installer against a running `daal-deploy.exe`, the `#[cfg(windows)]` tests); Windows publisher verbs stay unverified.

(M7 build 2026-12-18) **Packages of bc39418 (the branch on main ffb3886a), and an offline VM smoke.** Offline tests first (cargo test of the four desktop crates, 1180 passed; `cargo check` for x86_64-pc-windows-gnu; go test of core and `cmd/daal-deploy`; vitest 2484), then `build-desktop.sh --linux` and `--windows`, one at a time through `heavy.sh`, from a clean tree: every check passed, as in M6. `SHA256SUMS` unsigned; installers not Authenticode-signed. `install-test.sh … ubuntu:22.04`: pass (its container fetches the deb's dependencies with apt, as before). `daal-deploy.exe` is byte-identical to b8bf53f's (`c2c59f9c…5d6e`).

| File | Bytes | sha256 |
|---|---|---|
| `Daal_0.3.0_amd64.deb` | 35150224 | `3413f4895f82059c19f9e37be7d7c821d14488d3263ee52adb7c5141dfa7892f` |
| `Daal-0.3.0-1.x86_64.rpm` | 35149425 | `7e141f11bb269fd0078264e6e0fd29c98baf6f19a29ed2b084cac91748cf9565` |
| `Daal_0.3.0_amd64.AppImage` | 120927424 | `ff889dc70400cc53ff7b2b6b7a7a6946ec27151b9e3a37660f680ee2553ca8fa` |
| `Daal_0.3.0_x64-setup-full.exe` | 322852413 | `0bc1e959c052726fde80dcb8aba68260ee1f9f7cece90caaa955cc0d20a917db` |
| `Daal_0.3.0_x64-setup.exe` | 25442212 | `dac05bea2a89e4122c01d00436dc6952b826bea7809e120c9e2c5ce43615197a` |

Win11 VM, offline (restrict=on), from the clean-install snapshot (reverted after). The M6 smoke again, all pass: full installer `/S` 0 and every installed file equal to the VM app folder's; version line `Daal 0.3.0 (bc39418)`; first-close hint en and fa (right to left); missing `libdaalcore.dll` → «دال راه نیفتاد» / «دال را دوباره نصب کنید.» with the library named; Defender (old offline signatures 1.437.1.0) clean on the folder and both installers; silent uninstall with Daal running leaves no helper, no Run/RunOnce/StartupApproved/shortcut/association/`Software\Daal`/Uninstall traces, `ProxyEnable=0`, `%APPDATA%\daal` kept. New in this run: with the installed `daal-deploy.exe` kept running (`qr-fountain --frames 0`, local only) the silent installer stops (exit 2, 12 s; Daal asked to quit, the helper not killed, no installed file changed), the paged installer shows "Daal is setting up a relay. Try again when it ends." and "Not installed", and the silent uninstaller stops (exit 2, everything kept); the journal lock with `provision --dry-run --journal` (no token, no cloud call): exit 0 when free, exit 5 "another setup is still writing this journal" with nothing written while another process holds `<journal>.lock`, exit 0 once released; the small installer installs the same files, starts, scans clean and uninstalls clean. Windows' own `Control Panel\NotifyIconSettings` entry for the tray icon stays after an uninstall (Explorer's, not the installer's). Shots `w7-*`. Not run: an upgrade from b8bf53f (no copy of its installers kept), a lock held by a second `daal-deploy.exe` (no lasting verb without a hosting company), every connected item, a networked helper verb's error, the `.sbpx` round trip, the `#[cfg(windows)]` tests, `ubuntu:24.04`; Windows publisher verbs stay unverified.

### M6: Store and apt groundwork (metadata only; no accounts, no publishing)

- **`packaging/store/README.md`** records:
  - the frozen identities (D5);
  - the store ID decision (below);
  - the MSIX limits;
  - the Flatpak verdict.
- (critic) The Flatpak/Snap and Store manifests must also carry the CLI decision: Flatpak exposes only the app id as a command unless `command`/extra exports are set, so `daal` on PATH needs a wrapper there; and a store-renamed desktop file id (`@STORE_ID@.desktop`) needs a matching Wayland app_id, and `enableGTKAppId` uses `identifier`, so that build would need `identifier` = store ID via `--config` (its WebView data dir then differs, harmless for a fresh sandboxed install), or a runtime `g_set_prgname(STORE_ID)` before GTK starts; decide when M6 becomes real (D5 note). Record both in `packaging/store/README.md`.
- **Store ID:** `org.daal.desktop` cannot be a Flathub ID (the linter rule `appid-ends-with-lowercase-desktop` is never excepted). Pick one store/AppStream ID now: `org.daal.Daal` if the owner controls `daal.org`, otherwise `io.github.<owner>.Daal`.
  - Placeholder `@STORE_ID@` until the owner decides (§5).
  - The Tauri identifier stays `org.daal.desktop` forever.
- **`packaging/store/linux/@STORE_ID@.metainfo.xml.in`** contains:
  - id, `name` + `name xml:lang="fa"`, summary;
  - `launchable desktop-id`, `project_license`, `content_rating oars-1.1`;
  - `provides` (`binary daal`, both mediatypes);
  - releases generated from `VERSION`;
  - screenshots from the `?harness` pipeline.
  - Check: `appstreamcli validate` runs in `build-desktop.sh --compile-only`, but the file is not installed by the deb (D20).
- **`packaging/store/flatpak/README.md`** gives the precise blockers:
  - gsettings writes go to the sandbox keyfile, not the host dconf;
  - no portal sets the proxy;
  - autostart needs the Background portal;
  - the tray icon dir needs `$XDG_RUNTIME_DIR/app/$ID`;
  - the GNOME runtime lacks libayatana.
  - Verdict: last channel; a "set the proxy by hand" mode would be needed.
- **`packaging/store/snap/snapcraft.yaml.draft`**: the `gsettings`, `desktop` and `unity7` plugs; `autostart:`; an app named `daal`. Restore and autostart entries must use `/snap/bin/daal`. Not built in v1.
- **`packaging/windows/msix/AppxManifest.xml.tmpl`**: Identity Name and Publisher CN placeholders, version `a.b.c.0`, `windows.startupTask`, `uap5:AppExecutionAlias daal.exe`, and `rescap:unvirtualizedResources` with `desktop6:RegistryWriteVirtualization=disabled`. Documented limits:
  - virtualized HKCU writes probably break the WinINet proxy (medium-low confidence; needs an MSIX test);
  - no uninstall code, so the proxy cannot be restored on uninstall;
  - the Store needs a CA-signed EXE or Microsoft signing via MSIX;
  - likely unavailable in Iran.
- **apt:** `packaging/apt/README.md` lays out the plan:
  - reprepro, one suite, one arch;
  - a dedicated RSA-4096 archive key (separate from the D23 key);
  - `InRelease` + `Release.gpg`;
  - a deb822 `daal.sources` with `Signed-By: /usr/share/keyrings/daal-archive-keyring.gpg`;
  - hosting on a separate repo or orphan branch, not `gh-pages` (the landing page owns it).
  - No keyring is shipped in v1, because the key does not exist yet.
- **winget:** noted as a later cheap channel. Unsigned is allowed, and it needs a public URL.
- **Accept:** `appstreamcli validate` and `desktop-file-validate` pass on the templates with a test ID. Nothing new is installed on user PCs.

## 4. Risks and unknowns, resolved early

| Spike | Question | How it is resolved | Before |
|---|---|---|---|
| S1 | Does the Windows Rust code compile (sysproxy/windows.rs has never compiled; Windows-only crates are not cached)? | `--fetch`, then `cargo check --target x86_64-pc-windows-gnu` for core and src-tauri. Fix and record. | M1.3 (pipe code), M4 |
| S2 | Does Tauri 2.10 produce a working NSIS installer from Linux on the **gnu** target (D1)? | A minimal build of the current app → install in the VM → window renders. If it fails, switch to msvc+xwin only after the owner accepts the SDK licence. | M4 |
| S3 | Do the Go DLL and Cronet load from `$INSTDIR\resources`, and do WinINet apply/restore work? | S2's build, then connect through the test relay in the VM. | M4.6 |
| S4 | Tray host detection and the appindicator panic | NameHasOwner on the host with the extension on/off; a container without libayatana → `catch_unwind` holds. | M1.1 |
| S5 | Lazy window creation (D10): does `WebviewWindowBuilder::from_config` after `create:false` work on WebKitGTK and WebView2, and how much RAM does it save? | A host prototype; the VM measurement in M5 item 11. If it is flaky, fall back to `visible:false`. | M1.6 |
| S6 | Where the bundler caches linuxdeploy, nsis_tauri_utils and WebView2, and whether a pre-seeded cache is used offline | One networked run in the container, list `~/.cache/tauri`, rerun with network off. | M3.5, M4.4 |
| S7 | `externalBin` placement (`/usr/bin/daal` in deb/rpm, `usr/bin` in the AppImage); the rpm Requires; that `lexopt`/`signal-hook` are pure Rust | Build a deb/rpm/AppImage with a stub `daal`; `dpkg-deb -c`, `rpm -qpR`, `cargo tree`. | M2.2, M3.3 |
| S8 | Whether a `/usr/bin/daal` name conflict exists in Debian/Ubuntu | `apt-file search /usr/bin/daal` in a container (network). | M3 |
| S9 | Windows tray icon sharpness by DPI; WM_ENDSESSION while hidden; StartupApproved byte meaning | The VM, M5 items 4, 6, 7. | M5 (code is ready with RunOnce as the backstop) |
| S10 | keyring 3 feature names (M1.0) | Read the crate source after the fetch; persistence test. | M1.0 |
| S11 (critic) | Does `tauri-build` fail `cargo check`/`cargo test` when a `resources` map entry or an `externalBin` is missing (D30)? | On the host: put a missing `stage/…` entry in a scratch `tauri.linux.conf.json` and run `cargo check` in `src-tauri`; expect a "resource path … doesn't exist" error. Then confirm `--config packaging/tauri.release.linux.json` is honoured by `tauri build` and invisible to plain cargo. | M3.3 |
| S12 (critic) | Wayland app_id and dash icon (D5 note, M3.5) | `WAYLAND_DEBUG=1 daal-desktop 2>&1 \| grep set_app_id` for the deb build and the AppImage; with no `.desktop` installed, then with one. | M3.4, M3.5 |

(critic) **Spike dependencies.** S2 is not independent: the "minimal build of the current app" needs S1's fixes to compile, and it needs a Windows engine DLL (M4.1) or it `panic!`s at start before a window appears (D28). S2 also needs the M3.1 container (mingw, nsis) and the VM. So: M3.1 → S1 → M4.1 → S2 + S3 (one VM session). If D28 is done first, S2 can run with no DLL and still show a window.

Other risks:
- **Smart App Control** (clean Win11 installs) blocks unsigned binaries with no override (medium-high confidence). It is mostly off on upgraded PCs. If a family PC has it on, the only fix is code signing: an owner decision about a certificate.
- **Antivirus false positives** on a Go proxy DLL. Never UPX; submit to Microsoft if a scan flags it (M5 item 12).
- **Windows 11 hides new tray icons in the overflow.** Covered by the first-close hint and by relaunch via the desktop icon (D7).
- **GNOME Wayland focus on relaunch** may show a "Daal is ready" notification instead of raising the window. Acceptable: the window is still shown in the dash.
- **Windows Roaming state dir** (`%APPDATA%\daal`) roams only on domain PCs. Harmless for family PCs.
- (critic) **Antivirus common in Iran is not Defender only.** Home PCs often run Kaspersky, ESET, Avast (often unlicensed copies) or the Iranian Padvish (Amnpardaz). M5 item 12 tests Defender only; the others need licences or downloads the VM does not have. Ask one family member which antivirus their PC runs and test that one before handing out, or accept the risk. A quarantined DLL then shows the D28 screen, not silence. Uploading builds to a multi-engine scanner (VirusTotal) is **not** recommended: it shares the sample and its hash with every vendor and makes the binary public.
- (critic) **A swapped installer in transit is undetectable by family users.** Installers travel through messaging apps, some of them domestic and state-reachable. `SHA256SUMS.sig` (D23) protects only someone who can verify an Ed25519 signature; an unsigned exe shows no publisher. Options for later, owner decision: Authenticode with a bought certificate (also helps SmartScreen and Smart App Control), or a "check this file" step in the Android app, which already pins release keys. v1 accepts the risk; the tester notes say to take the file only from the owner.
- (critic) **32-bit Windows.** Old low-RAM PCs sometimes run 32-bit Windows 10. This spec builds x64 only, and `cronet-go` ships no `windows_386` library (only `windows_amd64` is in the module cache), so naive would be missing there anyway. Ask the family which Windows they run (Settings → System → About, "System type"); §5.15.
- (critic) **Proxy left set and the install folder gone.** On Windows the restore-at-logon entry is RunOnce → `daal-desktop.exe --restore-proxy` inside `%LOCALAPPDATA%\Daal`. If Daal is killed while connected and that folder is then deleted by a cleaner tool or by hand, nothing restores the setting and every browser fails. Linux already has a fallback (`FALLBACK_SCRIPT`, `core/sysproxy/gnome.rs:264-276`). A Windows equivalent would make the RunOnce command a `cmd /c` that runs the exe if present, else resets `ProxyEnable` (medium-low confidence that WinINet honours the legacy value over `DefaultConnectionSettings` on Win10/11; M5 item 18 measures). Until then the family instruction is: if the internet stops, open Daal once.
- (critic) **The name on the file.** `Daal_<v>_x64-setup.exe`, the exe's version resource (ProductName/CompanyName "Daal") and the Start-menu name show what the PC has, the same concern D20 has for descriptions. v1 keeps "Daal" (the Android app shows it too); a bland installer file name for hand-carried copies is a one-line rename in `build-desktop.sh` if the owner wants it (§5.16).

## 5. What needs the owner

1. **Test relay** for M2.3 and M5: approve renting one Hetzner server. Daal deletes it right after the tests. IR-T1 is not used.
2. **Windows 11 ISO:** download through the browser (Microsoft's evaluation ISO, about 6 GB) and accept its licence. Optionally a Windows 10 ISO for the "no WebView2" case, and an Ubuntu 24.04 desktop ISO for the optional Linux GUI install test.
3. **Network fetches in `--fetch` mode** (one time, then cached):
   - crates.io (the Windows crates);
   - the npm registry if the cache misses;
   - GitHub (linuxdeploy, nsis_tauri_utils, tauri binary-releases);
   - Microsoft (WebView2 bootstrapper and standalone installer);
   - the Node tarball and rustup;
   - `ubuntu:24.04` image pull.
4. **Desktop release key** (D23): run, or approve running, `tools/release/keygen.sh ~/daal-release-keys/desktop`.
5. **Microsoft SDK licence**, only if S2 forces the msvc+xwin fallback (D1).
6. **Defaults to confirm or override:**
   - D12: autostart comes back on after a panic wipe, and turns on for existing installs at their first run of the new version.
   - D13: tray Quit keeps the reconnect wish.
   - D17: the first-close hint, using the existing string.
   - D18: teal is the canonical desktop icon.
   - D20: neutral on-device descriptions and no metainfo in the deb.
   - D21: register `.sbp`/`.sbpx` file associations. Daal then appears in Explorer's "Open with" and the Type column, which is a visibility trade-off against decision 3 in `opened.rs:31-33`.
   - (critic) M1.4: the Linux autostart entry visible in GNOME's "Startup Applications" (no `NoDisplay`), so it can also be turned off there.
7. **Uninstall wipe:** when "delete app data" is ticked on Windows uninstall, should the hook also delete `%APPDATA%\daal` and the Credential Manager entries? Leftover route secrets are evidence. Wiping also destroys a publisher's operator DB, so it would stay opt-in. (review 2 2026-12-17) Until this is decided the box reads "Also clear the app's page data (routes and keys stay)" / «اطلاعات صفحهٔ برنامه هم پاک شود (مسیرها و کلیدها می‌مانند)», so it no longer promises to remove traces it leaves.
8. **Store ID** (M6): does the owner control a domain such as `daal.org`? If not, `io.github.<owner>.Daal`.
9. **New strings** for review:
   - `settings.autostart`;
   - `desktop.running_headless`;
   - the CLI lines (`client-shared/i18n/cli.*.json`);
   - the NSIS `Farsi.nsh` set.
   - (critic) the first-close line (D17: the old `tray.first_close` is an unshipped draft, not an existing string);
   - (critic) "Daal file" in en + fa (D21);
   - (critic) the CLI `--help` lines (M2.2).
   Persian is written on Opus per farsi.md; the owner reviews.
10. **Code signing** later (Smart App Control, Store EXE submission): buying a certificate is a separate decision.
11. (critic) **Which Windows installer to hand out by default** (D3). The small one stops with an error on a PC without WebView2 that cannot reach Microsoft; the full one always works but is about +130 MB. Suggested: the full one to anyone whose PC you have not seen; the small one only for an up-to-date Windows 11.
12. (critic) **Autostart after a panic wipe** (D12 b). Suggested: the wipe removes the login entry and it stays off (a wiped PC should not start Daal at every login); the alternative is the current text (back on at the next start).
13. (critic) **Linux desktop icon** (D22, M3.5). The owner asked for a desktop icon; the spec gives Linux only a menu entry, and the AppImage not even that. Choose: menu only (as written); or also `~/Desktop` (localized folder) for the deb/rpm; and/or AppImage self-integration (menu entry + icon, M3.5 b).
14. (critic) **Reconnect retry cadence** (M1.5): the same policy as Android's VPN service (suggested), or the spec's 0/5/15/30/60 s then every 5 min with no end.
15. (critic) **32-bit Windows** (§4): does any family PC run it? If so, x86 is a separate build and naive would not be available there.
16. (critic) **Installer file name**: keep `Daal_<v>_x64-setup.exe`, or a bland name for copies that travel by messaging app (§4).
