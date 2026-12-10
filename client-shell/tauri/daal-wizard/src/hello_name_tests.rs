//! The hello switch and the site name through the wizard (NAME-HELLO,
//! SITE-NAME, TW-15ab), driven through the real command functions
//! against `MockRunner`. Nothing here reaches a cloud API or a relay.

use std::sync::Arc;

use crate::cli_bridge::{CliRunner, MockRunner, Pricing};
use crate::commands::{
    list_operators, provision_run, publisher_keygen, select_profile, set_helper_ip,
    sign_relaypack, store_cloud_token, WizardCtx, WizardError,
};
use crate::device_custody::{DeviceCustody, FileCustody};
use crate::hello_name::{hello_name_for, set_hello_name};
use crate::keystore::Keystore;
use crate::operator_db::OperatorDb;
use crate::recipient_book::{produce_shared_sbp, recipient_provision};

const FP: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
const SITE: &str = "quietriver.com";

struct Fx {
    ctx: WizardCtx,
    mock: Arc<MockRunner>,
    _dir: tempfile::TempDir,
}

/// The record a helper of this release writes back: a site name, and no
/// REALITY key or TLS pin (nothing is read over SSH any more).
fn record(site_name: Option<&str>) -> String {
    let mut v = serde_json::json!({
        "provider":"hetzner","server_id":"123","region":"fsn1",
        "server_type":"cx22","public_ip":"203.0.113.7",
        "toolbox_profile":"iran-default",
        "enabled_families":["vless-reality","websocket-tls"],
        "publisher_pub_key":"ABEiM0RVZneImaq7zN3u/wARIjNEVWZ3iJmqu8zd7v8=",
        "mgmt_port":42424,
        "mgmt_tls_fingerprint":FP,
        "candidates":[{"family":"vless-reality"},{"family":"websocket-tls"}],
        "provisioned_at":"2026-12-09T10:00:00Z",
        "freshness_url":""
    });
    if let Some(s) = site_name {
        v["site_name"] = s.into();
    }
    v.to_string()
}

fn fx(site_name: Option<&str>) -> Fx {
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
        .with_provision_record(record(site_name)),
    );
    *mock.bind_writes_pack.lock().unwrap() = true;
    let cli: Arc<dyn CliRunner> = mock.clone();
    let custody: Arc<dyn DeviceCustody> = Arc::new(FileCustody::static_test(dir.path()).unwrap());
    let ctx = WizardCtx {
        db,
        keystore: ks,
        journal_dir: dir.path().join("state").join("provision-journal"),
        staging_dir,
        cli,
        clock: Arc::new(|| 1_800_000_000),
        custody,
    };
    Fx {
        ctx,
        mock,
        _dir: dir,
    }
}

/// A relay built and signed once.
fn built(f: &Fx) -> i64 {
    let id = store_cloud_token(&f.ctx, "hetzner", "hcloud-test-token-0001", None).unwrap();
    select_profile(&f.ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()])
        .unwrap();
    publisher_keygen(&f.ctx, id).unwrap();
    set_helper_ip(&f.ctx, id, "198.51.100.1", "manual").unwrap();
    provision_run(&f.ctx, id, "", &mut |_| {}).unwrap();
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {})
        .unwrap();
    id
}

fn last_bind_hello(f: &Fx) -> Option<String> {
    f.mock.bind_calls.lock().unwrap().last().expect("a signature").hello_name.clone()
}

fn record_of(f: &Fx, id: i64) -> serde_json::Value {
    serde_json::from_str(&f.ctx.db.get(id).unwrap().operator_record_json).unwrap()
}

#[test]
fn a_relay_with_a_site_name_signs_and_mints_with_it_until_the_switch_is_off() {
    let f = fx(Some(SITE));
    let id = built(&f);
    assert_eq!(last_bind_hello(&f).as_deref(), Some(SITE), "on by default");
    assert_eq!(hello_name_for(&f.ctx, id).unwrap().as_deref(), Some(SITE));
    let op = list_operators(&f.ctx).unwrap().into_iter().find(|o| o.id == id).unwrap();
    assert!(op.has_site_name && op.hello_name_on);
    // The summary says there is a name, never what it is.
    assert!(!serde_json::to_string(&op).unwrap().contains(SITE));

    // Files are made from the signed pack; the helper copies the name
    // from it (no flag is passed: see the share-links test below).
    recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Maman").unwrap();
    f.mock.users_pack_sbpx_calls.lock().unwrap().last().cloned().expect("a file");
    produce_shared_sbp(&f.ctx, id).unwrap();

    // Off: the pack is signed again with the address, and so is every
    // file made after.
    let binds = f.mock.bind_calls.lock().unwrap().len();
    let off = set_hello_name(&f.ctx, id, false).unwrap();
    assert!(!off.on && off.resigned);
    // A relay with no refresh address and no note switch: nothing went
    // out, and the sheet must not say people get it (review W3-3C-R1).
    assert!(!off.refresh_note_published);
    assert!(!off.prior_pack_had_refresh_addresses);
    assert_eq!(off.refresh_note_problem_code, "");
    assert_eq!(f.mock.bind_calls.lock().unwrap().len(), binds + 1);
    assert_eq!(last_bind_hello(&f), None);
    assert!(!f.ctx.db.hello_name(id).unwrap());
    let op = list_operators(&f.ctx).unwrap().into_iter().find(|o| o.id == id).unwrap();
    assert!(op.has_site_name && !op.hello_name_on);

    // And on again.
    let on = set_hello_name(&f.ctx, id, true).unwrap();
    assert!(on.on && on.resigned);
    assert_eq!(last_bind_hello(&f).as_deref(), Some(SITE));
}

