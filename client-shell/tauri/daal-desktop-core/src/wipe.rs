//! The panic wipe's order, and its marker (PANIC-WIPE-CRASH, walk
//! 2026-12-12).
//!
//! On the Sony a panic wipe while connected crashed the app and erased
//! nothing: the VPN service's teardown called into the engine just after
//! the wipe had shut it down, the Go side aborted the process, and the
//! state directory was never removed. Three things make a wipe end
//! wiped whatever happens:
//!
//! 1. **The marker first.** Before anything is removed, a marker is
//!    written beside the state directory (`<state_dir>.wipe-pending`;
//!    the Go side uses the same path, `core/abi/wipe_marker.go`). It
//!    holds a fixed line and nothing else. It is removed last, once the
//!    state directory is gone. A process killed in between leaves it,
//!    and the next start finishes the wipe ([`finish_pending`]) before
//!    anything is loaded: the shell's part here, the engine's part again
//!    in `engine_init`.
//! 2. **The VPN stopped before the engine is wiped** (`stop_vpn`, which
//!    on Android waits, bounded, for the service's teardown).
//! 3. **The state directory removed by the shell too**, after the
//!    engine's own wipe: an engine that was not running (it failed to
//!    start, or a crash took it) cannot wipe anything, and before this
//!    the wipe then left everything behind.
//!
//! After a wipe that removed the state, `restart` runs (the shell
//! reopens an empty operator database and starts a fresh engine on the
//! same directory), so the app lands on its first screen instead of
//! "Daal did not start" (WIPE-AFTER-CARD). A wipe that could not remove
//! the state never restarts anything: nothing may load what the person
//! asked to be gone.
//!
//! Pure std, no Tauri types: tested on any host.

use std::fs;
use std::io;
use std::path::{Path, PathBuf};

/// Appended to the state directory's path (`.../daal` ->
/// `.../daal.wipe-pending`). Must equal Go's `WipeMarkerSuffix`.
pub const MARKER_SUFFIX: &str = ".wipe-pending";

/// The marker's whole content (Go writes the same line).
pub const MARKER_BODY: &str = "daal wipe pending\n";

/// Where the marker for `state_dir` lives: beside it, never inside it
/// (the wipe deletes the directory).
pub fn marker_path(state_dir: &Path) -> PathBuf {
    let mut s = state_dir.as_os_str().to_os_string();
    // `.../daal/` and `.../daal` name the same directory.
    while s.len() > 1 && s.to_string_lossy().ends_with(std::path::MAIN_SEPARATOR) {
        let t = s.to_string_lossy();
        s = t[..t.len() - 1].into();
    }
    s.push(MARKER_SUFFIX);
    PathBuf::from(s)
}

/// The one sanity rule: never delete a directory whose path does not
/// say "daal" (the engine keeps the same rule).
pub fn state_dir_is_ours(state_dir: &Path) -> bool {
    state_dir.to_string_lossy().contains("daal")
}

/// Writes the marker and makes it durable (file and directory entry).
pub fn mark_pending(state_dir: &Path) -> io::Result<()> {
    use std::io::Write as _;
    let p = marker_path(state_dir);
    if let Some(parent) = p.parent() {
        fs::create_dir_all(parent)?;
    }
    let mut f = fs::OpenOptions::new().write(true).create(true).truncate(true).open(&p)?;
    f.write_all(MARKER_BODY.as_bytes())?;
    f.sync_all()?;
    drop(f);
    sync_parent(&p);
    Ok(())
}

/// Whether a wipe of `state_dir` was asked for and not finished.
pub fn is_pending(state_dir: &Path) -> bool {
    fs::symlink_metadata(marker_path(state_dir)).is_ok()
}

/// Removes the marker (absent is fine). Only once the state is gone.
pub fn clear_pending(state_dir: &Path) -> io::Result<()> {
    let p = marker_path(state_dir);
    match fs::remove_file(&p) {
        Ok(()) => {}
        Err(e) if e.kind() == io::ErrorKind::NotFound => {}
        Err(e) => return Err(e),
    }
    sync_parent(&p);
    Ok(())
}

