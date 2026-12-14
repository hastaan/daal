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
    c.by_ip_unnamed.insert("203.0.113.8".into(), 3);
    let rows: RowsById = [(2, facts("provisioned", "20")), (3, facts("pre-provision", ""))].into();
    let out = classify(
        &report(vec![
            ListedServerRow { daal_marked: true, ..srv("99", "203.0.113.7") },
            srv("98", "203.0.113.8"),
        ]),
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

/// The 2026-12-14 phone walk. Relay RT-FTT's record names server
/// 180429147, deleted at Hetzner the day before; a plain server
/// "plain-c" rented today got its old IPv4. An address alone is no
/// claim when the record names a server of its own: plain-c is not on
/// this phone, carries none of RT-FTT's cost, and may be deleted.
#[test]
fn rule_5_a_recycled_address_is_not_a_claim() {
    let mut c = LocalClaims::default();
    c.by_record_id.insert("180429147".into(), 2);
    c.by_ip.insert("203.0.113.7".into(), 2);
    let rows: RowsById = [(2, facts("provisioned", "180429147"))].into();
    let plain_c = ListedServerRow { name: "plain-c".into(), ..srv("180789461", "203.0.113.7") };
    let out = classify(&report(vec![plain_c.clone()]), &c, &[], &rows, None, false);
    let r = one(&out, "180789461");
    assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_NOT_DAAL, None, ""));
    assert!(r.can_delete && r.can_pick, "{r:?}");

    // Each Daal mark, or an address kept from before the server, keeps
    // the claim: that server may be the relay's.
    for (what, s) in [
        ("both labels", ListedServerRow { daal_marked: true, ..plain_c.clone() }),
        ("daal-uses", ListedServerRow { daal_uses: "daal-fsn1-0011223344556677".into(), ..plain_c.clone() }),
        ("derived name", ListedServerRow { derived_name: true, ..plain_c.clone() }),
        ("kept address", ListedServerRow { ipv4_kept: true, ..plain_c.clone() }),
    ] {
        let out = classify(&report(vec![s]), &c, &[], &rows, None, false);
        let r = one(&out, "180789461");
        assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_HERE, Some(2), "address"), "{what}");
        assert!(!r.can_delete, "{what}");
    }

    // A record that names no server claims by address, marks or not.
    let mut c = LocalClaims::default();
    c.by_ip.insert("203.0.113.7".into(), 2);
    c.by_ip_unnamed.insert("203.0.113.7".into(), 2);
    let rows: RowsById = [(2, facts("provisioned", ""))].into();
    let out = classify(&report(vec![plain_c]), &c, &[], &rows, None, false);
    let r = one(&out, "180789461");
    assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_HERE, Some(2), "address"));
    assert!(!r.can_delete);
}

/// A Daal mark lets a record's address claim a server only when it
/// names that record's relay. A server built from another device on the
/// same account (labelled, or named, for relay R9) that got RT-FTT's
/// old IPv4 is R9's: "made by Daal elsewhere", deletable, none of
/// RT-FTT's cost.
#[test]
fn rule_5_a_mark_for_another_relay_is_not_a_claim() {
    const RT_FTT: &str = "daal-fsn1-0011223344556677";
    const R9: &str = "daal-fsn1-aaaaaaaaaaaaaaaa";
    let mut c = LocalClaims::default();
    c.by_record_id.insert("47".into(), 2);
    c.by_ip.insert("203.0.113.7".into(), 2);
    c.relay_of_row.insert(2, RT_FTT.into());
    let rows: RowsById = [(2, facts("provisioned", "47"))].into();
    let base = srv("90", "203.0.113.7");
    for (what, s) in [
        ("both labels", ListedServerRow { daal_marked: true, daal_relay: R9.into(), ..base.clone() }),
        ("daal-uses", ListedServerRow { daal_uses: R9.into(), ..base.clone() }),
        ("derived name", ListedServerRow { name: R9.into(), derived_name: true, ..base.clone() }),
        (
            "daal-uses for R9 under RT-FTT's name",
            ListedServerRow { name: RT_FTT.into(), derived_name: true, daal_uses: R9.into(), ..base.clone() },
        ),
    ] {
        let out = classify(&report(vec![s.clone()]), &c, &[], &rows, None, false);
        let r = one(&out, "90");
        assert_eq!((r.place.as_str(), r.relay_id), (PLACE_DAAL_ELSEWHERE, None), "{what}");
        assert!(r.can_delete, "{what}");
        // On an address kept from before it, it may still be RT-FTT's.
        let kept = ListedServerRow { ipv4_kept: true, ..s };
        let r = one(&classify(&report(vec![kept]), &c, &[], &rows, None, false), "90");
        assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_HERE, Some(2), "address"), "{what} kept");
    }
    // The record's own relay named: claimed.
    for (what, s) in [
        ("derived name", ListedServerRow { name: RT_FTT.into(), derived_name: true, ..base.clone() }),
        ("daal-uses", ListedServerRow { daal_uses: RT_FTT.into(), ..base.clone() }),
    ] {
        let r = one(&classify(&report(vec![s]), &c, &[], &rows, None, false), "90");
        assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_HERE, Some(2), "address"), "{what}");
    }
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
        &report(vec![
            claimed("60", 0),
            claimed("70", 1),
            claimed("80", 2),
            claimed("90", 7),
            srv("222", ""),
        ]),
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

