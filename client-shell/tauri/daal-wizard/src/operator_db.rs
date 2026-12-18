//! SQLite-backed OperatorRecord persistence.
//!
//! The wizard writes a `pre-provision` row to `operators` after
//! screen 3 (publisher key generated or imported). FRP-4b later
//! flips the row to `provisioned`. FRP-7 may flip it to
//! `decommissioned`.
//!
//! Schema migrations live in `../migrations/V###__name.sql` and are
//! embedded into the binary via `include_str!`. A `schema_migrations`
//! table tracks which versions have been applied; the runner is
//! idempotent.

use std::path::{Path, PathBuf};
use std::sync::Mutex;

use rusqlite::{params, Connection, OptionalExtension};
use thiserror::Error;

#[derive(Debug, Error)]
pub enum DbError {
    #[error("sqlite: {0}")]
    Sqlite(#[from] rusqlite::Error),
    #[error("io: {0}")]
    Io(#[from] std::io::Error),
    #[error("operator not found: id={0}")]
    NotFound(i64),
    /// V014: a revert was asked for on a rotation that cannot be undone
    /// by re-activating the previous pack, because the relay that pack
    /// names is gone. Carries the stored, operator-facing reason.
    #[error("E_ROTATION_IRREVERSIBLE: this rotation cannot be undone by going back to the previous pack — {reason}. The way back is another rotation")]
    Irreversible { operator_id: i64, reason: String },
}

pub type Result<T> = std::result::Result<T, DbError>;

#[derive(Debug)]
struct Migration {
    version: i64,
    name: &'static str,
    sql: &'static str,
}

const MIGRATIONS: &[Migration] = &[
    Migration {
        version: 1,
        name: "operators",
        sql: include_str!("../migrations/V001__operators.sql"),
    },
    Migration {
        version: 2,
        name: "signed_sbp",
        sql: include_str!("../migrations/V002__signed_sbp.sql"),
    },
    Migration {
        version: 3,
        name: "signed_sbps_history",
        sql: include_str!("../migrations/V003__signed_sbps_history.sql"),
    },
    Migration {
        version: 4,
        name: "subkeys",
        sql: include_str!("../migrations/V004__subkeys.sql"),
    },
    Migration {
        version: 5,
        name: "cdn_fronts",
        sql: include_str!("../migrations/V005__cdn_fronts.sql"),
    },
    Migration {
        version: 6,
        name: "signed_sbps_rotation_kind",
        sql: include_str!("../migrations/V006__signed_sbps_rotation_kind.sql"),
    },
    Migration {
        version: 7,
        name: "operators_mgmt_plane",
        sql: include_str!("../migrations/V007__operators_mgmt_plane.sql"),
    },
    Migration {
        version: 8,
        name: "cells",
        sql: include_str!("../migrations/V008__cells.sql"),
    },
    Migration {
        version: 9,
        name: "recipient_book",
        sql: include_str!("../migrations/V009__recipient_book.sql"),
    },
    Migration {
        version: 10,
        name: "recipient_identity",
        sql: include_str!("../migrations/V010__recipient_identity.sql"),
    },
    Migration {
        version: 11,
        name: "recipient_identity_history",
        sql: include_str!("../migrations/V011__recipient_identity_history.sql"),
    },
    Migration {
        version: 12,
        name: "operators_nickname_helper_ip",
        sql: include_str!("../migrations/V012__operators_nickname_helper_ip.sql"),
    },
    Migration {
        version: 13,
        name: "freshness_endpoints",
        sql: include_str!("../migrations/V013__freshness_endpoints.sql"),
    },
    Migration {
        version: 14,
        name: "signed_sbps_reversibility",
        sql: include_str!("../migrations/V014__signed_sbps_reversibility.sql"),
    },
    Migration {
        version: 15,
        name: "relay_identity",
        sql: include_str!("../migrations/V015__relay_identity.sql"),
    },
    Migration {
        version: 16,
        name: "publisher_alone",
        sql: include_str!("../migrations/V016__publisher_alone.sql"),
    },
    Migration {
        version: 17,
        name: "publisher_backup",
        sql: include_str!("../migrations/V017__publisher_backup.sql"),
    },
    Migration {
        version: 18,
        name: "restore_unsettled",
        sql: include_str!("../migrations/V018__restore_unsettled.sql"),
    },
    Migration {
        version: 19,
        name: "relay_addons",
        sql: include_str!("../migrations/V019__relay_addons.sql"),
    },
    Migration {
        version: 20,
        name: "recipients_readd",
        sql: include_str!("../migrations/V020__recipients_readd.sql"),
    },
    Migration {
        version: 21,
        name: "relay_addons_notes",
        sql: include_str!("../migrations/V021__relay_addons_notes.sql"),
    },
    Migration {
        version: 22,
        name: "hello_name",
        sql: include_str!("../migrations/V022__hello_name.sql"),
    },
    Migration {
        version: 23,
        name: "servers_check",
        sql: include_str!("../migrations/V023__servers_check.sql"),
    },
];

/// The highest migration version this build knows. A publisher backup
/// records it, and a restore refuses a backup from a higher one.
pub fn current_schema_version() -> i64 {
    MIGRATIONS.last().map(|m| m.version).unwrap_or(0)
}

/// V015: one relay's identity as last learned, and the identity its
/// active pack commits to. See the migration for why both are kept.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct RelayIdentityRow {
    pub identity_json: String,
    /// `"relay"` | `"reply"` | `""`.
    pub identity_source: String,
    pub box_fingerprint: String,
    pub learned_at_unix: i64,
    pub committed_json: String,
    pub committed_at_unix: i64,
    pub uncommitted_json: String,
    pub healed_for: String,
}

/// An old address a relay still answers on after an address move,
/// kept as an object element of `operators.unreleased_addresses_json`
/// (design-2G A2). Only the person gives it back, from the relay's
/// card; nothing gives it back by itself.
///
/// `kept` says why: `not_told` (the update naming the new address was
/// not confirmed out), `not_recorded` (the move stands with no history
/// row), `undo_failed` (the move could neither finish nor be put back),
/// `standby_switch` (the address a switch to the standby left),
/// `leaked_new` (the NEW address of a move that was put back, which
/// could not be given back), `release_failed` (a give-back failed; only
/// written by builds before `failed`, which now keeps the reason).
#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct KeptAddress {
    pub kept: String,
    pub ip: String,
    pub fip_id: String,
    #[serde(default)]
    pub at: i64,
    /// A give-back was tried and failed. `kept` keeps its reason, so an
    /// old address people may still be on is not called safe because a
    /// give-back once failed (review G-10).
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub failed: bool,
    /// KEPT-ID-CHECK: the hosting company names another address for
    /// `fip_id` than `ip` (E_ADDRESS_MISMATCH). The stored pair is wrong;
    /// a retry would fail the same way, and repairing it from the
    /// provider's side could give back an address people are on. It
    /// stays listed (it may cost money) with no give-back button.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub mismatch: bool,
    /// The refresh addresses (public URLs) the files people held named
    /// when the address was kept. Only these can confirm the update is
    /// out: a refresh address added later is in nobody's file (review
    /// G-3). `None` on an entry of an older build: the current pack's
    /// list is used then.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub files_mirrors: Option<Vec<String>>,
    /// The relay's GitHub note switch was on when the address was kept
    /// (KEPT-SWITCH-REMOVED, reviews GB-7, RR-3). Some files made then
    /// name the note. If the switch is gone later, those people learn
    /// nothing from it and the note side can never be confirmed. False
    /// (absent) on an entry of an older build: the switch as it is now.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub note_on: bool,
}

/// A refresh address the person removed while its last document may
/// still verify on a phone (review RR-1). Removing an address leaves
/// that document up, and a phone that adopted the address asks it
/// before the Google channel and the note, takes the old document and
/// stops there. So for a while it still counts as an address phones
/// ask. Kept as an object element of `operators.unreleased_addresses_json`
/// (no migration). It has no `kept`, `ip` or `fip_id`, so a build before
/// this one skips it, and both lists of addresses ignore it.
#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct RemovedRefresh {
    /// The public address the person removed.
    pub removed_refresh: String,
    /// The last upload attempt there, in unix seconds. A document there
    /// was signed no later than this.
    #[serde(default)]
    pub at: i64,
}

/// What the last look at a relay's download address found (decision
/// D-P2 of 2026-12-09). Kept as an object element of
/// `operators.unreleased_addresses_json`, at most one per relay (no
/// migration). A build before this one skips it and drops it at its next
/// write, which reads as "not seen". Absent, or any part that does not
/// match the relay's current pack, address and upload, reads as not seen
/// (`commands::pack_facts`).
#[derive(Debug, Clone, Default, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct PackSeen {
    /// The SHA-256 the last answered look found at `url`; '' when it
    /// found no file there.
    pub pack_seen: String,
    /// The download address that look asked.
    #[serde(default)]
    pub url: String,
    /// When that look answered, unix seconds; 0 when none has.
    #[serde(default)]
    pub at: i64,
    /// The `now` of the last event whose upload step ran with this
    /// download address: the time it wrote to each endpoint row's
    /// `last_publish_at_unix`. The documents of those uploads name `url`.
    #[serde(default)]
    pub event_at: i64,
    /// The signed pack the documents of that event name: the event's
    /// bundle hash (review REV-1). The documents count for the current
    /// pack only when this equals it. Absent ('') reads as another pack.
    #[serde(default)]
    pub doc_sha: String,
    /// The word of the last answered look (`yes`, `different`,
    /// `not_found`, `too_big`, `redirect`, `wrong_answer`,
    /// `bad_address`), or `helper_too_old` when the helper cannot look
    /// (the seen fact is then left as it was); '' when none answered.
    #[serde(default)]
    pub word: String,
}

/// The column of [`OperatorDb`] that holds four kinds of element; see
/// `OperatorDb::read_column`.
#[derive(Debug, Default)]
struct Column {
    left: Vec<String>,
    kept: Vec<KeptAddress>,
    removed: Vec<RemovedRefresh>,
    pack_seen: Option<PackSeen>,
}

/// `OperatorRow` mirrors a row of the `operators` table.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OperatorRow {
    pub id: i64,
    pub status: String,
    pub operator_record_json: String,
    pub publisher_pub_hex: String,
    pub publisher_priv_keystore_alias: String,
    pub cloud_provider: String,
    pub cloud_token_keystore_alias: String,
    pub created_at_unix: i64,
    pub last_provisioned_at_unix: Option<i64>,
    pub decommissioned_at_unix: Option<i64>,
    /// FRP-4b: hex(sha256(.sbp bytes)) of the latest successful bind.
    pub signed_sbp_sha256: Option<String>,
    /// FRP-4b: relay_pack_id of the latest successful bind.
    pub signed_sbp_relay_pack_id: Option<String>,
    /// FRP-4b: unix-seconds timestamp of the latest successful bind.
    pub signed_sbp_at_unix: Option<i64>,
    /// FRP-10 V007: V2 mgmt-plane port chosen at provision time
    /// in [10000, 65000]. Zero = V1.5 record (no mgmt service).
    /// FRP-10 invariant 27 forbids a fixed constant; the wizard
    /// chose this per-deploy.
    pub mgmt_port: i64,
    /// FRP-10 V007: SHA-256 hex of the box's self-signed leaf
    /// cert (lowercase, 64 chars). Empty = V1.5 record. The
    /// Helper-side mgmt-plane client pins against this on every
    /// L1/L2 call (FRP-10 invariant 26).
    pub mgmt_tls_fingerprint: String,
    /// V012: the user's name for this relay ("Mum's relay"). Empty
    /// when unset; callers fall back to `#{id} · provider/region`.
    pub nickname: String,
    /// V012: the publisher's outbound public IP. `daal-deploy`
    /// punches an ephemeral cloud-firewall rule for it immediately
    /// before every mgmt-plane call, so an empty value means no
    /// mgmt call can succeed. Persisted here (rather than passed as
    /// a per-call parameter, as it was before V012) so it survives
    /// a relaunch.
    pub helper_ip: String,
    /// V012: where `helper_ip` came from — "auto" | "manual" |
    /// "whoami". Diagnostic only; nothing branches on it.
    pub helper_ip_source: String,
    /// V012: when `helper_ip` was last written. Diagnostic only.
    pub helper_ip_at_unix: i64,
    /// V013: the freshness mirror set that is actually inside the pack
    /// this relay's recipients are holding, as a JSON array of
    /// "<provider>=<url>" strings. Empty means the currently-signed
    /// pack has no way to hear about a rotation, which is true for
    /// every pack signed before Wave 3 Step 8 and for every relay whose
    /// publisher has not configured enough mirrors. The UI branches on
    /// this to decide whether a rotation ends in "it will heal itself"
    /// or in "you have to deliver files by hand"; nothing may infer
    /// that from the presence of configured endpoints, because
    /// configuring one does not retroactively change a signed bundle
    /// somebody already imported.
    pub freshness_mirrors_in_pack: String,
    /// V013: publisher-controlled HTTPS URL where the signed .sbp is
    /// downloadable. The freshness document points at it; without it no
    /// document can be built at all.
    pub freshness_pack_url: String,
    /// V013: the highest freshness-document sequence published for this
    /// relay. The publish path passes max(this + 1, now) so a machine
    /// whose clock went backwards cannot mint a document every recipient
    /// will reject as a rollback while the panel goes green.
    pub freshness_last_sequence: i64,
}

/// `FreshnessEndpointRow` mirrors a row of the V013
/// `freshness_endpoints` table. Contains routing only — the
/// credential lives under `secret_alias` in DeviceCustody, and this
/// struct is safe to serialise straight to the UI.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct FreshnessEndpointRow {
    pub id: i64,
    pub operator_id: i64,
    /// "r2" | "ghpages" — the provider identity. The UI counts
    /// DISTINCT kinds, because two buckets at one provider fall over
    /// together.
    pub kind: String,
    pub position: i64,
    pub public_base_url: String,
    pub account_id: String,
    pub bucket: String,
    pub key_prefix: String,
    pub gh_owner: String,
    pub gh_repo: String,
    pub gh_path_prefix: String,
    pub gh_branch: String,
    pub secret_alias: String,
    pub created_unix: i64,
    pub last_publish_at_unix: i64,
    pub last_publish_ok: bool,
    pub last_publish_status: i64,
    pub last_publish_detail: String,
    pub last_published_url: String,
}

/// V014: what a rotation did to the relay the PREVIOUS pack names.
///
/// This is the input to [`OperatorDb::revert_to_previous_sbp`]'s refusal,
/// and it is recorded at rotation time because it cannot be recovered
/// afterwards. "Revert" on this ladder means re-activating the
/// superseded history row so the wizard hands that .sbp out again; that
/// is only ever a recovery if the thing the .sbp dials is still there.
///
/// Deliberately an enum rather than a `(bool, String)`: a dead pack with
/// no explanation is a state the operator cannot act on, and this makes
/// it unrepresentable.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum PriorPackFate {
    /// The endpoint the superseded pack names still answers, so
    /// re-activating that pack is a genuine recovery.
    ///
    /// Exactly one rung produces this today: an L3 that moved off the
    /// server's own PRIMARY address. That address cannot be released —
    /// the provider owns it for the life of the server — so it keeps
    /// serving after the swap, deliberately, and the previous pack keeps
    /// connecting. Every other rung either deletes the box, hands the
    /// address back, or re-points the CDN.
    StillServes,
    /// The endpoint the superseded pack names is gone. The string is the
    /// operator-facing sentence saying what happened to it, shown when a
    /// revert is refused.
    Dead(String),
}

impl PriorPackFate {
    fn still_serves(&self) -> bool {
        matches!(self, PriorPackFate::StillServes)
    }

    /// The stored reason. Empty iff [`PriorPackFate::StillServes`]. A
    /// `Dead` with an empty string would be a refusal the operator
    /// cannot act on, so it is normalised to a sentence that at least
    /// says the wizard does not know.
    fn dead_reason(&self) -> &str {
        match self {
            PriorPackFate::StillServes => "",
            PriorPackFate::Dead(r) if r.trim().is_empty() => {
                "this rotation did not record what became of the previous pack's relay, so the wizard cannot promise it still answers"
            }
            PriorPackFate::Dead(r) => r,
        }
    }
}


/// `SignedSbpRow` mirrors a row of the V003 `signed_sbps` history
/// table. `active = true` ⇒ the currently-published bundle.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct SignedSbpRow {
    pub id: i64,
    pub operator_id: i64,
    pub signed_at_unix: i64,
    pub sbp_path: String,
    pub sbp_sha256: String,
    pub relay_pack_id: String,
    pub route_count: i64,
    pub rotation_reason: String,
    pub active: bool,
    /// FRP-9 V006: machine-readable rotation kind tag. Empty
    /// string for legacy rows whose kind cannot be inferred.
    /// One of: "", "direct_l1".."direct_l6", "cdn_path",
    /// "cdn_hostname", "cdn_origin".
    #[serde(default)]
    pub rotation_kind: String,
    /// V014: did the pack this rotation SUPERSEDED still reach a live
    /// relay at the moment this row was committed?
    ///
    /// False for every destroy-and-rebuild rung (L1/L2/L4/L5/L6 all run
    /// reprovision + provision), for an L3 that released the address it
    /// moved off, and for the CDN rungs that re-pointed a path or a
    /// hostname. True for exactly one shape on the current ladder: an
    /// L3 that moved off the server's own PRIMARY address, which the
    /// provider will not let anyone release, so the old pack keeps
    /// connecting. See [`OperatorDb::revert_to_previous_sbp`].
    #[serde(default)]
    pub prior_pack_still_serves: bool,
    /// V014: the operator-facing sentence for why the superseded pack
    /// is dead. Empty iff `prior_pack_still_serves`.
    #[serde(default)]
    pub prior_pack_dead_reason: String,
}

/// `SubkeyRow` mirrors a row of the V004 `subkeys` history
/// table (FRP-7.5). `active = true` ⇒ the sub-key currently used
/// by the wizard for re-signing. Cert / priv / pub paths point
/// at the on-disk artefacts produced by `publisher.Subkey`; the
/// priv bytes themselves are NEVER stored in the DB.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct SubkeyRow {
    pub id: i64,
    pub operator_id: i64,
    pub subkey_fingerprint_hex: String,
    pub subkey_pub_path: String,
    pub subkey_priv_path: String,
    pub subkey_cert_path: String,
    pub cert_json: String,
    pub label: String,
    pub valid_from_unix: i64,
    pub valid_until_unix: i64,
    pub rotated_at_unix: i64,
    pub active: bool,
}

/// `CdnFrontRow` mirrors a row of the V005 `cdn_fronts` table
/// (FRP-8). One row per cdn_fronted candidate the FRP has
/// provisioned; the wizard's CDN screen 2.5 inserts rows here
/// and the binder reads them at bundle bind time to populate
/// the per-candidate `_cdn_attestation` sub-object.
///
/// Position B (phase doc §13 rule 5): only public CDN metadata
/// lives here. The Cloudflare API token is in the OS keystore
/// (`daal.cloudflare.<operator_id>.token`); Origin CA priv +
/// AOP client cert priv are on disk at mode 0o600 and only
/// their paths are recorded.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct CdnFrontRow {
    pub id: i64,
    pub operator_id: i64,
    pub hostname: String,
    pub zone_id: String,
    pub public_path: String,
    pub origin_path: String,
    pub worker_route_id: String,
    pub origin_ca_fingerprint: String,
    pub origin_ca_cert_path: String,
    pub origin_ca_priv_path: String,
    pub aop_client_cert_path: String,
    pub aop_enabled: bool,
    pub firewall_id: String,
    pub dns_only_present: bool,
    pub edge_ranges_fetched_unix: i64,
    pub last_verified_unix: i64,
    pub created_unix: i64,
}

/// `OperatorDb` is a thin wrapper over a SQLite connection with a
/// fixed migration set. Open via [`OperatorDb::open_at`].
pub struct OperatorDb {
    conn: Mutex<Connection>,
}

impl OperatorDb {
    /// Open the database at `path` (created if missing) and apply
    /// any pending migrations. Idempotent.
    /// Point stored file paths at `staging_dir` when the state moved.
    ///
    /// The tables listed in `publisher_backup::PATH_COLUMNS` store
    /// absolute paths into the staging directory. When an update moved a
    /// phone's state (see `adopt_earlier_state`), those paths still name
    /// the old place and every file looks missing. A path that does not
    /// exist, has a `staging` component, and whose remainder does exist
    /// under `staging_dir` is rewritten. Idempotent; returns how many
    /// values changed.
    pub fn repair_moved_paths(&self, staging_dir: &Path) -> Result<usize> {
        let conn = self.conn.lock().expect("operator db lock");
        let mut changed = 0;
        for (table, col) in crate::publisher_backup::PATH_COLUMNS {
            let exists: bool = conn
                .query_row(
                    "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?1",
                    [table],
                    |r| r.get::<_, i64>(0),
                )
                .map(|n| n > 0)
                .unwrap_or(false);
            if !exists {
                continue;
            }
            let rows: Vec<(i64, String)> = {
                let mut st = conn.prepare(&format!(
                    "SELECT rowid, {col} FROM {table} WHERE {col} IS NOT NULL AND {col} != ''"
                ))?;
                let it = st.query_map([], |r| Ok((r.get(0)?, r.get(1)?)))?;
                it.collect::<std::result::Result<_, _>>()?
            };
            for (rowid, old) in rows {
                let old_path = Path::new(&old);
                if !old_path.is_absolute() || old_path.exists() {
                    continue;
                }
                let comps: Vec<_> = old_path.components().collect();
                let Some(i) = comps.iter().rposition(|c| c.as_os_str() == "staging") else {
                    continue;
                };
                let mut new_path = staging_dir.to_path_buf();
                for c in &comps[i + 1..] {
                    new_path.push(c.as_os_str());
                }
                if new_path == old_path || !new_path.exists() {
                    continue;
                }
                conn.execute(
                    &format!("UPDATE {table} SET {col} = ?1 WHERE rowid = ?2"),
                    rusqlite::params![new_path.to_string_lossy(), rowid],
                )?;
                changed += 1;
            }
        }
        Ok(changed)
    }

