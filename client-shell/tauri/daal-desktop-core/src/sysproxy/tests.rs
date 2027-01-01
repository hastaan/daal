//! specs/desktop-proxy-mode-v1.md §6.1, Rust items 9-18, with a fake
//! gsettings and a temporary state directory.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};

use super::gnome::{self, Cmd, GnomeBackend, GnomeSaved, Runner, KEYS};
use super::windows::{self, WinSaved};
use super::*;

/// A dconf in memory behind the fake gsettings.
#[derive(Default)]
struct Dconf {
    values: BTreeMap<(String, String), String>,
    calls: Vec<Cmd>,
    /// Fail the n-th `set` (1-based); 0 = never.
    fail_set_at: usize,
    sets: usize,
    /// Accept `set` and change nothing (in-memory gsettings).
    sticky: bool,
    /// Fail every `set` from the n-th on (1-based); 0 = never.
    fail_sets_from: usize,
    /// Fail every `get` once this many `set`s have run; 0 = never.
    fail_gets_after_sets: usize,
    /// At each `set`: was the marker on disk?
    marker_seen_at_set: Vec<bool>,
    state_dir: Option<PathBuf>,
}

impl Dconf {
    fn gnome_defaults() -> Dconf {
        let mut d = Dconf::default();
        let vals = [
            "'auto'",
            "['localhost', '127.0.0.0/8', '::1', 'corp.example']",
            "true",
            "'http://wpad.example/proxy.pac'",
            "'proxy.corp.example'",
            "3128",
            "'proxy.corp.example'",
            "3128",
            "'127.0.0.1'",
            "''",
        ];
        for (i, (s, k)) in KEYS.iter().enumerate() {
            d.values.insert((s.to_string(), k.to_string()), vals[i].to_string());
        }
        d
    }
    fn get(&self, s: &str, k: &str) -> String {
        self.values.get(&(s.to_string(), k.to_string())).cloned().unwrap_or_default()
    }
}

#[derive(Clone)]
struct FakeRunner(Arc<Mutex<Dconf>>);

impl Runner for FakeRunner {
    fn run(&mut self, cmd: &Cmd) -> Result<String, Fail> {
        let mut d = self.0.lock().unwrap();
        d.calls.push(cmd.clone());
        assert_eq!(cmd.program, "gsettings");
        assert_eq!(cmd.env, vec![("GSETTINGS_BACKEND", "dconf")], "every call runs with dconf");
        let a: Vec<&str> = cmd.args.iter().map(|s| s.as_str()).collect();
        match a.as_slice() {
            ["get", s, k] => {
                if d.fail_gets_after_sets != 0 && d.sets >= d.fail_gets_after_sets {
                    return Err(Fail);
                }
                Ok(format!("{}\n", d.get(s, k)))
            }
            ["set", s, k, v] => {
                d.sets += 1;
                let seen = d.state_dir.as_ref().map(|p| marker::exists(p)).unwrap_or(false);
                d.marker_seen_at_set.push(seen);
                if d.fail_set_at == d.sets || (d.fail_sets_from != 0 && d.sets >= d.fail_sets_from) {
                    return Err(Fail);
                }
                if !d.sticky {
                    d.values.insert((s.to_string(), k.to_string()), v.to_string());
                }
                Ok(String::new())
            }
            ["list-keys", _] => Ok("mode\n".into()),
            _ => Err(Fail),
        }
    }
}

struct FakeFactory {
    d: Option<Arc<Mutex<Dconf>>>,
}

impl Factory for FakeFactory {
    fn current(&self) -> Option<Box<dyn Backend>> {
        self.d.as_ref().map(|d| Box::new(GnomeBackend::new(FakeRunner(d.clone()))) as Box<dyn Backend>)
    }
    fn for_kind(&self, k: BackendKind) -> Option<Box<dyn Backend>> {
        if k == BackendKind::Gnome {
            self.current()
        } else {
            None
        }
    }
}

struct Rig {
    _tmp: tempfile::TempDir,
    paths: Paths,
    d: Arc<Mutex<Dconf>>,
}

fn rig() -> Rig {
    let tmp = tempfile::tempdir().unwrap();
    let state = tmp.path().join("state");
    std::fs::create_dir_all(&state).unwrap();
    let mut dc = Dconf::gnome_defaults();
    dc.state_dir = Some(state.clone());
    let paths = Paths {
        state_dir: state,
        login_entry: Some(tmp.path().join("autostart").join("daal-proxy-restore.desktop")),
        exe: Some(tmp.path().join("no-such-daal")),
        run_once: false,
    };
    Rig { _tmp: tmp, paths, d: Arc::new(Mutex::new(dc)) }
}

impl Rig {
    fn backend(&self) -> GnomeBackend<FakeRunner> {
        GnomeBackend::new(FakeRunner(self.d.clone()))
    }
    fn snapshot(&self) -> Vec<String> {
        let d = self.d.lock().unwrap();
        KEYS.iter().map(|(s, k)| d.get(s, k)).collect()
    }
    fn owner(&self) -> Owner {
        Owner::new(self.paths.clone(), Box::new(FakeFactory { d: Some(self.d.clone()) }))
    }
    fn entry_exists(&self) -> bool {
        self.paths.login_entry.as_ref().unwrap().exists()
    }
}

const L: Listen = Listen { port: 23456 };

// ---- 9: the GNOME round trip ------------------------------------------

