//! Wave 3 Step 8 — the publisher-app half of remote pack replacement.
//!
//! # What this is for
//!
//! Every rung of the rotation ladder used to end the same way: the
//! publisher hand-delivers a file to every recipient. Under the exact
//! conditions a rotation is *for* — a blackout, a burned address —
//! hand delivery is the thing that does not work. A freshness document
//! is the way out: a small signed JSON blob on ordinary static hosting
//! that says "the pack you are holding has been replaced; here is the
//! digest of the new one". The recipient's fetcher
//! (`core/refresh/relaypack.go`) verifies it against the publisher root
//! key (or the FRP-7.5 sub-key chain) and swaps the pack with nobody
//! touching a phone.
//!
//! # What is published, and what a recipient does with it
//!
//! The digest this module publishes is `signed_sbp_sha256`: the digest
//! of `bind-and-sign`'s own output. That file is the **signed,
//! credential-less pack** — it says where the relay is and what proves
//! it is the relay (each route's signed endpoint: address, port, TLS key
//! pin, REALITY public key), and holds nobody's credentials. It is
//! therefore safe to put on a public URL, and it is the ONLY file that
//! may be: a file minted for a person (`users-pack-sbp[x]`) carries
//! that person's access and must never be hosted.
//!
//! A recipient's app does not *replace* its pack with that file — that
//! was the defect this channel shipped with: every polling phone
//! swapped a working pack for one that could not connect. It **merges**
//! it: for each route it already holds credentials for, it keeps the
//! credentials and takes the new signed endpoint
//! (`bundle/go/importer/endpoint_plan.go`). So what this channel can and
//! cannot deliver follows from what a rotation changes:
//!
//! | rotation | changes | who still needs a new file |
//! |---|---|---|
//! | cover name (L2) | the signed endpoint | **nobody** — apps repair themselves |
//! | address (L3) | the signed endpoint | **nobody** |
//! | one person's access (L1) | that person's credentials | **that person** |
//! | rebuild (L4–L6) | everything, credentials included | **everyone** |
//!
//! Credentials are never published, so the last two rows cannot be made
//! to heal over this channel, and the UI copy (`pub.fresh.*`) says so
//! instead of promising that "changes to this relay fix themselves".
//! [`needs_new_file`] is the machine-readable form of the table.
//!
//! Because the published digest must be the digest of the file that is
//! actually uploaded, [`publish`] checks the signed file it can see
//! against the stored digest and refuses when they differ
//! (`blocked_reason = "signed_pack_changed"`): a note naming a file
//! that is not the one on the URL is refused by every recipient, and a
//! green "published" tick over that is the silent failure this module
//! exists to prevent.
//!
//! # Division of labour — read this before adding an uploader here
//!
//! The document is built, signed and **uploaded** by
//! `daal-deploy publish-freshness`. The R2 SigV4 signer
//! (`publisher/deploy/freshness/backends/r2`), the GitHub Pages
//! contents-API uploader, and `freshness.PublishAll`'s
//! "fewer-than-MinMirrors is a failure" rule all live there and are
//! tested there.
//!
//! **This module deliberately contains no HTTP client and no SigV4.**
//! An earlier draft of this file carried a full Rust SigV4
//! implementation plus a rustls HTTP client; it was deleted rather than
//! shipped. Two implementations of one wire format is how a signature
//! mismatch becomes an opaque 403 during the one hour a publisher
//! cannot afford to debug, and a second TLS stack with a second root
//! store in a censorship tool is a liability, not redundancy.
//!
//! What is genuinely this side's problem, and is therefore what this
//! module does:
//!
//!   1. **Custody.** An R2 secret access key and a GitHub PAT are cloud
//!      WRITE credentials — whoever holds one can replace the document
//!      every recipient trusts. They belong in [`DeviceCustody`]
//!      alongside the publisher's signing key, never in the operator
//!      record (which is a plaintext JSON blob copied into staging
//!      files on every rotation) and never in a log line or a progress
//!      event. The CLI takes them only as `--…-file` paths, so this
//!      module is the thing that decrypts from custody, writes a
//!      mode-0600 tempfile, and wipes + unlinks it in every exit path
//!      including the failure ones. That is the same treatment the
//!      Ed25519 signing key already gets on this route.
//!   2. **Configuration.** Which providers this publisher holds
//!      accounts with. The CLI is stateless; the operator's answer has
//!      to be stored somewhere and this app is the only thing with a
//!      database.
//!   3. **The honesty ledger.** What actually happened on the last
//!      publish, per provider, from a real result rather than from
//!      "we tried". See [`FreshnessEndpointSummary::last_publish_ok`].
//!
//! # Why N endpoints, and why the count is of PROVIDERS
//!
//! A freshness URL is a fixed URL baked into a signed pack. It has the
//! same shelf life as any other fixed endpoint and arguably shorter: it
//! is small, unique and pollable, and a censor who obtains one
//! recipient's pack has the URL every other recipient of that publisher
//! will poll. One endpoint is a countdown, not a design.
//!
//! So the publisher configures several, and the unit of independence is
//! the *provider*, not the row: two R2 buckets in one Cloudflare
//! account die together the day Cloudflare is nationally blocked. This
//! module enforces one endpoint per provider (`UNIQUE(operator_id,
//! kind)` in V013) so the count the UI shows cannot be inflated by
//! adding a second bucket. `freshness.MinMirrors` (2) is mirrored here
//! as [`MIN_MIRRORS`]; below it, packs are signed with no freshness
//! path at all rather than with a single point of failure, and the UI
//! says exactly that.
//!
//! # What an observer learns from a freshness fetch
//!
//! Honest accounting, because the answer is "more than nothing", and
//! the UI copy is written from this list:
//!
//!   * **Cadence.** The fetch is scheduler-driven, so a network
//!     observer sees a periodic small HTTPS GET to a static host. The
//!     rhythm is the fingerprint; the payload is not.
//!   * **Correlation — the real cost.** Every recipient of one
//!     publisher polls the same URLs. An observer with server-side or
//!     provider-side visibility can therefore enumerate that
//!     publisher's readership by source IP. Nothing at this layer
//!     removes that. It is why the guidance in the UI is to point the
//!     mirrors at a host that serves other traffic — a Pages site with
//!     a real site on it, a CDN path in front of an ordinary domain —
//!     rather than a bespoke bucket hostname whose only visitors are
//!     Daal recipients.
//!   * **Size and change.** The document is a few hundred bytes and
//!     changes only when a rotation happens, so object size or ETag
//!     movement leaks "a rotation happened" to a passive observer
//!     without breaking TLS. That is a leak about the publisher, not
//!     about any recipient.
//!   * **Interaction with fail-closed refresh.** Wave 1 made refresh
//!     fail closed while a tunnel is up: the device does not fetch a
//!     freshness document through the tunnel it is trying to repair.
//!     In practice the GET therefore happens on the bare network. That
//!     is what makes the correlation above visible to the local ISP —
//!     and it is also the only reason the mechanism works at all when
//!     the tunnel is already dead, which is the case it exists for.
//!     Both halves are real and the UI states both.
//!
//! When every mirror is blocked, the layer below is the
//! bootstrap-pointer envelope (`core/bootstrap/pointer_rotation.go`),
//! not a hard-coded host. Nothing in this module hard-codes a hostname.

use std::path::{Path, PathBuf};

use serde::{Deserialize, Serialize};
use zeroize::Zeroize;

use crate::cli_bridge::{
    FreshnessUploadArgs, ProgressEvent, PublishFreshnessArgs, SignFreshnessArgs, SignFreshnessFail,
    NOTE_DOCUMENT_TTL_HOURS,
};
use crate::commands::{custody_get_string, custody_put, Result, WizardCtx, WizardError};
use crate::operator_db::FreshnessEndpointRow;

/// Mirrors `publisher/deploy/freshness.MinMirrors`. Two is not
/// "enough"; it is the smallest number for which the word "fallback"
/// means anything. Kept in sync by
/// `min_mirrors_matches_the_go_contract` below, which fails loudly if
/// the Go constant moves — the two are a contract, not a coincidence.
pub const MIN_MIRRORS: usize = 2;

/// Mirrors `publisher/deploy/freshness.MaxSupersedes`: how many prior
/// relay_pack_ids one document may claim to succeed.
///
/// The list is what lets a rotation reach recipients at all — the pack
/// id is derived from provider|server_id|region|public_ip|families, so
/// every rung above L2 renames the pack, and a recipient matching on
/// the id it holds would otherwise reject the document that repairs it.
/// A recipient more than this many pack ids behind is past what a
/// freshness document can fix, and needs a new file: the bootstrap
/// pointer layer that once caught them is gone (wave 1).
pub const MAX_SUPERSEDES: i64 = 16;

/// Provider labels this build knows how to upload to. The label must
/// match the one the pack's MirrorSet uses, or recipients poll a URL
/// nobody writes to.
pub const KIND_R2: &str = "r2";
pub const KIND_GHPAGES: &str = "ghpages";
/// The Google update channel (optional add-on 3, `addon_google`). Its
/// row is made and removed only by the add-on: the URL comes from the
/// setup, and its one secret (the write key) belongs to the add-on row,
/// so this table holds no alias for it.
pub const KIND_APPSSCRIPT: &str = "appsscript";

/// The two-mirror rule with its one exception (owner decision D-3,
/// `freshness.MeetsMirrorFloor` in Go): a set whose only provider is
/// `appsscript` is accepted alone. `kinds` are distinct.
pub fn meets_mirror_floor(kinds: &[&str]) -> bool {
    kinds.len() >= MIN_MIRRORS || (kinds.len() == 1 && kinds[0] == KIND_APPSSCRIPT)
}

/// The address rule of a download address a phone can fetch (D-P1, S-3,
/// PL-2). The same rule as `packlook.Usable` in the helper; both test
/// suites read one table of cases
/// (publisher/deploy/freshness/backends/packlook/testdata/addresses.json).
///
/// It starts with `https://`; every byte is 0x21 to 0x7E; no `#`; every
/// `%` is followed by two hex digits; the host part (up to the first `/`
/// or the end) is `name` or `name:port`, the name of ASCII letters,
/// digits, `.` and `-`, the port 1 to 65535 in digits, and not
/// `localhost` or a loopback, private, link-local, unspecified or
/// 100.64.0.0/10 IP literal (one trailing dot removed first). No label is
/// empty, and a name whose last label is all digits or starts with `0x`
/// must be a plain dotted quad. A phone sends
/// every byte after the host as it is, so an address outside this rule
/// is one where a look and a phone may not ask the same thing.
pub fn pack_address_usable(address: &str) -> bool {
    let Some(rest) = address.strip_prefix("https://") else { return false };
    let b = address.as_bytes();
    for (i, &c) in b.iter().enumerate() {
        if !(0x21..=0x7E).contains(&c) || c == b'#' {
            return false;
        }
        if c == b'%' && !(i + 2 < b.len() && b[i + 1].is_ascii_hexdigit() && b[i + 2].is_ascii_hexdigit()) {
            return false;
        }
    }
    let host_part = rest.split('/').next().unwrap_or("");
    let (name, port) = match host_part.split_once(':') {
        Some((n, p)) => (n, Some(p)),
        None => (host_part, None),
    };
    if let Some(p) = port {
        if p.is_empty() || p.len() > 5 || !p.bytes().all(|c| c.is_ascii_digit()) {
            return false;
        }
        match p.parse::<u32>() {
            Ok(n) if (1..=65535).contains(&n) => {}
            _ => return false,
        }
    }
    if name.is_empty() || !name.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'.' || c == b'-') {
        return false;
    }
    // A host only this device's own network reaches (review H-2): a look
    // there could see a file no phone in Iran can fetch. The helper also
    // refuses such an address after the name is resolved.
    let lower = name.trim_end_matches('.').to_ascii_lowercase();
    if lower == "localhost" || lower.ends_with(".localhost") {
        return false;
    }
    // One trailing dot is the same name in DNS (review ADDR-NUMERIC-FORMS):
    // 127.0.0.1. is a loopback literal too. An empty label is no name.
    let bare = name.strip_suffix('.').unwrap_or(name);
    if bare.split('.').any(str::is_empty) {
        return false;
    }
    // A name whose last label is a number is an IPv4 address to a system
    // resolver and to a browser, in forms like 127.1, 2130706433,
    // 0x7f.0.0.1 or 010.0.0.1. Only a plain dotted quad is checked here,
    // so every other numeric form is refused: a look there answers
    // `network` forever and the card would wait on a step that cannot work.
    let last = bare.rsplit('.').next().unwrap_or("");
    let ends_in_number = (last.len() >= 2 && last[..2].eq_ignore_ascii_case("0x"))
        || (!last.is_empty() && last.bytes().all(|c| c.is_ascii_digit()));
    if ends_in_number && (bare.parse::<std::net::Ipv4Addr>().is_err() || bare.matches('.').count() != 3) {
        return false;
    }
    if let Ok(ip) = bare.parse::<std::net::Ipv4Addr>() {
        // 100.64.0.0/10, shared address space (review RR2-3): carrier NAT
        // and Tailscale tailnets, whose hosts get public certificates.
        let shared = ip.octets()[0] == 100 && ip.octets()[1] & 0xc0 == 64;
        if ip.is_loopback() || ip.is_private() || ip.is_link_local() || ip.is_unspecified() || shared {
            return false;
        }
    }
    true
}