    pub fn open_at(path: impl AsRef<Path>) -> Result<Self> {
        let path = path.as_ref();
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent)?;
        }
        let conn = Connection::open(path)?;
        conn.pragma_update(None, "journal_mode", &"WAL")?;
        conn.pragma_update(None, "foreign_keys", &"ON")?;
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        db.run_migrations()?;
        Ok(db)
    }

    /// A panic wipe is about to delete the state directory: let go of
    /// the database file and its -wal / -shm. Windows refuses to delete a
    /// file SQLite has open, so with the handle kept the wipe could not
    /// remove the directory (Windows VM, 2026-12-17). The handle moves to
    /// an empty in-memory database with the same tables, so a call that
    /// lands while the wipe runs answers "nothing" instead of failing;
    /// [`reopen_empty_at`](Self::reopen_empty_at) opens the file again
    /// once the state is gone. Nothing written after this reaches disk.
    pub fn release_for_wipe(&self) -> Result<()> {
        {
            let mut conn = self.conn.lock().unwrap_or_else(|p| p.into_inner());
            let mem = Connection::open_in_memory()?;
            mem.pragma_update(None, "foreign_keys", &"ON")?;
            let old = std::mem::replace(&mut *conn, mem);
            // Closing checkpoints the WAL into the file and removes the
            // -wal / -shm; a failed close still drops the handle.
            if let Err((c, e)) = old.close() {
                drop(c);
                return Err(e.into());
            }
        }
        self.run_migrations()
    }

    /// After a panic wipe removed the state directory: drop the handle
    /// on the deleted file and start over with an empty database at
    /// `path` (WIPE-AFTER-CARD, walk 2026-12-12).
    ///
    /// Until the app was restarted, the open handle kept reading the
    /// deleted file — the publisher's servers and people were still on
    /// screen after the wipe. The old connection is closed first, then
    /// whatever is left at `path` (and its -wal / -shm / -journal) is
    /// removed, and a new database is opened and migrated. On an error
    /// the handle is left on an empty in-memory database, never on the
    /// old file.
    pub fn reopen_empty_at(&self, path: impl AsRef<Path>) -> Result<()> {
        let path = path.as_ref();
        {
            let mut conn = self.conn.lock().unwrap();
            let old = std::mem::replace(&mut *conn, Connection::open_in_memory()?);
            drop(old);
            let mut leftovers = vec![path.to_path_buf()];
            for sfx in ["-wal", "-shm", "-journal"] {
                let mut p = path.as_os_str().to_os_string();
                p.push(sfx);
                leftovers.push(p.into());
            }
            for p in leftovers {
                match std::fs::remove_file(&p) {
                    Ok(()) => {}
                    Err(e) if e.kind() == std::io::ErrorKind::NotFound => {}
                    Err(e) => return Err(e.into()),
                }
            }
            if let Some(parent) = path.parent() {
                std::fs::create_dir_all(parent)?;
            }
            let fresh = Connection::open(path)?;
            fresh.pragma_update(None, "journal_mode", &"WAL")?;
            fresh.pragma_update(None, "foreign_keys", &"ON")?;
            *conn = fresh;
        }
        self.run_migrations()
    }

    /// Run `f` against the raw connection. Used by `publisher_backup`,
    /// which works table by table and needs one transaction across all
    /// of them. `f` must not call back into `OperatorDb` (the lock is
    /// held while it runs).
    pub(crate) fn with_conn<R>(&self, f: impl FnOnce(&mut Connection) -> R) -> R {
        let mut conn = self.conn.lock().unwrap();
        f(&mut conn)
    }

    /// Open an in-memory DB for tests.
    pub fn open_in_memory() -> Result<Self> {
        let conn = Connection::open_in_memory()?;
        conn.pragma_update(None, "foreign_keys", &"ON")?;
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        db.run_migrations()?;
        Ok(db)
    }

    fn run_migrations(&self) -> Result<()> {
        let mut conn = self.conn.lock().unwrap();
        conn.execute(
            "CREATE TABLE IF NOT EXISTS schema_migrations (
                version INTEGER PRIMARY KEY,
                name    TEXT NOT NULL,
                applied_at_unix INTEGER NOT NULL
            )",
            [],
        )?;
        for m in MIGRATIONS {
            let already: Option<i64> = conn
                .query_row(
                    "SELECT version FROM schema_migrations WHERE version = ?1",
                    params![m.version],
                    |row| row.get(0),
                )
                .optional()?;
            if already.is_some() {
                continue;
            }
            let tx = conn.transaction()?;
            tx.execute_batch(m.sql)?;
            tx.execute(
                "INSERT INTO schema_migrations (version, name, applied_at_unix)
                 VALUES (?1, ?2, strftime('%s','now'))",
                params![m.version, m.name],
            )?;
            tx.commit()?;
        }
        Ok(())
    }

    /// Insert a fresh `pre-provision` operator row. Returns the new
    /// row's primary key.
    pub fn insert_pre_provision(
        &self,
        operator_record_json: &str,
        publisher_pub_hex: &str,
        publisher_priv_keystore_alias: &str,
        cloud_provider: &str,
        cloud_token_keystore_alias: &str,
        created_at_unix: i64,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO operators (
                status, operator_record_json,
                publisher_pub_hex, publisher_priv_keystore_alias,
                cloud_provider, cloud_token_keystore_alias,
                created_at_unix
            ) VALUES ('pre-provision', ?1, ?2, ?3, ?4, ?5, ?6)",
            params![
                operator_record_json,
                publisher_pub_hex,
                publisher_priv_keystore_alias,
                cloud_provider,
                cloud_token_keystore_alias,
                created_at_unix,
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// Replace an operator's `operator_record_json` blob.
    pub fn update_record_json(&self, id: i64, json: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET operator_record_json = ?1 WHERE id = ?2",
            params![json, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// Update the cloud-token keystore alias on an operator row.
    pub fn update_token_alias(&self, id: i64, alias: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET cloud_token_keystore_alias = ?1 WHERE id = ?2",
            params![alias, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// Update the publisher pubkey hex + privkey keystore alias on
    /// an operator row.
    pub fn update_publisher_columns(&self, id: i64, pub_hex: &str, priv_alias: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET publisher_pub_hex = ?1, publisher_priv_keystore_alias = ?2
             WHERE id = ?3",
            params![pub_hex, priv_alias, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// Update the cloud-provider slug on an operator row. Used by
    /// the UPDATE branch of `store_cloud_token`, which re-points an
    /// existing pre-provision row at a different provider instead of
    /// inserting a duplicate operator (the Back→Next bug).
    pub fn set_cloud_provider(&self, id: i64, provider: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET cloud_provider = ?1 WHERE id = ?2",
            params![provider, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// V012: set the human nickname for a relay. An empty string
    /// clears it (callers then fall back to `#{id} · provider/region`).
    pub fn set_nickname(&self, id: i64, nickname: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET nickname = ?1 WHERE id = ?2",
            params![nickname, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// V012: persist the publisher's outbound public IP plus its
    /// provenance. `source` is "auto" | "manual" | "whoami" and is
    /// diagnostic only. No validation happens here — the command
    /// layer validates the textual IP form before calling.
    pub fn set_helper_ip(&self, id: i64, helper_ip: &str, source: &str, at_unix: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators
                SET helper_ip = ?1, helper_ip_source = ?2, helper_ip_at_unix = ?3
              WHERE id = ?4",
            params![helper_ip, source, at_unix, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// Read one operator row.
    pub fn get(&self, id: i64) -> Result<OperatorRow> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                // V012 columns are appended LAST so the positional
                // row.get(N) indices in row_to_operator stay stable.
                "SELECT id, status, operator_record_json, publisher_pub_hex,
                        publisher_priv_keystore_alias, cloud_provider,
                        cloud_token_keystore_alias, created_at_unix,
                        last_provisioned_at_unix, decommissioned_at_unix,
                        signed_sbp_sha256, signed_sbp_relay_pack_id, signed_sbp_at_unix,
                        mgmt_port, mgmt_tls_fingerprint,
                        nickname, helper_ip, helper_ip_source, helper_ip_at_unix,
                        freshness_mirrors_in_pack, freshness_pack_url,
                        freshness_last_sequence
                 FROM operators WHERE id = ?1",
                params![id],
                row_to_operator,
            )
            .optional()?;
        row.ok_or(DbError::NotFound(id))
    }

    /// Enumerate all operators, ordered by creation time descending.
    pub fn list(&self) -> Result<Vec<OperatorRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, status, operator_record_json, publisher_pub_hex,
                    publisher_priv_keystore_alias, cloud_provider,
                    cloud_token_keystore_alias, created_at_unix,
                    last_provisioned_at_unix, decommissioned_at_unix,
                    signed_sbp_sha256, signed_sbp_relay_pack_id, signed_sbp_at_unix,
                    mgmt_port, mgmt_tls_fingerprint,
                    nickname, helper_ip, helper_ip_source, helper_ip_at_unix,
                    freshness_mirrors_in_pack, freshness_pack_url,
                    freshness_last_sequence
             FROM operators ORDER BY created_at_unix DESC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt.query_map([], row_to_operator)?.collect();
        Ok(rows?)
    }

    /// FRP-10 V007: stamp the V2 mgmt-plane port + TLS
    /// fingerprint on an operator row. Called by the wizard
    /// after the bootstrap-window relay publishes the box's
    /// self-signed leaf-cert fingerprint. `port` must be in
    /// [10000, 65000] (FRP-10 invariant 27); `fingerprint` must
    /// be 64 hex chars (lowercase). Empty/zero values are
    /// rejected — that means the wizard tried to flip a V1.5
    /// record into a V2 record without the relay handshake.
    pub fn record_mgmt_plane(&self, id: i64, port: i64, fingerprint: &str) -> Result<()> {
        if !(10000..=65000).contains(&port) {
            return Err(DbError::Sqlite(rusqlite::Error::InvalidParameterName(
                format!("mgmt_port {port} outside [10000, 65000]"),
            )));
        }
        let fp = fingerprint.trim().to_lowercase();
        if fp.len() != 64 || !fp.chars().all(|c| c.is_ascii_hexdigit()) {
            return Err(DbError::Sqlite(rusqlite::Error::InvalidParameterName(
                format!("mgmt_tls_fingerprint not 64 hex chars: len={}", fp.len()),
            )));
        }
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET mgmt_port = ?1,
                                  mgmt_tls_fingerprint = ?2
             WHERE id = ?3",
            params![port, fp, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// FRP-4b: flip an operator row to `provisioned` and record
    /// the cloud-side completion timestamp.
    /// The relay's server was DELETED and the replacement was never
    /// built. Records that fact where every screen can see it.
    ///
    /// # Why a status and not just an error
    ///
    /// L4/L5/L6 delete the old server before building the new one
    /// (`reprovision` deliberately does not re-create). When the second
    /// leg fails, the rotation returns an error and nothing else
    /// changes: `update_record_json` and `mark_provisioned` are never
    /// reached, so the row stays byte-identical — still
    /// `status='provisioned'`, still naming the deleted server's id and
    /// its old public address, still `decommissioned_at_unix` unset.
    ///
    /// The app then shows a live relay that does not exist. The
    /// operator's next action is a management call to a dead address,
    /// which fails as a transport error and reads as "network trouble"
    /// rather than "your relay was destroyed". Every subsequent screen
    /// — recipients, address swap, rotate credentials, decommission —
    /// offers an action against a machine that is gone.
    ///
    /// The record itself is deliberately LEFT INTACT. It names the
    /// server id, region and address the failed rebuild destroyed, and
    /// that is the evidence an operator needs when cross-checking the
    /// provider console against what Daal thinks happened. Losing it
    /// would make the orphan harder to find, not easier.
    pub fn mark_rebuild_failed(&self, id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET status = 'rebuild_failed' WHERE id = ?1",
            params![id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    pub fn mark_provisioned(&self, id: i64, provisioned_at_unix: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET status = 'provisioned',
                                  last_provisioned_at_unix = ?1
             WHERE id = ?2",
            params![provisioned_at_unix, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// FRP-4b: stamp the latest signed-SBP metadata on an operator row.
    pub fn record_signed_sbp(
        &self,
        id: i64,
        sbp_sha256: &str,
        relay_pack_id: &str,
        at_unix: i64,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET signed_sbp_sha256 = ?1,
                                  signed_sbp_relay_pack_id = ?2,
                                  signed_sbp_at_unix = ?3
             WHERE id = ?4",
            params![sbp_sha256, relay_pack_id, at_unix, id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        Ok(())
    }

    /// FRP-7: record a rotated `.sbp` in one transaction. Flips
    /// any prior active row for `operator_id` to active=0,
    /// inserts the new row at active=1, and updates the V002
    /// projection columns on the operator. Returns the new row id.
    ///
    /// THIS IS THE ROTATION TRANSACTION, and it is the whole of it. The
    /// three statements below either all land or none do; SQLite gives
    /// that, and this process is the database's only writer. What it
    /// does NOT and cannot cover is the provider mutation that came
    /// before it — the server was already deleted and rebuilt, or the
    /// address already swapped, by the time this opens. Rolling this
    /// back does not un-delete a box. The caller's unwind for the part
    /// that is not transactional is `rotate_execute`'s L3 unwind
    /// (commands.rs); for the destroy-and-rebuild rungs there is no
    /// unwind, and saying so is the point of `fate`.
    ///
    /// `fate` records what this rotation did to the relay the PREVIOUS
    /// pack names. V003's header called Revert "the FRP-side undo
    /// button" and invariant 24 called rotation "reversible"; both were
    /// written before the ladder grew rungs that delete the server.
    /// See [`PriorPackFate`] and [`Self::revert_to_previous_sbp`] for
    /// what reversible now means, and
    /// docs/decisions/0004-one-rotation-executor.md for why.
    #[allow(clippy::too_many_arguments)]
    pub fn record_rotated_sbp(
        &self,
        operator_id: i64,
        signed_at_unix: i64,
        sbp_path: &str,
        sbp_sha256: &str,
        relay_pack_id: &str,
        route_count: i64,
        rotation_reason: &str,
        fate: &PriorPackFate,
    ) -> Result<i64> {
        let mut conn = self.conn.lock().unwrap();
        // Pre-check: operator must exist; return a clean NotFound
        // rather than letting the FK constraint surface as a
        // ConstraintViolation deep inside the tx.
        let exists: Option<i64> = conn
            .query_row(
                "SELECT id FROM operators WHERE id = ?1",
                params![operator_id],
                |r| r.get(0),
            )
            .optional()?;
        if exists.is_none() {
            return Err(DbError::NotFound(operator_id));
        }
        let tx = conn.transaction()?;
        // 1. mark prior active rows inactive
        tx.execute(
            "UPDATE signed_sbps SET active = 0
             WHERE operator_id = ?1 AND active = 1",
            params![operator_id],
        )?;
        // 2. insert the fresh row at active=1, deriving the V006
        // rotation_kind tag from the free-form reason text.
        let rotation_kind = derive_rotation_kind(rotation_reason);
        tx.execute(
            "INSERT INTO signed_sbps (
                operator_id, signed_at_unix, sbp_path, sbp_sha256,
                relay_pack_id, route_count, rotation_reason, active,
                rotation_kind, prior_pack_still_serves, prior_pack_dead_reason
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, 1, ?8, ?9, ?10)",
            params![
                operator_id,
                signed_at_unix,
                sbp_path,
                sbp_sha256,
                relay_pack_id,
                route_count,
                rotation_reason,
                rotation_kind,
                i64::from(fate.still_serves()),
                fate.dead_reason(),
            ],
        )?;
        let new_id = tx.last_insert_rowid();
        // 3. project onto operators.signed_sbp_* fast-read columns
        let n = tx.execute(
            "UPDATE operators SET signed_sbp_sha256 = ?1,
                                  signed_sbp_relay_pack_id = ?2,
                                  signed_sbp_at_unix = ?3
             WHERE id = ?4",
            params![sbp_sha256, relay_pack_id, signed_at_unix, operator_id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        tx.commit()?;
        Ok(new_id)
    }

    /// FRP-9: record an origin-only rotation in the history
    /// table. Per supplement §14.4 the RelayPack is NOT re-signed;
    /// this method writes an `active=0` audit-only row so the
    /// wizard's history view distinguishes L9_CDN_ORIGIN from the
    /// re-signed L1–L8 rotations. The currently-active row is
    /// left active.
    ///
    /// Returns the new history row id.
    pub fn record_origin_only_rotation(
        &self,
        operator_id: i64,
        signed_at_unix: i64,
        rotation_reason: &str,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        // Pre-check: operator must exist.
        let exists: Option<i64> = conn
            .query_row(
                "SELECT id FROM operators WHERE id = ?1",
                params![operator_id],
                |r| r.get(0),
            )
            .optional()?;
        if exists.is_none() {
            return Err(DbError::NotFound(operator_id));
        }
        // Read the currently-active SBP so the audit row carries
        // a self-consistent (sbp_path, sha) pair pointing at the
        // bundle the family is still using.
        let prior: Option<(String, String, String, i64)> = conn
            .query_row(
                "SELECT sbp_path, sbp_sha256, relay_pack_id, route_count
                 FROM signed_sbps
                 WHERE operator_id = ?1 AND active = 1",
                params![operator_id],
                |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?, r.get(3)?)),
            )
            .optional()?;
        let (sbp_path, sbp_sha256, relay_pack_id, route_count) =
            prior.unwrap_or_else(|| (String::new(), String::new(), String::new(), 0));
        let rotation_kind = derive_rotation_kind(rotation_reason);
        conn.execute(
            "INSERT INTO signed_sbps (
                operator_id, signed_at_unix, sbp_path, sbp_sha256,
                relay_pack_id, route_count, rotation_reason, active,
                rotation_kind, prior_pack_still_serves, prior_pack_dead_reason
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, 0, ?8, 0, ?9)",
            params![
                operator_id,
                signed_at_unix,
                sbp_path,
                sbp_sha256,
                relay_pack_id,
                route_count,
                rotation_reason,
                rotation_kind,
                // An L9 row is an AUDIT entry, not a superseded pack: it
                // carries a copy of the still-active bundle's identity and
                // was never active itself. `revert_to_previous_sbp` skips
                // cdn_origin rows when picking a target, and this reason is
                // the belt to that braces — a target it somehow reached
                // would restore a duplicate of the row already active.
                "an origin-only rotation records history without superseding a pack; there is no previous pack to go back to",
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    // -----------------------------------------------------------
    // V013 freshness endpoints (Wave 3 Step 8)
    // -----------------------------------------------------------

    /// Insert one freshness endpoint and return its row id.
    ///
    /// `secret_alias` must already hold the credential in
    /// DeviceCustody: this method is deliberately incapable of
    /// accepting a secret, so there is no code path by which an R2
    /// key or a GitHub PAT can reach SQLite.
    #[allow(clippy::too_many_arguments)]
    pub fn insert_freshness_endpoint(
        &self,
        operator_id: i64,
        kind: &str,
        public_base_url: &str,
        account_id: &str,
        bucket: &str,
        key_prefix: &str,
        gh_owner: &str,
        gh_repo: &str,
        gh_path_prefix: &str,
        gh_branch: &str,
        secret_alias: &str,
        now_unix: i64,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        // Position is "one past whatever exists", so the list order is
        // insertion order and the operator can reason about which
        // endpoint the binder is being offered.
        let next_pos: i64 = conn.query_row(
            "SELECT COALESCE(MAX(position), -1) + 1 FROM freshness_endpoints WHERE operator_id = ?1",
            params![operator_id],
            |r| r.get(0),
        )?;
        conn.execute(
            "INSERT INTO freshness_endpoints (
                operator_id, kind, position, public_base_url,
                account_id, bucket, key_prefix,
                gh_owner, gh_repo, gh_path_prefix, gh_branch,
                secret_alias, created_unix
             ) VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)",
            params![
                operator_id,
                kind,
                next_pos,
                public_base_url,
                account_id,
                bucket,
                key_prefix,
                gh_owner,
                gh_repo,
                gh_path_prefix,
                gh_branch,
                secret_alias,
                now_unix,
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// List one relay's freshness endpoints in operator-chosen order.
    pub fn list_freshness_endpoints(&self, operator_id: i64) -> Result<Vec<FreshnessEndpointRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, kind, position, public_base_url,
                    account_id, bucket, key_prefix,
                    gh_owner, gh_repo, gh_path_prefix, gh_branch,
                    secret_alias, created_unix,
                    last_publish_at_unix, last_publish_ok,
                    last_publish_status, last_publish_detail,
                    last_published_url
             FROM freshness_endpoints
             WHERE operator_id = ?1
             ORDER BY position ASC, id ASC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt
            .query_map(params![operator_id], row_to_freshness_endpoint)?
            .collect();
        Ok(rows?)
    }

    /// Delete one endpoint. Returns its custody alias so the caller can
    /// forget the credential too — a deleted endpoint whose write-key
    /// is still in the keystore is a live credential nobody is
    /// watching.
    pub fn delete_freshness_endpoint(&self, endpoint_id: i64) -> Result<String> {
        let conn = self.conn.lock().unwrap();
        let alias: Option<String> = conn
            .query_row(
                "SELECT secret_alias FROM freshness_endpoints WHERE id = ?1",
                params![endpoint_id],
                |r| r.get(0),
            )
            .optional()?;
        conn.execute(
            "DELETE FROM freshness_endpoints WHERE id = ?1",
            params![endpoint_id],
        )?;
        Ok(alias.unwrap_or_default())
    }

    /// Record the outcome of one upload attempt.
    ///
    /// Both outcomes are written. Recording only successes would make
    /// "last published 3 days ago" indistinguishable from "has been
    /// failing for 3 days", which is precisely the state a publisher
    /// needs to see before a rotation, not after.
    pub fn record_freshness_publish(
        &self,
        endpoint_id: i64,
        at_unix: i64,
        ok: bool,
        status: i64,
        detail: &str,
        published_url: &str,
    ) -> Result<usize> {
        let conn = self.conn.lock().unwrap();
        // last_published_url is only advanced on success: it means
        // "recipients can fetch this", and a failed upload proves the
        // opposite. The rows changed are returned: 0 means the endpoint
        // was removed while the upload ran (review R2R-2).
        let n = if ok {
            conn.execute(
                "UPDATE freshness_endpoints
                    SET last_publish_at_unix = ?2, last_publish_ok = 1,
                        last_publish_status = ?3, last_publish_detail = '',
                        last_published_url = ?4
                  WHERE id = ?1",
                params![endpoint_id, at_unix, status, published_url],
            )?
        } else {
            conn.execute(
                "UPDATE freshness_endpoints
                    SET last_publish_at_unix = ?2, last_publish_ok = 0,
                        last_publish_status = ?3, last_publish_detail = ?4
                  WHERE id = ?1",
                params![endpoint_id, at_unix, status, detail],
            )?
        };
        Ok(n)
    }

    /// Point an endpoint row at its custody alias. Separate from the
    /// insert because the alias is keyed by the row id, which does not
    /// exist until the insert has run.
    pub fn set_freshness_endpoint_alias(&self, endpoint_id: i64, alias: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE freshness_endpoints SET secret_alias = ?2 WHERE id = ?1",
            params![endpoint_id, alias],
        )?;
        Ok(())
    }

    /// Stamp the mirror set that was baked into the pack at sign time,
    /// as a JSON array of "<provider>=<url>". Pass "[]" (or "") when
    /// the pack was signed without a freshness path — writing the
    /// CONFIGURED mirrors here instead would be the exact lie the UI
    /// exists to avoid.
    pub fn set_freshness_mirrors_in_pack(&self, operator_id: i64, mirrors_json: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE operators SET freshness_mirrors_in_pack = ?2 WHERE id = ?1",
            params![operator_id, mirrors_json],
        )?;
        Ok(())
    }

    /// Set (or clear, with "") the URL the signed .sbp is published at.
    pub fn set_freshness_pack_url(&self, operator_id: i64, url: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE operators SET freshness_pack_url = ?2 WHERE id = ?1",
            params![operator_id, url],
        )?;
        Ok(())
    }

    /// Record the freshness-document sequence just published.
    ///
    /// MAX(), not assignment: two publishes racing (the rotation path
    /// and the panel's "publish now" button) must never let the lower
    /// of the two become the stored high-water mark, because the next
    /// publish would then derive a sequence recipients have already
    /// seen and refuse.
    pub fn record_freshness_sequence(&self, operator_id: i64, sequence: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE operators SET freshness_last_sequence = MAX(freshness_last_sequence, ?2) WHERE id = ?1",
            params![operator_id, sequence],
        )?;
        Ok(())
    }

    /// Every relay_pack_id this operator has previously signed, newest
    /// first, excluding `current`.
    ///
    /// This is the supersedes list the freshness document carries, and
    /// without it the document is addressed to a name no existing
    /// recipient answers to. The pack id is a hash of
    /// provider|server_id|region|public_ip|families — the very fields
    /// L3/L4/L5/L6 change — so the rung that repairs a relay renames
    /// its pack, and a recipient matching on the id stamped on its own
    /// route rows rejects the new document as belonging to some other
    /// pack. The history table already holds every prior id; this is
    /// the query that was missing.
    pub fn prior_relay_pack_ids(&self, operator_id: i64, current: &str, limit: i64) -> Result<Vec<String>> {
        let conn = self.conn.lock().unwrap();
        // Newest first, de-duplicated in one pass rather than with
        // DISTINCT: the truncation on the far side keeps a PREFIX, so
        // the ordering has to be by recency and DISTINCT would discard
        // it. An in-place rotation repeats an id (L1/L2/L7 do not
        // change what the id is derived from), which is why the dedupe
        // is needed at all.
        let mut stmt = conn.prepare(
            "SELECT relay_pack_id FROM signed_sbps
              WHERE operator_id = ?1 AND relay_pack_id <> '' AND relay_pack_id <> ?2
              ORDER BY signed_at_unix DESC, id DESC",
        )?;
        let rows = stmt.query_map(params![operator_id, current], |r| r.get::<_, String>(0))?;
        let mut out: Vec<String> = Vec::new();
        for row in rows {
            let id = row?;
            if out.iter().any(|v| v == &id) {
                continue;
            }
            out.push(id);
            if limit > 0 && out.len() as i64 >= limit {
                break;
            }
        }
        Ok(out)
    }

    /// Re-activate the pack the current rotation superseded — WHEN, AND
    /// ONLY WHEN, that pack still reaches a live relay.
    ///
    /// # THIS IS NOT AN UNDO, AND IT USED TO PRETEND TO BE
    ///
    /// V003 shipped this as "the FRP-side undo button" and FRP-7's
    /// invariant 24 called rotation "reversible". Both were written
    /// before the ladder had rungs that destroy the relay. What this
    /// method actually does is flip a history row back to active=1, so
    /// the wizard hands that .sbp out again and the projection columns
    /// name it. Nothing here touches the cloud, and nothing here can:
    /// re-activating a pack cannot un-delete a server, cannot reclaim a
    /// floating IP that has gone back to the provider's pool, and cannot
    /// put a CDN hostname back.
    ///
    /// On the current ladder that makes the honest answer "no" almost
    /// everywhere. L1, L2, L4, L5 and L6 all run reprovision + provision
    /// — the box the previous pack names was deleted. L3 releases the
    /// address it moved off in the same call. L7 and L8 re-point the
    /// CDN. In each case the row this would restore is a correctly
    /// signed, in-date .sbp that connects to nothing, offered under a
    /// button labelled "revert".
    ///
    /// So the verdict is recorded at rotation time ([`PriorPackFate`],
    /// V014) and enforced here: if the CURRENTLY ACTIVE row says the
    /// pack it superseded is dead, this refuses and returns that row's
    /// stored reason. The one shape that survives is an L3 off the
    /// server's own primary address, which no one can release.
    ///
    /// The way back from everything else is another rotation, not this.
    /// See docs/decisions/0004-one-rotation-executor.md.
    pub fn revert_to_previous_sbp(&self, operator_id: i64) -> Result<SignedSbpRow> {
        let mut conn = self.conn.lock().unwrap();
        let tx = conn.transaction()?;

        // THE REFUSAL COMES FIRST, inside the transaction, before
        // anything is flipped. The question is about the row that is
        // active NOW: it is the rotation that superseded the target, so
        // it is the one that knows what happened to the target's relay.
        let current: Option<SignedSbpRow> = tx
            .query_row(
                "SELECT id, operator_id, signed_at_unix, sbp_path, sbp_sha256,
                        relay_pack_id, route_count, rotation_reason, active,
                        rotation_kind, prior_pack_still_serves,
                        prior_pack_dead_reason
                 FROM signed_sbps
                 WHERE operator_id = ?1 AND active = 1
                 LIMIT 1",
                params![operator_id],
                row_to_signed_sbp,
            )
            .optional()?;
        if let Some(cur) = &current {
            if !cur.prior_pack_still_serves {
                // The fallback is on the READ side deliberately. A row
                // can reach `still_serves = 0` with an empty reason
                // without any writer choosing that: the V014 column
                // default is `''`, and the migration's backfill only
                // touched rows that existed when it ran. A refusal with
                // no sentence attached is one the operator cannot act
                // on, so the substitution happens where the refusal is
                // produced rather than at each place that writes.
                let reason = if cur.prior_pack_dead_reason.trim().is_empty() {
                    "this rotation did not record what became of the previous pack's relay, so the wizard cannot promise it still answers"
                        .to_string()
                } else {
                    cur.prior_pack_dead_reason.clone()
                };
                return Err(DbError::Irreversible {
                    operator_id,
                    reason,
                });
            }
        }

        // Pick the most recent inactive row (largest signed_at_unix).
        //
        // `rotation_kind <> 'cdn_origin'` because an L9 row is an AUDIT
        // entry: it was inserted at active=0 and never superseded
        // anything, carrying a copy of the then-active bundle's path and
        // digest. Without this filter a revert taken after an L9 would
        // pick that copy, deactivate the row it was copied FROM, and
        // leave two rows describing one pack with the wrong one live.
        let target = tx
            .query_row(
                "SELECT id, operator_id, signed_at_unix, sbp_path, sbp_sha256,
                        relay_pack_id, route_count, rotation_reason, active,
                        rotation_kind, prior_pack_still_serves,
                        prior_pack_dead_reason
                 FROM signed_sbps
                 WHERE operator_id = ?1 AND active = 0
                   AND rotation_kind <> 'cdn_origin'
                 ORDER BY signed_at_unix DESC, id DESC LIMIT 1",
                params![operator_id],
                row_to_signed_sbp,
            )
            .optional()?;
        let target = target.ok_or(DbError::NotFound(operator_id))?;
        // Mark the current active row inactive.
        tx.execute(
            "UPDATE signed_sbps SET active = 0
             WHERE operator_id = ?1 AND active = 1",
            params![operator_id],
        )?;
        // Flip the target row to active.
        tx.execute(
            "UPDATE signed_sbps SET active = 1 WHERE id = ?1",
            params![target.id],
        )?;
        // Update the V002 projection.
        tx.execute(
            "UPDATE operators SET signed_sbp_sha256 = ?1,
                                  signed_sbp_relay_pack_id = ?2,
                                  signed_sbp_at_unix = ?3
             WHERE id = ?4",
            params![
                target.sbp_sha256,
                target.relay_pack_id,
                target.signed_at_unix,
                operator_id,
            ],
        )?;
        tx.commit()?;
        let mut restored = target;
        restored.active = true;
        Ok(restored)
    }

    /// FRP-7: enumerate the rotation history for an operator,
    /// most recent first.
    pub fn list_signed_sbps_history(&self, operator_id: i64) -> Result<Vec<SignedSbpRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, signed_at_unix, sbp_path, sbp_sha256,
                    relay_pack_id, route_count, rotation_reason, active,
                    rotation_kind, prior_pack_still_serves,
                    prior_pack_dead_reason
             FROM signed_sbps
             WHERE operator_id = ?1
             ORDER BY signed_at_unix DESC, id DESC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt
            .query_map(params![operator_id], row_to_signed_sbp)?
            .collect();
        Ok(rows?)
    }

    /// FRP-7: read the currently-active history row, if any. Used
    /// by the wizard to render the latest QR canvas after a
    /// rotation or revert.
    pub fn active_signed_sbp(&self, operator_id: i64) -> Result<Option<SignedSbpRow>> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                "SELECT id, operator_id, signed_at_unix, sbp_path, sbp_sha256,
                        relay_pack_id, route_count, rotation_reason, active,
                        rotation_kind, prior_pack_still_serves,
                        prior_pack_dead_reason
                 FROM signed_sbps
                 WHERE operator_id = ?1 AND active = 1
                 LIMIT 1",
                params![operator_id],
                row_to_signed_sbp,
            )
            .optional()?;
        Ok(row)
    }

    // ---- V004 subkey rotation history (FRP-7.5) -------------------

    /// FRP-7.5: insert a fresh sub-key as the active sub-key and
    /// flip the prior active row (if any) to inactive, atomically.
    /// Returns the new row id.
    #[allow(clippy::too_many_arguments)]
    pub fn insert_subkey_rotation(
        &self,
        operator_id: i64,
        subkey_fingerprint_hex: &str,
        subkey_pub_path: &str,
        subkey_priv_path: &str,
        subkey_cert_path: &str,
        cert_json: &str,
        label: &str,
        valid_from_unix: i64,
        valid_until_unix: i64,
        rotated_at_unix: i64,
    ) -> Result<i64> {
        let mut conn = self.conn.lock().unwrap();
        let exists: Option<i64> = conn
            .query_row(
                "SELECT id FROM operators WHERE id = ?1",
                params![operator_id],
                |row| row.get(0),
            )
            .optional()?;
        if exists.is_none() {
            return Err(DbError::NotFound(operator_id));
        }
        let tx = conn.transaction()?;
        tx.execute(
            "UPDATE subkeys SET active = 0
             WHERE operator_id = ?1 AND active = 1",
            params![operator_id],
        )?;
        tx.execute(
            "INSERT INTO subkeys (
                operator_id, subkey_fingerprint_hex,
                subkey_pub_path, subkey_priv_path, subkey_cert_path,
                cert_json, label, valid_from_unix, valid_until_unix,
                rotated_at_unix, active
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, 1)",
            params![
                operator_id,
                subkey_fingerprint_hex,
                subkey_pub_path,
                subkey_priv_path,
                subkey_cert_path,
                cert_json,
                label,
                valid_from_unix,
                valid_until_unix,
                rotated_at_unix,
            ],
        )?;
        let new_id = tx.last_insert_rowid();
        tx.commit()?;
        Ok(new_id)
    }

    /// FRP-7.5: read the currently-active sub-key, if any.
    pub fn active_subkey(&self, operator_id: i64) -> Result<Option<SubkeyRow>> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                "SELECT id, operator_id, subkey_fingerprint_hex,
                        subkey_pub_path, subkey_priv_path, subkey_cert_path,
                        cert_json, label, valid_from_unix, valid_until_unix,
                        rotated_at_unix, active
                 FROM subkeys
                 WHERE operator_id = ?1 AND active = 1
                 LIMIT 1",
                params![operator_id],
                row_to_subkey,
            )
            .optional()?;
        Ok(row)
    }

    /// FRP-7.5: enumerate the sub-key history for an operator,
    /// most recent first.
    pub fn list_subkey_history(&self, operator_id: i64) -> Result<Vec<SubkeyRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, subkey_fingerprint_hex,
                    subkey_pub_path, subkey_priv_path, subkey_cert_path,
                    cert_json, label, valid_from_unix, valid_until_unix,
                    rotated_at_unix, active
             FROM subkeys
             WHERE operator_id = ?1
             ORDER BY rotated_at_unix DESC, id DESC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt
            .query_map(params![operator_id], row_to_subkey)?
            .collect();
        Ok(rows?)
    }

    /// FRP-8: insert (or replace via uniq_cdn_fronts_operator_hostname)
    /// a CDN front row. The wizard's CDN screen 2.5 calls this
    /// after `provider.ProvisionFront` returns successfully.
    #[allow(clippy::too_many_arguments)]
    pub fn upsert_cdn_front(&self, row: &CdnFrontRow) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO cdn_fronts (
                operator_id, hostname, zone_id,
                public_path, origin_path, worker_route_id,
                origin_ca_fingerprint, origin_ca_cert_path,
                origin_ca_priv_path, aop_client_cert_path,
                aop_enabled, firewall_id, dns_only_present,
                edge_ranges_fetched_unix, last_verified_unix,
                created_unix
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11,
                       ?12, ?13, ?14, ?15, ?16)
             ON CONFLICT (operator_id, hostname) DO UPDATE SET
                zone_id = excluded.zone_id,
                public_path = excluded.public_path,
                origin_path = excluded.origin_path,
                worker_route_id = excluded.worker_route_id,
                origin_ca_fingerprint = excluded.origin_ca_fingerprint,
                origin_ca_cert_path = excluded.origin_ca_cert_path,
                origin_ca_priv_path = excluded.origin_ca_priv_path,
                aop_client_cert_path = excluded.aop_client_cert_path,
                aop_enabled = excluded.aop_enabled,
                firewall_id = excluded.firewall_id,
                dns_only_present = excluded.dns_only_present,
                edge_ranges_fetched_unix = excluded.edge_ranges_fetched_unix,
                last_verified_unix = excluded.last_verified_unix",
            params![
                row.operator_id,
                row.hostname,
                row.zone_id,
                row.public_path,
                row.origin_path,
                row.worker_route_id,
                row.origin_ca_fingerprint,
                row.origin_ca_cert_path,
                row.origin_ca_priv_path,
                row.aop_client_cert_path,
                row.aop_enabled as i64,
                row.firewall_id,
                row.dns_only_present as i64,
                row.edge_ranges_fetched_unix,
                row.last_verified_unix,
                row.created_unix,
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// FRP-8: list CDN front rows for an operator, most recent
    /// first.
    pub fn list_cdn_fronts(&self, operator_id: i64) -> Result<Vec<CdnFrontRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, hostname, zone_id,
                    public_path, origin_path, worker_route_id,
                    origin_ca_fingerprint, origin_ca_cert_path,
                    origin_ca_priv_path, aop_client_cert_path,
                    aop_enabled, firewall_id, dns_only_present,
                    edge_ranges_fetched_unix, last_verified_unix,
                    created_unix
             FROM cdn_fronts
             WHERE operator_id = ?1
             ORDER BY created_unix DESC, id DESC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt
            .query_map(params![operator_id], row_to_cdn_front)?
            .collect();
        Ok(rows?)
    }

    /// FRP-9: fetch one row by id. Used by the FRP-9 rotate
    /// commands that need the current zone_id / hostname /
    /// public_path / origin_path before driving the live CDN API.
    pub fn get_cdn_front(&self, front_id: i64) -> Result<CdnFrontRow> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, hostname, zone_id,
                    public_path, origin_path, worker_route_id,
                    origin_ca_fingerprint, origin_ca_cert_path,
                    origin_ca_priv_path, aop_client_cert_path,
                    aop_enabled, firewall_id, dns_only_present,
                    edge_ranges_fetched_unix, last_verified_unix,
                    created_unix
             FROM cdn_fronts WHERE id = ?1",
        )?;
        let mut rows = stmt.query_map(params![front_id], row_to_cdn_front)?;
        if let Some(row) = rows.next() {
            return Ok(row?);
        }
        Err(DbError::NotFound(front_id))
    }

    /// FRP-9: update mutable rotation fields on an existing row.
    /// Used by `rotate_cdn_path` (path + worker_route_id mutate) and
    /// `rotate_cdn_hostname` (hostname + zone_id + worker_route_id
    /// mutate). Origin-only rotation does NOT mutate any of these
    /// fields and should not call this method.
    pub fn update_cdn_front_rotation(
        &self,
        front_id: i64,
        hostname: &str,
        zone_id: &str,
        public_path: &str,
        worker_route_id: &str,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE cdn_fronts
             SET hostname = ?2,
                 zone_id = ?3,
                 public_path = ?4,
                 worker_route_id = ?5
             WHERE id = ?1",
            params![front_id, hostname, zone_id, public_path, worker_route_id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(front_id));
        }
        Ok(())
    }

    /// FRP-8: update verification timestamps after a successful
    /// "Verify CDN posture" pass.
    pub fn touch_cdn_front_verification(
        &self,
        front_id: i64,
        edge_ranges_fetched_unix: i64,
        last_verified_unix: i64,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE cdn_fronts
             SET edge_ranges_fetched_unix = ?2,
                 last_verified_unix = ?3
             WHERE id = ?1",
            params![front_id, edge_ranges_fetched_unix, last_verified_unix],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(front_id));
        }
        Ok(())
    }

    /// Delete an operator row **and everything that references it**,
    /// in one transaction.
    ///
    /// The child sweep is not tidiness, it is the difference between a
    /// removal that works and one that destroys a signing key for
    /// nothing. Three tables — `signed_sbps` (V003), `subkeys` (V004)
    /// and `cdn_fronts` (V005) — declare
    /// `FOREIGN KEY (operator_id) REFERENCES operators(id)` with **no**
    /// `ON DELETE CASCADE`, and both constructors run
    /// `PRAGMA foreign_keys = ON`. So a bare `DELETE FROM operators`
    /// fails with `FOREIGN KEY constraint failed` the moment an
    /// operator has ever rotated an `.sbp`, a sub-key or a CDN front.
    /// `cancel_and_cleanup` used to erase the publisher's custody
    /// aliases *before* calling this: the constraint error then arrived
    /// after the irreplaceable Ed25519 key was already gone, and every
    /// retry failed identically. The later tables (`recipients`,
    /// `operator_cell_membership`, …) already declare `ON DELETE
    /// CASCADE` and need no help; these three predate that convention
    /// and cannot be altered in place without rebuilding the tables.
    ///
    /// A transaction so a failure part-way leaves the row and all its
    /// children exactly as they were — the caller's retry has to see
    /// the same state, not a half-swept operator.
    pub fn delete(&self, id: i64) -> Result<()> {
        let mut conn = self.conn.lock().unwrap();
        let tx = conn.transaction()?;
        // Children first: with foreign_keys=ON the parent cannot go
        // while any of these rows still point at it.
        tx.execute("DELETE FROM signed_sbps WHERE operator_id = ?1", params![id])?;
        tx.execute("DELETE FROM subkeys WHERE operator_id = ?1", params![id])?;
        tx.execute("DELETE FROM cdn_fronts WHERE operator_id = ?1", params![id])?;
        let n = tx.execute("DELETE FROM operators WHERE id = ?1", params![id])?;
        if n == 0 {
            return Err(DbError::NotFound(id));
        }
        tx.commit()?;
        Ok(())
    }

    // ---- V015 relay identity --------------------------------------

    /// The relay-identity row, or the all-empty default when nothing
    /// has been learned or signed yet.
    pub fn relay_identity(&self, operator_id: i64) -> Result<RelayIdentityRow> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                "SELECT identity_json, identity_source, box_fingerprint, learned_at_unix,
                        committed_json, committed_at_unix, uncommitted_json, healed_for
                   FROM relay_identity WHERE operator_id = ?1",
                params![operator_id],
                |r| {
                    Ok(RelayIdentityRow {
                        identity_json: r.get(0)?,
                        identity_source: r.get(1)?,
                        box_fingerprint: r.get(2)?,
                        learned_at_unix: r.get(3)?,
                        committed_json: r.get(4)?,
                        committed_at_unix: r.get(5)?,
                        uncommitted_json: r.get(6)?,
                        healed_for: r.get(7)?,
                    })
                },
            )
            .optional()?;
        Ok(row.unwrap_or_else(|| RelayIdentityRow {
            uncommitted_json: "[]".into(),
            ..Default::default()
        }))
    }

    /// Record the relay's identity as just learned.
    pub fn set_relay_identity_learned(
        &self,
        operator_id: i64,
        identity_json: &str,
        source: &str,
        box_fingerprint: &str,
        at_unix: i64,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO relay_identity
                 (operator_id, identity_json, identity_source, box_fingerprint, learned_at_unix)
             VALUES (?1, ?2, ?3, ?4, ?5)
             ON CONFLICT(operator_id) DO UPDATE SET
                 identity_json = excluded.identity_json,
                 identity_source = excluded.identity_source,
                 box_fingerprint = excluded.box_fingerprint,
                 learned_at_unix = excluded.learned_at_unix",
            params![operator_id, identity_json, source, box_fingerprint, at_unix],
        )?;
        Ok(())
    }

    /// Record what the pack that was just signed commits the relay to.
    /// `healed_for` is deliberately left alone: it is what stops the
    /// next identical relay reply from signing yet again.
    pub fn set_relay_identity_committed(
        &self,
        operator_id: i64,
        committed_json: &str,
        uncommitted_json: &str,
        at_unix: i64,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO relay_identity
                 (operator_id, committed_json, uncommitted_json, committed_at_unix)
             VALUES (?1, ?2, ?3, ?4)
             ON CONFLICT(operator_id) DO UPDATE SET
                 committed_json = excluded.committed_json,
                 uncommitted_json = excluded.uncommitted_json,
                 committed_at_unix = excluded.committed_at_unix",
            params![operator_id, committed_json, uncommitted_json, at_unix],
        )?;
        Ok(())
    }

    /// Remember which relay reply the pack was last signed again for.
    /// Written only after that signature succeeded.
    pub fn set_relay_identity_healed_for(&self, operator_id: i64, digest: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO relay_identity (operator_id, healed_for) VALUES (?1, ?2)
             ON CONFLICT(operator_id) DO UPDATE SET healed_for = excluded.healed_for",
            params![operator_id, digest],
        )?;
        Ok(())
    }

    // ---- pin_attempts (V001) ----------------------------------------
    //
    // The publisher PIN is gone from every live command: secrets now
    // live under DeviceCustody (hardware-backed on Android, OS keyring
    // on desktop). Exactly one PIN entry point survives — the one-time
    // `migrate_from_pin` upgrade — and it is still a 6-digit secret
    // behind a tap-and-retry loop, so it still needs a ceiling. These
    // two accessors are what enforce it; the V001 table is reused
    // rather than reintroducing a rate-limiter module for one caller.
    // They go dormant for good once no device has a legacy blob left.

    /// Append a PIN attempt outcome.
    pub fn record_pin_attempt(&self, attempt_at_unix: i64, success: bool) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO pin_attempts (attempt_at_unix, success) VALUES (?1, ?2)",
            params![attempt_at_unix, success as i64],
        )?;
        Ok(())
    }

    /// Count failed PIN attempts strictly newer than `since_unix`.
    /// See the note above `record_pin_attempt`.
    pub fn count_recent_failed_pins(&self, since_unix: i64) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let n: i64 = conn.query_row(
            "SELECT COUNT(*) FROM pin_attempts
             WHERE attempt_at_unix > ?1 AND success = 0",
            params![since_unix],
            |r| r.get(0),
        )?;
        Ok(n)
    }

    /// Default DB location: `~/.config/daal/operators.db` on Linux,
    /// equivalent on other OSes.
    pub fn default_path() -> PathBuf {
        if let Some(d) = dirs_next::config_dir() {
            return d.join("daal").join("operators.db");
        }
        std::env::temp_dir().join("daal").join("operators.db")
    }

    /// FRP-11 V008: insert a new cell row. The caller has already
    /// verified the membership doc's M-of-N admin quorum (the
    /// engine-side `bundle.VerifyCellMembershipQuorum` is the
    /// authoritative check; the wizard re-verifies on every
    /// status read). `is_admin = 1` ⇒ this operator holds an
    /// admin keypair and `admin_priv_alias` MUST be non-empty.
    pub fn insert_cell(&self, cell: &CellRow) -> Result<i64> {
        if cell.cell_id.is_empty() {
            return Err(DbError::Sqlite(rusqlite::Error::InvalidParameterName(
                "cell_id is empty".into(),
            )));
        }
        if cell.is_admin && cell.admin_priv_alias.is_empty() {
            return Err(DbError::Sqlite(rusqlite::Error::InvalidParameterName(
                "is_admin=1 requires admin_priv_alias".into(),
            )));
        }
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO cells (cell_id, membership_doc_json, delegation_doc_json,
                                bundle_signer_priv_alias, directory_url, trust_label,
                                joined_at_unix, is_admin, admin_priv_alias)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)",
            params![
                cell.cell_id,
                cell.membership_doc_json,
                cell.delegation_doc_json,
                cell.bundle_signer_priv_alias,
                cell.directory_url,
                cell.trust_label,
                cell.joined_at_unix,
                if cell.is_admin { 1 } else { 0 },
                cell.admin_priv_alias,
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// FRP-11 V008: lookup a cell by its public cell_id string.
    pub fn lookup_cell(&self, cell_id: &str) -> Result<Option<CellRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, cell_id, membership_doc_json, delegation_doc_json,
                    bundle_signer_priv_alias, directory_url, trust_label,
                    joined_at_unix, is_admin, admin_priv_alias
             FROM cells WHERE cell_id = ?1",
        )?;
        let mut rows = stmt.query(params![cell_id])?;
        if let Some(r) = rows.next()? {
            return Ok(Some(CellRow {
                id: r.get(0)?,
                cell_id: r.get(1)?,
                membership_doc_json: r.get(2)?,
                delegation_doc_json: r.get(3)?,
                bundle_signer_priv_alias: r.get(4)?,
                directory_url: r.get(5)?,
                trust_label: r.get(6)?,
                joined_at_unix: r.get(7)?,
                is_admin: r.get::<_, i64>(8)? != 0,
                admin_priv_alias: r.get(9)?,
            }));
        }
        Ok(None)
    }

    /// FRP-11 V008: list all cells the operator has joined.
    pub fn list_cells(&self) -> Result<Vec<CellRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, cell_id, membership_doc_json, delegation_doc_json,
                    bundle_signer_priv_alias, directory_url, trust_label,
                    joined_at_unix, is_admin, admin_priv_alias
             FROM cells ORDER BY joined_at_unix DESC",
        )?;
        let rows: std::result::Result<Vec<_>, _> = stmt
            .query_map([], |r| {
                Ok(CellRow {
                    id: r.get(0)?,
                    cell_id: r.get(1)?,
                    membership_doc_json: r.get(2)?,
                    delegation_doc_json: r.get(3)?,
                    bundle_signer_priv_alias: r.get(4)?,
                    directory_url: r.get(5)?,
                    trust_label: r.get(6)?,
                    joined_at_unix: r.get(7)?,
                    is_admin: r.get::<_, i64>(8)? != 0,
                    admin_priv_alias: r.get(9)?,
                })
            })?
            .collect();
        Ok(rows?)
    }

    /// FRP-11 V008: link an OperatorRecord row to a cell row
    /// (operator_cell_membership join). Idempotent.
    pub fn link_operator_to_cell(&self, operator_id: i64, cell_id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT OR IGNORE INTO operator_cell_membership (operator_id, cell_id)
             VALUES (?1, ?2)",
            params![operator_id, cell_id],
        )?;
        Ok(())
    }

    /// FRP-11 V008: append a cell-internal revocation observed
    /// locally. The caller has parsed the revocation doc against
    /// the cell's membership (admin-quorum-signed); this row is
    /// a local audit trail for the wizard's revocation panel.
    pub fn record_cell_revocation(
        &self,
        cell_id: i64,
        revoked_publisher_fp_hex: &str,
        revocation_doc_json: &str,
        observed_at_unix: i64,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO cell_revocations
                 (cell_id, revoked_publisher_fp_hex, revocation_doc_json, observed_at_unix)
             VALUES (?1, ?2, ?3, ?4)",
            params![
                cell_id,
                revoked_publisher_fp_hex,
                revocation_doc_json,
                observed_at_unix
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    // -----------------------------------------------------------------
    // FRP-14: per-operator recipient book.
    // -----------------------------------------------------------------

    /// Reserves the next `r<n>` name for the supplied operator. The
    /// counter is monotonic across the operator's lifetime — even
    /// revoked recipients keep their index burned.
    pub fn reserve_recipient_name(&self, operator_id: i64) -> Result<String> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO recipient_name_counters (operator_id, next_index)
                 VALUES (?1, 1)
                 ON CONFLICT(operator_id) DO NOTHING",
            params![operator_id],
        )?;
        let next: i64 = conn.query_row(
            "SELECT next_index FROM recipient_name_counters WHERE operator_id = ?1",
            params![operator_id],
            |r| r.get(0),
        )?;
        conn.execute(
            "UPDATE recipient_name_counters SET next_index = next_index + 1 WHERE operator_id = ?1",
            params![operator_id],
        )?;
        Ok(format!("r{}", next))
    }

    /// Never hand out a name at or below `seen`: the relay already has
    /// a user `r<seen>` this book does not know (a person added on
    /// another phone after the backup this book came from). Monotonic:
    /// never lowers the counter.
    pub fn advance_recipient_name_counter(&self, operator_id: i64, seen: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO recipient_name_counters (operator_id, next_index)
                 VALUES (?1, ?2)
                 ON CONFLICT(operator_id) DO UPDATE SET next_index = MAX(next_index, excluded.next_index)",
            params![operator_id, seen.saturating_add(1).max(1)],
        )?;
        Ok(())
    }

    /// Inserts a recipient row. Returns the new row id.
    #[allow(clippy::too_many_arguments)]
    pub fn insert_recipient(&self, row: NewRecipientRow) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO recipients
                 (operator_id, name, display_name, address_str, pubkey_x25519_hex,
                  fingerprint_hex, vless_uuid, reality_short_id, hy2_password,
                  naive_password, ws_path, provisioned_at_unix, creds_box_fp)
                 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12,
                         COALESCE((SELECT mgmt_tls_fingerprint FROM operators WHERE id = ?1), ''))",
            params![
                row.operator_id,
                row.name,
                row.display_name,
                row.address_str,
                row.pubkey_x25519_hex,
                row.fingerprint_hex,
                row.vless_uuid,
                row.reality_short_id,
                row.hy2_password,
                row.naive_password,
                row.ws_path,
                row.provisioned_at_unix,
            ],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// Replace the box-side credentials on an existing recipient row.
    ///
    /// Used by the `.sbpx` rebuild path, which re-mints the SAME box
    /// user (`r<n>`) rather than minting a new one: `insert_recipient`
    /// is a plain INSERT and would violate
    /// `UNIQUE (operator_id, pubkey_x25519_hex)` after having already
    /// created a live user on the relay — leaving an orphan the local
    /// roster does not know about and can never revoke. Identity
    /// columns (`name`, `address_str`, `pubkey_x25519_hex`) are
    /// deliberately not touched.
    pub fn update_recipient_creds(
        &self,
        operator_id: i64,
        recipient_id: i64,
        vless_uuid: &str,
        reality_short_id: &str,
        hy2_password: &str,
        naive_password: &str,
        ws_path: &str,
        provisioned_at_unix: i64,
    ) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let affected = conn.execute(
            "UPDATE recipients
                SET vless_uuid = ?3, reality_short_id = ?4, hy2_password = ?5,
                    naive_password = ?6, ws_path = ?7, provisioned_at_unix = ?8,
                    creds_box_fp = COALESCE(
                        (SELECT mgmt_tls_fingerprint FROM operators WHERE id = ?2), '')
              WHERE id = ?1 AND operator_id = ?2",
            params![
                recipient_id,
                operator_id,
                vless_uuid,
                reality_short_id,
                hy2_password,
                naive_password,
                ws_path,
                provisioned_at_unix,
            ],
        )?;
        if affected == 0 {
            return Err(DbError::NotFound(recipient_id));
        }
        Ok(())
    }

    // ---- V016 publisher-alone ------------------------------------
    //
    // Every write of a person's credentials (insert_recipient,
    // update_recipient_creds) stamps `creds_box_fp` with the relay's
    // CURRENT management fingerprint inside the same statement, so no
    // caller can forget to — rotate_credentials, repack, provision and
    // renew all go through those two.

    /// `recipient id -> creds_box_fp` for one relay.
    pub fn recipient_box_fps(
        &self,
        operator_id: i64,
    ) -> Result<std::collections::HashMap<i64, String>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt =
            conn.prepare("SELECT id, creds_box_fp FROM recipients WHERE operator_id = ?1")?;
        let rows = stmt.query_map(params![operator_id], |r| Ok((r.get(0)?, r.get(1)?)))?;
        let mut out = std::collections::HashMap::new();
        for r in rows {
            let (id, fp): (i64, String) = r?;
            out.insert(id, fp);
        }
        Ok(out)
    }

    /// Live people whose credentials were minted on a different box than
    /// the one the relay runs now.
    pub fn count_people_needing_renewal(&self, operator_id: i64) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let c: i64 = conn.query_row(
            "SELECT COUNT(*) FROM recipients r JOIN operators o ON o.id = r.operator_id
              WHERE r.operator_id = ?1 AND r.revoked_at_unix = 0
                AND r.creds_box_fp <> o.mgmt_tls_fingerprint",
            params![operator_id],
            |r| r.get(0),
        )?;
        Ok(c)
    }

    /// The everyone file's marker.
    pub fn shared_box_fp(&self, operator_id: i64) -> Result<String> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT shared_box_fp FROM operators WHERE id = ?1",
            params![operator_id],
            |r| r.get(0),
        )
        .optional()?
        .ok_or(DbError::NotFound(operator_id))
    }

    /// Stamp the everyone file's marker with the current fingerprint.
    pub fn stamp_shared_box_fp(&self, operator_id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET shared_box_fp = mgmt_tls_fingerprint WHERE id = ?1",
            params![operator_id],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        Ok(())
    }

    /// V022: the relay's hello switch. True means the pinned ways may
    /// send the relay's site name (when its record has one); false means
    /// they send the address. See `hello_name::hello_name_for`.
    pub fn hello_name(&self, operator_id: i64) -> Result<bool> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT hello_name FROM operators WHERE id = ?1",
            params![operator_id],
            |r| r.get::<_, i64>(0),
        )
        .optional()?
        .map(|v| v != 0)
        .ok_or(DbError::NotFound(operator_id))
    }

    /// V022: write the hello switch.
    pub fn set_hello_name(&self, operator_id: i64, on: bool) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET hello_name = ?2 WHERE id = ?1",
            params![operator_id, on as i64],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        Ok(())
    }

    /// V023: the Servers reminder's cached check,
    /// `(checked_at, summary_json, seen_sig)`, or `None`.
    pub fn servers_check(&self) -> Result<Option<(i64, String, String)>> {
        let conn = self.conn.lock().unwrap();
        Ok(conn
            .query_row(
                "SELECT checked_at, summary_json, seen_sig FROM servers_check WHERE id = 1",
                [],
                |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)),
            )
            .optional()?)
    }

    /// V023: write a fresh check. What the person last saw is kept.
    pub fn put_servers_check(&self, checked_at: i64, summary_json: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO servers_check (id, checked_at, summary_json) VALUES (1, ?1, ?2)
             ON CONFLICT(id) DO UPDATE SET checked_at = excluded.checked_at,
                                           summary_json = excluded.summary_json",
            params![checked_at, summary_json],
        )?;
        Ok(())
    }

    /// V023: the set of servers the person saw on the Servers page.
    pub fn set_servers_seen(&self, sig: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO servers_check (id, checked_at, summary_json, seen_sig)
                 VALUES (1, 0, '{\"ok\":false}', ?1)
             ON CONFLICT(id) DO UPDATE SET seen_sig = excluded.seen_sig",
            params![sig],
        )?;
        Ok(())
    }

    /// V023: the cached check is out of date (the servers or the keys
    /// changed); the next reminder reads the accounts again. What the
    /// person saw is kept: the reminder still hides for that same set.
    pub fn forget_servers_check(&self) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE servers_check SET checked_at = 0, summary_json = '{\"ok\":false}' WHERE id = 1",
            [],
        )?;
        Ok(())
    }

    /// The last health check: `(json, at_unix)`; `("", 0)` when none.
    pub fn last_health(&self, operator_id: i64) -> Result<(String, i64)> {
        let conn = self.conn.lock().unwrap();
        conn.query_row(
            "SELECT last_health_json, last_health_at_unix FROM operators WHERE id = ?1",
            params![operator_id],
            |r| Ok((r.get(0)?, r.get(1)?)),
        )
        .optional()?
        .ok_or(DbError::NotFound(operator_id))
    }

    pub fn set_last_health(&self, operator_id: i64, json: &str, at_unix: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET last_health_json = ?2, last_health_at_unix = ?3 WHERE id = ?1",
            params![operator_id, json, at_unix],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        Ok(())
    }

    /// The raw column, read as its four kinds of element.
    ///
    /// One JSON array holds them all (design-2G D6, no migration):
    /// - a string is an address left reserved after its server went;
    /// - an object with string `kept`, `ip` and `fip_id` is an old address
    ///   a relay still answers on after an address move ([`KeptAddress`]);
    /// - an object with a string `removed_refresh` is a refresh address the
    ///   person removed ([`RemovedRefresh`]);
    /// - an object with a string `pack_seen` is what the last look at the
    ///   download address found ([`PackSeen`]), at most one.
    ///
    /// Anything else is dropped at the next write. A column that is not
    /// an array reads as empty here (`strict` false) or as an error
    /// (`strict` true). An app built before this wave parses the column as
    /// a list of strings, fails on a mixed array and shows nothing: it
    /// then releases nothing either, which is the safe side. A build
    /// before the pack-seen fact skips that element and drops it on its
    /// next write, which reads as "not seen".
    fn read_column(conn: &rusqlite::Connection, operator_id: i64, strict: bool) -> Result<Column> {
        let j: Option<String> = conn
            .query_row(
                "SELECT unreleased_addresses_json FROM operators WHERE id = ?1",
                params![operator_id],
                |r| r.get(0),
            )
            .optional()?;
        let j = j.ok_or(DbError::NotFound(operator_id))?;
        let items: Vec<serde_json::Value> = match serde_json::from_str(&j) {
            Ok(v) => v,
            Err(e) if strict => {
                return Err(DbError::Sqlite(rusqlite::Error::FromSqlConversionFailure(
                    0,
                    rusqlite::types::Type::Text,
                    Box::new(e),
                )))
            }
            Err(_) => Vec::new(),
        };
        let mut col = Column::default();
        for v in items {
            match v {
                serde_json::Value::String(a) => col.left.push(a),
                serde_json::Value::Object(_) => {
                    let is_str = |k: &str| v.get(k).is_some_and(serde_json::Value::is_string);
                    if is_str("kept") && is_str("ip") && is_str("fip_id") {
                        if let Ok(k) = serde_json::from_value::<KeptAddress>(v) {
                            col.kept.retain(|e| e.fip_id != k.fip_id);
                            col.kept.push(k);
                        }
                    } else if is_str("removed_refresh") {
                        // R2R-4: an entry whose `at` is missing or not a
                        // number still counts. Its time is not known, so
                        // it reads as asked (i64::MAX is always recent).
                        let url = v["removed_refresh"].as_str().unwrap_or_default().to_string();
                        let at = v.get("at").and_then(serde_json::Value::as_i64).unwrap_or(i64::MAX);
                        col.removed.retain(|e| e.removed_refresh != url);
                        col.removed.push(RemovedRefresh { removed_refresh: url, at });
                    } else if is_str("pack_seen") {
                        if let Ok(p) = serde_json::from_value::<PackSeen>(v) {
                            col.pack_seen = Some(p);
                        }
                    }
                }
                _ => {}
            }
        }
        Ok(col)
    }

    /// THE ONE WRITER of the column (review R2R-5). Every write goes
    /// through here, so no writer can drop a kind of element it does not
    /// know about.
    fn write_column(conn: &rusqlite::Connection, operator_id: i64, col: &Column) -> Result<()> {
        let mut items: Vec<serde_json::Value> =
            col.left.iter().map(|a| serde_json::Value::String(a.clone())).collect();
        for k in &col.kept {
            if let Ok(v) = serde_json::to_value(k) {
                items.push(v);
            }
        }
        for r in &col.removed {
            if let Ok(v) = serde_json::to_value(r) {
                items.push(v);
            }
        }
        if let Some(p) = &col.pack_seen {
            if let Ok(v) = serde_json::to_value(p) {
                items.push(v);
            }
        }
        let j = serde_json::to_string(&items).unwrap_or_else(|_| "[]".into());
        let n = conn.execute(
            "UPDATE operators SET unreleased_addresses_json = ?2 WHERE id = ?1",
            params![operator_id, j],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        Ok(())
    }

    fn address_lists(conn: &rusqlite::Connection, operator_id: i64) -> Result<(Vec<String>, Vec<KeptAddress>)> {
        let c = Self::read_column(conn, operator_id, false)?;
        Ok((c.left, c.kept))
    }

    fn write_address_lists(
        conn: &rusqlite::Connection,
        operator_id: i64,
        left: &[String],
        kept: &[KeptAddress],
    ) -> Result<()> {
        let mut c = Self::read_column(conn, operator_id, false)?;
        c.left = left.to_vec();
        c.kept = kept.to_vec();
        Self::write_column(conn, operator_id, &c)
    }

    /// Refresh addresses this relay's person removed (review RR-1). The
    /// caller decides which may still serve a document phones take.
    pub fn removed_refresh_addresses(&self, operator_id: i64) -> Result<Vec<RemovedRefresh>> {
        let conn = self.conn.lock().unwrap();
        Ok(Self::read_column(&conn, operator_id, false)?.removed)
    }

    /// [`Self::removed_refresh_addresses`], failing when the column is not
    /// a JSON array (review R2R-4): then nobody knows what was removed,
    /// and the reader must take the never-confirms side.
    pub fn removed_refresh_addresses_strict(&self, operator_id: i64) -> Result<Vec<RemovedRefresh>> {
        let conn = self.conn.lock().unwrap();
        Ok(Self::read_column(&conn, operator_id, true)?.removed)
    }

    /// How many removed refresh addresses the column keeps. The newest by
    /// `at` stay. The 96 hours are judged by the readers alone, never
    /// here: a clock that is wrong at the write must not drop an address
    /// that still counts (review R2R-3).
    pub const REMOVED_REFRESH_KEPT: usize = 8;

    /// Remember one removed refresh address. An entry for the same
    /// address is replaced, keeping the later `at`. At most
    /// [`Self::REMOVED_REFRESH_KEPT`] entries stay, the newest by `at`.
    pub fn add_removed_refresh(&self, operator_id: i64, entry: RemovedRefresh) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let mut c = Self::read_column(&conn, operator_id, false)?;
        let mut entry = entry;
        if let Some(old) = c.removed.iter().find(|e| e.removed_refresh == entry.removed_refresh) {
            entry.at = entry.at.max(old.at);
        }
        c.removed.retain(|e| e.removed_refresh != entry.removed_refresh);
        c.removed.push(entry);
        c.removed.sort_by(|a, b| b.at.cmp(&a.at));
        c.removed.truncate(Self::REMOVED_REFRESH_KEPT);
        Self::write_column(&conn, operator_id, &c)
    }

    /// Forget one removed refresh address (the Google channel's slot was
    /// cleared: an empty container stops no phone).
    pub fn drop_removed_refresh(&self, operator_id: i64, url: &str) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let mut c = Self::read_column(&conn, operator_id, false)?;
        let before = c.removed.len();
        c.removed.retain(|e| e.removed_refresh != url);
        if c.removed.len() == before {
            return Ok(());
        }
        Self::write_column(&conn, operator_id, &c)
    }

    /// What the last look at the download address found (D-P2). None
    /// when no look was stored, or an older build dropped it.
    pub fn pack_seen(&self, operator_id: i64) -> Result<Option<PackSeen>> {
        let conn = self.conn.lock().unwrap();
        Ok(Self::read_column(&conn, operator_id, false)?.pack_seen)
    }

    /// Replace the pack-seen element (one per relay).
    pub fn set_pack_seen(&self, operator_id: i64, p: &PackSeen) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let mut c = Self::read_column(&conn, operator_id, false)?;
        c.pack_seen = Some(p.clone());
        Self::write_column(&conn, operator_id, &c)
    }

    /// Addresses still reserved (and billing) after the server went.
    /// Kept addresses (objects in the same column) are not in this list.
    pub fn unreleased_addresses(&self, operator_id: i64) -> Result<Vec<String>> {
        let conn = self.conn.lock().unwrap();
        Ok(Self::address_lists(&conn, operator_id)?.0)
    }

    /// Replace the list of addresses still reserved for a relay. The
    /// kept addresses in the same column stay as they are.
    pub fn set_unreleased_addresses(&self, operator_id: i64, addresses: &[String]) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let (_, kept) = Self::address_lists(&conn, operator_id)?;
        Self::write_address_lists(&conn, operator_id, addresses, &kept)
    }

    /// Old addresses this relay still answers on (design-2G A2).
    pub fn kept_addresses(&self, operator_id: i64) -> Result<Vec<KeptAddress>> {
        let conn = self.conn.lock().unwrap();
        Ok(Self::address_lists(&conn, operator_id)?.1)
    }

    /// Replace the kept addresses; the left addresses stay. One entry per
    /// `fip_id`: a later entry for the same id replaces the earlier one.
    pub fn set_kept_addresses(&self, operator_id: i64, kept: &[KeptAddress]) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let (left, _) = Self::address_lists(&conn, operator_id)?;
        let mut out: Vec<KeptAddress> = Vec::new();
        for k in kept {
            out.retain(|e| e.fip_id != k.fip_id);
            out.push(k.clone());
        }
        Self::write_address_lists(&conn, operator_id, &left, &out)
    }

    /// Add or replace one kept address (by `fip_id`), in one statement
    /// under the connection lock.
    pub fn add_kept_address(&self, operator_id: i64, entry: KeptAddress) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let (left, mut kept) = Self::address_lists(&conn, operator_id)?;
        kept.retain(|e| e.fip_id != entry.fip_id);
        kept.push(entry);
        Self::write_address_lists(&conn, operator_id, &left, &kept)
    }

    /// A rebuild deleted the server the kept addresses were attached to:
    /// each becomes a left address (its `ip`), which the card's "Try
    /// again" gives back with `release-address`, and the kept list is
    /// emptied.
    pub fn move_kept_to_left(&self, operator_id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let (mut left, kept) = Self::address_lists(&conn, operator_id)?;
        if kept.is_empty() {
            return Ok(());
        }
        for k in kept {
            if !k.ip.is_empty() && !left.contains(&k.ip) {
                left.push(k.ip);
            }
        }
        Self::write_address_lists(&conn, operator_id, &left, &[])
    }

    /// Record a teardown that killed the server but could not give back
    /// every address: the row stays (so the token is still there for the
    /// retry) and says `decommissioned`.
    pub fn mark_decommissioned_with_unreleased(
        &self,
        operator_id: i64,
        at_unix: i64,
        addresses: &[String],
    ) -> Result<()> {
        let j = serde_json::to_string(addresses).unwrap_or_else(|_| "[]".into());
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "UPDATE operators SET status = 'decommissioned',
                                  decommissioned_at_unix = COALESCE(decommissioned_at_unix, ?2),
                                  unreleased_addresses_json = ?3
              WHERE id = ?1",
            params![operator_id, at_unix, j],
        )?;
        if n == 0 {
            return Err(DbError::NotFound(operator_id));
        }
        Ok(())
    }

    /// Marks a recipient as revoked.
    pub fn mark_recipient_revoked(&self, recipient_id: i64, revoked_at_unix: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "UPDATE recipients SET revoked_at_unix = ?2 WHERE id = ?1",
            params![recipient_id, revoked_at_unix],
        )?;
        Ok(())
    }

    /// Hard-deletes a recipient row from the local roster. Unlike
    /// [`mark_recipient_revoked`] (which keeps the row for audit and
    /// greys it out in the UI), this removes the row entirely — used
    /// by the "remove from list" affordance once the recipient has
    /// already been revoked on the box. Scoped by `operator_id` so a
    /// stale id from another operator can never delete the wrong row.
    /// The per-operator name counter is deliberately NOT rewound: a
    /// burned `r<n>` index is never reissued (see V009's
    /// `recipient_name_counters` note). Returns
    /// [`DbError::NotFound`] when no matching row exists.
    pub fn delete_recipient(&self, operator_id: i64, recipient_id: i64) -> Result<()> {
        let conn = self.conn.lock().unwrap();
        let affected = conn.execute(
            "DELETE FROM recipients WHERE id = ?1 AND operator_id = ?2",
            params![recipient_id, operator_id],
        )?;
        if affected == 0 {
            return Err(DbError::NotFound(recipient_id));
        }
        Ok(())
    }

    /// Lists all (live + revoked) recipients for an operator,
    /// most-recently-provisioned first.
    pub fn list_recipients(&self, operator_id: i64) -> Result<Vec<RecipientRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, operator_id, name, display_name, address_str, pubkey_x25519_hex,
                    fingerprint_hex, vless_uuid, reality_short_id, hy2_password,
                    naive_password, ws_path, provisioned_at_unix, revoked_at_unix
             FROM recipients WHERE operator_id = ?1 ORDER BY provisioned_at_unix DESC",
        )?;
        let rows = stmt.query_map(params![operator_id], |r| {
            Ok(RecipientRow {
                id: r.get(0)?,
                operator_id: r.get(1)?,
                name: r.get(2)?,
                display_name: r.get(3)?,
                address_str: r.get(4)?,
                pubkey_x25519_hex: r.get(5)?,
                fingerprint_hex: r.get(6)?,
                vless_uuid: r.get(7)?,
                reality_short_id: r.get(8)?,
                hy2_password: r.get(9)?,
                naive_password: r.get(10)?,
                ws_path: r.get(11)?,
                provisioned_at_unix: r.get(12)?,
                revoked_at_unix: r.get(13)?,
            })
        })?;
        let mut out = Vec::new();
        for r in rows {
            out.push(r?);
        }
        Ok(out)
    }

    /// Returns the recipient row for (operator_id, recipient_id), if any.
    pub fn get_recipient(&self, operator_id: i64, recipient_id: i64) -> Result<Option<RecipientRow>> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                "SELECT id, operator_id, name, display_name, address_str, pubkey_x25519_hex,
                        fingerprint_hex, vless_uuid, reality_short_id, hy2_password,
                        naive_password, ws_path, provisioned_at_unix, revoked_at_unix
                 FROM recipients WHERE id = ?1 AND operator_id = ?2",
                params![recipient_id, operator_id],
                |r| {
                    Ok(RecipientRow {
                        id: r.get(0)?,
                        operator_id: r.get(1)?,
                        name: r.get(2)?,
                        display_name: r.get(3)?,
                        address_str: r.get(4)?,
                        pubkey_x25519_hex: r.get(5)?,
                        fingerprint_hex: r.get(6)?,
                        vless_uuid: r.get(7)?,
                        reality_short_id: r.get(8)?,
                        hy2_password: r.get(9)?,
                        naive_password: r.get(10)?,
                        ws_path: r.get(11)?,
                        provisioned_at_unix: r.get(12)?,
                        revoked_at_unix: r.get(13)?,
                    })
                },
            )
            .optional()?;
        Ok(row)
    }

    /// Returns the count of live (non-revoked) recipients on an
    /// operator. Used to enforce the 128 cap client-side before
    /// hitting the box.
    pub fn count_live_recipients(&self, operator_id: i64) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let c: i64 = conn.query_row(
            "SELECT COUNT(*) FROM recipients WHERE operator_id = ?1 AND revoked_at_unix = 0",
            params![operator_id],
            |r| r.get(0),
        )?;
        Ok(c)
    }

    /// Count every recipient row, revoked included. The relay card
    /// renders "live / total" so a family that has churned through
    /// several devices reads as such instead of looking empty.
    pub fn count_total_recipients(&self, operator_id: i64) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        let c: i64 = conn.query_row(
            "SELECT COUNT(*) FROM recipients WHERE operator_id = ?1",
            params![operator_id],
            |r| r.get(0),
        )?;
        Ok(c)
    }

    // ---- FRP-14 Layer 3c: recipient-side identity (V010) ----

    /// Insert the singleton recipient_identity row. v1 forbids
    /// rewriting an existing row, so this uses INSERT … ON
    /// CONFLICT DO NOTHING and returns Ok(false) when the row
    /// already exists (Ok(true) on fresh insert).
    pub fn upsert_recipient_identity(
        &self,
        pubkey: &[u8; 32],
        address: &str,
        fingerprint_hex: &str,
        created_at_unix: i64,
    ) -> Result<bool> {
        let conn = self.conn.lock().unwrap();
        let n = conn.execute(
            "INSERT INTO recipient_identity
                 (id, pubkey_x25519, keystore_alias, address_str,
                  fingerprint_hex, created_at_unix)
             VALUES (1, ?1, 'recipient_priv_x25519', ?2, ?3, ?4)
             ON CONFLICT(id) DO NOTHING",
            params![pubkey.as_slice(), address, fingerprint_hex, created_at_unix],
        )?;
        Ok(n == 1)
    }

    /// Read the singleton recipient_identity row, if any.
    pub fn get_recipient_identity(&self) -> Result<Option<RecipientIdentityRow>> {
        let conn = self.conn.lock().unwrap();
        let row = conn
            .query_row(
                "SELECT pubkey_x25519, keystore_alias, address_str,
                        fingerprint_hex, created_at_unix
                 FROM recipient_identity WHERE id = 1",
                [],
                |r| {
                    let pub_blob: Vec<u8> = r.get(0)?;
                    Ok(RecipientIdentityRow {
                        pubkey_x25519: pub_blob,
                        keystore_alias: r.get(1)?,
                        address_str: r.get(2)?,
                        fingerprint_hex: r.get(3)?,
                        created_at_unix: r.get(4)?,
                    })
                },
            )
            .optional()?;
        Ok(row)
    }

    // --- Device Custody B4 V011 ------------------------------------

    /// Replace `recipient_identity` (id=1) in one transaction:
    ///   1. demote the current row to `recipient_identity_history`
    ///      under the supplied `retire_alias` (e.g.
    ///      `recipient_priv_x25519.v2`) at `retired_at_unix`.
    ///   2. overwrite id=1 with the new pub/address/fingerprint
    ///      (alias stays `recipient_priv_x25519`).
    ///
    /// Returns the version number assigned to the demoted row.
    ///
    /// Caller (recipient_identity::rotate) is responsible for
    /// re-wrapping the OLD priv-key under `retire_alias` BEFORE
    /// calling this so the history alias resolves on disk; and
    /// for re-wrapping the NEW priv-key under
    /// `recipient_priv_x25519` AFTER the swap.
    pub fn rotate_recipient_identity(
        &self,
        retire_alias: &str,
        new_pub: &[u8; 32],
        new_address: &str,
        new_fingerprint_hex: &str,
        new_created_at_unix: i64,
        retired_at_unix: i64,
    ) -> Result<i64> {
        let mut conn = self.conn.lock().unwrap();
        let tx = conn.transaction()?;
        // Current row must exist.
        let cur: (Vec<u8>, String, String, i64) = tx.query_row(
            "SELECT pubkey_x25519, address_str, fingerprint_hex, created_at_unix
             FROM recipient_identity WHERE id = 1",
            [],
            |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?, r.get(3)?)),
        )?;
        // Next version: max(history.version)+1, or 1 if empty.
        let next_version: i64 = tx
            .query_row(
                "SELECT COALESCE(MAX(version), 0) + 1 FROM recipient_identity_history",
                [],
                |r| r.get(0),
            )
            .unwrap_or(1);
        tx.execute(
            "INSERT INTO recipient_identity_history
                 (version, pubkey_x25519, keystore_alias, address_str,
                  fingerprint_hex, created_at_unix, retired_at_unix)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
            params![
                next_version,
                cur.0,
                retire_alias,
                cur.1,
                cur.2,
                cur.3,
                retired_at_unix
            ],
        )?;
        tx.execute(
            "UPDATE recipient_identity
             SET pubkey_x25519 = ?1, address_str = ?2,
                 fingerprint_hex = ?3, created_at_unix = ?4
             WHERE id = 1",
            params![
                new_pub.as_slice(),
                new_address,
                new_fingerprint_hex,
                new_created_at_unix
            ],
        )?;
        tx.commit()?;
        Ok(next_version)
    }

    /// List the rotation history (most-recent retirement first).
    pub fn list_recipient_identity_history(
        &self,
    ) -> Result<Vec<RecipientIdentityHistoryRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, version, pubkey_x25519, keystore_alias,
                    address_str, fingerprint_hex, created_at_unix,
                    retired_at_unix
             FROM recipient_identity_history
             ORDER BY retired_at_unix DESC, id DESC",
        )?;
        let rows = stmt
            .query_map([], |r| {
                let pub_blob: Vec<u8> = r.get(2)?;
                Ok(RecipientIdentityHistoryRow {
                    id: r.get(0)?,
                    version: r.get(1)?,
                    pubkey_x25519_hex: hex_encode(&pub_blob),
                    keystore_alias: r.get(3)?,
                    address_str: r.get(4)?,
                    fingerprint_hex: r.get(5)?,
                    created_at_unix: r.get(6)?,
                    retired_at_unix: r.get(7)?,
                })
            })?
            .collect::<rusqlite::Result<Vec<_>>>()?;
        Ok(rows)
    }

    /// Append one row to the custody_events audit log. `kind` is
    /// one of: created, rotated, locked, unlocked, panic_wipe.
    pub fn insert_custody_event(
        &self,
        at_unix: i64,
        kind: &str,
        level: &str,
        detail_json: &str,
    ) -> Result<i64> {
        let conn = self.conn.lock().unwrap();
        conn.execute(
            "INSERT INTO custody_events (at_unix, kind, level, detail_json)
             VALUES (?1, ?2, ?3, ?4)",
            params![at_unix, kind, level, detail_json],
        )?;
        Ok(conn.last_insert_rowid())
    }

    /// List recent custody events, newest first. `limit` caps the
    /// row count (use 200 for the UI default).
    pub fn list_custody_events(&self, limit: i64) -> Result<Vec<CustodyEventRow>> {
        let conn = self.conn.lock().unwrap();
        let mut stmt = conn.prepare(
            "SELECT id, at_unix, kind, level, detail_json
             FROM custody_events ORDER BY id DESC LIMIT ?1",
        )?;
        let rows = stmt
            .query_map(params![limit], |r| {
                Ok(CustodyEventRow {
                    id: r.get(0)?,
                    at_unix: r.get(1)?,
                    kind: r.get(2)?,
                    level: r.get(3)?,
                    detail_json: r.get(4)?,
                })
            })?
            .collect::<rusqlite::Result<Vec<_>>>()?;
        Ok(rows)
    }

    /// Device Custody B5: enumerate every non-empty `keystore`
    /// alias referenced anywhere in the wizard DB. Used by
    /// `panic_wipe` to call `Keystore::forget` against the OS
    /// keyring before deleting the DB itself.
    ///
    /// The publisher-key alias and the cloud-token alias on the
    /// `operators` table cover the bulk of secrets. Cells (V008)
    /// reference a bundle-signer priv alias and (when admin) an
    /// admin priv alias.
    pub fn list_all_keystore_aliases(&self) -> Result<Vec<String>> {
        let conn = self.conn.lock().unwrap();
        let mut aliases: Vec<String> = Vec::new();
        let mut push = |s: String| {
            if !s.is_empty() {
                aliases.push(s);
            }
        };
        // operators
        let mut stmt = conn.prepare(
            "SELECT id, publisher_priv_keystore_alias, cloud_token_keystore_alias
             FROM operators",
        )?;
        let rows = stmt.query_map([], |r| {
            Ok((
                r.get::<_, i64>(0)?,
                r.get::<_, String>(1)?,
                r.get::<_, String>(2)?,
            ))
        })?;
        for row in rows {
            let (id, a, b) = row?;
            push(a);
            push(b);
            // The Cloudflare token has no column: it is stored under
            // the conventional alias `daal.cloudflare.<id>.token`
            // (commands.rs::provision_cdn_front). Emitting it here is
            // what makes panic_wipe actually wipe it, and what lets
            // the PIN→custody migration find it. Both consumers treat
            // a non-existent alias as a no-op, so emitting it
            // unconditionally is safe.
            push(format!("daal.cloudflare.{id}.token"));
            // The relay's update state (addon_standby::update_state_alias).
            // No column; carried by migration, erased by panic_wipe.
            push(format!("update_people_{id}"));
            // Whether a note switch was ever on (addon_notes::notes_ever_on_alias).
            push(crate::addon_notes::notes_ever_on_alias(id));
            // The relay's earlier pack ids (freshness::pack_ids_before_alias).
            push(crate::freshness::pack_ids_before_alias(id));
        }
        // The publisher's update root (addon_standby::UPDATE_ROOT_ALIAS).
        push("update_root".to_string());
        // The GitHub account key and what is kept beside it
        // (addon_notes::GITHUB_ACCOUNT_ALIASES). No column, no relay.
        for a in crate::addon_notes::GITHUB_ACCOUNT_ALIASES {
            push(a.to_string());
        }
        // The Cloudflare and Google accounts (Accounts page): the key, the
        // zone every person's phone asks for, what is kept beside them.
        for a in [
            crate::addon_cdn::ACCOUNT_ALIAS,
            crate::addon_cdn::ACCOUNT_ZONE_ALIAS,
            crate::addon_cdn::ACCOUNT_EXTRA_ALIAS,
        ] {
            push(a.to_string());
        }
        for a in crate::addon_google::ACCOUNT_ALIASES {
            push(a.to_string());
        }
        // V019: an add-on's own secret (a Cloudflare token, a script
        // write key). Listed so panic_wipe erases it too.
        if let Ok(mut stmt) = conn.prepare("SELECT secret_alias FROM relay_addons") {
            if let Ok(rows) = stmt.query_map([], |r| r.get::<_, String>(0)) {
                for a in rows.flatten() {
                    push(a);
                }
            }
        }
        // cells (V008)
        if let Ok(mut stmt) = conn.prepare(
            "SELECT bundle_signer_priv_alias, admin_priv_alias FROM cells",
        ) {
            if let Ok(rows) = stmt.query_map([], |r| {
                Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?))
            }) {
                for row in rows.flatten() {
                    push(row.0);
                    push(row.1);
                }
            }
        }
        Ok(aliases)
    }
}

