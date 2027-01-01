# Desktop proxy mode v1

## Status

**Built 2026-12-16 on feat/desktop-proxy (engine, shell, UI, rig worlds); the by-hand GNOME check (§6.3) passed the same day, with one gap noted there.** Owner decision of 2026-12-16: the
desktop (Linux now, Windows 10/11 next) ships **proxy mode first**. No
admin rights, no driver, no TUN. The engine runs a local proxy on
loopback and Daal sets the user's system proxy. Full-device (TUN) mode
comes later and will be opt-in.

**Shell and UI half built 2026-12-16** (branch `feat/desktop-proxy`), with
these differences from the text below:

- WinINet is declared in `sysproxy/windows.rs` itself (four calls, two
  structures from `wininet.h`), not taken from `windows-sys`: the crate's
  source is not on this machine, so its signatures could not be checked,
  and a declaration written here does not move with a crate version.
- The process lock is `std::fs::File::try_lock` (Rust 1.89, the CI
  toolchain): flock on Linux, `LockFileEx` on Windows, no unsafe.
- The page shows the `not_set` notice for `system == "not_set"` only.
  `off` while connected lasts until the watcher's first tick (it is
  poked when the connect returns), and would flash the notice.
- A second Daal that cannot take `sysproxy.lock` reports
  `not_set` / `no_backend`.
- Desktop `disconnect` runs on the blocking pool (the restore runs
  gsettings), Android's stays as it was. So does the tray's Disconnect.
- The Windows RunOnce restore-at-logon value (§3.4) is written in P1,
  behind `cfg(windows)`: Windows sends the app no exit on shutdown,
  restart or logoff, the most common way a family PC ends a session.
  Untested until P2, like the rest of the Windows code.
- A leftover marker (an apply whose undo failed, a recover at start
  that failed) is restored by a disconnect, quit or panic at once, and
  by the watcher on every fifth idle tick; the state stays `not_set`
  until it is.
- A panic restores but keeps the intent: a panic off the main thread
  does not end the process, and the watcher sets the proxy again on its
  next carrying tick instead of leaving every browser direct.

**Engine half built 2026-12-16**, with these differences:

- The `daal_proxy` tag is back (§1.1): registering `mixed` grew the
  Android arm64 engine by 218 KB, over the 150 KB limit. So `capable`
  also needs the tag (§1.5), and the rig's `ENGINE_TAGS` gain it (§6.2).
- Rule 1 (§2.1) also rejects `::`, `100.64.0.0/10`, multicast,
  broadcast, and `localhost.` / `*.localhost.` (sing keeps a trailing
  dot; systemd-resolved answers it with loopback).
- `engine_shutdown` turns proxy mode off, so an Init after a panic wipe
  starts with it off.
- `DAAL_SINGBOX_LOG=1` is read only outside a release build
  (`nofieldtest`).
- The Windows files of the patched modernc libc copy are back, so
  `GOOS=windows go vet` of `core/engine` and `core/desync` runs, in the
  gate's desktop step too.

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
| `commands::disconnect` is shared with Android: the page calls `disconnect` after `vpn_stop` | `client-ui/src/lib/bridge.ts` `disconnect()`, `commands.rs:225` |
| sing-box logs `open connection to <destination>` at **error**; the engine's level is `warn`, output is the process's stderr | sing-box `route/conn.go:116`, `core/engine/config.go:120` |
| The relay forwards to **any** destination: one `direct` outbound, no route rules (loopback, its LAN, `169.254.169.254` metadata included) | `publisher/deploy/relayconf/relayconf.go:240`, `cmd/daal-relay-mgmt/singbox_users.go:978` |
| sing's HTTP handler: origin-form non-Upgrade → `400`; origin-form **with `Connection: Upgrade` is not refused**, it is routed with an empty host | `sing@v0.8.10/protocol/http/handshake.go:105-162` |
| Standby treats "host holds a TUN, nothing running" as "the person wants a connection" | `core/abi/standby.go:238` |
| No single-instance guard on desktop | `src-tauri/src/lib.rs` (no single-instance plugin) |

## 1. Desktop engine build

### 1.1 Tags

One place, `tools/build-engine-desktop.sh`, the desktop twin of
`build-engine-android.sh` (same "one tag list" rule):

```
cshared,singbox,daal_proxy,with_gvisor,with_quic,with_wireguard,with_utls,
with_naive_outbound,with_purego[,nofieldtest]
```

- This is Android's set plus `daal_proxy`. Nothing Android-only is a tag: the
  Android differences (`androidlog`, the soname branch of the Cronet
  loader, NDK flags, 16 KB pages, packed relocs) are chosen by
  `GOOS=android` or by the Android script's linker flags. They do not
  apply here.
