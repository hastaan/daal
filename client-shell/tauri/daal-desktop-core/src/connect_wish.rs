//! The wish to be connected, kept across starts (desktop packaging spec
//! D13, D14, M1.5): `<state_dir>/desktop-connect.json`.
//!
//! The owner's rule: Daal "reconnects only if it was connected when it
//! last ran". So:
//!
//! * **Set** by every connect a person starts, from any door: the page,
//!   the tray, the CLI. The way they connected is kept (a named route or
//!   automatic). A "Connect with this file" from the page reaches the
//!   shell as an automatic connect (`set_auto_scope` then
//!   `connect_auto`), so it is recorded as `auto` and the replay tries
//!   every route, not only that file's; accepted for v1.
//! * **Cleared** only by a person's disconnect (the page, tray
//!   Disconnect, `daal disconnect`), and when a replay ends on a verdict
//!   after which searching again cannot help (as Android's stay-on wish
//!   ends, `StayOn.afterDown`).
//! * **Left alone** by Quit, logout, signals, the end of a Windows
//!   session and crashes: a quit while connected means connected at the
//!   next start.
//!
//! At every start of the process that owns the engine the wish is
//! replayed ([`replay`]) with the same retry cadence as Android's VPN
//! service (`SwitchPolicy.retryDelayMs`: 10 s doubling to 5 min), not a
//! new one: an idle PC that probes on its own cadence for days is a
//! signal (docs/adaptive-cover-names-plan.md). The replay stops when a
//! connect carries, when the person connects or disconnects by any door,
//! or when the app quits.

use std::path::{Path, PathBuf};
use std::time::Duration;

use serde::{Deserialize, Serialize};

pub const FILE: &str = "desktop-connect.json";

/// How a person connected.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "lowercase")]
pub enum Way {
    /// The engine picks among every usable route (`connect_auto`).
    Auto,
    /// One route the person chose (`connect` with a route id).
    Route { route_id: String },
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize)]
pub struct Wish {
    pub v: u32,
    pub want: bool,
    pub way: Way,
}

impl Default for Wish {
    fn default() -> Self {
        Wish { v: 1, want: false, way: Way::Auto }
    }
}

/// What happened, for [`apply`].
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Event {
    /// A person connected (page, tray or CLI) this way.
    PersonConnect(Way),
    /// A person disconnected (page, tray Disconnect, `daal disconnect`).
    PersonDisconnect,
    /// A replay ended on a verdict that cannot pass.
    ReplayGaveUp,
    /// `daal use`: the way changes, connected or not stays as it was.
    UseWay(Way),
    /// Quit (tray, `daal quit`, `--quit`), a signal, logout, the end of
    /// a Windows session, a crash: none of them is a person saying "off".
    Exit,
}

/// The wish after `e`. Pure, for the table test.
pub fn apply(w: &Wish, e: &Event) -> Wish {
    match e {
        Event::PersonConnect(way) => Wish { v: 1, want: true, way: way.clone() },
        Event::PersonDisconnect | Event::ReplayGaveUp => Wish { v: 1, want: false, way: w.way.clone() },
        Event::UseWay(way) => Wish { v: 1, want: w.want, way: way.clone() },
        Event::Exit => w.clone(),
    }
}

pub fn path(state_dir: &Path) -> PathBuf {
    state_dir.join(FILE)
}

/// The wish on disk; "not wanted" when the file is missing or unreadable.
pub fn load(state_dir: &Path) -> Wish {
    std::fs::read(path(state_dir))
        .ok()
        .and_then(|b| serde_json::from_slice::<Wish>(&b).ok())
        .filter(|w| w.v == 1)
        .unwrap_or_default()
}

/// Serialises [`record`]'s load-modify-write: the page's commands, the
/// tray, the control channel and the replay thread all record.
static RECORDING: std::sync::Mutex<()> = std::sync::Mutex::new(());

/// Apply `e` to the wish on disk. `Exit` writes nothing.
pub fn record(state_dir: &Path, e: &Event) -> std::io::Result<Wish> {
    let _g = RECORDING.lock().unwrap_or_else(|p| p.into_inner());
    record_locked(state_dir, e)
}

/// [`record`], only if `still` holds once no other record runs (checked
/// under the same lock). `Ok(None)`: not applied. The replay gives up this
/// way only if no person connected or disconnected since it began, so a
/// person's connect landing in between is never overwritten.
pub fn record_if(state_dir: &Path, e: &Event, still: impl FnOnce() -> bool) -> std::io::Result<Option<Wish>> {
    let _g = RECORDING.lock().unwrap_or_else(|p| p.into_inner());
    if !still() {
        return Ok(None);
    }
    record_locked(state_dir, e).map(Some)
}

