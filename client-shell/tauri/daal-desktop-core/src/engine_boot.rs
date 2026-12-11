//! The engine, loaded and started once per process (F17 plan A).
//!
//! On Android, Tauri runs the shell's `run()` again every time the
//! activity is created, and the VPN service now has to reach the engine
//! with no activity at all (after a WebView update killed the process,
//! at boot, from the watchdog job). Both paths go through one
//! [`BootCell`]:
//!
//! * the library is loaded at most once per process, and a load that
//!   fails is not remembered, so the next caller tries again;
//! * the state directory is chosen once (choosing it can move earlier
//!   state, see `default_state_dir` in the shell), and every later
//!   caller gets that same directory;
//! * `init` runs while the engine is not ready, so a start that failed
//!   is retried by the next caller (the app opened again, a Connect
//!   tap, the service), and is never run twice over a live engine.
//!
//! The Go side has the matching guard (`abi.InitOnce`): a second
//! `engine_init` on the same directory keeps the running Core.
//!
//! This module is pure Rust with no Android or Tauri types, so the
//! logic is unit-tested on any host. The shell holds the one
//! `static ENGINE: BootCell<Engine>`.

use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex, OnceLock};

/// What the cell needs from an engine.
pub trait Bootable: Send + Sync {
    /// True between a successful `init` and a shutdown or wipe.
    fn is_ready(&self) -> bool;
    /// Start the engine on `state_dir`. The error text goes to the log,
    /// so it must not carry a secret.
    fn init(&self, state_dir: &Path) -> Result<(), String>;
}

/// One engine per process. See the module comment.
pub struct BootCell<E> {
    dir: OnceLock<PathBuf>,
    loaded: OnceLock<Arc<E>>,
    /// Held while choosing the dir, loading and starting, so two callers
    /// never load or init at once. `get` does not take it.
    boot: Mutex<()>,
}

impl<E: Bootable> Default for BootCell<E> {
    fn default() -> Self {
        Self::new()
    }
}

impl<E: Bootable> BootCell<E> {
    pub const fn new() -> Self {
        Self {
            dir: OnceLock::new(),
            loaded: OnceLock::new(),
            boot: Mutex::new(()),
        }
    }

    /// The loaded engine, ready or not, without waiting for a caller
    /// that is starting it. For every JNI call: each engine wrapper has
    /// its own readiness gate.
    pub fn get(&self) -> Option<Arc<E>> {
        self.loaded.get().cloned()
    }

    /// The state directory, once one was chosen.
    pub fn state_dir(&self) -> Option<PathBuf> {
        self.dir.get().cloned()
    }

    /// Load the engine if no caller has yet, and start it if it is not
    /// ready. `state_dir` runs at most once per process; `load` runs
    /// until it succeeds once. An `init` failure is logged, not
    /// returned: the engine stays loaded and not ready, and its own
    /// `unavailable_reason` says why. Returns the engine and the dir.
    pub fn ensure(
        &self,
        state_dir: impl FnOnce() -> PathBuf,
        load: impl FnOnce(&Path) -> Result<Arc<E>, String>,
    ) -> Result<(Arc<E>, PathBuf), String> {
        let _held = self.boot.lock().unwrap_or_else(|p| p.into_inner());
        let dir = match self.dir.get() {
            Some(d) => d.clone(),
            None => {
                let d = state_dir();
                if let Err(e) = std::fs::create_dir_all(&d) {
                    // Not fatal here: init reports the same problem.
                    log::warn!("engine boot: state directory could not be made: {}", e.kind());
                }
                let _ = self.dir.set(d.clone());
                d
            }
        };
        let engine = match self.loaded.get() {
            Some(e) => e.clone(),
            None => {
                let e = load(&dir)?;
                let _ = self.loaded.set(e.clone());
                e
            }
        };
        if !engine.is_ready() {
            if let Err(e) = engine.init(&dir) {
                log::error!("engine did not start ({e}); it will be tried again on the next start");
            }
        }
        Ok((engine, dir))
    }
}

/// The code the JNI `ensureEngine` returns: 0 = ready, 1 = loaded but
/// not started (init failed), -1 = the library could not be loaded.
pub fn boot_code<E: Bootable>(r: &Result<(Arc<E>, PathBuf), String>) -> i32 {
    match r {
        Err(_) => -1,
        Ok((e, _)) if e.is_ready() => 0,
        Ok(_) => 1,
    }
}

