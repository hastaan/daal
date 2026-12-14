//! Every server on the hosting accounts this phone holds a key for, and
//! where each one stands from here (specs/server-visibility-v1.md §3,
//! §5.2): the Servers page, and the wizard's "Use a server I already
//! own" list.
//!
//! FACTS COME FROM GO, POLICY FROM HERE. `account-audit --with-servers`
//! lists every server with its price, labels and which supplied record
//! claims it. Whether a server is "on this phone" is decided here, from
//! this phone's own rows and setup journals first (S2: record id,
//! journal id, address, then Go's relay-label claim). A wrong "on this
//! phone" only ever blocks.
//!
//! READ-ONLY. Nothing in this module deletes or changes anything. The
//! `can_delete` / `can_pick` flags are what the screens may offer; every
//! destructive command decides again at press time from fresh reads
//! (S1) and never trusts a list the UI rendered.
//!
//! Secrets: tokens are read from custody, grouped by a hash that never
//! leaves this process, and handed to the helper only through the
//! bridge's 0600 tempfile. Nothing returned here contains one.

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::str::FromStr;

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use zeroize::Zeroizing;

use crate::cli_bridge::{
    verb_unknown, AccountAuditReport, AccountDeleteServerArgs, BridgeError, ExistingServer,
    ListedLeftoverRow, ListedServerRow, PricePartsRow,
};
use crate::commands::{
    coded, custody_get_string, Result, WizardCtx, WizardError, E_BUSY, E_DEPLOY_TOO_OLD,
    E_INVALID, E_LEGACY_PIN_REQUIRED, E_ON_THIS_PHONE, E_SECRET_MISSING, E_SETUP_RUNNING,
    E_STALE, E_UNSUPPORTED,
};
use crate::operator_db::{DbError, OperatorRow};
use crate::provision_journal;
use crate::setup_recovery::{
    account_items, classify_failure, mark_addon_items, records_for_provider, AccountItem,
    CleanupOutcome, StagedRecords,
};

/// The account key came from the Accounts page.
pub const SOURCE_ACCOUNTS_PAGE: &str = "accounts_page";
/// The account key is only a relay's own copy.
pub const SOURCE_RELAY: &str = "relay";

/// Places a server can have (§3.2).
pub const PLACE_THIS_SETUP: &str = "this_setup";
pub const PLACE_HERE: &str = "here";
pub const PLACE_HERE_SETUP: &str = "here_setup";
pub const PLACE_HERE_SPARE: &str = "here_spare";
pub const PLACE_SPARE: &str = "spare";
pub const PLACE_DELETING: &str = "deleting";
pub const PLACE_DAAL_ELSEWHERE: &str = "daal_elsewhere";
pub const PLACE_NOT_DAAL: &str = "not_daal";
pub const PLACE_UNKNOWN: &str = "unknown";

/// The places that count as "not on this phone" for the reminder and
/// the totals. `unknown` is not among them: with an old helper the
/// reminder is suppressed anyway.
pub fn is_not_here(place: &str) -> bool {
    matches!(place, PLACE_DAAL_ELSEWHERE | PLACE_NOT_DAAL | PLACE_SPARE)
}

/// Hosting companies whose helper adapter can list every server.
pub fn can_list(provider: &str) -> bool {
    matches!(provider, "hetzner" | "vultr")
}

// --------------------------------------------------------------------
// Types the screens read (mirrored in wizardCommands.ts)
// --------------------------------------------------------------------

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ServersOverview {
    pub accounts: Vec<ServersAccount>,
    pub checked_at_unix: i64,
    /// sha256 hex of the sorted `"{provider}:{id}"` of every server not
    /// on this phone; "" when any account is incomplete, errored or has
    /// an old helper (nothing then may feed the reminder).
    pub not_here_sig: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ServersAccount {
    pub account_key: String,
    /// Which key read this account (a short one-way tag of the token).
    /// A delete sends it back: a key replaced since the page was read
    /// is `E_STALE`, never a server another project does not see called
    /// "already gone".
    pub key_id: String,
    pub provider: String,
    /// `accounts_page` | `relay`.
    pub source: String,
    pub relay_ids: Vec<i64>,
    /// `""` | `offline` | `token_rejected` | `cannot_list` | `failed`.
    pub error_code: String,
    /// Raw reason, for Details only.
    pub error_detail: String,
    /// The server list was read in full and nothing failed.
    pub complete: bool,
    /// False: an old helper; servers come from `list-servers`, without
    /// prices, and nothing is deletable.
    pub servers_listed: bool,
    pub leftovers_complete: bool,
    pub pricing_complete: bool,
    /// `EUR` | `USD`.
    pub currency: String,
    /// A setup or a relay change is running on this provider: nothing
    /// is deletable until it ends.
    pub busy: bool,
    pub servers: Vec<ServerRow>,
    pub leftovers: Vec<LeftoverRow>,
    /// Daal's free leftovers (one-shot keys, firewalls), as the account
    /// check judged them; `can_delete` by its rules.
    pub free_leftovers: Vec<AccountItem>,
    pub totals: Totals,
    /// Raw notes, for Details only.
    pub details: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ServerRow {
    pub id: String,
    pub name: String,
    pub status: String,
    pub server_type: String,
    pub location: String,
    pub public_ip: String,
    pub public_ipv6: String,
    pub created_unix: i64,
    /// `this_setup` | `here` | `here_setup` | `here_spare` | `spare` |
    /// `deleting` | `daal_elsewhere` | `not_daal` | `unknown`.
    pub place: String,
    pub relay_id: Option<i64>,
    /// The relay's nickname, or "" (the UI applies its own fallback).
    pub relay_name: String,
    /// `""` | `id` | `journal` | `address` | `relay`.
    pub match_by: String,
    pub monthly_cents: Option<i64>,
    pub saves_cents: Option<i64>,
    pub price_known: bool,
    pub price_parts: PricePartsRow,
    pub delete_protected: bool,
    pub can_delete: bool,
    pub can_pick: bool,
    /// Only for `here`: `""` (Start fresh allowed) | `address` |
    /// `extras` | `status`.
    pub fresh_blocked: String,
    pub floating_ip_ids: Vec<String>,
    pub volume_ids: Vec<String>,
    /// Deleting the server would leave its primary IPv4 billing.
    pub primary_ip_left_risk: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct LeftoverRow {
    pub kind: String,
    pub id: String,
    pub name: String,
    pub location: String,
    pub address: String,
    pub size_gb: i64,
    pub created_unix: i64,
    /// `here` | `daal_elsewhere` | `not_daal`.
    pub place: String,
    /// A relay's standby address: already in that relay's cost, so
    /// never a leftover cost line. Still shown.
    pub addon: bool,
    pub monthly_cents: Option<i64>,
    pub price_known: bool,
    /// Only a Daal-proven orphan floating IP the account check marks
    /// deletable (through `account_cleanup`).
    pub can_delete: bool,
    /// The `AccountItem.kind` to hand `account_cleanup` when `can_delete`.
    pub item_kind: String,
}

/// Per account; the UI adds them up per currency across accounts.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct Totals {
    pub currency: String,
    pub all_cents: i64,
    /// Servers and leftovers whose price is unknown, or known only in part.
    pub all_unknown: u32,
    pub not_here_cents: i64,
    pub not_here_count: u32,
    pub not_here_unknown: u32,
}

/// `wizard_list_existing_servers`: the wizard's "Use a server I already
/// own" list for one draft relay.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ExistingServers {
    /// The hosting company can build a relay on a server it already has.
    pub reuse_supported: bool,
    pub complete: bool,
    /// The currency of the prices (`EUR` | `USD`).
    pub currency: String,
    pub servers: Vec<ServerRow>,
}

// --------------------------------------------------------------------
// Accounts
// --------------------------------------------------------------------

/// One hosting account this phone holds a key for. No `Debug`: the
/// token must never reach a log line.
pub struct AccountToken {
    /// `"{provider}:acct"` when the Accounts-page key opens it, else
    /// `"{provider}:r{lowest relay id}"`.
    pub account_key: String,
    pub provider: String,
    /// `accounts_page` | `relay`.
    pub source: String,
    /// Every live relay whose own key opens this account; may be empty.
    pub relay_ids: Vec<i64>,
    pub(crate) token: Zeroizing<String>,
}

/// The hosting company of a row: the column, else the record's.
pub(crate) fn row_provider(row: &OperatorRow) -> String {
    let p = row.cloud_provider.trim().to_ascii_lowercase();
    if !p.is_empty() {
        return p;
    }
    serde_json::from_str::<serde_json::Value>(&row.operator_record_json)
        .ok()
        .and_then(|v| v.get("provider").and_then(|x| x.as_str()).map(str::to_ascii_lowercase))
        .unwrap_or_default()
}

/// A key from custody, or `None` when there is none to read. A locked
/// custody (or any other custody failure) is the caller's error.
fn read_token(ctx: &WizardCtx, alias: &str) -> Result<Option<Zeroizing<String>>> {
    match custody_get_string(ctx, alias) {
        Ok(t) if t.trim().is_empty() => Ok(None),
        Ok(t) => Ok(Some(t)),
        Err(e) => {
            let s = e.to_string();
            if s.starts_with(E_SECRET_MISSING) || s.starts_with(E_LEGACY_PIN_REQUIRED) {
                Ok(None)
            } else {
                Err(e)
            }
        }
    }
}

/// Every hosting account this phone holds a key for: the Accounts-page
/// key of each company, plus every live relay's own key, grouped by
/// `(provider, sha256(token))`. The hash is only a grouping key.
///
/// A locked custody fails the whole call (`E_CUSTODY_LOCKED`): a list of
/// accounts missing the locked ones must never read as complete.
pub fn gather_accounts(ctx: &WizardCtx) -> Result<Vec<AccountToken>> {
    struct Group {
        provider: String,
        token: Zeroizing<String>,
        page: bool,
        relay_ids: Vec<i64>,
    }
    let mut groups: BTreeMap<(String, String), Group> = BTreeMap::new();
    let mut add = |provider: &str, token: Zeroizing<String>, page: bool, relay: Option<i64>| {
        let digest = hex::encode(Sha256::digest(token.trim().as_bytes()));
        let g = groups.entry((provider.to_string(), digest)).or_insert_with(|| Group {
            provider: provider.to_string(),
            token,
            page: false,
            relay_ids: Vec::new(),
        });
        g.page |= page;
        if let Some(id) = relay {
            g.relay_ids.push(id);
        }
    };
    for (p, _) in crate::hosting_account::PROVIDERS {
        if let Some(t) = read_token(ctx, &crate::hosting_account::account_alias(p))? {
            add(p, t, true, None);
        }
    }
    for row in ctx.db.list()? {
        if row.status == "decommissioned" || row.cloud_token_keystore_alias.is_empty() {
            continue;
        }
        let provider = row_provider(&row);
        if provider.is_empty() {
            continue;
        }
        if let Some(t) = read_token(ctx, &row.cloud_token_keystore_alias)? {
            add(&provider, t, false, Some(row.id));
        }
    }
    let mut out: Vec<AccountToken> = groups
        .into_values()
        .map(|mut g| {
            g.relay_ids.sort_unstable();
            g.relay_ids.dedup();
            let (account_key, source) = if g.page {
                (format!("{}:acct", g.provider), SOURCE_ACCOUNTS_PAGE)
            } else {
                (format!("{}:r{}", g.provider, g.relay_ids[0]), SOURCE_RELAY)
            };
            AccountToken {
                account_key,
                provider: g.provider,
                source: source.into(),
                relay_ids: g.relay_ids,
                token: g.token,
            }
        })
        .collect();
    out.sort_by(|a, b| a.account_key.cmp(&b.account_key));
    Ok(out)
}

/// A short one-way tag of a hosting key: which key read an account.
pub(crate) fn key_id(token: &str) -> String {
    let mut h = Sha256::new();
    h.update(b"daal-servers-key\0");
    h.update(token.trim().as_bytes());
    hex::encode(h.finalize())[..16].to_string()
}

/// An account key made safe for a staging file name.
pub(crate) fn key_tag(account_key: &str) -> String {
    account_key
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() { c } else { '-' })
        .collect()
}

