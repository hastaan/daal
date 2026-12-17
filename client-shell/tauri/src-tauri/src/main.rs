// Daal — Tauri 2 desktop entrypoint.
//
// All logic lives in `lib.rs`; this file is the thin platform shim.
// The cargo bin name is `daal-desktop` (set in Cargo.toml).
//
// The cfg attribute hides the console window on Windows in release.
//
// Mobile builds (Android/iOS) do NOT run main(); Tauri's
// `mobile_entry_point` macro on `lib::run` generates the JNI / Swift
// bridge entry. This file is desktop-only.

#![cfg_attr(
    all(not(debug_assertions), target_os = "windows"),
    windows_subsystem = "windows"
)]

#[cfg(desktop)]
fn main() {
    // Desktop packaging spec D6: `daal-desktop status` (and every other
    // verb of the `daal` command) runs `daal` beside this program, so an
    // AppImage answers `Daal.AppImage status` with no AppRun of its own.
    // Before anything of the app starts: no window library is touched.
    #[cfg(unix)]
    {
        use std::os::unix::process::CommandExt;
        let mut args = std::env::args_os();
        let _argv0 = args.next();
        let first = args.next();
        if let Some(verb) = first.as_ref().and_then(|a| a.to_str()) {
            if daal_host::paths::is_cli_verb(verb) {
                let cli = std::env::current_exe().ok().and_then(|e| daal_host::paths::cli_beside(&e));
                match cli {
                    Some(cli) => {
                        let e = std::process::Command::new(cli).arg(verb).args(args).exec();
                        eprintln!("daal-desktop: could not run daal ({:?})", e.kind());
                        std::process::exit(1);
                    }
                    None => {
                        eprintln!("daal-desktop: the daal command is not installed beside this program");
                        std::process::exit(1);
                    }
                }
            }
        }
    }
    daal_desktop_tauri_lib::run()
}

#[cfg(mobile)]
fn main() {}
