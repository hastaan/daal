//! The update notes (docs/update-ladder-v2.md §3, §4.1, §4.3;
//! specs/update-ladder-v2.md §4): the GitHub account, and the two
//! per-relay switches that write sealed notes where a person's phone
//! looks when every ordinary refresh address is blocked.
//!
//! # The GitHub account (Accounts page)
//!
//! [`github_connect`] checks a pasted key with `note-gittag check` (one
//! call to GitHub: who the key is, and whether it can make a public
//! repository and write to it) and keeps it under
//! [`GITHUB_ACCOUNT_ALIAS`], with the account's name (not a secret)
//! under [`GITHUB_LOGIN_ALIAS`] and what the page says about the key
//! (its kind, what it can do beyond what Daal needs, when it stops
//! working; no secret) under [`GITHUB_INFO_ALIAS`]. The publisher backup
//! carries the three; panic wipe erases them. [`github_disconnect`]
//! forgets them; relays that turned the switch on keep their own copy.
//!
//! # The switches
//!
//! * **Updates through GitHub** ([`gittag_on`], kind `gittag`): one
//!   public repository per relay under the account, named with random
//!   letters (nothing of the relay in it). Every write is one
//!   `note-gittag publish`: the repository's two files carry the full
//!   note (the signed freshness document and pack, sealed) or filler of
//!   the same size, and a new tag carries the micro note (the revealed
//!   standby key, sealed) or filler.
//! * **Updates through DNS** ([`dnsnote_on`], kind `dnsnote`): six A
//!   records in the Cloudflare account's zone, written by `note-dns
//!   publish`. They carry only the micro note, and only for named people
//!   (the helper refuses the Everyone audience).
//!
//! A switch's row is written `building` before anything is created and
//! becomes `ready` once the first write went through; a failed first
//! write leaves it `building`, and turning it on again is the retry.
//! Once a switch is `ready`, every person's file made from then on
//! carries the carriers member ([`carriers_member`], through
//! `addon_standby::people_secret_for_file`), so the phone knows where to
//! look. Files made before do not: those people need a new file.
//!
//! # When notes are written
//!
//! [`write_relay`] writes every switch of a relay. It runs
//!
//! * at the end of every event (`freshness::publish`, specs/
//!   update-ladder-v2.md §6.1 B1): the full note carries the note
//!   document the event signed (`freshness-note.<op>.json`, 15 days);
//! * after a switch to the standby (`addon_standby::promote`): the micro
//!   note reveals the key, the full note carries the new document;
//! * from [`tick`], when the app opens: a switch whose last write is
//!   from an earlier epoch (or failed) is written again, so filler moves
//!   with the epoch and a reveal stays readable (a reader tries this
//!   epoch and the one before). A GitHub switch whose relay has no
//!   usable note document runs one event first (B4), so a switch that
//!   was on before this build gets a real note the next time the app
//!   opens.
//!
//! A failed write never fails what called it. It is kept on the row
//! (`detail.last_error`, `last_try_at_unix`) and the switch says so.
//!
//! # Secrets
//!
//! The GitHub key, the Cloudflare key and the update secret reach the
//! helper on stdin only (`--creds-file -`), never argv, a file name, a
//! log line or a progress event. Nothing here logs the repository, the
//! zone, a note name or an address; the helpers print none of them.
//! Only the current people generation is ever written: a person removed
//! while holding an older one cannot read what is written after.

use std::path::PathBuf;

use base64::{engine::general_purpose::STANDARD as B64, Engine};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use zeroize::Zeroizing;

use crate::addons::{
    self, AddonKind, AddonOutcome, AddonProgress, AddonRemoveReport, AddonRow, AddonState, NewAddon,
};
use crate::cli_bridge::{verb_unknown, AddonCliRequest, BridgeError};
use crate::commands::{
    coded, custody_get_string, custody_has, custody_put, Result, WizardCtx, WizardError,
    E_DEPLOY_TOO_OLD,
};

/// The GitHub account's key, kept apart from any relay.
pub const GITHUB_ACCOUNT_ALIAS: &str = "daal.github.account.token";
/// The account's name on GitHub (not a secret; kept beside the key).
pub const GITHUB_LOGIN_ALIAS: &str = "daal.github.account.login";
/// What the page says about the key: `{"token_kind","extra","expires_at"}`
/// (not a secret).
pub const GITHUB_INFO_ALIAS: &str = "daal.github.account.info";
/// What the publisher backup carries and panic wipe erases.
pub const GITHUB_ACCOUNT_ALIASES: [&str; 3] =
    [GITHUB_ACCOUNT_ALIAS, GITHUB_LOGIN_ALIAS, GITHUB_INFO_ALIAS];

/// A relay's GitHub switch was turned on with no GitHub account. Nothing
/// was changed; the UI opens Accounts → GitHub.
pub const E_GITHUB_NO_ACCOUNT: &str = "E_GITHUB_NO_ACCOUNT";
/// GitHub refused a write: a permission the key lacks, a repository
/// that is not Daal's, another account. The tail starts with the
/// helper's code word (`missing_permission`, `repo_not_ours`, …).
pub const E_GITTAG_REFUSED: &str = "E_GITTAG_REFUSED";
/// GitHub could not be reached, answered with an error, or asked Daal to
/// wait (`rate_limited`). Trying again later is the fix.
pub const E_GITTAG_UNREACHABLE: &str = "E_GITTAG_UNREACHABLE";
/// Cloudflare refused the DNS write (`name_taken`, `zone_not_found`,
/// `not_authorised`).
pub const E_DNSNOTE_REFUSED: &str = "E_DNSNOTE_REFUSED";
/// Cloudflare could not be reached or answered with an error.
pub const E_DNSNOTE_UNREACHABLE: &str = "E_DNSNOTE_UNREACHABLE";
/// The relay has no signed pack yet, so it has no update secret to seal
/// notes with. The switch can be turned on once the relay is built.
pub const E_NOTES_NO_PACK: &str = "E_NOTES_NO_PACK";

/// Seconds in one note epoch (bundle.NoteEpochWeek): both labels are
/// weekly.
pub const EPOCH_SECONDS: i64 = 7 * 24 * 3600;

/// A failed write is tried again by [`tick`] once this much has passed.
pub const RETRY_AFTER_SECONDS: i64 = 10 * 60;

/// A note document is signed again by [`tick`] once it is this old
/// (LAD-5, specs/update-ladder-v2.md §6.3): each pass then leaves close
/// to 15 days on it, so a phone whose clock runs fast still takes it.
pub const RESIGN_AFTER_SECONDS: i64 = 24 * 3600;

/// A signing that failed with one of these codes cannot work again by
/// itself (PUB-5): `helper_too_old` needs another helper (an app
/// update), `pack_mismatch` another signed pack. The pass keeps what the
/// try saw (`NotesDetail::sign_failed_with`) and tries again only once
/// that changed, never every 10 minutes.
const SIGN_CODES_THAT_WAIT: [&str; 2] = ["helper_too_old", "pack_mismatch"];

/// When the helper's identity is not known, a waiting code is tried
/// again this long after the last try. A `pack_mismatch` for the same
/// pack is too (see [`due_for_document`]).
const STUCK_RETRY_SECONDS: i64 = 24 * 3600;

/// A re-sign of a document that is still usable, only due for its age
/// (LAD-5), is tried again this long after a pass's last try, not every
/// 10 minutes: each try spends a number and uploads to every mirror,
/// and the document still lives for about two weeks.
const AGED_RETRY_SECONDS: i64 = 6 * 3600;

/// PACK-Q4-RESEND: while an old address is kept, the pass sends the
/// update to the mirrors again once their last good upload is this old,
/// before its document runs out at 72 hours
/// (`freshness::MIRROR_DOCUMENT_TTL_SECS`), so a card that is safe stays
/// safe while the app is opened.
pub const RESEND_AFTER_SECONDS: i64 = 60 * 3600;

/// The slot a container is built with here. The gittag helper replaces
/// it with the note's own name (16 symbols, so the size does not move).
const SLOT_PLACEHOLDER: &str = "aaaaaaaaaaaaaaaa";
/// bundle.MaxFullNoteContainer.
const MAX_CONTAINER: usize = 65532;

// ---------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------

/// `wizard_github_connect`. No `Debug`: the token must never reach a
/// log line.
#[derive(Clone, Deserialize)]
pub struct GithubConnectInput {
    pub token: String,
}

/// What `note-gittag check` said about a key.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct GithubCheck {
    /// `ok` | `ok_broad` (works and can do more than Daal needs; kept) |
    /// `invalid` | `missing_permission` (`missing` names what) |
    /// `owner_mismatch` | `rate_limited` (GitHub asked to wait; try
    /// again later). Only `ok` and `ok_broad` are kept.
    pub verdict: String,
    pub stored: bool,
    /// The account the key belongs to.
    #[serde(default)]
    pub login: String,
    /// `classic` | `fine_grained` | `other`.
    #[serde(default)]
    pub token_kind: String,
    #[serde(default)]
    pub missing: Vec<String>,
    #[serde(default)]
    pub extra: Vec<String>,
    /// What one read cannot show (a fine-grained key's permissions); the
    /// first write names the one GitHub refuses.
    #[serde(default)]
    pub unproven: Vec<String>,
    /// RFC 3339, when GitHub says the key stops working; '' when never.
    #[serde(default)]
    pub expires_at: String,
    /// Seconds GitHub asked to wait (`rate_limited`).
    #[serde(default)]
    pub retry_after_s: i64,
}

impl GithubCheck {
    pub fn usable(&self) -> bool {
        matches!(self.verdict.as_str(), "ok" | "ok_broad")
    }
}

/// `wizard_github_account`: local, no network, no secret.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct GithubAccount {
    pub connected: bool,
    #[serde(default)]
    pub login: String,
    #[serde(default)]
    pub token_kind: String,
    /// What the kept key can do beyond what Daal needs.
    #[serde(default)]
    pub extra: Vec<String>,
    #[serde(default)]
    pub expires_at: String,
}

/// `wizard_addon_gittag_on` / `wizard_addon_dnsnote_on`.
#[derive(Debug, Clone, Deserialize)]
pub struct NotesOnInput {
    pub operator_id: i64,
}