/// Lowercase hex encoder shared by history-row mirrors.
fn hex_encode(b: &[u8]) -> String {
    let mut s = String::with_capacity(b.len() * 2);
    for byte in b {
        s.push_str(&format!("{:02x}", byte));
    }
    s
}

/// FRP-14: input for `OperatorDb::insert_recipient`.
#[derive(Debug, Clone)]
pub struct NewRecipientRow {
    pub operator_id: i64,
    pub name: String,
    pub display_name: String,
    pub address_str: String,
    pub pubkey_x25519_hex: String,
    pub fingerprint_hex: String,
    pub vless_uuid: String,
    pub reality_short_id: String,
    pub hy2_password: String,
    pub naive_password: String,
    pub ws_path: String,
    pub provisioned_at_unix: i64,
}

/// FRP-14: recipient row as returned by `OperatorDb::list_recipients`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RecipientRow {
    pub id: i64,
    pub operator_id: i64,
    pub name: String,
    pub display_name: String,
    pub address_str: String,
    pub pubkey_x25519_hex: String,
    pub fingerprint_hex: String,
    pub vless_uuid: String,
    pub reality_short_id: String,
    pub hy2_password: String,
    pub naive_password: String,
    pub ws_path: String,
    pub provisioned_at_unix: i64,
    pub revoked_at_unix: i64,
}

