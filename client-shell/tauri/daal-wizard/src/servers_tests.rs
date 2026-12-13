//! Server visibility (§3, §5.2, §5.3) against `MockRunner`. Nothing here
//! reaches a hosting company.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::Arc;

use super::*;
use crate::cli_bridge::{
    AccountAuditReport, CliRunner, ExistingServer, ListedLeftoverRow, ListedServerRow, MockRunner,
    Pricing, ServerClaimRow,
};
use crate::commands::{
    provision_run, provision_run_with, publisher_keygen, select_profile, set_helper_ip,
    store_cloud_token, WizardCtx,
};
use crate::device_custody::{DeviceCustody, FileCustody};
use crate::keystore::Keystore;
use crate::operator_db::OperatorDb;
use crate::setup_recovery::AccountItem;

// ---- the pure rules ------------------------------------------------

fn srv(id: &str, ip: &str) -> ListedServerRow {
    ListedServerRow {
        id: id.into(),
        name: format!("srv-{id}"),
        status: "running".into(),
        server_type: "cx22".into(),
        location: "fsn1".into(),
        public_ip: ip.into(),
        created: "2026-11-19T10:02:11Z".into(),
        monthly_cents: Some(519),
        saves_cents: Some(459),
        price_known: true,
        ..Default::default()
    }
}

fn report(servers: Vec<ListedServerRow>) -> AccountAuditReport {
    AccountAuditReport {
        provider: "hetzner".into(),
        server_list_complete: true,
        servers_listed: true,
        leftovers_complete: true,
        pricing_complete: true,
        currency: "EUR".into(),
        servers,
        ..Default::default()
    }
}

fn facts(status: &str, server_id: &str) -> RowFacts {
    RowFacts {
        status: status.into(),
        nickname: format!("relay-{status}"),
        record_server_id: server_id.into(),
        has_extras: false,
    }
}

fn one(rows: &[ServerRow], id: &str) -> ServerRow {
    rows.iter().find(|r| r.id == id).cloned().unwrap_or_else(|| panic!("no {id}"))
}

fn deletable(r: &ServerRow) -> bool {
    r.can_delete
}

#[test]
fn rule_0_a_server_in_the_drafts_own_journal_is_this_setup() {
    let mut c = LocalClaims::default();
    c.draft_ids.insert("1".into());
    // The draft's journal wins over a record that names it too.
    c.by_record_id.insert("1".into(), 5);
    let rows: RowsById = [(9, facts("pre-provision", "")), (5, facts("provisioned", "1"))].into();
    let out = classify(&report(vec![srv("1", "")]), &c, &[], &rows, Some(9), false);
    let r = one(&out, "1");
    assert_eq!((r.place.as_str(), r.relay_id), (PLACE_THIS_SETUP, Some(9)));
    assert!(r.can_pick && !r.can_delete);
    // Without a draft (the Servers page) the record decides.
    let out = classify(&report(vec![srv("1", "")]), &c, &[], &rows, None, false);
    assert_eq!(one(&out, "1").place, PLACE_HERE);
}

#[test]
fn rules_1_and_2_a_record_id() {
    let mut c = LocalClaims::default();
    c.by_record_id.insert("10".into(), 1);
    c.by_record_id.insert("20".into(), 2);
    let rows: RowsById = [(1, facts("pre-provision", "10")), (2, facts("provisioned", "20"))].into();
    let out = classify(&report(vec![srv("10", ""), srv("20", "")]), &c, &[], &rows, None, false);
    let setup = one(&out, "10");
    assert_eq!((setup.place.as_str(), setup.relay_id), (PLACE_HERE_SETUP, Some(1)));
    assert!(!setup.can_pick && !setup.can_delete);
    let here = one(&out, "20");
    assert_eq!((here.place.as_str(), here.match_by.as_str()), (PLACE_HERE, "id"));
    assert_eq!(here.relay_name, "relay-provisioned");
    assert!(here.can_pick && !here.can_delete);
    assert_eq!(here.fresh_blocked, "");
}

