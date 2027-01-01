//! `daal run`: Daal without a window (desktop packaging spec M2.3). It
//! holds the instance lock as the window app would, runs the engine in
//! proxy mode and serves the same control channel, so every other `daal`
//! command talks to it. The system proxy is left alone unless
//! `--system-proxy`: programs use the loopback port it prints.
//!
//! Order at start, as the window app's (D7): the instance lock, the
//! system proxy's owner (which puts back a crash leftover), a wipe a
//! crash cut off, then the engine. (The spec lists the wipe first; doing
//! it under the lock keeps a second start from loading state a wipe is
//! removing.)

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use daal_desktop_core::commands as cmd;
use daal_desktop_core::connect_wish::{self, Event};
use daal_desktop_core::engine::Engine;
use daal_desktop_core::engine_boot::Bootable;
use daal_desktop_core::state::AppState;
use daal_desktop_core::wipe::AtStart;
use daal_desktop_core::{cmdlog, shell_prefs, sysproxy, ui_life};
use daal_host::control::{self, Control, Front, Mode};
use daal_host::import::ImportError;
use daal_host::instance::{self, Acquire};
use daal_host::ipc::{self, proto::code, CmdError};
use daal_wizard::commands::WizardCtx;

use crate::exit;
use crate::i18n::{t, Locale};

/// Set by a signal or an answered `quit`; the main loop ends on it.
static STOP: AtomicBool = AtomicBool::new(false);

#[derive(Clone, Copy, Debug, Default)]
pub struct Options {
    pub system_proxy: bool,
    /// `--connect` (Some(true)) / `--no-connect` (Some(false)); None:
    /// as the wish says.
    pub connect: Option<bool>,
}

/// `daal run`'s side of the shared commands.
struct Headless {
    state: AppState,
    staging: PathBuf,
    /// Built at the first sealed file only: the keyring is asked then.
    wizard: Mutex<Option<Arc<WizardCtx>>>,
    /// A wipe cut off before and not finished now: nothing of the
    /// operator database is opened.
    wipe_unfinished: bool,
}

impl Headless {
    fn wizard(&self) -> Result<Arc<WizardCtx>, ImportError> {
        let fail = |m: String| ImportError { code: String::new(), message: m };
        if self.wipe_unfinished {
            return Err(fail("an interrupted wipe could not be finished".into()));
        }
        let mut g = self.wizard.lock().unwrap_or_else(|p| p.into_inner());
        if let Some(c) = g.as_ref() {
            return Ok(c.clone());
        }
        let ctx = Arc::new(daal_host::wizard::desktop_ctx(&self.state.state_dir).map_err(fail)?);
        // Plaintext a crash left in staging (as the window app at start).
        let _ = daal_wizard::recipient_sbpx::sweep_stale(&ctx, 600);
        *g = Some(ctx.clone());
        Ok(ctx)
    }
}

impl Front for Headless {
    fn state(&self) -> &AppState {
        &self.state
    }

    fn mode(&self) -> Mode {
        Mode::Headless
    }

    fn show(&self, _token: Option<String>) -> Result<(), CmdError> {
        Err(CmdError::new(code::HEADLESS))
    }

    fn open_file(&self, _path: String, _token: Option<String>) -> Result<(), CmdError> {
        Err(CmdError::new(code::HEADLESS))
    }

    fn quit(&self) -> Result<(), CmdError> {
        if !ui_life::quit_allowed(ui_life::work_in_flight()) {
            return Err(CmdError::new(code::BUSY));
        }
        control::set_quitting();
        // The proxy is back before the caller hears "ok".
        if let Err(e) = cmd::disconnect(&self.state) {
            log::info!("quit: disconnect: {}", cmdlog::scrub(&e.to_string()));
        }
        Ok(())
    }

    fn exit_now(&self) {
        STOP.store(true, Ordering::SeqCst);
    }

    fn import(&self, b64: &str) -> Result<serde_json::Value, CmdError> {
        control::import_answer(&self.state, &self.staging, b64, || self.wizard())
    }

    fn trust(&self, fp: &str, decision: &str) -> Result<serde_json::Value, CmdError> {
        control::trust_answer(&self.state, fp, decision)
    }

    fn address(&self) -> Result<serde_json::Value, CmdError> {
        let ctx = self.wizard().map_err(|e| CmdError::with(code::FAILED, cmdlog::scrub(&e.message)))?;
        control::address_answer(&ctx)
    }
}

/// SIGTERM, SIGINT and SIGHUP set [`STOP`]; the main loop does the rest.
#[cfg(unix)]
fn on_signals() -> std::io::Result<()> {
    for sig in [libc::SIGTERM, libc::SIGINT, libc::SIGHUP] {
        // SAFETY: the action only stores to an atomic, which is
        // async-signal-safe; it allocates nothing and takes no lock.
        #[allow(unsafe_code)]
        unsafe {
            signal_hook_registry::register(sig, || STOP.store(true, Ordering::SeqCst))?;
        }
    }
    Ok(())
}

/// Windows has no `daal run` in v1 (D26); compile only.
#[cfg(not(unix))]
fn on_signals() -> std::io::Result<()> {
    Ok(())
}

/// A panic: put the system proxy back (as the window app does).
fn panic_hook() {
    let previous = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        if let Some(o) = sysproxy::installed() {
            o.restore_on_panic();
        }
        previous(info);
    }));
}