/// FRP-14 Layer 3c V010: singleton recipient identity row.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RecipientIdentityRow {
    pub pubkey_x25519: Vec<u8>,
    pub keystore_alias: String,
    pub address_str: String,
    pub fingerprint_hex: String,
    pub created_at_unix: i64,
}

/// Device Custody B4 V011: one row per rotated-out recipient
/// identity, oldest first. Allows `.sbpx` import to grace-decrypt
/// using any prior priv-key.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct RecipientIdentityHistoryRow {
    pub id: i64,
    pub version: i64,
    pub pubkey_x25519_hex: String,
    pub keystore_alias: String,
    pub address_str: String,
    pub fingerprint_hex: String,
    pub created_at_unix: i64,
    pub retired_at_unix: i64,
}

/// Device Custody B4 V011: an append-only audit event for the
/// Settings → Custody → History view.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct CustodyEventRow {
    pub id: i64,
    pub at_unix: i64,
    pub kind: String,
    pub level: String,
    pub detail_json: String,
}

/// FRP-11 V008: cell row mirror for the wizard UI.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CellRow {
    pub id: i64,
    pub cell_id: String,
    pub membership_doc_json: String,
    pub delegation_doc_json: String,
    pub bundle_signer_priv_alias: String,
    pub directory_url: String,
    pub trust_label: String,
    pub joined_at_unix: i64,
    pub is_admin: bool,
    pub admin_priv_alias: String,
}