#[test]
fn rules_3_and_4_a_journal_id() {
    let mut c = LocalClaims::default();
    c.by_journal_id.insert("30".into(), 3);
    c.by_journal_id.insert("40".into(), 4);
    c.by_journal_id.insert("50".into(), 5);
    c.locked_rows.insert(5);
    let rows: RowsById = [
        (3, facts("pre-provision", "")),
        (4, facts("provisioned", "41")),
        (5, facts("provisioned", "51")),
    ]
    .into();
    let out = classify(
        &report(vec![srv("30", ""), srv("40", ""), srv("50", "")]),
        &c,
        &[],
        &rows,
        None,
        false,
    );
    assert_eq!(one(&out, "30").place, PLACE_HERE_SETUP);
    let spare = one(&out, "40");
    assert_eq!((spare.place.as_str(), spare.relay_id), (PLACE_HERE_SPARE, Some(4)));
    assert!(!spare.can_pick && !spare.can_delete);
    assert_eq!(one(&out, "50").place, PLACE_HERE_SETUP, "a locked journal is a setup running");
}

#[test]
fn rule_5_an_address_match() {
    let mut c = LocalClaims::default();
    c.by_ip.insert("203.0.113.7".into(), 2);
    c.by_ip.insert("203.0.113.8".into(), 3);
    let rows: RowsById = [(2, facts("provisioned", "20")), (3, facts("pre-provision", ""))].into();
    let out = classify(
        &report(vec![srv("99", "203.0.113.7"), srv("98", "203.0.113.8")]),
        &c,
        &[],
        &rows,
        None,
        false,
    );
    let r = one(&out, "99");
    assert_eq!((r.place.as_str(), r.match_by.as_str(), r.fresh_blocked.as_str()), (PLACE_HERE, "address", "address"));
    assert!(r.can_pick && !r.can_delete);
    assert_eq!(one(&out, "98").place, PLACE_HERE_SETUP);
}

#[test]
fn rules_6_and_7_a_relay_label_claim() {
    let c = LocalClaims::default();
    let rows: RowsById = [
        (1, facts("provisioned", "")),
        (2, facts("provisioned", "222")),
        (3, facts("pre-provision", "")),
    ]
    .into();
    let claimed = |id: &str, idx: usize| ListedServerRow {
        claim: Some(ServerClaimRow { by: "relay".into(), record_index: idx }),
        daal_marked: true,
        ..srv(id, "")
    };
    let out = classify(
        &report(vec![claimed("60", 0), claimed("70", 1), claimed("80", 2), claimed("90", 7)]),
        &c,
        &[1, 2, 3],
        &rows,
        None,
        false,
    );
    assert_eq!(one(&out, "60").place, PLACE_HERE_SETUP, "relay's record names no server");
    let spare = one(&out, "70");
    assert_eq!((spare.place.as_str(), spare.relay_id, spare.match_by.as_str()), (PLACE_SPARE, Some(2), "relay"));
    assert!(spare.can_delete && spare.can_pick);
    assert_eq!(one(&out, "80").place, PLACE_HERE_SETUP);
    // A claim by a record no live row stands behind is no claim.
    assert_eq!(one(&out, "90").place, PLACE_DAAL_ELSEWHERE);
}

#[test]
fn rules_8_to_10_not_on_this_phone() {
    let c = LocalClaims::default();
    let rows = RowsById::new();
    let out = classify(
        &report(vec![
            ListedServerRow { status: "deleting".into(), daal_marked: true, ..srv("1", "") },
            ListedServerRow { daal_marked: true, ..srv("2", "") },
            ListedServerRow { daal_uses: "daal-fsn1-00".into(), ..srv("3", "") },
            ListedServerRow { derived_name: true, ..srv("4", "") },
            srv("5", ""),
        ]),
        &c,
        &[],
        &rows,
        None,
        false,
    );
    let d = one(&out, "1");
    assert_eq!(d.place, PLACE_DELETING);
    assert!(!d.can_delete && !d.can_pick);
    for id in ["2", "3", "4"] {
        let r = one(&out, id);
        assert_eq!(r.place, PLACE_DAAL_ELSEWHERE, "{id}");
        assert!(r.can_delete && r.can_pick, "{id}");
    }
    let bare = one(&out, "5");
    assert_eq!(bare.place, PLACE_NOT_DAAL);
    assert!(bare.can_delete && bare.can_pick);
    assert_eq!(bare.created_unix, 1_795_082_531);
}

