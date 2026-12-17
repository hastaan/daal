//! Tauri 2 GUI shell — wraps every command in `daal-desktop-core`
//! with a `#[tauri::command]` annotation and exposes them to the React
//! webview.
//!
//! The `Engine` is loaded on app startup. Path resolution (in order):
//!
//!   1. `$DAAL_ENGINE_LIB` env var (developer convenience).
//!   2. `<exe_dir>/libdaalcore.{so,dll,dylib}` (shipped alongside the
//!      bundled .deb / .AppImage / NSIS installer).
//!   3. `<state_dir>/lib/libdaalcore.{so,dll,dylib}` (sideloaded by
//!      packagers).
//!
//! ABI mismatch fails fast with a UI banner.

// FRP-5 wizard backend (key custody, OperatorRecord persistence,
// CLI bridge, Tauri command surface). The wizard logic itself lives
// in the workspace crate `daal-wizard` (so cargo tests don't need
// the GTK/webkit toolchain). The Tauri command bindings are wired
// in by FRP-5 commit 3/5.

pub mod recipient;
mod custody;
// "Open with Daal" (take_opened_file, the daal://opened-file event,
// release_opened_file once the page is done) and the text share sheet
// (share_text).
mod opened;
#[cfg(target_os = "android")]
mod jni_class;
// Desktop packaging spec M1: one instance, Close hides, the tray, start
// at login, the reconnect wish, the control channel.
#[cfg(desktop)]
mod shell;
#[cfg(desktop)]
mod tray;
#[cfg(windows)]
mod win_ui;

use std::path::Path;
use std::path::PathBuf;
use std::sync::Arc;

use daal_desktop_core::{
    cmdlog,
    commands::{self as cmd, AddSubscriptionRequest, ConnectRequest, PreviewedBundle, VersionInfo},
    engine::Engine,
    state::AppState,
    ui_life,
};
use daal_wizard::cli_bridge::{
    BindResult as WizardBindResult, FountainFrame, ProgressEvent,
    RotateContext as WizardRotateContext, RotationRecommendation as WizardRotationRecommendation,
    SubprocessRunner,
};
use daal_wizard::commands as wcmd;
use daal_wizard::commands::{
    RotateExecuteInput, RotateExecuteOutput, RotateRecommendInput, SubkeyRotateResult,
};
use daal_wizard::freshness::{FreshnessEndpointInput, FreshnessStatus, PublishReport};
use daal_wizard::keystore::Keystore;
use daal_wizard::operator_db::OperatorDb;
use daal_wizard::operator_db::{CdnFrontRow, SignedSbpRow, SubkeyRow};
use daal_wizard::publisher_key::Fingerprint;
use daal_wizard::staging::default_staging_dir;
use std::time::{SystemTime, UNIX_EPOCH};
use tauri::{AppHandle, Emitter, Manager, State};
use tauri_plugin_opener::OpenerExt;

/// `WizardState` is the Tauri-managed state holding the
/// `WizardCtx` the wizard commands operate against. We keep it
/// separate from `AppState` so the rest of the desktop client
/// is unchanged when the wizard isn't in use.
pub struct WizardStateMgr(pub wcmd::WizardCtx);

fn lib_filename() -> &'static str {
    if cfg!(target_os = "windows") {
        "libdaalcore.dll"
    } else if cfg!(any(target_os = "macos", target_os = "ios")) {
        "libdaalcore.dylib"
    } else {
        "libdaalcore.so"
    }
}

#[cfg(desktop)]
fn locate_engine_lib(state_dir: &PathBuf) -> Option<PathBuf> {
    if let Ok(p) = std::env::var("DAAL_ENGINE_LIB") {
        let p = PathBuf::from(p);
        if p.exists() {
            return Some(p);
        }
    }
    if let Ok(exe) = std::env::current_exe() {
        if let Some(parent) = exe.parent() {
            if let Some(p) = locate_engine_lib_in(parent, state_dir, lib_filename()) {
                return Some(p);
            }
        }
    }
    let p = state_dir.join("lib").join(lib_filename());
    if p.exists() {
        return Some(p);
    }
    // Dev run (`npm run dev`): the library `./daal build` (or
    // tools/build-engine-desktop.sh) staged in src-tauri/resources/, with
    // Cronet beside it. Debug builds only.
    #[cfg(debug_assertions)]
    {
        let p = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("resources").join(lib_filename());
        if p.exists() {
            return Some(p);
        }
    }
    None
}

// Mobile platforms package the engine lib inside the app bundle and the
// system linker resolves it by short name. Android places .so files
// under <apk>/lib/<abi>/libdaalcore.so (auto-extracted to the app's
// nativeLibraryDir); iOS embeds .dylibs in @executable_path/Frameworks.
// In both cases dlopen(short_name) works without an explicit path.
#[cfg(target_os = "android")]
fn locate_engine_lib(_state_dir: &PathBuf) -> Option<PathBuf> {
    Some(PathBuf::from(lib_filename()))
}

#[cfg(target_os = "ios")]
fn locate_engine_lib(_state_dir: &PathBuf) -> Option<PathBuf> {
    Some(PathBuf::from(lib_filename()))
}

/// Pure search routine factored out of `locate_engine_lib` so unit
/// tests can exercise each candidate without mocking `current_exe`.
/// Search order, returning the first existing match:
///
///   1. `<exe_dir>/resources/<lib>`                              — Windows NSIS
///   2. `<exe_dir>/../Resources/<lib>`                           — macOS .app bundle
///   3. `<exe_dir>/../lib/Daal Desktop/resources/<lib>`         — Linux .deb / .AppImage (current productName)
///   4. `<exe_dir>/../lib/daal-desktop/resources/<lib>`         — Linux .deb (sanitised variant)
///   5. `<exe_dir>/../lib/Daal/resources/<lib>`                 — legacy productName layout
///   6. `<exe_dir>/<lib>`                                        — raw dev / sideload
///
/// The Linux candidates cover both possible sanitisation outputs of
/// `productName = "Daal Desktop"` (the literal name with a space, and
/// the lowercased-hyphenated variant) plus the legacy "Daal" layout
/// for users who never reinstalled. The smoke test in desktop.yml
/// exercises whichever path the current tauri-bundler chooses.
#[cfg(desktop)]
fn locate_engine_lib_in(exe_dir: &Path, _state_dir: &PathBuf, lib: &str) -> Option<PathBuf> {
    let candidates = [
        exe_dir.join("resources").join(lib),
        exe_dir.join("../Resources").join(lib),
        exe_dir
            .join("../lib")
            .join("Daal Desktop")
            .join("resources")
            .join(lib),
        exe_dir
            .join("../lib")
            .join("daal-desktop")
            .join("resources")
            .join(lib),
        exe_dir
            .join("../lib")
            .join("Daal")
            .join("resources")
            .join(lib),
        exe_dir.join(lib),
    ];
    for p in candidates {
        if p.exists() {
            return Some(p);
        }
    }
    None
}

#[cfg(all(test, desktop))]
mod locate_tests {
    use super::*;
    use std::fs;

    fn touch(p: &Path) {
        if let Some(parent) = p.parent() {
            fs::create_dir_all(parent).unwrap();
        }
        fs::write(p, b"").unwrap();
    }

    #[test]
    fn locate_finds_in_resources_subdir() {
        // Tauri's NSIS / .deb / .AppImage install layout.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().to_path_buf();
        let state_dir = tmp.path().join("state");
        let dll = exe_dir.join("resources").join("libdaalcore.dll");
        touch(&dll);
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.dll")
            .expect("should find DLL in resources/");
        assert_eq!(found.canonicalize().unwrap(), dll.canonicalize().unwrap());
    }

    #[test]
    fn locate_finds_in_app_resources_dir() {
        // macOS .app bundle layout: exe lives in <App>/Contents/MacOS/,
        // resources live in <App>/Contents/Resources/.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().join("Contents").join("MacOS");
        fs::create_dir_all(&exe_dir).unwrap();
        let dylib = tmp
            .path()
            .join("Contents")
            .join("Resources")
            .join("libdaalcore.dylib");
        touch(&dylib);
        let state_dir = tmp.path().join("state");
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.dylib")
            .expect("should find dylib in ../Resources/");
        assert_eq!(found.canonicalize().unwrap(), dylib.canonicalize().unwrap());
    }

    #[test]
    fn locate_finds_in_linux_lib_subdir_legacy_daal() {
        // Legacy productName "Daal" layout (alpha.1 builds before
        // the rename): /usr/lib/Daal/resources/libdaalcore.so
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().join("usr").join("bin");
        std::fs::create_dir_all(&exe_dir).unwrap();
        let so = tmp
            .path()
            .join("usr")
            .join("lib")
            .join("Daal")
            .join("resources")
            .join("libdaalcore.so");
        touch(&so);
        let state_dir = tmp.path().join("state");
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.so")
            .expect("should find .so via legacy Daal/ path");
        assert_eq!(found.canonicalize().unwrap(), so.canonicalize().unwrap());
    }

    #[test]
    fn locate_finds_in_linux_lib_subdir_with_space() {
        // Current productName "Daal Desktop" → tauri-bundler may emit
        // /usr/lib/Daal Desktop/resources/libdaalcore.so verbatim.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().join("usr").join("bin");
        std::fs::create_dir_all(&exe_dir).unwrap();
        let so = tmp
            .path()
            .join("usr")
            .join("lib")
            .join("Daal Desktop")
            .join("resources")
            .join("libdaalcore.so");
        touch(&so);
        let state_dir = tmp.path().join("state");
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.so")
            .expect("should find .so in 'Daal Desktop' resources path");
        assert_eq!(found.canonicalize().unwrap(), so.canonicalize().unwrap());
    }

    #[test]
    fn locate_finds_in_linux_lib_subdir_lowercased() {
        // Or tauri-bundler may emit the sanitised form
        // /usr/lib/daal-desktop/resources/libdaalcore.so.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().join("usr").join("bin");
        std::fs::create_dir_all(&exe_dir).unwrap();
        let so = tmp
            .path()
            .join("usr")
            .join("lib")
            .join("daal-desktop")
            .join("resources")
            .join("libdaalcore.so");
        touch(&so);
        let state_dir = tmp.path().join("state");
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.so")
            .expect("should find .so in daal-desktop/ resources path");
        assert_eq!(found.canonicalize().unwrap(), so.canonicalize().unwrap());
    }

    #[test]
    fn locate_falls_back_to_exe_adjacent() {
        // Raw `cargo build` / sideload layout — DLL right next to exe.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().to_path_buf();
        let state_dir = tmp.path().join("state");
        let so = exe_dir.join("libdaalcore.so");
        touch(&so);
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.so")
            .expect("should find adjacent to exe");
        assert_eq!(found.canonicalize().unwrap(), so.canonicalize().unwrap());
    }

    #[test]
    fn locate_returns_none_when_missing() {
        let tmp = tempfile::tempdir().unwrap();
        let state_dir = tmp.path().join("state");
        let result = locate_engine_lib_in(tmp.path(), &state_dir, "libdaalcore.so");
        assert!(result.is_none());
    }

    #[test]
    fn locate_prefers_resources_over_exe_adjacent() {
        // Both exist — `resources/` MUST win (it's the canonical
        // installed-bundle location). This guards against a future
        // refactor accidentally reordering the candidate list.
        let tmp = tempfile::tempdir().unwrap();
        let exe_dir = tmp.path().to_path_buf();
        let state_dir = tmp.path().join("state");
        let adjacent = exe_dir.join("libdaalcore.dll");
        touch(&adjacent);
        let bundled = exe_dir.join("resources").join("libdaalcore.dll");
        touch(&bundled);
        let found = locate_engine_lib_in(&exe_dir, &state_dir, "libdaalcore.dll").unwrap();
        assert_eq!(
            found.canonicalize().unwrap(),
            bundled.canonicalize().unwrap(),
            "must prefer resources/ subdir over exe-adjacent"
        );
    }
}

fn default_state_dir() -> PathBuf {
    // On Android, dirs_next::data_dir() returns None. Use the
    // sandboxed app-files directory exposed by the env, which Tauri
    // sets before our entry point runs. On iOS the home dir is the
    // app sandbox; <home>/Library/Application Support is the
    // standard data location.
    #[cfg(target_os = "android")]
    {
        // $HOME first, and only when it is usable: that is where every
        // install so far keeps its state, and it must not move. Some
        // devices give the app no HOME at all (seen on an Xperia with
        // Android 12, 2026-11-19: the state fell through to
        // /data/local/tmp, which an app cannot write, and the engine
        // never started). There the app's own files directory is asked
        // from Android.
        let home = std::env::var_os("HOME").map(PathBuf::from);
        let chosen = home
            .as_ref()
            .map(|p| p.join("files").join("daal"))
            .filter(|d| daal_wizard::dir_is_writable(d))
            .or_else(|| android_app_dir("getFilesDir").map(|f| f.join("daal")));
        if let Some(chosen) = chosen {
            // Earlier builds could end up in the CACHE directory ($TMPDIR
            // on Android) or under $HOME/.local/share: bring that state
            // here (see daal_wizard::adopt_earlier_state).
            let mut earlier = vec![std::env::temp_dir().join("daal")];
            if let Some(c) = android_app_dir("getCacheDir") {
                earlier.push(c.join("daal"));
            }
            if let Some(h) = &home {
                earlier.push(h.join(".local").join("share").join("daal"));
            }
            if let Some(x) = std::env::var_os("XDG_DATA_HOME") {
                earlier.push(PathBuf::from(x).join("daal"));
            }
            for e in &earlier {
                log::info!("earlier state candidate {e:?}: dir={} db={}", e.is_dir(), e.join("wizard.db").is_file());
            }
            let now = std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_secs())
                .unwrap_or(0);
            let dir = match daal_wizard::adopt_earlier_state(&chosen, &earlier, now) {
                daal_wizard::Adopted::Nothing => chosen,
                daal_wizard::Adopted::Moved { from, set_aside } => {
                    log::warn!("state moved from {from:?} to {chosen:?}; the directory that stood there is kept at {set_aside:?}");
                    chosen
                }
                daal_wizard::Adopted::UseInPlace(from) => {
                    log::warn!("state left at {from:?}: it could not be moved to {chosen:?}");
                    from
                }
            };
            log::info!("state directory {dir:?}");
            daal_wizard::mark_state_home(&dir);
            return dir;
        }
    }
    #[cfg(target_os = "ios")]
    {
        if let Ok(p) = std::env::var("HOME") {
            return PathBuf::from(p)
                .join("Library")
                .join("Application Support")
                .join("daal");
        }
    }
    if let Some(d) = dirs_next::data_dir() {
        return d.join("daal");
    }
    std::env::temp_dir().join("daal")
}

/// The app's files and cache directories as handed over by Kotlin
/// (`DaalCoreBridge.ensureEngine`) or read from the activity's context
/// in `run()`. Set once; the first value wins, so both paths agree.
#[cfg(target_os = "android")]
static APP_DIRS: std::sync::OnceLock<(PathBuf, PathBuf)> = std::sync::OnceLock::new();

/// The activity's Android context, or None when there is none: tao sets
/// it in the activity's create and releases it in its destroy, and a
/// process started by the VPN service (F17) never has one.
/// `ndk_context::android_context()` panics then, so it is asked under
/// `catch_unwind`.
#[cfg(target_os = "android")]
fn live_android_context() -> Option<ndk_context::AndroidContext> {
    let ctx = std::panic::catch_unwind(ndk_context::android_context).ok()?;
    if ctx.vm().is_null() || ctx.context().is_null() {
        return None;
    }
    Some(ctx)
}

/// One of the app's own directories from Android (`getFilesDir`,
/// `getCacheDir`), or None when the context or the call is unavailable.
/// The directories Kotlin handed over come first: a process started by
/// the VPN service has no activity context to ask.
#[cfg(target_os = "android")]
fn android_app_dir(method: &str) -> Option<PathBuf> {
    if let Some((files, cache)) = APP_DIRS.get() {
        match method {
            "getFilesDir" => return Some(files.clone()),
            "getCacheDir" => return Some(cache.clone()),
            _ => {}
        }
    }
    let ctx = live_android_context()?;
    let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }.ok()?;
    let mut env = vm.attach_current_thread().ok()?;
    let context = unsafe { jni::objects::JObject::from_raw(ctx.context().cast()) };
    let run = |env: &mut jni::JNIEnv| -> jni::errors::Result<String> {
        let file = env.call_method(&context, method, "()Ljava/io/File;", &[])?.l()?;
        let path = env
            .call_method(&file, "getAbsolutePath", "()Ljava/lang/String;", &[])?
            .l()?;
        let s: String = env.get_string(&jni::objects::JString::from(path))?.into();
        Ok(s)
    };
    match run(&mut env) {
        Ok(s) if !s.is_empty() => Some(PathBuf::from(s)),
        _ => {
            if env.exception_check().unwrap_or(false) {
                let _ = env.exception_clear();
            }
            None
        }
    }
}

/// Make sure the process has a temp directory it can write. Without
/// TMPDIR, `std::env::temp_dir()` is /data/local/tmp on Android, which
/// an app cannot write: every staged file would fail. Leaves a working
/// TMPDIR alone.
#[cfg(target_os = "android")]
fn ensure_android_temp_dir() {
    if daal_wizard::dir_is_writable(&std::env::temp_dir()) {
        return;
    }
    if let Some(cache) = android_app_dir("getCacheDir") {
        if daal_wizard::dir_is_writable(&cache) {
            // Called once at start, before any other thread is spawned
            // by this crate.
            std::env::set_var("TMPDIR", &cache);
        }
    }
}

#[tauri::command]
fn version_info(state: State<'_, AppState>) -> VersionInfo {
    cmd::version_info(&state)
}

/// What went wrong at start, kept for `engine_status`.
pub struct StartupProblems {
    /// The operator database could not be opened; publisher features
    /// are unavailable. The host's own words — for a details area.
    publisher_store_error: Option<String>,
}

/// `engine_status`: can the engine be used, and if not, why.
///
/// Never fails and never touches the engine's Core, so it is the one
/// call a page can always make. `engine_ready: false` means every
/// engine command is answering `engine_unavailable: …`; the page should
/// say so in its own words (the app could not start its connection
/// engine; restarting the app or freeing storage space are the things
/// to try) and keep `engine_error` for a details area.
#[derive(serde::Serialize)]
struct EngineStatus {
    engine_ready: bool,
    engine_error: Option<String>,
    publisher_store_ready: bool,
    publisher_store_error: Option<String>,
    /// A panic wipe happened and the page has not yet said its own half
    /// is done (client-ui lib/localTraces.ts): the page clears its
    /// storage, then answers `wipe_webview_done`. Read from the disk
    /// (daal-desktop-core wipe.rs, the webview's marker), so it holds
    /// across processes and turns false once the page has answered
    /// (review A-tests-rules-1, A-safety-4).
    wiped_at_start: bool,
}

#[tauri::command]
fn engine_status(state: State<'_, AppState>, problems: State<'_, StartupProblems>) -> EngineStatus {
    EngineStatus {
        engine_ready: state.engine.is_ready(),
        engine_error: state.engine.unavailable_reason(),
        publisher_store_ready: problems.publisher_store_error.is_none(),
        publisher_store_error: problems.publisher_store_error.clone(),
        wiped_at_start: daal_desktop_core::wipe::webview_pending(&state.state_dir),
    }
}

/// The page cleared its half of a wipe (its localStorage) and waited
/// long enough for the WebView to have written that to disk: the
/// webview's marker goes. Answers nothing about what was cleared.
#[tauri::command]
fn wipe_webview_done(state: State<'_, AppState>) -> Result<(), String> {
    cmdlog::logged("wipe_webview_done", || {
        daal_desktop_core::wipe::clear_webview_pending(&state.state_dir).map_err(|e| format!("{:?}", e.kind()))
    })
}

/// Render a `DesktopError` for the React layer. When the error is a
/// `bundle_rs::Error` we prepend its stable `code()` so the UI can
/// look up friendly i18n copy (e.g. `ErrInvalidSignature` ->
/// "This bundle's signature doesn't match its publisher key — the
///  file is corrupt or was tampered with."). Other errors fall back
/// to the plain Display form, which is already user-facing in
/// existing toasts.
fn render_bundle_err(e: &daal_desktop_core::DesktopError) -> String {
    if let daal_desktop_core::DesktopError::Bundle(inner) = e {
        return format!("{}: {}", inner.code(), inner);
    }
    e.to_string()
}

#[tauri::command]
fn preview_bundle(path: String) -> Result<PreviewedBundle, String> {
    cmdlog::logged("preview_bundle", || {
    cmd::preview_bundle(PathBuf::from(path)).map_err(|e| render_bundle_err(&e))
    })
}

#[tauri::command]
fn import_sbp(state: State<'_, AppState>, path: String) -> Result<String, String> {
    cmdlog::logged("import_sbp", || {
    cmd::import_sbp(&state, PathBuf::from(path)).map_err(|e| render_bundle_err(&e))
    })
}

// -- Wave 4 Step 11 — a route that arrives as TEXT -------------------
//
// The offline channel the adversary leaves open bans executables and
// watches entropy and packet size, so the bundle travels as base64 in
// a chat message. `import_sbp` above takes a PATH; `import_sbp_bytes`
// below takes the pasted text.
//
// It is NOT a second importer. All it does is turn text into the same
// file the file picker would have produced and then call the very same
// command, `cmd::import_sbp` — the engine importer, returning the same
// verdict JSON, including the same first-seen-publisher trust prompt.
// A sealed `.sbpx` goes through `recipient_sbpx::import_sbpx` first —
// recipient identity and device custody — exactly as the picked-file
// path does. There is no branch here that skips a check, and there
// must never be one.
//
// The staged file is deleted the moment the call returns, including in
// the trust-prompt case: `abi.ImportSBP` copies the bundle body into
// the pending-prompt store (in memory and on disk) before returning,
// so `resolve_trust_prompt` never reads the path again.

/// Render a `PasteError` with its stable code prefix, the same shape
/// `render_bundle_err` produces, so `AddSheet.friendlyError` can swap
/// in `add.err.<code>` copy in the user's language.
fn render_paste_err(e: &daal_wizard::recipient_paste::PasteError) -> String {
    format!("{}: {}", e.code(), e)
}

/// Same convention for the `.sbpx` unwrap step, so the paste lane and the
/// file-picker lane render identical copy for identical failures.
fn render_sbpx_err(e: &daal_wizard::recipient_sbpx::SbpxImportError) -> String {
    format!("{}: {}", e.code(), e)
}

/// Deletes its file on drop. Pasted bundles and unwrapped `.sbpx`
/// plaintext are written to disk only because every verifier we own
/// takes a path; they must not outlive the call that needed them.
struct StagedTemp(PathBuf);

