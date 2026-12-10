//! The hello switch (NAME-HELLO, `specs/relay-v1.7.0.md` section 5).
//!
//! A relay built from this release's first-boot file has its own site
//! name (`site_name` in the relay record): a made-up web address its
//! certificate names. The pinned ways (websocket-tls, hysteria2, anytls,
//! tuic) can send that name in their hello, or send the relay's address
//! as every relay did before (uTLS and Go send no name for an address).
//! Which one is a per-relay switch the publisher can flip without a
//! rebuild: it changes only the signed endpoint's `server_name`, a
//! member every phone already follows.
//!
//! [`hello_name_for`] is the one place that decides. Only the signature
//! (`bind-and-sign`) takes `--hello-name` from it. Every file and link
//! is made from the signed pack, and the helper copies the name from
//! there, so the files always agree with the signature: a phone refuses
//! an outbound whose name differs from the signed one.
//!
//! A relay whose record has no site name (every relay built before this
//! release, and the providers that do not pass one) never gets the flag
//! and never shows the switch. Nothing changes for it.
//!
//! The site name is never shown on a screen.

use serde::{Deserialize, Serialize};

use crate::commands::{Result, WizardCtx, WizardError};

/// Is `s` a host name the helper takes for `--hello-name`: lowercase
/// letters, digits and hyphens in dot-separated labels, at least two
/// labels, at most 64 characters, and not an address?
///
/// The helper refuses anything else with `E_HELLO_NAME_INVALID`. A
/// record holding such a value is treated as having no site name, so
/// the wizard never sends a value the helper would refuse.
pub fn valid_site_name(s: &str) -> bool {
    if s.is_empty() || s.len() > 64 || !s.contains('.') {
        return false;
    }
    // The helper refuses a name that names the app (sni.ValidHelloName);
    // passing one would make every signature fail.
    if s.contains("daal") {
        return false;
    }
    let labels: Vec<&str> = s.split('.').collect();
    for l in &labels {
        if l.is_empty() || l.len() > 63 || l.starts_with('-') || l.ends_with('-') {
            return false;
        }
        if !l
            .bytes()
            .all(|b| b.is_ascii_lowercase() || b.is_ascii_digit() || b == b'-')
        {
            return false;
        }
    }
    // A name whose last label is all digits is an IPv4 address (or
    // looks like one); a real top-level domain never is.
    let last = labels.last().copied().unwrap_or("");
    !last.bytes().all(|b| b.is_ascii_digit())
}

/// The relay's site name from its stored record, when it has a valid
/// one.
pub fn record_site_name(record_json: &str) -> Option<String> {
    let v: serde_json::Value = serde_json::from_str(record_json).ok()?;
    let s = v.get("site_name")?.as_str()?.trim();
    valid_site_name(s).then(|| s.to_string())
}

/// The pure half of [`hello_name_for`].
pub fn hello_name_from(record_json: &str, switch_on: bool) -> Option<String> {
    if !switch_on {
        return None;
    }
    record_site_name(record_json)
}

/// The name the pinned ways send in their hello, or `None` for the
/// relay's address (the flag is then left out).
pub fn hello_name_for(ctx: &WizardCtx, operator_id: i64) -> Result<Option<String>> {
    let row = ctx.db.get(operator_id)?;
    let on = ctx.db.hello_name(operator_id)?;
    Ok(hello_name_from(&row.operator_record_json, on))
}

/// What the switch did, for the sheet.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq, Default)]
pub struct HelloNameSet {
    pub operator_id: i64,
    /// The switch as it is now.
    pub on: bool,
    /// The relay's pack was signed again with the new name.
    pub resigned: bool,
    /// The update telling people's apps was sent.
    pub refresh_note_published: bool,
    /// The files people already hold name a refresh address, so their
    /// apps could learn of the change (read before the new signature).
    /// With this false and no update sent, people's files cannot update
    /// themselves (review W3-3C-R1).
    #[serde(default)]
    pub prior_pack_had_refresh_addresses: bool,
    /// Why the update did not go out, as
    /// `PackResigned::refresh_note_problem_code` ('' when it went out,
    /// or when there was nowhere to send it).
    #[serde(default)]
    pub refresh_note_problem_code: String,
}

