//! What the control channel's commands do (desktop packaging spec M1.3,
//! M2.2, M2.3), shared by the window app and the headless `daal run`, and
//! the reconnect wish both replay at start (D13, M1.5).
//!
//! The parts that differ live behind [`Front`]: the window app shows its
//! window and hands a file to its page; `daal run` has no window, so it
//! answers `headless` to those and imports and answers trust questions
//! itself through the one pipeline ([`crate::import`]).

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::Arc;
use std::time::Duration;

use daal_desktop_core::cmdlog;
use daal_desktop_core::commands::{self as cmd, ConnectRequest};
use daal_desktop_core::connect_wish::{self, Attempt, Event, ReplayEnd, ReplayEnv, Way};
use daal_desktop_core::state::AppState;
use daal_desktop_core::sysproxy::EngineView;

use crate::import::ImportError;
use crate::ipc::proto::{code, Cmd};
use crate::ipc::{CmdError, Handler};

// ---- who acted (D13) -------------------------------------------------

/// Bumped by every connect or disconnect a person starts (page, tray,
/// control channel) and by a panic wipe: a replay stops when it moves.
static PERSON_GEN: AtomicU64 = AtomicU64::new(0);

/// Set once a quit was accepted: a replay stops.
static QUITTING: AtomicBool = AtomicBool::new(false);

pub fn person_acted() {
    PERSON_GEN.fetch_add(1, Ordering::SeqCst);
}

pub fn set_quitting() {
    QUITTING.store(true, Ordering::SeqCst);
}

pub fn quitting() -> bool {
    QUITTING.load(Ordering::SeqCst)
}

/// A person connects this way: recorded, and any replay stops.
pub fn person_connect(state_dir: &Path, way: Way) {
    person_acted();
    if let Err(e) = connect_wish::record(state_dir, &Event::PersonConnect(way)) {
        log::warn!("connect wish not saved: {:?}", e.kind());
    }
}

/// A person disconnects: the wish is cleared, any replay stops.
pub fn person_disconnect(state_dir: &Path) {
    person_acted();
    if let Err(e) = connect_wish::record(state_dir, &Event::PersonDisconnect) {
        log::warn!("connect wish not saved: {:?}", e.kind());
    }
}

// ---- the way (D14, M1.5) ---------------------------------------------

pub enum Chosen {
    NoRoutes,
    Way(Way),
}

pub fn route_count(available_routes_json: &str) -> usize {
    serde_json::from_str::<serde_json::Value>(available_routes_json)
        .ok()
        .and_then(|v| v.get("routes").and_then(|r| r.as_array()).map(|a| a.len()))
        .unwrap_or(0)
}

/// `connect_default` (M1.5): the recorded route when it is still there,
/// else automatic.
pub fn choose_way(state: &AppState) -> Result<Chosen, String> {
    let routes = cmd::available_routes(state).map_err(|e| e.to_string())?;
    if route_count(&routes) == 0 {
        return Ok(Chosen::NoRoutes);
    }
    Ok(match connect_wish::load(&state.state_dir).way {
        Way::Route { route_id } if connect_wish::route_available(&routes, &route_id) => Chosen::Way(Way::Route { route_id }),
        _ => Chosen::Way(Way::Auto),
    })
}

/// Connect `way`. Automatic answers the engine's own JSON; a route
/// answers `{"connected":true,"route_id":…}`.
pub fn run_way(state: &AppState, way: &Way) -> Result<serde_json::Value, String> {
    // A connect started before a quit (the no-wait thread, the replay)
    // does not begin once the quit is under way.
    if quitting() {
        return Err("quitting".to_string());
    }
    match way {
        Way::Route { route_id } => {
            cmd::connect(state, ConnectRequest { route_id: route_id.clone() }).map_err(|e| e.to_string())?;
            Ok(serde_json::json!({ "connected": true, "route_id": route_id }))
        }
        Way::Auto => {
            let body = cmd::connect_auto(state).map_err(|e| e.to_string())?;
            serde_json::from_str(&body).map_err(|_| "unreadable answer".to_string())
        }
    }
}

pub fn attempt_of(v: &serde_json::Value) -> Attempt {
    connect_wish::auto_attempt(&v.to_string())
}

