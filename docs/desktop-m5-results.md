# Desktop M5 results (0.3.0)

The per-item record that `specs/desktop-packaging-v1.md` §M5 asks for.
One run, 2026-12-17, through one Hetzner test relay (`desk-test`, CX23,
fsn1) rented from the S8+ at 21:56 CET and deleted from the S8+ at about
23:18 CET (server, SSH key, firewall and relay all reported deleted).
IR-T1 was never used or touched. Egress was checked by comparing the
observed address with the relay's; this file records only
"egress = relay IP", never an address.

Result words: **pass**, **fail**, **skip** (not run; the reason is given),
**not run** (not in this run's scope).

## Builds

| Build | File | sha256 |
|---|---|---|
| 70c0e2d (Linux, first run) | `Daal_0.3.0_amd64.deb` | `9afba6cacda2f93779f9593949789176ec700355cb85b708fc00b429a1892274` |
| | `Daal-0.3.0-1.x86_64.rpm` | `7cdecde5db709bd071ac815b6b2b5a6453a24128b31aa9c9f9aebf5f0b551ce5` |
| | `Daal_0.3.0_amd64.AppImage` | `52c0e85c5eaf153f9d8e5580eed9bfa40d749c664a8d7a095b471d3fba76bf8d` |
| 09815cc (Windows, first run) | `Daal_0.3.0_x64-setup-full.exe` | `e09c513202547dfe5c562f2e287aae363fa0f73c18aaed09ce12b258dbe861b8` |
| | `Daal_0.3.0_x64-setup.exe` | `f53040d4a221beb8d77b7bc731c10a212e88ff013d05f1777bc6a863c57c6d5c` |
| 61f53ac (the fix, retest) | `Daal_0.3.0_amd64.deb` | `3ee65f80db0c67d099ba6e624966bc1449445cfe64345f19d15dad9982bbd499` |
| | `Daal-0.3.0-1.x86_64.rpm` | `8a9d6793cda7e2f88c22bb0aeea3a4b39c09e8159762a7a738bc861e3a1d2863` |
| | `Daal_0.3.0_amd64.AppImage` | `e994561ce35ae0b20fe28c64bbd73d23cd6e97753dd0a0fa713dcfc9667237d3` |
| | `Daal_0.3.0_x64-setup-full.exe` | `be273ec1aaf4afef6d153606b6a666288d4caf12d1dc6174e57b1c1089022a57` |
| | `Daal_0.3.0_x64-setup.exe` | `6f7c167ea822cca5f18bdbd93c51f40fa0b9af2d0abad52923d9d51edc476b0e` |
| b8bf53f (M6 fixes; sizes below) | `Daal_0.3.0_amd64.deb` | `7964d05cc51b234dd1b59c8d7ffa2bd465de3ac5b6359a9e2ec59230540f6294` |
| | `Daal-0.3.0-1.x86_64.rpm` | `5b9be890ea76dc726280586605cf8378d09aeb1f2d000c27693e45c7f974d471` |
| | `Daal_0.3.0_amd64.AppImage` | `16f4b6a9506ec78aecd2e4d6a83483e4e13522303cf5afb6388ac1fc2f45c250` |
| | `Daal_0.3.0_x64-setup-full.exe` | `0cf4697bcda600a950595537dc9bc81e20d04f78dbb0fb38796dd4df0b6fb286` |
| | `Daal_0.3.0_x64-setup.exe` | `5c60aabc43850557c68b9e86f6078fc467ad3cf9bbcb0abdf86968c52fa545d8` |
| bc39418 (M6 fixes on main ffb3886a; sizes below) | `Daal_0.3.0_amd64.deb` | `3413f4895f82059c19f9e37be7d7c821d14488d3263ee52adb7c5141dfa7892f` |
| | `Daal-0.3.0-1.x86_64.rpm` | `7e141f11bb269fd0078264e6e0fd29c98baf6f19a29ed2b084cac91748cf9565` |
| | `Daal_0.3.0_amd64.AppImage` | `ff889dc70400cc53ff7b2b6b7a7a6946ec27151b9e3a37660f680ee2553ca8fa` |
| | `Daal_0.3.0_x64-setup-full.exe` | `0bc1e959c052726fde80dcb8aba68260ee1f9f7cece90caaa955cc0d20a917db` |
| | `Daal_0.3.0_x64-setup.exe` | `dac05bea2a89e4122c01d00436dc6952b826bea7809e120c9e2c5ce43615197a` |

`SHA256SUMS` is unsigned in all three: no desktop release key exists yet
(§5 item 4). Build 70c0e2d's `build-desktop.sh --linux` checks passed
(highest GLIBC 2.34 in deb/rpm, 2.35 in the AppImage; `daal` links only
libc/libm/libgcc), and `install-test.sh … ubuntu:22.04` passed on both
70c0e2d and 61f53ac.

Routes: the headless box and the first GUI runs used the relay's File for
everyone (`.sbp`); the per-person `.sbpx` files were made on the S8+ for
each desktop's own Daal address and moved with `adb pull`, never by a
message. The check words on every desktop matched the S8+ sheet.

## Linux

### Headless, clean `ubuntu:22.04` container (build 70c0e2d)

| # | Check | Result | Note |
|---|---|---|---|
| A1 | Install the deb | pass | apt resolved the dependencies; installed files equal the deb's. |
| A2 | `daal run` | pass | status: headless, engine ready, system proxy left alone. |
| A3 | Import with the trust step | pass | `.sbp` (the CLI cannot print a Daal address, and an `.sbpx` needs a keyring: M2.3). `daal import` exit 5 with the words, matched the phone; `daal trust` exit 0, three routes (VLESS Reality, WebSocket TLS, Naive). |
| A4 | `daal connect` | pass | exit 0, "Connected". |
| A5 | `curl -x http://127.0.0.1:P https://example.com` | pass | HTTP 200. |
| A6 | `daal status --json` | pass | carrying, want true, system off. |
| A7 | Egress | pass | egress = relay IP. |
| A8 | No destination in logs (M2.3) | pass | example.com, ipify, icanhazip: 0 hits in the run log and every file under the data dir. |
| A9 | Disconnect, quit | pass | "Not connected", clean stop. |
| A10 | Purge leaves nothing under `/usr` | pass | none of the 47 `dpkg -L` files left; user data stays, as designed. |
| — | `ubuntu:24.04` install test | not run | needs network approval for the image pull. |

### GUI on the host GNOME (deb prefix from `dpkg-deb -x`, nested Xwayland, own `XDG_DATA_HOME`)

| # | Check | Result | Note |
|---|---|---|---|
| B0 | Record the GNOME proxy first | pass | 16 keys of 5 schemas, mode 'none'. |
| B1 | Get the desktop's Daal address | pass | "No file yet? Send my address" → "Copy address"; the existing keyring device key was reused. |
| B2 | S8+: add the person, save the file | pass | «اضافه شد» → «ارسال فایلش» → «ذخیره در گوشی». |
| B3 | Import the per-person `.sbpx` | **fail** on 70c0e2d, **pass** on 61f53ac | ErrBridge: no package shipped `daal-deploy` (see "Fix" below). Retest: words matched → connected → egress = relay IP; proxy back to 'none'. |
| B4 | Import the `.sbp` with the trust step | pass | second launch with the file (the `.desktop` Exec line) → "Is this file from desk-test?" → words matched → "File added". |
| B5 | Connect sets the GNOME proxy | pass | 'manual', http/https on Daal's port; ignore-hosts has LAN ranges, `*.local`, `*.ir`. |
| B6 | Egress through the proxy and the system proxy | pass | curl and libsoup3 with the GIO resolver: egress = relay IP, example.com 200; again on the Naive way. |
| B7 | Tray menu en and fa | skip | the host's AppIndicator extension is off; turning it on is an owner setting. |
| B8 | Close goes to the tray | skip | no tray. The no-tray design (Close quits and restores the proxy) passed. |
| B9 | Second launch raises the window | pass (partly) | one instance, the hand-over reaches the window; no window manager in the nested X, so the raise itself was not seen. |
| B10 | `.sbp` while running → add sheet | pass | via the Exec line and `daal import` (exit 10). Not via a file manager: the MIME type is not registered in the owner's session. |
| B11 | Disconnect restores the proxy | pass | all 16 keys equal the record. |
| B12 | `kill -9` while connected, start again | pass | proxy 'none' within 0.23 s of the start (`recover()`), then the saved wish reconnected. |
| B13 | Quit while connected | pass | all 16 keys equal the record. |
| B14 | Icon in the dash and Alt-Tab (deb on Wayland, AppImage) | skip | needs the owner's real session. |
| B15 | Autostart after logout and login | skip | would log the owner out. The first start wrote the autostart entry (`--hidden`) and `~/Desktop/daal.desktop`. |
| B16 | `--hidden` start makes no webview until Open | skip | with no tray the window is created minimized, by design. |
| B17 | End state | pass | proxy equals the record; files the test made removed; the owner's dev data and keyring untouched. |

## Windows 11 VM (26H2, online, from the clean-install snapshot)

| # | Spec item | Result | Note |
|---|---|---|---|
| 1 | Install with SmartScreen (full installer, Mark-of-the-Web ZoneId=3, double-click) | pass | "Windows protected your PC" → More info ("Unknown publisher") → Run anyway; no UAC prompt; English pages; Run\Daal `--hidden`, desktop shortcut, `.sbp`/`.sbpx` → Daal.File. Persian installer text and the shortcut icons were not checked in this run. |
| 2 | Engine and Cronet load; a Naive route works | pass | `.sbp` by double-click → words matched → connected on VLESS Reality, then on Naive; both DLLs loaded from `resources\`; egress = relay IP. |
| 2 (`.sbpx`) | Person file by double-click | **fail** on 09815cc, **pass** on 61f53ac | same ErrBridge as Linux. Retest: association open → words matched → connected → WinINet set, egress = relay IP (curl and system proxy), `ProxyEnable=0` after; no console window. |
| 3 | WinINet on connect and disconnect; Settings → Proxy; Edge | pass | `ProxyEnable=1`, Daal's port, bypass list, auto-detect off while connected; Edge showed the relay; after Disconnect `ProxyEnable=0`, auto-detect back on, RunOnce entry removed. |
| 4 | Close to the tray; first-close hint once; left-click opens | pass | DPI and dark-taskbar readability not checked. |
| 5 | Desktop icon while hidden; `.sbp` while running | pass | one process; "File added". The HKCU check in regedit was not done. |
| 6 | Reboot while connected / not connected | pass | reconnects hidden with no WebView2 of its own; not connected → tray, `ProxyEnable=0`. The Task Manager switch-off part was not run. Found the RunOnce race below. |
| 7 | Shut down while connected and hidden | pass | WM_ENDSESSION ran `disconnect_for_exit`: the RunOnce pass at logon had nothing to run. Read from Shell-Core events (the app writes no log). |
| 8 | Kill while connected, then logon → RunOnce restores | pass | a restart stood in for logoff (no auto-logon after logoff); Daal's autostart was switched off for this so RunOnce acted alone. |
| 9 | Uninstall while connected | pass | proxy restored; Run, RunOnce, StartupApproved, install folder, shortcut and association gone; `%APPDATA%\daal` stays. Upgrade in place: see the review 2 VM run. |
| 10 | Full installer without WebView2, offline | not run | approximated in the review 2 VM run; a PC that never had WebView2 is still unverified. |
| 11 | RAM, `--hidden` vs open window | pass | about 62 MB private in the tray with no WebView2 process; about 180–190 MB with the window open. |
| 12 | Defender scan | pass | current signatures; no detection in the five PE files or either installer. |
| 13 | Second Windows account and the pipe | not run | |
| 14 | Taskbar pin (AUMID) and icon sharpness | not run | the pin part passed in the review 2 VM run. |
| 15 | Publisher keystore survives a restart | skip | creating a publisher key needs a Hetzner token. The device key in Credential Manager kept the same Daal address over 4 restarts. |
| 16 | Tray icon on light and dark taskbars | not run | |
| 17 | No Windows Firewall prompt | pass | only 127.0.0.1 listeners; no rule made. |
| 18 | Kill while connected, desktop icon → proxy back at once | pass | direct about 0.1 s after the start, then the wish reconnected. The "cleaner deleted the install folder" case was not run. |
| 19 | `--hidden` start never opened, end of session | pass | covered by item 7. |
| 20 | `libdaalcore.dll` missing → "did not start" | pass | red card, details name the missing library, proxy not touched. |

## Fix made during the run

Build 61f53ac ships `daal-deploy` beside `daal-desktop` in every desktop
package. Without it a person's `.sbpx` could not be opened and every
desktop publisher verb failed. See the "(M5 fix 2026-12-17)" note in the
spec. Desktop publisher flows (renting from a PC) were not exercised.

## Found in the run, and what became of it

Fixed on `feat/desktop-packaging` on 2026-12-18 (spec: the "(M6 fix
2026-12-18)" note). No package is rebuilt yet; the Windows parts wait for
the next VM run, listed at the end of that note.

- **RunOnce race at logon (Windows).** Run starts Daal before Explorer's
  RunOnce pass; if Daal reconnects and writes its restore entry first, the
  pass deletes it, and that session had no restore at the next logon after
  a crash. **Fixed** (388d609d): while the setting is Daal's, the watcher
  writes the entry again on its next tick when it is missing.
- **No log on Windows.** The desktop app installs no logger, so items 7 and
  19 could not "read the log". **Decided, no log file** (a log of a
  circumvention app on a family PC is a risk; Linux's window app has none
  either). Items 7 and 19 now read Windows' Shell-Core events, as this run
  did.
- **`daal connect` returned about 0.25 s before the GNOME proxy was set**
  (3 of 3 runs). **Fixed** (388d609d): a waited connect answers once the
  watcher has set the proxy (at most 5 s) and says `"system"`.
- **Wrong advice in two error texts.** ErrBridge and "Daal could not start"
  both said to close and open Daal again; neither is fixed by a restart
  when a file of the install is missing. **Fixed** (a2c696fd, d9f8d213):
  "Install Daal again." when the engine library or the unseal helper is
  missing (`ErrHelperMissing`); other failures keep the restart line.
- **First-close hint** said the icon is by the clock; on a default
  Windows 11 it is in the hidden overflow (^). **Fixed** (a2c696fd): "Its
  icon is by the clock or under ^."
- **Settings → Proxy → Edit** shows Daal's per-protocol value in the
  address box with an empty port. **Kept**: a single `127.0.0.1:P` would
  send FTP to the HTTP proxy too; restore stays exact, and a setting the
  person saves there is theirs.
- **Changing the way while connected** applies only from the next connect;
  the disconnected list marks no chosen way. **Left** (design, the owner's
  call).
- **Reconnect after Quit.** After Quit while connected (or a kill) the next
  manual start reconnects, from the saved wish. Uninstall keeps that wish,
  so a reinstall reconnects at its first start. **Left** (design, the
  owner's call).
- **Headless CLI could not print the Daal address**, so a headless box could
  only use a File for everyone (M2.3). **Fixed** (7399928a): `daal
  address`. Without a keyring the box cannot keep the address's private
  half, so the command says so and makes none.
- **S8+ (Android):** the add-person button showed «در حال افزودن… (2s)»,
  Latin digits and an English "s" in Persian text. **Fixed** (a2c696fd):
  «در حال افزودن… (۲ ثانیه)».

The review of the daal-deploy fix (61f53ac) found more, fixed in the same
pass: the helper's environment lacked `SystemRoot` on Windows (its
networked verbs would most likely fail there; d9f8d213), a release build
fell back to a `daal-deploy` on PATH (d9f8d213), plaintext could stay in
staging after a failed unseal (d9f8d213), the provision journal had no lock
on Windows (9a8fcf6d), the installer did not stop for a running
`daal-deploy.exe` (158fc236), and `verify-windows` could compare the
helper with itself (158fc236). Items 9 and 12 were not repeated with the
helper in the folder; they are on the next VM run's list.

## M6 build b8bf53f (2026-12-18): checks and an offline VM smoke

Sizes: deb 35151918, rpm 35151642, AppImage 120919232,
`setup-full.exe` 322840961, `setup.exe` 25429120 bytes (hashes in the
Builds table). Both builds' checks passed; `install-test.sh … ubuntu:22.04`
passed, now with `daal address` (3 with nothing running, 6 under `daal run`
in a container that has no keyring).

Win11 VM, offline, from the clean-install snapshot, reverted after. No
relay, so no connected item could run.

| Check | Result | Note |
|---|---|---|
| Full installer, silent | pass | `/S` exit 0; the guest's hash equals the built one |
| `daal-deploy.exe` in `%LOCALAPPDATA%\Daal` | pass | the built helper (`c2c59f9c…5d6e`); `daal-desktop.exe` also matches the build |
| Daal starts | pass | version line `0.3.0 (b8bf53f)` |
| First-close hint, English | pass | "Daal is still running. Its icon is by the clock or under ^." (`w6-close-hint-en.png`) |
| First-close hint, Persian | pass | Persian in the page, Daal quit, `close_hint_shown` reset in `%APPDATA%\daal\desktop-shell.json`: «دال هنوز باز است. آیکونش کنار ساعت یا پشت ^ است.», right to left (`w6-close-hint-fa.png`, `-crop`) |
| `resources\libdaalcore.dll` removed | pass | "Daal could not start / Install Daal again."; details name the missing library (`w6-could-not-start.png`, `-details`) |
| Defender (item 12, partial) | pass | nothing found in the installed folder (with `daal-deploy.exe`) or the full installer; signatures 1.437.1.0 of 2025-09 (the offline image's own, old) |
| Uninstall with `daal-deploy.exe` (item 9, not connected) | pass | silent, exit 0, Daal running: no `daal-deploy.exe` left; folder, Run, RunOnce, StartupApproved, shortcuts, `.sbp`/`.sbpx` and the Uninstall key gone; `reg query HKCU /f Daal.File /s` 0 matches; `ProxyEnable=0`; `%APPDATA%\daal` kept |

Not run here: every connected item; an upgrade from 09815cc; a networked
helper verb's error (must not be 10106); the `.sbpx` round trip with the
installed helper; the journal lock; the installer against a running
`daal-deploy.exe`; the `#[cfg(windows)]` Rust tests and the Go provjournal
test binary. Windows publisher verbs stay unverified.

## M7 build bc39418 (2026-12-18): checks and an offline VM smoke

The branch rebased on main ffb3886a (#58 to #60: check-word texts, field
test upload, routestore close). Sizes: deb 35150224, rpm 35149425, AppImage
120927424, `setup-full.exe` 322852413, `setup.exe` 25442212 bytes (hashes
in the Builds table). `SOURCE_COMMIT` is `bc39418` in `linux/`, `windows/`
and the VM app folder; `sha256sum -c SHA256SUMS` OK in all three.

Before the builds, offline: `cargo test` of daal-desktop-core, daal-host,
daal-cli and daal-wizard (1180 passed, 2 ignored); `cargo check --target
x86_64-pc-windows-gnu` of the same four (0 warnings); `go test` of core's
routestore, fieldtest, engine, abi and cmd, and of `cmd/daal-deploy`;
client-ui vitest (2484 tests). All pass. Both builds' checks passed (deb/rpm
highest GLIBC 2.34, AppImage 2.35; `daal` links only libc/libm/libgcc; 76
`engine_*` exports in the .so and the .dll; tools pinned). `SHA256SUMS`
unsigned, installers not Authenticode-signed (no keys yet).
`install-test.sh … ubuntu:22.04`: pass (46 ok lines). Its container fetches
the deb's dependencies with `apt-get`, as before; `ubuntu:24.04` not run
(image not on the machine).

