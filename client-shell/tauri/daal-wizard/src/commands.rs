//! High-level wizard command surface.
//!
//! These functions are the operations the Tauri command bindings
//! call (FRP-5 commit 4 wires the `#[tauri::command]` shims). Each
//! function takes a [`WizardCtx`] holding the dependencies — DB,
//! keystore, CLI runner — so unit tests can substitute mocks.
//!
//! ## Custody
//!
//! Publisher secrets — the Ed25519 signing key, the cloud-provider
//! token, the Cloudflare token — live under [`DeviceCustody`]. **No
//! function in this module takes a PIN.** `ctx.keystore` survives
//! only as the reader for the one-time PIN→custody migration
//! ([`migrate_from_pin`]) and for `forget()` on teardown; see the
//! header of `keystore.rs`.
//!
//! At FRP-5 ship the LIVE operations are:
//!
//!   - `store_cloud_token`
//!   - `pricing_lookup`
//!   - `select_profile`
//!   - `publisher_keygen`
//!   - `publisher_keyimport`
//!   - `finalize_pre_provision`
//!   - `list_operators`
//!   - `cancel_and_cleanup`
//!
//! FRP-4b adds the live cloud-mutating + signing operations:
//!
//!   - `provision_run`     — call daal-deploy provision; flip status.
//!   - `sign_relaypack`    — call daal-deploy bind-and-sign.
//!   - `qr_render`         — call daal-deploy qr-fountain; stream frames.
//!
//! The Tauri shims forward each ProgressEvent emitted by the CLI
//! to the wizard frontend via `app.emit()` (commit 5/6).

use std::path::PathBuf;
use std::sync::Arc;

use base64::{engine::general_purpose::STANDARD as B64, Engine};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use thiserror::Error;
use zeroize::{Zeroize, Zeroizing};

use crate::cli_bridge::{
    AssignFipArgs, BindAndSignArgs, BindResult, CdnProvisionArgs, CdnRotateHostnameArgs,
    CdnRotateOriginArgs, CdnRotatePathArgs, CdnRotateResult, CliRunner, DecommissionArgs,
    DecommissionResult, FountainFrame, Pricing, ProgressEvent, ProvisionArgs,
    ReprovisionArgs,
};
use crate::device_custody::{CustodyError, DeviceCustody};
use crate::keystore::{Keystore, KeystoreError};
use crate::operator_db::{CdnFrontRow, DbError, OperatorDb, OperatorRow, PriorPackFate, SubkeyRow};
use crate::publisher_key::{self, Fingerprint, KeyError};
use crate::staging::{self, PreProvisionRecord, StagingError};

#[derive(Debug, Error)]
pub enum WizardError {
    #[error(transparent)]
    Db(#[from] DbError),
    #[error(transparent)]
    Keystore(#[from] KeystoreError),
    #[error(transparent)]
    Key(#[from] KeyError),
    #[error(transparent)]
    Staging(#[from] StagingError),
    #[error("cloud token must not be empty")]
    EmptyToken,
    #[error("pricing: {0}")]
    Pricing(String),
    #[error("cdn: {0}")]
    Cdn(String),
    /// Anything coming back from the `daal-deploy` subprocess or
    /// other on-box round-trips. Surfaces the actual stderr from
    /// the failing subcommand instead of being lumped under
    /// "pricing:" (the historical catch-all). Used by the
    /// per-recipient provision/revoke/list flow and by the .sbpx
    /// envelope wrap path so the React layer can render the real
    /// box-side error to the operator.
    #[error("subprocess: {0}")]
    Subprocess(String),
    /// Generic precondition / validation failure surfaced to the
    /// React layer (e.g. "recipient identity not yet created").
    /// Distinct from `EmptyToken`, which carries dedicated copy for
    /// that specific user-facing prompt.
    #[error("{0}")]
    Validation(String),
    /// Device Custody v1 is locked — UI should prompt for session
    /// passphrase (or trigger an OS-keystore unlock) before retry.
    #[error("custody locked: {0}")]
    CustodyLocked(String),
    /// A publisher-custody or helper-IP failure whose message is a
    /// **stable machine-readable code** followed by `": "` and human
    /// text — one of `E_CUSTODY_LOCKED`, `E_CUSTODY_WRONG_PASS`,
    /// `E_CUSTODY_BACKEND`, `E_LEGACY_PIN_REQUIRED`,
    /// `E_SECRET_MISSING`, `E_HELPER_IP_MISSING`, `E_HELPER_IP_STALE`.
    ///
    /// The React layer branches on that prefix
    /// (`classifyPublisherError` in `wizardCommands.ts`) to choose
    /// between "unlock", "run the migration", "re-detect your IP" and
    /// "this is broken, here's why". Display is `{0}` **verbatim**:
    /// prefixing anything — even "wizard: " — silently breaks every
    /// consumer, because Tauri hands the React side `e.to_string()`.
    #[error("{0}")]
    Coded(String),
}

// ---- Stable error codes (contract with the React layer) ----------
//
// These tokens are load-bearing UI state, not log text. Changing one
// changes which recovery affordance the user is offered.

/// Session-passphrase custody exists but has not been unlocked.
pub const E_CUSTODY_LOCKED: &str = "E_CUSTODY_LOCKED";
/// An AEAD failure attributable to a just-typed session passphrase.
pub const E_CUSTODY_WRONG_PASS: &str = "E_CUSTODY_WRONG_PASS";
/// The OS/Android keystore itself is unreachable or broken.
pub const E_CUSTODY_BACKEND: &str = "E_CUSTODY_BACKEND";
/// The secret exists only as a legacy PIN-sealed blob — run the
/// one-time migration.
pub const E_LEGACY_PIN_REQUIRED: &str = "E_LEGACY_PIN_REQUIRED";
/// Neither a custody blob nor a legacy blob: the key is gone.
pub const E_SECRET_MISSING: &str = "E_SECRET_MISSING";
/// `operators.helper_ip` is empty; the UI must detect + set, then retry.
pub const E_HELPER_IP_MISSING: &str = "E_HELPER_IP_MISSING";
/// The box was unreachable in a way consistent with a stale
/// firewall allowlist entry for the publisher's IP.
///
/// Like `E_RELAY_UNREACHABLE` and `E_RELAY_STARTING`, it may be followed
/// by [`SENT_NONE`] (`E_HELPER_IP_STALE: sent=none: ...`) when the helper
/// proved it sent the relay no request in that firewall window.
pub const E_HELPER_IP_STALE: &str = "E_HELPER_IP_STALE";
/// The relay answered, but its `daal-relay-mgmt` binary is older than
/// the operation we asked for, so the operation was NOT performed.
///
/// This exists because `cmd/daal-relay-mgmt` ships as a hash-pinned
/// artifact (`publisher/deploy/cloudinit/artifacts.go`): a box keeps
/// running whatever binary it was born with until a human rebuilds,
/// re-signs, re-uploads and bumps the pin. So this app is routinely
/// newer than the relays it talks to, and the gap is not an error the
/// user caused — it is a fact about their relay that has to be stated,
/// not hidden behind a generic failure.
///
/// It matters most for `rotate-credentials`. On a pre-Step-7 relay that
/// verb re-keyed the whole box (every recipient's pinned REALITY public
/// key, invalidating every pack ever handed out) instead of one named
/// recipient. Presenting that as a per-recipient button would be the
/// single most destructive mislabelled control in the app, so the
/// publisher fails closed on it rather than guessing.
pub const E_RELAY_TOO_OLD: &str = "E_RELAY_TOO_OLD";

/// The relay answered with a different REALITY key or TLS key pin than
/// the one the signed pack commits to — and it is the same machine (its
/// management certificate has not changed), on which neither can change:
/// nothing in the management API replaces them, only a rebuild does, and
/// a rebuild gives the machine a new management certificate.
///
/// So this is not "the relay moved, sign again". It is either a relay
/// somebody has tampered with or an answer that did not come from the
/// relay, and what it would have the publisher do is sign a pack telling
/// every recipient's app to trust the new key. The wizard refuses
/// (`relay_identity::refuse_keys_changed_in_place`), signs nothing and
/// publishes nothing; the way forward is a rebuild, which the user
/// chooses. Not retryable.
pub const E_RELAY_KEYS_CHANGED: &str = "E_RELAY_KEYS_CHANGED";

/// A setup is still running for this relay: its journal is locked by a
/// live `daal-deploy` child.
pub const E_SETUP_RUNNING: &str = "E_SETUP_RUNNING";
/// Provision refused because a server for this relay already exists.
/// The tail after `": "` starts with that server's id.
pub const E_SERVER_EXISTS: &str = "E_SERVER_EXISTS";
/// This hosting company cannot do what was asked (e.g. finish a setup
/// in place on Vultr).
pub const E_NOT_SUPPORTED: &str = "E_NOT_SUPPORTED";
/// The relay's management did not answer, so nothing was changed.
pub const E_RELAY_UNREACHABLE: &str = "E_RELAY_UNREACHABLE";
/// The relay answers people but its management port refused the call:
/// it is most likely still starting (just powered on; R33). The helper
/// waited a bounded time first. Nothing was sent, and it is not this
/// network's address, so the UI never re-detects the helper IP for it;
/// it says to try again later.
pub const E_RELAY_STARTING: &str = "E_RELAY_STARTING";
/// The requested file does not exist on this phone.
pub const E_FILE_MISSING: &str = "E_FILE_MISSING";
/// The setup helper bundled with this app lacks the verb asked for.
pub const E_DEPLOY_TOO_OLD: &str = "E_DEPLOY_TOO_OLD";
/// "Use a server I already own" named a server a relay on this phone
/// uses (its record, its setup journal or its address), and the build
/// was not asked to take it over. Nothing was run.
pub const E_SERVER_IN_USE_HERE: &str = "E_SERVER_IN_USE_HERE";
/// A server picked for deletion is used by a relay on this phone.
/// Nothing was run.
pub const E_ON_THIS_PHONE: &str = "E_ON_THIS_PHONE";
/// The relay whose server would be taken over holds more than its
/// server (a reserved address, an add-on, a left or kept address).
pub const E_HAS_EXTRAS: &str = "E_HAS_EXTRAS";
/// What the person saw is no longer so (an account or a relay changed,
/// or a take-over names a relay that does not use that server).
pub const E_STALE: &str = "E_STALE";
/// Another change is running (a relay lock, or a server delete).
pub const E_BUSY: &str = "E_BUSY";
/// This hosting company cannot do what was asked from the Servers page.
pub const E_UNSUPPORTED: &str = "E_UNSUPPORTED";
/// The call asked for something it never does (e.g. `account_cleanup`
/// with a server). Nothing was run. Never reached from the screens.
pub const E_INVALID: &str = "E_INVALID";
/// `decommission` / `reprovision` refused (helper exit 8): the record's
/// server is marked `daal-uses` for ANOTHER relay, which took it over.
/// Nothing was deleted. The tail starts with the server id.
pub const E_SERVER_REUSED: &str = "E_SERVER_REUSED";
/// An address move (L3) failed after the new address landed and was
/// undone: the relay keeps its old address. The tail is
/// `<cause> <reason> <leaked>: The address was not changed. <detail>`,
/// where `<cause>` is a rotation warning code (`mirrors_short`,
/// `mirrors_blocked`, `mirrors_skipped`), `over_budget`, the inner
/// error's own `E_` code, or `error`; `<reason>` is the reason word of
/// that warning code or `-`; `<leaked>` is the hosting company's id of
/// the NEW address when it could not be given back, else `-` (never an
/// address). The screen names the next step from the words, as for the
/// warning with the same code. A build before lane 2G wrote two words.
pub const E_ADDRESS_MOVE_UNDONE: &str = "E_ADDRESS_MOVE_UNDONE";
/// A rotation failed after its update was published, so it was not
/// undone, but no history row was written. The tail is
/// `<level> <floating-IP id> <address> <note> <mirrors>: <sentence>`;
/// the id and the address are those of an L3's previous address, still
/// attached and billing, and `-` when there is none (every other rung,
/// or an L3 off the server's own address). `<note>` is the GitHub
/// note's outcome (`written`, `unconfirmed`, `not_written`,
/// `not_signed`; `-` with no GitHub switch on); `<mirrors>` is
/// `mirrors_ok`, `mirrors_short`, `mirrors_unconfirmed`, `mirrors_none`,
/// counting only refresh addresses the files name (`-` when no file
/// names a refresh address). `written` and `mirrors_ok` are sent only
/// when the shared rule (`carriers_verdict`) says the update is
/// confirmed out; otherwise a write or upload that went through is sent
/// as `unconfirmed` or `mirrors_unconfirmed` (D-C2). Both are `not_tried` when the move could
/// neither finish nor be put back and the update step never ran. A
/// build before lane 2G wrote only the first three words.
pub const E_ROTATION_NOT_RECORDED: &str = "E_ROTATION_NOT_RECORDED";
/// A kept old address was asked to be given back before the update that
/// names the new address was confirmed out, and the person did not
/// confirm "give it back anyway". Nothing was changed.
pub const E_ADDRESS_STILL_NEEDED: &str = "E_ADDRESS_STILL_NEEDED";
/// An address move was asked to land on an old address this relay
/// still keeps. Refused before the hosting company is touched: a later
/// undo of that move would give back an address people use.
pub const E_ADDRESS_IS_KEPT: &str = "E_ADDRESS_IS_KEPT";
/// An address move was asked to land on this relay's standby address.
/// Refused before the hosting company is touched: the standby is not a
/// new address, and an undo of that move would try to give it back.
pub const E_ADDRESS_IS_STANDBY: &str = "E_ADDRESS_IS_STANDBY";
/// The relay already holds four addresses (its current floating
/// address, its standby and kept old addresses), the most it can bind.
/// Refused before the hosting company is touched.
pub const E_RELAY_ADDRESSES_FULL: &str = "E_RELAY_ADDRESSES_FULL";
/// An optional add-on operation (standby address, Cloudflare, Google
/// update channel) whose code has not landed yet. Nothing was changed.
/// Not retryable: only an app update brings it (`addons::not_built`).
pub const E_NOT_BUILT: &str = "E_NOT_BUILT";

// ---- Publisher backup and restore (`publisher_backup`) ------------
//
// Tails never carry a typed word, a secret or file contents: command
// failures are written to the log.

/// The file does not start with the backup magic.
pub const E_BACKUP_NOT_A_BACKUP: &str = "E_BACKUP_NOT_A_BACKUP";
/// Truncated, extended, corrupted, out-of-bounds or invalid inside.
pub const E_BACKUP_DAMAGED: &str = "E_BACKUP_DAMAGED";
/// Made by a newer format, cipher or database than this build knows.
pub const E_BACKUP_NEWER: &str = "E_BACKUP_NEWER";
/// The typed words are not twelve list words with a valid checksum.
pub const E_BACKUP_WORDS_INVALID: &str = "E_BACKUP_WORDS_INVALID";
/// Valid words, but not the ones this file was made with.
pub const E_BACKUP_WRONG_WORDS: &str = "E_BACKUP_WRONG_WORDS";
/// No recovery words have been created (or confirmed) on this phone.
pub const E_BACKUP_NO_WORDS: &str = "E_BACKUP_NO_WORDS";
/// A confirm answer is not the word at that position.
pub const E_BACKUP_WORDS_MISMATCH: &str = "E_BACKUP_WORDS_MISMATCH";
/// There is no publisher data to back up.
pub const E_BACKUP_NOTHING: &str = "E_BACKUP_NOTHING";
/// A live relay's signing key cannot be read; the tail names the relay id.
pub const E_BACKUP_SECRET_UNREADABLE: &str = "E_BACKUP_SECRET_UNREADABLE";
/// The backup file could not be written, saved or handed over.
pub const E_BACKUP_SAVE_FAILED: &str = "E_BACKUP_SAVE_FAILED";
/// This phone has publisher data and no replace confirmation was given.
pub const E_RESTORE_WOULD_REPLACE: &str = "E_RESTORE_WOULD_REPLACE";
/// The replace confirmation was for a state that has since changed.
pub const E_RESTORE_STATE_CHANGED: &str = "E_RESTORE_STATE_CHANGED";
/// A restore committed but could not be finished.
pub const E_RESTORE_UNFINISHED: &str = "E_RESTORE_UNFINISHED";
/// The chosen file could not be opened or read (permission, a picked
/// copy already swept, an I/O error): not a judgement on its contents.
pub const E_BACKUP_READ_FAILED: &str = "E_BACKUP_READ_FAILED";
/// The restore could not be written to this phone's database (disk
/// full, busy); its single transaction rolled back, nothing changed.
pub const E_RESTORE_FAILED: &str = "E_RESTORE_FAILED";
/// A new hosting key was refused by the hosting company, or opens an
/// account without this relay's server; the stored key was kept.
pub const E_HOSTING_KEY_REJECTED: &str = "E_HOSTING_KEY_REJECTED";
pub const E_HOSTING_KEY_WRONG_ACCOUNT: &str = "E_HOSTING_KEY_WRONG_ACCOUNT";

// ---- After a restore (`restore_settle`, PB-1 / PB-2) ---------------

/// This person came from a restored backup and the relay does not know
/// them: nothing re-creates them until the person using the phone says
/// whether they still should have access.
pub const E_RESTORE_UNANSWERED: &str = "E_RESTORE_UNANSWERED";
/// There is no question about this person (never asked, or the relay has
/// not been checked yet).
pub const E_RESTORE_NOT_ASKED: &str = "E_RESTORE_NOT_ASKED";
/// This person was already answered for, the other way.
pub const E_RESTORE_ALREADY_ANSWERED: &str = "E_RESTORE_ALREADY_ANSWERED";
/// A relay-only remove named someone who is in this phone's list; they
/// are removed through their own row.
pub const E_RELAY_USER_IN_LIST: &str = "E_RELAY_USER_IN_LIST";
/// A relay-only remove named something that is not a person's name on
/// the relay (`r<n>`, n >= 1).
pub const E_RELAY_USER_INVALID: &str = "E_RELAY_USER_INVALID";
/// The person's Daal address does not decode (length, prefix, alphabet,
/// checksum); nothing was sent and the relay was not touched.
pub const E_DAAL_ADDRESS_INVALID: &str = "E_DAAL_ADDRESS_INVALID";
/// A change to this relay (address move, standby switch, rebuild) ran
/// during a health check twice in a row: what the check saw was not
/// the relay as it is, so nothing was concluded or cached.
pub const E_RELAY_CHANGING: &str = "E_RELAY_CHANGING";

/// Follows a relay-reach code when the Go helper sent the relay no
/// request in that firewall window (`mgmt.NothingSent`, wave 11 E2): the
/// relay cannot have acted on anything the window asked. Only the
/// disguise sheet reads it; a verb with more than one window (an address
/// move, a rebuild) may have changed things in an earlier one.
pub const SENT_NONE: &str = "sent=none";

/// Build a [`WizardError::Coded`] from a code constant and a tail.
pub(crate) fn coded(code: &str, tail: impl std::fmt::Display) -> WizardError {
    WizardError::Coded(format!("{code}: {tail}"))
}

/// Does this `daal-deploy` failure mean "the thing you asked for does
/// not exist on the other end", as opposed to "it failed"?
///
/// The primary signal is the CLI's **exit code 3**, which the rotation
/// verbs reserve for `mgmt.ErrCapabilityUnsupported` — the fail-closed
/// verdict of the non-mutating `GET /health` capability probe, returned
/// *before* any rotation request is sent. That probe is the safety
/// interlock this whole step rests on: an old `/rotate-credentials`
/// answers 200 and re-keys the entire box, so behaviour can never be
/// used to detect capability and a distinct exit code is how the
/// refusal arrives intact.
///
/// The text markers are the belt to that braces. They cover the second
/// "other end" — this app's own bundled `daal-deploy` predating the verb
/// (`unknown subcommand "rotate-tls"`, exit 2) — and a relay reached
/// through a path that surfaces a bare 404/405/501.
///
/// Deliberately narrow. A 4xx from an endpoint we *did* reach — 400 on a
/// missing `name`, 409 on a duplicate — is a real answer from a capable
/// box and must never be softened into "your relay is old".
pub(crate) fn looks_like_missing_capability(stderr: &str) -> bool {
    let s = stderr.to_ascii_lowercase();
    const MARKERS: &[&str] = &[
        // mgmt.ErrCapabilityUnsupported's own words, so the CLI, this
        // bridge and the UI all quote the same sentence.
        "too old for this operation",
        "too old to rotate in place",
        "unknown subcommand",
        "404 not found",
        "status 404",
        "405 method not allowed",
        "status 405",
        "501 not implemented",
        "status 501",
    ];
    MARKERS.iter().any(|m| s.contains(m))
}

/// Map a rotation subprocess failure onto the error contract.
///
/// Capability is checked BEFORE transport: a box that answered `404`
/// is reachable, so promoting it to `E_HELPER_IP_STALE` would send the
/// UI into a re-detect-and-retry loop that can never succeed and would
/// tell the user their network changed when their relay is simply old.
pub(crate) fn map_rotation_err(e: crate::cli_bridge::BridgeError) -> WizardError {
    // Exit 3 is the rotation verbs' reserved "this relay's software
    // predates the operation" code (publisher/deploy/cli/cli_rotate.go).
    // It is only meaningful for those verbs, which is why this lives in
    // the rotation-specific mapper and not in map_deploy_err.
    if let crate::cli_bridge::BridgeError::SubprocessFailed { rc: 3, stderr } = &e {
        return coded(E_RELAY_TOO_OLD, stderr.trim());
    }
    let text = e.to_string();
    if looks_like_missing_capability(&text) {
        return coded(E_RELAY_TOO_OLD, text);
    }
    map_deploy_err(e)
}

/// Does this `daal-deploy` stderr look like the box refusing us at
/// the network layer?
///
/// The publisher's IP is allowlisted on the cloud firewall for the
/// duration of one call. When the publisher moves between Wi-Fi and
/// cellular, or a CGNAT re-NATs them, the stored IP no longer matches
/// and the box becomes unreachable — not "down", *unreachable from
/// here*. The two look identical from a subprocess exit code, and the
/// difference decides whether the UI says "your relay is broken" or
/// "your network address changed, updating it" and silently retries.
///
/// We only claim staleness on transport-shaped failures. An
/// application-level error from a box we clearly reached (a 4xx from
/// the mgmt API itself, a JSON parse failure) is not an allowlist
/// problem and must not be papered over with a retry.
pub(crate) fn looks_like_stale_allowlist(stderr: &str) -> bool {
    let s = stderr.to_ascii_lowercase();
    const TRANSPORT_MARKERS: &[&str] = &[
        "connection refused",
        "connection reset",
        "no route to host",
        "network is unreachable",
        "host is unreachable",
        "i/o timeout",
        "timeout awaiting",
        "deadline exceeded",
        "dial tcp",
        "tls handshake",
        "handshake failure",
        "eof",
        "403 forbidden",
        "status 403",
        "401 unauthorized",
        "status 401",
    ];
    TRANSPORT_MARKERS.iter().any(|m| s.contains(m))
}

/// The relay-reach code the Go helper put in its stderr (F19), if any.
///
/// `daal-deploy` decides after trying every address the relay has:
/// `E_HELPER_IP_STALE:` when something answers people on 443 but the
/// management port is silent (a firewall rule for an address that is no
/// longer this phone's), `E_RELAY_STARTING:` when something answers
/// people and the management port refused (nothing listens yet: a relay
/// just powered on, R33), `E_RELAY_UNREACHABLE:` when nothing answers at
/// all. The code may follow a verb prefix on the line, so it is looked
/// for anywhere; the first one wins.
pub(crate) fn relay_reach_code(stderr: &str) -> Option<&'static str> {
    [E_RELAY_UNREACHABLE, E_HELPER_IP_STALE, E_RELAY_STARTING]
        .into_iter()
        .filter_map(|c| stderr.find(&format!("{c}:")).map(|i| (i, c)))
        .min_by_key(|(i, _)| *i)
        .map(|(_, c)| c)
}

/// Did the helper mark the reach code [`relay_reach_code`] picked as
/// "nothing sent"? True only when the FIRST `"{code}:"` in the text is
/// followed, after optional spaces, by `"sent=none:"`. A marker after a
/// different code, or later in the text, is not promoted.
pub(crate) fn relay_reach_unsent(stderr: &str, code: &str) -> bool {
    let head = format!("{code}:");
    match stderr.find(&head) {
        Some(i) => stderr[i + head.len()..]
            .trim_start_matches(' ')
            .starts_with(&format!("{SENT_NONE}:")),
        None => false,
    }
}

/// A timeout and nothing else to go on. Since F19 a timeout alone is
/// never read as the operator's network address: a dead relay address
/// times out exactly the same way.
pub(crate) fn looks_like_bare_timeout(stderr: &str) -> bool {
    let s = stderr.to_ascii_lowercase();
    ["i/o timeout", "deadline exceeded", "timeout awaiting"]
        .iter()
        .any(|m| s.contains(m))
}

/// Map a `daal-deploy` subprocess failure onto the error contract.
///
/// Code first (F19): the helper's own `E_RELAY_UNREACHABLE` /
/// `E_HELPER_IP_STALE` / `E_RELAY_STARTING` decides. Without a code, a bare timeout is
/// `E_RELAY_UNREACHABLE`; the other transport-shaped failures still
/// become `E_HELPER_IP_STALE`, so the UI can re-detect the publisher's
/// IP and retry once instead of showing a dead end.
pub(crate) fn map_deploy_err(e: crate::cli_bridge::BridgeError) -> WizardError {
    if let crate::cli_bridge::BridgeError::ServerReused { server_id, .. } = &e {
        return coded(E_SERVER_REUSED, format!("{server_id} now runs another relay"));
    }
    let text = e.to_string();
    if let Some(code) = relay_reach_code(&text) {
        // The helper's "nothing sent" moves up next to the code, so the
        // app reads it at the start (failureText.nothingSent).
        if relay_reach_unsent(&text, code) {
            return coded(code, format!("{SENT_NONE}: {text}"));
        }
        return coded(code, text);
    }
    if looks_like_bare_timeout(&text) {
        return coded(E_RELAY_UNREACHABLE, text);
    }
    if looks_like_stale_allowlist(&text) {
        return coded(E_HELPER_IP_STALE, text);
    }
    WizardError::Subprocess(text)
}

pub type Result<T> = std::result::Result<T, WizardError>;

/// `WizardCtx` carries the dependencies the command surface uses.
/// The Tauri shell builds one of these on app startup and passes
/// it into each `#[tauri::command]` shim via Tauri's State<>.
///
/// `Clone` is cheap (every field is an `Arc` or a path) and lets an
/// async command move a context onto the blocking pool.
#[derive(Clone)]
pub struct WizardCtx {
    pub db: Arc<OperatorDb>,
    /// **Legacy.** The PIN-sealed store. Read only by the one-time
    /// migration ([`migrate_from_pin`]) and probed by
    /// [`Keystore::has`]; erased by `cancel_and_cleanup` /
    /// `panic_wipe`. No live operation opens a secret from here.
    pub keystore: Arc<Keystore>,
    pub staging_dir: PathBuf,
    /// Where `daal-deploy provision --journal` writes what it creates,
    /// one file per relay (`provision_journal`). Durable app-private
    /// storage next to `wizard.db` — NOT `staging_dir`, which is
    /// scratch and is swept.
    pub journal_dir: PathBuf,
    pub cli: Arc<dyn CliRunner>,
    pub clock: Arc<dyn Fn() -> i64 + Send + Sync>,
    /// Device Custody v1 — the custody surface for **every** secret
    /// this app holds: the recipient X25519 priv, the publisher
    /// Ed25519 signing key, and the cloud/Cloudflare API tokens.
    ///
    /// This reverses the FRP-5 design, which kept publisher secrets
    /// behind a typed PIN and called that friction deliberate. It
    /// wasn't buying what it claimed. On Android the `keyring` crate
    /// has no backend, so the PIN path degraded to app-private files
    /// whose only protection was Argon2id over a 6-digit secret,
    /// while the DWK reached through `DaalKeystore.kt` is a
    /// non-exportable AndroidKeyStore key that never leaves the TEE.
    /// Dropping the PIN on Android is a security *upgrade*, and on
    /// desktop the OS keyring is at least as strong as the PIN was.
    /// What the PIN did buy was a wizard the user could not resume:
    /// it was collected on one step, never persisted, and every
    /// later step's button was disabled for invisible reasons after
    /// a relaunch.
    pub custody: Arc<dyn DeviceCustody>,
}

/// Read a publisher secret out of custody, translating custody
/// failures into the stable `E_*` codes the UI branches on.
///
/// The `NotFound` case is the interesting one: it means either "this
/// install has not run the PIN→custody migration yet" (recoverable —
/// prompt for the old PIN once) or "the key is genuinely gone"
/// (unrecoverable). `Keystore::has` is what separates them, and
/// getting that distinction wrong would either hide a recoverable
/// state behind a dead end or demand a PIN that no longer exists.
pub(crate) fn custody_get(ctx: &WizardCtx, alias: &str) -> Result<Zeroizing<Vec<u8>>> {
    // A restore that committed its rows but has not written every key
    // and file yet: no publisher operation may run on half-written
    // state. Finishes it here once, or refuses.
    crate::publisher_backup::ensure_restore_finished(ctx)?;
    match ctx.custody.get(alias) {
        Ok(b) => Ok(Zeroizing::new(b)),
        Err(e) => Err(map_custody_err(ctx, alias, e)),
    }
}

/// Presence probe: is `alias` readable from custody right now?
///
/// The plaintext is dropped through `Zeroizing` rather than as a bare
/// `Vec<u8>`. This matters more than it looks: the migration gate and
/// the relay-detail header both call `custody_status`, which walks
/// every alias — so a naive `custody.get(a).is_ok()` would copy every
/// relay's Ed25519 signing key into freed heap on each mount of the
/// publisher surface, in a crate that otherwise zeroizes carefully.
pub(crate) fn custody_has(ctx: &WizardCtx, alias: &str) -> bool {
    ctx.custody.get(alias).map(Zeroizing::new).is_ok()
}

/// Same, decoding the secret as UTF-8 (cloud + Cloudflare tokens).
pub(crate) fn custody_get_string(ctx: &WizardCtx, alias: &str) -> Result<Zeroizing<String>> {
    let bytes = custody_get(ctx, alias)?;
    let s = String::from_utf8(bytes.to_vec())
        .map_err(|e| coded(E_CUSTODY_BACKEND, format!("token is not UTF-8: {e}")))?;
    Ok(Zeroizing::new(s))
}

pub(crate) fn map_custody_err(ctx: &WizardCtx, alias: &str, e: CustodyError) -> WizardError {
    match e {
        CustodyError::Locked => coded(
            E_CUSTODY_LOCKED,
            "unlock this device's key store to continue",
        ),
        CustodyError::WrongPassphrase => {
            coded(E_CUSTODY_WRONG_PASS, "that passphrase does not match")
        }
        CustodyError::NotFound(_) => {
            if ctx.keystore.has(alias) {
                coded(
                    E_LEGACY_PIN_REQUIRED,
                    format!("{alias} is still sealed under your old PIN"),
                )
            } else {
                coded(E_SECRET_MISSING, format!("no key stored for {alias}"))
            }
        }
        // BindingMismatch outside the passphrase-attribution window,
        // Backend (Android JNI / keyring), and every crypto-layer
        // failure are all "the key store is not answering correctly".
        // There is nothing the user can type to fix any of them.
        other => coded(E_CUSTODY_BACKEND, other),
    }
}

/// Write a publisher secret into custody under the same code mapping.
pub(crate) fn custody_put(ctx: &WizardCtx, alias: &str, secret: &[u8]) -> Result<()> {
    ctx.custody
        .put(alias, secret)
        .map_err(|e| map_custody_err(ctx, alias, e))
}

/// Read the persisted helper IP for an operator, or fail with
/// `E_HELPER_IP_MISSING` **before** spawning any subprocess.
///
/// Every mgmt-plane call needs this: `daal-deploy` punches an
/// ephemeral cloud-firewall rule for the publisher's own public IP
/// immediately before talking to the box. Failing here — cheaply,
/// with a code the UI can act on — beats a 30-second subprocess
/// timeout that surfaces as "connection refused".
pub(crate) fn require_helper_ip(ctx: &WizardCtx, operator_id: i64) -> Result<String> {
    let row = ctx.db.get(operator_id)?;
    if row.helper_ip.trim().is_empty() {
        return Err(coded(
            E_HELPER_IP_MISSING,
            "this device's public IP is not known yet",
        ));
    }
    Ok(row.helper_ip)
}

/// Accept an IPv4 dotted-quad or an IPv6 textual address. Rejecting
/// anything else is what stops a captive-portal HTML page from being
/// stored as a helper IP by the auto-detect path.
pub fn is_valid_ip(s: &str) -> bool {
    s.trim().parse::<std::net::IpAddr>().is_ok()
}

/// `OperatorSummary` is the shape returned by `list_operators` —
/// everything the relay list needs to render one card, in one call.
///
/// It is deliberately fat. The previous shape carried id / status /
/// provider / region / server_type only, so two relays on the same
/// provider and region were literally indistinguishable in the
/// picker, and the recipient counts had to come from an N+1 of
/// `recipient_list(id)` per row. Every field below is already in
/// hand when we walk the rows; returning them costs one extra
/// COUNT per operator and removes a whole class of "which one is
/// this?" from the UI.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OperatorSummary {
    pub id: i64,
    pub status: String,
    pub provider: String,
    pub region: String,
    pub server_type: String,
    pub publisher_pub_hex: String,
    pub created_at_unix: i64,
    /// V012 nickname; "" when the user never named it.
    pub nickname: String,
    /// From the OperatorRecord; "" until provisioned.
    pub public_ip: String,
    pub public_ipv6: String,
    pub server_id: String,
    /// V012 helper IP; "" when never detected.
    pub helper_ip: String,
    pub last_provisioned_at_unix: i64,
    pub decommissioned_at_unix: i64,
    /// True once a RelayPack has been bound and signed for this relay.
    pub has_signed_sbp: bool,
    pub signed_sbp_at_unix: i64,
    pub live_recipient_count: i64,
    pub total_recipient_count: i64,
    /// Wave 3 Step 9 (L3): the provider-side id of the floating IP
    /// currently attached to this relay, or "" when it has none.
    ///
    /// IT IS NOT A GATE ON THE ADDRESS SWAP, and reading it as one was
    /// the bug. Before Step 9 nothing in this repo could mint a
    /// floating IP, so an empty value did mean "there is nothing to
    /// swap and the operator must reserve one at the provider first" —
    /// and the relay screen disabled the rung on exactly that basis.
    /// Step 9 made an empty id the SELF-SERVICE path: `assign-fip`
    /// with no --fip-id reserves one in the relay's own region. So the
    /// value that used to mean "unavailable" now means "we will
    /// reserve", and every relay in the field has it empty, because
    /// none of them could have had one. Gating on it disabled the
    /// wave's headline capability on 100% of relays.
    ///
    /// What it is FOR: telling the operator which address they are on,
    /// and letting the swap refuse a re-attach of that same address —
    /// a no-op that would otherwise report a successful rotation.
    pub floating_ip_id: String,
    /// F20: the server's own IPv4 (`server_ipv4` in the record), kept
    /// after a standby switch or an address move made `public_ip` a
    /// reserved address. "" when the record predates it.
    #[serde(default)]
    pub server_ipv4: String,
    /// Whether this relay's provider adapter can reserve an address by
    /// itself. True on Hetzner; false on adapters that can only attach
    /// one the operator already owns, where L3 needs an id typed in.
    ///
    /// Derived from the provider rather than from the record, because
    /// "can this account mint an address" is a property of the adapter
    /// and the UI must not infer it from whether an address happens to
    /// be attached today.
    pub can_reserve_address: bool,
    /// The toolbox profile slug this relay was built with, e.g.
    /// "iran-default". L6's entire payload is a DIFFERENT one, and
    /// `rotate_execute` refuses the rung when the two match — so a
    /// screen that cannot see this value can only offer the operator a
    /// choice that includes a guaranteed error.
    pub toolbox_profile: String,
    /// The transport families this relay actually serves, computed the
    /// same way the rebuild computes them.
    ///
    /// WHY THIS IS NOT `enabled_families`. That field exists only on
    /// the PRE-provision record: `provision` writes the Go
    /// `OperatorRecord` back and `update_record_json` replaces the
    /// stored JSON wholesale, and that struct has no such field
    /// (provider/types.go). So on every provisioned relay the record's
    /// `enabled_families` is empty and `rotation_families` falls
    /// through to the candidate list — which is exactly what an L4/L6
    /// rebuild is handed and what the Go side then INTERSECTS with the
    /// target profile.
    ///
    /// The consequence is the reason the UI needs this: intersection
    /// only ever shrinks, so an L6 can remove a family and can never
    /// add one back. A profile change in the widening direction is a
    /// different slug (so the wizard allows it) that yields an
    /// identical family set — a destroy-and-rebuild for no observable
    /// change. The confirm sheet computes that from this field and
    /// refuses it.
    pub served_families: Vec<String>,
    /// A cloud token is stored for this relay (the alias is set; custody
    /// is not read).
    #[serde(default)]
    pub has_cloud_token: bool,
    /// Pre-provision, and a setup journal exists: a setup was started
    /// and did not finish.
    #[serde(default)]
    pub setup_interrupted: bool,
    /// Live people whose credentials were minted on a box this relay no
    /// longer runs on (D2).
    #[serde(default)]
    pub people_needing_renewal: i64,
    /// People restored from a backup whom the relay did not know, waiting
    /// for the person to say whether they still should have access
    /// (PB-1, `wizard_restore_unsettled`).
    #[serde(default)]
    pub people_needing_answer: i64,
    /// Addresses still reserved (and billing) after the server was
    /// deleted (D4).
    #[serde(default)]
    pub unreleased_addresses: Vec<String>,
    /// Old addresses this relay still answers on after an address move,
    /// which only the person gives back, from the card (design-2G A2).
    /// Never in `unreleased_addresses`.
    #[serde(default)]
    pub kept_addresses: Vec<KeptAddressSummary>,
    /// The relay was built with a site name (SITE-NAME), so its hello
    /// switch can be shown. The name itself never leaves this crate.
    #[serde(default)]
    pub has_site_name: bool,
    /// V022: the hello switch. Means something only with a site name.
    #[serde(default)]
    pub hello_name_on: bool,
}

/// One kept address as the relay card shows it (design-2G A2).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct KeptAddressSummary {
    pub ip: String,
    pub fip_id: String,
    /// Why it is kept: see `operator_db::KeptAddress`.
    pub kept: String,
    pub at_unix: i64,
    /// Computed now by the wizard, and again when the person presses the
    /// button: the update naming the current address is confirmed out,
    /// or the address is one nobody's file names.
    pub safe_to_release: bool,
    /// What the person waits for: `pack` | `github` | `refresh` | `code` |
    /// `none` (the first step to take; see `carriers_verdict`). `code`: a
    /// `standby_switch` entry with no carrier that can confirm, where every
    /// live person's file reaches the current address directly or through
    /// the sealed standby (`recipient_book::standby_kept_word`);
    /// the person sends the switch code. Not safe. `everyone`: the same,
    /// except that the file for everyone is out and was not made on the
    /// current address, so it must be replaced first
    /// (`recipient_book::standby_kept_word`). Not safe either. `made`: the
    /// same, except that every known file already names the current
    /// address (nobody needs a new file or the code); people may not have
    /// opened theirs yet. Not safe either. `everyone_made` (wave 11 E3):
    /// no live person, and the file for everyone is out and names the
    /// current address (its old copies stopped working). Not safe either.
    pub wait_on: String,
    /// A give-back of this address was tried and failed (`kept` keeps
    /// its reason). The card shows the failed line for it.
    #[serde(default)]
    pub failed: bool,
    /// KEPT-ID-CHECK: the hosting company names another address for this
    /// id. No give-back is offered; the card says so.
    #[serde(default)]
    pub mismatch: bool,
}

/// `OperatorState` is the full resumable state returned by
/// `get_operator_state`. The React wizard uses this to jump to
/// the correct step on mount and to populate all fields without
/// re-entering data the user already provided.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct OperatorState {
    pub id: i64,
    pub status: String,
    pub provider: String,
    pub region: String,
    pub server_type: String,
    pub publisher_pub_hex: String,
    pub has_cloud_token: bool,
    pub has_publisher_key: bool,
    pub is_provisioned: bool,
    pub has_signed_sbp: bool,
    /// The wizard step the user should resume from. One of:
    /// "provider", "pricing", "keys", "provision", "sign", "distribute", "done".
    ///
    /// These strings are the **stable** resume vocabulary. The React
    /// wizard collapsed 7 screens into 3 and maps these onto screen
    /// indices in one place (`stepIdToIdx`); do not rename them here
    /// to match the new screen names or every resume breaks.
    pub wizard_step: String,
    pub created_at_unix: i64,
    /// V012 nickname, so a resume can rehydrate the name field
    /// without a second round-trip.
    pub nickname: String,
    /// From the OperatorRecord; "" until provisioned.
    pub public_ip: String,
    /// V012 helper IP; "" when never detected.
    pub helper_ip: String,
}

/// Derive the wizard step from the operator's DB state.
fn derive_wizard_step(row: &crate::operator_db::OperatorRow) -> &'static str {
    if row.cloud_token_keystore_alias.is_empty() {
        return "provider";
    }
    // A provisioned operator resumes at the share/distribute step.
    // Check this BEFORE the region/server_type probe below: Hetzner's
    // create response can omit those fields, and without the shortcut
    // a fully-provisioned server would regress to "pricing" and
    // re-run a size choice it can no longer act on.
    if row.status == "provisioned" {
        if row.signed_sbp_sha256.is_some() {
            return "distribute";
        }
        return "sign";
    }
    // Parse the record to check for region/server_type
    if let Ok(rec) = serde_json::from_str::<serde_json::Value>(&row.operator_record_json) {
        let region = rec
            .get("region")
            .and_then(|v| v.as_str())
            .unwrap_or_default();
        let server_type = rec
            .get("server_type")
            .and_then(|v| v.as_str())
            .unwrap_or_default();
        if region.is_empty() || server_type.is_empty() {
            return "pricing";
        }
    }
    if row.publisher_pub_hex.is_empty() {
        return "keys";
    }
    if row.status == "pre-provision" {
        return "provision";
    }
    if row.signed_sbp_sha256.is_none() {
        return "sign";
    }
    "distribute"
}

/// Return the full resumable state for an operator. Reads only
/// non-secret metadata from the DB — it never touches custody, so it
/// is always safe to call on mount.
pub fn get_operator_state(ctx: &WizardCtx, operator_id: i64) -> Result<OperatorState> {
    let row = ctx.db.get(operator_id)?;
    let rec: serde_json::Value =
        serde_json::from_str(&row.operator_record_json).unwrap_or_default();
    let field = |k: &str| -> String {
        rec.get(k)
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string()
    };
    let region = field("region");
    let server_type = field("server_type");
    let step = derive_wizard_step(&row);
    Ok(OperatorState {
        id: row.id,
        status: row.status.clone(),
        provider: row.cloud_provider.clone(),
        region,
        server_type,
        publisher_pub_hex: row.publisher_pub_hex.clone(),
        has_cloud_token: !row.cloud_token_keystore_alias.is_empty(),
        has_publisher_key: !row.publisher_pub_hex.is_empty(),
        is_provisioned: row.status == "provisioned",
        has_signed_sbp: row.signed_sbp_sha256.is_some(),
        wizard_step: step.to_string(),
        created_at_unix: row.created_at_unix,
        nickname: row.nickname.clone(),
        public_ip: field("public_ip"),
        helper_ip: row.helper_ip.clone(),
    })
}

/// Step 1a: store the cloud-provider token under device custody.
///
/// `operator_id` selects between INSERT and UPDATE. Passing `None`
/// creates a new relay; passing `Some(id)` re-points an existing
/// pre-provision row at a (possibly new) token. The UPDATE branch is
/// not a nicety: without it, walking Back then Next on the wizard's
/// first screen INSERTed a second operator row every time, quietly
/// littering the relay list with half-built duplicates that each
/// held their own keystore aliases.
pub fn store_cloud_token(
    ctx: &WizardCtx,
    provider: &str,
    token: &str,
    operator_id: Option<i64>,
) -> Result<i64> {
    if token.trim().is_empty() {
        return Err(WizardError::EmptyToken);
    }
    let now = (ctx.clock)();

    if let Some(id) = operator_id {
        // UPDATE: the row exists; re-seal the token under its
        // canonical alias and re-point the provider if it changed.
        let row = ctx.db.get(id)?;
        // A relay that exists lives at one hosting company: its record
        // holds the server id, address and management port, which the
        // PreProvisionRecord round trip below would drop. A different
        // provider for it is a mistake, never a re-point.
        if row.cloud_provider != provider && row.status != "pre-provision" {
            return Err(WizardError::Validation(format!(
                "relay {id} lives at {}, not {provider}; its key cannot move to another company",
                row.cloud_provider
            )));
        }
        let token_alias = cloud_alias(id);
        custody_put(ctx, &token_alias, token.as_bytes())?;
        ctx.db.update_token_alias(id, &token_alias)?;
        if row.cloud_provider != provider {
            ctx.db.set_cloud_provider(id, provider)?;
            let mut rec: PreProvisionRecord =
                serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;
            rec.provider = provider.to_string();
            let body = serde_json::to_string(&rec).map_err(StagingError::from)?;
            ctx.db.update_record_json(id, &body)?;
        }
        // A key this phone holds may open another account: the
        // Servers reminder reads the accounts again.
        crate::servers::forget_check(ctx);
        return Ok(id);
    }

    // INSERT: placeholder row first so we have an id to bind the
    // custody alias to.
    let initial_record = PreProvisionRecord::new(provider, "", "", "iran-default", vec![], "");
    let initial_json = serde_json::to_string(&initial_record).map_err(StagingError::from)?;
    let id = ctx.db.insert_pre_provision(
        &initial_json,
        "", // no pubkey yet (keygen not run)
        "", // no priv alias yet
        provider,
        &cloud_alias(0), // overwrite below after id is known
        now,
    )?;
    let token_alias = cloud_alias(id);
    custody_put(ctx, &token_alias, token.as_bytes())?;
    // Update the row with the now-known token alias.
    ctx.db.update_record_json(id, &initial_json)?;
    ctx.db.update_token_alias(id, &token_alias)?;
    crate::servers::forget_check(ctx);
    Ok(id)
}

/// A hosting key a new relay at `provider` can start with, so the key
/// is not pasted again: the connected account's (Accounts page), or
/// else one another relay already holds.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct SavedCloudToken {
    /// The relay whose key it is; 0 when it is the account's.
    pub operator_id: i64,
    /// The person's name for that relay; empty when they gave none, and
    /// for the account's key.
    pub nickname: String,
    /// True: the connected account's key (`hosting_account`).
    #[serde(default)]
    pub account: bool,
}

/// Which saved hosting key a new relay at `provider` would use: the
/// account key when the Accounts page connected one and custody can read
/// it; otherwise the newest relay at that company that is not deleted
/// and whose key custody can read right now. `None` when there is none.
/// Reads no secret into the result.
pub fn saved_cloud_token(ctx: &WizardCtx, provider: &str) -> Result<Option<SavedCloudToken>> {
    if crate::hosting_account::has_account_key(ctx, provider) {
        return Ok(Some(SavedCloudToken {
            operator_id: 0,
            nickname: String::new(),
            account: true,
        }));
    }
    let mut rows = ctx.db.list()?;
    rows.sort_by_key(|r| std::cmp::Reverse(r.id));
    Ok(rows
        .into_iter()
        .filter(|r| r.cloud_provider == provider && r.status != "decommissioned")
        .find(|r| {
            !r.cloud_token_keystore_alias.is_empty()
                && custody_has(ctx, &r.cloud_token_keystore_alias)
        })
        .map(|r| SavedCloudToken {
            operator_id: r.id,
            nickname: r.nickname,
            account: false,
        }))
}

/// Start a new relay at `provider` with the saved hosting key (the
/// account's first, see [`saved_cloud_token`]). The key is copied
/// inside custody under the new relay's own alias, so forgetting the
/// account key or deleting either relay leaves the new relay's key
/// alone, and it never passes through the UI.
pub fn reuse_cloud_token(ctx: &WizardCtx, provider: &str) -> Result<i64> {
    let src = saved_cloud_token(ctx, provider)?.ok_or(WizardError::EmptyToken)?;
    let alias = if src.account {
        crate::hosting_account::account_alias(provider)
    } else {
        ctx.db.get(src.operator_id)?.cloud_token_keystore_alias
    };
    let token = custody_get_string(ctx, &alias)?;
    store_cloud_token(ctx, provider, &token, None)
}

/// Seal the operator's Cloudflare API token under device custody.
///
/// This lives here rather than inline in the Tauri shim so it goes
/// through [`custody_put`] like every other secret-touching command.
/// Calling `ctx.custody.put` directly loses the stable `E_CUSTODY_*`
/// prefix, and the React layer branches on that prefix to decide
/// whether to offer the unlock sheet, the migration sheet, or a plain
/// retry — a bare "custody is locked; call unlock() with a passphrase
/// first" string gets none of them.
pub fn store_cloudflare_token(ctx: &WizardCtx, operator_id: i64, token: &str) -> Result<()> {
    if token.trim().is_empty() {
        return Err(WizardError::EmptyToken);
    }
    // Confirm the operator exists before minting an alias bound to it.
    let _ = ctx.db.get(operator_id)?;
    custody_put(ctx, &cloudflare_alias(operator_id), token.as_bytes())
}

/// Every server on the draft's hosting account, each with its place
/// (PB-26: labelled, not hidden). See [`crate::servers::list_existing_servers`].
pub fn list_existing_servers(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<crate::servers::ExistingServers> {
    crate::servers::list_existing_servers(ctx, operator_id)
}

/// List available server types for the operator's cloud provider.
/// Reads the stored token and calls `daal-deploy list-server-types`.
pub fn list_server_types(
    ctx: &WizardCtx,
    operator_id: i64,
    region: &str,
) -> Result<Vec<crate::cli_bridge::ServerTypeOption>> {
    let row = ctx.db.get(operator_id)?;
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let types = ctx
        .cli
        .run_list_server_types(&row.cloud_provider, region, token.as_str())
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    Ok(types)
}

/// List the server types a DIFFERENT cloud account offers — the
/// read-only lookup L5's sheet is built on.
///
/// # Why this is not `list_server_types`
///
/// [`list_server_types`] answers for the account this relay already
/// lives on: it reads `row.cloud_provider` and the one stored
/// credential. L5 moves the relay to an account Daal has never talked
/// to, and every value involved — provider, region, plan, credential —
/// is one this operator row has never held. There is nothing stored to
/// look any of them up with.
///
/// # The credential does not touch disk or the database
///
/// It arrives as an argument, is handed to the CLI for one call, and is
/// dropped. `custody_put` happens exactly once for a second provider's
/// token — in the L5 arm of `rotate_execute`, AFTER `provision` has
/// returned a live server — because a credential stored before the
/// rebuild is known to have worked is a credential for a relay that may
/// not exist, on a row that still names the old provider. If the
/// operator abandons the sheet, Daal has kept nothing.
///
/// # What one call proves
///
/// The same three facts the L4/L5 pre-provider guards check before
/// either destroying leg runs: the credential authenticates on the new
/// provider, the region code exists in that provider's vocabulary, and
/// the plan is sold there. The sheet asks so the operator can PICK from
/// what is really on offer; the guard asks again at press time because
/// the sheet is not the only thing that can reach the arm.
pub fn list_server_types_for(
    ctx: &WizardCtx,
    provider: &str,
    region: &str,
    token: &str,
) -> Result<Vec<crate::cli_bridge::ServerTypeOption>> {
    if provider.trim().is_empty() {
        return Err(WizardError::Pricing("provider is required".into()));
    }
    if region.trim().is_empty() {
        return Err(WizardError::Pricing("region is required".into()));
    }
    if token.trim().is_empty() {
        return Err(WizardError::EmptyToken);
    }
    let types = ctx
        .cli
        .run_list_server_types(provider.trim(), region.trim(), token.trim())
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    Ok(types)
}

/// What is left on the operator's cloud account — the record-free
/// answer to "did that failed rebuild leave something billing?".
///
/// # Why this exists as an app surface at all
///
/// `cli_account.go` argues, correctly, that the audit cannot be a
/// record-driven screen: the orphan it exists for is born in the window
/// where the wizard's record write never happened. It then names the
/// honest cost of leaving it CLI-only — "the app is the surface the
/// operator actually opens, and a CLI verb they never hear about is a
/// fix nobody runs" — and hands the wiring to whoever owns the UI.
///
/// That cost is not hypothetical here. The publisher has no shell and
/// no token file: the credential lives under device custody, and
/// `cli_bridge` materialises it as a mode-0600 temp file for the
/// duration of one verb. An operator told to run
/// `daal-deploy account-audit --token-file <token>` after a failed
/// rebuild is being told to use a file they do not have and cannot
/// make.
///
/// # What this does NOT do
///
/// It does not reclaim. `account-reclaim` deletes, and the read-only
/// verb and the destructive one must not be one tap apart any more than
/// they are one typo apart in the CLI. This returns evidence; acting on
/// it stays deliberate.
///
/// The provider and credential come from the operator row, so this
/// answers for the account THIS relay is on. After a failed L5 the row
/// still names the provider being left — which is the account the
/// stranded server is on, and therefore the right one to ask.
pub fn account_audit(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<crate::cli_bridge::AccountAuditReport> {
    let row = ctx.db.get(operator_id)?;
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let report = ctx
        .cli
        .run_account_audit(&row.cloud_provider, token.as_str(), &[], false)
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    Ok(report)
}

/// Step 1b: live read-only pricing lookup. Reads the cloud token,
/// hands it to the FRP-4a CLI, returns the Pricing JSON.
pub fn pricing_lookup(
    ctx: &WizardCtx,
    operator_id: i64,
    region: &str,
    server_type: &str,
) -> Result<Pricing> {
    let row = ctx.db.get(operator_id)?;
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let pricing = ctx
        .cli
        .run_pricing(&row.cloud_provider, region, server_type, token.as_str())
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    Ok(pricing)
}

/// Step 2: persist the user's region/server-type/toolbox-profile +
/// enabled-families selection into the operator's record JSON.
///
/// # Why this patches a `Value` instead of a typed round-trip
///
/// Before provisioning, `operator_record_json` holds a
/// [`PreProvisionRecord`]. **After** provisioning it holds the full
/// FRP-4b `OperatorRecord` daal-deploy emitted, which carries the
/// mgmt plane (`mgmt_port`, `mgmt_tls_fingerprint`) and the box's
/// connection material (`reality_public_key`, `tls_cert_sha256`) —
/// none of which exist on `PreProvisionRecord`. Deserialising into
/// that struct and re-serialising therefore *silently deletes* them,
/// and nothing ever writes them back: `write_record_staging` would
/// hand daal-deploy a record with no mgmt port and no TLS pin, so
/// every users-* call would fail for good and every `.sbp`/`.sbpx`
/// built afterwards would be non-connectable. The relay would be
/// unmanageable with no way back short of a reprovision.
///
/// That is not hypothetical: the build screen re-runs this stage from
/// the top on every "Try again", including retries after the box is
/// already up. Patching the parsed JSON in place keeps every key the
/// struct does not model.
pub fn select_profile(
    ctx: &WizardCtx,
    operator_id: i64,
    region: &str,
    server_type: &str,
    toolbox_profile: &str,
    enabled_families: Vec<String>,
) -> Result<()> {
    let row = ctx.db.get(operator_id)?;
    // A provisioned box's region and server type are facts about a
    // machine that already exists, not a preference the plan screen
    // still owns. Rewriting them would make the record disagree with
    // the running server. Idempotent no-op rather than an error so a
    // retry higher up the chain can never be turned into a failure.
    if row.status == "provisioned" {
        return Ok(());
    }
    let mut rec: serde_json::Value =
        serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;
    let obj = rec.as_object_mut().ok_or_else(|| {
        WizardError::Pricing("operator record JSON is not an object".into())
    })?;
    obj.insert("region".into(), region.into());
    obj.insert("server_type".into(), server_type.into());
    obj.insert("toolbox_profile".into(), toolbox_profile.into());
    obj.insert(
        "enabled_families".into(),
        serde_json::Value::from(enabled_families),
    );
    let body = serde_json::to_string(&rec).map_err(StagingError::from)?;
    ctx.db.update_record_json(operator_id, &body)?;
    Ok(())
}

/// Step 3a: generate a fresh publisher keypair, wrap it under device
/// custody, store the alias on the operator row, return the
/// fingerprint to render.
pub fn publisher_keygen(ctx: &WizardCtx, operator_id: i64) -> Result<Fingerprint> {
    let key = publisher_key::generate();
    seal_and_store_publisher(ctx, operator_id, &key.priv_bytes, &key.pub_bytes)?;
    Ok(key.fingerprint)
}

/// Step 3b: import an existing publisher key. `priv_bytes_b64` is
/// base64 of the 32- or 64-byte raw form. This is also the restore
/// path for a recovery blob written by [`export_recovery_key`].
pub fn publisher_keyimport(
    ctx: &WizardCtx,
    operator_id: i64,
    priv_bytes_b64: &str,
) -> Result<Fingerprint> {
    let raw = B64
        .decode(priv_bytes_b64.trim().as_bytes())
        .map_err(|e| WizardError::Pricing(format!("base64: {e}")))?;
    let key = publisher_key::import(&raw)?;
    seal_and_store_publisher(ctx, operator_id, &key.priv_bytes, &key.pub_bytes)?;
    Ok(key.fingerprint)
}

/// The check words of a relay's stored publisher key: the words the
/// family's phone shows for a file from this relay (UX-28 send sheet,
/// and a publisher who opens the app again). Reads only the public key
/// on the operator row, so it needs no key custody and never touches
/// the signing key. A relay with no key yet is an error, never empty
/// words that a screen might show as "no words to check".
pub fn publisher_check_words(ctx: &WizardCtx, operator_id: i64) -> Result<Fingerprint> {
    let row = ctx.db.get(operator_id)?;
    Ok(publisher_key::fingerprint_for_pub_hex(&row.publisher_pub_hex)?)
}

fn seal_and_store_publisher(
    ctx: &WizardCtx,
    operator_id: i64,
    priv_bytes: &[u8],
    pub_bytes: &[u8; 32],
) -> Result<()> {
    let alias = pub_alias(operator_id);
    custody_put(ctx, &alias, priv_bytes)?;
    let pub_hex = hex_of(pub_bytes);
    let pub_b64 = B64.encode(pub_bytes);
    // Update record JSON with the pubkey, and update the row's
    // pub_hex + alias columns.
    let row = ctx.db.get(operator_id)?;
    let mut rec: PreProvisionRecord =
        serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;
    rec.publisher_pub_key = pub_b64;
    let body = serde_json::to_string(&rec).map_err(StagingError::from)?;
    ctx.db.update_record_json(operator_id, &body)?;
    ctx.db
        .update_publisher_columns(operator_id, &pub_hex, &alias)?;
    Ok(())
}

/// `SubkeyRotateResult` mirrors the JSON line emitted by
/// `daal-publish subkey rotate --json` plus the wizard-side
/// metadata derived from it (rotation timestamp, parsed cert
/// validity in unix seconds for easier 75%/95% lifetime maths).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq)]
pub struct SubkeyRotateResult {
    pub subkey_dir: String,
    pub subkey_pub_path: String,
    pub subkey_priv_path: String,
    pub subkey_cert_path: String,
    pub subkey_meta_path: String,
    pub valid_from: String,
    pub valid_until: String,
    pub label: String,
    pub root_fingerprint_hex: String,
    pub subkey_fingerprint_hex: String,
    /// Wizard-side fields (not in the CLI JSON):
    pub rotated_at_unix: i64,
    pub valid_from_unix: i64,
    pub valid_until_unix: i64,
}

/// Per-CLI shape directly read from `daal-publish subkey
/// rotate --json` stdout.
#[derive(Debug, Clone, Deserialize)]
struct CliSubkeyRotateLine {
    pub subkey_dir: String,
    pub subkey_pub_path: String,
    pub subkey_priv_path: String,
    pub subkey_cert_path: String,
    pub subkey_meta_path: String,
    pub valid_from: String,
    pub valid_until: String,
    pub label: String,
    pub root_fingerprint_hex: String,
    pub subkey_fingerprint_hex: String,
}

/// FRP-7.5: rotate the operator's publisher sub-key. Steps:
///
///   1. Read the root publisher.priv out of device custody.
///   2. (was: PIN validation — gone with the PIN.)
///   3. Write the root priv to a 0o600 tempfile.
///   4. Spawn `daal-publish subkey rotate --json`. The subprocess
///      mints a fresh sub-key, signs a 90-day cert with the root,
///      and writes subkey.{pub,priv,cert,meta.json} into the
///      sub-keys tree alongside the operator's keystore.
///   5. Delete the root-priv tempfile (drop runs unlink + zeroize).
///   6. Parse the JSON output line; load the cert bytes from disk
///      to store inline in the V004 row (lets the wizard compute
///      lifetime % without re-reading disk on every banner tick).
///   7. Insert a fresh V004 `subkeys` row with active=1; the prior
///      row (if any) flips to active=0 in the same transaction.
///
/// Returns the structured result so the caller (Tauri shim) can
/// hand the keystore paths and validity window to the UI.
///
/// Position B preserved: the function spawns ONLY `daal-publish`
/// (no network IO). The root priv lives in a tempfile only for
/// the duration of the subprocess call; tempfile is mode 0o600
/// and is unlinked + zeroed on drop.
pub fn subkey_rotate(
    ctx: &WizardCtx,
    operator_id: i64,
    validity: &str,
    label: &str,
) -> Result<SubkeyRotateResult> {
    use std::io::Write as _;
    use std::process::Command;

    // Read root priv out of custody. `custody_get` returns
    // Zeroizing<Vec<u8>> so the bytes are wiped when this scope exits.
    let row = ctx.db.get(operator_id)?;
    let mut root_priv = custody_get(ctx, &row.publisher_priv_keystore_alias)?;

    // Write root priv to a 0o600 tempfile.
    let tmp_dir = ctx.staging_dir.join("tmp-subkey-rotate");
    std::fs::create_dir_all(&tmp_dir).map_err(|e| WizardError::Pricing(e.to_string()))?;
    let priv_path = tmp_dir.join(format!("root-{}.priv", operator_id));
    {
        // Open with mode 0o600 (POSIX). On non-POSIX targets
        // we fall back to a regular create + (best-effort) chmod
        // that the OS may ignore.
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            let mut f = std::fs::OpenOptions::new()
                .create(true)
                .truncate(true)
                .write(true)
                .mode(0o600)
                .open(&priv_path)
                .map_err(|e| WizardError::Pricing(e.to_string()))?;
            f.write_all(&root_priv)
                .map_err(|e| WizardError::Pricing(e.to_string()))?;
        }
        #[cfg(not(unix))]
        {
            let mut f = std::fs::File::create(&priv_path)
                .map_err(|e| WizardError::Pricing(e.to_string()))?;
            f.write_all(&root_priv)
                .map_err(|e| WizardError::Pricing(e.to_string()))?;
        }
    }
    // Zeroize the in-memory copy as soon as the tempfile is written.
    root_priv.zeroize();

    // Out-dir for the new sub-key — co-located with the wizard's
    // staging area, namespaced by operator id.
    //
    // TODO(custody): `daal-publish subkey rotate` writes
    // subkey.priv here in PLAINTEXT (mode 0o600, but plaintext) and
    // we persist only its path in the V004 row; `sign_relaypack` and
    // `publish_freshness_after_rotate` then read it straight off
    // disk. The PIN never protected this file — it gated the command
    // that produced it and nothing more — so removing the PIN loses
    // nothing here, but the gap is real and predates this change: a
    // rotated operator's active signing key sits unwrapped in the
    // staging dir. The fix is to wrap the sub-key priv under
    // `DeviceCustody` (alias `daal.subkey.<operator_id>.priv`) and
    // materialise a 0o600 tempfile only for the subprocess call, the
    // same shape `publish_freshness_after_rotate` already uses for
    // the root key. Out of scope for this phase because it needs a
    // V013 column swap plus a migration for existing rows.
    let out_dir = ctx
        .staging_dir
        .join("subkeys")
        .join(operator_id.to_string());
    std::fs::create_dir_all(&out_dir).map_err(|e| WizardError::Pricing(e.to_string()))?;

    // Spawn daal-publish.
    let bin = std::env::var("DAAL_PUBLISH_BIN").unwrap_or_else(|_| "daal-publish".to_string());
    let output = Command::new(&bin)
        .arg("subkey")
        .arg("rotate")
        .arg("--root-priv")
        .arg(&priv_path)
        .arg("--out-dir")
        .arg(&out_dir)
        .arg("--validity")
        .arg(validity)
        .arg("--label")
        .arg(label)
        .arg("--json")
        .output();

    // Always best-effort delete the priv tempfile.
    let _ = std::fs::remove_file(&priv_path);

    let output = output.map_err(|e| {
        WizardError::Pricing(format!("daal-publish subkey rotate spawn failed: {e}"))
    })?;
    if !output.status.success() {
        let stderr = String::from_utf8_lossy(&output.stderr).to_string();
        return Err(WizardError::Pricing(format!(
            "daal-publish subkey rotate failed (rc={}): {}",
            output.status.code().unwrap_or(-1),
            stderr
        )));
    }
    let line: CliSubkeyRotateLine = serde_json::from_slice(&output.stdout)
        .map_err(|e| WizardError::Pricing(format!("parse subkey rotate JSON: {e}")))?;

    // Parse the cert validity window into unix seconds for fast
    // lifetime maths in the wizard (75%/95% banner thresholds).
    let valid_from_unix = parse_rfc3339_unix(&line.valid_from)
        .map_err(|e| WizardError::Pricing(format!("parse valid_from: {e}")))?;
    let valid_until_unix = parse_rfc3339_unix(&line.valid_until)
        .map_err(|e| WizardError::Pricing(format!("parse valid_until: {e}")))?;
    let rotated_at_unix = (ctx.clock)();

    // Read the cert JSON bytes off disk — small, but needed by
    // the wizard to render the cert summary without re-reading
    // every time.
    let cert_json = std::fs::read_to_string(&line.subkey_cert_path)
        .map_err(|e| WizardError::Pricing(format!("read cert: {e}")))?;

    // Persist the rotation in V004.
    ctx.db.insert_subkey_rotation(
        operator_id,
        &line.subkey_fingerprint_hex,
        &line.subkey_pub_path,
        &line.subkey_priv_path,
        &line.subkey_cert_path,
        &cert_json,
        &line.label,
        valid_from_unix,
        valid_until_unix,
        rotated_at_unix,
    )?;

    Ok(SubkeyRotateResult {
        subkey_dir: line.subkey_dir,
        subkey_pub_path: line.subkey_pub_path,
        subkey_priv_path: line.subkey_priv_path,
        subkey_cert_path: line.subkey_cert_path,
        subkey_meta_path: line.subkey_meta_path,
        valid_from: line.valid_from,
        valid_until: line.valid_until,
        label: line.label,
        root_fingerprint_hex: line.root_fingerprint_hex,
        subkey_fingerprint_hex: line.subkey_fingerprint_hex,
        rotated_at_unix,
        valid_from_unix,
        valid_until_unix,
    })
}

/// FRP-7.5: read the currently-active sub-key for an operator,
/// or `None` if none has been rotated yet.
pub fn active_subkey(ctx: &WizardCtx, operator_id: i64) -> Result<Option<SubkeyRow>> {
    Ok(ctx.db.active_subkey(operator_id)?)
}

/// FRP-7.5: list the sub-key rotation history for an operator,
/// most recent first.
pub fn list_subkey_history(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<SubkeyRow>> {
    Ok(ctx.db.list_subkey_history(operator_id)?)
}

// ---------------------------------------------------------------
// FRP-8: CDN screen 2.5 — Cloudflare front provisioning
// ---------------------------------------------------------------

/// `ProvisionCdnFrontInput` is the payload the wizard's CDN
/// screen 2.5 hands to `provision_cdn_front`. Mirrors the public
/// fields of `publisher/deploy/cloudflare.CloudflareOpts` plus
/// the operator id the row binds to.
///
/// Position B: the Cloudflare API token comes from device custody
/// (alias `daal.cloudflare.<operator_id>.token`); it is NOT in this
/// struct.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ProvisionCdnFrontInput {
    pub operator_id: i64,
    pub hostname: String,
    pub origin_ip: String,
    #[serde(default)]
    pub origin_ipv6: String,
    pub origin_path: String,
    /// Optional. Must be empty or equal `origin_path` (no Worker).
    #[serde(default)]
    pub public_path: String,
}

/// `provision_cdn_front` is the wizard CDN screen 2.5 entry
/// point. It validates the input, reads the operator's Cloudflare
/// token from device custody, hands everything to the Go-side
/// `publisher/deploy/cloudflare` provider, and on success records
/// the resulting front in V005's `cdn_fronts`.
///
/// Returns the freshly-inserted CDN front row id.
pub fn provision_cdn_front(ctx: &WizardCtx, input: &ProvisionCdnFrontInput) -> Result<i64> {
    if input.hostname.is_empty() || input.origin_ip.is_empty() || input.origin_path.is_empty() {
        return Err(WizardError::Cdn(
            "hostname, origin_ip, origin_path required".into(),
        ));
    }

    let op = ctx.db.get(input.operator_id)?;
    // Read the Cloudflare token (alias =
    // daal.cloudflare.<operator_id>.token) and the cloud-provider
    // token. The Go CLI uses the latter to lock the origin firewall
    // to Cloudflare edge ranges before returning a validator-ready
    // `firewall_id`.
    let token_alias = cloudflare_alias(input.operator_id);
    let token = custody_get_string(ctx, &token_alias)?;
    let token_str = token.as_str();
    let cloud_token = custody_get_string(ctx, &op.cloud_token_keystore_alias)?;
    let cloud_token_str = cloud_token.as_str();
    let out_dir = ctx
        .staging_dir
        .join("cdn")
        .join(input.operator_id.to_string());
    std::fs::create_dir_all(&out_dir)
        .map_err(|e| WizardError::Cdn(format!("create CDN staging dir: {e}")))?;
    let front = ctx
        .cli
        .run_cdn_provision(CdnProvisionArgs {
            hostname: &input.hostname,
            zone: "",
            origin_ip: &input.origin_ip,
            origin_ipv6: &input.origin_ipv6,
            origin_path: &input.origin_path,
            public_path: &input.public_path,
            origin_port: 0,
            // This FRP-8 path has no source for the relay firewall's
            // id (the record does not carry it), so the helper refuses
            // it ("--firewall-id required") rather than create a
            // firewall attached to nothing. B-7 (`addon_cdn`) replaces
            // this path and supplies it.
            firewall_id: "",
            out_dir: &out_dir,
            cf_token: token_str,
            cloud_token: cloud_token_str,
        })
        .map_err(|e| WizardError::Cdn(e.to_string()))?;
    let now = (ctx.clock)();
    let row = CdnFrontRow {
        id: 0,
        operator_id: input.operator_id,
        hostname: front.hostname,
        zone_id: front.zone_id,
        public_path: front.public_path,
        origin_path: front.origin_path,
        worker_route_id: front.worker_route_id,
        origin_ca_fingerprint: front.origin_ca_fingerprint,
        origin_ca_cert_path: front.origin_ca_cert_path,
        origin_ca_priv_path: front.origin_ca_priv_path,
        aop_client_cert_path: front.aop_client_cert_path,
        aop_enabled: front.aop_enabled,
        firewall_id: front.firewall_id,
        dns_only_present: false,
        edge_ranges_fetched_unix: now,
        last_verified_unix: now,
        created_unix: now,
    };
    Ok(ctx.db.upsert_cdn_front(&row)?)
}

/// `record_cdn_front_attestation` is the offline path for tests
/// + diagnostic tooling: insert a CDN front row from a known-good
/// attestation without going through the live provider. Used by
/// the FRP-4b CLI integration tests.
///
/// Production wizard does NOT call this; it always goes through
/// `provision_cdn_front` so the §11.7 hardening is exercised
/// end-to-end.
pub fn record_cdn_front_attestation(ctx: &WizardCtx, row: &CdnFrontRow) -> Result<i64> {
    let id = ctx.db.upsert_cdn_front(row)?;
    Ok(id)
}

/// `list_cdn_fronts` returns all CDN front rows for an operator,
/// most recent first.
pub fn list_cdn_fronts(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<CdnFrontRow>> {
    Ok(ctx.db.list_cdn_fronts(operator_id)?)
}

/// `verify_cdn_posture` is the wizard's "Verify CDN posture"
/// button. The FRP-8 CLI bridge owns the live Cloudflare API; at
/// this layer we record the operator-visible timestamp after the
/// live check path succeeds.
///
/// It opens no secret and never did — the PIN it used to demand was
/// pure theatre, validated and then discarded.
pub fn verify_cdn_posture(ctx: &WizardCtx, front_id: i64) -> Result<()> {
    let now = (ctx.clock)();
    ctx.db.touch_cdn_front_verification(front_id, now, now)?;
    Ok(())
}

/// `RotateCdnPathInput` is the payload for `rotate_cdn_path`. The
/// caller may leave `new_public_path` empty to let the
/// `daal-deploy cdn-rotate-path` invocation pick a fresh
/// `/r/<hex>` path.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RotateCdnPathInput {
    pub front_id: i64,
    pub account_id: String,
    #[serde(default)]
    pub new_public_path: String,
}

/// `rotate_cdn_path` is the supplement §14.4 public-path
/// rotation. The visible random path changes; hostname unchanged;
/// origin path unchanged. **The wizard MUST re-sign the RelayPack
/// after this call returns** because a `public_risk_tag` value
/// (the path) changed; that step is owned by the rotation
/// executor (`rotate_execute`'s mode-aware branch lands at FRP-9
/// commit 4/8). This layer only drives the CDN-side rebind and
/// updates the V005 row.
pub fn rotate_cdn_path(ctx: &WizardCtx, input: &RotateCdnPathInput) -> Result<CdnRotateResult> {
    let row = ctx.db.get_cdn_front(input.front_id)?;
    let token = custody_get_string(ctx, &cloudflare_alias(row.operator_id))?;
    let token_str = token.as_str();
    let res = ctx
        .cli
        .run_cdn_rotate_path(CdnRotatePathArgs {
            front_id: row.id,
            hostname: &row.hostname,
            zone_id: &row.zone_id,
            account_id: &input.account_id,
            old_route_id: &row.worker_route_id,
            origin_path: &row.origin_path,
            new_public_path: &input.new_public_path,
            cf_token: token_str,
        })
        .map_err(|e| WizardError::Cdn(e.to_string()))?;
    ctx.db.update_cdn_front_rotation(
        row.id,
        &res.hostname,
        &res.zone_id,
        &res.public_path,
        &res.worker_route_id,
    )?;
    Ok(res)
}

/// `RotateCdnHostnameInput` is the payload for
/// `rotate_cdn_hostname`. The new hostname's apex must be a zone
/// the FRP's Cloudflare token controls; the deploy CLI surfaces
/// `ErrCFNotImplemented` if the token doesn't authorize that zone.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RotateCdnHostnameInput {
    pub front_id: i64,
    pub new_hostname: String,
    pub origin_ipv4: String,
    #[serde(default)]
    pub origin_ipv6: String,
}

/// `rotate_cdn_hostname` is the supplement §14.4 hostname
/// rotation. The hostname changes; public path + origin IP are
/// unchanged from the operator's vantage. As with public-path
/// rotation, the wizard MUST re-sign the RelayPack afterwards
/// because `host:`, `sni:`, and `public_domain:` tags all change.
pub fn rotate_cdn_hostname(
    ctx: &WizardCtx,
    input: &RotateCdnHostnameInput,
) -> Result<CdnRotateResult> {
    if input.new_hostname.is_empty() || input.origin_ipv4.is_empty() {
        return Err(WizardError::Cdn(
            "new_hostname and origin_ipv4 required".into(),
        ));
    }
    let row = ctx.db.get_cdn_front(input.front_id)?;
    let token = custody_get_string(ctx, &cloudflare_alias(row.operator_id))?;
    let token_str = token.as_str();
    let res = ctx
        .cli
        .run_cdn_rotate_hostname(CdnRotateHostnameArgs {
            front_id: row.id,
            old_hostname: &row.hostname,
            old_zone_id: &row.zone_id,
            public_path: &row.public_path,
            origin_path: &row.origin_path,
            new_hostname: &input.new_hostname,
            origin_ipv4: &input.origin_ipv4,
            origin_ipv6: &input.origin_ipv6,
            cf_token: token_str,
        })
        .map_err(|e| WizardError::Cdn(e.to_string()))?;
    ctx.db.update_cdn_front_rotation(
        row.id,
        &res.hostname,
        &res.zone_id,
        &row.public_path,
        &res.worker_route_id,
    )?;
    Ok(res)
}

/// `RotateCdnOriginInput` is the payload for `rotate_cdn_origin`.
/// **Origin-only path**: the wizard does NOT re-sign the
/// RelayPack and does NOT re-publish the freshness JSON document
/// — the candidate is byte-identical because no `public_risk_tag`
/// changed. From the censor's vantage the public surface is
/// untouched.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RotateCdnOriginInput {
    pub front_id: i64,
    pub new_origin_ipv4: String,
    #[serde(default)]
    pub new_origin_ipv6: String,
}

/// `rotate_cdn_origin` is the supplement §14.4 origin-only
/// rotation. The Cloudflare A / AAAA records are re-pointed at
/// the new origin IP; hostname, public path, and worker route
/// binding are unchanged. The wizard MUST NOT re-sign the
/// RelayPack — the family sees nothing.
pub fn rotate_cdn_origin(ctx: &WizardCtx, input: &RotateCdnOriginInput) -> Result<CdnRotateResult> {
    if input.new_origin_ipv4.is_empty() {
        return Err(WizardError::Cdn("new_origin_ipv4 required".into()));
    }
    let row = ctx.db.get_cdn_front(input.front_id)?;
    let token = custody_get_string(ctx, &cloudflare_alias(row.operator_id))?;
    let token_str = token.as_str();
    let res = ctx
        .cli
        .run_cdn_rotate_origin(CdnRotateOriginArgs {
            front_id: row.id,
            hostname: &row.hostname,
            zone_id: &row.zone_id,
            new_origin_ipv4: &input.new_origin_ipv4,
            new_origin_ipv6: &input.new_origin_ipv6,
            cf_token: token_str,
        })
        .map_err(|e| WizardError::Cdn(e.to_string()))?;
    // Origin-only does NOT mutate hostname / zone_id / public_path
    // / worker_route_id, and it MUST NOT update posture timestamps:
    // re-pointing DNS is not the same as verifying §11.7 hardening
    // or refreshing the provider firewall. rotate_execute records
    // the audit-only signed_sbps history row.
    Ok(res)
}

/// Minimal RFC3339 → unix seconds helper. The wizard already
/// pulls `chrono` indirectly via tauri but we keep this local to
/// avoid a runtime dep on chrono just for this one call.
pub(crate) fn parse_rfc3339_unix(s: &str) -> std::result::Result<i64, String> {
    // Format expected: YYYY-MM-DDThh:mm:ssZ (UTC, no fractional).
    // We split into year-month-day and hour-min-sec.
    let s = s.trim_end_matches('Z');
    let (date, time) = s
        .split_once('T')
        .ok_or_else(|| format!("missing T in {s:?}"))?;
    let mut date_parts = date.split('-');
    let y: i64 = date_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("year")?;
    let mo: i64 = date_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("month")?;
    let d: i64 = date_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("day")?;
    let mut time_parts = time.split(':');
    let hh: i64 = time_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("hour")?;
    let mm: i64 = time_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("min")?;
    let ss: i64 = time_parts
        .next()
        .and_then(|p| p.parse().ok())
        .ok_or("sec")?;

    // Days since unix epoch using a Howard Hinnant date algorithm.
    // (Civil-from-days inverse — handles all dates 1970..9999.)
    let yy = if mo <= 2 { y - 1 } else { y };
    let era = yy.div_euclid(400);
    let yoe = yy - era * 400;
    let doy = (153 * (if mo > 2 { mo - 3 } else { mo + 9 }) + 2) / 5 + d - 1;
    let doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    let days = era * 146097 + doe - 719468;

    Ok(days * 86400 + hh * 3600 + mm * 60 + ss)
}

/// Step 3c: write the pre-provision JSON staging file FRP-4b reads.
/// Returns the file path written.
pub fn finalize_pre_provision(ctx: &WizardCtx, operator_id: i64) -> Result<PathBuf> {
    let row = ctx.db.get(operator_id)?;
    let rec: PreProvisionRecord =
        serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;
    let path = staging::write_record(&ctx.staging_dir, operator_id, &rec)?;
    Ok(path)
}

/// Whether a provider adapter can MINT a floating IP, as opposed to
/// only attaching one the operator already reserved by hand.
///
/// Pinned to which adapters implement `CreateFloatingIP`
/// (publisher/deploy/providers/*): Hetzner and Vultr do; Stark does
/// not, and Stark's `AssignFloatingIP` does not move the record's
/// dialled address either, so L3 there fails at the CLI's
/// post-condition rather than re-signing a pack aimed at the burned
/// address.
///
/// VULTR WAS IN THE "CANNOT" LIST FOR ONE WAVE TOO LONG. Wave 6 gave
/// the Vultr adapter a real `CreateFloatingIP` (reserved_ip.go, Vultr
/// Reserved IPs) and an `AssignFloatingIP` that calls
/// `provider.AdoptPublicIP`, and `rotation.ActionForProvider` was
/// updated to `case "hetzner", "vultr"` in the same wave. This mirror
/// was not, so every Vultr relay was shown a DISABLED address swap
/// under the sentence "your hosting company cannot reserve a movable
/// address" — false, and it pushed the operator off a ~10s in-place
/// rung onto a rebuild that kills every distributed pack. The three
/// tables must agree; `tools/check-rotation-ladder.mjs` now compares
/// this list against the Go one so they cannot drift again.
///
/// The UI reads this to decide whether "leave the field empty" is an
/// offer it can make. It must not infer that from whether an address is
/// currently attached — that inference is what disabled the whole rung
/// on every relay in the field, since none of them could have had one
/// before this wave.
fn provider_can_reserve_address(provider: &str) -> bool {
    matches!(
        provider.trim().to_ascii_lowercase().as_str(),
        "hetzner" | "vultr"
    )
}

/// The families a relay serves, from the stored record.
///
/// Deliberately the same rule as [`rotation_families`], which is what
/// an L4/L5/L6 rebuild is fed: `enabled_families` when it is there,
/// otherwise the candidate list. The two must not diverge — the UI's
/// whole reason for reading this is to predict what the rebuild will
/// produce, and a summary computed by a different rule would predict
/// the wrong thing on the one screen that deletes a server.
///
/// `PreProvisionRecord.candidates` is `Vec<Value>` because the summary
/// has no reason to model the whole CandidateMeta; only the family
/// name is read, and a row without one is skipped rather than
/// producing an empty-string family that no profile can match.
pub(crate) fn record_served_families(rec: &PreProvisionRecord) -> Vec<String> {
    if !rec.enabled_families.is_empty() {
        return rec.enabled_families.clone();
    }
    let mut out: Vec<String> = Vec::new();
    for c in &rec.candidates {
        let Some(f) = c.get("family").and_then(|v| v.as_str()) else {
            continue;
        };
        if f.is_empty() || out.iter().any(|v| v == f) {
            continue;
        }
        out.push(f.to_string());
    }
    out
}

/// List all operators (any status), fully populated for the relay
/// list. Touches no secrets, so it is always safe to call on boot.
pub fn list_operators(ctx: &WizardCtx) -> Result<Vec<OperatorSummary>> {
    // Roll a committed-but-unfinished restore forward first. A failure
    // is not fatal here: the list still renders, and every operation
    // that needs a key refuses with E_RESTORE_UNFINISHED.
    let _ = crate::publisher_backup::finish_pending_restore(ctx);
    let rows = ctx.db.list()?;
    let mut out = Vec::with_capacity(rows.len());
    for row in rows {
        // The record JSON is the authority for provisioned facts
        // (public IP, server id): `daal-deploy provision` writes the
        // whole OperatorRecord back and we store it verbatim.
        let rec: PreProvisionRecord =
            serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;
        let can_reserve_address = provider_can_reserve_address(&rec.provider);
        let served_families = record_served_families(&rec);
        let setup_interrupted = row.status == "pre-provision"
            && crate::provision_journal::journal_path(&ctx.journal_dir, row.id).exists();
        let has_site_name =
            crate::hello_name::record_site_name(&row.operator_record_json).is_some();
        let hello_name_on = ctx.db.hello_name(row.id)?;
        out.push(OperatorSummary {
            has_site_name,
            hello_name_on,
            has_cloud_token: !row.cloud_token_keystore_alias.is_empty(),
            setup_interrupted,
            people_needing_renewal: ctx.db.count_people_needing_renewal(row.id)?,
            people_needing_answer: crate::restore_settle::count_needing_answer(ctx, row.id)?,
            unreleased_addresses: ctx.db.unreleased_addresses(row.id)?,
            kept_addresses: kept_address_summaries(ctx, row.id)?,
            id: row.id,
            status: row.status,
            provider: rec.provider,
            region: rec.region,
            server_type: rec.server_type,
            publisher_pub_hex: row.publisher_pub_hex,
            created_at_unix: row.created_at_unix,
            nickname: row.nickname,
            public_ip: rec.public_ip,
            public_ipv6: rec.public_ipv6,
            server_id: rec.server_id,
            helper_ip: row.helper_ip,
            last_provisioned_at_unix: row.last_provisioned_at_unix.unwrap_or(0),
            decommissioned_at_unix: row.decommissioned_at_unix.unwrap_or(0),
            has_signed_sbp: row.signed_sbp_sha256.is_some(),
            signed_sbp_at_unix: row.signed_sbp_at_unix.unwrap_or(0),
            live_recipient_count: ctx.db.count_live_recipients(row.id)?,
            total_recipient_count: ctx.db.count_total_recipients(row.id)?,
            floating_ip_id: rec.floating_ip_id,
            server_ipv4: serde_json::from_str::<serde_json::Value>(&row.operator_record_json)
                .ok()
                .and_then(|v| v.get("server_ipv4").and_then(|x| x.as_str()).map(str::to_string))
                .unwrap_or_default(),
            can_reserve_address,
            toolbox_profile: rec.toolbox_profile,
            served_families,
        });
    }
    Ok(out)
}

/// Does this relay hold anything besides its server: a reserved address
/// in its record, an add-on (standby, CDN front, anything), or an
/// address it left or kept (the lists `list_operators` fills
/// `unreleased_addresses` and `kept_addresses` from)?
///
/// "Start fresh" on a relay's server forgets the relay on this phone and
/// leaves its server to the new one. Anything else the relay holds would
/// then bill with nothing on this phone naming it, so a relay with extras
/// is never taken over (`fresh_blocked = "extras"`, `E_HAS_EXTRAS`).
/// Reads the raw lists, not the screen's filtered view: an entry the card
/// hides still blocks.
pub(crate) fn relay_has_extras(ctx: &WizardCtx, operator_id: i64) -> Result<bool> {
    let row = ctx.db.get(operator_id)?;
    let fip = serde_json::from_str::<serde_json::Value>(&row.operator_record_json)
        .ok()
        .and_then(|v| v.get("floating_ip_id").and_then(|x| x.as_str()).map(str::to_string))
        .unwrap_or_default();
    if !fip.trim().is_empty() {
        return Ok(true);
    }
    if !crate::addons::list(ctx, operator_id)?.is_empty() {
        return Ok(true);
    }
    Ok(!ctx.db.unreleased_addresses(operator_id)?.is_empty()
        || !ctx.db.kept_addresses(operator_id)?.is_empty())
}

/// V012: set (or clear, with "") the human nickname for a relay.
pub fn set_operator_nickname(ctx: &WizardCtx, operator_id: i64, nickname: &str) -> Result<()> {
    ctx.db.set_nickname(operator_id, nickname.trim())?;
    Ok(())
}

/// Cancel-and-cleanup: delete the DB row, then erase every secret
/// bound to this operator and its staged files. Idempotent.
///
/// Both stores are swept. Custody holds the live secrets; the legacy
/// keystore may still hold PIN-sealed copies on an install that never
/// ran the migration, and leaving those behind would keep a signing
/// key on disk for a relay the user just deleted.
///
/// # Why the row goes first
///
/// The DB delete is the only fallible step here — everything after it
/// is `let _ =` best-effort — and it can genuinely fail (a locked or
/// full sqlite file, a FK constraint). The old order erased the
/// custody aliases first, so a failed delete left a live operator row
/// whose Ed25519 signing key had already been destroyed: unusable,
/// unrecoverable, and every retry failed the same way. Deleting the
/// row first means a failure returns `Err` with the keys still there
/// and the retry able to succeed. The reverse risk — row gone,
/// secrets briefly stranded — is recoverable: `panic_wipe` and the
/// next `cancel_and_cleanup` of the same id both re-sweep the same
/// conventional aliases, which are pure functions of the operator id.
pub fn cancel_and_cleanup(ctx: &WizardCtx, operator_id: i64) -> Result<()> {
    let row = match ctx.db.get(operator_id) {
        Ok(r) => r,
        Err(DbError::NotFound(_)) => return Ok(()),
        Err(e) => return Err(WizardError::Db(e)),
    };
    let mut aliases: Vec<String> = Vec::new();
    if !row.publisher_priv_keystore_alias.is_empty() {
        aliases.push(row.publisher_priv_keystore_alias.clone());
    }
    if !row.cloud_token_keystore_alias.is_empty() {
        aliases.push(row.cloud_token_keystore_alias.clone());
    }
    // Conventional aliases with no column of their own.
    aliases.push(pub_alias(operator_id));
    aliases.push(cloud_alias(operator_id));
    aliases.push(cloudflare_alias(operator_id));
    // The network test's report key, live and retired. It goes with the
    // relay: reports are opened only with the keys of relays still in
    // the list, and an id used again must not inherit a live key (its
    // pack would silently be signed as a Test relay).
    aliases.extend(crate::report_key::optional_aliases(operator_id));
    // The relay's update state (generation, holders): its secrets mean
    // nothing once the relay is gone, and an id used again must start
    // fresh.
    aliases.push(crate::addon_standby::update_state_alias(operator_id));
    // The relay's earlier pack ids: an id used again must not make its
    // documents supersede another relay's packs.
    aliases.push(crate::freshness::pack_ids_before_alias(operator_id));
    // V019: each add-on's own secret. Read now: the add-on rows go with
    // the relay row (ON DELETE CASCADE).
    aliases.extend(crate::addons::secret_aliases(ctx, operator_id));
    aliases.sort();
    aliases.dedup();

    // Fallible step first; see the doc comment above.
    match ctx.db.delete(operator_id) {
        Ok(()) | Err(DbError::NotFound(_)) => {}
        Err(e) => return Err(WizardError::Db(e)),
    }

    for alias in &aliases {
        // Both forget()s are idempotent on a missing alias, and a
        // failure to erase one store must not stop us erasing the
        // other — teardown is best-effort by design.
        let _ = ctx.custody.forget(alias);
        let _ = ctx.keystore.forget(alias);
    }
    let staging_path = ctx
        .staging_dir
        .join(format!("{operator_id}.pre-provision.json"));
    if staging_path.exists() {
        let _ = std::fs::remove_file(&staging_path);
    }
    // The rotated sub-key lives here, unwrapped: `subkey_rotate`
    // writes `subkey.priv` as a plaintext 0o600 file under
    // `<staging>/subkeys/<id>/` and `sign_relaypack` reads it straight
    // back, so for any operator that has rotated, this directory holds
    // the *active* signing key. Nothing else removes it per-operator
    // (`panic_wipe` only catches it because it drops the whole staging
    // dir), so without this a "removed" relay left its signing key in
    // the clear on disk forever.
    let _ = std::fs::remove_dir_all(ctx.staging_dir.join("subkeys").join(operator_id.to_string()));
    // The setup journal names cloud objects of a relay the person just
    // removed; keeping it would resurrect a "setup stopped" card for an
    // id that may be reused.
    crate::provision_journal::remove(&ctx.journal_dir, operator_id);
    Ok(())
}

// ---- Real teardown --------------------------------------------------

/// What a "Remove relay" actually accomplished, resource by resource.
///
/// Deleting a relay used to be a purely local act — the app forgot the
/// keys and dropped the row while the VPS stayed up and kept billing.
/// Now that the cloud legs are real, "it worked" is no longer one bit
/// of information: a run that killed the server but could not delete
/// the ephemeral SSH key leaves the user's *next* provision in the same
/// region permanently broken on a name collision, and they can only act
/// on that if we say so. Every leg is reported, and `warnings` carries
/// the provider's own text verbatim rather than a rewritten summary.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct DestroyReport {
    pub server_deleted: bool,
    /// With `server_deleted`: the server was already gone before this
    /// delete (the helper found nothing to delete). The screen says
    /// "already gone", not "deleted".
    #[serde(default)]
    pub server_already_gone: bool,
    pub ssh_key_deleted: bool,
    pub firewall_deleted: bool,
    pub local_removed: bool,
    #[serde(default)]
    pub warnings: Vec<String>,
    /// One entry per reserved address the teardown looked at (D4).
    #[serde(default)]
    pub addresses: Vec<crate::cli_bridge::AddressOutcome>,
    /// The server is gone but an address Daal reserved is still
    /// reserved and billing; the same call again retries.
    #[serde(default)]
    pub retry_needed: bool,
    /// PA-3: the relay's own server was gone, but the hosting account
    /// still has a Daal server with this relay's name and this other
    /// id. Nothing was deleted; the relay and its token were kept.
    #[serde(default)]
    pub other_server_id: String,
    #[serde(default)]
    pub other_server_name: String,
    /// V019: what happened to each add-on of the relay (standby address,
    /// Cloudflare, Google channel). One that could not be taken down
    /// keeps the relay row, like an address that still bills.
    #[serde(default)]
    pub addons: Vec<crate::addons::AddonOutcome>,
    /// Why the server was kept, when it was on purpose: `reused` — the
    /// hosting company says another relay now runs on it (it was taken
    /// over with "Use a server I already own"), so it is that relay's
    /// and no longer bills for this one. The relay was removed from this
    /// phone only. `""` otherwise.
    #[serde(default)]
    pub server_kept_reason: String,
}

/// PA-3: the report for "another server with this relay's name is still
/// there; Daal deleted nothing". The row and the token stay.
pub(crate) fn named_server_report(cloud: DecommissionResult) -> Option<DestroyReport> {
    let named = cloud.named_server.clone()?;
    let mut warnings = cloud.warnings;
    warnings.extend(cloud.bridge_notes);
    Some(DestroyReport {
        server_deleted: false,
        server_already_gone: false,
        ssh_key_deleted: cloud.ssh_key_deleted,
        firewall_deleted: cloud.firewall_deleted,
        local_removed: false,
        warnings,
        addresses: cloud.addresses,
        retry_needed: false,
        other_server_id: named.id,
        other_server_name: named.name,
        addons: Vec::new(),
        server_kept_reason: String::new(),
    })
}

/// The public addresses (URLs) a pack's refresh list names; the list
/// holds `kind=url` items, as `freshness::mirror_args` writes them.
pub(crate) fn pack_mirror_urls(mirrors_json: &str) -> Vec<String> {
    crate::freshness::parse_mirrors_json(mirrors_json)
        .into_iter()
        .map(|m| match m.split_once('=') {
            Some((_, url)) => url.to_string(),
            None => m,
        })
        .filter(|u| !u.is_empty())
        .collect()
}

/// The refresh addresses that can confirm the update for one kept
/// address: the ones the files people held named when it was kept, or,
/// for an entry of an older build, the current pack's.
fn kept_files_mirrors(row_mirrors_in_pack: &str, files_mirrors: Option<&[String]>) -> Vec<String> {
    match files_mirrors {
        Some(list) => list.to_vec(),
        None => pack_mirror_urls(row_mirrors_in_pack),
    }
}

/// What the GitHub note says about the update for the current pack.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum NoteCarrier {
    /// The switch is not on.
    Off,
    /// The note for the current pack went out with the pack inside.
    Confirmed,
    /// Not confirmed now; a later note write can confirm it.
    Pending,
    /// The note names the download address and the signed pack is not
    /// seen there (lead answer Q2 of 2026-12-09). Putting the file there,
    /// then "Send the update", confirms it: the send writes the note again
    /// and looks at the address. Its word is `pack`.
    WaitsOnPack,
    /// The note names no download address or another one, and the signed
    /// pack is already seen at the current one (review WAIT-PACK-SEEN). The
    /// file step is done; "Send the update" writes the note again naming
    /// the current address, which confirms it. Its word is `refresh`, not
    /// `github`: the app-open pass does not write again a note already
    /// written this week for the current pack, so `github` could loop.
    WaitsOnSend,
    /// No note write in the app can confirm it; only new files help.
    /// See [`note_carrier_of`].
    Never,
}

/// What the last note write did for the relay's current pack.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum NoteWrote {
    /// It went through, for the current pack, with the pack inside.
    PackInside,
    /// It went through, for the current pack, with only a document that
    /// names the pack address (D-B). `seen`: that address is the current
    /// download address and the signed pack is seen there (Q2). A phone
    /// reads the note and fetches the address, as from an R2 or Pages
    /// document.
    PackNotInside { seen: bool },
    /// Nothing that confirms: it failed, may have failed, was for
    /// another pack, is too old for phones to find, or the row does not
    /// say whether the pack rode inside (a build before that fact).
    NotConfirmed,
}

/// The note carrier, shared by the move and the card.
///
/// Never, when no step in the app can confirm it:
/// - the signed pack is past its end date (KEPT-PACK-EXPIRED). This is
///   read BEFORE a confirmed write: a phone refuses a pack past its end
///   date, so a note that carried it brings nothing;
/// - people on the relay cannot open the note (`people_before`: their
///   file is from before the switch; `people_behind`: an older people
///   generation). They learn nothing from it, and only a new file each
///   brings both counts to 0 (review K-5, GB-8; lead decision D-P6 (1));
/// - the note went out without the pack inside, only naming the
///   download address, and no step in the app can put the file there
///   (`PackFacts::note_may`). When a step can, the note waits on the
///   file (`WaitsOnPack`), and with the file seen it is confirmed (Q2).
///   When the file is seen but the note names no address or another one,
///   it waits on a send that writes it again (`WaitsOnSend`);
/// - the pack is too big to sign beside, or the signed pack is not at
///   the app's path: the app-open pass writes no note with this pack
///   until the file is back (review K-3).
pub(crate) fn note_carrier_of(
    d: &crate::addon_notes::NotesDetail,
    wrote: NoteWrote,
    pack: &SignedPackNow,
    facts: &PackFacts,
) -> NoteCarrier {
    if pack.expired {
        return NoteCarrier::Never;
    }
    if d.people_before > 0 || d.people_behind > 0 {
        return NoteCarrier::Never;
    }
    match wrote {
        NoteWrote::PackInside | NoteWrote::PackNotInside { seen: true } => return NoteCarrier::Confirmed,
        // `seen: false` with the file seen: the note names no address or
        // another one (review WAIT-PACK-SEEN).
        NoteWrote::PackNotInside { seen: false } if facts.note_may && facts.file_seen => {
            return NoteCarrier::WaitsOnSend
        }
        NoteWrote::PackNotInside { seen: false } if facts.note_may => return NoteCarrier::WaitsOnPack,
        NoteWrote::PackNotInside { seen: false } => return NoteCarrier::Never,
        NoteWrote::NotConfirmed => {}
    }
    if d.sign_code == "pack_too_big" || !pack.at_hand() {
        return NoteCarrier::Never;
    }
    NoteCarrier::Pending
}

/// The relay's signed pack at the app's path, read and hashed once for
/// one verdict (review RR2-5). The Relays page judges every kept entry,
/// and a pack can be near the phone's 8 MiB cap; four reads per entry
/// was disk and CPU the page waited on.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(crate) struct SignedPackNow {
    /// The file at the app's path has the recorded hash.
    pub matches: bool,
    /// A file is there with another hash (`signed_pack_changed`): "Send
    /// the update" refuses to sign.
    pub changed: bool,
    /// It matches and its end date has passed (KEPT-PACK-EXPIRED).
    /// Phones refuse it, so nothing that carries it confirms anything. A
    /// missing or changed file has no known end date and reads as not
    /// expired.
    pub expired: bool,
    /// Its size in bytes, when it matches.
    pub size: u64,
}

impl SignedPackNow {
    /// At the app's path and not past its end date: a note write or a
    /// send can carry it.
    pub fn at_hand(&self) -> bool {
        self.matches && !self.expired
    }

    /// At hand and within the phone's size cap (review W-4): the person
    /// can put it at the download address and a phone takes it there.
    pub fn hands_over(&self) -> bool {
        self.at_hand() && self.size <= crate::freshness::PHONE_PACK_MAX_BYTES
    }
}

/// Read [`SignedPackNow`] for relay `operator_id` whose recorded hash is
/// `want` (empty: no signed pack recorded, nothing is at hand).
pub(crate) fn signed_pack_now(ctx: &WizardCtx, operator_id: i64, want: &str) -> SignedPackNow {
    if want.is_empty() {
        return SignedPackNow::default();
    }
    let path = crate::freshness::default_signed_pack_path(ctx, operator_id);
    let Ok(body) = std::fs::read(&path) else {
        return SignedPackNow::default();
    };
    let found = {
        use sha2::Digest;
        hex::encode(sha2::Sha256::digest(&body))
    };
    if !found.eq_ignore_ascii_case(want.trim()) {
        return SignedPackNow {
            changed: true,
            ..Default::default()
        };
    }
    let now = (ctx.clock)();
    SignedPackNow {
        matches: true,
        changed: false,
        expired: crate::relay_identity::signed_pack_expires_at(&path).is_some_and(|end| end <= now),
        size: body.len() as u64,
    }
}

/// [`signed_pack_now`] for the relay's recorded hash.
fn signed_pack_of(ctx: &WizardCtx, operator_id: i64) -> SignedPackNow {
    let want = ctx
        .db
        .get(operator_id)
        .ok()
        .and_then(|r| r.signed_sbp_sha256)
        .unwrap_or_default();
    signed_pack_now(ctx, operator_id, &want)
}

/// What the refresh addresses phones ask say about the update for the
/// current pack.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub(crate) struct RefreshCarrier {
    /// Phones ask at least one refresh address ([`polled_refresh_urls`]).
    pub on: bool,
    /// Every address phones ask brings the pack (the Google channel with
    /// the pack inside, or an R2 or Pages address with the pack seen at
    /// the download address) and took the document at or after the
    /// signing.
    pub confirmed: bool,
    /// Every address phones ask may bring the pack, and "Send the update"
    /// uploads to them.
    pub can_confirm: bool,
    /// `can_confirm`, an R2 or Pages address is asked, and the signed pack
    /// is not seen at the download address (D-P5): the one step left with
    /// work outside the app is to put the file there.
    pub pack_missing: bool,
}

/// THE RULE for an old address kept after a move (decisions D-A, D-B and
/// D-P4 of 2026-12-09). The move, the card, the give-back and the
/// not-recorded error all decide by it, so they cannot disagree.
///
/// The update is confirmed out only when EVERY carrier that is on is
/// confirmed: people's files differ, and a person whose file reaches
/// only the unconfirmed carrier is cut off if the address goes. With no
/// carrier on, nothing is confirmed.
///
/// The wait word names the first step the person should take (D-P5):
/// `none` when some carrier that is on can never be confirmed by a step
/// in the app (then only new files help); else `pack` when the file is
/// missing at the download address (for a refresh address or for a note
/// that names it, Q2); else `github` when the note is not confirmed and
/// the app-open pass writes it again; else `refresh` (also for a note
/// that a send must write again to name the current download address,
/// review WAIT-PACK-SEEN). Each word has one condition, its step clears
/// it, and no step sets another word's condition, so following the words
/// ends at safe.
pub(crate) fn carriers_verdict(note: NoteCarrier, refresh: RefreshCarrier) -> (bool, &'static str) {
    let note_on = note != NoteCarrier::Off;
    if !note_on && !refresh.on {
        return (false, "none");
    }
    let note_ok = !note_on || note == NoteCarrier::Confirmed;
    let refresh_ok = !refresh.on || refresh.confirmed;
    if note_ok && refresh_ok {
        return (true, "none");
    }
    let note_never = note == NoteCarrier::Never;
    let refresh_never = refresh.on && !refresh.confirmed && !refresh.can_confirm;
    let wait = if note_never || refresh_never {
        "none"
    } else if (!refresh_ok && refresh.pack_missing) || note == NoteCarrier::WaitsOnPack {
        // Before `github`: it is the only word with work outside the
        // app, and its step ends in "send the update", which also writes
        // the note and looks at the download address.
        "pack"
    } else if !note_ok && note != NoteCarrier::WaitsOnSend {
        "github"
    } else {
        "refresh"
    };
    (false, wait)
}

/// Which refresh addresses bring the pack itself to a phone (D-B,
/// D-P4, P7 c). Shared by the card and the move.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(crate) struct PackFacts {
    /// Addresses that bring the pack now.
    pub bringing: Vec<String>,
    /// Addresses a step in the app can make bring the pack.
    pub may_bring: Vec<String>,
    /// The configured R2 and Pages addresses (their documents only name
    /// the download address).
    pub pointers: Vec<String>,
    /// The signed pack was seen at the current download address (D-P2).
    pub file_seen: bool,
    /// A note that only names the download address can be made to bring
    /// the pack (Q2): the address is set and usable, its last answer did
    /// not rule it out, a send can sign again, and the app can hand the
    /// file over.
    pub note_may: bool,
}

/// [`PackFacts`] from the stored rows.
///
/// - The Google channel brings the pack when its last upload's facts
///   are fresh (their time is the row's last upload), say the pack rode
///   inside, and name the current pack. It may bring it when the signed
///   pack is at hand and the last upload did not show that the current
///   pack does not fit.
/// - An R2 or Pages address brings the pack when the pack is seen at the
///   download address (hash and address match) and the element recorded
///   that address's last upload (`event_at`) for the current pack
///   (`doc_sha`). All of them may bring it
///   when the download address is set, usable by a phone, did not
///   answer as an address no phone can use, and the app can hand the
///   file over (at hand, within the phone's size cap) or it is there
///   already.
/// - Nothing brings a pack past its end date.
///
/// `pack` is [`signed_pack_now`] for `row`'s hash, read once by the
/// caller (review RR2-5).
pub(crate) fn pack_facts(
    ctx: &WizardCtx,
    operator_id: i64,
    row: &crate::operator_db::OperatorRow,
    eps: &[crate::operator_db::FreshnessEndpointRow],
    pack: &SignedPackNow,
) -> PackFacts {
    let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
    let mut f = PackFacts {
        pointers: eps
            .iter()
            .filter(|e| crate::freshness::is_pointer_kind(&e.kind))
            .map(|e| e.public_base_url.clone())
            .collect(),
        ..Default::default()
    };
    if sha.is_empty() || pack.expired {
        return f;
    }
    let at_hand = pack.at_hand();
    let google = crate::addon_google::pack_upload_facts(ctx, operator_id);
    let seen = ctx.db.pack_seen(operator_id).ok().flatten();
    let pack_url = row.freshness_pack_url.as_str();
    // Only at an address a phone can use (review S-2): an element stored
    // by a build whose rule was looser says nothing a phone can follow.
    f.file_seen = seen.as_ref().is_some_and(|p| {
        !p.pack_seen.is_empty()
            && p.pack_seen.eq_ignore_ascii_case(&sha)
            && !p.url.is_empty()
            && p.url == pack_url
            && crate::freshness::pack_address_usable(pack_url)
    });
    // A last answer that says no step in the app can make the file seen
    // here: the host redirects (phones follow none), or the helper
    // refused the address. `wrong_answer` (401, 403, 451, a 304) is not
    // one of them (review H-1): a host can turn public access on, and the
    // next send or app-open look clears it. A helper that cannot look at
    // all (an older helper, review REV-4) rules the address out only
    // while the file is not seen (review RR2-2): a seen file needs no
    // look, and a send records the documents that make it count.
    let unusable = seen.as_ref().is_some_and(|p| {
        p.url == pack_url
            && (matches!(p.word.as_str(), "redirect" | "bad_address")
                || (p.word == "helper_too_old" && !f.file_seen))
    });
    // The app can hand the file over only when a phone takes its size
    // (review W-4): a pack over the phone's cap answers `too_big` again.
    let hands_over = pack.hands_over();
    // "Send the update" refuses to sign when the file at the app's path
    // is no longer the signed pack (`signed_pack_changed`), so no send
    // can upload: a word that asks for one would loop.
    let send_refused = pack.changed;
    let address_may =
        !pack_url.is_empty() && crate::freshness::pack_address_usable(pack_url) && !unusable && !send_refused;
    let pointer_may = address_may && (hands_over || f.file_seen);
    // A note is signed again only with the pack at hand, so a seen file
    // alone is not enough for it.
    f.note_may = address_may && hands_over;
    for e in eps {
        if e.kind == crate::freshness::KIND_APPSSCRIPT {
            let (at, handed, inside) = google.clone().unwrap_or_default();
            let fresh = at > 0 && at == e.last_publish_at_unix;
            let handed_current = !handed.is_empty() && handed.eq_ignore_ascii_case(&sha);
            let brings = fresh && inside && handed_current;
            // Fresh, handed the current pack, not inside: it does not fit.
            let does_not_fit = fresh && handed_current && !inside;
            if brings {
                f.bringing.push(e.public_base_url.clone());
            }
            // Only with the pack at hand (review W-1): a send with no pack
            // uploads nothing to the channel alone, and beside R2 or Pages
            // it uploads an empty container. Either way it cannot confirm,
            // even when an earlier upload carried the pack.
            if at_hand && !does_not_fit {
                f.may_bring.push(e.public_base_url.clone());
            }
        } else if crate::freshness::is_pointer_kind(&e.kind) {
            // The element recorded this row's last upload, and those
            // documents name the current pack (review REV-1). Upload time
            // at or after the signing does not prove it: a clock that
            // moved back, or a pack row put back, signs at or before it.
            let doc_current = seen.as_ref().is_some_and(|p| {
                p.event_at > 0 && p.event_at == e.last_publish_at_unix && p.doc_sha.eq_ignore_ascii_case(&sha)
            });
            if f.file_seen && doc_current {
                f.bringing.push(e.public_base_url.clone());
            }
            if pointer_may {
                f.may_bring.push(e.public_base_url.clone());
            }
        }
    }
    f
}

/// The refresh addresses phones of this relay may ask (reviews GB-2,
/// RR-1; lead decision D-P6 (3)): the ones the files name, and, once
/// phones can read a document (the files name a refresh address or the
/// note is on):
/// - every configured one when the kinds meet the floor, because then
///   every document signed since names them all (`freshness`, the
///   mirror set) and a phone that reads one adopts that set;
/// - every configured or removed one whose last upload is recent enough
///   that its document may still verify on a phone. A phone keeps an
///   address it adopted, and the document stays up when the floor is
///   lost or the address is removed. So taking an address away does not
///   make an old address safe until that document has expired.
fn polled_refresh_urls(
    named: &[String],
    note_on: bool,
    eps: &[crate::operator_db::FreshnessEndpointRow],
    removed: &[crate::operator_db::RemovedRefresh],
    now: i64,
) -> Vec<String> {
    let mut out = named.to_vec();
    if !note_on && named.is_empty() {
        return out;
    }
    let mut kinds: Vec<&str> = eps.iter().map(|e| e.kind.as_str()).collect();
    kinds.sort_unstable();
    kinds.dedup();
    let floor = crate::freshness::meets_mirror_floor(&kinds);
    // An `at` in the future (a clock that moved back) reads as recent.
    let recent = |at: i64| at > 0 && now.saturating_sub(at) <= crate::freshness::MIRROR_DOCUMENT_MAX_LIFE_SECS;
    let mut add = |u: &str| {
        if !u.is_empty() && !out.iter().any(|o| o == u) {
            out.push(u.to_string());
        }
    };
    for e in eps {
        if floor || recent(e.last_publish_at_unix) {
            add(&e.public_base_url);
        }
    }
    for r in removed {
        if recent(r.at) {
            add(&r.removed_refresh);
        }
    }
    out
}

/// The marker pushed when it is not known which addresses phones ask. It
/// is in no list of addresses that bring the pack, so it never confirms.
const ASKED_NOT_KNOWN: &str = "refresh addresses not readable";

/// [`polled_refresh_urls`] from the stored rows.
fn polled_now(
    ctx: &WizardCtx,
    operator_id: i64,
    named: &[String],
    note_on: bool,
    eps: &[crate::operator_db::FreshnessEndpointRow],
) -> Vec<String> {
    // The strict read (review R2R-4): a column that is not a JSON array
    // hides what was removed, so it takes the marker branch.
    match ctx.db.removed_refresh_addresses_strict(operator_id) {
        Ok(removed) => polled_refresh_urls(named, note_on, eps, &removed, (ctx.clock)()),
        Err(_) => {
            // Not known what was removed: read it as one removed address
            // phones may ask, which never confirms (the safe side). No
            // `?`: in a move an error here would undo it.
            let mut out = polled_refresh_urls(named, note_on, eps, &[], (ctx.clock)());
            if note_on || !named.is_empty() {
                out.push(String::from(ASKED_NOT_KNOWN));
            }
            out
        }
    }
}

/// The configured endpoints, and whether they could be read. A failed
/// read pushes the never-confirms marker into the asked set when phones
/// can read a document at all (review R2R-4 (4)).
fn endpoints_now(ctx: &WizardCtx, operator_id: i64) -> (Vec<crate::operator_db::FreshnessEndpointRow>, bool) {
    match ctx.db.list_freshness_endpoints(operator_id) {
        Ok(v) => (v, true),
        Err(_) => (Vec::new(), false),
    }
}

/// Whether "Send the update" uploads, as `freshness::publish` decides: the
/// kinds meet the floor and the pack has an address, or the Google
/// channel is the only refresh address (its container carries the
/// pack). Otherwise the card must not send the person there.
fn publish_uploads(eps: &[crate::operator_db::FreshnessEndpointRow], pack_url: &str) -> bool {
    let mut kinds: Vec<&str> = eps.iter().map(|e| e.kind.as_str()).collect();
    kinds.sort_unstable();
    kinds.dedup();
    (crate::freshness::meets_mirror_floor(&kinds) && !pack_url.is_empty()) || kinds == [crate::freshness::KIND_APPSSCRIPT]
}

/// The refresh carrier, shared by the move and the card.
///
/// D-B2: a phone asks the addresses in order (ordinary ones first, the
/// Google channel last), takes the FIRST document that verifies and
/// stops there (core/refresh/relaypack_refresh.go 1081-1129). A document
/// that names a pack address is always usable; a failed fetch of that
/// address ends the refresh (927-939), and an older document that still
/// verifies ends it as unchanged (919-925). So ONE asked address that
/// does not bring the pack (an R2 or Pages pointer whose file is not
/// seen, or a removed address whose last document stays up) can stop a
/// phone before any address that holds the pack. And every asked
/// address must have taken the update: one that did not still serves the
/// old document.
fn refresh_carrier(polled: &[String], facts: &PackFacts, uploads: bool, took: impl Fn(&str) -> bool) -> RefreshCarrier {
    let on = !polled.is_empty();
    let all_bring = polled.iter().all(|u| facts.bringing.contains(u));
    let all_may = polled.iter().all(|u| facts.may_bring.contains(u));
    let can_confirm = on && all_may && uploads;
    RefreshCarrier {
        on,
        confirmed: on && all_bring && polled.iter().all(|u| took(u)),
        can_confirm,
        pack_missing: can_confirm && !facts.file_seen && polled.iter().any(|u| facts.pointers.contains(u)),
    }
}

/// The two carriers as the stored rows say now, for one kept address
/// whose files named `files_mirrors` (see [`kept_files_mirrors`]), kept
/// while the GitHub switch was on when `note_was_on`. The third value:
/// the verdict may rest on the file seen at the download address, so
/// the give-back looks again (L3): an R2 or Pages address is among the
/// asked ones, or the note counts by the file seen there (Q2).
fn carriers_now(
    ctx: &WizardCtx,
    operator_id: i64,
    files_mirrors: Option<&[String]>,
    note_was_on: bool,
) -> (NoteCarrier, RefreshCarrier, bool) {
    match RelayNow::read(ctx, operator_id) {
        Some(now) => carriers_of(ctx, operator_id, &now, files_mirrors, note_was_on),
        None => (NoteCarrier::Off, RefreshCarrier::default(), false),
    }
}

/// The relay's row and its signed pack, read once for every verdict of
/// one card (review RR2-5-PER-ENTRY): the pack is hashed once per card,
/// not once per kept address.
pub(crate) struct RelayNow {
    row: crate::operator_db::OperatorRow,
    pack: SignedPackNow,
}

impl RelayNow {
    fn read(ctx: &WizardCtx, operator_id: i64) -> Option<Self> {
        let row = ctx.db.get(operator_id).ok()?;
        let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
        let pack = signed_pack_now(ctx, operator_id, &sha);
        Some(RelayNow { row, pack })
    }
}

/// [`carriers_now`] from a [`RelayNow`] already read.
fn carriers_of(
    ctx: &WizardCtx,
    operator_id: i64,
    now_read: &RelayNow,
    files_mirrors: Option<&[String]>,
    note_was_on: bool,
) -> (NoteCarrier, RefreshCarrier, bool) {
    let row = &now_read.row;
    let pack = now_read.pack;
    let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
    let (eps, eps_read) = endpoints_now(ctx, operator_id);
    let facts = pack_facts(ctx, operator_id, row, &eps, &pack);
    let mut note_by_seen = false;
    let note = match crate::addon_notes::ready_gittag_detail(ctx, operator_id) {
        // KEPT-SWITCH-REMOVED: files made while the switch was on name
        // the note, and nothing writes it now.
        None if note_was_on => NoteCarrier::Never,
        None => NoteCarrier::Off,
        Some(d) => {
            // Phones find a note only in its own week or the next (review
            // GB-6; lead decision D-P6 (2)); an older one is found by
            // nobody. The next app-open pass writes it again.
            let findable = d.epoch.saturating_add(1) >= crate::addon_notes::epoch_at((ctx.clock)());
            let for_current = !sha.is_empty()
                && findable
                && d.last_error.is_empty()
                && d.carried_document
                && !d.carried_pack_sha.is_empty()
                && d.carried_pack_sha.eq_ignore_ascii_case(&sha);
            // `carried_pack_inside` absent (a row of an older build) is
            // not confirmed: the next write records it, and the app-open
            // pass makes that write (`addon_notes::due`).
            // A note that only names the download address brings the
            // pack when it names the CURRENT download address and the
            // pack is seen there (Q2). `carried_pack_url` absent (a row
            // of an older build) names no address: not seen.
            let names_seen = facts.file_seen
                && !d.carried_pack_url.is_empty()
                && d.carried_pack_url == row.freshness_pack_url;
            let wrote = match (for_current, d.carried_pack_inside) {
                (true, Some(true)) => NoteWrote::PackInside,
                (true, Some(false)) => NoteWrote::PackNotInside { seen: names_seen },
                _ => NoteWrote::NotConfirmed,
            };
            let c = note_carrier_of(&d, wrote, &pack, &facts);
            note_by_seen = c == NoteCarrier::Confirmed && wrote == NoteWrote::PackNotInside { seen: true };
            c
        }
    };
    let named = kept_files_mirrors(&row.freshness_mirrors_in_pack, files_mirrors);
    let note_on = note != NoteCarrier::Off;
    let mut polled = polled_now(ctx, operator_id, &named, note_on, &eps);
    if !eps_read && (note_on || !named.is_empty()) {
        polled.push(String::from(ASKED_NOT_KNOWN));
    }
    let signed_at = row.signed_sbp_at_unix.unwrap_or(i64::MAX);
    let now = (ctx.clock)();
    let refresh = refresh_carrier(&polled, &facts, publish_uploads(&eps, &row.freshness_pack_url), |u| {
        // The update is out at `u` only while the document of its last
        // good upload lives (S-1). The app-open pass sends again before
        // that while an address is kept (PACK-Q4-RESEND), and re-signs a
        // day-old note (LAD-5); a failure of either leaves a good upload
        // that still lives as it was (freshness::keeps_good_upload), so
        // the row read here is the last good one until a send by hand.
        !sha.is_empty()
            && eps.iter().any(|e| {
                e.public_base_url == u
                    && e.last_publish_ok
                    && e.last_publish_at_unix >= signed_at
                    && (0..crate::freshness::MIRROR_DOCUMENT_TTL_SECS).contains(&now.saturating_sub(e.last_publish_at_unix))
            })
    });
    let pointer_asked = polled.iter().any(|u| facts.pointers.contains(u));
    (note, refresh, pointer_asked || note_by_seen)
}

/// Whether the update that names the relay's CURRENT pack is confirmed
/// out, so an old address kept after a move can be given back
/// (design-2G A2, by [`carriers_verdict`]), for files that named
/// `files_mirrors` and with the switch as it is now.
///
/// Confirmed means the update is out where phones look, not that every
/// phone has read it. That is why the card still leaves the give-back
/// to the person.
#[cfg(test)]
pub(crate) fn update_confirmed_out(ctx: &WizardCtx, operator_id: i64, files_mirrors: Option<&[String]>) -> bool {
    let (note, refresh, _) = carriers_now(ctx, operator_id, files_mirrors, false);
    carriers_verdict(note, refresh).0
}

/// [`carriers_verdict`] for one kept entry, from the stored rows.
fn kept_verdict(ctx: &WizardCtx, operator_id: i64, k: &crate::operator_db::KeptAddress) -> (bool, &'static str, bool) {
    let (note, refresh, pointer_asked) = carriers_now(ctx, operator_id, k.files_mirrors.as_deref(), k.note_on);
    let (confirmed, wait) = carriers_verdict(note, refresh);
    (confirmed, wait, pointer_asked)
}

/// [`kept_verdict`] from a [`RelayNow`] already read (`None`: the row
/// could not be read, which reads as no carrier, as in [`carriers_now`]).
fn kept_verdict_of(
    ctx: &WizardCtx,
    operator_id: i64,
    now_read: Option<&RelayNow>,
    k: &crate::operator_db::KeptAddress,
) -> (bool, &'static str, bool) {
    let (note, refresh, pointer_asked) = match now_read {
        Some(n) => carriers_of(ctx, operator_id, n, k.files_mirrors.as_deref(), k.note_on),
        None => (NoteCarrier::Off, RefreshCarrier::default(), false),
    };
    let (confirmed, wait) = carriers_verdict(note, refresh);
    (confirmed, wait, pointer_asked)
}

/// The card's view of the kept addresses of one relay. It never calls
/// the helper (L4): the Relays page must not wait on the network.
pub(crate) fn kept_address_summaries(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<KeptAddressSummary>> {
    let kept = ctx.db.kept_addresses(operator_id)?;
    if kept.is_empty() {
        return Ok(Vec::new());
    }
    // One read of the row and the pack for the whole card (RR2-5).
    let now_read = RelayNow::read(ctx, operator_id);
    // An address the relay uses (its current address or its standby) is
    // never "unused, costs money" (wave 9, lane A: an older undo listed
    // the standby as leaked). Hidden here, not deleted: this read runs
    // without the relay lock (H3-RACE); the give-back drops such an
    // entry under the lock. Unfiltered when the row could not be read.
    let rec = now_read.as_ref().map(|n| n.row.operator_record_json.clone());
    // KEPT-CODE (wave 9 C1; wave 10 E5): read once per card, only when a
    // switch left an address. It changes the word only ("code",
    // "everyone", "made" or "everyone_made"), never `safe_to_release`.
    let kept_word = if kept.iter().any(|k| k.kept == "standby_switch") {
        rec.as_deref().and_then(|r| {
            let server = crate::recipient_book::relay_now_for_files(r).server;
            crate::recipient_book::standby_kept_word(ctx, operator_id, &server)
        })
    } else {
        None
    };
    Ok(kept
        .into_iter()
        .filter(|k| !rec.as_deref().is_some_and(|r| pair_is_relays_own(r, &k.fip_id, &k.ip)))
        .map(|k| {
            let (confirmed, wait, _) = kept_verdict_of(ctx, operator_id, now_read.as_ref(), &k);
            let safe = kept_is_safe(&k.kept, confirmed);
            let mut wait_on = kept_wait_on(&k.kept, wait);
            if !safe && wait_on == "none" && k.kept == "standby_switch" && !k.failed && !k.mismatch {
                if let Some(w) = kept_word {
                    wait_on = w;
                }
            }
            KeptAddressSummary {
                safe_to_release: safe,
                wait_on: wait_on.to_string(),
                ip: k.ip,
                fip_id: k.fip_id,
                kept: k.kept,
                at_unix: k.at,
                failed: k.failed,
                mismatch: k.mismatch,
            }
        })
        .collect())
}

/// A kept address nobody's file names (`leaked_new`), or one whose
/// give-back was already started by an older build (`release_failed`),
/// is always safe; the others once the update is confirmed out. Except
/// `undo_failed`: the undo could put the signed pack back while the move
/// stood, so a note "for the current pack" may be one that went out
/// before the move and names only the old address (review G-1). It
/// becomes `not_told` when a later move records its history row. An L3
/// also lists the address it leaves as `undo_failed` from the record
/// write until its own history row, for the same reason (review RR-1).
fn kept_is_safe(kept: &str, confirmed: bool) -> bool {
    matches!(kept, "leaked_new" | "release_failed") || (confirmed && kept != "undo_failed")
}

/// What the person waits for before a kept address is safe: the word of
/// [`carriers_verdict`], except for `undo_failed`. No note and no
/// publish makes that one safe (only a later move does), so its line
/// must not say "wait" or "Publish now"; it asks for new files.
fn kept_wait_on(kept: &str, wait: &'static str) -> &'static str {
    if kept == "undo_failed" {
        "none"
    } else {
        wait
    }
}

/// PA-1: what giving back one left address did.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ReleaseAddressResult {
    pub address: String,
    /// `released` | `in_use` | `not_daal` | `still_attached` |
    /// `release_failed`; for a kept address also `detached_only` (the
    /// relay dropped it, and the person's own reservation stays).
    pub code: String,
    /// Raw provider text; Details only.
    #[serde(default)]
    pub error: String,
    /// What this relay still has reserved and billing afterwards.
    pub still_billing: Vec<String>,
}

/// PA-1 `wizard_release_address`: give back one address a relay's
/// card lists as still reserved, without touching the relay. Works on a
/// relay that is still running (the teardown path never runs here).
pub fn release_address(ctx: &WizardCtx, operator_id: i64, address: &str) -> Result<ReleaseAddressResult> {
    // The left list is read, then written after the provider answers
    // (review REV4-1): a rebuild beside it adds the addresses it leaves
    // there, and this write would drop them, still billing and unseen.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let row = ctx.db.get(operator_id)?;
    let listed = ctx.db.unreleased_addresses(operator_id)?;
    let address = address.trim();
    if address.is_empty() || !listed.iter().any(|a| a == address) {
        return Err(WizardError::Validation(
            "this address is not one this relay has left reserved".into(),
        ));
    }
    if row.cloud_token_keystore_alias.is_empty() {
        return Err(WizardError::EmptyToken);
    }
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let record_path =
        crate::recipient_book::write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    let res = ctx.cli.run_release_address(crate::cli_bridge::ReleaseAddressArgs {
        record_path: &record_path,
        token: token.as_str(),
        address,
    });
    let _ = std::fs::remove_file(&record_path);
    let outcome = match res {
        Ok(o) => o,
        Err(e) if crate::cli_bridge::verb_unknown(&e) => {
            return Err(coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot give back one address",
            ))
        }
        Err(crate::cli_bridge::BridgeError::SubprocessFailed { rc: 3, stderr }) => {
            return Err(coded(E_NOT_SUPPORTED, stderr.trim()))
        }
        Err(e) => return Err(map_deploy_err(e)),
    };
    let gone = matches!(outcome.code.as_str(), "released" | "in_use" | "not_daal");
    let still: Vec<String> = if gone {
        listed.into_iter().filter(|a| a != address).collect()
    } else {
        listed
    };
    ctx.db.set_unreleased_addresses(operator_id, &still)?;
    Ok(ReleaseAddressResult {
        address: address.to_string(),
        code: outcome.code,
        error: outcome.error,
        still_billing: still,
    })
}

/// The standby address a record names: (floating-IP id, address).
fn record_standby_pair(record_json: &str) -> (String, String) {
    let v = serde_json::from_str::<serde_json::Value>(record_json).unwrap_or_default();
    let sb = v.get("standby");
    let get = |k: &str| {
        sb.and_then(|s| s.get(k))
            .and_then(|f| f.as_str())
            .unwrap_or("")
            .to_string()
    };
    (get("floating_ip_id"), get("ip"))
}

/// True when a stored (id, address) pair names an address the relay is
/// using now: its current floating address or its standby. The give-back
/// of such a pair would make the relay drop an address people connect to.
fn pair_in_use(record_json: &str, fip_id: &str, ip: &str) -> bool {
    let cur_fip = record_floating_ip_id(record_json);
    let cur_ip = record_public_ip(record_json);
    let (sb_fip, sb_ip) = record_standby_pair(record_json);
    let same = |a: &str, b: &str| !a.is_empty() && a == b;
    same(fip_id, &cur_fip) || same(ip, &cur_ip) || same(fip_id, &sb_fip) || same(ip, &sb_ip)
}

/// Stricter than `pair_in_use`, for the paths that stop LISTING an
/// address (wave 9 review A-IP-ONLY): true only when the pair is the very
/// object the record names as its current address or its standby. When
/// both sides carry a floating-IP id, only the ids count: the same address
/// under another id is a separate floating IP the hosting company bills
/// (an address handed out again after the named one was deleted), and
/// hiding it would let it bill unseen. The address decides only where an
/// id is missing on either side. `pair_in_use` stays the give-back guard
/// (refusing more is the safe direction there).
fn pair_is_relays_own(record_json: &str, fip_id: &str, ip: &str) -> bool {
    let slots = [
        (record_floating_ip_id(record_json), record_public_ip(record_json)),
        record_standby_pair(record_json),
    ];
    slots.iter().any(|(rid, rip)| {
        if !fip_id.is_empty() && !rid.is_empty() {
            fip_id == rid
        } else {
            !ip.is_empty() && ip == rip
        }
    })
}

/// Lane 2G `wizard_release_kept_address`: give back one old address the
/// relay still answers on after an address move (design-2G A4).
///
/// Only the person starts this, from the relay's card. Whether it is
/// safe is computed here again, never taken from the screen: an address
/// given back while people still connect through it cuts them off, and
/// they cannot be reached to be told. `anyway` is the person's answer to
/// the confirm sheet that says so.
///
/// The verb is `floating-ip release` with the stored pair: the relay is
/// told (signed) to drop the address first, then the hosting company
/// takes it back. `release-address` cannot do this: it refuses an
/// address that is still attached.
pub fn release_kept_address(
    ctx: &WizardCtx,
    operator_id: i64,
    address: &str,
    anyway: bool,
) -> Result<ReleaseAddressResult> {
    // The kept list is read, then written after the provider answers: a
    // move beside it could add an entry this write drops (H3-RACE).
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let address = address.trim();
    let kept = ctx.db.kept_addresses(operator_id)?;
    let Some(entry) = kept.iter().find(|k| !address.is_empty() && k.ip == address).cloned() else {
        return Err(WizardError::Validation(
            "this address is not one this relay keeps".into(),
        ));
    };
    let still_billing = |ctx: &WizardCtx| -> Vec<String> {
        let mut out = ctx.db.unreleased_addresses(operator_id).unwrap_or_default();
        for k in ctx.db.kept_addresses(operator_id).unwrap_or_default() {
            if !out.contains(&k.ip) {
                out.push(k.ip);
            }
        }
        out
    };
    let drop_entry = |ctx: &WizardCtx| -> Result<()> {
        let rest: Vec<crate::operator_db::KeptAddress> = ctx
            .db
            .kept_addresses(operator_id)?
            .into_iter()
            .filter(|k| k.fip_id != entry.fip_id)
            .collect();
        ctx.db.set_kept_addresses(operator_id, &rest)?;
        Ok(())
    };
    // KEPT-ID-CHECK: the provider already said this pair is wrong. The
    // same call would fail the same way: say it again, change nothing.
    if entry.mismatch {
        return Ok(ReleaseAddressResult {
            address: entry.ip.clone(),
            code: "address_mismatch".into(),
            error: String::new(),
            still_billing: still_billing(ctx),
        });
    }
    let row = ctx.db.get(operator_id)?;
    // The relay uses this address now (a later move landed on it, or it
    // became the standby): the entry is wrong, and the give-back would
    // make the relay drop an address people connect to.
    if pair_in_use(&row.operator_record_json, &entry.fip_id, &entry.ip) {
        drop_entry(ctx)?;
        return Ok(ReleaseAddressResult {
            address: entry.ip.clone(),
            code: "in_use".into(),
            error: String::new(),
            still_billing: still_billing(ctx),
        });
    }
    let still_needed = || {
        coded(
            E_ADDRESS_STILL_NEEDED,
            "the update that names the new address is not confirmed out; nothing was changed",
        )
    };
    if !anyway {
        let (confirmed, _, rests_on_seen) = kept_verdict(ctx, operator_id, &entry);
        if !kept_is_safe(&entry.kept, confirmed) {
            return Err(still_needed());
        }
        // L3 (S-2, S-7, PL-6): the stored facts say safe and they may rest
        // on the file seen at the download address (an R2 or Pages
        // address is asked, or the note counts by it, Q2), a fact that
        // may be days old. A give-back cannot be taken back, so look once more. Only
        // a fresh `yes` goes on; any other word refuses, and a look with
        // no answer (`network`) leaves the stored fact as it was. The
        // look only updates the fact; the answer comes from the rule on
        // the facts read again.
        let by_rule = matches!(entry.kept.as_str(), "not_told" | "not_recorded" | "standby_switch");
        if by_rule && rests_on_seen {
            let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
            let word = crate::freshness::look_for_pack(ctx, operator_id, &row.freshness_pack_url, &sha);
            if word != "yes" {
                // The look's word rides in the text (review W-3): the card
                // still says safe when the look had no answer (`network`),
                // and the screen can tell "could not check" from "the file
                // is gone". Only the word, never the address.
                return Err(coded(
                    E_ADDRESS_STILL_NEEDED,
                    format!("look={word}: the file at the download address was not seen just now; nothing was changed"),
                ));
            }
            let (confirmed, _, _) = kept_verdict(ctx, operator_id, &entry);
            if !kept_is_safe(&entry.kept, confirmed) {
                return Err(still_needed());
            }
        }
    }
    if row.cloud_token_keystore_alias.is_empty() {
        return Err(WizardError::EmptyToken);
    }
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let helper_ip = require_helper_ip(ctx, operator_id)?;
    let priv_buf = custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    let record_path = ctx
        .staging_dir
        .join(format!("{operator_id}.kept.record.json"));
    std::fs::write(&record_path, row.operator_record_json.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("write record: {e}")))?;
    let res = ctx.cli.run_release_fip(
        crate::cli_bridge::ReleaseFipArgs {
            record_path: &record_path,
            token: token.as_str(),
            helper_ip: &helper_ip,
            fip_id: &entry.fip_id,
            fip_address: &entry.ip,
        },
        priv_buf.as_slice(),
    );
    let _ = std::fs::remove_file(&record_path);
    let (code, error) = match res {
        Ok(outcome) => {
            // This verb must never move the relay's address: a record
            // it writes back is kept only when it names the same
            // current address as the stored one.
            if !outcome.record_json.is_empty() {
                let stored = ctx.db.get(operator_id)?.operator_record_json;
                if record_floating_ip_id(&outcome.record_json) == record_floating_ip_id(&stored)
                    && record_public_ip(&outcome.record_json) == record_public_ip(&stored)
                    && outcome.record_json != stored
                {
                    let _ = ctx.db.update_record_json(operator_id, &outcome.record_json);
                }
            }
            drop_entry(ctx)?;
            if outcome.warnings.is_empty() {
                ("released".to_string(), String::new())
            } else {
                // Detached and dropped by the relay, but the person
                // reserved it themselves, so it stays on their account.
                ("detached_only".to_string(), outcome.warnings.join("; "))
            }
        }
        Err(e) if crate::cli_bridge::verb_unknown(&e) => {
            return Err(coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot give back an address",
            ))
        }
        Err(crate::cli_bridge::BridgeError::SubprocessFailed { rc: 2, stderr })
            if stderr.contains("E_ADDRESS_IN_USE") =>
        {
            drop_entry(ctx)?;
            ("in_use".to_string(), String::new())
        }
        // KEPT-ID-CHECK: the hosting company has another address under
        // this id. Nothing was changed. The entry stays listed (the
        // address may still cost money) but is marked, so the card stops
        // offering a give-back that can only fail again. It is not
        // repaired from the provider's address: which of the two is the
        // old address people may be on is not known.
        Err(crate::cli_bridge::BridgeError::SubprocessFailed { rc: 2, stderr })
            if stderr.contains("E_ADDRESS_MISMATCH") =>
        {
            let mut entry = entry.clone();
            entry.mismatch = true;
            entry.failed = false;
            let _ = ctx.db.add_kept_address(operator_id, entry);
            (
                "address_mismatch".to_string(),
                crate::freshness::redact_detail(stderr.trim()),
            )
        }
        Err(e @ crate::cli_bridge::BridgeError::SubprocessFailed { rc: 3, .. }) => {
            return Err(map_rotation_err(e));
        }
        Err(e) => {
            let detail = crate::freshness::redact_detail(&e.to_string());
            // The reason stays (review G-10): the helper can fail before
            // the relay was told anything, and then the address still
            // answers with people on it. Only the line on the card says
            // the give-back failed.
            let mut entry = entry.clone();
            entry.failed = true;
            let _ = ctx.db.add_kept_address(operator_id, entry);
            ("release_failed".to_string(), detail)
        }
    };
    Ok(ReleaseAddressResult {
        address: address.to_string(),
        code,
        error,
        still_billing: still_billing(ctx),
    })
}

/// Addresses a teardown could not give back: the IP when known, else
/// the provider id.
pub(crate) fn failed_addresses(res: &DecommissionResult) -> Vec<String> {
    res.addresses
        .iter()
        .filter(|a| a.code == "release_failed")
        .map(|a| if a.ip.is_empty() { a.id.clone() } else { a.ip.clone() })
        .collect()
}

/// Every address this relay holds that may bill on its own: the
/// record's floating IP and the addresses already listed as unreleased
/// or kept. For a delete whose helper could not say what became of them.
fn relay_own_addresses(ctx: &WizardCtx, operator_id: i64, row: &OperatorRow) -> Result<Vec<String>> {
    let rec: serde_json::Value =
        serde_json::from_str(&row.operator_record_json).unwrap_or(serde_json::Value::Null);
    let mut out: Vec<String> = Vec::new();
    let fip = rec.get("floating_ip_id").and_then(|v| v.as_str()).unwrap_or("").trim();
    if !fip.is_empty() {
        // On a floating IP the record's public address is that IP.
        let ip = rec.get("public_ip").and_then(|v| v.as_str()).unwrap_or("").trim();
        out.push(if ip.is_empty() { fip.to_string() } else { ip.to_string() });
    }
    out.extend(ctx.db.unreleased_addresses(operator_id)?);
    for k in ctx.db.kept_addresses(operator_id)? {
        out.push(if k.ip.trim().is_empty() { k.fip_id.clone() } else { k.ip.clone() });
    }
    out.retain(|a| !a.trim().is_empty());
    Ok(out)
}

/// "Remove from Daal only": forget relay `operator_id` on this phone and
/// leave everything at the hosting company as it is. Its add-ons keep
/// running (and billing); the outcomes say so. The caller holds the
/// relay's lock: [`relay_destroy_with`] and the "Start fresh" take-over
/// in [`provision_run_with`] both do.
pub(crate) fn forget_relay_locally(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<Vec<crate::addons::AddonOutcome>> {
    let addons = crate::addons::left_by_local_removal(ctx, operator_id);
    cancel_and_cleanup(ctx, operator_id)?;
    Ok(addons)
}

/// `relay_destroy`: remove a relay, optionally destroying the cloud
/// resources behind it first.
///
/// `delete_server == false` is byte-for-byte today's behaviour — forget
/// the secrets, drop the row, leave the box running. That stays the
/// default for the escape hatches (a stuck custody migration has no
/// readable token, so it *cannot* authenticate a cloud delete).
///
/// `delete_server == true` destroys the cloud side **first**, and the
/// order is a correctness property rather than a preference:
/// [`cancel_and_cleanup`] erases the cloud API token and then the row
/// holding `server_id`, `region` and the publisher pubkey. Those five
/// values are the *only* way to name the resources to be destroyed.
/// Run the local sweep first and a failed cloud call is unrecoverable —
/// a billing server with no credential left to delete it. So a cloud
/// failure returns `Err` with the local state fully intact, and the
/// user can retry. Nothing local is touched until the cloud says the
/// server is gone.
pub fn relay_destroy(
    ctx: &WizardCtx,
    operator_id: i64,
    delete_server: bool,
) -> Result<DestroyReport> {
    relay_destroy_with(ctx, operator_id, delete_server, false)
}

/// [`relay_destroy`], and `delete_own_server`: the person said "Delete my
/// server" about a server they brought themselves ("use a server I
/// already own"). Only then may a teardown take that server's id from
/// the setup journal — it carries no Daal label, so nothing else would
/// ever prove it is meant to go.
pub fn relay_destroy_with(
    ctx: &WizardCtx,
    operator_id: i64,
    delete_server: bool,
    delete_own_server: bool,
) -> Result<DestroyReport> {
    let out = relay_destroy_inner(ctx, operator_id, delete_server, delete_own_server);
    if out.is_ok() {
        // The servers on this phone changed: the Servers reminder reads
        // the accounts again.
        crate::servers::forget_check(ctx);
    }
    out
}

fn relay_destroy_inner(
    ctx: &WizardCtx,
    operator_id: i64,
    delete_server: bool,
    delete_own_server: bool,
) -> Result<DestroyReport> {
    // Before the row is read (review LIVE-5). Beside a move, a delete
    // that read the record first would hand the old address to the
    // teardown, then write its list of what still bills over the kept
    // list the move had just added to. The local-only path waits too:
    // forgetting the relay in the middle of a move would strand what
    // the move rented.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    if !delete_server {
        // Nothing is asked of any provider: every add-on keeps running
        // (and billing), as the server does. Said in the report.
        let addons = forget_relay_locally(ctx, operator_id)?;
        return Ok(DestroyReport {
            local_removed: true,
            addons,
            ..Default::default()
        });
    }

    let row = match ctx.db.get(operator_id) {
        Ok(r) => r,
        // Already gone: idempotent, same as cancel_and_cleanup. There
        // is no record left to name a cloud resource with, so there is
        // nothing truthful to claim about the server either.
        Err(DbError::NotFound(_)) => {
            return Ok(DestroyReport {
                local_removed: true,
                ..Default::default()
            })
        }
        Err(e) => return Err(WizardError::Db(e)),
    };

    // A setup still running would keep creating things behind our back.
    let jpath = crate::provision_journal::journal_path(&ctx.journal_dir, operator_id);
    if crate::provision_journal::is_locked(&jpath) {
        return Err(coded(
            E_SETUP_RUNNING,
            "a setup is still running for this relay; wait for it to stop, then try again",
        ));
    }

    // V019: the add-ons first (docs/optional-addons-plan.md §1.6, §2.6:
    // the Cloudflare side goes before the server). An add-on that could
    // not be taken down keeps the relay row below, with the credentials
    // that remove it; the server still goes.
    let mut addons = crate::addons::before_relay_destroy(ctx, operator_id)?;
    let addons_kept = addons.iter().any(|a| a.keeps_relay);

    // Cloud first. A failure here propagates and the local state — row,
    // token, staged record — survives untouched for the retry.
    let cloud = destroy_cloud_resources(ctx, operator_id, &row, true, delete_own_server)?;

    // The server runs ANOTHER relay now (taken over with "Use a server I
    // already own", `daal-uses`): nothing was deleted and nothing may be.
    // It no longer bills for this relay, so the relay is removed from
    // this phone only, and the report says the server was kept and why.
    //
    // This relay runs nowhere now, so the helper gave back its own
    // reserved addresses that sit on no server (`addresses` says what
    // it did). One that could not be given back, or (an older helper
    // that did not look) any address this relay holds, keeps the row,
    // marked decommissioned and naming what still bills, exactly as a
    // normal delete does: forgetting it would leave a paid address with
    // no record and no key on this phone. An add-on that could not be
    // taken down keeps the row too. The same press is the retry.
    if cloud.server_reused.is_some() {
        crate::addons::settle_nothing_deleted(&mut addons);
        let mut still_billing = failed_addresses(&cloud);
        if !cloud.reused_addresses_known {
            still_billing.extend(relay_own_addresses(ctx, operator_id, &row)?);
        }
        still_billing.sort();
        still_billing.dedup();
        let keep = addons_kept || !still_billing.is_empty();
        if keep {
            ctx.db.mark_decommissioned_with_unreleased(
                operator_id,
                (ctx.clock)(),
                &still_billing,
            )?;
        } else {
            addons.extend(forget_relay_locally(ctx, operator_id)?);
        }
        let mut warnings = cloud.warnings;
        warnings.extend(cloud.bridge_notes);
        return Ok(DestroyReport {
            local_removed: !keep,
            retry_needed: keep,
            warnings,
            addresses: cloud.addresses,
            addons,
            server_kept_reason: "reused".into(),
            ..Default::default()
        });
    }

    // PA-3: another Daal server with this relay's name is still there.
    // Nothing was deleted; keep the row and its token.
    if let Some(mut rep) = named_server_report(cloud.clone()) {
        // The standby was not touched: no "removed with the relay".
        crate::addons::settle_nothing_deleted(&mut addons);
        rep.addons = addons;
        return Ok(rep);
    }

    // F20: the standby's line follows its own address outcome, never
    // the provisional "removed with the relay".
    crate::addons::settle_after_cloud(ctx, operator_id, &mut addons, &cloud);

    // The server is gone but an address Daal reserved is still reserved
    // and billing. Forgetting the relay now would forget the only
    // credential that can give it back, so the row stays — marked
    // decommissioned, naming what still bills — and the same call is the
    // retry (a server that no longer exists counts as deleted). An
    // add-on still standing is the same case.
    let still_billing = failed_addresses(&cloud);
    if cloud.retry_needed || !still_billing.is_empty() || addons_kept {
        ctx.db.mark_decommissioned_with_unreleased(
            operator_id,
            (ctx.clock)(),
            &still_billing,
        )?;
        let mut warnings = cloud.warnings;
        warnings.extend(cloud.bridge_notes);
        return Ok(DestroyReport {
            server_deleted: cloud.server_deleted,
            server_already_gone: cloud.server_deleted && cloud.server_already_gone,
            ssh_key_deleted: cloud.ssh_key_deleted,
            firewall_deleted: cloud.firewall_deleted,
            local_removed: false,
            warnings,
            addresses: cloud.addresses,
            retry_needed: true,
            addons,
            ..Default::default()
        });
    }

    // The local sweep is reported, never propagated. Past this point the
    // VPS is already gone, and `?` here would throw that fact away: the
    // sheet would render "the server was NOT deleted, it is still
    // billing" — the exact opposite of the truth — for what is really a
    // local sqlite problem. `local_removed: false` plus the error text
    // in `warnings` is what the report shape (and
    // `pub.relays.destroy.report.local_kept`) exists for.
    let mut warnings = cloud.warnings;
    warnings.extend(cloud.bridge_notes);
    let local_removed = match cancel_and_cleanup(ctx, operator_id) {
        Ok(()) => true,
        Err(e) => {
            warnings.push(format!(
                "the cloud resources are gone, but this relay could not be removed from \
                 the app: {e}"
            ));
            false
        }
    };

    Ok(DestroyReport {
        server_deleted: cloud.server_deleted,
        server_already_gone: cloud.server_deleted && cloud.server_already_gone,
        ssh_key_deleted: cloud.ssh_key_deleted,
        firewall_deleted: cloud.firewall_deleted,
        local_removed,
        warnings,
        addresses: cloud.addresses,
        retry_needed: false,
        addons,
        ..Default::default()
    })
}

/// Stage the OperatorRecord and hand it to `daal-deploy decommission`.
///
/// Returns `Ok` with everything false and a warning when the relay
/// never reached the cloud at all — a draft that only ever held a token
/// has no server id, no region and no publisher key, so there is no
/// name to derive and nothing to sweep. Failing that case would block
/// the user from deleting a row that costs nothing.
pub(crate) fn destroy_cloud_resources(
    ctx: &WizardCtx,
    operator_id: i64,
    row: &OperatorRow,
    release_addresses: bool,
    include_own_server: bool,
) -> Result<DecommissionResult> {
    let mut record_json = row.operator_record_json.trim().to_string();
    let mut rec: Option<PreProvisionRecord> = if record_json.is_empty() {
        None
    } else {
        serde_json::from_str(&record_json).ok()
    };
    // A setup killed after the server was rented never wrote the server
    // id into the record: the journal is where it is. Without it the
    // teardown could only find the server by its derived name.
    //
    // Not every journal id is safe to hand to a delete that does no
    // label check (`decommission` with a server id deletes that id):
    // the person's own server is taken only when they asked for it, and
    // an id is not taken at all when the last run's server create was
    // never answered (the empty id makes decommission find the new
    // server by its name). See `JournalSummary::teardown_server_id`.
    if let Some(r) = rec.as_mut() {
        if r.server_id.trim().is_empty() {
            if let Some(sid) = crate::provision_journal::read(&ctx.journal_dir, operator_id)
                .and_then(|j| j.teardown_server_id(include_own_server).map(str::to_string))
            {
                if let Ok(mut v) = serde_json::from_str::<serde_json::Value>(&record_json) {
                    v["server_id"] = serde_json::Value::String(sid.clone());
                    record_json = v.to_string();
                }
                r.server_id = sid;
            }
        }
    }
    // `server_id` alone is not the test. A provision that failed
    // partway leaves `server_id` empty while an ephemeral SSH key
    // named from (publisher pubkey, region) is already orphaned in the
    // account — and that orphan is what makes every later attempt in
    // that region fail on a name collision. So a record carrying a
    // publisher key is worth sweeping even with no server to delete.
    let has_cloud_footprint = rec.as_ref().is_some_and(|r| {
        !r.provider.trim().is_empty()
            && (!r.server_id.trim().is_empty() || !r.publisher_pub_key.trim().is_empty())
    });
    if !has_cloud_footprint {
        // Every flag true, because each one answers "is it gone now?",
        // not "did this run delete it" — and nothing was ever created.
        // Reporting false here made the teardown sheet raise its red
        // "the server is still running and still billing" alarm over a
        // VPS that never existed, and send the user hunting through a
        // cloud console for it. The warning below still says plainly
        // that there was nothing to delete.
        return Ok(DecommissionResult {
            server_deleted: true,
            ssh_key_deleted: true,
            firewall_deleted: true,
            warnings: vec![
                "this relay was never provisioned — nothing exists in your cloud account to \
                 delete"
                    .to_string(),
            ],
            ..Default::default()
        });
    }

    if row.cloud_token_keystore_alias.is_empty() {
        // No credential means no way to authenticate the delete. Say so
        // rather than silently downgrading to a local-only removal that
        // strands a billing server.
        return Err(WizardError::EmptyToken);
    }
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;

    // A file of its own: an unlocked check of this relay must not write
    // over it (review LOCK-REV5-1).
    let record_path = crate::recipient_book::write_record_staging(ctx, operator_id, &record_json)?;

    let res = ctx.cli.run_decommission(DecommissionArgs {
        record_path: &record_path,
        token: token.as_str(),
        release_addresses,
    });
    // Erase the staged record on both paths; it carries no secret but
    // leaving it behind after a failure would desync the next retry.
    let _ = std::fs::remove_file(&record_path);

    match res {
        // Exit 8: the server runs another relay now. Not a failure of
        // the delete: a report, with what became of the relay's own
        // addresses. The caller decides (a relay delete forgets the
        // relay; anything else refuses with E_SERVER_REUSED).
        Err(crate::cli_bridge::BridgeError::ServerReused { server_id, addresses }) => {
            Ok(DecommissionResult {
                warnings: vec![format!(
                    "{E_SERVER_REUSED}: {server_id} now runs another relay"
                )],
                reused_addresses_known: addresses.is_some(),
                addresses: addresses.unwrap_or_default(),
                server_reused: Some(server_id),
                ..Default::default()
            })
        }
        other => other.map_err(map_deploy_err),
    }
}

// ---- FRP-4b live operations ----------------------------------------

/// `provision_run`: call `daal-deploy provision` for the operator
/// with the wizard's stored cloud token + pubkey. On success, the
/// returned OperatorRecord JSON is written back into the operator
/// row and `status` flips to `provisioned`.
///
/// Progress events are forwarded via `on_progress` so the Tauri
/// shim can emit them to the wizard frontend.
///
/// The helper IP is read from `operators.helper_ip` (V012) rather
/// than passed in: it used to be a parameter with no storage
/// anywhere, so it evaporated on every relaunch.
pub fn provision_run(
    ctx: &WizardCtx,
    operator_id: i64,
    existing_server_id: &str,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<()> {
    provision_run_with(ctx, operator_id, existing_server_id, None, on_progress)
}

/// [`provision_run`], with the relay whose server the person chose to
/// take over ("Start fresh", `take_over_from`).
///
/// "Use a server I already own" wipes the server it is given. A server a
/// relay on this phone uses (its record, its setup journal, its address)
/// is refused with `E_SERVER_IN_USE_HERE` before anything runs, unless
/// the build names that relay in `take_over_from`. A `take_over_from`
/// that no claim names is `E_STALE`.
///
/// With `take_over_from == Some(X)` and X's record naming the server,
/// [`take_over_relay`] runs first: X is forgotten on this phone (its
/// people lose the connection; the confirm sheet said so) and the setup
/// goes on on X's server, as `rebuild_yours`.
pub fn provision_run_with(
    ctx: &WizardCtx,
    operator_id: i64,
    existing_server_id: &str,
    take_over_from: Option<i64>,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<()> {
    // The journal first: it decides whether there is anything to run.
    let journal = crate::provision_journal::prepare(&ctx.journal_dir, operator_id)
        .map_err(|e| WizardError::Pricing(format!("prepare setup journal: {e}")))?;
    if crate::provision_journal::is_locked(&journal) {
        return Err(coded(
            E_SETUP_RUNNING,
            "a setup is still running for this relay; wait a minute, then check again",
        ));
    }
    let row = ctx.db.get(operator_id)?;
    // The setup finished on the server while the app was gone (killed
    // after the child wrote `done`, before the app saved it). The record
    // is in the journal: save it exactly as the success path below does.
    // No child, no second server.
    if row.status == "pre-provision" {
        if let Some(record) = crate::provision_journal::read(&ctx.journal_dir, operator_id)
            .and_then(|j| j.done_record)
        {
            let json = record.to_string();
            ctx.db.update_record_json(operator_id, &json)?;
            persist_mgmt_plane_if_present(ctx, operator_id, &json)?;
            ctx.db.mark_provisioned(operator_id, (ctx.clock)())?;
            crate::provision_journal::remove(&ctx.journal_dir, operator_id);
            crate::servers::forget_check(ctx);
            return Ok(());
        }
    }
    let helper_ip = require_helper_ip(ctx, operator_id)?;
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let rec: PreProvisionRecord =
        serde_json::from_str(&row.operator_record_json).map_err(StagingError::from)?;

    // A server a relay on this phone uses is never wiped by accident.
    let esid = existing_server_id.trim();
    // A build on a server the person already has, and a delete from the
    // Servers page, never run at once: the delete's checks ran before
    // this setup's claim existed, and this setup's checks know nothing
    // of a delete in flight. Held until the build ends.
    let _server_gate = if esid.is_empty() {
        None
    } else {
        Some(crate::servers::delete_gate(ctx).ok_or_else(|| {
            coded(
                E_BUSY,
                "a server is being deleted on the Servers page; wait for it, then build again",
            )
        })?)
    };
    let used_by = if esid.is_empty() {
        None
    } else {
        crate::servers::server_used_here(
            ctx,
            operator_id,
            &crate::servers::row_provider(&row),
            token.as_str(),
            esid,
        )?
    };
    match (used_by, take_over_from) {
        (Some(r), Some(x)) if r == x => {
            // "Start fresh": relay X is forgotten here and its server is
            // this setup's from now on. Every check runs before anything
            // changes; see `take_over_relay`.
            take_over_relay(
                ctx,
                operator_id,
                x,
                esid,
                &crate::servers::row_provider(&row),
                token.as_str(),
                &rec.region,
            )?;
        }
        (Some(r), _) => {
            return Err(coded(
                E_SERVER_IN_USE_HERE,
                format!("{r} relay {r} on this phone runs on server {esid}; nothing was run"),
            ));
        }
        (None, Some(x)) => {
            return Err(coded(
                E_STALE,
                format!("relay {x} does not use server {esid:?} any more; nothing was run"),
            ));
        }
        (None, None) => {}
    }

    // Pubkey was base64-encoded into the record at FRP-5.
    let pub_bytes = B64
        .decode(rec.publisher_pub_key.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("pubkey base64: {e}")))?;
    let pubkey_path = ctx.staging_dir.join(format!("{operator_id}.pub"));
    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    std::fs::write(&pubkey_path, &pub_bytes)
        .map_err(|e| WizardError::Pricing(format!("write pubkey: {e}")))?;

    let families: Vec<&str> = rec.enabled_families.iter().map(|s| s.as_str()).collect();
    // Cancel: a file `provision_cancel` writes. One left from an earlier
    // run must not stop this one before it starts.
    let cancel_file = crate::provision_journal::cancel_path(&ctx.journal_dir, operator_id);
    let _ = std::fs::remove_file(&cancel_file);
    // The last `provision_error` line: on a refusal it carries the code
    // and, for `server_exists`, the id of the server already there.
    let mut last_error: Option<ProgressEvent> = None;
    let mut forward = |ev: ProgressEvent| {
        if ev.step == "provision_error" {
            last_error = Some(ev.clone());
        }
        on_progress(ev);
    };
    let stdout_json = ctx
        .cli
        .run_provision(
            ProvisionArgs {
                provider: &row.cloud_provider,
                region: &rec.region,
                server_type: &rec.server_type,
                toolbox_profile: &rec.toolbox_profile,
                families,
                helper_ip: &helper_ip,
                pubkey_file: &pubkey_path,
                token: token.as_str(),
                dry_run: false,
                existing_server_id,
                // Empty: a relay being built for the first time takes
                // whatever the pool seeds for it. The rotation path is
                // the one that must forward a value — see rotate_execute.
                cover_sni: "",
                // A failure past ServerCreate must not leave a billing
                // box behind: this function only persists the
                // OperatorRecord on success, so a kept box has no server
                // id anywhere in the app and no reusable mgmt port. See
                // ProvisionArgs::rollback_on_failure.
                rollback_on_failure: true,
                journal_path: Some(&journal),
                cancel_file: Some(&cancel_file),
            },
            &mut forward,
        );
    let _ = std::fs::remove_file(&pubkey_path);
    let _ = std::fs::remove_file(&cancel_file);
    let stdout_json = stdout_json.map_err(|e| map_provision_err(e, last_error.as_ref()))?;

    ctx.db.update_record_json(operator_id, &stdout_json)?;
    persist_mgmt_plane_if_present(ctx, operator_id, &stdout_json)?;
    let now = (ctx.clock)();
    ctx.db.mark_provisioned(operator_id, now)?;
    // Only now is what the journal recorded safely in the database.
    crate::provision_journal::remove(&ctx.journal_dir, operator_id);
    crate::servers::forget_check(ctx);
    Ok(())
}

/// "Start fresh" on relay `x`'s server `server_id` for the draft
/// `draft` (server visibility §5.4). In order, each failure returning
/// before anything changed:
///
/// 1. X's relay lock, without waiting (`E_BUSY`): no move, send or
///    delete of X runs beside this.
/// 2. X's setup journal is not held by a running helper
///    (`E_SETUP_RUNNING`).
/// 3. X, read again: provisioned, on the same hosting company, and its
///    record names exactly this server (`E_STALE`). A server that is
///    X's only by address or by its journal is never taken over.
/// 4. X holds nothing besides its server: no reserved address, add-on,
///    or left or kept address (`E_HAS_EXTRAS`). Those would bill with
///    nothing on this phone naming them.
/// 5. The server is still on the account this setup's key opens, and is
///    not being deleted (a fresh list, S1; `E_STALE`).
/// 6. The draft's journal claims the server FIRST
///    ([`crate::provision_journal::append_claim`]), so it is this
///    setup's, never deletable, even if the app dies on the next line.
/// 7. Only then is X forgotten, as "Remove from Daal only".
///
/// X's lock is let go on return; the caller goes on with the provision.
fn take_over_relay(
    ctx: &WizardCtx,
    draft: i64,
    x: i64,
    server_id: &str,
    provider: &str,
    token: &str,
    region: &str,
) -> Result<()> {
    let Some(_x_lock) = crate::relay_lock::try_hold(ctx, x) else {
        return Err(coded(E_BUSY, format!("relay {x} is changing now; nothing was run")));
    };
    if crate::provision_journal::is_locked(&crate::provision_journal::journal_path(&ctx.journal_dir, x)) {
        return Err(coded(
            E_SETUP_RUNNING,
            format!("a setup is still running for relay {x}; nothing was run"),
        ));
    }
    let xrow = match ctx.db.get(x) {
        Ok(r) => r,
        Err(DbError::NotFound(_)) => {
            return Err(coded(E_STALE, format!("relay {x} is no longer on this phone; nothing was run")))
        }
        Err(e) => return Err(WizardError::Db(e)),
    };
    let xsid = serde_json::from_str::<serde_json::Value>(&xrow.operator_record_json)
        .ok()
        .and_then(|v| v.get("server_id").and_then(|s| s.as_str()).map(|s| s.trim().to_string()))
        .unwrap_or_default();
    if xrow.status != "provisioned"
        || xsid != server_id
        || !crate::servers::row_provider(&xrow).eq_ignore_ascii_case(provider)
    {
        return Err(coded(
            E_STALE,
            format!("relay {x} does not run on server {server_id} as it did; nothing was run"),
        ));
    }
    if relay_has_extras(ctx, x)? {
        return Err(coded(
            E_HAS_EXTRAS,
            format!("relay {x} holds more than its server; nothing was run"),
        ));
    }
    let listed = ctx
        .cli
        .run_list_servers(provider, token)
        .map_err(|e| WizardError::Pricing(format!("could not read the servers again: {e}; nothing was run")))?;
    match listed.iter().find(|s| s.id.trim() == server_id) {
        Some(s) if s.status != "deleting" => {}
        _ => {
            return Err(coded(
                E_STALE,
                format!("server {server_id} is not on this account any more; nothing was run"),
            ))
        }
    }
    crate::provision_journal::append_claim(&ctx.journal_dir, draft, provider, region, server_id, (ctx.clock)())
        .map_err(|e| WizardError::Pricing(format!("write the setup journal: {e}; nothing was run")))?;
    forget_relay_locally(ctx, x)?;
    crate::servers::forget_check(ctx);
    Ok(())
}

/// `provision_cancel`: the build screen's Cancel. Asks the running
/// `provision` child for this relay to stop; it then rolls back the
/// server and firewall it created (the run always passes
/// `--rollback-on-failure`) and reports what it removed on its progress
/// stream before `provision_run` returns its error. Harmless when no
/// build is running: `provision_run` clears a stale request first.
pub fn provision_cancel(ctx: &WizardCtx, operator_id: i64) -> Result<()> {
    std::fs::create_dir_all(&ctx.journal_dir)
        .map_err(|e| WizardError::Subprocess(format!("cancel the setup: {e}")))?;
    std::fs::write(
        crate::provision_journal::cancel_path(&ctx.journal_dir, operator_id),
        b"cancel\n",
    )
    .map_err(|e| WizardError::Subprocess(format!("cancel the setup: {e}")))?;
    Ok(())
}

/// Map a `provision` failure onto the error contract.
///
/// Not `map_rotation_err`: exit 3 means "this hosting company cannot
/// resume" here, not "the relay is too old".
pub(crate) fn map_provision_err(
    e: crate::cli_bridge::BridgeError,
    last_error: Option<&ProgressEvent>,
) -> WizardError {
    let code_of = |ev: &ProgressEvent, k: &str| -> String {
        match ev.extra.get(k) {
            Some(serde_json::Value::String(s)) => s.clone(),
            Some(serde_json::Value::Number(n)) => n.to_string(),
            _ => String::new(),
        }
    };
    let ev_code = last_error.map(|ev| code_of(ev, "code")).unwrap_or_default();
    if let crate::cli_bridge::BridgeError::SubprocessFailed { rc, stderr } = &e {
        match *rc {
            4 => {
                let sid = last_error.map(|ev| code_of(ev, "server_id")).unwrap_or_default();
                return coded(
                    E_SERVER_EXISTS,
                    format!("{sid} a server for this relay already exists; nothing new was rented"),
                );
            }
            3 => {
                return coded(
                    E_NOT_SUPPORTED,
                    format!("this hosting company cannot finish a setup on an existing server: {}", stderr.trim()),
                )
            }
            5 if ev_code == "journal_busy" || stderr.contains("journal_busy") => {
                return coded(
                    E_SETUP_RUNNING,
                    "a setup is still running for this relay; wait a minute, then check again",
                )
            }
            _ => {}
        }
    }
    map_deploy_err(e)
}

fn persist_mgmt_plane_if_present(
    ctx: &WizardCtx,
    operator_id: i64,
    operator_json: &str,
) -> Result<()> {
    let parsed: serde_json::Value =
        serde_json::from_str(operator_json).map_err(StagingError::from)?;
    let port = parsed
        .get("mgmt_port")
        .and_then(|v| v.as_i64())
        .unwrap_or_default();
    let fp = parsed
        .get("mgmt_tls_fingerprint")
        .and_then(|v| v.as_str())
        .unwrap_or_default();
    if port == 0 && fp.is_empty() {
        return Ok(());
    }
    if port == 0 || fp.is_empty() {
        return Err(WizardError::Pricing(
            "daal-deploy returned partial mgmt-plane fields".into(),
        ));
    }
    ctx.db.record_mgmt_plane(operator_id, port, fp)?;
    Ok(())
}

/// `sign_relaypack`: call `daal-deploy bind-and-sign` for an
/// operator whose status is `provisioned`. By default the root
/// publisher key is read from device custody and piped via stdin.
/// After FRP-7.5, if the operator has an active sub-key row, the
/// active sub-key private key is read from its 0o600 artefact path
/// and paired with its cert path so the emitted bundle is
/// spec_version=4 / sub-key-signed. In both cases the signing bytes
/// are zeroized immediately after the subprocess exits.
///
/// On success the wizard records the .sbp's sha256 + relay_pack_id
/// on the operator row (V002 columns) and returns the BindResult
/// summary so the Tauri shim can populate Screen 5/6.
///
/// # What it signs FROM
///
/// Every route in the pack is committed to a signed endpoint, and the
/// relay's half of that commitment — its keys, its cover host — is not
/// reliably in the stored record: it is there only where a provider
/// adapter read it over SSH, and the shadowsocks key is never there.
/// So the relay is ASKED, here, before the signature
/// (`relay_identity::stage_for_signing`). This is the fix for the
/// finding that the app could not sign at all on one provider and
/// dropped a route on the other; it also means this function now needs
/// the publisher's address on file (the ask opens a firewall window),
/// which the provision step that precedes it already required.
pub fn sign_relaypack(
    ctx: &WizardCtx,
    operator_id: i64,
    phase: &str,
    output_dir: &std::path::Path,
    publisher_name: &str,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<BindResult> {
    sign_relaypack_with(
        ctx,
        operator_id,
        phase,
        output_dir,
        publisher_name,
        crate::relay_identity::Freshness::Fresh,
        on_progress,
    )
}

/// The publisher name a relay's pack is signed with: the relay's own
/// name, or `None` for a relay without one (the caller's default then
/// stands). `relay_identity::heal_after_reply` compares the signed pack
/// against this before each person's file.
pub(crate) fn relay_publisher_name(row: &crate::operator_db::OperatorRow) -> Option<String> {
    let name = row.nickname.trim();
    (!name.is_empty()).then(|| name.to_string())
}

/// [`sign_relaypack`] with a say in how current the relay's identity
/// must be. Only the address swap passes `AllowCached`; see
/// [`crate::relay_identity::Freshness`].
pub fn sign_relaypack_with(
    ctx: &WizardCtx,
    operator_id: i64,
    phase: &str,
    output_dir: &std::path::Path,
    publisher_name: &str,
    identity_freshness: crate::relay_identity::Freshness,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<BindResult> {
    // A new signing changes what every document names: never in the
    // middle of a move or a send (reviews S-1, H3-RACE).
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    // Ask the relay who it is BEFORE any key material is read: this is
    // the step that can fail for reasons the operator can fix (their
    // address changed, the relay is unreachable), and failing it with
    // the signing key already decrypted in memory would be backwards.
    let identity_path =
        crate::relay_identity::stage_for_signing(ctx, operator_id, identity_freshness)?;

    let row = ctx.db.get(operator_id)?;
    // The id this pack replaces, kept BEFORE the helper runs and before
    // the row forgets it: the next document must supersede it, or phones
    // holding the outgoing pack refuse that document (§6.1). The history
    // table alone misses it on a first move and after every re-sign. A
    // list that cannot be read or written stops the signing here, before
    // any key is read: once the row names the new id nothing else would
    // hold the outgoing one (review W1B-CUST-2).
    if let Err(e) = crate::freshness::remember_outgoing_pack_id(
        ctx,
        operator_id,
        row.signed_sbp_relay_pack_id.as_deref().unwrap_or(""),
    ) {
        if let Some(p) = identity_path.as_ref() {
            let _ = std::fs::remove_file(p);
        }
        return Err(e);
    }
    // The name the pinned ways send in their hello (NAME-HELLO), read
    // after the relay was asked, so a site name it stated is in the
    // record. Every file made from this pack passes the same value.
    let hello_name = match ctx.db.hello_name(operator_id) {
        Ok(on) => crate::hello_name::hello_name_from(&row.operator_record_json, on),
        Err(e) => {
            if let Some(p) = identity_path.as_ref() {
                let _ = std::fs::remove_file(p);
            }
            return Err(e.into());
        }
    };
    // The name the family sees on this file is the relay's own name
    // (owner, 2026-11-22: "make it simple"). A relay without one keeps
    // what the caller passed, the old default.
    let relay_name = relay_publisher_name(&row);
    let publisher_name: &str = relay_name.as_deref().unwrap_or(publisher_name);
    // Network test: a relay with a live report key is the Test relay,
    // and every route of its pack carries the address (`_report_to`).
    let report_to = crate::report_key::report_to_for_signing(ctx, operator_id)?;
    // Field test (specs/field-test-v1.md §1.3, §1.4): a relay with an
    // active test phone carries the gate on EVERY signature, whatever
    // caused it — a signature without it would turn every tester off.
    // A 0600 temp file, removed when `field_test_gate` drops.
    let field_test_gate = match crate::fieldtest_testers::gate_for_signing(ctx, operator_id) {
        Ok(g) => g,
        Err(e) => {
            if let Some(p) = identity_path.as_ref() {
                let _ = std::fs::remove_file(p);
            }
            return Err(e);
        }
    };

    let active_subkey = ctx.db.active_subkey(operator_id)?;
    let subkey_cert_path = active_subkey
        .as_ref()
        .map(|row| PathBuf::from(row.subkey_cert_path.clone()));

    let mut priv_buf = if let Some(subkey) = active_subkey {
        // See the TODO(custody) in subkey_rotate: the sub-key priv is
        // a plaintext 0o600 file whose path we stored. Reading it back
        // is all the "custody" this branch has.
        let bytes = std::fs::read(&subkey.subkey_priv_path).map_err(|e| {
            WizardError::Pricing(format!(
                "read active sub-key priv {}: {e}",
                subkey.subkey_priv_path
            ))
        })?;
        Zeroizing::new(bytes)
    } else {
        custody_get(ctx, &row.publisher_priv_keystore_alias)?
    };

    // Stage the OperatorRecord JSON for the subprocess, in a file of its
    // own. A health check holds no lock, and with a shared name it could
    // write the record it read before a move over this one, so the pack
    // would be signed with the old address (review LOCK-REV5-1).
    let record_path =
        crate::recipient_book::write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    std::fs::create_dir_all(output_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir output: {e}")))?;
    let output_path = output_dir.join(format!("{operator_id}.sbp"));

    let now = (ctx.clock)();
    let mirrors = crate::freshness::mirror_args(ctx, operator_id)?;
    let res = ctx
        .cli
        .run_bind_and_sign(
            BindAndSignArgs {
                operator_record_path: &record_path,
                output_path: &output_path,
                phase,
                now_unix: now,
                // FILE-LIFE (specs/update-ladder-v2.md §6.2): the pack,
                // its routes and its mirror set live 180 days from the
                // signing. A person's file has no date of its own.
                expiry_days: 180,
                publisher_name,
                subkey_cert_path: subkey_cert_path.as_deref(),
                // Wave 3 Step 8. Empty unless the configured kinds
                // meet the floor (MIN_MIRRORS distinct providers, or
                // the Google channel alone): see
                // freshness::mirror_args for why one is worse than
                // none.
                freshness_mirrors: &mirrors,
                relay_identity_path: identity_path.as_deref(),
                report_to: report_to.as_deref(),
                hello_name: hello_name.as_deref(),
                field_test_gate_path: field_test_gate.as_ref().map(|g| g.path()),
            },
            priv_buf.as_slice(),
            on_progress,
        );
    drop(field_test_gate);
    // Wipe priv-buf and the staged files immediately — on the failure
    // path too.
    priv_buf.zeroize();
    let _ = std::fs::remove_file(&record_path);
    if let Some(p) = identity_path.as_ref() {
        let _ = std::fs::remove_file(p);
    }
    let res = res.map_err(|e| {
        // A helper from before the network test: it cannot sign the
        // Test relay's pack, and saying so beats its flag error.
        if report_to.is_some() && crate::cli_bridge::flag_not_defined(&e, "report-to") {
            return coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot sign a test relay",
            );
        }
        // A helper from before the field test cannot carry the gate;
        // signing without it would turn the relay's test phones off.
        if crate::cli_bridge::flag_not_defined(&e, "field-test-gate-file") {
            return coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot sign a relay with test phones",
            );
        }
        // Likewise a helper from before the hello switch. Signing the
        // address instead would quietly undo the publisher's choice.
        if hello_name.is_some() && crate::cli_bridge::flag_not_defined(&e, "hello-name") {
            return coded(
                E_DEPLOY_TOO_OLD,
                "the setup helper bundled with this app cannot sign a relay's site name",
            );
        }
        // A signing failure is the helper's, not pricing's: labelled
        // `subprocess:` so the text says what failed (it used to read
        // "pricing: … bind-and-sign: …").
        WizardError::Subprocess(e.to_string())
    })?;

    ctx.db
        .record_signed_sbp(operator_id, &res.sbp_sha256, &res.relay_pack_id, now)?;
    // What this pack commits the relay to. Every later reply from the
    // relay is compared against it, and a difference signs again.
    crate::relay_identity::record_committed(ctx, operator_id, &res, now)?;
    // Stamp what actually went INTO this pack, not what is configured.
    // The distinction is the whole point: a publisher who adds mirrors
    // tomorrow has not repaired the bundle somebody imported today, and
    // the relay screen must keep saying so until a fresh pack is signed
    // and delivered.
    let mirrors_json = serde_json::to_string(&mirrors).unwrap_or_else(|_| "[]".into());
    ctx.db
        .set_freshness_mirrors_in_pack(operator_id, &mirrors_json)?;
    Ok(res)
}

/// `qr_render`: call `daal-deploy qr-fountain` and stream frames
/// to `on_frame`. The stream stops when `on_frame` returns false
/// or `max_frames` frames have been emitted.
///
/// The wizard frontend drives the FPS by buffering frames and
/// pulling them from the buffer on its render tick.
///
/// `artifact` names WHICH of a relay's two `.sbp` files goes on the
/// screen, and it is not a nicety. This function used to hard-code
/// `<id>.sbp` — the raw signed bundle, the one `list_artifacts` labels
/// "not connectable — internal build artifact" because it carries no
/// credentials. Every frame of that stream is a perfectly transmitted
/// file the receiver cannot connect with. The connectable file is
/// `<id>.shared.sbp`, which `produce_shared_sbp` writes, so the caller
/// now has to say which one it means and an unknown name is refused
/// rather than defaulted.
///
///   * `"shared"` — `<id>.shared.sbp`, the everyone pack. What the QR
///     screen sends.
///   * `"raw"`    — `<id>.sbp`, the unsigned-credential build artifact.
///     Kept for diagnostics; it will not connect anyone.
/// Resolve which artifact on disk an operator-facing action means.
///
/// Convention: `sign_relaypack` writes `<id>.sbp` and
/// `produce_shared_sbp` writes `<id>.shared.sbp`, both into
/// `staging_dir`. `artifact` is required rather than defaulted, because
/// the two files differ in exactly the way that matters: the shared one
/// is CONNECTABLE (it carries credentials), the raw one is not. Handing
/// out the wrong one either leaks credentials or ships a pack that
/// cannot connect, and neither failure is visible at the call site.
///
/// Shared by `qr_render` and `copy_pasteable` so the two offline send
/// paths can never disagree about which bytes they are sending.
fn artifact_sbp_path(
    ctx: &WizardCtx,
    operator_id: i64,
    artifact: &str,
    caller: &str,
) -> Result<std::path::PathBuf> {
    // `recipient:<id>` is ONE person's sealed file. It only opens on
    // that person's phone, so showing it as a QR code or copying it as
    // text hands out nothing anyone else can use — but a revoked person
    // is never handed a file again.
    if let Some(id) = artifact.strip_prefix("recipient:") {
        let rid: i64 = id.trim().parse().map_err(|_| {
            WizardError::Validation(format!("{caller}: not a person id: {id:?}"))
        })?;
        let r = ctx
            .db
            .get_recipient(operator_id, rid)?
            .ok_or_else(|| WizardError::Validation(format!("{caller}: no such person on this relay")))?;
        if r.revoked_at_unix != 0 {
            return Err(WizardError::Validation(format!(
                "{caller}: this person was removed, so no file is handed out for them"
            )));
        }
        let p = ctx.staging_dir.join(format!("{operator_id}.{}.sbpx", r.name));
        if !p.exists() {
            return Err(coded(
                E_FILE_MISSING,
                "this person's file is not on this phone; make it again first",
            ));
        }
        return Ok(p);
    }
    let sbp_path = match artifact {
        "shared" => ctx.staging_dir.join(format!("{operator_id}.shared.sbp")),
        "raw" => ctx.staging_dir.join(format!("{operator_id}.sbp")),
        other => {
            return Err(WizardError::Pricing(format!(
                "{caller}: unknown artifact {other:?} (want \"shared\", \"raw\" or \"recipient:<id>\")"
            )))
        }
    };
    if !sbp_path.exists() {
        return Err(WizardError::Pricing(format!(
            "missing SBP file: {}",
            sbp_path.display()
        )));
    }
    Ok(sbp_path)
}

/// `copy_pasteable` renders a signed artifact as base64 text a human can
/// paste into a chat message.
///
/// This is the SENDING half of the base64-paste lane. Until it landed,
/// `recipient_paste::encode_pasteable` had no non-test caller anywhere:
/// the recipient app could eat a pasted bundle, but no Daal app could
/// produce one. The publisher's only offline options were a QR (needs
/// both people in the same room) or a file (banned on the messenger
/// this lane exists to survive), so the paste could only be generated by
/// someone who opened a terminal and ran `base64 -w0`.
///
/// The bytes are read from the same artifact `qr_render` would send, so
/// "show as QR" and "copy as text" cannot drift apart.
pub fn copy_pasteable(ctx: &WizardCtx, operator_id: i64, artifact: &str) -> Result<String> {
    let row = ctx.db.get(operator_id)?;
    if row.signed_sbp_sha256.is_none() {
        return Err(WizardError::Pricing(
            "no signed SBP for this operator (run sign_relaypack first)".into(),
        ));
    }
    let sbp_path = artifact_sbp_path(ctx, operator_id, artifact, "copy_pasteable")?;
    let bytes = std::fs::read(&sbp_path).map_err(|e| {
        WizardError::Pricing(format!("reading {}: {e}", sbp_path.display()))
    })?;
    Ok(crate::recipient_paste::encode_pasteable(&bytes))
}

pub fn qr_render(
    ctx: &WizardCtx,
    operator_id: i64,
    artifact: &str,
    block_size: u32,
    max_frames: u32,
    seed: i64,
    on_frame: &mut dyn FnMut(FountainFrame) -> bool,
) -> Result<()> {
    let row = ctx.db.get(operator_id)?;
    if row.signed_sbp_sha256.is_none() {
        return Err(WizardError::Pricing(
            "no signed SBP for this operator (run sign_relaypack first)".into(),
        ));
    }
    let sbp_path = artifact_sbp_path(ctx, operator_id, artifact, "qr_render")?;
    ctx.cli
        .run_qr_fountain(&sbp_path, block_size, max_frames, seed, on_frame)
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    Ok(())
}

// ---- FRP-7 rotation surface --------------------------------------

/// `RotateRecommendInput` selects between the Explanation-driven
/// path (the recipient pasted their diagnostics JSON) and the
/// FRP-only context path. Exactly one variant is honoured per call.
#[derive(Debug, Clone)]
pub enum RotateRecommendInput {
    /// Recipient supplied a parsed FRP-3 Explanation as JSON.
    Explanation(String),
    /// FRP supplied failure classifications + signals + a leak hint.
    Context(crate::cli_bridge::RotateContext),
}

/// `rotate_recommend` calls the Go rotation recommender via the
/// daal-deploy CLI and returns the resulting recommendation.
pub fn rotate_recommend(
    ctx: &WizardCtx,
    operator_id: i64,
    input: RotateRecommendInput,
) -> Result<crate::cli_bridge::RotationRecommendation> {
    let row = ctx.db.get(operator_id)?;
    // Stage the OperatorRecord JSON so the CLI subprocess can read it.
    // This holds no relay lock, so it gets a file of its own and never
    // writes over a locked change's file (review LOCK-REV5-1).
    let record_path =
        crate::recipient_book::write_record_staging(ctx, operator_id, &row.operator_record_json)?;

    let res = match &input {
        RotateRecommendInput::Explanation(json) => {
            ctx.cli
                .run_rotate_recommend(crate::cli_bridge::RotateRecommendArgs {
                    record_path: &record_path,
                    explanation_json: Some(json),
                    context: None,
                })
        }
        RotateRecommendInput::Context(c) => {
            ctx.cli
                .run_rotate_recommend(crate::cli_bridge::RotateRecommendArgs {
                    record_path: &record_path,
                    explanation_json: None,
                    context: Some(c.clone()),
                })
        }
    }
    .map_err(|e| WizardError::Pricing(e.to_string()))?;

    // Erase the staged record JSON; it contains no secrets but
    // we keep the staging dir minimal between operations.
    let _ = std::fs::remove_file(&record_path);
    Ok(res)
}

/// `RotateExecuteInput` carries the level-specific parameters the
/// wizard collects in the RotateModal confirmation step.
#[derive(Debug, Clone, Default)]
pub struct RotateExecuteInput {
    pub level: String,
    pub reason: String,
    /// Helper machine public IP. Required when the selected
    /// rotation level recreates the VPS and therefore re-runs
    /// cloud-init firewall allowlisting.
    pub helper_ip: Option<String>,
    /// L3 only: floating-IP id to attach.
    pub new_floating_ip_id: Option<String>,
    /// L1 only.
    pub regen_credentials: bool,
    /// L2 only.
    pub new_sni: Option<String>,
    /// L2 only.
    pub new_ws_path: Option<String>,
    /// L4/L5/L6: new toolbox profile slug.
    pub new_toolbox_profile: Option<String>,
    /// L4 only: the region to rebuild into.
    ///
    /// Without this field L4 was byte-identical to L1. The rebuild
    /// passed `region: &rec.region` — the region the relay is already
    /// in — so "move to a different datacenter", the rung whose entire
    /// content is moving the relay's network neighbourhood, produced a
    /// new box in the same datacenter, in the same AS, one address
    /// along. An operator who ran L4 because a whole prefix was
    /// blocked got a new address inside that prefix.
    ///
    /// Empty keeps the current region, which makes L4 an L1 again —
    /// so the caller must supply it for a real L4, and rotate_execute
    /// refuses an L4 without it rather than silently doing nothing.
    pub new_region: Option<String>,
    /// L5 only: the cloud provider to rebuild onto.
    ///
    /// Same story as new_region, one level up: L5 reused
    /// `rec.provider`, so "move to a different provider" rebuilt on
    /// the same one. When the reason to rotate is that the provider's
    /// whole AS is graylisted — which is the case Daal's four
    /// transports share — staying on it is not a rotation.
    ///
    /// Changing provider also changes what a region code MEANS
    /// ("fra" is a Vultr and a Stark region; Hetzner has no such
    /// code), so an L5 that does not also carry new_region is
    /// rejected: silently handing a Hetzner region code to Vultr is a
    /// provision failure at best and a box in an unintended country at
    /// worst.
    pub new_provider: Option<String>,
    /// L5 only: the API credential for the provider being rebuilt ONTO.
    ///
    /// THE SEAM THAT MADE L5 A RELAY-KILLER. An operator row holds
    /// exactly ONE cloud credential (`operators.cloud_token_keystore_alias`,
    /// one column, re-sealed in place by `store_cloud_token`), and it
    /// belongs to the provider the relay is currently on. The rebuild
    /// arm ran BOTH legs on that one token: `reprovision` (delete, on
    /// the OLD provider — valid) and then `provision` (create, on the
    /// NEW provider — a Hetzner token presented to Vultr). So a live
    /// L5 deleted the relay, was refused 401 by the provider it was
    /// moving to, and left the operator with no relay, every
    /// distributed pack dead, and nothing to roll back to: the box the
    /// unwind would restore no longer exists. The rung could not
    /// succeed, only destroy.
    ///
    /// It needs its own field because L5 is the one rotation that
    /// requires two credentials LIVE AT THE SAME MOMENT — one to
    /// delete on the old provider, one to create on the new — so
    /// swapping the stored token beforehand does not help: then the
    /// delete fails instead and the old box bills forever. Nothing
    /// below this line can be defaulted from the record.
    ///
    /// Refused when absent, BEFORE the provider is touched.
    pub new_provider_token: Option<String>,
    /// L5 only: the server type to rebuild onto, in the NEW provider's
    /// vocabulary.
    ///
    /// Exactly the argument the code already makes for `new_region`
    /// one field up, and it applies unchanged: server types are
    /// provider-scoped. "cx22" is Hetzner's; Vultr sells "vc2-1c-1gb".
    /// The arm carried `rec.server_type` across untouched, so even
    /// with a valid credential an L5 asked Vultr to build a plan id
    /// that does not exist there — after the old box was already
    /// deleted.
    pub new_server_type: Option<String>,
    /// FRP-9 L7/L8/L9 (cdn_fronted modes): the cdn_fronts row to
    /// rotate. The wizard CDN screen surfaces this via
    /// list_cdn_fronts; one row per front.
    pub cdn_front_id: Option<i64>,
    /// FRP-9 L7 only: Cloudflare account ID hosting the rewrite
    /// worker. (Zone ID is read off the cdn_fronts row.)
    pub cdn_account_id: Option<String>,
    /// FRP-9 L7 only: optional new public path; empty lets the
    /// CLI generate `/r/<hex>`.
    pub cdn_new_public_path: Option<String>,
    /// FRP-9 L8 only: new hostname (apex must be a zone the FRP's
    /// Cloudflare token controls).
    pub cdn_new_hostname: Option<String>,
    /// FRP-9 L8/L9: new origin IPv4 (L8 attaches to the new
    /// hostname; L9 re-points the existing one).
    pub cdn_new_origin_ipv4: Option<String>,
    /// FRP-9 L8/L9: optional new origin IPv6.
    pub cdn_new_origin_ipv6: Option<String>,
    /// FRP-9 L7/L8 only: publisher-controlled HTTPS URL where the
    /// re-signed SBP will be hosted. Required for publish-
    /// freshness; the freshness JSON document points recipients
    /// at this URL. Empty on L9 (no re-publish).
    pub freshness_signed_sbp_url: Option<String>,
}

/// `RotateExecuteOutput` is returned to the wizard once the
/// rotation transaction commits. The wizard renders the fresh
/// fingerprint + SBP path on the modal's success state.
#[derive(Debug, Clone, Serialize)]
pub struct RotateExecuteOutput {
    pub level: String,
    pub signed_sbp_id: i64,
    pub bind_result: crate::cli_bridge::BindResult,
    pub signed_at_unix: i64,
    /// Non-fatal facts the operator has to hear, chiefly about money
    /// and about what is still true after a "successful" rotation.
    ///
    /// The L3 copy says the old address no longer serves. That is only
    /// true once the previous floating IP has been released, which
    /// happens after the history row commits and can fail on its own —
    /// so when it does, it is said here rather than swallowed. A
    /// warning cannot fail the rotation: the pack is signed and
    /// committed, and undoing that to tidy up a billing resource would
    /// be the wrong trade.
    #[serde(default)]
    pub warnings: Vec<String>,
    /// The address the relay just moved OFF, when Daal knows it keeps
    /// answering afterwards. `None` means it was released and is gone.
    ///
    /// This exists because the success copy used to assert "the old one
    /// no longer serves" unconditionally, and on the FIRST L3 that is
    /// false: a relay that has never had a floating IP is moving off the
    /// server's own primary address, which the provider will not let
    /// anyone release. The release leg below is gated on a prior
    /// floating IP existing, so on that path nothing is even attempted.
    ///
    /// Measured on real hardware 2026-08-18: after a first L3, both
    /// 91.98.92.73 (primary) and 88.198.109.35 (the new floating IP)
    /// answered TLS on 443. Getting this wrong is not cosmetic — an
    /// operator rotates BECAUSE an address was blocked, and telling them
    /// the burned address is dead when it is still reachable is the
    /// dangerous direction to be wrong in.
    #[serde(default)]
    pub prior_address_still_serves: Option<String>,
    /// A stable code for each entry of `warnings`, at the same index;
    /// '' where the wizard has none (text from the helper or the
    /// provider). The screen shows a known code in the person's
    /// language and an unknown one as the text (lead decision L7). The
    /// codes are listed in build/finish/wave-1b/shapes.md.
    #[serde(default)]
    pub warning_codes: Vec<String>,
    /// The reason word of each warning, at the same index ('' for
    /// none): a helper code word, a sign code, or a floating-IP id.
    #[serde(default)]
    pub warning_reasons: Vec<String>,
    /// What happened to the relay's GitHub note in this rotation, from
    /// the write itself: `written` (the note carries the document for
    /// the new pack), `unconfirmed` (the write failed in a way that may
    /// still have published it), `not_written`, `not_signed` (no
    /// document for the new pack was signed). '' when the relay has no
    /// GitHub note switch on, or the rotation published nothing.
    #[serde(default)]
    pub note_outcome: String,
    /// The word behind a `note_outcome` other than `written`: the
    /// write's code word (`network`, `invalid_token`…), the filler
    /// reason, or the sign code. '' otherwise.
    #[serde(default)]
    pub note_reason: String,
    /// The address the relay moved OFF, when Daal kept it because the
    /// update naming the new address is not confirmed out (design-2G
    /// A3). It still answers and bills; the relay's card lists it and
    /// says when it is safe to give back. None when it was given back,
    /// or there was none.
    #[serde(default)]
    pub prior_address_kept: Option<String>,
    /// Why it was kept, the first carrier not confirmed:
    /// `note_unconfirmed`, `note_not_written`, `note_not_signed`,
    /// `note_no_pack` (written, without the pack inside),
    /// `note_people_need_files` (written with the pack inside, and some
    /// people cannot open the note), `pack_not_seen` (only the file at
    /// the download address is missing), `mirrors_unconfirmed`; '' when
    /// not kept. No screen reads the last two words apart.
    #[serde(default)]
    pub prior_address_kept_why: String,
}

/// A rotation's warnings: the English text older screens show, and
/// beside it a stable code and a reason word (lead decision L7).
#[derive(Debug, Default)]
struct Warnings {
    text: Vec<String>,
    code: Vec<String>,
    reason: Vec<String>,
}

impl Warnings {
    fn push(&mut self, code: &str, reason: &str, text: String) {
        self.text.push(text);
        self.code.push(code.to_string());
        self.reason.push(reason.to_string());
    }

    /// Text with no code: the helper's or the provider's own words.
    fn raw(&mut self, text: String) {
        self.push("", "", text);
    }

    fn append(&mut self, other: Warnings) {
        self.text.extend(other.text);
        self.code.extend(other.code);
        self.reason.extend(other.reason);
    }
}

#[derive(Debug, Deserialize)]
struct RotateRecordForProvision {
    #[serde(default)]
    provider: String,
    #[serde(default)]
    region: String,
    #[serde(default)]
    server_type: String,
    #[serde(default)]
    toolbox_profile: String,
    #[serde(default)]
    enabled_families: Vec<String>,
    #[serde(default)]
    publisher_pub_key: String,
    #[serde(default)]
    candidates: Vec<RotateCandidateForProvision>,
    /// The cover host `reprovision` just rotated onto this relay.
    /// Forwarded to `provision` below; without it the rebuild
    /// re-derives the ORIGINAL host and the rotation is undone.
    #[serde(default)]
    cover_sni: String,
}

#[derive(Debug, Deserialize)]
struct RotateCandidateForProvision {
    #[serde(default)]
    family: String,
}

/// Read `floating_ip_id` out of a serialised OperatorRecord.
///
/// Needed on both sides of an L3: before the swap, to know which
/// address the relay is moving OFF (the swap overwrites the field, so
/// nothing downstream can recover it); and after, to know which one it
/// landed on when the CLI reserved it for us and the caller never named
/// an id.
/// The public address a record names.
///
/// Needed for the same reason `record_floating_ip_id` is: an L3
/// replaces the stored record with the swap's output, so the address
/// the relay is moving OFF survives only if it is captured before the
/// swap. The provider release takes an id; the RELAY takes an address,
/// and without one it cannot be told to drop the address the provider
/// is about to hand to somebody else.
fn record_public_ip(record_json: &str) -> String {
    serde_json::from_str::<serde_json::Value>(record_json)
        .ok()
        .and_then(|v| {
            v.get("public_ip")
                .and_then(|f| f.as_str())
                .map(|s| s.to_string())
        })
        .unwrap_or_default()
}

fn record_floating_ip_id(record_json: &str) -> String {
    serde_json::from_str::<serde_json::Value>(record_json)
        .ok()
        .and_then(|v| {
            v.get("floating_ip_id")
                .and_then(|f| f.as_str())
                .map(|s| s.to_string())
        })
        .unwrap_or_default()
}

/// Carry `floating_ip_id` from the pre-rotation record onto a freshly
/// provisioned one.
///
/// EVERY destroy-and-rebuild rung dropped it. `recordFromServer` builds
/// a brand-new OperatorRecord and never sets the field, and
/// `update_record_json` replaces the stored JSON wholesale — so an
/// address reserved by a previous L3 vanished from the record while
/// staying reserved on the account. It then billed forever and
/// `Decommission`'s "still on your bill" warning, which is gated on
/// `rec.FloatingIPID != ""`, could never fire for it. Step 9 is the
/// first code in the repo that mints these, so this is newly reachable.
///
/// The address is NOT re-attached here — the rebuild produced a new
/// server with its own primary address and the record must name what is
/// actually routed to it. Carrying the id forward is what makes the
/// address visible to the release and teardown paths again; the
/// operator is told in the same breath.
fn carry_floating_ip_forward(
    provisioned: &str,
    prior_fip_id: &str,
    same_provider: bool,
    same_region: bool,
) -> (String, Option<String>) {
    if prior_fip_id.is_empty() {
        return (provisioned.to_string(), None);
    }
    if !same_provider {
        // An L5 moved the relay to a different cloud. A Hetzner
        // floating-IP id is meaningless on Vultr, and writing it onto
        // the new record would point every release and teardown path at
        // an id that provider has never heard of. The address is still
        // reserved on the OLD account, so the only honest thing left is
        // to name it.
        return (
            provisioned.to_string(),
            Some(format!(
                "the reserved address (floating IP {prior_fip_id}) is on the PREVIOUS provider and cannot follow the relay across clouds — it is still reserved and still billing there, and Daal can no longer see it. Release it in that provider's console"
            )),
        );
    }
    let Ok(mut v) = serde_json::from_str::<serde_json::Value>(provisioned) else {
        return (provisioned.to_string(), None);
    };
    if v.get("floating_ip_id").and_then(|f| f.as_str()).unwrap_or("") == prior_fip_id {
        return (provisioned.to_string(), None);
    }
    if let Some(obj) = v.as_object_mut() {
        obj.insert(
            "floating_ip_id".into(),
            serde_json::Value::String(prior_fip_id.to_string()),
        );
    }
    // AN ADDRESS CANNOT ALWAYS FOLLOW THE RELAY, and advising a swap
    // that the provider will refuse is worse than advising nothing: the
    // operator follows it, gets a provider error, and the address keeps
    // billing while they conclude the app is broken.
    //
    // A reserved address is created with a HOME LOCATION — Hetzner
    // `HomeLocation: rec.Region` (floating_ip.go), Vultr `Region:
    // rec.Region` (reserved_ip.go) — and cannot be attached to a server
    // outside it. An L4 across regions is exactly the move the rebuild
    // sheet calls the stronger one, so this is the common case for the
    // rung, not an edge of it.
    let warning = if same_region {
        format!(
            "the reserved address (floating IP {prior_fip_id}) is not attached to the rebuilt relay and is still reserved and still billing — re-attach it with an address swap, or release it"
        )
    } else {
        format!(
            "the reserved address (floating IP {prior_fip_id}) is still reserved and still billing, and it CANNOT be moved to the rebuilt relay: a reserved address is tied to the location it was created in, and this rebuild put the relay somewhere else. An address swap would be refused by your provider. Release it, or reserve a fresh one in the new location"
        )
    };
    match serde_json::to_string(&v) {
        Ok(body) => (body, Some(warning)),
        Err(_) => (provisioned.to_string(), None),
    }
}

/// Carry the `standby` object (add-on 1) from the pre-rotation record
/// onto a freshly provisioned one, as [`carry_floating_ip_forward`] does
/// for the primary Floating IP.
///
/// Every destroy-and-rebuild rung builds a brand-new record without it,
/// while the Floating IP stays on the account and keeps billing. A record
/// that has lost it is a standby nothing can release (removal and relay
/// delete read it from the record), and packs signed from it lose
/// `_standby`: a key sent later then matches nothing, and the salt —
/// chosen once for the standby's life — is gone with it.
///
/// It is NOT attached to the new server (the delete unassigned it) and
/// the new box has not bound it, so the warning always says so: in open
/// mode recipients would reach nothing there until it is attached again.
/// Across providers it cannot follow (a Hetzner id means nothing to
/// another cloud) and is reported, not carried.
fn carry_standby_forward(
    provisioned: &str,
    prior_record_json: &str,
    same_provider: bool,
    same_region: bool,
) -> (String, Option<String>) {
    let prior = serde_json::from_str::<serde_json::Value>(prior_record_json)
        .ok()
        .and_then(|v| v.get("standby").cloned())
        .filter(|s| s.is_object());
    let Some(prior) = prior else {
        return (provisioned.to_string(), None);
    };
    let fip = prior
        .get("floating_ip_id")
        .and_then(|f| f.as_str())
        .unwrap_or("")
        .to_string();
    if !same_provider {
        return (
            provisioned.to_string(),
            Some(format!(
                "the standby address (floating IP {fip}) is on the PREVIOUS provider and cannot follow the relay across clouds — it is still reserved and still billing there, and Daal can no longer see it. Release it in that provider's console"
            )),
        );
    }
    let Ok(mut v) = serde_json::from_str::<serde_json::Value>(provisioned) else {
        return (provisioned.to_string(), None);
    };
    if v.get("standby") == Some(&prior) {
        return (provisioned.to_string(), None);
    }
    if let Some(obj) = v.as_object_mut() {
        obj.insert("standby".into(), prior);
    }
    let warning = if same_region {
        format!(
            "the standby address (floating IP {fip}) is not attached to the rebuilt relay: it is still reserved and still billing, and nobody can switch to it until it is attached again. Remove the standby and rent a new one"
        )
    } else {
        format!(
            "the standby address (floating IP {fip}) is still reserved and still billing, and it CANNOT be moved to the rebuilt relay: it is tied to the location it was rented in. Remove the standby, and rent a new one in the new location"
        )
    };
    match serde_json::to_string(&v) {
        Ok(body) => (body, Some(warning)),
        Err(_) => (provisioned.to_string(), None),
    }
}

fn trimmed_opt(value: Option<&String>) -> Option<&str> {
    value.map(|s| s.trim()).filter(|s| !s.is_empty())
}

fn require_rotate_param(value: Option<&String>, label: &str) -> Result<String> {
    trimmed_opt(value)
        .map(|s| s.to_string())
        .ok_or_else(|| WizardError::Pricing(format!("rotation requires {label}")))
}

fn rotation_families(rec: &RotateRecordForProvision) -> Vec<String> {
    if !rec.enabled_families.is_empty() {
        return rec.enabled_families.clone();
    }
    let mut out = Vec::new();
    for c in &rec.candidates {
        if c.family.is_empty() || out.iter().any(|v| v == &c.family) {
            continue;
        }
        out.push(c.family.clone());
    }
    out
}

/// The V1.5 wall-clock budget for the L3 floating-IP fast path.
///
/// Pinned to `publisher/deploy/rotation.L3FastPathBudget`. The soak
/// rig's `v1-5-l3-fast-path` scenario asserts the same number, so
/// changing it here alone would put two green suites on opposite sides
/// of one promise.
///
/// WHAT THE 15 SECONDS NOW HAS TO COVER. Before Wave 3c the measured
/// subprocess was reserve → attach → record readback → TCP probe. It is
/// now, inside ONE ephemeral firewall window (a provider
/// read-modify-write of the rules to open it, the blocking removal in a
/// defer to close it), a locate of the relay (the in-use address first,
/// its other addresses when it does not answer) → capability probe
/// (`GET /health`) → reserve → attach → readback → bind (its own
/// capability re-check and a `POST /bind-address` whose handler
/// configures the address and writes its persistence) → reachability
/// probe; then the re-sign. Until wave 8 the bind had a second window
/// and each window waited out a dead in-use address twice, which ran
/// over this budget on the relay-v1.7.1 walk (F19-SWAP-OVER-BUDGET; the
/// time table is at the top of `publisher/deploy/mgmt/address_flow.go`).
/// The number was not
/// moved for it: it is a product promise pinned in three places and the
/// spec supplement, and a "fast path" that quietly grew to 30 seconds
/// would be an outage the operator was not warned about. What changed
/// instead is the overrun MESSAGE, which now names the address left
/// attached and billing — see the check below, and the note in
/// `docs/backlog-post-45.md` about measuring the real cost against
/// hardware before anyone reasons about this number again.
const L3_FAST_PATH_BUDGET: std::time::Duration = std::time::Duration::from_secs(15);

/// The most addresses a relay binds besides its server's own: the same
/// number as `maxBoundAddresses` in cmd/daal-relay-mgmt and
/// publisher/deploy/mgmt/bind_address.go. The current floating address,
/// the standby and every kept old address count.
const MAX_BOUND_ADDRESSES: usize = 4;

/// Split out from the call site so the budget rule is testable without
/// a 15-second test.
fn l3_budget_exceeded(elapsed: std::time::Duration) -> bool {
    #[cfg(test)]
    if TEST_L3_OVER_BUDGET.with(|c| c.get()) {
        return true;
    }
    elapsed > L3_FAST_PATH_BUDGET
}

#[cfg(test)]
thread_local! {
    /// Tests: the next L3 on this thread is over its budget.
    static TEST_L3_OVER_BUDGET: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
    /// Tests: the rotation's history insert fails on this thread.
    static TEST_FAIL_HISTORY_INSERT: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
}

/// What a completed rotation did to the relay the PREVIOUS pack names.
///
/// This is the single place the ladder's reversibility is decided, and
/// it is decided from what the rung DOES, not from what it is called.
/// Read it next to `OperatorDb::revert_to_previous_sbp`, which enforces
/// the verdict, and docs/decisions/0004-one-rotation-executor.md, which
/// says why the verdict has to be recorded at rotation time rather than
/// worked out later.
///
/// `prior_address_survives_l3` is the one input that is not derivable
/// from the level: on an L3 it is `true` when the relay moved off the
/// server's own PRIMARY address rather than off a floating IP. That
/// address is not releasable — the provider ties it to the server for
/// the server's life — so it keeps answering after the swap, and the
/// superseded pack keeps connecting. `rotate_execute` already computes
/// this for its `prior_address_still_serves` output; this is the same
/// fact, persisted instead of only displayed.
fn prior_pack_fate(level: &str, prior_address_survives_l3: bool, prior_address_kept: bool) -> PriorPackFate {
    match level {
        // THE DESTROY-AND-REBUILD RUNGS. Every one of these runs
        // reprovision + provision: the server is deleted and a new one
        // is built. L1 and L2 are on this list too, which surprises
        // people — the IN-PLACE credential and disguise rotations are
        // `rotate_credentials` / `rotate_tls`, different commands that
        // never reach this function because the box survives them and
        // no pack is superseded.
        "L1" | "L2" | "L4" | "L5" | "L6" => PriorPackFate::Dead(
            "this rung deletes the relay and builds a new one, so the server the previous pack names is gone along with its address and its credentials"
                .into(),
        ),
        "L3" if prior_address_survives_l3 => PriorPackFate::StillServes,
        // Kept, not given back: it answers for now, but the person may
        // give it back from the card at any time, so a revert may not
        // lean on it (KEPT-REVERT).
        "L3" if prior_address_kept => PriorPackFate::Dead(
            "the address the previous pack names was kept for a while and may have been given back since".into(),
        ),
        "L3" => PriorPackFate::Dead(
            "the address the previous pack names was handed back to the provider and may already be routing to somebody else's server"
                .into(),
        ),
        "L7_CDN_PATH" => PriorPackFate::Dead(
            "the CDN path the previous pack names was replaced and no longer routes to this relay".into(),
        ),
        "L8_CDN_HOSTNAME" => PriorPackFate::Dead(
            "the CDN hostname the previous pack names was replaced and no longer routes to this relay".into(),
        ),
        // L9 never reaches here (it records an audit row and returns
        // early), and an unknown level is refused before the provider is
        // touched. Both would be bugs; neither is a reason to guess in
        // the optimistic direction.
        _ => PriorPackFate::Dead(
            "the wizard does not know what this rotation did to the previous pack's relay, so it cannot promise that relay still answers"
                .into(),
        ),
    }
}

fn ws_path_fingerprint(path: &str) -> String {
    let mut hasher = Sha256::new();
    hasher.update(path.as_bytes());
    let digest = hasher.finalize();
    format!("ws_path_fp:{}", hex::encode(&digest[..8]))
}

fn push_unique_json_string(arr: &mut Vec<serde_json::Value>, value: String) {
    if arr.iter().any(|v| v.as_str() == Some(value.as_str())) {
        return;
    }
    arr.push(serde_json::Value::String(value));
}

fn apply_l2_route_param_overrides(
    record_json: &str,
    new_sni: Option<&String>,
    new_ws_path: Option<&String>,
) -> Result<String> {
    let sni = trimmed_opt(new_sni);
    let ws_path = trimmed_opt(new_ws_path);
    if sni.is_none() && ws_path.is_none() {
        return Ok(record_json.to_string());
    }

    let mut root: serde_json::Value =
        serde_json::from_str(record_json).map_err(StagingError::from)?;
    let candidates = root
        .get_mut("candidates")
        .and_then(|v| v.as_array_mut())
        .ok_or_else(|| WizardError::Pricing("rotation record missing candidates[]".into()))?;
    for cand in candidates {
        let Some(obj) = cand.as_object_mut() else {
            continue;
        };
        let family = obj
            .get("family")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string();
        if !obj.get("params").is_some_and(|v| v.is_object()) {
            obj.insert("params".into(), serde_json::json!({}));
        }
        if let Some(params) = obj.get_mut("params").and_then(|v| v.as_object_mut()) {
            if let Some(sni) = sni {
                params.insert("sni".into(), serde_json::Value::String(sni.to_string()));
                if family == "vless-reality" {
                    params.insert(
                        "reality_dest".into(),
                        serde_json::Value::String(sni.to_string()),
                    );
                }
            }
            if let Some(ws_path) = ws_path {
                params.insert(
                    "ws_path".into(),
                    serde_json::Value::String(ws_path.to_string()),
                );
            }
        }
        if !obj.get("public_risk_tags").is_some_and(|v| v.is_array()) {
            obj.insert("public_risk_tags".into(), serde_json::json!([]));
        }
        if let Some(tags) = obj
            .get_mut("public_risk_tags")
            .and_then(|v| v.as_array_mut())
        {
            if let Some(sni) = sni {
                push_unique_json_string(tags, format!("sni:{sni}"));
            }
            if let Some(ws_path) = ws_path {
                push_unique_json_string(tags, ws_path_fingerprint(ws_path));
            }
        }
    }

    serde_json::to_string(&root).map_err(|e| WizardError::Staging(StagingError::from(e)))
}

/// Clears the Servers reminder's cache when dropped.
struct ForgetServersCheck<'a>(&'a WizardCtx);

impl Drop for ForgetServersCheck<'_> {
    fn drop(&mut self) {
        crate::servers::forget_check(self.0);
    }
}

/// `rotate_execute` runs the two-stage rotation: (1) Provider
/// mutation via the CLI (`reprovision` for L1/L2/L4/L5/L6,
/// `assign-fip` for L3), then (2) re-sign the RelayPack and
/// commit the V003 history transaction.
///
/// # THIS IS THE ONLY IMPLEMENTATION OF THE LADDER
///
/// It was not always. `publisher/deploy/rotation.Executor` was the same
/// ladder written a second time in Go, with the same level dispatch, the
/// same re-sign, the same three-statement history transaction against
/// the same V003 schema — and no production caller. Two implementations
/// of a relay-destroying operation, with the guarantees written on the
/// one that never ran. Wave 6 deleted it. The reasoning, and what became
/// of each guarantee it advertised, is in
/// docs/decisions/0004-one-rotation-executor.md; the short version is
/// that the state a rotation commits (the V003 database, the operator
/// record, the publisher's signing key in device custody) lives in THIS
/// process, and a transaction cannot be driven across a subprocess
/// boundary by a program that cannot see the connection.
///
/// What the deleted executor claimed, and what is true here now:
///
///   * **The 15s L3 wall-clock budget** — enforced below
///     (`L3_FAST_PATH_BUDGET`), before the history transaction. Note
///     the number has still never been measured against hardware; see
///     the constant's own comment and backlog W3-10.
///   * **The transaction** — `OperatorDb::record_rotated_sbp`, one
///     rusqlite transaction over the three history statements. It does
///     not and cannot cover the provider mutation that preceded it,
///     which is why the unwind below exists as a separate mechanism.
///   * **The L3 rollback** (`l3Swap.rollback`) — ported here, in
///     [`unwind_failed_rotation`]. It is the half that mattered most,
///     because it is the difference between a failed L3 costing an
///     operator a retry and a failed L3 costing them a second billed
///     address they cannot find.
///   * **`Revert`** — the Go method was a pure history-table flip that
///     could not restore anything the destructive rungs destroyed. It
///     is now `rotate_revert`, which REFUSES on every rung whose relay
///     is gone and says what happened to it. See
///     [`crate::operator_db::PriorPackFate`].
pub fn rotate_execute(
    ctx: &WizardCtx,
    operator_id: i64,
    input: RotateExecuteInput,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<RotateExecuteOutput> {
    // One change to this relay at a time (reviews S-1, H3-RACE): a send,
    // the app-open pass or a give-back running beside the move could
    // send documents the move then undoes, or lose a kept entry.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    // A rebuild rung builds or deletes a server (or leaves one half
    // built), and a move may land on another account: however it ends,
    // the Servers reminder reads the accounts again. Declared after the
    // lock, so it runs before the lock is let go.
    let _forget = matches!(input.level.as_str(), "L1" | "L2" | "L4" | "L5" | "L6")
        .then(|| ForgetServersCheck(ctx));
    // THE UNWIND. Snapshot the stored record before anything touches
    // the provider, and put it back if the rotation does not reach its
    // history commit.
    //
    // The failure this closes is specific to L3. `run_assign_fip`
    // persists a NEW record the moment the address lands; the re-sign,
    // the 15-second budget, the freshness publish and the history insert
    // all come after it and all can fail. Without a restore the operator
    // is left with a stored record naming the new address while the
    // ACTIVE pack names the old one — and every later re-sign, of any
    // level, binds from the wrong one.
    //
    // Record first, cloud second: an orphaned reservation is
    // recoverable, a record naming an address that routes nowhere is
    // every recipient's connection.
    let before_row = ctx.db.get(operator_id)?;
    // A delete may have run while this move waited on the lock. When an
    // address or an add-on still bills, it keeps the row, marked
    // decommissioned. The server is gone, and a rebuild rung would rent
    // a new paid server for a deleted relay (review LOCK-REV5-2).
    if before_row.status == "decommissioned" {
        return Err(WizardError::Validation(
            "this relay was deleted, so it cannot move".into(),
        ));
    }
    let before = before_row.operator_record_json.clone();
    // The signed state beside the record: an undone address move must
    // leave the pack of the address it keeps as the relay's signed pack,
    // or the next app-open pass signs and sends a note for the pack of
    // the address it just gave back (review R-ROT-1, W1B-CUST-1).
    let signed_before = SignedState::read(ctx, operator_id, &before_row);
    // The refresh addresses the files people hold name (review G-3).
    let files_mirrors = pack_mirror_urls(&before_row.freshness_mirrors_in_pack);
    let mut unwind = L3Unwind::default();
    let out = rotate_execute_inner(ctx, operator_id, &input, on_progress, &mut unwind);
    match out {
        Ok(v) => Ok(v),
        // A document naming the new pack may already have left: undoing
        // now would send the phones that read it to an address given
        // back. The move stands and the error says what is missing.
        Err(e) if unwind.published => {
            // The release leg never ran: the previous floating address
            // still answers, and the card lists it (best effort).
            if input.level == "L3" {
                keep_prior_address(ctx, operator_id, &before, &files_mirrors, "not_recorded");
            }
            Err(rotation_not_recorded(
                &input.level,
                &before,
                &unwind.note_word,
                &unwind.mirrors_word,
                (unwind.confirmed_out, unwind.wait_none),
                e,
            ))
        }
        Err(e) => {
            // Only an L3 whose new address landed is undone; any other
            // failure changed nothing that can be put back.
            let undone = !unwind.new_fip_id.is_empty();
            // The inner code is taken now, before the unwind wraps the
            // error in its own text (UNDO-LEAKED).
            let inner_code = coded_word(&e);
            let u = unwind_failed_rotation(
                ctx,
                operator_id,
                &input,
                &before,
                &signed_before,
                &unwind,
                e,
            );
            if u.stands {
                // Neither address was given back and the move could not
                // be put back: both answer, and the old one is listed on
                // the card so it does not bill unseen.
                keep_prior_address(ctx, operator_id, &before, &files_mirrors, "undo_failed");
                return Err(rotation_not_recorded(&input.level, &before, "not_tried", "not_tried", (false, true), u.err));
            }
            if let Some((fip, ip)) = &u.leaked {
                let _ = ctx.db.add_kept_address(
                    operator_id,
                    crate::operator_db::KeptAddress {
                        kept: "leaked_new".into(),
                        ip: ip.clone(),
                        fip_id: fip.clone(),
                        at: (ctx.clock)(),
                        ..Default::default()
                    },
                );
            }
            Err(if undone {
                address_move_undone(&unwind, inner_code, u.leaked.as_ref().map(|(f, _)| f.as_str()), u.err)
            } else {
                u.err
            })
        }
    }
}

/// The `E_` code a coded error starts with, when it has one.
fn coded_word(e: &WizardError) -> Option<String> {
    let WizardError::Coded(c) = e else { return None };
    let code = c.split(':').next().unwrap_or("").trim();
    (code.len() > 2 && code.starts_with("E_") && code.bytes().all(|b| b.is_ascii_uppercase() || b == b'_'))
        .then(|| code.to_string())
}

/// List the floating address a record named before an L3 as kept, with
/// `why` (best effort: this runs on a failing path, and the error that
/// follows names the address too). Nothing when the relay was on the
/// server's own address, which is never given back.
fn keep_prior_address(ctx: &WizardCtx, operator_id: i64, before: &str, files_mirrors: &[String], why: &str) {
    let fip = record_floating_ip_id(before);
    let ip = record_public_ip(before);
    if fip.is_empty() || ip.is_empty() {
        return;
    }
    let _ = ctx.db.add_kept_address(
        operator_id,
        crate::operator_db::KeptAddress {
            kept: why.into(),
            ip,
            fip_id: fip,
            at: (ctx.clock)(),
            files_mirrors: Some(files_mirrors.to_vec()),
            note_on: crate::addon_notes::ready_gittag_detail(ctx, operator_id).is_some(),
            ..Default::default()
        },
    );
}

/// Drop the kept entry of one floating-IP id, if there is one (best
/// effort: a stale entry is harmless, `pair_in_use` catches it).
fn drop_kept_entry(ctx: &WizardCtx, operator_id: i64, fip_id: &str) {
    if fip_id.is_empty() {
        return;
    }
    let Ok(kept) = ctx.db.kept_addresses(operator_id) else { return };
    if !kept.iter().any(|k| k.fip_id == fip_id) {
        return;
    }
    let rest: Vec<crate::operator_db::KeptAddress> = kept.into_iter().filter(|k| k.fip_id != fip_id).collect();
    let _ = ctx.db.set_kept_addresses(operator_id, &rest);
}

/// `-` for an empty token, so the tail of a coded error keeps its
/// word count.
fn token(s: &str) -> &str {
    if s.is_empty() {
        "-"
    } else {
        s
    }
}

/// The error of an undone address move (review REV2-6, L1): it says
/// first that the address did not change, under a code the screen maps,
/// with the cause's code and reason word so the next step can be named,
/// and the id of the new address when it could not be given back
/// (UNDO-LEAKED; never the address itself).
fn address_move_undone(
    unwind: &L3Unwind,
    inner_code: Option<String>,
    leaked_fip: Option<&str>,
    err: WizardError,
) -> WizardError {
    let detail = err.to_string();
    let (cause, reason) = match &unwind.cause {
        Some((c, r)) => (c.clone(), r.clone()),
        None => (inner_code.unwrap_or_else(|| "error".to_string()), String::new()),
    };
    coded(
        E_ADDRESS_MOVE_UNDONE,
        format!(
            "{} {} {}: The address was not changed. {detail}",
            token(&cause),
            token(&reason),
            token(leaked_fip.unwrap_or(""))
        ),
    )
}

/// The error of a rotation that failed after its update was published
/// (review REV2-4): nothing was undone and no history row was written.
/// Only an L3 moved an address; its previous one is named, because it
/// is still attached and billing. The two last words say what went out
/// (NOT-RECORDED-FACTS). `verdict` is the shared rule's (confirmed out,
/// wait word is `none`) for the same event, so the sentence never says
/// the update went out while the card says it is not confirmed (D-C2).
fn rotation_not_recorded(
    level: &str,
    before_record: &str,
    note_word: &str,
    mirrors_word: &str,
    verdict: (bool, bool),
    e: WizardError,
) -> WizardError {
    let (confirmed_out, wait_none) = verdict;
    let (fip, ip) = if level == "L3" {
        (record_floating_ip_id(before_record), record_public_ip(before_record))
    } else {
        (String::new(), String::new())
    };
    let sentence = if level == "L3" {
        let prev = if !fip.is_empty() {
            // The card's line turns safe only by the rule. Where it never
            // will (wait word `none`, or an unfinished move kept as
            // `undo_failed`), no promise that Daal will say so (CARD-3).
            let when = if wait_none || note_word == "not_tried" {
                ""
            } else {
                " Give it back on the relay's card when Daal says it is safe."
            };
            format!(
                " The previous address (floating IP {fip}, {ip}) was not released: it still answers and is still billing.{when}"
            )
        } else if !ip.is_empty() {
            format!(" The previous address ({ip}) is the server's own and still answers.")
        } else {
            String::new()
        };
        let told = if note_word == "not_tried" {
            " The move could not be finished or put back; the relay answers on both addresses."
        } else if confirmed_out {
            " The update that names the new address went out."
        } else if note_word == "unconfirmed" || mirrors_word == "mirrors_unconfirmed" {
            // Something may have left, and the rule does not confirm it:
            // Daal does not know whether people were told (review RR-6).
            " Daal could not confirm that the update went out."
        } else if mirrors_word == "mirrors_short" {
            // Some of the refresh addresses the files name took it, so
            // "no update went out" would be false; the rule does not
            // confirm it, so "it went out" would say too much.
            ""
        } else {
            // Nothing reached a carrier people's files use. A refresh
            // address no file names may have taken it, so this does not
            // say that no update went out anywhere.
            " People's apps were not told."
        };
        format!("The address move stands and was not undone.{told} The rotation was not added to the history.{prev}")
    } else {
        // Whether its update went out is not known here (review K-7).
        "The relay was changed, so nothing was undone. The rotation was not added to the history.".to_string()
    };
    coded(
        E_ROTATION_NOT_RECORDED,
        format!(
            "{level} {} {} {} {}: {sentence} Cause: {e}",
            token(&fip),
            token(&ip),
            token(note_word),
            token(mirrors_word)
        ),
    )
}

/// What a signing writes beside the record: the operator row's signed
/// pack, the mirrors that pack names, the identity it commits to, the
/// pack file and the two documents. Kept before a rotation so an undone
/// address move can put the pack of the kept address back.
struct SignedState {
    sha: Option<String>,
    pack_id: Option<String>,
    at: Option<i64>,
    mirrors_in_pack: String,
    identity: crate::operator_db::RelayIdentityRow,
    /// The GitHub switch's row id and its sign code.
    note_sign_code: Option<(i64, String)>,
    /// (path, bytes) of the pack and the two documents; None for a file
    /// that was not there.
    files: Vec<(PathBuf, Option<Vec<u8>>)>,
}

impl SignedState {
    fn read(ctx: &WizardCtx, operator_id: i64, row: &crate::operator_db::OperatorRow) -> Self {
        let files = [
            crate::freshness::default_signed_pack_path(ctx, operator_id),
            crate::freshness::note_document_path(ctx, operator_id),
            ctx.staging_dir.join(format!("freshness.{operator_id}.json")),
        ]
        .into_iter()
        .map(|p| {
            let b = std::fs::read(&p).ok();
            (p, b)
        })
        .collect();
        SignedState {
            sha: row.signed_sbp_sha256.clone(),
            pack_id: row.signed_sbp_relay_pack_id.clone(),
            at: row.signed_sbp_at_unix,
            mirrors_in_pack: row.freshness_mirrors_in_pack.clone(),
            identity: ctx.db.relay_identity(operator_id).unwrap_or_default(),
            note_sign_code: crate::addon_notes::note_switch(ctx, operator_id)
                .map(|r| (r.id, crate::addon_notes::sign_code_of(&r))),
            files,
        }
    }

    /// Put it back when the row names another pack. Every part is
    /// tried; Err names the parts that could not be put back (the row,
    /// the mirror stamp, the identity, one of the three files), so the
    /// undo can refuse to give an address back while the stored state
    /// still names it (design-2G A5). The note row's sign code stays
    /// best effort. Nothing to put back is Ok.
    fn restore(&self, ctx: &WizardCtx, operator_id: i64) -> std::result::Result<(), String> {
        let row = ctx.db.get(operator_id).map_err(|e| format!("read the relay: {e}"))?;
        if row.signed_sbp_sha256 == self.sha && row.signed_sbp_relay_pack_id == self.pack_id {
            return Ok(());
        }
        let mut failed: Vec<&str> = Vec::new();
        for (path, bytes) in &self.files {
            let done = match bytes {
                Some(b) => {
                    let tmp = path.with_extension("restore.tmp");
                    let r = std::fs::write(&tmp, b).and_then(|()| std::fs::rename(&tmp, path));
                    if r.is_err() {
                        let _ = std::fs::remove_file(&tmp);
                    }
                    r.is_ok()
                }
                None => match std::fs::remove_file(path) {
                    Ok(()) => true,
                    Err(e) => e.kind() == std::io::ErrorKind::NotFound,
                },
            };
            if !done {
                failed.push("a signed file");
            }
        }
        if ctx
            .db
            .record_signed_sbp(
                operator_id,
                self.sha.as_deref().unwrap_or(""),
                self.pack_id.as_deref().unwrap_or(""),
                self.at.unwrap_or(0),
            )
            .is_err()
        {
            failed.push("the signed pack row");
        }
        if ctx
            .db
            .set_freshness_mirrors_in_pack(operator_id, &self.mirrors_in_pack)
            .is_err()
        {
            failed.push("the refresh addresses of the pack");
        }
        if ctx
            .db
            .set_relay_identity_committed(
                operator_id,
                &self.identity.committed_json,
                &self.identity.uncommitted_json,
                self.identity.committed_at_unix,
            )
            .is_err()
        {
            failed.push("the relay identity");
        }
        if let Some((id, code)) = &self.note_sign_code {
            crate::addon_notes::set_sign_code(ctx, *id, code);
        }
        if failed.is_empty() {
            Ok(())
        } else {
            Err(format!("could not put back {}", failed.join(", ")))
        }
    }
}

/// What an L3 had already put into the cloud when the rotation failed.
///
/// Ported from the deleted Go executor's `l3Swap`: it is the state
/// needed to put the record back exactly as it was AND to know which
/// cloud object is ours to hand back. The Rust path had the first half
/// (a record snapshot) and not the second, so a failed L3 left a
/// reserved, attached, billing address that the restored record no
/// longer named — invisible to every screen in the app, and a retry
/// reserved a third one.
#[derive(Default)]
struct L3Unwind {
    /// The floating-IP id now attached to the relay. Empty until
    /// `assign-fip` has returned successfully; empty means there is
    /// nothing in the cloud to undo.
    new_fip_id: String,
    /// The address that id carries, which is what the RELAY must be
    /// told to drop. The provider speaks ids and the box speaks
    /// addresses, and `floating-ip release` refuses without both.
    new_public_ip: String,
    /// The freshness publish returned Ok: a document naming the new pack
    /// may have left the device, so no later error may undo the move
    /// (review R-ROT-6, W1B-ROT-1).
    published: bool,
    /// (cause, reason word) of the failure that undoes the move, when
    /// it has one: the shortfall's warning code, or `over_budget`. Read
    /// by [`address_move_undone`].
    cause: Option<(String, String)>,
    /// The record the L3 stored after the swap (naming the new address).
    /// When the undo cannot put the old record or the old signed pack
    /// back, this is written again so the stored state agrees on the
    /// address that stands (design-2G A5).
    after_record: String,
    /// The two words the not-recorded error carries (design-2G A6), set
    /// where `published` is set: the GitHub note's outcome, or `-` with
    /// no switch on; `mirrors_ok`, `mirrors_short`, `mirrors_none`, or
    /// `-` when no file names a refresh address.
    note_word: String,
    mirrors_word: String,
    /// The shared rule's verdict on the same event ([`carriers_verdict`]):
    /// the update is confirmed out, and whether its wait word is `none`
    /// (nothing in the app will ever call the old address safe).
    confirmed_out: bool,
    wait_none: bool,
}

/// What [`unwind_failed_rotation`] could do (design-2G A5, A7).
struct Unwound {
    err: WizardError,
    /// The new address could not be given back: (fip id, address).
    leaked: Option<(String, String)>,
    /// The record or the signed state could not be put back, so nothing
    /// was given back and the move stands.
    stands: bool,
}

#[cfg(test)]
thread_local! {
    /// Tests: the undo cannot put the record back on this thread.
    static TEST_FAIL_RECORD_RESTORE: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
}

/// Put a failed rotation back, and say plainly what could not be put
/// back.
///
/// RECORD FIRST, CLOUD SECOND, which is the deleted Go executor's rule
/// and worth restating: if the process dies between the two the operator
/// is left with a record naming a routed address plus an orphaned
/// reservation — recoverable, and far better than the reverse, which is
/// a record naming an address that is gone.
///
/// The record is put back and read again, then the signed pack is put
/// back. If either cannot be put back, the new address is NOT given
/// back: the record or the pack may still name it, and giving it back
/// would cut off everyone it reaches. The record is then written as it
/// stood after the move and the answer says the move stands
/// (UNDO-RESTORE-ERRORS).
///
/// The release is best-effort by construction. This runs on a path that
/// is already failing and the caller's error is the one that matters, so
/// a failure here does not replace it. A release that fails is returned
/// as `leaked` with the id, so the caller lists it as kept and names it
/// (UNDO-LEAKED): the alternative is a silent second billed address, and
/// the operator's next action (retry) reserves a third.
///
/// Only L3 has anything to undo. The destroy-and-rebuild rungs deleted
/// their server before any of the failing steps ran, and no unwind can
/// bring it back; that is a property of the rungs, not a gap here, and
/// it is what the operator sheets have to say up front.
fn unwind_failed_rotation(
    ctx: &WizardCtx,
    operator_id: i64,
    input: &RotateExecuteInput,
    before: &str,
    signed_before: &SignedState,
    unwind: &L3Unwind,
    err: WizardError,
) -> Unwound {
    let done = |err: WizardError| Unwound { err, leaked: None, stands: false };
    // Nothing to do unless an address actually landed. A rebuild rung
    // has deleted the old server by the time it can fail here and
    // persisted the new one: putting the old record back would name a
    // server that is gone while the new one keeps billing (review
    // REV2-3).
    if unwind.new_fip_id.is_empty() {
        return done(err);
    }
    // 1. The record, read back: the stored record must name the address
    // the relay keeps before that address's twin is given back.
    let record_back = (|| -> std::result::Result<(), String> {
        #[cfg(test)]
        if TEST_FAIL_RECORD_RESTORE.with(|c| c.get()) {
            return Err("the record could not be written".into());
        }
        let after = ctx.db.get(operator_id).map_err(|e| e.to_string())?;
        if after.operator_record_json != before {
            ctx.db
                .update_record_json(operator_id, before)
                .map_err(|e| e.to_string())?;
        }
        let again = ctx.db.get(operator_id).map_err(|e| e.to_string())?;
        if again.operator_record_json != before {
            return Err("the record read back is not the one written".into());
        }
        Ok(())
    })();
    // 2. The signed pack: the pack of the released address must not stay
    // the relay's signed pack, or the next app-open pass signs a note for
    // it and sends phones to that address. Only after the record is back:
    // a signed state put back over a record that still names the new
    // address would disagree with it.
    let state_back = match &record_back {
        Ok(()) => signed_before.restore(ctx, operator_id),
        Err(_) => Err("not tried".into()),
    };
    // 3. Either could not be put back: GIVE NOTHING BACK. The relay
    // answers on both addresses, so everyone still connects. The stored
    // record is pointed at the new address again, so nothing stored
    // names an address that is gone. The move stands, unfinished.
    if record_back.is_err() || state_back.is_err() {
        if !unwind.after_record.is_empty() {
            let _ = ctx.db.update_record_json(operator_id, &unwind.after_record);
        }
        let why = [record_back.err(), state_back.err()]
            .into_iter()
            .flatten()
            .filter(|w| w != "not tried")
            .collect::<Vec<_>>()
            .join("; ");
        return Unwound {
            err: WizardError::Pricing(format!(
                "{err} — and the move could not be put back ({why}), so neither address was given back"
            )),
            leaked: None,
            stands: true,
        };
    }
    // The address the move landed on IS the record's own floating IP
    // (its standby, or the address it is on; by id, see
    // `pair_is_relays_own`): not this move's to give back, and not a
    // leak. Giving it back would make the relay drop an address people
    // connect to; the helper refuses it anyway (E_ADDRESS_IN_USE).
    // Nothing is listed and nothing is released. The same address under
    // another id is NOT this case: it goes on to be listed and named.
    if pair_is_relays_own(before, &unwind.new_fip_id, &unwind.new_public_ip) {
        drop_kept_entry(ctx, operator_id, &record_floating_ip_id(before));
        drop_kept_entry(ctx, operator_id, &unwind.new_fip_id);
        return done(err);
    }
    // LIST FIRST, REMOVE ON SUCCESS (review G-6): from here the new
    // address is in nobody's record, so an app killed before or during
    // its give-back leaves it on the card, not billing unseen. Listed
    // before the old address's entry is dropped.
    let _ = ctx.db.add_kept_address(
        operator_id,
        crate::operator_db::KeptAddress {
            kept: "leaked_new".into(),
            ip: unwind.new_public_ip.clone(),
            fip_id: unwind.new_fip_id.clone(),
            at: (ctx.clock)(),
            ..Default::default()
        },
    );
    // The record and the signed pack name the old address again: it is
    // the relay's current address, not a kept one.
    drop_kept_entry(ctx, operator_id, &record_floating_ip_id(before));
    // 4. The cloud.
    let leaked = |detail: String| Unwound {
        err: WizardError::Pricing(format!(
            "{err} — and the address this rotation had already taken (floating IP {id}, {addr}) could NOT be given back \
             ({detail}). It is attached to the relay, still billing, and the record no longer names it: release it in your \
             provider console before retrying, or the retry will reserve another one.",
            id = unwind.new_fip_id,
            addr = unwind.new_public_ip,
        )),
        leaked: Some((unwind.new_fip_id.clone(), unwind.new_public_ip.clone())),
        stands: false,
    };

    let row = match ctx.db.get(operator_id) {
        Ok(r) => r,
        Err(e) => return leaked(e.to_string()),
    };
    let token = match custody_get_string(ctx, &row.cloud_token_keystore_alias) {
        Ok(t) => t,
        Err(e) => return leaked(e.to_string()),
    };
    let helper_ip = match trimmed_opt(input.helper_ip.as_ref()) {
        Some(h) => h.to_string(),
        None => match require_helper_ip(ctx, operator_id) {
            Ok(h) => h,
            Err(e) => return leaked(e.to_string()),
        },
    };
    let priv_buf = match custody_get(ctx, &row.publisher_priv_keystore_alias) {
        Ok(k) => k,
        Err(e) => return leaked(e.to_string()),
    };
    // The record we hand the CLI is the RESTORED one, which names the
    // address the relay was on before the swap. That is deliberate and
    // it is the only address that can carry the request: the box answers
    // on both right now, and the one we are about to take away is the
    // wrong control path to take it away over.
    let release_path = ctx
        .staging_dir
        .join(format!("{operator_id}.unwind.record.json"));
    if let Err(e) = std::fs::create_dir_all(&ctx.staging_dir).and_then(|()| {
        std::fs::write(
            &release_path,
            ctx.db
                .get(operator_id)
                .map(|r| r.operator_record_json)
                .unwrap_or_else(|_| before.to_string())
                .as_bytes(),
        )
    }) {
        return leaked(e.to_string());
    }
    let res = ctx.cli.run_release_fip(
        crate::cli_bridge::ReleaseFipArgs {
            record_path: &release_path,
            token: token.as_str(),
            helper_ip: &helper_ip,
            fip_id: &unwind.new_fip_id,
            fip_address: &unwind.new_public_ip,
        },
        priv_buf.as_slice(),
    );
    let _ = std::fs::remove_file(&release_path);
    match res {
        Ok(outcome) => {
            drop_kept_entry(ctx, operator_id, &unwind.new_fip_id);
            if outcome.warnings.is_empty() {
                done(err)
            } else {
                // The CLI released what it could and told us what it
                // could not — typically "detached but left reserved
                // because daal-deploy did not create it", which is the
                // half that bills. That is the person's own address, not
                // a leak: carried on the error, the only way it reaches
                // the operator on a failing path.
                done(WizardError::Pricing(format!(
                    "{err} — while giving back the address this rotation had taken (floating IP {}): {}",
                    unwind.new_fip_id,
                    outcome.warnings.join("; ")
                )))
            }
        }
        // Every failure is a named leak, E_ADDRESS_IN_USE included: the
        // record's own addresses never get here (checked above, by id),
        // so a helper refusal by address means another floating IP holds
        // that address, a separate object that bills (wave 9 review).
        Err(e) => leaked(e.to_string()),
    }
}

fn rotate_execute_inner(
    ctx: &WizardCtx,
    operator_id: i64,
    input: &RotateExecuteInput,
    on_progress: &mut dyn FnMut(ProgressEvent),
    unwind: &mut L3Unwind,
) -> Result<RotateExecuteOutput> {
    // The L3 budget is measured from here — the operator's "go" — not
    // from the provider call, because the seconds a user waits are the
    // seconds that count.
    let started = std::time::Instant::now();
    let row = ctx.db.get(operator_id)?;
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;

    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    let record_path = ctx
        .staging_dir
        .join(format!("{operator_id}.rotate.record.json"));
    std::fs::write(&record_path, row.operator_record_json.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("write rotation record: {e}")))?;

    on_progress(ProgressEvent {
        step: "rotate_provider_start".into(),
        message: format!("level={}", input.level),
        ts: String::new(),
        extra: Default::default(),
    });

    // THE UNWIND STATE for L3.
    //
    // `prior_record_json` is the record exactly as it was before the
    // provider was touched. The L3 arm persists a NEW record the moment
    // the swap lands, and everything after it — the re-sign, the 15s
    // budget, the freshness publish, the history insert — can still
    // fail. Without a restore, that failure leaves the stored record
    // naming the new address while the ACTIVE pack still names the old
    // one, and the next rotation of any level binds from the wrong
    // address. This is the record half of the unwind; the CLOUD half —
    // handing back the address the swap took — is in
    // `unwind_failed_rotation`, which the outer `rotate_execute` runs
    // with the state armed below.
    //
    // `prior_floating_ip_id` is the address the relay is moving OFF. It
    // is dropped from the record by the swap, so unless it is captured
    // here nothing can ever release it: it stays attached, keeps
    // billing, and keeps answering — while the success sheet says "the
    // old one no longer serves".
    let prior_record_json = row.operator_record_json.clone();
    let prior_floating_ip_id = record_floating_ip_id(&prior_record_json);
    // The ADDRESS half of the same capture. The release leg hands
    // `prior_floating_ip_id` to the provider, but the RELAY is told to
    // drop an address, and by then the stored record names the new one.
    // Without this the CLI could not resolve the address at all: it
    // used to warn and release anyway, leaving the old address
    // configured on the relay's interface — with a persistence record
    // re-asserted at every reboot — while the provider was free to
    // issue it to another customer.
    let prior_public_ip = record_public_ip(&prior_record_json);
    let mut warnings = Warnings::default();
    let mut l3_new_fip_id = String::new();

    // A RUNG THAT MOVES NOTHING MUST BE REFUSED BEFORE THE PROVIDER IS
    // TOUCHED, not after.
    //
    // These checks used to sit between `reprovision` and `provision` —
    // which is to say, AFTER the box had already been deleted. An L4
    // with no new region, an L5 with no new provider, and an L6 with no
    // new profile were each an expensive L1 to begin with; running the
    // refusal downstream of the delete turned them into "the operator
    // is left with no relay at all, over a missing field the form
    // should have caught". The pre-rotation record is right here and
    // answers every one of these questions with zero API calls.
    if matches!(input.level.as_str(), "L4" | "L5" | "L6") {
        let cur: RotateRecordForProvision =
            serde_json::from_str(&prior_record_json).map_err(StagingError::from)?;
        let new_region = trimmed_opt(input.new_region.as_ref());
        let new_provider = trimmed_opt(input.new_provider.as_ref());
        let new_profile = trimmed_opt(input.new_toolbox_profile.as_ref());
        match input.level.as_str() {
            "L4" if new_region.is_none() || new_region == Some(cur.region.as_str()) => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(
                    "L4 rebuilds the relay in a DIFFERENT region; supply new_region (the record is already in this one, so this would destroy the box and change nothing)".into(),
                ));
            }
            "L5" if new_provider.is_none() || new_provider == Some(cur.provider.as_str()) => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(
                    "L5 rebuilds the relay on a DIFFERENT provider; supply new_provider (the record is already on this one, so this would destroy the box and change nothing)".into(),
                ));
            }
            // Region codes are provider-scoped: "fra" exists on Vultr
            // and Stark, "fsn1" only on Hetzner. Carrying the old
            // provider's code across is a provision failure at best,
            // and at worst a relay in a country the operator did not
            // choose.
            "L5" if new_region.is_none() => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(
                    "L5 also needs new_region: region codes are provider-specific, so the current record's region is not meaningful on the new provider".into(),
                ));
            }
            // Server types are provider-scoped for exactly the reason
            // the region is, and the arm below used to carry
            // `rec.server_type` across untouched — asking Vultr for
            // "cx22", a plan id only Hetzner sells, with the old box
            // already deleted.
            "L5" if trimmed_opt(input.new_server_type.as_ref()).is_none() => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(
                    "L5 also needs new_server_type: server types are provider-specific, so this relay's current type is not a plan the new provider sells".into(),
                ));
            }
            // THE CREDENTIAL. Last of the L5 guards and the one that
            // matters most, because the leg it protects runs AFTER the
            // relay has been deleted. An operator row holds one cloud
            // token and it belongs to the provider being left; without
            // a credential for the provider being moved to, `provision`
            // is a guaranteed 401 and the rung is not a rotation, it is
            // a deletion with extra steps. Refusing here costs the
            // operator a form field. Refusing downstream costs them the
            // relay.
            "L5" if trimmed_opt(input.new_provider_token.as_ref()).is_none() => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(format!(
                    "L5 needs new_provider_token: the credential stored for this relay belongs to {}, and the rebuild leg runs against the provider it is moving to. Without it the old server is deleted and the new one is refused, leaving no relay at all",
                    cur.provider
                )));
            }
            "L6" if new_profile.is_none() => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(
                    "L6 rebuilds the relay onto a DIFFERENT toolbox profile; supply new_toolbox_profile (without one this destroys the box, invalidates every distributed pack, and rebuilds the same wire shape)".into(),
                ));
            }
            "L6" if new_profile == Some(cur.toolbox_profile.as_str()) => {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(format!(
                    "L6 rebuilds the relay onto a DIFFERENT toolbox profile; this relay is already on {}",
                    cur.toolbox_profile
                )));
            }
            _ => {}
        }

        // ------------------------------------------------------------
        // PRESENCE IS NOT VIABILITY.
        //
        // Everything above proves a field was FILLED IN and that it
        // differs from what the relay has today. Not one of them proves
        // the value is usable, and every one of these rungs discovers
        // that from the CREATE leg — which runs after the DELETE leg
        // has already destroyed the relay (`reprovision` deliberately
        // does not re-create; hetzner/provider.go).
        //
        // So a token with one character wrong, a Hetzner region code
        // typed at Vultr, or a plan the target region does not sell all
        // pass every guard above and cost the operator the relay. The
        // block above states the principle — "refusing here costs the
        // operator a form field; refusing downstream costs them the
        // relay" — and then applies it only to ABSENT values. A wrong
        // value lands in exactly the same place as a missing one.
        //
        // ONE read-only call closes all three at once. Listing the
        // server types the target region offers proves:
        //
        //   * the credential authenticates on the provider being moved
        //     TO (a 401 comes back here, before the delete);
        //   * the region code exists in THAT provider's vocabulary
        //     (an unknown region cannot answer with a catalogue);
        //   * the plan is actually sold in that region (the answer
        //     either contains the id or it does not).
        //
        // It bills nothing and creates nothing.
        //
        // WHY THIS IS NOT LEFT TO THE SHEET. RelayRebuild.tsx already
        // performs this check for L4 and disables its own button on the
        // answer, and that check stays — it is what makes the button
        // honest. But it guards ONE caller. `wizard_rotate_execute` is
        // an exported command taking `new_region` and `new_server_type`
        // in its public argument object, so a second screen, a later
        // wave, or a retry path reaches this arm with no React
        // component in front of it. The check that prevents an
        // irreversible loss belongs on the same side as the deletion.
        //
        // A LOOKUP THAT FAILS IS NOT A YES. If the catalogue cannot be
        // read at all, this refuses. The alternative — proceed on an
        // unanswered question — is precisely the optimism that makes
        // the failure unrecoverable, and the cost of being wrong is
        // asymmetric: refusing a viable rebuild wastes a tap, allowing
        // an unviable one ends the relay.
        let preflight: Option<(&str, &str, &str, String)> = match input.level.as_str() {
            // Same account, same credential; the region is the variable.
            "L4" => trimmed_opt(input.new_region.as_ref()).map(|region| {
                (
                    cur.provider.as_str(),
                    region,
                    token.as_str(),
                    trimmed_opt(input.new_server_type.as_ref())
                        .unwrap_or(cur.server_type.as_str())
                        .to_string(),
                )
            }),
            // A different account entirely: every one of the four is a
            // value this relay has never used.
            "L5" => match (
                trimmed_opt(input.new_provider.as_ref()),
                trimmed_opt(input.new_region.as_ref()),
                trimmed_opt(input.new_provider_token.as_ref()),
                trimmed_opt(input.new_server_type.as_ref()),
            ) {
                (Some(p), Some(r), Some(tok), Some(st)) => Some((p, r, tok, st.to_string())),
                // Unreachable: the guards above return on any of these
                // being absent. Falling through to None rather than
                // unwrapping keeps that a refusal instead of a panic if
                // the guards are ever reordered.
                _ => None,
            },
            // L6 rebuilds on the same provider, in the same region, on
            // the same plan — the profile is the only thing that moves,
            // and it is validated against the toolbox profiles, not
            // against a catalogue.
            _ => None,
        };
        if let Some((pv, region, tok, want)) = preflight {
            let offered = ctx
                .cli
                .run_list_server_types(pv, region, tok)
                .map_err(|e| {
                    let _ = std::fs::remove_file(&record_path);
                    WizardError::Pricing(format!(
                        "before deleting this relay, Daal asked {pv} what {region} offers and could not get an answer: {e}. \
                         Nothing has been changed. This is the call that proves the credential works, that {region} is a region \
                         {pv} has, and that {want} is sold there — and the rebuild deletes the relay BEFORE it would find any of \
                         that out, so an unanswered question is treated as a no"
                    ))
                })?;
            if !offered.iter().any(|o| o.id == want) {
                let _ = std::fs::remove_file(&record_path);
                let mut ids: Vec<&str> = offered.iter().map(|o| o.id.as_str()).collect();
                ids.sort_unstable();
                ids.truncate(12);
                return Err(WizardError::Pricing(format!(
                    "{pv} does not offer {want} in {region}, so the rebuild would delete this relay and then fail to build \
                     the new one, leaving no relay at all. Nothing has been changed. Available there: {}",
                    if ids.is_empty() {
                        "nothing — the region answered with an empty catalogue".to_string()
                    } else {
                        ids.join(", ")
                    }
                )));
            }
        }
    }

    match input.level.as_str() {
        "L3" => {
            // NO LONGER REQUIRED, and that is the point of Step 9. This
            // used to be `require_rotate_param(...)`, so the cheapest
            // recovery rung — the one that answers the failure which
            // actually kills relays, a blocked address — could only be
            // climbed by an operator who had already reserved a floating
            // IP by hand in their provider console and knew its numeric
            // id, for which the wizard has no input field. Empty now
            // means "reserve one for this relay in its own region";
            // `daal-deploy assign-fip` does the reserving, and gives the
            // address back if the attach then fails.
            let fip_id = trimmed_opt(input.new_floating_ip_id.as_ref()).unwrap_or("");
            // Re-attaching the address the relay is already on is not a
            // rotation; it is a no-op that would report success, write a
            // history row and publish a freshness document while the
            // relay stayed on the burned address. The CLI's
            // post-condition (rotation.CheckAddressMoved) catches it
            // too, but refusing before the provider is touched costs
            // nothing and gives a message that names the actual mistake.
            if !fip_id.is_empty() && fip_id == prior_floating_ip_id {
                let _ = std::fs::remove_file(&record_path);
                return Err(WizardError::Pricing(format!(
                    "this relay is already on floating IP {fip_id}; re-attaching it would change nothing a censor can see. Leave the field empty to reserve a NEW address, or supply a different id"
                )));
            }
            // THE STANDBY IS NOT A NEW ADDRESS (wave 9, lane A). Typing
            // the standby's id here attached it "again" (it is already on
            // the server), the sign step then refused it, and the undo
            // tried to give the standby back and called it a leak. Refused
            // before the hosting company is touched and before the kept
            // check, so a stale kept entry for the standby still gets
            // this answer. The standby's address is compared too.
            let (standby_fip, standby_ip) = record_standby_pair(&prior_record_json);
            if !fip_id.is_empty() && (fip_id == standby_fip || fip_id == standby_ip) {
                let _ = std::fs::remove_file(&record_path);
                return Err(coded(
                    E_ADDRESS_IS_STANDBY,
                    "that address is this relay's standby; nothing was changed",
                ));
            }
            // OLD ADDRESSES THE RELAY STILL KEEPS (design-2G A3, D10).
            // Both refusals come before the hosting company is touched.
            let kept = ctx.db.kept_addresses(operator_id)?;
            // A move onto a kept address could later be undone, and the
            // undo gives the new address back: here, an address people
            // still connect through.
            if !fip_id.is_empty() && kept.iter().any(|k| k.fip_id == fip_id) {
                let _ = std::fs::remove_file(&record_path);
                return Err(coded(
                    E_ADDRESS_IS_KEPT,
                    "that address is an old one this relay still keeps; nothing was changed",
                ));
            }
            // The relay binds at most four addresses (its own server
            // address is not one of them). A fifth is refused by the
            // relay after an address was rented, so count first.
            // A kept entry for an address the relay uses (a stale one for
            // its current address or standby) is already counted below.
            let standby = !standby_fip.is_empty();
            let held = kept
                .iter()
                .filter(|k| !pair_is_relays_own(&prior_record_json, &k.fip_id, &k.ip))
                .count()
                + usize::from(standby)
                + usize::from(!prior_floating_ip_id.is_empty());
            if held >= MAX_BOUND_ADDRESSES {
                let _ = std::fs::remove_file(&record_path);
                return Err(coded(
                    E_RELAY_ADDRESSES_FULL,
                    format!("this relay already holds {held} addresses, the most it can; nothing was changed"),
                ));
            }
            // THE GUEST-OS HALF (Wave 3c). An L3 is no longer a pure
            // cloud-API operation: attaching a floating IP routes it to
            // the server, but the box does not answer on it until the
            // address is configured on its interface, and that call is
            // Ed25519-signed and runs inside a firewall window opened
            // for this device's address. Both inputs are resolved HERE,
            // before the provider is touched, so a missing helper IP or
            // an unreadable key fails free instead of after an address
            // has been reserved and billed.
            let helper_ip = match trimmed_opt(input.helper_ip.as_ref()) {
                Some(s) => s.to_string(),
                None => require_helper_ip(ctx, operator_id)?,
            };
            let priv_buf = custody_get(ctx, &row.publisher_priv_keystore_alias)?;
            let updated = ctx
                .cli
                .run_assign_fip(
                    AssignFipArgs {
                        record_path: &record_path,
                        token: token.as_str(),
                        helper_ip: &helper_ip,
                        fip_id,
                    },
                    priv_buf.as_slice(),
                )
                // map_rotation_err, NOT a bare string. Since Wave 3c an
                // L3 talks to the mgmt plane, so it can fail in the two
                // ways every other mgmt verb can and the UI must be
                // able to tell them apart: exit 3 is "this relay's
                // software predates address binding" (E_RELAY_TOO_OLD —
                // not retryable, fixed only by re-releasing the box
                // artifact and reprovisioning), and a transport-shaped
                // failure is a stale firewall allowlist
                // (E_HELPER_IP_STALE — re-detect and retry). Mapping
                // both onto an opaque Pricing string put a developer
                // sentence in front of an operator whose UI is in
                // Farsi, with no repair offered. EVERY relay in the
                // field takes the exit-3 path until the human
                // re-release step, so this is the common case, not an
                // edge one.
                .map_err(map_rotation_err)?;
            l3_new_fip_id = record_floating_ip_id(&updated);
            // ARM THE UNWIND, before the record is persisted and before
            // anything downstream can fail. From this line until the
            // history commit, an error anywhere hands this address back
            // — see `unwind_failed_rotation`. Capturing it AFTER the
            // persist would leave a window in which a panic-free error
            // path still leaked a billed address.
            unwind.new_fip_id = l3_new_fip_id.clone();
            unwind.new_public_ip = record_public_ip(&updated);
            unwind.after_record = updated.clone();
            // LIST FIRST, REMOVE ON SUCCESS (review G-6). From the next
            // line the record names the new address while the old one
            // still answers and bills. Nothing else about the move is
            // stored until its end, so an app killed in between would
            // leave the old address on no card. It is listed now and
            // dropped only once it was given back, or the move undone.
            // It is listed as `undo_failed`, never `not_told`: until the
            // re-sign writes the new pack row, the row and the note still
            // carry the old pack, which would read as "confirmed out"
            // for an address every file still names. An app killed here
            // would then offer a plain give-back that cuts everyone off
            // (review RR-1). The history-row step rewrites it to
            // `not_told` once this move's pack is the one that stands.
            if !prior_floating_ip_id.is_empty() && prior_floating_ip_id != l3_new_fip_id {
                ctx.db.add_kept_address(
                    operator_id,
                    crate::operator_db::KeptAddress {
                        kept: "undo_failed".into(),
                        ip: prior_public_ip.clone(),
                        fip_id: prior_floating_ip_id.clone(),
                        at: (ctx.clock)(),
                        files_mirrors: Some(pack_mirror_urls(&row.freshness_mirrors_in_pack)),
                        note_on: crate::addon_notes::ready_gittag_detail(ctx, operator_id).is_some(),
                        ..Default::default()
                    },
                )?;
            }
            ctx.db.update_record_json(operator_id, &updated)?;
        }
        "L1" | "L2" | "L4" | "L5" | "L6" => {
            let updated = ctx
                .cli
                .run_reprovision(ReprovisionArgs {
                    record_path: &record_path,
                    token: token.as_str(),
                    regen_credentials: input.regen_credentials || input.level == "L1",
                    new_sni: trimmed_opt(input.new_sni.as_ref()),
                    new_ws_path: trimmed_opt(input.new_ws_path.as_ref()),
                    new_toolbox_profile: trimmed_opt(input.new_toolbox_profile.as_ref()),
                })
                .map_err(|e| match e {
                    // The record's server runs ANOTHER relay now: the
                    // helper deleted nothing and built nothing. The relay
                    // is left as it was (not `rebuild_failed`).
                    e @ crate::cli_bridge::BridgeError::ServerReused { .. } => map_deploy_err(e),
                    e => WizardError::Pricing(e.to_string()),
                })?;
            // The old server is deleted, so every kept old address is
            // detached from it and answers nowhere. Each becomes a left
            // address, which the card's "Try again" gives back with
            // `release-address` (it works for a detached address).
            let _ = ctx.db.move_kept_to_left(operator_id);

            let rec: RotateRecordForProvision =
                serde_json::from_str(&updated).map_err(StagingError::from)?;
            // An explicit override still wins; otherwise take the
            // persisted V012 value. Before V012 this was a required
            // parameter the UI had no way to supply on a resumed
            // session, so a rotation could fail on "rotation requires
            // helper IP" with no field on screen to satisfy it.
            let helper_ip = match trimmed_opt(input.helper_ip.as_ref()) {
                Some(s) => s.to_string(),
                None => require_helper_ip(ctx, operator_id)?,
            };
            let pub_bytes = B64
                .decode(rec.publisher_pub_key.as_bytes())
                .map_err(|e| WizardError::Pricing(format!("pubkey base64: {e}")))?;
            let pubkey_path = ctx.staging_dir.join(format!("{operator_id}.rotate.pub"));
            let rotate_journal =
                crate::provision_journal::prepare(&ctx.journal_dir, operator_id).ok();
            std::fs::write(&pubkey_path, &pub_bytes)
                .map_err(|e| WizardError::Pricing(format!("write rotation pubkey: {e}")))?;

            let families_owned = rotation_families(&rec);
            let families: Vec<&str> = families_owned.iter().map(|s| s.as_str()).collect();
            // L5's payload. An override wins; otherwise stay where we
            // are. Before Step 10 there was no override to win, which
            // is why L5 rebuilt on the same provider every time.
            let provider = match trimmed_opt(input.new_provider.as_ref()) {
                Some(p) => p,
                None if rec.provider.is_empty() => row.cloud_provider.as_str(),
                None => rec.provider.as_str(),
            };
            if rec.region.is_empty() || rec.server_type.is_empty() {
                let _ = std::fs::remove_file(&pubkey_path);
                return Err(WizardError::Pricing(
                    "rotation record missing region/server_type".into(),
                ));
            }
            // L4's payload, with the same override-or-keep rule.
            let region = trimmed_opt(input.new_region.as_ref()).unwrap_or(rec.region.as_str());
            // L5's, same rule again. Guarded above for L5, so the
            // fallback only ever serves the rungs that stay put.
            let server_type =
                trimmed_opt(input.new_server_type.as_ref()).unwrap_or(rec.server_type.as_str());
            // THE TWO-CREDENTIAL SPLIT, and the whole reason L5 works
            // at all. `reprovision` above ran on `token` — the stored
            // credential, which belongs to the provider being LEFT, and
            // is the only thing that can delete that server. The create
            // below runs against a different account entirely, so it
            // takes the credential the operator supplied for it.
            //
            // Every other rung stays on one provider and keeps using
            // the stored token for both legs.
            // Zeroizing like the stored one: a second provider's API
            // key is the same class of secret as the first, and the
            // rung's whole point is that both are in memory at once.
            let provision_token: Zeroizing<String> =
                match trimmed_opt(input.new_provider_token.as_ref()) {
                    Some(t) if input.level == "L5" => Zeroizing::new(t.to_string()),
                    _ => token.clone(),
                };

            let toolbox_profile = trimmed_opt(input.new_toolbox_profile.as_ref())
                .or_else(|| {
                    if rec.toolbox_profile.is_empty() {
                        None
                    } else {
                        Some(rec.toolbox_profile.as_str())
                    }
                })
                .unwrap_or("iran-default");
            let mut provisioned = ctx
                .cli
                .run_provision(
                    ProvisionArgs {
                        provider,
                        region,
                        server_type,
                        toolbox_profile,
                        families,
                        helper_ip: &helper_ip,
                        pubkey_file: &pubkey_path,
                        token: provision_token.as_str(),
                        dry_run: false,
                        existing_server_id: "",
                        // THE ROTATION'S ACTUAL PAYLOAD, for L2.
                        //
                        // `reprovision` computed a fresh cover host
                        // (provider.NextCoverSNI, excluding the one this
                        // relay is advertising today) and wrote it into
                        // the record we just deserialized. `provision`
                        // seeds its own pick on the derived server name,
                        // which is a pure function of (publisher key,
                        // region) and is unchanged by a rebuild — so
                        // omitting this hands the relay back the exact
                        // host it was rotated off, and then rewrites the
                        // record to agree, making the reversion
                        // invisible. An operator would burn a relay,
                        // pay for a full rebuild, and get the blocked
                        // SNI back.
                        //
                        // EXCEPT when the region moved (L4/L5). The
                        // cover host `reprovision` picked is drawn from
                        // the OLD region's peering neighbourhood
                        // (publisher/deploy/sni, rule R6), and carrying
                        // it to a box in a different neighbourhood
                        // recreates the Wave-2 bug one relay at a time:
                        // a TLS destination that does not belong
                        // anywhere near the address it is advertised
                        // from. Empty here means "pick for where this
                        // box actually is", which is what provision
                        // does, seeded on the derived server name — a
                        // function of (publisher key, region), so the
                        // new region genuinely yields a new pick.
                        cover_sni: if region == rec.region {
                            &rec.cover_sni
                        } else {
                            ""
                        },
                        // Same reasoning as provision_run: the rotation
                        // only writes the record back on success, so a
                        // kept half-built box would be invisible to the
                        // app and still billing.
                        rollback_on_failure: true,
                        // Journalled like a first setup, so a rebuild
                        // killed half way is found by the account check.
                        journal_path: rotate_journal.as_deref(),
                        cancel_file: None,
                    },
                    on_progress,
                )
                // THE POINT OF NO RETURN HAS ALREADY BEEN PASSED.
                //
                // `reprovision` above deleted the server and does not
                // re-create. If the build fails here the relay is gone,
                // and nothing downstream will say so: the record write
                // and `mark_provisioned` are below this line, and
                // `unwind_failed_rotation` only restores the record —
                // which, restored, names the deleted server as if it
                // were live.
                //
                // So record the destruction before returning. The row
                // is the only thing that outlives this call, and an
                // operator who is shown a live relay that does not
                // exist will spend their next attempt debugging
                // "network trouble" against a machine that is gone.
                //
                // Only for the rungs that actually destroy: L1 and L2
                // share this arm and their reprovision is a rebuild of
                // the same relay in the same place, but they too have
                // no server after a failed provision — the delete has
                // happened either way. The status is about the WORLD,
                // not about which rung asked.
                .map_err(|e| {
                    let _ = ctx.db.mark_rebuild_failed(operator_id);
                    WizardError::Pricing(format!(
                        "the old server was deleted and the replacement could not be built: {e}. \
                         This relay no longer exists — there is nothing left to retry against and no \
                         way back to the old server. Build a new relay, and check what is still on \
                         your cloud account before you do: a half-built server or an SSH key left \
                         behind will keep billing and can block the next build"
                    ))
                })?;
            if input.level == "L2" {
                provisioned = apply_l2_route_param_overrides(
                    &provisioned,
                    input.new_sni.as_ref(),
                    input.new_ws_path.as_ref(),
                )?;
            }
            let _ = std::fs::remove_file(&pubkey_path);
            // A reserved address survives the rebuild on the account
            // but not in the record, and a field the record has lost is
            // a field no teardown or release path can act on. See
            // carry_floating_ip_forward.
            let (provisioned, fip_warning) = carry_floating_ip_forward(
                &provisioned,
                &prior_floating_ip_id,
                provider == rec.provider,
                region == rec.region,
            );
            if let Some(w) = fip_warning {
                let code = if provider != rec.provider {
                    "fip_other_provider"
                } else if region == rec.region {
                    "fip_not_attached"
                } else {
                    "fip_other_location"
                };
                warnings.push(code, &prior_floating_ip_id, w);
            }
            // The standby address (add-on 1) is a second Floating IP the
            // rebuild leaves on the account, billing, and drops from the
            // record. Carried the same way, so removal and relay delete
            // can still release it and every later pack keeps the same
            // commitment. See carry_standby_forward.
            let (provisioned, standby_warning) = carry_standby_forward(
                &provisioned,
                &prior_record_json,
                provider == rec.provider,
                region == rec.region,
            );
            if let Some(w) = standby_warning {
                let code = if provider != rec.provider {
                    "standby_other_provider"
                } else if region == rec.region {
                    "standby_not_attached"
                } else {
                    "standby_other_location"
                };
                let standby_fip = serde_json::from_str::<serde_json::Value>(&prior_record_json)
                    .ok()
                    .and_then(|v| {
                        v.get("standby")
                            .and_then(|s| s.get("floating_ip_id"))
                            .and_then(|f| f.as_str())
                            .map(str::to_string)
                    })
                    .unwrap_or_default();
                warnings.push(code, &standby_fip, w);
            }
            ctx.db.update_record_json(operator_id, &provisioned)?;
            // The new box has a new management certificate. Every mgmt
            // call reads it from the record, but the column is what
            // says which box each person's credentials were minted on
            // (V016 `creds_box_fp`): left stale, a rebuild would look
            // like nothing happened and "Renew everyone's files" would
            // never be offered. The box is built either way, so a
            // partial field set is a warning, not a failure.
            if let Err(e) = persist_mgmt_plane_if_present(ctx, operator_id, &provisioned) {
                warnings.push(
                    "mgmt_key_not_recorded",
                    "",
                    format!("could not record the new server's management key: {e}"),
                );
            }
            ctx.db.mark_provisioned(operator_id, (ctx.clock)())?;
            crate::provision_journal::remove(&ctx.journal_dir, operator_id);
            // L5 ONLY: the relay now lives on the new provider, so the
            // credential the app manages it with has to be the new
            // provider's too. Until this runs the operator owns a box
            // that every later screen — pricing, list-server-types,
            // decommission, the next rotation — would address with the
            // OLD provider's token, i.e. a relay the app can see and
            // cannot touch.
            //
            // Ordered deliberately after the record write: the box
            // exists from `run_provision` onward, and between these two
            // statements the truthful state is "new server, old
            // credential". Re-sealing first would invert that into
            // "credential for a server the record does not yet name",
            // which is the shape that strands boxes.
            //
            // NOT via `store_cloud_token`: that helper re-serialises
            // the record through `PreProvisionRecord`, which on a
            // provisioned operator would silently truncate the full
            // OperatorRecord — server id, address, mgmt port — down to
            // the pre-provision subset. The provider field is already
            // correct here; it came back from `provision` itself.
            if input.level == "L5" {
                let alias = cloud_alias(operator_id);
                custody_put(ctx, &alias, provision_token.as_bytes())?;
                ctx.db.update_token_alias(operator_id, &alias)?;
                ctx.db.set_cloud_provider(operator_id, provider)?;
            }
        }
        // FRP-9 L7: cdn_fronted public-path rotation. The visible
        // /r/<hex> path changes; hostname + origin path unchanged.
        // Requires re-sign because public_path → ws_path_fp tag
        // changes.
        "L7_CDN_PATH" => {
            let front_id = input
                .cdn_front_id
                .ok_or_else(|| WizardError::Cdn("L7_CDN_PATH requires cdn_front_id".into()))?;
            let account_id = require_rotate_param(input.cdn_account_id.as_ref(), "cdn_account_id")?;
            let new_path = input.cdn_new_public_path.clone().unwrap_or_default();
            let _res = rotate_cdn_path(
                ctx,
                &RotateCdnPathInput {
                    front_id,
                    account_id,
                    new_public_path: new_path,
                },
            )?;
        }
        // FRP-9 L8: cdn_fronted hostname rotation. The hostname
        // changes; public path unchanged. Requires re-sign because
        // host:/sni:/public_domain: tags change.
        "L8_CDN_HOSTNAME" => {
            let front_id = input
                .cdn_front_id
                .ok_or_else(|| WizardError::Cdn("L8_CDN_HOSTNAME requires cdn_front_id".into()))?;
            let new_hostname =
                require_rotate_param(input.cdn_new_hostname.as_ref(), "cdn_new_hostname")?;
            let origin_ipv4 =
                require_rotate_param(input.cdn_new_origin_ipv4.as_ref(), "cdn_new_origin_ipv4")?;
            let origin_ipv6 = input.cdn_new_origin_ipv6.clone().unwrap_or_default();
            let _res = rotate_cdn_hostname(
                ctx,
                &RotateCdnHostnameInput {
                    front_id,
                    new_hostname,
                    origin_ipv4,
                    origin_ipv6,
                },
            )?;
        }
        // FRP-9 L9: cdn_fronted origin-only rotation. Per
        // supplement §14.4 this MUST NOT re-sign the RelayPack —
        // every public-surface field is byte-identical, the
        // censor sees nothing. We commit a history row with a
        // dedicated reason tag so the audit view distinguishes
        // it from L1–L8.
        "L9_CDN_ORIGIN" => {
            let front_id = input
                .cdn_front_id
                .ok_or_else(|| WizardError::Cdn("L9_CDN_ORIGIN requires cdn_front_id".into()))?;
            let origin_ipv4 =
                require_rotate_param(input.cdn_new_origin_ipv4.as_ref(), "cdn_new_origin_ipv4")?;
            let origin_ipv6 = input.cdn_new_origin_ipv6.clone().unwrap_or_default();
            let _res = rotate_cdn_origin(
                ctx,
                &RotateCdnOriginInput {
                    front_id,
                    new_origin_ipv4: origin_ipv4,
                    new_origin_ipv6: origin_ipv6,
                },
            )?;
            let _ = std::fs::remove_file(&record_path);
            on_progress(ProgressEvent {
                step: "rotate_provider_done".into(),
                message: "level=L9_CDN_ORIGIN (origin-only, no re-sign)".into(),
                ts: String::new(),
                extra: Default::default(),
            });
            // Record a history row WITHOUT re-signing. The
            // signed_sbp_id slot is zero so downstream readers
            // can distinguish L9 from re-signed rotations.
            let now = (ctx.clock)();
            let _ = ctx.db.record_origin_only_rotation(
                operator_id,
                now,
                &format!("{} | {}", input.level, input.reason),
            );
            on_progress(ProgressEvent {
                step: "rotate_done".into(),
                message: "L9_CDN_ORIGIN: origin re-pointed; RelayPack unchanged".into(),
                ts: String::new(),
                extra: Default::default(),
            });
            return Ok(RotateExecuteOutput {
                level: input.level.clone(),
                signed_sbp_id: 0,
                bind_result: crate::cli_bridge::BindResult::default(),
                signed_at_unix: now,
                warnings: warnings.text,
                // L9 re-points a CDN origin; no address is vacated.
                prior_address_still_serves: None,
                warning_codes: warnings.code,
                warning_reasons: warnings.reason,
                note_outcome: String::new(),
                note_reason: String::new(),
                prior_address_kept: None,
                prior_address_kept_why: String::new(),
            });
        }
        other => {
            let _ = std::fs::remove_file(&record_path);
            return Err(WizardError::Pricing(format!(
                "unsupported rotation level {other}"
            )));
        }
    }
    let _ = std::fs::remove_file(&record_path);

    on_progress(ProgressEvent {
        step: "rotate_provider_done".into(),
        message: format!("level={}", input.level),
        ts: String::new(),
        extra: Default::default(),
    });

    on_progress(ProgressEvent {
        step: "rotate_bind_start".into(),
        message: "re-signing RelayPack".into(),
        ts: String::new(),
        extra: Default::default(),
    });

    // Re-sign the RelayPack using the same flow as FRP-4b's
    // sign_relaypack — it reads the publisher key from custody.
    //
    // The phase MUST be the same constant the initial sign used. It
    // was literal "V1.5" here while the wizard's first sign was
    // "V1.6", so every rotation silently downgraded the pack's phase
    // and re-closed RP004 / RP021 on the recipient.
    //
    // The relay is asked who it is before the signature on every rung
    // but one. The address swap moves the ADDRESS, which the record
    // carries and the relay's identity does not, and its 15-second
    // budget (below) is its whole value — so it may reuse the identity
    // already learned from this relay. The rebuild rungs get a new
    // relay with new keys and must ask.
    let identity_freshness = if input.level == "L3" {
        crate::relay_identity::Freshness::AllowCached
    } else {
        crate::relay_identity::Freshness::Fresh
    };
    let bind = sign_relaypack_with(
        ctx,
        operator_id,
        crate::phase::RELAYPACK_PHASE,
        &ctx.staging_dir,
        crate::relay_identity::RESIGN_PUBLISHER_NAME,
        identity_freshness,
        on_progress,
    )?;

    // THE L3 WALL-CLOCK BUDGET.
    //
    // Ported from the Go executor (`rotation.L3FastPathBudget`, 15s),
    // which the Rust path did not have. L3 is the floating-IP swap: the
    // rung whose entire value is that a burned address is replaced
    // faster than a censor can react and faster than a user gives up.
    // A 90-second "fast path" is not a fast path — it is an outage the
    // operator was not warned about — so overrunning the budget is a
    // FAILED rotation, not a slow success.
    //
    // Checked here, before the history transaction, for the same reason
    // Go checks it before its commit: the new bundle must not be
    // published as active once we already know the invariant broke. The
    // re-sign itself has already happened and cannot be unwound; that
    // is why the message says what state the operator is in rather than
    // pretending nothing changed.
    //
    // The message used to name the prior address and say it stood. It
    // says only the time now: what stands is decided by the undo that
    // follows (it may leak the new address, or be unable to put the old
    // state back), and the error code that wraps it says which.
    if input.level == "L3" && l3_budget_exceeded(started.elapsed()) {
        unwind.cause = Some(("over_budget".into(), String::new()));
        // Nothing about what stands: the undo that follows decides that,
        // and the error's code says it (UNDO-LEAKED).
        return Err(WizardError::Pricing(format!(
            "the address swap took {}s, over the {}s budget",
            started.elapsed().as_secs(),
            L3_FAST_PATH_BUDGET.as_secs(),
        )));
    }

    // Re-publish the freshness document.
    //
    // THIS USED TO BE L7/L8 ONLY, and the comment justifying that said
    // L1–L6 could keep the existing document because the recipient's
    // connection parameters were unchanged. That was never true of the
    // document: its payload is `current_bundle_sha256` plus the URL of
    // the bundle carrying it, and EVERY rung above re-signs the pack.
    // A rotation that re-signs without re-publishing leaves the
    // document naming a digest that no longer exists, so every
    // recipient checks, sees nothing new, and keeps dialling the relay
    // that was just rotated away from — the exact failure Step 8 exists
    // to remove.
    //
    // The gate is what the pack ACTUALLY CARRIES, not what is
    // configured. `sign_relaypack` has just stamped it. A pack with no
    // mirrors cannot be repaired over the network no matter how many
    // endpoints the publisher adds afterwards, so the rotation says so
    // and completes; a pack WITH mirrors must reach them, and failing
    // to is a hard error, because the alternative is an operator
    // closing this screen believing a fleet will heal itself. Except
    // once a document naming the new pack may have left the device:
    // then the shortfall is a warning, never an undo (see
    // `publish_freshness_after_rotate`).
    //
    // Per supplement §14.4 the L9 origin-only path early-returns before
    // this point: nothing was re-signed, so the existing document is
    // still exactly true.
    //
    // B2 (specs/update-ladder-v2.md §6.1): a relay with a GitHub note
    // switch on publishes too. Its full note carries the note document
    // and the pack, so people learn of the rotation with no mirror at
    // all (an L3 move or a switch to the standby; after a rebuild the
    // credentials are new and they need a file anyway).
    let pack_mirrors = ctx.db.get(operator_id)?.freshness_mirrors_in_pack;
    let pack_has_mirrors = !crate::freshness::parse_mirrors_json(&pack_mirrors).is_empty();
    // What the files people HOLD name, from the row read before the
    // re-sign. A publisher who removed a refresh address since the last
    // signing gets a new pack with none (below the floor of two), while
    // the files out there still name them (review REV2-1).
    let prior_pack_had_mirrors =
        !crate::freshness::parse_mirrors_json(&row.freshness_mirrors_in_pack).is_empty();
    let has_note_switch = crate::addon_notes::note_switch(ctx, operator_id)
        .is_some_and(|r| r.state == crate::addons::AddonState::Ready);
    let ran_publish = pack_has_mirrors || has_note_switch;
    let mut published = if ran_publish {
        // L7/L8 collect the bundle URL on the rotation form; every
        // other rung uses the one already stored. Either way it is
        // persisted, so the freshness panel and the rotation path
        // cannot disagree about where the pack lives.
        let signed_url = trimmed_opt(input.freshness_signed_sbp_url.as_ref()).unwrap_or("");
        publish_freshness_after_rotate(
            ctx,
            operator_id,
            signed_url,
            pack_has_mirrors,
            has_note_switch,
            on_progress,
        )?
    } else {
        on_progress(ProgressEvent {
            step: "publish_freshness_skipped".into(),
            message: "the pack recipients hold carries no refresh address; they will not learn about this rotation over the network".into(),
            ts: String::new(),
            extra: Default::default(),
        });
        RotatePublish::default()
    };
    if prior_pack_had_mirrors && !pack_has_mirrors && published.shortfall.is_none() {
        published.shortfall = Some(Shortfall {
            code: "mirrors_skipped",
            reason: "too_few_providers".into(),
            text: "the files people hold name refresh addresses, and the new pack names none because fewer than two companies are left among them, so nothing was sent to them; people whose file reaches only those addresses will not learn about this rotation".into(),
            undone: "The files people hold name refresh addresses, and the new pack would name none, because fewer than two companies are left among them (too_few_providers). Nothing could tell those people about the new address. Add a second refresh address of another company, then try again.".into(),
            may_have_left: matches!(published.note_outcome.as_str(), "written" | "unconfirmed"),
            err: None,
        });
    }
    // A shortfall undoes the move only while the move CAN be undone (an
    // L3: the new address is given back) and nothing naming the new
    // pack can have left the device (L1). A rebuild rung has deleted
    // its old server and an L7/L8 has changed the CDN: an error there
    // would leave a record and a signed pack the history never learns
    // of (review REV2-3), so the shortfall is a warning.
    let shortfall = published.shortfall.take();
    // The note's warning first, as the result has always listed them.
    warnings.append(std::mem::take(&mut published.warnings));
    if let Some(s) = shortfall {
        if s.may_have_left || input.level != "L3" {
            on_progress(ProgressEvent {
                step: "publish_freshness_short".into(),
                message: s.reason.clone(),
                ts: String::new(),
                extra: Default::default(),
            });
            warnings.push(s.code, &s.reason, s.text);
        } else {
            unwind.cause = Some((s.code.to_string(), s.reason));
            return Err(s.err.unwrap_or(WizardError::Pricing(s.undone)));
        }
    }
    // The refresh addresses the files people hold name (review G-3): one
    // replaced since the last signing may take the document, but nobody's
    // file polls it.
    let files_mirrors = pack_mirror_urls(&row.freshness_mirrors_in_pack);
    let files_took = published.took.iter().filter(|u| files_mirrors.contains(u)).count() as i64;
    let note_outcome = published.note_outcome.clone();
    let note_reason = published.note_reason.clone();

    // THE KEEP RULE (design-2G D4, L1A-UNCONFIRMED; D-A, D-B and D-B2 of
    // 2026-12-09). People inside learn the new address only from the
    // relay's GitHub note or a refresh address. When the relay has such a
    // way to tell them and the update is not confirmed out, giving the
    // old address back cuts off everyone still on it, and they cannot be
    // reached to be told. So the old address is KEPT: it keeps answering,
    // the card lists it, and only the person gives it back. A skipped
    // release costs one address; a wrong one cuts people off.
    //
    // Confirmed out is decided by `carriers_verdict`, the card's rule,
    // from this event's own facts: every carrier that is on must be
    // confirmed, only one that brought the pack itself counts, and one
    // asked address that does not bring it spoils the refresh side.
    //
    // A relay with no way to tell anybody (no switch, no refresh address
    // anywhere) gives the old address back as before (D5): the sheet
    // already says every file stops working.
    // No `?` from here to the keep decision: a document may have left,
    // and an error now would undo the move. A row that cannot be read
    // reads as no upload, endpoints that cannot be read as an asked
    // address that never confirms (R2R-4 (4)).
    let row_now = ctx.db.get(operator_id).ok();
    let pack_url_now = row_now.as_ref().map(|r| r.freshness_pack_url.clone()).unwrap_or_default();
    let pack_now = signed_pack_of(ctx, operator_id);
    let (eps_now, eps_read) = endpoints_now(ctx, operator_id);
    // What may bring the pack is read as on the card, after this event's
    // look wrote its fact (L1). What brings it now is THIS event's own
    // word (below).
    let mut facts_now = row_now
        .as_ref()
        .map(|r| pack_facts(ctx, operator_id, r, &eps_now, &pack_now))
        .unwrap_or_default();
    let note_carrier = if !has_note_switch {
        NoteCarrier::Off
    } else {
        // A note that only names the download address counts when THIS
        // event's look saw the pack there and the note names the current
        // address (Q2), as for R2 and Pages below.
        let seen = published.pack_seen == "yes"
            && !published.note_pack_url.is_empty()
            && published.note_pack_url == pack_url_now;
        let wrote = match (note_outcome.as_str(), published.note_pack_inside) {
            ("written", true) => NoteWrote::PackInside,
            ("written", false) => NoteWrote::PackNotInside { seen },
            _ => NoteWrote::NotConfirmed,
        };
        let d = crate::addon_notes::ready_gittag_detail(ctx, operator_id).unwrap_or_default();
        note_carrier_of(&d, wrote, &pack_now, &facts_now)
    };
    let refresh_carrier = {
        let mut polled = polled_now(ctx, operator_id, &files_mirrors, has_note_switch, &eps_now);
        if !eps_read && (has_note_switch || !files_mirrors.is_empty()) {
            polled.push(String::from(ASKED_NOT_KNOWN));
        }
        // What brings the pack now is THIS event's own word: the Google
        // rows it uploaded with the pack inside, and the R2 or Pages rows
        // it uploaded to when its look saw the pack (D-P4).
        let facts = &mut facts_now;
        let expired = pack_now.expired;
        facts.bringing = if expired {
            Vec::new()
        } else {
            let mut b = published.google_inside.clone();
            if published.pack_seen == "yes" {
                b.extend(facts.pointers.iter().cloned());
            }
            b
        };
        refresh_carrier(&polled, facts, publish_uploads(&eps_now, &pack_url_now), |u| {
            published.took.iter().any(|t| t == u)
        })
    };
    let (confirmed_out, wait_word) = carriers_verdict(note_carrier, refresh_carrier);
    if ran_publish {
        // From here on a document naming the new pack may have left
        // the device: no later error may undo the move.
        unwind.published = true;
        // What went out, for the error of a move that stands with no
        // history row (NOT-RECORDED-FACTS), from the same verdict as the
        // keep rule and the card (review D-C2): `written` and
        // `mirrors_ok` ("it went out") only when the update is confirmed
        // out. Otherwise what was raw good news becomes `unconfirmed` and
        // `mirrors_unconfirmed` ("it may not have gone out"). The refresh
        // word counts only the addresses the files name (review RR-6).
        unwind.confirmed_out = confirmed_out;
        unwind.wait_none = !confirmed_out && wait_word == "none";
        unwind.note_word = if !has_note_switch {
            String::new()
        } else if note_outcome == "written" && !confirmed_out {
            "unconfirmed".into()
        } else {
            note_outcome.clone()
        };
        unwind.mirrors_word = if pack_has_mirrors || prior_pack_had_mirrors {
            if confirmed_out && !files_mirrors.is_empty() {
                // Every address the files name took it (the rule).
                "mirrors_ok".into()
            } else if published.mirrors_floor > 0 && files_took >= published.mirrors_floor {
                // Enough took it, and the rule still says not confirmed
                // (a pointer, or an asked address that did not take it).
                "mirrors_unconfirmed".into()
            } else if !files_mirrors.is_empty() && files_mirrors.iter().all(|u| published.took.contains(u)) {
                // NOT-RECORDED-SHORT-WORD (RR-5): every address the files
                // name took it; only the rule (a pointer, an address the
                // floor counted) does not confirm. Not "short".
                "mirrors_unconfirmed".into()
            } else if files_took >= 1 {
                "mirrors_short".into()
            } else if published.held.iter().any(|u| files_mirrors.contains(u)) {
                // Sent with no answer: one may hold it (review G-8).
                "mirrors_unconfirmed".into()
            } else {
                "mirrors_none".into()
            }
        } else {
            String::new()
        };
    }
    let has_carrier = has_note_switch || pack_has_mirrors || prior_pack_had_mirrors;
    let keep_old = input.level == "L3"
        && !prior_floating_ip_id.is_empty()
        && prior_floating_ip_id != l3_new_fip_id
        && has_carrier
        && !confirmed_out;
    // The first carrier that is not confirmed.
    let keep_why = if !keep_old {
        ""
    } else if note_carrier != NoteCarrier::Off && note_carrier != NoteCarrier::Confirmed {
        match note_outcome.as_str() {
            "unconfirmed" => "note_unconfirmed",
            "not_signed" => "note_not_signed",
            // Written with the pack inside, and still people cannot
            // open it (`people_before`, `people_behind`).
            "written" if published.note_pack_inside => "note_people_need_files",
            // Written, but the note only names the pack address (D-B).
            "written" => "note_no_pack",
            _ => "note_not_written",
        }
    } else if wait_word == "pack" {
        // Only the file at the download address is missing (D-P5).
        "pack_not_seen"
    } else {
        "mirrors_unconfirmed"
    };

    let now = (ctx.clock)();

    // WHAT THIS ROTATION DID TO THE PACK IT IS ABOUT TO SUPERSEDE.
    //
    // Computed HERE, from the pre-rotation record, because after this
    // call nothing can recover it: the L3 release leg below hands the
    // old address back, and the rebuild rungs deleted their box before
    // we ever got here. `revert_to_previous_sbp` reads the verdict off
    // this row and refuses when it says the previous relay is gone.
    //
    // The L3 input is the same fact `prior_address_still_serves` reports
    // to the UI further down: an empty prior floating-IP id means the
    // relay was on the server's own primary address, which the provider
    // will not release, so it keeps answering and the superseded pack
    // keeps working. Deliberately NOT conditioned on whether the release
    // leg below succeeds — a release that fails leaves the address
    // reserved and billing, which the operator is being told to go and
    // clean up, so it is not something a revert may lean on.
    let prior_address_survives_l3 =
        input.level == "L3" && prior_floating_ip_id.is_empty() && !prior_public_ip.is_empty();
    let fate = prior_pack_fate(&input.level, prior_address_survives_l3, keep_old);

    // Persist the rotation in the V003 history table. One transaction,
    // three statements, this process the only writer — see
    // `OperatorDb::record_rotated_sbp` for what that does and does not
    // cover.
    #[cfg(test)]
    if TEST_FAIL_HISTORY_INSERT.with(|c| c.get()) {
        return Err(WizardError::Db(crate::operator_db::DbError::NotFound(operator_id)));
    }
    let new_sbp_id = ctx.db.record_rotated_sbp(
        operator_id,
        now,
        &bind.sbp_path,
        &bind.sbp_sha256,
        &bind.relay_pack_id,
        bind.shared_risk_edges.max(0),
        &format!("{} | {}", input.level, input.reason),
        &fate,
    )?;
    // An address kept by an undo that could not put things back may be
    // called safe once this move's update is confirmed out: this move's
    // update is the first since then that names the address that stands
    // (review G-1).
    if let Ok(kept) = ctx.db.kept_addresses(operator_id) {
        if kept.iter().any(|k| k.kept == "undo_failed") {
            let kept: Vec<crate::operator_db::KeptAddress> = kept
                .into_iter()
                .map(|mut k| {
                    if k.kept == "undo_failed" {
                        k.kept = "not_told".into();
                    }
                    k
                })
                .collect();
            let _ = ctx.db.set_kept_addresses(operator_id, &kept);
        }
    }

    // RELEASE THE ADDRESS THE RELAY MOVED OFF — after the commit,
    // never before.
    //
    // Hetzner keeps both addresses attached across an L3 (the adapter
    // deliberately does not detach), which is the rotation's safety
    // property: between the swap and this line the relay answers on
    // BOTH, so a failure anywhere in between leaves every distributed
    // pack working. It is also why this leg is mandatory rather than
    // cosmetic. Without it the old address stays attached, stays
    // billing, and keeps serving — while `pub.danger.address.confirm.old_ip`
    // and `pub.danger.address.done.body` both tell the operator it does
    // not. One of the two had to change; this is the one that should.
    //
    // Failures here cost money, not connectivity, so they are warnings
    // on the result rather than a failed rotation: the pack is signed
    // and committed and undoing that to tidy up a billing resource
    // would be the wrong trade.
    let mut prior_address_kept: Option<String> = None;
    if keep_old {
        // The release leg is skipped. The entry is what makes the
        // address visible on the card; if it cannot be saved, the
        // address still answers and only the listing failed, which the
        // warning says.
        let saved = ctx.db.add_kept_address(
            operator_id,
            crate::operator_db::KeptAddress {
                kept: "not_told".into(),
                ip: prior_public_ip.clone(),
                fip_id: prior_floating_ip_id.clone(),
                at: now,
                files_mirrors: Some(files_mirrors.clone()),
                note_on: has_note_switch,
                ..Default::default()
            },
        );
        if let Err(e) = saved {
            warnings.push(
                "prior_address_not_released",
                &prior_floating_ip_id,
                format!(
                    "the previous address (floating IP {prior_floating_ip_id}) was kept because the update is not confirmed out, and could not be listed on the relay's card: {e}"
                ),
            );
        }
        prior_address_kept = Some(prior_public_ip.clone());
    } else if input.level == "L3" && !prior_floating_ip_id.is_empty() && prior_floating_ip_id != l3_new_fip_id
    {
        let release_path = ctx
            .staging_dir
            .join(format!("{operator_id}.release.record.json"));
        // Past the history commit an error here must not fail the
        // rotation: it is said like a release that could not be staged.
        let current = ctx
            .db
            .get(operator_id)
            .map(|r| r.operator_record_json)
            .map_err(|e| std::io::Error::other(e.to_string()));
        match current.and_then(|c| std::fs::write(&release_path, c.as_bytes())) {
            Ok(()) => {
                // Signed since Wave 3c, for the same reason the assign
                // leg is: the relay has to be told to DROP the address
                // before the provider may hand it to another customer.
                // A failure to resolve either input becomes a warning
                // rather than an error — the pack is already signed and
                // committed at this point, and the cost of a missed
                // release is a billing line, not connectivity.
                let helper_ip = match trimmed_opt(input.helper_ip.as_ref()) {
                    Some(s) => Ok(s.to_string()),
                    None => require_helper_ip(ctx, operator_id),
                };
                let signing = helper_ip.and_then(|ip| {
                    custody_get(ctx, &row.publisher_priv_keystore_alias).map(|k| (ip, k))
                });
                let released = match signing {
                    Ok((helper_ip, priv_buf)) => ctx
                        .cli
                        .run_release_fip(
                            crate::cli_bridge::ReleaseFipArgs {
                                record_path: &release_path,
                                token: token.as_str(),
                                helper_ip: &helper_ip,
                                fip_id: &prior_floating_ip_id,
                                fip_address: &prior_public_ip,
                            },
                            priv_buf.as_slice(),
                        )
                        .map_err(|e| e.to_string()),
                    Err(e) => Err(e.to_string()),
                };
                match released {
                    Ok(outcome) => {
                        // Given back: off the card (listed since the
                        // record moved, review G-6).
                        drop_kept_entry(ctx, operator_id, &prior_floating_ip_id);
                        // The helper's own words: no code.
                        for w in outcome.warnings {
                            warnings.raw(w);
                        }
                        if !outcome.record_json.is_empty() {
                            let _ = ctx.db.update_record_json(operator_id, &outcome.record_json);
                        }
                    }
                    // NOT "still attached": by this point the unassign
                    // has usually succeeded and only the delete failed,
                    // so the address is detached but still RESERVED —
                    // which is the half that bills. Saying "attached"
                    // sends the operator looking at the server, where
                    // they find nothing wrong. Observed on hardware
                    // 2026-08-18.
                    Err(e) => warnings.push(
                        "prior_address_not_released",
                        &prior_floating_ip_id,
                        format!(
                            "the previous address (floating IP {prior_floating_ip_id}) was NOT released — it is still reserved and still billing, whether or not it is still attached: {e}"
                        ),
                    ),
                }
                let _ = std::fs::remove_file(&release_path);
            }
            Err(e) => warnings.push(
                "prior_address_release_not_staged",
                &prior_floating_ip_id,
                format!(
                    "the previous address (floating IP {prior_floating_ip_id}) is still attached and still billing — could not stage the release: {e}"
                ),
            ),
        }
    }

    on_progress(ProgressEvent {
        step: "rotate_done".into(),
        message: format!("signed_sbps id={new_sbp_id}"),
        ts: String::new(),
        extra: Default::default(),
    });

    // An L3 that moved off the server's own primary address leaves that
    // address answering forever: the release leg above never runs, and
    // the provider does not allow releasing a primary IP at all. Say so,
    // rather than let the success copy claim it stopped serving.
    let prior_address_still_serves =
        if input.level == "L3" && prior_floating_ip_id.is_empty() && !prior_public_ip.is_empty() {
            Some(prior_public_ip.clone())
        } else {
            None
        };

    Ok(RotateExecuteOutput {
        level: input.level.clone(),
        signed_sbp_id: new_sbp_id,
        bind_result: bind,
        signed_at_unix: now,
        warnings: warnings.text,
        prior_address_still_serves,
        warning_codes: warnings.code,
        warning_reasons: warnings.reason,
        note_outcome,
        note_reason,
        prior_address_kept,
        prior_address_kept_why: keep_why.to_string(),
    })
}

/// What [`publish_freshness_after_rotate`] tells the rotation.
#[derive(Debug, Default)]
struct RotatePublish {
    warnings: Warnings,
    /// See `RotateExecuteOutput::note_outcome`.
    note_outcome: String,
    note_reason: String,
    /// The note written in this event held the signed pack itself (D-B).
    note_pack_inside: bool,
    /// The download address the note's document names ('' when none):
    /// with the pack not inside, a phone fetches the pack there (Q2).
    note_pack_url: String,
    /// The pack names refresh addresses (or the files people hold do)
    /// and the update did not reach enough of them. The rotation decides
    /// by rung whether this is a warning or undoes the move.
    shortfall: Option<Shortfall>,
    /// The public addresses of the refresh addresses that took the
    /// document. Only those the files people hold name count (review
    /// G-3, RR-6), and only those that bring the pack confirm (D-B).
    took: Vec<String>,
    /// The public addresses of the refresh addresses that may hold the
    /// document although they did not confirm it (design-2G D3): kept
    /// apart from `took`, because such an address never confirms.
    held: Vec<String>,
    /// The floor the report compared the count of `took` to (0 when no
    /// upload ran).
    mirrors_floor: i64,
    /// What this event's look at the download address answered
    /// (`PublishReport::pack_seen`; '' not looked).
    pack_seen: String,
    /// The public addresses of the Google channel rows that took the
    /// document with the signed pack inside (KEPT-GOOGLE-FIT).
    google_inside: Vec<String>,
}

/// A refresh-address shortfall of one rotation.
#[derive(Debug)]
struct Shortfall {
    /// `mirrors_short`, `mirrors_blocked` or `mirrors_skipped`.
    code: &'static str,
    reason: String,
    /// The warning text when the move is kept.
    text: String,
    /// The cause when the move is undone, said after "The address was
    /// not changed.", with the next step.
    undone: String,
    /// A document naming the new pack may have left the device (a
    /// mirror took it, or the GitHub note was written or may have been).
    may_have_left: bool,
    /// The error to undo with instead of `undone`, when the publish
    /// itself failed: its code (a locked key store, say) is the next step.
    err: Option<WizardError>,
}

/// What the event did to the GitHub note, from the write itself:
/// (`note_outcome`, `note_reason`). Read only for a relay whose switch
/// is on.
pub(crate) fn note_outcome_of(report: &crate::freshness::PublishReport) -> (&'static str, String) {
    if !report.note_signed {
        let reason = if !report.note_sign_code.is_empty() {
            report.note_sign_code.clone()
        } else if !report.blocked_reason.is_empty() {
            report.blocked_reason.clone()
        } else {
            "sign_failed".to_string()
        };
        return ("not_signed", reason);
    }
    match &report.gittag_write {
        // The switch was on when the rotation looked, and no write ran:
        // nothing went out.
        None => ("not_written", "not_on".to_string()),
        Some(w) if w.ok && w.had_container => ("written", String::new()),
        // Written, but as filler: it names no new pack.
        Some(w) if w.ok => (
            "not_written",
            if w.filler_reason.is_empty() { "filler".to_string() } else { w.filler_reason.clone() },
        ),
        Some(w) if w.had_container && w.may_have_written => ("unconfirmed", w.word.clone()),
        Some(w) => ("not_written", w.word.clone()),
    }
}

/// Re-publish the freshness document after a rotation that changed
/// the pack.
///
/// WHERE THE WORK ACTUALLY IS. This used to be 90 lines that staged the
/// signing key, called `publish-freshness`, and wrote the signed bytes
/// into the staging directory for a human to upload by hand — because
/// the live upload was stubbed. It is now a thin adapter over
/// [`crate::freshness::publish`], which does the same staging for every
/// credential (signing key AND cloud write-keys), calls the same CLI
/// with the upload flags, and records the per-provider outcome. Two
/// copies of the credential-staging dance was one copy too many; the
/// one that survived is the one the freshness panel also calls, so the
/// rotation path and the manual "publish now" button cannot drift.
///
/// `signed_sbp_url` is the operator's answer to "where will the new
/// .sbp be downloadable". It is persisted here rather than passed
/// through, because the freshness panel needs the same answer and a
/// rotation is not the only thing that publishes.
///
/// A shortfall comes back as `RotatePublish::shortfall`, never as an
/// `Err`: the caller decides by rung whether it undoes the move (an L3
/// gives the new address back) or is a warning (a rebuild cannot be
/// undone). An L3 is undone only while no document naming the new pack
/// can have left this device. What may have left is decided from facts
/// of this event (review R-ROT-3): a mirror that took the upload (the
/// helper's per-mirror result), or a GitHub note write that carried the
/// document and either went through or failed in a way that does not
/// prove the tag was not written (`network`, `github`, an exit with no
/// code). Undoing then would send the phones that read it to an address
/// the relay has dropped.
///
/// `pack_has_mirrors` false means only the note switch asked for this
/// publish. Before notes-only documents such a relay skipped it and the
/// rotation always completed; a note that cannot be signed or written
/// keeps it that way, with a warning instead of a failed rotation. A
/// pack that names mirrors and reached none of them (including an
/// upload that could not run: no pack address) is a shortfall like a
/// failed upload (review S-1, R-ROT-5).
///
/// Whenever the switch is on and the note is not surely written, the
/// result says so (review R-ROT-4, S-4): `note_outcome` and a warning.
fn publish_freshness_after_rotate(
    ctx: &WizardCtx,
    operator_id: i64,
    signed_sbp_url: &str,
    pack_has_mirrors: bool,
    has_note_switch: bool,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<RotatePublish> {
    if !signed_sbp_url.trim().is_empty() {
        crate::freshness::set_pack_url(ctx, operator_id, signed_sbp_url)?;
    }
    let mut out = RotatePublish::default();
    let note_warning = |out: &mut RotatePublish, code: &str, reason: &str, on_progress: &mut dyn FnMut(ProgressEvent)| {
        on_progress(ProgressEvent {
            step: "publish_freshness_note_failed".into(),
            message: reason.to_string(),
            ts: String::new(),
            extra: Default::default(),
        });
        let text = if code == "note_write_unconfirmed" {
            format!(
                "the relay's note may not carry the new pack ({reason}): GitHub's answer was lost, so Daal cannot tell whether it was written; it is written again the next time the app opens"
            )
        } else {
            format!(
                "the relay's note could not carry the new pack ({reason}); people will not learn about this rotation over the network until it does"
            )
        };
        out.warnings.push(code, reason, text);
    };
    let report = match crate::freshness::publish(ctx, operator_id, on_progress) {
        Ok(r) => r,
        // No document was signed (the helper is too old, the key or the
        // list of earlier packs could not be read), so nothing can have
        // left.
        Err(e) => {
            let row_code = if e.to_string().starts_with(E_DEPLOY_TOO_OLD) {
                "helper_too_old"
            } else {
                "sign_failed"
            };
            // The reason word the result carries (BLOCKED-REASON-WORD):
            // a coded failure keeps its code, so the screen can name the
            // next step (unlock the key store, enter the key again).
            let reason = publish_failure_word(&e);
            let reason = reason.as_str();
            // The row says what the result says: its note does not
            // carry the current pack (review R-ROT-10). The app-open
            // pass signs again once the cause is gone. An undone move
            // puts the row's code back with the pack. The row keeps its
            // two words: the GitHub row has no sentence for more.
            if let Some(nr) = crate::addon_notes::note_switch(ctx, operator_id) {
                crate::addon_notes::set_sign_code(ctx, nr.id, row_code);
            }
            if has_note_switch {
                out.note_outcome = "not_signed".into();
                out.note_reason = reason.into();
                note_warning(&mut out, "note_not_signed", reason, on_progress);
            }
            if pack_has_mirrors {
                out.shortfall = Some(Shortfall {
                    code: "mirrors_blocked",
                    reason: reason.to_string(),
                    text: format!(
                        "the pack was re-signed but its freshness document could not be signed ({reason}); people will not learn about this rotation over the network until it is published"
                    ),
                    undone: format!("The update for the refresh addresses could not be signed ({reason})."),
                    may_have_left: false,
                    err: Some(e),
                });
            }
            return Ok(out);
        }
    };
    let (outcome, reason) = if has_note_switch {
        note_outcome_of(&report)
    } else {
        ("", String::new())
    };
    out.note_outcome = outcome.to_string();
    out.note_reason = reason.clone();
    out.note_pack_inside = report.gittag_write.as_ref().is_some_and(|w| w.ok && w.pack_inside);
    out.note_pack_url = report
        .gittag_write
        .as_ref()
        .filter(|w| w.ok)
        .map(|w| w.pack_url.clone())
        .unwrap_or_default();
    out.took = report.results.iter().filter(|r| r.ok).map(|r| r.url.clone()).collect();
    out.held = report.results.iter().filter(|r| !r.ok && r.may_hold).map(|r| r.url.clone()).collect();
    out.mirrors_floor = report.min_mirrors;
    out.pack_seen = report.pack_seen.clone();
    out.google_inside = report
        .results
        .iter()
        .filter(|r| r.ok && r.pack_inside && r.kind == crate::freshness::KIND_APPSSCRIPT)
        .map(|r| r.url.clone())
        .collect();
    if has_note_switch && outcome != "written" {
        let code = match outcome {
            "unconfirmed" => "note_write_unconfirmed",
            "not_signed" => "note_not_signed",
            _ => "note_not_written",
        };
        note_warning(&mut out, code, &reason, on_progress);
    }
    if !pack_has_mirrors {
        // The note is all such a relay has; its warning (if any) is said.
        return Ok(out);
    }
    let skipped = !report.mirrors_skipped.is_empty();
    let fell_short =
        !report.blocked_reason.is_empty() || skipped || report.succeeded < report.min_mirrors;
    if !fell_short {
        return Ok(out);
    }
    let failures: Vec<String> = report
        .results
        .iter()
        .filter(|r| !r.ok)
        .map(|r| format!("{}: {}", r.kind, r.detail))
        .collect();
    let (code, word, text, undone) = if !report.blocked_reason.is_empty() {
        let w = report.blocked_reason.clone();
        let next = shortfall_next_step(&w);
        (
            "mirrors_blocked",
            w.clone(),
            format!(
                "the pack was re-signed but its freshness document could not be published ({w}); people will not learn about this rotation over the network until you deliver files by hand or fix this on the relay's freshness settings"
            ),
            format!("The update for the refresh addresses could not be published ({w}).{next}"),
        )
    } else if skipped {
        let w = report.mirrors_skipped.clone();
        let next = shortfall_next_step(&w);
        (
            "mirrors_skipped",
            w.clone(),
            format!(
                "the pack was re-signed but its freshness document was not sent to the refresh addresses the pack names ({w}); people whose file reaches only those addresses will not learn about this rotation"
            ),
            format!("The update was not sent to the refresh addresses the files name ({w}).{next}"),
        )
    } else {
        // A stable word when every failed mirror failed for the same
        // coded cause (a key gone from custody): the screen can then
        // name the next step.
        let words: std::collections::BTreeSet<&str> = report
            .results
            .iter()
            .filter(|r| !r.ok)
            .map(|r| r.detail.as_str())
            .collect();
        let word = match words.iter().next() {
            Some(w)
                if words.len() == 1
                    && w.starts_with("E_")
                    && w.bytes().all(|b| b.is_ascii_uppercase() || b == b'_') =>
            {
                w.to_ascii_lowercase()
            }
            _ => String::new(),
        };
        (
            "mirrors_short",
            word,
            format!(
                "the pack was re-signed but its freshness document reached only {} of {} required mirrors — {}",
                report.succeeded,
                report.min_mirrors,
                failures.join("; ")
            ),
            format!(
                "The update reached only {} of {} required mirrors: {}. Check the refresh addresses on the relay's refresh settings, then try again.",
                report.succeeded,
                report.min_mirrors,
                failures.join("; ")
            ),
        )
    };
    // A rotation whose update did not land and left nothing behind is
    // NOT a successful rotation from the recipient's point of view: the
    // pack changed and nobody can find out. The caller undoes an L3 for
    // it, so the operator does not close the screen believing the fleet
    // will heal itself.
    out.shortfall = Some(Shortfall {
        code,
        reason: word,
        text,
        undone,
        // A mirror that may hold the document counts too (design-2G
        // D3): undoing then would send the phones that read it to an
        // address given back.
        may_have_left: report.succeeded > 0
            || report.mirrors_may_hold
            || matches!(outcome, "written" | "unconfirmed"),
        err: None,
    });
    Ok(out)
}

/// The reason word of a publish that failed as a whole: `helper_too_old`
/// for a helper without `sign-freshness`, the code in lower case for any
/// other coded error (`e_custody_locked`, `e_secret_missing`…), else
/// `sign_failed`.
fn publish_failure_word(e: &WizardError) -> String {
    let text = e.to_string();
    if text.starts_with(E_DEPLOY_TOO_OLD) {
        return "helper_too_old".into();
    }
    if let WizardError::Coded(c) = e {
        let code = c.split(':').next().unwrap_or("").trim();
        if code.starts_with("E_") && code.bytes().all(|b| b.is_ascii_uppercase() || b == b'_') {
            return code.to_ascii_lowercase();
        }
    }
    "sign_failed".into()
}

/// The publisher's next step after a shortfall word, for the text of an
/// undone move; '' where the screen's own sentence by code is the step.
fn shortfall_next_step(word: &str) -> &'static str {
    match word {
        "no_pack_url" => " There is no download address: fill it in under Keep files working, then try again.",
        "too_few_providers" => " Add a second refresh address of another company, then try again.",
        _ => "",
    }
}

/// `rotate_revert` re-activates the pack the last rotation superseded —
/// and REFUSES when that pack no longer reaches a live relay.
///
/// # WHAT REVERT MEANS, PER RUNG
///
/// It is a pure DB op: it flips a history row back to active=1 so the
/// wizard hands that .sbp out again. It makes no CLI call, and it could
/// not usefully make one — no sequence of provider calls un-deletes a
/// server or reclaims an address that has gone back to the pool.
///
/// So on this ladder:
///
///   * **L1, L2, L4, L5, L6 — irreversible.** Every one of them runs
///     `reprovision` + `provision`: the box is deleted and rebuilt. The
///     previous pack names a server, an address and credentials that no
///     longer exist.
///   * **L3 off a floating IP — irreversible.** The rotation releases
///     the old address immediately after the history commit, and it may
///     already be routing to another customer.
///   * **L3 off the server's own primary address — REVERSIBLE, and the
///     only case that is.** A primary address cannot be released, so it
///     keeps answering; the previous pack keeps connecting.
///   * **L7, L8 — irreversible.** The CDN no longer serves the path or
///     hostname the previous pack names.
///   * **L9** — supersedes nothing, so there is nothing to go back to.
///
/// The verdict is recorded on each history row at rotation time
/// (`PriorPackFate`, V014) because it cannot be reconstructed
/// afterwards, and a refusal carries the stored sentence saying what
/// happened to the relay. Before Wave 6 this method restored any row at
/// all, which meant the wizard's answer to "undo that" was a correctly
/// signed, in-date pack that connected to nothing.
///
/// See docs/decisions/0004-one-rotation-executor.md.
pub fn rotate_revert(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<crate::operator_db::SignedSbpRow> {
    // It changes the signed pack: never in the middle of a move or a send
    // (review S-1).
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    // The id the revert leaves goes on the list of earlier packs first:
    // made by a re-sign, it is in no history row, and people holding it
    // would be named in no later document (review W1B-CUST-3).
    let current = ctx.db.get(operator_id)?.signed_sbp_relay_pack_id.unwrap_or_default();
    crate::freshness::remember_outgoing_pack_id(ctx, operator_id, &current)?;
    let restored = ctx.db.revert_to_previous_sbp(operator_id)?;
    Ok(restored)
}

/// `list_rotation_history` returns the V003 history rows for the
/// wizard's audit view.
pub fn list_rotation_history(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<Vec<crate::operator_db::SignedSbpRow>> {
    Ok(ctx.db.list_signed_sbps_history(operator_id)?)
}

pub(crate) fn cloud_alias(id: i64) -> String {
    format!("daal.cloud.{id}.token")
}

pub(crate) fn pub_alias(id: i64) -> String {
    format!("daal.publisher.{id}.priv")
}

pub(crate) fn cloudflare_alias(id: i64) -> String {
    format!("daal.cloudflare.{id}.token")
}

/// True for aliases holding an irreplaceable Ed25519 signing key.
/// Everything else this app stores (cloud tokens, Cloudflare tokens)
/// can be re-pasted from the provider's dashboard; a lost signing key
/// orphans the relay permanently. The migration orders and reports on
/// these separately for exactly that reason.
fn is_signing_key_alias(alias: &str) -> bool {
    alias.starts_with("daal.publisher.") && alias.ends_with(".priv")
}

// ---------------------------------------------------------------
// Device custody: status, one-time PIN migration, recovery export
// ---------------------------------------------------------------

/// Rate-limit window for the one surviving PIN entry point,
/// [`migrate_from_pin`]. The migration is a once-per-device event, so
/// a ceiling costs a legitimate user nothing.
const PIN_ATTEMPT_WINDOW_SECS: i64 = 15 * 60;

/// Failed PINs tolerated inside `PIN_ATTEMPT_WINDOW_SECS`.
const MAX_PIN_ATTEMPTS_PER_WINDOW: i64 = 10;

/// Honest custody report for the publisher surface.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PublisherCustodyStatus {
    /// "hardware" | "os_keystore" | "session_passphrase".
    pub level: String,
    /// `DeviceCustody::is_unlocked()`.
    pub unlocked: bool,
    /// True only if a live put→get→forget probe succeeded.
    ///
    /// Never gate "can I sign?" on `unlocked` alone: both
    /// `AndroidKeystoreDwk::is_ready()` and `KeyringDwk::is_ready()`
    /// return `true` unconditionally, so a completely broken keystore
    /// reports itself as unlocked right up until the first real
    /// operation fails.
    pub ok: bool,
    /// Non-empty when `ok == false`. Carries the same stable
    /// `E_CUSTODY_*` prefix as a thrown command error, so the UI can
    /// run it through `classifyPublisherError` and tell "just needs a
    /// passphrase" apart from "this keystore is broken" — which decide
    /// between an unlock sheet and a dead-end error card.
    pub error: String,
    /// True when at least one legacy PIN-sealed blob still exists and
    /// its custody counterpart does not.
    pub legacy_pending: bool,
    /// The aliases awaiting migration. Empty when `legacy_pending`.
    pub legacy_aliases: Vec<String>,
    /// True when at least one custody blob is already on disk — i.e.
    /// a session passphrase has been chosen on this device before.
    ///
    /// The unlock sheet is *both* "create a passphrase" and "enter
    /// your passphrase", and [`custody_unlock`] deliberately accepts
    /// anything on a first run (there is no stored blob to be wrong
    /// about). Without this flag the UI cannot tell the two apart, so
    /// a brand-new install is asked to "enter" a passphrase that does
    /// not exist yet — and whatever the user types, including a typo,
    /// silently becomes the wrap key for a signing key generated
    /// minutes later. There is no escrow for that mistake.
    ///
    /// Detected without decrypting anything: `FileCustody::get` reads
    /// the blob file *before* it touches the DWK, so a locked custody
    /// still answers `NotFound` for an absent alias and something else
    /// for a present one.
    pub passphrase_set: bool,
}

/// Outcome of one [`migrate_from_pin`] run.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CustodyMigrationReport {
    /// Moved, verified by read-back, legacy blob then forgotten.
    pub migrated: Vec<String>,
    /// Already readable from custody; nothing to do.
    pub skipped: Vec<String>,
    /// "alias: reason". The legacy blob is left **intact** for these.
    pub failed: Vec<String>,
    /// True iff every publisher signing key is now readable from
    /// custody. The UI may not dismiss the migration gate while this
    /// is false.
    pub signing_keys_safe: bool,
}

/// The alias inventory the custody surface cares about, de-duplicated
/// and ordered signing-keys-first.
fn publisher_aliases(ctx: &WizardCtx) -> Result<Vec<String>> {
    let mut aliases = ctx.db.list_all_keystore_aliases()?;
    aliases.sort();
    aliases.dedup();
    // Signing keys first: if the process dies mid-run, the thing that
    // got moved is the thing that cannot be replaced.
    aliases.sort_by_key(|a| !is_signing_key_alias(a));
    Ok(aliases)
}

/// Probe custody for real rather than asking it whether it feels ready.
/// Returns `Ok(())` only if a value round-trips through the backend.
pub(crate) fn probe_custody(ctx: &WizardCtx) -> std::result::Result<(), CustodyError> {
    // unlock(None) forces the DWK to materialise, which is what
    // surfaces an Android JNI / libsecret failure eagerly.
    ctx.custody.unlock(None)?;
    const PROBE: &str = "daal.custody.probe";
    ctx.custody.put(PROBE, b"1")?;
    let got = ctx.custody.get(PROBE);
    let _ = ctx.custody.forget(PROBE);
    let got = got?;
    if got != b"1" {
        return Err(CustodyError::Backend(
            "custody probe returned different bytes than were written".into(),
        ));
    }
    Ok(())
}

/// Unlock session-passphrase custody and verify the passphrase was
/// actually right.
///
/// `unlock` alone cannot tell: it only derives a key from whatever the
/// user typed and caches it. Neither can the round-trip probe in
/// [`custody_status`] — it writes and reads with the *same* derived
/// key, so a wrong passphrase round-trips perfectly. The only real
/// test is opening a blob that was written under the correct key, so
/// that is what this does.
///
/// If no existing blob is found there is nothing to be wrong about:
/// this is a first unlock, and the passphrase the user just chose
/// becomes the passphrase. Reporting "wrong" there would lock a user
/// out of their own fresh install.
pub fn custody_unlock(ctx: &WizardCtx, passphrase: &str) -> Result<PublisherCustodyStatus> {
    ctx.custody
        .unlock(Some(passphrase))
        .map_err(|e| coded(E_CUSTODY_BACKEND, e))?;

    // Candidates: every publisher secret, plus the recipient identity
    // (read-only — we never write it here; it shares the same custody
    // and is often the only blob present on a recipient-first install).
    let mut candidates = publisher_aliases(ctx)?;
    candidates.push("recipient_priv_x25519".to_string());

    for alias in &candidates {
        // Zeroizing: on the success path this is a decrypted signing
        // key, and we only wanted to know that it opened.
        match ctx.custody.get(alias).map(Zeroizing::new) {
            // Opened a real blob — the passphrase is right.
            Ok(_) => break,
            // No blob under this alias: says nothing about the
            // passphrase, keep looking.
            Err(CustodyError::NotFound(_)) => continue,
            // A blob exists and will not open. Within the attribution
            // window FileCustody has already called this a passphrase
            // problem; either way the user's answer did not work.
            Err(CustodyError::WrongPassphrase) | Err(CustodyError::BindingMismatch) => {
                return Err(coded(
                    E_CUSTODY_WRONG_PASS,
                    "that passphrase does not open this device's stored keys",
                ));
            }
            Err(e) => return Err(coded(E_CUSTODY_BACKEND, e)),
        }
    }

    let now = (ctx.clock)();
    let level = ctx.custody.level().as_str().to_string();
    let _ = ctx.db.insert_custody_event(now, "unlocked", &level, "{}");
    custody_status(ctx)
}

/// Report the custody level, whether it actually works, and whether a
/// one-time PIN migration is still outstanding.
///
/// On a device that never ran the PIN build this must be completely
/// silent: every alias is absent, so `legacy_pending` is false and the
/// UI shows no banner, no sheet and no prompt. That silence is the
/// entire point of removing the PIN.
pub fn custody_status(ctx: &WizardCtx) -> Result<PublisherCustodyStatus> {
    let _ = crate::publisher_backup::finish_pending_restore(ctx);
    let (ok, error) = match probe_custody(ctx) {
        Ok(()) => (true, String::new()),
        // The probe alias is a scratch value, never a stored secret,
        // so NotFound here can only mean the backend swallowed the
        // write — which is a backend fault, not a missing key.
        Err(CustodyError::Locked) => (
            false,
            format!("{E_CUSTODY_LOCKED}: unlock this device's key store to continue"),
        ),
        Err(CustodyError::WrongPassphrase) => (
            false,
            format!("{E_CUSTODY_WRONG_PASS}: that passphrase does not match"),
        ),
        Err(e) => (false, format!("{E_CUSTODY_BACKEND}: {e}")),
    };

    let mut legacy_aliases = Vec::new();
    // A blob that is present but unreadable (locked custody, wrong
    // wrap key) still proves a passphrase was chosen on this device
    // once. `NotFound` is the only answer that means "nothing stored".
    // The recipient identity shares the same custody, and on a
    // recipient-first install it is often the only blob there is.
    let mut passphrase_set = !matches!(
        ctx.custody.get(crate::recipient_identity::RECIPIENT_PRIV_ALIAS),
        Err(CustodyError::NotFound(_))
    );
    for alias in publisher_aliases(ctx)? {
        if !matches!(ctx.custody.get(&alias), Err(CustodyError::NotFound(_))) {
            passphrase_set = true;
        }
        // Already migrated → nothing to do. Note this is a real read:
        // presence of the blob is not enough, it must open.
        if custody_has(ctx, &alias) {
            continue;
        }
        // PIN-free probe. Never open the legacy blob to test it — on
        // desktop that is the OS keyring and a read can raise a
        // platform unlock prompt the user did not ask for.
        if ctx.keystore.has(&alias) {
            legacy_aliases.push(alias);
        }
    }

    Ok(PublisherCustodyStatus {
        level: ctx.custody.level().as_str().to_string(),
        unlocked: ctx.custody.is_unlocked(),
        ok,
        error,
        legacy_pending: !legacy_aliases.is_empty(),
        legacy_aliases,
        passphrase_set,
    })
}

/// One-time upgrade: move every legacy PIN-sealed secret into device
/// custody. Idempotent and resumable.
///
/// # The safety property
///
/// **A legacy blob is deleted only after the same plaintext has been
/// written under custody AND read back byte-identical.** Losing
/// `daal.publisher.<id>.priv` permanently orphans a relay: signing,
/// adding a recipient, revoking a recipient and rotating all die, and
/// there is no escrow anywhere. Already-distributed packs keep working
/// and the box keeps running, so the user does not even find out until
/// the next time they try to add someone. Every failure path below
/// therefore leaves the legacy blob exactly where it was.
///
/// A crash between the write and the delete leaves both copies, which
/// the next run classifies as `skipped`. That is the intended failure
/// mode: duplicated, never absent.
pub fn migrate_from_pin(ctx: &WizardCtx, pin: &str) -> Result<CustodyMigrationReport> {
    // A locked session-passphrase custody cannot accept a single
    // `put`, so every alias would be unsealed with the PIN (briefly
    // materialising every signing key in memory) only to fail at the
    // write. Worse, the gate that shows this sheet has no unlock
    // control on it, so the run could never start succeeding. Refuse
    // up front with the code that routes the user to the unlock sheet.
    if !ctx.custody.is_unlocked() {
        return Err(coded(
            E_CUSTODY_LOCKED,
            "unlock this device's key store before upgrading the old PIN store",
        ));
    }
    // The PIN is on its way out, but this is still a 6-digit secret
    // behind a tap-and-retry loop: without a ceiling, anyone holding
    // the unlocked device could walk the whole space one guess at a
    // time. The old build rate-limited exactly this path; the dormant
    // V001 `pin_attempts` table is reused rather than reintroducing a
    // module for it.
    let now = (ctx.clock)();
    let recent_failures = ctx
        .db
        .count_recent_failed_pins(now - PIN_ATTEMPT_WINDOW_SECS)
        .unwrap_or(0);
    if recent_failures >= MAX_PIN_ATTEMPTS_PER_WINDOW {
        return Err(WizardError::Validation(format!(
            "too many incorrect PINs — wait {} minutes and try again",
            PIN_ATTEMPT_WINDOW_SECS / 60
        )));
    }

    let mut report = CustodyMigrationReport {
        migrated: Vec::new(),
        skipped: Vec::new(),
        failed: Vec::new(),
        signing_keys_safe: false,
    };
    let aliases = publisher_aliases(ctx)?;
    let level = ctx.custody.level().as_str().to_string();
    // How many legacy blobs we have actually tried to open. Only the
    // FIRST one carries information about the PIN itself — see below.
    let mut opens_attempted = 0usize;

    for alias in &aliases {
        if custody_has(ctx, alias) {
            report.skipped.push(alias.clone());
            continue;
        }
        if !ctx.keystore.has(alias) {
            // Absent from both stores — e.g. a Cloudflare alias for an
            // operator that never provisioned a CDN front.
            continue;
        }

        // 1. Unseal with the legacy PIN. Zeroizing so the plaintext
        //    does not outlive this iteration.
        opens_attempted += 1;
        let plain: Zeroizing<Vec<u8>> = match ctx.keystore.open(alias, pin) {
            Ok(b) => Zeroizing::new(b),
            Err(KeystoreError::WrongPin) => {
                // `Keystore::open` collapses *every* AEAD failure into
                // WrongPin, so a single truncated blob (the legacy
                // writer used a non-atomic fs::write) is
                // indistinguishable from a bad PIN. Aborting the run on
                // any of them would strand every other relay's
                // recoverable signing key behind a gate with no exit.
                //
                // Only the first blob we try says anything about the
                // PIN: if that one opens, the PIN is right and a later
                // failure is that blob's problem, not the user's.
                if opens_attempted == 1 {
                    ctx.db.record_pin_attempt(now, false).ok();
                    return Err(WizardError::Keystore(KeystoreError::WrongPin));
                }
                report
                    .failed
                    .push(format!("{alias}: will not decrypt (blob damaged?)"));
                continue;
            }
            Err(e) => {
                report.failed.push(format!("{alias}: {e}"));
                continue;
            }
        };

        // 2. Write under custody.
        if let Err(e) = ctx.custody.put(alias, &plain) {
            report.failed.push(format!("{alias}: put: {e}"));
            continue; // legacy blob INTACT
        }

        // 3. Verify by read-back. This is the safety property; without
        //    it, a keystore that silently swallows writes would eat the
        //    signing key at step 4.
        match ctx.custody.get(alias).map(Zeroizing::new) {
            Ok(rb) if rb.as_slice() == plain.as_slice() => {}
            Ok(_) => {
                report.failed.push(format!("{alias}: read-back mismatch"));
                continue; // legacy blob INTACT
            }
            Err(e) => {
                report.failed.push(format!("{alias}: read-back: {e}"));
                continue; // legacy blob INTACT
            }
        }

        // 4. ONLY NOW erase the legacy copy. forget() is idempotent;
        //    a failure here is non-fatal because both copies exist and
        //    the next run's step-0 check turns this alias into a skip.
        //
        //    `put` above is durable before it returns (FileCustody
        //    fsyncs the blob and its directory), so this unlink cannot
        //    outrun the data it is replacing.
        if let Err(e) = ctx.keystore.forget(alias) {
            eprintln!("[custody-migrate] forget({alias}) failed: {e}");
        }
        report.migrated.push(alias.clone());
        let _ = ctx.db.insert_custody_event(
            now,
            "migrated",
            &level,
            &serde_json::json!({ "alias": alias }).to_string(),
        );
    }

    if opens_attempted > 0 {
        ctx.db.record_pin_attempt(now, true).ok();
    }

    // The verdict the UI gates on: not "did the run finish" but "is
    // every irreplaceable key readable from its new home".
    report.signing_keys_safe = aliases
        .iter()
        .filter(|a| is_signing_key_alias(a))
        .all(|a| custody_has(ctx, a));
    Ok(report)
}

/// Write a base64 recovery blob of the operator's Ed25519 signing key
/// to a 0o600 file in the staging dir and return its path.
///
/// This exists because device custody has one failure mode the PIN did
/// not: the Device Wrap Key lives in the AndroidKeyStore / OS keyring
/// and is **not** exportable, so a factory reset, an OS reinstall, or a
/// keystore invalidation destroys it — and with it every relay this
/// device publishes. There is no escrow. A file the user chooses to
/// keep is the only recovery path, and [`publisher_keyimport`] is the
/// restore.
///
/// The secret never crosses the IPC boundary: the caller (the Tauri
/// shim) receives a path, copies the file to Downloads, and unlinks
/// the staged copy.
pub fn export_recovery_key(ctx: &WizardCtx, operator_id: i64) -> Result<PathBuf> {
    let row = ctx.db.get(operator_id)?;
    if row.publisher_priv_keystore_alias.is_empty() {
        return Err(coded(
            E_SECRET_MISSING,
            "this relay has no publisher key yet",
        ));
    }
    let priv_bytes = custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let body = Zeroizing::new(B64.encode(priv_bytes.as_slice()));

    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    let path = ctx
        .staging_dir
        .join(format!("{operator_id}.recovery.daalkey"));
    #[cfg(unix)]
    {
        use std::io::Write as _;
        use std::os::unix::fs::OpenOptionsExt;
        let mut f = std::fs::OpenOptions::new()
            .create(true)
            .truncate(true)
            .write(true)
            .mode(0o600)
            .open(&path)
            .map_err(|e| WizardError::Pricing(format!("write recovery key: {e}")))?;
        f.write_all(body.as_bytes())
            .map_err(|e| WizardError::Pricing(format!("write recovery key: {e}")))?;
    }
    #[cfg(not(unix))]
    {
        std::fs::write(&path, body.as_bytes())
            .map_err(|e| WizardError::Pricing(format!("write recovery key: {e}")))?;
    }
    let _ = ctx.db.insert_custody_event(
        (ctx.clock)(),
        "recovery_exported",
        ctx.custody.level().as_str(),
        &serde_json::json!({ "operator_id": operator_id }).to_string(),
    );
    Ok(path)
}

// ---------------------------------------------------------------
// Artifacts + helper IP
// ---------------------------------------------------------------

/// One distributable file belonging to a relay.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArtifactInfo {
    /// "shared_sbp" | "raw_sbp" | "sbpx".
    pub kind: String,
    pub path: String,
    pub exists: bool,
    pub size_bytes: u64,
    pub modified_at_unix: i64,
    /// Only for `kind == "sbpx"`.
    pub recipient_id: Option<i64>,
    /// Display name (falling back to the on-box name); "" otherwise.
    pub recipient_label: String,
    /// Only for `kind == "shared_sbp"`: the file for everyone names an
    /// address or disguise the relay has left and cannot follow by
    /// itself (`recipient_book::shared_file_behind`; wave 10 E4). The
    /// row shows "Needs a new file", as a person's row does.
    #[serde(default)]
    pub file_behind: bool,
}

/// Enumerate a relay's artifacts: the shared `.sbp`, the raw signed
/// `.sbp`, and one `.sbpx` per recipient row.
///
/// Pure `std::fs::metadata` over conventional staging names — it
/// mutates nothing and is safe to call on every render. Missing files
/// come back with `exists: false` rather than being filtered out, so
/// the UI can explain the gap ("this recipient's pack failed to
/// build — rebuild it") instead of silently hiding a row the user is
/// looking for.
///
/// Ordering is a contract: index 0 is always `shared_sbp`, index 1 is
/// always `raw_sbp`, then `sbpx` entries by ascending recipient id.
pub fn list_artifacts(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<ArtifactInfo>> {
    let mut out = Vec::new();
    let describe = |kind: &str,
                    path: PathBuf,
                    recipient_id: Option<i64>,
                    recipient_label: String|
     -> ArtifactInfo {
        let meta = std::fs::metadata(&path).ok();
        let modified_at_unix = meta
            .as_ref()
            .and_then(|m| m.modified().ok())
            .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
            .map(|d| d.as_secs() as i64)
            .unwrap_or(0);
        ArtifactInfo {
            kind: kind.to_string(),
            path: path.to_string_lossy().to_string(),
            exists: meta.is_some(),
            size_bytes: meta.as_ref().map(|m| m.len()).unwrap_or(0),
            modified_at_unix,
            recipient_id,
            recipient_label,
            file_behind: false,
        }
    };

    let mut shared = describe(
        "shared_sbp",
        ctx.staging_dir.join(format!("{operator_id}.shared.sbp")),
        None,
        String::new(),
    );
    if shared.exists {
        shared.file_behind =
            crate::recipient_book::shared_file_behind(ctx, operator_id, shared.modified_at_unix);
    }
    out.push(shared);
    out.push(describe(
        "raw_sbp",
        ctx.staging_dir.join(format!("{operator_id}.sbp")),
        None,
        String::new(),
    ));

    let mut recipients = ctx.db.list_recipients(operator_id)?;
    recipients.sort_by_key(|r| r.id);
    for r in recipients {
        let label = if r.display_name.trim().is_empty() {
            r.name.clone()
        } else {
            r.display_name.clone()
        };
        out.push(describe(
            "sbpx",
            ctx.staging_dir
                .join(format!("{operator_id}.{}.sbpx", r.name)),
            Some(r.id),
            label,
        ));
    }
    Ok(out)
}

/// Read the persisted helper IP, or "" when never detected.
pub fn get_helper_ip(ctx: &WizardCtx, operator_id: i64) -> Result<String> {
    Ok(ctx.db.get(operator_id)?.helper_ip)
}

/// Persist the helper IP. Rejects anything that is not a textual IPv4
/// or IPv6 address — the auto-detect path races third-party echo
/// services, and a captive portal answering with an HTML login page
/// must never be stored as an address.
///
/// `source` is "auto" | "manual" | "whoami", recorded for diagnosis
/// only; nothing branches on it.
pub fn set_helper_ip(
    ctx: &WizardCtx,
    operator_id: i64,
    helper_ip: &str,
    source: &str,
) -> Result<()> {
    let trimmed = helper_ip.trim();
    if !is_valid_ip(trimmed) {
        // Deliberately un-prefixed: this is a bad argument from the
        // caller, not a helper-IP state the UI should try to self-heal.
        return Err(WizardError::Validation(format!(
            "not a valid IP address: {trimmed:?}"
        )));
    }
    let source = match source {
        "auto" | "manual" | "whoami" => source,
        _ => "auto",
    };
    ctx.db
        .set_helper_ip(operator_id, trimmed, source, (ctx.clock)())?;
    Ok(())
}

fn hex_of(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        s.push_str(&format!("{b:02x}"));
    }
    s
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cli_bridge::MockRunner;
    use std::sync::atomic::{AtomicI64, Ordering};
    use tempfile::tempdir;

    /// The address-swap availability mirror, pinned against the
    /// adapters that actually implement `CreateFloatingIP`.
    ///
    /// This list is one of THREE copies of the same fact — the others
    /// are `rotation.ActionForProvider` (Go) and the capability tables
    /// in each adapter's doc.go. Wave 6 added a real Vultr
    /// `CreateFloatingIP` and updated the Go copy, and this one was
    /// missed: every Vultr relay got a disabled address swap under the
    /// sentence "your hosting company cannot reserve a movable
    /// address". The rung was not broken, it was hidden, and the
    /// operator was pushed onto a rebuild instead of a ~10s swap.
    ///
    /// `tools/check-rotation-ladder.mjs` compares this list against the
    /// Go one textually. This test pins the behaviour so a refactor of
    /// the matcher cannot pass the textual gate while changing the
    /// answer.
    #[test]
    fn address_reservation_matches_the_adapters_that_can_mint() {
        // Can mint: an adapter with CreateFloatingIP.
        assert!(provider_can_reserve_address("hetzner"));
        assert!(provider_can_reserve_address("vultr"));
        // Case and whitespace come from a stored record, not a literal.
        assert!(provider_can_reserve_address("  Hetzner "));
        assert!(provider_can_reserve_address("VULTR"));
        // Cannot: Stark attaches an address the operator already owns.
        assert!(!provider_can_reserve_address("stark"));
        // An unknown provider must answer NO, never a default yes: the
        // offer this gates is "leave the field empty and we will
        // reserve one for you", and an adapter that cannot do that
        // fails at the CLI post-condition after the rung has started.
        assert!(!provider_can_reserve_address(""));
        assert!(!provider_can_reserve_address("digitalocean"));
    }

    /// The canned pricing fixture every mock runner is built on.
    fn test_pricing() -> Pricing {
        Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        }
    }

    fn ctx(now: i64) -> (WizardCtx, tempfile::TempDir) {
        let dir = tempdir().unwrap();
        let db = Arc::new(OperatorDb::open_in_memory().unwrap());
        let ks = Arc::new(Keystore::new_in_memory(dir.path()));
        let staging_dir = dir.path().join("staging");
        let cli = Arc::new(MockRunner::new(test_pricing()));
        let clock_tick = AtomicI64::new(now);
        let clock_arc: Arc<dyn Fn() -> i64 + Send + Sync> = Arc::new(move || {
            // Deterministic clock: ticks 1 s per call.
            clock_tick.fetch_add(1, Ordering::Relaxed)
        });
        let custody: Arc<dyn DeviceCustody> = Arc::new(
            crate::device_custody::FileCustody::static_test(dir.path()).unwrap(),
        );
        (
            WizardCtx {
                db,
                keystore: ks,
                journal_dir: staging_dir.join("provision-journal"),
                staging_dir,
                cli,
                clock: clock_arc,
                custody,
            },
            dir,
        )
    }

    fn ctx_with_mock(
        now: i64,
        cli: Arc<MockRunner>,
    ) -> (WizardCtx, tempfile::TempDir, Arc<MockRunner>) {
        let dir = tempdir().unwrap();
        let db = Arc::new(OperatorDb::open_in_memory().unwrap());
        let ks = Arc::new(Keystore::new_in_memory(dir.path()));
        let staging_dir = dir.path().join("staging");
        let clock_arc: Arc<dyn Fn() -> i64 + Send + Sync> = Arc::new(move || now);
        let custody: Arc<dyn DeviceCustody> = Arc::new(
            crate::device_custody::FileCustody::static_test(dir.path()).unwrap(),
        );
        (
            WizardCtx {
                db,
                keystore: ks,
                journal_dir: staging_dir.join("provision-journal"),
                staging_dir,
                cli: cli.clone(),
                clock: clock_arc,
                custody,
            },
            dir,
            cli,
        )
    }

    #[test]
    fn wizard_ctx_is_send_sync_for_tauri_state() {
        fn assert_send_sync<T: Send + Sync>() {}
        assert_send_sync::<WizardCtx>();
    }

    fn wizard_step_row(
        status: &str,
        token_alias: &str,
        record_json: &str,
        pub_hex: &str,
        signed: Option<&str>,
    ) -> crate::operator_db::OperatorRow {
        crate::operator_db::OperatorRow {
            id: 1,
            status: status.into(),
            operator_record_json: record_json.into(),
            publisher_pub_hex: pub_hex.into(),
            publisher_priv_keystore_alias: String::new(),
            cloud_provider: "hetzner".into(),
            cloud_token_keystore_alias: token_alias.into(),
            created_at_unix: 0,
            last_provisioned_at_unix: None,
            decommissioned_at_unix: None,
            signed_sbp_sha256: signed.map(|s| s.to_string()),
            signed_sbp_relay_pack_id: None,
            signed_sbp_at_unix: None,
            mgmt_port: 0,
            mgmt_tls_fingerprint: String::new(),
            nickname: String::new(),
            helper_ip: String::new(),
            helper_ip_source: String::new(),
            helper_ip_at_unix: 0,
            freshness_mirrors_in_pack: String::new(),
            freshness_pack_url: String::new(),
            freshness_last_sequence: 0,
        }
    }

    #[test]
    fn derive_wizard_step_resumes_provisioned_operator_at_distribute() {
        // Regression: a fully-provisioned operator whose record lost its
        // region/server_type (Hetzner create response can omit them) must
        // resume at "distribute", NOT regress to "pricing" — a dead end
        // that re-asks a size question the user can no longer act on.
        let row = wizard_step_row(
            "provisioned",
            "alias",
            r#"{"region":"","server_type":""}"#,
            "abcd",
            Some("deadbeef"),
        );
        assert_eq!(derive_wizard_step(&row), "distribute");

        // Provisioned but not yet signed → the sign step (also PIN-free).
        let row = wizard_step_row("provisioned", "alias", r#"{"region":"","server_type":""}"#, "abcd", None);
        assert_eq!(derive_wizard_step(&row), "sign");

        // Pre-provision with empty profile still routes to pricing.
        let row = wizard_step_row("pre-provision", "alias", r#"{"region":"","server_type":""}"#, "", None);
        assert_eq!(derive_wizard_step(&row), "pricing");

        // No token at all → provider step.
        let row = wizard_step_row("draft", "", "{}", "", None);
        assert_eq!(derive_wizard_step(&row), "provider");
    }

    #[test]
    fn a_new_relay_can_reuse_the_hosting_key_another_relay_saved() {
        let (ctx, _dir) = ctx(1_700_000_000);
        assert_eq!(saved_cloud_token(&ctx, "hetzner").unwrap(), None);
        assert!(matches!(
            reuse_cloud_token(&ctx, "hetzner"),
            Err(WizardError::EmptyToken)
        ));

        let first = store_cloud_token(&ctx, "hetzner", "tok-abc", None).unwrap();
        // A key for one company is never offered for another.
        assert_eq!(saved_cloud_token(&ctx, "vultr").unwrap(), None);
        assert_eq!(
            saved_cloud_token(&ctx, "hetzner").unwrap().map(|s| s.operator_id),
            Some(first)
        );

        let second = reuse_cloud_token(&ctx, "hetzner").unwrap();
        assert_ne!(second, first);
        // The new relay holds its own copy under its own alias.
        let got = custody_get_string(&ctx, &cloud_alias(second)).unwrap();
        assert_eq!(got.as_str(), "tok-abc");
        ctx.custody.forget(&cloud_alias(first)).unwrap();
        let still = custody_get_string(&ctx, &cloud_alias(second)).unwrap();
        assert_eq!(still.as_str(), "tok-abc");
        // With the first relay's key gone, the newest readable one is offered.
        assert_eq!(
            saved_cloud_token(&ctx, "hetzner").unwrap().map(|s| s.operator_id),
            Some(second)
        );
    }

    #[test]
    fn full_happy_path_screens_0_to_finalize() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok-abc", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cpx12",
            "iran-default",
            vec!["vless-reality".into(), "hysteria2".into()],
        )
        .unwrap();
        let pricing = pricing_lookup(&ctx, id, "fsn1", "cpx12").unwrap();
        assert_eq!(pricing.hourly_eur, 0.005);
        let fp = publisher_keygen(&ctx, id).unwrap();
        assert_eq!(fp.en_words.split(' ').count(), 4);
        let path = finalize_pre_provision(&ctx, id).unwrap();
        assert!(path.exists());
        let body = std::fs::read_to_string(&path).unwrap();
        assert!(
            body.contains("\"provider\""),
            "missing provider key: {body}"
        );
        assert!(
            body.contains("\"hetzner\""),
            "missing provider value: {body}"
        );
        assert!(body.contains("\"fsn1\""), "missing region value: {body}");
        assert!(
            body.contains("\"freshness_url\""),
            "missing freshness_url key: {body}"
        );
        assert!(
            body.contains("\"vless-reality\""),
            "missing enabled-family value"
        );

        let summaries = list_operators(&ctx).unwrap();
        assert_eq!(summaries.len(), 1);
        assert_eq!(summaries[0].status, "pre-provision");
    }

    #[test]
    fn store_token_rejects_empty_token() {
        let (ctx, _dir) = ctx(1_700_000_000);
        match store_cloud_token(&ctx, "hetzner", "   ", None) {
            Err(WizardError::EmptyToken) => (),
            other => panic!("wanted EmptyToken, got {other:?}"),
        }
    }

    #[test]
    fn store_token_with_operator_id_updates_instead_of_inserting() {
        // Regression: Back→Next on the wizard's first screen used to
        // INSERT a second operator row every time, littering the relay
        // list with half-built duplicates that each held their own
        // keystore aliases. Passing the known id must UPDATE.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok-one", None).unwrap();
        let again = store_cloud_token(&ctx, "hetzner", "tok-two", Some(id)).unwrap();
        assert_eq!(again, id, "update must reuse the row id");
        assert_eq!(list_operators(&ctx).unwrap().len(), 1, "no duplicate row");

        // And the row now holds the second token, not the first.
        let row = ctx.db.get(id).unwrap();
        let tok = ctx.custody.get(&row.cloud_token_keystore_alias).unwrap();
        assert_eq!(tok, b"tok-two");
    }

    #[test]
    fn cancel_and_cleanup_is_idempotent_and_deletes() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        finalize_pre_provision(&ctx, id).unwrap();
        cancel_and_cleanup(&ctx, id).unwrap();
        // second call -> Ok (idempotent on missing).
        cancel_and_cleanup(&ctx, id).unwrap();
        assert!(list_operators(&ctx).unwrap().is_empty());
    }

    #[test]
    fn cancel_and_cleanup_removes_the_plaintext_subkey_directory() {
        // `subkey_rotate` writes the rotated sub-key private key as a
        // plaintext 0o600 file under `<staging>/subkeys/<id>/` and
        // `sign_relaypack` reads it straight back — for any operator
        // that has rotated, that IS the active signing key, and it is
        // not under DeviceCustody. Removing the relay while leaving it
        // there means the key outlives the relay in the clear.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let subkeys = ctx.staging_dir.join("subkeys").join(id.to_string());
        std::fs::create_dir_all(&subkeys).unwrap();
        std::fs::write(subkeys.join("subkey.priv"), b"-----BEGIN PRIVATE KEY-----").unwrap();

        cancel_and_cleanup(&ctx, id).unwrap();

        assert!(
            !subkeys.exists(),
            "the operator's unwrapped signing key survived its own removal"
        );
    }

    #[test]
    fn cancel_and_cleanup_keeps_the_signing_key_when_the_row_cannot_go() {
        // Ordering property: the DB delete is the only fallible step,
        // so it runs FIRST. A relay that has rotated used to fail the
        // delete on a FOREIGN KEY violation *after* its custody aliases
        // were already forgotten — key gone, row still there, every
        // retry identical. The child sweep in OperatorDb::delete is the
        // primary fix; this pins the ordering that made the failure
        // unrecoverable rather than merely annoying.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        ctx.db
            .record_rotated_sbp(id, 1_000, "/staging/a.sbp", "sha-a", "rp-a", 3, "L1", &PriorPackFate::StillServes)
            .unwrap();

        cancel_and_cleanup(&ctx, id).unwrap();

        assert!(list_operators(&ctx).unwrap().is_empty());
        assert!(ctx.custody.get(&pub_alias(id)).is_err());
    }

    #[test]
    fn cancel_and_cleanup_erases_custody_and_legacy_secrets() {
        // Deleting a relay must leave nothing behind in EITHER store —
        // a signing key surviving a deletion is a signing key on disk
        // for a relay the user believes is gone.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        // Plant a legacy PIN-sealed blob as if this install predates
        // the migration and never ran it.
        ctx.keystore
            .seal(&pub_alias(id), "123456", b"legacy-priv")
            .unwrap();
        assert!(ctx.keystore.has(&pub_alias(id)));

        cancel_and_cleanup(&ctx, id).unwrap();

        assert!(ctx.custody.get(&pub_alias(id)).is_err(), "custody priv");
        assert!(ctx.custody.get(&cloud_alias(id)).is_err(), "custody token");
        assert!(!ctx.keystore.has(&pub_alias(id)), "legacy priv");
    }

    #[test]
    fn cancel_and_cleanup_erases_the_report_keys() {
        // The network test's report key goes with its relay: an id used
        // again must not inherit a live key.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.custody.put(&crate::report_key::key_alias(id), &[7u8; 32]).unwrap();
        ctx.custody.put(&crate::report_key::retired_alias(id), &[8u8; 32]).unwrap();

        cancel_and_cleanup(&ctx, id).unwrap();

        assert!(ctx.custody.get(&crate::report_key::key_alias(id)).is_err(), "live report key");
        assert!(ctx.custody.get(&crate::report_key::retired_alias(id)).is_err(), "retired report key");
    }

    // ---- Real teardown (relay_destroy) ---------------------------

    /// Drive a relay to a state that looks provisioned: a record with a
    /// server id, a region and a publisher key, i.e. one that genuinely
    /// owns cloud resources.
    fn provisioned_relay(ctx: &WizardCtx) -> i64 {
        let id = store_cloud_token(ctx, "hetzner", "tok-live", None).unwrap();
        select_profile(
            ctx,
            id,
            "fsn1",
            "cpx12",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(ctx, id).unwrap();
        let mut rec: PreProvisionRecord =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec.server_id = "12345678".into();
        rec.public_ip = "203.0.113.9".into();
        ctx.db
            .update_record_json(id, &serde_json::to_string(&rec).unwrap())
            .unwrap();
        id
    }

    #[test]
    fn relay_destroy_local_only_matches_cancel_and_cleanup() {
        // delete_server=false must not touch the cloud at all — this is
        // the path CustodyGate's "forget relay" escape uses, where there
        // is no readable token to authenticate a delete with.
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = provisioned_relay(&ctx);

        let rep = relay_destroy(&ctx, id, false).unwrap();
        assert!(rep.local_removed);
        assert!(!rep.server_deleted, "must not claim a cloud delete");
        assert!(!rep.ssh_key_deleted);
        assert!(!rep.firewall_deleted);
        assert!(rep.warnings.is_empty());
        assert!(
            mock.decommission_calls.lock().unwrap().is_empty(),
            "local-only removal must never reach the provider"
        );

        // Same observable end state as today's cancel_and_cleanup.
        assert!(list_operators(&ctx).unwrap().is_empty());
        assert!(ctx.custody.get(&pub_alias(id)).is_err(), "custody priv");
        assert!(ctx.custody.get(&cloud_alias(id)).is_err(), "custody token");
        // And it stays idempotent on a row that is already gone.
        assert!(relay_destroy(&ctx, id, false).unwrap().local_removed);
    }

    #[test]
    fn relay_destroy_with_server_sweeps_cloud_then_local() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = provisioned_relay(&ctx);

        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert_eq!(
            rep,
            DestroyReport {
                server_deleted: true,
                ssh_key_deleted: true,
                firewall_deleted: true,
                local_removed: true,
                warnings: vec![],
                ..Default::default()
            }
        );

        // The CLI was handed the real record + the real token.
        let calls = mock.decommission_calls.lock().unwrap().clone();
        assert_eq!(calls.len(), 1, "exactly one decommission");
        assert_eq!(calls[0].token, "tok-live");
        assert!(
            calls[0].record_json.contains("12345678"),
            "record must carry the server id: {}",
            calls[0].record_json
        );

        // Local state is gone afterwards, staged record included.
        assert!(list_operators(&ctx).unwrap().is_empty());
        assert!(ctx.custody.get(&cloud_alias(id)).is_err());
        assert!(!calls[0].record_path.exists(), "staged record swept");
    }

    /// Review LIVE-5: a delete pressed during a move waits for the move.
    /// The teardown then gets the record the move made: the new address
    /// and its floating IP. Before, the delete read the record first and
    /// handed the old one over. The move also keeps the old address, but
    /// this test does not see the kept list: the teardown's answer is
    /// canned by the mock (review LIVE6-1).
    #[test]
    fn a_relay_delete_beside_a_move_waits_and_tears_down_what_the_move_made() {
        let (mut ctx, _dir, mock) =
            ctx_with_mock(1_700_000_000, Arc::new(MockRunner::new(test_pricing())));
        let id = provisioned_relay(&ctx);
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["floating_ip_id"] = "fip-old".into();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        let gate = crate::relay_lock::beside_a_move::Gate::wrap(&mut ctx);

        // The move puts the relay on a new floating address and keeps
        // the old one, as an L3 does.
        let the_move = |c: &WizardCtx, rec: &mut serde_json::Value| {
            rec["public_ip"] = "198.51.100.77".into();
            rec["floating_ip_id"] = "fip-new".into();
            let kept = crate::operator_db::KeptAddress {
                kept: "pack_not_seen".into(),
                ip: "203.0.113.9".into(),
                fip_id: "fip-old".into(),
                ..Default::default()
            };
            c.db.add_kept_address(id, kept).unwrap();
        };
        let (res, read_during_the_move) =
            crate::relay_lock::beside_a_move::run_with(&ctx, &gate, id, the_move, move |c| {
                relay_destroy(c, id, true)
            });
        let calls = mock.decommission_calls.lock().unwrap().clone();
        assert_eq!(calls.len(), 1, "exactly one decommission");
        let sent: serde_json::Value = serde_json::from_str(&calls[0].record_json).unwrap();
        assert!(
            !read_during_the_move,
            "the delete read the record while a move held the relay: {}",
            sent["public_ip"]
        );
        assert_eq!(
            (sent["public_ip"].as_str(), sent["floating_ip_id"].as_str()),
            (Some("198.51.100.77"), Some("fip-new")),
            "the teardown gets the record the move made"
        );
        assert!(
            calls[0].release_addresses,
            "a delete always asks for the addresses to be given back"
        );
        assert!(res.unwrap().local_removed);
    }

    /// Review LOCK-REV5-1. The relay list runs a health check that holds
    /// no lock. One that read the row before a move committed stages
    /// that old record while the move's re-sign, under the lock, is
    /// about to hand its own staged record to the signer. With one
    /// shared file name the signer read the health check's copy and
    /// signed the pack with the old address.
    #[test]
    fn an_unlocked_health_check_never_changes_the_record_a_held_signing_reads() {
        use std::sync::atomic::{AtomicBool, Ordering};
        use std::sync::mpsc::channel;
        use std::time::Duration;
        let (mut ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["public_ip"] = "203.0.113.9".into();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        let gate = crate::relay_lock::beside_a_move::Gate::wrap(&mut ctx);

        // The health check reads the row, then stops at its first
        // custody read.
        let (reached, go) = gate.arm();
        let c = ctx.clone();
        let health = std::thread::spawn(move || crate::relay_health::relay_health(&c, id, true));
        reached
            .recv_timeout(Duration::from_secs(10))
            .expect("the health check reached custody");

        // The move holds the relay and commits its new address.
        let the_move = crate::relay_lock::hold(&ctx, id);
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["public_ip"] = "198.51.100.77".into();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();

        // When the signer has staged its record, the health check goes
        // on and stages its own. It then waits until the signing is
        // done, so its file is still there when the signer reads.
        let (staged_tx, staged_rx) = channel::<()>();
        let (done_tx, done_rx) = channel::<()>();
        let health_staged = Arc::new(AtomicBool::new(false));
        let seen = health_staged.clone();
        *mock.bind_hook.lock().unwrap() = Some(Box::new(move || {
            go.send(()).unwrap();
            let ok = staged_rx.recv_timeout(Duration::from_secs(10)).is_ok();
            seen.store(ok, Ordering::SeqCst);
        }));
        *mock.relay_health_hook.lock().unwrap() = Some(Box::new(move || {
            let _ = staged_tx.send(());
            let _ = done_rx.recv_timeout(Duration::from_secs(10));
        }));
        let signed = sign_relaypack(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            &ctx.staging_dir,
            "",
            &mut |_| {},
        );
        let _ = done_tx.send(());
        drop(the_move);
        let health = health.join().unwrap();

        assert!(
            health_staged.load(Ordering::SeqCst),
            "the health check staged its record while the signing ran"
        );
        assert!(health.is_ok(), "the health check: {:?}", health.err());
        assert!(signed.is_ok(), "the signing: {:?}", signed.err());
        let calls = mock.bind_calls.lock().unwrap().clone();
        let sent: serde_json::Value =
            serde_json::from_str(&calls.last().unwrap().record_json).unwrap_or_default();
        assert_eq!(
            sent["public_ip"].as_str(),
            Some("198.51.100.77"),
            "the signing under the move's lock got the record a health check read before the move"
        );
        let left: Vec<_> = std::fs::read_dir(&ctx.staging_dir)
            .unwrap()
            .flatten()
            .map(|e| e.file_name().to_string_lossy().to_string())
            .filter(|n| n.starts_with(&format!("{id}.record.")))
            .collect();
        assert!(left.is_empty(), "staged records left behind: {left:?}");
    }

    #[test]
    fn relay_destroy_cloud_failure_leaves_local_state_intact() {
        // THE ordering property. cancel_and_cleanup destroys the cloud
        // token and then the row holding server_id/region/pubkey — the
        // only handles on the resources. If it ran before a failed
        // cloud call, the user would be left with a billing server and
        // no credential to delete it. A cloud failure must therefore
        // surface as an error with everything local still in place.
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(test_pricing())
                    .with_decommission_error("hetzner: server delete: 503 service unavailable\n"),
            ),
        );
        let id = provisioned_relay(&ctx);

        let err = relay_destroy(&ctx, id, true).unwrap_err();
        let text = err.to_string();
        assert!(
            text.contains("503 service unavailable"),
            "provider error must reach the user verbatim: {text}"
        );

        assert_eq!(mock.decommission_calls.lock().unwrap().len(), 1);
        // Everything needed for the retry survived.
        assert_eq!(list_operators(&ctx).unwrap().len(), 1, "row survives");
        assert_eq!(
            ctx.custody.get(&cloud_alias(id)).unwrap(),
            b"tok-live",
            "cloud token survives"
        );
        assert!(ctx.custody.get(&pub_alias(id)).is_ok(), "signing key survives");
        assert!(ctx
            .db
            .get(id)
            .unwrap()
            .operator_record_json
            .contains("12345678"));

        // And the retry works once the provider recovers.
        *mock.decommission_error.lock().unwrap() = None;
        assert!(relay_destroy(&ctx, id, true).unwrap().server_deleted);
        assert!(list_operators(&ctx).unwrap().is_empty());
    }

    /// Server visibility §5.7: the helper refuses to delete a server
    /// another relay took over (exit 8, nothing deleted). The relay is
    /// removed from this phone only, and the report says the server was
    /// kept on purpose, not that it still bills for this relay.
    #[test]
    fn destroy_with_server_reused_forgets_locally_and_reports_kept() {
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, Arc::new(MockRunner::new(test_pricing())));
        let id = provisioned_relay(&ctx);
        ctx.db.put_servers_check(1_700_000_000, r#"{"ok":true}"#).unwrap();
        *mock.decommission_fail.lock().unwrap() =
            Some((8, "E_SERVER_REUSED: server 12345678 now runs another relay\n".into()));

        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert_eq!(rep.server_kept_reason, "reused");
        assert!(rep.local_removed && !rep.retry_needed);
        assert!(!rep.server_deleted, "nothing was deleted");
        assert!(rep.warnings.iter().any(|w| w.starts_with(E_SERVER_REUSED)), "{:?}", rep.warnings);
        assert_eq!(mock.decommission_calls.lock().unwrap().len(), 1);
        assert!(list_operators(&ctx).unwrap().is_empty(), "removed from this phone");
        assert!(ctx.custody.get(&cloud_alias(id)).is_err(), "with its key");
        // The servers on this phone changed: the reminder reads again.
        assert_eq!(ctx.db.servers_check().unwrap().map(|c| c.0), Some(0));
    }

    /// Exit 8 with the helper's address outcomes: the relay runs nowhere
    /// now, so the helper gave back its free addresses. One that could
    /// not be given back still bills: the row stays, decommissioned and
    /// naming it, so the same press can try again; nothing billing is
    /// forgotten. The retry that gives it back removes the relay.
    #[test]
    fn destroy_with_server_reused_keeps_the_row_while_an_address_still_bills() {
        use crate::cli_bridge::AddressOutcome;
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, Arc::new(MockRunner::new(test_pricing())));
        let id = provisioned_relay(&ctx);
        put_on_floating_ip(&ctx, id, "fip-1", "203.0.113.5");
        *mock.decommission_fail.lock().unwrap() =
            Some((8, "server_reused: 12345678 now runs another relay\n".into()));
        *mock.decommission_reused_addresses.lock().unwrap() = Some(vec![
            AddressOutcome { id: "fip-1".into(), ip: "203.0.113.5".into(), code: "release_failed".into(), ..Default::default() },
            AddressOutcome { id: "fip-2".into(), ip: "203.0.113.6".into(), released: true, code: "released".into(), ..Default::default() },
        ]);
        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert_eq!(rep.server_kept_reason, "reused");
        assert!(!rep.server_deleted && !rep.local_removed && rep.retry_needed, "{rep:?}");
        assert_eq!(rep.addresses.len(), 2);
        let row = ctx.db.get(id).expect("the row stays while an address bills");
        assert_eq!(row.status, "decommissioned");
        assert_eq!(ctx.db.unreleased_addresses(id).unwrap(), vec!["203.0.113.5".to_string()]);
        assert!(ctx.custody.get(&cloud_alias(id)).is_ok(), "with the key that gives it back");

        // The retry: the helper gave it back.
        *mock.decommission_reused_addresses.lock().unwrap() = Some(vec![AddressOutcome {
            id: "fip-1".into(),
            ip: "203.0.113.5".into(),
            released: true,
            code: "released".into(),
            ..Default::default()
        }]);
        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert!(rep.local_removed && !rep.retry_needed, "{rep:?}");
        assert_eq!(rep.server_kept_reason, "reused");
        assert!(ctx.db.get(id).is_err(), "removed from this phone");
    }

    /// An older helper says nothing about the addresses on exit 8. A
    /// relay that holds one is then not forgotten: the row stays naming
    /// it. (A relay with none is removed, as before.)
    #[test]
    fn destroy_with_server_reused_and_an_old_helper_keeps_a_relay_that_holds_an_address() {
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, Arc::new(MockRunner::new(test_pricing())));
        let id = provisioned_relay(&ctx);
        put_on_floating_ip(&ctx, id, "fip-1", "203.0.113.5");
        *mock.decommission_fail.lock().unwrap() =
            Some((8, "server_reused: 12345678 now runs another relay\n".into()));
        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert_eq!(rep.server_kept_reason, "reused");
        assert!(!rep.local_removed && rep.retry_needed, "{rep:?}");
        assert_eq!(ctx.db.get(id).unwrap().status, "decommissioned");
        assert_eq!(ctx.db.unreleased_addresses(id).unwrap(), vec!["203.0.113.5".to_string()]);
    }

    /// Server visibility §5.7: a rebuild whose server another relay took
    /// over stops before anything is deleted or built, and the relay is
    /// left exactly as it was (not `rebuild_failed`).
    #[test]
    fn rotate_with_server_reused_changes_nothing() {
        let mock = Arc::new(MockRunner::new(test_pricing()).with_provision_record(full_record_json()));
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let before = ctx.db.get(id).unwrap();
        *mock.reprovision_fail.lock().unwrap() =
            Some((8, "E_SERVER_REUSED: server mock-1 now runs another relay\n".into()));
        let e = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L2".into(),
                reason: "sni blocked".into(),
                helper_ip: Some("1.2.3.4".into()),
                ..Default::default()
            },
            &mut |_e: ProgressEvent| {},
        )
        .unwrap_err();
        assert_eq!(coded_word(&e).as_deref(), Some(E_SERVER_REUSED), "{e}");
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0, "nothing built");
        let after = ctx.db.get(id).unwrap();
        assert_eq!(after.status, before.status);
        assert_eq!(after.operator_record_json, before.operator_record_json);
        assert!(mock.bind_calls.lock().unwrap().is_empty(), "nothing signed");
    }

    /// Owner rule: a rebuild never leaves two servers billed. "Same
    /// place" (L2) runs the same legs as L4: the old server is deleted
    /// first (the helper waits for the hosting company's delete), and a
    /// server is built only after that delete succeeded. A failed delete
    /// builds nothing.
    #[test]
    fn rotate_l2_deletes_the_old_server_before_building_one() {
        let mock = Arc::new(MockRunner::new(test_pricing()).with_provision_record(full_record_json()));
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let old = serde_json::from_str::<serde_json::Value>(&ctx.db.get(id).unwrap().operator_record_json)
            .unwrap()["server_id"]
            .as_str()
            .unwrap()
            .to_string();
        let l2 = || RotateExecuteInput {
            level: "L2".into(),
            reason: "sni blocked".into(),
            helper_ip: Some("1.2.3.4".into()),
            ..Default::default()
        };
        mock.rebuild_steps.lock().unwrap().clear();

        // The delete fails: nothing is built.
        *mock.reprovision_fail.lock().unwrap() = Some((1, "hcloud: 503 service unavailable".into()));
        let provisions_before = *mock.provision_calls.lock().unwrap();
        assert!(rotate_execute(&ctx, id, l2(), &mut |_e: ProgressEvent| {}).is_err());
        assert_eq!(*mock.provision_calls.lock().unwrap(), provisions_before, "nothing built");
        assert!(mock.rebuild_steps.lock().unwrap().is_empty());

        // The delete succeeds: one server is built, after it, in the
        // same place.
        *mock.reprovision_fail.lock().unwrap() = None;
        rotate_execute(&ctx, id, l2(), &mut |_e: ProgressEvent| {}).unwrap();
        assert_eq!(
            *mock.rebuild_steps.lock().unwrap(),
            vec![format!("reprovision {old}"), "provision fsn1".to_string()]
        );
        assert_eq!(
            mock.provision_existing_ids.lock().unwrap().last().map(String::as_str),
            Some(""),
            "a new server, never one already there"
        );
    }

    #[test]
    fn relay_destroy_propagates_partial_sweep_warnings() {
        // A run that killed the box but could not delete the ephemeral
        // SSH key is not a success to round up: that orphan key is what
        // makes the next provision in this region fail forever on a
        // name collision. The warning has to reach the user intact.
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing()).with_decommission_result(
                DecommissionResult {
                    server_deleted: true,
                    ssh_key_deleted: false,
                    firewall_deleted: true,
                    warnings: vec!["hetzner: delete ssh key: 409 conflict".into()],
                    ..Default::default()
                },
            )),
        );
        let id = provisioned_relay(&ctx);

        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert!(rep.server_deleted);
        assert!(!rep.ssh_key_deleted);
        assert!(rep.firewall_deleted);
        assert!(rep.local_removed, "a live box is gone — finish locally too");
        assert_eq!(rep.warnings, vec!["hetzner: delete ssh key: 409 conflict"]);
    }

    #[test]
    fn relay_destroy_says_a_server_gone_beforehand_was_already_gone() {
        // Phone walk 2026-12-14: "Delete the server too" on a relay whose
        // server was removed in the console said "Server deleted". The
        // helper's `server_already_gone` reaches the report, and the
        // helper's JSON carries it (absent from an older helper: false).
        let parsed: DecommissionResult = serde_json::from_str(
            r#"{"provider":"hetzner","server_id":"10","server_deleted":true,"server_already_gone":true,
                "ssh_key_deleted":true,"firewall_deleted":true,"warnings":[]}"#,
        )
        .unwrap();
        assert!(parsed.server_already_gone);
        let old: DecommissionResult = serde_json::from_str(
            r#"{"server_deleted":true,"ssh_key_deleted":true,"firewall_deleted":true,"warnings":[]}"#,
        )
        .unwrap();
        assert!(!old.server_already_gone, "an older helper cannot tell");

        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing()).with_decommission_result(parsed)),
        );
        let id = provisioned_relay(&ctx);
        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert!(rep.server_deleted && rep.server_already_gone, "{rep:?}");
        assert!(rep.local_removed);
        let json = serde_json::to_value(&rep).unwrap();
        assert_eq!(json["server_already_gone"], serde_json::json!(true));

        // A server deleted now is not "already gone".
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = provisioned_relay(&ctx);
        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert!(rep.server_deleted && !rep.server_already_gone, "{rep:?}");
    }

    #[test]
    fn relay_destroy_skips_cloud_for_a_never_provisioned_draft() {
        // A row that only ever held a token has no server id, no region
        // and no publisher key, so there is no resource name to derive.
        // Calling the provider would fail on an empty record and block
        // the user from deleting a relay that costs nothing.
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = store_cloud_token(&ctx, "hetzner", "tok-draft", None).unwrap();

        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert!(rep.local_removed);
        // Every flag true because each answers "is it gone now?" — and
        // nothing was ever created. Reporting false made the teardown
        // sheet raise its red "the server is still running and still
        // billing" alarm over a VPS that never existed.
        assert!(rep.server_deleted);
        assert!(rep.ssh_key_deleted);
        assert!(rep.firewall_deleted);
        assert_eq!(rep.warnings.len(), 1, "the skip is stated, not silent");
        assert!(rep.warnings[0].contains("never provisioned"));
        assert!(mock.decommission_calls.lock().unwrap().is_empty());
        assert!(list_operators(&ctx).unwrap().is_empty());
    }

    #[test]
    fn relay_destroy_sweeps_a_failed_provision_with_no_server_id() {
        // The orphaned-SSH-key case: provision died after creating the
        // key, so server_id is empty but `daal-<region>-<hex8>-ephemeral`
        // exists and poisons every retry. Skipping the cloud call here
        // would leave the user permanently unable to provision.
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing()).with_decommission_result(
                DecommissionResult {
                    server_deleted: false,
                    ssh_key_deleted: true,
                    firewall_deleted: false,
                    warnings: vec![],
                    ..Default::default()
                },
            )),
        );
        let id = store_cloud_token(&ctx, "hetzner", "tok-failed", None).unwrap();
        select_profile(&ctx, id, "fsn1", "cpx12", "iran-default", vec![]).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        assert!(
            ctx.db
                .get(id)
                .unwrap()
                .operator_record_json
                .contains("\"server_id\":\"\""),
            "precondition: no server was ever created"
        );

        let rep = relay_destroy(&ctx, id, true).unwrap();
        assert_eq!(mock.decommission_calls.lock().unwrap().len(), 1);
        assert!(rep.ssh_key_deleted, "the orphan key is the whole point");
        assert!(!rep.server_deleted);
        assert!(rep.local_removed);
    }

    #[test]
    fn publisher_keygen_stores_priv_under_custody_not_keystore() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();

        let row = ctx.db.get(id).unwrap();
        assert_eq!(row.publisher_priv_keystore_alias, pub_alias(id));
        let from_custody = ctx.custody.get(&pub_alias(id)).unwrap();
        assert!(!from_custody.is_empty());
        // Nothing was written to the legacy PIN store.
        assert!(!ctx.keystore.has(&pub_alias(id)));
    }

    // ---- Check words for a stored key (UX-28, WORDS-mismatch) -------

    #[test]
    fn check_words_for_a_relay_are_the_words_setup_showed() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let fp = publisher_keygen(&ctx, id).unwrap();
        let again = publisher_check_words(&ctx, id).unwrap();
        assert_eq!(again, fp, "the send sheet must show the setup screen's words");
        assert_eq!(again.en_words.split(' ').count(), 4);
        assert_eq!(again.fa_words.split(' ').count(), 4);
    }

    #[test]
    fn check_words_follow_the_shared_vectors() {
        // specs/test-vectors/fingerprints/check-words-v1.json, "key of
        // sevens": the words the Go engine shows on the family's phone.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.db.update_publisher_columns(id, &"07".repeat(32), "alias").unwrap();
        let fp = publisher_check_words(&ctx, id).unwrap();
        assert_eq!(fp.en_words, "flow mighty thrifty picnic");
        assert_eq!(fp.fa_words, "جهش سفید ملات عطر");
    }

    #[test]
    fn check_words_refuse_a_relay_with_no_key() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        assert!(publisher_check_words(&ctx, id).is_err(), "no key: no words, never empty ones");
        assert!(publisher_check_words(&ctx, id + 99).is_err(), "no such relay");
    }

    #[test]
    fn import_publisher_key_round_trip() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        // Seed = 32 zero bytes (allowed by ed25519-dalek)
        let seed = vec![0u8; 32];
        let b64 = B64.encode(&seed);
        let fp = publisher_keyimport(&ctx, id, &b64).unwrap();
        assert_eq!(fp.en_words.split(' ').count(), 4);
        // Re-import yields identical fingerprint.
        let fp2 = publisher_keyimport(&ctx, id, &b64).unwrap();
        assert_eq!(fp, fp2);
    }

    #[test]
    fn recovery_key_export_round_trips_through_keyimport() {
        // The DWK is not exportable, so a factory reset destroys every
        // relay this device publishes unless the user kept a recovery
        // blob. Export → import must reproduce the same key exactly,
        // or the recovery path is a lie.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let fp = publisher_keygen(&ctx, id).unwrap();

        let path = export_recovery_key(&ctx, id).unwrap();
        let blob = std::fs::read_to_string(&path).unwrap();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let mode = std::fs::metadata(&path).unwrap().permissions().mode();
            assert_eq!(mode & 0o777, 0o600, "recovery blob must be 0600");
        }

        // Wipe custody entirely, as a reinstall would.
        ctx.custody.forget(&pub_alias(id)).unwrap();
        assert!(ctx.custody.get(&pub_alias(id)).is_err());

        let restored = publisher_keyimport(&ctx, id, &blob).unwrap();
        assert_eq!(restored, fp, "restored key must have the same fingerprint");
    }

    // ---- Custody status + the one-time PIN migration ----------------

    #[test]
    fn fresh_install_reports_no_legacy_migration() {
        // The whole point of removing the PIN: a device that never ran
        // the PIN build must see zero prompts. legacy_pending false,
        // legacy_aliases empty, custody working.
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();

        let st = custody_status(&ctx).unwrap();
        assert!(st.ok, "probe failed: {}", st.error);
        assert!(!st.legacy_pending);
        assert!(st.legacy_aliases.is_empty());
        assert_eq!(st.error, "");
    }

    /// Build a context whose secrets are ONLY in the legacy PIN store,
    /// exactly as an install from before this refactor would look.
    fn ctx_with_legacy_pin_secrets(pin: &str) -> (WizardCtx, tempfile::TempDir, i64) {
        let (ctx, dir) = ctx(1_700_000_000);
        let id = ctx
            .db
            .insert_pre_provision(
                r#"{"provider":"hetzner","region":"fsn1","server_type":"cpx12"}"#,
                "abcd",
                &pub_alias(1),
                "hetzner",
                &cloud_alias(1),
                1_700_000_000,
            )
            .unwrap();
        // Aliases are id-derived; the insert above hard-codes 1 because
        // it is the first row in a fresh in-memory DB.
        assert_eq!(id, 1);
        ctx.keystore.seal(&pub_alias(id), pin, b"root-priv-bytes").unwrap();
        ctx.keystore.seal(&cloud_alias(id), pin, b"cloud-token").unwrap();
        (ctx, dir, id)
    }

    #[test]
    fn custody_status_flags_legacy_blobs_without_asking_for_a_pin() {
        let (ctx, _dir, id) = ctx_with_legacy_pin_secrets("123456");
        let st = custody_status(&ctx).unwrap();
        assert!(st.legacy_pending);
        assert!(st.legacy_aliases.contains(&pub_alias(id)), "{st:?}");
        assert!(st.legacy_aliases.contains(&cloud_alias(id)), "{st:?}");
    }

    #[test]
    fn migration_moves_secrets_to_custody_and_forgets_legacy() {
        let (ctx, _dir, id) = ctx_with_legacy_pin_secrets("123456");

        let report = migrate_from_pin(&ctx, "123456").unwrap();
        assert!(report.signing_keys_safe, "{report:?}");
        assert!(report.failed.is_empty(), "{report:?}");
        assert!(report.migrated.contains(&pub_alias(id)), "{report:?}");
        assert!(report.migrated.contains(&cloud_alias(id)), "{report:?}");

        // Plaintext preserved byte-for-byte, and now readable without
        // any PIN at all.
        assert_eq!(ctx.custody.get(&pub_alias(id)).unwrap(), b"root-priv-bytes");
        assert_eq!(ctx.custody.get(&cloud_alias(id)).unwrap(), b"cloud-token");
        // Legacy copies erased only after that read-back succeeded.
        assert!(!ctx.keystore.has(&pub_alias(id)));
        assert!(!ctx.keystore.has(&cloud_alias(id)));

        // And the gate closes: nothing left to migrate.
        let st = custody_status(&ctx).unwrap();
        assert!(!st.legacy_pending, "{st:?}");
    }

    #[test]
    fn migration_is_idempotent_and_resumable() {
        let (ctx, _dir, id) = ctx_with_legacy_pin_secrets("123456");
        migrate_from_pin(&ctx, "123456").unwrap();

        // Second run: everything already in custody → all skipped,
        // nothing failed, verdict still safe. This is also the
        // crash-recovery path (a crash between put and forget leaves
        // both copies; the rerun classifies them as skipped).
        let again = migrate_from_pin(&ctx, "123456").unwrap();
        assert!(again.migrated.is_empty(), "{again:?}");
        assert!(again.failed.is_empty(), "{again:?}");
        assert!(again.skipped.contains(&pub_alias(id)), "{again:?}");
        assert!(again.signing_keys_safe);
    }

    #[test]
    fn migration_with_wrong_pin_aborts_and_touches_nothing() {
        let (ctx, _dir, id) = ctx_with_legacy_pin_secrets("123456");

        let err = migrate_from_pin(&ctx, "999999").unwrap_err();
        assert!(
            matches!(err, WizardError::Keystore(KeystoreError::WrongPin)),
            "got {err:?}"
        );
        // NOTHING moved and NOTHING was deleted. A wrong PIN that ate
        // the signing key would be unrecoverable.
        assert!(ctx.keystore.has(&pub_alias(id)));
        assert!(ctx.keystore.has(&cloud_alias(id)));
        assert!(ctx.custody.get(&pub_alias(id)).is_err());
    }

    #[test]
    fn migration_never_deletes_a_legacy_blob_it_could_not_verify() {
        // THE safety property, exercised against a custody backend
        // that accepts writes and then returns nothing. Without the
        // read-back check the legacy blob would be erased here and the
        // relay would be orphaned with no escrow and no recovery.
        use crate::device_custody::{CustodyLevel, Result as CResult};

        struct BlackHoleCustody;
        impl DeviceCustody for BlackHoleCustody {
            fn level(&self) -> CustodyLevel {
                CustodyLevel::OsKeystore
            }
            fn is_unlocked(&self) -> bool {
                true
            }
            fn unlock(&self, _p: Option<&str>) -> CResult<()> {
                Ok(())
            }
            fn lock(&self) {}
            /// Reports success and stores nothing — the shape of a
            /// keystore whose writes silently no-op.
            fn put(&self, _alias: &str, _secret: &[u8]) -> CResult<()> {
                Ok(())
            }
            fn get(&self, alias: &str) -> CResult<Vec<u8>> {
                Err(CustodyError::NotFound(alias.to_string()))
            }
            fn forget(&self, _alias: &str) -> CResult<()> {
                Ok(())
            }
            fn forget_prefix(&self, _prefix: &str) -> CResult<usize> {
                Ok(0)
            }
        }

        let (mut ctx, _dir, id) = ctx_with_legacy_pin_secrets("123456");
        ctx.custody = Arc::new(BlackHoleCustody);

        let report = migrate_from_pin(&ctx, "123456").unwrap();
        assert!(
            !report.signing_keys_safe,
            "a custody that stores nothing must not be declared safe: {report:?}"
        );
        assert!(report.migrated.is_empty(), "{report:?}");
        assert!(
            report.failed.iter().any(|f| f.contains(&pub_alias(id))),
            "{report:?}"
        );
        // The irreplaceable key is still exactly where it was.
        assert!(
            ctx.keystore.has(&pub_alias(id)),
            "legacy signing key MUST survive an unverifiable migration"
        );
        assert_eq!(
            ctx.keystore.open(&pub_alias(id), "123456").unwrap(),
            b"root-priv-bytes"
        );
    }

    #[test]
    fn migration_survives_one_undecryptable_blob() {
        // `Keystore::open` collapses every AEAD failure into WrongPin,
        // so a truncated blob is indistinguishable from a bad PIN.
        // Aborting the run on it would strand every OTHER relay's
        // recoverable signing key behind a gate with no exit — the
        // regression this pins. Signing keys sort first, so relay 1's
        // damaged blob is attempted before relay 2's good one.
        let (ctx, _dir, _id1) = ctx_with_legacy_pin_secrets("123456");
        let id2 = ctx
            .db
            .insert_pre_provision(
                r#"{"provider":"hetzner","region":"fsn1","server_type":"cpx12"}"#,
                "beef",
                &pub_alias(2),
                "hetzner",
                &cloud_alias(2),
                1_700_000_000,
            )
            .unwrap();
        assert_eq!(id2, 2);
        ctx.keystore
            .seal(&pub_alias(id2), "123456", b"second-relay-priv")
            .unwrap();

        // Relay 2's blob will not open under this PIN — the exact
        // signal a truncated/damaged blob produces, since `open` maps
        // every AEAD failure to WrongPin.
        ctx.keystore
            .seal(&pub_alias(id2), "999999", b"second-relay-priv")
            .unwrap();

        let report = migrate_from_pin(&ctx, "123456").unwrap();
        assert!(
            report.migrated.contains(&pub_alias(1)),
            "relay 1's perfectly good signing key must still migrate: {report:?}"
        );
        assert!(
            custody_has(&ctx, &pub_alias(1)),
            "relay 1's key must be readable from custody: {report:?}"
        );
        assert!(
            report.failed.iter().any(|f| f.contains(&pub_alias(id2))),
            "the unopenable blob must be reported, not thrown away: {report:?}"
        );
        assert!(
            !report.signing_keys_safe,
            "a key that did not move is not safe: {report:?}"
        );
        // And the unopenable legacy blob is left exactly where it was.
        assert!(ctx.keystore.has(&pub_alias(id2)));
    }

    #[test]
    fn custody_status_reports_whether_a_passphrase_was_ever_chosen() {
        // The unlock sheet is BOTH "choose a passphrase" and "enter
        // yours", and `custody_unlock` accepts anything on a first run
        // because there is no stored blob to be wrong about. Without
        // this flag the UI tells a brand-new install to "enter" a
        // passphrase that does not exist, and a typo there silently
        // becomes the wrap key for a signing key with no escrow.
        let dir = tempdir().unwrap();
        let mk = || -> WizardCtx {
            let custody = crate::device_custody::FileCustody::session_passphrase(dir.path())
                .unwrap();
            WizardCtx {
                db: Arc::new(OperatorDb::open_in_memory().unwrap()),
                keystore: Arc::new(Keystore::new_in_memory(dir.path())),
                journal_dir: dir.path().join("staging").join("provision-journal"),
                staging_dir: dir.path().join("staging"),
                cli: Arc::new(MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cpx12".into(),
                    hourly_eur: 0.0,
                    monthly_eur: 0.0,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })),
                clock: Arc::new(|| 1_700_000_000),
                custody: Arc::new(custody),
            }
        };

        // Nothing stored yet → this is a first run.
        let fresh = mk();
        assert!(!custody_status(&fresh).unwrap().passphrase_set);

        // Store one blob under a passphrase, then start over with a
        // LOCKED custody over the same directory: the flag must survive,
        // because "there is a blob here" is exactly what distinguishes
        // "enter yours" from "choose one".
        fresh.custody.unlock(Some("correct horse")).unwrap();
        fresh
            .custody
            .put(crate::recipient_identity::RECIPIENT_PRIV_ALIAS, b"secret")
            .unwrap();

        let relaunched = mk();
        assert!(!relaunched.custody.is_unlocked());
        let st = custody_status(&relaunched).unwrap();
        assert!(st.passphrase_set, "{st:?}");
        assert_eq!(st.level, "session_passphrase");
    }

    #[test]
    fn migration_refuses_to_start_on_locked_custody() {
        // Regression: on a session-passphrase device the migration card
        // used to render in front of the unlock sheet. Every alias
        // would be unsealed with the PIN and then fail at `put`, so
        // `signing_keys_safe` never flipped and the gate never cleared.
        // Fail fast with the code that routes to the unlock sheet.
        let (mut ctx, _dir, _id) = ctx_with_legacy_pin_secrets("123456");
        let locked = crate::device_custody::FileCustody::session_passphrase(_dir.path()).unwrap();
        assert!(!locked.is_unlocked());
        ctx.custody = Arc::new(locked);

        let err = migrate_from_pin(&ctx, "123456").unwrap_err().to_string();
        assert!(err.starts_with(E_CUSTODY_LOCKED), "{err}");
        // Nothing was touched.
        assert!(ctx.keystore.has(&pub_alias(1)));
    }

    #[test]
    fn select_profile_preserves_post_provision_record_fields() {
        // Regression, and a bad one: `select_profile` used to round-trip
        // `operator_record_json` through `PreProvisionRecord`, which has
        // no mgmt_port / mgmt_tls_fingerprint / reality_public_key /
        // tls_cert_sha256. After provisioning, that record IS the full
        // FRP-4b OperatorRecord, so a single re-run — which the build
        // screen does on every "Try again" — silently deleted the mgmt
        // plane and the box's connection material. Nothing writes them
        // back, so every users-* call and every pack built afterwards
        // was dead, permanently.
        let (ctx, _dir) = ctx(1_700_000_000);
        let full = r#"{"provider":"hetzner","region":"fsn1","server_type":"cpx12",
            "public_ip":"1.2.3.4","mgmt_port":17847,
            "mgmt_tls_fingerprint":"aabb","reality_public_key":"rk","tls_cert_sha256":"tp",
            "toolbox_profile":"iran-default","enabled_families":["vless-reality"]}"#;
        let id = ctx
            .db
            .insert_pre_provision(full, "abcd", "", "hetzner", &cloud_alias(1), 1_700_000_000)
            .unwrap();

        select_profile(&ctx, id, "nbg1", "cpx22", "iran-default", vec!["hysteria2".into()])
            .unwrap();

        let after: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        assert_eq!(after["region"], "nbg1");
        assert_eq!(after["server_type"], "cpx22");
        assert_eq!(after["enabled_families"][0], "hysteria2");
        for key in [
            "mgmt_port",
            "mgmt_tls_fingerprint",
            "reality_public_key",
            "tls_cert_sha256",
            "public_ip",
        ] {
            assert!(
                after.get(key).is_some(),
                "select_profile dropped {key}: {after}"
            );
        }
    }

    #[test]
    fn select_profile_is_a_no_op_once_provisioned() {
        // A provisioned box's region and size are facts about a machine
        // that exists. Rewriting them from the plan screen's leftover
        // React state would make the record disagree with the server.
        let (ctx, _dir) = ctx(1_700_000_000);
        let full = r#"{"provider":"hetzner","region":"fsn1","server_type":"cpx12","mgmt_port":17847}"#;
        let id = ctx
            .db
            .insert_pre_provision(full, "abcd", "", "hetzner", &cloud_alias(1), 1_700_000_000)
            .unwrap();
        ctx.db.mark_provisioned(id, 1_700_000_100).unwrap();

        select_profile(&ctx, id, "nbg1", "cax11", "iran-default", vec![]).unwrap();

        let after: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        assert_eq!(after["region"], "fsn1");
        assert_eq!(after["server_type"], "cpx12");
    }

    #[test]
    fn custody_unlock_rejects_a_passphrase_that_opens_nothing() {
        // A round-trip probe cannot catch this: it writes and reads
        // with the same derived key, so a wrong passphrase round-trips
        // perfectly. The only real test is opening a blob written
        // under the right key — which is what custody_unlock does, and
        // why a wrong passphrase surfaces here instead of eight
        // screens later in the middle of signing.
        let dir = tempdir().unwrap();
        let mk = |pass: Option<&str>| -> WizardCtx {
            let custody = crate::device_custody::FileCustody::session_passphrase(dir.path())
                .unwrap();
            if let Some(p) = pass {
                custody.unlock(Some(p)).unwrap();
            }
            WizardCtx {
                db: Arc::new(OperatorDb::open_in_memory().unwrap()),
                keystore: Arc::new(Keystore::new_in_memory(dir.path())),
                journal_dir: dir.path().join("staging").join("provision-journal"),
                staging_dir: dir.path().join("staging"),
                cli: Arc::new(MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cpx12".into(),
                    hourly_eur: 0.0,
                    monthly_eur: 0.0,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })),
                clock: Arc::new(|| 1_700_000_000),
                custody: Arc::new(custody),
            }
        };

        // Seed a real secret under the correct passphrase.
        let seeded = mk(Some("correct horse battery staple"));
        let id = store_cloud_token(&seeded, "hetzner", "tok", None).unwrap();
        publisher_keygen(&seeded, id).unwrap();

        // A fresh context over the same blob dir. Right passphrase
        // opens it; the DB is fresh so we probe the alias directly.
        let good = mk(Some("correct horse battery staple"));
        assert!(good.custody.get(&pub_alias(id)).is_ok());

        // Wrong passphrase: unlock() itself succeeds (it just derives
        // *a* key), so the rejection has to come from the read-back.
        let bad = mk(None);
        // Give the fresh DB the same alias inventory to probe against.
        bad.db
            .insert_pre_provision(
                r#"{"provider":"hetzner"}"#,
                "abcd",
                &pub_alias(id),
                "hetzner",
                &cloud_alias(id),
                1_700_000_000,
            )
            .unwrap();
        let err = custody_unlock(&bad, "not the same passphrase").unwrap_err();
        assert!(
            err.to_string().starts_with(E_CUSTODY_WRONG_PASS),
            "want E_CUSTODY_WRONG_PASS, got: {err}"
        );
    }

    #[test]
    fn custody_unlock_accepts_any_passphrase_on_a_first_run() {
        // Nothing stored yet means nothing to be wrong about: the
        // passphrase the user picks IS the passphrase. Rejecting here
        // would lock someone out of their own empty install.
        let dir = tempdir().unwrap();
        let custody =
            crate::device_custody::FileCustody::session_passphrase(dir.path()).unwrap();
        let ctx = WizardCtx {
            db: Arc::new(OperatorDb::open_in_memory().unwrap()),
            keystore: Arc::new(Keystore::new_in_memory(dir.path())),
            journal_dir: dir.path().join("staging").join("provision-journal"),
            staging_dir: dir.path().join("staging"),
            cli: Arc::new(MockRunner::new(Pricing {
                provider: "hetzner".into(),
                region: "fsn1".into(),
                server_type: "cpx12".into(),
                hourly_eur: 0.0,
                monthly_eur: 0.0,
                included_traffic_tb_per_month: None,
                overage_eur_per_gb: None,
            })),
            clock: Arc::new(|| 1_700_000_000),
            custody: Arc::new(custody),
        };
        let st = custody_unlock(&ctx, "brand new passphrase").unwrap();
        assert!(st.ok, "{st:?}");
        assert!(st.unlocked);
        assert_eq!(st.level, "session_passphrase");
    }

    // ---- Helper IP + artifacts -------------------------------------

    #[test]
    fn helper_ip_round_trips_and_rejects_non_addresses() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        assert_eq!(get_helper_ip(&ctx, id).unwrap(), "");

        set_helper_ip(&ctx, id, " 203.0.113.9 ", "auto").unwrap();
        assert_eq!(get_helper_ip(&ctx, id).unwrap(), "203.0.113.9");

        // IPv6 must be accepted: the old dotted-quad-only regex
        // silently failed on IPv6-only mobile networks.
        set_helper_ip(&ctx, id, "2001:db8::1", "manual").unwrap();
        assert_eq!(get_helper_ip(&ctx, id).unwrap(), "2001:db8::1");

        // A captive-portal HTML body must never become a helper IP.
        let err = set_helper_ip(&ctx, id, "<html>Sign in to WiFi", "auto").unwrap_err();
        assert!(matches!(err, WizardError::Validation(_)), "{err:?}");
        assert_eq!(get_helper_ip(&ctx, id).unwrap(), "2001:db8::1", "unchanged");
    }

    #[test]
    fn mgmt_calls_fail_fast_with_helper_ip_missing_code() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();

        let mut sink = |_ev: ProgressEvent| {};
        let err = provision_run(&ctx, id, "", &mut sink).unwrap_err();
        assert!(
            err.to_string().starts_with(E_HELPER_IP_MISSING),
            "error must lead with the code the UI branches on, got: {err}"
        );
    }

    #[test]
    fn transport_failures_classify_as_stale_allowlist() {
        // The publisher moving from Wi-Fi to cellular looks exactly
        // like the box being down. Only transport-shaped failures may
        // claim staleness; an application error from a box we clearly
        // reached must not be papered over with a retry.
        assert!(looks_like_stale_allowlist(
            // RFC 5737 documentation address on purpose: this fixture
            // only has to *look* like a transport failure, and a real
            // relay's IP + its randomised mgmt port is exactly the pair
            // this project exists to keep off a public git remote.
            "daal-deploy failed: rc=1 stderr=dial tcp 203.0.113.7:17847: i/o timeout"
        ));
        assert!(looks_like_stale_allowlist("connection refused"));
        assert!(looks_like_stale_allowlist(
            "remote error: tls handshake failure"
        ));
        assert!(looks_like_stale_allowlist("mgmt returned status 403"));
        assert!(!looks_like_stale_allowlist(
            "user r7 already exists on this box"
        ));
        assert!(!looks_like_stale_allowlist("invalid recipient address"));
    }

    /// F19: the helper's own code decides; a bare timeout is not the
    /// operator's address.
    #[test]
    fn map_deploy_err_honours_the_helpers_code_first() {
        let fail = |s: &str| crate::cli_bridge::BridgeError::SubprocessFailed { rc: 1, stderr: s.into() };
        let code = |e: WizardError| format!("{e:?}");
        let e = code(map_deploy_err(fail(
            "assign-fip: E_RELAY_UNREACHABLE: no address of the relay answered: dial tcp 203.0.113.7:17847: i/o timeout",
        )));
        assert!(e.contains(E_RELAY_UNREACHABLE) && !e.contains(E_HELPER_IP_STALE), "{e}");
        let e = code(map_deploy_err(fail(
            "E_HELPER_IP_STALE: the relay answers people but not on its management port",
        )));
        assert!(e.contains(E_HELPER_IP_STALE), "{e}");
        // No code, a bare timeout: the relay did not answer.
        let e = code(map_deploy_err(fail("dial tcp 203.0.113.7:17847: i/o timeout")));
        assert!(e.contains(E_RELAY_UNREACHABLE) && !e.contains(E_HELPER_IP_STALE), "{e}");
        // No code, a refusal-shaped failure: unchanged.
        let e = code(map_deploy_err(fail("mgmt returned status 403")));
        assert!(e.contains(E_HELPER_IP_STALE), "{e}");
        assert_eq!(relay_reach_code("nothing here"), None);
    }

    /// R33: a relay still starting (people answered, the management
    /// port refused) keeps its own code; it is never this network's
    /// address, not even through the rotation mapper.
    #[test]
    fn relay_starting_is_its_own_code() {
        let fail = |s: &str| crate::cli_bridge::BridgeError::SubprocessFailed { rc: 1, stderr: s.into() };
        let code = |e: WizardError| format!("{e:?}");
        assert_eq!(relay_reach_code("x E_RELAY_STARTING: y"), Some(E_RELAY_STARTING));
        assert_eq!(
            relay_reach_code("E_RELAY_STARTING: a E_HELPER_IP_STALE: b E_RELAY_UNREACHABLE: c"),
            Some(E_RELAY_STARTING)
        );
        assert_eq!(
            relay_reach_code("E_HELPER_IP_STALE: a E_RELAY_STARTING: b"),
            Some(E_HELPER_IP_STALE)
        );
        assert_eq!(
            relay_reach_code("E_RELAY_UNREACHABLE: a E_RELAY_STARTING: b"),
            Some(E_RELAY_UNREACHABLE)
        );
        let text = "daal-deploy failed: rc=1 stderr=rotate-tls: E_RELAY_STARTING: the relay answers people but its management port refused the call; it may still be starting: dial tcp 203.0.113.7:17847: connect: connection refused";
        let e = code(map_rotation_err(fail(text)));
        assert!(e.contains(E_RELAY_STARTING) && !e.contains(E_HELPER_IP_STALE), "{e}");
        let e = code(map_deploy_err(fail(text)));
        assert!(e.contains(E_RELAY_STARTING) && !e.contains(E_HELPER_IP_STALE), "{e}");
    }

    /// Wave 11 E2: a reach code the helper marked "nothing sent" keeps
    /// the mark right after the code, for every reach code, through the
    /// rotation mapper too. Without the mark, or with it after another
    /// code, nothing is promoted.
    #[test]
    fn relay_reach_sent_none_moves_up_next_to_the_code() {
        let fail = |s: &str| crate::cli_bridge::BridgeError::SubprocessFailed { rc: 1, stderr: s.into() };
        let text = |e: &WizardError| match e {
            WizardError::Coded(s) => s.clone(),
            other => panic!("not coded: {other:?}"),
        };
        for c in [E_HELPER_IP_STALE, E_RELAY_STARTING, E_RELAY_UNREACHABLE] {
            let stderr = format!("rotate-tls: {c}: sent=none: the relay did not take the call");
            let e = map_rotation_err(fail(&stderr));
            let s = text(&e);
            assert!(s.starts_with(&format!("{c}: sent=none: ")), "{s}");
            assert_eq!(coded_word(&e).as_deref(), Some(c));
            let e = map_deploy_err(fail(&stderr));
            assert!(text(&e).starts_with(&format!("{c}: sent=none: ")), "{e:?}");
            // Without the mark: no prefix.
            let e = map_deploy_err(fail(&format!("rotate-tls: {c}: the relay did not take the call")));
            let s = text(&e);
            assert!(s.starts_with(&format!("{c}: ")) && !s.contains(SENT_NONE), "{s}");
        }
        // The mark after a different (later) code is not promoted.
        let e = map_deploy_err(fail(
            "x: E_HELPER_IP_STALE: a: E_RELAY_STARTING: sent=none: b",
        ));
        let s = text(&e);
        assert!(s.starts_with("E_HELPER_IP_STALE: ") && !s.starts_with("E_HELPER_IP_STALE: sent=none"), "{s}");
        // Nor a mark somewhere later after the same code.
        assert!(!relay_reach_unsent("E_HELPER_IP_STALE: a sent=none: b", E_HELPER_IP_STALE));
        assert!(relay_reach_unsent("E_HELPER_IP_STALE:  sent=none: b", E_HELPER_IP_STALE));
        assert!(!relay_reach_unsent("nothing", E_HELPER_IP_STALE));
    }

    #[test]
    fn list_artifacts_orders_shared_then_raw_then_recipients() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(
            ctx.staging_dir.join(format!("{id}.shared.sbp")),
            b"shared-bytes",
        )
        .unwrap();
        // The raw bundle is deliberately absent: a missing artifact
        // must come back with exists=false so the UI can explain the
        // gap instead of hiding a row the user is looking for.
        for (i, (n, display)) in [("r1", "Bahar"), ("r2", "")].into_iter().enumerate() {
            ctx.db
                .insert_recipient(crate::operator_db::NewRecipientRow {
                    operator_id: id,
                    name: n.into(),
                    display_name: display.into(),
                    address_str: format!("daal1{n}"),
                    // Unique per row: (operator_id, pubkey) is a UNIQUE key.
                    pubkey_x25519_hex: format!("{:02x}", i).repeat(32),
                    fingerprint_hex: format!("{:02x}", i + 0x80).repeat(32),
                    vless_uuid: "u".into(),
                    reality_short_id: "s".into(),
                    hy2_password: "h".into(),
                    naive_password: "n".into(),
                    ws_path: "/w".into(),
                    provisioned_at_unix: 1,
                })
                .unwrap();
        }

        let arts = list_artifacts(&ctx, id).unwrap();
        assert_eq!(arts.len(), 4);
        assert_eq!(arts[0].kind, "shared_sbp");
        assert!(arts[0].exists);
        assert_eq!(arts[0].size_bytes, b"shared-bytes".len() as u64);
        assert_eq!(arts[1].kind, "raw_sbp");
        assert!(!arts[1].exists, "missing files are reported, not hidden");
        assert_eq!(arts[2].kind, "sbpx");
        assert_eq!(arts[2].recipient_label, "Bahar");
        // No display name → fall back to the on-box name rather than
        // rendering a blank row.
        assert_eq!(arts[3].recipient_label, "r2");
    }

    #[test]
    fn list_operators_carries_enough_to_tell_two_relays_apart() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let a = store_cloud_token(&ctx, "hetzner", "tok-a", None).unwrap();
        let b = store_cloud_token(&ctx, "hetzner", "tok-b", None).unwrap();
        set_operator_nickname(&ctx, a, "  Mum's relay  ").unwrap();
        set_helper_ip(&ctx, b, "203.0.113.4", "manual").unwrap();

        let ops = list_operators(&ctx).unwrap();
        let get = |id: i64| ops.iter().find(|o| o.id == id).unwrap();
        assert_eq!(get(a).nickname, "Mum's relay", "nickname is trimmed");
        assert_eq!(get(b).nickname, "");
        assert_eq!(get(b).helper_ip, "203.0.113.4");
        assert!(!get(a).has_signed_sbp);
        assert_eq!(get(a).live_recipient_count, 0);
        assert_eq!(get(a).total_recipient_count, 0);
    }

    /// THE SUMMARY HAS TO ANSWER L6's QUESTION, AND THE QUESTION IS NOT
    /// "what did the operator tick on the plan screen".
    ///
    /// `enabled_families` lives only on the PRE-provision record. A real
    /// provision replaces the stored JSON with the Go `OperatorRecord`,
    /// which has no such field — so on every relay in the field the
    /// summary must fall through to the candidate list, exactly as
    /// `rotation_families` does when it feeds a rebuild.
    ///
    /// If those two rules ever diverge, the L6 sheet predicts a family
    /// set the rebuild will not produce, on the one screen whose button
    /// deletes a server.
    #[test]
    fn list_operators_reports_the_families_a_rebuild_would_be_fed() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cx22",
            "iran-tcp443",
            vec!["vless-reality".into(), "naive".into()],
        )
        .unwrap();

        let one = |ctx: &WizardCtx| list_operators(ctx).unwrap().pop().unwrap();
        let pre = one(&ctx);
        assert_eq!(pre.toolbox_profile, "iran-tcp443");
        assert_eq!(pre.served_families, vec!["vless-reality", "naive"]);

        // What `provision` actually stores: the Go OperatorRecord, with
        // candidates and no enabled_families anywhere in it.
        ctx.db
            .update_record_json(
                id,
                r#"{"provider":"hetzner","server_id":"s-1","region":"fsn1",
                    "server_type":"cx22","public_ip":"5.75.0.1",
                    "toolbox_profile":"iran-tcp443",
                    "publisher_pub_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
                    "candidates":[{"family":"vless-reality"},{"family":"websocket-tls"},
                                  {"family":"naive"},{"family":"websocket-tls"}],
                    "provisioned_at":"2026-05-03T00:00:00Z"}"#,
            )
            .unwrap();
        let post = one(&ctx);
        assert_eq!(
            post.served_families,
            vec!["vless-reality", "websocket-tls", "naive"],
            "a provisioned relay's family set comes from candidates, de-duplicated —              the same rule rotation_families applies when it feeds an L4/L6 rebuild"
        );
        assert_eq!(post.toolbox_profile, "iran-tcp443");
    }

    /// F20: after a standby switch `public_ip` is a reserved address;
    /// the summary carries the server's own one from `server_ipv4`.
    #[test]
    fn list_operators_carries_the_servers_own_ipv4() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        assert_eq!(list_operators(&ctx).unwrap().pop().unwrap().server_ipv4, "");
        ctx.db
            .update_record_json(
                id,
                r#"{"provider":"hetzner","server_id":"s-1","region":"fsn1",
                    "server_type":"cx22","public_ip":"203.0.113.50",
                    "floating_ip_id":"77","server_ipv4":"203.0.113.10",
                    "toolbox_profile":"iran-tcp443",
                    "publisher_pub_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
                    "candidates":[{"family":"vless-reality"}],
                    "provisioned_at":"2026-05-03T00:00:00Z"}"#,
            )
            .unwrap();
        let op = list_operators(&ctx).unwrap().pop().unwrap();
        assert_eq!((op.public_ip.as_str(), op.server_ipv4.as_str()), ("203.0.113.50", "203.0.113.10"));
    }

    // ---- FRP-4b commands -------------------------------------------

    /// Helper: stand up a context whose CLI mock is pre-loaded with
    /// canned record JSON + bind result. Tests can mutate via the
    /// returned MockRunner reference (Arc downcasts not pretty;
    /// instead we own the runner via .with_provision_record /
    /// .with_bind_result before constructing the ctx).
    fn ctx_with_canned(
        now: i64,
        record_json: &str,
        bind: BindResult,
    ) -> (WizardCtx, tempfile::TempDir) {
        let dir = tempdir().unwrap();
        let db = Arc::new(OperatorDb::open_in_memory().unwrap());
        let ks = Arc::new(Keystore::new_in_memory(dir.path()));
        let staging_dir = dir.path().join("staging");
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let cli = MockRunner::new(pricing)
            .with_provision_record(record_json)
            .with_bind_result(bind);
        let cli = Arc::new(cli);
        let clock_arc: Arc<dyn Fn() -> i64 + Send + Sync> = Arc::new(move || now);
        let custody: Arc<dyn DeviceCustody> = Arc::new(
            crate::device_custody::FileCustody::static_test(dir.path()).unwrap(),
        );
        (
            WizardCtx {
                db,
                keystore: ks,
                journal_dir: staging_dir.join("provision-journal"),
                staging_dir,
                cli,
                clock: clock_arc,
                custody,
            },
            dir,
        )
    }

    fn full_record_json() -> String {
        // OperatorRecord with two candidates so BindAndSign would
        // pass RP014 if it ran live; the mock ignores it but the
        // shape lets us drive the JSON parse path.
        r#"{
            "provider":"hetzner","server_id":"mock-1","region":"fsn1",
            "server_type":"cx22","public_ip":"5.75.0.1",
            "toolbox_profile":"iran-default",
            "enabled_families":["vless-reality"],
            "publisher_pub_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
            "mgmt_port":42424,
            "mgmt_tls_fingerprint":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "candidates":[{"family":"vless-reality"}],
            "provisioned_at":"2026-05-03T00:00:00Z",
            "freshness_url":""
        }"#
        .to_string()
    }

    #[test]
    fn provision_run_flips_status_to_provisioned() {
        let bind = BindResult {
            sbp_path: "/tmp/ignored".into(),
            sbp_sha256: "0".repeat(64),
            relay_pack_id: "rp-x".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let (ctx, _dir) = ctx_with_canned(1_700_000_000, &full_record_json(), bind);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();

        let mut events: Vec<ProgressEvent> = vec![];
        let mut on_prog = |ev: ProgressEvent| events.push(ev);
        provision_run(&ctx, id, "", &mut on_prog).unwrap();
        let row = ctx.db.get(id).unwrap();
        assert_eq!(row.status, "provisioned");
        assert_eq!(row.mgmt_port, 42424);
        assert_eq!(
            row.mgmt_tls_fingerprint,
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
        );
        assert!(row.last_provisioned_at_unix.is_some());
        assert!(events.iter().any(|e| e.step == "provision_start"));
        assert!(events.iter().any(|e| e.step == "provision_done"));
    }

    /// The build screen's Cancel: a request left from an earlier run is
    /// cleared before the child starts, the child is told where to look,
    /// and nothing is left behind afterwards.
    #[test]
    fn provision_run_hands_the_child_a_fresh_cancel_file() {
        let bind = BindResult { sbp_path: "/tmp/ignored".into(), ..Default::default() };
        let (base, _dir) = ctx_with_canned(1_700_000_000, &full_record_json(), bind.clone());
        let mock = Arc::new(
            MockRunner::new(test_pricing())
                .with_provision_record(&full_record_json())
                .with_bind_result(bind),
        );
        let ctx = WizardCtx { cli: mock.clone(), ..base };
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(&ctx, id, "fsn1", "cx22", "iran-default", vec!["vless-reality".into()]).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();
        // A stale request from a run that already ended.
        provision_cancel(&ctx, id).unwrap();
        let path = crate::provision_journal::cancel_path(&ctx.journal_dir, id);
        assert!(path.exists(), "provision_cancel wrote no request");

        let mut on_prog = |_ev: ProgressEvent| {};
        provision_run(&ctx, id, "", &mut on_prog).unwrap();
        let seen = mock.provision_cancel_files.lock().unwrap().clone();
        assert_eq!(seen, vec![(Some(path.clone()), false)], "stale request reached the child");
        assert!(!path.exists(), "the cancel request outlived the run");
    }

    #[test]
    fn provision_run_reports_a_missing_publisher_key_as_such() {
        // Replaces the old `provision_run_rejects_wrong_pin`: there is
        // no PIN to get wrong any more. What remains worth asserting is
        // that a genuinely absent secret is named honestly, so the UI
        // can tell "run the migration" apart from "the key is gone".
        let bind = BindResult {
            sbp_path: String::new(),
            sbp_sha256: "0".repeat(64),
            relay_pack_id: "rp-x".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "a b c d".into(),
            fingerprint_fa: "a b c d".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let (ctx, _dir) = ctx_with_canned(1_700_000_000, &full_record_json(), bind);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();
        // Lose the cloud token from both stores.
        ctx.custody.forget(&cloud_alias(id)).unwrap();

        let mut on_prog = |_ev: ProgressEvent| {};
        let err = provision_run(&ctx, id, "", &mut on_prog).unwrap_err();
        assert!(
            err.to_string().starts_with(E_SECRET_MISSING),
            "want E_SECRET_MISSING, got: {err}"
        );

        // Now plant a legacy PIN-sealed copy: the same absence must be
        // reported as recoverable instead.
        ctx.keystore
            .seal(&cloud_alias(id), "123456", b"tok")
            .unwrap();
        let err = provision_run(&ctx, id, "", &mut on_prog).unwrap_err();
        assert!(
            err.to_string().starts_with(E_LEGACY_PIN_REQUIRED),
            "want E_LEGACY_PIN_REQUIRED, got: {err}"
        );
    }

    #[test]
    fn sign_relaypack_records_sbp_metadata() {
        let bind = BindResult {
            sbp_path: "/tmp/0.sbp".into(),
            sbp_sha256: "a".repeat(64),
            relay_pack_id: "rp-abcdefabcdefabcdef".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 1,
            ..Default::default()
        };
        let (ctx, dir) = ctx_with_canned(1_700_000_000, &full_record_json(), bind.clone());
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();

        let mut on_prog = |_ev: ProgressEvent| {};
        provision_run(&ctx, id, "", &mut on_prog).unwrap();

        let out_dir = dir.path().join("out");
        std::fs::create_dir_all(&out_dir).unwrap();
        let res = sign_relaypack(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            &out_dir,
            "Family Relay",
            &mut on_prog,
        )
        .unwrap();
        assert_eq!(res.sbp_sha256, bind.sbp_sha256);
        let row = ctx.db.get(id).unwrap();
        assert_eq!(
            row.signed_sbp_sha256.as_deref(),
            Some(bind.sbp_sha256.as_str())
        );
        assert_eq!(
            row.signed_sbp_relay_pack_id.as_deref(),
            Some(bind.relay_pack_id.as_str())
        );
        assert_eq!(row.signed_sbp_at_unix, Some(1_700_000_000));
    }

    #[test]
    fn sign_relaypack_pipes_priv_key_through_stdin() {
        // The mock records the priv-key bytes it received; this
        // proves the wizard never wrote them to disk.
        use crate::cli_bridge::MockRunner;
        let bind = BindResult {
            sbp_path: String::new(),
            sbp_sha256: "a".repeat(64),
            relay_pack_id: "rp-mockmockmockmock".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "a b c d".into(),
            fingerprint_fa: "a b c d".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let dir = tempdir().unwrap();
        let db = Arc::new(OperatorDb::open_in_memory().unwrap());
        let ks = Arc::new(Keystore::new_in_memory(dir.path()));
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind),
        );
        let mock_ref = mock.clone();
        let ctx_ = WizardCtx {
            db,
            keystore: ks,
            journal_dir: dir.path().join("staging").join("provision-journal"),
            staging_dir: dir.path().join("staging"),
            cli: mock,
            clock: Arc::new(|| 1_700_000_000),
            custody: Arc::new(
                crate::device_custody::FileCustody::static_test(dir.path()).unwrap(),
            ),
        };
        let id = store_cloud_token(&ctx_, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx_,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(&ctx_, id).unwrap();
        set_helper_ip(&ctx_, id, "1.2.3.4", "manual").unwrap();
        let mut on_prog = |_e: ProgressEvent| {};
        provision_run(&ctx_, id, "", &mut on_prog).unwrap();
        let out_dir = dir.path().join("out");
        std::fs::create_dir_all(&out_dir).unwrap();
        let _ = sign_relaypack(&ctx_, id, crate::phase::RELAYPACK_PHASE, &out_dir, "", &mut on_prog).unwrap();

        let captured = mock_ref.last_priv_key.lock().unwrap().clone();
        assert!(captured.is_some(), "mock did not receive priv-key");
        let bytes = captured.unwrap();
        // ed25519 signing key is 64 bytes (seed + pub).
        assert_eq!(bytes.len(), 64, "priv-key length wrong");
    }

    #[test]
    fn sign_relaypack_uses_active_subkey_when_present() {
        use crate::cli_bridge::MockRunner;
        let bind = BindResult {
            sbp_path: String::new(),
            sbp_sha256: "b".repeat(64),
            relay_pack_id: "rp-subkeysubkeysubkey".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "a b c d".into(),
            fingerprint_fa: "a b c d".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind),
        );
        let mock_ref = mock.clone();
        let (ctx, dir, _) = ctx_with_mock(1_700_000_000, mock);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();
        let mut on_prog = |_e: ProgressEvent| {};
        provision_run(&ctx, id, "", &mut on_prog).unwrap();

        let sub_dir = dir.path().join("subkey-active");
        std::fs::create_dir_all(&sub_dir).unwrap();
        let sub_priv_path = sub_dir.join("subkey.priv");
        let sub_cert_path = sub_dir.join("subkey.cert");
        let sub_pub_path = sub_dir.join("subkey.pub");
        let sub_priv = vec![7u8; 64];
        std::fs::write(&sub_priv_path, &sub_priv).unwrap();
        std::fs::write(&sub_cert_path, r#"{"kind":"subkey_cert"}"#).unwrap();
        std::fs::write(&sub_pub_path, &[8u8; 32]).unwrap();
        ctx.db
            .insert_subkey_rotation(
                id,
                "ab".repeat(32).as_str(),
                sub_pub_path.to_str().unwrap(),
                sub_priv_path.to_str().unwrap(),
                sub_cert_path.to_str().unwrap(),
                r#"{"kind":"subkey_cert"}"#,
                "active-test",
                1_700_000_000,
                1_707_776_000,
                1_700_000_000,
            )
            .unwrap();

        let out_dir = dir.path().join("out");
        std::fs::create_dir_all(&out_dir).unwrap();
        let _ = sign_relaypack(&ctx, id, crate::phase::RELAYPACK_PHASE, &out_dir, "", &mut on_prog).unwrap();

        let captured = mock_ref.last_priv_key.lock().unwrap().clone().unwrap();
        assert_eq!(captured, sub_priv, "active sub-key must be sent to signer");
        let cert_path = mock_ref
            .last_subkey_cert_path
            .lock()
            .unwrap()
            .clone()
            .expect("subkey cert path should be passed");
        assert_eq!(cert_path, sub_cert_path);
    }

    #[test]
    fn qr_render_streams_until_callback_returns_false() {
        let bind = BindResult {
            sbp_path: String::new(),
            sbp_sha256: "a".repeat(64),
            relay_pack_id: "rp-x".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "a b c d".into(),
            fingerprint_fa: "a b c d".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let (ctx, dir) = ctx_with_canned(1_700_000_000, &full_record_json(), bind);
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        select_profile(
            &ctx,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        publisher_keygen(&ctx, id).unwrap();
        set_helper_ip(&ctx, id, "1.2.3.4", "manual").unwrap();
        let mut on_prog = |_e: ProgressEvent| {};
        provision_run(&ctx, id, "", &mut on_prog).unwrap();
        let out_dir = dir.path().join("out");
        std::fs::create_dir_all(&out_dir).unwrap();
        let _ = sign_relaypack(&ctx, id, crate::phase::RELAYPACK_PHASE, &out_dir, "", &mut on_prog).unwrap();

        // qr_render reads a staged .sbp; create synthetic files so the
        // existence check passes for both artifact kinds.
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(ctx.staging_dir.join(format!("{id}.sbp")), &[1, 2, 3, 4]).unwrap();
        std::fs::write(
            ctx.staging_dir.join(format!("{id}.shared.sbp")),
            &[5, 6, 7, 8],
        )
        .unwrap();

        let mut got = 0usize;
        let mut on_frame = |_f: FountainFrame| -> bool {
            got += 1;
            got < 3 // stop after 3 frames
        };
        qr_render(&ctx, id, "shared", 256, 10, 7, &mut on_frame).unwrap();
        assert!(got >= 3, "expected at least 3 frames, got {got}");
    }

    /// The QR screen must send the file that can actually connect
    /// someone. `<id>.sbp` is the raw build artifact with no
    /// credentials in it; `<id>.shared.sbp` is the everyone pack. A
    /// stream of flawless frames carrying the wrong file is the exact
    /// failure this asserts against, and nothing downstream can tell
    /// the difference — the frames decode either way.
    #[test]
    fn qr_render_sends_the_shared_pack_not_the_raw_bundle() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.db
            .record_signed_sbp(id, &"a".repeat(64), "rp-x", 1_700_000_000)
            .unwrap();
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(ctx.staging_dir.join(format!("{id}.sbp")), b"raw").unwrap();
        std::fs::write(
            ctx.staging_dir.join(format!("{id}.shared.sbp")),
            b"shared",
        )
        .unwrap();

        let mut on_frame = |_f: FountainFrame| -> bool { false };
        qr_render(&ctx, id, "shared", 96, 4, 1, &mut on_frame).unwrap();
        let path = mock.last_qr_fountain_path.lock().unwrap().clone().unwrap();
        assert_eq!(
            path,
            ctx.staging_dir.join(format!("{id}.shared.sbp")),
            "the QR stream must carry the connectable shared pack"
        );

        qr_render(&ctx, id, "raw", 96, 4, 1, &mut on_frame).unwrap();
        let path = mock.last_qr_fountain_path.lock().unwrap().clone().unwrap();
        assert_eq!(path, ctx.staging_dir.join(format!("{id}.sbp")));
    }

    /// An unknown artifact name must refuse, not silently pick one.
    #[test]
    fn qr_render_refuses_an_unknown_artifact() {
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.db
            .record_signed_sbp(id, &"a".repeat(64), "rp-x", 1_700_000_000)
            .unwrap();
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(ctx.staging_dir.join(format!("{id}.sbp")), b"raw").unwrap();
        let mut on_frame = |_f: FountainFrame| -> bool { false };
        let err = qr_render(&ctx, id, "everything", 96, 4, 1, &mut on_frame)
            .expect_err("unknown artifact must be refused");
        assert!(
            err.to_string().contains("unknown artifact"),
            "unexpected error: {err}"
        );
    }

    /// Asking for the shared pack before it has been built must say so
    /// rather than fall back to the bundle that cannot connect.
    #[test]
    fn qr_render_refuses_when_the_shared_pack_is_missing() {
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing())),
        );
        let id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.db
            .record_signed_sbp(id, &"a".repeat(64), "rp-x", 1_700_000_000)
            .unwrap();
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(ctx.staging_dir.join(format!("{id}.sbp")), b"raw").unwrap();
        let mut on_frame = |_f: FountainFrame| -> bool { false };
        let err = qr_render(&ctx, id, "shared", 96, 4, 1, &mut on_frame)
            .expect_err("a missing shared pack must be refused");
        assert!(
            err.to_string().contains("shared.sbp"),
            "error must name the missing file: {err}"
        );
    }

    // ---- FRP-7 rotation surface ----------------------------------

    /// Give a relay the two DISTINCT providers a publish needs.
    ///
    /// Two, not one, because `freshness::publish` refuses to run below
    /// `MIN_MIRRORS` — a rotation that lands a freshness document on a
    /// single host has quietly handed the censor an off switch while
    /// reporting success, so the guard is load-bearing and every test
    /// that exercises the publish path has to satisfy it honestly.
    fn stage_two_freshness_mirrors(ctx: &WizardCtx, operator_id: i64) {
        crate::freshness::set_pack_url(
            ctx,
            operator_id,
            "https://packs.example.com/operator-1.sbp",
        )
        .unwrap();
        crate::freshness::add_endpoint(
            ctx,
            operator_id,
            crate::freshness::FreshnessEndpointInput {
                kind: "r2".into(),
                public_url: "https://r2.example.com/f.json".into(),
                account_id: "acc".into(),
                bucket: "buck".into(),
                object_key: "f.json".into(),
                access_key_id: "AKIA_TEST".into(),
                secret_access_key: "shhh".into(),
                ..Default::default()
            },
        )
        .unwrap();
        crate::freshness::add_endpoint(
            ctx,
            operator_id,
            crate::freshness::FreshnessEndpointInput {
                kind: "ghpages".into(),
                public_url: "https://o.github.io/r/f.json".into(),
                gh_owner: "o".into(),
                gh_repo: "r".into(),
                gh_path: "f.json".into(),
                gh_pat: "ghp_test".into(),
                ..Default::default()
            },
        )
        .unwrap();
    }

    // -----------------------------------------------------------
    // Wave 3 Step 8 — freshness
    // -----------------------------------------------------------

    /// The single most important property of this feature: a cloud
    /// WRITE credential must not be reachable from the database. If it
    /// were, a publisher's SQLite backup — or the recovery-key export,
    /// or a support bundle — would carry the ability to replace the
    /// document every one of their recipients trusts.
    #[test]
    fn freshness_credentials_never_touch_the_database() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, _m) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        crate::freshness::add_endpoint(
            &ctx,
            id,
            crate::freshness::FreshnessEndpointInput {
                kind: "r2".into(),
                public_url: "https://r2.example.com/f.json".into(),
                account_id: "acc".into(),
                bucket: "buck".into(),
                object_key: "f.json".into(),
                access_key_id: "AKIA_SECRET_ID".into(),
                secret_access_key: "SUPER_SECRET_KEY".into(),
                ..Default::default()
            },
        )
        .unwrap();

        let rows = ctx.db.list_freshness_endpoints(id).unwrap();
        assert_eq!(rows.len(), 1);
        let serialised = serde_json::to_string(&rows[0]).unwrap();
        assert!(
            !serialised.contains("SUPER_SECRET_KEY"),
            "secret access key reached the DB row: {serialised}"
        );
        assert!(
            !serialised.contains("AKIA_SECRET_ID"),
            "access key id reached the DB row: {serialised}"
        );
        // …and the UI shape, which is what actually crosses the IPC
        // boundary, must not carry it either.
        let status = crate::freshness::status(&ctx, id).unwrap();
        let ui = serde_json::to_string(&status).unwrap();
        assert!(!ui.contains("SUPER_SECRET_KEY"), "{ui}");
        assert!(!ui.contains("AKIA_SECRET_ID"), "{ui}");
        // It IS in custody, or the endpoint could never publish.
        let blob = ctx.custody.get(&rows[0].secret_alias).unwrap();
        assert!(String::from_utf8_lossy(&blob).contains("SUPER_SECRET_KEY"));
    }

    /// Deleting an endpoint must forget its key. A cloud write-key
    /// still in the keystore for an account the operator has stopped
    /// thinking about is a live credential nobody is watching.
    #[test]
    fn deleting_an_endpoint_forgets_its_credential() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, _m) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        stage_two_freshness_mirrors(&ctx, id);
        let rows = ctx.db.list_freshness_endpoints(id).unwrap();
        let alias = rows[0].secret_alias.clone();
        assert!(ctx.custody.get(&alias).is_ok());
        crate::freshness::delete_endpoint(&ctx, rows[0].id).unwrap();
        assert!(
            ctx.custody.get(&alias).is_err(),
            "credential survived the endpoint it belonged to"
        );
    }

    /// Two buckets at one provider is not diversity. Refusing it in
    /// code as well as in the schema is what stops the
    /// distinct-provider count — the number the censorship warning is
    /// computed from — being inflated.
    #[test]
    fn a_second_endpoint_at_the_same_provider_is_refused() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, _m) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mk = || crate::freshness::FreshnessEndpointInput {
            kind: "r2".into(),
            public_url: "https://r2.example.com/f.json".into(),
            account_id: "acc".into(),
            bucket: "buck".into(),
            object_key: "f.json".into(),
            access_key_id: "id".into(),
            secret_access_key: "s".into(),
            ..Default::default()
        };
        crate::freshness::add_endpoint(&ctx, id, mk()).unwrap();
        assert!(crate::freshness::add_endpoint(&ctx, id, mk()).is_err());
    }

    /// ONE mirror is worse than none: the publisher believes they are
    /// covered while a censor turns the whole recovery path off with a
    /// single DNS entry. mirror_args must therefore return nothing,
    /// and the pack must be signed with no freshness path at all.
    #[test]
    fn one_configured_provider_yields_no_freshness_path_at_all() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, _m) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        crate::freshness::add_endpoint(
            &ctx,
            id,
            crate::freshness::FreshnessEndpointInput {
                kind: "r2".into(),
                public_url: "https://r2.example.com/f.json".into(),
                account_id: "acc".into(),
                bucket: "buck".into(),
                object_key: "f.json".into(),
                access_key_id: "id".into(),
                secret_access_key: "s".into(),
                ..Default::default()
            },
        )
        .unwrap();
        assert!(crate::freshness::mirror_args(&ctx, id).unwrap().is_empty());
        let st = crate::freshness::status(&ctx, id).unwrap();
        assert_eq!(st.distinct_providers, 1);
        assert_eq!(st.min_mirrors, 2);
        assert!(st.mirrors_in_pack.is_empty());
    }

    /// The relay screen must answer "will the files people already hold
    /// repair themselves?" from what went INTO the pack, never from
    /// what is configured now. Configuring mirrors today does not
    /// change a bundle somebody imported last month.
    #[test]
    fn mirrors_in_pack_reflect_the_signed_pack_not_the_configuration() {
        let bind = BindResult {
            sbp_path: "/tmp/x.sbp".into(),
            sbp_sha256: "a".repeat(64),
            relay_pack_id: "rp-fresh".into(),
            ..Default::default()
        };
        let mock = Arc::new(MockRunner::new(test_pricing()).with_bind_result(bind));
        let (ctx, dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);

        // Signed BEFORE any mirror exists: the pack cannot self-heal.
        sign_relaypack(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            dir.path(),
            "pub",
            &mut |_| {},
        )
        .unwrap();
        assert!(crate::freshness::status(&ctx, id)
            .unwrap()
            .mirrors_in_pack
            .is_empty());
        assert!(mock.last_freshness_mirrors().is_empty());

        // Configuring two providers does NOT retroactively fix it.
        stage_two_freshness_mirrors(&ctx, id);
        assert!(
            crate::freshness::status(&ctx, id)
                .unwrap()
                .mirrors_in_pack
                .is_empty(),
            "configuration must not be mistaken for a signed pack"
        );

        // Only a fresh signature does.
        sign_relaypack(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            dir.path(),
            "pub",
            &mut |_| {},
        )
        .unwrap();
        let st = crate::freshness::status(&ctx, id).unwrap();
        assert_eq!(
            st.mirrors_in_pack,
            vec![
                "r2=https://r2.example.com/f.json".to_string(),
                "ghpages=https://o.github.io/r/f.json".to_string(),
            ]
        );
        assert_eq!(mock.last_freshness_mirrors().len(), 2);
    }

    /// A publish that cannot run must say WHY in a machine-readable
    /// form the UI can render next to the field that fixes it — not
    /// throw a red error with no next step.
    #[test]
    fn publish_reports_the_specific_thing_that_is_missing() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, _m) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);

        // No signed pack yet.
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "no_signed_pack");

        ctx.db
            .record_signed_sbp(id, &"b".repeat(64), "rp-1", 1_700_000_000)
            .unwrap();
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "no_pack_url");

        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/x.sbp").unwrap();
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "too_few_providers");
    }

    /// A helper answering `sign-freshness` the way the real verb does:
    /// the document goes to `--out-file`, the answer to stdout. Any other
    /// add-on verb is unknown. Returns every argument list it saw.
    fn sign_freshness_helper(mock: &MockRunner) -> Arc<std::sync::Mutex<Vec<Vec<String>>>> {
        sign_freshness_helper_with(mock, None)
    }

    /// The same, answering `sign-freshness` with the failure `fail` (a
    /// code) when given. `note-gittag publish` goes through; its entry
    /// in the list ends in `container` when the note carried one.
    fn sign_freshness_helper_with(
        mock: &MockRunner,
        fail: Option<&'static str>,
    ) -> Arc<std::sync::Mutex<Vec<Vec<String>>>> {
        note_helper(mock, fail, None)
    }

    /// The same, and `note-gittag publish` fails with `(exit status,
    /// code)` when `gittag_fail` is given (an empty code prints no
    /// answer). A failed publish is still listed, ending in `container`
    /// when it carried one.
    fn note_helper(
        mock: &MockRunner,
        fail: Option<&'static str>,
        gittag_fail: Option<(i32, &'static str)>,
    ) -> Arc<std::sync::Mutex<Vec<Vec<String>>>> {
        let seen = Arc::new(std::sync::Mutex::new(Vec::<Vec<String>>::new()));
        let s2 = seen.clone();
        *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| {
            let flag = |n: &str| {
                args.iter()
                    .position(|a| a == n)
                    .and_then(|i| args.get(i + 1))
                    .cloned()
                    .unwrap_or_default()
            };
            if args.first().map(String::as_str) == Some("note-gittag")
                && args.get(1).map(String::as_str) == Some("publish")
            {
                let creds: serde_json::Value = serde_json::from_slice(stdin).unwrap_or_default();
                let mut a = args.to_vec();
                if creds.get("container_path").is_some() {
                    a.push("container".into());
                }
                s2.lock().unwrap().push(a);
                if let Some((rc, code)) = gittag_fail {
                    let stderr = if code.is_empty() {
                        "note-gittag: boom\n".to_string()
                    } else {
                        format!("{}\n", serde_json::json!({"ok":false,"verb":"publish","code":code}))
                    };
                    return Err(crate::cli_bridge::BridgeError::SubprocessFailed { rc, stderr });
                }
                let seq = creds["seq"].as_u64().unwrap_or(1);
                return Ok(serde_json::json!({"ok":true,"verb":"publish","changed":true,"reason":"",
                    "seq":seq,"highest_seq":seq,"epoch":2976})
                .to_string()
                .into_bytes());
            }
            s2.lock().unwrap().push(args.to_vec());
            if args.first().map(String::as_str) != Some("sign-freshness") {
                return Err(crate::cli_bridge::BridgeError::SubprocessFailed {
                    rc: 2,
                    stderr: "unknown subcommand\n".into(),
                });
            }
            if let Some(code) = fail {
                return Err(crate::cli_bridge::BridgeError::SubprocessFailed {
                    rc: 3,
                    stderr: format!("{}\n", serde_json::json!({"ok":false,"verb":"sign-freshness","code":code})),
                });
            }
            let doc = serde_json::json!({
                "current_bundle_sha256": flag("--current-bundle-sha256"),
                "current_signed_url": flag("--current-signed-url"),
                "not_after": "2099-01-01T00:00:00Z",
            });
            std::fs::write(flag("--out-file"), doc.to_string()).unwrap();
            Ok(serde_json::json!({"ok":true,"verb":"sign-freshness","not_after":"2099-01-01T00:00:00Z"})
                .to_string()
                .into_bytes())
        }));
        seen
    }

    /// A GitHub note switch that is on, as `addon_notes::gittag_on`
    /// leaves it.
    fn note_switch_on(ctx: &WizardCtx, id: i64) {
        crate::addons::insert(
            ctx,
            &crate::addons::NewAddon {
                operator_id: id,
                kind: Some(crate::addons::AddonKind::Gittag),
                state: Some(crate::addons::AddonState::Ready),
                detail: Some(serde_json::json!({"owner":"o","repo":"abcdefghijkl"})),
                ..Default::default()
            },
        )
        .unwrap();
    }

    /// The same relay with a GitHub note switch (§6.1 B6): the upload's
    /// two words move to `mirrors_skipped`, and the note document is
    /// signed on its own.
    #[test]
    fn publish_with_a_note_switch_signs_the_note_and_says_why_mirrors_were_skipped() {
        use sha2::Digest;
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let seen = sign_freshness_helper(&mock);
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        let pack = b"a signed pack".to_vec();
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &pack).unwrap();
        ctx.db
            .record_signed_sbp(id, &hex::encode(sha2::Sha256::digest(&pack)), "rp-1", 1_700_000_000)
            .unwrap();
        note_switch_on(&ctx, id);

        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "", "{r:?}");
        assert_eq!(r.mirrors_skipped, "no_pack_url");
        assert!(r.note_signed);
        assert_eq!((r.min_mirrors, r.succeeded), (0, 0));
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/x.sbp").unwrap();
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "");
        assert_eq!(r.mirrors_skipped, "too_few_providers");
        assert!(r.note_signed);
        assert!(mock.publish_freshness_calls.lock().unwrap().is_empty());
        let signs: Vec<Vec<String>> = seen
            .lock()
            .unwrap()
            .iter()
            .filter(|a| a[0] == "sign-freshness")
            .cloned()
            .collect();
        assert_eq!(signs.len(), 2);
        // The second document names the pack's address.
        assert!(signs[1].windows(2).any(|w| w[0] == "--current-signed-url"
            && w[1] == "https://packs.example.com/x.sbp"));
    }

    /// A provider that refused the write must be recorded as refused,
    /// per provider, with the provider's own words — and the run must
    /// NOT report success just because the other one worked.
    #[test]
    fn a_refusing_provider_is_recorded_as_refusing() {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        ctx.db
            .record_signed_sbp(id, &"c".repeat(64), "rp-2", 1_700_000_000)
            .unwrap();
        stage_two_freshness_mirrors(&ctx, id);
        mock.publish_freshness_fail
            .lock()
            .unwrap()
            .push("ghpages".into());

        let report = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(report.blocked_reason, "");
        assert_eq!(report.succeeded, 1, "one provider refused");
        assert!(report.succeeded < report.min_mirrors);

        let rows = ctx.db.list_freshness_endpoints(id).unwrap();
        let gh = rows.iter().find(|r| r.kind == "ghpages").unwrap();
        assert!(!gh.last_publish_ok);
        assert_ne!(gh.last_publish_at_unix, 0, "a refusal is still an attempt");
        assert!(gh.last_published_url.is_empty(), "nothing is fetchable there");
        let r2 = rows.iter().find(|r| r.kind == "r2").unwrap();
        assert!(r2.last_publish_ok);
        assert!(!r2.last_published_url.is_empty());
    }

    /// The L3 fast path's promise is the number, so the number is
    /// tested rather than trusted.
    #[test]
    fn l3_budget_is_fifteen_seconds() {
        use std::time::Duration;
        assert_eq!(L3_FAST_PATH_BUDGET, Duration::from_secs(15));
        assert!(!l3_budget_exceeded(Duration::from_secs(15)));
        assert!(l3_budget_exceeded(Duration::from_millis(15_001)));
    }

    fn make_provisioned_op(ctx: &WizardCtx) -> i64 {
        let id = store_cloud_token(ctx, "hetzner", "tok-abc", None).unwrap();
        select_profile(
            ctx,
            id,
            "fsn1",
            "cx22",
            "iran-default",
            vec!["vless-reality".into()],
        )
        .unwrap();
        let _ = publisher_keygen(ctx, id).unwrap();
        let _ = finalize_pre_provision(ctx, id).unwrap();
        // A provisioned relay always has a helper IP: it is the address
        // the cloud firewall was opened for at provision time, and
        // since Wave 3c the L3 arm needs it again to open the window
        // for the bind call. A fixture without one models a state the
        // app cannot reach.
        ctx.db
            .set_helper_ip(id, "1.2.3.4", "manual", 1_700_000_000)
            .unwrap();
        // A provisioned relay's record also carries what provisioning
        // learned about the box: its management plane. Signing asks the
        // relay who it is over that plane — a record without one is a
        // relay nobody can ask, and (since a pack's routes are committed
        // to signed endpoints) one nobody can sign for either.
        let row = ctx.db.get(id).unwrap();
        let mut rec: serde_json::Value = serde_json::from_str(&row.operator_record_json).unwrap();
        if rec.get("mgmt_port").and_then(|p| p.as_i64()).unwrap_or(0) == 0 {
            rec["mgmt_port"] = 42424.into();
            rec["mgmt_tls_fingerprint"] =
                "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef".into();
            ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        }
        // Mark provisioned so rotate_execute's sign_relaypack succeeds.
        ctx.db.mark_provisioned(id, 1_700_000_000).unwrap();
        id
    }

    #[test]
    fn rotate_recommend_explanation_path() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = make_provisioned_op(&ctx);
        // Replace MockRunner with a canned recommendation
        let mock = Arc::new(
            MockRunner::new(Pricing {
                provider: "hetzner".into(),
                region: "fsn1".into(),
                server_type: "cx22".into(),
                hourly_eur: 0.0,
                monthly_eur: 0.0,
                included_traffic_tb_per_month: None,
                overage_eur_per_gb: None,
            })
            .with_rotation_recommendation(crate::cli_bridge::RotationRecommendation {
                level: "L3".into(),
                confidence: "high".into(),
                reason: "tcp_reset on burned IP".into(),
                reason_code: "address_reset_attributed".into(),
                reason_detail: String::new(),
                est_wallclock: "~10s".into(),
                override_levels: vec!["L4".into(), "L2".into()],
                action: Default::default(),
                grounded: Default::default(),
                evidence: Default::default(),
            }),
        );
        let ctx2 = WizardCtx {
            db: ctx.db.clone(),
            keystore: ctx.keystore.clone(),
            journal_dir: ctx.journal_dir.clone(),
            staging_dir: ctx.staging_dir.clone(),
            cli: mock,
            clock: ctx.clock.clone(),
            custody: ctx.custody.clone(),
        };
        // A selector Explanation as the shipped phase emits it.
        let exp = format!(
            r#"{{"pick":{{"exposure_mode":"direct_vps"}},"failures":[],"phase":"{}"}}"#,
            crate::phase::RELAYPACK_PHASE
        );
        let r = rotate_recommend(&ctx2, id, RotateRecommendInput::Explanation(exp)).unwrap();
        assert_eq!(r.level, "L3");
        assert_eq!(r.confidence, "high");
        assert_eq!(r.est_wallclock, "~10s");
    }

    #[test]
    fn rotate_recommend_context_path() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = make_provisioned_op(&ctx);
        let r = rotate_recommend(
            &ctx,
            id,
            RotateRecommendInput::Context(crate::cli_bridge::RotateContext {
                failure_classifications: vec!["sni_rst".into()],
                network_signals: vec![],
                exposure_mode: "direct_vps".into(),
                credential_leak_suspected: false,
            }),
        )
        .unwrap();
        // MockRunner returns the L1 default for an empty
        // recommendation slot — that's the smoke we're after; live
        // wiring goes through the Go binary covered by
        // publisher/deploy/cli/cli_test.go.
        assert!(!r.level.is_empty());
        assert!(!r.confidence.is_empty());
    }

    #[test]
    fn rotate_revert_with_no_history_errors() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = make_provisioned_op(&ctx);
        let err = rotate_revert(&ctx, id).unwrap_err();
        match err {
            WizardError::Db(DbError::NotFound(x)) if x == id => (),
            e => panic!("unexpected error: {e:?}"),
        }
    }

    // ---------------------------------------------------------------
    // WAVE 6: one executor, and the guarantees it actually keeps.
    //
    // The Go `rotation.Executor` used to carry the budget, the
    // transaction and a Revert, and had no production caller — so all
    // three were pinned by tests on a path no user could reach. These
    // are the same properties, asserted on the path that runs. See
    // docs/decisions/0004-one-rotation-executor.md.
    // ---------------------------------------------------------------

    /// Put the relay on a floating IP so the next L3 is a swap BETWEEN
    /// two floating addresses — the shape whose old address gets
    /// released, and therefore the irreversible one.
    fn put_on_floating_ip(ctx: &WizardCtx, id: i64, fip: &str, addr: &str) {
        let cur = ctx.db.get(id).unwrap().operator_record_json;
        let mut v: serde_json::Value = serde_json::from_str(&cur).unwrap();
        v["floating_ip_id"] = serde_json::Value::String(fip.into());
        v["public_ip"] = serde_json::Value::String(addr.into());
        ctx.db
            .update_record_json(id, &serde_json::to_string(&v).unwrap())
            .unwrap();
    }

    /// AN L3 THAT RELEASED THE OLD ADDRESS CANNOT BE UNDONE BY GOING
    /// BACK TO THE OLD PACK, AND NOW SAYS SO.
    ///
    /// Before Wave 6 `rotate_revert` would cheerfully re-activate that
    /// pack: correctly signed, in date, naming an address that had been
    /// handed back to the provider and might already be routing to
    /// another customer's server. The operator got a working-looking
    /// .sbp under a button labelled "revert".
    #[test]
    fn revert_refuses_after_an_l3_that_released_the_address() {
        let (ctx, _dir, _mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        // A prior row, so there is something for a revert to aim at and
        // the refusal is about the verdict rather than an empty history.
        ctx.db
            .record_rotated_sbp(
                id,
                1_699_000_000,
                "/tmp/prev.sbp",
                &"a".repeat(64),
                "rp-prev",
                1,
                "L1 | seed",
                &PriorPackFate::Dead("seed".into()),
            )
            .unwrap();
        let mut on_prog = |_: ProgressEvent| {};
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect("the swap itself must succeed");

        let history = ctx.db.list_signed_sbps_history(id).unwrap();
        let active = history.iter().find(|r| r.active).unwrap();
        assert!(
            !active.prior_pack_still_serves,
            "an L3 that releases the address it moved off must not claim the old pack still works"
        );

        match rotate_revert(&ctx, id).unwrap_err() {
            WizardError::Db(DbError::Irreversible { reason, .. }) => {
                assert!(
                    reason.contains("handed back to the provider"),
                    "the refusal must say what happened to the relay, got: {reason}"
                );
            }
            e => panic!("revert must refuse after a released address, got {e:?}"),
        }
        // And it must refuse WITHOUT touching the history: a refusal
        // that half-applied would be worse than the bug it replaced.
        let after = ctx.db.list_signed_sbps_history(id).unwrap();
        assert_eq!(after.iter().filter(|r| r.active).count(), 1);
        assert_eq!(
            after.iter().find(|r| r.active).unwrap().relay_pack_id,
            "rp-rotated"
        );
    }

    /// THE ONE RUNG THAT IS GENUINELY REVERSIBLE.
    ///
    /// An L3 off the server's own PRIMARY address never releases
    /// anything — the provider ties that address to the server for its
    /// life — so the relay keeps answering on it and the superseded pack
    /// keeps connecting. This is the only shape on the ladder where
    /// "revert" is a real recovery, and it must still work.
    #[test]
    fn revert_is_allowed_after_an_l3_off_the_servers_primary_address() {
        let (ctx, _dir, _mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        // No floating IP: the relay is on the address it was born with.
        {
            let cur = ctx.db.get(id).unwrap().operator_record_json;
            let mut v: serde_json::Value = serde_json::from_str(&cur).unwrap();
            v["public_ip"] = serde_json::Value::String("91.98.92.73".into());
            ctx.db
                .update_record_json(id, &serde_json::to_string(&v).unwrap())
                .unwrap();
        }
        ctx.db
            .record_rotated_sbp(
                id,
                1_699_000_000,
                "/tmp/prev.sbp",
                &"a".repeat(64),
                "rp-primary-pack",
                1,
                "L1 | seed",
                &PriorPackFate::Dead("seed".into()),
            )
            .unwrap();
        let mut on_prog = |_: ProgressEvent| {};
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect("a first L3 must succeed");

        let active = ctx
            .db
            .list_signed_sbps_history(id)
            .unwrap()
            .into_iter()
            .find(|r| r.active)
            .unwrap();
        assert!(
            active.prior_pack_still_serves,
            "the primary address cannot be released, so the pack naming it still works"
        );

        let restored = rotate_revert(&ctx, id).expect("this one really is reversible");
        assert_eq!(restored.relay_pack_id, "rp-primary-pack");
        assert!(restored.active);
    }

    /// THE DESTROY-AND-REBUILD RUNGS ARE IRREVERSIBLE, INCLUDING L1.
    ///
    /// That surprises people, so it is pinned: `rotate_execute`'s L1 and
    /// L2 arms run reprovision + provision, exactly like L4/L5/L6. The
    /// in-place credential and disguise rotations are different commands
    /// (`rotate_credentials` / `rotate_tls`) that supersede no pack and
    /// never reach here.
    #[test]
    fn revert_refuses_after_every_destroy_and_rebuild_rung() {
        for level in ["L1", "L2", "L4", "L5", "L6"] {
            let (ctx, _dir, _mock) = l3_ctx();
            let id = make_provisioned_op(&ctx);
            ctx.db
                .record_rotated_sbp(
                    id,
                    1_699_000_000,
                    "/tmp/prev.sbp",
                    &"a".repeat(64),
                    "rp-prev",
                    1,
                    "L1 | seed",
                    &PriorPackFate::Dead("seed".into()),
                )
                .unwrap();
            let mut on_prog = |_: ProgressEvent| {};
            rotate_execute(
                &ctx,
                id,
                RotateExecuteInput {
                    level: level.into(),
                    reason: "burned".into(),
                    new_region: Some("nbg1".into()),
                    new_provider: Some("vultr".into()),
                    // L5's other two required halves. This loop drives
                    // every destroy-and-rebuild rung through one input,
                    // so it carries the superset; the guards only
                    // demand these of L5.
                    new_server_type: Some("vc2-1c-1gb".into()),
                    new_provider_token: Some("tok-vultr".into()),
                    new_toolbox_profile: Some("iran-tcp443".into()),
                    ..Default::default()
                },
                &mut on_prog,
            )
            .unwrap_or_else(|e| panic!("{level} rotation failed: {e}"));

            match rotate_revert(&ctx, id).unwrap_err() {
                WizardError::Db(DbError::Irreversible { reason, .. }) => assert!(
                    reason.contains("deletes the relay"),
                    "{level}: the refusal must name the rebuild, got: {reason}"
                ),
                e => panic!("{level}: revert must refuse after a rebuild, got {e:?}"),
            }
        }
    }

    /// A MID-FLIGHT FAILURE MUST NOT LEAVE A SECOND BILLED ADDRESS.
    ///
    /// This is the deleted Go executor's `l3Swap.rollback`, on the path
    /// that runs. The address has landed and been persisted; the re-sign
    /// then fails. The record must go back to the address the
    /// distributed packs name, AND the address the rotation took must be
    /// handed back — otherwise it sits attached and billing under a
    /// record that no longer mentions it, invisible to every screen in
    /// the app, and the operator's retry reserves a third one.
    #[test]
    fn a_failed_l3_gives_back_the_address_it_had_already_taken() {
        let bind = BindResult {
            sbp_path: "/tmp/x.sbp".into(),
            sbp_sha256: "b".repeat(64),
            relay_pack_id: "rp-x".into(),
            fingerprint_hex: "e".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 2,
            ..Default::default()
        };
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
            .with_provision_record(full_record_json())
            .with_bind_result(bind)
            .with_bind_error("re-sign failed: custody locked"),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        let before = ctx.db.get(id).unwrap().operator_record_json;

        let mut on_prog = |_: ProgressEvent| {};
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect_err("a failed re-sign must fail the rotation");
        assert!(err.to_string().contains("custody locked"), "{err}");

        // The record is back on the address every distributed pack names.
        assert_eq!(
            ctx.db.get(id).unwrap().operator_record_json,
            before,
            "a failed L3 must leave the record on the working relay"
        );
        // And the address it took has been handed back — the NEW id and
        // the NEW address, not the prior pair the success path releases.
        let released = mock.release_fip_calls.lock().unwrap().clone();
        assert_eq!(
            released.len(),
            1,
            "the address the failed rotation reserved was never given back: {released:?}"
        );
        assert!(
            released[0].starts_with("fip-new "),
            "the unwind released the wrong address: {}",
            released[0]
        );
        // Nothing was committed.
        assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
    }

    /// AND WHEN IT CANNOT HAND IT BACK, IT NAMES WHAT IT LEFT BEHIND.
    ///
    /// The unwind runs on a path that is already failing, so it cannot
    /// replace the operator's error — but a silent leak is a billed
    /// address with no id anywhere on screen. The id and the address go
    /// onto the error instead.
    #[test]
    fn an_unwind_that_cannot_release_names_the_address_it_leaked() {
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
            .with_provision_record(full_record_json())
            .with_bind_error("re-sign failed: custody locked")
            .with_release_fip_error("floating-ip release: relay did not answer"),
        );
        let (ctx, _dir, _mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");

        let mut on_prog = |_: ProgressEvent| {};
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect_err("a failed re-sign must fail the rotation");
        let msg = err.to_string();
        assert!(
            msg.contains("fip-new") && msg.contains("still billing"),
            "an address the unwind could not release must be named and priced: {msg}"
        );
    }

    #[test]
    fn list_rotation_history_empty_returns_empty_vec() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let id = make_provisioned_op(&ctx);
        let history = list_rotation_history(&ctx, id).unwrap();
        assert!(history.is_empty());
    }

    #[test]
    fn rotate_execute_l3_assigns_fip_before_signing_and_records_history() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated.sbp".into(),
            sbp_sha256: "b".repeat(64),
            relay_pack_id: "rp-rotated".into(),
            fingerprint_hex: "e".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 2,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind.clone()),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mut events = Vec::new();
        let mut on_prog = |e: ProgressEvent| events.push(e);

        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        // The pack the signer produced is the one reported. (What it
        // COMMITS the relay to is filled in from what it was signed
        // from, so the canned bytes-level result is compared on its own
        // fields.)
        assert_eq!(out.bind_result.sbp_sha256, bind.sbp_sha256);
        assert_eq!(out.bind_result.relay_pack_id, bind.relay_pack_id);
        assert_eq!(out.bind_result.sbp_path, bind.sbp_path);
        assert_eq!(out.bind_result.shared_risk_edges, bind.shared_risk_edges);
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 1);
        assert_eq!(mock.assign_fip_calls.lock().unwrap()[0].fip_id, "fip-new");
        // WAVE 3c. The swap is not a pure cloud-API call any more: the
        // relay has to be told to configure the address on its
        // interface, over a signed request inside a firewall window
        // opened for this device. `daal-deploy assign-fip` exits 2
        // without both inputs, so an L3 that reached the CLI with
        // either one missing could never complete against a real relay
        // — and would fail AFTER the operator pressed go, not before.
        assert_eq!(mock.assign_fip_calls.lock().unwrap()[0].helper_ip, "1.2.3.4");
        assert_eq!(mock.assign_fip_calls.lock().unwrap()[0].priv_key_len, 64);
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
        assert!(ctx
            .db
            .get(id)
            .unwrap()
            .operator_record_json
            .contains("\"floating_ip_id\":\"fip-new\""));
        let history = ctx.db.list_signed_sbps_history(id).unwrap();
        assert_eq!(history.len(), 1);
        assert!(history[0].active);
        assert!(events.iter().any(|e| e.step == "rotate_provider_done"));
    }

    /// THE NO-OP THAT REPORTED SUCCESS.
    ///
    /// The address-swap sheet used to pre-fill the field with the id the
    /// relay was ALREADY on and enable the button. Pressing it ran a
    /// rotation that attached the same address, wrote a history row,
    /// published a freshness document and told the operator "the relay
    /// now answers on the new address" — while it sat on the burned one
    /// and the operator stopped looking. A failure that reports success
    /// is worse than one that reports failure.
    #[test]
    fn rotate_execute_l3_refuses_reattaching_the_current_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        // The relay is already on fip-42.
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["floating_ip_id"] = serde_json::Value::String("fip-42".into());
        ctx.db
            .update_record_json(id, &serde_json::to_string(&rec).unwrap())
            .unwrap();

        let before = ctx.db.get(id).unwrap().operator_record_json;
        let mut on_prog = |_: ProgressEvent| {};
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-42".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            err.to_string().contains("already on floating IP fip-42"),
            "the refusal must name the mistake: {err}"
        );
        // The provider was never touched, no history row was written,
        // and the record is byte-identical.
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 0);
        assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
        assert_eq!(ctx.db.get(id).unwrap().operator_record_json, before);
    }

    /// Set the record's standby address (wave 9, lane A tests).
    fn set_standby(ctx: &WizardCtx, id: i64, fip: &str, addr: &str) {
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["standby"] = serde_json::json!({"floating_ip_id": fip, "ip": addr});
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
    }

    /// STANDBY-ID-AS-NEW (wave 9, lane A, seen on the phone 2026-12-12).
    /// The standby's id (or its address) typed as the new address is
    /// refused before the hosting company is touched: no assign, no
    /// give-back, no kept entry, the record byte-identical, and no
    /// staging copy left behind. A stale kept entry for the standby still
    /// gets the standby answer, and stays as it was.
    #[test]
    fn rotate_execute_l3_refuses_the_standby_address() {
        for (typed, stale_kept) in [("fip-sb", false), ("192.0.2.1", false), ("fip-sb", true)] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = make_provisioned_op(&ctx);
            put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
            set_standby(&ctx, id, "fip-sb", "192.0.2.1");
            let stale = crate::operator_db::KeptAddress {
                kept: "leaked_new".into(),
                ip: "192.0.2.1".into(),
                fip_id: "fip-sb".into(),
                at: 1,
                ..Default::default()
            };
            if stale_kept {
                ctx.db.add_kept_address(id, stale.clone()).unwrap();
            }
            let before = ctx.db.get(id).unwrap().operator_record_json;
            let kept_before = ctx.db.kept_addresses(id).unwrap();

            let err = l3(&ctx, typed).unwrap_err();
            assert!(err.to_string().starts_with(E_ADDRESS_IS_STANDBY), "{typed}: {err}");
            assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 0);
            assert!(mock.release_fip_calls.lock().unwrap().is_empty());
            assert_eq!(ctx.db.kept_addresses(id).unwrap(), kept_before);
            assert_eq!(kept_before.len(), usize::from(stale_kept));
            assert_eq!(ctx.db.get(id).unwrap().operator_record_json, before);
            assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
            assert!(!ctx.staging_dir.join(format!("{id}.rotate.record.json")).exists());
        }
    }

    /// Defence in depth: an L3 whose new floating IP turned out to be the
    /// restored record's own standby (same id; the up-front refusal is
    /// bypassed here by an empty field the mock "reserves" as that id) is
    /// undone without listing it as leaked and without a give-back. The
    /// error never says "could NOT be given back" or "still billing".
    #[test]
    fn rotate_execute_l3_undo_never_lists_or_gives_back_the_standby() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        // The mock reserves "fip-reserved-by-cli" at 198.51.100.20.
        set_standby(&ctx, id, "fip-reserved-by-cli", "198.51.100.20");
        *mock.bind_error.lock().unwrap() = Some("bind: standby is the address recipients already dial".into());
        let before = ctx.db.get(id).unwrap().operator_record_json;

        let s = l3(&ctx, "").unwrap_err().to_string();
        assert!(s.starts_with("E_ADDRESS_MOVE_UNDONE: "), "{s}");
        let head = s.split(':').nth(1).unwrap().trim();
        assert_eq!(head.split(' ').nth(2), Some("-"), "{s}");
        assert!(!s.contains("could NOT be given back") && !s.contains("still billing"), "{s}");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert!(ctx.db.kept_addresses(id).unwrap().is_empty());
        assert_eq!(ctx.db.get(id).unwrap().operator_record_json, before);
    }

    /// Wave 9 review A-IP-ONLY: the standby's ADDRESS under ANOTHER id is
    /// a separate floating IP that bills (the hosting company handed the
    /// address out again after the named one was deleted). The undo still
    /// lists it, tries the give-back, and names the leak when the helper
    /// refuses it as in use: never hidden.
    #[test]
    fn rotate_execute_l3_undo_names_the_standby_address_under_another_id() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        // The mock gives "fip-x" the address 198.51.100.6.
        set_standby(&ctx, id, "fip-sb", "198.51.100.6");
        *mock.bind_error.lock().unwrap() = Some("bind: standby is the address recipients already dial".into());
        *mock.release_fip_fail.lock().unwrap() = Some((
            2,
            "E_ADDRESS_IN_USE: floating IP fip-x is this relay's standby address; nothing was changed\n".into(),
        ));
        let s = l3(&ctx, "fip-x").unwrap_err().to_string();
        assert!(s.starts_with("E_ADDRESS_MOVE_UNDONE: "), "{s}");
        let head = s.split(':').nth(1).unwrap().trim();
        assert_eq!(head.split(' ').nth(2), Some("fip-x"), "{s}");
        assert!(s.contains("still billing"), "{s}");
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);
        assert_eq!(kept_of(&ctx, id), vec![("leaked_new".to_string(), "198.51.100.6".to_string(), "fip-x".to_string())]);
        // The card shows it: same address as the standby, another id.
        assert_eq!(kept_address_summaries(&ctx, id).unwrap().len(), 1);
    }

    /// The helper refusing the undo's give-back (E_ADDRESS_IN_USE) for a
    /// floating IP the record does not name is a named leak like any
    /// other failure; so is any other refusal.
    #[test]
    fn rotate_execute_l3_undo_treats_a_refused_give_back_as_a_leak() {
        for stderr in [
            "E_ADDRESS_IN_USE: floating IP fip-new is this relay's standby address; nothing was changed\n",
            "E_ADDRESS_MISMATCH: floating IP fip-new has a different address; nothing was changed\n",
        ] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = make_provisioned_op(&ctx);
            put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
            *mock.bind_error.lock().unwrap() = Some("bind: refused".into());
            *mock.release_fip_fail.lock().unwrap() = Some((2, stderr.into()));
            let s = l3(&ctx, "fip-new").unwrap_err().to_string();
            assert!(s.contains("still billing"), "{s}");
            assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);
            assert_eq!(kept_of(&ctx, id), vec![("leaked_new".to_string(), "198.51.100.8".to_string(), "fip-new".to_string())]);
        }
    }

    /// A stale kept entry for an address the relay uses (here its
    /// standby) is not counted twice: current + standby + one real kept
    /// address is three, and a move is allowed past the count.
    #[test]
    fn rotate_execute_l3_counts_a_stale_standby_entry_once() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        set_standby(&ctx, id, "fip-sb", "192.0.2.1");
        for (fip, ip) in [("fip-9", "192.0.2.9"), ("fip-sb", "192.0.2.1")] {
            ctx.db
                .add_kept_address(
                    id,
                    crate::operator_db::KeptAddress { kept: "not_told".into(), ip: ip.into(), fip_id: fip.into(), at: 1, ..Default::default() },
                )
                .unwrap();
        }
        // A bind failure stops the move after the count; what matters is
        // that it got as far as the hosting company.
        *mock.bind_error.lock().unwrap() = Some("bind: refused".into());
        let e = l3(&ctx, "fip-new").unwrap_err();
        assert!(!e.to_string().starts_with(E_RELAY_ADDRESSES_FULL), "{e}");
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 1);
    }

    /// The previous address is released AFTER the history row commits,
    /// and never before.
    ///
    /// Hetzner keeps both attached across the swap, which is the
    /// rotation's safety property — every distributed pack keeps working
    /// until the new one is signed. It is also why the release leg is
    /// mandatory rather than cosmetic: without it the old address stays
    /// attached, stays billing, and keeps serving, while two
    /// operator-facing strings say it does not.
    #[test]
    fn rotate_execute_l3_releases_the_previous_address_after_the_commit() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["floating_ip_id"] = serde_json::Value::String("fip-old".into());
        // A relay on a floating IP has that address in its record — the
        // assign path refuses to swap one that does not. The fixture
        // has to carry it because the release leg needs the ADDRESS,
        // not just the id: the provider takes an id, the RELAY takes an
        // address, and by the time the release runs the stored record
        // has already been replaced with the new one.
        rec["public_ip"] = serde_json::Value::String("203.0.113.9".into());
        ctx.db
            .update_record_json(id, &serde_json::to_string(&rec).unwrap())
            .unwrap();

        let mut on_prog = |_: ProgressEvent| {};
        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();
        assert_eq!(out.level, "L3");
        let released = mock.release_fip_calls.lock().unwrap().clone();
        // The id AND the address. The address is what the relay is told
        // to drop; without it the CLI refuses the release outright,
        // because handing an address back to the provider pool while a
        // live box still has it configured is how another customer is
        // issued an address this relay still answers on.
        assert_eq!(
            released,
            vec!["fip-old 203.0.113.9".to_string()],
            "the address the relay moved off was never given back — it keeps billing and keeps serving"
        );
        // And it happened after the commit: the history row exists.
        assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
    }

    /// L6's payload is the toolbox profile. Without a refusal,
    /// `new_toolbox_profile: None` made it an expensive L1 — the box is
    /// destroyed, every distributed pack is invalidated, and the wire
    /// shape is unchanged.
    #[test]
    fn rotate_execute_l6_requires_a_profile_that_differs() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L6".into(),
                reason: "profile".into(),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(err.to_string().contains("DIFFERENT toolbox profile"), "{err}");

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L6".into(),
                reason: "profile".into(),
                new_toolbox_profile: Some("iran-default".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(err.to_string().contains("already on iran-default"), "{err}");
        // Nothing was rebuilt on either refusal, which is the point:
        // the box is deleted before the profile is ever resolved.
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
    }

    /// L6's POSITIVE PATH: the profile reaches BOTH legs of the rebuild.
    ///
    /// The refusal test above proves the rung will not run without a
    /// profile. It cannot prove the profile arrives, and the two legs
    /// carry it for different reasons: `reprovision` needs it because
    /// that is where the record's own toolbox_profile is rewritten, and
    /// `provision` needs it because that is what picks the candidate
    /// list the box is actually built with. An L6 that forwarded it to
    /// only one of them succeeds, writes history, publishes a
    /// freshness document, and rebuilds the wrong wire shape.
    ///
    /// The FAMILIES half is asserted here too, and it is the half a
    /// screen has to reason about. `rotation_families` hands the
    /// rebuild the relay's CURRENT family list, and the Go side keeps
    /// only the ones the target profile also carries — so the
    /// intersection can shrink the set and can never grow it. That is
    /// what makes a "different profile, same resulting families"
    /// selection a destroy-and-rebuild for no observable change, which
    /// the wizard's same-slug refusal does not catch and the confirm
    /// sheet therefore has to.
    #[test]
    fn rotate_execute_l6_forwards_the_profile_to_both_legs() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l6.sbp".into(),
            sbp_sha256: "e".repeat(64),
            relay_pack_id: "rp-rotated-l6".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        // The record the rebuild reads: a relay serving the four
        // default families of iran-default.
        let record = r#"{
            "provider":"hetzner","server_id":"mock-1","region":"fsn1",
            "server_type":"cx22","public_ip":"5.75.0.1",
            "toolbox_profile":"iran-default",
            "publisher_pub_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
            "mgmt_port":42424,
            "mgmt_tls_fingerprint":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
            "candidates":[{"family":"vless-reality"},{"family":"websocket-tls"},
                          {"family":"naive"},{"family":"hysteria2"}],
            "provisioned_at":"2026-05-03T00:00:00Z"
        }"#;
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(record)
                .with_bind_result(bind),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        ctx.db.update_record_json(id, record).unwrap();
        let mut on_prog = |_e: ProgressEvent| {};

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L6".into(),
                reason: "quic-shaped flows are the signal here".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_toolbox_profile: Some("iran-tcp443".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let repro = mock.reprovision_calls.lock().unwrap();
        assert_eq!(repro.len(), 1);
        assert_eq!(repro[0].new_toolbox_profile.as_deref(), Some("iran-tcp443"));
        drop(repro);

        let profiles = mock.provision_profiles.lock().unwrap();
        assert_eq!(profiles.len(), 1);
        assert_eq!(
            profiles[0].0, "iran-tcp443",
            "the rebuild was handed the profile the operator chose"
        );
        assert_eq!(
            profiles[0].1,
            vec!["vless-reality", "websocket-tls", "naive", "hysteria2"],
            "the rebuild is fed the relay's CURRENT families; the Go side intersects them              with the target profile, which is why an L6 can only ever remove a family"
        );
        drop(profiles);

        // The region did not move, so the cover host reprovision picked
        // must be carried across — an L6 is not an L4.
        assert_eq!(
            mock.provision_targets.lock().unwrap()[0],
            ("hetzner".to_string(), "fsn1".to_string())
        );
    }

    /// THE ROTATION'S DOCUMENT HAS TO BE ADDRESSED TO THE PACKS PEOPLE
    /// ARE ACTUALLY HOLDING.
    ///
    /// `relay_pack_id` is a hash of provider|server_id|region|public_ip|
    /// families, so re-signing after an L3 produces a NEW id. The
    /// document goes to the same object URL every recipient polls, and
    /// a recipient compares it against the id stamped on its own route
    /// rows — the OLD one. Without the supersedes list every device
    /// rejects the document that repairs it while the publisher's
    /// screen reports a successful two-mirror publish.
    ///
    /// And the sequence has to strictly advance, with the counter
    /// persisted: derived from the clock alone, a machine whose clock
    /// went backwards mints a document the whole fleet refuses.
    #[test]
    fn rotate_execute_publishes_a_document_that_supersedes_the_prior_packs() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        stage_two_freshness_mirrors(&ctx, id);
        ctx.db
            .set_freshness_pack_url(id, "https://packs.example.com/relay.sbp")
            .unwrap();
        // Two earlier packs are already in people's hands.
        ctx.db
            .record_rotated_sbp(id, 1_699_000_000, "/tmp/a.sbp", &"a".repeat(64), "rp-old", 1, "seed", &PriorPackFate::StillServes)
            .unwrap();
        ctx.db
            .record_rotated_sbp(id, 1_699_100_000, "/tmp/b.sbp", &"b".repeat(64), "rp-older", 1, "seed", &PriorPackFate::StillServes)
            .unwrap();

        let mut on_prog = |_: ProgressEvent| {};
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let pf = mock.publish_freshness_calls.lock().unwrap();
        assert_eq!(pf.len(), 1, "the rotation must publish");
        assert_eq!(pf[0].relay_pack_id, "rp-rotated");
        let mut sup = pf[0].supersedes.clone();
        sup.sort();
        assert_eq!(
            sup,
            vec!["rp-old".to_string(), "rp-older".to_string()],
            "the document does not name the packs recipients are holding, so none of them will accept it"
        );
        assert!(
            pf[0].sequence > pf[0].min_sequence,
            "sequence {} does not advance past the last published {}",
            pf[0].sequence,
            pf[0].min_sequence
        );
        drop(pf);

        // The counter is persisted, so the NEXT publish cannot re-use
        // it even if the clock has since gone backwards.
        let stored = ctx.db.get(id).unwrap().freshness_last_sequence;
        assert!(stored > 0, "the published sequence was not persisted");
    }

    /// B2 (specs/update-ladder-v2.md §6.1): a rotation of a relay with
    /// no mirror publishes when the relay's GitHub note switch is on. The
    /// note document names the new pack and supersedes the old ones, and
    /// the "will not learn about this rotation" message is not given.
    /// With neither a mirror nor a switch it still is.
    #[test]
    fn rotate_execute_publishes_the_note_document_for_a_relay_with_only_a_note_switch() {
        for with_switch in [true, false] {
            let (ctx, _dir, mock) = l3_ctx();
            *mock.bind_writes_pack.lock().unwrap() = true;
            let seen = sign_freshness_helper(&mock);
            let id = make_provisioned_op(&ctx);
            ctx.db
                .record_rotated_sbp(id, 1_699_000_000, "/tmp/a.sbp", &"a".repeat(64), "rp-old", 1, "seed", &PriorPackFate::StillServes)
                .unwrap();
            if with_switch {
                note_switch_on(&ctx, id);
            }
            let mut steps: Vec<String> = Vec::new();
            let mut on_prog = |e: ProgressEvent| steps.push(e.step);
            rotate_execute(
                &ctx,
                id,
                RotateExecuteInput {
                    level: "L3".into(),
                    reason: "ip burned".into(),
                    new_floating_ip_id: Some("fip-new".into()),
                    ..Default::default()
                },
                &mut on_prog,
            )
            .unwrap();

            assert!(mock.publish_freshness_calls.lock().unwrap().is_empty(), "no mirror: no upload");
            let signs: Vec<Vec<String>> = seen
                .lock()
                .unwrap()
                .iter()
                .filter(|a| a[0] == "sign-freshness")
                .cloned()
                .collect();
            let skipped = steps.iter().any(|s| s == "publish_freshness_skipped");
            if with_switch {
                assert_eq!(signs.len(), 1, "the rotation must sign the note document");
                let a = &signs[0];
                let val = |n: &str| a.iter().position(|x| x == n).map(|i| a[i + 1].clone());
                assert_eq!(val("--relay-pack-id").as_deref(), Some("rp-rotated"));
                assert_eq!(val("--supersedes").as_deref(), Some("rp-old"));
                assert_eq!(val("--ttl-hours").as_deref(), Some("360"));
                assert!(val("--current-signed-url").is_none());
                assert!(!skipped, "{steps:?}");
            } else {
                assert!(signs.is_empty());
                assert!(skipped, "{steps:?}");
            }
        }
    }

    /// An L3 whose upload fails while the GitHub note carries the note
    /// document naming the new pack: phones that read the note move to
    /// the new address, so the rotation is not undone. The new address
    /// is kept, the old one goes after the commit as on any L3, and the
    /// shortfall is a warning. With no GitHub key (the note surely not
    /// written) the shortfall is still an error and the new address is
    /// given back, as before.
    #[test]
    fn an_l3_whose_note_went_out_is_not_undone_when_the_upload_falls_short() {
        for with_key in [true, false] {
            let (ctx, _dir, mock) = l3_ctx();
            *mock.bind_writes_pack.lock().unwrap() = true;
            let seen = sign_freshness_helper(&mock);
            let id = make_provisioned_op(&ctx);
            put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
            stage_two_freshness_mirrors(&ctx, id);
            note_switch_on(&ctx, id);
            if with_key {
                custody_put(&ctx, crate::addon_notes::GITHUB_ACCOUNT_ALIAS, b"github_pat_test_only").unwrap();
            }
            *mock.publish_freshness_error.lock().unwrap() =
                Some((1, "publish-freshness: r2: dead token; ghpages: dead token".into()));

            let mut on_prog = |_: ProgressEvent| {};
            let out = rotate_execute(
                &ctx,
                id,
                RotateExecuteInput {
                    level: "L3".into(),
                    reason: "ip burned".into(),
                    new_floating_ip_id: Some("fip-new".into()),
                    ..Default::default()
                },
                &mut on_prog,
            );
            let notes: Vec<Vec<String>> = seen
                .lock()
                .unwrap()
                .iter()
                .filter(|a| a[0] == "note-gittag")
                .cloned()
                .collect();
            let released = mock.release_fip_calls.lock().unwrap().clone();
            if with_key {
                let out = out.expect("a note that went out must not be undone");
                assert_eq!(notes.len(), 1);
                assert_eq!(notes[0].last().map(String::as_str), Some("container"));
                assert!(
                    released.iter().all(|r| !r.starts_with("fip-new ")),
                    "the new address was given back after the note sent phones to it: {released:?}"
                );
                // Review GB-2: the note names the R2 and Pages addresses,
                // which phones then ask first: the old address is kept.
                assert!(released.is_empty(), "{released:?}");
                assert_eq!(kept_of(&ctx, id), kept("not_told"));
                assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
                assert!(
                    out.warnings.iter().any(|w| w.contains("reached only 0 of 2")),
                    "{:?}",
                    out.warnings
                );
            } else {
                let err = out.expect_err("nothing left the device: the shortfall stays an error");
                assert!(err.to_string().contains("reached only 0 of 2"), "{err}");
                assert!(notes.is_empty(), "no key: the helper was never asked");
                assert_eq!(released.len(), 1, "{released:?}");
                assert!(released[0].starts_with("fip-new "), "{released:?}");
                assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
            }
        }
    }

    /// A relay with no mirror whose note cannot be signed still rotates,
    /// as it did before notes-only documents: the history row is written
    /// and the reason is a warning, not a failed rotation that leaves the
    /// old address attached.
    #[test]
    fn a_note_only_relay_rotates_when_the_note_cannot_be_signed() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let _seen = sign_freshness_helper_with(&mock, Some("pack_too_big"));
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        note_switch_on(&ctx, id);
        let mut steps: Vec<(String, String)> = Vec::new();
        let mut on_prog = |e: ProgressEvent| steps.push((e.step, e.message));
        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect("a note that cannot be signed must not fail the rotation");
        assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
        // Lane 2G (D4): nobody was told, so the old address is KEPT, not
        // given back (it was given back before this wave).
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(out.prior_address_kept.as_deref(), Some("203.0.113.5"));
        assert_eq!(out.prior_address_kept_why, "note_not_signed");
        assert!(
            out.warnings.iter().any(|w| w.contains("(pack_too_big)")),
            "{:?}",
            out.warnings
        );
        assert!(
            steps
                .iter()
                .any(|(s, m)| s == "publish_freshness_note_failed" && m == "pack_too_big"),
            "{steps:?}"
        );
    }

    fn l3(ctx: &WizardCtx, fip: &str) -> Result<RotateExecuteOutput> {
        rotate_execute(
            ctx,
            1,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some(fip.into()),
                ..Default::default()
            },
            &mut |_| {},
        )
    }

    fn gh_key(ctx: &WizardCtx) {
        custody_put(ctx, crate::addon_notes::GITHUB_ACCOUNT_ALIAS, b"github_pat_test_only").unwrap();
    }

    fn codes(out: &RotateExecuteOutput) -> Vec<(String, String)> {
        assert_eq!(out.warning_codes.len(), out.warnings.len());
        assert_eq!(out.warning_reasons.len(), out.warnings.len());
        out.warning_codes
            .iter()
            .cloned()
            .zip(out.warning_reasons.iter().cloned())
            .collect()
    }

    /// A relay signed once as `rp-first`, on floating IP fip-old, with a
    /// GitHub note switch; the next signing answers `rp-rotated`.
    fn signed_note_relay(ctx: &WizardCtx, mock: &MockRunner) -> i64 {
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(ctx);
        assert_eq!(id, 1);
        put_on_floating_ip(ctx, id, "fip-old", "203.0.113.5");
        note_switch_on(ctx, id);
        let base = mock.bind_result.lock().unwrap().clone().unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-first".into(),
            ..base.clone()
        });
        sign_relaypack(ctx, id, crate::phase::RELAYPACK_PHASE, &ctx.staging_dir, "", &mut |_| {}).unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-rotated".into(),
            ..base
        });
        id
    }

    fn sign_ids(seen: &Arc<std::sync::Mutex<Vec<Vec<String>>>>) -> Vec<String> {
        seen.lock()
            .unwrap()
            .iter()
            .filter(|a| a[0] == "sign-freshness")
            .map(|a| {
                let i = a.iter().position(|x| x == "--relay-pack-id").unwrap();
                a[i + 1].clone()
            })
            .collect()
    }

    /// Review R-ROT-1 / W1B-CUST-1. An L3 that is undone (the mirrors
    /// took nothing and no note went out; or the 15 second budget) puts
    /// the signed pack back with the record: the row, the pack file and
    /// the note document name the pack of the address the relay keeps.
    /// The next app-open pass then signs and writes a note for THAT pack,
    /// never for the pack of the address just given back.
    #[test]
    fn an_undone_l3_puts_the_signed_pack_back_and_the_next_pass_signs_for_it() {
        for over_budget in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let seen = sign_freshness_helper(&mock);
            let id = signed_note_relay(&ctx, &mock);
            let first = ctx.db.get(id).unwrap();
            if over_budget {
                gh_key(&ctx);
                TEST_L3_OVER_BUDGET.with(|c| c.set(true));
            } else {
                stage_two_freshness_mirrors(&ctx, id);
                *mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: dead tokens".into()));
            }
            let err = l3(&ctx, "fip-new").expect_err("nothing left the device: undone");
            TEST_L3_OVER_BUDGET.with(|c| c.set(false));
            // Review REV2-6: the undone move says it under its own code,
            // with the cause's code and reason word first.
            let want = if over_budget { "over_budget - -" } else { "mirrors_short - -" };
            assert!(
                err.to_string()
                    .starts_with(&format!("E_ADDRESS_MOVE_UNDONE: {want}: The address was not changed. ")),
                "{err}"
            );
            let released = mock.release_fip_calls.lock().unwrap().clone();
            assert!(released.iter().any(|r| r.starts_with("fip-new ")), "{err} {released:?}");

            let row = ctx.db.get(id).unwrap();
            assert_eq!(row.signed_sbp_relay_pack_id.as_deref(), Some("rp-first"), "{err}");
            assert_eq!(row.signed_sbp_sha256, first.signed_sbp_sha256);
            assert_eq!(row.freshness_mirrors_in_pack, first.freshness_mirrors_in_pack);
            assert!(
                !crate::freshness::note_document_path(&ctx, id).exists(),
                "the note document of the undone pack is still on disk"
            );

            // The key is (still) there and the app opens 11 minutes later.
            gh_key(&ctx);
            *mock.publish_freshness_error.lock().unwrap() = None;
            let later = WizardCtx {
                clock: Arc::new(|| 1_700_000_660),
                ..ctx.clone()
            };
            let before = sign_ids(&seen).len();
            crate::addon_notes::tick(&later).unwrap();
            let after: Vec<String> = sign_ids(&seen)[before..].to_vec();
            assert_eq!(after, vec!["rp-first".to_string()], "over_budget={over_budget}");
            let uploads: Vec<String> = mock
                .publish_freshness_calls
                .lock()
                .unwrap()
                .iter()
                .map(|c| c.relay_pack_id.clone())
                .collect();
            assert!(
                uploads.iter().skip(if over_budget { 0 } else { 1 }).all(|p| p != "rp-rotated"),
                "{uploads:?}"
            );
            let last_note = seen
                .lock()
                .unwrap()
                .iter()
                .filter(|a| a[0] == "note-gittag")
                .last()
                .cloned()
                .unwrap();
            assert_eq!(last_note.last().map(String::as_str), Some("container"));
        }
    }

    /// Review R-ROT-3, R-ROT-4, S-4. Whether a failed GitHub write keeps
    /// an L3 is decided from facts of the write. A refusal GitHub gave
    /// (rate_limited, tag_taken, invalid_token) proves the tag was not
    /// written: with two dead mirrors the move is undone. A lost answer
    /// (network) may have written it: the move is kept, with a warning.
    /// With no mirror the move always completes, and the result says the
    /// note was not written (or may not have been), never nothing.
    #[test]
    fn a_failed_note_write_keeps_the_move_only_when_it_may_have_gone_out() {
        for with_mirrors in [false, true] {
            for (rc, word) in [(1, "network"), (5, "rate_limited"), (1, "tag_taken"), (3, "invalid_token"), (2, "")] {
                let (ctx, _dir, mock) = l3_ctx();
                let seen = note_helper(&mock, None, Some((rc, word)));
                let id = signed_note_relay(&ctx, &mock);
                gh_key(&ctx);
                if with_mirrors {
                    stage_two_freshness_mirrors(&ctx, id);
                    *mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: dead tokens".into()));
                }
                let out = l3(&ctx, "fip-new");
                let released = mock.release_fip_calls.lock().unwrap().clone();
                let notes = seen.lock().unwrap().iter().filter(|a| a[0] == "note-gittag").count();
                assert_eq!(notes, 1, "{word}");
                let unclear = word == "network";
                let shown = if word.is_empty() { "exit_2" } else { word };
                if with_mirrors && !unclear {
                    let err = out.expect_err(word);
                    assert!(err.to_string().contains("reached only 0 of 2"), "{err}");
                    assert!(released[0].starts_with("fip-new "), "{word} {released:?}");
                    continue;
                }
                let out = out.unwrap_or_else(|e| panic!("{word}: {e}"));
                // Lane 2G (D4): the note is not confirmed out and nothing
                // else told people, so the old address is kept, never
                // given back.
                assert!(released.is_empty(), "{word} {released:?}");
                assert_eq!(out.prior_address_kept.as_deref(), Some("203.0.113.5"), "{word}");
                let c = codes(&out);
                if unclear {
                    assert_eq!(out.note_outcome, "unconfirmed");
                    assert!(c.contains(&("note_write_unconfirmed".into(), "network".into())), "{c:?}");
                } else {
                    assert_eq!(out.note_outcome, "not_written", "{word}");
                    assert_eq!(out.note_reason, shown);
                    assert!(c.contains(&("note_not_written".into(), shown.into())), "{c:?}");
                }
                if with_mirrors {
                    assert!(c.iter().any(|(k, _)| k == "mirrors_short"), "{c:?}");
                }
            }
        }
    }

    /// Review S-1 / R-ROT-5. A pack that names refresh addresses but has
    /// no download address: the upload cannot run. With no GitHub key
    /// nothing went out, and the L3 is undone as before wave 1. With a key
    /// the note carries the new pack, so the move is kept, with a warning
    /// that the refresh addresses got nothing.
    #[test]
    fn a_pack_with_mirrors_and_no_download_address_is_a_shortfall() {
        for with_key in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = sign_freshness_helper(&mock);
            *mock.bind_writes_pack.lock().unwrap() = true;
            let id = make_provisioned_op(&ctx);
            put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
            stage_two_freshness_mirrors(&ctx, id);
            ctx.db.set_freshness_pack_url(id, "").unwrap();
            note_switch_on(&ctx, id);
            if with_key {
                gh_key(&ctx);
            }
            let out = l3(&ctx, "fip-new");
            let released = mock.release_fip_calls.lock().unwrap().clone();
            assert!(mock.publish_freshness_calls.lock().unwrap().is_empty());
            if !with_key {
                let err = out.expect_err("nothing went out: undone");
                assert!(err.to_string().contains("no_pack_url"), "{err}");
                assert!(released[0].starts_with("fip-new "), "{released:?}");
            } else {
                let out = out.unwrap();
                assert_eq!(out.note_outcome, "written");
                assert_eq!(codes(&out), vec![("mirrors_skipped".to_string(), "no_pack_url".to_string())]);
                // Review GB-2: the note's document names the R2 and Pages
                // addresses, phones that read it ask them first, and they
                // hold only pointers. The old address is kept, and only
                // new files make it safe.
                assert!(released.is_empty(), "{released:?}");
                assert_eq!(kept_of(&ctx, id), kept("not_told"));
                assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "none");
            }
        }
    }

    /// Review R-ROT-2, the rotation half (the runner half is in
    /// cli_bridge): one of two mirrors took the document, no note switch.
    /// The move is kept with a warning, the new address is not given
    /// back, and the mirror that took it is recorded as ok. Since D-B
    /// (2026-12-09) the old address is kept too: R2 holds only a pointer
    /// to a file Daal cannot see.
    #[test]
    fn an_l3_one_mirror_took_is_kept_with_a_warning() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        stage_two_freshness_mirrors(&ctx, id);
        // Signed once, so the files people hold name both (review G-3).
        sign_first(&ctx, &mock, id);
        mock.publish_freshness_fail.lock().unwrap().push("ghpages".into());
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "");
        assert_eq!(codes(&out), vec![("mirrors_short".to_string(), String::new())]);
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        let rows = ctx.db.list_freshness_endpoints(id).unwrap();
        let ok: Vec<(String, bool)> = rows.iter().map(|r| (r.kind.clone(), r.last_publish_ok)).collect();
        assert!(ok.contains(&("r2".to_string(), true)), "{ok:?}");
        assert!(ok.contains(&("ghpages".to_string(), false)), "{ok:?}");
    }

    /// A relay signed once as `rp-first` with two refresh addresses, on
    /// floating IP fip-old; then one address is removed, so the next
    /// signing (`rp-rotated`) names none.
    fn relay_that_lost_a_mirror(ctx: &WizardCtx, mock: &MockRunner) -> (i64, String) {
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-old", "203.0.113.5");
        stage_two_freshness_mirrors(ctx, id);
        let base = mock.bind_result.lock().unwrap().clone().unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-first".into(),
            ..base.clone()
        });
        sign_relaypack(ctx, id, crate::phase::RELAYPACK_PHASE, &ctx.staging_dir, "", &mut |_| {}).unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-rotated".into(),
            ..base
        });
        let in_pack = ctx.db.get(id).unwrap().freshness_mirrors_in_pack;
        assert_eq!(crate::freshness::parse_mirrors_json(&in_pack).len(), 2);
        let ep = ctx.db.list_freshness_endpoints(id).unwrap()[0].id;
        crate::freshness::delete_endpoint(ctx, ep).unwrap();
        (id, in_pack)
    }

    /// Review REV2-1. The files people hold name two refresh addresses;
    /// one was removed since, so the new pack names none. With no note
    /// switch nothing can tell those people about the new address: the
    /// L3 is undone and the error says so. With a note that went out the
    /// move is kept, and a warning says the refresh addresses got
    /// nothing. Before the fix both ran the silent skip: no warning, the
    /// old address released. Since D-A (2026-12-09) the old address is
    /// kept too: the files that reach only those addresses were not told.
    #[test]
    fn an_l3_whose_new_pack_drops_the_refresh_addresses_is_not_silent() {
        for with_note in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = sign_freshness_helper(&mock);
            let (id, in_pack) = relay_that_lost_a_mirror(&ctx, &mock);
            if with_note {
                note_switch_on(&ctx, id);
                gh_key(&ctx);
            }
            let out = l3(&ctx, "fip-new");
            let released = mock.release_fip_calls.lock().unwrap().clone();
            if !with_note {
                let err = out.expect_err("nothing can reach the people whose file names the refresh addresses");
                let s = err.to_string();
                assert!(s.starts_with("E_ADDRESS_MOVE_UNDONE: mirrors_skipped too_few_providers -: The address was not changed."), "{s}");
                assert_eq!(released.len(), 1, "{released:?}");
                assert!(released[0].starts_with("fip-new "), "{released:?}");
                let row = ctx.db.get(id).unwrap();
                assert_eq!(row.signed_sbp_relay_pack_id.as_deref(), Some("rp-first"));
                assert_eq!(row.freshness_mirrors_in_pack, in_pack);
                assert!(row.operator_record_json.contains("fip-old"));
                assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
            } else {
                let out = out.unwrap();
                assert_eq!(out.note_outcome, "written");
                assert_eq!(
                    codes(&out),
                    vec![("mirrors_skipped".to_string(), "too_few_providers".to_string())]
                );
                assert!(released.is_empty(), "{released:?}");
                assert_eq!(kept_of(&ctx, id), kept("not_told"));
                assert_eq!(out.prior_address_kept_why, "mirrors_unconfirmed");
            }
        }
    }

    /// Review LOCK-REV5-2. A move that waited for a delete must not run
    /// on the row the delete kept as decommissioned. A rebuild would
    /// rent a new server for a relay the person deleted.
    #[test]
    fn a_move_on_a_deleted_relay_is_refused_before_it_costs_anything() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        ctx.db
            .mark_decommissioned_with_unreleased(id, L3_NOW, &["203.0.113.9".to_string()])
            .unwrap();
        let before = ctx.db.get(id).unwrap().operator_record_json;
        let err = l4(&ctx, id).expect_err("a move on a deleted relay");
        assert!(
            matches!(&err, WizardError::Validation(m) if m.contains("deleted")),
            "{err:?}"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0, "no new server");
        assert!(mock.decommission_calls.lock().unwrap().is_empty());
        let row = ctx.db.get(id).unwrap();
        assert_eq!(row.status, "decommissioned");
        assert_eq!(row.operator_record_json, before);
    }

    fn l4(ctx: &WizardCtx, id: i64) -> Result<RotateExecuteOutput> {
        rotate_execute(
            ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "prefix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_region: Some("hel1".into()),
                ..Default::default()
            },
            &mut |_| {},
        )
    }

    /// Review REV2-3 and REV2-1 on a rebuild rung. The old server is
    /// deleted and a new one built before the publish step, so nothing
    /// can be undone: a shortfall is a coded warning, the record names
    /// the new server, and the history row is written. Before the fix
    /// the error put the record back to the deleted server and wrote no
    /// history row.
    #[test]
    fn a_rebuild_whose_update_falls_short_keeps_the_new_server() {
        for case in ["mirrors_fail", "no_pack_url", "mirror_dropped"] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = if case == "mirror_dropped" {
                relay_that_lost_a_mirror(&ctx, &mock).0
            } else {
                let id = make_provisioned_op(&ctx);
                stage_two_freshness_mirrors(&ctx, id);
                id
            };
            match case {
                "mirrors_fail" => {
                    *mock.publish_freshness_error.lock().unwrap() = Some((1, "publish-freshness: dead tokens".into()));
                }
                "no_pack_url" => ctx.db.set_freshness_pack_url(id, "").unwrap(),
                _ => {}
            }
            let before = ctx.db.get(id).unwrap().operator_record_json;
            let out = l4(&ctx, id).unwrap_or_else(|e| panic!("{case}: {e}"));
            assert_eq!(*mock.provision_calls.lock().unwrap(), 1, "{case}");
            let after = ctx.db.get(id).unwrap();
            assert_ne!(after.operator_record_json, before, "{case}: the record names the deleted server");
            assert_eq!(after.signed_sbp_relay_pack_id.as_deref(), Some(out.bind_result.relay_pack_id.as_str()));
            assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1, "{case}");
            let want = match case {
                "mirrors_fail" => ("mirrors_short", ""),
                // No note switch: the publish is blocked before the
                // upload, the same word on the other code.
                "no_pack_url" => ("mirrors_blocked", "no_pack_url"),
                _ => ("mirrors_skipped", "too_few_providers"),
            };
            assert!(
                codes(&out).contains(&(want.0.to_string(), want.1.to_string())),
                "{case}: {:?}",
                out.warnings
            );
        }
    }

    /// Review REV2-4. An error after the publish step on a rebuild rung
    /// says no address moved; on an L3 it names the previous floating IP
    /// that stays attached and billing. Both carry their own code.
    #[test]
    fn an_error_after_the_publish_says_what_stands_per_rung() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(&ctx);
        stage_two_freshness_mirrors(&ctx, id);
        // Signed once, so the files people hold name both (review RR-6).
        sign_first(&ctx, &mock, id);
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = l4(&ctx, id).expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        // R2 and Pages took it, and they hold only a pointer: the shared
        // rule does not confirm it, so the word is not `mirrors_ok`
        // (D-C2). The sentence does not say it was published (K-7).
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L4 - - - mirrors_unconfirmed: "), "{s}");
        assert!(!s.contains("address move"), "{s}");
        assert!(!s.contains("published"), "{s}");
    }

    /// Review R-ROT-6 / W1B-ROT-1. Once the publish step returned, a
    /// failed history insert does not undo the move: the new address is
    /// not given back, and the error says the move stands.
    #[test]
    fn an_error_after_the_publish_does_not_undo_the_move() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = l3(&ctx, "fip-new").expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 written -: "), "{s}");
        assert!(s.contains("The address move stands"), "{s}");
        assert!(s.contains("The update that names the new address went out."), "{s}");
        assert!(s.contains("floating IP fip-old, 203.0.113.5"), "{s}");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        // Lane 2G (A6): the previous address is listed on the card.
        let kept = ctx.db.kept_addresses(id).unwrap();
        assert_eq!(kept.len(), 1, "{kept:?}");
        assert_eq!((kept[0].kept.as_str(), kept[0].ip.as_str(), kept[0].fip_id.as_str()), ("not_recorded", "203.0.113.5", "fip-old"));
        let row = ctx.db.get(id).unwrap();
        assert_eq!(row.signed_sbp_relay_pack_id.as_deref(), Some("rp-rotated"));
        assert!(row.operator_record_json.contains("fip-new"));
    }

    /// Review R-ROT-10. A no-mirror relay whose note document could not
    /// be signed for a reason of the app's own: the rotation completes
    /// with a warning, and the row's sign code says the note does not
    /// carry the current pack (so the next pass signs again).
    #[test]
    fn a_note_that_could_not_be_signed_marks_the_row() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        // The event's secret folder cannot be made.
        std::fs::write(ctx.staging_dir.join(format!("freshness.{id}")), b"x").unwrap();
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!((out.note_outcome.as_str(), out.note_reason.as_str()), ("not_signed", "sign_failed"));
        assert_eq!(codes(&out), vec![("note_not_signed".to_string(), "sign_failed".to_string())]);
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        assert_eq!(crate::addon_notes::sign_code_of(&row), "sign_failed");
    }

    /// Review W1B-CUST-2. A list of earlier packs that does not read stops
    /// the signing before any helper runs, and stops an event before its
    /// sequence is spent: a document that left an id out would be refused
    /// by the phones holding it.
    #[test]
    fn an_unreadable_list_of_earlier_packs_stops_signing() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        custody_put(&ctx, &crate::freshness::pack_ids_before_alias(id), b"not json").unwrap();
        let binds = mock.bind_calls.lock().unwrap().len();
        let e = sign_relaypack(&ctx, id, crate::phase::RELAYPACK_PHASE, &ctx.staging_dir, "", &mut |_| {})
            .unwrap_err();
        assert!(e.to_string().starts_with(E_CUSTODY_BACKEND), "{e}");
        assert_eq!(mock.bind_calls.lock().unwrap().len(), binds, "the helper ran");
        let seq = ctx.db.get(id).unwrap().freshness_last_sequence;
        let e = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap_err();
        assert!(e.to_string().starts_with(E_CUSTODY_BACKEND), "{e}");
        assert_eq!(ctx.db.get(id).unwrap().freshness_last_sequence, seq);
    }

    /// Review W1B-CUST-3. A revert keeps the id it leaves on the list of
    /// earlier packs: made by a re-sign, it is in no history row.
    #[test]
    fn a_revert_keeps_the_id_it_leaves() {
        let (ctx, _dir, _mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        ctx.db
            .record_rotated_sbp(id, 1_699_000_000, "/tmp/a.sbp", &"a".repeat(64), "rp-a", 1, "seed", &PriorPackFate::StillServes)
            .unwrap();
        ctx.db
            .record_rotated_sbp(id, 1_699_100_000, "/tmp/b.sbp", &"b".repeat(64), "rp-b", 1, "L3 | x", &PriorPackFate::StillServes)
            .unwrap();
        ctx.db.record_signed_sbp(id, &"c".repeat(64), "rp-resigned", 1_699_200_000).unwrap();
        let _ = rotate_revert(&ctx, id);
        let ids = crate::freshness::superseded_ids(&ctx, id, "rp-other").unwrap();
        assert_eq!(ids.first().map(String::as_str), Some("rp-resigned"), "{ids:?}");
    }

    /// Review S-14. Saving a download address clears a note's
    /// `pack_too_big`, so the next pass signs a document that names it.
    #[test]
    fn a_download_address_clears_pack_too_big() {
        let (ctx, _dir, _mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        note_switch_on(&ctx, id);
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        crate::addon_notes::set_sign_code(&ctx, row.id, "pack_too_big");
        crate::freshness::set_pack_url(&ctx, id, "").unwrap();
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        assert_eq!(crate::addon_notes::sign_code_of(&row), "pack_too_big");
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/x.sbp").unwrap();
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        assert_eq!(crate::addon_notes::sign_code_of(&row), "");
    }

    /// Review R-ROT-8. A mirror key gone from custody leaves its code on
    /// the mirror rows, not "[redacted]", and the rotation's warning names
    /// it. The redaction cuts on a character boundary.
    #[test]
    fn a_mirror_key_gone_leaves_its_code() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        stage_two_freshness_mirrors(&ctx, id);
        // The note goes out, so the shortfall is a warning.
        let _seen = sign_freshness_helper(&mock);
        note_switch_on(&ctx, id);
        gh_key(&ctx);
        for r in ctx.db.list_freshness_endpoints(id).unwrap() {
            ctx.custody.forget(&r.secret_alias).unwrap();
        }
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(
            codes(&out).contains(&("mirrors_short".to_string(), "e_secret_missing".to_string())),
            "{:?}",
            out.warnings
        );
        for r in ctx.db.list_freshness_endpoints(id).unwrap() {
            assert_eq!(r.last_publish_detail, "E_SECRET_MISSING");
        }
        let long = "é".repeat(300);
        assert!(crate::freshness::redact_detail(&long).len() <= 400);
    }

    /// --supersedes with no seeding: the first signing, then two address
    /// moves and a re-sign (as a switch to the standby does). Each
    /// document names every pack before it, the original one first of
    /// all, because the pack id hashes the address and phones holding
    /// the original file refuse a document that does not supersede it.
    #[test]
    fn supersedes_names_the_original_pack_from_the_first_move_on() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let seen = sign_freshness_helper(&mock);
        let id = make_provisioned_op(&ctx);
        note_switch_on(&ctx, id);
        let base = mock.bind_result.lock().unwrap().clone().unwrap();
        let set_id = |v: &str| {
            *mock.bind_result.lock().unwrap() = Some(BindResult {
                relay_pack_id: v.into(),
                ..base.clone()
            });
        };
        let last_supersedes = || -> Vec<String> {
            let s = seen.lock().unwrap();
            let a = s.iter().filter(|a| a[0] == "sign-freshness").last().unwrap().clone();
            a.windows(2)
                .filter(|w| w[0] == "--supersedes")
                .map(|w| w[1].clone())
                .collect()
        };

        set_id("rp-first");
        sign_relaypack(&ctx, id, crate::phase::RELAYPACK_PHASE, &ctx.staging_dir, "", &mut |_| {}).unwrap();
        assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty(), "no seeding");

        let l3 = |fip: &str| {
            rotate_execute(
                &ctx,
                id,
                RotateExecuteInput {
                    level: "L3".into(),
                    reason: "ip burned".into(),
                    new_floating_ip_id: Some(fip.into()),
                    ..Default::default()
                },
                &mut |_| {},
            )
            .unwrap();
        };
        set_id("rp-second");
        l3("fip-second");
        assert_eq!(last_supersedes(), vec!["rp-first".to_string()]);

        set_id("rp-third");
        l3("fip-third");
        assert_eq!(last_supersedes(), vec!["rp-second".to_string(), "rp-first".to_string()]);

        set_id("rp-fourth");
        crate::relay_identity::resign_and_republish(
            &ctx,
            id,
            crate::relay_identity::Freshness::AllowCached,
            &mut |_| {},
        )
        .unwrap();
        assert_eq!(
            last_supersedes(),
            vec!["rp-third".to_string(), "rp-second".to_string(), "rp-first".to_string()]
        );

        // An id used again by another relay must not inherit the list.
        cancel_and_cleanup(&ctx, id).unwrap();
        assert!(!custody_has(&ctx, &crate::freshness::pack_ids_before_alias(id)));
    }

    /// Shared setup for the L3/L6 rotation tests above.
    fn l3_ctx() -> (WizardCtx, tempfile::TempDir, Arc<MockRunner>) {
        let bind = BindResult {
            sbp_path: "/tmp/rotated.sbp".into(),
            sbp_sha256: "b".repeat(64),
            relay_pack_id: "rp-rotated".into(),
            fingerprint_hex: "e".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 2,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                // The L4/L5 preflight asks the TARGET account what it
                // sells before either destroying leg runs. The tests
                // built on this ctx drive rebuilds with a superset
                // input covering both providers' vocabularies, so the
                // catalogue carries both plan ids. A test that wants
                // the REFUSAL builds its own narrower catalogue.
                .with_server_types(&["cx22", "cax11", "vc2-1c-1gb"])
                .with_bind_result(bind),
        );
        // After the times the card tests write as upload times
        // (1_700_000_100 to 1_700_000_300): on the card an upload took the
        // update only when it is in the past and under 72 hours old (S-1).
        ctx_with_mock(L3_NOW, mock)
    }

    /// The clock of [`l3_ctx`].
    const L3_NOW: i64 = 1_700_000_400;

    /// THE ANSWER EVERY RELAY IN THE FIELD GIVES, until the human
    /// re-releases the box artifact and reprovisions.
    ///
    /// `assign-fip` refuses a relay whose mgmt binary cannot bind an
    /// address, with the rotation verbs' reserved exit 3. That has to
    /// arrive as E_RELAY_TOO_OLD: it is the code the UI turns into
    /// `pub.rotate.too_old` in the operator's own language, and the one
    /// that tells it NOT to offer a retry — the relay's management
    /// service is pinned at build time and no amount of retrying moves
    /// it. Mapped through a bare string (which is what it used to be),
    /// a Farsi UI showed an English developer sentence about hash pins
    /// and offered nothing to do about it.
    #[test]
    fn rotate_execute_l3_maps_an_old_relay_to_the_capability_code() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated.sbp".into(),
            sbp_sha256: "b".repeat(64),
            relay_pack_id: "rp-rotated".into(),
            fingerprint_hex: "e".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 2,
            ..Default::default()
        };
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
            .with_provision_record(full_record_json())
            .with_bind_result(bind)
            .with_assign_fip_error(
                3,
                "assign-fip: mgmt: capability unsupported: this relay does not advertise bind-address",
            ),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err:?}").contains(E_RELAY_TOO_OLD),
            "an old relay must carry the capability code the UI can translate and must not offer a retry: {err:?}"
        );
        // And nothing was committed on the way out.
        assert!(ctx.db.list_signed_sbps_history(id).unwrap().is_empty());
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
    }

    /// The success sheet used to promise, unconditionally, that "the
    /// old one no longer serves". On a relay's FIRST L3 that is a lie:
    /// there is no prior floating IP, so the release leg never runs, and
    /// the address being vacated is the server's own primary — which no
    /// provider will release to anyone. Measured on hardware
    /// 2026-08-18: after the swap, the primary AND the new floating IP
    /// both answered TLS on 443.
    ///
    /// It is the dangerous direction to be wrong in. Operators reach for
    /// L3 precisely because an address got blocked; telling them the
    /// burned address is dead, when a censor probing it still gets an
    /// answer, is worse than saying nothing.
    #[test]
    fn rotate_execute_l3_off_the_primary_admits_the_old_address_still_serves() {
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json())
                .with_bind_result(BindResult {
                    sbp_path: "/tmp/rotated-l3-primary.sbp".into(),
                    sbp_sha256: "a".repeat(64),
                    relay_pack_id: "rp-rotated-l3-primary".into(),
                    fingerprint_hex: "b".repeat(64),
                    fingerprint_en: "alpha bravo charlie delta".into(),
                    fingerprint_fa: "یک دو سه چهار".into(),
                    lint_warnings: vec![],
                    shared_risk_edges: 2,
                    ..Default::default()
                }),
            ),
        );
        // make_provisioned_op has no floating IP, which IS the first-L3
        // shape: the relay is still on the address it was born with.
        let id = make_provisioned_op(&ctx);
        // A provisioned relay always knows its own address — that is
        // what recipients dial. The bare fixture omits it, so set it
        // here rather than weaken the production condition to match a
        // state the app cannot actually be in.
        {
            let cur = ctx.db.get(id).unwrap().operator_record_json;
            let mut v: serde_json::Value = serde_json::from_str(&cur).unwrap();
            v["public_ip"] = serde_json::Value::String("91.98.92.73".into());
            ctx.db
                .update_record_json(id, &serde_json::to_string(&v).unwrap())
                .unwrap();
        }
        let mut on_prog = |_e: ProgressEvent| {};

        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect("a first L3 must succeed");

        let still = out.prior_address_still_serves.expect(
            "moving off the server's own address must report that the old address keeps serving",
        );
        assert_eq!(
            still, "91.98.92.73",
            "the surviving address has to be NAMED — an operator cannot act on \"some old address\""
        );
    }

    // An L3 with no floating-IP id used to be rejected outright
    // ("rotation requires floating IP id"), which meant the rung was
    // reachable only by an operator who had reserved an address by hand
    // in their provider console and knew its numeric id — and the
    // wizard has no field to type one into. The empty id now reaches
    // `daal-deploy assign-fip`, which reserves one.
    #[test]
    fn rotate_execute_l3_without_an_id_reserves_an_address() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json())
                .with_bind_result(BindResult {
                    sbp_path: "/tmp/rotated-l3b.sbp".into(),
                    sbp_sha256: "a".repeat(64),
                    relay_pack_id: "rp-rotated-l3b".into(),
                    fingerprint_hex: "b".repeat(64),
                    fingerprint_en: "alpha bravo charlie delta".into(),
                    fingerprint_fa: "یک دو سه چهار".into(),
                    lint_warnings: vec![],
                    shared_risk_edges: 2,
                    ..Default::default()
                }),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                // no new_floating_ip_id
                ..Default::default()
            },
            &mut on_prog,
        )
        .expect("an L3 with no id must reserve an address, not refuse");

        let calls = mock.assign_fip_calls.lock().unwrap();
        assert_eq!(calls.len(), 1);
        assert_eq!(
            calls[0].fip_id, "",
            "the empty id must reach the CLI, which is what triggers the reservation"
        );
    }

    /// The gate this whole step exists to close, on the Rust side.
    ///
    /// `sign_relaypack` is called from two places: the wizard's build
    /// flow (initial sign) and `rotate_execute` (re-sign). They used
    /// to pass different literals — "V1.6" from the TS wizard, "V1.5"
    /// hard-coded here — so rotating a relay silently downgraded the
    /// pack's phase and re-shut RP004 / RP021 on every recipient. Both
    /// calls succeed either way, so only the recorded `--phase`
    /// transcript can catch it.
    #[test]
    fn rotate_resign_uses_the_same_phase_as_the_initial_sign() {
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(MockRunner::new(pricing).with_provision_record(full_record_json()));
        let (ctx, dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        // 1. Initial sign, exactly as the wizard's build flow does it.
        let out_dir = dir.path().join("out");
        sign_relaypack(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            &out_dir,
            "Family Relay Publisher",
            &mut on_prog,
        )
        .unwrap();

        // 2. Rotate, which re-signs through its own call site.
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let phases = mock.bind_phases.lock().unwrap().clone();
        assert_eq!(phases.len(), 2, "expected an initial sign and a re-sign");
        assert_eq!(
            phases[0], phases[1],
            "rotation re-signed at a different phase than the initial sign"
        );
        // And both are the one canonical value, not merely equal to
        // each other at some third phase.
        assert_eq!(phases[1], crate::phase::RELAYPACK_PHASE);
    }

    #[test]
    fn rotate_execute_l4_reprovisions_then_provisions_replacement() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l4.sbp".into(),
            sbp_sha256: "c".repeat(64),
            relay_pack_id: "rp-rotated-l4".into(),
            fingerprint_hex: "d".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 3,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        // The box being replaced has its own management key.
        ctx.db
            .record_mgmt_plane(id, 42424, &"a".repeat(64))
            .unwrap();
        let mut on_prog = |_e: ProgressEvent| {};

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "datacenter prefix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_toolbox_profile: Some("tcp-only-vps-native".into()),
                // THE RUNG'S ENTIRE PAYLOAD. Without it the rebuild
                // passed `region: &rec.region` and L4 was an expensive
                // L1: the box destroyed, every pack invalidated, and
                // the new server one address along in the same
                // datacenter and the same AS.
                new_region: Some("hel1".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let reprovision_calls = mock.reprovision_calls.lock().unwrap();
        assert_eq!(reprovision_calls.len(), 1);
        assert_eq!(
            reprovision_calls[0].new_toolbox_profile.as_deref(),
            Some("tcp-only-vps-native")
        );
        drop(reprovision_calls);
        assert_eq!(*mock.provision_calls.lock().unwrap(), 1);
        let targets = mock.provision_targets.lock().unwrap();
        assert_eq!(
            targets[0],
            ("hetzner".to_string(), "hel1".to_string()),
            "L4 rebuilt in the record's existing region — the rung moved nothing"
        );
        drop(targets);
        // The cover host was picked for the OLD region's peering
        // neighbourhood, so it must NOT be carried across: an empty
        // --cover-sni tells provision to pick for where the box
        // actually is.
        assert_eq!(
            mock.provision_cover_snis.lock().unwrap()[0],
            "",
            "L4 carried the old region's cover host into the new neighbourhood"
        );
        assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
        // The new box's management key is recorded: it is what tells
        // the people whose credentials were minted on the old box from
        // the rest (V016), so "Renew everyone's files" is offered.
        assert_eq!(
            ctx.db.get(id).unwrap().mgmt_tls_fingerprint,
            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
        );
        // And the rebuild was journalled like a first setup.
        assert_eq!(
            mock.provision_journal_paths.lock().unwrap().clone(),
            vec![Some(crate::provision_journal::journal_path(&ctx.journal_dir, id))]
        );
        assert!(!crate::provision_journal::journal_path(&ctx.journal_dir, id).exists());
    }

    /// PRESENCE IS NOT VIABILITY — the guard the destroying rungs
    /// were missing.
    ///
    /// Every pre-provider guard before Wave 6's repair asked whether a
    /// field was FILLED IN and whether it DIFFERED from today's value.
    /// None asked whether the value works. The three ways it can fail —
    /// a credential that does not authenticate on the new account, a
    /// region code from the wrong provider's vocabulary, a plan that
    /// region does not sell — were all discovered by `provision`, which
    /// runs AFTER `reprovision` has deleted the relay (`reprovision`
    /// deliberately does not re-create). So a single wrong character
    /// cost the operator the relay, every distributed pack, and left
    /// nothing to roll back to.
    ///
    /// These tests assert the refusal happens with ZERO destroying
    /// calls. Asserting only on the error message would pass against an
    /// arm that deletes and then reports.
    #[test]
    fn l4_refuses_a_region_that_cannot_build_this_relay_before_deleting_it() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(test_pricing())
                    .with_provision_record(full_record_json())
                    // ash sells neither this relay's cx22 nor anything
                    // else it could be rebuilt on.
                    .with_server_types(&["cpx11", "cax21"]),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "datacentre prefix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_region: Some("ash".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();

        let msg = format!("{err}");
        assert!(
            msg.contains("cx22") && msg.contains("ash"),
            "the refusal must name the plan and the region it is not sold in: {msg}"
        );
        assert!(
            msg.contains("Nothing has been changed"),
            "an operator who just aimed at an irreversible button must be told the relay is \
             still there: {msg}"
        );
        // THE PROPERTY. Not the wording.
        assert!(
            mock.reprovision_calls.lock().unwrap().is_empty(),
            "the relay was DELETED before the region was checked"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
        // And it asked the right account: same provider, same stored
        // credential, the NEW region.
        let asked = mock.list_server_type_calls.lock().unwrap();
        assert_eq!(
            asked.last().unwrap(),
            &("hetzner".to_string(), "ash".to_string(), "tok-abc".to_string()),
            "L4 stays on one account, so the preflight is the stored credential against the \
             region being moved TO"
        );
    }

    /// L5's version, and the one that matters most: all four of its
    /// inputs are values this relay has never used, and the credential
    /// is for an account Daal has never talked to. A 401 discovered by
    /// the create leg arrives after the delete leg has run.
    #[test]
    fn l5_refuses_an_unusable_destination_before_deleting_the_relay() {
        // A token that does not authenticate: the mock answers the
        // preflight with an error, which is the shape a 401 takes.
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(test_pricing())
                    .with_provision_record(full_record_json())
                    .with_server_types(&["vc2-1c-1gb"]),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        // Wrong plan for the destination: passes every presence guard.
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_provider: Some("vultr".into()),
                new_region: Some("fra".into()),
                // Hetzner's plan id, carried to Vultr. Non-empty, and
                // different from nothing — every presence guard passes.
                new_server_type: Some("cx22".into()),
                new_provider_token: Some("tok-vultr".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err}").contains("vultr") && format!("{err}").contains("cx22"),
            "{err}"
        );
        assert!(
            mock.reprovision_calls.lock().unwrap().is_empty(),
            "the relay was deleted before the destination was checked"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);

        // THE CREDENTIAL IS PROVEN ON THE NEW ACCOUNT, not the old one.
        // A preflight that asked Hetzner with the Hetzner token would
        // pass every time and prove nothing about Vultr.
        let asked = mock.list_server_type_calls.lock().unwrap();
        assert_eq!(
            asked.last().unwrap(),
            &(
                "vultr".to_string(),
                "fra".to_string(),
                "tok-vultr".to_string()
            ),
            "the L5 preflight must run against the provider being moved TO, with the credential \
             supplied for it"
        );
    }

    /// AN UNANSWERED QUESTION IS NOT A YES.
    ///
    /// If the catalogue cannot be read at all, the rung refuses. The
    /// asymmetry decides it: refusing a viable rebuild costs a tap;
    /// allowing an unviable one costs the relay, with no rollback —
    /// the box a rollback would restore has already been deleted.
    #[test]
    fn a_preflight_that_cannot_be_answered_refuses_the_rebuild() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(test_pricing())
                    .with_provision_record(full_record_json())
                    .with_list_server_types_error("401 unauthorized"),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_provider: Some("vultr".into()),
                new_region: Some("fra".into()),
                new_server_type: Some("vc2-1c-1gb".into()),
                new_provider_token: Some("tok-wrong".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err}").contains("401"),
            "the operator has to see what the provider said: {err}"
        );
        assert!(
            mock.reprovision_calls.lock().unwrap().is_empty(),
            "an unreadable catalogue was treated as permission to delete the relay"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
    }

    /// L6 stays on the same provider, region and plan — the profile is
    /// the only thing that moves — so it must NOT pay for a catalogue
    /// lookup it has no question for.
    #[test]
    fn l6_does_not_run_the_destination_preflight() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L6".into(),
                reason: "protocol mix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_toolbox_profile: Some("iran-tcp443".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();
        assert!(
            mock.list_server_type_calls.lock().unwrap().is_empty(),
            "L6 asked a catalogue question it does not have"
        );
    }

    /// A REBUILD THAT DESTROYS AND THEN FAILS MUST NOT LEAVE THE APP
    /// SHOWING A LIVE RELAY.
    ///
    /// This is the worst outcome on the ladder and, before this test,
    /// the app's own state was the last thing that noticed it. The
    /// delete leg succeeds; the build leg fails; the error returns
    /// straight out of the arm, so the record write and
    /// `mark_provisioned` never run and `unwind_failed_rotation`
    /// RESTORES the pre-rotation record — leaving a row that is
    /// byte-identical to a healthy relay, naming a server id and a
    /// public address that no longer exist.
    ///
    /// The operator's next tap is then a management call to a dead
    /// address, which fails as a transport error and reads as network
    /// trouble rather than "your relay was destroyed".
    /// A RESERVED ADDRESS CANNOT FOLLOW A RELAY ACROSS REGIONS, and the
    /// warning must not tell the operator to try.
    ///
    /// The address is created with a home location and the provider
    /// refuses to attach it outside that location. An L4 across regions
    /// is precisely the move the rebuild sheet calls the stronger one,
    /// so "re-attach it with an address swap" was advice that fails for
    /// the rung's most common use — after which the address keeps
    /// billing and the operator concludes the app is broken.
    /// The standby (add-on 1) survives a rebuild in the record, salt and
    /// all, and is always reported; across providers it is reported and
    /// not carried.
    #[test]
    fn a_rebuild_carries_the_standby_forward() {
        let prior = r#"{"provider":"hetzner","region":"fsn1","server_id":"1","standby":{"floating_ip_id":"77","ip":"203.0.113.20","mode":"sealed","salt":"AAAAAAAAAAAAAAAA"}}"#;
        let rebuilt = r#"{"provider":"hetzner","region":"fsn1","server_id":"9"}"#;
        let (body, w) = carry_standby_forward(rebuilt, prior, true, true);
        let v: serde_json::Value = serde_json::from_str(&body).unwrap();
        assert_eq!(v["standby"]["floating_ip_id"], "77");
        assert_eq!(v["standby"]["salt"], "AAAAAAAAAAAAAAAA");
        assert_eq!(v["server_id"], "9");
        assert!(w.expect("always reported").contains("not attached"));

        let (_, w) = carry_standby_forward(rebuilt, prior, true, false);
        assert!(w.unwrap().contains("CANNOT be moved"));

        let (body, w) = carry_standby_forward(rebuilt, prior, false, false);
        assert!(!body.contains("standby"));
        assert!(w.unwrap().contains("PREVIOUS provider"));

        // No standby before: nothing changes, nothing said.
        let (body, w) = carry_standby_forward(rebuilt, rebuilt, true, true);
        assert_eq!(body, rebuilt);
        assert!(w.is_none());
    }

    #[test]
    fn a_carried_address_says_release_not_reattach_when_the_region_moved() {
        let rebuilt = r#"{"provider":"hetzner","region":"ash","server_id":"9"}"#;

        // Same region: the address can genuinely be re-attached.
        let (_, w) = carry_floating_ip_forward(rebuilt, "fip-1", true, true);
        let w = w.expect("a carried address must always be reported");
        assert!(w.contains("re-attach"), "{w}");

        // Different region: it cannot.
        let (_, w) = carry_floating_ip_forward(rebuilt, "fip-1", true, false);
        let w = w.expect("a carried address must always be reported");
        assert!(
            !w.contains("re-attach it with an address swap"),
            "the warning advises a swap the provider will refuse: {w}"
        );
        assert!(
            w.contains("CANNOT be moved") && w.contains("Release it"),
            "it must say why, and what to do instead: {w}"
        );

        // Across providers the id is meaningless on the new cloud, and
        // that warning is unchanged.
        let (_, w) = carry_floating_ip_forward(rebuilt, "fip-1", false, false);
        assert!(w.unwrap().contains("PREVIOUS provider"));
    }

    #[test]
    fn a_rebuild_that_deletes_and_then_fails_records_that_the_relay_is_gone() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(test_pricing())
                    .with_provision_record(full_record_json())
                    .with_server_types(&["cx22"])
                    // The build leg refuses AFTER the delete leg ran.
                    .with_provision_error("no capacity in ash"),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};
        assert_eq!(ctx.db.get(id).unwrap().status, "provisioned");

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "datacentre prefix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_region: Some("ash".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();

        // The delete really did happen — this is the destructive path,
        // not a guard refusing early.
        assert_eq!(mock.reprovision_calls.lock().unwrap().len(), 1);
        assert_eq!(*mock.provision_calls.lock().unwrap(), 1);

        // THE PROPERTY: the row no longer claims a live relay.
        assert_eq!(
            ctx.db.get(id).unwrap().status,
            "rebuild_failed",
            "the app still presents a relay that was deleted"
        );
        // And the operator is told what happened in terms of the
        // relay, not in terms of the provider's error string.
        let msg = format!("{err}");
        assert!(
            msg.contains("no longer exists"),
            "the failure must say the relay is gone: {msg}"
        );
        assert!(
            msg.contains("cloud account"),
            "it must point at the thing that may still be billing: {msg}"
        );
    }

    /// The audit the app can now run for itself, instead of telling an
    /// operator with no shell to run a CLI verb with a token file they
    /// do not have.
    #[test]
    fn account_audit_asks_the_account_this_relay_is_on() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(MockRunner::new(test_pricing()).with_provision_record(full_record_json())),
        );
        let id = make_provisioned_op(&ctx);
        let report = account_audit(&ctx, id).unwrap();
        assert_eq!(*mock.account_audit_calls.lock().unwrap(), 1);
        assert_eq!(report.provider, "hetzner");
        // A report that could not enumerate servers must not be able to
        // masquerade as a clean account; the field is carried, not
        // dropped.
        assert!(report.server_list_complete);
    }

    // A rung that destroys the box and changes nothing must refuse,
    // not report success. Before Step 10 this was the ONLY thing L4
    // could do.
    #[test]
    fn rotate_execute_l4_without_a_new_region_is_refused() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json()),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "datacenter prefix burned".into(),
                helper_ip: Some("1.2.3.4".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err}").contains("new_region"),
            "the refusal must name the missing input: {err}"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
    }

    // L5 is the same story one level up: it reused `rec.provider`, so
    // "move to a different provider" rebuilt on the same one — while
    // the reason to run it is usually that the provider's whole AS is
    // graylisted.
    #[test]
    fn rotate_execute_l5_moves_provider_and_requires_a_region() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json())
                // What the VULTR account sells. The L5 preflight reads
                // this before either leg runs; with the default
                // catalogue (Hetzner's plans) the rung is correctly
                // refused, which is the point of the guard.
                .with_server_types(&["vc2-1c-1gb", "vc2-2c-4gb"])
                .with_bind_result(BindResult {
                    sbp_path: "/tmp/rotated-l5.sbp".into(),
                    sbp_sha256: "e".repeat(64),
                    relay_pack_id: "rp-rotated-l5".into(),
                    fingerprint_hex: "f".repeat(64),
                    fingerprint_en: "alpha bravo charlie delta".into(),
                    fingerprint_fa: "یک دو سه چهار".into(),
                    lint_warnings: vec![],
                    shared_risk_edges: 3,
                    ..Default::default()
                }),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        // Region codes are provider-scoped ("fra" is Vultr's and
        // Stark's; "fsn1" is Hetzner's), so carrying the old one
        // across is a provision failure at best.
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_provider: Some("vultr".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err}").contains("new_region"),
            "an L5 with no region must say why: {err}"
        );

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_provider: Some("vultr".into()),
                new_region: Some("fra".into()),
                new_server_type: Some("vc2-1c-1gb".into()),
                new_provider_token: Some("tok-vultr".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();
        let targets = mock.provision_targets.lock().unwrap();
        assert_eq!(
            targets.last().unwrap(),
            &("vultr".to_string(), "fra".to_string()),
            "L5 rebuilt on the provider it was told to leave"
        );
        // THE TWO-CREDENTIAL SPLIT. The delete leg must present the
        // credential for the provider being LEFT, and the create leg
        // the one for the provider being MOVED TO. Passing the stored
        // token to both — which is what this arm used to do — means
        // the relay is deleted and the replacement is refused.
        assert_eq!(
            mock.reprovision_tokens.lock().unwrap().last().unwrap(),
            "tok-abc",
            "the delete leg must use the OLD provider's stored credential"
        );
        assert_eq!(
            mock.provision_tokens.lock().unwrap().last().unwrap(),
            "tok-vultr",
            "the rebuild leg ran against the new provider with the old provider's token"
        );
        // Server types are provider-scoped; carrying "cx22" to Vultr
        // is a plan id that does not exist there.
        assert_eq!(
            mock.provision_server_types.lock().unwrap().last().unwrap(),
            "vc2-1c-1gb",
            "L5 carried the old provider's server type across"
        );
    }

    /// After a successful L5 the app must be able to MANAGE the relay
    /// it just built. Pricing, list-server-types, decommission and the
    /// next rotation all read `operators.cloud_provider` and the one
    /// stored credential; if those still name the provider the relay
    /// was moved off, the operator owns a box the app can see and
    /// cannot touch — and a later decommission asks the wrong account
    /// to delete it, so it bills until they find it by hand.
    #[test]
    fn rotate_execute_l5_repoints_the_stored_credential_at_the_new_provider() {
        let (ctx, _dir, _mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json())
                .with_server_types(&["vc2-1c-1gb", "vc2-2c-4gb"])
                .with_bind_result(BindResult {
                    sbp_path: "/tmp/rotated-l5b.sbp".into(),
                    sbp_sha256: "e".repeat(64),
                    relay_pack_id: "rp-rotated-l5b".into(),
                    fingerprint_hex: "f".repeat(64),
                    fingerprint_en: "alpha bravo charlie delta".into(),
                    fingerprint_fa: "یک دو سه چهار".into(),
                    lint_warnings: vec![],
                    shared_risk_edges: 3,
                    ..Default::default()
                }),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};
        assert_eq!(ctx.db.get(id).unwrap().cloud_provider, "hetzner");

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_provider: Some("vultr".into()),
                new_region: Some("fra".into()),
                new_server_type: Some("vc2-1c-1gb".into()),
                new_provider_token: Some("tok-vultr".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let row = ctx.db.get(id).unwrap();
        assert_eq!(
            row.cloud_provider, "vultr",
            "the operator row still names the provider the relay left"
        );
        assert_eq!(
            &*custody_get_string(&ctx, &row.cloud_token_keystore_alias).unwrap(),
            "tok-vultr",
            "the stored credential must be the one that can manage the new box"
        );
        // The record itself must survive intact: it is a full
        // OperatorRecord after provision, and re-sealing the token
        // through the pre-provision shape would truncate it.
        let rec: serde_json::Value =
            serde_json::from_str(&row.operator_record_json).unwrap();
        assert!(
            rec.get("server_id").is_some(),
            "re-pointing the credential truncated the operator record"
        );
    }

    /// The three L5 refusals that have to happen BEFORE the provider is
    /// touched. Each one, left downstream, is paid for with the relay:
    /// `reprovision` deletes the box and does not re-create it, so a
    /// field the form failed to collect becomes "the operator has no
    /// relay". The pre-rotation record answers all three with zero API
    /// calls.
    #[test]
    fn rotate_execute_l5_refuses_incoherent_input_before_deleting_the_relay() {
        for (missing, needle, input) in [
            (
                "server type",
                "new_server_type",
                RotateExecuteInput {
                    level: "L5".into(),
                    reason: "r".into(),
                    helper_ip: Some("1.2.3.4".into()),
                    new_provider: Some("vultr".into()),
                    new_region: Some("fra".into()),
                    new_provider_token: Some("tok-vultr".into()),
                    ..Default::default()
                },
            ),
            (
                "credential",
                "new_provider_token",
                RotateExecuteInput {
                    level: "L5".into(),
                    reason: "r".into(),
                    helper_ip: Some("1.2.3.4".into()),
                    new_provider: Some("vultr".into()),
                    new_region: Some("fra".into()),
                    new_server_type: Some("vc2-1c-1gb".into()),
                    ..Default::default()
                },
            ),
            (
                "region",
                "new_region",
                RotateExecuteInput {
                    level: "L5".into(),
                    reason: "r".into(),
                    helper_ip: Some("1.2.3.4".into()),
                    new_provider: Some("vultr".into()),
                    new_server_type: Some("vc2-1c-1gb".into()),
                    new_provider_token: Some("tok-vultr".into()),
                    ..Default::default()
                },
            ),
        ] {
            let (ctx, _dir, mock) = ctx_with_mock(
                1_700_000_000,
                Arc::new(MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })),
            );
            let id = make_provisioned_op(&ctx);
            let mut on_prog = |_e: ProgressEvent| {};
            let err = rotate_execute(&ctx, id, input, &mut on_prog).unwrap_err();
            assert!(
                format!("{err}").contains(needle),
                "an L5 missing the {missing} must name the field: {err}"
            );
            // The refusal is worth nothing if it happens after the box
            // is gone. Nothing may have been deleted, and nothing built.
            assert!(
                mock.reprovision_tokens.lock().unwrap().is_empty(),
                "an L5 missing the {missing} deleted the relay before refusing"
            );
            assert_eq!(
                *mock.provision_calls.lock().unwrap(),
                0,
                "an L5 missing the {missing} provisioned before refusing"
            );
        }
    }

    // Same provider on an L5 is an expensive no-op: the box is
    // destroyed and rebuilt on exactly the thing being rotated away
    // from.
    #[test]
    fn rotate_execute_l5_without_a_new_provider_is_refused() {
        let (ctx, _dir, mock) = ctx_with_mock(
            1_700_000_000,
            Arc::new(
                MockRunner::new(Pricing {
                    provider: "hetzner".into(),
                    region: "fsn1".into(),
                    server_type: "cx22".into(),
                    hourly_eur: 0.005,
                    monthly_eur: 3.85,
                    included_traffic_tb_per_month: None,
                    overage_eur_per_gb: None,
                })
                .with_provision_record(full_record_json()),
            ),
        );
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L5".into(),
                reason: "provider AS graylisted".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_region: Some("nbg1".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap_err();
        assert!(
            format!("{err}").contains("new_provider"),
            "the refusal must name the missing input: {err}"
        );
        assert_eq!(*mock.provision_calls.lock().unwrap(), 0);
    }

    #[test]
    fn rotate_execute_l2_applies_route_params_before_signing() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l2.sbp".into(),
            sbp_sha256: "d".repeat(64),
            relay_pack_id: "rp-rotated-l2".into(),
            fingerprint_hex: "c".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 3,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L2".into(),
                reason: "sni blocked".into(),
                helper_ip: Some("1.2.3.4".into()),
                new_sni: Some("front.example.com".into()),
                new_ws_path: Some("/front/ws".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let reprovision_calls = mock.reprovision_calls.lock().unwrap();
        assert_eq!(reprovision_calls.len(), 1);
        assert_eq!(
            reprovision_calls[0].new_sni.as_deref(),
            Some("front.example.com")
        );
        assert_eq!(
            reprovision_calls[0].new_ws_path.as_deref(),
            Some("/front/ws")
        );
        drop(reprovision_calls);
        let record = ctx.db.get(id).unwrap().operator_record_json;
        assert!(record.contains("\"sni\":\"front.example.com\""), "{record}");
        assert!(
            record.contains("\"reality_dest\":\"front.example.com\""),
            "{record}"
        );
        assert!(record.contains("\"ws_path\":\"/front/ws\""), "{record}");
        assert!(record.contains("\"sni:front.example.com\""), "{record}");
        assert!(record.contains("\"ws_path_fp:"), "{record}");
        assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
    }

    /// Wave 2, Step 4: an L2 rotation must actually MOVE the relay's
    /// cover host.
    ///
    /// The failure this pins is silent and expensive. `reprovision`
    /// picks a fresh cover host and writes it into the record;
    /// `provision` then rebuilds the box, and its own pick is seeded on
    /// the derived server name — `daal-<region>-<hex8 of publisher
    /// key>` — which a rebuild does not change. So if the rotated value
    /// is not forwarded, `provision` re-derives the ORIGINAL host, the
    /// record is overwritten to agree, and the operator has paid for a
    /// full rebuild to land back on the exact SNI that was blocked.
    #[test]
    fn rotate_execute_l2_forwards_the_rotated_cover_host_to_provision() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l2-sni.sbp".into(),
            sbp_sha256: "d".repeat(64),
            relay_pack_id: "rp-rotated-l2-sni".into(),
            fingerprint_hex: "c".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 3,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let mut on_prog = |_e: ProgressEvent| {};

        // No explicit --new-sni: the pool picks, which is the normal
        // "this host was blocked, move me" case and the one where an
        // unforwarded value is undetectable by eye.
        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L2".into(),
                reason: "cover host blocked".into(),
                helper_ip: Some("1.2.3.4".into()),
                ..Default::default()
            },
            &mut on_prog,
        )
        .unwrap();

        let snis = mock.provision_cover_snis.lock().unwrap();
        assert_eq!(snis.len(), 1, "expected exactly one provision call");
        assert_eq!(
            snis[0], "mirror.rotated.test",
            "the rebuild must be told the cover host reprovision just rotated onto \
             this relay; an empty value re-derives the burned one"
        );
    }

    // ----- FRP-8 CDN command tests -----

    fn cdn_row_fixture(operator_id: i64, hostname: &str) -> CdnFrontRow {
        CdnFrontRow {
            id: 0,
            operator_id,
            hostname: hostname.into(),
            zone_id: "zone-test".into(),
            public_path: "/r/abcdefab".into(),
            origin_path: "/ws".into(),
            worker_route_id: "route-1".into(),
            origin_ca_fingerprint: "ababababababababababababababababababababababababababababababab"
                .into(),
            origin_ca_cert_path: "/tmp/origin_ca.pem".into(),
            origin_ca_priv_path: "/tmp/origin_ca.key".into(),
            aop_client_cert_path: "/tmp/aop_client.pem".into(),
            aop_enabled: true,
            firewall_id: "fw-test".into(),
            dns_only_present: false,
            edge_ranges_fetched_unix: 0,
            last_verified_unix: 0,
            created_unix: 1_700_000_000,
        }
    }

    #[test]
    fn record_cdn_front_attestation_and_list() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let row = cdn_row_fixture(op_id, "front.example.com");
        let id = record_cdn_front_attestation(&ctx, &row).unwrap();
        assert!(id > 0);
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].hostname, "front.example.com");
        assert!(rows[0].aop_enabled);
        assert!(!rows[0].dns_only_present);
    }

    #[test]
    fn record_cdn_front_attestation_upserts_on_conflict() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let mut row = cdn_row_fixture(op_id, "front.example.com");
        record_cdn_front_attestation(&ctx, &row).unwrap();
        // Re-insert with a different public_path; the unique
        // (operator_id, hostname) index drives ON CONFLICT
        // DO UPDATE.
        row.public_path = "/r/newpath".into();
        record_cdn_front_attestation(&ctx, &row).unwrap();
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].public_path, "/r/newpath");
    }

    #[test]
    fn provision_cdn_front_inserts_live_front_record() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        // Stash the CF token under the alias the command reads.
        ctx.custody
            .put(&cloudflare_alias(op_id), b"cf-token")
            .unwrap();
        let input = ProvisionCdnFrontInput {
            operator_id: op_id,
            hostname: "front.example.com".into(),
            origin_ip: "5.75.0.1".into(),
            origin_ipv6: String::new(),
            origin_path: "/ws".into(),
            public_path: String::new(),
        };
        let front_id = provision_cdn_front(&ctx, &input).unwrap();
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert_eq!(rows.len(), 1);
        assert_eq!(rows[0].id, front_id);
        assert_eq!(rows[0].hostname, "momsroute.example.com");
        assert_eq!(rows[0].firewall_id, "fw-example");
        assert!(rows[0].aop_enabled);
    }

    #[test]
    fn provision_cdn_front_validates_input() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let input = ProvisionCdnFrontInput {
            operator_id: op_id,
            hostname: String::new(),
            origin_ip: "5.75.0.1".into(),
            origin_ipv6: String::new(),
            origin_path: "/ws".into(),
            public_path: String::new(),
        };
        let err = provision_cdn_front(&ctx, &input).unwrap_err();
        assert!(matches!(err, WizardError::Cdn(_)));
    }

    #[test]
    fn verify_cdn_posture_updates_timestamp() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        let mut row = cdn_row_fixture(op_id, "front.example.com");
        row.edge_ranges_fetched_unix = 1;
        row.last_verified_unix = 1;
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        verify_cdn_posture(&ctx, front_id).unwrap();
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert!(rows[0].edge_ranges_fetched_unix > 1);
        assert!(rows[0].last_verified_unix > 1);
    }

    /// FRP-9 commit 1/8: rotate_cdn_path drives the rotate-path
    /// CLI surface, mutates the V005 row to the new public path
    /// + worker_route_id, and leaves hostname/zone_id/origin_path
    /// untouched.
    #[test]
    fn rotate_cdn_path_mutates_only_public_surface() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.custody
            .put(&cloudflare_alias(op_id), b"cf-token")
            .unwrap();
        let row = cdn_row_fixture(op_id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        let res = rotate_cdn_path(
            &ctx,
            &RotateCdnPathInput {
                front_id,
                account_id: "account-example.com".into(),
                new_public_path: "/r/newAB12".into(),
            },
        )
        .unwrap();
        assert_eq!(res.public_path, "/r/newAB12");
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert_eq!(rows[0].public_path, "/r/newAB12");
        // §14.4 invariant: hostname must NOT change in a path
        // rotation.
        assert_eq!(rows[0].hostname, row.hostname);
        assert_eq!(rows[0].origin_path, row.origin_path);
    }

    /// FRP-9 commit 1/8: rotate_cdn_hostname mutates hostname,
    /// zone_id, and worker_route_id; public_path + origin_path
    /// stay put. The wizard re-signs the RelayPack at a later
    /// step (commit 4/8); this layer's job is just the CDN-side
    /// rebind.
    #[test]
    fn rotate_cdn_hostname_mutates_hostname_and_zone() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.custody
            .put(&cloudflare_alias(op_id), b"cf-token")
            .unwrap();
        let row = cdn_row_fixture(op_id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        let res = rotate_cdn_hostname(
            &ctx,
            &RotateCdnHostnameInput {
                front_id,
                new_hostname: "frontB.newdomain.com".into(),
                origin_ipv4: "5.75.9.9".into(),
                origin_ipv6: String::new(),
            },
        )
        .unwrap();
        assert_eq!(res.hostname, "frontB.newdomain.com");
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        assert_eq!(rows[0].hostname, "frontB.newdomain.com");
        assert_eq!(rows[0].zone_id, "zone-frontB.newdomain.com");
        // §14.4: public path is unchanged.
        assert_eq!(rows[0].public_path, row.public_path);
    }

    /// FRP-9 commit 1/8 + supplement §14.4: rotate_cdn_origin
    /// MUST NOT mutate any public-surface field. The censor sees
    /// nothing; the wizard MUST NOT re-sign the RelayPack.
    #[test]
    fn rotate_cdn_origin_origin_only_invisible() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.custody
            .put(&cloudflare_alias(op_id), b"cf-token")
            .unwrap();
        let row = cdn_row_fixture(op_id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        rotate_cdn_origin(
            &ctx,
            &RotateCdnOriginInput {
                front_id,
                new_origin_ipv4: "5.75.99.99".into(),
                new_origin_ipv6: String::new(),
            },
        )
        .unwrap();
        let rows = list_cdn_fronts(&ctx, op_id).unwrap();
        // EVERY public-surface field must be byte-identical.
        assert_eq!(rows[0].hostname, row.hostname);
        assert_eq!(rows[0].zone_id, row.zone_id);
        assert_eq!(rows[0].public_path, row.public_path);
        assert_eq!(rows[0].origin_path, row.origin_path);
        assert_eq!(rows[0].worker_route_id, row.worker_route_id);
        assert_eq!(rows[0].origin_ca_fingerprint, row.origin_ca_fingerprint);
        assert_eq!(rows[0].aop_enabled, row.aop_enabled);
        // Re-pointing the origin is not a posture verification; the
        // operator must run Verify CDN posture separately after any
        // firewall/cert repair. Do not stamp the row as verified.
        assert_eq!(
            rows[0].edge_ranges_fetched_unix,
            row.edge_ranges_fetched_unix
        );
        assert_eq!(rows[0].last_verified_unix, row.last_verified_unix);
    }

    /// FRP-9 commit 1/8 belt-and-braces: empty IPv4 must be
    /// rejected so a wizard bug doesn't silently bring the front
    /// down by writing an empty A record.
    #[test]
    fn rotate_cdn_origin_rejects_empty_ipv4() {
        let (ctx, _dir) = ctx(1_700_000_000);
        let op_id = store_cloud_token(&ctx, "hetzner", "tok", None).unwrap();
        ctx.custody
            .put(&cloudflare_alias(op_id), b"cf-token")
            .unwrap();
        let row = cdn_row_fixture(op_id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        let err = rotate_cdn_origin(
            &ctx,
            &RotateCdnOriginInput {
                front_id,
                new_origin_ipv4: String::new(),
                new_origin_ipv6: String::new(),
            },
        )
        .unwrap_err();
        assert!(matches!(err, WizardError::Cdn(_)));
    }

    /// FRP-9 commit 3/8: rotate_execute(L7_CDN_PATH) drives the
    /// path-rotation CLI shape AND re-signs the RelayPack. The
    /// resulting RotateExecuteOutput carries a non-zero
    /// signed_sbp_id and the new bind_result.
    #[test]
    fn rotate_execute_l7_cdn_path_rotates_path_and_resigns() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l7.sbp".into(),
            sbp_sha256: "7".repeat(64),
            relay_pack_id: "rp-l7".into(),
            fingerprint_hex: "7".repeat(64),
            fingerprint_en: "lima mike november oscar".into(),
            fingerprint_fa: "ل م ن س".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind.clone()),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        // Stage CF token + CDN front row.
        ctx.custody
            .put(&cloudflare_alias(id), b"cf-token")
            .unwrap();
        stage_two_freshness_mirrors(&ctx, id);
        let row = cdn_row_fixture(id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();

        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L7_CDN_PATH".into(),
                reason: "public path burned".into(),
                cdn_front_id: Some(front_id),
                cdn_account_id: Some("account-example.com".into()),
                cdn_new_public_path: Some("/r/newAB12".into()),
                freshness_signed_sbp_url: Some(
                    "https://freshness.example.com/operator-1.sbp".into(),
                ),
                ..Default::default()
            },
            &mut |_e| {},
        )
        .unwrap();

        // Re-sign happened: signed_sbp_id != 0 and bind_result is
        // the mocked new bind.
        assert_ne!(out.signed_sbp_id, 0);
        assert_eq!(out.bind_result.relay_pack_id, "rp-l7");
        assert_eq!(out.level, "L7_CDN_PATH");
        // CDN row was mutated to the new public path.
        let rows = list_cdn_fronts(&ctx, id).unwrap();
        assert_eq!(rows[0].public_path, "/r/newAB12");
        // L7 must NOT call assign-fip or reprovision.
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 0);
        assert_eq!(mock.reprovision_calls.lock().unwrap().len(), 0);
        // L7 MUST call cdn-rotate-path.
        assert_eq!(mock.cdn_rotate_path_calls.lock().unwrap().len(), 1);
        // §14.4: L7 MUST publish freshness.
        let pf = mock.publish_freshness_calls.lock().unwrap();
        assert_eq!(pf.len(), 1, "expected publish-freshness call on L7");
        assert_eq!(pf[0].relay_pack_id, "rp-l7");
        assert_eq!(
            pf[0].current_signed_url,
            "https://freshness.example.com/operator-1.sbp"
        );
    }

    /// FRP-9 commit 3/8: rotate_execute(L8_CDN_HOSTNAME) drives
    /// the hostname-rotation CLI shape AND re-signs the
    /// RelayPack.
    #[test]
    fn rotate_execute_l8_cdn_hostname_rotates_hostname_and_resigns() {
        let bind = BindResult {
            sbp_path: "/tmp/rotated-l8.sbp".into(),
            sbp_sha256: "8".repeat(64),
            relay_pack_id: "rp-l8".into(),
            fingerprint_hex: "8".repeat(64),
            fingerprint_en: "papa quebec romeo sierra".into(),
            fingerprint_fa: "پ ق ر س".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            ..Default::default()
        };
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(
            MockRunner::new(pricing)
                .with_provision_record(full_record_json())
                .with_bind_result(bind.clone()),
        );
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        ctx.custody
            .put(&cloudflare_alias(id), b"cf-token")
            .unwrap();
        stage_two_freshness_mirrors(&ctx, id);
        let row = cdn_row_fixture(id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();

        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L8_CDN_HOSTNAME".into(),
                reason: "hostname domain-blocked".into(),
                cdn_front_id: Some(front_id),
                cdn_new_hostname: Some("frontB.newdomain.com".into()),
                cdn_new_origin_ipv4: Some("5.75.9.9".into()),
                freshness_signed_sbp_url: Some(
                    "https://freshness.example.com/operator-1.sbp".into(),
                ),
                ..Default::default()
            },
            &mut |_e| {},
        )
        .unwrap();

        assert_ne!(out.signed_sbp_id, 0);
        assert_eq!(out.bind_result.relay_pack_id, "rp-l8");
        let rows = list_cdn_fronts(&ctx, id).unwrap();
        assert_eq!(rows[0].hostname, "frontB.newdomain.com");
        assert_eq!(rows[0].public_path, row.public_path);
        assert_eq!(mock.cdn_rotate_hostname_calls.lock().unwrap().len(), 1);
        // §14.4: L8 MUST publish freshness.
        let pf = mock.publish_freshness_calls.lock().unwrap();
        assert_eq!(pf.len(), 1, "expected publish-freshness call on L8");
    }

    /// FRP-9 commit 3/8 + supplement §14.4: rotate_execute(
    /// L9_CDN_ORIGIN) MUST NOT re-sign the RelayPack and MUST NOT
    /// re-publish freshness. The output's signed_sbp_id is 0 and
    /// the bind_result is the Default. The CDN row's public-
    /// surface fields are byte-identical before and after.
    #[test]
    fn rotate_execute_l9_cdn_origin_does_not_resign() {
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(MockRunner::new(pricing).with_provision_record(full_record_json()));
        let (ctx, _dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        ctx.custody
            .put(&cloudflare_alias(id), b"cf-token")
            .unwrap();
        let row = cdn_row_fixture(id, "front.example.com");
        let front_id = record_cdn_front_attestation(&ctx, &row).unwrap();
        let before = list_cdn_fronts(&ctx, id).unwrap()[0].clone();

        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L9_CDN_ORIGIN".into(),
                reason: "origin VPS rebuilt".into(),
                cdn_front_id: Some(front_id),
                cdn_new_origin_ipv4: Some("5.75.99.99".into()),
                ..Default::default()
            },
            &mut |_e| {},
        )
        .unwrap();

        // §14.4 invariant: NO re-sign.
        assert_eq!(out.signed_sbp_id, 0);
        assert_eq!(out.bind_result, BindResult::default());
        assert_eq!(out.level, "L9_CDN_ORIGIN");
        // §14.4 invariant: every public-surface field
        // byte-identical.
        let after = list_cdn_fronts(&ctx, id).unwrap()[0].clone();
        assert_eq!(before.hostname, after.hostname);
        assert_eq!(before.zone_id, after.zone_id);
        assert_eq!(before.public_path, after.public_path);
        assert_eq!(before.origin_path, after.origin_path);
        assert_eq!(before.worker_route_id, after.worker_route_id);
        // CFClient was driven via the rotate-origin path only —
        // not assign-fip, not reprovision.
        assert_eq!(mock.cdn_rotate_origin_calls.lock().unwrap().len(), 1);
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), 0);
        assert_eq!(mock.reprovision_calls.lock().unwrap().len(), 0);
        // History got an audit-only row tagged L9_CDN_ORIGIN.
        let history = list_rotation_history(&ctx, id).unwrap();
        assert!(
            history
                .iter()
                .any(|h| h.rotation_reason.contains("L9_CDN_ORIGIN")),
            "expected L9_CDN_ORIGIN history row, got: {history:?}"
        );
        // §14.4: L9 origin-only MUST NOT publish freshness.
        assert_eq!(
            mock.publish_freshness_calls.lock().unwrap().len(),
            0,
            "L9 must NOT publish freshness"
        );
    }

    /// FRP-9 commit 3/8: missing required L7 input surfaces a
    /// clean WizardError::Cdn instead of corrupting the row.
    #[test]
    fn rotate_execute_l7_requires_cdn_front_id() {
        let pricing = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let mock = Arc::new(MockRunner::new(pricing).with_provision_record(full_record_json()));
        let (ctx, _dir, _mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L7_CDN_PATH".into(),
                reason: "missing-front-id".into(),
                ..Default::default()
            },
            &mut |_e| {},
        )
        .unwrap_err();
        assert!(matches!(err, WizardError::Cdn(_)));
    }

    // ================================================================
    // Signing a relay from what the RELAY says it is (rig finding
    // F-005), and signing again when it moves (LC-O1).
    //
    // The mock relay is not a constant: it refuses to sign a pack for
    // which it was handed no key material (as the real signer does),
    // its shadowsocks key appears with its first recipient, and its
    // cover host moves on a disguise change. See `MockRelay`.
    // ================================================================

    /// A relay whose provider adapter read NOTHING at provision time —
    /// the record the Vultr adapter writes. It names the relay's
    /// address, its management plane and its routes, and not one key.
    fn vultr_shaped_record() -> String {
        r#"{
            "provider":"vultr","server_id":"v-1","region":"fra",
            "server_type":"vc2-1c-1gb","public_ip":"203.0.113.10",
            "toolbox_profile":"iran-default",
            "enabled_families":["vless-reality","hysteria2","shadowsocks"],
            "publisher_pub_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
            "mgmt_port":42424,
            "mgmt_tls_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
            "cover_sni":"ftp.plusline.net",
            "candidates":[{"family":"vless-reality","port":443},
                          {"family":"hysteria2","port":443},
                          {"family":"shadowsocks","port":8446}],
            "provisioned_at":"2026-11-18T00:00:00Z",
            "freshness_url":""
        }"#
        .to_string()
    }

    /// A provisioned relay holding `record`, and the mock behind it.
    fn relay_with_record(record: &str) -> (WizardCtx, tempfile::TempDir, Arc<MockRunner>, i64) {
        let mock = Arc::new(MockRunner::new(test_pricing()));
        let (ctx, dir, mock) = ctx_with_mock(1_700_000_000, mock);
        let id = make_provisioned_op(&ctx);
        // Keep the publisher key the fixture generated; everything else
        // is the record under test.
        let mut rec: serde_json::Value = serde_json::from_str(record).unwrap();
        let old: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["publisher_pub_key"] = old["publisher_pub_key"].clone();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        (ctx, dir, mock, id)
    }

    fn sign(ctx: &WizardCtx, id: i64) -> Result<BindResult> {
        sign_relaypack(
            ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            &ctx.staging_dir,
            "pub",
            &mut |_| {},
        )
    }

    /// The signer writes the pack; the mock does not, and the pack
    /// steps look for the file.
    fn put_signed_file(ctx: &WizardCtx, id: i64) {
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(ctx.staging_dir.join(format!("{id}.sbp")), b"signed-bundle").unwrap();
    }

    fn identity_of(call: &crate::cli_bridge::MockBindCall) -> serde_json::Value {
        serde_json::from_str(call.relay_identity_json.as_deref().unwrap_or("null")).unwrap()
    }

    /// F-005, the half that failed outright. With a record that carries
    /// no key the signer refuses (exit 1) — that is what the app met on
    /// this provider at the Sign step. It signs now because the relay
    /// is asked who it is first, with no recipient in existence.
    #[test]
    fn a_relay_whose_record_has_no_keys_is_signed_from_what_the_relay_says() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());

        let bind = sign(&ctx, id).expect("the Sign step must work on a record with no keys");

        assert_eq!(*mock.relay_identity_calls.lock().unwrap(), 1, "the relay was not asked");
        assert!(
            mock.users_provision_calls.lock().unwrap().is_empty(),
            "signing must not need a recipient"
        );
        let calls = mock.bind_calls.lock().unwrap();
        assert_eq!(calls.len(), 1);
        let identity = identity_of(&calls[0]);
        assert_eq!(identity["reality_public_key"], "bW9jay1yZWFsaXR5LXB1YmtleS1iYXNlNjQtMzJi");
        assert_eq!(identity["tls_cert_sha256"], "bW9jay10bHMtc3BraS1zaGEyNTYtcGluLWJhc2U2");
        drop(calls);
        // What the pack commits to is remembered, for later comparison.
        let committed = crate::relay_identity::committed(&ctx, id).unwrap().unwrap();
        assert_eq!(committed, bind.committed_identity.unwrap());
        assert_eq!(committed.server, "203.0.113.10");
        // Nothing staged is left behind.
        assert!(!ctx.staging_dir.join(format!("{id}.relay-identity.json")).exists());
        assert!(!ctx.staging_dir.join(format!("{id}.identity-record.json")).exists());
    }

    /// F-005, the half that failed silently: shadowsocks was never
    /// committed, because its key does not exist until the relay has a
    /// recipient and the pack is signed before that. The first recipient
    /// now makes the wizard sign again — before it builds their file.
    #[test]
    fn the_first_recipient_makes_the_wizard_sign_again_so_shadowsocks_is_committed() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());

        let first = sign(&ctx, id).unwrap();
        assert_eq!(first.uncommitted_families, vec!["shadowsocks".to_string()]);
        put_signed_file(&ctx, id);

        // The app's own order: the shared file is made right after.
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();

        let calls = mock.bind_calls.lock().unwrap();
        assert_eq!(calls.len(), 2, "the pack was not signed again after the first recipient");
        let identity = identity_of(&calls[1]);
        assert_eq!(
            identity["ss_server_key_sha256"],
            crate::relay_identity::ss_server_key_digest("bW9jay1ib3gtaXBzay0xNg==")
        );
        drop(calls);
        let committed = crate::relay_identity::committed(&ctx, id).unwrap().unwrap();
        assert!(committed.families.iter().any(|f| f == "shadowsocks"), "{committed:?}");

        // And it is not signed AGAIN for the next person: their reply
        // carries the same relay.
        put_signed_file(&ctx, id);
        crate::recipient_book::recipient_provision(
            &ctx,
            id,
            &daal_recipient_addr::encode(&[0x11u8; 32]),
            "Bahar",
        )
        .unwrap();
        assert_eq!(mock.bind_calls.lock().unwrap().len(), 2);
    }

    /// The automatic re-sign failing once (the relay could not be
    /// reached for a moment) must not be remembered as "already dealt
    /// with". The next reply that shows the same relay has to try
    /// again: otherwise every file from then on is built from a pack
    /// known to be wrong, and nothing says so.
    #[test]
    fn a_failed_automatic_resign_is_tried_again_on_the_next_reply() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        let first = sign(&ctx, id).unwrap();
        assert_eq!(first.uncommitted_families, vec!["shadowsocks".to_string()]);
        put_signed_file(&ctx, id);

        *mock.relay_identity_error.lock().unwrap() =
            Some("relay-identity: mgmt: identity: dial tcp 203.0.113.10:42424: i/o timeout".into());
        crate::recipient_book::produce_shared_sbp(&ctx, id)
            .expect_err("a file was built from a pack that could not be made true");
        assert_eq!(mock.bind_calls.lock().unwrap().len(), 1);

        // The blip is over. Same relay, same reply.
        *mock.relay_identity_error.lock().unwrap() = None;
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();

        assert_eq!(
            mock.bind_calls.lock().unwrap().len(),
            2,
            "one failed re-sign stopped the pack from ever being signed again"
        );
        let committed = crate::relay_identity::committed(&ctx, id).unwrap().unwrap();
        assert!(committed.families.iter().any(|f| f == "shadowsocks"), "{committed:?}");
    }

    /// The other side: a reply the pack can never be made to match
    /// costs ONE signature, not one per recipient. The re-sign worked;
    /// it just could not commit what the reply shows.
    #[test]
    fn a_reply_the_pack_cannot_be_made_to_match_is_signed_for_once() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        let first = sign(&ctx, id).unwrap();
        put_signed_file(&ctx, id);
        // Every later signature commits exactly what the first one did:
        // no shadowsocks key, whatever the relay says.
        *mock.bind_result.lock().unwrap() = Some(first.clone());

        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        assert_eq!(mock.bind_calls.lock().unwrap().len(), 2, "the reply was not signed for");
        let committed = crate::relay_identity::committed(&ctx, id).unwrap().unwrap();
        assert!(!committed.families.iter().any(|f| f == "shadowsocks"), "{committed:?}");

        put_signed_file(&ctx, id);
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        crate::recipient_book::recipient_provision(
            &ctx,
            id,
            &daal_recipient_addr::encode(&[0x11u8; 32]),
            "Bahar",
        )
        .unwrap();
        assert_eq!(
            mock.bind_calls.lock().unwrap().len(),
            2,
            "an unmatchable reply cost a signature per recipient"
        );
    }

    /// A relay whose software predates the identity route, on the
    /// provider whose record has no keys: the worst case, and the one
    /// the app must still get through. The relay's keys are read off
    /// the reply to adding the shared user — and nothing of that reply
    /// but the relay's own half is kept.
    #[test]
    fn an_older_relay_with_an_empty_record_is_learned_from_its_first_reply() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        *mock.relay_identity_unsupported.lock().unwrap() = true;

        let bind = sign(&ctx, id).expect("an older relay must still be signable");

        assert_eq!(*mock.users_provision_calls.lock().unwrap(), vec!["r0".to_string()]);
        let calls = mock.bind_calls.lock().unwrap();
        let doc = calls[0].relay_identity_json.clone().expect("an identity was passed");
        let identity: serde_json::Value = serde_json::from_str(&doc).unwrap();
        assert_eq!(identity["identity_version"], 1);
        assert_eq!(identity["reality_public_key"], "bW9jay1yZWFsaXR5LXB1YmtleS1iYXNlNjQtMzJi");
        // The shadowsocks key exists by now (the shared user caused
        // it), so the very first signature commits that route too.
        assert!(bind.uncommitted_families.is_empty(), "{:?}", bind.uncommitted_families);
        // No recipient secret, and not the shadowsocks key itself, is in
        // the document or in the database.
        let stored = ctx.db.relay_identity(id).unwrap();
        for secret in [
            "bW9jay1ib3gtaXBzay0xNg==",
            "bW9jay11c2VyLXVwc2sxNg==",
            "mockhy2password0000000",
            "00000000-0000-0000-0000-000000000000",
        ] {
            assert!(!doc.contains(secret), "{secret} reached the identity document");
            assert!(
                !stored.identity_json.contains(secret) && !stored.committed_json.contains(secret),
                "{secret} was stored"
            );
        }
        drop(calls);

        // A second signature does not add the shared user again (it
        // exists; re-keying it would cut off whoever holds the file).
        sign(&ctx, id).unwrap();
        assert_eq!(mock.users_provision_calls.lock().unwrap().len(), 1);
        assert!(mock.users_revoke_calls.lock().unwrap().is_empty());
    }

    /// An older relay whose record DOES carry the keys signs from the
    /// record, as before — and then heals when a reply shows the
    /// shadowsocks key the record could never have had.
    #[test]
    fn an_older_relay_with_a_read_record_signs_then_heals_on_its_first_reply() {
        let mut rec: serde_json::Value = serde_json::from_str(&vultr_shaped_record()).unwrap();
        rec["reality_public_key"] = "bW9jay1yZWFsaXR5LXB1YmtleS1iYXNlNjQtMzJi".into();
        rec["tls_cert_sha256"] = "bW9jay10bHMtc3BraS1zaGEyNTYtcGluLWJhc2U2".into();
        let (ctx, _dir, mock, id) = relay_with_record(&rec.to_string());
        *mock.relay_identity_unsupported.lock().unwrap() = true;

        let first = sign(&ctx, id).unwrap();
        assert!(mock.users_provision_calls.lock().unwrap().is_empty());
        assert!(mock.bind_calls.lock().unwrap()[0].relay_identity_json.is_none());
        assert_eq!(first.uncommitted_families, vec!["shadowsocks".to_string()]);

        put_signed_file(&ctx, id);
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        let calls = mock.bind_calls.lock().unwrap();
        assert_eq!(calls.len(), 2);
        assert_eq!(
            identity_of(&calls[1])["ss_server_key_sha256"],
            crate::relay_identity::ss_server_key_digest("bW9jay1ib3gtaXBzay0xNg==")
        );
    }

    /// "Cannot say" and "could not be reached" are different answers.
    /// The first falls back. The second must NOT: a pack quietly signed
    /// from an older source is one route short and nothing says so.
    #[test]
    fn a_relay_that_cannot_be_reached_fails_the_sign_instead_of_falling_back() {
        let mut rec: serde_json::Value = serde_json::from_str(&vultr_shaped_record()).unwrap();
        rec["reality_public_key"] = "rk".into();
        rec["tls_cert_sha256"] = "tp".into();
        let (ctx, _dir, mock, id) = relay_with_record(&rec.to_string());
        *mock.relay_identity_error.lock().unwrap() = Some(
            "relay-identity: E_HELPER_IP_STALE: the relay answers people but not on its management port: \
             dial tcp 203.0.113.10:42424: i/o timeout"
                .into(),
        );

        let err = sign(&ctx, id).unwrap_err();
        // The helper says the relay answers people: the code the UI
        // answers by re-detecting the publisher's address and retrying.
        assert!(format!("{err:?}").contains(E_HELPER_IP_STALE), "{err:?}");
        assert!(mock.bind_calls.lock().unwrap().is_empty(), "it signed anyway");
        assert!(ctx.db.get(id).unwrap().signed_sbp_sha256.is_none());

        // A bare timeout (F19) is the relay not answering, not a stale
        // network address; still no signing.
        *mock.relay_identity_error.lock().unwrap() =
            Some("relay-identity: mgmt: identity: dial tcp 203.0.113.10:42424: i/o timeout".into());
        let err = sign(&ctx, id).unwrap_err();
        assert!(format!("{err:?}").contains(E_RELAY_UNREACHABLE), "{err:?}");
        assert!(mock.bind_calls.lock().unwrap().is_empty(), "it signed anyway");
    }

    /// The address swap moves the address, not the relay's keys, and
    /// has 15 seconds: it reuses what the relay already said. A rebuild
    /// is a new relay and asks.
    #[test]
    fn the_address_swap_reuses_the_relays_identity_and_a_rebuild_asks_again() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        sign(&ctx, id).unwrap();
        assert_eq!(*mock.relay_identity_calls.lock().unwrap(), 1);

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut |_| {},
        )
        .unwrap();
        assert_eq!(
            *mock.relay_identity_calls.lock().unwrap(),
            1,
            "the address swap spent a round trip it has no budget for"
        );
        // …and it was still signed FROM an identity.
        assert!(mock.bind_calls.lock().unwrap().last().unwrap().relay_identity_json.is_some());

        rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L4".into(),
                reason: "region burned".into(),
                new_region: Some("hel1".into()),
                ..Default::default()
            },
            &mut |_| {},
        )
        .unwrap();
        assert_eq!(
            *mock.relay_identity_calls.lock().unwrap(),
            2,
            "a rebuilt relay has new keys and must be asked"
        );
    }

    /// An identity learned from a relay that has since been rebuilt is
    /// about a machine that no longer exists, whatever the caller is
    /// willing to reuse.
    #[test]
    fn an_identity_learned_from_a_rebuilt_relay_is_not_reused() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        sign(&ctx, id).unwrap();
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["mgmt_tls_fingerprint"] =
            "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb".into();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();

        sign_relaypack_with(
            &ctx,
            id,
            crate::phase::RELAYPACK_PHASE,
            &ctx.staging_dir,
            "pub",
            crate::relay_identity::Freshness::AllowCached,
            &mut |_| {},
        )
        .unwrap();
        assert_eq!(*mock.relay_identity_calls.lock().unwrap(), 2);
    }

    /// LC-O1. A disguise change used to end with "every file you have
    /// handed out is dead; rebuild each and deliver it by hand". The
    /// wizard now signs again from the relay's NEW identity and says
    /// what is true for this relay: with other routes and no refresh
    /// address in people's files, nobody is cut off and one route waits
    /// for a new file.
    #[test]
    fn changing_the_disguise_signs_again_and_does_not_say_everyone_needs_a_file() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        sign(&ctx, id).unwrap();

        let out = crate::relay_rotation::rotate_tls(&ctx, id).unwrap();

        assert!(out.pack_resigned, "{:?}", out.warnings);
        let calls = mock.bind_calls.lock().unwrap();
        assert_eq!(calls.len(), 2);
        assert_eq!(identity_of(&calls[1])["cover_sni"], "mirror.hetzner.com");
        drop(calls);
        assert_eq!(
            crate::relay_identity::committed(&ctx, id).unwrap().unwrap().cover_sni,
            "mirror.hetzner.com"
        );
        assert_eq!(out.needs_file, crate::relay_rotation::NeedsFile::OneRouteUntilNewFile);
        assert!(!out.refresh_note_published);
        assert!(mock.publish_freshness_calls.lock().unwrap().is_empty());
        for w in &out.warnings {
            let low = w.to_lowercase();
            assert!(
                !low.contains("every recipient") && !low.contains("everyone"),
                "a clean disguise change still warns about everyone: {w}"
            );
        }
    }

    /// A relay's REALITY key and TLS key cannot change without a
    /// rebuild, and a rebuild changes its management certificate. A
    /// relay on the SAME certificate that states a different key is
    /// therefore not followed: every reply is believed on that one pin,
    /// and following it would end in a signed pack — and a published
    /// note — telling every recipient's app to trust the new key.
    /// Neither the Sign step nor the automatic re-sign after a
    /// recipient's reply may do that.
    #[test]
    fn a_relay_that_states_new_keys_without_a_rebuild_is_refused_not_signed() {
        for which in ["reality_public_key", "tls_cert_sha256"] {
            let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
            stage_two_freshness_mirrors(&ctx, id);
            sign(&ctx, id).unwrap();
            put_signed_file(&ctx, id);
            let before = crate::relay_identity::committed(&ctx, id).unwrap().unwrap();
            let notes_before = mock.publish_freshness_calls.lock().unwrap().len();

            {
                let mut relay = mock.relay.lock().unwrap();
                match which {
                    "reality_public_key" => relay.reality_public_key = "c29tZWJvZHktZWxzZXMta2V5".into(),
                    _ => relay.tls_cert_sha256 = "c29tZWJvZHktZWxzZXMtcGlu".into(),
                }
            }

            // The relay's reply to adding a recipient (the automatic
            // path: heal_after_reply). Adding a named recipient keeps
            // the roster row and builds NO file from a pack it could
            // not make true; making the shared file says why. Twice,
            // because the refusal must not be a once-per-reply courtesy.
            let added = crate::recipient_book::recipient_provision(
                &ctx,
                id,
                &daal_recipient_addr::encode(&[0x11u8; 32]),
                "Bahar",
            )
            .unwrap();
            assert!(added.sbpx_path.is_empty(), "{which}: a file was built: {added:?}");
            for _ in 0..2 {
                let err = crate::recipient_book::produce_shared_sbp(&ctx, id)
                    .expect_err("a file was built for a relay whose keys changed in place");
                assert!(format!("{err:?}").contains(E_RELAY_KEYS_CHANGED), "{which}: {err:?}");
            }
            // The Sign step, asking the relay directly.
            let err = sign(&ctx, id).expect_err("signed the changed key");
            assert!(format!("{err:?}").contains(E_RELAY_KEYS_CHANGED), "{which}: {err:?}");
            assert!(format!("{err:?}").contains(which), "the error does not name {which}: {err:?}");

            assert_eq!(mock.bind_calls.lock().unwrap().len(), 1, "{which}: something was signed");
            assert_eq!(
                mock.publish_freshness_calls.lock().unwrap().len(),
                notes_before,
                "{which}: a refresh note was published"
            );
            assert_eq!(crate::relay_identity::committed(&ctx, id).unwrap().unwrap(), before);
        }
    }

    /// The owner's second bug: a person added after the relay's own name
    /// went into packs still got a file named "Family Relay Publisher",
    /// because every person's file is built from the relay's signed pack
    /// and that pack was signed before. When the names differ the pack
    /// is signed again first (the normal re-sign path); when they agree
    /// nothing is signed.
    #[test]
    fn a_new_persons_file_carries_the_relays_name_signing_again_only_when_it_differs() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        sign(&ctx, id).unwrap();
        let pack = crate::freshness::default_signed_pack_path(&ctx, id);
        // A pack signed before the relay's name went into it.
        std::fs::write(
            &pack,
            crate::cli_bridge::mock_signed_pack_bytes(
                crate::cli_bridge::SIGNER_DEFAULT_PUBLISHER_NAME,
            ),
        )
        .unwrap();
        *mock.bind_writes_pack.lock().unwrap() = true;
        // Someone already on the relay, so the relay's first-person
        // changes (its shadowsocks key) are behind us and only the name
        // is left to differ.
        crate::recipient_book::recipient_provision(
            &ctx,
            id,
            &daal_recipient_addr::encode(&[0x33u8; 32]),
            "Ava",
        )
        .unwrap();
        assert_eq!(
            crate::relay_identity::signed_publisher_name(&pack).as_deref(),
            Some("Family Relay Publisher")
        );
        ctx.db.set_nickname(id, "  Sony's relay ").unwrap();
        let signed_before = mock.bind_calls.lock().unwrap().len();

        let added = crate::recipient_book::recipient_provision(
            &ctx,
            id,
            &daal_recipient_addr::encode(&[0x11u8; 32]),
            "Bahar",
        )
        .unwrap();

        {
            let calls = mock.bind_calls.lock().unwrap();
            assert_eq!(calls.len(), signed_before + 1, "the pack was not signed again");
            assert_eq!(calls.last().unwrap().publisher_name, "Sony's relay");
        }
        assert_eq!(
            crate::relay_identity::signed_publisher_name(&pack).as_deref(),
            Some("Sony's relay")
        );
        // The person's file was built, from the renamed pack.
        assert!(!added.sbpx_path.is_empty(), "{added:?}");
        let packed = mock.users_pack_sbpx_calls.lock().unwrap();
        assert_eq!(packed.last().unwrap().in_sbp_path, pack);
        drop(packed);

        // The next person: the names agree, nothing is signed.
        crate::recipient_book::recipient_provision(
            &ctx,
            id,
            &daal_recipient_addr::encode(&[0x22u8; 32]),
            "Dara",
        )
        .unwrap();
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        assert_eq!(mock.bind_calls.lock().unwrap().len(), signed_before + 1);

        // A relay renamed later: its next file is signed under the new name.
        ctx.db.set_nickname(id, "Mum's relay").unwrap();
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        {
            let calls = mock.bind_calls.lock().unwrap();
            assert_eq!(calls.len(), signed_before + 2);
            assert_eq!(calls.last().unwrap().publisher_name, "Mum's relay");
        }

        // A relay without a name has nothing to compare: never signed for it.
        ctx.db.set_nickname(id, "").unwrap();
        crate::recipient_book::produce_shared_sbp(&ctx, id).unwrap();
        assert_eq!(mock.bind_calls.lock().unwrap().len(), signed_before + 2);
    }

    /// The other side of the rule above: a REBUILT relay has new keys
    /// and a new management certificate (provisioning writes it into
    /// the record), and its new keys are exactly what must be signed.
    #[test]
    fn a_rebuilt_relay_is_signed_with_its_new_keys() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        sign(&ctx, id).unwrap();
        put_signed_file(&ctx, id);

        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["mgmt_tls_fingerprint"] =
            "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb".into();
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        mock.relay.lock().unwrap().reality_public_key = "dGhlLXJlYnVpbHQtcmVsYXlzLWtleQ==".into();

        sign(&ctx, id).expect("a rebuilt relay must be signable");
        let calls = mock.bind_calls.lock().unwrap();
        assert_eq!(calls.len(), 2);
        assert_eq!(
            identity_of(&calls[1])["reality_public_key"],
            "dGhlLXJlYnVpbHQtcmVsYXlzLWtleQ=="
        );
    }

    /// The same change on a relay whose files carry refresh addresses:
    /// the note goes out, and nobody needs a new file.
    #[test]
    fn changing_the_disguise_republishes_so_phones_heal_by_themselves() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        stage_two_freshness_mirrors(&ctx, id);
        sign(&ctx, id).unwrap();
        assert!(!crate::freshness::status(&ctx, id).unwrap().mirrors_in_pack.is_empty());

        let out = crate::relay_rotation::rotate_tls(&ctx, id).unwrap();

        assert!(out.pack_resigned && out.refresh_note_published, "{:?}", out.warnings);
        assert_eq!(mock.publish_freshness_calls.lock().unwrap().len(), 1);
        assert_eq!(out.needs_file, crate::relay_rotation::NeedsFile::NobodyHealsItself);
        assert!(out.warnings.is_empty(), "{:?}", out.warnings);
    }

    /// The disguise changed and the re-sign failed. The rotation is
    /// still reported as the success it was — the relay HAS moved — and
    /// the summary does not claim a healing that did not happen.
    #[test]
    fn a_disguise_change_whose_resign_fails_says_so_and_claims_no_healing() {
        let (ctx, _dir, mock, id) = relay_with_record(&vultr_shaped_record());
        stage_two_freshness_mirrors(&ctx, id);
        sign(&ctx, id).unwrap();
        *mock.bind_error.lock().unwrap() = Some("bind-and-sign: disk full".into());

        let out = crate::relay_rotation::rotate_tls(&ctx, id).unwrap();

        assert!(!out.pack_resigned && !out.refresh_note_published);
        assert_eq!(out.cover_sni, "mirror.hetzner.com");
        assert_eq!(out.needs_file, crate::relay_rotation::NeedsFile::OneRouteUntilNewFile);
        assert!(out.warnings.iter().any(|w| w.contains("signing the relay's file again failed")));
        assert!(mock.publish_freshness_calls.lock().unwrap().is_empty());
    }

    #[test]
    fn who_needs_a_file_after_a_disguise_change() {
        use crate::relay_rotation::{who_needs_a_file as who, NeedsFile::*};
        // The cover host did not move, or no route uses it: nothing in
        // anybody's file changed.
        assert_eq!(who(false, true, true, false), Nobody);
        assert_eq!(who(true, false, true, false), Nobody);
        // It moved and files can learn about it.
        assert_eq!(who(true, true, true, true), NobodyHealsItself);
        assert_eq!(who(true, true, false, true), NobodyHealsItselfOfflineMeanwhile);
        // It moved and files cannot learn about it.
        assert_eq!(who(true, true, true, false), OneRouteUntilNewFile);
        // "Everyone" is true in exactly one cell.
        assert_eq!(who(true, true, false, false), Everyone);
    }

    // ---------------------------------------------------------------
    // Lane 2G: the old address of a move is given back only when the
    // update naming the new one is confirmed out (design-2G). The tests
    // marked CUT are paths where a mistake cuts people off.
    // ---------------------------------------------------------------

    /// `note-gittag publish` fails with this answer; `sign-freshness`
    /// goes through. Returns every argument list seen.
    fn note_helper_answer(
        mock: &MockRunner,
        rc: i32,
        answer: serde_json::Value,
    ) -> Arc<std::sync::Mutex<Vec<Vec<String>>>> {
        let seen = note_helper(mock, None, None);
        let inner = mock.addon_reply.lock().unwrap().take().unwrap();
        let inner = std::sync::Mutex::new(inner);
        *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| {
            if args.first().map(String::as_str) == Some("note-gittag")
                && args.get(1).map(String::as_str) == Some("publish")
            {
                let _ = (inner.lock().unwrap())(args, stdin);
                return Err(crate::cli_bridge::BridgeError::SubprocessFailed {
                    rc,
                    stderr: format!("{answer}\n"),
                });
            }
            (inner.lock().unwrap())(args, stdin)
        }));
        seen
    }

    fn kept_of(ctx: &WizardCtx, id: i64) -> Vec<(String, String, String)> {
        ctx.db
            .kept_addresses(id)
            .unwrap()
            .into_iter()
            .map(|k| (k.kept, k.ip, k.fip_id))
            .collect()
    }

    fn kept(why: &str) -> Vec<(String, String, String)> {
        vec![(why.to_string(), "203.0.113.5".to_string(), "fip-old".to_string())]
    }

    /// CUT (tests 1, 2). A relay whose only way to tell people is its
    /// GitHub note: the note write fails. With `tag_tried` true (the
    /// answer may be lost) and with `tag_tried` false (surely not
    /// written) the move stands and the old address is KEPT: no release,
    /// a kept entry, and the result says so.
    #[test]
    fn an_l3_whose_note_is_not_confirmed_keeps_the_old_address() {
        for (tried, outcome, why) in [
            (true, "unconfirmed", "note_unconfirmed"),
            (false, "not_written", "note_not_written"),
        ] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = note_helper_answer(
                &mock,
                1,
                serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":tried}),
            );
            let id = signed_note_relay(&ctx, &mock);
            gh_key(&ctx);
            let out = l3(&ctx, "fip-new").unwrap_or_else(|e| panic!("{tried}: {e}"));
            assert_eq!(out.note_outcome, outcome);
            assert!(
                mock.release_fip_calls.lock().unwrap().is_empty(),
                "tag_tried={tried}: the old address was given back while nobody was told"
            );
            assert_eq!(kept_of(&ctx, id), kept("not_told"));
            assert_eq!(out.prior_address_kept.as_deref(), Some("203.0.113.5"));
            assert_eq!(out.prior_address_kept_why, why);
            assert_eq!(ctx.db.list_signed_sbps_history(id).unwrap().len(), 1);
            // The card lists it, not yet safe, waiting on GitHub.
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert_eq!(card.len(), 1);
            assert!(!card[0].safe_to_release);
            assert_eq!(card[0].wait_on, "github");
            // The history row says the old pack's address may be gone.
            let h = ctx.db.list_signed_sbps_history(id).unwrap();
            assert!(!h[0].prior_pack_still_serves);
            assert!(h[0].prior_pack_dead_reason.contains("kept for a while"), "{}", h[0].prior_pack_dead_reason);
        }
    }

    /// Test 3. The note went out: the old address is given back after
    /// the commit, as before, and nothing is kept.
    #[test]
    fn an_l3_whose_note_was_written_gives_the_old_address_back() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "written");
        assert_eq!(mock.release_fip_calls.lock().unwrap().clone(), vec!["fip-old 203.0.113.5".to_string()]);
        assert!(kept_of(&ctx, id).is_empty());
        assert_eq!(out.prior_address_kept, None);
        assert_eq!(out.prior_address_kept_why, "");
        // The row now says which pack the note carried.
        let d = crate::addon_notes::ready_gittag_detail(&ctx, id).unwrap();
        let row = ctx.db.get(id).unwrap();
        assert_eq!(Some(d.carried_pack_sha.clone()), row.signed_sbp_sha256);
    }

    /// A relay with refresh addresses only, on fip-old, signed once as
    /// `rp-first` (so its files name the two refresh addresses, review
    /// G-3); the next signing answers `rp-rotated`.
    fn mirror_relay(ctx: &WizardCtx, mock: &MockRunner) -> i64 {
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-old", "203.0.113.5");
        stage_two_freshness_mirrors(ctx, id);
        sign_first(ctx, mock, id);
        id
    }

    /// Sign the relay once as `rp-first`; the next signing answers
    /// `rp-rotated`.
    fn sign_first(ctx: &WizardCtx, mock: &MockRunner, id: i64) {
        let base = mock.bind_result.lock().unwrap().clone().unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-first".into(),
            ..base.clone()
        });
        sign_relaypack(ctx, id, crate::phase::RELAYPACK_PHASE, &ctx.staging_dir, "", &mut |_| {}).unwrap();
        *mock.bind_result.lock().unwrap() = Some(BindResult {
            relay_pack_id: "rp-rotated".into(),
            ..base
        });
    }

    /// CUT (tests 4, 6). Refresh addresses only, none took the document,
    /// and each may hold it: sent with no answer, or a row from an older
    /// helper with no `sent` member. The move stands with a warning (it
    /// was undone before this wave) and the old address is kept.
    #[test]
    fn an_l3_whose_mirrors_may_hold_the_update_stands_and_keeps_the_old_address() {
        for stage in [(Some(true), Some(false)), (None, None)] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            // A helper that can look and finds no file (review REV-4: the
            // default fake has no `pack-look`, which reads `none`).
            let _look = look_helper(&ctx, &mock, id);
            mock.publish_freshness_fail.lock().unwrap().extend(["r2".to_string(), "ghpages".to_string()]);
            *mock.publish_freshness_fail_stage.lock().unwrap() = stage;
            let out = l3(&ctx, "fip-new").unwrap_or_else(|e| panic!("{stage:?}: {e}"));
            let released = mock.release_fip_calls.lock().unwrap().clone();
            assert!(released.is_empty(), "{stage:?}: {released:?}");
            assert_eq!(kept_of(&ctx, id), kept("not_told"), "{stage:?}");
            assert_eq!(out.prior_address_kept_why, "pack_not_seen");
            assert!(codes(&out).iter().any(|(c, _)| c == "mirrors_short"), "{:?}", out.warnings);
            let card = kept_address_summaries(&ctx, id).unwrap();
            // R2 and Pages confirm only with the pack seen at the
            // download address (D-P4): the first step is the file.
            assert_eq!(card[0].wait_on, "pack");
            assert!(!card[0].safe_to_release);
        }
    }

    /// Test 5. Refresh addresses only, and no mirror can hold the
    /// document: never sent, or sent and refused. The move is undone
    /// and the NEW address given back; the old one is never touched.
    #[test]
    fn an_l3_no_mirror_can_hold_is_undone() {
        for stage in [(Some(false), Some(false)), (Some(true), Some(true))] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            mock.publish_freshness_fail.lock().unwrap().extend(["r2".to_string(), "ghpages".to_string()]);
            *mock.publish_freshness_fail_stage.lock().unwrap() = stage;
            let err = l3(&ctx, "fip-new").expect_err("nothing can have left: undone");
            assert!(err.to_string().starts_with("E_ADDRESS_MOVE_UNDONE: mirrors_short - -: "), "{err}");
            let released = mock.release_fip_calls.lock().unwrap().clone();
            assert_eq!(released.len(), 1, "{released:?}");
            assert!(released[0].starts_with("fip-new "), "{released:?}");
            assert!(kept_of(&ctx, id).is_empty());
        }
    }

    /// CUT (test 7). The upload helper killed by a signal (status -1, no
    /// result) may have sent to every mirror: the move stands and the
    /// old address is kept. Exit 1 with no result failed before any
    /// upload: undone, as before.
    #[test]
    fn a_killed_upload_keeps_the_move_and_an_exit_without_result_undoes_it() {
        for rc in [-1, 1] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            // A helper that can look and finds no file (review REV-4: the
            // default fake has no `pack-look`, which reads `none`).
            let _look = look_helper(&ctx, &mock, id);
            *mock.publish_freshness_error.lock().unwrap() = Some((rc, String::new()));
            let out = l3(&ctx, "fip-new");
            let released = mock.release_fip_calls.lock().unwrap().clone();
            if rc < 0 {
                let out = out.unwrap_or_else(|e| panic!("killed: {e}"));
                assert!(released.is_empty(), "{released:?}");
                assert_eq!(kept_of(&ctx, id), kept("not_told"));
                assert_eq!(out.prior_address_kept_why, "pack_not_seen");
            } else {
                let err = out.expect_err("exit 1 with no result sent nothing");
                assert!(err.to_string().starts_with(E_ADDRESS_MOVE_UNDONE), "{err}");
                assert!(released[0].starts_with("fip-new "), "{released:?}");
                assert!(kept_of(&ctx, id).is_empty());
            }
        }
    }

    /// Test 12. Safe to give back only when the update for the CURRENT
    /// pack is out: a note row naming another pack, or one with no
    /// `carried_pack_sha` (an older build), is not; a mirror that took
    /// a document after the pack was signed is.
    #[test]
    fn update_confirmed_out_needs_the_current_pack() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        let _ = mock;
        let sha = "c".repeat(64);
        ctx.db.record_signed_sbp(id, &sha, "rp-c", 1_700_000_100).unwrap();
        assert!(!update_confirmed_out(&ctx, id, None));
        note_switch_on(&ctx, id);
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        let set = |v: serde_json::Value| crate::addons::set_detail(&ctx, row.id, &v).unwrap();
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true}));
        assert!(!update_confirmed_out(&ctx, id, None), "a row of an older build");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":"d".repeat(64)}));
        assert!(!update_confirmed_out(&ctx, id, None), "another pack");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha.to_uppercase(),"last_error":"network"}));
        assert!(!update_confirmed_out(&ctx, id, None), "the last write failed");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha.to_uppercase()}));
        assert!(!update_confirmed_out(&ctx, id, None), "a row from before carried_pack_inside (D-B)");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha.to_uppercase(),"carried_pack_inside":false}));
        assert!(!update_confirmed_out(&ctx, id, None), "a note that only names the pack address (D-B)");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha.to_uppercase(),"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert!(update_confirmed_out(&ctx, id, None));
        // Review GB-6: phones find a note in its own week or the next.
        let week = crate::addon_notes::epoch_at((ctx.clock)());
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":week - 1}));
        assert!(update_confirmed_out(&ctx, id, None), "last week's note");
        set(serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":week - 2}));
        assert!(!update_confirmed_out(&ctx, id, None), "a note two weeks old: no phone finds it");

        // The refresh rule, on a relay with no switch: the Google
        // channel, which brings the pack (D-B).
        let (id2, _, ep) = card_relay(&ctx, "not_told", &[]);
        ctx.db
            .set_freshness_mirrors_in_pack(id2, &serde_json::json!([format!("appsscript={GOOGLE_URL}")]).to_string())
            .unwrap();
        google_took(&ctx, id2, ep, 1_700_000_099, true);
        assert!(!update_confirmed_out(&ctx, id2, None), "took a document before the pack was signed");
        google_took(&ctx, id2, ep, 1_700_000_100, true);
        assert!(update_confirmed_out(&ctx, id2, None));
    }

    /// A relay on fip-new with old address 203.0.113.5 (fip-old) kept.
    fn relay_with_kept(ctx: &WizardCtx, why: &str) -> i64 {
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-new", "198.51.100.8");
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: why.into(),
                    ip: "203.0.113.5".into(),
                    fip_id: "fip-old".into(),
                    at: 1,
                    ..Default::default()
                },
            )
            .unwrap();
        id
    }

    /// Wave 9, lane A self-heal: a kept entry for the very floating IP the
    /// relay uses (its standby or the address it is on, by id; by address
    /// only where an id is missing) is never shown as an unused address
    /// that costs money. Hidden on read, not deleted (no relay lock on
    /// this path). The same address under ANOTHER id is a separate,
    /// billed floating IP and stays shown (wave 9 review A-IP-ONLY).
    #[test]
    fn kept_summaries_hide_addresses_the_relay_uses() {
        // relay_with_kept: the relay is on fip-new/198.51.100.8 and keeps
        // fip-old/203.0.113.5. (standby, current, shown)
        type Case = (Option<(&'static str, &'static str)>, Option<(&'static str, &'static str)>, bool);
        let cases: [Case; 6] = [
            (Some(("fip-old", "192.0.2.77")), None, false),
            (Some(("", "203.0.113.5")), None, false),
            (None, Some(("fip-old", "203.0.113.5")), false),
            (Some(("fip-other", "203.0.113.5")), None, true),
            (None, Some(("fip-new", "203.0.113.5")), true),
            (Some(("fip-sb", "192.0.2.77")), None, true),
        ];
        for (standby, current, shown) in cases {
            let (ctx, _dir, _mock) = l3_ctx();
            let id = relay_with_kept(&ctx, "leaked_new");
            if let Some((fip, ip)) = standby {
                set_standby(&ctx, id, fip, ip);
            }
            if let Some((fip, ip)) = current {
                put_on_floating_ip(&ctx, id, fip, ip);
            }
            let rows = kept_address_summaries(&ctx, id).unwrap();
            assert_eq!(rows.len(), usize::from(shown), "{standby:?} {current:?}: {rows:?}");
            assert_eq!(ctx.db.kept_addresses(id).unwrap().len(), 1, "hidden, never deleted");
        }
    }

    /// KEPT-ID-CHECK: the hosting company names another address for the
    /// stored id (E_ADDRESS_MISMATCH). Nothing changed; the entry stays
    /// listed (it may cost money), marked, and a second press does not
    /// call the helper again to fail the same way.
    #[test]
    fn release_kept_address_mismatch_stops_the_endless_retry() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        *mock.release_fip_fail.lock().unwrap() = Some((
            2,
            "E_ADDRESS_MISMATCH: floating IP fip-old has a different address at the provider than the one given; nothing was changed\n".into(),
        ));
        let r = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap();
        assert_eq!(r.code, "address_mismatch");
        assert!(r.error.contains("E_ADDRESS_MISMATCH"), "{}", r.error);
        assert_eq!(r.still_billing, vec!["203.0.113.5".to_string()]);
        let stored = ctx.db.kept_addresses(id).unwrap();
        assert_eq!(stored.len(), 1);
        assert!(stored[0].mismatch && !stored[0].failed, "{stored:?}");
        assert_eq!((stored[0].fip_id.as_str(), stored[0].ip.as_str()), ("fip-old", "203.0.113.5"));
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].mismatch);
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);
        // Again: the same answer, no second helper call.
        *mock.release_fip_fail.lock().unwrap() = None;
        let r = release_kept_address(&ctx, id, "203.0.113.5", true).unwrap();
        assert_eq!(r.code, "address_mismatch");
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);
    }

    /// CUT (test 13). The give-back from the card.
    #[test]
    fn release_kept_address_follows_the_rule() {
        // Not safe, not confirmed: refused with no helper call.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "not_told");
        note_switch_on(&ctx, id);
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(kept_of(&ctx, id).len(), 1);
        // An address it does not keep.
        assert!(matches!(
            release_kept_address(&ctx, id, "203.0.113.99", true),
            Err(WizardError::Validation(_))
        ));
        // Anyway: one call with the stored pair; the entry goes.
        let r = release_kept_address(&ctx, id, "203.0.113.5", true).unwrap();
        assert_eq!(r.code, "released");
        assert_eq!(mock.release_fip_calls.lock().unwrap().clone(), vec!["fip-old 203.0.113.5".to_string()]);
        assert!(kept_of(&ctx, id).is_empty());
        assert!(r.still_billing.is_empty());

        // Safe (leaked_new): no `anyway` needed.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);
        assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "released");
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);

        // Safe because the note for the current pack is out.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "not_told");
        let sha = "c".repeat(64);
        ctx.db.record_signed_sbp(id, &sha, "rp-c", 1_700_000_000).unwrap();
        note_switch_on(&ctx, id);
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        crate::addons::set_detail(
            &ctx,
            row.id,
            &serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}),
        )
        .unwrap();
        assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "released");
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), 1);

        // The entry names the relay's current address or its standby:
        // removed, `in_use`, NO helper call.
        for case in ["current_ip", "current_id", "standby_id", "standby_ip"] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = relay_with_kept(&ctx, "not_told");
            let mut rec: serde_json::Value =
                serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
            match case {
                "current_ip" => rec["public_ip"] = "203.0.113.5".into(),
                "current_id" => rec["floating_ip_id"] = "fip-old".into(),
                "standby_id" => rec["standby"] = serde_json::json!({"floating_ip_id":"fip-old","ip":"192.0.2.1"}),
                _ => rec["standby"] = serde_json::json!({"floating_ip_id":"fip-sb","ip":"203.0.113.5"}),
            }
            ctx.db.update_record_json(id, &rec.to_string()).unwrap();
            let r = release_kept_address(&ctx, id, "203.0.113.5", true).unwrap();
            assert_eq!(r.code, "in_use", "{case}");
            assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "{case}");
            assert!(kept_of(&ctx, id).is_empty(), "{case}");
        }

        // The helper refuses with E_ADDRESS_IN_USE: removed, in_use.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        *mock.release_fip_fail.lock().unwrap() =
            Some((2, "E_ADDRESS_IN_USE: that address is the relay's current address; nothing was changed\n".into()));
        assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "in_use");
        assert!(kept_of(&ctx, id).is_empty());

        // Any other failure: the entry stays with its reason, marked
        // failed (review G-10). The helper may have failed before the
        // relay was told anything, so people may still be on it: a later
        // give-back still needs the sheet until the update is out.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "not_told");
        *mock.release_fip_fail.lock().unwrap() = Some((1, "floating-ip release: unbind: timeout\n".into()));
        let r = release_kept_address(&ctx, id, "203.0.113.5", true).unwrap();
        assert_eq!(r.code, "release_failed");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert!(ctx.db.kept_addresses(id).unwrap()[0].failed);
        assert_eq!(r.still_billing, vec!["203.0.113.5".to_string()]);
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert!(card[0].failed);
        assert!(!card[0].safe_to_release, "a failed give-back is not a reason to call it safe");
        *mock.release_fip_fail.lock().unwrap() = None;
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        // An entry an older build wrote as release_failed stays safe.
        let (ctx, _dir, _mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "release_failed");
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);

        // Exit 3: the relay is too old; the entry is unchanged.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        *mock.release_fip_fail.lock().unwrap() = Some((3, "relay too old\n".into()));
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_RELAY_TOO_OLD), "{e}");
        assert_eq!(kept_of(&ctx, id).len(), 1);

        // The left-reserved warning: detached_only, the entry goes.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        mock.release_fip_warnings
            .lock()
            .unwrap()
            .push("floating IP fip-old was detached but left reserved (daal-deploy did not create it) — it is still on your account and still billing".into());
        assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "detached_only");
        assert!(kept_of(&ctx, id).is_empty());

        // An answer record that names another current address is not
        // stored: this verb never moves the relay's address.
        let (ctx, _dir, mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "leaked_new");
        let before = ctx.db.get(id).unwrap().operator_record_json;
        let mut other: serde_json::Value = serde_json::from_str(&before).unwrap();
        other["public_ip"] = "192.0.2.77".into();
        *mock.release_fip_record.lock().unwrap() = Some(other.to_string());
        release_kept_address(&ctx, id, "203.0.113.5", false).unwrap();
        assert_eq!(ctx.db.get(id).unwrap().operator_record_json, before);
    }

    /// CUT (test 14). A second move while an address is kept: the kept
    /// address is in no release call; a fourth address held refuses the
    /// move before the hosting company is touched, and so does a move
    /// onto a kept id.
    #[test]
    fn a_second_l3_never_touches_a_kept_address() {
        // Nothing confirmed for the second move either: both are kept.
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = note_helper_answer(
            &mock,
            1,
            serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":true}),
        );
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        l3(&ctx, "fip-new").unwrap();
        // Confirmed this time: only the address it moved off goes.
        let _seen = sign_freshness_helper(&mock);
        l3(&ctx, "fip-third").unwrap();
        let released = mock.release_fip_calls.lock().unwrap().clone();
        assert!(released.iter().all(|r| !r.starts_with("fip-old ")), "{released:?}");
        assert_eq!(released.len(), 1, "{released:?}");
        assert!(released[0].starts_with("fip-new "), "{released:?}");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));

        // Onto a kept id: refused, no assign.
        let assigns = mock.assign_fip_calls.lock().unwrap().len();
        let e = l3(&ctx, "fip-old").unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_IS_KEPT), "{e}");
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), assigns);

        // Four held (current + standby + two kept): refused, no assign.
        let mut rec: serde_json::Value =
            serde_json::from_str(&ctx.db.get(id).unwrap().operator_record_json).unwrap();
        rec["standby"] = serde_json::json!({"floating_ip_id":"fip-sb","ip":"192.0.2.1"});
        ctx.db.update_record_json(id, &rec.to_string()).unwrap();
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress { kept: "not_told".into(), ip: "192.0.2.9".into(), fip_id: "fip-9".into(), at: 1, ..Default::default() },
            )
            .unwrap();
        let e = l3(&ctx, "fip-fourth").unwrap_err();
        assert!(e.to_string().starts_with(E_RELAY_ADDRESSES_FULL), "{e}");
        assert_eq!(mock.assign_fip_calls.lock().unwrap().len(), assigns);
    }

    /// CUT (test 16). The undo cannot put the record back, or cannot put
    /// the signed state back: NOTHING is given back, the move stands,
    /// the error says not recorded with `not_tried not_tried`, and the
    /// old address is kept as `undo_failed`.
    #[test]
    fn an_undo_that_cannot_put_things_back_gives_nothing_back() {
        for case in ["record", "signed_state"] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = sign_freshness_helper(&mock);
            // The key first, and one publish: the note for the OLD pack is
            // out before the move, as on a real relay (review G-1).
            gh_key(&ctx);
            let id = signed_note_relay(&ctx, &mock);
            crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
            let old_sha = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap();
            let d = crate::addon_notes::ready_gittag_detail(&ctx, id).unwrap();
            assert!(d.carried_pack_sha.eq_ignore_ascii_case(&old_sha), "the note for the old pack is out");
            TEST_L3_OVER_BUDGET.with(|c| c.set(true));
            if case == "record" {
                TEST_FAIL_RECORD_RESTORE.with(|c| c.set(true));
            } else {
                // A file of the signed state that cannot be put back:
                // the note document path is a directory.
                let p = crate::freshness::note_document_path(&ctx, id);
                let _ = std::fs::remove_file(&p);
                std::fs::create_dir_all(p.join("x")).unwrap();
            }
            let err = l3(&ctx, "fip-new").expect_err("over budget");
            TEST_L3_OVER_BUDGET.with(|c| c.set(false));
            TEST_FAIL_RECORD_RESTORE.with(|c| c.set(false));
            let s = err.to_string();
            assert!(
                s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 not_tried not_tried: "),
                "{case}: {s}"
            );
            assert!(
                mock.release_fip_calls.lock().unwrap().is_empty(),
                "{case}: an address was given back while the stored state still names it"
            );
            assert_eq!(kept_of(&ctx, id), kept("undo_failed"), "{case}");
            // The stored record names the address that stands.
            assert!(ctx.db.get(id).unwrap().operator_record_json.contains("fip-new"), "{case}");
            // CUT (review G-1). The note that is out names only the old
            // address, so the old address is never called safe, and the
            // plain give-back is refused.
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert!(!card[0].safe_to_release, "{case}: called safe while every file names only it");
            let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
            assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{case}: {e}");
            assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "{case}");
        }
    }

    /// Review G-1, second half: a later move that records its history
    /// row turns an `undo_failed` entry into `not_told`, so it can become
    /// safe once that move's update is out.
    #[test]
    fn a_later_move_lets_an_undo_failed_address_become_safe() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: "undo_failed".into(),
                    ip: "192.0.2.44".into(),
                    fip_id: "fip-older".into(),
                    at: 1,
                    ..Default::default()
                },
            )
            .unwrap();
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "written");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!(card.len(), 1, "{card:?}");
        assert_eq!((card[0].kept.as_str(), card[0].fip_id.as_str()), ("not_told", "fip-older"));
        assert!(card[0].safe_to_release);
    }

    /// CUT (review G-6). The old address is on the card from the moment
    /// the record names the new one, so an app killed in the middle of
    /// the move leaves it listed; it goes once it was given back.
    #[test]
    fn the_old_address_is_listed_while_the_move_runs() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        let during = Arc::new(std::sync::Mutex::new(Vec::<Vec<(String, String, String)>>::new()));
        let d2 = during.clone();
        let db = ctx.db.clone();
        let inner = std::sync::Mutex::new(mock.addon_reply.lock().unwrap().take().unwrap());
        *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| {
            if args.first().map(String::as_str) == Some("sign-freshness") {
                let k = db.kept_addresses(1).unwrap().into_iter().map(|k| (k.kept, k.ip, k.fip_id)).collect();
                d2.lock().unwrap().push(k);
            }
            (inner.lock().unwrap())(args, stdin)
        }));
        l3(&ctx, "fip-new").unwrap();
        let seen = during.lock().unwrap().clone();
        assert!(!seen.is_empty(), "the publish ran");
        // Listed as `undo_failed` until the history row: never safe
        // while the row still carries the old pack (review RR-1).
        assert_eq!(seen[0], kept("undo_failed"), "not listed while the move ran");
        assert_eq!(mock.release_fip_calls.lock().unwrap().clone(), vec!["fip-old 203.0.113.5".to_string()]);
        assert!(kept_of(&ctx, id).is_empty(), "given back: off the card");

        // The give-back after the commit fails: the entry stays.
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        *mock.release_fip_error.lock().unwrap() = Some("floating-ip release: relay did not answer".into());
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(codes(&out).iter().any(|(c, _)| c == "prior_address_not_released"), "{:?}", out.warnings);
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
    }

    /// Review RR-1. An app killed right after the record moved to the
    /// new address, before the re-sign: the row and the note (or the
    /// refresh addresses) still carry the old pack, which names only the
    /// old address. The listed entry must not read as safe, and the
    /// plain give-back must refuse with no helper call.
    #[test]
    fn the_old_address_is_not_safe_before_the_resign() {
        for refresh_only in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = sign_freshness_helper(&mock);
            let id = if refresh_only {
                // The Google channel: R2 and Pages never confirm (D-B).
                google_relay(&ctx, &mock, false)
            } else {
                let id = signed_note_relay(&ctx, &mock);
                gh_key(&ctx);
                id
            };
            // The update for the old pack is out where phones look: the
            // note carries it, or the refresh addresses took it.
            let row = ctx.db.get(id).unwrap();
            let sha = row.signed_sbp_sha256.clone().unwrap();
            if refresh_only {
                // At the signing, which is the clock: an upload time in the
                // future does not count as taken (S-1).
                let at = row.signed_sbp_at_unix.unwrap();
                for e in ctx.db.list_freshness_endpoints(id).unwrap() {
                    google_took(&ctx, id, e.id, at, true);
                }
            } else {
                let sw = crate::addon_notes::note_switch(&ctx, id).unwrap();
                let mut d = sw.detail.clone();
                d["carried_document"] = serde_json::json!(true);
                d["carried_pack_sha"] = serde_json::json!(sha);
                d["carried_pack_inside"] = serde_json::json!(true);
                d["epoch"] = serde_json::json!(crate::addon_notes::epoch_at((ctx.clock)()));
                crate::addons::set_detail(&ctx, sw.id, &d).unwrap();
            }
            assert!(update_confirmed_out(&ctx, id, None), "refresh_only={refresh_only}: the old pack is out");
            let checked = std::cell::Cell::new(false);
            let ctx_ref = &ctx;
            let mock_ref = &mock;
            rotate_execute(
                ctx_ref,
                id,
                RotateExecuteInput {
                    level: "L3".into(),
                    reason: "ip burned".into(),
                    new_floating_ip_id: Some("fip-new".into()),
                    ..Default::default()
                },
                &mut |ev| {
                    if ev.step != "rotate_bind_start" || checked.get() {
                        return;
                    }
                    checked.set(true);
                    let files = ctx_ref.db.kept_addresses(id).unwrap()[0].files_mirrors.clone();
                    assert!(
                        update_confirmed_out(ctx_ref, id, files.as_deref()),
                        "refresh_only={refresh_only}: the row still carries the old pack, and it reads as out"
                    );
                    let card = kept_address_summaries(ctx_ref, id).unwrap();
                    assert_eq!(card.len(), 1, "refresh_only={refresh_only}");
                    assert_eq!(card[0].ip, "203.0.113.5");
                    assert!(!card[0].safe_to_release, "refresh_only={refresh_only}: called safe before the re-sign");
                    let e = release_kept_address(ctx_ref, id, "203.0.113.5", false).unwrap_err();
                    assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "refresh_only={refresh_only}: {e}");
                    assert!(mock_ref.release_fip_calls.lock().unwrap().is_empty());
                },
            )
            .unwrap_or_else(|e| panic!("refresh_only={refresh_only}: {e}"));
            assert!(checked.get(), "the hook ran");
        }
    }

    /// CUT (review G-3). A refresh address confirms the update only when
    /// the files people hold name it. The relay's refresh address was
    /// replaced after the last signing: the new one takes the document,
    /// nobody polls it, and the old address is kept, not given back.
    /// (The Google channel since D-B: R2 and Pages never confirm.)
    #[test]
    fn a_refresh_address_in_nobodys_file_confirms_nothing() {
        const OLD: &str = "https://script.google.com/macros/s/AKfy-old/exec?k=old";
        for replaced in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = google_relay(&ctx, &mock, false);
            if replaced {
                ctx.db
                    .set_freshness_mirrors_in_pack(id, &serde_json::json!([format!("appsscript={OLD}")]).to_string())
                    .unwrap();
            }
            let out = l3(&ctx, "fip-new").unwrap_or_else(|e| panic!("replaced={replaced}: {e}"));
            let released = mock.release_fip_calls.lock().unwrap().clone();
            if !replaced {
                assert_eq!(released, vec!["fip-old 203.0.113.5".to_string()]);
                assert!(kept_of(&ctx, id).is_empty());
                continue;
            }
            assert!(released.is_empty(), "given back while nobody's file names the address that took it: {released:?}");
            assert_eq!(kept_of(&ctx, id), kept("not_told"));
            assert_eq!(out.prior_address_kept_why, "mirrors_unconfirmed");
            // The card: the new refresh addresses took the document after
            // the signing, and still nobody's file names them.
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert!(!card[0].safe_to_release);
            // No refresh address the files name is configured any more:
            // "Publish now" cannot confirm, so the card asks for new
            // files, not for a publish (review RR-2).
            assert_eq!(card[0].wait_on, "none");
            assert_eq!(ctx.db.kept_addresses(id).unwrap()[0].files_mirrors.as_deref(), Some(&[OLD.to_string()][..]));
        }
    }

    /// Review G-3, the card: an endpoint added after a kept move (no
    /// signing since) does not make the old address safe; one the files
    /// name does. An entry of an older build reads the current pack.
    #[test]
    fn the_card_counts_only_refresh_addresses_the_files_name() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[]);
        ctx.db
            .set_freshness_mirrors_in_pack(id, &serde_json::json!([format!("appsscript={GOOGLE_URL}")]).to_string())
            .unwrap();
        let other = vec!["https://script.google.com/macros/s/AKfy-old/exec?k=old".to_string()];
        google_took(&ctx, id, ep, 1_700_000_200, true);
        assert!(!update_confirmed_out(&ctx, id, Some(&other)), "an address in nobody's file");
        assert!(update_confirmed_out(&ctx, id, None), "an older entry: the current pack names it");
        assert!(!update_confirmed_out(&ctx, id, Some(&[])), "files that name no refresh address");
        assert!(update_confirmed_out(&ctx, id, Some(&[GOOGLE_URL.to_string()])));
    }

    /// Review G-8. A move that stands with no history row, on a relay
    /// whose refresh addresses were sent the update and gave no answer:
    /// the fifth word is `mirrors_unconfirmed`, not `mirrors_none`.
    #[test]
    fn a_not_recorded_move_says_a_refresh_address_may_hold_it() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        mock.publish_freshness_fail.lock().unwrap().extend(["r2".to_string(), "ghpages".to_string()]);
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(true), Some(false));
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = l3(&ctx, "fip-new").expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - mirrors_unconfirmed: "), "{s}");
        // Review RR-6: Daal does not know whether it went out.
        assert!(s.contains("The address move stands and was not undone. Daal could not confirm that the update went out. The rotation"), "{s}");
        assert!(!s.contains("No update"), "{s}");
        assert_eq!(kept_of(&ctx, id), kept("not_recorded"));
    }

    /// Test 17. The undo's give-back fails: the tail names the NEW
    /// address's id (never the address), and it is kept as `leaked_new`.
    /// An inner coded error keeps its code as the cause word.
    #[test]
    fn an_undo_that_leaks_says_the_id_and_lists_it() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        mock.publish_freshness_fail.lock().unwrap().extend(["r2".to_string(), "ghpages".to_string()]);
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(false), Some(false));
        *mock.release_fip_error.lock().unwrap() = Some("floating-ip release: relay did not answer".into());
        let err = l3(&ctx, "fip-new").unwrap_err();
        let s = err.to_string();
        assert!(s.starts_with("E_ADDRESS_MOVE_UNDONE: mirrors_short - fip-new: "), "{s}");
        assert!(!s.split(':').nth(1).unwrap().contains("198.51.100"), "{s}");
        assert_eq!(
            kept_of(&ctx, id),
            vec![("leaked_new".to_string(), "198.51.100.8".to_string(), "fip-new".to_string())]
        );

        // The left-reserved warning is not a leak.
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        mock.publish_freshness_fail.lock().unwrap().extend(["r2".to_string(), "ghpages".to_string()]);
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(false), Some(false));
        mock.release_fip_warnings.lock().unwrap().push("floating IP fip-new was detached but left reserved — still billing".into());
        let s = l3(&ctx, "fip-new").unwrap_err().to_string();
        assert!(s.starts_with("E_ADDRESS_MOVE_UNDONE: mirrors_short - -: "), "{s}");
        assert!(s.contains("left reserved"), "{s}");
        assert!(kept_of(&ctx, id).is_empty());

        // An inner coded error is the cause word (taken before the
        // unwind wraps it).
        let undone = address_move_undone(
            &L3Unwind::default(),
            coded_word(&coded(E_CUSTODY_LOCKED, "unlock")),
            None,
            WizardError::Pricing("x".into()),
        );
        assert!(undone.to_string().starts_with("E_ADDRESS_MOVE_UNDONE: E_CUSTODY_LOCKED - -: "), "{undone}");
    }

    /// Test 18. A move that stands with no history row: five words, and
    /// the previous address is listed as `not_recorded`.
    #[test]
    fn a_move_that_is_not_recorded_says_what_went_out() {
        for (gittag, want) in [
            (None, "written -"),
            (Some(serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":true})), "unconfirmed -"),
            (Some(serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":false})), "not_written -"),
        ] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = match gittag {
                Some(a) => note_helper_answer(&mock, 1, a),
                None => sign_freshness_helper(&mock),
            };
            let id = signed_note_relay(&ctx, &mock);
            gh_key(&ctx);
            TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
            let err = l3(&ctx, "fip-new").expect_err("the insert failed");
            TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
            let s = err.to_string();
            assert!(s.starts_with(&format!("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 {want}: ")), "{s}");
            assert!(mock.release_fip_calls.lock().unwrap().is_empty());
            assert_eq!(kept_of(&ctx, id), kept("not_recorded"));
        }
    }

    /// Test 19. A rebuild deletes the server the kept addresses were on:
    /// each becomes a left address the card gives back with "Try again".
    #[test]
    fn a_rebuild_turns_kept_addresses_into_left_ones() {
        let (ctx, _dir, _mock) = l3_ctx();
        let id = relay_with_kept(&ctx, "not_told");
        l4(&ctx, id).unwrap();
        assert!(kept_of(&ctx, id).is_empty());
        assert_eq!(ctx.db.unreleased_addresses(id).unwrap(), vec!["203.0.113.5".to_string()]);
    }

    /// Test 21. A locked key store stops the publish: the reason word is
    /// the code, on an undone move and on a kept move's note warning.
    #[test]
    fn a_locked_key_store_is_the_reason_word() {
        let e = coded(E_CUSTODY_LOCKED, "unlock this device's key store to continue");
        assert_eq!(publish_failure_word(&e), "e_custody_locked");
        assert_eq!(publish_failure_word(&coded(E_DEPLOY_TOO_OLD, "x")), "helper_too_old");
        assert_eq!(publish_failure_word(&WizardError::Pricing("x".into())), "sign_failed");

        // Through the rotation's publish step: the key store locks
        // between the signing and the publish.
        let (ctx, dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        stage_two_freshness_mirrors(&ctx, id);
        let lock_dir = dir.path().join("locked");
        {
            let c = crate::device_custody::FileCustody::session_passphrase(&lock_dir).unwrap();
            c.unlock(Some("correct horse")).unwrap();
            let alias = ctx.db.get(id).unwrap().publisher_priv_keystore_alias;
            c.put(&alias, &ctx.custody.get(&alias).unwrap()).unwrap();
        }
        // Opened again: a passphrase is set and the session is locked.
        let locked = WizardCtx {
            custody: Arc::new(crate::device_custody::FileCustody::session_passphrase(&lock_dir).unwrap()),
            ..ctx.clone()
        };
        let out = publish_freshness_after_rotate(&locked, id, "", true, true, &mut |_| {}).unwrap();
        assert_eq!((out.note_outcome.as_str(), out.note_reason.as_str()), ("not_signed", "e_custody_locked"));
        let sf = out.shortfall.expect("mirrors_blocked");
        assert_eq!((sf.code, sf.reason.as_str()), ("mirrors_blocked", "e_custody_locked"));
        // The GitHub row keeps its two words.
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        assert_eq!(crate::addon_notes::sign_code_of(&row), "sign_failed");
    }

    // ---------------------------------------------------------------
    // Every carrier that is on must be confirmed (D-A, 2026-12-09), and
    // only a carrier that brings the pack itself confirms (D-B).
    // ---------------------------------------------------------------

    const GOOGLE_URL: &str = "https://script.google.com/macros/s/AKfy-test/exec?k=abc";

    /// The Google update channel as a refresh address of relay `id`, with
    /// its write key.
    fn google_channel(ctx: &WizardCtx, id: i64) {
        use crate::addons::{AddonKind, AddonState};
        crate::freshness::set_appsscript_endpoint(ctx, id, GOOGLE_URL).unwrap();
        let a = crate::addons::insert(
            ctx,
            &crate::addons::NewAddon {
                operator_id: id,
                kind: Some(AddonKind::Google),
                state: Some(AddonState::Ready),
                ..Default::default()
            },
        )
        .unwrap();
        let alias = crate::addons::secret_alias(a, AddonKind::Google);
        custody_put(ctx, &alias, &[7u8; 32]).unwrap();
        crate::addons::set_secret_alias(ctx, a, &alias).unwrap();
    }

    /// A relay on fip-old whose only refresh address is the Google
    /// channel, signed once as `rp-first` (so the files people hold name
    /// it), with a GitHub note switch when `with_note`.
    fn google_relay(ctx: &WizardCtx, mock: &MockRunner, with_note: bool) -> i64 {
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(ctx);
        assert_eq!(id, 1);
        put_on_floating_ip(ctx, id, "fip-old", "203.0.113.5");
        google_channel(ctx, id);
        if with_note {
            note_switch_on(ctx, id);
        }
        sign_first(ctx, mock, id);
        assert_eq!(pack_mirror_urls(&ctx.db.get(id).unwrap().freshness_mirrors_in_pack), vec![GOOGLE_URL.to_string()]);
        id
    }

    /// D-A, test 1. The note went out with the pack, the Google channel
    /// the files name refused it: people whose file reaches only the
    /// channel are not told, so the old address is kept, and the card
    /// waits on the refresh side. "Publish now" that reaches the channel
    /// makes it safe.
    #[test]
    fn a_move_with_only_the_note_confirmed_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = google_relay(&ctx, &mock, true);
        gh_key(&ctx);
        mock.publish_freshness_fail.lock().unwrap().push("appsscript".into());
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(true), Some(true));
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "written");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back while the refresh side is not told");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "mirrors_unconfirmed");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert!(!card[0].safe_to_release);
        assert_eq!(card[0].wait_on, "refresh");
        assert!(release_kept_address(&ctx, id, "203.0.113.5", false).is_err());

        mock.publish_freshness_fail.lock().unwrap().clear();
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);
    }

    /// D-A, test 2. The converse: the Google channel took it, the note
    /// surely was not written. Kept; the card waits on GitHub.
    #[test]
    fn a_move_with_only_the_refresh_side_confirmed_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = note_helper_answer(
            &mock,
            1,
            serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":false}),
        );
        let id = google_relay(&ctx, &mock, true);
        gh_key(&ctx);
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "not_written");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back while the note is not told");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "note_not_written");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert!(!card[0].safe_to_release);
        assert_eq!(card[0].wait_on, "github");
    }

    /// D-A, test 3. Both carriers confirmed: given back, as today.
    #[test]
    fn a_move_with_both_carriers_confirmed_gives_the_old_address_back() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = google_relay(&ctx, &mock, true);
        gh_key(&ctx);
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "written");
        assert_eq!(mock.release_fip_calls.lock().unwrap().clone(), vec!["fip-old 203.0.113.5".to_string()]);
        assert!(kept_of(&ctx, id).is_empty());
        assert_eq!(out.prior_address_kept_why, "");
    }

    /// D-A, test 5, and D-B for the Google channel: no switch, the files
    /// name the channel. It took the update: given back, as today. It may
    /// hold it (no answer): kept, and "Publish now" can confirm it.
    #[test]
    fn a_google_channel_relay_with_no_switch_moves_as_before() {
        let (ctx, _dir, mock) = l3_ctx();
        let _id = google_relay(&ctx, &mock, false);
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "");
        assert_eq!(mock.release_fip_calls.lock().unwrap().clone(), vec!["fip-old 203.0.113.5".to_string()]);

        let (ctx, _dir, mock) = l3_ctx();
        let id = google_relay(&ctx, &mock, false);
        mock.publish_freshness_fail.lock().unwrap().push("appsscript".into());
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(true), Some(false));
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(out.prior_address_kept_why, "mirrors_unconfirmed");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert!(!card[0].safe_to_release);
        assert_eq!(card[0].wait_on, "refresh");
    }

    /// D-B, CUT. The note went out, but without the pack inside: its
    /// document names the pack address, where the person uploads the file
    /// by hand (here the pack file is not the signed one when the note is
    /// built, so it cannot ride). That confirms nothing: the old address is
    /// kept, and the card asks for new files.
    #[test]
    fn a_move_whose_note_only_names_the_pack_address_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/operator-1.sbp").unwrap();
        let pack = crate::freshness::default_signed_pack_path(&ctx, id);
        let out = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut |ev| {
                if ev.step == "sign_freshness_done" {
                    std::fs::write(&pack, b"not the signed pack").unwrap();
                }
            },
        )
        .unwrap();
        assert_eq!(out.note_outcome, "written");
        let d = crate::addon_notes::ready_gittag_detail(&ctx, id).unwrap();
        assert_eq!(d.carried_pack_inside, Some(false));
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back on a note that only points at a file");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "note_no_pack");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert!(!card[0].safe_to_release);
        assert_eq!(card[0].wait_on, "none");
    }

    /// D-B, CUT. Refresh addresses on R2 and GitHub Pages hold only a
    /// document that names the pack address, where the person uploads
    /// the file by hand. They took the update, and still the old address
    /// is kept while the file is not seen at the download address. While
    /// the look finds no file there, "Send the update" alone never makes
    /// it safe; the card names the file (D-P5).
    #[test]
    fn an_r2_and_pages_relay_keeps_the_old_address_and_never_turns_safe() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        // A helper that can look and finds no file (review REV-4: the
        // default fake has no `pack-look`, which reads `none`).
        let _look = look_helper(&ctx, &mock, id);
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(out.warnings.is_empty(), "{:?}", out.warnings);
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back on a pointer to a file nobody checked");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "pack_not_seen");
        for _ in 0..2 {
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert!(!card[0].safe_to_release);
            assert_eq!(card[0].wait_on, "pack");
            let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
            assert_eq!(r.succeeded, 2);
        }
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());

        // Files that name only an R2 address, or only a Pages address
        // (an older pack): the same.
        for url in ["https://r2.example.com/f.json", "https://o.github.io/r/f.json"] {
            let mut k = ctx.db.kept_addresses(id).unwrap();
            k[0].files_mirrors = Some(vec![url.to_string()]);
            ctx.db.set_kept_addresses(id, &k).unwrap();
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert!(!card[0].safe_to_release, "{url}");
            assert_eq!(card[0].wait_on, "pack", "{url}");
        }
    }

    /// KEPT-GOOGLE-POINTER and KEPT-GOOGLE-FIT (P7 c): the Google channel
    /// brings the pack only when its last upload carried the current pack
    /// inside, as the helper said at upload time. A file that was missing
    /// at the upload and is back later does not count (`refresh`: one
    /// send fixes it); a pack the helper said does not fit can never
    /// count (`none`).
    #[test]
    fn the_google_upload_records_whether_the_pack_rode_inside() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = google_relay(&ctx, &mock, false);
        let facts = |ctx: &WizardCtx| {
            let row = ctx.db.get(id).unwrap();
            let eps = ctx.db.list_freshness_endpoints(id).unwrap();
            pack_facts(ctx, id, &row, &eps, &signed_pack_of(ctx, id))
        };
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(facts(&ctx).bringing, vec![GOOGLE_URL.to_string()]);
        // The file was missing at an upload (beside a floor of other
        // kinds, the event uploads without it): the container carried no
        // pack. As `fold_upload` records such an upload:
        let ep = ctx.db.list_freshness_endpoints(id).unwrap()[0].id;
        let at = (ctx.clock)();
        ctx.db.record_freshness_publish(ep, at, true, 0, "", "u").unwrap();
        crate::addon_google::record_pack_upload(&ctx, id, at, "", false);
        // The file is at hand now, with no new signing: still a pointer
        // until one send.
        let f = facts(&ctx);
        assert!(f.bringing.is_empty(), "judged by the upload, not by the file now");
        assert_eq!(f.may_bring, vec![GOOGLE_URL.to_string()]);
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: "not_told".into(),
                    // Not the address the relay is on (203.0.113.5): an
                    // entry for that one is never shown (wave 9, lane A).
                    ip: "203.0.113.6".into(),
                    fip_id: "fip-x".into(),
                    at: 1,
                    files_mirrors: Some(vec![GOOGLE_URL.to_string()]),
                    ..Default::default()
                },
            )
            .unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "refresh"));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (true, "none"));
        // The helper says the pack did not fit: never.
        *mock.publish_freshness_google_inside.lock().unwrap() = Some(Some(false));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let f = facts(&ctx);
        assert!(f.bringing.is_empty() && f.may_bring.is_empty(), "{f:?}");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"));
        // A helper before the member: not inside, and may bring again.
        *mock.publish_freshness_google_inside.lock().unwrap() = Some(None);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "refresh"));
    }

    /// A relay on fip-new whose current pack (small, at hand) names the
    /// Google channel, with one kept old address of kind `kind` whose
    /// files named `files`. Returns (id, pack sha, the channel's row id).
    fn card_relay(ctx: &WizardCtx, kind: &str, files: &[&str]) -> (i64, String, i64) {
        use sha2::Digest;
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-new", "198.51.100.8");
        let bytes = b"a small signed pack".to_vec();
        let sha = hex::encode(sha2::Sha256::digest(&bytes));
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(crate::freshness::default_signed_pack_path(ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &sha, "rp-c", 1_700_000_100).unwrap();
        google_channel(ctx, id);
        let ep = crate::freshness::set_appsscript_endpoint(ctx, id, GOOGLE_URL).unwrap();
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: kind.into(),
                    ip: "203.0.113.5".into(),
                    fip_id: "fip-old".into(),
                    at: 1,
                    files_mirrors: Some(files.iter().map(|s| s.to_string()).collect()),
                    ..Default::default()
                },
            )
            .unwrap();
        (id, sha, ep)
    }

    /// The Google channel's row `ep` took an upload at `at` (or refused
    /// it), and that upload carried the current pack inside, as
    /// `fold_upload` records it (KEPT-GOOGLE-POINTER).
    fn google_took(ctx: &WizardCtx, id: i64, ep: i64, at: i64, ok: bool) {
        ctx.db.record_freshness_publish(ep, at, ok, 0, if ok { "" } else { "refused" }, if ok { "u" } else { "" }).unwrap();
        if ok {
            let sha = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap_or_default();
            crate::addon_google::record_pack_upload(ctx, id, at, &sha, true);
        }
    }

    /// The GitHub switch on, its row as a write left it.
    fn note_row(ctx: &WizardCtx, id: i64, detail: serde_json::Value) {
        if crate::addon_notes::note_switch(ctx, id).is_none() {
            note_switch_on(ctx, id);
        }
        let row = crate::addon_notes::note_switch(ctx, id).unwrap();
        crate::addons::set_detail(ctx, row.id, &detail).unwrap();
    }

    /// D-A, test 6. The address a standby switch left is judged by the
    /// same rule (the switch itself decides nothing; it lists the address
    /// with the files' refresh addresses). Note confirmed, channel not:
    /// not safe, wait on refresh; channel confirmed, note not: wait on
    /// GitHub; both: safe.
    #[test]
    fn the_address_a_standby_switch_left_follows_the_same_rule() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha, ep) = card_relay(&ctx, "standby_switch", &[GOOGLE_URL]);
        let good = serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())});
        note_row(&ctx, id, good.clone());
        ctx.db.record_freshness_publish(ep, 1_700_000_200, false, 0, "refused", "").unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "refresh"));
        google_took(&ctx, id, ep, 1_700_000_200, true);
        let mut bad = good.clone();
        bad["last_error"] = "network".into();
        note_row(&ctx, id, bad);
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "github"));
        note_row(&ctx, id, good);
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);
        // An `undo_failed` entry is never made safe by the update, and its
        // line asks for new files rather than a wait or a publish.
        let mut k = ctx.db.kept_addresses(id).unwrap();
        k[0].kept = "undo_failed".into();
        ctx.db.set_kept_addresses(id, &k).unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"));
    }

    /// The `refresh` line sends the person to "Publish now". It is true
    /// only when that publish can confirm the update. With an R2 address
    /// beside the channel it never can (D-B2, review GB-2): every
    /// document names the R2 address, phones ask it before the channel,
    /// and it holds only a pointer. With or without a pack address.
    #[test]
    fn the_card_sends_to_publish_now_only_when_it_would_upload() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        ctx.db.record_freshness_publish(ep, 1_700_000_200, false, 0, "refused", "").unwrap();
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "refresh", "the channel alone");
        crate::freshness::add_endpoint(
            &ctx,
            id,
            crate::freshness::FreshnessEndpointInput {
                kind: "r2".into(),
                public_url: "https://r2.example.com/f.json".into(),
                account_id: "acc".into(),
                bucket: "buck".into(),
                object_key: "f.json".into(),
                access_key_id: "AKIA_TEST".into(),
                secret_access_key: "shhh".into(),
                ..Default::default()
            },
        )
        .unwrap();
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "none", "no pack address: no upload");
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/operator-1.sbp").unwrap();
        // The R2 address is asked first, and it brings the pack only when
        // the file is seen at the download address (D-P4): the first step
        // is the file.
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "pack", "the R2 address is asked first");
        google_took(&ctx, id, ep, 1_700_000_300, true);
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "pack"), "the channel took it");
    }

    /// D-A, test 7: every combination, the expectation written from the
    /// rule, not from the code. The rule: the carriers that are on are
    /// the note (switch on) and the refresh addresses phones ask: the
    /// ones the files name, and every configured one once phones read
    /// any document (the files name one, or the note is on), because
    /// every document names them (review GB-2). Safe only when at least
    /// one is on and every one that is on is confirmed. The note is
    /// confirmed when its last write for the current pack went through
    /// with the pack inside. The refresh side is confirmed when every
    /// asked address brings the pack and took the update less than 72
    /// hours ago (S-1). The Google channel brings it when its upload
    /// carried it inside; an R2 address only when the pack was seen at
    /// the download address (D-P4); a removed address never (D-B2). Not
    /// safe: `none` when a carrier that is on can never be confirmed (an
    /// asked address no send can make bring the pack), else `pack` when
    /// the file is not seen at the download address and an R2 address
    /// is asked, else `github` when the note is not confirmed, else
    /// `refresh` (D-P5).
    #[test]
    fn every_combination_of_carriers_follows_the_rule() {
        const GONE: &str = "https://gone.example.com/f.json";
        const R2: &str = "https://r2.example.com/f.json";
        let mut cases = 0;
        for switch in [false, true] {
            for named in ["none", "google", "google_and_gone", "gone", "google_and_r2"] {
                for r2_configured in [false, true] {
                    for note in ["confirmed", "not_written", "unconfirmed", "names"] {
                        for took in [true, false] {
                            for seen in [false, true] {
                                for old in [false, true] {
                            if seen && !r2_configured {
                                continue;
                            }
                            cases += 1;
                            let files: Vec<&str> = match named {
                                "none" => vec![],
                                "google" => vec![GOOGLE_URL],
                                "google_and_gone" => vec![GOOGLE_URL, GONE],
                                "google_and_r2" => vec![GOOGLE_URL, R2],
                                _ => vec![GONE],
                            };
                            let (mut ctx, _dir, _mock) = l3_ctx();
                            let at = 1_700_000_200;
                            if old {
                                // The last upload is 73 hours old: its
                                // document has expired.
                                let now = at + 73 * 3600;
                                ctx.clock = Arc::new(move || now);
                            }
                            let (id, sha, ep) = card_relay(&ctx, "not_told", &files);
                            if r2_configured {
                                add_r2(&ctx, id);
                                let r2 = r2_row(&ctx, id);
                                ctx.db.record_freshness_publish(r2.id, at, took, 0, "", "u").unwrap();
                                if seen {
                                    ctx.db
                                        .set_pack_seen(
                                            id,
                                            &crate::operator_db::PackSeen {
                                                pack_seen: sha.clone(),
                                                url: "https://packs.example.com/operator-1.sbp".into(),
                                                at,
                                                event_at: at,
                                                doc_sha: sha.clone(),
                                                word: "yes".into(),
                                            },
                                        )
                                        .unwrap();
                                }
                            }
                            if switch {
                                let mut d = serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())});
                                match note {
                                    "not_written" => d["last_error"] = "invalid_token".into(),
                                    "unconfirmed" => d["last_error"] = "network".into(),
                                    // Q2: the note names the download address
                                    // without the pack inside.
                                    "names" => {
                                        d["carried_pack_inside"] = false.into();
                                        d["carried_pack_url"] = "https://packs.example.com/operator-1.sbp".into();
                                    }
                                    _ => {}
                                }
                                note_row(&ctx, id, d);
                            }
                            google_took(&ctx, id, ep, at, took);

                            let mut configured = vec![GOOGLE_URL];
                            if r2_configured {
                                configured.push(R2);
                            }
                            let mut asked = files.clone();
                            if switch || !files.is_empty() {
                                for u in &configured {
                                    if !asked.contains(u) {
                                        asked.push(u);
                                    }
                                }
                            }
                            let note_on = switch;
                            let refresh_on = !asked.is_empty();
                            // Q2: a note that names the download address
                            // counts while the pack is seen there. With no
                            // download address (no R2 here) no step can put
                            // the file there.
                            let note_names = note == "names";
                            let note_ok = note == "confirmed" || (note_names && r2_configured && seen);
                            let note_never = note_names && !r2_configured;
                            let note_waits_pack = note_names && r2_configured && !seen;
                            let brings = |u: &&str| *u == GOOGLE_URL || (*u == R2 && r2_configured && seen);
                            let may = |u: &&str| *u == GOOGLE_URL || (*u == R2 && r2_configured);
                            let refresh_ok = asked.iter().all(brings) && took && !old;
                            let can_confirm = refresh_on && asked.iter().all(may);
                            let pack_missing = can_confirm && asked.contains(&R2) && !seen;
                            let want_safe =
                                (note_on || refresh_on) && (!note_on || note_ok) && (!refresh_on || refresh_ok);
                            let want_wait = if want_safe {
                                None
                            } else if !note_on && !refresh_on {
                                Some("none")
                            } else if (note_on && note_never) || (refresh_on && !refresh_ok && !can_confirm) {
                                Some("none")
                            } else if (refresh_on && !refresh_ok && pack_missing) || (note_on && note_waits_pack) {
                                Some("pack")
                            } else if note_on && !note_ok {
                                Some("github")
                            } else {
                                Some("refresh")
                            };
                            let case = format!(
                                "switch={switch} named={named} r2={r2_configured} note={note} took={took} seen={seen} old={old}"
                            );
                            let card = kept_address_summaries(&ctx, id).unwrap();
                            assert_eq!(card[0].safe_to_release, want_safe, "{case}");
                            // Rule 6: new confirmed implies confirmed at 2f4a550.
                            if want_safe {
                                assert!(old_confirmed(&ctx, id, Some(&files.iter().map(|s| s.to_string()).collect::<Vec<_>>())), "{case}: old rule");
                            }
                            assert_eq!(update_confirmed_out(&ctx, id, Some(&files.iter().map(|s| s.to_string()).collect::<Vec<_>>())), want_safe, "{case}");
                            if let Some(w) = want_wait {
                                assert_eq!(card[0].wait_on, w, "{case}");
                            }
                            if !want_safe {
                                let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
                                assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{case}: {e}");
                            }
                                }
                            }
                        }
                    }
                }
            }
        }
        assert_eq!(cases, 480);
    }

    /// An R2 refresh address of relay `id`, beside what it has.
    fn add_r2(ctx: &WizardCtx, id: i64) {
        crate::freshness::set_pack_url(ctx, id, "https://packs.example.com/operator-1.sbp").unwrap();
        crate::freshness::add_endpoint(
            ctx,
            id,
            crate::freshness::FreshnessEndpointInput {
                kind: "r2".into(),
                public_url: "https://r2.example.com/f.json".into(),
                account_id: "acc".into(),
                bucket: "buck".into(),
                object_key: "f.json".into(),
                access_key_id: "AKIA_TEST".into(),
                secret_access_key: "shhh".into(),
                ..Default::default()
            },
        )
        .unwrap();
    }

    /// Review RR-6. The fifth word counts only the refresh addresses the
    /// files name: the relay's refresh addresses were replaced since the
    /// last signing, the new ones took the update, and nobody's file
    /// polls them. Before, the word was `mirrors_ok` ("it went out").
    #[test]
    fn a_not_recorded_move_counts_only_refresh_addresses_the_files_name() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        ctx.db
            .set_freshness_mirrors_in_pack(id, r#"["r2=https://old-r2.example.com/f.json","ghpages=https://old.github.io/r/f.json"]"#)
            .unwrap();
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = l3(&ctx, "fip-new").expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - mirrors_none: "), "{s}");
        assert!(!s.contains("went out."), "{s}");
        assert!(s.contains("People's apps were not told."), "{s}");
        assert_eq!(kept_of(&ctx, id), kept("not_recorded"));
    }

    // ---------------------------------------------------------------
    // Repair round 1 (2026-12-09): D-B2, D-C2, CARD-3, CARD-4, review
    // GB-2, GB-6 and K-5.
    // ---------------------------------------------------------------

    /// D-B2 (reviews GB-1, K-1), the move. The files name the Google
    /// channel AND an R2 address, and both took the update. A phone asks
    /// R2 first, takes its pointer and stops when the pack is not there:
    /// it never reaches the channel. So the old address is kept, and no
    /// "Publish now" can make it safe.
    #[test]
    fn a_move_whose_files_name_google_and_r2_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        *mock.bind_writes_pack.lock().unwrap() = true;
        let id = make_provisioned_op(&ctx);
        put_on_floating_ip(&ctx, id, "fip-old", "203.0.113.5");
        google_channel(&ctx, id);
        add_r2(&ctx, id);
        sign_first(&ctx, &mock, id);
        // A helper that can look and finds no file (review REV-4: the
        // default fake has no `pack-look`, which reads `none`).
        let _look = look_helper(&ctx, &mock, id);
        let named = pack_mirror_urls(&ctx.db.get(id).unwrap().freshness_mirrors_in_pack);
        assert!(named.contains(&GOOGLE_URL.to_string()) && named.len() == 2, "{named:?}");
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back while R2 holds only a pointer");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        // The pack is not seen at the download address: the first step
        // is the file (D-P5).
        assert_eq!(out.prior_address_kept_why, "pack_not_seen");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "pack"));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert!(!kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);
    }

    /// Review GB-2 (b), the move. The files name only the Google
    /// channel; an R2 address was added after the signing. Every document
    /// since names it, and a phone that read one asks it first. Kept.
    #[test]
    fn a_move_after_an_r2_address_was_added_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = google_relay(&ctx, &mock, false);
        // A helper that can look and finds no file (review REV-4: the
        // default fake has no `pack-look`, which reads `none`).
        let _look = look_helper(&ctx, &mock, id);
        add_r2(&ctx, id);
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back while phones may ask R2");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "pack_not_seen");
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "pack");
    }

    /// D-C2 (reviews GB-3, K-2) and CARD-3 (GB-4, K-4). The not-recorded
    /// error takes its words and its sentence from the shared rule: never
    /// "went out" while the card says not confirmed, and no promise that
    /// Daal will say it is safe where the card's word is `none`.
    #[test]
    fn a_not_recorded_move_says_what_the_shared_rule_says() {
        let fail = |ctx: &WizardCtx| {
            TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
            let err = l3(ctx, "fip-new").expect_err("the insert failed");
            TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
            err.to_string()
        };
        const PROMISE: &str = "when Daal says it is safe";

        // (a) The note went out with the pack; the Google channel the
        // files name refused it.
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = google_relay(&ctx, &mock, true);
        gh_key(&ctx);
        mock.publish_freshness_fail.lock().unwrap().push("appsscript".into());
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(true), Some(true));
        let s = fail(&ctx);
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 unconfirmed mirrors_none: "), "{s}");
        assert!(s.contains("Daal could not confirm that the update went out."), "{s}");
        assert!(!s.contains("The update that names the new address went out."), "{s}");
        assert!(s.contains(PROMISE), "the card waits on Publish now: {s}");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "refresh"));

        // (b) R2 and Pages took it, no switch: pointers, and the pack is
        // not seen at the download address. The card can turn safe once
        // it is (word `pack`), so the clause stays.
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        // A helper that can look and finds no file (review REV-4: the
        // default fake has no `pack-look`, which reads `none`).
        let _look = look_helper(&ctx, &mock, id);
        let s = fail(&ctx);
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - mirrors_unconfirmed: "), "{s}");
        assert!(s.contains("Daal could not confirm that the update went out."), "{s}");
        assert!(s.contains(PROMISE), "{s}");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "pack"));

        // (c) The note went out without the pack inside.
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/operator-1.sbp").unwrap();
        let pack = crate::freshness::default_signed_pack_path(&ctx, id);
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = rotate_execute(
            &ctx,
            id,
            RotateExecuteInput {
                level: "L3".into(),
                reason: "ip burned".into(),
                new_floating_ip_id: Some("fip-new".into()),
                ..Default::default()
            },
            &mut |ev| {
                if ev.step == "sign_freshness_done" {
                    std::fs::write(&pack, b"not the signed pack").unwrap();
                }
            },
        )
        .expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        assert_eq!(crate::addon_notes::ready_gittag_detail(&ctx, id).unwrap().carried_pack_inside, Some(false));
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 unconfirmed -: "), "{s}");
        assert!(!s.contains("The update that names the new address went out."), "{s}");
        assert!(!s.contains(PROMISE), "{s}");
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"));

        // Confirmed: the note went out with the pack, nothing else is on.
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        let s = fail(&ctx);
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 written -: "), "{s}");
        assert!(s.contains("The update that names the new address went out."), "{s}");
        assert!(s.contains(PROMISE), "{s}");
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);

        // The unfinished move: entry `undo_failed`, never safe by the rule.
        let e = rotation_not_recorded("L3", &ctx.db.get(id).unwrap().operator_record_json, "not_tried", "not_tried", (false, true), WizardError::Pricing("x".into()));
        assert!(!e.to_string().contains(PROMISE), "{e}");
    }

    /// A relay on fip-new whose only carrier is the GitHub note (no
    /// refresh address anywhere), its current pack small and at hand, with
    /// one kept old address whose files named none. Returns (id, sha).
    fn note_only_card_relay(ctx: &WizardCtx) -> (i64, String) {
        use sha2::Digest;
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-new", "198.51.100.8");
        let bytes = b"a small signed pack".to_vec();
        let sha = hex::encode(sha2::Sha256::digest(&bytes));
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(crate::freshness::default_signed_pack_path(ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &sha, "rp-c", 1_700_000_100).unwrap();
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: "not_told".into(),
                    ip: "203.0.113.5".into(),
                    fip_id: "fip-old".into(),
                    at: 1,
                    files_mirrors: Some(Vec::new()),
                    ..Default::default()
                },
            )
            .unwrap();
        (id, sha)
    }

    /// CARD-4 (reviews GB-5, K-3). A note-only relay whose note is not
    /// confirmed: while the signed pack is at the app's path, the next
    /// write can carry it (`github`). When the file is gone, no note in
    /// the app carries it until it is back, so the word is `none`.
    #[test]
    fn a_note_only_relay_whose_pack_is_gone_asks_for_new_files() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_only_card_relay(&ctx);
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)()),"last_error":"network"}));
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "github"));
        let path = crate::freshness::default_signed_pack_path(&ctx, id);
        std::fs::write(&path, b"another file").unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"), "another file");
        std::fs::remove_file(&path).unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"), "no file");
        // The filler of a note written while the file was gone: the same.
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","filler_reason":"signed_pack_changed","epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "none");
    }

    /// Review K-5 (GB-8). People who cannot open the note learn nothing
    /// from it: those with a file from before the switch, and those of an
    /// older people generation. While any are on the row the note is
    /// never confirmed, and the line asks for new files, which is what
    /// brings both counts to 0.
    #[test]
    fn a_note_some_people_cannot_open_does_not_make_the_old_address_safe() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_only_card_relay(&ctx);
        let good = serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())});
        note_row(&ctx, id, good.clone());
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release);
        for (k, n) in [("people_before", 2), ("people_behind", 1)] {
            let mut d = good.clone();
            d[k] = n.into();
            note_row(&ctx, id, d);
            let card = kept_address_summaries(&ctx, id).unwrap();
            assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"), "{k}");
            let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
            assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{k}: {e}");
        }
    }

    /// Review K-5, the move. A note-only relay whose note goes out with
    /// the pack, while two people hold a file from before the switch:
    /// the old address is kept, not given back.
    #[test]
    fn a_move_on_a_note_some_people_cannot_open_keeps_the_old_address() {
        let (ctx, _dir, mock) = l3_ctx();
        let _seen = sign_freshness_helper(&mock);
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        let sw = crate::addon_notes::note_switch(&ctx, id).unwrap();
        let mut d = sw.detail.clone();
        d["people_before"] = 2.into();
        crate::addons::set_detail(&ctx, sw.id, &d).unwrap();
        let out = l3(&ctx, "fip-new").unwrap();
        assert_eq!(out.note_outcome, "written");
        assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "given back while people cannot open the note");
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "note_people_need_files");
        assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "none");
    }

    // ---------------------------------------------------------------
    // Repair round 2 (2026-12-09): review RR-1. A refresh address phones
    // adopted stays asked while its last document can verify, even when
    // the floor is lost or the address is removed.
    // ---------------------------------------------------------------

    /// The R2 refresh address of relay `id`, as stored.
    fn r2_row(ctx: &WizardCtx, id: i64) -> crate::operator_db::FreshnessEndpointRow {
        ctx.db.list_freshness_endpoints(id).unwrap().into_iter().find(|e| e.kind == "r2").unwrap()
    }

    /// Review RR-1, the rule itself. Once phones can read a document, a
    /// configured address uploaded to within the document's life is
    /// asked even below the floor (b), and so is a removed one (a, c).
    /// After that life, or when phones read no document, neither is.
    #[test]
    fn a_refresh_address_stays_asked_while_its_last_document_can_verify() {
        let ep = |kind: &str, url: &str, at: i64| crate::operator_db::FreshnessEndpointRow {
            id: 1,
            operator_id: 1,
            kind: kind.into(),
            position: 0,
            public_base_url: url.into(),
            account_id: String::new(),
            bucket: String::new(),
            key_prefix: String::new(),
            gh_owner: String::new(),
            gh_repo: String::new(),
            gh_path_prefix: String::new(),
            gh_branch: String::new(),
            secret_alias: String::new(),
            created_unix: 0,
            last_publish_at_unix: at,
            last_publish_ok: true,
            last_publish_status: 0,
            last_publish_detail: String::new(),
            last_published_url: String::new(),
        };
        let life = crate::freshness::MIRROR_DOCUMENT_MAX_LIFE_SECS;
        let now = 1_800_000_000;
        const R2: &str = "https://r2.example.com/f.json";
        const PAGES: &str = "https://o.github.io/r/f.json";
        let r2_recent = vec![ep("r2", R2, now - 3600)];
        assert_eq!(polled_refresh_urls(&[], true, &r2_recent, &[], now), vec![R2.to_string()], "below the floor, recent");
        let r2_old = vec![ep("r2", R2, now - life - 1)];
        assert!(polled_refresh_urls(&[], true, &r2_old, &[], now).is_empty(), "below the floor, expired");
        let never = vec![ep("r2", R2, 0)];
        assert!(polled_refresh_urls(&[], true, &never, &[], now).is_empty(), "never uploaded");
        let gone = |at: i64| vec![crate::operator_db::RemovedRefresh { removed_refresh: PAGES.into(), at }];
        assert_eq!(polled_refresh_urls(&[], true, &[], &gone(now - life), now), vec![PAGES.to_string()], "removed, recent");
        assert!(polled_refresh_urls(&[], true, &[], &gone(now - life - 1), now).is_empty(), "removed, expired");
        assert!(polled_refresh_urls(&[], false, &r2_recent, &gone(now), now).is_empty(), "phones read no document");
        assert_eq!(
            polled_refresh_urls(&[GOOGLE_URL.to_string()], false, &r2_recent, &gone(now), now),
            vec![GOOGLE_URL.to_string(), R2.to_string(), PAGES.to_string()],
            "the files name one"
        );
    }

    /// Review RR-1 (a), the card. The files name the Google channel, an
    /// R2 address was added later and took a document: kept, `none`.
    /// The person removes the R2 address. Its document stays up and
    /// phones that adopted it stop there, so the card stays not safe
    /// and the plain give-back is refused until that document expired.
    #[test]
    fn removing_a_refresh_address_does_not_make_the_old_address_safe() {
        let (mut ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        add_r2(&ctx, id);
        let r2 = r2_row(&ctx, id);
        ctx.db.record_freshness_publish(r2.id, 1_700_000_200, true, 0, "", "u").unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "pack"));
        crate::freshness::delete_endpoint(&ctx, r2.id).unwrap();
        assert!(ctx.db.list_freshness_endpoints(id).unwrap().iter().all(|e| e.kind != "r2"));
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"), "R2 just removed");
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        // The removed address survives a write of the kept list.
        let k = ctx.db.kept_addresses(id).unwrap();
        ctx.db.set_kept_addresses(id, &k).unwrap();
        assert!(!kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release, "after a kept-list write");
        // Past the life of its last document no phone takes it: the
        // phone goes on to the channel, which took the update.
        let later = 1_700_000_200 + crate::freshness::MIRROR_DOCUMENT_MAX_LIFE_SECS + 1;
        ctx.clock = Arc::new(move || later);
        // The channel's own document of that time has expired too (S-1):
        // one more send, and the card is safe.
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "refresh"));
        google_took(&ctx, id, ep, later, true);
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release, "the R2 document expired");
    }

    /// Review RR-1 (b), the card. The kinds fall under the floor while a
    /// configured R2 address still holds a recent pointer: not safe.
    #[test]
    fn an_r2_address_below_the_floor_with_a_recent_document_keeps_the_card_unsafe() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_only_card_relay(&ctx);
        let good = serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())});
        note_row(&ctx, id, good);
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release, "the note alone");
        add_r2(&ctx, id);
        let kinds: Vec<String> = ctx.db.list_freshness_endpoints(id).unwrap().into_iter().map(|e| e.kind).collect();
        assert!(!crate::freshness::meets_mirror_floor(&kinds.iter().map(String::as_str).collect::<Vec<_>>()), "{kinds:?}");
        assert!(kept_address_summaries(&ctx, id).unwrap()[0].safe_to_release, "R2 never uploaded to");
        let r2 = r2_row(&ctx, id);
        ctx.db.record_freshness_publish(r2.id, 1_700_000_000, true, 0, "", "u").unwrap();
        let card = kept_address_summaries(&ctx, id).unwrap();
        assert_eq!((card[0].safe_to_release, card[0].wait_on.as_str()), (false, "none"));
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
    }

    /// Review RR-1 (c), the move. A note-only relay had an R2 address
    /// that took a document, and the person removed it before the move.
    /// The note goes out with the pack, yet phones that adopted R2 ask
    /// it first: the old address is kept. Without an upload there, the
    /// same move gives it back as before.
    #[test]
    fn a_move_after_a_refresh_address_was_removed_keeps_the_old_address() {
        for uploaded in [true, false] {
            let (ctx, _dir, mock) = l3_ctx();
            let _seen = sign_freshness_helper(&mock);
            let id = signed_note_relay(&ctx, &mock);
            gh_key(&ctx);
            add_r2(&ctx, id);
            let r2 = r2_row(&ctx, id);
            if uploaded {
                ctx.db.record_freshness_publish(r2.id, 1_700_000_000, true, 0, "", "u").unwrap();
            }
            crate::freshness::delete_endpoint(&ctx, r2.id).unwrap();
            let out = l3(&ctx, "fip-new").unwrap();
            assert_eq!(out.note_outcome, "written", "uploaded={uploaded}");
            let released = mock.release_fip_calls.lock().unwrap().clone();
            if uploaded {
                assert!(released.is_empty(), "given back while phones may ask the removed R2: {released:?}");
                assert_eq!(kept_of(&ctx, id), kept("not_told"));
                assert_eq!(kept_address_summaries(&ctx, id).unwrap()[0].wait_on, "none");
            } else {
                assert_eq!(released, vec!["fip-old 203.0.113.5".to_string()]);
                assert!(kept_of(&ctx, id).is_empty());
            }
        }
    }

    // ---------------------------------------------------------------
    // The pack seen at the download address (PACK-FETCH, decisions D-P1
    // to D-P7 of 2026-12-09).
    // ---------------------------------------------------------------

    /// What the fake helper's `pack-look` answers.
    #[derive(Clone, Debug)]
    enum Look {
        /// The relay's current signed pack (its hash read at the call).
        Seen,
        /// Another file.
        Other,
        /// No file: one of the helper's words.
        Word(&'static str),
        /// The helper dies with no answer.
        Dies,
    }

    /// A fake helper that knows only `pack-look`, answering for relay
    /// `id` what `answer` holds at the time of the call. `hook` runs at
    /// each look, before the answer.
    fn look_helper_with(
        ctx: &WizardCtx,
        mock: &MockRunner,
        id: i64,
        hook: Option<Box<dyn FnMut() + Send>>,
    ) -> Arc<std::sync::Mutex<Look>> {
        let answer = Arc::new(std::sync::Mutex::new(Look::Word("not_found")));
        let a2 = answer.clone();
        let db = ctx.db.clone();
        let mut hook = hook;
        *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, _| {
            if args.first().map(String::as_str) != Some("pack-look") {
                return Err(crate::cli_bridge::BridgeError::SubprocessFailed {
                    rc: 2,
                    stderr: format!("unknown subcommand {:?}\n", args.first().cloned().unwrap_or_default()),
                });
            }
            if let Some(h) = hook.as_mut() {
                h();
            }
            let out = match a2.lock().unwrap().clone() {
                Look::Seen => {
                    let sha = db.get(id).unwrap().signed_sbp_sha256.unwrap_or_default();
                    serde_json::json!({"ok":true,"sha256":sha,"size":100})
                }
                Look::Other => serde_json::json!({"ok":true,"sha256":"c".repeat(64),"size":5}),
                Look::Word(w) => serde_json::json!({"ok":false,"reason":w}),
                Look::Dies => {
                    return Err(crate::cli_bridge::BridgeError::SubprocessFailed { rc: -1, stderr: String::new() })
                }
            };
            Ok(out.to_string().into_bytes())
        }));
        answer
    }

    fn look_helper(ctx: &WizardCtx, mock: &MockRunner, id: i64) -> Arc<std::sync::Mutex<Look>> {
        look_helper_with(ctx, mock, id, None)
    }

    fn set_look(a: &Arc<std::sync::Mutex<Look>>, l: Look) {
        *a.lock().unwrap() = l;
    }

    /// How many times the helper was asked to look.
    fn looks(mock: &MockRunner) -> usize {
        mock.addon_calls.lock().unwrap().iter().filter(|a| a.first().map(String::as_str) == Some("pack-look")).count()
    }

    fn card_of(ctx: &WizardCtx, id: i64) -> (bool, String) {
        let c = kept_address_summaries(ctx, id).unwrap();
        (c[0].safe_to_release, c[0].wait_on.clone())
    }

    /// THE RULE AT 2f4a550, in this test's own words, for the hard
    /// requirement (rule 6): the update was confirmed out when the GitHub
    /// note's last write went through and carried a document for the
    /// current pack, or when some refresh address the files named took a
    /// document at or after the signing. A new "confirmed" must imply
    /// this.
    fn old_confirmed(ctx: &WizardCtx, id: i64, files: Option<&[String]>) -> bool {
        let row = ctx.db.get(id).unwrap();
        let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
        if sha.is_empty() {
            return false;
        }
        if let Some(d) = crate::addon_notes::ready_gittag_detail(ctx, id) {
            if d.last_error.is_empty()
                && d.carried_document
                && !d.carried_pack_sha.is_empty()
                && d.carried_pack_sha.eq_ignore_ascii_case(&sha)
            {
                return true;
            }
        }
        let named: Vec<String> = match files {
            Some(f) => f.to_vec(),
            None => pack_mirror_urls(&row.freshness_mirrors_in_pack),
        };
        let signed_at = row.signed_sbp_at_unix.unwrap_or(i64::MAX);
        ctx.db.list_freshness_endpoints(id).unwrap().iter().any(|e| {
            e.last_publish_ok && e.last_publish_at_unix >= signed_at && named.contains(&e.public_base_url)
        })
    }

    /// The card says safe only where the rule at 2f4a550 also said safe.
    fn assert_old_rule_holds(ctx: &WizardCtx, id: i64, case: &str) {
        for k in ctx.db.kept_addresses(id).unwrap() {
            let (confirmed, _, _) = kept_verdict(ctx, id, &k);
            if confirmed {
                assert!(old_confirmed(ctx, id, k.files_mirrors.as_deref()), "{case}: new confirmed, old not");
            }
        }
    }

    /// An R2 and Pages relay moved once while the file was not at the
    /// download address: the old address is kept and waits on `pack`.
    fn pointer_relay(ctx: &WizardCtx, mock: &MockRunner) -> (i64, Arc<std::sync::Mutex<Look>>) {
        let id = mirror_relay(ctx, mock);
        let look = look_helper(ctx, mock, id);
        let out = l3(ctx, "fip-new").unwrap();
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(kept_of(ctx, id), kept("not_told"));
        assert_eq!(out.prior_address_kept_why, "pack_not_seen");
        assert_eq!(card_of(ctx, id), (false, "pack".to_string()));
        (id, look)
    }

    /// From [`pointer_relay`]: the file is put in place and the update
    /// sent. Safe.
    fn pointer_relay_safe(ctx: &WizardCtx, mock: &MockRunner) -> (i64, Arc<std::sync::Mutex<Look>>) {
        let (id, look) = pointer_relay(ctx, mock);
        set_look(&look, Look::Seen);
        let r = crate::freshness::publish(ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "yes");
        assert_eq!(card_of(ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(ctx, id, "pointer relay, safe");
        (id, look)
    }

    /// D-P4: an R2 or Pages address brings the pack while the pack is
    /// seen: same hash, same address, and the element recorded the
    /// address's last upload. Each of the three going stale makes it not
    /// seen, with no extra write.
    #[test]
    fn a_pointer_brings_the_pack_only_while_it_is_seen() {
        // A new signing.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay_safe(&ctx, &mock);
        ctx.db.record_signed_sbp(id, &"d".repeat(64), "rp-x", L3_NOW).unwrap();
        assert!(!card_of(&ctx, id).0, "a new signing");
        // A changed download address: the file must be put there.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay_safe(&ctx, &mock);
        crate::freshness::set_pack_url(&ctx, id, "https://packs2.example.com/operator-1.sbp").unwrap();
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "a changed address");
        // An upload the element did not record: its document may name
        // another address.
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay_safe(&ctx, &mock);
        ctx.clock = Arc::new(|| L3_NOW + 10);
        let r2 = r2_row(&ctx, id);
        ctx.db.record_freshness_publish(r2.id, L3_NOW + 5, true, 0, "", "u").unwrap();
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()), "an upload not recorded");
        // The listing looked at nothing.
        assert_eq!(looks(&mock), 2, "the move's look and the send's look only");
    }

    /// S-1: on the card an address took the update only while the
    /// document of its last upload lives (72 hours). For a pointer with
    /// the pack seen and for the Google channel alike. One send clears it.
    #[test]
    fn took_ends_when_the_document_expires() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay_safe(&ctx, &mock);
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));

        let (mut ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        assert!(card_of(&ctx, id).0);
        let later = 1_700_000_200 + 73 * 3600;
        ctx.clock = Arc::new(move || later);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        google_took(&ctx, id, ep, later, true);
        assert!(card_of(&ctx, id).0);
    }

    /// D-P5: the word names the first step, and never a step that
    /// cannot work.
    #[test]
    fn the_wait_word_names_the_first_step() {
        // File seen, and an endpoint added after the last send: `refresh`.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay_safe(&ctx, &mock);
        google_channel(&ctx, id);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        // No download address: `none`.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay(&ctx, &mock);
        crate::freshness::set_pack_url(&ctx, id, "").unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "no download address");
        // An address no phone can use: `none`.
        crate::freshness::set_pack_url(&ctx, id, "https://packs.example.com/a b.sbp").unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "an unusable address");
        // The pack neither at hand nor seen: the app cannot hand it over.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay(&ctx, &mock);
        std::fs::remove_file(crate::freshness::default_signed_pack_path(&ctx, id)).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "no pack at hand");
        // A removed address phones may still ask: `none`.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _) = pointer_relay(&ctx, &mock);
        ctx.db
            .add_removed_refresh(
                id,
                crate::operator_db::RemovedRefresh { removed_refresh: "https://gone.example.com/f.json".into(), at: L3_NOW },
            )
            .unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "a removed address");
        // After a redirect answer the step cannot work at this address:
        // `none`. After the address changes, `pack` again.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Word("redirect"));
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "redirect");
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "after a redirect");
        crate::freshness::set_pack_url(&ctx, id, "https://packs2.example.com/operator-1.sbp").unwrap();
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "a new address");
        // too_big stays `pack`: the right file there works.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Word("too_big"));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "too big");
    }

    /// D-P5: following the words in turn ends at safe, with no word twice.
    #[test]
    fn following_the_wait_words_ends_at_safe() {
        for with_note in [false, true] {
            let (ctx, _dir, mock) = l3_ctx();
            let (id, look) = pointer_relay(&ctx, &mock);
            let good = |ctx: &WizardCtx| {
                let sha = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap();
                serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())})
            };
            if with_note {
                let mut bad = good(&ctx);
                bad["last_error"] = "network".into();
                note_row(&ctx, id, bad);
            }
            let mut said: Vec<String> = Vec::new();
            for _ in 0..4 {
                let (safe, word) = card_of(&ctx, id);
                if safe {
                    break;
                }
                assert!(!said.contains(&word), "with_note={with_note}: {word} twice: {said:?}");
                said.push(word.clone());
                match word.as_str() {
                    "pack" => {
                        set_look(&look, Look::Seen);
                        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
                    }
                    "github" => note_row(&ctx, id, good(&ctx)),
                    "refresh" => {
                        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
                    }
                    other => panic!("with_note={with_note}: a word with no step: {other} after {said:?}"),
                }
            }
            assert!(card_of(&ctx, id).0, "with_note={with_note}: not safe after {said:?}");
            assert_eq!(said[0], "pack", "with_note={with_note}: the file comes first");
            assert_old_rule_holds(&ctx, id, "followed the words");
        }
    }

    /// D-P3: a move on a relay whose file is already at the download
    /// address gives the old address back at once.
    #[test]
    fn a_move_with_the_file_in_place_gives_the_old_address_back() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Seen);
        let out = l3(&ctx, "fip-new").unwrap();
        assert!(out.prior_address_kept.is_none(), "{:?}", out.prior_address_kept_why);
        assert!(kept_of(&ctx, id).is_empty());
        assert!(mock.release_fip_calls.lock().unwrap()[0].starts_with("fip-old "));
        assert!(old_confirmed(&ctx, id, None), "the rule at 2f4a550 also gave it back");
        assert_eq!(looks(&mock), 1);
    }

    /// The file is not there after the move (the usual case: the pack is
    /// new): kept, why `pack_not_seen`, word `pack`.
    #[test]
    fn a_move_with_the_file_not_in_place_keeps_it() {
        for answer in [Look::Word("not_found"), Look::Other, Look::Word("wrong_answer")] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            let look = look_helper(&ctx, &mock, id);
            set_look(&look, answer.clone());
            let out = l3(&ctx, "fip-new").unwrap();
            assert!(mock.release_fip_calls.lock().unwrap().is_empty(), "{answer:?}");
            assert_eq!(kept_of(&ctx, id), kept("not_told"), "{answer:?}");
            // `wrong_answer` (a 403 from a bucket not public yet) keeps
            // `pack` too (review H-1): the host can be fixed.
            assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "{answer:?}");
            assert_eq!(out.prior_address_kept_why, "pack_not_seen", "{answer:?}");
        }
    }

    /// D-P3: a failed look never fails or undoes a move.
    #[test]
    fn a_failed_look_does_not_undo_a_move() {
        for answer in [Look::Word("network"), Look::Dies] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            let look = look_helper(&ctx, &mock, id);
            set_look(&look, answer.clone());
            let out = l3(&ctx, "fip-new").unwrap_or_else(|e| panic!("{answer:?}: {e}"));
            assert!(out.warnings.is_empty(), "{answer:?}: {:?}", out.warnings);
            assert_eq!(kept_of(&ctx, id), kept("not_told"), "{answer:?}");
            assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "{answer:?}");
        }
        // The default fake helper has no `pack-look`: the same.
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        l3(&ctx, "fip-new").unwrap();
        assert_eq!(kept_of(&ctx, id), kept("not_told"));
    }

    /// L2: the app-open pass looks while a kept address waits on the file,
    /// and only when a look can change the card.
    #[test]
    fn the_app_open_pass_looks_while_a_kept_address_waits_on_the_pack() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Seen);
        let n = looks(&mock);
        // The move looked a moment ago: not again within 10 minutes.
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (0, n));
        ctx.clock = Arc::new(|| L3_NOW + 700);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (1, n + 1));
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the pass");
        // Nothing waits now: no look.
        ctx.clock = Arc::new(|| L3_NOW + 1400);
        crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(looks(&mock), n + 1);

        // Not after the address changed: no document names the new one.
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Seen);
        crate::freshness::set_pack_url(&ctx, id, "https://packs2.example.com/operator-1.sbp").unwrap();
        ctx.clock = Arc::new(|| L3_NOW + 700);
        let n = looks(&mock);
        crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(looks(&mock), n, "the address changed");

        // Not on documents older than 72 hours: no phone takes them.
        let (mut ctx, _dir, mock) = l3_ctx();
        let (_id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Seen);
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        let n = looks(&mock);
        crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(looks(&mock), n, "the documents expired");

        // An event stopped after its upload, before its look (the app was
        // killed during the notes): the element is recorded, never looked.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        let mut e = ctx.db.pack_seen(id).unwrap().unwrap();
        e.pack_seen.clear();
        e.word.clear();
        e.at = 0;
        ctx.db.set_pack_seen(id, &e).unwrap();
        set_look(&look, Look::Seen);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(rep.packs_seen, 1);
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
    }

    /// L3: a plain give-back that rests on the file seen looks again, and
    /// goes on only on a fresh `yes`.
    #[test]
    fn the_give_back_needs_a_fresh_yes() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay_safe(&ctx, &mock);
        let calls0 = mock.release_fip_calls.lock().unwrap().len();
        // No answer: refused, the fact unchanged, no release call.
        let before = ctx.db.pack_seen(id).unwrap();
        for answer in [Look::Word("network"), Look::Dies] {
            set_look(&look, answer.clone());
            let n = looks(&mock);
            let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
            // The look's word rides in the text (review W-3), never the
            // address.
            let want = match answer {
                Look::Word(w) => format!("{E_ADDRESS_STILL_NEEDED}: look={w}: "),
                _ => format!("{E_ADDRESS_STILL_NEEDED}: look=helper: "),
            };
            assert!(e.to_string().starts_with(&want), "{answer:?}: {e}");
            assert!(!e.to_string().contains("packs.example.com"), "{e}");
            assert_eq!(looks(&mock), n + 1, "{answer:?}");
            assert_eq!(ctx.db.pack_seen(id).unwrap(), before, "{answer:?}");
            assert_eq!(mock.release_fip_calls.lock().unwrap().len(), calls0, "{answer:?}");
        }
        let calls_before = mock.release_fip_calls.lock().unwrap().len();
        // Another file there now: refused, and the card says so.
        set_look(&look, Look::Other);
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()));
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), calls_before);
        // The file back, sent, and a fresh yes: released.
        set_look(&look, Look::Seen);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let n = looks(&mock);
        let r = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap();
        assert_eq!(r.code, "released");
        assert_eq!(looks(&mock), n + 1);
        assert_eq!(mock.release_fip_calls.lock().unwrap().len(), calls_before + 1);

        // `anyway`: no look.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        let n = looks(&mock);
        release_kept_address(&ctx, id, "203.0.113.5", true).unwrap();
        assert_eq!(looks(&mock), n);
        // `leaked_new` and `release_failed`: released with no look.
        for kind in ["leaked_new", "release_failed"] {
            let (ctx, _dir, mock) = l3_ctx();
            let (id, look) = pointer_relay_safe(&ctx, &mock);
            set_look(&look, Look::Word("network"));
            let mut k = ctx.db.kept_addresses(id).unwrap();
            k[0].kept = kind.into();
            ctx.db.set_kept_addresses(id, &k).unwrap();
            let n = looks(&mock);
            assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "released", "{kind}");
            assert_eq!(looks(&mock), n, "{kind}");
        }
        // `undo_failed`: refused as today, with no look.
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay_safe(&ctx, &mock);
        let mut k = ctx.db.kept_addresses(id).unwrap();
        k[0].kept = "undo_failed".into();
        ctx.db.set_kept_addresses(id, &k).unwrap();
        let n = looks(&mock);
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        assert_eq!(looks(&mock), n);
    }

    /// L4: the Relays page never waits on the network.
    #[test]
    fn the_listing_never_calls_the_helper() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        let n = mock.addon_calls.lock().unwrap().len();
        for _ in 0..3 {
            kept_address_summaries(&ctx, id).unwrap();
        }
        assert_eq!(mock.addon_calls.lock().unwrap().len(), n);
    }

    /// Rule 6, the hard requirement: wherever the new rule confirms, on
    /// the card or at the move, the rule at 2f4a550 confirmed too. The
    /// table test `every_combination_of_carriers_follows_the_rule` checks
    /// the card in every combination; this one walks the pack-seen paths.
    #[test]
    fn new_confirmed_implies_confirmed_at_2f4a550() {
        // The card, every state the pointer relay passes through.
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        assert_old_rule_holds(&ctx, id, "kept");
        for answer in [Look::Other, Look::Word("not_found"), Look::Seen] {
            set_look(&look, answer.clone());
            crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
            assert_old_rule_holds(&ctx, id, &format!("after {answer:?}"));
        }
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_old_rule_holds(&ctx, id, "documents expired");
        // The move: a give-back happens only where the old rule confirms.
        for answer in [Look::Seen, Look::Other, Look::Word("network")] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            let look = look_helper(&ctx, &mock, id);
            set_look(&look, answer.clone());
            l3(&ctx, "fip-new").unwrap();
            if !mock.release_fip_calls.lock().unwrap().is_empty() {
                assert!(old_confirmed(&ctx, id, None), "{answer:?}");
            }
        }
    }

    /// KEPT-SWITCH-REMOVED (GB-7, RR-3): an address kept while the GitHub
    /// switch was on stays unsafe when the switch goes later, whatever the
    /// refresh side says: files made then name the note. An entry without
    /// the fact reads the switch as it is now.
    #[test]
    fn a_switch_removed_after_the_keep_never_confirms_the_note() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()), "no fact: as today");
        let mut k = ctx.db.kept_addresses(id).unwrap();
        k[0].note_on = true;
        ctx.db.set_kept_addresses(id, &k).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "the switch is gone");
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        // The switch on again and its note confirmed: safe.
        let sha = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap();
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert!(card_of(&ctx, id).0);
    }

    /// KEPT-SWITCH-REMOVED, the move: the kept entry says whether the
    /// switch was on.
    #[test]
    fn a_kept_entry_records_whether_the_switch_was_on() {
        let (ctx, _dir, mock) = l3_ctx();
        // The note write fails: kept.
        let _seen = note_helper_answer(
            &mock,
            1,
            serde_json::json!({"ok":false,"verb":"publish","code":"network","tag_tried":true}),
        );
        let id = signed_note_relay(&ctx, &mock);
        gh_key(&ctx);
        l3(&ctx, "fip-new").unwrap();
        let k = ctx.db.kept_addresses(id).unwrap();
        assert_eq!(k.len(), 1);
        assert!(k[0].note_on);
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        l3(&ctx, "fip-new").unwrap();
        assert!(!ctx.db.kept_addresses(id).unwrap()[0].note_on);
    }

    /// NOT-RECORDED-SHORT-WORD (RR-5): every address the files name took
    /// the update and the rule does not confirm (an R2 address added
    /// since, which the floor counts): `mirrors_unconfirmed`, not
    /// `mirrors_short`.
    #[test]
    fn a_not_recorded_move_whose_named_addresses_all_took_is_not_short() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = google_relay(&ctx, &mock, false);
        add_r2(&ctx, id);
        mock.publish_freshness_fail.lock().unwrap().push("r2".into());
        *mock.publish_freshness_fail_stage.lock().unwrap() = (Some(true), Some(true));
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(true));
        let err = l3(&ctx, "fip-new").expect_err("the insert failed");
        TEST_FAIL_HISTORY_INSERT.with(|c| c.set(false));
        let s = err.to_string();
        assert!(s.starts_with("E_ROTATION_NOT_RECORDED: L3 fip-old 203.0.113.5 - mirrors_unconfirmed: "), "{s}");
    }

    /// KEPT-PACK-EXPIRED (RR-6): a pack past its end date confirms
    /// nothing, a note already confirmed for it included. Both refresh
    /// lists are empty for it. A missing file reads as before.
    #[test]
    fn a_pack_past_its_end_date_confirms_nothing() {
        use std::io::Write;
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        // A real small pack: a zip whose manifest names its end date,
        // before the clock (L3_NOW is November 2023).
        let opt = zip::write::FileOptions::default().compression_method(zip::CompressionMethod::Stored);
        let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
        zw.start_file("manifest.json", opt).unwrap();
        zw.write_all(br#"{"bundle":{"id":"b-old","expires_at":"2023-01-01T00:00:00Z"}}"#).unwrap();
        let bytes = zw.finish().unwrap().into_inner();
        let sha = {
            use sha2::Digest;
            hex::encode(sha2::Sha256::digest(&bytes))
        };
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &sha, "rp-old", 1_700_000_100).unwrap();
        google_took(&ctx, id, ep, 1_700_000_200, true);
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let row = ctx.db.get(id).unwrap();
        let eps = ctx.db.list_freshness_endpoints(id).unwrap();
        let f = pack_facts(&ctx, id, &row, &eps, &signed_pack_of(&ctx, id));
        assert!(f.bringing.is_empty() && f.may_bring.is_empty(), "{f:?}");
        // The same pack with an end date after the clock: safe.
        let opt = zip::write::FileOptions::default().compression_method(zip::CompressionMethod::Stored);
        let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
        zw.start_file("manifest.json", opt).unwrap();
        zw.write_all(br#"{"bundle":{"id":"b-new","expires_at":"2030-01-01T00:00:00Z"}}"#).unwrap();
        let bytes = zw.finish().unwrap().into_inner();
        let sha = {
            use sha2::Digest;
            hex::encode(sha2::Sha256::digest(&bytes))
        };
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &sha, "rp-new", 1_700_000_100).unwrap();
        google_took(&ctx, id, ep, 1_700_000_200, true);
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert!(card_of(&ctx, id).0);
    }

    /// Review REV-1: the documents of the last upload must name the
    /// CURRENT pack. A re-signing dated at or before that upload (a clock
    /// that moved back, a re-sign in the same second, a pack row put
    /// back) leaves documents that name the older pack. A phone reads
    /// one, fetches the download address, gets the new file, sees a hash
    /// that does not match and stops. So the file seen there brings
    /// nothing until the next send.
    #[test]
    fn a_pointer_counts_only_for_documents_that_name_the_current_pack() {
        use sha2::Digest;
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay_safe(&ctx, &mock);
        let last = r2_row(&ctx, id).last_publish_at_unix;
        let bytes = b"the pack signed again".to_vec();
        let new_sha = hex::encode(sha2::Sha256::digest(&bytes));
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &new_sha, "rp-back", last - 1).unwrap();
        set_look(&look, Look::Seen);
        ctx.clock = Arc::new(move || last + 700);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(rep.packs_seen, 0, "a look cannot change the card");
        // Even with the new file seen there, the card is not safe.
        assert_eq!(crate::freshness::look_for_pack(&ctx, id, "https://packs.example.com/operator-1.sbp", &new_sha), "yes");
        let (safe, word) = card_of(&ctx, id);
        assert!(!safe, "documents naming the older pack brought the new one");
        // The file is seen; only a send that names it is missing.
        assert_eq!(word, "refresh");
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(E_ADDRESS_STILL_NEEDED), "{e}");
        // One send writes documents that name it: safe.
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the send");
    }

    /// A signed pack whose copy at the app's path changed: "Send the
    /// update" refuses (`signed_pack_changed`), so the card must not ask
    /// for a send. Before, a seen file with an expired document read
    /// `refresh`, and each send was refused.
    #[test]
    fn a_changed_pack_copy_does_not_ask_for_a_send() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay_safe(&ctx, &mock);
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), b"not the signed pack").unwrap();
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "signed_pack_changed");
    }

    /// Review H-1: a 403 (a bucket whose public access is not on yet, a
    /// bot wall) erases the seen fact but keeps the word `pack`: turning
    /// access on works, and the app-open pass looks again 10 minutes on.
    #[test]
    fn a_refused_look_keeps_the_word_pack_and_the_pass_looks_again() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Word("wrong_answer"));
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "wrong_answer");
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()));
        let n = looks(&mock);
        set_look(&look, Look::Seen);
        ctx.clock = Arc::new(|| L3_NOW + 700);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (1, n + 1));
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the pass");
    }

    /// Review REV-4: a helper without `pack-look` can never make the file
    /// seen, so the card does not ask for the file (`none`). It keeps a
    /// fact seen before. A helper that knows the verb clears it.
    #[test]
    fn a_helper_that_cannot_look_does_not_ask_for_the_file() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        *mock.addon_reply.lock().unwrap() = None;
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "helper_too_old");
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Seen);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        // A seen fact stays seen with an old helper.
        *mock.addon_reply.lock().unwrap() = None;
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "helper_too_old");
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        // A helper that knows the verb but has no answer clears the word.
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Word("network"));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(ctx.db.pack_seen(id).unwrap().unwrap().word, "");
    }

    /// Review W-4: a signed pack over the phone's cap answers `too_big` at
    /// any download address, so the card does not ask for it there.
    #[test]
    fn a_pack_over_the_phones_cap_is_not_asked_for() {
        use sha2::Digest;
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        let big = vec![7u8; (crate::freshness::PHONE_PACK_MAX_BYTES + 1) as usize];
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &big).unwrap();
        ctx.db.record_signed_sbp(id, &hex::encode(sha2::Sha256::digest(&big)), "rp-big", L3_NOW).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "too big");
        let small = vec![7u8; 1000];
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &small).unwrap();
        ctx.db.record_signed_sbp(id, &hex::encode(sha2::Sha256::digest(&small)), "rp-small", L3_NOW).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "fits");
    }

    /// Review W-1: the Google channel may bring the pack only while the
    /// signed pack is at hand. An earlier upload with the pack inside does
    /// not count once its document expired: a send with no pack uploads
    /// nothing to the channel alone, so `refresh` would loop.
    #[test]
    fn the_google_channel_may_bring_the_pack_only_with_it_at_hand() {
        let (mut ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        assert!(card_of(&ctx, id).0);
        std::fs::remove_file(crate::freshness::default_signed_pack_path(&ctx, id)).unwrap();
        let later = 1_700_000_200 + 73 * 3600;
        ctx.clock = Arc::new(move || later);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.blocked_reason, "no_pack_url", "the send uploads nothing");
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
    }

    /// KEPT-PACK-EXPIRED, the note alone (review W-2): no refresh address,
    /// so only the note's clause decides. A note confirmed for a pack past
    /// its end date confirms nothing; the same note for a pack still in
    /// date does.
    #[test]
    fn a_note_for_a_pack_past_its_end_date_confirms_nothing() {
        use std::io::Write;
        for (end, want_safe) in [("2023-01-01T00:00:00Z", false), ("2030-01-01T00:00:00Z", true)] {
            let (ctx, _dir, _mock) = l3_ctx();
            let id = make_provisioned_op(&ctx);
            put_on_floating_ip(&ctx, id, "fip-new", "198.51.100.8");
            let opt = zip::write::FileOptions::default().compression_method(zip::CompressionMethod::Stored);
            let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
            zw.start_file("manifest.json", opt).unwrap();
            zw.write_all(format!(r#"{{"bundle":{{"id":"b","expires_at":"{end}"}}}}"#).as_bytes()).unwrap();
            let bytes = zw.finish().unwrap().into_inner();
            let sha = {
                use sha2::Digest;
                hex::encode(sha2::Sha256::digest(&bytes))
            };
            std::fs::create_dir_all(&ctx.staging_dir).unwrap();
            std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &bytes).unwrap();
            ctx.db.record_signed_sbp(id, &sha, "rp-n", 1_700_000_100).unwrap();
            ctx.db
                .add_kept_address(
                    id,
                    crate::operator_db::KeptAddress {
                        kept: "not_told".into(),
                        ip: "203.0.113.5".into(),
                        fip_id: "fip-old".into(),
                        at: 1,
                        files_mirrors: Some(Vec::new()),
                        ..Default::default()
                    },
                )
                .unwrap();
            note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
            assert!(ctx.db.list_freshness_endpoints(id).unwrap().is_empty());
            let want = if want_safe { (true, "none".to_string()) } else { (false, "none".to_string()) };
            assert_eq!(card_of(&ctx, id), want, "end {end}");
            assert_old_rule_holds(&ctx, id, end);
        }
    }

    /// R2R-4 (3) and R2R-8 (2): a column that is not a JSON array hides
    /// what was removed. With the note on, the card is not safe and asks
    /// for new files.
    #[test]
    fn a_column_that_is_not_an_array_never_confirms() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert!(card_of(&ctx, id).0);
        let kept = ctx.db.kept_addresses(id).unwrap();
        ctx.db.with_conn(|c| {
            c.execute("UPDATE operators SET unreleased_addresses_json = '{\"x\":1}' WHERE id = ?1", rusqlite::params![id])
                .unwrap()
        });
        // The lenient readers see no kept address now; the strict one
        // refuses. Judged directly, the entry the card had is not safe.
        assert!(ctx.db.removed_refresh_addresses_strict(id).is_err());
        let (confirmed, wait, _) = kept_verdict(&ctx, id, &kept[0]);
        assert_eq!((confirmed, wait), (false, "none"));
    }

    /// R2R-4 (4): endpoints that cannot be read count as an asked address
    /// that never confirms, on the card and at the move.
    #[test]
    fn endpoints_that_cannot_be_read_never_confirm() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        note_row(&ctx, id, serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,"carried_pack_inside":true,"epoch":crate::addon_notes::epoch_at((ctx.clock)())}));
        assert!(card_of(&ctx, id).0);
        ctx.db.with_conn(|c| c.execute("ALTER TABLE freshness_endpoints RENAME TO freshness_endpoints_gone", []).unwrap());
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
    }

    /// R2R-4 (1), (2): a removed entry whose time is missing or not a
    /// number still counts as asked.
    #[test]
    fn a_removed_address_with_no_time_counts_as_asked() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        assert!(card_of(&ctx, id).0);
        for gone in [r#"{"removed_refresh":"https://gone.example.com/f.json"}"#, r#"{"removed_refresh":"https://gone.example.com/f.json","at":"soon"}"#] {
            let kept = serde_json::to_value(&ctx.db.kept_addresses(id).unwrap()[0]).unwrap();
            let col = format!("[{kept},{gone}]");
            ctx.db.with_conn(|c| {
                c.execute("UPDATE operators SET unreleased_addresses_json = ?2 WHERE id = ?1", rusqlite::params![id, col])
                    .unwrap()
            });
            assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "{gone}");
        }
    }

    /// L1: an event that uploads to R2 or Pages looks, and stores what it
    /// saw about the address its documents name.
    #[test]
    fn an_event_that_uploads_looks_and_stores_what_it_saw() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Seen);
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "yes");
        let e = ctx.db.pack_seen(id).unwrap().unwrap();
        let row = ctx.db.get(id).unwrap();
        assert_eq!(e.url, row.freshness_pack_url);
        assert!(e.pack_seen.eq_ignore_ascii_case(row.signed_sbp_sha256.as_deref().unwrap()));
        assert_eq!((e.word.as_str(), e.at, e.event_at), ("yes", L3_NOW, L3_NOW));
        // Each answer, in the report and in the store.
        for (answer, word, stored) in [
            (Look::Other, "different", Some("c".repeat(64))),
            (Look::Word("not_found"), "not_found", Some(String::new())),
            (Look::Word("too_big"), "too_big", Some(String::new())),
        ] {
            set_look(&look, answer);
            let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
            assert_eq!(r.pack_seen, word);
            assert_eq!(Some(ctx.db.pack_seen(id).unwrap().unwrap().pack_seen), stored, "{word}");
        }
    }

    /// L1: a network error, or a helper that cannot look, leaves a seen
    /// fact as it was.
    #[test]
    fn a_network_error_does_not_erase_a_seen_fact() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay_safe(&ctx, &mock);
        let before = ctx.db.pack_seen(id).unwrap().unwrap();
        for (answer, word) in [(Look::Word("network"), "network"), (Look::Dies, "helper")] {
            set_look(&look, answer);
            let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
            assert_eq!(r.pack_seen, word);
            let e = ctx.db.pack_seen(id).unwrap().unwrap();
            assert_eq!((e.pack_seen.as_str(), e.at, e.word.as_str()), (before.pack_seen.as_str(), before.at, "yes"), "{word}");
            assert!(card_of(&ctx, id).0, "{word}");
        }
    }

    /// L1: no look when no R2 or Pages address is uploaded to: the
    /// Google channel alone carries the pack itself.
    #[test]
    fn an_event_that_does_not_upload_does_not_look() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = google_relay(&ctx, &mock, false);
        let _look = look_helper(&ctx, &mock, id);
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "");
        assert_eq!(looks(&mock), 0);
        assert_eq!(ctx.db.pack_seen(id).unwrap(), None);
    }

    /// L1: a look that fails never fails the event or its count.
    #[test]
    fn a_failed_look_never_fails_the_event() {
        for answer in [Look::Dies, Look::Word("network"), Look::Word("helper_too_old")] {
            let (ctx, _dir, mock) = l3_ctx();
            let id = mirror_relay(&ctx, &mock);
            let look = look_helper(&ctx, &mock, id);
            set_look(&look, answer.clone());
            let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap_or_else(|e| panic!("{answer:?}: {e}"));
            assert_eq!(r.blocked_reason, "", "{answer:?}");
            assert!(r.succeeded >= r.min_mirrors, "{answer:?}: {r:?}");
        }
    }

    /// L1 (a): the element records the event before the look, so an
    /// event that stops before the look (here the look itself sees the
    /// element) still names its upload time.
    #[test]
    fn an_event_records_itself_before_the_look() {
        let (ctx, _dir, mock) = l3_ctx();
        let id = mirror_relay(&ctx, &mock);
        let db = ctx.db.clone();
        let at_look = Arc::new(std::sync::Mutex::new(None));
        let a2 = at_look.clone();
        let _look = look_helper_with(
            &ctx,
            &mock,
            id,
            Some(Box::new(move || {
                *a2.lock().unwrap() = db.pack_seen(id).unwrap();
            })),
        );
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let e = at_look.lock().unwrap().clone().expect("recorded before the look");
        assert_eq!(e.event_at, L3_NOW);
        assert_eq!(e.url, ctx.db.get(id).unwrap().freshness_pack_url);
    }

    /// KEPT-GOOGLE-REMOVED (P7 a): a Google URL replaced by another is
    /// remembered as a removed refresh address.
    #[test]
    fn a_replaced_google_address_is_remembered() {
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _, ep) = card_relay(&ctx, "not_told", &[GOOGLE_URL]);
        google_took(&ctx, id, ep, 1_700_000_200, true);
        crate::freshness::set_appsscript_endpoint(&ctx, id, "https://script.google.com/macros/s/other/exec").unwrap();
        let gone = ctx.db.removed_refresh_addresses(id).unwrap();
        assert_eq!(gone.len(), 1);
        // The later of the last upload and the row's making (the clock).
        assert_eq!((gone[0].removed_refresh.as_str(), gone[0].at), (GOOGLE_URL, L3_NOW));
        assert!(!card_of(&ctx, id).0);
    }

    /// R2R-2: an upload whose row write changes nothing (the row went
    /// while the upload ran) remembers the address as removed at that
    /// time, so the card cannot call it safe.
    #[test]
    fn an_upload_whose_row_is_gone_is_remembered_as_removed() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        set_look(&look, Look::Seen);
        // R2's row is removed during the upload: the trigger deletes it
        // at the upload's write, which then changes no row.
        ctx.db.with_conn(|c| {
            c.execute_batch(
                "CREATE TRIGGER r2_gone BEFORE UPDATE ON freshness_endpoints WHEN old.kind = 'r2' \
                 BEGIN DELETE FROM freshness_endpoints WHERE id = old.id; SELECT RAISE(IGNORE); END;",
            )
            .unwrap()
        });
        let r2 = r2_row(&ctx, id).public_base_url;
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert!(ctx.db.list_freshness_endpoints(id).unwrap().iter().all(|e| e.kind != "r2"));
        let gone = ctx.db.removed_refresh_addresses(id).unwrap();
        assert!(gone.iter().any(|e| e.removed_refresh == r2 && e.at == L3_NOW), "{gone:?}");
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
    }

    /// R2R-3: a removal while the clock is days ahead drops nothing; set
    /// back, the removed address still counts and an older entry stays.
    #[test]
    fn a_clock_ahead_at_a_removal_drops_nothing() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay_safe(&ctx, &mock);
        let other = "https://older.example.com/f.json";
        ctx.db
            .add_removed_refresh(
                id,
                crate::operator_db::RemovedRefresh { removed_refresh: other.into(), at: L3_NOW - 100 * 3600 },
            )
            .unwrap();
        ctx.clock = Arc::new(|| L3_NOW + 5 * 24 * 3600);
        crate::freshness::delete_endpoint(&ctx, r2_row(&ctx, id).id).unwrap();
        ctx.clock = Arc::new(|| L3_NOW);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let gone = ctx.db.removed_refresh_addresses(id).unwrap();
        assert!(gone.iter().any(|e| e.removed_refresh == other), "{gone:?}");
    }

    /// R2R-8 (1): when the removed address cannot be remembered, the
    /// endpoint is not deleted.
    #[test]
    fn a_removal_that_cannot_be_remembered_keeps_the_endpoint() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay_safe(&ctx, &mock);
        ctx.db.with_conn(|c| {
            c.execute_batch(
                "CREATE TRIGGER no_removed BEFORE UPDATE OF unreleased_addresses_json ON operators WHEN new.unreleased_addresses_json LIKE '%removed_refresh%' BEGIN SELECT RAISE(ABORT, 'no'); END;",
            )
            .unwrap()
        });
        let r2 = r2_row(&ctx, id);
        assert!(crate::freshness::delete_endpoint(&ctx, r2.id).is_err());
        assert!(ctx.db.list_freshness_endpoints(id).unwrap().iter().any(|e| e.id == r2.id));
        assert!(card_of(&ctx, id).0, "nothing changed");
    }

    // ---------------------------------------------------------------
    // Repair 2 of the pack check (reviews RR2-1 to RR2-5) and the lead's
    // answer Q2 of 2026-12-09.
    // ---------------------------------------------------------------

    /// Review RR2-1: a send with a helper that has no `pack-look` stores
    /// `helper_too_old`, and the card reads `none`. After the app is
    /// updated, the app-open pass looks again by itself, and the card turns
    /// safe with no step by the person. Past 72 hours it reads `refresh`,
    /// a step that works, not `none`.
    #[test]
    fn an_updated_helper_clears_the_old_helper_word_at_app_open() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        *mock.addon_reply.lock().unwrap() = None;
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "helper_too_old");
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        // Still the old helper at app open: it fails on this device, the
        // fact and the word stay.
        ctx.clock = Arc::new(|| L3_NOW + 700);
        let before = ctx.db.pack_seen(id).unwrap();
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(rep.packs_seen, 0);
        assert_eq!(ctx.db.pack_seen(id).unwrap(), before);
        // The app is updated: the next pass looks.
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Seen);
        let n = looks(&mock);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (1, n + 1));
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the updated helper looked");

        // The same, with the documents expired: the pass still looks, and
        // the word becomes the step that works.
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay(&ctx, &mock);
        *mock.addon_reply.lock().unwrap() = None;
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let look = look_helper(&ctx, &mock, id);
        set_look(&look, Look::Seen);
        crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the send");
    }

    /// Review RR2-2: `helper_too_old` rules the address out only while the
    /// file is not seen. A seen file whose documents expired reads
    /// `refresh` after a look by an old helper, and a send (old helper
    /// still) makes it safe.
    #[test]
    fn an_old_helper_does_not_hide_a_send_that_works() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, _look) = pointer_relay_safe(&ctx, &mock);
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        *mock.addon_reply.lock().unwrap() = None;
        let row = ctx.db.get(id).unwrap();
        let word = crate::freshness::look_for_pack(
            &ctx,
            id,
            &row.freshness_pack_url,
            &row.signed_sbp_sha256.clone().unwrap_or_default(),
        );
        assert_eq!(word, "helper_too_old");
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "helper_too_old");
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "a send with an old helper");
    }

    /// Review RR2-4, the floor half of W-1: Google beside R2 and Pages, the
    /// signed pack no longer at hand, the documents expired. A send would
    /// upload an empty container to the channel, so the word is `none`
    /// before and after it, never `refresh`.
    #[test]
    fn google_beside_pointers_with_no_pack_at_hand_does_not_ask_for_a_send() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        google_channel(&ctx, id);
        set_look(&look, Look::Seen);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()), "Google and pointers, all sent");
        assert_old_rule_holds(&ctx, id, "all sent");
        std::fs::remove_file(crate::freshness::default_signed_pack_path(&ctx, id)).unwrap();
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "no pack at hand, expired");
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "after a send");
        assert_old_rule_holds(&ctx, id, "after a send");
    }

    /// Review RR2-5: the pack is read and hashed once per verdict, and
    /// every fact the verdicts use is the one the four separate reads gave
    /// before (at hand, past its end date, changed, within the phone's
    /// cap). The verdict functions read only these facts, so equal facts
    /// give equal verdicts.
    #[test]
    fn reading_the_pack_once_gives_the_facts_four_reads_gave() {
        use sha2::Digest;
        use std::io::Write;
        // The rules as they stood before this repair, one read each.
        fn old(ctx: &WizardCtx, id: i64) -> (bool, bool, bool, bool) {
            let want = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap_or_default();
            let path = crate::freshness::default_signed_pack_path(ctx, id);
            let matches = !want.is_empty()
                && matches!(
                    crate::freshness::check_signed_pack(&path, &want),
                    crate::freshness::SignedPackCheck::Matches
                );
            let at_hand = matches
                && crate::relay_identity::signed_pack_expires_at(&path).is_none_or(|end| end > (ctx.clock)());
            let expired = matches
                && crate::relay_identity::signed_pack_expires_at(&path).is_some_and(|end| end <= (ctx.clock)());
            let changed = !want.is_empty()
                && matches!(
                    crate::freshness::check_signed_pack(&path, &want),
                    crate::freshness::SignedPackCheck::Changed { .. }
                );
            let hands_over = at_hand
                && std::fs::metadata(&path).is_ok_and(|m| m.len() <= crate::freshness::PHONE_PACK_MAX_BYTES);
            (at_hand, expired, changed, hands_over)
        }
        let zip_with = |end: &str| {
            let opt = zip::write::FileOptions::default().compression_method(zip::CompressionMethod::Stored);
            let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
            zw.start_file("manifest.json", opt).unwrap();
            zw.write_all(format!(r#"{{"bundle":{{"id":"b","expires_at":"{end}"}}}}"#).as_bytes()).unwrap();
            zw.finish().unwrap().into_inner()
        };
        let (ctx, _dir, _mock) = l3_ctx();
        let id = make_provisioned_op(&ctx);
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        let path = crate::freshness::default_signed_pack_path(&ctx, id);
        let sha = |b: &[u8]| hex::encode(sha2::Sha256::digest(b));
        let big = vec![7u8; (crate::freshness::PHONE_PACK_MAX_BYTES + 1) as usize];
        let cases: Vec<(&str, Option<Vec<u8>>, Option<String>)> = vec![
            ("no hash recorded, a file", Some(b"x".to_vec()), None),
            ("hash recorded, no file", None, Some("a".repeat(64))),
            ("matches, no end date", Some(b"a small pack".to_vec()), Some(sha(b"a small pack"))),
            ("matches, in date", Some(zip_with("2030-01-01T00:00:00Z")), None),
            ("matches, past its end date", Some(zip_with("2023-01-01T00:00:00Z")), None),
            ("another file", Some(b"another file".to_vec()), Some(sha(b"the signed one"))),
            ("over the phone's cap", Some(big.clone()), Some(sha(&big))),
        ];
        for (case, file, want) in cases {
            let _ = std::fs::remove_file(&path);
            if let Some(b) = &file {
                std::fs::write(&path, b).unwrap();
            }
            let want = want.unwrap_or_else(|| file.as_deref().map(sha).unwrap_or_default());
            if case.starts_with("no hash") {
                ctx.db.with_conn(|c| c.execute("UPDATE operators SET signed_sbp_sha256 = NULL WHERE id = ?1", [id]).unwrap());
            } else {
                ctx.db.record_signed_sbp(id, &want, "rp", 1_700_000_100).unwrap();
            }
            let now = signed_pack_of(&ctx, id);
            assert_eq!((now.at_hand(), now.expired, now.changed, now.hands_over()), old(&ctx, id), "{case}");
        }
    }

    /// A helper that answers the note verbs as [`note_helper`] does and
    /// `pack-look` for relay `id` as the returned cell says.
    fn note_and_look_helper(ctx: &WizardCtx, mock: &MockRunner, id: i64) -> Arc<std::sync::Mutex<Look>> {
        let _ = note_helper(mock, None, None);
        let mut notes = mock.addon_reply.lock().unwrap().take().unwrap();
        let answer = look_helper(ctx, mock, id);
        let mut look = mock.addon_reply.lock().unwrap().take().unwrap();
        *mock.addon_reply.lock().unwrap() = Some(Box::new(move |args, stdin| {
            if args.first().map(String::as_str) == Some("pack-look") {
                look(args, stdin)
            } else {
                notes(args, stdin)
            }
        }));
        answer
    }

    const NOTE_PACK_URL: &str = "https://packs.example.com/operator-1.sbp";

    /// A note-only relay (no refresh address), whose current pack is small
    /// and at hand, with one kept address; the note's last write named the
    /// download address without the pack inside (`detail` is merged over
    /// a good row of that kind).
    fn note_names_relay(ctx: &WizardCtx, detail: serde_json::Value) -> (i64, String) {
        let (id, sha) = note_only_card_relay(ctx);
        crate::freshness::set_pack_url(ctx, id, NOTE_PACK_URL).unwrap();
        let mut d = serde_json::json!({"owner":"o","repo":"r","carried_document":true,"carried_pack_sha":sha,
            "carried_pack_inside":false,"carried_pack_url":NOTE_PACK_URL,"epoch":crate::addon_notes::epoch_at((ctx.clock)())});
        for (k, v) in detail.as_object().unwrap() {
            d[k] = v.clone();
        }
        note_row(ctx, id, d);
        (id, sha)
    }

    fn seen_at(ctx: &WizardCtx, id: i64, sha: &str, url: &str) {
        ctx.db
            .set_pack_seen(
                id,
                &crate::operator_db::PackSeen {
                    pack_seen: sha.into(),
                    url: url.into(),
                    at: (ctx.clock)(),
                    word: "yes".into(),
                    ..Default::default()
                },
            )
            .unwrap();
    }

    /// Lead answer Q2 of 2026-12-09: a GitHub note that only names the
    /// download address brings the pack while the pack is seen there,
    /// under the pointers' fact (current hash, current address). Not seen:
    /// not confirmed, and the word is `pack` while the file step can work.
    /// Seen for an older signing, or at another address, or a note that
    /// names another address: not confirmed.
    #[test]
    fn a_note_that_names_the_download_address_counts_while_the_pack_is_seen() {
        let (ctx, _dir, _mock) = l3_ctx();
        // Not seen: never confirms; the file step works, so `pack`.
        let (id, sha) = note_names_relay(&ctx, serde_json::json!({}));
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "not seen");
        assert_old_rule_holds(&ctx, id, "not seen");
        // Seen: confirmed, and the rule at 2f4a550 confirmed too.
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()), "seen");
        assert!(old_confirmed(&ctx, id, Some(&[] as &[String])), "the rule at 2f4a550 confirmed a written note");
        // Seen for an older signing.
        seen_at(&ctx, id, &"e".repeat(64), NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "seen for another pack");
        // Seen at another address.
        seen_at(&ctx, id, &sha, "https://other.example.com/operator-1.sbp");
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()), "seen at another address");
        // Seen at the current address, but the note names another one:
        // the file step is done, a send writes the note again (review
        // WAIT-PACK-SEEN), so `refresh`, not `pack`.
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) =
            note_names_relay(&ctx, serde_json::json!({"carried_pack_url":"https://old.example.com/operator-1.sbp"}));
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()), "the note names another address");
        // A row of an older build names no address.
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_names_relay(&ctx, serde_json::json!({"carried_pack_url":""}));
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()), "no address recorded");
        assert_old_rule_holds(&ctx, id, "no address recorded");
        // A new signing after the note: the note is for another pack.
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_names_relay(&ctx, serde_json::json!({}));
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert!(card_of(&ctx, id).0);
        let bytes = b"the next signed pack".to_vec();
        let next = {
            use sha2::Digest;
            hex::encode(sha2::Sha256::digest(&bytes))
        };
        std::fs::write(crate::freshness::default_signed_pack_path(&ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &next, "rp-next", 1_700_000_200).unwrap();
        assert!(!card_of(&ctx, id).0, "a new signing");
        // No step can put the file there: `none`.
        for (case, url) in [("no download address", ""), ("a local address", "https://100.100.1.2/operator-1.sbp")] {
            let (ctx, _dir, _mock) = l3_ctx();
            let (id, _) = note_names_relay(&ctx, serde_json::json!({}));
            ctx.db.set_freshness_pack_url(id, url).unwrap();
            assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "{case}");
        }
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, _) = note_names_relay(&ctx, serde_json::json!({}));
        std::fs::remove_file(crate::freshness::default_signed_pack_path(&ctx, id)).unwrap();
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()), "no pack at hand");
    }

    /// Review S-2: a stored seen element at an address no phone can use (an
    /// earlier build's rule let 100.64.0.0/10 through) does not make the
    /// note, or an R2 address, bring the pack. No step can put a file there
    /// a phone takes, so `none`.
    #[test]
    fn a_seen_file_at_an_address_no_phone_can_use_counts_for_nothing() {
        const LOCAL: &str = "https://100.100.1.2/operator-1.sbp";
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_names_relay(&ctx, serde_json::json!({"carried_pack_url":LOCAL}));
        ctx.db.set_freshness_pack_url(id, LOCAL).unwrap();
        seen_at(&ctx, id, &sha, LOCAL);
        assert_eq!(card_of(&ctx, id), (false, "none".to_string()));
        let row = ctx.db.get(id).unwrap();
        let eps = ctx.db.list_freshness_endpoints(id).unwrap();
        assert!(!pack_facts(&ctx, id, &row, &eps, &signed_pack_of(&ctx, id)).file_seen);
        // The same element at a usable address counts.
        let (ctx, _dir, _mock) = l3_ctx();
        let (id, sha) = note_names_relay(&ctx, serde_json::json!({}));
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
    }

    /// Review RR2-5-PER-ENTRY: the card reads the row and the pack once
    /// for all its kept addresses, and each entry gets the verdict a read
    /// of its own gives.
    #[test]
    fn one_read_per_card_gives_each_entry_its_own_verdict() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = pointer_relay(&ctx, &mock);
        let r2 = r2_row(&ctx, id).public_base_url;
        for (n, files, note_on, kind) in [
            (1, Some(vec![]), false, "not_told"),
            (2, Some(vec![r2.clone()]), false, "not_told"),
            (3, None, false, "not_told"),
            (4, Some(vec!["https://gone.example.com/f.json".to_string()]), false, "not_told"),
            (5, Some(vec![]), true, "not_told"),
            (6, Some(vec![]), false, "undo_failed"),
            (7, Some(vec![]), false, "leaked_new"),
        ] {
            ctx.db
                .add_kept_address(
                    id,
                    crate::operator_db::KeptAddress {
                        kept: kind.into(),
                        ip: format!("203.0.113.{}", 100 + n),
                        fip_id: format!("fip-{n}"),
                        at: 1,
                        files_mirrors: files,
                        note_on,
                        ..Default::default()
                    },
                )
                .unwrap();
        }
        let check = |ctx: &WizardCtx, case: &str| -> Vec<(bool, String)> {
            let card = kept_address_summaries(ctx, id).unwrap();
            let kept = ctx.db.kept_addresses(id).unwrap();
            assert_eq!(card.len(), kept.len(), "{case}");
            for (c, k) in card.iter().zip(&kept) {
                let (confirmed, wait, _) = kept_verdict(ctx, id, k);
                assert_eq!(c.ip, k.ip);
                assert_eq!(
                    (c.safe_to_release, c.wait_on.as_str()),
                    (kept_is_safe(&k.kept, confirmed), kept_wait_on(&k.kept, wait)),
                    "{case}: {}",
                    k.ip
                );
            }
            card.into_iter().map(|c| (c.safe_to_release, c.wait_on)).collect()
        };
        let a = check(&ctx, "not seen");
        set_look(&look, Look::Seen);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        let b = check(&ctx, "seen");
        assert_ne!(a, b, "the states differ, so the check compared something");
        ctx.clock = Arc::new(|| L3_NOW + 73 * 3600);
        check(&ctx, "documents expired");
        std::fs::remove_file(crate::freshness::default_signed_pack_path(&ctx, id)).unwrap();
        check(&ctx, "no pack at hand");
    }

    /// Review WAIT-PACK-SEEN, end to end: the file is already seen at the
    /// download address, but the note names another address. The word is
    /// `refresh`, and following it (one send, nothing else) ends at safe.
    #[test]
    fn a_note_naming_another_address_beside_a_seen_file_asks_for_a_send() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = note_names_e2e_relay(&ctx, &mock);
        let sha = ctx.db.get(id).unwrap().signed_sbp_sha256.unwrap();
        let row = crate::addon_notes::note_switch(&ctx, id).unwrap();
        let mut v = row.detail.clone();
        v["carried_pack_url"] = "https://old.example.com/operator-1.sbp".into();
        crate::addons::set_detail(&ctx, row.id, &v).unwrap();
        seen_at(&ctx, id, &sha, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (false, "refresh".to_string()));
        assert_old_rule_holds(&ctx, id, "before the send");
        set_look(&look, Look::Seen);
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "yes");
        assert_eq!(crate::addon_notes::ready_gittag_detail(&ctx, id).unwrap().carried_pack_url, NOTE_PACK_URL);
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the send");
    }

    /// A relay with only the GitHub note, whose pack (70 000 bytes) does
    /// not fit the note, so the note names the download address; one kept
    /// address. One send ran and its look found no file there.
    fn note_names_e2e_relay(ctx: &WizardCtx, mock: &MockRunner) -> (i64, Arc<std::sync::Mutex<Look>>) {
        use sha2::Digest;
        let id = make_provisioned_op(ctx);
        put_on_floating_ip(ctx, id, "fip-new", "198.51.100.8");
        // Over the note's 64 KiB, under the phone's 8 MiB.
        let bytes = vec![9u8; 70_000];
        let sha = hex::encode(sha2::Sha256::digest(&bytes));
        std::fs::create_dir_all(&ctx.staging_dir).unwrap();
        std::fs::write(crate::freshness::default_signed_pack_path(ctx, id), &bytes).unwrap();
        ctx.db.record_signed_sbp(id, &sha, "rp-c", 1_700_000_100).unwrap();
        crate::freshness::set_pack_url(ctx, id, NOTE_PACK_URL).unwrap();
        note_switch_on(ctx, id);
        gh_key(ctx);
        ctx.db
            .add_kept_address(
                id,
                crate::operator_db::KeptAddress {
                    kept: "not_told".into(),
                    ip: "203.0.113.5".into(),
                    fip_id: "fip-old".into(),
                    at: 1,
                    files_mirrors: Some(Vec::new()),
                    note_on: true,
                    ..Default::default()
                },
            )
            .unwrap();
        let look = note_and_look_helper(ctx, mock, id);
        let r = crate::freshness::publish(ctx, id, &mut |_| {}).unwrap();
        let d = crate::addon_notes::ready_gittag_detail(ctx, id).unwrap();
        assert_eq!((d.carried_pack_inside, d.carried_pack_url.as_str()), (Some(false), NOTE_PACK_URL));
        assert_eq!(r.pack_seen, "not_found", "the send looked");
        assert_eq!(card_of(ctx, id), (false, "pack".to_string()));
        assert_old_rule_holds(ctx, id, "not there yet");
        (id, look)
    }

    /// Q2, end to end on a relay with only the GitHub note: the pack does
    /// not fit the note, so the note names the download address. The send
    /// looks there (L1). Following the word `pack` (put the file there,
    /// send) ends at safe, and a plain give-back looks again (L3).
    #[test]
    fn following_pack_on_a_note_that_names_the_address_ends_at_safe() {
        let (ctx, _dir, mock) = l3_ctx();
        let (id, look) = note_names_e2e_relay(&ctx, &mock);
        // The person puts the file there and sends.
        set_look(&look, Look::Seen);
        let r = crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(r.pack_seen, "yes");
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "seen");
        // L3: the give-back looks again; another file there refuses it.
        set_look(&look, Look::Other);
        let n = looks(&mock);
        let e = release_kept_address(&ctx, id, "203.0.113.5", false).unwrap_err();
        assert!(e.to_string().starts_with(&format!("{E_ADDRESS_STILL_NEEDED}: look=different: ")), "{e}");
        assert_eq!(looks(&mock), n + 1);
        assert!(mock.release_fip_calls.lock().unwrap().is_empty());
        assert_eq!(card_of(&ctx, id), (false, "pack".to_string()));
        set_look(&look, Look::Seen);
        crate::freshness::publish(&ctx, id, &mut |_| {}).unwrap();
        assert_eq!(release_kept_address(&ctx, id, "203.0.113.5", false).unwrap().code, "released");
    }

    /// Q2 at the move: the note names the download address without the
    /// pack inside. THIS event's look decides, as for R2 and Pages: the
    /// file there gives the old address back at once (where the rule at
    /// 2f4a550 did too); no file keeps it.
    #[test]
    fn a_move_whose_note_names_the_address_follows_its_own_look() {
        for (answer, given_back) in [(Look::Seen, true), (Look::Word("not_found"), false), (Look::Word("network"), false)] {
            let (ctx, _dir, mock) = l3_ctx();
            let _ = sign_freshness_helper(&mock);
            let id = signed_note_relay(&ctx, &mock);
            let look = note_and_look_helper(&ctx, &mock, id);
            set_look(&look, answer.clone());
            gh_key(&ctx);
            crate::freshness::set_pack_url(&ctx, id, NOTE_PACK_URL).unwrap();
            let pack = crate::freshness::default_signed_pack_path(&ctx, id);
            let out = rotate_execute(
                &ctx,
                id,
                RotateExecuteInput {
                    level: "L3".into(),
                    reason: "ip burned".into(),
                    new_floating_ip_id: Some("fip-new".into()),
                    ..Default::default()
                },
                &mut |ev| {
                    // The pack cannot ride inside the note (see
                    // a_move_whose_note_only_names_the_pack_address_keeps_the_old_address).
                    if ev.step == "sign_freshness_done" {
                        std::fs::write(&pack, b"not the signed pack").unwrap();
                    }
                },
            )
            .unwrap_or_else(|e| panic!("{answer:?}: {e}"));
            assert_eq!(out.note_outcome, "written", "{answer:?}");
            assert_eq!(looks(&mock), 1, "{answer:?}: the move looked once");
            let released = !mock.release_fip_calls.lock().unwrap().is_empty();
            assert_eq!(released, given_back, "{answer:?}");
            if given_back {
                assert!(kept_of(&ctx, id).is_empty(), "{answer:?}");
                assert!(old_confirmed(&ctx, id, None), "{answer:?}: the rule at 2f4a550 gave it back too");
            } else {
                assert_eq!(kept_of(&ctx, id), kept("not_told"), "{answer:?}");
                assert_eq!(out.prior_address_kept_why, "note_no_pack", "{answer:?}");
            }
        }
    }

    /// Q2, L2: after the send that found no file, the person puts the file
    /// at the download address without sending. The app-open pass looks
    /// (10 minutes on), and the card turns safe.
    #[test]
    fn the_app_open_pass_looks_for_a_note_that_names_the_address() {
        let (mut ctx, _dir, mock) = l3_ctx();
        let (id, look) = note_names_e2e_relay(&ctx, &mock);
        set_look(&look, Look::Seen);
        let n = looks(&mock);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (0, n), "not within 10 minutes");
        ctx.clock = Arc::new(|| L3_NOW + 700);
        let rep = crate::addon_notes::tick(&ctx).unwrap();
        assert_eq!((rep.packs_seen, looks(&mock)), (1, n + 1));
        assert_eq!(card_of(&ctx, id), (true, "none".to_string()));
        assert_old_rule_holds(&ctx, id, "after the pass");
    }
}