/// `wizard_notes_tick`: what the app-open pass did.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct NotesTickReport {
    /// Switches written now.
    pub written: i64,
    /// Of those, how many failed (kept on the row; tried again later).
    pub failed: i64,
    /// Looks at a download address that changed what Daal knows about
    /// the file there (L2 of the pack-seen design). The Relays page reads
    /// its list again when this is above 0. Absent from an older build: 0.
    #[serde(default)]
    pub packs_seen: i64,
}

/// A switch's row detail. Public: nothing secret, nothing a censor would
/// not learn from the person's file. The UI reads `last_ok_at_unix`,
/// `last_try_at_unix`, `last_error`, `people_before`, `carried_document`,
/// `revealed`, `filler_reason`, `sign_code` and `people_behind`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
#[serde(default)]
pub struct NotesDetail {
    /// gittag: the repository `github.com/<owner>/<repo>`.
    pub owner: String,
    pub repo: String,
    /// gittag: the highest tag sequence this repository holds.
    pub seq: u64,
    /// dnsnote: the zone the records are written in.
    pub zone: String,
    /// The epoch of the last write that went through.
    pub epoch: u64,
    pub last_ok_at_unix: i64,
    pub last_try_at_unix: i64,
    /// '' after a write that went through; else the helper's code word.
    pub last_error: String,
    /// The last write revealed the standby key (else filler).
    pub revealed: bool,
    /// The last gittag write carried a freshness document.
    pub carried_document: bool,
    /// gittag: the hash of the signed pack the last write that went
    /// through carried a document for; '' when that note was filler, or
    /// the row was last written by a build before this field. The relay
    /// card reads it to say when a kept old address is safe to give back
    /// (design-2G A2): only a note for the CURRENT pack tells people the
    /// new address.
    pub carried_pack_sha: String,
    /// gittag: the last write that went through carried the signed pack
    /// itself inside the note, not only a document that names the pack
    /// address (decision D-B of 2026-12-09). With the pack inside, the note
    /// confirms on its own; without it, only while the pack is seen at
    /// `carried_pack_url` (lead answer Q2 of 2026-12-09). `None` on a row last written by a build before this field,
    /// read as not inside until the next write, which the app-open pass
    /// makes soon (see `due`).
    #[serde(skip_serializing_if = "Option::is_none")]
    pub carried_pack_inside: Option<bool>,
    /// gittag: the download address the document of the last write that
    /// went through names ('' when it names none, or the row was last
    /// written by a build before this field). A note without the pack
    /// inside brings it only while the pack is seen at that address and
    /// it is the current download address (lead answer Q2 of
    /// 2026-12-09). Absent reads as no address: not seen.
    pub carried_pack_url: String,
    /// Audiences written under (dnsnote: what removal takes down).
    pub audiences: Vec<String>,
    /// People on the relay when the switch was turned on, still without
    /// a file made since: they need a new file to use it. The length of
    /// `before_fps` when that list is kept; a row turned on before this
    /// build keeps the count it was given then.
    pub people_before: i64,
    /// Fingerprints of the people counted in `people_before`. Each goes
    /// when that person gets a file while the switch is on, or leaves
    /// the relay. Absent on a row turned on before this build.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub before_fps: Option<Vec<String>>,
    /// gittag: why the last full note written was filler, '' when it
    /// carried a document (specs/update-ladder-v2.md §6.1, [`container`]).
    /// Always '' on a dnsnote row.
    pub filler_reason: String,
    /// gittag: the code of the last note-document signing that failed;
    /// '' after one that signed. Kept here because signing and writing
    /// happen at different times, and the app may close in between.
    pub sign_code: String,
    /// What a signing that failed with a code that cannot change by
    /// itself saw (PUB-5): the helper's identity for `helper_too_old`,
    /// the signed pack's hash for `pack_mismatch`; '' otherwise.
    pub sign_failed_with: String,
    /// People on the relay whose file is of an older people generation:
    /// they cannot open this note until they get a new file (§6.1 B7).
    pub people_behind: i64,
    /// gittag: when the app-open pass last started an event to sign the
    /// note document, set before the event runs; 0 again once a signing
    /// goes through. An event that stops before signing (a key that
    /// cannot be read, a list that cannot be read) then still counts as
    /// a try ([`due_for_document`]).
    pub doc_try_at_unix: i64,
}

// ---------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------

fn progress(op: i64, kind: AddonKind, step: &str, state: &str, detail: &str) -> AddonProgress {
    AddonProgress {
        operator_id: op,
        kind,
        step: step.into(),
        state: state.into(),
        detail: detail.into(),
    }
}

fn kept(ctx: &WizardCtx, alias: &str) -> Result<Option<Zeroizing<String>>> {
    match custody_get_string(ctx, alias) {
        Ok(t) if !t.trim().is_empty() => Ok(Some(t)),
        Ok(_) => Ok(None),
        Err(WizardError::Coded(c)) if c.starts_with(crate::commands::E_SECRET_MISSING) => Ok(None),
        Err(e) => Err(e),
    }
}

fn str_list(v: &Value, key: &str) -> Vec<String> {
    v.get(key)
        .and_then(Value::as_array)
        .map(|a| a.iter().filter_map(|x| x.as_str().map(str::to_string)).collect())
        .unwrap_or_default()
}

fn s(v: &Value, key: &str) -> String {
    v.get(key).and_then(Value::as_str).unwrap_or("").to_string()
}

/// The first JSON object in a helper's failure text: the note verbs put
/// their `{"ok":false,"code":…}` there (`cli_bridge` keeps a note verb's
/// stdout on every failing exit).
fn json_in(text: &str) -> Option<Value> {
    let start = text.find('{')?;
    serde_json::Deserializer::from_str(&text[start..])
        .into_iter::<Value>()
        .next()?
        .ok()
        .filter(Value::is_object)
}

/// One note verb, its creds JSON on stdin. Ok: the success JSON. Err:
/// (exit status, the failure JSON or `{}`), or a bridge failure that is
/// not the verb's own answer.
fn run_note(
    ctx: &WizardCtx,
    verb: &str,
    sub: &str,
    creds: &Value,
) -> std::result::Result<Value, NoteFail> {
    let body = Zeroizing::new(serde_json::to_vec(creds).unwrap_or_default());
    let req = AddonCliRequest {
        args: vec![verb.to_string(), sub.to_string(), "--creds-file".into(), "-".into()],
        secret_files: Vec::new(),
        stdin: &body,
        progress: false,
    };
    match ctx.cli.run_addon(req, &mut |_| {}) {
        Ok(out) => serde_json::from_slice::<Value>(&out)
            .map_err(|_| NoteFail::Unreadable(WizardError::Subprocess(format!("{verb}: unreadable answer")))),
        Err(e) if verb_unknown(&e) => Err(NoteFail::Bridge(coded(
            E_DEPLOY_TOO_OLD,
            format!("the setup helper bundled with this app has no {verb}"),
        ))),
        Err(BridgeError::SubprocessFailed { rc, stderr }) => {
            Err(NoteFail::Verb {
                rc,
                answer: json_in(&stderr).unwrap_or_else(|| json!({})),
                crashed: crate::freshness::go_helper_crashed(&stderr),
            })
        }
        Err(e) => Err(NoteFail::Bridge(WizardError::Subprocess(crate::freshness::redact_detail(
            &e.to_string(),
        )))),
    }
}

enum NoteFail {
    /// The verb answered with a failure (its JSON, or `{}`). `crashed`:
    /// the helper's stderr is a Go crash (a panic exits 2 too).
    Verb { rc: i32, answer: Value, crashed: bool },
    /// The helper could not be asked, or did not know the verb: it wrote
    /// nothing.
    Bridge(WizardError),
    /// The helper exited 0 with an answer that does not read: it may
    /// have done its work.
    Unreadable(WizardError),
}

impl NoteFail {
    /// The stable code word kept on the row.
    fn word(&self) -> String {
        match self {
            NoteFail::Verb { answer, rc, .. } => {
                let c = s(answer, "code");
                if c.is_empty() {
                    format!("exit_{rc}")
                } else {
                    c
                }
            }
            NoteFail::Bridge(WizardError::Coded(c)) if c.starts_with(E_DEPLOY_TOO_OLD) => {
                "helper_too_old".into()
            }
            NoteFail::Bridge(_) | NoteFail::Unreadable(_) => "helper".into(),
        }
    }

    /// Whether a failed gittag publish may still have written the tag
    /// phones find the note by. False only on facts: a refusal GitHub or
    /// the helper gave before the tag write, or a helper that could not
    /// be asked. `network`, `github` and an exit with no code word are
    /// unknown (the tag write is the last step, and its answer may be
    /// what was lost), and so is a word a later helper adds.
    ///
    /// A helper of this wave also says `tag_tried` on the failure line
    /// (design-2G D1). `false` is a fact: the request that makes the tag
    /// was never sent, so nothing reached a phone. `true`, or a line
    /// without it (an older helper), keeps the rule above: the move must
    /// stay on the side that keeps the old address answering.
    fn gittag_may_have_written(&self) -> bool {
        match self {
            NoteFail::Bridge(_) => false,
            NoteFail::Unreadable(_) => true,
            NoteFail::Verb { rc, answer, crashed } => {
                let code = s(answer, "code");
                if code.is_empty() {
                    // Exit 2 with no answer is a usage error, before any
                    // call to GitHub (cli_note_gittag.go). A Go panic
                    // exits 2 with no answer too, and code runs after the
                    // tag is made (review G-7): unknown, like any crash.
                    return *rc != 2 || *crashed;
                }
                if answer.get("tag_tried").and_then(Value::as_bool) == Some(false) {
                    return false;
                }
                !matches!(
                    code.as_str(),
                    "bad_input"
                        | "invalid_token"
                        | "missing_permission"
                        | "repo_private"
                        | "repo_archived"
                        | "repo_not_ours"
                        | "repo_unseen"
                        | "other_account"
                        | "seq_behind"
                        // GitHub answered 429/403 on a call; the tag write
                        // is the last call and an answered one is not lost.
                        | "rate_limited"
                        // The tag name is already on another commit.
                        | "tag_taken"
                )
            }
        }
    }
}

