//! FRP-14: publisher-side recipient book.
//!
//! Each operator (V2 box) has a roster of up to 128 recipients.
//! For each recipient the publisher persists:
//!
//! * the recipient's branded `daal1…` address (their X25519
//!   public key, captured at registration time),
//! * the per-server credentials returned by
//!   `POST /users/provision`.
//!
//! Workflow:
//!
//! 1. **Add** (`provision`): operator types the recipient's
//!    `daal1…` address (or scans a QR), wizard validates, mints a
//!    monotonic `r<n>` name via [`OperatorDb::reserve_recipient_name`],
//!    calls `daal-deploy users-provision`, then inserts the row.
//!
//! 2. **Revoke** (`revoke`): wizard calls `daal-deploy users-revoke`,
//!    which removes the user from sing-box + runs the SIGUSR2 kick
//!    wrapper on the box. We then set `revoked_at_unix` on the local
//!    row so the UI can render it greyed-out.
//!
//! 3. **Resend** (`resend`): no box round-trip — rebuild the
//!    `.sbpx` envelope locally from the already-stored creds and
//!    return the path. Operator can deliver via any channel.
//!
//! 4. **List** (`list`): return the local roster, no box round-trip.
//!
//! Position B: this module never opens a network socket directly;
//! every box interaction goes through the CLI subprocess bridge.

use std::path::PathBuf;
use std::sync::Arc;

use base64::engine::general_purpose::STANDARD_NO_PAD as B64;
use base64::Engine;
use daal_recipient_addr as recipaddr;
use serde::{Deserialize, Serialize};

use crate::cli_bridge::{BridgeError, UsersListArgs, UsersProvisionArgs, UsersRevokeArgs};
use crate::commands::{WizardCtx, WizardError};
use crate::operator_db::{DbError, NewRecipientRow, RecipientRow};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RecipientSummary {
    pub id: i64,
    /// The relay this person is on (field test: the "Test phone" switch
    /// of their row names it).
    #[serde(default)]
    pub operator_id: i64,
    pub name: String,
    pub display_name: String,
    pub address_str: String,
    pub fingerprint_hex: String,
    pub provisioned_at_unix: i64,
    pub revoked_at_unix: i64,
    /// FRP-14 Layer 3b.5: filesystem path to the `.sbpx`
    /// envelope produced for this recipient. Empty string when
    /// no envelope has been written yet (e.g. revoked rows, or
    /// rows from before Layer 3b.5 landed).
    #[serde(default)]
    pub sbpx_path: String,
    /// PERSON-READY-AFTER-CHANGE: their file on this phone names an
    /// address (or disguise) the relay is no longer on, and it cannot
    /// learn the new one by itself: they need a new file. False when not
    /// known (a file made by an older build), and when there is no file.
    #[serde(default)]
    pub file_behind: bool,
    /// Field test: they are a test phone now and their file here does not
    /// carry their test slot: the new file is what turns test mode on.
    /// The «Give a new file» sheet says so (FT walk 2026-12-14, finding c).
    #[serde(default)]
    pub file_needs_test: bool,
}

impl From<RecipientRow> for RecipientSummary {
    fn from(r: RecipientRow) -> Self {
        Self {
            id: r.id,
            operator_id: r.operator_id,
            name: r.name,
            display_name: r.display_name,
            address_str: r.address_str,
            fingerprint_hex: r.fingerprint_hex,
            provisioned_at_unix: r.provisioned_at_unix,
            revoked_at_unix: r.revoked_at_unix,
            sbpx_path: String::new(),
            file_behind: false,
            file_needs_test: false,
        }
    }
}

/// `recipient_provision` adds a new recipient to the operator's
/// roster. `address` MUST be a `daal1…` bech32m string OR a
/// `daal://daal1…` URI. `display_name` is the operator's free-form
/// alias (e.g. "Bahar"); it never leaves the publisher app.
pub fn recipient_provision(
    ctx: &WizardCtx,
    operator_id: i64,
    address: &str,
    display_name: &str,
) -> Result<RecipientSummary, WizardError> {
    // Before the record is read (review REV4-1): the person's file takes
    // its server from the record. Read before a move commits, it names
    // the old address, and giving that address back cuts them off.
    // A mistyped address is refused first: no wait on a change to the
    // relay, no helper check, nothing sent.
    let pub_key = decode_recipient_address(address)?;
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    // Fail on a missing helper IP before doing any work: without it
    // the firewall rule can't be punched and the subprocess would
    // burn 30 s to report "connection refused".
    let helper_ip = crate::commands::require_helper_ip(ctx, operator_id)?;

    let fp_hex = recipaddr::fingerprint(&pub_key);
    let address_canonical = recipaddr::encode(&pub_key);
    let pub_hex = hex::encode(pub_key);

    // RE-ADDING SOMEONE. A removed person's row stays as history (the
    // "removed" fold, renew removing them again by name), and does not
    // hold their address (V020): adding them back is a new person in
    // every way — a fresh row, a fresh `r<n>`, fresh credentials from
    // the relay — so the file that was cut off stays dead. Only an
    // address that is still LIVE here is refused, and BEFORE the relay
    // is touched: the insert would refuse it anyway, but only after a
    // working user had been made on the relay.
    if let Some(live) = ctx
        .db
        .list_recipients(operator_id)
        .map_err(WizardError::Db)?
        .into_iter()
        .find(|r| r.revoked_at_unix == 0 && r.pubkey_x25519_hex == pub_hex)
    {
        let who = if live.display_name.trim().is_empty() {
            live.name.clone()
        } else {
            live.display_name.clone()
        };
        return Err(WizardError::Validation(format!(
            "this Daal address is already on this relay as \u{201c}{who}\u{201d}; send them their file again instead of adding them twice"
        )));
    }

    // Cap check (mirrors the on-box 128 limit; FRP-14 invariant 7).
    let live = ctx
        .db
        .count_live_recipients(operator_id)
        .map_err(WizardError::Db)?;
    if live >= MAX_RECIPIENTS_PER_SERVER {
        return Err(WizardError::Pricing(format!(
            "max recipients ({}) reached on this server",
            MAX_RECIPIENTS_PER_SERVER
        )));
    }

    let row = ctx.db.get(operator_id).map_err(WizardError::Db)?;

    // Both secrets come out of device custody.
    let priv_buf = crate::commands::custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let token = crate::commands::custody_get_string(ctx, &row.cloud_token_keystore_alias)?;

    // Reserve next monotonic name (r1, r2, …) and write the
    // staged OperatorRecord JSON the subprocess reads.
    let name = ctx
        .db
        .reserve_recipient_name(operator_id)
        .map_err(WizardError::Db)?;
    let record_path = write_record_staging(ctx, operator_id, &row.operator_record_json)?;

    let creds = ctx
        .cli
        .run_users_provision(
            UsersProvisionArgs {
                record_path: &record_path,
                helper_ip: &helper_ip,
                token: token.as_str(),
                name: &name,
            },
            priv_buf.as_slice(),
        )
        .map_err(map_bridge_err)?;
    let _ = std::fs::remove_file(&record_path);

    // FRP-14 Tier-2: build the creds JSON the pack step reads. Capture
    // BEFORE insert_recipient moves the cred fields. The relay's public
    // IP, reality pubkey, and tls pin come from the OperatorRecord
    // (read off the box over SSH at provision time) — the mgmt-response
    // creds carry empty box material on a box running a pre-Tier-2
    // released daal-relay-mgmt, so the record is the authoritative
    // source. `helper_ip` is the publisher's own WAN and is NOT the
    // server the client dials.
    let row_record_json = row.operator_record_json.clone();
    let rec_val = serde_json::from_str::<serde_json::Value>(&row.operator_record_json)
        .unwrap_or(serde_json::Value::Null);
    let field = |k: &str| -> String {
        rec_val.get(k).and_then(|s| s.as_str()).unwrap_or("").to_string()
    };
    let relay_server_ip = field("public_ip");
    let mut creds_val = serde_json::to_value(&creds).unwrap_or(serde_json::Value::Null);
    fill_box_material_from_record(&mut creds_val, &rec_val);
    // The record's cover host, handed to the pack step as the fallback
    // for a box whose mgmt binary is too old to echo its own. See
    // UsersPackSbpxArgs::cover_sni.
    let record_cover_sni = field("cover_sni");

    // The relay-wide half of the reply, kept for the comparison below
    // (the insert moves the per-recipient fields out of `creds`).
    let relay_said = RelaySaid::of(&creds);

    let minted_name = creds.name.clone();
    let inserted = match ctx.db.insert_recipient(NewRecipientRow {
        operator_id,
        name: creds.name.clone(),
        display_name: display_name.to_string(),
        address_str: address_canonical,
        pubkey_x25519_hex: pub_hex.clone(),
        fingerprint_hex: fp_hex.clone(),
        vless_uuid: creds.vless_uuid,
        reality_short_id: creds.reality_short_id,
        hy2_password: creds.hy2_password,
        naive_password: creds.naive_password,
        ws_path: creds.ws_path,
        provisioned_at_unix: creds.provisioned_at_unix,
    }) {
        Ok(id) => id,
        Err(e) => {
            // The relay already has a working user the book will not
            // know: take it back off (best effort) rather than leave a
            // credential nobody can see or remove.
            if let Ok(p) = write_record_staging(ctx, operator_id, &row.operator_record_json) {
                let _ = ctx.cli.run_users_revoke(
                    UsersRevokeArgs {
                        record_path: &p,
                        helper_ip: &helper_ip,
                        token: token.as_str(),
                        name: &minted_name,
                    },
                    priv_buf.as_slice(),
                );
                let _ = std::fs::remove_file(&p);
            }
            return Err(WizardError::Db(e));
        }
    };
    let row = ctx
        .db
        .get_recipient(operator_id, inserted)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Pricing("recipient row vanished after insert".into()))?;

    // FRP-14 Tier-2: produce the per-recipient `.sbpx` envelope. The
    // inner `.sbp`'s profiles are rewritten with real client outbounds
    // for THIS recipient (creds_file + server), then age-wrapped and
    // bound to the recipient pubkey. Without the box connection material
    // (pre-Tier-2 box → empty reality_public_key) the rewrite fails
    // closed and we leave sbpx_path empty; the box-side creds are still
    // live, so the operator can retry after the box is updated.
    let mut summary: RecipientSummary = row.into();
    // THE RELAY MAY HAVE MOVED SINCE THE PACK WAS SIGNED. The usual case
    // is the first recipient on a relay that serves shadowsocks: the
    // relay made its shadowsocks key just now, the signed pack predates
    // it, and a file built from that pack would have the route dropped.
    // So the reply is compared with what the pack commits to and, if
    // they differ, the pack is signed again first.
    //
    // Placed AFTER the roster insert on purpose: the box user and the
    // row are the durable outcome, and a failure here must not orphan
    // them. If the re-sign fails the pack is known to be wrong, so no
    // file is built from it — `sbpx_path` stays empty, which is the
    // state the existing "Rebuild" affordance repairs.
    let pack_is_current =
        crate::relay_identity::heal_after_reply(ctx, operator_id, &relay_said.view(), &mut |_| {})
            .is_ok();
    // The file takes its site name (NAME-HELLO) from the signed pack:
    // the helper copies it from there, so no name is passed here.
    let in_sbp_path = ctx.staging_dir.join(format!("{operator_id}.sbp"));
    if pack_is_current && in_sbp_path.exists() {
        // The person's update secret (specs/update-ladder-v2.md §3). Any
        // doubt makes the file without one; never fails the add.
        let grant = crate::addon_standby::people_secret_for_file(ctx, operator_id, &fp_hex)
            .ok()
            .flatten();
        if let Some(g) = &grant {
            g.add_to_creds(&mut creds_val);
        }
        // Field test: a person marked as a test phone gets the tester
        // member in their sealed file (it needs their update secret
        // beside it). Any doubt: no member.
        let field_test_slot = add_field_test_member(ctx, operator_id, &fp_hex, grant.is_some(), &mut creds_val);
        let creds_json = zeroize::Zeroizing::new(serde_json::to_string(&creds_val).unwrap_or_default());
        let out_path = ctx
            .staging_dir
            .join(format!("{operator_id}.{}.sbpx", summary.name));
        let recipient_pub_hex = hex::encode(pub_key);
        // Stage the creds JSON for the subprocess; 0600, removed after.
        let creds_path = ctx.staging_dir.join(format!("{operator_id}.{}.creds.json", summary.name));
        let wrote_creds = std::fs::write(&creds_path, creds_json.as_bytes()).is_ok();
        let (creds_arg, server_arg): (Option<&std::path::Path>, Option<&str>) =
            if wrote_creds && !relay_server_ip.is_empty() {
                (Some(creds_path.as_path()), Some(relay_server_ip.as_str()))
            } else {
                (None, None)
            };
        // The note of an earlier file goes first: a pack that lands and a
        // note that does not (a kill in between) must read "no claim",
        // never an older file's claim (review C-safety-6).
        let _ = std::fs::remove_file(file_made_path(ctx, operator_id, &summary.name));
        if let Ok(res) = ctx.cli.run_users_pack_sbpx(
            crate::cli_bridge::UsersPackSbpxArgs {
                in_sbp_path: &in_sbp_path,
                recipient_pub_hex: &recipient_pub_hex,
                out_sbpx_path: &out_path,
                creds_file_path: creds_arg,
                server: server_arg,
                cover_sni: Some(record_cover_sni.as_str()),
            },
        ) {
            summary.sbpx_path = out_path.to_string_lossy().to_string();
            note_file_made_with(
                ctx,
                operator_id,
                &summary.name,
                &row_record_json,
                grant.is_some() && res.update_secret,
                field_test_slot.as_deref().filter(|_| res.field_test),
            );
            // Recorded only once the helper says the file carries it.
            if let (Some(g), true) = (&grant, res.update_secret) {
                let _ = crate::addon_standby::record_holder(ctx, operator_id, &fp_hex, g.gen);
            }
        }
        let _ = std::fs::remove_file(&creds_path);
    }
    // A way in through Cloudflare set up while nobody was on the relay
    // waits for its door: this person is someone to let in. Never fails
    // the add.
    crate::addon_cdn::after_person_added(ctx, operator_id);
    // A person added whose file could not be made yet is one more
    // person behind on the note rows.
    crate::addon_notes::refresh_people_behind(ctx, operator_id);
    Ok(summary)
}

