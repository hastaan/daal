//! Publisher Ed25519 key generation + import + fingerprint render.
//!
//! Mirrors `bundle/go/publisher/keystore.go::Keygen`.
//!
//! ## Check words
//!
//! The words come from `bundle-rs/src/checkwords.rs`, compiled into this
//! crate through `#[path]` (this crate has no regular dependency on
//! bundle-rs). That is the one Rust implementation of
//! specs/fingerprint-rendering-v1.md: 44 bits of SHA-256(public key) as
//! four 11-bit numbers, the same numbers for English and Persian, read in
//! the 2048-word lists. The Go engine uses the same rule and lists, so the
//! words the publisher reads out are the words the family's phone shows.
//! The tests below read the shared vectors to prove it.
//!
//! - `hex`: SHA-256 of the public key, lowercase hex.
//! - `en_words`, `fa_words`: the four words, joined by one space.

use ed25519_dalek::{SigningKey, VerifyingKey};
use rand::rngs::OsRng;
use sha2::{Digest, Sha256};
use thiserror::Error;
use zeroize::Zeroizing;

#[allow(dead_code)]
#[path = "../../bundle-rs/src/checkwords.rs"]
mod checkwords;

/// Line 1 of the word lists' STATUS file: "candidate" while the lists may
/// still change. A release check for a family build reads it.
pub fn check_wordlist_status() -> &'static str {
    checkwords::wordlist_status()
}

#[derive(Debug, Error)]
pub enum KeyError {
    #[error("invalid private key: expected 32 or 64 raw bytes, got {0}")]
    BadPrivLen(usize),
    #[error("invalid public key: expected 32 raw bytes, got {0}")]
    BadPubLen(usize),
    #[error("ed25519: {0}")]
    Ed25519(String),
    #[error("invalid public key: not hex")]
    BadPubHex,
}

pub type Result<T> = std::result::Result<T, KeyError>;

/// `Fingerprint` is the (hex, EN-words, FA-words) triple shown to
/// the user on screen 3.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct Fingerprint {
    pub hex: String,
    pub en_words: String,
    pub fa_words: String,
}

/// `GeneratedKey` carries the raw 64-byte private key (zeroized on
/// drop), the 32-byte public key, and the rendered fingerprint.
///
/// Debug is intentionally redacted: never print key bytes.
pub struct GeneratedKey {
    pub priv_bytes: Zeroizing<Vec<u8>>,
    pub pub_bytes: [u8; 32],
    pub fingerprint: Fingerprint,
}

/// Generate a fresh Ed25519 keypair via OsRng.
pub fn generate() -> GeneratedKey {
    let signing = SigningKey::generate(&mut OsRng);
    let verifying = signing.verifying_key();
    let pub_bytes = verifying.to_bytes();
    // Store the 64-byte expanded private form so it round-trips
    // through OpenSSH-format wire encoders if needed; the keystore
    // stores it opaquely.
    let mut priv_bytes = Zeroizing::new(Vec::with_capacity(64));
    priv_bytes.extend_from_slice(&signing.to_bytes());
    priv_bytes.extend_from_slice(&pub_bytes);
    GeneratedKey {
        priv_bytes,
        pub_bytes,
        fingerprint: render_fingerprint(&pub_bytes),
    }
}

/// Import an existing private key. Accepts either the 32-byte seed
/// (the `to_bytes()` shape) or the 64-byte expanded form
/// (seed||pubkey).
pub fn import(priv_bytes: &[u8]) -> Result<GeneratedKey> {
    let seed: [u8; 32] = match priv_bytes.len() {
        32 => priv_bytes.try_into().unwrap(),
        64 => priv_bytes[..32].try_into().unwrap(),
        n => return Err(KeyError::BadPrivLen(n)),
    };
    let signing = SigningKey::from_bytes(&seed);
    let verifying: VerifyingKey = signing.verifying_key();
    let pub_bytes = verifying.to_bytes();
    let mut bytes = Zeroizing::new(Vec::with_capacity(64));
    bytes.extend_from_slice(&seed);
    bytes.extend_from_slice(&pub_bytes);
    Ok(GeneratedKey {
        priv_bytes: bytes,
        pub_bytes,
        fingerprint: render_fingerprint(&pub_bytes),
    })
}

/// Compute the fingerprint of an Ed25519 public key.
///
/// If the embedded word lists were not usable (the tests rule this out),
/// both word strings are empty: a screen then shows no words rather than
/// words that do not match the family's phone.
pub fn render_fingerprint(pub_bytes: &[u8; 32]) -> Fingerprint {
    let hex = hex_of(&Sha256::digest(pub_bytes));
    match checkwords::for_public_key(pub_bytes) {
        Some(w) => Fingerprint {
            hex,
            en_words: w.en.join(" "),
            fa_words: w.fa.join(" "),
        },
        None => Fingerprint {
            hex,
            en_words: String::new(),
            fa_words: String::new(),
        },
    }
}

