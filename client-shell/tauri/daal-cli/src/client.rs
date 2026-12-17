//! The verbs that talk to a running Daal (desktop packaging spec M2.2):
//! the window app or `daal run`, over the control channel. Each verb is
//! a [`Report`]: what to print and the exit code of the table.

use std::path::{Path, PathBuf};
use std::time::Duration;

use daal_desktop_core::connect_wish::{self, Attempt, Event, Way};
use daal_host::import::{self, Outcome, MAX_FILE_BYTES};
use daal_host::ipc::{self, proto::code, proto::Cmd, proto::Response, proto::SecretText, ClientError};
use serde_json::Value;

use crate::args::{Global, Source, Verb};
use crate::exit;
use crate::i18n::{self, t, tf, Locale};
use crate::render;

/// What a verb prints and how it ends.
#[derive(Debug, Default, PartialEq, Eq)]
pub struct Report {
    pub code: i32,
    pub out: Vec<String>,
    pub err: Vec<String>,
}

impl Report {
    fn new(code: i32) -> Report {
        Report { code, ..Default::default() }
    }
    fn out(mut self, s: impl Into<String>) -> Report {
        self.out.push(s.into());
        self
    }
    fn err(mut self, s: impl Into<String>) -> Report {
        self.err.push(s.into());
        self
    }
}

/// Starting the window app when nothing answers.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Start {
    Started,
    /// No screen (no `DISPLAY` / `WAYLAND_DISPLAY`; Linux only).
    #[cfg_attr(not(target_os = "linux"), allow(dead_code))]
    NoDisplay,
    /// No window app beside this command (and not in an AppImage).
    NotInstalled,
    Failed,
}

/// The way to the running Daal; faked in the tests.
pub trait Link {
    fn ask(&mut self, cmd: Cmd, answer_within: Option<Duration>) -> Result<Response, ClientError>;
    /// Start the window app hidden and wait until it answers.
    fn start(&mut self) -> Start;
    fn state_dir(&self) -> &Path;
}

const ASK: Duration = Duration::from_secs(10);
const ASK_IMPORT: Duration = Duration::from_secs(120);
const ASK_QUIT: Duration = Duration::from_secs(30);

/// Why there is no answer, as a report.
fn no_answer(l: Locale, g: &Global, e: &ClientError) -> Report {
    let (c, key) = match e {
        ClientError::NotRunning => (exit::NOT_RUNNING, "cli.not_running"),
        ClientError::Refused => (exit::ERROR, "cli.not_ours"),
        ClientError::Io(io) if matches!(io.kind(), std::io::ErrorKind::TimedOut | std::io::ErrorKind::WouldBlock) => {
            (exit::ERROR, "cli.timeout")
        }
        _ => (exit::ERROR, "cli.no_answer"),
    };
    say(l, g, Report::new(c), key, &[])
}

/// A human line on stderr, or `{"error":…}` on stdout with `--json`.
fn say(l: Locale, g: &Global, r: Report, key: &str, args: &[(&str, &str)]) -> Report {
    if g.json {
        let id = key.strip_prefix("cli.").unwrap_or(key);
        r.out(serde_json::json!({ "error": id }).to_string())
    } else {
        r.err(tf(l, key, args))
    }
}

/// Ask; when nothing answers and `may_start`, start the window app
/// (unless `--no-start`) and ask again.
fn ask_or_start(link: &mut dyn Link, l: Locale, g: &Global, cmd: Cmd, within: Option<Duration>, may_start: bool) -> Result<Response, Report> {
    match link.ask(cmd.clone(), within) {
        Err(ClientError::NotRunning) if may_start && !g.no_start => match link.start() {
            Start::Started => link.ask(cmd, within).map_err(|e| no_answer(l, g, &e)),
            Start::NoDisplay => Err(say(l, g, Report::new(exit::NOT_RUNNING), "cli.run_hint", &[])),
            Start::NotInstalled => Err(say(l, g, Report::new(exit::NOT_RUNNING), "cli.no_window_app", &[])),
            Start::Failed => Err(say(l, g, Report::new(exit::ERROR), "cli.start_failed", &[])),
        },
        Err(e) => Err(no_answer(l, g, &e)),
        Ok(r) => Ok(r),
    }
}

fn result(r: &Response) -> Value {
    r.result.clone().unwrap_or(Value::Null)
}

/// A refused command's answer, by its code.
fn failed(l: Locale, g: &Global, r: &Response) -> Report {
    let c = r.error_code().unwrap_or("");
    let (x, key) = match c {
        code::ENGINE => (exit::ERROR, "cli.engine_off"),
        code::BUSY => (exit::BUSY, "cli.busy"),
        code::WINDOW => (exit::ERROR, "cli.use_window"),
        code::NO_PROMPT => (exit::ERROR, "cli.no_prompt"),
        code::TOO_LARGE => (exit::ERROR, "cli.too_large"),
        code::NO_ROUTES => (exit::NOT_CARRIED, "cli.no_routes"),
        _ => (exit::ERROR, "cli.no_answer"),
    };
    say(l, g, Report::new(x), key, &[])
}

