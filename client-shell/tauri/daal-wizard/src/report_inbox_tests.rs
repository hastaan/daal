//! Field test (specs/field-test-v1.md §1.4, §7.4–§7.6): the reports
//! inbox and the per-tester switch, driven through the real command
//! functions against `MockRunner` and a fake inbox (the `daal-deploy`
//! verbs answered in-process). Nothing here reaches Google or a relay.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex};

use crate::cli_bridge::{BridgeError, CliRunner, MockRunner, Pricing};
use crate::commands::{
    provision_run, publisher_keygen, select_profile, set_helper_ip, sign_relaypack, store_cloud_token,
    WizardCtx, WizardError,
};
use crate::device_custody::{DeviceCustody, FileCustody};
use crate::fieldtest_testers::{self as testers, RESERVED_SLOT};
use crate::keystore::Keystore;
use crate::operator_db::OperatorDb;
use crate::recipient_book::{recipient_list, recipient_provision, recipient_repack_sbpx};
use crate::report_inbox::{self as inbox, DROP_KEY_ALIAS, DROP_URL_ALIAS};
use crate::report_key::{self, FIELDTEST_KEY_ALIAS, FIELDTEST_RETIRED_ALIAS};

const FP: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const INBOX_URL: &str = "https://script.google.com/macros/s/AKfycbzINBOXinbox0123456789abcdef/exec";
const UPDATE_URL: &str = "https://script.google.com/macros/s/AKfycbzUPDATEupdate0123456789abcd/exec";
const DROP_KEY: [u8; 32] = [7u8; 32];
const T0: i64 = 1_800_000_000;
const MAGIC: &[u8] = b"DSBR\x00\x01";

// ---------------------------------------------------------------------
// The fake inbox
// ---------------------------------------------------------------------

#[derive(Clone)]
struct StoredPart {
    id: String,
    slot: String,
    rid: String,
    i: u32,
    n: u32,
    data: Vec<u8>,
}

#[derive(Default)]
struct FakeInbox {
    parts: Vec<StoredPart>,
    acked: Vec<String>,
    revoked: Vec<String>,
    /// Exit code of `--ping` (0 = ok).
    ping_rc: i32,
    /// Exit code of `--selftest` (0 = ok).
    selftest_rc: i32,
    /// Exit code of the ack (0 = ok).
    ack_rc: i32,
    /// What the armored paste opens to, and with which key (hex).
    paste: Option<(String, String)>,
    calls: Vec<Vec<String>>,
    /// The ids reports-pull was told were held already.
    skipped: Vec<String>,
}

fn fail(rc: i32, word: &str) -> BridgeError {
    BridgeError::SubprocessFailed { rc, stderr: format!("{{\"error\":\"{word}\"}}\n") }
}

fn arg_after<'a>(args: &'a [String], flag: &str) -> Option<&'a str> {
    args.iter().position(|a| a == flag).and_then(|i| args.get(i + 1)).map(String::as_str)
}

fn answer(fake: &Arc<Mutex<FakeInbox>>, args: &[String], stdin: &[u8]) -> Result<Vec<u8>, BridgeError> {
    let mut f = fake.lock().unwrap();
    f.calls.push(args.to_vec());
    match args.first().map(String::as_str) {
        Some("report-drop-script") => Ok(br#"{"script":"// Drop.gs with the key","manifest":"{}"}"#.to_vec()),
        Some("report-drop-slot") => {
            let s = arg_after(args, "--revoke").expect("revoke").to_string();
            f.revoked.push(s);
            Ok(br#"{"ok":true}"#.to_vec())
        }
        Some("report-open") => {
            let key = String::from_utf8_lossy(stdin).trim().to_string();
            match &f.paste {
                Some((json, k)) if *k == key => Ok(json.clone().into_bytes()),
                Some(_) => Err(BridgeError::SubprocessFailed { rc: 1, stderr: "open: not sealed to this key\n".into() }),
                None => Err(BridgeError::SubprocessFailed { rc: 1, stderr: "dearmor: no armor\n".into() }),
            }
        }
        Some("reports-pull") => {
            if args.iter().any(|a| a == "--ping") {
                return match f.ping_rc {
                    0 => Ok(br#"{"ok":true}"#.to_vec()),
                    3 => Err(fail(3, "unreachable")),
                    rc => Err(fail(rc, "not_drop")),
                };
            }
            if args.iter().any(|a| a == "--selftest") {
                return match f.selftest_rc {
                    0 => Ok(br#"{"ok":true}"#.to_vec()),
                    rc => Err(fail(rc, "drive")),
                };
            }
            if let Some(dir) = arg_after(args, "--out-dir") {
                let skip: Vec<String> = arg_after(args, "--skip-ids-file")
                    .map(|p| serde_json::from_slice(&std::fs::read(p).unwrap()).unwrap())
                    .unwrap_or_default();
                f.skipped.extend(skip.iter().cloned());
                let mut out = Vec::new();
                for p in f.parts.iter().filter(|p| !skip.contains(&p.id)) {
                    std::fs::write(std::path::Path::new(dir).join(format!("{}.part", p.id)), &p.data).unwrap();
                    out.push(serde_json::json!({"id":p.id,"slot":p.slot,"rid":p.rid,"i":p.i,"n":p.n,"size":p.data.len()}));
                }
                return Ok(serde_json::json!({"parts": out, "more": false}).to_string().into_bytes());
            }
            if let Some(file) = arg_after(args, "--ack-ids-file") {
                if f.ack_rc != 0 {
                    return Err(fail(f.ack_rc, "unreachable"));
                }
                let ids: Vec<String> = serde_json::from_slice(&std::fs::read(file).unwrap()).unwrap();
                f.parts.retain(|p| !ids.contains(&p.id));
                let n = ids.len();
                f.acked.extend(ids);
                return Ok(format!("{{\"deleted\":{n}}}").into_bytes());
            }
            panic!("reports-pull without a mode: {args:?}");
        }
        other => Err(BridgeError::SubprocessFailed { rc: 2, stderr: format!("unknown subcommand {other:?}\n") }),
    }
}

// ---------------------------------------------------------------------
// The fixture
// ---------------------------------------------------------------------

struct Fx {
    ctx: WizardCtx,
    mock: Arc<MockRunner>,
    fake: Arc<Mutex<FakeInbox>>,
    clock: Arc<AtomicI64>,
    _dir: tempfile::TempDir,
}

fn record() -> String {
    serde_json::json!({
        "provider":"hetzner","server_id":"123","region":"fsn1",
        "server_type":"cx22","public_ip":"203.0.113.7",
        "toolbox_profile":"iran-default",
        "enabled_families":["vless-reality"],
        "publisher_pub_key":"ABEiM0RVZneImaq7zN3u/wARIjNEVWZ3iJmqu8zd7v8=",
        "mgmt_port":42424,
        "mgmt_tls_fingerprint":FP,
        "candidates":[{"family":"vless-reality"}],
        "provisioned_at":"2026-12-09T10:00:00Z",
        "freshness_url":"",
        "site_name":"quietriver.com"
    })
    .to_string()
}

fn fx() -> Fx {
    let dir = tempfile::tempdir().unwrap();
    let db = Arc::new(OperatorDb::open_in_memory().unwrap());
    let ks = Arc::new(Keystore::new_in_memory(dir.path()));
    let staging_dir = dir.path().join("staging");
    std::fs::create_dir_all(&staging_dir).unwrap();
    let mock = Arc::new(
        MockRunner::new(Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        })
        .with_provision_record(record()),
    );
    *mock.bind_writes_pack.lock().unwrap() = true;
    *mock.report_open_echo.lock().unwrap() = true;
    let fake = Arc::new(Mutex::new(FakeInbox::default()));
    let f2 = fake.clone();
    *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| answer(&f2, args, stdin)));
    let cli: Arc<dyn CliRunner> = mock.clone();
    let custody: Arc<dyn DeviceCustody> = Arc::new(FileCustody::static_test(dir.path()).unwrap());
    let clock = Arc::new(AtomicI64::new(T0));
    let c2 = clock.clone();
    let ctx = WizardCtx {
        db,
        keystore: ks,
        journal_dir: dir.path().join("state").join("provision-journal"),
        staging_dir,
        cli,
        clock: Arc::new(move || c2.load(Ordering::SeqCst)),
        custody,
    };
    Fx { ctx, mock, fake, clock, _dir: dir }
}

/// A relay built and signed once.
fn built(f: &Fx) -> i64 {
    let id = store_cloud_token(&f.ctx, "hetzner", "hcloud-test-token-0001", None).unwrap();
    select_profile(&f.ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()]).unwrap();
    publisher_keygen(&f.ctx, id).unwrap();
    set_helper_ip(&f.ctx, id, "198.51.100.1", "manual").unwrap();
    provision_run(&f.ctx, id, "", &mut |_| {}).unwrap();
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {}).unwrap();
    id
}

