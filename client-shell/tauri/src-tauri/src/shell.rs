//! The desktop shell's own behaviour (desktop packaging spec M1): one
//! instance per user, Close hides and Quit quits, the tray, start at
//! login, the reconnect wish, the lazy window at a `--hidden` start, the
//! control channel and the Linux launchers. Tauri glue only; the rules
//! live in daal-desktop-core (`ui_life`, `connect_wish`, `shell_prefs`,
//! `shell_tray`, `autostart`, `launcher`) and daal-host (`instance`,
//! `ipc`), where they are tested.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Mutex, OnceLock};
use std::time::Duration;

use daal_desktop_core::commands::{self as cmd, ConnectRequest};
use daal_desktop_core::connect_wish::{self, Attempt, Event, ReplayEnd, ReplayEnv, Way};
use daal_desktop_core::shell_i18n::{self, Key};
use daal_desktop_core::shell_prefs::{self, Locale, ShellPrefs};
use daal_desktop_core::state::AppState;
use daal_desktop_core::sysproxy::EngineView;
use daal_desktop_core::{autostart, cmdlog, ui_life};
use daal_host::instance;
use daal_host::ipc::{self, proto::code, proto::Cmd, CmdError};
use tauri::{AppHandle, Emitter, Manager};

use crate::tray;

/// The page re-reads the connection at once when this fires (M1.2).
pub const CONN_CHANGED_EVENT: &str = "daal://conn-changed";

/// `daal-desktop --quit`: the running Daal is busy with publisher work.
pub const EXIT_BUSY: i32 = 9;
/// `daal-desktop --quit` / a second start: Daal runs but did not answer.
pub const EXIT_NO_ANSWER: i32 = 1;

// ---- the start (D7) --------------------------------------------------

/// The flags the GUI program reads.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Args {
    /// Put back a system proxy a crash left set, then exit (the login
    /// entry and uninstallers).
    pub restore_proxy: bool,
    /// Ask the running Daal to quit (the installer, M4.6).
    pub quit: bool,
    /// Started at login: no window unless one is needed (D10).
    pub hidden: bool,
}

impl Args {
    pub fn parse<I: IntoIterator<Item = String>>(argv: I) -> Args {
        let mut a = Args::default();
        for s in argv.into_iter().skip(1) {
            match s.as_str() {
                "--restore-proxy" => a.restore_proxy = true,
                "--quit" => a.quit = true,
                "--hidden" => a.hidden = true,
                _ => {}
            }
        }
        a
    }
}

static ARGS: OnceLock<Args> = OnceLock::new();

/// Held for the life of the process once it is the instance.
static INSTANCE: OnceLock<instance::Guard> = OnceLock::new();

/// D7 steps 1-3, at the very top of desktop `run()`. Returns only in the
/// process that is to be the instance; every other start exits here,
/// before the system proxy's owner or the engine exist.
pub fn claim_instance(state_dir: &Path) {
    let a = Args::parse(std::env::args());
    if a.restore_proxy {
        // 0 only when nothing of Daal's is left set: the uninstaller
        // deletes the restore-at-logon entry on 0 alone (M4.6).
        std::process::exit(daal_desktop_core::sysproxy::restore_for_exit(state_dir));
    }
    match instance::acquire(state_dir) {
        Ok(instance::Acquire::Primary(guard)) => {
            if a.quit {
                // No Daal runs: nothing to quit, nothing started.
                std::process::exit(0);
            }
            let _ = INSTANCE.set(guard);
        }
        Ok(instance::Acquire::Secondary) => std::process::exit(forward(state_dir, &a, true)),
        Err(e) => {
            // Cannot tell: run as before the lock existed.
            log::warn!("instance lock not taken ({:?}); starting anyway", e.kind());
            if a.quit {
                std::process::exit(forward(state_dir, &a, false));
            }
        }
    }
    let _ = ARGS.set(a);
}

pub fn args() -> &'static Args {
    ARGS.get_or_init(Args::default)
}

