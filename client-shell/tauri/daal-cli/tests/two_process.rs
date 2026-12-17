//! Two processes (desktop packaging spec M2.2, M2.3): `daal run` as the
//! instance, with no window and an engine that is not there, and `daal`
//! commands talking to it over the control channel. Every folder (data,
//! config, runtime) is a temporary one; nothing reaches the real Daal,
//! the system proxy or a screen.
#![cfg(target_os = "linux")]

use std::path::{Path, PathBuf};
use std::process::{Child, Command, Output, Stdio};
use std::time::{Duration, Instant};

const DAAL: &str = env!("CARGO_BIN_EXE_daal");

struct Home {
    _dir: tempfile::TempDir,
    root: PathBuf,
    engine: PathBuf,
}

impl Home {
    fn new(engine: Option<PathBuf>) -> Home {
        let dir = tempfile::tempdir().unwrap();
        let root = dir.path().to_path_buf();
        for d in ["data", "config", "run", "home"] {
            std::fs::create_dir(root.join(d)).unwrap();
        }
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(root.join("run"), std::fs::Permissions::from_mode(0o700)).unwrap();
        // Not a library: the engine does not load, as when it is missing.
        let engine = engine.unwrap_or_else(|| {
            let p = root.join("not-an-engine.so");
            std::fs::write(&p, b"not an ELF file").unwrap();
            p
        });
        Home { _dir: dir, root, engine }
    }

    fn cmd(&self, args: &[&str]) -> Command {
        let mut c = Command::new(DAAL);
        c.args(args)
            .env_clear()
            .env("PATH", std::env::var_os("PATH").unwrap_or_default())
            .env("HOME", self.root.join("home"))
            .env("XDG_DATA_HOME", self.root.join("data"))
            .env("XDG_CONFIG_HOME", self.root.join("config"))
            .env("XDG_RUNTIME_DIR", self.root.join("run"))
            .env("DAAL_ENGINE_LIB", &self.engine)
            .env("LANG", "C")
            .stdin(Stdio::null());
        c
    }

    fn daal(&self, args: &[&str]) -> Output {
        self.cmd(args).output().unwrap()
    }

    fn run(&self) -> Running {
        let log = std::fs::File::create(self.root.join("run.log")).unwrap();
        Running(self.cmd(&["run", "--no-connect"]).stdout(Stdio::null()).stderr(log).spawn().unwrap())
    }

    fn socket(&self) -> PathBuf {
        self.root.join("run/daal/ctl.sock")
    }

    fn state(&self) -> PathBuf {
        self.root.join("data/daal")
    }

