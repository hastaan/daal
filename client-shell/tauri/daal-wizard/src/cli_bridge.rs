//! Subprocess bridge to the FRP-4a `daal-deploy` binary.
//!
//! At FRP-5, only the read-only `pricing` subcommand is wired live
//! (per phase-doc invariant 25). The bridge writes the cloud-token
//! to a tempfile (mode 0o600), invokes:
//!
//! ```sh
//! daal-deploy pricing \
//!     --provider hetzner \
//!     --region <region> \
//!     --server-type <server_type> \
//!     --token-file <tmp>
//! ```
//!
//! parses the JSON output, and returns a [`Pricing`] struct.
//!
//! The tempfile is deleted on drop; the spawned process inherits a
//! restricted env (`PATH` only).

use std::io::{BufRead, BufReader, Read, Write};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::Mutex;

use serde::{Deserialize, Deserializer, Serialize};
use thiserror::Error;
use zeroize::Zeroizing;

/// Accept JSON `null` as `T::default()`. Required because Go marshals
/// `nil` slices to `null`, not `[]`, and `#[serde(default)]` only
/// fills in MISSING fields — not present-but-null ones.
fn null_default<'de, D, T>(deserializer: D) -> std::result::Result<T, D::Error>
where
    D: Deserializer<'de>,
    T: Default + Deserialize<'de>,
{
    let opt = Option::<T>::deserialize(deserializer)?;
    Ok(opt.unwrap_or_default())
}

#[derive(Debug, Error)]
pub enum BridgeError {
    #[error("io: {0}")]
    Io(#[from] std::io::Error),
    #[error("daal-deploy is missing (it ships beside the app)")]
    BinaryMissing,
    #[error("daal-deploy failed: rc={rc} stderr={stderr}")]
    SubprocessFailed { rc: i32, stderr: String },
    #[error("parse: {0}")]
    Parse(#[from] serde_json::Error),
    /// `decommission` or `reprovision` exit 8: the record's server is
    /// marked `daal-uses` for ANOTHER relay (taken over with "use a
    /// server I already own"). Nothing was deleted; the record is stale.
    #[error("server_reused: {server_id} now runs another relay")]
    ServerReused {
        server_id: String,
        /// `decommission --release-addresses`: what became of the
        /// relay's own addresses (the helper gives back the ones on no
        /// server). `None` when the helper did not look at them (an
        /// older helper, `reprovision`, or no `--release-addresses`).
        addresses: Option<Vec<AddressOutcome>>,
    },
}

/// Exit code of `decommission` / `reprovision` for a server another
/// relay took over (`cli.exitServerReused`).
pub const EXIT_SERVER_REUSED: i32 = 8;

/// The server id on the helper's `server_reused: <id> now runs another
/// relay` line; "" when the line is not there.
fn server_reused_id(stderr: &str) -> String {
    stderr
        .lines()
        .find_map(|l| l.trim().strip_prefix("server_reused:"))
        .and_then(|rest| rest.split_whitespace().next())
        .unwrap_or_default()
        .to_string()
}

pub type Result<T> = std::result::Result<T, BridgeError>;

/// The `addresses` of a `decommission` report printed with exit 8, when
/// the helper looked at them (an array, possibly empty). `None` when it
/// did not (no array: an older helper), or the report is unreadable.
fn reused_addresses(stdout: &[u8]) -> Option<Vec<AddressOutcome>> {
    let v: serde_json::Value = serde_json::from_slice(stdout).ok()?;
    let a = v.get("addresses")?;
    if !a.is_array() {
        return None;
    }
    serde_json::from_value(a.clone()).ok()
}

/// A mock helper exit, mapped as the real runner maps it.
fn mock_exit(rc: i32, stderr: String) -> BridgeError {
    if rc == EXIT_SERVER_REUSED {
        BridgeError::ServerReused { server_id: server_reused_id(&stderr), addresses: None }
    } else {
        BridgeError::SubprocessFailed { rc, stderr }
    }
}

/// `Pricing` mirrors the JSON returned by `daal-deploy pricing`.
/// Field tags match FRP-4a `provider.Pricing` (Go struct).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct Pricing {
    pub provider: String,
    pub region: String,
    pub server_type: String,
    pub hourly_eur: f64,
    pub monthly_eur: f64,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub included_traffic_tb_per_month: Option<f64>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub overage_eur_per_gb: Option<f64>,
}

/// `BindResult` mirrors the JSON summary written by
/// `daal-deploy bind-and-sign` to stdout. The shim parses this
/// and emits it back to the wizard frontend (Screen 5/6).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct BindResult {
    #[serde(default, deserialize_with = "null_default")]
    pub sbp_path: String,
    #[serde(default, deserialize_with = "null_default")]
    pub sbp_sha256: String,
    #[serde(default, deserialize_with = "null_default")]
    pub relay_pack_id: String,
    #[serde(default, deserialize_with = "null_default")]
    pub fingerprint_hex: String,
    #[serde(default, deserialize_with = "null_default")]
    pub fingerprint_en: String,
    #[serde(default, deserialize_with = "null_default")]
    pub fingerprint_fa: String,
    /// Go marshals nil slices as `null`, so accept that as `[]`.
    #[serde(default, deserialize_with = "null_default")]
    pub lint_warnings: Vec<serde_json::Value>,
    #[serde(default)]
    pub shared_risk_edges: i64,
    /// Families whose route was signed WITHOUT an endpoint, so no
    /// recipient can use it from this pack. The usual one is
    /// shadowsocks on a relay nobody has been added to yet — the relay
    /// makes that key together with its first recipient — and the
    /// wizard signs again when the key exists.
    #[serde(default, deserialize_with = "null_default")]
    pub uncommitted_families: Vec<String>,
    /// What the signed endpoints commit the relay to, read back out of
    /// the pack by the signer. `None` from a `daal-deploy` that
    /// predates the field. The wizard stores it and compares later
    /// relay replies against it — see `relay_identity`.
    #[serde(default)]
    pub committed_identity: Option<CommittedIdentity>,
    /// Where the relay's own identity and the stored record disagreed.
    /// The relay's word was signed; these say a recorded value is stale.
    #[serde(default, deserialize_with = "null_default")]
    pub identity_warnings: Vec<String>,
}

/// The relay identity a signed pack commits its routes to — the Rust
/// mirror of `relaypack.CommittedIdentity`. Nothing in it is secret: it
/// is all in the signed manifest. Every field is `#[serde(default)]`
/// for the reason every transport struct here is.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Default)]
pub struct CommittedIdentity {
    #[serde(default)]
    pub server: String,
    #[serde(default)]
    pub cover_sni: String,
    #[serde(default)]
    pub reality_public_key: String,
    /// The data-plane TLS key pin (the name is shared with the relay's
    /// replies, where it is historical).
    #[serde(default)]
    pub tls_cert_sha256: String,
    #[serde(default)]
    pub ss_method: String,
    #[serde(default)]
    pub ss_server_key_sha256: String,
    #[serde(default, deserialize_with = "null_default")]
    pub families: Vec<String>,
}

/// What `daal-deploy relay-identity` came back with.
#[derive(Debug, Clone, PartialEq)]
pub enum RelayIdentityFetch {
    /// The relay stated its identity; this is the JSON document,
    /// verbatim, in the shape `bind-and-sign --relay-identity` reads.
    Stated(String),
    /// The relay's software (or this app's bundled `daal-deploy`)
    /// predates the identity route. Not a failure and not transient:
    /// the caller falls back to the older sources of the same material.
    Unsupported,
}

/// Args for `daal-deploy relay-identity`.
pub struct RelayIdentityArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
}

/// `ProgressEvent` is the JSON-line shape emitted by
/// `daal-deploy --progress-json` on stderr.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ProgressEvent {
    pub step: String,
    pub message: String,
    #[serde(default)]
    pub ts: String,
    /// Anything else the CLI sends through (e.g. server_id,
    /// public_ip, candidates count). Kept opaque so the schema can
    /// extend without breaking the wizard.
    #[serde(flatten)]
    pub extra: serde_json::Map<String, serde_json::Value>,
}

/// `RotationRecommendation` mirrors the Go publisher
/// `rotation.RotationRecommendation` JSON shape (FRP-7). The wizard
/// surfaces this struct to Screen 6's RotateModal verbatim. The
/// `override_levels` field is rename-tagged "override" on the wire
/// (Go uses `override` directly; "override" is a Rust keyword).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RotationRecommendation {
    pub level: String,
    pub confidence: String,
    pub reason: String,
    /// The rule that fired, as a stable code from the Go side's closed
    /// vocabulary — `reason`'s machine-readable parallel.
    ///
    /// `reason` is English prose built in Go, and it is the most
    /// decisive sentence the advice panel renders: it is the whole
    /// substance of the answer, and three of the six rungs it can point
    /// at DESTROY the relay. The panel keys this code to say it in the
    /// operator's own language and falls back to `reason` when a
    /// catalog does not carry the code — so a NEW rule degrades to
    /// English, never to silence.
    ///
    /// Declared here for the reason `action` and `grounded` are: serde
    /// drops unknown keys silently, so a field Go emits and this struct
    /// omits dies with no error anywhere.
    #[serde(default)]
    pub reason_code: String,
    /// The machine-specific fragment some reason codes interpolate (the
    /// blocker that makes an address swap impossible; the inputs that
    /// matched no rung). Substituted for `{detail}` in the catalog
    /// string, and deliberately untranslated: it is provider notes and
    /// closed-vocabulary identifiers.
    #[serde(default)]
    pub reason_detail: String,
    pub est_wallclock: String,
    #[serde(rename = "override", default, alias = "override_levels")]
    pub override_levels: Vec<String>,
    /// Step 7's `rotation.Action`: the concrete operation behind the
    /// named rung — which verb, what it touches, whether the server
    /// survives, and whether the relay in front of you can do it.
    ///
    /// Declared here because serde drops unknown keys silently, which is
    /// the same trap that made `cover_sni`/`mux_inbound` inert one hop
    /// down; a field the Go side emits and this struct omits dies with
    /// no error anywhere.
    ///
    /// `availability` is "unknown" on every recommendation the wizard
    /// currently produces, and that is honest rather than broken: the
    /// recommender is offline by design, so it can only be told what a
    /// relay supports by a caller that probed it
    /// (`mgmt.CapabilitiesWithFW` / `--relay-capabilities`), and the
    /// wizard has no probe step yet. A UI must therefore render "not
    /// verified" and let the rotation's own capability interlock refuse,
    /// never a confident one-tap button.
    #[serde(default)]
    pub action: RotationAction,
    /// Wave 6. False means the Go side chose `level` from NOTHING —
    /// its last rule fired, which used to answer L1 in a sentence that
    /// read like advice. A UI must render that as "Daal cannot tell
    /// you", never as a rung to press.
    ///
    /// Declared here for the same reason `action` is: serde drops
    /// unknown keys silently, so a field the Go side emits and this
    /// struct omits dies with no error anywhere — and the one it would
    /// kill here is the flag that stops an operator destroying a
    /// working relay on no evidence.
    #[serde(default)]
    pub grounded: bool,
    /// What the recommender was given, and — as load-bearing — what it
    /// was not.
    #[serde(default)]
    pub evidence: RotationEvidence,
}

/// `RotationEvidence` mirrors the Go `rotation.Evidence`.
///
/// `absent` is the half that must never be dropped on the way to a
/// screen: a rung that cannot fire because nothing in Daal produces its
/// evidence is not a rung the operator has ruled out, and rendering
/// only the present inputs turns "unmeasured" into "measured and fine".
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct RotationEvidence {
    /// "explanation" | "context" — the ceiling on confidence.
    #[serde(default)]
    pub source: String,
    #[serde(default)]
    pub classifications: Vec<String>,
    #[serde(default)]
    pub signals: Vec<String>,
    #[serde(default)]
    pub cooldown_tags: Vec<String>,
    /// Inputs that WERE present and that no rung consumes.
    #[serde(default)]
    pub unrecognised: Vec<String>,
    /// Structurally unavailable inputs, each with its reason.
    #[serde(default)]
    pub absent: Vec<String>,
    /// One stable code per `absent` entry — same order, same length
    /// (pinned by the Go side's TestAbsentCodesParallelAbsentProse).
    ///
    /// THIS FIELD IS WHY THE ABSENCES ARE READABLE IN FARSI. It was
    /// added to Go and to the panel together and omitted here, and
    /// because serde drops unknown keys silently the Go side emitted
    /// codes, this struct discarded them, and the panel — which keys
    /// them and falls back to the English prose on a miss — fell back
    /// on every single run. No error anywhere; the exact trap that made
    /// `cover_sni`/`mux_inbound` inert one hop down.
    ///
    /// The absences are the half of that panel carrying its honesty:
    /// they are what separates "measured and fine" from "never measured
    /// at all". Losing them to English loses the half that matters.
    #[serde(default)]
    pub absent_codes: Vec<String>,
}

/// `RotationAction` mirrors the Go `rotation.Action`. Every field is
/// `#[serde(default)]`-friendly so a recommendation from an older
/// `daal-deploy` (which emits no `action` at all) decodes to the zero
/// value — which reads as "unknown", the safe answer.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct RotationAction {
    #[serde(default)]
    pub kind: String,
    #[serde(default)]
    pub cli_verb: String,
    /// "recipient" | "relay" | "server" — how much of the world this
    /// touches if it goes wrong.
    #[serde(default)]
    pub scope: String,
    #[serde(default)]
    pub in_place: bool,
    #[serde(default)]
    pub needs_recipient_name: bool,
    #[serde(default)]
    pub destroys_server: bool,
    /// After this runs, EVERY already-distributed pack stops working
    /// until its recipient is handed a new one by hand.
    #[serde(default)]
    pub invalidates_every_pack: bool,
    /// "ready" | "unknown" | "unsupported".
    #[serde(default)]
    pub availability: String,
    #[serde(default)]
    pub note: String,
}

/// `RotateRecommendArgs` is the FRP-7 input shape for the rotation
/// recommender CLI. Either `explanation_json` (recipient-diagnostics
/// path) or `context` (FRP-only path) is set, never both.
pub struct RotateRecommendArgs<'a> {
    pub record_path: &'a Path,
    pub explanation_json: Option<&'a str>,
    pub context: Option<RotateContext>,
}

/// `RotateContext` mirrors the Go `rotation.RotationContext`.
#[derive(Debug, Clone, Default)]
pub struct RotateContext {
    pub failure_classifications: Vec<String>,
    pub network_signals: Vec<String>,
    pub exposure_mode: String,
    pub credential_leak_suspected: bool,
}

/// `FountainFrame` is one JSON line of the `qr-fountain` stream.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FountainFrame {
    /// 0-based index in the emitted stream.
    pub i: i64,
    /// Source-block count (k). Same for every frame in a stream.
    pub k: i64,
    /// Base64url-encoded raw frame bytes (decode + drop into an
    /// alphanumeric QR encoder).
    pub frame_b64: String,
}

/// A single server type returned by `daal-deploy list-server-types`.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ServerTypeOption {
    pub id: String,
    pub description: String,
    pub cpus: u32,
    pub memory_gb: f64,
    pub disk_gb: u32,
    pub monthly_eur: f64,
    pub hourly_eur: f64,
    pub location: String,
    pub arch: String,
    /// Which currency `monthly_eur`/`hourly_eur` are in.
    ///
    /// CARRY IT EVEN THOUGH NOTHING IN RUST READS IT. Go states this
    /// deliberately — Vultr bills in USD and its adapter's own comment
    /// says the field is "what stops a dollar figure being drawn behind
    /// a euro sign" — and this struct is the only thing between that
    /// statement and the L5 sheet that draws the sign. A mirror that
    /// omits a field does not merely ignore it: serde drops it on the
    /// way in and it is gone by the time the UI asks. That is the same
    /// silent-drop bug `absent_codes` had.
    ///
    /// `default` so an older `daal-deploy` (which emits no currency at
    /// all, and only ever spoke to Hetzner) deserialises to "" rather
    /// than failing the whole listing.
    #[serde(default)]
    pub currency: String,
}

/// One resource `account-audit` found carrying daal-deploy's ownership
/// marks. Mirrors provider.AuditedResource.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct AuditedResourceRow {
    pub kind: String,
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub verdict: String,
    #[serde(default)]
    pub reason: String,
    #[serde(default)]
    pub hint: String,
    #[serde(default)]
    pub reclaimable: bool,
    /// Whether this resource costs money for as long as it exists.
    ///
    /// The auditor sets it (`provider.AuditedResource.Billing`); it
    /// used to be dropped here in favour of a `monthly_eur` the Go
    /// side never emits, so the row carried a price that was always
    /// 0.00 and lost the one fact the panel exists to report.
    #[serde(default)]
    pub billing: bool,
    /// The derived relay name this resource is stamped for, from
    /// Daal's own label or name. "" when it could not be told.
    #[serde(default)]
    pub relay: String,
    /// The IPv4 address of a server or a reserved address; "" for
    /// everything else (and from a `daal-deploy` older than the field).
    #[serde(default)]
    pub address: String,
}

/// One record handed to the audit, joined to what the provider has
/// (provider.KnownRelay). `record_index` is the 0-based position of the
/// `--record-file` that produced it — the only way back to the row,
/// because the Go side sorts this list by relay name.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct KnownRelayRow {
    #[serde(default)]
    pub relay: String,
    #[serde(default)]
    pub record_server_id: String,
    #[serde(default)]
    pub live_server_id: String,
    #[serde(default)]
    pub region: String,
    #[serde(default)]
    pub note: String,
    /// `None` from a `daal-deploy` that predates the field.
    #[serde(default)]
    pub record_index: Option<usize>,
}

/// The account audit, mirroring provider.AccountAudit.
///
/// `server_list_complete` is carried because it is the one field that
/// decides whether any orphan finding means anything: a resource is an
/// orphan because NO server stands behind it, and if the server list
/// could not be read that claim cannot be made about anything. A UI
/// that drops this boolean turns "could not look" into "nothing found",
/// which is the single most dangerous thing this report can say.
///
/// With `--with-servers` it also carries EVERY server on the account and
/// the paid things attached to nothing (`servers`, `leftovers`). A helper
/// older than the flag sends none of them, and `servers_listed` then
/// reads false: the list was not made, which is never "no servers".
#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct AccountAuditReport {
    #[serde(default)]
    pub provider: String,
    /// RFC3339, as the helper wrote it; "" from an old helper.
    #[serde(default, deserialize_with = "null_default")]
    pub checked_at: String,
    #[serde(default, deserialize_with = "null_default")]
    pub resources: Vec<AuditedResourceRow>,
    #[serde(default)]
    pub server_list_complete: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub warnings: Vec<String>,
    /// The record side of the join, one per `--record-file`.
    #[serde(default, deserialize_with = "null_default")]
    pub known: Vec<KnownRelayRow>,
    /// `servers` is the account's whole server list, from the same
    /// snapshot the audit judged. False from an old helper (no
    /// `--with-servers`) and when the flag was not asked for.
    #[serde(default)]
    pub servers_listed: bool,
    /// Every list the leftovers come from was read.
    #[serde(default)]
    pub leftovers_complete: bool,
    /// The price list was read.
    #[serde(default)]
    pub pricing_complete: bool,
    /// Currency of every `*_cents` field: "EUR" (Hetzner), "USD" (Vultr).
    #[serde(default, deserialize_with = "null_default")]
    pub currency: String,
    #[serde(default, deserialize_with = "null_default")]
    pub servers: Vec<ListedServerRow>,
    #[serde(default, deserialize_with = "null_default")]
    pub leftovers: Vec<ListedLeftoverRow>,
}

/// Which `--record-file` claims a listed server, and how
/// (provider.ServerClaim): `by` is `id`, `relay` or `address`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq, Eq)]
pub struct ServerClaimRow {
    #[serde(default, deserialize_with = "null_default")]
    pub by: String,
    #[serde(default)]
    pub record_index: usize,
}

/// A server's monthly price by part, in cents (provider.PriceParts).
/// `None` is unknown, never zero.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq, Eq)]
pub struct PricePartsRow {
    #[serde(default)]
    pub server: Option<i64>,
    #[serde(default)]
    pub primary_ipv4: Option<i64>,
    #[serde(default)]
    pub backups: Option<i64>,
    #[serde(default)]
    pub volumes: Option<i64>,
    #[serde(default)]
    pub floating_ips: Option<i64>,
}

/// One server on the hosting account, Daal's or not
/// (provider.ListedServer). Facts only: which one is "on this phone" is
/// decided by `servers::classify` from this phone's own records.
///
/// Every field the helper sends is declared here. A mirror that omits
/// one drops it silently on the way in (see `ServerTypeOption.currency`);
/// `bridge_round_trip_keeps_every_server_field` holds that line.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct ListedServerRow {
    #[serde(default, deserialize_with = "null_default")]
    pub id: String,
    #[serde(default, deserialize_with = "null_default")]
    pub name: String,
    #[serde(default, deserialize_with = "null_default")]
    pub status: String,
    #[serde(default, deserialize_with = "null_default")]
    pub server_type: String,
    #[serde(default, deserialize_with = "null_default")]
    pub location: String,
    #[serde(default, deserialize_with = "null_default")]
    pub public_ip: String,
    #[serde(default, deserialize_with = "null_default")]
    pub public_ipv6: String,
    /// RFC3339 (UTC, to the second); "" when the provider gave none.
    #[serde(default, deserialize_with = "null_default")]
    pub created: String,
    #[serde(default, deserialize_with = "null_default")]
    pub labels: std::collections::BTreeMap<String, String>,
    /// Both of Daal's ownership labels are on it.
    #[serde(default)]
    pub daal_marked: bool,
    /// The `daal-relay` label, only when `daal_marked`.
    #[serde(default, deserialize_with = "null_default")]
    pub daal_relay: String,
    /// The `daal-uses` label: the relay that took the server over.
    #[serde(default, deserialize_with = "null_default")]
    pub daal_uses: String,
    /// The name has the shape of a Daal derived relay name.
    #[serde(default)]
    pub derived_name: bool,
    /// The shared Daal-proven rule (S8) holds.
    #[serde(default)]
    pub provable: bool,
    /// Its IPv4 was on the account before it (a primary IPv4 a person
    /// moved there, a Vultr reserved IP), or that could not be read. An
    /// address match may then still claim it (§3.2 rule 5).
    #[serde(default)]
    pub ipv4_kept: bool,
    #[serde(default)]
    pub delete_protected: bool,
    #[serde(default)]
    pub rebuild_protected: bool,
    #[serde(default)]
    pub backups: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub primary_ipv4_id: String,
    #[serde(default)]
    pub primary_ipv4_auto_delete: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub floating_ip_ids: Vec<String>,
    #[serde(default, deserialize_with = "null_default")]
    pub volume_ids: Vec<String>,
    /// The sum of the known parts; `None` only when the server part
    /// itself is unknown.
    #[serde(default)]
    pub monthly_cents: Option<i64>,
    /// Every part is known.
    #[serde(default)]
    pub price_known: bool,
    #[serde(default)]
    pub price_parts: PricePartsRow,
    /// What deleting only this server stops billing.
    #[serde(default)]
    pub saves_cents: Option<i64>,
    #[serde(default)]
    pub claim: Option<ServerClaimRow>,
    /// The audit's verdict on this server, "" when it did not judge it.
    #[serde(default, deserialize_with = "null_default")]
    pub audit_verdict: String,
}

/// One paid thing attached to no server (provider.Leftover):
/// `primary-ip`, `volume`, `floating-ip`, `reserved-ip`, `block`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct ListedLeftoverRow {
    #[serde(default, deserialize_with = "null_default")]
    pub kind: String,
    #[serde(default, deserialize_with = "null_default")]
    pub id: String,
    #[serde(default, deserialize_with = "null_default")]
    pub name: String,
    #[serde(default, deserialize_with = "null_default")]
    pub location: String,
    #[serde(default, deserialize_with = "null_default")]
    pub address: String,
    #[serde(default)]
    pub size_gb: i64,
    #[serde(default, deserialize_with = "null_default")]
    pub created: String,
    #[serde(default)]
    pub daal_marked: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub daal_relay: String,
    #[serde(default)]
    pub monthly_cents: Option<i64>,
    #[serde(default)]
    pub price_known: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub audit_verdict: String,
    #[serde(default)]
    pub reclaimable: bool,
}

/// An existing server on the user's cloud account.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ExistingServer {
    pub id: String,
    pub name: String,
    pub status: String,
    pub server_type: String,
    pub region: String,
    pub public_ip: String,
    #[serde(default)]
    pub public_ipv6: String,
}

/// One cloud object, named the way `account-reclaim --only` takes it.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Hash, PartialOrd, Ord)]
pub struct ResourceRef {
    pub kind: String,
    pub id: String,
}

/// Args for `daal-deploy account-reclaim --yes --json`.
pub struct AccountReclaimArgs<'a> {
    pub provider: &'a str,
    pub token: &'a str,
    /// Every record this phone holds on that provider: a record protects
    /// everything it names.
    pub record_files: &'a [PathBuf],
    /// What the person ticked. Never empty from the app: an empty list
    /// means "every proven orphan" to the CLI, which is not a choice the
    /// person made.
    pub only: &'a [ResourceRef],
    /// Allow deleting a labelled server no record claims. Only ever set
    /// together with an explicit `--only server:<id>`.
    pub include_unclaimed_servers: bool,
}

/// One line of `account-reclaim --json` (provider.ReclaimOutcome).
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct ReclaimOutcomeRow {
    pub kind: String,
    pub id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub deleted: bool,
    #[serde(default)]
    pub reason: String,
    /// Closed set (contract D1-GO); "" from an older binary.
    #[serde(default)]
    pub code: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct AccountReclaimReport {
    #[serde(default)]
    pub provider: String,
    #[serde(default, deserialize_with = "null_default")]
    pub outcomes: Vec<ReclaimOutcomeRow>,
    #[serde(default, deserialize_with = "null_default")]
    pub warnings: Vec<String>,
}

/// Args for `daal-deploy account-delete-server --yes --json`: delete ONE
/// server a person picked on the Servers page, Daal's or not.
///
/// The helper deletes only when the server is still the one they saw
/// (`expect_*`, compared at the moment of the delete) and nothing this
/// phone holds claims it (the records, `claim_*`). Every refusal comes
/// back as an outcome code, never as an error.
pub struct AccountDeleteServerArgs<'a> {
    pub provider: &'a str,
    pub token: &'a str,
    /// Every record this phone holds on that provider.
    pub record_files: &'a [PathBuf],
    pub server_id: &'a str,
    pub expect_name: &'a str,
    /// RFC3339, compared to the second.
    pub expect_created_rfc3339: &'a str,
    pub expect_ipv4: Option<&'a str>,
    /// Server ids this phone holds as its own (journals, records).
    pub claim_server_ids: &'a [String],
    /// Addresses this phone holds as its own.
    pub claim_ips: &'a [String],
}

/// Args for `daal-deploy users-renew`.
pub struct UsersRenewArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
    pub ensure: &'a [String],
    pub replace: &'a [String],
    pub revoke: &'a [String],
}

/// One name's outcome in `users-renew`. `creds` is present only for
/// `provisioned`, and carries secrets: it is never logged.
#[derive(Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct RenewResultRow {
    pub name: String,
    /// `kept` | `provisioned` | `revoked` | `absent`.
    #[serde(default)]
    pub action: String,
    #[serde(default)]
    pub ok: bool,
    /// `""` | `unreachable` | `relay_full` | `too_old` | `refused` | `other`.
    #[serde(default)]
    pub error_code: String,
    #[serde(default)]
    pub error: String,
    #[serde(default)]
    pub creds: Option<UserCredsResult>,
}

impl std::fmt::Debug for RenewResultRow {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("RenewResultRow")
            .field("name", &self.name)
            .field("action", &self.action)
            .field("ok", &self.ok)
            .field("error_code", &self.error_code)
            .field("creds", &self.creds.as_ref().map(|_| "<redacted>"))
            .finish()
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct UsersRenewResult {
    #[serde(default, deserialize_with = "null_default")]
    pub users_before: Vec<String>,
    #[serde(default, deserialize_with = "null_default")]
    pub results: Vec<RenewResultRow>,
}

/// Args for `daal-deploy relay-health` (read-only).
pub struct RelayHealthArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    /// `None` = no cloud token stored: the server and management legs
    /// come back `not_checked`.
    pub token: Option<&'a str>,
    pub timeout_secs: u32,
    /// F19: also check the standby address. Only on "Check now"
    /// (decisions.md): an automatic check leaves a sealed standby alone.
    pub probe_standby: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthServerLeg {
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub error: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthManagementLeg {
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub error: String,
    /// The relay's `/identity` document, verbatim.
    #[serde(default)]
    pub identity: Option<serde_json::Value>,
    #[serde(default)]
    pub users: Option<Vec<String>>,
    /// F19: the address the relay answered on (empty: rec.PublicIP or
    /// not answered).
    #[serde(default)]
    pub answered_on: String,
    /// F19: something answers people but not the management port, so
    /// the firewall may not know this phone's address. `None` from a
    /// helper older than F19: the old text markers decide then.
    #[serde(default)]
    pub caller_suspect: Option<bool>,
    /// F19/F18: one state per address of the relay.
    #[serde(default, deserialize_with = "null_default")]
    pub addresses: Vec<HealthAddressLeg>,
    /// W3-11: the relay advertises `bind-address` (an address change
    /// needs it). `None`: not read, or a helper older than wave 7.
    #[serde(default)]
    pub can_bind_address: Option<bool>,
}

/// One address of the relay in a `relay-health` report (F19/F18): the
/// outside probes joined with the relay's own `bound_addresses`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthAddressLeg {
    #[serde(default)]
    pub ip: String,
    /// `in_use` | `standby` | `server` | `attached` | `bound`.
    #[serde(default)]
    pub role: String,
    /// `answers` | `no_answer` | `wrong_server` | `not_checked`.
    #[serde(default)]
    pub mgmt: String,
    /// `answers` | `no_answer` | `""` (not tried).
    #[serde(default)]
    pub data: String,
    #[serde(default)]
    pub error: String,
    #[serde(default)]
    pub bound: bool,
    #[serde(default)]
    pub on_interface: Option<bool>,
    #[serde(default)]
    pub accepts_locally: Option<bool>,
    #[serde(default)]
    pub lost_count: i64,
    #[serde(default)]
    pub restored_count: i64,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthWayLeg {
    pub family: String,
    #[serde(default)]
    pub port: i64,
    #[serde(default)]
    pub udp: bool,
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub error: String,
}

/// stdout of `daal-deploy relay-health`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct RelayHealthReport {
    #[serde(default)]
    pub v: i64,
    #[serde(default)]
    pub checked_at: String,
    #[serde(default)]
    pub server: HealthServerLeg,
    #[serde(default)]
    pub management: HealthManagementLeg,
    #[serde(default, deserialize_with = "null_default")]
    pub ways: Vec<HealthWayLeg>,
    #[serde(default, deserialize_with = "null_default")]
    pub limits: Vec<String>,
    /// The relay's own certificate, as seen in the way handshakes whose
    /// key matched the pin (specs/relay-v1.7.0.md section 12). Absent
    /// from a helper before relay-v1.7.0 and when no pinned way answered.
    #[serde(default)]
    pub cert: Option<HealthCert>,
    /// The relay's software release against the pinned one. Absent from
    /// an older helper and when `/identity` could not be read.
    #[serde(default)]
    pub relay: Option<HealthRelayRelease>,
}

/// `cert` of `daal-deploy relay-health`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthCert {
    /// When the certificate ends, unix seconds. 0 means not stated.
    #[serde(default)]
    pub not_after_unix: i64,
    /// The relay renews it by itself (`/identity` `renews_cert`).
    #[serde(default)]
    pub renews: bool,
    #[serde(default)]
    pub source: String,
}

/// `relay` of `daal-deploy relay-health`.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct HealthRelayRelease {
    /// `/identity` `relay_release`; empty when the relay states none.
    #[serde(default)]
    pub release: String,
    /// The release this app's helper builds new relays from.
    #[serde(default)]
    pub pinned: String,
    /// The relay runs older software than `pinned`.
    #[serde(default)]
    pub older: bool,
}

/// What `decommission --release-addresses` did with one address.
#[derive(Debug, Clone, Serialize, Deserialize, Default, PartialEq)]
pub struct AddressOutcome {
    pub id: String,
    #[serde(default)]
    pub ip: String,
    #[serde(default)]
    pub released: bool,
    /// `released` | `not_daal` | `still_attached` | `release_failed` |
    /// `in_use` (release-address only: the live relay uses it).
    #[serde(default)]
    pub code: String,
    /// Raw provider text. Details only.
    #[serde(default)]
    pub error: String,
}

/// Is this the bundled `daal-deploy` refusing a flag it does not know
/// (Go's flag package, exit 2)? Only then may a caller retry without it.
pub fn flag_not_defined(e: &BridgeError, flag: &str) -> bool {
    match e {
        BridgeError::SubprocessFailed { rc: 2, stderr } => {
            stderr.contains("flag provided but not defined") && stderr.contains(flag)
        }
        _ => false,
    }
}

/// `--hello-name <name>` when there is one. Left out for the address,
/// so a call for a relay without a site name is byte for byte what it
/// was before the switch existed.
fn push_hello_name(cmd: &mut Command, hello_name: Option<&str>) {
    if let Some(n) = hello_name.map(str::trim).filter(|n| !n.is_empty()) {
        cmd.arg("--hello-name").arg(n);
    }
}

/// Is this the bundled `daal-deploy` not knowing the verb at all?
pub fn verb_unknown(e: &BridgeError) -> bool {
    match e {
        BridgeError::SubprocessFailed { rc: 2, stderr } => {
            stderr.to_ascii_lowercase().contains("unknown subcommand")
        }
        _ => false,
    }
}

/// Trait so tests can substitute a mock without spawning a process.
pub trait CliRunner: Send + Sync {
    /// List existing servers on the user's cloud account.
    fn run_list_servers(&self, provider: &str, token: &str) -> Result<Vec<ExistingServer>>;

    /// List available server types with pricing for a provider+region.
    fn run_list_server_types(
        &self,
        provider: &str,
        region: &str,
        token: &str,
    ) -> Result<Vec<ServerTypeOption>>;

    /// `daal-deploy account-audit --json`. READ-ONLY: it enumerates
    /// and classifies, and never deletes.
    ///
    /// Takes no record on purpose. The orphan this answers for is born
    /// in the window where the wizard's record write never happened, so
    /// a lookup driven by the app's own rows would be blind to exactly
    /// the resource it was opened to find.
    ///
    /// `with_servers` adds `--with-servers`: every server on the account
    /// and the paid leftovers, from the same snapshot. A helper older
    /// than the flag is asked again without it; its report then has
    /// `servers_listed == false`.
    fn run_account_audit(
        &self,
        provider: &str,
        token: &str,
        record_files: &[PathBuf],
        with_servers: bool,
    ) -> Result<AccountAuditReport>;