// --------------------------------------------------------------------
// What this phone holds
// --------------------------------------------------------------------

/// This phone's own claims on one provider's servers and addresses,
/// built fresh on every call (§3.1).
#[derive(Debug, Clone, Default, PartialEq)]
pub struct LocalClaims {
    /// A record's `server_id` -> its row.
    pub by_record_id: HashMap<String, i64>,
    /// A setup journal's servers (every origin) and the id its last run
    /// was asked to build on -> its row.
    pub by_journal_id: HashMap<String, i64>,
    /// A record's `public_ip` and `server_ipv4` -> its row.
    pub by_ip: HashMap<String, i64>,
    /// The same, only for records that name no `server_id`. Only these
    /// claim a server that carries no Daal mark (§3.2 rule 5): a record
    /// that names its own server and a plain server at its old address
    /// is an address the hosting company recycled.
    pub by_ip_unnamed: HashMap<String, i64>,
    /// A row's derived relay name (`derived_server_name` of its record),
    /// for the rows whose record has one. A Daal mark lets a record's
    /// address claim a server only when it names this relay (§3.2
    /// rule 5).
    pub relay_of_row: HashMap<i64, String>,
    /// Floating IPs a record or an add-on names.
    pub fips_here: HashSet<String>,
    /// Some row's setup journal is held by a running helper.
    pub journal_locked: bool,
    /// The rows whose journal is held.
    pub locked_rows: HashSet<i64>,
    /// The draft's own journal ids (only with a draft).
    pub draft_ids: HashSet<String>,
    /// Addresses the journals recorded for their servers.
    pub journal_ips: BTreeSet<String>,
    /// The rows considered (not the draft).
    pub row_ids: Vec<i64>,
}

fn str_at<'a>(v: &'a serde_json::Value, path: &[&str]) -> &'a str {
    let mut cur = v;
    for k in path {
        match cur.get(k) {
            Some(x) => cur = x,
            None => return "",
        }
    }
    cur.as_str().map(str::trim).unwrap_or("")
}

/// The ids a journal holds: its live servers and the server its last
/// run was asked to build on.
fn journal_ids(j: &provision_journal::JournalSummary) -> Vec<String> {
    let mut ids: Vec<String> = j
        .servers
        .iter()
        .map(|s| s.id.trim().to_string())
        .filter(|s| !s.is_empty())
        .collect();
    if let Some(b) = &j.last_begin {
        let e = b.existing_server_id.trim();
        if !e.is_empty() {
            ids.push(e.to_string());
        }
    }
    ids
}

/// §3.1: every live row on `provider` (not decommissioned), except the
/// draft, which contributes only `draft_ids`.
pub fn local_claims(ctx: &WizardCtx, provider: &str, draft_op: Option<i64>) -> Result<LocalClaims> {
    let mut c = LocalClaims::default();
    let mut rows = ctx.db.list()?;
    rows.sort_by_key(|r| r.id);
    for row in rows {
        if row.status == "decommissioned" {
            continue;
        }
        if Some(row.id) == draft_op {
            if let Some(j) = provision_journal::read(&ctx.journal_dir, row.id) {
                c.draft_ids.extend(journal_ids(&j));
            }
            continue;
        }
        if !row_provider(&row).eq_ignore_ascii_case(provider) {
            continue;
        }
        c.row_ids.push(row.id);
        let rec: serde_json::Value =
            serde_json::from_str(&row.operator_record_json).unwrap_or(serde_json::Value::Null);
        let sid = str_at(&rec, &["server_id"]);
        if !sid.is_empty() {
            c.by_record_id.entry(sid.to_string()).or_insert(row.id);
        }
        let relay = derived_server_name(&rec);
        if !relay.is_empty() {
            c.relay_of_row.insert(row.id, relay);
        }
        for k in ["public_ip", "server_ipv4"] {
            let ip = str_at(&rec, &[k]);
            if !ip.is_empty() {
                c.by_ip.entry(ip.to_string()).or_insert(row.id);
                if sid.is_empty() {
                    c.by_ip_unnamed.entry(ip.to_string()).or_insert(row.id);
                }
            }
        }
        for path in [&["floating_ip_id"][..], &["standby", "floating_ip_id"][..]] {
            let f = str_at(&rec, path);
            if !f.is_empty() {
                c.fips_here.insert(f.to_string());
            }
        }
        if let Some(j) = provision_journal::read(&ctx.journal_dir, row.id) {
            for id in journal_ids(&j) {
                c.by_journal_id.entry(id).or_insert(row.id);
            }
            for s in &j.servers {
                if !s.public_ip.trim().is_empty() {
                    c.journal_ips.insert(s.public_ip.trim().to_string());
                }
            }
        }
        if provision_journal::is_locked(&provision_journal::journal_path(&ctx.journal_dir, row.id)) {
            c.journal_locked = true;
            c.locked_rows.insert(row.id);
        }
        for a in crate::addons::list(ctx, row.id)? {
            if let Some(f) = a.provider_ids.get("floating_ip_id").map(|s| s.trim()) {
                if !f.is_empty() {
                    c.fips_here.insert(f.to_string());
                }
            }
        }
    }
    Ok(c)
}