#[test]
fn an_incomplete_list_or_a_running_change_deletes_nothing() {
    let c = LocalClaims::default();
    let rows = RowsById::new();
    let mut r = report(vec![srv("5", ""), ListedServerRow { daal_marked: true, ..srv("6", "") }]);
    r.server_list_complete = false;
    assert!(!classify(&r, &c, &[], &rows, None, false).iter().any(deletable));
    let r = report(vec![srv("5", ""), ListedServerRow { daal_marked: true, ..srv("6", "") }]);
    let busy = classify(&r, &c, &[], &rows, None, true);
    assert!(!busy.iter().any(deletable));
    assert!(busy.iter().all(|s| s.can_pick), "busy blocks deletes, not the wizard's pick");
}

#[test]
fn protection_and_vultr() {
    let c = LocalClaims::default();
    let rows = RowsById::new();
    let r = report(vec![
        ListedServerRow { delete_protected: true, ..srv("1", "") },
        ListedServerRow { rebuild_protected: true, ..srv("2", "") },
        ListedServerRow {
            primary_ipv4_id: "777".into(),
            primary_ipv4_auto_delete: false,
            ..srv("3", "")
        },
    ]);
    let out = classify(&r, &c, &[], &rows, None, false);
    let p = one(&out, "1");
    assert!(p.delete_protected && !p.can_delete && p.can_pick);
    let q = one(&out, "2");
    assert!(q.can_delete && !q.can_pick);
    assert!(one(&out, "3").primary_ip_left_risk);
    let mut v = report(vec![srv("4", "")]);
    v.provider = "vultr".into();
    let out = classify(&v, &c, &[], &rows, None, false);
    let r = one(&out, "4");
    assert!(r.can_delete && !r.can_pick, "Vultr servers cannot be built on");
}

#[test]
fn fresh_blocked_for_address_extras_and_status() {
    let mut c = LocalClaims::default();
    c.by_record_id.insert("1".into(), 1);
    c.by_record_id.insert("2".into(), 2);
    c.by_ip.insert("203.0.113.9".into(), 1);
    let rows: RowsById = [
        (1, facts("provisioned", "1")),
        (2, facts("rebuild_failed", "2")),
        (3, RowFacts { has_extras: true, ..facts("provisioned", "3") }),
    ]
    .into();
    c.by_record_id.insert("3".into(), 3);
    let out = classify(
        &report(vec![srv("1", ""), srv("2", ""), srv("3", ""), srv("4", "203.0.113.9")]),
        &c,
        &[],
        &rows,
        None,
        false,
    );
    assert_eq!(one(&out, "1").fresh_blocked, "");
    assert_eq!(one(&out, "2").fresh_blocked, "status");
    assert_eq!(one(&out, "3").fresh_blocked, "extras");
    assert_eq!(one(&out, "4").fresh_blocked, "address");
}

#[test]
fn an_old_helper_applies_only_the_local_rules() {
    let mut c = LocalClaims::default();
    c.by_record_id.insert("1".into(), 1);
    let rows: RowsById = [(1, facts("provisioned", "1"))].into();
    let mut r = report(vec![srv("1", ""), ListedServerRow { daal_marked: true, ..srv("2", "") }]);
    r.servers_listed = false;
    let out = classify(&r, &c, &[], &rows, None, false);
    assert_eq!(one(&out, "1").place, PLACE_HERE);
    let u = one(&out, "2");
    assert_eq!(u.place, PLACE_UNKNOWN);
    assert!(u.can_pick && !u.can_delete);
}

