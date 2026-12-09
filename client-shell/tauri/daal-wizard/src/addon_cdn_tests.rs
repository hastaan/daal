//! The Cloudflare add-on driven through its command functions against
//! `MockRunner`. The helper's `cdn-*` verbs are answered by a closure;
//! nothing reaches Cloudflare, Hetzner or a relay.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex};

use super::*;
use crate::addons::{get, list};
use crate::cli_bridge::{CliRunner, MockRunner, Pricing};
use crate::commands::{
    provision_run, publisher_keygen, select_profile, set_helper_ip, store_cloud_token, WizardCtx,
};
use crate::device_custody::{DeviceCustody, FileCustody};
use crate::keystore::Keystore;
use crate::operator_db::OperatorDb;

const FP: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const HZ_TOKEN: &str = "hcloud-cdn-test-token-0001";
const CF_TOKEN: &str = "cf-test-token-five-permissions-0001";
const HOST: &str = "k3j9.example.com";

fn base_record() -> Value {
    serde_json::json!({
        "provider":"hetzner","server_id":"123","region":"fsn1",
        "server_type":"cx22","public_ip":"203.0.113.7",
        "toolbox_profile":"iran-default",
        "enabled_families":["vless-reality"],
        "publisher_pub_key":"ABEiM0RVZneImaq7zN3u/wARIjNEVWZ3iJmqu8zd7v8=",
        "mgmt_port":42424,
        "mgmt_tls_fingerprint":FP,
        "candidates":[{"family":"vless-reality"}],
        "provisioned_at":"2026-11-19T10:00:00Z",
        "freshness_url":""
    })
}

fn front() -> Value {
    serde_json::json!({
        "hostname": HOST, "zone": "example.com", "zone_id": "zone-1",
        "public_path": "/p", "origin_path": "/p", "origin_port": 8443,
        "worker_route_id": "", "firewall_id": "fw-9",
        "origin_ca_fingerprint": "ab", "origin_cert_id": "cert-1",
        "origin_ca_cert_path": "/x/origin_ca.pem", "origin_ca_priv_path": "/x/origin_ca.key",
        "aop_ca_cert_path": "/x/aop_ca.pem", "aop_cert_id": "aop-1",
        "aop_client_cert_path": "", "aop_enabled": true,
        "dns_record_ids": ["dns-1"], "origin_rule_ref": "daal-k3j9",
        "ech": {"zone_setting":"on","published":true,"config_list_b64":"AAA="}
    })
}

/// How each verb answers. `None`: the default good answer.
#[derive(Default)]
struct Helper {
    /// (verb, argv, stdin non-empty)
    calls: Vec<(String, Vec<String>, bool)>,
    token_check: Option<std::result::Result<Value, (i32, String)>>,
    provision_fail: Option<(i32, String)>,
    door_fail: Option<(i32, String)>,
    /// The operator record each cdn-door call was given.
    door_records: Vec<Value>,
    /// Answers of cdn-test in order; the last one repeats.
    tests: Vec<Value>,
    remove_incomplete: bool,
    /// cdn-provision answers a front whose zone publishes no ECH config.
    front_no_ech: bool,
}

struct Fx {
    ctx: WizardCtx,
    mock: Arc<MockRunner>,
    helper: Arc<Mutex<Helper>>,
    _dir: tempfile::TempDir,
}

fn ok_test() -> Value {
    serde_json::json!({"ok":true,"edge":"","ech_offered":true,"ech_accepted":true,"elapsed_ms":120})
}

