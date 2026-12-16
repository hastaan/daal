# Desktop proxy mode v1

## Status

**Design, 2026-12-16. Not built.** Owner decision of 2026-12-16: the
desktop (Linux now, Windows 10/11 next) ships **proxy mode first**. No
admin rights, no driver, no TUN. The engine runs a local proxy on
loopback and Daal sets the user's system proxy. Full-device (TUN) mode
comes later and will be opt-in.

Phases used below: **P1** = this spec on Linux/amd64. **P2** = Windows
build pipeline and installer. **P3** = tray and file association.
**P4** = the host network-change loop. Code for Windows is written in P1
behind `cfg(windows)` / GOOS build tags. It is kept compile-clean by
review and by `GOOS=windows go vet` for the pure-Go parts only. This
machine has no mingw and no Windows Rust target.

What exists today (read from the tree at c78502a7):

| Fact | Where |
|---|---|
| Desktop engine is `-tags cshared,nofieldtest`, no `singbox`: `engine.Stub` | `./daal` `cmd_build` (~575-641), `.github/workflows/gate.yml` 171-172 |
| Android tags: `cshared,singbox,with_gvisor,with_quic,with_wireguard,with_utls,with_naive_outbound,with_purego` (+`nofieldtest`) | `tools/build-engine-android.sh` ~106-120 |
| `singBox.Start` refuses without a TUN fd | `core/engine/engine_singbox.go:158` |
| The engine's box registers only `tun` and `socks` inbounds | `core/desync/outbound_singbox.go:68` (`BoxContext`) |
| Loopback SOCKS5 refresh inlet, authenticated, ephemeral port | `core/engine/inlet.go` |
| The connection check dials the `active` outbound directly, not through an inbound | `core/engine/proof_singbox.go` (`proveInstance`) |
| D0 honesty guard | `engine.HasRealDataPlane`, `core/abi/dataplane.go`, `abi.go:582`, `connect_auto.go:475`, `route_check.go:356`, `standby.go:198`, UI notice in `ConnectionPage.tsx` / `NetworkPage.tsx` |
| Cronet loader: Android loads by soname, elsewhere cronet-go searches the **executable's** directory, then `LD_LIBRARY_PATH` / `PATH` | `core/engine/cronet_state.go:68`, cronet-go `internal/cronet/loader_{unix,windows}.go` |
| Old sing-box sidecar spawned at launch, finds any `sing-box` on `PATH` | `daal-desktop-core/src/singbox.rs:181`, `commands.rs:363`, `src-tauri/src/lib.rs:5157` |
| Desktop connect = `set_route` + `set_tunnel_refresh` | `commands.rs:186`, `connect_auto` `commands.rs:204`, `lib.rs:675-690` |
| Downloads falls back to `"."` | `src-tauri/src/lib.rs:4610` |
| Prebuilt Cronet at the pinned version | Go module cache: `cronet-go/lib/linux_amd64@v0.0.0-20260912104006-c10c03c318db/libcronet.so` (11.9 MB), `lib/windows_amd64@…/libcronet.dll` (9.5 MB) |

## 1. Desktop engine build

### 1.1 Tags

One place, `tools/build-engine-desktop.sh`, the desktop twin of
`build-engine-android.sh` (same "one tag list" rule):

```
cshared,singbox,with_gvisor,with_quic,with_wireguard,with_utls,
with_naive_outbound,with_purego,daal_proxy[,nofieldtest]
```

- This is Android's set. Nothing Android-only is a tag: the Android
  differences (`androidlog`, the soname branch of the Cronet loader, NDK
  flags, 16 KB pages, packed relocs) are chosen by `GOOS=android` or by
  the Android script's linker flags. They do not apply here.
- `with_gvisor` stays. Proxy mode does not need a netstack, but the
  WireGuard endpoint does, and TUN mode will later.
- `with_purego` stays on desktop too: Windows has only `libcronet.dll`
  (no `.a`), so purego is the one loading path for both OSes, and the
  Linux build matches Android's.
- **New tag `daal_proxy`**: links the `mixed` inbound (§2) and sets
  `engine.HasProxyInbound`. Android does not get it. The Android engine
  stays byte-for-byte the same in behaviour and does not grow.
- `nofieldtest` unless `DAAL_FIELD_TEST=1`, exactly as today.
- Flags: `-trimpath -buildvcs=false -ldflags "-s -w"` (Android's, minus
  the Android linker flags).
- linux/amd64 in P1. windows/amd64 in P2: the same tags; the build needs
  a mingw (or zig) C toolchain for `c-shared`, which is P2 work.

### 1.2 libcronet: staging and loader

**Staging.** The script copies the library out of the module cache at
exactly the version `core/go.mod` resolves:

