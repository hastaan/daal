//! Start at login on Linux: `$XDG_CONFIG_HOME/autostart/daal.desktop`
//! (or `~/.config/autostart/…`), the XDG autostart spec that GNOME, KDE,
//! Xfce, Cinnamon and MATE all read. The text is pure and tested on any
//! host; only `entry_path` reads the environment.

use std::path::{Path, PathBuf};

use super::Status;
use crate::sysproxy::gnome::exec_arg;

pub const FILE: &str = "daal.desktop";

/// `$XDG_CONFIG_HOME/autostart/daal.desktop`, or `~/.config/…`. Linux
/// only; None elsewhere or without a home.
pub fn entry_path() -> Option<PathBuf> {
    if !cfg!(target_os = "linux") {
        return None;
    }
    let base = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .or_else(|| std::env::var_os("HOME").map(|h| PathBuf::from(h).join(".config")))?;
    Some(base.join("autostart").join(FILE))
}

/// A desktop entry string value (TryExec): backslashes doubled, nothing
/// a line cannot hold.
pub fn string_value(s: &str) -> Option<String> {
    if s.contains(['\n', '\r', '\0']) {
        return None;
    }
    Some(s.replace('\\', "\\\\"))
}

/// The entry's `Exec` and `TryExec` lines for `exe`.
fn exec_lines(exe: &Path) -> Option<(String, String)> {
    let s = exe.to_str()?;
    Some((format!("Exec={} --hidden", exec_arg(s)?), format!("TryExec={}", string_value(s)?)))
}

/// The whole entry for `exe`, or None when the path cannot be written on
/// one line. Daal starts hidden in the tray and not connected (unless it
/// was connected when it last ran, connect_wish).
pub fn entry_text(exe: &Path) -> Option<String> {
    let (exec, try_exec) = exec_lines(exe)?;
    Some(format!(
        "[Desktop Entry]\nType=Application\nName=Daal\nName[fa]=دال\n{exec}\n{try_exec}\nIcon=daal-desktop\nTerminal=false\nX-GNOME-Autostart-enabled=true\nX-GNOME-Autostart-Delay=5\n"
    ))
}

/// What an existing entry says.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct EntryState {
    /// `Hidden=true` or `X-GNOME-Autostart-enabled=false`: turned off by
    /// the person or the desktop's own settings.
    pub blocked: bool,
    pub exec: Option<String>,
    pub try_exec: Option<String>,
}

fn main_group_lines(text: &str) -> impl Iterator<Item = (&str, &str)> {
    let mut in_main = false;
    text.lines().filter_map(move |l| {
        let t = l.trim();
        if t.starts_with('[') {
            in_main = t == "[Desktop Entry]";
            return None;
        }
        if !in_main || t.starts_with('#') {
            return None;
        }
        let (k, v) = t.split_once('=')?;
        Some((k.trim(), v.trim()))
    })
}

pub fn parse(text: &str) -> EntryState {
    let mut st = EntryState { blocked: false, exec: None, try_exec: None };
    for (k, v) in main_group_lines(text) {
        match k {
            "Hidden" if v.eq_ignore_ascii_case("true") => st.blocked = true,
            "X-GNOME-Autostart-enabled" if v.eq_ignore_ascii_case("false") => st.blocked = true,
            "Exec" => st.exec = Some(v.to_string()),
            "TryExec" => st.try_exec = Some(v.to_string()),
            _ => {}
        }
    }
    st
}

/// The entry with its `Exec` / `TryExec` brought up to date for `exe`,
/// every other line kept; None when nothing must change, when it is
/// turned off (never turned back on by a heal), or when `exe` cannot be
/// written.
pub fn healed_text(text: &str, exe: &Path) -> Option<String> {
    let st = parse(text);
    if st.blocked {
        return None;
    }
    let (exec, try_exec) = exec_lines(exe)?;
    let want_exec = &exec["Exec=".len()..];
    let want_try = &try_exec["TryExec=".len()..];
    if st.exec.as_deref() == Some(want_exec) && st.try_exec.as_deref().is_none_or(|t| t == want_try) {
        return None;
    }
    let mut out = String::with_capacity(text.len() + 32);
    let mut in_main = false;
    let mut wrote_exec = false;
    for l in text.lines() {
        let t = l.trim();
        if t.starts_with('[') {
            in_main = t == "[Desktop Entry]";
        } else if in_main {
            let key = t.split_once('=').map(|(k, _)| k.trim());
            match key {
                Some("Exec") => {
                    out.push_str(&exec);
                    out.push('\n');
                    wrote_exec = true;
                    continue;
                }
                Some("TryExec") => {
                    out.push_str(&try_exec);
                    out.push('\n');
                    continue;
                }
                _ => {}
            }
        }
        out.push_str(l);
        out.push('\n');
    }
    if !wrote_exec {
        return None;
    }
    Some(out)
}

pub fn status_at(p: &Path) -> Status {
    match std::fs::read_to_string(p) {
        Ok(text) => {
            let st = parse(&text);
            Status { available: true, enabled: !st.blocked, blocked_by_os: st.blocked }
        }
        Err(_) => Status { available: true, enabled: false, blocked_by_os: false },
    }
}