#[test]
fn gnome_round_trip_with_exact_argv() {
    let r = rig();
    let before = r.snapshot();
    let mut b = r.backend();
    apply(&mut b, &r.paths, L).unwrap();
    {
        let d = r.d.lock().unwrap();
        assert_eq!(d.get("org.gnome.system.proxy", "mode"), "'manual'");
        assert_eq!(d.get("org.gnome.system.proxy.http", "host"), "'127.0.0.1'");
        assert_eq!(d.get("org.gnome.system.proxy.http", "port"), "23456");
        assert_eq!(d.get("org.gnome.system.proxy.https", "host"), "'127.0.0.1'");
        assert_eq!(d.get("org.gnome.system.proxy.https", "port"), "23456");
        // SOCKS and FTP cleared while on.
        assert_eq!(d.get("org.gnome.system.proxy.socks", "host"), "''");
        assert_eq!(d.get("org.gnome.system.proxy.ftp", "host"), "''");
        assert_eq!(d.get("org.gnome.system.proxy", "use-same-proxy"), "false");
        assert_eq!(d.get("org.gnome.system.proxy", "autoconfig-url"), "''");
        assert_eq!(
            d.get("org.gnome.system.proxy", "ignore-hosts"),
            "['localhost', '127.0.0.0/8', '::1', '10.0.0.0/8', '172.16.0.0/12', '192.168.0.0/16', \
             '169.254.0.0/16', 'fe80::/10', 'fc00::/7', '*.local', '*.ir']"
        );
        // The exact argv of the writes, mode last.
        let sets: Vec<Vec<String>> =
            d.calls.iter().filter(|c| c.args[0] == "set").map(|c| c.args.clone()).collect();
        let want: Vec<Vec<String>> = [
            ["set", "org.gnome.system.proxy.http", "host", "'127.0.0.1'"],
            ["set", "org.gnome.system.proxy.http", "port", "23456"],
            ["set", "org.gnome.system.proxy.https", "host", "'127.0.0.1'"],
            ["set", "org.gnome.system.proxy.https", "port", "23456"],
            ["set", "org.gnome.system.proxy.socks", "host", "''"],
            ["set", "org.gnome.system.proxy.ftp", "host", "''"],
            ["set", "org.gnome.system.proxy", "use-same-proxy", "false"],
            ["set", "org.gnome.system.proxy", "autoconfig-url", "''"],
            ["set", "org.gnome.system.proxy", "ignore-hosts", &gnome::ignore_hosts()],
            ["set", "org.gnome.system.proxy", "mode", "'manual'"],
        ]
        .iter()
        .map(|a| a.iter().map(|s| s.to_string()).collect())
        .collect();
        assert_eq!(sets, want);
        let first_get = &d.calls[0].args;
        assert_eq!(first_get, &vec!["get".to_string(), "org.gnome.system.proxy".into(), "mode".into()]);
    }
    assert!(marker::exists(&r.paths.state_dir));
    assert!(r.entry_exists());
    assert_eq!(restore(&mut b, &r.paths), Restored::Restored);
    assert_eq!(r.snapshot(), before, "every saved key is back, the SOCKS host included");
    assert!(!marker::exists(&r.paths.state_dir));
    assert!(!r.entry_exists());
    // Idempotent.
    assert_eq!(restore(&mut b, &r.paths), Restored::Nothing);
}

#[test]
fn gnome_desktops_by_name() {
    for x in ["GNOME", "ubuntu:GNOME", "Unity", "X-Cinnamon", "Budgie:GNOME", "MATE"] {
        assert!(gnome::is_gnome_desktop(x), "{x}");
    }
    for x in ["KDE", "XFCE", "LXQt", "", "sway", "GNOME-Flashback-ish"] {
        assert!(!gnome::is_gnome_desktop(x), "{x}");
    }
}

// ---- 10: a restore that does not take; the wipe; the lock -------------

#[test]
fn restore_whose_readback_is_still_ours_keeps_marker_and_entry() {
    let r = rig();
    let mut b = r.backend();
    apply(&mut b, &r.paths, L).unwrap();
    r.d.lock().unwrap().sticky = true;
    assert_eq!(restore(&mut b, &r.paths), Restored::Failed);
    assert!(marker::exists(&r.paths.state_dir));
    assert!(r.entry_exists());
}

#[test]
fn wipe_restores_first_and_writes_direct_when_that_fails() {
    // Works: restored, marker and entry gone.
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    assert_eq!(o.restore_for_wipe(), Restored::Restored);
    assert_eq!(r.snapshot(), before);
    assert!(!marker::exists(&r.paths.state_dir) && !r.entry_exists());
    // Nothing is written after the wipe.
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Off);

    // Fails: "direct" is written, and marker and entry go anyway.
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    {
        let mut d = r.d.lock().unwrap();
        // Every later set fails except the one after the restore's ten.
        d.fail_set_at = d.sets + 1;
    }
    assert_eq!(o.restore_for_wipe(), Restored::Failed);
    let d = r.d.lock().unwrap();
    let last = d.calls.last().unwrap();
    assert_eq!(last.args, vec!["set", "org.gnome.system.proxy", "mode", "'none'"]);
    assert_eq!(d.get("org.gnome.system.proxy", "mode"), "'none'");
    drop(d);
    assert!(!marker::exists(&r.paths.state_dir) && !r.entry_exists());
}

#[test]
fn a_second_owner_writes_nothing_and_restore_proxy_waits_for_the_first() {
    let r = rig();
    let first = r.owner();
    assert!(first.is_owner());
    first.set_intent_on(L);
    first.tick(EngineView::Carrying);
    let calls_before = r.d.lock().unwrap().calls.len();

    let second = r.owner();
    assert!(!second.is_owner());
    second.set_intent_on(L);
    second.tick(EngineView::Carrying);
    assert_eq!(second.status().system, System::NotSet);
    assert_eq!(second.status().code, Some(Code::NoBackend));
    // `--restore-proxy` while a running Daal holds the lock: nothing.
    assert_eq!(second.recover(), Restored::Nothing);
    second.set_intent_off();
    assert_eq!(r.d.lock().unwrap().calls.len(), calls_before, "the second owner ran nothing");
    assert!(marker::exists(&r.paths.state_dir));

    drop(first);
    // Another test of this binary spawning `sh` at this moment holds a
    // copy of every descriptor (the lock's too) until its child execs:
    // a moment, so try again for a bit.
    let mut third = r.owner();
    for _ in 0..100 {
        if third.is_owner() {
            break;
        }
        std::thread::sleep(std::time::Duration::from_millis(10));
        third = r.owner();
    }
    assert!(third.is_owner(), "the lock goes with the owner that held it");
    assert_eq!(third.recover(), Restored::Restored);
}

// ---- 11: the marker before the first write ----------------------------

