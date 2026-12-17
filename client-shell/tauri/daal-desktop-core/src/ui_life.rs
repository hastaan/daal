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
//!
//! Wave 12 (REOPEN-BLANK): about 1 reopen in 5 was a blank page because
//! the page build `reattach_ui()` posts to the event loop waited for a
//! later wake (tao's Android loop lost a wake that arrived together with
//! a lifecycle event; fixed in vendor/tao-0.34.8, D-T3). It then ran at
//! the next activity's create and attached to that one, whose own build
//! failed. Defence in depth: a posted build that belongs to an older
//! activity builds nothing ([`page_build`]), and `reattach_ui()` checks
//! that its build ran, waking the loop once more if not ([`await_page`]).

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

/// What a posted page build does when it finally runs on the event loop.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PageBuild {
    /// Build the `main` window for the current activity.
    Build,
    /// Posted for an older activity: a newer one posts its own build.
    Stale,
    /// A `main` window is already there: nothing to build.
    Present,
}

/// `posted`: the activity generation the build was posted for;
/// `current`: the newest activity's; `main_exists`: a `main` window is
/// there now. A build posted for an older generation never builds,
/// whatever the window state.
pub fn page_build(posted: u64, current: u64, main_exists: bool) -> PageBuild {
    if posted != current {
        PageBuild::Stale
    } else if main_exists {
        PageBuild::Present
    } else {
        PageBuild::Build
    }
}

/// How waiting for a posted page build ended.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PageWait {
    /// It ran within the first wait.
    Ran,
    /// It ran only after one more wake of the event loop.
    RanAfterRewake,
    /// It did not run within both waits.
    NeverRan,
}

/// Wait for a posted build to run: `ran_within(t)` waits up to `t` and
/// says whether it ran. If it has not run within `first`, call `rewake`
/// once (an empty task: one more wake of the event loop) and wait up to
/// `second` more.
pub fn await_page(
    mut ran_within: impl FnMut(Duration) -> bool,
    rewake: impl FnOnce(),
    first: Duration,
    second: Duration,
) -> PageWait {
    if ran_within(first) {
        return PageWait::Ran;
    }
    rewake();
    if ran_within(second) {
        PageWait::RanAfterRewake
    } else {
        PageWait::NeverRan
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

// ---- desktop: Close hides, Quit quits (desktop packaging spec M1.1) ----

/// What the window's Close button does on the desktop (D9).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CloseAction {
    /// Hide the window; Daal stays in the tray.
    Hide,
    /// Hide, and say once that Daal is still running (D17).
    HideWithHint,
    /// No tray, but publisher work runs: minimize, so the window (where
    /// that work shows) is never stranded and the work is not cut off.
    Minimize,
    /// No tray to come back from (vanilla GNOME without the AppIndicator
    /// extension) and nothing in flight: Close quits, as before M1.1.
    /// Without it such a desktop would have no way at all to end Daal.
    Quit,
}

/// Close on the desktop. `tray_host`: a tray icon is there to come back
/// from (Windows when the tray was built; Linux when it was built and a
/// StatusNotifier host owns its bus name at this moment). `hint_shown`:
/// the first-close line was already shown once. `work_in_flight`: see
/// [`quit_allowed`].
pub fn close_action(tray_host: bool, hint_shown: bool, work_in_flight: usize) -> CloseAction {
    match (tray_host, hint_shown) {
        (false, _) if quit_allowed(work_in_flight) => CloseAction::Quit,
        (false, _) => CloseAction::Minimize,
        (true, false) => CloseAction::HideWithHint,
        (true, true) => CloseAction::Hide,
    }
}

/// What a `--hidden` start (start at login) does with the window when
/// there is no tray (D9, D10): without a tray it is created and
/// minimized, so the app can be found in the taskbar or dash.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum HiddenStart {
    /// No window at all until Open (D10: the webview is not created).
    NoWindow,
    /// Create it but keep it hidden: a wipe's webview half is still
    /// pending and only the page can finish it (M1.6).
    CreateHidden,
    /// Create it minimized: no tray to come back from.
    CreateMinimized,
}

pub fn hidden_start(tray_host: bool, webview_wipe_pending: bool) -> HiddenStart {
    if !tray_host {
        HiddenStart::CreateMinimized
    } else if webview_wipe_pending {
        HiddenStart::CreateHidden
    } else {
        HiddenStart::NoWindow
    }
}

/// May a Quit (tray, `daal quit`, the installer's `--quit`) end the app
/// now? Not while publisher work runs: a quit during a relay build
/// strands a paid server, exactly as a killed wizard does (M1.1).
pub fn quit_allowed(work_in_flight: usize) -> bool {
    work_in_flight == 0
}

// ---- desktop: the first window fits its screen -------------------------

/// A rectangle on the screen, in physical pixels.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ScreenRect {
    pub x: i32,
    pub y: i32,
    pub width: u32,
    pub height: u32,
}