Win11 VM (26H2), offline (`run-vm.sh`, restrict=on; the guest could not
resolve example.com), from the clean-install snapshot, reverted after.

| Check | Result | Note |
|---|---|---|
| Full installer, silent | pass | `/S` exit 0; the guest's hash equals the built one |
| Installed files | pass | all six (`daal-deploy.exe` `c2c59f9c…5d6e`, `daal-desktop.exe`, both DLLs in `resources\`, the stamp, `WebView2Loader.dll`) equal the VM app folder's |
| Daal starts | pass | version line `Daal 0.3.0 (bc39418)` (`w7-04-connection.png`) |
| First-close hint, English | pass | "Daal is still running. Its icon is by the clock or under ^." (`w7-03-close-hint-en.png`) |
| First-close hint, Persian | pass | Persian in Settings, Daal quit, `close_hint_shown` reset: «دال هنوز باز است. آیکونش کنار ساعت یا پشت ^ است.», right to left (`w7-07-close-hint-fa.png`, `-crop`) |
| `resources\libdaalcore.dll` removed | pass | «دال راه نیفتاد» / «دال را دوباره نصب کنید.»; details name the missing library (`w7-08`, `w7-09`) |
| Defender (item 12, partial) | pass | nothing found in the installed folder or either installer; signatures 1.437.1.0 of 2025-09-17 (the offline image's own, old) |
| Installer while `daal-deploy.exe` runs, silent (new) | pass | helper kept busy with `qr-fountain --frames 0` (local, no network). `/S` exit 2 after 12 s; Daal was asked to quit and did; the helper was not killed; no file in the install folder changed; `ProxyEnable=0` |
| Same, with pages (new) | pass | Reinstall → "Daal is setting up a relay. Try again when it ends." → "Not installed / Setup stopped before it finished." (`w7-15`, `w7-16`); folder unchanged |
| Uninstaller while `daal-deploy.exe` runs (new) | pass | `uninstall.exe /S _?=…` exit 2; helper, exe, Run value, prefs file and Uninstall key all kept |
| Journal lock (new) | pass | installed `daal-deploy.exe provision --dry-run --journal J` (no token: no cloud call): free → exit 0, one line, `J.lock` made; another process holding an exclusive lock on `J.lock` → exit 5, "another setup is still writing this journal", nothing written; released → exit 0 |
| Uninstall with Daal running (item 9, not connected) | pass | silent, exit 0: no `daal-deploy.exe` under `%LOCALAPPDATA%`, folder, Run, RunOnce, StartupApproved, shortcuts, `.sbp`/`.sbpx`, `Applications\daal-desktop.exe`, `HKCU\Software\Daal` and the Uninstall key gone; `reg query HKCU /f Daal.File /s` 0 matches; `ProxyEnable=0`; `%APPDATA%\daal` kept, its `desktop-shell.json` removed (as designed) |
| Small installer (new in a smoke) | pass | silent, exit 0, the same seven files as the full one (WebView2 already on the image, so nothing fetched); starts; Defender clean; uninstall leaves the same nothing as above |

One trace that is Windows' own: `HKCU\Control Panel\NotifyIconSettings\<n>`
keeps `ExecutablePath` = the old `daal-desktop.exe` path after either
uninstall. Explorer writes it for every tray icon; Daal's installer does not.

Not run here, and why: an upgrade from b8bf53f (its installers were
replaced by this build and no copy was kept); a journal lock held by a second
`daal-deploy.exe` (a dry run ends at once and every lasting run needs a
hosting company; another process holding the same lock stood in); every
connected item and a networked helper verb's error (offline, no relay); the
`.sbpx` round trip (needs a relay's file); the `#[cfg(windows)]` Rust tests
and the Go provjournal test binary on Windows; `ubuntu:24.04`. Windows
publisher verbs stay unverified.

## M8 build bc39418 through a relay (2026-12-28): the v0.3.0 draft files

The files of the v0.3.0 draft release (hashes in the Builds table, bc39418;
`sha256sum -c SHA256SUMS` OK before the run) connected through one new
Hetzner test relay (CPX02, fsn1), rented from the S8+ at 14:31 CET and
deleted from it at about 14:47. The account's servers, addresses, firewalls
and keys were the same list before and after. IR-T1 was never used or touched.
"egress = relay" is a comparison; no address is recorded here.

### Linux

Ubuntu 26.04, GNOME 50 on Wayland: a private headless session with its own
bus, settings and keyring, AppIndicator on. The deb was unpacked with
`dpkg-deb -x` there; the clean `ubuntu:22.04` container installed it with apt.

| Check | Result | Note |
|---|---|---|
| Person's `.sbpx` (deb) | pass | `daal import` hands it to the window (exit 10); words matched the S8+; "File added" |
| Connect, each of the three ways | pass | VLESS Reality (automatic), then WebSocket TLS and Naive by `daal connect r2` / `r3`: egress = relay, example.com 200, GIO's system resolver answers Daal's proxy |
| Tray (B7, B8, not seen before) | pass | English only. Close hides the window, first time with the hint; the menu says Connected / Not connected; Open and Disconnect work; Daal stays connected with no window |
| Dock icon on Wayland (B14, deb) | pass | Daal's icon, matched to `Daal.desktop`. Alt-Tab not looked at |
| `kill -9` while connected | pass | `daal restore-proxy` put all keys back exactly; `--hidden` start: no window, reconnected, egress = relay |
| Disconnect and Quit | pass | the GNOME proxy keys equal the record made before |
| AppImage | pass | run with `--appimage-extract-and-run`; reconnected from the saved wish, egress = relay, proxy set and put back. It needs an X display (its GTK hook asks for X11): with only `WAYLAND_DISPLAY` set it stops at "Failed to initialize GTK" |
| Headless, `ubuntu:22.04` (deb, `daal run`) | pass | `.sbp`, words matched, trust, connect, egress = relay, no destination in the log or data folder, disconnect, purge leaves no file |

### Windows 11 VM (26H2, online, from the clean-install snapshot, reverted after)

| Check | Result | Note |
|---|---|---|
| Full installer, silent | pass | hash checked in the guest, exit 0 |
| Person's `.sbpx` by its association | pass | words matched, "File added" |
| Connect | pass | VLESS Reality; WinINet set; egress = relay by the proxy and by the system proxy; example.com 200 |
| Kill while connected, `--hidden` start | pass | reconnected, this time on Naive; egress = relay |
| Disconnect, quit, uninstall | pass | `ProxyEnable=0`, no Daal entry in RunOnce, no process, install folder gone |

Not run: the rpm (built from the same binaries), the small Windows installer
online, SmartScreen, Windows 10, `ubuntu:24.04`, the Persian tray, a login
with autostart.
