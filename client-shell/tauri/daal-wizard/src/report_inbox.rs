//! Field test: the reports inbox, Publisher side (specs/field-test-v1.md
//! §7.4–§7.6, §11.4).
//!
//! The inbox is a small Apps Script web app (`Drop.gs`) the owner pastes
//! once, from a desktop browser, into a NEW Google account. Test phones
//! upload their sealed bundles to it in parts; this module connects to
//! it, pulls the parts, joins them, opens each report with every report
//! key on this phone, keeps the decrypted JSON here, and only then tells
//! the inbox to delete the parts.
//!
//! What is kept where:
//!
//! * `daal.fieldtest.drop.key` (custody): the inbox's 32-byte write key.
//!   Made here when the script is first copied; it is IN the script the
//!   owner pastes (as the update channel's write key is in its script),
//!   and reaches `daal-deploy` only as a 0600 temp file
//!   (`--drop-key-file`). It is never in an error or any other answer.
//! * `daal.fieldtest.drop.url` (custody, not a secret): the inbox's
//!   `/exec` address, kept once the connect checks passed.
//! * `<state>/fieldtest-reports/` (0700): `<report_id>.json` (0600), each
//!   opened report until the owner deletes it, `index.json` (the list
//!   and counters), and `parts/` (parts waiting for the rest of their
//!   report, `pending.json`).
//!
//! Reports are UNTRUSTED: anyone holding a tester's slot and token can
//! make one. The list says so on every row.

use std::collections::BTreeMap;
use std::path::{Path, PathBuf};

use rand::rngs::OsRng;
use rand::RngCore;
use serde::{Deserialize, Serialize};
use zeroize::Zeroizing;

use crate::cli_bridge::{verb_unknown, AddonCliRequest, BridgeError};
use crate::commands::{coded, Result, WizardCtx, WizardError, E_DEPLOY_TOO_OLD};

pub const DROP_KEY_ALIAS: &str = "daal.fieldtest.drop.key";
pub const DROP_URL_ALIAS: &str = "daal.fieldtest.drop.url";

/// The address is the update channel's script (§7.6).
pub const E_INBOX_IS_UPDATE_CHANNEL: &str = "E_INBOX_IS_UPDATE_CHANNEL";
/// The address answered, but not as this inbox (wrong script, or the
/// script carries another key).
pub const E_INBOX_NOT_DROP: &str = "E_INBOX_NOT_DROP";
/// The address could not be reached.
pub const E_INBOX_UNREACHABLE: &str = "E_INBOX_UNREACHABLE";
/// The script could not keep a file (gate FT-G3: the Drive scope).
pub const E_INBOX_DRIVE: &str = "E_INBOX_DRIVE";
/// Not a `script.google.com/macros/s/…/exec` address.
pub const E_INBOX_BAD_ADDRESS: &str = "E_INBOX_BAD_ADDRESS";
/// Disconnecting while test phones are on: their reports would have
/// nowhere to go, and the next signature could not carry their gate.
pub const E_INBOX_HAS_TESTERS: &str = "E_INBOX_HAS_TESTERS";
/// The inbox answered with a refusal word (busy, quota…).
pub const E_INBOX_FAILED: &str = "E_INBOX_FAILED";
/// No such report on this phone.
pub const E_INBOX_NO_REPORT: &str = "E_INBOX_NO_REPORT";
pub use crate::fieldtest_testers::E_INBOX_NOT_CONNECTED;