fn code(e: WizardError) -> String {
    inbox::code_of(&e).unwrap_or_else(|| format!("not coded: {e}"))
}

/// The script copied (the drop key made), then the inbox connected.
fn connect(f: &Fx) {
    f.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
    let st = inbox::connect(&f.ctx, INBOX_URL).unwrap();
    assert!(st.connected && st.script_made);
}

fn put_key(f: &Fx, alias: &str, byte: u8) -> String {
    f.ctx.custody.put(alias, &[byte; 32]).unwrap();
    hex::encode([byte; 32])
}

fn bundle(id: &str, trigger: &str) -> String {
    serde_json::json!({"kind":"daal-fieldtest-v1","v":1,"report_id":id,"seq":1,"trigger":trigger,
        "made_at":"2027-01-02T03:04:05Z","short":false,"until":"2027-02-10","tester":{"slot_ref":"0a1b2c3d"}})
    .to_string()
}

/// A "sealed" report split into `n` parts, as a phone uploads it.
fn upload(f: &Fx, slot: &str, rid: &str, json: &str, n: u32, order: &[u32]) {
    let mut sealed = MAGIC.to_vec();
    sealed.extend_from_slice(json.as_bytes());
    let size = sealed.len().div_ceil(n as usize);
    let chunks: Vec<Vec<u8>> = sealed.chunks(size).map(<[u8]>::to_vec).collect();
    assert_eq!(chunks.len() as u32, n);
    let mut fake = f.fake.lock().unwrap();
    for &i in order {
        let id = format!("file{rid}{i}x{}", fake.parts.len());
        fake.parts.push(StoredPart {
            id,
            slot: slot.into(),
            rid: rid.into(),
            i,
            n,
            data: chunks[(i - 1) as usize].clone(),
        });
    }
}

fn ids_of(f: &Fx, rid: &str) -> Vec<String> {
    f.fake.lock().unwrap().parts.iter().filter(|p| p.rid == rid).map(|p| p.id.clone()).collect()
}

const SLOT_A: &str = "SlotAAAAAA1";
const RID_A: &str = "RidAAAAAAAAAAAA1";
const RID_B: &str = "RidBBBBBBBBBBBB2";
const RID_C: &str = "RidCCCCCCCCCCCC3";

// ---------------------------------------------------------------------
// Fetch: join, open, ack
// ---------------------------------------------------------------------