#[test]
fn marker_is_on_disk_before_the_first_write() {
    let r = rig();
    let before = r.snapshot();
    r.d.lock().unwrap().fail_set_at = 1;
    let mut b = r.backend();
    assert_eq!(apply(&mut b, &r.paths, L), Err(Code::WriteFailed));
    let d = r.d.lock().unwrap();
    assert_eq!(d.marker_seen_at_set.first(), Some(&true), "the marker was there at the first write");
    drop(d);
    assert_eq!(r.snapshot(), before);
    assert!(!marker::exists(&r.paths.state_dir));
}

#[test]
fn a_write_failing_half_way_is_put_back() {
    let r = rig();
    let before = r.snapshot();
    r.d.lock().unwrap().fail_set_at = 10; // the mode, the last write
    let mut b = r.backend();
    // Hosts written, mode not: every saved key is written back anyway.
    assert_eq!(apply(&mut b, &r.paths, L), Err(Code::WriteFailed));
    assert_eq!(r.snapshot(), before, "the half-write is undone");
    assert!(!marker::exists(&r.paths.state_dir));
}

// ---- 12: crash recovery -------------------------------------------------

#[test]
fn recovery_at_start() {
    // Marker, and the setting still ours: restored.
    let r = rig();
    let before = r.snapshot();
    apply(&mut r.backend(), &r.paths, L).unwrap();
    let o = r.owner();
    assert_eq!(o.recover(), Restored::Restored);
    assert!(o.status().recovered_at_start);
    assert_eq!(r.snapshot(), before);
    assert!(!r.entry_exists());

    // Marker, and the person changed the setting: left alone.
    let r = rig();
    apply(&mut r.backend(), &r.paths, L).unwrap();
    r.d.lock()
        .unwrap()
        .values
        .insert(("org.gnome.system.proxy".into(), "mode".into()), "'none'".into());
    let calls = r.d.lock().unwrap().sets;
    let o = r.owner();
    assert_eq!(o.recover(), Restored::LeftAlone);
    assert_eq!(r.d.lock().unwrap().sets, calls, "nothing written");
    assert!(!marker::exists(&r.paths.state_dir));
    assert!(!r.entry_exists());

    // No marker: nothing.
    let r = rig();
    let o = r.owner();
    assert_eq!(o.recover(), Restored::Nothing);
    assert!(r.d.lock().unwrap().calls.is_empty());
}

// ---- 13: never our own address as "previous" -----------------------------

#[test]
fn our_own_address_is_never_saved_as_previous() {
    // A crash left the setting on Daal, and the marker is gone too:
    // "direct" is saved.
    let r = rig();
    apply(&mut r.backend(), &r.paths, L).unwrap();
    marker::remove(&r.paths.state_dir);
    apply(&mut r.backend(), &r.paths, L).unwrap();
    let m = marker::read(&r.paths.state_dir).unwrap().unwrap();
    assert_eq!(m.saved, Saved::Gnome(GnomeSaved::direct()));

    // The marker is still there (and the port moved since): its values.
    let r = rig();
    let before = r.snapshot();
    apply(&mut r.backend(), &r.paths, L).unwrap();
    let moved = Listen { port: 24567 };
    apply(&mut r.backend(), &r.paths, moved).unwrap();
    let m = marker::read(&r.paths.state_dir).unwrap().unwrap();
    assert_eq!(m.saved, Saved::Gnome(GnomeSaved { values: before.clone() }));
    assert_eq!(m.our_listen, "127.0.0.1:24567");
    assert_eq!(restore(&mut r.backend(), &r.paths), Restored::Restored);
    assert_eq!(r.snapshot(), before);
}

// ---- 14, 15 --------------------------------------------------------------

#[test]
fn readback_mismatch_is_not_set_and_restored() {
    let r = rig();
    let before = r.snapshot();
    r.d.lock().unwrap().sticky = true;
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    let s = o.status();
    assert_eq!(s.system, System::NotSet);
    assert_eq!(s.code, Some(Code::ReadbackMismatch));
    assert_eq!(s.backend, Some(BackendKind::Gnome));
    assert_eq!(r.snapshot(), before);
    assert!(!marker::exists(&r.paths.state_dir));
    // Not retried every tick.
    let n = r.d.lock().unwrap().calls.len();
    o.tick(EngineView::Carrying);
    assert_eq!(r.d.lock().unwrap().calls.len(), n);
}

#[test]
fn no_backend_is_not_set_and_runs_nothing() {
    let r = rig();
    let o = Owner::new(r.paths.clone(), Box::new(FakeFactory { d: None }));
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    let s = o.status();
    assert_eq!((s.system, s.code, s.backend), (System::NotSet, Some(Code::NoBackend), None));
    assert!(r.d.lock().unwrap().calls.is_empty());
    assert!(!marker::exists(&r.paths.state_dir));
    o.set_intent_off();
    assert_eq!(o.status().system, System::Off);
}

// ---- 16: Windows, the pure parts ------------------------------------------

#[test]
fn windows_strings_flags_and_saved_state() {
    assert_eq!(windows::server_for(L), "http=127.0.0.1:23456;https=127.0.0.1:23456");
    assert_eq!(
        windows::bypass_list(),
        "localhost;127.*;10.*;172.16.*;172.17.*;172.18.*;172.19.*;172.20.*;172.21.*;172.22.*;\
         172.23.*;172.24.*;172.25.*;172.26.*;172.27.*;172.28.*;172.29.*;172.30.*;172.31.*;\
         192.168.*;169.254.*;[::1];*.local;*.ir;<local>"
    );
    assert_eq!(windows::FLAGS_ON, 0x3, "direct + proxy: auto-detect and PAC off");
    let ours = WinSaved::ours(L);
    assert!(ours.points_at(L));
    assert!(!ours.points_at(Listen { port: 23457 }));
    let off = WinSaved { flags: windows::PROXY_TYPE_DIRECT, ..ours.clone() };
    assert!(!off.points_at(L), "the proxy flag is off");
    let bare = WinSaved { server: "127.0.0.1:23456".into(), ..ours.clone() };
    assert!(bare.points_at(L));
    let other = WinSaved { server: "http=proxy.corp:8080".into(), ..ours.clone() };
    assert!(!other.points_at(L));
    let d = WinSaved::direct();
    assert_eq!(d.flags, windows::PROXY_TYPE_DIRECT | windows::PROXY_TYPE_AUTO_DETECT);
    // The marker's form.
    let m = Marker::new(Saved::Windows(other.clone()), L, 7);
    let j = serde_json::to_string(&m).unwrap();
    assert!(j.contains("\"backend\":\"windows\""), "{j}");
    let back: Marker = serde_json::from_str(&j).unwrap();
    assert_eq!(back, m);
}