/// Does a waited connect's answer wait for the system proxy too? Only
/// when this Daal sets it (the window, `daal run --system-proxy`) and
/// the connect carried.
pub fn waits_for_system_proxy(manage_system_proxy: bool, v: &serde_json::Value) -> bool {
    manage_system_proxy && attempt_of(v) == Attempt::Connected
}

/// A waited connect that carried answers only once the watcher has set
/// the system proxy (or found it cannot), and says which: `daal connect`
/// used to answer "Connected" about 0.25 s before the GNOME proxy was
/// set (M5), so a script using the system proxy at once raced it.
fn with_system_proxy(state: &AppState, mut v: serde_json::Value) -> serde_json::Value {
    if waits_for_system_proxy(state.manage_system_proxy, &v) {
        let s = state.sysproxy.wait_settled(daal_desktop_core::sysproxy::SETTLE_WAIT);
        if let Some(o) = v.as_object_mut() {
            o.insert("system".into(), serde_json::Value::String(s.as_str().into()));
        }
    }
    v
}

// ---- the replay at start (M1.5) --------------------------------------

struct Replay<C> {
    gen: u64,
    connect: C,
}

impl<C: FnMut() -> Attempt> ReplayEnv for Replay<C> {
    fn interrupted(&self) -> bool {
        PERSON_GEN.load(Ordering::SeqCst) != self.gen || quitting()
    }

    fn connect(&mut self) -> Attempt {
        (self.connect)()
    }

    fn wait(&mut self, d: Duration) -> bool {
        let step = Duration::from_millis(250);
        let mut left = d;
        while !left.is_zero() {
            if self.interrupted() {
                return false;
            }
            let s = left.min(step);
            std::thread::sleep(s);
            left -= s;
        }
        !self.interrupted()
    }
}

/// One attempt of the replay with `state`: the recorded way.
pub fn replay_attempt(state: &AppState) -> Attempt {
    match choose_way(state) {
        Ok(Chosen::NoRoutes) => Attempt::GaveUp("no_routes".into()),
        Ok(Chosen::Way(way)) => match run_way(state, &way) {
            Ok(v) => attempt_of(&v),
            Err(_) => Attempt::NotYet,
        },
        Err(_) => Attempt::NotYet,
    }
}

/// Replay the wish on a thread of its own when it says "connected" and
/// the engine started. `connect` runs one attempt (it reaches the app's
/// state its own way).
pub fn start_replay(state_dir: &Path, engine_ready: bool, connect: impl FnMut() -> Attempt + Send + 'static) {
    if !connect_wish::load(state_dir).want {
        return;
    }
    if !engine_ready {
        log::info!("reconnect: skipped, the engine did not start");
        return;
    }
    let gen = PERSON_GEN.load(Ordering::SeqCst);
    let mut env = Replay { gen, connect };
    let dir = state_dir.to_path_buf();
    let _ = std::thread::Builder::new().name("daal-reconnect".into()).spawn(move || {
        log::info!("reconnect: connecting as when Daal last ran");
        match connect_wish::replay(&mut env) {
            ReplayEnd::Connected => log::info!("reconnect: connected"),
            ReplayEnd::Interrupted => log::info!("reconnect: stopped"),
            ReplayEnd::GaveUp(v) => {
                log::info!("reconnect: gave up ({v})");
                // Only if no person connected or disconnected meanwhile:
                // they bump PERSON_GEN before they record.
                let still = || PERSON_GEN.load(Ordering::SeqCst) == gen;
                if let Err(e) = connect_wish::record_if(&dir, &Event::ReplayGaveUp, still) {
                    log::warn!("connect wish not saved: {:?}", e.kind());
                }
            }
        }
    });
}

// ---- the hold after a loss -------------------------------------------

/// One thread retries at a time.
static RETRYING: AtomicBool = AtomicBool::new(false);

struct RetryingGuard;

impl Drop for RetryingGuard {
    fn drop(&mut self) {
        RETRYING.store(false, Ordering::SeqCst);
    }
}