```
dir=$(cd core && GOFLAGS=-mod=mod GOPROXY=off go list -m -f '{{.Dir}}' \
      github.com/sagernet/cronet-go/lib/linux_amd64)
install -m 0755 "$dir/libcronet.so" "$OUT/libcronet.so"
```

This is what worldbox `run.sh` already does. There is no network; a
missing module is a hard error that names `go mod download`. Android
relinks its own library from the `.a` (16 KB pages, API level). Desktop
does not need that: the module's `.so` is used as shipped, and the Go
module checksum (go.sum) is what pins it.

**Pairing.** Beside it the script writes `libcronet.so.stamp`
(`module=… version=… so_sha256=… source=gomodcache`). It then fails the
build unless `go version -m libdaalcore.so` names the same
`cronet-go/lib/linux_amd64` version as the stamp. Desktop gets a
`--desktop-pair` mode in `tools/cronet/check-libcronet-stamp.sh`. The
module's library has no embedded daal id, so the version plus sha256 is
the proof.

**Loader.** Today the loader looks beside the *executable*. On a Linux
package the executable is `/usr/bin/daal-desktop` and the engine is in
`/usr/lib/<product>/resources/`, so naive would die at connect. Change:

- `cronetLibraryArg(goos, selfDir string) string`. On Android it returns
  the soname, as today. Elsewhere it returns `selfDir/libcronet.{so,dll}`
  if that file exists, else `""` (cronet-go's own search, which is what
  the rig and a raw `go test` binary still use).
- `selfDir` is the directory of the module that contains the engine
  code. It comes from a small cgo helper (`selfdir_cgo.go`, build tag
  `singbox && with_purego && cgo && !android`): `dladdr` on Linux,
  `GetModuleHandleExW(FROM_ADDRESS)` + `GetModuleFileNameW` on Windows.
  In `libdaalcore.so` that is the library's directory. In the rig's
  `wb-client` it is the executable's directory, where `run.sh` already
  stages the library. One rule covers both.
- The AST test in `cronet_state_test.go` that pins the
  `LoadLibrary(cronetLibraryArg(runtime.GOOS))` call shape is updated to
  the new signature. It still forbids any other argument.
- The load result is still recorded (`CronetStatus`), so a missing
  library shows up front, as on Android.

### 1.3 Size

Measured inputs: the Android arm64 engine is 35.4 MB stripped. The
current desktop stub `.so` is 24.5 MB. libcronet is 11.9 MB on Linux
and 9.5 MB on Windows. Expect about **36-40 MB engine + 12 MB Cronet**
unpacked on Linux. The script prints both sizes. P1 records the
measured figures in this section. Budget: 60 MB unpacked. Going over it
is a finding, not a silent change.

### 1.4 How `./daal build` and the dev run pick it up

- `./daal build` calls `tools/build-engine-desktop.sh "$BUILD_DIR"`
  instead of its inline `go build`. It then copies **both**
  `libdaalcore.so` and `libcronet.so` (+ stamp) into
  `src-tauri/resources/`. The Tauri `resources/*` glob ships them side by
  side, which is the `selfDir` rule.
- `./daal package` collects `libcronet.so` too.
- Dev run (`npm run dev`): `locate_engine_lib` gains a
  `cfg(debug_assertions)` fallback to
  `env!("CARGO_MANIFEST_DIR")/resources/`, so the library that
  `./daal build` (or the script alone) staged is found with no
  `DAAL_ENGINE_LIB`. `DAAL_ENGINE_LIB` still wins. Cronet is found
  beside whichever library loaded.
- `.gitignore` gets `resources/libcronet.*`, for the same reasons the
  engine library is not tracked (`src-tauri/resources/README.md`).

### 1.5 The D0 guard stays true

Any build without the data plane still refuses, and so does a desktop
build that has sing-box but no way in for traffic:

- `engine.HasRealDataPlane` keeps its meaning (sing-box is linked).
- New `engine.HasProxyInbound`: true only under `singbox && daal_proxy`.
- New ABI predicate `canCarry()`:
  `dataPlaneLinked && (mobileGOOS || proxyModeOn() || CurrentTunFD() >= 0)`.
  `mobileGOOS` is `android` or `ios`, so **Android behaviour is
  unchanged by construction**. It replaces `dataPlaneLinked` at the
  refusal sites: `SetRoute` and `ConnectAuto` refuse, and the
  precheck/standby skip. A sing-box build with neither
  returns `ErrNoInlet` (`result=no_inlet`). The stub still returns
  `ErrNoDataPlane`.
- `DataPlaneKind()` on a desktop GOOS reports `"singbox"` only when
  `dataPlaneLinked && proxyInboundLinked`; otherwise `"none"`. The UI's
  existing `no_data_plane` notice then fires for the stub and for a
  sing-box build without `daal_proxy`. No UI change is needed for that.
