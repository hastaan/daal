//! Command surface — the typed Rust functions the Tauri shell wraps
//! with `#[tauri::command]`. Each one returns `Result<T, String>` for
//! easy serialization to the JS side.
//!
//! The command set mirrors the Compose UI screens shipped in Phase
//! 1.5A so desktop UX parity is "same JSON in, same JSON out."

#![deny(unsafe_code)]

use std::path::PathBuf;
use std::time::Duration;

use serde::{Deserialize, Serialize};

use crate::errors::{DesktopError, Result};
use crate::state::AppState;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct VersionInfo {
    pub engine_version: String,
    pub gui_version: &'static str,
    /// False when `engine_init` failed: the library answers its version
    /// but no other engine call can be made (they return
    /// `engine_unavailable: …`). The UI calls this at start, so it is
    /// where it first learns the engine is not there.
    pub engine_ready: bool,
    /// Why not, in the host's words; `None` when ready.
    pub engine_error: Option<String>,
}

pub const GUI_VERSION: &str = "0.3.0";

pub fn version_info(state: &AppState) -> VersionInfo {
    VersionInfo {
        engine_version: state.engine.version_str(),
        gui_version: GUI_VERSION,
        engine_ready: state.engine.is_ready(),
        engine_error: state.engine.unavailable_reason(),
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PreviewedBundle {
    pub fingerprint_hex: String,
    pub fingerprint_en: String,
    pub fingerprint_fa: String,
    pub fingerprint_visual_data_uri: String,
    pub publisher_name: String,
    pub bundle_id: String,
    pub spec_version: i32,
    pub route_count: usize,
}

/// Verify and preview an .sbp file using bundle-rs (no engine call).
/// The UI uses this to render the trust prompt BEFORE asking the user
/// to commit. The engine is only called once the user clicks Trust.
pub fn preview_bundle(path: PathBuf) -> Result<PreviewedBundle> {
    let bytes = std::fs::read(&path)?;
    let sbp = bundle_rs::parse_sbp(&bytes)?;
    bundle_rs::verify_bundle(&sbp)?;
    Ok(previewed(&sbp))
}

/// What the preview shows of a parsed, verified bundle.
fn previewed(sbp: &bundle_rs::Sbp) -> PreviewedBundle {
    let fp = bundle_rs::publisher_fingerprint(&sbp.publisher_pub);
    // The real check words (specs/fingerprint-rendering-v1.md): the same
    // words the engine shows on the trust screen and the publisher reads
    // out. The preview used to make up words from a four-word list.
    let r = bundle_rs::render_fingerprint_with_check_words(&fp);
    PreviewedBundle {
        fingerprint_hex: r.hex,
        fingerprint_en: r.en,
        fingerprint_fa: r.fa,
        fingerprint_visual_data_uri: r.visual_data_uri,
        publisher_name: sbp.manifest.publisher.name.clone(),
        bundle_id: sbp.manifest.bundle.id.clone(),
        spec_version: sbp.manifest.spec_version,
        route_count: sbp.manifest.routes.len(),
    }
}

/// Hand the .sbp to the engine for persistent import. Returns the
/// engine's verdict JSON unchanged so the UI can introspect it.
pub fn import_sbp(state: &AppState, path: PathBuf) -> Result<String> {
    state.engine.import_sbp(&path)
}

pub fn resolve_trust_prompt(state: &AppState, fingerprint: &str, decision: i32) -> Result<String> {
    state.engine.resolve_trust_prompt(fingerprint, decision)
}

pub fn fountain_feed_frame(state: &AppState, session_id: &str, frame_b64: &str) -> Result<String> {
    state.engine.fountain_feed_frame(session_id, frame_b64)
}

// ---------------------------------------------------------------------
// Offline share — LAN transport (Wave 4, Step 11)
//
// The desktop build is a real second peer for the LAN path, which is what
// makes the feature testable by one person with one phone: run the app on
// the laptop as sender and the phone as receiver, or the reverse.
//
// The security contract these commands must not soften: the receiver pins
// the sender's certificate by SPKI hash and refuses the handshake on a
// mismatch, on a blank pin, or on a malformed pin. So every receive-side
// command below takes the pin as a REQUIRED argument or reads it out of a
// URI that carries it; none of them has an "unpinned" mode.
// ---------------------------------------------------------------------

/// Start a share session. `route_ids_csv` names the on-device routes to
/// package; `include_lan` also starts the private-address HTTPS listener.
/// Returns the engine's session JSON verbatim (`session_id`, `pin`,
/// `lan_urls`, `lan_uris`, `lan_spki`, `qr_static_png_b64`, …).
pub fn share_begin(
    state: &AppState,
    route_ids_csv: &str,
    include_lan: bool,
    static_qr_uri: &str,
) -> Result<String> {
    state
        .engine
        .share_begin(route_ids_csv, include_lan, static_qr_uri)
}

/// Tear a share session down: listeners closed, advertisement withdrawn,
/// bundle bytes / PIN / bearer token zeroed in the engine.
pub fn share_end(state: &AppState, session_id: &str) -> Result<()> {
    state.engine.share_end(session_id)
}

/// Receive a bundle from a sender found via mDNS. `expected_spki` is the
/// sender's published TXT `spki=` value; passing it empty does not mean
/// "trust anything", it means the engine refuses to connect.
pub fn share_pull(
    state: &AppState,
    host: &str,
    port: i32,
    pin: &str,
    session_id: &str,
    expected_spki: &str,
) -> Result<String> {
    state
        .engine
        .share_pull(host, port, pin, session_id, expected_spki)
}

/// Receive a bundle from a scanned/pasted share URI. Used when mDNS is
/// filtered, which on the networks this project targets is the normal
/// case rather than the exception.
pub fn share_pull_url(
    state: &AppState,
    share_uri: &str,
    pin: &str,
    session_id: &str,
) -> Result<String> {
    state.engine.share_pull_url(share_uri, pin, session_id)
}

/// Next animated-QR frame for a session started by `share_begin`.
pub fn fountain_next_frame(state: &AppState, session_id: &str) -> Result<String> {
    state.engine.fountain_next_frame(session_id)
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ConnectRequest {
    pub route_id: String,
}

/// Connect: tell the engine which route to activate, then turn on
/// tunnelled refresh if this build can provide it.
///
/// Refresh is pointed at the engine's OWN in-process loopback inlet
/// (core/engine/inlet.go), the same mechanism Android uses.
///
/// Best-effort by design: `set_tunnel_refresh` returns an error when no
/// inlet is live (a build whose driver does not host sing-box
/// in-process, or a race with instance start). That failure leaves
/// refresh FAIL-CLOSED while the route is up, which is the safe
/// direction. Never substitute a direct dialer here.
///
/// Desktop (proxy mode, specs/desktop-proxy-mode-v1.md §4.1): proxy mode
/// is turned on first (an engine that cannot is refused like the stub,
/// `result=no_data_plane`), and the person's intent is handed to the
/// system-proxy owner. This call never writes the system proxy: the
/// owner's watcher does, once the route carries, so a connect that
/// returns after a disconnect cannot leave the PC pointing at a closed
/// port.
#[cfg(any(target_os = "android", target_os = "ios"))]
pub fn connect(state: &AppState, req: ConnectRequest) -> Result<()> {
    state.engine.set_route(&req.route_id)?;
    let _ = state.engine.set_tunnel_refresh(true);
    Ok(())
}

#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn connect(state: &AppState, req: ConnectRequest) -> Result<()> {
    let l = ensure_proxy_mode(state)?;
    if state.manage_system_proxy {
        state.sysproxy.set_intent_on(l);
    }
    state.engine.set_route(&req.route_id)?;
    let _ = state.engine.set_tunnel_refresh(true);
    state.sysproxy.poke();
    Ok(())
}

/// Connect without naming a route: the engine picks among every usable
/// route, tries them in order and keeps the first that carries
/// (`engine_connect_auto`). Blocks for as long as that takes;
/// `disconnect` abandons it.
///
/// Returns the engine's JSON whether or not anything connected — the
/// page turns its `verdict` code into a sentence. Tunnelled refresh is
/// turned on only when a route is up, exactly as in [`connect`].
///
/// An engine library that predates the call is an error the caller can
/// tell apart ([`DesktopError::EngineSymbol`] naming the symbol): the
/// page then offers the list of routes instead.
///
/// Desktop: proxy mode first, as in [`connect`]; an engine without it
/// answers `{"connected":false,"verdict":"no_data_plane"}`.
pub fn connect_auto(state: &AppState) -> Result<String> {
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    {
        if !state.engine.has_connect_auto() {
            return Err(crate::DesktopError::EngineSymbol(
                "engine_connect_auto: not in this engine library".into(),
            ));
        }
        match ensure_proxy_mode(state) {
            Ok(l) if state.manage_system_proxy => state.sysproxy.set_intent_on(l),
            Ok(_) => {}
            Err(e) if is_no_data_plane(&e) => {
                return Ok(serde_json::json!({"connected": false, "verdict": "no_data_plane"}).to_string());
            }
            Err(e) => return Err(e),
        }
    }
    let Some(body) = state.engine.connect_auto()? else {
        return Err(crate::DesktopError::EngineSymbol(
            "engine_connect_auto: not in this engine library".into(),
        ));
    };
    if auto_connected(&body) {
        let _ = state.engine.set_tunnel_refresh(true);
        #[cfg(not(any(target_os = "android", target_os = "ios")))]
        state.sysproxy.poke();
    }
    Ok(body)
}

/// Did an `engine_connect_auto` answer end with a route connected?
/// Anything unreadable is "no": refresh then stays fail-closed.
fn auto_connected(body: &str) -> bool {
    serde_json::from_str::<serde_json::Value>(body)
        .ok()
        .and_then(|v| v.get("connected").and_then(|c| c.as_bool()))
        .unwrap_or(false)
}

#[cfg(any(target_os = "android", target_os = "ios"))]
pub fn disconnect(state: &AppState) -> Result<()> {
    // Retract the dialer BEFORE the route goes away, so no refresh can
    // be handed an inlet whose listener is already gone.
    let _ = state.engine.set_tunnel_refresh(false);
    state.engine.clear_route()?;
    Ok(())
}

/// Desktop: the system proxy is put back FIRST (under the owner's
/// mutex), so a browser is never pointed at a closed port; then the
/// route goes, and proxy mode is turned off so a later connect cannot
/// inherit a stale mode (§4.1). Also the quit and signal path.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn disconnect(state: &AppState) -> Result<()> {
    state.sysproxy.set_intent_off();
    let _ = state.engine.set_tunnel_refresh(false);
    let r = state.engine.clear_route();
    match state.engine.set_proxy_mode(r#"{"enabled":false}"#) {
        Ok(Some(body)) => {
            let res = proxy_answer_result(&body);
            if res != "ok" {
                log::info!("disconnect: proxy mode stays on: result={res}");
            }
        }
        Ok(None) | Err(_) => {}
    }
    r
}

// ---- proxy mode (desktop) ---------------------------------------------

/// The refusal the page knows for "this engine cannot carry here".
#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn no_data_plane() -> DesktopError {
    DesktopError::EngineFailed { code: -1, detail: "result=no_data_plane".into() }
}

