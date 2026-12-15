//! Field test: the per-tester switch, Publisher side
//! (specs/field-test-v1.md §1.2–§1.4, §7.4).
//!
//! A person marked as a **test phone** gets, in their own sealed file, a
//! tester member (`fieldtest/member.json`: the field-test report address,
//! the report inbox URL, a random slot and its upload token), and their
//! relay's signed pack gets a gate (`_field_test`) listing the slot's
//! hash among 16 entries. Test mode on that phone needs both (§1.1).
//!
//! What is kept where:
//!
//! * `daal.fieldtest.testers` (device custody, JSON): one entry per slot
//!   ever made, `{"op", "recipient" (fingerprint), "slot", "until",
//!   "on", "off_pending" (only when true)}`. A slot is never reused: turning a tester on again makes a
//!   NEW slot (the phone and the inbox keep revoked slots revoked).
//!   Slots are not secrets; the token is derived from the drop key and
//!   is never stored or returned.
//! * The drop key and the inbox URL: [`crate::report_inbox`].
//! * The field-test report key: [`crate::report_key::FIELDTEST_KEY_ALIAS`].
//!
//! Every signature of a relay with an active tester carries the gate:
//! [`gate_for_signing`] is called from the ONE place the wizard builds
//! `BindAndSignArgs` (`commands::sign_relaypack_with`), whatever caused
//! the re-sign. A re-sign that forgot it would turn every tester off.

use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use base64::Engine as _;
use rand::rngs::OsRng;
use rand::RngCore;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use zeroize::Zeroizing;

use crate::commands::{coded, Result, WizardCtx, WizardError};
use crate::operator_db::RecipientRow;

/// The custody alias of the tester list.
pub const TESTERS_ALIAS: &str = "daal.fieldtest.testers";

/// The field-test custody aliases (§7.4). Optional backup aliases:
/// carried only when present.
pub(crate) fn backup_aliases() -> [&'static str; 5] {
    [
        crate::report_inbox::DROP_KEY_ALIAS,
        crate::report_inbox::DROP_URL_ALIAS,
        crate::report_key::FIELDTEST_KEY_ALIAS,
        crate::report_key::FIELDTEST_RETIRED_ALIAS,
        TESTERS_ALIAS,
    ]
}

/// "Test phone" on a relay that is the Test relay (§1.4): the network
/// test probes a relay testers do not connect through.
pub const E_TESTER_ON_TEST_RELAY: &str = "E_TESTER_ON_TEST_RELAY";
/// The reports inbox is not connected: a tester would have nowhere to
/// send to.
pub const E_INBOX_NOT_CONNECTED: &str = "E_INBOX_NOT_CONNECTED";
/// More active testers on one relay than the gate's 16 entries hold.
pub const E_TESTER_LIMIT: &str = "E_TESTER_LIMIT";
/// No such person on this relay (or they were removed).
pub const E_TESTER_NO_PERSON: &str = "E_TESTER_NO_PERSON";

/// The self-test slot the inbox's connect check writes under
/// (`bundle.FieldTestReservedSlot`). Never a tester's.
pub const RESERVED_SLOT: &str = "AAAAAAAAAAA";
/// The gate always lists exactly this many entries (§1.3).
pub const GATE_SLOTS: usize = 16;
/// A tester's window, from the day they are turned on (§1.2).
pub const TESTER_DAYS: i64 = 60;

/// One entry of the tester list.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub(crate) struct Entry {
    pub op: i64,
    pub recipient: String,
    pub slot: String,
    pub until: String,
    pub on: bool,
    /// Turned off, and the inbox did not take the revoke or the new pack
    /// did not reach its refresh places: not fully off yet (Repair 2,
    /// RR-3). Kept so the screen still says so after a restart; cleared
    /// by an off that finished, or by turning the person on again.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub off_pending: bool,
    /// The person row the slot was made for (`recipients.id`). A person
    /// removed and added again with the same address is a new row:
    /// reports under this slot stay with the earlier one (FT walk
    /// finding e). 0 in entries made before this was kept;
    /// [`ROW_GONE`] once that row was removed from the list.
    #[serde(default, skip_serializing_if = "is_zero")]
    pub rid: i64,
    /// When the slot was made (unix seconds); 0 in older entries.
    #[serde(default, skip_serializing_if = "is_zero")]
    pub made: i64,
}