/// V006: derive the structured rotation_kind tag from the
/// free-form rotation_reason text the caller supplied. Recognises
/// the "L<n>[_<TAG>] | <reason>" prefix produced by
/// rotate_execute and maps each level to its tag. Returns ""
/// when the reason text doesn't start with a recognized prefix
/// (e.g. provisioning rows in tests).
fn derive_rotation_kind(reason: &str) -> &'static str {
    if reason.starts_with("L1 |") {
        "direct_l1"
    } else if reason.starts_with("L2 |") {
        "direct_l2"
    } else if reason.starts_with("L3 |") {
        "direct_l3"
    } else if reason.starts_with("L4 |") {
        "direct_l4"
    } else if reason.starts_with("L5 |") {
        "direct_l5"
    } else if reason.starts_with("L6 |") {
        "direct_l6"
    } else if reason.starts_with("L7_CDN_PATH |") {
        "cdn_path"
    } else if reason.starts_with("L8_CDN_HOSTNAME |") {
        "cdn_hostname"
    } else if reason.starts_with("L9_CDN_ORIGIN |") {
        "cdn_origin"
    } else {
        ""
    }
}

fn row_to_signed_sbp(row: &rusqlite::Row<'_>) -> rusqlite::Result<SignedSbpRow> {
    let active_int: i64 = row.get(8)?;
    // V006 added `rotation_kind` as the 10th column. Older
    // queries that don't request it pass through the
    // OptionalExtension fallback ("" empty string).
    let rotation_kind: String = row.get::<_, Option<String>>(9)?.unwrap_or_default();
    // V014. Same fallback shape as rotation_kind: a query that does not
    // request the columns reads as "not provably revertible", which is
    // the safe answer rather than the optimistic one.
    let prior_pack_still_serves: i64 = row.get::<_, Option<i64>>(10)?.unwrap_or(0);
    let prior_pack_dead_reason: String = row.get::<_, Option<String>>(11)?.unwrap_or_default();
    Ok(SignedSbpRow {
        id: row.get(0)?,
        operator_id: row.get(1)?,
        signed_at_unix: row.get(2)?,
        sbp_path: row.get(3)?,
        sbp_sha256: row.get(4)?,
        relay_pack_id: row.get(5)?,
        route_count: row.get(6)?,
        rotation_reason: row.get(7)?,
        active: active_int == 1,
        rotation_kind,
        prior_pack_still_serves: prior_pack_still_serves == 1,
        prior_pack_dead_reason,
    })
}