fn gittag_err(f: NoteFail) -> WizardError {
    match f {
        NoteFail::Bridge(e) | NoteFail::Unreadable(e) => e,
        NoteFail::Verb { answer, .. } => {
            let code = s(&answer, "code");
            let missing = str_list(&answer, "missing").join(", ");
            let tail = if missing.is_empty() { code.clone() } else { format!("{code}: {missing}") };
            match code.as_str() {
                "invalid_token" | "missing_permission" | "repo_private" | "repo_archived"
                | "repo_not_ours" | "repo_unseen" | "other_account" | "bad_input" => {
                    coded(E_GITTAG_REFUSED, tail)
                }
                _ => coded(E_GITTAG_UNREACHABLE, if tail.is_empty() { "github".into() } else { tail }),
            }
        }
    }
}

fn dns_err(f: NoteFail) -> WizardError {
    match f {
        NoteFail::Bridge(e) | NoteFail::Unreadable(e) => e,
        NoteFail::Verb { rc, answer, .. } => {
            let code = s(&answer, "code");
            if rc == 4 || !code.is_empty() {
                coded(E_DNSNOTE_REFUSED, if code.is_empty() { "refused".into() } else { code })
            } else {
                coded(E_DNSNOTE_UNREACHABLE, format!("exit {rc}"))
            }
        }
    }
}

fn detail_of(row: &AddonRow) -> NotesDetail {
    serde_json::from_value(row.detail.clone()).unwrap_or_default()
}

fn save_detail(ctx: &WizardCtx, id: i64, d: &NotesDetail) -> Result<()> {
    addons::set_detail(ctx, id, &serde_json::to_value(d).unwrap_or_else(|_| json!({})))
}

fn row_for(ctx: &WizardCtx, op: i64, kind: AddonKind) -> Result<Option<AddonRow>> {
    Ok(addons::list(ctx, op)?.into_iter().find(|r| r.kind == kind))
}

/// The fingerprints of the people on the relay now.
fn people_fps_now(ctx: &WizardCtx, op: i64) -> Vec<String> {
    ctx.db
        .list_recipients(op)
        .map(|v| {
            v.into_iter()
                .filter(|r| r.revoked_at_unix == 0)
                .map(|r| r.fingerprint_hex)
                .collect()
        })
        .unwrap_or_default()
}

/// Twelve lowercase letters and digits: a repository name with nothing
/// of the relay, the publisher or Daal in it.
fn random_repo() -> String {
    const A: &[u8; 32] = b"abcdefghijklmnopqrstuvwxyz234567";
    let mut b = [0u8; 12];
    rand::rngs::OsRng.fill_bytes(&mut b);
    // The first symbol is a letter, so the name never reads as a number.
    b.iter()
        .enumerate()
        .map(|(i, x)| {
            let v = (*x as usize) % if i == 0 { 26 } else { 32 };
            A[v] as char
        })
        .collect()
}

pub(crate) fn epoch_at(now: i64) -> u64 {
    if now <= 0 {
        0
    } else {
        (now / EPOCH_SECONDS) as u64
    }
}

/// The people secret every write seals under, or `E_NOTES_NO_PACK`.
fn secret(ctx: &WizardCtx, op: i64) -> Result<(Zeroizing<String>, String)> {
    match crate::addon_standby::current_people_secret(ctx, op)? {
        Some((u, audience)) => Ok((Zeroizing::new(B64.encode(&u[..])), audience)),
        None => Err(coded(E_NOTES_NO_PACK, "this relay has no signed pack yet")),
    }
}

/// The revealed standby key, with its commitment: `(26 symbols, commit)`.
fn reveal(ctx: &WizardCtx, op: i64) -> Option<(String, String)> {
    let k = crate::addon_standby::revealed_key(ctx, op)?;
    Some((
        crate::addon_standby::key_symbols(&k),
        crate::addon_standby::standby_commit(&k),
    ))
}

// ---------------------------------------------------------------------
// The carriers member
// ---------------------------------------------------------------------

/// Kept once a relay's note switch has been on (not a secret; erased by
/// panic wipe): with every switch off again, the next file carries
/// `{"v":1}` so the phone forgets the repository and the zone.
pub fn notes_ever_on_alias(op: i64) -> String {
    format!("daal.notes.ever_on.{op}")
}

fn mark_ever_on(ctx: &WizardCtx, op: i64) {
    if !custody_has(ctx, &notes_ever_on_alias(op)) {
        let _ = custody_put(ctx, &notes_ever_on_alias(op), b"1");
    }
}

/// The carriers member a person's file made now carries: one entry per
/// switch that is on (`ready`). With none on: `{"v":1}` when a switch was
/// ever on for this relay (it clears what the phone holds; absent would
/// keep it), else None, so a relay that never had one makes exactly the
/// files it made before.
pub fn carriers_member(ctx: &WizardCtx, op: i64) -> Option<Value> {
    let rows = addons::list(ctx, op).ok()?;
    let mut m = serde_json::Map::new();
    m.insert("v".into(), json!(1));
    for r in rows.iter().filter(|r| r.state == AddonState::Ready) {
        let d = detail_of(r);
        match r.kind {
            AddonKind::Gittag if !d.owner.is_empty() && !d.repo.is_empty() => {
                m.insert("gittag".into(), json!({"owner": d.owner, "repo": d.repo}));
            }
            AddonKind::Dnsnote if !d.zone.is_empty() => {
                m.insert("dns".into(), json!({"zone": d.zone}));
            }
            _ => {}
        }
    }
    if m.len() == 1 && !custody_has(ctx, &notes_ever_on_alias(op)) {
        None
    } else {
        Some(Value::Object(m))
    }
}

/// Everyone on the relay holds a new file (refile said all done): no
/// switch's "people need a new file" line stands any more.
pub fn clear_people_before(ctx: &WizardCtx, op: i64) {
    let Ok(rows) = addons::list(ctx, op) else { return };
    for r in rows
        .iter()
        .filter(|r| matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote))
    {
        let mut d = detail_of(r);
        if d.people_before != 0 || d.before_fps.as_ref().is_some_and(|l| !l.is_empty()) {
            d.people_before = 0;
            if d.before_fps.is_some() {
                d.before_fps = Some(Vec::new());
            }
            let _ = save_detail(ctx, r.id, &d);
        }
    }
    refresh_people_behind(ctx, op);
}

/// Count again, on the relay's note rows, the people who cannot open
/// the note (§6.1 B7). A note write counts them too, but the count also
/// drops when a person gets a new file, and the next write may be a
/// week away: a line that keeps saying "2 people need a new file" after
/// they got one sends the publisher to make new files for everyone,
/// which stops the ones just handed out.
///
/// Called after a file is made, after "new files for everyone", and
/// after a person is removed (recipient_revoke, the restore answer
/// "removed"): a removal moves the relay to the next people generation,
/// and the people left are then behind until they get a new file. The
/// address-change sheet reads this number before a move. It also drops
/// a person who left from the people counted in `people_before`.
pub(crate) fn refresh_people_behind(ctx: &WizardCtx, op: i64) {
    let Ok(rows) = addons::list(ctx, op) else { return };
    if !rows
        .iter()
        .any(|r| matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote))
    {
        return;
    }
    // Not known (custody unreadable, damaged state): keep what is stored
    // rather than show "nobody".
    let behind = crate::addon_standby::people_behind(ctx, op);
    let people: Option<std::collections::BTreeSet<String>> = ctx
        .db
        .list_recipients(op)
        .ok()
        .map(|v| v.into_iter().filter(|r| r.revoked_at_unix == 0).map(|r| r.fingerprint_hex).collect());
    for r in rows
        .iter()
        .filter(|r| matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote))
    {
        let mut d = detail_of(r);
        let before = d.clone();
        if let Some(n) = behind {
            d.people_behind = n;
        }
        migrate_before_fps(ctx, r, &mut d);
        if let (Some(list), Some(people)) = (d.before_fps.as_mut(), people.as_ref()) {
            list.retain(|fp| people.contains(fp));
            d.people_before = list.len() as i64;
        }
        if d != before {
            let _ = save_detail(ctx, r.id, &d);
        }
    }
}

/// A file was just made for `fp` on relay `op` (`record_holder`). While a
/// switch is on, that file carries the switch, so the person no longer
/// counts among the people who need a new file for it (review S-12).
/// A row from before the list gets one first ([`legacy_before_fps`]).
pub(crate) fn person_got_file(ctx: &WizardCtx, op: i64, fp: &str) {
    let Ok(rows) = addons::list(ctx, op) else { return };
    for r in rows.iter().filter(|r| {
        matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote) && r.state == AddonState::Ready
    }) {
        let mut d = detail_of(r);
        let migrated = migrate_before_fps(ctx, r, &mut d);
        let Some(list) = d.before_fps.as_mut() else { continue };
        let n = list.len();
        list.retain(|v| v != fp);
        if list.len() != n || migrated {
            d.people_before = list.len() as i64;
            let _ = save_detail(ctx, r.id, &d);
        }
    }
}

/// Is `fp` among the people a note switch that is on counts as needing a
/// new file (`before_fps`: they had a file when it went on and have not
/// had one since)? The same people the switch's «N people need a new
/// file» line counts, so the person's row says it too and «Send» does not
/// hand out the file without the update place (FT walk 2026-12-14,
/// finding b). A row from before the list answers with the list it would
/// be given ([`legacy_before_fps`]).
pub(crate) fn person_before_switch(ctx: &WizardCtx, op: i64, fp: &str) -> bool {
    let Ok(rows) = addons::list(ctx, op) else { return false };
    rows.iter()
        .filter(|r| matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote) && r.state == AddonState::Ready)
        .any(|r| {
            let d = detail_of(r);
            match &d.before_fps {
                Some(list) => list.iter().any(|v| v == fp),
                None => legacy_before_fps(ctx, r, &d).is_some_and(|l| l.iter().any(|v| v == fp)),
            }
        })
}