fn fx() -> Fx {
    let dir = tempfile::tempdir().unwrap();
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
        .with_provision_record(base_record().to_string()),
    );
    let helper = Arc::new(Mutex::new(Helper::default()));
    let h = helper.clone();
    *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args: &[String], stdin: &[u8]| {
        for a in args {
            assert!(!a.contains(CF_TOKEN) && !a.contains(HZ_TOKEN), "a token is never an argument");
        }
        let verb = args[0].clone();
        let mut h = h.lock().unwrap();
        h.calls.push((verb.clone(), args.to_vec(), !stdin.is_empty()));
        let fail = |f: &Option<(i32, String)>| -> std::result::Result<(), BridgeError> {
            match f {
                Some((rc, stderr)) => Err(BridgeError::SubprocessFailed { rc: *rc, stderr: stderr.clone() }),
                None => Ok(()),
            }
        };
        let has_record = |want: &str| {
            let at = args.iter().position(|a| a == "--record-file").expect("--record-file");
            let rec: Value = serde_json::from_str(&std::fs::read_to_string(&args[at + 1]).unwrap()).unwrap();
            assert_eq!(rec["hostname"], want);
        };
        let out = match verb.as_str() {
            "cdn-token-check" => match h.token_check.clone() {
                None => serde_json::json!({"verdict":"ok","token_id":"t1","zones":[{"id":"zone-1","name":"example.com","status":"active"}]}),
                Some(Ok(v)) => v,
                Some(Err((rc, stderr))) => return Err(BridgeError::SubprocessFailed { rc, stderr }),
            },
            "cdn-provision" => {
                fail(&h.provision_fail)?;
                assert!(args.windows(2).any(|w| w[0] == "--zone" && w[1] == "example.com"));
                assert!(args.windows(2).any(|w| w[0] == "--origin-ip" && w[1] == "203.0.113.7"));
                assert!(args.windows(2).any(|w| w[0] == "--firewall-id" && w[1] == "daal-relay-123"));
                let mut fr = front();
                if h.front_no_ech {
                    fr["ech"] = serde_json::json!({"zone_setting":"off","published":false});
                }
                fr
            }
            "cdn-door" => {
                has_record(HOST);
                let at = args.iter().position(|a| a == "--operator-record").expect("--operator-record");
                let op: Value = serde_json::from_str(&std::fs::read_to_string(&args[at + 1]).unwrap()).unwrap();
                assert_eq!(op["server_id"], "123", "the relay's own record reaches the management call");
                h.door_records.push(op.clone());
                assert!(args.windows(2).any(|w| w[0] == "--priv-key" && w[1] == "-"));
                assert!(!stdin.is_empty(), "the signing key travels on stdin");
                fail(&h.door_fail)?;
                serde_json::json!({"ok":true})
            }
            "cdn-test" => {
                has_record(HOST);
                let n = h.calls.iter().filter(|c| c.0 == "cdn-test").count();
                let v = if h.tests.is_empty() {
                    ok_test()
                } else {
                    h.tests[(n - 1).min(h.tests.len() - 1)].clone()
                };
                if v["ok"] != true {
                    // Exit 4 with the answer on stdout; the bridge puts
                    // it at the head of the failure text.
                    return Err(BridgeError::SubprocessFailed { rc: 4, stderr: v.to_string() });
                }
                v
            }
            "cdn-posture" => {
                has_record(HOST);
                serde_json::json!({"ssl_strict":true,"websockets":true,"origin_rule":true,"aop_enabled":true,
                    "name_hidden":true,"firewall_checked":true,"only_cloudflare":true,
                    "ech":{"zone_setting":"on","published":true}})
            }
            "cdn-remove" => {
                has_record(HOST);
                if h.remove_incomplete {
                    let v = serde_json::json!({"steps":[{"name":"dns_records","state":"done"},
                        {"name":"origin_certificate","state":"failed","detail":"cloudflare: 500"}],
                        "complete":false,"tell":[]});
                    return Err(BridgeError::SubprocessFailed { rc: 4, stderr: v.to_string() });
                }
                serde_json::json!({"steps":[{"name":"dns_records","state":"done"}],"complete":true,"tell":[]})
            }
            other => panic!("unexpected verb {other}"),
        };
        Ok(serde_json::to_vec(&out).unwrap())
    }));
    let cli: Arc<dyn CliRunner> = mock.clone();
    let clock = Arc::new(AtomicI64::new(1_800_000_000));
    let custody: Arc<dyn DeviceCustody> = Arc::new(FileCustody::static_test(dir.path()).unwrap());
    let ctx = WizardCtx {
        db: Arc::new(OperatorDb::open_in_memory().unwrap()),
        keystore: Arc::new(Keystore::new_in_memory(dir.path())),
        journal_dir: dir.path().join("state").join("provision-journal"),
        staging_dir,
        cli,
        clock: Arc::new(move || clock.fetch_add(1, Ordering::SeqCst)),
        custody,
    };
    Fx { ctx, mock, helper, _dir: dir }
}

fn provisioned(f: &Fx) -> i64 {
    let id = store_cloud_token(&f.ctx, "hetzner", HZ_TOKEN, None).unwrap();
    select_profile(&f.ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()]).unwrap();
    publisher_keygen(&f.ctx, id).unwrap();
    set_helper_ip(&f.ctx, id, "198.51.100.1", "manual").unwrap();
    provision_run(&f.ctx, id, "", &mut |_| {}).unwrap();
    id
}

fn noop() -> impl FnMut(AddonProgress) {
    |_| {}
}

fn verbs(f: &Fx) -> Vec<String> {
    f.helper.lock().unwrap().calls.iter().map(|c| c.0.clone()).collect()
}

fn args_of(f: &Fx, verb: &str) -> Vec<Vec<String>> {
    f.helper
        .lock()
        .unwrap()
        .calls
        .iter()
        .filter(|c| c.0 == verb)
        .map(|c| c.1.clone())
        .collect()
}

fn rec_of(f: &Fx, op: i64) -> Value {
    serde_json::from_str(&f.ctx.db.get(op).unwrap().operator_record_json).unwrap()
}

fn binds(f: &Fx) -> usize {
    f.mock.bind_calls.lock().unwrap().len()
}

fn last_signed_record(f: &Fx) -> Value {
    let calls = f.mock.bind_calls.lock().unwrap();
    serde_json::from_str(&calls.last().unwrap().record_json).unwrap()
}

fn token_of(f: &Fx, op: i64) -> Option<String> {
    f.ctx
        .custody
        .get(&cloudflare_alias(op))
        .ok()
        .map(|b| String::from_utf8(b).unwrap())
}

fn with_token(f: &Fx) -> i64 {
    let op = provisioned(f);
    let c = set_token(
        &f.ctx,
        CdnTokenInput { operator_id: op, token: format!("  {CF_TOKEN}\n"), zone: String::new() },
        &mut noop(),
    )
    .unwrap();
    assert!(c.stored);
    f.helper.lock().unwrap().calls.clear();
    op
}

fn built(f: &Fx, op: i64) -> AddonRow {
    build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap()
}

fn code_of(e: &WizardError) -> String {
    e.to_string().split(':').next().unwrap_or("").to_string()
}

#[test]
fn a_token_with_exactly_the_five_permissions_is_kept_trimmed() {
    let f = fx();
    let op = provisioned(&f);
    let mut steps = Vec::new();
    let c = set_token(
        &f.ctx,
        CdnTokenInput { operator_id: op, token: format!(" {CF_TOKEN} "), zone: String::new() },
        &mut |p| steps.push(format!("{}:{}", p.step, p.state)),
    )
    .unwrap();
    assert_eq!(c.verdict, "ok");
    assert_eq!(c.zones, vec!["example.com".to_string()]);
    assert!(c.stored);
    assert_eq!(token_of(&f, op).as_deref(), Some(CF_TOKEN));
    assert_eq!(steps, ["token:running", "token:ok"]);
    assert_eq!(verbs(&f), ["cdn-token-check"]);
}