/// Rule 7 needs the record's own server on the account. When it is gone
/// (a same-place rebuild on another device, a server replaced at the
/// hosting company), the server under the relay's name is most likely
/// its ONLY server: the relay's, never deletable, and Start fresh is
/// not offered (open the relay first).
#[test]
fn rule_7_a_relay_whose_recorded_server_is_gone_is_here_not_spare() {
    let c = LocalClaims::default();
    let rows: RowsById = [(2, facts("provisioned", "222"))].into();
    let s2 = ListedServerRow {
        claim: Some(ServerClaimRow { by: "relay".into(), record_index: 0 }),
        daal_marked: true,
        ..srv("70", "")
    };
    let out = classify(&report(vec![s2]), &c, &[2], &rows, None, false);
    let r = one(&out, "70");
    assert_eq!((r.place.as_str(), r.relay_id, r.match_by.as_str()), (PLACE_HERE, Some(2), "relay"));
    assert!(!r.can_delete, "the relay's only server is never deletable here: {r:?}");
    assert_eq!(r.fresh_blocked, "address", "Start fresh not offered: {r:?}");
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
        &report(vec![
            srv("1", ""),
            srv("2", ""),
            srv("3", ""),
            ListedServerRow { derived_name: true, ..srv("4", "203.0.113.9") },
        ]),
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
    c.by_ip.insert("203.0.113.7".into(), 1);
    let rows: RowsById = [(1, facts("provisioned", "1"))].into();
    let mut r = report(vec![
        srv("1", ""),
        ListedServerRow { daal_marked: true, ..srv("2", "") },
        srv("3", "203.0.113.7"),
    ]);
    r.servers_listed = false;
    let out = classify(&r, &c, &[], &rows, None, false);
    assert_eq!(one(&out, "1").place, PLACE_HERE);
    // An old helper gives no marks: an address still claims.
    assert_eq!(one(&out, "3").match_by, "address");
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
    assert_eq!(not_here_sig(&[a.clone(), old]), "");
    assert_eq!(not_here_sig(&[]), "");
    // A company Daal cannot list (a DigitalOcean key) is a fixed state,
    // not a partial read: it neither feeds nor blocks the reminder.
    let mut cannot = account("digitalocean", false, &[]);
    cannot.error_code = "cannot_list".into();
    assert_eq!(not_here_sig(&[a.clone(), cannot.clone()]), not_here_sig(&[a]));
    assert_eq!(not_here_sig(&[cannot]), "", "nothing read: nothing to say");
}

/// Two keys for one project with no server and no floating IP, but an
/// unassigned primary IPv4 and a volume: one account, each leftover
/// once (their ids are as global as server ids).
#[test]
fn two_keys_that_see_the_same_leftovers_are_one_account() {
    let left = |kind: &str, id: &str| LeftoverRow { kind: kind.into(), id: id.into(), ..Default::default() };
    let mut a = account("hetzner", true, &[]);
    a.source = SOURCE_ACCOUNTS_PAGE.into();
    a.leftovers = vec![left("primary-ip", "71"), left("volume", "81")];
    let mut b = account("hetzner", true, &[]);
    b.account_key = "hetzner:r4".into();
    b.source = "relay".into();
    b.relay_ids = vec![4];
    b.leftovers = vec![left("primary-ip", "71"), left("volume", "81")];
    let m = merge_accounts(vec![a, b]);
    assert_eq!(m.len(), 1, "{m:#?}");
    assert_eq!(m[0].leftovers.len(), 2, "each leftover once");
    assert_eq!(m[0].account_key, "hetzner:acct");
    // The same id under another kind is not the same thing.
    let mut c = account("hetzner", true, &[]);
    c.leftovers = vec![left("volume", "71")];
    let mut d = account("hetzner", true, &[]);
    d.account_key = "hetzner:r5".into();
    d.leftovers = vec![left("primary-ip", "71")];
    assert_eq!(merge_accounts(vec![c, d]).len(), 2);
}

/// Every call stages its own files: the Servers page and the reminder
/// reading at once never delete each other's records.
#[test]
fn staged_records_of_two_reads_at_once_do_not_collide() {
    let f = fx();
    let bodies = vec!["{}".to_string()];
    let a = crate::setup_recovery::StagedRecords::stage(&f.ctx, "servers-hetzner-acct", &bodies).unwrap();
    let b = crate::setup_recovery::StagedRecords::stage(&f.ctx, "servers-hetzner-acct", &bodies).unwrap();
    assert_ne!(a.paths, b.paths);
    let kept = b.paths.clone();
    drop(a);
    assert!(kept.iter().all(|p| p.exists()), "one read's cleanup removed the other's files");
    drop(b);
    assert!(kept.iter().all(|p| !p.exists()));
}

/// The helper's name for a relay's server (`derivedServerName`).
#[test]
fn derived_name_shape_matches_the_helper() {
    for p in ["hetzner", "vultr"] {
        assert!(looks_like_derived_name(p, "daal-fsn1-4141414141414141"), "{p}");
        for name in ["plain-c", "daal-fsn1-41414141", "daal-fsn1-414141414141414G", "x-fsn1-4141414141414141"] {
            assert!(!looks_like_derived_name(p, name), "{p} {name}");
        }
    }
    // Hetzner's `looksLikeDerivedRelayName` takes any region; Vultr's
    // `looksLikeDerivedRelayLabel` wants exactly three parts.
    assert!(looks_like_derived_name("hetzner", "daal-us-east-0011223344556677"));
    assert!(!looks_like_derived_name("vultr", "daal-us-east-0011223344556677"));
    assert!(!looks_like_derived_name("vultr", "daal--0011223344556677"));
}

#[test]
fn derived_server_name_matches_the_helper() {
    use base64::Engine as _;
    let key = base64::engine::general_purpose::STANDARD.encode([b'A'; 32]);
    let rec = serde_json::json!({"region":"fsn1","publisher_pub_key": key});
    assert_eq!(derived_server_name(&rec), "daal-fsn1-4141414141414141");
    assert_eq!(derived_server_name(&serde_json::json!({"region":"fsn1"})), "");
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
    assert!(c.by_ip_unnamed.is_empty(), "the record names server 123: {c:?}");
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
    // The relay's record names server 123, which is not on the list: a
    // plain server at its old address got a recycled IPv4 and is not the
    // relay's (§3.2 rule 5). It is built on.
    provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap();
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before + 1);
    // A server under ANOTHER relay's derived name (built from another
    // device on the account) at that address is that relay's: built on.
    let b = draft(&f, ACCOUNT_TOKEN);
    let before = f.mock.provision_existing_ids.lock().unwrap().len();
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(vec![ExistingServer {
        name: "daal-fsn1-aaaaaaaaaaaaaaaa".into(),
        ..es("999", "203.0.113.7")
    }]));
    provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap();
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before + 1);
    let b = draft(&f, ACCOUNT_TOKEN);
    let before = f.mock.provision_existing_ids.lock().unwrap().len();
    // A server under the relay's own derived name at that address may be
    // the relay's: refused.
    let rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(_a).unwrap().operator_record_json).unwrap();
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(vec![ExistingServer {
        name: derived_server_name(&rec),
        ..es("999", "203.0.113.7")
    }]));
    let e = provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_SERVER_IN_USE_HERE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
    // An address this phone keeps reserved for the relay is no recycled
    // one: a plain server on it is refused.
    f.ctx.db.set_unreleased_addresses(_a, &["203.0.113.7".to_string()]).unwrap();
    listed(&f, vec![es("999", "203.0.113.7")]);
    let e = provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_SERVER_IN_USE_HERE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
    f.ctx.db.set_unreleased_addresses(_a, &[]).unwrap();
    // A record that names no server claims its address whatever the
    // server is called.
    let mut rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(_a).unwrap().operator_record_json).unwrap();
    rec["server_id"] = "".into();
    f.ctx.db.update_record_json(_a, &rec.to_string()).unwrap();
    listed(&f, vec![es("999", "203.0.113.7")]);
    let e = provision_run(&f.ctx, b, "999", &mut |_| {}).unwrap_err();
    assert!(e.to_string().starts_with("E_SERVER_IN_USE_HERE"), "{e}");
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
    // A failed lookup refuses too: this guards a wipe.
    *f.mock.list_servers_result.lock().unwrap() = Some(Err("hcloud: timeout".into()));
    assert!(provision_run(&f.ctx, b, "999", &mut |_| {}).is_err());
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().len(), before);
}