pub fn run_verb(link: &mut dyn Link, g: &Global, l: Locale, verb: &Verb) -> Report {
    match verb {
        Verb::Status { check } => status(link, g, l, *check),
        Verb::Connect { way, wait, timeout_s } => connect(link, g, l, way.clone(), *wait, *timeout_s),
        Verb::Disconnect => disconnect(link, g, l),
        Verb::Import { from, trust_fingerprint } => import_verb(link, g, l, from, trust_fingerprint.as_deref()),
        Verb::Trust { fp, decision } => trust(link, g, l, fp, decision),
        Verb::Routes => routes(link, g, l),
        Verb::Use { way } => use_way(link, g, l, way.clone()),
        Verb::Proxy { url } => proxy(link, g, l, *url),
        Verb::Open => open(link, g, l),
        Verb::Quit => quit(link, g, l),
        Verb::Version => version(link, g),
        Verb::Address => address(link, g, l),
        // Handled in main.
        Verb::Help | Verb::Run { .. } | Verb::RestoreProxy => Report::new(exit::USAGE),
    }
}

fn status(link: &mut dyn Link, g: &Global, l: Locale, check: bool) -> Report {
    let r = match link.ask(Cmd::Status, Some(ASK)) {
        Ok(r) => r,
        Err(ClientError::NotRunning) => {
            let r = Report::new(exit::NOT_RUNNING);
            return if g.json {
                r.out(serde_json::json!({ "running": false }).to_string())
            } else {
                r.out(t(l, "cli.not_running"))
            };
        }
        Err(e) => return no_answer(l, g, &e),
    };
    if !r.ok {
        return failed(l, g, &r);
    }
    let v = result(&r);
    let code = if check && v["state"] != "carrying" { exit::NO } else { exit::OK };
    let rep = Report::new(code);
    if g.json {
        let mut v = v;
        v["running"] = Value::Bool(true);
        rep.out(v.to_string())
    } else {
        rep.out(render::status_line(l, &v))
    }
}

fn connect(link: &mut dyn Link, g: &Global, l: Locale, way: Option<Way>, wait: bool, timeout_s: Option<u64>) -> Report {
    // A waited connect that carries answers only once the system proxy is
    // settled too (up to SETTLE_WAIT more, daal-host control.rs): that
    // time is not the connect's, so a route that carries just before S
    // is still answered "Connected".
    let within = match (wait, timeout_s) {
        (true, Some(s)) => Some(Duration::from_secs(s) + daal_desktop_core::sysproxy::SETTLE_WAIT),
        (false, Some(s)) => Some(Duration::from_secs(s)),
        (true, None) => None,
        (false, None) => Some(ASK),
    };
    let r = match ask_or_start(link, l, g, Cmd::Connect { way, wait }, within, true) {
        Ok(r) => r,
        Err(rep) => return rep,
    };
    if !r.ok {
        if r.error_code() == Some(code::NOT_CARRIED) {
            let rep = Report::new(exit::NOT_CARRIED);
            return if g.json {
                rep.out(serde_json::json!({ "connected": false, "verdict": "not_carried" }).to_string())
            } else {
                rep.err(i18n::verdict(l, "generic"))
            };
        }
        return failed(l, g, &r);
    }
    let v = result(&r);
    if !wait {
        return if g.json { Report::new(exit::OK).out(v.to_string()) } else { Report::new(exit::OK) };
    }
    match daal_host::control::attempt_of(&v) {
        Attempt::Connected => {
            let rep = Report::new(exit::OK);
            if g.json {
                rep.out(v.to_string())
            } else if v["system"].as_str() == Some("not_set") {
                // Connected, but the system proxy this Daal manages is not
                // in place: say so on stderr (exit 0: the connection is up;
                // `--json` carries it as "system").
                rep.out(t(l, "connection.connected")).err(t(l, "cli.system_proxy_not_set"))
            } else {
                rep.out(t(l, "connection.connected"))
            }
        }
        _ => {
            let verdict = v["verdict"].as_str().unwrap_or("generic").to_string();
            let rep = Report::new(exit::NOT_CARRIED);
            if g.json {
                rep.out(v.to_string())
            } else {
                rep.err(i18n::verdict(l, &verdict))
            }
        }
    }
}