fn is_zero(v: &i64) -> bool {
    *v == 0
}

/// `rid` of an entry whose person row was removed from the list ("Remove
/// from list"): it matches no row, so its reports keep no name. Row ids
/// are used again after a delete, so the old id would name whoever is
/// added next (review of finding e).
pub(crate) const ROW_GONE: i64 = -1;

/// A person's test-phone state, as the People section shows it: the
/// newest entry of each (relay, person).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct Tester {
    pub operator_id: i64,
    /// The person's fingerprint (`RecipientSummary::fingerprint_hex`).
    pub recipient: String,
    /// What the publisher calls them ('' when the row is gone).
    pub name: String,
    /// First 8 hex of the slot's ref: what a bundle's `tester.slot_ref`
    /// says.
    pub slot_ref: String,
    /// `YYYY-MM-DD`, the last day test mode may run.
    pub until: String,
    /// Switched on and not past `until`.
    pub on: bool,
    /// Switched on, and `until` has passed: test mode ended by itself.
    pub ended: bool,
    /// Turned off, and that did not finish (the revoke or the refresh
    /// note did not go): "Try again" turns it off again (RR-3).
    #[serde(default)]
    pub off_pending: bool,
}

/// What the switch did.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct TesterSet {
    pub operator_id: i64,
    pub recipient: String,
    pub on: bool,
    pub until: String,
    /// The person needs a new file. On: the next one carries the member.
    /// Off: the one on this phone still carries the slot (finding j).
    pub needs_new_file: bool,
    /// Off: the inbox took the revoke for every slot of theirs that
    /// could still send. False when it could not be reached (shown, and
    /// turning it off again retries).
    pub revoke_sent: bool,
    pub refresh_note_published: bool,
    /// The new pack has a refresh address or note to reach, and did not
    /// reach it (the word: `PackResigned::refresh_note_problem_code`);
    /// '' when it went, or when this relay has nowhere to publish (then
    /// `refresh_note_published` is false with nothing wrong). The screen
    /// shows the switch as not fully off while this is set (Repair 1,
    /// UI-3).
    #[serde(default)]
    pub refresh_note_problem: String,
}

// ---------------------------------------------------------------------
// Dates, refs and the token
// ---------------------------------------------------------------------

pub(crate) fn day_of(unix: i64) -> time::Date {
    time::OffsetDateTime::from_unix_timestamp(unix)
        .unwrap_or(time::OffsetDateTime::UNIX_EPOCH)
        .date()
}

pub(crate) fn ymd(d: time::Date) -> String {
    format!("{:04}-{:02}-{:02}", d.year(), u8::from(d.month()), d.day())
}

pub(crate) fn parse_ymd(s: &str) -> Option<time::Date> {
    let b = s.as_bytes();
    if b.len() != 10 || b[4] != b'-' || b[7] != b'-' {
        return None;
    }
    let y: i32 = s.get(0..4)?.parse().ok()?;
    let m: u8 = s.get(5..7)?.parse().ok()?;
    let d: u8 = s.get(8..10)?.parse().ok()?;
    let date = time::Date::from_calendar_date(y, time::Month::try_from(m).ok()?, d).ok()?;
    (ymd(date) == s).then_some(date)
}

fn today(ctx: &WizardCtx) -> time::Date {
    day_of((ctx.clock)())
}

fn hex32_of(domain: &str, value: &str) -> String {
    let h = Sha256::new().chain_update(domain.as_bytes()).chain_update(value.as_bytes()).finalize();
    hex::encode(&h[..16])
}

/// `hex(SHA-256("daal-fieldtest-slot\n" + slot))[0:32]` (`bundle.FieldTestSlotRef`).
pub fn slot_ref(slot: &str) -> String {
    hex32_of("daal-fieldtest-slot\n", slot)
}

/// `hex(SHA-256("daal-fieldtest-drop\n" + drop_url))[0:32]` (`bundle.FieldTestDropRef`).
pub fn drop_ref(url: &str) -> String {
    hex32_of("daal-fieldtest-drop\n", url)
}