/// Rule 6 at Build: a server under an unfinished setup's derived name is
/// that setup's, even when its journal lost the id. A build on it is
/// refused before anything runs.
#[test]
fn provision_run_refuses_a_server_under_an_unfinished_setups_name() {
    let f = fx();
    let d = draft(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(d).unwrap().operator_record_json).unwrap();
    let name = derived_server_name(&rec);
    assert!(!name.is_empty());
    let mut s = es("321", "198.51.100.77");
    s.name = name;
    listed(&f, vec![s]);
    let before = provisions(&f);
    let e = provision_run(&f.ctx, b, "321", &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_SERVER_IN_USE_HERE", "{e}");
    assert_eq!(provisions(&f), before, "nothing ran");
}

/// A relay whose recorded server is gone from the account: the server
/// under its name is most likely its only server now. Refused too.
#[test]
fn provision_run_refuses_the_only_server_of_a_relay_whose_record_is_stale() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN); // record: server 123
    let b = draft(&f, ACCOUNT_TOKEN);
    let rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(a).unwrap().operator_record_json).unwrap();
    let mut s = es("124", "198.51.100.78");
    s.name = derived_server_name(&rec);
    listed(&f, vec![s.clone()]);
    let before = provisions(&f);
    let e = provision_run(&f.ctx, b, "124", &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_SERVER_IN_USE_HERE", "{e}");
    // With the recorded server still on the account it is the relay's
    // second server, which may be built on (rule 7, "elsewhere").
    listed(&f, vec![s, es("123", "203.0.113.7")]);
    provision_run(&f.ctx, b, "124", &mut |_| {}).unwrap();
    assert_eq!(provisions(&f), before + 1);
}

/// A build on a server the person owns never runs beside a delete from
/// the Servers page.
#[test]
fn provision_run_on_an_owned_server_waits_for_a_server_delete() {
    let f = fx();
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![]);
    let gate = delete_gate(&f.ctx).expect("gate");
    let before = provisions(&f);
    let e = provision_run(&f.ctx, b, "555", &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_BUSY", "{e}");
    assert_eq!(provisions(&f), before);
    drop(gate);
    provision_run(&f.ctx, b, "555", &mut |_| {}).unwrap();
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
    assert_eq!(es.currency, "EUR", "the rows say which currency their prices are in");
    assert_eq!(es.servers.len(), 3, "every server, none hidden");
    assert_eq!(one(&es.servers, "123").relay_id, Some(a));
    assert_eq!(one(&es.servers, "777").place, PLACE_THIS_SETUP);
    assert_eq!(one(&es.servers, "555").place, PLACE_NOT_DAAL);
    // A failed read is an error, never an empty list.
    *f.mock.account_audit_error.lock().unwrap() = Some((1, "hcloud: 503".into()));
    assert!(list_existing_servers(&f.ctx, b).is_err());
}

// ---- "Start fresh": the take-over (§5.4) ----------------------------

fn es(id: &str, ip: &str) -> ExistingServer {
    ExistingServer {
        id: id.into(),
        name: format!("srv-{id}"),
        status: "running".into(),
        server_type: "cx22".into(),
        region: "fsn1".into(),
        public_ip: ip.into(),
        public_ipv6: String::new(),
    }
}

fn listed(f: &Fx, servers: Vec<ExistingServer>) {
    *f.mock.list_servers_result.lock().unwrap() = Some(Ok(servers));
}

fn code_of(e: &WizardError) -> String {
    e.to_string().split(':').next().unwrap_or("").to_string()
}

fn provisions(f: &Fx) -> usize {
    f.mock.provision_existing_ids.lock().unwrap().len()
}

/// Nothing changed: X is still here, and the draft claims nothing.
fn assert_untouched(f: &Fx, x: i64, draft: i64, provisions_before: usize) {
    assert_eq!(f.ctx.db.get(x).unwrap().status, "provisioned", "relay {x} is kept");
    assert_eq!(provisions(f), provisions_before, "nothing ran");
    let claimed = crate::provision_journal::read(&f.ctx.journal_dir, draft)
        .and_then(|j| j.last_begin)
        .map(|b| b.existing_server_id)
        .unwrap_or_default();
    assert_eq!(claimed, "", "the draft claims nothing");
}

#[test]
fn take_over_forgets_x_and_provisions_with_existing_id() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let a_alias = f.ctx.db.get(a).unwrap().cloud_token_keystore_alias;
    listed(&f, vec![es("123", "203.0.113.7")]);
    provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap();
    // X is gone from this phone, with its key and journal.
    assert!(f.ctx.db.get(a).is_err(), "relay {a} is forgotten");
    assert!(f.ctx.custody.get(&a_alias).is_err(), "and its key");
    assert!(!crate::provision_journal::journal_path(&f.ctx.journal_dir, a).exists());
    // The setup ran on X's server, and the claim was in its journal
    // before the helper started.
    assert_eq!(f.mock.provision_existing_ids.lock().unwrap().last().map(String::as_str), Some("123"));
    let seen = f.mock.provision_journal_seen.lock().unwrap().last().cloned().unwrap();
    let j = crate::provision_journal::summarize(&seen);
    let begin = j.last_begin.unwrap();
    assert_eq!((begin.existing_server_id.as_str(), begin.mode.as_str()), ("123", "rebuild_yours"));
    assert!(seen.contains("\"by\":\"app\""), "{seen}");
    assert_eq!(f.ctx.db.get(b).unwrap().status, "provisioned");
    // The new relay is the server's only owner here.
    let c = local_claims(&f.ctx, "hetzner", None).unwrap();
    assert_eq!(c.by_record_id.get("123"), Some(&b));
}