#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn is_no_data_plane(e: &DesktopError) -> bool {
    matches!(e, DesktopError::EngineFailed { detail, .. } if detail == "result=no_data_plane")
}

#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn proxy_answer_result(body: &str) -> String {
    serde_json::from_str::<serde_json::Value>(body)
        .ok()
        .and_then(|v| v.get("result").and_then(|r| r.as_str()).map(String::from))
        .unwrap_or_else(|| "unreadable".into())
}

/// Read `engine_set_proxy_mode`'s answer to an "on" request: the address
/// and whether the engine moved the port. `None` = the library has no
/// such call. `no_proxy_mode` (the stub, a build without the proxy
/// inbound) is refused like the stub; other refusals by their code.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn read_proxy_on(body: Option<&str>) -> Result<(crate::sysproxy::Listen, bool)> {
    let Some(body) = body else { return Err(no_data_plane()) };
    let v: serde_json::Value = serde_json::from_str(body)?;
    let result = v.get("result").and_then(|r| r.as_str()).unwrap_or("");
    match result {
        "ok" => {}
        "no_proxy_mode" => return Err(no_data_plane()),
        other => {
            return Err(DesktopError::EngineFailed { code: -1, detail: format!("result={other}") });
        }
    }
    let listen = v.get("listen").and_then(|l| l.as_str()).unwrap_or("");
    let l = crate::sysproxy::Listen::parse(listen)
        .ok_or_else(|| DesktopError::EngineFailed { code: -1, detail: "result=bad_listen".into() })?;
    let moved = v.get("port_moved").and_then(|m| m.as_bool()).unwrap_or(false);
    Ok((l, moved))
}