/// The path a second start hands over: absolute and canonical, so the
/// first instance (another working directory) finds the same file.
fn forwarded_file() -> Option<String> {
    let p = crate::opened::arg_file(std::env::args())?;
    let c = std::fs::canonicalize(p).ok()?;
    let s = c.to_str()?.to_string();
    #[cfg(windows)]
    let s = match s.strip_prefix(r"\\?\") {
        Some(rest) if !rest.starts_with("UNC\\") => rest.to_string(),
        _ => s,
    };
    Some(s)
}

/// A second start: hand the request to the first, then exit with its
/// code. `lock_held`: the instance lock said another Daal runs (so "no
/// listener" means it did not answer, not that none runs).
fn forward(state_dir: &Path, a: &Args, lock_held: bool) -> i32 {
    if a.quit {
        // The answer comes after the first instance put the system proxy
        // back, so wait for it (a disconnect takes about a second).
        return match ipc::request(state_dir, Cmd::Quit, ipc::CONNECT_RETRY, Some(Duration::from_secs(60))) {
            Ok(r) if r.ok => 0,
            Ok(r) if r.error_code() == Some(code::BUSY) => EXIT_BUSY,
            Err(ipc::ClientError::NotRunning) if !lock_held => 0,
            _ => EXIT_NO_ANSWER,
        };
    }
    let file = forwarded_file();
    if a.hidden && file.is_none() {
        // The login entry while Daal already runs: it stays in the tray.
        return 0;
    }
    #[cfg(windows)]
    ipc::windows::allow_foreground();
    let token = std::env::var("XDG_ACTIVATION_TOKEN").ok().filter(|t| !t.is_empty() && t.len() <= 512);
    // A file is never dropped while the first Daal is still starting; a
    // bare Show waits less (the first start shows its own window).
    let (req, retry) = match file {
        Some(path) => (Cmd::OpenFile { path, token }, ipc::CONNECT_RETRY),
        None => (Cmd::Show { token }, ipc::SHOW_RETRY),
    };
    match ipc::request(state_dir, req, retry, Some(Duration::from_secs(10))) {
        Ok(r) if r.ok => 0,
        _ => {
            eprintln!("daal-desktop: Daal is already running but did not answer");
            EXIT_NO_ANSWER
        }
    }
}

// ---- prefs and language ----------------------------------------------

/// Serialises the shell prefs file's read-modify-write.
static PREFS: Mutex<()> = Mutex::new(());

fn update_prefs(dir: &Path, f: impl FnOnce(&mut ShellPrefs)) {
    let _g = PREFS.lock().unwrap_or_else(|p| p.into_inner());
    if let Err(e) = shell_prefs::update(dir, f) {
        log::warn!("shell prefs not saved: {:?}", e.kind());
    }
}

static LOCALE: Mutex<Option<Locale>> = Mutex::new(None);

fn locale_now(dir: &Path) -> Locale {
    let mut l = LOCALE.lock().unwrap_or_else(|p| p.into_inner());
    *l.get_or_insert_with(|| shell_prefs::load(dir).locale.unwrap_or_else(shell_prefs::system_locale))
}

/// `set_shell_locale` (D15): the page's language, for the tray and the
/// first-close line.
pub fn set_locale(app: &AppHandle, tag: &str) {
    let l = Locale::from_tag(tag);
    *LOCALE.lock().unwrap_or_else(|p| p.into_inner()) = Some(l);
    let dir = state_dir(app);
    if shell_prefs::load(&dir).locale != Some(l) {
        update_prefs(&dir, |p| p.locale = Some(l));
    }
    tray::relabel(l);
}

fn state_dir(app: &AppHandle) -> PathBuf {
    app.state::<AppState>().state_dir.clone()
}

// ---- the window (D9, D10) --------------------------------------------

#[derive(Clone, Copy, PartialEq, Eq)]
enum Build {
    Shown,
    Hidden,
    Minimized,
}

/// One window is ever built, by whoever asks first.
static BUILDING: Mutex<()> = Mutex::new(());

