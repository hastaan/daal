//! The app outliving its screen (Android, wave 10: ACTIVITY-EXIT-KILLS-VPN).
//!
//! On Android the Tauri window IS the activity. When the activity is
//! destroyed (swiped away in Recents, "Don't keep activities", a low-RAM
//! reclaim, Back on the root activity on Android 11 and older), tao
//! reports the window destroyed, Tauri asks to exit because no window is
//! left (`RunEvent::ExitRequested { code: None }`), and tao's `run` then
//! calls `std::process::exit(0)`. The VPN service, the engine and the
//! TUN live in that same process, so the tunnel went with the screen.
//!
//! The shell now prevents that exit on Android, and a later activity
//! re-attaches a new page to the running app instead of building a second
//! one (tao calls the shell's `run()` again, on a new thread, for every
//! activity it sees created). The decisions are here, with no Tauri in
//! them, so they are unit-tested on any host; the shell's `run()` and
//! `reattach_ui()` act on them.

use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

/// Whether an exit request must be refused so the process keeps running.
///
/// `code` is None when Tauri asks because the last window was destroyed:
/// on Android that only means the activity went away, and the process
/// must stay for the VPN service and the engine. `Some(code)` is an
/// explicit `app.exit(code)` or `restart()`, which still exits. Off
/// Android nothing changes: closing the last window ends the app.
pub fn keep_running(is_android: bool, code: Option<i32>) -> bool {
    is_android && code.is_none()
}

/// What a call of the shell's `run()` is in this process.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum UiStart {
    /// The first: build the app, start the engine, run the event loop.
    First,
    /// A later activity: the app already runs; only attach a new page.
    Again,
}

/// Claim the first start. Exactly one caller per process gets
/// [`UiStart::First`]; every later one gets [`UiStart::Again`].
pub fn claim(flag: &AtomicBool) -> UiStart {
    if flag.swap(true, Ordering::SeqCst) {
        UiStart::Again
    } else {
        UiStart::First
    }
}

/// Wait until `cell` holds a value, polling every `step`, at most
/// `timeout`. None when it never did.
pub fn wait_for<T: Clone>(cell: &OnceLock<T>, timeout: Duration, step: Duration) -> Option<T> {
    let end = Instant::now() + timeout;
    loop {
        if let Some(v) = cell.get() {
            return Some(v.clone());
        }
        if Instant::now() >= end {
            return None;
        }
        std::thread::sleep(step);
    }
}

/// Wait until `f` says true, polling every `step`, at most `timeout`.
/// False when it never did.
pub fn wait_until(f: impl Fn() -> bool, timeout: Duration, step: Duration) -> bool {
    let end = Instant::now() + timeout;
    loop {
        if f() {
            return true;
        }
        if Instant::now() >= end {
            return false;
        }
        std::thread::sleep(step);
    }
}

/// Publisher work running in this process: a wizard operation that may
/// reach the hosting company, the relay or the deploy helper (a relay
/// build, a move, a give-back, a delete). The Android activity reads it
/// over JNI before it ends a process whose page cannot attach any more
/// (tools/patch-android-mainactivity.sh, `PageGuard`): ending one mid-run
/// can leave a paid server behind (a killed build is not rolled back).
static WORK: AtomicUsize = AtomicUsize::new(0);

/// Counts one piece of work for as long as it is held.
#[must_use = "the work counts only while the guard is held"]
pub struct WorkGuard<'a>(&'a AtomicUsize);

impl Drop for WorkGuard<'_> {
    fn drop(&mut self) {
        self.0.fetch_sub(1, Ordering::SeqCst);
    }
}

/// Count one piece of work on `counter` until the guard is dropped (on a
/// panic too: the guard unwinds with the closure).
pub fn enter(counter: &AtomicUsize) -> WorkGuard<'_> {
    counter.fetch_add(1, Ordering::SeqCst);
    WorkGuard(counter)
}