#[test]
fn a_token_that_can_do_more_is_kept_with_what_it_can_do_beyond_named() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().token_check = Some(Ok(serde_json::json!({"verdict":"ok_broad","zone":"example.com",
        "zones":[{"name":"example.com"}],"extra":["Account — Workers Scripts","Account — Billing"]})));
    let c = set_token(
        &f.ctx,
        CdnTokenInput { operator_id: op, token: "cf-broad-token".into(), zone: String::new() },
        &mut noop(),
    )
    .unwrap();
    assert_eq!((c.verdict.as_str(), c.stored, c.zone.as_str()), ("ok_broad", true, "example.com"));
    assert_eq!(c.extra, vec!["Account — Workers Scripts".to_string(), "Account — Billing".to_string()]);
    assert_eq!(token_of(&f, op).as_deref(), Some("cf-broad-token"));
}

#[test]
fn a_token_short_of_a_permission_is_refused_from_the_json_on_a_refusal_and_not_stored() {
    let f = fx();
    let op = with_token(&f);
    let refusal = serde_json::json!({"verdict":"missing_permission","zone":"example.com","zones":[{"name":"example.com"}],
        "missing":["Zone — DNS","Zone — Origin Rules"],"extra":["Account — Billing"]});
    f.helper.lock().unwrap().token_check = Some(Err((4, format!("{}\n", serde_json::to_string_pretty(&refusal).unwrap()))));
    let c = set_token(
        &f.ctx,
        CdnTokenInput { operator_id: op, token: "cf-short-token".into(), zone: String::new() },
        &mut noop(),
    )
    .unwrap();
    assert_eq!((c.verdict.as_str(), c.stored), ("missing_permission", false));
    assert_eq!(c.missing, vec!["Zone — DNS".to_string(), "Zone — Origin Rules".to_string()]);
    assert_eq!(c.extra, vec!["Account — Billing".to_string()]);
    // The good one from before is untouched.
    assert_eq!(token_of(&f, op).as_deref(), Some(CF_TOKEN));
    // The answer never carries the token.
    assert!(!serde_json::to_string(&c).unwrap().contains("cf-short-token"));
}

#[test]
fn a_refusal_without_an_answer_is_refused_and_a_missing_permission_is_named() {
    let f = fx();
    let op = provisioned(&f);
    f.helper.lock().unwrap().token_check = Some(Err((4, "cdn-token-check: refused\n".into())));
    let c = set_token(&f.ctx, CdnTokenInput { operator_id: op, token: "x".into(), zone: String::new() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored), ("refused", false));
    f.helper.lock().unwrap().token_check = Some(Ok(serde_json::json!({"verdict":"missing_permission",
        "zones":[{"name":"example.com"}],"missing":["Zone — Origin Rules — Edit"]})));
    let c = set_token(&f.ctx, CdnTokenInput { operator_id: op, token: "x".into(), zone: "example.com".into() }, &mut noop()).unwrap();
    assert_eq!(c.verdict, "missing_permission");
    assert_eq!(c.missing, vec!["Zone — Origin Rules — Edit".to_string()]);
    assert!(token_of(&f, op).is_none());
    assert!(args_of(&f, "cdn-token-check")[1].windows(2).any(|w| w[0] == "--zone" && w[1] == "example.com"));
    let e = set_token(&f.ctx, CdnTokenInput { operator_id: op, token: "  ".into(), zone: String::new() }, &mut noop()).unwrap_err();
    assert!(matches!(e, WizardError::EmptyToken));
}

#[test]
fn build_makes_tests_and_signs_the_way_in() {
    let f = fx();
    let op = with_token(&f);
    let before = binds(&f);
    let mut steps = Vec::new();
    let row = build(
        &f.ctx,
        CdnBuildInput { operator_id: op, zone: "Example.com.".into() },
        &mut |p| steps.push(format!("{}:{}", p.step, p.state)),
    )
    .unwrap();
    assert_eq!(row.kind, AddonKind::Cdn);
    assert_eq!(row.state, AddonState::Ready);
    assert!(!row.has_secret, "the token keeps its FRP-8 home");
    assert_eq!((row.monthly_cost_cents, row.cost_currency.as_str()), (0, ""));
    assert_eq!(row.provider_ids.get("zone_id").map(String::as_str), Some("zone-1"));
    assert_eq!(row.provider_ids.get("dns_record_ids").map(String::as_str), Some("dns-1"));
    assert_eq!(row.detail["hostname"], HOST);
    assert_eq!(row.detail["name_hidden"], true);
    assert_eq!(row.detail["plain_fallback"], false);
    assert_eq!(verbs(&f), ["cdn-provision", "cdn-door", "cdn-test"]);
    assert!(args_of(&f, "cdn-door")[0].windows(2).any(|w| w[0] == "--action" && w[1] == "enable"));
    assert!(!args_of(&f, "cdn-test")[0].iter().any(|a| a.starts_with("--require-ech")));
    // Signed once, with the route's record member.
    assert_eq!(binds(&f), before + 1);
    assert_eq!(last_signed_record(&f)[RECORD_MEMBER]["hostname"], HOST);
    assert_eq!(rec_of(&f, op)[RECORD_MEMBER]["plain_fallback"], false);
    assert_eq!(
        steps,
        [
            "cloudflare:running", "cloudflare:ok", "firewall:ok", "door:running", "door:ok",
            "testing:running", "testing:ok", "signing:running", "signing:ok"
        ]
    );
    // Again: nothing to do.
    let again = built(&f, op);
    assert_eq!(again.id, row.id);
    assert_eq!(verbs(&f).len(), 3);
    // The staged front records are gone.
    assert!(!f.ctx.staging_dir.join(format!("{op}.cdn.front.json")).exists());
}