#[test]
fn take_over_refuses_when_locked() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![es("123", "203.0.113.7")]);
    let before = provisions(&f);
    let ctx2 = f.ctx.clone();
    let (held_tx, held_rx) = std::sync::mpsc::channel();
    let (done_tx, done_rx) = std::sync::mpsc::channel::<()>();
    let t = std::thread::spawn(move || {
        let _g = crate::relay_lock::hold(&ctx2, a);
        held_tx.send(()).unwrap();
        done_rx.recv().unwrap();
    });
    held_rx.recv().unwrap();
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    done_tx.send(()).unwrap();
    t.join().unwrap();
    assert_eq!(code_of(&e), "E_BUSY", "{e}");
    assert_untouched(&f, a, b, before);
}

#[cfg(unix)]
#[test]
#[allow(clippy::incompatible_msrv)]
fn take_over_refuses_when_journal_locked() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![es("123", "203.0.113.7")]);
    let before = provisions(&f);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, a).unwrap();
    std::fs::write(&jp, "").unwrap();
    let holder = std::fs::OpenOptions::new().append(true).open(&jp).unwrap();
    holder.lock().unwrap();
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    drop(holder);
    assert_eq!(code_of(&e), "E_SETUP_RUNNING", "{e}");
    assert_untouched(&f, a, b, before);
}

#[test]
fn take_over_refuses_when_stale() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    let before = provisions(&f);
    // X's record names 123; 456 is only in its journal: never taken over.
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, a).unwrap();
    std::fs::write(
        &jp,
        r#"{"v":1,"ev":"begin","mode":"create","existing_server_id":""}
{"v":1,"ev":"created","kind":"server","id":"456","name":"daal-fsn1-00","public_ip":"203.0.113.9"}
"#,
    )
    .unwrap();
    listed(&f, vec![es("123", "203.0.113.7"), es("456", "203.0.113.9")]);
    let e = provision_run_with(&f.ctx, b, "456", Some(a), &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    assert_untouched(&f, a, b, before);
    std::fs::remove_file(&jp).unwrap();
    // The server is not on the account any more (a fresh read).
    listed(&f, vec![]);
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    assert_untouched(&f, a, b, before);
    // Being deleted is the same.
    listed(&f, vec![ExistingServer { status: "deleting".into(), ..es("123", "203.0.113.7") }]);
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    // A failed read changes nothing either.
    *f.mock.list_servers_result.lock().unwrap() = Some(Err("hcloud: timeout".into()));
    assert!(provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).is_err());
    assert_untouched(&f, a, b, before);
    // X is not provisioned (its rebuild failed): not taken over.
    listed(&f, vec![es("123", "203.0.113.7")]);
    f.ctx.db.mark_rebuild_failed(a).unwrap();
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    assert_eq!(provisions(&f), before);
}

#[test]
fn take_over_refuses_when_x_has_extras() {
    let f = fx();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![es("123", "203.0.113.7")]);
    let before = provisions(&f);
    let mut rec: serde_json::Value = serde_json::from_str(&record("123", "203.0.113.7")).unwrap();
    rec["floating_ip_id"] = "888".into();
    f.ctx.db.update_record_json(a, &rec.to_string()).unwrap();
    let e = provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap_err();
    assert_eq!(code_of(&e), "E_HAS_EXTRAS", "{e}");
    assert_untouched(&f, a, b, before);
}

/// The draft's claim is written before X is forgotten, so a build that
/// dies after the take-over leaves the server this setup's: never
/// deletable, and found again when the wizard resumes.
#[test]
fn take_over_writes_the_draft_claim_before_forgetting_x() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![es("123", "203.0.113.7")]);
    *f.mock.provision_error.lock().unwrap() = Some("hcloud: rebuild failed".into());
    assert!(provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).is_err());
    assert!(f.ctx.db.get(a).is_err(), "X was forgotten");
    assert_eq!(f.ctx.db.get(b).unwrap().status, "pre-provision");
    // The Servers page: this phone's unfinished setup, not deletable.
    canned(&f, report(vec![srv("123", "203.0.113.7")]));
    let o = servers_overview(&f.ctx).unwrap();
    let s = one(&o.accounts[0].servers, "123");
    assert_eq!((s.place.as_str(), s.relay_id), (PLACE_HERE_SETUP, Some(b)));
    assert!(!s.can_delete);
    let e = server_delete(&f.ctx, "hetzner:acct", &kid(&f, "hetzner:acct"), "123", "srv-123", unix_of("2026-11-19T10:02:11Z"), "203.0.113.7")
        .unwrap_err();
    assert_eq!(code_of(&e), "E_ON_THIS_PHONE", "{e}");
    assert!(f.mock.account_delete_server_calls.lock().unwrap().is_empty());
    // The wizard finds it as this setup's own server.
    let es_ = list_existing_servers(&f.ctx, b).unwrap();
    assert_eq!(one(&es_.servers, "123").place, PLACE_THIS_SETUP);
    // Building again on it, without a take-over, is allowed.
    *f.mock.provision_error.lock().unwrap() = None;
    provision_run_with(&f.ctx, b, "123", None, &mut |_| {}).unwrap();
    assert_eq!(f.ctx.db.get(b).unwrap().status, "provisioned");
}

// ---- deleting one server (§5.5) -------------------------------------

const CREATED: &str = "2026-11-19T10:02:11Z";

/// The key tag the Servers page would send for `key` (as the overview
/// reports it).
fn kid(f: &Fx, key: &str) -> String {
    gather_accounts(&f.ctx)
        .ok()
        .and_then(|a| a.into_iter().find(|a| a.account_key == key))
        .map(|a| key_id(a.token.as_str()))
        .unwrap_or_default()
}

fn del(f: &Fx, key: &str, id: &str, ip: &str) -> crate::commands::Result<ServerDeleteReport> {
    server_delete(&f.ctx, key, &kid(f, key), id, &format!("srv-{id}"), unix_of(CREATED), ip)
}