pub(crate) fn hmac_sha256(key: &[u8], msg: &[u8]) -> [u8; 32] {
    let mut k = Zeroizing::new([0u8; 64]);
    if key.len() > 64 {
        k[..32].copy_from_slice(&Sha256::digest(key));
    } else {
        k[..key.len()].copy_from_slice(key);
    }
    let mut ipad = Zeroizing::new([0x36u8; 64]);
    let mut opad = Zeroizing::new([0x5cu8; 64]);
    for i in 0..64 {
        ipad[i] ^= k[i];
        opad[i] ^= k[i];
    }
    let inner = Sha256::new().chain_update(ipad.as_ref()).chain_update(msg).finalize();
    Sha256::new().chain_update(opad.as_ref()).chain_update(inner).finalize().into()
}

/// The slot's upload token (`bundle.FieldTestDropToken`): a secret. It
/// goes only into the person's sealed file.
pub(crate) fn drop_token(drop_key: &[u8], slot: &str) -> Zeroizing<String> {
    let mac = Zeroizing::new(hmac_sha256(drop_key, format!("daal-drop-v1\n{slot}").as_bytes()));
    Zeroizing::new(URL_SAFE_NO_PAD.encode(&mac[..16]))
}

pub(crate) fn slot_ok(s: &str) -> bool {
    s.len() == 11 && s.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
}

/// A fresh slot: 8 random bytes, never the reserved one, never one
/// already made (old slots stay revoked forever).
fn new_slot(list: &[Entry]) -> String {
    let mut b = [0u8; 8];
    loop {
        OsRng.fill_bytes(&mut b);
        let s = URL_SAFE_NO_PAD.encode(b);
        if s != RESERVED_SLOT && slot_ok(&s) && !list.iter().any(|e| e.slot == s) {
            return s;
        }
    }
}

// ---------------------------------------------------------------------
// The list
// ---------------------------------------------------------------------

pub(crate) fn load(ctx: &WizardCtx) -> Result<Vec<Entry>> {
    match crate::report_key::read(ctx, TESTERS_ALIAS)? {
        None => Ok(Vec::new()),
        Some(raw) => serde_json::from_slice::<Vec<Entry>>(&raw)
            .map_err(|_| coded(crate::commands::E_CUSTODY_BACKEND, "the test phone list is not readable")),
    }
}

fn save(ctx: &WizardCtx, list: &[Entry]) -> Result<()> {
    let body = serde_json::to_vec(list).map_err(|e| coded(crate::commands::E_CUSTODY_BACKEND, e))?;
    ctx.custody.put(TESTERS_ALIAS, &body).map_err(crate::report_key::custody_err)
}

fn is_active(e: &Entry, today: time::Date) -> bool {
    e.on && parse_ymd(&e.until).is_some_and(|u| u >= today)
}

/// Whether the entry's slot belongs to the person on the relay now: its
/// holder is the live row for that address. A slot of a person since
/// removed is not handed to whoever has the same address now, in a file,
/// in the gate or on the People row (review of FT walk finding e).
fn for_live_row(ctx: &WizardCtx, e: &Entry) -> bool {
    holder(ctx, e).is_some_and(|h| h.revoked_at_unix == 0)
}