/// `recipient_repack_sbpx` rebuilds the per-recipient `.sbpx` for a
/// recipient that is already on the roster.
///
/// # Why this is not "just call recipient_provision again"
///
/// [`recipient_provision`] has no upsert path. Re-running it for an
/// address still live on the roster is refused (it used to burn a fresh
/// `r<n>`, mint a **new live user on the box**, and only then hit the
/// unique address index — leaving a working credential set on the relay
/// that the local roster did not know about, could not revoke, and which
/// still counted against the 128-recipient cap). The relay-detail
/// "Rebuild" affordance exists precisely for the case where
/// `run_users_pack_sbpx` failed closed (a pre-Tier-2 box with no
/// `reality_public_key`), so it needs a path that repairs rather than
/// duplicates.
///
/// This re-mints the recipient's **existing** name: best-effort revoke
/// (the box 409s on a name that already exists — the same idempotency
/// dance [`produce_shared_sbp`] does for `r0`), then provision under
/// the same name, then update the stored credentials in place and
/// repack. The recipient's identity — name, address, pubkey — is
/// untouched, so no row is duplicated and no name is burned.
///
/// The credentials do change, so any `.sbpx` already delivered to this
/// recipient stops working. That is inherent: the only reason to call
/// this is that no working `.sbpx` exists.
pub fn recipient_repack_sbpx(
    ctx: &WizardCtx,
    operator_id: i64,
    recipient_id: i64,
) -> Result<RecipientSummary, WizardError> {
    // Before the record is read (review REV4-1), as in
    // recipient_provision: the file takes its server from the record.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let r = ctx
        .db
        .get_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Db(DbError::NotFound(recipient_id)))?;
    if r.revoked_at_unix != 0 {
        // Re-minting a revoked recipient would hand a live credential
        // back to someone the operator deliberately cut off.
        return Err(WizardError::Validation(
            "this recipient is revoked — add them again to give them access".into(),
        ));
    }
    // PB-1: a person restored from a backup whom the relay does not know
    // is not re-created before someone says they still should have access.
    crate::restore_settle::refuse_if_unanswered(ctx, operator_id, recipient_id)?;

    let helper_ip = crate::commands::require_helper_ip(ctx, operator_id)?;
    let row = ctx.db.get(operator_id).map_err(WizardError::Db)?;

    // The signed .sbp is the input to the rewrite; without it there is
    // nothing to repack.
    let in_sbp_path = ctx.staging_dir.join(format!("{operator_id}.sbp"));
    if !in_sbp_path.exists() {
        return Err(WizardError::Pricing(
            "no signed bundle yet — build the relay pack first".into(),
        ));
    }

    let priv_buf = crate::commands::custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let token = crate::commands::custody_get_string(ctx, &row.cloud_token_keystore_alias)?;

    let record_path = write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    let _ = ctx.cli.run_users_revoke(
        UsersRevokeArgs {
            record_path: &record_path,
            helper_ip: &helper_ip,
            token: token.as_str(),
            name: &r.name,
        },
        priv_buf.as_slice(),
    );
    let creds = ctx
        .cli
        .run_users_provision(
            UsersProvisionArgs {
                record_path: &record_path,
                helper_ip: &helper_ip,
                token: token.as_str(),
                name: &r.name,
            },
            priv_buf.as_slice(),
        )
        .map_err(map_bridge_err)?;
    let _ = std::fs::remove_file(&record_path);

    ctx.db
        .update_recipient_creds(
            operator_id,
            recipient_id,
            &creds.vless_uuid,
            &creds.reality_short_id,
            &creds.hy2_password,
            &creds.naive_password,
            &creds.ws_path,
            creds.provisioned_at_unix,
        )
        .map_err(WizardError::Db)?;

    // Sign again first if the relay is no longer what the pack commits
    // to (see recipient_provision). The credentials are already stored,
    // so a failure here loses nothing and can simply be retried.
    crate::relay_identity::heal_after_reply(ctx, operator_id, &(&creds).into(), &mut |_| {})?;

    // Unlike recipient_provision — which swallows a pack failure because
    // the recipient row and box user are the durable outcome — the pack
    // IS the outcome here, so a failure must surface.
    let out_path = merge_and_pack_sbpx(
        ctx,
        operator_id,
        &r.name,
        &r.pubkey_x25519_hex,
        &creds,
        &row.operator_record_json,
    )?;

    let updated = ctx
        .db
        .get_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Db(DbError::NotFound(recipient_id)))?;
    let mut summary: RecipientSummary = updated.into();
    summary.sbpx_path = out_path.to_string_lossy().to_string();
    Ok(summary)
}

/// The fixed shared-user identity on the box. A plain shared `.sbp` bakes
/// this one credential set in, so ANY phone that imports the file can
/// connect — no per-recipient sealing. `r0` matches the box nameRegex.
pub const SHARED_USER_NAME: &str = "r0";

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SharedSbpSummary {
    /// Filesystem path to the shareable shared `.sbp`.
    pub sbp_path: String,
    /// The relay public IP the routes dial (for display).
    pub server: String,
}

/// `produce_shared_sbp` mints (or re-mints) the shared `r0` user on the
/// box and rewrites the operator's signed `.sbp` (Step-6 output) with that
/// one credential set, producing a plaintext shared `.sbp` any phone can
/// import and connect. This is the default "share with the whole family"
/// artifact; the per-recipient `.sbpx` path (recipient_provision) stays as
/// the individually-revocable option.
pub fn produce_shared_sbp(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<SharedSbpSummary, WizardError> {
    // Before the record is read (review REV4-1): the everyone file takes
    // its server from the record, as a person's file does.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let helper_ip = crate::commands::require_helper_ip(ctx, operator_id)?;

    let row = ctx.db.get(operator_id).map_err(WizardError::Db)?;
    // D-1, before the shared user is re-keyed on the box.
    refuse_everyone_with_open_standby(&row.operator_record_json)?;

    // The signed .sbp from Step 6 must exist before we can rewrite it.
    let in_sbp_path = ctx.staging_dir.join(format!("{operator_id}.sbp"));
    if !in_sbp_path.exists() {
        return Err(WizardError::Pricing(
            "no signed bundle yet — finish the Sign step first".into(),
        ));
    }

    // Both secrets come out of device custody.
    let priv_buf = crate::commands::custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let token = crate::commands::custody_get_string(ctx, &row.cloud_token_keystore_alias)?;

    // Mint the shared user on the box. /users/provision 409s if the name
    // already exists, so make the flow idempotent: best-effort revoke the
    // previous r0 first (ignore "not found"), then provision fresh. A
    // re-share therefore re-keys the shared user — older shared .sbp files
    // stop working, which is the correct behaviour for "rotate my relay".
    let record_path = write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    let _ = ctx.cli.run_users_revoke(
        UsersRevokeArgs {
            record_path: &record_path,
            helper_ip: &helper_ip,
            token: token.as_str(),
            name: SHARED_USER_NAME,
        },
        priv_buf.as_slice(),
    );
    let creds = ctx
        .cli
        .run_users_provision(
            UsersProvisionArgs {
                record_path: &record_path,
                helper_ip: &helper_ip,
                token: token.as_str(),
                name: SHARED_USER_NAME,
            },
            priv_buf.as_slice(),
        )
        .map_err(map_bridge_err)?;
    let _ = std::fs::remove_file(&record_path);

    // Sign again first if the relay is no longer what the pack commits
    // to. This is the path the app's first-run flow takes: the pack was
    // signed with nobody on the relay, the shared user just minted is
    // its first recipient, and on a relay that serves shadowsocks that
    // is the moment its shadowsocks key came into existence. A failure
    // surfaces — retrying re-mints `r0`, which is what this function
    // does every time anyway.
    crate::relay_identity::heal_after_reply(ctx, operator_id, &(&creds).into(), &mut |_| {})?;

    let out = rewrite_shared_sbp(ctx, operator_id, &creds, &row.operator_record_json)?;
    // The everyone file now carries credentials minted on THIS box.
    ctx.db
        .stamp_shared_box_fp(operator_id)
        .map_err(WizardError::Db)?;
    // The shared user is someone on the relay too: a Cloudflare door
    // that waited for the first person opens now. Never fails the share.
    crate::addon_cdn::after_person_added(ctx, operator_id);
    Ok(out)
}

/// The rewrite half of [`produce_shared_sbp`]: build `<op>.shared.sbp`
/// from the signed `.sbp` and the shared user's credentials. Renew calls
/// it with credentials it minted itself.
pub(crate) fn rewrite_shared_sbp(
    ctx: &WizardCtx,
    operator_id: i64,
    creds: &crate::cli_bridge::UserCredsResult,
    record_json: &str,
) -> Result<SharedSbpSummary, WizardError> {
    refuse_everyone_with_open_standby(record_json)?;
    let in_sbp_path = ctx.staging_dir.join(format!("{operator_id}.sbp"));
    if !in_sbp_path.exists() {
        return Err(WizardError::Pricing(
            "no signed bundle yet — finish the Sign step first".into(),
        ));
    }
    // Build the creds JSON the rewrite reads. Box-wide material
    // (reality pubkey, tls pin) falls back to the OperatorRecord when the
    // mgmt response omits it (pre-Tier-2 box); tls_cert_pem comes straight
    // from the mgmt response (needed for naive).
    let rec_val = serde_json::from_str::<serde_json::Value>(record_json)
        .unwrap_or(serde_json::Value::Null);
    let field = |k: &str| -> String {
        rec_val.get(k).and_then(|s| s.as_str()).unwrap_or("").to_string()
    };
    let relay_server_ip = field("public_ip");
    if relay_server_ip.is_empty() {
        return Err(WizardError::Pricing(
            "operator record has no public_ip — reprovision the box".into(),
        ));
    }
    let mut creds_val = serde_json::to_value(creds).unwrap_or(serde_json::Value::Null);
    fill_box_material_from_record(&mut creds_val, &rec_val);
    // The Everyone audience's secret (public by construction; it never
    // wraps a code). Any doubt makes the file without one.
    if let Ok(Some(g)) = crate::addon_standby::everyone_secret_for_file(ctx, operator_id) {
        g.add_to_creds(&mut creds_val);
    }
    let creds_json = zeroize::Zeroizing::new(serde_json::to_string(&creds_val).unwrap_or_default());
    let record_cover_sni = field("cover_sni");
    // No site name is passed (NAME-HELLO): the helper copies the one
    // the pack was signed with, so the file cannot disagree with it.

    // Rewrite the .sbp's profiles with the shared creds → shared .sbp.
    let out_path = ctx.staging_dir.join(format!("{operator_id}.shared.sbp"));
    let creds_path = ctx.staging_dir.join(format!("{operator_id}.shared.creds.json"));
    std::fs::write(&creds_path, creds_json.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("stage creds: {e}")))?;
    // The note of the earlier file goes first, as for a person's file: a
    // file that lands and a note that does not must read "no claim".
    let _ = std::fs::remove_file(file_made_path(ctx, operator_id, SHARED_USER_NAME));
    let res = ctx.cli.run_users_pack_sbp(crate::cli_bridge::UsersPackSbpArgs {
        in_sbp_path: &in_sbp_path,
        creds_file_path: &creds_path,
        server: &relay_server_ip,
        out_sbp_path: &out_path,
        cover_sni: Some(record_cover_sni.as_str()),
    });
    let _ = std::fs::remove_file(&creds_path);
    res.map_err(map_bridge_err)?;
    // What the file for everyone names (E4/E5, wave 10). No GitHub note
    // ever reaches its holders: they are not known.
    note_file_made(ctx, operator_id, SHARED_USER_NAME, record_json, false);

    Ok(SharedSbpSummary {
        sbp_path: out_path.to_string_lossy().to_string(),
        server: relay_server_ip,
    })
}