fn delete_calls(f: &Fx) -> usize {
    f.mock.account_delete_server_calls.lock().unwrap().len()
}

#[test]
fn server_delete_passes_the_fingerprint_and_every_claim() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let _a = live(&f, ACCOUNT_TOKEN);
    let d = draft(&f, ACCOUNT_TOKEN);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap();
    std::fs::write(
        &jp,
        r#"{"v":1,"ev":"begin","mode":"create","existing_server_id":""}
{"v":1,"ev":"created","kind":"server","id":"456","name":"daal-fsn1-00","public_ip":"203.0.113.9"}
"#,
    )
    .unwrap();
    // An address this phone keeps for a relay: never swept with a server.
    f.ctx
        .db
        .set_kept_addresses(
            _a,
            &[crate::operator_db::KeptAddress {
                kept: "user".into(),
                ip: "198.51.100.200".into(),
                fip_id: "fip-9".into(),
                ..Default::default()
            }],
        )
        .unwrap();
    let rep = del(&f, "hetzner:acct", "555", "198.51.100.50").unwrap();
    assert_eq!(rep.code, "deleted");
    let calls = f.mock.account_delete_server_calls.lock().unwrap().clone();
    assert_eq!(calls.len(), 1);
    let c = &calls[0];
    assert_eq!((c.provider.as_str(), c.token.as_str()), ("hetzner", ACCOUNT_TOKEN));
    assert_eq!((c.server_id.as_str(), c.expect_name.as_str(), c.expect_created.as_str()), ("555", "srv-555", CREATED));
    assert_eq!(c.expect_ipv4.as_deref(), Some("198.51.100.50"));
    assert_eq!(c.claim_server_ids, vec!["123".to_string(), "456".to_string()]);
    assert_eq!(
        c.claim_ips,
        vec!["198.51.100.200".to_string(), "203.0.113.7".to_string(), "203.0.113.9".to_string()]
    );
    assert_eq!(c.records.len(), 2, "every record on the provider protects what it names");
    // No address: the helper is not asked to compare one.
    del(&f, "hetzner:acct", "556", "").unwrap();
    assert_eq!(f.mock.account_delete_server_calls.lock().unwrap()[1].expect_ipv4, None);
}

#[test]
fn server_delete_refuses_a_server_on_this_phone_with_no_call() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let _a = live(&f, ACCOUNT_TOKEN);
    let d = draft(&f, ACCOUNT_TOKEN);
    std::fs::write(
        crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap(),
        r#"{"v":1,"ev":"begin","mode":"rebuild_yours","existing_server_id":"777"}
"#,
    )
    .unwrap();
    for (id, ip) in [("123", ""), ("777", "")] {
        let e = del(&f, "hetzner:acct", id, ip).unwrap_err();
        assert_eq!(code_of(&e), "E_ON_THIS_PHONE", "{id}: {e}");
    }
    assert_eq!(delete_calls(&f), 0);
}

/// A server at a record's address: refused here only when the record
/// names no server. When it names its own (server 123, gone from the
/// account), the address may be one Hetzner recycled: the helper judges
/// it from the records and the server's marks, and the address is not
/// passed as a hard claim (§3.2 rule 5).
#[test]
fn server_delete_at_a_records_address_leaves_a_recycled_one_to_the_helper() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN); // record: server 123 at 203.0.113.7
    let rep = del(&f, "hetzner:acct", "999", "203.0.113.7").unwrap();
    assert_eq!(rep.code, "deleted");
    let calls = f.mock.account_delete_server_calls.lock().unwrap().clone();
    assert_eq!(calls.len(), 1);
    assert_eq!(calls[0].expect_ipv4.as_deref(), Some("203.0.113.7"));
    assert!(!calls[0].claim_ips.contains(&"203.0.113.7".to_string()), "{:?}", calls[0].claim_ips);
    assert_eq!(calls[0].claim_server_ids, vec!["123".to_string()]);
    assert_eq!(calls[0].records.len(), 1, "the record goes to the helper, which judges the address");
    // Another server's delete still carries the address as a claim.
    del(&f, "hetzner:acct", "998", "198.51.100.50").unwrap();
    assert!(f.mock.account_delete_server_calls.lock().unwrap()[1].claim_ips.contains(&"203.0.113.7".to_string()));
    // A server under the relay's own derived name at the address may be
    // the relay's: refused here.
    let rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(a).unwrap().operator_record_json).unwrap();
    let own = derived_server_name(&rec);
    let e = server_delete(&f.ctx, "hetzner:acct", &kid(&f, "hetzner:acct"), "997", &own, unix_of(CREATED), "203.0.113.7")
        .unwrap_err();
    assert_eq!(code_of(&e), "E_ON_THIS_PHONE", "{e}");
    // Under ANOTHER relay's derived name it is that relay's: the helper
    // judges it (with its labels), the address is no hard claim.
    let rep = server_delete(&f.ctx, "hetzner:acct", &kid(&f, "hetzner:acct"), "996", "daal-fsn1-aaaaaaaaaaaaaaaa", unix_of(CREATED), "203.0.113.7")
        .unwrap();
    assert_eq!(rep.code, "deleted");
    let last = f.mock.account_delete_server_calls.lock().unwrap().last().cloned().unwrap();
    assert!(!last.claim_ips.contains(&"203.0.113.7".to_string()), "{:?}", last.claim_ips);

    // The record names no server: the address is its, refused here.
    let mut rec: serde_json::Value = serde_json::from_str(&f.ctx.db.get(a).unwrap().operator_record_json).unwrap();
    rec["server_id"] = "".into();
    f.ctx.db.update_record_json(a, &rec.to_string()).unwrap();
    let e = del(&f, "hetzner:acct", "999", "203.0.113.7").unwrap_err();
    assert_eq!(code_of(&e), "E_ON_THIS_PHONE", "{e}");
    assert_eq!(delete_calls(&f), 3);
}