/// Every watcher tick: when nothing runs any more and browsers are held
/// (`Owner::holding`), start the retries, so the hold can end by itself.
/// Returns what to show ([`shown_view`]).
pub fn on_tick(state: &AppState, v: EngineView) -> EngineView {
    let holding = state.sysproxy.holding();
    if holding && v == EngineView::Idle && !quitting() && !RETRYING.swap(true, Ordering::SeqCst) {
        let guard = RetryingGuard;
        let st = state.clone();
        let gen = PERSON_GEN.load(Ordering::SeqCst);
        let connect = move || {
            if !st.sysproxy.holding() {
                return Attempt::Connected; // nothing left to end
            }
            match cmd::engine_view_now(&st.engine) {
                EngineView::Carrying => Attempt::Connected,
                EngineView::Trying => Attempt::NotYet,
                // Every way, as the page's "Try again" does here, also when
                // the person had chosen one: a way that has just failed
                // is refused for minutes, and browsers are blocked.
                EngineView::Idle => run_way(&st, &Way::Auto).map_or(Attempt::NotYet, |v| attempt_of(&v)),
            }
        };
        let _ = std::thread::Builder::new().name("daal-retry".into()).spawn(move || {
            let _guard = guard;
            log::info!("reconnect: every way failed; browsers stay blocked while Daal tries again");
            let end = connect_wish::retry_while_held(&mut Replay { gen, connect });
            log::info!("reconnect: retries ended: {end:?}");
        });
    }
    shown_view(holding, v)
}

/// While browsers are held, Daal is on and trying again: the tray and
/// `daal status` say so, and the tray offers Disconnect, the only way to
/// have browsers go direct again.
pub fn shown_view(holding: bool, v: EngineView) -> EngineView {
    if holding && v == EngineView::Idle {
        EngineView::Trying
    } else {
        v
    }
}

// ---- answers ---------------------------------------------------------

pub fn view_str(v: EngineView) -> &'static str {
    match v {
        EngineView::Carrying => "carrying",
        EngineView::Trying => "trying",
        EngineView::Idle => "idle",
    }
}

/// Which program answers: the window app or `daal run`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Mode {
    Window,
    Headless,
}

impl Mode {
    pub fn as_str(self) -> &'static str {
        match self {
            Mode::Window => "window",
            Mode::Headless => "headless",
        }
    }
}

fn json_of(body: &str) -> serde_json::Value {
    serde_json::from_str(body).unwrap_or(serde_json::Value::Null)
}

/// `status` (M2.2): stable keys, never an address but the loopback port.
pub fn status_json(state: &AppState, mode: Mode) -> serde_json::Value {
    let wish = connect_wish::load(&state.state_dir);
    serde_json::json!({
        "mode": mode.as_str(),
        "state": view_str(shown_view(state.sysproxy.holding(), cmd::engine_view_now(&state.engine))),
        "engine_ready": state.engine.is_ready(),
        "want": wish.want,
        "way": wish.way,
        "proxy": cmd::proxy_status(state).ok().map(|b| json_of(&b)),
    })
}

/// `routes`: only what names a route (no relay addresses).
pub fn routes_json(available_routes_json: &str) -> serde_json::Value {
    let v = json_of(available_routes_json);
    let rows: Vec<serde_json::Value> = v
        .get("routes")
        .and_then(|r| r.as_array())
        .map(|a| {
            a.iter()
                .map(|r| {
                    let mut o = serde_json::Map::new();
                    for k in ["route_id", "publisher_name", "route_nickname", "family", "health_pct"] {
                        o.insert(k.into(), r.get(k).cloned().unwrap_or(serde_json::Value::Null));
                    }
                    serde_json::Value::Object(o)
                })
                .collect()
        })
        .unwrap_or_default();
    serde_json::json!({ "routes": rows })
}

/// The engine's trust decisions (abi.go ResolveTrustPrompt).
pub fn trust_decision(word: &str) -> Option<i32> {
    match word {
        "trust" => Some(0),
        "once" => Some(1),
        "cancel" => Some(2),
        "replace" => Some(3),
        _ => None,
    }
}

fn failed(e: impl std::fmt::Display) -> CmdError {
    CmdError::with(code::FAILED, cmdlog::scrub(&e.to_string()))
}

fn engine_off() -> CmdError {
    CmdError::new(code::ENGINE)
}

fn import_failed(e: ImportError) -> CmdError {
    if e.message.starts_with("engine_unavailable") {
        return engine_off();
    }
    let c = if e.code.is_empty() { code::FAILED.to_string() } else { e.code.clone() };
    CmdError { code: c, detail: Some(cmdlog::scrub(&e.message)) }
}

