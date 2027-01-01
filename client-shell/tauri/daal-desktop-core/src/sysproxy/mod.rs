//! The desktop's system proxy (specs/desktop-proxy-mode-v1.md §3, §4.3).
//!
//! In proxy mode the engine listens on `127.0.0.1:<port>` and Daal points
//! the OS system proxy at it, for HTTP and HTTPS only (never SOCKS: some
//! apps would then resolve names on the PC). This module owns that
//! setting:
//!
//! * **Save before change.** Every key the backend will write is read and
//!   kept in a marker (`<state_dir>/sysproxy-saved.json`) BEFORE the first
//!   write. Our own address is never saved as "previous" (a crash left
//!   it): the previous values then come from the existing marker, or are
//!   "direct".
//! * **Apply, then read back.** A backend that does not report our
//!   address afterwards is restored at once (`readback_mismatch`).
//! * **Restore, then read back.** Only then are the marker and the login
//!   entry deleted. A setting the person changed while Daal was on is
//!   left alone (only the marker goes).
//! * **One writer.** [`Owner`] is the only code that applies or restores,
//!   under one mutex, and it holds `<state_dir>/sysproxy.lock` for the
//!   life of the process: a second Daal that cannot take the lock never
//!   touches the setting.
//! * **The watcher** ([`decide`]) sets the proxy only once a route
//!   carries, and from then on keeps it until the person disconnects or
//!   Daal quits: when every way fails, browsers have no internet rather
//!   than going direct past Daal without a word.
//!
//! Logs carry the backend, the outcome and an error class, never a saved
//! value: a corporate proxy host is the person's data.
//!
//! Backends: GNOME (`gnome.rs`, gsettings through a [`gnome::Runner`],
//! faked in tests) and Windows (`windows.rs`, WinINet; its pure parts are
//! compiled and tested everywhere, the calls only on Windows). KDE and
//! the rest get `none`: the page shows the address to set by hand.
//!
//! Desktop only: the crate compiles this module off android/ios.

#![deny(unsafe_code)]

pub mod gnome;
pub mod marker;
pub mod windows;

use std::fs::File;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Condvar, Mutex, OnceLock};
use std::time::Duration;

use serde::{Deserialize, Serialize};

pub use marker::Marker;

/// The proxy's loopback address. The host is always 127.0.0.1: the
/// engine never binds anything else (§2.1).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Listen {
    pub port: u16,
}

pub const LOOPBACK: &str = "127.0.0.1";

impl Listen {
    /// `"127.0.0.1:P"` (the engine's `listen`), and nothing else.
    pub fn parse(s: &str) -> Option<Listen> {
        let port = s.strip_prefix("127.0.0.1:")?;
        if port.is_empty() || !port.bytes().all(|b| b.is_ascii_digit()) {
            return None;
        }
        let port: u16 = port.parse().ok()?;
        (port >= 1024).then_some(Listen { port })
    }
}

impl std::fmt::Display for Listen {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{LOOPBACK}:{}", self.port)
    }
}

/// The bypass list (§3.3): loopback and the LAN never go to the relay,
/// and `.ir` goes direct (Iranian sites refuse foreign addresses).
pub const BYPASS: [&str; 11] = [
    "localhost",
    "127.0.0.0/8",
    "::1",
    "10.0.0.0/8",
    "172.16.0.0/12",
    "192.168.0.0/16",
    "169.254.0.0/16",
    "fe80::/10",
    "fc00::/7",
    "*.local",
    "*.ir",
];

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum BackendKind {
    Gnome,
    Windows,
}

impl BackendKind {
    pub fn as_str(self) -> &'static str {
        match self {
            BackendKind::Gnome => "gnome",
            BackendKind::Windows => "windows",
        }
    }
}

/// What a backend's keys hold: read before a change, written back on
/// restore. Kept in the marker; never logged.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "backend", rename_all = "snake_case")]
pub enum Saved {
    Gnome(gnome::GnomeSaved),
    Windows(windows::WinSaved),
}

impl Saved {
    pub fn kind(&self) -> BackendKind {
        match self {
            Saved::Gnome(_) => BackendKind::Gnome,
            Saved::Windows(_) => BackendKind::Windows,
        }
    }

    /// Do these settings send HTTP to `l`?
    pub fn points_at(&self, l: Listen) -> bool {
        match self {
            Saved::Gnome(g) => g.points_at(l),
            Saved::Windows(w) => w.points_at(l),
        }
    }
}

/// A backend call failed. The class only; the tool's own words may name
/// a host and are not kept.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Fail;

/// One system's proxy setting.
pub trait Backend: Send {
    fn kind(&self) -> BackendKind;
    /// The current values of every key this backend writes.
    fn read(&mut self) -> Result<Saved, Fail>;
    /// Point HTTP and HTTPS at `l`, with the bypass list.
    fn write_ours(&mut self, l: Listen) -> Result<(), Fail>;
    /// Put `s` back.
    fn write_saved(&mut self, s: &Saved) -> Result<(), Fail>;
    /// No proxy at all: the last resort of a panic wipe.
    fn write_direct(&mut self) -> Result<(), Fail>;
    /// What "no proxy" looks like here: the "previous" values when there
    /// is nothing better to save.
    fn direct(&self) -> Saved;
}

/// Why the system proxy is not set (`proxy_status.code`).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Code {
    /// No backend on this desktop (KDE, XFCE, a bare window manager), or
    /// another Daal holds the setting.
    NoBackend,
    WriteFailed,
    ReadbackMismatch,
}

