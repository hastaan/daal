//! D3: "is my relay working?" — a health check the publisher can press.
//!
//! Before this nothing ran one: the relay list badge showed only the
//! recorded state, so a server switched off at the provider, a relay
//! whose management stopped answering or a relay rebuilt without the
//! people on it all looked exactly like a healthy one.
//!
//! `daal-deploy relay-health` asks three things, read-only, using the
//! signed management calls that already exist (`/identity`,
//! `/users/list`) over the existing per-call firewall window — no new
//! port on the relay: does the server exist and run at the provider (if
//! a token is stored), does the relay's management answer, and does
//! each way in answer from HERE. This module turns that into the plain
//! verdict the UI shows, compares what the relay says against what the
//! signed file commits to, counts the people the relay no longer knows,
//! and keeps the last answer so the check runs at most every ten
//! minutes unless the person presses "Check now".
//!
//! Honest limit, stated once in the UI: from outside the censored
//! country nobody can see whether the relay is blocked inside it.
//!
//! Read-only: never re-signs, publishes or heals.

use serde::{Deserialize, Serialize};

use crate::cli_bridge::{verb_unknown, RelayHealthArgs, RelayHealthReport};
use crate::commands::{
    coded, custody_get, custody_get_string, looks_like_stale_allowlist, record_served_families,
    require_helper_ip, Result, WizardCtx, WizardError, E_DEPLOY_TOO_OLD, E_RELAY_CHANGING,
};
use crate::relay_identity::ReplyMaterial;
use crate::staging::PreProvisionRecord;

/// How long a check stays fresh.
pub const HEALTH_CACHE_SECS: i64 = 600;

/// How long a check stays fresh when its only failure is Daal's own
/// management call (people's ways answered, no address problem) and the
/// caller's address is not suspected: a relay still starting, a stalled
/// mobile link. One minute, not ten, so the next opening of the page
/// looks again.
///
/// Not when the helper suspects this phone's address
/// (`address_may_have_changed`): that check already looked twice under
/// one firewall rule (mgmt flow.go), the page re-detects the address
/// after it, and a carrier that keeps showing two addresses would
/// otherwise open a firewall window, about 20 s, on every opening.
pub const HEALTH_CACHE_MGMT_MISS_SECS: i64 = 60;

/// How long `h` may be served from the cache.
fn cache_secs(h: &RelayHealth) -> i64 {
    let mgmt_only_miss = h.management == "no_answer"
        && h.management_reason != "address_may_have_changed"
        && h.address_problem.is_empty()
        && h.ways.iter().any(|w| w.state == "answers");
    if mgmt_only_miss {
        HEALTH_CACHE_MGMT_MISS_SECS
    } else {
        HEALTH_CACHE_SECS
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct HealthWay {
    pub family: String,
    /// `answers` | `no_answer` | `wrong_server` | `not_testable_here`.
    pub state: String,
}

/// Mirrors `RelayHealth` in wizardCommands.ts.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct RelayHealth {
    pub operator_id: i64,
    pub checked_at_unix: i64,
    pub from_cache: bool,
    /// `working` | `partly` | `not_working` | `unknown`.
    pub overall: String,
    pub server: String,
    pub management: String,
    /// `""` | `address_may_have_changed` | `timeout` | `refused`.
    pub management_reason: String,
    pub keys_match: Option<bool>,
    pub people_missing: Option<i64>,
    pub everyone_missing: Option<bool>,
    /// People (`r<n>`) the relay lets in that this phone's book has
    /// never had: added on another phone after the backup this book was
    /// restored from. `None` when the users list was not read.
    #[serde(default)]
    pub people_unknown: Option<i64>,
    /// Their relay names (`r<n>`, in number order), from the same read
    /// as `people_unknown` and cached with it: the relay page lists them
    /// under People from here, so opening the page never reaches the
    /// relay (or opens a firewall window) a second time. `None` when the
    /// users list was not read.
    #[serde(default)]
    pub relay_only: Option<Vec<String>>,
    /// People restored from a backup whom the relay did not know when it
    /// was first checked, waiting for the person to say whether they
    /// still should have access (`wizard_restore_unsettled`). They are
    /// NOT counted in `people_missing`: renewing them is exactly what
    /// must wait for the answer.
    #[serde(default)]
    pub people_needing_answer: i64,
    pub ways: Vec<HealthWay>,
    /// Raw text, for a Details disclosure only.
    pub details: Vec<String>,
    /// CERT-90D: when the relay's own certificate ends (unix seconds),
    /// read from a handshake whose key matched the pin. `None` from an
    /// older helper, when no pinned way answered, and in a check saved
    /// by an older build. The screen counts the days itself.
    #[serde(default)]
    pub cert_not_after_unix: Option<i64>,
    /// The relay renews that certificate by itself (relay-v1.7.0).
    /// `None` when not known.
    #[serde(default)]
    pub cert_renews: Option<bool>,
    /// M-NO-UPGRADE: the relay runs older relay software than this app
    /// builds new relays with. `None` when not known.
    #[serde(default)]
    pub relay_older: Option<bool>,
    /// F19: `""` | `in_use_dead` (the address people dial does not
    /// answer while the relay answers on another) |
    /// `in_use_wrong_server` (another server answers on it: a reassigned
    /// or intercepted address) | `standby_dead`.
    #[serde(default)]
    pub address_problem: String,
    /// The address named by `in_use_dead` / `in_use_wrong_server`. Never
    /// set for the standby:
    /// a sealed standby stays off the card.
    #[serde(default)]
    pub dead_address: Option<String>,
    /// F19/F18: one state per address (for Details).
    #[serde(default)]
    pub addresses: Vec<HealthAddress>,
    /// W3-11: the relay can bind an address (an address change needs
    /// it). `None` when not known; the screen then leaves the button on.
    #[serde(default)]
    pub can_bind_address: Option<bool>,
}

/// One address of the relay (F19/F18), as the screen keeps it.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct HealthAddress {
    pub ip: String,
    /// `in_use` | `standby` | `server` | `attached` | `bound`.
    pub role: String,
    /// `answers` | `no_answer` | `wrong_server` | `not_checked`.
    pub mgmt: String,
    /// `answers` | `no_answer` | `""`.
    pub data: String,
}