    /// `daal-deploy account-reclaim --yes --json`. DESTRUCTIVE, and
    /// only ever called with an explicit `--only` list the person ticked.
    fn run_account_reclaim(&self, args: AccountReclaimArgs<'_>) -> Result<AccountReclaimReport>;

    /// `daal-deploy account-delete-server --yes --json`. DESTRUCTIVE:
    /// one server the person picked. The helper re-reads the server and
    /// refuses (as an outcome code) unless it is still the one they saw
    /// and nothing named in the args claims it. A helper without the
    /// verb fails with `verb_unknown`.
    fn run_account_delete_server(
        &self,
        args: AccountDeleteServerArgs<'_>,
    ) -> Result<AccountReclaimReport>;

    /// `daal-deploy users-renew`: re-create people on a relay in one
    /// firewall window. Progress names only, never credentials.
    fn run_users_renew(
        &self,
        args: UsersRenewArgs<'_>,
        priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<UsersRenewResult>;

    /// `daal-deploy relay-health`: read-only.
    fn run_relay_health(
        &self,
        args: RelayHealthArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RelayHealthReport>;

    fn run_pricing(
        &self,
        provider: &str,
        region: &str,
        server_type: &str,
        token: &str,
    ) -> Result<Pricing>;

    /// FRP-4b: invoke `daal-deploy provision` with `--progress-json`
    /// and stream every event line to `on_progress`. Returns the
    /// final OperatorRecord JSON (stdout) once the subprocess exits 0.
    fn run_provision(
        &self,
        args: ProvisionArgs<'_>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<String>;

    /// FRP-8: invoke `daal-deploy cdn-provision`, handing the
    /// Cloudflare token through a mode-0600 tempfile and returning
    /// the live FrontRecord JSON.
    fn run_cdn_provision(&self, args: CdnProvisionArgs<'_>) -> Result<CdnFrontResult>;

    /// FRP-9: invoke `daal-deploy cdn-rotate-path`. Re-uploads the
    /// rewrite worker with the new public path and rebinds the
    /// route. Hostname and origin path unchanged.
    fn run_cdn_rotate_path(&self, args: CdnRotatePathArgs<'_>) -> Result<CdnRotateResult>;

    /// FRP-9: invoke `daal-deploy cdn-rotate-hostname`. Migrates
    /// the proxied DNS to the new hostname and rebinds the worker
    /// on the new zone.
    fn run_cdn_rotate_hostname(&self, args: CdnRotateHostnameArgs<'_>) -> Result<CdnRotateResult>;

    /// FRP-9: invoke `daal-deploy cdn-rotate-origin`. Re-points
    /// the proxied A / AAAA records at the new origin IP. Hostname
    /// and public path unchanged. Origin-only path; the wizard
    /// MUST NOT re-sign the RelayPack.
    fn run_cdn_rotate_origin(&self, args: CdnRotateOriginArgs<'_>) -> Result<CdnRotateResult>;

    /// FRP-9: invoke `daal-deploy publish-freshness`. Builds and
    /// signs a freshness JSON document for the current SBP. The
    /// wizard calls this on L7 (path) and L8 (hostname) rotations
    /// after the RelayPack is re-signed. **Must not be called on
    /// L9 origin-only rotations** — bundle is unchanged, the
    /// existing freshness document is still valid.
    fn run_publish_freshness(
        &self,
        args: PublishFreshnessArgs<'_>,
    ) -> Result<PublishFreshnessResult>;

    /// FRP-7: invoke `daal-deploy reprovision`. This mutates the
    /// cloud-side box for L1/L2/L4/L5/L6 and returns the updated
    /// OperatorRecord JSON read back from `args.record_path`.
    fn run_reprovision(&self, args: ReprovisionArgs<'_>) -> Result<String>;

    /// FRP-7: invoke `daal-deploy assign-fip`. This is the L3
    /// fast path and returns the updated OperatorRecord JSON read
    /// back from `args.record_path`.
    ///
    /// TAKES THE SIGNING KEY SINCE WAVE 3c, and that is not a
    /// convenience. Attaching a floating IP is only the cloud half of
    /// an L3: a Hetzner address is routed to the server at the
    /// provider's network layer, but the guest OS does not answer on
    /// it until it is configured on the interface. `assign-fip` now
    /// tells the relay to do that, over a signed request inside an
    /// ephemeral firewall window — so it needs `--priv-key` and
    /// `--helper-ip` exactly like `rotate-credentials` does, and
    /// exits 2 without them rather than attaching an address nothing
    /// will ever answer on.
    fn run_assign_fip(&self, args: AssignFipArgs<'_>, priv_key: &[u8]) -> Result<String>;

    /// Give an address back. Never fails a rotation: the caller folds
    /// the outcome's warnings into its result instead, because the
    /// pack is already signed and committed and undoing that to tidy
    /// up a billing resource would be the wrong trade.
    ///
    /// Also signed since Wave 3c: the relay has to be told to drop the
    /// address BEFORE it returns to the provider pool, or the box keeps
    /// claiming an address another customer may be issued.
    fn run_release_fip(
        &self,
        args: ReleaseFipArgs<'_>,
        priv_key: &[u8],
    ) -> Result<ReleaseFipOutcome>;

    /// Teardown: invoke `daal-deploy decommission` to destroy the
    /// cloud resources this record owns — the VPS, the ephemeral
    /// SSH key and the baseline firewall.
    ///
    /// This is the only verb in the bridge whose whole point is to
    /// make the record's subject stop existing (and stop billing),
    /// so it reports **per resource** rather than pass/fail: a run
    /// that killed the server but could not reach the firewall is a
    /// materially different outcome from a clean sweep, and the user
    /// has to be told which one they got. Non-fatal cloud errors come
    /// back in `warnings` and are shown verbatim; only a failure that
    /// leaves the *server* alive is an `Err`, because that is the one
    /// the caller must not treat as "safe to forget this relay".
    fn run_decommission(&self, args: DecommissionArgs<'_>) -> Result<DecommissionResult>;

    /// PA-1: `daal-deploy release-address`. Exit 0 carries `released`,
    /// `not_daal`, `still_attached` or `in_use`; exit 6 `release_failed`
    /// (also a report, read from stdout). Exit 3 is "this hosting
    /// company cannot" and exit 2 an unknown verb or flag: both errors.
    fn run_release_address(&self, args: ReleaseAddressArgs<'_>) -> Result<AddressOutcome>;

    /// FRP-4b: invoke `daal-deploy bind-and-sign`, piping the
    /// 64-byte privkey through stdin (never to disk). Streams
    /// progress events; returns the parsed BindResult on success.
    fn run_bind_and_sign(
        &self,
        args: BindAndSignArgs<'_>,
        priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<BindResult>;

    /// Ask the relay who it is: `daal-deploy relay-identity`.
    ///
    /// Read-only on the relay. This is what makes a signature possible
    /// before the first recipient exists, on every provider — the
    /// record carries the relay's keys only where a provider adapter
    /// happened to read them over SSH. An older relay is
    /// [`RelayIdentityFetch::Unsupported`], never an error.
    fn run_relay_identity(
        &self,
        args: RelayIdentityArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RelayIdentityFetch>;

    /// FRP-4b: invoke `daal-deploy qr-fountain` and call
    /// `on_frame` for each JSON-line frame on stdout. The runner
    /// reads up to `max_frames` frames (0 means unbounded — the
    /// caller must stop the iteration via the bool return value).
    fn run_qr_fountain(
        &self,
        sbp_path: &Path,
        block_size: u32,
        max_frames: u32,
        seed: i64,
        on_frame: &mut dyn FnMut(FountainFrame) -> bool,
    ) -> Result<()>;

    /// FRP-7: invoke `daal-deploy rotate-recommend`. Either
    /// `args.explanation_json` is supplied (piped to stdin) or
    /// `args.context` is supplied (translated into --classification /
    /// --signal / --credential-leak / --exposure-mode flags). Returns
    /// the parsed [`RotationRecommendation`].
    fn run_rotate_recommend(&self, args: RotateRecommendArgs<'_>)
        -> Result<RotationRecommendation>;

    /// FRP-14: invoke `daal-deploy users-provision` against the
    /// box. The publisher Ed25519 private key is piped through
    /// stdin (never to disk). Returns the freshly minted
    /// per-recipient credentials.
    fn run_users_provision(
        &self,
        args: UsersProvisionArgs<'_>,
        priv_key: &[u8],
    ) -> Result<UserCredsResult>;

    /// FRP-14: invoke `daal-deploy users-revoke` against the box.
    /// Returns the box-side revocation timestamp.
    fn run_users_revoke(
        &self,
        args: UsersRevokeArgs<'_>,
        priv_key: &[u8],
    ) -> Result<UsersRevokeResult>;

    /// FRP-14: invoke `daal-deploy users-list` against the box.
    /// Returns the box's authoritative recipient roster.
    fn run_users_list(
        &self,
        args: UsersListArgs<'_>,
        priv_key: &[u8],
    ) -> Result<Vec<UserMetaResult>>;

    /// FRP-14 Layer 3b.5: invoke `daal-deploy users-pack-sbpx`.
    /// Wraps an existing `.sbp` plaintext into an age-v1 envelope
    /// addressed to one recipient. No box round-trip, no priv-key.
    fn run_users_pack_sbpx(&self, args: UsersPackSbpxArgs<'_>) -> Result<UsersPackSbpxResult>;

    /// Shared-.sbp path: invoke `daal-deploy users-pack-sbp`.
    fn run_users_pack_sbp(&self, args: UsersPackSbpArgs<'_>) -> Result<UsersPackSbpResult>;

    /// FRP-14 Layer 3d: invoke `daal-deploy users-unpack-sbpx`.
    /// Decrypts a `.sbpx` envelope using the recipient's X25519
    /// private key (piped through stdin as 64 hex chars). Writes
    /// the plaintext `.sbp` to `out_path`.
    fn run_users_unpack_sbpx(
        &self,
        args: UsersUnpackSbpxArgs<'_>,
        priv_key_hex: &str,
    ) -> Result<UsersUnpackSbpxResult>;

    /// Wave 3 Step 7 (L1): invoke `daal-deploy rotate-credentials`.
    ///
    /// A **targeted revocation**: it re-keys ONE named recipient across
    /// every inbound on the box and leaves every other recipient — and
    /// the box's REALITY keypair — alone. `args.name` is mandatory;
    /// there is deliberately no "rotate everything" call, because that
    /// would be a fleet-wide outage wearing a per-row button.
    fn run_rotate_credentials(
        &self,
        args: RotateCredentialsArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RotateCredentialsResult>;

    /// Wave 3 Step 7 (L2): invoke `daal-deploy rotate-tls`.
    ///
    /// Moves the relay's cover hostname and TLS parameters. It does NOT
    /// touch user credentials and does NOT touch the REALITY keypair —
    /// those are two other operations with two other blast radii. The
    /// publisher picks the replacement host (`provider.NextCoverSNI`
    /// excludes the burned one), so this call carries no SNI argument
    /// and reads the applied value back off the box.
    fn run_rotate_tls(
        &self,
        args: RotateTlsArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RotateTlsResult>;

    /// Network test: invoke `daal-deploy report-keygen --out -`. A
    /// fresh X25519 report key: the `daal1…` address goes into the Test
    /// relay's pack (`bind-and-sign --report-to`), the private half
    /// comes back over the pipe and nowhere else — the caller seals it
    /// into device custody. No network, no record, no signing key.
    ///
    /// The default answers "this helper has no such verb", which is
    /// what a `daal-deploy` built before the network test says.
    fn run_report_keygen(&self) -> Result<ReportKeygenResult> {
        Err(BridgeError::SubprocessFailed {
            rc: 2,
            stderr: "unknown subcommand \"report-keygen\"\n".into(),
        })
    }

    /// Network test: invoke `daal-deploy report-open --in <file>` with
    /// the report private key (64 hex) on stdin. Returns the report as
    /// the opener printed it: strictly validated v2 JSON. The report is
    /// UNTRUSTED: anyone who holds the address can make one.
    fn run_report_open(&self, in_path: &Path, priv_key_hex: &str) -> Result<String> {
        let _ = (in_path, priv_key_hex);
        Err(BridgeError::SubprocessFailed {
            rc: 2,
            stderr: "unknown subcommand \"report-open\"\n".into(),
        })
    }

    /// Optional add-ons (specs/optional-addons-v1.md §6): run one
    /// add-on verb of `daal-deploy`. Generic on purpose: each add-on's
    /// module (`addon_standby`, `addon_cdn`, `addon_google`) builds its
    /// own argv and reads its own JSON, so no add-on lane adds a method
    /// here or a `SubprocessRunner` arm.
    ///
    /// Returns the child's stdout (wiped when dropped). The default is
    /// what a `daal-deploy` without the verb says.
    fn run_addon(
        &self,
        req: AddonCliRequest<'_>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<Zeroizing<Vec<u8>>> {
        let _ = on_progress;
        Err(BridgeError::SubprocessFailed {
            rc: 2,
            stderr: format!(
                "unknown subcommand {:?}\n",
                req.args.first().map(String::as_str).unwrap_or("")
            ),
        })
    }

    /// What tells this helper binary from another: it changes when the
    /// app is updated (PUB-5). The note pass keeps it beside a
    /// `helper_too_old` signing and tries again only once it differs.
    /// '' when not known.
    fn helper_identity(&self) -> String {
        String::new()
    }
}

/// The exit code of an add-on verb that refused or whose check failed,
/// with the JSON that says why on stdout. [`CliRunner::run_addon`]
/// keeps that stdout, at the head of `SubprocessFailed::stderr`.
pub const ADDON_REFUSED_RC: i32 = 4;

/// One add-on invocation of `daal-deploy` ([`CliRunner::run_addon`]).
///
/// No `Debug`: `stdin` and `secret_files` carry secrets.
pub struct AddonCliRequest<'a> {
    /// argv after the binary, verb first, e.g.
    /// `["standby", "add", "--record-file", "<path>"]`. Never a secret:
    /// a secret goes in `secret_files` or `stdin`.
    pub args: Vec<String>,
    /// Secrets handed over as 0600 temp files: each `(flag, value)`
    /// becomes `<flag> <tempfile>`, and the file is removed when the
    /// child exits.
    pub secret_files: Vec<(&'a str, &'a str)>,
    /// Written to the child's stdin, then the pipe closes. Empty: stdin
    /// is null.
    pub stdin: &'a [u8],
    /// Add `--progress-json` and forward the JSON lines the child writes
    /// on stderr; every other stderr line goes into the failure text.
    pub progress: bool,
}

impl AddonCliRequest<'static> {
    /// A request with only an argv.
    pub fn args<I, S>(args: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: Into<String>,
    {
        AddonCliRequest {
            args: args.into_iter().map(Into::into).collect(),
            secret_files: Vec::new(),
            stdin: &[],
            progress: false,
        }
    }
}

/// What `daal-deploy report-keygen --out -` prints. The private half is
/// held in a `Zeroizing` string and never logged; `Debug` leaves it out.
#[derive(Clone)]
pub struct ReportKeygenResult {
    pub report_to: String,
    pub private_key_hex: Zeroizing<String>,
}

/// The JSON as printed; moved into [`ReportKeygenResult`] at once.
#[derive(Deserialize)]
struct ReportKeygenWire {
    report_to: String,
    private_key_hex: String,
}

impl ReportKeygenResult {
    /// Parse what `report-keygen --out -` printed.
    pub fn from_json(stdout: &[u8]) -> Result<Self> {
        let w: ReportKeygenWire = serde_json::from_slice(stdout)?;
        Ok(Self {
            report_to: w.report_to,
            private_key_hex: Zeroizing::new(w.private_key_hex),
        })
    }
}

impl std::fmt::Debug for ReportKeygenResult {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ReportKeygenResult")
            .field("report_to", &self.report_to)
            .finish_non_exhaustive()
    }
}

/// Wave 3 Step 7: args for `daal-deploy rotate-credentials`.
pub struct RotateCredentialsArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
    /// The box-side recipient name (`r1`, `r7`, …). Never empty — see
    /// [`CliRunner::run_rotate_credentials`].
    pub name: &'a str,
}

/// Wave 3 Step 7: args for `daal-deploy rotate-tls`.
pub struct RotateTlsArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
}

/// JSON returned by `daal-deploy rotate-credentials` — the Rust mirror
/// of `mgmt.RotatedCreds` (which embeds `mgmt.UserCreds`).
///
/// It is deliberately the provision shape plus rotation-specific fields,
/// because the pack minter consumes provision output: a rotation then
/// feeds the existing mint path with no translation layer.
///
/// EVERY credential field is carried, even ones this app never reads
/// itself. This struct is a TRANSPORT — the document is re-serialised
/// into the creds file that `users-pack-sbp[x]` parses — and serde drops
/// unknown keys silently, so a field omitted here is a field the pack
/// loses with no error anywhere. That is not hypothetical: `cover_sni`
/// and `mux_inbound` were echoed by the box and swallowed on this hop
/// once already.
///
/// EVERY field is `#[serde(default)]` on purpose. The box binary is a
/// hash-pinned artifact (`publisher/deploy/cloudinit/artifacts.go`) and
/// version-skews independently of this app, so a missing field must read
/// as "this relay did not tell us", never as a parse failure that hides
/// which half of the rotation actually happened.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct RotateCredentialsResult {
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub vless_uuid: String,
    #[serde(default)]
    pub reality_short_id: String,
    #[serde(default)]
    pub hy2_password: String,
    #[serde(default)]
    pub naive_password: String,
    #[serde(default)]
    pub ws_path: String,
    /// The embedded `UserCreds` spelling. Present because the struct is
    /// shared with the provision path; the rotation's own clock is
    /// `rotated_at_unix`.
    #[serde(default)]
    pub provisioned_at_unix: i64,
    /// Box-wide connection material, echoed so the pack rewrite does
    /// not have to fall back to a possibly-stale OperatorRecord.
    #[serde(default)]
    pub reality_public_key: String,
    #[serde(default)]
    pub tls_cert_sha256: String,
    #[serde(default)]
    pub tls_cert_pem: String,
    #[serde(default)]
    pub cover_sni: String,
    #[serde(default)]
    pub mux_inbound: bool,
    /// Wave 5 — shadowsocks-2022, echoed after a rotation exactly as on
    /// provision. The rotation replaces the recipient's uPSK only, so
    /// this is the LIVE box iPSK joined to the FRESH uPSK; the box
    /// assembles it, this side only carries it.
    #[serde(default)]
    pub ss_password: String,
    #[serde(default)]
    pub ss_method: String,
    /// Wave 5 — tuic, echoed after a rotation exactly as on provision.
    /// Empty when this relay does not serve the family, which is the
    /// same fail-closed signal the provision path uses: a rotation must
    /// not hand back credentials the minter would turn into a route
    /// nobody can dial.
    #[serde(default)]
    pub tuic_uuid: String,
    #[serde(default)]
    pub tuic_password: String,
    /// Wave 5 — anytls, echoed after a rotation exactly as on provision.
    /// Empty when this relay did not rotate an anytls row, which is the
    /// fail-closed signal: a rotation must never hand back a freshly
    /// minted password the box did not actually store.
    #[serde(default)]
    pub anytls_password: String,

    /// The box's own clock at the moment the rewritten config went live,
    /// so "when did this recipient's old UUID stop working?" has an
    /// answer.
    #[serde(default)]
    pub rotated_at_unix: i64,
    /// The legacy spelling the box still emits alongside it.
    #[serde(default)]
    pub generated_at_unix: i64,
    /// Every inbound whose user table the box actually rewrote.
    ///
    /// The honesty field, and the whole reason BUG-6 was a bug rather
    /// than a typo: a revocation that reached three of four inbounds
    /// leaves the leaked credential live on the fourth, and a 200 looks
    /// identical either way. Empty means nothing verified that the
    /// revocation was complete — which the caller must say out loud.
    #[serde(default)]
    pub updated_inbounds: Vec<String>,
    /// Must be false. It exists so "the box keypair was not touched" is
    /// something the publisher can CHECK rather than assume. True means
    /// every distributed pack just died, and the operator has to be told
    /// immediately rather than discovering it from silent disconnects.
    #[serde(default)]
    pub box_keys_rotated: bool,
    /// Anything the relay or the CLI wants said out loud. Rendered
    /// verbatim; never summarised.
    #[serde(default)]
    pub warnings: Vec<String>,
}

/// JSON returned by `daal-deploy rotate-tls`.
///
/// Note what is NOT here: the updated OperatorRecord. The CLI writes it
/// back to `--record-file` (mode 0600) rather than emitting it on
/// stdout, so the caller must read that file before deleting it — see
/// `relay_rotation::rotate_tls`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct RotateTlsResult {
    #[serde(default)]
    pub applied_at_unix: i64,
    /// The cover host the record now carries — the value the pack minter
    /// will use. Empty only if the CLI could not resolve one at all.
    #[serde(default)]
    pub cover_sni: String,
    #[serde(default)]
    pub previous_cover_sni: String,
    /// What the box says it applied, as opposed to what was asked for.
    /// Empty from a relay whose mgmt binary predates the echo, and that
    /// gap has to reach the screen: `cover_sni` is then what was
    /// REQUESTED, not what was verified.
    #[serde(default)]
    pub applied_sni: String,
    #[serde(default)]
    pub applied_handshake: String,
    /// Echo of what was asked for; the box does not echo a ws path.
    #[serde(default)]
    pub ws_path: String,
    /// Path the CLI wrote the updated OperatorRecord to.
    #[serde(default)]
    pub record_written: String,
    #[serde(default)]
    pub warnings: Vec<String>,
    /// The CLI's own account of what is left to do (sign again,
    /// publish). Informational: this app does both itself.
    #[serde(default)]
    pub next_step: String,
}

/// FRP-14: args for `daal-deploy users-provision`.
pub struct UsersProvisionArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
    pub name: &'a str,
}

/// FRP-14: args for `daal-deploy users-revoke`.
pub struct UsersRevokeArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
    pub name: &'a str,
}

/// FRP-14: args for `daal-deploy users-list`.
pub struct UsersListArgs<'a> {
    pub record_path: &'a Path,
    pub helper_ip: &'a str,
    pub token: &'a str,
}

/// FRP-14: JSON returned by `daal-deploy users-provision`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UserCredsResult {
    pub name: String,
    pub vless_uuid: String,
    pub reality_short_id: String,
    pub hy2_password: String,
    pub naive_password: String,
    pub ws_path: String,
    pub provisioned_at_unix: i64,
    // FRP-14 Tier-2 box-wide connection material (empty on a pre-Tier-2
    // box). Needed to assemble the client outbound in the pack step.
    #[serde(default)]
    pub reality_public_key: String,
    #[serde(default)]
    pub tls_cert_sha256: String,
    /// The box's data-plane leaf cert (PEM) — naive's trusted root
    /// (Cronet). Without it the naive outbound can't be assembled.
    #[serde(default)]
    pub tls_cert_pem: String,

    // Wave 2 fields. They were added to `mgmt.UserCreds` on the Go side
    // and never here, which is the SAME silent-drop bug in a second
    // language: serde discards unknown keys exactly as encoding/json
    // does, so the box echoed both values, this struct omitted them, and
    // the creds file this app re-serialises for `users-pack-sbp[x]` lost
    // them with no error anywhere. `mux_inbound` is the one that bites —
    // `clientParamsFromCredsFile` gates mux emission on it and has no
    // fallback, so every pack minted through the wizard came out without
    // multiplexing. Anything the box learns and the minter reads MUST
    // appear here.
    /// The cover host this box actually serves, read off its own live
    /// inbound. Authoritative over the OperatorRecord, which only
    /// records what was *requested* — `/rotate-tls` can move the box.
    #[serde(default)]
    pub cover_sni: String,
    /// Whether every vless-family inbound carries an enabled multiplex
    /// block. The client may emit a mux outbound ONLY when this is true:
    /// mux client vs mux-less inbound fails hard, while a mux inbound
    /// serves a plain client fine. False is the safe default.
    #[serde(default)]
    pub mux_inbound: bool,

    // Wave 5 — shadowsocks-2022. Declared here for the same reason the
    // two fields above are, and it is not a theoretical risk: this
    // struct is what `recipient_book.rs` runs through
    // `serde_json::to_value` to produce the creds file the pack step
    // reads, so a field omitted here never reaches the minter. That is
    // exactly how `mux_inbound` came to be inert for an entire wave.
    /// The shadowsocks outbound's `password` VERBATIM: the box has
    /// already joined its box-wide iPSK to this recipient's uPSK with a
    /// colon. Do not split, re-join or re-encode it — SS-2022 decodes
    /// each half with padded base64-std and the separator is part of
    /// the wire format. Empty means this relay does not serve the
    /// family (its mgmt binary predates it), and the minter refuses the
    /// route rather than shipping one that cannot authenticate.
    #[serde(default)]
    pub ss_password: String,
    /// The method the box actually serves, today always
    /// `2022-blake3-aes-128-gcm`. Echoed rather than assumed because
    /// the PSK length follows from it.
    #[serde(default)]
    pub ss_method: String,
    /// Wave 5 — tuic. Same transport-struct rule as the fields above:
    /// omitted here, dropped from the creds file, invisible everywhere.
    ///
    /// tuic authenticates on the PAIR, so both halves are required and
    /// neither has a default. Their ABSENCE is the load-bearing signal:
    /// the box sends them only when its live config really carries a
    /// tuic-in row for this recipient, which is false both on a relay
    /// whose toolbox profile did not enable the family and on a relay
    /// running an mgmt binary that predates it — a real state, because
    /// cloud-init and `daal-relay-mgmt` are pinned as separate
    /// artifacts. The minter refuses the route without them rather than
    /// shipping a tier nobody can authenticate against.
    ///
    /// The uuid is NOT the VLESS uuid: a shared identifier would link
    /// the recipient across two tiers in one leaked pack, and rotating
    /// one would leave the leak live on the other.
    #[serde(default)]
    pub tuic_uuid: String,
    #[serde(default)]
    pub tuic_password: String,
    /// Wave 5 — anytls. THE SAME RULE AS EVERY FIELD ABOVE, and it was
    /// broken again here: this struct is what `recipient_book.rs` runs
    /// through `serde_json::to_value` to write the creds file
    /// `users-pack-sbp` reads, so a field the box echoes and this
    /// struct omits is discarded with no error anywhere. The box has
    /// echoed `anytls_password` since the family landed; without this
    /// declaration the minter read `""`, `ClientOutboundForFamily`
    /// refused the anytls route, and `RewriteProfilesForRecipient`
    /// failed the WHOLE pack on it — the recipient got nothing, not a
    /// pack missing one route.
    ///
    /// Empty means this relay does not serve anytls (its
    /// `daal-relay-mgmt` binary predates the family). The minter now
    /// drops just that route and reports it.
    #[serde(default)]
    pub anytls_password: String,
}

/// FRP-14: JSON returned by `daal-deploy users-revoke`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UsersRevokeResult {
    pub revoked_at_unix: i64,
}

/// FRP-14: an entry of the JSON returned by `daal-deploy users-list`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UserMetaResult {
    pub name: String,
    pub provisioned_at_unix: i64,
}

/// FRP-14 Layer 3b.5: args for `daal-deploy users-pack-sbpx`.
pub struct UsersPackSbpxArgs<'a> {
    pub in_sbp_path: &'a Path,
    pub recipient_pub_hex: &'a str,
    pub out_sbpx_path: &'a Path,
    /// FRP-14 Tier-2: per-recipient creds JSON path (mgmt provision
    /// shape) + box server IP. When both are set, the pack step
    /// rewrites the inner .sbp's profiles with real client outbounds.
    /// Both None preserves the Tier-1 envelope-unchanged behaviour.
    pub creds_file_path: Option<&'a Path>,
    pub server: Option<&'a str>,
    /// OperatorRecord.cover_sni for this relay. Used only when the box's
    /// creds payload carries none — i.e. when the relay runs an
    /// mgmt binary older than the cover-host echo. Without it such a
    /// pack advertises the legacy fleet-wide constant against a box
    /// serving a pool host, and the REALITY tier dies silently.
    pub cover_sni: Option<&'a str>,
    // No `--hello-name` here, on purpose (review W3-3C-R4). The helper
    // takes the name from the signed pack it rewrites (relaypack
    // withSignedHello), so a file always says what the signature says.
    // A name passed from the record could differ from the signed one
    // and make files a phone refuses.
}

/// FRP-14 Layer 3b.5: JSON returned by `daal-deploy users-pack-sbpx`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UsersPackSbpxResult {
    pub sbpx_path: String,
    pub plaintext_size: i64,
    pub sbpx_size: i64,
    /// The file carries the update secret the creds JSON offered. False
    /// from a helper too old to know the field (it ignores the secret).
    #[serde(default)]
    pub update_secret: bool,
    /// Field test: the file carries the tester member the creds JSON
    /// offered (`"field_test": true`). False from a helper too old to
    /// know the member.
    #[serde(default)]
    pub field_test: bool,
}

/// Shared-.sbp path: args for `daal-deploy users-pack-sbp`. Rewrites a
/// signed .sbp's profiles with ONE shared box user's creds (no envelope,
/// no recipient pubkey) so any phone can import + connect it.
pub struct UsersPackSbpArgs<'a> {
    pub in_sbp_path: &'a Path,
    pub creds_file_path: &'a Path,
    pub server: &'a str,
    pub out_sbp_path: &'a Path,
    /// See `UsersPackSbpxArgs::cover_sni`.
    pub cover_sni: Option<&'a str>,
    // No `--hello-name`: see `UsersPackSbpxArgs`.
}

/// JSON returned by `daal-deploy users-pack-sbp`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UsersPackSbpResult {
    pub sbp_path: String,
    pub sbp_size: i64,
    pub shared: bool,
    /// See `UsersPackSbpxResult::update_secret`.
    #[serde(default)]
    pub update_secret: bool,
}

/// FRP-14 Layer 3d: args for `daal-deploy users-unpack-sbpx`.
pub struct UsersUnpackSbpxArgs<'a> {
    pub in_sbpx_path: &'a Path,
    pub out_sbp_path: &'a Path,
}

/// FRP-14 Layer 3d: JSON returned by `daal-deploy users-unpack-sbpx`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct UsersUnpackSbpxResult {
    pub plaintext_path: String,
    pub plaintext_size: i64,
    pub sbpx_size: i64,
}

/// Static shape passed to `run_provision`. Field names correspond
/// to the `daal-deploy provision` flags 1:1.
pub struct ProvisionArgs<'a> {
    pub provider: &'a str,
    pub region: &'a str,
    pub server_type: &'a str,
    pub toolbox_profile: &'a str,
    pub families: Vec<&'a str>,
    pub helper_ip: &'a str,
    pub pubkey_file: &'a Path,
    pub token: &'a str,
    pub dry_run: bool,
    /// When non-empty, rebuild this existing server instead of creating new.
    pub existing_server_id: &'a str,
    /// The REALITY cover host this relay must advertise, or "" to let
    /// `daal-deploy` pick one from the pool for a brand-new relay.
    ///
    /// LOAD-BEARING ON REPROVISION. `daal-deploy provision` derives the
    /// pool host from the derived server name, which is a pure function
    /// of (publisher key, region) and does not change when a box is
    /// rebuilt. So an L2 rotation — whose whole purpose is to move the
    /// relay off a burned cover host — would compute the ORIGINAL host
    /// again and hand the operator back the exact name they paid a full
    /// rebuild to escape. `reprovision` writes the rotated host into the
    /// record; this field is how it survives the `provision` that
    /// follows.
    pub cover_sni: &'a str,
    /// Destroy the box if provisioning fails after it was created.
    ///
    /// `daal-deploy`'s own default is false — for a CLI operator, a box
    /// that failed its health wait is worth keeping: they have the id in
    /// their scrollback and the idempotent retry can reuse it. Neither
    /// is true from the app. `provision_run` only writes the
    /// OperatorRecord back on success, so a failure persists
    /// `server_id: ""` and the mgmt port that was minted for that box is
    /// gone with the process; the retry path then refuses ("existing
    /// server requires persisted MgmtPort") because it cannot know the
    /// port the running box was configured with. The kept box is
    /// therefore unusable *and* unnamed — a billing server the app can
    /// only reach by re-deriving its name at teardown. Rolling back
    /// stops the meter at the moment of failure and frees the derived
    /// name so "Try again" works.
    pub rollback_on_failure: bool,
    /// Where the child journals every cloud object BEFORE and AS it is
    /// created (`--journal`). The child holds an exclusive lock on it
    /// for its whole life. `None` only from callers that predate it.
    pub journal_path: Option<&'a Path>,
    /// The app's Cancel (`--cancel-file`): the child stops once this
    /// file exists, and rolls back what it created
    /// (`rollback_on_failure`). `None` from callers that cannot cancel.
    pub cancel_file: Option<&'a Path>,
}

/// Static shape passed to `daal-deploy cdn-provision`.
pub struct CdnProvisionArgs<'a> {
    pub hostname: &'a str,
    /// The zone to put a random label in when `hostname` is empty.
    pub zone: &'a str,
    pub origin_ip: &'a str,
    pub origin_ipv6: &'a str,
    pub origin_path: &'a str,
    /// Must be empty or equal `origin_path`: there is no Worker any
    /// more (D-5), so the helper refuses anything else.
    pub public_path: &'a str,
    /// The relay door's port; 0 is the helper's default (8448).
    pub origin_port: u16,
    /// The relay's own Hetzner firewall id (`daal-relay-<server id>`'s
    /// numeric id). Required: the Cloudflare-ranges rule goes on it,
    /// and the helper refuses to create a firewall attached to nothing.
    pub firewall_id: &'a str,
    pub out_dir: &'a Path,
    pub cf_token: &'a str,
    pub cloud_token: &'a str,
}

/// `CdnFrontResult` mirrors publisher/deploy/cloudflare.FrontRecord.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CdnFrontResult {
    pub hostname: String,
    pub zone_id: String,
    pub public_path: String,
    pub origin_path: String,
    pub worker_route_id: String,
    pub firewall_id: String,
    pub origin_ca_fingerprint: String,
    pub origin_ca_cert_path: String,
    pub origin_ca_priv_path: String,
    pub aop_client_cert_path: String,
    pub aop_enabled: bool,
}

/// FRP-9 commit 1/8: `daal-deploy cdn-rotate-path` args. The
/// rotate path changes the visible random path; the stable
/// origin path is untouched. Caller is expected to re-sign the
/// RelayPack and re-publish the freshness JSON document after
/// this call returns; this struct doesn't model that step.
pub struct CdnRotatePathArgs<'a> {
    pub front_id: i64,
    pub hostname: &'a str,
    pub zone_id: &'a str,
    pub account_id: &'a str,
    pub old_route_id: &'a str,
    pub origin_path: &'a str,
    pub new_public_path: &'a str,
    pub cf_token: &'a str,
}

/// FRP-9 commit 1/8: `daal-deploy cdn-rotate-hostname` args. The
/// hostname changes; public path + origin IP unchanged. Caller
/// re-signs the RelayPack afterwards.
pub struct CdnRotateHostnameArgs<'a> {
    pub front_id: i64,
    pub old_hostname: &'a str,
    pub old_zone_id: &'a str,
    pub public_path: &'a str,
    pub origin_path: &'a str,
    pub new_hostname: &'a str,
    pub origin_ipv4: &'a str,
    pub origin_ipv6: &'a str,
    pub cf_token: &'a str,
}

/// FRP-9 commit 1/8: `daal-deploy cdn-rotate-origin` args. Origin
/// IP changes; hostname + public path unchanged. **Caller MUST
/// NOT re-sign the RelayPack** — origin-only is invisible to the
/// family per supplement §14.4.
pub struct CdnRotateOriginArgs<'a> {
    pub front_id: i64,
    pub hostname: &'a str,
    pub zone_id: &'a str,
    pub new_origin_ipv4: &'a str,
    pub new_origin_ipv6: &'a str,
    pub cf_token: &'a str,
}

/// FRP-9 commit 4/8: `daal-deploy publish-freshness` args.
/// Either `root_priv_path` or (`subkey_priv_path` +
/// `subkey_cert_path`) must be set; sub-key wins when both are
/// supplied. The wizard ALWAYS prefers an active sub-key when one
/// is recorded for the operator; the root-key path is the
/// bootstrap fallback.
pub struct PublishFreshnessArgs<'a> {
    pub relay_pack_id: &'a str,
    pub current_bundle_sha256: &'a str,
    pub current_signed_url: &'a str,
    pub publisher_pub_hex: &'a str,
    pub root_priv_path: Option<&'a Path>,
    pub subkey_priv_path: Option<&'a Path>,
    pub subkey_cert_path: Option<&'a Path>,
    pub out_file: Option<&'a Path>,
    pub now_unix: i64,
    /// The monotonic counter stamped into the document. Zero lets the
    /// CLI derive it from the publish timestamp; the wizard always
    /// supplies max(last_published + 1, now) so a publishing machine
    /// whose clock went backwards cannot mint a document every already
    /// -provisioned recipient will reject as a rollback.
    pub sequence: u64,
    /// The last sequence this wizard published for this pack. The CLI
    /// refuses to publish anything that does not strictly exceed it,
    /// which is the only place the counter has an owner.
    pub min_sequence: u64,
    /// The relay_pack_ids this pack replaces, newest first.
    ///
    /// WITHOUT THESE THE DOCUMENT REACHES NOBODY AFTER A ROTATION. The
    /// pack id is a hash of provider|server_id|region|public_ip|
    /// families — exactly the fields L3/L4/L5/L6 change — so the rung
    /// that repairs a relay also renames it, and a recipient matching
    /// on the id it has installed rejects the new document as
    /// belonging to a different pack.
    pub supersedes: &'a [String],
    /// Wave 3 Step 8: the endpoint set to ADVERTISE inside the
    /// document, as `provider=https://url`. The document names every
    /// mirror so a recipient that reached one blocked-but-alive mirror
    /// learns the others even if its pack predates them.
    pub mirrors: &'a [String],
    /// Wave 3 Step 8: where to actually upload. Empty fields mean
    /// "build and sign only" — which the CLI reports on stderr as
    /// NOT PUBLISHED rather than treating as success.
    pub upload: &'a FreshnessUploadArgs,
}

/// Wave 3 Step 8: per-provider upload routing for
/// `daal-deploy publish-freshness`.
///
/// The two secret fields are PATHS, not bytes. `daal-deploy` reads
/// credentials only from files (same contract as the publisher signing
/// key and the Cloudflare token), so the wizard decrypts from
/// DeviceCustody into a mode-0600 file for the length of one
/// subprocess and wipes it afterwards. Nothing here may ever become a
/// command-line argument: argv is world-readable on Linux.
#[derive(Debug, Clone, Default)]
pub struct FreshnessUploadArgs {
    pub r2_account: String,
    pub r2_bucket: String,
    pub r2_object_key: String,
    pub r2_public_url: String,
    /// The access key ID is passed as an argument because it is an
    /// identifier rather than an authenticator; the SECRET half never
    /// leaves the file.
    pub r2_access_key_id: String,
    pub r2_secret_file: Option<PathBuf>,
    pub gh_owner: String,
    pub gh_repo: String,
    pub gh_path: String,
    pub gh_branch: String,
    pub gh_public_url: String,
    pub gh_pat_file: Option<PathBuf>,
    /// The Google update channel (add-on 3): the web-app `/exec` URL
    /// with its `?k=`, and the write key (64 hex) in a 0600 file. Both
    /// or neither; the CLI refuses one without the other.
    pub appsscript_url: String,
    pub appsscript_write_key_file: Option<PathBuf>,
    /// The signed credential-less pack the document names, carried
    /// inline in the container. Optional.
    pub appsscript_pack_file: Option<PathBuf>,
    /// A standby key to carry in the container. Optional.
    pub appsscript_standby_key_file: Option<PathBuf>,
}

impl FreshnessUploadArgs {
    /// True when at least one provider is fully specified. The CLI
    /// refuses a partially-specified provider, so this only gates
    /// "should we pass any upload flags at all".
    pub fn has_any(&self) -> bool {
        self.r2_secret_file.is_some()
            || self.gh_pat_file.is_some()
            || self.appsscript_write_key_file.is_some()
    }
}