#[test]
fn leftovers_are_placed_and_never_deletable_here() {
    let mut c = LocalClaims::default();
    c.fips_here.insert("88".into());
    c.by_ip.insert("198.51.100.4".into(), 1);
    let l = |kind: &str, id: &str, addr: &str, marked: bool| ListedLeftoverRow {
        kind: kind.into(),
        id: id.into(),
        address: addr.into(),
        daal_marked: marked,
        monthly_cents: Some(60),
        price_known: true,
        ..Default::default()
    };
    let out = classify_leftovers(
        &[
            l("floating-ip", "88", "", true),
            l("primary-ip", "99", "198.51.100.4", false),
            l("floating-ip", "89", "", true),
            l("volume", "31", "", false),
        ],
        &c,
    );
    let places: Vec<&str> = out.iter().map(|x| x.place.as_str()).collect();
    assert_eq!(places, vec![PLACE_HERE, PLACE_HERE, PLACE_DAAL_ELSEWHERE, PLACE_NOT_DAAL]);
    assert!(!out.iter().any(|x| x.can_delete));
}

// ---- totals and the signature --------------------------------------

fn row(place: &str, cents: Option<i64>, known: bool) -> ServerRow {
    ServerRow {
        id: format!("{place}-{cents:?}"),
        place: place.into(),
        monthly_cents: cents,
        price_known: known,
        ..Default::default()
    }
}

#[test]
fn totals_per_account_with_unknowns_and_addons() {
    let servers = vec![
        row(PLACE_HERE, Some(500), true),
        row(PLACE_NOT_DAAL, Some(400), true),
        row(PLACE_DAAL_ELSEWHERE, None, false),
        row(PLACE_SPARE, Some(300), false),
        row(PLACE_UNKNOWN, Some(100), true),
    ];
    let leftovers = vec![
        LeftoverRow { monthly_cents: Some(60), price_known: true, ..Default::default() },
        LeftoverRow { monthly_cents: None, ..Default::default() },
        LeftoverRow { monthly_cents: Some(357), price_known: true, addon: true, ..Default::default() },
    ];
    let t = totals("EUR", &servers, &leftovers);
    assert_eq!(t.currency, "EUR");
    assert_eq!(t.all_cents, 500 + 400 + 300 + 100 + 60, "the standby is its relay's cost");
    assert_eq!(t.all_unknown, 3);
    assert_eq!((t.not_here_count, t.not_here_cents, t.not_here_unknown), (3, 700, 2));
    let usd = totals("USD", &[row(PLACE_NOT_DAAL, Some(600), true)], &[]);
    assert_eq!((usd.currency.as_str(), usd.not_here_cents), ("USD", 600));
}

fn account(provider: &str, complete: bool, ids: &[(&str, &str)]) -> ServersAccount {
    ServersAccount {
        account_key: format!("{provider}:acct"),
        provider: provider.into(),
        complete,
        servers_listed: true,
        servers: ids
            .iter()
            .map(|(id, place)| ServerRow { id: (*id).into(), place: (*place).into(), ..Default::default() })
            .collect(),
        ..Default::default()
    }
}

#[test]
fn the_signature_names_only_servers_not_here_and_only_when_every_account_is_whole() {
    let a = account("hetzner", true, &[("1", PLACE_HERE), ("2", PLACE_NOT_DAAL)]);
    let b = account("vultr", true, &[("x", PLACE_DAAL_ELSEWHERE)]);
    let sig = not_here_sig(&[a.clone(), b.clone()]);
    assert_eq!(sig.len(), 64);
    // Order does not matter; a server here does not change it.
    let mut a2 = a.clone();
    a2.servers.reverse();
    a2.servers.push(ServerRow { id: "3".into(), place: PLACE_HERE_SPARE.into(), ..Default::default() });
    assert_eq!(not_here_sig(&[b.clone(), a2]), sig);
    // A new server not here changes it.
    let mut a3 = a.clone();
    a3.servers.push(ServerRow { id: "4".into(), place: PLACE_NOT_DAAL.into(), ..Default::default() });
    assert_ne!(not_here_sig(&[a3, b.clone()]), sig);
    // Any account incomplete, errored or old: nothing feeds the reminder.
    assert_eq!(not_here_sig(&[a.clone(), account("vultr", false, &[])]), "");
    let mut err = b.clone();
    err.error_code = "offline".into();
    assert_eq!(not_here_sig(&[a.clone(), err]), "");
    let mut old = b;
    old.servers_listed = false;
    assert_eq!(not_here_sig(&[a, old]), "");
    assert_eq!(not_here_sig(&[]), "");
}