fn record_locked(state_dir: &Path, e: &Event) -> std::io::Result<Wish> {
    let before = load(state_dir);
    let after = apply(&before, e);
    if after != before || !path(state_dir).exists() && after.want {
        let body = serde_json::to_vec(&after).map_err(std::io::Error::other)?;
        std::fs::create_dir_all(state_dir)?;
        crate::sysproxy::marker::write_atomic(&path(state_dir), &body)?;
    }
    Ok(after)
}

/// Is `route_id` among the routes of an `available_routes` answer
/// (`{"routes":[{"route_id":…},…]}`)? Unreadable is "no": the replay
/// then connects automatically.
pub fn route_available(available_routes_json: &str, route_id: &str) -> bool {
    serde_json::from_str::<serde_json::Value>(available_routes_json)
        .ok()
        .and_then(|v| v.get("routes").and_then(|r| r.as_array()).cloned())
        .is_some_and(|rows| {
            rows.iter()
                .any(|r| r.get("route_id").and_then(|id| id.as_str()) == Some(route_id))
        })
}

// ---- the replay ------------------------------------------------------

/// Android's `SwitchPolicy.RETRY_FIRST_MS` / `RETRY_MAX_MS`.
pub const RETRY_FIRST: Duration = Duration::from_secs(10);
pub const RETRY_MAX: Duration = Duration::from_secs(300);

/// How long to wait before retry number `attempt` (1 = the first retry):
/// 10 s, 20 s, 40 s, 80 s, 160 s, then 5 min. Android's
/// `SwitchPolicy.retryDelayMs`, number for number.
pub fn retry_delay(attempt: u32) -> Duration {
    let n = attempt.max(1);
    if n >= 6 {
        return RETRY_MAX;
    }
    let d = RETRY_FIRST * (1u32 << (n - 1));
    d.min(RETRY_MAX)
}

/// The automatic connect's verdicts after which searching again cannot
/// help (Android's `StayOn.GIVE_UP_VERDICTS`): nothing is imported, every
/// file needs replacing, this build cannot carry.
pub const GIVE_UP_VERDICTS: [&str; 5] =
    ["no_routes", "all_need_new_file", "all_expired_or_revoked", "none_usable", "no_data_plane"];

pub fn gives_up(verdict: &str) -> bool {
    GIVE_UP_VERDICTS.contains(&verdict)
}

/// One connect attempt of the replay.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum Attempt {
    /// A route carries.
    Connected,
    /// Nothing carried; the verdict says trying again can help (or the
    /// engine could not be asked).
    NotYet,
    /// Nothing carried, and the verdict says trying again cannot help.
    GaveUp(String),
}

/// Read a `connect_auto` answer (`{"connected":bool,"verdict":…}`).
pub fn auto_attempt(body: &str) -> Attempt {
    let v: serde_json::Value = match serde_json::from_str(body) {
        Ok(v) => v,
        Err(_) => return Attempt::NotYet,
    };
    if v.get("connected").and_then(|c| c.as_bool()) == Some(true) {
        return Attempt::Connected;
    }
    match v.get("verdict").and_then(|c| c.as_str()) {
        Some(verdict) if gives_up(verdict) => Attempt::GaveUp(verdict.to_string()),
        _ => Attempt::NotYet,
    }
}

/// How a replay ended.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum ReplayEnd {
    Connected,
    /// The wish was cleared (see [`Event::ReplayGaveUp`]).
    GaveUp(String),
    /// A person connected or disconnected, or the app quits.
    Interrupted,
}

/// What the replay needs from the app; faked in the tests.
pub trait ReplayEnv {
    /// Did a person act (connect or disconnect by any door), or is the
    /// app quitting? Checked before every attempt and during every wait.
    fn interrupted(&self) -> bool;
    /// One connect with the recorded way.
    fn connect(&mut self) -> Attempt;
    /// Wait `d`, or less if interrupted. False when interrupted.
    fn wait(&mut self, d: Duration) -> bool;
}

/// Replay the wish: connect at once, then retry on Android's cadence
/// until a route carries, the verdict says stop, or a person (or Quit)
/// interrupts. The caller clears the wish on `GaveUp`.
pub fn replay(env: &mut impl ReplayEnv) -> ReplayEnd {
    let mut attempt = 0u32;
    loop {
        if env.interrupted() {
            return ReplayEnd::Interrupted;
        }
        match env.connect() {
            Attempt::Connected => return ReplayEnd::Connected,
            Attempt::GaveUp(v) => {
                // A person who acted while the attempt ran decides, not
                // the verdict of an attempt they cancelled.
                if env.interrupted() {
                    return ReplayEnd::Interrupted;
                }
                return ReplayEnd::GaveUp(v);
            }
            Attempt::NotYet => {}
        }
        attempt += 1;
        if !env.wait(retry_delay(attempt)) {
            return ReplayEnd::Interrupted;
        }
    }
}