/// A trust answer for the pending prompt of `fp`. The engine answers an
/// empty body when nothing waits for that sender.
pub fn trust_answer(state: &AppState, fp: &str, decision: &str) -> Result<serde_json::Value, CmdError> {
    let d = trust_decision(decision).ok_or_else(|| CmdError::new(code::BAD_REQUEST))?;
    if fp.is_empty() || fp.len() > 256 {
        return Err(CmdError::new(code::BAD_REQUEST));
    }
    if !state.engine.is_ready() {
        return Err(engine_off());
    }
    let body = cmd::resolve_trust_prompt(state, fp, d).map_err(failed)?;
    if body.trim().is_empty() {
        return Err(CmdError::new(code::NO_PROMPT));
    }
    Ok(serde_json::json!({ "verdict": json_of(&body) }))
}

/// An `import` request's bytes through the one pipeline.
pub fn import_answer(
    state: &AppState,
    staging_dir: &Path,
    b64: &str,
    wizard: impl FnOnce() -> Result<Arc<daal_wizard::commands::WizardCtx>, ImportError>,
) -> Result<serde_json::Value, CmdError> {
    use base64::Engine as _;
    let bytes = zeroize::Zeroizing::new(
        base64::engine::general_purpose::STANDARD.decode(b64.as_bytes()).map_err(|_| CmdError::new(code::BAD_REQUEST))?,
    );
    if !state.engine.is_ready() {
        return Err(engine_off());
    }
    let verdict = crate::import::import_bytes(state, staging_dir, &bytes, wizard).map_err(import_failed)?;
    Ok(serde_json::json!({ "verdict": json_of(&verdict) }))
}

/// What differs between the window app and `daal run`.
pub trait Front: Send + Sync + 'static {
    fn state(&self) -> &AppState;
    fn mode(&self) -> Mode;
    /// Show the window. Headless: `headless`.
    fn show(&self, token: Option<String>) -> Result<(), CmdError>;
    /// Hand a file to the window's add sheet. Headless: `headless`.
    fn open_file(&self, path: String, token: Option<String>) -> Result<(), CmdError>;
    /// The normal exit, up to the point where the system proxy is back;
    /// `busy` while publisher work runs.
    fn quit(&self) -> Result<(), CmdError>;
    /// After `quit` was answered: end the process.
    fn exit_now(&self);
    /// Import a file's bytes. The window app: `window` (its page is the
    /// door, where the person sees the file and answers its questions).
    fn import(&self, b64: &str) -> Result<serde_json::Value, CmdError>;
    /// Answer a pending trust prompt. The window app: `window`.
    fn trust(&self, fp: &str, decision: &str) -> Result<serde_json::Value, CmdError>;
    /// A connect a person started here begins (the tray redraws, the
    /// page re-reads). Default: nothing.
    fn connect_started(&self) {}
    /// This computer's Daal address. The window app: `window` (its page
    /// shows it); `daal run`: [`address_answer`].
    fn address(&self) -> Result<serde_json::Value, CmdError> {
        Err(CmdError::new(code::WINDOW))
    }
}

/// The custody-locked code the import pipeline uses too (`daal` exit 6).
pub const ERR_CUSTODY_LOCKED: &str = "ErrCustodyLocked";

/// `address` for `daal run`: the Daal address, made at the first ask
/// (as the page's "Send my address" makes it). Its private half is kept
/// by the device custody, which on a box without a keyring is a session
/// passphrase nobody can type here: then no address is made or printed
/// (`ErrCustodyLocked`), because a file sealed to it could never be
/// opened on this computer.
pub fn address_answer(ctx: &daal_wizard::commands::WizardCtx) -> Result<serde_json::Value, CmdError> {
    use daal_wizard::recipient_identity::{self as ri, RecipientIdentityError};
    match ri::get_or_create(ctx) {
        Ok(s) => Ok(serde_json::json!({ "address": s.address, "fingerprint": s.fingerprint_hex })),
        Err(RecipientIdentityError::Locked) => Err(CmdError::new(ERR_CUSTODY_LOCKED)),
        Err(e) => Err(failed(e)),
    }
}

/// The channel's handler over a [`Front`].
pub struct Control<F: Front>(pub F);

/// A `.sbp` / `.sbpx` that exists, named by an absolute path.
pub fn openable(path: &str) -> bool {
    let p = Path::new(path);
    let lower = path.to_ascii_lowercase();
    p.is_absolute() && (lower.ends_with(".sbp") || lower.ends_with(".sbpx")) && p.is_file()
}