/// S-12-LEGACY (KEPT-PEOPLE-OLD-ROW): a row turned on before
/// `before_fps` keeps `people_before` as a bare count, which a new file
/// for each person never lowered. Its list is rebuilt as the people on
/// the relay now who were added by the time the switch was turned on
/// (`created_at_unix`). That is never fewer than the people who still
/// need a new file (it may hold someone who got one since, from before
/// this build), and from then on each new file and each removal drops
/// one, as on a newer row. None: no list is needed (a count of 0, or a
/// row that keeps one) or the people cannot be read.
fn legacy_before_fps(ctx: &WizardCtx, row: &AddonRow, d: &NotesDetail) -> Option<Vec<String>> {
    if d.before_fps.is_some() || d.people_before <= 0 {
        return None;
    }
    let people = ctx.db.list_recipients(row.operator_id).ok()?;
    Some(
        people
            .into_iter()
            .filter(|p| p.revoked_at_unix == 0 && p.provisioned_at_unix <= row.created_at_unix)
            .map(|p| p.fingerprint_hex)
            .collect(),
    )
}

/// Give a row from before `before_fps` its list ([`legacy_before_fps`]),
/// with `people_before` its length. True when it changed `d`.
fn migrate_before_fps(ctx: &WizardCtx, row: &AddonRow, d: &mut NotesDetail) -> bool {
    match legacy_before_fps(ctx, row, d) {
        Some(list) => {
            d.people_before = list.len() as i64;
            d.before_fps = Some(list);
            true
        }
        None => false,
    }
}

// ---------------------------------------------------------------------
// The GitHub account
// ---------------------------------------------------------------------

pub fn github_connect(
    ctx: &WizardCtx,
    mut input: GithubConnectInput,
    on_progress: &mut dyn FnMut(AddonProgress),
) -> Result<GithubCheck> {
    let token = Zeroizing::new(std::mem::take(&mut input.token).trim().to_string());
    if token.is_empty() {
        return Err(WizardError::EmptyToken);
    }
    on_progress(progress(0, AddonKind::Gittag, "token", "running", ""));
    let creds = json!({ "token": token.as_str() });
    let v = match run_note(ctx, "note-gittag", "check", &creds) {
        Ok(v) => v,
        Err(NoteFail::Verb { answer, rc, .. }) => {
            let code = s(&answer, "code");
            match code.as_str() {
                "invalid_token" | "bad_input" => json!({"verdict": "invalid"}),
                "missing_permission" => {
                    json!({"verdict": "missing_permission", "missing": answer.get("missing").cloned().unwrap_or(json!([]))})
                }
                "rate_limited" => json!({
                    "verdict": "rate_limited",
                    "retry_after_s": answer.get("retry_after_s").cloned().unwrap_or(json!(0))
                }),
                _ => {
                    on_progress(progress(0, AddonKind::Gittag, "token", "failed", ""));
                    return Err(coded(
                        E_GITTAG_UNREACHABLE,
                        if code.is_empty() { format!("exit {rc}") } else { code },
                    ));
                }
            }
        }
        Err(NoteFail::Bridge(e) | NoteFail::Unreadable(e)) => {
            on_progress(progress(0, AddonKind::Gittag, "token", "failed", ""));
            return Err(e);
        }
    };
    let mut check = GithubCheck {
        verdict: {
            let v = s(&v, "verdict");
            if v.is_empty() {
                "invalid".into()
            } else {
                v
            }
        },
        stored: false,
        login: s(&v, "login"),
        token_kind: s(&v, "token_kind"),
        missing: str_list(&v, "missing"),
        extra: str_list(&v, "extra"),
        unproven: str_list(&v, "unproven"),
        expires_at: s(&v, "expires_at"),
        retry_after_s: v.get("retry_after_s").and_then(Value::as_i64).unwrap_or(0),
    };
    if check.usable() && !owner_ok(&check.login) {
        // A key GitHub accepted for a name Daal cannot write a carriers
        // member with (an organisation, a bot): refused, never kept.
        check.verdict = "invalid".into();
    }
    if check.usable() {
        custody_put(ctx, GITHUB_ACCOUNT_ALIAS, token.as_bytes())?;
        custody_put(ctx, GITHUB_LOGIN_ALIAS, check.login.as_bytes())?;
        let info = json!({
            "token_kind": check.token_kind,
            "extra": check.extra,
            "expires_at": check.expires_at,
        });
        custody_put(ctx, GITHUB_INFO_ALIAS, info.to_string().as_bytes())?;
        check.stored = true;
        on_progress(progress(0, AddonKind::Gittag, "token", "ok", ""));
    } else {
        on_progress(progress(0, AddonKind::Gittag, "token", "failed", &check.verdict));
    }
    Ok(check)
}

/// bundle.GitOwnerOK: 1–39 of letters, digits and single inner hyphens.
pub(crate) fn owner_ok(o: &str) -> bool {
    let b = o.as_bytes();
    !b.is_empty()
        && b.len() <= 39
        && b.iter().all(|c| c.is_ascii_alphanumeric() || *c == b'-')
        && b[0] != b'-'
        && b[b.len() - 1] != b'-'
        && !o.contains("--")
}

pub fn github_account(ctx: &WizardCtx) -> Result<GithubAccount> {
    if !custody_has(ctx, GITHUB_ACCOUNT_ALIAS) {
        return Ok(GithubAccount::default());
    }
    let login = kept(ctx, GITHUB_LOGIN_ALIAS)?.map(|l| l.trim().to_string()).unwrap_or_default();
    let info: Value = kept(ctx, GITHUB_INFO_ALIAS)?
        .and_then(|i| serde_json::from_str(&i).ok())
        .unwrap_or_else(|| json!({}));
    Ok(GithubAccount {
        connected: true,
        login,
        token_kind: s(&info, "token_kind"),
        extra: str_list(&info, "extra"),
        expires_at: s(&info, "expires_at"),
    })
}

/// Forget the account key. Relays keep their own copy, so a switch that
/// is on keeps writing until it is turned off.
pub fn github_disconnect(ctx: &WizardCtx) -> Result<()> {
    for a in GITHUB_ACCOUNT_ALIASES {
        let _ = ctx.custody.forget(a);
    }
    Ok(())
}

/// The key a relay's GitHub switch writes with: the account's when one
/// is kept (and the relay's copy follows it), else the relay's copy.
fn github_token(ctx: &WizardCtx, row: &AddonRow) -> Result<Option<Zeroizing<String>>> {
    if let Some(t) = kept(ctx, GITHUB_ACCOUNT_ALIAS)? {
        let alias = addons::secret_alias(row.id, AddonKind::Gittag);
        let same = kept(ctx, &alias)?.map(|c| c.as_str() == t.as_str()).unwrap_or(false);
        if !same {
            custody_put(ctx, &alias, t.as_bytes())?;
            if row.secret_alias != alias {
                addons::set_secret_alias(ctx, row.id, &alias)?;
            }
        }
        return Ok(Some(t));
    }
    if row.secret_alias.is_empty() {
        return Ok(None);
    }
    kept(ctx, &row.secret_alias)
}

// ---------------------------------------------------------------------
// The full note's container
// ---------------------------------------------------------------------

/// The container staged for one write, removed when dropped.
struct Staged(PathBuf);

impl Drop for Staged {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

/// The relay's note document as it stands on disk (§6.1 B3).
enum NoteDoc {
    /// It names the current signed pack and has not expired: the bytes
    /// and the parsed document.
    Usable(Vec<u8>, Value),
    /// It names the current signed pack and has expired.
    Expired,
    /// None on disk, unreadable, or it names another pack.
    Missing,
}

fn note_doc(ctx: &WizardCtx, op: i64, want_sha: &str) -> NoteDoc {
    let Ok(doc) = std::fs::read(crate::freshness::note_document_path(ctx, op)) else {
        return NoteDoc::Missing;
    };
    let Ok(dv) = serde_json::from_slice::<Value>(&doc) else {
        return NoteDoc::Missing;
    };
    if want_sha.is_empty() || !s(&dv, "current_bundle_sha256").eq_ignore_ascii_case(want_sha) {
        return NoteDoc::Missing;
    }
    let not_after = s(&dv, "not_after");
    if !not_after.is_empty() {
        let end = time::OffsetDateTime::parse(&not_after, &time::format_description::well_known::Rfc3339)
            .map(|t| t.unix_timestamp());
        match end {
            Ok(t) if t > (ctx.clock)() => {}
            _ => return NoteDoc::Expired,
        }
    }
    NoteDoc::Usable(doc, dv)
}

/// Whether relay `op` has a usable note document: one that names its
/// signed pack and has not expired. Read from the files, never from a
/// row, because a row written by an older build has no reason on it.
pub(crate) fn has_usable_note_document(ctx: &WizardCtx, op: i64) -> bool {
    let want = ctx
        .db
        .get(op)
        .ok()
        .and_then(|r| r.signed_sbp_sha256)
        .unwrap_or_default();
    matches!(note_doc(ctx, op, &want), NoteDoc::Usable(..))
}

/// One string member as JSON (`"..."`, escaped).
fn jstr(v: &str) -> String {
    serde_json::to_string(v).unwrap_or_else(|_| "\"\"".into())
}

/// The container bytes. Built by hand, members in alphabetical order:
/// the shared vector pins the bytes (`container-app.json`), and the
/// order of a serde map depends on a feature another crate may switch
/// on.
fn container_bytes(doc: &[u8], pack: Option<&[u8]>, key: Option<&str>) -> Vec<u8> {
    let mut out = String::with_capacity(doc.len() * 4 / 3 + pack.map_or(0, |p| p.len() * 4 / 3) + 128);
    out.push_str("{\"freshness\":");
    out.push_str(&jstr(&B64.encode(doc)));
    out.push_str(",\"kind\":\"daal-refresh-v2\"");
    if let Some(p) = pack {
        out.push_str(",\"pack\":");
        out.push_str(&jstr(&B64.encode(p)));
    }
    out.push_str(",\"slot\":");
    out.push_str(&jstr(SLOT_PLACEHOLDER));
    if let Some(k) = key {
        out.push_str(",\"standby_key\":");
        out.push_str(&jstr(k));
    }
    out.push('}');
    out.into_bytes()
}

/// A daal-refresh-v2 container of the relay's note document (the one
/// the last event signed, `freshness-note.<op>.json`), with the signed
/// pack it names when that fits, and the revealed standby key. Else the
/// reason the full note is filler (the `filler_reason` words of §6.1).
/// The first line of B3 that holds wins.
///
/// Ok carries the pack hash the container was built for beside the
/// bytes, so the row can say which pack the note carried
/// (`carried_pack_sha`) and the two cannot differ, whether the pack
/// itself rode inside (`carried_pack_inside`), and the download address
/// the document names (`carried_pack_url`, '' when none).
fn container(
    ctx: &WizardCtx,
    op: i64,
    key: Option<&str>,
) -> std::result::Result<(Vec<u8>, String, bool, String), &'static str> {
    let row = ctx.db.get(op).map_err(|_| "no_signed_pack")?;
    // 1. No signed pack is recorded.
    let want = row
        .signed_sbp_sha256
        .clone()
        .filter(|s| !s.is_empty())
        .ok_or("no_signed_pack")?;
    let pack_path = crate::freshness::default_signed_pack_path(ctx, op);
    // 2. The signed pack is past its end date: no phone would take it.
    // Read from the file: packs signed by an older build end after 30
    // days, not 180.
    if let Some(end) = crate::relay_identity::signed_pack_expires_at(&pack_path) {
        if end <= (ctx.clock)() {
            return Err("pack_expired");
        }
    }
    let detail = row_for(ctx, op, AddonKind::Gittag)
        .ok()
        .flatten()
        .map(|r| detail_of(&r))
        .unwrap_or_default();
    match note_doc(ctx, op, &want) {
        // 3. A document for the current pack that has not expired.
        NoteDoc::Usable(doc, dv) => {
            let pack = std::fs::read(&pack_path).ok().filter(|p| {
                use sha2::Digest;
                hex::encode(sha2::Sha256::digest(p)).eq_ignore_ascii_case(&want)
            });
            let url = s(&dv, "current_signed_url");
            if let Some(p) = &pack {
                let out = container_bytes(&doc, Some(p), key);
                if out.len() <= MAX_CONTAINER {
                    return Ok((out, want, true, url));
                }
            }
            if url.is_empty() {
                // A notes-only document with no pack beside it gives a
                // phone nothing to apply and nothing to dial.
                return Err(if pack.is_none() { "signed_pack_changed" } else { "pack_too_big" });
            }
            // The document names an address: the phone fetches the
            // pack from there.
            let out = container_bytes(&doc, None, key);
            if out.len() <= MAX_CONTAINER {
                Ok((out, want, false, url))
            } else {
                Err("pack_too_big")
            }
        }
        // 4. The last signing failed, and left nothing usable.
        _ if detail.sign_code == "pack_too_big" => Err("pack_too_big"),
        _ if !detail.sign_code.is_empty() => Err("sign_failed"),
        // 5. A document for the current pack that has expired.
        NoteDoc::Expired => Err("document_expired"),
        // 6. None for the current pack.
        NoteDoc::Missing => Err("no_document"),
    }
}