/// One mirror's outcome, as reported by `publish-freshness`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct PublishedMirror {
    pub provider: String,
    #[serde(default)]
    pub url: String,
    #[serde(default)]
    pub ok: bool,
    #[serde(default)]
    pub error: String,
    /// The request that stores the document was sent (design-2G D3).
    /// None from an older helper.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub sent: Option<bool>,
    /// That request got an answer. With `sent` true and `ok` false, an
    /// answer is a refusal: the mirror did not store the document.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub answered: Option<bool>,
    /// The Google channel only: whether the container of this upload held
    /// the signed pack (KEPT-GOOGLE-FIT). None from an older helper or
    /// another kind, which reads as not inside.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub pack_inside: Option<bool>,
}

impl PublishedMirror {
    /// The mirror may hold the document although it did not say so.
    /// Only two facts rule it out: the request was never sent, or it
    /// was sent and answered with a refusal. A row without the members
    /// (an older helper) may hold it: a release decided on that row
    /// must stay on the side that keeps the old address answering.
    pub fn may_hold(&self) -> bool {
        self.ok || !matches!((self.sent, self.answered), (Some(false), _) | (Some(true), Some(true)))
    }
}

/// FRP-9 commit 4/8: result shape returned by
/// `daal-deploy publish-freshness`. `signed_doc_b64` always carries
/// the bytes.
///
/// This comment used to end "published_url is empty until the live
/// backend SDK (R2 / GH Pages) is wired in a follow-up". That
/// follow-up landed at Wave 3b: both backends are real
/// (`publisher/deploy/freshness/backends/r2` signs AWS SigV4,
/// `.../ghpages` PUTs the contents API), and `cli.go` sets
/// `published_url` to the first mirror that accepted the write.
/// Reading `published_url == ""` as "not implemented yet" rather than
/// as "every mirror refused" is exactly backwards, which is why the
/// stale sentence is called out instead of just deleted.
///
/// `published_url` is still the WRONG field to render: it is only the
/// first success and says nothing about the others. Use `published`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct PublishFreshnessResult {
    pub signed_doc_b64: String,
    pub signed_doc_path: String,
    pub relay_pack_id: String,
    pub current_bundle_sha256: String,
    pub published_url: String,
    /// Monotonic document counter. A recipient ignores a document whose
    /// sequence is not higher than the last one it accepted, so this is
    /// what makes a replayed old document harmless.
    #[serde(default)]
    pub sequence: u64,
    /// RFC3339 instant after which recipients stop trusting the
    /// document.
    #[serde(default)]
    pub not_after: String,
    /// One row per configured mirror. THIS is the field the wizard's
    /// honesty ledger is written from; `published_url` is only the
    /// first success and says nothing about the others.
    #[serde(default)]
    pub published: Vec<PublishedMirror>,
}

/// `daal-deploy sign-freshness` (specs/update-ladder-v2.md §6.6): sign
/// one freshness document into a file, with no upload. The app uses it
/// for the note document a full note carries (§6.1 B1 step 4).
///
/// Every member is a path or a public value; the key is a 0600 file the
/// caller wrote and wipes. No `Debug` on purpose: nothing here needs it
/// and paths to key files stay out of log lines.
pub struct SignFreshnessArgs<'a> {
    pub relay_pack_id: &'a str,
    pub current_bundle_sha256: &'a str,
    pub publisher_pub_hex: &'a str,
    pub root_priv_path: Option<&'a Path>,
    pub subkey_priv_path: Option<&'a Path>,
    pub subkey_cert_path: Option<&'a Path>,
    /// The signed pack the document names. The helper checks its hash
    /// and whether it fits a note; it does not parse it.
    pub pack_file: &'a Path,
    pub out_file: &'a Path,
    pub sequence: u64,
    /// Always passed, 0 at the first event.
    pub min_sequence: u64,
    pub supersedes: &'a [String],
    /// `provider=https://url`; empty unless the mirror kinds meet the floor.
    pub mirrors: &'a [String],
    /// The pack address; empty means a notes-only document.
    pub current_signed_url: &'a str,
    pub ttl_hours: u32,
    pub now_unix: i64,
}

/// The life the app asks for a note document (§6.3): 15 days.
pub const NOTE_DOCUMENT_TTL_HOURS: u32 = 360;

/// The argument list for `sign-freshness`, verb first, in the order of
/// the listing in §6.6. The shared vector pins this list
/// (`sign-freshness.args.json`), so a flag name that drifts between the
/// helper and the app fails a test before anything runs.
pub fn sign_freshness_argv(a: &SignFreshnessArgs<'_>) -> Vec<String> {
    let mut v: Vec<String> = vec![
        "sign-freshness".into(),
        "--relay-pack-id".into(),
        a.relay_pack_id.into(),
        "--current-bundle-sha256".into(),
        a.current_bundle_sha256.into(),
        "--publisher-pub-hex".into(),
        a.publisher_pub_hex.into(),
    ];
    if let Some(p) = a.subkey_priv_path {
        v.push("--subkey-priv-file".into());
        v.push(p.to_string_lossy().into_owned());
        if let Some(c) = a.subkey_cert_path {
            v.push("--subkey-cert-file".into());
            v.push(c.to_string_lossy().into_owned());
        }
    } else if let Some(p) = a.root_priv_path {
        v.push("--root-priv-file".into());
        v.push(p.to_string_lossy().into_owned());
    }
    v.push("--pack-file".into());
    v.push(a.pack_file.to_string_lossy().into_owned());
    v.push("--out-file".into());
    v.push(a.out_file.to_string_lossy().into_owned());
    v.push("--sequence".into());
    v.push(a.sequence.to_string());
    v.push("--min-sequence".into());
    v.push(a.min_sequence.to_string());
    for id in a.supersedes {
        v.push("--supersedes".into());
        v.push(id.clone());
    }
    for m in a.mirrors {
        v.push("--mirror".into());
        v.push(m.clone());
    }
    if !a.current_signed_url.is_empty() {
        v.push("--current-signed-url".into());
        v.push(a.current_signed_url.into());
    }
    v.push("--ttl-hours".into());
    v.push(a.ttl_hours.to_string());
    v.push("--now-unix".into());
    v.push(a.now_unix.to_string());
    v
}

/// What `sign-freshness` prints on stdout, success or failure (§6.6).
/// The app reads `code`, never the exit status.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
#[serde(default)]
pub struct SignFreshnessAnswer {
    pub ok: bool,
    pub verb: String,
    pub code: String,
    pub relay_pack_id: String,
    pub sequence: u64,
    pub last_modified: String,
    pub not_after: String,
    pub notes_only: bool,
    pub pack_inline: bool,
    pub doc_bytes: u64,
    pub pack_bytes: u64,
    pub pack_max: u64,
    pub min_sequence: u64,
    pub signed_doc_path: String,
}

/// Why a `sign-freshness` call gave no signed document.
#[derive(Debug)]
pub enum SignFreshnessFail {
    /// The verb answered: its JSON (`code` is set, or `exit_<n>` when
    /// the answer had none).
    Answer(SignFreshnessAnswer),
    /// The bundled helper does not know the verb (B5).
    TooOld,
    /// The helper could not be run, or its answer could not be read.
    Bridge(String),
}

impl SignFreshnessFail {
    /// The code word kept on the switch's row (`sign_code`).
    pub fn code(&self) -> String {
        match self {
            SignFreshnessFail::Answer(a) => a.code.clone(),
            SignFreshnessFail::TooOld => "helper_too_old".into(),
            SignFreshnessFail::Bridge(_) => "helper".into(),
        }
    }
}

/// Run `sign-freshness` through the generic add-on runner, which keeps
/// this verb's stdout on a failing exit (see `run_addon`).
pub fn run_sign_freshness(
    cli: &dyn CliRunner,
    args: &SignFreshnessArgs<'_>,
) -> std::result::Result<SignFreshnessAnswer, SignFreshnessFail> {
    let req = AddonCliRequest {
        args: sign_freshness_argv(args),
        secret_files: Vec::new(),
        stdin: &[],
        progress: false,
    };
    match cli.run_addon(req, &mut |_| {}) {
        Ok(out) => {
            let a: SignFreshnessAnswer = serde_json::from_slice(&out)
                .map_err(|_| SignFreshnessFail::Bridge("sign-freshness: unreadable answer".into()))?;
            if a.ok {
                Ok(a)
            } else {
                Err(SignFreshnessFail::Answer(with_code(a, 0)))
            }
        }
        Err(e) if verb_unknown(&e) => Err(SignFreshnessFail::TooOld),
        Err(BridgeError::SubprocessFailed { rc, stderr }) => {
            let a = first_json_object(&stderr)
                .and_then(|v| serde_json::from_value::<SignFreshnessAnswer>(v).ok())
                .unwrap_or_default();
            Err(SignFreshnessFail::Answer(with_code(a, rc)))
        }
        Err(e) => Err(SignFreshnessFail::Bridge(e.to_string())),
    }
}

fn with_code(mut a: SignFreshnessAnswer, rc: i32) -> SignFreshnessAnswer {
    a.ok = false;
    if a.code.is_empty() {
        a.code = format!("exit_{rc}");
    }
    a
}

/// The first JSON object in a failure text (a verb's stdout is kept at
/// its head).
fn first_json_object(text: &str) -> Option<serde_json::Value> {
    let start = text.find('{')?;
    serde_json::Deserializer::from_str(&text[start..])
        .into_iter::<serde_json::Value>()
        .next()?
        .ok()
        .filter(serde_json::Value::is_object)
}

/// FRP-9 rotate result; mirrors the parts of the FrontRecord that
/// can change in a rotation.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct CdnRotateResult {
    pub hostname: String,
    pub zone_id: String,
    pub public_path: String,
    pub worker_route_id: String,
    pub origin_ipv4: String,
    pub origin_ipv6: String,
}

/// Static shape passed to `run_reprovision`.
pub struct ReprovisionArgs<'a> {
    pub record_path: &'a Path,
    pub token: &'a str,
    pub regen_credentials: bool,
    pub new_sni: Option<&'a str>,
    pub new_ws_path: Option<&'a str>,
    pub new_toolbox_profile: Option<&'a str>,
}

/// Static shape passed to `run_assign_fip`.
pub struct AssignFipArgs<'a> {
    pub record_path: &'a Path,
    pub token: &'a str,
    /// Helper's outbound public IP. Required: the bind leg opens a
    /// per-caller firewall window on the relay's mgmt port, and there
    /// is no window without an address to open it for.
    pub helper_ip: &'a str,
    pub fip_id: &'a str,
}

/// Static shape passed to `run_release_fip`.
///
/// Releasing is a SEPARATE verb from attaching on purpose, and the
/// rotation calls it only after the new pack is signed and the history
/// row is committed. Between the attach and this call the relay answers
/// on BOTH addresses, so every already-distributed pack keeps working;
/// releasing earlier would open a window in which a failure leaves
/// recipients holding a pack for an address that routes nowhere.
pub struct ReleaseFipArgs<'a> {
    pub record_path: &'a Path,
    pub token: &'a str,
    /// Helper's outbound public IP — see [`AssignFipArgs::helper_ip`].
    pub helper_ip: &'a str,
    /// The address to give back. Empty means "the one on the record",
    /// which is NOT what a rotation wants — it wants the PRIOR id.
    pub fip_id: &'a str,
    /// The prior ADDRESS, for the relay's unbind.
    ///
    /// The provider speaks ids and the box speaks addresses. When
    /// `fip_id` is the id the record names, the CLI resolves the
    /// address from the record — but a rotation has already replaced
    /// the record with the swap's OUTPUT (the new id, the new address)
    /// before this leg runs, so the address being released appears
    /// nowhere the CLI can look. Without it the CLI could not tell the
    /// relay to drop the address and used to release anyway: the old
    /// address stayed configured on eth0 with a persistence record
    /// re-asserted at every reboot, while the provider was free to
    /// issue it to another customer. It now REFUSES instead, so this
    /// field is mandatory for the rotation shape.
    pub fip_address: &'a str,
}

/// What `floating-ip release` did, in operator-facing terms.
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
pub struct ReleaseFipOutcome {
    /// The record as it stands after the release.
    pub record_json: String,
    /// Non-fatal notes: an address that was detached but left reserved
    /// (daal-deploy did not create it), or one that could not be
    /// released at all. Both mean "still on your bill", which is the
    /// opposite of what the rotation's success copy used to claim.
    pub warnings: Vec<String>,
}

/// Static shape passed to `run_decommission`. Field names
/// correspond to the `daal-deploy decommission` flags 1:1.
pub struct DecommissionArgs<'a> {
    pub record_path: &'a Path,
    pub token: &'a str,
    /// `--release-addresses`: also give back every address Daal
    /// reserved for this relay once the server is gone.
    pub release_addresses: bool,
}

/// JSON returned by `daal-deploy decommission --json`, one flag per
/// cloud resource the provisioner creates.
///
/// The flags are "is it gone now", not "did this run delete it":
/// a resource that was already absent reports `true`, because the
/// user's question is whether anything is still billing, not which
/// invocation removed it. `warnings` carries the provider's own
/// error text for any leg that could not be confirmed gone.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct DecommissionResult {
    pub server_deleted: bool,
    /// With `server_deleted`: the server was not on the account when the
    /// helper looked, so nothing was deleted now (phone walk 2026-12-14:
    /// "Server deleted" for a server removed in the console). False from
    /// an older helper, which cannot tell.
    #[serde(default)]
    pub server_already_gone: bool,
    pub ssh_key_deleted: bool,
    pub firewall_deleted: bool,
    #[serde(default, deserialize_with = "null_default")]
    pub warnings: Vec<String>,
    /// One entry per address `--release-addresses` looked at.
    #[serde(default, deserialize_with = "null_default")]
    pub addresses: Vec<AddressOutcome>,
    /// The server is gone but at least one Daal address is still
    /// reserved (exit 6, or any `release_failed`). Set by the bridge.
    #[serde(default)]
    pub retry_needed: bool,
    /// Raw notes from the bridge itself (e.g. "this helper is too old
    /// for --release-addresses"). Details only.
    #[serde(default, deserialize_with = "null_default")]
    pub bridge_notes: Vec<String>,
    /// What the helper deliberately left in place, as `kind:id`
    /// (`floating-ip:42`, `reserved-ip:abc`, `firewall:…`). Read by the
    /// bridge when an old helper could not be asked to release
    /// addresses; raw otherwise.
    #[serde(default, deserialize_with = "null_default")]
    pub preserved: Vec<String>,
    /// PA-3: the given server id was gone, but the account still has a
    /// Daal-labelled server with this relay's derived name and another
    /// id. Nothing was deleted (exit 7).
    #[serde(default)]
    pub named_server: Option<NamedServer>,
    /// Exit 8 (set by the app, never by the helper's JSON): the record's
    /// server runs ANOTHER relay now (`daal-uses`); nothing was deleted.
    /// The id, as the helper names it.
    #[serde(skip)]
    pub server_reused: Option<String>,
    /// With `server_reused`: the helper looked at the relay's addresses
    /// (`addresses` is what it did). False for an older helper.
    #[serde(skip)]
    pub reused_addresses_known: bool,
}

/// A server found by the relay's derived name (PA-3).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct NamedServer {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    pub name: String,
}

/// `daal-deploy release-address` (PA-1): give back ONE address Daal
/// reserved for a relay that is still running.
#[derive(Debug, Clone)]
pub struct ReleaseAddressArgs<'a> {
    pub record_path: &'a Path,
    pub token: &'a str,
    /// The provider id or the IP.
    pub address: &'a str,
}

/// An old helper that could not be sent `--release-addresses` left every
/// address it reports as preserved still reserved — and billing. Say so
/// in the closed-set shape the screens already read, so the relay (and
/// the only token that can give the address back) is kept and the card
/// names it, instead of a Details-only note.
fn addresses_an_old_helper_kept(res: &mut DecommissionResult) {
    for p in &res.preserved {
        let Some(id) = p
            .strip_prefix("floating-ip:")
            .or_else(|| p.strip_prefix("reserved-ip:"))
        else {
            continue;
        };
        if id.is_empty() || res.addresses.iter().any(|a| a.id == id) {
            continue;
        }
        res.addresses.push(AddressOutcome {
            id: id.to_string(),
            ip: String::new(),
            released: false,
            code: "release_failed".into(),
            error: "the setup helper bundled with this app is too old to release reserved \
                    addresses; update the app, then try again"
                .into(),
        });
    }
}

/// Static shape passed to `run_bind_and_sign`. Field names follow
/// the `daal-deploy bind-and-sign` flags 1:1.
pub struct BindAndSignArgs<'a> {
    pub operator_record_path: &'a Path,
    pub output_path: &'a Path,
    pub phase: &'a str,
    pub now_unix: i64,
    pub expiry_days: u32,
    pub publisher_name: &'a str,
    pub subkey_cert_path: Option<&'a Path>,
    /// Wave 3 Step 8: the freshness mirror set to bake into the pack,
    /// as `provider=https://url` entries.
    ///
    /// Empty means "sign a pack with no freshness path", which is a
    /// legal shape and is what happens for a publisher who has not
    /// configured mirrors. What is NOT legal is one ordinary entry: the
    /// CLI rejects a single-mirror set, and `freshness::mirror_args`
    /// returns empty rather than one, because a lone freshness URL is a
    /// recovery mechanism a censor disables with one DNS entry while
    /// the publisher believes they are covered. The one exception is the
    /// Google channel alone (§6.7), which the floor admits.
    pub freshness_mirrors: &'a [String],
    /// The relay's identity document (`--relay-identity`), staged in a
    /// file. `None` only for a relay that cannot state one and has
    /// never answered a recipient request; the signer then has the
    /// record alone, which on some providers is not enough to sign.
    pub relay_identity_path: Option<&'a Path>,
    /// Network test: the publisher's report address (`daal1…`) when this
    /// relay is the Test relay (`--report-to`). Every route of the pack
    /// then carries it as `_report_to`. `None` = an ordinary pack.
    pub report_to: Option<&'a str>,
    /// `--hello-name`: the relay's site name when its hello switch is on
    /// (`hello_name::hello_name_for`); `None` signs the address, which
    /// every relay without a site name uses. Only the signature takes
    /// it: every file is then made from the signed pack, and the helper
    /// copies the name from there.
    pub hello_name: Option<&'a str>,
    /// Field test (specs/field-test-v1.md §1.3, §7.7): a 0600 JSON file
    /// with the gate of this relay's active testers
    /// (`--field-test-gate-file`), made by
    /// `fieldtest_testers::gate_for_signing` and removed after the call.
    /// `None` signs without a gate (a relay with no active tester).
    pub field_test_gate_path: Option<&'a Path>,
}

/// Extension trait so `.apply_env()` can be chained on `Command`.
///
/// On desktop: `env_clear()`, then only the variables of
/// [`child_env_names`] (minimal attack surface: no proxy variable ever
/// reaches the helper's cloud calls).
/// On Android: inherit the parent env (the CGO-built Go binary needs
/// `LD_LIBRARY_PATH`, system DNS via Bionic's `getaddrinfo()`, etc.).
trait CommandEnvExt {
    fn apply_env(&mut self) -> &mut Self;
}

/// The variables a desktop helper keeps after `env_clear()`.
///
/// Linux: `PATH` only. Windows also needs `SystemRoot` and `WINDIR`:
/// Winsock does not start without them (WSAStartup fails with 10106,
/// WSAEPROVIDERFAILEDINIT), so every networked verb (rent, audit,
/// delete, health) would fail at its first socket. Go's own `os/exec`
/// adds `SYSTEMROOT` for this reason; Rust's `Command` does not.
/// `TEMP`, `TMP`, `USERPROFILE` and `LOCALAPPDATA` are kept for Go's
/// `os.TempDir`, `UserHomeDir` and `UserCacheDir` (M6 fix, review of
/// the daal-deploy ship).
fn child_env_names(windows: bool) -> &'static [&'static str] {
    if windows {
        &["PATH", "SystemRoot", "WINDIR", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA"]
    } else {
        &["PATH"]
    }
}

/// The helper's environment: each of [`child_env_names`] that `get`
/// has. `PATH` is always set (empty when the parent has none).
fn child_env(
    windows: bool,
    get: impl Fn(&str) -> Option<std::ffi::OsString>,
) -> Vec<(&'static str, std::ffi::OsString)> {
    child_env_names(windows)
        .iter()
        .filter_map(|&n| match get(n) {
            Some(v) => Some((n, v)),
            None if n == "PATH" => Some((n, std::ffi::OsString::new())),
            None => None,
        })
        .collect()
}

impl CommandEnvExt for Command {
    fn apply_env(&mut self) -> &mut Self {
        #[cfg(not(target_os = "android"))]
        {
            self.env_clear();
            for (k, v) in child_env(cfg!(windows), |n| std::env::var_os(n)) {
                self.env(k, v);
            }
        }
        self
    }
}

/// The argv of `account-delete-server` (after the binary). The token is
/// only ever a file path here.
pub(crate) fn account_delete_server_argv(
    args: &AccountDeleteServerArgs<'_>,
    token_path: &Path,
) -> Vec<std::ffi::OsString> {
    let mut v: Vec<std::ffi::OsString> = Vec::new();
    let mut push = |a: &str, b: &std::ffi::OsStr| {
        v.push(a.into());
        v.push(b.to_os_string());
    };
    push("--provider", args.provider.as_ref());
    push("--token-file", token_path.as_os_str());
    for r in args.record_files {
        push("--record-file", r.as_os_str());
    }
    push("--server-id", args.server_id.as_ref());
    push("--expect-name", args.expect_name.as_ref());
    push("--expect-created", args.expect_created_rfc3339.as_ref());
    if let Some(ip) = args.expect_ipv4.map(str::trim).filter(|ip| !ip.is_empty()) {
        push("--expect-ipv4", ip.as_ref());
    }
    for id in args.claim_server_ids {
        push("--claim-server-id", id.as_ref());
    }
    for ip in args.claim_ips {
        push("--claim-ip", ip.as_ref());
    }
    v.insert(0, "account-delete-server".into());
    v.push("--yes".into());
    v.push("--json".into());
    v
}

/// Production runner: spawns `daal-deploy`.
pub struct SubprocessRunner {
    /// `None`: no helper to run; every verb answers
    /// [`BridgeError::BinaryMissing`] without spawning anything.
    binary: Option<PathBuf>,
}

impl SubprocessRunner {
    /// The runner for the helper at `bin` (the one bundled beside the
    /// app, found by the caller).
    ///
    /// `None` (the bundled file is missing): a release build runs
    /// nothing and every verb answers `BinaryMissing`. It never falls
    /// back to a `daal-deploy` found on PATH: that file would be handed
    /// the cloud token, the operator's and recipients' private keys and
    /// the records, and on Windows PATH usually holds folders any
    /// program of the user can write to; a publisher's own `go install`
    /// copy would also run with stale pins. A debug build keeps the PATH
    /// lookup for development.
    pub fn new(bin: Option<PathBuf>) -> Self {
        Self::with_path_lookup(bin, cfg!(debug_assertions))
    }

    /// [`SubprocessRunner::new`] with the PATH lookup chosen by the
    /// caller (tests use it to check a release build's behaviour).
    pub(crate) fn with_path_lookup(bin: Option<PathBuf>, path_lookup: bool) -> Self {
        let binary = bin.or_else(|| path_lookup.then(|| PathBuf::from("daal-deploy")));
        Self { binary }
    }

    /// The helper to spawn, or `BinaryMissing`.
    fn bin(&self) -> Result<&Path> {
        self.binary.as_deref().ok_or(BridgeError::BinaryMissing)
    }

    /// One `account-audit --json` invocation, with or without
    /// `--with-servers` (see [`CliRunner::run_account_audit`]).
    fn account_audit_once(
        &self,
        provider: &str,
        token: &str,
        record_files: &[PathBuf],
        with_servers: bool,
    ) -> Result<AccountAuditReport> {
        let tmp = tempfile_with_secret(token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("account-audit")
            .arg("--provider")
            .arg(provider)
            .arg("--token-file")
            .arg(&token_path)
            .arg("--json");
        if with_servers {
            cmd.arg("--with-servers");
        }
        for r in record_files {
            cmd.arg("--record-file").arg(r);
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            let rc = out.status.code().unwrap_or(-1);
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        let report: AccountAuditReport = serde_json::from_slice(&out.stdout)?;
        Ok(report)
    }

    /// One `decommission` invocation. Split out of the trait method
    /// so the `--json` capability probe can run the same command
    /// twice without duplicating the token-tempfile dance; the token
    /// file is re-minted per attempt and dropped the instant the
    /// child exits.
    fn decommission_once(
        &self,
        args: &DecommissionArgs<'_>,
        want_json: bool,
        release_addresses: bool,
    ) -> Result<std::process::Output> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("decommission")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--token-file")
            .arg(&token_path);
        if want_json {
            cmd.arg("--json");
        }
        if release_addresses {
            cmd.arg("--release-addresses");
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);

        match out {
            Ok(o) => Ok(o),
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => Err(BridgeError::BinaryMissing),
            Err(e) => Err(BridgeError::Io(e)),
        }
    }

    fn provision_once(
        &self,
        args: &ProvisionArgs<'_>,
        journal: Option<&Path>,
        cancel_file: Option<&Path>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<String> {
        // Token tempfile (mode 0o600); zeroized on drop.
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("provision")
            .arg("--provider")
            .arg(args.provider)
            .arg("--region")
            .arg(args.region)
            .arg("--server-type")
            .arg(args.server_type)
            .arg("--toolbox-profile")
            .arg(args.toolbox_profile)
            .arg("--helper-ip")
            .arg(args.helper_ip)
            .arg("--pubkey-file")
            .arg(args.pubkey_file)
            .arg("--token-file")
            .arg(&token_path)
            .arg("--progress-json");
        if !args.families.is_empty() {
            cmd.arg("--families").arg(args.families.join(","));
        }
        if !args.existing_server_id.is_empty() {
            cmd.arg("--existing-server-id").arg(args.existing_server_id);
        }
        if !args.cover_sni.is_empty() {
            cmd.arg("--cover-sni").arg(args.cover_sni);
        }
        if args.rollback_on_failure {
            cmd.arg("--rollback-on-failure");
        }
        if args.dry_run {
            cmd.arg("--dry-run");
        }
        // No `--cdn-edge-ranges`: building a relay contacts the hosting
        // company and nobody else. The way in through Cloudflare opens
        // its own box-firewall rule when it is turned on (`cdn-door`
        // sends Cloudflare's ranges to daal-relay-mgmt /cdn), so a relay
        // needs no Cloudflare list at first boot and no rebuild later.
        if let Some(j) = journal {
            cmd.arg("--journal").arg(j);
        }
        if let Some(c) = cancel_file {
            cmd.arg("--cancel-file").arg(c);
        }
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;

        let stderr = child.stderr.take().expect("piped");
        let stdout_handle = child.stdout.take().expect("piped");
        // Reader thread for stdout (final OperatorRecord JSON).
        let stdout_join = std::thread::spawn(move || {
            let mut buf = String::new();
            let mut r = BufReader::new(stdout_handle);
            let _ = r.read_to_string(&mut buf);
            buf
        });

        // Stream progress lines off stderr in this thread (callback runs here).
        let mut stderr_tail = String::new();
        let r = BufReader::new(stderr);
        for line in r.lines().map_while(std::result::Result::ok) {
            // Try to parse as ProgressEvent. If parse fails the line is
            // human prose (Go's `fmt.Fprintln` calls in the CLI); we
            // append to stderr_tail for the SubprocessFailed message.
            match serde_json::from_str::<ProgressEvent>(&line) {
                Ok(ev) => on_progress(ev),
                Err(_) => {
                    stderr_tail.push_str(&line);
                    stderr_tail.push('\n');
                }
            }
        }

        let status = child.wait().map_err(BridgeError::Io)?;
        let stdout_text = stdout_join.join().unwrap_or_default();
        drop(tmp);
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_tail,
            });
        }
        Ok(stdout_text)
    }
}

/// What `daal-deploy pack-look` found at a download address (decision
/// D-P1). Never an error: every failure is a word.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PackLook {
    /// A body the phone's own reader takes, with its SHA-256 (lower hex)
    /// and size.
    Found { sha256: String, size: u64 },
    /// No file a phone takes. The helper's words: `bad_address`,
    /// `not_found`, `redirect`, `wrong_answer`, `too_big`, `network`. The
    /// wizard's own: `helper_too_old` (the helper has no `pack-look`),
    /// `helper` (any other failure, or an answer that does not read).
    No(String),
}

#[derive(Deserialize)]
struct PackLookAnswer {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    sha256: String,
    #[serde(default)]
    size: u64,
    #[serde(default)]
    reason: String,
}

/// The words `pack-look` may answer with. Anything else reads as
/// `helper`: a word the wizard does not know must not erase a fact.
const PACK_LOOK_WORDS: [&str; 6] = ["bad_address", "not_found", "redirect", "wrong_answer", "too_big", "network"];

/// Run `pack-look` through the generic add-on runner. Like every network
/// step of the wizard it goes through the helper; the wizard has no HTTP
/// client of its own. The verb bounds its own time (10 s).
pub fn run_pack_look(cli: &dyn CliRunner, url: &str) -> PackLook {
    let req = AddonCliRequest {
        args: vec!["pack-look".to_string(), "--url".to_string(), url.to_string()],
        secret_files: Vec::new(),
        stdin: &[],
        progress: false,
    };
    match cli.run_addon(req, &mut |_| {}) {
        Ok(out) => match serde_json::from_slice::<PackLookAnswer>(&out) {
            Ok(a) if a.ok => {
                let sha = a.sha256.to_ascii_lowercase();
                if sha.len() == 64 && sha.bytes().all(|b| b.is_ascii_hexdigit()) {
                    PackLook::Found { sha256: sha, size: a.size }
                } else {
                    PackLook::No("helper".into())
                }
            }
            Ok(a) if PACK_LOOK_WORDS.contains(&a.reason.as_str()) => PackLook::No(a.reason),
            _ => PackLook::No("helper".into()),
        },
        Err(e) if verb_unknown(&e) => PackLook::No("helper_too_old".into()),
        Err(_) => PackLook::No("helper".into()),
    }
}

impl CliRunner for SubprocessRunner {
    /// The binary's size and modification time: an app update replaces
    /// the file. '' when it cannot be read (a bare name found on PATH).
    fn helper_identity(&self) -> String {
        let Ok(m) = self.bin().and_then(|b| Ok(std::fs::metadata(b)?)) else {
            return String::new();
        };
        let at = m
            .modified()
            .ok()
            .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
            .map_or(0, |d| d.as_secs());
        format!("{}:{at}", m.len())
    }