/// What `classify` needs to know about a row.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct RowFacts {
    pub status: String,
    pub nickname: String,
    /// The record's `server_id` ("" when it names none).
    pub record_server_id: String,
    /// [`crate::commands::relay_has_extras`]; only read for `here`.
    pub has_extras: bool,
}

pub type RowsById = HashMap<i64, RowFacts>;

/// Facts for every live row (not decommissioned). Extras are read only
/// for provisioned rows on `provider`: they decide Start fresh.
pub(crate) fn rows_by_id(ctx: &WizardCtx, rows: &[OperatorRow], provider: &str) -> Result<RowsById> {
    let mut out = RowsById::new();
    for row in rows {
        if row.status == "decommissioned" {
            continue;
        }
        let rec: serde_json::Value =
            serde_json::from_str(&row.operator_record_json).unwrap_or(serde_json::Value::Null);
        let has_extras = row.status == "provisioned"
            && row_provider(row).eq_ignore_ascii_case(provider)
            && crate::commands::relay_has_extras(ctx, row.id)?;
        out.insert(
            row.id,
            RowFacts {
                status: row.status.clone(),
                nickname: row.nickname.clone(),
                record_server_id: str_at(&rec, &["server_id"]).to_string(),
                has_extras,
            },
        );
    }
    Ok(out)
}

/// A relay change or a setup is running on one of these rows.
pub(crate) fn rows_busy(ctx: &WizardCtx, claims: &LocalClaims) -> bool {
    claims.journal_locked
        || claims
            .row_ids
            .iter()
            .any(|r| crate::relay_lock::held_by_other(ctx, *r))
}

// --------------------------------------------------------------------
// Classification (pure)
// --------------------------------------------------------------------

pub(crate) fn unix_of(rfc3339: &str) -> i64 {
    time::OffsetDateTime::parse(rfc3339.trim(), &time::format_description::well_known::Rfc3339)
        .map(|t| t.unix_timestamp())
        .unwrap_or(0)
}

/// A server from an old helper's `list-servers`: no labels, no prices.
pub(crate) fn listed_from_existing(s: ExistingServer) -> ListedServerRow {
    ListedServerRow {
        id: s.id,
        name: s.name,
        status: s.status,
        server_type: s.server_type,
        location: s.region,
        public_ip: s.public_ip,
        public_ipv6: s.public_ipv6,
        ..Default::default()
    }
}

impl LocalClaims {
    /// Row `r`'s derived relay name, "" when its record has none.
    pub(crate) fn relay_of(&self, r: i64) -> &str {
        self.relay_of_row.get(&r).map_or("", String::as_str)
    }

    /// The row that claims a server by its address `ip` when all that
    /// is known of the server is its name (`list-servers` gives no
    /// labels and no `ipv4_kept`): a record that names no server, or
    /// any record when the name is that record's relay's derived name
    /// (or the record has no relay to compare), or when `ip` is an
    /// address this phone keeps (`held`). §3.2 rule 5, as far as a name
    /// shows it.
    pub(crate) fn address_claim_by_name(
        &self,
        provider: &str,
        ip: &str,
        name: &str,
        held: &HashSet<String>,
    ) -> Option<i64> {
        if ip.is_empty() {
            return None;
        }
        let derived = looks_like_derived_name(provider, name);
        self.by_ip
            .get(ip)
            .copied()
            .filter(|&r| {
                held.contains(ip) || (derived && (self.relay_of(r).is_empty() || self.relay_of(r) == name))
            })
            .or_else(|| self.by_ip_unnamed.get(ip).copied())
    }
}

/// Whether a record that names ANOTHER server, with derived relay name
/// `relay` ("" when it has none), may still claim `s` by address (§3.2
/// rule 5): `s`'s IPv4 was kept on the account from before it, or `s`
/// carries a Daal mark (both ownership labels, a `daal-uses` label, a
/// Daal-derived name) that does not name another relay. With `relay`
/// known, the effective relay label (`daal-uses`, else `daal-relay`)
/// must be `relay`, or with no label the name must be. A server marked
/// for another relay (built from another device on the same account) is
/// that relay's, even at this record's old address. Otherwise the
/// address is one the hosting company handed on from a deleted server,
/// and says nothing about whose `s` is. The helper's claim applies the
/// same rule (`ListedServer.AddressMayClaimFor`).
pub(crate) fn address_may_claim_for(s: &ListedServerRow, relay: &str) -> bool {
    if s.ipv4_kept {
        return true;
    }
    let uses = s.daal_uses.trim();
    if !s.daal_marked && uses.is_empty() && !s.derived_name {
        return false;
    }
    if relay.is_empty() {
        return true;
    }
    let named = if uses.is_empty() { s.daal_relay.trim() } else { uses };
    if !named.is_empty() {
        return named == relay;
    }
    if s.derived_name {
        return s.name.trim() == relay;
    }
    true
}

/// The name has the shape Daal gives a relay's server on `provider`
/// (`daal-<region>-<16 hex>`), like the helper's checks: Hetzner's
/// `looksLikeDerivedRelayName` (any region), Vultr's
/// `looksLikeDerivedRelayLabel` (exactly three dash-separated parts).
pub(crate) fn looks_like_derived_name(provider: &str, name: &str) -> bool {
    if !name.starts_with("daal-") {
        return false;
    }
    if provider.eq_ignore_ascii_case("vultr") {
        let parts: Vec<&str> = name.split('-').collect();
        if parts.len() != 3 || parts[1].is_empty() {
            return false;
        }
    }
    let suffix = name.rsplit_once('-').map_or("", |(_, s)| s);
    suffix.len() == 16 && suffix.chars().all(|c| matches!(c, '0'..='9' | 'a'..='f'))
}

