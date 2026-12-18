//! Device Custody v1: building the live custody (desktop packaging spec
//! M2.1, moved from the app's `custody.rs` so the headless `daal run`
//! opens `.sbpx` files exactly as the window does).
//!
//! `daal-wizard` owns the mechanism (`FileCustody`: the per-alias
//! AES-GCM blob store with the machine-binding mix). The platform key
//! source is a [`DwkProvider`]:
//!   - desktop: [`KeyringDwk`], the 32-byte Device Wrap Key in the OS
//!     keyring (Windows Credential Manager, Linux Secret Service, macOS
//!     Keychain). Level `OsKeystore`.
//!   - Android: the app's own JNI provider (it needs the activity), handed
//!     to [`build_with`].
//!
//! If the provider cannot start (no Secret Service on a headless box) the
//! custody falls back to `FileCustody::session_passphrase`: the person
//! sets a passphrase once per session and the level says so. Never a
//! silent machine-id-only wrap.

use std::path::Path;
use std::sync::Arc;

use daal_wizard::device_custody::{CustodyError, CustodyLevel, DeviceCustody, DwkProvider, FileCustody};

/// Build the custody for `state_dir` from `provider` (None: none on this
/// platform), with the session-passphrase fallback. Never panics.
///
/// `probe`: ask the provider for the key once now, so a broken keystore
/// falls back up front instead of failing the first identity call.
/// Android passes false: its provider needs the app's class loader, which
/// a start-up thread does not have yet.
pub fn build_with(state_dir: &Path, provider: Option<Arc<dyn DwkProvider>>, probe: bool) -> Arc<dyn DeviceCustody> {
    if let Some(provider) = provider {
        let usable = if probe {
            match provider.ensure_dwk() {
                Ok(mut dwk) => {
                    use zeroize::Zeroize;
                    dwk.zeroize();
                    true
                }
                Err(e) => {
                    log::warn!("custody: the platform keystore is not usable ({}); using a session passphrase", short(&e));
                    false
                }
            }
        } else {
            true
        };
        if usable {
            match FileCustody::with_provider(state_dir, provider) {
                Ok(fc) => return Arc::new(fc),
                Err(e) => log::warn!("custody: the store did not open ({}); falling back", short(&e)),
            }
        }
    }
    match FileCustody::session_passphrase(state_dir) {
        Ok(fc) => Arc::new(fc),
        Err(e) => {
            // The state directory cannot be written. This used to be an
            // `expect()`, which ended the app at start; the engine, the
            // connect path and every route need no custody at all. A
            // custody that answers honestly instead: every operation
            // fails with the reason, the publisher surface says so.
            log::error!("custody: no backend could start ({})", short(&e));
            Arc::new(UnavailableCustody { reason: e.to_string() })
        }
    }
}

/// The error's kind only, for the log (a keyring message can name the
/// user's collection).
fn short(e: &CustodyError) -> &'static str {
    match e {
        CustodyError::Backend(_) => "backend",
        _ => "other",
    }
}

/// The desktop custody: the OS keyring, probed once.
#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub fn build_desktop(state_dir: &Path) -> Arc<dyn DeviceCustody> {
    build_with(state_dir, Some(Arc::new(KeyringDwk::new())), true)
}

/// A custody that stores nothing and says so: only when even the
/// passphrase fallback cannot start (an unwritable state directory). It
/// reports `SessionPassphrase`, the weakest level: a broken backend never
/// claims hardware backing.
pub struct UnavailableCustody {
    reason: String,
}

impl UnavailableCustody {
    fn err(&self) -> CustodyError {
        CustodyError::Backend(format!("custody unavailable: {}", self.reason))
    }
}

impl DeviceCustody for UnavailableCustody {
    fn level(&self) -> CustodyLevel {
        CustodyLevel::SessionPassphrase
    }
    fn is_unlocked(&self) -> bool {
        false
    }
    fn unlock(&self, _passphrase: Option<&str>) -> Result<(), CustodyError> {
        Err(self.err())
    }
    fn lock(&self) {}
    fn put(&self, _alias: &str, _secret: &[u8]) -> Result<(), CustodyError> {
        Err(self.err())
    }
    fn get(&self, _alias: &str) -> Result<Vec<u8>, CustodyError> {
        Err(self.err())
    }
    fn forget(&self, _alias: &str) -> Result<(), CustodyError> {
        // Erasing what was never stored is done; failing here would make
        // a panic wipe report an error for a store that holds nothing.
        Ok(())
    }
    fn forget_prefix(&self, _prefix: &str) -> Result<usize, CustodyError> {
        Ok(0)
    }
}

#[cfg(not(any(target_os = "android", target_os = "ios")))]
pub use desktop::{forget_desktop_dwk, KeyringDwk};

#[cfg(not(any(target_os = "android", target_os = "ios")))]
mod desktop {
    use std::sync::Mutex;

    use daal_wizard::device_custody::{CustodyError, CustodyLevel, DwkProvider};