/// `wizard_set_hello_name`: turn the site name in the hello on or off,
/// and sign the relay's pack again so the change reaches people with
/// their next update.
///
/// The re-sign takes the same path as every other one
/// ([`crate::relay_identity::resign_and_republish`]: the relay is asked
/// who it is first). If it fails before a new signature was recorded,
/// the switch goes back, so the column always says what the signed pack
/// carries. Nothing on the relay changes and no file stops working: a
/// phone takes the name from its next update, and both forms connect.
pub fn set_hello_name(ctx: &WizardCtx, operator_id: i64, on: bool) -> Result<HelloNameSet> {
    // Before the row is read: the undo below compares the signed pack
    // with the one read here, and a move signing in between would make
    // it keep a switch the pack does not carry.
    let _relay = crate::relay_lock::hold(ctx, operator_id);
    crate::publisher_backup::ensure_restore_finished(ctx)?;
    let before = ctx.db.get(operator_id)?;
    if record_site_name(&before.operator_record_json).is_none() {
        return Err(WizardError::Validation(
            "this relay has no site name; only a relay built with one can send it".into(),
        ));
    }
    let was_on = ctx.db.hello_name(operator_id)?;
    ctx.db.set_hello_name(operator_id, on)?;

    // No pack yet: the first signature takes the switch as it is.
    if before.signed_sbp_sha256.is_none() {
        return Ok(HelloNameSet {
            operator_id,
            on,
            ..Default::default()
        });
    }

    match crate::relay_identity::resign_and_republish(
        ctx,
        operator_id,
        crate::relay_identity::Freshness::Fresh,
        &mut |_| {},
    ) {
        Ok(r) => Ok(HelloNameSet {
            operator_id,
            on,
            resigned: true,
            refresh_note_published: r.refresh_note_published,
            prior_pack_had_refresh_addresses: r.prior_pack_had_refresh_addresses,
            refresh_note_problem_code: r.refresh_note_problem_code,
        }),
        Err(e) => {
            // Put the switch back where the signed pack is, unless the
            // new signature was already recorded (a later step failed):
            // then the pack carries the new name, and so must the
            // column, or files made next would disagree with it.
            let recorded = ctx
                .db
                .get(operator_id)
                .map(|after| after.signed_sbp_sha256 != before.signed_sbp_sha256)
                .unwrap_or(false);
            if !recorded {
                let _ = ctx.db.set_hello_name(operator_id, was_on);
            }
            Err(e)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_site_name_is_a_lowercase_host_name_and_never_an_address() {
        for ok in [
            "quietriver.com",
            "quiet-river.net",
            "cdn.quietriver.io",
            "a1.b2.app",
            &format!("{}.com", "a".repeat(60)),
        ] {
            assert!(valid_site_name(ok), "{ok}");
        }
        for bad in [
            "",
            "localhost",
            "1.2.3.4",
            "10.0.0.1",
            "2001:db8::1",
            "Quietriver.com",
            "quiet_river.com",
            "-quiet.com",
            "quiet-.com",
            "quiet..com",
            ".quiet.com",
            "quiet.com.",
            "quiet river.com",
            "daalrelay.com",
            &format!("{}.com", "a".repeat(61)),
            &format!("{}.com", "a".repeat(64)),
        ] {
            assert!(!valid_site_name(bad), "{bad:?}");
        }
    }

    #[test]
    fn the_hello_name_is_the_site_name_only_when_the_switch_is_on() {
        let with = r#"{"public_ip":"1.2.3.4","site_name":"quietriver.com"}"#;
        let without = r#"{"public_ip":"1.2.3.4"}"#;
        let empty = r#"{"public_ip":"1.2.3.4","site_name":""}"#;
        let broken = r#"{"public_ip":"1.2.3.4","site_name":"1.2.3.4"}"#;
        assert_eq!(hello_name_from(with, true).as_deref(), Some("quietriver.com"));
        assert_eq!(hello_name_from(with, false), None);
        // A relay from before the release: no site name, never a flag,
        // whatever the switch says.
        assert_eq!(hello_name_from(without, true), None);
        assert_eq!(hello_name_from(empty, true), None);
        assert_eq!(hello_name_from(broken, true), None);
        assert_eq!(hello_name_from("not json", true), None);
        // Surrounding space in a stored record is not part of the name.
        assert_eq!(
            hello_name_from(r#"{"site_name":" quietriver.com\n"}"#, true).as_deref(),
            Some("quietriver.com")
        );
    }
}
