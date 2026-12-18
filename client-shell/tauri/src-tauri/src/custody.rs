//! Device Custody v1 — the app's custody.
//!
//! The mechanism and the desktop keyring provider live in `daal-host`
//! (`daal_host::custody`), shared with the headless `daal run` (desktop
//! packaging spec M2.1). What stays here is Android's provider, which
//! needs the app's JNI: [`AndroidKeystoreDwk`], the DWK wrapped by an
//! AES key held in the AndroidKeyStore (`DaalKeystore.kt`). Level:
//! `Hardware` when the key is inside secure hardware, else `OsKeystore`.
//!
//! If the platform provider can't initialise we fall back to
//! `FileCustody::session_passphrase` — the user sets a passphrase once
//! per session and the UI honestly shows the `SessionPassphrase` level.
//! We **never** silently downgrade to a machine-id-only wrap.

use std::path::Path;
use std::sync::Arc;
#[cfg(target_os = "android")]
use std::sync::Mutex;

use daal_wizard::device_custody::DeviceCustody;
#[cfg(target_os = "android")]
use daal_wizard::device_custody::{CustodyError, CustodyLevel, DwkProvider};

#[cfg(target_os = "android")]
const DWK_LEN: usize = 32;

/// Build the live `DeviceCustody` for this platform, with a
/// session-passphrase fallback. Never panics on provider failure.
///
/// Desktop probes the keyring once so a broken one degrades to the
/// session passphrase up front (daal_host::custody::build_desktop).
///
/// On Android we *skip* the eager `ensure_dwk()` probe at startup
/// because `build_wizard_ctx()` runs on a Rust worker thread (the
/// Tauri/Wry setup) **before** `MainActivity.onCreate` has cached
/// the app classloader. A native `find_class("org/daal/desktop/...")`
/// from such a thread uses the bootstrap classloader and crashes
/// with `ClassNotFoundException: org.daal.desktop.DaalKeystore`
/// (FRP-14 Phase B2c regression observed on Samsung One UI 16).
pub fn build_device_custody(state_dir: &Path) -> Arc<dyn DeviceCustody> {
    #[cfg(target_os = "android")]
    {
        daal_host::custody::build_with(state_dir, Some(Arc::new(AndroidKeystoreDwk::new())), false)
    }
    #[cfg(not(any(target_os = "android", target_os = "ios")))]
    {
        daal_host::custody::build_desktop(state_dir)
    }
    #[cfg(target_os = "ios")]
    {
        daal_host::custody::build_with(state_dir, None, false)
    }
}

// ---------------------------------------------------------------------
// Android: AndroidKeyStore-wrapped DWK via JNI to DaalKeystore.kt.
// ---------------------------------------------------------------------

#[cfg(target_os = "android")]
pub struct AndroidKeystoreDwk {
    cached: Mutex<Option<[u8; DWK_LEN]>>,
    hardware: Mutex<Option<bool>>,
}

#[cfg(target_os = "android")]
impl AndroidKeystoreDwk {
    pub fn new() -> Self {
        Self {
            cached: Mutex::new(None),
            hardware: Mutex::new(None),
        }
    }

