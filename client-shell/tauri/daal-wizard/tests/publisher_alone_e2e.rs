//! Publisher-alone wave, end to end: the app's own command functions,
//! the REAL `daal-deploy` built from this tree (through the production
//! `SubprocessRunner`), and a fake hosting company whose servers run a
//! management service in-process (`publisher/deploy/e2e/fakeworld`).
//!
//! Nothing here reaches a real cloud: the child is pointed at the fake
//! with `HTTPS_PROXY` + `SSL_CERT_FILE` by a two-line wrapper script
//! (the production runner clears the environment), and the fake's
//! proxy tunnels to nothing but itself.
//!
//! Binaries: `DAAL_E2E_DEPLOY_BIN` and `DAAL_E2E_FAKEWORLD_BIN` when
//! set (`./daal test` builds both from this tree); otherwise they are
//! built here with `go build`. Without Go and without those variables
//! the tests FAIL, unless `DAAL_E2E_SKIP=1` says out loud that they
//! did not run.

use std::io::{BufRead, BufReader, Read, Write};
use std::net::TcpStream;
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::{Duration, Instant};

use base64::engine::general_purpose::STANDARD;
use base64::Engine as _;
use serde_json::Value;

use daal_wizard::addon_notes::{
    github_connect, gittag_on, tick as notes_tick, GithubConnectInput, NotesDetail, NotesOnInput,
};
use daal_wizard::addons::{self, AddonKind, AddonRow, AddonState};
use daal_wizard::cli_bridge::{CliRunner, SubprocessRunner};
use daal_wizard::commands::{
    copy_pasteable, list_operators, provision_run, publisher_keygen, qr_render, relay_destroy,
    rotate_execute, select_profile, set_helper_ip, sign_relaypack, store_cloud_token,
    RotateExecuteInput, WizardCtx,
};
use daal_wizard::device_custody::FileCustody;
use daal_wizard::keystore::Keystore;
use daal_wizard::operator_db::OperatorDb;
use daal_wizard::recipient_book::{recipient_provision, recipient_revoke};
use daal_wizard::recipient_paste::{stage_pasted_text, stage_sealed_b64, PastedKind};
use daal_wizard::recipient_sbpx::import_sbpx;
use daal_wizard::setup_recovery::{setup_recovery, setup_remove_server};

const TOKEN: &str = "fakeworld-account-token-0001";
/// Families a test process can serve: TCP, above 1024 (relayports:
/// anytls = 8447, shadowsocks = 8446). 443 would need privileges.
const FAMILY: &str = "anytls";
/// Two ways, because a relay pack needs at least two direct routes.
const FAMILIES: [&str; 2] = ["anytls", "shadowsocks"];

// ---------------------------------------------------------------- bins

fn repo_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join("../../..").canonicalize().unwrap()
}

fn go_build(dir: &Path, pkg: &str, out: &Path) {
    let st = Command::new("go")
        .current_dir(dir)
        .args(["build", "-o"])
        .arg(out)
        .arg(pkg)
        .status()
        .unwrap_or_else(|e| panic!("`go build {pkg}` could not start ({e}); set DAAL_E2E_DEPLOY_BIN/DAAL_E2E_FAKEWORLD_BIN or DAAL_E2E_SKIP=1"));
    assert!(st.success(), "go build {pkg} failed");
}

/// `None` = skipped on purpose (DAAL_E2E_SKIP=1).
fn bins() -> Option<&'static (PathBuf, PathBuf)> {
    static B: OnceLock<Option<(PathBuf, PathBuf)>> = OnceLock::new();
    B.get_or_init(|| {
        if std::env::var("DAAL_E2E_SKIP").as_deref() == Ok("1") {
            eprintln!("publisher_alone_e2e: SKIPPED by DAAL_E2E_SKIP=1 — nothing was tested end to end");
            return None;
        }
        if let (Ok(d), Ok(f)) = (std::env::var("DAAL_E2E_DEPLOY_BIN"), std::env::var("DAAL_E2E_FAKEWORLD_BIN")) {
            return Some((PathBuf::from(d), PathBuf::from(f)));
        }
        let out = Path::new(env!("CARGO_TARGET_TMPDIR")).join("publisher-e2e-bin");
        std::fs::create_dir_all(&out).unwrap();
        let root = repo_root();
        go_build(&root.join("cmd/daal-deploy"), ".", &out.join("daal-deploy"));
        go_build(&root.join("publisher"), "./deploy/e2e/fakeworld/cmd/fakeworld", &out.join("fakeworld"));
        Some((out.join("daal-deploy"), out.join("fakeworld")))
    })
    .as_ref()
}

// --------------------------------------------------------------- world

/// One fake hosting account and the app state of one phone.
struct World {
    _child: Child,
    _stdin: ChildStdin,
    control: String,
    wrapper: PathBuf,
    pidfile: PathBuf,
    /// While this file exists the helper answers `sign-freshness` the
    /// way a helper built before that verb does.
    old_helper: PathBuf,
    /// The fakeworld binary, for `fakeworld read-note`.
    fakeworld: PathBuf,
    /// Seconds added to every phone's clock.
    clock_offset: Arc<AtomicI64>,
    dir: tempfile::TempDir,
}

impl World {
    fn start() -> Option<World> {
        let (deploy, fakeworld) = bins()?;
        let dir = tempfile::tempdir().unwrap();
        let tok = dir.path().join("account.token");
        std::fs::write(&tok, TOKEN).unwrap();
        let mut child = Command::new(fakeworld)
            .arg("-dir")
            .arg(dir.path())
            .arg("-token-file")
            .arg(&tok)
            .arg("-families")
            .arg(FAMILIES.join(","))
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .expect("start fakeworld");
        let stdin = child.stdin.take().unwrap();
        let mut line = String::new();
        BufReader::new(child.stdout.take().unwrap()).read_line(&mut line).unwrap();
        let ep: Value = serde_json::from_str(&line).expect("fakeworld endpoints");
        let pidfile = dir.path().join("provision.pid");
        let old_helper = dir.path().join("old-helper");
        let wrapper = dir.path().join("daal-deploy");
        std::fs::write(
            &wrapper,
            format!(
                "#!/bin/sh\n[ \"$1\" = provision ] && echo $$ > '{pid}'\n\
                 if [ \"$1\" = sign-freshness ] && [ -e '{old}' ]; then echo 'unknown subcommand \"sign-freshness\"' >&2; exit 2; fi\n\
                 export HTTPS_PROXY='{proxy}' SSL_CERT_FILE='{ca}'\nexec '{bin}' \"$@\"\n",
                pid = pidfile.display(),
                old = old_helper.display(),
                proxy = ep["proxy"].as_str().unwrap(),
                ca = ep["ca_file"].as_str().unwrap(),
                bin = deploy.display(),
            ),
        )
        .unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(&wrapper, std::fs::Permissions::from_mode(0o755)).unwrap();
        }
        Some(World {
            _child: child,
            _stdin: stdin,
            control: ep["control"].as_str().unwrap().trim_start_matches("http://").to_string(),
            wrapper,
            pidfile,
            old_helper,
            fakeworld: fakeworld.clone(),
            clock_offset: Arc::new(AtomicI64::new(0)),
            dir,
        })
    }

    /// A phone: its own database, custody and staging, the real runner.
    fn phone(&self, name: &str) -> WizardCtx {
        let root = self.dir.path().join(name);
        std::fs::create_dir_all(root.join("staging")).unwrap();
        let cli: Arc<dyn CliRunner> = Arc::new(SubprocessRunner::new(Some(self.wrapper.clone())));
        WizardCtx {
            db: Arc::new(OperatorDb::open_in_memory().unwrap()),
            keystore: Arc::new(Keystore::new_in_memory(&root)),
            staging_dir: root.join("staging"),
            journal_dir: root.join("state").join("provision-journal"),
            cli,
            clock: {
                let off = self.clock_offset.clone();
                Arc::new(move || now_unix() + off.load(Ordering::SeqCst))
            },
            custody: Arc::new(FileCustody::static_test(&root).unwrap()),
        }
    }

    fn http(&self, method: &str, path: &str, body: &str) -> Value {
        let mut s = TcpStream::connect(&self.control).unwrap();
        write!(
            s,
            "{method} {path} HTTP/1.0\r\nHost: control\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{body}",
            body.len()
        )
        .unwrap();
        let mut resp = String::new();
        s.read_to_string(&mut resp).unwrap();
        let (head, body) = resp.split_once("\r\n\r\n").unwrap();
        assert!(head.starts_with("HTTP/1.0 200") || head.starts_with("HTTP/1.1 200"), "{method} {path}: {head}\n{body}");
        serde_json::from_str(body).unwrap()
    }

    fn state(&self) -> Value {
        self.http("GET", "/state", "")
    }

    fn wait_for(&self, what: &str, f: impl Fn(&Value) -> bool) -> Value {
        let t0 = Instant::now();
        loop {
            let st = self.state();
            if f(&st) {
                return st;
            }
            assert!(t0.elapsed() < Duration::from_secs(60), "timed out waiting for {what}: {st:#}");
            std::thread::sleep(Duration::from_millis(50));
        }
    }

    /// The app is killed: the setup helper dies between two
    /// instructions (Android kills the whole process group).
    fn kill_setup_helper(&self) {
        let pid = std::fs::read_to_string(&self.pidfile).unwrap();
        let st = Command::new("kill").args(["-9", pid.trim()]).status().unwrap();
        assert!(st.success());
    }
}

