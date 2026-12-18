//! Start at login (desktop packaging spec D11, D12, M1.4).
//!
//! One small module per OS, no new dependency:
//!
//! * Linux: `~/.config/autostart/daal.desktop` (`linux.rs`). Visible in
//!   GNOME's "Startup Applications" (no `NoDisplay`, owner 2026-12-17),
//!   so it can be turned off there too.
//! * Windows: `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value
//!   `Daal` = `"<exe>" --hidden` (`windows.rs`). Task Manager's "Startup
//!   apps" switch writes `StartupApproved\Run\Daal`; that is read, and
//!   only Daal's own switch clears it.
//!
//! The OS entry is the truth: no "enabled" preference is stored. Only
//! the fact that it was turned on once (`autostart_seeded` in the shell
//! prefs) is kept, so it is ON by default after install and stays off
//! once someone turns it off. Release builds only: a debug build or a
//! program run from a cargo `target/` directory never writes an entry,
//! or every `npm run dev` would put a login entry on the build machine.
//!
//! Self-heal (every start with the entry present) rewrites only the
//! program path when it moved (an AppImage moved, a reinstall), and
//! never turns back on an entry the person or the OS turned off.
//!
//! A panic wipe removes the entry (D12 b) and it stays off: the wipe
//! leaves `autostart_seeded` set (shell_prefs::after_wipe).

use std::path::{Path, PathBuf};

pub mod linux;
pub mod windows;

/// What `autostart_status` answers the page.
#[derive(Clone, Copy, Debug, PartialEq, Eq, serde::Serialize)]
pub struct Status {
    /// This OS has a start-at-login entry Daal can write.
    pub available: bool,
    /// Daal starts at login.
    pub enabled: bool,
    /// The entry is there but the person or the OS turned it off (Task
    /// Manager, GNOME's list): the switch reads off.
    pub blocked_by_os: bool,
}

#[cfg_attr(windows, allow(dead_code))]
const UNAVAILABLE: Status = Status { available: false, enabled: false, blocked_by_os: false };

/// The program the entries start: `$APPIMAGE` when set (the AppImage
/// file, not the mount it runs from), else this executable. The same
/// rule as the restore-at-login entry (`sysproxy::Paths`).
pub fn entry_exe() -> Option<PathBuf> {
    std::env::var_os("APPIMAGE")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| std::env::current_exe().ok())
}

/// A build that must never write a login entry (D12 a): a debug build,
/// or a program that runs from a cargo target directory, recognised by
/// cargo's own layout `…/target[-*]/[<triple>/]{debug,release}/…` (the
/// binary itself or a bundle under it). A folder merely named `target`
/// (an AppImage kept in `~/target/`) is not one.
pub fn is_dev_exe(debug_build: bool, exe: &Path) -> bool {
    if debug_build {
        return true;
    }
    let parts: Vec<String> = exe.components().map(|c| c.as_os_str().to_string_lossy().into_owned()).collect();
    let is_target = |s: &str| s == "target" || s.starts_with("target-");
    let is_profile = |s: Option<&String>| matches!(s.map(String::as_str), Some("debug" | "release"));
    // Only folders count, never the program's own file name.
    let dirs = parts.len().saturating_sub(1);
    (0..dirs).any(|i| {
        is_target(&parts[i]) && (is_profile(parts[..dirs].get(i + 1)) || is_profile(parts[..dirs].get(i + 2)))
    })
}

/// This process may write login entries and launchers.
pub fn release_build() -> bool {
    match entry_exe() {
        Some(exe) => !is_dev_exe(cfg!(debug_assertions), &exe),
        None => false,
    }
}

/// What the first start does about start at login (D12).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Seed {
    /// Turn it on and remember that it was.
    Create,
    /// An entry is already there (maybe turned off): only remember.
    MarkOnly,
    /// Already seeded, or a dev build: nothing.
    Nothing,
}

pub fn seed_action(seeded: bool, release: bool, entry_present: bool) -> Seed {
    if seeded || !release {
        Seed::Nothing
    } else if entry_present {
        Seed::MarkOnly
    } else {
        Seed::Create
    }
}

pub fn status() -> Status {
    #[cfg(target_os = "linux")]
    {
        match linux::entry_path() {
            Some(p) => linux::status_at(&p),
            None => UNAVAILABLE,
        }
    }
    #[cfg(windows)]
    {
        windows::status()
    }
    #[cfg(not(any(target_os = "linux", windows)))]
    {
        UNAVAILABLE
    }
}

