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

/// The Go Core is one per process: the tests that start it take turns.
static ONE_CORE: std::sync::Mutex<()> = std::sync::Mutex::new(());

/// PANIC-WIPE-CRASH: the gate closes BEFORE the wipe call, so a call
/// from another thread (the VPN service's teardown) cannot pass it while
/// the wipe is shutting the Core down.
#[test]
fn panic_wipe_source_clears_ready_before_the_wipe_call() {
    let src = include_str!("../src/engine.rs");
    let start = src.find("pub fn panic_wipe(&self)").expect("panic_wipe");
    let body = &src[start..start + src[start..].find("\n    }\n").expect("end of panic_wipe")];
    let call = body.find("(self.panic_wipe)()").expect("the wipe call");
    let cleared = body
        .find("self.ready.store(false")
        .expect("panic_wipe must set ready to false");
    let failed = body.find("self.failed(").expect("the error path");
    assert!(cleared < call && call < failed, "ready must be cleared before the wipe call (and so before `failed`)");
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
    let _one = ONE_CORE.lock().unwrap_or_else(|p| p.into_inner());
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

/// The raw exports, past every Rust gate: what the VPN service's
/// teardown thread reached on the Sony.
#[allow(unsafe_code)]
mod raw {
    use std::ffi::{c_int, c_void};
    use std::path::Path;

    pub struct Raw {
        lib: libloading::Library,
    }

    impl Raw {
        pub fn open(path: &Path) -> Raw {
            // SAFETY: the same library Engine::load opened; dlopen of an
            // already loaded library hands back the same handle.
            Raw { lib: unsafe { libloading::Library::new(path) }.expect("dlopen") }
        }
        pub fn clear_route(&self) -> c_int {
            // SAFETY: `int engine_clear_route(void)`.
            unsafe { (self.lib.get::<extern "C" fn() -> c_int>(b"engine_clear_route\0").unwrap())() }
        }
        pub fn buf_call(&self, name: &[u8]) -> c_int {
            let mut buf = vec![0u8; 512];
            // SAFETY: `int f(void* out, int out_len)`, the buffer is ours.
            unsafe {
                (self.lib.get::<extern "C" fn(*mut c_void, c_int) -> c_int>(name).unwrap())(
                    buf.as_mut_ptr().cast(),
                    buf.len() as c_int,
                )
            }
        }
        pub fn set_tunnel_refresh_off(&self) -> c_int {
            let mut buf = vec![0u8; 512];
            // SAFETY: `int engine_set_tunnel_refresh(int, void*, int)`.
            unsafe {
                (self.lib.get::<extern "C" fn(c_int, *mut c_void, c_int) -> c_int>(b"engine_set_tunnel_refresh\0").unwrap())(
                    0,
                    buf.as_mut_ptr().cast(),
                    buf.len() as c_int,
                )
            }
        }
    }
}

/// PANIC-WIPE-CRASH, end to end on the real library (one test: the Go
/// Core is one per process):
///
/// 1. after a wipe, the teardown calls straight into the library (no
///    Rust gate) answer instead of aborting the process;
/// 2. the shell's whole wipe (`wipe::run`) removes the state and starts
///    a fresh engine on the same directory (WIPE-AFTER-CARD);
/// 3. a marker the shell wrote is finished and cleared by the engine's
///    own start (Rust and Go agree on where it lives).
#[test]
#[cfg_attr(
    any(target_os = "macos", target_os = "windows"),
    ignore = "in-process Go c-shared is unreliable on these hosts; see engine_load.rs"
)]
fn a_wipe_survives_late_teardown_calls_and_lands_on_a_fresh_engine() {
    use daal_desktop_core::wipe;
    let _one = ONE_CORE.lock().unwrap_or_else(|p| p.into_inner());
    let Some(path) = locate_lib() else {
        assert!(
            std::env::var("DAAL_REQUIRE_ENGINE_LIB").as_deref() != Ok("1"),
            "DAAL_REQUIRE_ENGINE_LIB=1 but no engine library was found"
        );
        eprintln!("SKIPPED (not a pass): set DAAL_ENGINE_LIB to the path of libdaalcore.so to run this test");
        return;
    };
    let tmp = tempfile::tempdir().unwrap();
    let dir = tmp.path().join("daal");
    let cell: BootCell<Engine> = BootCell::new();
    let r = cell.ensure(|| dir.clone(), |_| Engine::load(&path).map_err(|e| e.to_string()));
    assert_eq!(boot_code(&r), 0, "{:?}", r.as_ref().err());
    let (engine, _) = r.unwrap();
    let raw = raw::Raw::open(&path);

    // 1. The engine's wipe, then the teardown the VPN service sends late.
    engine.panic_wipe().expect("panic wipe");
    assert!(!dir.exists(), "the state is gone");
    assert!(!wipe::is_pending(&dir), "the engine clears its marker once the state is gone");
    assert_eq!(raw.set_tunnel_refresh_off() >= 0, true, "set_tunnel_refresh(false) after the wipe");
    let rc = raw.clear_route();
    assert!(rc == 0 || rc == -1, "clear_route after the wipe: {rc}");
    let rc = raw.buf_call(b"engine_clear_tun_fd\0");
    assert!(rc >= 0 || rc == -1, "clear_tun_fd after the wipe: {rc}");
    // A call that needs the Core: answered -1 by the guard, not an abort.
    assert_eq!(raw.buf_call(b"engine_export_diagnostics\0"), -1);
    assert_eq!(raw.buf_call(b"engine_available_routes\0"), -1);

    // 2. The shell's wipe, from a fresh start, with the restart.
    let r = cell.ensure(|| unreachable!(), |_| unreachable!());
    assert_eq!(boot_code(&r), 0);
    std::fs::write(dir.join("left-behind"), b"x").unwrap();
    let order = std::cell::RefCell::new(Vec::new());
    let out = wipe::run(
        &dir,
        || order.borrow_mut().push("stop_vpn"),
        || order.borrow_mut().push("forget"),
        || order.borrow_mut().push("release"),
        || {
            let r = engine.panic_wipe().map_err(|e| e.to_string());
            // The shell still has steps (earlier copies beside the
            // state): the engine leaves the marker the shell wrote.
            assert!(wipe::is_pending(&dir), "the engine cleared the shell's marker before the shell had finished");
            r
        },
        || {
            assert!(!wipe::is_pending(&dir), "the shell clears its marker before the restart");
            let r = cell.ensure(|| unreachable!(), |_| unreachable!());
            assert_eq!(boot_code(&r), 0, "the restart starts a fresh engine");
        },
    );
    assert_eq!(*order.borrow(), ["stop_vpn", "forget", "release"]);
    assert!(out.state_gone && out.engine_ok && out.restarted, "{out:?}");
    assert!(engine.is_ready(), "ready after the wipe: no 'Daal did not start'");
    assert!(engine.unavailable_reason().is_none());
    assert!(!dir.join("left-behind").exists());
    let routes = engine.available_routes().expect("a real call on the fresh engine");
    assert!(!routes.contains("route_id\":\"r"), "routes after a wipe: {routes}");

    // 3. A wipe cut off after the shell's marker: the engine's start
    // finishes it.
    std::fs::write(dir.join("left-behind"), b"x").unwrap();
    wipe::mark_pending(&dir).unwrap();
    engine.shutdown().unwrap();
    let r = cell.ensure(|| unreachable!(), |_| unreachable!());
    assert_eq!(boot_code(&r), 0);
    assert!(!dir.join("left-behind").exists(), "the interrupted wipe was finished by the engine's start");
    assert!(!wipe::is_pending(&dir), "and its marker cleared");
    let _ = engine.shutdown();
}
