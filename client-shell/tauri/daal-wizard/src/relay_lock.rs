//! One change to a relay at a time (reviews S-1 and H3-RACE).
//!
//! The screens run the move, "Send the update", the give-back of a kept
//! address, the app-open pass and the commands that sign the pack again
//! on the blocking pool, so two of them can run at once. Without this
//! lock, a send that read the old pack can upload its document after a
//! move uploaded the new one, and R2 then serves the old pack again; the
//! app-open pass can send documents for a move's new pack that the move
//! then undoes; and a give-back can write the kept list over an entry a
//! move just added. Each of those cuts people off.
//!
//! The lock is per relay and per database (two wizard contexts on two
//! databases, as tests make, never wait on each other). The thread that
//! holds it may take it again: a move signs and sends the update, and
//! both of those take it too. A guard is released when it is dropped,
//! also when the code under it panics.
//!
//! [`hold`] waits. [`try_hold`] does not: the app-open pass skips a relay
//! whose lock is held and comes back on the next open.
//!
//! A reader that must not judge a relay in the middle of a change (the
//! health check, wave 12) takes no lock: it waits with [`wait_free`]
//! until no other thread holds the relay, and asks [`held_by_other`]
//! afterwards whether a change started while it looked. It never holds
//! anything back, so the app-open pass is never skipped because of it.

use std::sync::{Condvar, Mutex, MutexGuard};
use std::thread::ThreadId;

use crate::commands::WizardCtx;

/// (database, relay id).
type Key = (usize, i64);

/// Who holds which relay, and how many times over.
static HELD: Mutex<Vec<(Key, ThreadId, u32)>> = Mutex::new(Vec::new());
/// Woken when a relay is let go.
static FREED: Condvar = Condvar::new();

fn held() -> MutexGuard<'static, Vec<(Key, ThreadId, u32)>> {
    // The list is only changed in small steps that cannot panic, so a
    // poisoned lock still holds a true list.
    HELD.lock().unwrap_or_else(|p| p.into_inner())
}

fn key_of(ctx: &WizardCtx, operator_id: i64) -> Key {
    (std::sync::Arc::as_ptr(&ctx.db) as *const () as usize, operator_id)
}

/// The lock on one relay, held until dropped. Not `Send`: it is let go on
/// the thread that took it, which is the thread it counts.
#[must_use]
pub(crate) struct RelayGuard {
    key: Key,
    _not_send: std::marker::PhantomData<*const ()>,
}

impl Drop for RelayGuard {
    fn drop(&mut self) {
        let mut list = held();
        if let Some(i) = list.iter().position(|h| h.0 == self.key) {
            if list[i].2 > 1 {
                list[i].2 -= 1;
            } else {
                list.swap_remove(i);
            }
        }
        drop(list);
        FREED.notify_all();
    }
}

/// Take the relay's lock, waiting while another thread holds it.
pub(crate) fn hold(ctx: &WizardCtx, operator_id: i64) -> RelayGuard {
    let key = key_of(ctx, operator_id);
    let me = std::thread::current().id();
    let mut list = held();
    loop {
        match list.iter_mut().find(|h| h.0 == key) {
            None => {
                list.push((key, me, 1));
                break;
            }
            Some(h) if h.1 == me => {
                h.2 += 1;
                break;
            }
            Some(_) => list = FREED.wait(list).unwrap_or_else(|p| p.into_inner()),
        }
    }
    RelayGuard {
        key,
        _not_send: std::marker::PhantomData,
    }
}

/// Take the relay's lock only when no other thread holds it.
pub(crate) fn try_hold(ctx: &WizardCtx, operator_id: i64) -> Option<RelayGuard> {
    let key = key_of(ctx, operator_id);
    let me = std::thread::current().id();
    let mut list = held();
    match list.iter_mut().find(|h| h.0 == key) {
        None => list.push((key, me, 1)),
        Some(h) if h.1 == me => h.2 += 1,
        Some(_) => return None,
    }
    Some(RelayGuard {
        key,
        _not_send: std::marker::PhantomData,
    })
}