impl<F: Front> Handler for Control<F> {
    fn handle(&self, c: Cmd) -> Result<serde_json::Value, CmdError> {
        let f = &self.0;
        let state = f.state();
        match c {
            Cmd::Show { token } => {
                f.show(token)?;
                Ok(serde_json::json!({}))
            }
            Cmd::OpenFile { path, token } => {
                if f.mode() == Mode::Headless {
                    return Err(CmdError::new(code::HEADLESS));
                }
                if !openable(&path) {
                    return Err(CmdError::new(code::BAD_REQUEST));
                }
                f.open_file(path, token)?;
                Ok(serde_json::json!({}))
            }
            Cmd::Status => Ok(status_json(state, f.mode())),
            Cmd::Connect { way, wait } => {
                // Quitting: the last disconnect may already have put the
                // system proxy back; a connect now would set it again
                // just before the process ends.
                if quitting() {
                    return Err(CmdError::new(code::BUSY));
                }
                if !state.engine.is_ready() {
                    return Err(engine_off());
                }
                let way = match way {
                    Some(w) => w,
                    None => match choose_way(state).map_err(failed)? {
                        Chosen::Way(w) => w,
                        Chosen::NoRoutes => return Err(CmdError::new(code::NO_ROUTES)),
                    },
                };
                person_connect(&state.state_dir, way.clone());
                f.connect_started();
                if wait {
                    match run_way(state, &way) {
                        Ok(v) => Ok(with_system_proxy(state, v)),
                        // A named route that did not carry (or a connect a
                        // disconnect cancelled): nothing carried.
                        Err(e) if matches!(way, Way::Route { .. }) => Err(CmdError::with(code::NOT_CARRIED, cmdlog::scrub(&e))),
                        Err(e) => Err(failed(e)),
                    }
                } else {
                    let st = state.clone();
                    std::thread::spawn(move || {
                        if let Err(e) = run_way(&st, &way) {
                            log::info!("ipc connect: {}", cmdlog::scrub(&e));
                        }
                    });
                    Ok(serde_json::json!({ "started": true }))
                }
            }
            Cmd::Disconnect => {
                person_disconnect(&state.state_dir);
                // The system proxy goes back first in any case. An engine
                // that did not start carries nothing: then the wish
                // cleared is the whole answer.
                match cmd::disconnect(state) {
                    Err(e) if state.engine.is_ready() => return Err(failed(e)),
                    _ => {}
                }
                Ok(serde_json::json!({}))
            }
            Cmd::Quit => {
                f.quit()?;
                set_quitting();
                Ok(serde_json::json!({}))
            }
            Cmd::Proxy => cmd::proxy_status(state).map(|b| json_of(&b)).map_err(failed),
            Cmd::Routes => {
                if !state.engine.is_ready() {
                    return Err(engine_off());
                }
                cmd::available_routes(state).map(|b| routes_json(&b)).map_err(failed)
            }
            Cmd::Use { way } => {
                let w = connect_wish::record(&state.state_dir, &Event::UseWay(way)).map_err(failed)?;
                Ok(serde_json::json!({ "want": w.want, "way": w.way }))
            }
            // `b64` is zeroed when it drops, after the import.
            Cmd::Import { name: _, b64 } => f.import(b64.as_str()),
            Cmd::Trust { fp, decision } => f.trust(&fp, &decision),
            Cmd::Version => {
                let mut v = serde_json::to_value(cmd::version_info(state)).map_err(failed)?;
                v["mode"] = serde_json::Value::String(f.mode().as_str().into());
                Ok(v)
            }
            Cmd::Address => f.address(),
        }
    }

    fn after_answer(&self, c: &'static str, ok: bool) {
        if c == "quit" && ok {
            self.0.exit_now();
        }
    }
}