impl Code {
    pub fn as_str(self) -> &'static str {
        match self {
            Code::NoBackend => "no_backend",
            Code::WriteFailed => "write_failed",
            Code::ReadbackMismatch => "readback_mismatch",
        }
    }
}

/// What a restore did.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Restored {
    /// No marker: nothing of ours to undo.
    Nothing,
    /// The saved values are back (read back), marker and entry deleted.
    Restored,
    /// The setting no longer pointed at us (the person changed it):
    /// left alone, marker and entry deleted.
    LeftAlone,
    /// The write failed, or the readback still shows our address: the
    /// marker and the entry are KEPT, so the next start or login tries
    /// again.
    Failed,
    /// The marker names a backend this process cannot drive.
    NoBackend,
}

/// Where the state of this module lives.
#[derive(Clone, Debug)]
pub struct Paths {
    pub state_dir: PathBuf,
    /// The restore-at-login entry (Linux autostart), when there is one.
    pub login_entry: Option<PathBuf>,
    /// The program the login entry runs with `--restore-proxy`.
    pub exe: Option<PathBuf>,
    /// Windows: write the RunOnce value (windows.rs) as the login entry.
    /// Only the real paths of a Windows build set it; tests never touch
    /// the registry.
    pub run_once: bool,
}

impl Paths {
    /// The real paths for `state_dir`: `~/.config/autostart/` on Linux,
    /// `$APPIMAGE` (when set) or this executable.
    pub fn for_state_dir(state_dir: &Path) -> Paths {
        Paths {
            state_dir: state_dir.to_path_buf(),
            login_entry: gnome::login_entry_path(),
            exe: std::env::var_os("APPIMAGE")
                .map(PathBuf::from)
                .filter(|p| p.is_absolute())
                .or_else(|| std::env::current_exe().ok()),
            run_once: cfg!(windows),
        }
    }
}

fn now_s() -> u64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0)
}

/// Point the system proxy at `l` (§3.2). The marker is on disk before
/// the first write; a write that fails, or a readback that does not show
/// `l`, is restored at once.
pub fn apply(b: &mut dyn Backend, p: &Paths, l: Listen) -> Result<(), Code> {
    let cur = b.read().map_err(|_| Code::WriteFailed)?;
    let existing = match marker::read(&p.state_dir) {
        Ok(m) => m,
        Err(_) => None,
    };
    // Never save our own address as "previous": a crash left it. The
    // values from before it are in the marker, or there were none.
    let ours_now = cur.points_at(l)
        || existing
            .as_ref()
            .and_then(|m| Listen::parse(&m.our_listen))
            .is_some_and(|ol| cur.points_at(ol));
    let previous = if ours_now {
        match existing {
            Some(m) if m.saved.kind() == b.kind() => m.saved,
            _ => b.direct(),
        }
    } else {
        cur
    };
    let m = Marker::new(previous, l, now_s());
    if marker::write(&p.state_dir, &m).is_err() {
        // Nothing written: without the marker there is no way back.
        return Err(Code::WriteFailed);
    }
    write_login_entry(p, &m);
    if b.write_ours(l).is_err() {
        let r = undo(b, p, &m, l);
        log::warn!("sysproxy: {} write failed; restored={:?}", b.kind().as_str(), r);
        return Err(Code::WriteFailed);
    }
    match b.read() {
        Ok(rb) if rb.points_at(l) => Ok(()),
        _ => {
            let r = undo(b, p, &m, l);
            log::warn!("sysproxy: {} readback mismatch; restored={:?}", b.kind().as_str(), r);
            Err(Code::ReadbackMismatch)
        }
    }
}

/// An apply that did not take: write the saved values back whatever the
/// setting looks like now (a write that failed half way left some of
/// ours in place while not pointing at Daal), then read back.
fn undo(b: &mut dyn Backend, p: &Paths, m: &Marker, l: Listen) -> Restored {
    let _ = b.write_saved(&m.saved);
    match b.read() {
        Ok(rb) if !rb.points_at(l) => {
            marker::remove(&p.state_dir);
            remove_login_entry(p);
            Restored::Restored
        }
        _ => Restored::Failed,
    }
}

/// Put back what the marker saved (§3.2). Idempotent.
pub fn restore(b: &mut dyn Backend, p: &Paths) -> Restored {
    let m = match marker::read(&p.state_dir) {
        Ok(Some(m)) => m,
        Ok(None) => {
            remove_login_entry(p);
            return Restored::Nothing;
        }
        Err(_) => {
            // A marker that cannot be read cannot be used: without it
            // there is no "previous", and a later restore would read the
            // same bytes. Set aside, and say so.
            log::warn!("sysproxy: the saved-settings marker is unreadable; removed");
            marker::remove(&p.state_dir);
            remove_login_entry(p);
            return Restored::Failed;
        }
    };
    if m.saved.kind() != b.kind() {
        return Restored::NoBackend;
    }
    let ours = match Listen::parse(&m.our_listen) {
        Some(l) => l,
        None => {
            marker::remove(&p.state_dir);
            remove_login_entry(p);
            return Restored::Failed;
        }
    };
    let cur = match b.read() {
        Ok(c) => c,
        Err(_) => return Restored::Failed,
    };
    if !cur.points_at(ours) {
        // The person changed it while Daal was on: theirs now.
        marker::remove(&p.state_dir);
        remove_login_entry(p);
        return Restored::LeftAlone;
    }
    if b.write_saved(&m.saved).is_err() {
        return Restored::Failed;
    }
    match b.read() {
        Ok(rb) if !rb.points_at(ours) => {
            marker::remove(&p.state_dir);
            remove_login_entry(p);
            Restored::Restored
        }
        _ => Restored::Failed,
    }
}