/// `daal address`: this computer's Daal address, for a publisher to seal
/// a person's file to. Only a running Daal answers (nothing is started):
/// `daal run` prints it; the window app shows it on its page.
fn address(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    let r = match link.ask(Cmd::Address, Some(ASK)) {
        Ok(r) => r,
        Err(e) => return no_answer(l, g, &e),
    };
    if !r.ok {
        if r.error_code() == Some(daal_host::control::ERR_CUSTODY_LOCKED) {
            return say(l, g, Report::new(exit::REFUSED), "cli.address_no_keyring", &[]);
        }
        return failed(l, g, &r);
    }
    let v = result(&r);
    let Some(a) = v["address"].as_str().filter(|a| a.starts_with("daal1")) else {
        return say(l, g, Report::new(exit::ERROR), "cli.no_answer", &[]);
    };
    if g.json {
        Report::new(exit::OK).out(serde_json::json!({ "address": a }).to_string())
    } else {
        Report::new(exit::OK).out(a.to_string())
    }
}

fn disconnect(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    match link.ask(Cmd::Disconnect, Some(ASK)) {
        Ok(r) if r.ok => Report::new(exit::OK),
        Ok(r) => failed(l, g, &r),
        // Nothing runs: the wish is cleared, so the next start stays off.
        Err(ClientError::NotRunning) => match connect_wish::record(link.state_dir(), &Event::PersonDisconnect) {
            Ok(_) => Report::new(exit::OK),
            Err(_) => say(l, g, Report::new(exit::ERROR), "cli.no_answer", &[]),
        },
        Err(e) => no_answer(l, g, &e),
    }
}

/// A fingerprint as typed: case, spaces, colons and dashes do not count.
pub fn same_fingerprint(a: &str, b: &str) -> bool {
    let norm = |s: &str| -> String {
        s.chars().filter(|c| !c.is_whitespace() && *c != ':' && *c != '-').map(|c| c.to_ascii_lowercase()).collect()
    };
    let (a, b) = (norm(a), norm(b));
    !a.is_empty() && a == b
}

/// Read the file (or stdin), at most [`MAX_FILE_BYTES`].
pub fn read_source(from: &Source) -> Result<zeroize::Zeroizing<Vec<u8>>, &'static str> {
    use std::io::Read;
    let mut buf = zeroize::Zeroizing::new(Vec::new());
    let limit = MAX_FILE_BYTES as u64 + 1;
    let n = match from {
        Source::Stdin => std::io::stdin().lock().take(limit).read_to_end(&mut buf),
        Source::File(p) => std::fs::File::open(p).and_then(|f| f.take(limit).read_to_end(&mut buf)),
    };
    match n {
        Ok(n) if n > MAX_FILE_BYTES => Err("cli.too_large"),
        Ok(0) => Err("cli.unreadable"),
        Ok(_) => Ok(buf),
        Err(_) => Err("cli.unreadable"),
    }
}

fn verdict_of(r: &Response) -> Outcome {
    import::outcome(&result(r)["verdict"].to_string())
}

/// An import answer from `daal run`, as a report.
fn import_report(link: &mut dyn Link, g: &Global, l: Locale, r: Response, trust_fp: Option<&str>) -> Report {
    if !r.ok {
        let c = r.error_code().unwrap_or("").to_string();
        // The pipeline's closed codes (`ErrInvalidSignature`,
        // `ErrCustodyLocked`, …): refused.
        if c.starts_with("Err") && c != "ErrIo" {
            let rep = Report::new(exit::REFUSED);
            return if g.json {
                rep.out(serde_json::json!({ "error": c }).to_string())
            } else {
                rep.err(i18n::import_error(l, &c))
            };
        }
        return failed(l, g, &r);
    }
    let verdict = result(&r)["verdict"].clone();
    let json_out = |rep: Report| if g.json { rep.out(verdict.to_string()) } else { rep };
    match verdict_of(&r) {
        Outcome::Imported { .. } => {
            let rep = json_out(Report::new(exit::OK));
            if g.json {
                rep
            } else {
                rep.out(t(l, "cli.added"))
            }
        }
        Outcome::Refused { reason } => {
            let rep = json_out(Report::new(exit::REFUSED));
            if g.json {
                rep
            } else {
                let k = format!("add.err.reason.{reason}");
                let line = if i18n::has(&k) { t(l, &k) } else { tf(l, "cli.not_added", &[("reason", &reason)]) };
                rep.err(line)
            }
        }
        Outcome::NeedsTrust { fingerprint, words_en, words_fa } => match trust_fp {
            Some(given) if same_fingerprint(given, &fingerprint) => {
                match link.ask(Cmd::Trust { fp: fingerprint, decision: "trust".into() }, Some(ASK)) {
                    Ok(r) => import_report(link, g, l, r, None),
                    Err(e) => no_answer(l, g, &e),
                }
            }
            Some(_) => {
                let _ = link.ask(Cmd::Trust { fp: fingerprint, decision: "cancel".into() }, Some(ASK));
                say(l, g, Report::new(exit::REFUSED), "cli.fp_mismatch", &[])
            }
            None => {
                let rep = json_out(Report::new(exit::DECIDE));
                if g.json {
                    return rep;
                }
                let (first, second) = match l {
                    Locale::Fa => (words_fa, words_en),
                    Locale::En => (words_en, words_fa),
                };
                let mut rep = rep.out(t(l, "cli.new_sender")).out(format!("  {first}"));
                if !second.is_empty() {
                    rep = rep.out(format!("  {second}"));
                }
                rep.out(tf(l, "cli.trust_hint", &[("fp", &fingerprint)]))
            }
        },
        Outcome::Unknown => say(l, g, Report::new(exit::ERROR), "cli.no_answer", &[]),
    }
}