    fn run_addon(
        &self,
        req: AddonCliRequest<'_>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<Zeroizing<Vec<u8>>> {
        // Token files live until the child has exited (dropped below).
        let mut secret_tmps = Vec::with_capacity(req.secret_files.len());
        let mut cmd = Command::new(self.bin()?);
        cmd.args(&req.args);
        for (flag, value) in &req.secret_files {
            let tmp = tempfile_with_secret(value)?;
            cmd.arg(flag).arg(tmp.path());
            secret_tmps.push(tmp);
        }
        if req.progress {
            cmd.arg("--progress-json");
        }
        let mut child = cmd
            .apply_env()
            .stdin(if req.stdin.is_empty() { Stdio::null() } else { Stdio::piped() })
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        if !req.stdin.is_empty() {
            let mut stdin = child.stdin.take().expect("piped");
            stdin.write_all(req.stdin)?;
            // dropping stdin closes the pipe.
        }
        // stdout on its own thread: a child blocked writing one pipe
        // while the parent reads the other deadlocks.
        let stdout_handle = child.stdout.take().expect("piped");
        let stdout_join = std::thread::spawn(move || {
            let mut buf = Zeroizing::new(Vec::new());
            let mut r = BufReader::new(stdout_handle);
            let _ = r.read_to_end(&mut buf);
            buf
        });
        let mut stderr_tail = String::new();
        let r = BufReader::new(child.stderr.take().expect("piped"));
        for line in r.lines().map_while(std::result::Result::ok) {
            match serde_json::from_str::<ProgressEvent>(&line) {
                Ok(ev) if req.progress => on_progress(ev),
                _ => {
                    stderr_tail.push_str(&line);
                    stderr_tail.push('\n');
                }
            }
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        let stdout = stdout_join.join().unwrap_or_default();
        drop(secret_tmps);
        if !status.success() {
            let rc = status.code().unwrap_or(-1);
            // Exit 4 is an add-on refusal or a failed check, and its
            // reason is the JSON on stdout (the add-on verbs never print
            // a secret there). It goes first, so the caller's
            // `addon_cdn::json_in` reads the answer before any prose.
            // The note verbs (`note-gittag`, `note-dns`) answer every
            // failure with that JSON (a code, the highest tag sequence,
            // how long to wait), whatever the exit status, and never a
            // secret, name or address: theirs is kept on every exit.
            // `sign-freshness` answers every failure the same way
            // (§6.6), with no key, content or path but its own output.
            // So do the reports inbox's `reports-pull` and
            // `report-drop-slot` (specs/field-test-v1.md §7.5: exit 1
            // `{"error": word}`, the inbox's refusal word and nothing
            // else), so the Publisher can say busy, quota, full….
            let note_verb = req.args.first().is_some_and(|a| {
                a.starts_with("note-") || a == "sign-freshness" || a == "reports-pull" || a == "report-drop-slot"
            });
            let stderr = if (rc == ADDON_REFUSED_RC || note_verb) && !stdout.is_empty() {
                format!("{}\n{stderr_tail}", String::from_utf8_lossy(&stdout).trim())
            } else {
                stderr_tail
            };
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        Ok(stdout)
    }

    fn run_list_servers(&self, provider: &str, token: &str) -> Result<Vec<ExistingServer>> {
        let tmp = tempfile_with_secret(token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("list-servers")
            .arg("--provider")
            .arg(provider)
            .arg("--token-file")
            .arg(&token_path);
        cmd.apply_env();
        let out = cmd
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            let rc = out.status.code().unwrap_or(-1);
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        // An empty account prints `null` from a helper built before the
        // listing returned an empty array: that is "no servers", not a
        // parse failure (which used to block the step for a new account).
        let servers: Option<Vec<ExistingServer>> = serde_json::from_slice(&out.stdout)?;
        Ok(servers.unwrap_or_default())
    }

    fn run_list_server_types(
        &self,
        provider: &str,
        region: &str,
        token: &str,
    ) -> Result<Vec<ServerTypeOption>> {
        let tmp = tempfile_with_secret(token)?;
        let token_path = tmp.path().to_path_buf();

        let out = Command::new(self.bin()?)
            .arg("list-server-types")
            .arg("--provider")
            .arg(provider)
            .arg("--region")
            .arg(region)
            .arg("--token-file")
            .arg(&token_path)
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            let rc = out.status.code().unwrap_or(-1);
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        // `null` = nothing sold here (older helpers print it for an
        // empty list): an empty choice, not a parse error.
        let types: Option<Vec<ServerTypeOption>> = serde_json::from_slice(&out.stdout)?;
        Ok(types.unwrap_or_default())
    }

    fn run_account_audit(
        &self,
        provider: &str,
        token: &str,
        record_files: &[PathBuf],
        with_servers: bool,
    ) -> Result<AccountAuditReport> {
        if with_servers {
            match self.account_audit_once(provider, token, record_files, true) {
                // An older helper: the plain audit, servers_listed=false.
                Err(e) if flag_not_defined(&e, "with-servers") => {}
                other => return other,
            }
        }
        self.account_audit_once(provider, token, record_files, false)
    }

    fn run_account_delete_server(
        &self,
        args: AccountDeleteServerArgs<'_>,
    ) -> Result<AccountReclaimReport> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.args(account_delete_server_argv(&args, &token_path));
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing)
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_account_reclaim(&self, args: AccountReclaimArgs<'_>) -> Result<AccountReclaimReport> {
        if args.only.is_empty() {
            // The CLI reads an empty --only list as "every proven
            // orphan". The app never asks for that.
            return Ok(AccountReclaimReport {
                provider: args.provider.to_string(),
                ..Default::default()
            });
        }
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("account-reclaim")
            .arg("--provider")
            .arg(args.provider)
            .arg("--token-file")
            .arg(&token_path)
            .arg("--yes")
            .arg("--json");
        for r in args.record_files {
            cmd.arg("--record-file").arg(r);
        }
        for r in args.only {
            cmd.arg("--only").arg(format!("{}:{}", r.kind, r.id));
        }
        if args.include_unclaimed_servers {
            cmd.arg("--include-unclaimed-servers");
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing)
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_users_renew(
        &self,
        args: UsersRenewArgs<'_>,
        priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<UsersRenewResult> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("users-renew")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--helper-ip")
            .arg(args.helper_ip)
            .arg("--token-file")
            .arg(&token_path)
            .arg("--priv-key")
            .arg("-")
            .arg("--progress-json");
        for n in args.ensure {
            cmd.arg("--ensure").arg(n);
        }
        for n in args.replace {
            cmd.arg("--replace").arg(n);
        }
        for n in args.revoke {
            cmd.arg("--revoke").arg(n);
        }
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        {
            let mut stdin = child.stdin.take().expect("piped");
            let buf = Zeroizing::new(priv_key.to_vec());
            stdin.write_all(buf.as_slice())?;
        }
        let stdout_handle = child.stdout.take().expect("piped");
        let stderr_handle = child.stderr.take().expect("piped");
        // stdout carries credentials: held in a Zeroizing buffer and
        // never echoed anywhere.
        let stdout_join = std::thread::spawn(move || {
            let mut buf = Zeroizing::new(String::new());
            let _ = BufReader::new(stdout_handle).read_to_string(&mut buf);
            buf
        });
        let mut stderr_tail = String::new();
        for line in BufReader::new(stderr_handle).lines().map_while(std::result::Result::ok) {
            match serde_json::from_str::<ProgressEvent>(&line) {
                Ok(ev) => on_progress(ev),
                Err(_) => {
                    stderr_tail.push_str(&line);
                    stderr_tail.push('\n');
                }
            }
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        drop(tmp);
        let stdout_text = stdout_join.join().unwrap_or_default();
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_tail,
            });
        }
        Ok(serde_json::from_str(stdout_text.as_str())?)
    }

    fn run_relay_health(
        &self,
        args: RelayHealthArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RelayHealthReport> {
        let tmp = match args.token {
            Some(t) => Some(tempfile_with_secret(t)?),
            None => None,
        };
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("relay-health")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--helper-ip")
            .arg(args.helper_ip)
            .arg("--priv-key")
            .arg("-")
            .arg("--timeout")
            .arg(format!("{}s", args.timeout_secs.max(1)));
        if let Some(t) = tmp.as_ref() {
            cmd.arg("--token-file").arg(t.path());
        }
        if args.probe_standby {
            cmd.arg("--probe-standby");
        }
        let out = run_with_piped_priv_key(cmd, priv_key);
        drop(tmp);
        let out = out?;
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: out.stderr,
            });
        }
        Ok(serde_json::from_str(out.stdout.trim())?)
    }

    fn run_pricing(
        &self,
        provider: &str,
        region: &str,
        server_type: &str,
        token: &str,
    ) -> Result<Pricing> {
        // Write token to a tempfile, mode 0600 on unix.
        let tmp = tempfile_with_secret(token)?;
        let token_path = tmp.path().to_path_buf();

        let out = Command::new(self.bin()?)
            .arg("pricing")
            .arg("--provider")
            .arg(provider)
            .arg("--region")
            .arg(region)
            .arg("--server-type")
            .arg(server_type)
            .arg("--token-file")
            .arg(&token_path)
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();

        // Explicitly drop the tempfile after the subprocess exits.
        drop(tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };

        if !out.status.success() {
            let rc = out.status.code().unwrap_or(-1);
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        // daal-deploy emits one JSON object per line (or block);
        // we parse the whole stdout.
        let pricing: Pricing = serde_json::from_slice(&out.stdout)?;
        Ok(pricing)
    }

    fn run_provision(
        &self,
        args: ProvisionArgs<'_>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<String> {
        // `--journal` is new. A bundled helper that predates it refuses
        // the flag at parse time, before any cloud call, so one retry
        // without it is safe — the run is then simply not journalled
        // (the account check still finds what it creates by its labels).
        //
        // `--cancel-file` is newer still: a helper that refuses it is
        // run once more without it (the build then cannot be cancelled,
        // which is what such a helper always did).
        let first = self.provision_once(&args, args.journal_path, args.cancel_file, on_progress);
        let first = match first {
            Err(e) if args.cancel_file.is_some() && flag_not_defined(&e, "cancel-file") => {
                self.provision_once(&args, args.journal_path, None, on_progress)
            }
            other => other,
        };
        match first {
            Err(e) if args.journal_path.is_some() && flag_not_defined(&e, "journal") => {
                on_progress(ProgressEvent {
                    step: "journal_unsupported".into(),
                    message: "the bundled setup helper cannot keep a setup journal; continuing \
                              without one"
                        .into(),
                    ts: String::new(),
                    extra: Default::default(),
                });
                self.provision_once(&args, None, None, on_progress)
            }
            other => other,
        }
    }

    fn run_cdn_provision(&self, args: CdnProvisionArgs<'_>) -> Result<CdnFrontResult> {
        let cf_tmp = tempfile_with_secret(args.cf_token)?;
        let cf_token_path = cf_tmp.path().to_path_buf();
        let cloud_tmp = tempfile_with_secret(args.cloud_token)?;
        let cloud_token_path = cloud_tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("cdn-provision")
            .arg("--origin-ip")
            .arg(args.origin_ip)
            .arg("--origin-path")
            .arg(args.origin_path)
            .arg("--out-dir")
            .arg(args.out_dir)
            .arg("--cf-token-file")
            .arg(&cf_token_path)
            .arg("--token-file")
            .arg(&cloud_token_path);
        if !args.origin_ipv6.is_empty() {
            cmd.arg("--origin-ipv6").arg(args.origin_ipv6);
        }
        // Passed even when empty: the helper then refuses by name
        // ("missing required flags: --firewall-id"), which is the
        // message the publisher should see.
        cmd.arg("--firewall-id").arg(args.firewall_id);
        if !args.hostname.is_empty() {
            cmd.arg("--hostname").arg(args.hostname);
        }
        if !args.zone.is_empty() {
            cmd.arg("--zone").arg(args.zone);
        }
        if !args.public_path.is_empty() {
            cmd.arg("--public-path").arg(args.public_path);
        }
        if args.origin_port != 0 {
            cmd.arg("--origin-port").arg(args.origin_port.to_string());
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(cf_tmp);
        drop(cloud_tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_cdn_rotate_path(&self, args: CdnRotatePathArgs<'_>) -> Result<CdnRotateResult> {
        let cf_tmp = tempfile_with_secret(args.cf_token)?;
        let cf_token_path = cf_tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("cdn-rotate-path")
            .arg("--hostname")
            .arg(args.hostname)
            .arg("--zone-id")
            .arg(args.zone_id)
            .arg("--account-id")
            .arg(args.account_id)
            .arg("--old-route-id")
            .arg(args.old_route_id)
            .arg("--origin-path")
            .arg(args.origin_path)
            .arg("--new-public-path")
            .arg(args.new_public_path)
            .arg("--cf-token-file")
            .arg(&cf_token_path);
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(cf_tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_cdn_rotate_hostname(&self, args: CdnRotateHostnameArgs<'_>) -> Result<CdnRotateResult> {
        let cf_tmp = tempfile_with_secret(args.cf_token)?;
        let cf_token_path = cf_tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("cdn-rotate-hostname")
            .arg("--old-hostname")
            .arg(args.old_hostname)
            .arg("--old-zone-id")
            .arg(args.old_zone_id)
            .arg("--public-path")
            .arg(args.public_path)
            .arg("--origin-path")
            .arg(args.origin_path)
            .arg("--new-hostname")
            .arg(args.new_hostname)
            .arg("--origin-ipv4")
            .arg(args.origin_ipv4)
            .arg("--cf-token-file")
            .arg(&cf_token_path);
        if !args.origin_ipv6.is_empty() {
            cmd.arg("--origin-ipv6").arg(args.origin_ipv6);
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(cf_tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_cdn_rotate_origin(&self, args: CdnRotateOriginArgs<'_>) -> Result<CdnRotateResult> {
        let cf_tmp = tempfile_with_secret(args.cf_token)?;
        let cf_token_path = cf_tmp.path().to_path_buf();
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("cdn-rotate-origin")
            .arg("--hostname")
            .arg(args.hostname)
            .arg("--zone-id")
            .arg(args.zone_id)
            .arg("--new-origin-ipv4")
            .arg(args.new_origin_ipv4)
            .arg("--cf-token-file")
            .arg(&cf_token_path);
        if !args.new_origin_ipv6.is_empty() {
            cmd.arg("--new-origin-ipv6").arg(args.new_origin_ipv6);
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(cf_tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_publish_freshness(
        &self,
        args: PublishFreshnessArgs<'_>,
    ) -> Result<PublishFreshnessResult> {
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("publish-freshness")
            .arg("--relay-pack-id")
            .arg(args.relay_pack_id)
            .arg("--current-bundle-sha256")
            .arg(args.current_bundle_sha256)
            .arg("--publisher-pub-hex")
            .arg(args.publisher_pub_hex);
        // Left out only for a Google-only relay with no pack address
        // (§6.6): the channel's container then carries the pack.
        if !args.current_signed_url.is_empty() {
            cmd.arg("--current-signed-url").arg(args.current_signed_url);
        }
        if let Some(p) = args.subkey_priv_path {
            cmd.arg("--subkey-priv-file").arg(p);
            if let Some(c) = args.subkey_cert_path {
                cmd.arg("--subkey-cert-file").arg(c);
            }
        } else if let Some(p) = args.root_priv_path {
            cmd.arg("--root-priv-file").arg(p);
        }
        if let Some(out) = args.out_file {
            cmd.arg("--out-file").arg(out);
        }
        if args.now_unix != 0 {
            cmd.arg("--now-unix").arg(args.now_unix.to_string());
        }
        if args.sequence != 0 {
            cmd.arg("--sequence").arg(args.sequence.to_string());
        }
        if args.min_sequence != 0 {
            cmd.arg("--min-sequence").arg(args.min_sequence.to_string());
        }
        for id in args.supersedes {
            cmd.arg("--supersedes").arg(id);
        }
        // Wave 3 Step 8: the endpoint set advertised INSIDE the
        // document, and the credentials to upload it with.
        for m in args.mirrors {
            cmd.arg("--mirror").arg(m);
        }
        let up = args.upload;
        if let Some(secret) = up.r2_secret_file.as_ref() {
            cmd.arg("--r2-account")
                .arg(&up.r2_account)
                .arg("--r2-bucket")
                .arg(&up.r2_bucket)
                .arg("--r2-object-key")
                .arg(&up.r2_object_key)
                .arg("--r2-public-url")
                .arg(&up.r2_public_url)
                .arg("--r2-access-key-id")
                .arg(&up.r2_access_key_id)
                // The secret itself is NEVER an argument — argv is
                // readable by any process on the box.
                .arg("--r2-secret-file")
                .arg(secret);
        }
        if let Some(pat) = up.gh_pat_file.as_ref() {
            cmd.arg("--gh-owner")
                .arg(&up.gh_owner)
                .arg("--gh-repo")
                .arg(&up.gh_repo)
                .arg("--gh-path")
                .arg(&up.gh_path)
                .arg("--gh-public-url")
                .arg(&up.gh_public_url)
                .arg("--gh-pat-file")
                .arg(pat);
            if !up.gh_branch.is_empty() {
                cmd.arg("--gh-branch").arg(&up.gh_branch);
            }
        }
        if let Some(key) = up.appsscript_write_key_file.as_ref() {
            cmd.arg("--appsscript-url")
                .arg(&up.appsscript_url)
                // The write key is a file, never an argument.
                .arg("--appsscript-write-key-file")
                .arg(key);
            if let Some(p) = up.appsscript_pack_file.as_ref() {
                cmd.arg("--appsscript-pack-file").arg(p);
            }
            if let Some(p) = up.appsscript_standby_key_file.as_ref() {
                cmd.arg("--appsscript-standby-key-file").arg(p);
            }
        }
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            // Fewer mirrors than the floor took the upload: the helper
            // prints its per-mirror result on stdout and exits 1. That
            // result is the truth about which mirror holds the document,
            // and a mirror that took it may already be serving it, so
            // it is kept. Any other failure prints no such result.
            if let Ok(r) = serde_json::from_slice::<PublishFreshnessResult>(&out.stdout) {
                if !r.published.is_empty() {
                    return Ok(r);
                }
            }
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        Ok(serde_json::from_slice(&out.stdout)?)
    }

    fn run_reprovision(&self, args: ReprovisionArgs<'_>) -> Result<String> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("reprovision")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--token-file")
            .arg(&token_path);
        if args.regen_credentials {
            cmd.arg("--regen-credentials");
        }
        if let Some(v) = args.new_sni {
            if !v.is_empty() {
                cmd.arg("--new-sni").arg(v);
            }
        }
        if let Some(v) = args.new_ws_path {
            if !v.is_empty() {
                cmd.arg("--new-ws-path").arg(v);
            }
        }
        if let Some(v) = args.new_toolbox_profile {
            if !v.is_empty() {
                cmd.arg("--new-toolbox-profile").arg(v);
            }
        }

        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);

        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                return Err(BridgeError::BinaryMissing);
            }
            Err(e) => return Err(BridgeError::Io(e)),
        };
        if !out.status.success() {
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            if out.status.code() == Some(EXIT_SERVER_REUSED) {
                // Nothing was deleted: the server runs another relay.
                return Err(BridgeError::ServerReused {
                    server_id: server_reused_id(&stderr),
                    addresses: None,
                });
            }
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr,
            });
        }
        std::fs::read_to_string(args.record_path).map_err(BridgeError::Io)
    }

    fn run_assign_fip(&self, args: AssignFipArgs<'_>, priv_key: &[u8]) -> Result<String> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("assign-fip")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--token-file")
            .arg(&token_path)
            // The guest-OS half of the swap. Without these two the CLI
            // exits 2 before it reserves anything — deliberately, since
            // an address attached to a box that was never told to
            // configure it is one nothing will ever answer on.
            .arg("--helper-ip")
            .arg(args.helper_ip)
            .arg("--priv-key")
            .arg("-")
            .arg("--fip-id")
            .arg(args.fip_id);
        let out = run_with_piped_priv_key(cmd, priv_key);
        drop(tmp);

        let out = out?;
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: out.stderr,
            });
        }
        std::fs::read_to_string(args.record_path).map_err(BridgeError::Io)
    }

    fn run_release_fip(
        &self,
        args: ReleaseFipArgs<'_>,
        priv_key: &[u8],
    ) -> Result<ReleaseFipOutcome> {
        let tmp = tempfile_with_secret(args.token)?;
        let token_path = tmp.path().to_path_buf();

        let mut cmd = Command::new(self.bin()?);
        cmd.arg("floating-ip")
            .arg("release")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--token-file")
            .arg(&token_path)
            // Signed since Wave 3c: the relay is told to drop the
            // address before it goes back to the provider pool. A
            // failure here STOPS the release (the CLI exits 1 and the
            // address stays reserved and billing) rather than handing
            // an address another customer may be issued to a box that
            // still claims it.
            .arg("--helper-ip")
            .arg(args.helper_ip)
            .arg("--priv-key")
            .arg("-");
        if !args.fip_id.is_empty() {
            cmd.arg("--fip-id").arg(args.fip_id);
        }
        if !args.fip_address.is_empty() {
            cmd.arg("--fip-address").arg(args.fip_address);
        }
        let out = run_with_piped_priv_key(cmd, priv_key);
        drop(tmp);

        let out = out?;
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: out.stderr,
            });
        }
        // The CLI reports "detached but still reserved" and "could not
        // release" on stderr with a zero exit, because neither is a
        // failure of the release — they are facts about the operator's
        // bill. Carry them up rather than dropping them: the rotation's
        // own copy says the old address no longer serves, and if it
        // still does the operator has to hear it here.
        let warnings: Vec<String> = out
            .stderr
            .lines()
            .map(|l| l.trim())
            .filter(|l| !l.is_empty() && (l.contains("still billing") || l.contains("still reserved")))
            .map(|l| l.to_string())
            .collect();
        Ok(ReleaseFipOutcome {
            record_json: std::fs::read_to_string(args.record_path).map_err(BridgeError::Io)?,
            warnings,
        })
    }

    fn run_decommission(&self, args: DecommissionArgs<'_>) -> Result<DecommissionResult> {
        // `--json` is an additive flag on a verb that shipped emitting
        // the bare line `decommissioned`. The app and the CLI are not
        // guaranteed to be the same vintage — on Android the deploy
        // engine is a pinned `libdaal_deploy.so` that lags the shell —
        // so an old binary rejecting the flag (flag-parse failures exit
        // 2) must degrade instead of turning a routine teardown into a
        // dead end. Retry once without it and read the legacy output.
        //
        // `--release-addresses` is newer still and degrades first, on
        // its own: a helper that knows `--json` but not the release flag
        // still reports per resource, and the note says what it could
        // not do.
        let mut notes: Vec<String> = Vec::new();
        let mut release = args.release_addresses;
        let mut out = self.decommission_once(&args, true, release)?;
        if out.status.code() == Some(2) && release {
            let stderr = String::from_utf8_lossy(&out.stderr).to_string();
            if stderr.contains("flag provided but not defined") && stderr.contains("release-addresses")
            {
                notes.push(
                    "the setup helper bundled with this app cannot release reserved addresses \
                     (--release-addresses); retried without it"
                        .to_string(),
                );
                release = false;
                out = self.decommission_once(&args, true, false)?;
            }
        }
        let mut sent_json_flag = true;
        if out.status.code() == Some(2) {
            out = self.decommission_once(&args, false, false)?;
            sent_json_flag = false;
        }
        // Exit 6: the server is gone, a Daal address is still reserved.
        // That is a REPORT, not a failure: the JSON on stdout says which.
        let exit6 = release && out.status.code() == Some(6);
        // Exit 7 (PA-3): the given server was gone but another server
        // with this relay's name and Daal's labels is still there; the
        // helper deleted nothing else. Also a report.
        let exit7 = sent_json_flag && out.status.code() == Some(7);
        // Exit 8: the record's server is marked for ANOTHER relay
        // (daal-uses). Nothing was deleted; the caller forgets the relay
        // locally and leaves the server running.
        if out.status.code() == Some(EXIT_SERVER_REUSED) {
            return Err(BridgeError::ServerReused {
                server_id: server_reused_id(&String::from_utf8_lossy(&out.stderr)),
                addresses: if release { reused_addresses(&out.stdout) } else { None },
            });
        }
        if !out.status.success() && !exit6 && !exit7 {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        let release_dropped = args.release_addresses && !release;
        let finish = |mut res: DecommissionResult| -> DecommissionResult {
            if release_dropped && res.server_deleted {
                addresses_an_old_helper_kept(&mut res);
            }
            res.retry_needed = res.retry_needed
                || exit6
                || res.addresses.iter().any(|a| a.code == "release_failed");
            res.bridge_notes.extend(notes.iter().cloned());
            res
        };
        let stdout = String::from_utf8_lossy(&out.stdout);
        let body = stdout.trim();
        let parse_err = match serde_json::from_str::<DecommissionResult>(body) {
            Ok(res) => return Ok(finish(res)),
            Err(e) => e,
        };
        if exit7 {
            if let Some(res) = body
                .lines()
                .rev()
                .find_map(|l| serde_json::from_str::<DecommissionResult>(l.trim()).ok())
            {
                return Ok(finish(res));
            }
            return Err(BridgeError::SubprocessFailed {
                rc: 7,
                stderr: String::from_utf8_lossy(&out.stderr).to_string(),
            });
        }
        // The verb may narrate before it reports; take the last
        // non-empty line as the result document.
        if let Some(last) = body.lines().rev().find(|l| !l.trim().is_empty()) {
            if let Ok(res) = serde_json::from_str::<DecommissionResult>(last.trim()) {
                return Ok(finish(res));
            }
        }
        // Legacy binary: exit 0 means the server call returned, and
        // nothing else was ever attempted. Claiming the key and the
        // firewall are gone here would be a lie the user acts on, so
        // report them unconfirmed and say why.
        if !sent_json_flag || body.contains("decommissioned") {
            return Ok(finish(DecommissionResult {
                server_deleted: true,
                ssh_key_deleted: false,
                firewall_deleted: false,
                warnings: vec![
                    "this daal-deploy build removes only the server; the ephemeral SSH key and \
                     the cloud firewall may still exist in your provider account"
                        .to_string(),
                ],
                ..Default::default()
            }));
        }
        Err(BridgeError::Parse(parse_err))
    }

    fn run_release_address(&self, args: ReleaseAddressArgs<'_>) -> Result<AddressOutcome> {
        let tmp = tempfile_with_secret(args.token)?;
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("release-address")
            .arg("--record-file")
            .arg(args.record_path)
            .arg("--token-file")
            .arg(tmp.path())
            .arg("--address")
            .arg(args.address)
            .arg("--json");
        let out = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output();
        drop(tmp);
        let out = match out {
            Ok(o) => o,
            Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Err(BridgeError::BinaryMissing),
            Err(e) => return Err(BridgeError::Io(e)),
        };
        let code = out.status.code().unwrap_or(-1);
        if code == 0 || code == 6 {
            let stdout = String::from_utf8_lossy(&out.stdout);
            if let Some(o) = stdout
                .lines()
                .rev()
                .find_map(|l| serde_json::from_str::<AddressOutcome>(l.trim()).ok())
            {
                return Ok(o);
            }
        }
        Err(BridgeError::SubprocessFailed {
            rc: code,
            stderr: String::from_utf8_lossy(&out.stderr).to_string(),
        })
    }

    fn run_bind_and_sign(
        &self,
        args: BindAndSignArgs<'_>,
        priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<BindResult> {
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("bind-and-sign")
            .arg("--operator-record")
            .arg(args.operator_record_path)
            .arg("--priv-key")
            .arg("-")
            .arg("--output")
            .arg(args.output_path)
            .arg("--phase")
            .arg(args.phase)
            .arg("--now-unix")
            .arg(args.now_unix.to_string())
            .arg("--expiry-days")
            .arg(args.expiry_days.to_string())
            .arg("--progress-json");
        if !args.publisher_name.is_empty() {
            cmd.arg("--publisher-name").arg(args.publisher_name);
        }
        if let Some(path) = args.subkey_cert_path {
            cmd.arg("--subkey-cert").arg(path);
        }
        // Wave 3 Step 8. Repeated, not comma-joined: the flag is a
        // repeatable list on the Go side and a URL may legitimately
        // contain a comma, so joining would silently corrupt one.
        for m in args.freshness_mirrors {
            cmd.arg("--freshness-mirror").arg(m);
        }
        if let Some(path) = args.relay_identity_path {
            cmd.arg("--relay-identity").arg(path);
        }
        if let Some(addr) = args.report_to.map(str::trim).filter(|a| !a.is_empty()) {
            cmd.arg("--report-to").arg(addr);
        }
        push_hello_name(&mut cmd, args.hello_name);
        if let Some(path) = args.field_test_gate_path {
            cmd.arg("--field-test-gate-file").arg(path);
        }
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;

        // Pipe priv-key and close stdin immediately. Use a Zeroizing
        // copy so the buffer is wiped after write_all returns.
        {
            let mut stdin = child.stdin.take().expect("piped");
            let buf = Zeroizing::new(priv_key.to_vec());
            stdin.write_all(buf.as_slice())?;
            // dropping stdin closes the pipe.
        }

        let stderr = child.stderr.take().expect("piped");
        let stdout_handle = child.stdout.take().expect("piped");
        let stdout_join = std::thread::spawn(move || {
            let mut buf = String::new();
            let mut r = BufReader::new(stdout_handle);
            let _ = r.read_to_string(&mut buf);
            buf
        });

        let mut stderr_tail = String::new();
        let r = BufReader::new(stderr);
        for line in r.lines().flatten() {
            match serde_json::from_str::<ProgressEvent>(&line) {
                Ok(ev) => on_progress(ev),
                Err(_) => {
                    stderr_tail.push_str(&line);
                    stderr_tail.push('\n');
                }
            }
        }

        let status = child.wait().map_err(BridgeError::Io)?;
        let stdout_text = stdout_join.join().unwrap_or_default();
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_tail,
            });
        }
        let res: BindResult = serde_json::from_str(&stdout_text)?;
        Ok(res)
    }

    fn run_relay_identity(
        &self,
        args: RelayIdentityArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RelayIdentityFetch> {
        match run_users_subprocess(
            self.bin()?,
            "relay-identity",
            args.record_path,
            args.helper_ip,
            args.token,
            None,
            priv_key,
        ) {
            Ok(stdout) => Ok(RelayIdentityFetch::Stated(stdout.trim().to_string())),
            Err(e) if relay_identity_unsupported(&e) => Ok(RelayIdentityFetch::Unsupported),
            Err(e) => Err(e),
        }
    }

    fn run_qr_fountain(
        &self,
        sbp_path: &Path,
        block_size: u32,
        max_frames: u32,
        seed: i64,
        on_frame: &mut dyn FnMut(FountainFrame) -> bool,
    ) -> Result<()> {
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("qr-fountain")
            .arg("--sbp")
            .arg(sbp_path)
            .arg("--block-size")
            .arg(block_size.to_string())
            .arg("--frames")
            .arg(max_frames.to_string())
            .arg("--seed")
            .arg(seed.to_string());
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;

        let stdout = child.stdout.take().expect("piped");
        let r = BufReader::new(stdout);
        let mut keep_going = true;
        for line in r.lines().flatten() {
            if line.is_empty() {
                continue;
            }
            match serde_json::from_str::<FountainFrame>(&line) {
                Ok(frame) => {
                    if !on_frame(frame) {
                        keep_going = false;
                        break;
                    }
                }
                Err(_) => continue,
            }
        }

        // If we early-broke out of the iteration, terminate the
        // child so we don't leak the subprocess.
        if !keep_going {
            let _ = child.kill();
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        if !status.success() && keep_going {
            let mut tail = String::new();
            if let Some(mut e) = child.stderr.take() {
                let _ = e.read_to_string(&mut tail);
            }
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: tail,
            });
        }
        Ok(())
    }

    fn run_rotate_recommend(
        &self,
        args: RotateRecommendArgs<'_>,
    ) -> Result<RotationRecommendation> {
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("rotate-recommend")
            .arg("--record-file")
            .arg(args.record_path);
        let stdin_payload: Vec<u8> = if let Some(ctx) = &args.context {
            cmd.arg("--context-only");
            cmd.arg("--exposure-mode")
                .arg(if ctx.exposure_mode.is_empty() {
                    "direct_vps"
                } else {
                    ctx.exposure_mode.as_str()
                });
            for c in &ctx.failure_classifications {
                cmd.arg("--classification").arg(c);
            }
            for s in &ctx.network_signals {
                cmd.arg("--signal").arg(s);
            }
            if ctx.credential_leak_suspected {
                cmd.arg("--credential-leak");
            }
            Vec::new()
        } else if let Some(json) = args.explanation_json {
            json.as_bytes().to_vec()
        } else {
            // Empty stdin ⇒ recommender returns the L1 default
            // with low confidence (matches the Go implementation).
            Vec::new()
        };

        let mut child = cmd
            .apply_env()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        {
            let mut stdin = child.stdin.take().expect("piped");
            stdin.write_all(&stdin_payload)?;
        }
        let stdout_handle = child.stdout.take().expect("piped");
        let stderr = child.stderr.take().expect("piped");
        let stdout_join = std::thread::spawn(move || {
            let mut buf = String::new();
            let mut r = BufReader::new(stdout_handle);
            let _ = r.read_to_string(&mut buf);
            buf
        });
        let mut stderr_text = String::new();
        let mut stderr_reader = BufReader::new(stderr);
        let _ = stderr_reader.read_to_string(&mut stderr_text);
        let status = child.wait().map_err(BridgeError::Io)?;
        let stdout_text = stdout_join.join().unwrap_or_default();
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_text,
            });
        }
        let parsed: RotationRecommendation = serde_json::from_str(&stdout_text)?;
        Ok(parsed)
    }

    fn run_users_provision(
        &self,
        args: UsersProvisionArgs<'_>,
        priv_key: &[u8],
    ) -> Result<UserCredsResult> {
        let stdout = run_users_subprocess(
            self.bin()?,
            "users-provision",
            args.record_path,
            args.helper_ip,
            args.token,
            Some(args.name),
            priv_key,
        )?;
        Ok(serde_json::from_str(&stdout)?)
    }

    fn run_users_revoke(
        &self,
        args: UsersRevokeArgs<'_>,
        priv_key: &[u8],
    ) -> Result<UsersRevokeResult> {
        let stdout = run_users_subprocess(
            self.bin()?,
            "users-revoke",
            args.record_path,
            args.helper_ip,
            args.token,
            Some(args.name),
            priv_key,
        )?;
        Ok(serde_json::from_str(&stdout)?)
    }

    fn run_rotate_credentials(
        &self,
        args: RotateCredentialsArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RotateCredentialsResult> {
        let stdout = run_users_subprocess(
            self.bin()?,
            "rotate-credentials",
            args.record_path,
            args.helper_ip,
            args.token,
            Some(args.name),
            priv_key,
        )?;
        Ok(serde_json::from_str(&stdout)?)
    }

    fn run_rotate_tls(
        &self,
        args: RotateTlsArgs<'_>,
        priv_key: &[u8],
    ) -> Result<RotateTlsResult> {
        let stdout = run_users_subprocess(
            self.bin()?,
            "rotate-tls",
            args.record_path,
            args.helper_ip,
            args.token,
            // No --name. rotate-tls is relay-wide by definition; passing
            // a recipient here would imply a scope it does not have.
            None,
            priv_key,
        )?;
        Ok(serde_json::from_str(&stdout)?)
    }

    fn run_users_list(
        &self,
        args: UsersListArgs<'_>,
        priv_key: &[u8],
    ) -> Result<Vec<UserMetaResult>> {
        let stdout = run_users_subprocess(
            self.bin()?,
            "users-list",
            args.record_path,
            args.helper_ip,
            args.token,
            None,
            priv_key,
        )?;
        #[derive(Deserialize)]
        struct Wrap {
            users: Vec<UserMetaResult>,
        }
        let w: Wrap = serde_json::from_str(&stdout)?;
        Ok(w.users)
    }

    fn run_users_pack_sbpx(&self, args: UsersPackSbpxArgs<'_>) -> Result<UsersPackSbpxResult> {
        // Local file I/O only — no priv-key, no token, no record.
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("users-pack-sbpx")
            .arg("--in")
            .arg(args.in_sbp_path)
            .arg("--recipient-pub-hex")
            .arg(args.recipient_pub_hex)
            .arg("--out")
            .arg(args.out_sbpx_path);
        if let (Some(creds), Some(server)) = (args.creds_file_path, args.server) {
            cmd.arg("--creds-file").arg(creds).arg("--server").arg(server);
            if let Some(sni) = args.cover_sni.filter(|s| !s.is_empty()) {
                cmd.arg("--cover-sni").arg(sni);
            }
        }
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        let mut stdout_text = String::new();
        let mut stderr_text = String::new();
        if let Some(mut s) = child.stdout.take() {
            let _ = s.read_to_string(&mut stdout_text);
        }
        if let Some(mut s) = child.stderr.take() {
            let _ = s.read_to_string(&mut stderr_text);
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_text,
            });
        }
        Ok(serde_json::from_str(&stdout_text)?)
    }

    fn run_users_pack_sbp(&self, args: UsersPackSbpArgs<'_>) -> Result<UsersPackSbpResult> {
        // Local file I/O only — no priv-key, no token, no record.
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("users-pack-sbp")
            .arg("--in")
            .arg(args.in_sbp_path)
            .arg("--creds-file")
            .arg(args.creds_file_path)
            .arg("--server")
            .arg(args.server)
            .arg("--out")
            .arg(args.out_sbp_path);
        if let Some(sni) = args.cover_sni.filter(|s| !s.is_empty()) {
            cmd.arg("--cover-sni").arg(sni);
        }
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        let mut stdout_text = String::new();
        let mut stderr_text = String::new();
        if let Some(mut s) = child.stdout.take() {
            let _ = s.read_to_string(&mut stdout_text);
        }
        if let Some(mut s) = child.stderr.take() {
            let _ = s.read_to_string(&mut stderr_text);
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_text,
            });
        }
        Ok(serde_json::from_str(&stdout_text)?)
    }

    fn run_users_unpack_sbpx(
        &self,
        args: UsersUnpackSbpxArgs<'_>,
        priv_key_hex: &str,
    ) -> Result<UsersUnpackSbpxResult> {
        let mut cmd = Command::new(self.bin()?);
        cmd.arg("users-unpack-sbpx")
            .arg("--in")
            .arg(args.in_sbpx_path)
            .arg("--out")
            .arg(args.out_sbp_path);
        let mut child = cmd
            .apply_env()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        if let Some(mut stdin) = child.stdin.take() {
            if let Err(e) = stdin.write_all(priv_key_hex.as_bytes()) {
                // The helper is not reading (it died, or hangs): stop it
                // and reap it before answering, so it cannot go on to
                // write the output after the caller removed it, and no
                // zombie is left.
                drop(stdin);
                let _ = child.kill();
                let _ = child.wait();
                return Err(BridgeError::Io(e));
            }
        }
        let mut stdout_text = String::new();
        let mut stderr_text = String::new();
        if let Some(mut s) = child.stdout.take() {
            let _ = s.read_to_string(&mut stdout_text);
        }
        if let Some(mut s) = child.stderr.take() {
            let _ = s.read_to_string(&mut stderr_text);
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_text,
            });
        }
        Ok(serde_json::from_str(&stdout_text)?)
    }

    fn run_report_keygen(&self) -> Result<ReportKeygenResult> {
        let out = Command::new(self.bin()?)
            .arg("report-keygen")
            .arg("--out")
            .arg("-")
            .apply_env()
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .output()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        // The private key is in this buffer: wiped when it is dropped.
        let stdout = Zeroizing::new(out.stdout);
        if !out.status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: out.status.code().unwrap_or(-1),
                stderr: String::from_utf8_lossy(&out.stderr).into_owned(),
            });
        }
        ReportKeygenResult::from_json(&stdout)
    }

    fn run_report_open(&self, in_path: &Path, priv_key_hex: &str) -> Result<String> {
        let mut child = Command::new(self.bin()?)
            .arg("report-open")
            .arg("--in")
            .arg(in_path)
            .apply_env()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| match e.kind() {
                std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
                _ => BridgeError::Io(e),
            })?;
        {
            let mut stdin = child.stdin.take().expect("piped");
            let buf = Zeroizing::new(format!("{priv_key_hex}\n"));
            stdin.write_all(buf.as_bytes())?;
            // dropping stdin closes the pipe.
        }
        // stderr on its own thread: a report fills stdout (~16 KB),
        // and a child blocked on one pipe while the parent reads the
        // other deadlocks.
        let stderr = child.stderr.take().expect("piped");
        let err_join = std::thread::spawn(move || {
            let mut buf = String::new();
            let mut r = BufReader::new(stderr);
            let _ = r.read_to_string(&mut buf);
            buf
        });
        let mut stdout_text = String::new();
        if let Some(mut s) = child.stdout.take() {
            let _ = s.read_to_string(&mut stdout_text);
        }
        let status = child.wait().map_err(BridgeError::Io)?;
        let stderr_text = err_join.join().unwrap_or_default();
        if !status.success() {
            return Err(BridgeError::SubprocessFailed {
                rc: status.code().unwrap_or(-1),
                stderr: stderr_text,
            });
        }
        Ok(stdout_text)
    }
}

/// What [`run_with_piped_priv_key`] collected: the exit status plus both
/// streams already decoded, so callers never hold the raw bytes of a run
/// that had a secret on its stdin.
struct PipedOutput {
    status: std::process::ExitStatus,
    #[allow(dead_code)]
    stdout: String,
    stderr: String,
}

/// Wave 3c: run a subcommand that reads the publisher signing key from
/// stdin (`--priv-key -`) and returns both streams.
///
/// The key is written to a pipe and never to disk, and the buffer is a
/// `Zeroizing` copy that is wiped when this frame ends — the same rule
/// `run_users_subprocess` follows. It exists separately because the
/// floating-IP verbs take a different flag set (`--fip-id`,
/// `--skip-unbind`) and folding them into the users driver would mean a
/// driver whose argv depends on which of six verbs it was handed.
///
/// stdout is drained on its own thread while stderr is read here: a
/// child that fills one pipe's buffer while the parent is blocked
/// reading the other deadlocks, and `assign-fip` writes an
/// OperatorRecord to stdout and progress lines to stderr at the same
/// time.
fn run_with_piped_priv_key(mut cmd: Command, priv_key: &[u8]) -> Result<PipedOutput> {
    let mut child = cmd
        .apply_env()
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| match e.kind() {
            std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
            _ => BridgeError::Io(e),
        })?;
    {
        let mut stdin = child.stdin.take().expect("piped");
        let buf = Zeroizing::new(priv_key.to_vec());
        stdin.write_all(buf.as_slice())?;
    }
    let stdout_handle = child.stdout.take().expect("piped");
    let stderr_handle = child.stderr.take().expect("piped");
    let stdout_join = std::thread::spawn(move || {
        let mut buf = String::new();
        let _ = BufReader::new(stdout_handle).read_to_string(&mut buf);
        buf
    });
    let mut stderr_text = String::new();
    let _ = BufReader::new(stderr_handle).read_to_string(&mut stderr_text);
    let status = child.wait().map_err(BridgeError::Io)?;
    Ok(PipedOutput {
        status,
        stdout: stdout_join.join().unwrap_or_default(),
        stderr: stderr_text,
    })
}

// FRP-14: shared driver for every mgmt-plane subcommand that takes the
// same four inputs — the three users-* verbs and, since Wave 3 Step 7,
// rotate-credentials / rotate-tls. Pipes `priv_key` through stdin
// (never to disk) and the cloud-provider token through a mode-0600
// tempfile. `name` is threaded through as `--name` when present, which
// is exactly the flag that separates a per-recipient operation from a
// relay-wide one.
fn run_users_subprocess(
    binary: &Path,
    subcommand: &str,
    record_path: &Path,
    helper_ip: &str,
    token: &str,
    name: Option<&str>,
    priv_key: &[u8],
) -> Result<String> {
    let token_tmp = tempfile_with_secret(token)?;
    let token_path = token_tmp.path().to_path_buf();

    let mut cmd = Command::new(binary);
    cmd.arg(subcommand)
        .arg("--record-file")
        .arg(record_path)
        .arg("--helper-ip")
        .arg(helper_ip)
        .arg("--token-file")
        .arg(&token_path)
        .arg("--priv-key")
        .arg("-");
    if let Some(n) = name {
        cmd.arg("--name").arg(n);
    }
    let mut child = cmd
        .apply_env()
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| match e.kind() {
            std::io::ErrorKind::NotFound => BridgeError::BinaryMissing,
            _ => BridgeError::Io(e),
        })?;
    {
        let mut stdin = child.stdin.take().expect("piped");
        let buf = Zeroizing::new(priv_key.to_vec());
        stdin.write_all(buf.as_slice())?;
    }
    let stdout_handle = child.stdout.take().expect("piped");
    let stderr = child.stderr.take().expect("piped");
    let stdout_join = std::thread::spawn(move || {
        let mut buf = String::new();
        let mut r = BufReader::new(stdout_handle);
        let _ = r.read_to_string(&mut buf);
        buf
    });
    let mut stderr_text = String::new();
    let _ = BufReader::new(stderr).read_to_string(&mut stderr_text);
    let status = child.wait().map_err(BridgeError::Io)?;
    drop(token_tmp);
    let stdout_text = stdout_join.join().unwrap_or_default();
    if !status.success() {
        return Err(BridgeError::SubprocessFailed {
            rc: status.code().unwrap_or(-1),
            stderr: stderr_text,
        });
    }
    Ok(stdout_text)
}

