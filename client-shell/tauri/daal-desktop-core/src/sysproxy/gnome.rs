//! GNOME's system proxy (`org.gnome.system.proxy`), through `gsettings`
//! (§3.1). Also what Unity, Cinnamon, Budgie and MATE read.
//!
//! Every call runs with `GSETTINGS_BACKEND=dconf`: without a reachable
//! dconf (no session bus, as at logout) gsettings otherwise falls back to
//! an in-memory backend, "succeeds", and writes nothing.
//!
//! While Daal is on, the SOCKS and FTP hosts are cleared (and saved and
//! restored like the rest): a SOCKS host left over from another tool
//! would be used, past Daal, by apps that prefer SOCKS.
//!
//! The tools run through [`Runner`], which the tests fake.

use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};

use super::{Backend, BackendKind, Fail, Listen, Saved, BYPASS, LOOPBACK};

pub const SCHEMA: &str = "org.gnome.system.proxy";

/// One tool call: the program, its argv, and the environment it gets.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Cmd {
    pub program: &'static str,
    pub args: Vec<String>,
    pub env: Vec<(&'static str, &'static str)>,
}

fn gsettings(args: &[&str]) -> Cmd {
    Cmd {
        program: "gsettings",
        args: args.iter().map(|s| s.to_string()).collect(),
        env: vec![("GSETTINGS_BACKEND", "dconf")],
    }
}

/// Runs a [`Cmd`]; `Ok(stdout)` when it exited 0.
pub trait Runner: Send {
    fn run(&mut self, cmd: &Cmd) -> Result<String, Fail>;
}

/// The real tools, each bounded to 5 s.
pub struct SystemRunner;

const TOOL_TIMEOUT: Duration = Duration::from_secs(5);

impl Runner for SystemRunner {
    fn run(&mut self, cmd: &Cmd) -> Result<String, Fail> {
        // From an AppImage the PC's gsettings must not load the image's
        // GLib (it would write to a memory store; see hostenv).
        let mut child = crate::hostenv::apply(&mut Command::new(cmd.program))
            .args(&cmd.args)
            .envs(cmd.env.iter().copied())
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::null())
            .spawn()
            .map_err(|_| Fail)?;
        let started = Instant::now();
        let status = loop {
            match child.try_wait() {
                Ok(Some(s)) => break s,
                Ok(None) if started.elapsed() < TOOL_TIMEOUT => std::thread::sleep(Duration::from_millis(10)),
                _ => {
                    let _ = child.kill();
                    let _ = child.wait();
                    return Err(Fail);
                }
            }
        };
        let mut out = String::new();
        if let Some(mut so) = child.stdout.take() {
            let _ = so.read_to_string(&mut out);
        }
        if status.success() {
            Ok(out)
        } else {
            Err(Fail)
        }
    }
}

/// Does `XDG_CURRENT_DESKTOP` name a desktop that reads
/// `org.gnome.system.proxy`?
pub fn is_gnome_desktop(xdg_current_desktop: &str) -> bool {
    xdg_current_desktop.split(':').any(|t| {
        let t = t.trim().to_ascii_lowercase();
        matches!(t.as_str(), "gnome" | "unity" | "cinnamon" | "x-cinnamon" | "budgie" | "mate")
    })
}

/// `gsettings list-keys org.gnome.system.proxy` works.
pub fn schema_present(r: &mut dyn Runner) -> bool {
    r.run(&gsettings(&["list-keys", SCHEMA])).is_ok()
}

/// The keys Daal writes, in the order they are saved and restored.
/// Values are kept as gsettings prints them (GVariant text), which is
/// also what `gsettings set` takes back.
pub const KEYS: [(&str, &str); 10] = [
    ("org.gnome.system.proxy", "mode"),
    ("org.gnome.system.proxy", "ignore-hosts"),
    ("org.gnome.system.proxy", "use-same-proxy"),
    ("org.gnome.system.proxy", "autoconfig-url"),
    ("org.gnome.system.proxy.http", "host"),
    ("org.gnome.system.proxy.http", "port"),
    ("org.gnome.system.proxy.https", "host"),
    ("org.gnome.system.proxy.https", "port"),
    ("org.gnome.system.proxy.socks", "host"),
    ("org.gnome.system.proxy.ftp", "host"),
];

