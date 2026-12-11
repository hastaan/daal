//! After a panic wipe the engine is not ready (F17).
//!
//! The wipe shuts the Go Core down and deletes the state. Before this
//! the shell still believed the engine ready: the next engine call, or
//! the next `ensure_engine` (which then skipped init), reached
//! `abi.mustCore` with no Core and aborted the process.
//!
//! Its own test binary, because the Go Core is one per process and
//! engine_gate.rs drives it too.

use std::path::PathBuf;
use std::sync::Arc;

use daal_desktop_core::engine::Engine;
use daal_desktop_core::engine_boot::{boot_code, BootCell};

#[test]
fn panic_wipe_source_clears_ready_before_failed() {
    let src = include_str!("../src/engine.rs");
    let start = src.find("pub fn panic_wipe(&self)").expect("panic_wipe");
    let body = &src[start..start + src[start..].find("\n    }\n").expect("end of panic_wipe")];
    let call = body.find("(self.panic_wipe)()").expect("the wipe call");
    let cleared = body
        .find("self.ready.store(false")
        .expect("panic_wipe must set ready to false");
    let failed = body.find("self.failed(").expect("the error path");
    assert!(call < cleared && cleared < failed, "ready must be cleared after the wipe and before `failed`");
}

fn locate_lib() -> Option<PathBuf> {
    if let Ok(p) = std::env::var("DAAL_ENGINE_LIB") {
        let p = PathBuf::from(p);
        if p.exists() {
            return Some(p);
        }
    }
    ["/tmp/libdaalcore.so", "../target/libdaalcore.so", "target/libdaalcore.so"]
        .iter()
        .map(PathBuf::from)
        .find(|p| p.exists())
}

#[test]
#[cfg_attr(
    any(target_os = "macos", target_os = "windows"),
    ignore = "in-process Go c-shared is unreliable on these hosts; see engine_load.rs"
)]
fn panic_wipe_leaves_the_engine_not_ready_and_ensure_starts_it_again() {
    let Some(path) = locate_lib() else {
        assert!(
            std::env::var("DAAL_REQUIRE_ENGINE_LIB").as_deref() != Ok("1"),
            "DAAL_REQUIRE_ENGINE_LIB=1 but no engine library was found"
        );
        eprintln!("SKIPPED (not a pass): set DAAL_ENGINE_LIB to the path of libdaalcore.so to run this test");
        return;
    };
    let tmp = tempfile::tempdir().unwrap();
    // PanicWipe refuses a directory whose path does not say "daal".
    let dir = tmp.path().join("daal");
    let cell: BootCell<Engine> = BootCell::new();
    let r = cell.ensure(|| dir.clone(), |_| Engine::load(&path).map_err(|e| e.to_string()));
    assert_eq!(boot_code(&r), 0, "{:?}", r.as_ref().err());
    let (engine, _) = r.unwrap();

    engine.panic_wipe().expect("panic wipe");
    assert!(!engine.is_ready(), "ready after the wipe");
    assert!(engine.unavailable_reason().unwrap().contains("wiped"));
    // Gated, not an abort.
    assert!(engine.subscription_list().is_err());

    // The next ensure starts a fresh Core on the same directory.
    let r = cell.ensure(|| unreachable!(), |_| unreachable!());
    assert_eq!(boot_code(&r), 0);
    let (again, _) = r.unwrap();
    assert!(Arc::ptr_eq(&engine, &again));
    again.subscription_list().expect("a real call works after the restart");
    let _ = again.shutdown();
}