fn stage_container(ctx: &WizardCtx, op: i64, bytes: &[u8]) -> Result<Staged> {
    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Validation(format!("mkdir staging: {e}")))?;
    let p = ctx.staging_dir.join(format!("{op}.note.container.json"));
    // It holds the plain standby key: made 0600 from the first byte, never
    // written into a file of the default mode.
    let _ = std::fs::remove_file(&p);
    let mut o = std::fs::OpenOptions::new();
    o.write(true).create_new(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        o.mode(0o600);
    }
    let staged = {
        use std::io::Write;
        let mut file = o
            .open(&p)
            .map_err(|e| WizardError::Validation(format!("write the note container: {e}")))?;
        let staged = Staged(p);
        file.write_all(bytes)
            .map_err(|e| WizardError::Validation(format!("write the note container: {e}")))?;
        staged
    };
    Ok(staged)
}

// ---------------------------------------------------------------------
// Writing
// ---------------------------------------------------------------------

/// What one gittag write did, taken from the write itself (not from the
/// row read again later). The rotation decides from it whether a note
/// that names the new pack may have left the device
/// (`commands::publish_freshness_after_rotate`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct GittagWrite {
    /// The helper answered that the note was written.
    pub ok: bool,
    /// The note of this write carried a document (a container was made).
    pub had_container: bool,
    /// The write failed, but the tag may have been written anyway (see
    /// `NoteFail::gittag_may_have_written`). False after `ok`.
    pub may_have_written: bool,
    /// '' after `ok`; else the code word kept on the row.
    pub word: String,
    /// Why the note carried no document ('' when it carried one or the
    /// write did not get that far).
    pub filler_reason: String,
    /// The note's container held the signed pack itself, not only a
    /// document that names the pack address (D-B, 2026-12-09).
    pub pack_inside: bool,
    /// The download address the container's document names ('' when it
    /// names none or no container was made). Set before the helper call,
    /// like `pack_inside`.
    pub pack_url: String,
}

/// One gittag write. Ok: the row's detail after it.
fn write_gittag(ctx: &WizardCtx, row: &AddonRow) -> Result<NotesDetail> {
    write_gittag_facts(ctx, row).0
}

fn write_gittag_facts(ctx: &WizardCtx, row: &AddonRow) -> (Result<NotesDetail>, GittagWrite) {
    let op = row.operator_id;
    let mut d = detail_of(row);
    let mut facts = GittagWrite::default();
    // Each attempt's word is its own: the row still carries the last
    // attempt's, and one that fails before the helper runs would
    // otherwise log (and keep) that older word.
    d.last_error.clear();
    let now = (ctx.clock)();
    let res = (|| -> Result<Value> {
        let token = github_token(ctx, row)?
            .ok_or_else(|| coded(E_GITHUB_NO_ACCOUNT, "no GitHub key is kept for this relay"))?;
        let (u, audience) = secret(ctx, op)?;
        let reveal = reveal(ctx, op);
        let (staged, filler_reason, carried_sha, inside, carried_url) =
            match container(ctx, op, reveal.as_ref().map(|(k, _)| k.as_str())) {
                Ok((b, sha, inside, url)) => (Some(stage_container(ctx, op, &b)?), "", sha, inside, url),
                Err(reason) => (None, reason, String::new(), false, String::new()),
            };
        facts.had_container = staged.is_some();
        facts.pack_inside = staged.is_some() && inside;
        facts.pack_url = carried_url.clone();
        facts.filler_reason = filler_reason.to_string();
        let mut seq = d.seq.saturating_add(1).max(1);
        for _ in 0..2 {
            let mut creds = json!({
                "token": token.as_str(),
                "owner": d.owner,
                "repo": d.repo,
                "update_secret": u.as_str(),
                "update_audience": audience,
                "seq": seq,
            });
            if let Some((k, commit)) = &reveal {
                creds["standby_key"] = json!(k);
                creds["standby_commit"] = json!(commit);
            }
            if let Some(st) = &staged {
                creds["container_path"] = json!(st.0.to_string_lossy());
            }
            match run_note(ctx, "note-gittag", "publish", &creds) {
                Ok(v) => {
                    d.carried_document = staged.is_some();
                    d.carried_pack_sha = carried_sha.clone();
                    d.carried_pack_inside = Some(staged.is_some() && inside);
                    d.carried_pack_url = carried_url.clone();
                    d.filler_reason = filler_reason.to_string();
                    d.revealed = reveal.is_some();
                    if !d.audiences.contains(&audience) {
                        d.audiences.push(audience.clone());
                    }
                    return Ok(v);
                }
                Err(NoteFail::Verb { answer, .. }) if s(&answer, "code") == "seq_behind" => {
                    let high = answer.get("highest_seq").and_then(Value::as_u64).unwrap_or(seq);
                    seq = high.saturating_add(1);
                }
                Err(f) => {
                    d.last_error = f.word();
                    facts.may_have_written = f.gittag_may_have_written();
                    return Err(gittag_err(f));
                }
            }
        }
        d.last_error = "seq_behind".into();
        Err(coded(E_GITTAG_UNREACHABLE, "seq_behind"))
    })();
    d.last_try_at_unix = now;
    // Counted after the helper's network call, just before the save: a
    // file given meanwhile (record_holder counts again) must not be
    // overwritten with the number from before the call. Not known keeps
    // the stored number.
    if let Some(n) = crate::addon_standby::people_behind(ctx, op) {
        d.people_behind = n;
    }
    keep_people_before_now(ctx, row.id, &mut d);
    match &res {
        Ok(v) => {
            let reason = s(v, "reason");
            let word = if reason.is_empty() { "ok".to_string() } else { reason };
            log_write(op, AddonKind::Gittag, &word, write_changed(AddonKind::Gittag, v));
        }
        Err(e) => {
            let word = if d.last_error.is_empty() { error_word(e) } else { d.last_error.clone() };
            log_write(op, AddonKind::Gittag, &word, false);
        }
    }
    let out = match res {
        Ok(v) => {
            facts.ok = true;
            let got = v.get("seq").and_then(Value::as_u64).unwrap_or(0);
            let high = v.get("highest_seq").and_then(Value::as_u64).unwrap_or(0);
            d.seq = d.seq.max(got).max(high);
            d.epoch = v.get("epoch").and_then(Value::as_u64).unwrap_or_else(|| epoch_at(now));
            d.last_ok_at_unix = now;
            d.last_error.clear();
            // The note went out: a row that cannot be saved is an error
            // for the caller's count, never a reason to think otherwise.
            save_detail(ctx, row.id, &d).map(|()| d)
        }
        Err(e) => {
            if d.last_error.is_empty() {
                d.last_error = error_word(&e);
            }
            facts.word = d.last_error.clone();
            let _ = save_detail(ctx, row.id, &d);
            Err(e)
        }
    };
    (out, facts)
}

fn error_word(e: &WizardError) -> String {
    match e {
        WizardError::Coded(c) => c.split(':').next().unwrap_or("error").to_ascii_lowercase(),
        _ => "error".into(),
    }
}

/// The zone the DNS switch writes in: the relay's way in through
/// Cloudflare's zone when it has one, else the account's.
fn dns_zone(ctx: &WizardCtx, op: i64) -> Result<String> {
    if let Ok(rows) = addons::list(ctx, op) {
        if let Some(z) = rows
            .iter()
            .filter(|r| r.kind == AddonKind::Cdn && r.state != AddonState::Promoted)
            .find_map(|r| r.detail.get("front").and_then(|f| f.get("zone")).and_then(Value::as_str))
            .filter(|z| !z.is_empty())
        {
            return Ok(z.to_ascii_lowercase());
        }
    }
    let acc = crate::addon_cdn::account(ctx)?;
    if acc.zone.is_empty() {
        return Err(coded(crate::addon_cdn::E_CDN_NO_TOKEN, "Cloudflare is not connected"));
    }
    Ok(acc.zone.to_ascii_lowercase())
}