/// The staging folder a headless import writes to (the wizard's).
pub fn staging_dir() -> PathBuf {
    daal_wizard::staging::default_staging_dir()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn wizard_ctx(custody: Arc<dyn daal_wizard::device_custody::DeviceCustody>, dir: &Path) -> daal_wizard::commands::WizardCtx {
        daal_wizard::commands::WizardCtx {
            db: Arc::new(daal_wizard::operator_db::OperatorDb::open_in_memory().unwrap()),
            keystore: Arc::new(daal_wizard::keystore::Keystore::new_in_memory(dir)),
            staging_dir: dir.join("staging"),
            journal_dir: dir.join("journal"),
            cli: Arc::new(daal_wizard::cli_bridge::SubprocessRunner::new(Some(dir.join("no-daal-deploy")))),
            clock: Arc::new(|| 1_700_000_000),
            custody,
        }
    }

    /// `daal address` (M6): the address once made is the same at every
    /// ask; with no keyring (a session passphrase nobody can type) none
    /// is made and the custody-locked code answers.
    #[test]
    fn the_address_answer_is_made_once_or_refused_without_a_keyring() {
        use daal_wizard::device_custody::FileCustody;
        let d = tempfile::tempdir().unwrap();
        let ctx = wizard_ctx(Arc::new(FileCustody::static_test(d.path()).unwrap()), d.path());
        let a = address_answer(&ctx).unwrap();
        let addr = a["address"].as_str().unwrap().to_string();
        assert!(addr.starts_with("daal1"), "{addr}");
        assert_eq!(address_answer(&ctx).unwrap()["address"], addr.as_str());

        let d = tempfile::tempdir().unwrap();
        let ctx = wizard_ctx(Arc::new(FileCustody::session_passphrase(d.path()).unwrap()), d.path());
        let e = address_answer(&ctx).unwrap_err();
        assert_eq!(e.code, ERR_CUSTODY_LOCKED);
        assert!(ctx.db.get_recipient_identity().unwrap().is_none(), "no address made");
    }

    #[test]
    fn only_a_carried_connect_of_a_proxy_setting_daal_waits_for_the_setting() {
        let ok = serde_json::json!({ "connected": true, "route_id": "r1" });
        let auto_ok = serde_json::json!({ "connected": true, "verdict": "ok" });
        let failed = serde_json::json!({ "connected": false, "verdict": "all_failed" });
        assert!(waits_for_system_proxy(true, &ok));
        assert!(waits_for_system_proxy(true, &auto_ok));
        assert!(!waits_for_system_proxy(true, &failed), "nothing carried: nothing to set");
        assert!(!waits_for_system_proxy(false, &ok), "daal run without --system-proxy sets nothing");
    }

    #[test]
    fn a_hold_shows_as_trying_never_as_off() {
        use EngineView::*;
        assert_eq!(shown_view(true, Idle), Trying);
        assert_eq!(shown_view(false, Idle), Idle);
        for v in [Carrying, Trying] {
            assert_eq!((shown_view(true, v), shown_view(false, v)), (v, v));
        }
    }

    #[test]
    fn routes_are_counted() {
        assert_eq!(route_count(r#"{"routes":[{"route_id":"a"},{"route_id":"b"}]}"#), 2);
        assert_eq!(route_count(r#"{"routes":[]}"#), 0);
        assert_eq!(route_count("not json"), 0);
    }

    #[test]
    fn route_lists_carry_names_only() {
        let v = routes_json(r#"{"routes":[{"route_id":"r1","publisher_name":"Pars","route_nickname":"A","family":"naive","health_pct":90.5,"server":"203.0.113.9","endpoint":"x.example"}]}"#);
        let r = &v["routes"][0];
        assert_eq!(r["route_id"], "r1");
        assert_eq!(r["family"], "naive");
        assert!(r.get("server").is_none() && r.get("endpoint").is_none());
        assert_eq!(routes_json("junk"), serde_json::json!({"routes": []}));
    }

    #[test]
    fn trust_words_map_to_the_engine_decisions() {
        assert_eq!(trust_decision("trust"), Some(0));
        assert_eq!(trust_decision("once"), Some(1));
        assert_eq!(trust_decision("cancel"), Some(2));
        assert_eq!(trust_decision("replace"), Some(3));
        assert_eq!(trust_decision("yes"), None);
    }

    #[test]
    fn only_daal_files_by_absolute_path_are_opened() {
        let d = tempfile::tempdir().unwrap();
        let f = d.path().join("a.SBP");
        std::fs::write(&f, b"x").unwrap();
        assert!(openable(f.to_str().unwrap()));
        assert!(!openable("a.sbp"));
        assert!(!openable(d.path().join("missing.sbpx").to_str().unwrap()));
        let other = d.path().join("a.txt");
        std::fs::write(&other, b"x").unwrap();
        assert!(!openable(other.to_str().unwrap()));
    }
}