#[test]
fn a_zone_without_ech_still_works_and_says_the_name_shows() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().tests = vec![
        serde_json::json!({"ok":false,"ech_offered":false,"detail":"no ECH config for this hostname"}),
        serde_json::json!({"ok":true,"ech_offered":false,"ech_accepted":false}),
    ];
    let row = built(&f, op);
    assert_eq!(row.detail["name_hidden"], false);
    let t = args_of(&f, "cdn-test");
    assert_eq!(t.len(), 2);
    assert!(t[1].iter().any(|a| a == "--require-ech=false"));
}

#[test]
fn a_failed_test_takes_everything_down_and_signs_nothing() {
    let f = fx();
    let op = with_token(&f);
    let rec_before = rec_of(&f, op);
    let before = binds(&f);
    f.helper.lock().unwrap().tests =
        vec![serde_json::json!({"ok":false,"ech_offered":true,"detail":"HTTP 502 from the edge"})];
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_TEST_FAILED);
    assert!(e.to_string().contains("HTTP 502"));
    assert_eq!(verbs(&f), ["cdn-provision", "cdn-door", "cdn-test", "cdn-door", "cdn-remove"]);
    assert!(args_of(&f, "cdn-door")[1].windows(2).any(|w| w[0] == "--action" && w[1] == "disable"));
    assert!(list(&f.ctx, op).unwrap().is_empty(), "nothing is left, so no row");
    assert_eq!(rec_of(&f, op), rec_before);
    assert_eq!(binds(&f), before);
}

#[test]
fn a_relay_without_the_door_needs_a_rebuild() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().door_fail = Some((3, "relay management has no /cdn\n".into()));
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_NEEDS_REBUILD);
    assert_eq!(verbs(&f), ["cdn-provision", "cdn-door", "cdn-remove"]);
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn a_helper_without_the_door_verb_is_too_old() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().door_fail = Some((2, "unknown subcommand \"cdn-door\"\n".into()));
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_DEPLOY_TOO_OLD);
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn a_provision_failure_leaves_no_row() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().provision_fail =
        Some((1, "cdn-provision: cloudflare: hostname already has a proxied record pointing elsewhere\n".into()));
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_PROVISION);
    assert_eq!(verbs(&f), ["cdn-provision"]);
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn a_rollback_that_cannot_finish_keeps_the_row_and_remove_is_the_retry() {
    let f = fx();
    let op = with_token(&f);
    {
        let mut h = f.helper.lock().unwrap();
        h.tests = vec![serde_json::json!({"ok":false,"ech_offered":true,"detail":"timeout"})];
        h.remove_incomplete = true;
    }
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_LEFT_BEHIND);
    assert!(e.to_string().contains("origin_certificate"));
    let rows = list(&f.ctx, op).unwrap();
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].state, AddonState::Building);
    assert_eq!(rows[0].detail["front"]["hostname"], HOST);

    // Remove, still incomplete: the row stays, the key stays.
    let rep = crate::addons::remove(&f.ctx, rows[0].id, &mut noop()).unwrap();
    assert!(!rep.removed);
    assert!(rep.warnings.iter().any(|w| w.contains("origin_certificate")));
    assert_eq!(get(&f.ctx, rows[0].id).unwrap().state, AddonState::Removing);
    assert!(token_of(&f, op).is_some());

    // Then it works.
    f.helper.lock().unwrap().remove_incomplete = false;
    let rep = crate::addons::remove(&f.ctx, rows[0].id, &mut noop()).unwrap();
    assert!(rep.removed);
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn build_without_a_key_creates_nothing() {
    let f = fx();
    let op = provisioned(&f);
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_NO_TOKEN);
    assert!(verbs(&f).is_empty());
    assert!(list(&f.ctx, op).unwrap().is_empty());
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "nozone".into() }, &mut noop()).unwrap_err();
    assert!(matches!(e, WizardError::Validation(_)));
}

#[test]
fn posture_reads_the_zone_and_tests_through_the_front() {
    let f = fx();
    let op = with_token(&f);
    built(&f, op);
    f.helper.lock().unwrap().calls.clear();
    let p = posture(&f.ctx, CdnPostureInput { operator_id: op, test: true }, &mut noop()).unwrap();
    assert_eq!(p.name_hidden, Some(true));
    assert_eq!(p.door_closed_to_others, Some(true));
    assert_eq!(p.last_test_ok, Some(true));
    assert!(p.last_test_at_unix > 0);
    assert_eq!(p.hostname, HOST);
    assert_eq!(p.zone, "example.com");
    assert!(!p.plain_fallback);
    assert!(!p.needs_rebuild);
    assert_eq!(verbs(&f), ["cdn-posture", "cdn-test"]);

    // Without a test: one read only, and the last test is remembered.
    f.helper.lock().unwrap().calls.clear();
    let q = posture(&f.ctx, CdnPostureInput { operator_id: op, test: false }, &mut noop()).unwrap();
    assert_eq!(verbs(&f), ["cdn-posture"]);
    assert_eq!(q.last_test_at_unix, p.last_test_at_unix);

    // A test that fails says so, and the name is not called hidden.
    f.helper.lock().unwrap().tests = vec![serde_json::json!({"ok":false,"ech_offered":true,"detail":"reset"})];
    let r = posture(&f.ctx, CdnPostureInput { operator_id: op, test: true }, &mut noop()).unwrap();
    assert_eq!(r.last_test_ok, Some(false));
    assert_eq!(r.name_hidden, Some(false));
    assert!(r.notes.contains("reset"));
}