    /// Keyring identifiers for the desktop DWK. Frozen: changing them
    /// loses every custody blob an install holds.
    const KEYRING_SERVICE: &str = "daal";
    const KEYRING_DWK_USER: &str = "dwk-v1";
    const DWK_LEN: usize = 32;

    /// The Device Wrap Key in the OS keyring.
    pub struct KeyringDwk {
        cached: Mutex<Option<[u8; DWK_LEN]>>,
    }

    impl Default for KeyringDwk {
        fn default() -> Self {
            Self::new()
        }
    }

    impl KeyringDwk {
        pub fn new() -> Self {
            Self { cached: Mutex::new(None) }
        }

        fn load_or_create(&self) -> Result<[u8; DWK_LEN], CustodyError> {
            use base64::{engine::general_purpose::STANDARD as B64, Engine};
            let entry = keyring::Entry::new(KEYRING_SERVICE, KEYRING_DWK_USER)
                .map_err(|e| CustodyError::Backend(format!("keyring entry: {e}")))?;
            match entry.get_password() {
                Ok(b64) => {
                    let raw = B64
                        .decode(b64.as_bytes())
                        .map_err(|e| CustodyError::Backend(format!("dwk base64: {e}")))?;
                    if raw.len() != DWK_LEN {
                        return Err(CustodyError::Backend(format!("stored dwk is {} bytes, want {DWK_LEN}", raw.len())));
                    }
                    let mut out = [0u8; DWK_LEN];
                    out.copy_from_slice(&raw);
                    Ok(out)
                }
                Err(keyring::Error::NoEntry) => {
                    use rand::RngCore;
                    let mut dwk = [0u8; DWK_LEN];
                    rand::rngs::OsRng.fill_bytes(&mut dwk);
                    let b64 = zeroize::Zeroizing::new(B64.encode(dwk));
                    entry
                        .set_password(&b64)
                        .map_err(|e| CustodyError::Backend(format!("keyring set: {e}")))?;
                    Ok(dwk)
                }
                Err(e) => Err(CustodyError::Backend(format!("keyring get: {e}"))),
            }
        }
    }

    /// A panic wipe: the Device Wrap Key's keyring entry goes too, or
    /// Credential Manager / Seahorse still lists a "daal" credential
    /// after the erase. The blobs it wrapped go with the state directory.
    /// Best effort; no entry is done. A running provider's cached copy is
    /// cleared by the custody's `lock` (the wipe calls it).
    pub fn forget_desktop_dwk() {
        let gone = keyring::Entry::new(KEYRING_SERVICE, KEYRING_DWK_USER).and_then(|e| e.delete_password());
        match gone {
            Ok(()) | Err(keyring::Error::NoEntry) => {}
            // The kind only: a keyring message can name the collection.
            Err(_) => log::warn!("panic_wipe: the device key's keyring entry was not removed"),
        }
    }

    impl DwkProvider for KeyringDwk {
        fn level(&self) -> CustodyLevel {
            CustodyLevel::OsKeystore
        }
        fn is_ready(&self) -> bool {
            true
        }
        fn ensure_dwk(&self) -> Result<[u8; DWK_LEN], CustodyError> {
            if let Some(k) = *self.cached.lock().unwrap_or_else(|p| p.into_inner()) {
                return Ok(k);
            }
            let dwk = self.load_or_create()?;
            *self.cached.lock().unwrap_or_else(|p| p.into_inner()) = Some(dwk);
            Ok(dwk)
        }
        fn set_passphrase(&self, _passphrase: &str) -> Result<(), CustodyError> {
            Ok(())
        }
        fn clear(&self) {
            use zeroize::Zeroize;
            if let Some(mut k) = self.cached.lock().unwrap_or_else(|p| p.into_inner()).take() {
                k.zeroize();
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// A provider that cannot give a key.
    struct Broken;
    impl DwkProvider for Broken {
        fn level(&self) -> CustodyLevel {
            CustodyLevel::OsKeystore
        }
        fn is_ready(&self) -> bool {
            false
        }
        fn ensure_dwk(&self) -> Result<[u8; 32], CustodyError> {
            Err(CustodyError::Backend("no keyring here".into()))
        }
        fn set_passphrase(&self, _p: &str) -> Result<(), CustodyError> {
            Ok(())
        }
        fn clear(&self) {}
    }

    #[test]
    fn a_broken_keystore_falls_back_to_a_session_passphrase() {
        let d = tempfile::tempdir().unwrap();
        let c = build_with(d.path(), Some(Arc::new(Broken)), true);
        assert_eq!(c.level(), CustodyLevel::SessionPassphrase);
        assert!(!c.is_unlocked());
        let c = build_with(d.path(), None, true);
        assert_eq!(c.level(), CustodyLevel::SessionPassphrase);
    }

    #[test]
    fn an_unavailable_custody_answers_honestly() {
        let u = UnavailableCustody { reason: "read-only".into() };
        assert!(u.put("a", b"x").is_err());
        assert!(u.get("a").is_err());
        assert!(u.forget("a").is_ok());
        assert_eq!(u.forget_prefix("").unwrap(), 0);
        assert_eq!(u.level(), CustodyLevel::SessionPassphrase);
    }
}