/// Every way failed while the person was connected, and browsers are held
/// (`sysproxy::Owner::holding`): try again on the same cadence, the first
/// time after 10 s (the engine has only just tried them all). No verdict
/// ends it: nothing else would ever end the hold but the person.
pub fn retry_while_held(env: &mut impl ReplayEnv) -> ReplayEnd {
    let mut attempt = 0u32;
    loop {
        attempt = attempt.saturating_add(1);
        if !env.wait(retry_delay(attempt)) {
            return ReplayEnd::Interrupted;
        }
        if env.connect() == Attempt::Connected {
            return ReplayEnd::Connected;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn route(id: &str) -> Way {
        Way::Route { route_id: id.into() }
    }

    #[test]
    fn set_and_clear_table() {
        let off = Wish::default();
        let on_auto = Wish { v: 1, want: true, way: Way::Auto };
        let on_r = Wish { v: 1, want: true, way: route("r1") };
        let table: Vec<(Wish, Event, Wish)> = vec![
            // Page, tray and CLI connects all arrive as PersonConnect.
            (off.clone(), Event::PersonConnect(Way::Auto), on_auto.clone()),
            (off.clone(), Event::PersonConnect(route("r1")), on_r.clone()),
            (on_auto.clone(), Event::PersonConnect(route("r1")), on_r.clone()),
            // A person's disconnect clears it and keeps the way.
            (on_r.clone(), Event::PersonDisconnect, Wish { v: 1, want: false, way: route("r1") }),
            // Quit, signals, logout, crashes leave it alone.
            (on_r.clone(), Event::Exit, on_r.clone()),
            (off.clone(), Event::Exit, off.clone()),
            // A replay that cannot pass ends it.
            (on_auto.clone(), Event::ReplayGaveUp, Wish { v: 1, want: false, way: Way::Auto }),
            // `daal use` changes the way only.
            (off.clone(), Event::UseWay(route("r1")), Wish { v: 1, want: false, way: route("r1") }),
            (on_r.clone(), Event::UseWay(Way::Auto), on_auto.clone()),
        ];
        for (before, e, want) in table {
            assert_eq!(apply(&before, &e), want, "{before:?} + {e:?}");
        }
    }

    #[test]
    fn file_round_trip_and_defaults() {
        let d = tempfile::tempdir().unwrap();
        assert_eq!(load(d.path()), Wish::default());
        record(d.path(), &Event::PersonConnect(route("abc"))).unwrap();
        let body = std::fs::read_to_string(path(d.path())).unwrap();
        assert_eq!(body, r#"{"v":1,"want":true,"way":{"kind":"route","route_id":"abc"}}"#);
        record(d.path(), &Event::Exit).unwrap();
        assert!(load(d.path()).want, "an exit keeps the wish");
        record(d.path(), &Event::PersonDisconnect).unwrap();
        assert!(!load(d.path()).want);
        std::fs::write(path(d.path()), b"garbage").unwrap();
        assert_eq!(load(d.path()), Wish::default());
        std::fs::write(path(d.path()), br#"{"v":1,"want":true,"way":{"kind":"auto"}}"#).unwrap();
        assert_eq!(load(d.path()), Wish { v: 1, want: true, way: Way::Auto });
    }

    #[test]
    fn a_give_up_never_overwrites_a_newer_connect() {
        let d = tempfile::tempdir().unwrap();
        record(d.path(), &Event::PersonConnect(Way::Auto)).unwrap();
        // A person connected after the replay began: the give-up is dropped.
        assert_eq!(record_if(d.path(), &Event::ReplayGaveUp, || false).unwrap(), None);
        assert!(load(d.path()).want);
        let w = record_if(d.path(), &Event::ReplayGaveUp, || true).unwrap().unwrap();
        assert!(!w.want && !load(d.path()).want);
    }

    #[test]
    fn concurrent_records_lose_no_update() {
        let d = tempfile::tempdir().unwrap();
        let dir = d.path().to_path_buf();
        record(&dir, &Event::PersonConnect(Way::Auto)).unwrap();
        // A `daal use` and a disconnect at once: both land, in some order.
        for _ in 0..50 {
            let (a, b) = (dir.clone(), dir.clone());
            let t1 = std::thread::spawn(move || record(&a, &Event::UseWay(route("r9"))).unwrap());
            let t2 = std::thread::spawn(move || record(&b, &Event::PersonDisconnect).unwrap());
            t1.join().unwrap();
            t2.join().unwrap();
            assert_eq!(load(&dir), Wish { v: 1, want: false, way: route("r9") });
            record(&dir, &Event::PersonConnect(Way::Auto)).unwrap();
        }
    }

    #[test]
    fn the_cadence_is_androids() {
        // SwitchPolicy.retryDelayMs(1..7) = 10 s, 20, 40, 80, 160, 300, 300.
        let got: Vec<u64> = (1..=8).map(|n| retry_delay(n).as_secs()).collect();
        assert_eq!(got, vec![10, 20, 40, 80, 160, 300, 300, 300]);
        assert_eq!(retry_delay(0).as_secs(), 10);
        assert_eq!(retry_delay(u32::MAX).as_secs(), 300);
    }

    #[test]
    fn auto_answers() {
        assert_eq!(auto_attempt(r#"{"connected":true,"route_id":"x"}"#), Attempt::Connected);
        assert_eq!(auto_attempt(r#"{"connected":false,"verdict":"no_routes"}"#), Attempt::GaveUp("no_routes".into()));
        assert_eq!(auto_attempt(r#"{"connected":false,"verdict":"all_failed"}"#), Attempt::NotYet);
        assert_eq!(auto_attempt("not json"), Attempt::NotYet);
    }

    #[test]
    fn a_pinned_route_must_still_be_there() {
        let j = r#"{"routes":[{"route_id":"a"},{"route_id":"b"}]}"#;
        assert!(route_available(j, "b"));
        assert!(!route_available(j, "c"));
        assert!(!route_available("", "a"));
    }

    /// A fake clock: waits add up instead of sleeping.
    struct Fake {
        answers: Vec<Attempt>,
        waited: Vec<u64>,
        now: u64,
        /// The person acts at this fake time (seconds).
        person_at: Option<u64>,
        connects: usize,
    }

    impl ReplayEnv for Fake {
        fn interrupted(&self) -> bool {
            self.person_at.is_some_and(|t| self.now >= t)
        }
        fn connect(&mut self) -> Attempt {
            self.connects += 1;
            if self.answers.is_empty() {
                Attempt::NotYet
            } else {
                self.answers.remove(0)
            }
        }
        fn wait(&mut self, d: Duration) -> bool {
            let end = self.now + d.as_secs();
            if let Some(t) = self.person_at {
                if t <= end {
                    self.now = t;
                    return false;
                }
            }
            self.waited.push(d.as_secs());
            self.now = end;
            true
        }
    }

    fn fake(answers: Vec<Attempt>, person_at: Option<u64>) -> Fake {
        Fake { answers, waited: vec![], now: 0, person_at, connects: 0 }
    }

    #[test]
    fn replay_connects_at_once_and_stops_on_success() {
        let mut f = fake(vec![Attempt::Connected], None);
        assert_eq!(replay(&mut f), ReplayEnd::Connected);
        assert_eq!(f.connects, 1);
        assert!(f.waited.is_empty());
    }

    #[test]
    fn replay_backs_off_like_android_until_a_route_carries() {
        let mut answers = vec![Attempt::NotYet; 7];
        answers.push(Attempt::Connected);
        let mut f = fake(answers, None);
        assert_eq!(replay(&mut f), ReplayEnd::Connected);
        assert_eq!(f.waited, vec![10, 20, 40, 80, 160, 300, 300]);
        assert_eq!(f.connects, 8);
    }

    #[test]
    fn replay_stops_when_the_person_acts() {
        // The person connects (or disconnects) 100 s in: during the wait
        // after the fourth attempt (0, 10, 30, 70; next at 150).
        let mut f = fake(vec![], Some(100));
        assert_eq!(replay(&mut f), ReplayEnd::Interrupted);
        assert_eq!(f.connects, 4);
        assert_eq!(f.now, 100);
        // Before the first attempt: nothing is tried at all.
        let mut f = fake(vec![], Some(0));
        assert_eq!(replay(&mut f), ReplayEnd::Interrupted);
        assert_eq!(f.connects, 0);
    }

    #[test]
    fn replay_gives_up_on_a_verdict_that_cannot_pass() {
        let mut f = fake(vec![Attempt::NotYet, Attempt::GaveUp("no_routes".into())], None);
        assert_eq!(replay(&mut f), ReplayEnd::GaveUp("no_routes".into()));
        assert_eq!(f.waited, vec![10]);
    }

    #[test]
    fn a_hold_retries_on_the_cadence_and_no_verdict_ends_it() {
        let mut answers = vec![Attempt::GaveUp("all_expired_or_revoked".into()); 7];
        answers.push(Attempt::Connected);
        let mut f = fake(answers, None);
        assert_eq!(retry_while_held(&mut f), ReplayEnd::Connected);
        assert_eq!(f.waited, vec![10, 20, 40, 80, 160, 300, 300, 300]);
        // The person disconnects before the first retry: none is made.
        let mut f = fake(vec![], Some(5));
        assert_eq!(retry_while_held(&mut f), ReplayEnd::Interrupted);
        assert_eq!(f.connects, 0);
    }
}
