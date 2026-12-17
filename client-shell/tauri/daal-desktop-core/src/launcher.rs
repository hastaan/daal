//! Linux launchers the app writes for itself (owner decision of
//! 2026-12-17, spec D22 and M3.5 b): a desktop shortcut, and for an
//! AppImage its own menu entry and icons.
//!
//! * **Desktop shortcut.** On the first start of a release build, if the
//!   person's desktop folder exists (`XDG_DESKTOP_DIR` from
//!   `user-dirs.dirs`, whose name is localized, else `~/Desktop`) and no
//!   Daal launcher is there yet, `daal.desktop` is written there,
//!   made executable and marked trusted (`gio set … metadata::trusted
//!   true`, what GNOME's desktop icons call "Allow Launching").
//! * **AppImage menu entry.** An AppImage installs nothing, so GNOME has
//!   no menu entry and no icon to match its window. From `$APPIMAGE` the
//!   app writes `~/.local/share/applications/daal-desktop.desktop`
//!   (`StartupWMClass=daal-desktop`, the window's app id) and the hicolor
//!   icons under `~/.local/share/icons/`. Its program path is
//!   self-healed when the AppImage moves.
//!
//! Each is written once (`launcher_seeded` in the shell prefs): a person
//! who deletes the shortcut keeps it deleted. A panic wipe removes them
//! (a Daal icon on the desktop says what the PC has) and they stay gone.

use std::path::{Path, PathBuf};

use crate::sysproxy::gnome::exec_arg;

pub const SHORTCUT_FILE: &str = "daal.desktop";
pub const MENU_FILE: &str = "daal-desktop.desktop";
pub const ICON_NAME: &str = "daal-desktop";
/// Marks a file as written by Daal, so the wipe removes only its own.
pub const OURS_KEY: &str = "X-Daal-Launcher=1";

/// The desktop folder from the text of `user-dirs.dirs`
/// (`XDG_DESKTOP_DIR="$HOME/Desktop"`), else `<home>/Desktop`.
pub fn desktop_dir(home: &Path, user_dirs: Option<&str>) -> PathBuf {
    if let Some(text) = user_dirs {
        for l in text.lines() {
            let l = l.trim();
            let Some(v) = l.strip_prefix("XDG_DESKTOP_DIR=") else { continue };
            let v = v.trim().trim_matches('"');
            if let Some(rest) = v.strip_prefix("$HOME") {
                let rest = rest.trim_start_matches('/');
                // `$HOME/` alone means the home itself: no desktop folder.
                return if rest.is_empty() { home.to_path_buf() } else { home.join(rest) };
            }
            if v.starts_with('/') {
                return PathBuf::from(v);
            }
        }
    }
    home.join("Desktop")
}

/// The entry text. `menu`: the AppImage's menu entry (with Categories);
/// otherwise the desktop shortcut.
pub fn entry_text(exe: &Path, menu: bool) -> Option<String> {
    let exec = exec_arg(exe.to_str()?)?;
    let mut t = format!(
        "[Desktop Entry]\nType=Application\nName=Daal\nName[fa]=دال\nExec={exec} %f\nIcon={ICON_NAME}\nTerminal=false\nStartupNotify=true\nStartupWMClass={ICON_NAME}\n"
    );
    if menu {
        t.push_str("Categories=Network;\n");
    }
    t.push_str(OURS_KEY);
    t.push('\n');
    Some(t)
}

/// Is there a Daal launcher on the desktop already (ours, or one the
/// person dragged there from the menu)?
pub fn shortcut_present(desktop: &Path) -> bool {
    ["daal.desktop", "Daal.desktop", MENU_FILE].iter().any(|n| desktop.join(n).exists())
}

fn write_exec(p: &Path, text: &str) -> std::io::Result<()> {
    if let Some(dir) = p.parent() {
        std::fs::create_dir_all(dir)?;
    }
    crate::sysproxy::marker::write_atomic(p, text.as_bytes())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(p, std::fs::Permissions::from_mode(0o755))?;
    }
    Ok(())
}

/// Write the desktop shortcut if the folder exists and none is there.
/// Returns the path written.
pub fn write_shortcut(desktop: &Path, exe: &Path) -> Option<PathBuf> {
    if !desktop.is_dir() || shortcut_present(desktop) {
        return None;
    }
    let p = desktop.join(SHORTCUT_FILE);
    let text = entry_text(exe, false)?;
    write_exec(&p, &text).ok()?;
    trust(&p);
    Some(p)
}