/// The active testers of a relay (switched on, not past `until`, and
/// made for a person still on it).
pub(crate) fn active_on_relay(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<Entry>> {
    let today = today(ctx);
    Ok(load(ctx)?
        .into_iter()
        .filter(|e| e.op == operator_id && is_active(e, today) && for_live_row(ctx, e))
        .collect())
}

/// The active slot of a person, if they are a test phone now.
pub(crate) fn active_slot(ctx: &WizardCtx, operator_id: i64, recipient: &str) -> Option<String> {
    active_on_relay(ctx, operator_id)
        .ok()?
        .into_iter()
        .rev()
        .find(|e| e.recipient == recipient)
        .map(|e| e.slot)
}

/// Whether `slot` is one of the person's slots that is not past its
/// `until`: a file carrying it could still turn test mode on (§1.4 OFF;
/// finding j). An ended test's slot, or one this list does not know, is
/// not.
pub(crate) fn slot_can_send(ctx: &WizardCtx, operator_id: i64, recipient: &str, slot: &str) -> bool {
    let today = today(ctx);
    load(ctx).is_ok_and(|list| {
        list.iter().any(|e| {
            e.op == operator_id
                && e.recipient.eq_ignore_ascii_case(recipient)
                && e.slot == slot
                && parse_ymd(&e.until).is_some_and(|u| u >= today)
        })
    })
}

/// Who a slot belongs to: the person's name, '' when not known. Any of
/// a person's slots, old or new, maps to them (§1.4); a slot made for a
/// person since removed stays theirs, never the name of whoever has the
/// same address now (FT walk finding e).
pub(crate) fn name_of_slot(ctx: &WizardCtx, slot: &str) -> String {
    let Ok(list) = load(ctx) else { return String::new() };
    list.iter()
        .find(|e| e.slot == slot)
        .and_then(|e| holder(ctx, e))
        .map(row_name)
        .unwrap_or_default()
}

/// Who a bundle's `tester.slot_ref` (8 hex) names, '' when not known.
pub(crate) fn name_of_slot_ref8(ctx: &WizardCtx, ref8: &str) -> String {
    if ref8.len() != 8 {
        return String::new();
    }
    let Ok(list) = load(ctx) else { return String::new() };
    list.iter()
        .find(|e| slot_ref(&e.slot).starts_with(ref8))
        .and_then(|e| holder(ctx, e))
        .map(row_name)
        .unwrap_or_default()
}

fn row_name(r: RecipientRow) -> String {
    if r.display_name.trim().is_empty() {
        r.name
    } else {
        r.display_name
    }
}

/// The person row a slot was made for: the one live on its relay then,
/// not whoever has that address now. `None` when that is not known for
/// sure (then no name is shown rather than a wrong one).
///
/// Entries that kept `rid` name the row. Older ones only say the day
/// the slot was made (`until` − [`TESTER_DAYS`]); a relay has one live
/// row per address at a time and a later row only after the earlier one
/// was removed, so the row live that day is the one not removed before
/// it and not added after it. Two such rows (a removal and a re-add on
/// that day), or a relay made after that day (a deleted relay's id used
/// again), give `None`.
pub(crate) fn holder(ctx: &WizardCtx, e: &Entry) -> Option<RecipientRow> {
    let op = ctx.db.get(e.op).ok()?;
    let mut rows: Vec<RecipientRow> = ctx
        .db
        .list_recipients(e.op)
        .ok()?
        .into_iter()
        .filter(|r| r.fingerprint_hex.eq_ignore_ascii_case(&e.recipient))
        .collect();
    if e.rid != 0 {
        if e.made != 0 && op.created_at_unix > e.made {
            return None;
        }
        return rows.into_iter().find(|r| r.id == e.rid);
    }
    let made_day = parse_ymd(&e.until)? - time::Duration::days(TESTER_DAYS);
    let start = made_day.midnight().assume_utc().unix_timestamp();
    let end = start + 86_400;
    if op.created_at_unix >= end {
        return None;
    }
    rows.sort_by_key(|r| r.id);
    let mut before_removed = 0i64;
    let mut found: Option<RecipientRow> = None;
    for r in rows {
        let live_then = (r.revoked_at_unix == 0 || r.revoked_at_unix >= start) && before_removed < end;
        before_removed = if r.revoked_at_unix == 0 { i64::MAX } else { r.revoked_at_unix };
        if live_then {
            if found.is_some() {
                return None;
            }
            found = Some(r);
        }
    }
    found
}

/// Before a removed person's row is deleted ("Remove from list"): the
/// slots made for it are marked [`ROW_GONE`]. The deleted row's id is
/// given to the next person added, and an older entry (no `rid`) would
/// find no earlier row to tell the two apart; either way the next person
/// with the same address would get this one's reports and slot.
pub(crate) fn forget_row(ctx: &WizardCtx, row: &RecipientRow) -> Result<()> {
    let mut list = load(ctx)?;
    let mut changed = false;
    for i in 0..list.len() {
        let e = &list[i];
        if e.op != row.operator_id || e.rid == ROW_GONE || !e.recipient.eq_ignore_ascii_case(&row.fingerprint_hex) {
            continue;
        }
        // An older entry that could be this row's (not sure whose it is
        // counts): with the row gone, the next one would look certain.
        if e.rid == row.id || (e.rid == 0 && holder(ctx, e).is_none_or(|h| h.id == row.id)) {
            list[i].rid = ROW_GONE;
            changed = true;
        }
    }
    if changed {
        save(ctx, &list)?;
    }
    Ok(())
}

// ---------------------------------------------------------------------
// The gate and the member
// ---------------------------------------------------------------------

/// The gate file handed to `bind-and-sign --field-test-gate-file`: a
/// 0600 temp file, removed when this is dropped (after the call).
pub struct GateFile {
    file: tempfile::NamedTempFile,
}

impl GateFile {
    pub fn path(&self) -> &std::path::Path {
        self.file.path()
    }
}

/// The gate JSON for a relay's active testers, `None` when it has none.
pub(crate) fn gate_json(ctx: &WizardCtx, operator_id: i64) -> Result<Option<serde_json::Value>> {
    let active = active_on_relay(ctx, operator_id)?;
    if active.is_empty() {
        return Ok(None);
    }
    // Missing pieces stop the signature (it would turn every tester off
    // silently): disconnecting the inbox is refused while testers are on.
    let report_to = crate::report_key::fieldtest_report_to(ctx)?
        .ok_or_else(|| coded(crate::commands::E_SECRET_MISSING, "the field-test report key is missing"))?;
    let url = crate::report_inbox::kept_url(ctx)?
        .ok_or_else(|| coded(E_INBOX_NOT_CONNECTED, "connect the reports inbox first"))?;
    let mut slots: Vec<String> = Vec::new();
    for e in &active {
        let r = slot_ref(&e.slot);
        if !slots.contains(&r) {
            slots.push(r);
        }
    }
    if slots.len() > GATE_SLOTS {
        return Err(coded(E_TESTER_LIMIT, "a relay has at most 16 test phones"));
    }
    // The decoys are the SAME on every signature (Repair 1, SEC-1): a
    // fixed list per relay, derived from the drop key, of which the first
    // 16 − n fill the gate. Random decoys made anew on every re-sign let
    // anyone who compares two public packs keep exactly the real refs
    // (the ones that stay), and so count the testers. Now an unchanged
    // tester set signs a byte-identical gate, and adding or removing a
    // tester swaps one decoy at a time.
    let key = crate::report_inbox::drop_key(ctx)?
        .ok_or_else(|| coded(crate::commands::E_SECRET_MISSING, "the reports inbox key is missing"))?;
    let reserved = slot_ref(RESERVED_SLOT);
    let mut i: u32 = 0;
    while slots.len() < GATE_SLOTS {
        let d = decoy_ref(&key, operator_id, i);
        i += 1;
        if d != reserved && !slots.contains(&d) {
            slots.push(d);
        }
    }
    slots.sort();
    let until = active
        .iter()
        .filter_map(|e| parse_ymd(&e.until))
        .max()
        .map(ymd)
        .unwrap_or_default();
    Ok(Some(serde_json::json!({
        "v": 1,
        "until": until,
        "report_to": report_to,
        "drop_ref": drop_ref(&url),
        "slots": slots,
    })))
}

/// Decoy `i` of a relay's gate: `hex(HMAC-SHA256(drop key,
/// "daal-ft-decoy\n" + operator id + "\n" + i))[0:32]` — a slot ref's
/// shape, stable for as long as the drop key is.
pub(crate) fn decoy_ref(drop_key: &[u8], operator_id: i64, i: u32) -> String {
    let mac = Zeroizing::new(hmac_sha256(drop_key, format!("daal-ft-decoy\n{operator_id}\n{i}").as_bytes()));
    hex::encode(&mac[..16])
}

/// The gate file for the next signature of `operator_id`, `None` when
/// the relay has no active tester.
pub(crate) fn gate_for_signing(ctx: &WizardCtx, operator_id: i64) -> Result<Option<GateFile>> {
    let Some(gate) = gate_json(ctx, operator_id)? else { return Ok(None) };
    let mut file = tempfile::Builder::new()
        .prefix("daal-ftgate-")
        .suffix(".json")
        .tempfile_in(&ctx.staging_dir)
        .or_else(|_| tempfile::Builder::new().prefix("daal-ftgate-").suffix(".json").tempfile())
        .map_err(|e| WizardError::Pricing(format!("stage the field-test gate: {e}")))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(file.path(), std::fs::Permissions::from_mode(0o600));
    }
    use std::io::Write;
    file.write_all(gate.to_string().as_bytes())
        .and_then(|_| file.flush())
        .map_err(|e| WizardError::Pricing(format!("stage the field-test gate: {e}")))?;
    Ok(Some(GateFile { file }))
}