    /// Wait until `daal status` finds the instance.
    fn wait_up(&self) -> Output {
        let end = Instant::now() + Duration::from_secs(30);
        loop {
            let o = self.daal(&["status", "--json"]);
            if o.status.code() != Some(3) || Instant::now() > end {
                return o;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
    }
}

/// `daal run` in the test: killed when the test ends, also when it fails
/// half-way (its temporary folders go with the test).
struct Running(Child);

impl Drop for Running {
    fn drop(&mut self) {
        let _ = self.0.kill();
        let _ = self.0.wait();
    }
}

impl std::ops::Deref for Running {
    type Target = Child;
    fn deref(&self) -> &Child {
        &self.0
    }
}

impl std::ops::DerefMut for Running {
    fn deref_mut(&mut self) -> &mut Child {
        &mut self.0
    }
}

fn code(o: &Output) -> i32 {
    o.status.code().unwrap_or(-1)
}

fn wait_exit(c: &mut Child) -> Option<i32> {
    let end = Instant::now() + Duration::from_secs(20);
    loop {
        if let Some(s) = c.try_wait().unwrap() {
            return s.code();
        }
        if Instant::now() > end {
            let _ = c.kill();
            return None;
        }
        std::thread::sleep(Duration::from_millis(50));
    }
}

fn json(o: &Output) -> serde_json::Value {
    serde_json::from_slice(&o.stdout).unwrap_or(serde_json::Value::Null)
}

fn no_address_in(p: &Path) {
    let s = std::fs::read_to_string(p).unwrap_or_default();
    assert!(!s.contains("203.0.113"), "{s}");
}

#[test]
fn daal_run_answers_every_verb_and_quits() {
    let h = Home::new(None);
    assert_eq!(code(&h.daal(&["status"])), 3, "nothing runs yet");
    let mut run = h.run();
    let st = h.wait_up();
    assert_eq!(code(&st), 0, "{}", String::from_utf8_lossy(&st.stderr));
    let v = json(&st);
    assert_eq!(v["mode"], "headless");
    assert_eq!(v["engine_ready"], false);
    assert_eq!(v["running"], true);
    assert!(h.socket().exists());

    // One instance: a second `daal run` stops at the lock.
    assert_eq!(code(&h.daal(&["run"])), 7);
    // No window to show.
    assert_eq!(code(&h.daal(&["open"])), 8);
    // The engine is not there: the commands that need it say so.
    let f = h.root.join("garbage.sbp");
    std::fs::write(&f, b"not a daal file").unwrap();
    let o = h.daal(&["import", f.to_str().unwrap()]);
    assert_eq!(code(&o), 1, "{}", String::from_utf8_lossy(&o.stderr));
    assert!(String::from_utf8_lossy(&o.stderr).contains("engine"));
    assert_eq!(code(&h.daal(&["import", "/nonexistent/x.sbp"])), 1);
    assert_eq!(code(&h.daal(&["trust", "abcd"])), 1);
    assert_eq!(code(&h.daal(&["connect", "--no-start"])), 1);
    assert_eq!(code(&h.daal(&["routes"])), 1);
    assert_eq!(code(&h.daal(&["proxy"])), 1);
    assert_eq!(code(&h.daal(&["status", "--check"])), 1);
    // The way only.
    assert_eq!(code(&h.daal(&["use", "r1"])), 0);
    let wish: serde_json::Value = serde_json::from_slice(&std::fs::read(h.state().join("desktop-connect.json")).unwrap()).unwrap();
    assert_eq!(wish["way"]["route_id"], "r1");
    let ver = h.daal(&["version", "--json"]);
    assert_eq!(code(&ver), 0);
    assert_eq!(json(&ver)["running"]["mode"], "headless");
    assert_eq!(code(&h.daal(&["disconnect"])), 0);

    // The normal exit.
    assert_eq!(code(&h.daal(&["quit"])), 0);
    assert_eq!(wait_exit(&mut run), Some(0));
    assert!(!h.socket().exists(), "the socket is removed");
    assert_eq!(code(&h.daal(&["status"])), 3);
    // Nothing set the system proxy.
    assert!(!h.state().join("sysproxy-saved.json").exists());
    no_address_in(&h.root.join("run.log"));
}

#[test]
fn a_signal_ends_daal_run_cleanly() {
    let h = Home::new(None);
    let mut run = h.run();
    assert_eq!(code(&h.wait_up()), 0);
    let k = Command::new("kill").args(["-TERM", &run.id().to_string()]).status().unwrap();
    assert!(k.success());
    assert_eq!(wait_exit(&mut run), Some(0));
    assert!(!h.socket().exists());
    // A signal is not a person saying "off": the wish stays as it was.
    assert_eq!(code(&h.daal(&["status"])), 3);
}

#[test]
fn nothing_running_and_no_screen() {
    let h = Home::new(None);
    // No window app beside the test binary, no screen: a hint, exit 3.
    let o = h.daal(&["connect"]);
    assert_eq!(code(&o), 3);
    assert!(String::from_utf8_lossy(&o.stderr).contains("daal run"));
    assert_eq!(code(&h.daal(&["quit"])), 0);
    assert_eq!(code(&h.daal(&["proxy"])), 1);
    assert_eq!(code(&h.daal(&["version"])), 0);
    assert_eq!(code(&h.daal(&["frobnicate"])), 2);
    let help = h.daal(&["help"]);
    assert_eq!(code(&help), 0);
    assert!(String::from_utf8_lossy(&help.stdout).contains("import FILE|-"));
    let fa = h.daal(&["--lang", "fa", "status"]);
    assert_eq!(code(&fa), 3);
    assert!(String::from_utf8_lossy(&fa.stdout).contains("دال"));
}

/// A socket another user's program holds is never written to. Here: a
/// socket that is this user's but not Daal's answers garbage, and the
/// client gives up with an error instead of hanging.
#[test]
fn a_stranger_on_the_socket_is_not_trusted() {
    let h = Home::new(None);
    std::fs::create_dir_all(h.socket().parent().unwrap()).unwrap();
    let l = std::os::unix::net::UnixListener::bind(h.socket()).unwrap();
    let t = std::thread::spawn(move || {
        use std::io::Write;
        if let Ok((mut s, _)) = l.accept() {
            let _ = s.write_all(b"HTTP/1.0 200 OK\n");
        }
    });
    let o = h.daal(&["status"]);
    assert_eq!(code(&o), 1);
    let _ = t.join();
}

/// The release script runs this against the built engine:
/// `DAAL_TEST_ENGINE_LIB=…/libdaalcore.so cargo test -p daal-cli -- --ignored`.
#[test]
#[ignore]
fn with_the_real_engine_sigterm_leaves_nothing_behind() {
    let lib = PathBuf::from(std::env::var_os("DAAL_TEST_ENGINE_LIB").expect("DAAL_TEST_ENGINE_LIB"));
    let h = Home::new(Some(lib));
    let mut run = h.run();
    let st = h.wait_up();
    assert_eq!(code(&st), 0);
    assert_eq!(json(&st)["engine_ready"], true);
    let k = Command::new("kill").args(["-TERM", &run.id().to_string()]).status().unwrap();
    assert!(k.success());
    assert_eq!(wait_exit(&mut run), Some(0));
    assert!(!h.socket().exists());
    assert!(!h.state().join("sysproxy-saved.json").exists());
    no_address_in(&h.root.join("run.log"));
}