fn now_unix() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap()
        .as_secs() as i64
}

fn len(v: &Value, k: &str) -> usize {
    v[k].as_array().map(|a| a.len()).unwrap_or(0)
}

/// A relay row taken up to "ready to build", as the wizard does.
fn ready_to_build(ctx: &WizardCtx) -> i64 {
    let id = store_cloud_token(ctx, "hetzner", TOKEN, None).unwrap();
    select_profile(ctx, id, "fsn1", "cx22", "iran-default", FAMILIES.iter().map(|f| f.to_string()).collect()).unwrap();
    publisher_keygen(ctx, id).unwrap();
    set_helper_ip(ctx, id, "127.0.0.1", "manual").unwrap();
    id
}

/// Start a setup, let it rent the server and its firewall, then kill
/// the helper before the server is ready. Returns the server id.
fn killed_setup(w: &World, ctx: &WizardCtx, id: i64) -> String {
    w.http("POST", "/hold-health?on=1", "");
    let c2 = ctx.clone();
    let t = std::thread::spawn(move || provision_run(&c2, id, "", &mut |_| {}));
    let st = w.wait_for("a server and its firewall", |s| len(s, "servers") == 1 && len(s, "firewalls") == 1);
    // The firewall exists, so its `created` line is on disk: the child
    // writes it before its next cloud call. Give the child a moment to
    // get into the health wait, then kill it.
    std::thread::sleep(Duration::from_millis(300));
    w.kill_setup_helper();
    let res = t.join().unwrap();
    assert!(res.is_err(), "a killed setup must not report success");
    w.http("POST", "/hold-health?on=0", "");
    assert_eq!(ctx.db.get(id).unwrap().status, "pre-provision", "nothing was saved");
    st["servers"][0]["id"].as_i64().unwrap().to_string()
}

fn provisioned(w: &World, ctx: &WizardCtx) -> i64 {
    let _ = w;
    let id = ready_to_build(ctx);
    provision_run(ctx, id, "", &mut |_| {}).expect("provision against the fake");
    let out = ctx.staging_dir.clone();
    sign_relaypack(ctx, id, daal_wizard::phase::RELAYPACK_PHASE, &out, "", &mut |_| {})
        .expect("sign the relay's file");
    id
}

// ------------------------------------------------------------------ D1

#[test]
fn d1_a_killed_setup_is_finished_on_the_server_that_already_exists() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let id = ready_to_build(&ctx);
    let server_id = killed_setup(&w, &ctx, id);

    // The app comes back: the card says what is there, from the journal
    // and the account, and nothing is rented by asking.
    let r = setup_recovery(&ctx, id).unwrap();
    assert_eq!(r.state, "server_running", "{r:?}");
    assert!(r.can_finish_here, "{r:?}");
    assert_eq!(r.server_id, server_id);
    assert_eq!(r.billing, "yes");
    assert_eq!(r.server_origin, "created");
    assert!(r.leftovers.iter().any(|l| l.kind == "server" && l.id == server_id), "{r:?}");

    // "Finish setting up on this server".
    provision_run(&ctx, id, &r.server_id, &mut |_| {}).expect("finish on the same server");

    let st = w.state();
    assert_eq!(st["servers_created"], 1, "exactly one server was ever rented: {st:#}");
    assert_eq!(st["cloudflare_fetches"], 0, "building a relay contacts nobody but the hosting company: {st:#}");
    assert_eq!(st["rebuilds"], 1, "it was re-imaged in place");
    assert_eq!(len(&st, "servers"), 1);
    assert_eq!(st["servers"][0]["id"].as_i64().unwrap().to_string(), server_id);
    assert_eq!(len(&st, "ssh_keys"), 0, "the killed run's one-shot key was swept: {st:#}");
    let row = ctx.db.get(id).unwrap();
    assert_eq!(row.status, "provisioned");
    assert_eq!(row.mgmt_tls_fingerprint, st["servers"][0]["mgmt_fp"].as_str().unwrap(), "pinned to the re-imaged box");
    let rec: Value = serde_json::from_str(&row.operator_record_json).unwrap();
    assert_eq!(rec["server_id"].as_str().unwrap(), server_id);
    assert!(
        !daal_wizard::provision_journal::journal_path(&ctx.journal_dir, id).exists(),
        "a saved setup leaves no journal"
    );
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

#[test]
fn d1_a_killed_setup_is_deleted_with_everything_it_made() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let id = ready_to_build(&ctx);
    let server_id = killed_setup(&w, &ctx, id);
    let st = w.state();
    let relay = st["servers"][0]["name"].as_str().unwrap().to_string();
    // An address reserved for this relay (as an address change would).
    let sid: i64 = server_id.parse().unwrap();
    w.http(
        "POST",
        "/reserve-address",
        &serde_json::json!({"labels":{"managed-by":"daal-deploy","daal-relay":relay},"server":sid}).to_string(),
    );
    assert!(len(&st, "ssh_keys") >= 1, "the killed run left its one-shot key: {st:#}");

    let r = setup_recovery(&ctx, id).unwrap();
    assert_eq!(r.state, "server_running", "{r:?}");

    // "Delete this server".
    let rep = setup_remove_server(&ctx, id).expect("delete what the setup made");
    assert!(rep.server_deleted, "{rep:?}");
    assert!(!rep.retry_needed, "{rep:?}");
    assert!(rep.addresses.iter().any(|a| a.code == "released"), "{rep:?}");

    let st = w.state();
    assert_eq!(len(&st, "servers"), 0, "{st:#}");
    assert_eq!(len(&st, "firewalls"), 0, "{st:#}");
    assert_eq!(len(&st, "ssh_keys"), 0, "{st:#}");
    assert_eq!(len(&st, "floating_ips"), 0, "{st:#}");
    let row = ctx.db.get(id).unwrap();
    assert_eq!(row.status, "pre-provision", "the relay stays, ready to start again");
    assert!(!row.cloud_token_keystore_alias.is_empty());
    assert_eq!(setup_recovery(&ctx, id).unwrap().state, "nothing_billing");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