#[test]
fn parts_join_in_any_order_and_are_acked_only_after_the_report_opened() {
    let f = fx();
    connect(&f);
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    // A: three parts, uploaded last first, with a duplicate of part 2.
    upload(&f, SLOT_A, RID_A, &bundle("00112233aabbccdd", "pass_failed"), 3, &[3, 1, 2, 2]);
    // B: part 2 of 2 never came.
    upload(&f, SLOT_A, RID_B, &bundle("1111111111111111", "daily"), 2, &[1]);
    let a_ids = ids_of(&f, RID_A);
    let b_ids = ids_of(&f, RID_B);

    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting, r.lost), (1, 1, 0), "{r:?}");
    let opened: serde_json::Value = serde_json::from_str(&inbox::get(&f.ctx, "00112233aabbccdd").unwrap()).unwrap();
    assert_eq!(opened["trigger"], "pass_failed");
    let acked = f.fake.lock().unwrap().acked.clone();
    assert_eq!(acked.len(), a_ids.len(), "every copy of A's parts, the duplicate too");
    assert!(a_ids.iter().all(|i| acked.contains(i)));
    assert!(b_ids.iter().all(|i| !acked.contains(i)), "an incomplete report is never acked");

    let list = inbox::list(&f.ctx).unwrap();
    assert_eq!(list.len(), 1);
    assert_eq!(list[0].id, "00112233aabbccdd");
    assert_eq!(list[0].source, "inbox");
    let st = inbox::status(&f.ctx).unwrap();
    assert_eq!((st.reports, st.waiting, st.lost), (1, 1, 0));

    // The rest of B comes: it opens and goes.
    let mut sealed = MAGIC.to_vec();
    sealed.extend_from_slice(bundle("1111111111111111", "daily").as_bytes());
    let size = sealed.len().div_ceil(2);
    f.fake.lock().unwrap().parts.push(StoredPart {
        id: "fileB2late".into(),
        slot: SLOT_A.into(),
        rid: RID_B.into(),
        i: 2,
        n: 2,
        data: sealed[size..].to_vec(),
    });
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting), (1, 0), "{r:?}");
    assert!(f.fake.lock().unwrap().parts.is_empty());
}

/// Repair 1, T2: a part the phone sends again after its report was
/// opened here (its POST stored, the answer lost) is deleted at once —
/// never a one-part report waiting 7 days and then counted lost.
#[test]
fn a_part_sent_again_after_its_report_opened_is_acked_and_never_lost() {
    let f = fx();
    connect(&f);
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    upload(&f, SLOT_A, RID_A, &bundle("44444444aaaabbbb", "pass_failed"), 2, &[1, 2]);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting, r.lost), (1, 0, 0), "{r:?}");
    // The phone sends part 2 again.
    upload(&f, SLOT_A, RID_A, &bundle("44444444aaaabbbb", "pass_failed"), 2, &[2]);
    let again = ids_of(&f, RID_A);
    assert_eq!(again.len(), 1);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting, r.lost), (0, 0, 0), "{r:?}");
    assert!(f.fake.lock().unwrap().acked.contains(&again[0]));
    f.clock.store(T0 + 8 * 86_400, Ordering::SeqCst);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.waiting, r.lost), (0, 0));
    assert_eq!(inbox::status(&f.ctx).unwrap().lost, 0);
}

/// Repair 1, T1: the inbox's refusal word reaches the Publisher's error
/// (the verb's `{"error": word}` line leads, the prose follows).
#[test]
fn the_inbox_refusal_word_reaches_the_error() {
    let e = BridgeError::SubprocessFailed {
        rc: 1,
        stderr: "{\"error\":\"busy\"}\nreports-pull: reportdrop: refused (busy)\n".into(),
    };
    assert!(inbox::map_drop_err("reports-pull", &e).to_string().contains("reports-pull: busy"));
    let e = BridgeError::SubprocessFailed { rc: 1, stderr: "report-drop-slot: oops\n{\"error\":\"quota\"}\n".into() };
    assert!(inbox::map_drop_err("report-drop-slot", &e).to_string().contains("report-drop-slot: quota"));
    let e = BridgeError::SubprocessFailed { rc: 1, stderr: "prose only\n".into() };
    assert!(inbox::map_drop_err("reports-pull", &e).to_string().contains("exit 1"));
}

#[test]
fn a_report_that_does_not_open_is_kept_and_an_incomplete_one_is_lost_after_7_days() {
    let f = fx();
    connect(&f);
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    *f.mock.report_open_ok_key.lock().unwrap() = Some(hex::encode([9u8; 32]));
    upload(&f, SLOT_A, RID_C, &bundle("2222222222222222", "person"), 1, &[1]);
    upload(&f, SLOT_A, RID_B, &bundle("3333333333333333", "daily"), 2, &[2]);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting, r.lost), (0, 2, 0), "{r:?}");
    assert!(f.fake.lock().unwrap().acked.is_empty(), "nothing acked without an open");
    // The waiting parts are not fetched again (Repair 1, T4).
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!(r.waiting, 2);
    assert_eq!(f.fake.lock().unwrap().skipped.len(), 2, "the held parts are skipped");

    // Six days on: still kept.
    f.clock.store(T0 + 6 * 86_400, Ordering::SeqCst);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.waiting, r.lost), (2, 0));
    assert!(f.fake.lock().unwrap().acked.is_empty());

    // Past seven days from the first part: given up, deleted, counted.
    f.clock.store(T0 + 7 * 86_400 + 60, Ordering::SeqCst);
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting, r.lost), (0, 0, 2), "{r:?}");
    assert_eq!(f.fake.lock().unwrap().acked.len(), 2);
    assert_eq!(inbox::status(&f.ctx).unwrap().lost, 2);
    assert!(inbox::list(&f.ctx).unwrap().is_empty());
}

#[test]
fn an_ack_that_fails_is_sent_again_and_the_report_is_not_kept_twice() {
    let f = fx();
    connect(&f);
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    upload(&f, SLOT_A, RID_A, &bundle("4444444444444444", "restart"), 2, &[1, 2]);
    f.fake.lock().unwrap().ack_rc = 3;
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!(r.new_reports, 1);
    assert_eq!(f.fake.lock().unwrap().parts.len(), 2, "the ack did not go");
    f.fake.lock().unwrap().ack_rc = 0;
    let r = inbox::fetch(&f.ctx).unwrap();
    assert_eq!((r.new_reports, r.waiting), (0, 0), "{r:?}");
    assert!(f.fake.lock().unwrap().parts.is_empty());
    assert_eq!(inbox::list(&f.ctx).unwrap().len(), 1);
}

