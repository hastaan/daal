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

/// A panic wipe's shell part: the start-at-login entry and every
/// launcher Daal wrote (D12 b, D22).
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
    }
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
    if at == AtStart::Finished {
        shell_part();
    }
    at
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
}