fn ensure_window(app: &AppHandle, how: Build) -> Result<tauri::WebviewWindow, String> {
    let _g = BUILDING.lock().unwrap_or_else(|p| p.into_inner());
    if let Some(w) = app.get_webview_window("main") {
        return Ok(w);
    }
    let cfg = app
        .config()
        .app
        .windows
        .iter()
        .find(|w| w.label == "main")
        .cloned()
        .ok_or("no main window in the config")?;
    // Built hidden, fitted to its screen, then shown: a window taller
    // than the screen opened with its bottom under the taskbar.
    let w = tauri::WebviewWindowBuilder::from_config(app, &cfg)
        .map_err(|e| e.to_string())?
        .visible(false)
        .build()
        .map_err(|e| e.to_string())?;
    fit_to_screen(&w, (cfg.width, cfg.height), (cfg.min_width, cfg.min_height));
    match how {
        Build::Hidden => {}
        Build::Shown => {
            let _ = w.show();
        }
        Build::Minimized => {
            let _ = w.show();
            let _ = w.minimize();
        }
    }
    Ok(w)
}

/// Cuts the first window to its screen's work area (`ui_life::fit_window`);
/// leaves it alone when it fits or the screen is not known.
fn fit_to_screen(w: &tauri::WebviewWindow, size: (f64, f64), min: (Option<f64>, Option<f64>)) {
    let Some(m) = w.current_monitor().ok().flatten().or_else(|| w.primary_monitor().ok().flatten()) else {
        return;
    };
    let scale = m.scale_factor();
    let px = |logical: f64| (logical * scale).round().max(0.0) as u32;
    let (inner, outer) = match (w.inner_size(), w.outer_size()) {
        (Ok(i), Ok(o)) => (i, o),
        _ => return,
    };
    let frame = (
        outer.width.saturating_sub(inner.width).max(px(ui_life::FRAME_AT_LEAST.0)),
        outer.height.saturating_sub(inner.height).max(px(ui_life::FRAME_AT_LEAST.1)),
    );
    let wa = m.work_area();
    let area = ui_life::ScreenRect {
        x: wa.position.x,
        y: wa.position.y,
        width: wa.size.width,
        height: wa.size.height,
    };
    let want = (px(size.0), px(size.1));
    let least = (min.0.map(px).unwrap_or(0), min.1.map(px).unwrap_or(0));
    if let Some(f) = ui_life::fit_window(want, least, frame, area) {
        log::info!("window: fitted to a work area of {}x{}", area.width, area.height);
        let _ = w.set_min_size(Some(tauri::PhysicalSize::new(f.min_width, f.min_height)));
        let _ = w.set_size(tauri::PhysicalSize::new(f.width, f.height));
        let _ = w.set_position(tauri::PhysicalPosition::new(f.x, f.y));
    }
}

/// Show the window, making it first if a hidden start made none. Not
/// from the main thread's own handlers (a window build there can
/// deadlock on Windows): use [`show_window_later`] there.
pub fn show_window(app: &AppHandle, token: Option<String>) -> Result<(), String> {
    let w = ensure_window(app, Build::Shown)?;
    #[cfg(target_os = "linux")]
    if let Some(t) = token {
        // Wayland: lets the compositor raise a window that a click in
        // another program asked for.
        let w2 = w.clone();
        let _ = app.run_on_main_thread(move || {
            use gtk::prelude::GtkWindowExt;
            if let Ok(g) = w2.gtk_window() {
                g.set_startup_id(&t);
            }
        });
    }
    #[cfg(not(target_os = "linux"))]
    let _ = token;
    let _ = w.show();
    let _ = w.unminimize();
    let _ = w.set_focus();
    Ok(())
}

pub fn show_window_later(app: &AppHandle, token: Option<String>) {
    let h = app.clone();
    std::thread::spawn(move || {
        if let Err(e) = show_window(&h, token) {
            log::error!("window: not shown: {e}");
        }
    });
}

/// Linux: does a StatusNotifier host own its bus name right now? Asked
/// at each Close: the AppIndicator extension can be turned off any time.
#[cfg(target_os = "linux")]
fn status_notifier_host() -> bool {
    use gio::prelude::*;
    let Ok(bus) = gio::bus_get_sync(gio::BusType::Session, None::<&gio::Cancellable>) else {
        return false;
    };
    let args = ("org.kde.StatusNotifierWatcher",).to_variant();
    bus.call_sync(
        Some("org.freedesktop.DBus"),
        "/org/freedesktop/DBus",
        "org.freedesktop.DBus",
        "NameHasOwner",
        Some(&args),
        glib::VariantTy::new("(b)").ok(),
        gio::DBusCallFlags::NONE,
        1000,
        None::<&gio::Cancellable>,
    )
    .ok()
    .and_then(|v| v.get::<(bool,)>())
    .is_some_and(|(b,)| b)
}