/// Owner decision D-1, the other way round from `addon_standby::add`: an
/// OPEN standby puts the second address in every pack, so a file meant
/// for anyone (which may reach a censor) would burn both addresses on
/// day one. While the record names an open standby, no Everyone file is
/// made or renewed. A sealed standby carries only a commitment and is
/// no reason to refuse.
fn refuse_everyone_with_open_standby(record_json: &str) -> Result<(), WizardError> {
    let open = serde_json::from_str::<serde_json::Value>(record_json)
        .ok()
        .and_then(|v| {
            v.get("standby")
                .and_then(|s| s.get("mode"))
                .and_then(|m| m.as_str())
                .map(|m| m == "open")
        })
        .unwrap_or(false);
    if open {
        return Err(crate::commands::coded(
            crate::addon_standby::E_STANDBY_OPEN_REFUSED,
            "this relay's standby address is open, so it cannot have an Everyone file: anyone holding that file would learn both addresses. Share files for named people, or remove the standby",
        ));
    }
    Ok(())
}

/// `recipient_revoke` revokes the recipient on the box (sing-box
/// rewrite + SIGUSR2 kick) and stamps `revoked_at_unix` on the
/// local row. Idempotent: revoking an already-revoked recipient
/// returns the existing row unchanged.
pub fn recipient_revoke(
    ctx: &WizardCtx,
    operator_id: i64,
    recipient_id: i64,
) -> Result<RecipientSummary, WizardError> {
    // Before the row is read (review LOCK-REV-C1). "New files for
    // everyone" and the renew read the people list under this lock and
    // then ask the relay to make each live person again. A removal that
    // lands in between is undone on the relay while this phone shows the
    // person removed. Waiting here puts the removal after them.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let r = ctx
        .db
        .get_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Db(DbError::NotFound(recipient_id)))?;
    if r.revoked_at_unix != 0 {
        // Idempotent: an already-revoked row needs no box round-trip,
        // so this path deliberately runs before the helper-IP check.
        return Ok(r.into());
    }
    let helper_ip = crate::commands::require_helper_ip(ctx, operator_id)?;
    let op_row = ctx.db.get(operator_id).map_err(WizardError::Db)?;
    let priv_buf = crate::commands::custody_get(ctx, &op_row.publisher_priv_keystore_alias)?;
    let token = crate::commands::custody_get_string(ctx, &op_row.cloud_token_keystore_alias)?;

    let record_path = write_record_staging(ctx, operator_id, &op_row.operator_record_json)?;
    let resp = ctx
        .cli
        .run_users_revoke(
            UsersRevokeArgs {
                record_path: &record_path,
                helper_ip: &helper_ip,
                token: token.as_str(),
                name: &r.name,
            },
            priv_buf.as_slice(),
        )
        .map_err(map_bridge_err)?;
    let _ = std::fs::remove_file(&record_path);

    ctx.db
        .mark_recipient_revoked(recipient_id, resp.revoked_at_unix)
        .map_err(WizardError::Db)?;
    // A removal moves the relay to the next people generation: everyone
    // left is behind until they get a new file, and the note rows must
    // say so now, not at the next note write (the address-change sheet
    // reads this number before a move; review W1B-RUI2-1).
    crate::addon_notes::refresh_people_behind(ctx, operator_id);
    let updated = ctx
        .db
        .get_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Db(DbError::NotFound(recipient_id)))?;
    Ok(updated.into())
}

/// `recipient_delete` hard-removes a recipient from the local
/// roster. Where [`recipient_revoke`] tears down the on-box state
/// and stamps `revoked_at_unix` so the UI greys the row out, this is
/// the follow-up "remove from list" affordance that purges the
/// greyed-out row (and its leftover `.sbpx` envelope) for good. No
/// box round-trip: deletion is a local roster edit only.
///
/// Guarded: a still-live recipient (never revoked) must be revoked
/// FIRST. Deleting a live row here would silently orphan working
/// credentials on the box — the recipient could keep connecting and
/// the slot would stay burned — so we refuse with a validation error
/// the React layer turns into a "revoke before removing" prompt.
/// This mirrors the connection-safety rule elsewhere in the app:
/// tear down the active/live path before dropping its record.
pub fn recipient_delete(
    ctx: &WizardCtx,
    operator_id: i64,
    recipient_id: i64,
) -> Result<(), WizardError> {
    // The test phone switch changes the tester list under this lock.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    let r = ctx
        .db
        .get_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?
        .ok_or_else(|| WizardError::Db(DbError::NotFound(recipient_id)))?;
    if r.revoked_at_unix == 0 {
        return Err(WizardError::Validation(
            "revoke this recipient before removing it from the roster".into(),
        ));
    }
    // Its test-phone slots first: the row's id is given to the next
    // person added, who must not get this one's reports (FT walk e).
    crate::fieldtest_testers::forget_row(ctx, &r)?;

    ctx.db
        .delete_recipient(operator_id, recipient_id)
        .map_err(WizardError::Db)?;

    // Best-effort unlink of the per-recipient `.sbpx` envelope left
    // in the staging dir (Layer 3b.5). Failure to remove is
    // non-fatal: the roster row is already gone, and the launch-time
    // sweep reaps orphaned staging files anyway.
    let sbpx = ctx
        .staging_dir
        .join(format!("{operator_id}.{}.sbpx", r.name));
    let _ = std::fs::remove_file(&sbpx);
    let _ = std::fs::remove_file(file_made_path(ctx, operator_id, &r.name));

    Ok(())
}

/// `recipient_list` returns the local roster (live + revoked).
pub fn recipient_list(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<Vec<RecipientSummary>, WizardError> {
    let rows = ctx
        .db
        .list_recipients(operator_id)
        .map_err(WizardError::Db)?;
    let op_row = ctx.db.get(operator_id).ok();
    let now = op_row
        .as_ref()
        .map(|r| relay_now_for_files(&r.operator_record_json))
        .unwrap_or_default();
    let moved_at = last_address_change(ctx, operator_id);
    // The refresh addresses of the pack now: the best guess of what the
    // files made before the change named, for files with no note.
    let pack_mirrors = op_row
        .as_ref()
        .map(|r| !crate::commands::pack_mirror_urls(&r.freshness_mirrors_in_pack).is_empty())
        .unwrap_or(true);
    // The same, without the guess: the pack names an update address now.
    let pack_mirrors_now = op_row
        .as_ref()
        .is_some_and(|r| !crate::commands::pack_mirror_urls(&r.freshness_mirrors_in_pack).is_empty());
    Ok(rows
        .into_iter()
        .map(|r| {
            let name = r.name.clone();
            let fp = r.fingerprint_hex.clone();
            let live = r.revoked_at_unix == 0;
            let provisioned_at = r.provisioned_at_unix;
            let mut s: RecipientSummary = r.into();
            // FRP-14 Layer 3b.5: surface the per-recipient .sbpx
            // path when it's on disk so the roster card can render
            // a Share button per recipient.
            let p = ctx.staging_dir.join(format!("{operator_id}.{}.sbpx", name));
            if p.exists() {
                s.sbpx_path = p.to_string_lossy().to_string();
                if live {
                    s.file_behind = match read_file_made(ctx, operator_id, &name) {
                        Some(made) => {
                            let reaches = made.update_secret
                                && crate::addon_notes::note_reaches_person(ctx, operator_id, &fp);
                            file_is_behind(Some(&made), &now, reaches)
                        }
                        None => file_behind_without_note(
                            provisioned_at,
                            moved_at,
                            pack_mirrors,
                            crate::addon_notes::note_reaches_person(ctx, operator_id, &fp),
                        ),
                    };
                    // A note switch went on after this file was made:
                    // the file lacks the update place, and the switch's
                    // «N people need a new file» counts them (finding b).
                    if crate::addon_notes::person_before_switch(ctx, operator_id, &fp) {
                        s.file_behind = true;
                    }
                    // Field test (§1.4): the file carries exactly the
                    // person's current slot, or none. On: a file without
                    // it needs a new one. Off: a file that still carries
                    // a slot that could send has the old gate and member
                    // in it; handed out again it keeps test mode on
                    // until the inbox's `revoked` reaches the phone
                    // (finding j). An ended test's slot cannot.
                    let active = crate::fieldtest_testers::active_slot(ctx, operator_id, &fp);
                    let carried = file_field_test_slot(ctx, operator_id, &name);
                    s.file_needs_test = active.is_some() && carried != active;
                    if carried != active
                        && (active.is_some()
                            || carried.as_deref().is_some_and(|c| {
                                crate::fieldtest_testers::slot_can_send(ctx, operator_id, &fp, c)
                            }))
                    {
                        s.file_behind = true;
                    }
                    // A test phone whose file names no update address
                    // while the relay's pack now does (Updates through
                    // Google turned on after the file was made): the
                    // phone never learns it, so a held phone gets no
                    // recovery window (FT walk 2026-12-14, finding a).
                    // Test phones only: other people's rows keep the
                    // relay-wide line (FreshnessPanel).
                    if active.is_some()
                        && pack_mirrors_now
                        && read_file_made(ctx, operator_id, &name).is_some_and(|m| !m.mirrors)
                    {
                        s.file_behind = true;
                    }
                }
            }
            s
        })
        .collect())
}

/// What "Compare the list with the relay" found (F10,
/// COMPARE-ALWAYS-DIFFERS). Relay names (`r<n>`) on both sides: the
/// relay knows people only by the name this phone minted for them
/// (`reserve_recipient_name`), never by their Daal address.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct RosterCompare {
    /// People live on this phone whom the relay does not let in, by
    /// relay name; `r0` when the file for everyone is on this phone and
    /// its user is not on the relay.
    pub only_here: Vec<String>,
    /// Names the relay lets in that no live person here has: people
    /// removed here whom the relay still lets in, and names this phone
    /// never had. Never `r0`.
    pub only_relay: Vec<String>,
    /// The part of `only_relay` that this phone removed.
    pub removed_on_relay: Vec<String>,
    /// The relay has the everyone-file user (`r0`). Not a person, so
    /// never a difference by itself.
    pub everyone_on_relay: bool,
}

impl RosterCompare {
    pub fn same(&self) -> bool {
        self.only_here.is_empty() && self.only_relay.is_empty()
    }
}

/// Compare the people on this phone with the names the relay lets in.
/// `everyone_here`: the file for everyone is on this phone.
pub(crate) fn compare_roster(
    rows: &[RecipientRow],
    relay_users: &[String],
    everyone_here: bool,
) -> RosterCompare {
    use std::collections::BTreeSet;
    let relay: BTreeSet<&str> = relay_users
        .iter()
        .map(|s| s.trim())
        .filter(|s| !s.is_empty())
        .collect();
    let live: BTreeSet<&str> = rows
        .iter()
        .filter(|r| r.revoked_at_unix == 0)
        .map(|r| r.name.as_str())
        .collect();
    let removed: BTreeSet<&str> = rows
        .iter()
        .filter(|r| r.revoked_at_unix != 0)
        .map(|r| r.name.as_str())
        .filter(|n| !live.contains(n))
        .collect();
    let everyone_on_relay = relay.contains(SHARED_USER_NAME);
    let mut out = RosterCompare {
        everyone_on_relay,
        ..Default::default()
    };
    for name in &live {
        if !relay.contains(name) {
            out.only_here.push((*name).to_string());
        }
    }
    if everyone_here && !everyone_on_relay {
        out.only_here.push(SHARED_USER_NAME.to_string());
    }
    for name in &relay {
        if *name == SHARED_USER_NAME || live.contains(name) {
            continue;
        }
        out.only_relay.push((*name).to_string());
        if removed.contains(name) {
            out.removed_on_relay.push((*name).to_string());
        }
    }
    out
}

/// `recipient_list_remote` reads the relay's list of the people it lets
/// in and compares it with this phone's (see [`RosterCompare`]). Used by
/// the "Compare the list with the relay" button under Details.
pub fn recipient_list_remote(
    ctx: &WizardCtx,
    operator_id: i64,
) -> Result<RosterCompare, WizardError> {
    let helper_ip = crate::commands::require_helper_ip(ctx, operator_id)?;
    let row = ctx.db.get(operator_id).map_err(WizardError::Db)?;
    let priv_buf = crate::commands::custody_get(ctx, &row.publisher_priv_keystore_alias)?;
    let token = crate::commands::custody_get_string(ctx, &row.cloud_token_keystore_alias)?;
    let record_path = write_record_staging(ctx, operator_id, &row.operator_record_json)?;
    let users = ctx
        .cli
        .run_users_list(
            UsersListArgs {
                record_path: &record_path,
                helper_ip: &helper_ip,
                token: token.as_str(),
            },
            priv_buf.as_slice(),
        )
        .map_err(map_bridge_err)?;
    let _ = std::fs::remove_file(&record_path);
    let names: Vec<String> = users.into_iter().map(|u| u.name).collect();
    let rows = ctx
        .db
        .list_recipients(operator_id)
        .map_err(WizardError::Db)?;
    let everyone_here = ctx
        .staging_dir
        .join(format!("{operator_id}.shared.sbp"))
        .exists();
    Ok(compare_roster(&rows, &names, everyone_here))
}