/// Daal's Settings switch.
pub fn set(on: bool) -> Result<Status, String> {
    let exe = entry_exe().ok_or("no program path")?;
    #[cfg(target_os = "linux")]
    {
        let p = linux::entry_path().ok_or("no autostart folder")?;
        linux::set_at(&p, &exe, on).map_err(|e| format!("{:?}", e.kind()))?;
    }
    #[cfg(windows)]
    {
        windows::set(&exe, on).map_err(|rc| format!("registry error {rc}"))?;
    }
    #[cfg(not(any(target_os = "linux", windows)))]
    {
        let _ = (exe, on);
        return Err("not available here".into());
    }
    Ok(status())
}

/// An entry that is present and on, but names another program path:
/// rewrite the path. Anything turned off stays as it is.
pub fn self_heal() {
    let Some(exe) = entry_exe() else { return };
    #[cfg(target_os = "linux")]
    if let Some(p) = linux::entry_path() {
        if linux::heal_at(&p, &exe) {
            log::info!("autostart: the program path was brought up to date");
        }
    }
    #[cfg(windows)]
    if windows::heal(&exe) {
        log::info!("autostart: the program path was brought up to date");
    }
    #[cfg(not(any(target_os = "linux", windows)))]
    let _ = exe;
}

/// The panic wipe: the entry goes, whatever state it is in.
pub fn remove() {
    #[cfg(target_os = "linux")]
    if let Some(p) = linux::entry_path() {
        match std::fs::remove_file(&p) {
            Ok(()) => {}
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
            Err(_) => log::warn!("autostart: the entry was not removed"),
        }
    }
    #[cfg(windows)]
    if windows::remove().is_err() {
        log::warn!("autostart: the entry was not removed");
    }
}

/// At every start of a GUI process: seed once (release builds), then
/// self-heal. Returns whether the prefs flag must now be set.
pub fn at_start(seeded: bool) -> bool {
    let release = release_build();
    let present = {
        let s = status();
        s.enabled || s.blocked_by_os
    };
    let mark = match seed_action(seeded, release, present) {
        Seed::Create => match set(true) {
            Ok(_) => {
                log::info!("autostart: turned on (first start)");
                true
            }
            Err(e) => {
                log::warn!("autostart: not turned on: {e}");
                false
            }
        },
        Seed::MarkOnly => true,
        Seed::Nothing => false,
    };
    if release {
        self_heal();
    }
    mark
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn seed_logic() {
        // No flag, release, no entry: on.
        assert_eq!(seed_action(false, true, false), Seed::Create);
        // Flag set and the entry off (gone): stays off.
        assert_eq!(seed_action(true, true, false), Seed::Nothing);
        // An entry already there (perhaps turned off in the OS): only noted.
        assert_eq!(seed_action(false, true, true), Seed::MarkOnly);
        // Debug builds never seed.
        assert_eq!(seed_action(false, false, false), Seed::Nothing);
    }

    #[test]
    fn dev_programs_are_recognised() {
        assert!(is_dev_exe(true, Path::new("/usr/bin/daal-desktop")));
        assert!(is_dev_exe(false, Path::new("/home/u/daal/client-shell/tauri/src-tauri/target/release/daal-desktop")));
        assert!(is_dev_exe(false, Path::new("/src/client-shell/tauri/src-tauri/target-jammy/x86_64-unknown-linux-gnu/release/daal-desktop")));
        assert!(!is_dev_exe(false, Path::new("/usr/bin/daal-desktop")));
        assert!(!is_dev_exe(false, Path::new("/home/u/Apps/Daal_0.3.0_amd64.AppImage")));
        assert!(!is_dev_exe(false, Path::new(r"C:\Users\u\AppData\Local\Daal\daal-desktop.exe")));
        // A bundle under a target folder is a dev build too.
        assert!(is_dev_exe(false, Path::new("/home/u/daal/target/release/bundle/appimage/Daal_0.3.0_amd64.AppImage")));
        // Folders merely named like cargo's are not.
        assert!(!is_dev_exe(false, Path::new("/home/u/target/Daal_0.3.0_amd64.AppImage")));
        assert!(!is_dev_exe(false, Path::new("/home/u/target-apps/Daal_0.3.0_amd64.AppImage")));
        assert!(!is_dev_exe(false, Path::new("/home/u/target/release")));
        assert!(!is_dev_exe(false, Path::new("/home/u/target/apps/old/Daal.AppImage")));
    }
}