// ---- 17: the watcher ---------------------------------------------------------

#[test]
fn windows_run_once_command() {
    use std::path::Path;
    assert_eq!(
        windows::run_once_command(Path::new(r"C:\Program Files\Daal\Daal.exe")).as_deref(),
        Some(r#""C:\Program Files\Daal\Daal.exe" --restore-proxy"#)
    );
    assert_eq!(windows::run_once_command(Path::new("")), None);
    assert_eq!(windows::run_once_command(Path::new("C:\\a\"b.exe")), None);
    let long = format!("C:\\{}.exe", "a".repeat(windows::RUN_ONCE_MAX));
    assert_eq!(windows::run_once_command(Path::new(&long)), None);
}

#[test]
fn decide_table() {
    use Decision::*;
    use EngineView::*;
    let mut idle = 0;
    assert_eq!(decide(false, false, Carrying, &mut idle), Restore);
    assert_eq!(decide(true, false, Carrying, &mut idle), Set);
    assert_eq!(decide(true, false, Trying, &mut idle), Hold);
    assert_eq!(decide(true, false, Idle, &mut idle), Hold, "one idle tick holds");
    assert_eq!(decide(true, false, Idle, &mut idle), Restore, "two end an attempt that set nothing");
    assert_eq!(decide(true, false, Idle, &mut idle), Restore);
    assert_eq!(decide(true, false, Trying, &mut idle), Hold);
    assert_eq!(idle, 0);
    assert_eq!(decide(true, false, Idle, &mut idle), Hold, "the count starts again");
    // Daal's setting stays for as long as the person wants Daal on.
    for _ in 0..1000 {
        assert_eq!(decide(true, true, Idle, &mut idle), Hold);
    }
    assert_eq!(decide(true, true, Carrying, &mut idle), Set);
    assert_eq!(decide(false, true, Idle, &mut idle), Restore);
}

#[test]
fn engine_view_from_diagnostics() {
    let v = |s: &str| engine_view(&serde_json::from_str(s).unwrap());
    assert_eq!(v(r#"{"route_running":true,"route_check":"ok","auto":{"state":"connected"}}"#), EngineView::Carrying);
    assert_eq!(v(r#"{"route_running":true,"route_check":"degraded"}"#), EngineView::Carrying);
    assert_eq!(v(r#"{"route_running":true,"route_check":"verifying"}"#), EngineView::Trying);
    assert_eq!(v(r#"{"route_running":true,"route_check":"failed"}"#), EngineView::Trying, "recheck pending");
    assert_eq!(v(r#"{"route_running":false,"route_check":"","auto":{"state":"trying"}}"#), EngineView::Trying);
    assert_eq!(v(r#"{"route_running":false,"route_check":"failed","auto":{"state":"failed"}}"#), EngineView::Idle);
    assert_eq!(v(r#"{}"#), EngineView::Idle);
}

#[test]
fn owner_sets_on_carry_and_holds_until_the_person_disconnects() {
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    // Connect: nothing is written until the route carries.
    o.set_intent_on(L);
    o.tick(EngineView::Trying);
    assert_eq!(o.status().system, System::Off);
    assert!(r.d.lock().unwrap().calls.is_empty());
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    // The route is lost and the engine tries again: held.
    o.tick(EngineView::Trying);
    assert_eq!(o.status().system, System::Held);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    assert!(!o.holding());
    // Every way failed and nothing runs: browsers stay pointed at Daal.
    let set = r.snapshot();
    for _ in 0..50 {
        o.tick(EngineView::Idle);
        assert_eq!(o.status().system, System::Held);
    }
    assert!(o.holding());
    assert_eq!(r.snapshot(), set);
    assert!(marker::exists(&r.paths.state_dir), "a crash now is still put right");
    // A new try that fails changes nothing.
    o.set_intent_on(L);
    o.tick(EngineView::Trying);
    o.tick(EngineView::Idle);
    o.tick(EngineView::Idle);
    assert_eq!((o.status().system, r.snapshot()), (System::Held, set.clone()));
    // It carries again by itself: set.
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    // Disconnect while held: restored at once.
    o.tick(EngineView::Idle);
    o.set_intent_off();
    assert_eq!(o.status().system, System::Off);
    assert!(!o.holding());
    assert_eq!(r.snapshot(), before);
}

/// The first connect never carried: the setting was never touched, so
/// browsing goes on as before Daal.
#[test]
fn a_connect_that_never_carried_blocks_nothing() {
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Trying);
    for _ in 0..5 {
        o.tick(EngineView::Idle);
    }
    assert_eq!(o.status().system, System::Off);
    assert!(!o.holding());
    assert_eq!(r.snapshot(), before);
}

/// The stored port was taken while browsers were held: the old one stays
/// set until the route carries on the new one.
#[test]
fn a_new_port_while_held_never_lets_browsers_go_direct() {
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    o.tick(EngineView::Idle);
    let held = r.snapshot();
    let l2 = Listen { port: L.port + 1 };
    o.set_intent_on(l2);
    o.tick(EngineView::Trying);
    assert_eq!((o.status().system, r.snapshot()), (System::Held, held));
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    assert_eq!(r.d.lock().unwrap().get("org.gnome.system.proxy.http", "port"), l2.port.to_string());
    o.set_intent_off();
    assert_eq!(r.snapshot(), before, "the person's own settings, not the old port");
}

#[test]
fn intent_off_while_a_connect_still_blocks_never_applies() {
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    // The connect call is still blocking; the person disconnects.
    o.set_intent_off();
    // The connect returns and pokes; the engine reads as carrying for a
    // moment (the clear_route has not landed yet).
    o.poke();
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Off);
    assert!(r.d.lock().unwrap().calls.iter().all(|c| c.args[0] != "set"));
}

#[test]
fn exit_restore_skips_a_held_mutex() {
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    {
        let _held = o.st.lock().unwrap();
        o.restore_on_panic(); // would deadlock if it waited
    }
    assert!(marker::exists(&r.paths.state_dir), "left for the start check");
    o.restore_on_panic();
    assert!(!marker::exists(&r.paths.state_dir));
}

/// An apply whose readback failed and whose undo failed too keeps the
/// marker, and the setting may still point at Daal. The state says
/// not_set; a disconnect must still put it back.
fn half_applied() -> (Rig, Vec<String>, Owner) {
    let r = rig();
    let before = r.snapshot();
    {
        let mut d = r.d.lock().unwrap();
        // Our ten writes land; the readback after them fails, and so
        // does every write of the undo.
        d.fail_gets_after_sets = 10;
        d.fail_sets_from = 11;
    }
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::NotSet);
    assert!(marker::exists(&r.paths.state_dir), "premise: the marker is kept");
    assert_ne!(r.snapshot(), before, "premise: the setting still points at Daal");
    {
        let mut d = r.d.lock().unwrap();
        d.fail_gets_after_sets = 0;
        d.fail_sets_from = 0;
    }
    (r, before, o)
}

#[test]
fn disconnect_restores_a_half_applied_setting() {
    let (r, before, o) = half_applied();
    o.set_intent_off();
    assert_eq!(r.snapshot(), before, "write_saved ran on disconnect");
    assert!(!marker::exists(&r.paths.state_dir) && !r.entry_exists());
    assert_eq!(o.status().system, System::Off);
}

#[test]
fn a_failed_leftover_restore_is_retried_by_the_watcher_not_every_tick() {
    let (r, before, o) = half_applied();
    // dconf is still broken for the disconnect: kept, still not_set.
    r.d.lock().unwrap().fail_sets_from = 1;
    o.set_intent_off();
    assert!(marker::exists(&r.paths.state_dir));
    assert_eq!(o.status().system, System::NotSet);
    let calls = r.d.lock().unwrap().calls.len();
    // The next Restore ticks wait; they run nothing.
    for _ in 0..LEFTOVER_RETRY_TICKS - 1 {
        o.tick(EngineView::Idle);
    }
    assert_eq!(r.d.lock().unwrap().calls.len(), calls, "no gsettings while waiting");
    // dconf is back; the next tick tries again and restores.
    r.d.lock().unwrap().fail_sets_from = 0;
    o.tick(EngineView::Idle);
    assert_eq!(r.snapshot(), before);
    assert!(!marker::exists(&r.paths.state_dir));
    assert_eq!(o.status().system, System::Off);
}

#[test]
fn a_failed_recover_at_start_is_retried_by_the_watcher() {
    let r = rig();
    let before = r.snapshot();
    apply(&mut r.backend(), &r.paths, L).unwrap();
    r.d.lock().unwrap().fail_sets_from = 1; // dconf not up yet at login
    let o = r.owner();
    assert_eq!(o.recover(), Restored::Failed);
    assert_eq!(o.status().system, System::Off);
    r.d.lock().unwrap().fail_sets_from = 0;
    o.tick(EngineView::Idle);
    assert_eq!(r.snapshot(), before);
    assert!(!marker::exists(&r.paths.state_dir));
}

#[test]
fn a_panic_restores_but_keeps_the_intent() {
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    o.restore_on_panic();
    assert_eq!(r.snapshot(), before, "put back at once");
    // The process survived (a worker thread panicked) and the route
    // still carries: the proxy is set again, not left direct.
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    o.set_intent_off();
    assert_eq!(r.snapshot(), before);
}

#[test]
fn a_new_port_while_still_set_is_put_back_and_applied_again() {
    let r = rig();
    let before = r.snapshot();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    // A disconnect whose restore failed: still set.
    r.d.lock().unwrap().sticky = true;
    o.set_intent_off();
    assert_eq!(o.status().system, System::Set);
    r.d.lock().unwrap().sticky = false;
    // The next connect has another port: the old one is put back first.
    let l2 = Listen { port: L.port + 1 };
    o.set_intent_on(l2);
    assert_eq!(r.snapshot(), before);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    let d = r.d.lock().unwrap();
    assert_eq!(d.get("org.gnome.system.proxy.http", "port"), (L.port + 1).to_string());
}

#[test]
fn wipe_with_an_unreadable_marker_writes_direct() {
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    std::fs::write(r.paths.state_dir.join(marker::MARKER_FILE), b"not a marker").unwrap();
    assert_eq!(o.restore_for_wipe(), Restored::Failed);
    let d = r.d.lock().unwrap();
    assert_eq!(d.get("org.gnome.system.proxy", "mode"), "'none'");
    drop(d);
    assert!(!o.is_owner(), "the lock is let go before the directory is deleted");
    o.after_wipe();
    assert!(o.is_owner());
}

// ---- 18: the restore-at-login entry --------------------------------------------

/// What a desktop launcher runs for the entry's Exec line: the string
/// escapes undone (`\\` -> `\`), `%%` -> `%`; what is left is quoted
/// exactly as POSIX sh quotes, so `sh -c` parses it the same way.
fn exec_of(entry_text: &str) -> String {
    let line = entry_text.lines().find_map(|l| l.strip_prefix("Exec=")).unwrap();
    line.replace("\\\\", "\\").replace("%%", "%")
}

fn fake_gsettings(dir: &Path, mode: &str, host: &str, port: &str) -> PathBuf {
    let bin = dir.join("bin");
    std::fs::create_dir_all(&bin).unwrap();
    let db = dir.join("db");
    std::fs::create_dir_all(&db).unwrap();
    std::fs::write(db.join("org.gnome.system.proxy.mode"), format!("{mode}\n")).unwrap();
    std::fs::write(db.join("org.gnome.system.proxy.http.host"), format!("{host}\n")).unwrap();
    std::fs::write(db.join("org.gnome.system.proxy.http.port"), format!("{port}\n")).unwrap();
    let script = format!(
        "#!/bin/sh\n[ \"$GSETTINGS_BACKEND\" = dconf ] || exit 3\nDB='{}'\ncase \"$1\" in\n get) cat \"$DB/$2.$3\";;\n set) printf '%s\\n' \"$4\" > \"$DB/$2.$3\";;\n *) exit 2;;\nesac\n",
        db.display()
    );
    let g = bin.join("gsettings");
    std::fs::write(&g, script).unwrap();
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&g, std::fs::Permissions::from_mode(0o755)).unwrap();
    }
    bin
}

#[cfg(unix)]
#[test]
fn login_entry_written_with_the_marker_and_its_fallback_runs_under_sh() {
    let r = rig();
    let mut b = r.backend();
    apply(&mut b, &r.paths, L).unwrap();
    let entry = r.paths.login_entry.clone().unwrap();
    let text = std::fs::read_to_string(&entry).unwrap();
    assert!(text.starts_with("[Desktop Entry]\nType=Application\n"));
    assert!(text.contains("\nExec=sh -c \""));
    // Saved mode was 'auto': the fallback puts 'auto' back.
    let exec = exec_of(&text);

    // Daal is gone (the exe does not exist) and the setting is still ours.
    let tmp = tempfile::tempdir().unwrap();
    let bin = fake_gsettings(tmp.path(), "'manual'", "'127.0.0.1'", "23456");
    let path = format!("{}:/usr/bin:/bin", bin.display());
    let st = std::process::Command::new("sh").arg("-c").arg(&exec).env("PATH", &path).status().unwrap();
    assert!(st.success());
    let mode = std::fs::read_to_string(tmp.path().join("db/org.gnome.system.proxy.mode")).unwrap();
    assert_eq!(mode.trim(), "'auto'");
    assert!(!entry.exists(), "the entry deletes itself");

    // The person set another proxy since: the mode is left alone.
    std::fs::write(&entry, &text).unwrap();
    let tmp = tempfile::tempdir().unwrap();
    let bin = fake_gsettings(tmp.path(), "'manual'", "'proxy.corp.example'", "3128");
    let path = format!("{}:/usr/bin:/bin", bin.display());
    let st = std::process::Command::new("sh").arg("-c").arg(&exec).env("PATH", &path).status().unwrap();
    assert!(st.success());
    let mode = std::fs::read_to_string(tmp.path().join("db/org.gnome.system.proxy.mode")).unwrap();
    assert_eq!(mode.trim(), "'manual'");
    assert!(!entry.exists());

    // Same port, but a different host: left alone too.
    std::fs::write(&entry, &text).unwrap();
    let tmp = tempfile::tempdir().unwrap();
    let bin = fake_gsettings(tmp.path(), "'manual'", "'10.0.0.1'", "23456");
    let path = format!("{}:/usr/bin:/bin", bin.display());
    std::process::Command::new("sh").arg("-c").arg(&exec).env("PATH", &path).status().unwrap();
    let mode = std::fs::read_to_string(tmp.path().join("db/org.gnome.system.proxy.mode")).unwrap();
    assert_eq!(mode.trim(), "'manual'");

    // Removed with the marker.
    std::fs::write(&entry, &text).unwrap();
    assert_eq!(restore(&mut b, &r.paths), Restored::Restored);
    assert!(!entry.exists());
}

#[cfg(unix)]
#[test]
fn login_entry_runs_daal_when_it_is_there() {
    let tmp = tempfile::tempdir().unwrap();
    let exe = tmp.path().join("da al$`\"\\%x"); // a path that needs every escape
    let out = tmp.path().join("ran");
    std::fs::write(&exe, format!("#!/bin/sh\necho \"$1\" > '{}'\n", out.display())).unwrap();
    {
        use std::os::unix::fs::PermissionsExt;
        std::fs::set_permissions(&exe, std::fs::Permissions::from_mode(0o755)).unwrap();
    }
    let entry = tmp.path().join("e.desktop");
    let text = gnome::login_entry_text(&exe, &entry, "'none'", 23456).unwrap();
    let st = std::process::Command::new("sh").arg("-c").arg(exec_of(&text)).status().unwrap();
    assert!(st.success());
    assert_eq!(std::fs::read_to_string(&out).unwrap().trim(), "--restore-proxy");
    assert!(gnome::login_entry_text(Path::new("/a\nb"), &entry, "'none'", 1).is_none());
}

#[test]
fn fallback_mode_never_puts_manual_back() {
    let mut g = GnomeSaved::direct();
    assert_eq!(g.fallback_mode(), "'none'");
    g.values[0] = "'auto'".into();
    assert_eq!(g.fallback_mode(), "'auto'");
    g.values[0] = "'manual'".into();
    assert_eq!(g.fallback_mode(), "'none'");
}

// ---- odds and ends ----------------------------------------------------------------

#[test]
fn listen_parses_loopback_only() {
    assert_eq!(Listen::parse("127.0.0.1:23456"), Some(L));
    assert_eq!(L.to_string(), "127.0.0.1:23456");
    for bad in ["", "0.0.0.0:23456", "127.0.0.1:", "127.0.0.1:80", "127.0.0.1:+5", "127.0.0.1:99999", "localhost:23456"] {
        assert_eq!(Listen::parse(bad), None, "{bad}");
    }
}

#[test]
fn port_file_round_trip() {
    let tmp = tempfile::tempdir().unwrap();
    assert_eq!(marker::read_port(tmp.path()), None);
    marker::write_port(tmp.path(), 23456).unwrap();
    assert_eq!(marker::read_port(tmp.path()), Some(23456));
    std::fs::write(tmp.path().join(marker::PORT_FILE), "{\"port\":80}").unwrap();
    assert_eq!(marker::read_port(tmp.path()), None);
}

#[test]
fn an_unreadable_marker_is_removed_not_trusted() {
    let r = rig();
    std::fs::write(r.paths.state_dir.join(marker::MARKER_FILE), "not json").unwrap();
    let o = r.owner();
    assert_eq!(o.recover(), Restored::Failed);
    assert!(!marker::exists(&r.paths.state_dir));
    assert!(r.d.lock().unwrap().sets == 0);
}

// ---- desktop packaging M1.3: the login race ---------------------------

/// The lock as `--restore-proxy` holds it: a bare flock on the file.
fn hold_lock(state_dir: &std::path::Path) -> std::fs::File {
    std::fs::create_dir_all(state_dir).unwrap();
    let f = std::fs::OpenOptions::new()
        .create(true)
        .truncate(false)
        .write(true)
        .open(state_dir.join(LOCK_FILE))
        .unwrap();
    f.try_lock().unwrap();
    f
}

#[test]
fn owner_new_waits_for_a_lock_released_after_300ms() {
    let r = rig();
    let held = hold_lock(&r.paths.state_dir);
    let t = std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(300));
        drop(held);
    });
    let start = std::time::Instant::now();
    let o = Owner::new_waiting(
        r.paths.clone(),
        Box::new(FakeFactory { d: Some(r.d.clone()) }),
        START_LOCK_WAIT,
    );
    t.join().unwrap();
    assert!(o.is_owner(), "the start waited for the restore to let go");
    let took = start.elapsed();
    assert!(took >= std::time::Duration::from_millis(250), "{took:?}");
    assert!(took < START_LOCK_WAIT, "{took:?}");
}

#[test]
fn a_non_owner_takes_the_lock_once_it_is_free_and_then_sets_the_proxy() {
    let r = rig();
    let held = hold_lock(&r.paths.state_dir);
    let o = r.owner();
    assert!(!o.is_owner());
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::NotSet, "still held: nothing written");
    drop(held);
    // The next carrying tick takes the lock and sets the proxy (a
    // `sh` spawned by another test may hold a copy for a moment).
    o.set_intent_on(L);
    for _ in 0..100 {
        o.tick(EngineView::Carrying);
        if o.status().system == System::Set {
            break;
        }
        std::thread::sleep(std::time::Duration::from_millis(10));
        o.set_intent_on(L);
    }
    assert!(o.is_owner());
    assert_eq!(o.status().system, System::Set);
    o.set_intent_off();
    assert_eq!(o.status().system, System::Off);
}

/// `--restore-proxy` answers 0 only when nothing of Daal's is left set:
/// the uninstaller deletes the restore-at-logon entry on 0 alone.
#[test]
fn restore_proxy_exit_code_is_zero_only_when_nothing_is_left() {
    assert_eq!(restore_exit_code(true, Restored::Restored, false), RESTORE_OK);
    assert_eq!(restore_exit_code(true, Restored::LeftAlone, false), RESTORE_OK);
    assert_eq!(restore_exit_code(true, Restored::Nothing, false), RESTORE_OK);
    assert_eq!(restore_exit_code(true, Restored::Nothing, true), RESTORE_FAILED);
    assert_eq!(restore_exit_code(true, Restored::Failed, true), RESTORE_FAILED);
    assert_eq!(restore_exit_code(true, Restored::NoBackend, true), RESTORE_FAILED);
    // An unreadable marker is removed but still a failure for this run.
    assert_eq!(restore_exit_code(true, Restored::Failed, false), RESTORE_FAILED);
    for r in [Restored::Nothing, Restored::Restored, Restored::LeftAlone, Restored::Failed, Restored::NoBackend] {
        assert_eq!(restore_exit_code(false, r, false), RESTORE_NO_LOCK, "{r:?}");
    }
}

// ---- the restore entry while connected (M6 fix, RunOnce race) ---------

#[test]
fn the_entry_is_written_again_only_while_the_setting_is_daals() {
    use EntryState::*;
    for s in [System::Set, System::Held] {
        assert!(rearm_login_entry(s, true, Missing), "{s:?}");
        assert!(!rearm_login_entry(s, true, Present), "{s:?}: present is left alone");
        assert!(!rearm_login_entry(s, true, Unknown), "{s:?}: unreadable is left alone");
        assert!(!rearm_login_entry(s, false, Missing), "{s:?}: no marker, nothing of ours to restore");
    }
    for s in [System::Off, System::NotSet] {
        assert!(!rearm_login_entry(s, true, Missing), "{s:?}: released, the entry stays gone");
    }
}

#[test]
fn run_once_value_is_ours_only_for_this_program() {
    let exe = Path::new(r"C:\Users\u\AppData\Local\Daal\daal-desktop.exe");
    let want = windows::run_once_command(exe).unwrap();
    assert!(windows::run_once_is_ours(Some(&want), exe));
    assert!(!windows::run_once_is_ours(None, exe), "gone");
    assert!(!windows::run_once_is_ours(Some(""), exe), "another type or too long");
    let other = windows::run_once_command(Path::new(r"C:\Old\daal-desktop.exe")).unwrap();
    assert!(!windows::run_once_is_ours(Some(&other), exe), "an older install's path");
}

/// The race seen at a Windows logon, with the Linux entry standing in
/// for RunOnce: something deletes the entry while Daal holds the
/// setting; the next tick writes it again. After a disconnect it is not
/// written again.
#[cfg(unix)]
#[test]
fn a_deleted_entry_comes_back_on_the_next_tick_while_connected() {
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    assert_eq!(o.tick(EngineView::Carrying), Decision::Set);
    assert!(r.entry_exists());
    let text = std::fs::read_to_string(r.paths.login_entry.as_ref().unwrap()).unwrap();

    std::fs::remove_file(r.paths.login_entry.as_ref().unwrap()).unwrap();
    o.tick(EngineView::Carrying);
    assert!(r.entry_exists(), "written again while set");
    assert_eq!(std::fs::read_to_string(r.paths.login_entry.as_ref().unwrap()).unwrap(), text);

    // Held (the engine is trying again): still Daal's setting.
    std::fs::remove_file(r.paths.login_entry.as_ref().unwrap()).unwrap();
    assert_eq!(o.tick(EngineView::Trying), Decision::Hold);
    assert!(r.entry_exists(), "written again while held");

    o.set_intent_off();
    assert!(!r.entry_exists() && !marker::exists(&r.paths.state_dir));
    o.tick(EngineView::Idle);
    assert!(!r.entry_exists(), "released: nothing to keep");
}

/// Linux checks the entry's text, as Windows checks the RunOnce command:
/// an entry left by another install (an older AppImage's path) is not
/// this program's, and the next tick writes this one.
#[cfg(unix)]
#[test]
fn a_stale_entry_is_rewritten_while_connected() {
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    let path = r.paths.login_entry.clone().unwrap();
    let ours = std::fs::read_to_string(&path).unwrap();
    let m = marker::read(&r.paths.state_dir).unwrap().unwrap();
    assert_eq!(login_entry_state(&r.paths, &m), EntryState::Present);

    let stale = ours.replace("no-such-daal", "Daal-0.8.AppImage");
    assert_ne!(stale, ours);
    std::fs::write(&path, &stale).unwrap();
    assert_eq!(login_entry_state(&r.paths, &m), EntryState::Missing, "another program's entry");
    o.tick(EngineView::Carrying);
    assert_eq!(std::fs::read_to_string(&path).unwrap(), ours, "this program's entry again");
}

/// A program path the entry cannot hold: there is never an entry to
/// write, so it is not "missing" (no retry and no "written again" every
/// tick).
#[cfg(unix)]
#[test]
fn an_entry_that_cannot_be_written_is_not_missing() {
    let mut r = rig();
    r.paths.exe = Some(r._tmp.path().join("da\nal"));
    let o = r.owner();
    o.set_intent_on(L);
    assert_eq!(o.tick(EngineView::Carrying), Decision::Set);
    assert_eq!(o.status().system, System::Set);
    assert!(!r.entry_exists());
    let m = marker::read(&r.paths.state_dir).unwrap().unwrap();
    assert_eq!(login_entry_state(&r.paths, &m), EntryState::Unknown);
}

/// A write that keeps failing is tried again every
/// LEFTOVER_RETRY_TICKS-th tick, not on each one.
#[cfg(unix)]
#[test]
fn a_failed_entry_write_waits_before_the_next_try() {
    let r = rig();
    use std::os::unix::fs::PermissionsExt;
    let dir = r.paths.login_entry.as_ref().unwrap().parent().unwrap().to_path_buf();
    // A read-only autostart folder: the entry reads as missing and every
    // write fails.
    std::fs::create_dir_all(&dir).unwrap();
    std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o500)).unwrap();
    if std::fs::write(dir.join("probe"), b"").is_ok() {
        return; // root ignores the mode: nothing to test here
    }
    let o = r.owner();
    o.set_intent_on(L);
    // Applies (its own write fails), then the tick's check finds the
    // entry missing and its rewrite fails too: wait.
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::Set);
    assert!(!r.entry_exists());
    std::fs::set_permissions(&dir, std::fs::Permissions::from_mode(0o700)).unwrap();
    for i in 0..LEFTOVER_RETRY_TICKS - 1 {
        o.tick(EngineView::Carrying);
        assert!(!r.entry_exists(), "tick {i}: tried again too soon");
    }
    o.tick(EngineView::Carrying);
    assert!(r.entry_exists(), "tried again after the wait");
}

/// A second Daal that does not hold the lock never writes the entry
/// (a real `--restore-proxy` holds it, or the first Daal does).
#[cfg(unix)]
#[test]
fn only_the_owner_keeps_the_entry() {
    let r = rig();
    let first = r.owner();
    first.set_intent_on(L);
    first.tick(EngineView::Carrying);
    std::fs::remove_file(r.paths.login_entry.as_ref().unwrap()).unwrap();
    let second = r.owner();
    assert!(!second.is_owner());
    second.set_intent_on(L);
    second.tick(EngineView::Carrying);
    assert!(!r.entry_exists(), "the second Daal wrote nothing");
    first.tick(EngineView::Carrying);
    assert!(r.entry_exists());
}

// ---- a connect waits for the setting (M6 fix, `daal connect` raced) ---

#[test]
fn wait_settled_returns_once_the_watcher_has_set_the_proxy() {
    let r = rig();
    let o = Arc::new(r.owner());
    o.set_intent_on(L);
    let w = o.clone();
    let ticker = std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(150));
        w.tick(EngineView::Carrying);
    });
    let t0 = std::time::Instant::now();
    assert_eq!(o.wait_settled(std::time::Duration::from_secs(5)), System::Set);
    assert!(t0.elapsed() >= std::time::Duration::from_millis(140), "answered before the setting was written");
    assert!(r.snapshot()[0].contains("manual"), "the setting is in place when it returns");
    ticker.join().unwrap();
    // Already set: at once.
    let t0 = std::time::Instant::now();
    assert_eq!(o.wait_settled(std::time::Duration::from_secs(5)), System::Set);
    assert!(t0.elapsed() < std::time::Duration::from_secs(1));
}