/// One dnsnote write, then the removal of what older audiences left.
fn write_dns(ctx: &WizardCtx, row: &AddonRow) -> Result<NotesDetail> {
    let op = row.operator_id;
    let mut d = detail_of(row);
    // Each attempt's word is its own: the row still carries the last
    // attempt's, and one that fails before the helper runs would
    // otherwise log (and keep) that older word.
    d.last_error.clear();
    let now = (ctx.clock)();
    // A DNS note carries no document: its row never has a reason.
    d.filler_reason.clear();
    let res = (|| -> Result<Value> {
        let token = crate::addon_cdn::cf_token(ctx, op)?;
        let (u, audience) = secret(ctx, op)?;
        let mut creds = json!({
            "cf_token": token.as_str(),
            "update_secret": u.as_str(),
            "update_audience": audience,
            "zone": d.zone,
        });
        let reveal = reveal(ctx, op);
        if let Some((k, _)) = &reveal {
            creds["standby_key"] = json!(k);
        }
        match run_note(ctx, "note-dns", "publish", &creds) {
            Ok(v) => {
                d.revealed = reveal.is_some();
                // Older audiences: what they hold stays as it was, and
                // goes. Best effort; kept in the list until it went.
                let mut left = Vec::new();
                for a in d.audiences.iter().filter(|a| **a != audience) {
                    let gone = match crate::addon_standby::people_secret_of(ctx, op, a) {
                        Ok(Some(old)) => run_note(
                            ctx,
                            "note-dns",
                            "remove",
                            &json!({
                                "cf_token": token.as_str(),
                                "update_secret": B64.encode(&old[..]),
                                "update_audience": a,
                                "zone": d.zone,
                            }),
                        )
                        .is_ok(),
                        _ => true,
                    };
                    if !gone {
                        left.push(a.clone());
                    }
                }
                left.push(audience);
                d.audiences = left;
                Ok(v)
            }
            Err(f) => {
                d.last_error = f.word();
                Err(dns_err(f))
            }
        }
    })();
    d.last_try_at_unix = now;
    // Counted after the helper's calls, as in write_gittag_facts.
    if let Some(n) = crate::addon_standby::people_behind(ctx, op) {
        d.people_behind = n;
    }
    keep_people_before_now(ctx, row.id, &mut d);
    match &res {
        Ok(v) => log_write(op, AddonKind::Dnsnote, "ok", write_changed(AddonKind::Dnsnote, v)),
        Err(e) => {
            let word = if d.last_error.is_empty() { error_word(e) } else { d.last_error.clone() };
            log_write(op, AddonKind::Dnsnote, &word, false);
        }
    }
    match res {
        Ok(v) => {
            d.epoch = v.get("epoch").and_then(Value::as_u64).unwrap_or_else(|| epoch_at(now));
            d.last_ok_at_unix = now;
            d.last_error.clear();
            save_detail(ctx, row.id, &d)?;
            Ok(d)
        }
        Err(e) => {
            if d.last_error.is_empty() {
                d.last_error = error_word(&e);
            }
            let _ = save_detail(ctx, row.id, &d);
            Err(e)
        }
    }
}

/// The people who had a file before the switch, as the row holds them
/// now, not as it held them before the helper's network call: a file
/// given meanwhile (`person_got_file`) dropped one there, and the save
/// after the write must not bring that person back (RUI2-2).
fn keep_people_before_now(ctx: &WizardCtx, id: i64, d: &mut NotesDetail) {
    if let Ok(r) = addons::get(ctx, id) {
        let now = detail_of(&r);
        d.people_before = now.people_before;
        d.before_fps = now.before_fps;
    }
}

fn write_row(ctx: &WizardCtx, row: &AddonRow) -> Result<NotesDetail> {
    match row.kind {
        AddonKind::Gittag => write_gittag(ctx, row),
        AddonKind::Dnsnote => write_dns(ctx, row),
        _ => Err(WizardError::Validation("not a note switch".into())),
    }
}

// ---------------------------------------------------------------------
// The log line
// ---------------------------------------------------------------------

/// The one line a write attempt leaves in the app's log (the same
/// `eprintln!` the `[recipient_provision]` and `[rotate_credentials]`
/// lines use, so it reaches the phone's log too):
///
/// `[notes_write] op=<relay id> kind=gittag|dnsnote outcome=<word> changed=yes|no`
///
/// `outcome` is `ok` (or the helper's own word for a write that went
/// through, such as `already_published`) or the code word kept on the
/// row (`missing_permission`, `network`, `helper_too_old`…). Nothing
/// else: never a token, a repository or owner, a zone, a note name, a
/// tag or an address. A word that is not the closed shape of a code
/// word is written `error`, so even a helper that answered something
/// odd cannot put a name in the line.
fn write_line(op: i64, kind: AddonKind, outcome: &str, changed: bool) -> String {
    let kind = match kind {
        AddonKind::Gittag => "gittag",
        AddonKind::Dnsnote => "dnsnote",
        _ => "other",
    };
    let closed = !outcome.is_empty()
        && outcome.len() <= 40
        && outcome.bytes().all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'_');
    let word = if closed { outcome } else { "error" };
    format!(
        "[notes_write] op={op} kind={kind} outcome={word} changed={}",
        if changed { "yes" } else { "no" }
    )
}

#[cfg(test)]
thread_local! {
    /// The lines this test thread printed (tests read them back).
    pub(crate) static WRITE_LINES: std::cell::RefCell<Vec<String>> = const { std::cell::RefCell::new(Vec::new()) };
}

fn log_write(op: i64, kind: AddonKind, outcome: &str, changed: bool) {
    let line = write_line(op, kind, outcome, changed);
    #[cfg(test)]
    WRITE_LINES.with(|l| l.borrow_mut().push(line.clone()));
    eprintln!("{line}");
}

/// Whether a write that went through changed anything: gittag says so
/// (`changed`); dnsnote counts the records it created, replaced or
/// removed.
fn write_changed(kind: AddonKind, v: &Value) -> bool {
    match kind {
        AddonKind::Gittag => v.get("changed").and_then(Value::as_bool).unwrap_or(false),
        _ => ["created", "replaced", "removed"]
            .iter()
            .any(|k| v.get(*k).and_then(Value::as_u64).unwrap_or(0) > 0),
    }
}

/// Write every note switch that is on for relay `op`. Never fails: each
/// switch keeps its own result on its row. Returns (written, failed).
pub fn write_relay(ctx: &WizardCtx, op: i64) -> (i64, i64) {
    let w = write_relay_facts(ctx, op);
    (w.written, w.failed)
}

/// What [`write_relay_facts`] did.
#[derive(Debug, Clone, Default)]
pub(crate) struct RelayWrite {
    pub written: i64,
    pub failed: i64,
    /// The GitHub switch's write, when it is on.
    pub gittag: Option<GittagWrite>,
}

/// [`write_relay`], keeping what the GitHub write did.
pub(crate) fn write_relay_facts(ctx: &WizardCtx, op: i64) -> RelayWrite {
    let mut n = RelayWrite::default();
    let Ok(rows) = addons::list(ctx, op) else {
        return n;
    };
    for r in rows
        .iter()
        .filter(|r| matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote) && r.state == AddonState::Ready)
    {
        n.written += 1;
        let failed = if r.kind == AddonKind::Gittag {
            let (res, facts) = write_gittag_facts(ctx, r);
            n.gittag = Some(facts);
            res.is_err()
        } else {
            write_row(ctx, r).is_err()
        };
        if failed {
            n.failed += 1;
        }
    }
    n
}

/// Whether a switch is due a write when the app opens: its last write
/// that went through is from an earlier epoch, or the last try failed
/// and a while has passed since.
fn due(d: &NotesDetail, now: i64) -> bool {
    if !d.last_error.is_empty() {
        // Not on every open in a row: a while after the last try.
        return now - d.last_try_at_unix >= RETRY_AFTER_SECONDS;
    }
    // A good note written by a build before `carried_pack_inside` does
    // not say whether the pack rode inside, so it confirms nothing and a
    // kept old address waits on it. One write now records the fact,
    // instead of waiting up to a week for the next epoch.
    let fact_missing = d.carried_document && d.carried_pack_inside.is_none();
    d.last_ok_at_unix == 0 || d.epoch < epoch_at(now) || fact_missing
}

/// Whether a GitHub row's last write went through with a document for
/// another pack than the relay's current one, while a usable document
/// for the current pack is there (KEPT-NOTE-OTHER-PACK-WAIT). Written
/// now, not a week later: the kept-address card waits on this note.
/// Only a row whose last write carried a document: one that went out as
/// filler says why on its row, and writing it again changes nothing.
fn wrote_other_pack(ctx: &WizardCtx, op: i64, d: &NotesDetail) -> bool {
    if !d.last_error.is_empty() || !d.carried_document || d.carried_pack_sha.is_empty() {
        return false;
    }
    let want = current_pack_sha(ctx, op);
    !want.is_empty() && !d.carried_pack_sha.eq_ignore_ascii_case(&want) && has_usable_note_document(ctx, op)
}

/// F6: whether relay `op`'s GitHub note carries the update now: the
/// switch is on, and its last write went through with a document for the
/// current pack. A DNS note carries no document, and a note sent as
/// filler (an old helper, a pack too big, an expired document) carries
/// none either, so neither makes the Google channel less alone.
pub(crate) fn note_carries_update(ctx: &WizardCtx, op: i64) -> bool {
    let want = current_pack_sha(ctx, op);
    !want.is_empty()
        && ready_gittag_detail(ctx, op).is_some_and(|d| {
            d.last_error.is_empty() && d.carried_document && d.carried_pack_sha.eq_ignore_ascii_case(&want)
        })
}

fn current_pack_sha(ctx: &WizardCtx, op: i64) -> String {
    ctx.db
        .get(op)
        .ok()
        .and_then(|r| r.signed_sbp_sha256)
        .unwrap_or_default()
}