#[test]
fn server_delete_refuses_a_stale_account_an_unsupported_company_and_bad_input() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    crate::hosting_account::connect(&f.ctx, "digitalocean", "dop_v1_do_not_leak").unwrap();
    assert_eq!(code_of(&del(&f, "hetzner:r42", "555", "").unwrap_err()), "E_STALE");
    assert_eq!(code_of(&del(&f, "digitalocean:acct", "555", "").unwrap_err()), "E_UNSUPPORTED");
    let e = server_delete(&f.ctx, "hetzner:acct", "k", "555", " ", unix_of(CREATED), "").unwrap_err();
    assert_eq!(code_of(&e), "E_INVALID");
    let e = server_delete(&f.ctx, "hetzner:acct", "k", "555", "srv-555", 0, "").unwrap_err();
    assert_eq!(code_of(&e), "E_INVALID");
    assert_eq!(delete_calls(&f), 0);
}

/// The key that read the page is not the key that opens the account now
/// (an Accounts-page key replaced while the page was open): E_STALE, and
/// the helper never runs. Ids are global, so another project's key would
/// call a running server "already gone".
#[test]
fn server_delete_refuses_a_replaced_key() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let old = kid(&f, "hetzner:acct");
    crate::hosting_account::connect(&f.ctx, "hetzner", "hcloud-another-project").unwrap();
    assert_ne!(kid(&f, "hetzner:acct"), old);
    let e = server_delete(&f.ctx, "hetzner:acct", &old, "555", "srv-555", unix_of(CREATED), "").unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    let e = server_delete(&f.ctx, "hetzner:acct", "", "555", "srv-555", unix_of(CREATED), "").unwrap_err();
    assert_eq!(code_of(&e), "E_STALE", "{e}");
    assert_eq!(delete_calls(&f), 0);
}

#[cfg(unix)]
#[test]
#[allow(clippy::incompatible_msrv)]
fn server_delete_waits_for_a_running_setup() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let d = draft(&f, ACCOUNT_TOKEN);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap();
    std::fs::write(&jp, "").unwrap();
    let holder = std::fs::OpenOptions::new().append(true).open(&jp).unwrap();
    holder.lock().unwrap();
    let e = del(&f, "hetzner:acct", "555", "").unwrap_err();
    drop(holder);
    assert_eq!(code_of(&e), "E_SETUP_RUNNING", "{e}");
    assert_eq!(delete_calls(&f), 0);
}

#[test]
fn server_delete_is_busy_beside_a_relay_change_or_another_delete() {
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    let ctx2 = f.ctx.clone();
    let (held_tx, held_rx) = std::sync::mpsc::channel();
    let (done_tx, done_rx) = std::sync::mpsc::channel::<()>();
    let t = std::thread::spawn(move || {
        let _g = crate::relay_lock::hold(&ctx2, a);
        held_tx.send(()).unwrap();
        done_rx.recv().unwrap();
    });
    held_rx.recv().unwrap();
    let e = del(&f, "hetzner:acct", "555", "").unwrap_err();
    done_tx.send(()).unwrap();
    t.join().unwrap();
    assert_eq!(code_of(&e), "E_BUSY", "{e}");
    // A second delete while one runs.
    let gate = delete_gate(&f.ctx).unwrap();
    let e = del(&f, "hetzner:acct", "555", "").unwrap_err();
    assert_eq!(code_of(&e), "E_BUSY", "{e}");
    drop(gate);
    assert_eq!(delete_calls(&f), 0);
    assert_eq!(del(&f, "hetzner:acct", "555", "").unwrap().code, "deleted");
}

#[test]
fn server_delete_reads_the_helpers_report() {
    use crate::cli_bridge::{AccountReclaimReport, ReclaimOutcomeRow};
    let f = fx();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let outcome = |kind: &str, id: &str, deleted: bool, code: &str| ReclaimOutcomeRow {
        kind: kind.into(),
        id: id.into(),
        deleted,
        code: code.into(),
        ..Default::default()
    };
    let set = |r: AccountReclaimReport| *f.mock.account_delete_server_result.lock().unwrap() = Some(Ok(r));
    set(AccountReclaimReport {
        provider: "hetzner".into(),
        outcomes: vec![outcome("server", "555", true, "deleted"), outcome("firewall", "9", true, "deleted")],
        warnings: vec!["primary_ip_left:777".into(), "note".into()],
    });
    let rep = del(&f, "hetzner:acct", "555", "").unwrap();
    assert_eq!(rep.code, "deleted");
    assert_eq!(rep.primary_ip_left.as_deref(), Some("777"));
    assert_eq!(rep.warnings, vec!["note".to_string()]);
    assert_eq!((rep.swept.len(), rep.swept[0].kind.as_str()), (1, "firewall"));
    for code in ["already_gone", "kept_changed", "kept_claimed", "kept_protected", "kept_list_unreadable", "delete_failed"] {
        set(AccountReclaimReport {
            outcomes: vec![outcome("server", "555", code == "already_gone", code)],
            ..Default::default()
        });
        assert_eq!(del(&f, "hetzner:acct", "555", "").unwrap().code, code);
    }
    // A code this app does not know, or no word about the server, is
    // "still costs money".
    set(AccountReclaimReport { outcomes: vec![outcome("server", "555", false, "kept_unproven")], ..Default::default() });
    assert_eq!(del(&f, "hetzner:acct", "555", "").unwrap().code, "delete_failed");
    set(AccountReclaimReport::default());
    assert_eq!(del(&f, "hetzner:acct", "555", "").unwrap().code, "delete_failed");
    // A helper without the verb.
    *f.mock.account_delete_server_result.lock().unwrap() =
        Some(Err((2, "unknown subcommand \"account-delete-server\"".into())));
    assert_eq!(code_of(&del(&f, "hetzner:acct", "555", "").unwrap_err()), "E_DEPLOY_TOO_OLD");
}

// ---- "Rebuild <relay>" leaves no empty draft (§5.5) -------------------

