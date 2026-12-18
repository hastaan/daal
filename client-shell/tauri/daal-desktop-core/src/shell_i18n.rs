//! The few strings the desktop shell shows itself (the tray menu, its
//! tooltip and the first-close line), in English and Persian, read from
//! the app's own catalogs (desktop packaging spec D15, M1.2).
//!
//! The catalogs are the synced ones the page uses too,
//! `client-shared/i18n/{d2-extra,desktop}.{en,fa}.json`, built into the
//! binary. Never the stale `client-shared/i18n/{en,fa}.json` fork, which
//! does not ship. A key missing from either language fails the tests
//! (and so the build's test run), never silently shows a key name.

use std::collections::HashMap;
use std::sync::OnceLock;

use crate::shell_prefs::Locale;

const D2_EN: &str = include_str!("../../../../client-shared/i18n/d2-extra.en.json");
const D2_FA: &str = include_str!("../../../../client-shared/i18n/d2-extra.fa.json");
const DESKTOP_EN: &str = include_str!("../../../../client-shared/i18n/desktop.en.json");
const DESKTOP_FA: &str = include_str!("../../../../client-shared/i18n/desktop.fa.json");

/// Every key the shell uses. The tests check each is in both languages
/// and not empty.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Key {
    /// "Connected"
    Connected,
    /// "Connecting…"
    Connecting,
    /// "Not connected"
    NotConnected,
    /// "Connect"
    Connect,
    /// "Disconnect"
    Disconnect,
    /// "Open Daal"
    Open,
    /// "Quit Daal"
    Quit,
    /// "Daal"
    AppName,
    /// "Daal is still running. Its icon is by the clock or under ^." —
    /// the first Close that hides (D17), on Windows. Windows 11 (and 10
    /// by default) puts a new tray icon in the hidden overflow behind
    /// the ^ button, not by the clock (M5).
    StillRunning,
    /// "Daal is still running." — the same on Linux, where the tray is
    /// wherever the desktop puts it (GNOME: top right, the clock in the
    /// middle; KDE: the bottom panel).
    StillRunningLinux,
    /// "Daal is running without a window." — a window start while
    /// `daal run` holds the instance (M2.3 step 12).
    RunningHeadless,
}

pub const ALL: [Key; 11] = [
    Key::Connected,
    Key::Connecting,
    Key::NotConnected,
    Key::Connect,
    Key::Disconnect,
    Key::Open,
    Key::Quit,
    Key::AppName,
    Key::StillRunning,
    Key::StillRunningLinux,
    Key::RunningHeadless,
];

impl Key {
    pub fn id(self) -> &'static str {
        match self {
            Key::Connected => "connection.connected",
            Key::Connecting => "tray.connecting",
            Key::NotConnected => "connection.disconnected",
            Key::Connect => "conn.connect_action",
            Key::Disconnect => "tray_disconnect",
            Key::Open => "tray_open",
            Key::Quit => "tray_quit",
            Key::AppName => "appname",
            Key::StillRunning => "tray_still_running",
            Key::StillRunningLinux => "tray_still_running_linux",
            Key::RunningHeadless => "running_headless",
        }
    }
}

type Catalog = HashMap<String, String>;

fn parse(parts: &[&str]) -> Catalog {
    let mut out = Catalog::new();
    for p in parts {
        if let Ok(m) = serde_json::from_str::<HashMap<String, serde_json::Value>>(p) {
            for (k, v) in m {
                if let Some(s) = v.as_str() {
                    out.insert(k, s.to_string());
                }
            }
        }
    }
    out
}

fn catalog(l: Locale) -> &'static Catalog {
    static EN: OnceLock<Catalog> = OnceLock::new();
    static FA: OnceLock<Catalog> = OnceLock::new();
    match l {
        Locale::En => EN.get_or_init(|| parse(&[D2_EN, DESKTOP_EN])),
        Locale::Fa => FA.get_or_init(|| parse(&[D2_FA, DESKTOP_FA])),
    }
}

/// The text for `k` in `l`; English when the Persian is missing or empty
/// (as the page does), the key's id as the last resort.
pub fn text(l: Locale, k: Key) -> String {
    let pick = |c: &Catalog| c.get(k.id()).filter(|s| !s.trim().is_empty()).cloned();
    pick(catalog(l))
        .or_else(|| pick(catalog(Locale::En)))
        .unwrap_or_else(|| k.id().to_string())
}

/// Did both catalogs carry `k`? (For the tests.)
pub fn present(l: Locale, k: Key) -> bool {
    catalog(l).get(k.id()).is_some_and(|s| !s.trim().is_empty())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_key_is_in_both_languages() {
        for l in [Locale::En, Locale::Fa] {
            for k in ALL {
                assert!(present(l, k), "{} is missing or empty in {}", k.id(), l.as_str());
            }
        }
    }

    /// M5: on a default Windows 11 the icon is behind ^; the line says so
    /// in both languages. The Linux line names no place.
    #[test]
    fn the_windows_hint_names_the_overflow() {
        for l in [Locale::En, Locale::Fa] {
            assert!(text(l, Key::StillRunning).contains('^'), "{}", l.as_str());
            assert!(!text(l, Key::StillRunningLinux).contains('^'), "{}", l.as_str());
        }
    }

    #[test]
    fn persian_is_persian() {
        // A catalog mix-up (English file read for Persian) would pass the
        // presence test above.
        for k in ALL {
            let fa = text(Locale::Fa, k);
            assert!(fa.chars().any(|c| ('\u{0600}'..='\u{06FF}').contains(&c)), "{}: {fa}", k.id());
            assert!(!fa.contains('ي') && !fa.contains('ك'), "{}: Arabic yeh/kaf", k.id());
        }
        assert_eq!(text(Locale::En, Key::Quit), "Quit Daal");
        // The Linux line names no place (the clock is not beside the tray
        // on GNOME).
        assert!(!text(Locale::En, Key::StillRunningLinux).contains("clock"));
    }
}