/// How long a refresh document lives after its upload, in seconds:
/// `DefaultTTL` (72 hours) of publisher/deploy/freshness/document.go.
/// Nothing uploads again by itself, so on the card an address took the
/// update only while the document of its last upload is alive (S-1).
pub const MIRROR_DOCUMENT_TTL_SECS: i64 = 72 * 3600;

/// The phone's cap on a pack body, in bytes: `maxFreshnessBundleBytes` in
/// core/refresh/relaypack_refresh.go, `MaxPack` in the helper's packlook.
/// A signed pack over it is one no look and no phone takes, so the card
/// must not ask the person to put it at the download address (W-4).
pub const PHONE_PACK_MAX_BYTES: u64 = 8 << 20;

fn distinct_kinds(rows: &[FreshnessEndpointRow]) -> Vec<&str> {
    let mut kinds: Vec<&str> = rows.iter().map(|r| r.kind.as_str()).collect();
    kinds.sort_unstable();
    kinds.dedup();
    kinds
}

/// What the operator fills in to add one endpoint. Credentials are in
/// this struct only on the way *in*; they are moved into custody and
/// zeroed before it is dropped, and no field of it is ever persisted
/// or serialised back to the UI.
/// `serde(default)` is load-bearing, not tidiness: the UI sends only
/// the fields the chosen provider needs, so a missing `gh_owner` on an
/// R2 form must deserialise to "" rather than failing the whole IPC
/// call with `missing field`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct FreshnessEndpointInput {
    /// "r2" | "ghpages".
    pub kind: String,
    /// Recipient-facing HTTPS URL of the freshness document itself.
    pub public_url: String,
    // --- r2 ---
    pub account_id: String,
    pub bucket: String,
    pub object_key: String,
    pub access_key_id: String,
    /// R2 S3-compatible secret access key. Goes straight to custody.
    pub secret_access_key: String,
    // --- ghpages ---
    pub gh_owner: String,
    pub gh_repo: String,
    pub gh_path: String,
    pub gh_branch: String,
    /// Fine-grained PAT with Contents: Read+Write. Goes to custody.
    pub gh_pat: String,
}

/// One configured endpoint as the UI sees it. Contains no credential
/// and never can: the credential's only representation here is the
/// boolean [`Self::has_credential`], derived from a custody probe.
#[derive(Debug, Clone, Serialize)]
pub struct FreshnessEndpointSummary {
    pub id: i64,
    pub kind: String,
    pub public_url: String,
    /// Human-readable target, e.g. "bucket/key" or "owner/repo@branch".
    /// Enough for the operator to tell two endpoints apart without
    /// exposing anything that is not already in the public URL.
    pub target: String,
    pub has_credential: bool,
    /// 0 = never published. Rendered as "never published", never as
    /// "fine".
    pub last_publish_at_unix: i64,
    /// True ONLY when the provider returned success for this endpoint
    /// on the last attempt. This is the single field the UI may use to
    /// claim a publish worked.
    pub last_publish_ok: bool,
    /// The provider's own words on the last failure ("Bad credentials",
    /// "SignatureDoesNotMatch"). Shown verbatim: paraphrasing it into
    /// something friendly is how a publisher spends an hour on a typo.
    pub last_publish_detail: String,
    pub last_published_url: String,
}

/// Everything the freshness panel needs in one call.
#[derive(Debug, Clone, Serialize)]
pub struct FreshnessStatus {
    pub endpoints: Vec<FreshnessEndpointSummary>,
    /// Distinct provider count — NOT `endpoints.len()`. This is the
    /// number the "single point of censorship" warning is computed
    /// from.
    pub distinct_providers: i64,
    pub min_mirrors: i64,
    /// URL where the re-signed `.sbp` itself will be downloadable. The
    /// freshness document points at it, so without it there is nothing
    /// to point at and no document can be built.
    pub pack_url: String,
    /// The mirror list that is baked into the pack recipients are
    /// holding RIGHT NOW, as "provider=url" strings. Empty means the
    /// distributed packs have no refresh path — which is true of every
    /// pack signed before this feature existed, and is the difference
    /// between a rotation that heals itself and one that needs a
    /// courier. Never inferred from `endpoints`: configuring a mirror
    /// today does not change a bundle somebody imported last month.
    pub mirrors_in_pack: Vec<String>,
    /// Unix seconds of the signature on the pack described by
    /// `mirrors_in_pack`. Lets the UI say "anything you handed out
    /// before <date> will not repair itself".
    pub pack_signed_at_unix: i64,
    /// The only provider is the Google update channel (D-3): accepted
    /// alone. The floor and the download-address step read it; the card
    /// says a Google suspension then stops updates only when no note
    /// carries the update too (`notes_ready`).
    pub google_only: bool,
    /// The relay's GitHub note carries the update too, so updates do not
    /// hang on the mirrors alone (F6): its switch is on and its last
    /// write went through with a document for the current pack. A DNS
    /// note carries no document, and a note sent as filler none either,
    /// so neither counts. Not counted in `distinct_providers`: that
    /// number is the floor of the mirror set a document names, which the
    /// notes are not part of.
    pub notes_ready: bool,
}

/// Custody alias for one endpoint's credential blob.
///
/// Keyed by endpoint id, so deleting an endpoint can forget exactly one
/// secret and rotating a credential overwrites in place. The blob is
/// JSON rather than a bare string because R2 needs a pair
/// (access-key-id + secret) and the id half is credential material too:
/// it must not sit in SQLite where a backup would carry it.
pub fn endpoint_alias(endpoint_id: i64) -> String {
    format!("daal.freshness.{endpoint_id}.cred")
}

/// The credential shapes stored under [`endpoint_alias`].
#[derive(Debug, Clone, Serialize, Deserialize, Default)]
struct StoredCredential {
    #[serde(default)]
    access_key_id: String,
    #[serde(default)]
    secret_access_key: String,
    #[serde(default)]
    pat: String,
}

fn trimmed(s: &str) -> &str {
    s.trim()
}

fn require(value: &str, label: &str) -> Result<String> {
    let v = value.trim();
    if v.is_empty() {
        return Err(WizardError::Pricing(format!("freshness: {label} required")));
    }
    Ok(v.to_string())
}

fn require_https(value: &str, label: &str) -> Result<String> {
    let v = require(value, label)?;
    if !v.starts_with("https://") {
        return Err(WizardError::Pricing(format!(
            "freshness: {label} must be an https:// URL — a plaintext endpoint lets anyone on the path replace the document"
        )));
    }
    Ok(v.trim_end_matches('/').to_string())
}

/// Add one endpoint. The credential is moved into custody before the
/// row is written, so a custody failure cannot leave a configured
/// endpoint with no key behind it.
pub fn add_endpoint(
    ctx: &WizardCtx,
    operator_id: i64,
    mut input: FreshnessEndpointInput,
) -> Result<i64> {
    // Confirm the relay exists before minting anything bound to it.
    let _ = ctx.db.get(operator_id)?;

    let kind = trimmed(&input.kind).to_ascii_lowercase();
    if kind == KIND_APPSSCRIPT {
        return Err(WizardError::Validation(
            "freshness: the Google update channel is set up from the relay's Add-ons".into(),
        ));
    }
    if kind != KIND_R2 && kind != KIND_GHPAGES {
        return Err(WizardError::Pricing(format!(
            "freshness: unknown provider {kind:?}"
        )));
    }
    // One endpoint per provider. A second bucket at the same provider
    // would inflate the count the "single point of censorship" warning
    // is computed from while adding no independence at all.
    if ctx
        .db
        .list_freshness_endpoints(operator_id)?
        .iter()
        .any(|e| e.kind == kind)
    {
        return Err(WizardError::Pricing(format!(
            "freshness: this relay already has a {kind} endpoint — replace it instead of adding a second one at the same provider"
        )));
    }

    let public_url = require_https(&input.public_url, "public URL")?;

    let (row_id, cred) = match kind.as_str() {
        KIND_R2 => {
            let account_id = require(&input.account_id, "account id")?;
            let bucket = require(&input.bucket, "bucket")?;
            let object_key = require(&input.object_key, "object key")?;
            let access_key_id = require(&input.access_key_id, "access key id")?;
            let secret = require(&input.secret_access_key, "secret access key")?;
            let id = ctx.db.insert_freshness_endpoint(
                operator_id,
                &kind,
                &public_url,
                &account_id,
                &bucket,
                &object_key,
                "",
                "",
                "",
                "",
                "", // secret_alias patched below, once the id exists
                (ctx.clock)(),
            )?;
            (
                id,
                StoredCredential {
                    access_key_id,
                    secret_access_key: secret,
                    pat: String::new(),
                },
            )
        }
        _ => {
            let owner = require(&input.gh_owner, "repository owner")?;
            let repo = require(&input.gh_repo, "repository name")?;
            let path = require(&input.gh_path, "path in the repository")?;
            let branch = {
                let b = trimmed(&input.gh_branch);
                if b.is_empty() {
                    "main".to_string()
                } else {
                    b.to_string()
                }
            };
            let pat = require(&input.gh_pat, "access token")?;
            let id = ctx.db.insert_freshness_endpoint(
                operator_id,
                &kind,
                &public_url,
                "",
                "",
                "",
                &owner,
                &repo,
                &path,
                &branch,
                "",
                (ctx.clock)(),
            )?;
            (
                id,
                StoredCredential {
                    access_key_id: String::new(),
                    secret_access_key: String::new(),
                    pat,
                },
            )
        }
    };

    let alias = endpoint_alias(row_id);
    let mut blob = serde_json::to_vec(&cred).map_err(|e| {
        WizardError::Pricing(format!("freshness: encode credential: {e}"))
    })?;
    let put = custody_put(ctx, &alias, &blob);
    blob.zeroize();
    // Wipe the caller's copy too: this struct came over the Tauri IPC
    // boundary and would otherwise sit in freed heap.
    input.secret_access_key.zeroize();
    input.gh_pat.zeroize();
    if let Err(e) = put {
        // Custody refused. Do not leave a configured endpoint with no
        // key behind it — the operator would see a green row that can
        // never publish.
        let _ = ctx.db.delete_freshness_endpoint(row_id);
        return Err(e);
    }
    ctx.db.set_freshness_endpoint_alias(row_id, &alias)?;
    Ok(row_id)
}

