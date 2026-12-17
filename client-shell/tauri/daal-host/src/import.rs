//! The one import pipeline (desktop packaging spec M2.1): every way a
//! Daal file reaches this device ends in the engine's importer through
//! here, with the same checks.
//!
//!   picked file   `.sbp` → [`import_plain`]; `.sbpx` → [`unseal`] (the
//!                 page then imports the plaintext path it gets back)
//!   pasted text   [`import_pasted`]  (decode, stage, unseal if sealed)
//!   QR, sealed    [`import_sealed_b64`]
//!   `daal import` [`import_bytes`]   (bytes over the control channel)
//!
//! There is no branch that skips a check, and there must never be one:
//! a sealed `.sbpx` goes through `recipient_sbpx::import_sbpx` (the
//! recipient identity and device custody) whichever way it came, then
//! the engine's importer checks the signature, revocation and expiry.
//!
//! Staged bytes (pasted text, a CLI's file, an unsealed plaintext) are on
//! disk only because every verifier takes a path; [`Staged`] deletes them
//! when the call returns, including in the trust-prompt case (the engine
//! keeps its own copy of a file that waits for an answer). Leftovers of a
//! crash are swept at start (`recipient_paste::sweep_stale_pastes`,
//! `recipient_sbpx::sweep_stale`).

use std::path::{Path, PathBuf};

use daal_desktop_core::commands as cmd;
use daal_desktop_core::state::AppState;
use daal_wizard::commands::WizardCtx;
use daal_wizard::recipient_paste::{self, PastedKind};
use daal_wizard::recipient_sbpx;

/// The largest file `daal import` hands over: a plain `.sbp` may carry up
/// to 16 MiB of transport modules (bundle/go/bundle/sbp.go); a `.sbpx`
/// is at most 4 MiB (bundle/go/envelope/envelope.go).
pub const MAX_FILE_BYTES: usize = 16 * 1024 * 1024;

/// An import that did not reach a verdict. `code` is stable (the page's
/// `add.err.<code>` copy, the CLI's exit code); the message is for a
/// details area and may carry a library's words, never a secret.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ImportError {
    pub code: String,
    pub message: String,
}

impl ImportError {
    fn new(code: &str, message: impl std::fmt::Display) -> ImportError {
        ImportError { code: code.into(), message: message.to_string() }
    }
}

/// `code: message`, the shape the page's `friendlyError` reads.
impl std::fmt::Display for ImportError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        if self.code.is_empty() {
            f.write_str(&self.message)
        } else {
            write!(f, "{}: {}", self.code, self.message)
        }
    }
}

/// A `bundle_rs::Error` keeps its stable code (`ErrInvalidSignature` …);
/// any other engine error has none and is shown as it is.
fn from_desktop(e: &daal_desktop_core::DesktopError) -> ImportError {
    if let daal_desktop_core::DesktopError::Bundle(inner) = e {
        return ImportError::new(inner.code(), inner);
    }
    ImportError::new("", e)
}

fn from_paste(e: &recipient_paste::PasteError) -> ImportError {
    ImportError::new(e.code(), e)
}

fn from_sbpx(e: &recipient_sbpx::SbpxImportError) -> ImportError {
    ImportError::new(e.code(), e)
}

/// Deletes its file on drop.
pub struct Staged(pub PathBuf);