/// The values of [`KEYS`], in that order.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct GnomeSaved {
    pub values: Vec<String>,
}

fn unquote(v: &str) -> &str {
    let v = v.trim();
    v.strip_prefix('\'').and_then(|s| s.strip_suffix('\'')).unwrap_or(v)
}

impl GnomeSaved {
    fn get(&self, i: usize) -> &str {
        self.values.get(i).map(|s| s.as_str()).unwrap_or("")
    }

    /// `mode` is manual and the HTTP proxy is `l`.
    pub fn points_at(&self, l: Listen) -> bool {
        unquote(self.get(0)) == "manual" && unquote(self.get(4)) == LOOPBACK && self.get(5).trim() == l.port.to_string()
    }

    /// GNOME's own defaults: no proxy.
    pub fn direct() -> GnomeSaved {
        GnomeSaved {
            values: [
                "'none'",
                "['localhost', '127.0.0.0/8', '::1']",
                "true",
                "''",
                "''",
                "0",
                "''",
                "0",
                "''",
                "''",
            ]
            .iter()
            .map(|s| s.to_string())
            .collect(),
        }
    }

    /// The mode the login entry's fallback puts back when Daal itself is
    /// gone: the saved mode, except that a saved `manual` (another proxy)
    /// becomes `none`, since the fallback restores the mode only and the
    /// hosts would still be Daal's.
    pub fn fallback_mode(&self) -> String {
        match unquote(self.get(0)) {
            "auto" => "'auto'".into(),
            _ => "'none'".into(),
        }
    }
}

/// The bypass list as a GVariant string array.
pub fn ignore_hosts() -> String {
    let items: Vec<String> = BYPASS.iter().map(|h| format!("'{h}'")).collect();
    format!("[{}]", items.join(", "))
}

pub struct GnomeBackend<R: Runner> {
    r: R,
}

impl<R: Runner> GnomeBackend<R> {
    pub fn new(r: R) -> Self {
        GnomeBackend { r }
    }

    pub fn runner(&self) -> &R {
        &self.r
    }

    fn set(&mut self, schema: &str, key: &str, value: &str) -> Result<(), Fail> {
        self.r.run(&gsettings(&["set", schema, key, value])).map(|_| ())
    }
}

impl<R: Runner> Backend for GnomeBackend<R> {
    fn kind(&self) -> BackendKind {
        BackendKind::Gnome
    }

    fn read(&mut self) -> Result<Saved, Fail> {
        let mut values = Vec::with_capacity(KEYS.len());
        for (schema, key) in KEYS {
            let out = self.r.run(&gsettings(&["get", schema, key]))?;
            values.push(out.trim().to_string());
        }
        Ok(Saved::Gnome(GnomeSaved { values }))
    }

    fn write_ours(&mut self, l: Listen) -> Result<(), Fail> {
        let host = format!("'{LOOPBACK}'");
        let port = l.port.to_string();
        // Hosts first, mode last: the switch to "manual" comes when
        // everything it points at is in place.
        self.set("org.gnome.system.proxy.http", "host", &host)?;
        self.set("org.gnome.system.proxy.http", "port", &port)?;
        self.set("org.gnome.system.proxy.https", "host", &host)?;
        self.set("org.gnome.system.proxy.https", "port", &port)?;
        self.set("org.gnome.system.proxy.socks", "host", "''")?;
        self.set("org.gnome.system.proxy.ftp", "host", "''")?;
        self.set(SCHEMA, "use-same-proxy", "false")?;
        self.set(SCHEMA, "autoconfig-url", "''")?;
        self.set(SCHEMA, "ignore-hosts", &ignore_hosts())?;
        self.set(SCHEMA, "mode", "'manual'")
    }