/// Wait until no other thread holds the relay. Takes nothing: a change
/// that starts the moment this returns is not held back (the caller asks
/// [`held_by_other`] after its work). Returns at once when the relay is
/// free or held by this thread. `true` when it had to wait behind
/// another holder; that holder need not have changed anything (the
/// app-open notes pass holds every relay in turn), so a caller that
/// wants to know whether the relay changed compares what it reads.
pub(crate) fn wait_free(ctx: &WizardCtx, operator_id: i64) -> bool {
    let key = key_of(ctx, operator_id);
    let me = std::thread::current().id();
    let mut list = held();
    let mut waited = false;
    while list.iter().any(|h| h.0 == key && h.1 != me) {
        waited = true;
        list = FREED.wait(list).unwrap_or_else(|p| p.into_inner());
    }
    waited
}

/// Another thread holds the relay now (a change is running).
pub(crate) fn held_by_other(ctx: &WizardCtx, operator_id: i64) -> bool {
    let key = key_of(ctx, operator_id);
    let me = std::thread::current().id();
    held().iter().any(|h| h.0 == key && h.1 != me)
}

/// For tests: stop a command right after its first record read, while
/// another thread changes the relay as a move does (review REV4-1).
#[cfg(test)]
pub(crate) mod beside_a_move {
    use std::sync::mpsc::{self, Receiver, Sender};
    use std::sync::{Arc, Mutex};
    use std::time::Duration;

    use crate::commands::WizardCtx;
    use crate::device_custody::{CustodyLevel, DeviceCustody, Result};

    /// Custody whose first `get` after [`Gate::arm`] waits until the
    /// test lets it go. The commands read custody right after they read
    /// the operator record, so the command stops holding that read.
    pub(crate) struct Gate {
        inner: Arc<dyn DeviceCustody>,
        armed: Mutex<Option<(Sender<()>, Receiver<()>)>>,
    }

    impl Gate {
        /// Put a gate in front of the context's custody.
        pub(crate) fn wrap(ctx: &mut WizardCtx) -> Arc<Gate> {
            let g = Arc::new(Gate {
                inner: ctx.custody.clone(),
                armed: Mutex::new(None),
            });
            ctx.custody = g.clone();
            g
        }

        /// Stop the next `get`: `reached` says it came, `go` lets it on.
        pub(crate) fn arm(&self) -> (Receiver<()>, Sender<()>) {
            let (reached_tx, reached_rx) = mpsc::channel();
            let (go_tx, go_rx) = mpsc::channel();
            *self.armed.lock().unwrap() = Some((reached_tx, go_rx));
            (reached_rx, go_tx)
        }
    }

    impl DeviceCustody for Gate {
        fn level(&self) -> CustodyLevel {
            self.inner.level()
        }
        fn is_unlocked(&self) -> bool {
            self.inner.is_unlocked()
        }
        fn unlock(&self, passphrase: Option<&str>) -> Result<()> {
            self.inner.unlock(passphrase)
        }
        fn lock(&self) {
            self.inner.lock()
        }
        fn put(&self, alias: &str, secret: &[u8]) -> Result<()> {
            self.inner.put(alias, secret)
        }
        fn get(&self, alias: &str) -> Result<Vec<u8>> {
            let armed = self.armed.lock().unwrap().take();
            if let Some((reached, go)) = armed {
                let _ = reached.send(());
                let _ = go.recv_timeout(Duration::from_secs(30));
            }
            self.inner.get(alias)
        }
        fn forget(&self, alias: &str) -> Result<()> {
            self.inner.forget(alias)
        }
        fn forget_prefix(&self, prefix: &str) -> Result<usize> {
            self.inner.forget_prefix(prefix)
        }
    }