// ---- reading the accounts -------------------------------------------

const ACCOUNT_TOKEN: &str = "hcloud_ACCOUNT_do_not_leak_0001";
const RELAY_TOKEN: &str = "hcloud_RELAY_do_not_leak_0002";

struct Fx {
    ctx: WizardCtx,
    mock: Arc<MockRunner>,
    _dir: tempfile::TempDir,
}

fn record(server_id: &str, ip: &str) -> String {
    serde_json::json!({
        "provider":"hetzner","server_id":server_id,"region":"fsn1",
        "server_type":"cx22","public_ip":ip,
        "toolbox_profile":"iran-default",
        "enabled_families":["vless-reality"],
        "publisher_pub_key":"ABEiM0RVZneImaq7zN3u/wARIjNEVWZ3iJmqu8zd7v8=",
        "mgmt_port":42424,
        "mgmt_tls_fingerprint":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
        "candidates":[{"family":"vless-reality"}],
        "provisioned_at":"2026-11-19T10:00:00Z",
        "freshness_url":""
    })
    .to_string()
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
        .with_provision_record(record("123", "203.0.113.7")),
    );
    let cli: Arc<dyn CliRunner> = mock.clone();
    let clock = Arc::new(AtomicI64::new(1_800_000_000));
    let custody: Arc<dyn DeviceCustody> = Arc::new(FileCustody::static_test(dir.path()).unwrap());
    let ctx = WizardCtx {
        db: Arc::new(OperatorDb::open_in_memory().unwrap()),
        keystore: Arc::new(Keystore::new_in_memory(dir.path())),
        journal_dir: dir.path().join("journal"),
        staging_dir,
        cli,
        clock: Arc::new(move || clock.load(Ordering::SeqCst)),
        custody,
    };
    Fx { ctx, mock, _dir: dir }
}

fn draft(f: &Fx, token: &str) -> i64 {
    let id = store_cloud_token(&f.ctx, "hetzner", token, None).unwrap();
    select_profile(&f.ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()]).unwrap();
    publisher_keygen(&f.ctx, id).unwrap();
    set_helper_ip(&f.ctx, id, "198.51.100.1", "manual").unwrap();
    id
}

/// A relay whose setup finished on server 123 at 203.0.113.7.
fn live(f: &Fx, token: &str) -> i64 {
    let id = draft(f, token);
    provision_run(&f.ctx, id, "", &mut |_| {}).unwrap();
    id
}

fn canned(f: &Fx, r: AccountAuditReport) {
    *f.mock.account_audit_result.lock().unwrap() = Some(r);
}

#[test]
fn an_accounts_page_key_with_no_relay_is_one_account() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let accts = gather_accounts(&f.ctx).unwrap();
    assert_eq!(accts.len(), 1);
    assert_eq!((accts[0].account_key.as_str(), accts[0].source.as_str()), ("hetzner:acct", SOURCE_ACCOUNTS_PAGE));
    assert!(accts[0].relay_ids.is_empty());
    canned(&f, report(vec![srv("555", "198.51.100.50")]));
    let o = servers_overview(&f.ctx).unwrap();
    assert_eq!(o.accounts.len(), 1);
    let a = &o.accounts[0];
    assert!(a.complete && a.servers_listed && a.error_code.is_empty());
    assert_eq!(a.servers[0].place, PLACE_NOT_DAAL);
    assert!(a.servers[0].can_delete);
    assert_eq!((a.totals.not_here_count, a.totals.not_here_cents), (1, 519));
    assert_eq!(o.not_here_sig.len(), 64);
    assert_eq!(*f.mock.account_audit_with_servers.lock().unwrap(), vec![true]);
    // Records go to the helper as files; the key never leaves custody
    // except through the bridge.
    let json = serde_json::to_string(&o).unwrap();
    assert!(!json.contains(ACCOUNT_TOKEN));
}