fn sync_parent(p: &Path) {
    if let Some(parent) = p.parent() {
        if let Ok(d) = fs::File::open(parent) {
            let _ = d.sync_all();
        }
    }
}

/// Deletes the state directory (gone already is done). Refuses a path
/// that is not ours.
pub fn remove_state_dir(state_dir: &Path) -> io::Result<()> {
    if !state_dir_is_ours(state_dir) {
        return Err(io::Error::new(io::ErrorKind::PermissionDenied, "not a daal state directory"));
    }
    match fs::remove_dir_all(state_dir) {
        Ok(()) => Ok(()),
        Err(e) if e.kind() == io::ErrorKind::NotFound => Ok(()),
        Err(e) => Err(e),
    }
}

/// Earlier copies of the state kept beside it: when an update moved the
/// state into place over a directory that stood there, that directory
/// was kept as `<name>.superseded-<time>` (daal-wizard
/// `adopt_earlier_state`). It holds an older operator database and
/// engine state; a wipe that left it would not be one.
pub fn superseded_siblings(state_dir: &Path) -> Vec<PathBuf> {
    let (Some(parent), Some(name)) = (state_dir.parent(), state_dir.file_name()) else {
        return Vec::new();
    };
    let prefix = format!("{}.superseded-", name.to_string_lossy());
    let Ok(entries) = fs::read_dir(parent) else {
        return Vec::new();
    };
    entries
        .flatten()
        .filter(|e| e.file_name().to_string_lossy().starts_with(&prefix))
        .map(|e| e.path())
        .collect()
}

/// Removes the state directory and the earlier copies kept beside it.
fn remove_all_state(state_dir: &Path) {
    if let Err(e) = remove_state_dir(state_dir) {
        log::error!("panic_wipe: the state directory could not be removed: {}", e.kind());
    }
    for old in superseded_siblings(state_dir) {
        if let Err(e) = remove_state_dir(&old) {
            log::error!("panic_wipe: an earlier copy of the state could not be removed: {}", e.kind());
        }
    }
}

/// What one wipe did. Never carries a path or a secret.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Outcome {
    /// The state directory is gone.
    pub state_gone: bool,
    /// The engine's own wipe answered without an error.
    pub engine_ok: bool,
    /// The marker was written before anything was removed.
    pub marked: bool,
    /// `restart` ran (only when the state is gone).
    pub restarted: bool,
}

impl Outcome {
    /// The wipe as the person must be told: done only when the state is
    /// gone. An engine that said "not running" while the shell removed
    /// the directory itself is still a finished wipe.
    pub fn result(&self) -> Result<(), String> {
        if self.state_gone {
            Ok(())
        } else {
            Err("the wipe did not finish; it is finished at the next start".to_string())
        }
    }
}

/// A panic wipe, in its order:
///
/// 1. the marker;
/// 2. `stop_vpn` — the platform stops the tunnel and waits (bounded) for
///    its teardown, so nothing calls into the engine while it is wiped;
/// 3. `forget_secrets` — the shell's keys, custody blobs, staging and
///    journals (best effort, as before);
/// 4. `engine_wipe` — the engine shuts down and removes the state;
/// 5. the state directory removed by the shell as well;
/// 6. only if the state is gone: the marker removed, then `restart`.
///
/// Every step runs whatever the one before it answered.
pub fn run(
    state_dir: &Path,
    stop_vpn: impl FnOnce(),
    forget_secrets: impl FnOnce(),
    engine_wipe: impl FnOnce() -> Result<(), String>,
    restart: impl FnOnce(),
) -> Outcome {
    let marked = match mark_pending(state_dir) {
        Ok(()) => true,
        Err(e) => {
            // Not a reason to stop: the wipe matters more than the note.
            log::error!("panic_wipe: the wipe marker could not be written ({}); wiping anyway", e.kind());
            false
        }
    };
    stop_vpn();
    forget_secrets();
    let engine_ok = match engine_wipe() {
        Ok(()) => true,
        Err(e) => {
            log::warn!("panic_wipe: the engine's wipe answered an error; the shell removes the state itself: {e}");
            false
        }
    };
    remove_all_state(state_dir);
    let state_gone = !state_dir.exists() && superseded_siblings(state_dir).is_empty();
    let mut restarted = false;
    if state_gone {
        if let Err(e) = clear_pending(state_dir) {
            // The state is gone; the next start wipes an empty directory.
            log::warn!("panic_wipe: the wipe marker could not be removed: {}", e.kind());
        }
        restart();
        restarted = true;
    }
    Outcome { state_gone, engine_ok, marked, restarted }
}