impl Drop for StagedTemp {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// Decode + stage pasted text, unwrapping a sealed envelope if that is
/// what arrived. Returns the path to verify plus the guards that erase
/// the staged bytes when the caller returns.
fn stage_pasted_for_import(
    wstate: &State<'_, WizardStateMgr>,
    text: &str,
) -> Result<(PathBuf, StagedTemp, Option<StagedTemp>), String> {
    use daal_wizard::recipient_paste::PastedKind;

    let staged = daal_wizard::recipient_paste::stage_pasted_text(&wstate.0.staging_dir, text)
        .map_err(|e| render_paste_err(&e))?;
    let staged_guard = StagedTemp(staged.path.clone());
    match staged.kind {
        PastedKind::Sbp => Ok((staged.path, staged_guard, None)),
        PastedKind::Sbpx => {
            // Same gate as the picked-file path: the envelope is
            // addressed to ONE phone, and arriving as a chat message
            // does not change that.
            let plain = daal_wizard::recipient_sbpx::import_sbpx(&wstate.0, &staged.path)
                .map_err(|e| render_sbpx_err(&e))?;
            let plain_guard = StagedTemp(plain.clone());
            Ok((plain, staged_guard, Some(plain_guard)))
        }
    }
}

/// Import a pasted bundle. Returns the engine's verdict JSON,
/// unchanged and identical in shape to `import_sbp`.
#[tauri::command]
fn import_sbp_bytes(
    state: State<'_, AppState>,
    wstate: State<'_, WizardStateMgr>,
    text: String,
) -> Result<String, String> {
    cmdlog::logged("import_sbp_bytes", || {
    let (path, _staged, _plain) = stage_pasted_for_import(&wstate, &text)?;
    cmd::import_sbp(&state, path).map_err(|e| render_bundle_err(&e))
    })
}

#[tauri::command]
fn resolve_trust_prompt(
    state: State<'_, AppState>,
    fingerprint: String,
    decision: i32,
) -> Result<String, String> {
    cmdlog::logged("resolve_trust_prompt", || {
    cmd::resolve_trust_prompt(&state, &fingerprint, decision).map_err(|e| e.to_string())
    })
}

/// `engine_set_route` does not return when the engine has started: it
/// returns when the engine has PROVED the route by one real round trip
/// through it (core/engine/proof.go) — milliseconds on a good route,
/// about 8 s on a dead one, up to ~30 s on a link that is crawling.
///
/// A plain `#[tauri::command] fn` runs on the main thread, which is the
/// thread that runs the window's event loop: the whole app froze for the
/// length of the check, and `disconnect` — the one command that cancels
/// it — queued behind it. So this one is async and does the blocking
/// call on the blocking pool. `disconnect` stays a main-thread command:
/// `engine_clear_route` abandons a check in flight at once, and this
/// call then returns "connection attempt cancelled".
#[tauri::command]
async fn connect(app: tauri::AppHandle, route_id: String) -> Result<(), String> {
    cmdlog::result("connect", async move {
    // Desktop: the person's connect is the wish to be connected, this
    // way, at the next start too (desktop packaging spec D13, D14).
    #[cfg(desktop)]
    shell::person_connect(
        &app.state::<AppState>().state_dir,
        daal_desktop_core::connect_wish::Way::Route { route_id: route_id.clone() },
    );
    tauri::async_runtime::spawn_blocking(move || {
        let state = app.state::<AppState>();
        cmd::connect(&state, ConnectRequest { route_id }).map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| format!("connect: {e}"))?
    }.await)
}

/// Connect without naming a route: the engine picks, tries, moves on
/// (`engine_connect_auto`). Async for the reason `connect` is: the call
/// blocks for the connection check of every route it tries.
///
/// Returns a JSON string.
///
///  * Desktop: the engine's own answer —
///    `{"connected","route_id","family","tried":[…],"verdict","candidates"}`.
///    Nothing connected is `connected:false` with a verdict code, not
///    an error. `disconnect` abandons it (`"cancelled"` entries).
///  * Android: `{"pending":true,"platform":"android"}`. The connect is
///    run by the VPN service (the plugin's `vpn_start` with no route
///    id, which also runs the system's VPN permission prompt) and has
///    only been STARTED when this returns: the page reads progress from
///    the diagnostics `auto` object and the result from `vpn_status`.
#[tauri::command]
async fn connect_auto(app: tauri::AppHandle) -> Result<String, String> {
    cmdlog::result("connect_auto", async move {
    // Desktop (D13): recorded as automatic. A "Connect with this file"
    // (set_auto_scope, then this) is recorded as automatic too, so the
    // replay at the next start tries every route, not only that file's.
    #[cfg(desktop)]
    shell::person_connect(&app.state::<AppState>().state_dir, daal_desktop_core::connect_wish::Way::Auto);
    tauri::async_runtime::spawn_blocking(move || connect_auto_blocking(&app))
        .await
        .map_err(|e| format!("connect_auto: {e}"))?
    }.await)
}

#[cfg(not(target_os = "android"))]
fn connect_auto_blocking(app: &tauri::AppHandle) -> Result<String, String> {
    let state = app.state::<AppState>();
    cmd::connect_auto(&state).map_err(|e| e.to_string())
}

#[cfg(target_os = "android")]
fn connect_auto_blocking(app: &tauri::AppHandle) -> Result<String, String> {
    use tauri_plugin_daal_platform::PlatformExt;
    // "" = no route named = automatic (see VpnStartRequest::route_id).
    let started = app.platform().vpn_start("").map_err(|e| e.to_string())?;
    Ok(serde_json::json!({
        "pending": true,
        "platform": started.platform,
        "applied": started.applied,
    })
    .to_string())
}

#[cfg(mobile)]
#[tauri::command]
fn disconnect(state: State<'_, AppState>) -> Result<(), String> {
    cmdlog::logged("disconnect", || cmd::disconnect(&state).map_err(|e| e.to_string()))
}

/// Desktop: the system proxy is put back first (gsettings calls, about a
/// second at worst), so the work runs on the blocking pool rather than
/// the window's thread. `engine_clear_route` still abandons a connect in
/// flight at once.
#[cfg(desktop)]
#[tauri::command]
async fn disconnect(app: tauri::AppHandle) -> Result<(), String> {
    tauri::async_runtime::spawn_blocking(move || {
        let state = app.state::<AppState>();
        // A person's disconnect: not connected at the next start (D13).
        shell::person_disconnect(&state.state_dir);
        cmdlog::logged("disconnect", || cmd::disconnect(&state).map_err(|e| e.to_string()))
    })
    .await
    .map_err(|e| format!("disconnect: {e}"))?
}

/// The page's language, for the tray and the first-close line (desktop
/// packaging spec D15). Mobile: nothing to do.
#[tauri::command]
fn set_shell_locale(app: tauri::AppHandle, locale: String) {
    #[cfg(desktop)]
    shell::set_locale(&app, &locale);
    #[cfg(mobile)]
    let _ = (app, locale);
}

/// Start at login (M1.4): `{available, enabled, blocked_by_os}`.
#[tauri::command]
fn autostart_status() -> serde_json::Value {
    #[cfg(desktop)]
    {
        serde_json::to_value(shell::autostart_status()).unwrap_or(serde_json::Value::Null)
    }
    #[cfg(mobile)]
    {
        serde_json::json!({ "available": false, "enabled": false, "blocked_by_os": false })
    }
}

/// The Settings switch for start at login.
#[tauri::command]
fn autostart_set(on: bool) -> Result<serde_json::Value, String> {
    cmdlog::logged("autostart_set", || {
    #[cfg(desktop)]
    {
        shell::autostart_set(on).map(|s| serde_json::to_value(s).unwrap_or(serde_json::Value::Null))
    }
    #[cfg(mobile)]
    {
        let _ = on;
        Err("not available here".to_string())
    }
    })
}

/// Desktop proxy mode: `{mode, capable, listen, system, backend, code?}`
/// (specs/desktop-proxy-mode-v1.md §4.4). The page merges it into the
/// connection.
#[cfg(desktop)]
#[tauri::command]
fn proxy_status(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("proxy_status", || cmd::proxy_status(&state).map_err(|e| e.to_string()))
}

/// Mobile: there is no proxy mode; the page never asks.
#[cfg(mobile)]
#[tauri::command]
fn proxy_status() -> Result<String, String> {
    cmdlog::logged("proxy_status", || Err("proxy_status: not on this platform".to_string()))
}

#[tauri::command]
fn diagnostics_explain(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("diagnostics_explain", || cmd::diagnostics_explain(&state).map_err(|e| e.to_string()))
}

// -- D-2.1 — display-summary surface ---------------------------------

#[tauri::command]
fn route_summary(state: State<'_, AppState>, route_id: String) -> Result<String, String> {
    cmdlog::logged("route_summary", || cmd::route_summary(&state, &route_id).map_err(|e| e.to_string()))
}

#[tauri::command]
fn available_routes(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("available_routes", || cmd::available_routes(&state).map_err(|e| e.to_string()))
}

#[tauri::command]
fn throughput_snapshot(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("throughput_snapshot", || cmd::throughput_snapshot(&state).map_err(|e| e.to_string()))
}

/// Device Custody B5: full multiplatform panic-wipe.
///
/// The order is `daal_desktop_core::wipe::run` (PANIC-WIPE-CRASH, walk
/// 2026-12-12; tested there):
///
///   0. The wipe marker beside the state directory, before anything is
///      removed: a process killed mid-wipe finishes it at the next start
///      (`finish_interrupted_wipe`, and the engine's own init).
///   1. The VPN stopped and waited for (`stop_vpn_for_wipe`): on Android
///      the wish to stay connected, the watchdog job and the "off"
///      notification are forgotten (F17), and the service's teardown —
///      which calls into the engine — has finished (bounded) before the
///      engine is wiped. On the Sony that teardown ran during the wipe
///      and the process died with everything still on disk.
///   2. The shell's secrets (`forget_wizard_secrets`): keystore aliases
///      known to the wizard DB (publisher Ed25519 priv, cloud-provider
///      token, cell admin / signer privs; OS keyring on desktop,
///      `<state>/keyblobs/` on Android), every custody blob, the
///      in-memory DWK, the staging dir (outside state_dir on desktop),
///      the setup journals. An audit event is appended first.
///   3. The files the shell keeps open under `state_dir` let go of
///      (`release_state_files`): Windows cannot delete an open file.
///   4. `engine.panic_wipe()`: the engine shuts down and removes
///      `state_dir` (wizard.db, custody/, keyblobs/, engine routestore,
///      vault, logs).
///   5. `state_dir` removed by the shell as well: an engine that was not
///      running cannot wipe it.
///   6. Only once the state is gone: the marker cleared, then a fresh
///      start in place (`restart_after_wipe`: an empty operator database,
///      a fresh engine) so the app lands on its first screen rather than
///      "Daal did not start" (WIPE-AFTER-CARD).
///
/// Every step runs whatever the one before it answered. The answer is
/// success only when the state directory is gone.
///
/// Async, with the work on the blocking pool: the plugin calls wait for
/// the Kotlin side, which must not be waited for on the main thread. The
/// wizard state is optional: a phone whose operator database did not
/// open must still be able to wipe.
#[tauri::command]
async fn panic_wipe(app: tauri::AppHandle) -> Result<(), String> {
    tauri::async_runtime::spawn_blocking(move || {
        cmdlog::logged("panic_wipe", || panic_wipe_blocking(&app))
    })
    .await
    .map_err(|e| format!("join: {e}"))?
}

fn panic_wipe_blocking(app: &tauri::AppHandle) -> Result<(), String> {
    let state = app.state::<AppState>();
    let wstate = app.try_state::<WizardStateMgr>();
    let state_dir = state.state_dir.clone();
    let out = daal_desktop_core::wipe::run(
        &state_dir,
        || stop_vpn_for_wipe(app),
        || {
            if let Some(w) = &wstate {
                forget_wizard_secrets(&w.0);
            } else {
                forget_secrets_without_db(&state_dir);
            }
        },
        || release_state_files(wstate.as_ref().map(|w| &w.0)),
        || cmd::panic_wipe(&state).map_err(|e| e.to_string()),
        || restart_after_wipe(&state_dir, wstate.as_ref().map(|w| &w.0)),
    );
    log::info!(
        "panic_wipe: state_gone={} engine_ok={} marked={} restarted={}",
        out.state_gone,
        out.engine_ok,
        out.marked,
        out.restarted
    );
    out.result()
}

/// Step 1 of a wipe: the platform forgets the wish to stay connected
/// and stops the tunnel; on Android `vpn_stop` comes back once the VPN
/// service's engine teardown has run (bounded on the Kotlin side). A
/// no-op on desktop.
fn stop_vpn_for_wipe(app: &tauri::AppHandle) {
    use tauri_plugin_daal_platform::PlatformExt;
    // Desktop: the system proxy put back (or "direct") and its login
    // entry removed before anything is wiped: the marker that would let
    // a later start restore it lives in the state directory.
    #[cfg(desktop)]
    cmd::sysproxy_for_wipe(&app.state::<AppState>());
    // Desktop: the start-at-login entry and the launchers Daal wrote go
    // too (desktop packaging spec D12 b, D22).
    #[cfg(desktop)]
    shell::wipe_entries();
    if let Err(e) = app.platform().stay_on_forget() {
        log::warn!("panic_wipe: the wish to stay connected was not forgotten: {e}");
    }
    if let Err(e) = app.platform().vpn_stop() {
        log::warn!("panic_wipe: the VPN stop did not answer: {e}");
    }
}

/// Step 2 of a wipe: the shell's own secrets, best effort.
fn forget_wizard_secrets(ctx: &wcmd::WizardCtx) {
    let now = (ctx.clock)();
    let level = ctx.custody.level().as_str().to_string();
    let aliases = ctx.db.list_all_keystore_aliases().unwrap_or_default();
    let custody_history_count = ctx.db.list_recipient_identity_history().map(|h| h.len()).unwrap_or(0);
    // The audit event before the destructive steps (it goes with the
    // database a moment later).
    let detail = serde_json::json!({
        "alias_count": aliases.len(),
        "custody_history_count": custody_history_count,
    });
    let _ = ctx.db.insert_custody_event(now, "panic_wipe", &level, &detail.to_string());
    for a in aliases {
        let _ = ctx.keystore.forget(&a);
    }
    let _ = ctx.custody.forget_prefix("");
    ctx.custody.lock();
    if ctx.staging_dir.exists() {
        let _ = std::fs::remove_dir_all(&ctx.staging_dir);
    }
    // They live under state_dir and step 3 removes that too, but they
    // name cloud servers and addresses: not left to the engine alone.
    let _ = std::fs::remove_dir_all(&ctx.journal_dir);
}

/// Step 3 of a wipe: every file the shell keeps open under the state
/// directory is let go of, or Windows refuses to delete the directory
/// (Windows VM, 2026-12-17: "Daal could not confirm the erase").
///
/// - the operator database (wizard.db, -wal, -shm): moved to an empty
///   in-memory database until `restart_after_wipe` reopens the file;
/// - `sysproxy.lock`: already let go of in step 1 (`restore_for_wipe`).
///
/// Nothing else stays open there: the engine closes its own store in
/// its wipe, the shell prefs, the connect wish and the markers are
/// written and closed at once, custody blobs and keys are read on
/// demand, the instance lock sits beside the state directory, and the
/// control channel is a named pipe on Windows (a socket under the
/// runtime directory on Linux, where an open file never stops a
/// delete).
fn release_state_files(wizard: Option<&wcmd::WizardCtx>) {
    if let Some(ctx) = wizard {
        if let Err(e) = ctx.db.release_for_wipe() {
            log::warn!("panic_wipe: the operator database was not let go of: {}", cmdlog::scrub(&e.to_string()));
        }
    }
}

/// Step 2 when the operator database was never opened (it failed at
/// start), and the first half of finishing a wipe at start: what can be
/// reached without the running wizard. The database file, if any, is
/// opened only to list the keystore aliases it names.
fn forget_secrets_without_db(state_dir: &Path) {
    let db_path = state_dir.join("wizard.db");
    if db_path.is_file() {
        if let Ok(db) = OperatorDb::open_at(&db_path) {
            let keystore = Keystore::new_os(state_dir);
            for a in db.list_all_keystore_aliases().unwrap_or_default() {
                let _ = keystore.forget(&a);
            }
        }
    }
    #[cfg(not(target_os = "android"))]
    {
        let staging = default_staging_dir();
        if staging.exists() {
            let _ = std::fs::remove_dir_all(&staging);
        }
    }
}

/// Step 6 of a wipe, once the state is gone: the operator database
/// reopened empty in place (its old handle read the deleted file) and a
/// fresh engine started on the same directory through the same path as
/// every start (`ensure_engine`).
fn restart_after_wipe(state_dir: &Path, wizard: Option<&wcmd::WizardCtx>) {
    // The wiped directory was this install's state home; say so again,
    // or the next start would look for "earlier state" to adopt.
    #[cfg(target_os = "android")]
    daal_wizard::mark_state_home(state_dir);
    if let Some(ctx) = wizard {
        if let Err(e) = ctx.db.reopen_empty_at(state_dir.join("wizard.db")) {
            log::error!("panic_wipe: the operator database was not reopened: {}", cmdlog::scrub(&e.to_string()));
        }
        // Custody's directory and binding salt went with the state:
        // a new store in place, or every put fails until a restart
        // (review A-safety-2).
        if let Err(e) = ctx.custody.reset_after_wipe() {
            log::error!("panic_wipe: custody was not reset: {}", cmdlog::scrub(&e.to_string()));
        }
    }
    // The lock file went with the state directory: take it again.
    #[cfg(desktop)]
    if let Some(o) = daal_desktop_core::sysproxy::installed() {
        o.after_wipe();
    }
    // Nothing is seeded again: no login entry, no launcher (owner:
    // off after a panic wipe).
    #[cfg(desktop)]
    shell::after_wipe(state_dir);
    let r = ensure_engine();
    let code = daal_desktop_core::engine_boot::boot_code(&r);
    log::info!("panic_wipe: fresh engine after the wipe rc={code}");
}

/// What the start found about an earlier wipe (set once, by the first
/// `ensure_engine` of the process, before anything is loaded).
static WIPE_AT_START: std::sync::OnceLock<daal_desktop_core::wipe::AtStart> = std::sync::OnceLock::new();

/// A panic wipe that was cut off (the app was killed in the middle):
/// finished before the engine is loaded or the operator database opened.
fn finish_interrupted_wipe(state_dir: &Path) {
    // Desktop: the system proxy's owner was made first thing at this
    // start and holds `sysproxy.lock` inside the state directory. On
    // Windows that open file kept the directory from being removed, so a
    // cut-off wipe was never finished by a restart. Its part of a wipe
    // runs as in a whole one (proxy back, marker and login entry gone,
    // lock let go of), and the lock is taken again afterwards.
    #[cfg(desktop)]
    let owner = daal_desktop_core::wipe::is_pending(state_dir)
        .then(daal_desktop_core::sysproxy::installed)
        .flatten();
    #[cfg(desktop)]
    if let Some(o) = &owner {
        let _ = o.restore_for_wipe();
    }
    let at = daal_desktop_core::wipe::finish_pending(state_dir, || forget_secrets_without_db(state_dir));
    #[cfg(desktop)]
    if let Some(o) = &owner {
        o.after_wipe();
    }
    #[cfg(target_os = "android")]
    if at == daal_desktop_core::wipe::AtStart::Finished {
        // As after any wipe: this is still the state home.
        daal_wizard::mark_state_home(state_dir);
    }
    // Desktop: a wipe cut off before its shell part, finished as the
    // whole wipe would have (entries gone, nothing seeded again).
    #[cfg(desktop)]
    if at == daal_desktop_core::wipe::AtStart::Finished {
        shell::wipe_entries();
        shell::after_wipe(state_dir);
    }
    let _ = WIPE_AT_START.set(at);
}

fn wipe_unfinished_at_start() -> bool {
    WIPE_AT_START.get() == Some(&daal_desktop_core::wipe::AtStart::Unfinished)
}

#[tauri::command]
fn export_diagnostics(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("export_diagnostics", || cmd::export_diagnostics(&state).map_err(|e| e.to_string()))
}

// ---- network test (engine_field_probe_*, specs/field-probe-v2.md) ----
//
// Start returns at once (the run goes on in the engine); the page polls
// field_probe_status. On Android the start also asks the platform plugin
// for what the engine cannot see (the network's DNS servers, Private DNS
// mode, VPN up, global IPv6, "blocked without VPN") and starts its watch
// for the length of the run: network facts to the engine, and a cancel
// when a VPN appears (FieldProbeWatch.kt). The watch stops when the
// status says the run is over, on cancel and on discard. The DNS server
// addresses are merged into the options here and go nowhere else:
// cmdlog writes failures only, scrubbed.
//
// Async with the work on the blocking pool: the plugin call waits for
// the Kotlin side, which must not be waited for on the main thread.

/// The plugin's watch is on (so a status that says "over" stops it).
static FIELD_PROBE_WATCHING: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

/// The page's start options with what the phone knows put in. The page
/// sends the person's choices (`network_label`, `consent_version`); the
/// phone's facts replace whatever the page guessed for its own keys,
/// except that a VPN either side saw counts.
fn with_host_facts(opts_json: &str, host: Option<&tauri_plugin_daal_platform::models::FieldProbeHost>) -> String {
    let Some(h) = host else { return opts_json.to_string() };
    let Ok(serde_json::Value::Object(mut o)) = serde_json::from_str::<serde_json::Value>(opts_json) else {
        // Not an object: the engine answers -1 for it, as before.
        return opts_json.to_string();
    };
    o.insert("dns_servers".into(), serde_json::json!(h.dns_servers));
    if !h.private_dns.is_empty() {
        o.insert("private_dns".into(), serde_json::json!(h.private_dns));
    }
    let page_vpn = o.get("vpn_active").and_then(|v| v.as_bool()).unwrap_or(false);
    o.insert("vpn_active".into(), serde_json::json!(page_vpn || h.vpn_active));
    o.insert("ipv6_global".into(), serde_json::json!(h.ipv6_global));
    let page_blocked = o.get("blocked").and_then(|v| v.as_bool()).unwrap_or(false);
    o.insert("blocked".into(), serde_json::json!(page_blocked || h.blocked));
    serde_json::Value::Object(o).to_string()
}

fn field_probe_watch(app: &tauri::AppHandle, on: bool) -> Option<tauri_plugin_daal_platform::models::FieldProbeHost> {
    use tauri_plugin_daal_platform::PlatformExt;
    match app.platform().field_probe_watch(on) {
        Ok(h) => {
            FIELD_PROBE_WATCHING.store(on && h.is_some(), std::sync::atomic::Ordering::SeqCst);
            h
        }
        Err(e) => {
            FIELD_PROBE_WATCHING.store(false, std::sync::atomic::Ordering::SeqCst);
            log::warn!("network test: the phone's watch is not available: {e}");
            None
        }
    }
}

fn field_probe_unwatch(app: &tauri::AppHandle) {
    if FIELD_PROBE_WATCHING.swap(false, std::sync::atomic::Ordering::SeqCst) {
        let _ = field_probe_watch(app, false);
    }
}

#[cfg(test)]
mod field_probe_tests {
    use super::with_host_facts;
    use tauri_plugin_daal_platform::models::FieldProbeHost;

    #[test]
    fn the_phones_facts_go_into_the_start_options() {
        let page = r#"{"network_label":"mci","consent_version":1,"vpn_active":false}"#;
        // Desktop: nothing to add, the page's options as they are.
        assert_eq!(with_host_facts(page, None), page);
        let host = FieldProbeHost {
            watching: true,
            dns_servers: vec!["192.0.2.53".into()],
            private_dns: "strict".into(),
            vpn_active: true,
            ipv6_global: true,
            blocked: false,
        };
        let v: serde_json::Value = serde_json::from_str(&with_host_facts(page, Some(&host))).unwrap();
        assert_eq!(v["network_label"], "mci");
        assert_eq!(v["consent_version"], 1);
        assert_eq!(v["dns_servers"][0], "192.0.2.53");
        assert_eq!(v["private_dns"], "strict");
        assert_eq!(v["vpn_active"], true);
        assert_eq!(v["ipv6_global"], true);
        assert_eq!(v["blocked"], false);
        // Not JSON: left for the engine to refuse.
        assert_eq!(with_host_facts("nope", Some(&host)), "nope");
    }
}

/// Run `f` on the blocking pool; the caller logs the outcome.
async fn field_probe_blocking<T: Send + 'static>(
    app: tauri::AppHandle,
    f: impl FnOnce(&tauri::AppHandle) -> Result<T, String> + Send + 'static,
) -> Result<T, String> {
    tauri::async_runtime::spawn_blocking(move || f(&app))
        .await
        .map_err(|e| format!("join: {e}"))
        .and_then(|r| r)
}

/// "Check for a new address": one engine walk for a newer signed relay
/// file, on the blocking pool (it can take up to about a minute).
#[tauri::command]
async fn relaypack_refresh(app: tauri::AppHandle, relay_pack_id: Option<String>) -> Result<String, String> {
    cmdlog::result("relaypack_refresh", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        cmd::relaypack_refresh(&state, relay_pack_id.as_deref().unwrap_or("")).map_err(|e| e.to_string())
    })
    .await)
}

/// "Connect with this file": arm the next automatic connect (desktop
/// `connect_auto`, Android `vpn_start` with no route id) to choose only
/// among this file's routes. The engine lives in this process on both,
/// so the scope armed here is the one the VPN service's connect takes.
/// The ids are never logged.
#[tauri::command]
fn set_auto_scope(state: State<'_, AppState>, route_ids: Vec<String>) -> Result<i32, String> {
    cmdlog::logged("set_auto_scope", || cmd::set_auto_scope(&state, &route_ids).map_err(|e| e.to_string()))
}

/// Optional add-ons, standby address: the recipient types the key they
/// were sent. Answers "not in this engine library" until the engine
/// lane (S7) exports `engine_standby_key`.
#[tauri::command]
async fn recipient_standby_key(
    app: tauri::AppHandle,
    relay_pack_id: Option<String>,
    key: String,
) -> Result<String, String> {
    cmdlog::result("recipient_standby_key", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        cmd::standby_key(&state, relay_pack_id.as_deref().unwrap_or(""), &key).map_err(|e| e.to_string())
    })
    .await)
}

/// "Check all routes" (start: true) and its progress (start: false):
/// the engine's survey of the file's routes beside the tunnel
/// (core/abi/survey.go). Returns at once either way.
#[tauri::command]
async fn survey_routes(app: tauri::AppHandle, start: Option<bool>) -> Result<String, String> {
    let start = start.unwrap_or(false);
    cmdlog::result("survey_routes", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        cmd::survey_routes(&state, start).map_err(|e| e.to_string())
    })
    .await)
}

#[tauri::command]
async fn field_probe_start(app: tauri::AppHandle, opts_json: String) -> Result<String, String> {
    cmdlog::result("field_probe_start", field_probe_blocking(app, move |app| {
        let host = field_probe_watch(app, true);
        let opts = with_host_facts(&opts_json, host.as_ref());
        let state = app.state::<AppState>();
        let r = cmd::field_probe_start(&state, &opts).map_err(|e| e.to_string());
        let started = r
            .as_ref()
            .ok()
            .and_then(|b| serde_json::from_str::<serde_json::Value>(b).ok())
            .and_then(|v| v.get("started").and_then(|s| s.as_bool()))
            .unwrap_or(false);
        if !started {
            // Refused (or failed): there is no run to watch.
            field_probe_unwatch(app);
        }
        r
    })
    .await)
}

#[tauri::command]
async fn field_probe_status(app: tauri::AppHandle) -> Result<String, String> {
    cmdlog::result("field_probe_status", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        let r = cmd::field_probe_status(&state).map_err(|e| e.to_string());
        let running = r
            .as_ref()
            .ok()
            .and_then(|b| serde_json::from_str::<serde_json::Value>(b).ok())
            .map(|v| v.get("state").and_then(|s| s.as_str()) == Some("running"))
            .unwrap_or(false);
        if !running {
            field_probe_unwatch(app);
        }
        r
    })
    .await)
}

#[tauri::command]
async fn field_probe_cancel(app: tauri::AppHandle, reason: String) -> Result<bool, String> {
    cmdlog::result("field_probe_cancel", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        let r = cmd::field_probe_cancel(&state, &reason).map_err(|e| e.to_string());
        field_probe_unwatch(app);
        r
    })
    .await)
}

/// Seal the kept result (always a share: the engine writes it into its
/// own `fieldprobe-out/`, see `cmd::field_probe_seal`) and hand it to
/// the share sheet (Android) or show it in the file manager (desktop).
/// There is no plain seal command: the page never chooses where a file
/// goes, and a "save to file" would be the shell's own save dialog
/// copying this file out (not built).
/// Answers the seal's JSON; a refusal (`{"sealed":false,"refused"}`)
/// comes back as it is, with nothing shared.
#[tauri::command]
async fn field_probe_share(
    app: tauri::AppHandle,
    opts_json: String,
    chooser_title: Option<String>,
) -> Result<String, String> {
    cmdlog::result("field_probe_share", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        let body = cmd::field_probe_seal(&state, &opts_json).map_err(|e| e.to_string())?;
        let v: serde_json::Value = serde_json::from_str(&body).unwrap_or(serde_json::Value::Null);
        if v.get("sealed").and_then(|s| s.as_bool()) != Some(true) {
            return Ok(body);
        }
        let path = v.get("path").and_then(|p| p.as_str()).unwrap_or("");
        if path.is_empty() {
            return Err("field_probe_share: the sealed file has no path".to_string());
        }
        let title = chooser_title
            .as_deref()
            .map(str::trim)
            .filter(|t| !t.is_empty())
            .unwrap_or("Send");
        share_path(path, "application/octet-stream", title)?;
        Ok(body)
    })
    .await)
}

#[tauri::command]
async fn field_probe_discard(app: tauri::AppHandle) -> Result<i32, String> {
    cmdlog::result("field_probe_discard", field_probe_blocking(app, move |app| {
        field_probe_unwatch(app);
        let state = app.state::<AppState>();
        cmd::field_probe_discard(&state).map_err(|e| e.to_string())
    })
    .await)
}

// ---- field test (specs/field-test-v1.md §11.1, §11.4) ----

/// Test mode on this phone (`{"compiled","on","until","queued",...}`);
/// the page's marker and queue line read it. On the blocking pool: it
/// crosses into the engine.
#[tauri::command]
async fn fieldtest_status(app: tauri::AppHandle) -> Result<String, String> {
    cmdlog::result("fieldtest_status", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        cmd::fieldtest_status(&state).map_err(|e| e.to_string())
    })
    .await)
}

/// "Copy a report only the publisher can read": build, seal and queue a
/// report (trigger `person`) and answer its armored text. On the
/// blocking pool, never the UI thread: sealing takes up to about a
/// second on an old phone.
#[tauri::command]
async fn fieldtest_report(app: tauri::AppHandle) -> Result<String, String> {
    cmdlog::result("fieldtest_report", field_probe_blocking(app, move |app| {
        let state = app.state::<AppState>();
        cmd::fieldtest_report(&state).map_err(|e| e.to_string())
    })
    .await)
}

#[tauri::command]
fn set_mode(state: State<'_, AppState>, mode: String) -> Result<(), String> {
    cmdlog::logged("set_mode", || cmd::set_mode(&state, &mode).map_err(|e| e.to_string()))
}