/// Write the restore-at-login entry for this marker. `true` when it was
/// written; `false` when it was not (no entry of this kind here, a path
/// it cannot hold, a failed write).
fn write_login_entry(p: &Paths, m: &Marker) -> bool {
    if let Saved::Windows(_) = &m.saved {
        return p.run_once && write_run_once(p);
    }
    let Some(entry) = &p.login_entry else {
        return false;
    };
    let Some(text) = gnome_entry_text(p, m) else {
        if p.exe.is_some() {
            log::warn!("sysproxy: no login entry (a path the entry cannot quote)");
        }
        return false;
    };
    if let Some(dir) = entry.parent() {
        let _ = std::fs::create_dir_all(dir);
    }
    if marker::write_atomic(entry, text.as_bytes()).is_err() {
        log::warn!("sysproxy: the restore-at-login entry was not written");
        return false;
    }
    true
}

/// The Linux entry's text for this marker, as [`write_login_entry`]
/// writes it; `None` when there is none to write (not a GNOME marker, no
/// entry path or program path, or a path the entry cannot quote).
fn gnome_entry_text(p: &Paths, m: &Marker) -> Option<String> {
    let (Some(entry), Some(exe), Saved::Gnome(g)) = (&p.login_entry, &p.exe, &m.saved) else {
        return None;
    };
    let l = Listen::parse(&m.our_listen)?;
    gnome::login_entry_text(exe, entry, &g.fallback_mode(), l.port)
}

#[cfg(windows)]
fn write_run_once(p: &Paths) -> bool {
    let ok = p.exe.as_deref().is_some_and(|exe| windows::run_once_set(exe).is_ok());
    if !ok {
        log::warn!("sysproxy: the restore-at-logon entry was not written");
    }
    ok
}

#[cfg(not(windows))]
fn write_run_once(_: &Paths) -> bool {
    false
}

/// Is the restore-at-login entry in place, as [`write_login_entry`]
/// writes it for this marker?
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum EntryState {
    Present,
    /// Gone, or not the one this program writes.
    Missing,
    /// No entry of this kind here, or it could not be read.
    Unknown,
}

/// The watcher's check while Daal holds the setting (M6 fix): write the
/// entry again when it is missing. At a Windows logon, Run starts Daal,
/// which reconnects and writes `RunOnce\DaalProxyRestore`; Explorer's
/// later RunOnce pass deletes that fresh value before it runs it, and the
/// `--restore-proxy` it starts finds the lock held and does nothing. The
/// connected session was left with no restore entry: a crash or a power
/// cut then left every browser pointing at a closed port after the next
/// logon.
///
/// Only while the setting is Daal's (set or held) and the marker says
/// so: a released setting has no entry to keep, and a restore that is
/// really running holds the lock, so this process is not the owner and
/// never ticks into here.
pub fn rearm_login_entry(system: System, marker_present: bool, entry: EntryState) -> bool {
    matches!(system, System::Set | System::Held) && marker_present && entry == EntryState::Missing
}

/// Present only when the entry is the one [`write_login_entry`] would
/// write now for this program (Windows: the RunOnce command; Linux: the
/// autostart file's whole text, so an older AppImage's path or another
/// install's entry is rewritten). `Unknown` when no entry can be written
/// here at all (a path the entry cannot hold): retrying every tick could
/// never help.
fn login_entry_state(p: &Paths, m: &Marker) -> EntryState {
    match &m.saved {
        Saved::Windows(_) => run_once_state(p),
        Saved::Gnome(_) => {
            let (Some(entry), Some(want)) = (&p.login_entry, gnome_entry_text(p, m)) else {
                return EntryState::Unknown;
            };
            match std::fs::read(entry) {
                Ok(have) if have == want.as_bytes() => EntryState::Present,
                Ok(_) => EntryState::Missing,
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => EntryState::Missing,
                Err(_) => EntryState::Unknown,
            }
        }
    }
}

#[cfg(windows)]
fn run_once_state(p: &Paths) -> EntryState {
    let (true, Some(exe)) = (p.run_once, p.exe.as_deref()) else {
        return EntryState::Unknown;
    };
    if windows::run_once_command(exe).is_none() {
        // A path RunOnce cannot hold: never writable, so never "missing".
        return EntryState::Unknown;
    }
    match windows::run_once_get() {
        Ok(v) if windows::run_once_is_ours(v.as_deref(), exe) => EntryState::Present,
        Ok(_) => EntryState::Missing,
        Err(_) => EntryState::Unknown,
    }
}

#[cfg(not(windows))]
fn run_once_state(_: &Paths) -> EntryState {
    EntryState::Unknown
}

fn remove_login_entry(p: &Paths) {
    #[cfg(windows)]
    if p.run_once && windows::run_once_remove().is_err() {
        log::warn!("sysproxy: the restore-at-logon entry was not removed");
    }
    if let Some(entry) = &p.login_entry {
        match std::fs::remove_file(entry) {
            Ok(()) => {}
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
            Err(_) => log::warn!("sysproxy: the restore-at-login entry was not removed"),
        }
    }
}

// ---- the watcher (§4.3) ----------------------------------------------

/// What the engine is doing, from its diagnostics.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum EngineView {
    /// A route is up and its connection check passed.
    Carrying,
    /// An automatic pass is trying, a route is being checked, or a lost
    /// route is being re-checked.
    Trying,
    /// Nothing runs and nothing tries.
    Idle,
}