/// A report whose parts have not all come (or that does not open) is
/// given up after this long: its parts are deleted and it is counted lost.
pub const LOST_AFTER_SECS: i64 = 7 * 24 * 3600;
/// Parts pulled per fetch (`reports-pull --max`).
const PULL_MAX: u32 = 200;
/// The most parts of one report (§4.4) and the largest sealed bundle.
const MAX_PARTS: u32 = 8;
/// How long the (slot, report id) of a report that is done here (opened,
/// or given up as lost) is remembered: a part of it the phone sends
/// again (its POST stored, the answer lost) is deleted at once instead
/// of waiting 7 days as a report of its own and being counted lost.
const DONE_KEEP_SECS: i64 = 14 * 24 * 3600;
/// At most this many remembered (slot, report id) pairs.
const DONE_MAX: usize = 5000;
const MAX_SEALED: usize = 256 * 1024;
const SEALED_MAGIC: &[u8] = b"DSBR\x00\x01";

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct InboxStatus {
    /// The address is kept and the drop key is on this phone.
    pub connected: bool,
    /// The script was copied (the drop key exists).
    pub script_made: bool,
    /// Opened reports kept on this phone.
    pub reports: usize,
    /// Reports waiting for parts (or that did not open yet).
    pub waiting: usize,
    /// Reports given up since the inbox was first used.
    pub lost: u64,
    pub last_fetch_unix: i64,
}

/// The script to paste. It carries the drop key, as the update
/// channel's script carries its write key: it is what the owner pastes.
#[derive(Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct InboxScript {
    pub script: String,
    pub manifest: String,
}