/// Whether relay `op`'s note document is usable and was signed less than
/// [`RESIGN_AFTER_SECONDS`] ago (LAD-5). Its age is read from
/// `last_modified`; a document without it is aged from `not_after` and
/// the 15 days a note document lives.
fn note_document_fresh(ctx: &WizardCtx, op: i64, now: i64) -> bool {
    let NoteDoc::Usable(_, dv) = note_doc(ctx, op, &current_pack_sha(ctx, op)) else {
        return false;
    };
    let at = |k: &str| {
        let v = s(&dv, k);
        time::OffsetDateTime::parse(&v, &time::format_description::well_known::Rfc3339)
            .ok()
            .map(|t| t.unix_timestamp())
    };
    let life = i64::from(crate::cli_bridge::NOTE_DOCUMENT_TTL_HOURS) * 3600;
    let signed_at = match (at("last_modified"), at("not_after")) {
        (Some(t), _) => t,
        (None, Some(end)) => end - life,
        // No date at all: nothing tells its age, and note_doc took it.
        (None, None) => return true,
    };
    now - signed_at < RESIGN_AFTER_SECONDS
}

/// What a failed signing with `code` saw, kept beside the code (PUB-5).
fn sign_failed_with_now(ctx: &WizardCtx, op: i64, code: &str) -> String {
    match code {
        "helper_too_old" => ctx.cli.helper_identity(),
        "pack_mismatch" => current_pack_sha(ctx, op),
        _ => String::new(),
    }
}

/// Whether a `ready` GitHub switch is due an event because its relay has
/// no usable note document (§6.1 B4), or one signed more than a day ago
/// (LAD-5, §6.3). A pack that did not fit is not tried again: nothing
/// changed since. A document still usable, due only for its age, is
/// tried again [`AGED_RETRY_SECONDS`] after the pass's last try. A code
/// that cannot change by itself waits for what it failed on to change
/// (PUB-5). Any other failed signing, or an event that stopped before
/// signing, is tried again a while after the last try.
fn due_for_document(ctx: &WizardCtx, op: i64, d: &NotesDetail, now: i64) -> bool {
    if d.sign_code == "pack_too_big" || note_document_fresh(ctx, op, now) {
        return false;
    }
    // How long ago `t` was; a time ahead of the clock (the clock moved
    // back) holds nothing up.
    let since = |t: i64| if t > now { i64::MAX } else { now - t };
    if has_usable_note_document(ctx, op) && since(d.doc_try_at_unix) < AGED_RETRY_SECONDS {
        return false;
    }
    let tried = d.doc_try_at_unix.max(d.last_try_at_unix);
    if SIGN_CODES_THAT_WAIT.contains(&d.sign_code.as_str()) {
        let seen = sign_failed_with_now(ctx, op, &d.sign_code);
        if seen.is_empty() || d.sign_failed_with.is_empty() {
            // Not known: once a day, not every 10 minutes.
            return since(tried) >= STUCK_RETRY_SECONDS;
        }
        // The event checks the file against the pack before the helper
        // reads it, so a `pack_mismatch` for the same pack can only be a
        // file that changed while the helper read it. That passes: once
        // a day too, so the document is not left to expire.
        return seen != d.sign_failed_with
            || (d.sign_code == "pack_mismatch" && since(tried) >= STUCK_RETRY_SECONDS);
    }
    // `pack_missing` is the app's own code: the signed pack is not at
    // the app's path, so there is nothing to sign beside. Trying again
    // every while changes nothing until the file is back.
    if d.sign_code == "pack_missing" {
        let want = current_pack_sha(ctx, op);
        return !want.is_empty()
            && matches!(
                crate::freshness::check_signed_pack(&crate::freshness::default_signed_pack_path(ctx, op), &want),
                crate::freshness::SignedPackCheck::Matches
            );
    }
    // The last signing went through: only the pass's own try holds the
    // next one up (an event that stopped before signing).
    let tried = if d.sign_code.is_empty() { d.doc_try_at_unix } else { tried };
    since(tried) >= RETRY_AFTER_SECONDS
}

/// `wizard_notes_tick`: on app open, write every switch that is due. A
/// relay whose GitHub switch has no usable note document runs one event
/// first (`freshness::run_event`), which signs one and writes the notes
/// itself; that relay's rows are then not written a second time.
pub fn tick(ctx: &WizardCtx) -> Result<NotesTickReport> {
    // A session-passphrase store locked (the app was hidden): every
    // write and upload would fail on custody, and be kept as a failure.
    // Nothing runs; the screen runs the pass again once unlocked.
    if !ctx.custody.is_unlocked() {
        return Err(crate::commands::coded(
            crate::commands::E_CUSTODY_LOCKED,
            "unlock this device's key store to continue",
        ));
    }
    let now = (ctx.clock)();
    let mut rep = NotesTickReport::default();
    for op in ctx.db.list()?.into_iter().filter(|o| o.status != "decommissioned") {
        // A move, a send or a give-back is running on this relay (review
        // H3-RACE): an event now could send documents for a pack the move
        // then undoes. Skip it without waiting; the next open comes back.
        let Some(_relay) = crate::relay_lock::try_hold(ctx, op.id) else { continue };
        let Ok(rows) = addons::list(ctx, op.id) else { continue };
        let doc_due = rows.iter().any(|r| {
            r.kind == AddonKind::Gittag
                && r.state == AddonState::Ready
                && due_for_document(ctx, op.id, &detail_of(r), now)
        });
        let mut evented = false;
        'notes: {
            if doc_due {
                // The try is kept before the event, so one that stops
                // before signing is not run again on every pass.
                for r in rows.iter().filter(|r| r.kind == AddonKind::Gittag && r.state == AddonState::Ready) {
                    let mut d = detail_of(r);
                    d.doc_try_at_unix = now;
                    let _ = save_detail(ctx, r.id, &d);
                }
                if let Ok(crate::freshness::EventOutcome {
                    notes_written: Some((w, f)),
                    ..
                }) = crate::freshness::run_event_auto(ctx, op.id, &mut |_| {})
                {
                    rep.written += w;
                    rep.failed += f;
                    evented = true;
                    break 'notes;
                }
            }
            // The event may have changed a row (its sign_code): read again.
            let Ok(rows) = addons::list(ctx, op.id) else { break 'notes };
            for r in rows.iter().filter(|r| {
                matches!(r.kind, AddonKind::Gittag | AddonKind::Dnsnote) && r.state == AddonState::Ready
            }) {
                let d = detail_of(r);
                if !(due(&d, now) || (r.kind == AddonKind::Gittag && wrote_other_pack(ctx, op.id, &d))) {
                    continue;
                }
                rep.written += 1;
                if write_row(ctx, r).is_err() {
                    rep.failed += 1;
                }
            }
        }
        // PACK-Q4-RESEND: one event, unless this pass already ran one.
        // It also writes the notes again; they were written just above,
        // so it counts nothing new.
        if !evented && resend_due(ctx, op.id, now) {
            let _ = crate::freshness::run_event_auto(ctx, op.id, &mut |_| {});
        }
        // L2: after the notes, so a note this pass wrote is part of the
        // card the look is judged against. Errors are ignored.
        if crate::freshness::look_while_kept_waits(ctx, op.id, now) {
            rep.packs_seen += 1;
        }
    }
    Ok(rep)
}

/// Whether the pass sends relay `op`'s update to its mirrors again
/// (PACK-Q4-RESEND): an old address is kept, and the newest good upload
/// is between [`RESEND_AFTER_SECONDS`] and 72 hours old. A resend that
/// fails leaves the good upload as it was (`freshness::run_event_auto`),
/// so the next pass tries again, but not before
/// [`RETRY_AFTER_SECONDS`] after the last event: its sequence number is
/// at least the clock it ran at. Past 72 hours nothing is sent by
/// itself: the card already asks for a send.
fn resend_due(ctx: &WizardCtx, op: i64, now: i64) -> bool {
    if !ctx.db.kept_addresses(op).is_ok_and(|k| !k.is_empty()) {
        return false;
    }
    let Ok(eps) = ctx.db.list_freshness_endpoints(op) else { return false };
    let Some(last) = eps
        .iter()
        .filter(|e| e.last_publish_ok)
        .map(|e| e.last_publish_at_unix)
        .max()
    else {
        return false;
    };
    let Ok(row) = ctx.db.get(op) else { return false };
    (RESEND_AFTER_SECONDS..crate::freshness::MIRROR_DOCUMENT_TTL_SECS).contains(&now.saturating_sub(last))
        && now.saturating_sub(row.freshness_last_sequence) >= RETRY_AFTER_SECONDS
}

/// The relay's GitHub note switch, for the event (§6.1 B1): a gittag row
/// that is `ready`, or `building` (the row `gittag_on` is turning on).
pub(crate) fn note_switch(ctx: &WizardCtx, op: i64) -> Option<AddonRow> {
    addons::list(ctx, op).ok()?.into_iter().find(|r| {
        r.kind == AddonKind::Gittag && matches!(r.state, AddonState::Ready | AddonState::Building)
    })
}

/// The relay's GitHub switch that is on (`ready`), with its detail.
pub(crate) fn ready_gittag_detail(ctx: &WizardCtx, op: i64) -> Option<NotesDetail> {
    addons::list(ctx, op)
        .ok()?
        .into_iter()
        .find(|r| r.kind == AddonKind::Gittag && r.state == AddonState::Ready)
        .map(|r| detail_of(&r))
}

/// Whether the relay's GitHub note can tell this person's app a new
/// address: the switch is on, its last write went through and carried a
/// document, the last signing did not fail, phones still find it (this
/// week's note or last week's), and the person is not among the people
/// who had a file before it went on and have not had one since
/// (`before_fps`). The caller checks that their file carries an update
/// secret. The sheets ask the same facts (`noteCover`, client-ui): when
/// they fall back to "needs a new file", so does the row (review
/// C-safety-5).
pub(crate) fn note_reaches_person(ctx: &WizardCtx, op: i64, fp: &str) -> bool {
    let Some(d) = ready_gittag_detail(ctx, op) else {
        return false;
    };
    if !note_carries_now(&d, (ctx.clock)()) {
        return false;
    }
    match &d.before_fps {
        Some(list) => !list.iter().any(|v| v == fp),
        // A row from before the list: only "nobody before" is sure.
        None => d.people_before <= 0,
    }
}