/// Delete one endpoint and forget its credential.
///
/// Forgetting is not optional. A deleted endpoint whose cloud
/// write-key is still in the keystore is a live credential nobody is
/// watching, on an account the operator has stopped thinking about.
pub fn delete_endpoint(ctx: &WizardCtx, endpoint_id: i64) -> Result<()> {
    // The Google channel is removed from Add-ons: that path also clears
    // what the script serves, and its write key belongs to the add-on.
    let kind: Option<String> = ctx.db.with_conn(|c| {
        use rusqlite::OptionalExtension;
        c.query_row(
            "SELECT kind FROM freshness_endpoints WHERE id = ?1",
            rusqlite::params![endpoint_id],
            |r| r.get(0),
        )
        .optional()
        .ok()
        .flatten()
    });
    if kind.as_deref() == Some(KIND_APPSSCRIPT) {
        return Err(WizardError::Validation(
            "freshness: remove the Google update channel from the relay's Add-ons".into(),
        ));
    }
    remember_removed(ctx, endpoint_id)?;
    let alias = ctx.db.delete_freshness_endpoint(endpoint_id)?;
    if !alias.is_empty() {
        ctx.custody.forget(&alias).ok();
    }
    Ok(())
}

/// How long after its signing a phone still takes a refresh document
/// from an ordinary address or the Google channel, in seconds
/// (`MirrorDocumentMaxLife`, core/refresh/relaypack.go: 72 hours of the
/// signer plus one day).
pub const MIRROR_DOCUMENT_MAX_LIFE_SECS: i64 = 96 * 3600;

/// Before an endpoint goes, note its address and its last upload when a
/// document there may still verify (review RR-1). The document stays up
/// after the endpoint is removed, and a phone that adopted the address
/// takes it and stops there, so an old address kept after a move must
/// not be called safe meanwhile. If the note cannot be written the
/// endpoint stays: the safe side.
fn remember_removed(ctx: &WizardCtx, endpoint_id: i64) -> Result<()> {
    // A read that fails stops the removal: the safe side.
    let row: Option<(i64, String, i64)> = ctx
        .db
        .with_conn(|c| {
            use rusqlite::OptionalExtension;
            c.query_row(
                "SELECT operator_id, public_base_url, last_publish_at_unix FROM freshness_endpoints WHERE id = ?1",
                rusqlite::params![endpoint_id],
                |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)),
            )
            .optional()
        })
        .map_err(crate::operator_db::DbError::from)?;
    let Some((operator_id, url, at)) = row else { return Ok(()) };
    // No upload ever tried: nothing of this relay is there. The 96 hours
    // are not judged here (review R2R-3): a clock that is ahead at the
    // removal must not drop an address that still counts. The readers
    // judge them (`commands::polled_refresh_urls`).
    if url.is_empty() || at <= 0 {
        return Ok(());
    }
    ctx.db
        .add_removed_refresh(operator_id, crate::operator_db::RemovedRefresh { removed_refresh: url, at })?;
    Ok(())
}

/// Set the URL where the signed `.sbp` will be downloadable.
///
/// The freshness document's whole payload is "the pack changed, fetch
/// it here", so this is required before anything can be published. It
/// is a separate answer from the mirror URLs because the pack and the
/// document are different objects with different sizes and different
/// change rates; a publisher may well host the pack on a CDN and the
/// document on two static hosts.
pub fn set_pack_url(ctx: &WizardCtx, operator_id: i64, url: &str) -> Result<()> {
    let trimmed_url = url.trim();
    let normalised = if trimmed_url.is_empty() {
        String::new()
    } else {
        require_https(trimmed_url, "pack URL")?
    };
    ctx.db.set_freshness_pack_url(operator_id, &normalised)?;
    // A note document that did not fit the full note (pack_too_big) is
    // signed again with this address, so the note can name it and
    // leave the pack out: clear the code so the next app-open pass
    // tries (review S-14). Without an address nothing changed.
    if !normalised.is_empty() {
        if let Some(r) = crate::addon_notes::note_switch(ctx, operator_id) {
            if crate::addon_notes::sign_code_of(&r) == "pack_too_big" {
                crate::addon_notes::set_sign_code(ctx, r.id, "");
            }
        }
    }
    Ok(())
}

/// Read the freshness panel's whole state.
pub fn status(ctx: &WizardCtx, operator_id: i64) -> Result<FreshnessStatus> {
    let row = ctx.db.get(operator_id)?;
    let rows = ctx.db.list_freshness_endpoints(operator_id)?;
    let kinds = distinct_kinds(&rows);
    let google_only = kinds == [KIND_APPSSCRIPT];
    let notes_ready = crate::addon_notes::note_carries_update(ctx, operator_id);
    let endpoints = rows
        .iter()
        .map(|r| FreshnessEndpointSummary {
            id: r.id,
            kind: r.kind.clone(),
            public_url: r.public_base_url.clone(),
            target: describe_target(r),
            // A probe, not an assumption: an endpoint whose credential
            // was wiped by a custody reset must not look ready. The
            // Google channel's key is the add-on's.
            has_credential: if r.kind == KIND_APPSSCRIPT {
                crate::addon_google::has_write_key(ctx, operator_id)
            } else {
                ctx.custody
                    .get(&r.secret_alias)
                    .map(zeroize::Zeroizing::new)
                    .is_ok()
            },
            last_publish_at_unix: r.last_publish_at_unix,
            last_publish_ok: r.last_publish_ok,
            last_publish_detail: r.last_publish_detail.clone(),
            last_published_url: r.last_published_url.clone(),
        })
        .collect();
    Ok(FreshnessStatus {
        endpoints,
        distinct_providers: kinds.len() as i64,
        min_mirrors: if google_only { 1 } else { MIN_MIRRORS as i64 },
        google_only,
        notes_ready,
        pack_url: row.freshness_pack_url.clone(),
        mirrors_in_pack: parse_mirrors(&row.freshness_mirrors_in_pack),
        pack_signed_at_unix: row.signed_sbp_at_unix.unwrap_or(0),
    })
}

fn describe_target(r: &FreshnessEndpointRow) -> String {
    if r.kind == KIND_APPSSCRIPT {
        return "Google Apps Script".into();
    }
    if r.kind == KIND_R2 {
        format!("{}/{}", r.bucket, r.key_prefix)
    } else {
        format!("{}/{}@{}", r.gh_owner, r.gh_repo, r.gh_branch)
    }
}

/// Public alias so `rotate_execute` can ask "does the pack recipients
/// hold actually carry mirrors?" without duplicating the parse.
pub fn parse_mirrors_json(json: &str) -> Vec<String> {
    parse_mirrors(json)
}

fn parse_mirrors(json: &str) -> Vec<String> {
    if json.trim().is_empty() {
        return Vec::new();
    }
    serde_json::from_str::<Vec<String>>(json).unwrap_or_default()
}

/// The `provider=url` arguments `bind-and-sign --freshness-mirror`
/// takes, in configured order.
///
/// Returns EMPTY when the configured kinds do not meet the floor
/// ([`meets_mirror_floor`]). That is deliberate: a pack with no
/// freshness path is a pack that needs a courier, which is bad; a pack
/// with ONE ordinary freshness URL is a pack whose recovery mechanism a
/// censor turns off with one DNS entry while the publisher believes it
/// is covered, which is worse. The Go side refuses the same shape
/// (`NewMirrorSet`), so this is a fail-early copy of a rule that is
/// enforced twice on purpose.
///
/// The Google channel alone meets the floor (owner decision D-3, §6.7
/// of specs/update-ladder-v2.md): the binder and the phone both admit
/// it, and only the two test phones hold builds, so a pack now names
/// it. Before, such a relay signed with no mirror set and its files
/// gave phones nothing to ask.
pub fn mirror_args(ctx: &WizardCtx, operator_id: i64) -> Result<Vec<String>> {
    let rows = ctx.db.list_freshness_endpoints(operator_id)?;
    let kinds = distinct_kinds(&rows);
    if !meets_mirror_floor(&kinds) {
        return Ok(Vec::new());
    }
    Ok(rows
        .iter()
        .map(|r| format!("{}={}", r.kind, r.public_base_url))
        .collect())
}

/// The Google update channel's write key as the 64 hex characters
/// `--appsscript-write-key-file` takes, read from the add-on row's
/// custody alias. Zeroized on drop.
fn appsscript_write_key_hex(ctx: &WizardCtx, operator_id: i64) -> Result<zeroize::Zeroizing<String>> {
    let row = crate::addons::list(ctx, operator_id)?
        .into_iter()
        .find(|r| {
            r.kind == crate::addons::AddonKind::Google
                && r.state != crate::addons::AddonState::Promoted
                && !r.secret_alias.is_empty()
        })
        .ok_or_else(|| {
            crate::commands::coded(
                crate::commands::E_SECRET_MISSING,
                "the Google update channel has no write key",
            )
        })?;
    let k = crate::commands::custody_get(ctx, &row.secret_alias)?;
    if k.len() != 32 {
        return Err(crate::commands::coded(
            crate::commands::E_CUSTODY_BACKEND,
            "the stored write key has the wrong length",
        ));
    }
    Ok(zeroize::Zeroizing::new(hex::encode(k.as_slice())))
}

/// Who still needs a file handed to them after a rotation, given that
/// recipients poll the freshness mirrors. See the module header.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum NeedsNewFile {
    /// The rotation changed only what the signed pack carries.
    Nobody,
    /// The rotation changed one recipient's credentials.
    ThatRecipient,
    /// The rotation changed every recipient's credentials.
    Everyone,
}

/// The rotation ladder's rungs, by what a polling recipient is left
/// needing. `rung` is the ladder level, 1..=6; anything else is
/// answered with the safe side ([`NeedsNewFile::Everyone`]).
///
/// L1 re-mints one recipient's credentials. L2 moves the cover name and
/// L3 the address — both live in the signed endpoint. L4–L6 rebuild the
/// box, which mints fresh credentials for every recipient: the relay
/// generates them itself (`/users/provision` takes a name and nothing
/// else), so a rebuilt relay cannot be given the old ones from here.
pub fn needs_new_file(rung: u8) -> NeedsNewFile {
    match rung {
        1 => NeedsNewFile::ThatRecipient,
        2 | 3 => NeedsNewFile::Nobody,
        _ => NeedsNewFile::Everyone,
    }
}

/// What [`publish`] found when it looked for the signed file whose
/// digest it is about to publish.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SignedPackCheck {
    /// The file is there and its SHA-256 is the stored digest.
    Matches,
    /// The file is there and is NOT the file that was signed.
    Changed { found_sha256: String },
    /// No file at that path. The publisher may have signed into a
    /// directory of their own choosing; nothing can be said.
    NotFound,
}

/// Compare the signed pack at `path` with the digest `bind-and-sign`
/// reported for it.
pub fn check_signed_pack(path: &Path, expected_sha256: &str) -> SignedPackCheck {
    use sha2::{Digest, Sha256};
    let Ok(body) = std::fs::read(path) else {
        return SignedPackCheck::NotFound;
    };
    let found = hex::encode(Sha256::digest(&body));
    if found.eq_ignore_ascii_case(expected_sha256.trim()) {
        SignedPackCheck::Matches
    } else {
        SignedPackCheck::Changed {
            found_sha256: found,
        }
    }
}

/// Where `sign_relaypack` writes the signed pack when the caller names
/// no output directory (the app's own flow).
pub fn default_signed_pack_path(ctx: &WizardCtx, operator_id: i64) -> PathBuf {
    ctx.staging_dir.join(format!("{operator_id}.sbp"))
}