#[test]
fn the_same_key_as_a_relay_is_one_account_and_another_key_is_another() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, RELAY_TOKEN);
    let accts = gather_accounts(&f.ctx).unwrap();
    let keys: Vec<(String, Vec<i64>)> = accts.iter().map(|x| (x.account_key.clone(), x.relay_ids.clone())).collect();
    assert_eq!(
        keys,
        vec![("hetzner:acct".to_string(), vec![a]), (format!("hetzner:r{b}"), vec![b])]
    );
}

#[test]
fn two_keys_that_see_the_same_servers_are_merged_under_the_accounts_key() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, RELAY_TOKEN);
    canned(&f, report(vec![srv("123", "203.0.113.7"), srv("555", "198.51.100.50")]));
    let o = servers_overview(&f.ctx).unwrap();
    assert_eq!(*f.mock.account_audit_calls.lock().unwrap(), 2, "one read per key");
    assert_eq!(o.accounts.len(), 1);
    let m = &o.accounts[0];
    assert_eq!((m.account_key.as_str(), m.relay_ids.clone()), ("hetzner:acct", vec![a]));
    assert_eq!(m.servers.len(), 2, "each server once");
    assert!(m.details.iter().any(|d| d == "two keys open this account"));
    let here = one(&m.servers, "123");
    assert_eq!((here.place.as_str(), here.relay_id), (PLACE_HERE, Some(a)));
    assert!(!here.can_delete);
}

#[test]
fn a_company_without_a_server_list_is_cannot_list_with_no_call() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "digitalocean", "dop_v1_do_not_leak").unwrap();
    let o = servers_overview(&f.ctx).unwrap();
    assert_eq!(o.accounts.len(), 1);
    assert_eq!(o.accounts[0].error_code, "cannot_list");
    assert!(!o.accounts[0].complete);
    assert_eq!(*f.mock.account_audit_calls.lock().unwrap(), 0);
    assert_eq!(o.not_here_sig, "");
}

#[test]
fn a_locked_custody_fails_the_whole_read() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    // The same key store behind a session passphrase not yet unlocked.
    let mut locked = f.ctx.clone();
    locked.custody = Arc::new(FileCustody::session_passphrase(f._dir.path()).unwrap());
    let e = servers_overview(&locked).unwrap_err();
    assert!(e.to_string().starts_with("E_CUSTODY_LOCKED"), "{e}");
    assert_eq!(*f.mock.account_audit_calls.lock().unwrap(), 0);
}

#[test]
fn a_failed_read_is_an_error_row_never_zero_servers() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    *f.mock.account_audit_error.lock().unwrap() = Some((1, "hcloud: 401 unauthorized".into()));
    let o = servers_overview(&f.ctx).unwrap();
    let a = &o.accounts[0];
    assert_eq!(a.error_code, "token_rejected");
    assert!(!a.complete && a.servers.is_empty());
    assert_eq!(o.not_here_sig, "");
}

#[test]
fn an_old_helper_lists_names_without_prices_or_deletes() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    canned(
        &f,
        AccountAuditReport { provider: "hetzner".into(), server_list_complete: true, ..Default::default() },
    );
    let es = |id: &str, ip: &str| ExistingServer {
        id: id.into(),
        name: format!("srv-{id}"),
        status: "running".into(),
        server_type: "cx22".into(),
        region: "fsn1".into(),
        public_ip: ip.into(),
        public_ipv6: String::new(),
    };
    *f.mock.list_servers_result.lock().unwrap() =
        Some(Ok(vec![es("123", "203.0.113.7"), es("555", "198.51.100.50")]));
    let o = servers_overview(&f.ctx).unwrap();
    let acc = &o.accounts[0];
    assert!(!acc.servers_listed);
    assert!(acc.details.iter().any(|d| d == "deploy_too_old"));
    assert_eq!(one(&acc.servers, "123").relay_id, Some(a));
    let u = one(&acc.servers, "555");
    assert_eq!(u.place, PLACE_UNKNOWN);
    assert!(!acc.servers.iter().any(|s| s.can_delete));
    assert_eq!(o.not_here_sig, "");
}