/// Turn proxy mode on with this install's port (drawn by the engine the
/// first time, kept in `<state_dir>/desktop-proxy.json`). Idempotent: a
/// connect while connected is a route switch, and the same request then
/// changes nothing.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn ensure_proxy_mode(state: &AppState) -> Result<crate::sysproxy::Listen> {
    use crate::sysproxy::marker;
    let saved = marker::read_port(&state.state_dir);
    let req = serde_json::json!({ "enabled": true, "port": saved.unwrap_or(0) }).to_string();
    let body = state.engine.set_proxy_mode(&req)?;
    let (l, moved) = read_proxy_on(body.as_deref())?;
    if moved || saved != Some(l.port) {
        if marker::write_port(&state.state_dir, l.port).is_err() {
            log::warn!("proxy mode: the port was not stored");
        } else if moved {
            log::info!("proxy mode: the stored port was taken; a new one is stored");
        }
    }
    Ok(l)
}

/// `proxy_status` (§4.4): `{mode:"proxy", capable, listen,
/// system:"set"|"not_set"|"held"|"off", backend:"gnome"|"windows"|"none",
/// code?}`. Reads the engine's `proxy_mode` block and the owner.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn proxy_status(state: &AppState) -> Result<String> {
    let diag: serde_json::Value = state
        .engine
        .export_diagnostics()
        .ok()
        .and_then(|b| serde_json::from_str(&b).ok())
        .unwrap_or(serde_json::Value::Null);
    let mut owner = state.sysproxy.status();
    if !state.manage_system_proxy {
        // `daal run` without `--system-proxy`: never set by this process.
        owner.system = crate::sysproxy::System::Off;
        owner.code = None;
    }
    Ok(proxy_status_json(diag.get("proxy_mode"), &owner).to_string())
}