#[test]
fn every_report_key_is_tried_the_field_test_key_included() {
    let f = fx();
    let id = built(&f);
    connect(&f);
    let live = put_key(&f, &report_key::key_alias(id), 1);
    let retired = put_key(&f, &report_key::retired_alias(id), 2);
    let ft_retired = put_key(&f, FIELDTEST_RETIRED_ALIAS, 4);
    let ft = put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    *f.mock.report_open_ok_key.lock().unwrap() = Some(ft_retired.clone());
    upload(&f, SLOT_A, RID_A, &bundle("5555555555555555", "network_test"), 1, &[1]);
    assert_eq!(inbox::fetch(&f.ctx).unwrap().new_reports, 1);
    let tried = f.mock.report_open_keys.lock().unwrap().clone();
    for k in [&live, &retired, &ft, &ft_retired] {
        assert!(tried.contains(k), "key not tried");
    }
    // A network-test report file opens with the field-test key too.
    *f.mock.report_open_echo.lock().unwrap() = false;
    *f.mock.report_open_result.lock().unwrap() = Some(r#"{"schema":2}"#.into());
    *f.mock.report_open_ok_key.lock().unwrap() = Some(ft.clone());
    let p = f.ctx.staging_dir.join("net.dat");
    std::fs::write(&p, b"DSBR\x00\x01xx").unwrap();
    assert!(report_key::open_report(&f.ctx, &p).is_ok());
}

#[test]
fn a_pasted_report_opens_with_the_field_test_key_and_joins_the_list() {
    let f = fx();
    let ft = put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    let e = report_key::open_report_text(&f.ctx, "QWERTY not armor").unwrap_err();
    assert_eq!(code(e), report_key::E_REPORT_NOT_A_REPORT);
    f.fake.lock().unwrap().paste = Some((bundle("6666666666666666", "person"), ft));
    let json = report_key::open_report_text(&f.ctx, "ABCDEFGH armored text").unwrap();
    assert!(json.contains("6666666666666666"));
    let list = inbox::list(&f.ctx).unwrap();
    assert_eq!(list.len(), 1);
    assert_eq!(list[0].source, "paste");
    // Not ours.
    f.fake.lock().unwrap().paste = Some((bundle("7777777777777777", "person"), "other".into()));
    assert_eq!(code(report_key::open_report_text(&f.ctx, "ABCDEFGH").unwrap_err()), report_key::E_REPORT_NOT_OURS);
    inbox::delete(&f.ctx, "6666666666666666").unwrap();
    assert!(inbox::list(&f.ctx).unwrap().is_empty());
    assert_eq!(code(inbox::get(&f.ctx, "6666666666666666").unwrap_err()), inbox::E_INBOX_NO_REPORT);
    assert_eq!(code(inbox::get(&f.ctx, "../etc/passwd").unwrap_err()), inbox::E_INBOX_NO_REPORT);
}

// ---------------------------------------------------------------------
// Connect: the refusals
// ---------------------------------------------------------------------

#[test]
fn an_inbox_that_is_an_update_channel_script_is_refused() {
    let id_of = |u: &str| crate::addon_google::deployment_id_of(u).unwrap();
    // The Google account's script.
    let f = fx();
    f.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
    f.ctx.custody.put(crate::addon_google::ACCOUNT_URL_ALIAS, UPDATE_URL.as_bytes()).unwrap();
    let e = inbox::connect(&f.ctx, &format!("{UPDATE_URL}?x=1")).unwrap_err();
    assert_eq!(code(e), inbox::E_INBOX_IS_UPDATE_CHANNEL);
    assert!(f.fake.lock().unwrap().calls.is_empty(), "refused before anything was sent");

    // A relay's appsscript refresh address (another account's script).
    let g = fx();
    let op = built(&g);
    g.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
    crate::freshness::set_appsscript_endpoint(&g.ctx, op, &format!("{INBOX_URL}?s=abcdefghijk&k=zz")).unwrap();
    assert_eq!(code(inbox::connect(&g.ctx, INBOX_URL).unwrap_err()), inbox::E_INBOX_IS_UPDATE_CHANNEL);

    // A Google add-on row's deployment id.
    let h = fx();
    let op = built(&h);
    h.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
    crate::addons::insert(
        &h.ctx,
        &crate::addons::NewAddon {
            operator_id: op,
            kind: Some(crate::addons::AddonKind::Google),
            detail: Some(serde_json::json!({"deployment_id": id_of(INBOX_URL)})),
            ..Default::default()
        },
    )
    .unwrap();
    assert_eq!(code(inbox::connect(&h.ctx, INBOX_URL).unwrap_err()), inbox::E_INBOX_IS_UPDATE_CHANNEL);
    assert!(inbox::kept_url(&h.ctx).unwrap().is_none());
}

#[test]
fn the_update_channel_refuses_the_inbox_script() {
    let f = fx();
    connect(&f);
    f.ctx.custody.put(crate::addon_google::ACCOUNT_KEY_ALIAS, &[5u8; 32]).unwrap();
    let e = crate::addon_google::account_attach(
        &f.ctx,
        crate::addon_google::GoogleAccountAttachInput { url: INBOX_URL.into() },
        &mut |_| {},
    )
    .unwrap_err();
    assert_eq!(code(e), crate::addon_google::E_GOOGLE_IS_INBOX);
    assert!(crate::report_key::read(&f.ctx, crate::addon_google::ACCOUNT_URL_ALIAS).unwrap().is_none());
}

#[test]
fn an_address_that_is_not_the_inbox_is_refused_and_not_kept() {
    for (ping, selftest, want) in [
        (4, 0, inbox::E_INBOX_NOT_DROP),
        (3, 0, inbox::E_INBOX_UNREACHABLE),
        (0, 5, inbox::E_INBOX_DRIVE),
    ] {
        let f = fx();
        f.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
        {
            let mut fk = f.fake.lock().unwrap();
            fk.ping_rc = ping;
            fk.selftest_rc = selftest;
        }
        let e = inbox::connect(&f.ctx, INBOX_URL).unwrap_err();
        let text = e.to_string();
        assert_eq!(code(e), want);
        assert!(!text.contains(&hex::encode(DROP_KEY)));
        assert!(inbox::kept_url(&f.ctx).unwrap().is_none());
        assert!(!inbox::status(&f.ctx).unwrap().connected);
    }
    // No script copied yet: nothing to check against.
    let f = fx();
    assert!(inbox::connect(&f.ctx, INBOX_URL).is_err());
    assert_eq!(code(inbox::connect(&fx_with_key().ctx, "https://example.com/x").unwrap_err()), inbox::E_INBOX_BAD_ADDRESS);
}

fn fx_with_key() -> Fx {
    let f = fx();
    f.ctx.custody.put(DROP_KEY_ALIAS, &DROP_KEY).unwrap();
    f
}

#[test]
fn the_script_makes_the_drop_key_once_and_no_answer_carries_it() {
    let f = fx();
    assert!(!inbox::status(&f.ctx).unwrap().script_made);
    let s = inbox::script(&f.ctx).unwrap();
    assert!(!s.script.is_empty());
    let k1 = inbox::drop_key(&f.ctx).unwrap().unwrap().to_vec();
    inbox::script(&f.ctx).unwrap();
    assert_eq!(inbox::drop_key(&f.ctx).unwrap().unwrap().to_vec(), k1, "the same key, so a pasted script stays good");
    assert!(!format!("{s:?}").contains("Drop.gs"), "Debug leaves the script out");
    let st = serde_json::to_string(&inbox::status(&f.ctx).unwrap()).unwrap();
    assert!(!st.contains(&hex::encode(&k1)));
}

// ---------------------------------------------------------------------
// The tester switch
// ---------------------------------------------------------------------

fn gate_of_last_bind(f: &Fx) -> Option<serde_json::Value> {
    f.mock
        .bind_calls
        .lock()
        .unwrap()
        .last()
        .expect("a signature")
        .field_test_gate
        .as_deref()
        .map(|g| serde_json::from_str(g).unwrap())
}

/// A relay with one person, and the inbox connected.
fn with_person(f: &Fx) -> (i64, crate::recipient_book::RecipientSummary) {
    let id = built(f);
    let p = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Maman").unwrap();
    connect(f);
    (id, p)
}

#[test]
fn turning_a_tester_on_signs_the_gate_and_the_next_file_carries_the_member() {
    let f = fx();
    let (id, p) = with_person(&f);
    assert!(gate_of_last_bind(&f).is_none(), "no tester, no gate");
    let set = testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    assert!(set.on && set.needs_new_file);
    assert_eq!(set.until, "2027-03-16", "today + 60 days");
    let entry = testers::active_on_relay(&f.ctx, id).unwrap().pop().unwrap();
    assert_ne!(entry.slot, RESERVED_SLOT);

    let gate = gate_of_last_bind(&f).expect("the gate");
    let slots: Vec<String> = serde_json::from_value(gate["slots"].clone()).unwrap();
    assert_eq!(slots.len(), 16);
    let mut sorted = slots.clone();
    sorted.sort();
    sorted.dedup();
    assert_eq!(sorted, slots, "16 distinct, sorted");
    assert!(slots.contains(&testers::slot_ref(&entry.slot)));
    assert!(!slots.contains(&testers::slot_ref(RESERVED_SLOT)));
    assert_eq!(gate["until"], "2027-03-16");
    assert_eq!(gate["drop_ref"], testers::drop_ref(INBOX_URL));
    assert_eq!(gate["report_to"].as_str(), report_key::fieldtest_report_to(&f.ctx).unwrap().as_deref());
    // The gate file holds no token, no key, no slot.
    let raw = gate.to_string();
    assert!(!raw.contains(&entry.slot));
    assert!(!raw.contains(testers::drop_token(&DROP_KEY, &entry.slot).as_str()));

    // The person needs a new file; the new file carries the member.
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(row.file_behind, "needs a new file");
    assert!(row.file_needs_test, "the new file is what turns test mode on");
    // The page's switch finds the relay from the row itself.
    assert_eq!(row.operator_id, id);
    recipient_repack_sbpx(&f.ctx, id, p.id).unwrap();
    let member: serde_json::Value = serde_json::from_str(
        f.mock.pack_sbpx_field_test.lock().unwrap().last().unwrap().as_deref().expect("a member"),
    )
    .unwrap();
    assert_eq!(member["slot"], entry.slot.as_str());
    assert_eq!(member["drop"], INBOX_URL);
    assert_eq!(member["until"], "2027-03-16");
    assert_eq!(member["tok"], testers::drop_token(&DROP_KEY, &entry.slot).as_str());
    assert_eq!(member["report_to"], gate["report_to"]);
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(!row.file_behind, "the new file carries the slot");
    assert!(!row.file_needs_test);
    // Updates through Google goes on after the file was made: the pack
    // names an update address the test phone's file does not, so it gets
    // no recovery window until a new file (FT walk 2026-12-14, finding a).
    f.ctx
        .db
        .set_freshness_mirrors_in_pack(id, r#"["appsscript=https://script.google.com/macros/s/x/exec"]"#)
        .unwrap();
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(row.file_behind, "a test phone's file without the update place");
    assert!(!row.file_needs_test, "the file carries the slot");
    recipient_repack_sbpx(&f.ctx, id, p.id).unwrap();
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(!row.file_behind, "the new file names the update place");

    let list = testers::list(&f.ctx).unwrap();
    assert_eq!(list.len(), 1);
    assert!(list[0].on && !list[0].ended);
    assert_eq!(list[0].name, "Maman");
    assert_eq!(list[0].slot_ref, &testers::slot_ref(&entry.slot)[..8]);
    // Nothing the switch answers carries the slot or the token.
    let answers = format!("{}{}", serde_json::to_string(&set).unwrap(), serde_json::to_string(&list).unwrap());
    assert!(!answers.contains(&entry.slot));

    // A report under the slot is shown with the person's name.
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    *f.mock.report_open_ok_key.lock().unwrap() = None;
    upload(&f, &entry.slot, RID_A, &bundle("8888888888888888", "daily"), 1, &[1]);
    inbox::fetch(&f.ctx).unwrap();
    assert_eq!(inbox::list(&f.ctx).unwrap()[0].tester, "Maman");
}

#[test]
fn an_unrelated_re_sign_still_carries_the_gate_and_off_drops_it_and_revokes() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let slot = testers::active_slot(&f.ctx, id, &p.fingerprint_hex).unwrap();

    // The hello switch (or any other re-sign) keeps the gate.
    let binds = f.mock.bind_calls.lock().unwrap().len();
    crate::hello_name::set_hello_name(&f.ctx, id, false).unwrap();
    assert!(f.mock.bind_calls.lock().unwrap().len() > binds);
    let gate = gate_of_last_bind(&f).expect("the gate on an unrelated re-sign");
    assert!(gate["slots"].as_array().unwrap().iter().any(|s| s == &testers::slot_ref(&slot)));
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {}).unwrap();
    assert!(gate_of_last_bind(&f).is_some());

    // Off: signed without the slot, and the inbox told.
    let off = testers::set(&f.ctx, id, &p.fingerprint_hex, false).unwrap();
    assert!(!off.on && off.revoke_sent);
    assert!(gate_of_last_bind(&f).is_none(), "the only tester is off: no gate");
    assert_eq!(f.fake.lock().unwrap().revoked, vec![slot.clone()]);
    assert!(testers::active_slot(&f.ctx, id, &p.fingerprint_hex).is_none());
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(!row.file_behind, "off: their file never carried the slot, so no new file");

    // On again: a NEW slot, never the revoked one.
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let again = testers::active_slot(&f.ctx, id, &p.fingerprint_hex).unwrap();
    assert_ne!(again, slot);
    let gate = gate_of_last_bind(&f).unwrap();
    let slots = gate["slots"].as_array().unwrap();
    assert!(slots.iter().any(|s| s == &testers::slot_ref(&again)));
    assert!(!slots.iter().any(|s| s == &testers::slot_ref(&slot)));
    // The old slot still names the person in the viewer.
    assert_eq!(testers::name_of_slot(&f.ctx, &slot), "Maman");
}