#[test]
fn the_plain_fallback_flag_is_signed() {
    let f = fx();
    let op = with_token(&f);
    built(&f, op);
    let before = binds(&f);
    let row = set_plain_fallback(&f.ctx, CdnPlainFallbackInput { operator_id: op, allow: true }, &mut noop()).unwrap();
    assert_eq!(row.detail["plain_fallback"], true);
    assert_eq!(binds(&f), before + 1);
    assert_eq!(last_signed_record(&f)[RECORD_MEMBER]["plain_fallback"], true);
    // The same value again signs nothing.
    set_plain_fallback(&f.ctx, CdnPlainFallbackInput { operator_id: op, allow: true }, &mut noop()).unwrap();
    assert_eq!(binds(&f), before + 1);
    let p = posture(&f.ctx, CdnPostureInput { operator_id: op, test: false }, &mut noop()).unwrap();
    assert!(p.plain_fallback);
}

/// Review LOCK-REV-C2: a fallback switch made while the check is on the
/// network stays in the detail the screen reads. Before, the check wrote
/// back the detail it read at its start, so the screen showed the old
/// switch while the packs carried the new one.
#[test]
fn a_fallback_switch_during_a_check_is_kept() {
    let mut f = fx();
    let op = with_token(&f);
    built(&f, op);
    let id = list(&f.ctx, op).unwrap()[0].id;
    let gate = crate::relay_lock::beside_a_move::Gate::wrap(&mut f.ctx);

    // The check stops at its first key read, after its row read.
    let (reached, go) = gate.arm();
    let c = f.ctx.clone();
    let check = std::thread::spawn(move || {
        posture(&c, CdnPostureInput { operator_id: op, test: true }, &mut |_| {})
    });
    reached.recv_timeout(std::time::Duration::from_secs(10)).expect("the check started");
    set_plain_fallback(&f.ctx, CdnPlainFallbackInput { operator_id: op, allow: true }, &mut noop()).unwrap();
    go.send(()).unwrap();
    let p = check.join().unwrap().unwrap();

    assert_eq!(get(&f.ctx, id).unwrap().detail["plain_fallback"], true, "the switch is kept");
    assert!(p.plain_fallback, "the answer shows the switch as it is now");
    assert_eq!(p.last_test_ok, Some(true), "the check's own result is saved");
    assert_eq!(get(&f.ctx, id).unwrap().detail["last_test_ok"], true);
}

#[test]
fn remove_signs_without_the_route_first_then_takes_it_down_and_forgets_the_key() {
    let f = fx();
    let op = with_token(&f);
    let row = built(&f, op);
    f.helper.lock().unwrap().calls.clear();
    let before = binds(&f);
    let rep = crate::addons::remove(&f.ctx, row.id, &mut noop()).unwrap();
    assert!(rep.removed);
    assert_eq!(rep.by_hand, ["delete_cloudflare_token", "cancel_domain"]);
    assert_eq!(binds(&f), before + 1);
    assert!(last_signed_record(&f).get(RECORD_MEMBER).is_none(), "signed without the route");
    assert!(rec_of(&f, op).get(RECORD_MEMBER).is_none());
    assert_eq!(verbs(&f), ["cdn-door", "cdn-remove"]);
    assert!(args_of(&f, "cdn-door")[0].windows(2).any(|w| w[0] == "--action" && w[1] == "disable"));
    assert!(token_of(&f, op).is_none(), "the token is forgotten");
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn relay_delete_takes_the_cloudflare_side_down_or_keeps_the_relay() {
    let f = fx();
    let op = with_token(&f);
    let row = built(&f, op);
    f.helper.lock().unwrap().remove_incomplete = true;
    let o = on_relay_delete(&f.ctx, &row);
    assert_eq!((o.removed, o.keeps_relay, o.code.as_str()), (false, true, "failed"));
    assert!(o.error.contains("origin_certificate"));
    f.helper.lock().unwrap().remove_incomplete = false;
    let o = on_relay_delete(&f.ctx, &row);
    assert_eq!((o.removed, o.keeps_relay, o.code.as_str()), (true, false, "removed"));
    // No key on this phone: nothing could take it down, so it is left.
    let _ = f.ctx.custody.forget(&cloudflare_alias(op));
    let o = on_relay_delete(&f.ctx, &row);
    assert_eq!((o.removed, o.keeps_relay, o.code.as_str()), (false, false, "left"));
    // A row that never got a front record is simply removed.
    let mut bare = row.clone();
    bare.detail = serde_json::json!({});
    assert!(on_relay_delete(&f.ctx, &bare).removed);
}

#[test]
fn the_json_of_a_refusal_is_found_inside_the_failure_text() {
    assert_eq!(json_in("x\n{\n \"a\": 1\n}\n").unwrap()["a"], 1);
    assert!(json_in("no json").is_none());
    assert!(json_in("} {").is_none());
}

// ---------------------------------------------------------------------
// The Cloudflare account (Accounts page): no relay needed
// ---------------------------------------------------------------------

#[test]
fn an_account_key_is_checked_without_a_relay_and_kept_with_its_one_zone() {
    let f = fx();
    assert_eq!(account(&f.ctx).unwrap(), CdnAccount::default());
    let c = connect(&f.ctx, CdnConnectInput { token: format!(" {CF_TOKEN}\n"), zone: String::new() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored, c.zone.as_str()), ("ok", true, "example.com"));
    assert_eq!(verbs(&f), ["cdn-token-check"]);
    assert!(!args_of(&f, "cdn-token-check")[0].iter().any(|a| a == "--zone"));
    assert_eq!(
        account(&f.ctx).unwrap(),
        CdnAccount { connected: true, zone: "example.com".into(), extra: vec![] }
    );
    let kept = f.ctx.custody.get(ACCOUNT_ALIAS).unwrap();
    assert_eq!(String::from_utf8(kept).unwrap(), CF_TOKEN);
    disconnect(&f.ctx).unwrap();
    assert_eq!(account(&f.ctx).unwrap(), CdnAccount::default());
    let e = connect(&f.ctx, CdnConnectInput { token: "  ".into(), zone: String::new() }, &mut noop()).unwrap_err();
    assert!(matches!(e, WizardError::EmptyToken));
}

#[test]
fn an_account_key_that_sees_two_zones_asks_which_and_keeps_the_one_picked() {
    let f = fx();
    let two = serde_json::json!([{"name":"example.com"},{"name":"other.org"}]);
    f.helper.lock().unwrap().token_check = Some(Err((
        4,
        serde_json::json!({"verdict":"pick_zone","zones":two.clone()}).to_string(),
    )));
    let c = connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored), ("pick_zone", false));
    assert_eq!(c.zones, vec!["example.com".to_string(), "other.org".to_string()]);
    assert!(!account(&f.ctx).unwrap().connected);

    // The page asks, then sends the token again with the zone picked.
    f.helper.lock().unwrap().token_check =
        Some(Ok(serde_json::json!({"verdict":"ok","zone":"other.org","zones":two.clone()})));
    let c = connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: " other.org ".into() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored, c.zone.as_str()), ("ok", true, "other.org"));
    assert!(args_of(&f, "cdn-token-check")[1].windows(2).any(|w| w[0] == "--zone" && w[1] == "other.org"));
    assert_eq!(account(&f.ctx).unwrap().zone, "other.org");

    // An answer that is usable but names no zone among several is not
    // trusted to pick one.
    disconnect(&f.ctx).unwrap();
    f.helper.lock().unwrap().token_check = Some(Ok(serde_json::json!({"verdict":"ok","zones":two})));
    let c = connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored), ("pick_zone", false));
    assert!(!account(&f.ctx).unwrap().connected);
}