/// The last note can repair a file now: `noteCover`'s facts (client-ui
/// noteCover.ts). A row with no epoch is "cannot tell": no.
pub(crate) fn note_carries_now(d: &NotesDetail, now: i64) -> bool {
    d.last_error.is_empty()
        && d.carried_document
        && d.sign_code.is_empty()
        && d.epoch > 0
        && epoch_at(now).saturating_sub(d.epoch) <= 1
}

/// The code of the last note-document signing kept on a switch's row.
pub(crate) fn sign_code_of(row: &AddonRow) -> String {
    detail_of(row).sign_code
}

/// Keep the code of the last note-document signing on the switch's row
/// ('' after one that signed), with what a code that cannot change by
/// itself failed on (PUB-5). A signing that went through also clears the
/// pass's try time: nothing holds the next one up. Best effort: a row
/// that cannot be saved keeps its older code, and the next event writes
/// it again.
pub(crate) fn set_sign_code(ctx: &WizardCtx, addon_id: i64, code: &str) {
    let Ok(row) = addons::get(ctx, addon_id) else { return };
    let mut d = detail_of(&row);
    let with = sign_failed_with_now(ctx, row.operator_id, code);
    let clear_try = code.is_empty() && d.doc_try_at_unix != 0;
    if d.sign_code != code || d.sign_failed_with != with || clear_try {
        d.sign_code = code.to_string();
        d.sign_failed_with = with;
        if code.is_empty() {
            d.doc_try_at_unix = 0;
        }
        let _ = save_detail(ctx, addon_id, &d);
    }
}

// ---------------------------------------------------------------------
// The switches
// ---------------------------------------------------------------------

/// Start or adopt the relay's row of `kind`. A `ready` row is returned
/// as is; a `removing` one refuses.
fn ensure_row(
    ctx: &WizardCtx,
    op: i64,
    kind: AddonKind,
    fill: impl FnOnce(&mut NotesDetail),
) -> Result<std::result::Result<AddonRow, AddonRow>> {
    if let Some(r) = row_for(ctx, op, kind)? {
        return match r.state {
            AddonState::Ready => Ok(Ok(r)),
            AddonState::Removing => Err(WizardError::Validation(
                "turning this off has not finished; finish it first".into(),
            )),
            _ => Ok(Err(r)),
        };
    }
    let fps = people_fps_now(ctx, op);
    let mut d = NotesDetail {
        people_before: fps.len() as i64,
        before_fps: Some(fps),
        ..Default::default()
    };
    fill(&mut d);
    let id = addons::insert(
        ctx,
        &NewAddon {
            operator_id: op,
            kind: Some(kind),
            state: Some(AddonState::Building),
            detail: Some(serde_json::to_value(&d).unwrap_or_else(|_| json!({}))),
            ..Default::default()
        },
    )?;
    Ok(Err(addons::get(ctx, id)?))
}

/// `wizard_addon_gittag_on`: «Updates through GitHub», on. Needs the
/// GitHub account. Makes the repository and writes the first note; only
/// then is the switch `ready` and do new files name it.
pub fn gittag_on(
    ctx: &WizardCtx,
    input: NotesOnInput,
    on_progress: &mut dyn FnMut(AddonProgress),
) -> Result<AddonRow> {
    let op = input.operator_id;
    // It writes the relay's current note document (review REV4-1): read
    // before a move's event, it could land an older note after the
    // move's, and record that older pack as carried.
    let _relay = crate::relay_lock::hold(ctx, op);
    let _ = ctx.db.get(op)?;
    let account = github_account(ctx)?;
    if let Some(r) = row_for(ctx, op, AddonKind::Gittag)? {
        if r.state == AddonState::Ready {
            return Ok(r);
        }
    }
    if !account.connected || !owner_ok(&account.login) {
        return Err(coded(E_GITHUB_NO_ACCOUNT, "GitHub is not connected"));
    }
    // The update secret first: no row for a relay that cannot seal.
    let _ = secret(ctx, op)?;
    let row = match ensure_row(ctx, op, AddonKind::Gittag, |d| {
        d.owner = account.login.clone();
        d.repo = random_repo();
    })? {
        Ok(ready) => return Ok(ready),
        Err(r) => r,
    };
    // A retry after the account changed writes under the new account.
    let mut d = detail_of(&row);
    if d.owner != account.login {
        d.owner = account.login.clone();
        d.repo = random_repo();
        d.seq = 0;
        save_detail(ctx, row.id, &d)?;
    }
    // B4: the first note of a new switch is a real one. With no usable
    // note document, one event signs it first (the row is `building`, so
    // the event finds it). When the event cannot sign, the switch still
    // turns on, and its first note is filler with the reason.
    if !has_usable_note_document(ctx, op) {
        on_progress(progress(op, AddonKind::Gittag, "document", "running", ""));
        let _ = crate::freshness::run_event(ctx, op, &mut |_| {});
    }
    let row = addons::get(ctx, row.id)?;
    on_progress(progress(op, AddonKind::Gittag, "github", "running", ""));
    match write_gittag(ctx, &row) {
        Ok(d) => {
            let ids = std::collections::BTreeMap::from([(
                "repository".to_string(),
                format!("{}/{}", d.owner, d.repo),
            )]);
            addons::set_provider_ids(ctx, row.id, &ids)?;
            addons::set_state(ctx, row.id, AddonState::Ready)?;
            mark_ever_on(ctx, op);
            on_progress(progress(op, AddonKind::Gittag, "github", "ok", ""));
            addons::get(ctx, row.id)
        }
        Err(e) => {
            on_progress(progress(op, AddonKind::Gittag, "github", "failed", &error_word(&e)));
            Err(e)
        }
    }
}

/// `wizard_addon_dnsnote_on`: «Updates through DNS», on. Needs the
/// Cloudflare account and its zone.
pub fn dnsnote_on(
    ctx: &WizardCtx,
    input: NotesOnInput,
    on_progress: &mut dyn FnMut(AddonProgress),
) -> Result<AddonRow> {
    let op = input.operator_id;
    // It writes a note for the relay, as `gittag_on` does, and the
    // app-open pass writes the same notes under the lock (review
    // REV4-1).
    let _relay = crate::relay_lock::hold(ctx, op);
    let _ = ctx.db.get(op)?;
    if let Some(r) = row_for(ctx, op, AddonKind::Dnsnote)? {
        if r.state == AddonState::Ready {
            return Ok(r);
        }
    }
    let zone = dns_zone(ctx, op)?;
    // The key before anything is made.
    let _ = crate::addon_cdn::cf_token(ctx, op)?;
    let _ = secret(ctx, op)?;
    let row = match ensure_row(ctx, op, AddonKind::Dnsnote, |d| d.zone = zone.clone())? {
        Ok(ready) => return Ok(ready),
        Err(r) => r,
    };
    let mut d = detail_of(&row);
    if d.zone.is_empty() {
        d.zone = zone;
        save_detail(ctx, row.id, &d)?;
    }
    let row = addons::get(ctx, row.id)?;
    on_progress(progress(op, AddonKind::Dnsnote, "dns", "running", ""));
    match write_dns(ctx, &row) {
        Ok(_) => {
            addons::set_state(ctx, row.id, AddonState::Ready)?;
            mark_ever_on(ctx, op);
            on_progress(progress(op, AddonKind::Dnsnote, "dns", "ok", ""));
            addons::get(ctx, row.id)
        }
        Err(e) => {
            on_progress(progress(op, AddonKind::Dnsnote, "dns", "failed", &error_word(&e)));
            Err(e)
        }
    }
}

/// Take the DNS records of every audience written down. Ok(true): all
/// gone (or nothing to take down).
fn dns_take_down(ctx: &WizardCtx, row: &AddonRow) -> bool {
    let op = row.operator_id;
    let d = detail_of(row);
    if d.audiences.is_empty() || d.zone.is_empty() {
        return true;
    }
    let Ok(token) = crate::addon_cdn::cf_token(ctx, op) else {
        return false;
    };
    let mut all = true;
    for a in &d.audiences {
        let Ok(Some(u)) = crate::addon_standby::people_secret_of(ctx, op, a) else {
            continue;
        };
        let creds = json!({
            "cf_token": token.as_str(),
            "update_secret": B64.encode(&u[..]),
            "update_audience": a,
            "zone": d.zone,
        });
        if run_note(ctx, "note-dns", "remove", &creds).is_err() {
            all = false;
        }
    }
    all
}

/// Called by `addons::remove` (a switch, off). GitHub: the repository
/// stays (Daal never deletes one; the publisher may); the row and the
/// relay's key copy go. DNS: the records go first; if Cloudflare cannot
/// take them down the row stays `removing`, and the same call is the
/// retry. Files already made keep naming the carrier; with nothing new
/// written there, their phones find nothing new.
pub fn remove(
    ctx: &WizardCtx,
    row: &AddonRow,
    on_progress: &mut dyn FnMut(AddonProgress),
) -> Result<AddonRemoveReport> {
    let op = row.operator_id;
    let mut report = AddonRemoveReport {
        addon_id: row.id,
        ..Default::default()
    };
    on_progress(progress(op, row.kind, "removing", "running", ""));
    if row.kind == AddonKind::Dnsnote {
        addons::set_state(ctx, row.id, AddonState::Removing)?;
        if !dns_take_down(ctx, row) {
            on_progress(progress(op, row.kind, "removing", "failed", ""));
            report.warnings.push("dns_records_left".into());
            return Ok(report);
        }
    } else if !detail_of(row).repo.is_empty() {
        report.by_hand.push("github_repository".into());
    }
    addons::forget(ctx, row.id)?;
    report.removed = true;
    on_progress(progress(op, row.kind, "removing", "ok", ""));
    Ok(report)
}

/// Called by `addons::before_relay_destroy`. Nothing bills and nothing
/// needs the relay's row, so it never keeps the relay: DNS records are
/// taken down when they can be (best effort), the repository stays.
pub fn on_relay_delete(ctx: &WizardCtx, row: &AddonRow) -> AddonOutcome {
    let mut out = AddonOutcome::removed(row);
    if row.kind == AddonKind::Dnsnote && !dns_take_down(ctx, row) {
        out.error = "the DNS records were not taken down".into();
    }
    out
}

#[cfg(test)]
#[path = "addon_notes_tests.rs"]
mod tests;

#[cfg(test)]
#[path = "addon_notes_doc_tests.rs"]
mod doc_tests;