/// One provider's outcome, as returned to the UI after a publish.
#[derive(Debug, Clone, Serialize, Default)]
pub struct PublishOutcome {
    pub endpoint_id: i64,
    pub kind: String,
    pub url: String,
    pub ok: bool,
    pub detail: String,
    /// The mirror may hold the document although it did not say it took
    /// it (design-2G D3): the request was sent and no answer came, the
    /// helper is older than these facts, or the helper died with no
    /// result. Not sent to the screen; the rotation reads it.
    #[serde(skip)]
    pub(crate) may_hold: bool,
    /// The Google channel only: the helper said the pack rode inside
    /// this upload's container (KEPT-GOOGLE-FIT). Not sent to the
    /// screen; the rotation reads it.
    #[serde(skip)]
    pub(crate) pack_inside: bool,
}

/// The result of one publish run.
#[derive(Debug, Clone, Serialize, Default)]
pub struct PublishReport {
    pub results: Vec<PublishOutcome>,
    /// How many providers accepted the write. The UI compares this to
    /// `min_mirrors`; it does not compute "success" any other way.
    pub succeeded: i64,
    /// 0 when the upload could not run and the note document was
    /// signed alone (§6.1 B6).
    pub min_mirrors: i64,
    /// The document's monotonic sequence, echoed from the CLI. Shown so
    /// an operator can tell a re-publish from a no-op.
    pub sequence: u64,
    /// RFC3339 instant after which recipients stop trusting this
    /// document. Shown so an operator can see how long they have before
    /// a silent publish failure becomes a visible outage. The note
    /// document's when no upload ran.
    pub not_after: String,
    /// Present when the run could not even be attempted (no pack URL,
    /// too few providers, the signed file is not the one that was
    /// signed), or when nothing could be signed (`pack_too_big`,
    /// `sign_failed`). Empty when the CLI ran, even if every mirror
    /// failed: those failures are in `results`. `no_pack_url` and
    /// `too_few_providers` are given here only for a relay with no
    /// GitHub note switch; with one they are in `mirrors_skipped`.
    pub blocked_reason: String,
    /// The signed, credential-less pack whose digest was published —
    /// the file that must sit at the pack URL. Empty when it is not at
    /// the app's default location (the publisher signed somewhere
    /// else), in which case nothing was checked.
    pub signed_pack_path: String,
    /// A note document was signed in this event (§6.1 B6).
    pub note_signed: bool,
    /// The code of a failed note-document signing; empty when it signed
    /// or when no note was asked for.
    pub note_sign_code: String,
    /// Why the upload to mirrors did not run (`no_pack_url`,
    /// `too_few_providers`); empty when it ran.
    pub mirrors_skipped: String,
    /// What this event's GitHub note write did, when the relay has a
    /// GitHub note switch that is on. Not sent to the screen: the
    /// rotation turns it into `note_outcome`.
    #[serde(skip)]
    pub(crate) gittag_write: Option<crate::addon_notes::GittagWrite>,
    /// At least one mirror row may hold the document (see
    /// `PublishOutcome::may_hold`). Not sent to the screen.
    #[serde(skip)]
    pub(crate) mirrors_may_hold: bool,
    /// What this event did to the relay's GitHub note, from the write
    /// itself (`commands::note_outcome_of`): `written`, `unconfirmed`,
    /// `not_written`, `not_signed`; '' when the relay has no GitHub
    /// switch on. The screen reads it instead of the row read later
    /// (PUB-4, second half).
    #[serde(default)]
    pub note_outcome: String,
    /// The word behind a `note_outcome` other than `written`.
    #[serde(default)]
    pub note_reason: String,
    /// Whether this event saw the signed pack at the download address
    /// (D-P5): '' not looked (no upload to an R2 or Pages address, or no
    /// download address); `yes`; `different` (another file is there);
    /// else the helper's word (`not_found`, `too_big`, `redirect`,
    /// `wrong_answer`, `bad_address`, `network`) or the app's own
    /// (`helper_too_old`, `helper`).
    #[serde(default)]
    pub pack_seen: String,
    /// The helper answered a higher sequence than the one recorded before
    /// the call, and raising the counter to it failed (R-ROT-7D). The
    /// next event may then sign a number at or below the one this
    /// document carries, and phones that took this one refuse it.
    #[serde(default)]
    pub sequence_not_kept: bool,
}

/// Where the note document of relay `op` is kept (§6.1 B3). Apart from
/// the mirror document (`freshness.<op>.json`): it lives 15 days, may
/// name no address, and is the one a full note carries.
pub fn note_document_path(ctx: &WizardCtx, operator_id: i64) -> PathBuf {
    ctx.staging_dir
        .join(format!("freshness-note.{operator_id}.json"))
}

/// Custody alias of relay `op`'s earlier pack ids, newest first (a JSON
/// list of strings). Not a secret. It exists because the history table
/// only gets a row from a rotation, after the rotation's own event:
/// the first signing and every re-sign (heal, standby switch) write
/// only the operator row. Without this list the first address move
/// signs a document with an empty `--supersedes`, and every phone that
/// holds the original file refuses it (specs/update-ladder-v2.md §6.1).
pub fn pack_ids_before_alias(op: i64) -> String {
    format!("daal.pack_ids_before.{op}")
}

/// How many earlier ids the list keeps. A document names at most
/// `MAX_SUPERSEDES` (16, the newest first), so ids past the 16th are
/// kept but never sent. A holder more than 16 ids behind needs a new
/// file; nothing else reaches them.
const PACK_IDS_BEFORE_KEPT: usize = 64;

/// The kept list. Missing is empty. A list that cannot be read or does
/// not parse is an error: treating it as empty would sign documents that
/// leave out ids phones hold, and overwriting it would lose them for good.
fn pack_ids_before(ctx: &WizardCtx, op: i64) -> Result<Vec<String>> {
    let alias = pack_ids_before_alias(op);
    match ctx.custody.get(&alias) {
        Ok(b) => {
            let b = zeroize::Zeroizing::new(b);
            serde_json::from_slice::<Vec<String>>(&b).map_err(|_| {
                crate::commands::coded(
                    crate::commands::E_CUSTODY_BACKEND,
                    "the list of this relay's earlier packs is unreadable",
                )
            })
        }
        Err(crate::device_custody::CustodyError::NotFound(_)) => Ok(Vec::new()),
        Err(e) => Err(crate::commands::map_custody_err(ctx, &alias, e)),
    }
}

/// Called before a pack is signed: keep `outgoing`, the id on the
/// operator row now, so every later document supersedes it. It runs
/// before the helper and fails the signing when the list cannot be read
/// or written: once the row names the new id, nothing else holds the
/// outgoing one, and phones holding it would refuse every later
/// document (review W1B-CUST-2). A signing that then fails leaves the
/// current id at the front of the list, which `superseded_ids` skips.
pub(crate) fn remember_outgoing_pack_id(ctx: &WizardCtx, op: i64, outgoing: &str) -> Result<()> {
    if outgoing.is_empty() {
        return Ok(());
    }
    let mut ids = pack_ids_before(ctx, op)?;
    if ids.first().map(String::as_str) == Some(outgoing) {
        return Ok(());
    }
    ids.retain(|v| v != outgoing);
    ids.insert(0, outgoing.to_string());
    ids.truncate(PACK_IDS_BEFORE_KEPT);
    let body = serde_json::to_vec(&ids).unwrap_or_default();
    crate::commands::custody_put(ctx, &pack_ids_before_alias(op), &body)
}

/// The ids a document for `current` supersedes, newest first: the ones
/// kept at signing time, then the rotation history's, without `current`
/// and without repeats, at most `MAX_SUPERSEDES`. An error when either
/// source cannot be read: a document that leaves ids out is refused by
/// the phones holding them, and it would count as usable for 15 days.
pub(crate) fn superseded_ids(ctx: &WizardCtx, op: i64, current: &str) -> Result<Vec<String>> {
    let kept = pack_ids_before(ctx, op)?;
    let history = ctx.db.prior_relay_pack_ids(op, current, 0)?;
    let mut out: Vec<String> = Vec::new();
    for id in kept.into_iter().chain(history) {
        if id.is_empty() || id == current || out.contains(&id) {
            continue;
        }
        out.push(id);
        if out.len() as i64 >= MAX_SUPERSEDES {
            break;
        }
    }
    Ok(out)
}

/// Files that hold a secret for the length of one event. Wiped and
/// unlinked when dropped, so no return path can leave one behind.
struct Scratch {
    dir: PathBuf,
    paths: Vec<PathBuf>,
}

impl Drop for Scratch {
    fn drop(&mut self) {
        for p in &self.paths {
            wipe_file(p);
        }
        let _ = std::fs::remove_dir(&self.dir);
    }
}

/// What one event did, for the callers inside this crate that need more
/// than the report (`addon_notes::tick`).
pub(crate) struct EventOutcome {
    pub report: PublishReport,
    /// `addon_notes::write_relay`'s (written, failed), when the event
    /// wrote the notes at its end (B1 step 6).
    pub notes_written: Option<(i64, i64)>,
}