- `with_gvisor` stays. Proxy mode does not need a netstack, but the
  WireGuard endpoint does, and TUN mode will later.
- `with_purego` stays on desktop too: Windows has only `libcronet.dll`
  (no `.a`), so purego is the one loading path for both OSes, and the
  Linux build matches Android's.
- **`daal_proxy`: the one new tag.** The review of 2026-12-16 first
  dropped it, on the rule that the `mixed` inbound would stay in every
  `singbox` build unless it grew the arm64 engine by more than 150 KB.
  P1 measured it (stripped, packed relocs): 35,398,704 bytes without,
  35,622,320 with, **+218 KB**. So the tag is back:
  `desync.BoxContext` registers `mixed` only under `daal_proxy`
  (`core/desync/proxy_inbound_on.go`), Android does not carry it,
  `tools/build-engine-desktop.sh` and the rig's `ENGINE_TAGS` set it.
  The cost is the third build state, "sing-box but no proxy inbound",
  which §1.5 describes.
- `nofieldtest` unless `DAAL_FIELD_TEST=1`, exactly as today.
- Flags: `-trimpath -buildvcs=false -ldflags "-s -w"` (Android's, minus
  the Android linker flags).
- linux/amd64 in P1. windows/amd64 in P2: the same tags; the build needs
  a mingw (or zig) C toolchain for `c-shared`, which is P2 work.

### 1.2 libcronet: staging and loader

**Staging.** The script copies the library out of the module cache at
exactly the version `core/go.mod` resolves:

```
dir=$(cd core && GOFLAGS=-mod=readonly GOPROXY=off go list -m -f '{{.Dir}}' \
      github.com/sagernet/cronet-go/lib/linux_amd64)
install -m 0755 "$dir/libcronet.so" "$OUT/libcronet.so"
```

