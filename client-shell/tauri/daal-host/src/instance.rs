//! One Daal per user (desktop packaging spec D7, D8).
//!
//! Linux: an `flock` on `<state_dir>.instance.lock`, BESIDE the state
//! directory like the wipe marker (a panic wipe deletes the directory,
//! never this file), and the same path whatever the environment: a GUI in
//! the desktop session and a `daal run` from `su`, cron or a container
//! shell take the same lock, so two engines never run on one state
//! directory. The kernel drops the lock when the process ends, however it
//! ends.
//!
//! Windows: a named mutex `Global\org.daal.desktop.<SID>` (no file). Per
//! user across every session, like the state directory (`%APPDATA%\daal`)
//! and the control pipe (`\\.\pipe\daal-<SID>`): the same user signed in
//! twice (console and Remote Desktop) runs one engine, and a second start
//! in the other session hands its request to it. Creating a mutex in the
//! Global namespace needs no privilege; its default DACL (the creator)
//! keeps other users from opening it.
//!
//! Taken at the top of the app's start, after `--restore-proxy` (which
//! only restores and exits) and before the system proxy's owner and the
//! engine. A second start never makes an owner: it would take
//! `sysproxy.lock` and run a recover while the first may still be
//! starting.

use std::path::{Path, PathBuf};

/// Appended to the state directory's path.
pub const LOCK_SUFFIX: &str = ".instance.lock";

/// `<state_dir>.instance.lock`, beside the directory.
pub fn lock_path(state_dir: &Path) -> PathBuf {
    let mut s = state_dir.as_os_str().to_os_string();
    while s.len() > 1 && s.to_string_lossy().ends_with(std::path::MAIN_SEPARATOR) {
        let t = s.to_string_lossy();
        s = t[..t.len() - 1].into();
    }
    s.push(LOCK_SUFFIX);
    PathBuf::from(s)
}

/// Held for the life of the first instance.
pub struct Guard {
    #[cfg(unix)]
    _file: std::fs::File,
    #[cfg(windows)]
    _mutex: win::Mutex,
}

pub enum Acquire {
    /// This process is the instance: keep the guard until exit.
    Primary(Guard),
    /// Another Daal of this user runs: hand it the request.
    Secondary,
}

impl Acquire {
    pub fn is_primary(&self) -> bool {
        matches!(self, Acquire::Primary(_))
    }
}

/// Take the instance lock for `state_dir`. An error (the lock file
/// cannot be opened) is returned; the caller decides (the app runs as
/// the instance then, as before the lock existed, and says so in the log).
#[cfg(unix)]
pub fn acquire(state_dir: &Path) -> std::io::Result<Acquire> {
    use std::os::unix::fs::OpenOptionsExt;
    let p = lock_path(state_dir);
    if let Some(dir) = p.parent() {
        std::fs::create_dir_all(dir)?;
    }
    let f = std::fs::OpenOptions::new()
        .create(true)
        .truncate(false)
        .write(true)
        .mode(0o600)
        .open(&p)?;
    match f.try_lock() {
        Ok(()) => Ok(Acquire::Primary(Guard { _file: f })),
        Err(std::fs::TryLockError::WouldBlock) => Ok(Acquire::Secondary),
        Err(std::fs::TryLockError::Error(e)) => Err(e),
    }
}

/// How long a start keeps trying a held lock while no control channel
/// is up. A `daal` command that finds no channel takes the lock and lets
/// it go at once, to see whether a Daal is still starting (it waits for
/// that Daal then); a start that met only that probe must not take
/// itself for a second instance, exit and leave no Daal at all.
pub const PROBE_GRACE: std::time::Duration = std::time::Duration::from_millis(300);

/// [`acquire`] for a start (the window app, `daal run`), never for the
/// CLI's probe. When the lock is held and no control socket exists, the
/// holder may be that probe: the lock is tried again for up to
/// [`PROBE_GRACE`]. A running Daal has its socket, so a second start
/// that has one to talk to is not delayed.
#[cfg(unix)]
pub fn acquire_for_start(state_dir: &Path) -> std::io::Result<Acquire> {
    acquire_patiently(state_dir, PROBE_GRACE, || crate::ipc::unix::socket_path(state_dir).exists())
}

/// Windows: only the CLI probes the lock, and there is no Windows CLI
/// (D26).
#[cfg(windows)]
pub fn acquire_for_start(state_dir: &Path) -> std::io::Result<Acquire> {
    acquire(state_dir)
}

#[cfg(unix)]
fn acquire_patiently(state_dir: &Path, grace: std::time::Duration, channel_up: impl Fn() -> bool) -> std::io::Result<Acquire> {
    let until = std::time::Instant::now() + grace;
    loop {
        match acquire(state_dir)? {
            Acquire::Secondary if std::time::Instant::now() < until && !channel_up() => {
                std::thread::sleep(std::time::Duration::from_millis(20));
            }
            a => return Ok(a),
        }
    }
}