fn row_to_subkey(row: &rusqlite::Row<'_>) -> rusqlite::Result<SubkeyRow> {
    let active_int: i64 = row.get(11)?;
    Ok(SubkeyRow {
        id: row.get(0)?,
        operator_id: row.get(1)?,
        subkey_fingerprint_hex: row.get(2)?,
        subkey_pub_path: row.get(3)?,
        subkey_priv_path: row.get(4)?,
        subkey_cert_path: row.get(5)?,
        cert_json: row.get(6)?,
        label: row.get(7)?,
        valid_from_unix: row.get(8)?,
        valid_until_unix: row.get(9)?,
        rotated_at_unix: row.get(10)?,
        active: active_int == 1,
    })
}

fn row_to_cdn_front(row: &rusqlite::Row<'_>) -> rusqlite::Result<CdnFrontRow> {
    let aop_int: i64 = row.get(11)?;
    let dns_only_int: i64 = row.get(13)?;
    Ok(CdnFrontRow {
        id: row.get(0)?,
        operator_id: row.get(1)?,
        hostname: row.get(2)?,
        zone_id: row.get(3)?,
        public_path: row.get(4)?,
        origin_path: row.get(5)?,
        worker_route_id: row.get(6)?,
        origin_ca_fingerprint: row.get(7)?,
        origin_ca_cert_path: row.get(8)?,
        origin_ca_priv_path: row.get(9)?,
        aop_client_cert_path: row.get(10)?,
        aop_enabled: aop_int == 1,
        firewall_id: row.get(12)?,
        dns_only_present: dns_only_int == 1,
        edge_ranges_fetched_unix: row.get(14)?,
        last_verified_unix: row.get(15)?,
        created_unix: row.get(16)?,
    })
}

fn row_to_operator(row: &rusqlite::Row<'_>) -> rusqlite::Result<OperatorRow> {
    Ok(OperatorRow {
        id: row.get(0)?,
        status: row.get(1)?,
        operator_record_json: row.get(2)?,
        publisher_pub_hex: row.get(3)?,
        publisher_priv_keystore_alias: row.get(4)?,
        cloud_provider: row.get(5)?,
        cloud_token_keystore_alias: row.get(6)?,
        created_at_unix: row.get(7)?,
        last_provisioned_at_unix: row.get(8)?,
        decommissioned_at_unix: row.get(9)?,
        signed_sbp_sha256: row.get(10)?,
        signed_sbp_relay_pack_id: row.get(11)?,
        signed_sbp_at_unix: row.get(12)?,
        mgmt_port: row.get(13)?,
        mgmt_tls_fingerprint: row.get(14)?,
        // V012 — appended last in both SELECT lists on purpose.
        nickname: row.get(15)?,
        helper_ip: row.get(16)?,
        helper_ip_source: row.get(17)?,
        helper_ip_at_unix: row.get(18)?,
        // V013 — appended last for the same reason V012 was.
        freshness_mirrors_in_pack: row.get(19)?,
        freshness_pack_url: row.get(20)?,
        freshness_last_sequence: row.get(21)?,
    })
}