/// KILL-RETRY (docs/backlog-finish.md): the app is killed mid-setup and
/// the person simply presses the same "Set up" again, without the
/// recovery card. The retry must never rent a second server: it either
/// refuses and names the one already there, or finishes on it.
#[test]
fn kill_retry_a_plain_retry_after_a_killed_setup_never_rents_a_second_server() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let id = ready_to_build(&ctx);
    let server_id = killed_setup(&w, &ctx, id);

    // The same button again: no server id handed in.
    let res = provision_run(&ctx, id, "", &mut |_| {});
    let st = w.state();
    assert_eq!(st["servers_created"], 1, "a retry after a kill rented a second server: {st:#}");
    assert_eq!(len(&st, "servers"), 1, "{st:#}");
    assert_eq!(st["servers"][0]["id"].as_i64().unwrap().to_string(), server_id);
    match res {
        Ok(()) => assert_eq!(ctx.db.get(id).unwrap().status, "provisioned"),
        Err(e) => {
            let s = e.to_string();
            assert!(s.starts_with("E_SERVER_EXISTS"), "a refused retry names the server there: {s}");
            assert!(s.contains(&server_id), "{s}");
            // And the recovery card can still finish or delete it.
            let r = setup_recovery(&ctx, id).unwrap();
            assert_eq!(r.server_id, server_id, "{r:?}");
            assert_eq!(r.billing, "yes", "{r:?}");
        }
    }
    // A second plain retry changes nothing either.
    let _ = provision_run(&ctx, id, "", &mut |_| {});
    let st = w.state();
    assert_eq!(st["servers_created"], 1, "{st:#}");
    assert_eq!(len(&st, "servers"), 1, "{st:#}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

// ------------------------------------------------------------------ D2

/// A person's phone: a recipient identity of its own.
fn person(w: &World, name: &str) -> (WizardCtx, String) {
    let ctx = w.phone(name);
    let id = daal_wizard::recipient_identity::get_or_create(&ctx).expect("recipient identity");
    (ctx, id.address)
}

fn server_of(st: &Value) -> &Value {
    assert_eq!(len(st, "servers"), 1, "{st:#}");
    &st["servers"][0]
}

#[test]
fn d2_after_a_rebuild_one_press_renews_everyone_and_a_second_press_changes_nothing() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let mut rids = Vec::new();
    for n in ["Bahar", "Dara", "Sima"] {
        let (_phone, addr) = person(&w, n);
        rids.push(recipient_provision(&ctx, op, &addr, n).expect("add a person").id);
    }
    let removed = recipient_revoke(&ctx, op, rids[1]).expect("remove Dara");
    let st = w.state();
    assert_eq!(server_of(&st)["users"].as_array().unwrap().len(), 2, "{st:#}");

    // The relay is rebuilt on a new server (the L4 rung: another
    // datacenter). Its roster is empty there.
    rotate_execute(
        &ctx,
        op,
        RotateExecuteInput {
            level: "L4".into(),
            reason: "e2e".into(),
            helper_ip: Some("127.0.0.1".into()),
            new_region: Some("hel1".into()),
            ..Default::default()
        },
        &mut |_| {},
    )
    .expect("rebuild the relay");
    let st = w.state();
    let box_ = server_of(&st);
    assert_eq!(box_["users"].as_array().unwrap().len(), 0, "a new server knows nobody: {st:#}");
    let new_fp = box_["mgmt_fp"].as_str().unwrap().to_string();
    assert_eq!(ctx.db.get(op).unwrap().mgmt_tls_fingerprint, new_fp, "the rebuild pinned the new box");
    let summary = list_operators(&ctx).unwrap().into_iter().find(|s| s.id == op).unwrap();
    assert_eq!(summary.people_needing_renewal, 2, "the two people not removed need new files");

    // "Renew everyone's files".
    let rep = daal_wizard::renew::renew_everyone(&ctx, op, &mut |_| {}).expect("renew");
    assert!(rep.all_done, "{rep:#?}");
    let live: Vec<_> = rep.items.iter().filter(|i| i.recipient_id != Some(removed.id)).collect();
    assert_eq!(live.len(), 2, "{rep:#?}");
    for it in &live {
        assert_eq!(it.status, "done", "{it:?}");
        assert!(Path::new(&it.sbpx_path).exists(), "{it:?}");
    }
    assert!(
        rep.items.iter().all(|i| i.recipient_id != Some(removed.id) || i.status == "removed_from_server"),
        "a removed person is never given a file: {rep:#?}"
    );
    let st = w.state();
    let box_ = server_of(&st);
    let mut users: Vec<String> = box_["users"].as_array().unwrap().iter().map(|v| v.as_str().unwrap().to_string()).collect();
    users.sort();
    let mut want = vec![
        ctx.db.get_recipient(op, rids[0]).unwrap().unwrap().name,
        ctx.db.get_recipient(op, rids[2]).unwrap().unwrap().name,
    ];
    want.sort();
    assert_eq!(users, want, "exactly the people not removed are on the new server");
    assert!(!users.contains(&removed.name), "the removed person was NOT re-created");
    let writes_after_first = box_["mgmt_writes"].clone();
    assert_eq!(list_operators(&ctx).unwrap().into_iter().find(|s| s.id == op).unwrap().people_needing_renewal, 0);

    // Pressed again: nothing on the server changes.
    let rep2 = daal_wizard::renew::renew_everyone(&ctx, op, &mut |_| {}).expect("renew again");
    assert!(rep2.all_done, "{rep2:#?}");
    for it in rep2.items.iter().filter(|i| i.recipient_id != Some(removed.id)) {
        assert_eq!(it.status, "already_done", "{it:?}");
    }
    let st = w.state();
    assert_eq!(server_of(&st)["mgmt_writes"], writes_after_first, "a second press wrote nothing to the box");
    assert_eq!(st["cloudflare_fetches"], 0, "a rebuild contacts nobody but the hosting company: {st:#}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

// ------------------------------------------------------------------ D3

#[test]
fn d3_health_says_working_stopped_and_management_silent_from_the_real_checks() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let sid = server_of(&w.state())["id"].as_i64().unwrap();

    let h = daal_wizard::relay_health::relay_health(&ctx, op, true).expect("health");
    assert_eq!(h.overall, "working", "{h:#?}");
    assert_eq!(h.server, "running");
    assert_eq!(h.management, "answers");
    assert_eq!(h.keys_match, Some(true), "{h:#?}");
    assert_eq!(h.people_missing, Some(0));
    assert!(h.ways.iter().any(|w| w.family == FAMILY && w.state == "answers"), "{h:#?}");
    let cached = daal_wizard::relay_health::relay_health(&ctx, op, false).unwrap();
    assert!(cached.from_cache, "opening the page again does not re-check");

    // The management port stops answering; the way still answers.
    w.http("POST", &format!("/servers/{sid}/stop-management"), "");
    let h = daal_wizard::relay_health::relay_health(&ctx, op, true).expect("health");
    assert_eq!(h.management, "no_answer", "{h:#?}");
    assert_ne!(h.overall, "working", "{h:#?}");
    assert!(h.ways.iter().any(|w| w.family == FAMILY && w.state == "answers"), "{h:#?}");

    // The server is switched off at the hosting company.
    w.http("POST", &format!("/servers/{sid}/status?s=off"), "");
    let h = daal_wizard::relay_health::relay_health(&ctx, op, true).expect("health");
    assert_eq!(h.server, "stopped", "{h:#?}");
    assert_eq!(h.overall, "not_working", "{h:#?}");
    assert_eq!(h.management, "not_checked", "no window is opened on a stopped server");
    assert_eq!(len(&w.state(), "unmodelled"), 0);
}

// ------------------------------------------------------------------ D4

#[test]
fn d4_deleting_a_relay_releases_its_address_and_a_failed_release_is_retried() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let st = w.state();
    let srv = server_of(&st);
    let fip = w.http(
        "POST",
        "/reserve-address",
        &serde_json::json!({"labels":{"managed-by":"daal-deploy","daal-relay":srv["name"]},"server":srv["id"]}).to_string(),
    );
    let ip = fip["ip"].as_str().unwrap().to_string();
    w.http("POST", "/fail-fip-deletes?n=1", "");

    let rep = relay_destroy(&ctx, op, true).expect("delete the relay");
    assert!(rep.server_deleted, "{rep:?}");
    assert!(rep.retry_needed && !rep.local_removed, "{rep:?}");
    assert!(rep.addresses.iter().any(|a| a.ip == ip && a.code == "release_failed"), "{rep:?}");
    assert!(
        rep.warnings.iter().all(|x| !x.contains("daal-deploy ")),
        "no command line for the person to type: {rep:?}"
    );
    let s = list_operators(&ctx).unwrap().into_iter().find(|s| s.id == op).expect("row kept");
    assert_eq!(s.status, "decommissioned");
    assert_eq!(s.unreleased_addresses, vec![ip.clone()]);
    let st = w.state();
    assert_eq!(len(&st, "servers"), 0);
    assert_eq!(len(&st, "floating_ips"), 1, "it still bills");

    // "Try again".
    let rep = relay_destroy(&ctx, op, true).expect("try again");
    assert!(!rep.retry_needed && rep.local_removed, "{rep:?}");
    assert!(rep.addresses.iter().any(|a| a.ip == ip && a.code == "released"), "{rep:?}");
    let st = w.state();
    assert_eq!(len(&st, "floating_ips"), 0, "{st:#}");
    assert_eq!(len(&st, "firewalls"), 0, "{st:#}");
    assert!(list_operators(&ctx).unwrap().iter().all(|s| s.id != op));
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

// ------------------------------------------------------------------ D5

fn verify_plain(path: &Path) {
    let bytes = std::fs::read(path).unwrap();
    let sbp = bundle_rs::parse_sbp(&bytes).expect("a bundle");
    bundle_rs::verify_bundle_at(&sbp, time::OffsetDateTime::now_utc()).expect("signature, revocation and expiry hold");
}

#[test]
fn d5_one_persons_file_survives_copy_as_text_and_the_qr_code_and_still_verifies() {
    let Some(w) = World::start() else { return };
    let (_, fakeworld) = bins().unwrap();
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let (phone, addr) = person(&w, "bahar-phone");
    let rid = recipient_provision(&ctx, op, &addr, "Bahar").expect("add Bahar").id;
    let artifact = format!("recipient:{rid}");

    // Copy as text → pasted on Bahar's phone.
    let text = copy_pasteable(&ctx, op, &artifact).expect("copy as text");
    let staged = stage_pasted_text(&phone.staging_dir, &text).expect("paste");
    assert_eq!(staged.kind, PastedKind::Sbpx);
    verify_plain(&import_sbpx(&phone, &staged.path).expect("only Bahar's phone opens it"));

    // Show as QR code → scanned on Bahar's phone (the engine's decoder
    // hands the shell `sealed_b64`).
    let mut frames = String::new();
    qr_render(&ctx, op, &artifact, 96, 4000, 7, &mut |f| {
        frames.push_str(&f.frame_b64);
        frames.push('\n');
        true
    })
    .expect("QR frames");
    let mut dec = Command::new(fakeworld)
        .arg("fountain-decode")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .spawn()
        .unwrap();
    // The decoder stops reading once it has the whole file.
    let _ = dec.stdin.take().unwrap().write_all(frames.as_bytes());
    let out = dec.wait_with_output().unwrap();
    assert!(out.status.success(), "the frames decode to a whole file");
    let sealed_b64 = String::from_utf8(out.stdout).unwrap();
    let file = ctx.staging_dir.join(format!("{op}.{}.sbpx", ctx.db.get_recipient(op, rid).unwrap().unwrap().name));
    assert_eq!(STANDARD.decode(sealed_b64.trim()).unwrap(), std::fs::read(&file).unwrap(), "bytes identical");
    let staged = stage_sealed_b64(&phone.staging_dir, sealed_b64.trim()).expect("stage");
    verify_plain(&import_sbpx(&phone, &staged.path).expect("unseal"));

    // Someone else's phone cannot open it.
    let (other, _) = person(&w, "someone-else");
    let staged = stage_pasted_text(&other.staging_dir, &text).expect("paste");
    assert!(import_sbpx(&other, &staged.path).is_err(), "sealed to Bahar only");

    // A removed person's file is not handed out.
    recipient_revoke(&ctx, op, rid).unwrap();
    assert!(copy_pasteable(&ctx, op, &artifact).is_err());
}

/// Server visibility (was D1, the account check): a server another phone
/// stranded is listed on the Servers page as Daal's, not on this phone,
/// deletable, and deleted with what was made with it once picked; an
/// address Daal did not make is shown and never deleted.
#[test]
fn d1_the_servers_page_finds_and_deletes_a_server_another_phone_stranded() {
    let Some(w) = World::start() else { return };
    let a = w.phone("phone-a");
    let id_a = ready_to_build(&a);
    let server_id = killed_setup(&w, &a, id_a);
    let relay = server_of(&w.state())["name"].as_str().unwrap().to_string();
    let sid: i64 = server_id.parse().unwrap();
    w.http(
        "POST",
        "/reserve-address",
        &serde_json::json!({"labels":{"managed-by":"daal-deploy","daal-relay":relay},"server":sid}).to_string(),
    );
    // Something in the account Daal did not make.
    let theirs = w.http("POST", "/reserve-address", &serde_json::json!({"labels":{},"server":0}).to_string());
    let theirs_id = theirs["id"].as_i64().unwrap().to_string();

    // Phone B holds a token for the same account and no record of it.
    let b = w.phone("phone-b");
    let _ = ready_to_build(&b);
    let o = daal_wizard::servers::servers_overview(&b).expect("servers");
    assert_eq!(o.accounts.len(), 1, "{o:#?}");
    let acc = &o.accounts[0];
    assert!(acc.complete && acc.servers_listed && acc.error_code.is_empty(), "{acc:#?}");
    let srv = acc.servers.iter().find(|s| s.id == server_id).expect("the stranded server is listed");
    assert_eq!(srv.place, "daal_elsewhere", "{srv:?}");
    assert!(srv.can_delete && srv.created_unix > 0, "{srv:?}");
    let left = acc.leftovers.iter().find(|l| l.id == theirs_id).expect("their address is shown");
    assert!(!left.can_delete, "an address Daal did not make is never deleted: {left:?}");
    let text = serde_json::to_string(&o).unwrap();
    assert!(!text.contains(TOKEN), "the token never leaves Rust");

    let rep = daal_wizard::servers::server_delete(
        &b,
        &acc.account_key,
        &acc.key_id,
        &srv.id,
        &srv.name,
        srv.created_unix,
        &srv.public_ip,
    )
    .expect("delete");
    assert_eq!(rep.code, "deleted", "{rep:#?}");

    let st = w.state();
    assert_eq!(len(&st, "servers"), 0, "{st:#}");
    assert_eq!(len(&st, "firewalls"), 0, "{st:#}");
    assert_eq!(len(&st, "ssh_keys"), 0, "{st:#}");
    let fips = st["floating_ips"].as_array().unwrap();
    assert_eq!(fips.len(), 1, "only the address Daal did not make is left: {st:#}");
    assert_eq!(fips[0]["id"], theirs["id"]);
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

// ======================================================= backup wave
//
// The backup wave end to end: one store is "phone A", a second store
// with its own custody stub (its own binding salt, so A's wrapped keys
// cannot open there) is "phone B". The backup file is the only thing
// that crosses between them.

use daal_wizard::publisher_backup as pb;

fn users_on(st: &Value) -> Vec<String> {
    let mut u: Vec<String> =
        server_of(st)["users"].as_array().unwrap().iter().map(|v| v.as_str().unwrap().to_string()).collect();
    u.sort();
    u
}

#[test]
fn bk_a_backup_restored_on_an_empty_phone_keeps_serving_the_family() {
    let Some(w) = World::start() else { return };
    let a = w.phone("phone-a");
    let op = provisioned(&w, &a);
    let mut people = Vec::new();
    for n in ["Bahar", "Dara", "Sima"] {
        let (_p, addr) = person(&w, n);
        people.push(recipient_provision(&a, op, &addr, n).expect("add a person"));
    }
    let removed = recipient_revoke(&a, op, people[1].id).expect("remove Dara");
    let row_a = a.db.get(op).unwrap();

    // Phone A: recovery words, confirmed, then the backup file.
    let words = pb::words_new(&a).unwrap().words;
    assert_eq!(words.len(), 12);
    let answers: Vec<pb::WordAnswer> =
        [0u32, 6, 11].iter().map(|&i| pb::WordAnswer { index: i, word: words[i as usize].clone() }).collect();
    pb::words_confirm(&a, &answers).expect("confirm the words");
    let made = pb::backup_make_file(&a, None).expect("make the backup");
    pb::backup_mark_made(&a, &made).unwrap();
    let st_a = pb::backup_status(&a).unwrap();
    assert!(st_a.last_backup_at_unix > 0 && !st_a.stale, "{st_a:?}");
    let bytes = std::fs::read(&made.path).unwrap();
    for secret in [TOKEN, row_a.publisher_pub_hex.as_str(), "Bahar", "Sima"] {
        assert!(!bytes.windows(secret.len()).any(|x| x == secret.as_bytes()), "{secret:?} is readable in the file");
    }

    // Phone B: freshly installed, but it is also someone's own phone.
    let b = w.phone("phone-b");
    let b_ident = daal_wizard::recipient_identity::get_or_create(&b).unwrap();
    let picked = b.staging_dir.join("picked");
    std::fs::create_dir_all(&picked).unwrap();
    let file = picked.join("x.bin");
    std::fs::copy(&made.path, &file).unwrap();
    assert!(pb::backup_inspect(&b, &file).unwrap().existing.is_none(), "an empty phone needs no replace");
    let typed = words.join(" ");
    let pv = pb::backup_open(&b, &file, &typed).expect("open the backup");
    assert!(pv.replace.is_none());
    assert_eq!(pv.contents.relays.len(), 1);
    assert_eq!(pv.contents.relays[0].people, 2, "{pv:?}");
    assert_eq!(pv.contents.relays[0].removed_people, 1, "{pv:?}");
    assert!(pv.contents.includes_hosting_key);
    pb::backup_restore(&b, &file, &typed, None).expect("restore");

    let row_b = b.db.get(op).unwrap();
    assert_eq!(row_b.publisher_pub_hex, row_a.publisher_pub_hex);
    assert_eq!(row_b.mgmt_tls_fingerprint, row_a.mgmt_tls_fingerprint);
    assert_eq!(row_b.helper_ip, "", "phone B finds its own address");
    assert_eq!(daal_wizard::recipient_identity::get_or_create(&b).unwrap().address, b_ident.address, "B's own identity is untouched");
    let st_b = pb::backup_status(&b).unwrap();
    assert!(st_b.restore_notice.is_some() && !st_b.restore_pending && !st_b.stale, "{st_b:?}");

    // From phone B: the health check (after the address detection the
    // relay page does when the stored one is empty).
    let e = daal_wizard::relay_health::relay_health(&b, op, true).expect_err("no address yet");
    assert!(e.to_string().starts_with("E_HELPER_IP_MISSING"), "the UI detects on this code: {e}");
    set_helper_ip(&b, op, "127.0.0.1", "manual").unwrap();
    let h = daal_wizard::relay_health::relay_health(&b, op, true).expect("health from phone B");
    assert_eq!(h.overall, "working", "{h:#?}");
    assert_eq!(h.management, "answers", "{h:#?}");
    assert_eq!(h.keys_match, Some(true), "{h:#?}");
    assert_eq!(h.people_missing, Some(0), "{h:#?}");

    // A third person, added from phone B.
    let (kian_phone, kian_addr) = person(&w, "Kian");
    let kian = recipient_provision(&b, op, &kian_addr, "Kian").expect("add a person from phone B");
    assert!(
        people.iter().all(|p| p.name != kian.name),
        "the name counter came along: {} is new",
        kian.name
    );
    let mut want = vec![people[0].name.clone(), people[2].name.clone(), kian.name.clone()];
    want.sort();
    assert_eq!(users_on(&w.state()), want);
    assert!(pb::backup_status(&b).unwrap().stale, "a new person makes the backup out of date");

    // Kian's file, made on phone B, opens on Kian's phone and is signed
    // by the relay's ORIGINAL publisher key.
    let sent = kian_phone.staging_dir.join("from-b.sbpx");
    std::fs::copy(&kian.sbpx_path, &sent).unwrap();
    let plain = import_sbpx(&kian_phone, &sent).expect("only Kian's phone opens it");
    verify_plain(&plain);
    let sbp = bundle_rs::parse_sbp(&std::fs::read(&plain).unwrap()).unwrap();
    assert_eq!(hex::encode(&sbp.publisher_pub), row_a.publisher_pub_hex, "signed by the key phone A made");

    // The relay is rebuilt from phone B; one press renews everyone, and
    // the person removed on phone A stays removed.
    rotate_execute(
        &b,
        op,
        RotateExecuteInput {
            level: "L4".into(),
            reason: "e2e".into(),
            helper_ip: Some("127.0.0.1".into()),
            new_region: Some("hel1".into()),
            ..Default::default()
        },
        &mut |_| {},
    )
    .expect("rebuild the relay from phone B");
    assert!(users_on(&w.state()).is_empty(), "a new server knows nobody");
    let rep = daal_wizard::renew::renew_everyone(&b, op, &mut |_| {}).expect("renew from phone B");
    assert!(rep.all_done, "{rep:#?}");
    assert!(
        rep.items.iter().all(|i| i.recipient_id != Some(removed.id) || i.status == "removed_from_server"),
        "{rep:#?}"
    );
    assert_eq!(users_on(&w.state()), want, "exactly the people not removed are on the new server");
    assert!(!users_on(&w.state()).contains(&removed.name));
    assert_eq!(len(&w.state(), "unmodelled"), 0);
}

/// PB-1 / PB-2 end to end: the backup is a snapshot, and phone A keeps
/// changing the relay after it is made. Phone B, restored from it, must
/// not give a removed person access back, must ask about each by name,
/// and can remove a person it has no name for.
#[test]
fn bk_after_a_restore_nobody_removed_since_the_backup_comes_back_and_a_newer_person_can_be_removed() {
    use daal_wizard::restore_settle as rs;
    let Some(w) = World::start() else { return };
    let a = w.phone("phone-a");
    let op = provisioned(&w, &a);
    let mut people = Vec::new();
    let mut phones = Vec::new();
    for n in ["Bahar", "Dara", "Sima", "Taraneh"] {
        let (p, addr) = person(&w, n);
        people.push(recipient_provision(&a, op, &addr, n).expect("add a person"));
        phones.push(p);
    }
    let (bahar, dara, sima, taraneh) = (&people[0], &people[1], &people[2], &people[3]);

    let words = pb::words_new(&a).unwrap().words;
    let answers: Vec<pb::WordAnswer> =
        [0u32, 6, 11].iter().map(|&i| pb::WordAnswer { index: i, word: words[i as usize].clone() }).collect();
    pb::words_confirm(&a, &answers).expect("confirm the words");
    let made = pb::backup_make_file(&a, None).expect("make the backup");
    pb::backup_mark_made(&a, &made).unwrap();

    // AFTER the backup, on phone A: Dara and Sima are removed, Kian added.
    recipient_revoke(&a, op, dara.id).expect("remove Dara on phone A");
    recipient_revoke(&a, op, sima.id).expect("remove Sima on phone A");
    let (_kian_phone, kian_addr) = person(&w, "Kian");
    let kian = recipient_provision(&a, op, &kian_addr, "Kian").expect("add Kian on phone A");
    let mut on_relay = vec![bahar.name.clone(), taraneh.name.clone(), kian.name.clone()];
    on_relay.sort();
    assert_eq!(users_on(&w.state()), on_relay);

    // Phone B restores the older backup.
    let b = w.phone("phone-b");
    let file = b.staging_dir.join("picked.bin");
    std::fs::copy(&made.path, &file).unwrap();
    let typed = words.join(" ");
    pb::backup_restore(&b, &file, &typed, None).expect("restore");
    set_helper_ip(&b, op, "127.0.0.1", "manual").unwrap();

    // "Renew everyone's files", pressed first thing: nobody is created,
    // Dara and Sima wait for an answer, and it is not "all done".
    let writes0 = server_of(&w.state())["mgmt_writes"].clone();
    let rep = daal_wizard::renew::renew_everyone(&b, op, &mut |_| {}).expect("renew from phone B");
    assert!(!rep.all_done, "{rep:#?}");
    for p in [dara, sima] {
        let it = rep.items.iter().find(|i| i.recipient_id == Some(p.id)).expect("listed");
        assert_eq!((it.status.as_str(), it.reason.as_str()), ("needs_answer", "restore_unanswered"), "{it:?}");
        assert!(it.sbpx_path.is_empty(), "no file for someone waiting: {it:?}");
    }
    let st = w.state();
    assert_eq!(users_on(&st), on_relay, "renew created nobody the relay did not know");
    assert_eq!(server_of(&st)["mgmt_writes"], writes0, "and wrote nothing to the relay");

    // The health check says two answers are needed, nobody "missing",
    // and one person on the relay this phone has no name for.
    let h = daal_wizard::relay_health::relay_health(&b, op, true).expect("health from phone B");
    assert_eq!(h.people_needing_answer, 2, "{h:#?}");
    assert_eq!(h.people_missing, Some(0), "a question is not an invitation to renew: {h:#?}");
    assert_eq!(h.people_unknown, Some(1), "{h:#?}");
    let summary = list_operators(&b).unwrap().into_iter().find(|s| s.id == op).unwrap();
    assert_eq!(summary.people_needing_answer, 2);

    // Asked about BY NAME.
    let u = rs::restore_unsettled(&b, op).expect("who to ask about");
    assert!(u.checked && u.check_error.is_none(), "{u:?}");
    let asked: Vec<(i64, &str)> = u.people.iter().map(|p| (p.recipient_id, p.name.as_str())).collect();
    assert_eq!(asked, vec![(dara.id, "Dara"), (sima.id, "Sima")]);

    // Dara "was removed": marked removed here and never created.
    rs::restore_answer(&b, op, dara.id, false).expect("Dara was removed");
    assert!(b.db.get_recipient(op, dara.id).unwrap().unwrap().revoked_at_unix > 0);
    // Sima "still should have access".
    rs::restore_answer(&b, op, sima.id, true).expect("Sima keeps access");
    let e = rs::restore_answer(&b, op, sima.id, false).expect_err("asked once");
    assert!(e.to_string().starts_with("E_RESTORE_ALREADY_ANSWERED"), "{e}");
    assert!(rs::restore_unsettled(&b, op).unwrap().people.is_empty());

    let rep = daal_wizard::renew::renew_everyone(&b, op, &mut |_| {}).expect("renew after the answers");
    assert!(rep.all_done, "{rep:#?}");
    let it = rep.items.iter().find(|i| i.recipient_id == Some(sima.id)).expect("Sima listed");
    assert_eq!(it.status, "done", "{it:?}");
    assert!(
        rep.items.iter().all(|i| i.recipient_id != Some(dara.id) || i.status == "removed_from_server"),
        "{rep:#?}"
    );
    let mut want = vec![bahar.name.clone(), sima.name.clone(), taraneh.name.clone(), kian.name.clone()];
    want.sort();
    assert_eq!(users_on(&w.state()), want, "Sima is back, Dara is not");
    // Sima's new file opens on Sima's phone and verifies.
    let sent = phones[2].staging_dir.join("from-b.sbpx");
    std::fs::copy(&it.sbpx_path, &sent).unwrap();
    verify_plain(&import_sbpx(&phones[2], &sent).expect("Sima's phone opens it"));

    // Kian, added on phone A after the backup, shows as relay-only.
    let ro = rs::relay_only_users(&b, op).expect("relay-only");
    assert!(ro.checked, "{ro:?}");
    assert_eq!(ro.users, vec![kian.name.clone()]);
    // A name in this phone's list is never removed this way.
    let e = rs::relay_only_revoke(&b, op, &bahar.name).expect_err("Bahar is in the list");
    assert!(e.to_string().starts_with("E_RELAY_USER_IN_LIST"), "{e}");
    let e = rs::relay_only_revoke(&b, op, &dara.name).expect_err("Dara is in the list, removed");
    assert!(e.to_string().starts_with("E_RELAY_USER_IN_LIST"), "{e}");
    rs::relay_only_revoke(&b, op, &kian.name).expect("remove Kian by relay name");
    let mut want = vec![bahar.name.clone(), sima.name.clone(), taraneh.name.clone()];
    want.sort();
    assert_eq!(users_on(&w.state()), want, "only Kian left the relay");
    assert!(rs::relay_only_users(&b, op).unwrap().users.is_empty());
    let h = daal_wizard::relay_health::relay_health(&b, op, true).unwrap();
    assert_eq!((h.people_needing_answer, h.people_missing, h.people_unknown), (0, Some(0), Some(0)), "{h:#?}");

    // A person added from phone B afterwards does not take Kian's name.
    let (_z, zaddr) = person(&w, "Ziba");
    let ziba = recipient_provision(&b, op, &zaddr, "Ziba").expect("add from phone B");
    assert!(![&bahar.name, &dara.name, &sima.name, &taraneh.name, &kian.name].contains(&&ziba.name), "{}", ziba.name);
    assert_eq!(len(&w.state(), "unmodelled"), 0);
}

/// PA-1: an address an earlier try could not give back, on a relay that
/// then finished, is given back on its own; the live server is not
/// touched.
#[test]
fn pa1_an_address_left_by_an_earlier_try_is_given_back_and_the_relay_keeps_running() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let id = ready_to_build(&ctx);
    let server_id = killed_setup(&w, &ctx, id);
    let relay = server_of(&w.state())["name"].as_str().unwrap().to_string();
    let sid: i64 = server_id.parse().unwrap();
    let fip = w.http(
        "POST",
        "/reserve-address",
        &serde_json::json!({"labels":{"managed-by":"daal-deploy","daal-relay":relay},"server":sid}).to_string(),
    );
    let ip = fip["ip"].as_str().unwrap().to_string();
    w.http("POST", "/fail-fip-deletes?n=1", "");
    let rep = setup_remove_server(&ctx, id).expect("delete what the setup made");
    assert!(rep.server_deleted && rep.addresses.iter().any(|a| a.ip == ip && a.code == "release_failed"), "{rep:?}");

    // Started again; this time the relay finishes.
    provision_run(&ctx, id, "", &mut |_| {}).expect("set up again");
    assert_eq!(ctx.db.get(id).unwrap().status, "provisioned");
    let s = list_operators(&ctx).unwrap().into_iter().find(|s| s.id == id).unwrap();
    assert_eq!(s.unreleased_addresses, vec![ip.clone()], "the card still says it costs money");
    let st = w.state();
    let live = server_of(&st)["id"].clone();
    assert_eq!(len(&st, "floating_ips"), 1);

    // "Try again" on the live relay.
    let r = daal_wizard::commands::release_address(&ctx, id, &ip).expect("give the address back");
    assert_eq!(r.code, "released", "{r:?}");
    assert!(r.still_billing.is_empty(), "{r:?}");
    let st = w.state();
    assert_eq!(len(&st, "floating_ips"), 0, "{st:#}");
    assert_eq!(server_of(&st)["id"], live, "the live server is still there");
    assert_eq!(server_of(&st)["status"], "running", "{st:#}");
    assert!(list_operators(&ctx).unwrap().into_iter().find(|s| s.id == id).unwrap().unreleased_addresses.is_empty());
    let h = daal_wizard::relay_health::relay_health(&ctx, id, true).expect("health");
    assert_eq!(h.overall, "working", "{h:#?}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

/// The 2026-12-14 phone walk: a relay's server was deleted at the
/// hosting company, and later a plain server ("plain-c") rented on the
/// same account got its old IPv4. The relay's record still names the
/// gone server. The Servers page lists plain-c as not made by Daal, not
/// as the relay's, and deletes it once picked; the relay stays.
#[test]
fn a_plain_server_at_a_relays_recycled_address_is_not_the_relays() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let st = w.state();
    let sid = server_of(&st)["id"].as_i64().unwrap();
    let ip = server_of(&st)["ip"].as_str().unwrap().to_string();
    let rec: Value = serde_json::from_str(&ctx.db.get(op).unwrap().operator_record_json).unwrap();
    assert_eq!(rec["public_ip"].as_str(), Some(ip.as_str()), "the relay's record names this address");
    let nid = w.http("POST", &format!("/servers/{sid}/recycle-address?name=plain-c"), "")["id"].as_i64().unwrap();
    assert_ne!(nid, sid);

    let o = daal_wizard::servers::servers_overview(&ctx).expect("servers");
    let acc = &o.accounts[0];
    let srv = acc.servers.iter().find(|s| s.id == nid.to_string()).expect("the server is listed").clone();
    assert_eq!(srv.public_ip, ip, "the same address: {srv:?}");
    assert_eq!((srv.place.as_str(), srv.relay_id, srv.match_by.as_str()), ("not_daal", None, ""), "{srv:?}");
    assert!(srv.can_delete, "{srv:?}");
    let out = daal_wizard::servers::server_delete(&ctx, &acc.account_key, &acc.key_id, &srv.id, &srv.name, srv.created_unix, &srv.public_ip)
        .expect("delete");
    assert_eq!(out.code, "deleted", "{out:#?}");
    let st = w.state();
    assert_eq!(len(&st, "servers"), 0, "{st:#}");
    assert_eq!(ctx.db.get(op).expect("the relay is kept").status, "provisioned");
}

/// PA-3: the recorded server id is stale (the server was deleted at the
/// hosting company's website and a new one made there with the same
/// name, here at the same address). Deleting the relay finds the server
/// by its derived name and does NOT delete it unasked. The Servers page
/// lists it as the relay's (its address is the relay's) and never
/// deletes it. Once the relay is removed from Daal only, the server is
/// "Made by Daal, not on this phone" and is deleted once picked.
#[test]
fn pa3_a_stale_server_id_is_caught_by_the_relays_name_and_deleted_once_picked() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = provisioned(&w, &ctx);
    let st = w.state();
    let sid = server_of(&st)["id"].as_i64().unwrap();
    let name = server_of(&st)["name"].as_str().unwrap().to_string();
    let nid = w.http("POST", &format!("/servers/{sid}/replace-in-console"), "")["id"].as_i64().unwrap();
    assert_ne!(nid, sid);

    let rep = relay_destroy(&ctx, op, true).expect("a report, not a failure");
    assert!(!rep.server_deleted, "{rep:?}");
    assert_eq!(rep.other_server_id, nid.to_string(), "{rep:?}");
    assert_eq!(rep.other_server_name, name, "{rep:?}");
    assert!(!rep.local_removed && !rep.retry_needed, "{rep:?}");
    assert!(rep.warnings.iter().all(|x| !x.contains("daal-deploy ")), "{rep:?}");
    let st = w.state();
    assert_eq!(server_of(&st)["id"].as_i64().unwrap(), nid, "nothing was deleted unasked");
    let row = ctx.db.get(op).expect("the relay is kept");
    assert!(!row.cloud_token_keystore_alias.is_empty(), "and its hosting key");

    // Accounts -> Servers: the server answers at the relay's address,
    // so it is the relay's here, and the page never deletes it.
    let o = daal_wizard::servers::servers_overview(&ctx).expect("servers");
    let acc = &o.accounts[0];
    let srv = acc.servers.iter().find(|s| s.id == nid.to_string()).expect("the server is listed").clone();
    assert_eq!((srv.place.as_str(), srv.relay_id, srv.match_by.as_str()), ("here", Some(op), "address"), "{srv:?}");
    assert!(!srv.can_delete, "{srv:?}");
    let e = daal_wizard::servers::server_delete(&ctx, &acc.account_key, &acc.key_id, &srv.id, &srv.name, srv.created_unix, &srv.public_ip)
        .unwrap_err();
    assert!(e.to_string().starts_with("E_ON_THIS_PHONE"), "{e}");
    assert_eq!(server_of(&w.state())["id"].as_i64().unwrap(), nid, "nothing was deleted");

    // Remove the relay from Daal only: the server is not on this phone
    // any more, and the page deletes it with what Daal made for it.
    let rep = relay_destroy(&ctx, op, false).expect("remove from Daal only");
    assert!(rep.local_removed && !rep.server_deleted, "{rep:?}");
    assert!(list_operators(&ctx).unwrap().iter().all(|s| s.id != op));
    // The Accounts page holds the hosting key now.
    daal_wizard::hosting_account::connect(&ctx, "hetzner", TOKEN).expect("connect");
    let o = daal_wizard::servers::servers_overview(&ctx).expect("servers");
    let acc = &o.accounts[0];
    let srv = acc.servers.iter().find(|s| s.id == nid.to_string()).expect("the server is listed");
    assert_eq!(srv.place, "daal_elsewhere", "{srv:?}");
    assert!(srv.can_delete, "{srv:?}");
    let out = daal_wizard::servers::server_delete(&ctx, &acc.account_key, &acc.key_id, &srv.id, &srv.name, srv.created_unix, &srv.public_ip)
        .expect("delete");
    assert_eq!(out.code, "deleted", "{out:#?}");
    let st = w.state();
    assert_eq!(len(&st, "servers"), 0, "{st:#}");
    assert_eq!(len(&st, "floating_ips"), 0, "{st:#}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

// --------------------------------------------------------------- notes

/// A person's GitHub key and account, as the fake GitHub knows them.
/// Not token-shaped on purpose.
const GH_TOKEN: &str = "fakeworld-github-token-0001";
const GH_LOGIN: &str = "famowner";

impl World {
    /// The fake GitHub accepts GH_TOKEN as GH_LOGIN's key.
    fn github_account(&self) {
        self.http(
            "POST",
            "/github/token",
            &serde_json::json!({"token": GH_TOKEN, "login": GH_LOGIN}).to_string(),
        );
    }

    /// Every note tag the fake GitHub holds for the switch's
    /// repository, lowest seq first: `{tag, seq, n}` (n in base64).
    fn notes(&self, d: &NotesDetail) -> Vec<Value> {
        let v = self.http("GET", &format!("/github/notes?owner={}&repo={}", d.owner, d.repo), "");
        v.as_array().cloned().unwrap_or_default()
    }

    /// A person's phone reads one file n: the relay's update secret as
    /// a person's file carries it, the relay's publisher key and pack
    /// id, the phone's clock. The reader is Go (`fakeworld read-note`):
    /// the phone's own opener and the helper's document verifier.
    fn read_note(&self, ctx: &WizardCtx, op: i64, n_b64: &str) -> Value {
        let held = HeldFile::now(ctx, op);
        self.read_note_as(ctx, &held, n_b64)
    }

    /// The same read by a phone that holds `held`: the secret and pack
    /// id of a file made before the relay's pack changed.
    fn read_note_as(&self, ctx: &WizardCtx, held: &HeldFile, n_b64: &str) -> Value {
        let req = serde_json::json!({
            "n": n_b64,
            "secret_b64": held.secret_b64.as_str(),
            "audience": held.audience,
            "publisher_pub_hex": held.publisher_pub_hex,
            "relay_pack_id": held.relay_pack_id,
            "now_unix": (ctx.clock)(),
        });
        let mut child = Command::new(&self.fakeworld)
            .arg("read-note")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .expect("start fakeworld read-note");
        child.stdin.take().unwrap().write_all(req.to_string().as_bytes()).unwrap();
        let out = child.wait_with_output().unwrap();
        assert!(out.status.success(), "read-note: {:?}", out.status);
        serde_json::from_slice(&out.stdout).expect("read-note answer")
    }

    fn old_helper(&self, on: bool) {
        if on {
            std::fs::write(&self.old_helper, b"").unwrap();
        } else {
            let _ = std::fs::remove_file(&self.old_helper);
        }
    }

    /// An app update: the helper knows `sign-freshness` again and is
    /// another file (its size changes, so `helper_identity` does).
    fn update_helper(&self) {
        self.old_helper(false);
        let mut f = std::fs::OpenOptions::new().append(true).open(&self.wrapper).unwrap();
        std::io::Write::write_all(&mut f, b"# updated\n").unwrap();
    }
}

/// What a person's file made now carries for reading notes: the update
/// secret and its audience, the publisher key and the pack id.
struct HeldFile {
    secret_b64: String,
    audience: String,
    publisher_pub_hex: String,
    relay_pack_id: String,
}

impl HeldFile {
    fn now(ctx: &WizardCtx, op: i64) -> HeldFile {
        let u = daal_wizard::addon_standby::people_secret_for_file(ctx, op, "")
            .expect("the relay's update secret")
            .expect("the relay has a signed pack");
        let row = ctx.db.get(op).unwrap();
        HeldFile {
            secret_b64: u.secret_b64.as_str().to_string(),
            audience: u.audience,
            publisher_pub_hex: row.publisher_pub_hex,
            relay_pack_id: row.signed_sbp_relay_pack_id.unwrap_or_default(),
        }
    }
}

fn detail(row: &AddonRow) -> NotesDetail {
    serde_json::from_value(row.detail.clone()).unwrap()
}

fn gittag_row(ctx: &WizardCtx, op: i64) -> AddonRow {
    addons::list(ctx, op).unwrap().into_iter().find(|r| r.kind == AddonKind::Gittag).expect("the GitHub switch's row")
}

/// The relay as these tests need it: built against the fake, its pack
/// signed with no mirror and no pack address, GitHub connected.
fn relay_with_no_mirror(w: &World, ctx: &WizardCtx) -> i64 {
    let op = provisioned(w, ctx);
    assert!(ctx.db.list_freshness_endpoints(op).unwrap().is_empty(), "the relay has no mirror");
    let row = ctx.db.get(op).unwrap();
    assert!(row.freshness_pack_url.is_empty(), "and no pack address");
    assert!(row.signed_sbp_sha256.as_deref().is_some_and(|s| !s.is_empty()), "its pack is signed");
    w.github_account();
    let chk = github_connect(ctx, GithubConnectInput { token: GH_TOKEN.into() }, &mut |_| {}).expect("connect GitHub");
    assert!(chk.stored && chk.login == GH_LOGIN, "{chk:?}");
    op
}

/// What makes a note real here: it opens with the relay's update
/// secret, its document verifies and names no address, and the pack
/// beside it is the relay's signed pack, the one the document names.
/// Filler, a document with an address, or a note without its pack all
/// fail this.
fn assert_real_note(ctx: &WizardCtx, op: i64, reading: &Value) {
    let row = ctx.db.get(op).unwrap();
    let sha = row.signed_sbp_sha256.unwrap().to_ascii_lowercase();
    assert_eq!(reading["real"], true, "the note is not real: {reading:#}");
    assert_eq!(reading["notes_only"], true, "{reading:#}");
    assert_eq!(reading["current_bundle_sha256"].as_str().unwrap(), sha, "the document names the relay's pack");
    assert_eq!(reading["pack_sha256"].as_str().unwrap(), sha, "the pack beside it is that pack: {reading:#}");
    assert_eq!(reading["relay_pack_id"].as_str().unwrap(), row.signed_sbp_relay_pack_id.unwrap());
}

/// NOTES-WIZ-E2E (specs/update-ladder-v2.md §6.8, lane 1F). A relay with
/// no mirror turns its GitHub switch on. The app, through the real
/// helper, signs a notes-only document and writes a note to the fake
/// GitHub; a reader holding the relay's update secret opens the file n
/// the fake received and gets the document and the pack it names.
#[test]
fn notes_a_relay_with_no_mirror_writes_a_real_note_the_reader_opens() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = relay_with_no_mirror(&w, &ctx);

    let row = gittag_on(&ctx, NotesOnInput { operator_id: op }, &mut |_| {}).expect("turn the GitHub switch on");
    assert_eq!(row.state, AddonState::Ready);
    let d = detail(&row);
    assert!(d.carried_document, "the first note of a new switch is a real one: {d:?}");
    assert_eq!((d.filler_reason.as_str(), d.sign_code.as_str()), ("", ""), "{d:?}");

    // The note document the event signed: notes-only, for this pack.
    let doc: Value =
        serde_json::from_slice(&std::fs::read(daal_wizard::freshness::note_document_path(&ctx, op)).unwrap()).unwrap();
    assert_eq!(doc["current_signed_url"], "", "{doc:#}");
    assert_eq!(
        doc["current_bundle_sha256"].as_str().unwrap(),
        ctx.db.get(op).unwrap().signed_sbp_sha256.unwrap().to_ascii_lowercase()
    );

    let notes = w.notes(&d);
    assert_eq!(notes.len(), 1, "one tag: {notes:?}");
    assert_real_note(&ctx, op, &w.read_note(&ctx, op, notes[0]["n"].as_str().unwrap()));

    let st = w.state();
    assert!(len(&st, "github_requests") > 0, "{st:#}");
    assert_eq!(st["cloudflare_fetches"], 0, "{st:#}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

/// Rule B4: a relay whose GitHub switch was turned on by a build that
/// signed no note document. Its notes are filler, and the reader says
/// so. At the next app-open pass (`tick`) this build signs one and
/// writes a real note.
#[test]
fn notes_a_switch_that_was_on_before_gets_a_real_note_at_the_next_pass() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = relay_with_no_mirror(&w, &ctx);

    // The older build: its helper has no sign-freshness, so the switch
    // turns on with filler.
    w.old_helper(true);
    let row = gittag_on(&ctx, NotesOnInput { operator_id: op }, &mut |_| {}).expect("the switch turns on anyway");
    assert_eq!(row.state, AddonState::Ready);
    let d = detail(&row);
    assert!(!d.carried_document, "{d:?}");
    assert_eq!((d.filler_reason.as_str(), d.sign_code.as_str()), ("sign_failed", "helper_too_old"), "{d:?}");
    assert!(!daal_wizard::freshness::note_document_path(&ctx, op).exists(), "no note document");
    let notes = w.notes(&d);
    assert_eq!(notes.len(), 1, "{notes:?}");
    // The check fails on filler: this is what a phone found on GitHub.
    let filler = w.read_note(&ctx, op, notes[0]["n"].as_str().unwrap());
    assert_eq!(filler["real"], false, "{filler:#}");
    assert_eq!(filler["why"], "did_not_open", "{filler:#}");

    // The row as that older build left it: no reason, no code.
    let mut det = row.detail.clone();
    det["filler_reason"] = Value::from("");
    det["sign_code"] = Value::from("");
    addons::set_detail(&ctx, row.id, &det).unwrap();

    // This build opens: its helper knows the verb.
    w.old_helper(false);
    let rep = notes_tick(&ctx).expect("the app-open pass");
    assert_eq!((rep.written, rep.failed), (1, 0), "{rep:?}");
    let d = detail(&gittag_row(&ctx, op));
    assert!(d.carried_document, "{d:?}");
    assert_eq!((d.filler_reason.as_str(), d.sign_code.as_str()), ("", ""), "{d:?}");
    let notes = w.notes(&d);
    assert_eq!(notes.len(), 2, "a new tag: {notes:?}");
    assert_real_note(&ctx, op, &w.read_note(&ctx, op, notes[1]["n"].as_str().unwrap()));

    // The next pass has nothing to do: the document is usable and this
    // week's note is written.
    let rep = notes_tick(&ctx).unwrap();
    assert_eq!((rep.written, rep.failed), (0, 0), "{rep:?}");
    assert_eq!(w.notes(&d).len(), 2);
    let st = w.state();
    assert_eq!(st["cloudflare_fetches"], 0, "{st:#}");
    assert_eq!(len(&st, "unmodelled"), 0, "{st:#}");
}

/// Rule B4, the retry: a signing that failed this build's way (the
/// helper had no verb) keeps its code on the row. The same helper is
/// not asked again, not even once RETRY_AFTER_SECONDS have gone
/// (PUB-5: `helper_too_old` waits for another helper). The pass after
/// an app update brings a new helper signs and writes a real note.
#[test]
fn notes_a_failed_signing_waits_for_a_new_helper_and_then_real() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = relay_with_no_mirror(&w, &ctx);
    w.old_helper(true);
    let row = gittag_on(&ctx, NotesOnInput { operator_id: op }, &mut |_| {}).expect("the switch turns on anyway");
    let d = detail(&row);
    assert_eq!(d.sign_code, "helper_too_old", "{d:?}");

    let rep = notes_tick(&ctx).unwrap();
    assert_eq!((rep.written, rep.failed), (0, 0), "too soon: {rep:?}");
    assert_eq!(w.notes(&d).len(), 1);

    w.clock_offset.store(daal_wizard::addon_notes::RETRY_AFTER_SECONDS + 60, Ordering::SeqCst);
    let rep = notes_tick(&ctx).unwrap();
    assert_eq!((rep.written, rep.failed), (0, 0), "the same helper: {rep:?}");
    assert_eq!(w.notes(&d).len(), 1);

    w.update_helper();
    let rep = notes_tick(&ctx).unwrap();
    assert_eq!((rep.written, rep.failed), (1, 0), "{rep:?}");
    let d = detail(&gittag_row(&ctx, op));
    assert!(d.carried_document && d.sign_code.is_empty() && d.filler_reason.is_empty(), "{d:?}");
    let notes = w.notes(&d);
    assert_eq!(notes.len(), 2, "{notes:?}");
    assert_real_note(&ctx, op, &w.read_note(&ctx, op, notes[1]["n"].as_str().unwrap()));
    assert_eq!(len(&w.state(), "unmodelled"), 0);
}

/// Rule B2 end to end (review R-RIG-13): after the first real note, the
/// relay's pack changes through the wizard's own rotation, which signs
/// the pack again and publishes through the real helper. The next note
/// must carry the NEW pack and be read by a phone that still holds the
/// file from before the change: its document names the new pack and
/// supersedes the old pack id. The fake world models no floating
/// address and no standby, so the change here is the rebuild rung (L4);
/// the join under test (sign again, write the note, supersede the old
/// id) is the same code for every rung.
#[test]
fn notes_after_the_pack_changes_the_next_note_carries_the_new_pack_for_the_old_file() {
    let Some(w) = World::start() else { return };
    let ctx = w.phone("publisher");
    let op = relay_with_no_mirror(&w, &ctx);
    let row = gittag_on(&ctx, NotesOnInput { operator_id: op }, &mut |_| {}).expect("turn the GitHub switch on");
    let d = detail(&row);
    assert!(d.carried_document, "{d:?}");
    assert_eq!(w.notes(&d).len(), 1);

    // The file a person holds from before the change.
    let held = HeldFile::now(&ctx, op);
    let old_sha = ctx.db.get(op).unwrap().signed_sbp_sha256.unwrap().to_ascii_lowercase();

    rotate_execute(
        &ctx,
        op,
        RotateExecuteInput {
            level: "L4".into(),
            reason: "e2e".into(),
            helper_ip: Some("127.0.0.1".into()),
            new_region: Some("hel1".into()),
            ..Default::default()
        },
        &mut |_| {},
    )
    .expect("the rotation signs the pack again and publishes the note");

    let after = ctx.db.get(op).unwrap();
    let new_sha = after.signed_sbp_sha256.clone().unwrap().to_ascii_lowercase();
    let new_id = after.signed_sbp_relay_pack_id.clone().unwrap();
    assert_ne!(new_sha, old_sha, "the pack changed");
    assert_ne!(new_id, held.relay_pack_id, "and its id");

    let notes = w.notes(&d);
    assert_eq!(notes.len(), 2, "the rotation wrote a second tag: {notes:?}");
    let reading = w.read_note_as(&ctx, &held, notes[1]["n"].as_str().unwrap());
    assert_eq!(reading["real"], true, "the old file's phone must read the new note: {reading:#}");
    assert_eq!(reading["notes_only"], true, "{reading:#}");
    assert_eq!(reading["current_bundle_sha256"].as_str().unwrap(), new_sha, "the document names the new pack");
    assert_eq!(reading["pack_sha256"].as_str().unwrap(), new_sha, "and the new pack travels beside it");
    assert_eq!(reading["relay_pack_id"].as_str().unwrap(), new_id, "{reading:#}");

    // The first note still names the old pack: the change is in the new
    // note, not a rewrite of the old one.
    let first = w.read_note_as(&ctx, &held, notes[0]["n"].as_str().unwrap());
    assert_eq!(first["current_bundle_sha256"].as_str().unwrap(), old_sha, "{first:#}");
    assert_eq!(len(&w.state(), "unmodelled"), 0);
}