/// Read the engine's diagnostics (`engine_export_diagnostics`) as an
/// [`EngineView`]. Anything unreadable is `Idle`.
pub fn engine_view(diag: &serde_json::Value) -> EngineView {
    let running = diag.get("route_running").and_then(|v| v.as_bool()).unwrap_or(false);
    let check = diag.get("route_check").and_then(|v| v.as_str()).unwrap_or("");
    let auto = diag
        .get("auto")
        .and_then(|a| a.get("state"))
        .and_then(|v| v.as_str())
        .unwrap_or("");
    if running && (check == "ok" || check == "degraded") {
        EngineView::Carrying
    } else if auto == "trying" || check == "verifying" || (running && check == "failed") {
        EngineView::Trying
    } else {
        EngineView::Idle
    }
}

/// The watcher's choice for one tick.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Decision {
    /// The route carries: the system proxy should point at Daal.
    Set,
    /// Keep whatever is there (fail closed while the engine tries).
    Hold,
    /// Put the person's settings back.
    Restore,
}

/// Idle ticks in a row before an attempt that never set the proxy is
/// over: what it left behind is put back and its failure forgotten.
pub const IDLE_TICKS_TO_RESTORE: u32 = 2;

/// One tick of the watcher, as a pure function of the person's intent,
/// whether the setting is Daal's now (`ours`), what the engine does, and
/// the idle ticks counted so far. A setting that is Daal's is never
/// given back while the person wants Daal on.
pub fn decide(intent_on: bool, ours: bool, view: EngineView, idle_ticks: &mut u32) -> Decision {
    if !intent_on {
        *idle_ticks = 0;
        return Decision::Restore;
    }
    match view {
        EngineView::Carrying => {
            *idle_ticks = 0;
            Decision::Set
        }
        EngineView::Trying => {
            *idle_ticks = 0;
            Decision::Hold
        }
        EngineView::Idle => {
            *idle_ticks = idle_ticks.saturating_add(1);
            if !ours && *idle_ticks >= IDLE_TICKS_TO_RESTORE {
                Decision::Restore
            } else {
                Decision::Hold
            }
        }
    }
}

/// `proxy_status.system`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum System {
    /// Points at Daal.
    Set,
    /// Daal wanted it set and could not (see the code).
    NotSet,
    /// Set, and kept with no route carrying: browsers have no internet.
    Held,
    /// Daal has not touched it (or put it back).
    Off,
}

impl System {
    pub fn as_str(self) -> &'static str {
        match self {
            System::Set => "set",
            System::NotSet => "not_set",
            System::Held => "held",
            System::Off => "off",
        }
    }
}

/// Makes backends: the one this desktop has, and the one a marker names.
pub trait Factory: Send + Sync {
    fn current(&self) -> Option<Box<dyn Backend>>;
    fn for_kind(&self, k: BackendKind) -> Option<Box<dyn Backend>>;
}

/// The real backends of this OS.
pub struct SystemFactory;

impl Factory for SystemFactory {
    fn current(&self) -> Option<Box<dyn Backend>> {
        #[cfg(windows)]
        {
            Some(Box::new(windows::WindowsBackend))
        }
        #[cfg(not(windows))]
        {
            let xdg = std::env::var("XDG_CURRENT_DESKTOP").unwrap_or_default();
            let mut r = gnome::SystemRunner;
            if gnome::is_gnome_desktop(&xdg) && gnome::schema_present(&mut r) {
                Some(Box::new(gnome::GnomeBackend::new(gnome::SystemRunner)))
            } else {
                None
            }
        }
    }

    fn for_kind(&self, k: BackendKind) -> Option<Box<dyn Backend>> {
        match k {
            #[cfg(windows)]
            BackendKind::Windows => Some(Box::new(windows::WindowsBackend)),
            #[cfg(not(windows))]
            BackendKind::Gnome => Some(Box::new(gnome::GnomeBackend::new(gnome::SystemRunner))),
            #[allow(unreachable_patterns)]
            _ => None,
        }
    }
}

struct OwnerState {
    intent_on: bool,
    listen: Option<Listen>,
    system: System,
    code: Option<Code>,
    backend: Option<BackendKind>,
    /// The backend the setting was applied with (restore uses it).
    applied: Option<Box<dyn Backend>>,
    idle_ticks: u32,
    /// An apply failed while this stretch carried: not retried every
    /// tick, only after a restore or a new connect.
    gave_up: bool,
    recovered_at_start: bool,
    /// The panic wipe ran: nothing is written after it.
    wiped: bool,
    /// Restore ticks to skip before a leftover marker (an apply whose
    /// undo failed, a recover at start that failed) is tried again.
    leftover_wait: u32,
    /// Apply attempts so far ([`Owner::wait_settled`] waits for a new one).
    set_attempts: u64,
    /// Ticks to skip before a restore-at-login entry whose write failed
    /// is tried again ([`Owner::keep_login_entry`]).
    entry_retry_wait: u32,
    /// The setting is Daal's but names an old port: set it again once the
    /// route carries.
    repoint: bool,
}

/// What `proxy_status` reports of the owner.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct OwnerStatus {
    pub system: System,
    pub backend: Option<BackendKind>,
    pub code: Option<Code>,
    pub recovered_at_start: bool,
}

/// The one writer of the system proxy (§3.2 "One writer", §4.3).
pub struct Owner {
    st: Mutex<OwnerState>,
    paths: Paths,
    factory: Box<dyn Factory>,
    /// `<state_dir>/sysproxy.lock`, held for the life of the process.
    /// `None`: another Daal holds it, and this one never writes.
    lock: Mutex<Option<File>>,
    wake: (Mutex<bool>, Condvar),
}

