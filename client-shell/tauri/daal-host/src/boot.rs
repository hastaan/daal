//! The parts of a desktop start the window app and `daal run` share
//! (desktop packaging spec M2.1): finishing a panic wipe that was cut
//! off, and the shell's own entries (start at login, launchers) a wipe
//! removes.

use std::path::Path;

use daal_desktop_core::shell_prefs::{self, Locale};
use daal_desktop_core::wipe::AtStart;
use daal_desktop_core::{autostart, sysproxy, wipe};

/// The icon sizes an AppImage writes beside its menu entry, the same
/// hicolor sizes the deb installs (the app's `shell.rs` embeds one PNG per
/// size; a test there keeps both in step).
pub const APPIMAGE_ICON_SIZES: [u32; 8] = [16, 24, 32, 48, 64, 128, 256, 512];

/// A panic wipe's shell part: the start-at-login entry, every launcher
/// Daal wrote (D12 b, D22) and, on Linux, the links that turn the
/// package's `daal.service` on for this user (`systemctl --user enable`).
pub fn wipe_entries() {
    autostart::remove();
    #[cfg(target_os = "linux")]
    {
        use daal_desktop_core::launcher;
        launcher::remove_all(
            launcher::desktop_dir_from_env().as_deref(),
            launcher::DataHome::from_env().as_ref(),
            &APPIMAGE_ICON_SIZES,
        );
        if let Some(units) = user_unit_dir() {
            let n = remove_service_links(&units);
            if n > 0 {
                log::info!("wipe: {n} service link(s) removed");
            }
        }
    }
}

/// Where the package installs the user unit.
#[cfg(target_os = "linux")]
const PACKAGE_UNIT: &str = "/usr/lib/systemd/user/daal.service";

/// `$XDG_CONFIG_HOME/systemd/user`, or `~/.config/systemd/user`.
#[cfg(target_os = "linux")]
fn user_unit_dir() -> Option<std::path::PathBuf> {
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(std::path::PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| std::env::var_os("HOME").map(|h| std::path::PathBuf::from(h).join(".config")))?;
    Some(base.join("systemd").join("user"))
}

/// Every `<units>/*.wants/daal.service` that is a link to the package's
/// unit (or to `/lib/…`, the same file on a merged /usr) is removed, as
/// `systemctl --user disable daal` would; no systemctl needed, best
/// effort. Anything else of that name (a unit the person wrote) stays.
/// Returns how many links went.
#[cfg(target_os = "linux")]
fn remove_service_links(units: &Path) -> usize {
    let Ok(dirs) = std::fs::read_dir(units) else { return 0 };
    let mut n = 0;
    for d in dirs.flatten() {
        if !d.file_name().to_string_lossy().ends_with(".wants") {
            continue;
        }
        let link = d.path().join("daal.service");
        let Ok(to) = std::fs::read_link(&link) else { continue };
        let ours = to == Path::new(PACKAGE_UNIT) || to == Path::new("/lib/systemd/user/daal.service");
        if ours && std::fs::remove_file(&link).is_ok() {
            n += 1;
        }
    }
    n
}

/// After a wipe: a fresh prefs file that says "already seeded", so
/// neither the login entry nor a launcher comes back (owner: off after a
/// panic wipe). `locale`: the language to keep, if known.
pub fn after_wipe_prefs(state_dir: &Path, locale: Option<Locale>) {
    if let Err(e) = shell_prefs::save(state_dir, &shell_prefs::after_wipe(locale)) {
        log::warn!("shell prefs not saved after the wipe: {:?}", e.kind());
    }
}

/// A panic wipe that was cut off (the program was killed in the middle):
/// finished before the engine is loaded or the operator database opened.
/// Call after `sysproxy::global` made this process's owner: its lock file
/// sits inside the state directory (Windows cannot remove an open file),
/// so the owner lets go of it for the wipe and takes it again after.
/// `shell_part` runs only when a wipe was finished here (the entries
/// gone, nothing seeded again).
pub fn finish_interrupted_wipe(state_dir: &Path, shell_part: impl FnOnce()) -> AtStart {
    finish_interrupted_wipe_with(state_dir, || crate::wizard::forget_secrets_without_db(state_dir), shell_part)
}