impl Drop for Staged {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// A plain `.sbp` at `path` into the engine's importer: the verdict JSON.
pub fn import_plain(state: &AppState, path: &Path) -> Result<String, ImportError> {
    cmd::import_sbp(state, path.to_path_buf()).map_err(|e| from_desktop(&e))
}

/// A `.sbpx` at `path` opened with this device's recipient identity: the
/// path of the plaintext `.sbp` under the staging folder (the caller
/// imports it, then deletes it).
pub fn unseal(ctx: &WizardCtx, path: &Path) -> Result<PathBuf, ImportError> {
    recipient_sbpx::import_sbpx(ctx, path).map_err(|e| from_sbpx(&e))
}

/// A sealed file staged at `path`: unsealed, imported, both files gone
/// when this returns.
fn import_sealed_staged(state: &AppState, ctx: &WizardCtx, path: &Path) -> Result<String, ImportError> {
    let plain = Staged(unseal(ctx, path)?);
    import_plain(state, &plain.0)
}

/// Pasted text (a messenger's copy of a file).
pub fn import_pasted(state: &AppState, ctx: &WizardCtx, text: &str) -> Result<String, ImportError> {
    let staged = recipient_paste::stage_pasted_text(&ctx.staging_dir, text).map_err(|e| from_paste(&e))?;
    let guard = Staged(staged.path.clone());
    match staged.kind {
        PastedKind::Sbp => import_plain(state, &guard.0),
        // The envelope is addressed to ONE device; arriving as a chat
        // message changes nothing.
        PastedKind::Sbpx => import_sealed_staged(state, ctx, &guard.0),
    }
}

/// A sealed per-person file that came by QR as base64.
pub fn import_sealed_b64(state: &AppState, ctx: &WizardCtx, sealed_b64: &str) -> Result<String, ImportError> {
    let staged = recipient_paste::stage_sealed_b64(&ctx.staging_dir, sealed_b64).map_err(|e| from_paste(&e))?;
    let guard = Staged(staged.path);
    import_sealed_staged(state, ctx, &guard.0)
}

/// A file's bytes, as `daal import` sends them to `daal run`. A sealed
/// file needs the wizard context, which `wizard` builds (the keyring is
/// asked only then); a plain one never does.
pub fn import_bytes(
    state: &AppState,
    staging_dir: &Path,
    bytes: &[u8],
    wizard: impl FnOnce() -> Result<std::sync::Arc<WizardCtx>, ImportError>,
) -> Result<String, ImportError> {
    if bytes.len() > MAX_FILE_BYTES {
        return Err(ImportError::new("ErrPasteTooLarge", "the file is too large to be a Daal file"));
    }
    let sealed = recipient_sbpx::is_sbpx(bytes);
    let kind = if sealed { PastedKind::Sbpx } else { PastedKind::Sbp };
    let guard = Staged(stage_bytes(staging_dir, bytes, kind).map_err(|e| ImportError::new("ErrIo", e))?);
    if sealed {
        let ctx = wizard()?;
        import_sealed_staged(state, &ctx, &guard.0)
    } else {
        import_plain(state, &guard.0)
    }
}

/// Write `bytes` to a new private file under `<staging>/paste/` (the
/// folder the start-up sweep reaps), never following an existing name.
pub fn stage_bytes(staging_dir: &Path, bytes: &[u8], kind: PastedKind) -> std::io::Result<PathBuf> {
    use rand::RngCore;
    use std::io::Write;
    let dir = staging_dir.join("paste");
    std::fs::create_dir_all(&dir)?;
    let mut last = None;
    for _ in 0..8 {
        let mut tag = [0u8; 8];
        rand::rngs::OsRng.fill_bytes(&mut tag);
        let name: String = tag.iter().map(|b| format!("{b:02x}")).collect();
        let path = dir.join(format!("{name}.{}", kind.extension()));
        let mut o = std::fs::OpenOptions::new();
        o.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            o.mode(0o600);
        }
        match o.open(&path) {
            Ok(mut f) => {
                let w = f.write_all(bytes).and_then(|_| f.sync_all());
                if let Err(e) = w {
                    let _ = std::fs::remove_file(&path);
                    return Err(e);
                }
                return Ok(path);
            }
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => last = Some(e),
            Err(e) => return Err(e),
        }
    }
    Err(last.unwrap_or_else(|| std::io::Error::other("could not stage the file")))
}

/// What a verdict says, for the CLI and the control channel (the engine's
/// `importer.Verdict`: Kind 0 imported, 1 trust prompt needed, 2 accepted
/// by a rotation chain, 3 rejected with a Reason).
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Outcome {
    Imported { routes: i64 },
    /// A first-seen sender: the person compares the words with them.
    NeedsTrust { fingerprint: String, words_en: String, words_fa: String },
    Refused { reason: String },
    /// Not a verdict this side knows.
    Unknown,
}