#[test]
fn wait_settled_reports_a_failed_apply_and_gives_up_after_its_time() {
    // No backend on this desktop: the tick after the connect says so.
    let r = rig();
    let o = Arc::new(Owner::new(r.paths.clone(), Box::new(FakeFactory { d: None })));
    o.set_intent_on(L);
    let w = o.clone();
    let ticker = std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_millis(50));
        w.tick(EngineView::Carrying);
    });
    assert_eq!(o.wait_settled(std::time::Duration::from_secs(5)), System::NotSet);
    ticker.join().unwrap();

    // Nothing ticks (the route does not carry yet): Off after the wait.
    let r = rig();
    let o = r.owner();
    o.set_intent_on(L);
    let t0 = std::time::Instant::now();
    assert_eq!(o.wait_settled(std::time::Duration::from_millis(200)), System::Off);
    assert!(t0.elapsed() >= std::time::Duration::from_millis(200));

    // Nothing wanted: at once.
    let r = rig();
    let o = r.owner();
    assert_eq!(o.wait_settled(std::time::Duration::from_secs(5)), System::Off);
}

/// The failing tick came before the wait began (the 2 s tick fired
/// while the connect was still returning): answered at once, not after
/// the whole wait, since nothing will try again for this connect.
#[test]
fn wait_settled_answers_at_once_for_an_apply_that_failed_before_it() {
    let r = rig();
    let o = Owner::new(r.paths.clone(), Box::new(FakeFactory { d: None }));
    o.set_intent_on(L);
    o.tick(EngineView::Carrying);
    assert_eq!(o.status().system, System::NotSet);
    let t0 = std::time::Instant::now();
    assert_eq!(o.wait_settled(std::time::Duration::from_secs(5)), System::NotSet);
    assert!(t0.elapsed() < std::time::Duration::from_secs(1), "sat out the wait: {:?}", t0.elapsed());

    // A new connect clears it: the wait is for this connect's apply again.
    o.set_intent_on(L);
    let t0 = std::time::Instant::now();
    assert_eq!(o.wait_settled(std::time::Duration::from_millis(200)), System::NotSet);
    assert!(t0.elapsed() >= std::time::Duration::from_millis(200));
}