#[test]
fn an_account_key_that_can_do_more_is_kept_and_the_account_keeps_saying_so() {
    let f = fx();
    f.helper.lock().unwrap().token_check = Some(Ok(serde_json::json!({"verdict":"ok_broad","zone":"example.com",
        "zones":[{"name":"example.com"}],"extra":["Account — Billing","User — API Tokens"]})));
    let c = connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    assert_eq!((c.verdict.as_str(), c.stored), ("ok_broad", true));
    assert_eq!(
        account(&f.ctx).unwrap(),
        CdnAccount {
            connected: true,
            zone: "example.com".into(),
            extra: vec!["Account — Billing".into(), "User — API Tokens".into()],
        }
    );
    // A narrower key in its place: nothing extra any more.
    f.helper.lock().unwrap().token_check = None;
    connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    assert!(account(&f.ctx).unwrap().extra.is_empty());
    // Disconnect forgets it all.
    f.helper.lock().unwrap().token_check = Some(Ok(serde_json::json!({"verdict":"ok_broad","zone":"example.com",
        "zones":[{"name":"example.com"}],"extra":["Account — Billing"]})));
    connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    disconnect(&f.ctx).unwrap();
    assert_eq!(account(&f.ctx).unwrap(), CdnAccount::default());
    assert!(f.ctx.custody.get(ACCOUNT_EXTRA_ALIAS).is_err());
}

#[test]
fn a_relay_without_its_own_key_builds_with_a_copy_of_the_accounts_and_remove_forgets_only_the_copy() {
    let f = fx();
    let op = provisioned(&f);
    connect(&f.ctx, CdnConnectInput { token: CF_TOKEN.into(), zone: String::new() }, &mut noop()).unwrap();
    assert!(token_of(&f, op).is_none());
    let row = built(&f, op);
    assert_eq!(row.state, AddonState::Ready);
    assert_eq!(token_of(&f, op).as_deref(), Some(CF_TOKEN), "the relay keeps its own copy");
    let rep = crate::addons::remove(&f.ctx, row.id, &mut noop()).unwrap();
    assert!(rep.removed);
    assert!(token_of(&f, op).is_none());
    assert!(account(&f.ctx).unwrap().connected, "the account stays connected");
}

// ---------------------------------------------------------------------
// ECH, and a relay with nobody on it
// ---------------------------------------------------------------------

#[test]
fn a_front_without_ech_stops_before_the_relay_and_names_the_zone() {
    let f = fx();
    let op = with_token(&f);
    let rec_before = rec_of(&f, op);
    let before = binds(&f);
    f.helper.lock().unwrap().front_no_ech = true;
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_NO_ECH);
    assert!(e.to_string().starts_with("E_CDN_NO_ECH: example.com: "), "{e}");
    assert!(!e.to_string().starts_with("pricing"), "{e}");
    // Taken down again; the relay was never touched, nothing signed.
    assert_eq!(verbs(&f), ["cdn-provision", "cdn-remove"]);
    assert!(list(&f.ctx, op).unwrap().is_empty());
    assert_eq!(rec_of(&f, op), rec_before);
    assert_eq!(binds(&f), before);
}

#[test]
fn a_signature_refused_for_ech_is_e_cdn_no_ech_not_pricing() {
    let f = fx();
    let op = with_token(&f);
    *f.mock.bind_error.lock().unwrap() = Some(
        "bind-and-sign: relaypack RP026 at r5: cdn_fronted candidate can never be dialled: \
         no ech_config and plain_fallback is off"
            .into(),
    );
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_NO_ECH, "{e}");
    assert!(e.to_string().starts_with("E_CDN_NO_ECH: example.com: "), "{e}");
    assert!(list(&f.ctx, op).unwrap().is_empty());
    // Any other signing failure is the helper's, never "pricing:".
    *f.mock.bind_error.lock().unwrap() = Some("bind-and-sign: something else".into());
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert!(e.to_string().starts_with("subprocess: "), "{e}");
}