/// The switch: on writes a fresh entry (also over one turned off in the
/// desktop's settings: the person asked for it now), off removes it.
pub fn set_at(p: &Path, exe: &Path, on: bool) -> std::io::Result<()> {
    if on {
        let text = entry_text(exe)
            .ok_or_else(|| std::io::Error::new(std::io::ErrorKind::InvalidInput, "path"))?;
        if let Some(dir) = p.parent() {
            std::fs::create_dir_all(dir)?;
        }
        crate::sysproxy::marker::write_atomic(p, text.as_bytes())
    } else {
        match std::fs::remove_file(p) {
            Err(e) if e.kind() != std::io::ErrorKind::NotFound => Err(e),
            _ => Ok(()),
        }
    }
}

/// Self-heal at `p`. True when it rewrote the entry.
pub fn heal_at(p: &Path, exe: &Path) -> bool {
    let Ok(text) = std::fs::read_to_string(p) else { return false };
    match healed_text(&text, exe) {
        Some(new) => crate::sysproxy::marker::write_atomic(p, new.as_bytes()).is_ok(),
        None => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn entry_text_and_quoting() {
        let t = entry_text(Path::new("/opt/My Apps/100% Daal/daal-desktop")).unwrap();
        assert!(t.starts_with("[Desktop Entry]\nType=Application\nName=Daal\n"), "{t}");
        // Exec: double quotes, `%` doubled (field codes), then the
        // string escape doubles backslashes (none here).
        assert!(t.contains("\nExec=\"/opt/My Apps/100%% Daal/daal-desktop\" --hidden\n"), "{t}");
        assert!(t.contains("\nTryExec=/opt/My Apps/100% Daal/daal-desktop\n"), "{t}");
        assert!(t.contains("\nX-GNOME-Autostart-enabled=true\n"));
        assert!(t.contains("\nX-GNOME-Autostart-Delay=5\n"));
        assert!(!t.contains("NoDisplay"), "visible in GNOME's Startup Applications");
        let t = entry_text(Path::new("/a/$x`y\\z\"q")).unwrap();
        assert!(t.contains(r#"Exec="/a/\\$x\\`y\\\\z\\"q" --hidden"#), "{t}");
        assert!(entry_text(Path::new("/a/b\nc")).is_none());
    }

    #[test]
    fn off_in_the_desktop_settings_reads_blocked() {
        let base = entry_text(Path::new("/usr/bin/daal-desktop")).unwrap();
        assert!(!parse(&base).blocked);
        assert!(parse(&format!("{base}Hidden=true\n")).blocked);
        let off = base.replace("X-GNOME-Autostart-enabled=true", "X-GNOME-Autostart-enabled=false");
        assert!(parse(&off).blocked);
        // A key in another group does not count.
        assert!(!parse(&format!("{base}[Desktop Action x]\nHidden=true\n")).blocked);
    }

    #[test]
    fn heal_rewrites_only_the_program_path() {
        let old = entry_text(Path::new("/home/u/Old/Daal.AppImage")).unwrap() + "X-Extra=kept\n";
        let new = healed_text(&old, Path::new("/home/u/Apps/Daal.AppImage")).unwrap();
        assert!(new.contains("Exec=\"/home/u/Apps/Daal.AppImage\" --hidden\n"));
        assert!(new.contains("TryExec=/home/u/Apps/Daal.AppImage\n"));
        assert!(new.contains("X-Extra=kept\n"));
        assert!(new.contains("X-GNOME-Autostart-Delay=5\n"));
        // Up to date: nothing to do.
        assert!(healed_text(&new, Path::new("/home/u/Apps/Daal.AppImage")).is_none());
        // Turned off: never turned back on, not even its path touched.
        let off = format!("{old}Hidden=true\n");
        assert!(healed_text(&off, Path::new("/home/u/Apps/Daal.AppImage")).is_none());
    }

    #[test]
    fn switch_and_status() {
        let d = tempfile::tempdir().unwrap();
        let p = d.path().join("autostart").join(FILE);
        let exe = Path::new("/usr/bin/daal-desktop");
        assert_eq!(status_at(&p), Status { available: true, enabled: false, blocked_by_os: false });
        set_at(&p, exe, true).unwrap();
        assert_eq!(status_at(&p), Status { available: true, enabled: true, blocked_by_os: false });
        // GNOME's switch turns it off; Daal's switch reads off.
        let text = std::fs::read_to_string(&p).unwrap();
        std::fs::write(&p, text.replace("enabled=true", "enabled=false")).unwrap();
        assert_eq!(status_at(&p), Status { available: true, enabled: false, blocked_by_os: true });
        assert!(!heal_at(&p, Path::new("/elsewhere/daal-desktop")));
        // Daal's switch on: a fresh entry.
        set_at(&p, exe, true).unwrap();
        assert!(status_at(&p).enabled);
        set_at(&p, exe, false).unwrap();
        assert!(!p.exists());
        set_at(&p, exe, false).unwrap();
    }
}