#[tauri::command]
fn network_changed(
    state: State<'_, AppState>,
    kind: String,
    carrier: String,
    ssid: String,
) -> Result<String, String> {
    cmdlog::logged("network_changed", || {
    cmd::network_changed(&state, &kind, &carrier, &ssid).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn set_allow_bulk_capable(state: State<'_, AppState>, allow: bool) -> Result<(), String> {
    cmdlog::logged("set_allow_bulk_capable", || cmd::set_allow_bulk_capable(&state, allow).map_err(|e| e.to_string()))
}

#[tauri::command]
fn pointer_rotation_status(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("pointer_rotation_status", || cmd::pointer_rotation_status(&state).map_err(|e| e.to_string()))
}

#[tauri::command]
fn subscription_add(
    state: State<'_, AppState>,
    req: AddSubscriptionRequest,
) -> Result<String, String> {
    cmdlog::logged("subscription_add", || cmd::subscription_add(&state, req).map_err(|e| e.to_string()))
}

#[tauri::command]
fn subscription_refresh(
    state: State<'_, AppState>,
    subscription_id: String,
    timeout_ms: i32,
) -> Result<String, String> {
    cmdlog::logged("subscription_refresh", || {
    cmd::subscription_refresh(&state, &subscription_id, timeout_ms).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn route_delete(state: State<'_, AppState>, route_id: String) -> Result<(), String> {
    cmdlog::logged("route_delete", || cmd::route_delete(&state, &route_id).map_err(|e| e.to_string()))
}

#[tauri::command]
fn publisher_delete(state: State<'_, AppState>, publisher_id: String) -> Result<i32, String> {
    cmdlog::logged("publisher_delete", || {
    cmd::publisher_delete(&state, &publisher_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn subscription_remove(state: State<'_, AppState>, subscription_id: String) -> Result<(), String> {
    cmdlog::logged("subscription_remove", || {
    cmd::subscription_remove(&state, &subscription_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn subscription_list(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("subscription_list", || cmd::subscription_list(&state).map_err(|e| e.to_string()))
}

#[tauri::command]
fn heartbeat_tick(state: State<'_, AppState>) -> bool {
    cmd::heartbeat_tick(&state)
}

// ---- v0.2.x — full plumbing pass ----------------------------------

#[tauri::command]
fn apply_cooldown(
    state: State<'_, AppState>,
    route_id: String,
    seconds: i32,
) -> Result<(), String> {
    cmdlog::logged("apply_cooldown", || {
    cmd::apply_cooldown(&state, &route_id, seconds).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn lifecycle_event(state: State<'_, AppState>, token: String) -> Result<(), String> {
    cmdlog::logged("lifecycle_event", || cmd::lifecycle_event(&state, &token).map_err(|e| e.to_string()))
}

#[tauri::command]
fn probe_udp(state: State<'_, AppState>, timeout_ms: i32) -> i32 {
    cmd::probe_udp(&state, timeout_ms)
}
#[tauri::command]
fn probe_dns(state: State<'_, AppState>, timeout_ms: i32) -> i32 {
    cmd::probe_dns(&state, timeout_ms)
}
#[tauri::command]
fn probe_tcp443(state: State<'_, AppState>, timeout_ms: i32) -> i32 {
    cmd::probe_tcp443(&state, timeout_ms)
}

#[tauri::command]
fn scheduler_status(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("scheduler_status", || cmd::scheduler_status(&state).map_err(|e| e.to_string()))
}
#[tauri::command]
fn scheduler_tick(state: State<'_, AppState>) -> Result<(), String> {
    cmdlog::logged("scheduler_tick", || cmd::scheduler_tick(&state).map_err(|e| e.to_string()))
}
#[tauri::command]
fn stats_redacted(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("stats_redacted", || cmd::stats_redacted(&state).map_err(|e| e.to_string()))
}

#[tauri::command]
fn set_route_budget(
    state: State<'_, AppState>,
    route_id: String,
    budget_tag: String,
) -> Result<String, String> {
    cmdlog::logged("set_route_budget", || {
    cmd::set_route_budget(&state, &route_id, &budget_tag).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn set_auto_promotion(state: State<'_, AppState>, enabled: bool) {
    cmd::set_auto_promotion(&state, enabled)
}

#[tauri::command]
fn set_experimental_families_enabled(
    state: State<'_, AppState>,
    enabled: bool,
) -> Result<(), String> {
    cmdlog::logged("set_experimental_families_enabled", || {
    cmd::set_experimental_families_enabled(&state, enabled).map_err(|e| e.to_string())
    })
}

// The bootstrap pointer layer is retired (LAD-3B, wave 1): no screen may
// ask its placeholder host, so only the read-only status stays here.
#[tauri::command]
fn bootstrap_status(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("bootstrap_status", || cmd::bootstrap_status(&state).map_err(|e| e.to_string()))
}

#[tauri::command]
fn uri_detect(state: State<'_, AppState>, text: String) -> Result<String, String> {
    cmdlog::logged("uri_detect", || cmd::uri_detect(&state, &text).map_err(|e| e.to_string()))
}
#[tauri::command]
fn uri_import(state: State<'_, AppState>, raw_uri: String) -> Result<String, String> {
    cmdlog::logged("uri_import", || cmd::uri_import(&state, &raw_uri).map_err(|e| e.to_string()))
}

#[tauri::command]
fn loaded_wasm_modules(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("loaded_wasm_modules", || cmd::loaded_wasm_modules(&state).map_err(|e| e.to_string()))
}
#[tauri::command]
fn wasm_kill_switch_pubkey(state: State<'_, AppState>) -> Result<String, String> {
    cmdlog::logged("wasm_kill_switch_pubkey", || cmd::wasm_kill_switch_pubkey(&state).map_err(|e| e.to_string()))
}

// ---- FRP-5 wizard command shims ------------------------------------

/// `operator_id`: `Some(id)` updates that relay's token in place;
/// `None` creates a new relay. Passing the known id is what stops
/// Back→Next on the first wizard screen from minting duplicate
/// operator rows, each with its own custody aliases.
#[tauri::command]
fn wizard_store_cloud_token(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
    token: String,
    operator_id: Option<i64>,
) -> Result<i64, String> {
    cmdlog::logged("wizard_store_cloud_token", || {
    wcmd::store_cloud_token(&wstate.0, &provider, &token, operator_id).map_err(|e| e.to_string())
    })
}

/// Which relay's saved hosting key a new relay could reuse (no secret).
#[tauri::command]
fn wizard_saved_cloud_token(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
) -> Result<Option<wcmd::SavedCloudToken>, String> {
    cmdlog::logged("wizard_saved_cloud_token", || {
    wcmd::saved_cloud_token(&wstate.0, &provider).map_err(|e| e.to_string())
    })
}

/// Start a new relay with the hosting key another relay already saved.
#[tauri::command]
fn wizard_reuse_cloud_token(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
) -> Result<i64, String> {
    cmdlog::logged("wizard_reuse_cloud_token", || {
    wcmd::reuse_cloud_token(&wstate.0, &provider).map_err(|e| e.to_string())
    })
}

/// The Accounts page: check a pasted hosting key with one read-only
/// call and keep it for every new relay. The token crosses here once,
/// inbound. On the blocking pool: the check reaches the hosting company.
#[tauri::command]
async fn wizard_hosting_account_connect(
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::hosting_account::HostingConnectInput,
) -> Result<daal_wizard::hosting_account::HostingAccountState, String> {
    cmdlog::result(
        "wizard_hosting_account_connect",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::hosting_account::connect(ctx, &input.provider, &input.token)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Per hosting company: whether a key is on this phone. Local.
#[tauri::command]
fn wizard_hosting_account_status(
    wstate: State<'_, WizardStateMgr>,
) -> Result<
    std::collections::BTreeMap<String, daal_wizard::hosting_account::HostingAccountState>,
    String,
> {
    cmdlog::logged("wizard_hosting_account_status", || {
        daal_wizard::hosting_account::status(&wstate.0).map_err(|e| e.to_string())
    })
}

/// Forget the hosting account key; relays keep their own copies.
#[tauri::command]
fn wizard_hosting_account_disconnect(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
) -> Result<(), String> {
    cmdlog::logged("wizard_hosting_account_disconnect", || {
        daal_wizard::hosting_account::disconnect(&wstate.0, &provider).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_list_existing_servers(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::servers::ExistingServers, String> {
    cmdlog::logged("wizard_list_existing_servers", || {
    wcmd::list_existing_servers(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_list_server_types(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    region: String,
) -> Result<Vec<daal_wizard::cli_bridge::ServerTypeOption>, String> {
    cmdlog::logged("wizard_list_server_types", || {
    wcmd::list_server_types(&wstate.0, operator_id, &region).map_err(|e| e.to_string())
    })
}

/// L5's catalogue lookup: a DIFFERENT provider, with a credential the
/// operator has just typed and Daal has not stored.
///
/// The token crosses this boundary inbound only, for one read-only
/// call. It is persisted exactly once and only on success, in the L5
/// arm of `rotate_execute`, after the replacement relay exists.
#[tauri::command]
fn wizard_list_server_types_for(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
    region: String,
    token: String,
) -> Result<Vec<daal_wizard::cli_bridge::ServerTypeOption>, String> {
    cmdlog::logged("wizard_list_server_types_for", || {
    wcmd::list_server_types_for(&wstate.0, &provider, &region, &token).map_err(|e| e.to_string())
    })
}

/// Read-only: what is left on this relay's cloud account. Never
/// deletes. Its counterpart `account-reclaim` is deliberately NOT
/// exposed here.
#[tauri::command]
fn wizard_account_audit(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::cli_bridge::AccountAuditReport, String> {
    cmdlog::logged("wizard_account_audit", || {
    wcmd::account_audit(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_pricing_lookup(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    region: String,
    server_type: String,
) -> Result<daal_wizard::cli_bridge::Pricing, String> {
    cmdlog::logged("wizard_pricing_lookup", || {
    wcmd::pricing_lookup(&wstate.0, operator_id, &region, &server_type).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_select_profile(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    region: String,
    server_type: String,
    toolbox_profile: String,
    enabled_families: Vec<String>,
) -> Result<(), String> {
    cmdlog::logged("wizard_select_profile", || {
    wcmd::select_profile(
        &wstate.0,
        operator_id,
        &region,
        &server_type,
        &toolbox_profile,
        enabled_families,
    )
    .map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_publisher_keygen(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Fingerprint, String> {
    cmdlog::logged("wizard_publisher_keygen", || {
    wcmd::publisher_keygen(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_publisher_keyimport(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    priv_bytes_b64: String,
) -> Result<Fingerprint, String> {
    cmdlog::logged("wizard_publisher_keyimport", || {
    wcmd::publisher_keyimport(&wstate.0, operator_id, &priv_bytes_b64).map_err(|e| e.to_string())
    })
}

/// The check words of a relay's publisher key (UX-28): the send sheet's
/// line and the words shown again to a publisher who opens the app.
/// Reads only the public key on the operator row.
#[tauri::command]
fn wizard_publisher_check_words(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Fingerprint, String> {
    cmdlog::logged("wizard_publisher_check_words", || {
    wcmd::publisher_check_words(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_finalize_pre_provision(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<String, String> {
    cmdlog::logged("wizard_finalize_pre_provision", || {
    wcmd::finalize_pre_provision(&wstate.0, operator_id)
        .map(|p| p.to_string_lossy().to_string())
        .map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_list_operators(
    wstate: State<'_, WizardStateMgr>,
) -> Result<Vec<wcmd::OperatorSummary>, String> {
    cmdlog::logged("wizard_list_operators", || wcmd::list_operators(&wstate.0).map_err(|e| e.to_string()))
}

#[tauri::command]
fn wizard_get_operator_state(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<wcmd::OperatorState, String> {
    cmdlog::logged("wizard_get_operator_state", || {
    wcmd::get_operator_state(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_cancel_and_cleanup(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<(), String> {
    cmdlog::logged("wizard_cancel_and_cleanup", || {
    wcmd::cancel_and_cleanup(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// `wizard_provision_cancel`: the build screen's Cancel. The running
/// provision for this relay stops and rolls back what it created; its
/// own progress lines say what was removed, and `wizard_provision_run`
/// then returns the cancelled error.
#[tauri::command]
fn wizard_provision_cancel(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<(), String> {
    cmdlog::logged("wizard_provision_cancel", || {
    wcmd::provision_cancel(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// `wizard_relay_destroy`: remove a relay, and — when the user asked
/// for it — destroy the cloud server, ephemeral SSH key and firewall
/// behind it first.
///
/// `delete_server: false` is exactly [`wizard_cancel_and_cleanup`],
/// after waiting for the relay's lock.
/// `delete_server: true` reaches the provider API, so it blocks for as
/// long as that takes; an `Err` here means the cloud side refused and
/// the relay is still fully intact locally, ready to retry.
///
/// On the blocking pool because it waits for the relay's lock (review
/// LIVE-5): a delete beside a move would hand the old address to the
/// teardown. On the main thread that wait, and the provider calls,
/// would freeze the window.
#[tauri::command]
async fn wizard_relay_destroy(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    delete_server: bool,
    delete_own_server: Option<bool>,
) -> Result<wcmd::DestroyReport, String> {
    cmdlog::result(
        "wizard_relay_destroy",
        on_blocking_pool(wstate.inner(), move |ctx| {
            // `delete_own_server`: the person's answer to "Delete my
            // server" for a server they brought themselves; absent from
            // older callers.
            wcmd::relay_destroy_with(
                ctx,
                operator_id,
                delete_server,
                delete_own_server.unwrap_or(false),
            )
            .map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- publisher-alone wave ------------------------------------------
//
// Every one of these may reach the hosting company or the relay, so
// they run on the blocking pool: a plain command runs on the thread
// that drives the window, and the app would freeze for as long as the
// provider takes to answer.

/// Run `f` on the blocking pool with a clone of the wizard context.
async fn on_blocking_pool<T, F>(wstate: &WizardStateMgr, f: F) -> Result<T, String>
where
    T: Send + 'static,
    F: FnOnce(&wcmd::WizardCtx) -> Result<T, String> + Send + 'static,
{
    let ctx = wstate.0.clone();
    tauri::async_runtime::spawn_blocking(move || {
        // Counted while it runs: the activity must not end the process
        // under it (ui_life::work, DaalCoreBridge.workInFlight).
        let _work = ui_life::work();
        f(&ctx)
    })
    .await
    .map_err(|e| format!("join: {e}"))?
}

/// D1, read-only: what happened to a setup that did not finish.
#[tauri::command]
async fn wizard_setup_recovery(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::setup_recovery::SetupRecovery, String> {
    cmdlog::result(
        "wizard_setup_recovery",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::setup_recovery::setup_recovery(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// D1: delete the cloud side of an unfinished setup and keep the relay
/// row (and its token) so the setup can start again.
#[tauri::command]
async fn wizard_setup_remove_server(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<wcmd::DestroyReport, String> {
    cmdlog::result(
        "wizard_setup_remove_server",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::setup_recovery::setup_remove_server(ctx, operator_id)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// PA-1: give back one address a running relay has left reserved.
#[tauri::command]
async fn wizard_release_address(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    address: String,
) -> Result<wcmd::ReleaseAddressResult, String> {
    cmdlog::result(
        "wizard_release_address",
        on_blocking_pool(wstate.inner(), move |ctx| {
            wcmd::release_address(ctx, operator_id, &address).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Give back one old address an address move kept (design-2G S1).
/// `anyway` is the person's confirm on an address that may still be
/// needed; without it such an address is refused.
#[tauri::command]
async fn wizard_release_kept_address(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    address: String,
    anyway: bool,
) -> Result<wcmd::ReleaseAddressResult, String> {
    cmdlog::result(
        "wizard_release_kept_address",
        on_blocking_pool(wstate.inner(), move |ctx| {
            wcmd::release_kept_address(ctx, operator_id, &address, anyway)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Server visibility, read-only: every server on every hosting account
/// this phone holds a key for, placed against this phone's relays.
#[tauri::command]
async fn wizard_servers_overview(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::servers::ServersOverview, String> {
    cmdlog::result(
        "wizard_servers_overview",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::servers::servers_overview(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// D1, DESTRUCTIVE: delete exactly the free leftovers (keys, firewalls,
/// proven orphan floating IPs) the person picked on the Servers page.
/// `account-reclaim` re-checks every guard. Never a server.
#[tauri::command]
async fn wizard_account_cleanup(
    wstate: State<'_, WizardStateMgr>,
    account_key: String,
    items: Vec<daal_wizard::cli_bridge::ResourceRef>,
) -> Result<daal_wizard::setup_recovery::AccountCleanupReport, String> {
    cmdlog::result(
        "wizard_account_cleanup",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::setup_recovery::account_cleanup(ctx, &account_key, &items)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Server visibility, DESTRUCTIVE: delete one server a relay on this
/// phone does not use, if it is still the one the person saw.
#[tauri::command]
async fn wizard_server_delete(
    wstate: State<'_, WizardStateMgr>,
    account_key: String,
    key_id: String,
    server_id: String,
    expect_name: String,
    expect_created_unix: i64,
    expect_ipv4: String,
) -> Result<daal_wizard::servers::ServerDeleteReport, String> {
    cmdlog::result(
        "wizard_server_delete",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::servers::server_delete(
                ctx,
                &account_key,
                &key_id,
                &server_id,
                &expect_name,
                expect_created_unix,
                &expect_ipv4,
            )
            .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Server visibility: the Publisher page's "N servers not on this phone"
/// line. The accounts are read at most once a day unless `force`.
#[tauri::command]
async fn wizard_servers_reminder(
    wstate: State<'_, WizardStateMgr>,
    force: bool,
) -> Result<daal_wizard::servers::ServersReminder, String> {
    cmdlog::result(
        "wizard_servers_reminder",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::servers::servers_reminder(ctx, force).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Server visibility: the Servers page showed this set of servers; the
/// reminder hides until it changes.
#[tauri::command]
async fn wizard_servers_reminder_seen(
    wstate: State<'_, WizardStateMgr>,
    sig: String,
) -> Result<(), String> {
    cmdlog::result(
        "wizard_servers_reminder_seen",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::servers::servers_reminder_seen(ctx, &sig).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// "Rebuild <relay>" from the New relay wizard: drop the draft relay
/// when nothing at the hosting company is its. `true` when it is gone.
#[tauri::command]
async fn wizard_discard_empty_draft(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<bool, String> {
    cmdlog::result(
        "wizard_discard_empty_draft",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::servers::discard_empty_draft(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// D2: re-create every person not removed on the relay's (new) server
/// and rewrite their files. Progress on `wizard://renew-event`.
#[tauri::command]
async fn wizard_renew_everyone(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::renew::RenewReport, String> {
    cmdlog::result(
        "wizard_renew_everyone",
        on_blocking_pool(wstate.inner(), move |ctx| {
            let mut on_event = |ev: daal_wizard::renew::RenewEvent| {
                let _ = app.emit("wizard://renew-event", ev);
            };
            daal_wizard::renew::renew_everyone(ctx, operator_id, &mut on_event)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// "New files for everyone": after a removal, make each remaining
/// person's file again (one relay window) so the standby code wraps.
#[tauri::command]
async fn wizard_refile_people(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::refile::RefileReport, String> {
    cmdlog::result(
        "wizard_refile_people",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::refile::refile_people(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// The refile sheet's «Try again» under a removal the relay did not
/// confirm: revokes the removed people again, re-keys nobody.
#[tauri::command]
async fn wizard_refile_removals(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::refile::RefileReport, String> {
    cmdlog::result(
        "wizard_refile_removals",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::refile::refile_removals(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- field test, the publisher's half (daal_wizard::report_inbox,
// daal_wizard::fieldtest_testers; specs/field-test-v1.md §7, §10.3) ----

#[tauri::command]
async fn wizard_report_inbox_status(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::report_inbox::InboxStatus, String> {
    cmdlog::result(
        "wizard_report_inbox_status",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::status(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_script(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::report_inbox::InboxScript, String> {
    cmdlog::result(
        "wizard_report_inbox_script",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::script(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_connect(
    wstate: State<'_, WizardStateMgr>,
    url: String,
) -> Result<daal_wizard::report_inbox::InboxStatus, String> {
    cmdlog::result(
        "wizard_report_inbox_connect",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::connect(ctx, &url).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_disconnect(
    wstate: State<'_, WizardStateMgr>,
) -> Result<(), String> {
    cmdlog::result(
        "wizard_report_inbox_disconnect",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::disconnect(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_fetch(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::report_inbox::FetchResult, String> {
    cmdlog::result(
        "wizard_report_inbox_fetch",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::fetch(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_list(
    wstate: State<'_, WizardStateMgr>,
) -> Result<Vec<daal_wizard::report_inbox::InboxItem>, String> {
    cmdlog::result(
        "wizard_report_inbox_list",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::list(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_get(
    wstate: State<'_, WizardStateMgr>,
    id: String,
) -> Result<String, String> {
    cmdlog::result(
        "wizard_report_inbox_get",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::get(ctx, &id).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_inbox_delete(
    wstate: State<'_, WizardStateMgr>,
    id: String,
) -> Result<(), String> {
    cmdlog::result(
        "wizard_report_inbox_delete",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_inbox::delete(ctx, &id).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_report_open_text(
    wstate: State<'_, WizardStateMgr>,
    text: String,
) -> Result<String, String> {
    cmdlog::result(
        "wizard_report_open_text",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_key::open_report_text(ctx, &text).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_fieldtest_testers(
    wstate: State<'_, WizardStateMgr>,
) -> Result<Vec<daal_wizard::fieldtest_testers::Tester>, String> {
    cmdlog::result(
        "wizard_fieldtest_testers",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::fieldtest_testers::list(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn wizard_fieldtest_tester_set(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient: String,
    on: bool,
) -> Result<daal_wizard::fieldtest_testers::TesterSet, String> {
    cmdlog::result(
        "wizard_fieldtest_tester_set",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::fieldtest_testers::set(ctx, operator_id, &recipient, on).map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- network test, the publisher's half (daal_wizard::report_key) ----

/// Is this relay the Test relay (its pack carries the report address)?
#[tauri::command]
async fn wizard_test_relay_status(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::report_key::TestRelayStatus, String> {
    cmdlog::result(
        "wizard_test_relay_status",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_key::status(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// "Use as test relay" (`on`) / "Stop using as test relay": the report
/// key made on this phone by the publisher library, the pack signed
/// again with (or without) its address. `confirm_in_use`: the person
/// confirmed, with the count in front of them, that people connect with
/// this relay (refused with E_TEST_RELAY_IN_USE otherwise).
#[tauri::command]
async fn wizard_test_relay_set(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    on: bool,
    confirm_in_use: Option<bool>,
) -> Result<daal_wizard::report_key::TestRelaySet, String> {
    let confirm_in_use = confirm_in_use.unwrap_or(false);
    cmdlog::result(
        "wizard_test_relay_set",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::report_key::set_test_relay(ctx, operator_id, on, confirm_in_use)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Open one received network-test report (`net-xxxxxxxx.dat`) with a
/// report key on this phone. The validated report JSON, untrusted.
#[tauri::command]
async fn wizard_report_open(
    wstate: State<'_, WizardStateMgr>,
    path: String,
) -> Result<String, String> {
    cmdlog::result(
        "wizard_report_open",
        on_blocking_pool(wstate.inner(), move |ctx| {
            let p = std::path::PathBuf::from(&path);
            let r = daal_wizard::report_key::open_report(ctx, &p).map_err(|e| e.to_string());
            // The copy `stage_picked_file` made of the picked file; a
            // desktop path is the person's own file and is left alone.
            if p.starts_with(ctx.staging_dir.join("picked")) {
                let _ = std::fs::remove_file(&p);
            }
            r
        })
        .await,
    )
}

/// NAME-HELLO: turn the relay's site name in the hello on or off, and
/// sign the relay's pack again so people get it with their next update.
/// The switch goes back when the signature fails. On the blocking pool:
/// it asks the relay and signs, like `wizard_test_relay_set`.
#[tauri::command]
async fn wizard_set_hello_name(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    on: bool,
) -> Result<daal_wizard::hello_name::HelloNameSet, String> {
    cmdlog::result(
        "wizard_set_hello_name",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::hello_name::set_hello_name(ctx, operator_id, on).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// D3: is the relay working? Cached for ten minutes unless `force`.
/// `probe_standby` comes only from the "Check now" press (F19); an older
/// screen that does not send it never contacts the standby.
#[tauri::command]
async fn wizard_relay_health(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    force: bool,
    probe_standby: Option<bool>,
) -> Result<daal_wizard::relay_health::RelayHealth, String> {
    let probe_standby = probe_standby.unwrap_or(false);
    cmdlog::result(
        "wizard_relay_health",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::relay_health::relay_health_with(ctx, operator_id, force, probe_standby)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- After a restore (PB-1, PB-2) ----------------------------------

/// PB-1: people restored from a backup whom the relay did not know when
/// it was first checked, to be asked about by name. Checks the relay
/// first if it has not been checked since the restore; a check that
/// fails is `checked: false` with `check_error`, and nothing is assumed.
#[tauri::command]
async fn wizard_restore_unsettled(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::restore_settle::RestoreUnsettled, String> {
    cmdlog::result(
        "wizard_restore_unsettled",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::restore_settle::restore_unsettled(ctx, operator_id)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// PB-1: the answer for one of them. `keep` = still should have access
/// (renew may now create them with a new file); otherwise they were
/// removed (marked removed here, never created).
#[tauri::command]
async fn wizard_restore_answer(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_id: i64,
    keep: bool,
) -> Result<(), String> {
    cmdlog::result(
        "wizard_restore_answer",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::restore_settle::restore_answer(ctx, operator_id, recipient_id, keep)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// PB-2: the relay-only names reach the UI inside `wizard_relay_health`
/// (`RelayHealth.relay_only`, one users read shared with the count), so
/// `daal_wizard::restore_settle::relay_only_users` is not a command; the
/// Rust tests drive it directly.
///
/// PB-2, DESTRUCTIVE: remove one relay-only person by relay name. The UI
/// confirms first, naming them. Refuses a name in this phone's list.
#[tauri::command]
async fn wizard_relay_only_revoke(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    relay_user: String,
) -> Result<(), String> {
    cmdlog::result(
        "wizard_relay_only_revoke",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::restore_settle::relay_only_revoke(ctx, operator_id, &relay_user)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// PB-20: keep the window out of screenshots, screen recording and the
/// recent-apps thumbnail while `on` (Android FLAG_SECURE, through the
/// daal-platform plugin). Desktop: succeeds and does nothing.
/// Each call runs on its own blocking task, so two calls in flight could
/// reach the plugin in either order: the page never has two in flight
/// (useSecureScreen.ts sends the next only after this one returns).
#[tauri::command]
async fn platform_secure_screen(app: tauri::AppHandle, on: bool) -> Result<(), String> {
    cmdlog::result("platform_secure_screen", async move {
        tauri::async_runtime::spawn_blocking(move || {
            use tauri_plugin_daal_platform::PlatformExt;
            app.platform().secure_screen(on).map_err(|e| e.to_string())
        })
        .await
        .map_err(|e| format!("platform_secure_screen: {e}"))?
    }.await)
}

/// F17-D: open the phone's VPN settings, where Daal can be made the
/// Always-on VPN. True once a settings screen was opened; false on
/// desktop.
#[tauri::command]
async fn platform_open_vpn_settings(app: tauri::AppHandle) -> Result<bool, String> {
    cmdlog::result("platform_open_vpn_settings", async move {
        tauri::async_runtime::spawn_blocking(move || {
            use tauri_plugin_daal_platform::PlatformExt;
            app.platform().open_vpn_settings().map_err(|e| e.to_string())
        })
        .await
        .map_err(|e| format!("platform_open_vpn_settings: {e}"))?
    }.await)
}

/// F17-D (owner, 2026-12-11): ask Android to leave Daal out of battery
/// optimisation, so the watchdog job may restart the tunnel after a
/// kill. True once a screen was opened; false on desktop.
#[tauri::command]
async fn platform_open_battery_settings(app: tauri::AppHandle) -> Result<bool, String> {
    cmdlog::result("platform_open_battery_settings", async move {
        tauri::async_runtime::spawn_blocking(move || {
            use tauri_plugin_daal_platform::PlatformExt;
            app.platform().open_battery_settings().map_err(|e| e.to_string())
        })
        .await
        .map_err(|e| format!("platform_open_battery_settings: {e}"))?
    }.await)
}

/// Paste: the clipboard's text, read by the phone itself (the Android
/// web view refuses the page's `navigator.clipboard.readText()`). `None`
/// on desktop, where the page reads its own clipboard; `Some("")` when
/// there is nothing. The text may be a key: it is returned and never
/// logged (a failure logs the plugin's error, which carries no text).
#[tauri::command]
async fn platform_clipboard_read(app: tauri::AppHandle) -> Result<Option<String>, String> {
    cmdlog::result("platform_clipboard_read", async move {
        tauri::async_runtime::spawn_blocking(move || {
            use tauri_plugin_daal_platform::PlatformExt;
            app.platform().clipboard_read().map_err(|e| e.to_string())
        })
        .await
        .map_err(|e| format!("platform_clipboard_read: {e}"))?
    }.await)
}

/// Copy: `text` onto the clipboard by the phone itself (marked
/// sensitive on Android). `false` on desktop, where the page writes its
/// own clipboard. Never logged.
#[tauri::command]
async fn platform_clipboard_write(app: tauri::AppHandle, text: String) -> Result<bool, String> {
    cmdlog::result("platform_clipboard_write", async move {
        let text = zeroize::Zeroizing::new(text);
        tauri::async_runtime::spawn_blocking(move || {
            use tauri_plugin_daal_platform::PlatformExt;
            app.platform().clipboard_write(&text).map_err(|e| e.to_string())
        })
        .await
        .map_err(|e| format!("platform_clipboard_write: {e}"))?
    }.await)
}

// ---- FRP-4b live operations ----------------------------------------

/// `wizard_provision_run`: runs `daal-deploy provision` on a
/// background thread so the UI stays responsive. Progress events
/// stream back via `app.emit("wizard://provision-event", …)`.
#[tauri::command]
async fn wizard_provision_run(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    existing_server_id: Option<String>,
    take_over_from: Option<i64>,
) -> Result<(), String> {
    cmdlog::result("wizard_provision_run", async move {
    // Extract Arc fields so we can move them into spawn_blocking
    // (State<> borrows the managed value and can't cross await).
    let db = wstate.0.db.clone();
    let keystore = wstate.0.keystore.clone();
    let staging_dir = wstate.0.staging_dir.clone();
    let journal_dir = wstate.0.journal_dir.clone();
    let cli = wstate.0.cli.clone();
    let clock = wstate.0.clock.clone();
    let custody = wstate.0.custody.clone();
    let app_clone = app.clone();
    let esid = existing_server_id.unwrap_or_default();
    // The helper IP is no longer a parameter — provision_run reads it
    // from operators.helper_ip and fails fast with E_HELPER_IP_MISSING
    // if it was never detected.
    eprintln!("[provision] start op={} esid={:?}", operator_id, esid);
    let result = tauri::async_runtime::spawn_blocking(move || {
        let _work = ui_life::work();
        eprintln!("[provision] spawn_blocking entered");
        let ctx = wcmd::WizardCtx { db, keystore, staging_dir, journal_dir, cli, clock, custody };
        let mut event_count = 0u32;
        let mut on_progress = |mut ev: ProgressEvent| {
            event_count += 1;
            // One number per event, the same on both channels below:
            // the page hears each event twice (the Tauri event and the
            // injected CustomEvent) and keeps the first of each `seq`.
            ev.extra.insert("seq".into(), serde_json::Value::from(event_count));
            eprintln!("[provision] event #{} step={} msg={}", event_count, ev.step, ev.message);
            // Primary: emit via Tauri event system
            match app_clone.emit("wizard-provision-event", &ev) {
                Ok(()) => eprintln!("[provision] emit ok"),
                Err(e) => eprintln!("[provision] emit FAILED: {e}"),
            }
            // Fallback: inject JS directly into WebView
            if let Some(w) = app_clone.get_webview_window("main") {
                match serde_json::to_string(&ev) {
                    Ok(payload) => {
                        let js = format!(
                            "(() => {{ \
                               const ev = {payload}; \
                               window.__daal_provision_events = window.__daal_provision_events || []; \
                               window.__daal_provision_events.push(ev); \
                               window.dispatchEvent(new CustomEvent('daal-provision-event', {{ detail: ev }})); \
                             }})()"
                        );
                        match w.eval(&js) {
                            Ok(()) => eprintln!("[provision] eval injected"),
                            Err(e) => eprintln!("[provision] eval FAILED: {e}"),
                        }
                    }
                    Err(e) => eprintln!("[provision] eval payload encode FAILED: {e}"),
                }
            }
        };
        let r = wcmd::provision_run_with(&ctx, operator_id, &esid, take_over_from, &mut on_progress);
        eprintln!("[provision] provision_run returned ok={}", r.is_ok());
        r.map_err(|e| {
            let msg = e.to_string();
            eprintln!("[provision] error: {msg}");
            msg
        })
    })
    .await
    .map_err(|e| format!("join: {e}"))?;
    eprintln!("[provision] done ok={}", result.is_ok());
    result
    }.await)
}

/// `wizard_sign_relaypack`: runs `daal-deploy bind-and-sign` on a
/// background thread. Progress events stream via
/// `app.emit("wizard://sign-event", …)`.
#[tauri::command]
async fn wizard_sign_relaypack(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    phase: String,
    output_dir: String,
    publisher_name: String,
) -> Result<WizardBindResult, String> {
    cmdlog::result("wizard_sign_relaypack", async move {
    let db = wstate.0.db.clone();
    let keystore = wstate.0.keystore.clone();
    let staging_dir = wstate.0.staging_dir.clone();
    let journal_dir = wstate.0.journal_dir.clone();
    let cli = wstate.0.cli.clone();
    let clock = wstate.0.clock.clone();
    let custody = wstate.0.custody.clone();
    let app_clone = app.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let _work = ui_life::work();
        let ctx = wcmd::WizardCtx {
            db,
            keystore,
            staging_dir,
            journal_dir,
            cli,
            clock,
            custody,
        };
        let mut on_progress = move |ev: ProgressEvent| {
            let _ = app_clone.emit("wizard://sign-event", ev);
        };
        let path = if output_dir.trim().is_empty() {
            ctx.staging_dir.clone()
        } else {
            std::path::PathBuf::from(output_dir)
        };
        wcmd::sign_relaypack(
            &ctx,
            operator_id,
            &phase,
            &path,
            &publisher_name,
            &mut on_progress,
        )
        .map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| format!("join: {e}"))?
    }.await)
}

/// `wizard_qr_render`: streams animated-QR fountain frames to the
/// frontend via `app.emit("wizard://qr-frame", FountainFrame)`.
/// The frontend's QR canvas puts `frame_b64` (base64url) straight into
/// a QR symbol — the receiver is fed that same string verbatim — and
/// paces the animation itself.
///
/// `artifact` is `"shared"` (the connectable everyone pack) or `"raw"`
/// (the credential-free build artifact). It is required rather than
/// defaulted: see `wcmd::qr_render`.
///
/// `max_frames` 0 is supported by the CLI for direct operator use,
/// but the Tauri frontend deliberately requests finite batches so
/// screen navigation cannot leave an unbounded QR subprocess alive.
#[tauri::command]
async fn wizard_qr_render(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    artifact: String,
    block_size: u32,
    max_frames: u32,
    seed: i64,
) -> Result<(), String> {
    cmdlog::result("wizard_qr_render", async move {
    let db = wstate.0.db.clone();
    let keystore = wstate.0.keystore.clone();
    let staging_dir = wstate.0.staging_dir.clone();
    let journal_dir = wstate.0.journal_dir.clone();
    let cli = wstate.0.cli.clone();
    let clock = wstate.0.clock.clone();
    let custody = wstate.0.custody.clone();
    let app_clone = app.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let ctx = wcmd::WizardCtx {
            db,
            keystore,
            staging_dir,
            journal_dir,
            cli,
            clock,
            custody,
        };
        let mut on_frame = move |frame: FountainFrame| -> bool {
            let _ = app_clone.emit("wizard://qr-frame", frame);
            true
        };
        wcmd::qr_render(
            &ctx,
            operator_id,
            &artifact,
            block_size,
            max_frames,
            seed,
            &mut on_frame,
        )
        .map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| format!("join: {e}"))?
    }.await)
}

/// `wizard_copy_pasteable`: the SENDING half of the base64-paste lane.
///
/// Returns the signed artifact as base64 text the operator can paste
/// into a chat message. `artifact` takes the same values as
/// `wizard_qr_render` ("shared" for the connectable everyone pack,
/// "raw" for the credential-free build artifact) and is likewise
/// required, so the two offline send paths cannot disagree about which
/// bytes they hand out.
///
/// Without this the paste lane shipped one-directional: the recipient
/// could import a pasted bundle, but no Daal app could produce one.
#[tauri::command]
fn wizard_copy_pasteable(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    artifact: String,
) -> Result<String, String> {
    cmdlog::logged("wizard_copy_pasteable", || {
    let ctx = wcmd::WizardCtx {
        db: wstate.0.db.clone(),
        keystore: wstate.0.keystore.clone(),
        staging_dir: wstate.0.staging_dir.clone(),
        journal_dir: wstate.0.journal_dir.clone(),
        cli: wstate.0.cli.clone(),
        clock: wstate.0.clock.clone(),
        custody: wstate.0.custody.clone(),
    };
    wcmd::copy_pasteable(&ctx, operator_id, &artifact).map_err(|e| e.to_string())
    })
}

// ---- FRP-8 CDN-front command shims --------------------------------

#[tauri::command]
fn wizard_store_cloudflare_token(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    token: String,
) -> Result<(), String> {
    cmdlog::logged("wizard_store_cloudflare_token", || {
    // Delegated to daal-wizard so the write goes through `custody_put`
    // and the failure carries the same stable `E_CUSTODY_*` prefix as
    // every other secret-touching command. (The old code also opened
    // the cloud token to "verify the PIN"; with no PIN there is nothing
    // to verify, and reading a secret only to discard it was never a
    // check of anything.)
    wcmd::store_cloudflare_token(&wstate.0, operator_id, &token).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_provision_cdn_front(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    hostname: String,
    origin_ip: String,
    origin_ipv6: String,
    origin_path: String,
    public_path: String,
) -> Result<i64, String> {
    cmdlog::logged("wizard_provision_cdn_front", || {
    let input = wcmd::ProvisionCdnFrontInput {
        operator_id,
        hostname,
        origin_ip,
        origin_ipv6,
        origin_path,
        public_path,
    };
    wcmd::provision_cdn_front(&wstate.0, &input).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_list_cdn_fronts(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<CdnFrontRow>, String> {
    cmdlog::logged("wizard_list_cdn_fronts", || {
    wcmd::list_cdn_fronts(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_verify_cdn_posture(
    wstate: State<'_, WizardStateMgr>,
    front_id: i64,
) -> Result<(), String> {
    cmdlog::logged("wizard_verify_cdn_posture", || {
    wcmd::verify_cdn_posture(&wstate.0, front_id).map_err(|e| e.to_string())
    })
}

// ---- Optional add-ons (docs/optional-addons-plan.md, X2) ----------
//
// Every command the three add-ons (standby address, way in through
// Cloudflare, Google update channel) will need, registered once. Each
// takes one `input` object and returns one value whose types belong to
// the add-on's own module in daal-wizard (`addon_standby`, `addon_cdn`,
// `addon_google`): a lane changes those types and fills in that module,
// never this file. Until a lane lands its module answers
// `E_NOT_BUILT: …`. Steps stream on `wizard://addon-progress`.

/// Run an add-on operation on the blocking pool (each may reach a
/// provider or the relay), streaming its steps to the page.
async fn addon_on_pool<T, F>(app: AppHandle, wstate: &WizardStateMgr, f: F) -> Result<T, String>
where
    T: Send + 'static,
    F: FnOnce(
            &wcmd::WizardCtx,
            &mut dyn FnMut(daal_wizard::addons::AddonProgress),
        ) -> wcmd::Result<T>
        + Send
        + 'static,
{
    let ctx = wstate.0.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let _work = ui_life::work();
        let mut emit = |ev: daal_wizard::addons::AddonProgress| {
            let _ = app.emit(daal_wizard::addons::PROGRESS_EVENT, &ev);
        };
        f(&ctx, &mut emit).map_err(|e| e.to_string())
    })
    .await
    .map_err(|e| format!("join: {e}"))?
}

/// A relay's add-ons, for the Add-ons section. Read-only, no network.
#[tauri::command]
fn wizard_addons_list(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<daal_wizard::addons::AddonRow>, String> {
    cmdlog::logged("wizard_addons_list", || {
        daal_wizard::addons::list(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// Take one add-on down (its kind decides the order).
#[tauri::command]
async fn wizard_addon_remove(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    addon_id: i64,
) -> Result<daal_wizard::addons::AddonRemoveReport, String> {
    cmdlog::result(
        "wizard_addon_remove",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addons::remove(ctx, addon_id, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_standby_price(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_standby::StandbyPriceInput,
) -> Result<daal_wizard::addon_standby::StandbyPrice, String> {
    cmdlog::result(
        "wizard_addon_standby_price",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_standby::price(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_standby_add(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_standby::StandbyAddInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_standby_add",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_standby::add(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_standby_promote(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_standby::StandbyPromoteInput,
) -> Result<daal_wizard::addon_standby::StandbyPromoteResult, String> {
    cmdlog::result(
        "wizard_addon_standby_promote",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_standby::promote(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_standby_key(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_standby::StandbyKeyInput,
) -> Result<daal_wizard::addon_standby::StandbyKey, String> {
    cmdlog::result(
        "wizard_addon_standby_key",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_standby::key(ctx, input, p)).await,
    )
}

/// The pasted Cloudflare token crosses here once, as the hosting token
/// does; it is wiped by the add-on module after it is stored.
#[tauri::command]
async fn wizard_addon_cdn_set_token(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_cdn::CdnTokenInput,
) -> Result<daal_wizard::addon_cdn::CdnTokenCheck, String> {
    cmdlog::result(
        "wizard_addon_cdn_set_token",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_cdn::set_token(ctx, input, p)).await,
    )
}

/// The Accounts page: the same Cloudflare check, no relay. The token
/// crosses here once, inbound, and is kept for every relay.
#[tauri::command]
async fn wizard_addon_cdn_connect(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_cdn::CdnConnectInput,
) -> Result<daal_wizard::addon_cdn::CdnTokenCheck, String> {
    cmdlog::result(
        "wizard_addon_cdn_connect",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_cdn::connect(ctx, input, p)).await,
    )
}

/// Whether a Cloudflare account key is kept, and its zone. Local.
#[tauri::command]
fn wizard_addon_cdn_account(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_cdn::CdnAccount, String> {
    cmdlog::logged("wizard_addon_cdn_account", || {
        daal_wizard::addon_cdn::account(&wstate.0).map_err(|e| e.to_string())
    })
}

/// Forget the Cloudflare account key (relays keep their own copies).
#[tauri::command]
fn wizard_addon_cdn_disconnect(wstate: State<'_, WizardStateMgr>) -> Result<(), String> {
    cmdlog::logged("wizard_addon_cdn_disconnect", || {
        daal_wizard::addon_cdn::disconnect(&wstate.0).map_err(|e| e.to_string())
    })
}

#[tauri::command]
async fn wizard_addon_cdn_build(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_cdn::CdnBuildInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_cdn_build",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_cdn::build(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_cdn_posture(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_cdn::CdnPostureInput,
) -> Result<daal_wizard::addon_cdn::CdnPosture, String> {
    cmdlog::result(
        "wizard_addon_cdn_posture",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_cdn::posture(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_cdn_set_plain_fallback(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_cdn::CdnPlainFallbackInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_cdn_set_plain_fallback",
        addon_on_pool(app, wstate.inner(), move |ctx, p| {
            daal_wizard::addon_cdn::set_plain_fallback(ctx, input, p)
        })
        .await,
    )
}

/// Accounts → Google: whether the account is connected, and whether this
/// build may offer "Sign in with Google" (OAuth clients configured at
/// build time; hidden otherwise). Local, no secret.
#[tauri::command]
fn wizard_google_account(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_google::GoogleAccount, String> {
    use tauri_plugin_daal_platform::PlatformExt;
    cmdlog::logged("wizard_google_account", || {
        let mut a = daal_wizard::addon_google::account(&wstate.0).map_err(|e| e.to_string())?;
        a.sign_in = app.platform().google_sign_in_configured()
            || daal_wizard::addon_google::desktop_sign_in_configured();
        Ok(a)
    })
}

/// The account's script to copy, with its write key in it. The text
/// crosses to the page once, for the clipboard.
#[tauri::command]
async fn wizard_google_account_script(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_google::GoogleScript, String> {
    cmdlog::result(
        "wizard_google_account_script",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_google::account_script(ctx, p)).await,
    )
}

/// The web-app address pasted back: checked through the Google front
/// (test slot) before the account counts as connected.
#[tauri::command]
async fn wizard_google_account_attach(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_google::GoogleAccountAttachInput,
) -> Result<daal_wizard::addon_google::GoogleAccount, String> {
    cmdlog::result(
        "wizard_google_account_attach",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_google::account_attach(ctx, input, p)).await,
    )
}

/// Path A, account level. On Android the one-shot token comes from the
/// platform plugin here, in Rust, so it never passes through the page;
/// on desktop the plugin answers `None` and the add-on module signs in
/// through the system browser itself. The page offers it only when
/// `wizard_google_account` says `sign_in`.
#[tauri::command]
async fn wizard_google_account_sign_in(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_google::GoogleAccount, String> {
    let platform_app = app.clone();
    cmdlog::result(
        "wizard_google_account_sign_in",
        addon_on_pool(app, wstate.inner(), move |ctx, p| {
            use tauri_plugin_daal_platform::PlatformExt;
            let token = platform_app
                .platform()
                .google_authorize(&daal_wizard::addon_google::SCOPES)
                .map_err(|e| wcmd::WizardError::Coded(e.to_string().trim_start_matches("daal-platform: ").to_string()))?
                .map(zeroize::Zeroizing::new);
            daal_wizard::addon_google::account_sign_in(ctx, token, p)
        })
        .await,
    )
}

/// Forget the Google account (relays that use it keep their own copies).
#[tauri::command]
fn wizard_google_account_disconnect(wstate: State<'_, WizardStateMgr>) -> Result<(), String> {
    cmdlog::logged("wizard_google_account_disconnect", || {
        daal_wizard::addon_google::account_disconnect(&wstate.0).map_err(|e| e.to_string())
    })
}

/// A relay's switch, on: a slot in the account's script, the mirror,
/// the first update read back.
#[tauri::command]
async fn wizard_addon_google_on(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_google::GoogleOnInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_google_on",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_google::turn_on(ctx, input, p)).await,
    )
}

#[tauri::command]
async fn wizard_addon_google_check(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_google::GoogleCheckInput,
) -> Result<daal_wizard::addon_google::GoogleCheck, String> {
    cmdlog::result(
        "wizard_addon_google_check",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_google::check(ctx, input, p)).await,
    )
}

// ---- update notes: the GitHub account and the two relay switches ----

/// Accounts → GitHub: whether a key is kept, and whose. Local, no secret.
#[tauri::command]
fn wizard_github_account(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_notes::GithubAccount, String> {
    cmdlog::logged("wizard_github_account", || {
        daal_wizard::addon_notes::github_account(&wstate.0).map_err(|e| e.to_string())
    })
}

/// The pasted GitHub key crosses here once, inbound; it reaches the
/// helper on stdin only and is kept when GitHub says it can do the job.
#[tauri::command]
async fn wizard_github_connect(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_notes::GithubConnectInput,
) -> Result<daal_wizard::addon_notes::GithubCheck, String> {
    cmdlog::result(
        "wizard_github_connect",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_notes::github_connect(ctx, input, p)).await,
    )
}

/// Forget the GitHub account key (relays keep their own copies).
#[tauri::command]
fn wizard_github_disconnect(wstate: State<'_, WizardStateMgr>) -> Result<(), String> {
    cmdlog::logged("wizard_github_disconnect", || {
        daal_wizard::addon_notes::github_disconnect(&wstate.0).map_err(|e| e.to_string())
    })
}

/// A relay's «Updates through GitHub», on.
#[tauri::command]
async fn wizard_addon_gittag_on(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_notes::NotesOnInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_gittag_on",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_notes::gittag_on(ctx, input, p)).await,
    )
}

/// A relay's «Updates through DNS», on.
#[tauri::command]
async fn wizard_addon_dnsnote_on(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    input: daal_wizard::addon_notes::NotesOnInput,
) -> Result<daal_wizard::addons::AddonRow, String> {
    cmdlog::result(
        "wizard_addon_dnsnote_on",
        addon_on_pool(app, wstate.inner(), move |ctx, p| daal_wizard::addon_notes::dnsnote_on(ctx, input, p)).await,
    )
}

/// On app open: write every note switch whose last write is from an
/// earlier week (or failed a while ago). Never an error the page shows.
#[tauri::command]
async fn wizard_notes_tick(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::addon_notes::NotesTickReport, String> {
    cmdlog::result(
        "wizard_notes_tick",
        addon_on_pool(app, wstate.inner(), move |ctx, _p| daal_wizard::addon_notes::tick(ctx)).await,
    )
}

// ---- FRP-7 rotation command shims ---------------------------------

#[derive(serde::Deserialize)]
pub struct RotateRecommendArgs {
    /// Either "explanation" or "context".
    pub mode: String,
    /// Required when mode == "explanation". A JSON-encoded
    /// selection.Explanation.
    pub explanation_json: Option<String>,
    /// Required when mode == "context".
    #[serde(default)]
    pub failure_classifications: Vec<String>,
    #[serde(default)]
    pub network_signals: Vec<String>,
    #[serde(default)]
    pub exposure_mode: String,
    #[serde(default)]
    pub credential_leak_suspected: bool,
}

/// `wizard_rotate_recommend`: ask the Go rotation recommender for
/// a level + confidence + reason. Synchronous — the recommender is
/// fast (the Go function is pure; the CLI cost is process start).
#[tauri::command]
fn wizard_rotate_recommend(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    args: RotateRecommendArgs,
) -> Result<WizardRotationRecommendation, String> {
    cmdlog::logged("wizard_rotate_recommend", || {
    let input = if args.mode == "explanation" {
        let json = args
            .explanation_json
            .ok_or_else(|| "explanation_json required for mode=explanation".to_string())?;
        RotateRecommendInput::Explanation(json)
    } else {
        RotateRecommendInput::Context(WizardRotateContext {
            failure_classifications: args.failure_classifications,
            network_signals: args.network_signals,
            exposure_mode: if args.exposure_mode.is_empty() {
                "direct_vps".into()
            } else {
                args.exposure_mode
            },
            credential_leak_suspected: args.credential_leak_suspected,
        })
    };
    wcmd::rotate_recommend(&wstate.0, operator_id, input).map_err(|e| e.to_string())
    })
}

/// `wizard_rotate_execute`: run the chosen rotation. Streams
/// progress events on `wizard://rotate-event` and returns the
/// success summary on completion.
#[tauri::command]
async fn wizard_rotate_execute(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    level: String,
    reason: String,
    helper_ip: Option<String>,
    new_floating_ip_id: Option<String>,
    regen_credentials: Option<bool>,
    new_sni: Option<String>,
    new_ws_path: Option<String>,
    new_toolbox_profile: Option<String>,
    // L4/L5 (Wave 3 Step 10). These are Options that the wizard
    // REFUSES to default: an L4 without a new region rebuilt into the
    // region it was already in, and an L5 without a new provider onto
    // the provider it was already on, which is how both rungs became
    // byte-identical to L1. Passing them through the shim rather than
    // defaulting them here keeps that refusal at the one layer that
    // can explain it to the operator.
    new_region: Option<String>,
    new_provider: Option<String>,
    // L5's other two halves. The credential is the load-bearing one:
    // an operator row stores a single cloud token and it belongs to
    // the provider being LEFT, so without this the rebuild leg
    // authenticates against the wrong account and the rung deletes a
    // relay it cannot replace. Refused in `rotate_execute` before the
    // provider is touched, not defaulted here — same rule as the two
    // fields above.
    new_provider_token: Option<String>,
    new_server_type: Option<String>,
    cdn_front_id: Option<i64>,
    cdn_account_id: Option<String>,
    cdn_new_public_path: Option<String>,
    cdn_new_hostname: Option<String>,
    cdn_new_origin_ipv4: Option<String>,
    cdn_new_origin_ipv6: Option<String>,
    freshness_signed_sbp_url: Option<String>,
) -> Result<RotateExecuteOutput, String> {
    // On the blocking pool (review H-3): a move reaches the provider and
    // the relay, then sends the update, which ends with a look at the
    // download address.
    cmdlog::result(
        "wizard_rotate_execute",
        on_blocking_pool(wstate.inner(), move |ctx| {
    let app_clone = app.clone();
    let mut on_progress = move |ev: ProgressEvent| {
        let _ = app_clone.emit("wizard://rotate-event", ev);
    };
    let input = RotateExecuteInput {
        level,
        reason,
        helper_ip,
        new_floating_ip_id,
        regen_credentials: regen_credentials.unwrap_or(false),
        new_sni,
        new_ws_path,
        new_toolbox_profile,
        new_region,
        new_provider,
        new_provider_token,
        new_server_type,
        cdn_front_id,
        cdn_account_id,
        cdn_new_public_path,
        cdn_new_hostname,
        cdn_new_origin_ipv4,
        cdn_new_origin_ipv6,
        freshness_signed_sbp_url,
    };
    wcmd::rotate_execute(ctx, operator_id, input, &mut on_progress)
        .map_err(|e| e.to_string())
        })
        .await,
    )
}

/// `wizard_rotate_revert`: flip the most-recent inactive history
/// row back to active. Returns the restored row.
#[tauri::command]
async fn wizard_rotate_revert(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<SignedSbpRow, String> {
    // On the blocking pool (review S-1): it changes the signed pack, so
    // it waits while a move or a send holds the relay, and the window
    // must not freeze for that long.
    cmdlog::result(
        "wizard_rotate_revert",
        on_blocking_pool(wstate.inner(), move |ctx| {
            wcmd::rotate_revert(ctx, operator_id).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// `wizard_rotate_history`: list the rotation history rows for a
/// given operator (most-recent first). The wizard's "rotation log"
/// view binds to this.
#[tauri::command]
fn wizard_rotate_history(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<SignedSbpRow>, String> {
    cmdlog::logged("wizard_rotate_history", || {
    wcmd::list_rotation_history(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

// ---- Wave 3 Step 8: freshness command shims -------------------------
//
// Five verbs, deliberately separate. There is no combined "set up
// freshness" call: configuring an endpoint, naming where the pack will
// live, and actually publishing are three things an operator does at
// different times and can fail independently, and merging them would
// force the UI to report one outcome for three different failures.

/// `wizard_freshness_status`: everything the freshness panel renders —
/// configured endpoints with their real last-publish outcome, the
/// DISTINCT-provider count, and the mirror set that is inside the pack
/// recipients are currently holding.
#[tauri::command]
fn wizard_freshness_status(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<FreshnessStatus, String> {
    cmdlog::logged("wizard_freshness_status", || {
    daal_wizard::freshness::status(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// `wizard_freshness_add_endpoint`: store one provider's routing, and
/// move its write-credential into device custody.
///
/// The credential crosses this boundary exactly once, on the way in.
/// It is never returned by any command, and `FreshnessStatus` has no
/// field that could carry it back.
#[tauri::command]
fn wizard_freshness_add_endpoint(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    endpoint: FreshnessEndpointInput,
) -> Result<i64, String> {
    cmdlog::logged("wizard_freshness_add_endpoint", || {
    daal_wizard::freshness::add_endpoint(&wstate.0, operator_id, endpoint)
        .map_err(|e| e.to_string())
    })
}

/// `wizard_freshness_delete_endpoint`: forget one provider, including
/// its credential.
#[tauri::command]
fn wizard_freshness_delete_endpoint(
    wstate: State<'_, WizardStateMgr>,
    endpoint_id: i64,
) -> Result<(), String> {
    cmdlog::logged("wizard_freshness_delete_endpoint", || {
    daal_wizard::freshness::delete_endpoint(&wstate.0, endpoint_id).map_err(|e| e.to_string())
    })
}

/// `wizard_freshness_set_pack_url`: where the signed .sbp itself will
/// be downloadable. The freshness document points at it, so nothing
/// can be published until it is set.
#[tauri::command]
fn wizard_freshness_set_pack_url(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    url: String,
) -> Result<(), String> {
    cmdlog::logged("wizard_freshness_set_pack_url", || {
    daal_wizard::freshness::set_pack_url(&wstate.0, operator_id, &url).map_err(|e| e.to_string())
    })
}

/// `wizard_freshness_publish`: sign and upload the document now.
///
/// Returns a report rather than throwing, because "R2 accepted it and
/// GitHub refused" is the interesting case and it is neither a success
/// nor an exception. The UI renders one row per provider from
/// `results` and compares `succeeded` with `min_mirrors`; it must not
/// infer success from the absence of an error.
#[tauri::command]
async fn wizard_freshness_publish(
    app: AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<PublishReport, String> {
    // On the blocking pool (review H-3): the send uploads, writes the
    // notes, then looks at the download address (up to 10 s more), and a
    // plain command freezes the window for all of it.
    cmdlog::result(
        "wizard_freshness_publish",
        on_blocking_pool(wstate.inner(), move |ctx| {
    let app_clone = app.clone();
    let mut on_progress = move |ev: ProgressEvent| {
        let _ = app_clone.emit("wizard://freshness-event", ev);
    };
    daal_wizard::freshness::publish(ctx, operator_id, &mut on_progress)
        .map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- FRP-7.5 sub-key rotation command shims ------------------------

/// `wizard_subkey_rotate`: mint a fresh sub-key + cert under the
/// operator's root publisher key, which is read from device custody.
/// Returns the artefact paths and validity window. Runs
/// `daal-publish subkey rotate --json` under the hood; opens NO
/// sockets.
///
/// Note the sub-key priv it produces is written to the staging dir in
/// plaintext (0o600) and only its path is recorded — see the
/// `TODO(custody)` in `commands::subkey_rotate`. The PIN never
/// protected that file either; it gated the command that made it.
#[tauri::command]
fn wizard_subkey_rotate(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    validity: Option<String>,
    label: Option<String>,
) -> Result<SubkeyRotateResult, String> {
    cmdlog::logged("wizard_subkey_rotate", || {
    let validity = validity.unwrap_or_else(|| "90d".to_string());
    let label = label.unwrap_or_else(|| "rotated-subkey".to_string());
    wcmd::subkey_rotate(&wstate.0, operator_id, &validity, &label).map_err(|e| e.to_string())
    })
}

/// `wizard_subkey_active`: return the currently-active sub-key
/// row for the operator, or `null` if none has been rotated yet.
/// The wizard's lifetime banner (75%/95%) reads valid_until_unix
/// from this row to compute its threshold.
#[tauri::command]
fn wizard_subkey_active(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Option<SubkeyRow>, String> {
    cmdlog::logged("wizard_subkey_active", || {
    wcmd::active_subkey(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// `wizard_subkey_history`: list the sub-key rotation history,
/// most recent first. The Settings → Rotate sub-key screen binds
/// the past-rotations table to this.
#[tauri::command]
fn wizard_subkey_history(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<SubkeyRow>, String> {
    cmdlog::logged("wizard_subkey_history", || {
    wcmd::list_subkey_history(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

// ---- FRP-14 per-recipient surface ----------------------------------

#[tauri::command]
async fn wizard_recipient_provision(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    address: String,
    display_name: String,
) -> Result<daal_wizard::recipient_book::RecipientSummary, String> {
    // On the blocking pool (reviews H-3, REV4-1): it may sign the pack
    // again and send the update, which ends with a look at the download
    // address. It holds the relay's lock from its first read of the
    // record, so it waits while a move or a send holds the relay.
    cmdlog::result(
        "wizard_recipient_provision",
        on_blocking_pool(wstate.inner(), move |ctx| {
    // Logcat trace so the *actual* stderr from the daal-deploy
    // subprocess surfaces on the device when provisioning fails.
    // The UI only shows the short wrapped error; the full stderr
    // is invaluable when debugging on-box auth/firewall/route
    // mismatches.
    eprintln!(
        "[recipient_provision] op={} addr_prefix={} display_name={:?}",
        operator_id,
        address.chars().take(12).collect::<String>(),
        display_name,
    );
    let r = daal_wizard::recipient_book::recipient_provision(
        ctx,
        operator_id,
        &address,
        &display_name,
    );
    match &r {
        Ok(s) => eprintln!("[recipient_provision] ok id={} name={}", s.id, s.name),
        Err(e) => eprintln!("[recipient_provision] err: {}", e),
    }
    r.map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Produce the shareable shared `.sbp` (default distribution artifact):
/// mints the shared `r0` box user and rewrites the signed `.sbp` with its
/// creds so any phone can import + connect it — no per-recipient sealing.
#[tauri::command]
async fn wizard_produce_shared_sbp(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::recipient_book::SharedSbpSummary, String> {
    // On the blocking pool (reviews H-3, REV4-1): it may sign the pack
    // again and send the update, which ends with a look at the download
    // address. It holds the relay's lock from its first read of the
    // record, so it waits while a move or a send holds the relay.
    cmdlog::result(
        "wizard_produce_shared_sbp",
        on_blocking_pool(wstate.inner(), move |ctx| {
    eprintln!("[produce_shared_sbp] op={}", operator_id);
    let r = daal_wizard::recipient_book::produce_shared_sbp(ctx, operator_id);
    match &r {
        Ok(s) => eprintln!("[produce_shared_sbp] ok -> {}", s.sbp_path),
        Err(e) => eprintln!("[produce_shared_sbp] err: {}", e),
    }
    r.map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Rebuild the `.sbpx` for a recipient already on the roster.
///
/// The repair for a recipient whose envelope was never written (the
/// Tier-2 rewrite fails closed on a pre-Tier-2 box). Re-mints that
/// recipient's existing box user rather than adding a second one —
/// see `recipient_book::recipient_repack_sbpx` for why calling
/// `wizard_recipient_provision` again is not an option.
#[tauri::command]
async fn wizard_recipient_repack_sbpx(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_id: i64,
) -> Result<daal_wizard::recipient_book::RecipientSummary, String> {
    // On the blocking pool (reviews H-3, REV4-1): it may sign the pack
    // again and send the update, which ends with a look at the download
    // address. It holds the relay's lock from its first read of the
    // record, so it waits while a move or a send holds the relay.
    cmdlog::result(
        "wizard_recipient_repack_sbpx",
        on_blocking_pool(wstate.inner(), move |ctx| {
    eprintln!("[recipient_repack_sbpx] op={operator_id} rid={recipient_id}");
    let r =
        daal_wizard::recipient_book::recipient_repack_sbpx(ctx, operator_id, recipient_id);
    match &r {
        Ok(s) => eprintln!("[recipient_repack_sbpx] ok -> {}", s.sbpx_path),
        Err(e) => eprintln!("[recipient_repack_sbpx] err: {e}"),
    }
    r.map_err(|e| e.to_string())
        })
        .await,
    )
}

/// "Links for other apps": standard share links for one person on a
/// relay. Made from what this device keeps; never logs a link (only the
/// error, which carries none, goes through `cmdlog`).
#[tauri::command]
fn wizard_recipient_share_links(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_id: i64,
) -> Result<daal_wizard::share_links::ShareLinksResult, String> {
    cmdlog::logged("wizard_recipient_share_links", || {
    daal_wizard::share_links::recipient_share_links(&wstate.0, operator_id, recipient_id)
        .map_err(|e| e.to_string())
    })
}

/// Removes a person on the relay. On the blocking pool because it waits
/// for the relay's lock (review LOCK-REV-C1): "new files for everyone"
/// or a renew running beside it would otherwise make the person again on
/// the relay. On the main thread that wait would freeze the window.
#[tauri::command]
async fn wizard_recipient_revoke(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_id: i64,
) -> Result<daal_wizard::recipient_book::RecipientSummary, String> {
    cmdlog::result(
        "wizard_recipient_revoke",
        on_blocking_pool(wstate.inner(), move |ctx| {
            daal_wizard::recipient_book::recipient_revoke(ctx, operator_id, recipient_id)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
fn wizard_recipient_list(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<daal_wizard::recipient_book::RecipientSummary>, String> {
    cmdlog::logged("wizard_recipient_list", || {
    daal_wizard::recipient_book::recipient_list(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn wizard_recipient_list_remote(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::recipient_book::RosterCompare, String> {
    cmdlog::logged("wizard_recipient_list_remote", || {
    daal_wizard::recipient_book::recipient_list_remote(&wstate.0, operator_id)
        .map_err(|e| e.to_string())
    })
}

/// Hard-removes an already-revoked recipient from the local roster.
/// No box round-trip: [`wizard_recipient_revoke`] does the on-box
/// teardown; this just purges the greyed-out row + its `.sbpx`.
#[tauri::command]
fn wizard_recipient_delete(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_id: i64,
) -> Result<(), String> {
    cmdlog::logged("wizard_recipient_delete", || {
    daal_wizard::recipient_book::recipient_delete(&wstate.0, operator_id, recipient_id)
        .map_err(|e| e.to_string())
    })
}

// ---- Wave 3 Step 7: in-place relay healing -------------------------
//
// Two commands, two blast radii, and they are separate on purpose. The
// relay's mgmt service used to rotate one recipient's credentials AND
// the box-wide REALITY key material in a single handler; that is a
// targeted revocation and a fleet-wide outage sharing one button. There
// is deliberately no "rotate everything" command here, and box REALITY
// keypair rotation — the third operation — is not exposed at all.

/// Re-key ONE recipient on the relay and rebuild their `.sbpx`.
///
/// Scoped to the box-side name (`r1`), which is what
/// `/rotate-credentials` scopes on. Exactly one person's file dies;
/// every other recipient keeps connecting with what they already have.
#[tauri::command]
async fn wizard_rotate_credentials(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    recipient_name: String,
) -> Result<daal_wizard::relay_rotation::RotateCredentialsSummary, String> {
    // On the blocking pool (reviews H-3, REV4-1): it may sign the pack
    // again and send the update, which ends with a look at the download
    // address. It holds the relay's lock from its first read of the
    // record, so it waits while a move or a send holds the relay.
    cmdlog::result(
        "wizard_rotate_credentials",
        on_blocking_pool(wstate.inner(), move |ctx| {
    // Logcat trace: the short wrapped error the UI shows is not enough
    // to debug an on-box auth/firewall/version failure from a device.
    eprintln!("[rotate_credentials] op={operator_id} name={recipient_name}");
    let r = daal_wizard::relay_rotation::rotate_credentials(
        ctx,
        operator_id,
        &recipient_name,
    );
    match &r {
        Ok(s) => eprintln!(
            "[rotate_credentials] ok name={} sbpx={:?} warnings={}",
            s.name,
            s.sbpx_path,
            s.warnings.len()
        ),
        Err(e) => eprintln!("[rotate_credentials] err: {e}"),
    }
    r.map_err(|e| e.to_string())
        })
        .await,
    )
}

/// Move the relay's cover hostname / TLS parameters.
///
/// Touches no credentials and no REALITY keypair. Of the routes in a
/// file already handed out it changes only the disguised one.
///
/// When the relay has a signed pack, the call signs it again from the
/// relay as it now is and sends the update (`resign_and_republish`),
/// which ends with a look at the download address. So it changes the
/// relay's documents, as a move does.
///
/// Whether people's apps can heal by themselves is a fact of the
/// SIGNED PACK they already hold (does it carry refresh addresses?),
/// not of what the publisher has set up since. The summary says who
/// still needs a new file (`needs_file`), and the screen branches on
/// that, not on this comment.
#[tauri::command]
async fn wizard_rotate_tls(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<daal_wizard::relay_rotation::RotateTlsSummary, String> {
    // On the blocking pool (reviews H-3, S-1, REV4-1): it signs the pack
    // again and sends the update, which ends with a look at the download
    // address. It holds the relay's lock from its first read of the
    // record, so it waits while a move or a send holds the relay.
    cmdlog::result(
        "wizard_rotate_tls",
        on_blocking_pool(wstate.inner(), move |ctx| {
    eprintln!("[rotate_tls] op={operator_id}");
    let r = daal_wizard::relay_rotation::rotate_tls(ctx, operator_id);
    match &r {
        Ok(s) => eprintln!(
            "[rotate_tls] ok sni={:?} unknown={} record_updated={} live={}",
            s.cover_sni, s.cover_sni_unknown, s.record_updated, s.live_recipients
        ),
        Err(e) => eprintln!("[rotate_tls] err: {e}"),
    }
    r.map_err(|e| e.to_string())
        })
        .await,
    )
}

// ---- Publisher custody: status, migration, recovery ----------------

/// Honest custody report for the publisher surface. The UI renders a
/// passive label from `level` when everything is fine, a blocking
/// migration card when `legacy_pending`, and a non-dismissable error
/// card when `ok == false`.
#[tauri::command]
fn publisher_custody_status(
    wstate: State<'_, WizardStateMgr>,
) -> Result<wcmd::PublisherCustodyStatus, String> {
    cmdlog::logged("publisher_custody_status", || wcmd::custody_status(&wstate.0).map_err(|e| e.to_string()))
}

// ---- Publisher backup and restore ---------------------------------
//
// One file holding every relay, person and key, encrypted under twelve
// recovery words (daal_wizard::publisher_backup). The heavy ones run
// the memory-hard KDF, so they go to the blocking pool. Typed words
// arrive as a String and are wiped when the command returns; error
// tails (which are logged) never carry a word, a key or contents.

use daal_wizard::publisher_backup as pbackup;

#[tauri::command]
async fn publisher_backup_status(
    wstate: State<'_, WizardStateMgr>,
) -> Result<pbackup::BackupStatus, String> {
    cmdlog::result(
        "publisher_backup_status",
        on_blocking_pool(wstate.inner(), move |ctx| {
            pbackup::backup_status(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
fn publisher_backup_words_new(
    wstate: State<'_, WizardStateMgr>,
) -> Result<pbackup::WordsNew, String> {
    cmdlog::logged("publisher_backup_words_new", || {
        pbackup::words_new(&wstate.0).map_err(|e| e.to_string())
    })
}

#[tauri::command]
fn publisher_backup_words_confirm(
    wstate: State<'_, WizardStateMgr>,
    mut answers: Vec<pbackup::WordAnswer>,
) -> Result<(), String> {
    let r = cmdlog::logged("publisher_backup_words_confirm", || {
        pbackup::words_confirm(&wstate.0, &answers).map_err(|e| e.to_string())
    });
    for a in answers.iter_mut() {
        zeroize::Zeroize::zeroize(&mut a.word);
    }
    r
}

#[tauri::command]
fn publisher_backup_words_check(
    wstate: State<'_, WizardStateMgr>,
    words: String,
) -> Result<bool, String> {
    let words = zeroize::Zeroizing::new(words);
    cmdlog::logged("publisher_backup_words_check", || {
        pbackup::words_check(&wstate.0, &words).map_err(|e| e.to_string())
    })
}

/// Build and encrypt the backup in memory, write only the ciphertext,
/// then save it to Downloads (and delete the staged copy) or hand it to
/// the share sheet (kept for the receiving app; swept after a day).
/// A Downloads save is recorded as the last backup once it worked. A
/// share is only held as waiting: the chooser opening proves nothing,
/// so it counts once the person says it arrived
/// (`publisher_backup_confirm_shared`). `chooser_title` is the
/// translated title of the share sheet.
#[tauri::command]
async fn publisher_backup_make(
    wstate: State<'_, WizardStateMgr>,
    destination: String,
    file_name: Option<String>,
    chooser_title: Option<String>,
) -> Result<pbackup::MadeBackup, String> {
    cmdlog::result(
        "publisher_backup_make",
        on_blocking_pool(wstate.inner(), move |ctx| {
            if destination != "downloads" && destination != "share" {
                return Err("destination must be downloads or share".to_string());
            }
            let made = pbackup::backup_make_file(ctx, file_name.as_deref()).map_err(|e| e.to_string())?;
            let path = made.path.to_string_lossy().to_string();
            // PB-3: the name the file was stored under, which may not be
            // the one asked for.
            let mut stored_name = made.file_name.clone();
            let handed = if destination == "downloads" {
                let r = save_path_to_downloads(&path, &made.file_name);
                let _ = std::fs::remove_file(&made.path);
                r.map(|n| stored_name = n)
            } else {
                let title = chooser_title
                    .as_deref()
                    .map(str::trim)
                    .filter(|t| !t.is_empty())
                    .unwrap_or("Save the Daal backup");
                share_path(&path, "application/octet-stream", title).map(|_| ())
            };
            if let Err(e) = handed {
                if destination == "share" {
                    let _ = std::fs::remove_file(&made.path);
                }
                return Err(format!("{}: {e}", wcmd::E_BACKUP_SAVE_FAILED));
            }
            let confirmed = destination == "downloads";
            if confirmed {
                pbackup::backup_mark_made(ctx, &made).map_err(|e| e.to_string())?;
            } else {
                pbackup::backup_note_shared(ctx, &made).map_err(|e| e.to_string())?;
            }
            Ok(pbackup::MadeBackup {
                file_name: stored_name,
                made_at_unix: made.made_at_unix,
                contents: made.contents.clone(),
                destination,
                confirmed,
            })
        })
        .await,
    )
}

#[tauri::command]
async fn publisher_backup_inspect(
    wstate: State<'_, WizardStateMgr>,
    path: String,
) -> Result<pbackup::BackupInspect, String> {
    cmdlog::result(
        "publisher_backup_inspect",
        on_blocking_pool(wstate.inner(), move |ctx| {
            pbackup::backup_inspect(ctx, std::path::Path::new(&path)).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn publisher_backup_open(
    wstate: State<'_, WizardStateMgr>,
    path: String,
    words: String,
) -> Result<pbackup::BackupPreview, String> {
    let words = zeroize::Zeroizing::new(words);
    cmdlog::result(
        "publisher_backup_open",
        on_blocking_pool(wstate.inner(), move |ctx| {
            pbackup::backup_open(ctx, std::path::Path::new(&path), &words).map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
async fn publisher_backup_restore(
    wstate: State<'_, WizardStateMgr>,
    path: String,
    words: String,
    replace_digest: Option<String>,
) -> Result<pbackup::RestoreResult, String> {
    let words = zeroize::Zeroizing::new(words);
    cmdlog::result(
        "publisher_backup_restore",
        on_blocking_pool(wstate.inner(), move |ctx| {
            let p = std::path::PathBuf::from(&path);
            let r = pbackup::backup_restore(ctx, &p, &words, replace_digest.as_deref())
                .map_err(|e| e.to_string())?;
            // The copy `stage_picked_file` made of the picked file; a
            // desktop path is the person's own file and is left alone.
            if p.starts_with(ctx.staging_dir.join("picked")) {
                let _ = std::fs::remove_file(&p);
            }
            Ok(r)
        })
        .await,
    )
}

#[tauri::command]
async fn publisher_backup_finish_restore(
    wstate: State<'_, WizardStateMgr>,
) -> Result<(), String> {
    cmdlog::result(
        "publisher_backup_finish_restore",
        on_blocking_pool(wstate.inner(), move |ctx| {
            pbackup::finish_restore(ctx).map_err(|e| e.to_string())
        })
        .await,
    )
}

/// The person says whether the backup handed to another app arrived.
#[tauri::command]
fn publisher_backup_confirm_shared(
    wstate: State<'_, WizardStateMgr>,
    arrived: bool,
) -> Result<bool, String> {
    cmdlog::logged("publisher_backup_confirm_shared", || {
        pbackup::backup_confirm_shared(&wstate.0, arrived).map_err(|e| e.to_string())
    })
}

/// After a restore: a new hosting key, tested before it replaces the
/// stored one. The key is wiped when the command returns.
#[tauri::command]
async fn publisher_replace_hosting_key(
    wstate: State<'_, WizardStateMgr>,
    provider: String,
    token: String,
    operator_ids: Vec<i64>,
) -> Result<Vec<i64>, String> {
    let token = zeroize::Zeroizing::new(token);
    cmdlog::result(
        "publisher_replace_hosting_key",
        on_blocking_pool(wstate.inner(), move |ctx| {
            pbackup::replace_hosting_key(ctx, &provider, &token, &operator_ids)
                .map_err(|e| e.to_string())
        })
        .await,
    )
}

#[tauri::command]
fn publisher_backup_dismiss_notice(wstate: State<'_, WizardStateMgr>) -> Result<(), String> {
    cmdlog::logged("publisher_backup_dismiss_notice", || {
        pbackup::dismiss_notice(&wstate.0).map_err(|e| e.to_string())
    })
}

/// One-time upgrade from the PIN-sealed store to device custody.
///
/// Safety property: a legacy blob is deleted only after the same
/// plaintext has been written under custody AND read back
/// byte-identical. Callers must keep the gate open until the returned
/// `signing_keys_safe` is true — a publisher signing key that fails to
/// migrate is unrecoverable, and the relay it signs for can never gain
/// or drop another recipient.
#[tauri::command]
fn publisher_migrate_from_pin(
    wstate: State<'_, WizardStateMgr>,
    pin: String,
) -> Result<wcmd::CustodyMigrationReport, String> {
    cmdlog::logged("publisher_migrate_from_pin", || wcmd::migrate_from_pin(&wstate.0, &pin).map_err(|e| e.to_string()))
}

/// Unlock session-passphrase custody.
///
/// A publisher-flavoured wrapper over `device_custody_unlock` that
/// additionally probes with a real round-trip, so a wrong passphrase
/// is reported *here* as `E_CUSTODY_WRONG_PASS` instead of surfacing
/// minutes later as an opaque decrypt failure in the middle of signing.
#[tauri::command]
fn publisher_custody_unlock(
    wstate: State<'_, WizardStateMgr>,
    passphrase: String,
) -> Result<wcmd::PublisherCustodyStatus, String> {
    cmdlog::logged("publisher_custody_unlock", || {
    wcmd::custody_unlock(&wstate.0, &passphrase).map_err(|e| e.to_string())
    })
}

/// Write a recovery copy of a relay's publisher signing key into the
/// platform Downloads directory. Returns the file name written; the
/// key bytes never cross the IPC boundary.
///
/// This is the only mitigation for the one thing device custody is
/// worse at than a PIN: the Device Wrap Key lives in the OS/hardware
/// keystore and cannot be exported, so a factory reset or a keystore
/// invalidation destroys every relay this device publishes. There is
/// no escrow. `wizard_publisher_keyimport` is the restore path.
#[tauri::command]
fn publisher_save_recovery_key(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    file_name: String,
) -> Result<String, String> {
    cmdlog::logged("publisher_save_recovery_key", || {
    let staged = wcmd::export_recovery_key(&wstate.0, operator_id).map_err(|e| e.to_string())?;
    let name = sanitize_filename(&file_name);
    let name = if name.is_empty() {
        format!("daal-relay-{operator_id}-recovery.daalkey")
    } else if name.ends_with(".daalkey") {
        name
    } else {
        format!("{name}.daalkey")
    };
    let res = save_path_to_downloads(&staged.to_string_lossy(), &name);
    // The staged copy is a plaintext signing key; unlink it whether or
    // not the Downloads write succeeded.
    let _ = std::fs::remove_file(&staged);
    // PB-3: the name it was stored under.
    res
    })
}

// ---- Relay identity, artifacts, helper IP --------------------------

/// Set (or clear, with "") the human nickname for a relay.
#[tauri::command]
fn wizard_set_operator_nickname(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    nickname: String,
) -> Result<(), String> {
    cmdlog::logged("wizard_set_operator_nickname", || {
    wcmd::set_operator_nickname(&wstate.0, operator_id, &nickname).map_err(|e| e.to_string())
    })
}

/// List a relay's distributable files. Read-only; safe to call on
/// every render. Index 0 is the shared `.sbp`, index 1 the raw signed
/// bundle, then one entry per recipient by ascending id. Missing files
/// come back with `exists: false` rather than being omitted.
#[tauri::command]
fn wizard_list_artifacts(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<Vec<wcmd::ArtifactInfo>, String> {
    cmdlog::logged("wizard_list_artifacts", || {
    wcmd::list_artifacts(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// The persisted helper IP for a relay, or "" if never detected.
#[tauri::command]
fn wizard_get_helper_ip(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<String, String> {
    cmdlog::logged("wizard_get_helper_ip", || {
    wcmd::get_helper_ip(&wstate.0, operator_id).map_err(|e| e.to_string())
    })
}

/// Persist the helper IP. `source` is "auto" | "manual" | "whoami"
/// and is recorded for diagnosis only. Rejects anything that is not a
/// textual IPv4/IPv6 address, which is what stops a captive-portal
/// login page from being stored as an address.
#[tauri::command]
fn wizard_set_helper_ip(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    helper_ip: String,
    source: String,
) -> Result<(), String> {
    cmdlog::logged("wizard_set_helper_ip", || {
    wcmd::set_helper_ip(&wstate.0, operator_id, &helper_ip, &source).map_err(|e| e.to_string())
    })
}

// ---- FRP-14 Layer 3c: recipient-side identity ----------------------

/// First call: generate keypair + seal priv + persist row.
/// Subsequent calls: return cached summary (no keystore I/O on
/// the read path, but a round-trip check on the PIN — see
/// `specs/recipient-identity-v1.md` §5).
#[tauri::command]
fn recipient_identity_get_or_create(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::recipient_identity::RecipientIdentitySummary, String> {
    cmdlog::logged("recipient_identity_get_or_create", || {
    daal_wizard::recipient_identity::get_or_create(&wstate.0).map_err(|e| e.to_string())
    })
}

// ---- Device Custody v1: level + session unlock/lock ----------------

/// Returns the honest custody level for this device:
/// `"hardware" | "os_keystore" | "session_passphrase"`.
#[tauri::command]
fn device_custody_level(wstate: State<'_, WizardStateMgr>) -> Result<String, String> {
    cmdlog::logged("device_custody_level", || Ok(wstate.0.custody.level().as_str().to_string()))
}

/// Returns true when custody is currently usable without a
/// passphrase prompt (always true for hardware/os_keystore; for
/// session-passphrase, true only after a successful unlock).
#[tauri::command]
fn device_custody_is_unlocked(wstate: State<'_, WizardStateMgr>) -> Result<bool, String> {
    cmdlog::logged("device_custody_is_unlocked", || Ok(wstate.0.custody.is_unlocked()))
}

/// Session-passphrase devices: derive the in-memory wrap key from
/// `passphrase`. Hardware/os_keystore: `passphrase` is ignored and
/// this simply forces the DWK to load (surfacing keystore errors).
///
/// On success, append an `unlocked` audit event so the history
/// view reflects the session.
#[tauri::command]
fn device_custody_unlock(
    wstate: State<'_, WizardStateMgr>,
    passphrase: Option<String>,
) -> Result<(), String> {
    cmdlog::logged("device_custody_unlock", || {
    wstate
        .0
        .custody
        .unlock(passphrase.as_deref())
        .map_err(|e| e.to_string())?;
    let level = wstate.0.custody.level().as_str().to_string();
    let now = (wstate.0.clock)();
    let _ = wstate
        .0
        .db
        .insert_custody_event(now, "unlocked", &level, "{}");
    Ok(())
    })
}

/// Drop in-memory key material. No-op for hardware/os_keystore.
/// Also emits a `locked` event into custody_events if an identity
/// row exists, so the Settings → Custody → History view shows the
/// action. Errors from event logging are swallowed — locking must
/// always succeed.
#[tauri::command]
fn device_custody_lock(wstate: State<'_, WizardStateMgr>) -> Result<(), String> {
    cmdlog::logged("device_custody_lock", || {
    wstate.0.custody.lock();
    let level = wstate.0.custody.level().as_str().to_string();
    let now = (wstate.0.clock)();
    let _ = wstate.0.db.insert_custody_event(now, "locked", &level, "{}");
    Ok(())
    })
}

/// Device Custody B4: rotate the recipient identity. Mints a new
/// X25519 keypair, demotes the current keypair into history (so
/// existing `.sbpx` packs still open), and writes a `rotated`
/// audit event. Returns the new identity summary.
#[tauri::command]
fn device_custody_rotate(
    wstate: State<'_, WizardStateMgr>,
) -> Result<daal_wizard::recipient_identity::RecipientIdentitySummary, String> {
    cmdlog::logged("device_custody_rotate", || {
    daal_wizard::recipient_identity::rotate(&wstate.0).map_err(|e| e.to_string())
    })
}

/// Device Custody B4: list the rotation history (newest retirement
/// first). Empty list = no rotations have happened.
#[tauri::command]
fn device_custody_history(
    wstate: State<'_, WizardStateMgr>,
) -> Result<Vec<daal_wizard::operator_db::RecipientIdentityHistoryRow>, String> {
    cmdlog::logged("device_custody_history", || {
    wstate
        .0
        .db
        .list_recipient_identity_history()
        .map_err(|e| e.to_string())
    })
}

/// Device Custody B4: read the audit-event log (newest first).
/// `limit` caps the row count; 200 is a reasonable UI default.
#[tauri::command]
fn device_custody_events(
    wstate: State<'_, WizardStateMgr>,
    limit: Option<i64>,
) -> Result<Vec<daal_wizard::operator_db::CustodyEventRow>, String> {
    cmdlog::logged("device_custody_events", || {
    wstate
        .0
        .db
        .list_custody_events(limit.unwrap_or(200))
        .map_err(|e| e.to_string())
    })
}

/// Read-only: returns `null` when no identity exists yet so the
/// React layer can render a "Create my Daal address" CTA. No
/// keystore I/O.
#[tauri::command]
fn recipient_identity_get(
    wstate: State<'_, WizardStateMgr>,
) -> Result<Option<daal_wizard::recipient_identity::RecipientIdentitySummary>, String> {
    cmdlog::logged("recipient_identity_get", || {
    daal_wizard::recipient_identity::get_summary(&wstate.0).map_err(|e| e.to_string())
    })
}

// ---- FRP-14 Layer 3d: recipient-side `.sbpx` import ----------------

/// Sniff a file's leading bytes for the `.sbpx` magic.
/// Returns `true` for `.sbpx`, `false` for plain `.sbp` or
/// anything else. The React import flow uses this to decide
/// whether to call `recipient_import_sbpx` (encrypted lane) or
/// fall through to the existing `importSbp` lane (plain).
#[tauri::command]
fn recipient_sbpx_sniff(path: String) -> Result<bool, String> {
    cmdlog::logged("recipient_sbpx_sniff", || {
    daal_wizard::recipient_sbpx::sniff_file(std::path::Path::new(&path))
        .map_err(|e| e.to_string())
    })
}

/// Stage a user-picked file under the wizard's private staging dir.
///
/// On Android the system file picker hands us a `content://` SAF URI
/// that std::fs cannot open. We resolve it through the JVM's
/// ContentResolver, copy the bytes to `<staging>/picked/<rand>.bin`,
/// and return that real path. On desktop the input is already a real
/// path and is returned verbatim (the dialog plugin only emits real
/// paths there).
#[tauri::command]
fn stage_picked_file(
    wstate: State<'_, WizardStateMgr>,
    path: String,
) -> Result<String, String> {
    cmdlog::logged("stage_picked_file", || {
    // Plain filesystem path? Pass through unchanged.
    if !path.starts_with("content://") {
        return Ok(path);
    }

    #[cfg(target_os = "android")]
    {
        use jni::objects::JValue;
        use rand::RngCore;

        let picked_dir = wstate.0.staging_dir.join("picked");
        std::fs::create_dir_all(&picked_dir).map_err(|e| format!("mkdir picked: {e}"))?;
        let mut tag = [0u8; 8];
        rand::rngs::OsRng.fill_bytes(&mut tag);
        let dest = picked_dir.join(format!("{}.bin", hex::encode(tag)));
        let dest_str = dest.to_string_lossy().to_string();

        let ctx = live_android_context().ok_or_else(|| "no Android activity right now".to_string())?;
        let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
            .map_err(|e| format!("attach JavaVM: {e}"))?;
        let mut env = vm
            .attach_current_thread()
            .map_err(|e| format!("attach thread: {e}"))?;
        let class = crate::jni_class::app_class(&mut env, "org/daal/desktop/MainActivity")?;
        let j_uri = env.new_string(&path).map_err(|e| format!("j_uri: {e}"))?;
        let j_dest = env
            .new_string(&dest_str)
            .map_err(|e| format!("j_dest: {e}"))?;
        let ok = env
            .call_static_method(
                &class,
                "copyContentUriToFile",
                "(Ljava/lang/String;Ljava/lang/String;)Z",
                &[JValue::Object(&j_uri), JValue::Object(&j_dest)],
            )
            .and_then(|v| v.z())
            .map_err(|e| format!("call copyContentUriToFile: {e}"))?;
        drop(env);
        std::mem::forget(vm);
        if !ok {
            return Err(format!("could not read picked file at {path}"));
        }
        return Ok(dest_str);
    }

    #[cfg(not(target_os = "android"))]
    {
        let _ = wstate;
        Err(format!("content:// URIs not supported on this platform"))
    }
    })
}

/// Decrypt a `.sbpx` envelope using the recipient's identity.
/// Returns the absolute path of a plaintext `.sbp` tempfile under
/// the wizard staging dir. The caller (UI) hands this path to the
/// existing `importSbp` contract.
#[tauri::command]
fn recipient_import_sbpx(
    wstate: State<'_, WizardStateMgr>,
    path: String,
) -> Result<String, String> {
    cmdlog::logged("recipient_import_sbpx", || {
    let p = std::path::PathBuf::from(&path);
    daal_wizard::recipient_sbpx::import_sbpx(&wstate.0, &p)
        .map(|out| out.to_string_lossy().to_string())
        // Same code-prefixed rendering as the paste lane, so the two
        // ways into the same unwrap produce the same translated copy.
        .map_err(|e| render_sbpx_err(&e))
    })
}

// ---- FRP-6 recipient command shims ---------------------------------

/// Wraps `recipient::SessionRegistry` for Tauri-managed state.
pub struct RecipientStateMgr(pub recipient::SessionRegistry);

#[tauri::command]
fn recipient_qr_session_new(rstate: State<'_, RecipientStateMgr>) -> String {
    rstate.0.new_session()
}

#[tauri::command]
fn recipient_qr_feed_frame(
    state: State<'_, AppState>,
    wstate: State<'_, WizardStateMgr>,
    rstate: State<'_, RecipientStateMgr>,
    session_id: String,
    index: u32,
    total_frames: u32,
    data_b64: String,
) -> Result<recipient::SessionStatus, String> {
    cmdlog::logged("recipient_qr_feed_frame", || {
    let _ = (index, total_frames);
    rstate.0.ensure(&session_id)?;
    let body =
        cmd::fountain_feed_frame(&state, &session_id, &data_b64).map_err(|e| e.to_string())?;
    let body = open_sealed_qr_payload(&state, &wstate, &body)?;
    rstate.0.record_engine_response(&session_id, &body)
    })
}

/// A per-person file (`.sbpx`) that arrived by QR comes back from the
/// engine's fountain decoder as `sealed_b64` with no verdict: it is
/// sealed to this phone's recipient key, which only this shell holds.
/// Open it exactly as a picked or pasted `.sbpx` is opened — identity
/// gate, unseal, then the engine's normal import, which checks the
/// signature, revocation and expiry — and put that verdict where the
/// engine would have, so the QR session contract is unchanged.
///
/// Any other response passes through untouched.
fn open_sealed_qr_payload(
    state: &State<'_, AppState>,
    wstate: &State<'_, WizardStateMgr>,
    body: &str,
) -> Result<String, String> {
    let mut v: serde_json::Value =
        serde_json::from_str(body).map_err(|e| format!("core fountain response JSON: {e}"))?;
    let Some(sealed_b64) = v.get("sealed_b64").and_then(|x| x.as_str()).map(str::to_string) else {
        return Ok(body.to_string());
    };
    let staged = daal_wizard::recipient_paste::stage_sealed_b64(&wstate.0.staging_dir, &sealed_b64)
        .map_err(|e| render_paste_err(&e))?;
    let _staged_guard = StagedTemp(staged.path.clone());
    let plain = daal_wizard::recipient_sbpx::import_sbpx(&wstate.0, &staged.path)
        .map_err(|e| render_sbpx_err(&e))?;
    let _plain_guard = StagedTemp(plain.clone());
    let verdict = cmd::import_sbp(state, plain).map_err(|e| render_bundle_err(&e))?;
    let verdict: serde_json::Value =
        serde_json::from_str(&verdict).map_err(|e| format!("import verdict JSON: {e}"))?;
    if let Some(obj) = v.as_object_mut() {
        obj.remove("sealed_b64");
        obj.insert("verdict".into(), verdict);
    }
    Ok(v.to_string())
}

#[tauri::command]
fn recipient_qr_status(
    rstate: State<'_, RecipientStateMgr>,
    session_id: String,
) -> Result<recipient::SessionStatus, String> {
    cmdlog::logged("recipient_qr_status", || rstate.0.status(&session_id))
}

#[tauri::command]
fn recipient_qr_cancel(
    rstate: State<'_, RecipientStateMgr>,
    session_id: String,
) -> Result<(), String> {
    cmdlog::logged("recipient_qr_cancel", || {
    rstate.0.cancel(&session_id);
    Ok(())
    })
}

/// `recipient_qr_finalize` returns the importer verdict produced by
/// the core fountain decoder when it completed. Failure leaves the
/// session in the registry so the caller can retry after more frames.
#[tauri::command]
fn recipient_qr_finalize(
    rstate: State<'_, RecipientStateMgr>,
    session_id: String,
) -> Result<String, String> {
    cmdlog::logged("recipient_qr_finalize", || rstate.0.finish(&session_id))
}

/// Resolve the `daal-deploy` binary path. On Android, it's bundled as
/// `libdaal_deploy.so` in the native library directory (extracted from
/// jniLibs/ at install time). On desktop, it's on PATH or next to the
/// exe. Returns `None` to let SubprocessRunner fall back to PATH lookup.
fn resolve_deploy_binary() -> Option<PathBuf> {
    // Android: the binary sits next to libdaalcore.so in the
    // nativeLibraryDir. We find it by looking for the engine lib
    // (already resolved at startup) and checking its sibling.
    #[cfg(target_os = "android")]
    {
        // The native lib dir on Android is e.g.
        // /data/app/<hash>/org.daal.desktop-<hash>/lib/arm64/
        // We can find it by reading /proc/self/maps for libdaalcore.so.
        if let Some(dir) = find_native_lib_dir() {
            let deploy = dir.join("libdaal_deploy.so");
            if deploy.exists() {
                log::info!("resolved daal-deploy at {:?}", deploy);
                return Some(deploy);
            }
        }
    }
    // Desktop: try next to the current exe first.
    #[cfg(not(target_os = "android"))]
    {
        if let Ok(exe) = std::env::current_exe() {
            if let Some(dir) = exe.parent() {
                let deploy = dir.join("daal-deploy");
                if deploy.exists() {
                    return Some(deploy);
                }
            }
        }
    }
    None // SubprocessRunner falls back to PATH lookup
}

/// On Android, find the directory containing our native libraries by
/// scanning /proc/self/maps for libdaalcore.so.
#[cfg(target_os = "android")]
fn find_native_lib_dir() -> Option<PathBuf> {
    use std::io::{BufRead, BufReader};
    if let Ok(f) = std::fs::File::open("/proc/self/maps") {
        for line in BufReader::new(f).lines().flatten() {
            if line.contains("libdaalcore.so") {
                // Line format: "addr-addr perms offset dev inode   /path/to/lib"
                if let Some(path) = line.rsplit_once(' ').map(|(_, p)| p) {
                    if let Some(dir) = std::path::Path::new(path).parent() {
                        return Some(dir.to_path_buf());
                    }
                }
            }
        }
    }
    None
}

fn build_wizard_ctx(state_dir: &PathBuf) -> Result<wcmd::WizardCtx, String> {
    let db_path = state_dir.join("wizard.db");
    let db = Arc::new(OperatorDb::open_at(&db_path).map_err(|e| e.to_string())?);
    #[cfg(feature = "dev-no-keystore")]
    let keystore = Arc::new(Keystore::new_in_memory(state_dir));
    #[cfg(not(feature = "dev-no-keystore"))]
    let keystore = Arc::new(Keystore::new_os(state_dir));
    // On Android the staging directory lives inside the state directory.
    // Before, it was $TMPDIR/daal/staging, which Android points at the
    // CACHE directory: the signed files every person's file is made from
    // could be emptied by the system, and when the state moved out of the
    // cache (adopt_earlier_state) they looked missing (seen 2026-11-20).
    #[cfg(target_os = "android")]
    let staging_dir = state_dir.join("staging");
    #[cfg(not(target_os = "android"))]
    let staging_dir = default_staging_dir();
    match db.repair_moved_paths(&staging_dir) {
        Ok(0) => {}
        Ok(n) => log::warn!("{n} stored file paths pointed at an old place and now point into {staging_dir:?}"),
        Err(e) => log::warn!("could not check stored file paths: {e}"),
    }

    // On Android, daal-deploy is bundled as libdaal_deploy.so in the
    // same native-library directory as libdaalcore.so. The system
    // extracts all jniLibs at install time; we resolve via the engine
    // lib path that was already located at startup.
    let deploy_bin = resolve_deploy_binary();
    let cli = Arc::new(SubprocessRunner::new(deploy_bin));
    let clock: Arc<dyn Fn() -> i64 + Send + Sync> = Arc::new(|| {
        SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .map(|d| d.as_secs() as i64)
            .unwrap_or(0)
    });
    let custody = custody::build_device_custody(state_dir);
    Ok(wcmd::WizardCtx {
        db,
        keystore,
        staging_dir,
        // Durable app-private storage next to wizard.db, NOT the swept
        // staging dir: a setup's journal has to survive the app being
        // killed and the phone rebooting (provision_journal).
        journal_dir: state_dir.join("provision-journal"),
        cli,
        clock,
        custody,
    })
}

/// `wizard_get_sbp_path`: returns the absolute path of the signed
/// `.sbp` invite package for an operator. Used by the Publisher
/// wizard's Step 7 + Step 1 to display the path and share the file.
///
/// Convention (see `sign_relaypack` in daal-wizard): the .sbp is
/// written to `<staging_dir>/<operator_id>.sbp`.
#[tauri::command]
fn wizard_get_sbp_path(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
) -> Result<String, String> {
    cmdlog::logged("wizard_get_sbp_path", || {
    let path = wstate
        .0
        .staging_dir
        .join(format!("{operator_id}.sbp"));
    if !path.exists() {
        return Err(format!("no signed invite package for operator {operator_id}"));
    }
    Ok(path.to_string_lossy().to_string())
    })
}

/// Convert an arbitrary user-supplied label into a safe file stem.
/// Strips path separators, control chars, and trims; collapses
/// whitespace runs to `_`. Returns "" if the input has no usable
/// chars left.
fn sanitize_filename(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    let mut last_was_space = false;
    for c in s.chars() {
        let keep = match c {
            // Reject path/control/reserved chars across OSes.
            '/' | '\\' | ':' | '*' | '?' | '"' | '<' | '>' | '|' | '\0' => false,
            c if c.is_control() => false,
            _ => true,
        };
        if !keep {
            continue;
        }
        if c.is_whitespace() {
            if !last_was_space && !out.is_empty() {
                out.push('_');
                last_was_space = true;
            }
        } else {
            out.push(c);
            last_was_space = false;
        }
    }
    while out.ends_with('_') {
        out.pop();
    }
    out
}

/// `share_invite`: copy an operator's signed `.sbp` into a cache dir
/// under a user-friendly name, then open the system share-sheet on
/// platforms that support it. Returns the path of the staged file
/// so the UI can show the user where it lives.
///
/// Behaviour by platform:
/// - Android: FileProvider + `ACTION_SEND` chooser (Telegram, Gmail, …).
/// - macOS:   `open -R` reveals the file in Finder; the user can
///            right-click → Share from there. A native picker can be
///            wired later via `NSSharingServicePicker`.
/// - Windows: `explorer /select,<path>` reveals in Explorer.
/// - Linux:   `xdg-open <parent dir>`.
/// - iOS:     placeholder — wire `UIActivityViewController` later.
#[tauri::command]
fn share_invite(
    _app: tauri::AppHandle,
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    friendly_name: String,
) -> Result<String, String> {
    cmdlog::logged("share_invite", || {
    // Prefer the shared .sbp (rewritten with the r0 shared user's working
    // outbounds by wizard_produce_shared_sbp) — that's the one any phone
    // can actually connect. Fall back to the raw Step-6 .sbp only if the
    // shared one hasn't been produced yet.
    let shared = wstate
        .0
        .staging_dir
        .join(format!("{operator_id}.shared.sbp"));
    let raw = wstate
        .0
        .staging_dir
        .join(format!("{operator_id}.sbp"));
    let canonical = if shared.exists() { shared } else { raw };
    if !canonical.exists() {
        return Err(format!(
            "no relay pack on this device for server #{operator_id}"
        ));
    }
    let safe = sanitize_filename(&friendly_name);
    let stem = if safe.is_empty() {
        format!("relaypack-{operator_id}")
    } else {
        safe
    };
    // Stage the copy under <staging>/share/ so we never expose the
    // canonical (potentially numbered) name to the share-sheet.
    let share_dir = wstate.0.staging_dir.join("share");
    std::fs::create_dir_all(&share_dir).map_err(|e| format!("mkdir share: {e}"))?;
    let dest = share_dir.join(format!("{stem}.sbp"));
    std::fs::copy(&canonical, &dest).map_err(|e| format!("copy: {e}"))?;
    let path = dest.to_string_lossy().to_string();
    share_path(&path, "application/octet-stream", "Send Daal relay pack")
    })
}

/// Hand a staged file to the system share sheet (Android
/// `MainActivity.shareFile`) or reveal it in the file manager
/// (desktop). Returns the path handed over.
fn share_path(path: &str, mime: &str, chooser_title: &str) -> Result<String, String> {
    let path = path.to_string();
    let mime = mime.to_string();
    let chooser_title = chooser_title.to_string();

    #[cfg(target_os = "android")]
    {
        use jni::objects::JValue;
        let ctx = live_android_context().ok_or_else(|| "no Android activity right now".to_string())?;
        let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
            .map_err(|e| format!("attach JavaVM: {e}"))?;
        let mut env = vm
            .attach_current_thread()
            .map_err(|e| format!("attach thread: {e}"))?;
        let class = crate::jni_class::app_class(&mut env, "org/daal/desktop/MainActivity")?;
        let j_path = env.new_string(&path).map_err(|e| format!("j_path: {e}"))?;
        let j_mime = env.new_string(&mime).map_err(|e| format!("j_mime: {e}"))?;
        let j_title = env
            .new_string(&chooser_title)
            .map_err(|e| format!("j_title: {e}"))?;
        let call_res: std::result::Result<(), String> = env
            .call_static_method(
                &class,
                "shareFile",
                "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V",
                &[
                    JValue::Object(&j_path),
                    JValue::Object(&j_mime),
                    JValue::Object(&j_title),
                ],
            )
            .map(|_| ())
            .map_err(|e| format!("call shareFile: {e}"));
        drop(env);
        std::mem::forget(vm);
        call_res?;
        return Ok(path);
    }

    #[cfg(not(target_os = "android"))]
    {
        let _ = (mime, chooser_title);
        // Desktop fallback: reveal the file in the system file
        // manager so the user can share it from there.
        let p = std::path::PathBuf::from(&path);
        #[cfg(target_os = "macos")]
        let _ = std::process::Command::new("open").arg("-R").arg(&p).spawn();
        #[cfg(target_os = "windows")]
        let _ = std::process::Command::new("explorer")
            .arg(format!("/select,{}", p.display()))
            .spawn();
        #[cfg(all(unix, not(target_os = "macos")))]
        let _ = std::process::Command::new("xdg-open")
            .arg(p.parent().unwrap_or_else(|| std::path::Path::new(".")))
            .spawn();
        Ok(path)
    }
}

/// Copy a staged file into the phone's public Downloads (MediaStore) and
/// return the name it was STORED under (PB-3): MediaStore may store a
/// de-duplicated name ("x (1).daalbackup") when the one asked for is
/// taken, and the screen must name the file that is there. Android goes
/// through the plugin's `DownloadsSaver.save` (which reads the stored
/// name back). Desktop: copies into the home Downloads dir under the
/// requested name.
fn save_path_to_downloads(src: &str, display_name: &str) -> Result<String, String> {
    if !std::path::Path::new(src).exists() {
        return Err(format!("file not found: {src}"));
    }
    #[cfg(target_os = "android")]
    {
        use jni::objects::{JString, JValue};
        let ctx = live_android_context().ok_or_else(|| "no Android activity right now".to_string())?;
        let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
            .map_err(|e| format!("attach JavaVM: {e}"))?;
        let mut env = vm
            .attach_current_thread()
            .map_err(|e| format!("attach thread: {e}"))?;
        let j_src = env.new_string(src).map_err(|e| format!("j_src: {e}"))?;
        let j_name = env
            .new_string(display_name)
            .map_err(|e| format!("j_name: {e}"))?;
        let saved: Result<String, String> =
            match crate::jni_class::app_class(&mut env, "org/daal/desktop/platform/DownloadsSaver") {
                Ok(class) => {
                    let ret = env
                        .call_static_method(
                            &class,
                            "save",
                            "(Ljava/lang/String;Ljava/lang/String;)Ljava/lang/String;",
                            &[JValue::Object(&j_src), JValue::Object(&j_name)],
                        )
                        .and_then(|v| v.l());
                    match ret {
                        Ok(obj) if !obj.is_null() => {
                            let js = JString::from(obj);
                            env.get_string(&js)
                                .map(|s| String::from(s))
                                .map_err(|e| format!("read saved name: {e}"))
                        }
                        Ok(_) => Err("could not write to Downloads".into()),
                        Err(e) => {
                            let _ = env.exception_clear();
                            Err(format!("call DownloadsSaver.save: {e}"))
                        }
                    }
                }
                Err(e) => {
                    // The plugin's DownloadsSaver ships in the same APK as
                    // this code. The older MainActivity.saveToDownloads
                    // fallback is gone (RG-13).
                    let _ = env.exception_clear();
                    Err(e)
                }
            };
        drop(env);
        std::mem::forget(vm);
        saved
    }
    #[cfg(not(target_os = "android"))]
    {
        // Copy beside the target and rename over it: a copy that fails
        // half way (disk full) leaves the earlier file of that name whole.
        let dl = dirs_downloads()?;
        std::fs::create_dir_all(&dl).map_err(|e| format!("mkdir downloads: {e}"))?;
        let dst = dl.join(display_name);
        let tmp = dl.join(format!(".{display_name}.part"));
        if let Err(e) = std::fs::copy(src, &tmp) {
            let _ = std::fs::remove_file(&tmp);
            return Err(format!("copy: {e}"));
        }
        std::fs::rename(&tmp, &dst).map_err(|e| {
            let _ = std::fs::remove_file(&tmp);
            format!("rename: {e}")
        })?;
        Ok(display_name.to_string())
    }
}

/// The person's Downloads folder: the OS's own answer (XDG user dirs on
/// Linux, FOLDERID_Downloads on Windows), else `<home>/Downloads` when
/// it exists. Never `"."`: on Windows the working directory is often
/// `C:\Windows\System32` or the install directory.
#[cfg(not(target_os = "android"))]
fn dirs_downloads() -> Result<std::path::PathBuf, String> {
    downloads_from(dirs_next::download_dir(), dirs_next::home_dir())
}

#[cfg(not(target_os = "android"))]
fn downloads_from(
    os: Option<std::path::PathBuf>,
    home: Option<std::path::PathBuf>,
) -> Result<std::path::PathBuf, String> {
    if let Some(d) = os.filter(|d| d.is_absolute()) {
        return Ok(d);
    }
    match home.map(|h| h.join("Downloads")) {
        Some(d) if d.is_absolute() && d.is_dir() => Ok(d),
        _ => Err("no Downloads folder".into()),
    }
}

#[cfg(all(test, not(target_os = "android")))]
mod downloads_tests {
    use super::downloads_from;
    use std::path::PathBuf;

    #[test]
    fn never_the_working_directory() {
        let tmp = tempfile::tempdir().unwrap();
        let os = tmp.path().join("Dl");
        assert_eq!(downloads_from(Some(os.clone()), None).unwrap(), os);
        // A relative answer is not used.
        assert!(downloads_from(Some(PathBuf::from(".")), None).is_err());
        // No OS answer: <home>/Downloads only when it is there.
        assert!(downloads_from(None, Some(tmp.path().to_path_buf())).is_err());
        std::fs::create_dir(tmp.path().join("Downloads")).unwrap();
        assert_eq!(
            downloads_from(None, Some(tmp.path().to_path_buf())).unwrap(),
            tmp.path().join("Downloads")
        );
        assert!(downloads_from(None, None).is_err());
        assert!(downloads_from(None, Some(PathBuf::from("."))).is_err());
    }
}

/// Save the operator's shared `.sbp` (produced by wizard_produce_shared_sbp)
/// into the phone's Downloads folder under a friendly name. Returns the
/// name it was STORED under (PB-3: Android may de-duplicate it to
/// "x (1).sbp"), which is the name the screen must tell the person.
#[tauri::command]
fn save_shared_sbp_to_downloads(
    wstate: State<'_, WizardStateMgr>,
    operator_id: i64,
    file_name: String,
) -> Result<String, String> {
    cmdlog::logged("save_shared_sbp_to_downloads", || {
    let shared = wstate
        .0
        .staging_dir
        .join(format!("{operator_id}.shared.sbp"));
    let name = sanitize_filename(&file_name);
    let name = if name.is_empty() {
        format!("daal-connection-{operator_id}.sbp")
    } else if name.ends_with(".sbp") {
        name
    } else {
        format!("{name}.sbp")
    };
    save_path_to_downloads(&shared.to_string_lossy(), &name)
    })
}

/// Save a per-recipient `.sbpx` (from a recipient row's sbpx_path) into the
/// phone's Downloads folder. Returns the name it was STORED under (PB-3),
/// which may differ from the one asked for.
#[tauri::command]
fn save_sbpx_to_downloads(sbpx_path: String, file_name: String) -> Result<String, String> {
    cmdlog::logged("save_sbpx_to_downloads", || {
    let name = sanitize_filename(&file_name);
    let name = if name.is_empty() {
        "daal-connection.sbpx".to_string()
    } else if name.ends_with(".sbpx") {
        name
    } else {
        format!("{name}.sbpx")
    };
    save_path_to_downloads(&sbpx_path, &name)
    })
}

/// FRP-14 Layer 3b.5: `share_invite_sbpx` — same shape as
/// `share_invite` but for the per-recipient `.sbpx` envelope.
/// Path is supplied directly from the recipient row's `sbpx_path`
/// field; this command stages a friendly-named copy and opens the
/// OS share-sheet (Android) / file manager (desktop).
#[tauri::command]
fn share_invite_sbpx(
    _app: tauri::AppHandle,
    wstate: State<'_, WizardStateMgr>,
    sbpx_path: String,
    friendly_name: String,
) -> Result<String, String> {
    cmdlog::logged("share_invite_sbpx", || {
    let canonical = std::path::PathBuf::from(&sbpx_path);
    if !canonical.exists() {
        return Err(format!("no .sbpx at {sbpx_path}"));
    }
    let safe = sanitize_filename(&friendly_name);
    let stem = if safe.is_empty() {
        "relaypack".to_string()
    } else {
        safe
    };
    let share_dir = wstate.0.staging_dir.join("share");
    std::fs::create_dir_all(&share_dir).map_err(|e| format!("mkdir share: {e}"))?;
    let dest = share_dir.join(format!("{stem}.sbpx"));
    std::fs::copy(&canonical, &dest).map_err(|e| format!("copy: {e}"))?;
    let path = dest.to_string_lossy().to_string();
    let chooser_title = "Send Daal relay pack".to_string();
    let mime = "application/octet-stream".to_string();

    #[cfg(target_os = "android")]
    {
        use jni::objects::JValue;
        let ctx = live_android_context().ok_or_else(|| "no Android activity right now".to_string())?;
        let vm = unsafe { jni::JavaVM::from_raw(ctx.vm().cast()) }
            .map_err(|e| format!("attach JavaVM: {e}"))?;
        let mut env = vm
            .attach_current_thread()
            .map_err(|e| format!("attach thread: {e}"))?;
        let class = crate::jni_class::app_class(&mut env, "org/daal/desktop/MainActivity")?;
        let j_path = env.new_string(&path).map_err(|e| format!("j_path: {e}"))?;
        let j_mime = env.new_string(&mime).map_err(|e| format!("j_mime: {e}"))?;
        let j_title = env
            .new_string(&chooser_title)
            .map_err(|e| format!("j_title: {e}"))?;
        let call_res: std::result::Result<(), String> = env
            .call_static_method(
                &class,
                "shareFile",
                "(Ljava/lang/String;Ljava/lang/String;Ljava/lang/String;)V",
                &[
                    JValue::Object(&j_path),
                    JValue::Object(&j_mime),
                    JValue::Object(&j_title),
                ],
            )
            .map(|_| ())
            .map_err(|e| format!("call shareFile: {e}"));
        drop(env);
        std::mem::forget(vm);
        call_res?;
        return Ok(path);
    }

    #[cfg(not(target_os = "android"))]
    {
        let _ = (mime, chooser_title);
        let p = std::path::PathBuf::from(&path);
        #[cfg(target_os = "macos")]
        let _ = std::process::Command::new("open").arg("-R").arg(&p).spawn();
        #[cfg(target_os = "windows")]
        let _ = std::process::Command::new("explorer")
            .arg(format!("/select,{}", p.display()))
            .spawn();
        #[cfg(all(unix, not(target_os = "macos")))]
        let _ = std::process::Command::new("xdg-open")
            .arg(p.parent().unwrap_or_else(|| std::path::Path::new(".")))
            .spawn();
        Ok(path)
    }
    })
}

/// Open a URL in the system's default browser as a separate app.
/// On Android this calls MainActivity.openInBrowser() via JNI.
/// On desktop it uses xdg-open / open / start.
#[tauri::command]
fn open_external_url(app: tauri::AppHandle, url: String) -> Result<(), String> {
    cmdlog::logged("open_external_url", || {
    use tauri::Url;
    let parsed = Url::parse(&url).map_err(|e| format!("invalid URL: {e}"))?;
    // Web pages only: every caller hands over an https address (store
    // pages, t.me/... links, account sites). Anything else (file:,
    // a custom scheme that starts a program) is refused here.
    if !matches!(parsed.scheme(), "https" | "http") {
        return Err("only web addresses can be opened".into());
    }

    #[cfg(target_os = "android")]
    {
        use tauri::Emitter;
        // We can't do JNI from here easily, so emit an event that
        // the webview JS picks up and calls window.open(). Actually,
        // let's use the opener plugin — it does work, Custom Tab is fine.
        app.opener()
            .open_url(&url, None::<&str>)
            .map_err(|e| format!("opener: {e}"))?;
        return Ok(());
    }

    #[cfg(not(target_os = "android"))]
    {
        let _ = app;
        // Windows: never `cmd /c start <url>`. cmd parses the line again,
        // so a `&` in a URL (every t.me/proxy?server=…&port=…) splits it
        // into a second command. url.dll takes the URL as one argument.
        // The URL handed on is the parsed one, re-serialised.
        let url = parsed.as_str();
        std::process::Command::new(if cfg!(target_os = "macos") {
            "open"
        } else if cfg!(target_os = "windows") {
            "rundll32"
        } else {
            "xdg-open"
        })
        .args(if cfg!(target_os = "windows") {
            vec!["url.dll,FileProtocolHandler", url]
        } else {
            vec![url]
        })
        .spawn()
        .map_err(|e| format!("open failed: {e}"))?;
        Ok(())
    }
    })
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    #[cfg(target_os = "android")]
    {
        android_logger::init_once(
            android_logger::Config::default().with_max_level(log::LevelFilter::Info),
        );
    }
    // Wave 10 (ACTIVITY-EXIT-KILLS-VPN): tao calls `run()` again, on a
    // new thread, every time an activity is created. The app built by
    // the first call keeps running when its activity is destroyed (the
    // exit is prevented below, in `.run(...)`), so a later call only
    // attaches a new page to it. See daal_desktop_core::ui_life.
    #[cfg(target_os = "android")]
    if matches!(ui_life::claim(&UI_STARTED), ui_life::UiStart::Again) {
        reattach_ui();
        return;
    }
    // The activity's directories, so a later ensureEngine from the VPN
    // service (which passes its own) agrees with this start.
    #[cfg(target_os = "android")]
    if APP_DIRS.get().is_none() {
        if let (Some(files), Some(cache)) = (android_app_dir("getFilesDir"), android_app_dir("getCacheDir")) {
            let _ = APP_DIRS.set((files, cache));
        }
    }
    // Desktop proxy mode (specs/desktop-proxy-mode-v1.md §3.4): before
    // anything else, the system proxy's owner takes its lock and puts
    // back a setting a crash left pointing at Daal. `--restore-proxy`
    // (the restore-at-login entry, an uninstaller) does only that: no
    // window, no engine.
    //
    // Desktop packaging spec D7: `--restore-proxy` first; then the
    // instance lock, so a second start (or `--quit`) hands its request
    // to the running Daal and exits here, never making a second owner
    // of the system proxy or a second engine on the same state; only
    // then the owner, the panic hook and the engine.
    #[cfg(desktop)]
    {
        shell::claim_instance(&default_state_dir());
        let _owner = daal_desktop_core::sysproxy::global(&default_state_dir());
        install_proxy_panic_hook();
    }
    // F17 / PA-26: the engine is loaded and started once per process.
    // Only the first `run()` of a process gets here (a later activity
    // only re-attaches a page, above), but the VPN service may have
    // started the engine already (DaalCoreBridge.ensureEngine, a process
    // started by Always-on, the boot receiver or the StayOn job); this
    // start then reuses that engine and its Core, the one carrying the
    // tunnel. See `ensure_engine`.
    //
    // `Engine::load` resolves ~50 symbols up front, so the usual way it
    // fails is not "no library" but "library older than this shell" —
    // `libdaalcore` is a build artifact and the one under `resources/`
    // is only as fresh as whoever last built it. A bare `.expect` turned
    // that into a black window and an unattributable panic, so name the
    // path and the missing symbol: the fix is always to rebuild the
    // engine (`go build -buildmode=c-shared -tags cshared,nofieldtest
    // ./cmd/libdaalcore` from `core/`; `nofieldtest` is the default of
    // every shipped build, specs/field-test-v1.md §9) into that directory.
    //
    // Desktop packaging spec D28: a load failure (no library, one an
    // antivirus quarantined, one older than this shell) no longer
    // panics, which in a Windows GUI program is a process that silently
    // never opens: the app opens with an engine that is not there and
    // says Daal did not start, the same path as an init failure below.
    let (engine, state_dir) = ensure_engine().unwrap_or_else(|e| {
        log::error!(
            "{e}\n\
             the engine library is missing, out of date or corrupt — rebuild it into that path with:\n\
             (cd core && CGO_ENABLED=1 go build -buildmode=c-shared -tags cshared,nofieldtest -o <path> ./cmd/libdaalcore)"
        );
        let dir = ENGINE.state_dir().unwrap_or_else(default_state_dir);
        (Engine::unloaded(e), dir)
    });
    // The engine failing to start must not take the app with it. This
    // was `.expect("engine init")`: with a route store the engine could
    // not open, the app died on every launch, and the only way out —
    // clearing the app's data — also destroys the publisher's operator
    // database, which lives in the same directory. The Go side now sets
    // a damaged store aside and starts clean by itself; whatever can
    // still fail here (a full disk, a directory that cannot be written)
    // leaves the app open, with every engine command answering
    // `engine_unavailable: …` (see `Engine::ensure_ready`: nothing
    // reaches the uninitialised library, which would abort the process)
    // and `engine_status` / `version_info` saying why. The publisher
    // side does not need the engine and keeps working. The next
    // ensure_engine (a Connect from the VPN service) tries init again.
    if let Some(why) = engine.unavailable_reason() {
        log::error!("engine did not start; the app stays open without it: {why}");
    }

    let app_state = AppState::new(engine, state_dir.clone());
    // Same rule for the operator database: a file that cannot be opened
    // is reported, never a crash on every launch — and never deleted or
    // replaced here, because it holds the publisher's relays and
    // recipients. Without it the wizard state is simply not managed:
    // each command that needs it is rejected by Tauri ("state not
    // managed…"), `engine_status` carries the reason, and connecting
    // through routes already imported is unaffected.
    let built = if wipe_unfinished_at_start() {
        // A wipe that was cut off could not be finished: nothing of the
        // operator database the person asked to be gone is opened.
        Err("an interrupted wipe could not be finished".to_string())
    } else {
        build_wizard_ctx(&state_dir)
    };
    let (wizard_ctx, publisher_store_error) = match built {
        Ok(ctx) => (Some(ctx), None),
        Err(e) => {
            log::error!("operator database did not open; publisher features are off: {}", cmdlog::scrub(&e));
            (None, Some(e))
        }
    };
    let recipient_registry = recipient::SessionRegistry::default();

    let mut builder = tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_daal_platform::init())
        .manage(app_state)
        .manage(StartupProblems {
            publisher_store_error,
        })
        .manage(RecipientStateMgr(recipient_registry));
    if let Some(ctx) = wizard_ctx {
        builder = builder.manage(WizardStateMgr(ctx));
    }
    // Close hides the window (or minimizes it with no tray); it never
    // ends the app (desktop packaging spec M1.1).
    #[cfg(desktop)]
    {
        builder = builder.on_window_event(shell::on_window_event);
    }
    builder
        .invoke_handler(tauri::generate_handler![
            version_info,
            engine_status,
            wipe_webview_done,
            preview_bundle,
            import_sbp,
            // Wave 4 Step 11: the same import, taking pasted text.
            import_sbp_bytes,
            resolve_trust_prompt,
            connect,
            disconnect,
            diagnostics_explain,
            export_diagnostics,
            set_mode,
            network_changed,
            set_allow_bulk_capable,
            pointer_rotation_status,
            subscription_add,
            subscription_refresh,
            subscription_remove,
            route_delete,
            publisher_delete,
            subscription_list,
            heartbeat_tick,
            wizard_store_cloud_token,
            wizard_saved_cloud_token,
            wizard_reuse_cloud_token,
            wizard_hosting_account_connect,
            wizard_hosting_account_status,
            wizard_hosting_account_disconnect,
            wizard_list_existing_servers,
            wizard_list_server_types,
            wizard_list_server_types_for,
            wizard_account_audit,
            wizard_pricing_lookup,
            wizard_select_profile,
            wizard_publisher_keygen,
            wizard_publisher_keyimport,
            wizard_publisher_check_words,
            wizard_finalize_pre_provision,
            wizard_list_operators,
            wizard_get_operator_state,
            wizard_cancel_and_cleanup,
            wizard_provision_cancel,
            wizard_relay_destroy,
            wizard_setup_recovery,
            wizard_setup_remove_server,
            wizard_release_address,
            wizard_release_kept_address,
            wizard_account_cleanup,
            wizard_servers_overview,
            wizard_server_delete,
            wizard_discard_empty_draft,
            wizard_servers_reminder,
            wizard_servers_reminder_seen,
            wizard_renew_everyone,
            wizard_refile_people,
            wizard_refile_removals,
            wizard_test_relay_status,
            wizard_test_relay_set,
            wizard_report_open,
            wizard_report_inbox_status,
            wizard_report_inbox_script,
            wizard_report_inbox_connect,
            wizard_report_inbox_disconnect,
            wizard_report_inbox_fetch,
            wizard_report_inbox_list,
            wizard_report_inbox_get,
            wizard_report_inbox_delete,
            wizard_report_open_text,
            wizard_fieldtest_testers,
            wizard_fieldtest_tester_set,
            wizard_relay_health,
            wizard_set_hello_name,
            wizard_restore_unsettled,
            wizard_restore_answer,
            wizard_relay_only_revoke,
            platform_secure_screen,
            platform_open_vpn_settings,
            platform_open_battery_settings,
            platform_clipboard_read,
            platform_clipboard_write,
            wizard_provision_run,
            wizard_sign_relaypack,
            wizard_qr_render,
            wizard_copy_pasteable,
            // FRP-8 CDN-front surface
            wizard_store_cloudflare_token,
            wizard_provision_cdn_front,
            wizard_list_cdn_fronts,
            wizard_verify_cdn_posture,
            // Optional add-ons (X2): the ledger, then one block per add-on
            wizard_addons_list,
            wizard_addon_remove,
            wizard_addon_standby_price,
            wizard_addon_standby_add,
            wizard_addon_standby_promote,
            wizard_addon_standby_key,
            wizard_addon_cdn_set_token,
            wizard_addon_cdn_connect,
            wizard_addon_cdn_account,
            wizard_addon_cdn_disconnect,
            wizard_addon_cdn_build,
            wizard_addon_cdn_posture,
            wizard_addon_cdn_set_plain_fallback,
            wizard_google_account,
            wizard_google_account_script,
            wizard_google_account_attach,
            wizard_google_account_sign_in,
            wizard_google_account_disconnect,
            wizard_addon_google_on,
            wizard_addon_google_check,
            wizard_github_account,
            wizard_github_connect,
            wizard_github_disconnect,
            wizard_addon_gittag_on,
            wizard_addon_dnsnote_on,
            wizard_notes_tick,
            // FRP-7 rotation surface
            wizard_rotate_recommend,
            wizard_rotate_execute,
            wizard_rotate_revert,
            wizard_rotate_history,
            // Wave 3 Step 8: freshness (remote pack replacement)
            wizard_freshness_status,
            wizard_freshness_add_endpoint,
            wizard_freshness_delete_endpoint,
            wizard_freshness_set_pack_url,
            wizard_freshness_publish,
            // FRP-7.5 sub-key rotation surface
            wizard_subkey_rotate,
            wizard_subkey_active,
            wizard_subkey_history,
            // FRP-14 per-recipient surface
            wizard_recipient_provision,
            wizard_recipient_repack_sbpx,
            wizard_recipient_share_links,
            wizard_recipient_revoke,
            wizard_recipient_list,
            wizard_recipient_list_remote,
            wizard_recipient_delete,
            wizard_produce_shared_sbp,
            // Wave 3 Step 7: in-place relay healing. Two verbs, two
            // blast radii — never one combined "rotate everything".
            wizard_rotate_credentials,
            wizard_rotate_tls,
            // Publisher custody: status, one-time PIN migration, recovery
            publisher_custody_status,
            publisher_backup_status,
            publisher_backup_words_new,
            publisher_backup_words_confirm,
            publisher_backup_words_check,
            publisher_backup_make,
            publisher_backup_inspect,
            publisher_backup_open,
            publisher_backup_restore,
            publisher_backup_finish_restore,
            publisher_backup_dismiss_notice,
            publisher_backup_confirm_shared,
            publisher_replace_hosting_key,
            publisher_migrate_from_pin,
            publisher_custody_unlock,
            publisher_save_recovery_key,
            // Relay identity, artifacts, helper IP
            wizard_set_operator_nickname,
            wizard_list_artifacts,
            wizard_get_helper_ip,
            wizard_set_helper_ip,
            // FRP-14 Layer 3c: recipient-side identity
            recipient_identity_get_or_create,
            recipient_identity_get,
            // Device Custody v1 status + session unlock/lock
            device_custody_level,
            device_custody_is_unlocked,
            device_custody_unlock,
            device_custody_lock,
            // Device Custody B4: rotate + history + events
            device_custody_rotate,
            device_custody_history,
            device_custody_events,
            // FRP-14 Layer 3d: recipient-side .sbpx import
            recipient_sbpx_sniff,
            stage_picked_file,
            recipient_import_sbpx,
            // FRP-6 recipient surface
            recipient_qr_session_new,
            recipient_qr_feed_frame,
            recipient_qr_status,
            recipient_qr_cancel,
            recipient_qr_finalize,
            relaypack_refresh,
            set_auto_scope,
            recipient_standby_key,
            survey_routes,
            // Network test (field probe v2)
            field_probe_start,
            field_probe_share,
            field_probe_status,
            field_probe_cancel,
            field_probe_discard,
            // Field test (specs/field-test-v1.md §11.4)
            fieldtest_status,
            fieldtest_report,
            // D-2.1 display-summary surface
            connect_auto,
            proxy_status,
            // Desktop packaging spec M1.2 / M1.4.
            set_shell_locale,
            autostart_status,
            autostart_set,
            route_summary,
            available_routes,
            throughput_snapshot,
            panic_wipe,
            // v0.2.x — full plumbing pass
            apply_cooldown,
            lifecycle_event,
            probe_udp,
            probe_dns,
            probe_tcp443,
            scheduler_status,
            scheduler_tick,
            stats_redacted,
            set_route_budget,
            set_auto_promotion,
            set_experimental_families_enabled,
            bootstrap_status,
            uri_detect,
            uri_import,
            loaded_wasm_modules,
            wasm_kill_switch_pubkey,
            open_external_url,
            share_invite,
            share_invite_sbpx,
            save_shared_sbp_to_downloads,
            save_sbpx_to_downloads,
            wizard_get_sbp_path,
            // UI spec G.1 / G.2: files handed to the app, text share sheet.
            opened::take_opened_file,
            opened::release_opened_file,
            opened::share_text,
        ])
        .setup(|app| {
            // A later activity re-attaches its page to this app
            // (reattach_ui); it finds the app here.
            let _ = UI_APP.set(app.handle().clone());

            // "Open with Daal": remember the handle for the
            // daal://opened-file event and clear files an earlier run
            // staged for a page that is gone.
            opened::install(app.handle());

            // Desktop proxy mode: the watcher that sets the system proxy
            // once a route carries and puts it back when nothing does
            // (§4.3); and on Linux, SIGTERM / SIGINT / SIGHUP (logout,
            // `kill`) end the app through its normal exit, which puts
            // the system proxy back (§3.4).
            //
            // Desktop packaging spec M1: the tray, the watcher (which
            // also redraws the tray), the control channel, the window
            // (none at a `--hidden` start), the start-at-login entry and
            // launchers, then the reconnect replay. See shell::setup.
            #[cfg(desktop)]
            {
                shell::setup(app.handle());
                #[cfg(target_os = "linux")]
                install_exit_signals(app.handle());
            }

            // Reap plaintext left in staging by a crash mid-import.
            // `recipient_sbpx::sweep_stale` has claimed since FRP-14
            // that it is "called at app launch"; nothing called it, so
            // an interrupted `.sbpx` import left a decrypted bundle on
            // disk indefinitely. Step 11 adds a second such directory
            // (`<staging>/paste/`), so both are swept here — 10
            // minutes, the window the sbpx doc already specified.
            {
                // try_state: the wizard state is absent when the
                // operator database did not open (see run()).
                if let Some(wstate) = app.try_state::<WizardStateMgr>() {
                    let now = (wstate.0.clock)();
                    let _ = daal_wizard::recipient_sbpx::sweep_stale(&wstate.0, 600);
                    // A setup killed mid-run never gets to delete the
                    // 0600 file its cloud token was handed in. The
                    // child reads it once, at start, so 15 minutes is
                    // far past any live child's need for it.
                    let _ = daal_wizard::cli_bridge::sweep_stale_token_files(
                        &std::env::temp_dir(),
                        now,
                        15 * 60,
                    );
                    let _ = daal_wizard::recipient_paste::sweep_stale_pastes(
                        &wstate.0.staging_dir,
                        now,
                        600,
                    );
                }
            }

            // Gap 4-recipient: drive scheduler.Tick on a ~60 s
            // background timer so per-row ProfileUpdateMin cadence
            // actually fires while the GUI is running. The engine's
            // scheduler.Plan respects the persisted "last good
            // refresh" stamps, so this is safe to call frequently —
            // most ticks will be no-ops. Errors are swallowed; the
            // UI's manual ↻ on the Subscriptions panel is the
            // fallback.
            {
                let app_handle = app.handle().clone();
                std::thread::spawn(move || {
                    // Small initial delay so the GUI has time to call
                    // engine_init before our first tick.
                    std::thread::sleep(std::time::Duration::from_secs(5));
                    loop {
                        let state: State<AppState> = app_handle.state();
                        let _ = cmd::scheduler_tick(&state);
                        std::thread::sleep(std::time::Duration::from_secs(60));
                    }
                });
            }

            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("error while building tauri application")
        .run(|app, event| {
            // Wave 10 (ACTIVITY-EXIT-KILLS-VPN). On Android the window is
            // the activity: when the activity is destroyed (Recents swipe,
            // "Don't keep activities", a low-RAM reclaim, Back on the root
            // activity) Tauri asks to exit with no code, and tao would
            // then call std::process::exit(0), taking the VPN service,
            // the engine and the tunnel with it. The process stays; a new
            // activity re-attaches a page (reattach_ui). An explicit exit
            // (a code) still exits; off Android nothing changes.
            // Desktop: quitting (the window closed, Quit, a signal) puts
            // the system proxy back and stops the connection, now: tao
            // calls process::exit after `Exit`, so no destructor runs.
            #[cfg(desktop)]
            if matches!(event, tauri::RunEvent::Exit)
                || matches!(&event, tauri::RunEvent::ExitRequested { code, .. }
                    if !ui_life::keep_running(false, *code))
            {
                disconnect_for_exit(app);
            }
            if let tauri::RunEvent::ExitRequested { code, api, .. } = &event {
                if ui_life::keep_running(cfg!(target_os = "android"), *code) {
                    api.prevent_exit();
                    // A passphrase custody session used to end with the
                    // process; it still ends with the screen. A no-op for
                    // the os_keystore and hardware levels.
                    if let Some(w) = app.try_state::<WizardStateMgr>() {
                        w.0.custody.lock();
                    }
                    log::info!("activity gone: the app keeps running (VPN service, engine)");
                }
            }
        });
}

/// Quit on desktop: the disconnect path (system proxy back first), once.
#[cfg(desktop)]
pub(crate) fn disconnect_for_exit(app: &AppHandle) {
    static DONE: std::sync::Once = std::sync::Once::new();
    DONE.call_once(|| {
        if let Some(state) = app.try_state::<AppState>() {
            if let Err(e) = cmd::disconnect(&state) {
                log::info!("quit: disconnect: {}", cmdlog::scrub(&e.to_string()));
            }
        }
    });
}

/// A panic in the shell: put the system proxy back (best effort; a panic
/// while its owner is busy leaves it to the marker check at the next
/// start). A Go panic inside the engine ends the process without this.
#[cfg(desktop)]
fn install_proxy_panic_hook() {
    let previous = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        if let Some(o) = daal_desktop_core::sysproxy::installed() {
            o.restore_on_panic();
        }
        previous(info);
    }));
}

/// Linux: SIGTERM, SIGINT and SIGHUP handled on the GTK main loop (glib
/// adds them as sources on the main context), each ending the app
/// through `AppHandle::exit`, whose `Exit` event takes the disconnect
/// path. No signal thread: blocking the signals would have to happen
/// before Tauri, tokio, GTK and the Go runtime start theirs.
#[cfg(all(desktop, target_os = "linux"))]
fn install_exit_signals(app: &AppHandle) {
    // Linux's numbers (every architecture): SIGHUP 1, SIGINT 2, SIGTERM 15.
    for signum in [1, 2, 15] {
        let handle = app.clone();
        glib::source::unix_signal_add_local(signum, move || {
            log::info!("signal {signum}: quitting");
            handle.exit(0);
            glib::ControlFlow::Break
        });
    }
}

/// Set by the first `run()` of the process (Android: tao calls `run()`
/// once per activity created; see `ui_life::claim`).
#[cfg_attr(not(target_os = "android"), allow(dead_code))]
static UI_STARTED: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

/// The running app, kept by its setup for a later activity's page.
static UI_APP: std::sync::OnceLock<AppHandle> = std::sync::OnceLock::new();

/// Bumped by each later activity's reattach_ui (wave 12, REOPEN-BLANK):
/// a page build posted for an older activity builds nothing.
#[cfg_attr(not(target_os = "android"), allow(dead_code))]
static PAGE_GEN: std::sync::atomic::AtomicU64 = std::sync::atomic::AtomicU64::new(0);

/// A later activity on Android (wave 10): the app built by the first
/// `run()` is still running, with the engine, the VPN service, the
/// scheduler thread and the opened-file handle it set up. Nothing of
/// that is started again; only the page is: the same `main` window
/// Tauri's own setup builds from the config, once the old one is gone.
///
/// Runs on the thread tao started for the new activity, and returns.
/// The new activity's Android plugins were loaded by MainActivity
/// (tools/patch-android-mainactivity.sh, reloadPlugins) before this
/// window's web view exists, so they receive it. A failure leaves a
/// blank page and logs why; it never touches the tunnel.
///
/// Wave 12 (REOPEN-BLANK): the posted build is checked, when it runs,
/// against the newest activity (`PAGE_GEN`): one posted for an older
/// activity builds nothing, so it can no longer take the label `main`
/// from the newer activity's own build. After posting, this thread waits
/// up to 2 s for the build to run, wakes the event loop once more if it
/// has not, and waits up to 8 s more, logging the outcome. That holds
/// tao's per-activity thread (never the UI thread or the event loop) for
/// at most 10 s more; it then ends. A `main` window left by a destroyed
/// activity is never closed from here: any web view call against a dead
/// activity goes through wry's main pipe, which unwraps a timed-out
/// reply, and a panic on the event loop would take the tunnel with it.
///
/// That can happen. `PAGE_GEN` counts activities created, not destroyed:
/// if this activity is itself destroyed while this thread waits for the
/// old window (Back on the root activity, a quick reopen, then Home with
/// "Don't keep activities"), its destroy is what ends the old window, and
/// the build then runs for an activity that is gone. wry keeps the web
/// view's creation until the next activity registers its pipe, so the
/// page shows there, but that activity's reattach_ui waits 30 s for a
/// window that never goes and logs "the old window is still there".
///
/// The two waits measure the event loop, not only a lost wake: a
/// non-async command runs on the event loop, so a slow one (a probe, a
/// refresh) also keeps the build waiting. The lines say "busy or a lost
/// wake"; a lost wake alone is what tao's D-T3 fixed.
#[cfg_attr(not(target_os = "android"), allow(dead_code))]
fn reattach_ui() {
    use std::sync::atomic::Ordering;
    use std::time::Duration;
    let gen = PAGE_GEN.fetch_add(1, Ordering::SeqCst) + 1;
    let Some(app) = ui_life::wait_for(&UI_APP, Duration::from_secs(20), Duration::from_millis(50)) else {
        log::error!("activity re-created: the app never finished starting");
        return;
    };
    // The old activity's destroy reaches the event loop on its own
    // thread; its window must be gone before one with the same label
    // can be built. Android may create this activity before it destroys
    // a finishing old one, and that destroy can come as late as its
    // idle timeout (about 10 s); the vendored tao still sends its
    // Destroy (vendor/tao-0.34.8/PATCHES.md, D-T2), so wait past that.
    // This runs on tao's thread for the new activity, never the UI thread.
    if !ui_life::wait_until(
        || app.get_webview_window("main").is_none(),
        Duration::from_secs(30),
        Duration::from_millis(50),
    ) {
        log::error!("activity re-created: the old window is still there");
        return;
    }
    let Some(cfg) = app.config().app.windows.iter().find(|w| w.label == "main").cloned() else {
        log::error!("activity re-created: no main window in the config");
        return;
    };
    if PAGE_GEN.load(Ordering::SeqCst) != gen {
        log::info!("activity re-created: a newer activity attaches the page");
        return;
    }
    let (tx, rx) = std::sync::mpsc::sync_channel::<ui_life::PageBuild>(1);
    let h = app.clone();
    let sent = app.run_on_main_thread(move || {
        let step = ui_life::page_build(
            gen,
            PAGE_GEN.load(Ordering::SeqCst),
            h.get_webview_window("main").is_some(),
        );
        match step {
            ui_life::PageBuild::Build => {
                match tauri::WebviewWindowBuilder::from_config(&h, &cfg).and_then(|b| b.build()) {
                    Ok(_) => log::info!("activity re-created: page attached to the running app"),
                    Err(e) => log::error!("activity re-created: window failed: {e}"),
                }
            }
            ui_life::PageBuild::Stale => {
                log::info!("activity re-created: an older activity's page build skipped")
            }
            ui_life::PageBuild::Present => {
                log::info!("activity re-created: the page is already attached")
            }
        }
        // Never blocks the event loop; ignored once reattach_ui stopped waiting.
        let _ = tx.try_send(step);
    });
    if let Err(e) = sent {
        log::error!("activity re-created: could not reach the event loop: {e}");
        return;
    }
    match ui_life::await_page(
        |t| rx.recv_timeout(t).is_ok(),
        || {
            let _ = app.run_on_main_thread(|| {});
        },
        Duration::from_secs(2),
        Duration::from_secs(8),
    ) {
        ui_life::PageWait::Ran => {}
        ui_life::PageWait::RanAfterRewake => {
            log::warn!("activity re-created: the event loop ran the page build only after 2 s and a second wake (busy, or a lost wake)")
        }
        ui_life::PageWait::NeverRan => {
            log::error!("activity re-created: the event loop did not run the page build within 10 s (busy, or a lost wake)")
        }
    }
}

// ----------------------------------------------------------------------
// Phase 45 — Android JNI bridge.
//
// The Kotlin object `org.daal.desktop.platform.DaalCoreBridge` declares
// six `external` methods that the in-process engine ABI surfaces
// through libdaalcore.so:
//
//   setTunFd(fd: Int): Int
//   clearTunFd(): Int
//   registerProtectCallback(): Int
//   setRoute(routeId: String): Int
//   clearRoute(): Int
//   setTunnelRefresh(enabled: Boolean): Int
//   schedulerTick(): Int
//   ensureEngine(filesDir: String, cacheDir: String): Int
//   engineState(): String?
//   routePrecheck(routeId: String): String?
//   connectAuto(): String?
//   networkFacts(kind: String, id: String, validated: Int, metered: Int): Int
//   fieldProbeCancel(reason: String): Int
//   workInFlight(): Int
//   fieldTestStatus(): String?
//   fieldTestEvent(json: String): Int
//
// We implement each as `Java_org_daal_desktop_platform_DaalCoreBridge_<name>`
// (Kotlin's class-mangling rule for object companions), reach the
// engine through ENGINE (a BootCell filled by the activity's run() or by
// ensureEngine from the VPN service), and translate the result into a
// JNI-friendly jint.
//
// The protect callback installs a C trampoline that, when called by
// the engine driver, takes the fd, uses the JavaVM cached when Java
// called in (never ndk_context, which is gone once the activity is
// destroyed), and calls `DaalCoreBridge.invokeProtect(fd: Int): Boolean`
// — which routes to `VpnService.protect()` because DaalVpnService set
// `DaalCoreBridge.protectImpl = { fd -> protect(fd) }` before any
// upstream socket existed.

/// The one engine of this process (F17): loaded and started by
/// whichever comes first, the activity's `run()` or the VPN service's
/// `DaalCoreBridge.ensureEngine`, and read lock-free by every JNI call.
static ENGINE: daal_desktop_core::engine_boot::BootCell<Engine> = daal_desktop_core::engine_boot::BootCell::new();

/// Load the engine library and start the engine, unless this process
/// has already (see `daal_desktop_core::engine_boot::BootCell`). The
/// state directory is chosen once, on the first call. A load error is
/// returned and tried again by the next caller; an init error is
/// logged and leaves the engine loaded but not ready (its
/// `unavailable_reason` says why).
fn ensure_engine() -> Result<(Arc<Engine>, PathBuf), String> {
    ENGINE.ensure(
        || {
            #[cfg(target_os = "android")]
            ensure_android_temp_dir();
            let dir = default_state_dir();
            // Before anything of the state is loaded (PANIC-WIPE-CRASH).
            finish_interrupted_wipe(&dir);
            dir
        },
        |dir: &std::path::Path| {
            let lib_path = locate_engine_lib(&dir.to_path_buf()).ok_or_else(|| {
                "could not find libdaalcore — set $DAAL_ENGINE_LIB or install the engine library".to_string()
            })?;
            Engine::load(&lib_path).map_err(|e| format!("engine load failed for {}: {e}", lib_path.display()))
        },
    )
}

#[cfg(target_os = "android")]
mod jni_bridge {
    use std::ffi::c_int;
    use std::sync::Arc;

    use jni::objects::{JClass, JString};
    use jni::sys::{jboolean, jint, jstring};
    use jni::JNIEnv;

    use daal_desktop_core::engine::Engine;

    fn engine() -> Option<Arc<Engine>> {
        super::ENGINE.get()
    }

    /// DaalCoreBridge, resolved on a Java thread (see protect_trampoline).
    static BRIDGE_CLASS: std::sync::OnceLock<jni::objects::GlobalRef> = std::sync::OnceLock::new();

    /// The JavaVM, cached the first time Java calls in
    /// (registerProtectCallback, ensureEngine). protect_trampoline used
    /// to read it from ndk_context, which tao releases when the activity
    /// is destroyed: `android_context()` then panics, and a panic in an
    /// `extern "C"` fn aborts the process with the tunnel up (F17; Back
    /// on Android below 12 finishes the activity while the service
    /// keeps the tunnel).
    static JVM: std::sync::OnceLock<jni::JavaVM> = std::sync::OnceLock::new();

    /// Keep the JavaVM and the DaalCoreBridge class from a Java thread.
    ///
    /// `receiver` is what JNI passed as the second argument. DaalCoreBridge
    /// is a Kotlin `object` whose `external fun`s are not `@JvmStatic`, so
    /// that is the singleton INSTANCE, not the class, even though the
    /// signatures below name it `JClass`. Caching the instance and calling
    /// GetStaticMethodID on it made ART read an object as a Class and abort
    /// the process (2026-12-13, the network test on the Sony: "Primitive
    /// char conversion on invalid type"). So resolve the receiver to its
    /// class here, and keep a class as it is should a method ever become
    /// `@JvmStatic`. Never leave an exception pending.
    fn remember_java(env: &mut JNIEnv, receiver: &JClass) {
        if JVM.get().is_none() {
            if let Ok(vm) = env.get_java_vm() {
                let _ = JVM.set(vm);
            }
        }
        if BRIDGE_CLASS.get().is_some() {
            return;
        }
        let is_class = match env.is_instance_of(receiver, "java/lang/Class") {
            Ok(b) => b,
            Err(_) => {
                let _ = env.exception_clear();
                return;
            }
        };
        let g = if is_class {
            env.new_global_ref(receiver)
        } else {
            match env.get_object_class(receiver) {
                Ok(c) => env.new_global_ref(&c),
                Err(e) => Err(e),
            }
        };
        match g {
            Ok(g) => {
                let _ = BRIDGE_CLASS.set(g);
            }
            Err(_) => {
                let _ = env.exception_clear();
            }
        }
    }

    /// Engine driver's protect trampoline. The signature matches the
    /// `int (*)(int fd)` contract documented on
    /// engine_register_protect_callback: returns non-zero on success,
    /// zero on failure.
    extern "C" fn protect_trampoline(fd: c_int) -> c_int {
        use jni::objects::JValue;
        let Some(vm) = JVM.get() else { return 0 };
        let result = (|| -> Result<bool, jni::errors::Error> {
            let mut env = vm.attach_current_thread()?;
            // This runs on threads the Go engine made (sing-box dials, the
            // network test's probes). FindClass there searches only the
            // system class loader and misses app classes, and a pending
            // ClassNotFoundException at detach kills the app. So use the
            // class cached when Java registered the callback, and never
            // leave an exception pending. Without it there is no protect.
            let Some(g) = BRIDGE_CLASS.get() else { return Ok(false) };
            let class = <&JClass>::from(g.as_obj());
            let r = env.call_static_method(class, "invokeProtect", "(I)Z", &[JValue::Int(fd)]);
            if r.is_err() {
                let _ = env.exception_clear();
            }
            r?.z()
        })();
        if result.unwrap_or(false) {
            1
        } else {
            0
        }
    }

    /// F17: load and start the engine from Kotlin, with or without the
    /// activity (the VPN service started by Android after a kill, at
    /// boot, by Always-on VPN or by the watchdog job). `files_dir` and
    /// `cache_dir` are the app context's getFilesDir / getCacheDir: a
    /// process with no activity has no ndk_context to ask. Blocking (it
    /// may open the route store); call it off the main thread.
    ///
    /// Returns 0 = ready, 1 = loaded but not started (init failed; the
    /// next call tries again), -1 = the library cannot be loaded. The
    /// log carries the code only, never a path.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_ensureEngine<'local>(
        mut env: JNIEnv<'local>,
        class: JClass<'local>,
        files_dir: JString<'local>,
        cache_dir: JString<'local>,
    ) -> jint {
        remember_java(&mut env, &class);
        android_logger::init_once(
            android_logger::Config::default().with_max_level(log::LevelFilter::Info),
        );
        let files: Option<String> = env.get_string(&files_dir).ok().map(Into::into);
        let cache: Option<String> = env.get_string(&cache_dir).ok().map(Into::into);
        if let (Some(f), Some(c)) = (files, cache) {
            if !f.is_empty() && !c.is_empty() {
                // A later, different pair is ignored: the first wins.
                let _ = super::APP_DIRS.set((std::path::PathBuf::from(f), std::path::PathBuf::from(c)));
            }
        }
        let r = std::panic::catch_unwind(super::ensure_engine)
            .unwrap_or_else(|_| Err("the engine start panicked".to_string()));
        let code = daal_desktop_core::engine_boot::boot_code(&r);
        log::info!("DaalCoreBridge.ensureEngine: rc={code}");
        code
    }

    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_setTunFd<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
        fd: jint,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        match eng.set_tun_fd(fd as c_int) {
            Ok(_) => 0,
            Err(e) => {
                log::error!("DaalCoreBridge.setTunFd failed: {e}");
                -1
            }
        }
    }

    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_clearTunFd<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        match eng.clear_tun_fd() {
            Ok(_) => 0,
            Err(e) => {
                log::warn!("DaalCoreBridge.clearTunFd failed: {e}");
                -1
            }
        }
    }

    /// `workInFlight()`: how many publisher operations run now (a relay
    /// build, a move, a give-back...; `daal_desktop_core::ui_life::work`).
    /// MainActivity's PageGuard reads it before it ends a process whose
    /// page can no longer attach: ending one mid-run can leave a paid
    /// server behind. Never fails; no engine needed.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_workInFlight<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jint {
        jint::try_from(daal_desktop_core::ui_life::work_in_flight()).unwrap_or(jint::MAX)
    }

    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_registerProtectCallback<'local>(
        mut env: JNIEnv<'local>,
        class: JClass<'local>,
    ) -> jint {
        // Called from a Java thread, where the class is resolvable: keep a
        // global reference and the JavaVM for protect_trampoline's
        // engine-made threads.
        remember_java(&mut env, &class);
        let Some(eng) = engine() else { return -1 };
        let ptr = protect_trampoline as *const () as usize;
        match eng.register_protect_callback(ptr) {
            Ok(_) => 0,
            Err(e) => {
                log::error!("DaalCoreBridge.registerProtectCallback failed: {e}");
                -1
            }
        }
    }

    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_setRoute<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        route_id: JString<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        let s: String = match env.get_string(&route_id) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        match eng.set_route(&s) {
            Ok(_) => 0,
            Err(e) => {
                // Surface the engine's reason — DaalVpnService otherwise
                // only sees the -1 and logs a bare "tearing down".
                log::error!("DaalCoreBridge.setRoute({s}) failed: {e}");
                -1
            }
        }
    }

    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_clearRoute<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        match eng.clear_route() {
            Ok(_) => 0,
            Err(e) => {
                log::warn!("DaalCoreBridge.clearRoute failed: {e}");
                -1
            }
        }
    }

    /// What the engine says about the connection right now, for the
    /// VPN service's decision after a `setRoute` that did not return 0:
    /// is the route that was connected before still carrying traffic
    /// (the new one was refused and nothing was touched), or did the
    /// engine let go of it (the new one was started and failed)?
    ///
    /// Returns a small JSON object, or null when the engine cannot be
    /// asked (not loaded, not started, export failed):
    ///
    ///   {"active_route": "<id>" | "" | null,
    ///    "route_check": "...", "route_check_category": "...",
    ///    "connect_refused": "...", "connect_refused_route": "..."}
    ///
    /// `active_route` is read from the engine's MEMORY (the
    /// export_diagnostics field of that name), never from the route
    /// store, so a store that cannot be read does not make a connected
    /// route look disconnected. It is null — not "" — when the engine
    /// is too old to report the field: "unknown" and "nothing is
    /// connected" lead to different decisions in SwitchPolicy.
    ///
    /// Only ids and closed codes cross: no endpoint, no credential.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_engineState<'local>(
        env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jstring {
        let null = std::ptr::null_mut();
        let Some(eng) = engine() else { return null };
        let blob = match eng.export_diagnostics() {
            Ok(b) => b,
            Err(e) => {
                log::warn!("DaalCoreBridge.engineState: diagnostics unavailable: {e}");
                return null;
            }
        };
        let Some(state) = daal_desktop_core::engine::connection_state_json(&blob) else {
            log::warn!("DaalCoreBridge.engineState: diagnostics were not a JSON object");
            return null;
        };
        match env.new_string(state) {
            Ok(s) => s.into_raw(),
            Err(_) => null,
        }
    }

    /// `engine_route_precheck`: would `setRoute(routeId)` be refused
    /// right now? Starts and stops nothing. Returns the engine's JSON
    /// (`{"route_id","refused":"" | code,"active_route"}`), or null when
    /// the engine cannot be asked or predates the call — the caller
    /// then attempts the route and reads the outcome from engineState.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_routePrecheck<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        route_id: JString<'local>,
    ) -> jstring {
        let null = std::ptr::null_mut();
        let Some(eng) = engine() else { return null };
        let s: String = match env.get_string(&route_id) {
            Ok(s) => s.into(),
            Err(_) => return null,
        };
        match eng.route_precheck(&s) {
            Ok(Some(body)) => match env.new_string(body) {
                Ok(j) => j.into_raw(),
                Err(_) => null,
            },
            Ok(None) => null,
            Err(e) => {
                log::warn!("DaalCoreBridge.routePrecheck({s}) failed: {e}");
                null
            }
        }
    }

    /// `engine_connect_auto`: the engine picks among every usable
    /// route, tries them in order and keeps the first that carries.
    /// BLOCKS like `setRoute` (longer: one connection check per route
    /// tried); `clearRoute` abandons it.
    ///
    /// Returns a small JSON object — NOT the engine's whole answer —
    ///
    ///   {"connected": bool, "route_id": "<id>" | "",
    ///    "verdict": "<closed code>" | "", "tried": n, "candidates": n}
    ///
    /// or null when the engine cannot be asked (not loaded, not started,
    /// the call failed) or this library has no such call. Ids, closed
    /// codes and counts only cross to the JVM; the list of what was
    /// tried stays in the engine's diagnostics, where the page reads it.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_connectAuto<'local>(
        env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jstring {
        let null = std::ptr::null_mut();
        let Some(eng) = engine() else { return null };
        let body = match eng.connect_auto() {
            Ok(Some(body)) => body,
            Ok(None) => {
                log::warn!("DaalCoreBridge.connectAuto: this engine library has no automatic connect");
                return null;
            }
            Err(e) => {
                // The scrubbed text: an engine error can quote a dial
                // failure, and no address goes to logcat.
                log::error!(
                    "DaalCoreBridge.connectAuto failed: {}",
                    daal_desktop_core::cmdlog::scrub(&e.to_string())
                );
                return null;
            }
        };
        let Some(summary) = daal_desktop_core::engine::connect_auto_summary_json(&body) else {
            log::warn!("DaalCoreBridge.connectAuto: the engine's answer was not a JSON object");
            return null;
        };
        match env.new_string(summary) {
            Ok(s) => s.into_raw(),
            Err(_) => null,
        }
    }

    /// What the phone knows about the network under the tunnel
    /// (DaalVpnService's ConnectivityManager callback): `kind` (wifi /
    /// cellular / ethernet / other / none), an opaque per-network `id`,
    /// and whether the system calls the network validated and metered
    /// (1 / 0 / -1 unknown).
    ///
    /// Goes to `engine_network_facts`; with an engine library that has
    /// no such call, the kind alone goes to `engine_network_changed`
    /// (see `daal_desktop_core::engine::report_network`). Returns 0 =
    /// all four facts delivered, 1 = the kind alone, 2 = that older
    /// engine has no word for these facts and was told nothing, -1 =
    /// the engine cannot be asked or the call failed.
    ///
    /// The log line carries the kind, the two flags and the code. The
    /// id is never logged; an engine error is scrubbed before it is.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_networkFacts<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        kind: JString<'local>,
        id: JString<'local>,
        validated: jint,
        metered: jint,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        let kind: String = match env.get_string(&kind) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        let id: String = match env.get_string(&id) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        match daal_desktop_core::engine::report_network(&eng, &kind, &id, validated, metered) {
            Ok(report) => report.code(),
            Err(e) => {
                let kind = if daal_desktop_core::engine::NETWORK_KINDS.contains(&kind.as_str()) {
                    kind.as_str()
                } else {
                    "invalid"
                };
                log::warn!(
                    "DaalCoreBridge.networkFacts(kind={kind} validated={validated} metered={metered}) failed: {}",
                    daal_desktop_core::cmdlog::scrub(&e.to_string())
                );
                -1
            }
        }
    }

    /// `engine_field_probe_cancel` — stop a running network test, from
    /// the platform plugin's watch (FieldProbeWatch.kt: a VPN came up).
    /// `reason` is the closed code the result keeps. Returns 1 = a test
    /// was running, 0 = none was, -1 = the engine cannot be asked or has
    /// no such call.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_fieldProbeCancel<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        reason: JString<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        let reason: String = match env.get_string(&reason) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        match eng.field_probe_cancel(&reason) {
            Ok(Some(true)) => 1,
            Ok(Some(false)) => 0,
            Ok(None) => -1,
            Err(e) => {
                log::warn!(
                    "DaalCoreBridge.fieldProbeCancel({reason}) failed: {}",
                    daal_desktop_core::cmdlog::scrub(&e.to_string())
                );
                -1
            }
        }
    }

    /// `engine_fieldtest_status` for FieldTestFacts.kt (specs/field-test-v1.md
    /// §11.3): does this engine record field-test events, and is test
    /// mode on? Null when the engine is not up yet (the caller asks
    /// again later); `{"compiled":false,"on":false}` from a library that
    /// has no such call, so the phone sends nothing to it. Logs nothing.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_fieldTestStatus<'local>(
        env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jstring {
        let null = std::ptr::null_mut();
        let Some(eng) = engine() else { return null };
        let body = match eng.fieldtest_status() {
            Ok(Some(b)) => b,
            Ok(None) => r#"{"compiled":false,"on":false}"#.to_string(),
            Err(_) => return null,
        };
        match env.new_string(body) {
            Ok(s) => s.into_raw(),
            Err(_) => null,
        }
    }

    /// `engine_fieldtest_event` — one host event from FieldTestFacts.kt
    /// (§11.3: process_start, vpn, watchdog, power, net). Checked against
    /// the closed shapes first (`engine::fieldtest_event_check`); the
    /// engine only enqueues it, so a callback thread may call this.
    /// Returns 0 recorded, 1 ignored (test mode off, or not compiled),
    /// -1 refused, not up, or no such call. Nothing is logged: the event
    /// carries the tester's network facts.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_fieldTestEvent<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        json: JString<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        let body: String = match env.get_string(&json) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        match eng.fieldtest_event(&body) {
            Ok(Some(rc)) => rc,
            _ => -1,
        }
    }

    /// `engine_set_link_resolvers` — the DNS servers of the network
    /// under the tunnel (DaalVpnService's network callback:
    /// LinkProperties.getDnsServers), as a JSON list of address
    /// strings; `[]` when that network was lost. The update ladder's DNS
    /// reader asks only this resolver. Returns 1 = the engine has a
    /// resolver to ask, 0 = none, -1 = the engine cannot be asked, has
    /// no such call, or refused the list. The addresses are never
    /// logged.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_setLinkResolvers<'local>(
        mut env: JNIEnv<'local>,
        _class: JClass<'local>,
        servers_json: JString<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        let body: String = match env.get_string(&servers_json) {
            Ok(s) => s.into(),
            Err(_) => return -1,
        };
        let servers: Vec<String> = match serde_json::from_str(&body) {
            Ok(v) => v,
            Err(_) => return -1,
        };
        match eng.set_link_resolvers(&servers) {
            Ok(Some(true)) => 1,
            Ok(Some(false)) => 0,
            Ok(None) => -1,
            Err(e) => {
                log::warn!(
                    "DaalCoreBridge.setLinkResolvers(n={}) failed: {}",
                    servers.len(),
                    daal_desktop_core::cmdlog::scrub(&e.to_string())
                );
                -1
            }
        }
    }

    /// `engine_set_tunnel_refresh` — turn the engine's own scheduled
    /// refresh onto its in-process loopback SOCKS inlet, or off again.
    ///
    /// This is what makes DaalVpnService's scheduler pump able to do
    /// anything network-shaped: since Wave 1 the refresher fails closed
    /// while a route is active (refresh.ErrTunnelRequired) rather than
    /// fetching from the device's real IP, so until a tunnel dialer is
    /// installed every due subscription / revocation / bootstrap refresh
    /// is a deliberate no-op.
    ///
    /// No endpoint and no credential cross this boundary: the inlet is
    /// an inbound of the engine's own sing-box config, so the engine is
    /// the only party that knows either, and keeping the proxy password
    /// out of the JVM heap costs nothing. Returns -1 when there is no
    /// live inlet (i.e. called before set_route succeeded, or on a build
    /// with no in-process sing-box) — a safe failure, because refresh
    /// then simply stays fail-closed.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_setTunnelRefresh<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
        enabled: jboolean,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        match eng.set_tunnel_refresh(enabled != 0) {
            Ok(_) => 0,
            Err(e) => {
                log::error!("DaalCoreBridge.setTunnelRefresh({enabled}) failed: {e}");
                -1
            }
        }
    }

    /// `engine_scheduler_tick` — one scheduler.Tick at the engine's
    /// wall clock, for the tick pump DaalVpnService runs while the
    /// tunnel is up (see startSchedulerPump for why the pump lives on
    /// the service and not on a bare thread).
    ///
    /// Called from a background executor thread, and the tick blocks
    /// for as long as the refreshes it dispatches take, so this must
    /// never be routed through the main thread. Returns -1 rather than
    /// throwing when the engine is not yet loaded: the pump can outlive
    /// or precede engine init, and a missed tick costs at most one
    /// cadence period.
    #[no_mangle]
    pub extern "system" fn Java_org_daal_desktop_platform_DaalCoreBridge_schedulerTick<'local>(
        _env: JNIEnv<'local>,
        _class: JClass<'local>,
    ) -> jint {
        let Some(eng) = engine() else { return -1 };
        match eng.scheduler_tick() {
            Ok(_) => 0,
            Err(_) => -1,
        }
    }
}