/// §3.2, first match wins. Pure: every fact it needs is passed in.
///
/// With `report.servers_listed == false` (an old helper, servers from
/// `list-servers`) only rules 0-5 apply; anything else is `unknown`.
pub fn classify(
    report: &AccountAuditReport,
    claims: &LocalClaims,
    index_to_row: &[i64],
    rows: &RowsById,
    draft_op: Option<i64>,
    busy: bool,
) -> Vec<ServerRow> {
    let listed = report.servers_listed;
    let complete = report.server_list_complete && listed;
    let vultr = report.provider.eq_ignore_ascii_case("vultr");
    let status = |r: i64| rows.get(&r).map(|f| f.status.as_str()).unwrap_or("");
    let pre = |r: i64| status(r) == "pre-provision";
    let on_account: HashSet<&str> = report.servers.iter().map(|s| s.id.trim()).collect();
    report
        .servers
        .iter()
        .map(|s| {
            let id = s.id.trim();
            let ip = s.public_ip.trim();
            let by_ip = if ip.is_empty() {
                None
            } else if !listed {
                // An old helper gives no marks: the address still claims.
                claims.by_ip.get(ip).copied()
            } else {
                // The helper's `AddressClaim`: the first record at the
                // address when the server may be its, else a record
                // there that names no server.
                claims
                    .by_ip
                    .get(ip)
                    .copied()
                    .filter(|&r| address_may_claim_for(s, claims.relay_of(r)))
                    .or_else(|| claims.by_ip_unnamed.get(ip).copied())
            };
            // A Go claim, mapped back to a live row through the
            // `--record-file` order.
            let go_claim = s.claim.as_ref().and_then(|c| {
                let r = *index_to_row.get(c.record_index)?;
                (Some(r) == draft_op || rows.contains_key(&r)).then_some((c.by.as_str(), r))
            });
            let (place, relay, match_by): (&str, Option<i64>, &str) =
                if draft_op.is_some() && claims.draft_ids.contains(id) {
                    (PLACE_THIS_SETUP, draft_op, "journal")
                } else if let Some(&r) = claims.by_record_id.get(id) {
                    (if pre(r) { PLACE_HERE_SETUP } else { PLACE_HERE }, Some(r), "id")
                } else if let Some(&r) = claims.by_journal_id.get(id) {
                    let setup = pre(r) || claims.locked_rows.contains(&r);
                    (if setup { PLACE_HERE_SETUP } else { PLACE_HERE_SPARE }, Some(r), "journal")
                } else if let Some(r) = by_ip {
                    (if pre(r) { PLACE_HERE_SETUP } else { PLACE_HERE }, Some(r), "address")
                } else if !listed {
                    (PLACE_UNKNOWN, None, "")
                } else if let Some((by, r)) = go_claim {
                    if Some(r) == draft_op {
                        // A server under the draft's own derived name: an
                        // earlier run of this setup the journal lost.
                        (PLACE_THIS_SETUP, Some(r), "relay")
                    } else if by == "relay" {
                        let rec_sid = rows.get(&r).map_or("", |f| f.record_server_id.trim());
                        if pre(r) || rec_sid.is_empty() {
                            (PLACE_HERE_SETUP, Some(r), "relay")
                        } else if !on_account.contains(rec_sid) {
                            // The record's own server is gone from the
                            // account: this one is most likely the
                            // relay's only server now (built again on
                            // another device, or replaced at the
                            // hosting company). Never a "second server".
                            (PLACE_HERE, Some(r), "relay")
                        } else {
                            (PLACE_SPARE, Some(r), "relay")
                        }
                    } else {
                        // A claim by id or address the local maps did not
                        // make (they read the same records): blocks.
                        (if pre(r) { PLACE_HERE_SETUP } else { PLACE_HERE_SPARE }, Some(r), by)
                    }
                } else if s.status == "deleting" {
                    (PLACE_DELETING, None, "")
                } else if s.daal_marked || !s.daal_uses.is_empty() || s.derived_name {
                    (PLACE_DAAL_ELSEWHERE, None, "")
                } else {
                    (PLACE_NOT_DAAL, None, "")
                };
            let mut can_delete = matches!(place, PLACE_SPARE | PLACE_DAAL_ELSEWHERE | PLACE_NOT_DAAL);
            let mut can_pick = matches!(
                place,
                PLACE_THIS_SETUP
                    | PLACE_HERE
                    | PLACE_SPARE
                    | PLACE_DAAL_ELSEWHERE
                    | PLACE_NOT_DAAL
                    | PLACE_UNKNOWN
            );
            if s.delete_protected || !complete || busy {
                can_delete = false;
            }
            if s.rebuild_protected || vultr {
                can_pick = false;
            }
            let fresh_blocked = if place != PLACE_HERE {
                ""
            } else if match_by == "address" || match_by == "relay" {
                // Not provably the record's server: open the relay first.
                "address"
            } else if relay.map(status) != Some("provisioned") {
                "status"
            } else if relay.and_then(|r| rows.get(&r)).is_some_and(|f| f.has_extras) {
                "extras"
            } else {
                ""
            };
            ServerRow {
                id: s.id.clone(),
                name: s.name.clone(),
                status: s.status.clone(),
                server_type: s.server_type.clone(),
                location: s.location.clone(),
                public_ip: s.public_ip.clone(),
                public_ipv6: s.public_ipv6.clone(),
                created_unix: unix_of(&s.created),
                place: place.into(),
                relay_id: relay,
                relay_name: relay
                    .and_then(|r| rows.get(&r))
                    .map(|f| f.nickname.clone())
                    .unwrap_or_default(),
                match_by: match_by.into(),
                monthly_cents: s.monthly_cents,
                saves_cents: s.saves_cents,
                price_known: s.price_known,
                price_parts: s.price_parts.clone(),
                delete_protected: s.delete_protected,
                can_delete,
                can_pick,
                fresh_blocked: fresh_blocked.into(),
                floating_ip_ids: s.floating_ip_ids.clone(),
                volume_ids: s.volume_ids.clone(),
                primary_ip_left_risk: !s.primary_ipv4_id.trim().is_empty()
                    && !s.primary_ipv4_auto_delete,
            }
        })
        .collect()
}

/// The paid things attached to nothing, placed. Never deletable here;
/// a Daal-proven orphan floating IP is marked afterwards from the
/// account check.
pub fn classify_leftovers(leftovers: &[ListedLeftoverRow], claims: &LocalClaims) -> Vec<LeftoverRow> {
    leftovers
        .iter()
        .map(|l| {
            let here = claims.fips_here.contains(l.id.trim())
                || (!l.address.trim().is_empty() && claims.by_ip.contains_key(l.address.trim()));
            let place = if here {
                PLACE_HERE
            } else if l.daal_marked {
                PLACE_DAAL_ELSEWHERE
            } else {
                PLACE_NOT_DAAL
            };
            LeftoverRow {
                kind: l.kind.clone(),
                id: l.id.clone(),
                name: l.name.clone(),
                location: l.location.clone(),
                address: l.address.clone(),
                size_gb: l.size_gb,
                created_unix: unix_of(&l.created),
                place: place.into(),
                addon: false,
                monthly_cents: l.monthly_cents,
                price_known: l.price_known,
                can_delete: false,
                item_kind: String::new(),
            }
        })
        .collect()
}

/// Per account (§5.2 Totals). Addon leftovers are a relay's cost
/// already. A price that is unknown, or known only in part, counts in
/// `*_unknown`; its known part is still added.
pub fn totals(currency: &str, servers: &[ServerRow], leftovers: &[LeftoverRow]) -> Totals {
    let mut t = Totals {
        currency: currency.into(),
        ..Default::default()
    };
    let mut add = |cents: Option<i64>, known: bool, not_here: bool| {
        t.all_cents += cents.unwrap_or(0);
        let unknown = cents.is_none() || !known;
        if unknown {
            t.all_unknown += 1;
        }
        if not_here {
            t.not_here_count += 1;
            t.not_here_cents += cents.unwrap_or(0);
            if unknown {
                t.not_here_unknown += 1;
            }
        }
    };
    for s in servers {
        add(s.monthly_cents, s.price_known, is_not_here(&s.place));
    }
    for l in leftovers.iter().filter(|l| !l.addon) {
        add(l.monthly_cents, l.price_known, false);
    }
    t
}

/// A hosting company Daal cannot list servers for (`cannot_list`) is a
/// fixed state, not a partial read: it neither feeds nor blocks the
/// reminder, as it adds nothing to the totals.
fn counts_for_reminder(a: &ServersAccount) -> bool {
    a.error_code != "cannot_list"
}

/// sha256 hex of the sorted `"{provider}:{id}"` of every server not on
/// this phone, or "" when any account is incomplete, errored or has an
/// old helper, or there is no account.
pub fn not_here_sig(accounts: &[ServersAccount]) -> String {
    let counted: Vec<&ServersAccount> = accounts.iter().filter(|a| counts_for_reminder(a)).collect();
    if counted.is_empty()
        || counted
            .iter()
            .any(|a| !(a.complete && a.servers_listed && a.error_code.is_empty()))
    {
        return String::new();
    }
    let ids: BTreeSet<String> = accounts
        .iter()
        .flat_map(|a| {
            a.servers
                .iter()
                .filter(|s| is_not_here(&s.place))
                .map(move |s| format!("{}:{}", a.provider, s.id.trim()))
        })
        .collect();
    let joined = ids.into_iter().collect::<Vec<_>>().join("\n");
    hex::encode(Sha256::digest(joined.as_bytes()))
}

// --------------------------------------------------------------------
// Reading the accounts
// --------------------------------------------------------------------