/// Run one event for the relay: sign the note document when it has a
/// GitHub note switch, publish the mirror document when it can upload,
/// then write the notes (specs/update-ladder-v2.md §6.1 B1).
///
/// The credential handling is the reason this function is long. Each
/// secret is decrypted from custody, written to a mode-0600 file inside
/// the staging directory, passed to the CLI by path, then overwritten
/// with zeroes and unlinked, on the error paths as well as the happy
/// one ([`Scratch`]).
pub fn publish(
    ctx: &WizardCtx,
    operator_id: i64,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<PublishReport> {
    let report = run_event(ctx, operator_id, on_progress)?.report;
    // B5: a helper that does not know `sign-freshness` is an app that
    // must be updated, never a quiet filler. The notes were written (the
    // switch's row says `sign_failed`, `helper_too_old`); the caller is
    // told plainly when signing was all the event could do.
    if report.note_sign_code == "helper_too_old" && !report.blocked_reason.is_empty() {
        return Err(crate::commands::coded(
            crate::commands::E_DEPLOY_TOO_OLD,
            "the setup helper bundled with this app has no sign-freshness",
        ));
    }
    Ok(report)
}

pub(crate) fn run_event(
    ctx: &WizardCtx,
    operator_id: i64,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<EventOutcome> {
    run_event_as(ctx, operator_id, on_progress, false)
}

/// [`run_event`] started by the app-open pass, with no one pressing
/// anything (PACK-Q4-RESEND, LAD-5). A failed upload to a mirror whose
/// last good upload is for the current pack and still lives leaves that
/// row as it is ([`keeps_good_upload`]): the mirror still serves a true
/// update, and an offline laptop must not mark it failed and turn the
/// kept-address card unsafe hours early.
pub(crate) fn run_event_auto(
    ctx: &WizardCtx,
    operator_id: i64,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> Result<EventOutcome> {
    run_event_as(ctx, operator_id, on_progress, true)
}

/// Whether a failed upload to `ep` in an automatic event leaves the row
/// as it is: `keep_since` is the current pack's signing time (None for
/// an event someone started), and the row's last good upload is at or
/// after it and inside [`MIRROR_DOCUMENT_TTL_SECS`]. That upload runs out
/// at its own time; the card then asks for a send by hand, which
/// records what it meets.
fn keeps_good_upload(ep: &FreshnessEndpointRow, keep_since: Option<i64>, now: i64) -> bool {
    let Some(signed_at) = keep_since else { return false };
    ep.last_publish_ok
        && ep.last_publish_at_unix >= signed_at
        && (0..MIRROR_DOCUMENT_TTL_SECS).contains(&now.saturating_sub(ep.last_publish_at_unix))
}

/// The write [`fail_upload`] and [`fold_upload`] make for one mirror, or
/// none when [`keeps_good_upload`] says the row stays (a kept row is
/// still checked for a removal during the upload, R2R-2). True when the
/// row now carries `now`.
#[allow(clippy::too_many_arguments)]
fn record_upload(
    ctx: &WizardCtx,
    operator_id: i64,
    ep: &FreshnessEndpointRow,
    now: i64,
    ok: bool,
    detail: &str,
    url: &str,
    keep_since: Option<i64>,
) -> bool {
    if !ok && keeps_good_upload(ep, keep_since, now) {
        let there = ctx
            .db
            .list_freshness_endpoints(operator_id)
            .map(|v| usize::from(v.iter().any(|e| e.id == ep.id)));
        removed_during_upload(ctx, operator_id, ep, now, there);
        return false;
    }
    let wrote = ctx.db.record_freshness_publish(ep.id, now, ok, 0, detail, url);
    removed_during_upload(ctx, operator_id, ep, now, wrote);
    true
}

fn run_event_as(
    ctx: &WizardCtx,
    operator_id: i64,
    on_progress: &mut dyn FnMut(ProgressEvent),
    auto: bool,
) -> Result<EventOutcome> {
    // The document's sequence and pack come from the row read here. Two
    // events side by side could land the older one last, and R2 has no
    // sequence check of its own (review S-1).
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let row = ctx.db.get(operator_id)?;
    let mut report = PublishReport {
        min_mirrors: MIN_MIRRORS as i64,
        ..Default::default()
    };
    let stop = |report: PublishReport| {
        Ok(EventOutcome {
            report,
            notes_written: None,
        })
    };

    // Step 1. Blocked-before-we-start cases. Each returns a report
    // rather than an error so the UI can render the specific missing
    // thing next to the field that fixes it, instead of a red toast.
    let relay_pack_id = match row.signed_sbp_relay_pack_id.clone() {
        Some(v) if !v.is_empty() => v,
        _ => {
            report.blocked_reason = "no_signed_pack".into();
            return stop(report);
        }
    };
    let bundle_sha = match row.signed_sbp_sha256.clone() {
        Some(v) if !v.is_empty() => v,
        _ => {
            report.blocked_reason = "no_signed_pack".into();
            return stop(report);
        }
    };
    // The document names ONE file by digest: the signed, credential-less
    // pack. If the copy this app wrote is no longer that file, the
    // document would name something nobody can be serving, every
    // recipient would refuse it, and this screen would show a green
    // publish. Refuse instead.
    let signed_path = default_signed_pack_path(ctx, operator_id);
    let pack_here = match check_signed_pack(&signed_path, &bundle_sha) {
        SignedPackCheck::Matches => {
            report.signed_pack_path = signed_path.to_string_lossy().into_owned();
            true
        }
        SignedPackCheck::Changed { .. } => {
            report.blocked_reason = "signed_pack_changed".into();
            return stop(report);
        }
        SignedPackCheck::NotFound => false,
    };

    // The two facts that decide the event.
    let endpoints = ctx.db.list_freshness_endpoints(operator_id)?;
    let kinds = distinct_kinds(&endpoints);
    let floor = meets_mirror_floor(&kinds);
    let google_only = kinds == [KIND_APPSSCRIPT];
    let pack_url = row.freshness_pack_url.clone();
    // Upload: the mirrors meet the floor and the pack has an address,
    // or the only mirror is the Google channel, whose container carries
    // the pack itself (§6.7). That needs the signed pack at hand.
    let upload = (floor && !pack_url.is_empty()) || (google_only && pack_here);
    let note_row = crate::addon_notes::note_switch(ctx, operator_id);
    let skipped = if pack_url.is_empty() {
        "no_pack_url"
    } else {
        "too_few_providers"
    };

    // Step 2. Neither notes nor upload: today's two words, in today's
    // order. Nothing is signed and no sequence is spent.
    if note_row.is_none() && !upload {
        report.blocked_reason = skipped.into();
        return stop(report);
    }
    if !upload {
        report.mirrors_skipped = skipped.into();
        report.min_mirrors = 0;
    } else if google_only {
        report.min_mirrors = 1;
    }
    // The note document is signed beside the pack it names; without
    // the file there is nothing to check its hash and size against.
    let sign_note = note_row.is_some() && pack_here;
    if let Some(nr) = note_row.as_ref().filter(|_| !pack_here) {
        crate::addon_notes::set_sign_code(ctx, nr.id, "pack_missing");
        report.note_sign_code = "pack_missing".into();
        if !upload {
            report.blocked_reason = "sign_failed".into();
            return stop(report);
        }
    }

    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    let secret_dir = ctx.staging_dir.join(format!("freshness.{operator_id}"));
    std::fs::create_dir_all(&secret_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir freshness staging: {e}")))?;
    let mut scratch = Scratch {
        dir: secret_dir.clone(),
        paths: Vec::new(),
    };

    // The signing key: publisher root, or the active sub-key, picked
    // the same way for both documents.
    let active_subkey = ctx.db.active_subkey(operator_id)?;
    let subkey_cert_path = active_subkey
        .as_ref()
        .map(|s| PathBuf::from(s.subkey_cert_path.clone()));
    let priv_path = secret_dir.join("priv.bin");
    let mut priv_bytes = match &active_subkey {
        Some(s) => std::fs::read(&s.subkey_priv_path).map_err(|e| {
            WizardError::Pricing(format!("read sub-key priv {}: {e}", s.subkey_priv_path))
        })?,
        None => crate::commands::custody_get(ctx, &row.publisher_priv_keystore_alias)?.to_vec(),
    };
    // Pushed before the write, so a half-written file is wiped too.
    scratch.paths.push(priv_path.clone());
    let wrote = write_secret_file(&priv_path, &priv_bytes);
    priv_bytes.zeroize();
    wrote?;
    let root_priv = if subkey_cert_path.is_some() {
        None
    } else {
        Some(priv_path.as_path())
    };
    let subkey_priv = if subkey_cert_path.is_some() {
        Some(priv_path.as_path())
    } else {
        None
    };

    // The mirror set a document names: every configured mirror when the
    // kinds meet the floor, none otherwise (a set under the floor is
    // refused by the helper and by phones).
    let mirrors: Vec<String> = if floor {
        endpoints
            .iter()
            .map(|e| format!("{}={}", e.kind, e.public_base_url))
            .collect()
    } else {
        Vec::new()
    };
    let out_file = ctx
        .staging_dir
        .join(format!("freshness.{operator_id}.json"));

    on_progress(ProgressEvent {
        step: "publish_freshness_start".into(),
        message: format!("relay_pack_id={relay_pack_id} mirrors={}", mirrors.len()),
        ts: String::new(),
        extra: Default::default(),
    });

    let now = (ctx.clock)();

    // The ids this pack replaces. The pack id is a hash of the fields
    // the rotation ladder changes, so without these the document is
    // addressed to a name no recipient of the PREVIOUS pack answers to
    // and the whole channel is inert for exactly the rungs it exists
    // for. MaxSupersedes on the CLI side bounds the list; we hand it
    // newest-first so the truncation keeps the recipients most likely
    // to still be out there. Read before the sequence is spent: a list
    // that cannot be read stops the event with its coded error, so no
    // document leaves out an id a phone holds.
    let supersedes = superseded_ids(ctx, operator_id, &relay_pack_id)?;

    // Step 3. THE SEQUENCE. max(stored + 1, now): the clock when it is
    // ahead, the counter when it is not.
    //
    // Deriving it from the clock alone is what the CLI used to do, and
    // it is correct only while the clock moves forward. After an NTP
    // correction on a machine with a dead RTC, a restored VM snapshot,
    // or a second laptop that lags, the derived value lands BELOW the
    // high-water mark every already-provisioned recipient has persisted
    // and they reject every document. --min-sequence makes the CLI
    // refuse rather than sign one of those.
    //
    // It is recorded NOW, before the first helper call (§6.1, "One
    // counter"). A call started with it may leave a signed document
    // behind even when it reports a failure; using the number again for
    // another pack would make phones refuse the second document as a
    // rollback. A wasted number costs nothing.
    let last_sequence = row.freshness_last_sequence.max(0) as u64;
    let sequence = std::cmp::max(last_sequence.saturating_add(1), now.max(0) as u64);
    ctx.db
        .record_freshness_sequence(operator_id, sequence.min(i64::MAX as u64) as i64)?;

    // Step 4. The note document, first: it is local and quick, and a
    // blocked relay with a dead mirror token is the case it is for, so
    // it never waits on the upload.
    let mut note_not_after = String::new();
    if let (true, Some(nr)) = (sign_note, note_row.as_ref()) {
        let final_path = note_document_path(ctx, operator_id);
        let new_path = ctx
            .staging_dir
            .join(format!("freshness-note.{operator_id}.json.new"));
        let _ = std::fs::remove_file(&new_path);
        let res = crate::cli_bridge::run_sign_freshness(
            ctx.cli.as_ref(),
            &SignFreshnessArgs {
                relay_pack_id: &relay_pack_id,
                current_bundle_sha256: &bundle_sha,
                publisher_pub_hex: &row.publisher_pub_hex,
                root_priv_path: root_priv,
                subkey_priv_path: subkey_priv,
                subkey_cert_path: subkey_cert_path.as_deref(),
                pack_file: &signed_path,
                out_file: &new_path,
                sequence,
                min_sequence: last_sequence,
                supersedes: &supersedes,
                mirrors: &mirrors,
                current_signed_url: &pack_url,
                ttl_hours: NOTE_DOCUMENT_TTL_HOURS,
                now_unix: now,
            },
        );
        let res = res.and_then(|a| {
            // The older document is replaced only by one that exists.
            std::fs::rename(&new_path, &final_path)
                .map(|_| a)
                .map_err(|e| SignFreshnessFail::Bridge(format!("keep the note document: {e}")))
        });
        match res {
            Ok(a) => {
                crate::addon_notes::set_sign_code(ctx, nr.id, "");
                report.note_signed = true;
                note_not_after = a.not_after;
            }
            Err(f) => {
                // The older note document stays: if it still names the
                // current pack and has not expired, it is still true.
                let _ = std::fs::remove_file(&new_path);
                let code = f.code();
                crate::addon_notes::set_sign_code(ctx, nr.id, &code);
                report.note_sign_code = code;
            }
        }
        on_progress(ProgressEvent {
            step: if report.note_signed {
                "sign_freshness_done".into()
            } else {
                "sign_freshness_failed".into()
            },
            message: report.note_sign_code.clone(),
            ts: String::new(),
            extra: Default::default(),
        });
    }

    // Step 5. The upload, whatever step 4 answered: a working mirror is
    // still worth having. Its credentials are staged only now: a mirror
    // key gone from custody is an upload that fails, never a note
    // document that is not signed (B1: the note never waits on the
    // upload). The failure is kept on the mirror rows like a hard
    // failure of the helper.
    let staged = if upload {
        Some(stage_upload(
            ctx,
            operator_id,
            &endpoints,
            &secret_dir,
            &mut scratch,
            pack_here.then_some(signed_path.as_path()),
        ))
    } else {
        None
    };
    // L1 (D-P3): this event uploads to an address that only names the
    // download address. Its documents name `pack_url` as it is now (F5).
    let looks = upload && !pack_url.is_empty() && endpoints.iter().any(|e| is_pointer_kind(&e.kind));
    // An automatic event keeps a good upload that still lives over its
    // own failure (PACK-Q4-RESEND review).
    let keep_since = auto.then(|| row.signed_sbp_at_unix.unwrap_or(i64::MAX));
    if let Some(Err(e)) = staged {
        drop(scratch);
        // A coded error keeps its code alone (E_SECRET_MISSING,
        // E_CUSTODY_LOCKED…): its text names a custody alias, which the
        // redaction blanks, and the code is what the screen can turn
        // into a next step ("enter the mirror's key again").
        // A code word is kept whole: the redaction would blank
        // E_SECRET_MISSING for the word "secret" in it.
        let detail = match &e {
            WizardError::Coded(c) => c.split(':').next().unwrap_or("error").trim().to_string(),
            other => redact_detail(&other.to_string()),
        };
        let carried = fail_upload(ctx, operator_id, &endpoints, now, detail, keep_since, &mut report, on_progress);
        // L1 (a), here too: the rows now carry `now`. Not when every row
        // kept its older good upload: then none does.
        if looks && carried {
            record_pack_event(ctx, operator_id, &pack_url, &bundle_sha, now);
        }
    } else if let Some(Ok(upload_args)) = staged {
        let res = ctx.cli.run_publish_freshness(PublishFreshnessArgs {
            relay_pack_id: &relay_pack_id,
            current_bundle_sha256: &bundle_sha,
            // Empty only for the Google channel alone with no pack
            // address: the bridge then leaves the flag out (§6.6).
            current_signed_url: &pack_url,
            publisher_pub_hex: &row.publisher_pub_hex,
            root_priv_path: root_priv,
            subkey_priv_path: subkey_priv,
            subkey_cert_path: subkey_cert_path.as_deref(),
            out_file: Some(&out_file),
            now_unix: now,
            sequence,
            min_sequence: last_sequence,
            supersedes: &supersedes,
            mirrors: &mirrors,
            upload: &upload_args,
        });
        // Wipe before inspecting the result: a failure path must not be
        // able to skip this.
        drop(scratch);
        let handed = if pack_here { bundle_sha.as_str() } else { "" };
        let carried = fold_upload(ctx, operator_id, &endpoints, now, handed, res, keep_since, &mut report, on_progress);
        // L1 (a): RECORD right after the upload, before the slow note
        // write. An app killed during the notes leaves a correct element,
        // and the app-open pass finishes the look (S-5).
        if looks && carried {
            record_pack_event(ctx, operator_id, &pack_url, &bundle_sha, now);
        }
    } else {
        drop(scratch);
        report.sequence = sequence;
        report.not_after = note_not_after;
        if !report.note_signed {
            report.blocked_reason = if report.note_sign_code == "pack_too_big" {
                "pack_too_big".into()
            } else {
                "sign_failed".into()
            };
        }
    }

    // Step 6. The notes carry what was just signed. Never fails the
    // event: each switch keeps its own result on its row. What the
    // GitHub write did is also carried on the report, from the write
    // itself: a decision made from a row read again later could read a
    // row whose save failed (review R-ROT-7).
    let written = crate::addon_notes::write_relay_facts(ctx, operator_id);
    report.gittag_write = written.gittag.clone();
    // What the write did, said on the report itself (PUB-4, second
    // half): the screen used to read the row again after the publish,
    // and a row whose save failed would say the older write's outcome.
    if note_row
        .as_ref()
        .is_some_and(|r| r.state == crate::addons::AddonState::Ready)
    {
        let (outcome, reason) = crate::commands::note_outcome_of(&report);
        report.note_outcome = outcome.to_string();
        report.note_reason = reason;
    }
    // L1 (b): LOOK last, so a slow host never delays the note. It uses
    // this event's own address and hash, never the row read again (S-6):
    // these are what the documents name. It cannot fail the event.
    // It also looks when the GitHub note's container named this download
    // address without the pack inside (Q2): a phone fetches the pack
    // there. Decided from the write's container, made before the helper
    // call, so a failed write still learns whether the file is there.
    let note_names_pack = written
        .gittag
        .as_ref()
        .is_some_and(|g| g.had_container && !g.pack_inside && !pack_url.is_empty() && g.pack_url == pack_url);
    if looks || note_names_pack {
        report.pack_seen = look_for_pack(ctx, operator_id, &pack_url, &bundle_sha);
    }
    let notes_written = Some((written.written, written.failed));
    Ok(EventOutcome {
        report,
        notes_written,
    })
}

/// Whether one of these endpoints only names the download address in
/// its document (R2, GitHub Pages): the pack reaches a phone from there
/// only if the person put the file at that address.
pub(crate) fn is_pointer_kind(kind: &str) -> bool {
    kind == KIND_R2 || kind == KIND_GHPAGES
}

/// L1, step (a): RECORD that an event's upload step ran with download
/// address `url` at `now` (D-P3). Same address as the stored element:
/// only `event_at` moves, so a seen fact about the same file stays.
/// Another address: a new element that has seen nothing. `doc_sha` is
/// the pack these documents name (review REV-1): the upload time alone
/// does not say it, since a clock that moved back or a pack row put back
/// can sign at or before the last upload. Best effort: a failed write
/// leaves the older element, whose `event_at` then matches no endpoint
/// row, which reads as not seen.
fn record_pack_event(ctx: &WizardCtx, operator_id: i64, url: &str, doc_sha: &str, now: i64) {
    let old = ctx.db.pack_seen(operator_id).ok().flatten();
    let next = match old {
        Some(mut p) if p.url == url => {
            p.event_at = now;
            p.doc_sha = doc_sha.to_string();
            p
        }
        _ => crate::operator_db::PackSeen {
            pack_seen: String::new(),
            url: url.to_string(),
            at: 0,
            event_at: now,
            doc_sha: doc_sha.to_string(),
            word: String::new(),
        },
    };
    let _ = ctx.db.set_pack_seen(operator_id, &next);
}

/// Look at download address `url` for the signed pack whose hash is
/// `sha` and store what was found (D-P3, the table of section 3 of the
/// design). Returns the report word. Never an error, and never slower
/// than the helper's own bound (10 s).
///
/// Only a real answer about the file erases a seen fact: another file,
/// no file, or an address no phone can use. A network error, or a
/// helper that cannot look, leaves the seen fact as it was; a helper
/// without the verb is noted in `word` only (review REV-4). A failed
/// write is ignored: the older fact reads as before.
pub(crate) fn look_for_pack(ctx: &WizardCtx, operator_id: i64, url: &str, sha: &str) -> String {
    use crate::cli_bridge::PackLook;
    let answer = if pack_address_usable(url) {
        crate::cli_bridge::run_pack_look(ctx.cli.as_ref(), url)
    } else {
        // No helper call: a phone could not fetch it either.
        PackLook::No("bad_address".into())
    };
    let (word, found) = match answer {
        PackLook::Found { sha256, .. } if !sha.is_empty() && sha256.eq_ignore_ascii_case(sha) => {
            ("yes".to_string(), Some(sha256))
        }
        PackLook::Found { sha256, .. } => ("different".to_string(), Some(sha256)),
        PackLook::No(w) => {
            let erases = matches!(
                w.as_str(),
                "not_found" | "too_big" | "redirect" | "wrong_answer" | "bad_address"
            );
            if erases {
                (w, Some(String::new()))
            } else {
                (w, None)
            }
        }
    };
    let old = ctx.db.pack_seen(operator_id).ok().flatten();
    let Some(found) = found else {
        // The seen fact stays. Only the word moves (review REV-4): a
        // helper without the verb can never make the file seen, so the
        // card must not ask for the file then. Any other answer comes
        // from a helper that knows the verb and clears that word.
        let same = old.filter(|p| p.url == url);
        let next = match same {
            Some(mut p) if word == "helper_too_old" => {
                p.word = word.clone();
                Some(p)
            }
            Some(mut p) if p.word == "helper_too_old" => {
                p.word.clear();
                Some(p)
            }
            Some(_) => None,
            None if word == "helper_too_old" => Some(crate::operator_db::PackSeen {
                url: url.to_string(),
                word: word.clone(),
                ..Default::default()
            }),
            None => None,
        };
        if let Some(n) = next {
            let _ = ctx.db.set_pack_seen(operator_id, &n);
        }
        return word;
    };
    let same = old.as_ref().filter(|p| p.url == url);
    let event_at = same.map_or(0, |p| p.event_at);
    let doc_sha = same.map_or_else(String::new, |p| p.doc_sha.clone());
    let _ = ctx.db.set_pack_seen(
        operator_id,
        &crate::operator_db::PackSeen {
            pack_seen: found,
            url: url.to_string(),
            at: (ctx.clock)(),
            event_at,
            doc_sha,
            word: word.clone(),
        },
    );
    word
}

/// L2 (D-P3): the app-open pass looks at the download address while a
/// kept address waits on the file there. It looks only when a look can
/// change the card, and the last answered look at the current download
/// address is 10 minutes old or more (or in the future, or none). A
/// look can change the card when one of these holds:
/// - some kept entry is not safe with the word `pack`, and either some
///   configured R2 or Pages row was uploaded by the event the stored
///   element recorded, for the current pack, under 72 hours ago (an
///   older document no phone takes), or the GitHub note's last write
///   names the current download address without the pack inside, for
///   the current pack (Q2);
/// - the stored word is `helper_too_old` and some kept entry is not safe
///   (review RR2-1). That word makes the card say `none`, so no card
///   waits on `pack`; after the app is updated, only a look clears it.
///   A still-old helper fails at once on this device, and the fact
///   stays as it is.
///
/// True when the look changed the stored fact.
pub(crate) fn look_while_kept_waits(ctx: &WizardCtx, operator_id: i64, now: i64) -> bool {
    let Ok(row) = ctx.db.get(operator_id) else { return false };
    let url = row.freshness_pack_url.clone();
    let sha = row.signed_sbp_sha256.clone().unwrap_or_default();
    if url.is_empty() || sha.is_empty() {
        return false;
    }
    let Ok(stored) = ctx.db.pack_seen(operator_id) else { return false };
    // Only an element about the current download address says anything.
    let seen = stored.filter(|p| p.url == url);
    let last_at = seen.as_ref().map_or(0, |p| p.at);
    let retry = crate::addon_notes::RETRY_AFTER_SECONDS;
    if !(last_at == 0 || last_at > now || now - last_at >= retry) {
        return false;
    }
    let old_helper = seen.as_ref().is_some_and(|p| p.word == "helper_too_old");
    // The documents name the current pack (review REV-1): else a seen
    // file cannot make them bring it, so a look changes nothing.
    let pointer_doc = seen.as_ref().is_some_and(|p| {
        p.doc_sha.eq_ignore_ascii_case(&sha)
            && p.event_at > 0
            && ctx.db.list_freshness_endpoints(operator_id).is_ok_and(|eps| {
                eps.iter().any(|e| {
                    is_pointer_kind(&e.kind)
                        && e.last_publish_at_unix == p.event_at
                        && (0..MIRROR_DOCUMENT_TTL_SECS).contains(&now.saturating_sub(e.last_publish_at_unix))
                })
            })
    });
    let note_names = crate::addon_notes::ready_gittag_detail(ctx, operator_id).is_some_and(|d| {
        d.last_error.is_empty()
            && d.carried_document
            && d.carried_pack_inside == Some(false)
            && d.carried_pack_sha.eq_ignore_ascii_case(&sha)
            && d.carried_pack_url == url
    });
    if !(old_helper || pointer_doc || note_names) {
        return false;
    }
    let waits = crate::commands::kept_address_summaries(ctx, operator_id).is_ok_and(|ks| {
        ks.iter().any(|k| !k.safe_to_release && (k.wait_on == "pack" || old_helper))
    });
    if !waits {
        return false;
    }
    let before = seen.map(|p| (p.pack_seen, p.word));
    look_for_pack(ctx, operator_id, &url, &sha);
    let after = ctx.db.pack_seen(operator_id).ok().flatten().filter(|p| p.url == url).map(|p| (p.pack_seen, p.word));
    after.is_some() && after != before
}

/// Stage the upload's routing and credential files. Each secret goes
/// into `scratch`, so it is wiped whatever happens next.
fn stage_upload(
    ctx: &WizardCtx,
    operator_id: i64,
    endpoints: &[FreshnessEndpointRow],
    secret_dir: &Path,
    scratch: &mut Scratch,
    signed_pack: Option<&Path>,
) -> Result<FreshnessUploadArgs> {
    let mut upload_args = FreshnessUploadArgs::default();
    for ep in endpoints {
        if ep.kind == KIND_APPSSCRIPT {
            // The Google update channel is one more target of
            // publish-freshness. Its write key is the add-on's, in
            // custody under the add-on row's alias; it goes to the
            // helper as a 0600 file like every other secret here.
            let key = appsscript_write_key_hex(ctx, operator_id)?;
            let path = secret_dir.join(format!("appsscript.{}.key", ep.id));
            scratch.paths.push(path.clone());
            write_secret_file(&path, key.as_bytes())?;
            upload_args.appsscript_url = ep.public_base_url.clone();
            upload_args.appsscript_write_key_file = Some(path);
            // The channel carries the signed pack inline when it is
            // the one the document names (checked by the caller).
            if let Some(p) = signed_pack {
                upload_args.appsscript_pack_file = Some(p.to_path_buf());
            }
            continue;
        }
        let cred = read_credential(ctx, &ep.secret_alias)?;
        match ep.kind.as_str() {
            KIND_R2 => {
                let path = secret_dir.join(format!("r2.{}.secret", ep.id));
                scratch.paths.push(path.clone());
                write_secret_file(&path, cred.secret_access_key.as_bytes())?;
                upload_args.r2_account = ep.account_id.clone();
                upload_args.r2_bucket = ep.bucket.clone();
                upload_args.r2_object_key = ep.key_prefix.clone();
                upload_args.r2_public_url = ep.public_base_url.clone();
                upload_args.r2_access_key_id = cred.access_key_id.clone();
                upload_args.r2_secret_file = Some(path);
            }
            KIND_GHPAGES => {
                let path = secret_dir.join(format!("gh.{}.pat", ep.id));
                scratch.paths.push(path.clone());
                write_secret_file(&path, cred.pat.as_bytes())?;
                upload_args.gh_owner = ep.gh_owner.clone();
                upload_args.gh_repo = ep.gh_repo.clone();
                upload_args.gh_path = ep.gh_path_prefix.clone();
                upload_args.gh_branch = ep.gh_branch.clone();
                upload_args.gh_public_url = ep.public_base_url.clone();
                upload_args.gh_pat_file = Some(path);
            }
            other => {
                return Err(WizardError::Pricing(format!(
                    "freshness: no uploader for provider {other}"
                )));
            }
        }
    }
    Ok(upload_args)
}

/// An upload that did not happen or failed as a whole: every mirror
/// row is marked failed with the reason (`detail`, already redacted or a
/// code word), so the panel does
/// not keep showing an old green tick. The row writes are best effort:
/// the event must reach step 6 (the note never waits on the upload).
/// In an automatic event a row whose good upload still lives stays as it
/// is ([`keeps_good_upload`]). True when some row now carries `now`.
#[allow(clippy::too_many_arguments)]
fn fail_upload(
    ctx: &WizardCtx,
    operator_id: i64,
    endpoints: &[FreshnessEndpointRow],
    now: i64,
    detail: String,
    keep_since: Option<i64>,
    report: &mut PublishReport,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> bool {
    let mut carried = false;
    for ep in endpoints {
        carried |= record_upload(ctx, operator_id, ep, now, false, &detail, "", keep_since);
        report.results.push(PublishOutcome {
            endpoint_id: ep.id,
            kind: ep.kind.clone(),
            url: ep.public_base_url.clone(),
            ok: false,
            detail: detail.clone(),
            may_hold: false,
            pack_inside: false,
        });
    }
    on_progress(ProgressEvent {
        step: "publish_freshness_failed".into(),
        message: detail,
        ts: String::new(),
        extra: Default::default(),
    });
    carried
}

/// R2R-2: an endpoint row whose upload result could not be written, or
/// changed no row, was removed while the upload ran (no lock joins the
/// removal and the event). Its document may be up now with no row to say
/// so: remember it as a removed address uploaded to `now`. Best effort.
fn removed_during_upload(
    ctx: &WizardCtx,
    operator_id: i64,
    ep: &FreshnessEndpointRow,
    now: i64,
    wrote: std::result::Result<usize, crate::operator_db::DbError>,
) {
    if matches!(wrote, Ok(n) if n > 0) || ep.public_base_url.is_empty() {
        return;
    }
    let _ = ctx.db.add_removed_refresh(
        operator_id,
        crate::operator_db::RemovedRefresh {
            removed_refresh: ep.public_base_url.clone(),
            at: now,
        },
    );
}

/// Whether an upload that came back with no readable result may still
/// have stored the document somewhere (design-2G A1). A helper that did
/// not start, or did not know the verb, sent nothing. A helper that
/// exited 1 or more prints its per-mirror result once an upload was
/// tried, so an error with no result failed before the first upload.
/// A helper killed by a signal (status -1), or one that exited 0 with a
/// result that does not read, may have sent to every mirror. So may a
/// Go helper that crashed: a panic exits 2 with no result, the same
/// status as a flag error, so its stderr is what tells them apart
/// (REV2-7).
fn upload_may_have_left(e: &crate::cli_bridge::BridgeError) -> bool {
    use crate::cli_bridge::BridgeError;
    if crate::cli_bridge::verb_unknown(e) {
        return false;
    }
    match e {
        BridgeError::BinaryMissing | BridgeError::Io(_) | BridgeError::ServerReused { .. } => false,
        BridgeError::SubprocessFailed { rc, stderr } => *rc < 0 || go_helper_crashed(stderr),
        BridgeError::Parse(_) => true,
    }
}

/// Whether a helper's stderr is a Go crash: a panic or a runtime fatal
/// error, both printed with a goroutine trace. A crash can come in the
/// middle of the uploads, after a mirror already took the document.
pub(crate) fn go_helper_crashed(stderr: &str) -> bool {
    stderr.lines().any(|l| {
        l.starts_with("panic: ") || l.starts_with("fatal error: ") || l.starts_with("goroutine ")
    })
}

/// Fold `publish-freshness`'s answer into the ledger and the report.
/// The ledger writes are best effort, as in [`fail_upload`]; the report
/// carries the true per-mirror result either way. True when some row
/// now carries `now` (an automatic event keeps a good upload that still
/// lives over a failure, as [`fail_upload`] does).
#[allow(clippy::too_many_arguments)]
fn fold_upload(
    ctx: &WizardCtx,
    operator_id: i64,
    endpoints: &[FreshnessEndpointRow],
    now: i64,
    handed_sha: &str,
    res: std::result::Result<crate::cli_bridge::PublishFreshnessResult, crate::cli_bridge::BridgeError>,
    keep_since: Option<i64>,
    report: &mut PublishReport,
    on_progress: &mut dyn FnMut(ProgressEvent),
) -> bool {
    // A short upload (fewer mirrors than the floor took it) arrives as
    // Ok with its per-mirror rows: the bridge keeps the helper's stdout
    // result on that exit. An Err is a failure with no result, surfaced
    // with whatever the CLI said, and the ledger rows are marked failed
    // so the panel does not keep showing an old green tick.
    let res = match res {
        Ok(r) => r,
        Err(e) => {
            let lost = upload_may_have_left(&e);
            let text = e.to_string();
            // A Google-only relay whose pack does not fit the channel's
            // container: the helper stops before any upload and says so
            // on one stderr line (§6.6).
            if text.contains("pack_too_big") {
                report.blocked_reason = "pack_too_big".into();
            }
            let carried = fail_upload(ctx, operator_id, endpoints, now, redact_detail(&text), keep_since, report, on_progress);
            if lost {
                for r in report.results.iter_mut() {
                    r.may_hold = true;
                }
                report.mirrors_may_hold = !endpoints.is_empty();
            }
            return carried;
        }
    };
    let mut carried = false;

    // Fold the CLI's per-provider results into the ledger. Matching is
    // by provider label, which is exactly the label the pack's mirror
    // set uses — if it did not match, recipients would be polling a URL
    // nobody writes to, so a mismatch here is a bug worth surfacing
    // rather than papering over with positional matching.
    for ep in endpoints {
        let found = res.published.iter().find(|p| p.provider == ep.kind);
        let inside = found.is_some_and(|p| p.pack_inside == Some(true));
        let (ok, detail, url, may_hold) = match found {
            Some(p) => (
                p.ok,
                redact_detail(&p.error),
                if p.ok { p.url.clone() } else { String::new() },
                p.may_hold(),
            ),
            // A result that was read and names no row for this mirror:
            // the helper did not send to it.
            None => (
                false,
                "the publisher tool did not report a result for this provider".to_string(),
                String::new(),
                false,
            ),
        };
        if may_hold {
            report.mirrors_may_hold = true;
        }
        carried |= record_upload(ctx, operator_id, ep, now, ok, &detail, &url, keep_since);
        if ok && ep.kind == KIND_APPSSCRIPT {
            // KEPT-GOOGLE-POINTER and KEPT-GOOGLE-FIT: what this upload
            // handed the channel, said by the helper at upload time. The
            // card judges the channel by this, not by the file being at
            // hand when it is drawn.
            // A helper before `pack_inside` says nothing: the fact then
            // names no pack, so it neither brings the pack nor claims
            // that the pack does not fit.
            let said = found.is_some_and(|p| p.pack_inside.is_some());
            let handed = if said { handed_sha } else { "" };
            crate::addon_google::record_pack_upload(ctx, operator_id, now, handed, inside);
        }
        if ok {
            report.succeeded += 1;
        }
        report.results.push(PublishOutcome {
            endpoint_id: ep.id,
            kind: ep.kind.clone(),
            url: ep.public_base_url.clone(),
            ok,
            detail,
            may_hold,
            pack_inside: ok && inside && !handed_sha.is_empty(),
        });
    }
    report.sequence = res.sequence;
    report.not_after = res.not_after.clone();
    // The event's sequence was recorded before the call. A helper that
    // answered a higher one (an older helper deriving its own) moves
    // the counter up with it; the store keeps the larger value.
    if res.sequence > 0
        && ctx
            .db
            .record_freshness_sequence(operator_id, res.sequence.min(i64::MAX as u64) as i64)
            .is_err()
    {
        // Said on the report, never dropped (R-ROT-7D). No name or
        // address in the line.
        report.sequence_not_kept = true;
        eprintln!("[freshness] op={operator_id} sequence_not_kept");
    }

    on_progress(ProgressEvent {
        step: "publish_freshness_done".into(),
        message: format!("{}/{} mirrors", report.succeeded, endpoints.len()),
        ts: String::new(),
        extra: Default::default(),
    });
    carried
}

fn read_credential(ctx: &WizardCtx, alias: &str) -> Result<StoredCredential> {
    let blob = custody_get_string(ctx, alias)?;
    serde_json::from_str::<StoredCredential>(&blob).map_err(|e| {
        WizardError::Pricing(format!("freshness: stored credential is unreadable: {e}"))
    })
}

/// Write `bytes` to `path` at mode 0600.
fn write_secret_file(path: &Path, bytes: &[u8]) -> Result<()> {
    std::fs::write(path, bytes)
        .map_err(|e| WizardError::Pricing(format!("write credential tempfile: {e}")))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600));
    }
    Ok(())
}

/// Overwrite a file's bytes with zeroes, then unlink it.
///
/// The overwrite is not a guarantee on a journalling or copy-on-write
/// filesystem and is not claimed to be one. It is the same
/// best-effort the publisher signing key already gets on this route,
/// and it closes the case that actually happens: the file surviving in
/// the staging directory after a crash.
fn wipe_file(path: &Path) {
    if let Ok(len) = std::fs::metadata(path).map(|m| m.len()) {
        let _ = std::fs::write(path, vec![0u8; len as usize]);
    }
    let _ = std::fs::remove_file(path);
}

/// Scrub credential-shaped lines out of anything about to be shown or
/// stored.
///
/// Belt-and-braces: nothing here deliberately puts a secret into an
/// error. But subprocess stderr quotes the command that failed, and
/// `last_publish_detail` is a SQLite column — the one place a
/// publisher's cloud write-key could come to rest in plaintext.
pub fn redact_detail(s: &str) -> String {
    let mut out = String::new();
    for line in s.lines() {
        let lower = line.to_ascii_lowercase();
        if lower.contains("authorization")
            || lower.contains("aws4-hmac")
            || lower.contains("bearer ")
            || lower.contains("secret")
            || lower.contains("--gh-pat")
        {
            out.push_str("[redacted]");
        } else {
            out.push_str(line);
        }
        out.push('\n');
    }
    let trimmed_out = out.trim().to_string();
    if trimmed_out.len() > 400 {
        // Cut on a character boundary: the text may be an app error
        // with a non-ASCII byte near the cut.
        let mut end = 400;
        while !trimmed_out.is_char_boundary(end) {
            end -= 1;
        }
        trimmed_out[..end].to_string()
    } else {
        trimmed_out
    }
}

// ---------------------------------------------------------------------
// The Google update channel's row (made and removed by `addon_google`)
// ---------------------------------------------------------------------

/// Put the channel's URL in the mirror table (replacing an older one).
pub(crate) fn set_appsscript_endpoint(ctx: &WizardCtx, operator_id: i64, url: &str) -> Result<i64> {
    let rows = ctx.db.list_freshness_endpoints(operator_id)?;
    if let Some(r) = rows.iter().find(|r| r.kind == KIND_APPSSCRIPT) {
        if r.public_base_url == url {
            return Ok(r.id);
        }
        // KEPT-GOOGLE-REMOVED: the replaced address may still serve a
        // document phones adopted. An error stops the replacement.
        remember_removed_google(ctx, operator_id, r)?;
        ctx.db.delete_freshness_endpoint(r.id)?;
    }
    Ok(ctx.db.insert_freshness_endpoint(
        operator_id,
        KIND_APPSSCRIPT,
        url,
        "",
        "",
        "",
        "",
        "",
        "",
        "",
        "",
        (ctx.clock)(),
    )?)
}

/// Whether the channel's URL is in the mirror table already.
pub(crate) fn has_appsscript_endpoint(ctx: &WizardCtx, operator_id: i64, url: &str) -> bool {
    ctx.db
        .list_freshness_endpoints(operator_id)
        .map(|rows| rows.iter().any(|r| r.kind == KIND_APPSSCRIPT && r.public_base_url == url))
        .unwrap_or(false)
}

/// Take the channel out of the mirror table. Whether it was there.
///
/// KEPT-GOOGLE-REMOVED (review R2R-1): the address is remembered as a
/// removed refresh address first, as R2 and Pages are: its last document
/// stays in the script until the slot is cleared, and a phone that
/// adopted the address takes it. An error stops the removal.
pub(crate) fn remove_appsscript_endpoint(ctx: &WizardCtx, operator_id: i64) -> Result<bool> {
    remove_appsscript_endpoint_with(ctx, operator_id, true)
}

/// [`remove_appsscript_endpoint`] for `addon_google::turn_on`'s cleanup
/// after a first send that failed: no document ever named the channel,
/// so there is nothing to remember.
pub(crate) fn drop_new_appsscript_endpoint(ctx: &WizardCtx, operator_id: i64) -> Result<bool> {
    remove_appsscript_endpoint_with(ctx, operator_id, false)
}

fn remove_appsscript_endpoint_with(ctx: &WizardCtx, operator_id: i64, remember: bool) -> Result<bool> {
    let rows = ctx.db.list_freshness_endpoints(operator_id)?;
    let mut found = false;
    for r in rows.iter().filter(|r| r.kind == KIND_APPSSCRIPT) {
        if remember {
            remember_removed_google(ctx, operator_id, r)?;
        }
        ctx.db.delete_freshness_endpoint(r.id)?;
        found = true;
    }
    Ok(found)
}

/// Remember a Google channel's address before its row goes. Its time is
/// the later of the last upload and the row's creation:
/// `addon_google::send` fills the slot without writing the row's upload
/// time, so a channel turned on and never published to may still hold a
/// document from that first send.
fn remember_removed_google(ctx: &WizardCtx, operator_id: i64, r: &FreshnessEndpointRow) -> Result<()> {
    let at = r.last_publish_at_unix.max(r.created_unix);
    if r.public_base_url.is_empty() || at <= 0 {
        return Ok(());
    }
    ctx.db.add_removed_refresh(
        operator_id,
        crate::operator_db::RemovedRefresh {
            removed_refresh: r.public_base_url.clone(),
            at,
        },
    )?;
    Ok(())
}

/// Whether the pack recipients hold names the Google channel.
pub(crate) fn pack_names_appsscript(ctx: &WizardCtx, operator_id: i64) -> bool {
    ctx.db
        .get(operator_id)
        .map(|r| {
            parse_mirrors(&r.freshness_mirrors_in_pack)
                .iter()
                .any(|m| m.starts_with("appsscript="))
        })
        .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// D-P1, S-3, PL-2: one address rule in the helper and here, proved
    /// by the one table both suites read.
    #[test]
    fn the_address_rule_matches_the_helpers_table() {
        let raw = std::fs::read_to_string(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../publisher/deploy/freshness/backends/packlook/testdata/addresses.json"
        ))
        .expect("the helper's table of addresses");
        let cases: Vec<serde_json::Value> = serde_json::from_str(&raw).unwrap();
        assert!(cases.len() >= 20, "{}", cases.len());
        for c in cases {
            let a = c["address"].as_str().unwrap();
            let want = c["usable"].as_bool().unwrap();
            assert_eq!(pack_address_usable(a), want, "{}", c["why"]);
        }
    }

    /// W-4: the card's size cap is the phone's, as the helper copies it.
    #[test]
    fn the_pack_cap_is_the_phones() {
        let go = std::fs::read_to_string(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../publisher/deploy/freshness/backends/packlook/packlook.go"
        ))
        .expect("packlook.go");
        assert!(go.contains("const MaxPack = 8 << 20"), "MaxPack moved: PHONE_PACK_MAX_BYTES must move with it");
        assert_eq!(PHONE_PACK_MAX_BYTES, 8 << 20);
    }

    /// S-1: the card's 72 hours are the signer's document life.
    #[test]
    fn the_document_life_is_the_signers() {
        let go = std::fs::read_to_string(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../publisher/deploy/freshness/document.go"
        ))
        .expect("document.go");
        assert!(
            go.contains("const DefaultTTL = 72 * time.Hour"),
            "DefaultTTL moved: MIRROR_DOCUMENT_TTL_SECS must move with it"
        );
        assert_eq!(MIRROR_DOCUMENT_TTL_SECS, 72 * 3600);
        assert!(MIRROR_DOCUMENT_TTL_SECS < MIRROR_DOCUMENT_MAX_LIFE_SECS);
    }

    /// MIN_MIRRORS is a copy of a Go constant. If somebody lowers
    /// `freshness.MinMirrors` to 1 to make a demo work, this is the
    /// test that has to be deleted first — which is the point.
    #[test]
    fn min_mirrors_matches_the_go_contract() {
        let go = std::fs::read_to_string(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../../../publisher/deploy/freshness/mirrors.go"
        ));
        let Ok(src) = go else {
            // The Go tree is not always present next to a packaged
            // build; skipping is correct, asserting nothing is not, so
            // the assertion below still runs on the local constant.
            assert_eq!(MIN_MIRRORS, 2);
            return;
        };
        assert!(
            src.contains("MinMirrors = 2"),
            "publisher/deploy/freshness/mirrors.go no longer declares MinMirrors = 2; \
             the wizard's MIN_MIRRORS must move with it"
        );
        assert_eq!(MIN_MIRRORS, 2);
    }

    /// The honesty table. If a rung is ever reclassified as
    /// self-healing, this is the test that has to be edited — together
    /// with the importer rule that would make it true.
    #[test]
    fn only_endpoint_rotations_heal_without_a_file() {
        assert_eq!(needs_new_file(1), NeedsNewFile::ThatRecipient);
        assert_eq!(needs_new_file(2), NeedsNewFile::Nobody);
        assert_eq!(needs_new_file(3), NeedsNewFile::Nobody);
        for rebuild in [4u8, 5, 6] {
            assert_eq!(needs_new_file(rebuild), NeedsNewFile::Everyone);
        }
        // Unknown rungs err on the side of a courier.
        assert_eq!(needs_new_file(0), NeedsNewFile::Everyone);
        assert_eq!(needs_new_file(9), NeedsNewFile::Everyone);
    }

    /// What is published must be the file that was signed.
    #[test]
    fn the_signed_pack_is_checked_against_the_published_digest() {
        use sha2::{Digest, Sha256};
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("7.sbp");
        assert_eq!(
            check_signed_pack(&path, "00"),
            SignedPackCheck::NotFound,
            "a file that is not there cannot be judged"
        );
        std::fs::write(&path, b"the signed, credential-less pack").unwrap();
        let sha = hex::encode(Sha256::digest(b"the signed, credential-less pack"));
        assert_eq!(check_signed_pack(&path, &sha), SignedPackCheck::Matches);
        assert_eq!(
            check_signed_pack(&path, &sha.to_uppercase()),
            SignedPackCheck::Matches
        );
        // Overwritten since it was signed — e.g. by a file minted for a
        // person, which must never be what the note points at.
        std::fs::write(&path, b"somebody's personal file").unwrap();
        assert!(matches!(
            check_signed_pack(&path, &sha),
            SignedPackCheck::Changed { .. }
        ));
    }

    #[test]
    fn redaction_drops_credential_shaped_lines() {
        let s = "publish-freshness failed\n--r2-secret-file /tmp/x had secret AKIAEXAMPLE\nstatus 403";
        let out = redact_detail(s);
        assert!(!out.contains("AKIAEXAMPLE"), "{out}");
        assert!(out.contains("status 403"));
    }

    #[test]
    fn https_is_required_for_every_url_we_bake_into_a_pack() {
        assert!(require_https("http://x.example.com/f.json", "public URL").is_err());
        assert!(require_https("", "public URL").is_err());
        assert_eq!(
            require_https("https://x.example.com/f.json/", "public URL").unwrap(),
            "https://x.example.com/f.json"
        );
    }

    #[test]
    fn the_floor_admits_the_google_channel_alone_and_nothing_else_alone() {
        assert!(meets_mirror_floor(&["appsscript"]));
        assert!(meets_mirror_floor(&["ghpages", "r2"]));
        assert!(meets_mirror_floor(&["appsscript", "r2"]));
        assert!(!meets_mirror_floor(&["r2"]));
        assert!(!meets_mirror_floor(&["ghpages"]));
        assert!(!meets_mirror_floor(&[]));
    }

    #[test]
    fn mirrors_in_pack_parses_and_tolerates_junk() {
        assert!(parse_mirrors("").is_empty());
        assert!(parse_mirrors("not json").is_empty());
        assert_eq!(
            parse_mirrors(r#"["r2=https://a","ghpages=https://b"]"#),
            vec!["r2=https://a".to_string(), "ghpages=https://b".to_string()]
        );
    }

    /// REV2-7: a Go helper that panics in the middle of the uploads
    /// exits 2 with no result line, the same status as a flag error.
    /// The crash may hold, the flag error may not.
    #[test]
    fn a_crashed_helper_may_have_sent_the_document() {
        use crate::cli_bridge::BridgeError;
        let failed = |rc: i32, stderr: &str| BridgeError::SubprocessFailed { rc, stderr: stderr.into() };
        let panic = "panic: runtime error: index out of range [3] with length 3\n\ngoroutine 1 [running]:\nmain.publish()\n";
        assert!(upload_may_have_left(&failed(2, panic)));
        assert!(upload_may_have_left(&failed(2, "fatal error: concurrent map writes\n\ngoroutine 7 [running]:\n")));
        assert!(upload_may_have_left(&failed(-1, "")));
        assert!(!upload_may_have_left(&failed(2, "flag provided but not defined: -x\nUsage of publish-freshness:\n")));
        assert!(!upload_may_have_left(&failed(1, "publish-freshness: no mirror configured\n")));
        assert!(!upload_may_have_left(&failed(2, "unknown subcommand \"publish-freshness\"\n")));
    }
}