fn import_verb(link: &mut dyn Link, g: &Global, l: Locale, from: &Source, trust_fp: Option<&str>) -> Report {
    // Which Daal answers: the window app takes a file in its own page.
    let v = match ask_or_start(link, l, g, Cmd::Version, Some(ASK), true) {
        Ok(r) if r.ok => result(&r),
        Ok(r) => return failed(l, g, &r),
        Err(rep) => return rep,
    };
    if v["mode"] != "headless" {
        let Source::File(p) = from else {
            return to_window(link, g, l);
        };
        let Ok(abs) = std::fs::canonicalize(p) else {
            return say(l, g, Report::new(exit::ERROR), "cli.unreadable", &[]);
        };
        let path = abs.to_string_lossy().into_owned();
        let token = std::env::var("XDG_ACTIVATION_TOKEN").ok().filter(|t| !t.is_empty());
        return match link.ask(Cmd::OpenFile { path, token }, Some(ASK)) {
            Ok(r) if r.ok => {
                let rep = Report::new(exit::HANDED);
                if g.json {
                    rep.out(serde_json::json!({ "handed_to_window": true }).to_string())
                } else {
                    rep.out(t(l, "cli.opened_in_window"))
                }
            }
            Ok(r) if r.error_code() == Some(code::BAD_REQUEST) => say(l, g, Report::new(exit::ERROR), "cli.unreadable", &[]),
            Ok(r) => failed(l, g, &r),
            Err(e) => no_answer(l, g, &e),
        };
    }
    let bytes = match read_source(from) {
        Ok(b) => b,
        Err(key) => return say(l, g, Report::new(exit::ERROR), key, &[]),
    };
    // Zeroed when dropped, every copy of it (SecretText).
    let b64 = {
        use base64::Engine as _;
        SecretText::new(base64::engine::general_purpose::STANDARD.encode(&*bytes))
    };
    drop(bytes);
    // The name is not sent: nothing on the other side needs it.
    let cmd = Cmd::Import { name: String::new(), b64 };
    match link.ask(cmd, Some(ASK_IMPORT)) {
        Ok(r) => import_report(link, g, l, r, trust_fp),
        Err(e) => no_answer(l, g, &e),
    }
}

/// The window app does this in its page: its window is shown (a tray
/// start has none open), then the person is pointed there.
fn to_window(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    let token = std::env::var("XDG_ACTIVATION_TOKEN").ok().filter(|t| !t.is_empty());
    let _ = link.ask(Cmd::Show { token }, Some(ASK));
    say(l, g, Report::new(exit::ERROR), "cli.use_window", &[])
}

fn trust(link: &mut dyn Link, g: &Global, l: Locale, fp: &str, decision: &str) -> Report {
    let r = match link.ask(Cmd::Trust { fp: fp.to_string(), decision: decision.to_string() }, Some(ASK)) {
        Ok(r) => r,
        Err(e) => return no_answer(l, g, &e),
    };
    if r.error_code() == Some(code::WINDOW) {
        return to_window(link, g, l);
    }
    if !r.ok || decision != "cancel" {
        return import_report(link, g, l, r, None);
    }
    let rep = Report::new(exit::OK);
    if g.json {
        rep.out(result(&r)["verdict"].to_string())
    } else {
        rep
    }
}

fn routes(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    let r = match ask_or_start(link, l, g, Cmd::Routes, Some(ASK), true) {
        Ok(r) => r,
        Err(rep) => return rep,
    };
    if !r.ok {
        return failed(l, g, &r);
    }
    let v = result(&r);
    if g.json {
        return Report::new(exit::OK).out(v.to_string());
    }
    let mut rep = Report::new(exit::OK);
    for line in render::route_lines(&v) {
        rep = rep.out(line);
    }
    rep
}

fn use_way(link: &mut dyn Link, g: &Global, l: Locale, way: Way) -> Report {
    match link.ask(Cmd::Use { way: way.clone() }, Some(ASK)) {
        Ok(r) if r.ok => Report::new(exit::OK),
        Ok(r) => failed(l, g, &r),
        // Nothing runs: the next start connects this way.
        Err(ClientError::NotRunning) => match connect_wish::record(link.state_dir(), &Event::UseWay(way)) {
            Ok(_) => Report::new(exit::OK),
            Err(_) => say(l, g, Report::new(exit::ERROR), "cli.no_answer", &[]),
        },
        Err(e) => no_answer(l, g, &e),
    }
}