/// The tester member for a person's file (§1.2), `None` when they are
/// not an active tester or anything it needs is missing (the file is
/// then made without one; the row keeps saying a new file is needed).
/// The token is in it: it goes only into the creds JSON of a sealed
/// person's file, never anywhere else.
pub(crate) fn member_for_file(ctx: &WizardCtx, operator_id: i64, recipient: &str) -> Option<serde_json::Value> {
    let today = today(ctx);
    let e = load(ctx)
        .ok()?
        .into_iter()
        .rev()
        .find(|e| e.op == operator_id && e.recipient == recipient && is_active(e, today) && for_live_row(ctx, e))?;
    if !slot_ok(&e.slot) || e.slot == RESERVED_SLOT {
        return None;
    }
    let report_to = crate::report_key::fieldtest_report_to(ctx).ok()??;
    let url = crate::report_inbox::kept_url(ctx).ok()??;
    let key = crate::report_inbox::drop_key(ctx).ok()??;
    let tok = drop_token(&key, &e.slot);
    Some(serde_json::json!({
        "v": 1,
        "until": e.until,
        "report_to": report_to,
        "drop": url,
        "slot": e.slot,
        "tok": tok.as_str(),
    }))
}

// ---------------------------------------------------------------------
// The commands
// ---------------------------------------------------------------------

