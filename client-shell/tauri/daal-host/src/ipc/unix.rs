//! The control channel on Linux: a Unix socket `ctl.sock` (desktop
//! packaging spec M1.3).
//!
//! Where: `$XDG_RUNTIME_DIR/daal/`, else `/run/user/<uid>/daal/` when that
//! runtime directory exists and belongs to this user, else
//! `<state_dir>/run/`. Server and client use the same function, so a GUI
//! in the desktop session and a `daal` from `su` or cron find each other
//! whenever one of the first two exists for both. Never `/tmp`, never the
//! abstract namespace (which has no permissions at all).
//!
//! The directory is 0700 and must belong to this user with no group or
//! other bits, or Daal refuses to use it. The socket is made 0600 right
//! after the bind (the private folder covers the moment between), and a
//! stale one is unlinked only by the instance that holds the instance lock. Both ends check the other's uid with
//! SO_PEERCRED: the server drops a peer of another user, the client sends
//! nothing to a listener of another user (a squatted path).

use std::io::{Error, ErrorKind};
use std::os::unix::fs::{DirBuilderExt, MetadataExt, PermissionsExt};
use std::os::unix::net::{UnixListener, UnixStream};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, Instant};

use super::{ClientError, Handler, Limits, READ_TIMEOUT};

pub const SOCKET: &str = "ctl.sock";

/// `sun_path` holds 108 bytes with the NUL.
pub const MAX_SOCKET_PATH: usize = 107;

fn uid() -> u32 {
    nix::unistd::getuid().as_raw()
}

/// The directory the socket lives in, by the fixed order above. `env`
/// and `run_user_ok` are parameters so the order is tested.
pub fn socket_dir_with(
    xdg_runtime_dir: Option<PathBuf>,
    run_user: impl Fn() -> Option<PathBuf>,
    state_dir: &Path,
) -> PathBuf {
    if let Some(x) = xdg_runtime_dir.filter(|p| p.is_absolute()) {
        return x.join("daal");
    }
    if let Some(r) = run_user() {
        return r.join("daal");
    }
    state_dir.join("run")
}

/// `/run/user/<uid>` when it exists and belongs to this user.
fn run_user_dir() -> Option<PathBuf> {
    let p = PathBuf::from(format!("/run/user/{}", uid()));
    let m = std::fs::metadata(&p).ok()?;
    (m.is_dir() && m.uid() == uid()).then_some(p)
}

pub fn socket_dir(state_dir: &Path) -> PathBuf {
    socket_dir_with(std::env::var_os("XDG_RUNTIME_DIR").map(PathBuf::from), run_user_dir, state_dir)
}

pub fn socket_path(state_dir: &Path) -> PathBuf {
    socket_dir(state_dir).join(SOCKET)
}

/// Is `dir` private to `owner`: a directory (not a link) owned by it,
/// with no group or other bits?
pub fn dir_is_private(dir: &Path, owner: u32) -> std::io::Result<()> {
    let m = std::fs::symlink_metadata(dir)?;
    if !m.is_dir() {
        return Err(Error::new(ErrorKind::PermissionDenied, "the socket folder is not a folder"));
    }
    if m.uid() != owner {
        return Err(Error::new(ErrorKind::PermissionDenied, "the socket folder belongs to another user"));
    }
    if m.mode() & 0o077 != 0 {
        return Err(Error::new(ErrorKind::PermissionDenied, "the socket folder is open to others"));
    }
    Ok(())
}

/// Make the directory (0700) if it is missing, then check it.
fn prepare_dir(dir: &Path) -> std::io::Result<()> {
    if std::fs::symlink_metadata(dir).is_err() {
        std::fs::DirBuilder::new().recursive(true).mode(0o700).create(dir)?;
    }
    dir_is_private(dir, uid())
}

fn check_len(p: &Path) -> std::io::Result<()> {
    if p.as_os_str().len() > MAX_SOCKET_PATH {
        return Err(Error::new(ErrorKind::InvalidInput, "the socket path is too long"));
    }
    Ok(())
}

/// The uid of the process at the other end.
pub fn peer_uid(s: &UnixStream) -> std::io::Result<u32> {
    let cred = nix::sys::socket::getsockopt(s, nix::sys::socket::sockopt::PeerCredentials)
        .map_err(|e| Error::from_raw_os_error(e as i32))?;
    Ok(cred.uid())
}

/// May this peer talk to us: its uid, as SO_PEERCRED said, is ours. No
/// answer from SO_PEERCRED is a no.
pub fn peer_allowed(peer: std::io::Result<u32>, me: u32) -> bool {
    matches!(peer, Ok(u) if u == me)
}

/// Bind the socket. Call only while holding the instance lock: a socket
/// file already there is from a Daal that is gone, and is unlinked.
pub fn bind(state_dir: &Path) -> std::io::Result<UnixListener> {
    bind_in(&socket_dir(state_dir))
}

fn bind_in(dir: &Path) -> std::io::Result<UnixListener> {
    prepare_dir(dir)?;
    let p = dir.join(SOCKET);
    check_len(&p)?;
    match std::fs::remove_file(&p) {
        Err(e) if e.kind() != ErrorKind::NotFound => return Err(e),
        _ => {}
    }
    // No umask change (it is process-wide, and other threads already
    // run): the 0700 folder checked above keeps every other user out from
    // the moment of the bind, and the socket itself is made 0600 next.
    let l = UnixListener::bind(&p)?;
    std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o600))?;
    Ok(l)
}