// -----------------------------------------------------------------
// Helpers
// -----------------------------------------------------------------

const MAX_RECIPIENTS_PER_SERVER: i64 = 128;

/// Accepts a `daal1…` bech32m string OR a `daal://daal1…` URI.
fn decode_recipient_address(s: &str) -> Result<[u8; 32], WizardError> {
    let trimmed = s.trim();
    let bad = |e: recipaddr::AddressError| {
        crate::commands::coded(
            crate::commands::E_DAAL_ADDRESS_INVALID,
            format!("recipient address: {e}"),
        )
    };
    if trimmed.is_empty() {
        return Err(crate::commands::coded(
            crate::commands::E_DAAL_ADDRESS_INVALID,
            "empty recipient address",
        ));
    }
    if let Some(stripped) = trimmed.strip_prefix("daal://") {
        return recipaddr::decode(stripped).map_err(bad);
    }
    recipaddr::decode(trimmed).map_err(bad)
}

/// Merge one box credentials document with the relay's box-wide
/// connection material and drive `users-pack-sbpx` for a single
/// recipient. Returns the envelope path.
///
/// Two callers with the same requirement: the "Rebuild" repair
/// ([`recipient_repack_sbpx`]) and Wave 3 Step 7's per-recipient
/// credential rotation (`relay_rotation::rotate_credentials`). Both
/// hand the box's response straight to the rewrite, and both have to
/// apply the same precedence rule, so the rule lives here once.
///
/// PRECEDENCE. The relay's own reply is authoritative for everything
/// it states — it is live, and it is what the pack was signed from.
/// The OperatorRecord's `reality_public_key` / `tls_cert_sha256` (read
/// off the box over SSH at provision time) and its `cover_sni` are
/// passed as the **fallback** only, for a relay whose mgmt binary is
/// too old to echo them. See [`fill_box_material_from_record`].
pub(crate) fn merge_and_pack_sbpx<C: Serialize>(
    ctx: &WizardCtx,
    operator_id: i64,
    name: &str,
    recipient_pub_hex: &str,
    creds: &C,
    record_json: &str,
) -> Result<PathBuf, WizardError> {
    let in_sbp_path = ctx.staging_dir.join(format!("{operator_id}.sbp"));
    if !in_sbp_path.exists() {
        return Err(WizardError::Pricing(
            "no signed bundle yet — build the relay pack first".into(),
        ));
    }

    let rec_val =
        serde_json::from_str::<serde_json::Value>(record_json).unwrap_or(serde_json::Value::Null);
    let field = |k: &str| -> String {
        rec_val.get(k).and_then(|s| s.as_str()).unwrap_or("").to_string()
    };
    let relay_server_ip = field("public_ip");
    if relay_server_ip.is_empty() {
        return Err(WizardError::Pricing(
            "operator record has no public_ip — reprovision the box".into(),
        ));
    }
    let mut creds_val = serde_json::to_value(creds).unwrap_or(serde_json::Value::Null);
    fill_box_material_from_record(&mut creds_val, &rec_val);
    // The person's update secret, as in `recipient_provision`.
    let fp_hex = hex::decode(recipient_pub_hex)
        .ok()
        .and_then(|b| <[u8; 32]>::try_from(b.as_slice()).ok())
        .map(|k| recipaddr::fingerprint(&k));
    let grant = fp_hex.as_deref().and_then(|fp| {
        crate::addon_standby::people_secret_for_file(ctx, operator_id, fp)
            .ok()
            .flatten()
    });
    if let Some(g) = &grant {
        g.add_to_creds(&mut creds_val);
    }
    // Field test: the tester member, as in `recipient_provision`.
    let field_test_slot = match fp_hex.as_deref() {
        Some(fp) => add_field_test_member(ctx, operator_id, fp, grant.is_some(), &mut creds_val),
        None => None,
    };
    let creds_json = zeroize::Zeroizing::new(serde_json::to_string(&creds_val).unwrap_or_default());
    let record_cover_sni = field("cover_sni");
    // No site name is passed (NAME-HELLO): the helper copies the one
    // the pack was signed with, so the file cannot disagree with it.

    let out_path = ctx.staging_dir.join(format!("{operator_id}.{name}.sbpx"));
    let creds_path = ctx
        .staging_dir
        .join(format!("{operator_id}.{name}.creds.json"));
    std::fs::write(&creds_path, creds_json.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("stage creds: {e}")))?;
    // As in recipient_provision: the old note goes before the new file
    // lands, so a note write that never happens leaves no claim.
    let _ = std::fs::remove_file(file_made_path(ctx, operator_id, name));
    let res = ctx.cli.run_users_pack_sbpx(crate::cli_bridge::UsersPackSbpxArgs {
        in_sbp_path: &in_sbp_path,
        recipient_pub_hex,
        out_sbpx_path: &out_path,
        creds_file_path: Some(creds_path.as_path()),
        server: Some(relay_server_ip.as_str()),
        cover_sni: Some(record_cover_sni.as_str()),
    });
    let _ = std::fs::remove_file(&creds_path);
    let res = res.map_err(map_bridge_err)?;
    note_file_made_with(
        ctx,
        operator_id,
        name,
        record_json,
        grant.is_some() && res.update_secret,
        field_test_slot.as_deref().filter(|_| res.field_test),
    );
    if let (Some(g), Some(fp), true) = (&grant, fp_hex.as_deref(), res.update_secret) {
        let _ = crate::addon_standby::record_holder(ctx, operator_id, fp, g.gen);
    }
    Ok(out_path)
}

// -----------------------------------------------------------------
// What a person's file was made for (PERSON-READY-AFTER-CHANGE)
// -----------------------------------------------------------------

/// Kept beside a person's `.sbpx` in staging, written each time Daal
/// makes the file: the relay address and disguise it names, and whether
/// it can learn a new address by itself. No secret, no credential.
///
/// After an address change, a switch to the standby, a disguise change
/// or a rebuild, the result sheet says who needs a new file. The
/// person's row on the relay page used to keep its green "Ready" chip,
/// because all it looked at was whether a file was on the phone. The
/// row now asks the same question of the file itself.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub(crate) struct FileMade {
    /// The relay address the file dials (the record's `public_ip`).
    pub server: String,
    /// The disguise (cover host) in the file.
    #[serde(default)]
    pub cover: String,
    /// The signed pack it came from names refresh addresses: the app
    /// finds a new address by itself.
    #[serde(default)]
    pub mirrors: bool,
    /// It carries the person's update secret, so a GitHub note can
    /// reach it.
    #[serde(default)]
    pub update_secret: bool,
    /// The standby address the record named when the file was made ('' for
    /// none). The signed pack then carries the standby, so after a switch
    /// to it the person follows with the code the switch sheet gives
    /// (review C-safety-4): not a file to replace.
    #[serde(default)]
    pub standby: String,
    /// Field test: the tester slot the file's member carries ('' for
    /// none). Not a secret (the token is not kept). A person turned on
    /// as a test phone whose file does not carry their current slot
    /// needs a new file.
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub field_test_slot: String,
}

/// The relay as it is now, for [`file_is_behind`].
#[derive(Debug, Clone, Default, PartialEq)]
pub(crate) struct RelayNowForFiles {
    pub server: String,
    pub cover: String,
    /// The relay serves the one way the disguise is on the wire for.
    pub has_disguised_way: bool,
}

pub(crate) fn file_made_path(ctx: &WizardCtx, operator_id: i64, name: &str) -> PathBuf {
    ctx.staging_dir
        .join(format!("{operator_id}.{name}.sbpx.made.json"))
}

fn record_str(rec: &serde_json::Value, k: &str) -> String {
    rec.get(k)
        .and_then(|v| v.as_str())
        .unwrap_or("")
        .trim()
        .to_string()
}

pub(crate) fn relay_now_for_files(record_json: &str) -> RelayNowForFiles {
    let rec = serde_json::from_str::<serde_json::Value>(record_json)
        .unwrap_or(serde_json::Value::Null);
    let has_disguised_way = serde_json::from_str::<crate::staging::PreProvisionRecord>(record_json)
        .map(|r| {
            crate::commands::record_served_families(&r)
                .iter()
                .any(|f| f == "vless-reality")
        })
        .unwrap_or(true);
    RelayNowForFiles {
        server: record_str(&rec, "public_ip"),
        cover: record_str(&rec, "cover_sni"),
        has_disguised_way,
    }
}

/// Write what the file just made for `name` names. Best effort: the
/// pack sites remove the old note before the new file lands, so a note
/// that cannot be written leaves no note, and the row falls back to
/// [`file_behind_without_note`], as a file made before this build does.
pub(crate) fn note_file_made(
    ctx: &WizardCtx,
    operator_id: i64,
    name: &str,
    record_json: &str,
    update_secret: bool,
) {
    note_file_made_with(ctx, operator_id, name, record_json, update_secret, None)
}

/// Put the field-test tester member (specs/field-test-v1.md §1.2) into a
/// person's creds JSON when they are an active test phone and the file
/// carries their update secret (the helper refuses the member without
/// it). Returns the slot it carries, `None` when no member was added.
fn add_field_test_member(
    ctx: &WizardCtx,
    operator_id: i64,
    fp_hex: &str,
    has_update_secret: bool,
    creds_val: &mut serde_json::Value,
) -> Option<String> {
    if !has_update_secret {
        return None;
    }
    let member = crate::fieldtest_testers::member_for_file(ctx, operator_id, fp_hex)?;
    let slot = member.get("slot")?.as_str()?.to_string();
    creds_val.as_object_mut()?.insert("field_test".into(), member);
    Some(slot)
}

/// The tester slot the person's current file carries, from its note
/// (`None`: no member, or not known).
pub(crate) fn file_field_test_slot(ctx: &WizardCtx, operator_id: i64, name: &str) -> Option<String> {
    read_file_made(ctx, operator_id, name)
        .map(|m| m.field_test_slot)
        .filter(|s| !s.is_empty())
}

pub(crate) fn note_file_made_with(
    ctx: &WizardCtx,
    operator_id: i64,
    name: &str,
    record_json: &str,
    update_secret: bool,
    field_test_slot: Option<&str>,
) {
    let now = relay_now_for_files(record_json);
    let mirrors = ctx
        .db
        .get(operator_id)
        .map(|r| !crate::commands::pack_mirror_urls(&r.freshness_mirrors_in_pack).is_empty())
        .unwrap_or(false);
    let standby = serde_json::from_str::<serde_json::Value>(record_json)
        .ok()
        .and_then(|v| {
            v.get("standby")
                .and_then(|s| s.get("ip"))
                .and_then(|ip| ip.as_str())
                .map(|ip| ip.trim().to_string())
        })
        .unwrap_or_default();
    let made = FileMade {
        server: now.server,
        cover: now.cover,
        mirrors,
        update_secret,
        standby,
        field_test_slot: field_test_slot.unwrap_or_default().to_string(),
    };
    if let Ok(body) = serde_json::to_vec(&made) {
        let _ = std::fs::write(file_made_path(ctx, operator_id, name), body);
    }
}

pub(crate) fn read_file_made(ctx: &WizardCtx, operator_id: i64, name: &str) -> Option<FileMade> {
    let raw = std::fs::read(file_made_path(ctx, operator_id, name)).ok()?;
    serde_json::from_slice(&raw).ok()
}

/// Does this file need replacing? Only when the relay moved off what the
/// file names AND the file cannot follow by itself: the same rule the
/// result sheets use (a pack with refresh addresses heals itself; a
/// GitHub note reaches the people it covers). `None` (made by an older
/// build, or not readable): not known, so no claim.
pub(crate) fn file_is_behind(
    made: Option<&FileMade>,
    now: &RelayNowForFiles,
    note_reaches: bool,
) -> bool {
    let Some(m) = made else { return false };
    if now.server.is_empty() || m.server.is_empty() {
        return false;
    }
    // A switch to the standby the file carries: the code brings them.
    let followed_to_standby = !m.standby.is_empty() && m.standby == now.server;
    let moved = m.server != now.server && !followed_to_standby;
    let disguise_moved =
        now.has_disguised_way && !m.cover.is_empty() && !now.cover.is_empty() && m.cover != now.cover;
    if !moved && !disguise_moved {
        return false;
    }
    if m.mirrors {
        return false;
    }
    if m.update_secret && note_reaches {
        return false;
    }
    true
}