impl std::fmt::Debug for InboxScript {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("InboxScript { .. }")
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct FetchResult {
    /// Reports opened and kept by this fetch.
    pub new_reports: usize,
    /// Reports still waiting for parts.
    pub waiting: usize,
    /// Reports given up by this fetch (older than 7 days, incomplete or
    /// not opening).
    pub lost: usize,
    /// The inbox has more parts than one fetch takes.
    pub more: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct InboxItem {
    /// The report's id (16 hex): `get` / `delete` take it.
    pub id: String,
    /// `daal-fieldtest-v1`, or `report` for a network test report.
    pub kind: String,
    /// The person the slot belongs to ('' when not known).
    pub tester: String,
    /// The bundle's `tester.slot_ref` (8 hex).
    pub slot_ref: String,
    pub trigger: String,
    pub made_at: String,
    pub received_at_unix: i64,
    /// `inbox` or `paste`.
    pub source: String,
    pub short: bool,
}

// ---------------------------------------------------------------------
// Custody
// ---------------------------------------------------------------------

/// The drop key, `None` when the script was never copied.
pub(crate) fn drop_key(ctx: &WizardCtx) -> Result<Option<Zeroizing<Vec<u8>>>> {
    Ok(crate::report_key::read(ctx, DROP_KEY_ALIAS)?.filter(|k| k.len() == 32))
}

/// The inbox address, `None` when not connected.
pub(crate) fn kept_url(ctx: &WizardCtx) -> Result<Option<String>> {
    Ok(crate::report_key::read(ctx, DROP_URL_ALIAS)?
        .and_then(|v| String::from_utf8(v.to_vec()).ok())
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty()))
}

/// The connected inbox's deployment id (for `addon_google`'s converse
/// refusal).
pub(crate) fn inbox_deployment_id(ctx: &WizardCtx) -> Result<Option<String>> {
    Ok(kept_url(ctx)?.and_then(|u| crate::addon_google::deployment_id_of(&u)))
}

fn connected(ctx: &WizardCtx) -> Result<(String, Zeroizing<Vec<u8>>)> {
    match (kept_url(ctx)?, drop_key(ctx)?) {
        (Some(u), Some(k)) => Ok((u, k)),
        _ => Err(coded(E_INBOX_NOT_CONNECTED, "connect the reports inbox first")),
    }
}

fn ensure_drop_key(ctx: &WizardCtx) -> Result<Zeroizing<Vec<u8>>> {
    if let Some(k) = drop_key(ctx)? {
        return Ok(k);
    }
    let mut key = Zeroizing::new(vec![0u8; 32]);
    OsRng.fill_bytes(key.as_mut_slice());
    ctx.custody.put(DROP_KEY_ALIAS, &key).map_err(crate::report_key::custody_err)?;
    Ok(key)
}

// ---------------------------------------------------------------------
// The helper verbs
// ---------------------------------------------------------------------

/// Run one inbox verb with the drop key as a 0600 file. Failures are
/// mapped by exit code (§7.5: 3 unreachable, 4 not the inbox, 5 Drive);
/// no failure text of the helper is passed on (it never holds the key,
/// but the rule is kept here too).
fn run_drop(ctx: &WizardCtx, mut args: Vec<String>, key: &[u8]) -> Result<Zeroizing<Vec<u8>>> {
    let key_hex = Zeroizing::new(hex::encode(key));
    let verb = args.first().cloned().unwrap_or_default();
    let req = AddonCliRequest {
        args: std::mem::take(&mut args),
        secret_files: vec![("--drop-key-file", key_hex.as_str())],
        stdin: &[],
        progress: false,
    };
    ctx.cli.run_addon(req, &mut |_| {}).map_err(|e| map_drop_err(&verb, &e))
}

/// The `E_*` code of a coded error.
pub(crate) fn code_of(e: &WizardError) -> Option<String> {
    let WizardError::Coded(c) = e else { return None };
    let code = c.split(':').next().unwrap_or("").trim();
    (code.starts_with("E_") && code.bytes().all(|b| b.is_ascii_uppercase() || b == b'_')).then(|| code.to_string())
}

pub(crate) fn map_drop_err(verb: &str, e: &BridgeError) -> WizardError {
    let old_flag = matches!(e, BridgeError::SubprocessFailed { rc: 2, stderr } if stderr.contains("flag provided but not defined"));
    if verb_unknown(e) || old_flag {
        return coded(E_DEPLOY_TOO_OLD, "the setup helper bundled with this app has no reports inbox");
    }
    match e {
        BridgeError::SubprocessFailed { rc: 3, .. } => coded(E_INBOX_UNREACHABLE, "could not reach the inbox"),
        BridgeError::SubprocessFailed { rc: 4, .. } => coded(E_INBOX_NOT_DROP, "this address is not the inbox script"),
        BridgeError::SubprocessFailed { rc: 5, .. } => coded(E_INBOX_DRIVE, "the script could not keep a file"),
        BridgeError::SubprocessFailed { rc, stderr } => {
            // The answer word only (busy, quota, …): the verb's
            // `{"error": word}` line, wherever it is among the lines
            // (its stdout leads, the prose follows).
            let word = stderr
                .lines()
                .filter_map(|l| serde_json::from_str::<serde_json::Value>(l.trim()).ok())
                .find_map(|v| v.get("error").and_then(|w| w.as_str()).map(str::to_string))
                .filter(|w| w.len() <= 24 && w.bytes().all(|b| b.is_ascii_lowercase() || b == b'_'))
                .unwrap_or_else(|| format!("exit {rc}"));
            coded(E_INBOX_FAILED, format!("{verb}: {word}"))
        }
        BridgeError::BinaryMissing => WizardError::Subprocess("the setup helper is missing".into()),
        _ => coded(E_INBOX_FAILED, format!("{verb}: the helper did not run")),
    }
}

// ---------------------------------------------------------------------
// Storage
// ---------------------------------------------------------------------

/// `<state>/fieldtest-reports`: beside the provision journal, in the
/// wizard's durable state directory (never the scratch staging dir).
pub(crate) fn reports_dir(ctx: &WizardCtx) -> PathBuf {
    ctx.journal_dir
        .parent()
        .unwrap_or(ctx.journal_dir.as_path())
        .join("fieldtest-reports")
}

fn ensure_dir(dir: &Path) -> Result<()> {
    std::fs::create_dir_all(dir).map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(dir, std::fs::Permissions::from_mode(0o700));
    }
    Ok(())
}