/// Count one piece of this process's publisher work (see `WORK`).
pub fn work() -> WorkGuard<'static> {
    enter(&WORK)
}

/// How many pieces of publisher work run now.
pub fn work_in_flight() -> usize {
    WORK.load(Ordering::SeqCst)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;

    #[test]
    fn only_a_destroyed_last_window_on_android_keeps_the_process() {
        assert!(keep_running(true, None));
        assert!(!keep_running(true, Some(0)));
        // tauri's RESTART_EXIT_CODE
        assert!(!keep_running(true, Some(i32::MAX)));
        assert!(!keep_running(true, Some(1)));
        assert!(!keep_running(false, None));
        assert!(!keep_running(false, Some(0)));
    }

    #[test]
    fn the_first_claim_is_first_and_every_later_one_again() {
        let flag = AtomicBool::new(false);
        assert_eq!(claim(&flag), UiStart::First);
        assert_eq!(claim(&flag), UiStart::Again);
        assert_eq!(claim(&flag), UiStart::Again);
    }

    #[test]
    fn wait_for_returns_a_value_set_later_from_another_thread() {
        let cell: Arc<OnceLock<u32>> = Arc::new(OnceLock::new());
        let c = cell.clone();
        let t = std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(30));
            let _ = c.set(7);
        });
        let got = wait_for(&cell, Duration::from_secs(5), Duration::from_millis(5));
        t.join().unwrap();
        assert_eq!(got, Some(7));
    }

    #[test]
    fn wait_for_gives_up_on_a_cell_never_set() {
        let cell: OnceLock<u32> = OnceLock::new();
        let start = Instant::now();
        assert_eq!(wait_for(&cell, Duration::from_millis(100), Duration::from_millis(10)), None);
        let took = start.elapsed();
        assert!(took >= Duration::from_millis(100), "returned early: {took:?}");
        assert!(took < Duration::from_secs(2), "waited far too long: {took:?}");
    }

    #[test]
    fn wait_until_sees_the_condition_flip() {
        let flag = Arc::new(AtomicBool::new(false));
        let f = flag.clone();
        let t = std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(30));
            f.store(true, Ordering::SeqCst);
        });
        assert!(wait_until(
            || flag.load(Ordering::SeqCst),
            Duration::from_secs(5),
            Duration::from_millis(5)
        ));
        t.join().unwrap();
    }

    #[test]
    fn wait_until_gives_up_after_the_timeout() {
        let start = Instant::now();
        assert!(!wait_until(|| false, Duration::from_millis(100), Duration::from_millis(10)));
        assert!(start.elapsed() >= Duration::from_millis(100));
    }

    #[test]
    fn work_counts_while_held_and_not_after() {
        let c = AtomicUsize::new(0);
        let a = enter(&c);
        let b = enter(&c);
        assert_eq!(c.load(Ordering::SeqCst), 2);
        drop(a);
        assert_eq!(c.load(Ordering::SeqCst), 1);
        drop(b);
        assert_eq!(c.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn work_that_panics_is_no_longer_counted() {
        let c = Arc::new(AtomicUsize::new(0));
        let c2 = c.clone();
        let r = std::thread::spawn(move || {
            let _w = enter(&c2);
            panic!("the operation failed");
        })
        .join();
        assert!(r.is_err());
        assert_eq!(c.load(Ordering::SeqCst), 0);
    }

    #[test]
    fn the_process_counter_follows_its_guards() {
        // Other tests do not touch WORK; still read relative to a base.
        let base = work_in_flight();
        let g = work();
        assert_eq!(work_in_flight(), base + 1);
        drop(g);
        assert_eq!(work_in_flight(), base);
    }

    #[test]
    fn a_condition_already_true_returns_at_once() {
        assert!(wait_until(|| true, Duration::from_millis(0), Duration::from_millis(10)));
        let cell = OnceLock::new();
        let _ = cell.set("x");
        assert_eq!(wait_for(&cell, Duration::from_millis(0), Duration::from_millis(10)), Some("x"));
    }
}
