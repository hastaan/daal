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

/// The webview's half of a wipe (its localStorage, client-ui
/// `lib/localTraces.ts`) has a marker of its own beside the state:
/// `<state_dir>.webview-wipe-pending`. A WebView commits localStorage
/// some seconds after a write, so a page that cleared it and was killed
/// at once (a person who erases and swipes Daal away) may come back with
/// the old values. The shell never clears this marker itself: the page
/// clears its storage at every start while it is there and tells the
/// shell (`wipe_webview_done`) only once that clear has had time to
/// reach the disk. It works across processes (a VPN-service-only process
/// that finished a cut-off wipe leaves it for the next page) and says
/// nothing but that a wipe happened.
///
/// Known limit (desktop): the page removes its keys; nothing removes the
/// webview's data directory (`%LOCALAPPDATA%\org.daal.desktop\EBWebView`,
/// `~/.local/share/org.daal.desktop`). Chromium's LevelDB keeps removed
/// values in its `.log` / `.ldb` files and WebKit's SQLite store in free
/// pages until a compaction, so the pinned route id, import origins and
/// the role answer may still be read from disk for a while after an
/// erase. The Windows uninstaller's "delete app data" removes that
/// directory.
pub const WEBVIEW_MARKER_SUFFIX: &str = ".webview-wipe-pending";

/// Where the webview's marker for `state_dir` lives.
pub fn webview_marker_path(state_dir: &Path) -> PathBuf {
    let p = marker_path(state_dir);
    let s = p.to_string_lossy();
    PathBuf::from(format!("{}{}", &s[..s.len() - MARKER_SUFFIX.len()], WEBVIEW_MARKER_SUFFIX))
}

/// Notes that the webview still has to clear its half.
pub fn mark_webview_pending(state_dir: &Path) -> io::Result<()> {
    write_durably(&webview_marker_path(state_dir))
}

/// Whether the webview still has to clear its half of a wipe.
pub fn webview_pending(state_dir: &Path) -> bool {
    fs::symlink_metadata(webview_marker_path(state_dir)).is_ok()
}

/// The page has cleared its half, and the clear has had time to reach
/// its storage.
pub fn clear_webview_pending(state_dir: &Path) -> io::Result<()> {
    remove_marker(&webview_marker_path(state_dir))
}

/// The one sanity rule: never delete a directory whose path does not
/// say "daal" (the engine keeps the same rule).
pub fn state_dir_is_ours(state_dir: &Path) -> bool {
    state_dir.to_string_lossy().contains("daal")
}

/// Writes the marker and makes it durable (file and directory entry).
pub fn mark_pending(state_dir: &Path) -> io::Result<()> {
    write_durably(&marker_path(state_dir))
}

fn write_durably(p: &Path) -> io::Result<()> {
    use std::io::Write as _;
    if let Some(parent) = p.parent() {
        fs::create_dir_all(parent)?;
    }
    let mut f = fs::OpenOptions::new().write(true).create(true).truncate(true).open(p)?;
    f.write_all(MARKER_BODY.as_bytes())?;
    f.sync_all()?;
    drop(f);
    sync_parent(p);
    Ok(())
}

/// Whether a wipe of `state_dir` was asked for and not finished.
pub fn is_pending(state_dir: &Path) -> bool {
    fs::symlink_metadata(marker_path(state_dir)).is_ok()
}

/// Removes the marker (absent is fine). Only once the state is gone.
pub fn clear_pending(state_dir: &Path) -> io::Result<()> {
    remove_marker(&marker_path(state_dir))
}

fn remove_marker(p: &Path) -> io::Result<()> {
    match fs::remove_file(p) {
        Ok(()) => {}
        Err(e) if e.kind() == io::ErrorKind::NotFound => {}
        Err(e) => return Err(e),
    }
    sync_parent(p);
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
    with_retries(|| fs::remove_dir_all(state_dir), REMOVE_RETRY_WAITS, std::thread::sleep)
}