/// The window's size, smallest size and place once fitted, in physical
/// pixels. `width` / `height` and the minimums are the inside of the
/// window (what the page gets); `x` / `y` is the outer top-left corner.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct WindowFit {
    pub width: u32,
    pub height: u32,
    pub min_width: u32,
    pub min_height: u32,
    pub x: i32,
    pub y: i32,
}

/// The frame (title bar and borders) a hidden window may not report yet
/// (GTK before the window is shown), in logical pixels: never fitted
/// with less than this.
pub const FRAME_AT_LEAST: (f64, f64) = (16.0, 40.0);

/// The first window on a screen smaller than it asks for (Windows VM,
/// 2026-12-17: 1280×820 on a 1280×752 work area, the bottom under the
/// taskbar; a 1366×768 laptop has about 720 rows above its taskbar).
/// `inner`, `min`: the configured inside size and smallest size; `frame`:
/// what the title bar and borders add (outer minus inner); `area`: the
/// screen's work area (without the taskbar). `None` when the window fits
/// as it is, and the system places it. Otherwise the inside is cut to
/// what fits, the smallest size never exceeds the size, and the window
/// is centred in the work area.
pub fn fit_window(inner: (u32, u32), min: (u32, u32), frame: (u32, u32), area: ScreenRect) -> Option<WindowFit> {
    let avail_w = area.width.saturating_sub(frame.0).max(1);
    let avail_h = area.height.saturating_sub(frame.1).max(1);
    if inner.0 <= avail_w && inner.1 <= avail_h {
        return None;
    }
    let width = inner.0.min(avail_w);
    let height = inner.1.min(avail_h);
    let centre = |start: i32, room: u32, size: u32| start.saturating_add((room.saturating_sub(size) / 2) as i32);
    Some(WindowFit {
        width,
        height,
        min_width: min.0.min(width),
        min_height: min.1.min(height),
        x: centre(area.x, area.width, width + frame.0),
        y: centre(area.y, area.height, height + frame.1),
    })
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
    fn a_page_build_for_the_current_activity_builds_only_when_no_page_is_there() {
        assert_eq!(page_build(1, 1, false), PageBuild::Build);
        assert_eq!(page_build(2, 2, true), PageBuild::Present);
    }

    #[test]
    fn a_page_build_for_an_older_activity_never_builds() {
        assert_eq!(page_build(1, 2, false), PageBuild::Stale);
        // Stale wins over present.
        assert_eq!(page_build(1, 2, true), PageBuild::Stale);
        for posted in 0..5u64 {
            for current in 0..5u64 {
                for main in [false, true] {
                    if posted != current {
                        assert_eq!(page_build(posted, current, main), PageBuild::Stale);
                    }
                }
            }
        }
    }

    #[test]
    fn a_build_that_ran_at_once_is_never_rewoken() {
        let wakes = std::cell::Cell::new(0);
        let r = await_page(
            |_| true,
            || wakes.set(wakes.get() + 1),
            Duration::from_secs(2),
            Duration::from_secs(8),
        );
        assert_eq!(r, PageWait::Ran);
        assert_eq!(wakes.get(), 0);
    }

    #[test]
    fn a_late_build_is_rewoken_once_and_the_waits_come_in_order() {
        let wakes = std::cell::Cell::new(0);
        let mut waits = Vec::new();
        let r = await_page(
            |t| {
                waits.push(t);
                waits.len() == 2
            },
            || wakes.set(wakes.get() + 1),
            Duration::from_secs(2),
            Duration::from_secs(8),
        );
        assert_eq!(r, PageWait::RanAfterRewake);
        assert_eq!(wakes.get(), 1);
        assert_eq!(waits, vec![Duration::from_secs(2), Duration::from_secs(8)]);
    }

    #[test]
    fn a_build_that_never_runs_is_reported_after_one_rewake() {
        let wakes = std::cell::Cell::new(0);
        let mut calls = 0;
        let r = await_page(
            |_| {
                calls += 1;
                false
            },
            || wakes.set(wakes.get() + 1),
            Duration::from_millis(1),
            Duration::from_millis(1),
        );
        assert_eq!(r, PageWait::NeverRan);
        assert_eq!(wakes.get(), 1);
        assert_eq!(calls, 2);
    }

    #[test]
    fn a_build_released_by_the_rewake_is_seen_through_a_real_channel() {
        let (tx, rx) = std::sync::mpsc::sync_channel::<PageBuild>(1);
        let (wake_tx, wake_rx) = std::sync::mpsc::channel::<()>();
        // Stands in for the event loop: it runs the build only once woken.
        let lp = std::thread::spawn(move || {
            if wake_rx.recv().is_ok() {
                let _ = tx.try_send(PageBuild::Build);
            }
        });
        let r = await_page(
            |t| rx.recv_timeout(t).is_ok(),
            move || {
                let _ = wake_tx.send(());
            },
            Duration::from_millis(20),
            Duration::from_secs(5),
        );
        assert_eq!(r, PageWait::RanAfterRewake);
        lp.join().unwrap();
    }

    #[test]
    fn a_condition_already_true_returns_at_once() {
        assert!(wait_until(|| true, Duration::from_millis(0), Duration::from_millis(10)));
        let cell = OnceLock::new();
        let _ = cell.set("x");
        assert_eq!(wait_for(&cell, Duration::from_millis(0), Duration::from_millis(10)), Some("x"));
    }

    #[test]
    fn close_hides_to_a_tray_and_quits_without_one() {
        let table = [
            (true, false, 0, CloseAction::HideWithHint),
            (true, true, 0, CloseAction::Hide),
            (true, false, 1, CloseAction::HideWithHint),
            (true, true, 2, CloseAction::Hide),
            (false, false, 0, CloseAction::Quit),
            (false, true, 0, CloseAction::Quit),
            // Publisher work in flight: never a quit from Close.
            (false, false, 1, CloseAction::Minimize),
            (false, true, 3, CloseAction::Minimize),
        ];
        for (tray, shown, work, want) in table {
            assert_eq!(close_action(tray, shown, work), want, "tray={tray} hint_shown={shown} work={work}");
        }
    }

    #[test]
    fn no_close_path_destroys_the_window() {
        // Every Close outcome keeps `main` (hidden or minimized) or quits
        // the whole app through its normal exit: a destroyed webview
        // would lose the wizard's and the page's state. A quit only with
        // nothing in flight.
        for tray in [true, false] {
            for shown in [true, false] {
                for work in [0, 1] {
                    let a = close_action(tray, shown, work);
                    assert!(matches!(a, CloseAction::Hide | CloseAction::HideWithHint | CloseAction::Minimize | CloseAction::Quit));
                    assert!(a != CloseAction::Quit || (work == 0 && !tray));
                }
            }
        }
        // And with windows hidden, an exit request with no code is still
        // an exit only off Android, as before (keep_running unchanged).
        assert!(!keep_running(false, None));
    }

    #[test]
    fn a_hidden_start_makes_no_window_unless_it_must() {
        assert_eq!(hidden_start(true, false), HiddenStart::NoWindow);
        assert_eq!(hidden_start(true, true), HiddenStart::CreateHidden);
        assert_eq!(hidden_start(false, false), HiddenStart::CreateMinimized);
        assert_eq!(hidden_start(false, true), HiddenStart::CreateMinimized);
    }

    #[test]
    fn quit_blocked_while_work_in_flight() {
        let c = AtomicUsize::new(0);
        assert!(quit_allowed(c.load(Ordering::SeqCst)));
        let g = enter(&c);
        assert!(!quit_allowed(c.load(Ordering::SeqCst)));
        drop(g);
        assert!(quit_allowed(c.load(Ordering::SeqCst)));
    }
    fn area(x: i32, y: i32, width: u32, height: u32) -> ScreenRect {
        ScreenRect { x, y, width, height }
    }

    #[test]
    fn the_first_window_fits_its_screen() {
        // The configured window: 1280×820 inside, at least 960×600.
        let (want, min) = ((1280, 820), (960, 600));
        // Windows 11 at 100 %: borders 16, title bar and bottom 39.
        let frame = (16, 39);
        // A full-HD screen: fits, the system places it.
        assert_eq!(fit_window(want, min, frame, area(0, 0, 1920, 1032)), None);
        // The VM: 1280×800 with a 48-row taskbar. Cut to what fits, and
        // centred in the work area so nothing is under the taskbar.
        let f = fit_window(want, min, frame, area(0, 0, 1280, 752)).unwrap();
        assert_eq!((f.width, f.height), (1264, 713));
        assert_eq!((f.min_width, f.min_height), (960, 600));
        assert_eq!((f.x, f.y), (0, 0));
        assert!(f.y + (f.height + frame.1) as i32 <= 752);
        // A 1366×768 laptop, taskbar 48 rows: the width fits, the height
        // is cut, the window sits in the middle of the work area.
        let f = fit_window(want, min, frame, area(0, 0, 1366, 720)).unwrap();
        assert_eq!((f.width, f.height), (1280, 681));
        assert_eq!((f.x, f.y), (35, 0));
        // The same laptop at 125 % (physical pixels, logical 960×600 is
        // 1200×750): the smallest size gives way to the screen.
        let f = fit_window((1600, 1025), (1200, 750), (20, 49), area(0, 0, 1366, 720)).unwrap();
        assert_eq!((f.width, f.height), (1346, 671));
        assert_eq!((f.min_width, f.min_height), (1200, 671));
        assert!(f.min_width <= f.width && f.min_height <= f.height);
        // A second screen to the right, its taskbar on top.
        let f = fit_window(want, min, frame, area(1920, 40, 1366, 728)).unwrap();
        assert_eq!((f.x, f.y), (1920 + 35, 40));
        assert!(f.y + (f.height + frame.1) as i32 <= 40 + 728);
        // A nonsense work area never gives a zero size.
        let f = fit_window(want, min, frame, area(0, 0, 10, 10)).unwrap();
        assert_eq!((f.width, f.height), (1, 1));
    }
}
