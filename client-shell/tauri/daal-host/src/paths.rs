//! Where a desktop Daal keeps its state and finds its engine (desktop
//! packaging spec M2.1, moved from the app's `lib.rs` so the window app
//! and `daal` agree on both).

use std::path::{Path, PathBuf};

/// The state directory: `<data dir>/daal` (Linux `$XDG_DATA_HOME/daal`,
/// else `~/.local/share/daal`; Windows `%APPDATA%\daal`).
pub fn default_state_dir() -> PathBuf {
    match dirs_next::data_dir() {
        Some(d) => d.join("daal"),
        None => std::env::temp_dir().join("daal"),
    }
}

/// The engine library's file name on this OS.
pub fn lib_filename() -> &'static str {
    if cfg!(target_os = "windows") {
        "libdaalcore.dll"
    } else if cfg!(target_os = "macos") {
        "libdaalcore.dylib"
    } else {
        "libdaalcore.so"
    }
}

/// The places an installed engine can be, beside a program in
/// `exe_dir`, in order; the first that exists wins.
///
///   1. `<exe_dir>/resources/<lib>`              Windows (NSIS)
///   2. `<exe_dir>/../Resources/<lib>`           macOS .app
///   3. `<exe_dir>/../lib/Daal/resources/<lib>`  Linux deb, rpm, AppImage
///      (`/usr/bin/daal-desktop` and `/usr/bin/daal` both find
///      `/usr/lib/Daal/resources/`)
///   4. `<exe_dir>/../lib/daal/resources/<lib>`  a later split package
///      (spec D27: `daal` with the engine, `daal-desktop` with the window)
///   5. `<exe_dir>/<lib>`                         raw dev / sideload
pub fn engine_candidates(exe_dir: &Path, lib: &str) -> [PathBuf; 5] {
    [
        exe_dir.join("resources").join(lib),
        exe_dir.join("../Resources").join(lib),
        exe_dir.join("../lib/Daal/resources").join(lib),
        exe_dir.join("../lib/daal/resources").join(lib),
        exe_dir.join(lib),
    ]
}

pub fn locate_engine_lib_in(exe_dir: &Path, lib: &str) -> Option<PathBuf> {
    engine_candidates(exe_dir, lib).into_iter().find(|p| p.exists())
}

/// The engine library: `$DAAL_ENGINE_LIB` when it names a file; beside
/// this program; `<state_dir>/lib/`; then `dev_dir` (a debug build's
/// `src-tauri/resources/`, passed in by the program that knows it).
pub fn locate_engine_lib(state_dir: &Path, dev_dir: Option<&Path>) -> Option<PathBuf> {
    if let Some(p) = std::env::var_os("DAAL_ENGINE_LIB").map(PathBuf::from) {
        if p.exists() {
            return Some(p);
        }
    }
    let exe_dir = std::env::current_exe().ok().and_then(|e| e.parent().map(Path::to_path_buf));
    if let Some(p) = exe_dir.and_then(|d| locate_engine_lib_in(&d, lib_filename())) {
        return Some(p);
    }
    let p = state_dir.join("lib").join(lib_filename());
    if p.exists() {
        return Some(p);
    }
    dev_dir.map(|d| d.join(lib_filename())).filter(|p| p.exists())
}

/// The verbs of the `daal` command (desktop packaging spec M2.2). When
/// `daal-desktop` is started with one of these as its first argument it
/// runs `daal` beside it instead (D6), so `Daal.AppImage status` works.
/// A file named like a verb is passed as `./name`.
pub const CLI_VERBS: [&str; 16] = [
    "status",
    "connect",
    "disconnect",
    "import",
    "trust",
    "routes",
    "use",
    "proxy",
    "open",
    "quit",
    "run",
    "version",
    "restore-proxy",
    "address",
    "help",
    "--help",
];

/// Is `arg` (argv[1]) a `daal` verb? Exact match only.
pub fn is_cli_verb(arg: &str) -> bool {
    CLI_VERBS.contains(&arg)
}

/// `daal` beside `daal-desktop`.
pub fn cli_beside(exe: &Path) -> Option<PathBuf> {
    let p = exe.parent()?.join(if cfg!(windows) { "daal.exe" } else { "daal" });
    p.is_file().then_some(p)
}

/// The text a start logs when no engine library was found or loaded.
pub const NO_ENGINE: &str = "could not find libdaalcore — set $DAAL_ENGINE_LIB or install the engine library";

#[cfg(test)]
mod tests {
    use super::*;

    fn touch(p: &Path) {
        std::fs::create_dir_all(p.parent().unwrap()).unwrap();
        std::fs::write(p, b"").unwrap();
    }

    #[test]
    fn the_linux_package_layout_is_found_from_both_programs() {
        let d = tempfile::tempdir().unwrap();
        let usr = d.path().join("usr");
        let lib = usr.join("lib/Daal/resources/libdaalcore.so");
        touch(&lib);
        std::fs::create_dir_all(usr.join("bin")).unwrap();
        let found = locate_engine_lib_in(&usr.join("bin"), "libdaalcore.so").unwrap();
        assert_eq!(found.canonicalize().unwrap(), lib.canonicalize().unwrap());
    }

    #[test]
    fn resources_win_over_a_library_beside_the_program() {
        let d = tempfile::tempdir().unwrap();
        touch(&d.path().join("libdaalcore.dll"));
        let bundled = d.path().join("resources/libdaalcore.dll");
        touch(&bundled);
        let found = locate_engine_lib_in(d.path(), "libdaalcore.dll").unwrap();
        assert_eq!(found.canonicalize().unwrap(), bundled.canonicalize().unwrap());
    }

    #[test]
    fn a_later_split_package_is_found() {
        let d = tempfile::tempdir().unwrap();
        let lib = d.path().join("usr/lib/daal/resources/libdaalcore.so");
        touch(&lib);
        std::fs::create_dir_all(d.path().join("usr/bin")).unwrap();
        assert!(locate_engine_lib_in(&d.path().join("usr/bin"), "libdaalcore.so").is_some());
    }

    #[test]
    fn only_exact_verbs_go_to_the_cli() {
        assert!(is_cli_verb("status"));
        assert!(is_cli_verb("restore-proxy"));
        assert!(!is_cli_verb("--restore-proxy"), "the app's own flag stays the app's");
        assert!(!is_cli_verb("--hidden"));
        assert!(!is_cli_verb("./status"));
        assert!(!is_cli_verb("/home/u/a.sbp"));
        assert!(!is_cli_verb("Status"));
    }

    #[test]
    fn nothing_found_is_none() {
        let d = tempfile::tempdir().unwrap();
        assert!(locate_engine_lib_in(d.path(), "libdaalcore.so").is_none());
    }
}