/// A tray icon is there to come back from (D9).
fn tray_host() -> bool {
    if !tray::tray_ok() {
        return false;
    }
    #[cfg(target_os = "linux")]
    {
        status_notifier_host()
    }
    #[cfg(not(target_os = "linux"))]
    {
        true
    }
}

/// Close hides to the tray (M1.1). With no tray it quits, or minimizes
/// while publisher work runs (the window is where that work shows).
pub fn on_window_event(w: &tauri::Window, e: &tauri::WindowEvent) {
    if w.label() != "main" {
        return;
    }
    let tauri::WindowEvent::CloseRequested { api, .. } = e else { return };
    api.prevent_close();
    let app = w.app_handle();
    let dir = state_dir(app);
    let hint_shown = shell_prefs::load(&dir).close_hint_shown;
    match ui_life::close_action(tray_host(), hint_shown, ui_life::work_in_flight()) {
        ui_life::CloseAction::Quit => {
            // No tray to come back from and no Quit anywhere else
            // (vanilla GNOME): Close is the way out, as before M1.1.
            QUITTING.store(true, Ordering::SeqCst);
            // The Exit event puts the system proxy back (disconnect_for_exit).
            app.exit(0);
        }
        ui_life::CloseAction::Minimize => {
            let _ = w.minimize();
        }
        ui_life::CloseAction::Hide => {
            let _ = w.hide();
        }
        ui_life::CloseAction::HideWithHint => {
            update_prefs(&dir, |p| p.close_hint_shown = true);
            match app.get_webview_window("main") {
                Some(main) => first_close_hint(app, main, locale_now(&dir)),
                None => {
                    let _ = w.hide();
                }
            }
        }
    }
}

/// D17: once, a native message that Daal did not quit and where it went.
/// It sits over the window, which hides when the message is closed: the
/// person reads it where they were looking, and the message is plainly
/// Daal's (Windows: Daal's icon, no taskbar button of its own; the VM
/// showed an ownerless box with a generic icon after the window had
/// gone).
fn first_close_hint(app: &AppHandle, main: tauri::WebviewWindow, l: Locale) {
    let (title, text) = (shell_i18n::text(l, Key::AppName), shell_i18n::text(l, Key::StillRunning));
    #[cfg(windows)]
    {
        let _ = app;
        let owner = main.hwnd().ok().map(|h| h.0 as isize);
        // The message box blocks until it is closed: not on the main
        // thread, which runs the event loop this handler came from.
        std::thread::spawn(move || {
            crate::win_ui::message(owner, &title, &text, l == Locale::Fa);
            let _ = main.hide();
        });
    }
    #[cfg(not(windows))]
    {
        use tauri_plugin_dialog::DialogExt;
        app.dialog().message(text).title(title).parent(&main).show(move |_| {
            let _ = main.hide();
        });
    }
}

// ---- quit (M1.1) -----------------------------------------------------

/// Set once a Quit was accepted: the reconnect replay stops.
static QUITTING: AtomicBool = AtomicBool::new(false);

/// Tray Quit: not while publisher work runs (the window comes up
/// instead, where that work shows).
pub fn quit_from_tray(app: &AppHandle) {
    if !ui_life::quit_allowed(ui_life::work_in_flight()) {
        log::info!("quit: refused, publisher work in flight");
        show_window_later(app, None);
        return;
    }
    QUITTING.store(true, Ordering::SeqCst);
    // The Exit event puts the system proxy back (disconnect_for_exit).
    app.exit(0);
}

// ---- connecting and the wish (D13, D14, M1.5) ------------------------

/// Bumped by every connect or disconnect a person starts (page, tray,
/// control channel) and by a panic wipe: the replay stops when it moves.
static PERSON_GEN: AtomicU64 = AtomicU64::new(0);