/// Accept connections on a thread of its own. Peers of another user are
/// dropped unanswered.
pub fn serve(listener: UnixListener, handler: Arc<dyn Handler>) {
    let limits = Arc::new(Limits::default());
    let me = uid();
    let _ = std::thread::Builder::new().name("daal-ipc-accept".into()).spawn(move || {
        for s in listener.incoming() {
            let Ok(s) = s else { continue };
            if !peer_allowed(peer_uid(&s), me) {
                log::warn!("ipc: a connection from another user was dropped");
                continue;
            }
            let _ = s.set_read_timeout(Some(READ_TIMEOUT));
            super::spawn_conn(s, handler.clone(), limits.clone());
        }
    });
}

/// Connect to the instance's socket, trying for up to `retry_for` while
/// it is still binding, and check that it is this user's.
pub fn connect(state_dir: &Path, retry_for: Duration, answer_within: Option<Duration>) -> Result<UnixStream, ClientError> {
    let p = socket_path(state_dir);
    let end = Instant::now() + retry_for;
    let s = loop {
        match UnixStream::connect(&p) {
            Ok(s) => break s,
            Err(e) if matches!(e.kind(), ErrorKind::NotFound | ErrorKind::ConnectionRefused) => {
                if Instant::now() >= end {
                    return Err(ClientError::NotRunning);
                }
                std::thread::sleep(Duration::from_millis(100));
            }
            Err(e) => return Err(ClientError::Io(e)),
        }
    };
    if !peer_allowed(peer_uid(&s), uid()) {
        return Err(ClientError::Refused);
    }
    let _ = s.set_read_timeout(answer_within);
    Ok(s)
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::ipc::proto::{Cmd, Request};
    use crate::ipc::{exchange, CmdError};

    #[test]
    fn the_lookup_order_is_fixed() {
        let state = Path::new("/home/u/.local/share/daal");
        assert_eq!(
            socket_dir_with(Some("/run/user/1000".into()), || Some("/run/user/1000".into()), state),
            PathBuf::from("/run/user/1000/daal")
        );
        assert_eq!(socket_dir_with(None, || Some("/run/user/1000".into()), state), PathBuf::from("/run/user/1000/daal"));
        assert_eq!(socket_dir_with(None, || None, state), PathBuf::from("/home/u/.local/share/daal/run"));
        assert_eq!(socket_dir_with(Some("relative".into()), || None, state), PathBuf::from("/home/u/.local/share/daal/run"));
    }

    #[test]
    fn a_folder_open_to_others_is_refused() {
        let d = tempfile::tempdir().unwrap();
        let dir = d.path().join("daal");
        std::fs::DirBuilder::new().mode(0o755).create(&dir).unwrap();
        std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o755)).unwrap();
        let e = dir_is_private(&dir, uid()).unwrap_err();
        assert_eq!(e.kind(), ErrorKind::PermissionDenied);
        std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o700)).unwrap();
        assert!(dir_is_private(&dir, uid()).is_ok());
        // Wrong owner (simulated: we ask for another uid).
        assert!(dir_is_private(&dir, uid().wrapping_add(1)).is_err());
        // A link to a private folder is not accepted either.
        let link = d.path().join("link");
        std::os::unix::fs::symlink(&dir, &link).unwrap();
        assert!(dir_is_private(&link, uid()).is_err());
    }

    #[test]
    fn a_socket_path_longer_than_sun_path_is_refused() {
        assert!(check_len(&PathBuf::from(format!("/{}", "a".repeat(MAX_SOCKET_PATH)))).is_err());
        assert!(check_len(Path::new("/run/user/1000/daal/ctl.sock")).is_ok());
    }

    /// Both ends drop a peer of another user (simulated: the
    /// credentials a socketpair reports, compared with another uid) and
    /// a peer whose credentials cannot be read.
    #[test]
    fn a_peer_of_another_user_is_refused() {
        let (a, _b) = UnixStream::pair().unwrap();
        let me = uid();
        assert!(peer_allowed(peer_uid(&a), me));
        assert!(!peer_allowed(peer_uid(&a), me.wrapping_add(1)));
        assert!(!peer_allowed(Err(Error::other("no credentials")), me));
    }

    #[test]
    fn peer_credentials_name_this_user() {
        let (a, b) = UnixStream::pair().unwrap();
        assert_eq!(peer_uid(&a).unwrap(), uid());
        assert_eq!(peer_uid(&b).unwrap(), uid());
    }

    struct Echo;
    impl Handler for Echo {
        fn handle(&self, cmd: Cmd) -> Result<serde_json::Value, CmdError> {
            Ok(serde_json::json!({ "cmd": cmd.name() }))
        }
    }

    #[test]
    fn bind_serve_and_ask_over_a_real_socket() {
        let d = tempfile::tempdir().unwrap();
        let state = d.path().join("daal");
        // Force the state-dir fallback for this test's socket.
        let dir = socket_dir_with(None, || None, &state);
        let p = dir.join(SOCKET);
        // A socket left by a Daal that is gone is replaced.
        drop(bind_in(&dir).unwrap());
        assert!(p.exists());
        let l = bind_in(&dir).unwrap();
        assert_eq!(std::fs::metadata(&dir).unwrap().mode() & 0o777, 0o700);
        assert_eq!(std::fs::metadata(&p).unwrap().mode() & 0o777, 0o600);
        serve(l, Arc::new(Echo));
        let s = UnixStream::connect(&p).unwrap();
        let r = exchange(s, &Request { v: 1, id: 1, cmd: Cmd::Status }).unwrap();
        assert!(r.ok);
        assert_eq!(r.result.unwrap()["cmd"], "status");
    }
}