/// What the start found.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AtStart {
    /// No wipe was pending.
    Nothing,
    /// A wipe had been cut off; it was finished now.
    Finished,
    /// A wipe had been cut off and could not be finished: the state is
    /// still there. Nothing of it may be loaded.
    Unfinished,
}

/// The first thing a start does, before the engine is loaded or the
/// operator database opened: finish a wipe that was cut off.
/// `forget_secrets` gets the chance to forget what lives outside the
/// state directory (desktop key-ring entries listed in the operator
/// database, the staging directory) before the directory goes.
pub fn finish_pending(state_dir: &Path, forget_secrets: impl FnOnce()) -> AtStart {
    if !is_pending(state_dir) {
        return AtStart::Nothing;
    }
    log::warn!("an interrupted wipe was found; finishing it before anything is loaded");
    forget_secrets();
    remove_all_state(state_dir);
    if state_dir.exists() || !superseded_siblings(state_dir).is_empty() {
        return AtStart::Unfinished;
    }
    if let Err(e) = clear_pending(state_dir) {
        log::warn!("the interrupted wipe was finished; its marker could not be removed: {}", e.kind());
    }
    AtStart::Finished
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::RefCell;

    fn state(t: &tempfile::TempDir) -> PathBuf {
        let d = t.path().join("daal");
        fs::create_dir_all(d.join("custody")).unwrap();
        fs::write(d.join("wizard.db"), b"servers").unwrap();
        fs::write(d.join("custody").join("k.blob"), b"key").unwrap();
        d
    }

    #[test]
    fn marker_sits_beside_the_state_and_says_nothing() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        assert_eq!(marker_path(&d), t.path().join("daal.wipe-pending"));
        let mut slash = d.clone().into_os_string();
        slash.push("/");
        assert_eq!(marker_path(Path::new(&slash)), t.path().join("daal.wipe-pending"));
        mark_pending(&d).unwrap();
        assert!(is_pending(&d));
        assert_eq!(fs::read_to_string(marker_path(&d)).unwrap(), MARKER_BODY);
        clear_pending(&d).unwrap();
        assert!(!is_pending(&d));
        clear_pending(&d).unwrap();
    }

    #[test]
    fn the_order_of_a_wipe() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        let steps = RefCell::new(Vec::<String>::new());
        let out = run(
            &d,
            || {
                assert!(is_pending(&d), "the marker comes before the VPN stop");
                steps.borrow_mut().push("stop_vpn".into());
            },
            || {
                assert!(d.join("wizard.db").exists(), "secrets are forgotten while the database can still list them");
                steps.borrow_mut().push("forget".into());
            },
            || {
                steps.borrow_mut().push("engine".into());
                fs::remove_dir_all(&d).map_err(|e| e.to_string())
            },
            || {
                assert!(!is_pending(&d), "the marker is cleared before the restart");
                assert!(!d.exists(), "nothing restarts over the old state");
                steps.borrow_mut().push("restart".into());
            },
        );
        assert_eq!(*steps.borrow(), ["stop_vpn", "forget", "engine", "restart"]);
        assert_eq!(out, Outcome { state_gone: true, engine_ok: true, marked: true, restarted: true });
        assert!(out.result().is_ok());
        assert!(!is_pending(&d));
    }

    /// An earlier copy of the state kept beside it by an update goes too;
    /// another app's directory next to it does not.
    #[test]
    fn earlier_copies_beside_the_state_are_wiped_too() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        let old = t.path().join("daal.superseded-1764000000");
        fs::create_dir_all(&old).unwrap();
        fs::write(old.join("wizard.db"), b"older servers").unwrap();
        let other = t.path().join("daalnotes");
        fs::create_dir_all(&other).unwrap();
        assert_eq!(superseded_siblings(&d), vec![old.clone()]);
        let out = run(&d, || {}, || {}, || Ok(()), || {});
        assert!(out.state_gone);
        assert!(!old.exists(), "the earlier copy outlived the wipe");
        assert!(other.exists(), "a directory that is not a copy of the state was touched");
        // And at the start that finishes a cut-off wipe.
        let d = state(&t);
        fs::create_dir_all(&old).unwrap();
        mark_pending(&d).unwrap();
        assert_eq!(finish_pending(&d, || {}), AtStart::Finished);
        assert!(!old.exists());
    }

    /// The engine was not running (it failed to start, or was already
    /// gone): its wipe refuses, the shell removes the state itself.
    #[test]
    fn an_engine_that_cannot_wipe_still_ends_wiped() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        let out = run(&d, || {}, || {}, || Err("engine_unavailable: not started".into()), || {});
        assert!(out.state_gone && !out.engine_ok && out.restarted);
        assert!(out.result().is_ok());
        assert!(!d.exists());
        assert!(!is_pending(&d));
    }

    /// A state directory that cannot be removed: the wipe says so, the
    /// marker stays for the next start, and nothing is restarted over
    /// the old state.
    #[test]
    fn a_wipe_that_cannot_remove_the_state_keeps_the_marker_and_restarts_nothing() {
        let t = tempfile::tempdir().unwrap();
        if t.path().to_string_lossy().contains("daal") {
            return; // the temp directory itself would pass the rule
        }
        let d = t.path().join("notours");
        fs::create_dir_all(&d).unwrap();
        let mut restarted = false;
        let out = run(&d, || {}, || {}, || Err("refused".into()), || restarted = true);
        assert!(!out.state_gone && !out.restarted && !restarted);
        assert!(out.result().is_err());
        assert!(is_pending(&d), "the next start must finish it");
    }

    /// A process killed after the marker (the Sony): the next start
    /// finishes the wipe before anything is loaded.
    #[test]
    fn an_interrupted_wipe_is_finished_at_the_next_start() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        mark_pending(&d).unwrap();
        // ... the process dies here ...
        let mut forgot = false;
        let at = finish_pending(&d, || {
            assert!(d.join("wizard.db").exists(), "forget runs while the list of keys is still readable");
            forgot = true;
        });
        assert_eq!(at, AtStart::Finished);
        assert!(forgot);
        assert!(!d.exists());
        assert!(!is_pending(&d));
        // A start with nothing pending touches nothing.
        fs::create_dir_all(&d).unwrap();
        assert_eq!(finish_pending(&d, || panic!("nothing is pending")), AtStart::Nothing);
        assert!(d.exists());
    }

    #[test]
    fn an_interrupted_wipe_that_cannot_be_finished_is_reported() {
        let t = tempfile::tempdir().unwrap();
        if t.path().to_string_lossy().contains("daal") {
            return; // the temp directory itself would pass the rule
        }
        let d = t.path().join("elsewhere");
        fs::create_dir_all(&d).unwrap();
        mark_pending(&d).unwrap();
        assert_eq!(finish_pending(&d, || {}), AtStart::Unfinished);
        assert!(is_pending(&d));
    }
}