/// Finding j (field-test walk, 2026-12-13): the person's file made while
/// they were a test phone carries the member and a pack whose gate lists
/// their slot. After the off it must not stay "ready": handing it out
/// again keeps test mode on (and brings it back after a refresh) until
/// the inbox's `revoked` reaches the phone. Only a new file, made from
/// the pack signed without the slot, ends it at import.
#[test]
fn off_marks_a_file_that_carries_the_slot_as_needing_a_new_file() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    recipient_repack_sbpx(&f.ctx, id, p.id).unwrap();
    assert!(f.mock.pack_sbpx_field_test.lock().unwrap().last().unwrap().is_some(), "the file carries the member");
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(!row.file_behind, "the tester's file is ready while on");

    let off = testers::set(&f.ctx, id, &p.fingerprint_hex, false).unwrap();
    assert!(!off.on && off.needs_new_file, "the file on this phone still carries the slot");
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(row.file_behind, "the pre-off file must not be offered as ready");

    // A new file: from the pack signed without the slot, no member.
    recipient_repack_sbpx(&f.ctx, id, p.id).unwrap();
    assert!(f.mock.pack_sbpx_field_test.lock().unwrap().last().unwrap().is_none(), "no member after the off");
    assert!(gate_of_last_bind(&f).is_none(), "no gate after the off");
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == p.id).unwrap();
    assert!(!row.file_behind, "the new file is ready");

    // A file of a test that ended by its date cannot turn test mode on
    // (rule 6): no new file is asked for.
    let q = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[2u8; 32]), "Baba").unwrap();
    testers::set(&f.ctx, id, &q.fingerprint_hex, true).unwrap();
    recipient_repack_sbpx(&f.ctx, id, q.id).unwrap();
    f.clock.store(T0 + 61 * 86_400, Ordering::SeqCst);
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == q.id).unwrap();
    assert!(!row.file_behind, "an ended test's file is not behind");
}