pub const LOCK_FILE: &str = "sysproxy.lock";

/// How long a `daal connect` waits for the watcher to set the system
/// proxy after the route carries ([`Owner::wait_settled`]). One tick
/// (it is poked) plus the backend's writes and readback; gsettings takes
/// about 0.25 s.
pub const SETTLE_WAIT: Duration = Duration::from_secs(5);
const SETTLE_STEP: Duration = Duration::from_millis(25);

/// A leftover marker whose restore failed is tried again on every this
/// many-th Restore tick (about every 10 s), not on each one: a broken
/// dconf would otherwise start ~20 gsettings processes every 2 s. A
/// disconnect, quit or panic tries at once.
pub const LEFTOVER_RETRY_TICKS: u32 = 5;

fn take_lock(state_dir: &Path) -> Option<File> {
    let _ = std::fs::create_dir_all(state_dir);
    let f = std::fs::OpenOptions::new()
        .create(true)
        .truncate(false)
        .write(true)
        .open(state_dir.join(LOCK_FILE))
        .ok()?;
    match f.try_lock() {
        Ok(()) => Some(f),
        Err(_) => None,
    }
}

/// How long the app's start waits for `sysproxy.lock` (desktop packaging
/// spec M1.3, "login race"): at a login the restore-at-login entry
/// (`--restore-proxy`, Linux autostart / Windows RunOnce) and the app's
/// own start-at-login entry start together, and the short-lived restore
/// holds the lock for a moment. Without the wait the app lost the race
/// and never set the system proxy for the whole session.
pub const START_LOCK_WAIT: Duration = Duration::from_secs(5);
const LOCK_RETRY_STEP: Duration = Duration::from_millis(100);

/// [`take_lock`], tried every 100 ms for up to `wait`.
fn take_lock_waiting(state_dir: &Path, wait: Duration) -> Option<File> {
    let end = std::time::Instant::now() + wait;
    loop {
        if let Some(f) = take_lock(state_dir) {
            return Some(f);
        }
        if std::time::Instant::now() >= end {
            return None;
        }
        std::thread::sleep(LOCK_RETRY_STEP);
    }
}

impl Owner {
    /// The owner for `paths`. Takes the lock when it can.
    pub fn new(paths: Paths, factory: Box<dyn Factory>) -> Owner {
        Owner::new_waiting(paths, factory, Duration::ZERO)
    }

    /// The owner for `paths`, waiting up to `wait` for the lock (see
    /// [`START_LOCK_WAIT`]). Still one writer: a process that did not
    /// get it tries again before it would write, and on each tick.
    pub fn new_waiting(paths: Paths, factory: Box<dyn Factory>, wait: Duration) -> Owner {
        let lock = take_lock_waiting(&paths.state_dir, wait);
        if lock.is_none() {
            log::warn!("sysproxy: another Daal holds the system proxy; this one will not touch it for now");
        }
        Owner {
            st: Mutex::new(OwnerState {
                intent_on: false,
                listen: None,
                system: System::Off,
                code: None,
                backend: None,
                applied: None,
                idle_ticks: 0,
                gave_up: false,
                recovered_at_start: false,
                wiped: false,
                leftover_wait: 0,
                set_attempts: 0,
                entry_retry_wait: 0,
                repoint: false,
            }),
            paths,
            factory,
            lock: Mutex::new(lock),
            wake: (Mutex::new(false), Condvar::new()),
        }
    }

    /// Whether this process holds the lock.
    pub fn is_owner(&self) -> bool {
        self.lock.lock().unwrap_or_else(|p| p.into_inner()).is_some()
    }

    /// Not the owner (the lock was held at start, by a restore that has
    /// ended since): try once more. Never while a wipe has the state
    /// directory (`wiped`), whose lock `after_wipe` takes again.
    fn retake_lock(&self, st: &OwnerState) -> bool {
        if st.wiped {
            return false;
        }
        let mut lock = self.lock.lock().unwrap_or_else(|p| p.into_inner());
        if lock.is_none() {
            *lock = take_lock(&self.paths.state_dir);
            if lock.is_some() {
                log::info!("sysproxy: the lock is free again; this Daal owns the system proxy");
            }
        }
        lock.is_some()
    }