#[test]
fn a_relay_with_nobody_on_it_signs_the_route_and_the_door_waits_for_the_first_person() {
    let f = fx();
    let op = with_token(&f);
    let before = binds(&f);
    f.helper.lock().unwrap().door_fail = Some((5, "cdn-door: mgmt: the relay has nobody on it yet\n".into()));
    let mut steps = Vec::new();
    let row = build(
        &f.ctx,
        CdnBuildInput { operator_id: op, zone: "example.com".into() },
        &mut |p| steps.push(format!("{}:{}", p.step, p.state)),
    )
    .unwrap();
    assert_eq!(row.state, AddonState::Ready);
    assert_eq!(row.detail[DOOR_WAITS], true);
    assert_eq!(row.detail["name_hidden"], Value::Null, "not tested yet");
    // Signed, with the route; no test through a shut door; nothing undone.
    assert_eq!(binds(&f), before + 1);
    assert_eq!(last_signed_record(&f)[RECORD_MEMBER]["hostname"], HOST);
    assert_eq!(verbs(&f), ["cdn-provision", "cdn-door"]);
    assert!(steps.contains(&"door:waiting".to_string()), "{steps:?}");

    // The card's posture: nobody this phone knows of, so the relay is
    // not even asked; it says the door waits and reads nothing else.
    f.helper.lock().unwrap().calls.clear();
    let p = posture(&f.ctx, CdnPostureInput { operator_id: op, test: true }, &mut noop()).unwrap();
    assert!(p.door_waits);
    assert_eq!((p.hostname.as_str(), p.zone.as_str()), (HOST, "example.com"));
    assert!(verbs(&f).is_empty(), "{:?}", verbs(&f));
    after_person_added(&f.ctx, op);
    assert!(verbs(&f).is_empty());

    // Someone is on the relay, but it still refuses: it keeps waiting.
    let who = daal_recipient_addr::encode(&[0x33u8; 32]);
    crate::recipient_book::recipient_provision(&f.ctx, op, &who, "Bahar").unwrap();
    assert_eq!(verbs(&f), ["cdn-door"]);
    assert_eq!(get(&f.ctx, row.id).unwrap().detail[DOOR_WAITS], true);
    f.helper.lock().unwrap().calls.clear();
    let p = posture(&f.ctx, CdnPostureInput { operator_id: op, test: true }, &mut noop()).unwrap();
    assert!(p.door_waits);
    assert_eq!(verbs(&f), ["cdn-door"]);

    // Then it opens: the card's next read opens it and tests the front
    // once.
    f.helper.lock().unwrap().door_fail = None;
    f.helper.lock().unwrap().calls.clear();
    let p = posture(&f.ctx, CdnPostureInput { operator_id: op, test: true }, &mut noop()).unwrap();
    assert!(!p.door_waits);
    assert_eq!(p.last_test_ok, Some(true));
    assert_eq!(verbs(&f), ["cdn-door", "cdn-test", "cdn-posture"]);
    assert!(args_of(&f, "cdn-door")[0].windows(2).any(|w| w[0] == "--action" && w[1] == "enable"));
    let row = get(&f.ctx, row.id).unwrap();
    assert_eq!(row.detail[DOOR_WAITS], false);
    assert_eq!(row.detail["name_hidden"], true);
    assert_eq!(row.detail["last_test_ok"], true);
    assert_eq!(binds(&f), before + 1, "nothing signed again");

    // Nothing waits any more: the next person touches nothing.
    f.helper.lock().unwrap().calls.clear();
    after_person_added(&f.ctx, op);
    assert!(verbs(&f).is_empty());
}

#[test]
fn an_older_helper_saying_the_relay_has_nobody_also_waits() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().door_fail = Some((
        1,
        "cdn-door: mgmt: cdn enable 409: no recipient on this relay yet: the door opens once there is someone to let in\n".into(),
    ));
    let row = built(&f, op);
    assert_eq!(row.detail[DOOR_WAITS], true);
    // Another door failure is still a failure, and is undone.
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().door_fail = Some((1, "cdn-door: mgmt: cdn enable 500: reload failed\n".into()));
    let e = build(&f.ctx, CdnBuildInput { operator_id: op, zone: "example.com".into() }, &mut noop()).unwrap_err();
    assert_eq!(code_of(&e), E_CDN_PROVISION);
    assert!(list(&f.ctx, op).unwrap().is_empty());
}

#[test]
fn adding_a_person_opens_a_door_that_waited() {
    let f = fx();
    let op = with_token(&f);
    f.helper.lock().unwrap().door_fail = Some((5, "cdn-door: nobody on it yet\n".into()));
    let row = built(&f, op);
    assert_eq!(row.detail[DOOR_WAITS], true);
    f.helper.lock().unwrap().door_fail = None;
    f.helper.lock().unwrap().calls.clear();
    let who = daal_recipient_addr::encode(&[0x22u8; 32]);
    crate::recipient_book::recipient_provision(&f.ctx, op, &who, "Bahar").unwrap();
    assert_eq!(verbs(&f), ["cdn-door", "cdn-test"]);
    assert_eq!(get(&f.ctx, row.id).unwrap().detail[DOOR_WAITS], false);
}