/// Is this `relay-identity` failure the "cannot say" answer rather than
/// a failure? Exit 3 is the verb's reserved code for a relay whose
/// software predates the route; exit 2 with `unknown subcommand` is
/// this app's own bundled `daal-deploy` predating the verb. Everything
/// else — a refused token, a timeout — is a real failure and must stay
/// one: falling back there would sign from a stale source while the
/// actual problem went unreported.
fn relay_identity_unsupported(e: &BridgeError) -> bool {
    match e {
        BridgeError::SubprocessFailed { rc: 3, .. } => true,
        BridgeError::SubprocessFailed { rc: 2, stderr } => {
            stderr.to_ascii_lowercase().contains("unknown subcommand")
        }
        _ => false,
    }
}

/// The relay the mock stands in for: what `run_relay_identity` says,
/// and how the other verbs move it. A real relay's identity is not a
/// constant — its shadowsocks key appears with the first recipient and
/// its cover host moves on rotate-tls — and a mock that answered the
/// same thing forever could not tell a wizard that re-signs from one
/// that does not.
#[derive(Debug, Clone)]
pub struct MockRelay {
    pub reality_public_key: String,
    pub tls_cert_sha256: String,
    pub cover_sni: String,
    /// Does the relay serve shadowsocks at all?
    pub serves_shadowsocks: bool,
    /// The box-wide shadowsocks key, once a recipient has caused it to
    /// be made. Empty before that.
    pub ss_server_key: String,
    /// `site_name` as a relay-v1.7.0 states it; empty states none (as
    /// relay-v1.6.0 and older).
    pub site_name: String,
}

impl Default for MockRelay {
    fn default() -> Self {
        Self {
            reality_public_key: "bW9jay1yZWFsaXR5LXB1YmtleS1iYXNlNjQtMzJi".into(),
            tls_cert_sha256: "bW9jay10bHMtc3BraS1zaGEyNTYtcGluLWJhc2U2".into(),
            cover_sni: "ftp.plusline.net".into(),
            serves_shadowsocks: true,
            ss_server_key: String::new(),
            site_name: String::new(),
        }
    }
}

impl MockRelay {
    /// The `/identity` document this relay would state right now.
    pub fn identity_json(&self) -> String {
        let mut families = vec![
            serde_json::json!({"family": "hysteria2", "port": 443, "listening": true}),
            serde_json::json!({"family": "vless-reality", "port": 443, "listening": true}),
        ];
        let mut doc = serde_json::json!({
            "identity_version": 1,
            "reality_public_key": self.reality_public_key,
            "tls_cert_sha256": self.tls_cert_sha256,
            "cover_sni": self.cover_sni,
            "pending_families": [],
            "generated_at_unix": 1_700_000_000,
        });
        if self.serves_shadowsocks {
            let minted = !self.ss_server_key.is_empty();
            families.insert(
                1,
                serde_json::json!({"family": "shadowsocks", "port": 8446, "listening": minted}),
            );
            if minted {
                doc["ss_method"] = "2022-blake3-aes-128-gcm".into();
                doc["ss_server_key_sha256"] =
                    crate::relay_identity::ss_server_key_digest(&self.ss_server_key).into();
            } else {
                doc["pending_families"] = serde_json::json!(["shadowsocks"]);
            }
        }
        doc["families"] = serde_json::Value::Array(families);
        if !self.site_name.is_empty() {
            doc["site_name"] = self.site_name.clone().into();
        }
        doc.to_string()
    }
}

/// One `run_bind_and_sign` call as the mock saw it.
#[derive(Debug, Clone, Default)]
pub struct MockBindCall {
    /// The OperatorRecord the signer was handed.
    pub record_json: String,
    /// The `--relay-identity` document, if one was passed.
    pub relay_identity_json: Option<String>,
    /// `--publisher-name`, as passed (`""` means the signer's default).
    pub publisher_name: String,
    /// `--expiry-days`, as passed.
    pub expiry_days: u32,
    /// `--hello-name`, as passed (`None` = left out).
    pub hello_name: Option<String>,
    /// The `--field-test-gate-file` content, read at the call (`None` =
    /// no gate).
    pub field_test_gate: Option<String>,
}

/// The signer's own default publisher name (`relaypack.defaultPublisherDisplayName`).
pub const SIGNER_DEFAULT_PUBLISHER_NAME: &str = "Family Relay Publisher";

/// A stand-in for a signed `.sbp`: a zip whose `manifest.json` names
/// `publisher_name`, the only part of a pack the app reads back.
pub fn mock_signed_pack_bytes(publisher_name: &str) -> Vec<u8> {
    use std::io::Write;
    let manifest = serde_json::json!({
        "spec_version": 5,
        "publisher": {"name": publisher_name, "key_fingerprint_hex": "f".repeat(64)},
    });
    let mut zw = zip::ZipWriter::new(std::io::Cursor::new(Vec::new()));
    zw.start_file("manifest.json", zip::write::FileOptions::default())
        .expect("zip entry");
    zw.write_all(manifest.to_string().as_bytes()).expect("zip write");
    zw.finish().expect("zip finish").into_inner()
}

/// `MockRunner` is the in-process stand-in for tests.
pub struct MockRunner {
    /// The relay behind `run_relay_identity`; see [`MockRelay`].
    pub relay: Mutex<MockRelay>,
    /// How many times the relay was asked who it is.
    pub relay_identity_calls: Mutex<usize>,
    /// Model a relay whose software predates the identity route.
    pub relay_identity_unsupported: Mutex<bool>,
    /// Make the identity call FAIL (as opposed to "cannot say").
    pub relay_identity_error: Mutex<Option<String>>,
    /// Make the next `users-pack-sbpx` FAIL once, writing nothing.
    pub pack_sbpx_error: Mutex<Option<String>>,
    /// Every signature, in order, with what it was signed from.
    pub bind_calls: Mutex<Vec<MockBindCall>>,
    /// Write a pack ([`mock_signed_pack_bytes`]) to the output path on
    /// every signature, as the real signer does. Off by default: most
    /// tests stage their own file and must not have it replaced.
    pub bind_writes_pack: Mutex<bool>,
    pub fixture: Pricing,
    pub last_call: Mutex<Option<MockCall>>,
    /// FRP-4b/FRP-7: count live provision calls.
    pub provision_calls: Mutex<usize>,
    /// Wave 2: the `--cover-sni` each `run_provision` was handed. The L2
    /// rotation's whole payload travels in this argument, and omitting
    /// it silently returns the relay to the burned cover host, so a test
    /// has to be able to see it.
    pub provision_cover_snis: Mutex<Vec<String>>,
    /// Step 10: the `(provider, region)` each `run_provision` was
    /// handed. L4's whole payload is the region and L5's is the
    /// provider, and both were previously read off the EXISTING record
    /// — which made both rungs byte-identical to L1 while still
    /// destroying the box. Only a recorded transcript catches that:
    /// the rotation succeeds either way.
    pub provision_targets: Mutex<Vec<(String, String)>>,
    /// Wave 6: the `(token, server_type)` each `run_provision` was
    /// handed, and the token each `run_reprovision` was handed.
    ///
    /// These exist because L5 is the one rung whose two legs run
    /// against DIFFERENT cloud accounts — `reprovision` deletes on the
    /// provider being left, `provision` creates on the one being moved
    /// to — and an operator row stores exactly one credential. The
    /// arm previously passed that single stored token to both, so a
    /// live L5 deleted the relay and was then refused by the new
    /// provider, leaving nothing to roll back to. A transcript is the
    /// only thing that catches it: with a mock that ignores
    /// credentials the rotation succeeds either way, which is exactly
    /// how the old test passed while the rung could only destroy.
    pub provision_tokens: Mutex<Vec<String>>,
    pub provision_server_types: Mutex<Vec<String>>,
    pub reprovision_tokens: Mutex<Vec<String>>,
    /// Wave 6: the `(toolbox_profile, families)` each `run_provision`
    /// was handed.
    ///
    /// L6's whole payload is the profile, and the families are what the
    /// Go side INTERSECTS it against — `candidatesForProfile` keeps a
    /// profile candidate only if the supplied family list also names
    /// it. So the pair is what decides the rebuilt relay's wire shape,
    /// and neither half is visible in the rotation's return value: an
    /// L6 that forwarded the wrong profile, or forwarded the right one
    /// with a family list that makes it a no-op, succeeds exactly like
    /// one that worked. Only a recorded transcript can tell them apart.
    pub provision_profiles: Mutex<Vec<(String, Vec<String>)>>,
    /// Wave 6: the `(provider, region, token)` of every
    /// `run_list_server_types` call, in order, and the catalogue it
    /// answers with.
    ///
    /// This is not bookkeeping. `list-server-types` is the READ-ONLY
    /// PREFLIGHT the L4/L5 guards run before the destroying legs: it is
    /// the single call that proves the credential authenticates on the
    /// target provider, that the region code exists in that provider's
    /// vocabulary, and that the plan is sold there. All three are
    /// otherwise discovered by `provision` — which runs after
    /// `reprovision` has already deleted the relay.
    ///
    /// A mock that answers the same catalogue to every caller cannot
    /// tell a preflight that ran from one that did not, and cannot
    /// express "this plan is not sold in that region" at all — so the
    /// guard would test green against a mock while a live L5 into a
    /// mistyped region still ended the relay. `server_type_catalogue`
    /// lets a test say what the target account actually offers, and
    /// `list_server_type_calls` proves the preflight asked the RIGHT
    /// account: an L5 preflight that asks the old provider with the old
    /// token proves nothing about the new one.
    pub list_server_type_calls: Mutex<Vec<(String, String, String)>>,
    pub server_type_catalogue: Mutex<Option<Vec<ServerTypeOption>>>,
    /// Make the preflight UNANSWERABLE. A 401 from a mistyped token is
    /// an error, not an empty catalogue, and the two must not be
    /// conflated: the guard has to refuse on both, and only an
    /// injected failure reaches the branch that decides so.
    pub list_server_types_error: Mutex<Option<String>>,
    /// Wave 6: the account audit the app can now run for itself.
    /// Make `run_provision` fail. The only way to reach the state that
    /// matters most on this ladder: the delete leg has succeeded, so
    /// the relay is already gone, and the build leg then refuses.
    pub provision_error: Mutex<Option<String>>,
    pub account_audit_calls: Mutex<usize>,
    pub account_audit_result: Mutex<Option<AccountAuditReport>>,
    /// FRP-4b: optional canned record JSON for `run_provision`.
    pub provision_record_json: Mutex<Option<String>>,
    /// FRP-8: optional canned CDN front for `run_cdn_provision`.
    pub cdn_front_result: Mutex<Option<CdnFrontResult>>,
    /// FRP-4b: optional canned bind result for `run_bind_and_sign`.
    pub bind_result: Mutex<Option<BindResult>>,
    /// Wave 6: make `run_release_fip` fail. Used to reach the branch
    /// where a rotation's unwind cannot give back the address it took —
    /// the leak the operator has to be told about by name.
    pub release_fip_error: Mutex<Option<String>>,
    /// Lane 2G: fail `run_release_fip` with this (exit code, stderr),
    /// checked before `release_fip_error`.
    pub release_fip_fail: Mutex<Option<(i32, String)>>,
    /// Lane 2G: the warnings a release that exited 0 carries ("left
    /// reserved").
    pub release_fip_warnings: Mutex<Vec<String>>,
    /// Lane 2G: the record a release that exited 0 writes back, instead
    /// of the one it was handed.
    pub release_fip_record: Mutex<Option<String>>,
    /// Wave 6: make `run_bind_and_sign` fail. The re-sign is the first
    /// step of a rotation that runs AFTER the provider has been mutated,
    /// so it is the seam a test uses to ask what an L3 does when it
    /// fails with an address already attached and billing.
    pub bind_error: Mutex<Option<String>>,
    /// FRP-4b: a recorded copy of the priv-key bytes the wizard
    /// pushed through stdin. Used by tests to verify the end-to-end
    /// transport without leaving keys on disk.
    pub last_priv_key: Mutex<Option<Vec<u8>>>,
    /// FRP-7.5: recorded sub-key cert path supplied to
    /// bind-and-sign, if the wizard selected the active sub-key.
    pub last_subkey_cert_path: Mutex<Option<PathBuf>>,
    /// Every `--phase` value bind-and-sign was called with, in call
    /// order. The initial sign and a later rotation's re-sign must
    /// agree; they did not, and only a recorded transcript catches
    /// that (both calls succeed either way).
    pub bind_phases: Mutex<Vec<String>>,
    /// Wave 3 Step 8: the `--freshness-mirror` set passed on each
    /// bind-and-sign, newest last. A pack's mirror set is the only
    /// thing that decides whether a rotation can heal itself, so a test
    /// has to be able to see exactly what was baked in.
    pub bind_freshness_mirrors: Mutex<Vec<Vec<String>>>,
    /// Network test: the `--report-to` each bind-and-sign was handed,
    /// newest last (`None` = an ordinary pack).
    pub bind_report_to: Mutex<Vec<Option<String>>>,
    /// Network test: how many report keys were made.
    pub report_keygen_calls: Mutex<usize>,
    /// Network test: what `run_report_open` prints; `None` = it fails
    /// the way the opener does on a file that is not for this key.
    pub report_open_result: Mutex<Option<String>>,
    /// Network test: the key (hex) each `run_report_open` was handed.
    pub report_open_keys: Mutex<Vec<String>>,
    /// Field test: when set, only this key (hex) opens a report.
    pub report_open_ok_key: Mutex<Option<String>>,
    /// Field test: `run_report_open` returns the file after its 6-byte
    /// magic (the fakes "seal" by prefixing it).
    pub report_open_echo: Mutex<bool>,
    /// Field test: the `field_test` member of each users-pack-sbpx
    /// creds JSON (`None` = no member), in call order.
    pub pack_sbpx_field_test: Mutex<Vec<Option<String>>>,
    /// Wave 4 Step 11: the `.sbp` path the last `run_qr_fountain` was
    /// pointed at. The QR sender can only be wrong in one way that
    /// nothing downstream notices — streaming the wrong file, flawlessly
    /// — so a test has to be able to see which file it opened.
    pub last_qr_fountain_path: Mutex<Option<PathBuf>>,
    /// FRP-7: optional canned rotation recommendation.
    pub rotation_recommendation: Mutex<Option<RotationRecommendation>>,
    /// FRP-7: recorded reprovision calls.
    pub reprovision_calls: Mutex<Vec<MockReprovisionCall>>,
    /// FRP-7: recorded floating-IP assign calls.
    pub assign_fip_calls: Mutex<Vec<MockAssignFipCall>>,
    /// `"<fip_id> <fip_address>"` per `floating-ip release` call, in
    /// order. The rotation must release the PRIOR address after the
    /// history row commits, and only then — before it, a failure
    /// strands every distributed pack on an address that routes
    /// nowhere. The ADDRESS is recorded alongside the id because the
    /// id alone is what the provider needs and the address is what the
    /// RELAY needs: a release that cannot name the address cannot tell
    /// the box to drop it, and the real CLI refuses rather than hand a
    /// live box's address back to the provider pool.
    pub release_fip_calls: Mutex<Vec<String>>,
    /// When set, `run_assign_fip` fails with this exit code and
    /// stderr instead of swapping. Exit 3 is the rotation verbs'
    /// reserved "this relay's software predates the operation" code,
    /// which is the answer EVERY relay in the field gives for L3 until
    /// the box artifact is re-released — so a test has to be able to
    /// reach it.
    pub assign_fip_error: Mutex<Option<(i32, String)>>,
    /// Teardown: recorded decommission calls.
    pub decommission_calls: Mutex<Vec<MockDecommissionCall>>,
    /// `decommission` / `reprovision` exit with (code, stderr), as the
    /// real runner maps them: exit 8 is `ServerReused`.
    pub decommission_fail: Mutex<Option<(i32, String)>>,
    /// With `decommission_fail` exit 8: the addresses the helper's
    /// report lists (`None`: no list, as an older helper).
    pub decommission_reused_addresses: Mutex<Option<Vec<AddressOutcome>>>,
    pub reprovision_fail: Mutex<Option<(i32, String)>>,
    /// The rebuild legs in the order they ran: `reprovision <server_id>`
    /// (the old server is deleted) and `provision <region>` (a server is
    /// built).
    pub rebuild_steps: Mutex<Vec<String>>,
    /// Teardown: optional canned result for `run_decommission`.
    /// `None` means "clean sweep, no warnings".
    pub decommission_result: Mutex<Option<DecommissionResult>>,
    /// Teardown: when set, `run_decommission` fails with this stderr
    /// instead of succeeding. Tests use it to prove a cloud failure
    /// leaves the local relay record intact.
    pub decommission_error: Mutex<Option<String>>,
    /// PA-1: every `release-address` asked: (record json, token, address).
    pub release_address_calls: Mutex<Vec<(String, String, String)>>,
    /// The outcome per address; default `released`.
    pub release_address_results: Mutex<std::collections::HashMap<String, AddressOutcome>>,
    /// Fail the verb: (exit code, stderr).
    pub release_address_error: Mutex<Option<(i32, String)>>,
    /// FRP-9: recorded CDN-rotate-path calls.
    pub cdn_rotate_path_calls: Mutex<Vec<MockCdnRotatePathCall>>,
    /// FRP-9: recorded CDN-rotate-hostname calls.
    pub cdn_rotate_hostname_calls: Mutex<Vec<MockCdnRotateHostnameCall>>,
    /// FRP-9: recorded CDN-rotate-origin calls.
    pub cdn_rotate_origin_calls: Mutex<Vec<MockCdnRotateOriginCall>>,
    /// FRP-9: recorded publish-freshness calls.
    pub publish_freshness_calls: Mutex<Vec<MockPublishFreshnessCall>>,
    /// Provider labels the mock should report as REFUSING the write.
    /// Lets a test drive the degraded-publish path without a network.
    pub publish_freshness_fail: Mutex<Vec<String>>,
    /// Fail the whole publish-freshness call: (exit code, stderr).
    pub publish_freshness_error: Mutex<Option<(i32, String)>>,
    /// The `sent` and `answered` members of every refused row (lane 2G).
    /// Default (None, None): the shape of a helper before this wave.
    pub publish_freshness_fail_stage: Mutex<(Option<bool>, Option<bool>)>,
    /// The `pack_inside` member of the Google channel's row. None: the
    /// helper's own answer, inside when the pack file was staged.
    /// Some(None): a helper before the member.
    pub publish_freshness_google_inside: Mutex<Option<Option<bool>>>,
    /// FRP-14: optional canned per-recipient credentials returned
    /// by `run_users_provision`.
    pub users_provision_result: Mutex<Option<UserCredsResult>>,
    /// FRP-14: optional canned response returned by
    /// `run_users_revoke`.
    pub users_revoke_result: Mutex<Option<UsersRevokeResult>>,
    /// FRP-14: optional canned roster returned by
    /// `run_users_list`.
    pub users_list_result: Mutex<Option<Vec<UserMetaResult>>>,
    /// FRP-14: a recorded copy of every provision call (name).
    pub users_provision_calls: Mutex<Vec<String>>,
    /// FRP-14: a recorded copy of every revoke call (name).
    pub users_revoke_calls: Mutex<Vec<String>>,
    /// FRP-14: count of list calls.
    pub users_list_calls: Mutex<usize>,
    /// Opt-in model of the relay's user table for `users-provision` /
    /// `users-revoke`: `Some(name -> vless_uuid)` makes the mock behave
    /// like `daal-relay-mgmt` — every provision mints credentials no
    /// earlier provision had, an existing name is refused (409) and
    /// revoking an unknown name is refused (404). `None` (the default)
    /// keeps the canned, identical-every-time credentials.
    pub relay_users: Mutex<Option<std::collections::BTreeMap<String, String>>>,
    relay_users_minted: Mutex<u64>,
    /// Make `run_users_list` fail (exit code, stderr): a relay that does
    /// not answer.
    pub users_list_error: Mutex<Option<(i32, String)>>,
    /// FRP-14 Layer 3b.5: recorded pack-sbpx calls.
    pub users_pack_sbpx_calls: Mutex<Vec<MockPackSbpxCall>>,
    /// Wave 3 Step 7: recorded rotate-credentials calls (name).
    pub rotate_credentials_calls: Mutex<Vec<String>>,
    /// Wave 3 Step 7: canned rotate-credentials response. Tests set
    /// this to fake a relay whose mgmt binary answers in the old,
    /// unscoped shape.
    pub rotate_credentials_result: Mutex<Option<RotateCredentialsResult>>,
    /// Wave 3 Step 7: count of rotate-tls calls.
    pub rotate_tls_calls: Mutex<usize>,
    /// Wave 3 Step 7: canned rotate-tls response.
    pub rotate_tls_result: Mutex<Option<RotateTlsResult>>,
    /// Wave 3 Step 7: make rotate-tls FAIL after it has already
    /// rewritten the record. That combination is not contrived — it is
    /// the CLI's documented behaviour: `mgmt.RotateTLSWithFW` returns a
    /// response alongside an error when the box applied something the
    /// publisher disagrees with, and `runRotateTLS` persists the record
    /// and prints the JSON before exiting non-zero. Callers that consume
    /// the read-back only on the Ok path lose the new cover host exactly
    /// here.
    pub rotate_tls_err: Mutex<Option<String>>,