    fn state(&self) -> std::sync::MutexGuard<'_, OwnerState> {
        self.st.lock().unwrap_or_else(|p| p.into_inner())
    }

    /// A crash left the setting pointing at Daal: put it back (§3.4, the
    /// marker check at start, and `--restore-proxy`). Nothing without the
    /// lock.
    pub fn recover(&self) -> Restored {
        if !self.is_owner() {
            return Restored::Nothing;
        }
        let mut st = self.state();
        let r = self.restore_from_marker();
        if r == Restored::Restored {
            st.recovered_at_start = true;
        }
        if r == Restored::Failed {
            // Windows deletes a RunOnce value before running it: the
            // marker is kept, so arm the entry again for the next logon.
            if let Ok(Some(m)) = marker::read(&self.paths.state_dir) {
                write_login_entry(&self.paths, &m);
            }
        }
        if r != Restored::Nothing {
            log::info!("sysproxy: recover at start: {r:?}");
        }
        r
    }

    /// Restore with the backend the marker names (or the one that applied).
    fn restore_from_marker(&self) -> Restored {
        let kind = match marker::read(&self.paths.state_dir) {
            Ok(Some(m)) => m.saved.kind(),
            Ok(None) => {
                remove_login_entry(&self.paths);
                return Restored::Nothing;
            }
            Err(_) => {
                log::warn!("sysproxy: the saved-settings marker is unreadable; removed");
                marker::remove(&self.paths.state_dir);
                remove_login_entry(&self.paths);
                return Restored::Failed;
            }
        };
        match self.factory.for_kind(kind) {
            Some(mut b) => restore(b.as_mut(), &self.paths),
            None => Restored::NoBackend,
        }
    }

    /// Connect: the person wants a connection through the proxy at `l`.
    /// Writes nothing: the watcher sets the proxy once the route carries.
    ///
    /// Another port than the one that is set: while the person had Daal on
    /// (the retries after a loss), the old, closed port stays set, and
    /// browsers blocked, until the route carries on the new one.
    pub fn set_intent_on(&self, l: Listen) {
        {
            let mut st = self.state();
            // Still set (or held) for another port, from a disconnect
            // whose restore failed: put that back first, so the next
            // carrying tick applies the new port instead of keeping a
            // setting that points at the old, dead one.
            if st.listen.is_some_and(|old| old != l) && matches!(st.system, System::Set | System::Held) {
                if st.intent_on {
                    st.repoint = true;
                } else {
                    self.release(&mut st, true);
                }
            }
            st.intent_on = true;
            st.listen = Some(l);
            st.idle_ticks = 0;
            st.gave_up = false;
        }
        self.poke();
    }

    /// Disconnect: put the setting back now, under the mutex.
    pub fn set_intent_off(&self) {
        let mut st = self.state();
        st.intent_on = false;
        st.idle_ticks = 0;
        self.release(&mut st, true);
    }

    /// Wake the watcher for a tick now (a connect returned).
    pub fn poke(&self) {
        let (m, c) = &self.wake;
        *m.lock().unwrap_or_else(|p| p.into_inner()) = true;
        c.notify_all();
    }

    /// After a connect that carried: wake the watcher and wait, up to
    /// `within`, until it has acted, then say what the system proxy is.
    ///
    /// `daal connect` answered "Connected" about 0.25 s before the GNOME
    /// proxy was set (M5): a script that used the system proxy right
    /// away raced the watcher. The answer now waits for the setting.
    ///
    /// Returns at once when the setting is already Daal's (`Set`,
    /// `Held`) or nothing is wanted (`intent` off). `NotSet` from an
    /// apply that ran after this call began, or one that failed for this
    /// connect before it began (`gave_up`: [`Owner::set_intent_on`]
    /// clears it at every connect, and no tick retries it, so waiting
    /// would only sit out `within`). `Off` after `within`: the watcher
    /// has not seen the route carry yet.
    pub fn wait_settled(&self, within: Duration) -> System {
        let start = self.state().set_attempts;
        self.poke();
        let end = std::time::Instant::now() + within;
        loop {
            {
                let st = self.state();
                match st.system {
                    _ if !st.intent_on => return st.system,
                    System::Set | System::Held if !st.repoint => return st.system,
                    System::NotSet if st.gave_up || st.set_attempts > start || st.wiped => return System::NotSet,
                    _ => {}
                }
                if std::time::Instant::now() >= end {
                    return st.system;
                }
            }
            std::thread::sleep(SETTLE_STEP);
        }
    }

    /// Wait for the next tick: `every`, or sooner when poked.
    pub fn wait_tick(&self, every: Duration) {
        let (m, c) = &self.wake;
        let mut poked = m.lock().unwrap_or_else(|p| p.into_inner());
        if !*poked {
            poked = c.wait_timeout(poked, every).unwrap_or_else(|p| p.into_inner()).0;
        }
        *poked = false;
    }

    /// One watcher tick with what the engine is doing now.
    pub fn tick(&self, view: EngineView) -> Decision {
        let mut st = self.state();
        self.retake_lock(&st);
        let mut idle = st.idle_ticks;
        let ours = matches!(st.system, System::Set | System::Held);
        let d = decide(st.intent_on, ours, view, &mut idle);
        st.idle_ticks = idle;
        match d {
            Decision::Set => {
                if st.repoint {
                    self.set_now(&mut st);
                } else if st.system == System::Held {
                    st.system = System::Set;
                } else if st.system != System::Set && !st.gave_up {
                    self.set_now(&mut st);
                }
            }
            Decision::Hold => {
                if st.system == System::Set {
                    st.system = System::Held;
                }
            }
            Decision::Restore => {
                self.release(&mut st, false);
                st.gave_up = false;
            }
        }
        self.keep_login_entry(&mut st);
        d
    }

    /// While the setting is Daal's, put the restore-at-login entry back
    /// if something deleted it ([`rearm_login_entry`]). A write that
    /// failed is tried again only every [`LEFTOVER_RETRY_TICKS`]-th tick,
    /// so a write that keeps failing does not fill the log.
    fn keep_login_entry(&self, st: &mut OwnerState) {
        if st.wiped || !matches!(st.system, System::Set | System::Held) || !self.is_owner() {
            st.entry_retry_wait = 0;
            return;
        }
        if st.entry_retry_wait > 0 {
            st.entry_retry_wait -= 1;
            return;
        }
        let Ok(Some(m)) = marker::read(&self.paths.state_dir) else {
            return;
        };
        if rearm_login_entry(st.system, true, login_entry_state(&self.paths, &m)) {
            if write_login_entry(&self.paths, &m) {
                log::info!("sysproxy: the restore-at-login entry was gone or not this program's; written again");
            } else {
                st.entry_retry_wait = LEFTOVER_RETRY_TICKS - 1;
            }
        }
    }

    fn set_now(&self, st: &mut OwnerState) {
        let Some(l) = st.listen else { return };
        if st.wiped {
            return;
        }
        st.set_attempts += 1;
        st.repoint = false;
        if !self.retake_lock(st) {
            st.system = System::NotSet;
            st.code = Some(Code::NoBackend);
            st.gave_up = true;
            return;
        }
        let Some(mut b) = self.factory.current() else {
            st.system = System::NotSet;
            st.code = Some(Code::NoBackend);
            st.backend = None;
            st.gave_up = true;
            log::info!("sysproxy: no backend on this desktop; the address is shown to set by hand");
            return;
        };
        st.backend = Some(b.kind());
        match apply(b.as_mut(), &self.paths, l) {
            Ok(()) => {
                st.system = System::Set;
                st.code = None;
                st.applied = Some(b);
                log::info!("sysproxy: {} set", st.backend.map(|k| k.as_str()).unwrap_or(""));
            }
            Err(code) => {
                st.system = System::NotSet;
                st.code = Some(code);
                st.gave_up = true;
                log::warn!("sysproxy: {} not set: {}", st.backend.map(|k| k.as_str()).unwrap_or(""), code.as_str());
            }
        }
    }

    /// Put the setting back if Daal set it. A failed restore keeps the
    /// state "set" so the next tick (or start, or login) tries again.
    ///
    /// Not set (or off) is not "nothing to do": an apply whose undo
    /// failed, or a recover at start that failed, leaves the marker and
    /// possibly the setting pointing at Daal. That leftover is restored
    /// here too, at once when `now` (disconnect, quit, panic), else on
    /// every [`LEFTOVER_RETRY_TICKS`]-th tick; until it is, the state
    /// stays as it was.
    fn release(&self, st: &mut OwnerState, now: bool) {
        st.repoint = false;
        if !matches!(st.system, System::Set | System::Held) {
            if self.restore_leftover(st, now) == Restored::Failed {
                return;
            }
            if st.system == System::NotSet {
                st.system = System::Off;
                st.code = None;
            }
            return;
        }
        let r = match st.applied.as_mut() {
            Some(b) => restore(b.as_mut(), &self.paths),
            None => self.restore_from_marker(),
        };
        match r {
            Restored::Failed => {
                log::warn!("sysproxy: restore failed; kept for a retry");
            }
            _ => {
                log::info!("sysproxy: released: {r:?}");
                st.system = System::Off;
                st.code = None;
                st.applied = None;
            }
        }
    }

    /// A leftover marker while the state says not set or off: restore
    /// it (see [`Owner::release`]). `Nothing` when there is none, after
    /// the wipe, or without the lock (another Daal's marker is not ours).
    fn restore_leftover(&self, st: &mut OwnerState, now: bool) -> Restored {
        if st.wiped || !marker::exists(&self.paths.state_dir) || !self.is_owner() {
            st.leftover_wait = 0;
            return Restored::Nothing;
        }
        if !now && st.leftover_wait > 0 {
            st.leftover_wait -= 1;
            return Restored::Failed;
        }
        let r = self.restore_from_marker();
        if r == Restored::Failed {
            st.leftover_wait = LEFTOVER_RETRY_TICKS - 1;
            log::warn!("sysproxy: a leftover setting was not restored; tried again later");
        } else {
            st.leftover_wait = 0;
            st.applied = None;
            log::info!("sysproxy: leftover restored: {r:?}");
        }
        r
    }

    /// A panic: put the setting back without waiting (quit and signals
    /// take the disconnect path, which waits). The panic may come while
    /// the mutex is held, by the panicking thread itself: then nothing is
    /// done here, and the marker check at the next start restores.
    ///
    /// The intent is left as it was. A panic off the main thread (a
    /// command on a worker) does not end the process: the route keeps
    /// running and the page keeps saying connected, so the watcher must
    /// set the proxy again on its next carrying tick. With the intent
    /// turned off here, every browser would go direct, past the tunnel,
    /// for the rest of the session.
    pub fn restore_on_panic(&self) {
        let mut st = match self.st.try_lock() {
            Ok(g) => g,
            Err(std::sync::TryLockError::Poisoned(p)) => p.into_inner(),
            Err(std::sync::TryLockError::WouldBlock) => return,
        };
        self.release(&mut st, true);
        st.gave_up = false;
    }

    /// The panic wipe's first step (§3.4): restore; if that fails, no
    /// proxy at all; then the marker and the login entry go whatever
    /// happened, because the state directory is about to be deleted.
    pub fn restore_for_wipe(&self) -> Restored {
        let mut st = self.state();
        st.intent_on = false;
        st.wiped = true;
        if !self.is_owner() {
            return Restored::Nothing;
        }
        let kind = match marker::read(&self.paths.state_dir) {
            Ok(Some(m)) => Some(m.saved.kind()),
            _ => None,
        };
        let r = match kind {
            // No readable marker, yet Daal set it: there is no
            // "previous" to put back, so no proxy at all (§3.4).
            None if matches!(st.system, System::Set | System::Held) || st.applied.is_some() => {
                let direct_ok = match st.applied.as_mut() {
                    Some(b) => b.write_direct().is_ok(),
                    None => self.factory.current().is_some_and(|mut b| b.write_direct().is_ok()),
                };
                log::warn!("sysproxy: wipe: no readable marker; direct written={direct_ok}");
                Restored::Failed
            }
            None => Restored::Nothing,
            Some(k) => match self.factory.for_kind(k) {
                Some(mut b) => {
                    let r = restore(b.as_mut(), &self.paths);
                    if r == Restored::Failed {
                        let direct_ok = b.write_direct().is_ok();
                        log::warn!("sysproxy: wipe: restore failed; direct written={direct_ok}");
                    }
                    r
                }
                None => Restored::NoBackend,
            },
        };
        remove_login_entry(&self.paths);
        marker::remove(&self.paths.state_dir);
        st.system = System::Off;
        st.code = None;
        st.applied = None;
        // The lock file is in the state directory the wipe is about to
        // delete: an open handle there can make that fail on Windows.
        // `after_wipe` takes it again; nothing is written in between
        // (`wiped`).
        self.lock.lock().unwrap_or_else(|p| p.into_inner()).take();
        r
    }

    /// After a wipe the state directory (and the lock file in it) is
    /// new: take the lock again, and write again.
    pub fn after_wipe(&self) {
        let mut lock = self.lock.lock().unwrap_or_else(|p| p.into_inner());
        *lock = take_lock(&self.paths.state_dir);
        drop(lock);
        let mut st = self.state();
        st.wiped = false;
        st.intent_on = false;
        st.listen = None;
    }

    /// The person wants Daal on, no route carries, and browsers are kept
    /// from going direct.
    pub fn holding(&self) -> bool {
        let st = self.state();
        st.intent_on && st.system == System::Held
    }

    pub fn status(&self) -> OwnerStatus {
        let st = self.state();
        OwnerStatus {
            system: st.system,
            backend: st.backend,
            code: st.code,
            recovered_at_start: st.recovered_at_start,
        }
    }

    pub fn paths(&self) -> &Paths {
        &self.paths
    }
}