/// `gio set [extra…] <p> metadata::trusted [value…]`, quietly. Best
/// effort: no `gio` (another desktop) is fine.
fn gio_trusted(p: &Path, before: &[&str], after: &[&str]) -> bool {
    let r = crate::hostenv::apply(&mut std::process::Command::new("gio"))
        .arg("set")
        .args(before)
        .arg(p)
        .arg("metadata::trusted")
        .args(after)
        .stdin(std::process::Stdio::null())
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .status();
    matches!(r, Ok(s) if s.success())
}

/// GNOME's desktop icons launch a `.desktop` file only once it is marked
/// trusted.
fn trust(p: &Path) {
    if !gio_trusted(p, &[], &["true"]) {
        log::info!("launcher: the shortcut was not marked trusted (no gio)");
    }
}

/// Drop the mark again before the file goes, so gvfs's metadata store
/// (`~/.local/share/gvfs-metadata`) keeps no entry naming it.
fn untrust(p: &Path) {
    let _ = gio_trusted(p, &["-t", "unset"], &[]);
}

/// Where the AppImage's menu entry and icons go.
#[derive(Clone, Debug)]
pub struct DataHome(pub PathBuf);

impl DataHome {
    pub fn from_env() -> Option<DataHome> {
        std::env::var_os("XDG_DATA_HOME")
            .map(PathBuf::from)
            .filter(|p| p.is_absolute())
            .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".local/share")))
            .map(DataHome)
    }
    pub fn menu_entry(&self) -> PathBuf {
        self.0.join("applications").join(MENU_FILE)
    }
    pub fn icon(&self, size: u32) -> PathBuf {
        self.0.join(format!("icons/hicolor/{size}x{size}/apps/{ICON_NAME}.png"))
    }
}

/// Write the AppImage's menu entry and its icons (`(size, png)` pairs).
pub fn integrate_appimage(home: &DataHome, appimage: &Path, icons: &[(u32, &[u8])]) -> bool {
    let Some(text) = entry_text(appimage, true) else { return false };
    let mut ok = write_exec(&home.menu_entry(), &text).is_ok();
    for (size, png) in icons {
        let p = home.icon(*size);
        if let Some(dir) = p.parent() {
            let _ = std::fs::create_dir_all(dir);
        }
        ok &= std::fs::write(&p, png).is_ok();
    }
    ok
}

/// The AppImage moved: bring the menu entry's program path up to date.
/// Only an entry Daal wrote, and only when it exists.
pub fn heal_appimage(home: &DataHome, appimage: &Path) -> bool {
    let p = home.menu_entry();
    let Ok(cur) = std::fs::read_to_string(&p) else { return false };
    if !cur.contains(OURS_KEY) {
        return false;
    }
    match entry_text(appimage, true) {
        Some(want) if want != cur => write_exec(&p, &want).is_ok(),
        _ => false,
    }
}

/// The panic wipe: every launcher Daal wrote goes (only files carrying
/// [`OURS_KEY`]; the package's own menu entry is not ours to remove).
pub fn remove_all(desktop: Option<&Path>, home: Option<&DataHome>, icon_sizes: &[u32]) {
    let ours = |p: &Path| std::fs::read_to_string(p).is_ok_and(|t| t.contains(OURS_KEY));
    if let Some(d) = desktop {
        let p = d.join(SHORTCUT_FILE);
        if ours(&p) {
            untrust(&p);
            let _ = std::fs::remove_file(&p);
        }
    }
    if let Some(h) = home {
        let p = h.menu_entry();
        if ours(&p) {
            let _ = std::fs::remove_file(&p);
            for s in icon_sizes {
                let _ = std::fs::remove_file(h.icon(*s));
            }
        }
    }
}