/// What the address a standby switch left waits on, when it is not "new
/// files for people" (wave 10 E5):
/// - `Some("everyone")`: every live person's file follows, and the file
///   for everyone is out, its holders are unknown, and it was not made on
///   `now_server` (a file made there re-minted `r0`, so the old copies
///   stopped working). Only when it can be replaced (no open standby on
///   the record). Whether or not anyone needs the code: after the replace
///   the line is "code", "made" or "everyone_made", all truer than "new files".
/// - `Some("code")` (KEPT-CODE, wave 9 C1): the last switch was to a
///   sealed standby, every live person's latest file has a note and names
///   `now_server` as its address or as its standby, at least one only as
///   its standby (someone needs the code), and nothing else blocks. Not a
///   safety claim: nobody confirms the code was received or entered;
/// - `Some("made")`: there are live people, and every file known (each
///   live person's, and the file for everyone when there is one) names
///   `now_server`: nobody needs a new file or the code, but people may not
///   have opened theirs yet (review repair-E5: "Give each person a new
///   file first." was false there, with every person row Ready);
/// - `Some("everyone_made")` (wave 11 E3): no live person, and the file
///   for everyone is out and names `now_server`. Its old copies stopped
///   working with the re-mint of `r0`, so "people's apps may not have the
///   new address yet" would be a hedge with nothing behind it. Not safe by
///   itself: the give-back still asks "anyway";
/// - `None`: not known (a person with no note, or a note naming another
///   address; the last switch not sealed; no file at all): the line keeps
///   asking for new files.
///
/// Never a safety claim: `safe_to_release` is decided elsewhere.
pub(crate) fn standby_kept_word(
    ctx: &WizardCtx,
    operator_id: i64,
    now_server: &str,
) -> Option<&'static str> {
    let now_server = now_server.trim();
    if now_server.is_empty() || !crate::addon_standby::last_switch_sealed(ctx, operator_id) {
        return None;
    }
    let rows = ctx.db.list_recipients(operator_id).ok()?;
    let mut needs_code = false;
    let mut any_file = false;
    for r in rows.iter().filter(|r| r.revoked_at_unix == 0) {
        let m = read_file_made(ctx, operator_id, &r.name)?;
        let server = m.server.trim();
        let standby = m.standby.trim();
        any_file = true;
        if server == now_server {
            continue;
        }
        if !standby.is_empty() && standby == now_server {
            needs_code = true;
            continue;
        }
        return None;
    }
    let everyone_out = crate::addon_standby::everyone_file(ctx, operator_id);
    let everyone_on_now = read_file_made(ctx, operator_id, SHARED_USER_NAME)
        .is_some_and(|m| m.server.trim() == now_server);
    if everyone_out && !everyone_on_now {
        let record_json = ctx.db.get(operator_id).ok()?.operator_record_json;
        return refuse_everyone_with_open_standby(&record_json)
            .is_ok()
            .then_some("everyone");
    }
    if needs_code {
        return Some("code");
    }
    // `any_file` is true exactly when there are live people: a live
    // person without a note already returned None.
    if any_file {
        Some("made")
    } else if everyone_out {
        Some("everyone_made")
    } else {
        None
    }
}

/// Does the file for everyone need replacing (wave 10 E4)? The same rule
/// as a person's file ([`file_is_behind`]), with two differences: no
/// GitHub note reaches its holders, and a standby the file carries is not
/// followed (the holders are unknown, so nobody can give them the code).
/// A file with no note (made before wave 10) falls back to
/// [`file_behind_without_note`] with its modification time.
pub(crate) fn shared_file_behind(ctx: &WizardCtx, operator_id: i64, made_at_unix: i64) -> bool {
    let Ok(row) = ctx.db.get(operator_id) else {
        return false;
    };
    match read_file_made(ctx, operator_id, SHARED_USER_NAME) {
        Some(made) => {
            let now = relay_now_for_files(&row.operator_record_json);
            let mut m = made;
            m.standby.clear();
            file_is_behind(Some(&m), &now, false)
        }
        None => file_behind_without_note(
            made_at_unix,
            last_address_change(ctx, operator_id),
            !crate::commands::pack_mirror_urls(&row.freshness_mirrors_in_pack).is_empty(),
            false,
        ),
    }
}

/// A file with no note (made by a build before the notes, restored from a
/// backup, or one whose note was never written): behind when the person's
/// credentials were minted before the relay's last address change, the
/// files of the time could not learn it (no refresh addresses) and no
/// GitHub note reaches them (review C-tests-rules-2). `provisioned_at` is
/// the credential time of the roster row (every new file re-mints them);
/// `moved_at` the newest address change (an L3 history row). A standby
/// switch is not counted: a file made after the standby went on follows
/// with the code, and which files those are is not known without a note.
pub(crate) fn file_behind_without_note(
    provisioned_at: i64,
    moved_at: Option<i64>,
    files_had_mirrors: bool,
    note_reaches: bool,
) -> bool {
    let Some(moved_at) = moved_at else { return false };
    if provisioned_at <= 0 || provisioned_at >= moved_at {
        return false;
    }
    !files_had_mirrors && !note_reaches
}

/// When the relay last changed its address ("Change the address", an L3
/// that recorded its history row), if ever.
fn last_address_change(ctx: &WizardCtx, operator_id: i64) -> Option<i64> {
    ctx.db
        .list_signed_sbps_history(operator_id)
        .ok()?
        .into_iter()
        .filter(|r| r.rotation_kind == "direct_l3")
        .map(|r| r.signed_at_unix)
        .max()
}

/// The relay-wide fields of a reply, owned, for callers that have to
/// give the reply's other fields away before they can compare.
struct RelaySaid {
    reality_public_key: String,
    tls_cert_sha256: String,
    cover_sni: String,
    ss_password: String,
    ss_method: String,
}

impl RelaySaid {
    fn of(c: &crate::cli_bridge::UserCredsResult) -> Self {
        Self {
            reality_public_key: c.reality_public_key.clone(),
            tls_cert_sha256: c.tls_cert_sha256.clone(),
            cover_sni: c.cover_sni.clone(),
            ss_password: c.ss_password.clone(),
            ss_method: c.ss_method.clone(),
        }
    }
    fn view(&self) -> crate::relay_identity::ReplyMaterial<'_> {
        crate::relay_identity::ReplyMaterial {
            reality_public_key: &self.reality_public_key,
            tls_cert_sha256: &self.tls_cert_sha256,
            cover_sni: &self.cover_sni,
            ss_password: &self.ss_password,
            ss_method: &self.ss_method,
        }
    }
}

/// Complete a relay reply's box-wide material from the stored record —
/// for the fields the reply left EMPTY, and only those.
///
/// This used to go the other way: the record's REALITY key and TLS pin
/// overwrote whatever the relay had just said, on the reasoning that
/// the record's values were read over SSH at provision time and so
/// exist even for a relay too old to echo them. That is still why the
/// record is consulted at all. But where the relay DOES answer, its
/// answer is the live one, and it is also what the pack was signed
/// from (`relay_identity`): letting an older recorded value win would
/// build an outbound the signed endpoint then refuses.
pub(crate) fn fill_box_material_from_record(creds: &mut serde_json::Value, record: &serde_json::Value) {
    let Some(obj) = creds.as_object_mut() else {
        return;
    };
    for key in ["reality_public_key", "tls_cert_sha256"] {
        let has = obj
            .get(key)
            .and_then(|v| v.as_str())
            .map(|s| !s.trim().is_empty())
            .unwrap_or(false);
        if has {
            continue;
        }
        if let Some(v) = record.get(key).and_then(|v| v.as_str()) {
            if !v.is_empty() {
                obj.insert(key.into(), v.into());
            }
        }
    }
    // The way in through Cloudflare: the door's WebSocket path is the
    // front record's (`cdn_front.origin_path`, live while the route is
    // signed), not the box's, and the minter needs it for the CDN route
    // (`users-pack-sbp[x]` reads `cdn_ws_path`).
    if let Some(p) = record
        .get(crate::addon_cdn::RECORD_MEMBER)
        .and_then(|f| f.get("origin_path"))
        .and_then(|v| v.as_str())
        .filter(|s| !s.is_empty())
    {
        obj.insert("cdn_ws_path".into(), p.into());
    }
}

/// A file name in staging that no other helper run uses (review
/// LOCK-REV5-1). Read-only checks such as the health check hold no relay
/// lock. With one shared name per relay, such a check could write the
/// record it read before a move over the file a locked signing had just
/// staged, and the pack would be signed with the old address. Or it
/// could remove that file before the helper opened it.
pub(crate) fn unique_staging_name(operator_id: i64, what: &str) -> String {
    use std::sync::atomic::{AtomicU64, Ordering};
    static NEXT: AtomicU64 = AtomicU64::new(0);
    let n = NEXT.fetch_add(1, Ordering::Relaxed);
    format!("{operator_id}.{what}.{}-{n}.json", std::process::id())
}

/// An operator record staged for one helper run, in a file of its own.
/// The file is removed when this is dropped, on the error paths too.
pub(crate) struct StagedRecord(PathBuf);

impl std::ops::Deref for StagedRecord {
    type Target = std::path::Path;
    fn deref(&self) -> &std::path::Path {
        &self.0
    }
}

impl AsRef<std::path::Path> for StagedRecord {
    fn as_ref(&self) -> &std::path::Path {
        &self.0
    }
}

impl Drop for StagedRecord {
    fn drop(&mut self) {
        let _ = std::fs::remove_file(&self.0);
    }
}

pub(crate) fn write_record_staging(
    ctx: &WizardCtx,
    operator_id: i64,
    record_json: &str,
) -> Result<StagedRecord, WizardError> {
    std::fs::create_dir_all(&ctx.staging_dir)
        .map_err(|e| WizardError::Pricing(format!("mkdir staging: {e}")))?;
    let path = ctx
        .staging_dir
        .join(unique_staging_name(operator_id, "record"));
    std::fs::write(&path, record_json.as_bytes())
        .map_err(|e| WizardError::Pricing(format!("write record: {e}")))?;
    Ok(StagedRecord(path))
}

pub(crate) fn map_bridge_err(e: BridgeError) -> WizardError {
    // Surface the full stderr from the daal-deploy subprocess so
    // the React layer can render the actual mgmt-plane / firewall /
    // routing failure to the operator. Until FRP-14 this was
    // collapsed into `WizardError::Pricing` which was misleading —
    // the bridge has nothing to do with cloud-provider pricing.
    //
    // `map_deploy_err` additionally promotes transport-shaped
    // failures to E_HELPER_IP_STALE so the UI re-detects the
    // publisher's public IP and retries once, instead of telling a
    // user whose phone just moved from Wi-Fi to cellular that their
    // relay is broken.
    crate::commands::map_deploy_err(e)
}