/// FT walk finding e (2026-12-14/15): a person removed and the same
/// phone added again (same address, a new row) made the earlier person's
/// reports show under the new name. A report stays with the person its
/// slot was made for; the new person gets a slot of their own.
#[test]
fn reports_stay_with_the_person_the_slot_was_made_for_when_the_address_is_added_again() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let old_slot = testers::active_slot(&f.ctx, id, &p.fingerprint_hex).unwrap();
    put_key(&f, FIELDTEST_KEY_ALIAS, 3);
    *f.mock.report_open_ok_key.lock().unwrap() = None;
    upload(&f, &old_slot, RID_A, &bundle("8888888888888888", "daily"), 1, &[1]);
    inbox::fetch(&f.ctx).unwrap();

    // Removed while still a test phone; the same phone added again.
    f.clock.store(T0 + 3_600, Ordering::SeqCst);
    f.ctx.db.mark_recipient_revoked(p.id, T0 + 3_600).unwrap();
    let b = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Baba").unwrap();
    assert_ne!(b.id, p.id);
    assert_eq!(b.fingerprint_hex, p.fingerprint_hex, "the same address");
    assert_eq!(inbox::list(&f.ctx).unwrap()[0].tester, "Maman");
    assert_eq!(testers::name_of_slot(&f.ctx, &old_slot), "Maman");
    // Not a test phone yet: Maman's slot is not Baba's, in his file, on
    // his row or in the gate.
    assert!(testers::active_slot(&f.ctx, id, &b.fingerprint_hex).is_none());
    assert!(crate::recipient_book::file_field_test_slot(&f.ctx, id, &b.name).is_none(), "Baba's file has no slot");
    assert!(f.mock.pack_sbpx_field_test.lock().unwrap().last().unwrap().is_none(), "no member in Baba's file");
    assert!(testers::list(&f.ctx).unwrap().is_empty(), "the People row shows no test phone");
    assert!(testers::active_on_relay(&f.ctx, id).unwrap().is_empty(), "no gate for a removed person");
    let row = recipient_list(&f.ctx, id).unwrap().into_iter().find(|r| r.id == b.id).unwrap();
    assert!(!row.file_needs_test);

    // Switched on, the new person gets a new slot, never the earlier one's.
    testers::set(&f.ctx, id, &b.fingerprint_hex, true).unwrap();
    let new_slot = testers::active_slot(&f.ctx, id, &b.fingerprint_hex).unwrap();
    assert_ne!(new_slot, old_slot);
    upload(&f, &new_slot, RID_B, &bundle("9999999999999999", "person"), 1, &[1]);
    inbox::fetch(&f.ctx).unwrap();
    let list = inbox::list(&f.ctx).unwrap();
    let who = |rid: &str| list.iter().find(|i| i.id == rid).unwrap().tester.clone();
    assert_eq!(who("8888888888888888"), "Maman");
    assert_eq!(who("9999999999999999"), "Baba");
    let shown = testers::list(&f.ctx).unwrap();
    assert_eq!(shown.len(), 1);
    assert!(shown[0].on && shown[0].name == "Baba");
}