#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn proxy_status_json(pm: Option<&serde_json::Value>, o: &crate::sysproxy::OwnerStatus) -> serde_json::Value {
    let capable = pm.and_then(|p| p.get("capable")).and_then(|c| c.as_bool()).unwrap_or(false);
    let listen = pm
        .and_then(|p| p.get("listen"))
        .and_then(|l| l.as_str())
        .filter(|l| crate::sysproxy::Listen::parse(l).is_some())
        .unwrap_or("");
    let mut v = serde_json::json!({
        "mode": "proxy",
        "capable": capable,
        "listen": listen,
        "system": o.system.as_str(),
        "backend": o.backend.map(|b| b.as_str()).unwrap_or("none"),
    });
    if let Some(c) = o.code {
        v["code"] = serde_json::Value::String(c.as_str().into());
    }
    v
}

/// The desktop's block in an exported report: what the system proxy is,
/// never a saved value.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
fn desktop_proxy_block(o: &crate::sysproxy::OwnerStatus) -> serde_json::Value {
    serde_json::json!({
        "backend": o.backend.map(|b| b.as_str()).unwrap_or("none"),
        "system": o.system.as_str(),
        "code": o.code.map(|c| c.as_str()),
        "recovered_at_start": o.recovered_at_start,
    })
}

/// The watcher (§4.3): every 2 s, or when a connect pokes it, read what
/// the engine does and let the owner set, hold or restore.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn start_proxy_watcher(state: &AppState) {
    start_proxy_watcher_observed(state, |_| {});
}

/// [`start_proxy_watcher`], with each tick's view handed to `observe`
/// (the tray, desktop packaging spec M1.2).
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn start_proxy_watcher_observed(
    state: &AppState,
    observe: impl Fn(crate::sysproxy::EngineView) + Send + 'static,
) {
    let engine = state.engine.clone();
    crate::sysproxy::spawn_watcher_observed(
        state.sysproxy.clone(),
        move || engine_view_now(&engine),
        observe,
    );
}

/// What the engine does now, from its diagnostics; Idle when unreadable.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn engine_view_now(engine: &crate::engine::Engine) -> crate::sysproxy::EngineView {
    engine
        .export_diagnostics()
        .ok()
        .and_then(|b| serde_json::from_str::<serde_json::Value>(&b).ok())
        .map(|v| crate::sysproxy::engine_view(&v))
        .unwrap_or(crate::sysproxy::EngineView::Idle)
}

/// The panic wipe's first step on desktop (§3.4): the system proxy put
/// back (or "direct"), the login entry removed, the connection stopped.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn sysproxy_for_wipe(state: &AppState) {
    let r = state.sysproxy.restore_for_wipe();
    log::info!("panic_wipe: system proxy: {r:?}");
    let _ = state.engine.set_tunnel_refresh(false);
    let _ = state.engine.clear_route();
}

pub fn diagnostics_explain(state: &AppState) -> Result<String> {
    state.engine.diagnostics_explain()
}

// -- D-2.1 -----------------------------------------------------------

pub fn route_summary(state: &AppState, route_id: &str) -> Result<String> {
    state.engine.route_summary(route_id)
}

pub fn available_routes(state: &AppState) -> Result<String> {
    state.engine.available_routes()
}