/// Write `body` to `path` (0600) through a temp file and a rename.
fn write_private(path: &Path, body: &[u8]) -> Result<()> {
    let dir = path.parent().unwrap_or(Path::new("."));
    ensure_dir(dir)?;
    let mut tmp = tempfile::NamedTempFile::new_in(dir).map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    use std::io::Write;
    tmp.write_all(body)
        .and_then(|_| tmp.flush())
        .map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(tmp.path(), std::fs::Permissions::from_mode(0o600));
    }
    tmp.persist(path).map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    Ok(())
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
struct StoredItem {
    id: String,
    kind: String,
    /// The slot the parts came under (inbox), '' for a paste.
    #[serde(default)]
    slot: String,
    #[serde(default)]
    slot_ref: String,
    #[serde(default)]
    trigger: String,
    #[serde(default)]
    made_at: String,
    #[serde(default)]
    received_at_unix: i64,
    #[serde(default)]
    source: String,
    #[serde(default)]
    short: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
struct Index {
    #[serde(default)]
    items: Vec<StoredItem>,
    #[serde(default)]
    lost: u64,
    #[serde(default)]
    last_fetch_unix: i64,
}

fn read_index(ctx: &WizardCtx) -> Index {
    std::fs::read(reports_dir(ctx).join("index.json"))
        .ok()
        .and_then(|b| serde_json::from_slice(&b).ok())
        .unwrap_or_default()
}

fn write_index(ctx: &WizardCtx, idx: &Index) -> Result<()> {
    let body = serde_json::to_vec(idx).map_err(|e| WizardError::Pricing(e.to_string()))?;
    write_private(&reports_dir(ctx).join("index.json"), &body)
}

/// One part on this phone, waiting for its report.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
struct Part {
    id: String,
    slot: String,
    rid: String,
    i: u32,
    n: u32,
    first_seen: i64,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
struct Pending {
    #[serde(default)]
    parts: Vec<Part>,
    /// Inbox file ids to delete (an ack that did not go through yet):
    /// never pulled again into `parts`.
    #[serde(default)]
    to_ack: Vec<String>,
    /// Reports done here (opened, or lost), as `(slot, rid, when)`.
    #[serde(default)]
    done: Vec<(String, String, i64)>,
}

fn parts_dir(ctx: &WizardCtx) -> PathBuf {
    reports_dir(ctx).join("parts")
}

fn read_pending(ctx: &WizardCtx) -> Pending {
    std::fs::read(parts_dir(ctx).join("pending.json"))
        .ok()
        .and_then(|b| serde_json::from_slice(&b).ok())
        .unwrap_or_default()
}

fn write_pending(ctx: &WizardCtx, p: &Pending) -> Result<()> {
    let body = serde_json::to_vec(p).map_err(|e| WizardError::Pricing(e.to_string()))?;
    write_private(&parts_dir(ctx).join("pending.json"), &body)
}

fn b64url_ok(s: &str, len: usize) -> bool {
    s.len() == len && s.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
}

/// A Drive file id the helper may hand back: also a safe file name.
fn file_id_ok(s: &str) -> bool {
    (10..=128).contains(&s.len()) && s.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_')
}

fn report_id_ok(s: &str) -> bool {
    s.len() == 16 && s.bytes().all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

/// Keep an opened report (`json`, one object as the opener printed it).
/// Returns its id, and whether it was new (a report already kept, from
/// a duplicate upload or a paste, is not stored twice).
fn keep_report(ctx: &WizardCtx, json: &str, slot: &str, source: &str) -> Result<(String, bool)> {
    let v: serde_json::Value = serde_json::from_str(json)
        .map_err(|_| coded(crate::report_key::E_REPORT_NOT_A_REPORT, "not a report"))?;
    let s = |k: &str| v.get(k).and_then(|x| x.as_str()).unwrap_or("").to_string();
    let kind = s("kind");
    let mut id = s("report_id").to_ascii_lowercase();
    if !report_id_ok(&id) {
        // A v2 report's id has another shape: a name from its bytes.
        use sha2::Digest;
        id = hex::encode(&sha2::Sha256::digest(json.as_bytes())[..8]);
    }
    let mut idx = read_index(ctx);
    let path = reports_dir(ctx).join(format!("{id}.json"));
    if idx.items.iter().any(|i| i.id == id) && path.exists() {
        return Ok((id, false));
    }
    write_private(&path, json.as_bytes())?;
    let item = StoredItem {
        id: id.clone(),
        kind: if kind == "daal-fieldtest-v1" { kind } else { "report".into() },
        slot: slot.to_string(),
        slot_ref: v
            .get("tester")
            .and_then(|t| t.get("slot_ref"))
            .and_then(|x| x.as_str())
            .filter(|r| r.len() == 8 && r.bytes().all(|b| b.is_ascii_hexdigit()))
            .unwrap_or("")
            .to_string(),
        trigger: s("trigger"),
        made_at: s("made_at"),
        received_at_unix: (ctx.clock)(),
        source: source.into(),
        short: v.get("short").and_then(|x| x.as_bool()).unwrap_or(false),
    };
    idx.items.retain(|i| i.id != id);
    idx.items.push(item);
    write_index(ctx, &idx)?;
    Ok((id, true))
}

/// A report opened from pasted text (`report_key::open_report_text`):
/// kept in the list like one from the inbox. Best effort: the report is
/// shown either way.
pub(crate) fn keep_pasted(ctx: &WizardCtx, json: &str) {
    let _ = keep_report(ctx, json, "", "paste");
}

// ---------------------------------------------------------------------
// The commands
// ---------------------------------------------------------------------

pub fn status(ctx: &WizardCtx) -> Result<InboxStatus> {
    let key = drop_key(ctx)?.is_some();
    let url = kept_url(ctx)?.is_some();
    let idx = read_index(ctx);
    let pending = read_pending(ctx);
    let mut groups: Vec<(&str, &str)> = pending.parts.iter().map(|p| (p.slot.as_str(), p.rid.as_str())).collect();
    groups.sort();
    groups.dedup();
    Ok(InboxStatus {
        connected: key && url,
        script_made: key,
        reports: idx.items.len(),
        waiting: groups.len(),
        lost: idx.lost,
        last_fetch_unix: idx.last_fetch_unix,
    })
}

/// Copy the script: `Drop.gs` with the drop key in it, and its
/// manifest. The first call makes the key; later calls give the same
/// script, so a script already pasted stays good.
pub fn script(ctx: &WizardCtx) -> Result<InboxScript> {
    let key = ensure_drop_key(ctx)?;
    let out = run_drop(ctx, vec!["report-drop-script".into()], &key)?;
    #[derive(Deserialize)]
    struct Wire {
        script: String,
        manifest: String,
    }
    let w: Wire = serde_json::from_slice(&out)
        .map_err(|_| WizardError::Subprocess("report-drop-script printed something unexpected".into()))?;
    if w.script.is_empty() || w.manifest.is_empty() {
        return Err(WizardError::Subprocess("report-drop-script printed an empty script".into()));
    }
    Ok(InboxScript { script: w.script, manifest: w.manifest })
}

/// Connect the inbox at `url` (§7.6), in order: the address's shape;
/// not the update channel's script (`E_INBOX_IS_UPDATE_CHANNEL`); the
/// script answers as this inbox (`E_INBOX_NOT_DROP`,
/// `E_INBOX_UNREACHABLE`); it can write, read back and delete one part
/// (`E_INBOX_DRIVE`). Only then is the address kept.
pub fn connect(ctx: &WizardCtx, url: &str) -> Result<InboxStatus> {
    let key = drop_key(ctx)?.ok_or_else(|| {
        WizardError::Validation("copy the script first: it carries the inbox's key".into())
    })?;
    let base = crate::addon_google::normalize_base(url).map_err(|e| coded(E_INBOX_BAD_ADDRESS, e))?;
    let id = crate::addon_google::deployment_id_of(&base)
        .ok_or_else(|| coded(E_INBOX_BAD_ADDRESS, "the address must look like script.google.com/macros/s/…/exec"))?;
    if crate::addon_google::update_channel_deployment_ids(ctx)?.contains(&id) {
        return Err(coded(
            E_INBOX_IS_UPDATE_CHANNEL,
            "this is the update channel's script; use a new Google account for the inbox",
        ));
    }
    run_drop(ctx, vec!["reports-pull".into(), "--url".into(), base.clone(), "--ping".into()], &key)?;
    run_drop(ctx, vec!["reports-pull".into(), "--url".into(), base.clone(), "--selftest".into()], &key)?;
    ctx.custody.put(DROP_URL_ALIAS, base.as_bytes()).map_err(crate::report_key::custody_err)?;
    status(ctx)
}

/// Forget the inbox's address. The drop key stays (the pasted script
/// carries it: connecting the same address again needs no new paste),
/// and so do the reports kept here. Refused while a test phone is on.
pub fn disconnect(ctx: &WizardCtx) -> Result<()> {
    let today_testers = crate::fieldtest_testers::list(ctx)?;
    if today_testers.iter().any(|t| t.on) {
        return Err(coded(E_INBOX_HAS_TESTERS, "turn the test phones off first"));
    }
    match ctx.custody.forget(DROP_URL_ALIAS) {
        Ok(()) | Err(crate::device_custody::CustodyError::NotFound(_)) => Ok(()),
        Err(e) => Err(crate::report_key::custody_err(e)),
    }
}

#[derive(Deserialize)]
struct PulledPart {
    id: String,
    slot: String,
    rid: String,
    i: u32,
    n: u32,
}

#[derive(Deserialize)]
struct Pulled {
    #[serde(default)]
    parts: Vec<PulledPart>,
    #[serde(default)]
    more: bool,
}

/// Ask the inbox to delete `ids`. Whether it went.
fn ack(ctx: &WizardCtx, url: &str, key: &[u8], ids: &[String]) -> bool {
    if ids.is_empty() {
        return true;
    }
    let Ok(dir) = ensure_dir(&parts_dir(ctx)).map(|_| parts_dir(ctx)) else { return false };
    let Ok(mut f) = tempfile::Builder::new().prefix("ack-").suffix(".json").tempfile_in(&dir) else {
        return false;
    };
    use std::io::Write;
    if f.write_all(serde_json::to_string(ids).unwrap_or_default().as_bytes()).and_then(|_| f.flush()).is_err() {
        return false;
    }
    let args = vec![
        "reports-pull".into(),
        "--url".into(),
        url.to_string(),
        "--ack-ids-file".into(),
        f.path().to_string_lossy().to_string(),
    ];
    run_drop(ctx, args, key).is_ok()
}

/// Join one report's parts in index order. `None` while a part is
/// missing (or the shapes disagree).
fn join(dir: &Path, parts: &[&Part]) -> Option<Vec<u8>> {
    let n = parts.first()?.n;
    if n == 0 || n > MAX_PARTS {
        return None;
    }
    let mut by_i: BTreeMap<u32, Vec<u8>> = BTreeMap::new();
    for p in parts.iter().filter(|p| p.n == n && p.i >= 1 && p.i <= n) {
        if by_i.contains_key(&p.i) {
            continue;
        }
        if let Ok(b) = std::fs::read(dir.join(format!("{}.part", p.id))) {
            if !b.is_empty() {
                by_i.insert(p.i, b);
            }
        }
    }
    if by_i.len() as u32 != n {
        return None;
    }
    let mut out = Vec::new();
    for (_, b) in by_i {
        out.extend_from_slice(&b);
    }
    Some(out)
}

/// Get new reports (§7.5 "Joining"): pull every part into this phone,
/// group by (slot, report id), join each complete report in order, open
/// it with every report key here, keep it, and only then delete its
/// parts at the inbox. A report incomplete (or not opening) 7 days
/// after its first part came is deleted and counted lost.
pub fn fetch(ctx: &WizardCtx) -> Result<FetchResult> {
    let (url, key) = connected(ctx)?;
    let dir = parts_dir(ctx);
    ensure_dir(&dir)?;
    let now = (ctx.clock)();
    let mut pending = read_pending(ctx);
    // An earlier ack that did not go through: those parts are done here.
    if ack(ctx, &url, &key, &pending.to_ack) {
        pending.to_ack.clear();
        write_pending(ctx, &pending)?;
    }

    // The parts already here (a report waiting for its others) are not
    // fetched again, and do not use up the --max (Repair 1, T4).
    let held: Vec<&String> = pending.parts.iter().map(|p| &p.id).chain(pending.to_ack.iter()).collect();
    let mut skip = tempfile::Builder::new()
        .prefix("skip-")
        .suffix(".json")
        .tempfile_in(&dir)
        .map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    {
        use std::io::Write;
        skip.write_all(serde_json::to_string(&held).unwrap_or_else(|_| "[]".into()).as_bytes())
            .and_then(|_| skip.flush())
            .map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
    }
    let out = run_drop(
        ctx,
        vec![
            "reports-pull".into(),
            "--url".into(),
            url.clone(),
            "--out-dir".into(),
            dir.to_string_lossy().to_string(),
            "--max".into(),
            PULL_MAX.to_string(),
            "--skip-ids-file".into(),
            skip.path().to_string_lossy().to_string(),
        ],
        &key,
    )?;
    drop(skip);
    let pulled: Pulled = serde_json::from_slice(&out)
        .map_err(|_| WizardError::Subprocess("reports-pull printed something unexpected".into()))?;
    for p in pulled.parts {
        if !file_id_ok(&p.id) {
            continue;
        }
        let shape_ok = b64url_ok(&p.slot, 11)
            && b64url_ok(&p.rid, 16)
            && p.slot != crate::fieldtest_testers::RESERVED_SLOT
            && p.n >= 1
            && p.n <= MAX_PARTS
            && p.i >= 1
            && p.i <= p.n;
        if !shape_ok || pending.to_ack.contains(&p.id) {
            let _ = std::fs::remove_file(dir.join(format!("{}.part", p.id)));
            if !shape_ok && !pending.to_ack.contains(&p.id) {
                pending.to_ack.push(p.id);
            }
            continue;
        }
        if pending.parts.iter().any(|q| q.id == p.id) {
            continue;
        }
        if pending.done.iter().any(|(s, r, _)| *s == p.slot && *r == p.rid) {
            // A part sent again after its report was done here: nothing
            // is waiting for it.
            let _ = std::fs::remove_file(dir.join(format!("{}.part", p.id)));
            pending.to_ack.push(p.id);
            continue;
        }
        pending.parts.push(Part { id: p.id, slot: p.slot, rid: p.rid, i: p.i, n: p.n, first_seen: now });
    }
    pending.done.retain(|(_, _, at)| now - *at <= DONE_KEEP_SECS);
    write_pending(ctx, &pending)?;

    let mut groups: BTreeMap<(String, String), Vec<Part>> = BTreeMap::new();
    for p in &pending.parts {
        groups.entry((p.slot.clone(), p.rid.clone())).or_default().push(p.clone());
    }
    let mut result = FetchResult { more: pulled.more, ..Default::default() };
    let mut lost_now = 0u64;
    for ((slot, rid), parts) in groups {
        let refs: Vec<&Part> = parts.iter().collect();
        let mut done = false;
        if let Some(sealed) = join(&dir, &refs) {
            if sealed.len() <= MAX_SEALED && sealed.starts_with(SEALED_MAGIC) {
                let joined = tempfile::Builder::new()
                    .prefix("join-")
                    .suffix(".sealed")
                    .tempfile_in(&dir)
                    .map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
                std::fs::write(joined.path(), &sealed).map_err(|e| WizardError::Pricing(format!("reports folder: {e}")))?;
                match crate::report_key::open_sealed_with_all_keys(ctx, joined.path()) {
                    Ok(json) => {
                        // Kept on this phone BEFORE the inbox is told to
                        // delete anything.
                        let (_, new) = keep_report(ctx, &json, &slot, "inbox")?;
                        if new {
                            result.new_reports += 1;
                        }
                        done = true;
                    }
                    // Only "no key here opens it" / "not a report" make a
                    // report wait (and, after 7 days, lost). Anything
                    // else (no key at all, a locked key store, an old
                    // helper) stops the fetch: nothing is given up.
                    Err(e) => match code_of(&e).as_deref() {
                        Some(crate::report_key::E_REPORT_NOT_OURS) | Some(crate::report_key::E_REPORT_NOT_A_REPORT) => {}
                        _ => return Err(e),
                    },
                }
            }
        }
        let first = parts.iter().map(|p| p.first_seen).min().unwrap_or(now);
        if !done && now - first > LOST_AFTER_SECS {
            lost_now += 1;
            result.lost += 1;
            done = true;
        }
        if done {
            for p in &parts {
                let _ = std::fs::remove_file(dir.join(format!("{}.part", p.id)));
                pending.to_ack.push(p.id.clone());
            }
            pending.done.push((slot.clone(), rid.clone(), now));
            if pending.done.len() > DONE_MAX {
                let cut = pending.done.len() - DONE_MAX;
                pending.done.drain(..cut);
            }
            pending.parts.retain(|q| !(q.slot == slot && parts.iter().any(|p| p.id == q.id)));
        } else {
            result.waiting += 1;
        }
    }
    write_pending(ctx, &pending)?;
    if ack(ctx, &url, &key, &pending.to_ack) {
        pending.to_ack.clear();
        write_pending(ctx, &pending)?;
    }
    let mut idx = read_index(ctx);
    idx.lost += lost_now;
    idx.last_fetch_unix = now;
    write_index(ctx, &idx)?;
    Ok(result)
}

/// The reports kept on this phone, newest first, each with the name of
/// the person its slot belongs to.
pub fn list(ctx: &WizardCtx) -> Result<Vec<InboxItem>> {
    let mut items: Vec<InboxItem> = read_index(ctx)
        .items
        .into_iter()
        .map(|i| {
            let tester = if !i.slot.is_empty() {
                crate::fieldtest_testers::name_of_slot(ctx, &i.slot)
            } else {
                crate::fieldtest_testers::name_of_slot_ref8(ctx, &i.slot_ref)
            };
            InboxItem {
                id: i.id,
                kind: i.kind,
                tester,
                slot_ref: i.slot_ref,
                trigger: i.trigger,
                made_at: i.made_at,
                received_at_unix: i.received_at_unix,
                source: i.source,
                short: i.short,
            }
        })
        .collect();
    items.sort_by(|a, b| b.received_at_unix.cmp(&a.received_at_unix).then(b.made_at.cmp(&a.made_at)));
    Ok(items)
}

/// One kept report's JSON, as opened.
pub fn get(ctx: &WizardCtx, id: &str) -> Result<String> {
    if !report_id_ok(id) {
        return Err(coded(E_INBOX_NO_REPORT, "no such report"));
    }
    std::fs::read_to_string(reports_dir(ctx).join(format!("{id}.json")))
        .map_err(|_| coded(E_INBOX_NO_REPORT, "no such report"))
}

/// Delete one kept report from this phone (the inbox no longer has it).
pub fn delete(ctx: &WizardCtx, id: &str) -> Result<()> {
    if !report_id_ok(id) {
        return Err(coded(E_INBOX_NO_REPORT, "no such report"));
    }
    let mut idx = read_index(ctx);
    idx.items.retain(|i| i.id != id);
    write_index(ctx, &idx)?;
    match std::fs::remove_file(reports_dir(ctx).join(format!("{id}.json"))) {
        Ok(()) => Ok(()),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(()),
        Err(e) => Err(WizardError::Pricing(format!("reports folder: {e}"))),
    }
}