static GLOBAL: OnceLock<Arc<Owner>> = OnceLock::new();

/// The process's owner, made (with the real backends, the lock taken and
/// a crash's leftover restored) by the first call. Called before the
/// engine is loaded, so a crash's setting is put back first thing.
pub fn global(state_dir: &Path) -> Arc<Owner> {
    GLOBAL
        .get_or_init(|| {
            let o = Arc::new(Owner::new_waiting(
                Paths::for_state_dir(state_dir),
                Box::new(SystemFactory),
                START_LOCK_WAIT,
            ));
            o.recover();
            o
        })
        .clone()
}

/// `--restore-proxy`: nothing of Daal's is left in the system proxy.
pub const RESTORE_OK: i32 = 0;
/// `--restore-proxy`: `sysproxy.lock` was not taken within
/// [`START_LOCK_WAIT`] (another Daal holds the setting), so nothing was
/// checked.
pub const RESTORE_NO_LOCK: i32 = 2;
/// `--restore-proxy`: a setting of Daal's may still be in place (the
/// restore failed, or the marker names a backend this process cannot
/// drive); the marker and the login entry are kept.
pub const RESTORE_FAILED: i32 = 3;

/// The exit code of `--restore-proxy` (desktop packaging spec M4.6). The
/// uninstaller deletes the restore-at-logon entry only on
/// [`RESTORE_OK`], so 0 means "nothing of ours is left set", never
/// merely "ran". `marker_left`: the marker is still on disk afterwards.
pub fn restore_exit_code(owner: bool, r: Restored, marker_left: bool) -> i32 {
    if !owner {
        return RESTORE_NO_LOCK;
    }
    match r {
        Restored::Restored | Restored::LeftAlone => RESTORE_OK,
        Restored::Nothing if !marker_left => RESTORE_OK,
        Restored::Nothing | Restored::Failed | Restored::NoBackend => RESTORE_FAILED,
    }
}