// suppress unused-warning when an external crate (base64/Arc) isn't
// directly referenced in this module's public surface
#[allow(dead_code)]
fn _ensure_used(_: Arc<()>) -> String {
    B64.encode([])
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cli_bridge::{CliRunner, MockRunner, Pricing};
    use crate::keystore::Keystore;
    use crate::operator_db::OperatorDb;

    fn mk_ctx() -> (WizardCtx, Arc<MockRunner>, i64) {
        let db = Arc::new(OperatorDb::open_in_memory().unwrap());
        let dir = std::env::temp_dir().join(format!(
            "daal-frp14-keystore-{}",
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        let _ = std::fs::create_dir_all(&dir);
        let keystore = Arc::new(Keystore::new_in_memory(&dir));
        // Mint a publisher key pair and pre-provision row.
        let priv_alias = "pub.priv".to_string();
        let token_alias = "cloud.tok".to_string();
        let op_id = db
            .insert_pre_provision(
                r#"{"region":"fsn1","server_type":"cpx12","public_ip":"1.2.3.4","mgmt_port":42424}"#,
                "ab",
                &priv_alias,
                "hetzner",
                &token_alias,
                1_700_000_000,
            )
            .unwrap();
        // V012: every mgmt-plane call reads the helper IP off the row,
        // so the fixture has to look like a relay whose IP was detected.
        db.set_helper_ip(op_id, "1.2.3.4", "manual", 1_700_000_000)
            .unwrap();
        let mock = Arc::new(MockRunner::new(Pricing {
            provider: "hetzner".into(),
            region: "fsn1".into(),
            server_type: "cpx12".into(),
            hourly_eur: 0.0,
            monthly_eur: 0.0,
            included_traffic_tb_per_month: None,
            overage_eur_per_gb: None,
        }));
        let cli: Arc<dyn CliRunner> = mock.clone();
        let staging_dir = std::env::temp_dir().join(format!(
            "daal-frp14-recip-{}",
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        let _ = std::fs::create_dir_all(&staging_dir);
        let custody: Arc<dyn crate::device_custody::DeviceCustody> = Arc::new(
            crate::device_custody::FileCustody::static_test(&dir).unwrap(),
        );
        // Secrets live in custody now, not the legacy PIN store.
        custody.put(&priv_alias, &[0u8; 64]).unwrap();
        custody.put(&token_alias, b"mock-token").unwrap();
        let ctx = WizardCtx {
            db,
            keystore,
            journal_dir: staging_dir.join("provision-journal"),
            staging_dir,
            cli,
            clock: Arc::new(|| 1_700_000_500),
            custody,
        };
        (ctx, mock, op_id)
    }

    fn sample_address() -> String {
        // 32-byte all-ones key, bech32m-encoded.
        let key = [0x11u8; 32];
        recipaddr::encode(&key)
    }

    #[test]
    fn provision_then_list_round_trips() {
        let (ctx, _mock, op_id) = mk_ctx();
        let summary =
            recipient_provision(&ctx, op_id, &sample_address(), "Alice")
                .unwrap();
        assert_eq!(summary.name, "r1");
        assert_eq!(summary.display_name, "Alice");
        assert_eq!(summary.revoked_at_unix, 0);

        let list = recipient_list(&ctx, op_id).unwrap();
        assert_eq!(list.len(), 1);
        assert_eq!(list[0].name, "r1");
    }

    #[test]
    fn provision_rejects_bad_address() {
        let (ctx, _mock, op_id) = mk_ctx();
        let err = recipient_provision(&ctx, op_id, "not-an-address", "Alice")
            .unwrap_err();
        let msg = format!("{err:?}");
        assert!(msg.contains("recipient address"), "got: {msg}");
        assert!(
            err.to_string().starts_with(crate::commands::E_DAAL_ADDRESS_INVALID),
            "got: {err}"
        );
        // One character dropped (the wave 11 walk): the same code, not
        // a pricing failure.
        let addr = sample_address();
        let short = format!("{}{}", &addr[..20], &addr[21..]);
        let err = recipient_provision(&ctx, op_id, &short, "Alice").unwrap_err();
        assert!(
            err.to_string().starts_with(crate::commands::E_DAAL_ADDRESS_INVALID),
            "got: {err}"
        );
        let err = recipient_provision(&ctx, op_id, "  ", "Alice").unwrap_err();
        assert!(
            err.to_string().starts_with(crate::commands::E_DAAL_ADDRESS_INVALID),
            "got: {err}"
        );
    }

    #[test]
    fn a_bad_address_is_refused_before_the_relay_is_looked_at() {
        let (ctx, mock, _op_id) = mk_ctx();
        // A relay with no helper IP: anything that reached the relay
        // check would fail with E_HELPER_IP_MISSING instead.
        let bare = ctx
            .db
            .insert_pre_provision(
                r#"{"region":"fsn1","server_type":"cpx12","public_ip":"5.6.7.8","mgmt_port":42424}"#,
                "cd",
                "pub.priv",
                "hetzner",
                "cloud.tok",
                1_700_000_000,
            )
            .unwrap();
        let addr = sample_address();
        let short = &addr[..62];
        let err = recipient_provision(&ctx, bare, short, "Alice").unwrap_err();
        assert!(
            err.to_string().starts_with(crate::commands::E_DAAL_ADDRESS_INVALID),
            "got: {err}"
        );
        // ...while a good address on that relay still meets the helper check.
        let err = recipient_provision(&ctx, bare, &addr, "Alice").unwrap_err();
        assert!(
            err.to_string().starts_with(crate::commands::E_HELPER_IP_MISSING),
            "got: {err}"
        );
        assert!(mock.users_revoke_calls.lock().unwrap().is_empty());
    }

    #[test]
    fn provision_uri_form_accepted() {
        let (ctx, _mock, op_id) = mk_ctx();
        let uri = format!("daal://{}", sample_address());
        let s = recipient_provision(&ctx, op_id, &uri, "Bahar").unwrap();
        assert_eq!(s.address_str, sample_address());
    }

    #[test]
    fn revoke_flips_local_row_and_calls_box() {
        let (ctx, mock, op_id) = mk_ctx();
        let s = recipient_provision(&ctx, op_id, &sample_address(), "Alice")
            .unwrap();
        let revoked = recipient_revoke(&ctx, op_id, s.id).unwrap();
        assert!(revoked.revoked_at_unix > 0);

        // Idempotent.
        let revoked_again = recipient_revoke(&ctx, op_id, s.id).unwrap();
        assert_eq!(revoked_again.revoked_at_unix, revoked.revoked_at_unix);

        // Mock runner saw the revoke call once (idempotent path
        // short-circuits the second call).
        let calls = mock.users_revoke_calls.lock().unwrap().clone();
        assert_eq!(calls, vec!["r1".to_string()]);
    }

    #[test]
    fn delete_requires_revoke_first_then_purges_row() {
        let (ctx, _mock, op_id) = mk_ctx();
        let s = recipient_provision(&ctx, op_id, &sample_address(), "Alice")
            .unwrap();

        // A live (never-revoked) recipient cannot be removed.
        let err = recipient_delete(&ctx, op_id, s.id).unwrap_err();
        assert!(
            format!("{err:?}").contains("revoke this recipient before removing"),
            "got: {err:?}"
        );
        assert_eq!(recipient_list(&ctx, op_id).unwrap().len(), 1);

        // After revoke, the greyed-out row can be purged for good.
        recipient_revoke(&ctx, op_id, s.id).unwrap();
        recipient_delete(&ctx, op_id, s.id).unwrap();
        assert!(recipient_list(&ctx, op_id).unwrap().is_empty());

        // A second delete on the vanished row surfaces as NotFound.
        let err = recipient_delete(&ctx, op_id, s.id).unwrap_err();
        assert!(matches!(err, WizardError::Db(DbError::NotFound(id)) if id == s.id));
    }

    // The 128-recipient cap test runs argon2 once per insert through
    // the keystore (`seal`/`open`). To keep `cargo test --lib`
    // responsive, we seed the recipients directly through the DB and
    // only exercise the cap-check branch via the public API.
    #[test]
    fn cap_at_128_recipients() {
        let (ctx, _mock, op_id) = mk_ctx();
        for i in 1..=MAX_RECIPIENTS_PER_SERVER {
            let byte = (i & 0xff) as u8;
            let pk = format!("{:02x}", byte).repeat(32);
            let fp = format!("{:02x}", byte ^ 0xa5).repeat(32);
            ctx.db
                .insert_recipient(NewRecipientRow {
                    operator_id: op_id,
                    name: format!("r{}", i),
                    display_name: format!("seed-{}", i),
                    address_str: format!("daal1seed{}", i),
                    pubkey_x25519_hex: pk,
                    fingerprint_hex: fp,
                    vless_uuid: "00000000-0000-0000-0000-000000000000".into(),
                    reality_short_id: "deadbeef".into(),
                    hy2_password: "hy2".into(),
                    naive_password: "naive".into(),
                    ws_path: format!("/r{}/cafebabe", i),
                    provisioned_at_unix: 1_700_000_000 + i,
                })
                .unwrap();
        }
        let mut key = [0u8; 32];
        key[0] = 0xff;
        key[1] = 0xff;
        let extra = recipaddr::encode(&key);
        let err = recipient_provision(&ctx, op_id, &extra, "y").unwrap_err();
        assert!(format!("{err:?}").contains("max recipients"));
    }

    #[test]
    fn repack_reuses_the_existing_box_user_and_writes_the_sbpx() {
        // Regression: the relay-detail "Rebuild" affordance used to call
        // recipient_provision again for an address already on the
        // roster. That has no upsert path — it burns a fresh r<n>, mints
        // a SECOND live user on the box, and only then violates
        // UNIQUE(operator_id, pubkey), leaving an orphan credential the
        // app can never revoke. Every retry added another.
        let (ctx, mock, op_id) = mk_ctx();
        // The signed bundle is the rewrite's input; recipient_provision
        // silently skips the pack when it is absent, which is exactly
        // the state that puts a Rebuild button on screen.
        let r = recipient_provision(&ctx, op_id, &sample_address(), "Alice").unwrap();
        assert_eq!(r.name, "r1");
        assert!(r.sbpx_path.is_empty(), "fixture should have no .sbp yet");

        std::fs::write(ctx.staging_dir.join(format!("{op_id}.sbp")), b"signed-bundle").unwrap();
        let before = mock.users_provision_calls.lock().unwrap().len();

        let repacked = recipient_repack_sbpx(&ctx, op_id, r.id).unwrap();

        assert_eq!(repacked.id, r.id, "must be the same roster row");
        assert_eq!(repacked.name, "r1", "must reuse the same box user");
        assert!(!repacked.sbpx_path.is_empty(), "the .sbpx is the outcome");
        assert!(std::path::Path::new(&repacked.sbpx_path).exists());
        // Exactly one more box user minted, and under the SAME name —
        // the revoke-then-provision dance, not a second identity.
        let calls = mock.users_provision_calls.lock().unwrap().clone();
        assert_eq!(calls.len(), before + 1, "{calls:?}");
        assert_eq!(calls.last().unwrap(), "r1");
        assert_eq!(*mock.users_revoke_calls.lock().unwrap(), vec!["r1"]);
        // And the roster still holds exactly one recipient.
        assert_eq!(recipient_list(&ctx, op_id).unwrap().len(), 1);
    }

    #[test]
    fn repack_refuses_a_revoked_recipient() {
        // Rebuilding for someone who was deliberately cut off would hand
        // them a working credential again.
        let (ctx, _mock, op_id) = mk_ctx();
        let r = recipient_provision(&ctx, op_id, &sample_address(), "Alice").unwrap();
        recipient_revoke(&ctx, op_id, r.id).unwrap();

        let err = recipient_repack_sbpx(&ctx, op_id, r.id).unwrap_err();
        assert!(format!("{err:?}").contains("revoked"), "got: {err:?}");
    }

    fn creds_of(ctx: &WizardCtx, op_id: i64, id: i64) -> RecipientRow {
        ctx.db.get_recipient(op_id, id).unwrap().unwrap()
    }

    /// The owner's bug: "Sony" was removed, then the same Daal address
    /// was added back under the same name, and the add failed on
    /// `UNIQUE (operator_id, pubkey_x25519_hex)`. It must just work —
    /// and the relay must hold NEW credentials for the person while the
    /// file that was cut off stays dead.
    #[test]
    fn a_removed_person_added_again_gets_new_credentials_and_the_old_file_stays_dead() {
        let (ctx, mock, op_id) = mk_ctx();
        *mock.relay_users.lock().unwrap() = Some(Default::default());

        let first = recipient_provision(&ctx, op_id, &sample_address(), "Sony").unwrap();
        let old = creds_of(&ctx, op_id, first.id);
        assert!(mock.relay_accepts(&old.vless_uuid));
        let removed = recipient_revoke(&ctx, op_id, first.id).unwrap();
        assert!(!mock.relay_accepts(&old.vless_uuid), "revoke did not reach the relay");

        let again = recipient_provision(&ctx, op_id, &sample_address(), "Sony")
            .expect("re-adding a removed person must just work");

        // A new person in every way: row, relay name, credentials.
        assert_ne!(again.id, first.id);
        assert_eq!(again.name, "r2", "a burned name is never reissued");
        assert_eq!(again.display_name, "Sony");
        assert_eq!(again.address_str, sample_address());
        assert_eq!(again.revoked_at_unix, 0);
        let new = creds_of(&ctx, op_id, again.id);
        assert_ne!(new.vless_uuid, old.vless_uuid);
        assert_ne!(new.hy2_password, old.hy2_password);
        assert_ne!(new.naive_password, old.naive_password);
        assert_ne!(new.reality_short_id, old.reality_short_id);
        assert_ne!(new.ws_path, old.ws_path);
        // The relay was asked for a fresh user, exactly as for a new
        // person, and the old credentials are still refused.
        assert_eq!(
            *mock.users_provision_calls.lock().unwrap(),
            vec!["r1".to_string(), "r2".to_string()]
        );
        assert_eq!(*mock.users_revoke_calls.lock().unwrap(), vec!["r1".to_string()]);
        assert!(mock.relay_accepts(&new.vless_uuid));
        assert!(!mock.relay_accepts(&old.vless_uuid));

        // The removed row is history, unchanged.
        let old_after = creds_of(&ctx, op_id, first.id);
        assert_eq!(
            old_after,
            RecipientRow {
                revoked_at_unix: removed.revoked_at_unix,
                ..old.clone()
            }
        );
        let list = recipient_list(&ctx, op_id).unwrap();
        assert_eq!(list.len(), 2);
        assert_eq!(list.iter().filter(|r| r.revoked_at_unix == 0).count(), 1);

        // Nothing that touches the old row brings the old file back:
        // Rebuild refuses it, and renew only ever removes it again.
        assert!(recipient_repack_sbpx(&ctx, op_id, first.id).is_err());
        let rows = ctx.db.list_recipients(op_id).unwrap();
        let fp = String::new();
        let markers = ctx.db.recipient_box_fps(op_id).unwrap();
        let plan = crate::renew::plan(&rows, &markers, &fp, &|_| true, None);
        assert_eq!(plan.revoke, vec!["r1".to_string()]);
        assert!(!plan.ensure.contains(&"r1".to_string()));
        assert!(!plan.replace.contains(&"r1".to_string()));
        assert!(plan.replace.contains(&"r2".to_string()) || plan.ensure.contains(&"r2".to_string()));

        // And it works more than once.
        recipient_revoke(&ctx, op_id, again.id).unwrap();
        let third = recipient_provision(&ctx, op_id, &sample_address(), "Sony").unwrap();
        assert_eq!(third.name, "r3");
        assert!(!mock.relay_accepts(&new.vless_uuid));
        assert!(mock.relay_accepts(&creds_of(&ctx, op_id, third.id).vless_uuid));
    }

    /// Same address, a different name: still one person coming back.
    /// Same name, a different address: a different person — names are
    /// labels, never identities.
    #[test]
    fn re_adding_under_another_name_or_with_another_address() {
        let (ctx, mock, op_id) = mk_ctx();
        *mock.relay_users.lock().unwrap() = Some(Default::default());
        let other_address = recipaddr::encode(&[0x22u8; 32]);

        let a = recipient_provision(&ctx, op_id, &sample_address(), "Sony").unwrap();
        recipient_revoke(&ctx, op_id, a.id).unwrap();
        let renamed = recipient_provision(&ctx, op_id, &sample_address(), "Sony phone").unwrap();
        assert_eq!(renamed.display_name, "Sony phone");
        assert_eq!(renamed.address_str, sample_address());
        assert_ne!(renamed.name, a.name);

        // A second "Sony phone" with someone else's address is a second
        // person, alongside the first.
        let twin = recipient_provision(&ctx, op_id, &other_address, "Sony phone").unwrap();
        assert_eq!(twin.display_name, "Sony phone");
        assert_ne!(twin.id, renamed.id);
        assert_eq!(ctx.db.count_live_recipients(op_id).unwrap(), 2);
        assert!(mock.relay_accepts(&creds_of(&ctx, op_id, renamed.id).vless_uuid));
        assert!(mock.relay_accepts(&creds_of(&ctx, op_id, twin.id).vless_uuid));
        assert!(!mock.relay_accepts(&creds_of(&ctx, op_id, a.id).vless_uuid));
    }

    /// An address that is still LIVE on the relay is refused before the
    /// relay is touched — the add used to mint a working user first and
    /// only then fail on the roster's constraint, orphaning it.
    #[test]
    fn adding_a_live_address_twice_is_refused_before_the_relay_is_touched() {
        let (ctx, mock, op_id) = mk_ctx();
        *mock.relay_users.lock().unwrap() = Some(Default::default());
        recipient_provision(&ctx, op_id, &sample_address(), "Sony").unwrap();
        let calls_before = mock.users_provision_calls.lock().unwrap().len();

        let err = recipient_provision(&ctx, op_id, &sample_address(), "Someone else").unwrap_err();
        let msg = err.to_string();
        assert!(msg.contains("already on this relay") && msg.contains("Sony"), "{msg}");
        assert!(!msg.contains("UNIQUE"), "{msg}");
        assert_eq!(mock.users_provision_calls.lock().unwrap().len(), calls_before);
        assert_eq!(mock.relay_users.lock().unwrap().as_ref().unwrap().len(), 1);
        assert_eq!(recipient_list(&ctx, op_id).unwrap().len(), 1);
    }

    /// If the roster insert fails anyway, the user just made on the relay
    /// is taken back off instead of being left as a credential nobody
    /// can see or remove.
    #[test]
    fn a_failed_insert_takes_the_new_relay_user_back_off() {
        let (ctx, mock, op_id) = mk_ctx();
        *mock.relay_users.lock().unwrap() = Some(Default::default());
        // A row already holding the next name, so the insert clashes.
        ctx.db
            .insert_recipient(NewRecipientRow {
                operator_id: op_id,
                name: "r1".into(),
                display_name: "seed".into(),
                address_str: "daal1seed".into(),
                pubkey_x25519_hex: "33".repeat(32),
                fingerprint_hex: "44".repeat(32),
                vless_uuid: "u".into(),
                reality_short_id: "s".into(),
                hy2_password: "h".into(),
                naive_password: "n".into(),
                ws_path: "/w".into(),
                provisioned_at_unix: 1,
            })
            .unwrap();
        assert!(recipient_provision(&ctx, op_id, &sample_address(), "Sony").is_err());
        assert_eq!(*mock.users_revoke_calls.lock().unwrap(), vec!["r1".to_string()]);
        assert!(mock.relay_users.lock().unwrap().as_ref().unwrap().is_empty());
    }

    /// D-1: no Everyone file while the record names an OPEN standby, and
    /// nothing is touched on the box before the refusal. A sealed
    /// standby is no reason to refuse.
    #[test]
    fn an_open_standby_refuses_the_everyone_file() {
        let (ctx, mock, op_id) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op_id}.sbp")), b"signed").unwrap();
        let rec = |mode: &str| {
            format!(
                r#"{{"region":"fsn1","server_type":"cpx12","public_ip":"1.2.3.4","mgmt_port":42424,"standby":{{"floating_ip_id":"7","ip":"203.0.113.20","mode":"{mode}","salt":"AAAAAAAAAAAAAAAA"}}}}"#
            )
        };
        ctx.db.update_record_json(op_id, &rec("open")).unwrap();
        let err = produce_shared_sbp(&ctx, op_id).unwrap_err();
        assert!(
            err.to_string().contains(crate::addon_standby::E_STANDBY_OPEN_REFUSED),
            "{err}"
        );
        assert!(mock.users_provision_calls.lock().unwrap().is_empty());
        assert!(mock.users_revoke_calls.lock().unwrap().is_empty());
        // Renew's half refuses too.
        let creds = crate::cli_bridge::UserCredsResult::default();
        assert!(rewrite_shared_sbp(&ctx, op_id, &creds, &rec("open")).is_err());

        assert!(refuse_everyone_with_open_standby(&rec("sealed")).is_ok());
        assert!(refuse_everyone_with_open_standby(r#"{"region":"fsn1"}"#).is_ok());
    }

    /// STAGED-GUARD-DROP-UNTESTED (REV6-2): the staged record goes with
    /// the guard alone. The callers also remove it by hand on the normal
    /// path, so this is the test that fails when Drop is emptied: a plain
    /// drop, an early `?` return between staging and the helper, and a
    /// panic under it.
    #[test]
    fn a_staged_record_is_removed_when_its_guard_goes() {
        let (ctx, _mock, op) = mk_ctx();
        let staged = write_record_staging(&ctx, op, "{\"x\":1}").unwrap();
        let path = staged.to_path_buf();
        assert!(path.exists());
        drop(staged);
        assert!(!path.exists(), "a plain drop");

        fn early(ctx: &WizardCtx, op: i64, seen: &mut PathBuf) -> Result<(), WizardError> {
            let staged = write_record_staging(ctx, op, "{}")?;
            *seen = staged.to_path_buf();
            let refused: Result<(), WizardError> = Err(WizardError::Validation("stop".into()));
            refused?;
            drop(staged);
            Ok(())
        }
        let mut seen = PathBuf::new();
        assert!(early(&ctx, op, &mut seen).is_err());
        assert!(!seen.as_os_str().is_empty());
        assert!(!seen.exists(), "an early return");

        let c = ctx.clone();
        let unwound = std::panic::catch_unwind(std::panic::AssertUnwindSafe(move || {
            let staged = write_record_staging(&c, op, "{}").unwrap();
            std::panic::panic_any(staged.to_path_buf());
        }))
        .unwrap_err();
        let p = unwound.downcast_ref::<PathBuf>().expect("the staged path");
        assert!(!p.exists(), "a panic");
    }

    // ---- F10 COMPARE-ALWAYS-DIFFERS --------------------------------

    fn row(name: &str, revoked: i64) -> RecipientRow {
        RecipientRow {
            id: 0,
            operator_id: 1,
            name: name.into(),
            display_name: String::new(),
            address_str: String::new(),
            pubkey_x25519_hex: String::new(),
            fingerprint_hex: String::new(),
            vless_uuid: String::new(),
            reality_short_id: String::new(),
            hy2_password: String::new(),
            naive_password: String::new(),
            ws_path: String::new(),
            provisioned_at_unix: 0,
            revoked_at_unix: revoked,
        }
    }

    fn names(v: &[&str]) -> Vec<String> {
        v.iter().map(|s| s.to_string()).collect()
    }

    /// The walk: one person here, the relay lets in that person and the
    /// everyone-file user. The old compare (addresses against names)
    /// said "1 only here, 2 only on the relay".
    #[test]
    fn the_walk_relay_compares_the_same() {
        let c = compare_roster(&[row("r1", 0)], &names(&["r0", "r1"]), false);
        assert!(c.same(), "{c:?}");
        assert!(c.everyone_on_relay);
        // With the everyone file on this phone too.
        assert!(compare_roster(&[row("r1", 0)], &names(&["r0", "r1"]), true).same());
    }

    #[test]
    fn real_differences_are_counted_and_the_everyone_user_never_is() {
        let rows = [row("r1", 0), row("r2", 0), row("r3", 5)];
        let c = compare_roster(&rows, &names(&["r0", "r1", "r3", "r9"]), false);
        assert_eq!(c.only_here, names(&["r2"]));
        assert_eq!(c.only_relay, names(&["r3", "r9"]));
        assert_eq!(c.removed_on_relay, names(&["r3"]));
        assert!(!c.same());
        // A removed person the relay forgot is no difference.
        let c = compare_roster(&[row("r1", 0), row("r3", 5)], &names(&["r1"]), false);
        assert!(c.same(), "{c:?}");
        // The everyone file here, its user gone from the relay.
        let c = compare_roster(&[row("r1", 0)], &names(&["r1"]), true);
        assert_eq!(c.only_here, names(&["r0"]));
        assert!(c.only_relay.is_empty());
        // Nobody anywhere.
        assert!(compare_roster(&[], &[], false).same());
    }

    #[test]
    fn compare_reads_the_relay_and_answers_with_names() {
        let (ctx, mock, op) = mk_ctx();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        {
            let mut users = mock.box_users.lock().unwrap();
            users.insert(r.name.clone());
            users.insert(SHARED_USER_NAME.into());
        }
        let c = recipient_list_remote(&ctx, op).unwrap();
        assert!(c.same(), "{c:?}");
        // The relay forgot the person.
        mock.box_users.lock().unwrap().remove(&r.name);
        let c = recipient_list_remote(&ctx, op).unwrap();
        assert_eq!(c.only_here, vec![r.name.clone()]);
        assert!(c.only_relay.is_empty());
    }

    // ---- PERSON-READY-AFTER-CHANGE ---------------------------------

    fn now_at(server: &str, cover: &str) -> RelayNowForFiles {
        RelayNowForFiles {
            server: server.into(),
            cover: cover.into(),
            has_disguised_way: true,
        }
    }

    fn made(server: &str, cover: &str, mirrors: bool, secret: bool) -> FileMade {
        FileMade {
            server: server.into(),
            cover: cover.into(),
            mirrors,
            update_secret: secret,
            standby: String::new(),
            field_test_slot: String::new(),
        }
    }

    #[test]
    fn a_file_is_behind_only_when_the_relay_moved_and_it_cannot_follow() {
        let now = now_at("198.51.100.2", "a.example");
        // Not known: no claim.
        assert!(!file_is_behind(None, &now, false));
        // Same address and disguise.
        assert!(!file_is_behind(Some(&made("198.51.100.2", "a.example", false, false)), &now, false));
        // Moved, nothing to learn it from.
        assert!(file_is_behind(Some(&made("198.51.100.1", "a.example", false, false)), &now, false));
        // Moved, the file names refresh addresses: it heals itself.
        assert!(!file_is_behind(Some(&made("198.51.100.1", "a.example", true, false)), &now, false));
        // Moved, a note reaches this person (and their file can open it).
        assert!(!file_is_behind(Some(&made("198.51.100.1", "a.example", false, true)), &now, true));
        // A note on, but their file has no update secret.
        assert!(file_is_behind(Some(&made("198.51.100.1", "a.example", false, false)), &now, true));
        // The disguise changed.
        assert!(file_is_behind(Some(&made("198.51.100.2", "b.example", false, false)), &now, false));
        // ... on a relay with no disguised way: nothing in the file changed.
        let plain = RelayNowForFiles { has_disguised_way: false, ..now.clone() };
        assert!(!file_is_behind(Some(&made("198.51.100.2", "b.example", false, false)), &plain, false));
        // A record with no address: no claim.
        assert!(!file_is_behind(Some(&made("198.51.100.1", "", false, false)), &now_at("", ""), false));
    }

    fn move_record(ctx: &WizardCtx, op: i64, ip: &str) {
        ctx.db
            .update_record_json(
                op,
                &format!(r#"{{"region":"fsn1","server_type":"cpx12","public_ip":"{ip}","mgmt_port":42424}}"#),
            )
            .unwrap();
    }

    /// The walk: after "Change the address" the sheet said the person
    /// needs a new file, and their row still said "Ready".
    #[test]
    fn after_an_address_change_the_row_says_the_file_is_behind_until_a_new_one() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        assert!(!r.sbpx_path.is_empty(), "the add made a file");
        assert!(file_made_path(&ctx, op, &r.name).exists());
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);

        move_record(&ctx, op, "198.51.100.9");
        let after = recipient_list(&ctx, op).unwrap();
        assert!(after[0].file_behind, "{after:?}");

        // A new file (the repack path every "new file" takes) is current.
        recipient_repack_sbpx(&ctx, op, r.id).unwrap();
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);

        // A removed person's row never claims it.
        move_record(&ctx, op, "198.51.100.10");
        recipient_revoke(&ctx, op, r.id).unwrap();
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
        // Removing the row takes the note with it.
        recipient_delete(&ctx, op, r.id).unwrap();
        assert!(!file_made_path(&ctx, op, &r.name).exists());
    }

    #[test]
    fn a_file_with_refresh_addresses_stays_ready_after_a_move() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        ctx.db
            .set_freshness_mirrors_in_pack(op, r#"["r2=https://r2.example.com/f.json"]"#)
            .unwrap();
        recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        move_record(&ctx, op, "198.51.100.9");
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
    }

    /// A file with no note made after the last address change (or on a
    /// relay that never changed it): no claim.
    #[test]
    fn a_file_without_a_note_stays_ready_when_no_change_came_after_it() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        std::fs::remove_file(file_made_path(&ctx, op, &r.name)).unwrap();
        // No address change recorded at all.
        move_record(&ctx, op, "198.51.100.9");
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
        // A change recorded BEFORE the person's credentials were minted
        // (the mock relay mints them at 1_700_000_000).
        record_l3(&ctx, op, 1_699_000_000);
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
    }

    fn record_l3(ctx: &WizardCtx, op: i64, at: i64) {
        ctx.db
            .record_rotated_sbp(
                op,
                at,
                "/tmp/l3.sbp",
                &"c".repeat(64),
                "rp-l3",
                1,
                "L3 | address",
                &crate::operator_db::PriorPackFate::StillServes,
            )
            .unwrap();
    }

    fn shared_behind(ctx: &WizardCtx, op: i64) -> bool {
        crate::commands::list_artifacts(ctx, op)
            .unwrap()
            .into_iter()
            .find(|a| a.kind == "shared_sbp")
            .map(|a| a.file_behind)
            .unwrap()
    }

    /// EVERYONE-ROW-NO-MARK (wave 10 E4): the file for everyone gets a
    /// note when it is made, and its row says it needs replacing after
    /// an address change it cannot follow, until a new one is made.
    #[test]
    fn the_file_for_everyone_is_behind_after_a_move_until_a_new_one() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        assert!(!shared_behind(&ctx, op), "no file: no claim");
        let creds = crate::cli_bridge::UserCredsResult::default();
        let rec = ctx.db.get(op).unwrap().operator_record_json;
        rewrite_shared_sbp(&ctx, op, &creds, &rec).unwrap();
        let note = read_file_made(&ctx, op, SHARED_USER_NAME).expect("the r0 note");
        assert_eq!(note.server, "1.2.3.4");
        assert!(!shared_behind(&ctx, op));

        move_record(&ctx, op, "198.51.100.9");
        assert!(shared_behind(&ctx, op), "moved, no refresh addresses");
        // The note carries a standby: the holders are unknown, so it
        // never follows a switch to it.
        let mut m = note.clone();
        m.standby = "198.51.100.9".into();
        std::fs::write(file_made_path(&ctx, op, SHARED_USER_NAME), serde_json::to_vec(&m).unwrap()).unwrap();
        assert!(shared_behind(&ctx, op), "a standby the file carries is not followed");
        // Made again on the new address: current.
        let rec = ctx.db.get(op).unwrap().operator_record_json;
        rewrite_shared_sbp(&ctx, op, &creds, &rec).unwrap();
        assert!(!shared_behind(&ctx, op));

        // Refresh addresses in the pack: it finds the new address.
        ctx.db
            .set_freshness_mirrors_in_pack(op, r#"["r2=https://r2.example.com/f.json"]"#)
            .unwrap();
        let rec = ctx.db.get(op).unwrap().operator_record_json;
        rewrite_shared_sbp(&ctx, op, &creds, &rec).unwrap();
        move_record(&ctx, op, "198.51.100.10");
        assert!(!shared_behind(&ctx, op), "refresh addresses follow");
    }

    /// A file for everyone from before wave 10 (no note): behind when an
    /// address change was recorded after it was made, and no refresh
    /// addresses.
    #[test]
    fn a_file_for_everyone_without_a_note_uses_its_time() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.shared.sbp")), b"x").unwrap();
        assert!(!shared_behind(&ctx, op), "no address change recorded");
        let now = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_secs() as i64;
        record_l3(&ctx, op, now - 3600);
        assert!(!shared_behind(&ctx, op), "the change came before the file");
        record_l3(&ctx, op, now + 3600);
        assert!(shared_behind(&ctx, op), "the change came after the file");
        ctx.db
            .set_freshness_mirrors_in_pack(op, r#"["r2=https://r2.example.com/f.json"]"#)
            .unwrap();
        assert!(!shared_behind(&ctx, op), "refresh addresses follow");
    }

    /// Review C-tests-rules-2: the re-walk upgrades the APK over a phone
    /// whose people got their files from the older build (no note), then
    /// changes the address. Their rows must not stay "Ready".
    #[test]
    fn a_file_from_an_older_build_is_behind_after_a_later_address_change() {
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        std::fs::remove_file(file_made_path(&ctx, op, &r.name)).unwrap();
        move_record(&ctx, op, "198.51.100.9");
        record_l3(&ctx, op, 1_700_000_400);
        assert!(recipient_list(&ctx, op).unwrap()[0].file_behind);
        // A pack that named refresh addresses: the app finds the new one.
        ctx.db
            .set_freshness_mirrors_in_pack(op, r#"["r2=https://r2.example.com/f.json"]"#)
            .unwrap();
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
    }

    #[test]
    fn the_no_note_rule() {
        // Never changed: no claim.
        assert!(!file_behind_without_note(100, None, false, false));
        // Minted before the change, nothing to follow it with.
        assert!(file_behind_without_note(100, Some(200), false, false));
        // Minted after it (a new file since).
        assert!(!file_behind_without_note(300, Some(200), false, false));
        // Not known.
        assert!(!file_behind_without_note(0, Some(200), false, false));
        // Refresh addresses or a note that reaches them.
        assert!(!file_behind_without_note(100, Some(200), true, false));
        assert!(!file_behind_without_note(100, Some(200), false, true));
    }

    /// Review C-safety-6: the note of an earlier file is gone before the
    /// new file lands, so a lost note write reads as no note, never as
    /// the old file's claim.
    #[test]
    fn a_new_file_never_keeps_the_old_files_note() {
        let (ctx, mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        move_record(&ctx, op, "198.51.100.9");
        assert!(recipient_list(&ctx, op).unwrap()[0].file_behind);
        // The pack fails: the person has no current file, and the old
        // note is not left claiming one.
        *mock.pack_sbpx_error.lock().unwrap() = Some("pack failed".into());
        assert!(recipient_repack_sbpx(&ctx, op, r.id).is_err());
        assert!(!file_made_path(&ctx, op, &r.name).exists());
    }

    /// Review C-safety-4: a file made while the standby was on carries
    /// it, and after a switch to it the person follows with the code.
    #[test]
    fn a_file_that_carries_the_standby_follows_a_switch_to_it() {
        let now = now_at("203.0.113.20", "a.example");
        let carried = FileMade { standby: "203.0.113.20".into(), ..made("198.51.100.1", "a.example", false, false) };
        assert!(!file_is_behind(Some(&carried), &now, false));
        // A file from before the standby went on does not.
        assert!(file_is_behind(Some(&made("198.51.100.1", "a.example", false, false)), &now, false));
        // A later address change that is not the standby: behind again.
        assert!(file_is_behind(Some(&carried), &now_at("198.51.100.7", "a.example"), false));

        // Through the list: a record with a standby when the file is made,
        // then the switch puts the standby in use.
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        ctx.db
            .update_record_json(
                op,
                r#"{"region":"fsn1","server_type":"cpx12","public_ip":"1.2.3.4","mgmt_port":42424,"standby":{"floating_ip_id":"77","ip":"203.0.113.20","mode":"sealed","salt":"AAAAAAAAAAAAAAAA"}}"#,
            )
            .unwrap();
        recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        move_record(&ctx, op, "203.0.113.20");
        assert!(!recipient_list(&ctx, op).unwrap()[0].file_behind);
    }

    /// Review C-safety-5: the row trusts the GitHub note only when the
    /// address sheet does (noteCover): the last write went through with a
    /// document, signed, and phones still find it.
    #[test]
    fn the_note_reaches_a_person_only_when_it_can_carry_the_change() {
        use crate::addons::{AddonKind, AddonState, NewAddon};
        let (ctx, _mock, op) = mk_ctx();
        let now = (ctx.clock)();
        let good = serde_json::json!({
            "owner": "o", "repo": "r",
            "epoch": crate::addon_notes::epoch_at(now),
            "last_ok_at_unix": now, "last_try_at_unix": now,
            "last_error": "", "carried_document": true, "sign_code": "",
            "people_before": 0, "before_fps": ["bb"],
        });
        let id = crate::addons::insert(
            &ctx,
            &NewAddon {
                operator_id: op,
                kind: Some(AddonKind::Gittag),
                state: Some(AddonState::Ready),
                detail: Some(good.clone()),
                ..Default::default()
            },
        )
        .unwrap();
        let reaches = |fp: &str| crate::addon_notes::note_reaches_person(&ctx, op, fp);
        assert!(reaches("aa"));
        // Had a file before the switch went on, none since.
        assert!(!reaches("bb"));
        let with = |k: &str, v: serde_json::Value| {
            let mut d = good.clone();
            d[k] = v;
            crate::addons::set_detail(&ctx, id, &d).unwrap();
        };
        with("last_error", serde_json::json!("token"));
        assert!(!reaches("aa"), "the last write failed");
        with("carried_document", serde_json::json!(false));
        assert!(!reaches("aa"), "filler, no document");
        with("sign_code", serde_json::json!("E_SIGN"));
        assert!(!reaches("aa"), "the signing failed");
        with("epoch", serde_json::json!(crate::addon_notes::epoch_at(now) - 2));
        assert!(!reaches("aa"), "too old for phones to read");
        with("epoch", serde_json::json!(0));
        assert!(!reaches("aa"), "no epoch: cannot tell");
        with("epoch", serde_json::json!(crate::addon_notes::epoch_at(now) - 1));
        assert!(reaches("aa"), "last week's note is still read");
    }

    /// FT walk 2026-12-14, finding b: a person counted in a note switch's
    /// «N people need a new file» (`before_fps`) is «Needs a new file» on
    /// their row too, so «Send» does not hand out the file without the
    /// update place. Off again, or a switch still turning on: not.
    #[test]
    fn a_person_who_had_a_file_before_a_switch_went_on_needs_a_new_one() {
        use crate::addons::{AddonKind, AddonState, NewAddon};
        let (ctx, _mock, op) = mk_ctx();
        std::fs::write(ctx.staging_dir.join(format!("{op}.sbp")), b"signed-bundle").unwrap();
        let r = recipient_provision(&ctx, op, &sample_address(), "Alice").unwrap();
        let row = || recipient_list(&ctx, op).unwrap()[0].clone();
        assert!(!row().file_behind);
        let id = crate::addons::insert(
            &ctx,
            &NewAddon {
                operator_id: op,
                kind: Some(AddonKind::Gittag),
                state: Some(AddonState::Building),
                detail: Some(serde_json::json!({ "people_before": 1, "before_fps": [r.fingerprint_hex] })),
                ..Default::default()
            },
        )
        .unwrap();
        assert!(!row().file_behind, "still turning on");
        crate::addons::set_state(&ctx, id, AddonState::Ready).unwrap();
        assert!(row().file_behind, "counted on the switch: needs a new file");
        assert!(!row().file_needs_test);
        // Someone else counted: not this person.
        crate::addons::set_detail(&ctx, id, &serde_json::json!({ "people_before": 1, "before_fps": ["bb"] })).unwrap();
        assert!(!row().file_behind);
    }
}