    /// Calls `DaalKeystore.getOrCreateDwk(): ByteArray` via JNI.
    ///
    /// Any JVM exception raised inside the Kotlin call (KeyStore
    /// unavailable, file I/O failure, etc.) is **described + cleared**
    /// before we return so the Tauri bridge doesn't propagate a
    /// half-raised exception to the WebView with the opaque
    /// "Java exception was raised during method invocation" toast.
    fn jni_get_or_create_dwk(&self) -> Result<[u8; DWK_LEN], CustodyError> {
        let ctx = crate::live_android_context()
            .ok_or_else(|| CustodyError::Backend("no Android activity right now".into()))?;
        let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
            .map_err(|e| CustodyError::Backend(format!("attach JavaVM: {e}")))?;
        let mut env = vm
            .attach_current_thread()
            .map_err(|e| CustodyError::Backend(format!("attach thread: {e}")))?;
        let class = crate::jni_class::app_class(&mut env, "org/daal/desktop/DaalKeystore")
            .map_err(|e| CustodyError::Backend(format!("find DaalKeystore: {e}")))?;
        let ret = env
            .call_static_method(&class, "getOrCreateDwk", "()[B", &[])
            .map_err(|e| {
                check_and_clear_exception(&mut env);
                CustodyError::Backend(format!("getOrCreateDwk: {e}"))
            })?;
        let obj = ret
            .l()
            .map_err(|e| CustodyError::Backend(format!("getOrCreateDwk ret: {e}")))?;
        let arr: jni::objects::JByteArray = obj.into();
        let bytes = env
            .convert_byte_array(&arr)
            .map_err(|e| CustodyError::Backend(format!("convert dwk: {e}")))?;
        check_and_clear_exception(&mut env);
        drop(env);
        std::mem::forget(vm);
        if bytes.len() != DWK_LEN {
            return Err(CustodyError::Backend(format!(
                "android dwk is {} bytes, want {DWK_LEN}",
                bytes.len()
            )));
        }
        let mut out = [0u8; DWK_LEN];
        out.copy_from_slice(&bytes);
        Ok(out)
    }

    /// Calls `DaalKeystore.isHardwareBacked(): Boolean` via JNI.
    /// Any pending JVM exception is cleared before return.
    fn jni_is_hardware_backed(&self) -> bool {
        let run = || -> Result<bool, CustodyError> {
            let ctx = crate::live_android_context()
                .ok_or_else(|| CustodyError::Backend("no Android activity right now".into()))?;
            let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
                .map_err(|e| CustodyError::Backend(format!("attach JavaVM: {e}")))?;
            let mut env = vm
                .attach_current_thread()
                .map_err(|e| CustodyError::Backend(format!("attach thread: {e}")))?;
            let class = crate::jni_class::app_class(&mut env, "org/daal/desktop/DaalKeystore")
                .map_err(|e| CustodyError::Backend(format!("find DaalKeystore: {e}")))?;
            let ret = env
                .call_static_method(&class, "isHardwareBacked", "()Z", &[])
                .and_then(|v| v.z())
                .map_err(|e| {
                    check_and_clear_exception(&mut env);
                    CustodyError::Backend(format!("isHardwareBacked: {e}"))
                })?;
            check_and_clear_exception(&mut env);
            drop(env);
            std::mem::forget(vm);
            Ok(ret)
        };
        run().unwrap_or(false)
    }
}

/// Best-effort: if the JVM has a pending exception, describe it to
/// logcat and clear it so the calling Tauri command can return its
/// own structured `String` error instead of the WebView seeing a
/// stale exception flag and rendering "Java exception was raised
/// during method invocation".
#[cfg(target_os = "android")]
fn check_and_clear_exception(env: &mut jni::JNIEnv) {
    if let Ok(true) = env.exception_check() {
        let _ = env.exception_describe();
        let _ = env.exception_clear();
    }
}

#[cfg(target_os = "android")]
impl DwkProvider for AndroidKeystoreDwk {
    fn level(&self) -> CustodyLevel {
        let mut g = self.hardware.lock().unwrap();
        let hw = match *g {
            Some(v) => v,
            None => {
                let v = self.jni_is_hardware_backed();
                *g = Some(v);
                v
            }
        };
        if hw {
            CustodyLevel::Hardware
        } else {
            CustodyLevel::OsKeystore
        }
    }
    fn is_ready(&self) -> bool {
        true
    }
    fn ensure_dwk(&self) -> Result<[u8; DWK_LEN], CustodyError> {
        if let Some(k) = *self.cached.lock().unwrap() {
            return Ok(k);
        }
        let dwk = self.jni_get_or_create_dwk()?;
        *self.cached.lock().unwrap() = Some(dwk);
        Ok(dwk)
    }
    fn set_passphrase(&self, _passphrase: &str) -> Result<(), CustodyError> {
        Ok(())
    }
    fn clear(&self) {
        use zeroize::Zeroize;
        if let Some(mut k) = self.cached.lock().unwrap().take() {
            k.zeroize();
        }
    }
}