pub fn outcome(verdict_json: &str) -> Outcome {
    let Ok(v) = serde_json::from_str::<serde_json::Value>(verdict_json) else { return Outcome::Unknown };
    let s = |k: &str| v.get(k).and_then(|x| x.as_str()).unwrap_or("").to_string();
    match v.get("Kind").and_then(|k| k.as_i64()) {
        Some(0) | Some(2) => Outcome::Imported { routes: v.get("RouteCount").and_then(|n| n.as_i64()).unwrap_or(0) },
        Some(1) if !s("Fingerprint").is_empty() => {
            Outcome::NeedsTrust { fingerprint: s("Fingerprint"), words_en: s("HexEN"), words_fa: s("HexFA") }
        }
        Some(3) => Outcome::Refused { reason: s("Reason") },
        _ => Outcome::Unknown,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn verdicts_are_read_by_kind() {
        assert_eq!(outcome(r#"{"Kind":0,"RouteCount":3}"#), Outcome::Imported { routes: 3 });
        assert_eq!(outcome(r#"{"Kind":2}"#), Outcome::Imported { routes: 0 });
        assert_eq!(
            outcome(r#"{"Kind":1,"Fingerprint":"ab12","HexEN":"apple bird","HexFA":"سیب"}"#),
            Outcome::NeedsTrust { fingerprint: "ab12".into(), words_en: "apple bird".into(), words_fa: "سیب".into() }
        );
        assert_eq!(outcome(r#"{"Kind":1}"#), Outcome::Unknown);
        assert_eq!(outcome(r#"{"Kind":3,"Reason":"ErrExpired"}"#), Outcome::Refused { reason: "ErrExpired".into() });
        assert_eq!(outcome(""), Outcome::Unknown);
        assert_eq!(outcome("not json"), Outcome::Unknown);
    }

    #[test]
    fn staged_bytes_are_private_and_go_away() {
        let d = tempfile::tempdir().unwrap();
        let p = stage_bytes(d.path(), b"bundle", PastedKind::Sbp).unwrap();
        assert!(p.starts_with(d.path().join("paste")));
        assert_eq!(p.extension().unwrap(), "sbp");
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            assert_eq!(std::fs::metadata(&p).unwrap().permissions().mode() & 0o777, 0o600);
        }
        assert_eq!(std::fs::read(&p).unwrap(), b"bundle");
        drop(Staged(p.clone()));
        assert!(!p.exists());
    }

    #[test]
    fn errors_render_as_the_page_reads_them() {
        assert_eq!(ImportError::new("ErrIo", "disk full").to_string(), "ErrIo: disk full");
        assert_eq!(ImportError::new("", "engine_unavailable: x").to_string(), "engine_unavailable: x");
    }

    /// M2.1: the engine's importer is called from this module only. The
    /// app's commands and the CLI go through it; a second call site would
    /// be a second importer that could skip a check.
    #[test]
    fn the_engine_importer_has_one_call_site() {
        let root = Path::new(env!("CARGO_MANIFEST_DIR")).join("..");
        let mut hits = vec![];
        for dir in ["src-tauri/src", "daal-cli/src", "daal-host/src"] {
            let Ok(rd) = std::fs::read_dir(root.join(dir)) else { continue };
            for e in rd.flatten() {
                let p = e.path();
                if p.extension().is_some_and(|x| x == "rs") {
                    let text = std::fs::read_to_string(&p).unwrap();
                    for (n, line) in text.lines().enumerate() {
                        if line.contains("cmd::import_sbp(") || line.contains("engine.import_sbp(") {
                            hits.push(format!("{}:{}", p.display(), n + 1));
                        }
                    }
                }
            }
        }
        let here = Path::new(env!("CARGO_MANIFEST_DIR")).join("src").join("import.rs");
        hits.retain(|h| !h.starts_with(&format!("{}:", here.display())) && !h.starts_with(&format!("{}:", root.join("daal-host/src/import.rs").display())));
        assert!(hits.is_empty(), "the engine's importer is called outside daal-host/src/import.rs: {hits:?}");
        // And in the core only its command wrapper calls the engine.
        let core = std::fs::read_to_string(root.join("daal-desktop-core/src/commands.rs")).unwrap();
        assert_eq!(core.matches("engine.import_sbp(").count(), 1);
    }
}