/// The error words of a failed read.
fn failure_code(e: &BridgeError) -> &'static str {
    match classify_failure(e) {
        "offline" => "offline",
        "token_rejected" => "token_rejected",
        "unsupported_provider" => "cannot_list",
        _ => "failed",
    }
}

fn default_currency(provider: &str) -> &'static str {
    if provider == "vultr" {
        "USD"
    } else {
        "EUR"
    }
}

/// Nothing on this account may be deleted from the page.
fn block_deletes(a: &mut ServersAccount) {
    a.servers.iter_mut().for_each(|s| s.can_delete = false);
    a.leftovers.iter_mut().for_each(|l| l.can_delete = false);
    a.free_leftovers.iter_mut().for_each(|i| i.can_delete = false);
}

/// One account, read and placed. Errors of the read go into the row;
/// only local failures (database, staging) are `Err`.
fn read_account(ctx: &WizardCtx, rows: &[OperatorRow], acc: &AccountToken) -> Result<ServersAccount> {
    let provider = acc.provider.as_str();
    let mut out = ServersAccount {
        account_key: acc.account_key.clone(),
        key_id: key_id(acc.token.as_str()),
        provider: provider.into(),
        source: acc.source.clone(),
        relay_ids: acc.relay_ids.clone(),
        currency: default_currency(provider).into(),
        ..Default::default()
    };
    if !can_list(provider) {
        out.error_code = "cannot_list".into();
        return Ok(out);
    }
    let claims = local_claims(ctx, provider, None)?;
    let facts = rows_by_id(ctx, rows, provider)?;
    out.busy = rows_busy(ctx, &claims);
    let (bodies, index_to_row) = records_for_provider(ctx, rows, provider);
    let staged = StagedRecords::stage(ctx, &format!("servers-{}", key_tag(&acc.account_key)), &bodies)?;
    let res = ctx.cli.run_account_audit(provider, acc.token.as_str(), &staged.paths, true);
    drop(staged);
    let mut report = match res {
        Ok(r) => r,
        Err(e) => {
            out.error_code = failure_code(&e).into();
            out.error_detail = e.to_string();
            return Ok(out);
        }
    };
    if !report.servers_listed {
        // An old helper: the names from `list-servers`, no prices, no
        // deletes (S5).
        out.details.push("deploy_too_old".into());
        match ctx.cli.run_list_servers(provider, acc.token.as_str()) {
            Ok(list) => {
                report.servers = list.into_iter().map(listed_from_existing).collect();
                report.leftovers.clear();
            }
            Err(e) => {
                out.error_code = failure_code(&e).into();
                out.error_detail = e.to_string();
                return Ok(out);
            }
        }
    }
    out.complete = report.server_list_complete;
    out.servers_listed = report.servers_listed;
    out.leftovers_complete = report.servers_listed && report.leftovers_complete;
    out.pricing_complete = report.servers_listed && report.pricing_complete;
    if !report.currency.is_empty() {
        out.currency = report.currency.clone();
    }
    out.details.extend(report.warnings.iter().cloned());
    out.servers = classify(&report, &claims, &index_to_row, &facts, None, out.busy);
    out.leftovers = classify_leftovers(&report.leftovers, &claims);

    // Daal's free leftovers and proven orphan floating IPs, judged by
    // the account check on the same report. Servers come only from the
    // server list.
    let status_of: HashMap<i64, String> = rows.iter().map(|r| (r.id, r.status.clone())).collect();
    let mut items = account_items(&report, &index_to_row, &status_of);
    mark_addon_items(ctx, &mut items);
    for it in items {
        match it.kind.as_str() {
            "server" => {}
            "floating-ip" => match out.leftovers.iter_mut().find(|l| l.id == it.id) {
                Some(l) => {
                    l.addon |= !it.addon.is_empty();
                    if it.can_delete {
                        l.can_delete = true;
                        l.item_kind = it.kind.clone();
                    }
                }
                // Attached to something: not a leftover. Kept visible
                // only when the check offers it.
                None if it.can_delete => out.free_leftovers.push(it),
                None => {}
            },
            _ => out.free_leftovers.push(it),
        }
    }
    if out.busy {
        out.details.push("a change is running".into());
    }
    // "A Hetzner key sees one project only." is the page's own
    // translated line; it is not repeated here as a raw detail.
    if !out.complete || !out.servers_listed || out.busy {
        block_deletes(&mut out);
    }
    Ok(out)
}

/// Accounts of one provider that are one account opened by two keys:
/// their server ids intersect (Hetzner and Vultr ids are global), or,
/// when neither has a server, the ids of their leftovers do.
fn same_account(a: &ServersAccount, b: &ServersAccount) -> bool {
    if a.provider != b.provider || !a.error_code.is_empty() || !b.error_code.is_empty() {
        return false;
    }
    let ids = |x: &ServersAccount| -> HashSet<String> { x.servers.iter().map(|s| s.id.clone()).collect() };
    if !a.servers.is_empty() || !b.servers.is_empty() {
        return !ids(a).is_disjoint(&ids(b));
    }
    // Floating IPs, primary IPs, volumes and reserved IPs have global
    // ids too.
    let left = |x: &ServersAccount| -> HashSet<String> {
        x.leftovers
            .iter()
            .filter(|l| !l.id.trim().is_empty())
            .map(|l| format!("{}:{}", l.kind, l.id.trim()))
            .collect()
    };
    !left(a).is_disjoint(&left(b))
}

fn min_relay(a: &ServersAccount) -> i64 {
    a.relay_ids.first().copied().unwrap_or(i64::MAX)
}

/// Fold `b` into `a`. The Accounts-page key wins, else the lowest relay.
fn merge_into(a: &mut ServersAccount, mut b: ServersAccount) {
    let b_wins = b.source == SOURCE_ACCOUNTS_PAGE && a.source != SOURCE_ACCOUNTS_PAGE
        || (a.source == b.source && min_relay(&b) < min_relay(a));
    if b_wins {
        std::mem::swap(a, &mut b);
    }
    let a_ids: BTreeSet<&str> = a.servers.iter().map(|s| s.id.as_str()).collect();
    let b_ids: BTreeSet<&str> = b.servers.iter().map(|s| s.id.as_str()).collect();
    let differ = a_ids != b_ids;
    a.relay_ids.extend(b.relay_ids);
    a.relay_ids.sort_unstable();
    a.relay_ids.dedup();
    for s in b.servers {
        if !a.servers.iter().any(|x| x.id == s.id) {
            a.servers.push(s);
        }
    }
    for l in b.leftovers {
        if !a.leftovers.iter().any(|x| x.id == l.id && x.kind == l.kind) {
            a.leftovers.push(l);
        }
    }
    for i in b.free_leftovers {
        if !a.free_leftovers.iter().any(|x| x.id == i.id && x.kind == i.kind) {
            a.free_leftovers.push(i);
        }
    }
    a.complete &= b.complete;
    a.servers_listed &= b.servers_listed;
    a.leftovers_complete &= b.leftovers_complete;
    a.pricing_complete &= b.pricing_complete;
    a.busy |= b.busy;
    for d in b.details {
        if !a.details.contains(&d) {
            a.details.push(d);
        }
    }
    a.details.push("two keys open this account".into());
    if differ {
        a.details.push("the two keys see different servers".into());
    }
    if !a.complete || !a.servers_listed || a.busy {
        block_deletes(a);
    }
}

/// Merge every pair of accounts that are one account (§5.2 Merge).
pub(crate) fn merge_accounts(mut accts: Vec<ServersAccount>) -> Vec<ServersAccount> {
    'again: loop {
        for i in 0..accts.len() {
            for j in (i + 1)..accts.len() {
                if same_account(&accts[i], &accts[j]) {
                    let b = accts.remove(j);
                    merge_into(&mut accts[i], b);
                    continue 'again;
                }
            }
        }
        break;
    }
    accts.sort_by(|a, b| a.account_key.cmp(&b.account_key));
    accts
}