/// Review of finding e: "Remove from list" deletes the row, and SQLite
/// gives its id to the next person added. Slots made for the deleted
/// row, with a row id or (older entries) only a day, name nobody then,
/// never the next person with the same address.
#[test]
fn a_deleted_persons_slots_name_nobody_when_the_address_is_added_again() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let slot = testers::active_slot(&f.ctx, id, &p.fingerprint_hex).unwrap();
    // An older entry too (no row id), made the same day.
    let mut list = testers::load(&f.ctx).unwrap();
    let mut old = list[0].clone();
    old.slot = "OldSlotAAA1".into();
    old.rid = 0;
    old.made = 0;
    old.on = false;
    list.insert(0, old);
    f.ctx.custody.put(testers::TESTERS_ALIAS, serde_json::to_vec(&list).unwrap().as_slice()).unwrap();
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA1"), "Maman");

    f.clock.store(T0 + 3 * 86_400, Ordering::SeqCst);
    f.ctx.db.mark_recipient_revoked(p.id, T0 + 3 * 86_400).unwrap();
    crate::recipient_book::recipient_delete(&f.ctx, id, p.id).unwrap();
    f.clock.store(T0 + 10 * 86_400, Ordering::SeqCst);
    let b = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Baba").unwrap();
    assert_eq!(b.id, p.id, "SQLite gave the deleted row's id again");
    assert_eq!(testers::name_of_slot(&f.ctx, &slot), "");
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA1"), "");
    assert!(testers::active_slot(&f.ctx, id, &b.fingerprint_hex).is_none());
    assert!(crate::recipient_book::file_field_test_slot(&f.ctx, id, &b.name).is_none());
    assert!(testers::list(&f.ctx).unwrap().is_empty());

    testers::set(&f.ctx, id, &b.fingerprint_hex, true).unwrap();
    let new_slot = testers::active_slot(&f.ctx, id, &b.fingerprint_hex).unwrap();
    assert_ne!(new_slot, slot, "a slot of his own");
    assert_eq!(testers::name_of_slot(&f.ctx, &new_slot), "Baba");
    assert_eq!(testers::name_of_slot(&f.ctx, &slot), "");
}

/// Finding e for entries made before the row id was kept: only the day
/// the slot was made is known. The row live that day gets the report;
/// when that is not sure, no name rather than a wrong one.
#[test]
fn an_older_entry_names_the_person_live_on_the_day_its_slot_was_made_or_nobody() {
    let f = fx();
    let (id, p) = with_person(&f);
    let day = |unix: i64| testers::day_of(unix);
    let until = |made: time::Date| testers::ymd(made + time::Duration::days(testers::TESTER_DAYS));
    let entry = |slot: &str, made: time::Date| {
        serde_json::json!({"op": id, "recipient": p.fingerprint_hex, "slot": slot, "until": until(made), "on": false})
    };
    let removed = T0 + 2 * 86_400;
    let put = |list: serde_json::Value| f.ctx.custody.put(testers::TESTERS_ALIAS, list.to_string().as_bytes()).unwrap();
    put(serde_json::json!([
        entry("OldSlotAAA1", day(T0)),
        entry("OldSlotAAA2", day(removed)),
        entry("OldSlotAAA3", day(T0) - time::Duration::days(5)),
    ]));
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA1"), "Maman", "one person with that address");

    f.clock.store(removed, Ordering::SeqCst);
    f.ctx.db.mark_recipient_revoked(p.id, removed).unwrap();
    recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Baba").unwrap();
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA1"), "Maman", "made before Baba was added");
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA2"), "", "the day of the removal and the re-add: not sure");
    assert_eq!(testers::name_of_slot(&f.ctx, "OldSlotAAA3"), "", "made before this relay existed");
    let ref8 = &testers::slot_ref("OldSlotAAA1")[..8];
    assert_eq!(testers::name_of_slot_ref8(&f.ctx, ref8), "Maman");
}

/// Repair 1, SEC-1: the decoys are the same on every signature, so two
/// public packs compared do not show which refs are real; a second
/// tester swaps exactly one decoy.
#[test]
fn the_gate_is_the_same_on_every_signature_and_a_tester_swaps_one_decoy() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let a = testers::gate_json(&f.ctx, id).unwrap().unwrap();
    let b = testers::gate_json(&f.ctx, id).unwrap().unwrap();
    assert_eq!(a["slots"], b["slots"], "an unchanged tester set gives the same slots");
    crate::hello_name::set_hello_name(&f.ctx, id, false).unwrap();
    assert_eq!(gate_of_last_bind(&f).unwrap()["slots"], a["slots"], "a re-sign keeps the slots");

    let q = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[2u8; 32]), "Baba").unwrap();
    testers::set(&f.ctx, id, &q.fingerprint_hex, true).unwrap();
    let c = testers::gate_json(&f.ctx, id).unwrap().unwrap();
    let before: std::collections::BTreeSet<String> = serde_json::from_value(a["slots"].clone()).unwrap();
    let after: std::collections::BTreeSet<String> = serde_json::from_value(c["slots"].clone()).unwrap();
    assert_eq!(after.len(), 16);
    assert_eq!(before.difference(&after).count(), 1, "one decoy left");
    let added: Vec<&String> = after.difference(&before).collect();
    let second = testers::active_slot(&f.ctx, id, &q.fingerprint_hex).unwrap();
    assert_eq!(added, vec![&testers::slot_ref(&second)], "the one added is the new tester's");
}