#[test]
fn a_change_running_on_the_provider_deletes_nothing() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    canned(&f, report(vec![srv("555", "198.51.100.50")]));
    let ctx2 = f.ctx.clone();
    let (held_tx, held_rx) = std::sync::mpsc::channel();
    let (done_tx, done_rx) = std::sync::mpsc::channel::<()>();
    let t = std::thread::spawn(move || {
        let _g = crate::relay_lock::hold(&ctx2, a);
        held_tx.send(()).unwrap();
        done_rx.recv().unwrap();
    });
    held_rx.recv().unwrap();
    let o = servers_overview(&f.ctx).unwrap();
    done_tx.send(()).unwrap();
    t.join().unwrap();
    let acc = &o.accounts[0];
    assert!(acc.busy);
    assert!(!acc.servers.iter().any(|s| s.can_delete));
    // Released: deletable again.
    let o = servers_overview(&f.ctx).unwrap();
    assert!(!o.accounts[0].busy && o.accounts[0].servers[0].can_delete);
}

#[test]
fn a_decommissioned_relay_claims_nothing() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    f.ctx.db.mark_decommissioned_with_unreleased(a, 1_800_000_100, &[]).unwrap();
    let c = local_claims(&f.ctx, "hetzner", None).unwrap();
    assert!(c.by_record_id.is_empty() && c.by_ip.is_empty(), "{c:?}");
    assert_eq!(c.row_ids, vec![b]);
}

#[test]
fn local_claims_read_records_journals_and_addresses() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let d = draft(&f, ACCOUNT_TOKEN);
    // A live relay with a second address, a reserved address and a
    // leftover in its journal.
    let mut rec: serde_json::Value = serde_json::from_str(&record("123", "203.0.113.7")).unwrap();
    rec["server_ipv4"] = "203.0.113.70".into();
    rec["floating_ip_id"] = "888".into();
    rec["standby"] = serde_json::json!({"floating_ip_id":"889","ip":"198.51.100.9"});
    f.ctx.db.update_record_json(a, &rec.to_string()).unwrap();
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, a).unwrap();
    std::fs::write(
        &jp,
        r#"{"v":1,"ev":"begin","mode":"create","existing_server_id":""}
{"v":1,"ev":"created","kind":"server","id":"456","name":"daal-fsn1-00","public_ip":"203.0.113.9"}
"#,
    )
    .unwrap();
    let dj = crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap();
    std::fs::write(
        &dj,
        r#"{"v":1,"ev":"begin","mode":"rebuild_yours","existing_server_id":"777"}
"#,
    )
    .unwrap();
    let c = local_claims(&f.ctx, "hetzner", Some(d)).unwrap();
    assert_eq!(c.by_record_id.get("123"), Some(&a));
    assert_eq!(c.by_journal_id.get("456"), Some(&a));
    assert_eq!(c.by_ip.get("203.0.113.70"), Some(&a));
    assert!(c.fips_here.contains("888") && c.fips_here.contains("889"));
    assert!(c.journal_ips.contains("203.0.113.9"));
    assert!(c.draft_ids.contains("777"));
    assert!(!c.by_journal_id.contains_key("777"), "the draft only names its own");
    assert!(!c.journal_locked);
    // Another provider sees none of it.
    assert_eq!(local_claims(&f.ctx, "vultr", None).unwrap(), LocalClaims::default());
}