/// A built way in whose door waited, one person on the relay, and a
/// relay that now lets the door open. The helper's log is empty.
fn a_door_ready_to_open(f: &Fx) -> i64 {
    let op = with_token(f);
    f.helper.lock().unwrap().door_fail = Some((5, "cdn-door: nobody on it yet\n".into()));
    assert_eq!(built(f, op).detail[DOOR_WAITS], true);
    let who = daal_recipient_addr::encode(&[0x44u8; 32]);
    crate::recipient_book::recipient_provision(&f.ctx, op, &who, "Bahar").unwrap();
    let mut h = f.helper.lock().unwrap();
    h.door_fail = None;
    h.calls.clear();
    h.door_records.clear();
    op
}

/// Review LOCK-REV3-1: the card's check opens a door that waited, and
/// the door call reads the relay's record. Beside a move it waits for
/// the move, so the relay is asked with the new address. Before, it sent
/// the old one and then marked the door open, and nothing tried again.
#[test]
fn a_waiting_door_opened_beside_a_move_gets_the_new_address() {
    let mut f = fx();
    let op = a_door_ready_to_open(&f);
    let gate = crate::relay_lock::beside_a_move::Gate::wrap(&mut f.ctx);
    let (res, read_during_the_move) =
        crate::relay_lock::beside_a_move::run(&f.ctx, &gate, op, "198.51.100.99", move |c| {
            posture(
                c,
                CdnPostureInput {
                    operator_id: op,
                    test: true,
                },
                &mut |_| {},
            )
        });
    let ips: Vec<Value> = f
        .helper
        .lock()
        .unwrap()
        .door_records
        .iter()
        .map(|r| r["public_ip"].clone())
        .collect();
    assert!(
        !read_during_the_move,
        "the door call read the record while a move held the relay: {ips:?}"
    );
    assert_eq!(
        ips,
        ["198.51.100.99"],
        "the door is opened on the address the move made"
    );
    assert!(!res.unwrap().door_waits);
}

/// Review LOCK-REV3-1: a fallback switch written while the door's first
/// test runs is kept. Before, the door wrote back the detail it read
/// before the test, and the screen showed the old switch while the packs
/// carried the new one.
#[test]
fn a_fallback_switch_during_the_doors_first_test_is_kept() {
    let f = fx();
    let op = a_door_ready_to_open(&f);
    let id = list(&f.ctx, op).unwrap()[0].id;
    // The switch lands during the test, as it would during the seconds a
    // real test takes.
    let mut inner = f.mock.addon_reply.lock().unwrap().take().unwrap();
    let c = f.ctx.clone();
    let mut first = true;
    *f.mock.addon_reply.lock().unwrap() = Some(Box::new(move |args: &[String], stdin: &[u8]| {
        if args[0] == "cdn-test" && std::mem::take(&mut first) {
            set_detail_field(&c, id, "plain_fallback", Value::Bool(true)).unwrap();
        }
        inner(args, stdin)
    }));

    let p = posture(
        &f.ctx,
        CdnPostureInput {
            operator_id: op,
            test: true,
        },
        &mut noop(),
    )
    .unwrap();
    let d = get(&f.ctx, id).unwrap().detail;
    assert_eq!(verbs(&f), ["cdn-door", "cdn-test", "cdn-posture"]);
    assert_eq!(
        d["plain_fallback"], true,
        "the switch made during the test is kept"
    );
    assert!(p.plain_fallback, "the answer shows the switch as it is now");
    assert_eq!(d[DOOR_WAITS], false);
    assert_eq!(d["last_test_ok"], true, "the door's own test is saved");
}

/// Each helper run stages its front in a file of its own (review
/// LOCK-REV5-1). posture's check holds no lock. With one shared name it
/// could write over, or remove on drop, the front a locked door step
/// hands its helper.
#[test]
fn two_runs_on_one_relay_stage_two_files() {
    let f = fx();
    let held = Staged::write(&f.ctx, 7, &serde_json::json!({"origin_path": "/new"})).unwrap();
    let check = Staged::write(&f.ctx, 7, &serde_json::json!({"origin_path": "/old"})).unwrap();
    assert_ne!(held.0, check.0, "two runs share one staged file");
    drop(check);
    let left: Value = serde_json::from_str(&std::fs::read_to_string(&held.0).unwrap()).unwrap();
    assert_eq!(
        left["origin_path"], "/new",
        "the other run changed this run's file"
    );
    let p = held.0.clone();
    drop(held);
    assert!(!p.exists(), "a run's file goes when it is done");
}

/// Review LIVE6-2: the door opened while posture waited for the relay
/// (here a move clears it, as an add on another path would). posture
/// reads the row again under the lock and runs the check and the test
/// asked for. Without that read it took the door as just opened and
/// skipped the test.
#[test]
fn a_door_opened_while_the_check_waited_still_gets_its_test() {
    let mut f = fx();
    let op = a_door_ready_to_open(&f);
    let id = list(&f.ctx, op).unwrap()[0].id;
    let gate = crate::relay_lock::beside_a_move::Gate::wrap(&mut f.ctx);
    let opened = move |c: &WizardCtx, _: &mut Value| {
        set_detail_field(c, id, DOOR_WAITS, Value::Bool(false)).unwrap();
    };
    let (res, _) =
        crate::relay_lock::beside_a_move::run_with(&f.ctx, &gate, op, opened, move |c| {
            posture(
                c,
                CdnPostureInput {
                    operator_id: op,
                    test: true,
                },
                &mut |_| {},
            )
        });
    let p = res.unwrap();
    let v = verbs(&f);
    assert!(!v.contains(&"cdn-door".to_string()), "{v:?}");
    assert!(
        v.contains(&"cdn-test".to_string()),
        "the test asked for ran: {v:?}"
    );
    assert!(!p.door_waits);
}