/// Does nothing answer on this address (management nor people)?
fn address_dead(a: &crate::cli_bridge::HealthAddressLeg) -> bool {
    a.mgmt == "no_answer" && a.data != "answers"
}

fn one_of(v: &str, allowed: &[&str], fallback: &str) -> String {
    if allowed.contains(&v) {
        v.to_string()
    } else {
        fallback.to_string()
    }
}

/// What the live roster holds that a users list would have to show.
pub(crate) struct Expectations<'a> {
    /// Names of people not removed.
    pub live_names: &'a [String],
    pub everyone_file_exists: bool,
    pub committed: Option<&'a crate::cli_bridge::CommittedIdentity>,
    pub record_families: &'a [String],
}

/// The pure half: read one report.
pub(crate) fn assess(
    operator_id: i64,
    now: i64,
    report: &RelayHealthReport,
    exp: &Expectations<'_>,
) -> RelayHealth {
    let server = one_of(
        &report.server.state,
        &["running", "stopped", "starting", "missing", "not_checked", "error"],
        "error",
    );
    let management = one_of(
        &report.management.state,
        &["answers", "no_answer", "refused", "too_old", "not_checked", "error"],
        "error",
    );
    // F19: the helper says whether the failure fits a stale firewall
    // entry (something answers people, nothing the management port).
    // Only an older helper that does not say falls back to the text.
    let stale = match report.management.caller_suspect {
        Some(s) => s,
        None => looks_like_stale_allowlist(&report.management.error),
    };
    let management_reason = if matches!(management.as_str(), "no_answer" | "error") && stale {
        "address_may_have_changed"
    } else if management == "no_answer" {
        "timeout"
    } else if management == "refused" {
        "refused"
    } else {
        ""
    }
    .to_string();

    let keys_match = match (report.management.identity.as_ref(), exp.committed) {
        (Some(id), Some(committed)) => {
            let f = |k: &str| id.get(k).and_then(|v| v.as_str()).unwrap_or("").to_string();
            let (rk, tls, sni) = (f("reality_public_key"), f("tls_cert_sha256"), f("cover_sni"));
            let changed = crate::relay_identity::keys_changed_in_place(committed, &rk, &tls);
            let moved = crate::relay_identity::moved(
                committed,
                &ReplyMaterial {
                    reality_public_key: &rk,
                    tls_cert_sha256: &tls,
                    cover_sni: &sni,
                    ss_password: "",
                    ss_method: "",
                },
                exp.record_families,
            );
            Some(changed.is_empty() && moved.is_empty())
        }
        _ => None,
    };

    let users = report.management.users.as_ref();
    let people_missing = users.map(|u| {
        exp.live_names
            .iter()
            .filter(|n| !u.iter().any(|x| x == *n))
            .count() as i64
    });
    let everyone_missing =
        users.map(|u| exp.everyone_file_exists && !u.iter().any(|x| x == "r0"));

    let ways: Vec<HealthWay> = report
        .ways
        .iter()
        .map(|w| HealthWay {
            family: w.family.clone(),
            state: one_of(
                &w.state,
                &["answers", "no_answer", "wrong_server", "not_testable_here"],
                "no_answer",
            ),
        })
        .collect();
    let testable: Vec<&HealthWay> = ways.iter().filter(|w| w.state != "not_testable_here").collect();

    // F19: one address dead while the relay answers on another.
    let addrs = &report.management.addresses;
    let answered_elsewhere = management == "answers"
        || addrs.iter().any(|a| a.mgmt == "answers" || a.data == "answers");
    let in_use_dead = addrs
        .iter()
        .find(|a| a.role == "in_use" && address_dead(a) && answered_elsewhere);
    // The relay proved itself elsewhere, but the address people dial is
    // answered with another certificate: someone else holds it. Never
    // hidden as a raw Details line.
    let in_use_wrong = addrs
        .iter()
        .find(|a| a.role == "in_use" && a.mgmt == "wrong_server" && answered_elsewhere);
    let standby_dead = addrs
        .iter()
        .any(|a| a.role == "standby" && address_dead(a) && answered_elsewhere);
    let (address_problem, dead_address) = match (in_use_wrong, in_use_dead, standby_dead) {
        (Some(a), _, _) => ("in_use_wrong_server".to_string(), Some(a.ip.clone())),
        (None, Some(a), _) => ("in_use_dead".to_string(), Some(a.ip.clone())),
        (None, None, true) => ("standby_dead".to_string(), None),
        _ => (String::new(), None),
    };

    let server_checked = !matches!(server.as_str(), "not_checked" | "error");
    let mgmt_checked = !matches!(management.as_str(), "not_checked" | "error");
    let overall = if !server_checked && !mgmt_checked && testable.is_empty() {
        "unknown"
    } else if matches!(server.as_str(), "missing" | "stopped")
        || (management == "no_answer" && testable.iter().all(|w| w.state == "no_answer"))
    {
        "not_working"
    } else if matches!(server.as_str(), "running" | "not_checked")
        && management == "answers"
        && keys_match != Some(false)
        // A way in was actually seen to answer: all-UDP is not "working".
        && !testable.is_empty()
        && testable.iter().all(|w| w.state == "answers")
        // A relay that does not know the people (a rebuilt box nobody
        // was renewed on) answers every probe while every file handed
        // out is dead: that is not "working" either.
        && people_missing.unwrap_or(0) == 0
        && everyone_missing != Some(true)
    {
        "working"
    } else {
        "partly"
    }
    .to_string();
    // decisions.md (F19 badge): the address people dial is dead → not
    // working (people on files made after the switch are cut off); only
    // the standby dead → at best partly.
    let overall = match address_problem.as_str() {
        "in_use_dead" | "in_use_wrong_server" if overall != "unknown" => "not_working".to_string(),
        "standby_dead" if overall == "working" => "partly".to_string(),
        _ => overall,
    };

    let mut details = Vec::new();
    for (leg, e) in [("server", &report.server.error), ("management", &report.management.error)] {
        if !e.is_empty() {
            details.push(format!("{leg}: {e}"));
        }
    }
    for w in &report.ways {
        if !w.error.is_empty() {
            details.push(format!("{} ({}): {}", w.family, w.port, w.error));
        }
    }
    // F1: the limits are not raw details: the screen already says them
    // in words (pub.health.limits). Each address goes in as one raw line.
    for a in addrs {
        let mut line = format!("address {} ({}): management {}", a.ip, a.role, a.mgmt);
        if !a.data.is_empty() {
            line.push_str(&format!(", people {}", a.data));
        }
        if let Some(on) = a.on_interface {
            line.push_str(if on { ", on the relay" } else { ", not on the relay" });
        }
        if a.lost_count > 0 {
            line.push_str(&format!(", lost {} restored {}", a.lost_count, a.restored_count));
        }
        details.push(line);
    }

    // A date of 0 or before 2001 is not a date a certificate ends on.
    let cert = report
        .cert
        .as_ref()
        .filter(|c| c.not_after_unix > 1_000_000_000);
    let relay_older = report.relay.as_ref().map(|r| r.older);

    RelayHealth {
        operator_id,
        checked_at_unix: now,
        from_cache: false,
        overall,
        server,
        management,
        management_reason,
        keys_match,
        people_missing,
        everyone_missing,
        people_unknown: None,
        relay_only: None,
        people_needing_answer: 0,
        ways,
        details,
        cert_not_after_unix: cert.map(|c| c.not_after_unix),
        cert_renews: cert.map(|c| c.renews),
        relay_older,
        address_problem,
        dead_address,
        addresses: addrs
            .iter()
            .map(|a| HealthAddress {
                ip: a.ip.clone(),
                role: a.role.clone(),
                mgmt: a.mgmt.clone(),
                data: a.data.clone(),
            })
            .collect(),
        can_bind_address: report.management.can_bind_address,
    }
}