This is what worldbox `run.sh` already does, except for `-mod=readonly`:
the rig's `-mod=mod` may rewrite the module's `go.mod`/`go.sum`, and a
build script must never edit `core/go.mod`. There is no network; a
missing module is a hard error that names `go mod download`. (The
pairing check below works because sing-box's naive outbound imports
`cronet-go/all`, which imports `cronet-go/lib/linux_amd64` on
linux/amd64, so the module is in the engine's build info.) Android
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
  stages the library. One rule covers both. A `!cgo` build gets
  `selfDir == ""` from a twin file, so the argument is `""` (cronet-go's
  own search), as today.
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

- `engine.HasRealDataPlane` keeps its meaning (sing-box is linked), and
  `DataPlaneKind()` is unchanged. Since the proxy inbound has its own
  tag (§1.1), `proxy_mode.capable` is
  `dataPlaneLinked && proxyInboundLinked && !inletOptional`
  (`engine.HasProxyInbound`). On a desktop the UI's `no_data_plane`
  notice fires for the stub AND for a sing-box engine whose
  `proxy_mode.capable` is false (`client-ui/src/lib/proxyMode.ts`
  `dataPlaneOf`), as the shell refuses that connect like the stub's.
  The strings stay: no shipped desktop build reaches this path
  (`tools/build-engine-desktop.sh` always sets `daal_proxy`), and the
  title is true on every path.
- New ABI predicate `canCarry()`:
  `dataPlaneLinked && (inletOptional || proxyModeOn() || CurrentTunFD() >= 0)`.
  `inletOptional` is a var initialised to `GOOS == android || ios`, so
  **Android behaviour is unchanged by construction**. It replaces
  `dataPlaneLinked` at the refusal sites: `SetRoute` refuses with
  `ErrNoInlet` (`result=no_inlet`), `ConnectAuto` answers verdict
  `no_inlet` (the page shows its generic "could not connect"; the shell
  never reaches it, §4.1), and the precheck/standby skip. The stub still
  returns `ErrNoDataPlane` first.
- **Existing tests.** The ABI tests drive `engine.Stub` on linux with no
  TUN fd. `dataplane_testhook_test.go` already pins `dataPlaneLinked =
  true` for the test binary; it now also pins `inletOptional = true`,
  or every SetRoute/ConnectAuto test turns into `no_inlet`. Only the
  `canCarry` tests (§6.1 #7) flip it off.
- **Standby.** `standby.go:238` (`CurrentTunFD() >= 0`: the host holds
  its TUN with nothing behind it, so a new standby code starts a pass)
  becomes `CurrentTunFD() >= 0 || proxyModeOn()`. Proxy mode is on from
  the shell's connect to its disconnect, which is the desktop's "the
  person wants a connection". Without this a standby code that arrives
  after the route was lost does nothing on desktop.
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
- two route rules go before everything else, both `"action":"reject"`
  and both limited to `"inbound":["daal-proxy-in"]`:
  1. private and loopback **literals**:
     `"ip_cidr":[127.0.0.0/8, ::1/128, 0.0.0.0/8, ::/128, 10.0.0.0/8,
     172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10, 169.254.0.0/16,
     fc00::/7, fe80::/10, 224.0.0.0/4, 255.255.255.255/32, ff00::/8,
     ::ffff:0:0/96]`, `"domain":["localhost","localhost."]`,
     `"domain_suffix":[".localhost",".localhost."]`. `::ffff:0:0/96` is
     there because an IPv4-mapped literal (`[::ffff:127.0.0.1]`) does not
     match the IPv4 prefixes, and only the HTTP path is known to unmap
     it. `::` is the IPv6 twin of `0.0.0.0/8` (Linux connects it to
     loopback). CGNAT, multicast and broadcast keep SOCKS5 UDP ASSOCIATE
     off the relay's LAN. The absolute names are there because sing
     keeps a trailing dot and sing-box matches the name as given, while
     systemd-resolved on a relay answers `localhost.` with loopback;
  2. **an empty host**:
     `{"type":"logical","mode":"and","rules":[{"inbound":["daal-proxy-in"]},
     {"domain_regex":["."],"ip_cidr":["0.0.0.0/0","::/0"],"invert":true}],
     "action":"reject"}`. The `invert` must sit on the inner rule only: on
     a default rule it would invert the `inbound` match too. sing's
     HTTP handler answers `400` to an origin-form request but routes an
     origin-form `Connection: Upgrade` request with an empty host (table
     above), which would reach the relay as a junk dial. This rule ends
     it at the PC.

  The reason for rule 1: on Android loopback never enters the TUN.
  Through a proxy, an app that ignores the bypass list would send
  `127.0.0.1:…` **to the relay**, which would reach the relay's own
  loopback and its LAN. **What it does not cover, stated:** names are
  resolved at the relay (§2.4), so a name that resolves to
  `127.0.0.1` or `169.254.169.254` *at the relay* (any rebinding domain)
  passes this rule. Only the relay can refuse that (§2.7). The bypass
  list (§3.3) means browsers never send private literals anyway;
- `route.final` stays `active`. The PlatformInterface stays as it is
  (static interface monitor, no `auto_detect_interface`). The protect
  callback is unset on desktop, so `UsePlatformAutoDetectInterfaceControl`
  is false;
- **sing-box's own log is off on desktop:** off `android`/`ios`, `Start`
  sets `"log":{"disabled":true}`. sing-box writes
  `open connection to <destination>` at error level, which passes the
  engine's `warn`, and its output is the process's stderr. On Android
  that goes nowhere. On a Linux desktop, an app started from the menu has
  its stderr in the systemd journal, on disk, so every site that failed
  to load would be written there. The engine's own `LogError` lines (an
  error class, never a value) are unchanged. `DAAL_SINGBOX_LOG=1` turns
  it back on in a development or field-test build only; a release build
  (`nofieldtest`) never reads it.

`desync.BoxContext` registers `mixed` in every `daal_proxy` build (the
`inbound.Registry` gains `mixed.RegisterInbound`, §1.1), and its doc
comment says three inbounds. The test that every minted config parses in the
engine context gains the proxy-mode config.

### 2.2 Port

**One stable port per install, drawn at random from 20000-32767 the
first time, kept, and moved only if it is taken.** (The upper bound is
below Linux's ephemeral range, 32768-60999, so an outgoing connection
never holds it, and well below Windows' dynamic range, 49152-65535.)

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

- Neither OS system proxy can carry credentials. GNOME and KDE have no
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
must not serve **origin-form** requests, which is all a DNS-rebinding
page can send. sing's HTTP handler answers `400` when the request URL
has no scheme or host, **except** on the `Connection: Upgrade` path,
which it routes with an empty host: the second reject rule (§2.1)
covers that. A test pins both (§6.1 #3).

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
- **Auto-selection and racing** (`connect_auto`, `connect_race`): a
  race proves its candidates in **side instances** (`side_singbox.go`),
  which strip every inbound, and then starts the winner through the same
  `Start` as every connect. Only one instance ever holds the proxy
  inbound, so the port is never bound twice.
- **Route moves and fall-over** call `Start` again. It closes the old
  instance and binds the same `127.0.0.1:P`. While that happens,
  connections are refused (about 1 s, logged by `logSlow`). Browsers
  retry. The system proxy is not touched (§4.3). If another program
  takes the port in that gap, the move fails like any start failure and
  the engine's own fall-over takes it from there. (Go sets
  `SO_REUSEADDR` on Linux listeners, so the rebind is immediate. On
  Windows Go does not; whether connections in TIME_WAIT on `P` delay the
  rebind is a P2 check.)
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
        result=no_proxy_mode  the stub, or GOOS android/ios
        result=busy           a route is running AND the request changes
                              the mode or the port
        result=bad_request    port outside 1024-65535, unknown field
```

- **Idempotent.** A request equal to the current state (enabled, same
  port) succeeds even while a route runs, and changes nothing. The shell
  calls it before every connect, and a connect while connected is a
  route switch (`SetRoute` handles it). Without this rule a switch from
  the route list would fail `busy`.
- Go: `abi.SetProxyMode(req) (ProxyModeStatus, error)` in
  `abi/proxymode.go`, the export in `abi/proxymode_export.go`
  (`//go:build cshared`), and engine state in `engine/proxymode.go`
  (untagged: `SetProxyInbound(port)`, `ClearProxyInbound()`,
  `CurrentProxyInbound() (port int, on bool)`).
- `capable` is `dataPlaneLinked && !inletOptional`: a real engine on a
  desktop GOOS.
- Diagnostics gain
  `"proxy_mode": {"capable": bool, "enabled": bool, "listen": "127.0.0.1:P"|""}`.
  The listen address is a loopback port and no secret, so it may appear.
- Android never calls the export. Its Rust host loads it as an
  **optional** symbol (the `engine_connect_auto` pattern, `engine.rs`
  ~539), so an older library is "not capable", never a crash.
- `engine_clear_route` does not turn proxy mode off. The shell does that
  on disconnect, so a later connect cannot inherit a stale mode.

### 2.7 The relay must refuse its own private ranges (separate work item)

Found in this review, and **not new with proxy mode**: the relay's
sing-box has one `direct` outbound and no route rules (status table).
Any client holding a route can make the relay connect to its own
loopback, its private network, and `169.254.169.254`, the cloud
metadata service, which serves the cloud-init user-data (it carries the
relay's health token, `cloudinit/template.go`). Android already allows
this: its VpnService routes `0.0.0.0/0` (`DaalVpnService.kt:632`), so a
page that rebinds a name to `169.254.169.254` sends that connection to
the relay today. Proxy mode keeps the same exposure and moves the name
lookup to the relay, so no client-side rule can close it (§2.1).

Decision: the fix belongs on the relay. Before the route rules, add a
`resolve` action, then a reject of `ip_is_private` and `169.254.0.0/16`
(or the same as an nftables rule on the sing-box user). It goes in
`relayconf.go` and `daal-relay-mgmt`'s scaffold and reaches existing
relays through the mgmt config rewrite. It has its own spec and rig
test (the `whoami`-style probe against the rig relay's loopback).
It is not a P1 blocker, because Android has the same exposure today. It
should land before the desktop build goes to the family.

## 3. System proxy

Owned by the **shell**, in a new module `daal-desktop-core/src/sysproxy/`
(`mod.rs`, `gnome.rs`, `windows.rs`, `marker.rs`), compiled and called
only under `#[cfg(desktop)]`. Android's shell does not contain it. It is not
owned by sing-box: sing-box's `set_system_proxy` (`common/settings`)
sets GNOME *and* KDE blindly, "disables" by writing `mode none` rather
than restoring, and would flap on every route move because it lives and
dies with the instance. Rejected.

### 3.1 Backends

The backend is chosen once per apply from `XDG_CURRENT_DESKTOP` (Linux)
or the OS:

| Backend | When | Writes (HTTP and HTTPS only) |
|---|---|---|
| `gnome` | GNOME, Unity, Cinnamon, Budgie, MATE, and `gsettings list-keys org.gnome.system.proxy` works | `org.gnome.system.proxy` `mode='manual'`, `ignore-hosts`, `use-same-proxy=false`, `autoconfig-url=''`; `.http host/port`, `.https host/port`; **`.socks` and `.ftp` host set to `''` while on** (saved and restored like the rest), because a SOCKS host left over from another tool (another VPN's `127.0.0.1:10808`) would otherwise be used by apps that prefer SOCKS, past Daal |
| `windows` | Windows | WinINet per-connection options for the LAN connection (`InternetSetOptionW(INTERNET_OPTION_PER_CONNECTION_OPTION)`): `FLAGS = PROXY_TYPE_DIRECT\|PROXY_TYPE_PROXY` (auto-detect and PAC off while on), `PROXY_SERVER = http=127.0.0.1:P;https=127.0.0.1:P` (per scheme: a bare `host:port` means "all protocols"), `PROXY_BYPASS`; then `INTERNET_OPTION_SETTINGS_CHANGED`, `PROXY_SETTINGS_CHANGED`, `REFRESH`. HKCU only, no admin. WinINet writes `ProxyEnable/ProxyServer/ProxyOverride` and `DefaultConnectionSettings` consistently, which direct registry writes do not. A PC that dials PPPoE itself has a RAS entry with its own settings; P2 checks whether those entries need the same write |
| `none` | KDE Plasma, XFCE, LXQt, a bare WM, a failed backend | nothing; the UI shows the address to enter by hand (§5) |

**KDE is cut from P1** (review 2026-12-16). The family's PCs are
Windows; the Linux PC in hand runs GNOME. A KDE backend writes a second
config format (`kioslaverc`), needs a D-Bus reparse and a combined
"gnome+kde" state, and none of it can be tested here. On Plasma, P1
shows the address to set by hand. KDE comes back when a family PC
runs it.

Every `gsettings` call runs with `GSETTINGS_BACKEND=dconf`. Without a
reachable dconf (no session bus, as at logout) `gsettings` otherwise
falls back to an in-memory backend: it "succeeds" and writes nothing.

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
  `direct` (GNOME `mode='none'`, Windows
  `PROXY_TYPE_DIRECT|AUTO_DETECT`).
- **Restore** writes the saved values back, **reads them back**, and
  only then deletes the marker and the login entry (§3.4). A restore
  whose readback still shows our address keeps the marker, so the next
  start or login tries again. It is idempotent. If the settings no
  longer point at our address (the person changed them while Daal was
  on), restore does **not** overwrite them. It only deletes the marker.
- **One writer.** Every apply and restore goes through one owner (§4.3)
  under one mutex, and the owner holds an exclusive lock on
  `<state_dir>/sysproxy.lock` (flock / `LockFileEx`) for the life of the
  process. There is no single-instance guard on desktop: a second Daal
  window that cannot take the lock never touches the system proxy, and
  `--restore-proxy` (§3.4) does nothing while a running Daal holds it.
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
  GNOME takes CIDR and `*.suffix` in `ignore-hosts` (GLib and Chrome
  both match `*.ir` against `bank.ir` as well as `www.bank.ir`).

### 3.4 Restore on disconnect, quit and crash

| Event | What restores |
|---|---|
| Disconnect (button) | `commands::disconnect`: restore **first**, then `clear_route`, so the browser is never pointed at a closed port |
| Every way fails while connected | nothing: the proxy stays on Daal and browsers stay blocked until a route carries or the person disconnects (§4.3) |
| Quit (tray, `daal quit`, installer `--quit`) | `RunEvent::ExitRequested` and `RunEvent::Exit` (desktop) → disconnect path, synchronously (tao calls `process::exit` after `Exit`, so no destructor runs). Closing the window no longer quits: it hides to the tray (desktop packaging spec M1.1) |
| SIGTERM / SIGINT / SIGHUP (Linux logout, `kill`) | `glib::unix_signal_add_local` on the GTK main loop (`glib` 0.18 is already in `src-tauri/Cargo.lock`; it becomes a direct Linux dependency, no new crate) → `AppHandle::exit(0)` → the quit row above. No `sigwait` thread: blocking the signals would have to happen before Tauri, tokio, GTK and the Go runtime start their threads, which the shell does not control |
| Panic | `std::panic::set_hook` → best-effort restore. A Go panic inside the engine kills the process without it: the next two rows |
| Hard crash, SIGKILL, power loss | **marker check at next start**: before anything else, `sysproxy::recover()` restores if the marker exists (§3.2 rules) |
| Crash, and the person does not open Daal again | a **restore-at-login entry** written with the marker and removed with it: Linux `~/.config/autostart/daal-proxy-restore.desktop`, Windows `HKCU\…\RunOnce\DaalProxyRestore` (written in P1 behind `cfg(windows)`, run in P2's hand test; Windows deletes the value before it runs, so a failed recover arms it again). It runs `<exe> --restore-proxy`, which runs `recover()` with no window, loads no engine, and exits. On Linux the `Exec` line also works **without Daal installed**: `sh -c '[ -x EXE ] && exec EXE --restore-proxy; <inline gsettings reset of mode to the saved mode, only if .http host/port are still 127.0.0.1/P>; rm -f "$0"'` with the entry's own path. `EXE` is `$APPIMAGE` when set, else `current_exe()` |
| Panic wipe (desktop) | restore **first**, then remove the login entry, then the wipe. The marker, `desktop-proxy.json` and the lock live in the state directory the wipe deletes, so a restore after the wipe could never happen. If the restore fails, write "direct" for the backend (GNOME `mode='none'`, Windows `PROXY_TYPE_DIRECT`) and wipe anyway: a proxy setting pointing at a dead port is both a broken PC and a trace |
| Uninstall | Linux packages cannot reach a user's settings; the inline fallback above covers them. The Windows uninstaller (P2) runs `--restore-proxy` for the installing user before removing files |

Net effect: the PC is never left pointing at a dead port past the next
login, and normally not past the next second.

## 4. Shell wiring

### 4.1 Connect and connect_auto (`daal-desktop-core/src/commands.rs`)

Everything below is `#[cfg(desktop)]`. On Android `connect`,
`connect_auto` and `disconnect` stay exactly as they are; the page calls
`disconnect` there too (after `vpn_stop`), so the desktop additions must
not compile into it.

```
connect(route_id) / connect_auto():
  1. ensure_proxy_mode(): engine_set_proxy_mode({enabled, port: saved})
       (idempotent: a connect while connected is a route switch, §2.6)
       missing symbol | no_proxy_mode  → refuse like the stub:
         connect      → Err(result=no_data_plane)
         connect_auto → {"connected":false,"verdict":"no_data_plane"}
       port_moved → save the new port
  2. owner.set_intent(On)
  3. engine set_route / connect_auto (blocking, unchanged)
  4. on carried: set_tunnel_refresh(true)           (unchanged)
     The system proxy is NOT applied here: the owner (§4.3) applies it
     on its next tick that sees the route carrying, or at once when
     poked by this call.
disconnect():
  owner.set_intent(Off)      → restores at once, under the owner's mutex
  set_tunnel_refresh(false); clear_route();
  engine_set_proxy_mode({enabled:false})
```

The system proxy is set only once a route **carries**. Before that,
nothing changes on the PC. Only the owner writes it. Why not apply in
`connect`: `connect_auto` blocks for as long as the tries take, and
`disconnect` may run while it blocks. A connect thread that applied the
proxy when its call returned could do so **after** disconnect had
restored it, leaving the PC pointed at a closed port with nobody to
restore it.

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

A desktop-only thread (2 s tick, no UI dependency), the **owner** of the
system proxy: the only code that calls `sysproxy::apply` / `restore`,
under one mutex that `set_intent` also takes. It holds
`intent: on|off` and reads the engine's diagnostics
(`route_running`, `auto.state`, the connection check state):

- intent on and carrying → proxy set (re-apply if it was restored);
- intent on and the engine still trying (`auto.state == trying`,
  `looking_for_address`, recheck pending) → **hold** the system proxy.
  This fails closed for a few seconds, which is right: the person asked
  for Daal, so traffic should not fall back to the clear mid-session;
- intent on, nothing running and nothing trying, the proxy set → still
  **hold**, with no time limit (owner decision, 2027-01-01; until then it
  was restored after 2 ticks and browsers went direct without a word).
  The page says browsers have no internet and offers Try again and
  Disconnect; the tray shows "Connecting…" and Disconnect. The shell
  retries automatically, over every way even when one was chosen, after
  10 s, 20 s, … 5 min (the start replay's cadence) until a route carries or the person acts; no verdict ends the
  retries. A retry that had to take another port leaves the old, closed
  one set until the route carries on the new one;
- intent on, nothing running and nothing trying for 2 consecutive ticks,
  the proxy never set (a first connect that did not carry) → nothing to
  hold: browsing stays direct, as before the tap;
- intent off → restored.

### 4.4 Status and diagnostics

- New command `proxy_status` →
  `{mode:"proxy", capable, listen, system:"set"|"not_set"|"held"|"off", backend:"gnome"|"windows"|"none", code?}`.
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
| `conn.proxy.on` (Details fold of the connected state) | Browsers and apps that use the system proxy go through Daal. | مرورگرها و برنامه‌هایی که از پروکسی سیستم استفاده می‌کنند، با دال وصل می‌شوند. |
| `conn.proxy.address` (label, Details) | Proxy address | آدرس پروکسی |
| `conn.proxy.not_set` (notice, connected and `system != set`) | Set the proxy by hand: {address} | پروکسی را دستی تنظیم کنید: {address} |
| `conn.proxy.copy` (button) | Copy | کپی |
| `conn.proxy.not_set.more` (fold) | Daal could not change this computer's proxy settings. In your browser or app, set an HTTP proxy to {address}. | دال نتوانست تنظیمات پروکسی این کامپیوتر را عوض کند. در مرورگر یا برنامه، پروکسی HTTP را روی {address} بگذارید. |

- `conn.proxy.on` fa: the draft's «از دال رد می‌شوند» was changed in
  review. «رد می‌شوند» also reads as "are rejected", the opposite of
  what the line means.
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

`core/engine`, `-tags singbox,…` (the desktop set minus `cshared`):

1. The proxy-mode config has `daal-proxy-in` (`mixed`, `127.0.0.1:P`,
   no users) plus the refresh inlet, and no `tun`. The two reject rules
   come first. `log.disabled` is true. It parses in `desync.BoxContext`.
   A config with any inbound type other than `tun`, `socks`, `mixed`
   still fails at parse.
2. `Start` with **no TUN fd** succeeds against an in-process relay
   (vless-reality, websocket-tls, and naive when Cronet is present;
   patterned on `client_outbound_singbox_test.go`). A fetch through
   HTTP CONNECT and through SOCKS5 with a domain reaches a target whose
   name **only the relay side can resolve**. That proves remote DNS.
3. Origin-form `GET /` gets `400`. Origin-form `GET /` with
   `Connection: Upgrade` and `Upgrade: websocket` is closed without a
   response (the empty-host rule). A counting outbound sees no dial for
   either.
4. `127.0.0.1`, `::1`, `[::ffff:127.0.0.1]`, `192.168.1.1`,
   `169.254.169.254`, `0.0.0.0`, `::`, `100.64.0.1`, multicast,
   broadcast, `localhost` and `localhost.`, by CONNECT and by SOCKS5,
   are rejected, and the relay sees nothing.
4a. **No destination in the logs.** With stderr captured, a CONNECT to a
   unique name that fails at the relay leaves that name nowhere in the
   output.
5. Two `Start`s in a row (a move) bind the same port. `Stop` frees it.
   The proof still runs (`StateVerifying` then `Connected` through the
   ABI).

`core/abi`:

6. `SetProxyMode` (with `inletOptional` flipped off): `no_proxy_mode`
   on the stub and with `inletOptional` on; the same request while a
   route runs succeeds and changes nothing; a different port while a
   route runs is `busy`; port draw (inside 20000-32767) and `port_moved`
   when the port is held; `bad_request`.
7. `canCarry`: the desktop GOOS with neither inlet gives `ErrNoInlet`
   and `connect_auto` answers `no_inlet`; the stub still gives
   `no_data_plane`; with `inletOptional` on (Android) nothing changes.
   Standby: with proxy mode on and nothing running, a new standby code
   starts a pass (`standby.go:238`). The diagnostics `proxy_mode` block
   is present. The existing ABI suite passes unchanged under the test
   hook.
8. Cronet: `cronetLibraryArg` table (android soname; desktop path when
   the file exists, `""` when not); the updated AST test.

Build and vet (gate.yml desktop job, and run locally):

- `tools/build-engine-desktop.sh` builds `libdaalcore.so`, stages and
  pair-checks `libcronet.so`, and prints both sizes. The `nm -D`
  export list equals the stub's (both have `engine_set_proxy_mode`, it
  is untagged). The field-test sentinel is absent.
- Android: the arm64 engine size before and after the `mixed`
  registration, recorded in §1.1.
- `GOOS=windows CGO_ENABLED=0 go vet -tags singbox,with_gvisor,with_quic,with_wireguard,with_utls,with_naive_outbound,with_purego,nofieldtest ./engine/ ./desync/`
  (pure Go). (Corrected 2026-12-17, specs/desktop-packaging-v1.md
  M4.1.) An earlier note here said this could not load because the
  `third_party/modernc-libc` copy had left out every Windows file. That
  is no longer so: the upstream v1.22.4 `*_windows.go` and
  `*_windows_amd64.go` files are back in the copy, unchanged
  (`third_party/modernc-libc/DAAL-PATCH.md`, "Windows amd64"), and the
  Windows engine DLL is built for real in the desktop build container
  (`GOOS=windows tools/build-engine-desktop.sh`, mingw-w64 win32
  threads), where the cgo self-dir helper and the c-shared ABI get their
  compiler pass. `tools/check-android-syscalls.sh` is unaffected (it
  lists Android arches only).

Rust (`cargo test -p daal-desktop-core`), with a fake `Runner` and a
temp state dir:

9. GNOME: save → apply → read back → restore → read back round trip,
   with the exact argv and `GSETTINGS_BACKEND=dconf` on every call;
   `ignore-hosts` holds the §3.3 list; `.socks`/`.ftp` hosts cleared
   while on and restored after.
10. Restore whose readback still shows our address keeps the marker and
    the login entry. Panic wipe order: restore, login entry removed,
    then the wipe; a failing restore writes "direct" and the wipe goes
    on. A second owner that cannot take `sysproxy.lock` writes nothing;
    `--restore-proxy` with the lock held does nothing.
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
17. Watcher state machine as a pure function: (intent, set by Daal,
    engine state, ticks) → set | hold | restore. Intent off while a connect is still
    blocking: the connect's return never applies anything.
18. The autostart entry is written with the marker and removed with it;
    its `Exec` line, run by `sh` with the binary missing, resets the
    fake's mode only while the host/port are still ours.
18a. On Android (`cfg(mobile)`) `disconnect` makes the same engine calls
    as before, and nothing else (a build check: the sysproxy module is
    not compiled).
19. `download_dir` fallback never returns `"."`.

### 6.2 worldbox: the real engine in proxy mode

- `labclient --proxy` (P1): no TUN, no uid routing. It calls
  `abi.SetProxyMode` then `connect <family>` or `auto` (the existing
  verbs), and emits `proxy_listen`. The rig's `ENGINE_TAGS` gain
  `daal_proxy` (§1.1).
  `driver/isolation_test.go` still holds: nothing lab-only enters
  `core/`.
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
  - **loop check:** the op picks `P` and starts `wb-client --proxy-port P`
    with `http_proxy`, `https_proxy` and `all_proxy` already set to
    `127.0.0.1:P` in its environment (Cronet and Go read it once, at
    start). naive must still connect, and the proxy inbound must see no
    connection from the engine's own dials (Cronet or Go honouring env
    proxy would show up here);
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
`manual`; Firefox (Ubuntu's snap, which reads the setting through its
own confinement) and Chromium load through the relay (check the address
the site sees); a `.ir` name goes direct. Disconnect → the previous
values are back. Then `kill -9` the app → start it → restored; `kill -9`
and log out/in → the autostart entry restored it. `journalctl --user`
holds no site name from the session.

**Walked 2026-12-16** (Ubuntu GNOME on Wayland, debug build bd6904c, a
throwaway Hetzner relay DT1, deleted afterwards):

- Connect sets `mode 'manual'`, HTTP and HTTPS at `127.0.0.1:<port>`
  (the same port on each connect), and the bypass list from §3.3 added
  to the person's own entries.
- Google Chrome and Ubuntu's Firefox snap (a fresh profile, "use system
  proxy") both reach an address-echo site as the relay's address. In
  Chrome's net log a `.ir` site resolves `DIRECT` and everything else
  `PROXY 127.0.0.1:<port>`.
- Disconnect, and `kill -9` then start again, each give back every key
  exactly as it was before, and the login entry goes away.
- The login entry run through GNOME's own launcher (`gio launch`) after
  a `kill -9` sets the mode back and deletes itself. **Gap:** in its
  fallback branch (the Daal binary gone) it puts back only the *mode*;
  the HTTP/HTTPS host and port, `use-same-proxy` and the longer bypass
  list stay as Daal set them. They do nothing while the mode is
  `'none'`, but a person who later chooses "Manual" sees Daal's dead
  address. The next start then calls it "changed by the person" and
  leaves it. Fix later: the fallback writes every saved key, or the
  restore also cleans keys still pointing at our address when the mode
  is already back. Not hit when the binary is there (it runs
  `--restore-proxy`, the full restore).
- Naive (Cronet), chosen by hand: 15 of 15 fetches through the proxy
  reached the relay, and the app's only outbound connection went
  straight to the relay, never to its own port (§8 Q3: on GNOME Cronet
  does not follow the system proxy). The Cronet session was opened just
  before the proxy was set.
- `journalctl --user` and the app's own log hold no site name.
- Not walked: a real log out and in (covered by `gio launch` above).

## 7. Out of scope

- **TUN / full-device mode** on desktop (helper, WinTUN, routes) is
  later and opt-in. `tun_helper.rs` stays dormant.
- **P2:** Windows build pipeline (mingw/zig `c-shared`, `libcronet.dll`
  staging, signing) and installer (its uninstaller runs
  `--restore-proxy`), plus the Windows hand test (WinINet apply/restore,
  RunOnce, logoff and shutdown while connected, PPPoE/RAS entries,
  rebind of `P` after a move, excluded port ranges, Cronet and WinINet:
  Q3).
- **KDE Plasma backend** (§3.1): P1 shows the address to set by hand.
- **The relay-side private-range filter** (§2.7): its own spec.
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
3. **Does Cronet read the system proxy?** cronet-go's naive client sets
   a Go dialer (`engine.SetDialer`) and no proxy option, so Cronet's
   own proxy service decides. The env path is tested in §6.2. GNOME
   gsettings is checked by hand in §6.3. WinINet can only be checked in
   P2 on Windows, and it must be **before** a Windows build reaches the
   family: if Cronet reads WinINet, naive dials its relay through
   `127.0.0.1:P`, a loop. The fix then is a forced-direct proxy config
   in the engine params, not a bypass entry.
4. **Multi-user Linux PCs:** another local account can use the
   unauthenticated port while Daal is on. sing-box can close this on
   Linux: `route.find_process: true` plus a reject rule on
   `daal-proxy-in` for `user_id` not equal to our uid (`invert`). The
   cost is a netlink lookup per connection, and a failed lookup rejects
   the connection (browsing breaks rather than leaks). Take it in P1,
   or accept the risk for a family PC with one account?
5. **Firefox** set to "No proxy" or its own manual proxy ignores us.
   Detect and say so, or leave it to Details?
6. **Port 20000-32767** on Windows can fall in Hyper-V excluded ranges.
   The fallback handles it. Should P2 read
   `netsh int ipv4 show excludedportrange` once and draw outside it?