/// [`finish_interrupted_wipe`] with the secrets step given (the tests
/// never touch the real keyring or staging folder).
pub fn finish_interrupted_wipe_with(state_dir: &Path, forget_secrets: impl FnOnce(), shell_part: impl FnOnce()) -> AtStart {
    let owner = wipe::is_pending(state_dir).then(sysproxy::installed).flatten();
    if let Some(o) = &owner {
        let _ = o.restore_for_wipe();
    }
    let at = wipe::finish_pending(state_dir, forget_secrets);
    if let Some(o) = &owner {
        o.after_wipe();
    }
    match at {
        AtStart::Finished => shell_part(),
        // The state could not be removed (a file still locked on
        // Windows). The entries go anyway: the wipe may have been cut off
        // before its own step removed them. Nothing is written into the
        // state left behind; the start seeds nothing while a wipe is
        // pending (`seeding_allowed`).
        AtStart::Unfinished => wipe_entries(),
        AtStart::Nothing => {}
    }
    at
}

/// Whether a start may seed the login entry and the launchers (D12):
/// never while a wipe is pending or could not be finished. The prefs file
/// that says "already seeded" may be gone with the rest of the state, and
/// seeding then would undo the wipe (owner: off after a panic wipe).
pub fn seeding_allowed(state_dir: &Path, unfinished: bool) -> bool {
    !unfinished && !wipe::is_pending(state_dir)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_cut_off_wipe_is_finished_and_the_shell_part_runs_once() {
        let d = tempfile::tempdir().unwrap();
        let state = d.path().join("daal");
        std::fs::create_dir_all(&state).unwrap();
        std::fs::write(state.join("routes.db"), b"x").unwrap();
        // Nothing pending: nothing happens.
        let (mut ran, mut forgot) = (0, 0);
        assert_eq!(finish_interrupted_wipe_with(&state, || forgot += 1, || ran += 1), AtStart::Nothing);
        assert_eq!((ran, forgot), (0, 0));
        assert!(state.join("routes.db").exists());
        wipe::mark_pending(&state).unwrap();
        assert_eq!(finish_interrupted_wipe_with(&state, || forgot += 1, || ran += 1), AtStart::Finished);
        assert_eq!((ran, forgot), (1, 1));
        assert!(!state.join("routes.db").exists());
        assert!(!wipe::is_pending(&state));
    }

    #[cfg(target_os = "linux")]
    #[test]
    fn the_wipe_removes_the_service_links_to_the_package_unit_only() {
        use std::os::unix::fs::symlink;
        let d = tempfile::tempdir().unwrap();
        let units = d.path();
        for w in ["default.target.wants", "graphical-session.target.wants", "other.target.wants"] {
            std::fs::create_dir_all(units.join(w)).unwrap();
        }
        symlink(PACKAGE_UNIT, units.join("default.target.wants/daal.service")).unwrap();
        symlink("/lib/systemd/user/daal.service", units.join("graphical-session.target.wants/daal.service")).unwrap();
        // A unit of the person's own, linked from elsewhere: kept.
        symlink("/home/x/my-daal.service", units.join("other.target.wants/daal.service")).unwrap();
        assert_eq!(remove_service_links(units), 2);
        assert!(units.join("default.target.wants").exists());
        assert!(std::fs::symlink_metadata(units.join("default.target.wants/daal.service")).is_err());
        assert!(std::fs::symlink_metadata(units.join("other.target.wants/daal.service")).is_ok());
        // No unit dir at all: nothing to do.
        assert_eq!(remove_service_links(&units.join("missing")), 0);
    }

    #[test]
    fn nothing_is_seeded_while_a_wipe_is_pending_or_unfinished() {
        let d = tempfile::tempdir().unwrap();
        let state = d.path().join("daal");
        std::fs::create_dir_all(&state).unwrap();
        assert!(seeding_allowed(&state, false));
        assert!(!seeding_allowed(&state, true));
        wipe::mark_pending(&state).unwrap();
        assert!(!seeding_allowed(&state, false));
    }
}