    // ---- publisher-alone wave ------------------------------------
    /// `--journal` each `run_provision` was handed.
    pub provision_journal_paths: Mutex<Vec<Option<PathBuf>>>,
    /// `--cancel-file` each `run_provision` was handed, and whether the
    /// file was already there when the run began.
    pub provision_cancel_files: Mutex<Vec<(Option<PathBuf>, bool)>>,
    /// `--existing-server-id` each `run_provision` was handed.
    pub provision_existing_ids: Mutex<Vec<String>>,
    /// Fail `run_provision` with this exit code and stderr, after
    /// emitting `provision_fail_events` and writing
    /// `provision_journal_text` to the journal (a run that got as far
    /// as creating something, then died).
    pub provision_fail: Mutex<Option<(i32, String)>>,
    pub provision_fail_events: Mutex<Vec<ProgressEvent>>,
    pub provision_journal_text: Mutex<Option<String>>,
    /// What each `run_provision` found in its journal file when it
    /// started ("" for none): a claim the app wrote first is there.
    pub provision_journal_seen: Mutex<Vec<String>>,
    /// `(provider, token, record bodies)` per account-audit call.
    pub account_audit_record_calls: Mutex<Vec<(String, String, Vec<String>)>>,
    /// Per-provider audit answers; falls back to `account_audit_result`.
    pub account_audit_by_provider: Mutex<std::collections::HashMap<String, AccountAuditReport>>,
    pub account_audit_error: Mutex<Option<(i32, String)>>,
    /// Recorded reclaim calls and the canned answer.
    pub account_reclaim_calls: Mutex<Vec<MockReclaimCall>>,
    pub account_reclaim_result: Mutex<Option<AccountReclaimReport>>,
    /// `with_servers` of every account-audit call, in order.
    pub account_audit_with_servers: Mutex<Vec<bool>>,
    /// Recorded `account-delete-server` calls, and the canned answer
    /// (`Err((rc, stderr))` fails the run).
    pub account_delete_server_calls: Mutex<Vec<MockDeleteServerCall>>,
    pub account_delete_server_result:
        Mutex<Option<std::result::Result<AccountReclaimReport, (i32, String)>>>,
    /// The users on the mock box that `users-renew` sees and changes.
    pub box_users: Mutex<std::collections::BTreeSet<String>>,
    /// Every `users-renew` call, and every box WRITE it made
    /// (`provision <name>` / `revoke <name>`).
    pub users_renew_calls: Mutex<Vec<MockRenewCall>>,
    pub renew_box_writes: Mutex<Vec<String>>,
    /// Fail the whole `users-renew` run (exit code, stderr).
    pub users_renew_error: Mutex<Option<(i32, String)>>,
    /// Per-name failure: name -> error_code.
    pub renew_fail_names: Mutex<std::collections::HashMap<String, String>>,
    /// `relay-health`: calls, canned answer, injected failure.
    pub relay_health_calls: Mutex<Vec<bool>>,
    /// `probe_standby` of every `run_relay_health` call, in order (F19).
    pub relay_health_standby_calls: Mutex<Vec<bool>>,
    pub relay_health_result: Mutex<Option<RelayHealthReport>>,
    /// What `run_list_servers` answers: `None` = an empty account,
    /// `Some(Err(text))` = the provider refused (a bad key).
    pub list_servers_result: Mutex<Option<std::result::Result<Vec<ExistingServer>, String>>>,
    /// How many `run_list_servers` calls were made (never the token).
    pub list_servers_calls: Mutex<usize>,
    pub relay_health_error: Mutex<Option<(i32, String)>>,
    /// Optional add-ons: every `run_addon` argv, in order (secrets are
    /// not recorded).
    pub addon_calls: Mutex<Vec<Vec<String>>>,
    /// Optional add-ons: answers `run_addon` with (argv, stdin). `None`:
    /// the verb is unknown, as on a `daal-deploy` without it.
    #[allow(clippy::type_complexity)]
    pub addon_reply: Mutex<Option<Box<dyn FnMut(&[String], &[u8]) -> Result<Vec<u8>> + Send>>>,
    /// Run once as `run_relay_health` starts, after the record is
    /// staged. A test pauses an unlocked check there (LOCK-REV5-1).
    pub relay_health_hook: Mutex<Option<Box<dyn FnOnce() + Send>>>,
    /// Run once as `run_bind_and_sign` starts, before the mock reads the
    /// staged record.
    pub bind_hook: Mutex<Option<Box<dyn FnOnce() + Send>>>,
    /// What `helper_identity` answers (PUB-5): a test sets another value
    /// to stand for an app update.
    pub helper_identity: Mutex<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockReclaimCall {
    pub provider: String,
    pub token: String,
    pub records: Vec<String>,
    pub only: Vec<ResourceRef>,
    pub include_unclaimed_servers: bool,
}

/// One `account-delete-server` call as the mock saw it.
#[derive(Debug, Clone, PartialEq, Default)]
pub struct MockDeleteServerCall {
    pub provider: String,
    pub token: String,
    pub records: Vec<String>,
    pub server_id: String,
    pub expect_name: String,
    pub expect_created: String,
    pub expect_ipv4: Option<String>,
    pub claim_server_ids: Vec<String>,
    pub claim_ips: Vec<String>,
}

#[derive(Debug, Clone, PartialEq, Default)]
pub struct MockRenewCall {
    pub ensure: Vec<String>,
    pub replace: Vec<String>,
    pub revoke: Vec<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockPackSbpxCall {
    pub in_sbp_path: PathBuf,
    pub recipient_pub_hex: String,
    pub out_sbpx_path: PathBuf,
    /// The address the file's routes dial: the record's `public_ip`
    /// when the caller passes one (review REV4-1 checks it).
    pub server: Option<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockPublishFreshnessCall {
    pub relay_pack_id: String,
    pub current_bundle_sha256: String,
    pub current_signed_url: String,
    pub used_subkey: bool,
    /// Wave 3 Step 8: the `provider=url` set the wizard advertised.
    pub mirrors: Vec<String>,
    /// True when upload credentials were staged, i.e. the call was a
    /// real publish rather than a build-and-sign.
    pub uploaded: bool,
    /// The prior relay_pack_ids the document claims to supersede. This
    /// is what decides whether the document reaches anybody after a
    /// rotation: the pack id is a hash of the fields the ladder
    /// changes, so the rung that repairs a relay also renames its pack.
    pub supersedes: Vec<String>,
    /// The monotonic counter and the caller's high-water mark. The
    /// sequence must strictly advance or every recipient that already
    /// accepted a higher one refuses the document as a rollback.
    pub sequence: u64,
    pub min_sequence: u64,
    /// The Google update channel as handed to the helper: its URL
    /// (empty when not a target), whether the write key reached it as
    /// a file, and the inline pack's path when one was carried.
    pub appsscript_url: String,
    pub appsscript_key_staged: bool,
    pub appsscript_pack: Option<PathBuf>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockCdnRotatePathCall {
    pub front_id: i64,
    pub hostname: String,
    pub new_public_path: String,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockCdnRotateHostnameCall {
    pub front_id: i64,
    pub old_hostname: String,
    pub new_hostname: String,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockCdnRotateOriginCall {
    pub front_id: i64,
    pub hostname: String,
    pub new_origin_ipv4: String,
    pub new_origin_ipv6: String,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockCall {
    pub provider: String,
    pub region: String,
    pub server_type: String,
    pub token: String,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockReprovisionCall {
    pub regen_credentials: bool,
    pub new_sni: Option<String>,
    pub new_ws_path: Option<String>,
    pub new_toolbox_profile: Option<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct MockAssignFipCall {
    pub fip_id: String,
    /// Wave 3c: the two inputs the guest-OS half of the swap needs. The
    /// real CLI exits 2 without them, before it reserves anything, so a
    /// mock that did not record them could not tell a wired L3 from one
    /// that will refuse on contact with a relay.
    pub helper_ip: String,
    pub priv_key_len: usize,
}

/// The record body is captured, not just its path: the staged file
/// is deleted the moment `relay_destroy` returns, so a test that only
/// kept the path could never assert *which* server the app asked the
/// cloud to destroy.
#[derive(Debug, Clone, PartialEq)]
pub struct MockDecommissionCall {
    pub record_path: PathBuf,
    pub record_json: String,
    pub token: String,
    pub release_addresses: bool,
}

impl MockRunner {
    pub fn new(fixture: Pricing) -> Self {
        Self {
            relay: Mutex::new(MockRelay::default()),
            relay_identity_calls: Mutex::new(0),
            relay_identity_unsupported: Mutex::new(false),
            relay_identity_error: Mutex::new(None),
            pack_sbpx_error: Mutex::new(None),
            bind_calls: Mutex::new(Vec::new()),
            bind_writes_pack: Mutex::new(false),
            fixture,
            last_call: Mutex::new(None),
            provision_calls: Mutex::new(0),
            provision_cover_snis: Mutex::new(Vec::new()),
            provision_targets: Mutex::new(Vec::new()),
            provision_tokens: Mutex::new(Vec::new()),
            provision_server_types: Mutex::new(Vec::new()),
            reprovision_tokens: Mutex::new(Vec::new()),
            provision_profiles: Mutex::new(Vec::new()),
            list_server_type_calls: Mutex::new(Vec::new()),
            server_type_catalogue: Mutex::new(None),
            list_server_types_error: Mutex::new(None),
            provision_error: Mutex::new(None),
            account_audit_calls: Mutex::new(0),
            account_audit_result: Mutex::new(None),
            provision_record_json: Mutex::new(None),
            cdn_front_result: Mutex::new(None),
            bind_result: Mutex::new(None),
            bind_error: Mutex::new(None),
            release_fip_error: Mutex::new(None),
            release_fip_fail: Mutex::new(None),
            release_fip_warnings: Mutex::new(Vec::new()),
            release_fip_record: Mutex::new(None),
            last_priv_key: Mutex::new(None),
            last_subkey_cert_path: Mutex::new(None),
            bind_phases: Mutex::new(Vec::new()),
            bind_freshness_mirrors: Mutex::new(Vec::new()),
            bind_report_to: Mutex::new(Vec::new()),
            report_keygen_calls: Mutex::new(0),
            report_open_result: Mutex::new(None),
            report_open_keys: Mutex::new(Vec::new()),
            report_open_ok_key: Mutex::new(None),
            report_open_echo: Mutex::new(false),
            pack_sbpx_field_test: Mutex::new(Vec::new()),
            last_qr_fountain_path: Mutex::new(None),
            rotation_recommendation: Mutex::new(None),
            reprovision_calls: Mutex::new(Vec::new()),
            publish_freshness_fail: Mutex::new(Vec::new()),
            publish_freshness_error: Mutex::new(None),
            publish_freshness_fail_stage: Mutex::new((None, None)),
            publish_freshness_google_inside: Mutex::new(None),
            assign_fip_calls: Mutex::new(Vec::new()),
            release_fip_calls: Mutex::new(Vec::new()),
            decommission_calls: Mutex::new(Vec::new()),
            decommission_fail: Mutex::new(None),
            decommission_reused_addresses: Mutex::new(None),
            reprovision_fail: Mutex::new(None),
            rebuild_steps: Mutex::new(Vec::new()),
            decommission_result: Mutex::new(None),
            assign_fip_error: Mutex::new(None),
            decommission_error: Mutex::new(None),
            release_address_calls: Mutex::new(Vec::new()),
            release_address_results: Mutex::new(std::collections::HashMap::new()),
            release_address_error: Mutex::new(None),
            cdn_rotate_path_calls: Mutex::new(Vec::new()),
            cdn_rotate_hostname_calls: Mutex::new(Vec::new()),
            cdn_rotate_origin_calls: Mutex::new(Vec::new()),
            publish_freshness_calls: Mutex::new(Vec::new()),
            users_provision_result: Mutex::new(None),
            users_revoke_result: Mutex::new(None),
            users_list_result: Mutex::new(None),
            users_provision_calls: Mutex::new(Vec::new()),
            users_revoke_calls: Mutex::new(Vec::new()),
            users_list_calls: Mutex::new(0),
            relay_users: Mutex::new(None),
            relay_users_minted: Mutex::new(0),
            users_list_error: Mutex::new(None),
            users_pack_sbpx_calls: Mutex::new(Vec::new()),
            rotate_credentials_calls: Mutex::new(Vec::new()),
            rotate_credentials_result: Mutex::new(None),
            rotate_tls_calls: Mutex::new(0),
            rotate_tls_result: Mutex::new(None),
            rotate_tls_err: Mutex::new(None),
            provision_journal_paths: Mutex::new(Vec::new()),
            provision_cancel_files: Mutex::new(Vec::new()),
            provision_existing_ids: Mutex::new(Vec::new()),
            provision_fail: Mutex::new(None),
            provision_fail_events: Mutex::new(Vec::new()),
            provision_journal_text: Mutex::new(None),
            provision_journal_seen: Mutex::new(Vec::new()),
            account_audit_record_calls: Mutex::new(Vec::new()),
            account_audit_by_provider: Mutex::new(Default::default()),
            account_audit_error: Mutex::new(None),
            account_reclaim_calls: Mutex::new(Vec::new()),
            account_reclaim_result: Mutex::new(None),
            account_audit_with_servers: Mutex::new(Vec::new()),
            account_delete_server_calls: Mutex::new(Vec::new()),
            account_delete_server_result: Mutex::new(None),
            box_users: Mutex::new(Default::default()),
            users_renew_calls: Mutex::new(Vec::new()),
            renew_box_writes: Mutex::new(Vec::new()),
            users_renew_error: Mutex::new(None),
            renew_fail_names: Mutex::new(Default::default()),
            relay_health_calls: Mutex::new(Vec::new()),
            relay_health_standby_calls: Mutex::new(Vec::new()),
            relay_health_result: Mutex::new(None),
            list_servers_result: Mutex::new(None),
            list_servers_calls: Mutex::new(0),
            relay_health_error: Mutex::new(None),
            addon_calls: Mutex::new(Vec::new()),
            addon_reply: Mutex::new(None),
            relay_health_hook: Mutex::new(None),
            bind_hook: Mutex::new(None),
            helper_identity: Mutex::new("mock-helper-1".into()),
        }
    }

    /// FRP-7: stamp a canned recommendation that
    /// `run_rotate_recommend` will return.
    pub fn with_rotation_recommendation(self, r: RotationRecommendation) -> Self {
        *self.rotation_recommendation.lock().unwrap() = Some(r);
        self
    }

    /// What the target cloud account offers, by plan id.
    ///
    /// The ids are all the L4/L5 preflight compares, so a test only has
    /// to name them. Use this to build a target region that genuinely
    /// does NOT sell the relay's plan — the case that, without the
    /// preflight, deletes the relay and then fails to rebuild it.
    pub fn with_server_types(self, ids: &[&str]) -> Self {
        *self.server_type_catalogue.lock().unwrap() = Some(
            ids.iter()
                .map(|id| ServerTypeOption {
                    id: (*id).to_string(),
                    description: (*id).to_string(),
                    cpus: 1,
                    memory_gb: 1.0,
                    disk_gb: 25,
                    monthly_eur: 5.0,
                    hourly_eur: 0.007,
                    location: String::new(),
                    arch: "x86".into(),
                    currency: "EUR".into(),
                })
                .collect(),
        );
        self
    }

    /// The target account refuses the read entirely — a 401, a
    /// network failure, a provider outage. All of them must refuse the
    /// rebuild rather than proceed on an unanswered question.
    pub fn with_provision_error(self, msg: impl Into<String>) -> Self {
        *self.provision_error.lock().unwrap() = Some(msg.into());
        self
    }

    pub fn with_list_server_types_error(self, msg: impl Into<String>) -> Self {
        *self.list_server_types_error.lock().unwrap() = Some(msg.into());
        self
    }

    pub fn with_provision_record(self, json: impl Into<String>) -> Self {
        *self.provision_record_json.lock().unwrap() = Some(json.into());
        self
    }

    pub fn with_cdn_front_result(self, res: CdnFrontResult) -> Self {
        *self.cdn_front_result.lock().unwrap() = Some(res);
        self
    }

    /// The freshness mirror set baked into the most recent bind.
    pub fn last_freshness_mirrors(&self) -> Vec<String> {
        self.bind_freshness_mirrors
            .lock()
            .unwrap()
            .last()
            .cloned()
            .unwrap_or_default()
    }

    pub fn with_bind_result(self, res: BindResult) -> Self {
        *self.bind_result.lock().unwrap() = Some(res);
        self
    }

    /// Teardown: stamp the per-resource result `run_decommission`
    /// will return — used to exercise the partial-sweep path where
    /// the server dies but a warning comes back with it.
    pub fn with_decommission_result(self, res: DecommissionResult) -> Self {
        *self.decommission_result.lock().unwrap() = Some(res);
        self
    }

    /// Teardown: make `run_decommission` fail. The relay's local row
    /// and cloud token must survive that, so this is the switch the
    /// ordering test is built on.
    /// Make `run_assign_fip` fail the way a real relay does. Exit 3 is
    /// the capability refusal the UI must render as `pub.rotate.too_old`
    /// in the operator's own language, not as a developer sentence.
    /// Make the re-sign fail, which is the cheapest way to reach a
    /// rotation's mid-flight failure path: the provider mutation has
    /// already landed and nothing has been committed.
    pub fn with_bind_error(self, stderr: impl Into<String>) -> Self {
        *self.bind_error.lock().unwrap() = Some(stderr.into());
        self
    }

    pub fn with_release_fip_error(self, stderr: impl Into<String>) -> Self {
        *self.release_fip_error.lock().unwrap() = Some(stderr.into());
        self
    }

    pub fn with_assign_fip_error(self, rc: i32, stderr: impl Into<String>) -> Self {
        *self.assign_fip_error.lock().unwrap() = Some((rc, stderr.into()));
        self
    }

    pub fn with_decommission_error(self, stderr: impl Into<String>) -> Self {
        *self.decommission_error.lock().unwrap() = Some(stderr.into());
        self
    }
}

impl MockRunner {
    /// The credentials the mock box mints for `name`.
    /// [`MockRunner::relay_users`]: the relay's answer to a provision.
    fn relay_users_provision(&self, name: &str) -> Result<UserCredsResult> {
        let n = {
            let mut m = self.relay_users_minted.lock().unwrap();
            *m += 1;
            *m
        };
        let mut c = self.mock_creds(name);
        let mut guard = self.relay_users.lock().unwrap();
        let users = guard.get_or_insert_with(Default::default);
        if users.contains_key(name) {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: format!("users-provision: 409: user {name:?} already exists"),
            });
        }
        c.vless_uuid = format!("{n:08x}-0000-4000-8000-000000000000");
        c.hy2_password = format!("hy2-minted-{n:012}");
        c.naive_password = format!("naive-minted-{n:012}");
        c.reality_short_id = format!("{:08x}", 0xa000_0000u64 + n);
        users.insert(name.to_string(), c.vless_uuid.clone());
        Ok(c)
    }

    /// [`MockRunner::relay_users`]: would the relay let this credential in?
    pub fn relay_accepts(&self, vless_uuid: &str) -> bool {
        self.relay_users
            .lock()
            .unwrap()
            .as_ref()
            .map(|u| u.values().any(|v| v == vless_uuid))
            .unwrap_or(false)
    }

    pub fn mock_creds(&self, name: &str) -> UserCredsResult {
        let (reality_public_key, tls_cert_sha256, cover_sni, serves_ss) = {
            let mut relay = self.relay.lock().unwrap();
            if relay.serves_shadowsocks && relay.ss_server_key.is_empty() {
                relay.ss_server_key = "bW9jay1ib3gtaXBzay0xNg==".into();
            }
            (
                relay.reality_public_key.clone(),
                relay.tls_cert_sha256.clone(),
                relay.cover_sni.clone(),
                relay.serves_shadowsocks,
            )
        };
        UserCredsResult {
            name: name.to_string(),
            vless_uuid: "00000000-0000-0000-0000-000000000000".into(),
            reality_short_id: "deadbeef".into(),
            hy2_password: "mockhy2password0000000".into(),
            naive_password: "mocknaivepassword00000".into(),
            ws_path: format!("/{}/cafebabe", name),
            provisioned_at_unix: 1_700_000_000,
            reality_public_key,
            tls_cert_sha256,
            tls_cert_pem: "-----BEGIN CERTIFICATE-----\nMOCK\n-----END CERTIFICATE-----\n".into(),
            cover_sni,
            mux_inbound: true,
            // A box that DOES serve shadowsocks-2022: the password is
            // already the colon-joined "<iPSK>:<uPSK>" the outbound
            // wants, both halves padded base64-std of 16 bytes, which is
            // what the method requires.
            ss_password: if serves_ss {
                "bW9jay1ib3gtaXBzay0xNg==:bW9jay11c2VyLXVwc2sxNg==".into()
            } else {
                String::new()
            },
            ss_method: if serves_ss {
                "2022-blake3-aes-128-gcm".into()
            } else {
                String::new()
            },
            // A box that DOES serve tuic. A relay whose profile left the
            // family off sends both of these empty, and the minter then
            // refuses the route — see the field docs.
            tuic_uuid: "33333333-3333-3333-3333-333333333333".into(),
            tuic_password: "mocktuicpassword000000".into(),
            // A box that serves anytls. The password is opaque to the
            // protocol (hashed into the session key), so any non-empty
            // string is a faithful mock; empty would mean "this relay
            // does not serve the family".
            anytls_password: "mockanytlspassword0000".into(),
        }
    }
}

impl CliRunner for MockRunner {
    fn helper_identity(&self) -> String {
        self.helper_identity.lock().unwrap().clone()
    }

    fn run_addon(
        &self,
        req: AddonCliRequest<'_>,
        _on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<Zeroizing<Vec<u8>>> {
        self.addon_calls.lock().unwrap().push(req.args.clone());
        let mut reply = self.addon_reply.lock().unwrap();
        match reply.as_mut() {
            Some(f) => f(&req.args, req.stdin).map(Zeroizing::new),
            None => Err(BridgeError::SubprocessFailed {
                rc: 2,
                stderr: format!(
                    "unknown subcommand {:?}\n",
                    req.args.first().map(String::as_str).unwrap_or("")
                ),
            }),
        }
    }

    fn run_list_servers(&self, _provider: &str, _token: &str) -> Result<Vec<ExistingServer>> {
        *self.list_servers_calls.lock().unwrap() += 1;
        match self.list_servers_result.lock().unwrap().clone() {
            None => Ok(vec![]),
            Some(Ok(v)) => Ok(v),
            Some(Err(stderr)) => Err(BridgeError::SubprocessFailed { rc: 1, stderr }),
        }
    }

    fn run_list_server_types(
        &self,
        provider: &str,
        region: &str,
        token: &str,
    ) -> Result<Vec<ServerTypeOption>> {
        self.list_server_type_calls.lock().unwrap().push((
            provider.to_string(),
            region.to_string(),
            token.to_string(),
        ));
        if let Some(e) = self.list_server_types_error.lock().unwrap().as_ref() {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: e.clone(),
            });
        }
        if let Some(c) = self.server_type_catalogue.lock().unwrap().as_ref() {
            return Ok(c.clone());
        }
        Ok(vec![
            ServerTypeOption {
                id: "cax11".into(),
                description: "CAX11".into(),
                cpus: 2,
                memory_gb: 4.0,
                disk_gb: 40,
                monthly_eur: 3.79,
                hourly_eur: 0.006,
                location: "fsn1".into(),
                arch: "arm".into(),
                currency: "EUR".into(),
            },
            ServerTypeOption {
                id: "cx22".into(),
                description: "CX22".into(),
                cpus: 2,
                memory_gb: 4.0,
                disk_gb: 40,
                monthly_eur: 4.59,
                hourly_eur: 0.007,
                location: "fsn1".into(),
                arch: "x86".into(),
                currency: "EUR".into(),
            },
        ])
    }

    fn run_account_audit(
        &self,
        provider: &str,
        token: &str,
        record_files: &[PathBuf],
        with_servers: bool,
    ) -> Result<AccountAuditReport> {
        *self.account_audit_calls.lock().unwrap() += 1;
        self.account_audit_with_servers.lock().unwrap().push(with_servers);
        self.account_audit_record_calls.lock().unwrap().push((
            provider.to_string(),
            token.to_string(),
            record_files
                .iter()
                .map(|p| std::fs::read_to_string(p).unwrap_or_default())
                .collect(),
        ));
        if let Some((rc, stderr)) = self.account_audit_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        if let Some(r) = self.account_audit_by_provider.lock().unwrap().get(provider) {
            return Ok(r.clone());
        }
        if let Some(r) = self.account_audit_result.lock().unwrap().as_ref() {
            return Ok(r.clone());
        }
        Ok(AccountAuditReport {
            provider: provider.to_string(),
            server_list_complete: true,
            servers_listed: with_servers,
            leftovers_complete: with_servers,
            pricing_complete: with_servers,
            currency: if provider == "vultr" { "USD" } else { "EUR" }.into(),
            ..Default::default()
        })
    }

    fn run_account_delete_server(
        &self,
        args: AccountDeleteServerArgs<'_>,
    ) -> Result<AccountReclaimReport> {
        self.account_delete_server_calls.lock().unwrap().push(MockDeleteServerCall {
            provider: args.provider.to_string(),
            token: args.token.to_string(),
            records: args
                .record_files
                .iter()
                .map(|p| std::fs::read_to_string(p).unwrap_or_default())
                .collect(),
            server_id: args.server_id.to_string(),
            expect_name: args.expect_name.to_string(),
            expect_created: args.expect_created_rfc3339.to_string(),
            expect_ipv4: args.expect_ipv4.map(str::to_string),
            claim_server_ids: args.claim_server_ids.to_vec(),
            claim_ips: args.claim_ips.to_vec(),
        });
        match self.account_delete_server_result.lock().unwrap().clone() {
            Some(Ok(r)) => Ok(r),
            Some(Err((rc, stderr))) => Err(BridgeError::SubprocessFailed { rc, stderr }),
            None => Ok(AccountReclaimReport {
                provider: args.provider.to_string(),
                outcomes: vec![ReclaimOutcomeRow {
                    kind: "server".into(),
                    id: args.server_id.to_string(),
                    name: args.expect_name.to_string(),
                    deleted: true,
                    code: "deleted".into(),
                    ..Default::default()
                }],
                warnings: vec![],
            }),
        }
    }

    fn run_account_reclaim(&self, args: AccountReclaimArgs<'_>) -> Result<AccountReclaimReport> {
        self.account_reclaim_calls.lock().unwrap().push(MockReclaimCall {
            provider: args.provider.to_string(),
            token: args.token.to_string(),
            records: args
                .record_files
                .iter()
                .map(|p| std::fs::read_to_string(p).unwrap_or_default())
                .collect(),
            only: args.only.to_vec(),
            include_unclaimed_servers: args.include_unclaimed_servers,
        });
        if let Some(r) = self.account_reclaim_result.lock().unwrap().clone() {
            return Ok(r);
        }
        Ok(AccountReclaimReport {
            provider: args.provider.to_string(),
            outcomes: args
                .only
                .iter()
                .map(|r| ReclaimOutcomeRow {
                    kind: r.kind.clone(),
                    id: r.id.clone(),
                    deleted: true,
                    code: if r.kind == "floating-ip" { "released" } else { "deleted" }.into(),
                    ..Default::default()
                })
                .collect(),
            warnings: vec![],
        })
    }

    fn run_users_renew(
        &self,
        args: UsersRenewArgs<'_>,
        _priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<UsersRenewResult> {
        self.users_renew_calls.lock().unwrap().push(MockRenewCall {
            ensure: args.ensure.to_vec(),
            replace: args.replace.to_vec(),
            revoke: args.revoke.to_vec(),
        });
        if let Some((rc, stderr)) = self.users_renew_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        let before: Vec<String> = self.box_users.lock().unwrap().iter().cloned().collect();
        let mut results = Vec::new();
        let fails = self.renew_fail_names.lock().unwrap().clone();
        let mut ops: Vec<(&str, &String)> = Vec::new();
        ops.extend(args.ensure.iter().map(|n| ("ensure", n)));
        ops.extend(args.replace.iter().map(|n| ("replace", n)));
        ops.extend(args.revoke.iter().map(|n| ("revoke", n)));
        for (op, name) in ops {
            on_progress(ProgressEvent {
                step: "renew_user".into(),
                message: String::new(),
                ts: String::new(),
                extra: serde_json::json!({"name": name, "status": "working"})
                    .as_object()
                    .cloned()
                    .unwrap_or_default(),
            });
            if let Some(code) = fails.get(name) {
                results.push(RenewResultRow {
                    name: name.clone(),
                    action: String::new(),
                    ok: false,
                    error_code: code.clone(),
                    error: format!("mock failure for {name}"),
                    creds: None,
                });
                continue;
            }
            let present = self.box_users.lock().unwrap().contains(name);
            let provision = |me: &Self| {
                me.box_users.lock().unwrap().insert(name.clone());
                me.renew_box_writes.lock().unwrap().push(format!("provision {name}"));
                RenewResultRow {
                    name: name.clone(),
                    action: "provisioned".into(),
                    ok: true,
                    creds: Some(me.mock_creds(name)),
                    ..Default::default()
                }
            };
            let row = match (op, present) {
                ("ensure", true) => RenewResultRow {
                    name: name.clone(),
                    action: "kept".into(),
                    ok: true,
                    ..Default::default()
                },
                ("ensure", false) | ("replace", false) => provision(self),
                ("replace", true) => {
                    self.renew_box_writes.lock().unwrap().push(format!("revoke {name}"));
                    provision(self)
                }
                ("revoke", true) => {
                    self.box_users.lock().unwrap().remove(name);
                    self.renew_box_writes.lock().unwrap().push(format!("revoke {name}"));
                    RenewResultRow {
                        name: name.clone(),
                        action: "revoked".into(),
                        ok: true,
                        ..Default::default()
                    }
                }
                _ => RenewResultRow {
                    name: name.clone(),
                    action: "absent".into(),
                    ok: true,
                    ..Default::default()
                },
            };
            results.push(row);
        }
        Ok(UsersRenewResult {
            users_before: before,
            results,
        })
    }

    fn run_relay_health(
        &self,
        args: RelayHealthArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<RelayHealthReport> {
        let hook = self.relay_health_hook.lock().unwrap().take();
        if let Some(hook) = hook {
            hook();
        }
        self.relay_health_calls
            .lock()
            .unwrap()
            .push(args.token.is_some());
        self.relay_health_standby_calls
            .lock()
            .unwrap()
            .push(args.probe_standby);
        if let Some((rc, stderr)) = self.relay_health_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        if let Some(r) = self.relay_health_result.lock().unwrap().clone() {
            return Ok(r);
        }
        let users: Vec<String> = self.box_users.lock().unwrap().iter().cloned().collect();
        let identity: serde_json::Value =
            serde_json::from_str(&self.relay.lock().unwrap().identity_json()).unwrap_or_default();
        Ok(RelayHealthReport {
            v: 1,
            checked_at: "2026-11-19T10:00:00Z".into(),
            server: HealthServerLeg {
                state: if args.token.is_some() { "running" } else { "not_checked" }.into(),
                error: String::new(),
            },
            management: HealthManagementLeg {
                state: "answers".into(),
                error: String::new(),
                identity: Some(identity),
                users: Some(users),
                ..Default::default()
            },
            ways: vec![HealthWayLeg {
                family: "vless-reality".into(),
                port: 443,
                udp: false,
                state: "answers".into(),
                error: String::new(),
            }],
            limits: vec!["inside_country_unknown".into()],
            // A helper of this release on a relay-v1.6.0 relay: no
            // `cert` (no pinned way in this report), the release older
            // than nothing.
            ..Default::default()
        })
    }

    fn run_pricing(
        &self,
        provider: &str,
        region: &str,
        server_type: &str,
        token: &str,
    ) -> Result<Pricing> {
        *self.last_call.lock().unwrap() = Some(MockCall {
            provider: provider.to_string(),
            region: region.to_string(),
            server_type: server_type.to_string(),
            token: token.to_string(),
        });
        Ok(self.fixture.clone())
    }

    fn run_provision(
        &self,
        args: ProvisionArgs<'_>,
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<String> {
        *self.provision_calls.lock().unwrap() += 1;
        self.rebuild_steps.lock().unwrap().push(format!("provision {}", args.region));
        self.provision_journal_paths
            .lock()
            .unwrap()
            .push(args.journal_path.map(|p| p.to_path_buf()));
        self.provision_cancel_files
            .lock()
            .unwrap()
            .push((args.cancel_file.map(|p| p.to_path_buf()), args.cancel_file.is_some_and(|p| p.exists())));
        self.provision_existing_ids
            .lock()
            .unwrap()
            .push(args.existing_server_id.to_string());
        self.provision_journal_seen
            .lock()
            .unwrap()
            .push(args.journal_path.and_then(|j| std::fs::read_to_string(j).ok()).unwrap_or_default());
        if let (Some(j), Some(text)) = (args.journal_path, self.provision_journal_text.lock().unwrap().clone()) {
            let _ = std::fs::write(j, text);
        }
        if let Some((rc, stderr)) = self.provision_fail.lock().unwrap().clone() {
            for ev in self.provision_fail_events.lock().unwrap().iter() {
                on_progress(ev.clone());
            }
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        if let Some(e) = self.provision_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr: e });
        }
        self.provision_cover_snis
            .lock()
            .unwrap()
            .push(args.cover_sni.to_string());
        self.provision_targets
            .lock()
            .unwrap()
            .push((args.provider.to_string(), args.region.to_string()));
        self.provision_tokens
            .lock()
            .unwrap()
            .push(args.token.to_string());
        self.provision_server_types
            .lock()
            .unwrap()
            .push(args.server_type.to_string());
        self.provision_profiles.lock().unwrap().push((
            args.toolbox_profile.to_string(),
            args.families.iter().map(|f| f.to_string()).collect(),
        ));
        on_progress(ProgressEvent {
            step: "provision_start".into(),
            message: "starting".into(),
            ts: String::new(),
            extra: Default::default(),
        });
        on_progress(ProgressEvent {
            step: "provision_done".into(),
            message: "done".into(),
            ts: String::new(),
            extra: Default::default(),
        });
        let json = self
            .provision_record_json
            .lock()
            .unwrap()
            .clone()
            .unwrap_or_else(|| {
                r#"{"provider":"hetzner","server_id":"mock-1","region":"fsn1","server_type":"cx22","public_ip":"5.75.0.1","candidates":[]}"#.to_string()
            });
        Ok(json)
    }

    fn run_cdn_provision(&self, _args: CdnProvisionArgs<'_>) -> Result<CdnFrontResult> {
        if let Some(res) = self.cdn_front_result.lock().unwrap().clone() {
            return Ok(res);
        }
        Ok(CdnFrontResult {
            hostname: "momsroute.example.com".into(),
            zone_id: "zone-example".into(),
            public_path: "/r/mock".into(),
            origin_path: "/ws".into(),
            worker_route_id: "route-example".into(),
            firewall_id: "fw-example".into(),
            origin_ca_fingerprint: "a".repeat(64),
            origin_ca_cert_path: "/tmp/origin_ca.pem".into(),
            origin_ca_priv_path: "/tmp/origin_ca.key".into(),
            aop_client_cert_path: "/tmp/aop_client.pem".into(),
            aop_enabled: true,
        })
    }

    fn run_cdn_rotate_path(&self, args: CdnRotatePathArgs<'_>) -> Result<CdnRotateResult> {
        self.cdn_rotate_path_calls
            .lock()
            .unwrap()
            .push(MockCdnRotatePathCall {
                front_id: args.front_id,
                hostname: args.hostname.to_string(),
                new_public_path: args.new_public_path.to_string(),
            });
        Ok(CdnRotateResult {
            hostname: args.hostname.to_string(),
            zone_id: args.zone_id.to_string(),
            public_path: args.new_public_path.to_string(),
            worker_route_id: format!("route-{}-rotated", args.zone_id),
            ..Default::default()
        })
    }

    fn run_cdn_rotate_hostname(&self, args: CdnRotateHostnameArgs<'_>) -> Result<CdnRotateResult> {
        self.cdn_rotate_hostname_calls
            .lock()
            .unwrap()
            .push(MockCdnRotateHostnameCall {
                front_id: args.front_id,
                old_hostname: args.old_hostname.to_string(),
                new_hostname: args.new_hostname.to_string(),
            });
        Ok(CdnRotateResult {
            hostname: args.new_hostname.to_string(),
            zone_id: format!("zone-{}", args.new_hostname),
            public_path: args.public_path.to_string(),
            worker_route_id: format!("route-{}-rebound", args.new_hostname),
            origin_ipv4: args.origin_ipv4.to_string(),
            origin_ipv6: args.origin_ipv6.to_string(),
        })
    }

    fn run_cdn_rotate_origin(&self, args: CdnRotateOriginArgs<'_>) -> Result<CdnRotateResult> {
        self.cdn_rotate_origin_calls
            .lock()
            .unwrap()
            .push(MockCdnRotateOriginCall {
                front_id: args.front_id,
                hostname: args.hostname.to_string(),
                new_origin_ipv4: args.new_origin_ipv4.to_string(),
                new_origin_ipv6: args.new_origin_ipv6.to_string(),
            });
        Ok(CdnRotateResult {
            hostname: args.hostname.to_string(),
            zone_id: args.zone_id.to_string(),
            origin_ipv4: args.new_origin_ipv4.to_string(),
            origin_ipv6: args.new_origin_ipv6.to_string(),
            ..Default::default()
        })
    }

    fn run_publish_freshness(
        &self,
        args: PublishFreshnessArgs<'_>,
    ) -> Result<PublishFreshnessResult> {
        self.publish_freshness_calls
            .lock()
            .unwrap()
            .push(MockPublishFreshnessCall {
                relay_pack_id: args.relay_pack_id.to_string(),
                current_bundle_sha256: args.current_bundle_sha256.to_string(),
                current_signed_url: args.current_signed_url.to_string(),
                used_subkey: args.subkey_priv_path.is_some(),
                mirrors: args.mirrors.to_vec(),
                uploaded: args.upload.has_any(),
                appsscript_url: args.upload.appsscript_url.clone(),
                appsscript_key_staged: args
                    .upload
                    .appsscript_write_key_file
                    .as_ref()
                    .is_some_and(|p| p.exists()),
                appsscript_pack: args.upload.appsscript_pack_file.clone(),
                supersedes: args.supersedes.to_vec(),
                sequence: args.sequence,
                min_sequence: args.min_sequence,
            });
        if let Some((rc, stderr)) = self.publish_freshness_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        // The mock reports every advertised mirror as accepted. Tests
        // that need a partial failure override `publish_freshness_fail`
        // — the default has to be "it worked", or every unrelated
        // rotation test would trip the fewer-than-MinMirrors guard.
        let published = args
            .mirrors
            .iter()
            .map(|m| {
                let (provider, url) = m.split_once('=').unwrap_or((m.as_str(), ""));
                let ok = !self
                    .publish_freshness_fail
                    .lock()
                    .unwrap()
                    .iter()
                    .any(|p| p == provider);
                let (sent, answered) = if ok {
                    (None, None)
                } else {
                    *self.publish_freshness_fail_stage.lock().unwrap()
                };
                let pack_inside = if provider == "appsscript" {
                    self.publish_freshness_google_inside
                        .lock()
                        .unwrap()
                        .unwrap_or(Some(args.upload.appsscript_pack_file.is_some()))
                } else {
                    None
                };
                PublishedMirror {
                    provider: provider.to_string(),
                    url: url.to_string(),
                    ok,
                    error: String::new(),
                    sent,
                    answered,
                    pack_inside,
                }
            })
            .collect::<Vec<_>>();
        Ok(PublishFreshnessResult {
            signed_doc_b64: "MOCK_BASE64".into(),
            signed_doc_path: args
                .out_file
                .map(|p| p.to_string_lossy().to_string())
                .unwrap_or_default(),
            relay_pack_id: args.relay_pack_id.to_string(),
            current_bundle_sha256: args.current_bundle_sha256.to_string(),
            published_url: published
                .iter()
                .find(|p| p.ok)
                .map(|p| p.url.clone())
                .unwrap_or_default(),
            sequence: if args.sequence != 0 {
                args.sequence
            } else {
                args.now_unix.max(0) as u64
            },
            not_after: String::new(),
            published,
        })
    }

    fn run_reprovision(&self, args: ReprovisionArgs<'_>) -> Result<String> {
        self.reprovision_tokens
            .lock()
            .unwrap()
            .push(args.token.to_string());
        if let Some((rc, stderr)) = self.reprovision_fail.lock().unwrap().clone() {
            return Err(mock_exit(rc, stderr));
        }
        let sid = std::fs::read(args.record_path)
            .ok()
            .and_then(|b| serde_json::from_slice::<serde_json::Value>(&b).ok())
            .and_then(|v| v.get("server_id").and_then(|x| x.as_str()).map(str::to_string))
            .unwrap_or_default();
        self.rebuild_steps.lock().unwrap().push(format!("reprovision {sid}"));
        self.reprovision_calls
            .lock()
            .unwrap()
            .push(MockReprovisionCall {
                regen_credentials: args.regen_credentials,
                new_sni: args.new_sni.map(|s| s.to_string()),
                new_ws_path: args.new_ws_path.map(|s| s.to_string()),
                new_toolbox_profile: args.new_toolbox_profile.map(|s| s.to_string()),
            });
        let mut v: serde_json::Value = serde_json::from_slice(&std::fs::read(args.record_path)?)?;
        v["last_reprovisioned_at"] = serde_json::Value::String("2026-05-03T00:00:00Z".to_string());
        // Mirror the real adapter: Reprovision sets rec.CoverSNI to
        // provider.NextCoverSNI(rec, opts.NewSNI, now) — the requested
        // host when one was named, otherwise a fresh pool host that
        // excludes the current one. The whole point of L2 is that this
        // value then survives the `provision` that rebuilds the box.
        v["cover_sni"] = serde_json::Value::String(
            args.new_sni.unwrap_or("mirror.rotated.test").to_string(),
        );
        let body = serde_json::to_string(&v)?;
        std::fs::write(args.record_path, body.as_bytes())?;
        Ok(body)
    }

    /// Mirrors the FIXED hetzner adapter, not the broken one.
    ///
    /// `assign-fip` moves every copy of the dialled address — the
    /// record's public_ip AND each candidate's public_ip:* tag — and
    /// exits non-zero if it did not (rotation.CheckAddressMoved). A
    /// mock that only stamped floating_ip_id, which is what this used
    /// to do, models the pre-Step-9 bug and would let a test assert
    /// that a no-op rotation "succeeded".
    ///
    /// An empty fip_id means "reserve one", which the real CLI does and
    /// which the UI must be able to reach.
    fn run_assign_fip(&self, args: AssignFipArgs<'_>, priv_key: &[u8]) -> Result<String> {
        // Mirror the CLI's own precondition: it refuses (exit 2) before
        // reserving anything when either half of the signing material
        // is missing, because an address attached to a box that was
        // never told to configure it is one nothing answers on.
        if args.helper_ip.trim().is_empty() || priv_key.is_empty() {
            return Err(BridgeError::SubprocessFailed {
                rc: 2,
                stderr: "assign-fip: attaching a floating IP is only half the swap — pass --priv-key and --helper-ip"
                    .into(),
            });
        }
        if let Some((rc, stderr)) = self.assign_fip_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        self.assign_fip_calls
            .lock()
            .unwrap()
            .push(MockAssignFipCall {
                fip_id: args.fip_id.to_string(),
                helper_ip: args.helper_ip.to_string(),
                priv_key_len: priv_key.len(),
            });
        let mut v: serde_json::Value = serde_json::from_slice(&std::fs::read(args.record_path)?)?;
        let prior_ip = v["public_ip"].as_str().unwrap_or_default().to_string();
        let assigned = if args.fip_id.is_empty() {
            "fip-reserved-by-cli".to_string()
        } else {
            args.fip_id.to_string()
        };
        // The real CLI refuses when the swap did not move the address —
        // re-attaching the address the relay is already on is the
        // default a pre-filled UI field used to produce.
        if v["floating_ip_id"].as_str().unwrap_or_default() == assigned && !prior_ip.is_empty() {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: "assign-fip: rotation: L3 completed without moving the record's dialled address".into(),
            });
        }
        let new_ip = format!("198.51.100.{}", (assigned.len() % 200) + 1);
        v["floating_ip_id"] = serde_json::Value::String(assigned);
        v["public_ip"] = serde_json::Value::String(new_ip.clone());
        if let Some(cands) = v["candidates"].as_array_mut() {
            for c in cands {
                if let Some(tags) = c["public_risk_tags"].as_array_mut() {
                    for t in tags.iter_mut() {
                        if t.as_str().unwrap_or_default().starts_with("public_ip:") {
                            *t = serde_json::Value::String(format!("public_ip:{new_ip}"));
                        }
                    }
                }
            }
        }
        let body = serde_json::to_string(&v)?;
        std::fs::write(args.record_path, body.as_bytes())?;
        Ok(body)
    }

    fn run_release_fip(
        &self,
        args: ReleaseFipArgs<'_>,
        priv_key: &[u8],
    ) -> Result<ReleaseFipOutcome> {
        // Same precondition as the real verb: without the signing
        // material it can only proceed by skipping the unbind, which
        // hands a live box's address back to the provider pool.
        if args.helper_ip.trim().is_empty() || priv_key.is_empty() {
            return Err(BridgeError::SubprocessFailed {
                rc: 2,
                stderr: "floating-ip release: pass --priv-key and --helper-ip, or --skip-unbind".into(),
            });
        }
        // The real verb refuses when it cannot resolve the address it
        // is releasing to something the box understands, because
        // releasing an address a live relay still holds hands another
        // customer an address this box answers on. The mock has to
        // refuse on the same condition or the rotation test would pass
        // over the seam it exists to hold down.
        if args.fip_address.trim().is_empty() {
            return Err(BridgeError::SubprocessFailed {
                rc: 2,
                stderr: "floating-ip release: pass --fip-address <addr> (a rotation releasing the PRIOR address knows it), \
                         or --skip-unbind if that relay no longer exists"
                    .into(),
            });
        }
        self.release_fip_calls
            .lock()
            .unwrap()
            .push(format!("{} {}", args.fip_id, args.fip_address));
        if let Some((rc, stderr)) = self.release_fip_fail.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        if let Some(stderr) = self.release_fip_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr });
        }
        if let Some(rec) = self.release_fip_record.lock().unwrap().clone() {
            std::fs::write(args.record_path, rec.as_bytes())?;
        }
        Ok(ReleaseFipOutcome {
            record_json: std::fs::read_to_string(args.record_path).unwrap_or_default(),
            warnings: self.release_fip_warnings.lock().unwrap().clone(),
        })
    }

    fn run_decommission(&self, args: DecommissionArgs<'_>) -> Result<DecommissionResult> {
        // Record the call BEFORE the injected-failure check: a test
        // asserting "the cloud was asked first, and nothing local was
        // touched after it refused" needs the evidence that the ask
        // happened even on the failing path.
        self.decommission_calls
            .lock()
            .unwrap()
            .push(MockDecommissionCall {
                record_path: args.record_path.to_path_buf(),
                record_json: std::fs::read_to_string(args.record_path).unwrap_or_default(),
                token: args.token.to_string(),
                release_addresses: args.release_addresses,
            });
        if let Some(stderr) = self.decommission_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr });
        }
        if let Some((rc, stderr)) = self.decommission_fail.lock().unwrap().clone() {
            return Err(match mock_exit(rc, stderr) {
                BridgeError::ServerReused { server_id, .. } => BridgeError::ServerReused {
                    server_id,
                    addresses: self.decommission_reused_addresses.lock().unwrap().clone(),
                },
                e => e,
            });
        }
        if let Some(res) = self.decommission_result.lock().unwrap().clone() {
            return Ok(res);
        }
        Ok(DecommissionResult {
            server_deleted: true,
            ssh_key_deleted: true,
            firewall_deleted: true,
            ..Default::default()
        })
    }

    fn run_release_address(&self, args: ReleaseAddressArgs<'_>) -> Result<AddressOutcome> {
        self.release_address_calls.lock().unwrap().push((
            std::fs::read_to_string(args.record_path).unwrap_or_default(),
            args.token.to_string(),
            args.address.to_string(),
        ));
        if let Some((rc, stderr)) = self.release_address_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        Ok(self
            .release_address_results
            .lock()
            .unwrap()
            .get(args.address)
            .cloned()
            .unwrap_or(AddressOutcome {
                id: args.address.to_string(),
                released: true,
                code: "released".into(),
                ..Default::default()
            }))
    }

    fn run_bind_and_sign(
        &self,
        args: BindAndSignArgs<'_>,
        priv_key: &[u8],
        on_progress: &mut dyn FnMut(ProgressEvent),
    ) -> Result<BindResult> {
        let hook = self.bind_hook.lock().unwrap().take();
        if let Some(hook) = hook {
            hook();
        }
        *self.last_priv_key.lock().unwrap() = Some(priv_key.to_vec());
        *self.last_subkey_cert_path.lock().unwrap() =
            args.subkey_cert_path.map(|p| p.to_path_buf());
        if let Some(stderr) = self.bind_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr });
        }
        self.bind_phases
            .lock()
            .unwrap()
            .push(args.phase.to_string());
        self.bind_freshness_mirrors
            .lock()
            .unwrap()
            .push(args.freshness_mirrors.to_vec());
        self.bind_report_to
            .lock()
            .unwrap()
            .push(args.report_to.map(str::to_string));
        // What a real signer works from: the record, completed and
        // outranked by the relay's own identity when one is passed.
        let record_json = std::fs::read_to_string(args.operator_record_path).unwrap_or_default();
        let relay_identity_json = args
            .relay_identity_path
            .and_then(|p| std::fs::read_to_string(p).ok());
        self.bind_calls.lock().unwrap().push(MockBindCall {
            record_json: record_json.clone(),
            relay_identity_json: relay_identity_json.clone(),
            publisher_name: args.publisher_name.to_string(),
            expiry_days: args.expiry_days,
            hello_name: args.hello_name.map(str::to_string),
            field_test_gate: args
                .field_test_gate_path
                .and_then(|p| std::fs::read_to_string(p).ok()),
        });
        // The digest a written pack is reported with is the digest of
        // its bytes, as the real signer's is: the event checks the file
        // against it (`freshness::check_signed_pack`).
        let mut written_sha: Option<String> = None;
        if *self.bind_writes_pack.lock().unwrap() {
            let name = if args.publisher_name.is_empty() {
                SIGNER_DEFAULT_PUBLISHER_NAME
            } else {
                args.publisher_name
            };
            let bytes = mock_signed_pack_bytes(name);
            if std::fs::write(args.output_path, &bytes).is_ok() {
                use sha2::Digest;
                written_sha = Some(hex::encode(sha2::Sha256::digest(&bytes)));
            }
        }
        let rec: serde_json::Value =
            serde_json::from_str(&record_json).unwrap_or(serde_json::Value::Null);
        let id: serde_json::Value = relay_identity_json
            .as_deref()
            .and_then(|s| serde_json::from_str(s).ok())
            .unwrap_or(serde_json::Value::Null);
        let text = |v: &serde_json::Value, k: &str| -> String {
            v.get(k).and_then(|x| x.as_str()).unwrap_or("").to_string()
        };
        let prefer = |k: &str| -> String {
            let live = text(&id, k);
            if live.is_empty() {
                text(&rec, k)
            } else {
                live
            }
        };
        let reality = prefer("reality_public_key");
        let tls_pin = prefer("tls_cert_sha256");
        let ss_digest = text(&id, "ss_server_key_sha256");
        // THE F-005 REFUSAL, as the real signer makes it: with neither
        // a REALITY key nor a TLS pin nor a shadowsocks key, not one
        // route can be committed and the pack is not signed (exit 1).
        if reality.is_empty() && tls_pin.is_empty() && ss_digest.is_empty() {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: "bind-and-sign: relaypack: no route could be given a signed endpoint — \
                         the OperatorRecord carries neither the relay's REALITY public key nor its \
                         TLS key pin"
                    .into(),
            });
        }
        let record_families: Vec<String> = rec
            .get("candidates")
            .and_then(|c| c.as_array())
            .map(|a| {
                a.iter()
                    .filter_map(|c| c.get("family").and_then(|f| f.as_str()))
                    .map(|f| f.to_string())
                    .collect()
            })
            .unwrap_or_default();
        let mut families: Vec<String> = Vec::new();
        if !reality.is_empty() {
            families.push("vless-reality".into());
        }
        if !tls_pin.is_empty() {
            families.push("hysteria2".into());
        }
        if !ss_digest.is_empty() {
            families.push("shadowsocks".into());
        }
        families.sort();
        // A relay that serves shadowsocks and has no key for it yet:
        // that route is signed without an endpoint.
        let ss_expected = record_families.iter().any(|f| f == "shadowsocks")
            || id
                .get("pending_families")
                .and_then(|p| p.as_array())
                .map(|a| a.iter().any(|f| f.as_str() == Some("shadowsocks")))
                .unwrap_or(false);
        let uncommitted: Vec<String> = if ss_expected && ss_digest.is_empty() {
            vec!["shadowsocks".into()]
        } else {
            vec![]
        };
        let committed = CommittedIdentity {
            server: text(&rec, "public_ip"),
            cover_sni: if reality.is_empty() {
                String::new()
            } else {
                prefer("cover_sni")
            },
            reality_public_key: reality,
            tls_cert_sha256: tls_pin,
            ss_method: text(&id, "ss_method"),
            ss_server_key_sha256: ss_digest,
            families,
        };
        on_progress(ProgressEvent {
            step: "bind_done".into(),
            message: "signed".into(),
            ts: String::new(),
            extra: Default::default(),
        });
        if let Some(mut res) = self.bind_result.lock().unwrap().clone() {
            if let Some(sha) = &written_sha {
                res.sbp_sha256 = sha.clone();
            }
            // A canned result describes the pack's bytes; what the pack
            // COMMITS TO still follows from what it was signed from.
            if res.committed_identity.is_none() {
                res.committed_identity = Some(committed);
                res.uncommitted_families = uncommitted;
            }
            return Ok(res);
        }
        Ok(BindResult {
            sbp_path: "/tmp/mock.sbp".into(),
            sbp_sha256: written_sha.unwrap_or_else(|| "0".repeat(64)),
            relay_pack_id: "rp-mockmockmockmock".into(),
            fingerprint_hex: "f".repeat(64),
            fingerprint_en: "alpha bravo charlie delta".into(),
            fingerprint_fa: "یک دو سه چهار".into(),
            lint_warnings: vec![],
            shared_risk_edges: 0,
            uncommitted_families: uncommitted,
            committed_identity: Some(committed),
            identity_warnings: vec![],
        })
    }

    fn run_relay_identity(
        &self,
        _args: RelayIdentityArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<RelayIdentityFetch> {
        *self.relay_identity_calls.lock().unwrap() += 1;
        if let Some(msg) = self.relay_identity_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr: msg });
        }
        if *self.relay_identity_unsupported.lock().unwrap() {
            return Ok(RelayIdentityFetch::Unsupported);
        }
        Ok(RelayIdentityFetch::Stated(
            self.relay.lock().unwrap().identity_json(),
        ))
    }

    fn run_qr_fountain(
        &self,
        sbp_path: &Path,
        _block_size: u32,
        max_frames: u32,
        _seed: i64,
        on_frame: &mut dyn FnMut(FountainFrame) -> bool,
    ) -> Result<()> {
        *self.last_qr_fountain_path.lock().unwrap() = Some(sbp_path.to_path_buf());
        let n = if max_frames == 0 { 4 } else { max_frames };
        for i in 0..n {
            let frame = FountainFrame {
                i: i as i64,
                k: 4,
                frame_b64: "AAAA".into(),
            };
            if !on_frame(frame) {
                break;
            }
        }
        Ok(())
    }

    fn run_rotate_recommend(
        &self,
        _args: RotateRecommendArgs<'_>,
    ) -> Result<RotationRecommendation> {
        if let Some(r) = self.rotation_recommendation.lock().unwrap().clone() {
            return Ok(r);
        }
        // Default: L1 with low confidence (matches the Go default
        // for an empty Explanation).
        Ok(RotationRecommendation {
            level: "L1".into(),
            confidence: "low".into(),
            reason: "mock default".into(),
            reason_code: "no_evidence_at_all".into(),
            reason_detail: String::new(),
            est_wallclock: "~90s".into(),
            override_levels: vec!["L2".into(), "L3".into()],
            grounded: Default::default(),
            evidence: Default::default(),
            // Unprobed, like every recommendation the wizard can
            // currently obtain: nothing in this app calls
            // mgmt.CapabilitiesWithFW or passes --relay-capabilities, so
            // the Go recommender always answers "unknown" here.
            action: RotationAction {
                kind: "rotate-credentials".into(),
                cli_verb: "rotate-credentials".into(),
                scope: "recipient".into(),
                in_place: true,
                needs_recipient_name: true,
                availability: "unknown".into(),
                ..Default::default()
            },
        })
    }

    fn run_users_provision(
        &self,
        args: UsersProvisionArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<UserCredsResult> {
        self.users_provision_calls
            .lock()
            .unwrap()
            .push(args.name.to_string());
        if let Some(r) = self.users_provision_result.lock().unwrap().clone() {
            // The relay makes its shadowsocks key with its first
            // recipient; from then on its identity carries the digest.
            if let Some((server_key, _)) = r.ss_password.split_once(':') {
                self.relay.lock().unwrap().ss_server_key = server_key.to_string();
            }
            return Ok(r);
        }
        if self.relay_users.lock().unwrap().is_some() {
            return self.relay_users_provision(args.name);
        }
        Ok(self.mock_creds(args.name))
    }

    fn run_users_revoke(
        &self,
        args: UsersRevokeArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<UsersRevokeResult> {
        self.users_revoke_calls
            .lock()
            .unwrap()
            .push(args.name.to_string());
        if let Some(r) = self.users_revoke_result.lock().unwrap().clone() {
            return Ok(r);
        }
        if let Some(users) = self.relay_users.lock().unwrap().as_mut() {
            if users.remove(args.name).is_none() {
                return Err(BridgeError::SubprocessFailed {
                    rc: 1,
                    stderr: format!("users-revoke: 404: user {:?} not found", args.name),
                });
            }
        }
        Ok(UsersRevokeResult {
            revoked_at_unix: 1_700_000_001,
        })
    }

    fn run_rotate_credentials(
        &self,
        args: RotateCredentialsArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<RotateCredentialsResult> {
        self.rotate_credentials_calls
            .lock()
            .unwrap()
            .push(args.name.to_string());
        if let Some(r) = self.rotate_credentials_result.lock().unwrap().clone() {
            return Ok(r);
        }
        // The default mock is a CORRECT box: it echoes the name it was
        // asked for and returns per-user material. Tests that want the
        // old, unscoped box override `rotate_credentials_result`.
        Ok(RotateCredentialsResult {
            name: args.name.to_string(),
            vless_uuid: "11111111-1111-1111-1111-111111111111".into(),
            reality_short_id: "beefcafe".into(),
            hy2_password: "rotatedhy2password0000".into(),
            naive_password: "rotatednaivepassword00".into(),
            ws_path: format!("/{}/feedface", args.name),
            provisioned_at_unix: 1_700_000_000,
            reality_public_key: "bW9jay1yZWFsaXR5LXB1YmtleS1iYXNlNjQtMzJi".into(),
            tls_cert_sha256: "bW9jay10bHMtc3BraS1zaGEyNTYtcGluLWJhc2U2".into(),
            tls_cert_pem: "-----BEGIN CERTIFICATE-----\nMOCK\n-----END CERTIFICATE-----\n".into(),
            cover_sni: "ftp.plusline.net".into(),
            mux_inbound: true,
            // Rotation replaces the recipient's uPSK only; the box iPSK
            // (the first half) is the same string the provision mock
            // returns, because re-minting it would break every other
            // recipient's shadowsocks route.
            ss_password: "bW9jay1ib3gtaXBzay0xNg==:cm90LXVzZXItdXBzay0xNg==".into(),
            ss_method: "2022-blake3-aes-128-gcm".into(),
            // Both halves move on a rotation: tuic authenticates on the
            // pair, so leaving the uuid behind keeps half a leaked
            // credential live.
            tuic_uuid: "22222222-2222-2222-2222-222222222222".into(),
            tuic_password: "rotatedtuicpassword000".into(),
            // A fresh anytls password, distinct from the provision mock:
            // the box replaces the row and echoes what it stored.
            anytls_password: "rotatedanytlspassword0".into(),
            rotated_at_unix: 1_700_000_600,
            generated_at_unix: 1_700_000_600,
            updated_inbounds: vec![
                "vless-reality".into(),
                "vless-ws".into(),
                "hy2".into(),
                "naive".into(),
            ],
            box_keys_rotated: false,
            warnings: vec![],
        })
    }

    fn run_rotate_tls(
        &self,
        args: RotateTlsArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<RotateTlsResult> {
        *self.rotate_tls_calls.lock().unwrap() += 1;
        let canned = self.rotate_tls_result.lock().unwrap().clone();
        let res = canned.unwrap_or(RotateTlsResult {
            applied_at_unix: 1_700_000_700,
            cover_sni: "mirror.hetzner.com".into(),
            previous_cover_sni: "ftp.plusline.net".into(),
            applied_sni: "mirror.hetzner.com".into(),
            applied_handshake: "mirror.hetzner.com:443".into(),
            ws_path: String::new(),
            record_written: args.record_path.to_string_lossy().to_string(),
            warnings: vec![],
            next_step: String::new(),
        });
        // The relay itself moved: its identity names the new cover host
        // from here on.
        if !res.cover_sni.is_empty() && self.rotate_tls_err.lock().unwrap().is_none() {
            self.relay.lock().unwrap().cover_sni = res.cover_sni.clone();
        }
        // The real CLI REWRITES --record-file in place with the updated
        // OperatorRecord and does not put it on stdout. Callers read that
        // file back, so the mock has to move it too or the read-back path
        // goes untested.
        if !res.cover_sni.is_empty() {
            if let Ok(body) = std::fs::read_to_string(args.record_path) {
                if let Ok(mut v) = serde_json::from_str::<serde_json::Value>(&body) {
                    if let Some(obj) = v.as_object_mut() {
                        obj.insert(
                            "cover_sni".into(),
                            serde_json::Value::String(res.cover_sni.clone()),
                        );
                        if let Ok(s) = serde_json::to_string(&v) {
                            let _ = std::fs::write(args.record_path, s);
                        }
                    }
                }
            }
        }
        // Ordering matters: the record has already been rewritten above,
        // exactly as the CLI does before a non-zero exit.
        if let Some(msg) = self.rotate_tls_err.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: msg,
            });
        }
        Ok(res)
    }

    fn run_users_list(
        &self,
        _args: UsersListArgs<'_>,
        _priv_key: &[u8],
    ) -> Result<Vec<UserMetaResult>> {
        *self.users_list_calls.lock().unwrap() += 1;
        if let Some((rc, stderr)) = self.users_list_error.lock().unwrap().clone() {
            return Err(BridgeError::SubprocessFailed { rc, stderr });
        }
        if let Some(r) = self.users_list_result.lock().unwrap().clone() {
            return Ok(r);
        }
        // The same box `users-renew` and `relay-health` see.
        Ok(self
            .box_users
            .lock()
            .unwrap()
            .iter()
            .map(|n| UserMetaResult {
                name: n.clone(),
                provisioned_at_unix: 0,
            })
            .collect())
    }

    fn run_users_pack_sbpx(&self, args: UsersPackSbpxArgs<'_>) -> Result<UsersPackSbpxResult> {
        // Record the call so tests can assert. Synthesise a
        // believable .sbpx file by prepending the magic to the
        // input bytes (NOT real encryption — tests don't need it).
        self.users_pack_sbpx_calls.lock().unwrap().push(MockPackSbpxCall {
            in_sbp_path: args.in_sbp_path.to_path_buf(),
            recipient_pub_hex: args.recipient_pub_hex.to_string(),
            out_sbpx_path: args.out_sbpx_path.to_path_buf(),
            server: args.server.map(str::to_string),
        });
        if let Some(msg) = self.pack_sbpx_error.lock().unwrap().take() {
            return Err(BridgeError::SubprocessFailed { rc: 1, stderr: msg });
        }
        let in_bytes = std::fs::read(args.in_sbp_path).unwrap_or_default();
        let mut out = Vec::with_capacity(in_bytes.len() + 6);
        out.extend_from_slice(&[b'D', b'S', b'B', b'P', 0x00, 0x01]);
        out.extend_from_slice(&in_bytes);
        std::fs::write(args.out_sbpx_path, &out).ok();
        // Like the real helper: the file carries the secret the creds
        // JSON offered.
        let creds = args
            .creds_file_path
            .and_then(|p| std::fs::read(p).ok())
            .and_then(|b| serde_json::from_slice::<serde_json::Value>(&b).ok());
        let update_secret = creds
            .as_ref()
            .map(|v| v.get("update_secret").and_then(|s| s.as_str()).is_some())
            .unwrap_or(false);
        // Like the real helper: the member only beside a person's
        // update secret. Kept so tests can read what the file carries.
        let member = creds
            .as_ref()
            .and_then(|v| v.get("field_test"))
            .filter(|m| !m.is_null())
            .cloned();
        if member.is_some() && !update_secret {
            return Err(BridgeError::SubprocessFailed {
                rc: 2,
                stderr: "users-pack-sbpx: field_test needs a person's update_secret in the same creds\n".into(),
            });
        }
        let field_test = member.is_some();
        self.pack_sbpx_field_test
            .lock()
            .unwrap()
            .push(member.map(|m| m.to_string()));
        Ok(UsersPackSbpxResult {
            sbpx_path: args.out_sbpx_path.to_string_lossy().to_string(),
            plaintext_size: in_bytes.len() as i64,
            sbpx_size: out.len() as i64,
            update_secret,
            field_test,
        })
    }
    fn run_users_pack_sbp(&self, args: UsersPackSbpArgs<'_>) -> Result<UsersPackSbpResult> {
        // Mock: copy input to output (the real rewrite is exercised by the
        // Go CLI tests), and report a believable result.
        let in_bytes = std::fs::read(args.in_sbp_path).unwrap_or_default();
        std::fs::write(args.out_sbp_path, &in_bytes).ok();
        Ok(UsersPackSbpResult {
            sbp_path: args.out_sbp_path.to_string_lossy().to_string(),
            sbp_size: in_bytes.len() as i64,
            shared: true,
            ..Default::default()
        })
    }

    fn run_users_unpack_sbpx(
        &self,
        args: UsersUnpackSbpxArgs<'_>,
        _priv_key_hex: &str,
    ) -> Result<UsersUnpackSbpxResult> {
        // Strip the magic prefix and write the rest to out_path so
        // unit tests can drive the recipient lane end-to-end with
        // synthetic envelopes produced by run_users_pack_sbpx.
        let cipher = std::fs::read(args.in_sbpx_path).unwrap_or_default();
        let plaintext = if cipher.len() >= 6 && &cipher[..6] == b"DSBP\x00\x01" {
            cipher[6..].to_vec()
        } else {
            return Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: "not an .sbpx file (bad magic)\n".into(),
            });
        };
        std::fs::write(args.out_sbp_path, &plaintext).ok();
        Ok(UsersUnpackSbpxResult {
            plaintext_path: args.out_sbp_path.to_string_lossy().to_string(),
            plaintext_size: plaintext.len() as i64,
            sbpx_size: cipher.len() as i64,
        })
    }

    fn run_report_keygen(&self) -> Result<ReportKeygenResult> {
        // A real key, so the address the app derives from the stored
        // half is the one "printed" here — as with the Go opener.
        *self.report_keygen_calls.lock().unwrap() += 1;
        let secret = x25519_dalek::StaticSecret::random_from_rng(&mut rand::rngs::OsRng);
        let public = x25519_dalek::PublicKey::from(&secret);
        let priv_z = Zeroizing::new(secret.to_bytes());
        Ok(ReportKeygenResult {
            report_to: daal_recipient_addr::encode(&public.to_bytes()),
            private_key_hex: Zeroizing::new(hex::encode(&priv_z[..])),
        })
    }

    fn run_report_open(&self, in_path: &Path, priv_key_hex: &str) -> Result<String> {
        self.report_open_keys
            .lock()
            .unwrap()
            .push(priv_key_hex.to_string());
        if let Some(ok) = self.report_open_ok_key.lock().unwrap().clone() {
            if ok != priv_key_hex {
                return Err(BridgeError::SubprocessFailed {
                    rc: 1,
                    stderr: "open: this report was not sealed to this key\n".into(),
                });
            }
        }
        if *self.report_open_echo.lock().unwrap() {
            // A "sealed" file of the field-test fakes: the magic, then
            // the plaintext JSON.
            let raw = std::fs::read(in_path).unwrap_or_default();
            return match raw.strip_prefix(b"DSBR\x00\x01".as_slice()) {
                Some(rest) => Ok(String::from_utf8_lossy(rest).into_owned()),
                None => Err(BridgeError::SubprocessFailed {
                    rc: 1,
                    stderr: "not a sealed report (bad magic)\n".into(),
                }),
            };
        }
        match self.report_open_result.lock().unwrap().clone() {
            Some(json) => Ok(json),
            None => Err(BridgeError::SubprocessFailed {
                rc: 1,
                stderr: "open: this report was not sealed to this key\n".into(),
            }),
        }
    }
}