#[test]
fn a_revoke_that_cannot_be_sent_says_so_and_off_again_retries() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    let slot = testers::active_slot(&f.ctx, id, &p.fingerprint_hex).unwrap();
    f.ctx.custody.forget(DROP_URL_ALIAS).unwrap();
    let off = testers::set(&f.ctx, id, &p.fingerprint_hex, false).unwrap();
    assert!(!off.revoke_sent);
    // Kept with the list (RR-3): a restart still shows "not fully off".
    let t = testers::list(&f.ctx).unwrap().pop().unwrap();
    assert!(!t.on && t.off_pending);
    f.ctx.custody.put(DROP_URL_ALIAS, INBOX_URL.as_bytes()).unwrap();
    let off = testers::set(&f.ctx, id, &p.fingerprint_hex, false).unwrap();
    assert!(off.revoke_sent);
    assert_eq!(f.fake.lock().unwrap().revoked, vec![slot]);
    let t = testers::list(&f.ctx).unwrap().pop().unwrap();
    assert!(!t.on && !t.off_pending, "a finished off clears it");
}

#[test]
fn an_expired_tester_ends_by_itself_and_leaves_the_gate() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    f.clock.store(T0 + 61 * 86_400, Ordering::SeqCst);
    let t = testers::list(&f.ctx).unwrap().pop().unwrap();
    assert!(!t.on && t.ended);
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {}).unwrap();
    assert!(gate_of_last_bind(&f).is_none());
}

#[test]
fn the_test_relay_and_test_phones_never_share_a_relay() {
    let f = fx();
    let (id, p) = with_person(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    for confirm in [false, true] {
        let e = report_key::set_test_relay(&f.ctx, id, true, confirm).unwrap_err();
        assert_eq!(code(e), report_key::E_TEST_RELAY_HAS_TESTERS, "no override");
    }
    assert!(report_key::read(&f.ctx, &report_key::key_alias(id)).unwrap().is_none());

    // The other way: a Test relay refuses the switch.
    let g = fx();
    let (id, p) = with_person(&g);
    report_key::set_test_relay(&g.ctx, id, true, true).unwrap();
    let e = testers::set(&g.ctx, id, &p.fingerprint_hex, true).unwrap_err();
    assert_eq!(code(e), testers::E_TESTER_ON_TEST_RELAY);
    assert!(testers::list(&g.ctx).unwrap().is_empty());
}

#[test]
fn the_switch_needs_the_inbox_and_the_inbox_stays_while_testers_are_on() {
    let f = fx();
    let id = built(&f);
    let p = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Maman").unwrap();
    let e = testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap_err();
    assert_eq!(code(e), testers::E_INBOX_NOT_CONNECTED);
    connect(&f);
    testers::set(&f.ctx, id, &p.fingerprint_hex, true).unwrap();
    assert_eq!(code(inbox::disconnect(&f.ctx).unwrap_err()), inbox::E_INBOX_HAS_TESTERS);
    testers::set(&f.ctx, id, &p.fingerprint_hex, false).unwrap();
    inbox::disconnect(&f.ctx).unwrap();
    assert!(!inbox::status(&f.ctx).unwrap().connected);
    assert!(inbox::status(&f.ctx).unwrap().script_made, "the key stays with the pasted script");
}

#[test]
fn a_failed_signature_puts_the_list_back() {
    let f = fx();
    let (id, p) = with_person(&f);
    *f.mock.bind_error.lock().unwrap() = Some("bind-and-sign: boom\n".into());
    assert!(testers::set(&f.ctx, id, &p.fingerprint_hex, true).is_err());
    assert!(testers::list(&f.ctx).unwrap().is_empty());
}

// ---------------------------------------------------------------------
// The backup
// ---------------------------------------------------------------------

#[test]
fn the_backup_carries_the_field_test_aliases_only_when_present() {
    use crate::publisher_backup::{backup_make_file, backup_mark_made, backup_restore, state_digest, words_confirm, words_new, WordAnswer};
    let a = fx();
    built(&a);
    let plain = state_digest(&a.ctx).unwrap();
    for (alias, byte) in [
        (DROP_KEY_ALIAS, 1u8),
        (FIELDTEST_KEY_ALIAS, 3),
        (FIELDTEST_RETIRED_ALIAS, 4),
    ] {
        a.ctx.custody.put(alias, &[byte; 32]).unwrap();
    }
    a.ctx.custody.put(DROP_URL_ALIAS, INBOX_URL.as_bytes()).unwrap();
    a.ctx.custody.put(testers::TESTERS_ALIAS, b"[]").unwrap();
    assert_ne!(state_digest(&a.ctx).unwrap(), plain, "present: in the backup");
    for alias in testers::backup_aliases() {
        a.ctx.custody.forget(alias).unwrap();
    }
    assert_eq!(state_digest(&a.ctx).unwrap(), plain, "absent: the same backup as before");

    for (alias, byte) in [(DROP_KEY_ALIAS, 1u8), (FIELDTEST_KEY_ALIAS, 3)] {
        a.ctx.custody.put(alias, &[byte; 32]).unwrap();
    }
    a.ctx.custody.put(DROP_URL_ALIAS, INBOX_URL.as_bytes()).unwrap();
    let w = words_new(&a.ctx).unwrap().words;
    words_confirm(&a.ctx, &[0u32, 5, 11].map(|i| WordAnswer { index: i, word: w[i as usize].clone() })).unwrap();
    let m = backup_make_file(&a.ctx, None).unwrap();
    backup_mark_made(&a.ctx, &m).unwrap();

    let b = fx();
    crate::recipient_identity::get_or_create(&b.ctx).unwrap();
    let path = b._dir.path().join("picked.daalbackup");
    std::fs::copy(&m.path, &path).unwrap();
    backup_restore(&b.ctx, &path, &w.join(" "), None).unwrap();
    assert_eq!(b.ctx.custody.get(DROP_KEY_ALIAS).unwrap(), vec![1u8; 32]);
    assert_eq!(b.ctx.custody.get(FIELDTEST_KEY_ALIAS).unwrap(), vec![3u8; 32]);
    assert_eq!(b.ctx.custody.get(DROP_URL_ALIAS).unwrap(), INBOX_URL.as_bytes());
    assert!(b.ctx.custody.get(FIELDTEST_RETIRED_ALIAS).is_err(), "absent stays absent");
    assert!(b.ctx.custody.get(testers::TESTERS_ALIAS).is_err());
}