/// `$XDG_CONFIG_HOME/user-dirs.dirs` (or `~/.config/…`) and the home,
/// read from the environment.
pub fn desktop_dir_from_env() -> Option<PathBuf> {
    let home = PathBuf::from(std::env::var_os("HOME")?);
    let cfg = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .unwrap_or_else(|| home.join(".config"));
    let text = std::fs::read_to_string(cfg.join("user-dirs.dirs")).ok();
    let d = desktop_dir(&home, text.as_deref());
    // A desktop folder that is the home itself is no desktop folder.
    (d != home).then_some(d)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn desktop_folder_follows_user_dirs() {
        let home = Path::new("/home/u");
        assert_eq!(desktop_dir(home, None), PathBuf::from("/home/u/Desktop"));
        let fa = "# comment\nXDG_DOWNLOAD_DIR=\"$HOME/Downloads\"\nXDG_DESKTOP_DIR=\"$HOME/میز کار\"\n";
        assert_eq!(desktop_dir(home, Some(fa)), PathBuf::from("/home/u/میز کار"));
        assert_eq!(desktop_dir(home, Some("XDG_DESKTOP_DIR=\"/data/desk\"")), PathBuf::from("/data/desk"));
        assert_eq!(desktop_dir(home, Some("XDG_DESKTOP_DIR=\"$HOME/\"")), PathBuf::from("/home/u"));
    }

    #[test]
    fn entry_texts() {
        let t = entry_text(Path::new("/usr/bin/daal-desktop"), false).unwrap();
        assert!(t.contains("\nExec=\"/usr/bin/daal-desktop\" %f\n"), "{t}");
        assert!(t.contains("\nIcon=daal-desktop\n"));
        assert!(t.contains("\nStartupWMClass=daal-desktop\n"));
        assert!(t.contains("\nName[fa]=دال\n"));
        assert!(!t.contains("Categories"));
        assert!(!t.contains("Comment"), "no description on the device (D20)");
        let m = entry_text(Path::new("/home/u/Daal.AppImage"), true).unwrap();
        assert!(m.contains("\nCategories=Network;\n"));
    }

    #[test]
    fn shortcut_written_once_and_never_over_another() {
        let d = tempfile::tempdir().unwrap();
        let desk = d.path().join("Desktop");
        // No desktop folder: nothing.
        assert!(write_shortcut(&desk, Path::new("/usr/bin/daal-desktop")).is_none());
        std::fs::create_dir(&desk).unwrap();
        let p = write_shortcut(&desk, Path::new("/usr/bin/daal-desktop")).unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(std::fs::metadata(&p).unwrap().permissions().mode() & 0o777, 0o755);
        }
        // Already there: not written again.
        assert!(write_shortcut(&desk, Path::new("/usr/bin/daal-desktop")).is_none());
        // A launcher the person dragged from the menu counts too.
        std::fs::remove_file(&p).unwrap();
        std::fs::write(desk.join("Daal.desktop"), "[Desktop Entry]\n").unwrap();
        assert!(write_shortcut(&desk, Path::new("/usr/bin/daal-desktop")).is_none());
    }

    #[test]
    fn appimage_menu_entry_icons_heal_and_wipe() {
        let d = tempfile::tempdir().unwrap();
        let home = DataHome(d.path().join("share"));
        let png: &[u8] = b"\x89PNG fake";
        assert!(integrate_appimage(&home, Path::new("/home/u/Old/Daal.AppImage"), &[(32, png), (512, png)]));
        assert!(home.icon(512).is_file());
        assert!(heal_appimage(&home, Path::new("/home/u/Apps/Daal.AppImage")));
        let t = std::fs::read_to_string(home.menu_entry()).unwrap();
        assert!(t.contains("Exec=\"/home/u/Apps/Daal.AppImage\" %f"));
        assert!(!heal_appimage(&home, Path::new("/home/u/Apps/Daal.AppImage")));

        let desk = d.path().join("Desktop");
        std::fs::create_dir(&desk).unwrap();
        write_shortcut(&desk, Path::new("/home/u/Apps/Daal.AppImage")).unwrap();
        // A file of the same name that is not ours stays.
        let other = d.path().join("other");
        std::fs::create_dir(&other).unwrap();
        std::fs::write(other.join(SHORTCUT_FILE), "[Desktop Entry]\nName=Mine\n").unwrap();
        remove_all(Some(&other), None, &[]);
        assert!(other.join(SHORTCUT_FILE).exists());
        remove_all(Some(&desk), Some(&home), &[32, 512]);
        assert!(!desk.join(SHORTCUT_FILE).exists());
        assert!(!home.menu_entry().exists());
        assert!(!home.icon(32).exists() && !home.icon(512).exists());
    }
}