/// `wizard_relay_health` without "Check now": never contacts the
/// standby (decisions.md, F19).
pub fn relay_health(ctx: &WizardCtx, operator_id: i64, force: bool) -> Result<RelayHealth> {
    relay_health_with(ctx, operator_id, force, false)
}

/// `wizard_relay_health`. `probe_standby` is set ONLY by the "Check now"
/// button (decisions.md, F19: a sealed standby is contacted only on that
/// press and in the address flows, in case an operator is inside Iran).
/// It is never derived from `force`: re-checks after a re-detected
/// address, a key replace, a revoke or a rebuild are forced but are not
/// a press of "Check now". A press is always fresh.
///
/// Never a verdict on a relay in the middle of a change (wave 11 walk: a
/// check during an address change read "Partly working · VLESS Reality:
/// no answer"). A check asked for while a change holds the relay (an
/// address move, a standby switch, a rebuild) waits for it to end, then
/// looks at the relay as it now is: a check that waited while the
/// relay's record changed never answers from the cache, which holds a
/// verdict on the relay from before the change (review
/// B3-CACHE-AFTER-WAIT). A wait behind a holder that changed no record
/// (the app-open notes pass, for one) keeps the cache: the relay the
/// verdict was about is still the relay (review
/// repair-B3-WAITED-ANY-HOLDER). One that a change overlaps is thrown
/// away, nothing cached or settled from it, and run once more; if a
/// change overlaps that one too, the answer is `E_RELAY_CHANGING`. The
/// check takes no lock itself, so it never holds a change or the
/// app-open pass back.
pub fn relay_health_with(
    ctx: &WizardCtx,
    operator_id: i64,
    force: bool,
    probe_standby: bool,
) -> Result<RelayHealth> {
    let force = force || probe_standby;
    for round in 0..2 {
        let before = ctx.db.get(operator_id)?.operator_record_json;
        let waited = crate::relay_lock::wait_free(ctx, operator_id);
        let changed = waited
            && ctx
                .db
                .get(operator_id)
                .map(|r| r.operator_record_json != before)
                .unwrap_or(true);
        let fresh = force || changed || round > 0;
        if let Some(health) = check_once(ctx, operator_id, fresh, probe_standby)? {
            return Ok(health);
        }
    }
    Err(coded(
        E_RELAY_CHANGING,
        "a change to this relay ran during the check; nothing was concluded",
    ))
}