/// Each person's newest test-phone entry.
pub fn list(ctx: &WizardCtx) -> Result<Vec<Tester>> {
    let today = today(ctx);
    let mut out: Vec<Tester> = Vec::new();
    for e in load(ctx)?.into_iter().rev() {
        if out.iter().any(|t| t.operator_id == e.op && t.recipient == e.recipient) {
            continue;
        }
        // The People row is found by address: an entry of a person
        // since removed must not show on whoever has it now.
        let Some(h) = holder(ctx, &e).filter(|h| h.revoked_at_unix == 0) else { continue };
        let on = is_active(&e, today);
        out.push(Tester {
            operator_id: e.op,
            name: row_name(h),
            recipient: e.recipient,
            slot_ref: slot_ref(&e.slot)[..8].to_string(),
            until: e.until,
            on,
            ended: e.on && !on,
            off_pending: !e.on && e.off_pending,
        });
    }
    out.reverse();
    Ok(out)
}

/// Revoke `slot` at the inbox (best effort). Whether the inbox took it.
fn revoke_at_inbox(ctx: &WizardCtx, slot: &str) -> bool {
    let (Ok(Some(url)), Ok(Some(key))) = (crate::report_inbox::kept_url(ctx), crate::report_inbox::drop_key(ctx)) else {
        return false;
    };
    let key_hex = Zeroizing::new(hex::encode(&key[..]));
    let req = crate::cli_bridge::AddonCliRequest {
        args: vec![
            "report-drop-slot".into(),
            "--url".into(),
            url,
            "--revoke".into(),
            slot.to_string(),
        ],
        secret_files: vec![("--drop-key-file", key_hex.as_str())],
        stdin: &[],
        progress: false,
    };
    match ctx.cli.run_addon(req, &mut |_| {}) {
        Ok(out) => serde_json::from_slice::<serde_json::Value>(&out)
            .ok()
            .and_then(|v| v.get("ok").and_then(|o| o.as_bool()))
            .unwrap_or(false),
        Err(_) => false,
    }
}