- gate.yml keeps building the stub (`release.so`) and gains a desktop
  job (§6.1) that builds the real engine. Both are checked: the stub
  must report `data_plane: none`, the desktop engine `singbox` with
  `proxy_mode.capable: true`.

## 2. Engine proxy mode

### 2.1 What runs

The same `singBox` driver and the same `BuildSingBoxConfig` output. In
`Start`, when proxy mode is on:

- no TUN-fd check and no `tunInbound()`;
- first inbound is the proxy:
  `{"tag":"daal-proxy-in","type":"mixed","listen":"127.0.0.1","listen_port":P}`
  (sing-box `mixed` = HTTP CONNECT + HTTP absolute-form + SOCKS4/5 on
  one port). `listen` is always `127.0.0.1`. It is not a parameter, so
  no ABI call can bind `0.0.0.0` or a LAN address;
- the proxy inbound is added in `Start` only, where the TUN inbound is
  added today, and **never** by `BuildSingBoxConfig`. Side instances
  (`side_singbox.go`) are built from that config. They already strip
  every inbound, but a proxy entry there would also be a second bind of
  `P` in a race;
- the authenticated refresh inlet (`inlet.go`) stays as it is, separate.
  The proxy port is **never** handed to `set_tunnel_socks`;
- one route rule goes before everything else:
  `{"inbound":["daal-proxy-in"],"ip_cidr":[127.0.0.0/8, ::1/128,
  0.0.0.0/8, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16,
  fc00::/7, fe80::/10],"domain":["localhost"],"domain_suffix":[".localhost"],
  "action":"reject"}`.
  The reason: on Android loopback never enters the TUN. Through a proxy,
  an app that ignores the bypass list would send `127.0.0.1:…` **to the
  relay**, which would reach the relay's own loopback (its management
  daemon) and its LAN. Rejecting is the safe answer. The bypass list
  (§3.3) means browsers never send these anyway;
- `route.final` stays `active`. The PlatformInterface stays as it is
  (static interface monitor, no `auto_detect_interface`). The protect
  callback is unset on desktop, so `UsePlatformAutoDetectInterfaceControl`
  is false.

`desync.BoxContext` registers `mixed` only under `daal_proxy`, through a
tagged file (`desync/inbound_proxy_singbox.go`). A non-`daal_proxy` build
still fails a `mixed` config at parse, loudly. The test that every
minted config parses in the engine context gains the proxy-mode config.

### 2.2 Port

**One stable port per install, drawn at random from 20000-39999 the
first time, kept, and moved only if it is taken.**

- Stable, because the address is shown to people who set it by hand
  (Telegram Desktop, a browser profile, §5) and must not change under
  them. It also stays the same across the engine's own route moves.
- Random per install, not a constant, and never one of the well-known
  proxy ports (1080, 2080, 7890, 8080, 10808, 10809). A page that scans
  localhost then finds no fixed "Daal is here" port.
- The engine does the drawing (crypto/rand) and the bind check. The
  shell stores the result in `<state_dir>/desktop-proxy.json` and passes
  it back each session. If the port is busy at `SetProxyMode` (another
  program, or a Windows excluded port range), the engine draws a new one
  and returns `port_moved:true`. The shell then stores the new port.
- Rejected alternatives: a kernel-ephemeral port per session (breaks
  hand-set apps on every connect), and a fixed product port (a
  fingerprint).

### 2.3 Auth: none on the proxy port

No per-session auth on `daal-proxy-in`. Reasons:

- Neither OS system proxy can carry credentials. GNOME/KDE have no
  SOCKS auth, and Windows WinINet has no stored proxy password. Chrome
  and Edge prompt for HTTP Basic on every start. An authenticated port
  is therefore a port browsers cannot use, which defeats proxy mode.
- What auth protected on Android (any app could use the inlet) is
  weaker here. Any local process on a desktop can already read the
  user's files and settings. The relay-side risk is bounded by the
  reject rule above.

Residual risks, stated:

1. Any local process or other local user (multi-user Linux) can push
   traffic through the relay while Daal is connected.
2. A web page can time `127.0.0.1:P` and learn that something listens
   there.

Mitigations: loopback only; a random per-install port; and the proxy
must not serve **origin-form** requests. sing's HTTP handler answers
`400` when the request URL has no scheme or host, which is what a
DNS-rebinding page can send. A test pins this (§6.1), including the
`Connection: Upgrade` path.

The refresh inlet keeps its own RFC 1929 credential. Nothing changes
there.

### 2.4 DNS

Names are resolved **at the relay**, not on the PC:

- HTTP CONNECT and absolute-form requests carry the hostname. SOCKS5
  carries it when the client sends a domain (socks5h). `mixed` hands the
  destination to the router as a domain, and with no `resolve` action in
  the config sing-box passes it to the `active` outbound unresolved. The
  relay resolves it. The `ip_cidr` reject rule only matches IP
  destinations and does not resolve names. This must be pinned by a test
  (§6.1, §6.2: zero queries at the lab's ISP resolver).
- The system proxy is set for **HTTP/HTTPS only, never SOCKS** (§3).
  With SOCKS in the system settings, some apps use SOCKS4 or resolve
  locally first, which is a local DNS leak.
- The engine's own `dns` block (DNS-over-TCP through `active`) and the
  UDP/53 hijack rule stay. In proxy mode they only answer what reaches
  them through SOCKS5 UDP ASSOCIATE.
- Not covered, stated: an app that resolves a name itself and then asks
  the proxy for an IP leaks that lookup to the local resolver. That is
  the app's choice and outside a proxy's reach. Browsers using the
  system HTTP proxy do not do this.
- UDP: browsers do not use QUIC/HTTP3 through an HTTP proxy, so web
  traffic is TCP. Games and calls that ignore the proxy are not carried
  (that is the TUN mode's job, later).

### 2.5 Selection, racing, standby, proof and moves keep working

None of these look at the inbound:

- **Proof.** `proveInstance` dials `inst.Outbound().Outbound("active")`
  directly, so the connection check is the same in both modes.
- **Auto-selection and racing** (`connect_auto`, `connect_race`) start
  instances through the same `Start`, which reads the proxy mode for
  each one. **Side probes** (`side_singbox.go`) strip every inbound and
  prove through the outbound, so they are unchanged.
- **Route moves and fall-over** call `Start` again. It closes the old
  instance and binds the same `127.0.0.1:P`. While that happens,
  connections are refused (about 1 s, logged by `logSlow`). Browsers
  retry. The system proxy is not touched (§4.3). If another program
  takes the port in that gap, the move fails like any start failure and
  the engine's own fall-over takes it from there.
- **Standby, the update ladder, refresh** are unchanged. Refresh rides
  the refresh inlet.
- **Stall watch** (`stall.go`) is a router tracker, so it sees proxy
  connections as it sees TUN ones.
- **Loop safety.** The engine's own clients use no environment proxy
  (no `ProxyFromEnvironment` or `DefaultTransport` in `core/`). Naive's
  Cronet dials through a Go dialer. Whether Cronet reads the **system**
  proxy itself (WinINet on Windows, gsettings or env on Linux) is
  unproven. If it does, naive would dial its relay through our own
  proxy, a loop. §6.2 tests the env path. The WinINet path is open
  question Q3.

### 2.6 ABI

New export, optional for hosts, in untagged files so **every** build
compiles it (Android, stub, desktop):

```
engine_set_proxy_mode(const char *req_json, void *out, int out_len) -> int
  req:  {"enabled": true, "port": 34567}   // port 0 = draw one
        {"enabled": false}                 // back to TUN mode
  resp: {"capable": true, "enabled": true,
         "listen": "127.0.0.1:34567", "port_moved": false}
  errors (export_errors.go codes):
        result=no_proxy_mode  build lacks daal_proxy (or is the stub)
        result=busy           a route is running; change modes only while disconnected
        result=bad_request    port outside 1024-65535, unknown field
```

- Go: `abi.SetProxyMode(req) (ProxyModeStatus, error)` in
  `abi/proxymode.go`, the export in `abi/proxymode_export.go`
  (`//go:build cshared`), and engine state in `engine/proxymode.go`
  (untagged: `SetProxyInbound(port)`, `ClearProxyInbound()`,
  `CurrentProxyInbound() (port int, on bool)`).
- `proxyInboundLinked = engine.HasProxyInbound`, a var only so tests can
  pin it (like `dataPlaneLinked`).
- Diagnostics gain
  `"proxy_mode": {"capable": bool, "enabled": bool, "listen": "127.0.0.1:P"|""}`.
  The listen address is a loopback port and no secret, so it may appear.
- Android never calls the export. Its Rust host loads it as an
  **optional** symbol (the `engine_connect_auto` pattern, `engine.rs`
  ~539), so an older library is "not capable", never a crash.
- `engine_clear_route` does not turn proxy mode off. The shell does that
  on disconnect, so a later connect cannot inherit a stale mode.

## 3. System proxy

Owned by the **shell**, in a new module `daal-desktop-core/src/sysproxy/`
(`mod.rs`, `gnome.rs`, `kde.rs`, `windows.rs`, `marker.rs`). It is not
owned by sing-box: sing-box's `set_system_proxy` (`common/settings`)
sets GNOME *and* KDE blindly, "disables" by writing `mode none` rather
than restoring, and would flap on every route move because it lives and
dies with the instance. Rejected.

### 3.1 Backends

The backend is chosen once per apply from `XDG_CURRENT_DESKTOP` (Linux)
or the OS:

| Backend | When | Writes (HTTP and HTTPS only; SOCKS left empty) |
|---|---|---|
| `gnome` | GNOME, Unity, Cinnamon, Budgie, MATE, and `gsettings list-keys org.gnome.system.proxy` works | `org.gnome.system.proxy` `mode='manual'`, `ignore-hosts`, `use-same-proxy=false`, `autoconfig-url=''`; `.http host/port`, `.https host/port` |
| `kde` | `XDG_CURRENT_DESKTOP` contains KDE and `kwriteconfig6`/`kwriteconfig5` exists | `kioslaverc [Proxy Settings]`: `ProxyType=1`, `httpProxy`, `httpsProxy`, `NoProxyFor`, `ReversedException=false`; then `dbus-send … org.kde.KIO.Scheduler.reparseSlaveConfiguration`. **Also** the gnome writes if the schema exists, because GTK apps (Firefox) on Plasma read gsettings |
| `windows` | Windows | WinINet per-connection options for the LAN connection (`InternetSetOptionW(INTERNET_OPTION_PER_CONNECTION_OPTION)`): `FLAGS = PROXY_TYPE_DIRECT\|PROXY_TYPE_PROXY` (auto-detect and PAC off while on), `PROXY_SERVER = 127.0.0.1:P`, `PROXY_BYPASS`; then `INTERNET_OPTION_SETTINGS_CHANGED`, `PROXY_SETTINGS_CHANGED`, `REFRESH`. HKCU only, no admin. WinINet writes `ProxyEnable/ProxyServer/ProxyOverride` and `DefaultConnectionSettings` consistently, which direct registry writes do not |
| `none` | XFCE, LXQt, a bare WM, a failed backend | nothing; the UI shows the address to enter by hand (§5) |

Linux backends run the tools with `std::process::Command` through a
`Runner` trait (faked in tests). No new crates are needed. Windows uses
`windows-sys` (already in `Cargo.lock`) with feature
`Win32_Networking_WinInet`, under `cfg(windows)`. Unsafe is confined to
`windows.rs` (`#![allow(unsafe_code)]` there only).

### 3.2 Save, apply, restore

- **Save before change.** Read every key the backend will write. On
  Windows, read with `InternetQueryOptionW` the flags, server, bypass
  and autoconfig URL. Write the values to the marker
  `<state_dir>/sysproxy-saved.json` (tmp + fsync + rename) **before**
  the first write. The marker holds
  `{backend(s), saved values, our_listen, written_at}`.
- **Apply.** Write. Then read back: if the backend does not report our
  address, restore at once and return `not_set` with a code.
- **Never save our own address as "previous".** If the current settings
  already point at `127.0.0.1:<our port>` (a crash left them), take the
  previous values from the existing marker. With no marker, save
  `direct` (GNOME `mode='none'`, KDE `ProxyType=0`, Windows
  `PROXY_TYPE_DIRECT|AUTO_DETECT`).
- **Restore** writes the saved values back, then deletes the marker.
  It is idempotent. If the settings no longer point at our address (the
  person changed them while Daal was on), restore does **not** overwrite
  them. It only deletes the marker.
- Logs: backend, outcome and error class only. Never the saved values:
  a corporate proxy host is the person's data.

### 3.3 Bypass list (decided)

```
localhost, 127.0.0.0/8, ::1, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16,
169.254.0.0/16, fe80::/10, fc00::/7, *.local, *.ir, and <local> on Windows
```

- Loopback and LAN: the router page, printers, NAS and dev servers must
  keep working, and must never reach the relay (§2.1 rejects them too).
- **`*.ir` goes direct.** Many Iranian sites (banks, the Shaparak
  payment pages, government services) refuse foreign addresses, so
  through a relay they fail. A domestic site that sees a foreign relay
  log in with an Iranian account can also flag that relay's address.
  These sites are reachable directly by definition, so direct reveals
  nothing a person without Daal would not already show. This is a
  browser-level choice. The engine still carries `.ir` if an app sends
  it (Android parity). Iranian services on non-`.ir` names (`.com`) are
  not covered; that needs geo data (Q1).
- Windows form: `localhost;127.*;10.*;172.16.*;…;172.31.*;192.168.*;169.254.*;[::1];*.local;*.ir;<local>`.
  GNOME takes CIDR and `*.suffix` in `ignore-hosts`. KDE `NoProxyFor`
  takes `.ir`, `.local` and CIDR.

### 3.4 Restore on disconnect, quit and crash

| Event | What restores |
|---|---|
| Disconnect (button) | `commands::disconnect`: restore **first**, then `clear_route`, so the browser is never pointed at a closed port |
| Engine gives up | the watcher (§4.3) |
| Quit / window closed | `RunEvent::ExitRequested` and `RunEvent::Exit` (desktop) → disconnect path |
| SIGTERM / SIGINT / SIGHUP (Linux logout, `kill`) | a signal thread (`nix` `sigwait` on a blocked set, feature `signal` added to the existing `nix` dependency) → restore, then exit |
| Panic | `std::panic::set_hook` → best-effort restore |
| Hard crash, SIGKILL, power loss | **marker check at next start**: before anything else, `sysproxy::recover()` restores if the marker exists (§3.2 rules) |
| Crash, and the person does not open Daal again | a **restore-at-login entry** written with the marker and removed with it: Linux `~/.config/autostart/daal-proxy-restore.desktop` (`Exec=<exe> --restore-proxy`); Windows `HKCU\…\RunOnce\DaalProxyRestore` (P2). `--restore-proxy` runs `recover()` with no window and exits |

Net effect: the PC is never left pointing at a dead port past the next
login, and normally not past the next second.

## 4. Shell wiring

### 4.1 Connect and connect_auto (`daal-desktop-core/src/commands.rs`)

```
connect(route_id) / connect_auto():
  1. ensure_proxy_mode(): engine_set_proxy_mode({enabled, port: saved})
       missing symbol | no_proxy_mode  → refuse like the stub:
         connect      → Err(result=no_data_plane)
         connect_auto → {"connected":false,"verdict":"no_data_plane"}
       port_moved → save the new port
  2. engine set_route / connect_auto (blocking, unchanged)
  3. on carried: sysproxy::apply(listen) → SysproxyState
       (set | not_set{code} | none)
     set_tunnel_refresh(true)                       (unchanged)
  4. on not carried: no system proxy is touched; proxy mode stays on
     for the next try
disconnect():
  set_tunnel_refresh(false); sysproxy::restore(); clear_route();
  engine_set_proxy_mode({enabled:false})
```

The system proxy is set only once a route **carries**. Before that,
nothing changes on the PC.

### 4.2 Delete the old sidecar (P0)

Delete `singbox.rs`, `AppState.singbox`, `start_sidecar` / `stop_sidecar`
(core, the Tauri commands and their `generate_handler!` entries,
`bridge.ts` `startSidecar` / `stopSidecar`, which no page calls) and
the launch call at `lib.rs:5157`. That also removes the `PATH` lookup
for any `sing-box` and the Windows `fill_random` stub. Update the
`daal-desktop-core` crate doc and `specs/desktop-architecture-v1.md`
(process model: no sidecar; proxy mode in-process). The `tun_helper.rs`
code stays for TUN mode later.

### 4.3 The watcher

A desktop-only thread (2 s tick, no UI dependency) holds
`intent: on|off` and reads the engine's diagnostics
(`route_running`, `auto.state`, the connection check state):

- intent on and carrying → proxy set (re-apply if it was restored);
- intent on and the engine still trying (`auto.state == trying`,
  `looking_for_address`, recheck pending) → **hold** the system proxy.
  This fails closed for a few seconds, which is right: the person asked
  for Daal, so traffic should not fall back to the clear mid-session;
- intent on, nothing running and nothing trying for 2 consecutive ticks
  → restore. The page shows "Not connected" and browsing works directly
  again. If the engine later carries again on its own, the proxy is
  re-applied;
- intent off → restored.

### 4.4 Status and diagnostics

- New command `proxy_status` →
  `{mode:"proxy", capable, listen, system:"set"|"not_set"|"held"|"off", backend:"gnome"|"kde"|"gnome+kde"|"windows"|"none", code?}`.
  `code` is one of `no_backend`, `write_failed`, `readback_mismatch`.
  `tauri.ts` merges it into the connection object
  (`conn.proxy`). On desktop, `dataPlane` is `none` when
  `proxy_mode.capable` is false.
- `export_diagnostics` (desktop) adds `desktop_proxy:
  {backend, system, code, recovered_at_start: bool}` and no saved values.

### 4.5 P0 fixes riding along

- Downloads: `dirs_next::download_dir()` (XDG user dirs on Linux,
  `FOLDERID_Downloads` on Windows; already a dependency). If it is
  `None`, use `home_dir()/Downloads` when it exists, else return an
  error ("no Downloads folder"). Never `"."`, which on Windows is often
  `C:\Windows\System32` or the install directory.
- The sidecar `PATH` lookup is gone with §4.2.

## 5. UI text

Rules: `docs/style/screen-text.md` (one line per state, details behind
"Details") and `docs/style/farsi.md`. New keys go in both copies
(`client-shared/i18n/d2-extra.*.json` and
`client-ui/src/i18n/d2/d2-extra.*.json`), en + fa. Shown on desktop
only, in the existing one-notice slot of `ConnectionPage.tsx` (after
`noDataPlane`) and in the Details fold.

| Key | en | fa |
|---|---|---|
| `conn.proxy.on` (Details fold of the connected state) | Browsers and apps that use the system proxy go through Daal. | مرورگرها و برنامه‌هایی که از پروکسی سیستم استفاده می‌کنند، از دال رد می‌شوند. |
| `conn.proxy.address` (label, Details) | Proxy address | آدرس پروکسی |
| `conn.proxy.not_set` (notice, connected and `system != set`) | Set the proxy by hand: {address} | پروکسی را دستی تنظیم کنید: {address} |
| `conn.proxy.copy` (button) | Copy | کپی |
| `conn.proxy.not_set.more` (fold) | Daal could not change this computer's proxy settings. In your browser or app, set an HTTP proxy to {address}. | دال نتوانست تنظیمات پروکسی این کامپیوتر را عوض کند. در مرورگر یا برنامه، پروکسی HTTP را روی {address} بگذارید. |

- `{address}` is `127.0.0.1:P`, in Latin digits and LTR inside the
  Persian line (`<bdi>`), because it is typed into another app.
- The `none` backend (XFCE and others) shows the same `not_set` line.
  That is true on every path: Daal did not set it.
- Nothing new is shown for a crash recovery at start; it is silent and
  only logged.
- The main state line is unchanged ("Connected" / «وصل است»). Proxy
  mode is a fact for Details, not a second line.

## 6. Proof plan (this Linux laptop)

Everything runs through `tools/heavy.sh`, one job at a time.

### 6.1 Go and Rust tests

`core/engine`, `-tags singbox,…,daal_proxy` (the desktop set minus
`cshared`):

1. The proxy-mode config has `daal-proxy-in` (`mixed`, `127.0.0.1:P`,
   no users) plus the refresh inlet, and no `tun`. The reject rule comes
   first. It parses in `desync.BoxContext`. Without `daal_proxy` the
   same config fails at parse, and `HasProxyInbound` is false.
2. `Start` with **no TUN fd** succeeds against an in-process relay
   (vless-reality, websocket-tls, and naive when Cronet is present;
   patterned on `client_outbound_singbox_test.go`). A fetch through
   HTTP CONNECT and through SOCKS5 with a domain reaches a target whose
   name **only the relay side can resolve**. That proves remote DNS.
3. Origin-form `GET /` and origin-form `Connection: Upgrade` to the
   proxy port get `400`, and a counting outbound sees no dial.
4. `127.0.0.1`, `::1`, `192.168.1.1`, `169.254.169.254` and `localhost`
   through the proxy are rejected, and the relay sees nothing.
5. Two `Start`s in a row (a move) bind the same port. `Stop` frees it.
   The proof still runs (`StateVerifying` then `Connected` through the
   ABI).

`core/abi`:

6. `SetProxyMode`: `no_proxy_mode` when `proxyInboundLinked` is false;
   `busy` while a route runs; port draw and `port_moved` when the port is
   held; `bad_request`.
7. `canCarry`: the desktop GOOS with neither inlet gives `ErrNoInlet`
   and `connect_auto` refuses; the stub still gives `no_data_plane`; a
   test hook forcing `mobileGOOS` shows the Android path unchanged.
   `DataPlaneKind` follows §1.5. The diagnostics `proxy_mode` block is
   present.
8. Cronet: `cronetLibraryArg` table (android soname; desktop path when
   the file exists, `""` when not); the updated AST test.

Build and vet (gate.yml desktop job, and run locally):

- `tools/build-engine-desktop.sh` builds `libdaalcore.so`, stages and
  pair-checks `libcronet.so`, and prints both sizes. `nm -D` export
  count equals the stub's plus `engine_set_proxy_mode`. The field-test
  sentinel is absent.
- `GOOS=windows CGO_ENABLED=0 go vet -tags singbox,with_gvisor,with_quic,with_wireguard,with_utls,with_naive_outbound,with_purego,daal_proxy,nofieldtest ./engine/ ./desync/`
  (pure Go. The cgo self-dir helper and the c-shared ABI are review-only
  until P2.)

Rust (`cargo test -p daal-desktop-core`), with a fake `Runner` and a
temp state dir:

9. GNOME: save → apply → read back → restore round trip, with the exact
   argv; `ignore-hosts` holds the §3.3 list; SOCKS untouched.
10. KDE (+gnome on Plasma): the same, plus the `dbus-send` reparse.
11. The marker is written before the first write (the fake fails the
    first write: the marker is there, and restore brings it back).
12. Crash recovery: marker plus settings still ours → restored; marker
    plus settings changed by the person → left alone, marker deleted; no
    marker → nothing.
13. Never "previous = our own address" (the stale-crash case).
14. Readback mismatch → `not_set{readback_mismatch}`, restored.
15. `none` backend → `not_set{no_backend}`, nothing run.
16. Windows pure logic, compiled on Linux: the bypass string, the flags
    mask, the saved-state serde. The FFI is review-only.
17. Watcher state machine as a pure function: (intent, engine state,
    ticks) → set | hold | restore.
18. The autostart entry is written with the marker and removed with it.
19. `download_dir` fallback never returns `"."`.

### 6.2 worldbox: the real engine in proxy mode

- `labclient --proxy` (P1): no TUN, no uid routing. It calls
  `abi.SetProxyMode` then `connect <family>` or `auto` (the existing
  verbs), and emits `proxy_listen`. The rig's `ENGINE_TAGS` gain
  `daal_proxy` (so the rig engine is the desktop engine, and TUN worlds
  are unaffected). `driver/isolation_test.go` still holds:
  nothing lab-only enters `core/`.
- `wb probe --via-proxy http://127.0.0.1:P | socks5h://127.0.0.1:P`,
  run in the client namespace (loopback is per-netns): the TCP round
  trip, `whoami` (the target must see the **relay's** address), and a
  name that only the lab internet's DNS knows.
- New op **`proxy`**, quick mode, world `proxy`: `--ops proxy clean
  vless-reality websocket-tls naive`. Per family:
  - connected in proxy mode;
  - CONNECT and SOCKS5h probes pass, `whoami` = relay;
  - `ispdns` saw **zero** queries for the probe names (no local DNS
    leak);
  - origin-form gets `400`; a loopback target is rejected;
  - **loop check:** `wb-client` is started with
    `http_proxy`, `https_proxy` and `all_proxy` set to its own
    `127.0.0.1:P`. naive must still connect, and the proxy inbound must
    see no connection from the engine's own dials (Cronet or Go honouring
    env proxy would show up here);
  - disconnect frees the port.
- New op **`proxy-auto`** (in `full`, and in quick if under 60 s): proxy
  mode plus `auto`:
  - *blocked*: `blockEndpoint` on the first-ranked route. Connect: the
    engine moves on, the probe passes through the **same port**;
  - *fall-over*: connected, then the running route's endpoint is
    dropped, the host does nothing, the engine moves, and the probe
    passes again on the same port with no host call;
  - *all-blocked*: `relay_unreachable`, nothing listening at the end.
- `known_test.go` is updated so both ops are reached by a mode.

### 6.3 By hand on this laptop (P1 exit, not automated)

Run `npm run dev` against a staged engine and a rig relay reachable from
the host (or a real relay, with the owner's go-ahead). In a GNOME
session: Connect → `gsettings get org.gnome.system.proxy mode` is
`manual`; Firefox and Chromium load through the relay (check the
address the site sees); a `.ir` name goes direct. Disconnect → the
previous values are back. Then `kill -9` the app → start it → restored;
`kill -9` and log out/in → the autostart entry restored it.

## 7. Out of scope

- **TUN / full-device mode** on desktop (helper, WinTUN, routes) is
  later and opt-in. `tun_helper.rs` stays dormant.
- **P2:** Windows build pipeline (mingw/zig `c-shared`, `libcronet.dll`
  staging, signing) and installer, plus the Windows hand test (WinINet
  apply/restore, RunOnce, firewall prompt on loopback bind, excluded
  port ranges, Cronet and WinINet: Q3).
- **P3:** tray icon, close-to-tray, file association for `.sbp`/`.sbpx`.
- **P4:** the host network-change loop (`engine_network_changed` from
  NetworkManager or Windows NLM). Until then desktop network memory is
  per-session only.
- PAC files, per-app proxying, UDP for apps, an upstream corporate proxy
  in front of the relay, byte counters (`HasByteAccounting` stays
  false), macOS.

## 8. Open questions

1. **`.ir` direct** is decided for the bypass list. Should the engine
   also route `.ir` (and later geo-IP Iran) direct for apps set up by
   hand, unlike Android? Owner call. If yes, stall watch must ignore
   direct connections.
2. **Hold vs. release** while the engine is trying (§4.3 holds). Is a
   few seconds of "nothing loads" acceptable to the family, or should
   the proxy be released at once whenever nothing carries?
3. **Does Cronet read the system proxy?** The env path is tested in
   §6.2. GNOME gsettings is checked by hand in §6.3. WinINet can only be
   checked in P2 on Windows. If it does, naive needs
   `cronet` proxy config forced to direct (an engine param), not a
   bypass entry.
4. **Multi-user Linux PCs:** another local account can use the
   unauthenticated port while Daal is on. Accept, or offer an
   authenticated "advanced" SOCKS port for hand setup only?
5. **Firefox** set to "No proxy" or its own manual proxy ignores us.
   Detect and say so, or leave it to Details?
6. **Port 20000-39999** on Windows can fall in Hyper-V excluded ranges.
   The fallback handles it. Should P2 read
   `netsh int ipv4 show excludedportrange` once and draw outside it?