#[test]
fn discard_empty_draft_drops_only_a_draft_with_nothing_at_the_hosting_company() {
    let f = fx();
    // No journal.
    let d = draft(&f, ACCOUNT_TOKEN);
    assert!(discard_empty_draft(&f.ctx, d).unwrap());
    assert!(f.ctx.db.get(d).is_err(), "the row is gone");
    assert!(discard_empty_draft(&f.ctx, d).unwrap(), "already gone");
    // A journal with nothing live.
    let d = draft(&f, ACCOUNT_TOKEN);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap();
    std::fs::write(&jp, "{\"v\":1,\"ev\":\"begin\",\"mode\":\"create\",\"existing_server_id\":\"\"}\n").unwrap();
    assert!(discard_empty_draft(&f.ctx, d).unwrap());
    assert!(f.ctx.db.get(d).is_err());
    // A live server in the journal: kept, resumable.
    let d = draft(&f, ACCOUNT_TOKEN);
    let jp = crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap();
    std::fs::write(
        &jp,
        r#"{"v":1,"ev":"begin","mode":"create","existing_server_id":""}
{"v":1,"ev":"created","kind":"server","id":"456","name":"daal-fsn1-00","public_ip":"203.0.113.9"}
"#,
    )
    .unwrap();
    assert!(!discard_empty_draft(&f.ctx, d).unwrap());
    assert_eq!(f.ctx.db.get(d).unwrap().status, "pre-provision");
    assert!(jp.exists());
    // A server the draft claims (a take-over whose build stopped).
    let d = draft(&f, ACCOUNT_TOKEN);
    crate::provision_journal::append_claim(&f.ctx.journal_dir, d, "hetzner", "fsn1", "123", 1).unwrap();
    assert!(!discard_empty_draft(&f.ctx, d).unwrap());
    // An unanswered server create.
    let d = draft(&f, ACCOUNT_TOKEN);
    std::fs::write(
        crate::provision_journal::prepare(&f.ctx.journal_dir, d).unwrap(),
        "{\"v\":1,\"ev\":\"begin\",\"mode\":\"create\"}\n{\"v\":1,\"ev\":\"intent\",\"kind\":\"server\",\"name\":\"x\"}\n",
    )
    .unwrap();
    assert!(!discard_empty_draft(&f.ctx, d).unwrap());
    // Never a relay that is built.
    let a = live(&f, ACCOUNT_TOKEN);
    assert!(!discard_empty_draft(&f.ctx, a).unwrap());
    assert!(f.ctx.db.get(a).is_ok());
}

// ---- the reminder (§5.6) -------------------------------------------

/// `fx()` with a clock the test moves.
fn fx_clock() -> (Fx, Arc<AtomicI64>) {
    let mut f = fx();
    let clock = Arc::new(AtomicI64::new(1_800_000_000));
    let c = clock.clone();
    f.ctx.clock = Arc::new(move || c.load(Ordering::SeqCst));
    (f, clock)
}

fn reads(f: &Fx) -> usize {
    *f.mock.account_audit_calls.lock().unwrap()
}

fn two_not_here(f: &Fx) {
    canned(f, report(vec![srv("555", "198.51.100.50"), srv("556", "198.51.100.51")]));
}

fn checked_at(f: &Fx) -> Option<i64> {
    f.ctx.db.servers_check().unwrap().map(|c| c.0)
}

#[test]
fn the_reminder_reads_the_accounts_once_a_day_unless_forced() {
    let (f, clock) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&f);
    let r = servers_reminder(&f.ctx, false).unwrap();
    assert!(r.show);
    assert_eq!((r.count, r.unknown), (2, 0));
    assert_eq!(r.totals, vec![CurrencyCents { currency: "EUR".into(), cents: 1038 }]);
    assert!(!r.sig.is_empty());
    assert_eq!(r.checked_at_unix, 1_800_000_000);
    assert_eq!(reads(&f), 1);
    // The cache answers for a day.
    assert_eq!(servers_reminder(&f.ctx, false).unwrap(), r);
    clock.fetch_add(CHECK_EVERY - 1, Ordering::SeqCst);
    assert_eq!(servers_reminder(&f.ctx, false).unwrap(), r);
    assert_eq!(reads(&f), 1);
    clock.fetch_add(1, Ordering::SeqCst);
    assert!(servers_reminder(&f.ctx, false).unwrap().show);
    assert_eq!(reads(&f), 2);
    // `force` reads now.
    servers_reminder(&f.ctx, true).unwrap();
    assert_eq!(reads(&f), 3);
    // The Servers page writes the same cache.
    servers_overview(&f.ctx).unwrap();
    assert_eq!(reads(&f), 4);
    assert_eq!(servers_reminder(&f.ctx, false).unwrap().sig, r.sig);
    assert_eq!(reads(&f), 4);
}

#[test]
fn an_unknown_price_counts_without_a_total() {
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let mut s = srv("556", "198.51.100.51");
    s.monthly_cents = None;
    s.price_known = false;
    canned(&f, report(vec![srv("555", "198.51.100.50"), s]));
    let r = servers_reminder(&f.ctx, false).unwrap();
    assert!(r.show);
    assert_eq!((r.count, r.unknown), (2, 1));
}

#[test]
fn seen_hides_the_reminder_until_the_set_of_servers_changes() {
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&f);
    let r = servers_reminder(&f.ctx, false).unwrap();
    assert!(r.show);
    servers_reminder_seen(&f.ctx, &r.sig).unwrap();
    assert!(!servers_reminder(&f.ctx, false).unwrap().show);
    // Read again, the same set: still hidden.
    assert!(!servers_reminder(&f.ctx, true).unwrap().show);
    // An empty signature changes nothing.
    servers_reminder_seen(&f.ctx, " ").unwrap();
    assert!(!servers_reminder(&f.ctx, false).unwrap().show);
    // Another server: shown again.
    canned(
        &f,
        report(vec![srv("555", "198.51.100.50"), srv("556", "198.51.100.51"), srv("557", "198.51.100.52")]),
    );
    let r2 = servers_reminder(&f.ctx, true).unwrap();
    assert!(r2.show && r2.sig != r.sig);
    assert_eq!(r2.count, 3);
    // Seen before any read: kept for when the cache is written.
    let (g, _) = fx_clock();
    crate::hosting_account::connect(&g.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&g);
    servers_reminder_seen(&g.ctx, &r.sig).unwrap();
    assert!(!servers_reminder(&g.ctx, false).unwrap().show);
    assert_eq!(reads(&g), 1, "the early seen is not taken for a read");
}

#[test]
fn no_hosting_key_means_no_reminder_and_no_call() {
    let (f, _) = fx_clock();
    let r = servers_reminder(&f.ctx, true).unwrap();
    assert_eq!(r, ServersReminder::default());
    assert_eq!(reads(&f), 0);
}