/// `wizard_servers_overview`: every server on every hosting account
/// this phone holds a key for. Read-only, no locks taken.
pub fn servers_overview(ctx: &WizardCtx) -> Result<ServersOverview> {
    let accounts = gather_accounts(ctx)?;
    let rows = ctx.db.list()?;
    let mut read = Vec::with_capacity(accounts.len());
    for acc in &accounts {
        read.push(read_account(ctx, &rows, acc)?);
    }
    let mut accounts = merge_accounts(read);
    for a in &mut accounts {
        a.totals = totals(&a.currency, &a.servers, &a.leftovers);
    }
    let not_here_sig = not_here_sig(&accounts);
    let out = ServersOverview {
        accounts,
        checked_at_unix: (ctx.clock)(),
        not_here_sig,
    };
    // The reminder's cache, from the same read. Best effort: a cache
    // that could not be written is read again next time.
    let _ = write_check(ctx, &out, out.checked_at_unix);
    Ok(out)
}

/// `wizard_list_existing_servers`: every server on this draft's hosting
/// account, each with its place (PB-26: labelled, not hidden). Uses only
/// the draft's own key. Errors propagate: an empty list is never what a
/// failed read says.
pub fn list_existing_servers(ctx: &WizardCtx, operator_id: i64) -> Result<ExistingServers> {
    let row = ctx.db.get(operator_id)?;
    let provider = row_provider(&row);
    let token = custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let claims = local_claims(ctx, &provider, Some(operator_id))?;
    let rows = ctx.db.list()?;
    let facts = rows_by_id(ctx, &rows, &provider)?;
    let busy = rows_busy(ctx, &claims);
    let (bodies, index_to_row) = records_for_provider(ctx, &rows, &provider);
    let mut report = if can_list(&provider) {
        let staged = StagedRecords::stage(ctx, &format!("wizard-{operator_id}"), &bodies)?;
        let res = ctx.cli.run_account_audit(&provider, token.as_str(), &staged.paths, true);
        drop(staged);
        res.map_err(|e| WizardError::Pricing(e.to_string()))?
    } else {
        AccountAuditReport {
            provider: provider.clone(),
            server_list_complete: true,
            ..Default::default()
        }
    };
    if report.provider.is_empty() {
        report.provider = provider.clone();
    }
    if !report.servers_listed {
        report.servers = ctx
            .cli
            .run_list_servers(&provider, token.as_str())
            .map_err(|e| WizardError::Pricing(e.to_string()))?
            .into_iter()
            .map(listed_from_existing)
            .collect();
    }
    let servers = classify(&report, &claims, &index_to_row, &facts, Some(operator_id), busy);
    let currency = if report.currency.is_empty() {
        default_currency(&provider).to_string()
    } else {
        report.currency.clone()
    };
    Ok(ExistingServers {
        reuse_supported: provider == "hetzner",
        complete: report.server_list_complete,
        currency,
        servers,
    })
}

/// The Hetzner name a relay's server is created under
/// (`derivedServerName` in the helper): `daal-<region>-<first 8 bytes of
/// the publisher key, hex>`. "" when the record lacks either.
pub(crate) fn derived_server_name(record: &serde_json::Value) -> String {
    use base64::Engine as _;
    let region = str_at(record, &["region"]);
    let key = str_at(record, &["publisher_pub_key"]);
    if region.is_empty() || key.is_empty() {
        return String::new();
    }
    let Ok(bytes) = base64::engine::general_purpose::STANDARD.decode(key.as_bytes()) else {
        return String::new();
    };
    if bytes.is_empty() {
        return String::new();
    }
    format!("daal-{region}-{}", hex::encode(&bytes[..bytes.len().min(8)]))
}

/// The relay on this phone that uses server `server_id`, if any: by its
/// record, its setup journal, the address the hosting company lists for
/// that server (a record's address claims only when the record names no
/// server, or the server has a Daal-derived name: §3.2 rule 5), or its
/// name: a server under a relay's derived name is
/// that relay's when the relay has no server of its own on the account
/// (an unfinished setup, a record with no server id, or a record whose
/// server is gone from the account). The draft itself is never "another
/// relay". A failed list is an error: this guards a wipe.
pub(crate) fn server_used_here(
    ctx: &WizardCtx,
    draft_op: i64,
    provider: &str,
    token: &str,
    server_id: &str,
) -> Result<Option<i64>> {
    let claims = local_claims(ctx, provider, Some(draft_op))?;
    if let Some(&r) = claims
        .by_record_id
        .get(server_id)
        .or_else(|| claims.by_journal_id.get(server_id))
    {
        return Ok(Some(r));
    }
    let list = ctx
        .cli
        .run_list_servers(provider, token)
        .map_err(|e| WizardError::Pricing(e.to_string()))?;
    let Some(srv) = list.iter().find(|s| s.id.trim() == server_id) else {
        return Ok(None);
    };
    // An address claims for a record that names no server, when the
    // server has that record's relay's derived name, or when the address
    // is one this phone keeps (`list-servers` gives no labels and no
    // `ipv4_kept`, so a kept address is read from this phone): a plain
    // server at the old address of a relay's gone server is an address
    // the hosting company recycled, not that relay's (§3.2 rule 5).
    let held: HashSet<String> = held_addresses(ctx, &ctx.db.list()?, provider)?.into_iter().collect();
    if let Some(r) = claims.address_claim_by_name(provider, srv.public_ip.trim(), srv.name.trim(), &held) {
        return Ok(Some(r));
    }
    if !provider.eq_ignore_ascii_case("hetzner") || srv.name.trim().is_empty() {
        return Ok(None);
    }
    let on_account: HashSet<&str> = list.iter().map(|s| s.id.trim()).collect();
    let mut rows = ctx.db.list()?;
    rows.sort_by_key(|r| r.id);
    for row in rows {
        if row.id == draft_op || row.status == "decommissioned" || !claims.row_ids.contains(&row.id) {
            continue;
        }
        let rec: serde_json::Value =
            serde_json::from_str(&row.operator_record_json).unwrap_or(serde_json::Value::Null);
        if derived_server_name(&rec) != srv.name.trim() {
            continue;
        }
        let own = str_at(&rec, &["server_id"]);
        if row.status == "pre-provision" || own.is_empty() || !on_account.contains(own) {
            return Ok(Some(row.id));
        }
    }
    Ok(None)
}

// --------------------------------------------------------------------
// Deleting one server (§5.5)
// --------------------------------------------------------------------

/// What one server delete did (`wizard_server_delete`).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct ServerDeleteReport {
    /// `deleted` | `already_gone` | `kept_changed` | `kept_claimed` |
    /// `kept_protected` | `kept_list_unreadable` | `delete_failed`.
    pub code: String,
    /// What went with it (its firewall, one-shot keys, a Daal relay's
    /// floating IPs), for Details.
    pub swept: Vec<CleanupOutcome>,
    /// The server's primary IPv4, left on the account and billing.
    pub primary_ip_left: Option<String>,
    /// Raw notes, for Details only.
    pub warnings: Vec<String>,
}

/// The server codes a delete reports as they are.
const DELETE_CODES: &[&str] = &[
    "deleted",
    "already_gone",
    "kept_changed",
    "kept_claimed",
    "kept_protected",
    "kept_list_unreadable",
    "delete_failed",
];

/// One server delete at a time per app (S4), and never beside a build on
/// a server the person already has. Keyed like the relay lock, by the
/// database the context opens: one app has one.
static DELETING: std::sync::Mutex<Vec<usize>> = std::sync::Mutex::new(Vec::new());

/// Held while a server delete runs; let go on drop.
pub(crate) struct DeleteGate(usize);

impl Drop for DeleteGate {
    fn drop(&mut self) {
        let mut l = DELETING.lock().unwrap_or_else(|p| p.into_inner());
        l.retain(|k| *k != self.0);
    }
}

/// The delete gate, or `None` when a delete is already running.
pub(crate) fn delete_gate(ctx: &WizardCtx) -> Option<DeleteGate> {
    let key = std::sync::Arc::as_ptr(&ctx.db) as *const () as usize;
    let mut l = DELETING.lock().unwrap_or_else(|p| p.into_inner());
    if l.contains(&key) {
        return None;
    }
    l.push(key);
    Some(DeleteGate(key))
}

pub(crate) fn rfc3339_of(unix: i64) -> String {
    time::OffsetDateTime::from_unix_timestamp(unix)
        .ok()
        .and_then(|t| {
            t.format(&time::format_description::well_known::Rfc3339)
                .ok()
        })
        .unwrap_or_default()
}

