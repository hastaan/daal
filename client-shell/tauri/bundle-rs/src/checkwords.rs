//! The four check words for a publisher key.
//!
//! The rule is `specs/fingerprint-rendering-v1.md`: the first 44 bits of
//! SHA-256(public key) as four 11-bit numbers, most significant bit
//! first, each a line number in a 2048-word list. English and Persian use
//! the same four numbers. The Go side is `bundle.CheckWordIndexes` and
//! `publisher.DefaultWordlists`; both sides are tested against
//! `specs/test-vectors/fingerprints/check-words-v1.json`.
//!
//! This file is self-contained (it uses only `sha2` and `std`) because the
//! wizard crate compiles it too, through `#[path]`, so the publisher's
//! screen and the bundle reader run one implementation.
//!
//! The lists in `../wordlists/` are byte-equal copies of
//! `bundle/go/publisher/wordlists/`, which is the source. A Go test and a
//! Rust test fail when the copies differ.

use sha2::{Digest, Sha256};
use std::sync::OnceLock;

/// How many words a person compares.
pub const WORD_COUNT: usize = 4;
/// Length of each list: 2^11.
pub const LIST_SIZE: usize = 2048;

/// The English list, one word per line.
pub const EN_2048_TXT: &str = include_str!("../wordlists/en-2048.txt");
/// The Persian list, one word per line.
pub const FA_2048_TXT: &str = include_str!("../wordlists/fa-2048.txt");
/// Copy of `bundle/go/publisher/wordlists/STATUS`.
pub const STATUS_TXT: &str = include_str!("../wordlists/STATUS");

/// Line 1 of STATUS while the lists may still change. No build for a
/// family may carry lists in this state.
pub const STATUS_CANDIDATE: &str = "candidate";

/// Line 1 of the STATUS file: "candidate", or "approved <date> en=<sha>
/// fa=<sha>" once the owner has approved both lists.
pub fn wordlist_status() -> &'static str {
    STATUS_TXT.lines().next().unwrap_or("").trim()
}

/// Read one word per line. `None` unless the body is exactly 2048
/// distinct words, each line ending in "\n": a short or broken list
/// would give words that carry fewer bits, so it gives no words at all.
pub fn parse_list(body: &str) -> Option<Vec<&str>> {
    if !body.ends_with('\n') || body.contains('\r') || body.contains('\u{feff}') {
        return None;
    }
    let words: Vec<&str> = body[..body.len() - 1].split('\n').collect();
    if words.len() != LIST_SIZE {
        return None;
    }
    let mut seen = std::collections::HashSet::with_capacity(LIST_SIZE);
    for w in &words {
        if w.is_empty()
            || w.contains(|c: char| c == ' ' || c == '\t' || c == '-' || c == '\u{200c}')
            || !seen.insert(*w)
        {
            return None;
        }
    }
    Some(words)
}

fn cached(
    cell: &'static OnceLock<Option<Vec<&'static str>>>,
    body: &'static str,
) -> Option<&'static [&'static str]> {
    cell.get_or_init(|| parse_list(body)).as_deref()
}

/// The English list, or `None` if the embedded file is not usable.
pub fn english() -> Option<&'static [&'static str]> {
    static CELL: OnceLock<Option<Vec<&'static str>>> = OnceLock::new();
    cached(&CELL, EN_2048_TXT)
}

/// The Persian list, or `None` if the embedded file is not usable.
pub fn persian() -> Option<&'static [&'static str]> {
    static CELL: OnceLock<Option<Vec<&'static str>>> = OnceLock::new();
    cached(&CELL, FA_2048_TXT)
}

/// The four 11-bit numbers from the first 44 bits of a fingerprint.
pub fn indexes(fp: &[u8; 32]) -> [usize; WORD_COUNT] {
    let b = |i: usize| fp[i] as usize;
    [
        (b(0) << 3) | (b(1) >> 5),
        ((b(1) & 0x1f) << 6) | (b(2) >> 2),
        ((b(2) & 0x03) << 9) | (b(3) << 1) | (b(4) >> 7),
        ((b(4) & 0x7f) << 4) | (b(5) >> 4),
    ]
}

/// The check words of one key, in both languages.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CheckWords {
    /// SHA-256 of the public key.
    pub fingerprint: [u8; 32],
    pub en: [&'static str; WORD_COUNT],
    pub fa: [&'static str; WORD_COUNT],
}

/// Words for a fingerprint (SHA-256 of the public key). `None` only if
/// the embedded lists are not usable, which the tests rule out.
pub fn for_fingerprint(fp: &[u8; 32]) -> Option<CheckWords> {
    let (en_list, fa_list) = (english()?, persian()?);
    let idx = indexes(fp);
    Some(CheckWords {
        fingerprint: *fp,
        en: idx.map(|i| en_list[i]),
        fa: idx.map(|i| fa_list[i]),
    })
}

/// Words for a 32-byte Ed25519 public key.
pub fn for_public_key(pub_key: &[u8; 32]) -> Option<CheckWords> {
    let mut fp = [0u8; 32];
    fp.copy_from_slice(&Sha256::digest(pub_key));
    for_fingerprint(&fp)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn lists_are_usable() {
        assert_eq!(english().map(|l| l.len()), Some(LIST_SIZE));
        assert_eq!(persian().map(|l| l.len()), Some(LIST_SIZE));
    }

    #[test]
    fn bad_lists_give_no_words() {
        let sixteen = "alpha\n".repeat(16);
        assert!(parse_list(&sixteen).is_none());
        assert!(parse_list(EN_2048_TXT.trim_end_matches('\n')).is_none());
        assert!(parse_list(&EN_2048_TXT.replace('\n', "\r\n")).is_none());
        assert!(parse_list(&EN_2048_TXT.replacen("absorb\n", "ability\n", 1)).is_none());
        assert!(parse_list(&EN_2048_TXT.replacen("absorb\n", "ab sorb\n", 1)).is_none());
        assert!(parse_list(EN_2048_TXT).is_some());
    }

    #[test]
    fn edges() {
        assert_eq!(indexes(&[0u8; 32]), [0, 0, 0, 0]);
        assert_eq!(indexes(&[0xffu8; 32]), [2047, 2047, 2047, 2047]);
        let mut fp = [0xffu8; 32];
        fp[..3].copy_from_slice(&[0, 0, 0]);
        assert_eq!(indexes(&fp), [0, 0, 511, 2047]);
    }
}