fn load_engine(state_dir: &Path) -> Arc<Engine> {
    let _ = std::fs::create_dir_all(state_dir);
    let engine = match daal_host::paths::locate_engine_lib(state_dir, None) {
        Some(p) => match Engine::load(&p) {
            Ok(e) => e,
            Err(e) => {
                log::error!("engine library did not load: {e}");
                Engine::unloaded(format!("engine load failed: {e}"))
            }
        },
        None => {
            log::error!("{}", daal_host::paths::NO_ENGINE);
            Engine::unloaded(daal_host::paths::NO_ENGINE.to_string())
        }
    };
    if engine.load_error().is_none() {
        if let Err(e) = Bootable::init(&*engine, state_dir) {
            log::error!("engine did not start: {e}");
        }
    }
    engine
}

fn now() -> i64 {
    std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH).map(|d| d.as_secs() as i64).unwrap_or(0)
}

pub fn run(opts: Options, l: Locale) -> i32 {
    let state_dir = daal_host::paths::default_state_dir();
    let _guard = match instance::acquire_for_start(&state_dir) {
        Ok(Acquire::Primary(g)) => g,
        Ok(Acquire::Secondary) => {
            eprintln!("{}", t(l, "cli.already_running"));
            return exit::ALREADY;
        }
        Err(e) => {
            log::error!("instance lock: {:?}", e.kind());
            return exit::ERROR;
        }
    };
    let _owner = sysproxy::global(&state_dir);
    panic_hook();

    let locale = shell_prefs::load(&state_dir).locale;
    let dir = state_dir.clone();
    let at = daal_host::boot::finish_interrupted_wipe(&state_dir, || {
        control::person_acted();
        daal_host::boot::wipe_entries();
        daal_host::boot::after_wipe_prefs(&dir, locale);
    });
    let wipe_unfinished = at == AtStart::Unfinished;

    let engine = load_engine(&state_dir);
    if let Some(why) = engine.unavailable_reason() {
        log::error!("engine not available; commands answer engine_unavailable: {why}");
    }
    let state = AppState::new(engine, state_dir.clone()).with_system_proxy(opts.system_proxy);
    let staging = control::staging_dir();
    let _ = daal_wizard::recipient_paste::sweep_stale_pastes(&staging, now(), 600);

    if let Err(e) = on_signals() {
        log::error!("signal handlers: {:?}", e.kind());
        return exit::ERROR;
    }
    let watched = state.clone();
    cmd::start_proxy_watcher_observed(&state, move |v| {
        control::on_tick(&watched, v);
    });
    {
        let st = state.clone();
        let _ = std::thread::Builder::new().name("daal-scheduler".into()).spawn(move || {
            std::thread::sleep(Duration::from_secs(5));
            loop {
                let _ = cmd::scheduler_tick(&st);
                std::thread::sleep(Duration::from_secs(60));
            }
        });
    }
    let front = Headless { state: state.clone(), staging, wizard: Mutex::new(None), wipe_unfinished };
    if let Err(e) = ipc::start(&state_dir, Arc::new(Control(front))) {
        log::error!("control channel did not start ({:?}); nothing could reach this Daal", e.kind());
        return exit::ERROR;
    }
    log::info!("running without a window; system proxy {}", if opts.system_proxy { "managed" } else { "left alone" });

    match opts.connect {
        Some(false) => {}
        Some(true) => {
            let way = connect_wish::load(&state_dir).way;
            if let Err(e) = connect_wish::record(&state_dir, &Event::PersonConnect(way)) {
                log::warn!("connect wish not saved: {:?}", e.kind());
            }
            start_replay(&state);
        }
        None => start_replay(&state),
    }

    serve_until_stopped(&state);

    // A signal or `quit`: the system proxy back, the wish kept.
    control::set_quitting();
    if let Err(e) = cmd::disconnect(&state) {
        log::info!("stop: disconnect: {}", cmdlog::scrub(&e.to_string()));
    }
    #[cfg(unix)]
    {
        let _ = std::fs::remove_file(ipc::unix::socket_path(&state_dir));
    }
    log::info!("stopped");
    exit::OK
}

fn start_replay(state: &AppState) {
    let st = state.clone();
    control::start_replay(&state.state_dir, state.engine.is_ready(), move || control::replay_attempt(&st));
}

/// Wait for a signal or `quit`; print `proxy 127.0.0.1:P` each time the
/// engine's local proxy is up on a new port.
fn serve_until_stopped(state: &AppState) {
    use std::io::Write;
    let mut last = String::new();
    let mut tick = 0u32;
    while !STOP.load(Ordering::SeqCst) {
        std::thread::sleep(Duration::from_millis(200));
        tick = tick.wrapping_add(1);
        if tick % 5 != 0 || !state.engine.is_ready() {
            continue;
        }
        let listen = cmd::proxy_status(state)
            .ok()
            .and_then(|b| serde_json::from_str::<serde_json::Value>(&b).ok())
            .and_then(|v| v["listen"].as_str().map(str::to_string))
            .unwrap_or_default();
        if !listen.is_empty() && listen != last {
            let mut o = std::io::stdout().lock();
            let _ = writeln!(o, "proxy {listen}");
            let _ = o.flush();
            last = listen;
        }
    }
}