#[test]
fn free_leftovers_and_orphan_floating_ips_come_from_the_same_report() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let mut r = report(vec![srv("555", "")]);
    r.resources = vec![
        serde_json::from_value(serde_json::json!({"kind":"server","id":"555","verdict":"unclaimed","relay":"daal-x","billing":true})).unwrap(),
        serde_json::from_value(serde_json::json!({"kind":"ssh-key","id":"9","verdict":"orphan","reclaimable":true,"relay":"daal-x"})).unwrap(),
        serde_json::from_value(serde_json::json!({"kind":"floating-ip","id":"889","verdict":"orphan","reclaimable":true,"billing":true,"relay":"daal-x"})).unwrap(),
    ];
    r.leftovers = vec![ListedLeftoverRow {
        kind: "floating-ip".into(),
        id: "889".into(),
        daal_marked: true,
        monthly_cents: Some(357),
        price_known: true,
        ..Default::default()
    }];
    canned(&f, r);
    let o = servers_overview(&f.ctx).unwrap();
    let a = &o.accounts[0];
    let kinds: Vec<&str> = a.free_leftovers.iter().map(|i: &AccountItem| i.kind.as_str()).collect();
    assert_eq!(kinds, vec!["ssh-key"], "servers come only from the server list");
    assert!(a.free_leftovers[0].can_delete);
    let fip = &a.leftovers[0];
    assert!(fip.can_delete && fip.item_kind == "floating-ip" && fip.place == PLACE_DAAL_ELSEWHERE);
    assert_eq!(a.totals.all_cents, 519 + 357);
}

// ---- the provision guard (§5.3) -------------------------------------

#[test]
fn provision_run_refuses_a_server_another_relay_here_uses() {
    let f = fx();
    let _a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let before = f.mock.provision_existing_ids.lock().unwrap().len();
    let e = provision_run(&f.ctx, b, "123", &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_SERVER_IN_USE_HERE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before, "nothing ran");
    assert_eq!(*f.mock.list_servers_calls.lock().unwrap(), 0, "an id match needs no lookup");
    assert_eq!(f.ctx.db.get(b).unwrap().status, "pre-provision");
}

#[test]
fn provision_run_refuses_a_server_at_another_relays_address() {
    let f = fx();
    let _a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(vec![ExistingServer {
        id: "999".into(),
        name: "x".into(),
        status: "running".into(),
        server_type: "cx22".into(),
        region: "fsn1".into(),
        public_ip: "203.0.113.7".into(),
        public_ipv6: String::new(),
    }]));
    let before = f.mock.provision_existing_ids.lock().unwrap().len();
    let e = provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_SERVER_IN_USE_HERE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
    // A failed lookup refuses too: this guards a wipe.
    *f.mock.list_servers_result.lock().unwrap() = Some(Err("hcloud: timeout".into()));
    assert!(provision_run(&f.ctx, b, "999", &mut |_| {}).is_err());
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
}

#[test]
fn a_take_over_naming_a_relay_that_does_not_use_the_server_is_stale() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let before = f.mock.provision_existing_ids.lock().unwrap().len();
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(vec![]));
    let e = provision_run_with(&f.ctx, b, "555", Some(a), &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_STALE"), "{e}");
    let e = provision_run_with(&f.ctx, b, "", Some(a), &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_STALE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
}

#[test]
fn a_server_nobody_here_uses_is_built_on() {
    let f = fx();
    let _a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(vec![]));
    provision_run(&f.ctx, b, "555", &mut |_| {}).unwrap();
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().last().map(String::as_str), Some("555"));
}

#[test]
fn the_wizard_list_labels_every_server_for_the_draft() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, b).unwrap();
    std::fs::write(
        &jp,
        r#"{"v":1,"ev":"begin","mode":"rebuild_yours","existing_server_id":"777"}
"#,
    )
    .unwrap();
    canned(&f, report(vec![srv("123", "203.0.113.7"), srv("777", ""), srv("555", "")]));
    let es = list_existing_servers(&f.ctx, b).unwrap();
    assert!(es.reuse_supported && es.complete);
    assert_eq!(es.servers.len(), 3, "every server, none hidden");
    assert_eq!(one(&es.servers, "123").relay_id, Some(a));
    assert_eq!(one(&es.servers, "777").place, PLACE_THIS_SETUP);
    assert_eq!(one(&es.servers, "555").place, PLACE_NOT_DAAL);
    // A failed read is an error, never an empty list.
    *f.mock.account_audit_error.lock().unwrap() = Some((1, "hcloud: 503".into()));
    assert!(list_existing_servers(&f.ctx, b).is_err());
}