impl Bootable for crate::engine::Engine {
    fn is_ready(&self) -> bool {
        crate::engine::Engine::is_ready(self)
    }

    fn init(&self, state_dir: &Path) -> Result<(), String> {
        crate::engine::Engine::init(self, state_dir, "warn").map_err(|e| e.to_string())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
    use std::sync::Barrier;

    #[derive(Default)]
    struct Fake {
        inits: AtomicUsize,
        ready: AtomicBool,
        /// How many of the first inits fail.
        failing_inits: AtomicUsize,
        dirs: Mutex<Vec<PathBuf>>,
    }

    impl Bootable for Fake {
        fn is_ready(&self) -> bool {
            self.ready.load(Ordering::SeqCst)
        }
        fn init(&self, state_dir: &Path) -> Result<(), String> {
            self.inits.fetch_add(1, Ordering::SeqCst);
            self.dirs.lock().unwrap().push(state_dir.to_path_buf());
            if self
                .failing_inits
                .fetch_update(Ordering::SeqCst, Ordering::SeqCst, |n| n.checked_sub(1))
                .is_ok()
            {
                return Err("init failed".into());
            }
            self.ready.store(true, Ordering::SeqCst);
            Ok(())
        }
    }

    fn tmp() -> tempfile::TempDir {
        tempfile::tempdir().unwrap()
    }

    #[test]
    fn ensure_loads_once_and_inits_once() {
        let t = tmp();
        let cell: BootCell<Fake> = BootCell::new();
        let loads = AtomicUsize::new(0);
        let load = |_: &Path| {
            loads.fetch_add(1, Ordering::SeqCst);
            Ok(Arc::new(Fake::default()))
        };
        let (a, da) = cell.ensure(|| t.path().join("s"), load).unwrap();
        let (b, db) = cell
            .ensure(|| t.path().join("s"), |_: &Path| {
                loads.fetch_add(1, Ordering::SeqCst);
                Ok(Arc::new(Fake::default()))
            })
            .unwrap();
        assert_eq!(loads.load(Ordering::SeqCst), 1);
        assert_eq!(a.inits.load(Ordering::SeqCst), 1);
        assert!(Arc::ptr_eq(&a, &b));
        assert_eq!(da, db);
        assert!(da.is_dir(), "the state directory is made");
        assert!(Arc::ptr_eq(&cell.get().unwrap(), &a));
    }

    #[test]
    fn get_is_none_before_a_load() {
        let cell: BootCell<Fake> = BootCell::new();
        assert!(cell.get().is_none());
        assert!(cell.state_dir().is_none());
    }

    #[test]
    fn init_retried_while_not_ready() {
        let t = tmp();
        let cell: BootCell<Fake> = BootCell::new();
        let fake = Arc::new(Fake::default());
        fake.failing_inits.store(1, Ordering::SeqCst);
        let f1 = fake.clone();
        let (e, _) = cell.ensure(|| t.path().to_path_buf(), move |_: &Path| Ok(f1)).unwrap();
        assert!(!e.is_ready());
        assert_eq!(boot_code(&Ok((e.clone(), t.path().to_path_buf()))), 1);
        let (e2, _) = cell
            .ensure(|| t.path().to_path_buf(), |_: &Path| -> Result<Arc<Fake>, String> {
                panic!("must not load again")
            })
            .unwrap();
        assert!(e2.is_ready());
        assert_eq!(fake.inits.load(Ordering::SeqCst), 2);
        // Ready now: a third call starts nothing.
        cell.ensure(|| t.path().to_path_buf(), |_: &Path| -> Result<Arc<Fake>, String> {
            panic!("must not load again")
        })
        .unwrap();
        assert_eq!(fake.inits.load(Ordering::SeqCst), 2);
    }

    #[test]
    fn a_wiped_engine_is_started_again() {
        let t = tmp();
        let cell: BootCell<Fake> = BootCell::new();
        let (e, _) = cell
            .ensure(|| t.path().to_path_buf(), |_: &Path| Ok(Arc::new(Fake::default())))
            .unwrap();
        assert_eq!(e.inits.load(Ordering::SeqCst), 1);
        e.ready.store(false, Ordering::SeqCst); // what panic_wipe now does
        cell.ensure(|| t.path().to_path_buf(), |_: &Path| -> Result<Arc<Fake>, String> {
            panic!("must not load again")
        })
        .unwrap();
        assert_eq!(e.inits.load(Ordering::SeqCst), 2);
    }

    #[test]
    fn load_error_is_not_cached() {
        let t = tmp();
        let cell: BootCell<Fake> = BootCell::new();
        let r = cell.ensure(|| t.path().to_path_buf(), |_: &Path| Err("no library".to_string()));
        assert_eq!(r.as_ref().err().map(String::as_str), Some("no library"));
        assert_eq!(boot_code(&r), -1);
        assert!(cell.get().is_none());
        let r = cell.ensure(|| t.path().to_path_buf(), |_: &Path| Ok(Arc::new(Fake::default())));
        assert!(r.is_ok());
        assert_eq!(boot_code(&r), 0);
    }

    #[test]
    fn state_dir_chosen_once() {
        let t = tmp();
        let cell: BootCell<Fake> = BootCell::new();
        let first = t.path().join("first");
        let second = t.path().join("second");
        // Even a failed load keeps the dir it chose.
        let _ = cell.ensure(|| first.clone(), |_: &Path| Err("no library".to_string()));
        let (e, d) = cell
            .ensure(
                || panic!("the dir must not be chosen again"),
                |d: &Path| {
                    assert_eq!(d, first.as_path());
                    Ok(Arc::new(Fake::default()))
                },
            )
            .unwrap();
        assert_eq!(d, first);
        let (_, d2) = cell.ensure(|| second.clone(), |_: &Path| Ok(Arc::new(Fake::default()))).unwrap();
        assert_eq!(d2, first);
        assert_eq!(cell.state_dir(), Some(first.clone()));
        assert_eq!(e.dirs.lock().unwrap().as_slice(), &[first.clone()]);
        assert!(!second.exists());
    }

    #[test]
    fn concurrent_ensure_makes_one_engine() {
        let t = tmp();
        let dir = t.path().to_path_buf();
        let cell: Arc<BootCell<Fake>> = Arc::new(BootCell::new());
        let loads = Arc::new(AtomicUsize::new(0));
        let barrier = Arc::new(Barrier::new(8));
        let handles: Vec<_> = (0..8)
            .map(|_| {
                let cell = cell.clone();
                let loads = loads.clone();
                let barrier = barrier.clone();
                let dir = dir.clone();
                std::thread::spawn(move || {
                    barrier.wait();
                    let (e, _) = cell
                        .ensure(
                            || dir,
                            |_: &Path| {
                                loads.fetch_add(1, Ordering::SeqCst);
                                std::thread::sleep(std::time::Duration::from_millis(20));
                                Ok(Arc::new(Fake::default()))
                            },
                        )
                        .unwrap();
                    e
                })
            })
            .collect();
        let engines: Vec<Arc<Fake>> = handles.into_iter().map(|h| h.join().unwrap()).collect();
        assert_eq!(loads.load(Ordering::SeqCst), 1);
        assert_eq!(engines[0].inits.load(Ordering::SeqCst), 1);
        assert!(engines.iter().all(|e| Arc::ptr_eq(e, &engines[0])));
    }

    #[test]
    fn boot_code_reports_ready_failed_and_missing() {
        let t = tmp();
        let ready = Arc::new(Fake::default());
        ready.ready.store(true, Ordering::SeqCst);
        let not_ready = Arc::new(Fake::default());
        assert_eq!(boot_code(&Ok((ready, t.path().to_path_buf()))), 0);
        assert_eq!(boot_code(&Ok((not_ready, t.path().to_path_buf()))), 1);
        assert_eq!(boot_code::<Fake>(&Err("x".into())), -1);
    }

    #[test]
    fn a_panic_while_booting_does_not_poison_the_cell() {
        let t = tmp();
        let cell: Arc<BootCell<Fake>> = Arc::new(BootCell::new());
        let c2 = cell.clone();
        let dir = t.path().to_path_buf();
        let d2 = dir.clone();
        let _ = std::thread::spawn(move || {
            let _ = c2.ensure(|| d2, |_: &Path| -> Result<Arc<Fake>, String> { panic!("load panicked") });
        })
        .join();
        let r = cell.ensure(|| dir, |_: &Path| Ok(Arc::new(Fake::default())));
        assert_eq!(boot_code(&r), 0);
    }
}