/// Addresses this phone still tracks on `provider` that no record names
/// as its own: kept addresses and ones a delete could not give back,
/// on every row (a deleted relay's too, while it still lists them).
/// Passed to a server delete as claims, so its sweep never gives one
/// back.
fn held_addresses(ctx: &WizardCtx, rows: &[OperatorRow], provider: &str) -> Result<Vec<String>> {
    let mut out = Vec::new();
    for row in rows {
        if !row_provider(row).eq_ignore_ascii_case(provider) {
            continue;
        }
        out.extend(ctx.db.unreleased_addresses(row.id)?);
        out.extend(ctx.db.kept_addresses(row.id)?.into_iter().map(|k| k.ip));
    }
    out.retain(|a| std::net::IpAddr::from_str(a.trim()).is_ok());
    Ok(out.into_iter().map(|a| a.trim().to_string()).collect())
}

/// `wizard_server_delete`: delete ONE server on a hosting account, one
/// a relay on this phone does not use. DESTRUCTIVE.
///
/// Nothing the Servers page showed is trusted (S1). At press time:
/// 1. one delete at a time (`E_BUSY`);
/// 2. the account is read again from this phone's keys (`E_STALE` when
///    no key opens it any more, or the key is not the one that read the
///    page, `expect_key_id`; `E_UNSUPPORTED` for a company that has no
///    server delete);
/// 3. no setup and no relay change is running on that company
///    (`E_SETUP_RUNNING`, `E_BUSY`);
/// 4. this phone's records, setup journals and addresses are read again:
///    a server any of them names by id, or at the address of a record
///    that names no server (any record whose relay's derived name the
///    server has), is
///    refused with `E_ON_THIS_PHONE`, and the helper is not run;
/// 5. the helper (`account-delete-server`) re-reads the server, deletes
///    it only if it is still the one the person saw (id, name, created
///    time to the second, IPv4) and nothing claims it, and reports a
///    refusal as a code. Every id and address this phone holds is
///    passed to it as a claim as well, except the server's own IPv4
///    when only a record or journal naming another server holds it: the
///    helper judges a record's address from the records, with the
///    server's marks (§3.2 rule 5); a journal's address is dropped, as
///    the Servers page drops it.
pub fn server_delete(
    ctx: &WizardCtx,
    account_key: &str,
    expect_key_id: &str,
    server_id: &str,
    expect_name: &str,
    expect_created_unix: i64,
    expect_ipv4: &str,
) -> Result<ServerDeleteReport> {
    let server_id = server_id.trim();
    let expect_name = expect_name.trim();
    let expect_ipv4 = expect_ipv4.trim();
    if server_id.is_empty() || expect_name.is_empty() || expect_created_unix <= 0 {
        return Err(coded(
            E_INVALID,
            "a server delete needs the id, name and created time it was shown with",
        ));
    }
    // Held to the end: no other delete, and no build on a server the
    // person already has (`provision_run`), runs meanwhile.
    let Some(_gate) = delete_gate(ctx) else {
        return Err(coded(
            E_BUSY,
            "another server is being deleted, or a relay is being built on a server you own; nothing was run",
        ));
    };
    let Some(acc) = gather_accounts(ctx)?
        .into_iter()
        .find(|a| a.account_key == account_key)
    else {
        return Err(coded(
            E_STALE,
            "that hosting account is no longer on this phone; check again",
        ));
    };
    // The same key that read the page. Ids are global: another key (a
    // key replaced since, another project) would not see the server and
    // call it "already gone" while it still bills.
    if expect_key_id.trim().is_empty() || key_id(acc.token.as_str()) != expect_key_id.trim() {
        return Err(coded(
            E_STALE,
            "the hosting key for that account changed since the list was read; check again",
        ));
    }
    let provider = acc.provider.as_str();
    if !can_list(provider) {
        return Err(coded(
            E_UNSUPPORTED,
            format!("Daal cannot delete {provider} servers; nothing was run"),
        ));
    }
    let claims = local_claims(ctx, provider, None)?;
    if claims.journal_locked {
        return Err(coded(
            E_SETUP_RUNNING,
            "a setup is running on this hosting account; nothing was run",
        ));
    }
    if rows_busy(ctx, &claims) {
        return Err(coded(E_BUSY, "a relay is changing now; nothing was run"));
    }
    // A record's address claims here when the record names no server,
    // or the server has that record's relay's derived name (the name the
    // person saw; the helper refuses if it changed). Its labels and
    // whether its address was kept are the helper's to judge (§3.2
    // rule 5); the addresses this phone keeps go to it as claims below.
    if claims.by_record_id.contains_key(server_id)
        || claims.by_journal_id.contains_key(server_id)
        || claims
            .address_claim_by_name(provider, expect_ipv4, expect_name, &HashSet::new())
            .is_some()
    {
        return Err(coded(
            E_ON_THIS_PHONE,
            format!("a relay on this phone uses server {server_id}; nothing was run"),
        ));
    }
    let claim_server_ids: Vec<String> = claims
        .by_record_id
        .keys()
        .chain(claims.by_journal_id.keys())
        .cloned()
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect();
    let rows = ctx.db.list()?;
    // The server's own IPv4 is not passed when only a record or journal
    // that names another server holds it: that address may be one the
    // hosting company recycled (§3.2 rule 5). For a record's address the
    // helper decides it again from the records themselves, with the
    // server's marks, as a claim by address. A journal's address the
    // helper never sees (journals stay on this phone): it is dropped, as
    // the Servers page drops it (`classify` reads journals by id only);
    // the journal's own servers are passed by id, and a running setup
    // refused above. A record with no server id refused above; an
    // address this phone keeps is always passed.
    let claim_ips: Vec<String> = claims
        .by_ip
        .keys()
        .cloned()
        .chain(claims.journal_ips.iter().cloned())
        .filter(|a| a.as_str() != expect_ipv4)
        .chain(held_addresses(ctx, &rows, provider)?)
        .collect::<BTreeSet<_>>()
        .into_iter()
        .collect();
    let (bodies, _) = records_for_provider(ctx, &rows, provider);
    let staged = StagedRecords::stage(
        ctx,
        &format!("delete-{}", key_tag(&acc.account_key)),
        &bodies,
    )?;
    let created = rfc3339_of(expect_created_unix);
    let res = ctx.cli.run_account_delete_server(AccountDeleteServerArgs {
        provider,
        token: acc.token.as_str(),
        record_files: &staged.paths,
        server_id,
        expect_name,
        expect_created_rfc3339: &created,
        expect_ipv4: (!expect_ipv4.is_empty()).then_some(expect_ipv4),
        claim_server_ids: &claim_server_ids,
        claim_ips: &claim_ips,
    });
    drop(staged);
    let report = match res {
        Ok(r) => r,
        Err(e) if verb_unknown(&e) => {
            return Err(coded(
                E_DEPLOY_TOO_OLD,
                format!("the setup helper bundled with this app cannot delete one server: {e}"),
            ))
        }
        Err(e) => return Err(WizardError::Subprocess(e.to_string())),
    };
    let mut out = ServerDeleteReport::default();
    for w in &report.warnings {
        match w.strip_prefix("primary_ip_left:") {
            Some(id) if !id.trim().is_empty() => out.primary_ip_left = Some(id.trim().to_string()),
            _ => out.warnings.push(w.clone()),
        }
    }
    let mut server_code: Option<String> = None;
    for o in &report.outcomes {
        if !o.reason.is_empty() {
            out.warnings
                .push(format!("{}:{} {}", o.kind, o.id, o.reason));
        }
        if o.kind == "server" && o.id.trim() == server_id && server_code.is_none() {
            let code = o.code.trim();
            server_code = Some(if DELETE_CODES.contains(&code) {
                code.to_string()
            } else if o.deleted {
                "deleted".to_string()
            } else {
                if !code.is_empty() {
                    out.warnings.push(format!("server:{} {code}", o.id));
                }
                "delete_failed".to_string()
            });
            continue;
        }
        out.swept.push(CleanupOutcome {
            kind: o.kind.clone(),
            id: o.id.clone(),
            name: o.name.clone(),
            deleted: o.deleted,
            code: if o.code.is_empty() {
                if o.deleted { "deleted" } else { "kept" }.into()
            } else {
                o.code.clone()
            },
        });
    }
    // No word about the server itself: nothing says it is gone, so it
    // still costs money.
    out.code = server_code.unwrap_or_else(|| "delete_failed".into());
    if matches!(out.code.as_str(), "deleted" | "already_gone") {
        forget_check(ctx);
    }
    Ok(out)
}