/// The check words for a stored publisher key: input is the 64-character
/// hex of the 32-byte Ed25519 public key (`publisher_pub_hex` on the
/// operator row), output the same [`Fingerprint`] the setup screen got
/// from [`generate`]. For the send sheet and for a publisher who opens
/// the app again (UX-28, WORDS-mismatch). Takes only the public key, so
/// it needs no key custody.
pub fn fingerprint_for_pub_hex(pub_hex: &str) -> Result<Fingerprint> {
    let raw = hex::decode(pub_hex.trim()).map_err(|_| KeyError::BadPubHex)?;
    let pub_bytes: [u8; 32] = raw
        .as_slice()
        .try_into()
        .map_err(|_| KeyError::BadPubLen(raw.len()))?;
    Ok(render_fingerprint(&pub_bytes))
}

fn hex_of(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn generated_keys_are_unique_across_calls() {
        let a = generate();
        let b = generate();
        assert_ne!(a.pub_bytes, b.pub_bytes);
        assert_ne!(a.fingerprint.hex, b.fingerprint.hex);
    }

    #[test]
    fn fingerprint_is_deterministic_per_pubkey() {
        let key = generate();
        let fp1 = render_fingerprint(&key.pub_bytes);
        let fp2 = render_fingerprint(&key.pub_bytes);
        assert_eq!(fp1, fp2);
    }

    #[test]
    fn import_round_trip_32_byte_seed() {
        let gen = generate();
        let seed = &gen.priv_bytes[..32];
        let imported = import(seed).unwrap();
        assert_eq!(imported.pub_bytes, gen.pub_bytes);
        assert_eq!(imported.fingerprint, gen.fingerprint);
    }

    #[test]
    fn import_round_trip_64_byte_expanded() {
        let gen = generate();
        let imported = import(&gen.priv_bytes).unwrap();
        assert_eq!(imported.pub_bytes, gen.pub_bytes);
    }

    #[test]
    fn import_rejects_wrong_length() {
        match import(&[0u8; 16]) {
            Err(KeyError::BadPrivLen(16)) => (),
            Err(e) => panic!("wanted BadPrivLen(16), got error {e:?}"),
            Ok(_) => panic!("wanted BadPrivLen(16), got Ok(GeneratedKey)"),
        }
    }

    #[test]
    fn fingerprint_words_count_matches_4() {
        let gen = generate();
        assert_eq!(gen.fingerprint.en_words.split(' ').count(), 4);
        assert_eq!(gen.fingerprint.fa_words.split(' ').count(), 4);
    }

    #[test]
    fn fingerprint_for_pub_hex_matches_generate() {
        let gen = generate();
        let fp = fingerprint_for_pub_hex(&hex_of(&gen.pub_bytes)).unwrap();
        assert_eq!(fp, gen.fingerprint);
        assert!(matches!(
            fingerprint_for_pub_hex("zz"),
            Err(KeyError::BadPubHex)
        ));
        assert!(matches!(
            fingerprint_for_pub_hex("abcd"),
            Err(KeyError::BadPubLen(2))
        ));
        assert!(matches!(
            fingerprint_for_pub_hex(&"00".repeat(33)),
            Err(KeyError::BadPubLen(33))
        ));
    }

    #[derive(serde::Deserialize)]
    struct VectorCase {
        name: String,
        #[serde(default)]
        public_key_hex: Option<String>,
        fingerprint_hex: String,
        en: Vec<String>,
        fa: Vec<String>,
    }

    #[derive(serde::Deserialize)]
    struct Vectors {
        key_cases: Vec<VectorCase>,
    }

    /// The words the publisher's setup screen shows match the shared
    /// vectors the Go engine is tested against (the family's trust screen
    /// uses the Go engine). Before wave 2 this crate used its own rule
    /// and a 16-word list, and every English word differed.
    #[test]
    fn fingerprint_matches_shared_vectors() {
        let path = concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../specs/test-vectors/fingerprints/check-words-v1.json"
        );
        let v: Vectors = serde_json::from_slice(&std::fs::read(path).unwrap()).unwrap();
        assert!(v.key_cases.len() >= 5);
        for c in &v.key_cases {
            let fp = fingerprint_for_pub_hex(c.public_key_hex.as_deref().unwrap()).unwrap();
            assert_eq!(fp.hex, c.fingerprint_hex, "{}", c.name);
            assert_eq!(fp.en_words, c.en.join(" "), "{}", c.name);
            assert_eq!(fp.fa_words, c.fa.join(" "), "{}", c.name);
        }
    }

    /// The wizard and bundle-rs (the desktop preview) agree on 10000
    /// random keys and on the edge keys.
    #[test]
    fn fingerprint_parity_with_bundle_rs_on_random_keys() {
        let mut keys: Vec<[u8; 32]> = vec![[0u8; 32], [0xffu8; 32]];
        for _ in 0..10000 {
            let mut k = [0u8; 32];
            rand::RngCore::fill_bytes(&mut OsRng, &mut k);
            keys.push(k);
        }
        for k in keys {
            let ours = render_fingerprint(&k);
            let fp = bundle_rs::publisher_fingerprint(&k);
            let theirs = bundle_rs::render_fingerprint_with_check_words(&fp);
            assert_eq!(ours.hex, theirs.hex);
            assert_eq!(ours.en_words.replace(' ', "-"), theirs.en);
            assert_eq!(ours.fa_words.replace(' ', "-"), theirs.fa);
            assert!(!ours.en_words.is_empty() && !ours.fa_words.is_empty());
        }
    }

    #[test]
    fn wordlist_status_is_read() {
        let st = check_wordlist_status();
        assert!(st == "candidate" || st.starts_with("approved "), "{st:?}");
    }
}