/// One check. `None` when a change to the relay started while it looked:
/// what it saw is not a verdict.
fn check_once(
    ctx: &WizardCtx,
    operator_id: i64,
    force: bool,
    probe_standby: bool,
) -> Result<Option<RelayHealth>> {
    let row = ctx.db.get(operator_id)?;
    if row.status != "provisioned" {
        return Err(WizardError::Validation(
            "only a relay whose setup finished can be checked".into(),
        ));
    }
    let now = (ctx.clock)();
    if !force {
        let (json, at) = ctx.db.last_health(operator_id)?;
        // An empty or unreadable saved check is never served.
        if let Ok(mut cached) = serde_json::from_str::<RelayHealth>(&json) {
            if at > 0 && now - at < cache_secs(&cached) {
                cached.from_cache = true;
                return Ok(Some(cached));
            }
        }
    }
    let helper_ip = require_helper_ip(ctx, operator_id)?;
    let priv_buf = custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let mut notes = Vec::new();
    let token = if row.cloud_token_keystore_alias.is_empty() {
        None
    } else {
        match custody_get_string(ctx, &row.cloud_token_keystore_alias) {
            Ok(t) => Some(t),
            Err(e) => {
                notes.push(format!("cloud token not readable, server not checked: {e}"));
                None
            }
        }
    };
    let record_path =
        crate::recipient_book::write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    let res = ctx.cli.run_relay_health(
        RelayHealthArgs {
            record_path: &record_path,
            helper_ip: &helper_ip,
            token: token.as_ref().map(|t| t.as_str()),
            timeout_secs: 8,
            probe_standby,
        },
        priv_buf.as_slice(),
    );
    let _ = std::fs::remove_file(&record_path);
    // A change started during the check (it holds the relay now, or it
    // already committed another record): what the check saw is not a
    // verdict on the relay (nor is a failure to reach it), and nothing is
    // cached or settled from it.
    let moved = crate::relay_lock::held_by_other(ctx, operator_id)
        || ctx
            .db
            .get(operator_id)
            .map(|r| r.operator_record_json != row.operator_record_json)
            .unwrap_or(true);
    if moved {
        return Ok(None);
    }

    let report = match res {
        Ok(r) => r,
        Err(e) if verb_unknown(&e) => {
            return Err(coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot check a relay's health",
            ))
        }
        Err(e) => return Err(WizardError::Subprocess(e.to_string())),
    };

    // The first read of the relay's people after a restore settles who
    // it knows; whom it does not know waits for an answer and is not
    // "missing" (which would invite a renew that re-creates them).
    if let Some(users) = report.management.users.as_ref() {
        crate::restore_settle::settle_with(ctx, operator_id, users)?;
    }
    let waiting = crate::restore_settle::unanswered_ids(ctx, operator_id)?;
    let live_names: Vec<String> = ctx
        .db
        .list_recipients(operator_id)?
        .into_iter()
        .filter(|r| r.revoked_at_unix == 0 && !waiting.contains(&r.id))
        .map(|r| r.name)
        .collect();
    let committed = crate::relay_identity::committed(ctx, operator_id)?;
    let families = serde_json::from_str::<PreProvisionRecord>(&row.operator_record_json)
        .map(|r| record_served_families(&r))
        .unwrap_or_default();
    let everyone_file_exists = ctx
        .staging_dir
        .join(format!("{operator_id}.shared.sbp"))
        .exists();
    let mut health = assess(
        operator_id,
        now,
        &report,
        &Expectations {
            live_names: &live_names,
            everyone_file_exists,
            committed: committed.as_ref(),
            record_families: &families,
        },
    );
    health.details.extend(notes);
    if let Some(users) = report.management.users.as_ref() {
        let book: std::collections::BTreeSet<String> = ctx
            .db
            .list_recipients(operator_id)?
            .into_iter()
            .map(|r| r.name)
            .collect();
        let (unknown, max) = crate::restore_settle::relay_only_names(users, &book);
        health.people_unknown = Some(unknown.len() as i64);
        if !unknown.is_empty() {
            health.details.push(format!(
                "on the relay, not in this phone's list: {}",
                unknown.join(", ")
            ));
        }
        health.relay_only = Some(unknown);
        // The next person added here must not take a name the relay
        // already has, or the relay answers "already exists".
        if let Some(max) = max {
            ctx.db.advance_recipient_name_counter(operator_id, max)?;
        }
    }
    health.people_needing_answer = crate::restore_settle::count_needing_answer(ctx, operator_id)?;
    let json = serde_json::to_string(&health).unwrap_or_default();
    // Fresh from when the result is there, not from when the check began:
    // a check can take 20 s and more (two reach windows, a retry).
    ctx.db.set_last_health(operator_id, &json, (ctx.clock)().max(now))?;
    Ok(Some(health))
}