/// The person's "Test phone" switch (§1.4).
///
/// ON: needs the reports inbox connected and a relay that is not the
/// Test relay; makes the field-test report key if absent; makes a NEW
/// random slot (`until` = today + 60 days) unless the person is already
/// an active tester; signs the relay's pack again with the gate; the
/// person then needs a new file (the next one carries the member).
///
/// OFF: signs again without their slot (the refresh brings the pack to
/// every holder and test mode ends on the phone) and sends the inbox the
/// `revoke` op for every slot of theirs that could still send. Their file
/// on this phone, when it carries such a slot, needs replacing (the
/// person's row says so): it still carries the old gate and member. The
/// revoke is best effort: [`TesterSet::revoke_sent`] says whether it
/// went, and turning it off again retries.
///
/// A signature that fails before anything was recorded puts the list
/// back, so the list says what the signed pack carries.
pub fn set(ctx: &WizardCtx, operator_id: i64, recipient: &str, on: bool) -> Result<TesterSet> {
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    crate::publisher_backup::ensure_restore_finished(ctx)?;
    let before_row = ctx.db.get(operator_id).map_err(WizardError::Db)?;
    let recipient = recipient.trim().to_ascii_lowercase();
    // The live row first: a person removed and added again with the same
    // address has an older, removed row too (FT walk finding e).
    let rows = ctx.db.list_recipients(operator_id).map_err(WizardError::Db)?;
    let same = |r: &&RecipientRow| r.fingerprint_hex.eq_ignore_ascii_case(&recipient);
    let person = rows
        .iter()
        .filter(same)
        .find(|r| r.revoked_at_unix == 0)
        .or_else(|| rows.iter().find(same))
        .cloned();
    let today = today(ctx);
    let before = load(ctx)?;
    let mut list = before.clone();
    let mut until = String::new();
    let needs_new_file: bool;
    let mut to_revoke: Vec<String> = Vec::new();
    if on {
        let Some(person) = person.filter(|p| p.revoked_at_unix == 0) else {
            return Err(coded(E_TESTER_NO_PERSON, "this person is not on this relay"));
        };
        if crate::report_key::read(ctx, &crate::report_key::key_alias(operator_id))?.is_some() {
            return Err(coded(
                E_TESTER_ON_TEST_RELAY,
                "this relay is the test relay; test phones need another relay",
            ));
        }
        if crate::report_inbox::kept_url(ctx)?.is_none() || crate::report_inbox::drop_key(ctx)?.is_none() {
            return Err(coded(E_INBOX_NOT_CONNECTED, "connect the reports inbox first"));
        }
        crate::report_key::ensure_fieldtest_key(ctx)?;
        // Only a slot made for this row: one left by an earlier person
        // with the same address is not theirs (FT walk finding e).
        let current = list
            .iter()
            .rev()
            .find(|e| {
                e.op == operator_id
                    && e.recipient == recipient
                    && is_active(e, today)
                    && holder(ctx, e).is_some_and(|h| h.id == person.id)
            })
            .cloned();
        let slot = match current {
            Some(e) => {
                until = e.until.clone();
                e.slot
            }
            None => {
                // An ended entry stays in the list (its slot maps reports
                // to the person) but is no longer on.
                for e in list.iter_mut().filter(|e| e.op == operator_id && e.recipient == recipient) {
                    e.on = false;
                }
                let active = list.iter().filter(|e| e.op == operator_id && is_active(e, today)).count();
                if active >= GATE_SLOTS {
                    return Err(coded(E_TESTER_LIMIT, "a relay has at most 16 test phones"));
                }
                let slot = new_slot(&list);
                until = ymd(today + time::Duration::days(TESTER_DAYS));
                list.push(Entry {
                    op: operator_id,
                    recipient: recipient.clone(),
                    slot: slot.clone(),
                    until: until.clone(),
                    on: true,
                    off_pending: false,
                    rid: person.id,
                    made: (ctx.clock)(),
                });
                slot
            }
        };
        needs_new_file = crate::recipient_book::file_field_test_slot(ctx, operator_id, &person.name).as_deref()
            != Some(slot.as_str());
    } else {
        for e in list.iter_mut().filter(|e| e.op == operator_id && e.recipient == recipient) {
            // Every slot of theirs that a phone could still send with.
            if parse_ymd(&e.until).is_some_and(|u| u >= today) {
                to_revoke.push(e.slot.clone());
            }
            e.on = false;
        }
        // The file on this phone, made while they were on, carries the
        // member and a pack whose gate lists the slot: handed out again
        // it keeps test mode on until the inbox's `revoked` reaches the
        // phone (finding j). They need a new one.
        needs_new_file = person
            .as_ref()
            .and_then(|p| crate::recipient_book::file_field_test_slot(ctx, operator_id, &p.name))
            .is_some_and(|s| to_revoke.contains(&s));
    }
    save(ctx, &list)?;

    let resigned = match crate::relay_identity::resign_and_republish(
        ctx,
        operator_id,
        crate::relay_identity::Freshness::Fresh,
        &mut |_| {},
    ) {
        Ok(r) => r,
        Err(e) => {
            let recorded = ctx
                .db
                .get(operator_id)
                .map(|after| after.signed_sbp_sha256 != before_row.signed_sbp_sha256)
                .unwrap_or(false);
            if !recorded {
                let _ = save(ctx, &before);
            }
            return Err(e);
        }
    };

    let mut revoke_sent = !on;
    for slot in &to_revoke {
        revoke_sent &= revoke_at_inbox(ctx, slot);
    }
    let refresh_note_problem = if resigned.refresh_note_published {
        String::new()
    } else {
        resigned.refresh_note_problem_code.clone()
    };
    // Whether the off finished is kept with the list (RR-3), so "not
    // fully off" and its Try again survive a restart. On: cleared. A
    // failure to keep it is not the switch's failure (the pack is
    // already signed); the answer still says it.
    let pending = !on && (!revoke_sent || !refresh_note_problem.is_empty());
    if let Ok(mut now) = load(ctx) {
        let mut changed = false;
        for e in now.iter_mut().filter(|e| e.op == operator_id && e.recipient == recipient) {
            let want = pending && !e.on;
            if e.off_pending != want {
                e.off_pending = want;
                changed = true;
            }
        }
        if changed {
            let _ = save(ctx, &now);
        }
    }
    Ok(TesterSet {
        operator_id,
        recipient,
        on,
        until,
        needs_new_file,
        revoke_sent,
        refresh_note_published: resigned.refresh_note_published,
        refresh_note_problem,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    // Vectors from the Go side's definitions (bundle/fieldtest.go),
    // computed independently with Python's hmac/hashlib.
    #[test]
    fn refs_and_token_match_the_go_definitions() {
        let key = [9u8; 32];
        assert_eq!(drop_token(&key, "AbCdEfGhIjK").as_str(), TOKEN_VECTOR);
        assert_eq!(slot_ref("AbCdEfGhIjK"), SLOT_REF_VECTOR);
        assert_eq!(
            drop_ref("https://script.google.com/macros/s/AKfycbx0123456789abcdefghij/exec"),
            DROP_REF_VECTOR
        );
    }

    const TOKEN_VECTOR: &str = "D58ZQaAhxR_15OrC0IJM1w";
    const SLOT_REF_VECTOR: &str = "a84080b31ac3ec2ddc20d98e46223ca0";
    const DROP_REF_VECTOR: &str = "bea45391df1f7225f46ab848c9f9bbbe";

    #[test]
    fn dates_round_trip_and_refuse_odd_shapes() {
        let d = parse_ymd("2027-02-10").unwrap();
        assert_eq!(ymd(d), "2027-02-10");
        assert_eq!(ymd(d + time::Duration::days(60)), "2027-04-11");
        for bad in ["2027-2-10", "2027-02-30", "20270210", "2027-02-10 ", ""] {
            assert!(parse_ymd(bad).is_none(), "{bad}");
        }
        assert_eq!(ymd(day_of(0)), "1970-01-01");
    }

    #[test]
    fn a_new_slot_is_never_reserved_or_reused() {
        let mut list = Vec::new();
        for _ in 0..200 {
            let s = new_slot(&list);
            assert!(slot_ok(&s) && s != RESERVED_SLOT);
            assert!(!list.iter().any(|e: &Entry| e.slot == s));
            list.push(Entry {
                op: 1,
                recipient: "f".into(),
                slot: s,
                until: "2027-01-01".into(),
                on: false,
                off_pending: false,
                rid: 0,
                made: 0,
            });
        }
    }
}
