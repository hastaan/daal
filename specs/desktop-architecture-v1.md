# Desktop architecture v1

## Status

**Phase 1.5B.** Implemented in `client-shell/tauri/`. Linux + Windows were
the shipping targets; macOS was a CI-matrix entry only.

> **2026-12-05.** No desktop build is released or built by CI. The
> AppVeyor pipeline that built the Windows and macOS installers (and the
> iOS one) is removed (owner's decision 6, finish plan wave 2); the only
> CI is `.github/workflows/gate.yml`, which runs the tests. The
> `appveyor.yml` lines cited below are history.

> **THE DESKTOP HAS NO DATA PLANE TODAY.** Every way the desktop engine
> is actually built compiles `./cmd/libdaalcore` with `-tags cshared`
> and nothing else — the README quick-start (`client-shell/tauri/README.md`),
> the AppVeyor Windows job (`appveyor.yml:252`, `libdaalcore.dll`), the
> AppVeyor macOS job (`appveyor.yml:339`, `libdaalcore.dylib`) and
> `tools/preflight-appveyor.py:257`. Only `tools/build-engine-android.sh`
> and `tools/build-engine-ios.sh` append `singbox` to the tag list. So
> `engine.NewDefaultDriver()` resolves to the
> deterministic `engine.Stub` (`core/engine/engine_default.go`). The
> Stub's `Start()` returns nil and publishes a `Connected` state event
> without opening a socket. Since Wave 5 `abi.SetRoute` refuses outright
> on such a build (`ErrNoDataPlane`, `core/abi/dataplane.go`) and
> diagnostics carry `data_plane: "none"`, so the desktop reports what it
> is instead of rendering a tunnel it does not have. Everything below
> describing sing-box carrying traffic is the TARGET topology; the rows
> marked *(not implemented)* do not exist in any shipping build. Read
> this section before trusting the diagram.

## Process model

> **2026-12-16, proxy mode (`specs/desktop-proxy-mode-v1.md`).** The
> sing-box sidecar is gone (`singbox.rs`, `start_sidecar` /
> `stop_sidecar` and its launch call deleted, with its `PATH` lookup for
> any `sing-box`). sing-box runs **inside** `libdaalcore`, as on
> Android. On desktop the engine's instance listens on
> `127.0.0.1:<port>` (proxy mode, no TUN, no admin rights) and the shell
> points the OS system proxy at it (`daal-desktop-core/src/sysproxy/`).
> The TUN helper below stays dormant for a later, opt-in full-device
> mode.

```
+-------------------------------------------+      +---------------------+
|  unprivileged GUI process                 |      | privileged TUN      |
|                                           |      | helper (dormant:    |
|  React UI (Tauri webview)                 |      | TUN mode is later)  |
|  typed bridge.ts -> Tauri command handlers|      +---------------------+
|             |                             |
|             v                             |
|  daal-desktop-core (Rust)                 |
|  - engine.rs (dlopen libdaalcore)         |
|  - sysproxy/ (system proxy owner:         |
|    save, apply, restore, crash marker)    |
|  - commands.rs (command surface)          |
|  - tun_helper.rs (IPC client, dormant)    |
|             |                             |
|             v dlopen                      |
|  libdaalcore.{so,dll} + libcronet beside  |
|  it (Go c-shared, sing-box in-process;    |
|  proxy mode: mixed inbound on 127.0.0.1)  |
+-------------------------------------------+
```

- Connect turns proxy mode on (`engine_set_proxy_mode`), then connects
  as before. The system proxy is set only once the route carries, by
  one owner thread, and restored on disconnect, quit, a signal, a panic,
  and at the next start or login after a crash.
- Tunnelled refresh rides the engine's own in-process inlet
  (`core/engine/inlet.go`), separate from the proxy port, or fails
  closed.

## Boundaries

| Boundary | Direction | Protocol | Notes |
|---|---|---|---|
| GUI ↔ engine | in-process | C ABI via libloading | dlopen at startup; ABI version asserted. Liveness: the GUI POLLS `heartbeat_tick` every 2s (App.tsx owns the cadence; there is no supervisor thread). A `true` means `engine_version` returned non-NULL — the library answered — and says nothing about the network or the data plane. |
| apps ↔ engine | loopback | the OS system proxy (HTTP/HTTPS) or a hand-set proxy to `127.0.0.1:<port>` | proxy mode, `specs/desktop-proxy-mode-v1.md`. The port is drawn once per install and kept. |
| GUI ↔ TUN helper | sibling process | Unix abstract socket (Linux: `\0daal/tun-helper`) / named pipe (Windows: `\\.\pipe\daal-engine`) | helper passes raw fd / handle via SCM_RIGHTS / DuplicateHandle |
| engine ↔ TUN | in-process | TUN fd handed to `libdaalcore` via `engine_set_tun_fd` at Connect | helper has no engine knowledge. *(Linux only)* The Windows WinTUN handoff is a stub — `daal-desktop-core/src/tun_helper.rs`. And the fd is only USABLE by a `-tags singbox` build; on the shipping desktop build the Stub ignores it. |

## Threat model

The GUI is unprivileged. The only privileged actor is the TUN helper.
The helper's threat surface is intentionally tiny:

- Helper accepts **one** request, responds, and exits (Linux). Windows
  service is long-lived but accepts a fixed JSON command set with no
  free-form URL or path arguments.
- Helper's only privileged action is opening `/dev/net/tun` (or the
  WinTUN handle); it does not read user files, connect to the network,
  or know what routes the GUI uses.
- Engine knowledge stays in the GUI process, where it can be sandboxed
  in V2 via per-process seccomp / AppArmor / Job Object profiles.

## ABI mismatch handling

On startup the GUI calls `engine_version()` and rejects any string
that does not begin with `daal-core 0.4.1`. The user sees a one-line
banner: *"Engine version mismatch — please reinstall Daal."* The GUI
does not attempt to call any other ABI function in this state.

## Heartbeat

A background timer in `App.tsx` calls `heartbeat_tick` every 2 seconds.
The Rust side calls `engine_version()` (cheap; no allocations on the Go
side beyond the returned C string) and toggles the `healthy` flag. On
flap-to-unhealthy the UI surfaces *"Engine stopped responding —
restart Daal."* and disables Connect.

## Privacy invariants (CC.6)

Test-mode-only exception (2026-12-13, `specs/field-test-v1.md`): a
field-test engine (built without `nofieldtest`, never a release build)
uploads sealed field-test reports from the ENGINE; the GUI and the Rust
supervisor still upload nothing and import no SDK.

- The GUI emits no analytics. The frontend imports zero third-party
  SDKs that could phone home. CI tests this by name-grep against
  `client-shell/tauri/` (see `core/opsec_test.go::TestNoTelemetryInDesktop`).
- The Rust supervisor logs panics to a local file the user can review;
  it does not upload anything.
- sing-box's own log is off on desktop (it would name every
  destination); `DAAL_SINGBOX_LOG=1` turns it on for a debug run.
- `engine_set_tunnel_socks` is the only ABI function that takes a host
  string from the GUI; it accepts loopback only by convention (the GUI
  never passes anything else) and never accepts URLs.