pub fn throughput_snapshot(state: &AppState) -> Result<String> {
    state.engine.throughput_snapshot()
}

pub fn panic_wipe(state: &AppState) -> Result<()> {
    state.engine.panic_wipe()
}

pub fn export_diagnostics(state: &AppState) -> Result<String> {
    let body = state.engine.export_diagnostics()?;
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    {
        if let Ok(serde_json::Value::Object(mut m)) = serde_json::from_str::<serde_json::Value>(&body) {
            m.insert("desktop_proxy".into(), desktop_proxy_block(&state.sysproxy.status()));
            return Ok(serde_json::Value::Object(m).to_string());
        }
    }
    Ok(body)
}

/// Phase 2B: set the V2.2 budget mode dial. Mode is one of
/// `lifeline`, `normal`, `bulk`. The 2D mode `lifeline-strict` is NOT
/// accepted at the engine_set_mode boundary in 2B and will return an
/// error from the engine.
pub fn set_mode(state: &AppState, mode: &str) -> Result<()> {
    state.engine.set_mode(mode)
}

/// Phase 2C: notify the engine that the device's active network has
/// changed. The `(kind, carrier, ssid)` tuple is hashed inside the
/// engine before any persistence, logging, or diagnostics — the raw
/// strings never leave this function frame. Returns the engine's
/// JSON status blob (`{network_id, mode, restored_routes, fresh}`).
///
/// `kind` must be one of `wifi`, `cell`, `eth`, `unknown`. `carrier`
/// and `ssid` may be empty depending on the kind.
pub fn network_changed(state: &AppState, kind: &str, carrier: &str, ssid: &str) -> Result<String> {
    state.engine.network_changed(kind, carrier, ssid)
}

/// Phase 2D: Toggle the engine's per-session bulk-capable opt-in
/// flag. Drives `engine_set_allow_bulk_capable` (NOT a release ABI
/// surface — the engine exposes a Go-level setter only). The flag
/// is cleared on engine_init and on session end; it survives
/// SetMode and engine_network_changed.
pub fn set_allow_bulk_capable(state: &AppState, allow: bool) -> Result<()> {
    state.engine.set_allow_bulk_capable(allow);
    Ok(())
}