fn proxy(link: &mut dyn Link, g: &Global, l: Locale, url: bool) -> Report {
    let r = match link.ask(Cmd::Proxy, Some(ASK)) {
        Ok(r) => r,
        Err(ClientError::NotRunning) => return say(l, g, Report::new(exit::ERROR), "cli.no_port", &[]),
        Err(e) => return no_answer(l, g, &e),
    };
    if !r.ok {
        return failed(l, g, &r);
    }
    let v = result(&r);
    let listen = v["listen"].as_str().unwrap_or("");
    if listen.is_empty() {
        return say(l, g, Report::new(exit::ERROR), "cli.no_port", &[]);
    }
    let line = if url { format!("http://{listen}") } else { listen.to_string() };
    if g.json {
        Report::new(exit::OK).out(serde_json::json!({ "listen": listen }).to_string())
    } else {
        Report::new(exit::OK).out(line)
    }
}

fn open(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    let token = std::env::var("XDG_ACTIVATION_TOKEN").ok().filter(|t| !t.is_empty());
    match ask_or_start(link, l, g, Cmd::Show { token }, Some(ASK), true) {
        Ok(r) if r.ok => Report::new(exit::OK),
        Ok(r) if r.error_code() == Some(code::HEADLESS) => say(l, g, Report::new(exit::HEADLESS), "running_headless", &[]),
        Ok(r) => failed(l, g, &r),
        Err(rep) => rep,
    }
}

fn quit(link: &mut dyn Link, g: &Global, l: Locale) -> Report {
    match link.ask(Cmd::Quit, Some(ASK_QUIT)) {
        Ok(r) if r.ok => Report::new(exit::OK),
        Ok(r) => failed(l, g, &r),
        Err(ClientError::NotRunning) => Report::new(exit::OK),
        Err(e) => no_answer(l, g, &e),
    }
}

fn version(link: &mut dyn Link, g: &Global) -> Report {
    let cli = env!("CARGO_PKG_VERSION");
    let running = match link.ask(Cmd::Version, Some(ASK)) {
        Ok(r) if r.ok => Some(result(&r)),
        _ => None,
    };
    if g.json {
        return Report::new(exit::OK).out(serde_json::json!({ "cli": cli, "running": running }).to_string());
    }
    let mut rep = Report::new(exit::OK).out(format!("daal {cli}"));
    if let Some(v) = running {
        let s = |k: &str| v[k].as_str().unwrap_or("").to_string();
        rep = rep.out(format!("{} {} · engine {}", s("mode"), s("gui_version"), s("engine_version")));
    }
    rep
}

// ---- the real link -----------------------------------------------------

/// The control channel of this user's Daal.
pub struct Channel {
    pub state_dir: PathBuf,
}

impl Channel {
    /// Is a Daal starting (it holds the instance lock, the channel is not
    /// up yet)? Taking the lock to see is let go at once; a start that
    /// meets this probe tries the lock again before it gives up
    /// (`instance::acquire_for_start`).
    fn starting(&self) -> bool {
        matches!(daal_host::instance::acquire(&self.state_dir), Ok(daal_host::instance::Acquire::Secondary))
    }
}

impl Link for Channel {
    fn ask(&mut self, cmd: Cmd, within: Option<Duration>) -> Result<Response, ClientError> {
        match ipc::request(&self.state_dir, cmd.clone(), Duration::ZERO, within) {
            Err(ClientError::NotRunning) if self.starting() => {
                ipc::request(&self.state_dir, cmd, ipc::CONNECT_RETRY, within)
            }
            r => r,
        }
    }

    fn start(&mut self) -> Start {
        let start = match window_app() {
            Ok(p) => p,
            Err(s) => return s,
        };
        let mut c = std::process::Command::new(start);
        c.arg("--hidden")
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null());
        // Its own process group: a Ctrl-C in this terminal is not its.
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            c.process_group(0);
        }
        if c.spawn().is_err() {
            return Start::Failed;
        }
        // As long as any client waits for a starting Daal: an old PC's
        // start (sysproxy lock, engine, window) can take a while.
        match ipc::request(&self.state_dir, Cmd::Version, ipc::CONNECT_RETRY, Some(ASK)) {
            Ok(r) if r.ok => Start::Started,
            _ => Start::Failed,
        }
    }

    fn state_dir(&self) -> &Path {
        &self.state_dir
    }
}