/// Helper: write `secret` to a tempfile with restrictive perms.
fn tempfile_with_secret(secret: &str) -> Result<tempfile::NamedTempFile> {
    let mut f = tempfile::Builder::new()
        .prefix("daal-token-")
        .suffix(".tok")
        .tempfile()?;
    {
        let file = f.as_file_mut();
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            let _ = file.set_permissions(std::fs::Permissions::from_mode(0o600));
        }
        file.write_all(secret.as_bytes())?;
        file.flush()?;
    }
    Ok(f)
}

/// Delete `daal-token-*.tok` files in `dir` older than `older_than_secs`.
///
/// Every token handed to `daal-deploy` goes through a 0600 tempfile that
/// is removed when the call returns. An app killed while a setup runs
/// never returns, so the file stays — a cloud API token in the clear in
/// the temp dir, indefinitely. Called at launch with 15 minutes: the
/// child reads its token file once, at start, so a file that old is
/// never one a live child still needs. Returns how many were removed.
pub fn sweep_stale_token_files(dir: &Path, now_unix: i64, older_than_secs: i64) -> usize {
    let Ok(entries) = std::fs::read_dir(dir) else {
        return 0;
    };
    let cutoff = now_unix - older_than_secs;
    let mut removed = 0;
    for entry in entries.flatten() {
        let name = entry.file_name();
        let name = name.to_string_lossy();
        if !(name.starts_with("daal-token-") && name.ends_with(".tok")) {
            continue;
        }
        let Ok(meta) = entry.metadata() else { continue };
        if !meta.is_file() {
            continue;
        }
        let mtime = meta
            .modified()
            .ok()
            .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
            .map(|d| d.as_secs() as i64);
        if matches!(mtime, Some(m) if m < cutoff) && std::fs::remove_file(entry.path()).is_ok() {
            removed += 1;
        }
    }
    removed
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stale_token_files_are_swept_and_fresh_ones_and_strangers_kept() {
        let dir = tempfile::tempdir().unwrap();
        let old = dir.path().join("daal-token-abc.tok");
        let fresh = dir.path().join("daal-token-def.tok");
        let other = dir.path().join("someone-else.tok");
        for p in [&old, &fresh, &other] {
            std::fs::write(p, b"x").unwrap();
        }
        let now = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_secs() as i64;
        // Pretend the clock is 20 minutes ahead for `old` by sweeping
        // with a cutoff in the future, then check only matching names go.
        assert_eq!(sweep_stale_token_files(dir.path(), now, 900), 0, "nothing is old yet");
        let n = sweep_stale_token_files(dir.path(), now + 1200, 900);
        assert_eq!(n, 2, "both daal token files are older than the cutoff now");
        assert!(!old.exists() && !fresh.exists());
        assert!(other.exists(), "a file Daal did not name is never touched");
    }

    /// A shell script standing in for an OLD bundled `daal-deploy`: it
    /// refuses `flag` the way Go's flag package does (exit 2), and
    /// otherwise prints `ok_stdout` and exits `ok_rc`. Every argv is
    /// appended to `<dir>/argv.log`.
    #[cfg(unix)]
    fn old_helper(dir: &Path, flag: &str, ok_stdout: &str, ok_rc: i32) -> PathBuf {
        use std::os::unix::fs::PermissionsExt;
        let bin = dir.join("fake-daal-deploy");
        let log = dir.join("argv.log");
        let script = format!(
            "#!/bin/sh\n[ \"$1\" = \"--probe\" ] && exit 0\necho \"$*\" >> '{log}'\nfor a in \"$@\"; do\n  if [ \"$a\" = \"--{flag}\" ]; then\n    echo 'flag provided but not defined: -{flag}' >&2\n    exit 2\n  fi\ndone\ncat <<'EOF'\n{ok_stdout}\nEOF\nexit {ok_rc}\n",
            log = log.display(),
        );
        std::fs::write(&bin, script).unwrap();
        std::fs::set_permissions(&bin, std::fs::Permissions::from_mode(0o755)).unwrap();
        // Another test thread may fork while our write fd is still open
        // in its not-yet-exec'd child, which makes exec fail with
        // ETXTBSY for a moment. Wait it out before handing the script on.
        for _ in 0..200 {
            match Command::new(&bin).arg("--probe").status() {
                Err(e) if e.raw_os_error() == Some(26) => {
                    std::thread::sleep(std::time::Duration::from_millis(5))
                }
                _ => break,
            }
        }
        bin
    }

    /// A helper built before the listings returned `[]` prints `null`
    /// for an empty account (found by tests/publisher_alone_e2e.rs).
    /// That is "nothing there", not a parse error that blocks the step.
    #[cfg(unix)]
    #[test]
    fn an_empty_account_listed_as_null_is_an_empty_list() {
        let dir = tempfile::tempdir().unwrap();
        // "--nothing" is never passed, so the script just prints null.
        let bin = old_helper(dir.path(), "nothing", "null", 0);
        let runner = SubprocessRunner::new(Some(bin));
        assert!(runner.run_list_servers("hetzner", "tok").expect("no servers").is_empty());
        assert!(runner
            .run_list_server_types("hetzner", "fsn1", "tok")
            .expect("nothing sold")
            .is_empty());
    }

    #[cfg(unix)]
    #[test]
    fn an_old_helper_without_journal_is_retried_once_without_the_flag() {
        let dir = tempfile::tempdir().unwrap();
        let bin = old_helper(dir.path(), "journal", r#"{"server_id":"1"}"#, 0);
        let runner = SubprocessRunner::new(Some(bin));
        let pubkey = dir.path().join("pub");
        std::fs::write(&pubkey, b"k").unwrap();
        let journal = dir.path().join("j.jsonl");
        let mut steps = Vec::new();
        let out = runner
            .run_provision(
                ProvisionArgs {
                    provider: "hetzner",
                    region: "fsn1",
                    server_type: "cx22",
                    toolbox_profile: "iran-default",
                    helper_ip: "198.51.100.1",
                    pubkey_file: &pubkey,
                    token: "tok",
                    families: vec![],
                    existing_server_id: "",
                    cover_sni: "",
                    dry_run: false,
                    rollback_on_failure: true,
                    journal_path: Some(&journal),
                    cancel_file: None,
                },
                &mut |ev| steps.push(ev.step),
            )
            .expect("the retry without --journal succeeds");
        assert_eq!(out.trim(), r#"{"server_id":"1"}"#);
        let argv = std::fs::read_to_string(dir.path().join("argv.log")).unwrap();
        let runs: Vec<&str> = argv.lines().collect();
        assert_eq!(runs.len(), 2, "exactly one retry: {argv}");
        assert!(runs[0].contains("--journal"));
        assert!(!runs[1].contains("--journal"));
        assert!(steps.iter().any(|s| s == "journal_unsupported"), "{steps:?}");
    }

    #[cfg(unix)]
    #[test]
    fn a_new_helper_that_fails_is_not_retried() {
        // Exit 2 WITHOUT "flag provided but not defined" is a real
        // usage error from a helper that knows the flag: no retry.
        let dir = tempfile::tempdir().unwrap();
        let bin = old_helper(dir.path(), "never-sent", "", 2);
        let runner = SubprocessRunner::new(Some(bin));
        let pubkey = dir.path().join("pub");
        std::fs::write(&pubkey, b"k").unwrap();
        let journal = dir.path().join("j.jsonl");
        let err = runner
            .run_provision(
                ProvisionArgs {
                    provider: "hetzner",
                    region: "fsn1",
                    server_type: "cx22",
                    toolbox_profile: "iran-default",
                    helper_ip: "198.51.100.1",
                    pubkey_file: &pubkey,
                    token: "tok",
                    families: vec![],
                    existing_server_id: "",
                    cover_sni: "",
                    dry_run: false,
                    rollback_on_failure: true,
                    journal_path: Some(&journal),
                    cancel_file: None,
                },
                &mut |_| {},
            )
            .unwrap_err();
        assert!(matches!(err, BridgeError::SubprocessFailed { rc: 2, .. }));
        let argv = std::fs::read_to_string(dir.path().join("argv.log")).unwrap();
        assert_eq!(argv.lines().count(), 1);
    }

    #[cfg(unix)]
    #[test]
    fn an_old_helper_without_release_addresses_still_decommissions_and_says_so() {
        let dir = tempfile::tempdir().unwrap();
        let bin = old_helper(
            dir.path(),
            "release-addresses",
            r#"{"server_deleted":true,"ssh_key_deleted":true,"firewall_deleted":true,"warnings":null}"#,
            0,
        );
        let runner = SubprocessRunner::new(Some(bin));
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, b"{}").unwrap();
        let res = runner
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: true,
            })
            .expect("decommission");
        assert!(res.server_deleted);
        assert!(!res.retry_needed);
        assert!(
            res.bridge_notes.iter().any(|n| n.contains("release-addresses")),
            "{:?}",
            res.bridge_notes
        );
        let argv = std::fs::read_to_string(dir.path().join("argv.log")).unwrap();
        let runs: Vec<&str> = argv.lines().collect();
        assert_eq!(runs.len(), 2, "{argv}");
        assert!(runs[0].contains("--release-addresses") && runs[0].contains("--json"));
        assert!(!runs[1].contains("--release-addresses") && runs[1].contains("--json"));
    }

    #[cfg(unix)]
    #[test]
    fn an_old_helper_that_kept_a_reserved_address_needs_a_retry_naming_it() {
        let dir = tempfile::tempdir().unwrap();
        let bin = old_helper(
            dir.path(),
            "release-addresses",
            r#"{"server_deleted":true,"ssh_key_deleted":true,"firewall_deleted":true,"preserved":["floating-ip:42"],"warnings":["floating IP 42 was left reserved; run `daal-deploy floating-ip release --fip-id 42`"]}"#,
            0,
        );
        let runner = SubprocessRunner::new(Some(bin));
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, b"{}").unwrap();
        let res = runner
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: true,
            })
            .expect("decommission");
        assert!(res.server_deleted);
        assert!(res.retry_needed, "the address still bills: keep the relay and its token");
        assert_eq!(res.addresses.len(), 1);
        assert_eq!(res.addresses[0].id, "42");
        assert_eq!(res.addresses[0].code, "release_failed");
    }

    #[cfg(unix)]
    #[test]
    fn exit_6_is_a_report_that_needs_a_retry_not_a_failure() {
        let dir = tempfile::tempdir().unwrap();
        let bin = old_helper(
            dir.path(),
            "never-sent",
            r#"{"server_deleted":true,"ssh_key_deleted":true,"firewall_deleted":true,"addresses":[{"id":"42","ip":"198.51.100.9","released":false,"code":"release_failed","error":"503"}]}"#,
            6,
        );
        let runner = SubprocessRunner::new(Some(bin));
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, b"{}").unwrap();
        let res = runner
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: true,
            })
            .expect("exit 6 carries a report");
        assert!(res.retry_needed);
        assert_eq!(res.addresses[0].code, "release_failed");
    }

    // THE CURRENCY SURVIVES THE HOP.
    //
    // `daal-deploy list-server-types` states which currency a plan is
    // priced in, because the two providers do not agree: Hetzner bills
    // EUR, Vultr bills USD. This struct is the only thing between that
    // statement and the L5 sheet that draws a currency symbol, and a
    // mirror that omits a field does not ignore it — serde drops it
    // silently and the UI can never ask. That is precisely how a $5.00
    // Vultr plan came to be offered as "about EUR 5 a month".
    #[test]
    fn a_server_type_keeps_the_currency_it_was_priced_in() {
        let vultr = r#"[{
            "id": "vc2-1c-1gb",
            "description": "1 vCPU, 1 GB",
            "cpus": 1,
            "memory_gb": 1.0,
            "disk_gb": 25,
            "monthly_eur": 5.0,
            "hourly_eur": 0.007,
            "location": "fra",
            "arch": "x86",
            "currency": "USD"
        }]"#;
        let got: Vec<ServerTypeOption> = serde_json::from_str(vultr).unwrap();
        assert_eq!(got[0].currency, "USD", "the currency was dropped on the way in");

        // And it survives re-serialisation, which is the leg the UI
        // actually reads.
        let back = serde_json::to_string(&got).unwrap();
        assert!(
            back.contains("\"currency\":\"USD\""),
            "the currency was dropped on the way out: {back}"
        );
    }

    // An older `daal-deploy` predates the second provider and emits no
    // currency at all. That must degrade to a Hetzner-shaped answer,
    // not fail the whole catalogue and leave the operator unable to
    // pick a server.
    #[test]
    fn a_server_type_without_a_currency_still_parses() {
        let legacy = r#"[{
            "id": "cx22",
            "description": "CX22",
            "cpus": 2,
            "memory_gb": 4.0,
            "disk_gb": 40,
            "monthly_eur": 4.59,
            "hourly_eur": 0.007,
            "location": "fsn1",
            "arch": "x86"
        }]"#;
        let got: Vec<ServerTypeOption> = serde_json::from_str(legacy).unwrap();
        assert_eq!(got.len(), 1);
        assert_eq!(got[0].currency, "");
    }

    #[test]
    fn pricing_json_round_trips() {
        let p = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.005,
            monthly_eur: 3.85,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        };
        let body = serde_json::to_string(&p).unwrap();
        let p2: Pricing = serde_json::from_str(&body).unwrap();
        assert_eq!(p, p2);
    }

    #[test]
    fn mock_runner_records_call_and_returns_fixture() {
        let fix = Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.0042,
            monthly_eur: 3.50,
            included_traffic_tb_per_month: Some(20.0),
            overage_eur_per_gb: Some(0.0010),
        };
        let m = MockRunner::new(fix.clone());
        let got = m.run_pricing("hetzner", "fsn1", "cx22", "tok-123").unwrap();
        assert_eq!(got, fix);
        let call = m.last_call.lock().unwrap().clone().unwrap();
        assert_eq!(call.provider, "hetzner");
        assert_eq!(call.region, "fsn1");
        assert_eq!(call.server_type, "cx22");
        assert_eq!(call.token, "tok-123");
    }

    /// The recommender's `action` must survive the Go→Rust hop. serde
    /// drops unknown keys silently, so a field the CLI emits and this
    /// struct omits dies with no error anywhere — the same trap that
    /// made `cover_sni`/`mux_inbound` inert on the provision path. Pin
    /// the wire shape rather than trusting the two structs to stay in
    /// step by inspection.
    #[test]
    fn rotation_recommendation_carries_the_action() {
        let body = r#"{"level":"L1","confidence":"high","reason":"leak",
            "est_wallclock":"~90s","override":["L2"],
            "action":{"kind":"rotate-credentials","cli_verb":"rotate-credentials",
                      "scope":"recipient","in_place":true,"needs_recipient_name":true,
                      "destroys_server":false,"invalidates_every_pack":false,
                      "availability":"unknown","note":"not probed yet"}}"#;
        let r: RotationRecommendation = serde_json::from_str(body).unwrap();
        assert_eq!(r.action.kind, "rotate-credentials");
        assert_eq!(r.action.scope, "recipient");
        assert!(r.action.needs_recipient_name);
        assert_eq!(r.action.availability, "unknown");
        assert!(!r.action.note.is_empty());

        // An older daal-deploy emits no `action` at all. That must decode
        // to the zero value — availability "" reads as "not known", never
        // as a confident "ready".
        let old: RotationRecommendation = serde_json::from_str(
            r#"{"level":"L1","confidence":"low","reason":"x","est_wallclock":"~90s","override":[]}"#,
        )
        .unwrap();
        assert_eq!(old.action, RotationAction::default());
        assert!(old.action.availability.is_empty());
    }

    /// The two machine-readable parallels — `reason_code` and
    /// `evidence.absent_codes` — must survive the Go→Rust hop too.
    ///
    /// They exist so a Farsi operator reads the decisive text of the
    /// advice panel in Farsi: the panel keys them and falls back to the
    /// English prose on a catalog miss. A dropped key here is invisible
    /// — serde reports nothing, the prose still renders, and the whole
    /// translation path is silently dead. `absent_codes` shipped that
    /// way: it was added to Go and to the panel and omitted from this
    /// struct, so the fallback fired on every run.
    #[test]
    fn rotation_recommendation_carries_the_translation_codes() {
        let body = r#"{"level":"L3","confidence":"medium",
            "reason":"TCP reset on this relay, with no address-level attribution recorded",
            "reason_code":"address_reset_unattributed","reason_detail":"",
            "est_wallclock":"~10s","override":["L4","L2"],"grounded":true,
            "evidence":{"source":"explanation","classifications":["tcp_reset"],
                        "signals":[],"cooldown_tags":[],"unrecognised":[],
                        "absent":["cooldown tags: no producer — …","network signals …: no prober exists"],
                        "absent_codes":["no_cooldown_producer","no_prober"]}}"#;
        let r: RotationRecommendation = serde_json::from_str(body).unwrap();
        assert_eq!(r.reason_code, "address_reset_unattributed");
        assert!(r.reason_detail.is_empty());
        assert_eq!(
            r.evidence.absent_codes,
            vec!["no_cooldown_producer".to_string(), "no_prober".to_string()],
            "absent_codes did not survive the hop; the panel falls back to English on every run"
        );
        // Parallel arrays: the panel pairs them by index, so a length
        // drift attaches the wrong sentence to a code — on this screen
        // that means telling an operator something was measured and
        // clean when it was never measured at all.
        assert_eq!(r.evidence.absent.len(), r.evidence.absent_codes.len());

        // The detail some codes interpolate.
        let blocked: RotationRecommendation = serde_json::from_str(
            r#"{"level":"L4","confidence":"medium","reason":"Address-level block …",
                "reason_code":"address_block_no_swap",
                "reason_detail":"this relay's software cannot configure an address",
                "est_wallclock":"~3min","override":[]}"#,
        )
        .unwrap();
        assert_eq!(blocked.reason_code, "address_block_no_swap");
        assert!(blocked.reason_detail.contains("cannot configure an address"));

        // An older daal-deploy emits neither. Both must decode empty —
        // which is exactly what makes the panel render the English
        // prose instead of a bare key.
        let old: RotationRecommendation = serde_json::from_str(
            r#"{"level":"L1","confidence":"low","reason":"x","est_wallclock":"~90s","override":[]}"#,
        )
        .unwrap();
        assert!(old.reason_code.is_empty());
        assert!(old.reason_detail.is_empty());
        assert!(old.evidence.absent_codes.is_empty());
    }

    #[test]
    fn missing_binary_returns_binary_missing() {
        let r = SubprocessRunner::new(Some(PathBuf::from("/no/such/binary-asdf")));
        let err = r.run_pricing("hetzner", "fsn1", "cx22", "t").unwrap_err();
        match err {
            BridgeError::BinaryMissing => (),
            e => panic!("wanted BinaryMissing, got {e:?}"),
        }
    }

    /// Review of the daal-deploy ship (M6): a release build whose bundled
    /// helper is missing must not run a `daal-deploy` found on PATH (it
    /// would be handed tokens and private keys). Nothing is spawned:
    /// every verb answers BinaryMissing, the identity is empty.
    #[test]
    fn a_release_runner_without_its_helper_never_looks_on_path() {
        let r = SubprocessRunner::with_path_lookup(None, false);
        assert!(r.binary.is_none());
        assert!(matches!(r.run_pricing("hetzner", "fsn1", "cx22", "t"), Err(BridgeError::BinaryMissing)));
        assert!(matches!(r.run_report_keygen(), Err(BridgeError::BinaryMissing)));
        assert_eq!(r.helper_identity(), "");
        // A debug build keeps the bare name for development.
        let dev = SubprocessRunner::with_path_lookup(None, true);
        assert_eq!(dev.binary.as_deref(), Some(Path::new("daal-deploy")));
        // An explicit helper is used as given in either build.
        let given = SubprocessRunner::with_path_lookup(Some(PathBuf::from("/opt/x/daal-deploy")), false);
        assert_eq!(given.binary.as_deref(), Some(Path::new("/opt/x/daal-deploy")));
        assert_eq!(SubprocessRunner::new(None).binary.is_some(), cfg!(debug_assertions));
    }

    /// Windows' helper keeps SystemRoot and WINDIR (Winsock does not
    /// start without them), and the temp and profile folders. No proxy
    /// variable and nothing else ever passes, on either system.
    #[test]
    fn the_helper_env_is_path_and_on_windows_the_system_folders() {
        let parent = |n: &str| -> Option<std::ffi::OsString> {
            match n {
                "PATH" => Some("/bin".into()),
                "SystemRoot" => Some(r"C:\Windows".into()),
                "WINDIR" => Some(r"C:\Windows".into()),
                "TEMP" | "TMP" => Some(r"C:\Users\u\AppData\Local\Temp".into()),
                "USERPROFILE" => Some(r"C:\Users\u".into()),
                "LOCALAPPDATA" => Some(r"C:\Users\u\AppData\Local".into()),
                "HTTPS_PROXY" | "HTTP_PROXY" | "ALL_PROXY" | "GODEBUG" => Some("x".into()),
                _ => None,
            }
        };
        let names = |w: bool| child_env(w, parent).into_iter().map(|(k, _)| k).collect::<Vec<_>>();
        assert_eq!(names(false), vec!["PATH"]);
        assert_eq!(
            names(true),
            vec!["PATH", "SystemRoot", "WINDIR", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA"]
        );
        // PATH is always set; a missing system variable is left out.
        assert_eq!(child_env(true, |_| None), vec![("PATH", std::ffi::OsString::new())]);
    }

    /// The real spawn: only PATH reaches the child on Linux (no proxy
    /// variable of the parent's).
    #[cfg(target_os = "linux")]
    #[test]
    fn apply_env_passes_only_path_on_linux() {
        let out = Command::new("/usr/bin/env").apply_env().output().unwrap();
        let text = String::from_utf8_lossy(&out.stdout);
        let keys: Vec<&str> = text.lines().filter_map(|l| l.split('=').next()).collect();
        assert_eq!(keys, vec!["PATH"], "{text}");
    }

    /// The real spawn on Windows: the child sees SystemRoot (run in the
    /// Windows VM with the cross-built test binary).
    #[cfg(windows)]
    #[test]
    fn apply_env_keeps_systemroot_on_windows() {
        let out = Command::new(r"C:\Windows\System32\cmd.exe").args(["/c", "set"]).apply_env().output().unwrap();
        let text = String::from_utf8_lossy(&out.stdout).to_ascii_lowercase();
        assert!(text.contains("systemroot="), "{text}");
        assert!(!text.contains("https_proxy="), "{text}");
    }

    /// Write an executable stand-in for `daal-deploy` and return its
    /// path. `script` is a `sh` body; `"$@"` is the real arg vector.
    #[cfg(unix)]
    /// Write a stand-in `daal-deploy` and return a path that is
    /// GUARANTEED to be exec-able by the time it is returned.
    ///
    /// The guarantee is the point. Without the preflight below these
    /// tests fail intermittently with
    /// `Io(Os { code: 26, kind: ExecutableFileBusy })`, and only under
    /// load — which is exactly when the pre-push gate runs them.
    ///
    /// The cause is a Linux race that has nothing to do with the code
    /// under test: `cargo test` runs tests on many threads in ONE
    /// process, so while this thread still holds the write fd to the
    /// script it just created, another test thread can `fork` for its
    /// own subprocess and inherit that fd. The child now holds a
    /// writable descriptor to our file, and `execve` on a file that is
    /// open for writing returns ETXTBSY until that child exits.
    ///
    /// The condition is transient by construction, so the fix is to
    /// wait it out here rather than to weaken any assertion: a test
    /// that fails for a reason unrelated to its subject teaches the
    /// reader to ignore a red gate, which is worse than a slow one.
    fn fake_deploy(dir: &std::path::Path, script: &str) -> PathBuf {
        use std::os::unix::fs::PermissionsExt;
        let p = dir.join("daal-deploy");
        std::fs::write(&p, format!("#!/bin/sh\n{script}\n")).unwrap();
        std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o755)).unwrap();

        // Preflight: run it (output discarded) until the kernel stops
        // reporting ETXTBSY. These scripts only echo and exit, so an
        // extra invocation has no side effect the caller can observe.
        for attempt in 0..200 {
            match std::process::Command::new(&p).output() {
                Err(e) if e.raw_os_error() == Some(26) => {
                    if attempt == 199 {
                        panic!("fake_deploy: {} still ETXTBSY after 200 tries", p.display());
                    }
                    std::thread::sleep(std::time::Duration::from_millis(10));
                }
                _ => break,
            }
        }
        p
    }

    fn mock_for_look() -> MockRunner {
        MockRunner::new(Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cx22".into(),
            hourly_eur: 0.0,
            monthly_eur: 0.0,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        })
    }

    /// D-P1: every answer of `pack-look` reads as one fact or one word,
    /// never an error, and a word the wizard does not know is `helper`.
    #[test]
    fn pack_look_reads_every_answer() {
        let sha = "AB".repeat(32);
        let cases: Vec<(Result<Vec<u8>>, PackLook)> = vec![
            (
                Ok(format!(r#"{{"ok":true,"sha256":"{sha}","size":4711}}"#).into_bytes()),
                PackLook::Found { sha256: sha.to_ascii_lowercase(), size: 4711 },
            ),
            (Ok(br#"{"ok":false,"reason":"not_found"}"#.to_vec()), PackLook::No("not_found".into())),
            (Ok(br#"{"ok":false,"reason":"redirect"}"#.to_vec()), PackLook::No("redirect".into())),
            (Ok(br#"{"ok":false,"reason":"wrong_answer"}"#.to_vec()), PackLook::No("wrong_answer".into())),
            (Ok(br#"{"ok":false,"reason":"too_big"}"#.to_vec()), PackLook::No("too_big".into())),
            (Ok(br#"{"ok":false,"reason":"bad_address"}"#.to_vec()), PackLook::No("bad_address".into())),
            (Ok(br#"{"ok":false,"reason":"network"}"#.to_vec()), PackLook::No("network".into())),
            (Ok(br#"{"ok":false,"reason":"something_new"}"#.to_vec()), PackLook::No("helper".into())),
            (Ok(br#"{"ok":true,"sha256":"short"}"#.to_vec()), PackLook::No("helper".into())),
            (Ok(b"not json".to_vec()), PackLook::No("helper".into())),
            (
                Err(BridgeError::SubprocessFailed { rc: 2, stderr: "unknown subcommand \"pack-look\"".into() }),
                PackLook::No("helper_too_old".into()),
            ),
            (Err(BridgeError::SubprocessFailed { rc: -1, stderr: String::new() }), PackLook::No("helper".into())),
            (Err(BridgeError::BinaryMissing), PackLook::No("helper".into())),
        ];
        for (answer, want) in cases {
            let mock = mock_for_look();
            let answer = std::sync::Mutex::new(Some(answer));
            *mock.addon_reply.lock().unwrap() = Some(Box::new(move |_args, _stdin| answer.lock().unwrap().take().unwrap()));
            assert_eq!(run_pack_look(&mock, "https://dl.example/relay.sbp"), want);
            assert_eq!(
                mock.addon_calls.lock().unwrap().clone(),
                vec![vec!["pack-look".to_string(), "--url".into(), "https://dl.example/relay.sbp".into()]]
            );
        }
        // The default fake helper does not know the verb.
        assert_eq!(run_pack_look(&mock_for_look(), "https://dl.example/x"), PackLook::No("helper_too_old".into()));
    }

    /// KEPT-GOOGLE-FIT: a row without `pack_inside` (an older helper, or
    /// another kind) reads as not inside.
    #[test]
    fn a_row_without_pack_inside_reads_not_inside() {
        let r: PublishedMirror = serde_json::from_str(r#"{"provider":"appsscript","url":"u","ok":true}"#).unwrap();
        assert_eq!(r.pack_inside, None);
        assert!(r.pack_inside != Some(true));
        let r: PublishedMirror =
            serde_json::from_str(r#"{"provider":"appsscript","url":"u","ok":true,"pack_inside":true}"#).unwrap();
        assert_eq!(r.pack_inside, Some(true));
    }

    /// An add-on refusal (exit 4) keeps its stdout: the JSON that says
    /// why comes first in the failure text, the helper's stderr after.
    #[cfg(unix)]
    #[test]
    fn run_addon_keeps_stdout_on_exit_4() {
        let dir = tempfile::tempdir().unwrap();
        let bin = fake_deploy(
            dir.path(),
            r#"echo '{"verdict":"too_broad","extra":["workers_scripts"]}'
echo 'cdn-token-check: {not json}' >&2
exit 4"#,
        );
        let err = SubprocessRunner::new(Some(bin.clone()))
            .run_addon(AddonCliRequest::args(["cdn-token-check"]), &mut |_| {})
            .unwrap_err();
        match err {
            BridgeError::SubprocessFailed { rc: 4, stderr } => {
                assert!(stderr.starts_with(r#"{"verdict":"too_broad""#), "{stderr}");
                assert!(stderr.contains("cdn-token-check: {not json}"), "{stderr}");
            }
            other => panic!("{other:?}"),
        }
        // Any other failure keeps stderr only.
        let bin = fake_deploy(dir.path(), "echo '{\"x\":1}'\necho boom >&2\nexit 1");
        match SubprocessRunner::new(Some(bin)).run_addon(AddonCliRequest::args(["cdn-test"]), &mut |_| {}) {
            Err(BridgeError::SubprocessFailed { rc: 1, stderr }) => assert_eq!(stderr.trim(), "boom"),
            other => panic!("{other:?}"),
        }
    }

    /// `publish-freshness` exits 1 when fewer mirrors than the floor took
    /// the upload, and prints the per-mirror result on stdout first. The
    /// runner keeps it: the mirror that took the document is serving it,
    /// and reading it as "all failed" undid moves that phones had already
    /// followed (review R-ROT-2). A failure with no result stays an error.
    #[cfg(unix)]
    #[test]
    fn publish_freshness_keeps_the_per_mirror_result_of_a_short_upload() {
        let dir = tempfile::tempdir().unwrap();
        let out = dir.path().join("doc.json");
        let up = FreshnessUploadArgs::default();
        let args = || PublishFreshnessArgs {
            relay_pack_id: "rp",
            current_bundle_sha256: "00",
            current_signed_url: "",
            publisher_pub_hex: "00",
            root_priv_path: None,
            subkey_priv_path: None,
            subkey_cert_path: None,
            out_file: Some(&out),
            now_unix: 5,
            sequence: 6,
            min_sequence: 5,
            supersedes: &[],
            mirrors: &[],
            upload: &up,
        };
        let bin = fake_deploy(
            dir.path(),
            r#"cat <<'EOF'
{"signed_doc_b64":"x","signed_doc_path":"","relay_pack_id":"rp","current_bundle_sha256":"00","published_url":"https://a","sequence":6,"not_after":"","published":[{"provider":"r2","url":"https://a","ok":true,"error":""},{"provider":"ghpages","url":"","ok":false,"error":"401"}]}
EOF
echo 'publish-freshness: 1 of 2 mirrors' >&2
exit 1"#,
        );
        let r = SubprocessRunner::new(Some(bin)).run_publish_freshness(args()).unwrap();
        let oks: Vec<(String, bool)> = r.published.iter().map(|p| (p.provider.clone(), p.ok)).collect();
        assert_eq!(oks, vec![("r2".to_string(), true), ("ghpages".to_string(), false)]);
        let bin = fake_deploy(dir.path(), "echo boom >&2\nexit 1");
        match SubprocessRunner::new(Some(bin)).run_publish_freshness(args()) {
            Err(BridgeError::SubprocessFailed { rc: 1, stderr }) => assert_eq!(stderr.trim(), "boom"),
            other => panic!("{other:?}"),
        }
    }

    /// `sign-freshness` answers every failure with its JSON on stdout
    /// (§6.6), and the app reads `code`, not the exit status: the
    /// runner keeps that stdout on any failing exit. A helper built
    /// before the verb is told apart (B5).
    #[cfg(unix)]
    #[test]
    fn sign_freshness_keeps_its_answer_on_a_failing_exit() {
        let dir = tempfile::tempdir().unwrap();
        let p = dir.path().join("x");
        let args = SignFreshnessArgs {
            relay_pack_id: "rp",
            current_bundle_sha256: "00",
            publisher_pub_hex: "00",
            root_priv_path: Some(&p),
            subkey_priv_path: None,
            subkey_cert_path: None,
            pack_file: &p,
            out_file: &p,
            sequence: 2,
            min_sequence: 1,
            supersedes: &[],
            mirrors: &[],
            current_signed_url: "",
            ttl_hours: NOTE_DOCUMENT_TTL_HOURS,
            now_unix: 5,
        };
        let bin = fake_deploy(
            dir.path(),
            r#"echo '{"ok":false,"verb":"sign-freshness","code":"seq_behind","min_sequence":9}'
echo 'sign-freshness: refused' >&2
exit 6"#,
        );
        match run_sign_freshness(&SubprocessRunner::new(Some(bin)), &args) {
            Err(SignFreshnessFail::Answer(a)) => {
                assert_eq!((a.code.as_str(), a.min_sequence), ("seq_behind", 9));
                assert!(!a.ok);
            }
            other => panic!("{other:?}"),
        }
        let bin = fake_deploy(dir.path(), "echo 'unknown subcommand \"sign-freshness\"' >&2\nexit 2");
        assert!(matches!(
            run_sign_freshness(&SubprocessRunner::new(Some(bin)), &args),
            Err(SignFreshnessFail::TooOld)
        ));
        // A failure that printed no answer still gives a code word.
        let bin = fake_deploy(dir.path(), "echo boom >&2\nexit 1");
        match run_sign_freshness(&SubprocessRunner::new(Some(bin)), &args) {
            Err(f) => assert_eq!(f.code(), "exit_1"),
            other => panic!("{other:?}"),
        }
    }

    /// The argument list follows the order of §6.6, passes every value
    /// the app always passes, and leaves out what it has nothing for.
    #[test]
    fn sign_freshness_argv_follows_the_listing() {
        let key = PathBuf::from("/k");
        let cert = PathBuf::from("/c");
        let pack = PathBuf::from("/p");
        let out = PathBuf::from("/o");
        let sup = vec!["rp-old".to_string()];
        let mirrors = vec!["r2=https://a".to_string(), "ghpages=https://b".to_string()];
        let a = SignFreshnessArgs {
            relay_pack_id: "rp",
            current_bundle_sha256: "ab",
            publisher_pub_hex: "cd",
            root_priv_path: None,
            subkey_priv_path: Some(&key),
            subkey_cert_path: Some(&cert),
            pack_file: &pack,
            out_file: &out,
            sequence: 7,
            min_sequence: 6,
            supersedes: &sup,
            mirrors: &mirrors,
            current_signed_url: "https://x/p.sbp",
            ttl_hours: 360,
            now_unix: 100,
        };
        assert_eq!(
            sign_freshness_argv(&a),
            [
                "sign-freshness", "--relay-pack-id", "rp", "--current-bundle-sha256", "ab",
                "--publisher-pub-hex", "cd", "--subkey-priv-file", "/k", "--subkey-cert-file", "/c",
                "--pack-file", "/p", "--out-file", "/o", "--sequence", "7", "--min-sequence", "6",
                "--supersedes", "rp-old", "--mirror", "r2=https://a", "--mirror", "ghpages=https://b",
                "--current-signed-url", "https://x/p.sbp", "--ttl-hours", "360", "--now-unix", "100",
            ]
        );
    }

    /// GOOGLE-ONLY: with no pack address the flag is left out, so the
    /// helper signs a notes-only document for the channel's container.
    #[cfg(unix)]
    #[test]
    fn publish_freshness_leaves_out_an_empty_address() {
        let dir = tempfile::tempdir().unwrap();
        let log = dir.path().join("argv");
        let bin = fake_deploy(
            dir.path(),
            &format!(
                "printf '%s\\n' \"$@\" > '{}'\necho '{{\"signed_doc_b64\":\"\",\"signed_doc_path\":\"\",\"relay_pack_id\":\"rp\",\"current_bundle_sha256\":\"ab\",\"published_url\":\"\"}}'",
                log.display()
            ),
        );
        let runner = SubprocessRunner::new(Some(bin));
        let up = FreshnessUploadArgs::default();
        for (url, has) in [("", false), ("https://x/p.sbp", true)] {
            runner
                .run_publish_freshness(PublishFreshnessArgs {
                    relay_pack_id: "rp",
                    current_bundle_sha256: "ab",
                    current_signed_url: url,
                    publisher_pub_hex: "cd",
                    root_priv_path: None,
                    subkey_priv_path: None,
                    subkey_cert_path: None,
                    out_file: None,
                    now_unix: 0,
                    sequence: 0,
                    min_sequence: 0,
                    supersedes: &[],
                    mirrors: &[],
                    upload: &up,
                })
                .unwrap();
            let argv = std::fs::read_to_string(&log).unwrap();
            assert_eq!(argv.lines().any(|l| l == "--current-signed-url"), has, "{argv}");
        }
    }

    #[cfg(unix)]
    #[test]
    fn decommission_parses_per_resource_json() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let bin = fake_deploy(
            dir.path(),
            r#"echo '{"server_deleted":true,"ssh_key_deleted":true,"firewall_deleted":false,"warnings":["firewall 422"]}'"#,
        );
        let got = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: false,
            })
            .unwrap();
        assert_eq!(
            got,
            DecommissionResult {
                server_deleted: true,
                ssh_key_deleted: true,
                firewall_deleted: false,
                warnings: vec!["firewall 422".into()],
                ..Default::default()
            }
        );
    }

    /// PA-3: exit 7 is a report (another Daal server with this relay's
    /// name remains; nothing deleted), read from stdout, not a failure.
    #[cfg(unix)]
    #[test]
    fn decommission_exit_7_reports_the_named_server() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let bin = fake_deploy(
            dir.path(),
            r#"echo '{"server_deleted":false,"ssh_key_deleted":false,"firewall_deleted":false,"named_server":{"id":"999","name":"daal-fsn1-ab"},"warnings":["kept"]}'
exit 7"#,
        );
        let got = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs { record_path: &rec, token: "tok", release_addresses: true })
            .unwrap();
        assert!(!got.server_deleted);
        assert_eq!(got.named_server, Some(NamedServer { id: "999".into(), name: "daal-fsn1-ab".into() }));
        assert!(!got.retry_needed);
        // Exit 7 without a report is still a failure.
        let bin = fake_deploy(dir.path(), "echo 'lookup failed' >&2\nexit 7");
        assert!(SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs { record_path: &rec, token: "tok", release_addresses: true })
            .is_err());
    }

    /// PA-1: `release-address` reads its one outcome on exit 0 and 6, and
    /// passes exit 3 (unsupported) and exit 2 (unknown verb) as errors.
    /// The token goes through a file, never the command line.
    #[cfg(unix)]
    #[test]
    fn release_address_reads_its_outcome_and_keeps_the_token_off_argv() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let log = dir.path().join("argv.log");
        let run = |script: &str| {
            let bin = fake_deploy(dir.path(), script);
            SubprocessRunner::new(Some(bin)).run_release_address(ReleaseAddressArgs {
                record_path: &rec,
                token: "tok-SECRET",
                address: "198.51.100.10",
            })
        };
        let ok = run(&format!(
            "echo \"$*\" >> '{}'\necho '{{\"id\":\"43\",\"ip\":\"198.51.100.10\",\"released\":true,\"code\":\"released\"}}'",
            log.display()
        ))
        .unwrap();
        assert_eq!((ok.code.as_str(), ok.released), ("released", true));
        let argv = std::fs::read_to_string(&log).unwrap();
        assert!(argv.contains("release-address") && argv.contains("--address 198.51.100.10"), "{argv}");
        assert!(argv.contains("--token-file") && !argv.contains("tok-SECRET"), "{argv}");
        let failed = run(
            "echo '{\"id\":\"43\",\"code\":\"release_failed\",\"error\":\"409 locked\"}'\nexit 6",
        )
        .unwrap();
        assert_eq!(failed.code, "release_failed");
        let e = run("echo 'not supported' >&2\nexit 3").unwrap_err();
        assert!(matches!(e, BridgeError::SubprocessFailed { rc: 3, .. }));
        let e = run("echo 'unknown subcommand \"release-address\"' >&2\nexit 2").unwrap_err();
        assert!(verb_unknown(&e));
    }

    /// The seam itself. The test above uses a hand-written one-liner;
    /// this one is the byte-for-byte stdout of a real
    /// `daal-deploy decommission --json` run, captured from the
    /// compiled binary. It is `MarshalIndent`, so the document spans
    /// many lines (the "last non-empty line" salvage path would see a
    /// bare `}`), and it carries four fields the Rust struct does not
    /// declare — `provider`, `preserved`, `deleted_ssh_key_ids`,
    /// `firewall_id`. Both properties have to hold or a real teardown
    /// reports nothing: no `deny_unknown_fields`, and the whole body
    /// parsed as one document.
    #[cfg(unix)]
    #[test]
    fn decommission_parses_the_real_binarys_indented_output() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let bin = fake_deploy(
            dir.path(),
            r#"cat <<'EOF'
{
  "provider": "hetzner",
  "server_id": "12345",
  "server_deleted": true,
  "ssh_key_deleted": false,
  "firewall_deleted": true,
  "deleted_ssh_key_ids": ["678"],
  "firewall_id": "910",
  "preserved": [
    "ssh-key:daal-fsn1-000000-ephemeral*"
  ],
  "warnings": [
    "could not confirm the one-shot SSH key is gone"
  ]
}
EOF
echo 'decommission warning: could not confirm the one-shot SSH key is gone' >&2"#,
        );
        let got = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: false,
            })
            .unwrap();
        assert_eq!(
            got,
            DecommissionResult {
                server_deleted: true,
                ssh_key_deleted: false,
                firewall_deleted: true,
                warnings: vec!["could not confirm the one-shot SSH key is gone".into()],
                preserved: vec!["ssh-key:daal-fsn1-000000-ephemeral*".into()],
                ..Default::default()
            }
        );
    }

    #[cfg(unix)]
    #[test]
    fn decommission_retries_without_json_on_a_legacy_binary() {
        // On Android the deploy engine is a pinned libdaal_deploy.so
        // that can lag the shell. A build predating `--json` rejects
        // the flag at parse time (exit 2); that must degrade to the
        // legacy text protocol rather than fail the teardown — and it
        // must NOT claim the key and firewall are gone, because that
        // build never touched them.
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let bin = fake_deploy(
            dir.path(),
            r#"for a in "$@"; do
  if [ "$a" = "--json" ]; then
    echo "flag provided but not defined: -json" >&2
    exit 2
  fi
done
echo decommissioned"#,
        );
        let got = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: false,
            })
            .unwrap();
        assert!(got.server_deleted);
        assert!(!got.ssh_key_deleted, "legacy build never deletes the key");
        assert!(!got.firewall_deleted);
        assert_eq!(got.warnings.len(), 1, "the gap is stated, not hidden");
    }

    #[cfg(unix)]
    #[test]
    fn decommission_surfaces_a_real_failure_not_a_flag_retry() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let bin = fake_deploy(
            dir.path(),
            "echo 'decommission: 503 service unavailable' >&2\nexit 1",
        );
        let err = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs {
                record_path: &rec,
                token: "tok",
                release_addresses: false,
            })
            .unwrap_err();
        match err {
            BridgeError::SubprocessFailed { rc, stderr } => {
                assert_eq!(rc, 1);
                assert!(stderr.contains("503 service unavailable"), "{stderr}");
            }
            e => panic!("wanted SubprocessFailed, got {e:?}"),
        }
    }

    /// WAVE-5 REPAIR REGRESSION — the serde hop that has now dropped a
    /// field twice.
    ///
    /// `recipient_book::merge_and_pack_sbpx` produces the creds file
    /// `users-pack-sbp[x]` reads by calling `serde_json::to_value` on
    /// these structs. A field the box sends and the struct omits is
    /// discarded there, silently, with no error at any layer — that is
    /// how `mux_inbound` was inert for a wave and how `anytls_password`
    /// would have made every wizard-minted pack for an anytls relay
    /// fail to build.
    ///
    /// This asserts the OUTPUT of that exact call, not the struct
    /// definition, so it fails for a `skip_serializing_if` as well as
    /// for a missing field. `tools/check-creds-mirror.mjs` is the
    /// static half; this is the runtime half.
    #[test]
    fn creds_serialise_every_field_the_minter_reads() {
        // The wire names publisher/deploy/mgmt.UserCreds declares.
        // Keep in step with that struct — the gate script enforces it.
        const WIRE: &[&str] = &[
            "name",
            "vless_uuid",
            "reality_short_id",
            "hy2_password",
            "naive_password",
            "ws_path",
            "provisioned_at_unix",
            "reality_public_key",
            "tls_cert_sha256",
            "tls_cert_pem",
            "cover_sni",
            "mux_inbound",
            "tuic_uuid",
            "tuic_password",
            "ss_password",
            "ss_method",
            "anytls_password",
        ];

        let prov = serde_json::to_value(UserCredsResult::default()).unwrap();
        for k in WIRE {
            assert!(
                prov.get(k).is_some(),
                "UserCredsResult serialises without {k:?}; the creds file the pack step \
                 reads would not carry it and the route would be refused or minted dead"
            );
        }

        let rot = serde_json::to_value(RotateCredentialsResult::default()).unwrap();
        for k in WIRE {
            assert!(
                rot.get(k).is_some(),
                "RotateCredentialsResult serialises without {k:?}; a rotation would hand \
                 the minter a pack missing that family"
            );
        }
    }

    // ---- server visibility (R1) ----------------------------------

    /// The `account-audit --with-servers` golden the Go side tests
    /// against (G2). One file, so a field added there and not here
    /// fails this crate's tests.
    const WITH_SERVERS_GOLDEN: &str = include_str!(
        "../../../../publisher/deploy/cli/testdata/account_audit_with_servers.golden.json"
    );

    #[test]
    fn with_servers_fields_parse() {
        let r: AccountAuditReport = serde_json::from_str(WITH_SERVERS_GOLDEN).unwrap();
        assert!(r.servers_listed && r.leftovers_complete && r.pricing_complete);
        assert_eq!(r.currency, "EUR");
        assert_eq!(r.checked_at, "2026-12-13T09:00:00Z");
        assert_eq!(r.servers.len(), 2);
        let daal = &r.servers[0];
        assert_eq!((daal.id.as_str(), daal.location.as_str()), ("58123401", "fsn1"));
        assert_eq!(daal.created, "2026-11-19T10:02:11Z");
        assert!(daal.daal_marked && daal.provable && daal.derived_name);
        assert_eq!(daal.labels.get("managed-by").map(String::as_str), Some("daal-deploy"));
        assert_eq!(daal.monthly_cents, Some(519));
        assert_eq!(daal.saves_cents, Some(459));
        assert_eq!(daal.price_parts.floating_ips, Some(60));
        assert_eq!(daal.claim, Some(ServerClaimRow { by: "id".into(), record_index: 0 }));
        assert_eq!(daal.floating_ip_ids, vec!["888".to_string()]);
        let other = &r.servers[1];
        assert!(other.delete_protected && other.backups && !other.primary_ipv4_auto_delete);
        assert_eq!(other.price_parts.volumes, None, "unknown stays unknown, never 0");
        assert!(!other.price_known);
        assert_eq!(other.claim, None);
        assert_eq!(r.leftovers.len(), 3);
        assert_eq!(r.leftovers[2].monthly_cents, None);
        assert_eq!(r.leftovers[2].size_gb, 50);
        assert!(r.leftovers[0].reclaimable);
    }

    /// An old helper (no `--with-servers`) sends none of the new fields:
    /// the list was not made, which must never read as "no servers".
    #[test]
    fn old_audit_json_reads_as_not_listed() {
        let r: AccountAuditReport = serde_json::from_str(
            r#"{"provider":"hetzner","resources":null,"server_list_complete":true,"warnings":null,"known":null}"#,
        )
        .unwrap();
        assert!(!r.servers_listed && !r.leftovers_complete && !r.pricing_complete);
        assert!(r.servers.is_empty() && r.leftovers.is_empty());
        assert_eq!(r.currency, "");
    }

    /// Answers the silent-drop warning on `ServerTypeOption.currency`:
    /// every key the helper writes survives a parse and a re-serialise.
    #[test]
    fn bridge_round_trip_keeps_every_server_field() {
        fn missing(path: &str, a: &serde_json::Value, b: &serde_json::Value, out: &mut Vec<String>) {
            match (a, b) {
                (serde_json::Value::Object(x), serde_json::Value::Object(y)) => {
                    for (k, v) in x {
                        match y.get(k) {
                            None => out.push(format!("{path}.{k}")),
                            Some(w) => missing(&format!("{path}.{k}"), v, w, out),
                        }
                    }
                }
                (serde_json::Value::Array(x), serde_json::Value::Array(y)) => {
                    if x.len() != y.len() {
                        out.push(format!("{path}[len {} != {}]", x.len(), y.len()));
                    }
                    for (i, (v, w)) in x.iter().zip(y).enumerate() {
                        missing(&format!("{path}[{i}]"), v, w, out);
                    }
                }
                _ => {}
            }
        }
        let input: serde_json::Value = serde_json::from_str(WITH_SERVERS_GOLDEN).unwrap();
        let parsed: AccountAuditReport = serde_json::from_value(input.clone()).unwrap();
        let output = serde_json::to_value(&parsed).unwrap();
        let mut lost = Vec::new();
        missing("", &input, &output, &mut lost);
        assert!(lost.is_empty(), "fields dropped by the bridge: {lost:?}");
        // And the values the money and the place depend on came back as sent.
        for k in ["servers", "leftovers"] {
            assert_eq!(input[k], output[k], "{k}");
        }
    }

    /// A helper older than `--with-servers` is asked again without it.
    #[cfg(unix)]
    #[test]
    fn audit_with_servers_falls_back_for_an_old_helper() {
        let dir = tempfile::tempdir().unwrap();
        let log = dir.path().join("argv.log");
        let bin = fake_deploy(
            dir.path(),
            &format!(
                r#"echo "$*" >> '{}'
case "$*" in
  *--with-servers*) echo 'flag provided but not defined: -with-servers' >&2; exit 2;;
esac
echo '{{"provider":"hetzner","resources":[],"server_list_complete":true,"warnings":[],"known":[]}}'"#,
                log.display()
            ),
        );
        let r = SubprocessRunner::new(Some(bin))
            .run_account_audit("hetzner", "tok-SECRET", &[], true)
            .unwrap();
        assert!(r.server_list_complete && !r.servers_listed);
        let argv = std::fs::read_to_string(&log).unwrap();
        let calls: Vec<&str> = argv.lines().filter(|l| l.contains("account-audit")).collect();
        assert_eq!(calls.len(), 2, "{argv}");
        assert!(calls[0].contains("--with-servers") && !calls[1].contains("--with-servers"));
        assert!(!argv.contains("tok-SECRET"));

        // A helper that knows the flag is asked once, with it.
        let log2 = dir.path().join("argv2.log");
        let bin = fake_deploy(
            dir.path(),
            &format!(
                "echo \"$*\" >> '{}'\ncat <<'JSON'\n{}\nJSON",
                log2.display(),
                WITH_SERVERS_GOLDEN
            ),
        );
        let r = SubprocessRunner::new(Some(bin))
            .run_account_audit("hetzner", "tok", &[], true)
            .unwrap();
        assert!(r.servers_listed && r.servers.len() == 2);
        let argv = std::fs::read_to_string(&log2).unwrap();
        let calls: Vec<&str> = argv.lines().filter(|l| l.contains("account-audit")).collect();
        assert_eq!(calls.len(), 1, "{argv}");
        assert!(calls[0].contains("--with-servers"));

        // Any other failure is not retried.
        let bin = fake_deploy(dir.path(), "echo 'hcloud: 401 unauthorized' >&2\nexit 1");
        let e = SubprocessRunner::new(Some(bin))
            .run_account_audit("hetzner", "tok", &[], true)
            .unwrap_err();
        assert!(matches!(e, BridgeError::SubprocessFailed { rc: 1, .. }));
    }

    #[test]
    fn delete_server_args_render() {
        let recs = vec![PathBuf::from("/s/a.json"), PathBuf::from("/s/b.json")];
        let ids = vec!["11".to_string(), "12".to_string()];
        let ips = vec!["203.0.113.7".to_string()];
        let args = AccountDeleteServerArgs {
            provider: "hetzner",
            token: "tok-SECRET",
            record_files: &recs,
            server_id: "555",
            expect_name: "web 1",
            expect_created_rfc3339: "2025-03-02T08:00:00Z",
            expect_ipv4: Some("198.51.100.50"),
            claim_server_ids: &ids,
            claim_ips: &ips,
        };
        let argv: Vec<String> = account_delete_server_argv(&args, Path::new("/t/tok"))
            .into_iter()
            .map(|a| a.to_string_lossy().into_owned())
            .collect();
        assert_eq!(
            argv,
            [
                "account-delete-server",
                "--provider", "hetzner",
                "--token-file", "/t/tok",
                "--record-file", "/s/a.json",
                "--record-file", "/s/b.json",
                "--server-id", "555",
                "--expect-name", "web 1",
                "--expect-created", "2025-03-02T08:00:00Z",
                "--expect-ipv4", "198.51.100.50",
                "--claim-server-id", "11",
                "--claim-server-id", "12",
                "--claim-ip", "203.0.113.7",
                "--yes", "--json",
            ]
        );
        // No address seen: no --expect-ipv4 at all.
        let args = AccountDeleteServerArgs { expect_ipv4: Some(" "), ..args };
        let argv: Vec<String> = account_delete_server_argv(&args, Path::new("/t/tok"))
            .into_iter()
            .map(|a| a.to_string_lossy().into_owned())
            .collect();
        assert!(!argv.iter().any(|a| a == "--expect-ipv4"), "{argv:?}");
    }

    #[cfg(unix)]
    #[test]
    fn delete_server_reads_the_report_and_an_old_helper_is_too_old() {
        let dir = tempfile::tempdir().unwrap();
        let log = dir.path().join("argv.log");
        let run = |script: &str| {
            let bin = fake_deploy(dir.path(), script);
            SubprocessRunner::new(Some(bin)).run_account_delete_server(AccountDeleteServerArgs {
                provider: "hetzner",
                token: "tok-SECRET",
                record_files: &[],
                server_id: "555",
                expect_name: "web-1",
                expect_created_rfc3339: "2025-03-02T08:00:00Z",
                expect_ipv4: None,
                claim_server_ids: &[],
                claim_ips: &[],
            })
        };
        let rep = run(&format!(
            "echo \"$*\" >> '{}'\necho '{{\"provider\":\"hetzner\",\"outcomes\":[{{\"kind\":\"server\",\"id\":\"555\",\"deleted\":true,\"code\":\"deleted\",\"reason\":\"gone\"}},{{\"kind\":\"firewall\",\"id\":\"9\",\"deleted\":true,\"code\":\"deleted\"}}],\"warnings\":[\"primary_ip_left:777\"]}}'",
            log.display()
        ))
        .unwrap();
        assert_eq!(rep.outcomes.len(), 2);
        assert_eq!((rep.outcomes[0].code.as_str(), rep.outcomes[0].deleted), ("deleted", true));
        assert_eq!(rep.warnings, vec!["primary_ip_left:777".to_string()]);
        let argv = std::fs::read_to_string(&log).unwrap();
        assert!(argv.contains("account-delete-server") && argv.contains("--yes"), "{argv}");
        assert!(!argv.contains("tok-SECRET"), "{argv}");
        // A refusal is a report, not an error.
        let rep = run(r#"echo '{"outcomes":[{"kind":"server","id":"555","deleted":false,"code":"kept_changed"}],"warnings":null}'"#)
            .unwrap();
        assert_eq!(rep.outcomes[0].code, "kept_changed");
        // A helper without the verb.
        let e = run("echo 'unknown subcommand \"account-delete-server\"' >&2\nexit 2").unwrap_err();
        assert!(verb_unknown(&e), "{e}");
    }

    /// Exit 8 from `decommission` or `reprovision`: the server now runs
    /// another relay. Its own error, so no caller reads it as a failure
    /// to retry, and the app's code is E_SERVER_REUSED.
    #[cfg(unix)]
    #[test]
    fn exit_8_is_server_reused() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let script = r#"echo '{"server_deleted":false,"ssh_key_deleted":false,"firewall_deleted":false}'
echo 'server_reused: 58123401 now runs another relay' >&2
echo 'decommission: hetzner: the server now runs another relay' >&2
exit 8"#;
        let bin = fake_deploy(dir.path(), script);
        let e = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs { record_path: &rec, token: "tok", release_addresses: true })
            .unwrap_err();
        match &e {
            BridgeError::ServerReused { server_id, addresses } => {
                assert_eq!(server_id, "58123401");
                assert_eq!(*addresses, None, "no addresses array: the helper did not look");
            }
            other => panic!("{other:?}"),
        }
        let w = crate::commands::map_deploy_err(e);
        assert!(w.to_string().starts_with("E_SERVER_REUSED: 58123401"), "{w}");

        let bin = fake_deploy(
            dir.path(),
            "echo 'server_reused: 777 now runs another relay' >&2\nexit 8",
        );
        let e = SubprocessRunner::new(Some(bin))
            .run_reprovision(ReprovisionArgs {
                record_path: &rec,
                token: "tok",
                regen_credentials: false,
                new_sni: None,
                new_ws_path: None,
                new_toolbox_profile: None,
            })
            .unwrap_err();
        assert!(matches!(&e, BridgeError::ServerReused { server_id, .. } if server_id == "777"), "{e:?}");
        // The record was left as it was.
        assert_eq!(std::fs::read_to_string(&rec).unwrap(), "{}");
    }

    /// Exit 8 with `--release-addresses`: the helper gave back the
    /// relay's free addresses, and the bridge carries what it did.
    #[cfg(unix)]
    #[test]
    fn exit_8_carries_the_address_outcomes() {
        let dir = tempfile::tempdir().unwrap();
        let rec = dir.path().join("rec.json");
        std::fs::write(&rec, "{}").unwrap();
        let script = r#"echo '{"server_deleted":false,"addresses":[{"id":"fip-1","ip":"203.0.113.9","released":true,"code":"released"},{"id":"fip-2","ip":"203.0.113.10","released":false,"code":"release_failed","error":"503"}]}'
echo 'server_reused: 58123401 now runs another relay' >&2
exit 8"#;
        let bin = fake_deploy(dir.path(), script);
        let e = SubprocessRunner::new(Some(bin))
            .run_decommission(DecommissionArgs { record_path: &rec, token: "tok", release_addresses: true })
            .unwrap_err();
        let BridgeError::ServerReused { addresses: Some(a), .. } = &e else { panic!("{e:?}") };
        assert_eq!(a.len(), 2);
        assert!(a[0].released && a[1].code == "release_failed", "{a:?}");
    }
}