pub fn pointer_rotation_status(state: &AppState) -> Result<String> {
    state.engine.pointer_rotation_status()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AddSubscriptionRequest {
    pub publisher_fingerprint: String,
    pub url: String,
    pub display_name: String,
}

pub fn subscription_add(state: &AppState, req: AddSubscriptionRequest) -> Result<String> {
    state
        .engine
        .subscription_add(&req.publisher_fingerprint, &req.url, &req.display_name)
}

pub fn subscription_refresh(
    state: &AppState,
    subscription_id: &str,
    timeout_ms: i32,
) -> Result<String> {
    state
        .engine
        .subscription_refresh(subscription_id, timeout_ms)
}

pub fn subscription_remove(state: &AppState, subscription_id: &str) -> Result<()> {
    state.engine.subscription_remove(subscription_id)
}

/// Hard-delete one imported route from the device store.
pub fn route_delete(state: &AppState, route_id: &str) -> Result<()> {
    state.engine.route_delete(route_id)
}

/// Hard-delete a publisher and all of its imported routes. Returns the
/// number of routes removed.
pub fn publisher_delete(state: &AppState, publisher_id: &str) -> Result<i32> {
    state.engine.publisher_delete(publisher_id)
}

/// Snapshot of every subscription known to the engine. Used by the
/// desktop Subscriptions screen on mount; without this the screen only
/// renders rows the user added this session, which the 1.5B handover
/// flagged as a known limitation.
pub fn subscription_list(state: &AppState) -> Result<String> {
    state.engine.subscription_list()
}


/// Phase 45 Part 4 (desktop convergence): ask the privileged
/// `daal-tun-helper` for a TUN fd over SCM_RIGHTS and hand it to the
/// in-process engine via `engine_set_tun_fd` — the desktop twin of
/// DaalVpnService's `setTunFd`. On success the engine owns the fd
/// (Phase 45 invariant 3) and a subsequent `set_route` starts the
/// singbox driver against it. This replaces the sidecar SOCKS
/// topology once desktop engine builds carry `-tags singbox`; until
/// then callers treat failure as non-fatal (the helper may not even
/// be installed).
#[cfg(target_os = "linux")]
pub fn deliver_tun_fd(state: &AppState, iface_name: &str) -> Result<String> {
    let (fd, _detail) =
        crate::tun_helper::unix::open_fd(iface_name, Duration::from_secs(5))?;
    match state.engine.set_tun_fd(fd) {
        Ok(resp) => Ok(resp),
        Err(e) => {
            // Handoff failed — ownership never transferred; close our copy.
            let _ = nix::unistd::close(fd);
            Err(e)
        }
    }
}

/// Symmetric teardown: detach the engine from the TUN fd (the engine
/// closes its copy).
#[cfg(target_os = "linux")]
pub fn clear_tun_fd(state: &AppState) -> Result<String> {
    state.engine.clear_tun_fd()
}

/// 2-second-tick heartbeat the GUI calls from a background timer.
/// Returns the current healthy flag.
pub fn heartbeat_tick(state: &AppState) -> bool {
    state.heartbeat.check_once(&state.engine);
    state.heartbeat.is_healthy()
}

// ---- v0.2.x — full plumbing wrappers ------------------------------

pub fn apply_cooldown(state: &AppState, route_id: &str, seconds: i32) -> Result<()> {
    state.engine.apply_cooldown(route_id, seconds)
}

pub fn lifecycle_event(state: &AppState, token: &str) -> Result<()> {
    state.engine.lifecycle_event(token)
}

pub fn probe_udp(state: &AppState, timeout_ms: i32) -> i32 {
    state.engine.probe_udp(timeout_ms)
}
pub fn probe_dns(state: &AppState, timeout_ms: i32) -> i32 {
    state.engine.probe_dns(timeout_ms)
}
pub fn probe_tcp443(state: &AppState, timeout_ms: i32) -> i32 {
    state.engine.probe_tcp443(timeout_ms)
}

pub fn scheduler_status(state: &AppState) -> Result<String> {
    state.engine.scheduler_status()
}

/// Gap 4-recipient: drive one scheduler tick. The Tauri shell calls
/// this on a 60 s background timer (see `src-tauri/src/lib.rs`
/// `setup()`) so per-row subscription cadence in `scheduler.Plan`
/// actually fires while the GUI is running.
pub fn scheduler_tick(state: &AppState) -> Result<()> {
    state.engine.scheduler_tick()
}
pub fn stats_redacted(state: &AppState) -> Result<String> {
    state.engine.stats_redacted()
}

// ---- network test (engine_field_probe_*) ------------------------------
//
// specs/field-probe-v2.md. A library without the calls is an error the
// page can tell apart (EngineSymbol naming the call): it then does not
// offer the test.

fn field_probe_missing(call: &str) -> DesktopError {
    DesktopError::EngineSymbol(format!("{call}: not in this engine library"))
}

/// Look for a newer signed relay file now (the "check for a new
/// address" action). `relay_pack_id` "" means every held file.
pub fn relaypack_refresh(state: &AppState, relay_pack_id: &str) -> Result<String> {
    let body = state
        .engine
        .relaypack_refresh(relay_pack_id)?
        .ok_or_else(|| field_probe_missing("engine_relaypack_refresh"))?;
    // F14: the outcome of each check is one log line (a failure is
    // logged by cmdlog::result as for every command).
    log::info!("{}", crate::cmdlog::refresh_line(&body));
    Ok(body)
}

/// "Connect with this file": arm the next automatic connect to choose
/// only among these routes. Returns how many of them the store holds.
/// An engine without the call is an error the page can tell apart: it
/// then connects automatically over every route.
pub fn set_auto_scope(state: &AppState, route_ids: &[String]) -> Result<i32> {
    state
        .engine
        .set_auto_scope(route_ids)?
        .ok_or_else(|| field_probe_missing("engine_set_auto_scope"))
}

/// Optional add-ons, standby address: the recipient's "I was sent a
/// code" field. Checks the typed key against the signed commitment and
/// keeps it when it matches (`Engine::standby_key`).
pub fn standby_key(state: &AppState, relay_pack_id: &str, key: &str) -> Result<String> {
    state
        .engine
        .standby_key(relay_pack_id, key)?
        .ok_or_else(|| field_probe_missing("engine_standby_key"))
}

/// "Check all routes": `start` true checks every route of the file now
/// (side instances, two at a time); false reads how far that is.
pub fn survey_routes(state: &AppState, start: bool) -> Result<String> {
    state
        .engine
        .survey_routes(start)?
        .ok_or_else(|| field_probe_missing("engine_survey_routes"))
}

pub fn field_probe_start(state: &AppState, opts_json: &str) -> Result<String> {
    state
        .engine
        .field_probe_start(opts_json)?
        .ok_or_else(|| field_probe_missing("engine_field_probe_start"))
}

pub fn field_probe_status(state: &AppState) -> Result<String> {
    state
        .engine
        .field_probe_status()?
        .ok_or_else(|| field_probe_missing("engine_field_probe_status"))
}

pub fn field_probe_cancel(state: &AppState, reason: &str) -> Result<bool> {
    state
        .engine
        .field_probe_cancel(reason)?
        .ok_or_else(|| field_probe_missing("engine_field_probe_cancel"))
}

/// The page never chooses where a file goes: only its note and which
/// kept result to seal cross over. The file is always a share
/// (`transient`), written by the engine inside its own state directory
/// (`<state_dir>/fieldprobe-out/`, removed by discard, shutdown and panic
/// wipe); a "save to file" is the shell's own dialog copying it out.
pub fn field_probe_seal(state: &AppState, opts_json: &str) -> Result<String> {
    let v: serde_json::Value = serde_json::from_str(opts_json).unwrap_or(serde_json::Value::Null);
    let text = |k: &str| v.get(k).and_then(|x| x.as_str()).unwrap_or("").to_string();
    let opts = serde_json::json!({
        "notes": text("notes"),
        "net_kind": text("net_kind"),
        "transient": true,
    })
    .to_string();
    state
        .engine
        .field_probe_seal(&opts)?
        .ok_or_else(|| field_probe_missing("engine_field_probe_seal"))
}

pub fn field_probe_discard(state: &AppState) -> Result<i32> {
    state
        .engine
        .field_probe_discard()?
        .ok_or_else(|| field_probe_missing("engine_field_probe_discard"))
}

// ---- field test (specs/field-test-v1.md §11.1, §11.4) ----------------

/// Test mode on this phone: `{"compiled","on","until","queued","sent",
/// "last_sent","last_try","build"}` (`{"compiled":false,"on":false}` from
/// a release engine). The page shows its marker and queue line from it.
pub fn fieldtest_status(state: &AppState) -> Result<String> {
    state
        .engine
        .fieldtest_status()?
        .ok_or_else(|| field_probe_missing("engine_fieldtest_status"))
}

/// "Copy a report" in test mode: build, seal and queue a report
/// (trigger `person`) and answer its armored text, or a refusal word.
/// One engine call (it queues); the caller runs it off the UI thread.
pub fn fieldtest_report(state: &AppState) -> Result<String> {
    state
        .engine
        .fieldtest_report()?
        .ok_or_else(|| field_probe_missing("engine_fieldtest_report"))
}


pub fn set_route_budget(state: &AppState, route_id: &str, budget_tag: &str) -> Result<String> {
    state.engine.set_route_budget(route_id, budget_tag)
}

pub fn set_auto_promotion(state: &AppState, enabled: bool) {
    state.engine.set_auto_promotion(enabled);
}
// The experimental-families gate is read by automatic connect
// (core/abi/connect_auto.go: RankWithExperimentalGate), so the
// developer switch stays (SETTINGS-dead review).
pub fn set_experimental_families_enabled(state: &AppState, enabled: bool) -> Result<()> {
    state.engine.set_experimental_families_enabled(enabled)
}

// The pointer layer is retired (LAD-3B, wave 1): no shell road leads to
// install_seeds or refresh any more. engine.rs still names both exports,
// so the ABI is unchanged.
pub fn bootstrap_status(state: &AppState) -> Result<String> {
    state.engine.bootstrap_status()
}

pub fn uri_detect(state: &AppState, text: &str) -> Result<String> {
    state.engine.uri_detect(text)
}
pub fn uri_import(state: &AppState, raw_uri: &str) -> Result<String> {
    state.engine.uri_import(raw_uri)
}

pub fn loaded_wasm_modules(state: &AppState) -> Result<String> {
    state.engine.loaded_wasm_modules()
}
pub fn wasm_kill_switch_pubkey(state: &AppState) -> Result<String> {
    state.engine.wasm_kill_switch_pubkey()
}

/// Shorter alias for tests.
pub(crate) fn _heartbeat_unused(_d: Duration) {}

/// Re-export so tests can construct an Engine in isolation.
pub use crate::engine::Engine as RawEngine;

#[cfg(test)]
mod auto_connect_tests {
    use super::auto_connected;

    /// Tunnelled refresh is turned on after an automatic connect only
    /// when the engine says a route is up; anything else leaves it
    /// fail-closed.
    #[test]
    fn refresh_follows_only_a_connected_answer() {
        assert!(auto_connected(r#"{"connected":true,"route_id":"r2","verdict":"moved_on"}"#));
        assert!(!auto_connected(r#"{"connected":false,"verdict":"network_down"}"#));
        assert!(!auto_connected(r#"{"verdict":"all_failed"}"#));
        assert!(!auto_connected(r#"{"connected":"yes"}"#));
        assert!(!auto_connected("not json"));
        assert!(!auto_connected(""));
    }
}

#[cfg(test)]
mod preview_tests {
    use super::previewed;

    /// The preview shows the key's real check words, the ones the engine
    /// and the publisher's screen show, never invented ones (RS1).
    #[test]
    fn preview_shows_the_real_check_words() {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../bundle-rs/tests/fixtures/valid-v1.sbp");
        let sbp = bundle_rs::parse_sbp(&std::fs::read(path).unwrap()).unwrap();
        let p = previewed(&sbp);
        let mut pub_key = [0u8; 32];
        pub_key.copy_from_slice(&sbp.publisher_pub);
        let w = bundle_rs::checkwords::for_public_key(&pub_key).unwrap();
        assert_eq!(p.fingerprint_en, w.en.join("-"));
        assert_eq!(p.fingerprint_fa, w.fa.join("-"));
        for word in ["alpha", "bravo", "charlie", "delta"] {
            assert!(!p.fingerprint_en.split('-').any(|x| x == word));
        }
    }
}

#[cfg(test)]
mod fieldtest_missing_tests {
    use super::field_probe_missing;

    /// An engine library without the field-test exports answers a clear
    /// error that names the call, not a bare return code.
    #[test]
    fn a_missing_symbol_names_the_call() {
        for call in ["engine_fieldtest_status", "engine_fieldtest_report"] {
            let e = field_probe_missing(call).to_string();
            assert!(e.contains(call), "{e}");
            assert!(e.contains("not in this engine library"), "{e}");
        }
    }
}

#[cfg(all(test, not(any(target_os = "android", target_os = "ios"))))]
mod proxy_mode_tests {
    use super::*;
    use crate::sysproxy::{BackendKind, Code, Listen, OwnerStatus, System};

    #[test]
    fn an_on_answer_gives_the_address() {
        let (l, moved) = read_proxy_on(Some(
            r#"{"result":"ok","capable":true,"enabled":true,"listen":"127.0.0.1:23456","port_moved":true}"#,
        ))
        .unwrap();
        assert_eq!(l, Listen { port: 23456 });
        assert!(moved);
    }

    #[test]
    fn no_proxy_mode_and_a_missing_call_are_refused_like_the_stub() {
        for body in [None, Some(r#"{"result":"no_proxy_mode","capable":false,"enabled":false,"listen":""}"#)] {
            let e = read_proxy_on(body).unwrap_err();
            assert!(is_no_data_plane(&e), "{e}");
            assert!(e.to_string().contains("result=no_data_plane"), "{e}");
        }
        let e = read_proxy_on(Some(r#"{"result":"busy","capable":true}"#)).unwrap_err();
        assert!(!is_no_data_plane(&e));
        assert!(e.to_string().contains("result=busy"), "{e}");
        // An address that is not loopback is never used.
        let e = read_proxy_on(Some(r#"{"result":"ok","listen":"0.0.0.0:23456"}"#)).unwrap_err();
        assert!(e.to_string().contains("bad_listen"), "{e}");
    }

    #[test]
    fn status_shape() {
        let o = OwnerStatus {
            system: System::NotSet,
            backend: Some(BackendKind::Gnome),
            code: Some(Code::ReadbackMismatch),
            recovered_at_start: true,
        };
        let pm: serde_json::Value =
            serde_json::from_str(r#"{"capable":true,"enabled":true,"listen":"127.0.0.1:23456"}"#).unwrap();
        let v = proxy_status_json(Some(&pm), &o);
        assert_eq!(
            v,
            serde_json::json!({"mode":"proxy","capable":true,"listen":"127.0.0.1:23456",
                "system":"not_set","backend":"gnome","code":"readback_mismatch"})
        );
        let off = OwnerStatus { system: System::Off, backend: None, code: None, recovered_at_start: false };
        let v = proxy_status_json(None, &off);
        assert_eq!(v, serde_json::json!({"mode":"proxy","capable":false,"listen":"","system":"off","backend":"none"}));
        let d = desktop_proxy_block(&o);
        assert_eq!(
            d,
            serde_json::json!({"backend":"gnome","system":"not_set","code":"readback_mismatch","recovered_at_start":true})
        );
    }
}