fn row_to_freshness_endpoint(
    row: &rusqlite::Row<'_>,
) -> rusqlite::Result<FreshnessEndpointRow> {
    let ok_int: i64 = row.get(15)?;
    Ok(FreshnessEndpointRow {
        id: row.get(0)?,
        operator_id: row.get(1)?,
        kind: row.get(2)?,
        position: row.get(3)?,
        public_base_url: row.get(4)?,
        account_id: row.get(5)?,
        bucket: row.get(6)?,
        key_prefix: row.get(7)?,
        gh_owner: row.get(8)?,
        gh_repo: row.get(9)?,
        gh_path_prefix: row.get(10)?,
        gh_branch: row.get(11)?,
        secret_alias: row.get(12)?,
        created_unix: row.get(13)?,
        last_publish_at_unix: row.get(14)?,
        last_publish_ok: ok_int == 1,
        last_publish_status: row.get(16)?,
        last_publish_detail: row.get(17)?,
        last_published_url: row.get(18)?,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn fresh_db_applies_v001() {
        let db = OperatorDb::open_in_memory().unwrap();
        let v: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT version FROM schema_migrations WHERE version = 1",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(v, 1);
    }

    #[test]
    fn migrations_are_idempotent() {
        let db = OperatorDb::open_in_memory().unwrap();
        db.run_migrations().unwrap();
        let count: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT COUNT(*) FROM schema_migrations WHERE version = 1",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(count, 1, "V001 must record exactly once");
    }

    #[test]
    fn insert_get_list_delete_round_trip() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision(
                r#"{"provider":"hetzner"}"#,
                "deadbeef",
                "daal.publisher.1.priv",
                "hetzner",
                "daal.cloud.1.token",
                1_700_000_000,
            )
            .unwrap();
        let row = db.get(id).unwrap();
        assert_eq!(row.status, "pre-provision");
        assert_eq!(row.publisher_pub_hex, "deadbeef");
        let all = db.list().unwrap();
        assert_eq!(all.len(), 1);
        db.delete(id).unwrap();
        assert!(db.list().unwrap().is_empty());
    }

    #[test]
    fn delete_sweeps_children_that_have_no_cascade() {
        // `signed_sbps` (V003), `subkeys` (V004) and `cdn_fronts`
        // (V005) declare a FOREIGN KEY on operators(id) with no
        // ON DELETE CASCADE, and both constructors set
        // foreign_keys=ON. Before the child sweep, one rotation was
        // enough to make removing that relay fail with "FOREIGN KEY
        // constraint failed" — and cancel_and_cleanup had already
        // erased the publisher's signing key by then.
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/staging/a.sbp", "sha-a", "rp-a", 3, "L1 first", &PriorPackFate::StillServes)
            .unwrap();
        db.insert_subkey_rotation(
            op, "fp-1", "/s/sub.pub", "/s/sub.priv", "/s/cert.json", "{}", "label", 1, 2, 3,
        )
        .unwrap();

        db.delete(op).expect("an operator that has rotated must still be removable");
        assert!(db.list().unwrap().is_empty());
        assert!(db.list_signed_sbps_history(op).unwrap().is_empty());
    }

    #[test]
    fn delete_unknown_id_errors() {
        let db = OperatorDb::open_in_memory().unwrap();
        let err = db.delete(999).unwrap_err();
        match err {
            DbError::NotFound(999) => (),
            e => panic!("unexpected error: {e:?}"),
        }
    }

    #[test]
    fn pin_attempt_count() {
        let db = OperatorDb::open_in_memory().unwrap();
        db.record_pin_attempt(100, false).unwrap();
        db.record_pin_attempt(200, false).unwrap();
        db.record_pin_attempt(300, true).unwrap();
        assert_eq!(db.count_recent_failed_pins(50).unwrap(), 2);
        assert_eq!(db.count_recent_failed_pins(150).unwrap(), 1);
        assert_eq!(db.count_recent_failed_pins(250).unwrap(), 0);
    }

    #[test]
    fn fresh_db_applies_v002() {
        let db = OperatorDb::open_in_memory().unwrap();
        let v: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT version FROM schema_migrations WHERE version = 2",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(v, 2);
    }

    #[test]
    fn record_signed_sbp_round_trip() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let row = db.get(id).unwrap();
        assert!(row.signed_sbp_sha256.is_none());
        db.record_signed_sbp(id, "abc123", "rp-xx", 9_999).unwrap();
        let row2 = db.get(id).unwrap();
        assert_eq!(row2.signed_sbp_sha256.as_deref(), Some("abc123"));
        assert_eq!(row2.signed_sbp_relay_pack_id.as_deref(), Some("rp-xx"));
        assert_eq!(row2.signed_sbp_at_unix, Some(9_999));
    }

    #[test]
    fn mark_provisioned_flips_status() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.mark_provisioned(id, 1234).unwrap();
        let row = db.get(id).unwrap();
        assert_eq!(row.status, "provisioned");
        assert_eq!(row.last_provisioned_at_unix, Some(1234));
    }

    // ---- V003 signed_sbps history ---------------------------------

    #[test]
    fn fresh_db_applies_v003() {
        let db = OperatorDb::open_in_memory().unwrap();
        let v: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT version FROM schema_migrations WHERE version = 3",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(v, 3);
    }

    #[test]
    fn v003_migrations_are_idempotent() {
        let db = OperatorDb::open_in_memory().unwrap();
        db.run_migrations().unwrap(); // idempotent re-run
        let count: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT COUNT(*) FROM schema_migrations WHERE version = 3",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(count, 1, "V003 must record exactly once");
    }

    #[test]
    fn record_rotated_sbp_inserts_active_and_flips_prior() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        // First rotation
        let row1_id = db
            .record_rotated_sbp(op, 1_000, "/staging/a.sbp", "sha-a", "rp-a", 3, "L1 first", &PriorPackFate::StillServes)
            .unwrap();
        // Second rotation flips the first row to inactive
        let row2_id = db
            .record_rotated_sbp(op, 2_000, "/staging/b.sbp", "sha-b", "rp-b", 4, "L3 swap", &PriorPackFate::StillServes)
            .unwrap();
        assert_ne!(row1_id, row2_id);

        let history = db.list_signed_sbps_history(op).unwrap();
        assert_eq!(history.len(), 2, "history rows = {}", history.len());
        // Most-recent first
        assert_eq!(history[0].id, row2_id);
        assert!(history[0].active);
        assert_eq!(history[1].id, row1_id);
        assert!(!history[1].active);

        // Active getter
        let active = db.active_signed_sbp(op).unwrap().unwrap();
        assert_eq!(active.id, row2_id);
        assert_eq!(active.relay_pack_id, "rp-b");

        // Projection columns updated
        let opr = db.get(op).unwrap();
        assert_eq!(opr.signed_sbp_sha256.as_deref(), Some("sha-b"));
        assert_eq!(opr.signed_sbp_relay_pack_id.as_deref(), Some("rp-b"));
        assert_eq!(opr.signed_sbp_at_unix, Some(2_000));
    }

    #[test]
    fn unique_active_index_enforces_one_active_per_operator() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1, "/a.sbp", "sa", "rp-a", 1, "", &PriorPackFate::StillServes)
            .unwrap();
        // Manually trying to insert a second active row outside the
        // transactional helper must fail the partial-unique-index.
        let conn = db.conn.lock().unwrap();
        let result = conn.execute(
            "INSERT INTO signed_sbps (
                operator_id, signed_at_unix, sbp_path, sbp_sha256,
                relay_pack_id, route_count, rotation_reason, active
             ) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, 1)",
            params![op, 2, "/b.sbp", "sb", "rp-b", 1, ""],
        );
        assert!(result.is_err(), "expected unique-index violation");
    }

    #[test]
    fn revert_restores_prior_sbp() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sa", "rp-a", 1, "L1", &PriorPackFate::StillServes)
            .unwrap();
        db.record_rotated_sbp(op, 2_000, "/b.sbp", "sb", "rp-b", 1, "L3", &PriorPackFate::StillServes)
            .unwrap();
        // Revert: the prior row "rp-a" should be active again
        let restored = db.revert_to_previous_sbp(op).unwrap();
        assert_eq!(restored.relay_pack_id, "rp-a");
        assert!(restored.active);
        // Active projection should match
        let active = db.active_signed_sbp(op).unwrap().unwrap();
        assert_eq!(active.relay_pack_id, "rp-a");
        let opr = db.get(op).unwrap();
        assert_eq!(opr.signed_sbp_relay_pack_id.as_deref(), Some("rp-a"));
        assert_eq!(opr.signed_sbp_at_unix, Some(1_000));
    }

    #[test]
    fn revert_with_no_history_errors() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        // Single rotation: no prior inactive row to restore
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sa", "rp-a", 1, "", &PriorPackFate::StillServes)
            .unwrap();
        let err = db.revert_to_previous_sbp(op).unwrap_err();
        match err {
            DbError::NotFound(id) if id == op => (),
            e => panic!("unexpected error: {e:?}"),
        }
    }

    #[test]
    fn record_rotated_sbp_unknown_operator_rolls_back() {
        let db = OperatorDb::open_in_memory().unwrap();
        let err = db
            .record_rotated_sbp(999, 1, "/a.sbp", "sa", "rp-a", 1, "", &PriorPackFate::StillServes)
            .unwrap_err();
        match err {
            DbError::NotFound(999) => (),
            e => panic!("unexpected error: {e:?}"),
        }
        // No half-applied rows should be visible.
        let conn = db.conn.lock().unwrap();
        let n: i64 = conn
            .query_row("SELECT COUNT(*) FROM signed_sbps", [], |r| r.get(0))
            .unwrap();
        assert_eq!(n, 0, "rolled-back tx must leave 0 rows");
    }

    /// THE ROTATION TRANSACTION IS ALL-OR-NOTHING, AND THE HALF THAT
    /// MATTERS IS THE FIRST STATEMENT.
    ///
    /// `record_rotated_sbp` marks the prior pack inactive, THEN inserts
    /// the new one. If the insert fails and the mark survives, the
    /// operator is left with no active pack at all — the wizard exports
    /// nothing, and the pack the family is actually using is flagged
    /// superseded. The existing unknown-operator test exercises the
    /// pre-check, which returns before the transaction opens; this one
    /// fails INSIDE it.
    #[test]
    fn the_rotation_transaction_is_all_or_nothing() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(
            op,
            1_000,
            "/a.sbp",
            "sha-a",
            "rp-a",
            1,
            "L1 | first",
            &PriorPackFate::StillServes,
        )
        .unwrap();
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch(
                "CREATE TRIGGER boom BEFORE INSERT ON signed_sbps
                 BEGIN SELECT RAISE(ABORT, 'simulated disk failure'); END;",
            )
            .unwrap();
        }
        let err = db
            .record_rotated_sbp(
                op,
                2_000,
                "/b.sbp",
                "sha-b",
                "rp-b",
                1,
                "L3 | swap",
                &PriorPackFate::StillServes,
            )
            .unwrap_err();
        assert!(matches!(err, DbError::Sqlite(_)), "got {err:?}");
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch("DROP TRIGGER boom;").unwrap();
        }

        let history = db.list_signed_sbps_history(op).unwrap();
        assert_eq!(history.len(), 1, "the failed insert must leave no row");
        assert!(
            history[0].active,
            "a failed rotation must leave the pack the family is using ACTIVE — \
             deactivating it and then failing to insert its replacement leaves the operator with nothing to hand out"
        );
        assert_eq!(
            db.active_signed_sbp(op).unwrap().unwrap().relay_pack_id,
            "rp-a"
        );
    }

    /// Revert refuses when the rotation that is currently active
    /// destroyed what the previous pack names, and says what happened.
    #[test]
    fn revert_refuses_when_the_previous_packs_relay_is_gone() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(
            op,
            1_000,
            "/a.sbp",
            "sha-a",
            "rp-a",
            1,
            "L1 | first",
            &PriorPackFate::StillServes,
        )
        .unwrap();
        db.record_rotated_sbp(
            op,
            2_000,
            "/b.sbp",
            "sha-b",
            "rp-b",
            1,
            "L4 | region burned",
            &PriorPackFate::Dead("the box was deleted and rebuilt in another region".into()),
        )
        .unwrap();

        match db.revert_to_previous_sbp(op).unwrap_err() {
            DbError::Irreversible { operator_id, reason } => {
                assert_eq!(operator_id, op);
                assert!(reason.contains("deleted and rebuilt"), "{reason}");
            }
            e => panic!("expected a refusal, got {e:?}"),
        }
        // Untouched: rp-b is still the pack to hand out.
        assert_eq!(
            db.active_signed_sbp(op).unwrap().unwrap().relay_pack_id,
            "rp-b"
        );
    }

    /// A `Dead` fate with no sentence is still refused, and still says
    /// something an operator can act on. The empty string would be a
    /// refusal with no reason attached.
    #[test]
    fn an_unexplained_dead_fate_still_produces_a_readable_refusal() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sa", "rp-a", 1, "L1 | x", &PriorPackFate::StillServes)
            .unwrap();
        db.record_rotated_sbp(op, 2_000, "/b.sbp", "sb", "rp-b", 1, "L1 | y", &PriorPackFate::Dead(String::new()))
            .unwrap();
        match db.revert_to_previous_sbp(op).unwrap_err() {
            DbError::Irreversible { reason, .. } => assert!(!reason.trim().is_empty()),
            e => panic!("expected a refusal, got {e:?}"),
        }
    }

    /// AN L9 AUDIT ROW IS NOT A REVERT TARGET.
    ///
    /// `record_origin_only_rotation` inserts at active=0 carrying a COPY
    /// of the then-active bundle's path and digest — it supersedes
    /// nothing. It is also, by timestamp, the most recent inactive row,
    /// so an unfiltered revert would pick it, deactivate the row it was
    /// copied from, and leave two rows describing one pack with the
    /// wrong one live.
    #[test]
    fn revert_skips_the_audit_only_origin_rotation_row() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sha-a", "rp-a", 1, "L1 | first", &PriorPackFate::StillServes)
            .unwrap();
        db.record_rotated_sbp(op, 2_000, "/b.sbp", "sha-b", "rp-b", 1, "L3 | swap", &PriorPackFate::StillServes)
            .unwrap();
        // The L9 lands LAST, so it wins any naive "most recent inactive".
        db.record_origin_only_rotation(op, 3_000, "L9_CDN_ORIGIN | rebuilt vps")
            .unwrap();

        let restored = db.revert_to_previous_sbp(op).unwrap();
        assert_eq!(
            restored.relay_pack_id, "rp-a",
            "revert must go back to the real superseded pack, not the L9 audit copy"
        );
        let history = db.list_signed_sbps_history(op).unwrap();
        assert_eq!(history.iter().filter(|r| r.active).count(), 1);
        assert!(history
            .iter()
            .find(|r| r.rotation_kind == "cdn_origin")
            .is_some_and(|r| !r.active));
    }

    /// V014 backfill: rows written before the wizard tracked
    /// reversibility are marked not-revertible, with a reason that says
    /// why rather than claiming a finding. A wrong `1` here would be a
    /// dead pack offered as a working one.
    #[test]
    fn legacy_history_rows_are_not_assumed_revertible() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sa", "rp-a", 1, "L1 | x", &PriorPackFate::StillServes)
            .unwrap();
        // A row inserted the way a pre-V014 build would have: the two
        // new columns left to their defaults.
        {
            let conn = db.conn.lock().unwrap();
            conn.execute(
                "UPDATE signed_sbps SET active = 0 WHERE operator_id = ?1",
                params![op],
            )
            .unwrap();
            conn.execute(
                "INSERT INTO signed_sbps (operator_id, signed_at_unix, sbp_path, sbp_sha256,
                                          relay_pack_id, route_count, rotation_reason, active, rotation_kind)
                 VALUES (?1, 2000, '/legacy.sbp', 'sl', 'rp-legacy', 1, 'L3 | legacy', 1, 'direct_l3')",
                params![op],
            )
            .unwrap();
        }
        match db.revert_to_previous_sbp(op).unwrap_err() {
            DbError::Irreversible { reason, .. } => assert!(!reason.trim().is_empty(), "{reason}"),
            e => panic!("a legacy row must not be assumed revertible, got {e:?}"),
        }
    }

    #[test]
    fn open_at_path_round_trip() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("operators.db");
        let db = OperatorDb::open_at(&path).unwrap();
        let _ = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        drop(db);
        let db2 = OperatorDb::open_at(&path).unwrap();
        assert_eq!(db2.list().unwrap().len(), 1);
    }

    // ---- V004 subkey rotation history (FRP-7.5) -------------------

    #[test]
    fn fresh_db_applies_v004() {
        let db = OperatorDb::open_in_memory().unwrap();
        let v: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT version FROM schema_migrations WHERE version = 4",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(v, 4);
    }

    #[test]
    fn insert_subkey_rotation_flips_prior_active() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let id1 = db
            .insert_subkey_rotation(
                op,
                "fp1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
                "/sub/1.pub",
                "/sub/1.priv",
                "/sub/1.cert",
                "{\"v\":1}",
                "first",
                100,
                100 + 90 * 86400,
                100,
            )
            .unwrap();
        let id2 = db
            .insert_subkey_rotation(
                op,
                "fp2bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
                "/sub/2.pub",
                "/sub/2.priv",
                "/sub/2.cert",
                "{\"v\":1}",
                "second",
                200,
                200 + 90 * 86400,
                200,
            )
            .unwrap();
        assert_ne!(id1, id2);
        let history = db.list_subkey_history(op).unwrap();
        assert_eq!(history.len(), 2);
        assert_eq!(history[0].id, id2);
        assert!(history[0].active);
        assert_eq!(history[1].id, id1);
        assert!(!history[1].active);
        let active = db.active_subkey(op).unwrap().unwrap();
        assert_eq!(active.id, id2);
        assert_eq!(active.label, "second");
    }

    #[test]
    fn unique_active_subkey_per_operator() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        // Direct INSERT bypassing the helper; should violate the
        // partial-unique-index after the second active=1 row.
        let mut conn = db.conn.lock().unwrap();
        let tx = conn.transaction().unwrap();
        tx.execute(
            "INSERT INTO subkeys (operator_id, subkey_fingerprint_hex,
                subkey_pub_path, subkey_priv_path, subkey_cert_path,
                cert_json, label, valid_from_unix, valid_until_unix,
                rotated_at_unix, active)
             VALUES (?1, 'fp1', 'p1', 'pr1', 'c1', '{}', 'first', 1, 2, 1, 1)",
            params![op],
        )
        .unwrap();
        let res = tx.execute(
            "INSERT INTO subkeys (operator_id, subkey_fingerprint_hex,
                subkey_pub_path, subkey_priv_path, subkey_cert_path,
                cert_json, label, valid_from_unix, valid_until_unix,
                rotated_at_unix, active)
             VALUES (?1, 'fp2', 'p2', 'pr2', 'c2', '{}', 'second', 1, 2, 2, 1)",
            params![op],
        );
        assert!(
            res.is_err(),
            "second active=1 row must violate unique index"
        );
    }

    /// FRP-9 V006: derive_rotation_kind maps every rotation level
    /// produced by rotate_execute to its structured tag. Unknown
    /// prefixes (legacy / non-rotation rows) yield empty string.
    #[test]
    fn derive_rotation_kind_maps_all_levels() {
        assert_eq!(derive_rotation_kind("L1 | foo"), "direct_l1");
        assert_eq!(derive_rotation_kind("L2 | sni blocked"), "direct_l2");
        assert_eq!(derive_rotation_kind("L3 | ip burned"), "direct_l3");
        assert_eq!(derive_rotation_kind("L4 | dc burned"), "direct_l4");
        assert_eq!(derive_rotation_kind("L5 | family burned"), "direct_l5");
        assert_eq!(derive_rotation_kind("L6 | toolbox swap"), "direct_l6");
        assert_eq!(
            derive_rotation_kind("L7_CDN_PATH | path burned"),
            "cdn_path"
        );
        assert_eq!(
            derive_rotation_kind("L8_CDN_HOSTNAME | host blocked"),
            "cdn_hostname"
        );
        assert_eq!(
            derive_rotation_kind("L9_CDN_ORIGIN | rebuilt vps"),
            "cdn_origin"
        );
        // Unknown / legacy / blank → empty.
        assert_eq!(derive_rotation_kind(""), "");
        assert_eq!(derive_rotation_kind("rebuilt vps"), "");
    }

    /// FRP-9 V006: record_rotated_sbp persists the structured
    /// rotation_kind alongside the free-form rotation_reason, and
    /// list_signed_sbps_history returns it. The audit-only L9
    /// path written via record_origin_only_rotation also carries
    /// the cdn_origin tag.
    #[test]
    fn record_rotated_sbp_persists_rotation_kind() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.record_rotated_sbp(op, 1_000, "/a.sbp", "sa", "rp-a", 1, "L7_CDN_PATH | path", &PriorPackFate::StillServes)
            .unwrap();
        db.record_origin_only_rotation(op, 2_000, "L9_CDN_ORIGIN | rebuilt")
            .unwrap();
        let history = db.list_signed_sbps_history(op).unwrap();
        assert_eq!(history.len(), 2);
        // Most-recent first → L9 audit row, then L7.
        let l9 = history.iter().find(|r| !r.active).unwrap();
        let l7 = history.iter().find(|r| r.active).unwrap();
        assert_eq!(l9.rotation_kind, "cdn_origin");
        assert_eq!(l7.rotation_kind, "cdn_path");
    }

    // ---- FRP-10 V007 mgmt-plane fields ----------------------------

    #[test]
    fn fresh_db_applies_v007() {
        let db = OperatorDb::open_in_memory().unwrap();
        let v: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT version FROM schema_migrations WHERE version = 7",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(v, 7);
    }

    #[test]
    fn v007_legacy_rows_default_to_v15_markers() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let row = db.get(id).unwrap();
        assert_eq!(
            row.mgmt_port, 0,
            "V1.5 record must default to mgmt_port = 0"
        );
        assert_eq!(
            row.mgmt_tls_fingerprint, "",
            "V1.5 record must default to empty fingerprint"
        );
    }

    /// V016 on a database that already holds relays and people: every
    /// existing person is stamped with their relay's CURRENT management
    /// fingerprint (assumed fine), the everyone-file marker likewise,
    /// and the new columns get their defaults.
    #[test]
    fn v016_backfills_the_box_markers_from_the_current_fingerprint() {
        let conn = Connection::open_in_memory().unwrap();
        conn.pragma_update(None, "foreign_keys", &"ON").unwrap();
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch(
                "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY,
                     name TEXT NOT NULL, applied_at_unix INTEGER NOT NULL)",
            )
            .unwrap();
            for m in MIGRATIONS.iter().filter(|m| m.version < 16) {
                conn.execute_batch(m.sql).unwrap();
                conn.execute(
                    "INSERT INTO schema_migrations VALUES (?1, ?2, 0)",
                    params![m.version, m.name],
                )
                .unwrap();
            }
        }
        let fp = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        let a = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        let b = db.insert_pre_provision("{}", "cd", "k2", "hetzner", "t2", 1).unwrap();
        db.record_mgmt_plane(a, 42424, fp).unwrap();
        {
            let conn = db.conn.lock().unwrap();
            for (op, name, pk) in [(a, "r1", "11"), (b, "r1", "22")] {
                conn.execute(
                    "INSERT INTO recipients (operator_id, name, address_str, pubkey_x25519_hex,
                         fingerprint_hex, vless_uuid, reality_short_id, hy2_password,
                         naive_password, ws_path, provisioned_at_unix)
                     VALUES (?1, ?2, 'daal1x', ?3, 'f', 'u', 's', 'h', 'n', '/w', 1)",
                    params![op, name, pk.repeat(32)],
                )
                .unwrap();
            }
        }
        db.run_migrations().unwrap();
        let fps_a = db.recipient_box_fps(a).unwrap();
        assert_eq!(fps_a.values().next().unwrap(), fp);
        let fps_b = db.recipient_box_fps(b).unwrap();
        assert_eq!(fps_b.values().next().unwrap(), "", "a relay with no mgmt key yet");
        assert_eq!(db.shared_box_fp(a).unwrap(), fp);
        assert_eq!(db.count_people_needing_renewal(a).unwrap(), 0);
        assert_eq!(db.last_health(a).unwrap(), (String::new(), 0));
        assert!(db.unreleased_addresses(a).unwrap().is_empty());
        // And a rebuild (new fingerprint) is what makes them stale.
        let fp2 = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210";
        db.record_mgmt_plane(a, 42424, fp2).unwrap();
        assert_eq!(db.count_people_needing_renewal(a).unwrap(), 1);
    }

    #[test]
    fn record_mgmt_plane_round_trips() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let fp = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        db.record_mgmt_plane(id, 42424, fp).unwrap();
        let row = db.get(id).unwrap();
        assert_eq!(row.mgmt_port, 42424);
        assert_eq!(row.mgmt_tls_fingerprint, fp);
    }

    #[test]
    fn record_mgmt_plane_lowercases_fingerprint() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let fp_upper = "ABCDEF1234567890ABCDEF1234567890ABCDEF1234567890ABCDEF1234567890";
        db.record_mgmt_plane(id, 12345, fp_upper).unwrap();
        let row = db.get(id).unwrap();
        assert_eq!(row.mgmt_tls_fingerprint, fp_upper.to_lowercase());
    }

    #[test]
    fn record_mgmt_plane_rejects_bad_port() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let fp = "0".repeat(64);
        for &p in &[0i64, 1, 80, 443, 9999, 65001, 70000] {
            assert!(
                db.record_mgmt_plane(id, p, &fp).is_err(),
                "port {p} must be rejected"
            );
        }
    }

    #[test]
    fn record_mgmt_plane_rejects_bad_fingerprint() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        // wrong length
        assert!(db.record_mgmt_plane(id, 42424, "deadbeef").is_err());
        // contains non-hex
        let bad = "z".repeat(64);
        assert!(db.record_mgmt_plane(id, 42424, &bad).is_err());
        // empty
        assert!(db.record_mgmt_plane(id, 42424, "").is_err());
    }

    #[test]
    fn record_mgmt_plane_unknown_id_errors() {
        let db = OperatorDb::open_in_memory().unwrap();
        let fp = "0".repeat(64);
        let err = db.record_mgmt_plane(999, 42424, &fp).unwrap_err();
        match err {
            DbError::NotFound(999) => (),
            e => panic!("unexpected error: {e:?}"),
        }
    }

    // ---- FRP-11 V008 cells ---------------------------------------

    fn sample_cell(suffix: &str) -> CellRow {
        CellRow {
            id: 0, // assigned by insert
            cell_id: format!("cell-{suffix}"),
            membership_doc_json: "{\"cell_id\":\"cell-1\"}".to_string(),
            delegation_doc_json: "{\"cell_id\":\"cell-1\"}".to_string(),
            bundle_signer_priv_alias: "cell-1.bundle-signer".to_string(),
            directory_url: "https://r2.example.com/cell/cell-1/directory.json".to_string(),
            trust_label: "".to_string(),
            joined_at_unix: 1735689600,
            is_admin: false,
            admin_priv_alias: "".to_string(),
        }
    }

    #[test]
    fn v008_migration_creates_cells_table() {
        let db = OperatorDb::open_in_memory().unwrap();
        let count: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT COUNT(*) FROM schema_migrations WHERE version = 8",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(count, 1);
    }

    #[test]
    fn insert_and_lookup_cell_round_trip() {
        let db = OperatorDb::open_in_memory().unwrap();
        let id = db.insert_cell(&sample_cell("a")).unwrap();
        let fetched = db.lookup_cell("cell-a").unwrap().unwrap();
        assert_eq!(fetched.id, id);
        assert_eq!(fetched.cell_id, "cell-a");
        assert_eq!(fetched.is_admin, false);
    }

    #[test]
    fn lookup_cell_missing_returns_none() {
        let db = OperatorDb::open_in_memory().unwrap();
        assert!(db.lookup_cell("nonexistent").unwrap().is_none());
    }

    #[test]
    fn insert_cell_rejects_empty_cell_id() {
        let db = OperatorDb::open_in_memory().unwrap();
        let mut c = sample_cell("a");
        c.cell_id = "".to_string();
        assert!(db.insert_cell(&c).is_err());
    }

    #[test]
    fn insert_cell_rejects_admin_without_priv_alias() {
        let db = OperatorDb::open_in_memory().unwrap();
        let mut c = sample_cell("a");
        c.is_admin = true;
        c.admin_priv_alias = "".to_string();
        assert!(db.insert_cell(&c).is_err());
    }

    #[test]
    fn insert_cell_admin_with_priv_alias_succeeds() {
        let db = OperatorDb::open_in_memory().unwrap();
        let mut c = sample_cell("a");
        c.is_admin = true;
        c.admin_priv_alias = "cell-a.admin-2".to_string();
        let id = db.insert_cell(&c).unwrap();
        let fetched = db.lookup_cell("cell-a").unwrap().unwrap();
        assert_eq!(fetched.id, id);
        assert!(fetched.is_admin);
        assert_eq!(fetched.admin_priv_alias, "cell-a.admin-2");
    }

    #[test]
    fn insert_cell_unique_cell_id_enforced() {
        let db = OperatorDb::open_in_memory().unwrap();
        db.insert_cell(&sample_cell("dup")).unwrap();
        assert!(db.insert_cell(&sample_cell("dup")).is_err());
    }

    #[test]
    fn list_cells_orders_by_joined_at_desc() {
        let db = OperatorDb::open_in_memory().unwrap();
        let mut a = sample_cell("a");
        a.joined_at_unix = 1000;
        let mut b = sample_cell("b");
        b.joined_at_unix = 2000;
        db.insert_cell(&a).unwrap();
        db.insert_cell(&b).unwrap();
        let list = db.list_cells().unwrap();
        assert_eq!(list.len(), 2);
        assert_eq!(list[0].cell_id, "cell-b");
        assert_eq!(list[1].cell_id, "cell-a");
    }

    #[test]
    fn record_cell_revocation_round_trips() {
        let db = OperatorDb::open_in_memory().unwrap();
        let cell_id = db.insert_cell(&sample_cell("rev")).unwrap();
        let rev_id = db
            .record_cell_revocation(cell_id, "9f3a1c2b", "{\"sig\":\"...\"}", 1735690000)
            .unwrap();
        assert!(rev_id > 0);
        let count: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row("SELECT COUNT(*) FROM cell_revocations", [], |r| r.get(0))
            .unwrap();
        assert_eq!(count, 1);
    }

    // -----------------------------------------------------------------
    // FRP-14 V009 recipient_book tests
    // -----------------------------------------------------------------

    fn sample_recipient(op_id: i64, idx: i64) -> NewRecipientRow {
        // Vary pubkey + fingerprint per idx so the UNIQUE
        // (operator_id, pubkey_x25519_hex) constraint isn't tripped
        // when fixtures share an operator.
        let byte = (idx & 0xff) as u8;
        let pk = format!("{:02x}", byte).repeat(32);
        let fp = format!("{:02x}", byte ^ 0xa5).repeat(32);
        NewRecipientRow {
            operator_id: op_id,
            name: format!("r{}", idx),
            display_name: format!("Recipient {}", idx),
            address_str: format!("daal1mock{}", idx),
            pubkey_x25519_hex: pk,
            fingerprint_hex: fp,
            vless_uuid: "00000000-0000-0000-0000-000000000000".to_string(),
            reality_short_id: "deadbeef".to_string(),
            hy2_password: "hy2pw".to_string(),
            naive_password: "naivepw".to_string(),
            ws_path: format!("/r{}/cafebabe", idx),
            provisioned_at_unix: 1_700_000_000 + idx,
        }
    }

    #[test]
    fn v009_migration_creates_recipients_tables() {
        let db = OperatorDb::open_in_memory().unwrap();
        let count: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row(
                "SELECT COUNT(*) FROM schema_migrations WHERE version = 9",
                [],
                |r| r.get(0),
            )
            .unwrap();
        assert_eq!(count, 1);
    }

    #[test]
    fn reserve_recipient_name_is_monotonic_per_operator() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        assert_eq!(db.reserve_recipient_name(op_id).unwrap(), "r1");
        assert_eq!(db.reserve_recipient_name(op_id).unwrap(), "r2");
        assert_eq!(db.reserve_recipient_name(op_id).unwrap(), "r3");
    }

    #[test]
    fn reserve_recipient_name_is_per_operator() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_a = db
            .insert_pre_provision("{}", "aa", "k1", "hetzner", "t1", 1)
            .unwrap();
        let op_b = db
            .insert_pre_provision("{}", "bb", "k2", "hetzner", "t2", 2)
            .unwrap();
        assert_eq!(db.reserve_recipient_name(op_a).unwrap(), "r1");
        assert_eq!(db.reserve_recipient_name(op_b).unwrap(), "r1");
        assert_eq!(db.reserve_recipient_name(op_a).unwrap(), "r2");
    }

    #[test]
    fn insert_and_list_recipient_round_trip() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let r_id = db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        assert!(r_id > 0);

        let list = db.list_recipients(op_id).unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].name, "r1");
        assert_eq!(list[0].display_name, "Recipient 1");
        assert_eq!(list[0].revoked_at_unix, 0);

        let fetched = db.get_recipient(op_id, r_id).unwrap().unwrap();
        assert_eq!(fetched.address_str, "daal1mock1");
    }

    #[test]
    fn unique_name_per_operator_enforced() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        // Reuse same name on the same operator.
        let dup = NewRecipientRow {
            pubkey_x25519_hex: "11".repeat(32),
            ..sample_recipient(op_id, 1)
        };
        assert!(db.insert_recipient(dup).is_err());
    }

    #[test]
    fn list_recipients_orders_by_provisioned_desc() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        db.insert_recipient(sample_recipient(op_id, 2)).unwrap();
        let list = db.list_recipients(op_id).unwrap();
        assert_eq!(list.len(), 2);
        assert_eq!(list[0].name, "r2");
        assert_eq!(list[1].name, "r1");
    }

    #[test]
    fn mark_recipient_revoked_updates_row() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let r_id = db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        db.mark_recipient_revoked(r_id, 1_700_999_999).unwrap();
        let row = db.get_recipient(op_id, r_id).unwrap().unwrap();
        assert_eq!(row.revoked_at_unix, 1_700_999_999);
    }

    #[test]
    fn delete_recipient_removes_row_and_is_operator_scoped() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let r1 = db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        db.insert_recipient(sample_recipient(op_id, 2)).unwrap();

        db.delete_recipient(op_id, r1).unwrap();
        assert!(db.get_recipient(op_id, r1).unwrap().is_none());
        // The sibling row survives.
        assert_eq!(db.list_recipients(op_id).unwrap().len(), 1);

        // A wrong operator id (or an already-deleted id) is NotFound.
        match db.delete_recipient(op_id, r1).unwrap_err() {
            DbError::NotFound(id) if id == r1 => (),
            e => panic!("expected NotFound({r1}), got {e:?}"),
        }
    }

    #[test]
    fn count_live_recipients_excludes_revoked() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let r1 = db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        db.insert_recipient(sample_recipient(op_id, 2)).unwrap();
        db.insert_recipient(sample_recipient(op_id, 3)).unwrap();
        db.mark_recipient_revoked(r1, 1_701_000_000).unwrap();
        assert_eq!(db.count_live_recipients(op_id).unwrap(), 2);
    }

    /// V020: one LIVE row per address per relay. A removed row is
    /// history and does not hold the address; two live rows still clash.
    #[test]
    fn an_address_is_unique_among_live_rows_only() {
        let db = OperatorDb::open_in_memory().unwrap();
        let op_id = db
            .insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let first = db.insert_recipient(sample_recipient(op_id, 1)).unwrap();
        let same_address = |name: &str| NewRecipientRow {
            name: name.into(),
            ..sample_recipient(op_id, 1)
        };
        let err = db.insert_recipient(same_address("r2")).unwrap_err();
        assert!(format!("{err}").contains("UNIQUE"), "{err}");

        db.mark_recipient_revoked(first, 1_701_000_000).unwrap();
        let again = db.insert_recipient(same_address("r2")).unwrap();
        assert_ne!(again, first);
        // A third live row for the address is refused again.
        assert!(db.insert_recipient(same_address("r3")).is_err());
        // Names stay unique across live and removed rows alike.
        db.mark_recipient_revoked(again, 1_701_000_001).unwrap();
        assert!(db.insert_recipient(same_address("r1")).is_err());
        assert_eq!(db.list_recipients(op_id).unwrap().len(), 2);
    }

    /// V020 on a book that already holds people: every row and column
    /// survives the table rebuild, and so does the per-device restore
    /// state that references them (V018, ON DELETE CASCADE).
    #[test]
    fn v020_keeps_every_row_and_the_restore_state() {
        let conn = Connection::open_in_memory().unwrap();
        conn.pragma_update(None, "foreign_keys", &"ON").unwrap();
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch(
                "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY,
                     name TEXT NOT NULL, applied_at_unix INTEGER NOT NULL)",
            )
            .unwrap();
            for m in MIGRATIONS.iter().filter(|m| m.version < 20) {
                conn.execute_batch(m.sql).unwrap();
                conn.execute(
                    "INSERT INTO schema_migrations VALUES (?1, ?2, 0)",
                    params![m.version, m.name],
                )
                .unwrap();
            }
        }
        let op = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        let live = db.insert_recipient(sample_recipient(op, 1)).unwrap();
        let gone = db.insert_recipient(sample_recipient(op, 2)).unwrap();
        db.mark_recipient_revoked(gone, 1_701_000_000).unwrap();
        {
            let conn = db.conn.lock().unwrap();
            conn.execute(
                "UPDATE recipients SET creds_box_fp = 'fp-live' WHERE id = ?1",
                params![live],
            )
            .unwrap();
            conn.execute(
                "INSERT INTO restore_unsettled (operator_id, recipient_id, state) VALUES (?1, ?2, 'ask')",
                params![op, live],
            )
            .unwrap();
        }
        let before = db.list_recipients(op).unwrap();

        db.run_migrations().unwrap();

        let after = db.list_recipients(op).unwrap();
        assert_eq!(before, after);
        assert_eq!(db.recipient_box_fps(op).unwrap()[&live], "fp-live");
        let unsettled: Vec<(i64, String)> = {
            let conn = db.conn.lock().unwrap();
            let mut st = conn
                .prepare("SELECT recipient_id, state FROM restore_unsettled")
                .unwrap();
            let rows = st
                .query_map([], |r| Ok((r.get(0)?, r.get(1)?)))
                .unwrap()
                .collect::<std::result::Result<_, _>>()
                .unwrap();
            rows
        };
        assert_eq!(unsettled, vec![(live, "ask".to_string())]);
        // The foreign key still points at the rebuilt table.
        db.delete_recipient(op, live).unwrap();
        let n: i64 = db
            .conn
            .lock()
            .unwrap()
            .query_row("SELECT COUNT(*) FROM restore_unsettled", [], |r| r.get(0))
            .unwrap();
        assert_eq!(n, 0);
        // And the removed address can be added again.
        db.insert_recipient(NewRecipientRow {
            name: "r3".into(),
            ..sample_recipient(op, 2)
        })
        .unwrap();
    }

    /// V023, fresh: one row at most, what the person saw survives a
    /// new check and a forgotten one.
    #[test]
    fn v023_servers_check_is_one_row() {
        let db = OperatorDb::open_in_memory().unwrap();
        assert_eq!(db.servers_check().unwrap(), None);
        db.forget_servers_check().unwrap();
        assert_eq!(db.servers_check().unwrap(), None);
        db.put_servers_check(10, r#"{"ok":true,"sig":"a"}"#).unwrap();
        db.set_servers_seen("a").unwrap();
        db.put_servers_check(20, r#"{"ok":true,"sig":"b"}"#).unwrap();
        assert_eq!(
            db.servers_check().unwrap(),
            Some((20, r#"{"ok":true,"sig":"b"}"#.to_string(), "a".to_string()))
        );
        db.forget_servers_check().unwrap();
        let (at, json, seen) = db.servers_check().unwrap().unwrap();
        assert_eq!((at, seen.as_str()), (0, "a"));
        assert!(json.contains("\"ok\":false"));
        let second = db.with_conn(|c| {
            c.execute(
                "INSERT INTO servers_check (id, checked_at, summary_json) VALUES (2, 0, '{}')",
                [],
            )
        });
        assert!(second.is_err(), "the CHECK keeps one row");
    }

    /// V023 on a database written by the build before it: the relays
    /// stay as they were and the cache starts empty.
    #[test]
    fn v023_upgrade_keeps_every_relay_and_starts_with_no_check() {
        let conn = Connection::open_in_memory().unwrap();
        conn.pragma_update(None, "foreign_keys", &"ON").unwrap();
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch(
                "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY,
                     name TEXT NOT NULL, applied_at_unix INTEGER NOT NULL)",
            )
            .unwrap();
            for m in MIGRATIONS.iter().filter(|m| m.version < 23) {
                conn.execute_batch(m.sql).unwrap();
                conn.execute(
                    "INSERT INTO schema_migrations VALUES (?1, ?2, 0)",
                    params![m.version, m.name],
                )
                .unwrap();
            }
        }
        let a = db
            .insert_pre_provision(r#"{"public_ip":"1.2.3.4"}"#, "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let before = db.get(a).unwrap();
        db.run_migrations().unwrap();
        assert_eq!(format!("{before:?}"), format!("{:?}", db.get(a).unwrap()));
        assert_eq!(db.servers_check().unwrap(), None);
        db.put_servers_check(5, "{}").unwrap();
        assert_eq!(db.servers_check().unwrap().map(|c| c.0), Some(5));
        assert_eq!(current_schema_version(), 23);
    }

    /// V022 on a database written by the build before it: every relay
    /// row stays as it was and gets the hello switch on (which changes
    /// nothing for a relay with no site name).
    #[test]
    fn v022_keeps_every_relay_and_turns_the_hello_switch_on() {
        let conn = Connection::open_in_memory().unwrap();
        conn.pragma_update(None, "foreign_keys", &"ON").unwrap();
        let db = OperatorDb {
            conn: Mutex::new(conn),
        };
        {
            let conn = db.conn.lock().unwrap();
            conn.execute_batch(
                "CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY,
                     name TEXT NOT NULL, applied_at_unix INTEGER NOT NULL)",
            )
            .unwrap();
            for m in MIGRATIONS.iter().filter(|m| m.version < 22) {
                conn.execute_batch(m.sql).unwrap();
                conn.execute(
                    "INSERT INTO schema_migrations VALUES (?1, ?2, 0)",
                    params![m.version, m.name],
                )
                .unwrap();
            }
        }
        let a = db
            .insert_pre_provision(r#"{"public_ip":"1.2.3.4"}"#, "ab", "k1", "hetzner", "t1", 1)
            .unwrap();
        let b = db.insert_pre_provision("{}", "cd", "k2", "vultr", "t2", 2).unwrap();
        db.set_nickname(a, "Home").unwrap();
        let before = (db.get(a).unwrap(), db.get(b).unwrap());

        db.run_migrations().unwrap();

        let after = (db.get(a).unwrap(), db.get(b).unwrap());
        assert_eq!(format!("{before:?}"), format!("{after:?}"));
        assert!(db.hello_name(a).unwrap());
        assert!(db.hello_name(b).unwrap());
        db.set_hello_name(a, false).unwrap();
        assert!(!db.hello_name(a).unwrap());
        assert!(db.hello_name(b).unwrap());
        // Only 0 and 1 are stored.
        let bad = db
            .conn
            .lock()
            .unwrap()
            .execute("UPDATE operators SET hello_name = 2 WHERE id = ?1", params![a]);
        assert!(bad.is_err());
        assert!(matches!(db.hello_name(999), Err(DbError::NotFound(999))));
        assert!(matches!(db.set_hello_name(999, true), Err(DbError::NotFound(999))));
    }

    // ---- FRP-14 Layer 3c V010: recipient_identity tests ----

    #[test]
    fn recipient_identity_get_returns_none_when_empty() {
        let db = OperatorDb::open_in_memory().unwrap();
        assert!(db.get_recipient_identity().unwrap().is_none());
    }

    #[test]
    fn recipient_identity_upsert_inserts_then_is_idempotent() {
        let db = OperatorDb::open_in_memory().unwrap();
        let pub1 = [11u8; 32];
        let inserted = db
            .upsert_recipient_identity(&pub1, "daal1abc", "fp1", 1_700_000_000)
            .unwrap();
        assert!(inserted, "first call should insert");

        // Second call with *different* bytes must be a no-op.
        let pub2 = [22u8; 32];
        let inserted2 = db
            .upsert_recipient_identity(&pub2, "daal1xyz", "fp2", 1_700_000_001)
            .unwrap();
        assert!(!inserted2, "second call must report no-insert");

        // Row must still be the *first* row.
        let row = db.get_recipient_identity().unwrap().unwrap();
        assert_eq!(row.pubkey_x25519, pub1.to_vec());
        assert_eq!(row.address_str, "daal1abc");
        assert_eq!(row.fingerprint_hex, "fp1");
        assert_eq!(row.keystore_alias, "recipient_priv_x25519");
        assert_eq!(row.created_at_unix, 1_700_000_000);
    }

    #[test]
    fn recipient_identity_check_constraint_forbids_id_other_than_1() {
        let db = OperatorDb::open_in_memory().unwrap();
        let conn = db.conn.lock().unwrap();
        let err = conn.execute(
            "INSERT INTO recipient_identity
                 (id, pubkey_x25519, keystore_alias, address_str,
                  fingerprint_hex, created_at_unix)
             VALUES (2, ?1, 'a', 'b', 'c', 0)",
            params![vec![0u8; 32]],
        );
        assert!(err.is_err(), "id=2 must violate CHECK(id=1)");
    }
}

#[cfg(test)]
mod moved_path_tests {
    use super::*;

    fn add_sbp(db: &OperatorDb, id: i64, path: &str) {
        db.conn
            .lock()
            .unwrap()
            .execute(
                "INSERT INTO signed_sbps (operator_id, signed_at_unix, sbp_path, sbp_sha256, relay_pack_id, route_count, active)
                 VALUES (?1, 1, ?2, 'h', 'rp', 1, 0)",
                params![id, path],
            )
            .unwrap();
    }

    fn sbp_paths(db: &OperatorDb, id: i64) -> Vec<String> {
        let c = db.conn.lock().unwrap();
        let mut st = c.prepare("SELECT sbp_path FROM signed_sbps WHERE operator_id = ?1").unwrap();
        let v = st.query_map(params![id], |r| r.get(0)).unwrap().map(|r| r.unwrap()).collect();
        v
    }

    #[test]
    fn paths_into_a_moved_staging_dir_are_pointed_at_the_new_one() {
        let t = tempfile::tempdir().unwrap();
        let db = OperatorDb::open_at(t.path().join("wizard.db")).unwrap();
        let id = db
            .insert_pre_provision("{}", "", "", "hetzner", "daal.cloud.0.token", 1)
            .unwrap();
        let new_staging = t.path().join("files").join("daal").join("staging");
        std::fs::create_dir_all(&new_staging).unwrap();
        std::fs::write(new_staging.join("1.sbp"), b"signed").unwrap();
        let old = t.path().join("cache").join("daal").join("staging").join("1.sbp");
        add_sbp(&db, id, &old.to_string_lossy());
        // A path that still exists, and one whose file is nowhere, are left alone.
        let kept = t.path().join("elsewhere.sbp");
        std::fs::write(&kept, b"x").unwrap();
        add_sbp(&db, id, &kept.to_string_lossy());
        let gone = t.path().join("cache").join("daal").join("staging").join("9.sbp");
        add_sbp(&db, id, &gone.to_string_lossy());

        assert_eq!(db.repair_moved_paths(&new_staging).unwrap(), 1);
        assert_eq!(db.repair_moved_paths(&new_staging).unwrap(), 0, "idempotent");
        let paths = sbp_paths(&db, id);
        assert!(paths.contains(&new_staging.join("1.sbp").to_string_lossy().to_string()));
        assert!(paths.contains(&kept.to_string_lossy().to_string()));
        assert!(paths.contains(&gone.to_string_lossy().to_string()));
    }

    /// Lane 2G (design-2G A2): kept addresses are objects in the column
    /// that lists left addresses. Each list is read and written without
    /// touching the other; a legacy list of strings reads as before; any
    /// other element is skipped.
    #[test]
    fn kept_addresses_share_the_column_with_left_addresses() {
        let db = OperatorDb::open_in_memory().unwrap();
        let a = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        // A legacy column: strings only.
        db.set_unreleased_addresses(a, &["198.51.100.1".to_string()]).unwrap();
        assert_eq!(db.unreleased_addresses(a).unwrap(), vec!["198.51.100.1".to_string()]);
        assert!(db.kept_addresses(a).unwrap().is_empty());
        {
            let conn = db.conn.lock().unwrap();
            conn.execute(
                "UPDATE operators SET unreleased_addresses_json = ?2 WHERE id = ?1",
                params![
                    a,
                    r#"["a",{"kept":"not_told","ip":"203.0.113.5","fip_id":"12","at":7},7,{"kept":1},"b"]"#
                ],
            )
            .unwrap();
        }
        assert_eq!(db.unreleased_addresses(a).unwrap(), vec!["a".to_string(), "b".to_string()]);
        let kept = db.kept_addresses(a).unwrap();
        assert_eq!(
            kept,
            vec![KeptAddress { kept: "not_told".into(), ip: "203.0.113.5".into(), fip_id: "12".into(), at: 7, ..Default::default() }]
        );
        // Writing the left list keeps the object.
        db.set_unreleased_addresses(a, &["c".to_string()]).unwrap();
        assert_eq!(db.kept_addresses(a).unwrap(), kept);
        assert_eq!(db.unreleased_addresses(a).unwrap(), vec!["c".to_string()]);
        // Writing the kept list keeps the strings; one entry per id.
        let second = KeptAddress { kept: "release_failed".into(), ip: "203.0.113.5".into(), fip_id: "12".into(), at: 9, ..Default::default() };
        db.add_kept_address(a, second.clone()).unwrap();
        assert_eq!(db.kept_addresses(a).unwrap(), vec![second.clone()]);
        let other = KeptAddress { kept: "leaked_new".into(), ip: "203.0.113.6".into(), fip_id: "13".into(), at: 9, ..Default::default() };
        db.set_kept_addresses(a, &[second.clone(), other.clone()]).unwrap();
        assert_eq!(db.unreleased_addresses(a).unwrap(), vec!["c".to_string()]);
        assert_eq!(db.kept_addresses(a).unwrap().len(), 2);
        // A rebuild turns them into left addresses.
        db.move_kept_to_left(a).unwrap();
        assert!(db.kept_addresses(a).unwrap().is_empty());
        assert_eq!(
            db.unreleased_addresses(a).unwrap(),
            vec!["c".to_string(), "203.0.113.5".to_string(), "203.0.113.6".to_string()]
        );
        // A column that is not an array reads as two empty lists.
        {
            let conn = db.conn.lock().unwrap();
            conn.execute("UPDATE operators SET unreleased_addresses_json = '{}' WHERE id = ?1", params![a])
                .unwrap();
        }
        assert!(db.unreleased_addresses(a).unwrap().is_empty());
        assert!(db.kept_addresses(a).unwrap().is_empty());
    }

    /// R2R-5: every writer of the column keeps every kind of element.
    #[test]
    fn every_writer_keeps_every_kind_of_element() {
        let db = OperatorDb::open_in_memory().unwrap();
        let a = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        let seen = PackSeen { pack_seen: "e".repeat(64), url: "https://p.example.com/x.sbp".into(), at: 5, event_at: 4, doc_sha: "e".repeat(64), word: "yes".into() };
        let gone = RemovedRefresh { removed_refresh: "https://gone.example.com/f.json".into(), at: 9 };
        let k = KeptAddress { kept: "not_told".into(), ip: "203.0.113.5".into(), fip_id: "12".into(), at: 7, note_on: true, ..Default::default() };
        db.set_unreleased_addresses(a, &["198.51.100.1".to_string()]).unwrap();
        db.add_kept_address(a, k.clone()).unwrap();
        db.add_removed_refresh(a, gone.clone()).unwrap();
        db.set_pack_seen(a, &seen).unwrap();
        let all = |db: &OperatorDb| {
            (
                db.unreleased_addresses(a).unwrap(),
                db.kept_addresses(a).unwrap(),
                db.removed_refresh_addresses(a).unwrap(),
                db.pack_seen(a).unwrap(),
            )
        };
        let want = (vec!["198.51.100.1".to_string()], vec![k.clone()], vec![gone.clone()], Some(seen.clone()));
        assert_eq!(all(&db), want);
        db.set_unreleased_addresses(a, &["198.51.100.1".to_string()]).unwrap();
        assert_eq!(all(&db), want, "the left list's writer");
        db.set_kept_addresses(a, &[k.clone()]).unwrap();
        assert_eq!(all(&db), want, "the kept list's writer");
        db.add_removed_refresh(a, gone.clone()).unwrap();
        assert_eq!(all(&db), want, "the removed list's writer");
        db.drop_removed_refresh(a, "https://other.example.com/f.json").unwrap();
        assert_eq!(all(&db), want, "a drop of nothing");
        db.set_pack_seen(a, &seen).unwrap();
        assert_eq!(all(&db), want, "the pack fact's writer");
        db.drop_removed_refresh(a, &gone.removed_refresh).unwrap();
        assert!(db.removed_refresh_addresses(a).unwrap().is_empty());
        assert_eq!(db.pack_seen(a).unwrap(), Some(seen));
        assert_eq!(db.kept_addresses(a).unwrap(), vec![k]);
    }

    /// D-P2: a column from 2f4a550 has no pack fact, which reads as not
    /// seen; a kept entry with no `note_on` reads false.
    #[test]
    fn an_older_column_reads_no_pack_seen() {
        let db = OperatorDb::open_in_memory().unwrap();
        let a = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        db.conn
            .lock()
            .unwrap()
            .execute(
                "UPDATE operators SET unreleased_addresses_json = ?2 WHERE id = ?1",
                params![a, r#"["a",{"kept":"not_told","ip":"203.0.113.5","fip_id":"12","at":7},{"removed_refresh":"https://g.example.com/f.json","at":3}]"#],
            )
            .unwrap();
        assert_eq!(db.pack_seen(a).unwrap(), None);
        assert!(!db.kept_addresses(a).unwrap()[0].note_on);
        // A pack element with fields missing reads as nothing seen.
        db.conn
            .lock()
            .unwrap()
            .execute(
                "UPDATE operators SET unreleased_addresses_json = ?2 WHERE id = ?1",
                params![a, r#"[{"pack_seen":""}]"#],
            )
            .unwrap();
        let p = db.pack_seen(a).unwrap().unwrap();
        assert_eq!((p.pack_seen.as_str(), p.url.as_str(), p.event_at), ("", "", 0));
    }

    /// R2R-3 and R2R-8 (3): the column keeps the eight newest removed
    /// addresses by time, whatever the clock says at the write; the same
    /// address keeps its later time.
    #[test]
    fn the_removed_list_keeps_the_newest_and_never_drops_by_clock() {
        let db = OperatorDb::open_in_memory().unwrap();
        let a = db.insert_pre_provision("{}", "ab", "k1", "hetzner", "t1", 1).unwrap();
        let add = |u: &str, at: i64| {
            db.add_removed_refresh(a, RemovedRefresh { removed_refresh: u.into(), at }).unwrap()
        };
        // An entry far in the past still stays: no clock judges the write.
        add("https://old.example.com/f.json", 1);
        assert_eq!(db.removed_refresh_addresses(a).unwrap().len(), 1);
        for i in 0..9 {
            add(&format!("https://r{i}.example.com/f.json"), 100 + i);
        }
        let list = db.removed_refresh_addresses(a).unwrap();
        assert_eq!(list.len(), OperatorDb::REMOVED_REFRESH_KEPT);
        assert!(list.iter().all(|e| e.at >= 101), "{list:?}");
        // The same address again with an earlier time keeps the later one.
        add("https://r8.example.com/f.json", 2);
        let list = db.removed_refresh_addresses(a).unwrap();
        assert_eq!(list.iter().find(|e| e.removed_refresh.starts_with("https://r8.")).unwrap().at, 108);
    }
}

#[cfg(test)]
mod reopen_after_wipe_tests {
    use super::*;

    fn rows(db: &OperatorDb) -> i64 {
        db.with_conn(|c| {
            c.query_row("SELECT count(*) FROM sqlite_master WHERE name = 'held'", [], |r| r.get(0))
                .unwrap()
        })
    }

    /// WIPE-AFTER-CARD: the wipe deletes the directory under an open
    /// handle; the handle must not go on serving the deleted data.
    #[test]
    fn a_wiped_database_is_reopened_empty_in_place() {
        let t = tempfile::tempdir().unwrap();
        let dir = t.path().join("daal");
        let path = dir.join("wizard.db");
        let db = OperatorDb::open_at(&path).unwrap();
        db.with_conn(|c| {
            c.execute_batch("CREATE TABLE held(x TEXT); INSERT INTO held VALUES ('a server');").unwrap();
        });
        assert_eq!(rows(&db), 1);
        // The engine's wipe: the whole directory goes, the handle stays.
        std::fs::remove_dir_all(&dir).unwrap();
        assert_eq!(rows(&db), 1, "an open handle still reads the deleted file");

        db.reopen_empty_at(&path).unwrap();
        assert_eq!(rows(&db), 0, "nothing of the wiped database is served");
        assert!(path.is_file(), "a fresh database is on disk");
        // Migrated and usable: it answers as a new database does.
        let fresh = OperatorDb::open_in_memory().unwrap();
        assert_eq!(db.list_all_keystore_aliases().unwrap(), fresh.list_all_keystore_aliases().unwrap());
        // A database that is still there is replaced too.
        db.with_conn(|c| c.execute_batch("CREATE TABLE held(x TEXT);").unwrap());
        db.reopen_empty_at(&path).unwrap();
        assert_eq!(rows(&db), 0);
    }
    /// The files this process has open under `dir` (Linux: /proc/self/fd).
    #[cfg(target_os = "linux")]
    fn open_files_under(dir: &std::path::Path) -> Vec<std::path::PathBuf> {
        std::fs::read_dir("/proc/self/fd")
            .unwrap()
            .flatten()
            .filter_map(|e| std::fs::read_link(e.path()).ok())
            .filter(|p| p.starts_with(dir))
            .collect()
    }

    /// A panic wipe lets go of the database before the state directory is
    /// removed (Windows cannot delete an open file). Linux would delete it
    /// anyway, so the test counts the open handles instead.
    #[cfg(target_os = "linux")]
    #[test]
    fn a_wipe_lets_go_of_the_database_files() {
        let t = tempfile::tempdir().unwrap();
        let dir = t.path().join("daal");
        let path = dir.join("wizard.db");
        let db = OperatorDb::open_at(&path).unwrap();
        db.with_conn(|c| {
            c.execute_batch("CREATE TABLE held(x TEXT); INSERT INTO held VALUES ('a server');").unwrap();
        });
        assert!(!open_files_under(&dir).is_empty(), "the database is open before the wipe");

        db.release_for_wipe().unwrap();
        assert_eq!(open_files_under(&dir), Vec::<std::path::PathBuf>::new(), "a file under the state is still open");
        // It still answers, as an empty database does, and nothing of it
        // reaches the disk.
        assert_eq!(rows(&db), 0);
        let fresh = OperatorDb::open_in_memory().unwrap();
        assert_eq!(db.list_all_keystore_aliases().unwrap(), fresh.list_all_keystore_aliases().unwrap());
        std::fs::remove_dir_all(&dir).unwrap();
        db.with_conn(|c| c.execute_batch("CREATE TABLE held(x TEXT);").unwrap());
        assert!(!dir.exists(), "a write after the release reached the disk");
        // The restart after the wipe opens the file again.
        db.reopen_empty_at(&path).unwrap();
        assert!(path.is_file());
        assert!(!open_files_under(&dir).is_empty());
    }

    /// Windows: with the database open the state directory cannot be
    /// removed; after the release it can (the bug the Windows VM found).
    #[cfg(windows)]
    #[test]
    fn a_wipe_can_remove_the_state_once_the_database_is_let_go() {
        let t = tempfile::tempdir().unwrap();
        let dir = t.path().join("daal");
        let path = dir.join("wizard.db");
        let db = OperatorDb::open_at(&path).unwrap();
        db.with_conn(|c| {
            c.execute_batch("CREATE TABLE held(x TEXT); INSERT INTO held VALUES ('a server');").unwrap();
        });
        assert!(std::fs::remove_dir_all(&dir).is_err(), "Windows deleted a database SQLite holds open");
        db.release_for_wipe().unwrap();
        std::fs::remove_dir_all(&dir).unwrap();
        assert!(!dir.exists());
    }
}
