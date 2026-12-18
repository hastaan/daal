//! The command's words, en and fa (desktop packaging spec M2.2): its own
//! few in `client-shared/i18n/cli.{en,fa}.json`, the connection words
//! and the verdict and import sentences the page already has from
//! `d2-extra` and `desktop`, all built into the binary.

use std::collections::HashMap;
use std::sync::OnceLock;

pub use daal_desktop_core::shell_prefs::Locale;

const CLI_EN: &str = include_str!("../../../../client-shared/i18n/cli.en.json");
const CLI_FA: &str = include_str!("../../../../client-shared/i18n/cli.fa.json");
const D2_EN: &str = include_str!("../../../../client-shared/i18n/d2-extra.en.json");
const D2_FA: &str = include_str!("../../../../client-shared/i18n/d2-extra.fa.json");
const DESKTOP_EN: &str = include_str!("../../../../client-shared/i18n/desktop.en.json");
const DESKTOP_FA: &str = include_str!("../../../../client-shared/i18n/desktop.fa.json");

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
        Locale::En => EN.get_or_init(|| parse(&[D2_EN, DESKTOP_EN, CLI_EN])),
        Locale::Fa => FA.get_or_init(|| parse(&[D2_FA, DESKTOP_FA, CLI_FA])),
    }
}

fn lookup(l: Locale, key: &str) -> Option<String> {
    catalog(l).get(key).filter(|s| !s.trim().is_empty()).cloned()
}

/// The text for `key`: Persian falls back to English, then to the key.
pub fn t(l: Locale, key: &str) -> String {
    lookup(l, key).or_else(|| lookup(Locale::En, key)).unwrap_or_else(|| key.to_string())
}

/// [`t`] with `{name}` placeholders filled.
pub fn tf(l: Locale, key: &str, args: &[(&str, &str)]) -> String {
    let mut s = t(l, key);
    for (k, v) in args {
        s = s.replace(&format!("{{{k}}}"), v);
    }
    s
}

/// Does the catalog carry `key` (either language)?
pub fn has(key: &str) -> bool {
    lookup(Locale::En, key).is_some()
}

/// The page's sentence for a connect verdict code, or the generic one.
pub fn verdict(l: Locale, code: &str) -> String {
    let k = format!("auto.verdict.{code}");
    if has(&k) {
        t(l, &k)
    } else {
        t(l, "auto.verdict.generic")
    }
}

/// The page's sentence for an import error code (`add.err.<code>`), or
/// the command's own "Not added (code)".
pub fn import_error(l: Locale, code: &str) -> String {
    let k = format!("add.err.{code}");
    if has(&k) {
        t(l, &k)
    } else {
        tf(l, "cli.not_added", &[("reason", code)])
    }
}

/// The language: `--lang`, else the environment (`fa*` → Persian).
pub fn choose(flag: Option<Locale>) -> Locale {
    flag.unwrap_or_else(daal_desktop_core::shell_prefs::system_locale)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_cli_key_is_in_both_languages() {
        let en: HashMap<String, String> = serde_json::from_str(CLI_EN).unwrap();
        let fa: HashMap<String, String> = serde_json::from_str(CLI_FA).unwrap();
        let mut a: Vec<_> = en.keys().collect();
        let mut b: Vec<_> = fa.keys().collect();
        a.sort();
        b.sort();
        assert_eq!(a, b);
        for (k, v) in &fa {
            assert!(!v.trim().is_empty(), "{k} is empty in fa");
            // docs/style/farsi.md
            assert!(!v.contains("بزنید"), "{k}");
            assert!(!v.contains("رایانه"), "{k}");
            // Persian letters, not Arabic ones.
            assert!(!v.contains('ي') && !v.contains('ك'), "{k}");
        }
    }

    #[test]
    fn placeholders_are_filled_and_sentences_found_by_code() {
        assert_eq!(tf(Locale::En, "cli.not_added", &[("reason", "x")]), "Not added (x).");
        assert_eq!(verdict(Locale::En, "no_routes"), t(Locale::En, "auto.verdict.no_routes"));
        assert_eq!(verdict(Locale::En, "made_up"), t(Locale::En, "auto.verdict.generic"));
        assert_eq!(import_error(Locale::En, "ErrMadeUp"), "Not added (ErrMadeUp).");
        assert_ne!(t(Locale::Fa, "cli.added"), t(Locale::En, "cli.added"));
    }

    /// No address, host or site name in the command's own words.
    #[test]
    fn no_address_in_the_words() {
        for s in [CLI_EN, CLI_FA] {
            let m: HashMap<String, String> = serde_json::from_str(s).unwrap();
            for v in m.values() {
                assert!(!v.contains("://") && !v.contains("127.0.0.1"), "{v}");
            }
        }
    }
}
