//! The Rust check words against the shared vectors the Go side writes
//! (specs/test-vectors/fingerprints/check-words-v1.json). The Go test
//! checks the same file against the Go renderer, so a change of the rule
//! or of a list on one side alone fails one of the two.

use std::fs;
use std::path::PathBuf;

use bundle_rs::checkwords::{self, LIST_SIZE};
use bundle_rs::{render_fingerprint_with_check_words, Fingerprint};
use rand_core::{OsRng, RngCore};
use serde::Deserialize;
use sha2::{Digest, Sha256};

/// Pinned SHA-256 of the lists; the same values are pinned in
/// bundle/go/publisher/checkwords_test.go.
const EN_SHA256: &str = "f81faa2f3736692262e60a204370da02caf6a8462eae3457de3da352b6f80202";
const FA_SHA256: &str = "aa0213ed86ef5fc68d4cd14253f6aa407bc02272fc123510796180349eb609e1";

#[derive(Deserialize)]
struct Case {
    name: String,
    #[serde(default)]
    public_key_hex: Option<String>,
    fingerprint_hex: String,
    indexes: Vec<usize>,
    en: Vec<String>,
    fa: Vec<String>,
}

#[derive(Deserialize)]
struct Sweep {
    count: usize,
    sha256: String,
    first_line: String,
}

#[derive(Deserialize)]
struct Vectors {
    en_sha256: String,
    fa_sha256: String,
    fingerprint_cases: Vec<Case>,
    key_cases: Vec<Case>,
    sweep: Sweep,
}

fn repo_root() -> PathBuf {
    let mut p = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    // client-shell/tauri/bundle-rs -> repository root
    p.pop();
    p.pop();
    p.pop();
    p
}

fn vectors() -> Vectors {
    let path = repo_root().join("specs/test-vectors/fingerprints/check-words-v1.json");
    let body = fs::read(&path).unwrap_or_else(|e| panic!("read {}: {e}", path.display()));
    serde_json::from_slice(&body).expect("check-words-v1.json malformed")
}

fn sha_hex(b: &[u8]) -> String {
    hex::encode(Sha256::digest(b))
}

fn fp_array(hex_str: &str) -> [u8; 32] {
    let v = hex::decode(hex_str).unwrap();
    let mut a = [0u8; 32];
    a.copy_from_slice(&v);
    a
}

#[test]
fn lists_are_pinned_and_match_the_go_source() {
    assert_eq!(sha_hex(checkwords::EN_2048_TXT.as_bytes()), EN_SHA256);
    assert_eq!(sha_hex(checkwords::FA_2048_TXT.as_bytes()), FA_SHA256);
    let go = repo_root().join("bundle/go/publisher/wordlists");
    for (name, ours) in [
        ("en-2048.txt", checkwords::EN_2048_TXT),
        ("fa-2048.txt", checkwords::FA_2048_TXT),
        ("STATUS", checkwords::STATUS_TXT),
    ] {
        let theirs = fs::read(go.join(name)).expect("read Go source list");
        assert_eq!(
            theirs,
            ours.as_bytes(),
            "bundle-rs/wordlists/{name} differs from bundle/go/publisher/wordlists/{name}"
        );
    }
}

#[test]
fn status_is_candidate_or_an_approval_of_these_lists() {
    let st = checkwords::wordlist_status();
    if st == checkwords::STATUS_CANDIDATE {
        return;
    }
    let want = format!("en={EN_SHA256} fa={FA_SHA256}");
    assert!(
        st.starts_with("approved ") && st.ends_with(&want),
        "wordlists/STATUS line 1 is {st:?}"
    );
}

#[test]
fn vectors_match_rust() {
    let v = vectors();
    assert_eq!(v.en_sha256, EN_SHA256);
    assert_eq!(v.fa_sha256, FA_SHA256);
    assert!(v.fingerprint_cases.len() >= 5 && v.key_cases.len() >= 5);
    for c in v.fingerprint_cases.iter().chain(v.key_cases.iter()) {
        let fp = fp_array(&c.fingerprint_hex);
        if let Some(pk) = &c.public_key_hex {
            assert_eq!(
                sha_hex(&hex::decode(pk).unwrap()),
                c.fingerprint_hex,
                "{}",
                c.name
            );
            let mut pub_key = [0u8; 32];
            pub_key.copy_from_slice(&hex::decode(pk).unwrap());
            let w = checkwords::for_public_key(&pub_key).unwrap();
            assert_eq!(w.en.to_vec(), c.en, "{}", c.name);
        }
        assert_eq!(checkwords::indexes(&fp).to_vec(), c.indexes, "{}", c.name);
        let w = checkwords::for_fingerprint(&fp).unwrap();
        assert_eq!(w.en.to_vec(), c.en, "{}", c.name);
        assert_eq!(w.fa.to_vec(), c.fa, "{}", c.name);
        // The trust-screen renderer joins the same words with "-".
        let r = render_fingerprint_with_check_words(&Fingerprint::from_bytes(fp));
        assert_eq!(r.en, c.en.join("-"), "{}", c.name);
        assert_eq!(r.fa, c.fa.join("-"), "{}", c.name);
    }
}

#[test]
fn sweep_of_ten_thousand_keys_matches_go() {
    let v = vectors();
    assert_eq!(v.sweep.count, 10000);
    let mut h = Sha256::new();
    for i in 0..v.sweep.count {
        let pub_key: [u8; 32] =
            Sha256::digest(format!("daal check words v1 sweep {i}").as_bytes()).into();
        let w = checkwords::for_public_key(&pub_key).unwrap();
        let idx = checkwords::indexes(&w.fingerprint);
        let line = format!(
            "{} {} {} {} {} {} {}\n",
            hex::encode(w.fingerprint),
            idx[0],
            idx[1],
            idx[2],
            idx[3],
            w.en.join("-"),
            w.fa.join("-")
        );
        if i == 0 {
            assert_eq!(line.trim_end(), v.sweep.first_line);
        }
        h.update(line.as_bytes());
    }
    assert_eq!(hex::encode(h.finalize()), v.sweep.sha256);
}

/// Reads the first 44 bits one at a time: shares nothing with
/// `checkwords::indexes`.
fn bit_reader(fp: &[u8; 32]) -> [usize; 4] {
    let mut out = [0usize; 4];
    for bit in 0..44 {
        let v = ((fp[bit / 8] >> (7 - bit % 8)) & 1) as usize;
        out[bit / 11] = (out[bit / 11] << 1) | v;
    }
    out
}

#[test]
fn ten_thousand_random_fingerprints_against_a_bit_reader() {
    let en = checkwords::english().unwrap();
    assert_eq!(en.len(), LIST_SIZE);
    for _ in 0..10000 {
        let mut fp = [0u8; 32];
        OsRng.fill_bytes(&mut fp);
        let idx = checkwords::indexes(&fp);
        assert_eq!(idx, bit_reader(&fp), "fingerprint {}", hex::encode(fp));
        assert!(idx.iter().all(|&i| i < LIST_SIZE));
    }
}