/// `wizard_discard_empty_draft`: "Rebuild <relay>" leaves the New relay
/// wizard for that relay's page. The draft relay goes with it only when
/// nothing at the hosting company is its: no journal, or a journal with
/// no live object, no unanswered server create, and no server it names
/// or claims. Otherwise it stays, resumable. `true` when it is gone.
pub fn discard_empty_draft(ctx: &WizardCtx, operator_id: i64) -> Result<bool> {
    let row = match ctx.db.get(operator_id) {
        Ok(r) => r,
        Err(DbError::NotFound(_)) => return Ok(true),
        Err(e) => return Err(WizardError::Db(e)),
    };
    if row.status != "pre-provision" {
        return Ok(false);
    }
    let Some(_lock) = crate::relay_lock::try_hold(ctx, operator_id) else {
        return Ok(false);
    };
    if provision_journal::is_locked(&provision_journal::journal_path(
        &ctx.journal_dir,
        operator_id,
    )) {
        return Ok(false);
    }
    if let Some(j) = provision_journal::read(&ctx.journal_dir, operator_id) {
        if !j.servers.is_empty()
            || !j.other_live.is_empty()
            || j.unanswered_server_intent
            || !journal_ids(&j).is_empty()
        {
            return Ok(false);
        }
    }
    crate::commands::cancel_and_cleanup(ctx, operator_id)?;
    Ok(true)
}

// --------------------------------------------------------------------
// The reminder on the Publisher page (§5.6)
// --------------------------------------------------------------------

/// Read again at most this often (seconds).
pub const CHECK_EVERY: i64 = 86_400;

/// Money in one currency.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Default)]
pub struct CurrencyCents {
    pub currency: String,
    pub cents: i64,
}

/// What one read of the accounts found, as the cache keeps it
/// (`servers_check.summary_json`).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Default)]
pub struct CheckSummary {
    /// Every account was read in full, with a current helper, and there
    /// is at least one. Nothing else may show the reminder.
    #[serde(default)]
    pub ok: bool,
    #[serde(default)]
    pub sig: String,
    /// Servers not on this phone.
    #[serde(default)]
    pub count: u32,
    /// Their known monthly cost, per currency.
    #[serde(default)]
    pub totals: Vec<CurrencyCents>,
    /// How many of them have a price not (fully) known.
    #[serde(default)]
    pub unknown: u32,
}

/// `wizard_servers_reminder`: the line "N servers not on this phone ·
/// €X/month" on the Publisher page.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Eq, Default)]
pub struct ServersReminder {
    pub show: bool,
    pub count: u32,
    pub totals: Vec<CurrencyCents>,
    /// Some price is unknown: the line shows the count only.
    pub unknown: u32,
    /// The set of servers it is about; the Servers page sends it back
    /// through `servers_reminder_seen`.
    pub sig: String,
    pub checked_at_unix: i64,
}

/// The cache's summary of one overview.
pub fn summarize_overview(o: &ServersOverview) -> CheckSummary {
    let ok = o.accounts.iter().any(counts_for_reminder)
        && !o.not_here_sig.is_empty()
        && o
            .accounts
            .iter()
            .filter(|a| counts_for_reminder(a))
            .all(|a| a.complete && a.servers_listed && a.error_code.is_empty());
    let mut totals: BTreeMap<String, i64> = BTreeMap::new();
    let mut count = 0;
    let mut unknown = 0;
    for a in &o.accounts {
        count += a.totals.not_here_count;
        unknown += a.totals.not_here_unknown;
        if a.totals.not_here_count > 0 {
            *totals.entry(a.currency.clone()).or_insert(0) += a.totals.not_here_cents;
        }
    }
    CheckSummary {
        ok,
        sig: o.not_here_sig.clone(),
        count,
        totals: totals
            .into_iter()
            .map(|(currency, cents)| CurrencyCents { currency, cents })
            .collect(),
        unknown,
    }
}

/// Write the reminder's cache from an overview read at `now`.
pub fn write_check(ctx: &WizardCtx, o: &ServersOverview, now: i64) -> Result<()> {
    let json = serde_json::to_string(&summarize_overview(o))
        .map_err(|e| WizardError::Pricing(format!("servers check: {e}")))?;
    ctx.db.put_servers_check(now, &json)?;
    Ok(())
}

/// The servers or the keys changed (a restore, a hosting key connected
/// or forgotten, a relay removed or built, a take-over, a server
/// deleted): the next reminder reads the accounts again. Best effort;
/// what the person last saw is kept.
pub fn forget_check(ctx: &WizardCtx) {
    let _ = ctx.db.forget_servers_check();
}

/// The reminder as the cache says it.
fn reminder_from_cache(ctx: &WizardCtx) -> Result<ServersReminder> {
    let Some((checked_at, json, seen)) = ctx.db.servers_check()? else {
        return Ok(ServersReminder::default());
    };
    let mut sum: CheckSummary = serde_json::from_str(&json).unwrap_or_default();
    if !sum.ok {
        // S5: a read that was not whole never gives a count or a total.
        sum = CheckSummary::default();
    }
    Ok(ServersReminder {
        show: sum.ok && sum.count > 0 && !sum.sig.is_empty() && sum.sig != seen,
        count: sum.count,
        totals: sum.totals,
        unknown: sum.unknown,
        sig: sum.sig,
        checked_at_unix: checked_at,
    })
}

/// A setup or a relay change is running anywhere on this phone.
fn anything_running(ctx: &WizardCtx) -> Result<bool> {
    for row in ctx.db.list()? {
        if provision_journal::is_locked(&provision_journal::journal_path(&ctx.journal_dir, row.id))
            || crate::relay_lock::held_by_other(ctx, row.id)
        {
            return Ok(true);
        }
    }
    Ok(false)
}

/// `wizard_servers_reminder`. The accounts are read at most once a day
/// (`force` reads them now); otherwise the cache answers. A locked key
/// store, or a setup or relay change running, keeps the cache: nothing
/// asks for an unlock, and nothing reads the accounts in the middle of
/// a change. No hosting key at all: no reminder, no call.
///
/// Shown only when the last read was whole (every account read in full,
/// a current helper), found at least one server not on this phone, and
/// that set is not the one the person last saw on the Servers page.
pub fn servers_reminder(ctx: &WizardCtx, force: bool) -> Result<ServersReminder> {
    let now = (ctx.clock)();
    if !force {
        if let Some((checked_at, _, _)) = ctx.db.servers_check()? {
            if checked_at > 0 && now - checked_at < CHECK_EVERY && now >= checked_at {
                return reminder_from_cache(ctx);
            }
        }
    }
    // A locked key store is never asked: no unlock prompt for a line
    // on the Publisher page.
    if !ctx.custody.is_unlocked() {
        return reminder_from_cache(ctx);
    }
    let accounts = match gather_accounts(ctx) {
        Ok(a) => a,
        Err(e) if e.to_string().starts_with(crate::commands::E_CUSTODY_LOCKED) => {
            return reminder_from_cache(ctx)
        }
        Err(e) => return Err(e),
    };
    if accounts.is_empty() {
        return Ok(ServersReminder::default());
    }
    drop(accounts);
    if anything_running(ctx)? {
        return reminder_from_cache(ctx);
    }
    servers_overview(ctx)?;
    reminder_from_cache(ctx)
}

/// `wizard_servers_reminder_seen`: the Servers page showed a whole
/// overview with this set of servers. The reminder hides until the set
/// changes.
pub fn servers_reminder_seen(ctx: &WizardCtx, sig: &str) -> Result<()> {
    let sig = sig.trim();
    if sig.is_empty() {
        return Ok(());
    }
    ctx.db.set_servers_seen(sig)?;
    Ok(())
}

#[cfg(test)]
#[path = "servers_tests.rs"]
mod tests;