#[test]
fn a_failed_signature_puts_the_switch_back() {
    let f = fx(Some(SITE));
    let id = built(&f);
    *f.mock.bind_error.lock().unwrap() = Some("bind-and-sign: disk full".into());
    let err = set_hello_name(&f.ctx, id, false).unwrap_err();
    assert!(matches!(err, WizardError::Subprocess(_)), "{err}");
    assert!(f.ctx.db.hello_name(id).unwrap(), "the column says what the signed pack carries");
    // The relay could not be asked: also back.
    *f.mock.bind_error.lock().unwrap() = None;
    *f.mock.relay_identity_error.lock().unwrap() = Some("relay-identity: i/o timeout".into());
    assert!(set_hello_name(&f.ctx, id, false).is_err());
    assert!(f.ctx.db.hello_name(id).unwrap());
}

#[test]
fn a_relay_without_a_site_name_never_gets_the_flag_or_the_switch() {
    let f = fx(None);
    let id = built(&f);
    assert_eq!(last_bind_hello(&f), None);
    assert_eq!(hello_name_for(&f.ctx, id).unwrap(), None);
    let op = list_operators(&f.ctx).unwrap().into_iter().find(|o| o.id == id).unwrap();
    assert!(!op.has_site_name);
    let binds = f.mock.bind_calls.lock().unwrap().len();
    assert!(matches!(set_hello_name(&f.ctx, id, false), Err(WizardError::Validation(_))));
    assert_eq!(f.mock.bind_calls.lock().unwrap().len(), binds, "nothing was signed");
    assert!(f.ctx.db.hello_name(id).unwrap(), "the column was not touched");
    recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Maman").unwrap();
    f.mock.users_pack_sbpx_calls.lock().unwrap().last().cloned().expect("a file");
}

/// TW-15ab: the record a helper of this release writes has no keys; the
/// first signature asks the relay and fills them in, and the share
/// links and the files' fallback read them from there.
#[test]
fn the_first_signature_fills_the_records_missing_keys_from_the_relay() {
    let f = fx(Some(SITE));
    let id = {
        let id = store_cloud_token(&f.ctx, "hetzner", "hcloud-test-token-0001", None).unwrap();
        select_profile(&f.ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()])
            .unwrap();
        publisher_keygen(&f.ctx, id).unwrap();
        set_helper_ip(&f.ctx, id, "198.51.100.1", "manual").unwrap();
        provision_run(&f.ctx, id, "", &mut |_| {}).unwrap();
        id
    };
    let before = record_of(&f, id);
    assert!(before.get("reality_public_key").is_none());
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {})
        .unwrap();
    let relay = {
        let r = f.mock.relay.lock().unwrap();
        (r.reality_public_key.clone(), r.tls_cert_sha256.clone())
    };
    let after = record_of(&f, id);
    assert_eq!(after["reality_public_key"], relay.0);
    assert_eq!(after["tls_cert_sha256"], relay.1);
    assert_eq!(after["site_name"], SITE, "a relay that states no site name leaves the record's");
    assert_eq!(after["public_ip"], "203.0.113.7");
}

/// A relay-v1.7.0 states its site name; the record follows it, and the
/// signature made right after uses it.
#[test]
fn the_record_follows_a_site_name_the_relay_states() {
    let f = fx(None);
    let id = built(&f);
    assert_eq!(last_bind_hello(&f), None);
    f.mock.relay.lock().unwrap().site_name = "otherhill.net".into();
    sign_relaypack(&f.ctx, id, crate::phase::RELAYPACK_PHASE, &f.ctx.staging_dir.clone(), "", &mut |_| {})
        .unwrap();
    assert_eq!(record_of(&f, id)["site_name"], "otherhill.net");
    assert_eq!(last_bind_hello(&f).as_deref(), Some("otherhill.net"));
}

/// Review W3-3C-R4: only the signature takes the site name. Files and
/// links are made from the signed pack, and the helper copies the name
/// from there (relaypack withSignedHello). A name passed from the
/// record could differ from the signed one (a site name the relay
/// stated but no signature yet, or a switch write the undo missed) and
/// mint ways a phone refuses.
#[test]
fn links_for_other_apps_take_the_name_from_the_signed_pack_not_a_flag() {
    let f = fx(Some(SITE));
    let id = built(&f);
    assert_eq!(last_bind_hello(&f).as_deref(), Some(SITE), "the signature names it");
    let rid = recipient_provision(&f.ctx, id, &daal_recipient_addr::encode(&[1u8; 32]), "Maman")
        .unwrap()
        .id;
    std::fs::write(f.ctx.staging_dir.join(format!("{id}.sbp")), b"signed").unwrap();
    let seen: Arc<std::sync::Mutex<Vec<String>>> = Arc::default();
    let seen2 = seen.clone();
    *f.mock.addon_reply.lock().unwrap() = Some(Box::new(move |args: &[String], _stdin: &[u8]| {
        *seen2.lock().unwrap() = args.to_vec();
        Ok(br#"{"links":[],"left_out":[]}"#.to_vec())
    }));
    crate::share_links::recipient_share_links(&f.ctx, id, rid).unwrap();
    let args = seen.lock().unwrap().clone();
    assert_eq!(args.first().map(String::as_str), Some("users-share-links"));
    assert!(!args.iter().any(|a| a == "--hello-name"), "{args:?}");
    assert!(!args.iter().any(|a| a == SITE), "{args:?}");
}