    fn write_saved(&mut self, s: &Saved) -> Result<(), Fail> {
        let Saved::Gnome(g) = s else { return Err(Fail) };
        if g.values.len() != KEYS.len() {
            return Err(Fail);
        }
        // Mode first: traffic stops coming to Daal's port at once.
        let mut first_err = None;
        for (i, (schema, key)) in KEYS.iter().enumerate() {
            if let Err(e) = self.set(schema, key, &g.values[i]) {
                first_err.get_or_insert(e);
            }
        }
        first_err.map_or(Ok(()), Err)
    }

    fn write_direct(&mut self) -> Result<(), Fail> {
        self.set(SCHEMA, "mode", "'none'")
    }

    fn direct(&self) -> Saved {
        Saved::Gnome(GnomeSaved::direct())
    }
}

// ---- the restore-at-login entry (§3.4) -------------------------------

/// `$XDG_CONFIG_HOME/autostart/daal-proxy-restore.desktop` (or
/// `~/.config/autostart/…`). Linux only: Windows has a RunOnce value
/// instead (windows.rs).
pub fn login_entry_path() -> Option<PathBuf> {
    if !cfg!(target_os = "linux") {
        return None;
    }
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".config")))?;
    Some(base.join("autostart").join("daal-proxy-restore.desktop"))
}

/// The script the entry runs with `sh -c`. `$0` is the entry's own path,
/// `$1` Daal's program, `$2` the mode to put back, `$3` Daal's port.
/// With Daal installed it runs `--restore-proxy` (the full restore from
/// the marker). Without it, it puts the mode back only while the HTTP
/// proxy is still Daal's, and deletes itself either way.
pub const FALLBACK_SCRIPT: &str = "[ -x \"$1\" ] && exec \"$1\" --restore-proxy; \
export GSETTINGS_BACKEND=dconf; \
if [ \"$(gsettings get org.gnome.system.proxy mode)\" = \"'manual'\" ] \
&& [ \"$(gsettings get org.gnome.system.proxy.http host)\" = \"'127.0.0.1'\" ] \
&& [ \"$(gsettings get org.gnome.system.proxy.http port)\" = \"$3\" ]; \
then gsettings set org.gnome.system.proxy mode \"$2\"; fi; \
rm -f \"$0\"";

/// One argument of a desktop entry's `Exec` key, quoted: inside double
/// quotes `"`, `` ` ``, `$` and `\` take a backslash (the Exec quoting
/// rule); `%` is doubled (field codes); then the string-value escape
/// doubles every backslash. `None` for what a line cannot hold.
pub fn exec_arg(s: &str) -> Option<String> {
    if s.contains(['\n', '\r', '\0']) {
        return None;
    }
    let mut q = String::with_capacity(s.len() + 2);
    q.push('"');
    for c in s.chars() {
        match c {
            '"' | '`' | '$' | '\\' => {
                q.push('\\');
                q.push(c);
            }
            '%' => q.push_str("%%"),
            _ => q.push(c),
        }
    }
    q.push('"');
    Some(q.replace('\\', "\\\\"))
}

/// The entry's text, or `None` when a path cannot be put on its line.
pub fn login_entry_text(exe: &Path, entry: &Path, mode: &str, port: u16) -> Option<String> {
    let args = [
        exec_arg(FALLBACK_SCRIPT)?,
        exec_arg(entry.to_str()?)?,
        exec_arg(exe.to_str()?)?,
        exec_arg(mode)?,
        exec_arg(&port.to_string())?,
    ];
    Some(format!(
        "[Desktop Entry]\nType=Application\nName=Daal\nNoDisplay=true\nX-GNOME-Autostart-enabled=true\nExec=sh -c {}\n",
        args.join(" ")
    ))
}