fn person_acted() {
    PERSON_GEN.fetch_add(1, Ordering::SeqCst);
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

/// Tray Disconnect.
pub fn person_disconnect_now(app: &AppHandle) {
    let state = app.state::<AppState>();
    person_disconnect(&state.state_dir);
    if let Err(e) = cmd::disconnect(&state) {
        log::info!("tray disconnect: {}", cmdlog::scrub(&e.to_string()));
    }
}

enum Chosen {
    NoRoutes,
    Way(Way),
}

fn route_count(available_routes_json: &str) -> usize {
    serde_json::from_str::<serde_json::Value>(available_routes_json)
        .ok()
        .and_then(|v| v.get("routes").and_then(|r| r.as_array()).map(|a| a.len()))
        .unwrap_or(0)
}

/// `connect_default` (M1.5): the recorded route when it is still there,
/// else automatic.
fn choose_way(state: &AppState) -> Result<Chosen, String> {
    let routes = cmd::available_routes(state).map_err(|e| e.to_string())?;
    if route_count(&routes) == 0 {
        return Ok(Chosen::NoRoutes);
    }
    Ok(match connect_wish::load(&state.state_dir).way {
        Way::Route { route_id } if connect_wish::route_available(&routes, &route_id) => {
            Chosen::Way(Way::Route { route_id })
        }
        _ => Chosen::Way(Way::Auto),
    })
}

/// Connect `way`. Automatic answers the engine's own JSON; a route
/// answers `{"connected":true,"route_id":…}`.
fn run_way(state: &AppState, way: &Way) -> Result<serde_json::Value, String> {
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

fn attempt_of(v: &serde_json::Value) -> Attempt {
    connect_wish::auto_attempt(&v.to_string())
}

/// Tray Connect: the recorded way; with no routes at all, the window.
pub fn tray_connect(app: &AppHandle) {
    let state = app.state::<AppState>();
    match choose_way(&state) {
        Ok(Chosen::Way(way)) => {
            person_connect(&state.state_dir, way.clone());
            match run_way(&state, &way) {
                Ok(v) if matches!(attempt_of(&v), Attempt::Connected) => {}
                Ok(_) => log::info!("tray connect: nothing carried"),
                Err(e) => log::info!("tray connect: {}", cmdlog::scrub(&e)),
            }
        }
        Ok(Chosen::NoRoutes) | Err(_) => show_window_later(app, None),
    }
}

/// The replay of the wish at start (M1.5), on Android's cadence.
struct Replay {
    app: AppHandle,
    gen: u64,
}

impl ReplayEnv for Replay {
    fn interrupted(&self) -> bool {
        PERSON_GEN.load(Ordering::SeqCst) != self.gen || QUITTING.load(Ordering::SeqCst)
    }

    fn connect(&mut self) -> Attempt {
        let state = self.app.state::<AppState>();
        match choose_way(&state) {
            Ok(Chosen::NoRoutes) => Attempt::GaveUp("no_routes".into()),
            Ok(Chosen::Way(way)) => match run_way(&state, &way) {
                Ok(v) => attempt_of(&v),
                Err(_) => Attempt::NotYet,
            },
            Err(_) => Attempt::NotYet,
        }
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

fn start_replay(app: &AppHandle) {
    let state = app.state::<AppState>();
    if !connect_wish::load(&state.state_dir).want {
        return;
    }
    if state.engine.unavailable_reason().is_some() {
        log::info!("reconnect: skipped, the engine did not start");
        return;
    }
    let gen = PERSON_GEN.load(Ordering::SeqCst);
    let mut env = Replay { app: app.clone(), gen };
    let dir = state.state_dir.clone();
    let _ = std::thread::Builder::new().name("daal-reconnect".into()).spawn(move || {
        log::info!("reconnect: connecting as when Daal last ran");
        match connect_wish::replay(&mut env) {
            ReplayEnd::Connected => log::info!("reconnect: connected"),
            ReplayEnd::Interrupted => log::info!("reconnect: stopped"),
            ReplayEnd::GaveUp(v) => {
                log::info!("reconnect: gave up ({v})");
                // Only if no person connected or disconnected meanwhile:
                // they bump PERSON_GEN before they record, under the same
                // lock this check runs in.
                let still = || PERSON_GEN.load(Ordering::SeqCst) == gen;
                if let Err(e) = connect_wish::record_if(&dir, &Event::ReplayGaveUp, still) {
                    log::warn!("connect wish not saved: {:?}", e.kind());
                }
            }
        }
    });
}

// ---- the watcher's view: tray and page (M1.2) ------------------------

fn view_str(v: EngineView) -> &'static str {
    match v {
        EngineView::Carrying => "carrying",
        EngineView::Trying => "trying",
        EngineView::Idle => "idle",
    }
}

fn on_view(app: &AppHandle, dir: &Path, v: EngineView) {
    if tray::refresh(v, locale_now(dir)) {
        let _ = app.emit(CONN_CHANGED_EVENT, view_str(v));
    }
}

// ---- the control channel (M1.3) -------------------------------------

struct Control {
    app: AppHandle,
}

fn failed(e: impl std::fmt::Display) -> CmdError {
    CmdError::with(code::FAILED, cmdlog::scrub(&e.to_string()))
}

fn json_of(body: &str) -> serde_json::Value {
    serde_json::from_str(body).unwrap_or(serde_json::Value::Null)
}

/// A `.sbp` / `.sbpx` that exists, named by an absolute path.
fn openable(path: &str) -> bool {
    let p = Path::new(path);
    let lower = path.to_ascii_lowercase();
    p.is_absolute() && (lower.ends_with(".sbp") || lower.ends_with(".sbpx")) && p.is_file()
}

impl ipc::Handler for Control {
    fn handle(&self, c: Cmd) -> Result<serde_json::Value, CmdError> {
        let app = &self.app;
        let state = app.state::<AppState>();
        match c {
            Cmd::Show { token } => {
                show_window(app, token).map_err(failed)?;
                Ok(serde_json::json!({}))
            }
            Cmd::OpenFile { path, token } => {
                if !openable(&path) {
                    return Err(CmdError::new(code::BAD_REQUEST));
                }
                show_window(app, token).map_err(failed)?;
                crate::opened::offer_desktop_file(app, path);
                Ok(serde_json::json!({}))
            }
            Cmd::Status => {
                let wish = connect_wish::load(&state.state_dir);
                Ok(serde_json::json!({
                    "state": view_str(cmd::engine_view_now(&state.engine)),
                    "engine_ready": state.engine.is_ready(),
                    "want": wish.want,
                    "way": wish.way,
                    "proxy": cmd::proxy_status(&state).ok().map(|b| json_of(&b)),
                }))
            }
            Cmd::Connect { way, wait } => {
                let way = match way {
                    Some(w) => w,
                    None => match choose_way(&state).map_err(failed)? {
                        Chosen::Way(w) => w,
                        Chosen::NoRoutes => return Err(CmdError::new("no_routes")),
                    },
                };
                person_connect(&state.state_dir, way.clone());
                if wait {
                    run_way(&state, &way).map_err(failed)
                } else {
                    let h = app.clone();
                    std::thread::spawn(move || {
                        let st = h.state::<AppState>();
                        if let Err(e) = run_way(&st, &way) {
                            log::info!("ipc connect: {}", cmdlog::scrub(&e));
                        }
                    });
                    Ok(serde_json::json!({ "started": true }))
                }
            }
            Cmd::Disconnect => {
                person_disconnect(&state.state_dir);
                cmd::disconnect(&state).map_err(failed)?;
                Ok(serde_json::json!({}))
            }
            Cmd::Quit => {
                if !ui_life::quit_allowed(ui_life::work_in_flight()) {
                    let _ = show_window(app, None);
                    return Err(CmdError::new(code::BUSY));
                }
                QUITTING.store(true, Ordering::SeqCst);
                // The proxy is back before the caller hears "ok".
                crate::disconnect_for_exit(app);
                Ok(serde_json::json!({}))
            }
            Cmd::Proxy => cmd::proxy_status(&state).map(|b| json_of(&b)).map_err(failed),
            Cmd::Routes => cmd::available_routes(&state).map(|b| json_of(&b)).map_err(failed),
            Cmd::Use { way } => {
                let w = connect_wish::record(&state.state_dir, &Event::UseWay(way)).map_err(failed)?;
                Ok(serde_json::json!({ "want": w.want, "way": w.way }))
            }
            // The headless `daal run` (M2) takes these; the GUI's page
            // shows a file and a trust prompt itself.
            Cmd::Import { .. } | Cmd::Trust { .. } => Err(CmdError::new(code::UNSUPPORTED)),
            Cmd::Version => serde_json::to_value(cmd::version_info(&state)).map_err(failed),
        }
    }

    fn after_answer(&self, c: &'static str, ok: bool) {
        if c == "quit" && ok {
            self.app.exit(0);
        }
    }
}

fn start_control(app: &AppHandle, dir: &Path) {
    let handler: std::sync::Arc<dyn ipc::Handler> = std::sync::Arc::new(Control { app: app.clone() });
    #[cfg(unix)]
    if INSTANCE.get().is_none() {
        // The lock could not be taken: a Daal that holds it may be
        // serving ctl.sock, and bind would unlink its socket.
        log::warn!("control channel: not started (no instance lock); a second start cannot reach this one");
        return;
    }
    #[cfg(unix)]
    match ipc::unix::bind(dir) {
        Ok(l) => ipc::unix::serve(l, handler),
        Err(e) => log::warn!("control channel: not started ({:?}); a second start cannot reach this one", e.kind()),
    }
    #[cfg(windows)]
    {
        let _ = dir;
        if let Err(e) = ipc::windows::serve(handler) {
            log::warn!(
                "control channel: not started (error {}); a second start cannot reach this one",
                e.raw_os_error().unwrap_or(0)
            );
        }
    }
}

// ---- start at login and launchers (M1.4, D12, D22) -------------------

#[cfg(target_os = "linux")]
const APPIMAGE_ICONS: [(u32, &[u8]); 4] = [
    (32, include_bytes!("../icons/32x32.png")),
    (128, include_bytes!("../icons/128x128.png")),
    (256, include_bytes!("../icons/128x128@2x.png")),
    (512, include_bytes!("../icons/512x512.png")),
];

/// Linux, release builds: the desktop shortcut once, and the AppImage's
/// own menu entry and icons (written once, kept up to date when the
/// file moves). Returns whether the "seeded" flag must now be set.
#[cfg(target_os = "linux")]
fn launchers_at_start(seeded: bool) -> bool {
    use daal_desktop_core::launcher;
    if !autostart::release_build() {
        return false;
    }
    let Some(exe) = autostart::entry_exe() else { return false };
    let appimage = std::env::var_os("APPIMAGE").map(PathBuf::from).filter(|p| p.is_absolute());
    if let (Some(img), Some(home)) = (appimage, launcher::DataHome::from_env()) {
        if !seeded && !home.menu_entry().exists() {
            if !launcher::integrate_appimage(&home, &img, &APPIMAGE_ICONS) {
                log::warn!("launcher: the menu entry was not written");
            }
        } else {
            launcher::heal_appimage(&home, &img);
        }
    }
    if !seeded {
        if let Some(desk) = launcher::desktop_dir_from_env() {
            if launcher::write_shortcut(&desk, &exe).is_some() {
                log::info!("launcher: desktop shortcut written");
            }
        }
    }
    !seeded
}

fn entries_at_start(dir: PathBuf) {
    let _ = std::thread::Builder::new().name("daal-entries".into()).spawn(move || {
        let prefs = shell_prefs::load(&dir);
        let mark_autostart = autostart::at_start(prefs.autostart_seeded);
        #[cfg(target_os = "linux")]
        let mark_launcher = launchers_at_start(prefs.launcher_seeded);
        #[cfg(not(target_os = "linux"))]
        let mark_launcher = false;
        if mark_autostart || mark_launcher {
            update_prefs(&dir, |p| {
                p.autostart_seeded |= mark_autostart;
                p.launcher_seeded |= mark_launcher;
            });
        }
    });
}

/// The panic wipe's shell part, before the state goes: the login entry
/// and every launcher Daal wrote are removed, and a running replay stops.
pub fn wipe_entries() {
    person_acted();
    autostart::remove();
    #[cfg(target_os = "linux")]
    {
        use daal_desktop_core::launcher;
        let sizes: Vec<u32> = APPIMAGE_ICONS.iter().map(|(s, _)| *s).collect();
        launcher::remove_all(
            launcher::desktop_dir_from_env().as_deref(),
            launcher::DataHome::from_env().as_ref(),
            &sizes,
        );
    }
}

/// After a wipe: a fresh prefs file that says "already seeded", so
/// neither the login entry nor a launcher comes back (owner decision:
/// off after a panic wipe). The language stays as it was.
pub fn after_wipe(state_dir: &Path) {
    let l = *LOCALE.lock().unwrap_or_else(|p| p.into_inner());
    let _g = PREFS.lock().unwrap_or_else(|p| p.into_inner());
    if let Err(e) = shell_prefs::save(state_dir, &shell_prefs::after_wipe(l)) {
        log::warn!("shell prefs not saved after the wipe: {:?}", e.kind());
    }
}

// ---- setup -----------------------------------------------------------

/// The desktop part of the app's setup, in the order the spec asks:
/// tray, watcher, control channel, window, entries, and only then the
/// replay (M1.5: a panic in the tray or the channel must not release a
/// proxy the replay just set).
pub fn setup(app: &AppHandle) {
    let state = app.state::<AppState>();
    let dir = state.state_dir.clone();
    let locale = locale_now(&dir);

    tray::build(app, cmd::engine_view_now(&state.engine), locale);

    let (h, d) = (app.clone(), dir.clone());
    cmd::start_proxy_watcher_observed(&state, move |v| on_view(&h, &d, v));

    start_control(app, &dir);

    let built = if args().hidden {
        match ui_life::hidden_start(tray_host(), daal_desktop_core::wipe::webview_pending(&dir)) {
            ui_life::HiddenStart::NoWindow => Ok(()),
            ui_life::HiddenStart::CreateHidden => ensure_window(app, Build::Hidden).map(|_| ()),
            ui_life::HiddenStart::CreateMinimized => ensure_window(app, Build::Minimized).map(|_| ()),
        }
    } else {
        ensure_window(app, Build::Shown).map(|_| ())
    };
    if let Err(e) = built {
        log::error!("window: not built: {e}");
    }

    entries_at_start(dir);
    start_replay(app);
}

/// The Settings switch's answer, for the page.
pub fn autostart_status() -> autostart::Status {
    autostart::status()
}

pub fn autostart_set(on: bool) -> Result<autostart::Status, String> {
    autostart::set(on)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn flags() {
        let a = Args::parse(["daal-desktop", "--hidden", "/x/a.sbp"].map(String::from));
        assert_eq!(a, Args { hidden: true, ..Args::default() });
        assert!(Args::parse(["d", "--quit"].map(String::from)).quit);
        assert!(Args::parse(["d", "--restore-proxy"].map(String::from)).restore_proxy);
        // argv[0] is never a flag.
        assert_eq!(Args::parse(["--quit"].map(String::from)), Args::default());
    }

    /// D10: the desktop configs repeat the whole window (Merge Patch
    /// replaces arrays) with `create: false`; Android's base has none.
    #[test]
    fn platform_configs_make_the_window_lazily() {
        let base: serde_json::Value = serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
        let mut want = base["app"]["windows"][0].clone();
        assert!(want.get("create").is_none(), "the base config is Android's too");
        want["create"] = serde_json::Value::Bool(false);
        for text in [include_str!("../tauri.linux.conf.json"), include_str!("../tauri.windows.conf.json")] {
            let c: serde_json::Value = serde_json::from_str(text).unwrap();
            assert_eq!(c["app"]["windows"], serde_json::json!([want.clone()]));
        }
    }

    #[test]
    fn routes_are_counted() {
        assert_eq!(route_count(r#"{"routes":[{"route_id":"a"},{"route_id":"b"}]}"#), 2);
        assert_eq!(route_count(r#"{"routes":[]}"#), 0);
        assert_eq!(route_count("not json"), 0);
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