/// Windows: waits before each new try at removing the state. A file
/// another program has open for a moment (an antivirus scan of a file
/// the engine just wrote, the search indexer) makes a delete fail there;
/// it is let go of within a second or so. Elsewhere an open file never
/// stops a delete, so one try is all.
#[cfg(windows)]
const REMOVE_RETRY_WAITS: &[std::time::Duration] = &[
    std::time::Duration::from_millis(100),
    std::time::Duration::from_millis(250),
    std::time::Duration::from_millis(500),
    std::time::Duration::from_millis(1000),
];
#[cfg(not(windows))]
const REMOVE_RETRY_WAITS: &[std::time::Duration] = &[];

/// `remove` until it works or the waits run out; gone already is done.
fn with_retries(
    mut remove: impl FnMut() -> io::Result<()>,
    waits: &[std::time::Duration],
    mut sleep: impl FnMut(std::time::Duration),
) -> io::Result<()> {
    let mut waits = waits.iter();
    loop {
        match remove() {
            Ok(()) => return Ok(()),
            Err(e) if e.kind() == io::ErrorKind::NotFound => return Ok(()),
            Err(e) => match waits.next() {
                Some(w) => sleep(*w),
                None => return Err(e),
            },
        }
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
/// 1. the marker, and the webview's marker ([`WEBVIEW_MARKER_SUFFIX`],
///    left for the page to clear);
/// 2. `stop_vpn` — the platform stops the tunnel and waits (bounded) for
///    its teardown, so nothing calls into the engine while it is wiped;
/// 3. `forget_secrets` — the shell's keys, custody blobs, staging and
///    journals (best effort, as before);
/// 4. `release_files` — the shell lets go of every file it keeps open
///    under the state directory (the operator database and its -wal /
///    -shm). Windows refuses to delete an open file, so with the
///    database still open the directory stayed and the person was told
///    the erase was not confirmed (Windows VM, 2026-12-17). After
///    `forget_secrets`, which still reads the database;
/// 5. `engine_wipe` — the engine shuts down and removes the state;
///    the marker is written again after it (the shell's own steps are
///    not over);
/// 6. the state directory and its earlier copies removed by the shell;
/// 7. only if the state is gone: the marker removed, then `restart`.
///
/// Every step runs whatever the one before it answered.
pub fn run(
    state_dir: &Path,
    stop_vpn: impl FnOnce(),
    forget_secrets: impl FnOnce(),
    release_files: impl FnOnce(),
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
    if let Err(e) = mark_webview_pending(state_dir) {
        log::warn!("panic_wipe: the webview's wipe marker could not be written: {}", e.kind());
    }
    stop_vpn();
    forget_secrets();
    release_files();
    let engine_ok = match engine_wipe() {
        Ok(()) => true,
        Err(e) => {
            log::warn!("panic_wipe: the engine's wipe answered an error; the shell removes the state itself: {e}");
            false
        }
    };
    // The shell's steps are not over: whatever the engine did with the
    // marker (an older engine clears it as soon as its own directory is
    // gone), it stands again until the earlier copies beside the state
    // are gone too.
    if marked {
        if let Err(e) = mark_pending(state_dir) {
            log::warn!("panic_wipe: the wipe marker could not be written again: {}", e.kind());
        }
    }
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
    // The page clears its half at its next start, whichever process
    // finishes this one.
    if let Err(e) = mark_webview_pending(state_dir) {
        log::warn!("the webview's wipe marker could not be written: {}", e.kind());
    }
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
                assert!(d.exists(), "files are let go of before anything removes the state");
                steps.borrow_mut().push("release".into());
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
        assert_eq!(*steps.borrow(), ["stop_vpn", "forget", "release", "engine", "restart"]);
        assert_eq!(out, Outcome { state_gone: true, engine_ok: true, marked: true, restarted: true });
        assert!(out.result().is_ok());
        assert!(!is_pending(&d));
        // The webview's half is the page's to clear, not the shell's.
        assert!(webview_pending(&d));
        assert_eq!(webview_marker_path(&d), t.path().join("daal.webview-wipe-pending"));
        assert_eq!(fs::read_to_string(webview_marker_path(&d)).unwrap(), MARKER_BODY);
        clear_webview_pending(&d).unwrap();
        assert!(!webview_pending(&d), "a second read after the page's answer must say nothing is pending");
        clear_webview_pending(&d).unwrap();
    }

    /// The engine's wipe removed the state AND the marker (an engine
    /// that clears what it finds), and an earlier copy of the state
    /// beside it cannot be removed: the marker stands, so the next start
    /// finishes the wipe (review A-safety-3).
    #[cfg(unix)]
    #[test]
    fn the_marker_stands_until_the_shells_own_steps_are_done() {
        use std::os::unix::fs::PermissionsExt;
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        let old = t.path().join("daal.superseded-1764000000");
        let inner = old.join("inner");
        fs::create_dir_all(&inner).unwrap();
        fs::write(inner.join("wizard.db"), b"older servers").unwrap();
        fs::set_permissions(&inner, fs::Permissions::from_mode(0o500)).unwrap();
        if fs::remove_file(inner.join("wizard.db")).is_ok() {
            // Running as a user the permission does not stop (root).
            return;
        }
        let out = run(
            &d,
            || {},
            || {},
            || {},
            || {
                fs::remove_dir_all(&d).map_err(|e| e.to_string())?;
                clear_pending(&d).map_err(|e| e.to_string())
            },
            || panic!("nothing restarts while an earlier copy is left"),
        );
        let still_pending = is_pending(&d);
        fs::set_permissions(&inner, fs::Permissions::from_mode(0o700)).unwrap();
        assert!(!out.state_gone && !out.restarted);
        assert!(out.result().is_err());
        assert!(still_pending, "the marker was gone while an earlier copy of the state survived");
        // The next start finishes it.
        assert_eq!(finish_pending(&d, || {}), AtStart::Finished);
        assert!(!old.exists());
    }

    /// A cut-off wipe finished at start leaves the webview's marker for
    /// the page, even when the wipe that was cut off never wrote it.
    #[test]
    fn a_wipe_finished_at_start_leaves_the_page_its_half() {
        let t = tempfile::tempdir().unwrap();
        let d = state(&t);
        mark_pending(&d).unwrap();
        assert!(!webview_pending(&d));
        assert_eq!(finish_pending(&d, || {}), AtStart::Finished);
        assert!(webview_pending(&d));
        // Nothing pending: nothing written.
        clear_webview_pending(&d).unwrap();
        assert_eq!(finish_pending(&d, || {}), AtStart::Nothing);
        assert!(!webview_pending(&d));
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
        let out = run(&d, || {}, || {}, || {}, || Ok(()), || {});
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
        let out = run(&d, || {}, || {}, || {}, || Err("engine_unavailable: not started".into()), || {});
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
        let out = run(&d, || {}, || {}, || {}, || Err("refused".into()), || restarted = true);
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

    /// Windows: a delete that fails while another program has a file
    /// open is tried again after each wait, and stops at the last one.
    #[test]
    fn removing_the_state_is_tried_again_after_each_wait() {
        use std::time::Duration;
        let waits = [Duration::from_millis(1), Duration::from_millis(2), Duration::from_millis(3)];
        let busy = || io::Error::new(io::ErrorKind::PermissionDenied, "in use");
        // Fails twice, then works.
        let (mut tries, mut slept) = (0, Vec::new());
        let r = with_retries(
            || {
                tries += 1;
                if tries < 3 { Err(busy()) } else { Ok(()) }
            },
            &waits,
            |d| slept.push(d),
        );
        assert!(r.is_ok());
        assert_eq!(tries, 3);
        assert_eq!(slept, waits[..2]);
        // Never works: one try per wait plus the first, then the error.
        let (mut tries, mut slept) = (0, 0);
        let r = with_retries(
            || {
                tries += 1;
                Err(busy())
            },
            &waits,
            |_| slept += 1,
        );
        assert_eq!(r.unwrap_err().kind(), io::ErrorKind::PermissionDenied);
        assert_eq!((tries, slept), (4, 3));
        // Gone already: done, no wait.
        let r = with_retries(|| Err(io::Error::from(io::ErrorKind::NotFound)), &waits, |_| panic!("no wait"));
        assert!(r.is_ok());
        // No waits (Linux): one try.
        let mut tries = 0;
        let r = with_retries(
            || {
                tries += 1;
                Err(busy())
            },
            &[],
            |_| panic!("no wait"),
        );
        assert!(r.is_err());
        assert_eq!(tries, 1);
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