    /// The record's `public_ip` now.
    pub(crate) fn public_ip(ctx: &WizardCtx, op: i64) -> String {
        let rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(op).unwrap().operator_record_json).unwrap();
        rec["public_ip"].as_str().unwrap_or("").to_string()
    }

    /// Run `cmd` on another thread while this thread holds the relay as
    /// a move does. The "move" commits `new_ip` into the record the way
    /// `rotate_execute_inner` does (`update_record_json`), then lets the
    /// relay go. Returns the command's result, and whether the command
    /// got to its first custody read (after its record read) while the
    /// move still held the relay. That must never happen.
    pub(crate) fn run<T: Send + 'static>(
        ctx: &WizardCtx,
        gate: &Gate,
        op: i64,
        new_ip: &str,
        cmd: impl FnOnce(&WizardCtx) -> T + Send + 'static,
    ) -> (T, bool) {
        let new_ip = new_ip.to_string();
        run_with(
            ctx,
            gate,
            op,
            move |_, rec| rec["public_ip"] = new_ip.into(),
            cmd,
        )
    }

    /// [`run`], with the move's own change to the record (`commit`),
    /// made while the relay is held. It may also write the kept list.
    pub(crate) fn run_with<T: Send + 'static>(
        ctx: &WizardCtx,
        gate: &Gate,
        op: i64,
        commit: impl FnOnce(&WizardCtx, &mut serde_json::Value),
        cmd: impl FnOnce(&WizardCtx) -> T + Send + 'static,
    ) -> (T, bool) {
        let the_move = super::hold(ctx, op);
        let (reached, go) = gate.arm();
        let c = ctx.clone();
        let t = std::thread::spawn(move || cmd(&c));
        // Long enough that a command without the lock reaches its read
        // before the move commits, also on a busy machine (review
        // LIVE-1). With the lock it waits anyway, so this only adds time.
        let read_during_the_move = reached.recv_timeout(Duration::from_secs(2)).is_ok();
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(op).unwrap().operator_record_json).unwrap();
        commit(ctx, &mut rec);
        ctx.db.update_record_json(op, &rec.to_string()).unwrap();
        drop(the_move);
        if !read_during_the_move {
            reached
                .recv_timeout(Duration::from_secs(10))
                .expect("the command never read custody once the relay was free");
        }
        go.send(()).unwrap();
        (t.join().unwrap(), read_during_the_move)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::mpsc;
    use std::time::Duration;

    /// A context of its own database; nothing here calls the helper.
    fn ctx() -> (tempfile::TempDir, WizardCtx) {
        let (d, c, _) = ctx_with_mock();
        (d, c)
    }

    /// [`ctx`], with the mock helper it calls.
    fn ctx_with_mock() -> (tempfile::TempDir, WizardCtx, std::sync::Arc<crate::cli_bridge::MockRunner>) {
        use crate::cli_bridge::{CliRunner, MockRunner, Pricing};
        use crate::device_custody::{DeviceCustody, FileCustody};
        use std::sync::Arc;
        let dir = tempfile::tempdir().unwrap();
        let mock = Arc::new(MockRunner::new(Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        }));
        let cli: Arc<dyn CliRunner> = mock.clone();
        let custody: Arc<dyn DeviceCustody> = Arc::new(FileCustody::static_test(dir.path()).unwrap());
        let ctx = WizardCtx {
            db: Arc::new(crate::operator_db::OperatorDb::open_in_memory().unwrap()),
            keystore: Arc::new(crate::keystore::Keystore::new_in_memory(dir.path())),
            journal_dir: dir.path().join("journal"),
            staging_dir: dir.path().join("staging"),
            cli,
            clock: Arc::new(|| 1_800_000_000),
            custody,
        };
        (dir, ctx, mock)
    }

    /// The same thread takes it again; another thread waits until the
    /// last guard is dropped.
    #[test]
    fn another_thread_waits_and_the_holder_may_take_it_again() {
        let (_d, c) = ctx();
        let outer = hold(&c, 7);
        let inner = hold(&c, 7);
        assert!(try_hold(&c, 7).is_some(), "the holder takes it again");
        let c2 = c.clone();
        let (tx, rx) = mpsc::channel();
        let t = std::thread::spawn(move || {
            assert!(try_hold(&c2, 7).is_none(), "another thread does not get it");
            let _g = hold(&c2, 7);
            tx.send(()).unwrap();
        });
        drop(inner);
        assert!(rx.recv_timeout(Duration::from_millis(300)).is_err(), "still held by the outer guard");
        drop(outer);
        rx.recv_timeout(Duration::from_secs(10)).expect("taken once let go");
        t.join().unwrap();
    }

    /// wait_free returns at once when the relay is free or held by this
    /// thread; while another thread holds it, it waits for the drop, and
    /// it never holds anything itself (try_hold from a third thread still
    /// gets the relay while it waits). held_by_other says which.
    #[test]
    fn wait_free_waits_for_another_holder_and_holds_nothing() {
        let (_d, c) = ctx();
        assert!(!wait_free(&c, 9), "a free relay is no wait");
        assert!(!held_by_other(&c, 9));
        {
            let _mine = hold(&c, 9);
            assert!(!wait_free(&c, 9), "this thread's own hold is no wait");
            assert!(!held_by_other(&c, 9), "this thread's own hold is no other");
        }

        let (held_tx, held_rx) = mpsc::channel();
        let (release_tx, release_rx) = mpsc::channel::<()>();
        let c_holder = c.clone();
        let holder = std::thread::spawn(move || {
            let g = hold(&c_holder, 9);
            held_tx.send(()).unwrap();
            release_rx.recv().unwrap();
            drop(g);
        });
        held_rx.recv_timeout(Duration::from_secs(10)).unwrap();
        assert!(held_by_other(&c, 9));

        let (done_tx, done_rx) = mpsc::channel();
        let c_waiter = c.clone();
        let waiter = std::thread::spawn(move || {
            let waited = wait_free(&c_waiter, 9);
            done_tx.send(waited).unwrap();
        });
        assert!(
            done_rx.recv_timeout(Duration::from_millis(300)).is_err(),
            "wait_free returned while another thread held the relay"
        );
        // The waiter pushed nothing: once the holder lets go, a third
        // thread can take the relay with try_hold even if the waiter
        // has not run yet.
        release_tx.send(()).unwrap();
        holder.join().unwrap();
        assert!(
            done_rx.recv_timeout(Duration::from_secs(10)).expect("wait_free returned after the drop"),
            "a wait for another holder says it waited"
        );
        waiter.join().unwrap();
        assert!(!held_by_other(&c, 9));
        let c3 = c.clone();
        std::thread::spawn(move || assert!(try_hold(&c3, 9).is_some()))
            .join()
            .unwrap();
        assert!(held().iter().all(|h| h.0 != key_of(&c, 9)), "nothing left held");
    }

    /// While a thread waits in wait_free, try_hold from another thread
    /// (the app-open notes pass) is refused only because of the holder,
    /// never because of the waiter.
    #[test]
    fn a_waiter_in_wait_free_never_makes_try_hold_skip() {
        let (_d, c) = ctx();
        let g = hold(&c, 11);
        let c_waiter = c.clone();
        let (done_tx, done_rx) = mpsc::channel();
        let waiter = std::thread::spawn(move || {
            wait_free(&c_waiter, 11);
            done_tx.send(()).unwrap();
        });
        assert!(done_rx.recv_timeout(Duration::from_millis(200)).is_err());
        // Only the holder is on the list.
        assert_eq!(held().iter().filter(|h| h.0 == key_of(&c, 11)).count(), 1);
        drop(g);
        done_rx.recv_timeout(Duration::from_secs(10)).unwrap();
        waiter.join().unwrap();
        let c2 = c.clone();
        std::thread::spawn(move || assert!(try_hold(&c2, 11).is_some()))
            .join()
            .unwrap();
    }

    /// Another relay, or the same relay id in another database, is free.
    #[test]
    fn other_relays_and_other_databases_do_not_wait() {
        let (_d, c) = ctx();
        let (_e, other_db) = ctx();
        let _g = hold(&c, 1);
        let c2 = c.clone();
        std::thread::spawn(move || {
            assert!(try_hold(&c2, 2).is_some());
            assert!(try_hold(&other_db, 1).is_some());
            assert!(try_hold(&c2, 1).is_none());
        })
        .join()
        .unwrap();
    }

    /// Whether `what` waited while another thread held the relay, and
    /// ran once it was let go. Each call below fails at its first read
    /// (no relay 1 in this database), so without the lock it returns at
    /// once.
    fn waits_while_held(c: &WizardCtx, what: &str, f: impl FnOnce(&WizardCtx) + Send + 'static) -> bool {
        let g = hold(c, 1);
        let c2 = c.clone();
        let (tx, rx) = mpsc::channel();
        let t = std::thread::spawn(move || {
            f(&c2);
            tx.send(()).unwrap();
        });
        let waited = rx.recv_timeout(Duration::from_millis(300)).is_err();
        drop(g);
        if waited {
            rx.recv_timeout(Duration::from_secs(10)).unwrap_or_else(|_| panic!("{what} never ran"));
        }
        t.join().unwrap();
        waited
    }

    /// An add-on row of relay 1 that no table holds.
    fn addon_row(kind: crate::addons::AddonKind) -> crate::addons::AddonRow {
        crate::addons::AddonRow {
            id: 4242,
            operator_id: 1,
            kind,
            state: crate::addons::AddonState::Ready,
            provider_ids: Default::default(),
            monthly_cost_cents: 0,
            cost_currency: String::new(),
            has_secret: false,
            secret_alias: String::new(),
            detail: serde_json::json!({}),
            created_at_unix: 0,
            updated_at_unix: 0,
        }
    }

    /// Reviews S-1, H3-RACE, REV4-1, LOCK-REV-C1 and LIVE-5: every change
    /// the screens run on the pool that writes the record, signs, sends,
    /// writes the kept or left list, builds a file from the record,
    /// changes the people on the relay, or deletes the relay waits for
    /// the relay. All are tried and the ones that did not wait are named
    /// together.
    ///
    /// Its limit (review LIVE-2): this proves only that the lock comes
    /// before the first read that fails on a missing relay. A lock taken
    /// after a read that cannot fail would still pass here. The gate
    /// tests (`beside_a_move`, and refile's removal test) check the order
    /// against a real record.
    #[test]
    fn the_changes_to_a_relay_wait_for_each_other() {
        use crate::addons::AddonKind;
        type Change = (&'static str, Box<dyn FnOnce(&WizardCtx) + Send>);
        let (_d, c) = ctx();
        let changes: Vec<Change> = vec![
            ("a move", Box::new(|c| {
                let input = crate::commands::RotateExecuteInput {
                    level: "L3".into(),
                    ..Default::default()
                };
                let _ = crate::commands::rotate_execute(c, 1, input, &mut |_| {});
            })),
            ("a send", Box::new(|c| {
                let _ = crate::freshness::publish(c, 1, &mut |_| {});
            })),
            ("a give-back", Box::new(|c| {
                let _ = crate::commands::release_kept_address(c, 1, "203.0.113.9", true);
            })),
            ("a give-back of a left address", Box::new(|c| {
                let _ = crate::commands::release_address(c, 1, "203.0.113.9");
            })),
            ("a signing", Box::new(|c| {
                let _ = crate::commands::sign_relaypack(c, 1, "relaypack", std::path::Path::new("."), "p", &mut |_| {});
            })),
            ("a signing with its send", Box::new(|c| {
                let _ = crate::relay_identity::resign_and_republish(
                    c,
                    1,
                    crate::relay_identity::Freshness::AllowCached,
                    &mut |_| {},
                );
            })),
            ("a revert of the signed pack", Box::new(|c| {
                let _ = crate::commands::rotate_revert(c, 1);
            })),
            ("a standby switch", Box::new(|c| {
                let _ = crate::addon_standby::promote(
                    c,
                    crate::addon_standby::StandbyPromoteInput { operator_id: 1 },
                    &mut |_| {},
                );
            })),
            ("a cover host rotation", Box::new(|c| {
                let _ = crate::relay_rotation::rotate_tls(c, 1);
            })),
            ("a credential rotation", Box::new(|c| {
                let _ = crate::relay_rotation::rotate_credentials(c, 1, "r1");
            })),
            ("adding a person", Box::new(|c| {
                // A valid address: a bad one is refused before the lock.
                let addr = daal_recipient_addr::encode(&[0x11u8; 32]);
                let _ = crate::recipient_book::recipient_provision(c, 1, &addr, "A");
            })),
            ("a person's file made again", Box::new(|c| {
                let _ = crate::recipient_book::recipient_repack_sbpx(c, 1, 1);
            })),
            ("the everyone file", Box::new(|c| {
                let _ = crate::recipient_book::produce_shared_sbp(c, 1);
            })),
            ("the test relay switch", Box::new(|c| {
                let _ = crate::report_key::set_test_relay(c, 1, false, false);
            })),
            ("a standby added", Box::new(|c| {
                let input = crate::addon_standby::StandbyAddInput { operator_id: 1, mode: String::new() };
                let _ = crate::addon_standby::add(c, input, &mut |_| {});
            })),
            ("a standby removed", Box::new(|c| {
                let _ = crate::addon_standby::remove(c, &addon_row(AddonKind::Standby), &mut |_| {});
            })),
            ("a way in through Cloudflare built", Box::new(|c| {
                let input = crate::addon_cdn::CdnBuildInput { operator_id: 1, zone: "example.org".into() };
                let _ = crate::addon_cdn::build(c, input, &mut |_| {});
            })),
            ("the plain fallback switched", Box::new(|c| {
                let input = crate::addon_cdn::CdnPlainFallbackInput { operator_id: 1, allow: true };
                let _ = crate::addon_cdn::set_plain_fallback(c, input, &mut |_| {});
            })),
            ("a way in through Cloudflare removed", Box::new(|c| {
                let _ = crate::addon_cdn::remove(c, &addon_row(AddonKind::Cdn), &mut |_| {});
            })),
            ("the Google channel on", Box::new(|c| {
                let input = crate::addon_google::GoogleOnInput { operator_id: 1 };
                let _ = crate::addon_google::turn_on(c, input, &mut |_| {});
            })),
            ("the Google channel off", Box::new(|c| {
                let _ = crate::addon_google::remove(c, &addon_row(AddonKind::Google), &mut |_| {});
            })),
            ("the GitHub note on", Box::new(|c| {
                let input = crate::addon_notes::NotesOnInput { operator_id: 1 };
                let _ = crate::addon_notes::gittag_on(c, input, &mut |_| {});
            })),
            ("the DNS note on", Box::new(|c| {
                let input = crate::addon_notes::NotesOnInput { operator_id: 1 };
                let _ = crate::addon_notes::dnsnote_on(c, input, &mut |_| {});
            })),
            ("new files for everyone", Box::new(|c| {
                let _ = crate::refile::refile_people(c, 1);
            })),
            ("removals asked again", Box::new(|c| {
                let _ = crate::refile::refile_removals(c, 1);
            })),
            ("a person removed", Box::new(|c| {
                let _ = crate::recipient_book::recipient_revoke(c, 1, 1);
            })),
            ("everyone renewed", Box::new(|c| {
                let _ = crate::renew::renew_everyone(c, 1, &mut |_| {});
            })),
            ("a relay deleted with its server", Box::new(|c| {
                let _ = crate::commands::relay_destroy(c, 1, true);
            })),
            ("a relay forgotten on this phone", Box::new(|c| {
                let _ = crate::commands::relay_destroy_with(c, 1, false, false);
            })),
            ("a heal after a reply", Box::new(|c| {
                let reply = crate::relay_identity::ReplyMaterial {
                    reality_public_key: "",
                    tls_cert_sha256: "",
                    cover_sni: "",
                    ss_password: "",
                    ss_method: "",
                };
                let _ = crate::relay_identity::heal_after_reply(c, 1, &reply, &mut |_| {});
            })),
        ];
        let mut ran: Vec<&str> = Vec::new();
        for (what, f) in changes {
            if !waits_while_held(&c, what, f) {
                ran.push(what);
            }
        }
        assert!(ran.is_empty(), "ran while another change held the relay: {ran:?}");
    }

    /// Review REV4-1: a removal that waited for the relay reads its row
    /// again. A standby switched to while it waited is the relay's own
    /// address now, and is never handed to the helper to give back.
    #[test]
    fn a_removal_reads_its_add_on_again_once_the_relay_is_free() {
        use crate::addons::{AddonKind, AddonState, NewAddon};
        let (_d, c, mock) = ctx_with_mock();
        let op = c
            .db
            .insert_pre_provision("{}", "ab", "pub.priv", "hetzner", "cloud.tok", 1)
            .unwrap();
        c.db.set_helper_ip(op, "198.51.100.1", "manual", 1).unwrap();
        c.custody.put("pub.priv", &[0u8; 64]).unwrap();
        c.custody.put("cloud.tok", b"mock-token").unwrap();
        let id = crate::addons::insert(
            &c,
            &NewAddon {
                operator_id: op,
                kind: Some(AddonKind::Standby),
                state: Some(AddonState::Ready),
                ..Default::default()
            },
        )
        .unwrap();

        let the_switch = hold(&c, op);
        let c2 = c.clone();
        let t = std::thread::spawn(move || crate::addons::remove(&c2, id, &mut |_| {}));
        std::thread::sleep(Duration::from_millis(300));
        crate::addons::set_state(&c, id, AddonState::Promoted).unwrap();
        drop(the_switch);
        let res = t.join().unwrap();

        let err = res.expect_err("a promoted standby is not removed");
        assert!(err.to_string().contains("own address now"), "{err}");
        assert!(
            mock.addon_calls.lock().unwrap().iter().all(|a| a.first().map(String::as_str) != Some("standby")),
            "the helper was asked to give back the relay's own address: {:?}",
            mock.addon_calls.lock().unwrap()
        );
        assert_eq!(crate::addons::get(&c, id).unwrap().state, AddonState::Promoted);
    }

    /// A panic under the guard lets the relay go.
    #[test]
    fn a_panic_lets_it_go() {
        let (_d, c) = ctx();
        let c2 = c.clone();
        let r = std::thread::spawn(move || {
            let _g = hold(&c2, 3);
            panic!("under the guard");
        })
        .join();
        assert!(r.is_err());
        assert!(try_hold(&c, 3).is_some());
    }
}
