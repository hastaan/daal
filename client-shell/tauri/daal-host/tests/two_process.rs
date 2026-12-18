//! Two processes, one state directory (desktop packaging spec M1.3): the
//! second start finds the instance lock held, hands `show` to the first
//! over the control channel and exits 0. It never becomes the instance,
//! so it never starts a second engine (the app starts its engine only
//! after `claim_instance` returned, i.e. only in the instance).
//!
//! The second process is this test binary again, run with
//! `DAAL_HOST_SECOND` naming the state directory (`second_start` below is
//! a no-op otherwise).
#![cfg(unix)]

use std::path::PathBuf;
use std::process::Command;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::Duration;

use daal_host::instance::{self, Acquire};
use daal_host::ipc::{self, proto::Cmd, CmdError, Handler};

const SECOND: &str = "DAAL_HOST_SECOND";

#[derive(Default)]
struct Counting {
    shows: AtomicUsize,
}

impl Handler for Counting {
    fn handle(&self, cmd: Cmd) -> Result<serde_json::Value, CmdError> {
        match cmd {
            Cmd::Show { .. } => {
                self.shows.fetch_add(1, Ordering::SeqCst);
                Ok(serde_json::json!({}))
            }
            _ => Err(CmdError::new("unsupported")),
        }
    }
}

/// The second start, in its own process.
#[test]
fn second_start() {
    let Some(state) = std::env::var_os(SECOND).map(PathBuf::from) else { return };
    let code = match instance::acquire(&state).expect("lock file") {
        Acquire::Primary(_) => 3, // would start a second engine
        Acquire::Secondary => match ipc::request(&state, Cmd::Show { token: None }, ipc::CONNECT_RETRY, Some(Duration::from_secs(5))) {
            Ok(r) if r.ok => 0,
            _ => 4,
        },
    };
    std::process::exit(code);
}

#[test]
fn a_second_start_forwards_show_and_exits_0() {
    let d = tempfile::tempdir().unwrap();
    let runtime = d.path().join("run");
    std::fs::create_dir(&runtime).unwrap();
    // Both processes look in this runtime folder, never the real one.
    std::env::set_var("XDG_RUNTIME_DIR", &runtime);
    let state = d.path().join("daal");

    let guard = instance::acquire(&state).unwrap();
    assert!(guard.is_primary());
    let handler = Arc::new(Counting::default());
    let l = ipc::unix::bind(&state).unwrap();
    assert!(ipc::unix::socket_path(&state).starts_with(&runtime));
    ipc::unix::serve(l, handler.clone());

    let status = Command::new(std::env::current_exe().unwrap())
        .args(["--exact", "second_start", "--nocapture", "--test-threads=1"])
        .env(SECOND, &state)
        .env("XDG_RUNTIME_DIR", &runtime)
        .status()
        .unwrap();
    assert_eq!(status.code(), Some(0), "the second start forwards and exits 0");
    assert_eq!(handler.shows.load(Ordering::SeqCst), 1);
    drop(guard);
}