#[cfg(windows)]
pub fn acquire(_state_dir: &Path) -> std::io::Result<Acquire> {
    let name = win::mutex_name(&crate::ipc::windows::user_sid()?);
    match win::Mutex::create(&name)? {
        Some(m) => Ok(Acquire::Primary(Guard { _mutex: m })),
        None => Ok(Acquire::Secondary),
    }
}

#[cfg(windows)]
#[allow(unsafe_code)]
mod win {
    use std::ffi::c_void;

    /// `Global\org.daal.desktop.<SID>`.
    pub fn mutex_name(sid: &str) -> String {
        format!(r"Global\org.daal.desktop.{sid}")
    }
    const ERROR_ALREADY_EXISTS: u32 = 183;

    #[link(name = "kernel32")]
    extern "system" {
        fn CreateMutexW(sa: *mut c_void, initial_owner: i32, name: *const u16) -> *mut c_void;
        fn GetLastError() -> u32;
        fn CloseHandle(h: *mut c_void) -> i32;
    }

    pub struct Mutex(*mut c_void);

    // SAFETY: a kernel handle, used by no thread but the owner's drop.
    unsafe impl Send for Mutex {}
    unsafe impl Sync for Mutex {}

    impl Mutex {
        /// Some(mutex) when this process created it; None when another
        /// process already holds one by that name.
        pub fn create(name: &str) -> std::io::Result<Option<Mutex>> {
            let w: Vec<u16> = name.encode_utf16().chain(std::iter::once(0)).collect();
            // SAFETY: a NUL-terminated name that lives across the call;
            // no security attributes (the session's default).
            let h = unsafe { CreateMutexW(std::ptr::null_mut(), 0, w.as_ptr()) };
            // SAFETY: read right after the call it describes.
            let err = unsafe { GetLastError() };
            if h.is_null() {
                return Err(std::io::Error::from_raw_os_error(err as i32));
            }
            if err == ERROR_ALREADY_EXISTS {
                // Global names are one namespace for every user: a mutex
                // another user made under our name is not a Daal of ours.
                let ours = crate::ipc::windows::kernel_object_is_ours(h);
                // SAFETY: our own handle to the existing mutex.
                unsafe { CloseHandle(h) };
                if !ours {
                    return Err(std::io::Error::new(
                        std::io::ErrorKind::PermissionDenied,
                        "the instance mutex belongs to another user",
                    ));
                }
                return Ok(None);
            }
            Ok(Some(Mutex(h)))
        }
    }

    impl Drop for Mutex {
        fn drop(&mut self) {
            // SAFETY: the handle this value owns, closed once.
            unsafe { CloseHandle(self.0) };
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_lock_lives_beside_the_state_directory() {
        assert_eq!(lock_path(Path::new("/home/u/.local/share/daal")), PathBuf::from("/home/u/.local/share/daal.instance.lock"));
        assert_eq!(lock_path(Path::new("/home/u/.local/share/daal/")), PathBuf::from("/home/u/.local/share/daal.instance.lock"));
    }

    /// A start that meets the CLI's brief probe still becomes the
    /// instance; one that meets a running Daal (its channel up) is a
    /// secondary at once.
    #[cfg(unix)]
    #[test]
    fn a_start_waits_out_a_probe_but_not_a_running_daal() {
        let d = tempfile::tempdir().unwrap();
        let state = d.path().join("daal");
        let probe = acquire(&state).unwrap();
        assert!(probe.is_primary());
        let t = std::thread::spawn(move || {
            std::thread::sleep(std::time::Duration::from_millis(60));
            drop(probe);
        });
        let started = std::time::Instant::now();
        assert!(acquire_patiently(&state, PROBE_GRACE, || false).unwrap().is_primary());
        assert!(started.elapsed() < PROBE_GRACE);
        t.join().unwrap();

        let d2 = tempfile::tempdir().unwrap();
        let state2 = d2.path().join("daal");
        let _running = acquire(&state2).unwrap();
        let started = std::time::Instant::now();
        assert!(!acquire_patiently(&state2, PROBE_GRACE, || true).unwrap().is_primary());
        assert!(started.elapsed() < std::time::Duration::from_millis(50));
        // No channel and a holder that stays: secondary after the grace.
        assert!(!acquire_patiently(&state2, std::time::Duration::from_millis(80), || false).unwrap().is_primary());
    }

    #[cfg(unix)]
    #[test]
    fn a_second_acquire_is_secondary_until_the_first_ends() {
        let d = tempfile::tempdir().unwrap();
        let state = d.path().join("daal");
        let first = acquire(&state).unwrap();
        assert!(first.is_primary());
        assert!(!acquire(&state).unwrap().is_primary());
        // A wipe deletes the state directory, never the lock.
        std::fs::create_dir_all(&state).unwrap();
        std::fs::remove_dir_all(&state).unwrap();
        assert!(lock_path(&state).exists());
        assert!(!acquire(&state).unwrap().is_primary());
        drop(first);
        assert!(acquire(&state).unwrap().is_primary());
    }
}