#[test]
fn a_locked_key_store_answers_from_the_cache_without_asking() {
    let (f, clock) = fx_clock();
    let mut locked = f.ctx.clone();
    locked.custody = Arc::new(FileCustody::session_passphrase(f._dir.path()).unwrap());
    // Nothing cached yet: nothing shown, nothing read.
    assert!(!servers_reminder(&locked, true).unwrap().show);
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&f);
    let r = servers_reminder(&f.ctx, false).unwrap();
    clock.fetch_add(2 * CHECK_EVERY, Ordering::SeqCst);
    assert_eq!(servers_reminder(&locked, true).unwrap(), r);
    assert_eq!(reads(&f), 1);
}

#[test]
fn a_change_running_answers_from_the_cache() {
    let (f, clock) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let a = live(&f, ACCOUNT_TOKEN);
    two_not_here(&f);
    let r = servers_reminder(&f.ctx, true).unwrap();
    assert_eq!(reads(&f), 1);
    clock.fetch_add(2 * CHECK_EVERY, Ordering::SeqCst);
    let ctx2 = f.ctx.clone();
    let (held_tx, held_rx) = std::sync::mpsc::channel();
    let (done_tx, done_rx) = std::sync::mpsc::channel::<()>();
    let t = std::thread::spawn(move || {
        let _g = crate::relay_lock::hold(&ctx2, a);
        held_tx.send(()).unwrap();
        done_rx.recv().unwrap();
    });
    held_rx.recv().unwrap();
    let during = servers_reminder(&f.ctx, true).unwrap();
    done_tx.send(()).unwrap();
    t.join().unwrap();
    assert_eq!(during, r);
    assert_eq!(reads(&f), 1, "nothing read beside a relay change");
    servers_reminder(&f.ctx, false).unwrap();
    assert_eq!(reads(&f), 2);
}

#[test]
fn an_incomplete_read_never_shows_the_reminder() {
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    let mut r = report(vec![srv("555", "198.51.100.50")]);
    r.server_list_complete = false;
    canned(&f, r);
    let rem = servers_reminder(&f.ctx, true).unwrap();
    assert!(!rem.show);
    // S5: no count and no total from a read that was not whole (the
    // Accounts page draws its line from these).
    assert_eq!((rem.count, rem.totals.len(), rem.sig.as_str()), (0, 0, ""), "{rem:?}");
    // A helper too old to list servers with prices.
    let mut r = report(vec![srv("555", "198.51.100.50")]);
    r.servers_listed = false;
    canned(&f, r);
    assert!(!servers_reminder(&f.ctx, true).unwrap().show);
    // A failed read.
    *f.mock.account_audit_error.lock().unwrap() = Some((1, "hcloud: 401 unauthorized".into()));
    assert!(!servers_reminder(&f.ctx, true).unwrap().show);
    // Everything here: nothing to remind of.
    *f.mock.account_audit_error.lock().unwrap() = None;
    canned(&f, report(vec![]));
    let r = servers_reminder(&f.ctx, true).unwrap();
    assert!(!r.show);
    assert_eq!(r.count, 0);
}

#[test]
fn the_check_is_forgotten_when_the_servers_or_keys_change() {
    use crate::cli_bridge::{AccountReclaimReport, ReclaimOutcomeRow};
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&f);
    let fresh = |f: &Fx| {
        servers_reminder(&f.ctx, true).unwrap();
        assert_eq!(checked_at(f), Some(1_800_000_000));
    };
    // A server deleted from the Servers page.
    fresh(&f);
    *f.mock.account_delete_server_result.lock().unwrap() = Some(Ok(AccountReclaimReport {
        provider: "hetzner".into(),
        outcomes: vec![ReclaimOutcomeRow {
            kind: "server".into(),
            id: "555".into(),
            deleted: false,
            code: "kept_changed".into(),
            ..Default::default()
        }],
        ..Default::default()
    }));
    del(&f, "hetzner:acct", "555", "198.51.100.50").unwrap();
    assert_eq!(checked_at(&f), Some(1_800_000_000), "nothing deleted, nothing forgotten");
    *f.mock.account_delete_server_result.lock().unwrap() = Some(Ok(AccountReclaimReport {
        provider: "hetzner".into(),
        outcomes: vec![ReclaimOutcomeRow {
            kind: "server".into(),
            id: "555".into(),
            deleted: true,
            code: "deleted".into(),
            ..Default::default()
        }],
        ..Default::default()
    }));
    del(&f, "hetzner:acct", "555", "198.51.100.50").unwrap();
    assert_eq!(checked_at(&f), Some(0));
    // A relay built.
    fresh(&f);
    let a = live(&f, ACCOUNT_TOKEN);
    assert_eq!(checked_at(&f), Some(0));
    // A take-over.
    fresh(&f);
    let b = draft(&f, ACCOUNT_TOKEN);
    listed(&f, vec![es("123", "203.0.113.7")]);
    provision_run_with(&f.ctx, b, "123", Some(a), &mut |_| {}).unwrap();
    assert_eq!(checked_at(&f), Some(0));
    // A relay removed.
    fresh(&f);
    crate::commands::relay_destroy(&f.ctx, b, false).unwrap();
    assert_eq!(checked_at(&f), Some(0));
    // A hosting key forgotten or connected.
    fresh(&f);
    crate::hosting_account::disconnect(&f.ctx, "hetzner").unwrap();
    assert_eq!(checked_at(&f), Some(0));
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    fresh(&f);
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    assert_eq!(checked_at(&f), Some(0));
}

/// A DigitalOcean key beside a Hetzner key does not switch the reminder
/// off for good: DigitalOcean cannot be listed (a fixed state), and the
/// Hetzner servers not on this phone are still counted.
#[test]
fn an_account_daal_cannot_list_does_not_hide_the_reminder() {
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    crate::hosting_account::connect(&f.ctx, "digitalocean", "dop_v1_do_not_leak").unwrap();
    two_not_here(&f);
    let r = servers_reminder(&f.ctx, true).unwrap();
    assert!(r.show && r.count == 2, "{r:?}");
}

/// A hosting key stored for a new relay may open another account: the
/// reminder reads the accounts again.
#[test]
fn a_new_hosting_key_forgets_the_check() {
    let (f, _) = fx_clock();
    crate::hosting_account::connect(&f.ctx, "hetzner", ACCOUNT_TOKEN).unwrap();
    two_not_here(&f);
    servers_reminder(&f.ctx, true).unwrap();
    assert_eq!(checked_at(&f), Some(1_800_000_000));
    let _ = draft(&f, RELAY_TOKEN);
    assert_ne!(checked_at(&f), Some(1_800_000_000));
}