/// The window app to start: the AppImage this command came from (its
/// mount ends with this process), else `daal-desktop` beside it.
fn window_app() -> Result<PathBuf, Start> {
    #[cfg(target_os = "linux")]
    {
        let set = |k: &str| std::env::var_os(k).is_some_and(|v| !v.is_empty());
        if !set("DISPLAY") && !set("WAYLAND_DISPLAY") {
            return Err(Start::NoDisplay);
        }
        if let Some(a) = std::env::var_os("APPIMAGE").map(PathBuf::from).filter(|p| p.is_file()) {
            return Ok(a);
        }
    }
    let name = if cfg!(windows) { "daal-desktop.exe" } else { "daal-desktop" };
    std::env::current_exe()
        .ok()
        .and_then(|e| e.parent().map(|d| d.join(name)))
        .filter(|p| p.is_file())
        .ok_or(Start::NotInstalled)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::collections::VecDeque;

    /// Answers in order; records what was asked.
    struct Fake {
        answers: VecDeque<Result<Response, ClientError>>,
        asked: Vec<Cmd>,
        waits: Vec<Option<Duration>>,
        start: Start,
        started: bool,
        dir: tempfile::TempDir,
    }

    fn ok(v: Value) -> Result<Response, ClientError> {
        Ok(Response::ok(1, v))
    }
    fn err(c: &str) -> Result<Response, ClientError> {
        Ok(Response::err(1, c, None))
    }
    fn down() -> Result<Response, ClientError> {
        Err(ClientError::NotRunning)
    }

    impl Fake {
        fn new(answers: Vec<Result<Response, ClientError>>) -> Fake {
            Fake { answers: answers.into(), asked: vec![], waits: vec![], start: Start::NoDisplay, started: false, dir: tempfile::tempdir().unwrap() }
        }
    }

    impl Link for Fake {
        fn ask(&mut self, cmd: Cmd, w: Option<Duration>) -> Result<Response, ClientError> {
            self.asked.push(cmd);
            self.waits.push(w);
            self.answers.pop_front().unwrap_or(Err(ClientError::BadAnswer))
        }
        fn start(&mut self) -> Start {
            self.started = true;
            self.start
        }
        fn state_dir(&self) -> &Path {
            self.dir.path()
        }
    }

    fn run(f: &mut Fake, line: &str) -> Report {
        let p = crate::args::parse(line.split_whitespace()).unwrap();
        run_verb(f, &p.global, Locale::En, &p.verb)
    }

    fn code_of(answers: Vec<Result<Response, ClientError>>, line: &str) -> i32 {
        run(&mut Fake::new(answers), line).code
    }

    fn verdict(kind: i64) -> Value {
        serde_json::json!({ "verdict": { "Kind": kind, "Fingerprint": "ab:cd", "HexEN": "apple banana", "HexFA": "سیب موز", "RouteCount": 2, "Reason": "publisher_revoked" } })
    }

    /// `daal address` (M6): prints the address alone (a script can pipe
    /// it), never starts a window, and a box with no keyring is refused.
    #[test]
    fn address_prints_the_address_or_says_why_not() {
        let mut f = Fake::new(vec![ok(serde_json::json!({"address":"daal1qqexample","fingerprint":"ab"}))]);
        let r = run(&mut f, "address");
        assert_eq!((r.code, r.out.clone()), (0, vec!["daal1qqexample".to_string()]));
        assert_eq!(f.asked, vec![Cmd::Address]);
        let r = run(&mut Fake::new(vec![ok(serde_json::json!({"address":"daal1qqexample"}))]), "--json address");
        assert_eq!(r.out, vec![r#"{"address":"daal1qqexample"}"#.to_string()]);
        let r = run(&mut Fake::new(vec![err("ErrCustodyLocked")]), "address");
        assert_eq!(r.code, 6);
        assert!(r.err[0].contains("keyring"), "{:?}", r.err);
        assert_eq!(code_of(vec![err(code::WINDOW)], "address"), 1);
        let mut f = Fake::new(vec![down()]);
        assert_eq!(run(&mut f, "address").code, 3);
        assert!(!f.started, "nothing is started for an address");
        assert_eq!(code_of(vec![ok(serde_json::json!({"address":"not-an-address"}))], "address"), 1);
    }

    #[test]
    fn status_exit_codes() {
        let carrying = serde_json::json!({"state":"carrying","engine_ready":true,"proxy":{"listen":"127.0.0.1:8080"}});
        let idle = serde_json::json!({"state":"idle","engine_ready":true});
        assert_eq!(code_of(vec![ok(carrying.clone())], "status"), 0);
        assert_eq!(code_of(vec![ok(idle.clone())], "status"), 0);
        assert_eq!(code_of(vec![ok(carrying)], "status --check"), 0);
        assert_eq!(code_of(vec![ok(idle)], "status --check"), 1);
        assert_eq!(code_of(vec![down()], "status"), 3);
        assert_eq!(code_of(vec![Err(ClientError::Refused)], "status"), 1);
        let r = run(&mut Fake::new(vec![down()]), "status --json");
        assert_eq!(r.out, vec![r#"{"running":false}"#.to_string()]);
    }

    #[test]
    fn connect_exit_codes() {
        assert_eq!(code_of(vec![ok(serde_json::json!({"connected":true}))], "connect"), 0);
        assert_eq!(code_of(vec![ok(serde_json::json!({"connected":false,"verdict":"all_failed"}))], "connect"), 4);
        assert_eq!(code_of(vec![err(code::NOT_CARRIED)], "connect r1"), 4);
        assert_eq!(code_of(vec![err(code::NO_ROUTES)], "connect"), 4);
        assert_eq!(code_of(vec![err(code::ENGINE)], "connect"), 1);
        assert_eq!(code_of(vec![ok(serde_json::json!({"started":true}))], "connect --no-wait"), 0);
        // Nothing runs and no screen: a hint to use `daal run`.
        let mut f = Fake::new(vec![down()]);
        let r = run(&mut f, "connect");
        assert_eq!((r.code, f.started), (3, true));
        assert!(r.err[0].contains("daal run"));
        // --no-start: not even tried.
        let mut f = Fake::new(vec![down()]);
        assert_eq!((run(&mut f, "connect --no-start").code, f.started), (3, false));
        // Started: asked again.
        let mut f = Fake::new(vec![down(), ok(serde_json::json!({"connected":true}))]);
        f.start = Start::Started;
        assert_eq!(run(&mut f, "connect").code, 0);
        assert_eq!(f.asked.len(), 2);
    }

    /// The system proxy's settle wait is added to --timeout S (it is
    /// not the connect's time), and a text-mode "Connected" whose system
    /// proxy was not set says so on stderr.
    #[test]
    fn connect_timeout_and_the_system_proxy() {
        let settle = daal_desktop_core::sysproxy::SETTLE_WAIT;
        let mut f = Fake::new(vec![ok(serde_json::json!({"connected":true}))]);
        assert_eq!(run(&mut f, "connect --timeout 10").code, 0);
        assert_eq!(f.waits, vec![Some(Duration::from_secs(10) + settle)]);
        let mut f = Fake::new(vec![ok(serde_json::json!({"started":true}))]);
        run(&mut f, "connect --no-wait --timeout 10");
        assert_eq!(f.waits, vec![Some(Duration::from_secs(10))]);

        let r = run(&mut Fake::new(vec![ok(serde_json::json!({"connected":true,"system":"not_set"}))]), "connect");
        assert_eq!(r.code, 0);
        assert_eq!(r.out, vec![t(Locale::En, "connection.connected")]);
        assert_eq!(r.err, vec![t(Locale::En, "cli.system_proxy_not_set")]);
        assert_ne!(r.err[0], "cli.system_proxy_not_set", "the key has words");
        let r = run(&mut Fake::new(vec![ok(serde_json::json!({"connected":true,"system":"set"}))]), "connect");
        assert!(r.err.is_empty());
    }

    #[test]
    fn the_verdict_sentence_is_the_pages() {
        let r = run(&mut Fake::new(vec![ok(serde_json::json!({"connected":false,"verdict":"network_down"}))]), "connect");
        assert_eq!(r.err, vec![t(Locale::En, "auto.verdict.network_down")]);
    }

    #[test]
    fn disconnect_and_use_without_a_running_daal_write_the_wish() {
        let mut f = Fake::new(vec![down()]);
        connect_wish::record(f.dir.path(), &Event::PersonConnect(Way::Auto)).unwrap();
        assert_eq!(run(&mut f, "disconnect").code, 0);
        assert!(!connect_wish::load(f.dir.path()).want);
        let mut f = Fake::new(vec![down()]);
        assert_eq!(run(&mut f, "use r9").code, 0);
        assert_eq!(connect_wish::load(f.dir.path()).way, Way::Route { route_id: "r9".into() });
        assert_eq!(code_of(vec![ok(serde_json::json!({}))], "disconnect"), 0);
        assert_eq!(code_of(vec![err(code::FAILED)], "disconnect"), 1);
    }

    fn sbp() -> (tempfile::TempDir, String) {
        let d = tempfile::tempdir().unwrap();
        let p = d.path().join("a.sbp");
        std::fs::write(&p, b"bytes").unwrap();
        let s = p.to_string_lossy().into_owned();
        (d, s)
    }

    #[test]
    fn import_into_daal_run() {
        let (_d, p) = sbp();
        let headless = || ok(serde_json::json!({"mode":"headless"}));
        assert_eq!(code_of(vec![headless(), ok(verdict(0))], &format!("import {p}")), 0);
        assert_eq!(code_of(vec![headless(), ok(verdict(2))], &format!("import {p}")), 0);
        assert_eq!(code_of(vec![headless(), ok(verdict(3))], &format!("import {p}")), 6);
        assert_eq!(code_of(vec![headless(), err("ErrInvalidSignature")], &format!("import {p}")), 6);
        assert_eq!(code_of(vec![headless(), err("ErrCustodyLocked")], &format!("import {p}")), 6);
        assert_eq!(code_of(vec![headless(), err(code::ENGINE)], &format!("import {p}")), 1);
        assert_eq!(code_of(vec![headless(), err("ErrIo")], &format!("import {p}")), 1);
        // A first-seen sender: the words, and how to answer.
        let r = run(&mut Fake::new(vec![headless(), ok(verdict(1))]), &format!("import {p}"));
        assert_eq!(r.code, 5);
        assert!(r.out.iter().any(|l| l.contains("apple banana")));
        assert!(r.out.iter().any(|l| l.contains("daal trust ab:cd")));
        // The bytes travel, never the path or the name.
        let mut f = Fake::new(vec![headless(), ok(verdict(0))]);
        run(&mut f, &format!("import {p}"));
        match &f.asked[1] {
            Cmd::Import { name, b64 } => {
                assert!(name.is_empty());
                assert_eq!(b64.as_str(), "Ynl0ZXM=");
            }
            c => panic!("{c:?}"),
        }
        // A file that is not there.
        assert_eq!(code_of(vec![headless()], "import /nonexistent/x.sbp"), 1);
    }

    #[test]
    fn import_with_a_fingerprint() {
        let (_d, p) = sbp();
        let headless = || ok(serde_json::json!({"mode":"headless"}));
        let mut f = Fake::new(vec![headless(), ok(verdict(1)), ok(verdict(0))]);
        assert_eq!(run(&mut f, &format!("import {p} --trust-fingerprint AB-CD")).code, 0);
        assert_eq!(f.asked[2], Cmd::Trust { fp: "ab:cd".into(), decision: "trust".into() });
        let mut f = Fake::new(vec![headless(), ok(verdict(1)), ok(verdict(3))]);
        assert_eq!(run(&mut f, &format!("import {p} --trust-fingerprint ffff")).code, 6);
        assert_eq!(f.asked[2], Cmd::Trust { fp: "ab:cd".into(), decision: "cancel".into() });
    }

    #[test]
    fn import_while_the_window_runs_hands_the_file_over() {
        let (_d, p) = sbp();
        let window = || ok(serde_json::json!({"mode":"window"}));
        let mut f = Fake::new(vec![window(), ok(serde_json::json!({}))]);
        let r = run(&mut f, &format!("import {p}"));
        assert_eq!(r.code, 10);
        assert!(matches!(&f.asked[1], Cmd::OpenFile { .. }));
        // stdin cannot be handed to a window: the window is shown and
        // the person pointed there.
        let mut f = Fake::new(vec![window(), ok(serde_json::json!({}))]);
        assert_eq!(run(&mut f, "import -").code, 1);
        assert!(matches!(&f.asked[1], Cmd::Show { .. }));
    }

    #[test]
    fn trust_exit_codes() {
        assert_eq!(code_of(vec![ok(verdict(0))], "trust ab"), 0);
        assert_eq!(code_of(vec![ok(verdict(3))], "trust ab"), 6);
        assert_eq!(code_of(vec![ok(verdict(3))], "trust ab --cancel"), 0);
        assert_eq!(code_of(vec![err(code::NO_PROMPT)], "trust ab"), 1);
        let mut f = Fake::new(vec![err(code::WINDOW), ok(serde_json::json!({}))]);
        assert_eq!(run(&mut f, "trust ab").code, 1);
        assert!(matches!(&f.asked[1], Cmd::Show { .. }));
        assert_eq!(code_of(vec![down()], "trust ab"), 3);
    }

    #[test]
    fn the_other_verbs() {
        assert_eq!(code_of(vec![ok(serde_json::json!({"routes":[]}))], "routes"), 0);
        assert_eq!(code_of(vec![ok(serde_json::json!({"listen":"127.0.0.1:9"}))], "proxy"), 0);
        assert_eq!(code_of(vec![ok(serde_json::json!({"listen":""}))], "proxy"), 1);
        assert_eq!(code_of(vec![down()], "proxy"), 1);
        let r = run(&mut Fake::new(vec![ok(serde_json::json!({"listen":"127.0.0.1:9"}))]), "proxy --url");
        assert_eq!(r.out, vec!["http://127.0.0.1:9".to_string()]);
        assert_eq!(code_of(vec![ok(serde_json::json!({}))], "open"), 0);
        assert_eq!(code_of(vec![err(code::HEADLESS)], "open"), 8);
        assert_eq!(code_of(vec![ok(serde_json::json!({}))], "quit"), 0);
        assert_eq!(code_of(vec![err(code::BUSY)], "quit"), 9);
        assert_eq!(code_of(vec![down()], "quit"), 0);
        assert_eq!(code_of(vec![down()], "version"), 0);
        assert_eq!(code_of(vec![ok(serde_json::json!({}))], "use auto"), 0);
    }

    #[test]
    fn fingerprints_compare_as_typed() {
        assert!(same_fingerprint("AB:CD ef", "abcdef"));
        assert!(same_fingerprint("ab-cd-ef", "AB CD EF"));
        assert!(!same_fingerprint("abcdee", "abcdef"));
        assert!(!same_fingerprint("", ""));
    }
}
