//! The desktop shell's own small preferences (desktop packaging spec D16):
//! `<state_dir>/desktop-shell.json`.
//!
//! What lives here is what the shell needs before (or without) a page:
//! the tray's language (the page's choice lives in webview localStorage,
//! which a hidden start never reads, D15), whether start-at-login was
//! already turned on once (D12), whether the first-close line was shown
//! (D17), and whether the Linux launchers were already written.
//!
//! One file, written atomically, wiped with the state directory. A file
//! that is missing or cannot be read gives the defaults; nothing here is
//! worth failing a start for.

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};

pub const FILE: &str = "desktop-shell.json";

/// The two locales the shell speaks.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Locale {
    En,
    Fa,
}

impl Locale {
    /// `fa*` is Persian, everything else English (D15).
    pub fn from_tag(tag: &str) -> Locale {
        if tag.trim().to_ascii_lowercase().starts_with("fa") {
            Locale::Fa
        } else {
            Locale::En
        }
    }

    pub fn as_str(self) -> &'static str {
        match self {
            Locale::En => "en",
            Locale::Fa => "fa",
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct ShellPrefs {
    pub v: u32,
    /// None until the page (or the system language) said.
    pub locale: Option<Locale>,
    /// Start at login was turned on once (or deliberately left off after
    /// a panic wipe). The OS entry itself is the truth for on/off (D11).
    pub autostart_seeded: bool,
    /// The first Close that hid the window said "still running" (D17).
    pub close_hint_shown: bool,
    /// Linux: the desktop shortcut (and, for an AppImage, the menu entry
    /// and icons) was written once. Never written again after that, so a
    /// person who deletes it keeps it deleted.
    pub launcher_seeded: bool,
}

impl Default for ShellPrefs {
    fn default() -> Self {
        ShellPrefs { v: 1, locale: None, autostart_seeded: false, close_hint_shown: false, launcher_seeded: false }
    }
}

pub fn path(state_dir: &Path) -> PathBuf {
    state_dir.join(FILE)
}

/// The prefs, or the defaults when the file is missing, unreadable or
/// from a newer version.
pub fn load(state_dir: &Path) -> ShellPrefs {
    let Ok(bytes) = std::fs::read(path(state_dir)) else {
        return ShellPrefs::default();
    };
    match serde_json::from_slice::<ShellPrefs>(&bytes) {
        Ok(p) if p.v == 1 => p,
        _ => ShellPrefs::default(),
    }
}

/// Write the prefs (atomically, 0600 on unix).
pub fn save(state_dir: &Path, p: &ShellPrefs) -> std::io::Result<()> {
    std::fs::create_dir_all(state_dir)?;
    let body = serde_json::to_vec(p).map_err(std::io::Error::other)?;
    crate::sysproxy::marker::write_atomic(&path(state_dir), &body)
}

/// Read, change and write back in one step.
pub fn update(state_dir: &Path, f: impl FnOnce(&mut ShellPrefs)) -> std::io::Result<ShellPrefs> {
    let mut p = load(state_dir);
    f(&mut p);
    save(state_dir, &p)?;
    Ok(p)
}

/// The prefs a panic wipe leaves behind in the new, empty state
/// directory: only the facts that must survive it. Start at login stays
/// OFF after a wipe (owner, 2026-12-17) and the launchers are not written
/// again, so `*_seeded` are true; the tray keeps the language it speaks.
pub fn after_wipe(locale: Option<Locale>) -> ShellPrefs {
    ShellPrefs { v: 1, locale, autostart_seeded: true, close_hint_shown: false, launcher_seeded: true }
}

/// The system's UI language as a [`Locale`], when the page has not said
/// (D15): Windows `GetUserDefaultUILanguage`, elsewhere the POSIX locale
/// variables in their order of precedence.
pub fn system_locale() -> Locale {
    #[cfg(windows)]
    {
        windows_ui_locale()
    }
    #[cfg(not(windows))]
    {
        posix_locale(|k| std::env::var(k).ok())
    }
}

/// `LC_ALL`, then `LC_MESSAGES`, then `LANG` (the first one set and not
/// empty wins), as gettext reads them. `LANGUAGE` is a list of
/// preferences for gettext only when a locale is set; it is ignored.
pub fn posix_locale(get: impl Fn(&str) -> Option<String>) -> Locale {
    for k in ["LC_ALL", "LC_MESSAGES", "LANG"] {
        if let Some(v) = get(k).filter(|v| !v.trim().is_empty()) {
            return Locale::from_tag(&v);
        }
    }
    Locale::En
}

#[cfg(windows)]
#[allow(unsafe_code)]
fn windows_ui_locale() -> Locale {
    #[link(name = "kernel32")]
    extern "system" {
        fn GetUserDefaultUILanguage() -> u16;
    }
    // SAFETY: no arguments, returns a LANGID.
    let id = unsafe { GetUserDefaultUILanguage() };
    langid_locale(id)
}

/// A Windows LANGID's primary language: 0x29 is LANG_FARSI (Persian).
pub fn langid_locale(langid: u16) -> Locale {
    if langid & 0x3ff == 0x29 {
        Locale::Fa
    } else {
        Locale::En
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn round_trip() {
        let d = tempfile::tempdir().unwrap();
        let p = ShellPrefs { v: 1, locale: Some(Locale::Fa), autostart_seeded: true, close_hint_shown: true, launcher_seeded: false };
        save(d.path(), &p).unwrap();
        assert_eq!(load(d.path()), p);
        let body = std::fs::read_to_string(path(d.path())).unwrap();
        assert!(body.contains("\"locale\":\"fa\""), "{body}");
    }

    #[test]
    fn missing_or_corrupt_file_gives_defaults() {
        let d = tempfile::tempdir().unwrap();
        assert_eq!(load(d.path()), ShellPrefs::default());
        std::fs::write(path(d.path()), b"{not json").unwrap();
        assert_eq!(load(d.path()), ShellPrefs::default());
        std::fs::write(path(d.path()), br#"{"v":2,"autostart_seeded":true}"#).unwrap();
        assert_eq!(load(d.path()), ShellPrefs::default(), "a newer version is not guessed at");
        std::fs::write(path(d.path()), br#"{"v":1,"locale":"de"}"#).unwrap();
        assert_eq!(load(d.path()), ShellPrefs::default(), "an unknown locale is not kept");
    }

    #[test]
    fn missing_fields_take_their_defaults() {
        let d = tempfile::tempdir().unwrap();
        std::fs::write(path(d.path()), br#"{"v":1,"autostart_seeded":true}"#).unwrap();
        let p = load(d.path());
        assert!(p.autostart_seeded);
        assert!(!p.close_hint_shown);
        assert_eq!(p.locale, None);
    }

    #[test]
    fn update_changes_one_field() {
        let d = tempfile::tempdir().unwrap();
        update(d.path(), |p| p.close_hint_shown = true).unwrap();
        let p = update(d.path(), |p| p.locale = Some(Locale::En)).unwrap();
        assert!(p.close_hint_shown);
        assert_eq!(load(d.path()).locale, Some(Locale::En));
    }

    #[test]
    fn after_a_wipe_nothing_is_seeded_again() {
        let p = after_wipe(Some(Locale::Fa));
        assert!(p.autostart_seeded && p.launcher_seeded);
        assert!(!p.close_hint_shown);
        assert_eq!(p.locale, Some(Locale::Fa));
    }

    #[test]
    fn system_locale_from_posix_variables() {
        let env = |pairs: &'static [(&'static str, &'static str)]| {
            move |k: &str| pairs.iter().find(|(n, _)| *n == k).map(|(_, v)| v.to_string())
        };
        assert_eq!(posix_locale(env(&[("LANG", "fa_IR.UTF-8")])), Locale::Fa);
        assert_eq!(posix_locale(env(&[("LANG", "en_US.UTF-8")])), Locale::En);
        assert_eq!(posix_locale(env(&[("LANG", "fa_IR.UTF-8"), ("LC_MESSAGES", "en_GB.UTF-8")])), Locale::En);
        assert_eq!(posix_locale(env(&[("LANG", "en_US.UTF-8"), ("LC_ALL", "fa_IR")])), Locale::Fa);
        assert_eq!(posix_locale(env(&[("LC_ALL", ""), ("LANG", "fa")])), Locale::Fa);
        assert_eq!(posix_locale(env(&[])), Locale::En);
    }

    #[test]
    fn windows_langid() {
        assert_eq!(langid_locale(0x0429), Locale::Fa); // fa-IR
        assert_eq!(langid_locale(0x048c), Locale::En); // prs-AF (Dari) is not 0x29
        assert_eq!(langid_locale(0x0409), Locale::En);
    }
}