/// `daal-desktop --restore-proxy`: take the lock (waiting as a start
/// does), put back what a crash left set, and answer with
/// [`restore_exit_code`]. Makes no global owner: the process exits next.
pub fn restore_for_exit(state_dir: &Path) -> i32 {
    let o = Owner::new_waiting(Paths::for_state_dir(state_dir), Box::new(SystemFactory), START_LOCK_WAIT);
    let owner = o.is_owner();
    let r = o.recover();
    let code = restore_exit_code(owner, r, marker::exists(state_dir));
    if code != RESTORE_OK {
        log::warn!("sysproxy: --restore-proxy did not finish ({r:?}, owner {owner}); exit {code}");
    }
    code
}

/// The owner, if [`global`] made one.
pub fn installed() -> Option<Arc<Owner>> {
    GLOBAL.get().cloned()
}

/// The watcher thread: every 2 s (or when poked), read what the engine
/// does and tick.
pub fn spawn_watcher<F>(owner: Arc<Owner>, read: F)
where
    F: Fn() -> EngineView + Send + 'static,
{
    spawn_watcher_observed(owner, read, |_| {});
}

/// [`spawn_watcher`], also handing each tick's view to `observe` (the
/// tray's state, desktop packaging spec M1.2). `observe` runs after the
/// tick, outside the owner's mutex, on the watcher thread.
pub fn spawn_watcher_observed<F, O>(owner: Arc<Owner>, read: F, observe: O)
where
    F: Fn() -> EngineView + Send + 'static,
    O: Fn(EngineView) + Send + 'static,
{
    let _ = std::thread::Builder::new()
        .name("daal-sysproxy".into())
        .spawn(move || loop {
            owner.wait_tick(Duration::from_secs(2));
            let v = read();
            owner.tick(v);
            observe(v);
        });
}

#[cfg(test)]
mod tests;
